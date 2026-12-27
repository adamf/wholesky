package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	nocpkg "github.com/adamf/wholesky/internal/noc"
	"github.com/adamf/wholesky/internal/world"
)

// A flight in the air is at its gate at the minute that the plan now has
// for it. It is to be at its gate at minute 690 and left 10 minutes late:
// minute 700. The plan then gives it a wait of 15 minutes for a gate, and
// has it 25 minutes late: minute 715. A flight of the day before keeps its
// minute, also after midnight: the plan is of another day.
func TestAFlightInTheAirLandsWithItsWaitForAGate(t *testing.T) {
	x := &aloft{f: world.Flight{ArrMin: 690}, due: 700, arrDelay: 10, today: true}
	if x.land(25); x.due != 715 || x.arrDelay != 25 {
		t.Errorf("25 minutes late, the flight is at its gate at %d, %d late: want 715, 25", x.due, x.arrDelay)
	}
	if x.land(10); x.due != 700 || x.arrDelay != 10 {
		t.Errorf("10 minutes late, the flight is at its gate at %d, %d late: want 700, 10", x.due, x.arrDelay)
	}
	sky := &skyState{air: map[string]*aloft{"UA1/ORD": x}}
	sky.overnight(&Sim{}, time.Time{})
	if x.land(25); x.due != 700-24*60 || x.arrDelay != 10 {
		t.Errorf("a flight of the day before keeps its time after midnight: %d, %d", x.due, x.arrDelay)
	}
	// The question of a night rule closes when the flight would be ready:
	// at its time without the hold of the rule, the tower's hold and its
	// de-icing. A flight of 1000 that is 100 minutes late, with 50 minutes
	// for the night rule, 10 for the tower and 15 of de-icing, is ready at
	// 1025.
	if at := readyAt(world.Flight{DepMin: 600}, dayplan.Flight{DepDelay: 100, Curfew: 50, Hold: 10, DeIce: 15}); at != 625 {
		t.Errorf("the flight is ready at minute %d, want 625", at)
	}
	// The panel's line for a delay has the de-icing.
	if delay, _ := fateLines(dayplan.Flight{DepDelay: 15, DeIce: 15, DeIced: 1}, ""); delay != "15m: de-icing 15m" {
		t.Errorf("a flight that is de-iced 1 time: %q", delay)
	}
	if delay, _ := fateLines(dayplan.Flight{DepDelay: 97, LateAircraft: 10, DeIce: 87, DeIced: 2}, ""); delay != "97m: late aircraft 10m · de-icing 87m, 2 times" {
		t.Errorf("a flight that is de-iced 2 times: %q", delay)
	}
}

// The world's loop lands a flight at the minute that the plan has for it
// when its time comes, and a flight that leaves in the loop is of the
// plan of the day.
//
// A flight of the largest carrier is in the air. The plan has it at its
// gate 20 minutes later than the loop took at its departure: it has
// waited for a gate. The loop does not land it at its first minute, and
// lands it 20 minutes later.
func TestTheLoopLandsAFlightWithItsWaitForAGate(t *testing.T) {
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second})
	ctx := context.Background()
	cc := ""
	for code := range s.Tenants {
		if cc == "" || len(s.Flights[cc]) < len(s.Flights[code]) || (len(s.Flights[cc]) == len(s.Flights[code]) && code < cc) {
			cc = code
		}
	}
	var f world.Flight
	for _, g := range s.Flights[cc] {
		if a := s.fate.Of(g); !a.Cancelled && a.GateWait == 0 && g.DepMin+a.DepDelay > 120 && g.ArrMin+a.ArrDelay < 23*60 && s.fate.Gates(cc, g.To) > 0 && (f.Tail == "" || g.DepMin < f.DepMin) {
			f = g
		}
	}
	if f.Tail == "" {
		t.Fatal("the world has no flight for the test")
	}
	fate := s.fate.Of(f)
	dep, arr := f.DepMin+fate.DepDelay, f.ArrMin+fate.ArrDelay
	s.clock.Sync(time.Now(), float64(dep), 0)
	sky := &skyState{air: map[string]*aloft{}, late: map[string]*aloft{}, gone: map[string]*aloft{}}
	s.flyFlights(ctx, s.BookingDate, dep-1, dep, sky)
	x := sky.air[dayplan.Key(f)]
	if x == nil || !x.today || x.due != arr {
		t.Fatalf("%s left at minute %d and is to land at %d: %+v", flightName(f), dep, arr, x)
	}
	// It has waited 20 minutes for a gate when its first minute comes.
	if waitsForAGate(s, f) {
		t.Fatalf("%s has no wait, and the plan lists it with the arrivals that wait for a gate", flightName(f))
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.GateWait, pf.ArrDelay = 20, pf.ArrDelay+20 })
	s.clock.Sync(time.Now(), float64(arr), 0)
	s.flyFlights(ctx, s.BookingDate, arr-1, arr, sky)
	if x := sky.air[dayplan.Key(f)]; x == nil || x.due != arr+20 || x.arrDelay != fate.ArrDelay+20 {
		t.Fatalf("%s waits 20 minutes for a gate and is in the air at minute %d: %+v, and the plan has %+v", flightName(f), arr, x, s.fate.Of(f))
	}
	// The loop worked the airports again in that turn: the plan lists the
	// flight with the arrivals that wait longer than 15 minutes for a gate.
	if !waitsForAGate(s, f) {
		t.Errorf("%s waits 20 minutes for a gate, and the plan does not list it: the loop did not work the airports again", flightName(f))
	}
	s.clock.Sync(time.Now(), float64(arr+20), 0)
	s.flyFlights(ctx, s.BookingDate, arr+19, arr+20, sky)
	if x := sky.air[dayplan.Key(f)]; x != nil {
		t.Errorf("%s is at its gate at minute %d, and the loop has it in the air: %+v", flightName(f), arr+20, x)
	}
}

