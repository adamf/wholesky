package fill

import (
	"context"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// threeFares is a tariff of 1 market with 3 classes, in whole dollars:
// full fare at 658.00, which can be refunded, class K at 228.00 with 14
// days of advance purchase and a change fee, and class V at 183.00 with
// 21 days. Class V is the lowest regular fare.
func threeFares() *fare.Filing {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class, basis string, cents int64, r fare.Rule) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "AAA", Destination: "BBB", Class: class, Basis: basis, OneWay: usd(cents), Rule: r, Directional: true}
	}
	return &fare.Filing{Filed: []fare.Fare{
		mk("Y", "YOW", 65800, fare.Rule{Refundable: true}),
		mk("K", "KA14", 22800, fare.Rule{AdvancePurchaseDays: 14, ChangeFee: usd(12500)}),
		mk("V", "VA21", 18300, fare.Rule{AdvancePurchaseDays: 21, ChangeFee: usd(15000)}),
	}}
}

// laddered is the default ladder of a network carrier with the steps
// given for its basic and its flexible brand, so that a test's figures
// stand when the default steps are measured again.
func laddered(basic, flex float64) brand.Ladder {
	l := brand.Default("UA")
	l.SetStep("Y", "BASIC", basic)
	l.SetStep("Y", "FLEX", flex)
	return l
}

// seatWish is 2 numbers of a traveller: one that asks United for a seat
// chosen in advance, and one that does not.
func seatWish(t *testing.T) (asks, not uint64) {
	t.Helper()
	menu := extras.For("UA")
	for u := uint64(1); asks == 0 || not == 0; u++ {
		if u > 1000 {
			t.Fatal("no traveller in 1,000 asks for a seat, or each does")
		}
		if menu.WantsSeat(u) && asks == 0 {
			asks = u
		} else if !menu.WantsSeat(u) && not == 0 {
			not = u
		}
	}
	return asks, not
}

