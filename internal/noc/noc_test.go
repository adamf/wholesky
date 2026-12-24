package noc

import (
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

var day = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

// hubWorld is B6 at JFK: sixteen tails out and back to BOS twice, then to
// ORD and back, with another carrier's arrivals into JFK competing for
// the slots.
func hubWorld() *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{
			{IATA: "JFK", ICAO: "KJFK", Country: "United States", Lat: 40.64, Lon: -73.78},
			{IATA: "BOS", ICAO: "KBOS", Country: "United States", Lat: 42.36, Lon: -71.01},
			{IATA: "ORD", ICAO: "KORD", Country: "United States", Lat: 41.98, Lon: -87.90},
		},
		Carriers: []world.Carrier{{Designator: "B6", Hub: "JFK", Country: "United States"}, {Designator: "AA", Hub: "ORD", Country: "United States"}},
	}
	n := 100
	add := func(c, tail, from, to string, dep, block, km int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: c, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: dep, ArrMin: dep + block,
			BlockMin: block, Seats: 150, Equipment: "320", Tail: tail, KM: km})
		n++
	}
	for t := 0; t < 16; t++ {
		tail := fmt.Sprintf("N%02dJB", t)
		dep := 6*60 + t*15
		for _, l := range []struct {
			from, to  string
			block, km int
		}{{"JFK", "BOS", 75, 300}, {"BOS", "JFK", 80, 300}, {"JFK", "ORD", 160, 1180}, {"ORD", "JFK", 140, 1180}, {"JFK", "BOS", 75, 300}, {"BOS", "JFK", 80, 300}} {
			add("B6", tail, l.from, l.to, dep, l.block, l.km)
			dep += l.block + 40
		}
	}
	for i := 0; i < 30; i++ {
		add("AA", fmt.Sprintf("N%02dAA", i), "ORD", "JFK", 10*60+i*15, 140, 1180)
	}
	return m
}

func model(m *world.Manifest) *Model {
	return &Model{World: m, Carrier: "B6", Day: day, Roster: workforce.New(m, day, nil)}
}

func storm() Scenario {
	return Scenario{Name: "storm at JFK", Events: []Event{{Kind: KindWeather, Airport: "JFK", Onset: Tri(13*60, 14*60, 15*60),
		Duration: Tri(120, 240, 360), Factor: Tri(0.3, 0.45, 0.6)}}}
}

func TestQuantiles(t *testing.T) {
	if v := (Dist{Kind: "uniform", A: 10, B: 20}).Quantile(0.25); math.Abs(v-12.5) > 1e-9 {
		t.Errorf("uniform %v", v)
	}
	tri := Tri(0, 2, 10)
	// The CDF at the mode is (mode-lo)/(hi-lo) = 0.2.
	if v := tri.Quantile(0.2); math.Abs(v-2) > 1e-9 {
		t.Errorf("triangular at the mode's quantile %v", v)
	}
	if v := Normal(100, 15).Quantile(0.5); math.Abs(v-100) > 1e-9 {
		t.Errorf("normal median %v", v)
	}
	// The normal's 97.5th percentile is 1.95996 deviations up.
	if v := Normal(0, 1).Quantile(0.975); math.Abs(v-1.959964) > 1e-5 {
		t.Errorf("normal 97.5%% %v", v)
	}
	if v := (Dist{Kind: "lognormal", A: 50, B: 0.4}).Quantile(0.5); math.Abs(v-50) > 1e-9 {
		t.Errorf("lognormal median %v", v)
	}
}

func TestSummarise(t *testing.T) {
	var xs []float64
	for i := 1; i <= 101; i++ {
		xs = append(xs, float64(i))
	}
	s := Summarise(xs)
	if s.Mean != 51 || s.P50 != 51 || s.P10 != 11 || s.P90 != 91 || s.Min != 1 || s.Max != 101 {
		t.Errorf("%+v", s)
	}
	// SD of 1..101 is sqrt(101*102/12) = 29.30.
	if math.Abs(s.SD-29.3002) > 1e-3 {
		t.Errorf("sd %v", s.SD)
	}
}

