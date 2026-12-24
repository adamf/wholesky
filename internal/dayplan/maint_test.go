package dayplan

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

func leg738(n, from, to string, dep, arr int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
}

// checkWorld is the world of the tests of the check. UA has its hub at
// Chicago, which is its only maintenance station.
//
// N1 flies UA1 ORD-BOS 0700-0900 and UA2 BOS-ORD 1000-1200. It stands at
// Chicago from 1200 to 0700, which is 19 hours: each night gives it its
// check.
//
// N2 flies UA11 DEN-BOS 0600-0930 and UA12 BOS-DEN 1100-1500. Denver is
// no station: 1 aircraft ends the day there. The line gives no check. N1
// is at Boston from 0900 to 1000 and N2 from 0930 to 1100, so a swap can
// take the aircraft of N2 to Chicago, and Denver gets no contractor.
func checkWorld() *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg738("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		leg738("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
		leg738("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
	}}
}

// checkOf finds the check of 1 aircraft.
func checkOfTail(t *testing.T, p *Plan, m *world.Manifest, tail string) Check {
	t.Helper()
	for _, c := range p.Checks(m, "UA") {
		if c.Tail == tail {
			return c
		}
	}
	t.Fatalf("the plan has no check for %s", tail)
	return Check{}
}

// The maintenance stations of a carrier come from its schedule.
//
// Chicago is the hub. N3 ends the day at Miami after UA21 ATL-MIA
// 0800-1000 and N4 after UA22 TPA-MIA 0900-1000: 2 aircraft end the day
// there, and Miami is a station. Their nights are 22 and 23 hours.
//
// N5 flies UA51 SEA-PDX 0800-0900 and UA52 PDX-SEA 1000-1100. No aircraft
// of its type is at Seattle or Portland with it, so no swap takes it to a
// station. Its longest stand is the night at Seattle, 21 hours: the
// carrier buys the check there, and Seattle is a station.
//
// N7 is an Airbus A320 and flies the times of N2 between Phoenix and
// Boston. N1 is at Boston with it, and N1 is a Boeing 737: a swap needs 2
// aircraft of 1 type. Phoenix is a station for N7, and Denver is none for
// N2.
//
// N6 flies ANC-HNL 0030-0530, HNL-ANC 0630-1130, ANC-HNL 1230-1730 and
// HNL-ANC 1830-2330. Its night is 1 hour and each stand in the day is 1
// hour. It is not held to the hours of the check, and Anchorage is no
// station.
func TestTheStationsOfACarrierComeFromItsSchedule(t *testing.T) {
	m := checkWorld()
	a320 := func(n, from, to string, dep, arr int) world.Flight {
		f := leg738(n, from, to, dep, arr, "N7")
		f.Equipment = "320"
		return f
	}
	m.Flights = append(m.Flights,
		leg738("0021", "ATL", "MIA", 8*60, 10*60, "N3"),
		leg738("0022", "TPA", "MIA", 9*60, 10*60, "N4"),
		leg738("0051", "SEA", "PDX", 8*60, 9*60, "N5"),
		leg738("0052", "PDX", "SEA", 10*60, 11*60, "N5"),
		leg738("0061", "ANC", "HNL", 30, 5*60+30, "N6"),
		leg738("0062", "HNL", "ANC", 6*60+30, 11*60+30, "N6"),
		leg738("0063", "ANC", "HNL", 12*60+30, 17*60+30, "N6"),
		leg738("0064", "HNL", "ANC", 18*60+30, 23*60+30, "N6"),
		a320("0071", "PHX", "BOS", 6*60, 9*60+30),
		a320("0072", "BOS", "PHX", 11*60, 15*60))
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if got, want := p.Stations(m, "UA"), []string{"MIA", "ORD", "PHX", "SEA"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the stations of UA are %v, want %v", got, want)
	}
	// The aircraft of the line with no stand of 6 hours is never due.
	for day := 1; day <= 6; day++ {
		if p.Summary.Cancelled != 0 {
			t.Fatalf("day %d: %d flights cancelled, want none: %+v", day, p.Summary.Cancelled, p.Checks(m, "UA"))
		}
		if c := checkOfTail(t, p, m, "N6"); c.Days != 0 || c.Done != "ANC" || c.Tonight != "ANC" {
			t.Fatalf("day %d: the check of N6: %+v", day, c)
		}
		if day < 6 {
			// N2 has no check: a swap with N1 gives it one each second day.
			if c := checkOfTail(t, p, m, "N2"); c.Left < RouteAhead && c.Tonight == "" {
				if _, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); !ok {
					t.Fatalf("day %d: no swap takes N2 to its check: %+v", day, p.Checks(m, "UA"))
				}
			}
			p.Rebuild(m, onTime)
		}
	}
}

