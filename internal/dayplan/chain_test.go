package dayplan

import (
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/crew"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The tests of the chains: an aircraft and a crew are where their last
// legs left them, and at the minute at which those legs landed. Each world
// here is 1 carrier with its hub at ORD, 2 aircraft of 1 type and no
// roster: a duty has a crew, and a reserve is on call at the hub.

func chainLeg(n, tail, from, to string, dep, arr int) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
}

func chainPlan(late map[string]int, legs ...world.Flight) (*Plan, *world.Manifest) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: legs}
	own := func(f world.Flight, _ time.Time) (int, int) { return late[f.Number], late[f.Number] }
	return BuildWith(m, testDay, own, Options{Calm: true, NoAirports: true, NoDefects: true}), m
}

// leave is the world's loop at a minute: each flight whose time has come
// leaves.
func leave(p *Plan, m *world.Manifest, now int) {
	for _, f := range m.Flights {
		p.Depart(f, now)
	}
}

// 2 swaps do not move an aircraft (item 5 of the list of 31 December
// 2026).
//
//	N1: UA1 ORD-BOS 0800-1000, UA2 BOS-ORD 1100-1300, UA3 ORD-BOS 1400-1600, UA4 BOS-ORD 1700-1900
//	N2: UA5 ORD-DEN 0700-0900, UA6 DEN-ORD 0945-1215, UA7 ORD-DEN 1800-2030
//
// At 1030 N1 and N2 are swapped: N2 has UA2, UA3 and UA4, and N1 has UA7.
// N2 lands at ORD at 1215, and UA2 leaves BOS: UA2 has no aircraft, and
// the world hears its cancellation. At 1330 the 2 are swapped again. A
// cancellation that the world has heard is final: UA2 stays with N2. N1
// has UA3 and UA4 again, and N2 has UA7.
//
// N1 flew UA1 to BOS and no leg after it: N1 is at BOS. UA3 leaves ORD at
// 1400 and has no aircraft. UA4 leaves BOS at 1700 with N1 and with the
// crew of UA1, who are at BOS too. N2 is at ORD and flies UA7 on time.
// Until 31 December 2026 the plan had N1 at ORD for UA3: UA1 and UA3 are
// of 1 line, and the plan took the gap between them for a positioning
// flight that the schedule does not have. The leg between them is UA2,
// which the swap gave to another aircraft.
func TestTwoSwapsDoNotMoveAnAircraft(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "ORD", "BOS", 480, 600), chainLeg("0002", "N1", "BOS", "ORD", 660, 780),
		chainLeg("0003", "N1", "ORD", "BOS", 840, 960), chainLeg("0004", "N1", "BOS", "ORD", 1020, 1140),
		chainLeg("0005", "N2", "ORD", "DEN", 420, 540), chainLeg("0006", "N2", "DEN", "ORD", 585, 735),
		chainLeg("0007", "N2", "ORD", "DEN", 1080, 1230))
	leave(p, m, 630)
	if _, err := p.Swap(m, "UA", "N1", "N2", 630); err != nil {
		t.Fatal(err)
	}
	if a := fates(p, m)["2"]; a.Reason != "no aircraft: N2 is at ORD" {
		t.Fatalf("after the first swap UA2 has %+v", a)
	}
	p.Announce(m, m.Flights[1], 630)
	leave(p, m, 810)
	if _, err := p.Swap(m, "UA", "N1", "N2", 810); err != nil {
		t.Fatal(err)
	}
	got := fates(p, m)
	if a := p.Aircraft(m.Flights[2]); a != "N1" {
		t.Fatalf("UA3 has %s after the 2 swaps, want N1", a)
	}
	if a := got["3"]; a.Reason != "no aircraft: N1 is at BOS" {
		t.Errorf("N1 is at BOS, and UA3 leaves ORD: %+v", a)
	}
	if a := got["4"]; a.Cancelled || a.DepDelay != 0 || p.Aircraft(m.Flights[3]) != "N1" {
		t.Errorf("UA4 leaves BOS at 1700 with N1, which is there: %+v with %s", a, p.Aircraft(m.Flights[3]))
	}
	if a := got["7"]; a.Cancelled || a.DepDelay != 0 || p.Aircraft(m.Flights[6]) != "N2" {
		t.Errorf("UA7 leaves ORD at 1800 with N2, which is there: %+v with %s", a, p.Aircraft(m.Flights[6]))
	}
	// The list of the aircraft has N1 where the plan has it.
	for _, tl := range p.Fleet(m, "UA", 810) {
		if tl.Tail == "N1" && (tl.At != "BOS" || len(tl.Next) != 1 || tl.Next[0].Number != "0004") {
			t.Errorf("the list has N1 at %s with the next legs %v, want BOS and UA4", tl.At, tl.Next)
		}
	}
}

// A line whose legs do not join keeps its gap: the plan takes it for a
// positioning flight that the schedule does not have, when the aircraft
// flew the leg before the gap. N1 flies UA1 to BOS, and the line's next
// leg, UA3, leaves ORD: it flies on time.
func TestAGapOfTheScheduleIsStillAPositioning(t *testing.T) {
	p, m := chainPlan(nil, chainLeg("0001", "N1", "ORD", "BOS", 480, 600), chainLeg("0003", "N1", "ORD", "BOS", 840, 960))
	if a := fates(p, m)["3"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA3 after a gap of the schedule: %+v", a)
	}
	leave(p, m, 630)
	p.Replan(m, "UA", "N1", 630)
	if a := fates(p, m)["3"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA3 after a gap of the schedule, with UA1 gone: %+v", a)
	}
	if tl := p.Fleet(m, "UA", 630)[0]; len(tl.Next) != 1 || tl.Next[0].Number != "0003" {
		t.Errorf("the list has N1 with the next legs %v, want UA3", tl.Next)
	}
}

