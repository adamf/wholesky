package sim

// The routings a carrier's reservation system moves a cancelled flight's
// passengers over, and what a seat sees and steers of it.
//
// The carrier's own system does the moving (internal/host, with jetway's
// pkg/irops). The world gives it the ways to go, because the world has
// the schedule of every carrier, the day's delays and cancellations, and
// which carriers are partners.
//
// The order is the one alternatives() has for a distribution system's
// bookings, with connections added. A carrier carries its stranded
// passengers on its own flights, however much later, before it gives the
// fare to another carrier:
//
//  1. its own flight over the pair, today
//  2. 2 of its own flights that connect, today
//  3. its own flight tomorrow, and then 2 that connect tomorrow
//  4. a partner's flight today, then tomorrow: joint venture first, then
//     codeshare, then alliance
//  5. any other carrier's flight today, then tomorrow
//
// The policy says how far down the list a carrier goes: "own" stops after
// 3, "partners" after 4, and "any" uses it all. A flight the carrier
// sells under its own code and a partner flies is its own.
//
// A passenger is not put on a flight that leaves before the one they
// held, or one whose check-in has closed. A connection is one that the
// day still makes: the second flight leaves, as the day has it, no sooner
// than the station's minimum connecting time after the first lands, as
// the day has it, and no later than 6 hours after.
//
// Tomorrow is the same schedule, and its passengers are not in the books
// until midnight. A flight tomorrow is taken to be as full as the same
// flight was at midnight today: it has that flight's empty seats, less
// the passengers already moved onto it. Without this every flight
// tomorrow was empty, and tomorrow took every passenger that today could
// not. The world flies the same date again, so a passenger moved to
// tomorrow leaves the world's day: the count is what the day keeps.

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

const (
	// rerouteWait is the longest wait at a connecting point that a
	// rerouted passenger is given, in minutes. The world's number.
	rerouteWait = 6 * 60
	// rerouteOffers is how many routings with room the carrier's system
	// is given for one party.
	rerouteOffers = 4
)

// The kinds of routing, as the carrier's page and the tools name them.
const (
	kindOwn        = "own flight"
	kindConnection = "own connection"
	kindPartner    = "partner"
	kindOther      = "other airline"
	tomorrow       = " tomorrow"
)

// wireReaccommodation gives a carrier's reservation system the world it
// moves passengers in.
func (s *Sim) wireReaccommodation(t *host.Tenant) {
	code := t.Carrier.Designator
	t.SetReaccommodation(host.ReaccomWorld{
		Router: func(carrier string, f world.Flight, day time.Time, policy string) irops.Router {
			return &reroutes{s: s, code: carrier, day: day, policy: policy, left: map[string]map[string]int{}}
		},
		Departed: s.segmentDeparted,
		Address: func(carrier string) string {
			return s.carriers[carrier].TTYAddress
		},
		// The ledger counts a carrier's own sale the first time it hears
		// of the record. A booking of the day's fill was counted when the
		// fill wrote it, and the ledger hears of it first when it is moved.
		Known: func(locator string) { s.ledgerSeen.Store(locator, true) },
		Done:  func(r host.Reaccommodated, pass []host.Moved) { s.reaccommodated(code, r, pass) },
		// When a passenger was told of a cancellation, by the world's clock.
		Minute: func() int { return s.minuteOf(code) },
		Now:    func() time.Time { return s.dateOf(code).Add(time.Duration(s.minuteOf(code)) * time.Minute) },
		// A passenger who asks for the money back has it on the scorecard's
		// line of refunds (faresByList). The fare stays in the ledger, on
		// the leg that it was sold for: the ledger does not take the
		// cancelled record for a traveller who cancelled, which would take
		// the fare out of the revenue and count the refund a second time.
		Refunded: func(locator string) { s.refundAsked.Store(locator, true) },
		// The length of a delay from which a passenger may have the money
		// back, by the law that covers the flight (delays.go).
		MayRefund: s.mayRefund,
	})
}

// routings is the ways for a booking that a distribution system holds
// and moves: the same ways, under the standing policy of the carrier
// whose code the cancelled segment is sold under. How far a carrier goes
// for its passengers is the carrier's to say, whoever holds the booking.
func (s *Sim) routings(ctx context.Context, t irops.Trip) ([]irops.Routing, error) {
	// A flight that was put back flies, and a distribution system does not
	// move a passenger off a flight that flies. Its task for the booking
	// stays on its queue for a person, beside the task that the
	// reinstatement put there.
	if f, ok := s.legOf(t.Dead.Carrier, t.Dead.FlightNum, t.Dead.Board); ok && s.reinstatedOf(f) != nil && !s.fateOf(f).Cancelled {
		return nil, nil
	}
	policy := host.ReaccomPartners
	if tn := s.Tenants[t.Dead.Carrier]; tn != nil && tn.ReaccomPolicy() != "" {
		policy = tn.ReaccomPolicy()
	}
	r := &reroutes{s: s, code: t.Dead.Carrier, day: s.dateOf(t.Dead.Carrier), policy: policy, left: map[string]map[string]int{}}
	return r.Routings(ctx, t)
}

