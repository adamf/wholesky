package dayplan

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// alternateWorld is a schedule whose airports are on 1 meridian, so that a
// degree of latitude is 111.2 km between them. DST is the destination, at
// 47 degrees north. From it:
//
//	NOD   11 km  arrivals only: not an airport that the schedule leaves
//	ZRH   28 km  narrow-body, with Zurich's night rule
//	AAA   56 km  turboprop
//	BBA  111 km  narrow-body, at the same place as BBB
//	BBB  111 km  narrow-body
//	WWW  167 km  a narrow-body leaves it, and a wide-body lands at it
//	CCC  222 km  wide-body
//	ORG  778 km  wide-body, where the flights come from
func alternateWorld() *world.Manifest {
	at := func(iata string, lat float64, tz string) world.Airport {
		return world.Airport{IATA: iata, Lat: lat, Lon: 8.55, TZ: tz}
	}
	leg := func(n, from, to string, dep, arr int, tail, eq string) world.Flight {
		return world.Flight{Carrier: "XX", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: eq}
	}
	return &world.Manifest{
		Airports: []world.Airport{at("DST", 47, "UTC"), at("NOD", 47.1, "UTC"), at("ZRH", 47.25, "Europe/Zurich"), at("AAA", 47.5, "UTC"),
			at("BBA", 48, "UTC"), at("BBB", 48, "UTC"), at("WWW", 48.5, "UTC"), at("CCC", 49, "UTC"), at("ORG", 40, "UTC")},
		Carriers: []world.Carrier{{Designator: "XX", Hub: "ORG"}},
		Flights: []world.Flight{
			leg("0001", "ORG", "DST", 600, 720, "T1", "320"),
			leg("0002", "DST", "ORG", 800, 920, "T1", "320"),
			leg("0003", "ORG", "DST", 600, 720, "T3", "77W"),
			leg("0005", "ORG", "DST", 660, 780, "T5", "AT7"),
			leg("0007", "ORG", "DST", 1260, 1380, "T7", "320"),
			leg("0008", "ORG", "DST", 1260, 1380, "T8", "E75"),
			leg("0009", "ORG", "DST", 1260, 1380, "T9", "ZZZ"),
			// Flights that make each airport what it is.
			leg("0011", "ZRH", "ORG", 500, 620, "T11", "320"),
			leg("0013", "AAA", "ORG", 500, 620, "T13", "AT7"),
			leg("0014", "BBA", "ORG", 500, 620, "T14", "320"),
			leg("0015", "BBB", "ORG", 500, 620, "T15", "320"),
			leg("0017", "CCC", "ORG", 500, 620, "T17", "77W"),
			leg("0023", "WWW", "ORG", 500, 620, "T23", "320"),
			leg("0025", "ORG", "WWW", 500, 620, "T25", "77W"),
			leg("0019", "ORG", "NOD", 500, 620, "T19", "320"),
		},
	}
}

func alternatePlan(m *world.Manifest) *Plan {
	return BuildWith(m, testDay, nil, Options{Calm: true, Staff: &stubStaff{}, Taxi: func(string, int) (int, int) { return 10, 5 }})
}

