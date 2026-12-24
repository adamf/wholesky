package fill

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

func smallDay() *world.Manifest {
	fl := func(c, n, from, to string, dep, arr, seats int) world.Flight {
		return world.Flight{Carrier: c, Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: seats, Equipment: "73H"}
	}
	return &world.Manifest{Flights: []world.Flight{
		fl("WN", "0100", "BNA", "MDW", 6*60, 8*60, 174),
		fl("WN", "0200", "MDW", "DEN", 9*60+30, 12*60, 174), // connects from 0100
		fl("WN", "0300", "MDW", "BWI", 8*60+15, 10*60, 174), // too tight to connect from 0100
		fl("WN", "0400", "DEN", "BNA", 13*60, 16*60, 143),
		fl("DL", "0500", "ATL", "JFK", 7*60, 9*60+30, 160),
		fl("OO", "3991", "SFO", "SEA", 10*60, 12*60, 76),
	}}
}

// A fill puts about the load factor on every flight, connects onto legs that
// actually connect, and writes records a store can read back by flight and
// by the channel's locator; the same seed fills the same day.
func TestFillLoadsTheDay(t *testing.T) {
	ctx := context.Background()
	m := smallDay()
	m.Flights[5].Marketing, m.Flights[5].MarketingNumber = "DL", "3991"
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	stores := map[string]*store.Mem{}
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		st, ok := stores[carrier]
		if !ok {
			st = store.NewMem()
			stores[carrier] = st
		}
		return st.LoadPNRs(ctx, recs, "fill")
	}
	plan, err := Day(ctx, m, Options{LoadFactor: 0.85, Seed: 7, Day: day, Tariff: tariff.FromManifest(m)}, sink)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Carriers != 3 || plan.Flights != 6 || plan.Records == 0 {
		t.Fatalf("plan: %+v", plan)
	}
	// Seats per flight near the target, never over the aircraft.
	for _, f := range m.Flights {
		recs, err := stores[f.Carrier].FindPNRsByFlight(ctx, f.Carrier+f.Number, "26NOV", 10000)
		if err != nil {
			t.Fatal(err)
		}
		seats := 0
		for _, r := range recs {
			for _, sg := range r.Segments {
				if sg.FlightNum == f.Number && sg.Board == f.From {
					seats += sg.Seats
				}
			}
		}
		lf := float64(seats) / float64(f.Seats)
		if lf < 0.55 || lf > 0.98 {
			t.Errorf("%s%s %s: %d of %d seats (%.2f) is not a holiday load", f.Carrier, f.Number, f.From, seats, f.Seats, lf)
		}
	}
	// Connections ride legs that connect: 0100 into MDW then 0200 out, never 0300.
	conn, bad := 0, 0
	all, _ := stores["WN"].FindPNRsByFlight(ctx, "WN0100", "26NOV", 10000)
	for _, r := range all {
		if len(r.Segments) == 2 {
			conn++
			if r.Segments[1].FlightNum != "0200" {
				bad++
			}
		}
	}
	if conn == 0 || bad > 0 {
		t.Errorf("connections off WN0100: %d, of which %d onto a leg that does not connect", conn, bad)
	}
	// A record reads as one: names, class, ticket per name, a channel locator,
	// a price with the fare basis on the segment and the value on the coupons.
	r := all[0]
	if len(r.Tickets) != len(r.Passengers) || r.Status != pnr.StatusTicketed || r.Segments[0].WireDate != "26NOV" {
		t.Errorf("record shape: %+v", r)
	}
	if r.Pricing == nil || r.Pricing.Total <= 0 || r.Segments[0].FareBasis == "" || r.Tickets[0].Coupons[0].Amount == "" {
		t.Errorf("record not priced: pricing=%+v basis=%q coupon=%+v", r.Pricing, r.Segments[0].FareBasis, r.Tickets[0].Coupons[0])
	}
	bases := map[string]int{}
	for _, x := range all {
		if x.Pricing != nil {
			bases[x.Pricing.Passengers[0].Bases[0]]++
		}
	}
	if len(bases) < 3 {
		t.Errorf("bookings weeks out should spread across the fare ladder: %v", bases)
	}
	channelled := 0
	for _, r := range all {
		if len(r.Locators) == 1 {
			channelled++
			if got, err := stores["WN"].FindPNRByExternalLocator(ctx, r.Locators[0].Owner, r.Locators[0].Value); err != nil || got.RecordLocator != r.RecordLocator {
				t.Errorf("channel locator %v does not find its record: %v", r.Locators[0], err)
			}
		}
	}
	if channelled == 0 || channelled == len(all) {
		t.Errorf("%d of %d records sold through a channel; expected a mix", channelled, len(all))
	}
	// A codeshare leg is sold under the marketing carrier's code: Delta
	// holds the booking the passenger made, under DL3991 operated by OO,
	// and SkyWest holds the record the interline sell created, pointing
	// back at Delta's locator. The few sold by SkyWest itself stay SkyWest's.
	oo, _ := stores["OO"].FindPNRsByFlight(ctx, "OO3991", "26NOV", 10000)
	dl, _ := stores["DL"].FindPNRsByFlight(ctx, "DL3991", "26NOV", 10000)
	if len(oo) == 0 || len(dl) == 0 || len(dl) > len(oo) || plan.Marketed != len(dl) {
		t.Fatalf("codeshare records: %d at the operator, %d at the marketing carrier, plan says %d marketed", len(oo), len(dl), plan.Marketed)
	}
	// The tickets are Delta's. SkyWest's copy has each as Delta advised
	// it: the same number, for the same passenger, with Delta named as
	// the carrier to tell what becomes of the coupon. A booking that
	// SkyWest sold itself has SkyWest's own tickets, which nobody advised.
	viaDL := 0
	for _, r := range oo {
		sold := false
		for _, l := range r.Locators {
			if l.Owner == "DL" {
				viaDL++
				sold = true
				got, err := stores["DL"].GetPNR(ctx, l.Value)
				if err != nil || got.Passengers[0].Surname != r.Passengers[0].Surname {
					t.Fatalf("the operator's record should point at the marketing carrier's: %v %v", l, err)
				}
				if len(r.Tickets) == 0 || len(r.Tickets) != len(got.Tickets) {
					t.Fatalf("%s has %d tickets at the operator and %d at the marketing carrier", r.RecordLocator, len(r.Tickets), len(got.Tickets))
				}
				for i, tk := range r.Tickets {
					theirs := got.Tickets[i]
					if tk.Number != theirs.Number || tk.PaxRef != theirs.PaxRef || tk.AdvisedBy != "DL" || theirs.AdvisedBy != "" ||
						len(tk.Coupons) != 1 || tk.Coupons[0].SegmentRef != r.Segments[0].Ref {
						t.Fatalf("the operator's copy has the ticket %+v, and Delta's is %+v\nwant Delta's number for the same passenger, advised by DL", tk, theirs)
					}
				}
			}
		}
		if !sold {
			for _, tk := range r.Tickets {
				if tk.AdvisedBy != "" {
					t.Fatalf("a ticket that SkyWest sold itself is advised by %q", tk.AdvisedBy)
				}
			}
		}
	}
	if viaDL != len(dl) || viaDL == len(oo) {
		t.Errorf("%d of %d operator records were sold by Delta; expected most but not all", viaDL, len(oo))
	}
	for _, r := range dl {
		sg := r.Segments[0]
		if sg.Carrier != "DL" || sg.FlightNum != "3991" || sg.OperatingCarrier != "OO" || len(r.Remarks) == 0 {
			t.Errorf("the marketing carrier's segment should be DL3991 operated by OO: %+v", sg)
			break
		}
	}
	// Deterministic: fill again, same locators in the same order.
	var first, second []string
	collect := func(out *[]string) Sink {
		return func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			for _, r := range recs {
				*out = append(*out, carrier+":"+r.RecordLocator)
			}
			return nil
		}
	}
	if _, err := Day(ctx, m, Options{LoadFactor: 0.85, Seed: 7, Day: day}, collect(&first)); err != nil {
		t.Fatal(err)
	}
	if _, err := Day(ctx, m, Options{LoadFactor: 0.85, Seed: 7, Day: day}, collect(&second)); err != nil {
		t.Fatal(err)
	}
	if len(first) != len(second) || first[3] != second[3] || first[len(first)-1] != second[len(second)-1] {
		t.Errorf("the same seed should fill the same day: %d vs %d records", len(first), len(second))
	}
}

