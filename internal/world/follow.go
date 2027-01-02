package world

import (
	"sort"
	"strconv"
	"time"

	"github.com/adamf/wholesky/internal/equipment"
)

// The night between 2 lines.
//
// A line is the legs of 1 tail on 1 day of the week. An aircraft does
// not fly the same line on each day: it flies a chain of lines, 1 after
// the other, and the chain closes after some weeks. The line that an
// aircraft flies next begins at the airport at which its line ended.
//
// Until 1 January 2027 the manifest had a tail for each flight and no
// more, and the simulator had an aircraft begin its day where the first
// leg of its tail left. 57,631 of the 184,152 lines of the week by the
// local clock ended at another airport than the next line of their tail
// began: each of those aircraft was at another airport in the morning,
// with no flight between.
//
// The flights that were flown agree with a chain. In the file of the
// summer of 2026, 323,588 of the 330,257 pairs of flights that an
// aircraft of Ryanair flew 1 after the other join at 1 airport, and
// 153,372 of the 157,273 of easyJet (data/adsb-carriers.csv). So 2 to 3
// pairs in 100 do not join: the aircraft went from 1 airport to another
// with no flight of the file.
//
// The rules, for the lines of 1 carrier, 1 type and 1 operator:
//
//  1. A line whose tail's next line begins where it ends keeps its
//     aircraft: the tail's own line is first.
//  2. The other lines that end at an airport, and the other lines that
//     begin there, are joined first in, first out: the aircraft that
//     came in first goes out first, after the turn of the schedule. The
//     airport has the fewest aircraft on the ground at the start of the
//     week with which each line has an aircraft that is through its
//     turn. No flight has another minute for it.
//  3. An airport at which more lines end than begin in the week has
//     aircraft with no line. An airport at which fewer end has lines
//     with no aircraft. Such a line has the aircraft that waits the
//     least for it, which flies an empty leg to it (Position). It is
//     the pair of the file that does not join, and the schedule has no
//     seat on it.
//
// The week closes: the line of Sunday leads to a line of Monday, and
// each line has 1 line before it and 1 after it.

// Position is an empty leg in a night: an aircraft goes from the airport
// at which a line ends to the airport at which its next line begins.
type Position struct {
	// Line is the tail of the line before the leg, and Day the day of
	// the week of that line, from 1 for Monday.
	Line string `json:"line"`
	Day  int    `json:"day"`
	From string `json:"from"`
	To   string `json:"to"`
	// KM and BlockMin are the distance and the minutes of the leg.
	KM       int `json:"km"`
	BlockMin int `json:"block_min"`
}

// weekMin is the minutes of a week.
const weekMin = 7 * 24 * 60

// dayLine is the legs of 1 tail on 1 day of the week.
type dayLine struct {
	tail    string
	day     int // 0 for Monday
	legs    []int
	from    string
	to      string
	dep     int // the minute of the week at which the first leg leaves
	arr     int // the minute of the week at which the last leg is in
	next    int // the place of the line that the aircraft flies next
	gap     int // the minutes from dep to the dep of that line
	ferry   *Position
	own     bool // the next line is the tail's own
	carrier string
}

// LineKey names a line of a day: the tail and the day of the week, as
// WLH173/2 for a Tuesday.
func LineKey(tail string, day int) string { return tail + "/" + string(rune('1'+day)) }

