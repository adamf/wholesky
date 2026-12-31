package sim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/groups"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// groupDesk is the groups that ask the carriers for space, and what the
// carriers answered (internal/groups).
//
// The groups of a day ask on the day before. The carrier's seat that
// holds pricing is asked each request as a decision, and the answer with
// no seat is the default of the request. At midnight the day's booking
// windows are sold with the groups that were accepted. The groups of the
// days that no seat saw, the first day and the days before it, have the
// default answer.
type groupDesk struct {
	mu sync.Mutex
	on bool
	// last is what the main cabin of each flight did on the last day that
	// was sold, by the name of the leg: what the desk knows of a flight
	// when a group asks for it.
	last map[string]groups.View
	// days is the requests of each day, by the day's number and the
	// carrier, with their answers.
	days map[int64]map[string][]*GroupLine
}

// GroupLine is 1 group's request on a carrier's desk.
type GroupLine struct {
	groups.Request
	// Day is the number of the day that the group flies on.
	Day int64 `json:"day"`
	// Cabin is what the desk knows of the flight: the main cabin's seats,
	// the bookings that it held at departure on the last day that was
	// sold, and their fares in cents.
	Cabin groups.View `json:"cabin"`
	// Expected is the seats of the group that the desk expects to fly, and
	// Displaced the passengers that those keep off the flight. MinFare is
	// the least that the group must pay for each seat to earn what the
	// seats earn without it, and CounterPrice what a counter-offer asks,
	// both in cents.
	Expected     int   `json:"expected"`
	Displaced    int   `json:"displaced"`
	MinFare      int64 `json:"min_fare"`
	CounterPrice int64 `json:"counter_price"`
	// Default is the answer with no seat. Answer is the answer that was
	// given, empty while the question is open.
	Default string `json:"default"`
	Answer  string `json:"answer,omitempty"`
	// Held says that the group holds seats, at Fare cents for each. A
	// group that was refused holds none, and so does a group that did not
	// take the counter-offer.
	Held bool  `json:"held"`
	Fare int64 `json:"fare,omitempty"`
}

// line is a request with what the desk works out for it.
func (s *Sim) groupLine(r groups.Request, day int64) *GroupLine {
	s.grp.mu.Lock()
	v := s.grp.last[legName(r.Carrier, r.Flight, r.From)]
	s.grp.mu.Unlock()
	return &GroupLine{Request: r, Day: day, Cabin: v, Expected: r.Expected(), Displaced: r.Displaced(v),
		MinFare: r.MinFare(v), CounterPrice: r.CounterPrice(v), Default: r.Default(v)}
}

// answer settles a line with a carrier's answer.
func (l *GroupLine) answer(a string) {
	h, held := l.Request.Answer(a, l.Cabin)
	l.Answer, l.Held, l.Fare = a, held, h.Fare
}

// groupRequests is the groups that ask a carrier for the flights of a
// day.
func (s *Sim) groupRequests(carrier string, day int64) []groups.Request {
	if s.tariff == nil {
		return nil
	}
	// The flights of the day that the groups ask for: tomorrow's, when
	// they ask today. A group that asked for a flight that is off that
	// day was answered and counted, and then held no seat.
	flights := s.flyingOn(carrier, s.dateOf(carrier).AddDate(0, 0, int(day-s.dayOf(carrier))))
	return groups.Requests(carrier, flights, day, s.fillSeed,
		func(f world.Flight) int { return host.Cabins(f, s.capacity)["Y"] }, s.groupLow)
}

// groupLow is the fare that a group's offer is a share of: the lowest
// regular fare of the flight's market without the fuel part. What a group
// will pay does not follow the carrier's fuel. The carrier holds the
// offer against fares that have the fuel part, so it takes fewer groups
// when fuel costs more.
func (s *Sim) groupLow(f world.Flight) int64 {
	return tariff.LowestFare(s.tariff, f.Carrier, f.From, f.To) - s.fuelPart(f.Carrier, f.KM)
}

// groupLines is the requests of a carrier's day with their answers. The
// requests of a day that nobody asked about are worked out from what the
// desk knows now, and are open: the day's fill answers each with its
// default.
func (s *Sim) groupLines(carrier string, day int64) []*GroupLine {
	if !s.grp.on {
		return nil
	}
	s.grp.mu.Lock()
	lines, ok := s.grp.days[day][carrier]
	s.grp.mu.Unlock()
	if ok {
		return lines
	}
	for _, r := range s.groupRequests(carrier, day) {
		lines = append(lines, s.groupLine(r, day))
	}
	s.keepGroupLines(carrier, day, lines)
	return lines
}