// A traveller is shown each class that is on sale as each brand that is
// filed on it, and takes the offer that costs least in all.
//
// 1 flight sells full fare at 658.00 and class K at 228.00. Each
// traveller books 20 days out, so class V, which needs 21 days, is not
// sold. The lowest regular fare is 183.00. The ladder has 3 brands:
// Basic at -0.2 of that fare, which is -36.60 and so -37 dollars, and
// Flex at +1.75, which is 320.25 and so 320 dollars. Class K is then
// 191.00 as Basic, 228.00 as Main and 548.00 as Flex. Full fare has the
// 1 brand Main. A seat on United costs 22.00.
//
// A traveller adds to a price the cost that the traveller puts on a fare
// with no refund, the cost of a change fee, that cost again for a brand
// with no change at all, and the price of a seat when the traveller asks
// for one and the brand has none. The 11 travellers, in order:
//
//  1. Puts no cost on anything. Basic is the cheapest: 191.00.
//  2. A change costs 50.00. Basic is 191 + 100 = 291, Main is
//     228 + 50 = 278: Main.
//  3. A change costs 30.00. Basic is 251, Main is 258: Basic.
//  4. A change costs 30.00, and asks for a seat. Basic is
//     191 + 60 + 22 = 273, Main is 258: Main.
//  5. A change costs 10.00, and asks for a seat. Basic is
//     191 + 20 + 22 = 233, Main is 238: Basic, with a seat request.
//  6. No refund costs 200.00 and a change costs 200.00. Main is
//     228 + 400 = 628, Flex is 548, full fare is 658: Flex.
//  7. The same costs at 300.00 each, and pays 500.00 at the most. Flex
//     and full fare are over that. Main is 828 and Basic 1,091: Main.
//  8. Pays 200.00 at the most. Basic alone is under that: Basic.
//  9. As traveller 6, with a draw of 0.10 for coming. A fare that can be
//     refunded has 0.17 of its bookings stay away: this one does.
//  10. As traveller 2, with the same draw. A fare that cannot be refunded
//     has 0.085 stay away: this one comes.
//  11. As traveller 6, with a draw of 0.19 for a cancellation. A Flex fare
//     can be refunded, and is cancelled with 0.034 on the day of the
//     booking and on the day after, and 0.017 on each later day: the
//     booking is cancelled 10 days out, and the carrier gives 548.00
//     back.
//  12. As traveller 1, with a draw of 0.0012. A Basic fare cannot be
//     changed, and is cancelled with 0.00075 on each of the first 2 days:
//     it is cancelled 19 days out, and the carrier keeps 191.00.
//
// So 10 bookings are held at departure: 4 in Basic for 764.00, 4 in Main
// for 912.00 and 2 in Flex for 1,096.00. 2 are cancelled. 9 passengers
// fly and 1 does not come. The fares are 764 + 912 + 1,096 + 191 kept
// = 2,963.00.
//
// With no ladder the same travellers are shown class K at 228.00 and
// full fare. Traveller 8 buys nothing. Traveller 9 comes, and traveller
// 11 does not cancel: class K cannot be refunded. Traveller 12 cancels
// on the day of the booking, with 0.0015 for a fare with a change fee.
// 10 bookings are held, each in K, and 1 fare is kept: 2,508.00.
func TestATravellerChoosesABrand(t *testing.T) {
	asks, not := seatWish(t)
	who := func(change, noRefund, most int64, need uint64) drawn {
		d := someone(20, 0.9)
		d.t.ChangeCost, d.t.NonRefundableCost, d.need = change, noRefund, need
		if most > 0 {
			d.t.Most = most
		}
		return d
	}
	stays, quits := who(20000, 20000, 0, not), who(20000, 20000, 0, not)
	stays.come, quits.cancel = 0.10, 0.19
	comes, drops := who(5000, 0, 0, not), who(0, 0, 0, not)
	comes.come, drops.cancel = 0.10, 0.0012
	pool := map[string][]drawn{"0001": {
		who(0, 0, 0, not), who(5000, 0, 0, not), who(3000, 0, 0, not), who(3000, 0, 0, asks), who(1000, 0, 0, asks),
		who(20000, 20000, 0, not), who(30000, 30000, 50000, not), who(0, 0, 20000, not), stays, comes, quits, drops,
	}}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	sell := func(ladder brand.Ladder) (Plan, Result) {
		plan, each := handSold(t, m, rm.New(), pool, func(o *Options) {
			o.Tariff, o.Rules = threeFares(), nil
			if ladder != nil {
				o.Brands = func(string) brand.Ladder { return ladder }
			}
		})
		return plan, each["0001"]
	}
	plan, got := sell(laddered(-0.2, 1.75))
	want := map[string]BrandSales{"BASIC": {Seats: 4, Fares: 76400}, "MAIN": {Seats: 4, Fares: 91200}, "FLEX": {Seats: 2, Fares: 109600}}
	if !reflect.DeepEqual(plan.Brands, want) || !reflect.DeepEqual(got.Brands, want) {
		t.Errorf("the brands sold are %+v, and on the flight %+v; want %+v", plan.Brands, got.Brands, want)
	}
	if plan.Sold != 10 || plan.Cancelled != 2 || plan.Kept != 19100 || plan.Refunded != 54800 || plan.Fares != 296300 || plan.NoShows != 1 || plan.Boarded != 9 || plan.Classes["K"] != 10 {
		t.Errorf("with the ladder: %d sold (%d in K), %d cancelled, %d kept, %d given back, %d in fares, %d do not come and %d fly; want 10, 10, 2, 19100, 54800, 296300, 1 and 9",
			plan.Sold, plan.Classes["K"], plan.Cancelled, plan.Kept, plan.Refunded, plan.Fares, plan.NoShows, plan.Boarded)
	}
	if got.Fares != 296300 || got.Booked != 10 || got.Cancelled != 2 {
		t.Errorf("the flight has %d in fares, %d booked and %d cancelled", got.Fares, got.Booked, got.Cancelled)
	}
	// Traveller 5 is the 1 passenger in Basic who asked for a seat, and
	// pays 22.00 for it at the airport. No other passenger pays for a
	// plain seat: Main and Flex have one, and the others in Basic did not
	// ask.
	if got := plan.ExtrasBy[extras.Seat]; got != 2200 {
		t.Errorf("the seats chosen in advance earn %d cents, want 2200", got)
	}
	plain, flown := sell(nil)
	if plain.Brands != nil || flown.Brands != nil {
		t.Errorf("with no ladder the day has brands: %+v %+v", plain.Brands, flown.Brands)
	}

	if plain.ExtrasBy[extras.Seat] != 0 {
		t.Errorf("with no ladder a passenger in class K paid %d cents for a seat that the fare has", plain.ExtrasBy[extras.Seat])
	}
	if plain.Sold != 10 || plain.Cancelled != 1 || plain.Kept != 22800 || plain.Refunded != 0 || plain.Fares != 250800 || plain.NoShows != 0 || plain.Classes["K"] != 10 {
		t.Errorf("with no ladder: %d sold (%d in K), %d cancelled, %d kept, %d given back, %d in fares and %d do not come; want 10, 10, 1, 22800, 0, 250800 and 0",
			plain.Sold, plain.Classes["K"], plain.Cancelled, plain.Kept, plain.Refunded, plain.Fares, plain.NoShows)
	}
	// An empty ladder is no ladder.
	if none, _ := sell(brand.Ladder{}); none.Fares != 250800 || none.Brands != nil {
		t.Errorf("an empty ladder sold %d in fares with the brands %+v", none.Fares, none.Brands)
	}
}