// legOf finds the flight of a record's segment: the carrier's own, or one
// that it sells under its code and another flies.
func (s *Sim) legOf(carrier, number, board string) (world.Flight, bool) {
	s.legsOnce.Do(func() {
		s.legs = map[string]world.Flight{}
		for _, fs := range s.timetables() {
			for _, f := range fs {
				s.legs[f.Carrier+strings.TrimLeft(f.Number, "0")+"/"+f.From] = f
				if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" {
					s.legs[f.Marketing+strings.TrimLeft(f.MarketingNumber, "0")+"/"+f.From] = f
				}
			}
		}
	})
	f, ok := s.legs[carrier+strings.TrimLeft(number, "0")+"/"+board]
	return f, ok
}

// segmentDeparted says the flight of a record's segment has left today.
func (s *Sim) segmentDeparted(sg pnr.Segment) bool {
	if sg.WireDate != strings.ToUpper(s.dateOf(sg.Carrier).Format("02Jan")) {
		return false
	}
	f, ok := s.legOf(sg.Carrier, sg.FlightNum, sg.Board)
	if !ok {
		return false
	}
	return s.minuteOf(f.Carrier) >= f.DepMin+s.fateOf(f).DepDelay
}

// reroutes gives the routings for one pass over one cancelled flight. It
// remembers the seats it has offered in the pass, so that 2 parties are
// not sent after the same last seat.
type reroutes struct {
	s      *Sim
	code   string
	day    time.Time
	policy string
	// left is the seats each class of a leg has for the pass, by the
	// leg's key and then the class: what the inventory said when the pass
	// first asked, less what the pass has offered since.
	left map[string]map[string]int
	// found is the ways already worked out in the pass, by the trip: most
	// parties of a flight make the same trip.
	found map[string][]way
}

// cabinTop is the highest class of the cabin a class is paid for.
func cabinTop(class string) string {
	cs := host.ReaccomClasses(class)
	return cs[len(cs)-1]
}

func legKeyOf(x soldAs, date time.Time) string {
	return x.carrier + x.number + "/" + x.f.From + "/" + date.Format("0102")
}

// sold is how a carrier sells a flight to its own passengers: under its
// own number, or under its own code on a flight a partner flies.
type soldAs struct {
	f       world.Flight
	carrier string
	number  string
}

// own says the carrier sells a flight as its own, and under what number.
func (r *reroutes) own(f world.Flight) (soldAs, bool) {
	switch {
	case f.Carrier == r.code:
		return soldAs{f, f.Carrier, f.Number}, true
	case f.Marketing == r.code && f.MarketingNumber != "":
		return soldAs{f, f.Marketing, f.MarketingNumber}, true
	}
	return soldAs{}, false
}

// flown is the flights of a list whose carrier this world flies. A
// world of some of a schedule's carriers has the flights of all of them
// in its markets, and a carrier that is not flown has no seat to ask
// for and nobody to ask.
func (r *reroutes) flown(fs []world.Flight) []world.Flight {
	out := make([]world.Flight, 0, len(fs))
	for _, f := range fs {
		if _, ok := r.s.carriers[f.Carrier]; ok {
			out = append(out, f)
		}
	}
	return out
}

// flies says the day still flies a flight.
func (r *reroutes) flies(f world.Flight) bool {
	if f.Actual != nil && f.Actual.Cancelled {
		return false
	}
	return !r.s.fateOf(f).Cancelled && !r.s.isClosed(f.From, f.To) && !r.s.notFlying(f)
}

// room finds a class with seats for the party on a leg: the passenger's
// own, or the highest of the cabin they paid for. known is false for a
// carrier whose seats this machine cannot read. The engine then asks.
func (r *reroutes) room(x soldAs, date time.Time, own string, seats int) (class string, ok, known bool) {
	t := r.s.Tenants[x.carrier]
	if t == nil || t.Inventory == nil {
		return "", true, false
	}
	key := legKeyOf(x, date)
	if r.left[key] == nil {
		r.left[key] = map[string]int{}
	}
	for _, c := range host.ReaccomClasses(own) {
		n, seen := r.left[key][c]
		if !seen {
			n = 0
			for _, e := range t.Inventory.Availability([]avail.Key{avail.NewKey(x.carrier, x.number, date, x.f.From, x.f.To, c)}, time.Now()) {
				if e.Status == avail.Open {
					n = e.Seats
				}
			}
			if !date.Equal(r.day) {
				n -= r.s.bookedAtMidnight(x.carrier, x.number, x.f.From, c)
			}
			r.left[key][c] = n
		}
		if n >= seats {
			return c, true, true
		}
	}
	return "", false, true
}

// bookedAtMidnight is the passengers that a flight held at midnight in the
// cabin of a class, as the day's fill wrote them. It is 0 on a world with
// no fill.
func (s *Sim) bookedAtMidnight(carrier, number, board, class string) int {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	n := 0
	for c, k := range s.rev.window[legName(carrier, number, board)].Classes {
		if cabinTop(c) == cabinTop(class) {
			n += k
		}
	}
	return n
}

// take counts the seats of a routing that the pass has offered first,
// against every class of the leg's cabin that the pass has read.
func (r *reroutes) take(x soldAs, date time.Time, class string, seats int) {
	if class == "" {
		return
	}
	for c := range r.left[legKeyOf(x, date)] {
		if cabinTop(c) == cabinTop(class) {
			r.left[legKeyOf(x, date)][c] -= seats
		}
	}
}

type way struct {
	legs []soldAs
	kind string
	next bool // tomorrow
	// rank orders the ways of one kind: a time, or a partner's tier and a
	// time.
	rank int
}

