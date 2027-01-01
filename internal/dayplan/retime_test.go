package dayplan

import (
	"errors"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// lateBy is the departure delay of each flight of a manifest, by its
// number, with -1 for a flight that the plan cancels.
func lateBy(p *Plan, m *world.Manifest) map[string]int {
	out := map[string]int{}
	for n, a := range fates(p, m) {
		out[n] = a.DepDelay
		if a.Cancelled {
			out[n] = -1
		}
	}
	return out
}

func sameDelays(t *testing.T, what string, got, want map[string]int) {
	t.Helper()
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: UA%s leaves %d minutes late, want %d (all: %v)", what, n, got[n], w, got)
		}
	}
}

// A retime moves a flight's time later and sooner. The line is the 5 legs
// of lineOfFive, and an aircraft needs 30 minutes on the ground.
//
// At 08:00 UA2, Boston to Chicago at 09:50, is given 100 minutes. It
// leaves at 11:30 and lands at 13:40. UA3 is to leave Chicago at 13:00:
// it leaves at 14:10, 70 minutes late, and lands at 18:10. UA4 is to
// leave Los Angeles at 18:00: it leaves at 18:40, 40 minutes late, and
// lands at 22:40. UA5 is to leave at 23:00: it leaves at 23:10. 4 legs
// change.
//
// Then UA2 is given 40 minutes, which is sooner. It leaves at 10:30 and
// lands at 12:40. UA3 leaves at 13:10, 10 minutes late, and lands at
// 17:10, 50 minutes before UA4 is to leave: UA4 and UA5 are on time.
// Until 31 December 2026 a retime took the larger of the 2 delays, and
// UA2 stayed 100 minutes late.
//
// Then UA2 is given 0 minutes: each leg is on time.
func TestARetimeMovesAFlightLaterAndSooner(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	changed, err := p.Retime(m, ua2, 100, 480)
	if err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 100 minutes", lateBy(p, m), map[string]int{"1": 0, "2": 100, "3": 70, "4": 40, "5": 10})
	if len(changed) != 4 || changed[0].Number != "0002" {
		t.Errorf("the legs that changed with 100 minutes are %v, want UA2 to UA5", changed)
	}
	if a := p.Of(ua2); a.Own != 100 || a.ArrDelay != 100 {
		t.Errorf("UA2 with 100 minutes: %+v, want 100 of its own and an arrival 100 minutes late", a)
	}
	changed, err = p.Retime(m, ua2, 40, 480)
	if err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 40 minutes", lateBy(p, m), map[string]int{"1": 0, "2": 40, "3": 10, "4": 0, "5": 0})
	if len(changed) != 4 {
		t.Errorf("the legs that changed with 40 minutes are %v, want UA2 to UA5", changed)
	}
	if _, err = p.Retime(m, ua2, 0, 480); err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 0 minutes", lateBy(p, m), map[string]int{"1": 0, "2": 0, "3": 0, "4": 0, "5": 0})
	// The same time again changes nothing.
	if changed, err = p.Retime(m, ua2, 0, 480); err != nil || len(changed) != 0 {
		t.Errorf("the same time again: %v legs changed, %v: want none", changed, err)
	}
}

// A flight does not leave before its aircraft is there. UA1 leaves
// Chicago 90 minutes late, at 08:30, and lands at Boston at 10:30. UA2 is
// to leave at 09:50: its aircraft is ready at 11:00, and it leaves 70
// minutes late. It lands at 13:10, UA3 leaves at 13:40, 40 minutes late,
// and UA4 at 18:10, 10 minutes late.
//
// At 08:00 UA2 is asked to leave at 10:10, with 20 minutes. It cannot:
// the refusal names the aircraft and the soonest time, 11:00, which is
// minute 660. The plan is as it was. Asked for 11:00, with 70 minutes,
// UA2 has it: the 70 minutes are now its own. Asked for 11:20, it has
// that.
//
// A time before the schedule is refused with the time that the flight
// has, and so is a time 24 hours or more after the schedule.
func TestAFlightDoesNotLeaveBeforeItsAircraft(t *testing.T) {
	m := lineOfFive()
	ua1, ua2 := m.Flights[0], m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if _, err := p.Retime(m, ua1, 90, 400); err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "UA1 is 90 minutes late", lateBy(p, m), map[string]int{"1": 90, "2": 70, "3": 40, "4": 10, "5": 0})
	before := fates(p, m)
	_, err := p.Retime(m, ua2, 20, 480)
	var held *HeldError
	if !errors.As(err, &held) || held.Asked != 610 || held.Soonest != 660 || held.By != HeldAircraft {
		t.Fatalf("UA2 asked for 10:10: %v, want a refusal for minute 610 by its aircraft with the soonest at 660", err)
	}
	for n, was := range before {
		if got := p.Of(m.Flights[int(n[0]-'1')]); got != was {
			t.Errorf("UA%s after the refusal is %+v, and it was %+v", n, got, was)
		}
	}
	if _, err := p.Retime(m, ua2, 70, 480); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(ua2); a.DepDelay != 70 || a.Own != 70 || a.LateAircraft != 0 {
		t.Errorf("UA2 asked for 11:00: %+v, want 70 minutes of its own", a)
	}
	if _, err := p.Retime(m, ua2, 90, 480); err != nil || p.Of(ua2).DepDelay != 90 {
		t.Errorf("UA2 asked for 11:20 leaves %d minutes late: %v", p.Of(ua2).DepDelay, err)
	}
	_, err = p.Retime(m, ua2, -10, 480)
	if !errors.As(err, &held) || held.By != HeldSchedule || held.Asked != 580 || held.Soonest != 680 {
		t.Errorf("UA2 asked for 09:40: %v, want a refusal by its schedule with the time that it has, minute 680", err)
	}
	// A flight of a day leaves less than 24 hours after its schedule: 1,439
	// minutes at the most. UA2 is to leave at 09:50, minute 590, and the
	// latest is minute 2,029. 100,000 minutes and 1,440 minutes are
	// refused, and the flight keeps its 90 minutes.
	var late *TooLateError
	for _, minutes := range []int{100000, 1440} {
		if _, err = p.Retime(m, ua2, minutes, 480); !errors.As(err, &late) || late.Latest != 2029 || late.Asked != 590+minutes {
			t.Errorf("UA2 asked for %d minutes: %v, want a refusal with the latest minute, 2029", minutes, err)
		}
	}
	if got := p.Of(ua2).DepDelay; got != 90 {
		t.Errorf("UA2 leaves %d minutes late after the refusals, want the 90 that it had", got)
	}
}

