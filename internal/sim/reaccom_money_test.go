package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/interline"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

// The fares of a cancelled flight go by the list of what became of its
// passengers. BA cancels a flight of 18 passengers who paid 100 dollars
// each for the leg: 180,000 cents of fares, and 10,000 for each seat. 16
// of the passengers are in BA's own book and a distribution system holds
// the other 2.
//
//   - 3 are on BA's next flight and 2 on a BA connection tomorrow. BA
//     keeps their fares: 0.
//   - 4 are on CX, which is in BA's alliance. Their share is 40,000. CX
//     leaves BA the alliance's service charge of 6 per cent, 2,400. BA
//     pays 37,600.
//   - 2 are on LH, which is no partner. Their share is 20,000 and the
//     interline service charge is 9 per cent, 1,800. BA pays 18,200.
//   - 3 are left with no seat. BA refunds their 30,000 in full.
//   - No pass has reached 2 of BA's own, and the distribution system
//     moves its 2. A quarter of the 40,000 of those 4 is refunded: 10,000.
//
// So the refunds are 40,000 and the seats on other carriers cost 55,800.
// Before 23 December 2026 the scorecard refunded a quarter of the fares
// of every cancelled flight, 45,000 here, whatever became of the
// passengers.
func TestTheFaresOfACancelledFlightGoByTheList(t *testing.T) {
	c := &commerce{partners: partners.New([]string{"BA", "CX", "LH"}, nil)}
	charge := func(flown string) int { return c.charge("BA", flown) }
	if a, b := charge("CX"), charge("LH"); a != 600 || b != 900 {
		t.Fatalf("the service charges are %d for CX and %d for LH, want 600 and 900", a, b)
	}
	r := host.Reaccommodated{Flight: "BA0100", Seats: 16, Elsewhere: 2, Moved: 11, Left: 3, List: []host.Moved{
		{Locator: "LEFT01", Seats: 3, Left: "no alternative with a seat"},
		{Locator: "OWN001", Seats: 3, Kind: kindOwn},
		{Locator: "OWN002", Seats: 2, Kind: kindConnection + tomorrow},
		{Locator: "PART01", Seats: 3, Kind: kindPartner, Carrier: "CX"},
		{Locator: "PART02", Seats: 1, Kind: kindPartner + tomorrow, Carrier: "CX"},
		{Locator: "OTHER1", Seats: 2, Kind: kindOther, Carrier: "LH"},
	}}
	refunds, others := faresByList(180000, r, charge)
	if refunds != 40000 {
		t.Errorf("the refunds are %d cents, want 40000: 30000 for the 3 who are left and a quarter of the 40000 of the 4 whom the list does not place", refunds)
	}
	if others != 55800 {
		t.Errorf("the seats on other carriers cost %d cents, want 55800: 37600 to CX and 18200 to LH", others)
	}
	// Before the first pass has placed anybody, the list has the counts
	// and no booking. Every seat is charged the flat quarter: 45,000.
	waiting := host.Reaccommodated{Flight: "BA0100", Seats: 16, Elsewhere: 2}
	if refunds, others := faresByList(180000, waiting, charge); refunds != 45000 || others != 0 {
		t.Errorf("a list with nobody placed: %d refunded and %d to other carriers, want 45000 and 0", refunds, others)
	}
}

// priced gives a booking a fare for each passenger on each leg, in cents.
func priced(rec *pnr.PNR, cents int64) *pnr.PNR {
	pr := &pnr.Pricing{Currency: "USD"}
	for _, p := range rec.Passengers {
		pp := pnr.PassengerPricing{Ref: p.Ref, Type: "ADT"}
		for range rec.Segments {
			pp.Segments = append(pp.Segments, cents)
			pp.Base += cents
		}
		pp.Total = pp.Base
		pr.Passengers = append(pr.Passengers, pp)
		pr.Base, pr.Total = pr.Base+pp.Base, pr.Total+pp.Total
	}
	rec.Pricing = pr
	return rec
}

// ticketed gives a booking its tickets as the day's fill writes them: 1
// for each name on the carrier's stock, with an open coupon for each leg.
func ticketed(rec *pnr.PNR, stock string, n int) *pnr.PNR {
	for _, p := range rec.Passengers {
		tk := pnr.Ticket{Number: pnr.TicketNumber{AirlineCode: stock, Serial: fmt.Sprintf("%08d%02d", n, p.Ref)},
			PaxRef: p.Ref, IssuedAt: rec.CreatedAt, IssuedBy: "FILL"}
		for _, sg := range rec.Segments {
			tk.Coupons = append(tk.Coupons, pnr.Coupon{Number: sg.Ref, SegmentRef: sg.Ref, Status: pnr.CouponOpen})
		}
		rec.Tickets = append(rec.Tickets, tk)
	}
	return rec
}