// A Latin hypercube puts exactly one draw in each of N strata of every
// dimension.
func TestLatinHypercubeStratifies(t *testing.T) {
	o := Options{Trials: 50, Seed: 7, Method: "lhs"}
	us := draws(o, 5)
	for d := 0; d < 5; d++ {
		seen := make([]bool, 50)
		for _, u := range us {
			k := int(u[d] * 50)
			if seen[k] {
				t.Fatalf("dimension %d stratum %d drawn twice", d, k)
			}
			seen[k] = true
		}
	}
	mc := draws(Options{Trials: 50, Seed: 7, Method: "mc"}, 5)
	twice := false
	for d := 0; d < 5 && !twice; d++ {
		seen := make([]bool, 50)
		for _, u := range mc {
			k := int(u[d] * 50)
			twice = twice || seen[k]
			seen[k] = true
		}
	}
	if !twice {
		t.Error("plain Monte Carlo stratified by chance in every dimension")
	}
}

// A storm over the hub costs money in every play; the spread is real, the
// projection reproduces itself from its seed, and the thinner schedule
// cancels flights before the day.
func TestProjectionOfAStorm(t *testing.T) {
	m := model(hubWorld())
	o := Options{Trials: 40, Seed: 1, Method: "lhs", Workers: 4}
	rs, err := m.Compare(storm(), []Policy{{Name: "absorb"}, {Name: "thin 30%", Thin: 0.3}, {Name: "standby crews", Standby: 2}}, o)
	if err != nil {
		t.Fatal(err)
	}
	absorb := rs[0]
	if absorb.Cost.Mean <= 0 || absorb.Cost.P95 < absorb.Cost.P50 || absorb.Cost.SD == 0 {
		t.Fatalf("absorb %+v", absorb.Cost)
	}
	if absorb.Metrics["delay_min"].Mean <= float64(absorb.Baseline.DelayMin) {
		t.Errorf("the storm delays nothing: %+v vs baseline %d", absorb.Metrics["delay_min"], absorb.Baseline.DelayMin)
	}
	thin := rs[1]
	if thin.Cancels == 0 || thin.Metrics["cancelled"].Mean < float64(thin.Cancels) {
		t.Errorf("thinning cancelled %d planned, %v played", thin.Cancels, thin.Metrics["cancelled"])
	}
	if thin.Metrics["delay_min"].Mean >= absorb.Metrics["delay_min"].Mean {
		t.Errorf("thinning the schedule did not cut the delays: %v vs %v", thin.Metrics["delay_min"].Mean, absorb.Metrics["delay_min"].Mean)
	}
	if thin.Delta.Mean != thin.Cost.Mean-absorb.Cost.Mean && math.Abs(thin.Delta.Mean-(thin.Cost.Mean-absorb.Cost.Mean)) > 1 {
		t.Errorf("delta %v against %v - %v", thin.Delta.Mean, thin.Cost.Mean, absorb.Cost.Mean)
	}
	if rs[2].Standby["JFK"] != 2 {
		t.Errorf("standby at the hub under the storm: %v", rs[2].Standby)
	}
	again, _ := m.Compare(storm(), []Policy{{Name: "absorb"}}, o)
	if again[0].Cost != absorb.Cost {
		t.Error("the same seed gave a different projection")
	}
}

