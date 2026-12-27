package sim

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/revenue"
)

// A seat in front that a carrier sold before the day, on a day that is
// flown. The carrier offers the seat for 0.1 of the difference of the 2
// lowest fares, so that some passengers take it. Its cabins have their
// records from 8 days that nobody flies.
//
// A record with such a seat has the class of the cabin in front on its
// segment, and its pricing keeps the fare that was bought: the fare
// basis of a class of the main cabin. The laws that a flown day must
// hold stand for such a record.
//
//   - The inventory holds the seat in the cabin in front, and no cabin
//     holds more than it may (the live invariant that cmd/skycheck
//     reads).
//   - The ledger has the fare that was bought for the leg, and not a fare
//     of the cabin in front.
//   - The price of the seat is in the carrier's extras under UPG, and in
//     no fare.
//   - The name list has the passenger in the class of the cabin in
//     front, and the airport seats the passenger in that cabin as a
//     passenger who is booked there: with no move on the record.
func TestASeatInFrontSoldBeforeTheDayOnAFlownDay(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world, sells 8 days and a day, and flies some flights")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 8, IROPSInterval: time.Hour, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	s.clock.Sync(time.Now(), 5*60, 0)
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	price := 0.1
	if _, err := (seatWorld{s}).Act(ctx, code, airline.Action{Kind: "upgrades", Price: &price}); err != nil {
		t.Fatal(err)
	}
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	tn, day := s.Tenants[code], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))

	// What the booking windows say that they sold.
	sold, paid := 0, int64(0)
	s.rev.mu.RLock()
	for _, r := range s.rev.window {
		for _, c := range r.Cabins {
			sold, paid = sold+c.Upgrades, paid+c.UpgradeCents
		}
	}
	s.rev.mu.RUnlock()
	if sold < 3 || paid <= 0 {
		t.Fatalf("the booking windows sold %d seats in front for %d cents: the test needs some", sold, paid)
	}
	money, units := tn.Extras()
	if units[extras.Upgrade] != sold || money[extras.Upgrade] != paid {
		t.Errorf("the carrier's extras have %d upgrades for %d cents, and the windows sold %d for %d", units[extras.Upgrade], money[extras.Upgrade], sold, paid)
	}

	// The records: the segment in a class of the cabin in front, and the
	// pricing with the fare basis of a class of the main cabin.
	type moved struct {
		flight, board, locator, cabin string
		fare                          int64
		seats                         int
	}
	var found []moved
	seats := 0
	for _, f := range s.Flights[code] {
		recs, err := tn.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range recs {
			if r.Pricing == nil || len(r.Segments) != 1 || len(r.Pricing.Passengers) == 0 || len(r.Pricing.Passengers[0].Bases) == 0 {
				continue
			}
			sg := r.Segments[0]
			basis := r.Pricing.Passengers[0].Bases[0]
			if sg.Board != f.From || basis == "" || cabins.Of(sg.Class) == cabins.Main || cabins.Of(basis[:1]) != cabins.Main {
				continue
			}
			var fare int64
			for _, pp := range r.Pricing.Passengers {
				fare += pp.Segments[0]
			}
			// The ledger reads the fare that was bought.
			l := revenue.New()
			l.Load(r)
			if got := l.Sum([]string{revenue.Key(f.Carrier, f.Number, f.From)}); got != fare+r.Pricing.CarrierFees || fare <= 0 {
				t.Errorf("%s: the ledger has %d cents for the leg, and the record's pricing %d with %d of the carrier's fees", r.RecordLocator, got, fare, r.Pricing.CarrierFees)
			}
			found = append(found, moved{f.Carrier + f.Number, f.From, r.RecordLocator, cabins.Of(sg.Class), fare, len(r.Passengers)})
			seats += len(r.Passengers)
		}
	}
	if seats != sold {
		t.Errorf("%d passengers have a record with a seat in front and a fare of the main cabin, and the windows sold %d such seats", seats, sold)
	}

	// The live invariant: no cabin holds more than it may.
	if v := s.Invariants(); !v.OK() || v.Cabins == 0 {
		t.Errorf("the inventories: %d cabins, oversold %+v", v.Cabins, v.Oversold)
	}

	// The airport: the first 5 such records, each on its flight.
	done := map[string]bool{}
	checked := 0
	for _, m := range found {
		if checked >= 5 || done[m.flight+m.board] {
			continue
		}
		done[m.flight+m.board] = true
		f, ok := seatWorld{s}.findFlight(code, m.flight, m.board)
		if !ok {
			t.Fatalf("no flight %s from %s", m.flight, m.board)
		}
		flies(s, f)
		key := dcs.Key{Flight: m.flight, Date: wire, Board: m.board}
		if err := tn.SendPNL(ctx, f, day); err != nil {
			t.Fatalf("%s: the name list: %v", key, err)
		}
		for until := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Millisecond) {
			if fl, err := tn.DCS.Flight(key); err == nil && fl.Complete {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("%s: the airport did not have the name list after 1 minute", key)
			}
		}
		for _, minutes := range []int{150, 120, 90, 60, 46} {
			tn.CheckIn(ctx, f, day, minutes) //nolint:errcheck
		}
		fl, err := tn.DCS.Flight(key)
		if err != nil {
			t.Fatal(err)
		}
		on := 0
		for _, p := range fl.Passengers {
			if p.Locator != m.locator {
				continue
			}
			on++
			if p.Booked() != m.cabin || p.UpgradedFrom != "" || p.DowngradedFrom != "" || p.Moved != "" {
				t.Errorf("%s %s: on the list in cabin %s, moved %q from %q; want booked in %s with no move", key, p.Surname, p.Booked(), p.Moved, p.UpgradedFrom, m.cabin)
			}
			if p.Status == dcs.StatusAccepted && (p.Compartment != m.cabin || p.Seat == "") {
				t.Errorf("%s %s: accepted in cabin %s seat %q, want a seat in %s", key, p.Surname, p.Compartment, p.Seat, m.cabin)
			}
		}
		if on != m.seats {
			t.Errorf("%s: %d passengers of %s are on the name list, want %d", key, on, m.locator, m.seats)
		}
		if tally := fl.Tally(); tally[m.cabin].Booked < m.seats || tally[m.cabin].Booked > tally[m.cabin].Seats {
			t.Errorf("%s: cabin %s has %d booked on %d seats", key, m.cabin, tally[m.cabin].Booked, tally[m.cabin].Seats)
		}
		checked++
	}
	if checked == 0 {
		t.Error("no flight with a seat in front sold before the day was checked at the airport")
	}
}
