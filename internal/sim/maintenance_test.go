package sim

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// checkWorld is the world of the tests of the check, at a minute of the
// day. UA has its hub at Chicago, which is its only maintenance station.
// N1 flies UA1 ORD-BOS 0700-0900 and UA2 BOS-ORD 1000-1200, and has its
// check at Chicago each night. N2 flies UA11 DEN-BOS 0600-0930 and UA12
// BOS-DEN 1100-1500, and Denver gives it no check. The 2 aircraft are at
// Boston together from 0930 to 1000. N1 has flown 1 day since its check,
// and N2 the days given.
func checkWorld(days, minute int) (*Sim, *world.Manifest) {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		leg("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
		leg("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
	}}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Checks: map[string]dayplan.CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60},
			"UA/N2": {Days: days, Since: 15*60 - 24*60},
		}}),
		Flights: map[string][]world.Flight{"UA": m.Flights}, closed: map[string]bool{}, Airline: airline.New(20 * time.Second)}
	s.clock.Sync(time.Now(), float64(minute), 0)
	return s, m
}

// actions is the actions on a carrier's tape that have some words.
func actions(s *Sim, code, has string) []string {
	var out []string
	for _, e := range s.Airline.Tape(code) {
		if e.Kind == "action" && strings.Contains(e.Text, has) {
			out = append(out, e.Text)
		}
	}
	return out
}

// The desk of a carrier that nobody runs swaps an aircraft that is due
// its check. N2 is on its last day. At 0100 the desk plans the swap with
// N1 at Boston from 1000: N2 flies UA2 to Chicago and has its check
// there, and N1 flies UA12 to Denver. The desk looks once in an hour.
//
// After the swap the aircraft of the line of N2 has flown 1 day since its
// check when the next day begins, and can fly 2 days more: the desk looks
// for its check from the day after.
//
// From the second day the days have the delays that the world draws, and
// UA1 is late at BOS. The crews stay with their legs in a swap: the crew
// of UA2 comes off N1 when UA1 is in, and needs 40 minutes to N2
// (dayplan.CrewConnect). With the swap UA2 waits for its crew, longer
// than it waits for N1 without the swap. The desk makes no swap that
// costs delay while the aircraft can wait a day, and makes it on the
// aircraft's last day: the days 1, 4 and 7 of 8. No flight is cancelled
// on any of them. Until 31 December 2026 a crew changed aircraft in no
// time, the swap cost nothing, and the desk swapped on the days 1, 3, 5
// and 7.
func TestTheDeskSwapsAnAircraftThatIsDueItsCheck(t *testing.T) {
	s, m := checkWorld(3, 60)
	ctx := context.Background()
	two, twelve := m.Flights[1], m.Flights[3]
	_, _, _, due := s.tailSignals("UA", 60)
	if want := []checkSignal{{Tail: "N2", Type: "738", At: "DEN", Days: 3, Due: "in the night to come"}}; !reflect.DeepEqual(due, want) {
		t.Fatalf("the checks that are due: %+v, want %+v", due, want)
	}
	s.routeToChecks(ctx, "UA")
	want := "N2 has its check at ORD in the night: it has the legs of N1 from 1000, when the 2 are at BOS, and N1 has its legs. no flight changed"
	if got := actions(s, "UA", "has its check"); len(got) != 1 || got[0] != want {
		t.Fatalf("the tape after the desk looked: %q", got)
	}
	if a, b := s.fate.Aircraft(two), s.fate.Aircraft(twelve); a != "N2" || b != "N1" {
		t.Fatalf("UA2 is flown by %s and UA12 by %s", a, b)
	}
	all, _, _, due := s.tailSignals("UA", 60)
	if len(due) != 0 {
		t.Fatalf("after the swap these checks are due: %+v", due)
	}
	if a := all[1]; a.Tail != "N2" || a.DaysSince != 0 || a.DaysLeft != 3 || a.Checked != "ORD" || a.CheckTonight != "ORD" || a.Overdue {
		t.Fatalf("N2 on the list of aircraft: %+v", a)
	}
	// The same hour: the desk does not look again.
	s.fate.SwapFrom(m, "UA", "N2", "N1", 60, 10*60) //nolint:errcheck
	s.routeToChecks(ctx, "UA")
	if got := actions(s, "UA", "has its check"); len(got) != 1 {
		t.Fatalf("the desk looked 2 times in 1 hour: %q", got)
	}
	// The next hour.
	s.clock.Sync(time.Now(), 120, 0)
	s.routeToChecks(ctx, "UA")
	if got := actions(s, "UA", "has its check"); len(got) != 2 {
		t.Fatalf("the desk did not look in the next hour: %q", got)
	}
	// The test names the delay that it needs: UA1 is 30 minutes late on
	// each of the 7 days. Each other flight has the draw of the world.
	// Until 1 January 2027 the test took UA1 late from the luck of the
	// draw, and the draw's new sizes had UA1 on time.
	one := m.Flights[0]
	s.draw = func(f world.Flight, day time.Time) (int, int) {
		if f.Carrier == one.Carrier && f.Number == one.Number && f.From == one.From {
			return 30, 30
		}
		return delayFor(f, day)
	}
	swaps := []int{1}
	for day := 2; day <= 8; day++ {
		s.clock.Sync(time.Now(), 0, 0)
		before := len(actions(s, "UA", "has its check"))
		s.newDay()
		if _, _, sum := s.fate.Picture(); sum.Cancelled != 0 {
			t.Fatalf("day %d: %d flights cancelled: %+v", day, sum.Cancelled, s.fate.Checks(m, "UA"))
		}
		if len(actions(s, "UA", "has its check")) > before {
			swaps = append(swaps, day)
			// UA2 has N2, and leaves when its crew is there: 40 minutes
			// after UA1 is in.
			one := s.fate.Of(m.Flights[0])
			wait := m.Flights[0].ArrMin + one.ArrDelay + dayplan.CrewConnect - two.DepMin
			if a := s.fate.Of(two); s.fate.Aircraft(two) != "N2" || wait <= 0 || a.LateCrew != wait || a.DepDelay != wait {
				t.Errorf("day %d: UA2 with %s waits %d minutes for its crew, want %d: %+v", day, s.fate.Aircraft(two), a.LateCrew, wait, a)
			}
		}
	}
	if !reflect.DeepEqual(swaps, []int{1, 4, 7}) {
		t.Fatalf("the desk swapped on the days %v, want 1, 4 and 7", swaps)
	}
}