// waitsForAGate says the plan lists a flight with the arrivals that wait
// longer than dayplan.GateAsk minutes for a gate or go to a remote stand,
// as the airports were last worked.
func waitsForAGate(s *Sim, f world.Flight) bool {
	for _, g := range s.fate.GateWaiters() {
		if dayplan.Key(g) == dayplan.Key(f) {
			return true
		}
	}
	return false
}

// The board, the turnaround and the operations centre show the gates and
// the de-icing. Snow is added over the hub of the largest carrier for the
// whole day, with the word that a seat types. Each departure of the hub
// is de-iced, and each view has the plan's own figures. No flight is
// de-iced at another airport, on any date: each airport of this world has
// 25 degrees, and the systems that the world draws bring no snow. A flight
// that the plan has wait 7
// minutes for a gate and go to a remote stand has that on the board and
// in the operations centre.
func TestTheBoardAndTheOperationsCentreShowTheGatesAndTheDeIcing(t *testing.T) {
	// The operations centre counts the arrivals of wide-body aircraft that
	// wait for a gate, and this world has no such aircraft. So the first 2
	// aircraft of the largest carrier are Boeing 787-9 with 290 seats. The
	// schedule has that before the world starts: the systems of a carrier
	// read the schedule while they run, and a test that writes a flight
	// then has a data race with them.
	m := smallWorld(t)
	count := map[string]int{}
	for _, f := range m.Flights {
		count[f.Carrier]++
	}
	cc := ""
	for code, n := range count {
		if cc == "" || count[cc] < n || (count[cc] == n && code < cc) {
			cc = code
		}
	}
	wideTails := map[string]bool{}
	for i := range m.Flights {
		f := &m.Flights[i]
		if f.Carrier != cc || f.Tail == "" {
			continue
		}
		if len(wideTails) < 2 {
			wideTails[f.Tail] = true
		}
		if wideTails[f.Tail] {
			f.Equipment, f.Seats = "789", 290
		}
	}
	s := bootManifest(t, m, Options{DecisionWindow: 3 * time.Second, climateOf: func(string, time.Month) (float64, bool) { return 25, true }})
	s.clock.Sync(time.Now(), 1, 0)
	hub := s.carriers[cc].Hub
	if _, err := s.applyInject(context.Background(), nocEvent{Kind: "weather", Airport: hub, Start: 1, Duration: 24*60 - 1, Factor: 0.99, Wx: " Snow"}); err != nil {
		t.Fatal(err)
	}
	cells, _, _ := s.fate.Picture()
	if c := cells[len(cells)-1]; c.Kind != dayplan.KindSnow {
		t.Fatalf("the system that was added is of the kind %q, want snow", c.Kind)
	}
	if on, _ := s.fate.DeIcing(hub, 600); !on {
		t.Fatalf("de-icing is not in force at %s", hub)
	}
	w := seatWorld{s: s}
	var iced, minutes, hubIced, hubMinutes, hubAgain, icings int
	var hubCost int64
	var held world.Flight
	for _, st := range w.Flights(cc) {
		f, ok := w.findFlight(cc, st.Flight, st.From)
		if !ok {
			t.Fatalf("the board has %s from %s, and the schedule does not", st.Flight, st.From)
		}
		fate := s.fate.Of(f)
		if fate.Cancelled {
			continue
		}
		if st.DeIce != fate.DeIce || st.DeIced != fate.DeIced || st.GateWait != fate.GateWait || st.RemoteStand != fate.Remote || st.TaxiIn != s.fate.TaxiIn(f) {
			t.Errorf("%s: the board has de-icing %d minutes %d times, a wait of %d for a gate and %d minutes in; the plan has %+v and %d in", st.Flight, st.DeIce, st.DeIced, st.GateWait, st.TaxiIn, fate, s.fate.TaxiIn(f))
		}
		if fate.GateWait > 0 && !strings.Contains(st.Airport, "for a gate at "+f.To) {
			t.Errorf("%s waits %d minutes for a gate, and the board says %q", st.Flight, fate.GateWait, st.Airport)
		}
		ready := f.DepMin + fate.DepDelay - fate.Hold - fate.DeIce
		if f.From == hub && ready > 1 && ready < 24*60 && fate.DeIce == 0 {
			t.Errorf("%s leaves %s in the snow and is not de-iced: %+v", st.Flight, hub, fate)
		}
		if on, _ := s.fate.DeIcing(f.From, ready); ready > 1 && on != (fate.DeIce > 0) {
			t.Errorf("%s is ready at %s at minute %d, where de-icing in force is %v: %+v", st.Flight, f.From, ready, on, fate)
		}
		if fate.DeIce == 0 {
			continue
		}
		iced++
		minutes += fate.DeIce
		if f.From != hub {
			t.Errorf("%s leaves %s, where nobody added snow, and is de-iced: %+v", st.Flight, f.From, fate)
		}
		if hubIced == 0 {
			held = f
		}
		hubIced++
		icings += fate.DeIced
		hubMinutes += fate.DeIce
		hubCost += int64(fate.DeIced) * dayplan.DeIceCost(f.Seats)
		if st.DeIceCost != int64(fate.DeIced)*dayplan.DeIceCost(f.Seats) || st.DeIceCost < 250000 || !strings.Contains(st.Delay, "the de-icing costs $") {
			t.Errorf("%s is de-iced %d times with %d seats, and the board has a cost of %d cents and says %q", st.Flight, fate.DeIced, f.Seats, st.DeIceCost, st.Delay)
		}
		if fate.DeIced > 1 {
			hubAgain++
		}
		if !strings.Contains(st.Delay, "de-icing") {
			t.Errorf("%s is de-iced in %d minutes, and the board says %q", st.Flight, fate.DeIce, st.Delay)
		}
		v, ok := w.Turn(cc, st.Flight, st.From)
		if !ok {
			t.Fatalf("no turnaround for %s", st.Flight)
		}
		var turn struct {
			DeIce int `json:"deice"`
		}
		b, _ := json.Marshal(v)
		json.Unmarshal(b, &turn) //nolint:errcheck
		if turn.DeIce != fate.DeIce {
			t.Errorf("%s: the turnaround has %d minutes of de-icing, and the plan has %d", st.Flight, turn.DeIce, fate.DeIce)
		}
	}
	if hubIced == 0 {
		t.Fatalf("no departure of %s from %s is de-iced: the test needs one", cc, hub)
	}
	// A flight that waits for a gate and goes to a remote stand. It is of
	// a wide-body aircraft.
	var first world.Flight
	for _, f := range s.Flights[cc] {
		if !s.fate.Of(f).Cancelled && s.fate.Gates(cc, f.To) > 0 && dayplan.GateSizeOf(f.Equipment, f.Seats) == dayplan.GateWide {
			first = f
			break
		}
	}
	if first.Number == "" {
		t.Fatalf("%s flies no wide-body aircraft to an airport where it has a gate: the test needs one", cc)
	}
	in := s.fate.TaxiIn(first)
	row := func() airline.FlightState {
		for _, st := range w.Flights(cc) {
			if st.Flight == first.Carrier+first.Number && st.From == first.From {
				return st
			}
		}
		t.Fatalf("the board has no row for %s", flightName(first))
		return airline.FlightState{}
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.GateWait = 7 })
	if st := row(); st.GateWait != 7 || st.RemoteStand || st.TaxiIn != in+7 || !strings.HasSuffix(st.Airport, "waits 7m for a gate at "+first.To) {
		t.Errorf("the board's row for a flight that waits 7 minutes for a gate: %+v", st)
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.Remote = true })
	if st := row(); st.GateWait != 7 || !st.RemoteStand || st.TaxiIn != in+7 || !strings.Contains(st.Airport, "waits 7m for a gate at "+first.To+", and goes to a remote stand") {
		t.Errorf("the board's row for a flight that waits 7 minutes for a gate and goes to a remote stand: %+v", st)
	}
	// The board has the bus of a remote stand and the seat's choice, and
	// the size of a gate.
	size := s.fate.Of(first).GateSize
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.Bus, pf.GateChoice, pf.GateSize = 15, dayplan.GateRemote, 0 })
	if st := row(); st.Bus != 15 || st.GateChoice != "remote" || st.Gate != "" || st.TaxiIn != in+7+15 || !strings.Contains(st.Airport, "and goes to a remote stand, 15m from the terminal by bus") {
		t.Errorf("the board's row for a flight at a remote stand with a bus: %+v", st)
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.Bus, pf.GateChoice, pf.GateSize = 0, "", dayplan.GateWide })
	if st := row(); st.Bus != 0 || st.GateChoice != "" || st.Gate != "wide" {
		t.Errorf("the board's row for a flight at a wide-body gate: %+v", st)
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.GateSize = size })
	// The operations centre counts the arrivals of wide-body aircraft that
	// wait, and the departures that the carrier's policy held. For its
	// picture 1 departure of the hub was held 5 minutes.
	// The board has the stand of a departure whose aircraft a tug took off
	// its gate at 1140.
	s.fate.Update(held, func(pf *dayplan.Flight) { pf.DeIceHold, pf.Stand, pf.TowAt = 5, 15, 700 })
	for _, st := range w.Flights(cc) {
		if st.Flight != held.Carrier+held.Number || st.From != held.From {
			continue
		}
		if st.DeIceHold != 5 || !strings.Contains(st.Delay, ", of them 5m held at the gate by your policy") {
			t.Errorf("the board's row for a departure that its carrier held 5 minutes: %+v", st)
		}
		if st.Stand != 15 || st.TowAt != "1140" || !strings.Contains(st.Delay, "leaves from a remote stand 15m: a tug has its aircraft off the gate at 1140") {
			t.Errorf("the board's row for a departure that leaves from a remote stand: %+v", st)
		}
	}
	s.fate.Update(held, func(pf *dayplan.Flight) { pf.Stand, pf.TowAt = 0, 0 })
	wideWaits, wideMin, wideAt, wideAtMin := 0, 0, 0, 0
	for _, f := range s.Flights[cc] {
		if a := s.fate.Of(f); !a.Cancelled && a.GateWait > 0 && dayplan.GateSizeOf(f.Equipment, f.Seats) == dayplan.GateWide {
			wideWaits++
			wideMin += a.GateWait
			if f.To == first.To {
				wideAt++
				wideAtMin += a.GateWait
			}
		}
	}
	v, ok := w.NOC(cc)
	s.fate.Update(held, func(pf *dayplan.Flight) { pf.DeIceHold = 0 })
	if !ok {
		t.Fatal("no operations centre")
	}
	var noc struct {
		Policy string `json:"deice_policy"`
		Day    struct {
			GateWaits    int   `json:"gate_waits"`
			GateWaitMin  int   `json:"gate_wait_min"`
			RemoteStands int   `json:"remote_stands"`
			DeIced       int   `json:"deiced"`
			DeIceMin     int   `json:"deice_min"`
			WideWaits    int   `json:"gate_waits_wide"`
			WideWaitMin  int   `json:"gate_wait_min_wide"`
			DeIcings     int   `json:"deicings"`
			DeIceCost    int64 `json:"deice_cost"`
			DeIceHeld    int   `json:"deice_held"`
		} `json:"day"`
		Gates   []gateSignal    `json:"gates"`
		DeIcing []deiceSignal   `json:"deicing"`
		Weather []weatherSignal `json:"weather"`
	}
	b, _ := json.Marshal(v)
	if err := json.Unmarshal(b, &noc); err != nil {
		t.Fatal(err)
	}
	// A flight that is cancelled is in no count of the operations centre:
	// the flight that waits for a gate, and the first that is de-iced.
	var one world.Flight
	for _, f := range s.Flights[cc] {
		if a := s.fate.Of(f); !a.Cancelled && a.DeIce > 0 && dayplan.Key(f) != dayplan.Key(first) {
			one = f
			break
		}
	}
	lost := s.fate.Of(one).DeIce
	for _, f := range []world.Flight{first, one} {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	if v, ok := w.NOC(cc); ok {
		var less struct {
			Day struct {
				GateWaits int `json:"gate_waits"`
				DeIced    int `json:"deiced"`
				DeIceMin  int `json:"deice_min"`
			} `json:"day"`
		}
		b, _ := json.Marshal(v)
		json.Unmarshal(b, &less) //nolint:errcheck
		if less.Day.GateWaits != noc.Day.GateWaits-1 || less.Day.DeIced != noc.Day.DeIced-1 || less.Day.DeIceMin != noc.Day.DeIceMin-lost {
			t.Errorf("with 2 flights cancelled the operations centre counts %+v, and it counted %+v", less.Day, noc.Day)
		}
	}
	for _, f := range []world.Flight{first, one} {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = false, "", "" })
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.GateWait, pf.Remote = 0, false })
	// The desk's forecast has the kind of a system that has not begun.
	snowy := false
	for _, e := range s.forecast(cc, 0, &nocpkg.Model{}).Events {
		snowy = snowy || e.Wx == dayplan.KindSnow
	}
	if !snowy {
		t.Errorf("the desk's forecast has no system of snow")
	}
	if noc.Day.DeIced != iced || noc.Day.DeIceMin != minutes {
		t.Errorf("the operations centre counts %d departures de-iced in %d minutes; the plan has %d in %d", noc.Day.DeIced, noc.Day.DeIceMin, iced, minutes)
	}
	normal, _ := s.fate.RunwayRate(hub, 1)
	if noc.Policy != deiceAgain || noc.Day.DeIcings != icings || noc.Day.DeIceCost != hubCost || noc.Day.DeIceHeld != 1 {
		t.Errorf("the operations centre has the policy %q, %d de-icings for %d cents and %d departures held; want again, %d for %d and 1", noc.Policy, noc.Day.DeIcings, noc.Day.DeIceCost, noc.Day.DeIceHeld, icings, hubCost)
	}
	if wideWaits < 1 || noc.Day.WideWaits != wideWaits || noc.Day.WideWaitMin != wideMin {
		t.Errorf("the operations centre counts %d arrivals of wide-body aircraft that wait %d minutes; the plan has %d and %d", noc.Day.WideWaits, noc.Day.WideWaitMin, wideWaits, wideMin)
	}
	if want := (deiceSignal{Airport: hub, Rate: normal / 2, InForce: true, Flights: hubIced, Minutes: hubMinutes, Again: hubAgain, Cost: hubCost, Held: 1}); len(noc.DeIcing) != 1 || noc.DeIcing[0] != want {
		t.Errorf("the hub is the 1 airport with de-icing, %+v: %+v", want, noc.DeIcing)
	}
	if noc.Day.GateWaits < 1 || noc.Day.GateWaitMin < 7 || noc.Day.RemoteStands < 1 {
		t.Errorf("the operations centre counts %d arrivals that wait %d minutes for a gate, and %d at a remote stand", noc.Day.GateWaits, noc.Day.GateWaitMin, noc.Day.RemoteStands)
	}
	found := false
	for _, g := range noc.Gates {
		if g.Airport != first.To {
			continue
		}
		found = true
		if narrow, wide := s.fate.GatesBySize(cc, first.To); g.Narrow != narrow || g.Wide != wide || g.Narrow+g.Wide != g.Gates || g.WideFlights != wideAt || g.WideMinutes != wideAtMin || wideAt < 1 {
			t.Errorf("the gates of %s at %s by size: %+v; the plan has %d and %d, and %d arrivals of wide-body aircraft wait %d minutes there", cc, first.To, g, narrow, wide, wideAt, wideAtMin)
		}
		if g.Gates != s.fate.Gates(cc, first.To) || g.Gates < 2 || g.Flights < 1 || g.Minutes < 7 || g.Longest < 7 || g.Remote < 1 {
			t.Errorf("the gates of %s at %s: %+v, and the plan has %d gates", cc, first.To, g, s.fate.Gates(cc, first.To))
		}
	}
	if !found {
		t.Errorf("the operations centre has no line for the gates of %s: %+v", first.To, noc.Gates)
	}
	snow := false
	for _, sig := range noc.Weather {
		if sig.Kind == dayplan.KindSnow && strings.Contains(" "+strings.Join(sig.DeIcing, " ")+" ", " "+hub+" ") {
			snow = true
		}
	}
	if !snow {
		t.Errorf("the operations centre has no system of snow with de-icing at %s: %+v", hub, noc.Weather)
	}
}

