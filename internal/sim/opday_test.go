package sim

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// TestTheDayIsReadInOnePlace holds the rule of opday.go. A carrier has an
// operating day of its own, and a read of the world's clock, of its day
// number, of its plan or of its date of the wire takes each carrier to be
// in the UTC day. So the code of this package asks opday.go, and only
// opday.go reads the 4 things themselves. The length of a day has 1 name
// there too: a bare 1,440 in other code is a bound of the UTC day.
//
// A question about the UTC day (utcMinute, utcPos, utcDay, utcPlan,
// utcDate, the clock of a seat's world, calendarDay, weekdayOn) is right
// for the loop of the day, for the weather and for a page of the whole
// world, and wrong for a thing that 1 carrier does. The
// test knows how many of each the package has. A new one fails it, and
// the person who adds it says which of the 2 it is.
func TestTheDayIsReadInOnePlace(t *testing.T) {
	raw := []struct {
		what string
		re   *regexp.Regexp
		ask  string
		seam int
	}{
		{"the plan of the day", regexp.MustCompile(`\b(s|Sim)\.fate\b`), "s.dayPlan(code), s.flightPlan(f) or s.fateOf(f); s.utcPlan() for the whole world", 4},
		{"the date of the wire", regexp.MustCompile(`\b(s|Sim)\.BookingDate\b`), "s.dateOf(code); s.utcDate() for the whole world", 4},
		{"the world's clock", regexp.MustCompile(`\bclock\.Pos\(`), "s.minuteOf(code) or s.posOf(code, at); s.utcMinute() or s.utcPos(at) for the whole world", 2},
		{"the world's day number", regexp.MustCompile(`\b(econ|e)\.day\.(Load|Add|Store)\(`), "s.dayOf(code); s.utcDay() for the whole world", 3},
		{"the minute or the day by its old name", regexp.MustCompile(`\b(s|Sim)\.(minute|today)\b`), "s.minuteOf(code) and s.dayOf(code); s.utcMinute() and s.utcDay() for the whole world", 0},
		{"the length of a day", regexp.MustCompile(`\b1440\b|\b24\s*\*\s*60\b`), "dayMinutes for a length; s.dayBegins(code) and s.dayEnds(code) for a bound of a carrier's day", 1},
	}
	// The questions about the UTC day, and how many the package asks.
	// Each is in the list of the stream's report with its reason.
	utc := []struct {
		name string
		re   *regexp.Regexp
		want int
	}{
		{"utcMinute", regexp.MustCompile(`\butcMinute\(\)`), 4},
		{"utcPos", regexp.MustCompile(`\butcPos\(`), 22},
		// The clock of the world of a seat is the UTC position too. An
		// answer to a seat about its carrier is at w.at(code). The 2 calls
		// that stay are of the lobby, which passes the world's own clock.
		{"the world's clock of a seat (Clock)", regexp.MustCompile(`\.Clock\(\)`), 2},
		// The calendar of the world is the date of the UTC day, and its
		// day of the week. A carrier's systems and a carrier's page have
		// the calendar of the carrier's own day: calendarDayOf(code) and
		// weekdayOf(code, date). Until 30 December 2026 each carrier's
		// inventory had the day of the week of the UTC day, and a carrier
		// in the day before had no seat on a flight that the next day of
		// the week does not have.
		{"calendarDay", regexp.MustCompile(`\bcalendarDay\(\)`), 10},
		{"weekdayOn", regexp.MustCompile(`\bweekdayOn\b`), 2},
		{"utcDay", regexp.MustCompile(`\butcDay\(\)`), 41},
		{"utcPlan", regexp.MustCompile(`\butcPlan\(\)`), 33},
		{"utcDate", regexp.MustCompile(`\butcDate\(\)`), 19},
	}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 50 {
		t.Fatalf("the files of the package: %d, %v", len(files), err)
	}
	inSeam := make([]int, len(raw))
	asked := make([]int, len(utc))
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			for k, r := range raw {
				if !r.re.MatchString(code) {
					continue
				}
				if name == "opday.go" {
					inSeam[k]++
					continue
				}
				t.Errorf("%s:%d reads %s itself: %s\n\task %s (opday.go)", name, i+1, r.what, strings.TrimSpace(line), r.ask)
			}
			if name == "opday.go" {
				continue
			}
			for k, u := range utc {
				asked[k] += len(u.re.FindAllString(code, -1))
			}
		}
	}
	// The test reads the files that it thinks it reads: opday.go has the
	// raw reads on the lines that the test knows.
	for k, r := range raw {
		if inSeam[k] != r.seam {
			t.Errorf("opday.go reads %s on %d lines, and the test knows %d", r.what, inSeam[k], r.seam)
		}
	}
	for k, u := range utc {
		if asked[k] != u.want {
			t.Errorf("the package asks %s %d times, and the test knows %d: a question about the UTC day is wrong for a thing that 1 carrier does. Ask about the carrier's day (minuteOf, posOf, dayOf, dayPlan, flightPlan, dateOf), or say why the UTC day is right and change the count", u.name, asked[k], u.want)
		}
	}
}

