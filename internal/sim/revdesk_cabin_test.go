package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// A strategy for 1 cabin is on the desk.
//
// A carrier sets a strategy for the business cabin of 1 flight, of 1
// market and of each flight. The desk's list of strategies has each with
// its values and the cabin's name. The flight's page has the strategy
// under which each cabin is sold, and the scopes that it comes from. The
// flight's row on the desk's first page names the cabin. Found on a live
// world of 27 December 2026: the list had each such strategy as "as the
// record sets", and the flight's page did not have it.
func TestAStrategyForOneCabinIsOnTheDesk(t *testing.T) {
	s := bootWorld(t, Options{GDSCount: 1})
	s.clock.Sync(time.Now(), 350, 0)
	ctx := context.Background()
	w := seatWorld{s}
	// A flight of a carrier with a business cabin and a main cabin.
	var f world.Flight
	found := false
	for code, fs := range s.Flights {
		tn := s.Tenants[code]
		if tn == nil || tn.Inventory == nil || s.External(code) {
			continue
		}
		for _, x := range fs {
			cab := host.Cabins(x, s.capacity)
			if cab["C"] > 0 && cab["Y"] > 0 && (!found || x.Carrier+x.Number+x.From < f.Carrier+f.Number+f.From) {
				if _, ok := tn.Revenue(x, s.BookingDate); ok {
					f, found = x, true
				}
			}
		}
	}
	if !found {
		t.Fatal("no flight with a business cabin and a main cabin")
	}
	code, name := f.Carrier, f.Carrier+f.Number
	act := func(a airline.Action) string {
		t.Helper()
		res, err := w.Act(ctx, code, a)
		if err != nil {
			t.Fatalf("%+v: %v", a, err)
		}
		return res
	}
	scopes := func() map[string]RevScope {
		t.Helper()
		v, ok := w.RM(code, name+" "+f.From, 10)
		if !ok {
			t.Fatal("no desk for the carrier")
		}
		out := map[string]RevScope{}
		for _, sc := range v.(RevDesk).Scopes {
			out[sc.Scope] = sc
		}
		return out
	}
	page := func() RevDeparture {
		t.Helper()
		v, ok := w.RMFlight(code, name, f.From)
		if !ok {
			t.Fatal("no page for the flight")
		}
		return v.(RevDeparture)
	}
	cabinOf := func(p RevDeparture, cab string) RevCabin {
		t.Helper()
		for _, c := range p.Cabins {
			if c.Cabin == cab {
				return c
			}
		}
		t.Fatalf("the page has no cabin %s", cab)
		return RevCabin{}
	}

	// Before: the flight and its 2 cabins are sold as the record sets.
	p := page()
	if !p.Strategy.Empty() || !cabinOf(p, "C").Strategy.Empty() || cabinOf(p, "C").Words != "as the record sets" || cabinOf(p, "Y").Words != "as the record sets" || len(p.Sources) != 0 {
		t.Fatalf("before a strategy: the flight %q, business %q, the main cabin %q, from %v", p.Words, cabinOf(p, "C").Words, cabinOf(p, "Y").Words, p.Sources)
	}

	// The business cabin of the flight: more protection and no
	// overbooking.
	res := act(airline.Action{Kind: "strategy", Flight: name, Board: f.From, Class: "C", Protect: ptr(1.5), Overbook: ptr(0.0)})
	// The answer says when each part begins: the protection now, and the
	// bookings that the cabin may hold at the next midnight.
	if !strings.Contains(res, "follows its protection and its floor now") || !strings.Contains(res, "stay as they are today") {
		t.Errorf("the answer for protection and overbooking does not say when each begins: %q", res)
	}
	key := rm.CabinScope(rm.FlightKey(f.Number, f.From), "C")
	const words = "protection ×1.50, no overbooking"
	sc, ok := scopes()[key]
	if !ok || sc.Strategy.Protect == nil || *sc.Strategy.Protect != 1.5 || sc.Strategy.Overbook == nil || *sc.Strategy.Overbook != 0 || sc.Words != words {
		t.Errorf("the list of strategies for %s: %+v, words %q; want %q", key, sc.Strategy, sc.Words, words)
	}
	if want := "flight " + strings.Replace(rm.FlightKey(f.Number, f.From), "/", " from ", 1) + ", business"; sc.What != want {
		t.Errorf("the list names the scope %q; want %q", sc.What, want)
	}
	p = page()
	if !p.Strategy.Empty() || p.Words != "as the record sets" {
		t.Errorf("the flight has no strategy of its own, and its page has %q", p.Words)
	}
	if c := cabinOf(p, "C"); c.Strategy.Protect == nil || *c.Strategy.Protect != 1.5 || c.Strategy.Overbook == nil || *c.Strategy.Overbook != 0 || c.Words != words {
		t.Errorf("business on the flight's page: %+v, words %q; want %q", c.Strategy, c.Words, words)
	}
	if c := cabinOf(p, "Y"); !c.Strategy.Empty() || c.Words != "as the record sets" {
		t.Errorf("the main cabin has no strategy, and the flight's page has %q for it", c.Words)
	}
	if want := []string{"this flight, business: " + words}; len(p.Sources) != 1 || p.Sources[0] != want[0] {
		t.Errorf("the scopes of the flight's strategies: %v; want %v", p.Sources, want)
	}
	v, _ := w.RM(code, name+" "+f.From, 10)
	if rows := v.(RevDesk).Flights; len(rows) == 0 || rows[0].Strategy != "business: "+words {
		t.Errorf("the flight's row on the desk: %+v; want the strategy %q", rows, "business: "+words)
	}

	// The business cabin of the market, and of each flight. Each is laid
	// under the flight's: the flight keeps its protection, and takes the
	// floor of the market.
	floor := "C"
	if res := act(airline.Action{Kind: "strategy", From: f.From, To: f.To, Class: "C", Floor: &floor}); !strings.Contains(res, "The day's selling follows it now") {
		t.Errorf("the answer for a floor does not say that the day's selling follows it now: %q", res)
	}
	act(airline.Action{Kind: "strategy", Class: "C", Protect: ptr(1.2)})
	got := scopes()
	market := rm.CabinScope(rm.MarketKey(f.From, f.To), "C")
	if sc := got[market]; sc.What != "market "+rm.MarketKey(f.From, f.To)+", business" || sc.Strategy.Floor == nil || *sc.Strategy.Floor != "C" || sc.Words != "nothing sold under C" {
		t.Errorf("the market's strategy for business on the list: %q, %+v, words %q", sc.What, sc.Strategy, sc.Words)
	}
	if sc := got[rm.CabinScope("", "C")]; sc.What != "every flight, business" || sc.Strategy.Protect == nil || *sc.Strategy.Protect != 1.2 || sc.Words != "protection ×1.20" {
		t.Errorf("the strategy for business of each flight on the list: %q, %+v, words %q", sc.What, sc.Strategy, sc.Words)
	}
	p = page()
	c := cabinOf(p, "C")
	if c.Strategy.Protect == nil || *c.Strategy.Protect != 1.5 || c.Strategy.Floor == nil || *c.Strategy.Floor != "C" || c.Strategy.Overbook == nil || *c.Strategy.Overbook != 0 {
		t.Errorf("business on the flight's page under 3 scopes: %+v (%s)", c.Strategy, c.Words)
	}
	want := []string{
		"every flight, business: protection ×1.20",
		"market " + rm.MarketKey(f.From, f.To) + ", business: nothing sold under C",
		"this flight, business: " + words,
	}
	if strings.Join(p.Sources, " | ") != strings.Join(want, " | ") {
		t.Errorf("the scopes of the flight's strategies:\n got %v\nwant %v", p.Sources, want)
	}
	if y := cabinOf(p, "Y"); !y.Strategy.Empty() {
		t.Errorf("the main cabin took a strategy for business: %+v", y.Strategy)
	}

	// A strategy of the flight with no cabin is the flight's, and the main
	// cabin has it. Its overbooking is not of business, which keeps its
	// own.
	if res := act(airline.Action{Kind: "strategy", Flight: name, Board: f.From, Overbook: ptr(0.5)}); strings.Contains(res, "now") || !strings.Contains(res, "stay as they are today. Each booking window follows it from the next midnight") {
		t.Errorf("the answer for overbooking alone says that it begins now: %q", res)
	}
	p = page()
	if p.Strategy.Overbook == nil || *p.Strategy.Overbook != 0.5 {
		t.Errorf("the flight's own strategy on its page: %+v", p.Strategy)
	}
	if y := cabinOf(p, "Y"); y.Strategy.Overbook == nil || *y.Strategy.Overbook != 0.5 || y.Words != "overbooking ×0.50" {
		t.Errorf("the main cabin under the flight's strategy: %+v (%s)", y.Strategy, y.Words)
	}
	if c := cabinOf(p, "C"); c.Strategy.Overbook == nil || *c.Strategy.Overbook != 0 {
		t.Errorf("business keeps its own overbooking: %+v", c.Strategy)
	}
	v, _ = w.RM(code, name+" "+f.From, 10)
	if rows := v.(RevDesk).Flights; len(rows) == 0 || rows[0].Strategy != "overbooking ×0.50; business: protection ×1.50, no overbooking, nothing sold under C" {
		t.Errorf("the flight's row on the desk with 2 strategies: %q", rows[0].Strategy)
	}

	// With the flight's own strategies cleared, its row has business as
	// the market and the carrier set it.
	act(airline.Action{Kind: "strategy", Flight: name, Board: f.From, Class: "C", Status: "clear"})
	act(airline.Action{Kind: "strategy", Flight: name, Board: f.From, Status: "clear"})
	v, _ = w.RM(code, name+" "+f.From, 10)
	if rows := v.(RevDesk).Flights; len(rows) == 0 || rows[0].Strategy != "business: protection ×1.20, nothing sold under C" {
		t.Errorf("the flight's row on the desk under the market's and the carrier's strategies for business: %q", rows[0].Strategy)
	}
	// A flight of the carrier with no business cabin has no strategy on
	// its row: the carrier's strategy is for a cabin that it does not
	// have.
	var plain world.Flight
	for _, x := range s.Flights[code] {
		if cab := host.Cabins(x, s.capacity); cab["C"] == 0 && cab["Y"] > 0 && (x.From != f.From || x.To != f.To) && (x.From != f.To || x.To != f.From) {
			if _, ok := s.Tenants[code].Revenue(x, s.BookingDate); ok {
				plain = x
				break
			}
		}
	}
	if plain.Number == "" {
		t.Fatalf("%s has no flight with 1 cabin in another market", code)
	}
	v, _ = w.RM(code, plain.Carrier+plain.Number+" "+plain.From, 10)
	if rows := v.(RevDesk).Flights; len(rows) == 0 || rows[0].Strategy != "" {
		t.Errorf("the row of %s%s, which has no business cabin: %+v", plain.Carrier, plain.Number, rows)
	}
}