// Nothing leaves in the past. At 08:00 UA3, Chicago to Los Angeles at
// 13:00, is given 120 minutes: it leaves at 15:00. At 14:00, minute 840,
// it is asked to leave at 13:30, with 30 minutes. It cannot: the refusal
// names the present and the soonest time, 14:00. The plan is as it was.
// Asked for 14:00, with 60 minutes, it has it.
func TestARetimeIntoThePastIsRefused(t *testing.T) {
	m := lineOfFive()
	ua3 := m.Flights[2]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if _, err := p.Retime(m, ua3, 120, 480); err != nil {
		t.Fatal(err)
	}
	_, err := p.Retime(m, ua3, 30, 840)
	var held *HeldError
	if !errors.As(err, &held) || held.By != HeldPast || held.Asked != 810 || held.Soonest != 840 {
		t.Fatalf("UA3 asked for 13:30 at 14:00: %v, want a refusal by the present with the soonest at 840", err)
	}
	if a := p.Of(ua3); a.DepDelay != 120 || a.Own != 120 {
		t.Errorf("UA3 after the refusal: %+v, want the 120 minutes that it had", a)
	}
	if _, err := p.Retime(m, ua3, 60, 840); err != nil || p.Of(ua3).DepDelay != 60 {
		t.Errorf("UA3 asked for 14:00 at 14:00 leaves %d minutes late: %v", p.Of(ua3).DepDelay, err)
	}
}

// A flight that the world has heard is cancelled has no time to move. A
// flight that the plan expects to cancel can be asked, and the plan
// answers.
//
// UA2 is cancelled at 08:00, and the world hears. Its aircraft stays at
// Boston, and UA3 from Chicago has none: the plan expects to cancel UA3,
// and nobody has heard. A retime of UA2 is refused: it is cancelled. A
// retime of UA3 with 30 minutes is a trial: the aircraft is still at
// Boston, the plan cancels UA3 again, and the refusal has the plan's
// reason. The plan is as it was.
func TestARetimeOfAFlightThatDoesNotFly(t *testing.T) {
	m := lineOfFive()
	ua2, ua3 := m.Flights[1], m.Flights[2]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	heardCancelled(p, m, ua2, 480)
	if _, err := p.Retime(m, ua2, 30, 490); !errors.Is(err, ErrCancelled) {
		t.Errorf("a retime of UA2, which is cancelled: %v", err)
	}
	was := p.Of(ua3)
	if !was.NoAircraft() {
		t.Fatalf("UA3 has an aircraft after UA2 was cancelled: %+v", was)
	}
	_, err := p.Retime(m, ua3, 30, 490)
	var not *NotFlownError
	if !errors.As(err, &not) || not.Reason != "no aircraft: N1 is at BOS" {
		t.Errorf("a retime of UA3, which has no aircraft: %v, want the plan's reason", err)
	}
	if got := p.Of(ua3); got != was {
		t.Errorf("UA3 after the refusal is %+v, and it was %+v", got, was)
	}
	ua1 := m.Flights[0]
	if !p.Depart(ua1, 430) {
		t.Fatal("UA1 did not leave at 07:00")
	}
	if _, err := p.Retime(m, ua1, 30, 440); !errors.Is(err, ErrLeft) {
		t.Errorf("a retime of UA1, which has left: %v", err)
	}
}

