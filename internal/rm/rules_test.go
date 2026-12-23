package rm

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/inventory"
)

func at[T any](v T) *T { return &v }

var yLadder = []string{"Y", "B", "M", "H", "Q", "K", "L", "V", "S", "N"}

// A rule's days are the part of the booking window it is in force: each
// time frame that begins inside them. The frames begin 63, 56, 49, 42,
// 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1 and 0 days before departure.
func TestARuleIsInForceInTheFramesThatBeginInItsDays(t *testing.T) {
	for _, c := range []struct {
		from, to *int
		want     []int // the frames, by the day each begins
	}{
		{nil, nil, []int{63, 56, 49, 42, 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1, 0}},
		{at(21), at(8), []int{21, 17, 14, 10}},
		{at(20), at(8), []int{17, 14, 10}},
		{nil, at(30), []int{63, 56, 49, 42, 35, 30}},
		{at(6), nil, []int{5, 3, 1, 0}},
		{at(0), at(0), []int{0}},
		{at(400), at(64), nil},
	} {
		r := Rule{DaysFrom: c.from, DaysTo: c.to, Floor: at("Q")}
		var got []int
		for g := 0; g < Frames; g++ {
			if r.covers(g) {
				got = append(got, FrameFrom(g))
			}
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("a rule from %v to %v days is in force in the frames from %v, want %v", deref(c.from), deref(c.to), got, c.want)
		}
	}
}

func deref(p *int) any {
	if p == nil {
		return "none"
	}
	return *p
}

// Of 2 rules that set the same thing for a flight, the rule of the
// narrower scope stands, and of 2 of one scope the later in the list.
// What a narrower rule does not set, the wider rule still does.
func TestTheNarrowerRuleStandsAndThenTheLater(t *testing.T) {
	p := &Plan{Rules: []Rule{
		// A flight's rule comes first in the list and still stands over
		// the market's and the carrier's.
		{Flight: "UA0117", Board: "ord", Limits: map[string]int{"q": 40}},
		{From: "den", To: "ord", Floor: at("k"), Limits: map[string]int{"Q": 25, "V": 9}},
		{BidPrice: at(int64(5000)), Floor: at("N"), Demand: map[string]float64{"*": 1.2}},
		// A later rule of the same scope stands over an earlier one.
		{From: "ORD", To: "DEN", Limits: map[string]int{"V": 12}, DaysFrom: at(21)},
		{Flight: "0117", Board: "ORD", Demand: map[string]float64{"Y": 2}, DaysTo: at(1)},
	}}
	if err := p.CheckRules(yLadder); err != nil {
		t.Fatal(err)
	}
	for _, prepared := range []bool{false, true} {
		if prepared {
			p.Prepare()
		}
		// Frame 0 begins 63 days out. The market's later rule is from 21
		// days, and is not in force yet.
		early := p.Selling("0117", "ORD", "DEN").At(0)
		if early == nil || early.Limits["Q"] != 40 || early.Limits["V"] != 9 || *early.Floor != "K" || *early.Bid != 5000 || early.Demand("Y") != 2 || early.Demand("Q") != 1.2 {
			t.Errorf("prepared %v, the flight 63 days out: %+v, demand of Y %v and of Q %v", prepared, early, early.Demand("Y"), early.Demand("Q"))
		}
		// 21 days out the later rule of the market is in force.
		if late := p.Selling("117", "ORD", "DEN").At(FrameOf(21)); late.Limits["Q"] != 40 || late.Limits["V"] != 12 {
			t.Errorf("prepared %v, the flight 21 days out: limits %v, want Q 40 and V 12", prepared, late.Limits)
		}
		// On the day the flight's change to Y's forecast is over: it ran to
		// 1 day out. The carrier's is still in force.
		if day := p.Selling("117", "ORD", "DEN").At(Frames - 1); day.Demand("Y") != 1.2 {
			t.Errorf("prepared %v, the flight on the day: Y is forecast times %v, want 1.2", prepared, day.Demand("Y"))
		}
		// Another flight of the market has the market's rules and the
		// carrier's, and the market in the other direction is the same
		// market.
		other := p.Selling("0455", "DEN", "ORD").At(0)
		if other.Limits["Q"] != 25 || other.Limits["V"] != 9 || *other.Floor != "K" || *other.Bid != 5000 {
			t.Errorf("prepared %v, another flight of the market: %+v", prepared, other)
		}
		// A flight of another market has the carrier's rule alone.
		far := p.Selling("0900", "SFO", "LAX").At(0)
		if len(far.Limits) != 0 || *far.Floor != "N" || far.Demand("M") != 1.2 {
			t.Errorf("prepared %v, a flight of another market: %+v", prepared, far)
		}
	}
	// A plan with no rule for a flight has nothing to say of it.
	one := &Plan{Rules: []Rule{{Flight: "UA0117", Board: "ORD", Floor: at("Q")}}}
	if s := one.Selling("0455", "DEN", "ORD"); s != nil || s.At(3) != nil || s.At(3).Demand("Y") != 1 || s.Influences() {
		t.Errorf("a flight with no rule has %+v", s)
	}
	if got := p.RuleScopes(); !reflect.DeepEqual(got, []string{"", "DEN-ORD", "117/ORD"}) {
		t.Errorf("the scopes that the rules name are %q", got)
	}
}