// weekLines is the lines of a schedule: for each tail, the legs of each
// day of the week on which it has one, in the order of the tails and the
// days. at is the place of each line by its key.
func weekLines(flights []Flight) (lines []dayLine, at map[string]int) {
	byTail := map[string][]int{}
	var tails []string
	for i, f := range flights {
		if f.Tail == "" {
			continue
		}
		if _, ok := byTail[f.Tail]; !ok {
			tails = append(tails, f.Tail)
		}
		byTail[f.Tail] = append(byTail[f.Tail], i)
	}
	sort.Strings(tails)
	// The minutes of a week are counted from the first minute at which a
	// flight of the carrier leaves on a day: each departure of the week
	// is then from 0 to weekMin, and a line of Sunday can be in after it.
	base := map[string]int{}
	for _, f := range flights {
		if b, ok := base[f.Carrier]; f.Tail != "" && (!ok || f.DepMin < b) {
			base[f.Carrier] = f.DepMin
		}
	}
	at = map[string]int{}
	for _, tail := range tails {
		idx := byTail[tail]
		sort.SliceStable(idx, func(a, b int) bool {
			fa, fb := flights[idx[a]], flights[idx[b]]
			if fa.DepMin != fb.DepMin {
				return fa.DepMin < fb.DepMin
			}
			return legID(fa) < legID(fb)
		})
		for d := 0; d < 7; d++ {
			var legs []int
			for _, i := range idx {
				if weekBits(flights[i].Days)&(1<<d) != 0 {
					legs = append(legs, i)
				}
			}
			if len(legs) == 0 {
				continue
			}
			first, last := flights[legs[0]], flights[legs[len(legs)-1]]
			at[LineKey(tail, d)] = len(lines)
			lines = append(lines, dayLine{
				tail: tail, day: d, legs: legs, carrier: first.Carrier,
				from: first.From, to: last.To,
				dep: d*24*60 + first.DepMin - base[first.Carrier], arr: d*24*60 + last.ArrMin - base[first.Carrier], next: -1,
			})
		}
	}
	return lines, at
}

// followLines gives each line of a schedule the line that its aircraft
// flies next, by the 3 rules of this file. follows has the lines whose
// next line is not the next line of their own tail, by LineKey.
// positions has the empty legs. airports is for the distance of an
// empty leg.
func followLines(flights []Flight, airports []Airport) (follows map[string]string, positions []Position) {
	lines, _ := weekLines(flights)
	joinLines(flights, lines, airports)
	follows = map[string]string{}
	for i := range lines {
		l := &lines[i]
		if !l.own && l.next >= 0 {
			follows[LineKey(l.tail, l.day)] = LineKey(lines[l.next].tail, lines[l.next].day)
		}
		if l.ferry != nil {
			positions = append(positions, *l.ferry)
		}
	}
	return follows, positions
}

// emptyGround is the minutes on the ground and in the air of an empty
// leg of km kilometres between the last leg of a line and the first leg
// of the next: the turn of the schedule before the empty leg, its block
// time, and the turn after it.
func emptyGround(last, first Flight, km int) int {
	model := equipment.ModelOf(first.Carrier)
	return ScheduledTurn(last.Equipment, last.Seats, model, max(last.KM, km)) + emptyBlock(last, km) +
		ScheduledTurn(first.Equipment, first.Seats, model, max(km, first.KM))
}

// emptyBlock is the block time of an empty leg of km kilometres that the
// aircraft of the leg last flies. An empty leg has no passengers and no
// published time: its block is the flown figure of its type, with no
// allowance of a schedule, and never under the least block, as the empty
// leg of a recorded day has (ferryBetween).
func emptyBlock(last Flight, km int) int {
	return equipment.ScheduledBlockBy(last.Equipment, last.Seats, km, TableBlock)
}

// after is the least minutes from the first departure of a line to the
// first departure of a line that follows it: the second leaves at its
// minute of the week, in the first week in which the aircraft is in and
// has had ground minutes.
func after(a, b *dayLine, ground int) int {
	gap := ((b.dep-a.dep)%weekMin + weekMin) % weekMin
	for a.dep+gap < a.arr+ground {
		gap += weekMin
	}
	return gap
}

