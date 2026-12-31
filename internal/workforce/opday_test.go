package workforce

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// nipponWorld is a schedule by the local clock: All Nippon, whose day
// begins at 17:14 UTC (minute 1,034), 02:14 at its hub at Tokyo, and a
// regional operator that flies for it and sells no flight of its own. The
// first aircraft flies HND-ITM from 06:00 to 07:10 by the clock of Tokyo,
// which is 21:00 to 22:10 UTC, and back from 08:00 to 09:10. The operator's
// aircraft flies HND-KIX from 07:00 to 08:15 and back from 09:00 to 10:15.
func nipponWorld() *world.Manifest {
	tokyo := func(hhmm int) int { return hhmm/100*60 + hhmm%100 - 9*60 + 24*60 }
	leg := func(n, from, to string, dep, arr int, tail, operator string) world.Flight {
		return world.Flight{Carrier: "NH", Number: n, From: from, To: to, DepMin: tokyo(dep), ArrMin: tokyo(arr), BlockMin: tokyo(arr) - tokyo(dep),
			Seats: 180, Equipment: "738", Tail: tail, Operator: operator}
	}
	return &world.Manifest{
		Clock:     world.ClockLocal,
		Airports:  []world.Airport{{IATA: "HND", TZ: "Asia/Tokyo"}, {IATA: "ITM", TZ: "Asia/Tokyo"}, {IATA: "KIX", TZ: "Asia/Tokyo"}},
		Carriers:  []world.Carrier{{Designator: "NH", Hub: "HND", Country: "Japan", DayStart: 1034}},
		Operators: []world.Carrier{{Designator: "EH", Hub: "HND", Country: "Japan"}},
		Flights: []world.Flight{
			leg("0011", "HND", "ITM", 600, 710, "J1", ""),
			leg("0012", "ITM", "HND", 800, 910, "J1", ""),
			leg("0021", "HND", "KIX", 700, 815, "J2", "EH"),
			leg("0022", "KIX", "HND", 900, 1015, "J2", "EH"),
		},
	}
}

// TestTheCrewsOfACarrierLiveByTheClockOfItsHub has the hours of the
// roster in a schedule by the local clock. The figures are worked by hand:
// Tokyo is 9 hours east of UTC, so 05:00 at Tokyo is 20:00 UTC, minute
// 1,200 of a day that begins at minute 1,034, and 01:00 at Tokyo is 16:00
// UTC, minute 960 and 1,440, because 960 is before the day begins.
func TestTheCrewsOfACarrierLiveByTheClockOfItsHub(t *testing.T) {
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	m := nipponWorld()
	w := New(m, day, nil)
	// The carrier, and the operator that has the day and the clock of the
	// carrier that it flies for.
	for _, code := range []string{"NH", "EH"} {
		local := w.clockOf(code)
		if got := local(5 * 60); got != 1200 {
			t.Errorf("05:00 by the clock of %s is minute %d, want 1200", code, got)
		}
		if got := local(60); got != 2400 {
			t.Errorf("01:00 by the clock of %s is minute %d, want 2400", code, got)
		}
	}
	// A crew reports 1 hour before its first leg, by the clock of the hub:
	// at 05:00 for the leg of 06:00 and at 06:00 for the leg of 07:00. By
	// the UTC clock the 2 hours are 20 and 21.
	duties := scheduledDutiesOf(m.Flights, day, w.od)
	if len(duties) != 2 {
		t.Fatalf("the 2 aircraft have %d duties, want 2", len(duties))
	}
	for i, want := range []int{5, 6} {
		rep := duties[i].duty.Report
		if rep.Hour() != want || !rep.Equal(day.Add(time.Duration(m.Flights[2*i].DepMin-60)*time.Minute)) {
			t.Errorf("duty %d reports at %s, want %02d:00 at Tokyo, 1 hour before its leg", i+1, rep.Format("15:04 MST"), want)
		}
	}
	if rep := scheduledDuties(m.Flights, day)[0].duty.Report; rep.Hour() != 20 {
		t.Errorf("with no days of the carriers the first duty reports at %s, want 20:00 UTC", rep.Format("15:04 MST"))
	}
	// A reserve is on call from 05:00 by the clock of the hub for 14
	// hours: the record of a reserve day has minute 1,200 and 840 minutes,
	// in the past that the roster makes and on the day that ends.
	shift := func(clock int) int { return clock + 1000 }
	h := synthesise("NH-P-00001", linePattern(0), 0, true, shift)
	reserve, flight := 0, 0
	for _, rec := range h.days {
		switch rec.kind {
		case kindReserve:
			reserve++
			if rec.report != 1300 || rec.length != 840 {
				t.Fatalf("a reserve day of the past is from %d for %d minutes, want 1300 for 840", rec.report, rec.length)
			}
		case kindFlight:
			flight++
			// A duty of the past reports from 05:00 to 14:00.
			if rec.report < 1300 || rec.report > 1840 {
				t.Fatalf("a duty of the past reports at %d, want 1300 to 1840", rec.report)
			}
		}
	}
	if reserve == 0 || flight == 0 {
		t.Fatalf("the past of a reserve has %d reserve days and %d duties: the test needs 1 of each", reserve, flight)
	}
	r := w.Roster("NH")
	if r == nil {
		t.Fatal("All Nippon has no roster")
	}
	on := map[string]bool{}
	for _, mb := range r.Members {
		if mb.Reserve && mb.line.On(0) && !mb.sick {
			on[mb.ID] = true
		}
	}
	if len(on) == 0 {
		t.Fatal("no reserve of All Nippon is on call on day 0")
	}
	w.NextDay()
	seen := 0
	for _, mb := range w.Roster("NH").Members {
		if !on[mb.ID] || mb.hist.days[0].kind != kindReserve {
			continue
		}
		seen++
		if rec := mb.hist.days[0]; rec.report != 1200 || rec.length != 840 {
			t.Fatalf("the reserve day of %s that ended is from %d for %d minutes, want 1200 for 840", mb.ID, rec.report, rec.length)
		}
	}
	if seen == 0 {
		t.Fatal("no reserve has the day that ended in its record")
	}

	// By the UTC clock the minute is the time of day, also for a carrier
	// whose hub is at Tokyo.
	m.Clock, m.Carriers[0].DayStart = "", 0
	u := New(m, day, nil)
	if got := u.clockOf("NH")(5 * 60); got != 300 {
		t.Errorf("by the UTC clock 05:00 is minute %d, want 300", got)
	}
	if u.od.Local || dayplan.DaysOf(m, day).Local {
		t.Error("a schedule with no DayStart is by the local clock")
	}
}

