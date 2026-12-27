package rm

import (
	"strings"
	"testing"
)

func f64(v float64) *float64 { return &v }

// A strategy for a cabin stands over each strategy with no cabin.
//
// The carrier overbooks at 1.5 and holds back at 1.2. Business on each
// flight is overbooked at 0.5. The market DEN-ORD holds back at 2. Flight
// 117 from ORD does not overbook its premium economy.
//
//   - Business of flight 9 from SFO: overbook 0.5 from its cabin, protect
//     1.2 from the carrier.
//   - First of flight 9 from SFO: protect 1.2, and no overbook. The
//     carrier's 1.5 has no cabin, so it is of the main cabin alone.
//   - The main cabin of flight 9 from SFO: 1.5 and 1.2.
//   - Business of flight 117 from ORD to DEN: protect 2 from the market,
//     overbook 0.5 from the cabin, which stands over the carrier's 1.5.
//   - Premium economy of flight 117 from ORD: overbook 0 from the flight's
//     cabin.
func TestAStrategyForACabin(t *testing.T) {
	p := &Plan{}
	p.Set("", Strategy{Overbook: f64(1.5), Protect: f64(1.2)})
	p.Set(CabinScope("", "c"), Strategy{Overbook: f64(0.5)})
	p.Set(MarketKey("ORD", "DEN"), Strategy{Protect: f64(2)})
	p.Set(CabinScope(FlightKey("0117", "ORD"), "W"), Strategy{Overbook: f64(0)})
	for _, c := range []struct {
		number, from, to, cabin string
		overbook, protect       float64
	}{
		{"9", "SFO", "LAX", "C", 0.5, 1.2},
		{"9", "SFO", "LAX", "Y", 1.5, 1.2},
		{"117", "ORD", "DEN", "C", 0.5, 2},
		{"117", "ORD", "DEN", "W", 0, 2},
		{"117", "ORD", "DEN", "", 1.5, 2},
	} {
		s := p.ForCabin(c.number, c.from, c.to, c.cabin)
		if s.Overbook == nil || s.Protect == nil || *s.Overbook != c.overbook || *s.Protect != c.protect {
			t.Errorf("cabin %q of %s from %s: %s; want overbook %.1f and protect %.1f", c.cabin, c.number, c.from, s, c.overbook, c.protect)
		}
	}
	if s := p.ForCabin("9", "SFO", "LAX", "F"); s.Overbook != nil || s.Protect == nil || *s.Protect != 1.2 {
		t.Errorf("first of 9 from SFO: %s; want protect 1.2 and no overbook", s)
	}
	one := 1.0
	if s := (Strategy{Overbook: &one, Overflow: &one, Protect: &one}); s.In("W").Overbook != nil || s.In("W").Overflow != nil || s.In("W").Protect == nil ||
		s.In("Y").Overbook == nil || s.In("Y").Overflow == nil || s.In("").Overbook == nil {
		t.Errorf("a strategy with no cabin: in W %s, in Y %s", s.In("W"), s.In("Y"))
	}
	if got := p.Scopes(); strings.Join(got, " ") != " DEN-ORD 117/ORD@W @C" {
		t.Errorf("the scopes are %q", got)
	}
	if base, cabin := ScopeCabin("117/ORD@W"); base != "117/ORD" || cabin != "W" {
		t.Errorf("the scope 117/ORD@W is %q and %q", base, cabin)
	}
	if base, cabin := ScopeCabin("DEN-ORD"); base != "DEN-ORD" || cabin != "" {
		t.Errorf("the scope DEN-ORD is %q and %q", base, cabin)
	}
	if got := p.Of("@C"); got.Overbook == nil || *got.Overbook != 0.5 || got.Protect != nil {
		t.Errorf("the strategy of @C as set is %s", got)
	}
	// A copy shares nothing, and a scope that is cleared is gone.
	q := p.Clone()
	if !q.Clear("@C") || q.Clear("@C") {
		t.Error("the copy's strategy for business was not cleared 1 time")
	}
	// The carrier's 1.5 has no cabin, so it is of the main cabin alone.
	if s := q.ForCabin("9", "SFO", "LAX", "C"); s.Overbook != nil {
		t.Errorf("after the clear business is overbooked at %.1f, want no overbooking", *s.Overbook)
	}
	if s := q.ForCabin("9", "SFO", "LAX", "Y"); s.Overbook == nil || *s.Overbook != 1.5 {
		t.Errorf("after the clear the main cabin is %s, want the carrier's 1.5", s)
	}
	if s := p.ForCabin("9", "SFO", "LAX", "C"); *s.Overbook != 0.5 {
		t.Errorf("the clear of the copy changed the plan: %.1f", *s.Overbook)
	}
}

