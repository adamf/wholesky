package dayplan

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// flowWorld is the airports of the tests of the command centre. Chicago
// O'Hare is the hub. Indianapolis is 154 nautical miles from it, Milwaukee
// 58, Denver 771 and Toronto 378. NTH, MID and STH are on 1 meridian, 4
// degrees of latitude from end to end, for the tests of an airspace.
func flowWorld() *world.Manifest {
	return &world.Manifest{
		Airports: []world.Airport{
			{IATA: "ORD", ICAO: "KORD", Country: "United States", Lat: 41.98, Lon: -87.90},
			{IATA: "IND", ICAO: "KIND", Country: "United States", Lat: 39.72, Lon: -86.29},
			{IATA: "MKE", ICAO: "KMKE", Country: "United States", Lat: 42.95, Lon: -87.90},
			{IATA: "DEN", ICAO: "KDEN", Country: "United States", Lat: 39.86, Lon: -104.67},
			{IATA: "ANC", ICAO: "PANC", Country: "United States", Lat: 61.17, Lon: -150.0},
			{IATA: "YYZ", ICAO: "CYYZ", Country: "Canada", Lat: 43.68, Lon: -79.63},
			{IATA: "FRA", ICAO: "EDDF", Country: "Germany", Lat: 50.03, Lon: 8.57},
			{IATA: "NTH", ICAO: "KNTH", Country: "United States", Lat: 37, Lon: -90},
			{IATA: "MID", ICAO: "KMID", Country: "United States", Lat: 35.5, Lon: -90},
			{IATA: "STH", ICAO: "KSTH", Country: "United States", Lat: 33, Lon: -90},
		},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}, {Designator: "AA", Hub: "ORD"}},
	}
}

// land adds a flight that is to land at a minute of the day.
func land(m *world.Manifest, carrier string, n int, from, to string, arr, block, seats int) world.Flight {
	f := world.Flight{Carrier: carrier, Number: pad(n), From: from, To: to, DepMin: arr - block, ArrMin: arr, BlockMin: block, Seats: seats}
	m.Flights = append(m.Flights, f)
	return f
}

// morning adds the arrivals that set the normal rate of O'Hare: 6 an hour
// from 0800 to 0950.
func morning(m *world.Manifest) {
	for i := 0; i < 12; i++ {
		land(m, "AA", 100+i, "IND", "ORD", 8*60+i*10, 75, 100)
	}
}

func ordWeather() []Cell {
	return []Cell{{Name: "ORDA", Lat: 41.98, Lon: -87.90, RadiusKM: 50, Start: 14 * 60, End: 16 * 60, Factor: 0.5, Airports: []string{"ORD"}}}
}

func program(t *testing.T, p *Plan, kind string) Regulation {
	t.Helper()
	_, regs, _ := p.Picture()
	for _, r := range regs {
		if r.Kind == kind {
			return r
		}
	}
	t.Fatalf("the day has no initiative of the kind %q: %+v", kind, regs)
	return Regulation{}
}