// A late leg that gets another aircraft does not leave in the past (item
// 4).
//
//	N1: UA1 ORD-LAX 0500-0900, UA9 LAX-BOS 0930-1330, UA2 BOS-ORD 1430-1630
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1700-2030
//
// UA1 and UA9 are 8 hours of flying, the most for a report at 0400: UA2
// is a duty of its own, and its crew is at BOS. UA9 leaves 100 minutes
// late, at 1110, and is at BOS at 1510. UA2 waits for N1 and its turn of
// 30 minutes: it leaves at 1540, 70 minutes late.
//
// At 1500 N1 and N2 are swapped. N2 has been at BOS since 0930, and UA2
// has it. UA2 was at its gate at 1500 and cannot leave before 1500, the
// minute of the swap: the present minute is not the past. It leaves at
// 1500, 30 minutes late, and the 30 minutes are those that it waited for
// its first aircraft. Until 31 December 2026 the plan had it leave at
// 1430, 30 minutes before the swap.
func TestALateLegThatGetsAnotherAircraftDoesNotLeaveInThePast(t *testing.T) {
	p, m := chainPlan(map[string]int{"0009": 100},
		chainLeg("0001", "N1", "ORD", "LAX", 300, 540), chainLeg("0009", "N1", "LAX", "BOS", 570, 810), chainLeg("0002", "N1", "BOS", "ORD", 870, 990),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 1020, 1230))
	two, six := m.Flights[2], m.Flights[4]
	if a := p.Of(two); a.Cancelled || a.DepDelay != 70 || a.LateAircraft != 70 {
		t.Fatalf("before the swap UA2 waits 70 minutes for N1: %+v", a)
	}
	leave(p, m, 900)
	if p.Of(two).Left {
		t.Fatal("UA2 has left at 1500, 40 minutes before its time")
	}
	if _, err := p.Swap(m, "UA", "N1", "N2", 900); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(two); p.Aircraft(two) != "N2" || a.Cancelled || a.DepDelay != 30 || a.LateAircraft != 30 || a.ArrDelay != 30 {
		t.Errorf("UA2 with N2 leaves at 1500, 30 minutes late: %+v with %s", a, p.Aircraft(two))
	}
	if a := p.Of(six); p.Aircraft(six) != "N1" || a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA6 with N1, which is at BOS at 1510, leaves at 1700: %+v with %s", a, p.Aircraft(six))
	}
	// The plan made again at 1500 has the same times.
	p.Replan(m, "UA", "N1", 900)
	if a := p.Of(two); a.DepDelay != 30 || a.LateAircraft != 30 {
		t.Errorf("UA2 after the plan was made again at 1500: %+v", a)
	}
	// A leg that has not left is not held before the day begins.
	q, m2 := chainPlan(nil, chainLeg("0001", "N1", "ORD", "BOS", 480, 600))
	q.Replan(m2, "UA", "N1", -1)
	if a := q.Of(m2.Flights[0]); a.DepDelay != 0 {
		t.Errorf("a leg that is worked again before the day: %+v", a)
	}
}

// After a swap a leg waits for its crew, who are on the other aircraft
// (item 6).
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1500-1830
//
// UA1 and UA2 are 1 duty. UA1 leaves 100 minutes late, at 0840, and is at
// BOS at 1040. At 0940 N1 and N2 are swapped: UA2 has N2, which has been
// at BOS since 0930 and has turned at 1000. The crew of UA2 is in the air
// on UA1 until 1040, and needs 40 minutes from N1 to N2 (CrewConnect): it
// is at N2 at 1120. UA2 leaves at 1120, 80 minutes late for its crew. 80
// minutes are less than the callout of a reserve, and the desk waits.
// Until 31 December 2026 the plan had UA2 leave at 1000, with a crew that
// was in the air for 40 minutes more.
func TestAfterASwapALegWaitsForItsCrew(t *testing.T) {
	legs := []world.Flight{chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 900, 1110)}
	p, m := chainPlan(map[string]int{"0001": 100}, legs...)
	two := m.Flights[1]
	if a, b := p.Of(m.Flights[0]), p.Of(two); a.Duty != 1 || b.Duty != 1 || b.DepDelay != 70 || b.LateAircraft != 70 {
		t.Fatalf("before the swap UA1 and UA2 are 1 duty, and UA2 waits 70 minutes for N1: %+v, %+v", a, b)
	}
	leave(p, m, 580)
	if _, err := p.Swap(m, "UA", "N1", "N2", 580); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(two); p.Aircraft(two) != "N2" || a.Cancelled || a.LateCrew != 80 || a.LateAircraft != 0 || a.DepDelay != 80 || a.ArrDelay != 80 || a.Reserve {
		t.Errorf("UA2 with N2 waits 80 minutes for its crew, to 1120: %+v with %s", a, p.Aircraft(two))
	}
	if a := p.Of(m.Flights[3]); a.Cancelled || a.DepDelay != 0 || p.Aircraft(m.Flights[3]) != "N1" {
		t.Errorf("UA6 with N1 leaves on time: %+v", a)
	}
	// A crew that is on the leg's own aircraft needs no connection. With no
	// swap, UA2 leaves when N1 has turned: at 1110.
	p, m = chainPlan(map[string]int{"0001": 100}, legs...)
	leave(p, m, 580)
	p.Replan(m, "UA", "N1", 580)
	if a := p.Of(m.Flights[1]); a.LateCrew != 0 || a.DepDelay != 70 {
		t.Errorf("with no swap UA2 waits 70 minutes for N1 and none for its crew: %+v", a)
	}
	// UA1 leaves 150 minutes late and is at BOS at 1130: its crew is at N2
	// at 1210, 130 minutes after the time of UA2. That is more than the 90
	// minutes of a callout, BOS is no crew base, and no reserve answers:
	// the desk waits, as it waits no more than MaxCrewWait, 180 minutes.
	p, m = chainPlan(map[string]int{"0001": 150}, legs...)
	leave(p, m, 580)
	p.Swap(m, "UA", "N1", "N2", 580) //nolint:errcheck
	if a := p.Of(m.Flights[1]); a.Cancelled || a.LateCrew != 130 || a.DepDelay != 130 {
		t.Errorf("UA2 waits 130 minutes for its crew: %+v", a)
	}
	// UA1 leaves 250 minutes late, at 1110, and is at BOS at 1310. The swap
	// is at 1140. The crew of UA2 is at N2 at 1350, and UA2 waits 230
	// minutes for it. UA2 was at its gate at 1140 and could leave at 1140
	// at the earliest: the desk holds the crew's lateness against that
	// minute. 130 minutes are less than the 180 of MaxCrewWait, and UA2 is
	// not cancelled.
	p, m = chainPlan(map[string]int{"0001": 250}, legs...)
	leave(p, m, 700)
	p.Swap(m, "UA", "N1", "N2", 700) //nolint:errcheck
	if a := p.Of(m.Flights[1]); a.Cancelled || a.LateAircraft != 0 || a.LateCrew != 230 || a.DepDelay != 230 {
		t.Errorf("UA2 after a swap at 1140 waits to 1350 for its crew: %+v", a)
	}
}

