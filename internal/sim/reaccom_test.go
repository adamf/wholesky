package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

// rerouteWorld is a world to work the routings by hand in. BA flies from
// XAA to XBB, direct and over its hub XHB, and sells CX7000 under its own
// code as BA5100. CX is in BA's alliance and LH is in none with it. The 4
// airports are in 1 country and are no real stations, so a connection
// needs the default 30 minutes, and 20 at a carrier's own hub.
func rerouteWorld(t *testing.T) (*Sim, *world.Manifest, map[string]world.Flight) {
	t.Helper()
	leg := func(carrier, number, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: carrier, Number: number, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 100, KM: 500}
	}
	airport := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	carrier := func(code, hub string) world.Carrier {
		return world.Carrier{Designator: code, Name: code + " Airways", Country: "Testland", ICAO: code + "X", Hub: hub, TTYAddress: hub + "RM" + code, Format: "typeb", Transport: "tcp"}
	}
	shared := leg("CX", "7000", "XAA", "XBB", 780, 880)
	shared.Marketing, shared.MarketingNumber = "BA", "5100"
	m := &world.Manifest{
		Airports: []world.Airport{airport("XAA", 50, 0), airport("XBB", 50, 7), airport("XHB", 53, 3), airport("XCC", 47, 4)},
		Carriers: []world.Carrier{carrier("BA", "XHB"), carrier("CX", "XBB"), carrier("LH", "XBB")},
		Flights: []world.Flight{
			leg("BA", "0098", "XAA", "XBB", 480, 580),
			leg("BA", "0100", "XAA", "XBB", 600, 700), // the cancelled flight
			leg("BA", "0102", "XAA", "XBB", 720, 820),
			leg("BA", "0104", "XAA", "XBB", 900, 1000), // cancelled too
			leg("BA", "0200", "XAA", "XHB", 630, 690),
			leg("BA", "0202", "XAA", "XHB", 800, 860),
			leg("BA", "0300", "XHB", "XBB", 700, 780),   // 10 minutes after BA0200 lands
			leg("BA", "0302", "XHB", "XBB", 715, 800),   // 25 minutes after
			leg("BA", "0304", "XHB", "XBB", 1100, 1200), // 410 minutes after BA0200, 240 after BA0202
			leg("BA", "0400", "XAA", "XCC", 640, 700),   // and nothing from XCC to XBB
			shared,
			leg("CX", "0500", "XAA", "XBB", 750, 850),
			leg("LH", "0900", "XAA", "XBB", 650, 750),
			leg("LH", "0902", "XAA", "XBB", 610, 710),
		},
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{clock: &simClock{}, Manifest: m, BookingDate: day, fate: dayplan.Build(m, day, nil),
		Flights: map[string][]world.Flight{}, flightsByOrigin: map[string][]world.Flight{},
		airports: map[string]world.Airport{}, carriers: map[string]world.Carrier{},
		commerce: &commerce{pair: map[string][]world.Flight{}, partners: partners.New([]string{"BA", "CX", "LH"}, nil)}}
	by := map[string]world.Flight{}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	for _, c := range m.Carriers {
		s.carriers[c.Designator] = c
	}
	for _, f := range m.Flights {
		s.Flights[f.Carrier] = append(s.Flights[f.Carrier], f)
		s.flightsByOrigin[f.From] = append(s.flightsByOrigin[f.From], f)
		s.commerce.pair[f.From+"/"+f.To] = append(s.commerce.pair[f.From+"/"+f.To], f)
		by[f.Carrier+f.Number] = f
	}
	for _, n := range []string{"BA0100", "BA0104"} {
		s.fate.Update(by[n], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	return s, m, by
}

func heldSegment(f world.Flight, day time.Time, seats int) pnr.Segment {
	return pnr.Segment{Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Board: f.From, Off: f.To,
		Depart: day, WireDate: strings.ToUpper(day.Format("02Jan")), DepartTime: hhmm(f.DepMin), ArriveTime: hhmm(f.ArrMin), Status: "HK", Seats: seats}
}

func waysOf(s *Sim, policy string, t irops.Trip) []string {
	r := &reroutes{s: s, code: "BA", day: s.BookingDate, policy: policy, left: map[string]map[string]int{}}
	ws, _ := r.ways(t)
	out := make([]string, len(ws))
	for i, w := range ws {
		out[i] = w.String()
	}
	return out
}

func sameWays(t *testing.T, what string, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got:\n  %s\n want:\n  %s", what, strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

// The ways to carry the passengers of BA0100, XAA to XBB at 10:00,
// cancelled at 09:00. Worked by hand from the schedule above.
//
// Today on BA's own flights: BA0102 at 12:00, and BA5100 at 13:00, which
// CX flies and BA sells as its own. BA0098 left at 08:00, before the
// cancelled flight, and BA0104 is cancelled. Over the hub: BA0200 lands
// at 11:30, BA0300 leaves 10 minutes later, which is under the 20 a
// carrier needs at its own hub, and BA0302 leaves 25 minutes later, so
// BA0200 and BA0302 connect. BA0304 is 410 minutes after BA0200, over the
// 6 hours a passenger is made to wait, and 240 after BA0202. Nothing goes
// on from XCC.
//
// Tomorrow every BA flight of the pair flies, the cancelled 2 with them.
// Then CX, in BA's alliance. Then LH, when the policy lets any carrier
// carry them.
func TestTheWaysToCarryACancelledFlightsPassengers(t *testing.T) {
	s, _, by := rerouteWorld(t)
	s.clock.Sync(time.Now(), 540, 0)
	trip := irops.Trip{Board: "XAA", Off: "XBB", Seats: 2, Dead: heldSegment(by["BA0100"], s.BookingDate, 2)}
	trip.Held = []pnr.Segment{trip.Dead}
	own := []string{
		"own flight: BA0102",
		"own flight: BA5100",
		"own connection: BA0200 BA0302",
		"own connection: BA0202 BA0304",
		"own flight tomorrow: BA0098",
		"own flight tomorrow: BA0100",
		"own flight tomorrow: BA0102",
		"own flight tomorrow: BA5100",
		"own flight tomorrow: BA0104",
		"own connection tomorrow: BA0200 BA0302",
		"own connection tomorrow: BA0202 BA0304",
	}
	partner := []string{"partner: CX0500", "partner tomorrow: CX0500"}
	other := []string{"other airline: LH0902", "other airline: LH0900", "other airline tomorrow: LH0902", "other airline tomorrow: LH0900"}
	sameWays(t, "own flights only", waysOf(s, host.ReaccomOwn, trip), own)
	sameWays(t, "partners allowed", waysOf(s, host.ReaccomPartners, trip), append(append([]string{}, own...), partner...))
	sameWays(t, "any carrier", waysOf(s, host.ReaccomAny, trip), append(append(append([]string{}, own...), partner...), other...))

	// Cancelled at 06:00, the flight still has BA0098 at 08:00 ahead of
	// it, with its check-in open. A passenger for the 10:00 is not moved
	// to a flight that leaves before it.
	s.clock.Sync(time.Now(), 360, 0)
	sameWays(t, "at 06:00", waysOf(s, host.ReaccomOwn, trip)[:3], []string{"own flight: BA0102", "own flight: BA5100", "own connection: BA0200 BA0302"})

	// At 11:30 the check-in of BA0102 has closed, 45 minutes before 12:00,
	// and BA0200 has gone. BA5100 at 13:00 and BA0202 at 13:20 are open.
	// CX0500 at 12:30 closes at 11:45 and is open. Both LH flights have
	// gone.
	s.clock.Sync(time.Now(), 690, 0)
	sameWays(t, "at 11:30", waysOf(s, host.ReaccomAny, trip), []string{
		"own flight: BA5100",
		"own connection: BA0202 BA0304",
		"own flight tomorrow: BA0098",
		"own flight tomorrow: BA0100",
		"own flight tomorrow: BA0102",
		"own flight tomorrow: BA5100",
		"own flight tomorrow: BA0104",
		"own connection tomorrow: BA0200 BA0302",
		"own connection tomorrow: BA0202 BA0304",
		"partner: CX0500",
		"partner tomorrow: CX0500",
		"other airline tomorrow: LH0902",
		"other airline tomorrow: LH0900",
	})

	// BA0202 lands 230 minutes late, at 18:10. BA0304 leaves at 18:20,
	// 10 minutes later: the day no longer makes the connection.
	s.fate.Update(by["BA0202"], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = 230, 230 })
	sameWays(t, "with BA0202 in 230 minutes late", waysOf(s, host.ReaccomOwn, trip)[:2], []string{"own flight: BA5100", "own flight tomorrow: BA0098"})

	// On time again, at 09:00, and BA0302 is cancelled. From BA0200 the
	// next flight on is BA0304, 410 minutes later: too long to wait.
	s.fate.Update(by["BA0202"], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay = 0, 0 })
	s.fate.Update(by["BA0302"], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code = true, "A" })
	s.clock.Sync(time.Now(), 540, 0)
	sameWays(t, "with BA0302 cancelled", waysOf(s, host.ReaccomOwn, trip)[:4], []string{
		"own flight: BA0102", "own flight: BA5100", "own connection: BA0202 BA0304", "own flight tomorrow: BA0098"})

	// A world that flies BA alone has the flights of CX and LH in its
	// schedule still. Nobody flies them here: they are no way to go, and
	// BA5100, which CX flies, is none either. On 23 December 2026 a world
	// of 2 carriers asked carriers that it did not fly for seats, and
	// each request failed for want of a link.
	delete(s.carriers, "CX")
	delete(s.carriers, "LH")
	sameWays(t, "in a world that flies BA alone", waysOf(s, host.ReaccomAny, trip), []string{
		"own flight: BA0102",
		"own connection: BA0202 BA0304",
		"own flight tomorrow: BA0098",
		"own flight tomorrow: BA0100",
		"own flight tomorrow: BA0102",
		"own flight tomorrow: BA0104",
		"own connection tomorrow: BA0200 BA0302",
		"own connection tomorrow: BA0202 BA0304",
	})
}