// The alternate is the nearest airport that the schedule leaves, that is
// suitable for the type and that is open.
func TestTheAlternateIsTheNearestSuitableOpenAirport(t *testing.T) {
	m := alternateWorld()
	p := alternatePlan(m)
	for _, c := range []struct {
		flight, alt string
		km          int
		why         string
	}{
		{"0001", "ZRH", 28, "the nearest airport with a narrow-body, and not the nearer one that no flight leaves"},
		{"0003", "WWW", 167, "the nearest airport with a wide-body, which lands there and does not leave"},
		{"0005", "ZRH", 28, "a turboprop can use the airport of a larger aircraft"},
		// It lands at 2300 UTC, which is midnight at Zurich: Zurich is
		// closed from 2330 to a late flight. The next airport has
		// turboprops and no more. Of the 2 at 111 km the first by its code.
		{"0007", "BBA", 111, "the nearest airport that its night rule leaves open"},
		{"0008", "BBA", 111, "a regional jet cannot use the airport of turboprops"},
		{"0009", "BBA", 111, "a type that the table does not have is a narrow-body"},
	} {
		if alt, km := p.Alternate(m, flightOf(t, m, "XX"+c.flight)); alt != c.alt || km != c.km {
			t.Errorf("XX%s has the alternate %s at %d km, want %s at %d: %s", c.flight, alt, km, c.alt, c.km, c.why)
		}
	}
	if got := p.Departures(m, "ORG"); got != 8 {
		t.Errorf("ORG has %d departures, want 8", got)
	}
	if got := p.Departures(m, "NOD"); got != 0 {
		t.Errorf("NOD has %d departures, want 0", got)
	}
	// Zurich is closed from 1150 to 1230, and takes no landing at 1200.
	p.Inject(m, nil, []GroundStop{{Airport: "ZRH", Start: 710, End: 750, Departures: true}}, 0)
	if alt, km := p.Alternate(m, flightOf(t, m, "XX0001")); alt != "BBA" || km != 111 {
		t.Errorf("with Zurich closed XX1 has the alternate %s at %d km, want BBA at 111", alt, km)
	}
	if alt, _ := p.Alternate(m, flightOf(t, m, "XX0005")); alt != "ZRH" {
		t.Errorf("XX5 lands at 1300, when Zurich is open again, and has the alternate %s", alt)
	}
	// A closure is from its first minute to the minute before its last.
	// XX5 lands at 1300, and is a turboprop: without Zurich it has AAA.
	for _, c := range []struct {
		start, end int
		alt        string
	}{{700, 780, "ZRH"}, {700, 781, "AAA"}, {780, 800, "AAA"}, {781, 800, "ZRH"}} {
		q := alternatePlan(m)
		q.Inject(m, nil, []GroundStop{{Airport: "ZRH", Start: c.start, End: c.end, Departures: true}}, 0)
		if alt, _ := q.Alternate(m, flightOf(t, m, "XX0005")); alt != c.alt {
			t.Errorf("with Zurich closed from %d to %d XX5 has the alternate %s, want %s", c.start, c.end, alt, c.alt)
		}
	}
	// A ground stop holds departures to an airport, and the airport takes
	// landings.
	q := alternatePlan(m)
	q.Inject(m, nil, []GroundStop{{Airport: "ZRH", Start: 710, End: 750}}, 0)
	if alt, _ := q.Alternate(m, flightOf(t, m, "XX0001")); alt != "ZRH" {
		t.Errorf("with a ground stop at Zurich XX1 has the alternate %s, want ZRH", alt)
	}
	// A weather system over an airport: it is no alternate while the
	// system lasts. This one is over Zurich, AAA and the 2 airports at 111
	// km, from 1100 to 1300.
	q = alternatePlan(m)
	q.Inject(m, []Cell{{Name: "W1", Lat: 47.6, Lon: 8.55, RadiusKM: 50, Start: 660, End: 780, Factor: 0.6, Airports: []string{"ZRH", "AAA", "BBA", "BBB", "WWW"}}}, nil, 0)
	if alt, km := q.Alternate(m, flightOf(t, m, "XX0001")); alt != "CCC" || km != 222 {
		t.Errorf("with weather over the nearer airports XX1 has the alternate %s at %d km, want CCC at 222", alt, km)
	}
	if alt, _ := q.Alternate(m, flightOf(t, m, "XX0005")); alt != "ZRH" {
		t.Errorf("XX5 lands at 1300, when the system is gone, and has the alternate %s", alt)
	}
	// A system is over an airport from its first minute: one that begins at
	// 1200 is there when XX1 lands, and one that begins at 1201 is not.
	for start, want := range map[int]string{720: "AAA", 721: "ZRH"} {
		w := alternatePlan(m)
		w.Inject(m, []Cell{{Name: "W2", Start: start, End: 900, Factor: 0.6, Airports: []string{"ZRH"}}}, nil, 0)
		if alt, _ := w.Alternate(m, flightOf(t, m, "XX0005")); alt != "AAA" {
			t.Errorf("with a system over Zurich from %d to 1500 XX5, which lands at 1300, has the alternate %s, want AAA", start, alt)
		}
		if alt, _ := w.Alternate(m, flightOf(t, m, "XX0001")); (want == "ZRH") != (alt == "ZRH") {
			t.Errorf("with a system over Zurich from %d XX1 has the alternate %s", start, alt)
		}
	}
	// A flight that is late lands later: 60 minutes late XX1 lands at
	// 1300 too.
	q.Update(flightOf(t, m, "XX0001"), func(pf *Flight) { pf.ArrDelay = 60 })
	if alt, _ := q.Alternate(m, flightOf(t, m, "XX0001")); alt != "ZRH" {
		t.Errorf("XX1 60 minutes late has the alternate %s, want ZRH", alt)
	}
	// A schedule with no other airport has no alternate.
	lone := &world.Manifest{Airports: []world.Airport{{IATA: "DST", Lat: 47}, {IATA: "ORG", Lat: 40}},
		Carriers: []world.Carrier{{Designator: "XX", Hub: "ORG"}},
		Flights:  []world.Flight{{Carrier: "XX", Number: "0001", From: "ORG", To: "DST", DepMin: 600, ArrMin: 720, BlockMin: 120, Tail: "T1", Equipment: "77W"}}}
	if alt, km := alternatePlan(lone).Alternate(lone, lone.Flights[0]); alt != "ORG" || km != 778 {
		t.Errorf("the alternate is %s at %d km, want the airport that the flight left, at 778", alt, km)
	}
	lone.Flights[0].Equipment = "320"
	lone.Flights = append(lone.Flights, world.Flight{Carrier: "XX", Number: "0002", From: "DST", To: "DST", DepMin: 900, ArrMin: 960, BlockMin: 60, Tail: "T2", Equipment: "77W"})
	p = alternatePlan(lone)
	if alt, _ := p.Alternate(lone, lone.Flights[1]); alt != "" {
		t.Errorf("a wide-body has the alternate %s, an airport with narrow-bodies and no more", alt)
	}
	// That flight is in the air at 1510 and lands at 1600, and its airport
	// is closed to 1640. It has no airport to go to, and waits.
	p.Inject(lone, nil, []GroundStop{{Airport: "DST", Start: 950, End: 1000, Departures: true}}, 910)
	if a := p.Of(lone.Flights[1]); a.AirHold != 40 || a.ArrDelay != 40 || a.Divert != "" {
		t.Errorf("a flight with no airport to go to waits 40 minutes: %+v", a)
	}
}

