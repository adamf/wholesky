package dayplan

import "github.com/adamf/wholesky/internal/world"

// The aircraft out of the lines on a day.
//
// A schedule keeps some aircraft of each fleet out of its lines
// (world.Spare). On a day, a count of them is in a heavy check
// (world.Spare.Checks), and the others stand as spares. A heavy check
// takes world.HeavyDays days. The aircraft of a fleet take the checks in
// turn: when a check ends, the next aircraft in the order of the list
// goes in.
//
// The names stay with the lines, as they do after a swap. An aircraft
// that comes out of its check takes the line of the aircraft that goes
// in, and the plan has the aircraft of the lines under the names of the
// lines. The aircraft out of the lines are therefore the same names on
// each day, and the heavy check of the fleet is the check of 1 name after
// another.
//
// The plan does not fly an aircraft out of the lines. The operations desk
// of the world gives a spare to a flight whose aircraft goes technical
// (internal/sim, spares.go).

// Standing is an aircraft out of the lines on a day.
type Standing struct {
	world.Spare
	// Heavy says it is in a heavy check on the day. Left is the days of
	// the check that are left, with the day, and Back the day of the world
	// on which it stands as a spare again. Both are 0 for a spare.
	Heavy bool `json:"heavy_check,omitempty"`
	Left  int  `json:"days_left,omitempty"`
	Back  int  `json:"back_on_day,omitempty"`
}

// Standings is the aircraft out of the lines of a schedule on a day of
// the world, in the order of the schedule's list: which are in a heavy
// check, for how many days, and when each comes back.
func Standings(spares []world.Spare, day int) []Standing {
	out := make([]Standing, len(spares))
	// The fleets, each as the places of its aircraft in the list.
	fleets := map[string][]int{}
	var order []string
	for i, s := range spares {
		out[i].Spare = s
		k := s.Carrier + "/" + s.Equipment
		if fleets[k] == nil {
			order = append(order, k)
		}
		fleets[k] = append(fleets[k], i)
	}
	for _, k := range order {
		at := fleets[k]
		checks := min(spares[at[0]].Checks, len(at))
		// The checks of the fleets do not all end on 1 day.
		t := day + int(hash(k, "heavy")%world.HeavyDays)
		for n, i := range at {
			periods := inCheck(len(at), checks, n, t/world.HeavyDays)
			if periods == 0 {
				continue
			}
			left := periods*world.HeavyDays - t%world.HeavyDays
			out[i].Heavy, out[i].Left, out[i].Back = true, left, day+left
		}
	}
	return out
}

// inCheck says for how many periods of a heavy check, from the period
// given, the aircraft at place n of a fleet is in a check: 0 when it is
// not in one. The fleet has size aircraft out of the lines, and checks of
// them are in a check in each period. In period p the aircraft at the
// places p x checks to p x checks + checks - 1 are in, counted round the
// fleet. A fleet whose aircraft are all in a check has each for 1 period:
// its place is then taken by the next aircraft of the fleet.
func inCheck(size, checks, n, period int) int {
	if size <= 0 {
		return 0
	}
	in := func(p int) bool { return ((n-p*checks)%size+size)%size < checks }
	if !in(period) {
		return 0
	}
	periods := 1
	for checks < size && in(period+periods) {
		periods++
	}
	return periods
}
