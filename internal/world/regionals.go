package world

import (
	"sort"
	"strings"
)

// Regional flights that a mainline carrier controls.
//
// In the United States a regional carrier flies for a mainline carrier
// under a capacity purchase agreement. The mainline carrier schedules the
// flight, sells each seat under its own code and number, and keeps the
// revenue. Its operations centre decides which flights are late and which
// are cancelled. The regional carrier supplies the aircraft and the
// crews, and it flies under its own callsign.
//
// A recorded day has each of those flights under the carrier that flew
// it, with the code and the number that it was sold under (Marketing and
// MarketingNumber). FoldRegionals puts the flights under the carrier that
// sold them, and the flight keeps the carrier that flies it as Operator.

// FlownBy is the designator of the carrier that flies the flight: the
// operator when one flies it for the carrier, and the carrier when not.
func (f Flight) FlownBy() string {
	if f.Operator != "" {
		return f.Operator
	}
	return f.Carrier
}

// FlownNumber is the number that the carrier that flies the flight has
// for it.
func (f Flight) FlownNumber() string {
	if f.Operator != "" && f.OperatorNumber != "" {
		return f.OperatorNumber
	}
	return f.Number
}

// OperatorByCode indexes the manifest's operators.
func (m *Manifest) OperatorByCode() map[string]Carrier {
	out := make(map[string]Carrier, len(m.Operators))
	for _, c := range m.Operators {
		out[c.Designator] = c
	}
	return out
}

// regionalLine is the flights of one aircraft that one carrier flies and
// one other carrier sells.
type regionalLine struct {
	idx          []int
	flies, sells string
}

// flightKey is how the world names a flight: carrier, number and origin.
func flightKey(carrier, number, from string) string {
	return carrier + strings.TrimLeft(number, "0") + "/" + from
}

// regionalLines are the aircraft that can go to the carrier that sells
// their flights, in the order of the manifest. An aircraft goes whole or
// not at all, because one operations centre controls an aircraft's day
// and one carrier's crews fly it. Its flights must have one carrier that
// flies all of them and one other carrier that sells all of them. A
// flight without a tail is a line of its own.
func regionalLines(m *Manifest) []*regionalLine {
	can := func(f Flight) bool {
		return f.Operator == "" && f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != ""
	}
	type aircraft struct {
		flies, sells string
		whole        bool
		line         *regionalLine
	}
	tails := map[string]*aircraft{}
	for _, f := range m.Flights {
		if f.Tail == "" {
			continue
		}
		a, seen := tails[f.Tail]
		if !seen {
			tails[f.Tail] = &aircraft{flies: f.Carrier, sells: f.Marketing, whole: can(f)}
			continue
		}
		if !can(f) || a.flies != f.Carrier || a.sells != f.Marketing {
			a.whole = false
		}
	}
	var lines []*regionalLine
	for i, f := range m.Flights {
		if f.Tail == "" {
			if can(f) {
				lines = append(lines, &regionalLine{idx: []int{i}, flies: f.Carrier, sells: f.Marketing})
			}
			continue
		}
		a := tails[f.Tail]
		if !a.whole {
			continue
		}
		if a.line == nil {
			a.line = &regionalLine{flies: a.flies, sells: a.sells}
			lines = append(lines, a.line)
		}
		a.line.idx = append(a.line.idx, i)
	}
	return lines
}

