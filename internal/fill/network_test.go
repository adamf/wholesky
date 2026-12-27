package fill

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The carrier keeps a record of each whole trip, and the network
// programme prices the legs from it.
//
// One carrier's first 400 flights are sold for 12 busy days. Each
// passenger of each cabin is then on 1 whole trip of that cabin: the leg
// alone, or 2 legs. Day 13 is sold with the network programme, which
// each cabin has for its own trips. Each trip over 2 legs was shown a
// fare that is worth the prices of the 2 legs in the trip's cabin
// together.
func TestTheNetworkProgrammePricesTheLegsFromTheTripsRecords(t *testing.T) {
	l := learn(t)
	// The last day of the 12: what each cabin of each leg booked, and
	// what the trips of that cabin over the leg booked.
	onLeg := map[string]int{}
	local, connecting, inFront := 0, 0, 0
	for _, key := range l.mem.TripKeys("UA") {
		_, hops, _ := rm.TripHops(key)
		comp := rm.TripCabin(key)
		n := 0
		for _, row := range l.mem.PeekTrip(key).Last() {
			for _, seats := range row {
				n += seats
			}
		}
		for _, h := range hops {
			onLeg[comp+" "+rm.FlightKey(h.Number, h.Board)] += n
		}
		if len(hops) == 1 {
			local += n
		} else {
			connecting += n
		}
		if comp != cabins.Main {
			inFront += n
		}
	}
	if local == 0 || connecting == 0 || connecting*4 > local || inFront == 0 {
		t.Fatalf("the trips' records hold %d passengers on 1 leg and %d on 2, and %d in a cabin in front", local, connecting, inFront)
	}
	withFront := 0
	for _, f := range l.m.Flights {
		on := host.Cabins(f, 0)
		if _, ok := on[cabins.Business]; ok {
			withFront++
		}
		for comp := range on {
			cab := l.mem.Peek(rm.Key("UA", f.Number, f.From, comp))
			if cab == nil {
				continue
			}
			n := 0
			for _, row := range cab.Last() {
				for _, seats := range row {
					n += seats
				}
			}
			if got := onLeg[comp+" "+rm.FlightKey(f.Number, f.From)]; got != n {
				t.Errorf("UA%s from %s booked %d in cabin %s, and the whole trips of that cabin over it hold %d", f.Number, f.From, n, comp, got)
			}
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
	// Business has its own programme: over the legs that have the
	// cabin, with the trips of business that have a record.
	if front := prices.In(cabins.Business); front == nil || front.Legs != withFront || front.Trips < 20 || front == prices {
		t.Fatalf("the programme of business: %+v, and %d flights have the cabin", front, withFront)
	}
	// The programme of business reads the trips of business alone. A
	// trip of business has a forecast in the classes of business, so the
	// programme has no more products than its trips multiplied by those
	// classes. The trips of the main cabin have a forecast in more
	// classes than that.
	front, inBusiness := prices.In(cabins.Business), len(tariff.ClassesOf(cabins.Business))
	if front.Products == 0 || front.Products > inBusiness*front.Trips {
		t.Errorf("the programme of business has %d products for %d trips, and business has %d classes", front.Products, front.Trips, inBusiness)
	}
	if prices.Products <= inBusiness*prices.Trips {
		t.Errorf("the programme of the main cabin has %d products for %d trips: no more than a programme of %d classes", prices.Products, prices.Trips, inBusiness)
	}
	if len(trips) < 500 {
		t.Fatalf("%d trips over 2 legs were sold", len(trips))
	}
	dear := 0
	for _, tr := range trips {
		frame := rm.FrameOf(tr.lead)
		// The prices of the legs are those of the cabin that sells the
		// trip's class on both legs. A trip that sits in 2 cabins is
		// sold by each leg's classes, and has no such price.
		in := prices.In(cabins.For(tr.class, host.Cabins(tr.a, 0)))
		if cabins.For(tr.class, host.Cabins(tr.a, 0)) != cabins.For(tr.class, host.Cabins(tr.b, 0)) {
			continue
		}
		x, y := in.Bid(tr.a.Number, tr.a.From, frame), in.Bid(tr.b.Number, tr.b.From, frame)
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
// Measured on 23 December 2026, with travellers recaptured and bookings
// cancelled, at the demand of an ordinary day, which flies 0.79 of the
// seats: the programme earns 0.56 per cent more, with a standard error
// of 0.02, and flies 1.2 points more of the seats full with 6 per cent
// more parties on trips over 2 legs. Before those 2 mechanics it earned
// 0.34 per cent more. At 1.25 times the demand, which flies 0.85 full,
// it earns 0.78 per cent more (0.04), and at 1.5 times, 0.87 full, 1.25
// per cent (0.04). Belobaba's lecture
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
		t.Errorf("the programme earns %+.2f%% more: the measured figure is 0.56%%, and the lecture's chart has 0.3%% to 1.9%%", 100*gain)
	}
}

// The time that the network programme takes for one carrier of a world
// file. WHOLESKY_WORLD names the file and WHOLESKY_CARRIER the carrier,
// and without them the test does nothing. It sells 12 days of the
// carrier's booking windows. The programme runs from the eighth day,
// when the trips have their records.
//
// Measured on 23 December 2026 on the recorded US day of 26 November
// 2025, on an Apple M2 Max, from the eighth day to the twelfth. UA has
// 2,330 legs and 55,000 products: 0.10, 0.22, 0.27, 0.28 and 0.28
// seconds. WN has 4,222 legs and 118,000 products: 0.47, 0.72, 0.82,
// 0.82 and 0.85 seconds. With jetway 0.1.120, whose descent took a step
// of every leg in each pass, the same days took 0.13, 0.49, 1.14, 0.65
// and 1.07 seconds for UA, and 1.70, 3.54, 6.63, 3.71 and 5.37 for WN.
func TestTheNetworkProgrammesTimeOnAWorld(t *testing.T) {
	path, code := os.Getenv("WHOLESKY_WORLD"), os.Getenv("WHOLESKY_CARRIER")
	if path == "" || code == "" {
		t.Skip("WHOLESKY_WORLD and WHOLESKY_CARRIER name the world file and the carrier to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m world.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	one := &world.Manifest{Carriers: m.Carriers, Airports: m.Airports}
	for _, f := range m.Flights {
		if f.Carrier == code {
			one.Flights = append(one.Flights, f)
		}
	}
	if len(one.Flights) == 0 {
		t.Fatalf("%s has no flight of %s", path, code)
	}
	tf := tariff.FromManifest(&m)
	mem := rm.New()
	date := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	for d := 0; d < 12; d++ {
		o := Options{LoadFactor: 0.85, Seed: 3 + int64(d)*7919, Day: date, Tariff: tf, Base: tf.BaseFare,
			Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, 0) },
			RM:     mem, Dry: true, Workers: 1, Network: func(string) bool { return true }}
		started := time.Now()
		p, err := Day(context.Background(), one, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		n := p.By[code].Network
		if n == nil {
			t.Logf("day %d: %d flights sold in %v, and no trip has a record yet", d+1, len(one.Flights), time.Since(started).Round(time.Millisecond))
			continue
		}
		t.Logf("day %d: the programme priced %d legs from %d trips and %d products in %v, and found %d legs short of seats; the day was sold in %v",
			d+1, n.Legs, n.Trips, n.Products, n.Took.Round(time.Millisecond), n.Priced, time.Since(started).Round(time.Millisecond))
	}
}
