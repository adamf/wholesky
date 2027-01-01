package dayplan

import (
	"errors"
	"testing"
	"time"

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
// N2 lands at ORD at 1215, and UA2 leaves BOS: UA2 has no aircraft. At
// 1330 the 2 are swapped again. UA2 is cancelled and its time has passed:
// it stays with N2. N1 has UA3 and UA4 again, and N2 has UA7.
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
// has it. UA2 was at its gate at 1500 and cannot leave before 1501: it
// leaves at 1501, 31 minutes late, and the 31 minutes are those that it
// waited for its first aircraft. Until 31 December 2026 the plan had it
// leave at 1430, 30 minutes before the swap.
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
	if a := p.Of(two); p.Aircraft(two) != "N2" || a.Cancelled || a.DepDelay != 31 || a.LateAircraft != 31 || a.ArrDelay != 31 {
		t.Errorf("UA2 with N2 leaves at 1501, 31 minutes late: %+v with %s", a, p.Aircraft(two))
	}
	if a := p.Of(six); p.Aircraft(six) != "N1" || a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA6 with N1, which is at BOS at 1510, leaves at 1700: %+v with %s", a, p.Aircraft(six))
	}
	// The plan made again at 1500 has the same times.
	p.Replan(m, "UA", "N1", 900)
	if a := p.Of(two); a.DepDelay != 31 || a.LateAircraft != 31 {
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
	// minutes for it. UA2 was at its gate at 1140 and could leave at 1141
	// at the earliest: the desk holds the crew's lateness against that
	// minute. 129 minutes are less than the 180 of MaxCrewWait, and UA2 is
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
	was := fates(p, m)
	if !was["4"].Left {
		t.Fatal("UA4 has not left at 1530")
	}
	_, err := p.Reinstate(m, two, 400, 930, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "no aircraft: N1 left BOS at 1515 on UA4" {
		t.Fatalf("UA2 is put back behind N1: %v, and UA2 is %+v", err, p.Of(two))
	}
	// The error is the refusal of the flight's machine. The world has heard
	// no cancellation of UA2 in this test: the flight is uncovered.
	var no *laws.Refusal
	if !errors.As(err, &no) || no.Error() != "flight UA0002 from BOS is uncovered and cannot reinstate: no aircraft: N1 left BOS at 1515 on UA4. It can: cancel, get an aircraft and a crew." {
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
