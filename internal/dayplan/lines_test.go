package dayplan

import (
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// The line of the tests: 1 aircraft, 5 legs, out of Chicago.
//
//	UA1 ORD-BOS 0700-0900
//	UA2 BOS-ORD 0950-1200
//	UA3 ORD-LAX 1300-1700
//	UA4 LAX-ORD 1800-2200
//	UA5 ORD-BOS 2300-0100
//
// The schedule cuts it into 2 duties: UA1 to UA3 with a report at 0600,
// and UA4 and UA5 with a report at 1700.
func lineOfFive() *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 50, ArrMin: 12 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0003", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0004", From: "LAX", To: "ORD", DepMin: 18 * 60, ArrMin: 22 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0005", From: "ORD", To: "BOS", DepMin: 23 * 60, ArrMin: 25 * 60, Tail: "N1", Equipment: "738"},
	}}
}

var testDay = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

func onTime(world.Flight, time.Time) (int, int) { return 0, 0 }

// fates reads the fate of each flight of a manifest, by its number.
func fates(p *Plan, m *world.Manifest) map[string]Flight {
	out := map[string]Flight{}
	for _, f := range m.Flights {
		out[strings.TrimLeft(f.Number, "0")] = p.Of(f)
	}
	return out
}

// A cancelled flight's aircraft stays where it is. Until 23 December 2026
// the plan flew every later leg of the aircraft on time, from airports
// where the aircraft was not.
//
// UA2 is cancelled, and the aircraft is at Boston. UA3 and UA5 leave from
// Chicago and UA4 from Los Angeles: none has an aircraft. When UA1 is the
// leg cancelled, the aircraft is at Chicago: UA2 from Boston has none,
// and UA3 leaves Chicago on time with it.
func TestACancelledFlightsAircraftStaysWhereItIs(t *testing.T) {
	m := lineOfFive()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Cancel: map[string]string{Key(m.Flights[1]): "cancelled by operations"}})
	got := fates(p, m)
	if got["1"].Cancelled {
		t.Errorf("UA1 flew before the cancelled leg: %+v", got["1"])
	}
	for _, n := range []string{"3", "4", "5"} {
		if a := got[n]; !a.NoAircraft() || a.Code != "A" || a.Reason != "no aircraft: N1 is at BOS" {
			t.Errorf("UA%s has no aircraft, which is at BOS: %+v", n, a)
		}
	}
	if p.Summary.Cancelled != 4 {
		t.Errorf("%d flights cancelled, want UA2 and the 3 without an aircraft", p.Summary.Cancelled)
	}

	p = BuildWith(m, testDay, onTime, Options{Calm: true, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	got = fates(p, m)
	if a := got["2"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA2 leaves Boston and the aircraft is at ORD: %+v", a)
	}
	for _, n := range []string{"3", "4", "5"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 {
			t.Errorf("UA%s flies on time, the aircraft is where it begins: %+v", n, a)
		}
	}
	if p.Summary.Cancelled != 2 {
		t.Errorf("%d flights cancelled, want UA1 and UA2", p.Summary.Cancelled)
	}
}

// The record of a recorded day is trusted: where it cancels a leg and
// flies the aircraft's next one, and where a tail's legs do not join, the
// airline got the aircraft there. A cancellation that the day adds leaves
// the aircraft behind, on a recorded day as on any other.
func TestTheRecordsOwnGapsStrandNothing(t *testing.T) {
	flown := func() *world.Actual { return &world.Actual{} }
	m := &world.Manifest{Replay: &world.Replay{Source: "bts"}, Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		// The record cancels N1's first leg and flies its second.
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 420, ArrMin: 540, Tail: "N1", Actual: &world.Actual{Cancelled: true, CancelCode: "A"}},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 590, ArrMin: 720, Tail: "N1", Actual: flown()},
		// N2 lands at Boston, and its next leg in the record leaves Denver.
		{Carrier: "UA", Number: "0011", From: "ORD", To: "BOS", DepMin: 430, ArrMin: 550, Tail: "N2", Actual: flown()},
		{Carrier: "UA", Number: "0012", From: "DEN", To: "ORD", DepMin: 800, ArrMin: 930, Tail: "N2", Actual: flown()},
	}}
	p := Build(m, testDay, nil)
	got := fates(p, m)
	for _, n := range []string{"2", "11", "12"} {
		if got[n].Cancelled {
			t.Errorf("UA%s flew in the record and the plan cancels it: %+v", n, got[n])
		}
	}
	// A seat cancels UA11 before the day: N2 is at Chicago, and UA12
	// leaves Denver without it.
	p.Update(m.Flights[2], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	changed := p.Replan(m, "UA", "N2", -1)
	if a := p.Of(m.Flights[3]); a.Reason != "no aircraft: N2 is at ORD" {
		t.Errorf("UA12 after UA11 was cancelled: %+v", a)
	}
	if len(changed) != 1 || changed[0].Number != "0012" {
		t.Errorf("the legs reported as changed: %v", changed)
	}
}