// A seat that has taken maintenance control is asked about an aircraft
// that is due its check, with the swap that the plan found as the default. While the
// question is open the list of checks has the swap, and the day as a file
// keeps it does not have the aircraft as asked about. The seat answers
// swap, and the plan has the swap.
//
// A seat that answers leave is not asked again on that day, and the plan
// has no swap.
func TestASeatIsAskedAboutAnAircraftThatIsDueItsCheck(t *testing.T) {
	for _, choice := range []string{"swap", "leave"} {
		s, m := checkWorld(3, 60)
		two := m.Flights[1]
		_, token, err := s.Airline.Take("UA", "ops")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
			t.Fatal(err)
		}
		s.routeToChecks(context.Background(), "UA")
		var asked []airline.Decision
		for wait := time.Now().Add(worldWait); len(asked) == 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatal("the seat was asked nothing")
			}
			asked = s.Airline.Inbox("UA")
		}
		_, _, _, due := s.tailSignals("UA", 60)
		if len(due) != 1 || due[0].Swap != "swap N2 with N1 at BOS from 1000: N2 has its check at ORD in the night" {
			t.Fatalf("the checks that are due while the seat is asked: %+v", due)
		}
		if st, _ := s.dayNow(false); len(st.AskedCheck) != 0 {
			t.Fatalf("the day file has %v as asked about while the question is open", st.AskedCheck)
		}
		if a := s.fate.Aircraft(two); a != "N1" {
			t.Fatalf("UA2 is flown by %s before the seat answered", a)
		}
		d := answer(t, s, "UA", token, choice)
		if d.Department != "maintenance" || d.Title != "N2 must have its check in the night to come: swap it with N1 at BOS from 1000" || d.Default != "swap" || optionKeys(d) != "swap, leave" {
			t.Fatalf("the question: %+v", d)
		}
		for wait := time.Now().Add(worldWait); s.desksBusy.Load() > 0; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatal("the desk is still busy after the answer")
			}
		}
		want := map[string]string{"swap": "N2", "leave": "N1"}[choice]
		if a := s.fate.Aircraft(two); a != want {
			t.Fatalf("after the answer %s, UA2 is flown by %s, want %s", choice, a, want)
		}
		if st, _ := s.dayNow(false); !reflect.DeepEqual(st.AskedCheck, []string{"UA/N2"}) {
			t.Fatalf("the day file has %v as asked about, want N2", st.AskedCheck)
		}
		// The next hour: the seat is not asked again.
		s.clock.Sync(time.Now(), 120, 0)
		s.routeToChecks(context.Background(), "UA")
		time.Sleep(50 * time.Millisecond)
		if inbox := s.Airline.Inbox("UA"); len(inbox) != 0 {
			t.Fatalf("after the answer %s the seat is asked again: %+v", choice, inbox)
		}
	}
}

