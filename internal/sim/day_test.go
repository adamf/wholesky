package sim

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// WHOLESKY_TEST_DAY=MM-DD runs the suite's synthetic worlds on that day
// and month. Who comes for a flight, which aircraft goes technical and
// what the weather does are drawn from the date, so a test that passes
// today can fail on another day. The suite is run on several dates before
// a change to those draws is pushed.
func TestMain(m *testing.M) {
	if v := os.Getenv("WHOLESKY_TEST_DAY"); v != "" {
		var days []time.Time
		for _, part := range strings.Split(v, ",") {
			d, err := time.Parse("2006-01-02", "2000-"+strings.TrimSpace(part))
			if err != nil {
				panic("WHOLESKY_TEST_DAY is MM-DD, or MM-DD,MM-DD: " + err.Error())
			}
			days = append(days, d)
		}
		defaultDay = dayOn(time.Now().UTC(), days[0], days[1:]...)
	}
	os.Exit(m.Run())
}

// dayOn is the day that a test flies when it names a day and a month:
// first, when a world can fly it from today on, and on the days when it
// cannot, the first of the other days that a world can fly. With no such
// other day it is the day 6 months after first, and then the months
// after that, with the 28th for a day after the 28th: each month has it.
//
// A world cannot fly a named day on about 16 days of each year: the 14
// days after it, when a message reads the day and month as a date that is
// past, and the 1 or 2 days after those, when no message can name it
// (Options.dayNamed). 29 February is such a day for 3 years in 4: a
// world can fly it only from 349 days before a 29 February to the day of
// it. A test that names 1 fixed day through this function is not red on
// those days: it flies its second day.
func dayOn(today, first time.Time, other ...time.Time) time.Time {
	days := append([]time.Time{first}, other...)
	for months := 6; months <= 11; months++ {
		days = append(days, time.Date(2000, first.Month()+time.Month(months), min(first.Day(), 28), 0, 0, 0, 0, time.UTC))
	}
	for _, d := range days {
		if canFly(d, today) == nil {
			return d
		}
	}
	return first
}

// winterDay is a second day of winter, for a test that needs the weather
// of a winter day and whose first day cannot be flown today.
var winterDay = time.Date(2000, time.January, 20, 0, 0, 0, 0, time.UTC)

// memberDay is the day of the test of the programme at the airport: 8
// June, as oversoldDay, and 8 January on the days when no world can fly 8
// June. The second day of oversoldDay is 8 December, and on that day the
// gates sell more than 1 seat in front for 3 that they give to members.
var memberDay = testDay(time.June, 8, time.Date(2000, time.January, 8, 0, 0, 0, 0, time.UTC))

// testDay is the day and month that a test names for its world, by the
// rule of dayOn and with today's date. Each test of this package names
// its day through it (TestADayOfATestIsNamedInOnePlace).
func testDay(month time.Month, day int, other ...time.Time) time.Time {
	return dayOn(time.Now().UTC(), time.Date(2000, month, day, 0, 0, 0, 0, time.UTC), other...)
}

