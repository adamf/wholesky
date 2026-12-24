package dayplan

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// More cases of the crew that keeps its aircraft, on the world of the
// crews: see keep_test.go.

// recorded makes the world of the crews a recorded day on which each
// flight flew on time.
func recorded(m *world.Manifest) *world.Manifest {
	m.Replay = &world.Replay{Source: "bts"}
	for i := range m.Flights {
		m.Flights[i].Actual = &world.Actual{}
	}
	return m
}

// overWith is a check that finds a duty over a limit when its last leg is
// the leg of a key.
func overWith(id, key string) func(DutyRef) bool {
	return func(d DutyRef) bool { return d.ID() == id && d.Keys[len(d.Keys)-1] == key }
}

// A leg of the pair that does not fly is free, whatever keeps it from
// flying, and the other leg can have its own crew. UA11 lands 156 minutes
// late, and its crew would be 91 minutes late for UA22.
//
// Operations cancel UA12 before the day. The crew of N2 has no leg to
// take on N1, and keeps N2: UA22 leaves on time.
//
// On a recorded day the record cancels UA12, and operations cancel UA11:
// its crew does not come. UA22 leaves with the crew that came in on N2.
func TestALegThatDoesNotFlyIsFree(t *testing.T) {
	m := crewWorld("DEN")
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {156, 156}}), Options{Calm: true, NoAirports: true, Cancel: map[string]string{Key(m.Flights[1]): "cancelled by operations"}})
	if first := fates(p, m)["22"]; first.Kept != KeptLate || first.DepDelay != 0 || first.Cancelled {
		t.Errorf("UA22 leaves on time with the crew that came in on N2: %+v", first)
	}
	m = recorded(crewWorld("DEN"))
	m.Flights[1].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
	p = BuildWith(m, testDay, nil, Options{NoAirports: true})
	p.Update(m.Flights[0], cancelByOperations)
	p.Replan(m, "UA", "N1", 6*60)
	if first := fates(p, m)["22"]; first.Kept != KeptAbsent || first.DepDelay != 0 || first.Cancelled {
		t.Errorf("UA22 leaves as the record has it, with the crew that came in on N2: %+v", first)
	}
}

// A recorded day. The record is trusted for where a crew is, and the
// limits are not enforced.
//
// The roster has no crew for duty 1 of N1. On a recorded day its legs fly
// as the record has them: its crew is not absent, and nobody keeps an
// aircraft.
//
// The record cancels UA21, and has N2 and its crew at Chicago for UA22.
// Operations cancel UA11, and its crew does not come. The crew of N2 is
// at Chicago by the record, and keeps N2.
//
// The crew of N2 is over a limit with UA22. Operations cancel UA11. The
// crew of N2 keeps N2 all the same, and the plan says that UA22 flew over
// the limits: the record has it fly.
func TestACrewKeepsItsAircraftOnARecordedDay(t *testing.T) {
	m := recorded(crewWorld("DEN"))
	p := BuildWith(m, testDay, nil, Options{NoAirports: true, Staff: &crewStaff{unstaffed: "UA/N1/1"}})
	if first, _ := pairOf(t, p, m); first.Kept != "" || first.Cancelled || first.DepDelay != 0 {
		t.Errorf("UA22 flies as the record has it, with the crews as scheduled: %+v", first)
	}

	m = recorded(crewWorld("DEN"))
	m.Flights[2].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
	p = BuildWith(m, testDay, nil, Options{NoAirports: true})
	p.Update(m.Flights[0], cancelByOperations)
	p.Replan(m, "UA", "N1", 6*60)
	if first := fates(p, m)["22"]; first.Kept != KeptAbsent || first.Cancelled || first.DepDelay != 0 {
		t.Errorf("UA22 leaves with the crew that the record has at Chicago: %+v", first)
	}

	m = recorded(crewWorld("DEN"))
	p = BuildWith(m, testDay, nil, Options{NoAirports: true, Staff: &crewStaff{illegal: overWith("UA/N2/1", "UA22/ORD")}})
	p.Update(m.Flights[0], cancelByOperations)
	p.Replan(m, "UA", "N1", 6*60)
	if first := fates(p, m)["22"]; first.Kept != KeptAbsent || first.Cancelled || !first.Over || !first.Extended {
		t.Errorf("UA22 flies over the limits with the crew that came in on N2: %+v", first)
	}
}

// The hold of a night rule is not in what a leg says of itself. UA11
// lands 190 minutes late, at 1310, and its crew would be 125 minutes late
// for UA22. The desk holds UA22 for 40 minutes for a night rule. With the
// hold the crew would be 85 minutes late, and without it 125: the leg
// says 125, each crew keeps its aircraft, and UA22 leaves when the hold
// ends, 40 minutes late.
//
// Then the crew of N2 is over a limit with UA22 when UA22 leaves after
// 1145. It can keep its aircraft by the leg's time without the hold. The
// check of the leg has the hold: the crew cannot fly it, and a reserve of
// duty 1 of N2 takes it, 90 minutes after the hold.
func TestTheHoldOfANightRuleIsNotInWhatALegSays(t *testing.T) {
	m := crewWorld("DEN")
	late := delays(map[string][2]int{"0011": {190, 190}})
	hold := func(p *Plan) Flight {
		p.Update(m.Flights[3], func(pf *Flight) { pf.Curfew, pf.CurfewAt = 40, "ORD" })
		p.Replan(m, "UA", "N2", -1)
		first, _ := pairOf(t, p, m)
		return first
	}
	if first := hold(crewPlan(m, late)); first.Kept != KeptLate || first.DepDelay != 40 || first.LateCrew != 0 || first.Cancelled {
		t.Errorf("UA22 leaves 40 minutes late with the crew that came in on N2: %+v", first)
	}
	s := &crewStaff{illegal: func(d DutyRef) bool {
		last := d.Duty.Legs[len(d.Duty.Legs)-1]
		return overWith("UA/N2/1", "UA22/ORD")(d) && last.Depart.Sub(testDay).Minutes() > 11*60+45
	}}
	p := BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true, Staff: s})
	if first := hold(p); first.Kept != KeptLate || !first.Reserve || first.DepDelay != 130 {
		t.Errorf("a reserve takes UA22 90 minutes after the hold: %+v", first)
	}
	if got := s.last(t); got.d.ID() != "UA/N2/1" || got.d.Whole {
		t.Errorf("the reserve was asked for %s, whole %v: want the members of duty 1 of N2 who cannot fly", got.d.ID(), got.d.Whole)
	}
	// UA22 is then to leave at 1355. N1 turns in 30 minutes, and UA12
	// leaves at 1340, before it. At 1345 the line of N2 is worked again.
	// UA22 follows the leg that has left, and the cause is still its own:
	// the crew that was to come is late.
	if !p.Depart(m.Flights[1], 13*60+40) {
		t.Fatal("the plan did not let UA12 leave at 1340")
	}
	p.Replan(m, "UA", "N2", 13*60+45)
	if first, last := pairOf(t, p, m); first.Kept != KeptLate || !first.Reserve || first.DepDelay != 130 || last.Kept != KeptOther || !last.Left {
		t.Errorf("UA22 keeps its cause when UA12 has left: UA22 %+v, UA12 %+v", first, last)
	}
}