// A flight number is read with or without the carrier and the zeros. A
// carrier whose designator has a digit is read too.
func TestAFlightIsNamedWithOrWithoutItsCarrier(t *testing.T) {
	for in, want := range map[string]string{"UA0117": "117/ORD", "ua117": "117/ORD", "0117": "117/ORD", "117": "117/ORD", "B60117": "117/ORD", "9W117": "117/ORD", "7": "7/ORD"} {
		if got := (Rule{Flight: in, Board: "ord"}).normal().Scope(); got != want {
			t.Errorf("flight %q is scope %q, want %q", in, got, want)
		}
	}
}

// What is wrong with a rule is said.
func TestARuleThatIsWrongIsRefused(t *testing.T) {
	for _, c := range []struct {
		r    Rule
		want string
	}{
		{Rule{Floor: at("Q")}, ""},
		{Rule{Flight: "UA1", Board: "ORD", Limits: map[string]int{"Q": 0}}, ""},
		{Rule{}, "sets limits"},
		{Rule{Flight: "UA1", Floor: at("Q")}, "boarding point"},
		{Rule{Board: "ORD", Floor: at("Q")}, "needs a flight"},
		{Rule{Flight: "UA1", Board: "ORD", From: "ORD", To: "DEN", Floor: at("Q")}, "not both"},
		{Rule{From: "ORD", Floor: at("Q")}, "2 ends"},
		{Rule{Limits: map[string]int{"X": 3}}, `no class "X"`},
		{Rule{Limits: map[string]int{"Q": -1}}, "from 0 to 1000"},
		{Rule{CabinLimit: at(0)}, "cabin_limit"},
		{Rule{Floor: at("W")}, `no class "W"`},
		{Rule{BidPrice: at(int64(-1))}, "bid_price"},
		{Rule{Demand: map[string]float64{"Q": 6}}, "from 0 to 5"},
		{Rule{Demand: map[string]float64{"T": 1}}, `no class "T"`},
		{Rule{DaysFrom: at(7), DaysTo: at(14), Floor: at("Q")}, "days_to"},
		{Rule{DaysFrom: at(-1), Floor: at("Q")}, "days_from"},
	} {
		err := c.r.normal().Check(yLadder)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%+v was refused: %v", c.r, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%+v: %v, want an error that says %q", c.r, err, c.want)
		}
	}
	many := &Plan{Rules: make([]Rule, MaxRules+1)}
	if err := many.CheckRules(yLadder); err == nil || !strings.Contains(err.Error(), "rules at most") {
		t.Errorf("a plan of %d rules: %v", MaxRules+1, err)
	}
	bad := &Plan{Rules: []Rule{{Floor: at("Q")}, {Limits: map[string]int{"X": 1}}}}
	if err := bad.CheckRules(yLadder); err == nil || !strings.HasPrefix(err.Error(), "rule 2:") {
		t.Errorf("the second rule is wrong, and the error is %v", err)
	}
}