// String names a way for a log or a test: its kind and its flights.
func (w way) String() string {
	out := w.kind
	if w.next {
		out += tomorrow
	}
	out += ":"
	for _, x := range w.legs {
		out += " " + x.carrier + x.number
	}
	return out
}

// ways is every way to carry a trip's party under the policy, in the
// carrier's order, before anyone asks whether a way has room. isHeld says
// the record already holds a flight of the trip.
func (r *reroutes) ways(t irops.Trip) (ways []way, isHeld func(world.Flight) bool) {
	s := r.s
	// The present by the day of the carrier whose passengers they are.
	now := s.minuteOf(r.code)
	// When the trip was to begin: the passenger is not moved to a flight
	// that leaves before it.
	start := 0
	held := map[string]bool{}
	for i, sg := range t.Held {
		f, ok := s.legOf(sg.Carrier, sg.FlightNum, sg.Board)
		if i == 0 {
			start = minutesOf(sg.DepartTime)
			if ok {
				start = f.DepMin
			}
		}
		if ok && !(sg.Carrier == t.Dead.Carrier && sg.FlightNum == t.Dead.FlightNum && sg.Board == t.Dead.Board) {
			held[f.Carrier+f.Number+"/"+f.From] = true
		}
	}
	isHeld = func(f world.Flight) bool { return held[f.Carrier+f.Number+"/"+f.From] }
	heldKeys := make([]string, 0, len(held))
	for k := range held {
		heldKeys = append(heldKeys, k)
	}
	sort.Strings(heldKeys)
	trip := fmt.Sprintf("%s/%s/%d/%s", t.Board, t.Off, start, strings.Join(heldKeys, ","))
	if ws, ok := r.found[trip]; ok {
		return ws, isHeld
	}
	// today says a passenger can still take a flight today as the first
	// of a routing. A flight they hold already is theirs to take.
	today := func(f world.Flight) bool {
		if !r.flies(f) {
			return false
		}
		return isHeld(f) || (f.DepMin >= start && now < f.DepMin-checkinCloses)
	}
	// tomorrow says the schedule has a flight on the next day: the record
	// does not cancel it, and the next day of the calendar is 1 of its
	// days.
	tomorrow := func(f world.Flight) bool {
		if f.Actual != nil && f.Actual.Cancelled {
			return false
		}
		day := s.calendarDayOf(f.Carrier)
		return day.IsZero() || f.Flies(day.AddDate(0, 0, 1).Weekday())
	}
	connects := func(f1, f2 world.Flight, asFlown bool) bool {
		wait := f2.DepMin - f1.ArrMin
		if asFlown {
			wait = f2.DepMin + s.fateOf(f2).DepDelay - (f1.ArrMin + s.fateOf(f1).ArrDelay)
		}
		return wait >= s.connectTime(f1, f2) && wait <= rerouteWait
	}
	arrives := func(f world.Flight, asFlown bool) int {
		if asFlown {
			return f.ArrMin + s.fateOf(f).ArrDelay
		}
		return f.ArrMin
	}
	direct := r.flown(s.commerce.pair[t.Board+"/"+t.Off])
	// 1 and 3: the carrier's own flights over the pair.
	for _, f := range direct {
		x, ok := r.own(f)
		if !ok {
			continue
		}
		if today(f) {
			ways = append(ways, way{legs: []soldAs{x}, kind: kindOwn, rank: f.DepMin})
		}
		if tomorrow(f) {
			ways = append(ways, way{legs: []soldAs{x}, kind: kindOwn, next: true, rank: f.DepMin})
		}
	}
	// 2 and 3: 2 of its own flights that connect. For each first flight,
	// the onward flight that lands soonest.
	for _, f1 := range r.flown(s.onwardFrom(t.Board)) {
		x1, ok := r.own(f1)
		if !ok || f1.To == t.Off || f1.To == t.Board {
			continue
		}
		for _, asFlown := range []bool{true, false} {
			if asFlown && !today(f1) {
				continue
			}
			if !asFlown && !tomorrow(f1) {
				continue
			}
			var best *soldAs
			for _, f2 := range r.flown(s.commerce.pair[f1.To+"/"+t.Off]) {
				x2, ok := r.own(f2)
				if !ok || !connects(f1, f2, asFlown) {
					continue
				}
				if asFlown && !r.flies(f2) {
					continue
				}
				if !asFlown && !tomorrow(f2) {
					continue
				}
				if best == nil || arrives(f2, asFlown) < arrives(best.f, asFlown) {
					y := x2
					best = &y
				}
			}
			if best != nil {
				ways = append(ways, way{legs: []soldAs{x1, *best}, kind: kindConnection, next: !asFlown, rank: arrives(best.f, asFlown)})
			}
		}
	}
	// 4 and 5: the other carriers' flights over the pair.
	if r.policy != host.ReaccomOwn {
		for _, f := range direct {
			if _, mine := r.own(f); mine {
				continue
			}
			tier := s.commerce.partners.Rank(r.code, f.Carrier)
			kind := kindPartner
			if tier >= 4 {
				if r.policy != host.ReaccomAny {
					continue
				}
				kind = kindOther
			}
			x := soldAs{f, f.Carrier, f.Number}
			if today(f) {
				ways = append(ways, way{legs: []soldAs{x}, kind: kind, rank: tier*10000 + f.DepMin})
			}
			if tomorrow(f) {
				ways = append(ways, way{legs: []soldAs{x}, kind: kind, next: true, rank: tier*10000 + f.DepMin})
			}
		}
	}
	order := func(w way) int {
		switch {
		case w.kind == kindOwn && !w.next:
			return 0
		case w.kind == kindConnection && !w.next:
			return 1
		case w.kind == kindOwn:
			return 2
		case w.kind == kindConnection:
			return 3
		case w.kind == kindPartner && !w.next:
			return 4
		case w.kind == kindPartner:
			return 5
		case !w.next:
			return 6
		}
		return 7
	}
	sort.SliceStable(ways, func(i, j int) bool {
		if oi, oj := order(ways[i]), order(ways[j]); oi != oj {
			return oi < oj
		}
		if ways[i].rank != ways[j].rank {
			return ways[i].rank < ways[j].rank
		}
		return ways[i].legs[0].number < ways[j].legs[0].number
	})
	if r.found == nil {
		r.found = map[string][]way{}
	}
	r.found[trip] = ways
	return ways, isHeld
}