// The command centre calls 3 an hour where the weather leaves half of 6,
// and gives each arrival a slot by its scheduled time. The slots are 20
// minutes apart to the end of the weather at 1600, and 10 minutes apart
// after it. 12 flights are due from 1400 to 1550, 1 each 10 minutes, and
// then 1 each 20 minutes.
//
//	due   1400 1410 1420 1430 1440 1450 1500 1510 1520 1530 1540 1550
//	slot  1400 1420 1440 1500 1520 1540 1600 1610 1620 1630 1640 1650
//	wait     0   10   20   30   40   50   60   60   60   60   60   60
//	due   1600 1620 1640 1700 1720 1740 1800
//	slot  1700 1710 1720 1730 1740 1750 1800
//	wait    60   50   40   30   20   10    0
//
// The flight that is due at 1800 does not wait, and the program ends
// before it. 17 flights wait 720 minutes.
func TestTheCommandCentreCallsARateAndRationsBySchedule(t *testing.T) {
	m := flowWorld()
	morning(m)
	var in, after []world.Flight
	for i := 0; i < 12; i++ {
		in = append(in, land(m, []string{"UA", "AA"}[i%2], 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	for i := 0; i < 7; i++ {
		after = append(after, land(m, "UA", 600+i, "IND", "ORD", 16*60+i*20, 75, 100))
	}
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	r := program(t, p, KindGDP)
	if r.Name != "KORDA26A" || r.Airport != "ORD" || r.Rate != 3 || r.NormalRate != 6 || r.Mode != ModeGDP || r.Start != 14*60 || r.End != 17*60+50 {
		t.Errorf("the program is %+v, want 3 an hour of 6 from 1400 to 1750", r)
	}
	if !reflect.DeepEqual(r.Rates, []int{3, 3, 6, 6}) {
		t.Errorf("the rates of the 4 hours are %v, want 3, 3, 6 and 6", r.Rates)
	}
	if r.Flights != 17 || r.DelayMin != 720 || r.MaxDelay != 60 || r.Scope == nil || r.Scope.DistanceNM != 0 || r.CauseText != "WA 84" {
		t.Errorf("the program holds %d flights for %d minutes, the longest %d: %+v", r.Flights, r.DelayMin, r.MaxDelay, r)
	}
	for i, want := range []int{0, 10, 20, 30, 40, 50, 60, 60, 60, 60, 60, 60} {
		if a := p.Of(in[i]); a.ATFM != want || a.DepDelay != want || a.ArrDelay != want {
			t.Errorf("the flight that is due at %s waits %d, want %d: %+v", clock(in[i].ArrMin), a.ATFM, want, a)
		}
	}
	for i, want := range []int{60, 50, 40, 30, 20, 10, 0} {
		if a := p.Of(after[i]); a.ATFM != want || a.ArrDelay != want {
			t.Errorf("the flight that is due at %s, after the weather, waits %d, want %d: %+v", clock(after[i].ArrMin), a.ATFM, want, a)
		}
	}
	// The flight that is due at 1500 has the slot at 1600. Its expect
	// departure clearance time is 60 minutes and the taxi time after its
	// time off the gate at 1345.
	out, _ := p.TaxiTimes("IND")
	if a := p.Of(in[6]); a.Program != KindGDP || a.CTA != 16*60 || a.CTOT != 13*60+45+60+out || a.Regulation != "KORDA26A" || a.Cause.String() != "WA 84" {
		t.Errorf("the flight that is due at 1500 has %+v, want the slot at 1600 in the program", a)
	}
	// A flight that does not wait has no program.
	if a := p.Of(after[6]); a.Program != "" || a.CTA != 0 || a.CTOT != 0 || a.Regulation != "" {
		t.Errorf("the flight that is due at 1800 has %+v", a)
	}
	if _, _, sum := p.Picture(); sum.Slotted != 17 || sum.SlotDelayMin != 720 || sum.Regulations != 1 {
		t.Errorf("the day's summary has %+v", sum)
	}
}

// The rate is for any 60 consecutive minutes. 4 arrivals from 1445 to 1515
// are 2 in each hour of the clock, and 4 in 60 minutes: more than the 3
// that the weather leaves. The slots are at 1400 and each 20 minutes.
//
//	due   1445 1455 1505 1515
//	slot  1440 1500 1520 1540
//	wait     0    5   15   25
//
// With 3 of them the demand is not over the rate, and the command centre
// issues nothing.
func TestAProgramIsIssuedOnlyWhenTheDemandIsOverTheRate(t *testing.T) {
	build := func(n int) (*Plan, []world.Flight) {
		m := flowWorld()
		morning(m)
		var fs []world.Flight
		for i := 0; i < n; i++ {
			fs = append(fs, land(m, "UA", 500+i, "IND", "ORD", 14*60+45+i*10, 75, 100))
		}
		return BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true}), fs
	}
	p, fs := build(4)
	if r := program(t, p, KindGDP); r.Flights != 3 || r.DelayMin != 45 || r.Rate != 3 {
		t.Errorf("the program is %+v, want 3 flights held for 45 minutes", r)
	}
	for i, want := range []int{0, 5, 15, 25} {
		if a := p.Of(fs[i]); a.ATFM != want {
			t.Errorf("arrival %d waits %d, want %d", i, a.ATFM, want)
		}
	}
	p, fs = build(3)
	if _, regs, sum := p.Picture(); len(regs) != 0 || sum.Regulations != 0 || sum.Slotted != 0 {
		t.Errorf("3 arrivals in 60 minutes are not over a rate of 3, and the day has %+v", regs)
	}
	for _, f := range fs {
		if a := p.Of(f); a.ATFM != 0 || a.DepDelay != 0 {
			t.Errorf("%s waits with no program: %+v", Key(f), a)
		}
	}
	// 60 minutes from 1400 end before 1500.
	if !over([]int{885, 895, 905, 915}, 3) || over([]int{840, 860, 880, 900}, 3) || !over([]int{899, 880, 860, 840}, 3) || over(nil, 0) {
		t.Error("over does not count the flights of 60 consecutive minutes")
	}
	// A rate that somebody calls is the rate, and 1 is the least.
	if called(Flow{Rate: 20, Factor: 0.5}, 6) != 20 || called(Flow{Factor: 0.75}, 6) != 4 || called(Flow{Factor: 0.1}, 6) != 1 {
		t.Error("the called rate")
	}
}

// A program takes the departures of its scope. With a scope of 500
// nautical miles the 2 flights from Denver are not held, and neither is
// the flight from Toronto nor the flight from Frankfurt: each has its slot
// at its own time, and they take their slots first. The rate is 3, called
// by the event. The slots are at 1400 and each 20 minutes to 1600, then
// each 10 minutes.
//
//	Denver 1420, Denver 1440, Frankfurt 1500, Toronto 1510
//	slots  1420          1440         1500            1520
//
//	Indianapolis  due  1400 1410 1420 1430
//	              slot 1400 1540 1600 1610
//	              wait    0   90  100  100
func TestAProgramTakesTheDeparturesOfItsScope(t *testing.T) {
	build := func(scope Scope) (*Plan, map[string]world.Flight) {
		m := flowWorld()
		morning(m)
		fs := map[string]world.Flight{}
		for i := 0; i < 4; i++ {
			fs["IND"+itoa(i+1)] = land(m, "UA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
		}
		fs["DEN1"] = land(m, "UA", 601, "DEN", "ORD", 14*60+20, 150, 100)
		fs["DEN2"] = land(m, "UA", 602, "DEN", "ORD", 14*60+40, 150, 100)
		fs["YYZ"] = land(m, "UA", 603, "YYZ", "ORD", 15*60+10, 90, 100)
		fs["FRA"] = land(m, "UA", 604, "FRA", "ORD", 15*60, 540, 300)
		fs["MKE"] = land(m, "UA", 605, "MKE", "ORD", 17*60, 45, 100)
		p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
			Flows: []Flow{{Kind: KindGDP, Airport: "ORD", Start: 14 * 60, End: 16 * 60, Rate: 3, Scope: scope}}})
		return p, fs
	}
	p, fs := build(Scope{DistanceNM: 500})
	for name, want := range map[string]int{"IND1": 0, "IND2": 90, "IND3": 100, "IND4": 100, "DEN1": 0, "DEN2": 0, "YYZ": 0, "FRA": 0} {
		if a := p.Of(fs[name]); a.ATFM != want || a.ArrDelay != want {
			t.Errorf("with a scope of 500 miles %s waits %d, want %d", name, a.ATFM, want)
		}
	}
	r := program(t, p, KindGDP)
	if r.Scope == nil || r.Scope.DistanceNM != 500 || r.Flights != 3 || r.DelayMin != 290 || r.Rate != 3 {
		t.Errorf("the program is %+v %+v", r, r.Scope)
	}
	exempt := map[string]bool{}
	for _, pr := range p.Programs("UA", -1) {
		for _, row := range pr.Mine {
			exempt[row.Flight.From+row.Flight.Number] = row.Exempt
		}
	}
	if !exempt["DEN0601"] || !exempt["YYZ0603"] || !exempt["FRA0604"] || exempt["IND0501"] {
		t.Errorf("the flights that the program does not hold are %v", exempt)
	}
	// With all the contiguous United States in the scope the flights from
	// Denver wait too. Toronto and Frankfurt are not in it, and have the
	// slots at 1500 and 1520. Of the 2 flights that are due at 1420, the
	// one from Indianapolis has the lower number and is first.
	//
	//	due   1400 1410 1420 1420 1430 1440
	//	      IND1 IND2 IND3 DEN1 IND4 DEN2
	//	slot  1400 1420 1440 1540 1600 1610
	//	wait     0   10   20   80   90   90
	p, fs = build(Scope{})
	for name, want := range map[string]int{"IND1": 0, "IND2": 10, "IND3": 20, "DEN1": 80, "IND4": 90, "DEN2": 90, "YYZ": 0, "FRA": 0} {
		if a := p.Of(fs[name]); a.ATFM != want {
			t.Errorf("with all the contiguous United States in the scope %s waits %d, want %d", name, a.ATFM, want)
		}
	}
	// An airport of Canada that the scope names is held. The 2 flights
	// from Denver and the flight from Frankfurt have the slots at 1420,
	// 1440 and 1500. The 3 later flights from Indianapolis have those at
	// 1520, 1540 and 1600, and Toronto, due at 1510, has the slot at 1610.
	p, fs = build(Scope{DistanceNM: 500, Airports: []string{"YYZ"}})
	if a := p.Of(fs["YYZ"]); a.ATFM != 60 || a.Program != KindGDP {
		t.Errorf("Toronto is in the scope and waits %d, want 60: %+v", a.ATFM, a)
	}
	if a := p.Of(fs["IND2"]); a.ATFM != 70 {
		t.Errorf("with Toronto in the scope the second flight from Indianapolis waits %d, want 70", a.ATFM)
	}
	// A scope of centres. Indianapolis is in its own centre, and Milwaukee
	// is in Chicago's, with the nearest airport of the table. The schedule
	// has 3 airports of the table: O'Hare, Indianapolis and Denver.
	p, fs = build(Scope{Centres: []string{"ZID"}})
	if a, b := p.Of(fs["IND2"]), p.Of(fs["DEN1"]); a.ATFM == 0 || b.ATFM != 0 {
		t.Errorf("with the centre of Indianapolis in the scope: Indianapolis waits %d and Denver %d", a.ATFM, b.ATFM)
	}
	p, fs = build(Scope{Centres: []string{"ZAU", "ZDV"}})
	if a, b := p.Of(fs["IND2"]), p.Of(fs["DEN2"]); a.ATFM != 0 || b.ATFM == 0 {
		t.Errorf("with the centres of Chicago and Denver in the scope: Indianapolis waits %d and Denver %d", a.ATFM, b.ATFM)
	}
	// An airport that the scope leaves out is not held.
	p, fs = build(Scope{Exempt: []string{"IND"}})
	if a, b := p.Of(fs["IND2"]), p.Of(fs["DEN2"]); a.ATFM != 0 || b.ATFM == 0 {
		t.Errorf("with Indianapolis exempt: Indianapolis waits %d and Denver %d", a.ATFM, b.ATFM)
	}
	g := newGeography(flowWorld().Airports)
	for code, want := range map[string]string{"ORD": "ZAU", "MKE": "ZAU", "IND": "ZID", "DEN": "ZDV", "STH": "ZID", "NTH": "ZID", "ANC": "", "YYZ": "", "FRA": ""} {
		if got := g.centre(g.airports[code]); got != want {
			t.Errorf("the centre of %s is %q, want %q", code, got, want)
		}
	}
	if p.CentreOf(flowWorld(), "MKE") != "ZAU" || (*Plan)(nil).CentreOf(flowWorld(), "MKE") != "" {
		t.Error("CentreOf")
	}
	if !Contiguous(world.Airport{Country: "United States"}) || Contiguous(world.Airport{Country: "Canada"}) || Contiguous(g.airports["ANC"]) ||
		Contiguous(world.Airport{Country: "United States", Lat: 21.3, Lon: -157.9}) || Contiguous(world.Airport{Country: "United States", Lat: 18.4, Lon: -66.0}) {
		t.Error("Contiguous")
	}
}