// joinLines gives each line its next line, with the gap to it.
func joinLines(flights []Flight, lines []dayLine, airports []Airport) {
	turn := func(a, b *dayLine) int {
		last, first := flights[a.legs[len(a.legs)-1]], flights[b.legs[0]]
		return ScheduledTurn(first.Equipment, first.Seats, equipment.ModelOf(first.Carrier), max(last.KM, first.KM))
	}
	// Rule 1: the tail's own next line, when it begins where this one
	// ends. The lines of a tail are 1 after the other in the list.
	type group struct{ in, out map[string][]int }
	groups := map[string]*group{}
	var keys []string
	for i := range lines {
		l := &lines[i]
		own := i + 1
		if own == len(lines) || lines[own].tail != l.tail {
			for own = i; own > 0 && lines[own-1].tail == l.tail; own-- {
			}
		}
		if lines[own].from == l.to {
			l.next, l.own, l.gap = own, true, after(l, &lines[own], turn(l, &lines[own]))
		}
	}
	// A line that keeps its aircraft by rule 1 takes the place of its
	// tail's next line: that line has its aircraft too.
	taken := make([]bool, len(lines))
	for i := range lines {
		if lines[i].own {
			taken[lines[i].next] = true
		}
	}
	for i := range lines {
		l := &lines[i]
		first := flights[l.legs[0]]
		key := first.Carrier + "/" + first.Equipment + "/" + first.Operator
		g := groups[key]
		if g == nil {
			g = &group{in: map[string][]int{}, out: map[string][]int{}}
			groups[key] = g
			keys = append(keys, key)
		}
		if !l.own {
			g.in[l.to] = append(g.in[l.to], i)
		}
		if !taken[i] {
			g.out[l.from] = append(g.out[l.from], i)
		}
	}
	sort.Strings(keys)
	byIATA := make(map[string]*Airport, len(airports))
	for i := range airports {
		byIATA[airports[i].IATA] = &airports[i]
	}
	for _, key := range keys {
		g := groups[key]
		var spare, bare []int // aircraft with no line, and lines with no aircraft
		var apts []string
		seen := map[string]bool{}
		for _, m := range []map[string][]int{g.in, g.out} {
			for apt := range m {
				if !seen[apt] {
					seen[apt] = true
					apts = append(apts, apt)
				}
			}
		}
		sort.Strings(apts)
		for _, apt := range apts {
			in, out := g.in[apt], g.out[apt]
			// An aircraft that is in after the week ends is in at that
			// minute of the week.
			inAt := func(i int) int { return lines[i].arr % weekMin }
			sort.SliceStable(in, func(a, b int) bool { return inAt(in[a]) < inAt(in[b]) })
			sort.SliceStable(out, func(a, b int) bool { return lines[out[a]].dep < lines[out[b]].dep })
			// Rule 3: the last aircraft in of the week have no line, and
			// the first lines out have no aircraft.
			if extra := len(in) - len(out); extra > 0 {
				spare = append(spare, in[len(in)-extra:]...)
				in = in[:len(in)-extra]
			} else if extra < 0 {
				bare = append(bare, out[:-extra]...)
				out = out[-extra:]
			}
			// Rule 2: first in, first out. ground is the aircraft on the
			// ground when the week begins: line j has the aircraft of
			// the line that came in ground places before it.
			n := len(in)
			for ground := 0; ground <= n; ground++ {
				ok := true
				for j := 0; j < n && ok; j++ {
					i := in[((j-ground)%n+n)%n]
					a, b := &lines[i], &lines[out[j]]
					at := inAt(i) + turn(a, b)
					if j < ground {
						at -= weekMin
					}
					ok = at <= b.dep
				}
				if !ok {
					continue
				}
				for j := 0; j < n; j++ {
					a, b := &lines[in[((j-ground)%n+n)%n]], &lines[out[j]]
					a.next, a.gap = out[j], after(a, b, turn(a, b))
				}
				break
			}
		}
		// Rule 3: each line with no aircraft, in the order of the week,
		// has the aircraft with no line that waits the least for it:
		// the minutes from the end of its line to the first leg of this
		// one, with the empty leg and a turn at each end of it. Of 2
		// that wait as long, it is the nearer one.
		sort.SliceStable(bare, func(a, b int) bool {
			if lines[bare[a]].dep != lines[bare[b]].dep {
				return lines[bare[a]].dep < lines[bare[b]].dep
			}
			return bare[a] < bare[b]
		})
		for _, j := range bare {
			b := &lines[j]
			best, wait, far, gap := -1, 0, 0, 0
			for k, i := range spare {
				if i < 0 {
					continue
				}
				a := &lines[i]
				km := 0
				if from, to := byIATA[a.to], byIATA[b.from]; from != nil && to != nil {
					km = int(haversineKM(from.Lat, from.Lon, to.Lat, to.Lon))
				}
				g := after(a, b, emptyGround(flights[a.legs[len(a.legs)-1]], flights[b.legs[0]], km))
				if w := g - (a.arr - a.dep); best == -1 || w < wait || (w == wait && km < far) {
					best, wait, far, gap = k, w, km, g
				}
			}
			if best == -1 {
				continue
			}
			a := &lines[spare[best]]
			spare[best] = -1
			a.ferry = &Position{Line: a.tail, Day: a.day + 1, From: a.to, To: b.from, KM: far, BlockMin: emptyBlock(flights[a.legs[len(a.legs)-1]], far)}
			a.next, a.gap = j, gap
		}
	}
}

