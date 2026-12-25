package dayplan

import (
	"errors"
	"math"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// The cases of flow.go that the larger tests do not reach: 1 rule each,
// with the figures worked by hand.

// kindsOf is the count of the day's regulations by kind. The kind of a
// regulation of the Network Manager is empty.
func kindsOf(p *Plan) map[string]int {
	out := map[string]int{}
	_, regs, _ := p.Picture()
	for _, r := range regs {
		out[r.Kind]++
	}
	return out
}

// cancelAt cancels a flight as a carrier's operations do, and tells the
// plan at a minute of the day.
func cancelAt(p *Plan, m *world.Manifest, f world.Flight, now int) []Change {
	p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	return p.Release(m, f, now)
}

// rowsOf is the rows of the day's first initiative of a kind, for a
// carrier, in their order.
func rowsOf(p *Plan, carrier, kind string, now int) []ProgramFlight {
	for _, pr := range p.Programs(carrier, now) {
		if pr.Kind == kind {
			return pr.Mine
		}
	}
	return nil
}

func TestTheContiguousUnitedStates(t *testing.T) {
	us := func(lat, lon float64) world.Airport {
		return world.Airport{Country: "United States", Lat: lat, Lon: lon}
	}
	for _, c := range []struct {
		name string
		a    world.Airport
		want bool
	}{
		{"Miami", us(25.79, -80.29), true},
		{"Seattle", us(47.45, -122.31), true},
		{"Bangor", us(44.81, -68.83), true},
		{"an airport with no place", world.Airport{Country: "United States"}, true},
		{"Ponce, which is south of 24 degrees", us(18.01, -66.56), false},
		{"Anchorage, which is west of 125 degrees", us(61.17, -150.0), false},
		{"Shemya, which is east of 180 degrees", us(52.71, 174.11), false},
		{"Toronto, which is in Canada", world.Airport{Country: "Canada", Lat: 43.68, Lon: -79.63}, false},
	} {
		if got := Contiguous(c.a); got != c.want {
			t.Errorf("%s: contiguous %v, want %v", c.name, got, c.want)
		}
	}
}

// The demand is over the rate when more flights than the rate are due in
// some 60 consecutive minutes. A flight at 1500 is not in the 60 minutes
// that begin at 1400.
func TestTheDemandOfSixtyConsecutiveMinutes(t *testing.T) {
	for _, c := range []struct {
		times []int
		rate  int
		want  bool
	}{
		{[]int{14 * 60, 14*60 + 20, 14*60 + 40, 15 * 60}, 3, false},
		{[]int{14 * 60, 14*60 + 20, 14*60 + 40, 14*60 + 59}, 3, true},
		{[]int{14*60 + 59, 14*60 + 40, 14 * 60, 14*60 + 20}, 3, true},
		{[]int{14 * 60, 14*60 + 10, 14*60 + 20}, 3, false},
		{[]int{14 * 60, 14 * 60}, 1, true},
		{nil, 1, false},
	} {
		if got := over(c.times, c.rate); got != c.want {
			t.Errorf("flights at %v with a rate of %d: over %v, want %v", c.times, c.rate, got, c.want)
		}
	}
}

// A path from west to east at 40 degrees north. A degree of longitude is
// there 0.766 of a degree of latitude, so the path of 8 degrees is 6.128
// degrees of latitude long. The airspace is a circle of 1 degree about
// its middle: the path enters it after 3.064 less 1 of the 6.128, which
// is 0.3368 of its length.
func TestAPathFromWestToEast(t *testing.T) {
	ar := Area{Lat: 40, Lon: -90, RadiusKM: kmPerDegree}
	west := world.Airport{Country: "United States", Lat: 40, Lon: -94}
	east := world.Airport{Country: "United States", Lat: 40, Lon: -86}
	if at, ok := ar.Cross(west, east); !ok || math.Abs(at-0.3368) > 1e-4 {
		t.Errorf("the path enters the airspace at %v, want 0.3368", at)
	}
}

// The name of a regulation or a program for arrivals has the part of the
// day in which it begins: N from 2100 to 0459, E to 0659, M to 1159 and A
// to 2059.
func TestTheNameOfAProgramHasThePartOfTheDay(t *testing.T) {
	m := flowWorld()
	morning(m)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	for _, c := range []struct {
		start int
		want  string
	}{
		{0, "KORDA26N"}, {4*60 + 59, "KORDA26N"}, {5 * 60, "KORDA26E"}, {6*60 + 59, "KORDA26E"}, {7 * 60, "KORDA26M"},
		{11*60 + 59, "KORDA26M"}, {12 * 60, "KORDA26A"}, {20*60 + 59, "KORDA26A"}, {21 * 60, "KORDA26N"},
	} {
		if got := p.arrivalName(m, "ORD", c.start); got != c.want {
			t.Errorf("a program that begins at %s is %s, want %s", clock(c.start), got, c.want)
		}
	}
	if got := p.arrivalName(m, "XXX", 9*60); got != "XXXA26M" {
		t.Errorf("a program at an airport that the schedule does not have is %s", got)
	}
}

// The command centre issues nothing in each of these cases.
func TestWhenTheCommandCentreIssuesNoProgram(t *testing.T) {
	// The airport has 3 arrivals in its busiest hour, which is under the
	// least rate for a program. 3 flights are due in 20 minutes, and
	// somebody calls a rate of 1.
	m := flowWorld()
	for i := 0; i < 3; i++ {
		land(m, "AA", 100+i, "IND", "ORD", 8*60+i*20, 75, 100)
		land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
	}
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindGDP, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Rate: 1}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("an airport with 3 arrivals an hour has %v", k)
	}

	// The weather is from 1400 to 1500 and leaves 3 of 6 an hour. 2
	// flights are due in it, and 2 more in the 20 minutes after it: those
	// 2 are not of the demand.
	m = flowWorld()
	morning(m)
	for i := 0; i < 4; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 14*60+40+i*10, 75, 100)
	}
	hour := []Cell{{Name: "ORDA", Lat: 41.98, Lon: -87.90, RadiusKM: 50, Start: 14 * 60, End: 15 * 60, Factor: 0.5, Airports: []string{"ORD"}}}
	p = BuildWith(m, slotDay, calm, Options{Weather: hour, NoAirports: true})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("2 flights in the weather and 2 after it have %v", k)
	}

	// 4 flights are due in the weather, and the carrier cancelled 1 of
	// them before the weather was known: 3 are the demand.
	m = flowWorld()
	morning(m)
	var fs []world.Flight
	for i := 0; i < 4; i++ {
		fs = append(fs, land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	cancelAt(p, m, fs[1], 10*60)
	p.Inject(m, ordWeather(), nil, 10*60)
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("3 flights and 1 that was cancelled have %v", k)
	}

	// 6 flights are due from 1400 to 1450, and the weather is known at
	// 1340: each has left, the last at 1335. No flight can be held.
	m = flowWorld()
	morning(m)
	for i := 0; i < 6; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	p.Inject(m, ordWeather(), nil, 13*60+40)
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("6 flights that have left have %v", k)
	}

	// A ground delay program for an airport of Canada: the command centre
	// has no such airport.
	m = flowWorld()
	for i := 0; i < 6; i++ {
		land(m, "AA", 100+i, "IND", "YYZ", 8*60+i*10, 75, 100)
		land(m, "AA", 500+i, "IND", "YYZ", 14*60+i*10, 75, 100)
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindGDP, Airport: "YYZ", Start: 14 * 60, End: 15 * 60, Rate: 1}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("a ground delay program at Toronto has %v", k)
	}
}

