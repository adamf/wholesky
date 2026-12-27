package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// preDay is a booking as the day's fill writes one: in the carrier's own
// book, sold before the day by the channel named, held on each leg in Y.
func preDay(n int, surname string, seats int, day time.Time, channel string, legs ...world.Flight) *pnr.PNR {
	booked := day.AddDate(0, 0, -30).Add(time.Duration(n) * time.Hour)
	rec := &pnr.PNR{RecordLocator: fmt.Sprintf("PAX%03d", n), Status: pnr.StatusTicketed, CreatedAt: booked, UpdatedAt: booked,
		Origin: pnr.Origin{Party: "1G", Agent: "1G0001", Channel: channel}}
	for i := 0; i < seats; i++ {
		rec.Passengers = append(rec.Passengers, pnr.Passenger{Ref: i + 1, Surname: surname, Given: string(rune('A' + i)), Title: "MS", Type: pnr.PaxAdult})
	}
	for k, f := range legs {
		rec.Segments = append(rec.Segments, pnr.Segment{Ref: k + 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y",
			Depart: day, WireDate: strings.ToUpper(day.Format("02Jan")), DepartTime: hhmm(f.DepMin), ArriveTime: hhmm(f.ArrMin),
			Board: f.From, Off: f.To, Status: "HK", Seats: seats})
	}
	return rec
}

// soldOn is the seats a carrier's inventory counts as sold on a flight
// today.
func soldOn(tn *host.Tenant, f world.Flight, day time.Time) int {
	n := 0
	for _, p := range tn.Inventory.Snapshot() {
		if p.Flight == f.Carrier+strings.TrimLeft(f.Number, "0") && p.Board == f.From && strings.EqualFold(p.Date, day.Format("02Jan")) {
			n += p.Sold
		}
	}
	return n
}