// stopWorld is an arrival at O'Hare from Indianapolis each 10 minutes from
// 1400 to 1550, each 75 minutes after it leaves its gate.
func stopWorld() (*world.Manifest, []world.Flight) {
	m := flowWorld()
	morning(m)
	var fs []world.Flight
	for i := 0; i < 12; i++ {
		fs = append(fs, land(m, "UA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	return m, fs
}

// Weather that comes with less than 60 minutes of warning has a ground
// stop first. At 1330 the weather is 30 minutes away. The stop is from
// 1330 to 1445, 75 minutes, for the departures within 525 nautical miles.
// The 5 flights that left by 1330 are in the air. The 7 that are due off
// the gate from 1335 to 1435 are held, and leave from 1445 at the normal
// rate, 1 each 10 minutes: each waits 70 minutes.
//
// The ground delay program holds the same 7 flights for less: 50 minutes
// for the first and 60 for the others. The stop is the longer wait, and
// each flight has the stop as its cause.
func TestWeatherWithLittleWarningHasAGroundStopFirst(t *testing.T) {
	m, fs := stopWorld()
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	p.Inject(m, ordWeather(), nil, 13*60+30)
	stop := program(t, p, KindGS)
	if stop.Name != "KORDGS26" || stop.Start != 13*60+30 || stop.End != 14*60+45 || stop.Scope == nil || stop.Scope.DistanceNM != 525 || stop.Flights != 7 || stop.DelayMin != 490 || stop.Issued != 13*60+30 {
		t.Errorf("the stop is %+v %+v, want 1330 to 1445 for 525 miles, 7 flights for 490 minutes", stop, stop.Scope)
	}
	gdp := program(t, p, KindGDP)
	if gdp.Flights != 7 || gdp.DelayMin != 410 || gdp.Rate != 3 || gdp.End != 16*60+50 {
		t.Errorf("the program is %+v, want 7 flights for 410 minutes to 1650", gdp)
	}
	for i, f := range fs {
		a := p.Of(f)
		switch {
		case i < 5 && (a.ATFM != 0 || a.DepDelay != 0):
			t.Errorf("arrival %d had left and is held: %+v", i, a)
		case i >= 5 && (a.ATFM != 70 || a.DepDelay != 70 || a.ArrDelay != 70 || a.Program != KindGS || a.Regulation != "KORDGS26" || a.CTA != 0):
			t.Errorf("arrival %d waits %d for %s, want 70 for the stop: %+v", i, a.ATFM, a.Regulation, a)
		}
	}
	// A flight has a slot in each of the 2: the stop's first.
	if s := p.Slots(fs[5]); len(s) != 2 || s[0].Kind != KindGS || s[0].Wait != 70 || s[1].Kind != KindGDP || s[1].Wait != 50 || s[1].At != 15*60+40 {
		t.Errorf("the flight that is due at 1450 holds %+v", s)
	}

	// With 65 minutes of warning the command centre issues the program
	// alone. At 1255 the 2 flights that left by then are in the air.
	//
	//	due   1420 1430 1440 1450 1500 1510 ... 1550
	//	slot  1440 1500 1520 1540 1600 1610 ... 1650
	//	wait    20   30   40   50   60   60 ...   60
	m, fs = stopWorld()
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	p.Inject(m, ordWeather(), nil, 12*60+55)
	if _, regs, _ := p.Picture(); len(regs) != 1 || regs[0].Kind != KindGDP {
		t.Fatalf("with 65 minutes of warning the day has %+v, want 1 ground delay program", regs)
	}
	for i, want := range []int{0, 0, 20, 30, 40, 50, 60, 60, 60, 60, 60, 60} {
		if a := p.Of(fs[i]); a.ATFM != want {
			t.Errorf("with 65 minutes of warning arrival %d waits %d, want %d", i, a.ATFM, want)
		}
	}

	// Weather of 40 minutes with little warning has a stop and no
	// program: the stop ends with the weather at 1440, after 70 minutes,
	// and takes the departures within 490 miles. The flights that are due
	// off the gate from 1335 leave from 1440, and each waits 65 minutes.
	m, fs = stopWorld()
	p = BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	short := ordWeather()
	short[0].End = 14*60 + 40
	p.Inject(m, short, nil, 13*60+30)
	_, regs, _ := p.Picture()
	if len(regs) != 1 || regs[0].Kind != KindGS || regs[0].End != 14*60+40 || regs[0].Scope.DistanceNM != 490 || regs[0].Flights != 7 || regs[0].DelayMin != 455 {
		t.Fatalf("short weather with little warning has %+v, want 1 stop to 1440", regs)
	}
	if a := p.Of(fs[5]); a.ATFM != 65 || a.Program != KindGS {
		t.Errorf("the flight that is due off the gate at 1335 waits %d, want 65: %+v", a.ATFM, a)
	}
	if a := p.Of(fs[11]); a.ATFM != 65 {
		t.Errorf("the flight that is due off the gate at 1435 waits %d, want 65", a.ATFM)
	}
}

// A stop of the command centre holds the departures of its scope. A stop
// that somebody adds with no scope holds all those of the contiguous
// United States, and no flight from another country. A flight from Denver
// is outside a scope of 525 miles.
func TestAGroundStopHoldsTheDeparturesOfItsScope(t *testing.T) {
	build := func(scope *Scope) (*Plan, map[string]world.Flight) {
		m := flowWorld()
		morning(m)
		fs := map[string]world.Flight{
			"IND": land(m, "UA", 500, "IND", "ORD", 15*60+15, 75, 100),
			"DEN": land(m, "UA", 501, "DEN", "ORD", 16*60+30, 150, 100),
			"YYZ": land(m, "UA", 502, "YYZ", "ORD", 15*60+30, 90, 100),
		}
		p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
			GroundStops: []GroundStop{{Airport: "ORD", Start: 13*60 + 30, End: 15 * 60, Scope: scope}}})
		return p, fs
	}
	// Each of the 3 is due off the gate at 1400. The stop lifts at 1500,
	// and the 2 that it holds leave at 1500 and 1510.
	p, fs := build(nil)
	if a, b, c := p.Of(fs["IND"]), p.Of(fs["DEN"]), p.Of(fs["YYZ"]); a.ATFM != 60 || b.ATFM != 70 || c.ATFM != 0 || a.Program != KindGS {
		t.Errorf("with no scope Indianapolis waits %d, Denver %d and Toronto %d, want 60, 70 and 0", a.ATFM, b.ATFM, c.ATFM)
	}
	p, fs = build(&Scope{DistanceNM: 525})
	if a, b := p.Of(fs["IND"]), p.Of(fs["DEN"]); a.ATFM != 60 || b.ATFM != 0 {
		t.Errorf("with a scope of 525 miles Indianapolis waits %d and Denver %d, want 60 and 0", a.ATFM, b.ATFM)
	}
	if r := program(t, p, KindGS); r.Flights != 1 || r.Scope.DistanceNM != 525 || r.MaxDelay != 60 {
		t.Errorf("the stop is %+v", r)
	}
}

// subWorld is O'Hare under the weather with 4 flights of UA among those of
// AA. The slots are at 1400 and each 20 minutes to 1600, then each 10
// minutes.
//
//	due    1400 1410 1420 1430 1440 1450 1500 1510 1520 1530
//	       AA   AA   AA   A    B    C    AA   AA   AA   D
//	slot   1400 1420 1440 1500 1520 1540 1600 1610 1620 1630
//	wait      0   10   20   30   40   50   60   60   60   60
//
// A has 60 seats, B 180, C 120 and D 250.
func subWorld() (m *world.Manifest, a, b, c, d world.Flight, aa []world.Flight) {
	m = flowWorld()
	morning(m)
	for i := 0; i < 3; i++ {
		aa = append(aa, land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100))
	}
	a = land(m, "UA", 601, "IND", "ORD", 14*60+30, 75, 60)
	b = land(m, "UA", 602, "IND", "ORD", 14*60+40, 75, 180)
	c = land(m, "UA", 603, "IND", "ORD", 14*60+50, 75, 120)
	for i := 0; i < 3; i++ {
		aa = append(aa, land(m, "AA", 510+i, "IND", "ORD", 15*60+i*10, 75, 100))
	}
	d = land(m, "UA", 604, "IND", "ORD", 15*60+30, 75, 250)
	return m, a, b, c, d, aa
}

func seats(f world.Flight) int { return f.Seats }

// A carrier exchanges the slots of 2 of its flights. B takes the slot at
// 1500 and waits 20 minutes, and A takes the slot at 1520 and waits 50.
// The 2 waited 70 minutes before and wait 70 after.
func TestACarrierSubstitutesTwoOfItsFlights(t *testing.T) {
	m, a, b, c, d, aa := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if x, y := p.Of(a), p.Of(b); x.ATFM != 30 || y.ATFM != 40 || x.CTA != 15*60 || y.CTA != 15*60+20 {
		t.Fatalf("before the substitution A waits %d and B %d", x.ATFM, y.ATFM)
	}
	was, err := p.Substitute(m, a, b, -1)
	if err != nil {
		t.Fatal(err)
	}
	if len(was) != 2 || was[0].Was.ATFM != 30 || was[1].Was.ATFM != 40 {
		t.Errorf("the substitution reports %+v", was)
	}
	x, y := p.Of(a), p.Of(b)
	if x.ATFM != 50 || x.DepDelay != 50 || x.ArrDelay != 50 || x.CTA != 15*60+20 || y.ATFM != 20 || y.DepDelay != 20 || y.CTA != 15*60 {
		t.Errorf("after the substitution A has %+v and B %+v, want waits of 50 and 20", x, y)
	}
	if r := program(t, p, KindGDP); r.DelayMin != 390 || r.Flights != 9 {
		t.Errorf("the program holds %d flights for %d minutes after the substitution, want 9 and 390 as before", r.Flights, r.DelayMin)
	}
	if s := p.Slots(a); len(s) != 1 || s[0].At != 15*60+20 || s[0].Owner != "UA" || s[0].Wait != 50 {
		t.Errorf("A holds %+v", s)
	}
	// D is due at 1530 and cannot use the slot at 1500, which ends at
	// 1520.
	var cannot *CannotUseError
	if _, err := p.Substitute(m, b, d, -1); !errors.As(err, &cannot) || cannot.Slot != 15*60 || cannot.Earliest != 15*60+30 || cannot.Flight != "UA604" {
		t.Errorf("D for the slot at 1500: %v", err)
	}
	// D can use the slot at 1520: it is at the airport at 1530, in the 20
	// minutes of that slot, and waits no minute. A then has the slot at
	// 1630.
	if _, err := p.Substitute(m, a, d, -1); err != nil {
		t.Fatal(err)
	}
	if x, y := p.Of(a), p.Of(d); x.ATFM != 120 || y.ATFM != 0 || y.Program != "" || y.CTOT != 0 {
		t.Errorf("A has %+v and D %+v, want waits of 120 and 0", x, y)
	}
	// The flights of 2 carriers do not exchange slots, and neither do
	// flights that no program holds together.
	if _, err := p.Substitute(m, b, aa[0], -1); !errors.Is(err, ErrNotOwn) {
		t.Errorf("UA and AA: %v", err)
	}
	other := world.Flight{Carrier: "UA", Number: "0999", From: "IND", To: "ORD"}
	if _, err := p.Substitute(m, b, other, -1); !errors.Is(err, ErrNoProgram) {
		t.Errorf("a flight that no program holds: %v", err)
	}
	if _, err := (*Plan)(nil).Substitute(m, b, c, -1); !errors.Is(err, ErrNoProgram) {
		t.Errorf("no plan: %v", err)
	}
}