// FoldRegionals puts each aircraft that one carrier flies for one other
// carrier of the world under the carrier that sells its flights. A flight
// that the record has as flown by OO and sold as UA5432 becomes UA's
// flight 5432 with Operator OO, and it is no more a codeshare. It returns
// how many flights it moved.
//
// limit is how many carriers the world runs, largest first, and 0 is all
// of them. A carrier's size is counted after the fold: the routes that it
// sells. A flight goes only to a carrier that is among the largest limit
// carriers then. A flight that a carrier outside them sells stays with
// the carrier that flies it. The manifest's carriers come back largest
// first, and a carrier that has lost all its flights is not among them:
// it is only in Operators.
//
// Two flights of one carrier cannot have the same number from the same
// airport. An aircraft with a flight that would break this stays with the
// carrier that flies it.
//
// A manifest in which nothing can move comes back as it was.
func FoldRegionals(m *Manifest, limit int) int {
	lines := regionalLines(m)
	if len(lines) == 0 {
		return 0
	}
	known := map[string]Carrier{}
	in := map[string]bool{}
	for _, c := range m.Carriers {
		known[c.Designator] = c
		in[c.Designator] = true
	}
	// decide says which lines move when the carriers of the world are
	// those of in.
	decide := func(in map[string]bool) []bool {
		taken := map[string]int{}
		for _, f := range m.Flights {
			taken[flightKey(f.Carrier, f.Number, f.From)]++
		}
		moves := make([]bool, len(lines))
		for n, l := range lines {
			if !in[l.sells] {
				continue
			}
			clash := false
			for _, i := range l.idx {
				f := m.Flights[i]
				clash = clash || taken[flightKey(f.Marketing, f.MarketingNumber, f.From)] > 0
			}
			if clash {
				continue
			}
			moves[n] = true
			for _, i := range l.idx {
				f := m.Flights[i]
				taken[flightKey(f.Carrier, f.Number, f.From)]--
				taken[flightKey(f.Marketing, f.MarketingNumber, f.From)]++
			}
		}
		return moves
	}
	// sized is the carriers after the lines have moved, largest first. A
	// carrier that the fold gave flights to, or took flights from, has
	// its routes counted again from its flights.
	sized := func(moves []bool) []Carrier {
		seller := map[int]string{}
		touched := map[string]bool{}
		for n, l := range lines {
			if !moves[n] {
				continue
			}
			touched[l.flies], touched[l.sells] = true, true
			for _, i := range l.idx {
				seller[i] = l.sells
			}
		}
		routes := map[string]map[string]bool{}
		for i, f := range m.Flights {
			code := f.Carrier
			if s, ok := seller[i]; ok {
				code = s
			}
			if !touched[code] {
				continue
			}
			if routes[code] == nil {
				routes[code] = map[string]bool{}
			}
			routes[code][f.From+"-"+f.To] = true
		}
		var out []Carrier
		for _, c := range m.Carriers {
			if touched[c.Designator] {
				c.Routes = len(routes[c.Designator])
				if c.Routes == 0 {
					continue
				}
			}
			out = append(out, c)
		}
		sortCarriers(out)
		return out
	}
	var moves []bool
	var carriers []Carrier
	// The carriers of the world decide which flights move, and the
	// flights that move decide which carriers are the largest. The loop
	// ends when the two agree. A carrier that leaves the world gives its
	// regional flights back and does not come in again, so the loop ends
	// in fewer rounds than there are carriers.
	for round := 0; round <= len(m.Carriers); round++ {
		moves = decide(in)
		carriers = sized(moves)
		next := map[string]bool{}
		for i, c := range carriers {
			if limit <= 0 || i < limit {
				next[c.Designator] = true
			}
		}
		same := len(next) == len(in)
		for code := range next {
			same = same && in[code]
		}
		if same {
			break
		}
		in = next
	}
	operators := m.OperatorByCode()
	moved := 0
	for n, l := range lines {
		if !moves[n] {
			continue
		}
		operators[l.flies] = known[l.flies]
		for _, i := range l.idx {
			f := &m.Flights[i]
			f.Operator, f.OperatorNumber = f.Carrier, f.Number
			f.Carrier, f.Number = f.Marketing, f.MarketingNumber
			f.Marketing, f.MarketingNumber = "", ""
			moved++
		}
	}
	if moved == 0 {
		return 0
	}
	m.Carriers = carriers
	m.Operators = make([]Carrier, 0, len(operators))
	for _, c := range operators {
		m.Operators = append(m.Operators, c)
	}
	sort.Slice(m.Operators, func(i, j int) bool { return m.Operators[i].Designator < m.Operators[j].Designator })
	return moved
}