// stubStaff is a roster that says what a test tells it to.
type stubStaff struct {
	sick            bool
	reserve, onBase bool
	// assigned is the number of each duty that the plan asked a crew for.
	assigned []int
	rewinds  int
	// checked is each duty that the plan asked the roster to check, and
	// flown each duty that the plan gave the roster for its record.
	checked []DutyRef
	flown   []DutyRef
	// sickID is a duty whose captain is sick. home is the 1 crew base,
	// which has reserves; with none named, every station is as onBase
	// says. pilots says reserve pilots answer for a ferry.
	sickID, home string
	pilots       bool
	// longest, when set, is the longest leg that a crew may fly: a duty
	// with a longer leg is over the limits.
	longest time.Duration
	// ferried is each ferry that the plan asked the roster for pilots for.
	ferried []DutyRef
}

func (s *stubStaff) Assign(d DutyRef) (bool, string) {
	s.assigned = append(s.assigned, d.N)
	return true, ""
}
func (s *stubStaff) Check(d DutyRef) crew.Verdict {
	s.checked = append(s.checked, d)
	return s.Could(d)
}

// Could is the verdict of Check, and the roster keeps nothing of it.
func (s *stubStaff) Could(d DutyRef) crew.Verdict {
	if s.sick || (s.sickID != "" && d.ID() == s.sickID) {
		return crew.Verdict{Reason: "captain UA-CA-00001 called in sick"}
	}
	for _, l := range d.Duty.Legs {
		if s.longest > 0 && l.Arrive.Sub(l.Depart) > s.longest {
			return crew.Verdict{Reason: "a leg of " + l.Arrive.Sub(l.Depart).String()}
		}
	}
	return crew.Verdict{Legal: true}
}
func (s *stubStaff) Reserve(_ DutyRef, station string) bool {
	return s.reserve || (s.home != "" && station == s.home)
}
func (s *stubStaff) Rewind(DutyRef, int)           { s.rewinds++ }
func (s *stubStaff) Position(DutyRef, string) bool { return s.onBase }
func (s *stubStaff) Base(_, _, station string) bool {
	if s.home != "" {
		return station == s.home
	}
	return s.onBase
}
func (s *stubStaff) BaseFor(string, string, string) string { return s.home }
func (s *stubStaff) Ferry(d DutyRef, _ string) bool {
	s.ferried = append(s.ferried, d)
	return s.reserve || s.pilots
}
func (s *stubStaff) Unassign(DutyRef) {}
func (s *stubStaff) Flown(d DutyRef)  { s.flown = append(s.flown, d) }