// A crew keeps an aircraft only when it is at the station in time. N3
// stands at Chicago from 0930, and a swap gives it UA22 in place of N2:
// the crew of N2 then changes to N3 for UA22, and needs 40 minutes.
//
// Operations cancel UA21, and UA11 lands 156 minutes late. The crew of N2
// is at New York: it does not keep UA22, and a reserve takes UA22 at the
// hub. A night rule sends UA21 to Milwaukee: the same.
//
// Operations cancel UA11, and its crew does not come. UA21 lands 5 minutes
// late, at 1105: its crew is at N3 at 1145 and keeps UA22, on time. UA21
// lands 6 minutes late: its crew would be at N3 at 1146, and a reserve
// takes UA22.
func TestACrewThatIsNotAtTheStationDoesNotKeepItsAircraft(t *testing.T) {
	build := func(own Own, cancel ...int) (*Plan, *world.Manifest) {
		m := crewWorld("ORD")
		m.Flights = append(m.Flights, leg738("0031", "DEN", "ORD", 7*60, 9*60+30, "N3"))
		opts := Options{Calm: true, NoAirports: true, Cancel: map[string]string{}}
		for _, i := range cancel {
			opts.Cancel[Key(m.Flights[i])] = "cancelled by operations"
		}
		p := BuildWith(m, testDay, own, opts)
		if _, err := p.SwapFrom(m, "UA", "N2", "N3", -1, 11*60); err != nil {
			t.Fatal(err)
		}
		if got := p.Aircraft(m.Flights[3]); got != "N3" {
			t.Fatalf("UA22 has the aircraft %s, want N3", got)
		}
		return p, m
	}
	late := map[string][2]int{"0011": {156, 156}}
	p, m := build(delays(late), 2)
	if first, _ := pairOf(t, p, m); first.Kept != "" || !first.Reserve || first.DepDelay != 90 {
		t.Errorf("the crew of N2 is at New York, and a reserve takes UA22: %+v", first)
	}
	p, m = build(delays(late))
	p.Update(m.Flights[2], func(pf *Flight) { pf.Divert, pf.CurfewAt = "MKE", "ORD" })
	p.Replan(m, "UA", "N2", -1)
	if first, _ := pairOf(t, p, m); first.Kept != "" || !first.Reserve || first.DepDelay != 90 {
		t.Errorf("the crew of N2 is at Milwaukee, and a reserve takes UA22: %+v", first)
	}
	p, m = build(delays(map[string][2]int{"0021": {5, 5}}), 0)
	if first := fates(p, m)["22"]; first.Kept != KeptAbsent || first.DepDelay != 0 || first.Reserve {
		t.Errorf("the crew of N2 is at N3 at 1145 and keeps UA22: %+v", first)
	}
	p, m = build(delays(map[string][2]int{"0021": {6, 6}}), 0)
	if first := fates(p, m)["22"]; first.Kept != "" || !first.Reserve || first.DepDelay != 90 {
		t.Errorf("the crew of N2 would be at N3 at 1146, and a reserve takes UA22: %+v", first)
	}
}

