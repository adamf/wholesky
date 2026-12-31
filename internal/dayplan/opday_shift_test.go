package dayplan_test

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// shiftWorld is a world of 1 carrier, XX, with its hub at HUB and 4 other
// airports, 5 aircraft of 1 type and 2 of another. start is the minute of
// the UTC day at which the carrier's day begins, and zone the time zone in
// which that minute is 00:00 by the clock of each airport. The times
// below are by that clock.
//
//	first (738)  0001 HUB-SA1 0600-0730  0002 SA1-HUB 0815-0945  0003 HUB-SA2 1045-1245
//	             0004 SA2-HUB 1345-1545  0005 HUB-SA1 1700-1830  0006 SA1-HUB 1915-2045
//	N2 (738)     0011 SA3-HUB 0630-0830  0012 HUB-SA3 0930-1130  0013 SA3-HUB 1230-1430
//	             0014 HUB-SA3 1900-2100
//	N3 (AT7)     0021 HUB-SA4 0700-0800  0022 SA4-HUB 0840-0940
//	             0023 HUB-SA4 1600-1700  0024 SA4-HUB 1740-1840, the 2 on Tuesdays only
//	N4 (AT7)     0031 SA4-HUB 0610-0710  0032 HUB-SA2 0800-0930  0033 SA2-HUB 1010-1140
//	             0034 HUB-SA4 2000-2100
//	N5 (738)     0042 SA2-HUB 0500-0700  0041 HUB-SA2 2130-2330
//	N6 (738)     0051 HUB-SA1 0800-0930  0052 SA1-HUB 1015-1145, on Mondays and Tuesdays
//	N7 (738)     0061 HUB-SA1 0810-0940  0062 SA1-HUB 1030-1200, on Wednesdays
//
// The first aircraft has a name that finds a defect on day 0.
func shiftWorld(start int, zone, first string) (*world.Manifest, func(hhmm int) int) {
	// A day that begins at 00:00 UTC with the UTC clock at each airport
	// is a schedule by the UTC clock.
	m := &world.Manifest{}
	if start != 0 {
		m.Clock = world.ClockLocal
	}
	for _, a := range []struct {
		iata     string
		lat, lon float64
	}{{"HUB", 40, 20}, {"SA1", 44, 20}, {"SA2", 40, 28}, {"SA3", 35, 14}, {"SA4", 41.5, 21}} {
		m.Airports = append(m.Airports, world.Airport{IATA: a.iata, Name: a.iata, City: a.iata, Country: "Nowhere", Lat: a.lat, Lon: a.lon, TZ: zone})
	}
	m.Carriers = []world.Carrier{{Designator: "XX", Name: "Shift Air", Hub: "HUB", DayStart: start, Routes: 8}}
	local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + start }
	leg := func(num, from, to string, dep, arr int, tail, typ string, seats int, days string) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "XX", Number: num, From: from, To: to, DepMin: local(dep), ArrMin: local(arr), BlockMin: local(arr) - local(dep),
			Tail: tail, Equipment: typ, Seats: seats, KM: 500, Days: days})
	}
	leg("0001", "HUB", "SA1", 600, 730, first, "738", 160, "")
	leg("0002", "SA1", "HUB", 815, 945, first, "738", 160, "")
	leg("0003", "HUB", "SA2", 1045, 1245, first, "738", 160, "")
	leg("0004", "SA2", "HUB", 1345, 1545, first, "738", 160, "")
	leg("0005", "HUB", "SA1", 1700, 1830, first, "738", 160, "")
	leg("0006", "SA1", "HUB", 1915, 2045, first, "738", 160, "")
	leg("0011", "SA3", "HUB", 630, 830, "N2", "738", 160, "")
	leg("0012", "HUB", "SA3", 930, 1130, "N2", "738", 160, "")
	leg("0013", "SA3", "HUB", 1230, 1430, "N2", "738", 160, "")
	leg("0014", "HUB", "SA3", 1900, 2100, "N2", "738", 160, "")
	leg("0021", "HUB", "SA4", 700, 800, "N3", "AT7", 70, "")
	leg("0022", "SA4", "HUB", 840, 940, "N3", "AT7", 70, "")
	leg("0023", "HUB", "SA4", 1600, 1700, "N3", "AT7", 70, "2")
	leg("0024", "SA4", "HUB", 1740, 1840, "N3", "AT7", 70, "2")
	leg("0031", "SA4", "HUB", 610, 710, "N4", "AT7", 70, "")
	leg("0032", "HUB", "SA2", 800, 930, "N4", "AT7", 70, "")
	leg("0033", "SA2", "HUB", 1010, 1140, "N4", "AT7", 70, "")
	leg("0034", "HUB", "SA4", 2000, 2100, "N4", "AT7", 70, "")
	leg("0042", "SA2", "HUB", 500, 700, "N5", "738", 160, "")
	leg("0041", "HUB", "SA2", 2130, 2330, "N5", "738", 160, "")
	leg("0051", "HUB", "SA1", 800, 930, "N6", "738", 160, "12")
	leg("0052", "SA1", "HUB", 1015, 1145, "N6", "738", 160, "12")
	leg("0061", "HUB", "SA1", 810, 940, "N7", "738", 160, "3")
	leg("0062", "SA1", "HUB", 1030, 1200, "N7", "738", 160, "3")
	return m, local
}