// The plan keeps the 16 nearest airports of each destination. When none
// of them is open, the alternate is the next one.
func TestTheAlternateBeyondTheNearestAirportsThatThePlanKeeps(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "XX", Hub: "ORG"}},
		Airports: []world.Airport{{IATA: "DST", Lat: 47, Lon: 8.55}, {IATA: "ORG", Lat: 40, Lon: 8.55}},
		Flights:  []world.Flight{{Carrier: "XX", Number: "0001", From: "ORG", To: "DST", DepMin: 600, ArrMin: 720, BlockMin: 120, Tail: "T1", Equipment: "320"}}}
	var under []string
	for i := 0; i < 18; i++ {
		iata := fmt.Sprintf("N%02d", i)
		m.Airports = append(m.Airports, world.Airport{IATA: iata, Lat: 47.1 + 0.1*float64(i), Lon: 8.55})
		m.Flights = append(m.Flights, world.Flight{Carrier: "XX", Number: fmt.Sprintf("01%02d", i), From: iata, To: "ORG", DepMin: 500, ArrMin: 620, BlockMin: 120, Tail: "N" + iata, Equipment: "320"})
		if i < 17 {
			under = append(under, iata)
		}
	}
	p := alternatePlan(m)
	if alt, km := p.Alternate(m, m.Flights[0]); alt != "N00" || km != 11 {
		t.Errorf("the alternate is %s at %d km, want N00 at 11", alt, km)
	}
	// A system over the 17 nearest. The eighteenth is 1.8 degrees away.
	p.Inject(m, []Cell{{Name: "W1", Start: 0, End: 1440, Factor: 0.6, Airports: under}}, nil, 0)
	if alt, km := p.Alternate(m, m.Flights[0]); alt != "N17" || km != 200 {
		t.Errorf("the alternate is %s at %d km, want N17 at 200", alt, km)
	}
}

// The ceiling and the visibility that the rules read, from the factor of a
// weather system: 2,000 feet and 8,000 metres at a factor of 1.
func TestTheWeatherThatTheRulesRead(t *testing.T) {
	for _, c := range []struct {
		factor              float64
		ceiling, visibility int
		under               bool
	}{{0.75, 1500, 6000, false}, {0.5, 1000, 4000, false}, {0.1, MinCeiling, MinVisibility, false}, {0.09, 180, 720, true}, {0, 0, 0, true}} {
		if Ceiling(c.factor) != c.ceiling || Visibility(c.factor) != c.visibility || UnderLimits(c.factor) != c.under {
			t.Errorf("factor %v: ceiling %d, visibility %d, under the limits %v; want %d, %d, %v", c.factor, Ceiling(c.factor), Visibility(c.factor), UnderLimits(c.factor), c.ceiling, c.visibility, c.under)
		}
	}
	m := alternateWorld()
	p := alternatePlan(m)
	if got := p.Forecast("DST"); got != nil {
		t.Errorf("a calm day has the weather %v at DST", got)
	}
	p.Inject(m, []Cell{{Name: "W1", Start: 660, End: 780, Factor: 0.6, Airports: []string{"DST", "NOD"}}},
		[]GroundStop{{Airport: "DST", Start: 900, End: 960, Departures: true}, {Airport: "DST", Start: 1000, End: 1100}}, 0)
	want := []Sky{{Start: 660, End: 780, Ceiling: 1200, Visibility: 4800}, {Start: 900, End: 960}}
	if got := p.Forecast("DST"); !reflect.DeepEqual(got, want) {
		t.Errorf("the weather at DST is %v, want %v", got, want)
	}
	if got := p.Forecast("ZRH"); got != nil {
		t.Errorf("the weather at ZRH is %v, want none", got)
	}
	// A closure is a time with no landing. A ground stop and a system that
	// is above the limits are not.
	if want := []Shut{{Airport: "DST", Start: 900, End: 960, Why: ShutClosed}}; !reflect.DeepEqual(p.Shuts(), want) {
		t.Errorf("the airports that take no landing are %v, want %v", p.Shuts(), want)
	}
	// A second closure that begins when the first ends: the airport opens
	// at the end of the second.
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 960, End: 1000, Departures: true}}, 0)
	for minute, want := range map[int]int{899: 0, 900: 100, 950: 50, 960: 40, 999: 1, 1000: 0} {
		if got := p.ShutFor("DST", minute); got != want {
			t.Errorf("at %d DST takes landings again in %d minutes, want %d", minute, got, want)
		}
	}
	if got := p.ShutFor("ZRH", 950); got != 0 {
		t.Errorf("ZRH takes landings again in %d minutes, want 0", got)
	}
	// A plan that is saved and put back has the times, and a new day has
	// none of them.
	fresh := alternatePlan(m)
	if err := fresh.Restore(m, p.Snapshot(m)); err != nil {
		t.Fatal(err)
	}
	if got := fresh.ShutFor("DST", 900); got != 100 {
		t.Errorf("the plan put back has DST closed for %d minutes at 1500, want 100", got)
	}
	p.Rebuild(m, nil)
	if got := p.Shuts(); len(got) != 0 {
		t.Errorf("the new day has the closures %v of the day before", got)
	}
}