// What has left has left. At 1230 the captains call in sick, and nobody
// answers a callout. UA1 and UA2 have flown: they keep their fate, and
// the roster is not asked about them. UA3 is cancelled for crew. Until 23
// December 2026 the plan staffed the line again from its first leg, and
// the 2 flights that had landed became cancelled.
func TestWhatHasLeftKeepsItsFate(t *testing.T) {
	m := lineOfFive()
	staff := &stubStaff{}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Staff: staff})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("an on-time day to start: %+v", p.Summary)
	}
	staff.sick, staff.assigned = true, nil
	changed := p.Replan(m, "UA", "N1", 12*60+30)
	got := fates(p, m)
	for _, n := range []string{"1", "2"} {
		if got[n].Cancelled || got[n].DepDelay != 0 {
			t.Errorf("UA%s had landed, and the plan changed it: %+v", n, got[n])
		}
	}
	if a := got["3"]; !a.ForCrew() || !strings.Contains(a.Reason, "called in sick") {
		t.Errorf("UA3 leaves at 1300 with a sick captain and no reserve: %+v", a)
	}
	// The aircraft is at Chicago with the crew of the first duty. UA4
	// leaves Los Angeles without it. UA5 leaves Chicago, and its crew is at
	// Los Angeles.
	if a := got["4"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA4: %+v", a)
	}
	if a := got["5"]; a.Reason != "crew: the crew is at LAX" {
		t.Errorf("UA5: %+v", a)
	}
	if len(changed) != 3 {
		t.Errorf("%d legs reported as changed, want UA3, UA4 and UA5: %v", len(changed), changed)
	}
	// The first duty had begun, and the plan did not ask for a crew for
	// it again. The second had not, and the roster keeps the crew it has.
	if len(staff.assigned) != 1 || staff.assigned[0] != 2 {
		t.Errorf("the plan asked again for a crew for the duties %v, want only the second, which had not begun", staff.assigned)
	}
}

// A reserve crew's callout delays the legs after it. UA4 lands 7 hours
// late, at 0500. UA5 leaves the hub after its turn at 0530, 390 minutes
// late, and its crew is over the limits: a reserve flies it 90 minutes
// later, at 0700, and it lands at 0900. UA6 was due out of Boston at 0300.
// It leaves when the aircraft has turned, at 0930: 390 minutes late. Until
// 23 December 2026 the plan worked the aircraft before the crews, and had
// UA6 leave at 0800, an hour before its aircraft landed.
func TestAReservesCalloutDelaysTheLegsAfterIt(t *testing.T) {
	m := lineOfFive()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0006", From: "BOS", To: "ORD", DepMin: 27 * 60, ArrMin: 29 * 60, Tail: "N1", Equipment: "738"})
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0004" {
			return 420, 420
		}
		return 0, 0
	}
	p := BuildWith(m, testDay, late, Options{Calm: true})
	got := fates(p, m)
	if a := got["5"]; !a.Reserve || a.DepDelay != 480 || a.ArrDelay != 480 {
		t.Fatalf("UA5 with a reserve crew: %+v", a)
	}
	if a := got["6"]; a.Cancelled || a.LateAircraft != 390 || a.DepDelay != 390 {
		t.Errorf("UA6 waits for the aircraft that the reserve brought: %+v", a)
	}
}

// The schedule's own turn is the turn. The plan's least turn is 30
// minutes, and this schedule turns the aircraft at Boston in 20: it is
// taken to know its own ground operation. UA1 lands 10 minutes late, at
// 0910, and UA2 leaves 20 minutes after that, at 0930: 10 minutes late,
// and not 20.
func TestTheSchedulesOwnTurnIsTheTurn(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 8 * 60, ArrMin: 9 * 60, Tail: "N1"},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 9*60 + 20, ArrMin: 10*60 + 20, Tail: "N1"},
	}}
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0001" {
			return 10, 10
		}
		return 0, 0
	}
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if a := p.Of(m.Flights[1]); a.LateAircraft != 10 || a.DepDelay != 10 {
		t.Errorf("UA2 after a turn of 20 minutes: %+v", a)
	}
}