// A flight that was cancelled before the program takes no slot in it. 5
// flights are due from 1400, 1 each 10 minutes, and the second is
// cancelled. The others have the slots at 1400, 1420, 1440 and 1500.
func TestACancelledFlightTakesNoSlotOfANewProgram(t *testing.T) {
	m := flowWorld()
	morning(m)
	var fs []world.Flight
	for i := 0; i < 5; i++ {
		fs = append(fs, land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	cancelAt(p, m, fs[1], 10*60)
	p.Inject(m, ordWeather(), nil, 10*60)
	for i, want := range []int{0, 0, 0, 10, 20} {
		if got := p.Of(fs[i]).ATFM; got != want {
			t.Errorf("the flight that is due at %s waits %d, want %d", clock(fs[i].ArrMin), got, want)
		}
	}
	if r := program(t, p, KindGDP); r.Flights != 2 || r.DelayMin != 30 {
		t.Errorf("the program has %d flights and %d minutes, want 2 and 30", r.Flights, r.DelayMin)
	}
}

// The warning that the command centre needs for a ground delay program
// alone is 60 minutes. Weather from 1400 that is known at 1300 has no
// ground stop. Weather that is known before the day begins has none
// either, when it begins in the first hour of the day.
func TestAProgramWithSixtyMinutesOfWarningHasNoGroundStop(t *testing.T) {
	m, _, _, _, _, _ := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	p.Inject(m, ordWeather(), nil, 13*60)
	if k := kindsOf(p); k[KindGDP] != 1 || k[KindGS] != 0 {
		t.Errorf("weather with 60 minutes of warning has %v, want 1 ground delay program alone", k)
	}

	m = flowWorld()
	morning(m)
	for i := 0; i < 6; i++ {
		land(m, "AA", 500+i, "MKE", "ORD", 50+i*10, 30, 100)
	}
	night := []Cell{{Name: "ORDN", Lat: 41.98, Lon: -87.90, RadiusKM: 50, Start: 50, End: 2*60 + 50, Factor: 0.5, Airports: []string{"ORD"}}}
	p = BuildWith(m, slotDay, calm, Options{Weather: night, NoAirports: true})
	if k := kindsOf(p); k[KindGDP] != 1 || k[KindGS] != 0 {
		t.Errorf("weather at 0050 that is known before the day has %v, want 1 ground delay program alone", k)
	}
	if r := program(t, p, KindGDP); r.Name != "KORDA26N" || r.Flights != 5 || r.DelayMin != 10+20+30+40+50 {
		t.Errorf("the program of the night is %+v", r)
	}
}

// A flight that has left holds the slot in which it lands. The weather is
// from 1600 to 1800 and is known at 1400. A flight from Frankfurt was due
// at 1600 and left 100 minutes late: it lands at 1740, and holds the slot
// of the 20 minutes from 1740. 6 flights from Indianapolis are due from
// 1600, 1 each 10 minutes.
//
//	due    1600 1610 1620 1630 1640 1650
//	slot   1600 1620 1640 1700 1720 1800
//	wait      0   10   20   30   40   70
func TestAFlightThatHasLeftHoldsTheSlotInWhichItLands(t *testing.T) {
	m := flowWorld()
	morning(m)
	far := land(m, "UA", 900, "FRA", "ORD", 16*60, 540, 300)
	var fs []world.Flight
	for i := 0; i < 6; i++ {
		fs = append(fs, land(m, "AA", 500+i, "IND", "ORD", 16*60+i*10, 75, 100))
	}
	p := BuildWith(m, slotDay, delays(map[string][2]int{"0900": {100, 100}}), Options{Calm: true, NoAirports: true})
	late := []Cell{{Name: "ORDA", Lat: 41.98, Lon: -87.90, RadiusKM: 50, Start: 16 * 60, End: 18 * 60, Factor: 0.5, Airports: []string{"ORD"}}}
	p.Inject(m, late, nil, 14*60)
	for i, want := range []int{0, 10, 20, 30, 40, 70} {
		if got := p.Of(fs[i]).ATFM; got != want {
			t.Errorf("the flight that is due at %s waits %d, want %d", clock(fs[i].ArrMin), got, want)
		}
	}
	if a := p.Of(far); a.ATFM != 0 || a.DepDelay != 100 {
		t.Errorf("the flight that has left has %+v", a)
	}
	rows := rowsOf(p, "UA", KindGDP, 14*60)
	if len(rows) != 1 || !rows[0].Exempt || !rows[0].Left || rows[0].Slot != 17*60+40 || rows[0].Wait != 0 {
		t.Errorf("the row of the flight that has left is %+v, want the slot at 1740 and no wait", rows)
	}
}

// The rows of a program. The program of subWorld ends at 1630 with the
// slot of D, and 2 flights that are due at 1700 and 1710 are not in it.
// A program lists the flights of 1 carrier in the order of their slots.
// A regulation of the Network Manager is no program, and neither is a
// program with no flight of the carrier.
func TestTheRowsOfAProgram(t *testing.T) {
	m, a, b, c, d, _ := subWorld()
	land(m, "AA", 520, "IND", "ORD", 17*60, 75, 100)
	land(m, "UA", 620, "IND", "ORD", 17*60+10, 75, 100)
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "DL", Hub: "ORD"})
	// Toronto has 4 arrivals an hour, and weather that leaves half.
	for i := 0; i < 4; i++ {
		land(m, "DL", 100+i, "IND", "YYZ", 8*60+i*15, 75, 100)
		land(m, "DL", 500+i, "IND", "YYZ", 14*60+i*10, 75, 100)
	}
	weather := append(ordWeather(), Cell{Name: "YYZA", Lat: 43.68, Lon: -79.63, RadiusKM: 50, Start: 14 * 60, End: 16 * 60, Factor: 0.5, Airports: []string{"YYZ"}})
	p := BuildWith(m, slotDay, calm, Options{Weather: weather, NoAirports: true})
	if k := kindsOf(p); k[KindGDP] != 1 || k[""] != 1 {
		t.Fatalf("the day has %v, want the program at O'Hare and the regulation at Toronto", k)
	}
	all := p.Programs("", -1)
	if len(all) != 1 || all[0].Kind != KindGDP || len(all[0].Mine) != 10 {
		t.Fatalf("the programs of all carriers are %+v, want the 10 flights of the program at O'Hare", all)
	}
	for i, want := range []int{14 * 60, 14*60 + 20, 14*60 + 40, 15 * 60, 15*60 + 20, 15*60 + 40, 16 * 60, 16*60 + 10, 16*60 + 20, 16*60 + 30} {
		if got := all[0].Mine[i].Slot; got != want {
			t.Errorf("row %d has the slot at %s, want %s", i, clock(got), clock(want))
		}
	}
	rows := rowsOf(p, "UA", KindGDP, -1)
	if len(rows) != 4 {
		t.Fatalf("UA has %d rows, want A, B, C and D: %+v", len(rows), rows)
	}
	for i, want := range []struct {
		f          world.Flight
		slot, wait int
	}{{a, 15 * 60, 30}, {b, 15*60 + 20, 40}, {c, 15*60 + 40, 50}, {d, 16*60 + 30, 60}} {
		if r := rows[i]; Key(r.Flight) != Key(want.f) || r.Slot != want.slot || r.Wait != want.wait || r.Owner != "UA" || r.Exempt || r.Left {
			t.Errorf("row %d of UA is %+v, want UA%s in the slot at %s", i, r, want.f.Number, clock(want.slot))
		}
	}
	if got := p.Programs("DL", -1); len(got) != 0 {
		t.Errorf("DL, which has no flight to O'Hare, has the programs %+v", got)
	}
	// A flight that does not fly is no row.
	cancelAt(p, m, b, 11*60)
	rows = rowsOf(p, "UA", KindGDP, 11*60)
	if len(rows) != 3 || Key(rows[0].Flight) != Key(a) || Key(rows[1].Flight) != Key(c) || Key(rows[2].Flight) != Key(d) {
		t.Errorf("after B was cancelled UA has the rows %+v, want A, C and D", rows)
	}
}

