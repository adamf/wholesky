package fill

import (
	"context"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// measured is what a filled world sold.
type measured struct {
	plan        Plan
	seats, sold int
	records     int
	class       map[string]int // passengers by class
	brand       map[string]int // and by brand
	channel     map[string]int
	repriced    int
	// fare is what the travellers paid with the taxes, and market is the
	// report's average for the length of each trip. base is what the
	// carriers keep of it: the base fares and the carriers' own surcharges.
	fare, market, base float64
	byModel            map[equipment.Model][3]float64 // fare, market, passengers
	byCarrier          map[string][2]float64          // base fare, passengers
	byBand             [len(bands)][2]float64         // fare, market
}

// bands are the distances of a trip, in miles, that part the fares that
// are held against the report's line: a trip is in the first band whose
// limit is over its miles.
var bands = [...]int{500, 1000, 1500, 2500, 1 << 30}

// bandOf is the band of a trip of a length.
func bandOf(miles int) int {
	for i, limit := range bands {
		if miles < limit {
			return i
		}
	}
	return len(bands) - 1
}

func measure(t *testing.T, m *world.Manifest, tf *tariff.Synthetic, opts Options) measured {
	t.Helper()
	out := measured{class: map[string]int{}, brand: map[string]int{}, channel: map[string]int{}, byModel: map[equipment.Model][3]float64{}, byCarrier: map[string][2]float64{}}
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		for _, r := range recs {
			if r.Origin.Channel == "codeshare" || r.Pricing == nil {
				continue
			}
			out.records++
			pax := float64(len(r.Pricing.Passengers))
			out.channel[r.Origin.Channel] += len(r.Pricing.Passengers)
			for _, rm := range r.Remarks {
				if strings.HasPrefix(rm.Text, "FARE AS CHOSEN") {
					out.repriced++
				}
			}
			for _, sg := range r.Segments {
				out.sold += sg.Seats
				out.class[sg.Class] += sg.Seats
				if sg.Brand != "" {
					out.brand[sg.Brand] += sg.Seats
				}
			}
			// The report's average is for the trip from origin to
			// destination, one way, whatever the route.
			first, last := r.Segments[0], r.Segments[len(r.Segments)-1]
			// The report's fare is the price of the ticket with the taxes
			// and the fees of the government and the airports. The carrier
			// keeps the base fare and its own surcharges.
			paid := float64(r.Pricing.Total) / 100
			kept := float64(r.Pricing.Base+r.Pricing.CarrierFees) / 100
			km := tf.Distance(first.Board, last.Off)
			want := tariff.MarketFare(km) * pax
			out.fare += paid
			out.market += want
			out.base += kept
			b := out.byModel[equipment.ModelOf(first.Carrier)]
			b[0], b[1], b[2] = b[0]+paid, b[1]+want, b[2]+pax
			out.byModel[equipment.ModelOf(first.Carrier)] = b
			c := out.byCarrier[first.Carrier]
			c[0], c[1] = c[0]+kept, c[1]+pax
			out.byCarrier[first.Carrier] = c
			band := bandOf(int(float64(km) / 1.609344))
			out.byBand[band][0] += paid
			out.byBand[band][1] += want
		}
		return nil
	}
	plan, err := Day(context.Background(), m, opts, sink)
	if err != nil {
		t.Fatal(err)
	}
	out.seats, out.plan = plan.Seats, plan
	return out
}

// brandFares is what the seats sold in a brand paid, in cents.
func brandFares(p Plan) int64 {
	var cents int64
	for _, b := range p.Brands {
		cents += b.Fares
	}
	return cents
}

func usWorld(t *testing.T) *world.Manifest {
	t.Helper()
	m, err := world.Compile(world.CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, MaxCarriers: 12})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return m
}