// Routings implements irops.Router: the first few ways with room for the
// party, in order.
func (r *reroutes) Routings(ctx context.Context, t irops.Trip) ([]irops.Routing, error) {
	ways, isHeld := r.ways(t)
	var out []irops.Routing
	for _, w := range ways {
		if len(out) >= rerouteOffers {
			break
		}
		date := r.day
		if w.next {
			date = r.day.AddDate(0, 0, 1)
		}
		rt := irops.Routing{Kind: w.kind}
		if w.next {
			rt.Kind += tomorrow
		}
		fits := true
		for _, x := range w.legs {
			c := irops.Candidate{Carrier: x.carrier, FlightNum: x.number, Board: x.f.From, Off: x.f.To, Depart: date,
				DepartTime: hhmm(x.f.DepMin), ArriveTime: hhmm(x.f.ArrMin)}
			if !(isHeld(x.f) && !w.next) {
				class, ok, _ := r.room(x, date, t.Dead.Class, t.Seats)
				if !ok {
					fits = false
					break
				}
				c.Class = class
			}
			rt.Legs = append(rt.Legs, c)
		}
		if !fits {
			continue
		}
		if len(out) == 0 {
			for i, x := range w.legs {
				r.take(x, date, rt.Legs[i].Class, t.Seats)
			}
		}
		out = append(out, rt)
	}
	return out, nil
}

// costOtherCarriers is the scorecard's line for what a carrier pays the
// carriers that now fly the passengers of its cancelled flights.
const costOtherCarriers = "seats on other carriers"

// onAnotherCarrier says a kind of routing is a seat that another carrier
// sells: a partner's or another airline's, today or tomorrow.
func onAnotherCarrier(kind string) bool {
	return strings.HasPrefix(kind, kindPartner) || strings.HasPrefix(kind, kindOther)
}

// cancelledFlight is what the scorecard counts for a cancelled flight:
// the passengers that the flight had when it was cancelled, the refunds,
// and what the carrier pays the other carriers that now fly its
// passengers. booked is the count of the seats sold, as booked gives it.
//
// A carrier that has the list of what became of the flight's passengers
// is charged by the list (faresByList). A carrier with no list is charged
// the world's flat share: a quarter of the fares are refunded. A carrier
// on its own node has no list here, and a world with no reaccommodation
// has none. A flight whose first pass has not read the book has none yet.
//
// The passengers are owed for the cancellation, also those whom the
// carrier has moved since. The count of the seats sold is the larger of
// the inventory's and the ledger's. The inventory gives up the seat of
// each passenger who is moved, so where the ledger has fewer passengers
// than the flight had, that count falls with each move. The list has what
// the carrier's book held when the first pass read it.
//
// home is the passengers of the list who were told of the cancellation
// before they left for the airport. They do not come to the counter, and
// the agents there do not rebook them.
func (s *Sim) cancelledFlight(f world.Flight, booked int) (had, home int, refunds, others int64, list []host.Moved) {
	fares := s.legRevenue(f)
	if t := s.Tenants[f.Carrier]; t != nil && !s.External(f.Carrier) {
		if r, ok := t.ReaccommodationOf(f); ok && r.Seats+r.Elsewhere > 0 {
			refunds, others = faresByList(fares, r, func(flown string) int {
				if s.commerce == nil {
					return partners.InterlineCharge
				}
				return s.commerce.charge(f.Carrier, flown)
			})
			// The bookings held elsewhere whose passengers have answered
			// through their agencies: a passenger with the money back, or
			// with no flight, has the fare back in full, and one who keeps
			// a flight has none back. faresByList took a quarter of each.
			back, left, kept := s.heldSeats(f, heldCancelled)
			refunds += elsewhereRefunds(fares, r.Seats+r.Elsewhere, back, left, kept)
			return max(booked, r.Seats+r.Elsewhere), r.Home, refunds, others, r.List
		}
	}
	return booked, 0, int64(float64(fares) * refundShare), 0, nil
}