// An aircraft flies 4 days between 2 checks, and then it does not fly.
//
// N2 had its check in the night before the first day. It flies the days 1
// to 4, and Denver gives it no check. On day 5 it is over its limit. UA11
// leaves Denver, where N2 is, and has no aircraft because N2 is due its
// check. UA12 leaves Boston and has no aircraft either. N1 has its check
// at Chicago each night and flies each day.
//
// On day 5 operations ferry N2 to Boston, and the ferry does not fly:
// Boston is no station. They ferry it to Chicago. The crew of UA11 is
// with the aircraft from 0600: off at 0600, 2 hours, in at 0800. N2 has
// stood 6 hours at Chicago at 1400, and that is its check.
//
// At 0900 operations ask for a ferry back to Denver, which can leave at
// 0945. The check holds the aircraft: off at 1400, in at 1600. On day 6
// N2 flies its line.
func TestAnAircraftFliesFourDaysBetweenTwoChecks(t *testing.T) {
	m := checkWorld()
	one, two, eleven, twelve := m.Flights[0], m.Flights[1], m.Flights[2], m.Flights[3]
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 0, Since: 15*60 - 24*60},
	}})
	if got, want := p.Stations(m, "UA"), []string{"ORD"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the stations of UA are %v, want %v", got, want)
	}
	for day := 1; day <= 4; day++ {
		if p.Summary.Cancelled != 0 {
			t.Fatalf("day %d: %d flights cancelled, want none: %+v", day, p.Summary.Cancelled, fates(p, m))
		}
		if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: day - 1, Left: 4 - day}); c != want {
			t.Fatalf("day %d: the check of N2 is %+v, want %+v", day, c, want)
		}
		if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
			t.Fatalf("day %d: the check of N1 is %+v, want %+v", day, c, want)
		}
		p.Rebuild(m, onTime)
	}
	if a := p.Of(eleven); a.Reason != "no aircraft: N2 is due its check" || !a.NoAircraft() {
		t.Fatalf("UA11 on day 5: %+v", a)
	}
	if a := p.Of(twelve); a.Reason != "no aircraft: N2 is at DEN and is due its check" {
		t.Fatalf("UA12 on day 5: %+v", a)
	}
	if a, b := p.Of(one), p.Of(two); a.Cancelled || b.Cancelled || p.Summary.Cancelled != 2 {
		t.Fatalf("N1 flies on day 5 and 2 flights are cancelled: %+v %+v, %d cancelled", a, b, p.Summary.Cancelled)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: 4, Left: -1, Overdue: true}); c != want {
		t.Fatalf("the check of N2 on day 5 is %+v, want %+v", c, want)
	}

	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "BOS", Dep: FerryNotice, Block: 210}, 0)
	if fe.Failed != "N2 is due its check: it flies only to a maintenance station" {
		t.Fatalf("a ferry of N2 to Boston: %+v", fe)
	}
	fe, _ = p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "ORD", Dep: FerryNotice, Block: 120}, 0)
	if fe.Failed != "" || fe.Out != 6*60 || fe.In != 8*60 || fe.Reserve {
		t.Fatalf("the ferry of N2 to Chicago: %+v", fe)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Fatalf("the check of N2 after the ferry is %+v, want %+v", c, want)
	}
	fe, _ = p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "DEN", Dep: 9*60 + FerryNotice, Block: 120}, 9*60)
	if fe.Failed != "" || fe.Out != 14*60 || fe.In != 16*60 {
		t.Fatalf("the ferry of N2 back to Denver, which the check holds until 1400: %+v", fe)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Left: 3, Done: "ORD"}); c != want {
		t.Fatalf("the check of N2 after the ferry back is %+v, want %+v", c, want)
	}
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Fatalf("day 6: %d flights cancelled, want none: %+v", p.Summary.Cancelled, fates(p, m))
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: 1, Left: 2}); c != want {
		t.Fatalf("the check of N2 on day 6 is %+v, want %+v", c, want)
	}
}