// The line and a second aircraft of the same type. N2 lands at Boston at
// 0700 and is due out of it at 1500.
func twoLines() *world.Manifest {
	m := lineOfFive()
	m.Flights = append(m.Flights,
		world.Flight{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0022", From: "BOS", To: "JFK", DepMin: 15 * 60, ArrMin: 16 * 60, Tail: "N2", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0031", From: "ORD", To: "DEN", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N3", Equipment: "320"})
	return m
}

// A swap and a ferry recover a line. At 0600 operations cancel UA1, and
// N1 stays at Chicago: UA2 has no aircraft at Boston.
//
// The swap at 0630 gives N2, which is at Boston, the legs of N1, and N1
// the leg of N2. The crews stay with their legs. UA2 now has an aircraft
// and no crew: its crew is at Chicago with N1. UA3, UA4 and UA5 were N1's
// and are N2's, and N2 does not leave Boston. UA22 is N1's, and N1 is not
// at Boston. The swap alone makes the day worse, and the plan says so.
//
// The ferry takes N1 to Boston with that crew: off at 0715, 2 hours, in at
// 0915. The crew comes off N1 and needs 40 minutes to N2 (CrewConnect): it
// is there at 0955, and UA2 leaves 5 minutes late for its crew. N2 flies
// UA3 on time, and N1 flies UA22 at 1500. Only UA1 does not fly. Until 31
// December 2026 a crew that came off a ferry was at another aircraft in
// no time, and UA2 left at 0950.
func TestASwapAndAFerryRecoverALine(t *testing.T) {
	m := twoLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	if a := p.Of(m.Flights[1]); a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("UA2 after UA1 was cancelled: %+v", a)
	}

	if _, err := p.Swap(m, "UA", "N1", "N3", 6*60+30); err == nil || !strings.Contains(err.Error(), "738") || !strings.Contains(err.Error(), "320") {
		t.Errorf("a swap of a 738 with a 320 must be refused with both types named: %v", err)
	}
	changed, err := p.Swap(m, "UA", "N1", "N2", 6*60+30)
	if err != nil {
		t.Fatal(err)
	}
	got := fates(p, m)
	if p.Aircraft(m.Flights[1]) != "N2" || p.Aircraft(m.Flights[2]) != "N2" || p.Aircraft(m.Flights[6]) != "N1" {
		t.Errorf("after the swap UA2 is flown by %s, UA3 by %s and UA22 by %s", p.Aircraft(m.Flights[1]), p.Aircraft(m.Flights[2]), p.Aircraft(m.Flights[6]))
	}
	if p.Aircraft(m.Flights[5]) != "N2" {
		t.Errorf("UA21 had left, and the swap gave it to %s", p.Aircraft(m.Flights[5]))
	}
	if a := got["2"]; a.Reason != "crew: the crew is at ORD" {
		t.Errorf("UA2 has N2 and no crew: %+v", a)
	}
	for _, n := range []string{"3", "4", "5"} {
		if a := got[n]; a.Reason != "no aircraft: N2 is at BOS" {
			t.Errorf("UA%s after the swap: %+v", n, a)
		}
	}
	if a := got["22"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA22 after the swap: %+v", a)
	}
	if len(changed) != 5 {
		t.Errorf("the swap changed %d legs, want UA2 (its reason), UA3, UA4, UA5 and UA22: %v", len(changed), changed)
	}

	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 7*60 + 15, Block: 120, Before: Key(m.Flights[6])}, 6*60+30)
	if fe.Failed != "" || fe.Out != 7*60+15 || fe.In != 9*60+15 || fe.Reserve {
		t.Fatalf("the ferry: %+v", fe)
	}
	got = fates(p, m)
	for _, n := range []string{"3", "4", "5", "22"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 {
			t.Errorf("UA%s flies on time after the swap and the ferry: %+v", n, a)
		}
	}
	if a := got["2"]; a.Cancelled || a.DepDelay != 5 || a.LateCrew != 5 || a.LateAircraft != 0 {
		t.Errorf("UA2 waits 5 minutes for its crew, which comes off the ferry: %+v", a)
	}
	if !got["1"].Cancelled || p.Summary.Cancelled != 1 {
		t.Errorf("only UA1 is cancelled: %+v, summary %+v", got["1"], p.Summary)
	}
	fleet := p.Fleet(m, "UA", 10*60)
	at := map[string]string{}
	for _, tl := range fleet {
		at[tl.Tail] = tl.At
	}
	// At 1000 N1 is at Boston after its ferry, and N2 is on its way to
	// Chicago as UA2.
	if at["N1"] != "BOS" || at["N2"] != "ORD" {
		t.Errorf("at 1000 N1 is at %s and N2 is bound for %s", at["N1"], at["N2"])
	}
}

