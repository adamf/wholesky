package rm

import (
	"reflect"
	"testing"

	"github.com/adamf/jetway/pkg/inventory"
)

func f(x float64) *float64 { return &x }
func str(x string) *string { return &x }

func auths(lv []inventory.Level) []int {
	out := make([]int, len(lv))
	for i, l := range lv {
		out[i] = l.Authorized
	}
	return out
}

// The figures are worked by hand from a ladder of 180, 120 and 60 in a
// cabin that may hold 180 bookings: the optimiser holds back no seat from
// Y, 60 from M and 120 from K.
func TestAStrategyLeansOnTheLadder(t *testing.T) {
	lv := []inventory.Level{{Class: "Y", Authorized: 180}, {Class: "M", Authorized: 120}, {Class: "K", Authorized: 60}}
	cases := []struct {
		name string
		s    Strategy
		want []int
	}{
		{"nothing set", Strategy{}, []int{180, 120, 60}},
		{"as the record sets", Strategy{Protect: f(1)}, []int{180, 120, 60}},
		// Half as many again held back: 90 from M and 180 from K.
		{"protect more", Strategy{Protect: f(1.5)}, []int{180, 90, 0}},
		// Half as many: 30 from M and 60 from K.
		{"protect less", Strategy{Protect: f(0.5)}, []int{180, 150, 120}},
		// Nothing held back: each class may take the cabin.
		{"first come, first served", Strategy{Protect: f(0)}, []int{180, 180, 180}},
		{"nothing under M", Strategy{Floor: str("M")}, []int{180, 120, 0}},
		{"nothing under Y, and less held back", Strategy{Protect: f(0.5), Floor: str("y")}, []int{180, 0, 0}},
		{"an empty floor sells every class", Strategy{Floor: str("")}, []int{180, 120, 60}},
	}
	for _, c := range cases {
		if got := auths(c.s.Levels(lv)); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if lv[1].Authorized != 120 || lv[2].Authorized != 60 {
		t.Errorf("the optimiser's own ladder was changed: %v", auths(lv))
	}
	// A ladder that came in with a low class over the class above it
	// goes out nested: K may take no more than M's nothing.
	crossed := []inventory.Level{{Class: "Y", Authorized: 100}, {Class: "M", Authorized: 0}, {Class: "K", Authorized: 5}}
	if got := auths(Strategy{Protect: f(1)}.Levels(crossed)); !reflect.DeepEqual(got, []int{100, 0, 0}) {
		t.Errorf("a crossed ladder leaned on: %v, want 100 0 0", got)
	}
}

// A cabin of 150 seats whose record of who came sets a limit of 162: 12
// bookings over the seats. No record is believed past a fifth over.
func TestAStrategyLeansOnTheOverbooking(t *testing.T) {
	cases := []struct {
		s    Strategy
		want int
	}{
		{Strategy{}, 162},
		{Strategy{Overbook: f(1)}, 162},
		{Strategy{Overbook: f(0)}, 150},
		{Strategy{Overbook: f(0.5)}, 156},
		{Strategy{Overbook: f(2)}, 174},
		{Strategy{Overbook: f(5)}, 180},
	}
	for _, c := range cases {
		if got := c.s.Limit(150, 162); got != c.want {
			t.Errorf("%s: a limit of %d, want %d", c.s, got, c.want)
		}
	}
	// A carrier that does not overbook does when its analyst says so, and
	// one that does stops when told to.
	if !(Strategy{Overbook: f(1)}).Overbooks(false) || (Strategy{Overbook: f(0)}).Overbooks(true) || !(Strategy{}).Overbooks(true) || (Strategy{}).Overbooks(false) {
		t.Error("who overbooks: the strategy's word stands over the carrier's, and the carrier's stands when it has none")
	}
}

// A flight is sold under the carrier's strategy, with its market's over
// that and its own over both, field by field.
func TestAFlightsStrategyIsTheNarrowestSet(t *testing.T) {
	p := &Plan{}
	p.Set("", Strategy{Protect: f(1.2), Overbook: f(1)})
	p.Set(MarketKey("ORD", "DEN"), Strategy{Floor: str("Q")})
	p.Set(FlightKey("0117", "ord"), Strategy{Protect: f(0.8)})
	if k := MarketKey("ORD", "DEN"); k != "DEN-ORD" || MarketKey("den", "ord") != k {
		t.Fatalf("a market's key: %s", k)
	}
	if k := FlightKey("0117", "ord"); k != "117/ORD" {
		t.Fatalf("a flight's key: %s", k)
	}
	got := p.For("0117", "ORD", "DEN")
	if *got.Protect != 0.8 || *got.Overbook != 1 || *got.Floor != "Q" {
		t.Errorf("flight 117 from ORD: %s", got)
	}
	// The same number from the other end is another leg.
	got = p.For("0117", "DEN", "ORD")
	if *got.Protect != 1.2 || *got.Floor != "Q" {
		t.Errorf("flight 117 from DEN: %s", got)
	}
	got = p.For("0200", "ORD", "SFO")
	if *got.Protect != 1.2 || got.Floor != nil {
		t.Errorf("a flight in another market: %s", got)
	}
	// Where the market and the flight set the same thing, the flight's
	// stands.
	p.Set(MarketKey("ORD", "DEN"), Strategy{Protect: f(2)})
	if got = p.For("0117", "ORD", "DEN"); *got.Protect != 0.8 {
		t.Errorf("flight 117 from ORD with a market's protection of 2: %s", got)
	}
	if got = p.For("0300", "DEN", "ORD"); *got.Protect != 2 {
		t.Errorf("another flight of the market: %s", got)
	}
	// A second set of a scope lays over the first.
	p.Set("", Strategy{Overbook: f(0)})
	if got = p.For("0200", "ORD", "SFO"); *got.Protect != 1.2 || *got.Overbook != 0 {
		t.Errorf("the carrier's strategy after a second set: %s", got)
	}
	if want := []string{"", "DEN-ORD", "117/ORD"}; !reflect.DeepEqual(p.Scopes(), want) {
		t.Errorf("the scopes: %q, want %q", p.Scopes(), want)
	}
	c := p.Clone()
	if !p.Clear("DEN-ORD") || p.Clear("DEN-ORD") || !p.Clear("117/ORD") || !p.Clear("") || p.Clear("") {
		t.Error("clearing a scope says whether it had a strategy")
	}
	if got = p.For("0117", "ORD", "DEN"); !got.Empty() {
		t.Errorf("a cleared plan still gives %s", got)
	}
	if got = c.For("0117", "ORD", "DEN"); got.Protect == nil || *got.Protect != 0.8 {
		t.Errorf("the copy changed with the plan: %s", got)
	}
	var none *Plan
	if !none.For("1", "A", "B").Empty() || none.Scopes() != nil {
		t.Error("a carrier with no plan has no strategy")
	}
}

func TestAStrategysNumbersAreChecked(t *testing.T) {
	ladder := []string{"Y", "M", "K"}
	for _, bad := range []Strategy{{Protect: f(-0.1)}, {Protect: f(6)}, {Overbook: f(-1)}, {Overbook: f(9)}, {Floor: str("Z")}} {
		if bad.Check(ladder) == nil {
			t.Errorf("%+v passed the check", bad)
		}
	}
	for _, good := range []Strategy{{}, {Protect: f(0)}, {Protect: f(5)}, {Overbook: f(0)}, {Floor: str("k")}, {Floor: str("")}} {
		if err := good.Check(ladder); err != nil {
			t.Errorf("%s: %v", good, err)
		}
	}
	if !(Strategy{Floor: str("M")}).Below("K", ladder) || (Strategy{Floor: str("M")}).Below("M", ladder) || (Strategy{Floor: str("M")}).Below("Y", ladder) || (Strategy{}).Below("K", ladder) {
		t.Error("under a floor of M: K is, M and Y are not")
	}
	if m, ok := MethodByName("Unconstrained"); !ok || m != inventory.Unconstrained || MethodName(m) != "unconstrained" {
		t.Error("the unconstrained forecaster by name")
	}
	if _, ok := MethodByName("guesswork"); ok {
		t.Error("a forecaster that does not exist was found")
	}
}

// A carrier changes how it reads its records, and its flights' forecasts
// change at once. Another carrier's do not.
func TestACarrierChoosesItsForecaster(t *testing.T) {
	m := New()
	classes := []string{"Y", "K"}
	ua, dl := m.Cabin(Key("UA", "117", "ORD", "Y"), classes), m.Cabin(Key("DL", "117", "ATL", "Y"), classes)
	for _, c := range []*Cabin{ua, dl} {
		for d := 0; d < Warm; d++ {
			l := c.Begin()
			l.Expose(0, "K", 0.5)
			l.Sale(0, "K", "K", 6, 6*0.25)
			l.Expose(0, "Y", 0.5)
			l.Sale(0, "Y", "Y", 1, 1)
			c.Record(l)
		}
	}
	fare := func(c string) float64 { return map[string]float64{"Y": 1, "K": 0.25}[c] }
	m.SetMethod("ua", inventory.SalesAsDemand)
	if got := ua.ToCome(0, 1, fare)[1].Mean; got < 5.9 || got > 6.1 {
		t.Errorf("UA reads its sales as demand: K is %.2f, want the 6 sold", got)
	}
	if got := dl.ToCome(0, 1, fare)[1].Mean; got < 9 {
		t.Errorf("DL's reading changed with UA's: K is %.2f", got)
	}
	// A cabin made after the change reads the carrier's way.
	early := m.Cabin(Key("UA", "300", "IAH", "Y"), classes)
	le := early.Begin()
	le.Expose(0, "K", 0.5)
	le.Sale(0, "K", "K", 6, 1.5)
	le.Expose(0, "Y", 0.5)
	early.Record(le)
	if got := early.ToCome(0, 1, fare)[1].Mean; got < 5.9 || got > 6.1 {
		t.Errorf("a new UA cabin reads sales as demand: K is %.2f, want 6", got)
	}
	m.SetMethod("UA", inventory.Unconstrained)
	if got := ua.ToCome(0, 1, fare)[1].Mean; got < 11.8 || got > 12.2 {
		t.Errorf("UA unconstrained: K is %.2f, want 12", got)
	}
	if m.MethodOf("UA") != inventory.Unconstrained || m.MethodOf("DL") != inventory.FareAdjusted {
		t.Errorf("the forecasters: UA %v, DL %v", m.MethodOf("UA"), m.MethodOf("DL"))
	}
	// A cabin made after the change reads the carrier's way.
	later := m.Cabin(Key("UA", "200", "DEN", "Y"), classes)
	l := later.Begin()
	l.Expose(0, "K", 0.5)
	l.Sale(0, "K", "K", 6, 1.5)
	l.Expose(0, "Y", 0.5)
	later.Record(l)
	if got := later.ToCome(0, 1, fare)[1].Mean; got < 11.8 || got > 12.2 {
		t.Errorf("a new UA cabin: K is %.2f, want 12 unconstrained", got)
	}
	// The record's curve and the last departure's bookings.
	if c := ua.Curve(); c[0][1] < 5.9 || c[0][1] > 6.1 || c[0][0] < 0.9 || c[0][0] > 1.1 {
		t.Errorf("UA's curve in the first frame: %v", c[0])
	}
	var book [Frames][]int
	book[2] = []int{1, 4}
	ua.Sold(book)
	book[2][1] = 99
	if last := ua.Last(); last[2][1] != 4 || dl.Last() != nil {
		t.Errorf("the last departure's bookings: %v, and DL's %v", last[2], dl.Last())
	}
	if got := ua.Optimal(150, 0, DeniedCost, 1); got != 150 {
		t.Errorf("a cabin with no record of who came may hold %d, want its 150 seats", got)
	}
	ua.SetLimit(150, 160)
	if got := ua.Limit(150); got != 160 {
		t.Errorf("the limit set: %d", got)
	}
}