// The duty of a crew that keeps its aircraft has the same check as any
// duty, with the extension. Operations cancel UA11, and its crew does not
// come. The crew of N2 reported at 0800: with 2 legs it has 14 hours, and
// 16 with the extension.
//
// UA21 lands 660 minutes late, at 2200. N2 turns in 30 minutes, UA22
// leaves at 2230 and lands at 2345, and the duty ends 15 minutes later:
// 16 hours. The crew of N2 keeps N2 and flies UA22 on the extension. With
// UA21 661 minutes late the duty is 16 hours 1 minute: the crew cannot
// keep N2, and UA22 is cancelled for crew. The check is the roster's
// where the world has one.
func TestACrewKeepsItsAircraftOnTheExtension(t *testing.T) {
	for _, staff := range []Staff{nil, &crewStaff{table: true, answer: func(DutyRef) bool { return false }}} {
		build := func(late int) Flight {
			m := crewWorld("DEN")
			p := BuildWith(m, testDay, delays(map[string][2]int{"0021": {late, late}}), Options{Calm: true, NoAirports: true, Staff: staff, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
			return fates(p, m)["22"]
		}
		if a := build(660); a.Kept != KeptAbsent || !a.Extended || a.LateAircraft != 645 || a.DepDelay != 645 || a.Cancelled {
			t.Errorf("roster %v: UA22 leaves at 2230 with the crew of N2 on the extension: %+v", staff != nil, a)
		}
		if a := build(661); a.Kept != "" || !a.ForCrew() || a.Reason != "crew: the crew is at BOS" {
			t.Errorf("roster %v: the crew of N2 cannot fly UA22, and UA22 is cancelled for crew: %+v", staff != nil, a)
		}
	}
}

// A ferry that a crew flies after it kept its aircraft is a ferry of that
// crew's duty. UA21 lands 171 minutes late, at 1351, and each crew keeps
// its aircraft. Operations cancel UA22, and the crew of N2 is with N2 at
// Chicago. It is asked to fly N2 empty to Minneapolis at 1500. The roster
// finds it over a limit with the ferry, and a reserve of duty 1 of N2
// takes the ferry, 90 minutes later. The ferry leaves at 1630 and lands at
// 1730. At 1700 the line of N2 is worked again: the roster is told that 1
// callout of duty 1 of N2 stands.
//
// N2 has a third leg here, UA24 MSP-ORD 1800-1915, which is a leg of duty
// 1 of N2 again. The reserve is at Minneapolis with N2, which turns in 30
// minutes, and flies UA24 on time: so it is at 1700 too, when the ferry
// has left.
func TestAFerryOfACrewThatKeptItsAircraft(t *testing.T) {
	m := crewWorld("DEN")
	m.Flights = append(m.Flights, leg738("0024", "MSP", "ORD", 18*60, 19*60+15, "N2"))
	third := func(when string, p *Plan) {
		t.Helper()
		if a := fates(p, m)["24"]; a.Cancelled || a.DepDelay != 0 || a.Reserve || a.Duty != 1 || a.DutyTail != "" {
			t.Errorf("%s: UA24 leaves on time in duty 1 of N2, with the crew that flew the ferry: %+v", when, a)
		}
	}
	s := &crewStaff{illegal: func(d DutyRef) bool {
		for _, l := range d.Duty.Legs {
			if l.Flight == "UA9001" && d.Relief == 0 {
				return true
			}
		}
		return false
	}}
	p := BuildWith(m, testDay, delays(map[string][2]int{"0021": {171, 171}}), Options{Calm: true, NoAirports: true, Staff: s, Cancel: map[string]string{Key(m.Flights[3]): "cancelled by operations"}})
	if first, last := pairOf(t, p, m); first.Kept != KeptOther || last.Kept != KeptLate || last.DepDelay != 0 {
		t.Fatalf("each crew keeps its aircraft: UA22 %+v, UA12 %+v", first, last)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "MSP", Dep: 15 * 60, Block: 60}, -1)
	if fe.Failed != "" || !fe.Reserve || fe.Out != 16*60+30 || fe.Number != "9001" {
		t.Fatalf("a reserve flies the ferry at 1630: %+v", fe)
	}
	if got := s.last(t); got.d.ID() != "UA/N2/1" || got.at != "ORD" {
		t.Errorf("the reserve was asked for %s at %s, want duty 1 of N2 at Chicago", got.d.ID(), got.at)
	}
	third("as the ferry is added", p)
	s.kept = nil
	p.Replan(m, "UA", "N2", 17*60)
	if got := s.kept["UA/N2/1"]; len(got) != 1 || got[0] != 1 {
		t.Errorf("the line of N2 told the roster that %v callouts of duty 1 of N2 stand, want 1", got)
	}
	third("at 1700", p)
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Failed != "" || !got[0].Reserve || got[0].Out != 16*60+30 {
		t.Errorf("the ferry that left is %+v", got)
	}
}

// logStaff is a roster that keeps the order of what the plan asks it.
type logStaff struct {
	crewStaff
	log []string
}

func (s *logStaff) Reserve(d DutyRef, station string) bool {
	s.log = append(s.log, fmt.Sprintf("reserve %s %s", d.ID(), d.Keys[0]))
	return s.crewStaff.Reserve(d, station)
}

func (s *logStaff) Rewind(d DutyRef, keep int) {
	s.log = append(s.log, fmt.Sprintf("rewind %s %d", d.ID(), keep))
	s.crewStaff.Rewind(d, keep)
}

func (s *logStaff) Check(d DutyRef) crew.Verdict { return s.crewStaff.Check(d) }

// The legs after the station are of the duty of their own aircraft when
// each crew keeps its aircraft, and so are the callouts on them.
//
// N2 flies a third leg, UA23 MSP-ORD 1400-1515. Operations cancel UA11.
// The crew of N2 keeps N2 and flies UA22 and UA23 in duty 1 of N2. It is
// over a limit with UA23, and a reserve of duty 1 of N2 takes UA23 at
// Minneapolis, 90 minutes late.
//
// The plan takes back a callout for a leg that is still to come before it
// works the leg again. When the day is built, the line of N1 is worked
// again after the line of N2 said that UA22 wants its own crew: the 2
// lines are worked together, and the last word to the roster for duty 1
// of N2 is the reserve. Worked alone, the line of N1 would take the
// callouts of the crew of N2 back and not make them again.
//
// UA22 and UA23 leave. At 1600 each line is worked again. The callout
// for UA23 stands, and it is a callout of duty 1 of N2: the line of N2
// tells the roster that 1 stands for that duty, and tells it nothing of
// duty 1 of N1. The line of N1 tells the roster that none stands for
// duty 1 of N1.
func TestTheLegsAndTheCalloutsOfAKeptAircraftAreItsDutys(t *testing.T) {
	m := crewWorld("DEN")
	m.Flights = append(m.Flights, leg738("0023", "MSP", "ORD", 14*60, 15*60+15, "N2"))
	s := &logStaff{crewStaff: crewStaff{illegal: overWith("UA/N2/1", "UA23/MSP")}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	got := fates(p, m)
	if a := got["22"]; a.Kept != KeptAbsent || a.Cancelled || a.DutyTail != "" {
		t.Fatalf("UA22 leaves with the crew that came in on N2: %+v", a)
	}
	if a := got["23"]; a.Duty != 1 || a.DutyTail != "" || !a.Reserve || a.DepDelay != 90 || a.Cancelled || a.Kept != "" {
		t.Errorf("a reserve of duty 1 of N2 takes UA23, 90 minutes late: %+v", a)
	}
	if got := s.last(t); got.d.ID() != "UA/N2/1" || got.at != "MSP" || strings.Join(got.d.Keys, " ") != "UA23/MSP" {
		t.Errorf("the reserve was asked for %s at %s for %v, want duty 1 of N2 at Minneapolis for UA23", got.d.ID(), got.at, got.d.Keys)
	}
	reserve := -1
	for i, line := range s.log {
		if line == "reserve UA/N2/1 UA23/MSP" {
			reserve = i
		}
	}
	for _, line := range s.log[reserve+1:] {
		if strings.HasPrefix(line, "rewind UA/N2/1 ") {
			t.Errorf("after the reserve for UA23 the plan told the roster %q, and did not call the reserve again: %v", line, s.log)
		}
	}
	for _, f := range []world.Flight{m.Flights[3], m.Flights[4]} {
		if !p.Depart(f, f.DepMin+p.Of(f).DepDelay) {
			t.Fatalf("the plan did not let UA%s leave", strings.TrimLeft(f.Number, "0"))
		}
	}
	s.kept = nil
	p.Replan(m, "UA", "N2", 16*60)
	if got := s.kept["UA/N2/1"]; len(got) != 1 || got[0] != 1 {
		t.Errorf("the line of N2 told the roster that %v callouts of duty 1 of N2 stand, want 1", got)
	}
	if got, ok := s.kept["UA/N1/1"]; ok {
		t.Errorf("the line of N2 told the roster of the callouts of duty 1 of N1: %v", got)
	}
	s.kept = nil
	p.Replan(m, "UA", "N1", 16*60)
	if got := s.kept["UA/N1/1"]; len(got) != 1 || got[0] != 0 {
		t.Errorf("the line of N1 told the roster that %v callouts of duty 1 of N1 stand, want none", got)
	}
	if got := fates(p, m)["23"]; !got.Reserve || got.Cancelled {
		t.Errorf("UA23 left with a reserve: %+v", got)
	}
}

// 2 lines that each took back a callout of the other are worked together.
// Each crew is on time, and each is over a limit with the leg that it was
// to fly on the other aircraft. Nobody is absent or late, so the crews
// change as scheduled, and a reserve takes each leg, 90 minutes late. The
// line of N1 worked again takes back the callout for UA22, and the line
// of N2 that for UA12. Until 24 December 2026 the plan then worked each
// line again for the other, with no end, and gave up after 32 times with
// the callouts as the last line left them.
func TestTwoLinesThatTakeBackEachOthersCalloutComeToAnEnd(t *testing.T) {
	m := crewWorld("ORD")
	s := &crewStaff{table: true, illegal: func(d DutyRef) bool {
		return overWith("UA/N1/1", "UA22/ORD")(d) || overWith("UA/N2/1", "UA12/ORD")(d)
	}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s})
	check := func(when string) {
		t.Helper()
		first, last := pairOf(t, p, m)
		if !first.Reserve || first.DepDelay != 90 || first.Kept != "" {
			t.Errorf("%s: a reserve takes UA22, 90 minutes late: %+v", when, first)
		}
		if !last.Reserve || last.DepDelay != 90 || last.Kept != "" {
			t.Errorf("%s: a reserve takes UA12, 90 minutes late: %+v", when, last)
		}
		if n := p.FollowDrops(); n != 0 {
			t.Errorf("%s: the plan gave up on a line %d times", when, n)
		}
	}
	check("as built")
	for _, tail := range []string{"N1", "N2"} {
		if changed := p.Replan(m, "UA", tail, -1); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, changed)
		}
		check("after the line of " + tail)
	}
}

// poolStaff is a roster with some reserves for duty 1 of N1, and none for
// another duty. Each answers 1 callout of that duty after the plan has
// taken its callouts back: the first that are asked for have them.
type poolStaff struct {
	crewStaff
	reserves, free int
}

func (s *poolStaff) Reserve(d DutyRef, station string) bool {
	s.asked = append(s.asked, askedReserve{d: d, at: station})
	if d.ID() != "UA/N1/1" || s.free == 0 {
		return false
	}
	s.free--
	return true
}

func (s *poolStaff) Rewind(d DutyRef, keep int) {
	if d.ID() == "UA/N1/1" {
		s.free = max(0, s.reserves-keep)
	}
}

func (s *poolStaff) Check(d DutyRef) crew.Verdict { return s.crewStaff.Check(d) }

