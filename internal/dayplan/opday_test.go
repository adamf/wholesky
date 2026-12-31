package dayplan

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// localWorld is a schedule by the local clock with no flight: 4 carriers
// and their hubs. All Nippon's day begins at 17:14 UTC, which is 02:14 of
// the next date at Tokyo. United's begins at 10:00 UTC, 04:00 at Chicago.
// British Airways' begins at 00:00 UTC, which is 00:00 at London in
// January. Alaska's is given 05:00 UTC, 21:00 of the date before at
// Seattle: no real day begins then, and the case has the date before.
func localWorld() *world.Manifest {
	return &world.Manifest{
		Clock: world.ClockLocal,
		Airports: []world.Airport{
			{IATA: "HND", TZ: "Asia/Tokyo"}, {IATA: "ORD", TZ: "America/Chicago"}, {IATA: "LHR", TZ: "Europe/London"},
			{IATA: "SEA", TZ: "America/Los_Angeles"}, {IATA: "DEL", TZ: "Asia/Kolkata"}, {IATA: "XXX"},
		},
		Carriers: []world.Carrier{
			{Designator: "NH", Hub: "HND", DayStart: 1034}, {Designator: "UA", Hub: "ORD", DayStart: 600},
			{Designator: "BA", Hub: "LHR"}, {Designator: "AS", Hub: "SEA", DayStart: 300},
		},
	}
}