// A flight needs 30 minutes of notice before a new time off its gate. B
// is due off its gate at 1325. At 1340 the slot at 1500 would have it
// leave at 1345, with 5 minutes of notice: the substitution is refused.
// At 1250 it has the notice. A flight that has left exchanges no slot.
func TestASubstitutionNeedsNotice(t *testing.T) {
	m, a, b, _, _, aa := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	var cannot *CannotUseError
	if _, err := p.Substitute(m, a, b, 13*60+40); !errors.As(err, &cannot) || cannot.Earliest != 15*60+25 {
		t.Errorf("at 1340: %v", err)
	}
	if x := p.Of(b); x.ATFM != 40 {
		t.Errorf("the refused substitution changed B: %+v", x)
	}
	if _, err := p.Substitute(m, a, b, 12*60+50); err != nil {
		t.Errorf("at 1250: %v", err)
	}
	// At 1400 the first flight of AA has left.
	m, _, _, _, _, aa = subWorld()
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	if _, err := p.Substitute(m, aa[1], aa[0], 14*60); err == nil {
		t.Error("a flight that has left exchanged its slot")
	}
}

// A carrier that cancels a flight names the flight that takes its slot.
// UA cancels A, which has the slot at 1500. With no name, compression
// gives the slot to B, the next flight of UA, and B's slot to C. With C
// named, C takes the slot at 1500 and waits 10 minutes. B keeps its slot,
// and the slot that C leaves goes to the next flight that can use it.
func TestACarrierNamesTheFlightThatTakesASlot(t *testing.T) {
	cancel := func(p *Plan, m *world.Manifest, f world.Flight) []Change {
		p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		return p.Release(m, f, 11*60)
	}
	m, a, b, c, d, aa := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	cancel(p, m, a)
	if x, y := p.Of(b), p.Of(c); x.ATFM != 20 || y.ATFM != 30 {
		t.Errorf("with no flight named B waits %d and C %d, want 20 and 30", x.ATFM, y.ATFM)
	}

	m, a, b, c, d, aa = subWorld()
	p = BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	// A flight with an earlier slot is no heir, and neither is a flight
	// that cannot use the slot.
	if err := p.Heir(b, a, -1); err == nil {
		t.Error("A was named for the slot of B, which is later than its own")
	}
	var cannot *CannotUseError
	if err := p.Heir(a, d, -1); !errors.As(err, &cannot) {
		t.Errorf("D for the slot at 1500: %v", err)
	}
	if err := p.Heir(a, aa[3], -1); !errors.Is(err, ErrNotOwn) {
		t.Errorf("a flight of AA for a slot of UA: %v", err)
	}
	if err := p.Heir(a, c, -1); err != nil {
		t.Fatal(err)
	}
	moved := cancel(p, m, a)
	x, y := p.Of(b), p.Of(c)
	if x.ATFM != 40 || y.ATFM != 10 || y.CTA != 15*60 {
		t.Errorf("with C named B waits %d and C %d, want 40 and 10: %+v", x.ATFM, y.ATFM, y)
	}
	// The slot at 1540 that C left is UA's. D is the next flight of UA and
	// is due at 1530: it can use it, and waits 10 minutes where it waited
	// 60. The slot at 1630 that D left goes to no flight: none is behind
	// it.
	if z := p.Of(d); z.ATFM != 10 {
		t.Errorf("D waits %d after it took the slot that C left, want 10", z.ATFM)
	}
	if len(moved) != 2 {
		t.Errorf("%d flights took an earlier slot, want C and D: %+v", len(moved), moved)
	}
	for _, f := range aa {
		if got := p.Of(f).ATFM; got != map[string]int{"0500": 0, "0501": 10, "0502": 20, "0510": 60, "0511": 60, "0512": 60}[f.Number] {
			t.Errorf("AA%s waits %d after the cancellation of a flight of UA", f.Number, got)
		}
	}
}

// The desk's rule finds for a flight the exchange that saves the most
// seat-minutes. UA has the slots at 1500, 1520, 1540 and 1630.
//
//	         A     B     C     D
//	seats    60   180   120   250
//	wait     30    40    50    60   30,000 seat-minutes
func TestTheDeskGivesItsEarlierSlotsToItsLargerFlights(t *testing.T) {
	m, a, b, c, d, aa := subWorld()
	p := BuildWith(m, slotDay, calm, Options{Weather: ordWeather(), NoAirports: true})
	weighted := func() int {
		return p.Of(a).ATFM*a.Seats + p.Of(b).ATFM*b.Seats + p.Of(c).ATFM*c.Seats + p.Of(d).ATFM*d.Seats
	}
	if weighted() != 30000 {
		t.Fatalf("before the desk the 4 flights wait %d seat-minutes, want 30,000", weighted())
	}
	// The best exchange for D alone is with C: D waits 10 minutes in the
	// slot at 1540 and C 100 in the slot at 1630. 250 seats save 50
	// minutes and 120 seats lose 50: 6,500 seat-minutes. The exchange with
	// B saves 2,400, and D cannot use the slot of A.
	best, ok := p.BestSub(m, d, seats, -1)
	want := Sub{Program: "KORDA26A", Up: d, Down: c, UpWas: 60, UpNow: 10, DownWas: 50, DownNow: 100, Gain: 6500}
	if !ok || !reflect.DeepEqual(best, want) {
		t.Errorf("the best substitution for D is %+v, want %+v", best, want)
	}
	// For A the exchanges with B and with C each save 2,400, and the
	// first of the 2 is taken. No exchange saves a flight of AA anything
	// by seats: each has 100.
	if best, ok := p.BestSub(m, a, seats, -1); !ok || Key(best.Up) != Key(b) || best.Gain != 2400 || best.DownNow != 50 {
		t.Errorf("the best substitution for A is %+v", best)
	}
	if best, ok := p.BestSub(m, aa[1], seats, -1); ok {
		t.Errorf("a substitution for a flight of AA: %+v", best)
	}
	// The desk makes the exchange for D. The 4 flights then wait 23,500
	// seat-minutes, and the flights of AA keep their slots.
	if _, err := p.Substitute(m, best.Up, best.Down, -1); err != nil {
		t.Fatal(err)
	}
	for f, want := range map[world.Flight]int{a: 30, b: 40, c: 100, d: 10} {
		if got := p.Of(f).ATFM; got != want {
			t.Errorf("after the exchange UA%s waits %d, want %d", f.Number, got, want)
		}
	}
	if weighted() != 23500 {
		t.Errorf("after the exchange the 4 flights wait %d seat-minutes, want 23,500", weighted())
	}
	for _, f := range aa {
		if got := p.Of(f).ATFM; got != map[string]int{"0500": 0, "0501": 10, "0502": 20, "0510": 60, "0511": 60, "0512": 60}[f.Number] {
			t.Errorf("AA%s waits %d after the exchange of UA", f.Number, got)
		}
	}
}

// crewSubWorld is O'Hare with a third of its 6 arrivals an hour from 1600
// to 2000: 2 slots an hour. 8 flights are due from 1600, 1 each 10
// minutes, and flight i has the slot at 1600 plus 30 i minutes.
//
//	due    1600 1610 1620 1630 1640 1650 1700 1710
//	       AA   AA   AA   AA   AA   A    AA   B
//	slot   1600 1630 1700 1730 1800 1830 1900 1930
//	wait      0   20   40   60   80  100  120  140
//
// A has 60 seats and B 180. A is the second leg of an aircraft of UA. Its
// crew flew the first leg from O'Hare at the minute first, and reports 60
// minutes before it.
func crewSubWorld(first int) (m *world.Manifest, a, b world.Flight) {
	m = flowWorld()
	morning(m)
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0600", From: "ORD", To: "IND", DepMin: first, ArrMin: first + 75, BlockMin: 75, Seats: 60, Tail: "N1"})
	for i := 0; i < 5; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 16*60+i*10, 75, 100)
	}
	a = world.Flight{Carrier: "UA", Number: "0601", From: "IND", To: "ORD", DepMin: 15*60 + 35, ArrMin: 16*60 + 50, BlockMin: 75, Seats: 60, Tail: "N1"}
	m.Flights = append(m.Flights, a)
	land(m, "AA", 506, "IND", "ORD", 17*60, 75, 100)
	b = land(m, "UA", 602, "IND", "ORD", 17*60+10, 75, 180)
	return m, a, b
}