// shiftDate is the date of the carrier's operating day in each run: a
// Tuesday.
var shiftDate = time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)

// shiftOwn is each flight's own delay on the date of the carrier's day,
// and 1 minute more on another date: a plan that draws the delay from the
// UTC date, where that is another date, has other figures.
func shiftOwn(f world.Flight, day time.Time) (dep, arr int) {
	switch f.Number {
	case "0001", "0041":
		dep, arr = 10, 5
	case "0002":
		dep, arr = 157, 152
	case "0031":
		dep, arr = 13, 8
	case "0042":
		dep, arr = 19, 14
	}
	if !day.Equal(shiftDate) {
		dep, arr = dep+1, arr+1
	}
	return dep, arr
}

// flyShifted flies 2 days of shiftWorld and gives each figure of the
// carrier as text, with each minute of the day counted from the minute at
// which the carrier's day begins.
func flyShifted(t *testing.T, start int, zone string, utc time.Time, first string) []string {
	t.Helper()
	m, local := shiftWorld(start, zone, first)
	wf := workforce.New(m, utc, nil)
	flight := func(number string) world.Flight {
		for _, f := range m.Flights {
			if f.Number == number {
				return f
			}
		}
		t.Fatalf("no flight %s", number)
		return world.Flight{}
	}
	// Where each aircraft was on the day before: at the end of its line,
	// since its last arrival.
	since := func(number string) int { return flight(number).ArrMin - 24*60 }
	checks := map[string]dayplan.CheckState{
		"XX/" + first: {Days: 3, Since: since("0006")},
		"XX/N2":       {Days: 3, Since: since("0014")},
		"XX/N3":       {Days: 1, Since: since("0022")},
	}
	cancel := map[string]string{dayplan.Key(flight("0014")): "cancelled by operations", dayplan.Key(flight("0034")): "cancelled by operations"}
	p := dayplan.BuildWith(m, utc, shiftOwn, dayplan.Options{Calm: true, Staff: wf, Checks: checks, Cancel: cancel, Calendar: utc})
	var out []string
	say := func(format string, args ...any) { out = append(out, fmt.Sprintf(format, args...)) }
	rel := func(minute int) int { return minute - start }
	for d := 0; d < 2; d++ {
		say("day %d is a %s", d, p.Days().Date("XX", p.CalendarDay()).Weekday())
		for _, s := range p.Strays(m, "XX") {
			say("day %d before the ferry: %s is at %s and its line begins at %s", d, s.Tail, s.At, s.Begins)
		}
		if d == 0 {
			// At 15:00 the airline sends N4 from the hub to where its
			// line begins. It leaves at 21:30.
			fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "XX", Aircraft: "N4", From: "HUB", To: "SA4", Dep: local(2130), Block: 40}, local(1500))
			say("day %d ferry of N4: out %d in %d failed %q", d, rel(fe.Out), rel(fe.In), fe.Failed)
			// At 19:00 it sends N3 to SA3, where its line has no leg.
			fe, _ = p.AddFerry(m, dayplan.Ferry{Carrier: "XX", Aircraft: "N3", From: "HUB", To: "SA3", Dep: local(2000), Block: 100}, local(1900))
			say("day %d ferry of N3: out %d in %d failed %q", d, rel(fe.Out), rel(fe.In), fe.Failed)
		} else {
			// Before the day begins the airline asks for a ferry of N3
			// from SA3, where the day before left it, to where its line
			// begins, as early as the pilots can fly it.
			fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "XX", Aircraft: "N3", From: "SA3", To: "HUB", Dep: local(0), Block: 100}, -1)
			if fe.Failed != "" {
				fe.Out, fe.In = start, start
			}
			say("day %d ferry of N3 before the day: out %d in %d failed %q", d, rel(fe.Out), rel(fe.In), fe.Failed)
		}
		// What the desk that solves the day has: its first and its last
		// minute. And what the maintenance desk can do at 10:00.
		pr := p.Problem(m, "XX", -1, dayplan.SolveOptions{})
		say("day %d the solver has the day from %d to %d", d, rel(pr.Now), rel(pr.End))
		for _, tail := range []string{first, "N2", "N3", "N5"} {
			r, _, ok := p.RouteToCheck(m, "XX", tail, local(1000), false)
			if ok {
				r.From = rel(r.From)
			}
			say("day %d a route to a check for %s: %v %s", d, strings.ReplaceAll(tail, first, "first"), ok, strings.ReplaceAll(fmt.Sprintf("%+v", r), first, "first"))
		}
		for _, ad := range p.Defects(m, "XX", local(1000)) {
			for _, df := range ad.Open {
				say("day %d at 10:00 the defect %s of %s can be fixed now: %v", d, df.Item.Number, strings.ReplaceAll(ad.Tail, first, "first"), p.CanFixNow(m, "XX", ad.Tail, df, local(1000)))
			}
		}
		flights := append([]world.Flight(nil), m.Flights...)
		sort.Slice(flights, func(i, j int) bool { return flights[i].Number < flights[j].Number })
		for _, f := range flights {
			a := p.Of(f)
			by := p.Aircraft(f)
			if by == first {
				by = "first"
			}
			say("day %d %s: off %v cancelled %v code %q out %d in %d own %d aircraft %d crew %d duty %d reserve %v extended %v by %s: %s",
				d, f.Number, a.Off, a.Cancelled, a.Code, a.DepDelay, a.ArrDelay, a.Own, a.LateAircraft, a.LateCrew, a.Duty, a.Reserve, a.Extended, by, strings.ReplaceAll(a.Reason, first, "first"))
		}
		for _, c := range p.Checks(m, "XX") {
			if c.Tail == first {
				c.Tail = "first"
			}
			say("day %d check %+v", d, c)
		}
		for _, s := range p.Strays(m, "XX") {
			say("day %d stray %s at %s begins %s", d, s.Tail, s.At, s.Begins)
		}
		for _, fe := range p.Ferries("XX") {
			say("day %d ferry %s %s-%s out %d in %d", d, fe.Aircraft, fe.From, fe.To, rel(fe.Out), rel(fe.In))
		}
		for _, ad := range p.Defects(m, "XX", start+24*60-1) {
			for _, df := range append(append([]dayplan.Defect(nil), ad.Open...), ad.Closed...) {
				say("day %d defect of %s: item %s found on day %d at %d, closed at %q", d, strings.ReplaceAll(ad.Tail, first, "first"), df.Item.Number, df.Day, rel(df.Minute), df.At)
			}
		}
		_, _, sum := p.Picture()
		say("day %d summary %+v", d, sum)
		if c, ok := wf.Costs("XX", float64(start+24*60-1)); ok {
			say("day %d crews: %+v", d, c)
		}
		if r := wf.Roster("XX"); r != nil {
			say("day %d roster: %d members", d, len(r.Members))
		}
		wf.NextDay()
		p.Rebuild(m, shiftOwn)
	}
	return out
}

