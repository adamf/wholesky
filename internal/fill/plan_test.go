package fill

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// learned is one carrier's first 400 flights with a record of 12 busy
// days each, and how the day after is sold.
type learned struct {
	m    *world.Manifest
	tf   *tariff.Synthetic
	mem  *rm.Memory
	opts func(d int) Options
}

func learn(t *testing.T) *learned {
	t.Helper()
	m := usWorld(t)
	one := &world.Manifest{Carriers: m.Carriers, Airports: m.Airports}
	for _, f := range m.Flights {
		if f.Carrier == "UA" && len(one.Flights) < 400 {
			one.Flights = append(one.Flights, f)
		}
	}
	l := &learned{m: one, tf: tariff.FromManifest(m), mem: rm.New()}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	l.opts = func(d int) Options {
		return Options{LoadFactor: 0.82, Seed: 3 + int64(d)*7919, Day: day, Tariff: l.tf, Base: l.tf.BaseFare,
			Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, 0) },
			Share:  func(world.Flight) float64 { return 1.25 }, RM: l.mem, Dry: true}
	}
	for d := 0; d < 12; d++ {
		if _, err := Day(context.Background(), one, l.opts(d), nil); err != nil {
			t.Fatal(err)
		}
	}
	return l
}

// sold is what a trial of day 13 did, in all and by flight.
type soldDay struct {
	Plan
	each map[string]Result
}

