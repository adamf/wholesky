package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// The desk tells a carrier of an arrival that waits for a gate, 60 minutes
// or less before the arrival asks for one, and asks the seat that runs
// operations: wait, or go to a remote stand at once.
//
// The world is the plan's world of the gates. United has 2 gates at HUB.
// UA12 leaves 130 minutes late, at 1250, and UA22 leaves 85 minutes late,
// at 1255. By the desk's rule UA31 waits from 1140 to 1240, goes to a
// remote stand, and its passengers are at the terminal at 1255. UA41
// waits from 1230 to 1250.
//
// At 1000 UA31 is 100 minutes from its gate, and nobody is told. At 1040
// it is 60 minutes away: the carrier is told and the seat is asked. The
// seat answers remote. UA31 then goes to a stand at 1140 and its
// passengers are at the terminal at 1155, 15 minutes late. UA32 leaves 20
// minutes after that, 15 minutes late. At 1140 the seat is asked about
// UA41 and answers wait: UA41 waits its 20 minutes.
func TestTheDeskAsksASeatAboutAnArrivalThatWaitsForAGate(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738", Seats: 180}
	}
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "HUB", ICAO: "XHUB", Lat: 50, Lon: 8}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "HUB"}},
		Flights: []world.Flight{
			leg("0011", "AAA", "HUB", 480, 600, "N1"), leg("0012", "HUB", "AAA", 640, 760, "N1"),
			leg("0021", "BBB", "HUB", 530, 650, "N2"), leg("0022", "HUB", "BBB", 690, 810, "N2"),
			leg("0031", "CCC", "HUB", 580, 700, "N3"), leg("0032", "HUB", "CCC", 720, 840, "N3"),
			leg("0041", "DDD", "HUB", 630, 750, "N4"), leg("0042", "HUB", "DDD", 790, 910, "N4"),
		},
	}
	late := func(f world.Flight, _ time.Time) (int, int) {
		switch f.Number {
		case "0012":
			return 130, 130
		case "0022":
			return 85, 85
		}
		return 0, 0
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, late, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(20 * time.Second), Tenants: map[string]*host.Tenant{"UA": {}}}
	s.clock.Sync(time.Now(), 600, 0)
	ctx := context.Background()
	in3, out3, in4 := m.Flights[4], m.Flights[5], m.Flights[6]
	if a, b := s.fate.Of(in3), s.fate.Of(in4); a.GateWait != 60 || !a.Remote || a.Bus != 15 || a.ArrDelay != 75 || b.GateWait != 20 {
		t.Fatalf("by the desk's rule UA31 waits 60 minutes and goes to a remote stand, and UA41 waits 20: %+v, %+v", a, b)
	}
	if text := gateText(in3, s.fate.Of(in3)); text != "waits 60 minutes for a gate at HUB and goes to a remote stand: a bus has its passengers at the terminal 15 minutes after that, at 1255" {
		t.Errorf("what the gates do to UA31: %q", text)
	}
	if text := gateText(in4, s.fate.Of(in4)); text != "waits 20 minutes for a gate at HUB, to 1250" {
		t.Errorf("what the gates do to UA41: %q", text)
	}
	if text := gateText(m.Flights[0], s.fate.Of(m.Flights[0])); text != "" {
		t.Errorf("UA11 has a gate with no wait: %q", text)
	}
	told := func() int {
		n := 0
		s.gateTold.Range(func(_, _ any) bool { n++; return true })
		return n
	}
	incidents := func() []string {
		var out []string
		for _, e := range s.Airline.Tape("UA") {
			if e.Kind == "incident" || e.Kind == "action" {
				out = append(out, e.Kind+": "+e.Text)
			}
		}
		return out
	}
	// A carrier on autopilot is told, and the desk's rule stands.
	s.askGate(ctx, in3)
	if a := s.fate.Of(in3); a.GateWait != 60 || a.GateChoice != "" {
		t.Errorf("on autopilot UA31 waits: %+v", a)
	}
	if got := incidents(); len(got) != 1 || got[0] != "incident: UA31 CCC-HUB waits 60 minutes for a gate at HUB and goes to a remote stand: a bus has its passengers at the terminal 15 minutes after that, at 1255" {
		t.Errorf("the carrier's tape: %q", got)
	}
	// The carrier is told nothing of a flight that has a gate with no wait.
	s.askGate(ctx, m.Flights[0])
	if got := incidents(); len(got) != 1 {
		t.Errorf("the carrier is told of UA11, which does not wait: %q", got)
	}
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	// At 1000 UA31 is 100 minutes from the minute at which it asks.
	s.gateDesk(ctx, 600)
	time.Sleep(100 * time.Millisecond)
	if n, open := told(), s.Airline.Inbox("UA"); n != 0 || len(open) != 0 {
		t.Fatalf("at 1000 the desk told the carrier of %d flights and asked %+v", n, open)
	}
	// At 1040 it is 60 minutes away. The world's loop works the airports in
	// each of its turns, and comes to the desk then.
	s.clock.Sync(time.Now(), 640, 0)
	s.workAirports(ctx, 640)
	d := answer(t, s, "UA", token, dayplan.GateRemote)
	if d.Department != "ops" || d.Default != dayplan.GateWaits || optionKeys(d) != "wait, remote" || d.Size != 0 || d.Flight != "UA0031" || d.Board != "CCC" ||
		d.Title != "UA31 CCC-HUB waits 60 minutes for a gate at HUB and goes to a remote stand: a bus has its passengers at the terminal 15 minutes after that, at 1255" {
		t.Errorf("the question about UA31: %+v", d)
	}
	for _, want := range []string{"UA31 CCC-HUB needs a narrow-body gate or a wide-body gate at HUB", "you have 2 narrow-body gates and 0 wide-body gates", "when it comes at 1140", "when it has waited 60 minutes", "to the terminal in 15 minutes"} {
		if !strings.Contains(d.Detail, want) {
			t.Errorf("the question does not say %q: %q", want, d.Detail)
		}
	}
	if !strings.Contains(d.Options[1].Label, "15 minutes of bus") {
		t.Errorf("the choice of the stand: %q", d.Options[1].Label)
	}
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(in3).GateChoice != dayplan.GateRemote || s.fate.Of(in3).ArrDelay != 15; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA31 after the seat answered remote: %+v", s.fate.Of(in3))
		}
	}
	if a, b := s.fate.Of(in3), s.fate.Of(out3); a.GateWait != 0 || !a.Remote || a.Bus != 15 || a.GateSize != 0 || b.LateAircraft != 15 || b.DepDelay != 15 {
		t.Errorf("UA31 is at a stand at 1140 and 15 minutes late, and UA32 leaves 15 minutes late: %+v, %+v", a, b)
	}
	if a := s.fate.Of(in4); a.GateWait != 20 || a.Remote {
		t.Errorf("UA41 still waits 20 minutes: %+v", a)
	}
	for wait := time.Now().Add(5 * time.Second); len(incidents()) < 3; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the carrier's tape: %q", incidents())
		}
	}
	if got := incidents(); got[2] != "action: the seat chose a remote stand for UA31 CCC-HUB: it goes to a remote stand at HUB with no wait: a bus has its passengers at the terminal 15 minutes after that, at 1155" {
		t.Errorf("the carrier's tape after the answer: %q", got)
	}
	// The board's line for UA31 has the stand and the bus, and its taxi
	// time in is 5 minutes and the 15 of the bus.
	if line := s.airportLine(in3, s.fate.Of(in3)); line != "taxi 11m out at CCC, 20m in at HUB · goes to a remote stand at HUB with no wait, 15m from the terminal by bus" {
		t.Errorf("the board's line for UA31: %q", line)
	}
	if line := s.airportLine(in4, s.fate.Of(in4)); line != "taxi 11m out at DDD, 25m in at HUB · waits 20m for a gate at HUB" {
		t.Errorf("the board's line for UA41: %q", line)
	}
	// The desk asks about a flight 1 time, however often it comes to it.
	s.gateDesk(ctx, 640)
	s.gateDesk(ctx, 641)
	time.Sleep(150 * time.Millisecond)
	if n, open := told(), s.Airline.Inbox("UA"); n != 1 || len(open) != 0 {
		t.Errorf("the desk told the carrier of %d flights, and the seat is asked again: %+v", n, open)
	}
	// At 1140 UA31 has asked for its gate, and UA41 is 50 minutes from its
	// own. The seat answers wait, which is the desk's rule.
	s.clock.Sync(time.Now(), 700, 0)
	s.gateDesk(ctx, 700)
	d = answer(t, s, "UA", token, dayplan.GateWaits)
	if d.Title != "UA41 DDD-HUB waits 20 minutes for a gate at HUB, to 1250" || d.Size != 0 || d.Default != dayplan.GateWaits {
		t.Errorf("the question about UA41: %+v", d)
	}
	time.Sleep(150 * time.Millisecond)
	if a := s.fate.Of(in4); a.GateWait != 20 || a.Remote || a.GateChoice != "" || a.GateSize != dayplan.GateNarrow {
		t.Errorf("UA41 waits 20 minutes after the seat answered wait: %+v", a)
	}
	if n := told(); n != 2 {
		t.Errorf("the desk told the carrier of %d flights, want 2", n)
	}
	// The seat has chosen for UA31. When the desk comes to it again, as
	// after a new day's list, it tells the carrier and asks nothing.
	s.gateTold.Delete(dayplan.Key(in3))
	s.clock.Sync(time.Now(), 650, 0)
	s.gateDesk(ctx, 650)
	time.Sleep(150 * time.Millisecond)
	if n, open := told(), s.Airline.Inbox("UA"); n != 2 || len(open) != 0 {
		t.Errorf("the desk told the carrier of %d flights, want 2, and asked %+v", n, open)
	}
	// A flight that has asked for its gate is not told of: at 1240 both
	// have asked.
	s.gateTold.Clear()
	s.gateDesk(ctx, 760)
	if n := told(); n != 0 {
		t.Errorf("at 1240 the desk told the carrier of %d flights that had asked for a gate", n)
	}
	// A carrier that this world does not run is not told.
	s.Tenants = map[string]*host.Tenant{}
	s.gateDesk(ctx, 700)
	if n := told(); n != 0 {
		t.Errorf("the desk told a carrier that this world does not run of %d flights", n)
	}
	// An aircraft that is de-iced 2 times costs 2 de-icings: $5,000 each
	// for 180 seats, $2,500 for 70 and $10,000 for 290.
	for _, c := range []struct {
		seats, times int
		want         int64
	}{{180, 2, 1000000}, {180, 1, 500000}, {70, 3, 750000}, {290, 1, 1000000}, {180, 0, 0}} {
		if got := deIceCost(world.Flight{Seats: c.seats}, dayplan.Flight{DeIced: c.times}); got != c.want {
			t.Errorf("%d de-icings of an aircraft of %d seats cost %d cents, want %d", c.times, c.seats, got, c.want)
		}
	}
	for size, want := range map[int]string{0: "", dayplan.GateNarrow: "narrow", dayplan.GateWide: "wide"} {
		if got := gateSizeName(size); got != want {
			t.Errorf("a gate of size %d is %q on the board, want %q", size, got, want)
		}
	}
	// The board's lines for a de-icing with a hold, and for one with none.
	if delay, _ := fateLines(dayplan.Flight{DepDelay: 36, DeIce: 36, DeIced: 1, DeIceHold: 21}, ""); delay != "36m: de-icing 36m, of them 21m held at the gate by your policy" {
		t.Errorf("a flight that is held and de-iced: %q", delay)
	}
	if delay, _ := fateLines(dayplan.Flight{DepDelay: 51, DeIce: 51, DeIceHold: 51}, ""); delay != "51m: held for de-icing 51m, and not de-iced: the snow ended" {
		t.Errorf("a flight that is held and leaves with no de-icing: %q", delay)
	}
	wide := world.Flight{Carrier: "UA", Number: "0099", From: "CCC", To: "HUB", Equipment: "738", Seats: 180}
	if line := s.airportLine(wide, dayplan.Flight{GateSize: dayplan.GateWide}); !strings.HasSuffix(line, " · has a wide-body gate: no narrow-body gate was free") {
		t.Errorf("the board's line for a narrow-body aircraft at a wide-body gate: %q", line)
	}
	wide.Equipment, wide.Seats = "789", 290
	if line := s.airportLine(wide, dayplan.Flight{GateSize: dayplan.GateWide}); strings.Contains(line, "wide-body gate") {
		t.Errorf("the board's line for a wide-body aircraft at its gate: %q", line)
	}
}

