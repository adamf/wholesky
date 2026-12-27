package sim

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	jd "github.com/adamf/jetway/pkg/dispatch"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// From the release of a flight to the bags that it leaves. The world is
// the one of the routings, on real sockets. BA0700 is an Airbus A320 that
// flies 7,000 km from XAA to XBB at 1140, under the European scheme. BA
// is a network carrier, and its A320 has 150 seats: 12 in business and
// 138 in the main cabin (internal/cabins). The figures of the type are
// for its 180 seats, and a cabin with fewer seats is lighter by a tenth
// of the difference: 30 seats fewer of 180 take 1 part in 60 from each
// figure. The figures of TestTheReleaseOfAFlightAndItsFuelLine,
// multiplied by 59/60, are 2,260.5 kg an hour in the cruise and 1,921.4
// in a hold, 750.9 kg for the climb, 12.345 kg for a minute of taxi, and
// 0.03425 of each kilogram for each hour to carry it.
//
// The route is 7,350 km and 8.866 hours: 750.9 + 2,260.5 x 8.866 = 20,793
// kg by the table. The alternate is XHB, 433 km from XBB: 750.9 + 2,260.5
// x 0.5484 = 1,991 kg, which cost 614 kg to carry with the 5 % of that
// fuel. The trip is 21,407 kg, the contingency 5 % of it, 1,071 kg, and
// the final reserve half an hour of the hold, 961 kg. With 136 kg for 11
// minutes of taxi the flight has 25,566 kg at its gate, which is 3,720 kg
// more than its tanks hold, and 25,430 kg at its take-off.
//
// The aircraft is 42,600 kg, and a passenger is 84 kg with 16 kg of
// bags. The distribution systems have sold 100 seats: 8,400 kg of
// passengers and 1,600 kg of bags. With no cargo and no bags the flight
// takes off at 76,430 kg, which leaves 1,570 kg under its limit of 78,000
// kg. The flight leaves all its cargo and 30 kg of bags. The station
// takes a bag as 20 kg, so the hold leaves 2 bags: the last 2 tags.
//
// Until 27 December 2026 the aircraft had the 180 seats of its type. The
// trip was 21,780 kg and the take-off 25,871 kg, and with 96 seats sold
// the flight left 71 kg of bags, which were 4 bags. The aircraft with
// 150 seats takes off with 441 kg less fuel. 96 passengers and their bags
// are then 1,906 kg under the limit with 1,536 kg of bags, and the flight
// leaves none: so the test sells 100 seats.
//
// BA's own book has 24 of those passengers, 1 in each booking, and the
// passengers who come check in with their bags. The sortation system
// reports the hold without the last 2 tags. At the door those 2 bags are
// bags of passengers on board that the hold did not report, and they go
// on BA0102, the next flight to XBB, as each bag that misses its flight.
func TestTheBagsThatAReleaseLeavesAreRushed(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, ba, f := releasedBA0700(ctx, t, 100)
	day := s.BookingDate
	cargo, mail := host.DeadLoad(f, day)
	rel := s.given(f)
	if rel == nil || rel.rules != "CAT.OP.MPA.181" || rel.alt != "XHB" || rel.trip != 21407 || rel.contingency != 1071 || rel.alternate != 1991 || rel.reserve != 961 || rel.block != 25566 || rel.takeOff != 25430 {
		t.Fatalf("the fuel of BA0700: %+v\nwant 21,407 kg of trip, 1,071 of contingency, 1,991 to XHB, 961 of reserve, 25,566 at the gate and 25,430 at the take-off", rel)
	}
	// With no fuel the flight is the aircraft, 100 passengers and their
	// bags less the 30 kg that it leaves: 42,600 + 10,000 - 30 = 52,570 kg.
	if rel.passengers != 100 || rel.cargoLeft != int32(cargo+mail) || rel.cargo != 0 || rel.bagsLeft != 30 || rel.zeroFuel != 52570 {
		t.Fatalf("the release of BA0700: %+v\nwant 100 passengers, all %d kg of cargo and 30 kg of bags left, and 52,570 kg with no fuel", rel, cargo+mail)
	}
	if want := []jd.Excess{{Limit: jd.LimitFuel, Kg: 3720}}; fmt.Sprint(rel.over) != fmt.Sprint(want) {
		t.Errorf("BA0700 is over %v, want %v", rel.over, want)
	}

	// The ground story of the departure: the counter, the gate, the report
	// of the hold and the door.
	key, tags, kg := boardedBA0700(ctx, t, ba, f, day)
	loaded, left := tags[:len(tags)-2], tags[len(tags)-2:]
	if err := ba.ReportBags(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	fl, err := ba.DCS.Flight(key)
	if err != nil || fl.Reconciliation == nil || fl.Load == nil {
		t.Fatalf("BA0700 after the door: %v, %+v", err, fl)
	}
	// The hold has each bag but the last 2.
	var short, aboard []string
	for _, b := range fl.Reconciliation.NotLoaded {
		short = append(short, b.Tag)
	}
	for _, p := range fl.Passengers {
		for _, b := range p.Bags {
			if b.Loaded {
				aboard = append(aboard, b.Tag)
			}
		}
	}
	sort.Strings(short)
	sort.Strings(aboard)
	if fmt.Sprint(short) != fmt.Sprint(left) || fmt.Sprint(aboard) != fmt.Sprint(loaded) || len(fl.Reconciliation.Unaccompanied) != 0 {
		t.Errorf("the hold has %v and not %v\nwant %v and not %v", aboard, short, loaded, left)
	}
	// The loadsheet weighs the bags that are in the hold, and not the 2
	// that the flight left.
	holdKg, leftKg := 0, 0
	for _, tag := range loaded {
		holdKg += kg[tag]
	}
	for _, tag := range left {
		leftKg += kg[tag]
	}
	if fl.Load.Bags != len(loaded) || fl.Load.BagKilos != holdKg || leftKg == 0 || !strings.Contains(fl.Loadsheet, fmt.Sprintf("BAG %d/%d\n", len(loaded), holdKg)) {
		t.Errorf("the loadsheet has %d bags of %d kg; the hold has %d of %d kg, and the flight left 2 of %d kg\n%s", fl.Load.Bags, fl.Load.BagKilos, len(loaded), holdKg, leftKg, fl.Loadsheet)
	}
	for _, p := range fl.Passengers {
		for _, b := range p.Bags {
			if want := kg[b.Tag] > 0 && !b.Loaded; b.Short != want {
				t.Errorf("the bag %s is marked short-shipped %v, want %v: %+v", b.Tag, b.Short, want, b)
			}
		}
	}
	// The loadsheet has the fuel of the release and no cargo.
	if fl.Load.Cargo != 0 || fl.Load.TakeOffFuel != int(rel.takeOff) || fl.Load.TripFuel != int(rel.trip) {
		t.Errorf("the loadsheet has %d kg of cargo and %d kg of fuel with %d for the trip; want 0, %d and %d", fl.Load.Cargo, fl.Load.TakeOffFuel, fl.Load.TripFuel, rel.takeOff, rel.trip)
	}
	// The 2 bags go on the next flight to XBB, and the station there is
	// told of each.
	if _, _, _, rushed := ba.DayNotes(f, day); rushed != "2 short-shipped, rushed on BA102" {
		t.Errorf("the note of BA0700 is %q, want 2 bags on BA102", rushed)
	}
	msgs, err := ba.Store.ListMessages(ctx, store.MessageFilter{Limit: 10000})
	if err != nil {
		t.Fatal(err)
	}
	told := map[string]bool{}
	for _, m := range msgs {
		if m.Kind != "BUM" || m.Direction != store.Outbound {
			continue
		}
		full, _ := ba.Store.GetMessage(ctx, m.ID)
		if full == nil {
			continue
		}
		raw := string(full.Raw)
		for _, tag := range left {
			if strings.Contains(raw, ".N/"+tag+"001") && strings.Contains(raw, ".F/BA0102/") && strings.Contains(raw, ".X/RUSH EX BA0700") {
				told[tag] = true
			}
		}
	}
	if len(told) != 2 {
		t.Errorf("BA sent the message of a bag without its passenger for %d of the 2 bags %v: %v", len(told), left, told)
	}
	// Each message goes to 2 desks of BA, the sortation system at XAA and
	// the station at XBB, and XBB expects each bag 1 time (the test of
	// package host has the count).
	for wait := time.Now().Add(20 * time.Second); ba.RushExpected("XBB") < 2 && time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
	}
	if n := ba.RushExpected("XBB"); n != 2 {
		t.Errorf("the station at XBB expects %d bags without their passengers, want 2", n)
	}
}

