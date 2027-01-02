package sim

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/groups"
)

// The groups, from the request to the books. Every request of a seat
// goes through the world's own server, as a page's or a model's does.
//
// One carrier's day is filled after 2 days of burn-in, in a world where
// groups ask for space. No seat saw the groups of the first day, so each
// has its default answer. The desk lists the day's requests with what it
// knows of each flight, and the totals of the day. Each group that holds
// seats has a record in the carrier's book, with the passengers who fly
// by name at the fare that was agreed. The scorecard has the same
// totals.
//
// The groups of the next day ask today. With no seat on pricing each is
// answered at once with its default. A seat then takes pricing and is
// asked the groups of the day after: each request is a decision with 3
// options and the default. The seat refuses 1, accepts 1 and makes a
// counter-offer to 1, and leaves the others. The day's fill then has the
// accepted group at its quote, has the counter-offer's group at the
// counter-offer's price when the group pays that much, has no seat for
// the refused group, and gives the others their default.
func TestTheGroupsFromTheRequestToTheBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and fills 3 days")
	}
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 2, Groups: true, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// The clock is at 00:00 before the world sells anything: see
	// TestTheRevenueDeskFromTheLeversToTheNextWindow.
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take(code, "an analyst")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, into any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rd = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == 200 && into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body.String())
			}
		}
		return rec.Code, rec.Body.String()
	}
	desk := func() *RevGroups {
		t.Helper()
		var d RevDesk
		if c, body := call("GET", "/carrier/"+code+"/rm?limit=1", nil, &d); c != 200 {
			t.Fatalf("the desk: %d %s", c, body)
		}
		if d.Groups == nil {
			t.Fatal("the desk has no groups in a world with groups")
		}
		return d.Groups
	}
	day := s.today()

	// Today's groups: the requests that the day's flights draw, each with
	// its default answer.
	g := desk()
	asked := s.groupRequests(code, day)
	if len(asked) < 2 || len(g.Requests) != len(asked) || g.Today.Asked != len(asked) {
		t.Fatalf("%d groups ask %s for today, the desk lists %d and counts %d; want 2 or more, and the same", len(asked), code, len(g.Requests), g.Today.Asked)
	}
	if g.Words == "" || g.Today.Accepted+g.Today.Countered+g.Today.Refused != g.Today.Asked {
		t.Errorf("the day's answers: %+v", g.Today)
	}
	var held, seats, early, late, flown int
	var fares int64
	names := map[string]GroupLine{}
	requests := map[string]groups.Request{}
	for i, l := range g.Requests {
		if l.ID != asked[i].ID || l.Day != day || l.Answer != l.Default || l.Answer == "" || l.Expected != asked[i].Expected() {
			t.Errorf("request %d on the desk is %+v; the request is %+v", i, l, asked[i])
		}
		if l.MinFare != asked[i].MinFare(l.Cabin) || l.CounterPrice != asked[i].CounterPrice(l.Cabin) || l.Displaced != asked[i].Displaced(l.Cabin) || l.Default != asked[i].Default(l.Cabin) {
			t.Errorf("request %d: the desk works out %d displaced, %d and %d cents, and %s for the cabin %+v", i, l.Displaced, l.MinFare, l.CounterPrice, l.Default, l.Cabin)
		}
		if l.Cabin.Seats <= 0 || l.Cabin.Booked <= 0 {
			t.Errorf("request %d: the desk knows %+v of the flight after 2 days were sold", i, l.Cabin)
		}
		if !l.Held {
			continue
		}
		e, la, _ := asked[i].Outcome()
		held, seats, early, late, flown = held+1, seats+l.Size, early+e, late+la, flown+l.Size-e-la
		fares += l.Fare * int64(l.Size-e)
		names[l.Name], requests[l.Name] = l, asked[i]
	}
	if held == 0 {
		t.Fatal("no group holds seats today: the test needs 1 or more")
	}
	if g.Today.Groups != held || g.Today.Seats != seats || g.Today.Early != early || g.Today.Late != late || g.Today.Passengers != flown || g.Today.Fares != fares || g.Today.TooLate > late {
		t.Errorf("the day's groups did %+v; want %d groups, %d seats, %d and %d given back, %d passengers and %d cents", g.Today.GroupSales, held, seats, early, late, flown, fares)
	}
	// The carrier's book has each group that flies, by name.
	recs, err := s.Tenants[code].Store.ListPNRs(ctx, 1<<22)
	if err != nil {
		t.Fatal(err)
	}
	inBook := 0
	for _, r := range recs {
		if r.Group == nil {
			continue
		}
		l, ok := names[r.Group.Name]
		e, la, _ := requests[r.Group.Name].Outcome()
		if !ok || len(r.Passengers) != l.Size-e-la || r.Group.Size != len(r.Passengers) || r.Pricing == nil || r.Pricing.Base != l.Fare*int64(len(r.Passengers)) ||
			r.Segments[0].FlightNum != l.Flight || r.Segments[0].Board != l.From || r.Segments[0].Seats != len(r.Passengers) {
			t.Errorf("the record of the group %s has %d passengers priced %+v on %s; the request is %+v", r.Group.Name, len(r.Passengers), r.Pricing, r.Segments[0].Describe(), l)
		}
		inBook += len(r.Passengers)
	}
	if inBook != flown {
		t.Errorf("the book has %d group passengers, and the desk %d", inBook, flown)
	}
	// The scorecard has the day's groups.
	var st struct {
		Score airline.Scorecard `json:"score"`
	}
	if c, body := call("GET", "/carrier/"+code+"/state", nil, &st); c != 200 {
		t.Fatalf("the state: %d %s", c, body)
	}
	if sg := st.Score.Sales.Groups; sg == nil || sg.Asked != g.Today.Asked || sg.Accepted != g.Today.Accepted || sg.Countered != g.Today.Countered || sg.Refused != g.Today.Refused || sg.Declined != g.Today.Declined ||
		sg.Groups != held || sg.Seats != seats || sg.Early != early || sg.Late != late || sg.TooLate != g.Today.TooLate || sg.Passengers != flown || sg.Fares != fares {
		t.Errorf("the scorecard's groups are %+v; the desk has %+v", sg, g.Today)
	}

	// A trial sells the booking windows of the next days to the travellers
	// who book alone. It holds no group, and it answers no group of a day
	// that no seat was asked about yet.
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"overbook": 0.5, "days": 2}, nil); c != 200 {
		t.Fatalf("a trial: %d %s", c, body)
	}
	s.grp.mu.Lock()
	early1, early2 := s.grp.days[day+1][code], s.grp.days[day+2][code]
	s.grp.mu.Unlock()
	if early1 != nil || early2 != nil {
		t.Fatalf("a trial answered the groups of the next days: %d and %d requests", len(early1), len(early2))
	}

	// Tomorrow's groups ask today. No seat holds pricing: each is
	// answered with its default, and no decision is opened.
	s.askGroups(ctx, day+1)
	answered := func(lines []GroupLine) int {
		n := 0
		for _, l := range lines {
			if l.Answer != "" {
				n++
			}
		}
		return n
	}
	for wait := time.Now().Add(worldWait); ; time.Sleep(20 * time.Millisecond) {
		if g = desk(); len(g.Tomorrow) > 0 && answered(g.Tomorrow) == len(g.Tomorrow) {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("tomorrow's %d groups were not all answered: %d", len(g.Tomorrow), answered(g.Tomorrow))
		}
	}
	for _, l := range g.Tomorrow {
		if l.Answer != l.Default || l.Day != day+1 {
			t.Errorf("with no seat on pricing the group %s has the answer %q, and the default is %q", l.Name, l.Answer, l.Default)
		}
		// What the desk knows of the flight is what today's fill did.
		s.rev.mu.RLock()
		r := s.rev.window[legName(code, l.Flight, l.From)]
		s.rev.mu.RUnlock()
		if l.Cabin.Seats != r.MainSeats || l.Cabin.Booked != r.MainBooked || r.MainSeats <= 0 {
			t.Errorf("the group %s asks for a flight that held %d bookings in %d seats today, and the desk knows %+v", l.Name, r.MainBooked, r.MainSeats, l.Cabin)
		}
	}
	if inbox := s.Airline.Inbox(code); len(inbox) != 0 {
		t.Fatalf("%d decisions were opened with no seat on pricing", len(inbox))
	}
	// A day is asked 1 time.
	s.askGroups(ctx, day+1)
	if again := desk(); len(again.Tomorrow) != len(g.Tomorrow) {
		t.Errorf("tomorrow was asked 2 times: %d requests, then %d", len(g.Tomorrow), len(again.Tomorrow))
	}

	// The seat takes pricing, and is asked the groups of the day after.
	if c, body := call("POST", "/carrier/"+code+"/departments", map[string]any{"department": "pricing", "manual": true}, nil); c != 200 {
		t.Fatalf("departments: %d %s", c, body)
	}
	want := s.groupRequests(code, day+2)
	if len(want) < 3 {
		t.Fatalf("%d groups ask for the day after tomorrow: the test needs 3", len(want))
	}
	s.askGroups(ctx, day+2)
	var inbox []airline.Decision
	for wait := time.Now().Add(worldWait); len(inbox) < len(want); time.Sleep(20 * time.Millisecond) {
		inbox = s.Airline.Inbox(code)
		if time.Now().After(wait) {
			t.Fatalf("%d decisions were opened for %d groups", len(inbox), len(want))
		}
	}
	// A day is asked 1 time: no second decision is opened for a group.
	s.askGroups(ctx, day+2)
	// A window for a thing that must not come: a second decision for a group.
	time.Sleep(300 * time.Millisecond)
	if n := len(s.Airline.Inbox(code)); n != len(want) {
		t.Fatalf("after the day was asked again the inbox has %d decisions for %d groups", n, len(want))
	}
	lines := func() map[string]GroupLine {
		out := map[string]GroupLine{}
		for _, l := range s.groupLines(code, day+2) {
			s.grp.mu.Lock()
			out[l.Name] = *l
			s.grp.mu.Unlock()
		}
		return out
	}
	open := lines()
	byName := map[string]airline.Decision{}
	for _, d := range inbox {
		var of *GroupLine
		for name, l := range open {
			if strings.Contains(d.Title, "The group "+name+" asks for") {
				l := l
				of = &l
			}
		}
		if of == nil {
			t.Fatalf("a decision is of no group of the day: %q", d.Title)
		}
		if d.Department != "pricing" || d.Default != of.Default || len(d.Options) != 3 || d.Options[0].Key != groups.Accept || d.Options[1].Key != groups.Counter || d.Options[2].Key != groups.Refuse ||
			d.Flight != code+of.Flight || d.Board != of.From || d.Size != 0 || of.Answer != "" || of.Held {
			t.Errorf("the decision %+v for the request %+v", d, of)
		}
		byName[of.Name] = d
	}
	if len(byName) != len(want) {
		t.Fatalf("%d groups have a decision, of %d", len(byName), len(want))
	}
	decide := func(l groups.Request, option string) {
		t.Helper()
		if c, body := call("POST", "/carrier/"+code+"/decide", map[string]string{"id": byName[l.Name].ID, "option": option}, nil); c != 200 {
			t.Fatalf("decide %s for %s: %d %s", option, l.Name, c, body)
		}
		for wait := time.Now().Add(worldWait); lines()[l.Name].Answer == ""; time.Sleep(20 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatalf("the answer %s for %s was not kept", option, l.Name)
			}
		}
	}
	decide(want[0], groups.Refuse)
	decide(want[1], groups.Accept)
	decide(want[2], groups.Counter)
	now := lines()
	if l := now[want[0].Name]; l.Answer != groups.Refuse || l.Held {
		t.Errorf("the refused group: %+v", l)
	}
	if l := now[want[1].Name]; l.Answer != groups.Accept || !l.Held || l.Fare != want[1].Quote {
		t.Errorf("the accepted group: %+v, want it held at %d", l, want[1].Quote)
	}
	third := now[want[2].Name]
	if takes := want[2].Takes(third.CounterPrice); third.Answer != groups.Counter || third.Held != takes || (takes && third.Fare != third.CounterPrice) || third.CounterPrice <= want[2].Quote {
		t.Errorf("the group with a counter-offer of %d over its quote of %d: %+v; the group takes it: %v", third.CounterPrice, want[2].Quote, third, takes)
	}
	// The desk has the day after tomorrow's answers when that day is
	// tomorrow. The fill of that day holds the groups by the answers, and
	// answers the open requests with their defaults.
	holds := map[string]int64{}
	for _, h := range s.groupsFor(day + 2)(code) {
		holds[h.Name] = h.Fare
		if h.Due != groups.NamesDue || h.Size <= 0 || h.Early+h.Late > h.Size {
			t.Errorf("the fill's group %+v", h)
		}
	}
	if _, ok := holds[want[0].Name]; ok {
		t.Errorf("the fill holds seats for the refused group")
	}
	if holds[want[1].Name] != want[1].Quote {
		t.Errorf("the fill holds the accepted group at %d, want %d", holds[want[1].Name], want[1].Quote)
	}
	if fare, ok := holds[want[2].Name]; ok != third.Held || fare != third.Fare {
		t.Errorf("the fill holds the group with the counter-offer: %v at %d; want %v at %d", ok, fare, third.Held, third.Fare)
	}
	for _, r := range want[3:] {
		l := lines()[r.Name]
		if _, ok := holds[r.Name]; l.Answer != l.Default || ok != l.Held {
			t.Errorf("the group %s that the seat left open: %+v, held by the fill: %v", r.Name, l, ok)
		}
	}
	// An answer that comes after the fill changes nothing.
	if len(want) > 3 {
		before := lines()[want[3].Name]
		other := groups.Refuse
		if before.Answer == groups.Refuse {
			other = groups.Accept
		}
		call("POST", "/carrier/"+code+"/decide", map[string]string{"id": byName[want[3].Name].ID, "option": other}, nil)
		// A window for a thing that must not come: a change of the group by an answer after the fill.
		time.Sleep(300 * time.Millisecond)
		if after := lines()[want[3].Name]; after.Answer != before.Answer || after.Held != before.Held {
			t.Errorf("an answer after the fill changed the group from %+v to %+v", before, after)
		}
	}
}