// A booking of a brand is a record with the brand on its segment, the
// fare basis code of the brand, the brand's fare as its price, the
// brand's allowance on its coupon, and a seat request when the party
// asked for seats. The tariff prices the record, so the tariff has the
// carrier's ladder.
//
// The flight has 3 travellers, 20 days out. The first puts no cost on
// anything, asks for no seat and buys Basic. The second finds a change
// dear and buys Main, with a seat request. The third finds a change and
// a fare with no refund very dear and buys Flex. Class L is the lowest
// class on sale: class V needs 21 days. Basic is the class's fare less
// 0.2 of the lowest regular fare, and Flex is the class's fare and 1.75
// of it, each step in whole dollars.
func TestABookingOfABrandIsARecordOfIt(t *testing.T) {
	asks, not := seatWish(t)
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	tf := tariff.FromManifest(m)
	tf.SetLadder("UA", laddered(-0.2, 1.75))
	one, two, three := someone(20, 0.9), someone(20, 0.9), someone(20, 0.9)
	one.need, two.need, three.need = not, asks, not
	two.t.ChangeCost = 10000
	three.t.ChangeCost, three.t.NonRefundableCost = 10000000, 10000000
	var mu sync.Mutex
	var recs []*pnr.PNR
	sink := func(_ context.Context, _ string, batch []*pnr.PNR) error {
		mu.Lock()
		recs = append(recs, batch...)
		mu.Unlock()
		return nil
	}
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tf, Brands: tf.Ladder,
		pool: func(world.Flight) []drawn { return []drawn{one, two, three} }}
	plan, err := Day(context.Background(), m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 3 || plan.Records != 3 {
		t.Fatalf("%d records were written, and the plan counts %d; want 3", len(recs), plan.Records)
	}
	k, low := TripFares(tf, "UA", m.Flights[0])["L"], tariff.LowestFare(tf, "UA", "AAA", "BBB")
	if k <= low || low <= 0 || low%100 != 0 {
		t.Fatalf("class L is %d cents and the lowest regular fare %d", k, low)
	}
	// The steps, worked here from the rule: a share of the lowest regular
	// fare, to the nearest whole dollar.
	dollars := func(share float64) int64 {
		cents := share * float64(low)
		if cents < 0 {
			return -int64(-cents/100+0.5) * 100
		}
		return int64(cents/100+0.5) * 100
	}
	for i, want := range []struct {
		brand, basis, bags string
		base               int64
		seat               bool
	}{
		{"BASIC", "LA14BA", "0PC", k + dollars(-0.2), false},
		{"MAIN", "LA14", "", k, true},
		{"FLEX", "LA14FL", "1PC", k + dollars(1.75), false},
	} {
		r := recs[i]
		sg := r.Segments[0]
		if sg.Class != "L" || sg.Brand != want.brand || sg.FareBasis != want.basis {
			t.Errorf("record %d is in class %s, brand %q, on %s; want L, %s, %s", i+1, sg.Class, sg.Brand, sg.FareBasis, want.brand, want.basis)
		}
		if r.Pricing == nil || r.Pricing.Base != want.base || len(r.Pricing.Components) != 1 || r.Pricing.Components[0].Brand != want.brand {
			t.Errorf("record %d is priced %+v; want a base of %d in %s", i+1, r.Pricing, want.base, want.brand)
		}
		if got := r.Tickets[0].Coupons[0].Baggage; got != want.bags {
			t.Errorf("record %d has the allowance %q on its coupon; want %q", i+1, got, want.bags)
		}
		seat := false
		for _, s := range r.SSRs {
			seat = seat || (s.Code == brand.SeatRequest && s.PaxRef == 0 && s.Count == 1)
		}
		if seat != want.seat {
			t.Errorf("record %d has a seat request: %v; want %v", i+1, seat, want.seat)
		}
		for _, rm := range r.Remarks {
			if strings.HasPrefix(rm.Text, "FARE AS CHOSEN") {
				t.Errorf("record %d was not priced as it was chosen: %s", i+1, rm.Text)
			}
		}
	}
	if plan.Fares != 3*k+dollars(-0.2)+dollars(1.75) {
		t.Errorf("the day's fares are %d; want %d", plan.Fares, 3*k+dollars(-0.2)+dollars(1.75))
	}
}

