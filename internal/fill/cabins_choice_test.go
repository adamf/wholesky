package fill

import (
	"testing"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// cabinFares is the fares of the tests of the cabins, from AAA to BBB:
// 200.00 and 720.00 in the main cabin, 360.00 and 1,260.00 in premium
// economy, and 800.00 and 1,200.00 in business.
func cabinFares() *fare.Filing {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class, basis string, cents int64, r fare.Rule) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "AAA", Destination: "BBB", Class: class, Basis: basis, OneWay: usd(cents), Rule: r, Directional: true}
	}
	return &fare.Filing{Filed: []fare.Fare{
		mk("J", "JOW", 120000, fare.Rule{Refundable: true}),
		mk("D", "DA3", 80000, fare.Rule{AdvancePurchaseDays: 3, ChangeFee: usd(15000)}),
		mk("W", "WOW", 126000, fare.Rule{Refundable: true}),
		mk("T", "TA21", 36000, fare.Rule{AdvancePurchaseDays: 21, ChangeFee: usd(15000)}),
		mk("Y", "YOW", 72000, fare.Rule{Refundable: true}),
		mk("V", "VA21", 20000, fare.Rule{AdvancePurchaseDays: 21, ChangeFee: usd(15000)}),
	}}
}

// long is a flight of 480 minutes on a Boeing 787-9.
func long() *world.Manifest {
	f := flight("0001", "AAA", "BBB", 8*60, 16*60, 120)
	f.Equipment = "789"
	return &world.Manifest{Flights: []world.Flight{f}}
}

// who is a traveller alone, 30 days out, who puts a worth on an hour of
// room and will pay a most. A most of 0 is any price.
func who(comfort, most int64) drawn {
	d := someone(30, 0.9)
	d.t.Comfort = comfort
	if most > 0 {
		d.t.Most = most
	}
	return d
}

// A traveller chooses a cabin. The flight is 480 minutes on a wide-body
// with 10 seats in business, 10 in premium economy and 100 in the main
// cabin. A seat of premium economy has the room of 1.5 main cabin seats
// and one of business the room of 4. So premium economy is worth 4 hours
// of room to a traveller and business 24. 30 days out the lowest fares
// are V at 200.00, T at 360.00 and D at 800.00.
//
//  1. An hour of room is worth nothing: V.
//  2. 35.00 an hour: premium economy is worth 140.00 and business 840.00.
//     T costs 220.00 in all and D costs -40.00: D.
//  3. 30.00 an hour: 120.00 and 720.00. D costs 80.00: D.
//  4. 24.00 an hour: 96.00 and 576.00. T costs 264.00 and D 224.00, both
//     over V's 200.00: V.
//  5. 50.00 an hour and 400.00 at most: D is over what the traveller will
//     pay. Premium economy is worth 200.00, so T costs 160.00: T.
//  6. On business, with an employer that pays for premium economy from
//     360 minutes, 10.00 an hour and 500.00 at most: premium economy is
//     worth 10 times 40.00. T costs -40.00: T.
//  7. With an employer that pays for business, 10.00 an hour and
//     1,000.00 at most: business is worth 10 times 240.00: D.
//  8. The same employer and 500.00 at most: D is over that. The employer
//     pays for premium economy too: T.
//  9. Nothing an hour and 150.00 at most: no fare.
//
// V sells 2 seats, T sells 3 and D sells 3: 8 seats and 3,880.00.
func TestATravellerChoosesACabin(t *testing.T) {
	paid := func(cabin string, most int64) drawn {
		d := who(1000, most)
		d.t.Kind, d.t.Paid, d.t.PaidFrom = market.Business, cabin, 360
		return d
	}
	pool := map[string][]drawn{"0001": {
		who(0, 0), who(3500, 0), who(3000, 0), who(2400, 0), who(5000, 40000),
		paid("W", 50000), paid("C", 100000), paid("C", 50000), who(0, 15000),
	}}
	on := map[string]int{"C": 10, "W": 10, "Y": 100}
	plan, each := handSold(t, long(), rm.New(), pool, func(o *Options) {
		o.Tariff, o.Rules = cabinFares(), nil
		o.Cabins = func(world.Flight) map[string]int { return on }
	})
	if plan.Sold != 8 || plan.Classes["V"] != 2 || plan.Classes["T"] != 3 || plan.Classes["D"] != 3 || plan.Fares != 388000 {
		t.Errorf("%d seats sold, V %d, T %d, D %d, fares %d; want 8, 2, 3, 3 and 388000", plan.Sold, plan.Classes["V"], plan.Classes["T"], plan.Classes["D"], plan.Fares)
	}
	want := map[string]CabinSales{
		"C": {Seats: 10, Limit: 10, Booked: 3, Fares: 240000},
		"W": {Seats: 10, Limit: 10, Booked: 3, Fares: 108000},
		"Y": {Seats: 100, Limit: 100, Booked: 2, Fares: 40000},
	}
	for comp, w := range want {
		if got := plan.Cabins[comp]; got != w {
			t.Errorf("cabin %s of the day: %+v, want %+v", comp, got, w)
		}
		if got := each["0001"].Cabins[comp]; got != w {
			t.Errorf("cabin %s of the flight: %+v, want %+v", comp, got, w)
		}
	}
	// An aircraft with no premium economy and no business: each traveller
	// is shown the main cabin alone. The 8 who will pay 200.00 buy V.
	plain, _ := handSold(t, long(), rm.New(), pool, func(o *Options) {
		o.Tariff, o.Rules = cabinFares(), nil
		o.Cabins = func(world.Flight) map[string]int { return map[string]int{"Y": 120} }
	})
	if plain.Sold != 8 || plain.Classes["V"] != 8 || plain.Fares != 160000 {
		t.Errorf("with 1 cabin: %d seats, %d in V, fares %d; want 8, 8 and 160000", plain.Sold, plain.Classes["V"], plain.Fares)
	}
}

