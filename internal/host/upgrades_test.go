package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/pnl"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// The seats in front that a carrier sells when check-in closes. The
// aircraft has 4 seats in business and 8 in the main cabin, and the
// flight is 150 minutes. FRNT is booked in business. The lowest fare of
// the main cabin is 200.00 and of business 520.00, so a seat in front is
// 0.5 x 320.00 = 160.00, before the day and at check-in. A seat in front
// adds the room of half a main cabin seat for 2.5 hours: it is worth
// 1.25 hours of room.
//
// 6 passengers of the main cabin have checked in, in this order. Each
// has a place among the travellers in the order of what an hour of room
// is worth, and the mean worth is 180.00.
//
//   - EARL booked 30 days out and had the offer before the day at
//     160.00. EARL did not take it, so an hour is worth less than 128.00
//     to EARL: at the place 0.99 among those travellers it is worth
//     126.14, and the seat 157.68. No.
//   - LATE booked 1 day out, after the day of the offer, at the place
//     0.98: an hour is worth 704.16 and the seat 880.21. Yes.
//   - LATF booked 2 days out, which is the day of the offer, and had
//     the offer. At the place 0.99 among the travellers who did not take
//     it the seat is worth 157.68, as to EARL. No.
//   - LATG booked on the day at the place 0.99: 828.93 and 1,036.16.
//     Yes.
//   - BASC booked 1 day out at the place 0.99, in the basic brand, which
//     has no offer. No.
//   - GOLD is a Gold member who booked 30 days out at the place 0.5
//     among the travellers who did not take the offer: an hour is worth
//     52.85 and the seat 66.07. No.
//
// The figures are for a mean worth of 180.00 an hour. Until 27 December
// 2026 the mean was 35.00, and the same passengers bought.
//
// The carrier sells 2 seats for 320.00, and GOLD then has the last free
// seat of business for standing.
func TestTheSeatsSoldAtCheckIn(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 750, BlockMin: 150}
	key := flightKey(f, day)
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class string, cents int64) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "XAA", Destination: "XBB", Class: class, Basis: class + "OW", OneWay: usd(cents), Directional: true}
	}
	filed := &fare.Filing{Filed: []fare.Fare{mk("J", 120000), mk("D", 52000), mk("Y", 72000), mk("V", 20000)}}
	// UNKN has a record whose day of booking the carrier does not know,
	// and checks in last. Such a passenger counts as one who had the
	// offer before the day: at the place 0.99 among the travellers who
	// did not take it, the seat is worth 157.68, and UNKN does not buy
	// it at 160.00. Among each of the travellers it is worth 1,036.16.
	places := map[string]float64{"EARL": 0.99, "LATE": 0.98, "LATF": 0.99, "LATG": 0.99, "BASC": 0.99, "GOLD": 0.5, "FRNT": 0.5, "UNKN": 0.99}
	run := func(offer rm.Upgrades, expected float64) (*Tenant, map[string]string) {
		st := dcs.NewStation("UA")
		st.Fleet = &dcs.FleetData{DefaultType: "SMALL", Types: map[string]*dcs.AircraftType{"SMALL": {
			Code: "SMALL", DOW: 1000, MZFW: 5000, MTOW: 6000, MLW: 5500, RefArm: 5, C: 100, K: 50, LEMAC: 4, MAC: 2, FwdMAC: 10, AftMAC: 90, FuelArm: 5,
			Cabin: dcs.CabinLayout{Sections: []dcs.Section{
				{Compartment: "C", FromRow: 1, ToRow: 2, Letters: "AC"},
				{Compartment: "Y", FromRow: 3, ToRow: 6, Letters: "AC"},
			}},
			Compartments: []dcs.Compartment{{Name: "1", Max: 500, Arm: 4}},
			Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 5}},
		}}}
		st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "SMALL", Dest: "XBB"}, true }
		tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, DCS: st, loyal: true, brands: brand.Default, tariff: filed,
			legBrand:    map[string]map[string]string{brandKey(f): {"BBB005": "BASIC", "GGG006": "MAIN", "EEE001": "MAIN", "LLL002": "MAIN", "LLL003": "MAIN", "LLL004": "MAIN", "UUU007": "MAIN"}},
			legBooked:   map[string]map[string]int{brandKey(f): {"EEE001": 30, "LLL002": 1, "LLL003": 2, "LLL004": 0, "BBB005": 1, "GGG006": 30}},
			upgradeDraw: func(p *dcs.Passenger) float64 { return places[p.Surname] },
			toCome:      func(world.Flight, time.Time, string) float64 { return expected },
		}
		tn.SetCabinPolicy(func() CabinPolicy { return CabinPolicy{Up: true, Down: true, Upgrades: offer} })
		m, err := pnl.Parse(strings.Join([]string{
			"PNL", "UA0100/26NOV XAA PART1", "-XBB001C",
			"1FRNT/FAYMS .L/FFF000",
			"-XBB007Y",
			"1EARL/EDMR .L/EEE001",
			"1LATE/LEOMR .L/LLL002",
			"1LATF/LIVMS .L/LLL003",
			"1LATG/LENMR .L/LLL004",
			"1BASC/BEAMS .L/BBB005",
			"1GOLD/GUSMR .L/GGG006 .R/FQTV UA " + numberOf(t, loyalty.Gold),
			"1UNKN/UMAMS .L/UUU007",
			"ENDPNL",
		}, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ApplyNameList(ctx, m); err != nil {
			t.Fatal(err)
		}
		for _, loc := range []string{"FFF000", "EEE001", "LLL002", "LLL003", "LLL004", "BBB005", "GGG006", "UUU007"} {
			if _, err := st.Accept(ctx, key, dcs.AcceptRequest{Locator: loc}); err != nil {
				t.Fatalf("%s: %v", loc, err)
			}
		}
		if _, _, err := st.CloseCheckIn(ctx, key); err != nil {
			t.Fatal(err)
		}
		tn.frontSeats(ctx, f, day, key)
		fl, err := st.Flight(key)
		if err != nil {
			t.Fatal(err)
		}
		how := map[string]string{}
		for _, p := range fl.Passengers {
			how[p.Surname] = p.Compartment + "/" + string(p.Moved)
		}
		return tn, how
	}
	check := func(name string, tn *Tenant, how map[string]string, sold int, cents int64, given int, want map[string]string) {
		t.Helper()
		money, units := tn.Extras()
		if tn.UpgradesSold() != sold || units[extras.Upgrade] != sold || money[extras.Upgrade] != cents {
			t.Errorf("%s: %d seats sold, %d in the extras for %d cents; want %d for %d", name, tn.UpgradesSold(), units[extras.Upgrade], money[extras.Upgrade], sold, cents)
		}
		got := 0
		for _, n := range tn.Upgrades() {
			got += n
		}
		if got != given {
			t.Errorf("%s: %d seats given to members, want %d", name, got, given)
		}
		for who, where := range want {
			if how[who] != where {
				t.Errorf("%s: %s is in %q (the cabin and the cause of the move), want %q", name, who, how[who], where)
			}
		}
	}
	// The default offer: the seat at 1 price before the day and at
	// check-in, and the passenger who pays before the member.
	tn, how := run(rm.DefaultUpgrades(), 0)
	check("the default offer", tn, how, 2, 32000, 1, map[string]string{"FRNT": "C/", "EARL": "Y/", "LATE": "C/paid", "LATF": "Y/", "LATG": "C/paid", "BASC": "Y/", "GOLD": "C/standing", "UNKN": "Y/"})
	// The forecast of business still expects 2 bookings today: 3 free
	// seats less 2 is 1 seat to sell. LATE has it. The member then has a
	// seat that the forecast kept, because no booking comes after
	// check-in closes.
	tn, how = run(rm.DefaultUpgrades(), 2)
	check("2 bookings still expected", tn, how, 1, 16000, 1, map[string]string{"LATE": "C/paid", "LATG": "Y/", "GOLD": "C/standing"})
	// The forecast expects 1.2 bookings: 2 seats are kept, as for 2.
	tn, how = run(rm.DefaultUpgrades(), 1.2)
	check("1.2 bookings still expected", tn, how, 1, 16000, 1, map[string]string{"LATE": "C/paid", "LATG": "Y/"})
	// The carrier keeps 3 seats out of the offer: none is sold.
	tn, how = run(rm.Upgrades{Price: 0.5, Days: 2, CheckIn: 0.5, Keep: 3, First: rm.PaidFirst}, 0)
	check("3 seats kept", tn, how, 0, 0, 1, map[string]string{"LATE": "Y/", "LATG": "Y/", "GOLD": "C/standing"})
	// At 0.3 of the difference the seat is 96.00 at check-in. It is worth
	// that to EARL (157.68), to LATE and to LATF (157.68). They have the
	// 3 free seats in the order of check-in, and the member has none.
	tn, how = run(rm.Upgrades{Price: 0.5, Days: 2, CheckIn: 0.3, First: rm.PaidFirst}, 0)
	check("0.3 at check-in", tn, how, 3, 28800, 0, map[string]string{"EARL": "C/paid", "LATE": "C/paid", "LATF": "C/paid", "LATG": "Y/", "GOLD": "Y/"})
	// The member first: GOLD has a seat, and LATE and LATG buy the 2
	// that are left.
	tn, how = run(rm.Upgrades{Price: 0.5, Days: 2, CheckIn: 0.5, First: rm.StandingFirst}, 0)
	check("the member first", tn, how, 2, 32000, 1, map[string]string{"GOLD": "C/standing", "LATE": "C/paid", "LATG": "C/paid"})
	// The member first at 0.3: GOLD, then EARL and LATE. LATF has no
	// seat.
	tn, how = run(rm.Upgrades{Price: 0.5, Days: 2, CheckIn: 0.3, First: rm.StandingFirst}, 0)
	check("the member first at 0.3", tn, how, 2, 19200, 1, map[string]string{"GOLD": "C/standing", "EARL": "C/paid", "LATE": "C/paid", "LATF": "Y/"})
	// No price at check-in: nothing is sold, and the member has a seat.
	tn, how = run(rm.Upgrades{Price: 0.5, Days: 2, First: rm.PaidFirst}, 0)
	check("no offer at check-in", tn, how, 0, 0, 1, map[string]string{"LATE": "Y/", "GOLD": "C/standing"})
	// No offer before the day, and 160.00 at check-in: nobody had an
	// offer, so the place of EARL and of LATF is among each of the
	// travellers: 828.93 an hour and 1,036.16 for the seat. EARL, LATE and
	// LATF have the 3 seats in the order of check-in, and LATG has none.
	// GOLD is at the place 0.5 among each of the travellers: 124.77 an
	// hour and 155.96 for the seat, which is under 160.00.
	tn, how = run(rm.Upgrades{CheckIn: 0.5, First: rm.PaidFirst}, 0)
	check("no offer before the day", tn, how, 3, 48000, 0, map[string]string{"EARL": "C/paid", "LATE": "C/paid", "LATF": "C/paid", "LATG": "Y/", "GOLD": "Y/"})
}

