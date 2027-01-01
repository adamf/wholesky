package dayplan

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// restartWorld is the world of the restart test: 2 carriers.
//
// UA has its hub at Chicago and 5 aircraft. N1, N2 and N3 are the lines of
// twoLines. N6 flies UA41 BOS-ORD 0800-1000 and UA42 ORD-DEN 1100-1300. N7
// flies UA51 DEN-ORD 0900-1100 and UA52 ORD-DEN 1400-1600.
//
// DL has its hub at Los Angeles. M1 flies the line of the tests as DL1 to
// DL5, and M4 flies DL40 LAX-ORD, which leaves at 0200 on the next morning
// and lands at 0600.
func restartWorld() *world.Manifest {
	m := twoLines()
	// The test has Denver in Canada: a slot that is given back there stays
	// with its carrier (ModeGDP), and the stop holds each departure to it.
	// A stop of the command centre of the United States holds the
	// departures of its scope, and has its own tests in flow_test.go.
	m.Airports = []world.Airport{{IATA: "DEN", Country: "Canada"}}
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "DL", Hub: "LAX"})
	leg := func(carrier, n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: carrier, Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
	}
	m.Flights = append(m.Flights,
		leg("UA", "0041", "BOS", "ORD", 8*60, 10*60, "N6"),
		leg("UA", "0042", "ORD", "DEN", 11*60, 13*60, "N6"),
		leg("UA", "0051", "DEN", "ORD", 9*60, 11*60, "N7"),
		leg("UA", "0052", "ORD", "DEN", 14*60, 16*60, "N7"))
	for _, f := range lineOfFive().Flights {
		f.Carrier, f.Tail = "DL", "M1"
		m.Flights = append(m.Flights, f)
	}
	m.Flights = append(m.Flights, leg("DL", "0040", "LAX", "ORD", 26*60, 30*60, "M4"))
	return m
}

// restartDelays is the carriers' own delays on the day of the restart
// test. DL4 leaves 7 hours late. UA31 leaves 30 minutes late and makes up
// 8 in the air.
func restartDelays(f world.Flight, _ time.Time) (int, int) {
	switch f.Carrier + f.Number {
	case "DL0004":
		return 420, 420
	case "UA0031":
		return 30, 22
	}
	return 0, 0
}

// flightOf finds a flight of a manifest by its carrier and number.
func flightOf(t *testing.T, m *world.Manifest, name string) world.Flight {
	t.Helper()
	for _, f := range m.Flights {
		if f.Carrier+f.Number == name {
			return f
		}
	}
	t.Fatalf("the manifest has no %s", name)
	return world.Flight{}
}

// restartNow is the minute at which the world of the restart test stops:
// 1310.
const restartNow = 13*60 + 10