// faresByList divides a cancelled flight's fares by the list of what
// became of its passengers. The fares are split by seats. The share of a
// group of passengers is the leg's fares times the group's seats over the
// seats that the flight has in the list: the carrier's own and those held
// elsewhere.
//
//   - A passenger who is left with no seat has the fare back in full.
//   - A passenger on the carrier's own flight keeps the ticket, and the
//     carrier keeps the fare. That flight is today's, a connection's or
//     tomorrow's.
//   - A passenger on another carrier's flight travels on the first
//     carrier's ticket. The first carrier pays the other as the world
//     has it for any coupon that another carrier flies: the coupon's share
//     of the fare, less the service charge that the 2 carriers have
//     agreed (commerce.charge). The coupon's share is the passenger's
//     share of the cancelled leg's fares. That is the world's
//     simplification: an airline pays by the agreement, which can be the
//     other carrier's own fare.
//   - A booking that a distribution system holds is moved by that system,
//     and the list does not say where it went. A quarter of its share is
//     refunded, as for a flight with no list. A booking that no pass has
//     reached yet is charged the same.
//   - A passenger who was moved and asked for the money back has the
//     fare of the cancelled leg back in full, as one who is left. The
//     carrier does not pay another carrier for a seat that the passenger
//     gave up. A passenger asks when a notice has the new flight, or at
//     the airport when no notice came (host/notices.go).
//
// charge is the service charge for a carrier that flies, in hundredths of
// a percent.
func faresByList(fares int64, r host.Reaccommodated, charge func(flown string) int) (refunds, others int64) {
	total := r.Seats + r.Elsewhere
	if total <= 0 {
		return 0, 0
	}
	share := func(seats int) int64 { return fares * int64(seats) / int64(total) }
	refunds = share(r.Left) + refundsAsked(fares, r)
	waiting := max(r.Seats-r.Moved-r.Left-r.Refunded, 0)
	refunds += int64(float64(share(r.Elsewhere+waiting)) * refundShare)
	for _, due := range billsOfMoved(movedByList(r), share, charge) {
		others += due
	}
	return refunds, others
}

// movedByList is the seats of a cancelled flight's passengers on each
// other carrier that now flies them.
func movedByList(r host.Reaccommodated) map[string]int {
	seats := map[string]int{}
	for _, m := range r.List {
		if m.Left == "" && !m.Refunded && onAnotherCarrier(m.Kind) {
			seats[m.Carrier] += m.Seats
		}
	}
	return seats
}

// billsByList is what each other carrier bills the carrier of a cancelled
// flight for the passengers that it now flies, in cents.
func billsByList(fares int64, r host.Reaccommodated, charge func(flown string) int) map[string]int64 {
	total := r.Seats + r.Elsewhere
	if total <= 0 {
		return nil
	}
	return billsOfMoved(movedByList(r), func(seats int) int64 { return fares * int64(seats) / int64(total) }, charge)
}

// billsOfMoved is the money of the passengers whom a carrier moved to
// other carriers: what each carrier that flies them bills the first
// carrier, in cents. seats is the seats on each carrier, and share the
// fares of so many seats.
//
// The money is that of a coupon that the first carrier issued and another
// carrier flew (internal/laws, share.go): the carrier that flew has the
// value less the charge that the 2 carriers have agreed, and it bills the
// first carrier that amount. The first carrier keeps the charge. Until 31
// December 2026 the first carrier had the bill as a cost, and no carrier
// had it as revenue: the money left the world.
//
// A party that the list puts on no named carrier (a flight that another
// carrier flies under the first carrier's own code) costs the same, under
// the name "". No carrier of the world has that bill.
func billsOfMoved(seats map[string]int, share func(seats int) int64, charge func(flown string) int) map[string]int64 {
	const first = "the carrier that moved them"
	out := map[string]int64{}
	for flown, n := range seats {
		value := share(n)
		money := laws.Money{ID: first + " to " + flown, State: laws.MoneyPriced, Issued: first, Flies: flown, Flight: "moved", Board: "-",
			Value: value, Charge: charge(flown)}
		if flown == "" {
			money.Flies = "a carrier that the list does not name"
		}
		money, _, _, err := laws.MoneyMoves(money, laws.MoneySell, laws.MoneyFacts{Fare: value, Seat: true})
		if err != nil {
			continue
		}
		_, _, lines, err := laws.MoneyMoves(money, laws.MoneyEarn, laws.MoneyFacts{Left: true, Lifted: true, Flew: money.Flies, Number: "moved"})
		if err != nil {
			continue
		}
		for _, l := range lines {
			if l.Account == laws.AccountBill {
				out[flown] += l.Amount
			}
		}
	}
	return out
}

// refundsAsked is the fares that the passengers of a cancelled flight
// have back because they asked: the share of the flight's fares of the
// seats of the parties that were moved and asked for the money back. It
// is of the cancelled leg, and of no other leg of a booking.
func refundsAsked(fares int64, r host.Reaccommodated) int64 {
	total := r.Seats + r.Elsewhere
	if total <= 0 {
		return 0
	}
	return fares * int64(r.Refunded) / int64(total)
}

// minutesOf reads a record's HHMM as minutes of the day.
func minutesOf(hhmm string) int {
	n, err := strconv.Atoi(hhmm)
	if err != nil || len(hhmm) != 4 {
		return 0
	}
	return n/100*60 + n%100
}