// learnt sells the day 7 times with no offer. Each cabin of the flight
// then has its record. It sells the day 1 time more as the test asks.
func learnt(t *testing.T, on map[string]int, pool map[string][]drawn, change func(o *Options)) Plan {
	t.Helper()
	mem := rm.New()
	set := func(o *Options) {
		o.Tariff, o.Rules = cabinFares(), nil
		o.Cabins = func(world.Flight) map[string]int { return on }
	}
	for day := 0; day < rm.Warm; day++ {
		handSold(t, long(), mem, pool, set)
	}
	plan, _ := handSold(t, long(), mem, pool, func(o *Options) {
		set(o)
		if change != nil {
			change(o)
		}
	})
	return plan
}

// A carrier offers a seat in the next cabin in front for a price. The
// flight is as above. The offer is at half of the difference of the 2
// lowest fares, 2 days before departure: 0.5 x (360.00 - 200.00) = 80.00
// for a seat of premium economy, and 0.5 x (800.00 - 360.00) = 220.00 for
// a seat of business.
//
// Each day 8 travellers book 30 days out.
//
//   - 4 put no worth on room and buy V.
//   - One puts 22.00 on an hour. Premium economy is worth 88.00 and
//     business 528.00. T costs 272.00 and D costs 272.00, so V at 200.00
//     is bought. The seat in front for 80.00 is worth 88.00: this
//     traveller takes the offer.
//   - One puts 19.00 on an hour: the seat is worth 76.00, under its
//     price. No.
//   - One puts 23.00 on an hour: 92.00. This traveller takes the offer.
//   - One puts 45.00 on an hour and will pay 400.00 at most. T costs
//     180.00 in all and is bought. A seat of business is worth 900.00
//     more than this traveller's seat, and its price is 220.00. The fare
//     and the price are 580.00, over what the traveller will pay. No.
//
// The first 7 days make the record of each cabin, and a cabin with no
// record offers no seat. On the next day premium economy has 10 seats, 1
// booking and no booking still to come: 2 travellers move from the main
// cabin, and pay 160.00. The fares are 7 x 200.00 + 360.00 = 1,760.00
// with the offer and with none.
func TestACarrierSellsASeatInFrontBeforeTheDay(t *testing.T) {
	pool := map[string][]drawn{"0001": {
		who(0, 0), who(0, 0), who(0, 0), who(0, 0), who(2200, 0), who(1900, 0), who(2300, 0), who(4500, 40000),
	}}
	on := map[string]int{"C": 10, "W": 10, "Y": 100}
	offer := func(u rm.Upgrades) func(o *Options) {
		return func(o *Options) { o.Upgrades = func(string) rm.Upgrades { return u } }
	}
	none := learnt(t, on, pool, nil)
	if none.Upgrades != 0 || none.Sold != 8 || none.Fares != 176000 || none.Cabins["W"].Booked != 1 || none.Cabins["Y"].Booked != 7 {
		t.Fatalf("with no offer: %d upgrades, %d sold, fares %d, W %d and Y %d booked; want 0, 8, 176000, 1 and 7",
			none.Upgrades, none.Sold, none.Fares, none.Cabins["W"].Booked, none.Cabins["Y"].Booked)
	}
	with := learnt(t, on, pool, offer(rm.Upgrades{Price: 0.5, Days: 2}))
	if with.Upgrades != 2 || with.UpgradeCents != 16000 || with.ExtrasBy[extras.Upgrade] != 16000 || with.Fares != 176000 || with.Sold != 8 {
		t.Errorf("with the offer: %d upgrades for %d, extras %d, fares %d, %d sold; want 2, 16000, 16000, 176000 and 8",
			with.Upgrades, with.UpgradeCents, with.ExtrasBy[extras.Upgrade], with.Fares, with.Sold)
	}
	if w, y := with.Cabins["W"], with.Cabins["Y"]; w.Booked != 3 || w.Upgrades != 2 || w.UpgradeCents != 16000 || w.Fares != 36000 || y.Booked != 5 || y.Fares != 140000 {
		t.Errorf("with the offer premium economy is %+v and the main cabin %+v; want 3 booked with 2 upgrades, and 5 booked", w, y)
	}
	if c := with.Cabins["C"]; c.Booked != 0 || c.Upgrades != 0 {
		t.Errorf("business has %d booked and %d upgrades, want none", c.Booked, c.Upgrades)
	}
	// The carrier keeps 9 of the 10 seats of each cabin out of the
	// offer: premium economy has 1 booking, so no seat is offered.
	if kept := learnt(t, on, pool, offer(rm.Upgrades{Price: 0.5, Days: 2, Keep: 9})); kept.Upgrades != 0 {
		t.Errorf("with 9 seats kept the carrier sold %d upgrades, want 0", kept.Upgrades)
	}
	// With 8 seats kept, 1 seat is offered. The traveller who booked
	// first has it.
	if kept := learnt(t, on, pool, offer(rm.Upgrades{Price: 0.5, Days: 2, Keep: 8})); kept.Upgrades != 1 || kept.UpgradeCents != 8000 {
		t.Errorf("with 8 seats kept the carrier sold %d upgrades for %d, want 1 for 8000", kept.Upgrades, kept.UpgradeCents)
	}
	// An offer 40 days before departure is before each of the bookings,
	// which are 30 days out: nobody has it.
	if early := learnt(t, on, pool, offer(rm.Upgrades{Price: 0.5, Days: 40})); early.Upgrades != 0 {
		t.Errorf("an offer before the bookings sold %d upgrades, want 0", early.Upgrades)
	}
	// At 0.6 of the difference the seat is 96.00, over what it is worth
	// to each of the 3: nobody takes it.
	if dear := learnt(t, on, pool, offer(rm.Upgrades{Price: 0.6, Days: 2})); dear.Upgrades != 0 {
		t.Errorf("at 96.00 the carrier sold %d upgrades, want 0", dear.Upgrades)
	}
	// An offer with no price before the day sells none.
	if off := learnt(t, on, pool, offer(rm.Upgrades{CheckIn: 0.3})); off.Upgrades != 0 {
		t.Errorf("an offer at check-in alone sold %d upgrades before the day, want 0", off.Upgrades)
	}
}