// A ferry that leaves late makes the leg that it is for late. N1 leaves
// Chicago empty at 0800 and is at Boston at 1000. UA2 leaves when it has
// turned, at 1030: 40 minutes late. It lands at 1240, and UA3 leaves
// Chicago 30 minutes after that, 10 minutes late.
func TestALegWaitsForItsFerry(t *testing.T) {
	m := lineOfFive()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 6*60)
	fe, changed := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 8 * 60, Block: 120, Before: Key(m.Flights[1])}, 6*60)
	if fe.Failed != "" || fe.In != 10*60 {
		t.Fatalf("the ferry: %+v", fe)
	}
	got := fates(p, m)
	if a := got["2"]; a.Cancelled || a.LateAircraft != 40 || a.DepDelay != 40 {
		t.Errorf("UA2 after the ferry: %+v", a)
	}
	if a := got["3"]; a.Cancelled || a.LateAircraft != 10 || a.DepDelay != 10 {
		t.Errorf("UA3 after the ferry: %+v", a)
	}
	if len(changed) != 2 {
		t.Errorf("the ferry changed %d legs, want UA2 and UA3: %v", len(changed), changed)
	}
	// A ferry that cannot leave before the leg's own time is still worked
	// before the leg: the leg waits for it. Off at 1030, in at 1230: UA2
	// leaves at 1300, 190 minutes late, and lands at 1510. UA3 leaves at
	// 1540, 160 minutes late.
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	q.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	q.Replan(m, "UA", "N1", 6*60)
	if fe, _ := q.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 10*60 + 30, Block: 120, Before: Key(m.Flights[1])}, 6*60); fe.Failed != "" {
		t.Fatalf("the late ferry: %+v", fe)
	}
	if a, b := q.Of(m.Flights[1]), q.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 190 || b.Cancelled || b.DepDelay != 160 {
		t.Errorf("UA2 and UA3 after a ferry that leaves at 1030: %+v and %+v", a, b)
	}
	// A ferry waits for its crew. Operations cancel UA1 at 0400 and ask
	// for the ferry at once. The crew of UA1 is at the aircraft when UA1
	// was to leave, at 0700, and the ferry leaves then: in at 0900, and
	// UA2 leaves on time.
	r := BuildWith(m, testDay, onTime, Options{Calm: true})
	r.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	r.Replan(m, "UA", "N1", 4*60)
	early, _ := r.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 4*60 + 45, Block: 120, Before: Key(m.Flights[1])}, 4*60)
	if early.Failed != "" || early.Out != 7*60 || early.In != 9*60 {
		t.Errorf("a ferry asked for 3 hours before its crew is at the aircraft: %+v", early)
	}
	if a := r.Of(m.Flights[1]); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA2 after that ferry: %+v", a)
	}
	// An aircraft that is not at the ferry's origin does not fly it, and
	// the plan does not keep the ferry.
	bad, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "LAX", To: "BOS", Dep: 8 * 60, Block: 300}, 6*60)
	if bad.Failed != "N1 is at ORD" && bad.Failed != "N1 is at BOS" {
		t.Errorf("a ferry from where the aircraft is not: %+v", bad)
	}
	if n := len(p.Ferries("UA")); n != 1 {
		t.Errorf("the plan keeps %d ferries, want the 1 that flies", n)
	}
}