func lateWeather() []Cell {
	return []Cell{{Name: "ORDA", Lat: 41.98, Lon: -87.90, RadiusKM: 50, Start: 16 * 60, End: 20 * 60, Factor: 0.34, Airports: []string{"ORD"}}}
}

// An exchange that cancels a flight is not made. The crew of A reports at
// 0510, and a duty of 2 legs that begins then has 12 hours, and 14 with
// the extension: it must end by 1910. The duty ends 15 minutes after A is
// at the gate. In the slot at 1830 A waits 100 minutes: its duty ends at
// 1845, 13 hours 35 minutes long. In the slot of B at 1930 A waits 160
// minutes: its duty ends at 1945, 14 hours 35 minutes long, and no
// reserve is at Indianapolis. The exchange saves 7,200 seat-minutes (180
// seats wait 60 minutes less and 60 seats 60 more), and the plan takes it
// back.
//
// A crew that reports at 0610 has 13 hours, and 15 with the extension:
// to 2110. The same exchange is then made.
func TestAnExchangeThatCancelsAFlightIsNotMade(t *testing.T) {
	m, a, b := crewSubWorld(6*60 + 10)
	p := BuildWith(m, slotDay, calm, Options{Weather: lateWeather(), NoAirports: true})
	wasA, wasB := p.Of(a), p.Of(b)
	if wasA.ATFM != 100 || wasB.ATFM != 140 || wasA.Cancelled || !wasA.Extended {
		t.Fatalf("before the exchange A waits %d and B %d, and A is %+v", wasA.ATFM, wasB.ATFM, wasA)
	}
	gdp := program(t, p, KindGDP)
	if best, ok := p.BestSub(m, b, seats, -1); !ok || Key(best.Down) != Key(a) || best.Gain != 7200 || best.DownNow != 160 || best.UpNow != 80 {
		t.Errorf("the rule finds for B %+v, want the exchange with A that saves 7,200", best)
	}
	_, err := p.Substitute(m, a, b, -1)
	var cancels *RefusedError
	if !errors.As(err, &cancels) || cancels.Flight != "UA601" || cancels.Count != 1 || cancels.Reserve || cancels.Reason != "crew duty limit: duty 14h35m0s over the 12h0m0s limit even extended" {
		t.Fatalf("the exchange says %v (%+v), want that it cancels UA601 for the limit of its crew", err, cancels)
	}
	if nowA, nowB := p.Of(a), p.Of(b); !reflect.DeepEqual(nowA, wasA) || !reflect.DeepEqual(nowB, wasB) {
		t.Errorf("after the exchange that was taken back:\nA %+v\nwas %+v\nB %+v\nwas %+v", nowA, wasA, nowB, wasB)
	}
	if again := program(t, p, KindGDP); again.Flights != gdp.Flights || again.DelayMin != gdp.DelayMin || again.DelayMin != 560 {
		t.Errorf("the program has %d flights and %d minutes after, and had %d and %d: want 560 minutes", again.Flights, again.DelayMin, gdp.Flights, gdp.DelayMin)
	}
	// The slots are as they were: A can exchange again with nobody, and a
	// second try has the same answer.
	if _, err := p.Substitute(m, b, a, -1); !errors.As(err, &cancels) {
		t.Errorf("a second try says %v", err)
	}

	m, a, b = crewSubWorld(7*60 + 10)
	p = BuildWith(m, slotDay, calm, Options{Weather: lateWeather(), NoAirports: true})
	if x := p.Of(a); x.ATFM != 100 || x.Extended {
		t.Fatalf("with the later report A waits %d before the exchange: %+v", x.ATFM, x)
	}
	if _, err := p.Substitute(m, a, b, -1); err != nil {
		t.Fatalf("with the later report the exchange says %v", err)
	}
	if x, y := p.Of(a), p.Of(b); x.ATFM != 160 || y.ATFM != 80 || x.Cancelled || !x.Extended || x.CTA != 19*60+30 || y.CTA != 18*60+30 {
		t.Errorf("after the exchange A waits %d and B %d: %+v", x.ATFM, y.ATFM, x)
	}
}

// An exchange for which a reserve crew flies a flight is not made. The
// aircraft of A flies on from O'Hare to Denver at 1700, 150 minutes, with
// the crew of A: a duty of 3 legs that reports at 0700 has 13 hours, and
// 15 with the extension, to 2200. With A in the slot at 1830 the flight to
// Denver leaves at 1840, and its duty ends at 2125. With A in the slot at
// 1930 it leaves at 1940, and the duty would end at 2225: a reserve crew
// at O'Hare, the hub of UA, takes the flight.
func TestAnExchangeThatCallsAReserveCrewIsNotMade(t *testing.T) {
	m, a, b := crewSubWorld(8 * 60)
	on := world.Flight{Carrier: "UA", Number: "0605", From: "ORD", To: "DEN", DepMin: 17 * 60, ArrMin: 19*60 + 30, BlockMin: 150, Seats: 60, Tail: "N1"}
	m.Flights = append(m.Flights, on)
	p := BuildWith(m, slotDay, calm, Options{Weather: lateWeather(), NoAirports: true})
	wasA, wasOn := p.Of(a), p.Of(on)
	if wasA.ATFM != 100 || wasA.Extended || wasOn.DepDelay != 100 || !wasOn.Extended || wasOn.Reserve || wasOn.Cancelled {
		t.Fatalf("before the exchange A is %+v and the flight to Denver %+v", wasA, wasOn)
	}
	_, err := p.Substitute(m, a, b, -1)
	var no *RefusedError
	if !errors.As(err, &no) || no.Flight != "UA605" || !no.Reserve || no.Count != 1 || err.Error() != "the exchange is not made: with it UA605 needs a reserve crew" {
		t.Fatalf("the exchange says %v, want that UA605 needs a reserve crew", err)
	}
	if nowA, nowOn := p.Of(a), p.Of(on); !reflect.DeepEqual(nowA, wasA) || !reflect.DeepEqual(nowOn, wasOn) {
		t.Errorf("after the exchange that was taken back:\nA %+v\nwas %+v\nto Denver %+v\nwas %+v", nowA, wasA, nowOn, wasOn)
	}
	// A seat calls a reserve crew for the flight to Denver by hand. The
	// flight has a reserve crew before the exchange and after it, so the
	// exchange harms no flight, and is made.
	p.Update(on, func(pf *Flight) { pf.ByHand = true })
	p.Replan(m, "UA", "N1", -1)
	if x := p.Of(on); !x.Reserve || x.Cancelled {
		t.Fatalf("with a reserve crew called by hand the flight to Denver is %+v", x)
	}
	if _, err := p.Substitute(m, a, b, -1); err != nil {
		t.Fatalf("with a reserve crew called before, the exchange says %v", err)
	}
	if x, y, z := p.Of(a), p.Of(b), p.Of(on); x.ATFM != 160 || y.ATFM != 80 || !z.Reserve || z.Cancelled {
		t.Errorf("after the exchange A waits %d and B %d, and the flight to Denver is %+v", x.ATFM, y.ATFM, z)
	}
}

// The path from NTH to STH is 4 degrees of latitude, and the airspace is a
// circle of 1 degree about its middle. The path enters the airspace after
// a quarter of its length. The path around is the tangent from each end,
// 1.732 degrees each, and an arc of 60 degrees, 1.047 degrees long: 4.511
// degrees, 12.78 per cent more than 4. A flight of 60 minutes flies 8
// minutes more.
func TestThePathAroundAnAirspace(t *testing.T) {
	g := newGeography(flowWorld().Airports).airports
	ar := Area{Lat: 35, Lon: -90, RadiusKM: kmPerDegree}
	if at, ok := ar.Cross(g["NTH"], g["STH"]); !ok || math.Abs(at-0.25) > 1e-9 {
		t.Errorf("the path enters the airspace at %v, want a quarter", at)
	}
	more, ok := ar.Around(g["NTH"], g["STH"])
	if want := (2*math.Sqrt(3)+math.Pi/3)/4 - 1; !ok || math.Abs(more-want) > 1e-9 || math.Abs(more-0.12783) > 1e-5 {
		t.Errorf("the path around is %v more, want %v", more, want)
	}
	if got := aroundMin(world.Flight{DepMin: 600, ArrMin: 660}, more); got != 8 {
		t.Errorf("a flight of 60 minutes flies %d minutes more, want 8", got)
	}
	if got := aroundMin(world.Flight{DepMin: 600, ArrMin: 700}, 0.08); got != 8 {
		t.Errorf("8 per cent of 100 minutes is %d minutes, want 8", got)
	}
	// MID is in the airspace: a path from it enters at once, and no path
	// goes around.
	if at, ok := ar.Cross(g["MID"], g["STH"]); !ok || at != 0 {
		t.Errorf("a path that begins in the airspace enters it at %v, %v", at, ok)
	}
	if _, ok := ar.Around(g["MID"], g["STH"]); ok {
		t.Error("a path goes around the airspace from an airport in it")
	}
	if _, ok := ar.Around(g["NTH"], g["MID"]); ok {
		t.Error("a path goes around the airspace to an airport in it")
	}
	// The path from Indianapolis to O'Hare does not come near it.
	if _, ok := ar.Cross(g["IND"], g["ORD"]); ok {
		t.Error("the path from Indianapolis to O'Hare enters the airspace")
	}
	if more, ok := ar.Around(g["IND"], g["ORD"]); !ok || more != 0 {
		t.Errorf("a path that does not enter the airspace is %v longer around it", more)
	}
	// A path that ends before the airspace does not enter it, and neither
	// does one that begins after it.
	far := world.Airport{Country: "United States", Lat: 39, Lon: -90}
	if _, ok := ar.Cross(far, g["NTH"]); ok {
		t.Error("the path from 39 north to NTH enters the airspace")
	}
	if _, ok := ar.Cross(g["NTH"], far); ok {
		t.Error("the path from NTH to 39 north enters the airspace")
	}
}