// bookCancelledDay puts the same book in the world of the routings for
// each test of a cancelled flight's money and counts. Every passenger
// paid 150 dollars for the leg, and the ledger has counted each fare.
// Every passenger holds a ticket on BA's stock with a coupon for the leg.
//
// BA0100, XAA to XBB at 10:00, has 13 passengers: 2 in J, then bookings
// of 4, 5 and 1 in Y in the order they were booked, and 1 passenger whose
// booking came from a distribution system over the link. BA0104 at 15:00
// has 2 passengers, and the day's plan has it cancelled. Every BA flight
// tomorrow was full at midnight.
//
// When BA cancels BA0100 at 09:00 under its policy of partners:
//
//   - The 2 in J take 2 of the 3 seats of BA0102.
//   - The 4 do not fit the 1 seat left. They go over the hub on BA0200
//     and BA0302, which have 10 and 4 seats.
//   - The 5 fit nowhere on BA: BA0102 has 1 seat, BA0302 has none, and
//     BA0304 behind BA0202 has 4. LH is no partner. They are left.
//   - The 1 takes the last seat of BA0102.
//   - BA does not move the booking from the distribution system.
//
// Nobody has a contact, so nobody is told: each party finds out at the
// airport and answers there (host/notices.go). The number of each booking
// for its answer is host.AnswerDraw of its locator. The 2 (0.4265), the 4
// (0.6665) and the 5 (0.9065) accept what they are given. The 1 (0.1465)
// asks for another flight: it goes over the hub on BA0202 and BA0304,
// which are the flights after BA0102, and its seat on BA0102 is for sale
// again.
//
// So 7 of BA's 12 are moved, 2 on an own flight and 5 over a connection,
// 5 are left, and 1 is held elsewhere. Until 24 December 2026 no party
// answered, and the 1 stayed on BA0102: 3 on an own flight and 4 over a
// connection.
func bookCancelledDay(ctx context.Context, t *testing.T, s *Sim, by map[string]world.Flight) {
	t.Helper()
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	recs := []*pnr.PNR{
		preDay(1, "FRONT", 2, day, "direct", dead),
		preDay(2, "FOUR", 4, day, "ota", dead),
		preDay(3, "FIVE", 5, day, "ota", dead),
		preDay(4, "ONE", 1, day, "tmc", dead),
		preDay(5, "THEIRS", 1, day, "typeb", dead),
		preDay(6, "LATER", 2, day, "ota", by["BA0104"]),
	}
	recs[0].Segments[0].Class = "J"
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
	}
	if got := s.Ledger.Total(); got != 225000 {
		t.Fatalf("the ledger has %d cents for 15 fares of 150 dollars, want 225000", got)
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	s.rev.mu.Lock()
	s.rev.window = map[string]fill.Result{}
	for _, f := range s.Flights["BA"] {
		s.rev.window[legName("BA", f.Number, f.From)] = fill.Result{Seats: f.Seats, Booked: f.Seats, Classes: map[string]int{"Y": f.Seats}}
	}
	s.rev.mu.Unlock()
	if n := soldOn(ba, dead, day); n != 13 {
		t.Fatalf("BA0100 has %d seats sold before it is cancelled, want 13", n)
	}
}

// passEnds waits for the pass of a number over a cancelled flight to end,
// and gives the list as it is then. A party that was not told, and is not
// at the airport at the world's minute, has not answered then.
func passEnds(t *testing.T, tn *host.Tenant, f world.Flight, n int) host.Reaccommodated {
	t.Helper()
	for wait := time.Now().Add(30 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		if r, ok := tn.ReaccommodationOf(f); ok && r.Passes == n && !r.Working {
			return r
		}
	}
	r, _ := tn.ReaccommodationOf(f)
	t.Fatalf("pass %d over %s did not end: %+v", n, f.Carrier+f.Number, r)
	return r
}