// A reserve crew is positioned to a station that is not a crew base. The
// hub is Los Angeles. UA4 lands at Chicago 7 hours late, and the crew of
// UA5 is over the limits there, at a station with no reserves: UA5 is
// cancelled for crew. A reserve from Los Angeles rides UA40, which lands
// at Chicago at 0600. UA5 was to leave at 0530 after its turn, 390 minutes
// late. It waits for the crew and leaves at 0630, 450 minutes late.
func TestAPositionedCrewTakesTheLeg(t *testing.T) {
	m := lineOfFive()
	m.Carriers[0].Hub = "LAX"
	ride := world.Flight{Carrier: "UA", Number: "0040", From: "LAX", To: "ORD", DepMin: 26 * 60, ArrMin: 30 * 60, Tail: "N4", Equipment: "738"}
	m.Flights = append(m.Flights, ride)
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0004" {
			return 420, 420
		}
		return 0, 0
	}
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if a := p.Of(m.Flights[4]); !a.ForCrew() {
		t.Fatalf("UA5 away from the base with a crew over the limits: %+v", a)
	}
	pos, changed := p.Position(m, m.Flights[4], "LAX", ride, -1)
	if !pos.Used || pos.Failed != "" || pos.Arrives != 30*60 {
		t.Fatalf("the positioning: %+v", pos)
	}
	if a := p.Of(m.Flights[4]); a.Cancelled || !a.Reserve || a.DepDelay != 450 || a.ArrDelay != 450 {
		t.Errorf("UA5 with the positioned crew: %+v", a)
	}
	if len(changed) != 1 {
		t.Errorf("the positioning changed %d legs, want UA5: %v", len(changed), changed)
	}
	// From a station that is not a crew base nobody comes, and the plan
	// does not keep the positioning.
	p = BuildWith(m, testDay, late, Options{Calm: true})
	pos, _ = p.Position(m, m.Flights[4], "BOS", ride, -1)
	if pos.Used || pos.Failed == "" {
		t.Errorf("a positioning from a station with no reserves: %+v", pos)
	}
	if _, ok := p.Positioned(m.Flights[4]); ok {
		t.Error("the plan kept a positioning that did not work")
	}
	if a := p.Of(m.Flights[4]); !a.ForCrew() {
		t.Errorf("UA5 is still cancelled for crew: %+v", a)
	}
}

// A line that is worked again with nothing changed comes out as it was.
// UA1 leaves 30 minutes late and makes up 8 in the air: it lands at 0922,
// and UA2 leaves when the aircraft has turned, at 0952, 2 minutes late.
// Until 23 December 2026 the plan lost the 8 minutes when it worked the
// line again, and UA2 became 10 minutes late with nothing changed.
func TestALineWorkedAgainIsAsItWas(t *testing.T) {
	m := lineOfFive()
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0001" {
			return 30, 22
		}
		return 0, 0
	}
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if a := p.Of(m.Flights[1]); a.LateAircraft != 2 || a.DepDelay != 2 {
		t.Fatalf("UA2 as the day was built: %+v", a)
	}
	sum := p.Summary
	if changed := p.Replan(m, "UA", "N1", -1); len(changed) != 0 {
		t.Errorf("the line was worked again with nothing changed, and %d legs changed: %v", len(changed), changed)
	}
	if a, b := p.Of(m.Flights[0]), p.Of(m.Flights[1]); a.ArrDelay != 22 || b.DepDelay != 2 {
		t.Errorf("after the line was worked again UA1 lands %d late and UA2 leaves %d late, want 22 and 2", a.ArrDelay, b.DepDelay)
	}
	if p.Summary != sum {
		t.Errorf("the summary was %+v and is now %+v", sum, p.Summary)
	}
}

// A leg that is late and still on the ground is still to come. UA1 leaves
// 196 minutes late, at 1016, and lands at 1216. UA2 was due out at 0950,
// and leaves when the aircraft has turned, at 1246: 176 minutes late. At
// 1100 UA1 has left and UA2 has not. The line is worked again, and UA2
// still leaves at 1246. A plan that took UA2 to have left at 0950, its
// time without the late aircraft, lost the 176 minutes.
func TestALateLegOnTheGroundIsStillToCome(t *testing.T) {
	m := lineOfFive()
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0001" {
			return 196, 196
		}
		return 0, 0
	}
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if a := p.Of(m.Flights[1]); a.LateAircraft != 176 || a.DepDelay != 176 {
		t.Fatalf("UA2 as the day was built: %+v", a)
	}
	if changed := p.Replan(m, "UA", "N1", 11*60); len(changed) != 0 {
		t.Errorf("the line was worked again at 1100 with nothing changed, and %d legs changed: %v", len(changed), changed)
	}
	if a := p.Of(m.Flights[1]); a.LateAircraft != 176 || a.DepDelay != 176 {
		t.Errorf("UA2 after the line was worked again at 1100: %+v", a)
	}
}

