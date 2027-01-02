package sim

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// A seat in front that a carrier sold before the day, on a day that is
// flown. The carrier offers the seat for 0.1 of the difference of the 2
// lowest fares, and some passengers take it at that price. Its cabins
// have their records from 8 days that nobody flies.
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
	ctx, cancel := testContext(t)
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
			// An infant on a lap is a passenger of the record and holds no
			// seat: the seats are those of the segment.
			found = append(found, moved{f.Carrier + f.Number, f.From, r.RecordLocator, cabins.Of(sg.Class), fare, len(r.Passengers)})
			seats += max(sg.Seats, 1)
		}
	}
	if seats != sold {
		t.Errorf("%d passengers have a record with a seat in front and a fare of the main cabin, and the windows sold %d such seats", seats, sold)
	}

	// The live invariant: no cabin holds more than it may. A main cabin
	// may hold more than its limit at departure, and no more than a time
	// frame of its booking window was authorised: the carrier lets an
	// earlier frame hold the bookings that its record expects to be
	// cancelled, and when they are not, the cabin ends over the limit at
	// departure. Until 26 December 2026 the invariant counted such a
	// cabin as oversold: 8 of 412 cabins on the tree of 24 December.
	//
	// The test makes 1 such cabin with its own bookings. Until 1 January
	// 2027 it took the cabins that the windows of the day left over their
	// limit: the day had 1 of 412, and with the blocks of that day, which
	// move each flight of the schedule, it has none. The cabin is the
	// main cabin of a flight of the day that has no record with a seat in
	// front, that holds no more bookings than it has seats, and that is
	// the fullest of those. It has S seats. A time frame of its window is
	// authorised S + 2 bookings, and the test books it to S + 2. The limit
	// at departure is then S + 1: the cabin holds 1 booking more than its
	// limit and no more than the frame was authorised. The invariant
	// counts 1 more cabin as overbooked and 1 more as not cancelled, and
	// none as oversold.
	before := s.Invariants()
	inFront := map[string]bool{}
	for _, m := range found {
		inFront[m.flight+"/"+m.board] = true
	}
	var row struct {
		flight, board string
		seats, sold   int
	}
	for _, p := range tn.Inventory.Snapshot() {
		number := strings.TrimPrefix(p.Flight, code)
		if !strings.EqualFold(p.Date, wire) || p.Compartment != "Y" || p.Sold > p.Seats || inFront[p.Flight+"/"+p.Board] || tn.Downgauged(number, p.Board) || s.rm.Peek(rm.Key(code, number, p.Board, "Y")) == nil {
			continue
		}
		if over, best := p.Sold-p.Seats, row.sold-row.seats; row.flight == "" || over > best || (over == best && p.Flight+p.Board < row.flight+row.board) {
			row.flight, row.board, row.seats, row.sold = p.Flight, p.Board, p.Seats, p.Sold
		}
	}
	own, ok := seatWorld{s}.findFlight(code, row.flight, row.board)
	if !ok {
		t.Fatalf("no main cabin of the day for the test's own bookings: %+v", row)
	}
	cab, most := s.rm.Peek(rm.Key(code, own.Number, own.From, "Y")), row.seats+2
	cab.SetLimit(row.seats, most)
	for i := 0; i < most-row.sold; i++ {
		rec := &pnr.PNR{RecordLocator: fmt.Sprintf("OV%04d", i), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: fmt.Sprintf("OVER%c%c", 'A'+i/26, 'A'+i%26), Given: "PAX", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: own.Carrier, FlightNum: own.Number, Class: "Y", Depart: day, WireDate: wire,
				DepartTime: hhmmDigits(own.DepMin), Board: own.From, Off: own.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
		tn.Inventory.Seed(rec.Segments[0])
	}
	cab.SetLimit(row.seats, most-1)
	cab.SetMost(most)
	t.Logf("the test's own bookings: %d in the main cabin of %s from %s, which has %d seats and held %d bookings", most-row.sold, row.flight, row.board, row.seats, row.sold)
	for _, p := range tn.Inventory.Snapshot() {
		if p.Flight == row.flight && p.Board == row.board && strings.EqualFold(p.Date, wire) && p.Compartment == "Y" {
			if got := tn.MostAuthorized(own.Number, own.From, "Y", p.Seats); p.Sold != most || p.Authorized != most-1 || got != most {
				t.Fatalf("the cabin of the test's bookings, with %d seats: %d bookings, a limit of %d at departure and a most of %d; want %d, %d and %d", p.Seats, p.Sold, p.Authorized, got, most, most-1, most)
			}
		}
	}
	v := s.Invariants()
	if !v.OK() || v.Cabins == 0 {
		t.Errorf("the inventories: %d cabins, oversold %+v", v.Cabins, v.Oversold)
	}
	if v.NotCancelled != before.NotCancelled+1 || v.Overbooked != before.Overbooked+1 || v.NotCancelled > v.Overbooked || v.NotCancelled*10 > v.Cabins {
		t.Errorf("%d of %d cabins hold more than their limit at departure, and %d are overbooked; before the test's own bookings %d and %d: want 1 more of each, and under 1 in 10", v.NotCancelled, v.Cabins, v.Overbooked, before.NotCancelled, before.Overbooked)
	}

	// A trial of 2 plans for the cabins in front, with no seat: a
	// strategy for business, an offer and a policy, against the plan
	// that sets nothing. Each arm has its cabins. A plan with a cabin
	// that is none, an overflow for business, an offer over the most, a
	// policy that is none or a market that the carrier does not fly is
	// refused.
	trial := func(body map[string]any) (map[string]any, error) {
		raw, _ := json.Marshal(body)
		res, err := seatWorld{s}.RMWhatIf(ctx, code, raw)
		if err != nil {
			return nil, err
		}
		var out map[string]any
		b, _ := json.Marshal(res)
		return out, json.Unmarshal(b, &out)
	}
	front := map[string]any{"cabins": map[string]any{"@C": map[string]any{"overbook": 1}}, "upgrades": map[string]any{"price": 0.2, "days": 3}, "oversold": "up"}
	if out, err := trial(map[string]any{"plan": front, "against": map[string]any{}, "days": 1}); err != nil {
		t.Errorf("the trial of a plan for the cabins in front: %v", err)
	} else {
		for _, arm := range []string{"in_force", "trial"} {
			win, _ := out[arm].(map[string]any)
			by, _ := win["cabins"].(map[string]any)
			main, _ := by["Y"].(map[string]any)
			if n, _ := main["seats"].(float64); n <= 0 {
				t.Errorf("the arm %s of the trial has the cabins %v, want the main cabin with its seats", arm, win["cabins"])
			}
		}
		if tried := fmt.Sprint(out["tried"]); !strings.Contains(tried, "upgrades: a seat in the next cabin for 0.20") || !strings.Contains(tried, "an oversold cabin: up") {
			t.Errorf("the plan that was tried is %q", tried)
		}
	}
	for want, plan := range map[string]map[string]any{
		"names no cabin":                  {"cabins": map[string]any{"@X": map[string]any{"overbook": 1}}},
		"overflow is of the main cabin":   {"cabins": map[string]any{"@C": map[string]any{"overflow": 0.5}}},
		"upgrades: the price of an upgra": {"upgrades": map[string]any{"price": 9}},
		"is no policy":                    {"oversold": "sideways"},
		"flies nothing in":                {"cabins": map[string]any{"XXX-YYY@C": map[string]any{"overbook": 1}}},
	} {
		if _, err := trial(map[string]any{"plan": plan, "days": 1}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the trial of the plan %v: %v; want a refusal with %q", plan, err, want)
		}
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
		for until := time.Now().Add(worldWait); ; time.Sleep(2 * time.Millisecond) {
			if fl, err := tn.DCS.Flight(key); err == nil && fl.Complete {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("%s: the airport did not have the name list after %s", key, worldWait)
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
			// An infant on a lap is accepted with the adult and has no
			// seat.
			if p.Status == dcs.StatusAccepted && (p.Compartment != m.cabin || (p.Seat == "" && p.Type != dcs.PaxInfant)) {
				t.Errorf("%s %s (%s): accepted in cabin %s seat %q, want a seat in %s", key, p.Surname, p.Type, p.Compartment, p.Seat, m.cabin)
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

// The cabin that a traveller of the day shops in. United is a network
// carrier, and its A320 has business and the main cabin. The flight is
// 150 minutes inside 1 region, so a seat of business adds the room of
// half a main cabin seat for 2.5 hours: 1.25 hours of room.
//
// 30 days out the lowest fare of the main cabin is class N and the
// lowest of business is class D. Business is picked when the difference
// of the 2 fares is under what the room is worth to the traveller.
//
//   - A traveller to whom the room is worth 1.00 less than the
//     difference shops in the main cabin, and one to whom it is worth
//     1.00 more shops in business.
//   - The second traveller with the fare of class D less 1.00 as the
//     most to pay shops in the main cabin: the price of business is over
//     the most.
//   - 2 days out class D needs 7 days, and the lowest fare of business
//     is class C. The lowest fare of the main cabin is full fare. The
//     traveller shops by the difference of those 2 fares.
//   - Southwest is a low-cost carrier, and its A320 has 1 cabin: each
//     traveller shops in the main cabin.
//   - A trip over an A320 of United and an ATR 72, which has 1 cabin:
//     business is not on each flight, and the traveller shops in the
//     main cabin.
func TestTheCabinOfATravellerOfTheDay(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "BNA", Country: "United States", Lat: 36.1, Lon: -86.7}, {IATA: "DCA", Country: "United States", Lat: 38.9, Lon: -77.0}, {IATA: "RIC", Country: "United States", Lat: 37.5, Lon: -77.3}},
		Flights: []world.Flight{
			{Carrier: "UA", Number: "0100", From: "BNA", To: "DCA", KM: 904, BlockMin: 150, Equipment: "320", Seats: 150},
			{Carrier: "UA", Number: "0200", From: "DCA", To: "RIC", KM: 160, BlockMin: 60, Equipment: "AT7", Seats: 70},
			{Carrier: "WN", Number: "0300", From: "BNA", To: "DCA", KM: 904, BlockMin: 150, Equipment: "320", Seats: 180},
		},
	}
	s := &Sim{tariff: tariff.FromManifest(m)}
	lowest := func(carrier, cab string, lead int) int64 {
		var low int64
		for _, x := range tariff.Filed(s.tariff, carrier, "BNA", "DCA") {
			if cabins.Of(x.Class) == cab && x.Rule.AdvancePurchaseDays <= lead && len(x.Rule.Sale.Accounts) == 0 && (low == 0 || x.OneWay.Amount < low) {
				low = x.OneWay.Amount
			}
		}
		return low
	}
	y, d, c := lowest("UA", "Y", 30), lowest("UA", "C", 30), lowest("UA", "C", 2)
	// 2 days out the difference of the 2 lowest fares is under the
	// difference 30 days out, so the cases of 2 days out hold the days
	// of advance purchase: with the fares of 30 days out they have
	// another answer.
	if y2 := lowest("UA", "Y", 2); y <= 0 || d <= y || c <= d || y2 <= y || c-y2 >= d-y-200 {
		t.Fatalf("the lowest fares: main cabin %d and %d, business 30 days out %d and 2 days out %d", y, y2, d, c)
	}
	// What an hour of room is worth for the seat to be worth an amount:
	// the seat is 1.25 hours of room.
	worth := func(cents int64) int64 { return cents*4/5 + 1 }
	who := func(room int64, lead int, most int64) market.Traveller {
		return market.Traveller{Kind: market.Business, Party: 1, Lead: lead, Channel: market.Direct, Most: most, Comfort: worth(room)}
	}
	united := path{m.Flights[0]}
	const any = int64(1) << 40
	for _, c := range []struct {
		name   string
		t      market.Traveller
		seller string
		p      path
		want   string
	}{
		{"the room is worth 1.00 under the difference", who(d-y-100, 30, any), "UA", united, ""},
		{"the room is worth 1.00 over the difference", who(d-y+100, 30, any), "UA", united, "C"},
		{"the price of business is over the most", who(d-y+100, 30, d-100), "UA", united, ""},
		{"2 days out, 1.00 under the difference of that day", who(c-lowest("UA", "Y", 2)-100, 2, any), "UA", united, ""},
		{"2 days out, 1.00 over the difference of that day", who(c-lowest("UA", "Y", 2)+100, 2, any), "UA", united, "C"},
		{"a carrier with 1 cabin", who(d-y+100000, 30, any), "WN", path{m.Flights[2]}, ""},
		{"a second flight with 1 cabin", who(d-y+100000, 30, any), "UA", path{m.Flights[0], m.Flights[1]}, ""},
	} {
		if got := s.cabinFor(c.t, c.seller, c.p); got != c.want {
			t.Errorf("%s: the traveller shops in %q, want %q", c.name, got, c.want)
		}
	}
}