// At 1050 XX1 and XX3 are in the air and land at 1200. The destination is
// closed from 1140 to 1220: 20 minutes after their time. XX1 can hold 30
// minutes, and lands at 1220. XX3 can hold 10 minutes: it holds them, and
// flies the 20 minutes to its alternate.
func TestAFlightInTheAirHoldsOrGoesToItsAlternate(t *testing.T) {
	m := alternateWorld()
	p := alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Released(flightOf(t, m, "XX0003"), "CCC", 20, 10)
	changed := p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 740, Departures: true}}, 650)
	got := fates(p, m)
	if a := got["1"]; a.AirHold != 20 || a.ArrDelay != 20 || a.Divert != "" || a.DivertWhy != "" || a.DepDelay != 0 {
		t.Errorf("XX1 holds 20 minutes and lands: %+v", a)
	}
	if a := got["3"]; a.AirHold != 30 || a.ArrDelay != 30 || a.Divert != "CCC" || a.CurfewAt != "DST" || a.DivertWhy != ShutClosed {
		t.Errorf("XX3 holds 10 minutes and flies 20 to CCC: %+v", a)
	}
	// XX5 leaves at 1100, after the present. It is not in the air.
	if a := got["5"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX5 is on the ground and is not sent away: %+v", a)
	}
	// 2 closures, the second from the minute at which the first ends: the
	// airport opens at 1240, which is 40 minutes after the time of XX1. It
	// can hold 30, and goes to Zurich.
	q := alternatePlan(m)
	q.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	q.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 730, Departures: true}, {Airport: "DST", Start: 730, End: 760, Departures: true}}, 650)
	if a := fates(q, m)["1"]; a.AirHold != 35 || a.Divert != "ZRH" {
		t.Errorf("XX1 cannot hold the 40 minutes of the 2 closures: %+v", a)
	}
	// A closure from the minute of the landing: XX1, with no release, goes
	// at once to Zurich, 28 km away, which is 2 and 10 minutes.
	q = alternatePlan(m)
	q.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 720, End: 790, Departures: true}}, 650)
	if a := fates(q, m)["1"]; a.AirHold != 12 || a.Divert != "ZRH" {
		t.Errorf("XX1 lands at the first minute of a closure and goes to Zurich: %+v", a)
	}
	// The closure ends before XX2 leaves, and holds no departure of its
	// aircraft. XX2 has no aircraft all the same: the line was worked
	// again for the flight that went away.
	if a := fates(q, m)["2"]; !a.NoAircraft() || a.Reason != "no aircraft: T1 is at ZRH" {
		t.Errorf("XX2 has no aircraft, which is at Zurich: %+v", a)
	}
	// The aircraft of XX1 is at its gate 20 minutes later, and is on time
	// for XX2 at 1320.
	if a := got["2"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("XX2 leaves on time: %+v", a)
	}
	if len(changed) != 2 {
		t.Errorf("the closure changed %d flights, want XX1 and XX3: %v", len(changed), changed)
	}
	// The flights that a night rule or a closure sends away are the ones
	// that the desk tells the carrier of.
	if n := p.Nights(); len(n) != 1 || n[0].Number != "0003" {
		t.Errorf("the desk has %v to tell of, want XX3", n)
	}
	// A plan that is saved and put back has both.
	fresh := alternatePlan(m)
	if err := fresh.Restore(m, p.Snapshot(m)); err != nil {
		t.Fatal(err)
	}
	if a := fates(fresh, m)["3"]; a.Divert != "CCC" || a.AirHold != 30 || a.DivertWhy != ShutClosed || a.Alternate != "CCC" || a.AltMin != 20 || a.CanHold != 10 {
		t.Errorf("the plan put back has XX3 at CCC: %+v", a)
	}

	// The airport is closed to 1500. XX1 holds its 30 minutes and flies 5
	// to Zurich, and XX2 has no aircraft.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}}, 650)
	got = fates(p, m)
	if a := got["1"]; a.AirHold != 35 || a.ArrDelay != 35 || a.Divert != "ZRH" || a.DivertWhy != ShutClosed {
		t.Errorf("XX1 holds 30 minutes and flies 5 to Zurich: %+v", a)
	}
	if a := got["2"]; !a.NoAircraft() || a.Reason != "no aircraft: T1 is at ZRH" {
		t.Errorf("XX2 has no aircraft, which is at Zurich: %+v", a)
	}
	// XX5 is on the ground at 1050, and leaves at 1100 before the closure
	// begins. It is not in the air, and is not sent away.
	if a := got["5"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX5 is on the ground and is not sent away: %+v", a)
	}
	// XX3 was not released: it has no fuel to hold and no alternate. It
	// goes at once to the nearest airport for a wide-body, 167 km away:
	// 167 km at 820 km an hour are 12 minutes, and 10 more.
	if a := got["3"]; a.AirHold != 22 || a.ArrDelay != 22 || a.Divert != "WWW" {
		t.Errorf("XX3 flies 22 minutes to WWW: %+v", a)
	}
	// A flight that has gone to its alternate does not go again: the same
	// airport is closed for longer, and each flight is as it was.
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 1000, Departures: true}}, 660)
	if a, b := fates(p, m)["1"], fates(p, m)["3"]; a.AirHold != 35 || a.Divert != "ZRH" || b.AirHold != 22 || b.Divert != "WWW" {
		t.Errorf("a second closure moved XX1 or XX3: %+v, %+v", a, b)
	}

	// A flight holds for as long as its fuel lets it, to the minute: the
	// airport opens 20 minutes after the time of XX1, which can hold 20.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 20)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 740, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 20 || a.Divert != "" {
		t.Errorf("XX1 holds its 20 minutes and lands: %+v", a)
	}

	// A flight whose alternate takes no landing either goes to the nearest
	// airport that does. Zurich is closed too, and XX1 can hold 30 minutes:
	// it leaves at 1230 for the airport at 111 km, which is 8 and 10
	// minutes away.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}, {Airport: "ZRH", Start: 700, End: 900, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 48 || a.Divert != "BBA" {
		t.Errorf("XX1 holds 30 minutes and flies 18 to BBA: %+v", a)
	}
	// The alternate must take the landing when the flight leaves its hold,
	// at 1230. Zurich is open at 1200 and closed from 1220.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}, {Airport: "ZRH", Start: 740, End: 900, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 48 || a.Divert != "BBA" {
		t.Errorf("XX1 leaves its hold at 1230, when Zurich is closed, and flies to BBA: %+v", a)
	}

	// A flight that has landed is not sent away: at 1210 XX1 and XX3 are
	// on the ground.
	p = alternatePlan(m)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}}, 730)
	got = fates(p, m)
	if a := got["1"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX1 landed at 1200 and is not sent away: %+v", a)
	}
	// XX5 left at 1100 and lands at 1300: it is in the air, and goes to
	// Zurich, 28 km away: 2 and 10 minutes.
	if a := got["5"]; a.AirHold != 12 || a.Divert != "ZRH" {
		t.Errorf("XX5 flies 12 minutes to Zurich: %+v", a)
	}

	// A closure that ends before the flight lands, and one that begins
	// after it, change nothing.
	p = alternatePlan(m)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 660, End: 720, Departures: true}, {Airport: "DST", Start: 721, End: 760, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX1 lands at 1200, when the airport is open: %+v", a)
	}
	// A ground stop is no closure: the flights in the air land.
	p = alternatePlan(m)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX1 lands in a ground stop: %+v", a)
	}
	// A closure that is planned before the day sends no flight away.
	p = alternatePlan(m)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}}, -1)
	if a := fates(p, m)["1"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("before the day XX1 is not in the air: %+v", a)
	}
}