// A world that names its day flies that day and month, on the next such
// date, and says so in its books.
func TestAWorldFliesTheDayItNames(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	// 8 June, or 8 December on the days of the year when no world can fly
	// 8 June.
	named := testDay(time.June, 8)
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Day: named, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	d := s.BookingDate
	if d.Month() != named.Month() || d.Day() != named.Day() {
		t.Fatalf("the world flies %s, want %s", d.Format("2 January 2006"), named.Format("2 January"))
	}
	now := time.Now().UTC()
	if d.Before(now.Truncate(24*time.Hour)) || d.After(now.AddDate(1, 0, 1)) {
		t.Errorf("%s resolved to %s, which is not the next one from %s", named.Format("2 January"), d.Format("2006-01-02"), now.Format("2006-01-02"))
	}
	// A world that names no day flies 30 days from now.
	s2, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	if !defaultDay.IsZero() {
		// The suite itself was given a day, or 2 (WHOLESKY_TEST_DAY): a
		// world that names no day flies the first that a world can fly
		// today.
		if got := s2.BookingDate; got.Month() != defaultDay.Month() || got.Day() != defaultDay.Day() {
			t.Errorf("the suite was given the day %s, and a world that names no day flies %s", defaultDay.Format("2 January"), got.Format("2 January 2006"))
		}
		t.Logf("the suite flies %s", s2.BookingDate.Format("2 January 2006"))
		return
	}
	want := now.AddDate(0, 0, 30)
	if got := s2.BookingDate; got.YearDay() != want.YearDay() && got.YearDay() != want.AddDate(0, 0, 1).YearDay() {
		t.Errorf("a world that names no day flies %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}

// A world cannot fly a day that is past, or that no message can name.
//
// A message has a day and a month and no year, and the gateway reads it
// as a date from 14 days back to 350 days ahead. At 12:00 UTC on 1
// January 2027, 15 July is 195 days ahead and 17 December is 349 days and
// a half ahead: a world can fly each, and 1 January, which is today. 19
// December is 13 days and a half back: a message reads it as 19 December
// 2026, which is past, and a world that names it is refused. 18 December
// is 14 days and a half back and 350 days and a half ahead: no message
// can name it, and a world that names it is refused. A world that names
// no day, and a recorded day, are not asked.
//
// Today the day and month of yesterday is a day of the first kind and the
// day and month of the date 14 days back is a day of the second kind, and
// Boot refuses each.
//
// Until 1 January 2027 a world that named a day of the last 14 days flew
// a date that was past, and its sales and its settlement failed. A world
// that named a day that no message can name flew the day 30 days out and
// said nothing: a sweep of the dates of the year from 1 day flew 1 date 2
// times and 1 date never.
func TestAWorldRefusesADayThatItCannotFly(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	named := func(month time.Month, day int) Options {
		return Options{Day: time.Date(2000, month, day, 0, 0, 0, 0, time.UTC)}
	}
	m := &world.Manifest{}
	for _, o := range []Options{{}, named(time.July, 15), named(time.December, 17), named(time.January, 1)} {
		if err := o.dayNamed(m, now); err != nil {
			t.Errorf("a world that names %s: %v; want a day that it can fly", o.Day.Format("2 January"), err)
		}
	}
	for _, c := range []struct {
		o    Options
		want string
	}{
		{named(time.December, 19), "the world cannot fly 19 December today: a message reads that day and month as 19 December 2026, which is past"},
		{named(time.December, 31), "the world cannot fly 31 December today: a message reads that day and month as 31 December 2026, which is past"},
		{named(time.December, 18), "the world cannot fly 18 December today: a message names a date from 14 days back to 350 days ahead, and that day and month is neither"},
	} {
		if err := c.o.dayNamed(m, now); err == nil || err.Error() != c.want {
			t.Errorf("a world that names %s: %v; want the refusal %q", c.o.Day.Format("2 January"), err, c.want)
		}
	}
	if err := named(time.December, 18).dayNamed(&world.Manifest{Replay: &world.Replay{}}, now); err != nil {
		t.Errorf("a recorded day is asked for its day: %v", err)
	}
	today := time.Now().UTC()
	if today.Hour() == 0 && today.Minute() == 0 {
		t.Skip("at 00:00 UTC the date 14 days back can be named")
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	for _, back := range []int{1, 14} {
		s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Day: today.AddDate(0, 0, -back), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err == nil {
			s.Stop()
			t.Fatalf("a world that names %s was booted; want a refusal", today.AddDate(0, 0, -back).Format("2 January"))
		}
		if !strings.Contains(err.Error(), "the world cannot fly") {
			t.Errorf("the boot was refused with %v; want the refusal of the day", err)
		}
	}
}

// The day of a test is a day that a world can fly, on each day of the
// year.
//
// The test goes through each day of 2027, 2028 and 2029 as today, at 12:00
// UTC, for 3 named days. 2028 has a 29 February.
//
//   - 15 July, the day of the CI, with 15 January as its second day. A
//     world cannot fly 15 July on the 14 days after it, and on the 1 or 2
//     days after those: 16 to 29 July 2027, and 30 July 2027, because the
//     next 15 July is 366 days after the last. On those days the test has
//     15 January, and on each other day 15 July.
//   - 18 December, with no second day: on the days when it cannot be
//     flown the test has 18 June.
//   - 29 February, with no second day. A world can fly it from 16 March
//     2027, when it is 349 days and a half ahead, to the day of it: 351
//     days of the 1,096. On each other day the test has 28 August, and on the
//     days when 28 August cannot be flown, 28 September.
//
// On each of the 3,288 pairs the day that the test has is a day that the
// boot takes (Options.dayNamed).
func TestTheDayOfATestCanBeFlownOnEachDay(t *testing.T) {
	at := func(month time.Month, day int) time.Time { return time.Date(2000, month, day, 0, 0, 0, 0, time.UTC) }
	m := &world.Manifest{}
	type count struct{ first, second, later int }
	got := map[string]*count{"15 July": {}, "18 December": {}, "29 February": {}}
	var julyOther []string
	for today := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC); today.Year() < 2030; today = today.AddDate(0, 0, 1) {
		for _, c := range []struct {
			first time.Time
			other []time.Time
		}{{at(time.July, 15), []time.Time{at(time.January, 15)}}, {at(time.December, 18), nil}, {at(time.February, 29), nil}} {
			d := dayOn(today, c.first, c.other...)
			if err := (Options{Day: d}).dayNamed(m, today); err != nil {
				t.Fatalf("on %s a test that names %s has %s, and the boot refuses it: %v", today.Format("2 January 2006"), c.first.Format("2 January"), d.Format("2 January"), err)
			}
			n := got[c.first.Format("2 January")]
			switch {
			case d.Equal(c.first):
				n.first++
			case len(c.other) > 0 && d.Equal(c.other[0]), len(c.other) == 0 && d.Month() == (c.first.Month()+5)%12+1:
				n.second++
				if c.first.Month() == time.July && today.Year() == 2027 {
					julyOther = append(julyOther, today.Format("2 Jan"))
				}
			default:
				n.later++
			}
		}
	}
	if j := got["15 July"]; j.second == 0 || j.later != 0 || j.first+j.second != 1096 {
		t.Errorf("15 July: %+v; want 15 July or 15 January on each of the 1,096 days", *j)
	}
	if want := "16 Jul 17 Jul 18 Jul 19 Jul 20 Jul 21 Jul 22 Jul 23 Jul 24 Jul 25 Jul 26 Jul 27 Jul 28 Jul 29 Jul 30 Jul"; strings.Join(julyOther, " ") != want {
		t.Errorf("in 2027 a test that names 15 July has 15 January on %v; want %s", julyOther, want)
	}
	if d := got["18 December"]; d.second == 0 || d.later != 0 || d.first+d.second != 1096 {
		t.Errorf("18 December: %+v; want 18 December or 18 June on each day", *d)
	}
	if f := got["29 February"]; f.first != 351 || f.later == 0 || f.first+f.second+f.later != 1096 {
		t.Errorf("29 February: %+v; want 29 February on 351 days, and 28 August or a later month on each other day", *f)
	}
	t.Logf("15 July %+v; 18 December %+v; 29 February %+v", *got["15 July"], *got["18 December"], *got["29 February"])
}

// TestADayOfATestIsNamedInOnePlace holds the rule of dayOn. A test that
// gives a world a fixed day and month is red on the days of the year when
// no world can fly that day. So each test file of this package names the
// day of a world through testDay, or through a name that is made by it,
// and this file alone makes a day itself.
//
// The other values that a test gives are not fixed days: the date of
// another world of the same test, and the day 30 days from now.
func TestADayOfATestIsNamedInOnePlace(t *testing.T) {
	allowed := regexp.MustCompile(`^(testDay\(.*\)|oversoldDay|memberDay|wire|s\.BookingDate|time\.Now\(\)\.UTC\(\)\.AddDate\(0, 0, 30\))$`)
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) < 50 {
		t.Fatalf("the test files of the package: %d, %v", len(files), err)
	}
	named := 0
	for _, name := range files {
		if name == "day_test.go" {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			// The day of a world is the field Day of the options of a
			// boot: on the line of the options, or at the start of a line
			// of them.
			at := strings.Index(code, "Day: ")
			if at < 0 || !(strings.Contains(code[:at], "Options{") || strings.TrimSpace(code[:at]) == "") {
				continue
			}
			expr, depth := code[at+len("Day: "):], 0
			for k, r := range expr {
				if r == '(' {
					depth++
				}
				if r == ')' {
					depth--
				}
				if (r == ',' || r == '}') && depth <= 0 {
					expr = expr[:k]
					break
				}
			}
			named++
			if !allowed.MatchString(strings.TrimSpace(expr)) {
				t.Errorf("%s:%d names the day of a world itself: %s\n\ttestDay(month, day) gives the day, and a second day on the days of the year when no world can fly the first", name, i+1, strings.TrimSpace(expr))
			}
		}
	}
	if named < 15 {
		t.Errorf("the test read %d days of worlds in the test files; the package has 15 and more", named)
	}
	if src, err := os.ReadFile("overbook_test.go"); err != nil || !strings.Contains(string(src), "var oversoldDay = testDay(") {
		t.Errorf("oversoldDay is not made by testDay (%v)", err)
	}
}