// The offer leaves the seats that the cabin's own forecast still needs.
// Premium economy has 3 seats. Each day 2 travellers book T on the day
// before departure: they put 50.00 on an hour of room, so T at 360.00
// costs 160.00 in all, and they will pay 400.00 at most. Each day the 2
// travellers who would take the offer book 30 days out, as above.
//
// On the day of the offer premium economy has no booking, and its record
// expects 2 bookings still to come. 3 - 0 - 2 = 1 seat is offered. The
// traveller who booked first has it, and the 2 late travellers then fill
// the cabin.
func TestAnOfferLeavesTheSeatsThatTheForecastNeeds(t *testing.T) {
	late := func() drawn {
		d := who(5000, 40000)
		d.t.Lead = 1
		return d
	}
	t21 := cabinFares()
	for i := range t21.Filed {
		if t21.Filed[i].Class == "T" {
			// T with no advance purchase: it sells on the day before
			// departure.
			t21.Filed[i].Rule.AdvancePurchaseDays = 0
		}
	}
	pool := map[string][]drawn{"0001": {who(0, 0), who(2200, 0), who(2300, 0), late(), late()}}
	on := map[string]int{"C": 10, "W": 3, "Y": 100}
	mem := rm.New()
	sell := func(u *rm.Upgrades) Plan {
		plan, _ := handSold(t, long(), mem, pool, func(o *Options) {
			o.Tariff, o.Rules = t21, nil
			o.Cabins = func(world.Flight) map[string]int { return on }
			if u != nil {
				o.Upgrades = func(string) rm.Upgrades { return *u }
			}
		})
		return plan
	}
	for day := 0; day < rm.Warm; day++ {
		if p := sell(nil); p.Cabins["W"].Booked != 2 || p.Cabins["Y"].Booked != 3 {
			t.Fatalf("day %d with no offer: W %d and Y %d booked, want 2 and 3", day, p.Cabins["W"].Booked, p.Cabins["Y"].Booked)
		}
	}
	p := sell(&rm.Upgrades{Price: 0.5, Days: 2})
	if p.Upgrades != 1 || p.UpgradeCents != 8000 || p.Cabins["W"].Booked != 3 || p.Cabins["Y"].Booked != 2 || p.Sold != 5 {
		t.Errorf("the offer sold %d upgrades for %d, W has %d and Y %d booked, %d sold; want 1 for 8000, 3, 2 and 5",
			p.Upgrades, p.UpgradeCents, p.Cabins["W"].Booked, p.Cabins["Y"].Booked, p.Sold)
	}
}