// airWorld is the flights from NTH to STH, each 60 minutes long, which
// enter the airspace 15 minutes after they leave the gate: 12 an hour in
// the morning, which is the normal rate, 12 entries from 1400 to 1455, and
// 7 from 1500 to 1600, 1 each 10 minutes. The carriers take turns.
func airWorld() (m *world.Manifest, in, after []world.Flight) {
	m = flowWorld()
	for i := 0; i < 24; i++ {
		land(m, "AA", 100+i, "NTH", "STH", 8*60+45+i*5, 60, 100)
	}
	for i := 0; i < 12; i++ {
		in = append(in, land(m, []string{"UA", "AA"}[i%2], 500+i, "NTH", "STH", 14*60+45+i*5, 60, 100))
	}
	for i := 0; i < 7; i++ {
		after = append(after, land(m, []string{"UA", "AA"}[i%2], 600+i, "NTH", "STH", 15*60+45+i*10, 60, 100))
	}
	return m, in, after
}

var airArea = Area{Lat: 35, Lon: -90, RadiusKM: kmPerDegree}

// An airspace flow program gives each flight a slot at its entry of the
// airspace. The weather leaves half of 12 an hour from 1400 to 1500: a
// slot each 10 minutes, and each 5 minutes after 1500.
//
//	entry 1400 1405 1410 1415 1420 1425 1430 1435 1440 1445 1450 1455
//	slot  1400 1410 1420 1430 1440 1450 1500 1505 1510 1515 1520 1525
//	wait     0    5   10   15   20   25   30   30   30   30   30   30
//	entry 1500 1510 1520 1530 1540 1550 1600
//	slot  1530 1535 1540 1545 1550 1555 1600
//	wait    30   25   20   15   10    5    0
//
// 17 flights wait 360 minutes.
func TestAnAirspaceFlowProgramGivesSlotsAtTheEntry(t *testing.T) {
	m, in, after := airWorld()
	// A flight to Frankfurt on the same path is not the command centre's,
	// and neither is a flight from Indianapolis to O'Hare, which does not
	// enter the airspace.
	abroad := land(m, "UA", 900, "NTH", "FRA", 20*60, 600, 300)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5, Wx: KindThunderstorm}}})
	r := program(t, p, KindAFP)
	if r.Name != "FCAJX7" || r.Rate != 6 || r.NormalRate != 12 || r.Start != 14*60 || r.End != 15*60+55 || r.Flights != 17 || r.DelayMin != 360 || r.MaxDelay != 30 {
		t.Errorf("the program is %+v, want 6 an hour of 12, 17 flights for 360 minutes", r)
	}
	if !reflect.DeepEqual(r.Rates, []int{6, 12}) || r.Area == nil || *r.Area != airArea || r.CauseText != "WE 81" || r.Wx != KindThunderstorm || r.Airport != "" {
		t.Errorf("the program has the rates %v, the airspace %+v and the cause %q", r.Rates, r.Area, r.CauseText)
	}
	for i, want := range []int{0, 5, 10, 15, 20, 25, 30, 30, 30, 30, 30, 30} {
		if a := p.Of(in[i]); a.ATFM != want || a.DepDelay != want || a.ArrDelay != want {
			t.Errorf("entry %d waits %d, want %d: %+v", i, a.ATFM, want, a)
		}
	}
	for i, want := range []int{30, 25, 20, 15, 10, 5, 0} {
		if a := p.Of(after[i]); a.ATFM != want {
			t.Errorf("entry %d after the weather waits %d, want %d", i, a.ATFM, want)
		}
	}
	// The flight that enters at 1430 leaves its gate at 1415. Its slot is
	// at 1500, and it leaves 30 minutes later.
	out, _ := p.TaxiTimes("NTH")
	if a := p.Of(in[6]); a.Program != KindAFP || a.CTA != 15*60 || a.CTOT != 14*60+15+30+out || a.Regulation != "FCAJX7" || a.Cause.String() != "WE 81" {
		t.Errorf("the flight that enters at 1430 has %+v", a)
	}
	if a := p.Of(abroad); a.ATFM != 0 || a.Program != "" {
		t.Errorf("the flight to Frankfurt is held: %+v", a)
	}
	// The choice of that flight: 30 minutes on the ground, or 8 minutes
	// more in the air around the airspace.
	offer, ok := p.Offer(m, in[6], -1)
	if want := (RouteOffer{Program: "FCAJX7", Kind: KindAFP, Around: 8, Ground: 30, CanAround: true, Now: RouteGround}); !ok || offer != want {
		t.Errorf("the choice is %+v, want %+v", offer, want)
	}
	if _, ok := p.Offer(m, abroad, -1); ok {
		t.Error("the flight to Frankfurt has a choice")
	}

	// UA routes the flight out. It gives its slot at 1500 back, flies 8
	// minutes more and lands 8 minutes late. The slot is UA's: its next
	// flight, which enters at 1440, takes it and waits 20 minutes, and
	// each flight of UA behind moves up in turn. The last slot that UA
	// leaves, at 1550, goes to the flight of AA behind it.
	//
	//	UA entry  1440 1450 1500 1520 1540    AA entry 1550
	//	slot was  1510 1520 1530 1540 1550             1555
	//	slot now  1500 1510 1520 1530 1540             1550
	//	wait now    20   20   20   10    0                0
	changed, err := p.Answer(m, in[6], RouteAround, -1)
	if err != nil {
		t.Fatal(err)
	}
	if a := p.Of(in[6]); a.ATFM != 0 || a.Route != 8 || a.RouteName != "FCAJX7" || a.DepDelay != 0 || a.ArrDelay != 8 || a.Program != "" || a.RouteChoice != RouteAround {
		t.Errorf("the flight that was routed out has %+v, want no wait and 8 minutes more", a)
	}
	for f, want := range map[world.Flight]int{in[8]: 20, in[10]: 20, after[0]: 20, after[2]: 10, after[4]: 0, after[5]: 0, in[7]: 30, in[9]: 30, after[1]: 25} {
		if got := p.Of(f).ATFM; got != want {
			t.Errorf("after the flight was routed out %s%s waits %d, want %d", f.Carrier, f.Number, got, want)
		}
	}
	if len(changed) != 7 {
		t.Errorf("%d flights changed, want the flight and the 6 that moved up", len(changed))
	}
	if r := program(t, p, KindAFP); r.Flights != 15 || r.DelayMin != 360-30-10*4-10-5+8 {
		t.Errorf("the program has %d flights and %d minutes, want 15 and 273 with the 8 of the route", r.Flights, r.DelayMin)
	}
	if offer, _ := p.Offer(m, in[6], -1); offer.Now != RouteAround || offer.Around != 8 {
		t.Errorf("the choice of the flight that was routed out is %+v", offer)
	}
	// The same answer again changes nothing.
	if changed, err := p.Answer(m, in[6], RouteAround, -1); err != nil || len(changed) != 0 {
		t.Errorf("the same answer again: %v %v", changed, err)
	}
	// The flight goes back on the ground: it takes the first free slot at
	// or after its entry at 1430. The slots to 1550 are taken, and the
	// slot at 1555 is free: it waits 85 minutes.
	if _, err := p.Answer(m, in[6], RouteGround, -1); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(in[6]); a.Route != 0 || a.RouteName != "" || a.ATFM != 85 || a.ArrDelay != 85 || a.Program != KindAFP {
		t.Errorf("the flight that went back to the program has %+v, want a wait of 85", a)
	}
	if _, err := p.Answer(m, in[6], "over", -1); err == nil {
		t.Error("an answer that is no answer was taken")
	}
	if _, err := p.Answer(m, abroad, RouteAround, -1); err == nil {
		t.Error("a flight that no program takes was routed")
	}
}