// Lines that were worked together stay together until the plan has an
// answer. On 24 December 2026 a world showed this with 4 aircraft of Okay
// Airways at Tianjin and Yuncheng, and the plan gave up on a line 7 times
// in 1 day. This is the same case, with 4 aircraft.
//
//	N1: UA11 BOS-ORD 0800-1000, UA12 ORD-DEN 1300-1500
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//	N3: UA31 DTW-MKE 1300-1400, UA32 MKE-DTW 1600-1700
//	N4: UA41 ORD-MKE 1400-1445, UA42 MKE-ORD 1530-1615
//
// The crews of N1 and N2 change aircraft at Chicago, and those of N3 and
// N4 at Milwaukee: the crew of N4 takes UA32, and the crew of N3 takes
// UA42. A swap gives the aircraft N1 the legs of N4 from 1200, and the
// aircraft N4 has UA12.
//
// Operations cancel UA11. The aircraft N1 and its crew are at Boston. The
// crew of N2 cannot fly UA22, so it does not keep its aircraft, and UA22
// needs a reserve of duty 1 of N1. The desk has the aircraft N1 flown
// empty to Chicago at 1200, for UA41. Its crew cannot fly that ferry, and
// the ferry needs a reserve of duty 1 of N1 too. The roster has 2, and
// each has 1. Then the roster has 1, and the line of N1 is worked again.
//
// When the lines of N1 and N2 are worked together, UA22 asks first, at
// 1145: it has the reserve, and the ferry does not fly. UA41 and UA42
// then have no aircraft, the crew of N4 does not come to UA32, and the
// crew of N3 keeps N3. When the line of N1 is worked without that of N2,
// the plan takes the callout for UA22 back, and the ferry has the
// reserve: UA41 flies, and the crews at Milwaukee change as scheduled.
// The lines of N3 and N4 must then be worked with what the line of N1
// gave, and the line of N2 with what it took back. Until the plan kept
// the lines together, it worked them in 2 groups by turns, each of which
// took the answer of the other back, and it gave up.
//
// Together the lines have 1 answer: UA22 has the reserve.
func TestLinesThatWereWorkedTogetherStayTogether(t *testing.T) {
	m := crewWorld("SEA")
	m.Flights = append(m.Flights,
		leg738("0031", "DTW", "MKE", 13*60, 14*60, "N3"), leg738("0032", "MKE", "DTW", 16*60, 17*60, "N3"),
		leg738("0041", "ORD", "MKE", 14*60, 14*60+45, "N4"), leg738("0042", "MKE", "ORD", 15*60+30, 16*60+15, "N4"))
	s := &poolStaff{reserves: 2, free: 2}
	s.illegal = func(d DutyRef) bool {
		if overWith("UA/N2/1", "UA22/ORD")(d) {
			return true
		}
		for _, l := range d.Duty.Legs {
			if l.Flight == "UA9001" && d.ID() == "UA/N1/1" && d.Relief == 0 {
				return true
			}
		}
		return false
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	got := fates(p, m)
	if a, b := got["32"], got["42"]; a.DutyTail != "N4" || b.DutyTail != "N3" || a.Cancelled || b.Cancelled {
		t.Fatalf("the crews of N3 and N4 change aircraft at Milwaukee: UA32 %+v, UA42 %+v", a, b)
	}
	if _, err := p.SwapFrom(m, "UA", "N1", "N4", -1, 12*60); err != nil {
		t.Fatal(err)
	}
	if a, b := p.Aircraft(flightOf(t, m, "UA0041")), p.Aircraft(flightOf(t, m, "UA0012")); a != "N1" || b != "N4" {
		t.Fatalf("UA41 has the aircraft %s and UA12 has %s, want N1 and N4", a, b)
	}
	// With 2 reserves the ferry leaves at 1330 and lands at 1530. N1 turns
	// in 30 minutes, and UA41 leaves at 1600.
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "BOS", To: "ORD", Dep: 12 * 60, Block: 120}, -1)
	if fe.Failed != "" || !fe.Reserve || fe.Out != 13*60+30 {
		t.Fatalf("a reserve flies the ferry at 1330: %+v", fe)
	}
	got = fates(p, m)
	if a, b := got["22"], got["41"]; !a.Reserve || a.DepDelay != 90 || b.Cancelled || b.LateAircraft != 120 {
		t.Fatalf("with 2 reserves UA22 leaves 90 minutes late and UA41 leaves at 1600: UA22 %+v, UA41 %+v", a, b)
	}
	s.reserves = 1
	p.Replan(m, "UA", "N1", -1)
	check := func(when string) {
		t.Helper()
		got := fates(p, m)
		if a := got["22"]; !a.Reserve || a.DepDelay != 90 || a.Cancelled {
			t.Errorf("%s: the reserve takes UA22, 90 minutes late: %+v", when, a)
		}
		if fe := p.Ferries("UA"); len(fe) != 1 || fe[0].Failed == "" {
			t.Errorf("%s: the ferry has no crew and does not fly: %+v", when, fe)
		}
		for _, n := range []string{"41", "42"} {
			if a := got[n]; a.Reason != "no aircraft: N1 is at BOS" {
				t.Errorf("%s: UA%s has no aircraft: %+v", when, n, a)
			}
		}
		if a := got["32"]; a.Kept != KeptAbsent || a.Cancelled || a.DepDelay != 0 || a.DutyTail != "" {
			t.Errorf("%s: UA32 leaves on time with the crew that came in on N3: %+v", when, a)
		}
		if n := p.FollowDrops(); n != 0 {
			t.Errorf("%s: the plan gave up on a line %d times", when, n)
		}
	}
	check("with 1 reserve")
	for _, tail := range []string{"N1", "N3", "N4", "N2", "N1"} {
		if changed := p.Replan(m, "UA", tail, -1); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %v", tail, numbers(changed))
		}
		check("after the line of " + tail)
	}
}