// The lever for de-icing works the airports again at once, and its answer
// has the count of the carrier's flights that have another time.
//
// The day is the plan's day of the hold: 6 flights of United of 180 seats
// are ready at RWY at 1000, and snow leaves the runway 1 take-off each 30
// minutes. With the tower's rule the 6 are de-iced 10 times, and UA3 keeps
// its gate 87 minutes for it. With the hold UA3, UA4, UA5 and UA6 have
// another time: UA3 keeps its gate 36 minutes, 21 of them by the policy,
// and each of the 6 is de-iced 1 time.
func TestTheLeverForDeIcingWorksTheAirportsAtOnce(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "RWY", ICAO: "XRWY", Lat: 50, Lon: 8}, {IATA: "OUT", ICAO: "XOUT", Lat: 48, Lon: 11}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "RWY"}},
	}
	for i := 1; i <= 6; i++ {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "000" + string(rune('0'+i)), From: "RWY", To: "OUT", DepMin: 600, ArrMin: 720, BlockMin: 120,
			Tail: "N" + string(rune('0'+i)), Equipment: "738", Seats: 180})
	}
	snow := []dayplan.Cell{{Name: "RWYS", Start: 600, End: 900, Factor: 0.1, Airports: []string{"RWY"}, Kind: dayplan.KindSnow}}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Weather: snow}), Flights: map[string][]world.Flight{"UA": m.Flights}}
	s.clock.Sync(time.Now(), 60, 0)
	w := seatWorld{s}
	icings := func() (n int, cents int64) {
		for _, f := range m.Flights {
			a := s.fate.Of(f)
			n += a.DeIced
			cents += deIceCost(f, a)
		}
		return n, cents
	}
	if n, cents := icings(); n != 10 || cents != 5000000 || s.fate.Of(m.Flights[2]).DeIce != 87 || s.deicePolicy("UA") != deiceAgain {
		t.Fatalf("with the tower's rule the 6 are de-iced %d times for %d cents, and UA3 is %+v", n, cents, s.fate.Of(m.Flights[2]))
	}
	res, done, err := w.actAirports("UA", airline.Action{Kind: "deice", Policy: "hold"})
	if want := "the policy for de-icing is now hold: a departure that would take off more than 45 minutes after its de-icing keeps its gate until it can take off inside that time. 4 of your flights have another time today"; !done || err != nil || res != want {
		t.Errorf("the lever answers %q, %v, %v\nwant %q", res, done, err, want)
	}
	if n, cents := icings(); n != 6 || cents != 3000000 || s.deicePolicy("UA") != deiceHold {
		t.Errorf("with the hold the 6 are de-iced %d times for %d cents", n, cents)
	}
	if a := s.fate.Of(m.Flights[2]); a.DeIce != 36 || a.DeIceHold != 21 || a.DeIced != 1 {
		t.Errorf("UA3 keeps its gate 36 minutes, 21 of them by the policy: %+v", a)
	}
	res, done, err = w.actAirports("UA", airline.Action{Kind: "deice", Policy: "again"})
	if want := "the policy for de-icing is now again: a departure is de-iced when it is ready, and again when it would take off more than 45 minutes after its de-icing. 4 of your flights have another time today"; !done || err != nil || res != want {
		t.Errorf("the lever answers %q, %v, %v\nwant %q", res, done, err, want)
	}
	if n, _ := icings(); n != 10 {
		t.Errorf("with the tower's rule again the 6 are de-iced %d times", n)
	}
	// Another carrier's policy changes no flight of United, and the answer
	// counts the carrier's own flights.
	if res, _, _ := w.actAirports("ZZ", airline.Action{Kind: "deice", Policy: "hold"}); !strings.HasSuffix(res, " 0 of your flights have another time today") {
		t.Errorf("the lever of another carrier answers %q", res)
	}
	// The answer counts the carrier's own flights. ZZ7 is ready at 1002,
	// and its carrier has the tower's rule. When United holds, 4 flights of
	// United have another time, and so has ZZ7: it has its pad behind UA1
	// and UA2, and is de-iced 3 times in 145 minutes, as in the plan's test
	// of the held departure's pad.
	two := &world.Manifest{Airports: m.Airports, Carriers: append([]world.Carrier{{Designator: "ZZ", Hub: "RWY"}}, m.Carriers...), Flights: append([]world.Flight(nil), m.Flights...)}
	seven := world.Flight{Carrier: "ZZ", Number: "0007", From: "RWY", To: "OUT", DepMin: 602, ArrMin: 722, BlockMin: 120, Tail: "N7", Equipment: "738", Seats: 180}
	two.Flights = append(two.Flights, seven)
	s2 := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: two, carriers: map[string]world.Carrier{"UA": m.Carriers[0], "ZZ": two.Carriers[0]},
		fate: dayplan.BuildWith(two, day, nil, dayplan.Options{Weather: snow}), Flights: map[string][]world.Flight{"UA": m.Flights, "ZZ": {seven}}}
	s2.clock.Sync(time.Now(), 60, 0)
	was := s2.fate.Of(seven)
	if res, _, _ := (seatWorld{s2}).actAirports("UA", airline.Action{Kind: "deice", Policy: "hold"}); !strings.HasSuffix(res, " 4 of your flights have another time today") {
		t.Errorf("with a flight of another carrier the lever answers %q", res)
	}
	if a := s2.fate.Of(seven); a == was || a.DeIce != 145 || a.DeIced != 3 {
		t.Errorf("ZZ7 has another time when United holds, and is de-iced 3 times in 145 minutes: it was %+v and is %+v", was, a)
	}
	// A lever of another kind is not this file's, and a world with no plan
	// has no policy to set.
	if _, done, _ := w.actAirports("UA", airline.Action{Kind: "cancel"}); done {
		t.Errorf("the cancel lever is taken as a lever of the airports")
	}
	s.fate = nil
	if _, done, err := w.actAirports("UA", airline.Action{Kind: "deice", Policy: "hold"}); !done || err == nil {
		t.Errorf("a world with no plan sets a policy: %v, %v", done, err)
	}
}