// One party in a few thousand travels with a cello, and the cello has a
// seat: a name of its own on the record, the CBBG request that tells the
// airport what is in it, and a seat counted against the aircraft like any
// other. Asked for on LinkedIn, and yes, it does.
func TestACelloGetsASeat(t *testing.T) {
	ctx := context.Background()
	m := smallDay()
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	var withCello []*pnr.PNR
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		for _, r := range recs {
			for _, p := range r.Passengers {
				if p.Given == "CBBG" {
					withCello = append(withCello, r)
				}
			}
		}
		return nil
	}
	if _, err := Day(ctx, m, Options{LoadFactor: 0.8, Seed: 11, Day: day, Cellos: 0.5}, sink); err != nil {
		t.Fatal(err)
	}
	if len(withCello) == 0 {
		t.Fatal("half the parties were told to bring a cello and none did")
	}
	r := withCello[0]
	cbbg := 0
	for _, s := range r.SSRs {
		if s.Code == "CBBG" && s.Text == "CELLO" {
			cbbg++
		}
	}
	if cbbg != 1 {
		t.Errorf("a cello wants exactly one CBBG: %+v", r.SSRs)
	}
	seated := 0
	for _, p := range r.Passengers {
		if !p.Infant {
			seated++
		}
	}
	if r.Segments[0].Seats != seated || seated < 2 {
		t.Errorf("the cello's seat should be counted: %d seats for %d seated names", r.Segments[0].Seats, seated)
	}
	if len(r.Tickets) != len(r.Passengers) {
		t.Errorf("the cello is ticketed like everyone else: %d tickets, %d names", len(r.Tickets), len(r.Passengers))
	}
}