// A flight waits 180 minutes at the most. Somebody calls 1 an hour from
// 1400 to 2000, and 5 flights are due from 1400, 1 each 10 minutes. The
// fifth has the slot at 1800, 200 minutes after its time at 1440. It
// waits 180 minutes, and its controlled time is 1740.
func TestAFlightOfAProgramWaitsThreeHoursAtTheMost(t *testing.T) {
	m := flowWorld()
	morning(m)
	var fs []world.Flight
	for i := 0; i < 5; i++ {
		fs = append(fs, land(m, "UA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindGDP, Airport: "ORD", Start: 14 * 60, End: 20 * 60, Rate: 1}}})
	for i, want := range []int{0, 50, 100, 150, 180} {
		if got := p.Of(fs[i]).ATFM; got != want {
			t.Errorf("the flight that is due at %s waits %d, want %d", clock(fs[i].ArrMin), got, want)
		}
	}
	rows := rowsOf(p, "UA", KindGDP, -1)
	if a := p.Of(fs[4]); len(rows) != 5 || rows[4].Slot != 17*60+40 || rows[4].Wait != 180 || a.CTA != 17*60+40 {
		t.Errorf("the fifth flight has the row %+v and the controlled time %s, want 1740", rows, clock(a.CTA))
	}
	if r := program(t, p, KindGDP); r.MaxDelay != 180 || r.Rate != 1 || r.DelayMin != 480 {
		t.Errorf("the program is %+v, want 480 minutes and 180 at the most", r)
	}
}

// airMorning adds the flights from NTH to STH that give the airspace
// between them its normal rate: n an hour from 0900, for 1 hour.
func airMorning(m *world.Manifest, n int) {
	for i := 0; i < n; i++ {
		land(m, "AA", 100+i, "NTH", "STH", 9*60+45+i*(60/n), 60, 100)
	}
}

// enter adds a flight from NTH to STH that enters the airspace at a
// minute of the day. It leaves its gate 15 minutes before, and is 60
// minutes long.
func enter(m *world.Manifest, carrier string, n, at int) world.Flight {
	return land(m, carrier, n, "NTH", "STH", at+45, 60, 100)
}

// An airspace flow program takes the flights from the contiguous United
// States to the contiguous United States. Thunder Bay is in Canada, 13
// degrees north of the airspace and near its meridian. A flight from
// there to STH enters the airspace at 1421, and a flight from STH to
// there at 1423: neither has a slot, and the program of airWorld is as it
// is with neither.
func TestAnAirspaceFlowProgramTakesFlightsWithinTheUnitedStates(t *testing.T) {
	m, in, _ := airWorld()
	bay := world.Airport{IATA: "YQT", ICAO: "CYQT", Country: "Canada", Lat: 48.37, Lon: -89.32}
	m.Airports = append(m.Airports, bay)
	south := land(m, "UA", 900, "YQT", "STH", 15*60, 200, 100)
	north := land(m, "UA", 901, "STH", "YQT", 17*60+30, 200, 100)
	g := newGeography(m.Airports).airports
	if at, ok := airArea.Cross(bay, g["STH"]); !ok || int(math.Round(at*200)) != 161 {
		t.Fatalf("the path from Thunder Bay enters the airspace at %v of its length, want 161 minutes of 200", at)
	}
	if at, ok := airArea.Cross(g["STH"], bay); !ok || int(math.Round(at*200)) != 13 {
		t.Fatalf("the path to Thunder Bay enters the airspace at %v of its length, want 13 minutes of 200", at)
	}
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if r := program(t, p, KindAFP); r.Flights != 17 || r.DelayMin != 360 {
		t.Errorf("the program has %d flights and %d minutes, want 17 and 360", r.Flights, r.DelayMin)
	}
	for i, want := range []int{0, 5, 10, 15, 20, 25, 30, 30, 30, 30, 30, 30} {
		if got := p.Of(in[i]).ATFM; got != want {
			t.Errorf("entry %d waits %d, want %d", i, got, want)
		}
	}
	if a, b := p.Of(south), p.Of(north); a.ATFM != 0 || b.ATFM != 0 {
		t.Errorf("the flight from Canada waits %d and the flight to Canada %d", a.ATFM, b.ATFM)
	}
	if rows := rowsOf(p, "", KindAFP, -1); len(rows) != 18 {
		t.Errorf("the program has %d rows, want the 12 flights of the weather and the 6 that wait after it", len(rows))
	}
}

// The command centre issues no airspace flow program in each of these
// cases.
func TestWhenTheCommandCentreIssuesNoAirspaceFlowProgram(t *testing.T) {
	// The airspace has 3 entries in its busiest hour.
	m := flowWorld()
	airMorning(m, 3)
	for i := 0; i < 3; i++ {
		enter(m, "UA", 500+i, 14*60+i*5)
	}
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Area: airArea, Start: 14 * 60, End: 15 * 60, Rate: 1}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("an airspace with 3 entries an hour has %v", k)
	}

	// 4 flights enter in the hour, and the called rate is 6.
	m = flowWorld()
	airMorning(m, 12)
	for i := 0; i < 4; i++ {
		enter(m, "UA", 500+i, 14*60+i)
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Area: airArea, Start: 14 * 60, End: 15 * 60, Rate: 6}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("4 entries with a rate of 6 have %v", k)
	}

	// The program is for the entries from 1400 to 1430. 4 flights enter
	// then, and 3 in the 10 minutes after: those 3 are not of the demand.
	for i := 0; i < 3; i++ {
		enter(m, "UA", 600+i, 14*60+30+i*5)
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Area: airArea, Start: 14 * 60, End: 14*60 + 30, Rate: 6}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("4 entries in the time of the program and 3 after it have %v", k)
	}

	// The program of airWorld for the departures of the centre of New
	// York: no flight of the airspace leaves from there.
	m, _, _ = airWorld()
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5, Scope: Scope{Centres: []string{"ZNY"}}}}})
	if k := kindsOf(p); len(k) != 0 {
		t.Errorf("a program for the departures of ZNY has %v", k)
	}
}

// A program with no name has the name FCA, the day and its number.
func TestAnAirspaceFlowProgramWithNoNameHasANumber(t *testing.T) {
	m, _, _ := airWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if r := program(t, p, KindAFP); r.Name != "FCA261" {
		t.Errorf("the program is %s, want FCA261", r.Name)
	}
}