// restartDay builds the day of the restart test and changes it as a day
// is changed. Each change is one that another test of this package works
// out by hand, on a line of its own.
//
//   - The night left N6 at Chicago, and its line begins at Boston. At 0000
//     operations ask for a ferry. Chicago is the hub, and reserve pilots
//     fly it: ferry 9001, off at 0130, in at 0330
//     (TestAFerryFromACrewBaseFliesWithReservePilots).
//   - The world flies UA21 at 0500.
//   - At 0600 a seat cancels UA1, and the world hears it. At 0630
//     operations swap N1 with N2 and ferry N1 to Boston: ferry 9002, off
//     at 0715, in at 0915, with the crew of UA1. N2 flies UA2 to UA5 and
//     N1 flies UA22, all on time (TestASwapAndAFerryRecoverALine).
//   - DL5 is cancelled for crew at Chicago: DL4 comes in 7 hours late.
//     A reserve from Los Angeles rides DL40 and DL5 leaves 450 minutes
//     late (TestAPositionedCrewTakesTheLeg).
//   - At 1000 a ground stop holds the departures to Denver that are due
//     from 1030 to 1500. Denver takes 1 arrival an hour. UA42, due at
//     1100, leaves when the stop ends at 1500: 240 minutes late, with a
//     take-off time of 1515. UA52, due at 1400, has the next slot at
//     1600. A weather cell over Seattle, where no flight lands, is added
//     with it.
//   - At 1140 UA42 reports ready.
//   - At 1230 a seat cancels UA52, and the world hears it: its slot goes
//     back, and no flight behind it can take it. The slot stays open.
//     N7 stays at Chicago, and its line begins at Denver.
func restartDay(t *testing.T, m *world.Manifest, day time.Time) *Plan {
	t.Helper()
	p := BuildWith(m, day, restartDelays, Options{Calm: true, NoAirports: true, Starts: map[string]string{"UA/N6": "ORD"}})
	fl := func(name string) world.Flight { return flightOf(t, m, name) }
	if pos, _ := p.Position(m, fl("DL0005"), "LAX", fl("DL0040"), -1); !pos.Used {
		t.Fatalf("the positioning for DL5: %+v", pos)
	}
	if fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N6", From: "ORD", To: "BOS", Dep: FerryNotice, Block: 120, Before: Key(fl("UA0041"))}, 0); fe.Failed != "" {
		t.Fatalf("the ferry of N6: %+v", fe)
	}
	if !p.Depart(fl("UA0021"), 5*60) {
		t.Fatal("the plan did not let UA21 leave at 0500")
	}
	p.Update(fl("UA0001"), cancelByOperations)
	p.Replan(m, "UA", "N1", 6*60)
	p.Release(m, fl("UA0001"), 6*60)
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+30); err != nil {
		t.Fatal(err)
	}
	if fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 7*60 + 15, Block: 120, Before: Key(fl("UA0022"))}, 6*60+30); fe.Failed != "" {
		t.Fatalf("the ferry of N1: %+v", fe)
	}
	p.Inject(m, []Cell{{Name: "SEAX", RadiusKM: 1, Start: 10 * 60, End: 12 * 60, Factor: 0.5, Airports: []string{"SEA"}}},
		[]GroundStop{{Airport: "DEN", Start: 10*60 + 30, End: 15 * 60}}, 10*60)
	p.Ready(m, fl("UA0042"), 11*60+40)
	p.Update(fl("UA0052"), cancelByOperations)
	p.Release(m, fl("UA0052"), 12*60+30)
	p.Replan(m, "UA", "N7", 12*60+30)
	return p
}

// lines is each line of a manifest, once, in the order of the schedule.
func linesOf(m *world.Manifest) [][2]string {
	seen := map[string]bool{}
	var out [][2]string
	for _, f := range m.Flights {
		if k := lineKey(f.Carrier, f.Tail); !seen[k] {
			seen[k] = true
			out = append(out, [2]string{f.Carrier, f.Tail})
		}
	}
	return out
}