// seamWorld is a world of 3 carriers with no flight: 1 whose day begins
// at 00:00 UTC, 1 at 04:00 UTC (minute 240) and 1 at 17:14 UTC (minute
// 1,034, All Nippon in the schedule by the local clock). Its clock stands
// at a minute, and its UTC day has a number.
func seamWorld(minute float64, day int64) *Sim {
	s := &Sim{
		carriers: map[string]world.Carrier{
			"AA": {Designator: "AA"},
			"BA": {Designator: "BA", DayStart: 240},
			"NH": {Designator: "NH", DayStart: 1034},
		},
		clock:       newSimClock(1),
		econ:        &economy{},
		BookingDate: time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC),
	}
	// A warp of 0 holds the clock at the minute.
	s.clock.Sync(time.Now(), minute, 0)
	s.econ.day.Store(day)
	// Each carrier is in its day by the clock, as when a world starts.
	s.daysFromClock(nil)
	return s
}

// TestACarrierIsInItsOwnDay has each question of opday.go about a
// carrier's day, for a day that begins at 00:00 UTC and for 2 that do
// not. The figures are worked by hand from the rule: at the UTC day D
// and minute m a carrier is in day D at minute m when m is at or after
// its DayStart, and in day D-1 at minute m + 1,440 before it.
func TestACarrierIsInItsOwnDay(t *testing.T) {
	cases := []struct {
		utc    float64
		code   string
		minute int
		day    int64
	}{
		// 10:00 UTC of day 5. All Nippon's day 5 begins at 17:14: it is
		// in day 4 at minute 600 + 1,440.
		{600.5, "AA", 600, 5}, {600.5, "BA", 600, 5}, {600.5, "NH", 2040, 4},
		// 01:40 UTC: only the carrier of the UTC clock is in day 5.
		{100.25, "AA", 100, 5}, {100.25, "BA", 1540, 4}, {100.25, "NH", 1540, 4},
		// 18:20 UTC: each carrier is in day 5.
		{1100, "AA", 1100, 5}, {1100, "BA", 1100, 5}, {1100, "NH", 1100, 5},
		// The minute before a day begins is the last of the day before:
		// 239 + 1,440 and 1,033 + 1,440. The minute of the DayStart is
		// the first of the day.
		{239.9, "BA", 1679, 4}, {240, "BA", 240, 5},
		{1033.9, "NH", 2473, 4}, {1034, "NH", 1034, 5},
		// 00:00 UTC is the first minute of the day of the UTC clock, and
		// the minute 1,440 of the others.
		{0, "AA", 0, 5}, {0, "BA", 1440, 4}, {0, "NH", 1440, 4},
		// A code in small letters is the same carrier, and a code that
		// the world does not have lives by the UTC clock.
		{600.5, "nh", 2040, 4}, {100.25, "ZZ", 100, 5},
	}
	for _, c := range cases {
		s := seamWorld(c.utc, 5)
		if got := s.utcMinute(); got != int(c.utc) {
			t.Fatalf("the clock stands at %v and utcMinute is %d", c.utc, got)
		}
		if got := s.minuteOf(c.code); got != c.minute {
			t.Errorf("at %v UTC the minute of %s is %d, want %d", c.utc, c.code, got, c.minute)
		}
		if got := s.minuteAt(c.code, int(c.utc)); got != c.minute {
			t.Errorf("minuteAt(%s, %d) is %d, want %d", c.code, int(c.utc), got, c.minute)
		}
		if got := s.dayOf(c.code); got != c.day {
			t.Errorf("at %v UTC of day 5 the day of %s is %d, want %d", c.utc, c.code, got, c.day)
		}
		// The position has the fraction of the clock: it is the minute
		// and the same part of a minute.
		frac := c.utc - float64(int(c.utc))
		if got, want := s.posOf(c.code, time.Now()), float64(c.minute)+frac; got < want-1e-6 || got > want+1e-6 {
			t.Errorf("at %v UTC the position of %s is %v, want %v", c.utc, c.code, got, want)
		}
		if got := s.utcDay(); got != 5 {
			t.Errorf("the UTC day is %d, want 5", got)
		}
		if got := s.today(); got != 5 {
			t.Errorf("today is %d, want 5", got)
		}
		if got := s.minute(); got != int(c.utc) {
			t.Errorf("minute is %d, want %d", got, int(c.utc))
		}
		if got := s.Pos(); got != int(c.utc) {
			t.Errorf("Pos is %d, want %d", got, int(c.utc))
		}
	}

	// The bounds of a day: its first minute, and the first minute that is
	// not of it. 240 + 1,440 = 1,680 and 1,034 + 1,440 = 2,474.
	s := seamWorld(600, 5)
	for _, c := range []struct {
		code        string
		begin, ends int
	}{{"AA", 0, 1440}, {"BA", 240, 1680}, {"NH", 1034, 2474}, {"nh", 1034, 2474}, {"ZZ", 0, 1440}} {
		if b, e := s.dayBegins(c.code), s.dayEnds(c.code); b != c.begin || e != c.ends {
			t.Errorf("the day of %s is from %d to %d, want %d to %d", c.code, b, e, c.begin, c.ends)
		}
	}
	// A minute under 0 is no minute: before the world has a clock each
	// carrier has -1, and a carrier's day number is that of the UTC day.
	for _, code := range []string{"AA", "BA", "NH"} {
		if got := s.minuteAt(code, -1); got != -1 {
			t.Errorf("minuteAt(%s, -1) is %d, want -1", code, got)
		}
	}
	s.setBack(nil, nil)
	s.clock = nil
	for _, code := range []string{"AA", "BA", "NH"} {
		if m, d := s.minuteOf(code), s.dayOf(code); m != -1 || d != 5 {
			t.Errorf("with no clock %s is at minute %d of day %d, want -1 of day 5", code, m, d)
		}
	}
	if got := s.utcMinute(); got != -1 {
		t.Errorf("with no clock utcMinute is %d, want -1", got)
	}

	// The day number: 5, then 6 after a turn, then what another machine
	// has. A world with no money is in day 0, and so is each carrier.
	s = seamWorld(100, 5)
	s.turnUTCDay()
	if got, nh := s.utcDay(), s.dayOf("NH"); got != 6 || nh != 5 {
		t.Errorf("after a turn the UTC day is %d and All Nippon's is %d, want 6 and 5", got, nh)
	}
	s.setUTCDay(9)
	if got, e := s.utcDay(), s.econ.utcDay(); got != 9 || e != 9 {
		t.Errorf("the UTC day is %d and the money's is %d, want 9 and 9", got, e)
	}
	s.econ.setUTCDay(11)
	if got := s.utcDay(); got != 11 {
		t.Errorf("the UTC day is %d, want 11", got)
	}
	s.econ = nil
	if got, aa := s.utcDay(), s.dayOf("AA"); got != 0 || aa != 0 {
		t.Errorf("with no money the UTC day is %d and the day of AA is %d, want 0 and 0", got, aa)
	}
}