// A passenger who was to connect, and has not left: XAA to XHB on BA0200
// at 10:30 and on to XBB on BA0300, which is cancelled at 10:00. BA0200's
// check-in closed at 09:45 and the flight is full. The passenger holds a
// seat on it, so BA0200 with the next flight onward is still a way, and
// nobody asks whether BA0200 has room. BA0102 direct at 12:00 leaves
// after the trip was to begin and is the first way.
func TestAPassengerKeepsTheFlightTheyHold(t *testing.T) {
	s, m, by := rerouteWorld(t)
	s.fate.Update(by["BA0100"], func(pf *dayplan.Flight) { pf.Cancelled = false })
	s.fate.Update(by["BA0300"], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code = true, "A" })
	s.clock.Sync(time.Now(), 600, 0)
	tn := seatsOnly(m, "BA")
	s.Tenants = map[string]*host.Tenant{"BA": tn}
	fillAs(tn, "BA", "0200", by["BA0200"], s.BookingDate, 100)
	trip := irops.Trip{Board: "XAA", Off: "XBB", Seats: 1, Dead: heldSegment(by["BA0300"], s.BookingDate, 1)}
	trip.Held = []pnr.Segment{heldSegment(by["BA0200"], s.BookingDate, 1), trip.Dead}
	sameWays(t, "today", waysOf(s, host.ReaccomOwn, trip)[:4], []string{
		"own flight: BA0102", "own flight: BA5100", "own connection: BA0200 BA0302", "own connection: BA0202 BA0304"})

	// The routing names BA0200 with no class to ask for: the engine keeps
	// the seat that is held.
	r := &reroutes{s: s, code: "BA", day: s.BookingDate, policy: host.ReaccomOwn, left: map[string]map[string]int{}}
	rts, err := r.Routings(context.Background(), trip)
	if err != nil || len(rts) != rerouteOffers {
		t.Fatalf("%d routings, %v", len(rts), err)
	}
	if rt := rts[2]; rt.Kind != kindConnection || rt.Legs[0].FlightNum != "0200" || rt.Legs[0].Class != "" ||
		rt.Legs[1].FlightNum != "0302" || rt.Legs[1].Class != "Y" || rt.Legs[1].DepartTime != "1155" {
		t.Errorf("the third routing is %+v, want BA0200 as held and BA0302 in Y at 11:55", rt)
	}
}

