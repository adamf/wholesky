package world

import (
	"fmt"
	"strings"
	"time"
)

// The days of the week in the schedule.
//
// An airline flies fewer flights on the days on which fewer people
// travel. In the week of 30 January 2023 the airlines of the world
// planned 92,922 flights on the Friday, 83,605 on the Tuesday and 84,024
// on the Saturday: 0.900 and 0.904 of the Friday (Cirium's counts, as
// Simple Flying gives them,
// https://simpleflying.com/friday-busiest-day-of-the-week-to-fly/). The
// Wednesday had 0.930, and the schedule does not have that.
//
// The compiler gives the days to a rotation: a flight out and its flight
// back fly on the same days. An airline takes a frequency off a route
// that has several, and keeps the only flight of a route. Of each
// QuietOneIn rotations that are a route's second or later of the day, 1
// does not fly on the days of QuietDays. Half of the flights of the
// compiled sky are such rotations, so 1 flight in 10 does not fly on a
// Tuesday or a Saturday. Which rotations they are is the world's draw.
//
// A rotation that is flown one way flies each day, and so does one whose
// flight back leaves on the day after its flight out: the 2 flights would
// have other days.
//
// The flight back of a rotation that does not fly each day has the
// aircraft of its flight out, and that aircraft has no other flight
// between the 2 (assignTails). On a day on which the rotation does not
// fly, the aircraft stays where it is, and that is where its next leg
// begins.
const (
	// QuietDays is the days on which a carrier flies fewer flights:
	// Tuesday and Saturday.
	QuietDays = "26"
	// QuietOneIn is the count of a route's second and later rotations of
	// the day of which 1 does not fly on the quiet days.
	QuietOneIn = 5
)

// EachDay is the days of a flight that flies each day.
const EachDay = "1234567"

// Flies says the flight flies on a day of the week.
func (f Flight) Flies(day time.Weekday) bool {
	return f.Days == "" || strings.IndexByte(f.Days, dayDigit(day)) >= 0
}

// dayDigit is a day of the week as the schedule writes it: 1 for Monday
// to 7 for Sunday.
func dayDigit(day time.Weekday) byte {
	if day == time.Sunday {
		return '7'
	}
	return byte('0' + int(day))
}

// Without is the days of a week less some of them, each as its digit.
func Without(days string) string {
	out := ""
	for _, d := range EachDay {
		if !strings.ContainsRune(days, d) {
			out += string(d)
		}
	}
	return out
}

// CleanDays reads the days of a service as somebody wrote them: digits 1
// to 7, in any order, with spaces or dots between them. It returns them
// in order, each once. Each day of the week, or no day, is "": the
// service flies each day.
func CleanDays(days string) (string, error) {
	has := map[rune]bool{}
	for _, r := range days {
		switch {
		case r >= '1' && r <= '7':
			has[r] = true
		case r == ' ' || r == '.' || r == ',':
		default:
			return "", fmt.Errorf("days %q: the days of a service are the digits 1 for Monday to 7 for Sunday, as in 13457", days)
		}
	}
	out := ""
	for _, d := range EachDay {
		if has[d] {
			out += string(d)
		}
	}
	if out == EachDay {
		return "", nil
	}
	return out, nil
}

// DaysAWeek is the number of the days of a week on which the flight
// flies: 7 for a flight that flies each day.
func (f Flight) DaysAWeek() int {
	n := 0
	for day := time.Sunday; day <= time.Saturday; day++ {
		if f.Flies(day) {
			n++
		}
	}
	return n
}

// Weekdays is the count of the flights of a schedule that fly on each day
// of the week, from Monday to Sunday.
func Weekdays(flights []Flight) [7]int {
	var out [7]int
	for _, f := range flights {
		for i := range out {
			if f.Days == "" || strings.IndexByte(f.Days, byte('1'+i)) >= 0 {
				out[i]++
			}
		}
	}
	return out
}

// planDays gives the days to the rotations that the draw took off the
// quiet days, after the night rules have given each flight its time. It
// returns the flights back of those rotations, each with its flight out,
// for assignTails.
func planDays(flights []Flight, rots []rotation) map[int]int {
	held := map[int]int{}
	for _, r := range rots {
		if !r.quiet || r.back < 0 || flights[r.back].DepMin < flights[r.out].ArrMin {
			continue
		}
		days := Without(QuietDays)
		flights[r.out].Days, flights[r.back].Days = days, days
		held[r.back] = r.out
	}
	return held
}