// The desk sends an aircraft that is over its limit to a station. N2 has
// flown 4 days since its check: UA11 and UA12 have no aircraft. At 0100
// the desk ferries N2 to Chicago, the nearest station, which is the only
// one. The crew of UA11 is with the aircraft from 0600: off at 0600, 2
// hours, in at 0800. N2 has stood 6 hours at Chicago at 1400 and has its
// check on that day. The desk sends no second ferry.
func TestTheDeskSendsAnAircraftOverItsLimitToAStation(t *testing.T) {
	s, m := checkWorld(4, 60)
	ctx := context.Background()
	eleven := m.Flights[2]
	if a := s.fate.Of(eleven); a.Reason != "no aircraft: N2 is due its check" {
		t.Fatalf("UA11 with N2 over its limit: %+v", a)
	}
	all, _, _, due := s.tailSignals("UA", 60)
	if want := []checkSignal{{Tail: "N2", Type: "738", At: "DEN", Days: 4, Left: -1, Overdue: true, Due: "over its limit: it does not fly"}}; !reflect.DeepEqual(due, want) {
		t.Fatalf("the checks that are due: %+v, want %+v", due, want)
	}
	if a := all[1]; !a.Overdue || a.DaysSince != 4 || a.DaysLeft != -1 {
		t.Fatalf("N2 on the list of aircraft: %+v", a)
	}
	s.routeToChecks(ctx, "UA")
	got := actions(s, "UA", "flies to its check")
	if len(got) != 1 || !strings.HasPrefix(got[0], "N2 flies to its check at ORD. N2 flies DEN-ORD empty as UA9001 with the crew that is with it: off 0600, in 0800.") {
		t.Fatalf("the tape after the desk looked: %q", got)
	}
	if c := s.fate.Checks(m, "UA")[1]; c.Tail != "N2" || c.Done != "ORD" || c.Overdue {
		t.Fatalf("the check of N2 after the ferry: %+v", c)
	}
	s.clock.Sync(time.Now(), 120, 0)
	s.routeToChecks(ctx, "UA")
	if fe := s.fate.Ferries("UA"); len(fe) != 1 {
		t.Fatalf("the desk sent %d ferries, want 1: %+v", len(fe), fe)
	}
}