// releasedBA0700 is the world of the routings with BA0700, an Airbus A320
// with the 150 seats of a network carrier's layout that flies 7,000 km
// from XAA to XBB. The distribution
// systems have sold a count of its seats, BA's own book has 24 passengers,
// 1 in each booking, and the dispatch desk has released the flight.
func releasedBA0700(ctx context.Context, t *testing.T, sold int) (*Sim, *host.Tenant, world.Flight) {
	t.Helper()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "",
		world.Flight{Carrier: "BA", Number: "0700", From: "XAA", To: "XBB", DepMin: 700, ArrMin: 1240, BlockMin: 540, Seats: 150, KM: 7000, Equipment: "320"})
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0700"]
	var recs []*pnr.PNR
	for i := 1; i <= 24; i++ {
		recs = append(recs, preDay(i, fmt.Sprintf("BAGGER%c", 'A'+i), 1, day, "ota", f))
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	s.revenueMu.Lock()
	s.seatsFeed = map[string]int{revenue.Key("BA", "0700", "XAA"): sold}
	s.revenueMu.Unlock()
	if !listed(ctx, t, ba, f, day) {
		t.Fatal("departure control never opened BA0700")
	}
	// The desk releases the flight, and the station has the release.
	if err := s.fileFlightPlan(ctx, ba, f, day); err != nil {
		t.Fatal(err)
	}
	return s, ba, f
}