// The airports begin again when a leg that they worked has another time.
//
// UA11 is a short flight, MKE-ORD 0915-1000, and it leaves 156 minutes
// late, at 1151: after UA22 was to leave. ZZ1 leaves Milwaukee at 0915
// too, before UA11 in the queue, so the schedule of UA11 has a wait of 3
// minutes for the runway in it. ZZ2 leaves Chicago at 1313.
//
// Before the airports are worked, UA11 is to land at 1236, and its crew
// would be 91 minutes late for UA22: the crew of N2 keeps N2, and UA22
// leaves at 1145. The airports work UA22 at 1145. They then work UA11 at
// 1151: it is alone at the runway, 3 minutes less than its schedule has,
// and lands at 1233. Its crew is 88 minutes late, which is a wait: the
// crews change as scheduled, and UA22 leaves at 1313. The airports have
// worked UA22 at another time, and begin again. UA22 then asks for the
// runway at 1313 after ZZ2, and waits 3 minutes more than its schedule
// has. The airports worked again change nothing.
func TestTheAirportsBeginAgainWhenALegHasAnotherTime(t *testing.T) {
	m := crewWorld("DEN")
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
	other := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "320"}
	}
	m.Flights[0].From, m.Flights[0].DepMin, m.Flights[0].BlockMin = "MKE", 9*60+15, 45
	m.Flights = append([]world.Flight{other("0001", "MKE", "MSP", 9*60+15, "Z1"), other("0002", "ORD", "MSP", 13*60+13, "Z2")}, m.Flights...)
	late := delays(map[string][2]int{"0011": {156, 156}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	got := fates(p, m)
	if a := got["11"]; a.Queue != -3 || a.DepDelay != 156 || a.ArrDelay != 153 {
		t.Fatalf("UA11 waits 3 minutes less than its schedule has, and lands 153 minutes late: %+v", a)
	}
	if a := got["22"]; a.Kept != "" || a.LateCrew != 88 || a.DepDelay != 88 || a.Queue != 3 || a.ArrDelay != 91 {
		t.Errorf("UA22 waits 88 minutes for its crew and 3 for the runway: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 1 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 1 and 0", again, gaveUp)
	}
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
	if now := fates(p, m)["22"]; now != got["22"] {
		t.Errorf("UA22 was %+v and is %+v", got["22"], now)
	}
	// The count is of the plan from its first day. The next day is the
	// same day, and the airports begin again 1 time more.
	p.Rebuild(m, late)
	if again, gaveUp := p.SurfacePasses(); again != 2 || gaveUp != 0 {
		t.Errorf("after the next day the airports began again %d times and gave up %d times, want 2 and 0", again, gaveUp)
	}
}

// The airports begin again when a leg has a time before the event that
// they work.
//
// UA11 is MKE-ORD 0915-1000 and leaves 155 minutes late, at 1150. Before
// the airports are worked it is to land at 1235, and its crew is 90
// minutes late for UA22: UA22 waits, and is to leave at 1315. ZZ1 leaves
// Milwaukee at 1150, before UA11 in the queue. ZZ3 leaves Chicago at
// 1146, a minute after the time of UA22, and waits 2 minutes for the
// runway behind it in its schedule.
//
// The airports work ZZ3 at 1146 with no flight before it, and then UA11
// at 1150: it waits 3 minutes behind ZZ1 and lands at 1238. Its crew
// would be 93 minutes late. The crew of N2 keeps N2, and UA22 leaves at
// 1145: before the event that the airports work. They begin again. UA22
// then takes the runway at its time, with no wait more than its schedule
// has, and ZZ3 behind it as scheduled. The airports worked again change
// nothing.
func TestTheAirportsBeginAgainWhenALegHasATimeBeforeTheirs(t *testing.T) {
	m := crewWorld("DEN")
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
	other := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "320"}
	}
	m.Flights[0].From, m.Flights[0].DepMin, m.Flights[0].BlockMin = "MKE", 9*60+15, 45
	m.Flights = append([]world.Flight{other("0001", "MKE", "MSP", 11*60+50, "Z1")}, m.Flights...)
	m.Flights = append(m.Flights, other("0003", "ORD", "MSP", 11*60+46, "Z3"))
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {155, 155}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["11"]; a.Queue != 3 || a.DepDelay != 155 || a.ArrDelay != 158 {
		t.Fatalf("UA11 waits 3 minutes for the runway, and lands 158 minutes late: %+v", a)
	}
	if a := got["22"]; a.Kept != KeptLate || a.DepDelay != 0 || a.LateCrew != 0 || a.Queue != 0 || a.ArrDelay != 0 {
		t.Errorf("UA22 leaves on time with the crew that came in on N2, and has no wait more than its schedule has: %+v", a)
	}
	if a := got["3"]; a.Queue != 0 || a.ArrDelay != 0 {
		t.Errorf("ZZ3 has the wait that its schedule has: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 1 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 1 and 0", again, gaveUp)
	}
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
}

// The airports begin again when a leg that they worked is cancelled.
//
// UA11 leaves 615 minutes late, at 1815, and is to land at 2015. Its crew
// reported at 0700: with 2 legs it has 14 hours, and 16 with the
// extension. It would be 550 minutes late for UA22, and each crew keeps
// its aircraft: UA22 leaves at 1145. N1 turns in 30 minutes, UA12 is to
// leave at 2045 and land at 2245, and the duty of the crew of N1 ends 15
// minutes later: 16 hours. ZZ1 leaves Boston at 1815, before UA11 in the
// queue. ZZ3 leaves Chicago at 1146 and waits 2 minutes for the runway
// behind UA22 in its schedule.
//
// The airports work UA22 at 1145, and ZZ3 behind it. They work UA11 at
// 1815: it waits 3 minutes behind ZZ1 and lands at 2018. The duty of the
// crew of N1 with UA12 is then 16 hours 3 minutes. That crew cannot keep
// N1, so UA12 is not free, and the crews change as scheduled. The crew of
// N1 is 553 minutes late for UA22, no reserve answers at Chicago, and
// UA22 is cancelled. The airports have worked it, and begin again. ZZ3
// then has no flight before it at the runway: it waits 2 minutes less
// than its schedule has. UA12 leaves at 2048 with the crew of N2, which
// reported at 0800 and flies it on the extension. The airports worked
// again change nothing.
func TestTheAirportsBeginAgainWhenALegThatTheyWorkedIsCancelled(t *testing.T) {
	m := crewWorld("DEN")
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
	other := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "320"}
	}
	m.Flights = append([]world.Flight{other("0001", "BOS", "MSP", 18*60+15, "Z1")}, m.Flights...)
	m.Flights = append(m.Flights, other("0003", "ORD", "MSP", 11*60+46, "Z3"))
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {615, 615}}), Options{Calm: true})
	got := fates(p, m)
	if a := got["11"]; a.Queue != 3 || a.DepDelay != 615 || a.ArrDelay != 618 {
		t.Fatalf("UA11 waits 3 minutes for the runway, and lands 618 minutes late: %+v", a)
	}
	if a := got["22"]; !a.ForCrew() || a.Reason != "crew: the crew is 553 minutes late off UA11" || a.Kept != "" {
		t.Errorf("UA22 is cancelled for a crew that is 553 minutes late: %+v", a)
	}
	if a := got["12"]; a.Cancelled || a.Kept != "" || a.DutyTail != "N2" || a.LateAircraft != 468 || !a.Extended {
		t.Errorf("UA12 leaves at 2048 with the crew of N2, on the extension: %+v", a)
	}
	if a := got["3"]; a.Queue != -2 {
		t.Errorf("ZZ3 waits 2 minutes less than its schedule has: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 1 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 1 and 0", again, gaveUp)
	}
	p.Update(m.Flights[0], func(*Flight) {})
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
}

// outAndBack is the world of the crews with a first aircraft that is at
// Chicago when the day begins:
//
//	N1: UA11 ORD-MKE 0800-0845, UA13 MKE-ORD 0915-1000, UA12 ORD-DEN 1300-1500,
//	    UA14 DEN-ORD 1530-1730, UA16 ORD-MKE 1800-1845
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//
// The crew of N1 flies UA11 and UA13 and takes UA22. The crew of N2 flies
// UA21 and takes UA12, UA14 and UA16.
func outAndBack() *world.Manifest {
	m := crewWorld("DEN")
	n2 := append([]world.Flight(nil), m.Flights[2:]...)
	m.Flights = append([]world.Flight{
		leg738("0011", "ORD", "MKE", 8*60, 8*60+45, "N1"),
		leg738("0013", "MKE", "ORD", 9*60+15, 10*60, "N1"),
		m.Flights[1],
		leg738("0014", "DEN", "ORD", 15*60+30, 17*60+30, "N1"),
		leg738("0016", "ORD", "MKE", 18*60, 18*60+45, "N1"),
	}, n2...)
	return m
}

