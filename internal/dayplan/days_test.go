package dayplan

import (
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// weekLines is 2 aircraft of 1 carrier. N1 flies Chicago to Boston and
// back each day, then Chicago to Denver and back on each day but Tuesday
// and Saturday, then Chicago to Boston and back each day. N2 flies only a
// rotation to Detroit that does not fly on Tuesday and Saturday.
func weekLines() *world.Manifest {
	leg := func(n, from, to string, dep, block int, tail, days string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block, Tail: tail, Equipment: "738", Seats: 160, Days: days}
	}
	return &world.Manifest{
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}},
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "DEN"}, {IATA: "DTW"}},
		Flights: []world.Flight{
			leg("0001", "ORD", "BOS", 6*60, 120, "N1", ""),
			leg("0002", "BOS", "ORD", 9*60, 120, "N1", ""),
			leg("0003", "ORD", "DEN", 12*60, 120, "N1", "13457"),
			leg("0004", "DEN", "ORD", 15*60, 120, "N1", "13457"),
			leg("0005", "ORD", "BOS", 18*60, 120, "N1", ""),
			leg("0006", "BOS", "ORD", 21*60, 120, "N1", ""),
			leg("0011", "ORD", "DTW", 9*60, 60, "N2", "13457"),
			leg("0012", "DTW", "ORD", 11*60, 60, "N2", "13457"),
		},
	}
}

// The plan flies a flight on its days. 26 January 2027 is a Tuesday. The
// 4 flights of the 2 rotations that do not fly on a Tuesday are off: they
// are not flown, and the plan counts 4 flights and no cancellation. N1
// does not go to Denver, and is at Chicago for its leg at 1800. N2 has
// no leg and no line. A new day is the Wednesday, and each of the 8
// flights flies. The date of the weather and the delays does not move.
func TestThePlanFliesAFlightOnItsDays(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	off := map[string]bool{"0003": true, "0004": true, "0011": true, "0012": true}
	for _, f := range m.Flights {
		a := p.Of(f)
		if a.Off != off[f.Number] {
			t.Errorf("UA%s on a Tuesday: off %v, want %v", f.Number, a.Off, off[f.Number])
		}
		if a.Off && (!a.Cancelled || a.Reason != "not flown on a Tuesday") {
			t.Errorf("UA%s is off with the fate %+v", f.Number, a)
		}
		if !a.Off && (a.Cancelled || a.DepDelay != 0) {
			t.Errorf("UA%s flies on a Tuesday, and its fate is %+v", f.Number, a)
		}
	}
	if flying, out := p.Flying(); flying != 4 || out != 4 {
		t.Errorf("%d flights fly and %d are off, want 4 and 4", flying, out)
	}
	if p.Summary.Flights != 4 || p.Summary.Cancelled != 0 {
		t.Errorf("the summary has %d flights and %d cancelled, want 4 and 0", p.Summary.Flights, p.Summary.Cancelled)
	}
	fleet := p.Fleet(m, "UA", -1)
	if len(fleet) != 1 || fleet[0].Tail != "N1" || len(fleet[0].Next) != 4 {
		t.Fatalf("the aircraft with a line on a Tuesday: %+v, want N1 with 4 legs", fleet)
	}
	// A flight that is off holds no slot and changes no count when it is
	// worked again.
	p.Update(m.Flights[2], func(*Flight) {})
	p.Surface(m, 13*60)
	if p.Summary.Cancelled != 0 || p.Of(m.Flights[4]).Cancelled {
		t.Errorf("after the airports were worked again: %d cancelled, UA5 %+v", p.Summary.Cancelled, p.Of(m.Flights[4]))
	}

	// A world that starts again in the day builds the same day: the
	// calendar does not move.
	p.RebuildFrom(m, onTime, nil, nil)
	if flying, out := p.Flying(); flying != 4 || out != 4 || !p.Calendar.Equal(tuesday) {
		t.Errorf("the same day built again: %d flights fly and %d are off, on %s", flying, out, p.Calendar.Format("2006-01-02"))
	}

	p.Rebuild(m, onTime)
	if !p.Calendar.Equal(tuesday.AddDate(0, 0, 1)) || !p.Day.Equal(testDay) {
		t.Fatalf("after a new day the calendar is %s and the day %s", p.Calendar.Format("2006-01-02"), p.Day.Format("2006-01-02"))
	}
	if flying, out := p.Flying(); flying != 8 || out != 0 || p.Summary.Flights != 8 || p.Summary.Cancelled != 0 {
		t.Errorf("on the Wednesday %d flights fly and %d are off; the summary has %d and %d cancelled", flying, out, p.Summary.Flights, p.Summary.Cancelled)
	}
	if fleet := p.Fleet(m, "UA", -1); len(fleet) != 2 || len(fleet[0].Next) != 6 || len(fleet[1].Next) != 2 {
		t.Errorf("the aircraft of the Wednesday: %+v", fleet)
	}
	// A copy of the schedule has the lines of the Wednesday too: the plan
	// works them out with the date that it now has.
	again := *m
	if fleet := p.Fleet(&again, "UA", -1); len(fleet) != 2 {
		t.Errorf("the aircraft of the Wednesday on a copy of the schedule: %+v", fleet)
	}
	p.Fleet(m, "UA", -1)
	// The week from the Wednesday: 8 flights on each day but the Saturday.
	want := []int{8, 8, 4, 8, 8, 4}
	for _, n := range want {
		p.Rebuild(m, onTime)
		if flying, _ := p.Flying(); flying != n {
			t.Errorf("on the %s %d flights fly, want %d", p.Calendar.Weekday(), flying, n)
		}
	}
	if p.Calendar.Weekday() != time.Tuesday {
		t.Errorf("7 new days after a Tuesday the day is a %s", p.Calendar.Weekday())
	}
}