// TestEachCarrierReadsThePlanAndTheDateOfTheWorld has the plan and the
// date of opday.go. The world has 1 plan and 1 date of the wire, and a
// carrier whose day does not begin at 00:00 UTC reads the same 2 as a
// carrier whose day does.
func TestEachCarrierReadsThePlanAndTheDateOfTheWorld(t *testing.T) {
	s := seamWorld(600, 5)
	if s.planned() {
		t.Fatal("a world with no plan says that it has one")
	}
	if s.utcPlan() != nil || s.Fate() != nil {
		t.Fatal("a world with no plan gives one")
	}
	// A flight that the plan does not have has the zero fate, and so has
	// a flight of a world with no plan.
	f := world.Flight{Carrier: "NH", Number: "0006", From: "NRT", To: "LAX", DepMin: 1500}
	if got := s.fateOf(f); got.DepDelay != 0 || got.Cancelled {
		t.Errorf("a world with no plan has a fate for a flight: %+v", got)
	}
	p := &dayplan.Plan{Flights: map[string]*dayplan.Flight{dayplan.Key(f): {DepDelay: 7, ArrDelay: 3}}}
	s.setUTCPlan(p)
	if !s.planned() {
		t.Fatal("a world with a plan says that it has none")
	}
	if s.utcPlan() != p || s.Fate() != p {
		t.Error("the plan of the UTC day is not the plan that the world was given")
	}
	for _, code := range []string{"AA", "BA", "NH", "nh", "ZZ"} {
		if s.dayPlan(code) != p {
			t.Errorf("the plan of the day of %s is not the world's plan", code)
		}
		if got := s.dateOf(code); !got.Equal(s.BookingDate) || !got.Equal(s.utcDate()) {
			t.Errorf("the date of %s is %v, want the world's %v", code, got, s.BookingDate)
		}
	}
	if s.flightPlan(f) != p {
		t.Error("the plan of a flight is not the world's plan")
	}
	// The fate of the flight is the plan's: 7 minutes late out, 3 in.
	if got := s.fateOf(f); got.DepDelay != 7 || got.ArrDelay != 3 {
		t.Errorf("the fate of the flight is %d and %d minutes, want 7 and 3", got.DepDelay, got.ArrDelay)
	}
	other := world.Flight{Carrier: "BA", Number: "0117", From: "LHR", To: "JFK"}
	if got := s.fateOf(other); got.DepDelay != 0 {
		t.Errorf("a flight that the plan does not have is %d minutes late", got.DepDelay)
	}
	// The plan of the day before is alive while a carrier is in that day.
	// At 10:00 UTC All Nippon is, and it reads that plan, in which its
	// flight is 11 minutes late. The others read the plan of the UTC day.
	// A thing at a UTC moment goes to the 2 plans: at its minute in the
	// plan of the UTC day, and 1,440 later in the plan of the day before.
	was := &dayplan.Plan{Flights: map[string]*dayplan.Flight{dayplan.Key(f): {DepDelay: 11}}}
	s.daysFromClock(was)
	if s.dayPlan("NH") != was || s.dayPlan("nh") != was || s.flightPlan(f) != was {
		t.Error("All Nippon does not read the plan of the day before at 10:00 UTC")
	}
	if s.dayPlan("AA") != p || s.dayPlan("BA") != p || s.utcPlan() != p {
		t.Error("a carrier whose day has begun reads the plan of the day before")
	}
	if got := s.fateOf(f).DepDelay; got != 11 {
		t.Errorf("the flight of All Nippon is %d minutes late, want the 11 of the plan of its day", got)
	}
	if live := s.livePlans(); len(live) != 2 || live[0].Plan != p || live[0].shift != 0 || live[1].Plan != was || live[1].shift != 1440 {
		t.Errorf("the live plans are %+v, want the plan of the UTC day at 0 and the plan of the day before at 1,440", live)
	}
	// All Nippon's day begins: no carrier is in the day before, and the
	// world has 1 plan.
	s.setBack(nil, nil)
	if s.dayPlan("NH") != p || s.isBack("NH") || len(s.livePlans()) != 1 {
		t.Error("the plan of the day before is alive with no carrier in it")
	}
	if want := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC); !s.utcDate().Equal(want) {
		t.Errorf("the date of the world is %v, want %v", s.utcDate(), want)
	}
}