// A check needs 6 hours on the ground at a station. N3 flies UA31 DEN-ORD
// 0600-0800 and UA32 ORD-DEN 1400-1600, and is on the last day before its
// limit. It stands at Chicago from 0800 to 1400, which is 6 hours: UA32
// leaves with the check done, and N3 can fly 3 days more.
//
// When UA31 lands 1 minute late, the stand is 5 hours 59 minutes. N3 has
// no check, and it must have one in the night to come.
func TestACheckNeedsSixHoursAtAStation(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0031", "DEN", "ORD", 6*60, 8*60, "N3"),
		leg738("0032", "ORD", "DEN", 14*60, 16*60, "N3"),
	}}
	start := Options{Calm: true, Checks: map[string]CheckState{"UA/N3": {Days: 3, Since: 16*60 - 24*60}}}
	p := BuildWith(m, testDay, onTime, start)
	if c, want := checkOfTail(t, p, m, "N3"), (Check{Tail: "N3", Left: 3, Done: "ORD"}); c != want {
		t.Fatalf("the check of N3 after 6 hours at Chicago is %+v, want %+v", c, want)
	}
	late := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0031" {
			return 0, 1
		}
		return 0, 0
	}
	p = BuildWith(m, testDay, late, start)
	if c, want := checkOfTail(t, p, m, "N3"), (Check{Tail: "N3", Days: 3}); c != want {
		t.Fatalf("the check of N3 after 5 hours 59 minutes at Chicago is %+v, want %+v", c, want)
	}
	if p.Summary.Cancelled != 0 {
		t.Fatalf("%d flights cancelled, want none", p.Summary.Cancelled)
	}
}