// A flight that has left holds the slot in which it enters the airspace,
// and has no wait. The program is for the entries from 1500 to 1600 at 6
// an hour, and is issued at 1500. A flight that was to enter at 1500 left
// 12 minutes late, at 1457: it enters at 1512 and holds the slot of the
// 10 minutes from 1510. 6 flights are still at their gates.
//
//	entry  1516 1521 1522 1523 1524 1525
//	slot   1520 1530 1540 1550 1600 1605
//	wait      4    9   18   27   36   40
func TestAFlightThatHasLeftHoldsTheSlotInWhichItEnters(t *testing.T) {
	m := flowWorld()
	airMorning(m, 12)
	gone := enter(m, "UA", 700, 15*60)
	fs := []world.Flight{enter(m, "UA", 701, 15*60+16)}
	for i := 0; i < 5; i++ {
		fs = append(fs, enter(m, "UA", 702+i, 15*60+21+i))
	}
	p := BuildWith(m, slotDay, delays(map[string][2]int{"0700": {12, 12}}), Options{Calm: true, NoAirports: true})
	p.Flows(m, []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 15 * 60, End: 16 * 60, Rate: 6}}, 15*60)
	for i, want := range []int{4, 9, 18, 27, 36, 40} {
		if a := p.Of(fs[i]); a.ATFM != want || a.DepDelay != want {
			t.Errorf("the flight that enters at %s waits %d, want %d", clock(fs[i].DepMin+15), a.ATFM, want)
		}
	}
	if a := p.Of(gone); a.ATFM != 0 || a.DepDelay != 12 {
		t.Errorf("the flight that has left has %+v", a)
	}
	if r := program(t, p, KindAFP); r.Flights != 6 || r.DelayMin != 134 {
		t.Errorf("the program has %d flights and %d minutes, want 6 and 134", r.Flights, r.DelayMin)
	}
	rows := rowsOf(p, "UA", KindAFP, 15*60)
	if len(rows) != 7 || Key(rows[0].Flight) != Key(gone) || !rows[0].Exempt || !rows[0].Left || rows[0].Slot != 15*60+10 {
		t.Errorf("the first row is %+v, want the flight that has left in the slot at 1510", rows)
	}
	if _, ok := p.Offer(m, gone, 15*60); ok {
		t.Error("the flight that has left has a choice of a route")
	}
}

// A flight that a ground delay program holds is not held by an airspace
// flow program. The program at STH is for the arrivals from 1500 to 1600
// at 6 an hour, and the fifth flight of airWorld waits 5 minutes for its
// slot there. In the airspace it has the slot of its entry with that
// wait, and no wait of its own. The flights that the program at STH does
// not hold take the slots that are left: the third waits 50 minutes and
// the fourth 55.
func TestAnAirspaceFlowProgramAfterAGroundDelayProgram(t *testing.T) {
	m, in, _ := airWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true, Flows: []Flow{
		{Kind: KindGDP, Airport: "STH", Start: 15 * 60, End: 16 * 60, Rate: 6},
		{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if r := program(t, p, KindGDP); r.Flights != 14 || r.DelayMin != 270 {
		t.Fatalf("the program at STH has %d flights and %d minutes, want 14 and 270", r.Flights, r.DelayMin)
	}
	for i, want := range []struct {
		wait int
		kind string
	}{{0, ""}, {5, KindAFP}, {50, KindAFP}, {55, KindAFP}, {5, KindGDP}, {10, KindGDP}, {15, KindGDP}} {
		if a := p.Of(in[i]); a.ATFM != want.wait || a.Program != want.kind {
			t.Errorf("flight %d waits %d in %q, want %d in %q", i, a.ATFM, a.Program, want.wait, want.kind)
		}
	}
	if r := program(t, p, KindAFP); r.Flights != 3 || r.DelayMin != 110 {
		t.Errorf("the airspace flow program has %d flights and %d minutes, want 3 and 110", r.Flights, r.DelayMin)
	}
	if _, ok := p.Offer(m, in[4], -1); ok {
		t.Error("a flight that the airspace flow program does not hold has a choice of a route")
	}
}

// A flight that waits for miles-in-trail is held by an airspace flow
// program too, and has the longer wait. 140 miles are a slot each 20
// minutes at STH from 1445: the first 3 flights of airWorld wait 0, 15
// and 30 minutes. In the airspace they wait 0, 5 and 10, and the fourth
// flight 15.
func TestAnAirspaceFlowProgramAfterMilesInTrail(t *testing.T) {
	m, in, _ := airWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true, Flows: []Flow{
		{Kind: KindMIT, Airport: "STH", Start: 14*60 + 45, End: 15 * 60, Miles: 140},
		{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if r := program(t, p, KindMIT); r.Flights != 2 || r.DelayMin != 45 {
		t.Fatalf("the restriction has %d flights and %d minutes, want 2 and 45", r.Flights, r.DelayMin)
	}
	for i, want := range []struct {
		wait int
		kind string
	}{{0, ""}, {15, KindMIT}, {30, KindMIT}, {15, KindAFP}, {20, KindAFP}} {
		if a := p.Of(in[i]); a.ATFM != want.wait || a.Program != want.kind {
			t.Errorf("flight %d waits %d in %q, want %d in %q", i, a.ATFM, a.Program, want.wait, want.kind)
		}
	}
	if r := program(t, p, KindAFP); r.Flights != 17 || r.DelayMin != 360 {
		t.Errorf("the airspace flow program has %d flights and %d minutes, want 17 and 360", r.Flights, r.DelayMin)
	}
}

// The flights that a required reroute takes, for the departures from
// 1400 to 1500. The reroute is issued at 1410.
//
//	UA500  left its gate at 1400                not taken
//	UA501  due off its gate at 1420, cancelled  not taken
//	UA502  due off its gate at 1440             8 minutes more
//	UA503  due at 1450, 20 minutes late         not taken: it leaves at 1510
//	UA504  due at 1350, 30 minutes late         8 minutes more: it leaves at 1420
//	UA505  a flight of 0 minutes at 1430        1 minute more
//
// A reroute that is issued at 1340 does not take UA499, which is due off
// its gate at 1350.
func TestTheFlightsThatARequiredRerouteTakes(t *testing.T) {
	m := flowWorld()
	early := land(m, "UA", 499, "NTH", "STH", 14*60+50, 60, 100)
	left := land(m, "UA", 500, "NTH", "STH", 15*60, 60, 100)
	cancelled := land(m, "UA", 501, "NTH", "STH", 15*60+20, 60, 100)
	plain := land(m, "UA", 502, "NTH", "STH", 15*60+40, 60, 100)
	late := land(m, "UA", 503, "NTH", "STH", 15*60+50, 60, 100)
	into := land(m, "UA", 504, "NTH", "STH", 14*60+50, 60, 100)
	zero := land(m, "UA", 505, "NTH", "STH", 14*60+30, 0, 100)
	own := delays(map[string][2]int{"0503": {20, 20}, "0504": {30, 30}})
	reroute := []Flow{{Kind: KindReroute, Area: airArea, Start: 14 * 60, End: 15 * 60}}

	p := BuildWith(m, slotDay, own, Options{Calm: true, NoAirports: true})
	p.Update(cancelled, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	changed := p.Flows(m, reroute, 14*60+10)
	for _, c := range []struct {
		f    world.Flight
		want int
	}{{early, 0}, {left, 0}, {cancelled, 0}, {plain, 8}, {late, 0}, {into, 8}, {zero, 1}} {
		if got := p.Of(c.f).Route; got != c.want {
			t.Errorf("UA%s flies %d minutes more, want %d", c.f.Number, got, c.want)
		}
	}
	if r := program(t, p, KindReroute); r.Flights != 3 || r.DelayMin != 17 {
		t.Errorf("the reroute has %d flights and %d minutes, want 3 and 17", r.Flights, r.DelayMin)
	}
	if len(changed) != 3 {
		t.Errorf("%d flights changed, want 3: %+v", len(changed), changed)
	}
	if a := p.Of(into); a.DepDelay != 30 || a.ArrDelay != 38 {
		t.Errorf("the flight that is 30 minutes late has %+v, want 38 minutes late in", a)
	}
	// A flight of the reroute that is cancelled flies no route.
	cancelAt(p, m, plain, 14*60+15)
	if r := program(t, p, KindReroute); r.Flights != 2 || r.DelayMin != 9 {
		t.Errorf("after the cancellation the reroute has %d flights and %d minutes, want 2 and 9", r.Flights, r.DelayMin)
	}

	p = BuildWith(m, slotDay, own, Options{Calm: true, NoAirports: true})
	p.Flows(m, reroute, 13*60+40)
	if a, b := p.Of(early), p.Of(left); a.Route != 0 || b.Route != 8 {
		t.Errorf("at 1340 the flight that is due at 1350 has %d minutes and the flight that is due at 1400 %d", a.Route, b.Route)
	}
}

// The flights that a miles-in-trail restriction takes. 20 miles are a
// slot each 2.86 minutes from 1400, for the flights that are due from
// 1400 to 1459.
//
//	due   1350 1400 1400   1401   1410 1500 1500
//	slot       1400 1402.9 1405.7 1410
//	wait     0    0    3      5      0    0    0
func TestTheFlightsThatMilesInTrailTakes(t *testing.T) {
	world5 := func() (*world.Manifest, []world.Flight) {
		m := flowWorld()
		var fs []world.Flight
		for i, due := range []int{13*60 + 50, 14 * 60, 14 * 60, 14*60 + 1, 14*60 + 10, 15 * 60, 15 * 60} {
			fs = append(fs, land(m, "UA", 500+i, "IND", "ORD", due, 75, 100))
		}
		return m, fs
	}
	m, fs := world5()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: 20}}})
	for i, want := range []int{0, 0, 3, 5, 0, 0, 0} {
		if got := p.Of(fs[i]).ATFM; got != want {
			t.Errorf("the flight that is due at %s waits %d, want %d", clock(fs[i].ArrMin), got, want)
		}
	}
	if rows := rowsOf(p, "UA", KindMIT, -1); len(rows) != 4 {
		t.Errorf("the restriction has %d rows, want the 4 flights that are due from 1400 to 1459", len(rows))
	}
	// 2 flights of UA in the restriction cannot exchange their slots, and
	// the desk's rule finds no exchange: the slots of a flow belong to no
	// carrier.
	if _, err := p.Substitute(m, fs[2], fs[3], -1); !errors.Is(err, ErrNoProgram) {
		t.Errorf("an exchange of 2 slots of a restriction says %v", err)
	}
	if best, ok := p.BestSub(m, fs[3], func(f world.Flight) int { return map[string]int{"0503": 300}[f.Number] + 100 }, -1); ok {
		t.Errorf("the rule finds an exchange in a restriction: %+v", best)
	}

	// No miles, miles under 0, an airport of Canada, and a flow of 1
	// flight, which is due at 1410: no restriction.
	for name, fl := range map[string]Flow{
		"no miles":             {Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60},
		"miles under 0":        {Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: -20},
		"an airport of Canada": {Kind: KindMIT, Airport: "YYZ", Start: 14 * 60, End: 15 * 60, Miles: 20},
		"a flow with no wait":  {Kind: KindMIT, Airport: "ORD", Start: 14*60 + 5, End: 15 * 60, Miles: 20},
	} {
		m, _ := world5()
		for i := 0; i < 3; i++ {
			land(m, "UA", 600+i, "IND", "YYZ", 14*60, 75, 100)
		}
		p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true, Flows: []Flow{fl}})
		if k := kindsOf(p); len(k) != 0 {
			t.Errorf("%s: the day has %v", name, k)
		}
	}

	// A restriction for the departures of the centre of Denver. 2 flights
	// from Denver and 2 from Indianapolis are due at 1400: the second from
	// Denver waits 3 minutes, and no flight from Indianapolis waits.
	m = flowWorld()
	ind := []world.Flight{land(m, "UA", 501, "IND", "ORD", 14*60, 75, 100), land(m, "UA", 502, "IND", "ORD", 14*60, 75, 100)}
	den := []world.Flight{land(m, "UA", 600, "DEN", "ORD", 14*60, 150, 100), land(m, "UA", 601, "DEN", "ORD", 14*60, 150, 100)}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: 20, Scope: Scope{Centres: []string{"ZDV"}}}}})
	if a, b, c, d := p.Of(ind[0]).ATFM, p.Of(ind[1]).ATFM, p.Of(den[0]).ATFM, p.Of(den[1]).ATFM; a != 0 || b != 0 || c != 0 || d != 3 {
		t.Errorf("the flights from Indianapolis wait %d and %d, and those from Denver %d and %d: want 0, 0, 0 and 3", a, b, c, d)
	}

	// A restriction that is issued at 1300. 3 flights that are due at
	// 1400, 1400 and 1401 have left, and hold the first 3 slots with no
	// wait. 2 flights are due at 1430: the first has the slot at 1428.6
	// and does not wait, and the second has the slot at 1431.4 and waits
	// 1 minute.
	m = flowWorld()
	fs = nil
	for _, due := range []int{14 * 60, 14 * 60, 14*60 + 1, 14*60 + 30, 14*60 + 30} {
		fs = append(fs, land(m, "UA", 500+len(fs), "IND", "ORD", due, 75, 100))
	}
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	p.Flows(m, []Flow{{Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: 20}}, 13*60)
	for i, want := range []int{0, 0, 0, 0, 1} {
		if got := p.Of(fs[i]).ATFM; got != want {
			t.Errorf("at 1300 the flight that is due at %s waits %d, want %d", clock(fs[i].ArrMin), got, want)
		}
	}
	if r := program(t, p, KindMIT); r.Flights != 1 || r.DelayMin != 1 {
		t.Errorf("the restriction of 1300 has %d flights and %d minutes, want 1 and 1", r.Flights, r.DelayMin)
	}
}