// boardedBA0700 is the counter and the gate of BA0700. It gives the tags
// of the bags of the passengers on board, in the order of the sortation
// system, and the weight of each.
func boardedBA0700(ctx context.Context, t *testing.T, ba *host.Tenant, f world.Flight, day time.Time) (dcs.Key, []string, map[string]int) {
	t.Helper()
	for _, step := range []func() error{
		func() error { return ba.CheckIn(ctx, f, day, 0) },
		func() error { return ba.CloseCheckIn(ctx, f, day) },
		func() error { return ba.Board(ctx, f, day, 0) },
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	key := dcs.Key{Flight: "BA0700", Date: strings.ToUpper(day.Format("02Jan")), Board: "XAA"}
	fl, err := ba.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	kg := map[string]int{}
	for _, p := range fl.Passengers {
		if p.Status == dcs.StatusBoarded {
			for _, b := range p.Bags {
				tags = append(tags, b.Tag)
				kg[b.Tag] = b.Weight
			}
		}
	}
	sort.Strings(tags)
	if len(tags) < 6 {
		t.Fatalf("the passengers on board have %d bags, and the test wants 6 or more: %v", len(tags), tags)
	}
	return key, tags, kg
}

// A flight that leaves each bag has no bag on its loadsheet. The flight is
// BA0700 of the test above with 110 seats sold: 9,240 kg of passengers and
// 1,760 kg of bags. With no cargo and no bags it takes off at 42,600 +
// 9,240 + 25,430 = 77,270 kg, which is 730 kg under its limit of 78,000
// kg. So the flight leaves 1,030 kg of bags: 52 bags of 20 kg, and BA's
// own passengers have fewer. With the 180 seats of the type the take-off
// was 25,871 kg of fuel, and the flight left 1,471 kg, which were 74 bags.
//
// The sortation system makes its report with no bag in it, and no message
// goes to departure control. The carrier's system says at the door that
// the hold has reported. Without that word departure control weighs each
// checked bag, because it has heard of no bag in the hold.
func TestAFlightThatLeavesEachBagHasNoBagOnItsLoadsheet(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, ba, f := releasedBA0700(ctx, t, 110)
	day := s.BookingDate
	rel := s.given(f)
	if rel == nil || rel.passengers != 110 || rel.takeOff != 25430 || rel.bagsLeft != 1030 {
		t.Fatalf("the release of BA0700: %+v\nwant 110 passengers, 25,430 kg of fuel at the take-off and 1,030 kg of bags left", rel)
	}
	key, tags, kg := boardedBA0700(ctx, t, ba, f, day)
	if len(tags) >= 52 {
		t.Fatalf("the passengers on board have %d bags, and the flight leaves 52", len(tags))
	}
	if err := ba.ReportBags(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	if err := ba.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	fl, err := ba.DCS.Flight(key)
	if err != nil || fl.Reconciliation == nil || fl.Load == nil {
		t.Fatalf("BA0700 after the door: %v, %+v", err, fl)
	}
	if fl.Reconciliation.Loaded != 0 || len(fl.Reconciliation.NotLoaded) != len(tags) {
		t.Errorf("the hold has %d bags, and %d of the %d on the list were not reported; want 0 and each", fl.Reconciliation.Loaded, len(fl.Reconciliation.NotLoaded), len(tags))
	}
	if fl.Load.Bags != 0 || fl.Load.BagKilos != 0 || !strings.Contains(fl.Loadsheet, "BAG 0/0\n") {
		t.Errorf("the loadsheet has %d bags of %d kg, and the hold has none\n%s", fl.Load.Bags, fl.Load.BagKilos, fl.Loadsheet)
	}
	short := 0
	for _, p := range fl.Passengers {
		for _, b := range p.Bags {
			if kg[b.Tag] > 0 && b.Short && !b.Loaded {
				short++
			}
		}
	}
	if short != len(tags) {
		t.Errorf("%d of the %d bags of the passengers on board are marked short-shipped", short, len(tags))
	}
	if _, _, _, rushed := ba.DayNotes(f, day); rushed != fmt.Sprintf("%d short-shipped, rushed on BA102", len(tags)) {
		t.Errorf("the note of BA0700 is %q, want %d bags on BA102", rushed, len(tags))
	}
}