// checkRestartDay holds a plan to the day of the restart test, as the
// comment of restartDay works it out.
func checkRestartDay(t *testing.T, who string, m *world.Manifest, p *Plan) {
	t.Helper()
	fl := func(name string) world.Flight { return flightOf(t, m, name) }
	of := func(name string) Flight { return p.Of(fl(name)) }
	for _, n := range []string{"UA0001", "UA0052"} {
		if a := of(n); !a.Cancelled || a.Reason != "cancelled by operations" || a.Code != "A" {
			t.Errorf("%s: %s was cancelled by a seat: %+v", who, n, a)
		}
	}
	// UA2 has N2 after the swap, and its crew comes off the ferry of N1 at
	// 0915: with the 40 minutes of a connection it leaves at 0955, 5
	// minutes late (TestASwapAndAFerryRecoverALine).
	if a := of("UA0002"); a.Cancelled || a.DepDelay != 5 || a.LateCrew != 5 || a.Reserve {
		t.Errorf("%s: UA0002 waits 5 minutes for its own crew: %+v", who, a)
	}
	for _, n := range []string{"UA0003", "UA0004", "UA0005", "UA0022", "UA0041", "UA0051", "DL0001", "DL0002", "DL0003", "DL0040"} {
		if a := of(n); a.Cancelled || a.DepDelay != 0 || a.Reserve {
			t.Errorf("%s: %s flies on time with its own crew: %+v", who, n, a)
		}
	}
	if a := of("UA0021"); !a.Left || a.Cancelled {
		t.Errorf("%s: the world flew UA21: %+v", who, a)
	}
	if a := of("UA0031"); a.DepDelay != 30 || a.ArrDelay != 22 || a.Recover != 8 {
		t.Errorf("%s: UA31 leaves 30 minutes late and lands 22 late: %+v", who, a)
	}
	if a := of("UA0042"); a.Cancelled || a.DepDelay != 240 || a.ArrDelay != 240 || a.ATFM != 240 || a.CTOT != 15*60+28 || a.Regulation != "DENGS26" || a.Cause == nil {
		t.Errorf("%s: UA42 is held 240 minutes by the ground stop: %+v", who, a)
	}
	if a := of("DL0004"); a.Cancelled || a.DepDelay != 420 || a.Own != 420 {
		t.Errorf("%s: DL4 leaves 7 hours late: %+v", who, a)
	}
	if a := of("DL0005"); a.Cancelled || !a.Reserve || a.DepDelay != 450 || a.ArrDelay != 450 || a.LateAircraft != 390 {
		t.Errorf("%s: DL5 leaves 450 minutes late with the positioned crew: %+v", who, a)
	}
	for name, tail := range map[string]string{"UA0001": "N1", "UA0002": "N2", "UA0003": "N2", "UA0005": "N2", "UA0021": "N2", "UA0022": "N1", "UA0041": "N6"} {
		if got := p.Aircraft(fl(name)); got != tail {
			t.Errorf("%s: %s is flown by %s, want %s", who, name, got, tail)
		}
	}
	fe := p.Ferries("UA")
	if len(fe) != 2 || fe[0].Number != "9001" || fe[0].Aircraft != "N6" || fe[0].Out != 90 || fe[0].In != 210 || !fe[0].Reserve ||
		fe[1].Number != "9002" || fe[1].Aircraft != "N1" || fe[1].Out != 7*60+15 || fe[1].In != 9*60+15 || fe[1].Reserve {
		t.Errorf("%s: the ferries: %+v", who, fe)
	}
	if pos, ok := p.Positioned(fl("DL0005")); !ok || !pos.Used || pos.Base != "LAX" || pos.Arrives != 30*60 || pos.On.Number != "0040" {
		t.Errorf("%s: the crew positioned for DL5: %+v, %v", who, pos, ok)
	}
	if got := p.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N6": "ORD"}) {
		t.Errorf("%s: the aircraft that began the day out of place: %v", who, got)
	}
	if got := p.Left(); !reflect.DeepEqual(got, map[string]string{"UA/N7": "ORD"}) {
		t.Errorf("%s: the day leaves %v, want N7 at ORD", who, got)
	}
	if got, want := p.Strays(m, "UA"), []Stray{{Tail: "N7", At: "ORD", Line: "N7", Begins: "DEN"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%s: the aircraft out of place are %+v, want %+v", who, got, want)
	}
	// Where each aircraft is at 1310. N1 is at Boston after its ferry, with
	// UA22 to come. N2 left Chicago as UA3 at 1300 and lands at Los Angeles
	// at 1700. N3 landed at Denver at 1022. N6 landed at Chicago at 1000
	// and waits for its slot. N7 landed at Chicago at 1100 and has no more
	// legs. M1 left Chicago as DL3 at 1300, and M4 has not flown.
	type where struct {
		at       string
		since    int
		airborne bool
		next     int
		idle     int
	}
	want := map[string]where{
		"N1": {"BOS", 9*60 + 15, false, 1, -1},
		"N2": {"LAX", 17 * 60, true, 2, -1},
		"N3": {"DEN", 10*60 + 22, false, 0, 10*60 + 22},
		"N6": {"ORD", 10 * 60, false, 1, -1},
		"N7": {"ORD", 11 * 60, false, 0, 11 * 60},
		"M1": {"LAX", 17 * 60, true, 2, -1},
		"M4": {"LAX", -1, false, 1, -1},
	}
	seen := 0
	for _, carrier := range []string{"UA", "DL"} {
		for _, tl := range p.Fleet(m, carrier, restartNow) {
			seen++
			if got := (where{tl.At, tl.Since, tl.Airborne, len(tl.Next), tl.Idle}); got != want[tl.Tail] || len(tl.Stranded) != 0 {
				t.Errorf("%s: %s at 1310 is %+v with %d legs stranded, want %+v and none", who, tl.Tail, got, len(tl.Stranded), want[tl.Tail])
			}
		}
	}
	if seen != len(want) {
		t.Errorf("%s: the lists have %d aircraft, want %d", who, seen, len(want))
	}
	_, regs, sum := p.Picture()
	if sum.Cancelled != 2 || sum.Reserves != 1 || sum.Cells != 1 || sum.Slotted != 1 || sum.SlotDelayMin != 240 {
		t.Errorf("%s: the summary: %+v, want 2 cancelled, 1 reserve, 1 cell, and 1 flight held 240 minutes", who, sum)
	}
	if len(regs) != 1 || regs[0].Name != "DENGS26" || regs[0].Flights != 1 || regs[0].DelayMin != 240 || regs[0].Mode != ModeGDP {
		t.Fatalf("%s: the regulations: %+v", who, regs)
	}
	// The slot that UA52 gave back is slot 1, at 1600, and it is open.
	if b := regs[0].book; b == nil || !reflect.DeepEqual(b.open, []int{1}) || b.owner[1] != "UA" || len(b.flights) != 2 {
		t.Errorf("%s: the slot list of the ground stop: %+v", who, b)
	}
	if got := p.Slots(fl("UA0042")); len(got) != 1 || got[0].At != 15*60 || got[0].Wait != 240 || got[0].Owner != "UA" {
		t.Errorf("%s: the slot of UA42: %+v", who, got)
	}
}