// A crew whose legs did not leave the station is at the station.
//
// As scheduled, UA22 is in the duty of N1 and UA12, UA14 and UA16 are in
// the duty of N2.
//
// Operations cancel UA11. N1 stays at Chicago, and UA13 has no aircraft.
// The crew of N1 is at Chicago, where its next leg begins: it is not a
// crew that does not come. It takes UA22 on time, as scheduled, and the
// crew of N2 takes UA12 on N1.
//
// Operations cancel UA12 too. UA12 is then free, and the crew of N2 could
// keep N2. UA22 does not want that crew: it has the crew of N1.
func TestACrewWhoseLegsDidNotLeaveTheStationIsThere(t *testing.T) {
	m := outAndBack()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true})
	got := fates(p, m)
	for n, tail := range map[string]string{"11": "", "13": "", "22": "N1", "21": "", "12": "N2", "14": "N2", "16": "N2"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 || a.Duty != 1 || a.DutyTail != tail {
			t.Fatalf("as scheduled UA%s is on time in duty 1 of %q: %+v", n, tail, a)
		}
	}
	cancel := map[string]string{Key(flightOf(t, m, "UA0011")): "cancelled by operations"}
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Cancel: cancel})
	first, last := pairOf(t, p, m)
	if first.Kept != "" || first.Cancelled || first.DepDelay != 0 || first.Reserve {
		t.Errorf("UA22 leaves on time with the crew of N1: %+v", first)
	}
	if last.Kept != "" || last.Cancelled || last.DepDelay != 0 || last.Reserve {
		t.Errorf("UA12 leaves on time with the crew of N2: %+v", last)
	}
	if a := fates(p, m)["13"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA13 has no aircraft: %+v", a)
	}
	cancel[Key(flightOf(t, m, "UA0012"))] = "cancelled by operations"
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Cancel: cancel})
	if first, _ = pairOf(t, p, m); first.Kept != "" || first.Cancelled || first.DepDelay != 0 || first.Reserve {
		t.Errorf("with UA12 cancelled, UA22 leaves on time with the crew of N1: %+v", first)
	}
}

// A duty with no crew is a crew that does not come, and a leg of such a
// duty does not fly.
//
// The roster names nobody for duty 1 of N1, and no reserve answers. UA11
// and UA13 are cancelled for crew, and N1 stays at Chicago. Operations
// cancel UA12, so UA12 is free. The crew of N2 keeps N2, and UA22 leaves
// on time with it.
//
// UA14 and UA16 are then legs of duty 1 of N1, which has no crew. UA14
// has no aircraft: N1 is at Chicago. N1 is there for UA16, and UA16 is
// cancelled for crew with the roster's reason. The roster is told nothing
// of the legs of a duty that has no crew.
func TestALegOfADutyWithNoCrewDoesNotFlyOnAKeptAircraft(t *testing.T) {
	m := outAndBack()
	s := &crewStaff{unstaffed: "UA/N1/1", answer: func(DutyRef) bool { return false }}
	cancel := map[string]string{Key(flightOf(t, m, "UA0012")): "cancelled by operations"}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Staff: s, Cancel: cancel})
	const reason = "crew: no legal captain at ORD for the 0800 duty"
	first, last := pairOf(t, p, m)
	if first.Kept != KeptAbsent || first.Cancelled || first.DepDelay != 0 || first.Reserve {
		t.Errorf("UA22 leaves on time with the crew that came in on N2: %+v", first)
	}
	if last.Kept != KeptOther || last.Reason != "cancelled by operations" {
		t.Errorf("UA12 is cancelled by operations: %+v", last)
	}
	got := fates(p, m)
	for _, n := range []string{"11", "13", "16"} {
		if a := got[n]; !a.ForCrew() || a.Reason != reason {
			t.Errorf("UA%s is cancelled for crew with the roster's reason: %+v", n, a)
		}
	}
	if a := got["14"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Errorf("UA14 has no aircraft: %+v", a)
	}
	for _, d := range s.flown {
		if d.ID() == "UA/N1/1" {
			t.Errorf("the roster was told the legs of duty 1 of N1, which has no crew: %v", d.Keys)
		}
	}
}

// ferryWorld is a world of the crews in which the crew of N1 can fly a
// ferry before it comes to Chicago, with the hub at Seattle: no reserve
// answers at a station of these flights.
//
//	N1: UA11 ORD-MKE 0800-0845, UA13 MKE-ORD 0915-1000, and the legs later
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
//
// The crew of N1 flies UA11 and UA13 and takes UA22. The crew of N2 flies
// UA21 and takes the later legs of N1.
//
// ferried is the day of the tests on it. Operations cancel UA11 and UA21.
// The crew of N1 is with N1 at Chicago, and flies it empty to Milwaukee at
// 0805, 100 minutes. N1 turns in 30 minutes: UA13 leaves at 1015 and lands
// at 1100. The crew of N2 is at New York, and N2 with it. UA22 has no
// aircraft, and is free. Nobody comes for the next leg of N1.
func ferryWorld(later ...world.Flight) *world.Manifest {
	m := crewWorld("SEA")
	n2 := append([]world.Flight(nil), m.Flights[2:]...)
	m.Flights = append([]world.Flight{
		leg738("0011", "ORD", "MKE", 8*60, 8*60+45, "N1"),
		leg738("0013", "MKE", "ORD", 9*60+15, 10*60, "N1"),
	}, later...)
	m.Flights = append(m.Flights, n2...)
	return m
}

func ferried(t *testing.T, m *world.Manifest) map[string]Flight {
	t.Helper()
	cancel := map[string]string{}
	for _, n := range []string{"UA0011", "UA0021"} {
		cancel[Key(flightOf(t, m, n))] = "cancelled by operations"
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Cancel: cancel})
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "MKE", Dep: 8*60 + 5, Block: 100}, -1)
	if fe.Failed != "" || fe.Reserve || fe.Out != 8*60+5 || fe.In != 9*60+45 {
		t.Fatalf("the crew of N1 flies the ferry from 0805 to 0945: %+v", fe)
	}
	got := fates(p, m)
	if a := got["13"]; a.Cancelled || a.LateAircraft != 60 || a.ArrDelay != 60 {
		t.Fatalf("UA13 leaves at 1015 and lands at 1100: %+v", a)
	}
	if a := got["22"]; a.Reason != "no aircraft: N2 is at LGA" {
		t.Fatalf("UA22 has no aircraft: %+v", a)
	}
	return got
}

// A ferry that a crew flew is in the check of the leg that the crew would
// keep its aircraft for. A crew that reports at 0700 flies 9 hours at the
// most (Table A of 14 CFR Part 117).
//
// UA12 is ORD-DEN 1200-1850, 410 minutes. The crew of N1 has flown the
// ferry and UA13, 145 minutes. With UA12 it would fly 555 minutes: it
// cannot keep N1. UA12 does not want it, and is cancelled, because its
// crew is at New York. Without the ferry the crew would fly 455 minutes.
func TestAFerryIsInTheCheckOfACrewThatWouldKeepItsAircraft(t *testing.T) {
	got := ferried(t, ferryWorld(leg738("0012", "ORD", "DEN", 12*60, 18*60+50, "N1")))
	if a := got["12"]; a.Kept != "" || !a.ForCrew() || a.Reason != "crew: the crew is at LGA" {
		t.Errorf("the crew of N1 cannot keep N1, and UA12 is cancelled for its crew at New York: %+v", a)
	}
}