// holds is the flights a record holds a seat on, in the order flown.
func holds(t *testing.T, tn *host.Tenant, locator string) string {
	t.Helper()
	rec, err := tn.Store.GetPNR(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, sg := range rec.Segments {
		if sg.Status != "XX" {
			out = append(out, fmt.Sprintf("%s%s/%s %s%d", sg.Carrier, sg.FlightNum, sg.WireDate, sg.Status, sg.Seats))
		}
	}
	return strings.Join(out, " ")
}

// bootRerouteWorld starts the world of the routings with BA and LH on
// real sockets, at 09:00 with the clock stopped and every flight on
// time. BA0102, BA0302 and BA0304 have 3, 4 and 4 seats, BA0100 has 20
// and the others 10. BA0600 and BA0602 fly on from XBB to XCC at 12:40
// and 21:40. BA0104 at 15:00 does not fly, as in the world worked by
// hand. The distribution system's own engine works its queue at the
// interval given.
func bootRerouteWorld(ctx context.Context, t *testing.T, interval time.Duration) (*Sim, map[string]world.Flight) {
	t.Helper()
	return bootRerouteWorldIn(ctx, t, interval, "")
}

// bootRerouteWorldIn is bootRerouteWorld with the 4 airports in a country
// that is named. The world's own country has no law for a disrupted
// passenger, and a test of what passengers are owed needs one that has.
//
// extra is flights that the world has beside those.
func bootRerouteWorldIn(ctx context.Context, t *testing.T, interval time.Duration, country string, extra ...world.Flight) (*Sim, map[string]world.Flight) {
	t.Helper()
	_, m, _ := rerouteWorld(t)
	for i := range m.Airports {
		if country != "" {
			m.Airports[i].Country = country
		}
	}
	var carriers []world.Carrier
	for _, c := range m.Carriers {
		if c.Designator != "CX" {
			carriers = append(carriers, c)
		}
	}
	m.Carriers = carriers
	seats := map[string]int{"BA0100": 20, "BA0102": 3, "BA0302": 4, "BA0304": 4}
	var flights []world.Flight
	for _, f := range m.Flights {
		if f.Carrier == "CX" {
			continue
		}
		f.Seats = 10
		if n, ok := seats[f.Carrier+f.Number]; ok {
			f.Seats = n
		}
		flights = append(flights, f)
	}
	m.Flights = append(flights,
		world.Flight{Carrier: "BA", Number: "0600", From: "XBB", To: "XCC", DepMin: 760, ArrMin: 820, BlockMin: 60, Seats: 10, KM: 300},
		world.Flight{Carrier: "BA", Number: "0602", From: "XBB", To: "XCC", DepMin: 1300, ArrMin: 1360, BlockMin: 60, Seats: 10, KM: 300})
	m.Flights = append(m.Flights, extra...)
	s, err := Boot(ctx, m, Options{GDSCount: 1, IROPSInterval: interval, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.DSP = nil
	s.clock.Sync(time.Now(), 540, 0)
	by := map[string]world.Flight{}
	for _, fs := range s.Flights {
		for _, f := range fs {
			by[f.Carrier+f.Number] = f
			flies(s, f)
		}
	}
	s.fate.Update(by["BA0104"], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	return s, by
}

// A booking that a distribution system holds is that system's to move,
// and it goes the same ways. The passenger booked XAA to XBB on BA0100
// and on to XCC on BA0600, through the distribution system. BA0100 is
// cancelled. The system's engine moves the passenger for the rest of the
// trip: BA0400 flies XAA to XCC direct, and both of the old legs go.
// Before 23 December 2026 the engine moved the first leg to the next
// flight of its pair, BA0102, which lands at 13:40. BA0600 leaves at
// 12:40, so the passenger kept a seat on a flight they could not reach.
//
// BA's own system leaves the booking alone, and counts its 1 seat as
// held elsewhere.
func TestADistributionSystemsBookingGoesTheSameWays(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, 200*time.Millisecond)
	ba, day := s.Tenants["BA"], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	seg := func(f world.Flight) gateway.BookingSegment {
		return gateway.BookingSegment{Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Date: wire, Board: f.From, Off: f.To, Seats: 1,
			DepartTime: hhmm(f.DepMin), ArriveTime: hhmm(f.ArrMin)}
	}
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{
		Passengers: []gateway.BookingPassenger{{Surname: "THROUGH", Given: "ANN", Title: "MS"}},
		Segments:   []gateway.BookingSegment{seg(by["BA0100"]), seg(by["BA0600"])},
		Agent:      "wholesky", Channel: "sim",
	})
	if err != nil {
		t.Fatal(err)
	}
	loc := res.PNR.RecordLocator
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		if ok, _ := s.Settled(ctx, loc); ok {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("the booking was never confirmed")
		}
	}
	if a, b := soldOn(ba, by["BA0100"], day), soldOn(ba, by["BA0600"], day); a != 1 || b != 1 {
		t.Fatalf("BA counts %d and %d seats sold on the 2 legs, want 1 and 1", a, b)
	}
	if _, err := (seatWorld{s}).Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	held := func() string {
		rec, err := s.GDSStore.GetPNR(ctx, loc)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, sg := range rec.Segments {
			if sg.Status != "XX" {
				out = append(out, sg.Carrier+sg.FlightNum+" "+sg.Status)
			}
		}
		return strings.Join(out, ", ")
	}
	for wait := time.Now().Add(40 * time.Second); held() != "BA0400 HK"; time.Sleep(50 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the distribution system's record holds %q, want BA0400 alone", held())
		}
	}
	// The carrier's book agrees, when the cancellations of the 2 old legs
	// have reached it.
	want := map[string]int{"BA0100": 0, "BA0600": 0, "BA0400": 1, "BA0102": 0}
	agreed := func() bool {
		for n, k := range want {
			if soldOn(ba, by[n], day) != k {
				return false
			}
		}
		return true
	}
	for wait := time.Now().Add(20 * time.Second); !agreed(); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(wait) {
			for n, k := range want {
				t.Errorf("%s has %d seats sold, want %d", n, soldOn(ba, by[n], day), k)
			}
			recs, _ := ba.Store.FindPNRsEverOnFlight(ctx, "BA0100", wire, 10)
			for _, rec := range recs {
				t.Logf("BA's copy %s: %s", rec.RecordLocator, holds(t, ba, rec.RecordLocator))
			}
			break
		}
	}
	if r, ok := ba.ReaccommodationOf(by["BA0100"]); !ok || r.Seats != 0 || r.Elsewhere != 1 || r.Moved != 0 {
		t.Errorf("BA's own system: %+v, want no booking of its own and 1 seat held elsewhere", r)
	}
}