// throughAFile is a state as it comes back from a file: written with gob,
// as the world writes it, and read again. Only the exported parts of a
// state are in a file.
func throughAFile(t *testing.T, st PlanState) PlanState {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatalf("the state was not written: %v", err)
	}
	var out PlanState
	if err := gob.NewDecoder(&buf).Decode(&out); err != nil {
		t.Fatalf("the state was not read: %v", err)
	}
	return out
}

// empty says a map or a list has nothing in it, nil or not.
func empty(v any) bool {
	r := reflect.ValueOf(v)
	return !r.IsValid() || r.Len() == 0
}

// samePlan compares all that a plan keeps of a day, part by part.
func samePlan(t *testing.T, when string, a, b *Plan) {
	t.Helper()
	parts := []struct {
		name string
		a, b any
	}{
		{"the fates", a.Flights, b.Flights},
		{"the cancellations heard", a.released, b.released},
		{"the flights ready", a.ready, b.ready},
		{"the weather", a.Weather, b.Weather},
		{"the swapped legs", a.ac, b.ac},
		{"the lines of the swapped legs", a.acLine, b.acLine},
		{"the ferries", a.ferries, b.ferries},
		{"the crews positioned", a.posn, b.posn},
		{"where the aircraft began the day", a.starts, b.starts},
		{"where the day leaves the aircraft", a.left, b.left},
	}
	for _, x := range parts {
		if !reflect.DeepEqual(x.a, x.b) && !(empty(x.a) && empty(x.b)) {
			t.Errorf("%s: %s are not the same:\n%+v\n%+v", when, x.name, x.a, x.b)
		}
	}
	if a.Summary != b.Summary {
		t.Errorf("%s: the summary is %+v and %+v", when, a.Summary, b.Summary)
	}
	if len(a.Regulations) != len(b.Regulations) {
		t.Fatalf("%s: %d regulations and %d", when, len(a.Regulations), len(b.Regulations))
	}
	for i := range a.Regulations {
		ra, rb := a.Regulations[i], b.Regulations[i]
		sameBook(t, when+": the slot list of "+ra.Name, ra.book, rb.book)
		ra.book, rb.book = nil, nil
		if !reflect.DeepEqual(ra, rb) {
			t.Errorf("%s: the regulation is %+v and %+v", when, ra, rb)
		}
	}
	if a.ferrySeq != b.ferrySeq || a.dutiesCut != b.dutiesCut {
		t.Errorf("%s: ferries numbered to %d and %d, duties cut %d and %d", when, a.ferrySeq, b.ferrySeq, a.dutiesCut, b.dutiesCut)
	}
}