// reaccommodated hears the end of a pass: the count, and a line on the
// carrier's tape for whoever runs it.
func (s *Sim) reaccommodated(code string, r host.Reaccommodated, pass []host.Moved) {
	moved, left := 0, 0
	for _, m := range pass {
		if m.Left != "" {
			left += m.Seats
			continue
		}
		moved += m.Seats
		s.Rebooked.Add(1)
		s.Stats.OnRebooked()
		// The involuntary reissue of a booking that held a ticket, counted
		// with those of the distribution systems' engines (irops.go).
		if m.Reissued {
			s.Exchanged.Add(1)
		}
	}
	if s.Airline == nil || len(pass) == 0 {
		return
	}
	text := fmt.Sprintf("%s %s-%s: %d of the %d passengers in our own book have another flight (%s)", shortFlight(r.Flight), r.Board, r.Off, r.Moved, r.Seats, kindsText(r.ByKind))
	if r.Left > 0 {
		text += fmt.Sprintf("; %d have none under the policy %q", r.Left, r.Policy)
	}
	// What the passengers were told, and what those with a new flight
	// answered.
	if r.Told > 0 {
		text += fmt.Sprintf("; %d were told, %d of them before they left home", r.Told, r.Home)
	}
	if r.ToAnswer > 0 {
		text += fmt.Sprintf("; %d were not told and answer at the airport", r.ToAnswer)
	}
	if len(r.Answers) > 0 {
		text += "; answers: " + kindsText(r.Answers)
	}
	if r.Refunded > 0 {
		text += fmt.Sprintf("; %d asked for the money back", r.Refunded)
	}
	// working says that a party of the pass asked for another flight, and
	// is still to be tried.
	s.Airline.Emit(code, "incident", text, map[string]any{"flight": r.Flight, "board": r.Board, "moved": r.Moved, "left": r.Left, "policy": r.Policy,
		"told": r.Told, "home": r.Home, "to_answer": r.ToAnswer, "refunded": r.Refunded, "working": r.Working})
}

// shortFlight is a flight number without the zeros that fill it out.
func shortFlight(number string) string {
	if len(number) < 3 {
		return number
	}
	return number[:2] + strings.TrimLeft(number[2:], "0")
}

// kindsText is the seats by kind of routing, the most first.
func kindsText(by map[string]int) string {
	if len(by) == 0 {
		return "none moved"
	}
	kinds := make([]string, 0, len(by))
	for k := range by {
		kinds = append(kinds, k)
	}
	sort.Slice(kinds, func(i, j int) bool {
		if by[kinds[i]] != by[kinds[j]] {
			return by[kinds[i]] > by[kinds[j]]
		}
		return kinds[i] < kinds[j]
	})
	parts := make([]string, len(kinds))
	for i, k := range kinds {
		parts[i] = fmt.Sprintf("%d %s", by[k], k)
	}
	return strings.Join(parts, ", ")
}

// reaccomView is what a seat reads: the carrier's policy, the day's
// cancelled flights with what became of their passengers, and the sum.
type reaccomView struct {
	Carrier  string   `json:"carrier"`
	Policy   string   `json:"policy"`
	Policies []string `json:"policies"`
	// What the policies mean, and the kinds of routing, for a reader who
	// has not seen the page.
	Meaning string `json:"meaning"`
	// The sums over the day's cancelled flights: the seats in the
	// carrier's own book, the seats moved, by kind, and the seats left.
	Cancelled int            `json:"cancelled"`
	Seats     int            `json:"seats"`
	Moved     int            `json:"moved"`
	ByKind    map[string]int `json:"by_kind"`
	Left      int            `json:"left"`
	Working   int            `json:"working"`
	// Reinstated is the flights of the list that were put back. The sums
	// have the passengers of such a flight who were moved, and not those
	// who stayed on it.
	Reinstated int `json:"reinstated"`
	// Reissued is the bookings whose tickets the carrier reissued for the
	// flights that they now hold.
	Reissued int `json:"reissued"`
	// Notices is what the carrier told its passengers today, by channel
	// and by kind, the passengers whom it could not reach and why, and
	// what the passengers answered. Told is the passengers of the
	// cancelled flights whom a notice reached, and Home those of them who
	// were told before they left home. ToAnswer is the passengers with a
	// new flight who were not told and have not been to the airport yet.
	// Refunded is the passengers who asked for the money back, and
	// RefundAsked the fares that they have back, in cents.
	Notices     host.Notices          `json:"notices"`
	Told        int                   `json:"told"`
	Home        int                   `json:"home"`
	ToAnswer    int                   `json:"to_answer"`
	Refunded    int                   `json:"refunded"`
	RefundAsked int64                 `json:"refund_asked"`
	Flights     []host.Reaccommodated `json:"flights"`
	// NoShows is the passengers who did not come for a flight that left,
	// with the carrier's policy for their later flights.
	NoShows noShowView `json:"no_shows"`
	// Delays is the flights whose announced delay let the passengers ask
	// for the money back, and what the passengers answered (delays.go).
	Delays delaysView `json:"delays"`
	// Distribution is the passengers that distribution systems hold on the
	// cancelled and the delayed flights: who told them, after how long,
	// and what they answered through their agencies (agencies.go).
	Distribution heldView `json:"distribution"`
}

// noShowView is the day's passengers who did not come, as a seat reads
// them: the policy, the choices, and the counts (host.NoShowMeaning).
type noShowView struct {
	Policy   string   `json:"policy"`
	Policies []string `json:"policies"`
	host.NoShowCounts
}