// A crew that keeps its aircraft has the ferry that it flew in its duty.
//
// UA12 is ORD-DEN 1200-1520, 200 minutes, and UA14 is DEN-ORD 1600-1930,
// 210 minutes. The crew of N1 has flown the ferry and UA13, 145 minutes.
// With UA12 it flies 345 minutes: it keeps N1, and UA12 leaves on time.
// With UA14 it would fly 555 minutes, more than 9 hours: UA14 is cancelled
// for the limit. Without the ferry the crew would fly 455 minutes.
func TestACrewThatKeepsItsAircraftHasTheFerryThatItFlew(t *testing.T) {
	got := ferried(t, ferryWorld(leg738("0012", "ORD", "DEN", 12*60, 15*60+20, "N1"), leg738("0014", "DEN", "ORD", 16*60, 19*60+30, "N1")))
	if a := got["12"]; a.Kept != KeptAbsent || a.Cancelled || a.DepDelay != 0 || a.DutyTail != "" {
		t.Errorf("UA12 leaves on time with the crew that came in on N1: %+v", a)
	}
	if a := got["14"]; !a.ForCrew() || !strings.HasPrefix(a.Reason, "crew duty limit: ") {
		t.Errorf("UA14 is cancelled for the limit of the crew of N1: %+v", a)
	}
}

// A crew that keeps its aircraft is where it is. Operations cancel UA11,
// and the crew of N1 is at Boston with N1. The crew of N2 keeps N2, and
// UA12 and UA14 are legs of duty 1 of N1 again. UA12 has no aircraft.
//
// N3 lands at Denver at 1400, and a swap gives it UA14, DEN-ORD 1600-1800,
// in place of N1. UA14 then has an aircraft. Its crew is at Boston, no
// reserve answers at Denver, and UA14 is cancelled for crew.
func TestACrewThatKeptItsAircraftIsWhereItIs(t *testing.T) {
	m := crewWorld("SEA")
	m.Flights = append(m.Flights, leg738("0014", "DEN", "ORD", 16*60, 18*60, "N1"), leg738("0031", "SEA", "DEN", 11*60, 14*60, "N3"))
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, Cancel: map[string]string{Key(m.Flights[0]): "cancelled by operations"}})
	if _, err := p.SwapFrom(m, "UA", "N1", "N3", -1, 15*60+30); err != nil {
		t.Fatal(err)
	}
	if got := p.Aircraft(flightOf(t, m, "UA0014")); got != "N3" {
		t.Fatalf("UA14 has the aircraft %s, want N3", got)
	}
	first, last := pairOf(t, p, m)
	if first.Kept != KeptAbsent || first.Cancelled || first.DepDelay != 0 {
		t.Errorf("UA22 leaves on time with the crew that came in on N2: %+v", first)
	}
	if last.Kept != KeptOther || last.Reason != "no aircraft: N1 is at BOS" {
		t.Errorf("UA12 has no aircraft: %+v", last)
	}
	if a := fates(p, m)["14"]; !a.ForCrew() || a.Reason != "crew: the crew is at BOS" || a.DutyTail != "" {
		t.Errorf("UA14 is a leg of duty 1 of N1, and is cancelled for its crew at Boston: %+v", a)
	}
}

// The airports that cannot begin again say so. This is the day on which
// UA22 has another time than the time at which the airports worked it
// (TestTheAirportsBeginAgainWhenALegHasAnotherTime), with no pass after
// the first.
func TestTheAirportsSayThatTheyGaveUp(t *testing.T) {
	defer func(n int) { maxPasses = n }(maxPasses)
	maxPasses = 0
	m := crewWorld("DEN")
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
	other := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "ZZ", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "320"}
	}
	m.Flights[0].From, m.Flights[0].DepMin, m.Flights[0].BlockMin = "MKE", 9*60+15, 45
	m.Flights = append([]world.Flight{other("0001", "MKE", "MSP", 9*60+15, "Z1"), other("0002", "ORD", "MSP", 13*60+13, "Z2")}, m.Flights...)
	late := delays(map[string][2]int{"0011": {156, 156}})
	p := BuildWith(m, testDay, late, Options{Calm: true})
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 1 {
		t.Errorf("the airports began again %d times and gave up %d times, want 0 and 1", again, gaveUp)
	}
	// The count is of the plan from its first day. The next day is the
	// same day, and the airports give up 1 time more.
	p.Rebuild(m, late)
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 2 {
		t.Errorf("after the next day the airports began again %d times and gave up %d times, want 0 and 2", again, gaveUp)
	}
}

// The airports do not begin again for what the desk does for a night
// rule. On 24 December 2026 a world showed this with 2 flights of Pegasus
// at Istanbul, and the airports gave up 35 times in 1 day.
//
// This is the world of the night rule at Santa Ana (nightWorld), where a
// flight that lands after 2330 local cannot land. UA3 is DEN-SNA on N3,
// and UA8 is DEN-ONT 0500-0740 on N8. A swap gives N3 the legs of N8 from
// 0410: N3 flies UA3 and then UA8. UA3 leaves 80 minutes late, at 0520.
// The lines are worked in the order of the schedule: N3 flies UA3 to
// Santa Ana, and UA8 has no aircraft at Denver.
//
// The airports work UA3 at 0520. It would land at 2355 local, the desk
// cancels it, and N3 stays at Denver. UA8 then has its aircraft and
// leaves at 0500: before the event that the airports work. The desk's
// answers for a night rule are worked out again in each pass, so a pass
// that began again would come to the same event with the same answer.
// The airports work UA8 then, and do not begin again.
func TestTheAirportsDoNotBeginAgainForANightRule(t *testing.T) {
	m := nightWorld()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0008", From: "DEN", To: "ONT", DepMin: 300, ArrMin: 460, BlockMin: 160, Tail: "N8", Equipment: "738"})
	p := nightPlan(m, map[string][2]int{"0003": {80, 80}})
	if _, err := p.SwapFrom(m, "UA", "N3", "N8", -1, 250); err != nil {
		t.Fatal(err)
	}
	if got := p.Aircraft(flightOf(t, m, "UA0008")); got != "N3" {
		t.Fatalf("UA8 has the aircraft %s, want N3", got)
	}
	p.Surface(m, -1)
	got := fates(p, m)
	if a := got["3"]; !a.ForCurfew() || a.Reason != "curfew at SNA: the flight cannot land there for 425 minutes" {
		t.Errorf("UA3 would land at 2355 local and is cancelled: %+v", a)
	}
	if a := got["8"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA8 leaves on time with N3: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 0 and 0", again, gaveUp)
	}
	if changed := p.Surface(m, -1); len(changed) != 0 {
		t.Errorf("the airports worked again changed %v", changed)
	}
}

// The airports do not begin again for a flight that they cancelled. UA3
// leaves 55 minutes late and would land at Santa Ana at 2330 local: the
// desk cancels it at 0455, and N3 stays at Denver. N3 has a later leg
// here, UA6 DEN-ONT 0950-1230, which leaves 10 minutes late, at 1000, with
// the 2 flights that the schedule has there at 1000. It waits for the
// runway more than its schedule has, and its line is worked again. UA3 is
// on that line, and is as the airports left it.
func TestTheAirportsDoNotBeginAgainForAFlightThatTheyCancelled(t *testing.T) {
	m := nightWorld()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0006", From: "DEN", To: "ONT", DepMin: 590, ArrMin: 750, BlockMin: 160, Tail: "N3", Equipment: "738"})
	p := nightPlan(m, map[string][2]int{"0003": {55, 55}, "0006": {10, 10}})
	got := fates(p, m)
	if a := got["3"]; !a.ForCurfew() {
		t.Errorf("UA3 is cancelled for the night rule: %+v", a)
	}
	if a := got["6"]; a.Cancelled || a.Queue <= 0 {
		t.Errorf("UA6 leaves, and waits for the runway more than its schedule has: %+v", a)
	}
	if again, gaveUp := p.SurfacePasses(); again != 0 || gaveUp != 0 {
		t.Errorf("the airports began again %d times and gave up %d times, want 0 and 0", again, gaveUp)
	}
}