// The list of aircraft that a seat reads has the checks: the stations,
// the limit, the hours, the aircraft that are due, and each aircraft with
// its days.
func TestTheListOfAircraftHasTheChecks(t *testing.T) {
	s, _ := checkWorld(2, 60)
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	v, ok := seatWorld{s}.Aircraft("UA")
	if !ok {
		t.Fatal("the world has no list of aircraft for UA")
	}
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Stations   []string         `json:"stations"`
		CheckDays  int              `json:"check_days"`
		CheckHours int              `json:"check_hours"`
		Checks     []map[string]any `json:"checks"`
		Fleet      []map[string]any `json:"fleet"`
	}
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Stations, []string{"ORD"}) || got.CheckDays != 4 || got.CheckHours != 6 {
		t.Fatalf("the rule on the list: %+v", got)
	}
	wantDue := map[string]any{"tail": "N2", "type": "738", "at": "DEN", "days_since_check": 2.0, "days_left": 1.0, "due": "in the night to come or in the next night"}
	if len(got.Checks) != 1 || !reflect.DeepEqual(got.Checks[0], wantDue) {
		t.Fatalf("the checks that are due: %+v, want %+v", got.Checks, wantDue)
	}
	if a := got.Fleet[0]; a["tail"] != "N1" || a["days_since_check"] != 0.0 || a["days_left"] != 3.0 || a["checked"] != "ORD" || a["check_tonight"] != "ORD" {
		t.Fatalf("N1 on the list: %+v", a)
	}
	if a := got.Fleet[1]; a["tail"] != "N2" || a["days_since_check"] != 2.0 || a["days_left"] != 1.0 || a["checked"] != nil || a["check_tonight"] != nil {
		t.Fatalf("N2 on the list: %+v", a)
	}
}

// The desk looks first at the aircraft that is nearest its limit. N20
// flies the times of N2 between Salt Lake City and Boston. N2 can fly 1
// day more and N20 is on its last day, and each needs the night of N1.
// The desk gives it to N20. N2 finds no swap on this day.
func TestTheDeskRoutesTheAircraftNearestItsLimitFirst(t *testing.T) {
	s, m := checkWorld(2, 60)
	for _, f := range m.Flights[2:4] {
		f.Number, f.Tail = "02"+f.Number[2:], "N20"
		if f.From == "DEN" {
			f.From = "SLC"
		} else {
			f.To = "SLC"
		}
		m.Flights = append(m.Flights, f)
	}
	s.Flights["UA"] = m.Flights
	s.fate = dayplan.BuildWith(m, s.fate.Day, nil, dayplan.Options{Calm: true, Checks: map[string]dayplan.CheckState{
		"UA/N1":  {Days: 1, Since: 12*60 - 24*60},
		"UA/N2":  {Days: 2, Since: 15*60 - 24*60},
		"UA/N20": {Days: 3, Since: 15*60 - 24*60},
	}})
	if got := s.fate.Stations(m, "UA"); !reflect.DeepEqual(got, []string{"ORD"}) {
		t.Fatalf("the stations of UA are %v, want ORD", got)
	}
	s.routeToChecks(context.Background(), "UA")
	got := actions(s, "UA", "has its check")
	if len(got) != 1 || !strings.HasPrefix(got[0], "N20 has its check at ORD in the night: it has the legs of N1 from 1000") {
		t.Fatalf("the tape after the desk looked: %q", got)
	}
}

// On its last day, an aircraft that no swap takes to a station goes
// there empty when it has flown its last leg. At 1030 N1 has left Boston
// and no swap is left for N2, which has UA12 to fly: the desk does
// nothing. At 1600 N2 is at Denver with no more legs, and the desk asks
// for a ferry to Chicago. No crew is with N2 and Denver is no crew base.
// The pilots of Chicago come to Denver only on a flight, and after 1600
// the carrier has none from Chicago to Denver: the ferry does not fly, and
// the desk says so once, in the words of the aircraft's machine.
func TestTheDeskFerriesAnAircraftOnItsLastDayAfterItsLastLeg(t *testing.T) {
	s, _ := checkWorld(3, 10*60+30)
	ctx := context.Background()
	s.routeToChecks(ctx, "UA")
	if got := actions(s, "UA", ""); len(got) != 0 {
		t.Fatalf("at 1030 the desk did this for N2, which has a leg to fly: %q", got)
	}
	for _, minute := range []int{16 * 60, 17 * 60} {
		s.clock.Sync(time.Now(), float64(minute), 0)
		s.routeToChecks(ctx, "UA")
	}
	want := "N2 is due its check and stays at DEN: the ferry does not fly: no crew is with N2 at DEN: the reserve crew is at ORD, and N2 is at DEN: a crew comes to an aircraft only on a leg that flies there. No flight of UA goes from a crew base to DEN that a crew can still report for"
	if got := actions(s, "UA", ""); len(got) != 1 || got[0] != want {
		t.Fatalf("the tape after the desk looked at 1600 and at 1700: %q", got)
	}

	// An aircraft that can fly 1 day more waits for a swap on the next
	// day: the desk sends it nowhere.
	s, _ = checkWorld(2, 16*60)
	s.routeToChecks(ctx, "UA")
	if got := actions(s, "UA", ""); len(got) != 0 {
		t.Fatalf("at 1600 the desk did this for N2, which can fly 1 day more: %q", got)
	}

	// An aircraft with a leg that it cannot reach is for the desk's
	// recovery first. Operations cancel UA11 at 0700: N2 is at Denver on
	// its last day, UA12 has no aircraft, and the crew of UA11 is with N2.
	// The desk for the checks does not ferry N2 to Chicago.
	s, m := checkWorld(3, 7*60)
	s.fate.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.fate.Replan(m, "UA", "N2", 7*60)
	if a := s.fate.Of(m.Flights[3]); a.Reason != "no aircraft: N2 is at DEN" {
		t.Fatalf("UA12 after UA11 was cancelled: %+v", a)
	}
	s.routeToChecks(ctx, "UA")
	if got, fe := actions(s, "UA", ""), s.fate.Ferries("UA"); len(got) != 0 || len(fe) != 0 {
		t.Fatalf("the desk did this for N2, which has a leg that it cannot reach: %q %+v", got, fe)
	}
}