// passOver waits for the pass of a number over a cancelled flight to end,
// has each party that was not told come to the airport and answer, and
// gives the list as it is then.
//
// The minute at which a party is at the counter is the counter's own draw,
// and that draw is made from the date of the flight. A test that left the
// parties where the world's minute has them had other parties at the
// airport on another date.
func passOver(t *testing.T, tn *host.Tenant, f world.Flight, n int) host.Reaccommodated {
	t.Helper()
	passEnds(t, tn, f, n)
	tn.AtTheAirport(24 * 60)
	for wait := time.Now().Add(30 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		if r, ok := tn.ReaccommodationOf(f); ok && !r.Working && r.ToAnswer == 0 {
			return r
		}
	}
	r, _ := tn.ReaccommodationOf(f)
	t.Fatalf("the parties of %s that were not told did not all answer: %+v", f.Carrier+f.Number, r)
	return r
}

// A carrier's scorecard charges the fares of a cancelled flight by what
// became of the passengers. The book is the one of bookCancelledDay:
// BA0100 has 13 passengers at 15,000 cents each, 195,000 cents of fares.
//
// After the first pass 5 of BA's own are left and 1 is held elsewhere.
// The 5 have their fares back, 75,000. A quarter of the 15,000 of the 1
// held elsewhere is 3,750. The 7 on BA's own flights cost nothing. The
// refunds are 78,750 and no other carrier is paid.
//
// Then the seat allows any carrier for the flight, and LH takes the 5 on
// LH0902. Nobody is left: the refunds are the 3,750. LH is no partner of
// BA, so BA keeps the interline service charge of 9 per cent of the
// 75,000, which is 6,750, and pays LH 68,250.
//
// Before 23 December 2026 the scorecard refunded a quarter of the
// 195,000, which is 48,750, at each of these moments, and paid LH
// nothing.
//
// BA0104 is cancelled by the day's plan, and the airport has not heard at
// 09:00. BA has no list for it. At 13:20, when the plan's cancellation is
// announced, its 2 passengers' 30,000 is charged the flat quarter: 7,500
// more in refunds, 11,250 in all.
func TestTheScorecardChargesACancelledFlightByItsPassengers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, dead := s.Tenants["BA"], by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	if sc := w.scoreAt("BA", 540); sc.Costs["refunds"] != 0 || sc.Costs[costOtherCarriers] != 0 || sc.Cancelled != 0 {
		t.Fatalf("before any flight is cancelled: %d flights cancelled, refunds %d, other carriers %d", sc.Cancelled, sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Seats != 12 || r.Elsewhere != 1 || r.Moved != 7 || r.Left != 5 || r.ByKind[kindOwn] != 2 || r.ByKind[kindConnection] != 5 || r.Refunded != 0 {
		t.Fatalf("after the first pass: %+v\nwant 12 seats, 1 elsewhere, 7 moved (2 on an own flight, 5 over a connection), 5 left", r)
	}
	if got, want := counts(r.Answers), "accepted=2 another flight=1"; got != want {
		t.Errorf("the answers at the airport are %q, want %q", got, want)
	}
	sc := w.scoreAt("BA", 540)
	if sc.Cancelled != 1 || sc.Costs["refunds"] != 78750 || sc.Costs[costOtherCarriers] != 0 {
		t.Errorf("after the first pass: %d cancelled, refunds %d, other carriers %d\nwant 1 cancelled, 78750 refunded (75000 for the 5 who are left, 3750 for the 1 held elsewhere) and no other carrier paid",
			sc.Cancelled, sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	r = passOver(t, ba, dead, 2)
	if r.Moved != 12 || r.Left != 0 || r.ByKind[kindOther] != 5 {
		t.Fatalf("after any carrier was allowed: %+v\nwant 12 moved, 5 of them on another airline, and none left", r)
	}
	for _, m := range r.List {
		want := ""
		if m.Kind == kindOther {
			want = "LH"
		}
		if m.Carrier != want {
			t.Errorf("%s (%s) is on the carrier %q, want %q", m.Locator, m.Kind, m.Carrier, want)
		}
	}
	sc = w.scoreAt("BA", 540)
	if sc.Costs["refunds"] != 3750 || sc.Costs[costOtherCarriers] != 68250 {
		t.Errorf("after LH took the 5: refunds %d, other carriers %d\nwant 3750 refunded for the 1 held elsewhere, and 68250 paid to LH: 75000 less 9 per cent",
			sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}
	// The plan's own cancellation, for which BA has no list.
	sc = w.scoreAt("BA", 800)
	if sc.Cancelled != 2 || sc.Costs["refunds"] != 11250 || sc.Costs[costOtherCarriers] != 68250 {
		t.Errorf("at 13:20: %d cancelled, refunds %d, other carriers %d\nwant 2 cancelled, 11250 refunded (3750 and a quarter of the 30000 of BA0104) and 68250 paid to LH",
			sc.Cancelled, sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}
}

// The board has the passengers who are still on a cancelled flight, and
// the scorecard still owes every passenger that the flight had.
//
// The book is the one of bookCancelledDay, with the airports in the
// United States, and 2 more bookings. An agency booked 2 passengers on
// BA0100, and the ledger has no fare for them: the flight has 15
// passengers and the ledger has 13. The ledger also has the fares of 2
// passengers on BA0400 whom BA's own book does not hold.
//
// Before BA cancels BA0100 the board has 15 for it, the inventory's count.
// The first pass moves the 2 in J and the 1 to BA0102, the 4 over the hub
// on BA0200 and BA0302, and the agency's 2 over the hub on BA0202 and
// BA0304. The 5 are left and the distribution system holds 1, so 6 are
// still on the flight, and the board has 6. Before 23 December 2026 the
// board had 13 for it: the larger of the inventory's 6 and the ledger's
// 13. A seat that read the board saw no passenger moved.
//
// At the airport the 1 asks for another flight, as in bookCancelledDay,
// and takes 1 of the 2 seats left on BA0304 with BA0202. The agency's 2
// ask for another flight too: the number of their booking is 0.1075. No
// flight leaves after BA0202 with room, and they keep what they have. So
// 9 are moved: 2 on an own flight and 7 over a connection.
//
// A flight that is not cancelled keeps the larger count. BA0400 has 2
// from the ledger with none in the inventory, and BA0102 has the 2 in J
// who were moved onto it. Until 24 December 2026 it had 3: the 1 stayed.
//
// United States law owes a meal to each passenger of a flight that the
// carrier cancels: 1,500 cents here. The scorecard owes the 15 whom the
// flight had, 22,500. The count of the seats sold is 13 after the pass,
// and a scorecard that owed by it lost 2 passengers and 3,000 cents.
func TestTheBoardHasThePassengersStillOnACancelledFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{preDay(8, "AGENCY", 2, day, "agency", dead)}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	s.Ledger.Load(priced(preDay(9, "LEDGER", 2, day, "ota", by["BA0400"]), 15000))
	if inv, led := soldOn(ba, dead, day), s.legSeats(dead); inv != 15 || led != 13 {
		t.Fatalf("BA0100 has %d seats in the inventory and %d in the ledger, want 15 and 13", inv, led)
	}
	// The world's own server: the request goes through the lobby's cache.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	state := func() (map[string]int, airline.Scorecard) {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/carrier/BA/state", nil))
		var out struct {
			Flights []airline.FlightState `json:"flights"`
			Score   airline.Scorecard     `json:"score"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("GET /carrier/BA/state: %d %v", rec.Code, err)
		}
		booked := map[string]int{}
		for _, f := range out.Flights {
			booked[f.Flight+" "+f.Status] = f.Booked
		}
		return booked, out.Score
	}
	board, sc := state()
	if board["BA0100 open"] != 15 || board["BA0400 open"] != 2 || sc.Costs["passenger rights"] != 0 {
		t.Fatalf("before the flight is cancelled the board has %v and the passengers are owed %d\nwant 15 on BA0100, 2 on BA0400 and nothing owed", board, sc.Costs["passenger rights"])
	}
	if _, err := (seatWorld{s}).Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Seats != 14 || r.Elsewhere != 1 || r.Moved != 9 || r.Left != 5 || r.ByKind[kindOwn] != 2 || r.ByKind[kindConnection] != 7 {
		t.Fatalf("after the first pass: %+v\nwant 14 seats, 1 elsewhere, 9 moved (2 on an own flight, 7 over a connection), 5 left", r)
	}
	if got, want := counts(r.Answers), "accepted=2 another flight=1 another flight: none, keeps the flight=1"; got != want {
		t.Errorf("the answers at the airport are %q, want %q", got, want)
	}
	if inv, led := soldOn(ba, dead, day), s.legSeats(dead); inv != 6 || led != 13 {
		t.Fatalf("BA0100 has %d seats in the inventory and %d in the ledger after the pass, want 6 and 13", inv, led)
	}
	board, sc = state()
	if got := board["BA0100 cancelled"]; got != 6 {
		t.Errorf("the board has %d passengers on the cancelled BA0100, want the 6 who are still on it: 5 left and 1 held elsewhere", got)
	}
	if a, b := board["BA0400 open"], board["BA0102 open"]; a != 2 || b != 2 {
		t.Errorf("the board has %d on BA0400 and %d on BA0102, want the ledger's 2 and the inventory's 2: neither flight is cancelled", a, b)
	}
	if got := sc.Costs["passenger rights"]; got != 22500 {
		t.Errorf("the passengers of BA0100 are owed %d cents, want 22500: a meal of 1500 for each of the 15 whom the flight had", got)
	}
}

// documents is a record's tickets, each as the flights of its coupons
// with their status. A ticket that was issued in exchange for another
// begins with "new", and must name a ticket of the same passenger that
// has no open coupon. A party that asks for another flight has its ticket
// reissued a second time, and that ticket names the first reissue: until
// 24 December 2026 the ticket named had to be the first of all.
func documents(t *testing.T, tn *host.Tenant, locator string) string {
	t.Helper()
	rec, err := tn.Store.GetPNR(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, tk := range rec.Tickets {
		var coupons []string
		for _, c := range tk.Coupons {
			sg := rec.SegmentByRef(c.SegmentRef)
			if sg == nil {
				t.Fatalf("%s: a coupon of %s is for no segment of the record", locator, tk.Number)
			}
			coupons = append(coupons, sg.Carrier+sg.FlightNum+" "+string(c.Status))
		}
		doc := strings.Join(coupons, "+")
		if tk.ExchangedFrom != nil {
			doc = "new " + doc
			old := false
			for _, o := range rec.Tickets {
				spent := o.Number != tk.Number
				for _, c := range o.Coupons {
					spent = spent && c.Status != pnr.CouponOpen
				}
				old = old || (o.Number == *tk.ExchangedFrom && o.PaxRef == tk.PaxRef && spent)
			}
			if !old {
				t.Errorf("%s: %s was issued in exchange for %s, which is no ticket of the same passenger", locator, tk.Number, tk.ExchangedFrom)
			}
		}
		out = append(out, doc)
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

// The carrier's own system reissues the ticket of a passenger whom it
// moves. The book is the one of bookCancelledDay: each of the 13
// passengers of BA0100 holds a ticket with 1 open coupon for BA0100.
//
// The first pass moves 3 bookings. The 2 in J and the 1 go to BA0102, and
// the 4 go over the hub on BA0200 and BA0302. Each of those 7 passengers
// has the coupon for BA0100 marked exchanged (E), and a new ticket in
// exchange for the old one: with 1 open coupon (O) for BA0102, or with 2
// for BA0200 and BA0302. The 5 who are left keep the open coupon for
// BA0100, and so does the passenger whose booking a distribution system
// holds. The world counts 3 reissues, 1 for each booking.
//
// At the airport the 1 asks for another flight, as in bookCancelledDay.
// Its ticket for BA0102 is exchanged in its turn, for a ticket with 2 open
// coupons for BA0202 and BA0304. The world's count is of the bookings that
// a pass moved, and stays at 3.
//
// Then the seat allows any carrier and LH takes the 5 on LH0902. Each of
// the 5 has a new ticket with 1 open coupon for LH0902, and the world
// counts 4 reissues.
//
// The interline billing has those 5 coupons when LH has flown them on
// BA's tickets, and not before: a coupon is billed when it is flown.
// LH's airport checks the 5 in, boards them and closes the door. LH's
// reservation system tells BA, and each of BA's 5 coupons for LH0902 is
// flown (F). Each passenger's fare is 15,000 cents, LH bills BA the
// 75,000 less the interline service charge of 9 per cent, 6,750, and the
// net is 68,250. That is the amount that BA's scorecard has for the
// seats on other carriers.
//
// Before 23 December 2026 the carrier's own system reissued nothing. A
// passenger whom it moved held a ticket whose coupon named the cancelled
// flight, and the billing had no coupon that LH flew. Until 24 December
// 2026 the billing had the 5 coupons from the reissue on, flown or not.
func TestTheCarrierReissuesTheTicketOfAPassengerItMoves(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, dead := s.Tenants["BA"], by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	if got := documents(t, ba, "PAX001"); got != "BA0100 O, BA0100 O" {
		t.Fatalf("before the flight is cancelled the 2 in J hold %q, want an open coupon for BA0100 each", got)
	}
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Moved != 7 || r.Left != 5 {
		t.Fatalf("after the first pass: %+v\nwant 7 moved and 5 left", r)
	}
	repeat := func(n int, doc string) string {
		return strings.TrimSuffix(strings.Repeat(doc+", ", n), ", ")
	}
	for loc, want := range map[string]string{
		"PAX001": repeat(2, "BA0100 E") + ", " + repeat(2, "new BA0102 O"),
		"PAX002": repeat(4, "BA0100 E") + ", " + repeat(4, "new BA0200 O+BA0302 O"),
		"PAX003": repeat(5, "BA0100 O"),
		"PAX004": "BA0100 E, new BA0102 E, new BA0202 O+BA0304 O",
		"PAX005": "BA0100 O",
	} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("after the first pass %s holds the tickets %q, want %q", loc, got, want)
		}
	}
	for _, m := range r.List {
		if want := m.Left == ""; m.Reissued != want {
			t.Errorf("the list says reissued %v for %s (%s%s), want %v", m.Reissued, m.Locator, m.Kind, m.Left, want)
		}
	}
	if n := s.Exchanged.Load(); n != 3 {
		t.Errorf("the world counts %d reissues after the first pass, want 3: 1 for each booking that was moved", n)
	}
	// The seat reads the same count: 3 bookings of the flight, and 3 in
	// the day's sum.
	if r.Reissued != 3 {
		t.Errorf("the flight's record counts %d bookings reissued, want 3", r.Reissued)
	}
	if v, ok := w.Reaccommodation("BA", "", ""); !ok || v.(reaccomView).Reissued != 3 {
		t.Errorf("the seat's view of the day counts %+v bookings reissued, want 3", v)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	if r = passOver(t, ba, dead, 2); r.Left != 0 || r.ByKind[kindOther] != 5 {
		t.Fatalf("after any carrier was allowed: %+v\nwant 5 on another airline and none left", r)
	}
	if got, want := documents(t, ba, "PAX003"), repeat(5, "BA0100 E")+", "+repeat(5, "new LH0902 O"); got != want {
		t.Errorf("after LH took the 5 they hold the tickets %q, want %q", got, want)
	}
	if n := s.Exchanged.Load(); n != 4 {
		t.Errorf("the world counts %d reissues after the second pass, want 4", n)
	}
	// The flight's record counts each booking once, however many passes
	// went over it: the 3 of the first pass and the 5 passengers of PAX003.
	if r.Reissued != 4 {
		t.Errorf("the flight's record counts %d bookings reissued after the second pass, want 4", r.Reissued)
	}
	s.Bill(ctx)
	if inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]; inv != nil {
		t.Errorf("before LH has flown the 5 it bills BA %+v, want nothing", inv)
	}
	// LH flies the 5. BA's advice of each new ticket is a message, and the
	// name list goes to the airport 1 time: LH has the 5 tickets first.
	lh, lh0902 := s.Tenants["LH"], by["LH0902"]
	within(t, "LH does not have the 5 tickets that BA advised", func() bool {
		advised := 0
		recs, _ := lh.Store.ListPNRs(ctx, 1000)
		for _, rec := range recs {
			for _, tk := range rec.Tickets {
				if tk.AdvisedBy == "BA" {
					advised++
				}
			}
		}
		return advised == 5
	})
	if _, fl := atTheCounter(ctx, t, lh, lh0902, s.BookingDate, 5); fl.Counts().Accepted != 5 {
		t.Fatalf("LH's check-in accepted %d of 5", fl.Counts().Accepted)
	}
	if err := lh.Board(ctx, lh0902, s.BookingDate, 14); err != nil {
		t.Fatal(err)
	}
	if err := lh.Close(ctx, lh0902, s.BookingDate); err != nil {
		t.Fatal(err)
	}
	flown := repeat(5, "BA0100 E") + ", " + repeat(5, "new LH0902 F")
	within(t, "BA was not told that LH flew the 5: they hold "+documents(t, ba, "PAX003"), func() bool { return documents(t, ba, "PAX003") == flown })
	s.Bill(ctx)
	inv := s.Billing().ByPair[interline.PairKey("LH", "BA")]
	if inv == nil || inv.Coupons != 5 || inv.Prorate != 75000 || inv.ServiceCharge != 6750 || inv.Net != 68250 {
		t.Errorf("LH bills BA %+v\nwant 5 coupons of 75000 cents, a service charge of 6750 and 68250 net", inv)
	}
	if got := w.scoreAt("BA", 540).Costs[costOtherCarriers]; inv != nil && got != inv.Net {
		t.Errorf("BA's scorecard has %d cents for the seats on other carriers, and LH bills %d", got, inv.Net)
	}
}