// Weather under the limits of a landing closes the airports under it to
// the flights in the air, and weather above them does not.
func TestWeatherUnderTheLimitsSendsAFlightToItsAlternate(t *testing.T) {
	m := alternateWorld()
	p := alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, []Cell{{Name: "FOG", Start: 700, End: 900, Factor: 0.05, Airports: []string{"DST"}}}, nil, 650)
	if a := fates(p, m)["1"]; a.AirHold != 35 || a.Divert != "ZRH" || a.DivertWhy != ShutWeather || a.CurfewAt != "DST" {
		t.Errorf("XX1 holds 30 minutes and flies 5 to Zurich for the weather: %+v", a)
	}
	if want := []Shut{{Airport: "DST", Start: 700, End: 900, Why: ShutWeather}}; !reflect.DeepEqual(p.Shuts(), want) {
		t.Errorf("the airports that take no landing are %v, want %v", p.Shuts(), want)
	}
	// The weather is in the forecast as weather, with its own ceiling.
	if want := []Sky{{Start: 700, End: 900, Ceiling: 100, Visibility: 400}}; !reflect.DeepEqual(p.Forecast("DST"), want) {
		t.Errorf("the weather at DST is %v, want %v", p.Forecast("DST"), want)
	}
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, []Cell{{Name: "RAIN", Start: 700, End: 900, Factor: 0.5, Airports: []string{"DST"}}}, nil, 650)
	if a := fates(p, m)["1"]; a.AirHold != 0 || a.Divert != "" {
		t.Errorf("XX1 lands in weather that is above the limits: %+v", a)
	}
	if got := p.Shuts(); len(got) != 0 {
		t.Errorf("weather above the limits closes %v", got)
	}
}