// A limit is of the bookings in its class and in every class below it.
// The cabin here holds, from Y down: 10, 0, 6, 0, 8, 0, 4, 3, 0 and 2.
// So Q and below hold 8 + 4 + 3 + 2 = 17, V and below 3 + 2 = 5, and M
// and below 6 + 17 = 23.
func TestAClassMayTakeWhatItsLimitsLeave(t *testing.T) {
	held := []int{10, 0, 6, 0, 8, 0, 4, 3, 0, 2}
	set := &Frame{Limits: map[string]int{"Q": 20, "V": 5}}
	for _, c := range []struct {
		class     string
		party     int
		may, said bool
	}{
		// Q has room for 3 more and no more.
		{"Q", 3, true, true},
		{"Q", 4, false, true},
		// V is full.
		{"V", 1, false, true},
		// K and L are under Q's limit and have none of their own: Q's
		// limit is their ceiling, and under it the optimiser decides.
		{"K", 3, false, false},
		{"K", 4, false, true},
		// S and N are under V, which is full: nothing under it is sold.
		{"N", 1, false, true},
		// H is above Q and has no limit. A class above may hold no fewer
		// than a class below: H and below hold 17, so H may take 3 by
		// Q's limit of 20, and past that the optimiser decides.
		{"H", 3, true, true},
		{"H", 4, false, false},
		// Y is above every limit: 33 are booked in all, and neither limit
		// has room for 1 more counted from Y down. The optimiser decides.
		{"Y", 1, false, false},
	} {
		k := -1
		for i, cl := range yLadder {
			if cl == c.class {
				k = i
			}
		}
		may, said := set.May(yLadder, held, k, c.party)
		if said != c.said || (said && may != c.may) {
			t.Errorf("%s for a party of %d: may %v, decided %v; want may %v, decided %v", c.class, c.party, may, said, c.may, c.said)
		}
	}
	// With no limit, nothing is decided.
	var none *Frame
	if _, said := none.May(yLadder, held, 4, 1); said {
		t.Error("a frame with no limits decided for Q")
	}
	if _, said := (&Frame{}).May(yLadder, held, 4, 1); said {
		t.Error("an empty frame decided for Q")
	}
}