func (l *learned) trial(t *testing.T, change func(o *Options)) soldDay {
	t.Helper()
	o := l.opts(12)
	o.Trial = true
	if change != nil {
		change(&o)
	}
	out := soldDay{each: map[string]Result{}}
	var mu sync.Mutex
	o.Each = func(f world.Flight, r Result) {
		mu.Lock()
		out.each[f.Number+"/"+f.From] = r
		mu.Unlock()
	}
	p, err := Day(context.Background(), l.m, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	out.Plan = p
	return out
}

// under is the passengers of a flight in a class and in every class
// below it.
func under(r Result, class string) int {
	n := 0
	seen := false
	for _, c := range tariff.Ladder() {
		if seen = seen || c == class; seen {
			n += r.Classes[c]
		}
	}
	return n
}

// The rules of an analyst's own plan sell the booking window their way.
//
// One carrier's first 400 flights are sold for 12 busy days, so that
// each has its record. Day 13 is then sold as a trial under one plan
// after another, from the same seed.
func TestAnAnalystsRulesSellTheWindowTheirWay(t *testing.T) {
	l := learn(t)
	p := func(v int) *int { return &v }
	rules := func(plan *rm.Plan) func(o *Options) {
		plan.Prepare()
		return func(o *Options) {
			o.Rules = func(f world.Flight) *rm.Selling { return plan.Selling(f.Number, f.From, f.To) }
		}
	}
	base := l.trial(t, nil)
	if base.Sold == 0 || base.Network != nil {
		t.Fatalf("the day as the records sell it: %d sold", base.Sold)
	}
	// A plan with no rule for any flight changes nothing.
	if same := l.trial(t, rules(&rm.Plan{})); !reflect.DeepEqual(same.Plan, base.Plan) {
		t.Errorf("a plan with no rules sold %d and the records %d", same.Sold, base.Sold)
	}

	// A floor of B until 8 days out. K, L, V, S and N need 14 days or
	// more of advance purchase, so they can be bought only in the time
	// frames that the floor covers, and sell nothing. M, H and Q can be
	// bought after it ends.
	floor := l.trial(t, rules(&rm.Plan{Rules: []rm.Rule{{DaysTo: p(8), Floor: ptr("B")}}}))
	for _, class := range []string{"K", "L", "V", "S", "N"} {
		if base.Classes[class] == 0 {
			t.Fatalf("the records sell nothing in %s, so a floor would not show", class)
		}
		if n := floor.Classes[class]; n != 0 {
			t.Errorf("under a floor of B until 8 days out, %d seats sold in %s, which needs 14 days of advance purchase", n, class)
		}
	}
	if late := floor.Classes["M"] + floor.Classes["H"] + floor.Classes["Q"]; late == 0 {
		t.Error("after the floor ended, nothing sold in M, H or Q")
	}

	// A flight that the records fill, with room for a rule to show.
	var f world.Flight
	for _, g := range l.m.Flights {
		r := base.each[g.Number+"/"+g.From]
		if len(host.Cabins(g, 0)) == 1 && r.Limit > r.Seats && r.Booked > r.Seats-10 && under(r, "Q") > 20 && r.Classes["Y"]+r.Classes["B"] > 0 {
			f = g
			break
		}
	}
	if f.Number == "" {
		t.Fatal("no flight with 1 cabin that is full, overbooked and has 20 passengers in Q and below")
	}
	key := f.Number + "/" + f.From
	was := base.each[key]
	flight := func(r rm.Rule) Result {
		r.Flight, r.Board = f.Carrier+f.Number, f.From
		return l.trial(t, rules(&rm.Plan{Rules: []rm.Rule{r}})).each[key]
	}

	// Q and the classes below it may hold 7 bookings on the flight.
	if got := flight(rm.Rule{Limits: map[string]int{"Q": 7}}); under(got, "Q") > 7 || under(got, "Q") == 0 {
		t.Errorf("with Q held to 7 bookings, %d are in Q and below; the records sold %d there", under(got, "Q"), under(was, "Q"))
	}
	// M may hold none: nothing is sold in M or below it.
	if got := flight(rm.Rule{Limits: map[string]int{"M": 0}}); under(got, "M") != 0 || got.Booked == 0 {
		t.Errorf("with M held to 0, %d are in M and below, and %d are booked in all", under(got, "M"), got.Booked)
	}
	// The limit is in force from 21 days out: the bookings before that
	// are not held to it, and the class takes no more after it.
	if got := flight(rm.Rule{DaysFrom: p(21), Limits: map[string]int{"Q": 7}}); under(got, "Q") <= 7 || under(got, "Q") >= under(was, "Q") {
		t.Errorf("with Q held to 7 bookings from 21 days out, %d are in Q and below; the records sold %d there", under(got, "Q"), under(was, "Q"))
	}

	// The cabin may take 20 bookings fewer than its seats, or 10 more.
	if got := flight(rm.Rule{CabinLimit: p(was.Seats - 20)}); got.Limit != was.Seats-20 || got.Booked > was.Seats-20 || got.Booked < was.Seats-30 {
		t.Errorf("with the cabin held to %d bookings it may take %d and holds %d", was.Seats-20, got.Limit, got.Booked)
	}
	if got := flight(rm.Rule{CabinLimit: p(was.Seats + 10)}); got.Limit != was.Seats+10 {
		t.Errorf("with the cabin at %d bookings it may take %d", was.Seats+10, got.Limit)
	}
	// No rule is believed past a fifth over the seats.
	if got, most := flight(rm.Rule{CabinLimit: p(was.Seats * 2)}), was.Seats+was.Seats/5; got.Limit != most {
		t.Errorf("with the cabin at twice its %d seats it may take %d, want %d", was.Seats, got.Limit, most)
	}

	// A forecast of no demand in any class holds no seat back for a
	// higher fare, which is what a protection of 0 does: the 2 days are
	// the same day.
	none := l.trial(t, rules(&rm.Plan{Rules: []rm.Rule{{Demand: map[string]float64{"*": 0}}}}))
	open := l.trial(t, func(o *Options) {
		o.Strategy = func(world.Flight) rm.Strategy { return rm.Strategy{Protect: ptr(0.0)} }
	})
	if !reflect.DeepEqual(none.Plan, open.Plan) || none.Sold == base.Sold {
		t.Errorf("with no demand forecast %d sold for %d, and with no protection %d for %d; the records sold %d", none.Sold, none.Fares, open.Sold, open.Fares, base.Sold)
	}
	// Twice the demand in every class holds more back: fewer seats are
	// sold, at a higher fare each.
	twice := l.trial(t, rules(&rm.Plan{Rules: []rm.Rule{{Demand: map[string]float64{"*": 2}}}}))
	if twice.Sold >= base.Sold || float64(twice.Fares)/float64(twice.Sold) <= float64(base.Fares)/float64(base.Sold) {
		t.Errorf("with twice the demand forecast %d sold for %d; the records sold %d for %d", twice.Sold, twice.Fares, base.Sold, base.Fares)
	}

	// Another forecaster for the trial alone is the day that the carrier
	// would sell if it read its records that way, and the carrier's own
	// forecaster is as it was.
	asked := l.trial(t, func(o *Options) {
		o.Forecaster = func(string) (inventory.Method, bool) { return inventory.SalesAsDemand, true }
	})
	l.mem.SetMethod("UA", inventory.SalesAsDemand)
	set := l.trial(t, nil)
	l.mem.SetMethod("UA", inventory.FareAdjusted)
	if !reflect.DeepEqual(asked.Plan, set.Plan) || asked.Sold == base.Sold {
		t.Errorf("read as sales for the trial alone %d sold, with the carrier's forecaster set so %d, and by the records %d", asked.Sold, set.Sold, base.Sold)
	}
	if again := l.trial(t, nil); !reflect.DeepEqual(again.Plan, base.Plan) {
		t.Errorf("after the trials the day as the records sell it is %d sold, and was %d", again.Sold, base.Sold)
	}
}

// An analyst's price of a seat: nothing is sold on a leg for less, and
// a trip over 2 legs is sold for no less than the 2 prices together.
func TestNothingIsSoldUnderTheAnalystsPriceOfASeat(t *testing.T) {
	l := learn(t)
	const price = 15000 // cents
	// The day is sold for real, to see each record's fare, under the
	// records as they are: nothing is added to them.
	byLeg := map[string]world.Flight{}
	for _, f := range l.m.Flights {
		byLeg[f.Number+"/"+f.From] = f
	}
	// asked is the fare that a trip over 2 legs is shown at: the
	// carrier's through fare for its class.
	asked := func(r *pnr.PNR) int64 {
		a, b := r.Segments[0], r.Segments[1]
		return TripFares(l.tf, a.Carrier, byLeg[a.FlightNum+"/"+a.Board], byLeg[b.FlightNum+"/"+b.Board])[a.Class]
	}
	fares := func(plan *rm.Plan) (local, through []int64) {
		o := l.opts(12)
		o.Dry, o.Remembered = false, true
		if plan != nil {
			plan.Prepare()
			o.Rules = func(f world.Flight) *rm.Selling { return plan.Selling(f.Number, f.From, f.To) }
		}
		var mu sync.Mutex
		sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			mu.Lock()
			defer mu.Unlock()
			for _, r := range recs {
				if r.Pricing == nil || len(r.Pricing.Passengers) == 0 || r.Origin.Channel == "codeshare" {
					continue
				}
				// The main cabin's classes.
				if c := r.Segments[0].Class; c == "F" || c == "J" || c == "C" || c == "D" {
					continue
				}
				// What an adult of the party pays: a child pays less.
				each := int64(-1)
				for _, pp := range r.Pricing.Passengers {
					if pp.Type == "ADT" {
						each = pp.Base
						break
					}
				}
				if each < 0 {
					continue
				}
				// A trip over 2 legs is taken at the fare it was shown at:
				// the carrier's through fare for its class. The record of
				// a trip that the through fare's routing does not allow is
				// priced at the 2 local fares, which is more.
				if len(r.Segments) == 1 {
					local = append(local, each)
				} else if shown := asked(r); shown > 0 {
					through = append(through, shown)
				}
			}
			return nil
		}
		if _, err := Day(context.Background(), l.m, o, sink); err != nil {
			t.Fatal(err)
		}
		return local, through
	}
	count := func(list []int64, under int64) int {
		n := 0
		for _, v := range list {
			if v < under {
				n++
			}
		}
		return n
	}
	local, through := fares(nil)
	if count(local, price) == 0 || count(through, 2*price) == 0 || len(through) < 100 {
		t.Fatalf("the records sell %d of %d trips over 1 leg under the price and %d of %d over 2 legs under twice it: the test needs some of each", count(local, price), len(local), count(through, 2*price), len(through))
	}
	p := int64(price)
	local, through = fares(&rm.Plan{Rules: []rm.Rule{{BidPrice: &p}}})
	if n := count(local, price); n != 0 || len(local) == 0 {
		t.Errorf("with a seat priced at %d cents, %d of %d trips over 1 leg were sold for less", price, n, len(local))
	}
	if n := count(through, 2*price); n != 0 || len(through) == 0 {
		t.Errorf("with a seat priced at %d cents, %d of %d trips over 2 legs were sold for less than the 2 prices together", price, n, len(through))
	}
}