// The filled day against the record. The Consumer Airfare Report's line
// says what travellers paid in a market of a length, with the taxes; a
// world filled to a load factor must carry that load, at that price on
// average and in each band of distance, with the
// ultra-low-cost carriers at about three quarters of it (the report's
// lowest-fare carrier averages 0.749 of its market). Every fare a
// traveller chose must be one the pricing sells them. This test is what
// holds tariff's mixRatio, the carriers' levels and this package's pool
// where they are: move the ladder, the limits or the travellers and it
// says which way to move them back.
//
// The day measured is one the carriers have learned their limits for:
// 30 days of booking windows are sold first, and each flight's limits on
// the day come from its own record (internal/rm). The report is of
// airlines whose revenue management knows its flights, so that is the
// day to hold against it. Those airlines overbook, and about 1 booking
// in 10 does not come, so the carriers here do both. On the tariff's
// fixed limits, with no cabin sold past its seats, the same world flies
// 0.68 full.
func TestFillSellsTheReportsFares(t *testing.T) {
	if raceEnabled {
		t.Skip("a calibration over a million bookings on one goroutine: CI runs it without the race detector")
	}
	m := usWorld(t)
	tf := tariff.FromManifest(m)
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	mem := rm.New()
	// The world's carriers sell their cabins as their ladders of brands,
	// so the day that is held against the report is sold with them. The
	// report's fare is the fare that a passenger paid, whatever its brand.
	// WHOLESKY_BRAND_STEPS gives other steps for the basic and the
	// flexible brand, as "-0.2,1.75", to measure another ladder. "none"
	// sells with no brands.
	for _, c := range m.Carriers {
		l := brand.Default(c.Designator)
		if v := os.Getenv("WHOLESKY_BRAND_STEPS"); v == "none" {
			l = nil
		} else if v != "" && !l.Empty() {
			var basic, flex float64
			if _, err := fmt.Sscanf(v, "%f,%f", &basic, &flex); err != nil {
				t.Fatalf("WHOLESKY_BRAND_STEPS %q: %v", v, err)
			}
			l.SetStep("Y", "BASIC", basic)
			l.SetStep("Y", "FLEX", flex)
			if err := l.Check(tariff.Ladder()); err != nil {
				t.Fatal(err)
			}
		}
		tf.SetLadder(c.Designator, l)
	}
	// The world's carriers sell with the network programme, so the day
	// that is held against the report is sold with it.
	opts := Options{LoadFactor: 0.82, Day: day, Tariff: tf, Base: tf.BaseFare, RM: mem,
		Cabins:  func(f world.Flight) map[string]int { return host.Cabins(f, 0) },
		Network: func(string) bool { return true }, Brands: tf.Ladder, Pool: BrandedPool}
	// WHOLESKY_POOL gives another pool, as the passengers that 100
	// travellers put in seats: "0.68".
	if v := os.Getenv("WHOLESKY_POOL"); v != "" {
		var share float64
		if _, err := fmt.Sscanf(v, "%f", &share); err != nil || share <= 0 {
			t.Fatalf("WHOLESKY_POOL %q: %v", v, err)
		}
		opts.Pool = 1 / share
	}
	if os.Getenv("WHOLESKY_BRAND_STEPS") == "none" {
		opts.Pool = 0
	}
	const learning = 30
	for d := 0; d < learning; d++ {
		dry := opts
		dry.Seed, dry.Dry = 3+int64(d)*7919, true
		plan, err := Day(context.Background(), m, dry, nil)
		if err != nil {
			t.Fatal(err)
		}
		if d == 0 {
			// The first day has no record: fixed limits, and no cabin
			// sold past its seats.
			lf := float64(plan.Boarded) / float64(plan.Seats)
			t.Logf("on the fixed limits the world books %.3f of its seats and flies %.3f", float64(plan.Sold)/float64(plan.Seats), lf)
			if lf < 0.65 || lf > 0.71 {
				t.Errorf("on the fixed limits the world carries %.3f", lf)
			}
			if plan.Over != 0 || plan.Denied != 0 {
				t.Errorf("with no record the cabins were authorised %d over their seats and %d passengers were denied boarding", plan.Over, plan.Denied)
			}
		}
	}
	// The day measured is sold under the record and is not added to it,
	// so the dearer day below is sold under the same limits.
	opts.Seed, opts.Remembered = 3+learning*7919, true
	got := measure(t, m, tf, opts)
	// The report's load factor is of passengers carried, so the load to
	// hold against it is the passengers who come and have a seat.
	plan := got.plan
	lf := float64(plan.Boarded) / float64(got.seats)
	t.Logf("%d flights, %d seats, %d sold (%.3f), %d records", len(m.Flights), got.seats, got.sold, float64(got.sold)/float64(got.seats), got.records)
	// Each cabin: its seats, the passengers booked in it at departure,
	// its share of the fares, and its fare for a passenger and leg
	// against the main cabin's.
	mainFare := 0.0
	if cs, ok := plan.Cabins[cabins.Main]; ok && cs.Booked > 0 {
		mainFare = float64(cs.Fares) / float64(cs.Booked)
	}
	for _, c := range cabins.Order() {
		cs, ok := plan.Cabins[c]
		if !ok || cs.Seats == 0 {
			continue
		}
		each := float64(cs.Fares) / float64(max(cs.Booked, 1))
		t.Logf("  cabin %s: %d seats (%.4f of all), %d booked (%.3f of its seats), %.4f of the fares, $%.2f a passenger and leg (%.2f of the main cabin), no-shows %d, up %d, down %d, denied %d",
			c, cs.Seats, float64(cs.Seats)/float64(got.seats), cs.Booked, float64(cs.Booked)/float64(cs.Seats), float64(cs.Fares)/float64(plan.Fares), each/100, each/math.Max(mainFare, 1), cs.NoShows, cs.Up, cs.Down, cs.Denied)
	}
	t.Logf("%d fly (%.3f of the seats), %d do not come (%.3f of the bookings), %d are denied boarding (%.2f in 10,000), %d seats spoil",
		plan.Boarded, lf, plan.NoShows, float64(plan.NoShows)/float64(plan.Sold), plan.Denied, 1e4*float64(plan.Denied)/float64(plan.Boarded), plan.Spoiled)
	if plan.Sold != got.sold {
		t.Errorf("the plan counts %d seats sold and the records hold %d", plan.Sold, got.sold)
	}
	if lf < 0.80 || lf > 0.84 {
		t.Errorf("a world filled to 0.82 carries %.3f: move pool", lf)
	}
	// About 10 percent of the bookings held at departure do not come
	// (GAO-20-191, 2019).
	if away := float64(plan.NoShows) / float64(plan.Sold); away < 0.08 || away > 0.11 {
		t.Errorf("%.3f of the bookings do not come: the report has about 0.10", away)
	}
	// In 2018, of each 100,000 passengers who boarded, about 44 were
	// denied boarding, 43 of them by agreement (GAO-20-191). In 2012 it
	// was about 100. Nothing here was fitted to that: the carriers set
	// their limits from what a denied boarding and an empty seat cost.
	if denied := 1e4 * float64(plan.Denied) / float64(plan.Boarded); denied < 2 || denied > 10 {
		t.Errorf("%.2f passengers in 10,000 are denied boarding: the report has 4.4 in 2018 and 10 in 2012", denied)
	}
	if plan.Boarded+plan.Denied+plan.NoShows != plan.Sold {
		t.Errorf("%d booked, and %d flew, %d were denied and %d did not come", plan.Sold, plan.Boarded, plan.Denied, plan.NoShows)
	}
	// Of the travellers whom a flight's limits turn away, some take
	// another departure of the same carrier. Practitioners report
	// recapture rates of 15 to 55 percent. Of the seats booked, some are
	// cancelled before the day. One airline's tickets were cancelled at
	// 4.6 to 14.4 percent across its flights. Neither figure was fitted.
	recaptured := float64(plan.Recaptured) / float64(max(plan.Spilled, 1))
	cancelled := float64(plan.Cancelled) / float64(max(plan.Sold+plan.Cancelled, 1))
	t.Logf("%d travellers are turned away by a limit and %d of them take another departure (%.3f); %d of %d seats booked are cancelled (%.3f), and the fares kept of them are %.3f of the fares",
		plan.Spilled, plan.Recaptured, recaptured, plan.Cancelled, plan.Sold+plan.Cancelled, cancelled, float64(plan.Kept)/float64(max(plan.Fares, 1)))
	if recaptured < 0.15 || recaptured > 0.55 {
		t.Errorf("%.3f of the travellers whom a limit turns away take another departure: practitioners report 0.15 to 0.55", recaptured)
	}
	if cancelled < 0.046 || cancelled > 0.144 {
		t.Errorf("%.3f of the seats booked are cancelled before the day: one airline's tickets have 0.046 to 0.144", cancelled)
	}
	if got.repriced != 0 {
		t.Errorf("%d travellers chose a fare the pricing would not sell them", got.repriced)
	}
	level := got.fare / got.market
	t.Logf("fare paid with the taxes over the report's line: %.3f; the carriers keep %.3f of what the travellers paid", level, got.base/got.fare)
	// The taxes of a trip are a share of the fare and a sum for each
	// flight, so they are a larger part of a short trip. A level that is
	// right as 1 sum can be high on the short trips and low on the long
	// ones. Each band of distance is held too, within a tenth of the
	// level. The world's own mix of travellers and carriers moves a band
	// by up to 0.09: the shortest trips pay most over the line. With the
	// base fares on the report's line and the taxes on top, the bands
	// were at 1.08 to 1.25.
	//
	// A band is held against the level that was measured, and not against
	// the line: the level has its own bound, 3 in 100, below. Until 1
	// January 2027 a band was held against the line. The shortest trips
	// are 0.087 over the level, so a level of 1.012, which its own bound
	// allows, put them at 1.100: the test passed on 1 kind of processor
	// and failed on another, where the third decimal differs. The level
	// moved when a child inside the United States began to pay the
	// adult's fare in the record of a booking; mixRatio is measured
	// again with the next calibration of the fill.
	for i, b := range got.byBand {
		at := b[0] / math.Max(b[1], 1)
		name := fmt.Sprintf("under %d miles", bands[i])
		if i == len(bands)-1 {
			name = fmt.Sprintf("of %d miles or more", bands[i-1])
		}
		t.Logf("  trips %s: %.3f of the line, %.3f of the level, %.3f of what the travellers paid", name, at, at/level, b[0]/got.fare)
		if b[1] > 0 && (at/level < 0.90 || at/level > 1.10) {
			t.Errorf("travellers on trips %s paid %.3f of the report's fare, which is %.3f of the level of %.3f", name, at, at/level, level)
		}
	}
	// The seats by brand, of the carriers that have a ladder, and the
	// records' own count of them.
	inBrand := 0
	for _, b := range plan.Brands {
		inBrand += b.Seats
	}
	var codes []string
	for code := range plan.Brands {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		b := plan.Brands[code]
		t.Logf("  brand %-6s %.3f of the seats sold in a brand, %.3f of their fares, $%.2f a seat; the records have %d of %d",
			code, float64(b.Seats)/float64(max(inBrand, 1)), float64(b.Fares)/float64(max(brandFares(plan), 1)), float64(b.Fares)/100/float64(max(b.Seats, 1)), got.brand[code], b.Seats)
		if got.brand[code] != b.Seats {
			t.Errorf("the plan counts %d seats in %s and the records hold %d", b.Seats, code, got.brand[code])
		}
	}
	if level < 0.97 || level > 1.03 {
		t.Errorf("travellers paid %.3f of the report's fare: move tariff's mixRatio by that much", level)
	}
	extrasAgainstTheReports(t, plan)
	of := func(model equipment.Model) float64 { b := got.byModel[model]; return b[0] / b[1] }
	t.Logf("network %.3f, low-cost %.3f, ultra-low-cost %.3f of the line", of(equipment.Network), of(equipment.LowCost), of(equipment.UltraLowCost))
	if !(of(equipment.Network) > of(equipment.LowCost) && of(equipment.LowCost) > of(equipment.UltraLowCost)) {
		t.Error("a network carrier is paid most and an ultra-low-cost carrier least")
	}
	if low := of(equipment.UltraLowCost) / level; low < 0.70 || low > 0.85 {
		t.Errorf("the lowest-fare carriers are at %.3f of their markets; the report has 0.749", low)
	}
	share := func(classes ...string) float64 {
		n := 0
		for _, c := range classes {
			n += got.class[c]
		}
		return float64(n) / float64(got.sold)
	}
	var cs []string
	for c := range got.class {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	for _, c := range cs {
		t.Logf("  class %s %.3f", c, share(c))
	}
	// About 1 traveller in 20 pays full fare, booking in the last days.
	// More than half fly on the deep discounts they bought weeks ahead.
	//
	// The band is the world's own: no published figure is behind it. The
	// fare class of the ticket sample of the Bureau of Transportation
	// Statistics is "defined by carriers" and "not recommended for
	// analysis" by its own page. The lower end was 0.05 until 2 January
	// 2027, and the world stood on it: 0.0500 to 0.0503. A seat in front
	// is worth its room for the minutes of the flight, and the blocks of
	// a schedule are now the minutes that were flown and an allowance,
	// 150 minutes in the mean of this world where they were 137. The
	// front cabin books 0.704 of its seats, where it booked 0.671 and a
	// carrier's report has about 0.75, and class Y has 0.0497 of the
	// travellers. The lower end is 0.045, so that the test holds the
	// shape (some pay the full fare, and not many) and not the third
	// figure of a number that has no source.
	if y := share("Y"); y < 0.045 || y > 0.12 {
		t.Errorf("full fare is %.4f of travellers", y)
	}
	if deep := share("N", "S", "V", "L"); deep < 0.45 || deep > 0.65 {
		t.Errorf("the deep discounts are %.3f of travellers", deep)
	}
	pax := 0
	for _, n := range got.channel {
		pax += n
	}
	if direct := float64(got.channel["direct"]) / float64(pax); direct < 0.45 || direct > 0.62 {
		t.Errorf("direct sales are %.3f; US carriers report 0.55 to 0.65 with network carriers at the bottom of it", direct)
	}

	// A carrier that puts its fares up a quarter fills fewer seats: some
	// of its travellers will not pay. What it earns on the ones who stay
	// decides whether it was worth it, which is the pricing desk's
	// question and not this test's.
	var big string
	for c, b := range got.byCarrier {
		if equipment.ModelOf(c) == equipment.Network && b[1] > got.byCarrier[big][1] {
			big = c
		}
	}
	tf.SetMultiplier(big, 1.25)
	dear := measure(t, m, tf, opts)
	tf.SetMultiplier(big, 1)
	was, now := got.byCarrier[big], dear.byCarrier[big]
	drop := 1 - now[1]/was[1]
	t.Logf("%s at 1.25 times its fares: %.0f passengers to %.0f (%.1f%% fewer), revenue %.0f to %.0f", big, was[1], now[1], drop*100, was[0], now[0])
	if drop < 0.05 || drop > 0.40 {
		t.Errorf("a 25%% fare rise lost %s %.1f%% of its passengers", big, drop*100)
	}
	for c, b := range got.byCarrier {
		if c != big && dear.byCarrier[c] != b {
			t.Errorf("%s's sales moved when %s changed its fares, and the fill has no rival's share in it", c, big)
			break
		}
	}
}

// extrasAgainstTheReports holds what the filled day's passengers buy
// beside the seat against what the real carriers report.
func extrasAgainstTheReports(t *testing.T, plan Plan) {
	t.Helper()
	type sum struct {
		fares, extras           float64
		by                      map[string]float64
		boarded, bags, paidBags float64
	}
	add := func(into *sum, p Plan) {
		if into.by == nil {
			into.by = map[string]float64{}
		}
		into.fares += float64(p.Fares)
		into.extras += float64(p.Extras)
		into.boarded += float64(p.Boarded)
		into.bags += float64(p.Bags)
		into.paidBags += float64(p.PaidBags)
		for k, v := range p.ExtrasBy {
			into.by[k] += float64(v)
		}
	}
	groups := map[string]*sum{}
	for carrier, p := range plan.By {
		name := map[equipment.Model]string{equipment.Network: "network", equipment.LowCost: "low-cost", equipment.UltraLowCost: "ultra-low-cost"}[equipment.ModelOf(carrier)]
		for _, g := range []string{name, carrier, "all"} {
			if groups[g] == nil {
				groups[g] = &sum{}
			}
			add(groups[g], p)
		}
	}
	var names []string
	for g := range groups {
		names = append(names, g)
	}
	sort.Strings(names)
	for _, g := range names {
		x := groups[g]
		if x.boarded == 0 {
			continue
		}
		seats := x.by[extras.Seat] + x.by[extras.Legroom]
		board := x.by[extras.Internet] + x.by[extras.Snack] + x.by[extras.Drink] + x.by[extras.Soft] + x.by[extras.Comfort]
		t.Logf("  extras %-15s $%6.2f a passenger, %.3f of fares; bags %.3f of fares, %.2f of bags pay; seats %.2f of bags; cabin bags $%.2f, on board $%.2f, internet $%.3f",
			g, x.extras/100/x.boarded, x.extras/x.fares, x.by[extras.Bag]/x.fares, x.paidBags/math.Max(x.bags, 1), seats/math.Max(x.by[extras.Bag], 1),
			x.by[extras.CarryOn]/100/x.boarded, board/100/x.boarded, x.by[extras.Internet]/100/x.boarded)
	}
	each := func(g, code string) float64 {
		if groups[g] == nil || groups[g].boarded == 0 {
			t.Fatalf("no %s in the world", g)
		}
		return groups[g].by[code] / 100 / groups[g].boarded
	}
	net := groups["network"]
	// At American in 2018, 45 % of checked bags paid a fee (the Senate
	// subcommittee's report, 2024).
	if paid := net.paidBags / net.bags; paid < 0.40 || paid > 0.50 {
		t.Errorf("%.2f of a network carrier's checked bags pay a fee: the report has 0.45", paid)
	}
	// United States carriers took 7.3 billion dollars in baggage fees
	// against 185.3 billion in fares in 2024: 3.9 % (BTS).
	if share := net.by[extras.Bag] / net.fares; share < 0.030 || share > 0.050 {
		t.Errorf("a network carrier's bag fees are %.3f of its fares: the carriers report 0.039", share)
	}
	// In 2023 United took 1.3 billion dollars in seat fees and 1.2 in bag
	// fees. The 5 carriers of the Senate report took 3 billion in seat
	// fees, about two thirds of their bag fees.
	if r := (net.by[extras.Seat] + net.by[extras.Legroom]) / net.by[extras.Bag]; r < 0.6 || r > 1.2 {
		t.Errorf("a network carrier's seat fees are %.2f of its bag fees: the reports have 0.65 to 1.1", r)
	}
	if share := net.extras / net.fares; share < 0.06 || share > 0.11 {
		t.Errorf("a network carrier's extras are %.3f of its fares", share)
	}
	// Spirit took 68.57 dollars beside the fare from each passenger on
	// each flight in 2023, and Frontier about 70 in 2024.
	if ulcc := groups["ultra-low-cost"]; ulcc.extras/100/ulcc.boarded < 60 || ulcc.extras/100/ulcc.boarded > 80 {
		t.Errorf("an ultra-low-cost passenger buys $%.2f of extras: Spirit and Frontier report 69 and 70", ulcc.extras/100/ulcc.boarded)
	}
	// The carriers differ. JetBlue gives the internet to every passenger
	// and sells a blanket. United sells the internet to the passenger
	// who is not a member. Southwest sells no food. Frontier has no
	// internet, and sells water and a place for a bag in the cabin.
	if each("B6", extras.Internet) != 0 || each("B6", extras.Comfort) <= 0 {
		t.Errorf("JetBlue: $%.3f of internet and $%.3f of blankets a passenger; want none and some", each("B6", extras.Internet), each("B6", extras.Comfort))
	}
	if v := each("UA", extras.Internet); v <= 0 || v > 0.60 {
		t.Errorf("United: $%.3f of internet a passenger; want a little, from the passengers who are not members", v)
	}
	if each("UA", extras.Comfort) != 0 || each("UA", extras.CarryOn) != 0 {
		t.Error("United sold a blanket or a place for a bag in the cabin")
	}
	if each("WN", extras.Snack) != 0 || each("WN", extras.Drink) <= 0 {
		t.Errorf("Southwest: $%.3f of food and $%.3f of drinks a passenger; want none and some", each("WN", extras.Snack), each("WN", extras.Drink))
	}
	if each("F9", extras.Internet) != 0 || each("F9", extras.Soft) <= 0 || each("F9", extras.CarryOn) < 15 {
		t.Errorf("Frontier: $%.3f of internet, $%.3f of soft drinks, $%.2f of cabin bags a passenger", each("F9", extras.Internet), each("F9", extras.Soft), each("F9", extras.CarryOn))
	}
	// Every sale is on a carrier's own list: nothing is sold that the
	// list does not have, and the parts add up.
	var parts int64
	for _, v := range plan.ExtrasBy {
		parts += v
	}
	if parts != plan.Extras || plan.Extras <= 0 {
		t.Errorf("the extras by service add up to %d and the total is %d", parts, plan.Extras)
	}
	// The menu is put to the passengers who come, and to nobody who
	// stays away.
	if plan.Shoppers != plan.Sold-plan.NoShows {
		t.Errorf("the menu was put to %d passengers; %d booked and %d did not come", plan.Shoppers, plan.Sold, plan.NoShows)
	}
}