// The slots that a carrier cannot exchange. O'Hare has the weather of
// ordWeather, and 6 flights are due from 1400, 1 each 10 minutes. X is
// from Denver with 50 seats, and leaves its gate at 1230 for the slot at
// 1500. Y is from Milwaukee with 200 seats, and leaves at 1510 for the
// slot at 1540.
//
//	due    1400 1410 1420 1430 1440 1450
//	       AA   AA   AA   X    AA   Y
//	slot   1400 1420 1440 1500 1520 1540
//	wait      0   10   20   30   40   50
//
// Before the day the rule finds the exchange: Y waits 10 minutes in the
// slot at 1500 and X 70 in the slot at 1540, which saves 200 seats 40
// minutes and costs 50 seats 40: 6,000 seat-minutes. At 1300 X has left,
// and its slot is not for an exchange.
func TestASlotOfAFlightThatHasLeftIsNotExchanged(t *testing.T) {
	m := flowWorld()
	morning(m)
	for i := 0; i < 3; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
	}
	x := land(m, "UA", 610, "DEN", "ORD", 14*60+30, 150, 50)
	land(m, "AA", 503, "IND", "ORD", 14*60+40, 75, 100)
	y := land(m, "UA", 611, "MKE", "ORD", 14*60+50, 30, 200)
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if a, b := p.Of(x), p.Of(y); a.ATFM != 30 || b.ATFM != 50 {
		t.Fatalf("X waits %d and Y %d, want 30 and 50", a.ATFM, b.ATFM)
	}
	if best, ok := p.BestSub(m, y, seats, -1); !ok || Key(best.Up) != Key(y) || best.Gain != 6000 || best.UpNow != 10 || best.DownNow != 70 {
		t.Errorf("before the day the rule finds for Y %+v, want the exchange that saves 6,000", best)
	}
	if best, ok := p.BestSub(m, y, seats, 13*60); ok {
		t.Errorf("at 1300 the rule finds for Y %+v", best)
	}
	if best, ok := p.BestSub(m, x, seats, 13*60); ok {
		t.Errorf("at 1300 the rule finds for X, which has left, %+v", best)
	}
	if _, err := p.Substitute(m, y, x, 13*60); err == nil {
		t.Error("at 1300 Y took the slot of X, which has left")
	}
	if a, b := p.Of(x), p.Of(y); a.ATFM != 30 || b.ATFM != 50 {
		t.Errorf("after the tries X waits %d and Y %d", a.ATFM, b.ATFM)
	}
}

