package rm

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/inventory"
)

// An analyst's own plan.
//
// A strategy leans on what each flight's record sets. A rule sets it. An
// analyst, or a model, that has a forecast or an optimiser of its own
// has numbers of its own: the bookings each class may hold on a flight,
// the bookings a cabin may take, the lowest class to sell in a market 3
// weeks out, the least a seat on a leg may be sold for. A rule holds
// such numbers for a scope and for a part of the booking window. A plan
// is the carrier's strategies and a list of rules, with a name. The
// booking window of each later day is sold under it, and so is the
// day's own selling, as a strategy is.
//
// A rule's scope is a flight, a market in both directions, or every
// flight. Where 2 rules set the same thing for a flight, the rule of
// the narrower scope stands, and of 2 rules of one scope the later in
// the list. A rule with days is in force in each time frame of the
// booking window that begins inside them.

// Rule is one rule of a plan.
type Rule struct {
	// The scope. Flight is a flight number, with or without the carrier
	// and the zeros, and Board its boarding point. From and To are a
	// market, in both directions. With none of them the rule is for
	// every flight.
	Flight string `json:"flight,omitempty"`
	Board  string `json:"board,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	// DaysFrom and DaysTo are the part of the booking window the rule is
	// in force: from DaysFrom days before departure to DaysTo days
	// before, both counted. Without DaysFrom it is from the start of the
	// window, and without DaysTo to the departure.
	DaysFrom *int `json:"days_from,omitempty"`
	DaysTo   *int `json:"days_to,omitempty"`
	// Limits is a class's authorisation by class: the bookings that the
	// class and every class below it may hold on a departure. A class
	// below may then hold no more, and a class above no fewer.
	Limits map[string]int `json:"limits,omitempty"`
	// CabinLimit is the bookings the main cabin may take: over its seats
	// is overbooking, and under them holds seats back. It is never more
	// than a fifth over the seats.
	CabinLimit *int `json:"cabin_limit,omitempty"`
	// Floor is the lowest class sold. An empty floor sells every class.
	Floor *string `json:"floor,omitempty"`
	// BidPrice is the price of a seat on the leg, in cents: a request is
	// sold only when it is worth that much, and a request over 2 legs
	// when it is worth the 2 prices together. It stands in place of the
	// price that the network programme gives the leg.
	BidPrice *int64 `json:"bid_price,omitempty"`
	// Demand changes the forecast. It multiplies the demand that the
	// record gives a class, by class, or every class under the name "*".
	// 1.3 says that 3 more travellers come for each 10.
	Demand map[string]float64 `json:"demand,omitempty"`
}

// Every names all the classes in a rule's Demand.
const Every = "*"

// MaxRules is the most rules a plan holds: a rule for each time frame
// of each flight of a large carrier.
const MaxRules = 50000

// flightNumber is a flight number as a rule gives it, without the
// carrier's designator. A designator is 2 characters and is never 2
// digits.
func flightNumber(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) > 2 && (s[0] < '0' || s[0] > '9' || s[1] < '0' || s[1] > '9') {
		s = s[2:]
	}
	return s
}

// Scope is the rule's scope as a plan's strategies name one: "" for
// every flight, a market's key or a flight's key.
func (r Rule) Scope() string {
	switch {
	case r.Flight != "":
		return FlightKey(flightNumber(r.Flight), r.Board)
	case r.From != "" || r.To != "":
		return MarketKey(r.From, r.To)
	}
	return ""
}

// breadth orders scopes from the widest to the narrowest.
func breadth(scope string) int {
	switch {
	case scope == "":
		return 0
	case strings.Contains(scope, "/"):
		return 2
	}
	return 1
}

// Empty reports whether the rule sets nothing.
func (r Rule) Empty() bool {
	return len(r.Limits) == 0 && r.CabinLimit == nil && r.Floor == nil && r.BidPrice == nil && len(r.Demand) == 0
}

// covers reports whether the rule is in force in a time frame.
func (r Rule) covers(frame int) bool {
	at := FrameFrom(frame)
	if r.DaysFrom != nil && at > *r.DaysFrom {
		return false
	}
	return r.DaysTo == nil || at >= *r.DaysTo
}

// Check reports what is wrong with a rule, or nil. ladder is the
// booking classes.
func (r Rule) Check(ladder []string) error {
	on := func(class string) bool {
		for _, c := range ladder {
			if c == class {
				return true
			}
		}
		return false
	}
	switch {
	case r.Flight != "" && (r.From != "" || r.To != ""):
		return fmt.Errorf("a rule is for a flight or for a market, and not both")
	case r.Flight != "" && r.Board == "":
		return fmt.Errorf("a rule for flight %s needs its boarding point", r.Flight)
	case r.Flight == "" && r.Board != "":
		return fmt.Errorf("a boarding point needs a flight")
	case (r.From == "") != (r.To == ""):
		return fmt.Errorf("a market has 2 ends: from and to")
	case r.Empty():
		return fmt.Errorf("a rule sets limits, cabin_limit, floor, bid_price or demand")
	}
	if r.DaysFrom != nil && (*r.DaysFrom < 0 || *r.DaysFrom > 400) {
		return fmt.Errorf("days_from is from 0 to 400 days before departure")
	}
	if r.DaysTo != nil && (*r.DaysTo < 0 || (r.DaysFrom != nil && *r.DaysTo > *r.DaysFrom)) {
		return fmt.Errorf("days_to is 0 or more and no more than days_from: a rule runs from days_from down to days_to")
	}
	for class, n := range r.Limits {
		if !on(class) {
			return fmt.Errorf("no class %q on the ladder %s", class, strings.Join(ladder, " "))
		}
		if n < 0 || n > 1000 {
			return fmt.Errorf("the limit of %s is from 0 to 1000 bookings", class)
		}
	}
	if r.CabinLimit != nil && (*r.CabinLimit < 1 || *r.CabinLimit > 1000) {
		return fmt.Errorf("cabin_limit is from 1 to 1000 bookings")
	}
	if r.Floor != nil && *r.Floor != "" && !on(*r.Floor) {
		return fmt.Errorf("no class %q on the ladder %s", *r.Floor, strings.Join(ladder, " "))
	}
	if r.BidPrice != nil && (*r.BidPrice < 0 || *r.BidPrice > 10_000_000) {
		return fmt.Errorf("bid_price is in cents, from 0 to 10000000")
	}
	for class, m := range r.Demand {
		if class != Every && !on(class) {
			return fmt.Errorf("no class %q on the ladder %s; * is every class", class, strings.Join(ladder, " "))
		}
		if m < 0 || m > 5 || math.IsNaN(m) {
			return fmt.Errorf("a demand multiplier is from 0 to 5: 1 is what the record forecasts")
		}
	}
	return nil
}

// normal is the rule with its names in capitals.
func (r Rule) normal() Rule {
	up := func(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }
	r.Flight, r.Board, r.From, r.To = up(r.Flight), up(r.Board), up(r.From), up(r.To)
	if r.Floor != nil {
		f := up(*r.Floor)
		r.Floor = &f
	}
	if len(r.Limits) > 0 {
		m := make(map[string]int, len(r.Limits))
		for c, n := range r.Limits {
			m[up(c)] = n
		}
		r.Limits = m
	}
	if len(r.Demand) > 0 {
		m := make(map[string]float64, len(r.Demand))
		for c, v := range r.Demand {
			m[up(c)] = v
		}
		r.Demand = m
	}
	return r
}

// String says a rule in words, for a tape.
func (r Rule) String() string {
	var parts []string
	if len(r.Limits) > 0 {
		classes := make([]string, 0, len(r.Limits))
		for c := range r.Limits {
			classes = append(classes, c)
		}
		sort.Strings(classes)
		for i, c := range classes {
			classes[i] = fmt.Sprintf("%s %d", c, r.Limits[c])
		}
		parts = append(parts, "limits "+strings.Join(classes, ", "))
	}
	if r.CabinLimit != nil {
		parts = append(parts, fmt.Sprintf("the cabin may take %d", *r.CabinLimit))
	}
	if r.Floor != nil {
		if *r.Floor == "" {
			parts = append(parts, "every class on sale")
		} else {
			parts = append(parts, "nothing sold under "+*r.Floor)
		}
	}
	if r.BidPrice != nil {
		parts = append(parts, fmt.Sprintf("a seat is worth $%.2f", float64(*r.BidPrice)/100))
	}
	if len(r.Demand) > 0 {
		classes := make([]string, 0, len(r.Demand))
		for c := range r.Demand {
			classes = append(classes, c)
		}
		sort.Strings(classes)
		for i, c := range classes {
			name := c
			if c == Every {
				name = "all"
			}
			classes[i] = fmt.Sprintf("%s ×%.2f", name, r.Demand[c])
		}
		parts = append(parts, "demand "+strings.Join(classes, ", "))
	}
	out := strings.Join(parts, "; ")
	switch {
	case r.DaysFrom != nil && r.DaysTo != nil:
		out += fmt.Sprintf(", from %d to %d days out", *r.DaysFrom, *r.DaysTo)
	case r.DaysFrom != nil:
		out += fmt.Sprintf(", from %d days out", *r.DaysFrom)
	case r.DaysTo != nil:
		out += fmt.Sprintf(", to %d days out", *r.DaysTo)
	}
	return out
}

// Frame is what a plan's rules set for a flight in one time frame of
// the booking window. A field that is not set leaves the optimiser's
// answer.
type Frame struct {
	// Limits is the bookings that a class and every class below it may
	// hold, by class.
	Limits map[string]int
	// Cabin is the bookings the main cabin may take, when set.
	Cabin *int
	// Floor is the lowest class sold, when set.
	Floor *string
	// Bid is the price of a seat on the leg in cents, when set.
	Bid *int64
	// demand multiplies the forecast, by class or under Every.
	demand map[string]float64
}

// Demand is what the frame's rules multiply a class's forecast by: 1
// where they say nothing.
func (f *Frame) Demand(class string) float64 {
	if f == nil || len(f.demand) == 0 {
		return 1
	}
	if m, ok := f.demand[class]; ok {
		return m
	}
	if m, ok := f.demand[Every]; ok {
		return m
	}
	return 1
}

// Below reports whether a class is under the frame's floor on a ladder
// that runs from the highest class to the lowest.
func (f *Frame) Below(class string, ladder []string) bool {
	if f == nil || f.Floor == nil {
		return false
	}
	return Strategy{Floor: f.Floor}.Below(class, ladder)
}

// CabinLimit is the bookings a cabin of seats may take under the frame,
// given the limit it has without the frame. A rule's limit is not
// believed past a fifth over the seats.
func (f *Frame) CabinLimit(seats, limit int) int {
	if f == nil || f.Cabin == nil {
		return limit
	}
	return min(max(*f.Cabin, 1), seats+int(float64(seats)*Over))
}

// May reports whether a class may take a party under the frame's
// limits, and whether the limits decide it. held is the bookings that
// each class of the ladder holds, the highest class first, and at is the
// class's place.
//
// A limit is of the bookings in its class and in every class below it.
// A class may take no more than each class above it with a limit has
// left: when one of those is full the answer is no. A class with a limit
// of its own may take the party when that limit has room. A class with
// no limit of its own may take the party when a class below it has a
// limit with room for it, because a class above may hold no fewer.
// said is false where none of that decides: the optimiser then does.
func (f *Frame) May(ladder []string, held []int, at, party int) (may, said bool) {
	if f == nil || len(f.Limits) == 0 || at < 0 || at >= len(ladder) || len(held) < len(ladder) {
		return false, false
	}
	// below[k] is the bookings in class k and in every class under it.
	total := 0
	for k := len(ladder) - 1; k > at; k-- {
		total += held[k]
	}
	sum := total
	for k := at; k >= 0; k-- {
		sum += held[k]
		if n, ok := f.Limits[ladder[k]]; ok && sum+party > n {
			return false, true
		}
	}
	if _, ok := f.Limits[ladder[at]]; ok {
		return true, true
	}
	mine := total + held[at]
	for k := at + 1; k < len(ladder); k++ {
		if n, ok := f.Limits[ladder[k]]; ok && mine+party <= n {
			return true, true
		}
	}
	return false, false
}

// Levels lays the frame's rules over a ladder that the optimiser made,
// for the day's own selling: the limits by class, with the ladder kept
// nested about them, the floor, and the price of a seat, under which a
// class is not sold. fare is each class's fare on the leg in cents.
func (f *Frame) Levels(lv []inventory.Level, fare func(class string) int64) []inventory.Level {
	if f == nil || len(lv) == 0 || (len(f.Limits) == 0 && f.Floor == nil && f.Bid == nil) {
		return lv
	}
	out := make([]inventory.Level, len(lv))
	copy(out, lv)
	classes := make([]string, len(lv))
	for i, l := range lv {
		classes[i] = strings.ToUpper(l.Class)
	}
	for i := range out {
		n, ok := f.Limits[classes[i]]
		if !ok {
			continue
		}
		// No class may hold more than the cabin may take, which is what
		// the highest class is authorised.
		n = min(n, lv[0].Authorized)
		out[i].Authorized = n
		// A class above may hold no fewer, and a class below no more.
		for k := 0; k < i; k++ {
			if _, held := f.Limits[classes[k]]; !held && out[k].Authorized < n {
				out[k].Authorized = n
			}
		}
		for k := i + 1; k < len(out); k++ {
			if out[k].Authorized > n {
				out[k].Authorized = n
			}
		}
	}
	for i := range out {
		if f.Below(classes[i], classes) {
			out[i].Authorized = 0
		}
		if f.Bid != nil && fare != nil {
			if v := fare(classes[i]); v > 0 && v < *f.Bid {
				out[i].Authorized = 0
			}
		}
	}
	// A class may hold no more than the class above it.
	for i := 1; i < len(out); i++ {
		if out[i].Authorized > out[i-1].Authorized {
			out[i].Authorized = out[i-1].Authorized
		}
	}
	return out
}

// Selling is a plan's rules for one flight, the widest scope first.
type Selling struct {
	rules  []Rule
	frames [Frames]*Frame
}

// At is what the rules set in a time frame, or nil when no rule is in
// force in it.
func (s *Selling) At(frame int) *Frame {
	if s == nil || frame < 0 || frame >= Frames {
		return nil
	}
	return s.frames[frame]
}

// Influences reports whether a rule changes the forecast in any frame.
func (s *Selling) Influences() bool {
	if s == nil {
		return false
	}
	for _, f := range s.frames {
		if f != nil && len(f.demand) > 0 {
			return true
		}
	}
	return false
}

// Words says the rules, one for each line.
func (s *Selling) Words() []string {
	if s == nil {
		return nil
	}
	out := make([]string, 0, len(s.rules))
	for _, r := range s.rules {
		out = append(out, scopeName(r.Scope())+": "+r.String())
	}
	return out
}

func scopeName(scope string) string {
	switch {
	case scope == "":
		return "every flight"
	case strings.Contains(scope, "/"):
		return "flight " + strings.Replace(scope, "/", " from ", 1)
	}
	return "market " + scope
}

func newSelling(rules []Rule) *Selling {
	if len(rules) == 0 {
		return nil
	}
	s := &Selling{rules: rules}
	for g := 0; g < Frames; g++ {
		var f *Frame
		for _, r := range rules {
			if !r.covers(g) {
				continue
			}
			if f == nil {
				f = &Frame{}
			}
			for c, n := range r.Limits {
				if f.Limits == nil {
					f.Limits = map[string]int{}
				}
				f.Limits[c] = n
			}
			if r.CabinLimit != nil {
				f.Cabin = r.CabinLimit
			}
			if r.Floor != nil {
				f.Floor = r.Floor
			}
			if r.BidPrice != nil {
				f.Bid = r.BidPrice
			}
			for c, m := range r.Demand {
				if f.demand == nil {
					f.demand = map[string]float64{}
				}
				f.demand[c] = m
			}
		}
		s.frames[g] = f
	}
	return s
}

// ruleIndex is a plan's rules by scope.
type ruleIndex struct {
	all     []int
	markets map[string][]int
	flights map[string][]int
}

// Prepare puts the plan's names in capitals and indexes its rules by
// scope. A plan is prepared once, before it is read from more than 1
// goroutine. Selling works without it, more slowly.
func (p *Plan) Prepare() {
	if p == nil {
		return
	}
	for i := range p.Rules {
		p.Rules[i] = p.Rules[i].normal()
	}
	idx := &ruleIndex{markets: map[string][]int{}, flights: map[string][]int{}}
	for i, r := range p.Rules {
		switch scope := r.Scope(); breadth(scope) {
		case 0:
			idx.all = append(idx.all, i)
		case 1:
			idx.markets[scope] = append(idx.markets[scope], i)
		default:
			idx.flights[scope] = append(idx.flights[scope], i)
		}
	}
	p.idx = idx
}

// Selling is the plan's rules for a flight, or nil when it has none for
// it.
func (p *Plan) Selling(number, from, to string) *Selling {
	if p == nil || len(p.Rules) == 0 {
		return nil
	}
	market, flight := MarketKey(from, to), FlightKey(number, from)
	var rules []Rule
	if idx := p.idx; idx != nil {
		for _, i := range idx.all {
			rules = append(rules, p.Rules[i])
		}
		for _, i := range idx.markets[market] {
			rules = append(rules, p.Rules[i])
		}
		for _, i := range idx.flights[flight] {
			rules = append(rules, p.Rules[i])
		}
		return newSelling(rules)
	}
	for b := 0; b <= 2; b++ {
		for _, r := range p.Rules {
			r = r.normal()
			scope := r.Scope()
			if breadth(scope) != b || (b == 1 && scope != market) || (b == 2 && scope != flight) {
				continue
			}
			rules = append(rules, r)
		}
	}
	return newSelling(rules)
}

// CheckRules reports what is wrong with the plan's rules, or nil.
func (p *Plan) CheckRules(ladder []string) error {
	if p == nil {
		return nil
	}
	if len(p.Rules) > MaxRules {
		return fmt.Errorf("a plan holds %d rules at most, and this one has %d", MaxRules, len(p.Rules))
	}
	for i, r := range p.Rules {
		if err := r.normal().Check(ladder); err != nil {
			return fmt.Errorf("rule %d: %w", i+1, err)
		}
	}
	return nil
}

// RuleScopes is the scopes that the plan's rules name, the widest
// first, each once.
func (p *Plan) RuleScopes() []string {
	if p == nil {
		return nil
	}
	seen := map[string]bool{}
	var out []string
	for _, r := range p.Rules {
		if s := r.normal().Scope(); !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if bi, bj := breadth(out[i]), breadth(out[j]); bi != bj {
			return bi < bj
		}
		return out[i] < out[j]
	})
	return out
}

// Networked reports whether the plan lets the network programme price
// the carrier's legs in the booking window. It does unless it says not.
func (p *Plan) Networked() bool { return p == nil || p.Network == nil || *p.Network }