// An event less likely than not is played in about its share of trials.
func TestProbabilityOfAnEvent(t *testing.T) {
	m := model(hubWorld())
	sc := storm()
	sc.Events[0].Probability = 0.3
	r, err := m.Run(sc, Policy{Name: "absorb"}, Options{Trials: 100, Seed: 3, Method: "lhs", Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	quiet := 0
	for _, c := range r.costs {
		if math.Abs(c) < 1 {
			quiet++
		}
	}
	if quiet < 60 || quiet > 80 {
		t.Errorf("%d of 100 plays had no storm at p=0.3", quiet)
	}
}

func TestSensitivityAndStress(t *testing.T) {
	m := model(hubWorld())
	sw, err := m.Sensitivity(storm(), Policy{Name: "absorb"})
	if err != nil {
		t.Fatal(err)
	}
	if len(sw) != 3 {
		t.Fatalf("three uncertainties, %d swings", len(sw))
	}
	if !sort.SliceIsSorted(sw, func(i, j int) bool { return sw[i].Range > sw[j].Range }) {
		t.Error("the tornado is not sorted")
	}
	mid, _ := m.Stress(storm(), Policy{Name: "absorb"}, 0.5)
	bad, _ := m.Stress(storm(), Policy{Name: "absorb"}, 0.9)
	if bad.Total <= mid.Total || bad.DelayMin <= mid.DelayMin {
		t.Errorf("the bad day %+v is no worse than the expected %+v", bad, mid)
	}
}

// Own delays drawn from a recorded day vary from play to play.
func TestHistoricalBootstrap(t *testing.T) {
	m := model(hubWorld())
	m.History = []int{0, 0, 0, 5, 10, 20, 45, 90, 180}
	r, err := m.Run(Scenario{Name: "a normal day"}, Policy{Name: "absorb"}, Options{Trials: 20, Seed: 2, Workers: 4})
	if err != nil {
		t.Fatal(err)
	}
	if r.Metrics["delay_min"].SD == 0 {
		t.Error("every bootstrapped day had the same delays")
	}
	if r.Cost.Max != 0 || r.Cost.Min != 0 {
		t.Errorf("a day with no events costs nothing over its own baseline: %+v", r.Cost)
	}
}

// The real forecasts the data service returned: KORD's base group is
// overcast at 800 feet (IFR), its PROB30 group drizzle and mist under 700
// feet; EGLL's PROB40 TEMPO is broken at 900 feet.
func TestTAFsFromTheService(t *testing.T) {
	f, err := os.Open("testdata/taf.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	tafs, err := ParseTAFs(f)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]TAF{}
	for _, t := range tafs {
		byID[t.ICAO] = t
	}
	ord := byID["KORD"]
	if ord.Groups[0].Category() != "IFR" || ord.Groups[0].Kind() != "base" {
		t.Errorf("KORD base: %s %s", ord.Groups[0].Kind(), ord.Groups[0].Category())
	}
	if g := ord.Groups[3]; g.Kind() != "PROB" || *g.Probability != 30 || g.Category() != "IFR" {
		t.Errorf("KORD PROB30: %s %d %s", g.Kind(), *g.Probability, g.Category())
	}
	if byID["KJFK"].Groups[0].Category() != "VFR" {
		t.Error("KJFK is clear")
	}
	issued := time.Unix(ord.From, 0).UTC()
	sc := FromTAFs(tafs, issued, func(icao string) string { return map[string]string{"KORD": "ORD", "EGLL": "LHR"}[icao] })
	var prob30, prob40 bool
	for _, e := range sc.Events {
		if e.Airport == "JFK" {
			t.Error("a clear forecast made an event")
		}
		prob30 = prob30 || e.Airport == "ORD" && e.Probability == 0.3
		prob40 = prob40 || e.Airport == "LHR" && e.Probability == 0.4 && e.Duration.Kind == "triangular"
	}
	if !prob30 || !prob40 {
		t.Errorf("events %+v", sc.Events)
	}
}

var _ = dayplan.Key

// A forecast says its kind of weather, and the event has it: freezing
// rain and snow put de-icing in force, and the other kinds do not. A
// group with no weather string is cloud, so the plan does not take its
// kind from the date and the latitude.
func TestAForecastSaysItsKindOfWeather(t *testing.T) {
	str := func(s string) *string { return &s }
	for wx, want := range map[string]string{
		"-SN": dayplan.KindSnow, "+SHSN": dayplan.KindSnow, "TSSN": dayplan.KindSnow, "FZRA": dayplan.KindFreezingRain, "-FZDZ BR": dayplan.KindFreezingRain,
		"TSRA": "thunderstorm", "-RA": "rain", "DZ": "rain", "BR": "cloud", "": "cloud",
	} {
		if got := (Group{Weather: str(wx)}).Wx(); got != want {
			t.Errorf("a group with the weather %q is %q, want %q", wx, got, want)
		}
	}
	if got := (Group{}).Wx(); got != "cloud" {
		t.Errorf("a group with no weather string is %q, want cloud", got)
	}
	day := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	base := 800
	taf := TAF{ICAO: "KORD", From: day.Unix(), To: day.Add(24 * time.Hour).Unix(), Groups: []Group{
		{From: day.Add(10 * time.Hour).Unix(), To: day.Add(14 * time.Hour).Unix(), Weather: str("-SN"), Clouds: []CloudBase{{Cover: "OVC", Base: &base}}},
		{From: day.Add(14 * time.Hour).Unix(), To: day.Add(18 * time.Hour).Unix(), Clouds: []CloudBase{{Cover: "OVC", Base: &base}}},
	}}
	sc := FromTAFs([]TAF{taf}, day, func(string) string { return "ORD" })
	if len(sc.Events) != 2 || sc.Events[0].Wx != dayplan.KindSnow || sc.Events[1].Wx != "cloud" {
		t.Fatalf("the forecast of snow and then of cloud: %+v", sc.Events)
	}
	// A play of the scenario has the kind in its weather system.
	m := model(hubWorld())
	r := m.Realise(Scenario{Events: []Event{{Kind: KindWeather, Name: "ORDS", Airport: "ORD", Onset: Fixed(600), Duration: Fixed(120), Factor: Fixed(0.5), Wx: dayplan.KindSnow}}}, []float64{0.5, 0.5, 0.5, 0.5, 0.5}, 1)
	if len(r.Cells) != 1 || r.Cells[0].Kind != dayplan.KindSnow {
		t.Errorf("the play of a system of snow: %+v", r.Cells)
	}
	// The snow is of the forecast, and the cloud brings none in January at
	// 42 degrees north.
	for i, want := range []bool{true, false} {
		if got := dayplan.Freezing(sc.Events[i].Wx, day, 41.98); got != want {
			t.Errorf("the event of %q in January at Chicago: de-icing %v, want %v", sc.Events[i].Wx, got, want)
		}
	}
}

// A policy aimed at one event thins for that event alone.
func TestPolicyTarget(t *testing.T) {
	m := model(hubWorld())
	sc := storm()
	sc.Events[0].Name = "JFKA"
	sc.Events = append(sc.Events, Event{Kind: KindWeather, Name: "ORDB", Airport: "ORD", Onset: Fixed(16 * 60), Duration: Fixed(240), Factor: Fixed(0.4)})
	all := Policy{Name: "thin 30%", Thin: 0.3}.Decide(m, sc)
	one := Policy{Name: "thin 30%", Thin: 0.3, Target: "JFKA"}.Decide(m, sc)
	if len(one.Cancel) == 0 || len(one.Cancel) >= len(all.Cancel) {
		t.Errorf("targeted %d cancellations, untargeted %d", len(one.Cancel), len(all.Cancel))
	}
	for k, reason := range one.Cancel {
		if !strings.Contains(reason, "JFK") {
			t.Errorf("%s thinned for %q", k, reason)
		}
	}
}

// A projection plays the day some hundreds of times, and each play staffs
// its own copy of the carrier's crews. Each play used to take its copy
// from the world's crews, with the world's lock held. With 2 projections
// running, a change to the day's plan waited for that lock with the
// plan's own lock held, and the day's loop and each page waited for the
// plan: the world stood at midnight for 3 minutes.
//
// A projection now takes 1 copy of the world's crews, and its plays copy
// that.
func TestAProjectionCopiesTheWorldsCrewsOnce(t *testing.T) {
	md := model(hubWorld())
	crews := md.Roster
	took := func(what string, f func() error) {
		t.Helper()
		before := crews.Copies()
		if err := f(); err != nil {
			t.Fatal(err)
		}
		if n := crews.Copies() - before; n != 1 {
			t.Errorf("%s took %d copies of the world's crews, each with the world's lock held; 1 copy serves all its plays", what, n)
		}
	}
	var first []Result
	took("a comparison of 2 policies over 40 trials", func() error {
		rs, err := md.Compare(storm(), []Policy{{Name: "absorb"}, {Name: "thin 30%", Thin: 0.3}}, Options{Trials: 40, Seed: 5})
		first = rs
		return err
	})
	took("a sensitivity run", func() error { _, err := md.Sensitivity(storm(), Policy{Name: "absorb"}); return err })
	took("a stress run", func() error { _, err := md.Stress(storm(), Policy{Name: "absorb"}, 0.9); return err })
	// The copy changes nothing in the answer: the same seed gives the
	// same costs again, and the world's crews are as they were.
	again, err := md.Compare(storm(), []Policy{{Name: "absorb"}, {Name: "thin 30%", Thin: 0.3}}, Options{Trials: 40, Seed: 5})
	if err != nil {
		t.Fatal(err)
	}
	for i := range first {
		if first[i].Cost != again[i].Cost || first[i].Cancels != again[i].Cancels {
			t.Errorf("policy %s: the same seed gave %+v and then %+v", first[i].Policy, first[i].Cost, again[i].Cost)
		}
	}
	if md.Roster != crews {
		t.Error("the model's crews were replaced by a copy")
	}
}

// Thinning cancels round trips, and leaves each aircraft where its next
// leg begins. A cancelled flight's aircraft stays where it is. The storm
// is at JFK in the afternoon, and each B6 aircraft flies out of JFK and
// back. For an arrival into the storm the policy cancels the leg out of
// JFK with it: the aircraft waits at JFK. In the day played with those
// cancellations, no later leg is without an aircraft.
//
// Until 23 December 2026 the policy cancelled an arrival and the
// aircraft's next departure out of JFK. With the aircraft left at Boston
// or Chicago, every later leg of its day had none.
func TestThinningLeavesEachAircraftWhereItsNextLegBegins(t *testing.T) {
	w := hubWorld()
	m := &Model{World: w, Carrier: "B6", Day: day}
	d := Policy{Name: "thin 30%", Thin: 0.3}.Decide(m, storm())
	if len(d.Cancel) == 0 || len(d.Cancel)%2 != 0 {
		t.Fatalf("%d flights thinned, want pairs", len(d.Cancel))
	}
	byKey := map[string]world.Flight{}
	for _, f := range w.Flights {
		byKey[dayplan.Key(f)] = f
	}
	out, back := 0, 0
	for k := range d.Cancel {
		switch f := byKey[k]; {
		case f.From == "JFK":
			out++
		case f.To == "JFK":
			back++
		}
	}
	if out != back {
		t.Errorf("%d legs out of JFK and %d into it were thinned, want as many of each", out, back)
	}
	p := dayplan.BuildWith(w, day, nil, dayplan.Options{Calm: true, Cancel: d.Cancel})
	for _, f := range w.Flights {
		if a := p.Of(f); a.NoAircraft() {
			t.Errorf("%s%s %s-%s: %s", f.Carrier, f.Number, f.From, f.To, a.Reason)
		}
	}
	if p.Summary.Cancelled != len(d.Cancel) {
		t.Errorf("%d flights cancelled in the day played, and %d were thinned", p.Summary.Cancelled, len(d.Cancel))
	}
	// At 1400 the legs out of JFK for the first arrivals of the storm have
	// left. A policy decided then cancels none of them.
	m.Now = 14 * 60
	for k := range (Policy{Name: "thin 30%", Thin: 0.3}).Decide(m, storm()).Cancel {
		if f := byKey[k]; f.DepMin <= m.Now {
			t.Errorf("a policy decided at 1400 cancels %s%s, which left at %d", f.Carrier, f.Number, f.DepMin)
		}
	}
}

// A round trip is thinned before a flight that would leave its aircraft
// in the wrong place, also when the round trip earns more. 2 arrivals are
// due into the storm at JFK. N1 flies JFK-BOS-JFK with 150 seats a leg.
// N2 comes in from Chicago with 100 seats and goes on to Boston. Half of
// the arrivals are thinned, which is 1: the round trip of N1, and N2
// flies.
func TestARoundTripIsThinnedFirst(t *testing.T) {
	w := &world.Manifest{
		Airports: []world.Airport{
			{IATA: "JFK", ICAO: "KJFK", Country: "United States", Lat: 40.64, Lon: -73.78},
			{IATA: "BOS", ICAO: "KBOS", Country: "United States", Lat: 42.36, Lon: -71.01},
			{IATA: "ORD", ICAO: "KORD", Country: "United States", Lat: 41.98, Lon: -87.90},
		},
		Carriers: []world.Carrier{{Designator: "B6", Hub: "JFK", Country: "United States"}},
		Flights: []world.Flight{
			{Carrier: "B6", Number: "0001", From: "JFK", To: "BOS", DepMin: 12*60 + 30, ArrMin: 13*60 + 45, Seats: 150, Tail: "N1"},
			{Carrier: "B6", Number: "0002", From: "BOS", To: "JFK", DepMin: 14*60 + 30, ArrMin: 15*60 + 50, Seats: 150, Tail: "N1"},
			{Carrier: "B6", Number: "0011", From: "ORD", To: "JFK", DepMin: 13 * 60, ArrMin: 15*60 + 20, Seats: 100, Tail: "N2"},
			{Carrier: "B6", Number: "0012", From: "JFK", To: "BOS", DepMin: 16 * 60, ArrMin: 17*60 + 15, Seats: 100, Tail: "N2"},
		},
	}
	d := Policy{Name: "thin half", Thin: 0.5}.Decide(&Model{World: w, Carrier: "B6", Day: day}, storm())
	if len(d.Cancel) != 2 || d.Cancel[dayplan.Key(w.Flights[0])] == "" || d.Cancel[dayplan.Key(w.Flights[1])] == "" {
		t.Errorf("thinned %v, want the 2 legs of N1's round trip", d.Cancel)
	}
}