// The desk and the scorecard add up what the day's fill did with the
// groups of each flight. 2 flights of the carrier had groups: the first
// held 12 seats, had 3 and 2 given back, 1 of them too late, and flew 7
// passengers for 1,350.00. The second held 15, had 1 and 4 given back, 3
// too late, and flew 10 for 1,400.00. The carrier's day has 2 groups, 27
// seats, 4 and 6 given back, 4 too late, 17 passengers and 2,750.00.
func TestTheDeskAddsUpTheGroupsOfTheDay(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, Groups: true, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	a, b := s.Flights[code][0], s.Flights[code][1]
	s.rev.mu.Lock()
	s.rev.window = map[string]fill.Result{
		legName(code, a.Number, a.From): {Groups: fill.GroupSales{Groups: 1, Seats: 12, Early: 3, Late: 2, TooLate: 1, Passengers: 7, Fares: 135000}},
		legName(code, b.Number, b.From): {Groups: fill.GroupSales{Groups: 1, Seats: 15, Early: 1, Late: 4, TooLate: 3, Passengers: 10, Fares: 140000}},
		legName("ZZ", a.Number, a.From): {Groups: fill.GroupSales{Groups: 9, Seats: 99, Early: 9, Late: 9, TooLate: 9, Passengers: 9, Fares: 9}},
	}
	s.rev.mu.Unlock()
	want := fill.GroupSales{Groups: 2, Seats: 27, Early: 4, Late: 6, TooLate: 4, Passengers: 17, Fares: 275000}
	if g := s.revGroups(code); g == nil || g.Today.GroupSales != want {
		t.Fatalf("the desk's groups of the day are %+v; want %+v", g, want)
	}
	sg := (seatWorld{s}).scoreAt(code, 600).Sales.Groups
	if sg == nil || sg.Groups != 2 || sg.Seats != 27 || sg.Early != 4 || sg.Late != 6 || sg.TooLate != 4 || sg.Passengers != 17 || sg.Fares != 275000 {
		t.Errorf("the scorecard's groups of the day are %+v; want %+v", sg, want)
	}
}

// A world with no groups has none on its desk and none on its scorecard,
// and its fill holds no group.
func TestAWorldWithNoGroups(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	if s.groupsFor(1) != nil || s.revGroups(code) != nil || s.groupLines(code, 1) != nil {
		t.Error("a world with no groups has groups")
	}
	s.askGroups(ctx, 1)
	if len(s.grp.days) != 0 {
		t.Errorf("a world with no groups asked %d days", len(s.grp.days))
	}
	if sc := (seatWorld{s}).scoreAt(code, 600); sc.Sales.Groups != nil {
		t.Errorf("the scorecard has the groups %+v", sc.Sales.Groups)
	}
	if got := s.fillOptions(1).Groups; got != nil {
		t.Error("the fill of a world with no groups is given groups")
	}
}