// Airframe is 1 aircraft of a schedule whose lines follow each other:
// the lines that it flies, in order, until it is on its first line
// again. Weeks is the weeks that the chain takes. That many aircraft fly
// the chain, 1 week apart.
type Airframe struct {
	// Lines is the keys of the lines (LineKey).
	Lines []string
	Weeks int
}

// Airframes is the chains of the lines of a manifest, by its Follows. A
// line that Follows does not have is followed by the next line of its
// tail. The chains are in the order of their first lines. A manifest
// whose lines do not close has the lines that no chain reaches in
// broken.
func (m *Manifest) Airframes() (chains []Airframe, broken []string) {
	lines, at := weekLines(m.Flights)
	m.linkLines(lines, at)
	before := make([]int, len(lines))
	for i := range lines {
		if n := lines[i].next; n >= 0 {
			before[n]++
		}
	}
	seen := make([]bool, len(lines))
	for i := range lines {
		if seen[i] {
			continue
		}
		if lines[i].next < 0 || before[i] != 1 {
			broken = append(broken, LineKey(lines[i].tail, lines[i].day))
			continue
		}
		var c Airframe
		total, closed := 0, false
		for j := i; ; j = lines[j].next {
			if j < 0 || before[j] != 1 || (seen[j] && j != i) {
				break
			}
			if seen[j] {
				closed = true
				break
			}
			seen[j] = true
			c.Lines = append(c.Lines, LineKey(lines[j].tail, lines[j].day))
			total += lines[j].gap
		}
		if !closed || total%weekMin != 0 {
			broken = append(broken, c.Lines...)
			continue
		}
		c.Weeks = total / weekMin
		chains = append(chains, c)
	}
	return chains, broken
}

// linkLines gives each line its next line from the manifest: the line
// of Follows, or the next line of its tail. The gap is the least that
// the turn of the schedule, and an empty leg, leave.
func (m *Manifest) linkLines(lines []dayLine, at map[string]int) {
	ferry := map[string]*Position{}
	for i := range m.Positions {
		p := &m.Positions[i]
		ferry[LineKey(p.Line, p.Day-1)] = p
	}
	for i := range lines {
		l := &lines[i]
		key := LineKey(l.tail, l.day)
		if to, ok := m.Follows[key]; ok {
			n, known := at[to]
			if !known {
				continue
			}
			l.next = n
		} else {
			l.next = i + 1
			if l.next == len(lines) || lines[l.next].tail != l.tail {
				for l.next = i; l.next > 0 && lines[l.next-1].tail == l.tail; l.next-- {
				}
			}
			l.own = true
		}
		b := &lines[l.next]
		last, first := m.Flights[l.legs[len(l.legs)-1]], m.Flights[b.legs[0]]
		ground := ScheduledTurn(first.Equipment, first.Seats, equipment.ModelOf(first.Carrier), max(last.KM, first.KM))
		if p := ferry[key]; p != nil {
			l.ferry = p
			ground = emptyGround(last, first, p.KM)
		}
		l.gap = after(l, b, ground)
	}
}

// Aircraft is the count of the aircraft that fly the lines of each
// carrier of a manifest: the weeks of each chain of its lines.
func (m *Manifest) Aircraft() map[string]int {
	chains, _ := m.Airframes()
	byKey := map[string]string{}
	for _, f := range m.Flights {
		if f.Tail != "" {
			byKey[f.Tail] = f.Carrier
		}
	}
	count := map[string]int{}
	for _, c := range chains {
		tail := c.Lines[0][:len(c.Lines[0])-2]
		count[byKey[tail]] += c.Weeks
	}
	return count
}

// RotationEpoch is the Monday from which the weeks of a chain are
// counted: 4 January 2027. It is the world's own, and any Monday gives
// each aircraft a chain that it keeps.
var RotationEpoch = time.Date(2027, time.January, 4, 0, 0, 0, 0, time.UTC)