// The main cabin may sell a share of the seats that are expected empty
// in front. With 0.5 of 9.6 empty seats it sells 4 more, which is 4.8
// with the part of a seat left out. With no share, with a share of 0 and
// with no empty seat it sells none.
func TestTheMainCabinSellsOnTheEmptySeatsInFront(t *testing.T) {
	if got := (Strategy{Overflow: f64(0.5)}).Overflows(9.6); got != 4 {
		t.Errorf("0.5 of 9.6 empty seats is %d, want 4", got)
	}
	if got := (Strategy{Overflow: f64(1)}).Overflows(9.6); got != 9 {
		t.Errorf("each of 9.6 empty seats is %d, want 9", got)
	}
	for _, s := range []Strategy{{}, {Overflow: f64(0)}} {
		if got := s.Overflows(9.6); got != 0 {
			t.Errorf("%s sells %d seats on the empty seats in front, want 0", s, got)
		}
	}
	if got := (Strategy{Overflow: f64(1)}).Overflows(-2); got != 0 {
		t.Errorf("no empty seat gives %d", got)
	}
	if err := (Strategy{Overflow: f64(1.2)}).Check(nil); err == nil || !strings.Contains(err.Error(), "overflow is from 0 to 1") {
		t.Errorf("an overflow of 1.2: %v", err)
	}
	if (Strategy{Overflow: f64(0.3)}).Empty() {
		t.Error("a strategy with an overflow is empty")
	}
	a := Strategy{Protect: f64(1)}.over(Strategy{Overflow: f64(0.3)})
	if a.Overflow == nil || *a.Overflow != 0.3 || !strings.Contains(a.String(), "0.30 of the seats expected empty in front") {
		t.Errorf("an overflow laid over a strategy: %s", a)
	}
}

func TestTheOfferOfAnUpgrade(t *testing.T) {
	// A share of 0.5 of the difference between 362.00 and 1,201.00 is
	// 419.50, which is 420.00 in whole dollars.
	if got := UpgradeCents(0.5, 36200, 120100); got != 42000 {
		t.Errorf("the price is %d cents, want 42000", got)
	}
	if UpgradeCents(0, 36200, 120100) != 0 || UpgradeCents(0.5, 120100, 36200) != 0 || UpgradeCents(0.5, 500, 500) != 0 {
		t.Error("an offer with no share, or with no dearer fare in front, has a price")
	}
	def := (*Plan)(nil).UpgradesOf()
	if def.Price != 0.5 || def.Days != 2 || def.CheckIn != 0.3 || def.Keep != 0 || def.First != PaidFirst {
		t.Errorf("the default offer is %+v", def)
	}
	own := &Plan{Upgrades: &Upgrades{Price: 0.8, Days: 7}}
	if got := own.UpgradesOf(); got.Price != 0.8 || got.Days != 7 || got.CheckIn != 0 || got.First != PaidFirst {
		t.Errorf("the plan's offer is %+v", got)
	}
	if got := own.Clone().UpgradesOf(); got.Price != 0.8 || own.Clone().Upgrades == own.Upgrades {
		t.Errorf("the copy's offer is %+v, or shares the plan's", got)
	}
	if none := NoUpgrades(); none.Price != 0 || none.CheckIn != 0 || none.First != StandingFirst {
		t.Errorf("no offer is %+v", none)
	}
	for want, u := range map[string]Upgrades{
		"price of an upgrade is from 0":             {Price: 1.6},
		"price of an upgrade at check-in is from 0": {CheckIn: -0.1},
		"from 0 to 30 days":                         {Days: 31},
		"kept out of the offer":                     {Keep: 51},
		"the first at the airport":                  {First: "nobody"},
	} {
		if err := u.Check(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want a refusal with %q", u, err, want)
		}
	}
	if err := DefaultUpgrades().Check(); err != nil {
		t.Errorf("the default offer is refused: %v", err)
	}
	if s := DefaultUpgrades().String(); !strings.Contains(s, "0.50 of the fare difference from 2 days") || !strings.Contains(s, "paid first") {
		t.Errorf("the default offer in words: %s", s)
	}
}

func TestTheCabinInFront(t *testing.T) {
	four := map[string]int{"F": 8, "C": 52, "W": 28, "Y": 216}
	two := map[string]int{"C": 12, "Y": 138}
	for _, c := range []struct {
		cab  string
		have map[string]int
		want string
	}{{"Y", four, "W"}, {"W", four, "C"}, {"C", four, "F"}, {"F", four, ""}, {"Y", two, "C"}, {"C", two, ""}, {"Y", map[string]int{"Y": 180}, ""}} {
		if got := NextCabin(c.cab, c.have); got != c.want {
			t.Errorf("the cabin in front of %s on %v is %q, want %q", c.cab, c.have, got, c.want)
		}
	}
}

func TestThePolicyForAnOversoldCabin(t *testing.T) {
	for name, want := range map[string][2]bool{"": {true, true}, "up then down": {true, true}, "UP": {true, false}, "stay": {false, false}} {
		p := &Plan{Oversold: name}
		if up, down := p.OversoldMoves(); up != want[0] || down != want[1] {
			t.Errorf("%q moves up %v and down %v, want %v", name, up, down, want)
		}
	}
	if up, down := (*Plan)(nil).OversoldMoves(); !up || !down {
		t.Error("no plan does not move a passenger up and then down")
	}
	if _, ok := OversoldPolicy("sideways"); ok {
		t.Error("sideways is a policy")
	}
	if (&Plan{Oversold: OversoldUp}).Clone().Oversold != OversoldUp {
		t.Error("a copy of a plan lost the policy for an oversold cabin")
	}
}