// An airport that a person closes has no end to its closure. At 1050 XX1
// and XX3 are in the air and are at the destination at 1200. XX1 can hold
// 30 minutes and flies 5 to Zurich: it leaves its hold at 1230 and lands
// 35 minutes late. XX3 can hold 10 minutes and flies 20 to CCC: it leaves
// its hold at 1210 and lands 30 minutes late. XX5 is on the ground.
func TestAnAirportThatAPersonCloses(t *testing.T) {
	m := alternateWorld()
	closed := func(now int) *Plan {
		p := alternatePlan(m)
		p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
		p.Released(flightOf(t, m, "XX0003"), "CCC", 20, 10)
		p.Close(m, "DST", now)
		return p
	}
	p := alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Released(flightOf(t, m, "XX0003"), "CCC", 20, 10)
	// XX19 lands at NOD, 11 km from the destination, which is its
	// alternate while it is open.
	if alt, km := p.Alternate(m, flightOf(t, m, "XX0019")); alt != "DST" || km != 11 {
		t.Fatalf("the alternate of XX19 is %s at %d km, want DST at 11", alt, km)
	}
	changed := p.Close(m, "DST", 650)
	got := fates(p, m)
	if a := got["1"]; a.Divert != "ZRH" || a.CurfewAt != "DST" || a.DivertWhy != ShutClosed || a.DivertAt != 750 || a.AirHold != 35 || a.ArrDelay != 35 {
		t.Errorf("XX1 holds to 1230 and flies 5 minutes to Zurich: %+v", a)
	}
	if a := got["3"]; a.Divert != "CCC" || a.DivertAt != 730 || a.AirHold != 30 || a.ArrDelay != 30 {
		t.Errorf("XX3 holds to 1210 and flies 20 minutes to CCC: %+v", a)
	}
	if a := got["5"]; a.Divert != "" || a.AirHold != 0 {
		t.Errorf("XX5 is on the ground and is not sent away: %+v", a)
	}
	// XX2 is the next leg of the aircraft of XX1, which is at Zurich.
	if a := got["2"]; !a.NoAircraft() {
		t.Errorf("XX2 has no aircraft: %+v", a)
	}
	if len(changed) != 3 {
		t.Errorf("the closure changed %d flights, want XX1, XX2 and XX3: %v", len(changed), changed)
	}
	if got, want := p.Shuts(), []Shut{{Airport: "DST", Start: 650, End: NoEnd, Why: ShutClosed}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the plan has the closures %v, want %v", got, want)
	}
	// The world's rule for the time at which the airport opens is the end
	// of the day: 740 minutes after 1140, and 1,380 minutes after 0100 of
	// the next day.
	if a, b, c := p.ShutFor("DST", 700), p.ShutFor("DST", 1500), p.ShutFor("DST", 640); a != 740 || b != 1380 || c != 0 {
		t.Errorf("DST is closed for %d minutes at 1140, %d at 2500 and %d at 1040; want 740, 1380 and 0", a, b, c)
	}
	// XX19 lands at 1020, before the closure, and has the airport as its
	// alternate. With the airport closed from 1010 it has Zurich, 17 km
	// from NOD.
	if alt, _ := p.Alternate(m, flightOf(t, m, "XX0019")); alt != "DST" {
		t.Errorf("the alternate of XX19 is %s, want DST, which is open at 1020", alt)
	}
	if alt, km := closed(610).Alternate(m, flightOf(t, m, "XX0019")); alt != "ZRH" || km != 17 {
		t.Errorf("the alternate of XX19 is %s at %d km, want ZRH at 17", alt, km)
	}
	// A second closure of the airport changes nothing.
	if again := p.Close(m, "DST", 655); len(again) != 0 || len(p.Shuts()) != 1 || p.Shuts()[0].Start != 650 {
		t.Errorf("a second closure changed %v, and the plan has %v", again, p.Shuts())
	}

	// The airport opens at 1205. XX1 and XX3 hold since 1200, and land 5
	// minutes late. XX2 has its aircraft.
	names := func(list []world.Flight) string {
		var out []string
		for _, f := range list {
			out = append(out, f.Carrier+f.Number)
		}
		return fmt.Sprint(out)
	}
	changed, back := p.Reopen(m, "DST", 725)
	got = fates(p, m)
	for _, n := range []string{"1", "3"} {
		if a := got[n]; a.Divert != "" || a.CurfewAt != "" || a.DivertWhy != "" || a.DivertAt != 0 || a.AirHold != 5 || a.ArrDelay != 5 {
			t.Errorf("XX%s holds 5 minutes and lands at its airport: %+v", n, a)
		}
	}
	if a := got["2"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("XX2 has its aircraft and leaves on time: %+v", a)
	}
	if len(changed) != 3 || names(back) != "[XX0001 XX0003]" {
		t.Errorf("the opening changed %d flights, want XX1, XX2 and XX3: %v\nand %s land at their airport after all, want XX1 and XX3", len(changed), changed, names(back))
	}
	if got, want := p.Shuts(), []Shut{{Airport: "DST", Start: 650, End: 725, Why: ShutClosed}}; !reflect.DeepEqual(got, want) || p.ShutFor("DST", 700) != 25 {
		t.Errorf("the plan has the closures %v, want %v; and DST closed for %d minutes at 1140, want 25", got, want, p.ShutFor("DST", 700))
	}
	if n := p.Nights(); len(n) != 0 {
		t.Errorf("the desk has %v to tell of, want none", n)
	}
	// The airport is open, and a second opening changes nothing.
	if again, back := p.Reopen(m, "DST", 728); len(again) != 0 || len(back) != 0 || p.Shuts()[0].End != 725 {
		t.Errorf("a second opening changed %v and %v, and the plan has %v", again, back, p.Shuts())
	}

	// The airport opens at 1140, before the flights come: each lands at
	// its time.
	p = closed(650)
	p.Reopen(m, "DST", 700)
	for _, n := range []string{"1", "3"} {
		if a := fates(p, m)[n]; a.Divert != "" || a.AirHold != 0 || a.ArrDelay != 0 {
			t.Errorf("XX%s lands at its time: %+v", n, a)
		}
	}
	// The airport opens at 1210, the minute at which XX3 leaves its hold:
	// XX3 has left and lands at CCC. XX1 holds 10 minutes and lands.
	p = closed(650)
	_, back = p.Reopen(m, "DST", 730)
	got = fates(p, m)
	if a := got["3"]; a.Divert != "CCC" || a.DivertAt != 730 || a.AirHold != 30 || a.DivertWhy != ShutClosed {
		t.Errorf("XX3 left its hold at 1210 and lands at CCC: %+v", a)
	}
	if a := got["1"]; a.Divert != "" || a.AirHold != 10 || a.ArrDelay != 10 || names(back) != "[XX0001]" {
		t.Errorf("XX1 holds 10 minutes and lands at its airport: %+v, and %s land after all", a, names(back))
	}
	// At 1209 XX3 holds, and lands 9 minutes late.
	p = closed(650)
	p.Reopen(m, "DST", 729)
	if a := fates(p, m)["3"]; a.Divert != "" || a.AirHold != 9 {
		t.Errorf("XX3 holds 9 minutes and lands at its airport: %+v", a)
	}

	// The airport closes at 1205, after XX1 and XX3 landed there, and XX5
	// is in the air: it left at 1100. It was not released, and flies at
	// once to Zurich, 28 km away: 2 and 10 minutes.
	p = closed(725)
	got = fates(p, m)
	if a, b := got["1"], got["3"]; a.Divert != "" || a.AirHold != 0 || b.Divert != "" || b.AirHold != 0 {
		t.Errorf("XX1 and XX3 landed at 1200 and are not sent away: %+v, %+v", a, b)
	}
	if a := got["5"]; a.Divert != "ZRH" || a.DivertAt != 780 || a.AirHold != 12 {
		t.Errorf("XX5 flies 12 minutes to Zurich at 1300: %+v", a)
	}
	// A flight that lands at the minute of the closure has landed.
	if a := fates(closed(720), m)["1"]; a.Divert != "" || a.AirHold != 0 {
		t.Errorf("XX1 lands at 1200, the minute of the closure, and is not sent away: %+v", a)
	}

	// An opening ends no closure that has an end. The destination is
	// closed to 1500, and a person opens it at 1205: XX1 goes to Zurich.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 900, Departures: true}}, 650)
	if again, back := p.Reopen(m, "DST", 725); len(again) != 0 || len(back) != 0 || p.Shuts()[0].End != 900 {
		t.Errorf("the opening changed %v and %v, and the plan has %v", again, back, p.Shuts())
	}
	if a := fates(p, m)["1"]; a.Divert != "ZRH" || a.AirHold != 35 || a.DivertAt != 750 {
		t.Errorf("XX1 holds 30 minutes and flies 5 to Zurich: %+v", a)
	}
	// A person closes the airport in that time, and opens it at 1205: the
	// closure to 1500 stands, and XX1 goes to Zurich.
	p.Close(m, "DST", 705)
	if got, want := p.Shuts(), []Shut{{"DST", 700, 900, ShutClosed}, {"DST", 705, NoEnd, ShutClosed}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the plan has the closures %v, want %v", got, want)
	}
	_, back = p.Reopen(m, "DST", 725)
	if got, want := p.Shuts(), []Shut{{"DST", 700, 900, ShutClosed}, {"DST", 705, 725, ShutClosed}}; !reflect.DeepEqual(got, want) || len(back) != 0 {
		t.Errorf("the plan has the closures %v, want %v; and %s land after all, want none", got, want, names(back))
	}
	if a := fates(p, m)["1"]; a.Divert != "ZRH" || a.AirHold != 35 || a.ArrDelay != 35 {
		t.Errorf("XX1 goes to Zurich for the closure to 1500: %+v", a)
	}

	// A flight that does not fly is not sent away, and a flight that a
	// night rule sends to another airport keeps that airport. XX3 is
	// cancelled, and a night rule has XX1 at BBB.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Update(flightOf(t, m, "XX0003"), func(pf *Flight) { pf.Cancelled = true })
	p.Update(flightOf(t, m, "XX0001"), func(pf *Flight) { pf.Divert, pf.CurfewAt = "BBB", "DST" })
	p.Close(m, "DST", 650)
	got = fates(p, m)
	if a := got["3"]; a.Divert != "" || a.AirHold != 0 || a.ArrDelay != 0 {
		t.Errorf("XX3 is cancelled and is not sent away: %+v", a)
	}
	if a := got["1"]; a.Divert != "BBB" || a.AirHold != 0 || a.DivertWhy != "" {
		t.Errorf("XX1 lands at BBB for a night rule: %+v", a)
	}
	// A flight that holds and lands keeps the airport whose night rule
	// held it at its gate. The destination is closed to 1220.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Update(flightOf(t, m, "XX0001"), func(pf *Flight) { pf.CurfewAt = "ORG" })
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 740, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.AirHold != 20 || a.CurfewAt != "ORG" {
		t.Errorf("XX1 holds 20 minutes, and its night rule is of ORG: %+v", a)
	}

	// The reason is the reason of the time that has the landing, at the
	// airport of the landing. Weather under the limits ends at 1140 there,
	// and is over AAA to 1500. A person closes the airport at 1050: XX1
	// goes to Zurich for a closure.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Inject(m, []Cell{{Name: "FOG", Start: 600, End: 700, Factor: 0.05, Airports: []string{"DST"}}, {Name: "MIST", Start: 600, End: 900, Factor: 0.05, Airports: []string{"AAA"}}}, nil, 640)
	p.Close(m, "DST", 650)
	if a := fates(p, m)["1"]; a.Divert != "ZRH" || a.DivertWhy != ShutClosed {
		t.Errorf("XX1 goes to Zurich for a closure, and the weather ended at 1140: %+v", a)
	}
}