// A ground delay program is before an airspace flow program: a flight
// that the first holds keeps its slot there, and the second gives it a
// slot at the time at which it then enters the airspace, with no wait of
// its own.
func TestAFlightOfAGroundDelayProgramIsNotHeldByAnAirspaceFlowProgram(t *testing.T) {
	m, in, _ := airWorld()
	// A stop at STH from 1350 to 1400 holds the 2 flights that are due off
	// the gate at 1350 and 1355. They leave at 1400 and 1405: each waits
	// 10 minutes.
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		GroundStops: []GroundStop{{Airport: "STH", Start: 13*60 + 50, End: 14 * 60}},
		Flows:       []Flow{{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5}}})
	if a := p.Of(in[1]); a.Program != KindGS || a.ATFM != 10 {
		t.Fatalf("the second flight has %+v, want 10 minutes in the ground stop", a)
	}
	rows := map[string]ProgramFlight{}
	for _, pr := range p.Programs("", -1) {
		if pr.Kind == KindAFP {
			for _, row := range pr.Mine {
				rows[row.Flight.Number] = row
			}
		}
	}
	// It enters the airspace at 1405 by its schedule, and at 1415 with
	// its wait: it has the slot of the 10 minutes from 1410, and the
	// program does not hold it. The third flight enters at 1420 and has
	// the next slot. The fourth flight, which no stop holds, enters at
	// 1415 by its schedule and has the slot at 1430.
	if row := rows["0501"]; !row.Exempt || row.Wait != 0 || row.Slot != 14*60+10 {
		t.Errorf("in the airspace flow program the second flight has %+v, want the slot at 1410 and no wait", row)
	}
	if row := rows["0502"]; !row.Exempt || row.Wait != 0 || row.Slot != 14*60+20 {
		t.Errorf("in the airspace flow program the third flight has %+v, want the slot at 1420 and no wait", row)
	}
	if a := p.Of(in[3]); a.Program != KindAFP || a.ATFM != 15 || a.CTA != 14*60+30 {
		t.Errorf("the fourth flight has %+v, want 15 minutes in the airspace flow program", a)
	}
}

// A required reroute takes each flight that is to leave in its time and
// whose path enters the airspace: each flies 8 minutes more. A flight
// that begins in the airspace is not taken, and neither is one that
// leaves after the time. An operator can refuse the route and wait on the
// ground until the reroute ends.
func TestARequiredRerouteAddsFlyingTime(t *testing.T) {
	m := flowWorld()
	var fs []world.Flight
	for i := 0; i < 4; i++ {
		// Off the gate at 1400, 1420, 1440 and 1500.
		fs = append(fs, land(m, "UA", 500+i, "NTH", "STH", 15*60+i*20, 60, 100))
	}
	inside := land(m, "UA", 600, "MID", "STH", 15*60, 40, 100)
	abroad := land(m, "UA", 601, "NTH", "FRA", 23*60, 540, 300)
	p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
		Flows: []Flow{{Kind: KindReroute, Area: airArea, Start: 14 * 60, End: 15 * 60, Wx: KindThunderstorm}}})
	r := program(t, p, KindReroute)
	if r.Name != "RTE261" || r.Flights != 3 || r.DelayMin != 24 || r.Start != 14*60 || r.End != 15*60 || r.Area == nil || r.CauseText != "WE 81" {
		t.Errorf("the reroute is %+v, want 3 flights with 24 minutes", r)
	}
	for i, f := range fs {
		a := p.Of(f)
		switch {
		case i < 3 && (a.Route != 8 || a.RouteName != "RTE261" || a.ArrDelay != 8 || a.DepDelay != 0 || a.ATFM != 0 || a.Program != ""):
			t.Errorf("the flight that leaves at %s has %+v, want 8 minutes more in the air", clock(f.DepMin), a)
		case i == 3 && (a.Route != 0 || a.ArrDelay != 0):
			t.Errorf("the flight that leaves when the reroute ends has %+v", a)
		}
	}
	if a, b := p.Of(inside), p.Of(abroad); a.Route != 0 || b.Route != 0 {
		t.Errorf("the flight from the airspace has %d minutes and the flight to Frankfurt %d", a.Route, b.Route)
	}
	// The choice of the flight that leaves at 1420: 8 minutes more in the
	// air, or 40 minutes on the ground to 1500.
	offer, ok := p.Offer(m, fs[1], -1)
	if want := (RouteOffer{Program: "RTE261", Kind: KindReroute, Around: 8, Ground: 40, CanAround: true, Now: RouteAround}); !ok || offer != want {
		t.Errorf("the choice is %+v, want %+v", offer, want)
	}
	changed, err := p.Answer(m, fs[1], RouteGround, -1)
	if err != nil || len(changed) != 1 {
		t.Fatalf("the answer: %v %v", changed, err)
	}
	if a := p.Of(fs[1]); a.Route != 0 || a.RouteName != "" || a.ATFM != 40 || a.DepDelay != 40 || a.ArrDelay != 40 || a.Program != KindReroute || a.Regulation != "RTE261" || a.RouteChoice != RouteGround || a.CTA != 0 {
		t.Errorf("the flight that waits on the ground has %+v, want 40 minutes", a)
	}
	if r := program(t, p, KindReroute); r.Flights != 3 || r.DelayMin != 8+40+8 {
		t.Errorf("the reroute has %d flights and %d minutes, want 3 and 56", r.Flights, r.DelayMin)
	}
	if offer, _ := p.Offer(m, fs[1], -1); offer.Now != RouteGround || offer.Ground != 40 {
		t.Errorf("the choice of the flight on the ground is %+v", offer)
	}
	// It takes the route after all.
	if _, err := p.Answer(m, fs[1], RouteAround, -1); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(fs[1]); a.Route != 8 || a.ATFM != 0 || a.DepDelay != 0 || a.ArrDelay != 8 || a.Program != "" || a.Regulation != "" {
		t.Errorf("the flight that takes the route after all has %+v", a)
	}
	// A reroute for the departures of 1 airport or of 1 centre takes no
	// other. Of the airports of the table that the schedule has, NTH is
	// nearest to Indianapolis.
	for from, want := range map[string]int{"NTH": 3, "ZID": 3, "IND": 0, "ZNY": 0} {
		p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
			Flows: []Flow{{Kind: KindReroute, Name: "NO_J6", Area: airArea, Start: 14 * 60, End: 15 * 60, From: []string{from}}}})
		_, regs, _ := p.Picture()
		if got := len(regs); (want == 0) != (got == 0) || (got == 1 && (regs[0].Flights != want || regs[0].Name != "NO_J6")) {
			t.Errorf("a reroute for the departures of %s has %+v, want %d flights", from, regs, want)
		}
	}
}

// Miles-in-trail. 7 miles are 1 minute of flight, so 20 miles are a slot
// each 2.86 minutes from 1400, and 40 miles a slot each 5.71 minutes.
//
//	due        1400 1400 1401 1410
//	20 miles   1400 1402.9 1405.7 1410     waits 0, 3, 5 and 0
//	40 miles   1400 1405.7 1411.4 1417.1   waits 0, 6, 10 and 7
//
// A flight from Denver is not of the flow from Indianapolis.
func TestMilesInTrailHoldsDepartures(t *testing.T) {
	build := func(miles int, from []string) (*Plan, []world.Flight, world.Flight) {
		m := flowWorld()
		fs := []world.Flight{
			land(m, "UA", 501, "IND", "ORD", 14*60, 75, 100),
			land(m, "UA", 502, "IND", "ORD", 14*60, 75, 100),
			land(m, "UA", 503, "IND", "ORD", 14*60+1, 75, 100),
			land(m, "UA", 504, "IND", "ORD", 14*60+10, 75, 100),
		}
		den := land(m, "UA", 600, "DEN", "ORD", 14*60, 150, 100)
		p := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true,
			Flows: []Flow{{Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: miles, From: from}}})
		return p, fs, den
	}
	p, fs, den := build(20, []string{"IND"})
	for i, want := range []int{0, 3, 5, 0} {
		if a := p.Of(fs[i]); a.ATFM != want || a.DepDelay != want || a.ArrDelay != want {
			t.Errorf("with 20 miles flight %d waits %d, want %d: %+v", i, a.ATFM, want, a)
		}
	}
	r := program(t, p, KindMIT)
	if r.Name != "KORDMIT26" || r.Miles != 20 || r.Flights != 2 || r.DelayMin != 8 || r.Mode != ModeCASA || r.CauseText != "CE 81" || !reflect.DeepEqual(r.From, []string{"IND"}) {
		t.Errorf("the restriction is %+v", r)
	}
	out, _ := p.TaxiTimes("IND")
	if a := p.Of(fs[2]); a.Program != KindMIT || a.CTA != 14*60+6 || a.CTOT != fs[2].DepMin+5+out {
		t.Errorf("the third flight has %+v", a)
	}
	if a := p.Of(den); a.ATFM != 0 {
		t.Errorf("the flight from Denver waits %d in the flow from Indianapolis", a.ATFM)
	}
	p, fs, _ = build(40, []string{"ZID"})
	for i, want := range []int{0, 6, 10, 7} {
		if a := p.Of(fs[i]); a.ATFM != want {
			t.Errorf("with 40 miles flight %d waits %d, want %d", i, a.ATFM, want)
		}
	}
	// With no miles there is no restriction. With the flights of each
	// airport in the flow the flight from Denver, which is due at 1400,
	// has the third slot, and the 2 flights behind it have the next 2.
	//
	//	due   1400 1400 1400   1401   1410
	//	slot  1400 1402.9 1405.7 1408.6 1411.4   waits 0, 3, 6, 8 and 1
	p, _, _ = build(0, nil)
	if _, regs, _ := p.Picture(); len(regs) != 0 {
		t.Errorf("a restriction of 0 miles: %+v", regs)
	}
	p, fs, den = build(20, nil)
	if r := program(t, p, KindMIT); r.Flights != 4 || r.DelayMin != 18 || r.MaxDelay != 8 {
		t.Errorf("with each airport in the flow %d flights wait %d minutes, want 4 and 18", r.Flights, r.DelayMin)
	}
	if a, b, c := p.Of(den), p.Of(fs[2]), p.Of(fs[3]); a.ATFM != 6 || b.ATFM != 8 || c.ATFM != 1 {
		t.Errorf("the flight from Denver waits %d and the 2 behind it %d and %d, want 6, 8 and 1", a.ATFM, b.ATFM, c.ATFM)
	}
}