const reaccomMeaning = "own: the carrier's own flights, direct or over a connection, today or tomorrow. partners: and its joint venture, codeshare and alliance partners. any: and every other carrier. A booking that a distribution system holds is moved by that system and is counted in elsewhere. left is the passengers still on the cancelled flight for whom a pass found no flight, and on_flight those that no pass has come to: on_flight, moved, left and refunded add up to seats at each moment. A flight that was put back and cancelled again counts each booking 1 time: seats has the bookings that were moved the first time and those that are on it the second time. notices is what the carrier told its passengers: sent by channel (1 notice for each contact of a booking), passengers whom the notices were for, not_reached by reason, and answers by kind. The policy of the notices is at once (the passengers hear of a cancellation when the airport does), with the flight (they hear when they have a new flight, or when none is found) or nobody. told is the passengers of cancelled flights whom a notice reached, and home those who were told before they left home: the agents at the airport do not rebook them, and they are owed no meal. A passenger with a new flight accepts it, asks for another flight, or asks for the money back, whether the passenger was told or not: refunded is those passengers and refund_asked their fares of the cancelled leg in cents, which are on the scorecard's line refunds. A passenger who was told answers at once. A passenger who was not told answers at the airport, and holds the new seats until then: to_answer is those passengers. A passenger who asks for the money back when checked in for the new flight is taken off that flight first. A passenger who asks after flying the new flight has no refund, with the answer refund: none, the passenger is on the flight. With a flight, coupons is the tickets of each booking as they are now: each ticket as the flights of its coupons with the status of each, a ticket that was issued in exchange marked new, and equal tickets counted. delays is the flights whose announced delay is long enough for the money back: a departure 5 hours late under Regulation 261 and where no rule is in force, and an arrival 3 hours late on a domestic flight of the United States or 6 hours on an international one. A passenger of such a flight accepts the new time, asks for another flight that lands sooner, or asks for the money back, at the same shares whether the passenger was told or not. delays has flights, passengers (the seats of the own book on them), connecting (passengers whose connection the delay breaks: they do not answer), told, answers by kind, to_answer, refunded with refund_asked in cents (on the scorecard's line refunds), moved with by_kind, and list with each flight. With a flight that is delayed and not cancelled, the answer is that flight with each booking under list. distribution is the bookings that agencies made through a distribution system on those flights. The system puts the change on the agency's queue, and the agency tells its customer after some minutes: minutes has them by the kind of agency (ota, tmc, agency). The carrier tells such a passenger itself, under its tell policy, when its copy of the booking has a contact. distribution has bookings, passengers, told, by (passengers by who told them first: carrier, agency, or airport for nobody before the airport), to_tell, after_min (the mean minutes from the task on the queue to the first word), answers by kind, refunded, left (passengers for whom the system found no flight), kinds with the same by the kind of agency, and list with each booking. " + host.CouponMeaning + " no_shows: " + host.NoShowMeaning

// Reaccommodation implements airline.Passengers: the carrier's cancelled
// flights and their passengers, or one flight with each booking.
func (w seatWorld) Reaccommodation(carrier, flight, board string) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	t, ok := s.Tenants[code]
	if !ok || t.ReaccomPolicy() == "" {
		return nil, false
	}
	if flight != "" {
		f, ok := w.findFlight(code, flight, board)
		if !ok {
			return nil, false
		}
		r, ok := t.ReaccommodationOf(f)
		if !ok {
			// A flight with a long delay has the answers of its bookings.
			if d, ok := t.DelayOf(f); ok {
				return d, true
			}
			return nil, false
		}
		return r, true
	}
	v := reaccomView{Carrier: code, Policy: t.ReaccomPolicy(), Policies: host.ReaccomPolicies(), Meaning: reaccomMeaning, ByKind: map[string]int{}}
	v.Flights = t.Reaccommodation(false)
	v.Notices, _ = t.Notices()
	v.NoShows = noShowView{Policy: t.NoShowPolicy(), Policies: host.NoShowPolicies(), NoShowCounts: t.NoShows()}
	v.Delays = w.delaysOf(code, t)
	v.Distribution = s.heldOf(code, nil, true)
	if len(v.Distribution.List) > 200 {
		v.Distribution.List = v.Distribution.List[:200]
	}
	for _, r := range v.Flights {
		v.Told += r.Told
		v.Home += r.Home
		v.ToAnswer += r.ToAnswer
		v.Refunded += r.Refunded
		if f, ok := w.findFlight(code, r.Flight, r.Board); ok {
			v.RefundAsked += refundsAsked(s.legRevenue(f), r)
		}
		if r.Reinstated {
			v.Reinstated++
			v.Seats += r.Moved
		} else {
			v.Cancelled++
			v.Seats += r.Seats
		}
		v.Moved += r.Moved
		v.Left += r.Left
		v.Reissued += r.Reissued
		for k, n := range r.ByKind {
			v.ByKind[k] += n
		}
		if r.Working {
			v.Working++
		}
	}
	return v, true
}