// With no calendar each flight flies on each day, as before a flight had
// days. In this schedule N2 has only a Tuesday in its days. No aircraft
// has stood a day, and N2 begins with the days that its name gives it.
func TestAPlanWithNoCalendarFliesEachFlight(t *testing.T) {
	m := weekLines()
	m.Flights[6].Days, m.Flights[7].Days = "2", "2"
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	for day := 0; day < 3; day++ {
		if flying, off := p.Flying(); flying != 8 || off != 0 || p.Summary.Flights != 8 {
			t.Fatalf("day %d: %d flights fly and %d are off", day, flying, off)
		}
		all, _ := p.lines(m)
		if got, want := p.checkOf("UA/N2", all["UA/N2"]).Days, int(hash("UA/N2", "check")%CheckDays); day == 0 && (got != want || want == 0) {
			t.Errorf("N2 begins with %d days since its check, and its name gives %d", got, want)
		}
		p.Rebuild(m, onTime)
	}
	if !p.Calendar.IsZero() {
		t.Errorf("a plan with no calendar has the date %s after 3 days", p.Calendar)
	}
}

// An aircraft whose line had no leg on the day before stood that day, and
// begins with 0 days since its check. N2 does not fly on a Tuesday. On
// the Wednesday it has 0 days, and on the Thursday 1. N1 flies each day,
// and has the days that its name gives it on each first day.
func TestAnAircraftThatStoodADayHasHadItsCheck(t *testing.T) {
	m := weekLines()
	// The state with which the aircraft of a line begins the day.
	days := func(p *Plan, tail string) int {
		all, _ := p.lines(m)
		legs := all[lineKey("UA", tail)]
		if len(legs) == 0 {
			t.Fatalf("%s has no line", tail)
		}
		return p.checkOf(lineKey("UA", tail), legs).Days
	}
	wednesday := time.Date(2027, 1, 27, 0, 0, 0, 0, time.UTC)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: wednesday})
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	named := int(hash("UA/N2", "check") % CheckDays)
	if named == 0 {
		t.Fatal("the name N2 gives 0 days: the test needs another name")
	}
	if got := days(q, "N2"); got != named {
		t.Errorf("with no calendar N2 begins with %d days, and its name gives %d", got, named)
	}
	if got := days(p, "N2"); got != 0 {
		t.Errorf("N2 stood on the Tuesday and begins the Wednesday with %d days since its check", got)
	}
	if got, want := days(p, "N1"), days(q, "N1"); got != want {
		t.Errorf("N1 flew on the Tuesday and begins with %d days, want %d", got, want)
	}
	// A plan that begins on a Thursday: N2 flew on the Wednesday.
	r := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: wednesday.AddDate(0, 0, 1)})
	if got := days(r, "N2"); got != named {
		t.Errorf("N2 flew on the Wednesday and begins the Thursday with %d days, want %d", got, named)
	}
}