// A carrier cancels a flight, and the passengers who bought before the
// day are moved. Until 23 December 2026 only a distribution system moved
// passengers, and only the ones whose booking it held a copy of. A day's
// fill writes its bookings to the carrier's book alone, so on a filled
// day nearly nobody was moved, and the cancelled flight kept its sold
// count.
//
// The world is the one the routings are worked in by hand, with BA and
// LH. At 09:00 BA cancels BA0100, XAA to XBB at 10:00. Its own book has 6
// bookings on it: of 2, 3, 2, 1 and 4 passengers in Y, booked in that
// order, and then 2 passengers in J. It also has 1 booking of 1 that
// came from a distribution system over the link. Every BA flight
// tomorrow was full at midnight.
//
//   - The 2 in J have the first call, though they booked last. They take
//     2 of the 3 seats of BA0102 at 12:00.
//   - The first 2 in Y do not fit the 1 seat left. They go over the hub
//     on BA0200 and BA0302, which have 10 and 4 seats.
//   - The 3 do not fit the 2 seats left on BA0302. They go over the hub
//     on BA0202 and BA0304, which have 10 and 4.
//   - The next 2 take the 2 seats left on BA0302, with BA0200.
//   - The 1 was to connect at XBB to BA0600 for XCC. BA0400 flies XAA to
//     XCC direct at 10:40: the passenger takes it, and the seat on
//     BA0600 goes back on sale.
//   - The 4 fit nowhere on BA, today or tomorrow. They stay on the
//     cancelled flight. BA's policy is its own flights and its partners,
//     and LH is not a partner.
//   - The booking from the distribution system is not BA's to move.
//
// So 10 of the 14 are moved, 3 on an own flight and 7 over a connection,
// and BA0100 still counts 5 seats sold. Then the seat allows any carrier
// for the flight: BA asks LH for 4 seats on LH0902 over the link, LH
// confirms them from its own inventory, and BA0100 counts 1.
//
// Nobody has a contact, and each party answers at the airport
// (host/notices.go). The numbers of the bookings for their answers are
// 0.4265, 0.6665, 0.9065, 0.1465 for the 1, and 0.8675 for the 2 in J: 4
// parties accept, and the 1 asks for another flight than BA0400. The
// engine finds it no other way to XCC, and it keeps BA0400. Until 24
// December 2026 no party answered.
func TestTheCarrierMovesThePassengersOfItsOwnBook(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, lh, day := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate
	dead := by["BA0100"]
	recs := []*pnr.PNR{
		preDay(1, "TWO", 2, day, "ota", dead),
		preDay(2, "THREE", 3, day, "ota", dead),
		preDay(3, "PAIR", 2, day, "tmc", dead),
		preDay(4, "ONWARD", 1, day, "direct", dead, by["BA0600"]),
		preDay(5, "FOUR", 4, day, "agency", dead),
		preDay(6, "THEIRS", 1, day, "typeb", dead),
		preDay(7, "FRONT", 2, day, "direct", dead),
	}
	recs[6].Segments[0].Class = "J"
	// The 2 that the carrier sold itself are priced, and the ledger has
	// counted them, as the day's fill does: 150 dollars a leg for each
	// passenger.
	for _, rec := range []*pnr.PNR{recs[3], recs[6]} {
		rec.Origin = pnr.Origin{Party: "BA", Agent: "web", Channel: "direct"}
		pr := &pnr.Pricing{Currency: "USD"}
		for _, p := range rec.Passengers {
			pp := pnr.PassengerPricing{Ref: p.Ref, Type: "ADT"}
			for range rec.Segments {
				pp.Segments = append(pp.Segments, 15000)
				pp.Base += 15000
			}
			pp.Total = pp.Base
			pr.Passengers = append(pr.Passengers, pp)
			pr.Base, pr.Total = pr.Base+pp.Base, pr.Total+pp.Total
		}
		rec.Pricing = pr
		s.Ledger.Load(rec)
	}
	if got := s.Ledger.Total(); got != 60000 {
		t.Fatalf("the ledger has %d cents for 4 fares of 150 dollars, want 60000", got)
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
	if n := soldOn(ba, dead, day); n != 15 {
		t.Fatalf("BA0100 has %d seats sold before it is cancelled, want 15", n)
	}
	// BA0102's name list has gone to the airport: the 2 who are moved onto
	// it are an addition to the list.
	if !listed(ctx, t, ba, by["BA0102"], day) {
		t.Fatal("BA0102 did not open at the airport")
	}

	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	// Each party is at the airport when the pass has ended, and answers.
	pass := func(n int) host.Reaccommodated { return passOver(t, ba, dead, n) }
	r := pass(1)
	if r.Bookings != 6 || r.Seats != 14 || r.Elsewhere != 1 || r.Moved != 10 || r.Left != 4 || r.Policy != host.ReaccomPartners ||
		r.ByKind[kindOwn] != 3 || r.ByKind[kindConnection] != 7 || len(r.ByKind) != 2 {
		t.Errorf("after the first pass: %+v\nwant 6 bookings, 14 seats, 1 elsewhere, 10 moved (3 on an own flight, 7 over a connection), 4 left", r)
	}
	if len(r.List) != 6 || r.List[0].Locator != "PAX005" || r.List[0].Left == "" || r.List[0].Seats != 4 {
		t.Errorf("the list begins with %+v, want the 4 who are left", r.List)
	}
	if got, want := counts(r.Answers), "accepted=4 another flight: none, keeps the flight=1"; got != want || r.Refunded != 0 || r.ToAnswer != 0 {
		t.Errorf("the answers at the airport are %q, with %d refunded and %d still to answer\nwant %q, 0 and 0", got, r.Refunded, r.ToAnswer, want)
	}
	if n := s.Rebooked.Load(); n != 5 {
		t.Errorf("the world counts %d bookings moved, want 5", n)
	}
	// A booking that is moved is no new sale: the ledger has its fare
	// once.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != 60000 {
		t.Errorf("the ledger has %d cents after the passengers were moved, want the 60000 it had", got)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		"PAX001": "BA0200/" + wire + " HK2 BA0302/" + wire + " HK2",
		"PAX002": "BA0202/" + wire + " HK3 BA0304/" + wire + " HK3",
		"PAX003": "BA0200/" + wire + " HK2 BA0302/" + wire + " HK2",
		"PAX004": "BA0400/" + wire + " HK1",
		"PAX005": "BA0100/" + wire + " HK4",
		"PAX006": "BA0100/" + wire + " HK1",
		"PAX007": "BA0102/" + wire + " HK2",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("%s holds %q, want %q", loc, got, want)
		}
	}
	for n, want := range map[string]int{"BA0100": 5, "BA0102": 2, "BA0200": 4, "BA0302": 4, "BA0202": 3, "BA0304": 3, "BA0400": 1, "BA0600": 0} {
		if got := soldOn(ba, by[n], day); got != want {
			t.Errorf("%s has %d seats sold, want %d", n, got, want)
		}
	}
	// The airport of BA0102 hears of the 2 in an ADL.
	key := dcs.Key{Flight: "BA0102", Date: wire, Board: "XAA"}
	onList := 0
	for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait) && onList != 2; time.Sleep(25 * time.Millisecond) {
		onList = 0
		if fl, err := ba.DCS.Flight(key); err == nil {
			for _, p := range fl.Passengers {
				if p.Surname == "FRONT" {
					onList++
				}
			}
		}
	}
	if onList != 2 {
		t.Errorf("departure control has %d of the 2 passengers who were moved to BA0102", onList)
	}

	// What a seat reads, and the lever.
	v, ok := w.Reaccommodation("BA", "", "")
	view, _ := v.(reaccomView)
	if !ok || view.Cancelled != 1 || view.Seats != 14 || view.Moved != 10 || view.Left != 4 || view.Policy != host.ReaccomPartners || len(view.Flights) != 1 || view.Flights[0].List != nil {
		t.Errorf("the carrier's view: %+v", v)
	}
	one, ok := w.Reaccommodation("BA", "BA100", "XAA")
	if flight, _ := one.(host.Reaccommodated); !ok || len(flight.List) != 6 || flight.Left != 4 {
		t.Errorf("the flight's own view: %+v", one)
	}
	if _, ok := w.Reaccommodation("BA", "BA0102", "XAA"); ok {
		t.Error("a flight that is not cancelled has a list of passengers moved")
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0102", Board: "XAA", Policy: "any"}); err == nil {
		t.Error("a flight that is not cancelled was taken for one")
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "everyone"}); err == nil {
		t.Error("a policy that does not exist was taken")
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	r = pass(2)
	if r.Moved != 14 || r.Left != 0 || r.ByKind[kindOther] != 4 || r.Policy != host.ReaccomAny || r.Seats != 14 || r.Bookings != 6 {
		t.Errorf("after any carrier was allowed: %+v\nwant 14 moved, 4 of them on another airline, and none left", r)
	}
	if n := s.Rebooked.Load(); n != 6 {
		t.Errorf("the world counts %d bookings moved, want 6", n)
	}
	if got, want := holds(t, ba, "PAX005"), "LH0902/"+wire+" HK4"; got != want {
		t.Errorf("the 4 hold %q, want %q", got, want)
	}
	if a, b := soldOn(ba, dead, day), soldOn(lh, by["LH0902"], day); a != 1 || b != 4 {
		t.Errorf("seats sold: BA0100 %d, LH0902 %d, want 1 and 4", a, b)
	}
	// The standing policy is BA's still: the lever with a flight is for
	// that flight.
	if ba.ReaccomPolicy() != host.ReaccomPartners {
		t.Errorf("the standing policy is %q after a pass under another", ba.ReaccomPolicy())
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Policy: "own"}); err != nil || ba.ReaccomPolicy() != host.ReaccomOwn {
		t.Errorf("the standing policy is %q after it was set to own: %v", ba.ReaccomPolicy(), err)
	}
	// The list is a day's. The policy is the carrier's and stays.
	ba.NewDay()
	if got := ba.Reaccommodation(true); len(got) != 0 || ba.ReaccomPolicy() != host.ReaccomOwn {
		t.Errorf("after midnight the carrier has %d cancelled flights listed and the policy %q", len(got), ba.ReaccomPolicy())
	}
}