// More slots that a carrier cannot exchange: the slot of a flight that it
// has cancelled, and the slot of a flight that the program does not hold.
// A flight from Frankfurt is due at 1450 and is outside the scope: it
// has the slot of the 20 minutes from 1440. The exchange of D with A is
// refused in each order of the 2 flights.
func TestTheSlotsThatACarrierCannotExchange(t *testing.T) {
	m, a, b, _, d, _ := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	var cannot *CannotUseError
	if _, err := p.Substitute(m, d, a, -1); !errors.As(err, &cannot) || cannot.Flight != "UA604" {
		t.Errorf("D for the slot of A, with D named first: %v", err)
	}
	if _, err := p.Substitute(m, a, d, -1); !errors.As(err, &cannot) || cannot.Flight != "UA604" {
		t.Errorf("D for the slot of A, with A named first: %v", err)
	}
	p.Update(b, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	if _, err := p.Substitute(m, a, b, -1); err == nil || errors.Is(err, ErrNoProgram) {
		t.Errorf("an exchange with a flight that is cancelled says %v", err)
	}
	if err := p.Heir(a, b, -1); err == nil {
		t.Error("a flight that is cancelled was named for a slot")
	}
	if err := p.Heir(a, a, -1); err == nil {
		t.Error("a flight was named for its own slot")
	}

	m = flowWorld()
	morning(m)
	for i := 0; i < 3; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
	}
	a = land(m, "UA", 601, "IND", "ORD", 14*60+30, 75, 60)
	far := land(m, "UA", 900, "FRA", "ORD", 14*60+50, 540, 300)
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if x, y := p.Of(a), p.Of(far); x.ATFM != 50 || y.ATFM != 0 {
		t.Fatalf("A waits %d and the flight from Frankfurt %d, want 50 and 0", x.ATFM, y.ATFM)
	}
	if _, err := p.Substitute(m, a, far, -1); err == nil || errors.Is(err, ErrNoProgram) {
		t.Errorf("an exchange with a flight from outside the scope says %v", err)
	}
	if best, ok := p.BestSub(m, a, seats, -1); ok {
		t.Errorf("the rule finds for A %+v", best)
	}
	if x, y := p.Of(a), p.Of(far); x.ATFM != 50 || y.ATFM != 0 {
		t.Errorf("after the try A waits %d and the flight from Frankfurt %d", x.ATFM, y.ATFM)
	}
}

// An exchange brings the tallies of the program into line. D takes the
// slot of B at 1520 and is there at 1530, its own time: it does not wait.
// B takes the slot at 1630 and waits 110 minutes. The 2 waited 100
// minutes and wait 110. The program had 9 flights that waited 390
// minutes, and has 8 that wait 400.
func TestAnExchangeBringsTheTalliesIntoLine(t *testing.T) {
	m, _, b, _, d, _ := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if r := program(t, p, KindGDP); r.Flights != 9 || r.DelayMin != 390 || r.MaxDelay != 60 {
		t.Fatalf("the program has %d flights, %d minutes and %d at the most: want 9, 390 and 60", r.Flights, r.DelayMin, r.MaxDelay)
	}
	if _, err := p.Substitute(m, b, d, -1); err != nil {
		t.Fatal(err)
	}
	if x, y := p.Of(b), p.Of(d); x.ATFM != 110 || y.ATFM != 0 || y.Program != "" || y.Regulation != "" {
		t.Errorf("after the exchange B waits %d and D %d: %+v", x.ATFM, y.ATFM, y)
	}
	if r := program(t, p, KindGDP); r.Flights != 8 || r.DelayMin != 400 || r.MaxDelay != 110 {
		t.Errorf("the program has %d flights, %d minutes and %d at the most: want 8, 400 and 110", r.Flights, r.DelayMin, r.MaxDelay)
	}
}

func TestTheWordsOfAnExchangeThatIsNotMade(t *testing.T) {
	e := &RefusedError{Flight: "UA601", Reason: "crew duty limit: over a limit", Count: 1}
	if got := e.Error(); got != "the exchange is not made: with it the plan cancels UA601 (crew duty limit: over a limit)" {
		t.Errorf("1 flight: %q", got)
	}
	e.Count = 3
	if got := e.Error(); got != "the exchange is not made: with it the plan cancels UA601 (crew duty limit: over a limit), and harms 2 more flights" {
		t.Errorf("3 flights: %q", got)
	}
	e = &RefusedError{Flight: "UA601", Reserve: true, Count: 1}
	if got := e.Error(); got != "the exchange is not made: with it UA601 needs a reserve crew" {
		t.Errorf("a reserve: %q", got)
	}
}