// The cost of a de-icing is on the scorecard, the board and the operations
// centre, for a system that the world draws, and a carrier sets its policy
// for de-icing with a lever through the world's server.
//
// Each airport of this world has -30 degrees, so each system that the
// world draws brings snow to each airport under it. A system of the plan
// says no kind, has the mark of the draw, and puts de-icing in force at
// its airports. Each flight that is de-iced costs $2,500, $5,000 or
// $10,000 for each time, by its seats: 99, 249 and more.
func TestTheCostOfDeIcingAndTheLeverThroughTheWorldsServer(t *testing.T) {
	cold := func(string, time.Month) (float64, bool) { return -30, true }
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second, climateOf: cold})
	s.clock.Sync(time.Now(), 1, 0)
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	call := func(method, path, token string, body any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	cells, _, _ := s.fate.Picture()
	if len(cells) == 0 {
		t.Fatal("the world drew no weather system: the test needs one")
	}
	for _, c := range cells {
		if !c.Drawn || c.Kind != "" || len(c.Snow) != len(c.Airports) || len(c.Snow) == 0 || c.Air < -8 || c.Air > 8 {
			t.Errorf("a drawn system over airports of -30 degrees brings snow to each: %+v", c)
		}
		for _, ap := range c.Airports {
			if on, _ := s.fate.DeIcing(ap, c.Start); !on {
				t.Errorf("de-icing is not in force at %s under %s", ap, c.Name)
			}
		}
	}
	// The carrier with the most de-icings.
	cost := func(seats, times int) int64 {
		each := int64(1000000)
		switch {
		case seats < 100:
			each = 250000
		case seats < 250:
			each = 500000
		}
		return each * int64(times)
	}
	cc, most := "", 0
	total := map[string]int64{}
	times := map[string]int{}
	for code := range s.Tenants {
		for _, f := range s.Flights[code] {
			if a := s.fate.Of(f); !a.Cancelled && a.DeIced > 0 {
				times[code] += a.DeIced
				total[code] += cost(f.Seats, a.DeIced)
			}
		}
		if times[code] > most || (times[code] == most && most > 0 && code < cc) {
			cc, most = code, times[code]
		}
	}
	if cc == "" {
		t.Fatal("no departure is de-iced under the drawn systems: the test needs one")
	}
	// The board, through the server.
	code, state := call("GET", "/carrier/"+cc+"/state", "", nil)
	if code != 200 {
		t.Fatalf("state: %d", code)
	}
	var board int64
	rows := 0
	for _, r := range state["flights"].([]any) {
		row := r.(map[string]any)
		if n, _ := row["deiced"].(float64); n > 0 {
			rows++
			c, _ := row["deice_cost"].(float64)
			board += int64(c)
			if delay, _ := row["delay"].(string); !strings.Contains(delay, "the de-icing costs $") {
				t.Errorf("%v is de-iced, and the board says %q", row["flight"], delay)
			}
		}
	}
	if board != total[cc] || rows == 0 {
		t.Errorf("the board has %d cents of de-icing on %d flights of %s, and the plan has %d", board, rows, cc, total[cc])
	}
	// The operations centre.
	code, v := call("GET", "/carrier/"+cc+"/noc", "", nil)
	if code != 200 {
		t.Fatalf("noc: %d", code)
	}
	day := v["day"].(map[string]any)
	if day["deice_cost"] != float64(total[cc]) || day["deicings"] != float64(times[cc]) || day["deice_held"] != 0.0 || v["deice_policy"] != "again" {
		t.Errorf("the operations centre has %v cents for %v de-icings, %v held, with the policy %v; the plan has %d for %d", day["deice_cost"], day["deicings"], day["deice_held"], v["deice_policy"], total[cc], times[cc])
	}
	var atAirports float64
	for _, a := range v["deicing"].([]any) {
		atAirports += a.(map[string]any)["cost"].(float64)
	}
	if rows := v["deicing"].([]any); len(rows) < 8 && atAirports != float64(total[cc]) {
		t.Errorf("the airports of the operations centre have %v cents of de-icing, and the day has %d", atAirports, total[cc])
	}
	drawn := 0
	for _, w := range v["weather"].([]any) {
		sig := w.(map[string]any)
		if sig["drawn"] == true && len(sig["deicing"].([]any)) == len(sig["airports"].([]any)) {
			drawn++
		}
	}
	if drawn == 0 {
		t.Errorf("the operations centre has no drawn system with de-icing at each of its airports: %+v", v["weather"])
	}
	// The scorecard. Before a flight has left, the day has no cost of
	// de-icing. When each has left, it has the cost of each de-icing.
	w := seatWorld{s: s}
	if sc := w.scoreAt(cc, 0); sc.Costs[costDeIcing] != 0 {
		t.Errorf("at 0000 the scorecard has %d cents of de-icing", sc.Costs[costDeIcing])
	}
	sc := w.scoreAt(cc, dayEnd)
	if sc.Costs[costDeIcing] != total[cc] {
		t.Errorf("when the day has ended the scorecard has %d cents of de-icing, and the plan has %d", sc.Costs[costDeIcing], total[cc])
	}
	var sum int64
	for _, c := range sc.Costs {
		sum += c
	}
	if sum != sc.Cost {
		t.Errorf("the lines of the scorecard sum to %d, and its cost is %d", sum, sc.Cost)
	}
	// The lever, through the server.
	code, taken := call("POST", "/carrier/"+cc+"/take", "", map[string]string{"holder": "Avery"})
	token, _ := taken["token"].(string)
	if code != 200 {
		t.Fatalf("take: %d %v", code, taken)
	}
	code, out := call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "deice", Policy: "hold"})
	if res, _ := out["result"].(string); code != 200 || !strings.HasPrefix(res, "the policy for de-icing is now hold: a departure that would take off more than 45 minutes after its de-icing keeps its gate") {
		t.Fatalf("the lever: %d %v", code, out)
	}
	if !s.fate.DeIceHold(cc) {
		t.Errorf("the plan does not have the policy of %s", cc)
	}
	if _, v := call("GET", "/carrier/"+cc+"/noc", "", nil); v["deice_policy"] != "hold" {
		t.Errorf("the operations centre has the policy %v, want hold", v["deice_policy"])
	}
	// The desk's model of the day plays with the policy.
	if md, err := s.nocModel(cc); err != nil || !md.DeIceHold {
		t.Errorf("the model of the operations centre does not have the policy: %v", err)
	}
	if code, out := call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "deice", Policy: "sometimes"}); code != 400 || !strings.Contains(out["error"].(string), "hold or again") {
		t.Errorf("a policy that the world does not have: %d %v", code, out)
	}
	code, out = call("POST", "/carrier/"+cc+"/act", token, airline.Action{Kind: "deice", Policy: " Again"})
	if res, _ := out["result"].(string); code != 200 || !strings.HasPrefix(res, "the policy for de-icing is now again: a departure is de-iced when it is ready") || s.fate.DeIceHold(cc) {
		t.Errorf("the lever back: %d %v", code, out)
	}
	// The forecast of a drawn system that has not begun has the airports
	// of its snow, and a play of it has de-icing there.
	md, err := s.nocModel(cc)
	if err != nil {
		t.Fatal(err)
	}
	forecast := 0
	for _, e := range s.forecast(cc, 0, md).Events {
		if e.Kind != "weather" {
			continue
		}
		forecast++
		if e.Wx != "" || len(e.Snow) == 0 {
			t.Errorf("the forecast of the drawn system %s has no snow: %+v", e.Name, e)
		}
	}
	if forecast == 0 {
		t.Errorf("the forecast of %s at 0000 has no weather system: the test shows nothing", cc)
	}
	// A new day tells the carriers again of the arrivals that wait.
	s.gateTold.Store("UA1/ORD", true)
	s.newDay()
	if _, told := s.gateTold.Load("UA1/ORD"); told {
		t.Errorf("the new day has the arrivals that the desk told of the day before")
	}
}