// A strategy for 1 cabin moves the protection of that cabin's frames on
// the flight's page, and of no other cabin.
//
// One carrier's day is filled after 9 days of burn-in, so each cabin has
// a record and its frames have the seats held back for each class. The
// carrier then doubles the protection of the business cabin of 1 flight.
func TestAStrategyForOneCabinMovesThatCabinsFrames(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and fills 10 days")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s := bootManifest(t, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 9, Day: oversoldDay})
	// The clock is at 00:00 before the world sells anything: see
	// TestTheRevenueDeskFromTheLeversToTheNextWindow.
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	w := seatWorld{s}
	// held is the seats held back in each frame of a cabin, summed over
	// its classes, and the number of the cabin's classes that are closed
	// in a frame.
	held := func(p RevDeparture, cab string) (sum float64, closed int, ok bool) {
		for _, c := range p.Cabins {
			if c.Cabin != cab || !c.Learned {
				continue
			}
			for _, fr := range c.Frames {
				for k := range fr.Protect {
					sum += fr.Protect[k]
					if fr.Closed[k] {
						closed++
					}
				}
			}
			return sum, closed, true
		}
		return 0, 0, false
	}
	// A flight whose business cabin holds seats back for its higher
	// classes: the first by its name.
	var f world.Flight
	var code string
	found := false
	for c, fs := range s.Flights {
		for _, x := range fs {
			if found && x.Carrier+x.Number+x.From >= f.Carrier+f.Number+f.From {
				continue
			}
			v, ok := w.RMFlight(c, x.Carrier+x.Number, x.From)
			if !ok {
				continue
			}
			if sum, _, ok := held(v.(RevDeparture), "C"); ok && sum >= 5 {
				f, code, found = x, c, true
			}
		}
	}
	if !found {
		t.Fatal("no flight whose business cabin has a record and holds 5 seats back over its frames")
	}
	name := f.Carrier + f.Number
	page := func() RevDeparture {
		t.Helper()
		v, ok := w.RMFlight(code, name, f.From)
		if !ok {
			t.Fatal("no page for the flight")
		}
		return v.(RevDeparture)
	}
	before := page()
	frontBefore, _, _ := held(before, "C")
	mainBefore, mainClosed, ok := held(before, "Y")
	if !ok || mainBefore == 0 {
		t.Fatalf("the main cabin of %s holds %.1f seats back over its frames", name, mainBefore)
	}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "strategy", Flight: name, Board: f.From, Class: "C", Protect: ptr(2.0)}); err != nil {
		t.Fatal(err)
	}
	after := page()
	frontAfter, _, _ := held(after, "C")
	// Each figure is to a tenth of a seat, so the sum of the doubled
	// figures is the double of the sum within a tenth for each figure.
	n := 0
	for _, c := range after.Cabins {
		if c.Cabin == "C" {
			n = len(c.Frames) * len(c.Ladder)
		}
	}
	if d := frontAfter - 2*frontBefore; d < -0.1*float64(n) || d > 0.1*float64(n) || frontAfter <= frontBefore {
		t.Errorf("business of %s held %.1f seats back over its frames, and %.1f under protection ×2", name, frontBefore, frontAfter)
	}
	if got, closed, _ := held(after, "Y"); got != mainBefore || closed != mainClosed {
		t.Errorf("the main cabin of %s took the strategy for business: %.1f seats held back and %d classes closed, were %.1f and %d", name, got, closed, mainBefore, mainClosed)
	}

	// A floor for the main cabin alone closes classes in its frames, and
	// in none of business.
	var ladder []string
	for _, c := range after.Cabins {
		if c.Cabin == "Y" {
			ladder = c.Ladder
		}
	}
	if len(ladder) < 3 {
		t.Fatalf("the main cabin of %s has the ladder %v", name, ladder)
	}
	floor := ladder[1]
	_, frontClosed, _ := held(after, "C")
	if _, err := w.Act(ctx, code, airline.Action{Kind: "strategy", Flight: name, Board: f.From, Class: "Y", Floor: &floor}); err != nil {
		t.Fatal(err)
	}
	last := page()
	if _, closed, _ := held(last, "Y"); closed < rm.Frames*(len(ladder)-2) {
		t.Errorf("under a floor of %s for the main cabin, %d of its classes by frame are closed; want %d at the least", floor, closed, rm.Frames*(len(ladder)-2))
	}
	if got, closed, _ := held(last, "C"); got != frontAfter || closed != frontClosed {
		t.Errorf("business of %s took the floor of the main cabin: %.1f seats held back and %d classes closed, were %.1f and %d", name, got, closed, frontAfter, frontClosed)
	}
}