// A trip over 2 legs with no through fare is paid with a fare for each
// leg, and a brand's step is a share of the lowest regular fare of each
// leg's market.
//
// AAA to HHH sells class K at 228.00, and its lowest regular fare is
// 183.00. HHH to ZZZ sells class K at 128.00, and its lowest regular
// fare is 100.00. The carrier files no fare from AAA to ZZZ. Basic is at
// -0.2: 37 dollars under the fare on the first leg and 20 dollars under
// it on the second. A traveller who puts no cost on anything books the
// 2 flights 20 days out in Basic, for 228 + 128 - 37 - 20 = 299.00.
// The 1 passenger has a seat on each leg, so Basic has 2 seats.
func TestABrandOverTwoLegsWithNoThroughFare(t *testing.T) {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(from, to, class, basis string, cents int64, r fare.Rule) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: from, Destination: to, Class: class, Basis: basis, OneWay: usd(cents), Rule: r, Directional: true}
	}
	filing := &fare.Filing{Filed: []fare.Fare{
		mk("AAA", "HHH", "Y", "YOW", 65800, fare.Rule{Refundable: true}),
		mk("AAA", "HHH", "K", "KA14", 22800, fare.Rule{AdvancePurchaseDays: 14, ChangeFee: usd(12500)}),
		mk("AAA", "HHH", "V", "VA21", 18300, fare.Rule{AdvancePurchaseDays: 21, ChangeFee: usd(15000)}),
		mk("HHH", "ZZZ", "Y", "YOW", 40000, fare.Rule{Refundable: true}),
		mk("HHH", "ZZZ", "K", "KA14", 12800, fare.Rule{AdvancePurchaseDays: 14, ChangeFee: usd(12500)}),
		mk("HHH", "ZZZ", "V", "VA21", 10000, fare.Rule{AdvancePurchaseDays: 21, ChangeFee: usd(15000)}),
	}}
	m := &world.Manifest{Flights: []world.Flight{
		flight("0010", "AAA", "HHH", 8*60, 9*60, 10),
		flight("0020", "HHH", "ZZZ", 10*60, 12*60, 10),
	}}
	_, not := seatWish(t)
	through := someone(20, 0.9)
	through.connect, through.need = 0.1, not
	plan, _ := handSold(t, m, rm.New(), map[string][]drawn{"0010": {through}}, func(o *Options) {
		o.Tariff, o.Rules = filing, nil
		o.Brands = func(string) brand.Ladder { return laddered(-0.2, 1.75) }
	})
	want := map[string]BrandSales{"BASIC": {Seats: 2, Fares: 29900}}
	if !reflect.DeepEqual(plan.Brands, want) || plan.Fares != 29900 || plan.Sold != 2 {
		t.Errorf("the trip is sold as %+v, %d seats for %d cents; want 2 seats in Basic for 29900", plan.Brands, plan.Sold, plan.Fares)
	}
}