// The rules of a frame over a ladder that the optimiser made, for the
// day's own selling. The ladder is 180, 150, 120, 90 and 60 for Y, B, M,
// Q and V, whose fares are 400, 300, 200, 100 and 60 dollars.
func TestTheRulesOverTheOptimisersLadder(t *testing.T) {
	ladder := func() []inventory.Level {
		return []inventory.Level{{Class: "Y", Authorized: 180}, {Class: "B", Authorized: 150}, {Class: "M", Authorized: 120}, {Class: "Q", Authorized: 90}, {Class: "V", Authorized: 60}}
	}
	fare := func(class string) int64 {
		return map[string]int64{"Y": 40000, "B": 30000, "M": 20000, "Q": 10000, "V": 6000}[class]
	}
	auth := func(lv []inventory.Level) []int {
		out := make([]int, len(lv))
		for i, l := range lv {
			out[i] = l.Authorized
		}
		return out
	}
	for _, c := range []struct {
		name string
		set  *Frame
		want []int
	}{
		{"no rule", nil, []int{180, 150, 120, 90, 60}},
		// M is held at 160. The classes above may hold no fewer: B rises
		// to 160. The classes below may hold no more, and Q and V already
		// hold less.
		{"M at 160", &Frame{Limits: map[string]int{"M": 160}}, []int{180, 160, 160, 90, 60}},
		// M is held at 400, which is more than the cabin may take: M and
		// B may hold what the cabin may.
		{"M at 400", &Frame{Limits: map[string]int{"M": 400}}, []int{180, 180, 180, 90, 60}},
		// M is held at 40. Q and V fall to 40.
		{"M at 40", &Frame{Limits: map[string]int{"M": 40}}, []int{180, 150, 40, 40, 40}},
		// B at 100 and Q at 130: a class with a limit of its own keeps it
		// against a limit below, M rises to 130, and then the ladder is
		// nested from the top: M, Q and V may hold no more than B.
		{"B at 100 and Q at 130", &Frame{Limits: map[string]int{"B": 100, "Q": 130}}, []int{180, 100, 100, 100, 60}},
		// Nothing is sold under M.
		{"a floor of M", &Frame{Floor: at("M")}, []int{180, 150, 120, 0, 0}},
		// A seat is worth 150 dollars: Q at 100 and V at 60 are not sold.
		{"a price of 150 dollars", &Frame{Bid: at(int64(15000))}, []int{180, 150, 120, 0, 0}},
		// A seat is worth 100 dollars: Q at exactly that is sold.
		{"a price of 100 dollars", &Frame{Bid: at(int64(10000))}, []int{180, 150, 120, 90, 0}},
	} {
		if got := auth(c.set.Levels(ladder(), fare)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: the ladder is %v, want %v", c.name, got, c.want)
		}
	}
	// The bookings a cabin of 150 seats may take: what the rule says,
	// and no more than a fifth over the seats.
	for _, c := range []struct {
		rule *int
		want int
	}{{nil, 157}, {at(140), 140}, {at(165), 165}, {at(400), 180}} {
		if got := (&Frame{Cabin: c.rule}).CabinLimit(150, 157); got != c.want {
			t.Errorf("a rule of %v for a cabin of 150 seats that may hold 157: %d, want %d", deref(c.rule), got, c.want)
		}
	}
}

// A plan is read back as it was written, and a copy shares nothing
// with it.
func TestAPlanIsWrittenReadAndCopied(t *testing.T) {
	off := false
	p := &Plan{Name: "mine", All: Strategy{Protect: at(1.2)}, Forecaster: "unconstrained", Network: &off,
		Markets: map[string]Strategy{"DEN-ORD": {Floor: at("Q")}},
		Rules: []Rule{
			{From: "ORD", To: "DEN", DaysFrom: at(21), DaysTo: at(8), Limits: map[string]int{"Q": 40}, CabinLimit: at(170)},
			{Flight: "UA0117", Board: "ORD", BidPrice: at(int64(9900)), Demand: map[string]float64{"*": 1.3}},
		}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"name":"mine"`, `"network":false`, `"days_from":21`, `"days_to":8`, `"limits":{"Q":40}`, `"cabin_limit":170`, `"bid_price":9900`, `"demand":{"*":1.3}`, `"forecaster":"unconstrained"`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the plan as JSON has no %s: %s", want, raw)
		}
	}
	var back Plan
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(&back)
	if string(again) != string(raw) {
		t.Errorf("read back, the plan is %s and was %s", again, raw)
	}
	if back.Networked() || !(&Plan{}).Networked() || !(*Plan)(nil).Networked() {
		t.Error("a plan prices its legs by the network programme unless it says not")
	}
	cp := p.Clone()
	cp.Rules[0].Limits["Q"] = 1
	*cp.Network = true
	cp.Name = "other"
	if p.Rules[0].Limits["Q"] != 40 || *p.Network || p.Name != "mine" {
		t.Errorf("a change to the copy changed the plan: %+v", p)
	}
	if got := cp.Selling("0117", "ORD", "DEN").At(FrameOf(14)); got == nil || got.Limits["Q"] != 1 || *got.Bid != 9900 {
		t.Errorf("the copy's rules for the flight 14 days out: %+v", got)
	}
}
