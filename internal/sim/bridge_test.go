package sim

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/refdata"
)

// A rate for staff and overheads is of the models that it was worked out
// against. A state file whose rates are of other models, or that has no
// version, gives no rate back, and the rate is worked out again from the
// plan. The test runs on the world of
// TestADayIsChargedForWhatTheWorldDoesNotModel, whose state file has the
// rate of code as rate+1.
func aRateOfOtherModelsIsWorkedOutAgain(t *testing.T, s *Sim, path, code string, rate float64) {
	t.Helper()
	// older writes the state file again with another version of the
	// models: 0 takes the version out, as a file from before 27 December
	// 2026 has none.
	older := func(models int) {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var st map[string]any
		if err := json.Unmarshal(raw, &st); err != nil {
			t.Fatal(err)
		}
		econ, _ := st["economy"].(map[string]any)
		if econ == nil || econ["overheads_models"] != float64(overheadModels) {
			t.Fatalf("the state file has the rates as of models %v, want %d", econ["overheads_models"], overheadModels)
		}
		if models == 0 {
			delete(econ, "overheads_models")
		} else {
			econ["overheads_models"] = models
		}
		raw, err = json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, raw, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Version 2 is by its number: it had the table of the United States
	// for each carrier of the world, so a rate of version 2 is worked out
	// again.
	// Version 3 is by its number too: it had no events of a day for an
	// ultra-low-cost carrier.
	for _, models := range []int{2, 3, overheadModels - 1, overheadModels + 1, 0} {
		if err := s.writeState(); err != nil {
			t.Fatal(err)
		}
		older(models)
		s.econ.mu.Lock()
		s.econ.overhead, s.econ.overheadBasis = nil, nil
		s.econ.mu.Unlock()
		s.restoreState(context.Background())
		s.econ.mu.Lock()
		back, has := s.econ.overhead[code]
		s.econ.mu.Unlock()
		if has {
			t.Fatalf("a state file of models %d gave %s the rate %.4f back", models, code, back)
		}
		s.setOverheads()
		s.econ.mu.Lock()
		again, basis := s.econ.overhead[code], s.econ.overheadBasis[code]
		s.econ.mu.Unlock()
		if math.Abs(again-rate) > 1e-9 {
			t.Errorf("after a state file of models %d the rate of %s is %.4f, want %.4f from the plan", models, code, again, rate)
		}
		// What the rate was worked out from is kept with it.
		model := equipment.ModelOf(code)
		region := s.regionOf(code)
		share, source := regionShare(region, model)
		atHaul := tableAt(model) * share * math.Sqrt(baseHaul/basis.Haul)
		if basis.Region != region || basis.Share != share || basis.Source != source || region != refdata.Europe || share >= 1 {
			t.Errorf("the basis of %s's rate has the region %q, the share %.2f and the source %q; want %q, %.2f and %q, a carrier of Europe", code, basis.Region, basis.Share, basis.Source, region, share, source)
		}
		if basis.Models != overheadModels || basis.Year != costYear || basis.Table != tableAt(model) || math.Abs(basis.AtHaul-atHaul) > 1e-9 ||
			math.Abs(basis.Rate-rate) > 1e-9 || math.Abs(basis.AtHaul-basis.Events-basis.Modelled-basis.Rate) > 1e-9 {
			t.Errorf("the basis of %s's rate: %+v; want models %d, the table's %.4f in %d, %.4f at the haul and the rate %.4f", code, basis, overheadModels, tableAt(model), costYear, atHaul, rate)
		}
		// Put the state of the test back: the rate that it changed by hand.
		s.econ.mu.Lock()
		s.econ.overhead[code] = rate + 1
		s.econ.mu.Unlock()
	}
	// The state file of this version has the basis, and gives it back.
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	s.econ.mu.Lock()
	s.econ.overhead, s.econ.overheadBasis = nil, nil
	s.econ.mu.Unlock()
	s.restoreState(context.Background())
	s.econ.mu.Lock()
	back, basis := s.econ.overhead[code], s.econ.overheadBasis[code]
	s.econ.mu.Unlock()
	if back != rate+1 || basis.Models != overheadModels || math.Abs(basis.Rate-rate) > 1e-9 {
		t.Errorf("a state file of this version gave %s the rate %.4f and the basis %+v back", code, back, basis)
	}
}

// The bridge of a carrier's day, with figures worked by hand. The world
// of TestADayIsChargedForWhatTheWorldDoesNotModel has no bookings, so the
// day has no fares, and each flight has landed at the end of the day. The
// scorecard is made up: each line is a number of cents for a seat-mile
// of the carrier's flights.
func theBridgeOfAHandWorkedDay(t *testing.T, s *Sim) {
	t.Helper()
	w := seatWorld{s}
	var code string
	for _, c := range s.Manifest.Carriers {
		if equipment.ModelOf(c.Designator) == equipment.Network && len(s.flying(c.Designator)) > 0 {
			code = c.Designator
			break
		}
	}
	if code == "" {
		t.Fatal("the world has no network carrier")
	}
	// The seat-miles: each flight of the carrier that the plan of the day
	// does not cancel, its seats times its miles.
	var miles, seats float64
	for _, f := range s.flying(code) {
		if s.fate.Of(f).Cancelled {
			continue
		}
		_, n := w.booked(f)
		if f.Operator != "" || s.legRevenue(f) != 0 {
			t.Fatalf("%s%s is flown by %q and has %d cents of fares: the test wants a carrier's own flights with no fares", f.Carrier, f.Number, f.Operator, s.legRevenue(f))
		}
		miles += float64(n) * float64(f.KM) * milesPerKM
		seats += float64(n)
	}
	if miles <= 0 {
		t.Fatalf("%s has no seat-miles", code)
	}
	c := func(cents float64) int64 { return int64(math.Round(cents * miles)) }
	sc := airline.Scorecard{Carrier: code, Passengers: 80, Seats: 100, Costs: map[string]int64{
		"fuel": c(4.4875), "maintenance": c(1.55), "aircraft rent": c(0.596), "aircraft ownership": c(1.00),
		"airports": c(0.50), "navigation": c(0.20), "distribution": c(0.50), "card fees": c(0.21),
		"crew": c(1.00), "ground handling": c(0.50), "delays": c(0.10), "passenger rights": c(0.05),
		"staff and overheads": c(5.00), "refunds": c(0.30), costMiles: c(0.20),
	}}
	for _, v := range sc.Costs {
		sc.Cost += v
	}
	sc.Revenue = c(18.00)
	sc.Sales.Loyalty = &loyalty.Sales{PartnerRevenue: c(1.50)}
	sc.Sales.Kept, sc.Sales.Pooled = c(0.10), -c(0.05)
	// The carrier is of Europe, so the published figures are those of
	// Lufthansa Group's passenger airlines and Air France-KLM.
	b := w.bridgeAt(code, sc, dayEnd, "a day worked by hand")
	if b.Of != "a day worked by hand" || b.Kind != "network" || b.Region != refdata.Europe || b.Peers != "Lufthansa Group's passenger airlines and Air France-KLM, 2025" ||
		b.PublishedNote == "" || math.Abs(b.SeatMiles-miles) > 1 || math.Abs(b.OwnSeatMiles-miles) > 1 ||
		b.Haul != math.Round(miles/seats) || b.Load != 0.8 || b.PublishedLoad != 0.852 || b.PublishedMargin != 0.049 {
		t.Errorf("the head of the bridge: %+v; want %.0f seat-miles at a haul of %.0f", b, miles, miles/seats)
	}
	type want struct {
		line             string
		cents, published float64
		off              float64
		far              bool
	}
	check := func(side string, got []bridgeLine, wants []want, year int) {
		t.Helper()
		if len(got) < len(wants) {
			t.Fatalf("the %s of the bridge has %d lines, want %d: %+v", side, len(got), len(wants), got)
		}
		for i, x := range wants {
			l := got[i]
			off := 0.0
			if l.Off != nil {
				off = *l.Off
			}
			if l.Line != x.line || math.Abs(l.Cents-x.cents) > 0.0011 || l.Published != x.published || (l.Off != nil) != (x.published > 0) || math.Abs(off-x.off) > 0.0011 || l.Far != x.far {
				t.Errorf("the %s line %d: %q, %.3f cents beside %.2f, off %.3f, far %v; want %q, %.3f beside %.2f, off %.3f, far %v",
					side, i, l.Line, l.Cents, l.Published, off, l.Far, x.line, x.cents, x.published, x.off, x.far)
			}
			if x.published > 0 && l.Year != year {
				t.Errorf("the %s line %q has the year %d, want %d", side, l.Line, l.Year, year)
			}
		}
	}
	// Revenue: 18.00 cents, of it 1.50 from the partners' miles, 0.10 from
	// the partners' coupons and 0.05 paid into a pool, which is 1.55 of
	// partners and other. The refunds and the miles earned, 0.50, come
	// off: the fares and extras are 18.00 - 1.55 - 0.50 = 15.95, and the
	// revenue 17.50. The 2 groups have 15.33, 1.80 and 17.13, and no line
	// for cargo.
	check("revenue", b.Revenue, []want{
		{"fares and extras", 15.95, 15.33, 0.040, false},
		{"partners and other", 1.55, 1.80, -0.139, false},
		{"cargo", 0, 0, 0, false},
		{"revenue", 17.50, 17.13, 0.022, false},
	}, 2025)
	// Cost: fuel 4.4875 over 3.59 is a quarter over. Maintenance is on the
	// published 1.55. The aircraft are 1.596 over 1.33, a fifth over and
	// no more. The 2 groups have the fees of the airports and the airspace
	// with the handling as 1 line, 2.60: the world's 0.70 and 0.50 are
	// 1.20, and the 2 lines apart have no figure. They have no line for
	// selling and none for the crews. The cost is 16.1935 less the 0.50
	// that came off the revenue: 15.6935 over 16.62. The lines with no
	// published figure are 15.6935 - 4.4875 - 1.55 - 1.596 - 1.20 = 6.86,
	// and the reports leave 16.62 - 3.59 - 1.55 - 1.33 - 2.60 = 7.55.
	cost := []want{
		{"fuel", 4.4875, 3.59, 0.25, true},
		{"maintenance", 1.55, 1.55, 0, false},
		{"aircraft", 1.596, 1.33, 0.2, false},
		{"airports and airspace", 0.70, 0, 0, false},
		{"selling", 0.71, 0, 0, false},
		{"crews", 1.00, 0, 0, false},
		{"ground handling", 0.50, 0, 0, false},
		{"airports, airspace and ground handling", 1.20, 2.60, -0.538, true},
		{"events of the day", 0.15, 0, 0, false},
		{"staff and overheads", 5.00, 0, 0, false},
		{"each line with no published figure", 6.86, 7.55, -0.091, false},
		{"regional carriers", 0, 0, 0, false},
		{"cost", 15.6935, 16.62, -0.056, false},
	}
	check("cost", b.Cost, cost, 2025)
	// The parts of a line are the lines of the scorecard, and the refunds
	// and the miles earned are taken from the fares.
	if p := b.Revenue[0].Parts; math.Abs(p["refunds"]+0.30) > 0.0011 || math.Abs(p[costMiles]+0.20) > 0.0011 || math.Abs(p["extras"]-16.45) > 0.0011 {
		t.Errorf("the parts of fares and extras: %v; want refunds -0.30, miles earned -0.20 and extras 16.45", p)
	}
	if p := b.Cost[8].Parts; len(p) != 2 || math.Abs(p["delays"]-0.10) > 0.0011 || math.Abs(p["passenger rights"]-0.05) > 0.0011 {
		t.Errorf("the events of the day are %v; want delays 0.10 and passenger rights 0.05", p)
	}
	// The margin is 17.50 less 15.6935 over 17.50: 0.103.
	if b.Margin != 0.103 {
		t.Errorf("the margin of the bridge is %.3f, want 0.103", b.Margin)
	}
	// The last line of cost is the carrier's own cost without fuel beside
	// the table of the rate: 15.6935 - 4.4875 = 11.206 cents, and the
	// table's figure for a network carrier of Europe at the carrier's
	// haul, which is 0.97 of the table of the United States.
	if b.Overheads == nil || len(b.Cost) != len(cost)+1 {
		t.Fatalf("the bridge has %d lines of cost and the basis %v; want %d lines and the basis of the rate", len(b.Cost), b.Overheads, len(cost)+1)
	}
	last, atHaul := b.Cost[len(cost)], 0.97*tableAt(equipment.Network)*math.Sqrt(baseHaul/b.Overheads.Haul)
	if math.Abs(last.Cents-11.206) > 0.0011 || math.Abs(last.Published-atHaul) > 0.0006 || last.Year != costYear || last.Off == nil || math.Abs(*last.Off-(11.206/atHaul-1)) > 0.0011 {
		t.Errorf("the cost without fuel: %+v; want 11.206 cents beside %.3f of %d", last, atHaul, costYear)
	}
	// The same day as a carrier of North America: the figures of United,
	// Delta and American. Their reports have landing fees and other rent,
	// 1.17, and no line with the handling. They have selling, 0.71, and
	// regional carriers, 1.15. Maintenance is 1.55 over 1.03. The lines
	// with no published figure are 15.6935 - 4.4875 - 1.55 - 1.596 - 0.70
	// - 0.71 = 6.65, and the reports leave 17.24 - 3.44 - 1.15 - 1.03 -
	// 1.00 - 1.17 - 0.71 = 8.74.
	us := w.bridgeIn(code, refdata.NorthAmerica, sc, dayEnd, "as a carrier of North America")
	if us.Region != refdata.NorthAmerica || us.Peers != "United, Delta and American, 2025" {
		t.Errorf("the bridge as a carrier of North America is of %q and %q", us.Region, us.Peers)
	}
	check("cost of North America", us.Cost, []want{
		{"fuel", 4.4875, 3.44, 0.304, true},
		{"maintenance", 1.55, 1.03, 0.505, true},
		{"aircraft", 1.596, 1.00, 0.596, true},
		{"airports and airspace", 0.70, 1.17, -0.402, true},
		{"selling", 0.71, 0.71, 0, false},
		{"crews", 1.00, 0, 0, false},
		{"ground handling", 0.50, 0, 0, false},
		{"airports, airspace and ground handling", 1.20, 0, 0, false},
		{"events of the day", 0.15, 0, 0, false},
		{"staff and overheads", 5.00, 0, 0, false},
		{"each line with no published figure", 6.65, 8.74, -0.239, true},
		{"regional carriers", 0, 1.15, -1, true},
		{"cost", 15.6935, 17.24, -0.090, false},
	}, 2025)
	// A hybrid carrier of Europe has easyJet's line for its crews, 1.89,
	// and a carrier of a region with no report has no figure on any line.
	if set, ok := publishedOf(refdata.Europe, equipment.LowCost); !ok || set.Crews != 1.89 || set.Fees != 4.24 || set.Airports != 0 {
		t.Errorf("the figures of a hybrid carrier of Europe: %+v", set)
	}
	for _, c := range s.Manifest.Carriers {
		if equipment.ModelOf(c.Designator) != equipment.LowCost || len(s.flying(c.Designator)) == 0 {
			continue
		}
		hb := w.bridgeAt(c.Designator, sc, dayEnd, "a hybrid carrier")
		if hb.SeatMiles <= 0 || len(hb.Cost) < len(cost) || hb.Peers != "easyJet, 2025" || hb.Cost[5].Line != "crews" || hb.Cost[5].Published != 1.89 ||
			hb.Cost[4].Published != 0.34 || hb.Cost[7].Published != 4.24 || hb.Cost[3].Published != 0 {
			t.Errorf("the bridge of %s, a hybrid carrier of Europe: peers %q, cost %+v", c.Designator, hb.Peers, hb.Cost)
		}
		break
	}
	asia := w.bridgeIn(code, refdata.Asia, sc, dayEnd, "as a carrier of Asia")
	for _, l := range append(append([]bridgeLine{}, asia.Revenue...), asia.Cost[:len(cost)]...) {
		if l.Published != 0 || l.Off != nil || l.Far {
			t.Errorf("a carrier of Asia has the published figure %.2f on the line %q, and no report was read", l.Published, l.Line)
		}
	}
	if asia.Peers != "" || !strings.HasPrefix(asia.Note, "No figure was read") || len(asia.Cost) < len(cost) {
		t.Errorf("the bridge of a carrier of Asia: peers %q, note %q", asia.Peers, asia.Note)
	}
	// The scorecard counts the partners' revenue in the share of the
	// day's fares that is revenue now, and the bridge takes the same
	// share. A day with fares still to fly and none earned has none of the
	// partners' revenue in its lines.
	unflown := sc
	unflown.Unflown = c(2.00)
	if ub := w.bridgeAt(code, unflown, dayEnd, "fares still to fly"); len(ub.Revenue) < 2 || math.Abs(ub.Revenue[1].Cents) > 0.0011 || math.Abs(ub.Revenue[0].Cents-17.50) > 0.0011 {
		t.Errorf("with no fare earned the bridge has the revenue %+v; want nothing from the partners and 17.50 cents of fares and extras", ub.Revenue)
	}
	// A day with no flight that has left has no lines.
	if early := w.bridgeAt(code, sc, -1, "before the day"); len(early.Cost) != 0 || early.SeatMiles != 0 || early.Note == "" {
		t.Errorf("the bridge before any flight has left: %+v", early)
	}
	// The finance view has the bridge of the day so far until a day
	// closes, and then the bridge of the closed day.
	v, ok := w.Finance(code)
	if !ok {
		t.Fatal("no finance view")
	}
	if fv := v.(financeView); fv.Bridge == nil || fv.Bridge.Of != "the day so far" || fv.Bridge.Kind != "network" {
		t.Errorf("the finance view before a day closes has the bridge %+v", fv.Bridge)
	}
	// The bridge of a closed day is kept, the finance view has it, and it
	// comes back from the state file.
	closed := func() *bridge {
		v, _ := w.Finance(code)
		return v.(financeView).Bridge
	}
	s.econ.mu.Lock()
	s.econ.bridges = map[string]bridge{code: b}
	s.econ.mu.Unlock()
	if got := closed(); got == nil || got.Of != "a day worked by hand" || got.Margin != 0.103 {
		t.Errorf("the finance view after a day closed has the bridge %+v", got)
	}
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	s.econ.mu.Lock()
	s.econ.bridges = nil
	s.econ.mu.Unlock()
	s.restoreState(context.Background())
	if got := closed(); got == nil || got.Of != "a day worked by hand" || got.Margin != 0.103 || len(got.Cost) != len(b.Cost) {
		t.Errorf("after a restore the finance view has the bridge %+v", got)
	}
}