// A leg is not put back behind its aircraft (item 12).
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 0945-1145, UA3 ORD-BOS 1230-1430, UA4 BOS-ORD 1515-1715
//
// The 4 legs are 1 duty. At 0800 a seat cancels UA2. N1 stays at BOS, UA3
// has no aircraft, and UA4 leaves BOS at 1515 with N1 and its crew. At
// 1530 a seat puts UA2 back, 400 minutes late: it would leave BOS at 1625.
// N1 and the crew left BOS at 1515 on UA4, and are in the air until 1715.
// UA2 has no aircraft, and the plan is as it was. Until 31 December 2026
// the plan put UA2 back with N1 and that crew: it worked the legs in the
// order of the schedule, and had N1 at BOS for UA2 as it was after UA1.
func TestALegIsNotPutBackBehindItsAircraft(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 585, 705),
		chainLeg("0003", "N1", "ORD", "BOS", 750, 870), chainLeg("0004", "N1", "BOS", "ORD", 915, 1035))
	two := m.Flights[1]
	for n, a := range fates(p, m) {
		if a.Duty != 1 || a.Cancelled {
			t.Fatalf("UA%s is %+v, want 1 duty of 4 legs", n, a)
		}
	}
	leave(p, m, 480)
	p.Update(two, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 480)
	if got := fates(p, m); got["3"].Reason != "no aircraft: N1 is at BOS" || got["4"].Cancelled || got["4"].DepDelay != 0 {
		t.Fatalf("after the cancellation UA3 has %+v and UA4 %+v", got["3"], got["4"])
	}
	leave(p, m, 930)
	// The plan is made again at 1530. The reason of UA3 was true at 0800,
	// when N1 was on its way to BOS. N1 has left BOS on UA4 since, and the
	// reason says so now: the plan works a leg that it cancelled itself
	// again while the world has not heard the cancellation, whatever the
	// time of the leg. Until 31 December 2026 the plan took such a leg for
	// one that had left when its time had passed, and kept "N1 is at BOS".
	p.Replan(m, "UA", "N1", 930)
	was := fates(p, m)
	if !was["4"].Left || was["3"].Reason != "no aircraft: N1 left BOS at 1515 on UA4" {
		t.Fatalf("at 1530 UA4 has left with N1: UA4 %+v, UA3 %+v", was["4"], was["3"])
	}
	_, err := p.Reinstate(m, two, 400, 930, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "no aircraft: N1 left BOS at 1515 on UA4" {
		t.Fatalf("UA2 is put back behind N1: %v, and UA2 is %+v", err, p.Of(two))
	}
	// The error is the refusal of the flight's machine. The world has heard
	// no cancellation of UA2 in this test: the flight is uncovered.
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Error() != "flight UA0002 from BOS is uncovered and cannot be covered: no aircraft: N1 left BOS at 1515 on UA4. It can: swap, ferry, position, reserves, retime, reinstate, cancel." {
		t.Errorf("the refusal of the reinstatement: %v", no)
	}
	for n, a := range fates(p, m) {
		if a != was[n] {
			t.Errorf("after the reinstatement that was refused UA%s is %+v, and it was %+v", n, a, was[n])
		}
	}
	// Before UA3 and UA4 leave, UA2 can be put back. At 1200, 180 minutes
	// late, it leaves BOS at 1245 and is at ORD at 1445. UA3 leaves ORD when
	// N1 has turned, at 1515, 165 minutes late, and is at BOS at 1715. UA4
	// leaves BOS at 1745, 150 minutes late, and is at ORD at 1945. Its crew
	// reported at 0600: with the 15 minutes after the arrival the duty is
	// 14 hours. The limit with 4 legs is 12 hours, and 14 with the
	// extension: UA4 flies with the extension.
	p, m = chainPlan(nil,
		chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 585, 705),
		chainLeg("0003", "N1", "ORD", "BOS", 750, 870), chainLeg("0004", "N1", "BOS", "ORD", 915, 1035))
	leave(p, m, 480)
	p.Update(m.Flights[1], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 480)
	leave(p, m, 720)
	if _, err := p.Reinstate(m, m.Flights[1], 180, 720, 45); err != nil {
		t.Fatalf("UA2 is not put back at 1200: %v", err)
	}
	if got := fates(p, m); got["2"].DepDelay != 180 || got["3"].Cancelled || got["3"].DepDelay != 165 || got["4"].Cancelled || got["4"].DepDelay != 150 || !got["4"].Extended {
		t.Errorf("after the reinstatement at 1200: UA2 %+v, UA3 %+v, UA4 %+v", got["2"], got["3"], got["4"])
	}
}

// A leg is not put back behind its crew (item 12, with a swap).
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 0945-1145, UA3 ORD-BOS 1230-1430, UA4 BOS-ORD 1515-1715
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1800-2130
//
// The 4 legs of N1 are 1 duty. At 0800 a seat cancels UA2. At 0940 N1 and
// N2 are swapped: UA4 has N2, which is at BOS, and N1 has UA6. UA4 leaves
// BOS at 1515 with N2 and with the crew of the duty. At 1530 a seat puts
// UA2 back, 400 minutes late: it would leave BOS at 1625 with N1, which is
// at BOS. Its crew left BOS at 1515 on UA4, and UA2 is not put back.
// Until 31 December 2026 the plan put it back with that crew.
func TestALegIsNotPutBackBehindItsCrew(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 585, 705),
		chainLeg("0003", "N1", "ORD", "BOS", 750, 870), chainLeg("0004", "N1", "BOS", "ORD", 915, 1035),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 1080, 1290))
	two, four := m.Flights[1], m.Flights[3]
	leave(p, m, 480)
	p.Update(two, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 480)
	leave(p, m, 580)
	if _, err := p.Swap(m, "UA", "N1", "N2", 580); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(four); p.Aircraft(four) != "N2" || p.Aircraft(two) != "N1" || a.Cancelled || a.DepDelay != 0 || a.Duty != 1 {
		t.Fatalf("after the swap UA4 has %s and UA2 %s, and UA4 is %+v", p.Aircraft(four), p.Aircraft(two), a)
	}
	leave(p, m, 930)
	if !p.Of(four).Left {
		t.Fatal("UA4 has not left at 1530")
	}
	_, err := p.Reinstate(m, two, 400, 930, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "crew: the crew left BOS at 1515 on UA4" {
		t.Fatalf("UA2 is put back behind its crew: %v, and UA2 is %+v", err, p.Of(two))
	}
	if a := p.Of(two); !a.Cancelled || a.Reason != "cancelled by operations" {
		t.Errorf("after the reinstatement that was refused UA2 is %+v", a)
	}
}