// Tomorrow's flight is as full as today's was at midnight. Today has no
// seat. BA0098 has 100 seats and held 99 passengers at midnight, so
// tomorrow it has 1 seat, and a party of 2 is not sent to it. BA0100
// held 97: it takes the first party of 2 and has 1 seat left for the
// next, who go to BA0104, which held nobody. Without the count every
// flight tomorrow was empty, and BA0098 took both parties.
func TestTomorrowIsAsFullAsToday(t *testing.T) {
	s, m, by := rerouteWorld(t)
	s.clock.Sync(time.Now(), 540, 0)
	tn := seatsOnly(m, "BA")
	s.Tenants = map[string]*host.Tenant{"BA": tn}
	s.rev.window = map[string]fill.Result{
		legName("BA", "0098", "XAA"): {Seats: 100, Booked: 99, Classes: map[string]int{"Y": 60, "Q": 39}},
		legName("BA", "0100", "XAA"): {Seats: 100, Booked: 97, Classes: map[string]int{"Y": 97}},
	}
	for _, x := range []soldAs{{by["BA0102"], "BA", "0102"}, {by["CX7000"], "BA", "5100"}, {by["BA0200"], "BA", "0200"}, {by["BA0202"], "BA", "0202"}} {
		s.rev.window[legName("BA", x.number, "XAA")] = fill.Result{Seats: 100, Booked: 100, Classes: map[string]int{"Y": 100}}
		fillAs(tn, x.carrier, x.number, x.f, s.BookingDate, 100)
	}
	trip := irops.Trip{Board: "XAA", Off: "XBB", Seats: 2, Dead: heldSegment(by["BA0100"], s.BookingDate, 2)}
	trip.Held = []pnr.Segment{trip.Dead}
	r := &reroutes{s: s, code: "BA", day: s.BookingDate, policy: host.ReaccomOwn, left: map[string]map[string]int{}}
	first := func() string {
		rts, err := r.Routings(context.Background(), trip)
		if err != nil || len(rts) == 0 {
			return "nothing"
		}
		return rts[0].Kind + ": BA" + rts[0].Legs[0].FlightNum
	}
	if got := first(); got != "own flight tomorrow: BA0100" {
		t.Errorf("the first party of 2 is sent to %q, want tomorrow's BA0100, which has 3 seats", got)
	}
	if got := first(); got != "own flight tomorrow: BA0104" {
		t.Errorf("the second party of 2 is sent to %q, want tomorrow's BA0104", got)
	}
}