// A connection sold in advance makes the station's minimum connecting
// time. WN0100 lands at MDW and two flights leave there afterwards: with
// the station at 45 minutes the filler connects onto the first, and with
// the station at three hours it connects onto nothing that leaves sooner.
func TestFillConnectsOnTheStationsTime(t *testing.T) {
	ctx := context.Background()
	m := smallDay()
	var in world.Flight
	for _, f := range m.Flights {
		if f.Carrier == "WN" && f.Number == "0100" {
			in = f
		}
	}
	gaps := func(connect int) (n, shortest int) {
		shortest = 1 << 30
		dep := map[string]int{}
		for _, f := range m.Flights {
			dep[f.Carrier+f.Number] = f.DepMin
		}
		sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			for _, r := range recs {
				if len(r.Segments) == 2 && r.Segments[0].Carrier+r.Segments[0].FlightNum == "WN0100" {
					n++
					if gap := dep[r.Segments[1].Carrier+r.Segments[1].FlightNum] - in.ArrMin; gap < shortest {
						shortest = gap
					}
				}
			}
			return nil
		}
		opts := Options{LoadFactor: 0.85, Seed: 7, Day: time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC), Connecting: 0.6,
			Connect: func(a, b world.Flight) int { return connect }}
		if _, err := Day(ctx, m, opts, sink); err != nil {
			t.Fatal(err)
		}
		return n, shortest
	}
	n, shortest := gaps(45)
	if n == 0 || shortest < 45 {
		t.Fatalf("at 45 minutes: %d connections, the shortest %d minutes", n, shortest)
	}
	if long, least := gaps(shortest + 30); long > 0 && least < shortest+30 {
		t.Errorf("with the station at %d minutes a passenger was connected in %d", shortest+30, least)
	}
	if none, _ := gaps(400); none != 0 {
		t.Errorf("no connection is longer than five hours, and %d were sold at a minimum of 400 minutes", none)
	}
}