// A main cabin sells on the empty seats in front, and the airport seats
// those passengers in front. The aircraft has 10 seats in each of
// business, premium economy and the main cabin. Each day 1 traveller
// books T 30 days out, and 12 want the main cabin 3 days out. Those 12
// will pay 750.00 at most: full fare in the main cabin is 720.00, and
// business 3 days out is 800.00.
//
// With no strategy the main cabin is full at 10, and 2 are turned away.
// The records then expect business empty and premium economy with 1
// booking: 10 + 9 = 19 seats empty in front. With an overflow of 1 the
// main cabin may hold 10 + 19 = 29 bookings in the last 7 days, and the
// 12 book. 12 passengers come for 10 seats. The 2 with no seat move up
// to premium economy, the nearest cabin in front, which has 9 free
// seats. Nobody is denied boarding.
//
// A carrier that moves no passenger to another cabin denies boarding to
// the 2.
func TestAMainCabinSellsOnTheEmptySeatsInFront(t *testing.T) {
	list := []drawn{who(4500, 40000)}
	for i := 0; i < 12; i++ {
		d := who(0, 75000)
		d.t.Lead = 3
		list = append(list, d)
	}
	pool := map[string][]drawn{"0001": list}
	on := map[string]int{"C": 10, "W": 10, "Y": 10}
	one := 1.0
	// The strategy has the overflow for each cabin: it is of the main
	// cabin alone, and premium economy keeps its limit of 10.
	over := func(o *Options) {
		o.CabinStrategy = func(world.Flight, string) rm.Strategy { return rm.Strategy{Overflow: &one} }
	}
	plain := learnt(t, on, pool, nil)
	if y := plain.Cabins["Y"]; y.Booked != 10 || y.Limit != 10 || y.Up != 0 || plain.Sold != 11 || plain.Up != 0 || plain.Denied != 0 {
		t.Fatalf("with no overflow the main cabin is %+v, %d sold, %d up, %d denied; want 10 booked of a limit of 10, 11 sold", y, plain.Sold, plain.Up, plain.Denied)
	}
	with := learnt(t, on, pool, over)
	if y := with.Cabins["Y"]; y.Booked != 12 || y.Limit != 29 || y.Up != 2 || y.Down != 0 || y.Denied != 0 {
		t.Errorf("with the overflow the main cabin is %+v; want 12 booked of a limit of 29, 2 up", y)
	}
	if w := with.Cabins["W"]; w.Limit != 10 || w.Booked != 1 {
		t.Errorf("with the overflow premium economy is %+v; want a limit of 10 and 1 booked", w)
	}
	if with.Sold != 13 || with.Up != 2 || with.Down != 0 || with.Denied != 0 || with.Boarded != 13 || with.Over != 19 {
		t.Errorf("with the overflow: %d sold, %d up, %d down, %d denied, %d boarded, %d over the seats; want 13, 2, 0, 0, 13 and 19",
			with.Sold, with.Up, with.Down, with.Denied, with.Boarded, with.Over)
	}
	stay := learnt(t, on, pool, func(o *Options) {
		over(o)
		o.Oversold = func(string) (bool, bool) { return false, false }
	})
	if y := stay.Cabins["Y"]; y.Up != 0 || y.Denied != 2 || stay.Denied != 2 || stay.Boarded != 11 {
		t.Errorf("a carrier that moves nobody: the main cabin %+v, %d denied, %d boarded; want 2 denied and 11 boarded", y, stay.Denied, stay.Boarded)
	}
}