// A segment's flight has left when the day has it gone: at its time with
// its delay, today.
func TestASegmentsFlightHasLeft(t *testing.T) {
	s, _, by := rerouteWorld(t)
	sg := heldSegment(by["BA0200"], s.BookingDate, 1) // 10:30
	s.clock.Sync(time.Now(), 640, 0)
	if !s.segmentDeparted(sg) {
		t.Error("at 10:40 the 10:30 has not left")
	}
	s.fate.Update(by["BA0200"], func(pf *dayplan.Flight) { pf.DepDelay = 30 })
	if s.segmentDeparted(sg) {
		t.Error("at 10:40 the 10:30 has left, and it is 30 minutes late")
	}
	s.clock.Sync(time.Now(), 700, 0)
	next := heldSegment(by["BA0200"], s.BookingDate.AddDate(0, 0, 1), 1)
	if !s.segmentDeparted(sg) || s.segmentDeparted(next) {
		t.Error("at 11:40 the late 10:30 has left, and tomorrow's has not")
	}
}

// seatsOnly is a carrier's seats with nothing else of its reservation
// system: each flight it sells has its schedule's seats in 1 cabin, and
// every class sells to the last seat.
func seatsOnly(m *world.Manifest, code string) *host.Tenant {
	trim := func(n string) string { return strings.TrimLeft(n, "0") }
	return &host.Tenant{Inventory: inventory.New(code, func(carrier, flight, date, board string) (map[string]int, bool) {
		for _, f := range m.Flights {
			own := f.Carrier == carrier && trim(f.Number) == trim(flight)
			sold := f.Marketing == carrier && trim(f.MarketingNumber) == trim(flight)
			if (own || sold) && (board == "" || f.From == board) {
				return map[string]int{"Y": f.Seats}, true
			}
		}
		return nil, false
	})}
}

// fillAs counts n seats as sold in Y on a flight, under the code and
// number it is sold as.
func fillAs(tn *host.Tenant, carrier, number string, f world.Flight, day time.Time, n int) {
	tn.Inventory.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: carrier, FlightNum: number, WireDate: strings.ToUpper(day.Format("02Jan")),
		Board: f.From, Off: f.To, Class: "Y", Status: "HK", Seats: n})
}