// A swap takes an aircraft to its check, and its days go with it.
//
// N2 is on its last day: it must have its check in the night to come, and
// Denver gives none. At 0000 the plan finds the swap with N1 at Boston.
// N1 is there from 0900 and N2 from 0930. The first leg of the 2 that
// leaves Boston is UA2 at 1000, so each has the other's legs from 1000.
// N2 flies UA2 to Chicago with a turn of 30 minutes, and N1 flies UA12 to
// Denver. No flight is late.
//
// N2 stands at Chicago from 1200. It has stood 6 hours at 1800, and that
// is its check: the day gives it, and so does the night, because the line
// of N1 leaves at 0700. N1 had its check in the night before, and can fly
// 2 days more without one.
//
// On the next day each aircraft flies the line that it ended, under the
// name that the schedule gives that line. The aircraft of the line of N1
// has its check at Chicago and flies. The aircraft of the line of N2 has
// flown 1 day since its check. Without the swap, N2 is over its limit on
// the next day and 2 flights are cancelled.
func TestASwapTakesAnAircraftToItsCheck(t *testing.T) {
	m := checkWorld()
	two, twelve := m.Flights[1], m.Flights[3]
	start := Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 3, Since: 15*60 - 24*60},
	}}
	p := BuildWith(m, testDay, onTime, start)
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: 3}); c != want {
		t.Fatalf("the check of N2 is %+v, want %+v", c, want)
	}
	want := Routing{Tail: "N2", With: "N1", At: "BOS", From: 10 * 60, Night: "ORD"}
	r, changed, ok := p.RouteToCheck(m, "UA", "N2", 0, false)
	if !ok || r != want || len(changed) != 0 {
		t.Fatalf("the swap that the plan finds: %+v %v, changed %v", r, ok, changed)
	}
	if got := r.String(); got != "swap N2 with N1 at BOS from 1000: N2 has its check at ORD in the night" {
		t.Fatalf("the swap in words: %q", got)
	}
	if a, b := p.Aircraft(two), p.Aircraft(twelve); a != "N1" || b != "N2" {
		t.Fatalf("a swap that the plan only looked for is in the day: UA2 by %s, UA12 by %s", a, b)
	}
	if r, _, ok = p.RouteToCheck(m, "UA", "N2", 0, true); !ok || r != want {
		t.Fatalf("the swap that the plan keeps: %+v %v", r, ok)
	}
	if a, b := p.Aircraft(two), p.Aircraft(twelve); a != "N2" || b != "N1" {
		t.Fatalf("after the swap UA2 is flown by %s and UA12 by %s", a, b)
	}
	if p.Summary.Cancelled != 0 || p.Summary.LateAircraft != 0 {
		t.Fatalf("the day after the swap: %+v", p.Summary)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Fatalf("the check of N2 after the swap is %+v, want %+v", c, want)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD"}); c != want {
		t.Fatalf("the check of N1 after the swap is %+v, want %+v", c, want)
	}
	// The plan looks for no second swap: N2 has its check.
	if _, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Fatal("the plan swapped an aircraft that has its check in the night")
	}
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Fatalf("the day after the swap: %d flights cancelled: %+v", p.Summary.Cancelled, fates(p, m))
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Fatalf("the check of the line of N1 on the next day is %+v, want %+v", c, want)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: 1, Left: 2}); c != want {
		t.Fatalf("the check of the line of N2 on the next day is %+v, want %+v", c, want)
	}

	p = BuildWith(m, testDay, onTime, start)
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 2 {
		t.Fatalf("with no swap %d flights are cancelled on the next day, want 2", p.Summary.Cancelled)
	}
}

// The plan keeps no swap that makes the day worse or that takes the check
// from an aircraft that needs it.
//
// With a turn of 45 minutes, N2 lands at Boston at 0930 and cannot leave
// at 1000: UA2 would be 15 minutes late. The plan finds no swap, and the
// day is as it was.
//
// N1 came to Chicago at 0140 and has stood 5 hours 20 minutes at 0700: it
// had no check in the night, and it is on its last day too. Its own line
// takes it back to Chicago at 1200, where it has its check in the evening.
// A swap sends it to Denver with no check, and the plan does not keep it.
func TestThePlanKeepsNoSwapThatCostsAFlightOrACheck(t *testing.T) {
	m := checkWorld()
	two := m.Flights[1]
	due := CheckState{Days: 3, Since: 15*60 - 24*60}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, MinTurn: func(world.Flight) int { return 45 },
		Checks: map[string]CheckState{"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/N2": due}})
	before := p.Snapshot(m)
	if r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Fatalf("the plan kept a swap that makes UA2 late: %+v, %+v", r, p.Of(two))
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Fatal("the day changed when the plan tried a swap and did not keep it")
	}

	p = BuildWith(m, testDay, onTime, Options{Calm: true,
		Checks: map[string]CheckState{"UA/N1": {Days: 3, Since: 100}, "UA/N2": due}})
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Fatalf("the check of N1 is %+v, want %+v", c, want)
	}
	if r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Fatalf("the plan gave the night of N1 away: %+v", r)
	}
	if a := p.Aircraft(two); a != "N1" {
		t.Fatalf("UA2 is flown by %s after a swap that the plan did not keep", a)
	}
}