func (s *Sim) keepGroupLines(carrier string, day int64, lines []*GroupLine) {
	s.grp.mu.Lock()
	defer s.grp.mu.Unlock()
	if s.grp.days == nil {
		s.grp.days = map[int64]map[string][]*GroupLine{}
	}
	if s.grp.days[day] == nil {
		s.grp.days[day] = map[string][]*GroupLine{}
	}
	if _, ok := s.grp.days[day][carrier]; !ok {
		s.grp.days[day][carrier] = lines
	}
	// The days before yesterday are not read again.
	for d := range s.grp.days {
		if d < day-2 {
			delete(s.grp.days, d)
		}
	}
}

// groupsFor is the groups that a carrier holds seats for on a day's
// flights, for the fill. A request that is still open has its default
// answer: the day's booking windows are sold now.
func (s *Sim) groupsFor(day int64) func(carrier string) []fill.Group {
	if !s.grp.on {
		return nil
	}
	return func(carrier string) []fill.Group {
		var out []fill.Group
		lines := s.groupLines(carrier, day)
		s.grp.mu.Lock()
		defer s.grp.mu.Unlock()
		for _, l := range lines {
			if l.Answer == "" {
				l.answer(l.Default)
			}
			if !l.Held {
				continue
			}
			early, late, lateAt := l.Outcome()
			out = append(out, fill.Group{ID: l.ID, Name: l.Name, Flight: l.Flight, From: l.From, Size: l.Size, Fare: l.Fare,
				Asked: l.Asked, Due: groups.NamesDue, Early: early, Late: late, LateAt: lateAt})
		}
		return out
	}
}

// groupSeen keeps what a flight's main cabin did when a day was sold,
// for the groups that ask for the flight afterwards. The fares are the
// main cabin's bookings at the mean fare of the whole flight.
func (s *Sim) groupSeen(f world.Flight, r fill.Result) {
	if !s.grp.on || r.MainSeats <= 0 {
		return
	}
	v := groups.View{Seats: r.MainSeats, Booked: r.MainBooked}
	if r.Booked > 0 {
		v.Fares = r.Fares * int64(r.MainBooked) / int64(r.Booked)
	}
	s.grp.mu.Lock()
	if s.grp.last == nil {
		s.grp.last = map[string]groups.View{}
	}
	s.grp.last[legName(f.Carrier, f.Number, f.From)] = v
	s.grp.mu.Unlock()
}

// askGroups asks each carrier about the groups that want space on the
// flights of a day. Each request is a decision of the seat that holds
// pricing. With no such seat the answer is the default, at once. The
// answers are kept for the day's fill.
func (s *Sim) askGroups(ctx context.Context, day int64) { s.askGroupsOf(ctx, day, nil) }