// On a filled day a cancelled flight gives up the seats of the
// passengers who are moved. The world is the compiled one of 4 carriers
// with its flights 85 per cent full before the day. At 05:00 the largest
// carrier cancels the 6 fullest of its flights that leave after 08:00.
//
// The figures are not worked by hand here: they are the laws that every
// such day keeps. Each passenger of the carrier's own book is moved, is
// left, or has the money back, and none is lost or counted twice. The
// cancelled flight counts as sold the passengers who are left on it and no
// more. No cabin anywhere holds more than it may. A booking that was moved
// holds no seat on the cancelled flight, and one that was left holds its
// seat still. A booking that was moved has its tickets reissued: each
// open coupon is for a flight that the booking holds, and the world
// counts each reissue.
//
// The bookings of a filled day have contacts, and the carrier tells its
// passengers at once (notices_test.go). Since 24 December 2026 a party
// with a new flight can ask for the money back, and each such party
// answers: when it is told, or at the airport when it was not told. The
// test has each party at the airport before it reads the lists. A booking
// with the money back is not on the cancelled flight, and each coupon
// that it has open is for a flight that it still holds: the refund is of
// the cancelled leg, and not of a leg that the booking keeps. Before that
// day every booking of the list was moved or left, and the test held each
// list to that.
func TestACancelledFlightOfAFilledDayGivesUpItsSeats(t *testing.T) {
	if raceEnabled {
		t.Skip("a filled world and 1,175 passengers moved: the 2 tests of the world worked by hand run the same code under the race detector")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.85, FillSeed: 3, IROPSInterval: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	s.clock.Sync(time.Now(), 5*60, 0)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	code := ""
	for c, fs := range s.Flights {
		if len(fs) > len(s.Flights[code]) || (len(fs) == len(s.Flights[code]) && c < code) {
			code = c
		}
	}
	tn, day := s.Tenants[code], s.BookingDate
	var later []world.Flight
	for _, f := range s.Flights[code] {
		flies(s, f)
		if f.DepMin >= 8*60 {
			later = append(later, f)
		}
	}
	sort.Slice(later, func(i, j int) bool {
		if a, b := soldOn(tn, later[i], day), soldOn(tn, later[j], day); a != b {
			return a > b
		}
		return later[i].Number+later[i].From < later[j].Number+later[j].From
	})
	if len(later) < 6 || soldOn(tn, later[5], day) == 0 {
		t.Fatalf("%s has %d flights after 08:00 and the sixth fullest holds %d: the day was not filled", code, len(later), soldOn(tn, later[5], day))
	}
	var dead []world.Flight
	before := map[string]int{}
	w := seatWorld{s}
	// The 6 fullest flights are cancelled one at a time, and each pass
	// ends before the next flight's count is read. A pass can move its
	// passengers onto a flight that is cancelled next: read while that
	// pass ran, the count was short of the passengers still to come, by 3
	// seats on a day whose travellers connect more.
	//
	// A cancelled flight leaves its aircraft where it is, and the plan
	// cancels the next flight of that aircraft. Such a flight is not one
	// of the 6: the seat cannot cancel it again. On 27 December 2026, with
	// the base fares less the taxes, the fifth fullest flight was the
	// flight back of the third.
	for _, f := range later {
		if len(dead) == 6 {
			break
		}
		if s.fate.Of(f).Cancelled {
			continue
		}
		n := len(dead)
		dead = append(dead, f)
		before[f.Number+f.From] = soldOn(tn, f, day)
		if _, err := w.Act(ctx, code, airline.Action{Kind: "cancel", Flight: f.Carrier + f.Number, Board: f.From}); err != nil {
			t.Fatal(err)
		}
		done := func() bool {
			rs := tn.Reaccommodation(false)
			if len(rs) != n+1 {
				return false
			}
			for _, r := range rs {
				if r.Working || r.Passes == 0 {
					return false
				}
			}
			return true
		}
		for wait := time.Now().Add(2 * time.Minute); !done(); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(wait) {
				t.Fatalf("the passes did not end: %+v", tn.Reaccommodation(false))
			}
		}
	}
	if len(dead) != 6 {
		t.Fatalf("the test cancelled %d flights of %s, and it wants 6", len(dead), code)
	}
	// Each party that was not told comes to the airport, and answers.
	tn.AtTheAirport(24 * 60)
	for wait := time.Now().Add(2 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
		busy := false
		for _, r := range tn.Reaccommodation(false) {
			busy = busy || r.Working
		}
		if !busy {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("the answers at the airport did not end: %+v", tn.Reaccommodation(false))
		}
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	// A pass can move a party onto a flight that is cancelled next. That
	// flight's list then has what the party did, and its money back when
	// the party asked for it there.
	backLater := map[string]bool{}
	for _, f := range dead {
		if r, ok := tn.ReaccommodationOf(f); ok {
			for _, m := range r.List {
				if m.Refunded {
					backLater[m.Locator] = true
				}
			}
		}
	}
	seats, moved, left, refunded, told, atAirport := 0, 0, 0, 0, 0, 0
	reissues := int64(0)
	kinds := map[string]int{}
	for _, f := range dead {
		r, ok := tn.ReaccommodationOf(f)
		if !ok {
			t.Fatalf("%s%s has no list", f.Carrier, f.Number)
		}
		seats, moved, left, refunded, told = seats+r.Seats, moved+r.Moved, left+r.Left, refunded+r.Refunded, told+r.Told
		for k, n := range r.ByKind {
			kinds[k] += n
		}
		if r.Seats+r.Elsewhere != before[f.Number+f.From] {
			t.Errorf("%s: the book held %d seats, and the list has %d of the carrier's own and %d elsewhere", r.Flight, before[f.Number+f.From], r.Seats, r.Elsewhere)
		}
		if r.Moved+r.Left+r.Refunded != r.Seats {
			t.Errorf("%s: %d moved, %d left and %d with the money back are not the %d seats of the carrier's own book", r.Flight, r.Moved, r.Left, r.Refunded, r.Seats)
		}
		if got := soldOn(tn, f, day); got != r.Left+r.Elsewhere {
			t.Errorf("%s still counts %d seats sold, with %d passengers left on it and %d held elsewhere", r.Flight, got, r.Left, r.Elsewhere)
		}
		for _, m := range r.List {
			rec, err := tn.Store.GetPNR(ctx, m.Locator)
			if err != nil {
				t.Fatal(err)
			}
			on, holding := false, 0
			for _, sg := range rec.Segments {
				on = on || (sg.Status != "XX" && sg.FlightNum == f.Number && sg.Board == f.From && sg.WireDate == wire)
				if sg.Status != "XX" {
					holding++
				}
			}
			if on != (m.Left != "") {
				t.Errorf("%s of %s: on the cancelled flight %v, and the list says left %q", m.Locator, r.Flight, on, m.Left)
			}
			// The fill gives each passenger a ticket with a coupon for
			// each leg.
			open, stale := 0, 0
			for _, tk := range rec.Tickets {
				for _, c := range tk.Coupons {
					if c.Status != pnr.CouponOpen {
						continue
					}
					open++
					if sg := rec.SegmentByRef(c.SegmentRef); sg == nil || sg.Status == "XX" {
						stale++
					}
				}
			}
			switch {
			case m.Refunded:
				// A party that asked for the money back: each coupon that is
				// still to be flown is for a flight that it holds. A booking
				// that holds no flight has no open coupon.
				if m.Left != "" || m.Answer != host.AnswerRefund || stale != 0 || (holding == 0 && open != 0) {
					t.Errorf("%s of %s has the money back: left %q, answer %q, and it holds %d flights with %d open coupons, %d of them for a flight that it does not hold", m.Locator, r.Flight, m.Left, m.Answer, holding, open, stale)
				}
			case m.Left == "" && holding == 0 && backLater[m.Locator]:
				// The party was moved onto a flight that was cancelled
				// next, and asked for the money back there. That flight's
				// list has the money back. The booking holds no flight, so
				// it has no open coupon.
				if !m.Reissued || open != 0 {
					t.Errorf("%s of %s was moved, and has the money back on a later list: the list says reissued %v, and its tickets have %d open coupons", m.Locator, r.Flight, m.Reissued, open)
				}
			case m.Left == "" && (!m.Reissued || open == 0 || stale != 0):
				t.Errorf("%s of %s was moved: the list says reissued %v, and its tickets have %d open coupons, %d of them for a flight that it does not hold", m.Locator, r.Flight, m.Reissued, open, stale)
			}
			// A party with new flights has answered, unless it no longer
			// holds them: a party that the next cancellation moved on
			// answers for that flight. A party that is left has no answer.
			if m.Left != "" && m.Answer != "" {
				t.Errorf("%s of %s is left and answers %q", m.Locator, r.Flight, m.Answer)
			}
			if m.Left == "" && m.Answer == "" && (m.Told || m.AnswersAt != 0) {
				t.Errorf("%s of %s has new flights and no answer: %+v", m.Locator, r.Flight, m)
			}
			if m.Left == "" && !m.Told && m.Answer != "" {
				atAirport++
			}
			if m.Reissued {
				reissues++
			}
		}
	}
	if moved == 0 {
		t.Errorf("nobody was moved off 6 flights with %d passengers", seats)
	}
	if told == 0 || refunded == 0 {
		t.Errorf("of %d passengers %d were told and %d asked for the money back: the day's bookings have no contacts", seats, told, refunded)
	}
	if atAirport == 0 {
		t.Errorf("of %d passengers no party that was not told answered at the airport", seats)
	}
	if n := s.Exchanged.Load(); n != reissues || n == 0 {
		t.Errorf("the world counts %d reissues, and the lists have %d bookings whose tickets were reissued", n, reissues)
	}
	if v := s.Invariants(); !v.OK() {
		t.Errorf("cabins hold more than they may after the passengers were moved: %+v", v.Oversold)
	}
	t.Logf("%s: 6 flights, %d passengers in its own book, %d moved (%v), %d left, %d with the money back; %d were told", code, seats, moved, kinds, left, refunded, told)
}