// A day that leaves an aircraft out of place gives it its check only at a
// station. Operations cancel UA2 at 0930: N1 stays at Boston, which is no
// station, and the night gives it no check. Operations cancel UA12 in
// another day: N2 stays at Boston too.
//
// Then N2 is ferried from Boston to Chicago with the crew of UA12: off at
// 1100, in at 1300. It stands there for the night. Its line begins at
// Denver, and a ferry can leave at the first minute of the next day: 11
// hours. The night gives N2 its check at Chicago.
func TestAnAircraftOutOfPlaceHasItsCheckOnlyAtAStation(t *testing.T) {
	m := checkWorld()
	two, twelve := m.Flights[1], m.Flights[3]
	start := Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 2, Since: 15*60 - 24*60},
	}}
	p := BuildWith(m, testDay, onTime, start)
	p.Update(two, cancelByOperations)
	p.Replan(m, "UA", "N1", 9*60+30)
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD"}); c != want {
		t.Fatalf("the check of N1, which the day leaves at Boston, is %+v, want %+v", c, want)
	}

	p = BuildWith(m, testDay, onTime, start)
	p.Update(twelve, cancelByOperations)
	p.Replan(m, "UA", "N2", 10*60)
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Days: 2, Left: 1}); c != want {
		t.Fatalf("the check of N2, which the day leaves at Boston, is %+v, want %+v", c, want)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "BOS", To: "ORD", Dep: 10*60 + FerryNotice, Block: 120}, 10*60)
	if fe.Failed != "" || fe.Out != 11*60 || fe.In != 13*60 {
		t.Fatalf("the ferry of N2 to Chicago: %+v", fe)
	}
	if c, want := checkOfTail(t, p, m, "N2"), (Check{Tail: "N2", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Fatalf("the check of N2, which the day leaves at Chicago, is %+v, want %+v", c, want)
	}
}

// A plan that is saved and put back has the checks that it had. The day
// has a swap for the check of N2. The plan that takes the state was built
// with other days since the checks. After the state goes back, it has the
// checks of the first plan, and its next day is the next day of the first
// plan.
func TestASavedPlanKeepsTheChecks(t *testing.T) {
	m := checkWorld()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 3, Since: 15*60 - 24*60},
	}})
	if _, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); !ok {
		t.Fatal("no swap for the check of N2")
	}
	var file bytes.Buffer
	if err := gob.NewEncoder(&file).Encode(p.Snapshot(m)); err != nil {
		t.Fatal(err)
	}
	var st PlanState
	if err := gob.NewDecoder(&file).Decode(&st); err != nil {
		t.Fatal(err)
	}
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 2, Since: -60},
		"UA/N2": {Days: 0, Since: -60},
	}})
	if reflect.DeepEqual(p.Checks(m, "UA"), q.Checks(m, "UA")) {
		t.Fatal("the 2 plans have the same checks before the state goes back")
	}
	if err := q.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if got, want := q.Checks(m, "UA"), p.Checks(m, "UA"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the checks after the state went back are %+v, want %+v", got, want)
	}
	if got, want := q.Checks(m, "UA")[1], (Check{Tail: "N2", Left: 3, Done: "ORD", Tonight: "ORD"}); got != want {
		t.Fatalf("the check of N2 after the state went back is %+v, want %+v", got, want)
	}
	// A line that is worked again has the days that the day began with.
	q.Replan(m, "UA", "N2", 8*60)
	if got, want := q.Checks(m, "UA"), p.Checks(m, "UA"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the checks after the line was worked again are %+v, want %+v", got, want)
	}
	p.Rebuild(m, onTime)
	q.Rebuild(m, onTime)
	if got, want := q.Checks(m, "UA"), p.Checks(m, "UA"); !reflect.DeepEqual(got, want) || q.Summary.Cancelled != 0 {
		t.Fatalf("the next day after the state went back: %+v, want %+v, %d cancelled", got, want, q.Summary.Cancelled)
	}
}