// A swap that is tried and taken back leaves a late leg as it was (the
// root of item 7).
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200
//	N2: UA5 ORD-DEN 0600-0830, UA6 DEN-ORD 1400-1630
//
// UA1 leaves 240 minutes late and is at BOS at 1300: UA2 waits for N1, to
// 1330. At 1200 the desk tries a swap of N1 and N2. N2 is at DEN: with the
// swap UA2 has no aircraft, and UA6 has none either. The desk takes the
// swap back with the same swap. UA2 has N1 again and leaves at 1330.
//
// Until 31 December 2026 UA2 stayed with N2, cancelled. The plan had put
// it back to its own time, 1000, when it cancelled it. That time was
// before 1200, the second swap took the leg for one that had left, and
// did not move it.
func TestASwapThatIsTakenBackLeavesALateLegAsItWas(t *testing.T) {
	p, m := chainPlan(map[string]int{"0001": 240},
		chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720),
		chainLeg("0005", "N2", "ORD", "DEN", 360, 510), chainLeg("0006", "N2", "DEN", "ORD", 840, 990))
	two := m.Flights[1]
	leave(p, m, 720)
	p.Replan(m, "UA", "N1", 720)
	p.Replan(m, "UA", "N2", 720)
	was := fates(p, m)
	if a := was["2"]; a.Cancelled || a.DepDelay != 210 || a.LateAircraft != 210 {
		t.Fatalf("before the trial UA2 waits 210 minutes for N1: %+v", a)
	}
	if _, err := p.Swap(m, "UA", "N1", "N2", 720); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(two); a.Reason != "no aircraft: N2 is at DEN" || p.Aircraft(two) != "N2" {
		t.Fatalf("with the swap UA2 has N2, which is at DEN: %+v", a)
	}
	if _, err := p.Swap(m, "UA", "N1", "N2", 720); err != nil {
		t.Fatal(err)
	}
	for n, a := range fates(p, m) {
		if a != was[n] {
			t.Errorf("after the swap that was taken back UA%s is %+v, and it was %+v", n, a, was[n])
		}
	}
	if a := p.Aircraft(two); a != "N1" {
		t.Errorf("after the swap that was taken back UA2 has %s", a)
	}
}

// A ferry by tail and destination is for the next leg of its aircraft
// that has no aircraft there, and that leg waits for it (item 8).
//
//	N1: UA1 ORD-DEN 0600-0830, UA2 DEN-ORD 0915-1145
//
// At 0500 a seat cancels UA1. N1 stays at ORD, and UA2 has no aircraft. At
// 0845 a seat ferries N1 to DEN, with no flight named: the ferry can leave
// at 0930 and is at DEN at 1200. UA2 waits for it and its turn of 30
// minutes: it leaves at 1230, 195 minutes late. The crew of UA1 is with
// N1 and flies the ferry and UA2. Until 31 December 2026 the plan worked
// UA2 at 0915, before the ferry: UA2 stayed cancelled, and N1 flew to DEN
// for no leg.
func TestAFerryByTailIsForTheNextLegOfItsAircraft(t *testing.T) {
	p, m := chainPlan(nil, chainLeg("0001", "N1", "ORD", "DEN", 360, 510), chainLeg("0002", "N1", "DEN", "ORD", 555, 705))
	one, two := m.Flights[0], m.Flights[1]
	p.Update(one, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 300)
	if a := p.Of(two); a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("after the cancellation UA2 has %+v", a)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "DEN", Dep: 570, Block: 150}, 525)
	if fe.Failed != "" || fe.Out != 570 || fe.In != 720 || fe.Before != Key(two) || fe.Reserve {
		t.Fatalf("the ferry leaves at 0930 for UA2 with the crew of UA1: %+v", fe)
	}
	if a := p.Of(two); a.Cancelled || a.DepDelay != 195 || a.LateAircraft != 195 {
		t.Errorf("UA2 waits for the ferry and leaves at 1230: %+v", a)
	}
	// A ferry that names no flight, of an aircraft whose legs have their
	// aircraft, is for no leg.
	q, m2 := chainPlan(nil, chainLeg("0005", "N2", "BOS", "ORD", 60, 180))
	leave(q, m2, 300)
	if fe, _ := q.AddFerry(m2, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "BOS", Dep: 345, Block: 120}, 300); fe.Before != "" || fe.Failed != "" {
		t.Errorf("a ferry of an aircraft with no leg to come: %+v", fe)
	}
}

// The callout of the reserve pilots of a ferry stands when the plan is
// made again (item 9). N2 came to ORD, the hub, at 0300, and has no more
// legs and no crew with it. At 0500 a seat ferries it to BOS from 0545.
// Reserve pilots at the hub fly it, 90 minutes after the call at 0500: it
// leaves at 0630. The plan made again at 0530, at 0620 and at 0629 has it
// leave at 0630. Until 31 December 2026 each pass counted the 90 minutes
// from its own present: 0700 at 0530, 0750 at 0620.
func TestTheCalloutOfAFerryStands(t *testing.T) {
	p, m := chainPlan(nil, chainLeg("0005", "N2", "BOS", "ORD", 60, 180))
	leave(p, m, 300)
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "BOS", Dep: 345, Block: 120}, 300)
	if fe.Failed != "" || !fe.Reserve || fe.Out != 390 || fe.In != 510 || !fe.Callout || fe.CalledAt != 300 {
		t.Fatalf("the ferry with reserve pilots leaves at 0630: %+v", fe)
	}
	for _, now := range []int{330, 380, 389} {
		p.Replan(m, "UA", "N2", now)
		if got := p.Ferries("UA"); len(got) != 1 || got[0].Out != 390 || got[0].In != 510 || got[0].Failed != "" {
			t.Errorf("the plan made again at %s has the ferry %+v, want off at 0630", clock(now), got)
		}
	}
	// At 0631 it has left.
	p.Replan(m, "UA", "N2", 391)
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Out != 390 {
		t.Errorf("the ferry after it left: %+v", got)
	}
}

// 1 crew of reserve pilots: the staff of the tests of 2 ferries. Each
// duty has a crew, and the base is ORD.
type onePilotCrew struct{ has string }

func (s *onePilotCrew) Assign(DutyRef) (bool, string)       { return true, "" }
func (s *onePilotCrew) Check(DutyRef) crew.Verdict          { return crew.Verdict{Legal: true} }
func (s *onePilotCrew) Could(DutyRef) crew.Verdict          { return crew.Verdict{Legal: true} }
func (s *onePilotCrew) Reserve(DutyRef, string) bool        { return false }
func (s *onePilotCrew) Position(DutyRef, string) bool       { return false }
func (s *onePilotCrew) Rewind(DutyRef, int)                 {}
func (s *onePilotCrew) Flown(DutyRef)                       {}
func (s *onePilotCrew) Base(_, _, station string) bool      { return station == "ORD" }
func (s *onePilotCrew) BaseFor(_, _, station string) string { return "ORD" }
func (s *onePilotCrew) Ferry(d DutyRef, base string) bool {
	if s.has != "" && s.has != d.ID() {
		return false
	}
	s.has = d.ID()
	return true
}
func (s *onePilotCrew) Unassign(d DutyRef) {
	if s.has == d.ID() {
		s.has = ""
	}
}