// A trip over 2 legs with a through fare has the brand's step once, as
// a share of the lowest regular fare of the whole market, and not of
// each leg's. The fare engine prices the record at the fare that the
// traveller chose.
//
// The synthetic tariff files a through fare from ORD to SFO over DEN, and
// its lowest regular fare is under the 2 local ones together. A
// traveller who puts no cost on anything books the 2 flights 20 days out
// in Basic: the through fare of class L, less 0.2 of the lowest regular
// through fare in whole dollars.
func TestABrandOverTwoLegsWithAThroughFare(t *testing.T) {
	_, not := seatWish(t)
	first, second := flight("0010", "ORD", "DEN", 8*60, 10*60+30, 10), flight("0020", "DEN", "SFO", 11*60+30, 14*60, 10)
	first.KM, second.KM = 1430, 1550
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD", Country: "United States", Lat: 41.98, Lon: -87.9}, {IATA: "DEN", Country: "United States", Lat: 39.86, Lon: -104.67},
			{IATA: "SFO", Country: "United States", Lat: 37.62, Lon: -122.38}},
		Carriers: []world.Carrier{{Designator: "UA"}},
		Flights:  []world.Flight{first, second},
	}
	tf := tariff.FromManifest(m)
	tf.SetLadder("UA", laddered(-0.2, 1.75))
	through := someone(20, 0.9)
	through.connect, through.need = 0.1, not
	var mu sync.Mutex
	var recs []*pnr.PNR
	sink := func(_ context.Context, _ string, batch []*pnr.PNR) error {
		mu.Lock()
		recs = append(recs, batch...)
		mu.Unlock()
		return nil
	}
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tf, Brands: tf.Ladder,
		pool: func(f world.Flight) []drawn {
			if f.Number == "0010" {
				return []drawn{through}
			}
			return nil
		}}
	plan, err := Day(context.Background(), m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	l, low := TripFares(tf, "UA", m.Flights[0], m.Flights[1])["L"], tariff.LowestFare(tf, "UA", "ORD", "SFO")
	local := tariff.LowestFare(tf, "UA", "ORD", "DEN") + tariff.LowestFare(tf, "UA", "DEN", "SFO")
	if low <= 0 || low >= local*95/100 || l <= low {
		t.Fatalf("the lowest regular through fare is %d, the 2 local ones are %d together, and class L is %d", low, local, l)
	}
	want := l - int64(0.2*float64(low)/100+0.5)*100
	if len(recs) != 1 || len(recs[0].Segments) != 2 {
		t.Fatalf("%d records were written; want 1 with 2 segments", len(recs))
	}
	r := recs[0]
	for _, sg := range r.Segments {
		if sg.Brand != "BASIC" || sg.Class != "L" {
			t.Errorf("%s is in class %s and the brand %q; want L and BASIC", sg.Describe(), sg.Class, sg.Brand)
		}
	}
	if r.Pricing == nil || r.Pricing.Base != want || plan.Fares != want {
		t.Errorf("the record is priced %+v and the day's fares are %d; want %d for each", r.Pricing, plan.Fares, want)
	}
	if got := plan.Brands["BASIC"]; got != (BrandSales{Seats: 2, Fares: want}) {
		t.Errorf("Basic sold %+v; want 2 seats for %d", got, want)
	}
}

