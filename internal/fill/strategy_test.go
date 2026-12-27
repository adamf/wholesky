package fill

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

func ptr[T any](v T) *T { return &v }

// An analyst's strategy sells the booking window another way, and a
// trial of it leaves the carrier's records as they were.
//
// One carrier's first 400 flights are sold for 12 busy days, so that
// each has its record. Day 13 is then sold as a trial 8 ways, from the
// same seed.
func TestAnAnalystsStrategySellsTheWindowAnotherWay(t *testing.T) {
	m := usWorld(t)
	one := &world.Manifest{Carriers: m.Carriers, Airports: m.Airports}
	for _, f := range m.Flights {
		if f.Carrier == "UA" && len(one.Flights) < 400 {
			one.Flights = append(one.Flights, f)
		}
	}
	tf := tariff.FromManifest(m)
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	mem := rm.New()
	opts := func(d int) Options {
		return Options{LoadFactor: 0.82, Seed: 3 + int64(d)*7919, Day: day, Tariff: tf, Base: tf.BaseFare,
			Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, 0) },
			Share:  func(world.Flight) float64 { return 1.25 }, RM: mem, Dry: true}
	}
	for d := 0; d < 12; d++ {
		if _, err := Day(context.Background(), one, opts(d), nil); err != nil {
			t.Fatal(err)
		}
	}
	// What the records hold before any trial.
	type state struct{ departures, limit int }
	before := map[string]state{}
	for _, f := range one.Flights {
		key := rm.Key(f.Carrier, f.Number, f.From, "Y")
		if c := mem.Peek(key); c != nil {
			before[key] = state{c.Departures(), c.Limit(host.Cabins(f, 0)["Y"])}
		}
	}
	if len(before) < 300 {
		t.Fatalf("%d cabins have a record after 12 days", len(before))
	}
	type flown struct {
		Plan
		each map[string]Result
	}
	var never func(string) bool
	trial := func(st func(world.Flight) rm.Strategy) flown {
		o := opts(12)
		o.Trial, o.Strategy, o.Overbooks = true, st, never
		out := flown{each: map[string]Result{}}
		var mu sync.Mutex
		o.Each = func(f world.Flight, r Result) {
			mu.Lock()
			out.each[f.Number+"/"+f.From] = r
			mu.Unlock()
		}
		p, err := Day(context.Background(), one, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		out.Plan = p
		return out
	}
	all := func(s rm.Strategy) func(world.Flight) rm.Strategy {
		return func(world.Flight) rm.Strategy { return s }
	}
	yield := func(p flown) float64 { return float64(p.Fares) / float64(p.Sold) }
	base := trial(nil)
	if base.Sold == 0 || base.Over == 0 || base.Denied == 0 {
		t.Fatalf("the day as the records sell it: %d sold, %d over the seats, %d denied; the test needs all 3", base.Sold, base.Over, base.Denied)
	}

	// The same trial again is the same day, and the records are as they
	// were: no departure added, no limit changed.
	again := trial(all(rm.Strategy{}))
	if !reflect.DeepEqual(base.Plan, again.Plan) {
		t.Errorf("2 trials of one day differ: %d sold and %d sold", base.Sold, again.Sold)
	}
	check := func(when string) {
		over := 0
		for _, f := range one.Flights {
			key, seats := rm.Key(f.Carrier, f.Number, f.From, "Y"), host.Cabins(f, 0)["Y"]
			was, ok := before[key]
			if !ok {
				continue
			}
			c := mem.Peek(key)
			if now := (state{c.Departures(), c.Limit(seats)}); now != was {
				t.Fatalf("%s, the record of %s holds %+v and held %+v", when, key, now, was)
			}
			if was.limit > seats {
				over++
			}
		}
		if over == 0 {
			t.Fatalf("%s: no cabin's record holds a limit over its seats, so a trial that changed one would not show", when)
		}
	}
	check("after 2 trials")

	// Each flight's result adds up to the day's.
	var booked, boarded, denied, noShows, spoiled int
	var fares int64
	for _, r := range base.each {
		booked, boarded, denied, noShows, spoiled = booked+r.Booked, boarded+r.Boarded, denied+r.Denied, noShows+r.NoShows, spoiled+r.Spoiled
		fares += r.Fares
	}
	if len(base.each) != len(one.Flights) || booked != base.Sold || boarded != base.Boarded || denied != base.Denied || noShows != base.NoShows || spoiled != base.Spoiled {
		t.Errorf("%d flights' results: %d booked, %d boarded, %d denied, %d no-shows, %d spoiled; the day: %d, %d, %d, %d, %d",
			len(base.each), booked, boarded, denied, noShows, spoiled, base.Sold, base.Boarded, base.Denied, base.NoShows, base.Spoiled)
	}
	// A fare over 2 legs is split between them to the cent, so the legs'
	// fares are within a cent a flight of the day's.
	if d := fares - base.Fares; d > int64(len(one.Flights)) || d < -int64(len(one.Flights)) {
		t.Errorf("the flights' fares are %d cents and the day's %d", fares, base.Fares)
	}

	// No overbooking: no cabin holds more than its seats, nobody is
	// denied boarding, and fewer fly.
	none := trial(all(rm.Strategy{Overbook: ptr(0.0)}))
	if none.Over != 0 || none.Denied != 0 || none.Boarded >= base.Boarded {
		t.Errorf("with no overbooking: %d over the seats, %d denied, %d boarded against %d", none.Over, none.Denied, none.Boarded, base.Boarded)
	}
	// Twice the overbooking: more bookings over the seats, more denied.
	twice := trial(all(rm.Strategy{Overbook: ptr(2.0)}))
	if twice.Over <= base.Over || twice.Denied <= base.Denied {
		t.Errorf("with twice the overbooking: %d over the seats against %d, %d denied against %d", twice.Over, base.Over, twice.Denied, base.Denied)
	}

	// A carrier that does not overbook does when its analyst says so.
	never = func(string) bool { return false }
	if plain, told := trial(nil), trial(all(rm.Strategy{Overbook: ptr(1.0)})); plain.Over != 0 || told.Over != base.Over {
		t.Errorf("a carrier that does not overbook: %d over the seats, and %d when its analyst says to, where the records set %d", plain.Over, told.Over, base.Over)
	}
	never = nil

	// Nothing held back: more seats sold, at a lower fare each. Twice as
	// much held back: fewer sold, at a higher fare each.
	open, tight := trial(all(rm.Strategy{Protect: ptr(0.0)})), trial(all(rm.Strategy{Protect: ptr(2.0)}))
	if open.Sold <= base.Sold || yield(open) >= yield(base) {
		t.Errorf("with nothing held back: %d sold against %d, %.0f a seat against %.0f", open.Sold, base.Sold, yield(open), yield(base))
	}
	if tight.Sold >= base.Sold || yield(tight) <= yield(base) {
		t.Errorf("with twice as much held back: %d sold against %d, %.0f a seat against %.0f", tight.Sold, base.Sold, yield(tight), yield(base))
	}

	// A floor of M: no class under M sells a seat. M is a class of the
	// main cabin, and the floor closes the classes of that cabin. The 3
	// classes of premium economy are of another cabin, and are at the end
	// of the tariff's list: the check is of the main cabin's classes.
	ladder := tariff.ClassesOf(cabins.Main)
	under := func(class string) bool { return (rm.Strategy{Floor: ptr("M")}).Below(class, ladder) }
	floor := trial(all(rm.Strategy{Floor: ptr("M")}))
	lowBase := 0
	for class, n := range base.Classes {
		if under(class) {
			lowBase += n
		}
	}
	for class, n := range floor.Classes {
		if under(class) && n > 0 {
			t.Errorf("under a floor of M, %d seats sold in %s", n, class)
		}
	}
	if lowBase == 0 || yield(floor) <= yield(base) {
		t.Errorf("the records sell %d seats under M; with a floor of M a seat earns %.0f against %.0f", lowBase, yield(floor), yield(base))
	}

	// A strategy for 1 market is for its flights alone.
	mk := rm.MarketKey(one.Flights[0].From, one.Flights[0].To)
	market := trial(func(f world.Flight) rm.Strategy {
		if rm.MarketKey(f.From, f.To) == mk {
			return rm.Strategy{Floor: ptr("M")}
		}
		return rm.Strategy{}
	})
	in, out := 0, 0
	for _, f := range one.Flights {
		for class, n := range market.each[f.Number+"/"+f.From].Classes {
			if !under(class) {
				continue
			}
			if rm.MarketKey(f.From, f.To) == mk {
				in += n
			} else {
				out += n
			}
		}
	}
	if in != 0 || out == 0 {
		t.Errorf("a floor of M on %s: %d seats under M sold in the market and %d outside it", mk, in, out)
	}
	// Both trials met the same travellers: a flight outside the market
	// did the same in both, but for the few that share a connecting
	// passenger with it. On one stream of draws for the whole carrier,
	// the first seat sold another way changed every later flight.
	same, other := 0, 0
	for _, f := range one.Flights {
		if rm.MarketKey(f.From, f.To) == mk {
			continue
		}
		other++
		if reflect.DeepEqual(base.each[f.Number+"/"+f.From], market.each[f.Number+"/"+f.From]) {
			same++
		}
	}
	if other < 300 || same*10 < other*9 {
		t.Errorf("%d of the %d flights outside %s did the same in both trials; want 9 in 10", same, other, mk)
	}
	check("after every trial")

	// A day that counts is sold under the strategy, and the limit it set
	// is the one the day's own selling reads.
	o := opts(12)
	o.Strategy = all(rm.Strategy{Overbook: ptr(0.0)})
	counted, err := Day(context.Background(), one, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	if counted.Over != 0 {
		t.Errorf("a day that counts, with no overbooking: %d over the seats", counted.Over)
	}
	for _, f := range one.Flights {
		key := rm.Key(f.Carrier, f.Number, f.From, "Y")
		c := mem.Peek(key)
		seats := host.Cabins(f, 0)["Y"]
		if c == nil || seats == 0 {
			continue
		}
		if c.Departures() != before[key].departures+1 {
			t.Fatalf("%s holds %d departures after the day that counts, and held %d", key, c.Departures(), before[key].departures)
		}
		if got := c.Limit(seats); got != seats {
			t.Fatalf("%s may hold %d bookings in %d seats after a day sold with no overbooking", key, got, seats)
		}
		if c.Last() == nil {
			t.Fatalf("%s kept no booking curve of its last departure", key)
		}
	}
}