// TestTheDaysOfTheCarriersOfASchedule has each answer of Days, worked by
// hand for 24 January 2027: Tokyo is 9 hours east of UTC, Chicago 6 hours
// west, London at UTC, Seattle 8 hours west, Delhi 5 hours 30 minutes
// east.
func TestTheDaysOfTheCarriersOfASchedule(t *testing.T) {
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	d := DaysOf(localWorld(), day)
	if !d.Local {
		t.Fatal("a schedule with a day that begins at 17:14 UTC is not by the local clock")
	}
	// The bounds: DayStart, and DayStart and 1,440.
	for _, c := range []struct {
		code         string
		begins, ends int
	}{{"NH", 1034, 2474}, {"UA", 600, 2040}, {"BA", 0, 1440}, {"AS", 300, 1740}, {"ZZ", 0, 1440}} {
		if b, e := d.Begins(c.code), d.Ends(c.code); b != c.begins || e != c.ends {
			t.Errorf("the day of %s is from %d to %d, want %d to %d", c.code, b, e, c.begins, c.ends)
		}
	}
	// The date of the operating day that begins on 24 January UTC.
	// 17:14 UTC is 02:14 on the 25th at Tokyo. 10:00 UTC is 04:00 on the
	// 24th at Chicago. 05:00 UTC is 21:00 on the 23rd at Seattle.
	for code, want := range map[string]int{"NH": 25, "UA": 24, "BA": 24, "AS": 23, "ZZ": 24} {
		if got := d.Date(code, day); got.Day() != want || got.Month() != time.January {
			t.Errorf("the operating day of %s that begins on 24 January UTC has the date %s, want %d January", code, got.Format("2 January"), want)
		}
	}
	// The same days from another date of the calendar: the 31st.
	if got := d.Date("NH", day.AddDate(0, 0, 7)); got.Day() != 1 || got.Month() != time.February {
		t.Errorf("All Nippon's day that begins on 31 January UTC has the date %s, want 1 February", got.Format("2 January"))
	}
	if got := d.Date("NH", time.Time{}); !got.IsZero() {
		t.Errorf("no date became %v", got)
	}
	// The clock that the crews live by. Minute 1,260 is 21:00 UTC and
	// 06:00 at Tokyo: the crew of a leg that leaves then reports at 05:00.
	// Minute 720 is 12:00 UTC and 06:00 at Chicago. A carrier that the
	// schedule does not have has the UTC clock.
	for _, c := range []struct {
		code               string
		minute, hour, date int
	}{{"NH", 1260, 6, 25}, {"NH", 1500, 10, 25}, {"UA", 720, 6, 24}, {"BA", 720, 12, 24}, {"AS", 300, 21, 23}, {"ZZ", 720, 12, 24}} {
		at := d.Clock(c.code, c.minute)
		if at.Hour() != c.hour || at.Day() != c.date {
			t.Errorf("minute %d by the clock of %s is %s, want %02d:00 on the %dth", c.minute, c.code, at.Format("15:04 on 2 January"), c.hour, c.date)
		}
		if !at.Equal(day.Add(time.Duration(c.minute) * time.Minute)) {
			t.Errorf("minute %d by the clock of %s is another moment: %v", c.minute, c.code, at)
		}
		if rep := d.Report(c.code, c.minute); at.Sub(rep) != ReportLead || rep.Hour() != (c.hour+23)%24 {
			t.Errorf("the report for minute %d of %s is %s", c.minute, c.code, rep.Format("15:04"))
		}
	}
	// The minute of a carrier's day at which a clock reads a time.
	//   06:00 at Tokyo is 21:00 UTC: minute 1,260, in All Nippon's day.
	//   01:00 at Tokyo is 16:00 UTC: minute 960 is before the day begins
	//   at 1,034, so it is the 01:00 at the day's end, 960 + 1,440.
	//   06:00 at Chicago is 12:00 UTC: 720. 03:00 at Chicago is 09:00
	//   UTC: 540 is before 600, so 1,980.
	//   06:00 at Delhi is 00:30 UTC: 30 for British Airways, and 1,470 for
	//   United, whose day begins at 600.
	//   An airport with no zone has the UTC clock: 06:00 is 360, and
	//   1,800 for United.
	for _, c := range []struct {
		code, at    string
		clock, want int
	}{{"NH", "HND", 360, 1260}, {"NH", "HND", 60, 2400}, {"UA", "ORD", 360, 720}, {"UA", "ORD", 180, 1980},
		{"BA", "DEL", 360, 30}, {"UA", "DEL", 360, 1470}, {"BA", "XXX", 360, 360}, {"UA", "XXX", 360, 1800}, {"UA", "???", 360, 1800},
		{"BA", "LHR", 0, 0}, {"NH", "HND", 134, 1034}, {"NH", "HND", 133, 2473}} {
		if got := d.LocalMinute(c.code, c.at, c.clock); got != c.want {
			t.Errorf("%02d:%02d at %s is minute %d of the day of %s, want %d", c.clock/60, c.clock%60, c.at, got, c.code, c.want)
		}
	}

	// A schedule by the UTC clock: no carrier has a DayStart. Each day is
	// the UTC day, each date the UTC date and each clock the UTC clock,
	// also for a carrier whose hub is far from Greenwich.
	m := localWorld()
	m.Clock = ""
	for i := range m.Carriers {
		m.Carriers[i].DayStart = 0
	}
	u := DaysOf(m, day)
	if u.Local {
		t.Fatal("a schedule with no DayStart is by the local clock")
	}
	for _, code := range []string{"NH", "UA", "BA", "AS", "ZZ"} {
		if b, e := u.Begins(code), u.Ends(code); b != 0 || e != 1440 {
			t.Errorf("by the UTC clock the day of %s is from %d to %d", code, b, e)
		}
		if got := u.Date(code, day); !got.Equal(day) {
			t.Errorf("by the UTC clock the date of %s is %v", code, got)
		}
		if at := u.Clock(code, 1260); at.Hour() != 21 || at.Location() != time.UTC {
			t.Errorf("by the UTC clock minute 1,260 of %s is %v", code, at)
		}
		if got := u.LocalMinute(code, "HND", 360); got != 360 {
			t.Errorf("by the UTC clock 06:00 at Tokyo is minute %d of %s, want 360", got, code)
		}
	}
	// A manifest that does not say so is by the UTC clock, also when a
	// carrier has a DayStart: the day has its bounds, and each clock is
	// the UTC clock.
	m.Carriers[0].DayStart = 1034
	if b := DaysOf(m, day); b.Local || b.Begins("NH") != 1034 || b.Clock("NH", 1260).Hour() != 21 {
		t.Errorf("a manifest with a DayStart and no clock gives days by the local clock, or not the bounds of the day")
	}
	m.Carriers[0].DayStart = 0
	// The manifest says that the schedule is by the local clock, and each
	// day begins at 00:00 UTC: the clocks are the local clocks. 21:00 UTC
	// is 06:00 at Tokyo, and 00:00 UTC is 09:00 of the same date there.
	m.Clock = world.ClockLocal
	l := DaysOf(m, day)
	if !l.Local {
		t.Fatal("a manifest of the local clock gives days by the UTC clock")
	}
	if at := l.Clock("NH", 1260); at.Hour() != 6 {
		t.Errorf("by the local clock minute 1,260 of All Nippon is %v", at)
	}
	if b, got := l.Begins("NH"), l.Date("NH", day); b != 0 || !got.Equal(day) {
		t.Errorf("All Nippon's day begins at %d on %v, want 0 on the UTC date", b, got)
	}
	// No days at all: a plan that was not built from a schedule.
	var none *Days
	if b, e := none.Begins("NH"), none.Ends("NH"); b != 0 || e != 1440 {
		t.Errorf("with no days the day is from %d to %d", b, e)
	}
	if got := none.Date("NH", day); !got.Equal(day) {
		t.Errorf("with no days the date is %v", got)
	}
	if got := none.LocalMinute("NH", "HND", 360); got != 360 {
		t.Errorf("with no days 06:00 is minute %d", got)
	}
	bare := &Plan{Day: day}
	if at := bare.clock("NH", 1260); at.Hour() != 21 {
		t.Errorf("a bare plan has minute 1,260 at %v", at)
	}
	if rep := bare.report("NH", 1260); rep.Hour() != 20 {
		t.Errorf("a bare plan has the report for minute 1,260 at %v", rep)
	}
	if got := bare.Days().Begins("NH"); got != 0 {
		t.Errorf("a bare plan has a day that begins at %d", got)
	}
}