// sameBook compares 2 slot lists, part by part.
func sameBook(t *testing.T, when string, a, b *slotBook) {
	t.Helper()
	if a == nil || b == nil {
		if a != b {
			t.Errorf("%s: one plan has it and the other has none", when)
		}
		return
	}
	parts := []struct {
		name string
		a, b any
	}{
		{"the flights held", a.flights, b.flights},
		{"the slot of each flight", a.slot, b.slot},
		{"the flight in each slot", a.taken, b.taken},
		{"the owner of each slot", a.owner, b.owner},
		{"the wait of each flight", a.delay, b.delay},
		{"the flights that had left", a.frozen, b.frozen},
		{"the slots given back", a.open, b.open},
	}
	for _, x := range parts {
		if !reflect.DeepEqual(x.a, x.b) && !(empty(x.a) && empty(x.b)) {
			t.Errorf("%s: %s are not the same:\n%+v\n%+v", when, x.name, x.a, x.b)
		}
	}
	if a.start != b.start || a.iv != b.iv || a.depart != b.depart {
		t.Errorf("%s: the first slot is at %v and %v, the slots are %v and %v apart, of departures %v and %v", when, a.start, b.start, a.iv, b.iv, a.depart, b.depart)
	}
}

// A slot list comes back whole. The list is of arrivals from 1000, 1
// each 20 minutes. UA1 holds slot 0 and had left when the regulation
// began. UA2 holds slot 2 and waits 25 minutes. Slot 1 was given back by
// DL, which still owns it.
func TestASlotListComesBackWhole(t *testing.T) {
	m := lineOfFive()
	one, two := m.Flights[0], m.Flights[1]
	b := newSlotBook(600, 20, false)
	b.flights = map[string]world.Flight{Key(one): one, Key(two): two}
	b.slot = map[string]int{Key(one): 0, Key(two): 2}
	b.taken = map[int]string{0: Key(one), 2: Key(two)}
	b.owner = map[int]string{0: "UA", 1: "DL", 2: "UA"}
	b.delay = map[string]int{Key(two): 25}
	b.frozen = map[string]bool{Key(one): true}
	b.open = []int{1}
	byKey := map[string]world.Flight{Key(one): one, Key(two): two}
	got := b.state().book(byKey)
	sameBook(t, "the list that came back", b, got)
	if got.timeOf(2) != 640 || got.depart {
		t.Errorf("slot 2 of the list that came back is at %v, of departures %v, want 640 and arrivals", got.timeOf(2), got.depart)
	}
	dep := newSlotBook(900, 60, true)
	if !dep.state().book(byKey).depart {
		t.Error("a list of departures came back as a list of arrivals")
	}
	// A recorded regulation has no list, before and after.
	var none *slotBook
	if none.state().book(byKey) != nil {
		t.Error("a regulation with no slot list came back with one")
	}
}

// A plan that is saved and put back on a plan built from the schedule is
// the plan that was saved. The day has every kind of change in it: see
// restartDay, which works each out. The world stops at 1310.
//
// The plan that is built from the schedule knows none of it: UA1 flies,
// N6 is at Boston and no ferry is in it. With the state back on it, every
// flight has the fate it had, each aircraft is where it was, the day
// leaves N7 at Chicago, and the slot list of the ground stop has UA42 in
// its first slot. Each line worked again at 1310 changes nothing.
//
// Then the day goes on, on the plan that ran and on the plan that was
// restored. A seat cancels UA4 at 1320. N2 flies UA3 to Los Angeles and
// stays there, and UA5 from Chicago has no aircraft. The next ferry has
// the number 9003 on both.
func TestARestoredPlanIsThePlan(t *testing.T) {
	m := restartWorld()
	p := restartDay(t, m, testDay)
	// The day as it stands when the world stops: each line worked at 1310.
	for _, l := range linesOf(m) {
		p.Replan(m, l[0], l[1], restartNow)
	}
	checkRestartDay(t, "the plan that ran", m, p)

	st := throughAFile(t, p.Snapshot(m))
	got := BuildWith(m, testDay, restartDelays, Options{Calm: true, NoAirports: true})
	if a := got.Of(flightOf(t, m, "UA0001")); a.Cancelled || len(got.Ferries("UA")) != 0 {
		t.Fatalf("the plan from the schedule already has the day's changes: UA1 %+v", a)
	}
	if err := got.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	checkRestartDay(t, "the restored plan", m, got)
	samePlan(t, "after the restart", p, got)
	for _, f := range m.Flights {
		if a, b := p.Of(f), got.Of(f); !reflect.DeepEqual(a, b) {
			t.Errorf("%s%s was %+v and is restored as %+v", f.Carrier, f.Number, a, b)
		}
	}
	for _, carrier := range []string{"UA", "DL"} {
		if a, b := p.Fleet(m, carrier, restartNow), got.Fleet(m, carrier, restartNow); !reflect.DeepEqual(a, b) {
			t.Errorf("the aircraft of %s were %+v and are restored as %+v", carrier, a, b)
		}
	}

	// Each line worked again is as it was.
	for _, l := range linesOf(m) {
		for _, g := range got.Replan(m, l[0], l[1], restartNow) {
			t.Errorf("the restored line of %s was worked again with nothing changed, and %s%s is now %+v", l[1], g.Carrier, g.Number, got.Of(g))
		}
	}
	checkRestartDay(t, "the restored plan worked again", m, got)
	samePlan(t, "after every line was worked again", p, got)

	// The day goes on in the same way on both.
	four, five := flightOf(t, m, "UA0004"), flightOf(t, m, "UA0005")
	for _, q := range []*Plan{p, got} {
		q.Update(four, cancelByOperations)
		q.Replan(m, "UA", "N1", 13*60+20)
		if a := q.Of(five); a.Reason != "no aircraft: N2 is at LAX" {
			t.Errorf("UA5 after UA4 was cancelled at 1320: %+v", a)
		}
		fe, _ := q.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N7", From: "ORD", To: "DEN", Dep: 14 * 60, Block: 120}, 13*60+20)
		if fe.Failed != "" || fe.Number != "9003" || fe.Out != 14*60 {
			t.Errorf("the third ferry of the day: %+v", fe)
		}
	}
	samePlan(t, "after the day went on", p, got)
}