// A passenger who flew in another cabin than the booked one for want of
// a seat is in the carrier's list of the day, and a passenger who bought
// the seat or has it for standing is not.
// The seats sold at check-in on an aircraft with 3 cabins. A 787-9 of
// this test has 2 seats in business, 1 in premium economy and 8 in the
// main cabin, and flies 2.5 hours. Business has the room of 4 main
// cabin seats and premium economy of 1.5, so a seat in business adds 2.5
// to a seat in premium economy.
//
// The lowest fares are 2,000.00 in business and 1,000.00 in premium
// economy: a seat in business is 0.5 of the difference, 500.00, to a
// passenger of premium economy. 2 passengers are booked in premium
// economy and the carrier moves no passenger up for want of a seat.
// WONE checks in first and has the seat. WTWO has none, and sits in the
// main cabin when check-in closes.
//
//   - Each of the 2 is at the place 0.99 among each of the travellers:
//     828.93 an hour, multiplied by 2.5 hours and by 2.5, is 5,180.82
//     for the seat. WONE buys it for 500.00.
//   - WTWO does not sit in premium economy. The offer of business is to
//     the passengers who sit in the cabin behind it, so WTWO has no
//     offer: at the price of premium economy to business, WTWO would
//     leave a main cabin seat for 500.00 that 1,000.00 does not buy.
//   - MAIN is in the main cabin at the place 0.99. A seat in premium
//     economy adds 0.5: 828.93 multiplied by 2.5 and by 0.5 is 1,036.16,
//     and the seat is 0.5 of 1,000.00 less 200.00, which is 400.00. MAIN
//     would buy it. Premium economy had no free seat when check-in
//     closed, and a cabin sells the seats that were free then: the seat
//     that WONE left is not in the offer, and MAIN stays.
func TestTheSeatsSoldAtCheckInOnThreeCabins(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0900", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 750, BlockMin: 150, Equipment: "789"}
	key := flightKey(f, day)
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class string, cents int64) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "XAA", Destination: "XBB", Class: class, Basis: class + "OW", OneWay: usd(cents), Directional: true}
	}
	filed := &fare.Filing{Filed: []fare.Fare{mk("J", 300000), mk("D", 200000), mk("W", 100000), mk("Y", 72000), mk("V", 20000)}}
	st := dcs.NewStation("UA")
	st.Fleet = &dcs.FleetData{DefaultType: "789", Types: map[string]*dcs.AircraftType{"789": {
		Code: "789", DOW: 1000, MZFW: 5000, MTOW: 6000, MLW: 5500, RefArm: 5, C: 100, K: 50, LEMAC: 4, MAC: 2, FwdMAC: 10, AftMAC: 90, FuelArm: 5,
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{
			{Compartment: "C", FromRow: 1, ToRow: 1, Letters: "AC"},
			{Compartment: "W", FromRow: 2, ToRow: 2, Letters: "A"},
			{Compartment: "Y", FromRow: 3, ToRow: 6, Letters: "AC"},
		}},
		Compartments: []dcs.Compartment{{Name: "1", Max: 500, Arm: 4}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 5}},
	}}}
	st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "789", Dest: "XBB"}, true }
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, DCS: st, brands: brand.Default, tariff: filed,
		legBooked:   map[string]map[string]int{brandKey(f): {"WWW001": 0, "WWW002": 0, "YYY003": 0}},
		upgradeDraw: func(*dcs.Passenger) float64 { return 0.99 },
		toCome:      func(world.Flight, time.Time, string) float64 { return 0 },
	}
	tn.SetCabinPolicy(func() CabinPolicy {
		return CabinPolicy{Up: false, Down: true, Upgrades: rm.Upgrades{CheckIn: 0.5, First: rm.PaidFirst}}
	})
	st.OtherCabins = tn.otherCabins
	m, err := pnl.Parse(strings.Join([]string{
		"PNL", "UA0900/26NOV XAA PART1", "-XBB002W",
		"1WONE/WILMR .L/WWW001",
		"1WTWO/WYNMS .L/WWW002",
		"-XBB001Y",
		"1MAIN/MAYMS .L/YYY003",
		"ENDPNL",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyNameList(ctx, m); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []string{"WWW001", "WWW002", "YYY003"} {
		if _, err := st.Accept(ctx, key, dcs.AcceptRequest{Locator: loc}); err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
	}
	if _, _, err := st.CloseCheckIn(ctx, key); err != nil {
		t.Fatal(err)
	}
	before, err := st.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range before.Passengers {
		if p.Surname == "WTWO" && (p.Compartment != "Y" || p.DowngradedFrom != "W" || p.Booked() != "W" || p.Status != dcs.StatusAccepted) {
			t.Fatalf("before the offer WTWO is %s in cabin %s, booked in %s, moved from %q: want accepted in Y from W", p.Status, p.Compartment, p.Booked(), p.DowngradedFrom)
		}
	}
	tn.frontSeats(ctx, f, day, key)
	fl, err := st.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	how := map[string]string{}
	for _, p := range fl.Passengers {
		how[p.Surname] = p.Compartment + "/" + string(p.Moved)
	}
	money, units := tn.Extras()
	if tn.UpgradesSold() != 1 || units[extras.Upgrade] != 1 || money[extras.Upgrade] != 50000 {
		t.Errorf("%d seats sold, %d in the extras for %d cents; want 1 for 50000", tn.UpgradesSold(), units[extras.Upgrade], money[extras.Upgrade])
	}
	for who, where := range map[string]string{"WONE": "C/paid", "WTWO": "Y/oversold", "MAIN": "Y/"} {
		if how[who] != where {
			t.Errorf("%s is in %q (the cabin and the cause of the move), want %q", who, how[who], where)
		}
	}
}

// A passenger whom the airport moved up for want of a seat has no offer
// of the next cabin. The 787-9 of the test above has 2 seats in each of
// its 3 cabins here, and 3 passengers are booked in the main cabin. The
// carrier moves a passenger up for want of a seat: YTRE checks in last
// and sits in premium economy.
//
// The offer of business is to the passengers who booked premium economy
// and sit in it. Its price is 0.5 of the difference between the lowest
// fares of those 2 cabins, 500.00. YTRE paid a fare of the main cabin,
// and that price is not YTRE's: at the place 0.99 the seat in business
// is worth 5,180.82 to YTRE, who would take it for 500.00 where the
// difference from the main cabin's lowest fare is 1,800.00. So no seat is
// sold. The 2 passengers who sit in the main cabin are at the place 0.5:
// an hour is worth 124.77, and the free seat of premium economy 155.96.
// It costs 400.00, and they do not buy it.
func TestAPassengerMovedUpForWantOfASeatHasNoOfferOfTheNextCabin(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0901", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 750, BlockMin: 150, Equipment: "789"}
	key := flightKey(f, day)
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class string, cents int64) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "XAA", Destination: "XBB", Class: class, Basis: class + "OW", OneWay: usd(cents), Directional: true}
	}
	filed := &fare.Filing{Filed: []fare.Fare{mk("J", 300000), mk("D", 200000), mk("W", 100000), mk("Y", 72000), mk("V", 20000)}}
	st := dcs.NewStation("UA")
	st.Fleet = &dcs.FleetData{DefaultType: "789", Types: map[string]*dcs.AircraftType{"789": {
		Code: "789", DOW: 1000, MZFW: 5000, MTOW: 6000, MLW: 5500, RefArm: 5, C: 100, K: 50, LEMAC: 4, MAC: 2, FwdMAC: 10, AftMAC: 90, FuelArm: 5,
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{
			{Compartment: "C", FromRow: 1, ToRow: 1, Letters: "AC"},
			{Compartment: "W", FromRow: 2, ToRow: 2, Letters: "AC"},
			{Compartment: "Y", FromRow: 3, ToRow: 3, Letters: "AC"},
		}},
		Compartments: []dcs.Compartment{{Name: "1", Max: 500, Arm: 4}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 3, Arm: 5}},
	}}}
	st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "789", Dest: "XBB"}, true }
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, DCS: st, brands: brand.Default, tariff: filed,
		legBooked: map[string]map[string]int{brandKey(f): {"YYY001": 0, "YYY002": 0, "YYY003": 0}},
		upgradeDraw: func(p *dcs.Passenger) float64 {
			if p.Surname == "YTRE" {
				return 0.99
			}
			return 0.5
		},
		toCome: func(world.Flight, time.Time, string) float64 { return 0 },
	}
	tn.SetCabinPolicy(func() CabinPolicy {
		return CabinPolicy{Up: true, Down: true, Upgrades: rm.Upgrades{CheckIn: 0.5, First: rm.PaidFirst}}
	})
	st.OtherCabins = tn.otherCabins
	m, err := pnl.Parse(strings.Join([]string{
		"PNL", "UA0901/26NOV XAA PART1", "-XBB003Y",
		"1YONE/YANMR .L/YYY001",
		"1YTWO/YULMS .L/YYY002",
		"1YTRE/YVEMS .L/YYY003",
		"ENDPNL",
	}, "\n"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyNameList(ctx, m); err != nil {
		t.Fatal(err)
	}
	for _, loc := range []string{"YYY001", "YYY002", "YYY003"} {
		if _, err := st.Accept(ctx, key, dcs.AcceptRequest{Locator: loc}); err != nil {
			t.Fatalf("%s: %v", loc, err)
		}
	}
	if _, _, err := st.CloseCheckIn(ctx, key); err != nil {
		t.Fatal(err)
	}
	before, err := st.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range before.Passengers {
		if p.Surname == "YTRE" && (p.Compartment != "W" || p.UpgradedFrom != "Y" || p.Booked() != "Y" || p.Moved != dcs.MoveOversold || p.Status != dcs.StatusAccepted) {
			t.Fatalf("before the offer YTRE is %s in cabin %s, booked in %s, moved %q from %q: want accepted in W from Y for want of a seat", p.Status, p.Compartment, p.Booked(), p.Moved, p.UpgradedFrom)
		}
	}
	tn.frontSeats(ctx, f, day, key)
	fl, err := st.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	how := map[string]string{}
	for _, p := range fl.Passengers {
		how[p.Surname] = p.Compartment + "/" + string(p.Moved)
	}
	money, units := tn.Extras()
	if tn.UpgradesSold() != 0 || units[extras.Upgrade] != 0 || money[extras.Upgrade] != 0 {
		t.Errorf("%d seats sold, %d in the extras for %d cents; want none", tn.UpgradesSold(), units[extras.Upgrade], money[extras.Upgrade])
	}
	for who, where := range map[string]string{"YONE": "Y/", "YTWO": "Y/", "YTRE": "W/oversold"} {
		if how[who] != where {
			t.Errorf("%s is in %q (the cabin and the cause of the move), want %q", who, how[who], where)
		}
	}
}

func TestThePassengersMovedForWantOfASeat(t *testing.T) {
	leg := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB"}
	fl := &dcs.Flight{Passengers: []*dcs.Passenger{
		{ID: 1, Class: "K", Compartment: "W", UpgradedFrom: "Y", Moved: dcs.MoveOversold, Status: dcs.StatusBoarded},
		{ID: 2, Class: "J", Compartment: "Y", DowngradedFrom: "C", Moved: dcs.MoveEquipment, Status: dcs.StatusBoarded},
		{ID: 3, Class: "K", Compartment: "C", UpgradedFrom: "Y", Moved: dcs.MovePaid, Status: dcs.StatusBoarded},
		{ID: 4, Class: "K", Compartment: "C", UpgradedFrom: "Y", Moved: dcs.MoveStanding, Status: dcs.StatusBoarded},
		{ID: 5, Class: "J", Compartment: "Y", DowngradedFrom: "C", Moved: dcs.MoveOversold, Status: dcs.StatusNoShow},
		{ID: 6, Class: "K", Compartment: "Y", Status: dcs.StatusBoarded},
	}}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}}
	tn.noteMoved(leg, fl)
	got := tn.CabinMoves()
	if len(got) != 2 || got[0].Down() || got[0].From != "Y" || got[0].To != "W" || got[0].Cause != dcs.MoveOversold || got[0].Class != "K" ||
		!got[1].Down() || got[1].From != "C" || got[1].To != "Y" || got[1].Cause != dcs.MoveEquipment {
		t.Errorf("the moves of the day are %+v; want 1 up from Y to W and 1 down from C to Y", got)
	}
	// The note of the flight says each move: the cabins from the front,
	// how many, and why. 2 more passengers of the main cabin flew in
	// premium economy, and 1 of first flew in business on another
	// aircraft. A flight with no move, and the same number from another
	// airport, have no note.
	tn.noteMoved(leg, &dcs.Flight{Passengers: []*dcs.Passenger{
		{ID: 7, Class: "M", Compartment: "W", UpgradedFrom: "Y", Moved: dcs.MoveOversold, Status: dcs.StatusBoarded},
		{ID: 8, Class: "Q", Compartment: "W", UpgradedFrom: "Y", Moved: dcs.MoveOversold, Status: dcs.StatusBoarded},
		{ID: 9, Class: "F", Compartment: "C", DowngradedFrom: "F", Moved: dcs.MoveEquipment, Status: dcs.StatusBoarded},
	}})
	const note = "1 from first to business: another aircraft has the flight; 1 from business to the main cabin: another aircraft has the flight; 3 from the main cabin to premium economy: the cabin had no seat"
	if got := tn.MovedNote(leg); got != note {
		t.Errorf("the note of the flight's moves:\n got %q\nwant %q", got, note)
	}
	if got := tn.MovedNote(world.Flight{Carrier: "UA", Number: "0100", From: "XBB", To: "XAA"}); got != "" {
		t.Errorf("the flight from the other airport has the note %q", got)
	}
	if got := tn.MovedNote(world.Flight{Carrier: "UA", Number: "0200", From: "XAA", To: "XBB"}); got != "" {
		t.Errorf("another flight from the airport has the note %q", got)
	}
	// The order of the cabins for a passenger with no seat, by the
	// carrier's policy.
	p := &dcs.Passenger{Compartment: "W"}
	for _, c := range []struct {
		up, down bool
		want     string
	}{{true, true, "C F Y"}, {true, false, "C F"}, {false, false, ""}, {false, true, "Y"}} {
		tn.SetCabinPolicy(func() CabinPolicy { return CabinPolicy{Up: c.up, Down: c.down} })
		if got := strings.Join(tn.otherCabins(nil, p), " "); got != c.want {
			t.Errorf("up %v, down %v: a passenger of premium economy is tried in %q, want %q", c.up, c.down, got, c.want)
		}
	}
	tn.SetCabinPolicy(nil)
	if got := strings.Join(tn.otherCabins(nil, p), " "); got != "C F Y" {
		t.Errorf("with no policy a passenger of premium economy is tried in %q, want C F Y", got)
	}
	// A wide-body gives no seat for standing, and an aircraft with 2
	// cabins gives the cabin in front.
	if got := standingCabin("789", []string{"C", "W", "Y"}); got != "" {
		t.Errorf("a member moves into %q on a 787-9, want no cabin", got)
	}
	if got := standingCabin("320", []string{"C", "Y"}); got != "C" {
		t.Errorf("a member moves into %q on an A320, want C", got)
	}
	if got := standingCabin("AT7", []string{"Y"}); got != "" {
		t.Errorf("a member moves into %q on an aircraft with 1 cabin", got)
	}
	if low := lowestOf(map[string]int64{"J": 120000, "D": 52000, "Y": 72000, "V": 20000, "N": 0}, "C"); low != 52000 {
		t.Errorf("the lowest fare of business is %d, want 52000", low)
	}
	if low := lowestOf(map[string]int64{"Y": 72000, "V": 20000, "N": 0}, "Y"); low != 20000 {
		t.Errorf("the lowest fare of the main cabin is %d, want 20000: a class with no fare is no fare", low)
	}
}