// A wait is its minutes and no more. A night rule holds UA2 at its gate
// for 180 minutes: it leaves at 12:50 and lands at 15:00. UA3 leaves at
// 15:30, 150 minutes late, UA4 at 20:00, 120 minutes late, and UA5 at
// 00:30, 90 minutes late.
//
// At 08:20 UA2 waits 5 minutes for its connecting passengers. It leaves
// at 12:55, 185 minutes late: 5 minutes of its own, and the 180 of the
// hold. Each later leg leaves 5 minutes later. Until 31 December 2026 the
// 185 minutes became the flight's own delay, the plan added the 180
// minutes of the hold again, and UA2 left 365 minutes late.
func TestAWaitIsItsMinutesAndNoMore(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(ua2, func(pf *Flight) { pf.Curfew = 180 })
	p.Replan(m, "UA", "N1", 480)
	sameDelays(t, "with the hold", lateBy(p, m), map[string]int{"2": 180, "3": 150, "4": 120, "5": 90})
	changed, err := p.Wait(m, ua2, 5, 500)
	if err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with the wait", lateBy(p, m), map[string]int{"1": 0, "2": 185, "3": 155, "4": 125, "5": 95})
	if a := p.Of(ua2); a.Own != 5 || a.Curfew != 180 {
		t.Errorf("UA2 with the wait: %+v, want 5 minutes of its own and the hold of 180", a)
	}
	if len(changed) != 4 {
		t.Errorf("the legs that changed are %v, want UA2 to UA5", changed)
	}
}

// What follows from a wait is its minutes less each buffer. Each leg is
// on time. UA2 waits 25 minutes: it leaves at 10:15 and lands at 12:25.
// UA3 is to leave at 13:00, and the aircraft needs 30 minutes: it is
// ready at 12:55, and UA3 is on time. 1 leg changes. UA2 then waits 10
// minutes more: it lands at 12:35, the aircraft is ready at 13:05, and
// UA3 leaves 5 minutes late.
func TestTheBufferOfALineTakesUpAWait(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	changed, err := p.Wait(m, ua2, 25, 500)
	if err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 25 minutes", lateBy(p, m), map[string]int{"2": 25, "3": 0, "4": 0, "5": 0})
	if len(changed) != 1 || changed[0].Number != "0002" {
		t.Errorf("the legs that changed are %v, want UA2 alone", changed)
	}
	if _, err := p.Wait(m, ua2, 10, 500); err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 10 minutes more", lateBy(p, m), map[string]int{"2": 35, "3": 5, "4": 0, "5": 0})
	if _, err := p.Wait(m, ua2, 0, 500); err == nil {
		t.Error("a wait of 0 minutes was made")
	}
}

// A wait is not made when it makes a later leg later by more than its
// minutes. The crew of UA1, UA2 and UA3 is 1 duty. UA2 waits 180 minutes:
// UA3 leaves 150 minutes late, and the crew flies it. UA2 is asked to
// wait 200 minutes: UA3 would leave 170 minutes late, the duty would be
// over its limit, and a reserve crew at Chicago, the hub, would take UA3
// 90 minutes after that. UA3 would leave 260 minutes late, which is more
// than the wait: the flight does not wait, the refusal names UA3 and the
// 260 minutes, and the plan is as it was.
func TestAWaitThatCallsAReserveIsNotMade(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if _, err := p.Wait(m, ua2, 180, 400); err != nil {
		t.Fatal(err)
	}
	sameDelays(t, "with 180 minutes", lateBy(p, m), map[string]int{"2": 180, "3": 150, "4": 120, "5": 90})
	p = BuildWith(m, testDay, onTime, Options{Calm: true})
	before := fates(p, m)
	_, err := p.Wait(m, ua2, 200, 400)
	var bad *WaitError
	if !errors.As(err, &bad) || bad.Leg.Number != "0003" || bad.Later != 260 || bad.Reason != "" {
		t.Fatalf("UA2 asked to wait 200 minutes: %v, want a refusal for UA3, 260 minutes later", err)
	}
	for n, was := range before {
		if got := fates(p, m)[n]; got != was {
			t.Errorf("UA%s after the refusal is %+v, and it was %+v", n, got, was)
		}
	}
}

// A wait is not made when it cancels a later leg. The line is the same,
// and the carrier's hub is Boston: Chicago has no reserve crew. UA2 is
// asked to wait 200 minutes. The duty of UA3 would be over its limit, and
// nobody at Chicago can take the leg: the plan would cancel UA3 for its
// crew. The flight does not wait, the refusal has the plan's reason, and
// the plan is as it was.
func TestAWaitThatCancelsALaterLegIsNotMade(t *testing.T) {
	m := lineOfFive()
	m.Carriers[0].Hub = "BOS"
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	before := fates(p, m)
	_, err := p.Wait(m, ua2, 200, 400)
	var bad *WaitError
	if !errors.As(err, &bad) || bad.Leg.Number != "0003" || !strings.HasPrefix(bad.Reason, "crew duty limit") {
		t.Fatalf("UA2 asked to wait 200 minutes with no reserve at Chicago: %v, want a refusal for UA3 with the crew's limit", err)
	}
	for n, was := range before {
		if got := fates(p, m)[n]; got != was {
			t.Errorf("UA%s after the refusal is %+v, and it was %+v", n, got, was)
		}
	}
}
