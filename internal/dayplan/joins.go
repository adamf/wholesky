package dayplan

// The lines that the swaps join, and the lines of 1 carrier.
//
// A swap gives a leg to the aircraft of another line of its carrier. The
// 2 lines are then worked together (group). The plan once found the lines
// that are joined with a line from a pass over each swapped leg of each
// carrier, and it made that pass each time it worked a line again. On the
// compiled sky of 103,688 flights the desks of the checks swap 13,000 legs
// in the first hour of a day. A desk that tried a swap then made 10 passes
// over 13,000 legs, with the plan's lock held, and the pass of the hour
// for all carriers took 38 seconds. The day's loop reads the plan for each
// flight, so it stood for those 38 seconds: no flight left.
//
// The plan now keeps the joined lines as the swaps change: next has the
// lines beside each line. A reader goes over the lines that a swap joined
// with its line and over no other. Each change of a swapped leg goes
// through giveLeg and ownLeg. A plan whose swaps were set as a whole (a
// saved day, a new day, a test) has its index made again from them.
//
// Reads counts what the readers go over. A test holds the pass of the
// hour to a count that does not grow with the carriers of the world.

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/adamf/wholesky/internal/world"
)

// joins is the index of the lines that the swaps join.
type joins struct {
	mu sync.Mutex
	// n is the swapped legs that the index was made from or has followed.
	// next is the lines beside each line, with the swapped legs that join
	// the 2.
	n    int
	next map[string]map[string]int
}

// Reads is what the readers of the plan went over since the plan was made.
type Reads struct {
	// Lines is the lines that the readers of 1 carrier went over. Swaps is
	// the lines and the swapped legs that the plan went over to find the
	// lines that a swap joins. Whole is the passes over each swapped leg
	// of the plan: the index made again.
	Lines, Swaps, Whole int64
}

type readCount struct{ lines, swaps, whole atomic.Int64 }

// Reads is the counts of the plan's readers.
func (p *Plan) Reads() Reads {
	if p == nil {
		return Reads{}
	}
	return Reads{Lines: p.reads.lines.Load(), Swaps: p.reads.swaps.Load(), Whole: p.reads.whole.Load()}
}

// linesOf is the lines of 1 carrier, in order, from the index of the
// lines by carrier.
func (p *Plan) linesOf(all map[string][]world.Flight, carrier string) []string {
	mine := p.byCarrier.of(all, carrier)
	p.reads.lines.Add(int64(len(mine)))
	return mine
}

// otherLine is the line of the aircraft that flies a swapped leg of line.
func otherLine(line, aircraft string) string {
	return line[:strings.Index(line, "/")+1] + aircraft
}

func (j *joins) link(a, b string, by int) {
	for _, e := range [2][2]string{{a, b}, {b, a}} {
		m := j.next[e[0]]
		if m == nil {
			if by < 0 {
				continue
			}
			m = map[string]int{}
			j.next[e[0]] = m
		}
		if m[e[1]] += by; m[e[1]] <= 0 {
			delete(m, e[1])
		}
		if len(m) == 0 {
			delete(j.next, e[0])
		}
		if a == b {
			break
		}
	}
}

// index is the index of the joined lines, made again when the swaps were
// set as a whole. The caller holds j.mu.
func (p *Plan) index() *joins {
	j := &p.jn
	if j.next != nil && j.n == len(p.ac) {
		return j
	}
	j.n, j.next = len(p.ac), map[string]map[string]int{}
	for key, a := range p.ac {
		l := p.acLine[key]
		j.link(l, otherLine(l, a), 1)
	}
	p.reads.whole.Add(1)
	p.reads.swaps.Add(int64(len(p.ac)))
	return j
}

// giveLeg gives a leg to an aircraft that is not the schedule's. line is
// the line of the leg. The caller holds the plan's lock.
func (p *Plan) giveLeg(key, aircraft, line string) {
	p.jn.mu.Lock()
	defer p.jn.mu.Unlock()
	j := p.index()
	if p.ac == nil {
		p.ac, p.acLine = map[string]string{}, map[string]string{}
	}
	if was, ok := p.ac[key]; ok {
		l := p.acLine[key]
		j.link(l, otherLine(l, was), -1)
		j.n--
	}
	p.ac[key], p.acLine[key] = aircraft, line
	j.link(line, otherLine(line, aircraft), 1)
	j.n++
}

// ownLeg gives a leg back to the aircraft of its line. The caller holds
// the plan's lock.
func (p *Plan) ownLeg(key string) {
	p.jn.mu.Lock()
	defer p.jn.mu.Unlock()
	was, ok := p.ac[key]
	if !ok {
		return
	}
	j := p.index()
	l := p.acLine[key]
	j.link(l, otherLine(l, was), -1)
	j.n--
	delete(p.ac, key)
	delete(p.acLine, key)
}

// setSwaps sets the swapped legs of the plan as a whole. The caller holds
// the plan's lock.
func (p *Plan) setSwaps(ac, acLine map[string]string) {
	p.jn.mu.Lock()
	defer p.jn.mu.Unlock()
	p.ac, p.acLine = ac, acLine
	p.jn.n, p.jn.next = 0, nil
}

// beside is the lines that have a swapped leg with a line: the lines of
// the legs that the aircraft of the line flies now, and the lines of the
// aircraft that fly its legs.
func (p *Plan) beside(line string) []string {
	if len(p.ac) == 0 {
		return nil
	}
	p.jn.mu.Lock()
	defer p.jn.mu.Unlock()
	next := p.index().next[line]
	out := make([]string, 0, len(next))
	for o := range next {
		out = append(out, o)
	}
	p.reads.swaps.Add(int64(len(out)))
	sort.Strings(out)
	return out
}

// group is the lines that must be worked together with one line: the
// lines whose legs and aircraft a swap has joined.
func (p *Plan) group(line string) []string {
	if len(p.acLine) == 0 {
		p.reads.swaps.Add(1)
		return []string{line}
	}
	p.jn.mu.Lock()
	defer p.jn.mu.Unlock()
	next := p.index().next
	seen := map[string]bool{line: true}
	todo := []string{line}
	for len(todo) > 0 {
		l := todo[0]
		todo = todo[1:]
		for o := range next[l] {
			if !seen[o] {
				seen[o] = true
				todo = append(todo, o)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	p.reads.swaps.Add(int64(len(out)))
	sort.Strings(out)
	return out
}