// The flight that a carrier named takes the slot only when it can, at the
// time at which the cancellation is known. UA names C for the slot of A
// at 1500.
func TestTheNamedFlightTakesTheSlotOnlyWhenItCan(t *testing.T) {
	// C is cancelled too, and its cancellation is not yet known. B, the
	// next flight of UA, takes the slot of A and waits 20 minutes.
	m, a, b, c, d, _ := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if err := p.Heir(a, c, -1); err != nil {
		t.Fatal(err)
	}
	p.Update(c, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	cancelAt(p, m, a, 11*60)
	if x := p.Of(b); x.ATFM != 20 {
		t.Errorf("with C cancelled B waits %d, want 20 in the slot of A", x.ATFM)
	}

	// The cancellation of A is known at 1340. C is due off its gate at
	// 1335 and needs 30 minutes of notice: it can be at O'Hare at 1525,
	// which is after the slot of A. No flight can use that slot, and each
	// keeps its own.
	m, a, b, c, d, _ = subWorld()
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if err := p.Heir(a, c, -1); err != nil {
		t.Fatal(err)
	}
	cancelAt(p, m, a, 13*60+40)
	if x, y, z := p.Of(b), p.Of(c), p.Of(d); x.ATFM != 40 || y.ATFM != 50 || z.ATFM != 60 {
		t.Errorf("at 1340 B waits %d, C %d and D %d: want 40, 50 and 60", x.ATFM, y.ATFM, z.ATFM)
	}

	// UA names C for the slot of B at 1520, and then gives C the slot of A
	// at 1500 in an exchange: A has the slot at 1540. When B is cancelled,
	// C has an earlier slot than that of B and keeps it. A takes the slot
	// of B and waits 50 minutes, and D takes the slot at 1540 that A
	// leaves.
	m, a, b, c, d, _ = subWorld()
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if err := p.Heir(b, c, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Substitute(m, a, c, -1); err != nil {
		t.Fatal(err)
	}
	if x, y := p.Of(a), p.Of(c); x.ATFM != 70 || y.ATFM != 10 {
		t.Fatalf("after the exchange A waits %d and C %d, want 70 and 10", x.ATFM, y.ATFM)
	}
	cancelAt(p, m, b, 11*60)
	if x, y, z := p.Of(a), p.Of(c), p.Of(d); x.ATFM != 50 || y.ATFM != 10 || z.ATFM != 10 {
		t.Errorf("after B was cancelled A waits %d, C %d and D %d: want 50, 10 and 10", x.ATFM, y.ATFM, z.ATFM)
	}
}

// The name of a flight for a slot is used 1 time.
func TestTheNameForASlotIsUsedOnce(t *testing.T) {
	m, a, _, c, _, _ := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if err := p.Heir(a, c, -1); err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, r := range p.Snapshot(m).Regulations {
		if r.Book != nil {
			named += len(r.Book.Heir)
		}
	}
	if named != 1 {
		t.Fatalf("the program has %d names, want 1", named)
	}
	cancelAt(p, m, a, 11*60)
	if x := p.Of(c); x.ATFM != 10 {
		t.Fatalf("C waits %d in the slot of A, want 10", x.ATFM)
	}
	for _, r := range p.Snapshot(m).Regulations {
		if r.Book != nil && len(r.Book.Heir) != 0 {
			t.Errorf("the program keeps the name of a flight for a slot that was given: %v", r.Book.Heir)
		}
	}
}

// The answers to a route that the plan refuses, and an answer that
// changes nothing.
func TestTheAnswersToARouteThatChangeNothing(t *testing.T) {
	m, in, _ := airWorld()
	inside := land(m, "UA", 700, "MID", "STH", 15*60+12, 40, 100)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	// A flight that waits on the ground for its slot answers that it
	// waits on the ground.
	was := p.Of(in[5])
	tally := program(t, p, KindAFP)
	if changed, err := p.Answer(m, in[5], RouteGround, -1); err != nil || len(changed) != 0 {
		t.Errorf("the answer of a flight that waits already: %v %v", changed, err)
	}
	if a, r := p.Of(in[5]), program(t, p, KindAFP); a.ATFM != was.ATFM || a.CTA != was.CTA || r.Flights != tally.Flights || r.DelayMin != tally.DelayMin {
		t.Errorf("after the answer the flight has %+v and the program %d flights and %d minutes", a, r.Flights, r.DelayMin)
	}
	// A flight from MID begins in the airspace: it enters at its gate, at
	// 1432, and no route goes around.
	offer, ok := p.Offer(m, inside, -1)
	if !ok || offer.CanAround || offer.Around != 0 || offer.Now != RouteGround || offer.Ground != p.Of(inside).ATFM || offer.Ground == 0 {
		t.Errorf("the choice of the flight from the airspace is %+v", offer)
	}
	if _, err := p.Answer(m, inside, RouteAround, -1); err == nil {
		t.Error("a flight that begins in the airspace was routed around it")
	}
	// A flight that is cancelled, and a flight that has left: the seventh
	// flight leaves its gate at 1445 with its wait.
	p.Update(in[7], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	if _, err := p.Answer(m, in[7], RouteAround, -1); err == nil {
		t.Error("a flight that is cancelled was routed")
	}
	if _, err := p.Answer(m, in[6], RouteAround, 14*60+50); err == nil {
		t.Error("a flight that has left was routed")
	}
	if a := p.Of(in[6]); a.Route != 0 || a.ATFM == 0 {
		t.Errorf("the flight that has left has %+v", a)
	}

	// A flight of a ground delay program has no choice of a route.
	m, a, _, _, _, _ := subWorld()
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if _, ok := p.Offer(m, a, -1); ok {
		t.Error("a flight of a ground delay program has a choice of a route")
	}
	if _, err := p.Answer(m, a, RouteAround, -1); err == nil {
		t.Error("a flight of a ground delay program was routed")
	}
}

// A flight that goes back to the ground takes a slot that it can use.
// The airspace has 4 entries an hour, and somebody calls 2 from 1400 to
// 1500: a slot at 1400, 1430 and 1500, and then each 15 minutes. F enters
// at 1401 and has the slot at 1400. 2 flights of AA enter at 1440 and
// 1445: the first has the slot at 1430, and the second the slot at 1500
// and waits 15 minutes.
//
// F is routed out: it flies 8 minutes more, and no flight can use its
// slot. At 1345 it goes back to the ground. It is due off its gate at
// 1346 and needs 30 minutes of notice, so it enters at 1430 at the
// earliest. The slots at 1430 and 1500 are taken, and it has the slot at
// 1515: it waits 74 minutes.
func TestAFlightThatGoesBackToTheGroundTakesASlotThatItCanUse(t *testing.T) {
	m := flowWorld()
	airMorning(m, 4)
	f := enter(m, "UA", 700, 14*60+1)
	g1 := enter(m, "AA", 701, 14*60+40)
	g2 := enter(m, "AA", 702, 14*60+45)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Rate: 2}}})
	if a, b, c := p.Of(f), p.Of(g1), p.Of(g2); a.ATFM != 0 || b.ATFM != 0 || c.ATFM != 15 {
		t.Fatalf("the 3 flights wait %d, %d and %d: want 0, 0 and 15", a.ATFM, b.ATFM, c.ATFM)
	}
	offer, ok := p.Offer(m, f, -1)
	if want := (RouteOffer{Program: "FCAJX7", Kind: KindAFP, Around: 8, Ground: 0, CanAround: true, Now: RouteGround}); !ok || offer != want {
		t.Errorf("the choice of F is %+v, want %+v", offer, want)
	}
	changed, err := p.Answer(m, f, RouteAround, -1)
	if err != nil || len(changed) != 1 {
		t.Fatalf("the answer: %v %v", changed, err)
	}
	if a, c := p.Of(f), p.Of(g2); a.Route != 8 || a.ArrDelay != 8 || a.DepDelay != 0 || c.ATFM != 15 {
		t.Errorf("after F was routed out it has %+v, and the second flight of AA waits %d", a, c.ATFM)
	}
	if offer, _ := p.Offer(m, f, 13*60+45); offer.Now != RouteAround || offer.Ground != 74 {
		t.Errorf("at 1345 the choice of F is %+v, want 74 minutes on the ground", offer)
	}
	if _, err := p.Answer(m, f, RouteGround, 13*60+45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.Route != 0 || a.ATFM != 74 || a.CTA != 15*60+15 || a.ArrDelay != 74 {
		t.Errorf("after F went back to the ground it has %+v, want 74 minutes for the slot at 1515", a)
	}
}

// The choice of a flight that flies around an airspace flow program has
// the wait that it would have on the ground. In airWorld the flight that
// enters at 1430 is routed out, and the flights behind it move up. The
// first slot that is then free is at 1555: 85 minutes.
func TestTheChoiceOfAFlightThatFliesAround(t *testing.T) {
	m, in, _ := airWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if _, err := p.Answer(m, in[6], RouteAround, -1); err != nil {
		t.Fatal(err)
	}
	offer, ok := p.Offer(m, in[6], -1)
	if want := (RouteOffer{Program: "FCAJX7", Kind: KindAFP, Around: 8, Ground: 85, CanAround: true, Now: RouteAround}); !ok || offer != want {
		t.Errorf("the choice is %+v, want %+v", offer, want)
	}
}