// TestTheRosterCutsTheDutiesThatThePlanCuts has the duties from which a
// roster is sized, in a schedule by the local clock. All Nippon flies
// HND-ITM from 14:00 to 18:00 by the clock of Tokyo and back from 20:30 to
// 00:30: 8 hours in the air, and 11 hours 30 minutes of duty from the
// report at 13:00. The table of flight duty periods (14 CFR 117, Table B)
// gives 12 hours to a crew that reports from 13:00 to 16:59 for 2 legs: 1
// duty has the 2 legs. By the UTC clock the crew reports at 04:00, and the
// table gives 10 hours: 2 duties. The plan cuts by the clock of the hub,
// and the roster is sized from the duties of the plan.
func TestTheRosterCutsTheDutiesThatThePlanCuts(t *testing.T) {
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	// 14:00 at Tokyo is 05:00 UTC, before the day begins at 17:14 UTC: the
	// minutes are of the next UTC date, 1,440 more.
	tokyo := func(hhmm int) int { return hhmm/100*60 + hhmm%100 - 9*60 + 24*60 }
	m := &world.Manifest{
		Clock:    world.ClockLocal,
		Airports: []world.Airport{{IATA: "HND", TZ: "Asia/Tokyo"}, {IATA: "ITM", TZ: "Asia/Tokyo"}},
		Carriers: []world.Carrier{{Designator: "NH", Hub: "HND", Country: "Japan", DayStart: 1034}},
		Flights: []world.Flight{
			{Carrier: "NH", Number: "0031", From: "HND", To: "ITM", DepMin: tokyo(1400), ArrMin: tokyo(1800), BlockMin: 240, Seats: 180, Equipment: "738", Tail: "J1"},
			{Carrier: "NH", Number: "0032", From: "ITM", To: "HND", DepMin: tokyo(2030), ArrMin: tokyo(2430), BlockMin: 240, Seats: 180, Equipment: "738", Tail: "J1"},
		},
	}
	w := New(m, day, nil)
	local := scheduledDutiesOf(m.Flights, day, w.od)
	if len(local) != 1 || len(local[0].duty.Legs) != 2 {
		t.Fatalf("by the clock of Tokyo the 2 legs are %d duties, want 1 duty of 2 legs", len(local))
	}
	if rep := local[0].duty.Report; rep.Hour() != 13 {
		t.Errorf("the duty reports at %s, want 13:00 at Tokyo", rep.Format("15:04 MST"))
	}
	if utc := scheduledDuties(m.Flights, day); len(utc) != 2 {
		t.Errorf("by the UTC clock the 2 legs are %d duties, want 2: a report at 04:00 has 10 hours", len(utc))
	}
	// The roster of the world is built from the duties of the local
	// clock: 1 duty a day on the line.
	r := w.Roster("NH")
	if r == nil {
		t.Fatal("All Nippon has no roster")
	}
	one := len(r.Members)
	m.Clock, m.Carriers[0].DayStart = "", 0
	for i := range m.Flights {
		// The same legs by the UTC clock: 05:00 to 09:00 and 11:30 to 15:30.
		m.Flights[i].DepMin -= 24 * 60
		m.Flights[i].ArrMin -= 24 * 60
	}
	two := len(New(m, day, nil).Roster("NH").Members)
	if one >= two {
		t.Errorf("the roster has %d members for 1 duty a day and %d for 2: the roster of 1 duty must be the smaller", one, two)
	}
}