// Of 2 ferries that want the last reserve pilots, the ferry that was
// asked for first has them (item 10). N2 and N3 stand at ORD with no crew.
// A seat asks for a ferry of N3 and then for a ferry of N2, and the base
// has reserve pilots for each. Then the base has pilots for 1 ferry only,
// and the plan of the 2 lines is made again in 1 pass: UA9001, the ferry
// of N3, flies, and UA9002 has no crew. It is so in each of 20 passes.
// Until 31 December 2026 the pass worked the ferries that wait in the
// order of a Go map, and the winner changed from pass to pass.
func TestTheFerryThatWasAskedFirstHasTheLastPilots(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		chainLeg("0005", "N2", "BOS", "ORD", 60, 180), chainLeg("0006", "N3", "DEN", "ORD", 60, 210)}}
	staff := &onePilotCrew{}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	leave(p, m, 300)
	first, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N3", From: "ORD", To: "DEN", Dep: 345, Block: 150}, 300)
	staff.has = ""
	second, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "BOS", Dep: 345, Block: 120}, 300)
	if first.Failed != "" || second.Failed != "" || first.Number != "9001" || second.Number != "9002" {
		t.Fatalf("the 2 ferries: %+v and %+v", first, second)
	}
	for i := 0; i < 20; i++ {
		staff.has = ""
		p.mu.Lock()
		p.work(m, []string{"UA/N2", "UA/N3"}, 300, true)
		p.mu.Unlock()
		got := p.Ferries("UA")
		byNumber := map[string]Ferry{}
		for _, fe := range got {
			byNumber[fe.Number] = fe
		}
		// The reserves were called at 0500 and are at N2 at 0630 at the
		// earliest. The ferry waits 8 hours for them, to 1430.
		if a, b := byNumber["9001"], byNumber["9002"]; a.Failed != "" || a.Out != 390 || b.Failed != "no crew is with N2 at ORD: no reserve pilots at ORD can fly N2 from 0630 to 1430" {
			t.Fatalf("pass %d: UA9001 is %+v and UA9002 %+v, want the first with the pilots", i+1, a, b)
		}
	}
}

// A ferry is a leg of its aircraft: it ends at an airport of the world,
// and it is not for a flight that has left.
//
//	N1: UA1 ORD-DEN 0600-0830, UA2 DEN-ORD 0915-1145
//
// A ferry of N1 to ZZZ, which is no airport of the world, does not fly. At
// 0500 a seat ferries N1 to BOS from 0545: N1 has its 2 legs first, is at
// ORD at 1145, and the ferry leaves at 1215 with reserve pilots. At 0700
// UA1 has left. A ferry of N1 from DEN for UA1 is for a flight that has
// left: it does not fly, and the first ferry keeps its time. Until 31
// December 2026 the plan then flew the first ferry from ORD at 0830, with
// N1 in the air to DEN.
func TestAFerryIsALegOfItsAircraft(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}},
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "DEN"}, {IATA: "BOS"}},
		Flights:  []world.Flight{chainLeg("0001", "N1", "ORD", "DEN", 360, 510), chainLeg("0002", "N1", "DEN", "ORD", 555, 705)}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true})
	if fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "ZZZ", Dep: 345, Block: 120}, 300); fe.Failed != "ZZZ is no airport of the world" || len(p.Ferries("UA")) != 0 {
		t.Fatalf("a ferry to ZZZ: %+v, with %d ferries in the plan", fe, len(p.Ferries("UA")))
	}
	first, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 345, Block: 120}, 300)
	if first.Failed != "" || first.Out != 735 || first.In != 855 || !first.Reserve {
		t.Fatalf("the ferry of N1 after its 2 legs leaves at 1215: %+v", first)
	}
	leave(p, m, 420)
	second, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "DEN", To: "ORD", Dep: 465, Block: 150, Before: Key(m.Flights[0])}, 420)
	if second.Failed != "UA1 has left without the ferry" {
		t.Errorf("a ferry for UA1, which has left: %+v", second)
	}
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Out != 735 || got[0].From != "ORD" || got[0].Failed != "" {
		t.Errorf("the first ferry after the second was refused: %+v", got)
	}
	// A ferry of N1 from ORD at 0700: N1 is in the air to DEN, and the
	// reason says how it comes there.
	third, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 465, Block: 120, Before: Key(m.Flights[1])}, 420)
	if third.Failed != "N1 is at DEN after UA1, in at 0830" {
		t.Errorf("a ferry from an airport that N1 has left: %+v", third)
	}
}

// A ferry that has left is worked at the minute at which it left.
//
//	N1: UA1 DEN-MSP 0700-0850, UA2 MSP-DEN 0930-1120, UA3 DEN-MSP 1210-1400, UA4 MSP-DEN 1440-1630
//
// At 0700 a seat cancels UA3: N1 will stay at DEN, and UA4 has no aircraft
// at MSP. The seat ferries N1 to MSP, with no flight named, from 0745. The
// ferry is for UA4. The crew of UA3 is with N1 from 1210, the time of UA3:
// the ferry leaves at 1210 and is at MSP at 1400, and UA4 leaves on time.
//
// At 1230 UA2 and the ferry have left, and the plan is made again. The
// ferry left at 1210, after UA2, which left at 0930: N1 is at MSP at 1400,
// and UA4 leaves on time. Until 31 December 2026 the plan worked the
// ferry at 0745, the minute for which it was asked, before UA2: it then
// had N1 at DEN after UA2, and UA4 had no aircraft.
func TestAFerryThatHasLeftIsWorkedAtItsMinute(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "DEN", "MSP", 420, 530), chainLeg("0002", "N1", "MSP", "DEN", 570, 680),
		chainLeg("0003", "N1", "DEN", "MSP", 730, 840), chainLeg("0004", "N1", "MSP", "DEN", 880, 990))
	three, four := m.Flights[2], m.Flights[3]
	leave(p, m, 420)
	p.Update(three, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 420)
	if a := p.Of(four); a.Reason != "no aircraft: N1 is at DEN" {
		t.Fatalf("after the cancellation UA4 has %+v", a)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "DEN", To: "MSP", Dep: 465, Block: 110}, 420)
	if fe.Failed != "" || fe.Out != 730 || fe.In != 840 || fe.Before != Key(four) {
		t.Fatalf("the ferry leaves at 1210 with the crew of UA3: %+v", fe)
	}
	if a := p.Of(four); a.Cancelled || a.DepDelay != 0 {
		t.Fatalf("UA4 with the ferry: %+v", a)
	}
	leave(p, m, 750)
	p.Replan(m, "UA", "N1", 750)
	if a := p.Of(four); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA4 after the ferry left and the plan was made again: %+v", a)
	}
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Out != 730 || got[0].In != 840 || got[0].Failed != "" {
		t.Errorf("the ferry after it left: %+v", got)
	}
	if tl := p.Fleet(m, "UA", 750)[0]; tl.At != "MSP" || tl.Since != 840 {
		t.Errorf("the list has N1 at %s since %d, want MSP at 1400", tl.At, tl.Since)
	}
}