// The list of aircraft follows each one as the plan does. In the record
// N2 lands at Boston at 0910, and its next leg leaves Denver at 1320: the
// record has no flight between them. At 1000 the aircraft is at Boston,
// with the Denver leg to come. Then operations cancel the Denver leg.
// The plan takes the gap for a positioning that the record does not
// have, so the aircraft is at Denver for whatever is asked of it next:
// the list says Denver, as the plan does when it works the line.
func TestTheListOfAircraftFollowsThePlan(t *testing.T) {
	flown := func() *world.Actual { return &world.Actual{} }
	m := &world.Manifest{Replay: &world.Replay{Source: "bts"}, Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0011", From: "ORD", To: "BOS", DepMin: 430, ArrMin: 550, Tail: "N2", Equipment: "738", Actual: flown()},
		{Carrier: "UA", Number: "0012", From: "DEN", To: "ORD", DepMin: 800, ArrMin: 930, Tail: "N2", Equipment: "738", Actual: flown()},
		{Carrier: "UA", Number: "0013", From: "ORD", To: "DEN", DepMin: 1000, ArrMin: 1130, Tail: "N2", Equipment: "738", Actual: flown()},
	}}
	p := Build(m, testDay, nil)
	one := func() Tail {
		fleet := p.Fleet(m, "UA", 10*60)
		if len(fleet) != 1 {
			t.Fatalf("%d aircraft, want 1", len(fleet))
		}
		return fleet[0]
	}
	if a := one(); a.At != "BOS" || a.Since != 550 || a.Airborne || len(a.Next) != 2 || len(a.Stranded) != 0 || a.Type != "738" {
		t.Errorf("N2 at 1000: %+v", a)
	}
	p.Update(m.Flights[1], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N2", 10*60)
	if a := p.Of(m.Flights[2]); a.Reason != "no aircraft: N2 is at DEN" {
		t.Fatalf("UA13 after UA12 was cancelled: %+v", a)
	}
	if a := one(); a.At != "DEN" || len(a.Next) != 0 || len(a.Stranded) != 1 || a.Stranded[0].Number != "0013" {
		t.Errorf("N2 after UA12 was cancelled: %+v", a)
	}
	// A ferry from Denver for UA13, asked for at 1000. The aircraft and
	// the crew of UA12 are at Denver when UA12 was to leave, at 1320. The
	// ferry leaves then, and UA13 leaves Chicago on time at 1640.
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "ORD", Dep: 10*60 + 45, Block: 130, Before: Key(m.Flights[2])}, 10*60)
	if fe.Failed != "" || fe.Out != 800 || fe.In != 930 {
		t.Fatalf("the ferry from Denver: %+v", fe)
	}
	if a := p.Of(m.Flights[2]); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA13 after the ferry: %+v", a)
	}
}