// TestTwoPlansHaveOneWeatherAtOneMoment has the weather of a plan of a
// schedule by the local clock. The world flies 1 date again and again, so
// each day of the world has the same systems. The plan of day 4 has the
// systems of day 3 that are not yet over, those of day 4 and those of day
// 5. A system that begins at minute s of day 4 is in the plan of day 4 at
// s and in the plan of day 3 at s + 1,440, with 1 name and 1 air. A plan
// of a schedule by the UTC clock has the systems of its own day under the
// names of before.
func TestTwoPlansHaveOneWeatherAtOneMoment(t *testing.T) {
	m := localWorld()
	// 25 arrivals a day at each of 3 airports: each can have a system.
	for i := 0; i < 75; i++ {
		to := []string{"HND", "ORD", "LHR"}[i%3]
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: pad(1000 + i), From: "SEA", To: to, DepMin: 700 + i, ArrMin: 900 + i, Tail: "N" + itoa(i)})
	}
	date := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	on := func(day int) *Plan {
		return BuildWith(m, date, nil, Options{NoAirports: true, NoDefects: true, DayN: day})
	}
	p3, p4 := on(3), on(4)
	byName := func(p *Plan) map[string]Cell {
		out := map[string]Cell{}
		for _, c := range p.Weather {
			if _, twice := out[c.Name]; twice {
				t.Errorf("2 systems have the name %s", c.Name)
			}
			out[c.Name] = c
		}
		return out
	}
	c3, c4 := byName(p3), byName(p4)
	both, own := 0, 0
	for name, c := range c4 {
		day := name[len(name)-1:]
		switch day {
		case "3":
			// A system of day 3 is in the plan of day 4 when it ends
			// after 00:00 of day 4. It began before.
			if c.End <= 0 || c.Start >= 0 {
				t.Errorf("the system %s of day 3 is in the plan of day 4 from %d to %d", name, c.Start, c.End)
			}
		case "4":
			own++
			// A system begins from 06:00 to 20:00.
			if c.Start < 360 || c.Start >= 1200 {
				t.Errorf("the system %s of day 4 begins at %d", name, c.Start)
			}
		case "5":
			if c.Start < 1440+360 || c.Start >= 1440+1200 {
				t.Errorf("the system %s of day 5 begins at %d, and it begins from 06:00 to 20:00 of day 5", name, c.Start)
			}
			if _, ok := c3[name]; ok {
				t.Errorf("the plan of day 3 has the system %s of day 5", name)
			}
			continue
		default:
			t.Errorf("the system %s of the plan of day 4 has no day of the 3 at the end of its name", name)
			continue
		}
		o, ok := c3[name]
		if !ok {
			t.Errorf("the plan of day 3 does not have the system %s", name)
			continue
		}
		both++
		if o.Start != c.Start+1440 || o.End != c.End+1440 || o.Air != c.Air || o.Factor != c.Factor || o.RadiusKM != c.RadiusKM || len(o.Snow) != len(c.Snow) {
			t.Errorf("the system %s is from %d to %d with air %v in the plan of day 4, and from %d to %d with air %v in the plan of day 3", name, c.Start, c.End, c.Air, o.Start, o.End, o.Air)
		}
	}
	// A day has 2 to 4 systems, and those of day 4 are in the 2 plans.
	if own < 1 || own > 4 || both < own {
		t.Errorf("the plan of day 4 has %d systems of its day, and %d systems are in the 2 plans", own, both)
	}
	// Each day has the same systems: the plan of day 4 has as many of day
	// 5 as of day 4, and the same air under each.
	for name, c := range c4 {
		if name[len(name)-1:] != "4" {
			continue
		}
		next, ok := c4[name[:len(name)-1]+"5"]
		if !ok || next.Start != c.Start+1440 || next.Air != c.Air {
			t.Errorf("the system %s of day 4 is not in the plan again as a system of day 5, 1,440 minutes later: %+v %v", name, next, ok)
		}
	}
	if got := p4.Summary.Cells; got != len(p4.Weather) || got != len(c4) {
		t.Errorf("the summary has %d systems and the plan %d", got, len(p4.Weather))
	}

	// By the UTC clock: the systems of the day only, with no day in the
	// name, at the minutes that the plan by the local clock has them.
	m.Clock = ""
	for i := range m.Carriers {
		m.Carriers[i].DayStart = 0
	}
	u := on(4)
	if len(u.Weather) != own {
		t.Fatalf("the plan by the UTC clock has %d systems, and the day has %d", len(u.Weather), own)
	}
	for _, c := range u.Weather {
		l, ok := c4[c.Name+"4"]
		if !ok || l.Start != c.Start || l.End != c.End || l.Air != c.Air {
			t.Errorf("the system %s by the UTC clock is from %d to %d, and by the local clock %+v %v", c.Name, c.Start, c.End, l, ok)
		}
	}
}