// The swap of a seat is made only when each leg keeps an aircraft.
//
//	N1: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1500-1830
//	N3: UA8 ORD-BOS 0800-1000
//
// Before the day N1 is at ORD and N2 at DEN. A swap of the 2 gives N2 the
// legs UA1 from ORD and UA2 from BOS, and N1 the legs UA5 from DEN and UA6
// from BOS. Neither aircraft moves: the 4 legs have no aircraft. The swap
// is refused with the first 3 of them in the order of their times, and
// the day is as it was. N1 and N3 are both at ORD: the swap of the 2 is
// made.
func TestTheSwapOfASeatKeepsEachLegCovered(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 900, 1110),
		chainLeg("0008", "N3", "ORD", "BOS", 480, 600))
	before := p.Snapshot(m)
	_, err := p.SwapCovered(m, "UA", "N1", "N2", 300)
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Class != laws.ClassFlight || no.Subject != "UA0005 from DEN" || no.Asked != laws.FlightReassign ||
		no.Why != "with the swap of N1 and N2, 4 legs that have an aircraft have none: UA5 from DEN (N1 is at ORD), UA1 from ORD (N2 is at DEN), UA2 from BOS (N2 is at DEN), and 1 more" {
		t.Fatalf("the swap of N1 and N2: %v", err)
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Error("the day changed when a swap was refused")
	}
	changed, err := p.SwapCovered(m, "UA", "N1", "N3", 300)
	if err != nil || p.Aircraft(m.Flights[0]) != "N3" || p.Aircraft(m.Flights[4]) != "N1" {
		t.Fatalf("the swap of N1 and N3: %v, %v", err, changed)
	}
	for n, a := range fates(p, m) {
		if a.Cancelled {
			t.Errorf("after the swap of N1 and N3 UA%s is %+v", n, a)
		}
	}
}

// The desk waits 180 minutes for a crew, and counts them from the minute
// at which the leg can leave (MaxCrewWait).
//
//	N1: UA1 ORD-BOS 0700-0930, UA2 BOS-ORD 1030-1300
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1500-1830
//
// UA1 and UA2 are 1 duty. UA1 leaves 240 minutes late, at 1100, and is at
// BOS at 1330. Its crew needs 40 minutes to another aircraft: it is at N2
// at 1410. A swap of N1 and N2 at 1110 gives UA2 to N2, which has been at
// BOS since 0930. UA2 can leave at 1110, the present minute, and its crew
// is 180 minutes late: the desk waits, and UA2 leaves at 1410, 220 minutes
// late. The same swap at 1109 has the crew 181 minutes late. BOS has no
// reserve, and the plan expects to cancel UA2.
func TestTheDeskCountsTheWaitForACrewFromThePresentMinute(t *testing.T) {
	legs := []world.Flight{chainLeg("0001", "N1", "ORD", "BOS", 420, 570), chainLeg("0002", "N1", "BOS", "ORD", 630, 780),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 900, 1110)}
	p, m := chainPlan(map[string]int{"0001": 240}, legs...)
	leave(p, m, 670)
	if _, err := p.Swap(m, "UA", "N1", "N2", 670); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(m.Flights[1]); p.Aircraft(m.Flights[1]) != "N2" || a.Cancelled || a.LateCrew != 220 || a.DepDelay != 220 {
		t.Errorf("UA2 after a swap at 1110 waits to 1410 for its crew: %+v with %s", a, p.Aircraft(m.Flights[1]))
	}
	p, m = chainPlan(map[string]int{"0001": 240}, legs...)
	leave(p, m, 669)
	if _, err := p.Swap(m, "UA", "N1", "N2", 669); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(m.Flights[1]); !a.Cancelled || a.Reason != "crew: the crew is 181 minutes late off UA1" {
		t.Errorf("UA2 after a swap at 1109: %+v, want a crew that is 181 minutes late", a)
	}
}

// A ferry does not leave in the past, and can leave in the present
// minute.
//
//	N1: UA1 DEN-MSP 0700-0850, UA2 MSP-DEN 0930-1120, UA3 DEN-MSP 1210-1400, UA4 MSP-DEN 1440-1630
//
// At 0700 a seat cancels UA3: N1 stays at DEN, and UA4 has no aircraft at
// MSP. At 1220 N1 has been at DEN since 1120, and the crew of UA3 has
// been with it since 1210. A ferry of N1 to MSP that is asked from 1140
// leaves at 1220, the minute of the decision. It is at MSP at 1410, and
// N1 has turned at 1440: UA4 leaves on time.
func TestAFerryCanLeaveInThePresentMinute(t *testing.T) {
	p, m := chainPlan(nil,
		chainLeg("0001", "N1", "DEN", "MSP", 420, 530), chainLeg("0002", "N1", "MSP", "DEN", 570, 680),
		chainLeg("0003", "N1", "DEN", "MSP", 730, 840), chainLeg("0004", "N1", "MSP", "DEN", 880, 990))
	three, four := m.Flights[2], m.Flights[3]
	leave(p, m, 420)
	p.Update(three, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 420)
	leave(p, m, 740)
	p.Replan(m, "UA", "N1", 740)
	if a := p.Of(four); a.Reason != "no aircraft: N1 is at DEN" {
		t.Fatalf("at 1220 UA4 has %+v", a)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "DEN", To: "MSP", Dep: 700, Block: 110}, 740)
	if fe.Failed != "" || fe.Out != 740 || fe.In != 850 || fe.Before != Key(four) {
		t.Fatalf("the ferry leaves at 1220 and is at MSP at 1410: %+v", fe)
	}
	if a := p.Of(four); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA4 with the ferry leaves on time: %+v", a)
	}
}