// A passenger in a brand that earns no miles has no offer of a seat in
// front. The carrier sells the main cabin as 3 brands, with Basic at 0.2
// of the lowest regular fare under the fare as filed: V is 160.00 in
// Basic and 200.00 in Main. The offer is 80.00 for a seat of premium
// economy, as above.
//
//   - 2 travellers put 22.00 and 23.00 on an hour of room and no cost on a
//     change. Each buys Basic, and has no offer.
//   - One puts 22.00 on an hour and 200.00 on a change. Basic has no
//     change at all, which costs this traveller 400.00, and Main has a
//     change fee, which costs 200.00. Main costs 400.00 in all and Basic
//     560.00: Main. The seat in front is worth 88.00 to this traveller,
//     who takes the offer.
//
// The carrier sells 1 upgrade for 80.00.
func TestAPassengerInABasicBrandHasNoOffer(t *testing.T) {
	careful := who(2200, 0)
	careful.t.ChangeCost = 20000
	pool := map[string][]drawn{"0001": {who(0, 0), who(2200, 0), who(2300, 0), careful}}
	on := map[string]int{"C": 10, "W": 10, "Y": 100}
	plan := learnt(t, on, pool, func(o *Options) {
		o.Upgrades = func(string) rm.Upgrades { return rm.Upgrades{Price: 0.5, Days: 2} }
		o.Brands = func(string) brand.Ladder { return laddered(-0.2, 1.75) }
	})
	if plan.Brands["BASIC"].Seats != 3 || plan.Brands["MAIN"].Seats != 1 {
		t.Fatalf("the brands sold are %+v, want 3 seats in Basic and 1 in Main", plan.Brands)
	}
	if plan.Upgrades != 1 || plan.UpgradeCents != 8000 || plan.Cabins["W"].Booked != 1 {
		t.Errorf("the carrier sold %d upgrades for %d, and premium economy has %d booked; want 1 for 8000, and 1", plan.Upgrades, plan.UpgradeCents, plan.Cabins["W"].Booked)
	}
}

// A main cabin sells on the empty seats in front in the last 7 days of
// the window alone. The aircraft and the strategy are those of the test
// above. Each day 1 traveller books T 30 days out, and 12 want the main
// cabin 10 days out, at full fare. The main cabin's limit 10 days out is
// its 10 seats, with the overflow and with none: 10 book, 2 are turned
// away, and nobody is seated in front.
func TestAMainCabinSellsOnTheEmptySeatsInTheLastDaysAlone(t *testing.T) {
	list := []drawn{who(4500, 40000)}
	for i := 0; i < 12; i++ {
		d := who(0, 75000)
		d.t.Lead = 10
		list = append(list, d)
	}
	one := 1.0
	plan := learnt(t, map[string]int{"C": 10, "W": 10, "Y": 10}, map[string][]drawn{"0001": list}, func(o *Options) {
		o.CabinStrategy = func(_ world.Flight, cabin string) rm.Strategy {
			if cabin == "Y" {
				return rm.Strategy{Overflow: &one}
			}
			return rm.Strategy{}
		}
	})
	if y := plan.Cabins["Y"]; y.Booked != 10 || y.Up != 0 || plan.Up != 0 || plan.Sold != 11 {
		t.Errorf("10 days out the main cabin is %+v, with %d sold and %d moved up; want 10 booked, 11 sold and nobody moved", y, plan.Sold, plan.Up)
	}
}