// A ladder that has the fare as filed and no other brand sells what no
// ladder sells: the same travellers buy the same classes at the same
// fares. So what a brand needs of a traveller takes no draw from the
// draws of who books, on a day that counts and in a trial.
func TestALadderOfTheFareAsFiledSellsTheSameDay(t *testing.T) {
	if raceEnabled {
		t.Skip("400 flights' booking windows, 4 times")
	}
	m := usWorld(t)
	one := &world.Manifest{Carriers: m.Carriers, Airports: m.Airports}
	for _, f := range m.Flights {
		if f.Carrier == "UA" && len(one.Flights) < 400 {
			one.Flights = append(one.Flights, f)
		}
	}
	tf := tariff.FromManifest(m)
	alone := brand.Ladder{"Y": {{Code: "MAIN"}}}
	for _, trial := range []bool{false, true} {
		sell := func(l brand.Ladder) Plan {
			o := Options{LoadFactor: 0.82, Seed: 11, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tf, Base: tf.BaseFare,
				Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, 0) }, RM: rm.New(), Dry: true, Trial: trial}
			if l != nil {
				o.Brands = func(string) brand.Ladder { return l }
			}
			plan, err := Day(context.Background(), one, o, nil)
			if err != nil {
				t.Fatal(err)
			}
			return plan
		}
		with, without := sell(alone), sell(nil)
		if with.Sold != without.Sold || with.Fares != without.Fares || with.Cancelled != without.Cancelled || with.NoShows != without.NoShows || !reflect.DeepEqual(with.Classes, without.Classes) {
			t.Errorf("trial %v: with the ladder %d sold for %d, %d cancelled, %d do not come; with none %d for %d, %d, %d", trial,
				with.Sold, with.Fares, with.Cancelled, with.NoShows, without.Sold, without.Fares, without.Cancelled, without.NoShows)
		}
		if got := with.Brands["MAIN"]; with.Sold == 0 || got.Fares <= 0 || got.Seats <= 0 || got.Seats > with.Sold {
			t.Errorf("trial %v: %d seats were sold and %d of them in Main for %d", trial, with.Sold, got.Seats, got.Fares)
		}
	}
}

// What a brand allows costs a traveller: a brand with no change at all
// costs the price of a change fee a second time, and the fees that an
// offer leaves the traveller to pay are in its cost.
func TestWhatABrandCostsATraveller(t *testing.T) {
	tr := market.Traveller{Most: 100000, ChangeCost: 3000, NonRefundableCost: 4000, Channel: market.Direct}
	for _, c := range []struct {
		o    market.Offer
		want int64
	}{
		{market.Offer{Price: 20000, Refundable: true, Channel: market.Direct}, 20000},
		{market.Offer{Price: 20000, ChangeFee: true, Channel: market.Direct}, 27000},
		{market.Offer{Price: 20000, ChangeFee: true, NoChanges: true, Channel: market.Direct}, 30000},
		{market.Offer{Price: 20000, Refundable: true, Fees: 2200, Channel: market.Direct}, 22200},
	} {
		if got, ok := tr.Cost(c.o); !ok || got != c.want {
			t.Errorf("the offer %+v costs %d, want %d", c.o, got, c.want)
		}
	}
}