// A flight that is off takes no slot of a regulation. 5 flights of 5
// aircraft are due at Denver at 1000, 1010, 1020, 1030 and 1040, and the
// second does not fly on a Tuesday. Weather leaves Denver half of its 5
// arrivals an hour from 1000: 2 an hour, a slot each 30 minutes. On a
// Tuesday the 4 flights take the slots of 1000, 1030, 1100 and 1130, and
// the last waits 50 minutes. On a Wednesday the 5 take 5 slots, and the
// last waits 80.
func TestAFlightThatIsOffTakesNoSlot(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Airports: []world.Airport{{IATA: "ORD"}, {IATA: "DEN"}}}
	for i := 0; i < 5; i++ {
		days := ""
		if i == 1 {
			days = "13457"
		}
		dep := 8*60 + 10*i
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "010" + string(rune('1'+i)), From: "ORD", To: "DEN", DepMin: dep, ArrMin: dep + 120, BlockMin: 120,
			Tail: "N" + string(rune('1'+i)), Equipment: "738", Seats: 160, Days: days})
	}
	weather := []Cell{{Name: "DENA", Airports: []string{"DEN"}, Start: 10 * 60, End: 13 * 60, Factor: 0.5}}
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		day  time.Time
		want int
	}{{tuesday, 50}, {tuesday.AddDate(0, 0, 1), 80}} {
		p := BuildWith(m, testDay, onTime, Options{Weather: weather, Calendar: c.day, NoAirports: true})
		if got := p.Of(m.Flights[4]).ATFM; got != c.want {
			t.Errorf("on a %s the last flight waits %d minutes for its slot, want %d", c.day.Weekday(), got, c.want)
		}
	}
}

// A saved day has the date of its day of the week. A plan of a Wednesday
// that takes a saved Tuesday is of the Tuesday: 4 flights fly and N2 has
// no line. The new day after it is the Wednesday. A day that was saved
// with no date leaves the plan the date that it has.
func TestASavedDayHasItsDateOfTheCalendar(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	saved := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday}).Snapshot(m)
	if !saved.Calendar.Equal(tuesday) {
		t.Fatalf("the saved day has the date %s", saved.Calendar)
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday.AddDate(0, 0, 1)})
	if err := p.Restore(m, saved); err != nil {
		t.Fatal(err)
	}
	if flying, off := p.Flying(); flying != 4 || off != 4 || !p.Calendar.Equal(tuesday) || len(p.Fleet(m, "UA", -1)) != 1 {
		t.Errorf("the plan that took the saved Tuesday: %d flights fly, %d are off, on %s, with %d aircraft in a line", flying, off, p.Calendar.Format("Monday"), len(p.Fleet(m, "UA", -1)))
	}
	p.Rebuild(m, onTime)
	if flying, _ := p.Flying(); flying != 8 || p.Calendar.Weekday() != time.Wednesday {
		t.Errorf("the day after the saved Tuesday: %d flights fly on a %s", flying, p.Calendar.Weekday())
	}
	undated := saved
	undated.Calendar = time.Time{}
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	if err := q.Restore(m, undated); err != nil {
		t.Fatal(err)
	}
	if !q.Calendar.Equal(tuesday) {
		t.Errorf("a day that was saved with no date gave the plan the date %s", q.Calendar)
	}
}

// A flight that is off is not a cancellation, and the plan does not hold
// it as one. The world asks the plan before it announces a cancellation:
// the plan says that it holds the cancellation of UA1, which a seat
// cancelled, and that it holds none of UA3, which is off on the Tuesday.
// A flight that flies is not held either. A world can ask from the work
// that the plan gives it to do, while the plan holds its lock: the date
// is read with no lock.
func TestThePlanAnnouncesNoCancellationOfAFlightThatIsOff(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	if fate := p.Of(m.Flights[2]); !fate.Off || !fate.Cancelled {
		t.Fatalf("UA3 on a Tuesday has the fate %+v", fate)
	}
	if _, held := p.Announce(m, m.Flights[2], 0); held {
		t.Error("the plan holds the flight that is off as a cancellation to announce")
	}
	if _, held := p.Announce(m, m.Flights[4], 0); held {
		t.Error("the plan holds a flight that flies as a cancellation to announce")
	}
	p.Update(m.Flights[0], func(pf *Flight) { pf.Cancelled, pf.Reason = true, "cancelled by the seat" })
	if _, held := p.Announce(m, m.Flights[0], 0); !held {
		t.Error("the plan does not hold the cancellation of UA1")
	}
	var inside time.Time
	p.Update(m.Flights[4], func(*Flight) { inside = p.CalendarDay() })
	if !inside.Equal(tuesday) {
		t.Errorf("the date that is read while the plan holds its lock is %s", inside)
	}
}

// A world gives the plan the date of each new day. The new day after the
// Tuesday is built for the Friday 29 January, as a world does that
// starts again 3 days later: 8 flights fly. Built for the Saturday 30
// January, 4 fly. The plan that is given no date has no calendar from
// then, and each flight flies.
func TestTheNewDayIsOfTheDateThatTheWorldGives(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	for _, c := range []struct {
		day         time.Time
		flying, off int
	}{{tuesday.AddDate(0, 0, 3), 8, 0}, {tuesday.AddDate(0, 0, 4), 4, 4}, {time.Time{}, 8, 0}} {
		p.RebuildOn(m, onTime, c.day)
		if flying, off := p.Flying(); flying != c.flying || off != c.off || !p.CalendarDay().Equal(c.day) || !p.Calendar.Equal(c.day) {
			t.Errorf("the day built for %s: %d flights fly and %d are off on %s, want %d and %d", c.day.Format("Monday 2006-01-02"), flying, off, p.CalendarDay().Format("2006-01-02"), c.flying, c.off)
		}
	}
}