// The plan that cannot work a line again for its crews says so. This is a
// day on which the plan may work no line again.
//
// UA11 lands 156 minutes late, and the roster finds its crew over a limit
// with UA12. The plan works the legs in the order of their times. At UA22
// the line of N1 has said nothing of UA12: UA22 takes it as free, and the
// crew of N2 keeps N2. At UA12 the crew of N1 cannot fly the leg, and
// UA12 is not free. The line of N2 must be worked again, and the plan
// gives up on it 1 time. The count is of the plan from its first day: the
// next day is the same day, and the count is 2.
func TestThePlanSaysThatItGaveUpOnALine(t *testing.T) {
	defer func(n int) { maxFollow = n }(maxFollow)
	maxFollow = 0
	m := crewWorld("ORD")
	late := delays(map[string][2]int{"0011": {156, 156}})
	s := &crewStaff{table: true, illegal: overWith("UA/N1/1", "UA12/ORD")}
	p := BuildWith(m, testDay, late, Options{Calm: true, NoAirports: true, Staff: s})
	if n := p.FollowDrops(); n != 1 {
		t.Errorf("the plan gave up on a line %d times, want 1", n)
	}
	p.Rebuild(m, late)
	if n := p.FollowDrops(); n != 2 {
		t.Errorf("after the next day the plan gave up on a line %d times, want 2", n)
	}
}

// A flight that is put back flies with the crew that came in on its
// aircraft, where the crew that was to take it kept another aircraft.
//
// UA11 lands 156 minutes late, at 1236, and its crew would be 91 minutes
// late for UA22. At 0600 a seat cancels UA12. The crew of N2 was to take
// UA12: it keeps N2, and UA22 leaves on time. At 0610 the seat puts UA12
// back. The crew of N1 comes in at 1236 and flies it: N1 turns in 30
// minutes, and UA12 leaves at 1306. UA22 is as it was, and the answer has
// UA12 alone.
//
// The same at 1200, when UA22 has left with the crew of N2: UA12 follows
// the leg that has left, and flies with the crew of N1.
func TestAFlightThatIsPutBackFliesWithTheCrewThatKeptItsAircraft(t *testing.T) {
	for _, at := range []int{370, 12 * 60} {
		m := crewWorld("DEN")
		p := crewPlan(m, delays(map[string][2]int{"0011": {156, 156}}))
		heardCancelled(p, m, m.Flights[1], 360)
		if first, last := pairOf(t, p, m); first.Kept != KeptLate || first.DepDelay != 0 || last.Kept != KeptOther || last.Reason != "cancelled by operations" {
			t.Fatalf("with UA12 cancelled the crew of N2 keeps N2: UA22 %+v, UA12 %+v", first, last)
		}
		if at > 11*60+45 && !p.Depart(m.Flights[3], 11*60+45) {
			t.Fatal("the plan did not let UA22 leave at 1145")
		}
		changed, err := p.Reinstate(m, m.Flights[1], 0, at, 45)
		if err != nil {
			t.Fatalf("at %d: %v", at, err)
		}
		if got := numbers(changed); got != "12" {
			t.Errorf("at %d the legs that changed are %q, want UA12", at, got)
		}
		first, last := pairOf(t, p, m)
		if first.Kept != KeptLate || first.DepDelay != 0 || first.Cancelled {
			t.Errorf("at %d UA22 is as it was: %+v", at, first)
		}
		if last.Kept != KeptOther || last.Cancelled || last.LateAircraft != 6 || last.DepDelay != 6 || last.LateCrew != 0 {
			t.Errorf("at %d UA12 leaves at 1306 with the crew that came in on N1: %+v", at, last)
		}
		for _, tail := range []string{"N1", "N2"} {
			if again := p.Replan(m, "UA", tail, at); len(again) != 0 {
				t.Errorf("at %d the line of %s worked again changed %q", at, tail, numbers(again))
			}
		}
	}
}

// A flight that is not put back leaves the crews as they were.
//
// UA11 lands 156 minutes late, and its crew would be 91 minutes late for
// UA22. At 0600 a seat cancels UA12, so UA12 is free: the crew of N2
// keeps N2, and UA22 leaves on time. The roster finds each of the 2 crews
// over a limit with UA12, and no reserve answers.
//
// At 0610 the seat puts UA12 back. The crew that came in on N1 cannot fly
// it, so UA12 is not free while the plan tries it, and the crews change
// as scheduled: UA22 waits 91 minutes for the crew of N1. The crew of N2
// cannot fly UA12, and the plan cancels UA12 again. The day then goes
// back to what it was: UA12 is cancelled by operations and is free, the
// crew of N2 keeps N2, and UA22 leaves on time. What each line says of
// its own leg is as it was too.
//
// The airports are as they were too. ZZ2 leaves Chicago at 1315. While
// the plan tries UA12, UA22 asks for the runway at 1316 behind it, and
// waits 2 minutes. Back at 1145, it has no wait.
func TestAFlightThatIsNotPutBackLeavesTheCrewsAsTheyWere(t *testing.T) {
	m := crewWorld("DEN")
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "ZZ", Hub: "MKE"})
	m.Flights = append(m.Flights, world.Flight{Carrier: "ZZ", Number: "0002", From: "ORD", To: "MSP", DepMin: 13*60 + 15, ArrMin: 15*60 + 15, BlockMin: 120, Tail: "Z2", Equipment: "320"})
	s := &crewStaff{table: true, answer: func(DutyRef) bool { return false }, illegal: func(d DutyRef) bool {
		return d.Keys[len(d.Keys)-1] == "UA12/ORD"
	}}
	p := BuildWith(m, testDay, delays(map[string][2]int{"0011": {156, 156}}), Options{Calm: true, Staff: s})
	heardCancelled(p, m, m.Flights[1], 360)
	p.Surface(m, 360)
	if first, last := pairOf(t, p, m); first.Kept != KeptLate || first.DepDelay != 0 || last.Kept != KeptOther || last.Reason != "cancelled by operations" {
		t.Fatalf("with UA12 cancelled the crew of N2 keeps N2: UA22 %+v, UA12 %+v", first, last)
	}
	was, said := fates(p, m), p.Snapshot(m).Crews
	_, err := p.Reinstate(m, m.Flights[1], 0, 370, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "crew duty limit: over a limit" {
		t.Fatalf("the plan cancels UA12 again for its crew: %v", err)
	}
	if got := fates(p, m); !reflect.DeepEqual(got, was) {
		t.Errorf("the day was %+v and is %+v", was, got)
	}
	if got := p.Snapshot(m).Crews; !reflect.DeepEqual(got, said) {
		t.Errorf("the crews were %+v and are %+v", said, got)
	}
	for _, tail := range []string{"N1", "N2"} {
		if changed := p.Replan(m, "UA", tail, 370); len(changed) != 0 {
			t.Errorf("the line of %s worked again changed %q", tail, numbers(changed))
		}
	}
	if n := p.FollowDrops(); n != 0 {
		t.Errorf("the plan gave up on a line %d times", n)
	}
}