// TestAShiftedDayOfACarrierIsTheSameDay is the guard of the operating day
// in the plan. It flies 2 days of a carrier whose day begins at 00:00 UTC
// in a world whose clocks are the UTC clock. Then it flies the same
// carrier with its DayStart, each minute of each flight and the time zone
// of each airport moved by 9 hours, and by 19 hours. In the third run the
// carrier's day begins at 19:00 UTC, which is 00:00 of the next date at
// its airports, so the world flies the UTC date before. Each figure of the
// carrier is the same in the 3 runs. A place of the plan or of the roster
// that reads 0, 1,440, the UTC date or the UTC clock where it must read
// the carrier's day or its clock gives another figure in a moved run.
func TestAShiftedDayOfACarrierIsTheSameDay(t *testing.T) {
	// An aircraft that finds a defect on day 0, between 07:00 and 10:00.
	first := ""
	for i := 100; i < 400000 && first == ""; i++ {
		if _, minute, ok := dayplan.Drawn(fmt.Sprintf("XX/N%d", i), 0); ok && minute >= 420 && minute <= 600 {
			first = fmt.Sprintf("N%d", i)
		}
	}
	if first == "" {
		t.Fatal("no aircraft finds a defect on day 0")
	}
	base := flyShifted(t, 0, "Etc/UTC", shiftDate, first)
	runs := []struct {
		name  string
		start int
		zone  string
		utc   time.Time
	}{
		// 09:00 UTC is 00:00 at 9 hours west of Greenwich.
		{"9 hours", 540, "Etc/GMT+9", shiftDate},
		// 19:00 UTC on the 25th is 00:00 on the 26th at 5 hours east.
		{"19 hours", 1140, "Etc/GMT-5", shiftDate.AddDate(0, 0, -1)},
	}
	for _, r := range runs {
		got := flyShifted(t, r.start, r.zone, r.utc, first)
		if len(got) != len(base) {
			t.Errorf("moved by %s the carrier has %d figures, and %d at 00:00 UTC", r.name, len(got), len(base))
		}
		shown := 0
		for i := range base {
			if i < len(got) && got[i] != base[i] {
				if shown++; shown <= 8 {
					t.Errorf("moved by %s:\n\tat 00:00 UTC: %s\n\tmoved:        %s", r.name, base[i], got[i])
				}
			}
		}
		if shown > 8 {
			t.Errorf("moved by %s: %d figures differ", r.name, shown)
		}
	}

	// The figures of the day at 00:00 UTC that are worked by hand, so that
	// 3 runs that agree do not agree on nothing.
	has := func(want string) {
		t.Helper()
		for _, line := range base {
			if strings.HasPrefix(line, want) {
				return
			}
		}
		t.Errorf("the carrier has no figure %q", want)
	}
	has("day 0 is a Tuesday")
	has("day 1 is a Wednesday")
	// 0002 leaves 157 minutes late and lands 152 late, at 12:17. The
	// aircraft turns in 30 minutes: 0003, due at 10:45, leaves at 12:47,
	// 122 minutes late. It lands at 14:47, and 0004, due at 13:45, leaves
	// at 15:17, 92 late. Then 0005 at 17:47, 47 late, and 0006 at 19:47, 32
	// late.
	has(`day 0 0002: off false cancelled false code "" out 157 in 152 own 157 aircraft 0 `)
	has(`day 0 0003: off false cancelled false code "" out 122 in 122 own 0 aircraft 122 `)
	has(`day 0 0004: off false cancelled false code "" out 92 in 92 own 0 aircraft 92 `)
	has(`day 0 0005: off false cancelled false code "" out 47 in 47 own 0 aircraft 47 `)
	has(`day 0 0006: off false cancelled false code "" out 32 in 32 own 0 aircraft 32 `)
	// The 2 flights that operations cancel leave N2 and N4 at the hub,
	// where their lines do not begin. The ferry takes N4 to SA4 from 21:30
	// (minute 1,290 of the day) to 22:10 (1,330). N2 stays, and its first
	// flight of day 1 has no aircraft.
	has(`day 0 0014: off false cancelled true code "A"`)
	has(`day 0 0034: off false cancelled true code "A"`)
	has("day 0 before the ferry: N2 is at HUB and its line begins at SA3")
	has("day 0 before the ferry: N4 is at HUB and its line begins at SA4")
	has(`day 0 ferry of N4: out 1290 in 1330 failed ""`)
	has("day 0 stray N2 at HUB begins SA3")
	has("day 0 ferry N4 HUB-SA4 out 1290 in 1330")
	has(`day 1 0011: off false cancelled true code "A"`)
	has(`day 1 0031: off false cancelled false`)
	// N2 came to the hub at 14:30 and its last flight is cancelled: it
	// stands 9 hours 30 minutes to the end of the carrier's day, more
	// than the 6 hours of a check, and the hub is a station.
	has("day 0 check {Tail:N2 Days:0 Left:3 Done:HUB ")
	// The 2 flights of Tuesdays are off on the Wednesday.
	has("day 0 0023: off false cancelled false")
	has("day 1 0023: off true cancelled true")
	has("day 1 0024: off true cancelled true")
	// The first aircraft finds its defect on day 0.
	has("day 0 defect of first: item ")
	if testing.Verbose() {
		t.Log("\n" + strings.Join(base, "\n"))
	}
}