// An aircraft that the day takes to a station for the night is not due,
// also on its last day. UA2 leaves Boston at 1800 and lands at Chicago at
// 2000. After the swap from 1100, N2 flies it and has stood 4 hours at
// Chicago when the day ends: the check is of the night. The list of the
// checks that are due is empty.
func TestAnAircraftWithACheckInTheNightIsNotDue(t *testing.T) {
	s, m := checkWorld(3, 60)
	m.Flights[1].DepMin, m.Flights[1].ArrMin = 18*60, 20*60
	s.Flights["UA"] = m.Flights
	s.fate = dayplan.BuildWith(m, s.fate.Day, nil, dayplan.Options{Calm: true, Checks: map[string]dayplan.CheckState{
		"UA/N1": {Days: 1, Since: 20*60 - 24*60},
		"UA/N2": {Days: 3, Since: 15*60 - 24*60},
	}})
	s.routeToChecks(context.Background(), "UA")
	if got := actions(s, "UA", "has its check at ORD in the night: it has the legs of N1 from 1100"); len(got) != 1 {
		t.Fatalf("the tape after the desk looked: %q", actions(s, "UA", ""))
	}
	all, _, _, due := s.tailSignals("UA", 60)
	if a := all[1]; a.Tail != "N2" || a.DaysSince != 3 || a.DaysLeft != 0 || a.Checked != "" || a.CheckTonight != "ORD" {
		t.Fatalf("N2 on the list of aircraft: %+v", a)
	}
	if len(due) != 0 {
		t.Fatalf("these checks are due: %+v", due)
	}
}

// The words for when an aircraft must have its check. An aircraft with 2
// days left has 3 nights. A recorded day holds no aircraft, so an aircraft
// of such a day can be past its limit and fly: the words say so, and do
// not count the nights below 0.
func TestTheWordsForWhenACheckIsDue(t *testing.T) {
	for _, c := range []struct {
		check dayplan.Check
		want  string
	}{
		{dayplan.Check{Left: -1, Overdue: true}, "over its limit: it does not fly"},
		{dayplan.Check{Left: -1}, "past its limit, and the recorded day flies it"},
		{dayplan.Check{Left: -3}, "past its limit, and the recorded day flies it"},
		{dayplan.Check{Left: 0}, "in the night to come"},
		{dayplan.Check{Left: 1}, "in the night to come or in the next night"},
		{dayplan.Check{Left: 2}, "in 3 nights at the latest"},
	} {
		if got := dueWords(c.check); got != c.want {
			t.Errorf("an aircraft with %d days left, over its limit %v: %q, want %q", c.check.Left, c.check.Overdue, got, c.want)
		}
	}
}