// Rotations says which line an aircraft flies on a day, and which
// aircraft flies a line. It is made from a manifest 1 time
// (Manifest.Rotations).
//
// A chain of lines that takes k weeks has k aircraft, 1 week apart. In
// the week of the epoch, aircraft j of the chain flies the lines of week
// j of the chain, and 1 week later those of the week after. An aircraft
// has 1 name over its chain: the tail of the first line that it flies in
// the week of the epoch. A second aircraft with that name has -2 after
// it, as the second aircraft of a tail of a recorded day has.
type Rotations struct {
	// at is the chain and the week of the chain of each line.
	at map[string]lineAt
	// names is the names of the aircraft of each chain, and lines the
	// tails of each day of each week of each chain, in the order in
	// which the aircraft flies them: an aircraft can fly the lines of 2
	// tails on 1 day.
	names [][]string
	lines [][][7][]string
	of    map[string]lineAt // the chain and the place of each aircraft
}

type lineAt struct{ chain, week int }

// Rotations is the rotations of the aircraft of a manifest.
func (m *Manifest) Rotations() *Rotations {
	lines, at := weekLines(m.Flights)
	m.linkLines(lines, at)
	chains, _ := m.Airframes()
	r := &Rotations{at: map[string]lineAt{}, of: map[string]lineAt{}}
	used := map[string]int{}
	for c, chain := range chains {
		weeks := make([][7][]string, chain.Weeks)
		first := make([]string, chain.Weeks)
		t := lines[at[chain.Lines[0]]].dep
		for _, key := range chain.Lines {
			l := lines[at[key]]
			// A line that is after the last week of the chain is in its
			// first week: the chain closes.
			w := (t / weekMin) % chain.Weeks
			r.at[key] = lineAt{c, w}
			weeks[w][l.day] = append(weeks[w][l.day], l.tail)
			if first[w] == "" {
				first[w] = l.tail
			}
			t += l.gap
		}
		// The lines of a day are in the order of their first legs.
		deps := map[string]int{}
		for _, key := range chain.Lines {
			deps[lines[at[key]].tail+"/"+strconv.Itoa(lines[at[key]].day)] = lines[at[key]].dep
		}
		for w := range weeks {
			for d := range weeks[w] {
				day := weeks[w][d]
				sort.SliceStable(day, func(a, b int) bool {
					return deps[day[a]+"/"+strconv.Itoa(d)] < deps[day[b]+"/"+strconv.Itoa(d)]
				})
			}
		}
		names := make([]string, chain.Weeks)
		for j := range names {
			// An aircraft with no line in its week of the epoch has the
			// name of the first line of the chain.
			base := first[j]
			if base == "" {
				base = lines[at[chain.Lines[0]]].tail
			}
			used[base]++
			names[j] = base
			if n := used[base]; n > 1 {
				names[j] = base + "-" + strconv.Itoa(n)
			}
			r.of[names[j]] = lineAt{c, j}
		}
		r.names = append(r.names, names)
		r.lines = append(r.lines, weeks)
	}
	return r
}

// weekOf is the weeks from the epoch to a date, and the day of the week
// of the date from 0 for Monday.
func weekOf(date time.Time) (week, day int) {
	days := int(date.Truncate(24*time.Hour).Sub(RotationEpoch).Hours()) / 24
	if days < 0 {
		days -= 6
	}
	return days / 7, (int(date.Weekday()) + 6) % 7
}

// Aircraft is the name of the aircraft that flies the line of a tail on
// a date. It is the tail itself, and false, for a tail with no line on
// that day of the week.
func (r *Rotations) Aircraft(tail string, date time.Time) (string, bool) {
	week, day := weekOf(date)
	a, ok := r.at[LineKey(tail, day)]
	if !ok {
		return tail, false
	}
	k := len(r.names[a.chain])
	return r.names[a.chain][((a.week-week)%k+k)%k], true
}

// Lines is the tails whose lines an aircraft flies on a date, in the
// order in which it flies them: none when it has no line on that date.
func (r *Rotations) Lines(aircraft string, date time.Time) []string {
	a, ok := r.of[aircraft]
	if !ok {
		return nil
	}
	week, day := weekOf(date)
	k := len(r.names[a.chain])
	return r.lines[a.chain][((a.week+week)%k+k)%k][day]
}

// Names is the names of the aircraft, in the order of the chains.
func (r *Rotations) Names() []string {
	var out []string
	for _, names := range r.names {
		out = append(out, names...)
	}
	return out
}