// A leg that the plan could not crew keeps that reason when its aircraft
// has gone on.
//
//	N1: UA1 ORD-BOS 0700-0930, UA2 BOS-ORD 1030-1300, UA4 BOS-ORD 1700-1930
//	N2: UA5 DEN-BOS 0600-0930, UA6 BOS-DEN 1500-1830
//
// UA1 leaves 240 minutes late, at 1100. A swap of N1 and N2 at 1109 gives
// UA2 and UA4 to N2. The crew of UA2 is 181 minutes late, and the plan
// expects to cancel UA2 (see the test of the 180 minutes). N2 stays at
// BOS, and UA4 leaves BOS at 1700 with N2 and that crew, which has been at
// BOS since 1330.
//
// At 1705 UA4 has left, nobody has heard the cancellation of UA2, and the
// plan is made again. N2 has left BOS on UA4, and UA2 cannot have it. The
// cause of UA2 is its crew, and the reason says so as before. Until 31
// December 2026 the pass asked for the aircraft first: the reason became
// "no aircraft: N2 left BOS at 1700 on UA4", and the count of the legs
// that the crews cost the day went down by 1 with no news.
func TestALegWithNoCrewKeepsItsReasonWhenItsAircraftHasGoneOn(t *testing.T) {
	p, m := chainPlan(map[string]int{"0001": 240},
		chainLeg("0001", "N1", "ORD", "BOS", 420, 570), chainLeg("0002", "N1", "BOS", "ORD", 630, 780), chainLeg("0004", "N1", "BOS", "ORD", 1020, 1170),
		chainLeg("0005", "N2", "DEN", "BOS", 360, 570), chainLeg("0006", "N2", "BOS", "DEN", 900, 1110))
	two, four := m.Flights[1], m.Flights[2]
	leave(p, m, 669)
	if _, err := p.Swap(m, "UA", "N1", "N2", 669); err != nil {
		t.Fatal(err)
	}
	const why = "crew: the crew is 181 minutes late off UA1"
	if a, b := p.Of(two), p.Of(four); !a.Cancelled || a.Reason != why || b.Cancelled || b.DepDelay != 0 || p.Aircraft(four) != "N2" {
		t.Fatalf("after the swap UA2 is %+v, and UA4 is %+v with %s", a, b, p.Aircraft(four))
	}
	_, _, before := p.Picture()
	leave(p, m, 1025)
	if !p.Of(four).Left {
		t.Fatal("UA4 has not left at 1705")
	}
	changed := p.Replan(m, "UA", "N1", 1025)
	if a := p.Of(two); !a.Cancelled || a.Reason != why || len(changed) != 0 {
		t.Errorf("UA2 after the plan was made again at 1705: %+v, and %d legs changed\nwant the reason of its crew, and no change", a, len(changed))
	}
	if _, _, after := p.Picture(); after != before {
		t.Errorf("the summary of the day is %+v, and it was %+v", after, before)
	}
}

// noCrewAtDEN is the staff of the test of a duty that its base cannot
// crew: the roster has no legal captain at DEN for the duty of N1, and
// has a reserve crew on call at ORD. asked is each question of a
// positioned crew, with the base and the hour of the report.
type noCrewAtDEN struct{ asked []string }

func (s *noCrewAtDEN) Assign(d DutyRef) (bool, string) {
	if d.Tail == "N1" {
		return false, "no legal captain at DEN for the 1000 duty"
	}
	return true, ""
}
func (s *noCrewAtDEN) Check(DutyRef) crew.Verdict   { return crew.Verdict{Legal: true} }
func (s *noCrewAtDEN) Could(DutyRef) crew.Verdict   { return crew.Verdict{Legal: true} }
func (s *noCrewAtDEN) Reserve(DutyRef, string) bool { return false }
func (s *noCrewAtDEN) Position(d DutyRef, base string) bool {
	s.asked = append(s.asked, fmt.Sprintf("%s whole %v from %s, report %s", d.ID(), d.Whole, base, d.Duty.Report.Format("1504")))
	return base == "ORD" && d.Whole
}
func (s *noCrewAtDEN) Rewind(DutyRef, int)                 {}
func (s *noCrewAtDEN) Flown(DutyRef)                       {}
func (s *noCrewAtDEN) Base(_, _, station string) bool      { return station == "ORD" || station == "DEN" }
func (s *noCrewAtDEN) BaseFor(_, _, station string) string { return "DEN" }
func (s *noCrewAtDEN) Ferry(DutyRef, string) bool          { return false }
func (s *noCrewAtDEN) Unassign(DutyRef)                    {}

// A crew that is positioned flies a duty that its base could not crew
// (item 11 of the list of 31 December 2026: "position refuses flights that
// a reserve crew could fly").
//
//	N1: UA1 DEN-BOS 1000-1330, UA2 BOS-DEN 1500-1830
//	N2: UA5 ORD-DEN 0700-0900, UA6 DEN-ORD 1000-1200
//
// UA1 and UA2 are 1 duty, and DEN has no legal captain for it: the plan
// expects to cancel the 2 legs for their crew. ORD has a reserve crew. At
// 0500 a seat positions that crew for UA1 on UA5. The crew reports at
// 0600, is at DEN at 0900 and at N1 at 0930, 30 minutes after it lands.
// UA1 leaves on time at 1000 with the reserve crew, and UA2 flies with it
// too. The roster is asked 1 time, for a whole crew from ORD that reports
// at 0600. Until 31 December 2026 the plan cancelled each leg of such a
// duty before it asked for a crew, and the answer of the lever was "the
// plan asks no positioned crew for the leg".
//
// Then operations cancel UA5, and the plan is made again at 0530. The
// crew does not come. UA1 has no crew again, and its reason says what
// became of the crew that was positioned: a positioned crew does not go
// without a word.
func TestAPositionedCrewFliesADutyThatItsBaseCouldNotCrew(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		chainLeg("0001", "N1", "DEN", "BOS", 600, 810), chainLeg("0002", "N1", "BOS", "DEN", 900, 1110),
		chainLeg("0005", "N2", "ORD", "DEN", 420, 540), chainLeg("0006", "N2", "DEN", "ORD", 600, 720)}}
	staff := &noCrewAtDEN{}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	one, two, five := m.Flights[0], m.Flights[1], m.Flights[2]
	const noCrew = "crew: no legal captain at DEN for the 1000 duty"
	if a, b := p.Of(one), p.Of(two); !a.Cancelled || a.Reason != noCrew || !b.Cancelled {
		t.Fatalf("the duty with no crew: UA1 %+v, UA2 %+v", a, b)
	}
	// A positioning that the roster refuses is not made, and leaves no
	// word on the leg: BOS has no reserve.
	if none, _ := p.Position(m, one, "BOS", five, 300); none.Used || none.Failed != "no reserve at BOS can fly the rest of the duty" || none.Lost != "" || p.Of(one).Reason != noCrew {
		t.Fatalf("a positioning from BOS: %+v, and UA1 has the reason %q", none, p.Of(one).Reason)
	}
	staff.asked = nil
	pos, _ := p.Position(m, one, "ORD", five, 300)
	if !pos.Used || pos.Failed != "" || pos.Arrives != 540 {
		t.Fatalf("the positioning of a crew from ORD on UA5: %+v, want a crew that is at DEN at 0900", pos)
	}
	if a, b := p.Of(one), p.Of(two); a.Cancelled || a.DepDelay != 0 || !a.Reserve || b.Cancelled || b.DepDelay != 0 {
		t.Errorf("with the positioned crew UA1 and UA2 leave on time: UA1 %+v, UA2 %+v", a, b)
	}
	if len(staff.asked) != 1 || staff.asked[0] != "UA/N1/1 whole true from ORD, report 0600" {
		t.Errorf("the roster was asked %q, want 1 whole crew from ORD that reports at 0600", staff.asked)
	}
	// The plan made again with no news keeps the positioned crew.
	if changed := p.Replan(m, "UA", "N1", 300); len(changed) != 0 || p.Of(one).Cancelled {
		t.Errorf("the plan made again changes %d legs, and UA1 is %+v", len(changed), p.Of(one))
	}
	p.Update(five, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Replan(m, "UA", "N1", 330)
	const lost = noCrew + ", and the reserve crew from ORD does not come: the flight that the crew was to ride is cancelled"
	if a := p.Of(one); !a.Cancelled || a.Reason != lost {
		t.Errorf("UA1 after the ride of its crew was cancelled: %q\nwant %q", a.Reason, lost)
	}
	if got, ok := p.Positioned(one); !ok || got.Used || got.Lost != "the flight that the crew was to ride is cancelled" {
		t.Errorf("the positioning after its ride was cancelled: %+v", got)
	}
}