// An aircraft that rests out of place stays there. N2 has the days 13457.
// The Monday left it at Denver, and the Tuesday begins with it there. On
// the Tuesday it has no leg. The Wednesday begins with it at Denver still:
// its first leg, UA11 from Chicago at 0900, has no aircraft. Before, the
// Tuesday worked only the lines that had a leg, and the Wednesday had the
// aircraft at Chicago: a ferry that nobody flew. A world that starts
// again on the Tuesday keeps the aircraft at Denver too.
func TestAnAircraftThatRestsOutOfPlaceStaysThere(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	// N1 begins the Tuesday at Boston, which is no crew base. Its first leg
	// has no aircraft, and its second leg leaves Boston with no crew: the
	// crew is at Chicago. N1 flies no leg, and stays at Boston too.
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday, Starts: map[string]string{"UA/N2": "DEN", "UA/N1": "BOS"}})
	p.RebuildFrom(m, onTime, p.Starts(), nil)
	if got := p.Starts(); got["UA/N2"] != "DEN" || got["UA/N1"] != "BOS" {
		t.Fatalf("the Tuesday that is built again begins with %v, want N2 at DEN and N1 at BOS", got)
	}
	if first, second := p.Of(m.Flights[0]), p.Of(m.Flights[1]); !first.NoAircraft() || second.Reason != "crew: the crew is at ORD" {
		t.Fatalf("N1 from Boston: UA1 %+v, UA2 %+v", first, second)
	}
	p.Rebuild(m, onTime)
	if got := p.Starts(); len(got) != 2 || got["UA/N2"] != "DEN" || got["UA/N1"] != "BOS" {
		t.Errorf("the Wednesday begins with %v, want N2 at DEN and N1 at BOS", got)
	}
	if fate := p.Of(m.Flights[6]); !fate.Cancelled || !fate.NoAircraft() {
		t.Errorf("UA11 on the Wednesday, with its aircraft at Denver: %+v", fate)
	}
	// An aircraft that rests where its line begins has no start to keep.
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	q.Rebuild(m, onTime)
	if got := q.Starts(); len(got) != 0 || q.Of(m.Flights[6]).Cancelled {
		t.Errorf("the Wednesday after a Tuesday with each aircraft in place begins with %v", got)
	}
}

// A ferry is for the flights of the day. On the Tuesday UA4 from Denver
// is off: a ferry of N1 to Denver for UA4 does not fly, and the plan says
// why. Before, it flew at 2330, after the last leg of N1, and the day left
// the aircraft at Denver. N2 has no leg on the Tuesday: the plan works a
// ferry with the legs of its aircraft, and has none for N2. Before, the
// plan kept that ferry with no time to leave. With no calendar N2 flies
// each day, and a ferry of it is worked.
func TestAFerryIsForAFlightOfTheDay(t *testing.T) {
	m := weekLines()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Calendar: tuesday})
	got, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "DEN", Dep: 12 * 60, Block: 120, Before: Key(m.Flights[3])}, 11*60)
	if got.Failed != "the flight that it is for is not flown on a Tuesday" || len(p.Ferries("UA")) != 0 {
		t.Errorf("a ferry for UA4, which is off: %+v, with %d ferries in the plan", got, len(p.Ferries("UA")))
	}
	got, _ = p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "DTW", Dep: 12 * 60, Block: 60}, 11*60)
	if got.Failed != "the aircraft has no flight on the day" || len(p.Ferries("UA")) != 0 {
		t.Errorf("a ferry of N2, which has no leg on the Tuesday: %+v, with %d ferries in the plan", got, len(p.Ferries("UA")))
	}
	if left := p.Left(); len(left) != 0 {
		t.Errorf("the day leaves %v out of place", left)
	}
	plain := BuildWith(m, testDay, onTime, Options{Calm: true})
	if got, _ = plain.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "DTW", Dep: 13 * 60, Block: 60, Before: Key(m.Flights[7])}, 12*60+30); strings.HasPrefix(got.Failed, "the aircraft has no flight") || strings.HasPrefix(got.Failed, "the flight that it is for") {
		t.Errorf("a ferry of N2 in a world with no calendar: %+v", got)
	}
}