// A world that stops and starts again has its gates and its de-icing.
// The first carrier has the policy to hold its departures at the gate
// before a de-icing, and the second world has that policy. Snow is added
// over the hub of the first carrier for the whole day. The
// keeper writes the day with the de-icing, and the world is stopped. The
// second world starts at the same minute from the files. Each flight has
// the fate that it had, with its de-icing and its wait for a gate, the
// system is of snow, and the airports worked again change nothing.
func TestAWorldThatStopsAndStartsAgainHasItsGatesAndItsDeIcing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	m := smallWorld(t)
	boot := func(at float64) *Sim {
		s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep", DecisionWindow: time.Minute, clockAt: &at})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	const now = 60
	s := boot(now)
	s.clock.Sync(time.Now(), now, 0)
	first := s.Manifest.Carriers[0].Designator
	hub := s.carriers[first].Hub
	s.fate.SetDeIceHold(first, true)
	if _, err := s.applyInject(ctx, nocEvent{Kind: "weather", Airport: hub, Start: now + 1, Duration: 24*60 - now - 1, Factor: 0.99, Wx: "snow"}); err != nil {
		t.Fatal(err)
	}
	_, _, sum := s.fate.Picture()
	if sum.DeIced == 0 {
		t.Fatalf("no departure is de-iced in the snow at %s: %+v", hub, sum)
	}
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, st, err := readDayFile(path + ".day"); err == nil && st.Plan.Summary.DeIced == sum.DeIced && len(st.Plan.DeIceHold) == 1 {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("the keeper did not write the day with the de-icing")
		}
	}
	before := pictureOf(s, now)
	s.Stop()
	s2 := boot(now)
	defer s2.Stop()
	if s2.day.did != "the saved day continues" {
		t.Fatalf("the second world: %s", s2.day.did)
	}
	after := pictureOf(s2, now)
	if !reflect.DeepEqual(before.Fates, after.Fates) || before.Summary != after.Summary {
		for k, a := range before.Fates {
			if b := after.Fates[k]; !reflect.DeepEqual(a, b) {
				t.Errorf("%s was %+v and is %+v", k, a, b)
			}
		}
		t.Fatalf("the day after the restart is not the day before the stop: %+v and %+v", before.Summary, after.Summary)
	}
	if after.Summary.DeIced != sum.DeIced || after.Summary.DeIceMin != sum.DeIceMin || after.Summary.GateWaits != sum.GateWaits {
		t.Errorf("the second world counts %+v, and the first counted %+v", after.Summary, sum)
	}
	cells, _, _ := s2.fate.Picture()
	if c := cells[len(cells)-1]; c.Kind != dayplan.KindSnow {
		t.Errorf("the system of the second world is of the kind %q, want snow", c.Kind)
	}
	if on, _ := s2.fate.DeIcing(hub, 600); !on {
		t.Errorf("de-icing is not in force at %s in the second world", hub)
	}
	if !s2.fate.DeIceHold(first) || s2.deicePolicy(first) != deiceHold {
		t.Errorf("the second world does not have the policy of %s for its de-icing", first)
	}
	s2.fate.Update(s2.Manifest.Flights[0], func(*dayplan.Flight) {})
	if changed := s2.fate.Surface(s2.Manifest, now); len(changed) != 0 {
		t.Errorf("the airports of the second world worked again changed %d flights", len(changed))
	}
}