// 1 flight is held by 1 system. Frankfurt has a regulation of the Network
// Manager, and the flight from O'Hare to Frankfurt is held by it. The
// command centre's reroute over the path of that flight does not take it.
// The flight from Frankfurt to O'Hare is not held by the program at
// O'Hare.
func TestOneFlightIsHeldByOneSystem(t *testing.T) {
	m := flowWorld()
	morning(m)
	var toFRA []world.Flight
	for i := 0; i < 12; i++ {
		toFRA = append(toFRA, land(m, "UA", 700+i, "ORD", "FRA", 20*60+i*5, 480, 250))
	}
	for i := 0; i < 8; i++ {
		land(m, "AA", 500+i, "IND", "ORD", 14*60+i*10, 75, 100)
	}
	fromFRA := land(m, "UA", 800, "FRA", "ORD", 14*60+30, 540, 250)
	cells := append(ordWeather(), Cell{Name: "FRAB", Lat: 50.03, Lon: 8.57, RadiusKM: 50, Start: 20 * 60, End: 21 * 60, Factor: 0.5, Airports: []string{"FRA"}})
	p := BuildWith(m, slotDay, calm, Options{Weather: cells, NoAirports: true,
		Flows: []Flow{{Kind: KindReroute, Area: Area{Lat: 43, Lon: -85, RadiusKM: 100}, Start: 0, End: 24 * 60}}})
	_, regs, _ := p.Picture()
	var kinds []string
	for _, r := range regs {
		kinds = append(kinds, r.Airport+":"+r.Kind+":"+r.Mode)
	}
	if !reflect.DeepEqual(kinds, []string{"ORD:gdp:gdp", "FRA::casa"}) {
		t.Errorf("the day has %v, want a program at O'Hare and a regulation at Frankfurt, and no reroute", kinds)
	}
	// Frankfurt takes 6 an hour of 12: the second flight waits 5 minutes.
	if a := p.Of(toFRA[1]); a.ATFM != 5 || a.Program != "" || a.CTA != 0 || a.Route != 0 || a.Regulation != "EDDFA26A" {
		t.Errorf("the flight to Frankfurt has %+v, want 5 minutes in the regulation", a)
	}
	if a := p.Of(fromFRA); a.ATFM != 0 || a.Program != "" {
		t.Errorf("the flight from Frankfurt has %+v", a)
	}
}

// The state of a day with programs goes back on a plan as it was: the
// slots, the rates, the heirs, the flights that are not held and the
// routes. A cancellation then moves the same flights on the 2 plans.
func TestAPlanWithProgramsIsRestored(t *testing.T) {
	m, a, b, c, d, _ := subWorld()
	for i := 0; i < 24; i++ {
		land(m, "AA", 200+i, "NTH", "STH", 8*60+45+i*5, 60, 100)
	}
	var air []world.Flight
	for i := 0; i < 12; i++ {
		air = append(air, land(m, "UA", 800+i, "NTH", "STH", 14*60+45+i*5, 60, 100))
	}
	far := land(m, "UA", 900, "FRA", "ORD", 14*60+35, 540, 300)
	opts := Options{Weather: ordWeather(), NoAirports: true, Flows: []Flow{
		{Kind: KindAFP, Name: "FCAJX7", Area: airArea, Start: 14 * 60, End: 15 * 60, Factor: 0.5},
		{Kind: KindMIT, Airport: "ORD", Start: 14 * 60, End: 15 * 60, Miles: 20, Scope: Scope{Centres: []string{"ZID"}}}}}
	p := BuildWith(m, slotDay, calm, opts)
	if _, err := p.Substitute(m, a, b, -1); err != nil {
		t.Fatal(err)
	}
	if err := p.Heir(b, c, -1); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Answer(m, air[6], RouteAround, -1); err != nil {
		t.Fatal(err)
	}
	st := p.Snapshot(m)
	q := BuildWith(m, slotDay, calm, Options{Calm: true, NoAirports: true})
	if err := q.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if again := q.Snapshot(m); !reflect.DeepEqual(st, again) {
		t.Errorf("the state of the restored plan is not the state:\n%+v\n%+v", st.Regulations, again.Regulations)
	}
	if !reflect.DeepEqual(p.Programs("", -1), q.Programs("", -1)) {
		t.Errorf("the programs of the restored plan:\n%+v\nwant\n%+v", q.Programs("", -1), p.Programs("", -1))
	}
	for _, f := range []world.Flight{a, b, c, d, far, air[6], air[8]} {
		if !reflect.DeepEqual(p.Of(f), q.Of(f)) {
			t.Errorf("%s on the restored plan: %+v, want %+v", Key(f), q.Of(f), p.Of(f))
		}
	}
	// The flight from Frankfurt is due at 1435 and has the slot at 1420
	// before the others, so each flight from Indianapolis after the first
	// is 1 slot later than in subWorld. After the substitution B has the
	// slot at 1520. B is cancelled on both plans: its heir C, which is due
	// at 1450, takes that slot on both and waits 30 minutes.
	if got := p.Of(far); got.ATFM != 0 || got.Program != "" {
		t.Errorf("the flight from Frankfurt has %+v", got)
	}
	for _, x := range []*Plan{p, q} {
		x.Update(b, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		x.Release(m, b, 11*60)
	}
	if got, want := q.Of(c), p.Of(c); !reflect.DeepEqual(got, want) || want.ATFM != 30 || want.CTA != 15*60+20 {
		t.Errorf("after the cancellation C has %+v on the restored plan and %+v on the first, want a wait of 30", got, want)
	}
	if !reflect.DeepEqual(p.Snapshot(m).Regulations, q.Snapshot(m).Regulations) {
		t.Error("the 2 plans have other slots after the cancellation")
	}
}

// A recorded day has no program until somebody adds weather. The record
// is then the least that a flight is late, as it is for a regulation: a
// flight that the record has later than its slot keeps the record.
func TestWeatherAddedToARecordedDayOfTheUnitedStates(t *testing.T) {
	m, fs := stopWorld()
	m.Replay = &world.Replay{Source: "a record"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
		if Key(m.Flights[i]) == Key(fs[6]) {
			// Recorded 85 minutes late into O'Hare, 60 of them the
			// airspace's.
			m.Flights[i].Actual = &world.Actual{DepDelay: 90, ArrDelay: 85, NAS: 60, Carrier: 25}
		}
	}
	p := BuildWith(m, recordDay, nil, Options{NoAirports: true})
	if _, regs, _ := p.Picture(); len(regs) != 0 {
		t.Fatalf("the recorded day has %+v with nothing added", regs)
	}
	recorded := p.Of(fs[6])
	// At 1255, with 65 minutes of warning: the 2 flights that left are in
	// the air, and the others have the slots of the program.
	//
	//	due   1420 1430 1440 1450 1500 1510 ... 1550
	//	slot  1440 1500 1520 1540 1600 1610 ... 1650
	//	wait    20   30   40   50   60   60 ...   60
	p.Inject(m, ordWeather(), nil, 12*60+55)
	r := program(t, p, KindGDP)
	if r.Flights != 10 || r.DelayMin != 20+30+40+50+60*6 || r.Name != "KORDA26A" {
		t.Errorf("the program is %+v, want 10 flights for 500 minutes", r)
	}
	for i, want := range []int{0, 0, 20, 30, 40, 50, -1, 60, 60, 60, 60, 60} {
		if a := p.Of(fs[i]); want >= 0 && (a.ATFM != want || a.DepDelay != want || a.ArrDelay != want) {
			t.Errorf("arrival %d has %+v, want a wait of %d", i, a, want)
		}
	}
	// The flight that the record has 85 minutes late has the slot at 1600,
	// 60 minutes late. The record is later, and stands.
	if a := p.Of(fs[6]); a.ArrDelay != 85 || a.DepDelay != 90 || a.ATFM != 60 || a.Regulation != recorded.Regulation || a.Program != "" || a.CTA != 0 {
		t.Errorf("the flight that the record has later than its slot has %+v, and the record was %+v", a, recorded)
	}
	if a := p.Of(fs[5]); a.Program != KindGDP || a.CTA != 15*60+40 {
		t.Errorf("the flight that is due at 1450 has %+v", a)
	}
}