// An airspace flow program that is added to a recorded day. The record is
// the least that a flight is late. A flight in the program is at the
// airspace at its slot, so the program is its story when the wait is
// longer than the record has the flight late off its gate.
//
// The program of airWorld is added at 1200. The flight that enters at
// 1430 waits 30 minutes. The record has it 10 minutes late out and 2
// late in: it then leaves 30 minutes late, and lands 20 minutes later
// than the record, 22 late. The flight that enters at 1440 waits 30
// minutes too. The record has it 40 minutes late out and 5 late in: the
// record is later than the slot, and stands.
func TestAnAirspaceFlowProgramOnARecordedDay(t *testing.T) {
	m, in, _ := airWorld()
	m.Replay = &world.Replay{Source: "a record"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
		switch Key(m.Flights[i]) {
		case Key(in[6]):
			m.Flights[i].Actual = &world.Actual{DepDelay: 10, ArrDelay: 2}
		case Key(in[8]):
			m.Flights[i].Actual = &world.Actual{DepDelay: 40, ArrDelay: 5}
			m.Flights[i].Tail = "N8"
		}
	}
	p := BuildWith(m, recordDay, nil, Options{NoAirports: true})
	if k := kindsOf(p); len(k) != 0 {
		t.Fatalf("the recorded day has %v with nothing added", k)
	}
	p.Flows(m, []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}, 12*60)
	if a := p.Of(in[1]); a.ATFM != 5 || a.DepDelay != 5 || a.ArrDelay != 5 || a.Program != KindAFP {
		t.Errorf("the flight that enters at 1405 has %+v, want a wait of 5", a)
	}
	if a := p.Of(in[6]); a.ATFM != 30 || a.DepDelay != 30 || a.ArrDelay != 22 || a.Program != KindAFP || a.Regulation != "FCAJX7" || a.CTA != 15*60 {
		t.Errorf("the flight that the record has 10 minutes late has %+v, want 30 late out and 22 late in", a)
	}
	if a := p.Of(in[8]); a.DepDelay != 40 || a.ArrDelay != 5 || a.Program != "" || a.Regulation == "FCAJX7" || a.CTA != 0 {
		t.Errorf("the flight that the record has 40 minutes late has %+v, want the record", a)
	}
	// The line of that flight is worked again, and the flight has the
	// record still.
	p.Replan(m, in[8].Carrier, "N8", 12*60)
	if a := p.Of(in[8]); a.DepDelay != 40 || a.ArrDelay != 5 || a.Cancelled {
		t.Errorf("after its line was worked again the flight has %+v, want the record", a)
	}
}

// An airport is in the centre of the nearest airport of the table. Of 2
// airports of the table at 1 distance, the first by its code is taken:
// the answer is the same each time.
func TestAnAirportBetweenTwoCentres(t *testing.T) {
	us := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, Country: "United States", Lat: lat, Lon: lon}
	}
	g := newGeography([]world.Airport{us("JFK", 40, -75), us("BOS", 40, -75), us("DEN", 39.86, -104.67), us("QQQ", 40.5, -75)})
	for i := 0; i < 64; i++ {
		if got := g.centre(g.airports["QQQ"]); got != "ZBW" {
			t.Fatalf("try %d: the centre is %s, want ZBW, which is the centre of BOS", i, got)
		}
	}
	if got := g.centre(us("WWW", 39, -104)); got != "ZDV" {
		t.Errorf("an airport near Denver is in %s", got)
	}
	if got := g.centre(world.Airport{IATA: "YYZ", Country: "Canada", Lat: 43.68, Lon: -79.63}); got != "" {
		t.Errorf("Toronto is in %s", got)
	}
}

// A flight that is put back asks again in an airspace flow program, with
// the minutes that it is late off its gate. The program is that of the
// test of a flight that goes back to the ground: slots at 1400, 1430 and
// 1500, and then each 15 minutes. F is to enter at 1401 and has the slot
// at 1400. It leaves 40 minutes late for its own reasons, and makes up
// 35 of them in the air.
//
// UA cancels F at 1100, and no flight can use its slot. At 1105 F is put
// back. It enters the airspace at 1441 with its own delay. The slots at
// 1430 and 1500 are taken, and it has the slot at 1515: it leaves 74
// minutes late.
func TestAFlightThatIsPutBackAsksAgainInAnAirspaceFlowProgram(t *testing.T) {
	m := flowWorld()
	airMorning(m, 4)
	f := enter(m, "UA", 700, 14*60+1)
	enter(m, "AA", 701, 14*60+40)
	enter(m, "AA", 702, 14*60+45)
	p := BuildWith(m, slotDay, delays(map[string][2]int{"0700": {40, 5}}), Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Rate: 2}}})
	if a := p.Of(f); a.ATFM != 0 || a.DepDelay != 40 || a.ArrDelay != 5 {
		t.Fatalf("before the cancellation F has %+v, want 40 minutes late out and 5 late in", a)
	}
	cancelAt(p, m, f, 11*60)
	if _, err := p.Reinstate(m, f, 0, 11*60+5, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.Cancelled || a.ATFM != 74 || a.DepDelay != 74 || a.Program != KindAFP || a.CTA != 15*60+15 {
		t.Errorf("F put back has %+v, want a wait of 74 minutes for the slot at 1515", a)
	}
}

// A ground stop at an airport of Canada is a regulation of the Network
// Manager's kind, with no scope: it holds each departure to the airport.
func TestAGroundStopOutsideTheUnitedStatesHasNoScope(t *testing.T) {
	m := flowWorld()
	near := land(m, "UA", 700, "IND", "YYZ", 13*60+55+75, 75, 100)
	far := land(m, "UA", 701, "FRA", "YYZ", 13*60+55+540, 540, 100)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		GroundStops: []GroundStop{{Airport: "YYZ", Start: 13*60 + 50, End: 14 * 60, Scope: &Scope{DistanceNM: 100}}}})
	_, regs, _ := p.Picture()
	if len(regs) != 1 || regs[0].Kind != "" || regs[0].Scope != nil || regs[0].Flights != 2 {
		t.Fatalf("the stop at Toronto is %+v, want a regulation with no kind and 2 flights", regs)
	}
	if a, b := p.Of(near), p.Of(far); a.ATFM == 0 || b.ATFM == 0 || a.Program != "" {
		t.Errorf("the flight from Indianapolis waits %d and the flight from Frankfurt %d", a.ATFM, b.ATFM)
	}
}

// An airport of the United States that is closed lets no flight leave,
// whatever the scope of the stop for its arrivals. O'Hare is closed from
// 1350 to 1400, with a stop for the departures within 100 miles. A flight
// to Denver is due off its gate at O'Hare at 1355, and leaves at 1400.
// Milwaukee is 58 miles from O'Hare, and a flight from there is held.
// Indianapolis is 154 miles from O'Hare, and a flight from there is not.
func TestAClosedAirportHoldsItsDeparturesWhateverTheScope(t *testing.T) {
	m := flowWorld()
	out := land(m, "UA", 700, "ORD", "DEN", 13*60+55+150, 150, 100)
	ind := land(m, "UA", 701, "IND", "ORD", 13*60+55+75, 75, 100)
	mke := land(m, "UA", 702, "MKE", "ORD", 13*60+55+30, 30, 100)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		GroundStops: []GroundStop{{Airport: "ORD", Start: 13*60 + 50, End: 14 * 60, Departures: true, Scope: &Scope{DistanceNM: 100}}}})
	if a, b, c := p.Of(out), p.Of(ind), p.Of(mke); a.ATFM != 5 || b.ATFM != 0 || c.ATFM == 0 || a.Program != KindGS {
		t.Errorf("the flight to Denver waits %d, the flight from Indianapolis %d and the flight from Milwaukee %d: want 5, 0 and a wait", a.ATFM, b.ATFM, c.ATFM)
	}
	if r := program(t, p, KindGS); r.Flights != 2 || r.Scope == nil || r.Scope.DistanceNM != 100 || r.MaxDelay != p.Of(mke).ATFM {
		t.Errorf("the stop is %+v, want 2 flights and the longest wait of %d", r, p.Of(mke).ATFM)
	}
}