// askGroupsOf is askGroups for some carriers: only has them, and nil is
// each carrier.
func (s *Sim) askGroupsOf(ctx context.Context, day int64, only map[string]bool) {
	if !s.grp.on || s.fill <= 0 {
		return
	}
	var codes []string
	for code := range s.Tenants {
		if only == nil || only[code] {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	for _, code := range codes {
		s.grp.mu.Lock()
		_, asked := s.grp.days[day][code]
		s.grp.mu.Unlock()
		if asked {
			continue
		}
		var lines []*GroupLine
		for _, r := range s.groupRequests(code, day) {
			lines = append(lines, s.groupLine(r, day))
		}
		s.keepGroupLines(code, day, lines)
		for _, l := range lines {
			go s.askGroup(ctx, l)
		}
	}
}

// askGroup asks 1 request and keeps the answer.
func (s *Sim) askGroup(ctx context.Context, l *GroupLine) {
	usd := func(c int64) string { return fmt.Sprintf("$%d.%02d", c/100, c%100) }
	mean := "The flight has no record of a day that was sold."
	if l.Cabin.Booked > 0 {
		mean = fmt.Sprintf("On the last day that was sold the main cabin held %d bookings for its %d seats, at a mean fare of %s.",
			l.Cabin.Booked, l.Cabin.Seats, usd(l.Cabin.Fares/int64(l.Cabin.Booked)))
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: l.Carrier, Department: "pricing", Flight: l.Carrier + l.Flight, Board: l.From,
		Title: fmt.Sprintf("The group %s asks for %d seats on %s%s %s-%s tomorrow at %s a seat", l.Name, l.Size, l.Carrier, strings.TrimLeft(l.Flight, "0"), l.From, l.To, usd(l.Quote)),
		Detail: fmt.Sprintf("%s The desk expects %d of the %d seats to fly, and they keep %d passengers off the flight. The group must pay %s a seat to earn what the seats earn without it. "+
			"A group gives its names %d days before departure and gives back seats at no cost until then. It pays for a seat that it gives back later. "+
			"A counter-offer asks %s a seat, and the group takes it or goes. The rm tool lists the requests under groups.",
			mean, l.Expected, l.Size, l.Displaced, usd(l.MinFare), groups.NamesDue, usd(l.CounterPrice)),
		Options: []airline.Option{
			{Key: groups.Accept, Label: "accept at " + usd(l.Quote) + " a seat"},
			{Key: groups.Counter, Label: "counter-offer at " + usd(l.CounterPrice) + " a seat"},
			{Key: groups.Refuse, Label: "refuse"},
		}, Default: l.Default})
	s.grp.mu.Lock()
	if l.Answer == "" {
		// The fill answers an open request with its default at midnight.
		// An answer that comes after that changes nothing.
		l.answer(choice)
	}
	said := *l
	s.grp.mu.Unlock()
	if !s.Airline.Manual(l.Carrier, "pricing") {
		return
	}
	text := fmt.Sprintf("the group %s was refused", said.Name)
	switch {
	case said.Held:
		text = fmt.Sprintf("the group %s holds %d seats on %s%s tomorrow at %s a seat", said.Name, said.Size, said.Carrier, strings.TrimLeft(said.Flight, "0"), usd(said.Fare))
	case said.Answer == groups.Counter:
		text = fmt.Sprintf("the group %s did not take the counter-offer of %s a seat", said.Name, usd(said.CounterPrice))
	}
	s.Airline.Emit(said.Carrier, "action", text, nil)
}

// RevGroups is the groups on a carrier's revenue management desk.
type RevGroups struct {
	// Today is what the groups on today's flights did when the day was
	// sold, and Requests their requests with the answers.
	Today    GroupTotals `json:"today"`
	Requests []GroupLine `json:"requests"`
	// Tomorrow is the requests for tomorrow's flights. A request with no
	// answer is an open decision of the seat that holds pricing.
	Tomorrow []GroupLine `json:"tomorrow"`
	// Words says how a group works, for a seat.
	Words string `json:"words"`
}

// GroupTotals is a carrier's groups of 1 day in numbers.
type GroupTotals struct {
	// Asked is the groups that asked. Accepted, Countered and Refused are
	// the carrier's answers, and Declined the groups that did not take a
	// counter-offer.
	Asked     int `json:"asked"`
	Accepted  int `json:"accepted"`
	Countered int `json:"countered"`
	Refused   int `json:"refused"`
	Declined  int `json:"declined"`
	fill.GroupSales
}

// groupTotals adds up the requests of a day.
func groupTotals(lines []*GroupLine) (t GroupTotals) {
	for _, l := range lines {
		t.Asked++
		switch l.Answer {
		case groups.Accept:
			t.Accepted++
		case groups.Counter:
			t.Countered++
			if !l.Held {
				t.Declined++
			}
		case groups.Refuse:
			t.Refused++
		}
	}
	return t
}

// groupWords says how a group works.
const groupWords = "A group asks on the day before its flight in this world, and stands for a group that booked months before. " +
	"Accept holds its seats at its quote. A counter-offer asks more, and the group takes it or goes. " +
	"A held group gives its names 30 days before departure and gives seats back at no cost until then. It pays for a seat that it gives back later. " +
	"A seat that comes back is on sale again from that day. too_late is the seats that came back late on a flight that left with seats empty."

// revGroups is the groups of a carrier for the desk and the scorecard:
// today's, with what the day's fill did with them, and tomorrow's.
func (s *Sim) revGroups(code string) *RevGroups {
	if !s.grp.on {
		return nil
	}
	day := s.dayOf(code)
	out := &RevGroups{Requests: []GroupLine{}, Tomorrow: []GroupLine{}, Words: groupWords}
	s.grp.mu.Lock()
	today, tomorrow := s.grp.days[day][code], s.grp.days[day+1][code]
	out.Today = groupTotals(today)
	for _, l := range today {
		out.Requests = append(out.Requests, *l)
	}
	for _, l := range tomorrow {
		out.Tomorrow = append(out.Tomorrow, *l)
	}
	s.grp.mu.Unlock()
	s.rev.mu.RLock()
	for _, f := range s.flying(code) {
		if r, ok := s.rev.window[legName(code, f.Number, f.From)]; ok {
			g := r.Groups
			out.Today.Groups, out.Today.Seats = out.Today.Groups+g.Groups, out.Today.Seats+g.Seats
			out.Today.Early, out.Today.Late, out.Today.TooLate = out.Today.Early+g.Early, out.Today.Late+g.Late, out.Today.TooLate+g.TooLate
			out.Today.Passengers, out.Today.Fares = out.Today.Passengers+g.Passengers, out.Today.Fares+g.Fares
		}
	}
	s.rev.mu.RUnlock()
	return out
}