// The alternate of a flight that holds is closed too. XX1 holds from 1200
// and can hold 30 minutes. At 1205 a person closes Zurich, its alternate:
// XX1 leaves at 1230 for the airport at 111 km, which is 8 and 10 minutes
// away. A flight that has left its hold for Zurich lands there.
func TestTheAlternateOfAFlightThatHoldsIsClosed(t *testing.T) {
	m := alternateWorld()
	p := alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Released(flightOf(t, m, "XX0003"), "CCC", 20, 10)
	p.Close(m, "DST", 650)
	p.Close(m, "ZRH", 725)
	got := fates(p, m)
	if a := got["1"]; a.Divert != "BBA" || a.DivertAt != 750 || a.AirHold != 48 || a.ArrDelay != 48 || a.CurfewAt != "DST" {
		t.Errorf("XX1 holds 30 minutes and flies 18 to BBA: %+v", a)
	}
	if a := got["3"]; a.Divert != "CCC" || a.AirHold != 30 {
		t.Errorf("XX3 goes to CCC as before: %+v", a)
	}
	// A person opens the destination at 1206: Zurich is closed as before.
	p.Reopen(m, "DST", 726)
	if got, want := p.Shuts(), []Shut{{"DST", 650, 726, ShutClosed}, {"ZRH", 725, NoEnd, ShutClosed}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the plan has the closures %v, want %v", got, want)
	}
	// Zurich is closed at 1231, 1 minute after XX1 left its hold for it.
	p = alternatePlan(m)
	p.Released(flightOf(t, m, "XX0001"), "ZRH", 5, 30)
	p.Close(m, "DST", 650)
	p.Close(m, "ZRH", 751)
	if a := fates(p, m)["1"]; a.Divert != "ZRH" || a.AirHold != 35 {
		t.Errorf("XX1 left its hold for Zurich and lands there: %+v", a)
	}
}