// A reserve that the plan called goes back when it is no longer needed,
// and one that a seat called by hand stands. The world has no roster.
//
// With the hub at Chicago, UA4 lands 7 hours late and the plan calls a
// reserve for UA5 there: it leaves 480 minutes late. Then UA4 is on time
// after all. The plan works the line again, and UA5 leaves on time with
// its own crew. Until 23 December 2026 the reserve's 90 minutes stayed.
//
// With the hub at Los Angeles, no reserve is at Chicago and UA5 is
// cancelled for crew. A seat calls a reserve by hand. That crew is ready
// 90 minutes after the scheduled time, at 0030, and the aircraft has
// turned at 0530: UA5 leaves then, 390 minutes late. The plan works the
// line again, twice, and UA5 still leaves with that reserve.
func TestAReserveOfThePlanGoesBackAndOneCalledByHandStands(t *testing.T) {
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0004" {
			return 420, 420
		}
		return 0, 0
	}
	m := lineOfFive()
	p := BuildWith(m, testDay, late, Options{Calm: true})
	four, five := m.Flights[3], m.Flights[4]
	if a := p.Of(five); !a.Reserve || a.DepDelay != 480 {
		t.Fatalf("UA5 with the hub's reserve: %+v", a)
	}
	p.Update(four, func(pf *Flight) { pf.Own, pf.Recover, pf.DepDelay, pf.ArrDelay = 0, 0, 0, 0 })
	p.Replan(m, "UA", "N1", -1)
	if a := p.Of(five); a.Reserve || a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA5 after UA4 was on time: %+v", a)
	}
	if p.Summary.Reserves != 0 {
		t.Errorf("the day has %d reserves called, want none", p.Summary.Reserves)
	}

	m = lineOfFive()
	m.Carriers[0].Hub = "LAX"
	p = BuildWith(m, testDay, late, Options{Calm: true})
	five = m.Flights[4]
	if a := p.Of(five); !a.ForCrew() {
		t.Fatalf("UA5 away from the hub: %+v", a)
	}
	p.Update(five, func(pf *Flight) {
		pf.Cancelled, pf.Reason, pf.Code = false, "", ""
		pf.Reserve, pf.ByHand = true, true
	})
	for n := 0; n < 2; n++ {
		p.Replan(m, "UA", "N1", -1)
		if a := p.Of(five); a.Cancelled || !a.Reserve || a.DepDelay != 390 || a.LateAircraft != 300 {
			t.Errorf("UA5 with the reserve that a seat called, after the line was worked %d times: %+v", n+1, a)
		}
	}
}

// The plan keeps a cancellation from the minute that the world begins to
// announce it. At 0600 operations cancel UA1, N1 stays at Chicago, and the
// plan cancels UA2 from Boston, which has no aircraft.
//
// The world announces the cancellation of UA2: the plan holds it. Then N1
// is swapped with N2, which is at Boston, and UA2 has an aircraft. The
// plan does not fly it: the airport has heard that it is cancelled. With
// no announcement, the same swap gives UA2 its aircraft and the plan
// flies or cancels it by what the day then has.
//
// An announcement of a flight that the plan does not hold cancelled is
// refused, and it leaves no mark.
func TestThePlanKeepsACancellationThatTheWorldAnnounces(t *testing.T) {
	build := func() (*world.Manifest, *Plan, world.Flight) {
		m := twoLines()
		p := BuildWith(m, testDay, onTime, Options{Calm: true})
		p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
		p.Replan(m, "UA", "N1", 6*60)
		two := m.Flights[1]
		if a := p.Of(two); !a.NoAircraft() {
			t.Fatalf("UA2 has no aircraft after UA1 is cancelled: %+v", a)
		}
		return m, p, two
	}
	// With no announcement the swap takes the plan's cancellation away.
	m, p, two := build()
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+30); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(two); a.NoAircraft() {
		t.Fatalf("UA2 has the aircraft N2 after the swap, when nobody was told: %+v", a)
	}
	// Announced first, the cancellation stands through the same swap.
	m, p, two = build()
	if _, held := p.Announce(m, two, 6*60+10); !held {
		t.Fatal("the plan holds UA2 cancelled, and the announcement is refused")
	}
	if _, held := p.Announce(m, two, 6*60+11); !held {
		t.Error("a second announcement of the same cancellation is refused")
	}
	was := p.Of(two)
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+30); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(two); !a.Cancelled || a.Reason != was.Reason {
		t.Errorf("UA2 after the swap: %+v\nwant it cancelled as the world was told: %q", a, was.Reason)
	}
	// A flight that flies is not announced, and nothing is kept of it:
	// UA31 of N3, which no part of this touches.
	other := m.Flights[7]
	if other.Number != "0031" || p.Of(other).Cancelled {
		t.Fatalf("UA31 flies: %+v %+v", other, p.Of(other))
	}
	if changes, held := p.Announce(m, other, 6*60+40); held || len(changes) != 0 {
		t.Errorf("the plan flies UA31, and its cancellation is announced: %v %v", held, changes)
	}
	if p.released[Key(other)] {
		t.Error("a refused announcement left UA31 as a flight that the world was told of")
	}
}