// A state goes back on a plan of the schedule that it is of, and on no
// other. UA1 at 0705 in place of 0700 is another schedule: Restore says
// so, and the plan stays as the schedule built it. A plan of the same
// schedule under another date takes the state: the state has minutes of
// the day in it and no date.
func TestAStateGoesBackOnlyOnItsSchedule(t *testing.T) {
	m := restartWorld()
	st := throughAFile(t, restartDay(t, m, testDay).Snapshot(m))

	other := restartWorld()
	other.Flights[0].DepMin += 5
	q := BuildWith(other, testDay, restartDelays, Options{Calm: true, NoAirports: true})
	if err := q.Restore(other, st); err == nil {
		t.Error("a state went back on a plan of another schedule")
	}
	if a := q.Of(other.Flights[0]); a.Cancelled || len(q.Ferries("UA")) != 0 {
		t.Errorf("the plan of the other schedule changed: UA1 %+v, %d ferries", a, len(q.Ferries("UA")))
	}

	next := BuildWith(m, testDay.AddDate(0, 0, 1), restartDelays, Options{Calm: true, NoAirports: true})
	if err := next.Restore(m, st); err != nil {
		t.Fatalf("the state did not go back on a plan of the next date: %v", err)
	}
	for _, l := range linesOf(m) {
		next.Replan(m, l[0], l[1], restartNow)
	}
	checkRestartDay(t, "the plan restored under the next date", m, next)
}

// The day that begins when a world starts again on a changed schedule has
// each aircraft where the day before left it. The day before left N1 at
// Los Angeles. The new schedule has UA1 at 0705, so the state of the day
// before does not go back on it. N1 still begins at Los Angeles: UA1, UA2
// and UA3 have no aircraft, and UA4 and UA5 fly. An aircraft that the new
// schedule does not have is passed over.
func TestADayOnAChangedScheduleBeginsWhereTheAircraftAre(t *testing.T) {
	m := lineOfFive()
	m.Flights[0].DepMin += 5
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.RebuildFrom(m, onTime, map[string]string{"UA/N1": "LAX", "UA/N9": "SEA"}, nil)
	if got := p.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": "LAX"}) {
		t.Errorf("the aircraft begin the day at %v, want N1 at LAX and no N9", got)
	}
	got := fates(p, m)
	for _, n := range []string{"1", "2", "3"} {
		if a := got[n]; a.Reason != "no aircraft: N1 is at LAX" {
			t.Errorf("UA%s with N1 at Los Angeles: %+v", n, a)
		}
	}
	for _, n := range []string{"4", "5"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 {
			t.Errorf("UA%s flies from where N1 is: %+v", n, a)
		}
	}
}
