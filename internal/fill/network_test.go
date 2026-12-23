package fill

import (
	"context"
	"math"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The carrier keeps a record of each whole trip, and the network
// programme prices the legs from it.
//
// One carrier's first 400 flights are sold for 12 busy days. Each
// passenger of a main cabin is then on 1 whole trip: the leg alone, or
// 2 legs. Day 13 is sold with the network programme, and each trip over
// 2 legs was shown a fare that is worth the 2 legs' prices together.
func TestTheNetworkProgrammePricesTheLegsFromTheTripsRecords(t *testing.T) {
	l := learn(t)
	// The last day of the 12: what each leg's main cabin booked, and
	// what the trips over the leg booked.
	onLeg := map[string]int{}
	local, connecting := 0, 0
	for _, key := range l.mem.TripKeys("UA") {
		_, hops, _ := rm.TripHops(key)
		n := 0
		for _, row := range l.mem.PeekTrip(key).Last() {
			for _, seats := range row {
				n += seats
			}
		}
		for _, h := range hops {
			onLeg[rm.FlightKey(h.Number, h.Board)] += n
		}
		if len(hops) == 1 {
			local += n
		} else {
			connecting += n
		}
	}
	if local == 0 || connecting == 0 || connecting*4 > local {
		t.Fatalf("the trips' records hold %d passengers on 1 leg and %d on 2", local, connecting)
	}
	for _, f := range l.m.Flights {
		cab := l.mem.Peek(rm.Key("UA", f.Number, f.From, "Y"))
		if cab == nil {
			continue
		}
		n := 0
		for _, row := range cab.Last() {
			for _, seats := range row {
				n += seats
			}
		}
		if got := onLeg[rm.FlightKey(f.Number, f.From)]; got != n {
			t.Errorf("UA%s from %s booked %d in its main cabin, and the whole trips over it hold %d", f.Number, f.From, n, got)
		}
	}

	// Day 13, sold for real under the records as they are, with the
	// programme.
	byLeg := map[string]world.Flight{}
	for _, f := range l.m.Flights {
		byLeg[f.Number+"/"+f.From] = f
	}
	o := l.opts(12)
	o.Dry, o.Remembered = false, true
	o.Network = func(string) bool { return true }
	type trip struct {
		a, b  world.Flight
		class string
		lead  int
	}
	var trips []trip
	var mu sync.Mutex
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range recs {
			if len(r.Segments) != 2 || r.Origin.Channel == "codeshare" {
				continue
			}
			a, b := r.Segments[0], r.Segments[1]
			if c := a.Class; c == "F" || c == "J" || c == "C" || c == "D" {
				continue
			}
			// The record was made at some minute of the day that is
			// lead days before the day of departure.
			lead := int(math.Ceil(o.Day.Sub(r.CreatedAt).Hours() / 24))
			trips = append(trips, trip{byLeg[a.FlightNum+"/"+a.Board], byLeg[b.FlightNum+"/"+b.Board], a.Class, lead})
		}
		return nil
	}
	day, err := Day(context.Background(), l.m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	prices := day.By["UA"].Network
	if prices == nil || prices.Legs != len(l.m.Flights) || prices.Trips < 400 || prices.Priced < 20 || prices.Bound[0] <= prices.Bound[rm.Frames-1] {
		t.Fatalf("the programme: %+v", prices)
	}
	if len(trips) < 500 {
		t.Fatalf("%d trips over 2 legs were sold", len(trips))
	}
	dear := 0
	for _, tr := range trips {
		frame := rm.FrameOf(tr.lead)
		x, y := prices.Bid(tr.a.Number, tr.a.From, frame), prices.Bid(tr.b.Number, tr.b.From, frame)
		shown := float64(TripFares(l.tf, "UA", tr.a, tr.b)[tr.class])
		if shown < x+y {
			t.Errorf("UA%s and UA%s in %s, %d days out: shown %.0f cents, and the 2 legs' prices are %.0f and %.0f", tr.a.Number, tr.b.Number, tr.class, tr.lead, shown, x, y)
		}
		if x+y > 0 {
			dear++
		}
	}
	if dear < 20 {
		t.Errorf("%d of %d trips over 2 legs were sold over a leg with a price: the test needs some", dear, len(trips))
	}

	// With no programme the day is the day as the records sell it, and
	// with one it is another day.
	base := l.trial(t, nil)
	off := l.trial(t, func(o *Options) { o.Network = func(string) bool { return false } })
	on := l.trial(t, func(o *Options) { o.Network = func(string) bool { return true } })
	if off.Network != nil || off.Sold != base.Sold || off.Fares != base.Fares || off.Connecting != base.Connecting {
		t.Errorf("with the programme off: %d sold for %d, %d over 2 legs; the records: %d for %d, %d", off.Sold, off.Fares, off.Connecting, base.Sold, base.Fares, base.Connecting)
	}
	if on.By["UA"].Network == nil || (on.Sold == base.Sold && on.Fares == base.Fares) {
		t.Errorf("with the programme on the day is the same: %d sold for %d", on.Sold, on.Fares)
	}
	// The prices are kept through a trial of several days: given them,
	// the fill does not work them out again, and sells the same day.
	again := l.trial(t, func(o *Options) {
		o.Network = func(string) bool { return true }
		o.Prices = func(string) *rm.Prices { return on.By["UA"].Network }
	})
	if again.Sold != on.Sold || again.Fares != on.Fares || again.By["UA"].Network != on.By["UA"].Network {
		t.Errorf("with the prices given: %d sold for %d, and with them worked out: %d for %d", again.Sold, again.Fares, on.Sold, on.Fares)
	}
}

// What the network programme earns in the booking window.
//
// One network carrier's 942 flights are sold for 30 days twice, from
// the same seeds: once with each leg sold by its own classes, and once
// with the network programme. Each world has its own records, so each
// learns under its own control. The 14 days after are then sold as
// trials, in which both meet the same travellers, and the difference in
// a day's fares is measured day by day.
//
// Measured on 23 December 2026, at the demand of an ordinary day, which
// flies 0.79 of the seats: the programme earns 0.34 per cent more, with
// a standard error of 0.02, and flies 1.5 points more of the seats full
// with 8 per cent more parties on trips over 2 legs. At 1.25 times the
// demand, which flies 0.84 full, it earns 0.82 per cent more (0.03),
// and at 1.5 times, 0.85 full, 0.92 per cent (0.03). Belobaba's lecture
// on origin-destination control (MIT OpenCourseWare 16.75J, lecture 20,
// 2006) has a chart of what displacement-adjusted virtual nesting earns
// over leg control in a simulator: read by eye, about 0.3 per cent at a
// load factor of 0.70, 0.8 at 0.78, 1.4 at 0.83 and 1.9 at 0.87.
func TestTheNetworkProgrammeEarnsMoreInTheBookingWindow(t *testing.T) {
	if testing.Short() || raceEnabled {
		t.Skip("sells 88 days of a carrier's booking windows on one goroutine")
	}
	m := usWorld(t)
	one := &world.Manifest{Carriers: m.Carriers, Airports: m.Airports}
	for _, f := range m.Flights {
		if f.Carrier == "UA" {
			one.Flights = append(one.Flights, f)
		}
	}
	tf := tariff.FromManifest(m)
	date := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	// WHOLESKY_DEMAND measures at another demand: 1.25 is a day with a
	// quarter more travellers for each flight.
	demand := 1.0
	if v := os.Getenv("WHOLESKY_DEMAND"); v != "" {
		if demand, _ = strconv.ParseFloat(v, 64); demand <= 0 {
			t.Fatalf("WHOLESKY_DEMAND is %q", v)
		}
	}
	type arm struct {
		mem *rm.Memory
		net func(string) bool
	}
	arms := []arm{{rm.New(), func(string) bool { return false }}, {rm.New(), func(string) bool { return true }}}
	opts := func(a arm, d int) Options {
		return Options{LoadFactor: 0.82, Seed: 3 + int64(d)*7919, Day: date, Tariff: tf, Base: tf.BaseFare,
			Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, 0) },
			Share:  func(world.Flight) float64 { return demand },
			RM:     a.mem, Dry: true, Workers: 1, Network: a.net}
	}
	const learning, measured = 30, 14
	for _, a := range arms {
		for d := 0; d < learning; d++ {
			if _, err := Day(context.Background(), one, opts(a, d), nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	var diffs []float64
	var base, mean float64
	var load [2]float64
	var through [2]int
	for d := learning; d < learning+measured; d++ {
		var fares [2]float64
		for i, a := range arms {
			o := opts(a, d)
			o.Trial = true
			p, err := Day(context.Background(), one, o, nil)
			if err != nil {
				t.Fatal(err)
			}
			fares[i] = float64(p.Fares)
			load[i] += float64(p.Boarded) / float64(p.Seats) / measured
			through[i] += p.Connecting
		}
		diffs = append(diffs, fares[1]-fares[0])
		base += fares[0] / measured
		mean += (fares[1] - fares[0]) / measured
	}
	var ss float64
	for _, d := range diffs {
		ss += (d - mean) * (d - mean)
	}
	se := math.Sqrt(ss/(measured-1)) / math.Sqrt(measured)
	t.Logf("at %.2f times the demand, the programme against the legs' own classes over %d days: %+.3f%% of a day's fares, with a standard error of %.3f%%; %.3f of the seats fly full against %.3f; %d parties a day on trips over 2 legs against %d",
		demand, measured, 100*mean/base, 100*se/base, load[1], load[0], through[1]/measured, through[0]/measured)
	if mean <= 2*se {
		t.Errorf("the programme earns %+.3f%% of a day's fares, with a standard error of %.3f%%: no more than the noise", 100*mean/base, 100*se/base)
	}
	if gain := mean / base; demand == 1 && (gain < 0.002 || gain > 0.02) {
		t.Errorf("the programme earns %+.2f%% more: the measured figure is 0.34%%, and the lecture's chart has 0.3%% to 1.9%%", 100*gain)
	}
}