// actPassengers is the passengers' lever. done is false for a kind that
// is not it.
func (w seatWorld) actPassengers(ctx context.Context, code string, a airline.Action) (result string, done bool, err error) {
	if a.Kind == "tell" {
		// Whether and when the carrier tells its passengers of a
		// cancellation: a policy of the carrier, for the day to come.
		policy := strings.ToLower(strings.TrimSpace(a.Policy))
		if err := w.s.Tenants[code].SetTellPolicy(policy); err != nil {
			return "", true, err
		}
		return fmt.Sprintf("the passengers of a cancelled flight are now told %q", policy), true, nil
	}
	if a.Kind == "noshow" {
		// What the carrier does with the later flights of a passenger who
		// did not come: a policy of the carrier, for the flights that are
		// still to leave.
		policy := strings.ToLower(strings.TrimSpace(a.Policy))
		if err := w.s.Tenants[code].SetNoShowPolicy(policy); err != nil {
			return "", true, err
		}
		if policy == host.NoShowKeeps {
			return "a passenger who does not come for a flight now keeps the later flights of the booking: the policy is \"keep the rest\"", true, nil
		}
		return "a passenger who does not come for a flight now loses the later flights of the booking, and the seats go back to sale: the policy is \"cancel the rest\"", true, nil
	}
	if a.Kind != "reaccommodate" {
		return "", false, nil
	}
	s := w.s
	t := s.Tenants[code]
	policy := strings.ToLower(strings.TrimSpace(a.Policy))
	if t == nil || t.ReaccomPolicy() == "" {
		return "", true, fmt.Errorf("%s moves no passengers here", code)
	}
	if a.Flight == "" {
		// The standing policy, for the cancellations to come.
		if policy == "" {
			return "", true, fmt.Errorf("a policy is needed: %s", strings.Join(host.ReaccomPolicies(), ", "))
		}
		if err := t.SetReaccomPolicy(policy); err != nil {
			return "", true, err
		}
		return fmt.Sprintf("the passengers of a cancelled flight now go under the policy %q", policy), true, nil
	}
	f, err := w.flightToday(code, a.Flight, a.Board)
	if err != nil {
		return "", true, err
	}
	res, moves, err := s.reaccommodateAgain(t, f, policy)
	if err != nil {
		return "", true, err
	}
	airline.Made(ctx, moves...)
	return res, true, nil
}

// passWait is how long the reaccommodate lever waits, by the wall clock,
// for the pass that it asked for. A test shortens it.
var passWait = 10 * time.Second

// reaccommodateAgain is the reaccommodate lever for 1 flight: a pass over
// the passengers who are still on a cancelled flight, under a policy. It
// waits for the pass and answers with what the pass did: each booking that
// went from left to moved is a move of the machine of the passenger of a
// disrupted leg (laws.Disrupted). A pass that moved nobody is that
// machine's refusal, and so is a pass over a flight that is not cancelled.
// Until 31 December 2026 the lever answered that the passengers were tried
// again, whatever the pass then did.
func (s *Sim) reaccommodateAgain(t *host.Tenant, f world.Flight, policy string) (string, []laws.Made, error) {
	code, name := f.Carrier, flightName(f)
	// The subject is 1 thing, so that the sentence of a refusal reads: "the
	// group of passengers of BA0100 from XAA is moved and cannot be moved".
	who := "the group of passengers of " + flightSubject(f)
	if !t.Cancelled(f, s.dateOf(code)) {
		fate := s.fateOf(f)
		_, err := laws.Passenger{Booking: who, Is: laws.OnTheFlight, DepDelay: fate.DepDelay, ArrDelay: fate.ArrDelay}.Ask(laws.MoveToAnother)
		return "", nil, err
	}
	before, _ := t.ReaccommodationOf(f)
	was := map[string]host.Moved{}
	for _, m := range before.List {
		was[m.Locator] = m
	}
	if err := t.Reaccommodate(f, s.dateOf(code), policy); err != nil {
		return "", nil, err
	}
	if policy == "" {
		policy = t.ReaccomPolicy()
	}
	after := before
	for until := time.Now().Add(passWait); time.Now().Before(until); time.Sleep(5 * time.Millisecond) {
		if after, _ = t.ReaccommodationOf(f); after.Passes > before.Passes && !after.Working {
			break
		}
	}
	if after.Passes <= before.Passes || after.Working {
		return "", nil, fmt.Errorf("the pass over %s under the policy %q is still at work: read reaccommodation for what it does", name, policy)
	}
	var moves []laws.Made
	seats := 0
	for _, m := range after.List {
		if prev, had := was[m.Locator]; m.Left != "" || m.Refunded || (had && prev.Left == "") {
			continue
		}
		seats += m.Seats
		moves = append(moves, laws.Made{Class: laws.ClassCoupon, Subject: "booking " + m.Locator + " of " + flightSubject(f), Was: laws.PaxLeft, On: laws.MoveToAnother, Is: laws.PaxMoved,
			What: fmt.Sprintf("%d passengers, %s: %s", m.Seats, m.Kind, strings.Join(m.To, ", "))})
	}
	if len(moves) == 0 {
		if after.Left == 0 {
			return "", nil, laws.Disrupted.Refuse(who, laws.PaxMoved, laws.MoveToAnother, fmt.Sprintf("nobody is left on the flight: %d of the %d passengers of our own book have another flight, and %d have the money back", after.Moved, after.Seats, after.Refunded))
		}
		return "", nil, laws.Disrupted.Refuse(who, laws.PaxLeft, laws.MoveToAnother, fmt.Sprintf("the pass found no way with room under the policy %q: %d passengers are still left", policy, after.Left))
	}
	return fmt.Sprintf("%d passengers of %s in %d bookings have another flight under the policy %q (%s); %d are still left. Read reaccommodation for each booking", seats, name, len(moves), policy, kindsText(after.ByKind), after.Left), moves, nil
}