// A flight with no airport to go to. The schedule has 2 airports, and a
// person has closed the first. The flight to the second lands at 1200,
// and the second is closed from 1140 to 1220: the flight waits the 20
// minutes, with no fuel for them. When a person closes the second with no
// end, the flight keeps its time: the plan has no landing for it.
func TestAFlightWithNoAirportToGoTo(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORG", Lat: 40, Lon: 8.55, TZ: "UTC"}, {IATA: "DST", Lat: 47, Lon: 8.55, TZ: "UTC"}},
		Carriers: []world.Carrier{{Designator: "XX", Hub: "ORG"}},
		Flights:  []world.Flight{{Carrier: "XX", Number: "0001", From: "ORG", To: "DST", DepMin: 600, ArrMin: 720, BlockMin: 120, Tail: "T1", Equipment: "320"}},
	}
	p := alternatePlan(m)
	p.Close(m, "ORG", 650)
	p.Inject(m, nil, []GroundStop{{Airport: "DST", Start: 700, End: 740, Departures: true}}, 650)
	if a := fates(p, m)["1"]; a.Divert != "" || a.AirHold != 20 || a.ArrDelay != 20 {
		t.Errorf("XX1 waits 20 minutes and lands: %+v", a)
	}
	// A person closes the second at 1100: the flight has no wait that the
	// plan knows.
	p.Close(m, "DST", 660)
	if a := fates(p, m)["1"]; a.Divert != "" || a.AirHold != 0 || a.ArrDelay != 0 {
		t.Errorf("XX1 keeps its time when the closure has no end: %+v", a)
	}
	p = alternatePlan(m)
	p.Close(m, "ORG", 650)
	p.Close(m, "DST", 650)
	if a := fates(p, m)["1"]; a.Divert != "" || a.AirHold != 0 || a.ArrDelay != 0 {
		t.Errorf("XX1 keeps its time: %+v", a)
	}
	// With the first airport open, the flight goes back to it: 778 km are
	// 57 minutes, and 10 more.
	p = alternatePlan(m)
	p.Close(m, "DST", 650)
	if a := fates(p, m)["1"]; a.Divert != "ORG" || a.AirHold != 67 || a.DivertAt != 720 {
		t.Errorf("XX1 flies 67 minutes to ORG: %+v", a)
	}
}
