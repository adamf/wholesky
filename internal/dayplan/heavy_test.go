package dayplan

import (
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// A fleet with 3 aircraft out of its lines has 1 of them in a heavy
// check. In period 0 it is the first, in period 1 the second, in period 2
// the third, and in period 3 the first again. A fleet with 5 and 2 in a
// check has the first 2 in period 0, the next 2 in period 1, and the
// fifth and the first in period 2. A fleet with 3 and 2 in a check has
// the first and the second in period 0, the third and the first in
// period 1, and the second and the third in period 2. The first is
// therefore in for 2 periods from period 0, and the third for 2 from
// period 1.
func TestTheAircraftOfAFleetTakeTheHeavyChecksInTurn(t *testing.T) {
	for _, c := range []struct {
		size, checks, period int
		want                 []int
	}{
		{3, 1, 0, []int{1, 0, 0}}, {3, 1, 1, []int{0, 1, 0}}, {3, 1, 2, []int{0, 0, 1}}, {3, 1, 3, []int{1, 0, 0}},
		{5, 2, 0, []int{1, 1, 0, 0, 0}}, {5, 2, 1, []int{0, 0, 1, 1, 0}}, {5, 2, 2, []int{1, 0, 0, 0, 1}},
		{3, 2, 0, []int{2, 1, 0}}, {3, 2, 1, []int{1, 0, 2}}, {3, 2, 2, []int{0, 2, 1}},
		{2, 2, 7, []int{1, 1}}, {1, 1, 4, []int{1}}, {4, 0, 0, []int{0, 0, 0, 0}},
	} {
		for n, want := range c.want {
			if got := inCheck(c.size, c.checks, n, c.period); got != want {
				t.Errorf("a fleet of %d with %d in a check, period %d: the aircraft at place %d has %d periods, want %d", c.size, c.checks, c.period, n, got, want)
			}
		}
	}
}

// 2 fleets: UA has 3 aircraft of the type 738 out of its lines with 1 in
// a heavy check, and 2 of the type 320 with none. On each day 1 of the 3
// is in its check, and the 2 are spares. A check takes 21 days: over 63
// days each of the 3 is in for 21 days in a row, and the day on which an
// aircraft comes back is the day on which the next goes in.
func TestTheAircraftOutOfTheLinesOnADay(t *testing.T) {
	spares := []world.Spare{
		{Carrier: "UA", Tail: "SUA001", Equipment: "738", At: "ORD", Checks: 1},
		{Carrier: "UA", Tail: "SUA002", Equipment: "320", At: "ORD"},
		{Carrier: "UA", Tail: "SUA003", Equipment: "738", At: "ORD", Checks: 1},
		{Carrier: "UA", Tail: "SUA004", Equipment: "738", At: "ORD", Checks: 1},
		{Carrier: "UA", Tail: "SUA005", Equipment: "320", At: "ORD"},
	}
	days := map[string]int{}
	was, changes := "", 0
	for day := 100; day < 163; day++ {
		st := Standings(spares, day)
		if len(st) != 5 || st[1].Heavy || st[4].Heavy || st[1].Tail != "SUA002" {
			t.Fatalf("day %d: %+v", day, st)
		}
		in := ""
		for _, i := range []int{0, 2, 3} {
			if !st[i].Heavy {
				if st[i].Left != 0 || st[i].Back != 0 {
					t.Errorf("day %d: the spare %s has %d days left and comes back on day %d", day, st[i].Tail, st[i].Left, st[i].Back)
				}
				continue
			}
			if in != "" {
				t.Fatalf("day %d: %s and %s are in a heavy check, and the fleet has 1 at a time", day, in, st[i].Tail)
			}
			in = st[i].Tail
			if st[i].Left < 1 || st[i].Left > 21 || st[i].Back != day+st[i].Left {
				t.Errorf("day %d: %s has %d days left and comes back on day %d", day, in, st[i].Left, st[i].Back)
			}
			// On the day that it comes back it is a spare, and another is in.
			if back := Standings(spares, st[i].Back); back[i].Heavy {
				t.Errorf("%s is in a heavy check on day %d, the day on which it comes back", in, st[i].Back)
			}
			if before := Standings(spares, st[i].Back-1); !before[i].Heavy || before[i].Left != 1 {
				t.Errorf("%s on the last day of its check: %+v", in, before[i])
			}
		}
		if in == "" {
			t.Fatalf("day %d: no aircraft of the fleet is in a heavy check", day)
		}
		days[in]++
		if in != was {
			was, changes = in, changes+1
		}
	}
	if days["SUA001"] != 21 || days["SUA003"] != 21 || days["SUA004"] != 21 {
		t.Errorf("the days in a heavy check of the 63: %v, want 21 for each", days)
	}
	// 3 checks in 63 days, and a fourth name when the first day is in the
	// middle of a check.
	if changes < 3 || changes > 4 {
		t.Errorf("the aircraft in the check changed %d times in 63 days", changes)
	}
	if got := Standings(nil, 5); len(got) != 0 {
		t.Errorf("a schedule with no aircraft out of the lines has %d", len(got))
	}
}

// The checks of the fleets do not all end on 1 day. 8 carriers each have
// 1 aircraft out of the lines, which is in a heavy check on each day. On
// a day the 8 have different counts of days left, and each count is from
// 1 to 21.
func TestTheHeavyChecksOfTheFleetsEndOnDifferentDays(t *testing.T) {
	var spares []world.Spare
	for _, c := range []string{"AA", "BA", "DL", "LH", "QF", "SQ", "UA", "WN"} {
		spares = append(spares, world.Spare{Carrier: c, Tail: "S" + c + "001", Equipment: "738", Checks: 1})
	}
	left := map[int]bool{}
	for _, st := range Standings(spares, 100) {
		if !st.Heavy || st.Left < 1 || st.Left > world.HeavyDays {
			t.Errorf("%s: %+v", st.Tail, st)
		}
		left[st.Left] = true
	}
	if len(left) < 4 {
		t.Errorf("the checks of 8 fleets have %d different counts of days left", len(left))
	}
}