// oneLegCrew is the staff of the test of a ferry that strands a leg: each
// duty has a crew, and a crew has the hours for 1 leg more. No reserve is
// on call.
type oneLegCrew struct{}

func (oneLegCrew) Assign(DutyRef) (bool, string) { return true, "" }
func (oneLegCrew) Check(d DutyRef) crew.Verdict {
	return crew.Verdict{Legal: len(d.Duty.Legs) <= 1}
}
func (s oneLegCrew) Could(d DutyRef) crew.Verdict      { return s.Check(d) }
func (oneLegCrew) Reserve(DutyRef, string) bool        { return false }
func (oneLegCrew) Position(DutyRef, string) bool       { return false }
func (oneLegCrew) Rewind(DutyRef, int)                 {}
func (oneLegCrew) Flown(DutyRef)                       {}
func (oneLegCrew) Base(_, _, station string) bool      { return station == "ORD" }
func (oneLegCrew) BaseFor(_, _, station string) string { return "ORD" }
func (oneLegCrew) Ferry(DutyRef, string) bool          { return false }
func (oneLegCrew) Unassign(DutyRef)                    {}

// A ferry is held to the rule of a swap: it is made only when each leg
// that had an aircraft has one after it. The stream "tools" found on 31
// December 2026 that `ferry` with a tail and an airport answered done and
// left 3 legs with no aircraft, which the swap lever refuses.
//
//	N1: UA1 ORD-BOS 0700-0900, UA9 MSP-ORD 0930-1100, UA2 BOS-ORD 1000-1200, UA3 ORD-DEN 1300-1530
//
// UA9 leaves MSP, where N1 does not come when UA1 does not fly: it has no
// aircraft before the ferry and none after it, and is no leg that the
// ferry costs.
//
// The crew of N1 has the hours for 1 leg more. At 0500 operations cancel
// UA1: N1 stays at ORD, UA2 has no aircraft at BOS, and UA3 leaves ORD
// with N1 and its crew. A seat ferries N1 to BOS, and the ferry is for
// UA2. The crew flies the ferry, and has no hours for UA2 after it: BOS
// has no reserve, UA2 does not fly, and N1 is at BOS. UA3 had an aircraft
// and would have none. The ferry is refused by the aircraft's machine
// with that leg, the plan has no ferry, and the day is as it was.
//
// A ferry that takes no leg's aircraft is made. With no staff each duty
// has a crew with hours. The crew of UA1 is with N1 from 0700, the time
// of UA1: the same ferry leaves at 0700 and is at BOS at 0900, UA2 flies,
// and UA3 has N1 at ORD.
func TestAFerryLeavesNoLegWithNoAircraft(t *testing.T) {
	legs := []world.Flight{chainLeg("0001", "N1", "ORD", "BOS", 420, 540), chainLeg("0002", "N1", "BOS", "ORD", 600, 720), chainLeg("0003", "N1", "ORD", "DEN", 780, 930),
		chainLeg("0009", "N1", "MSP", "ORD", 570, 660)}
	cancelOne := func(p *Plan, m *world.Manifest) {
		p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		p.Replan(m, "UA", "N1", 300)
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: legs}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: oneLegCrew{}})
	cancelOne(p, m)
	if a, b, c := p.Of(m.Flights[1]), p.Of(m.Flights[2]), p.Of(m.Flights[3]); a.Reason != "no aircraft: N1 is at ORD" || b.Cancelled || !c.NoAircraft() {
		t.Fatalf("after UA1 was cancelled UA2 is %+v, UA3 is %+v and UA9 is %+v", a, b, c)
	}
	before := p.Snapshot(m)
	ask := Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: 345, Block: 120}
	_, _, err := p.AddFerryCovered(m, ask, 300)
	var no *laws.Refusal
	const why = "with the ferry of N1 from ORD to BOS, 1 leg that has an aircraft has none: UA3 from ORD"
	if !errors.As(err, &no) || no.Class != laws.ClassAircraft || no.Subject != "N1" || no.Asked != laws.AircraftTake || no.Why != why {
		t.Fatalf("the ferry of N1 to BOS with a crew that has 1 leg: %v\nwant the refusal %q", err, why)
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) || len(p.Ferries("UA")) != 0 {
		t.Errorf("the day changed when a ferry was refused, or the plan has a ferry: %+v", p.Ferries("UA"))
	}
	if a := p.Of(m.Flights[2]); a.Cancelled {
		t.Errorf("after the refusal UA3 is %+v", a)
	}
	// With a crew that has the hours the same ferry is made.
	q, m2 := chainPlan(nil, legs...)
	cancelOne(q, m2)
	fe, _, err := q.AddFerryCovered(m2, ask, 300)
	if err != nil || fe.Failed != "" || fe.Out != 420 || fe.In != 540 || fe.Before != Key(m2.Flights[1]) || len(q.Ferries("UA")) != 1 {
		t.Fatalf("the ferry of N1 to BOS for UA2: %+v, %v", fe, err)
	}
	if a, b := q.Of(m2.Flights[1]), q.Of(m2.Flights[2]); a.Cancelled || a.DepDelay != 0 || b.Cancelled || b.DepDelay != 0 {
		t.Errorf("with the ferry UA2 and UA3 leave on time: %+v, %+v", a, b)
	}
}
