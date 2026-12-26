package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/distribution"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/world"
)

// The minutes after which an agency tells its customer: from half of its
// kind's minutes to half as many again. An online agency has 10 minutes,
// so 5 to 15. A travel management company has 30, so 15 to 45. A travel
// agent has 120, so 60 to 180. A booking has the same minutes each time.
func TestTheMinutesOfAnAgency(t *testing.T) {
	for kind, want := range map[string][2]int{market.OTA: {5, 15}, market.TMC: {15, 45}, market.Agency: {60, 180}} {
		lo, hi := 1<<30, -1
		for n := 0; n < 2000; n++ {
			loc := fmt.Sprintf("L%05d", n)
			m := agencyMinutes(kind, loc)
			if m != agencyMinutes(kind, loc) {
				t.Fatalf("%s has 2 numbers of minutes", loc)
			}
			lo, hi = min(lo, m), max(hi, m)
		}
		if lo != want[0] || hi != want[1] {
			t.Errorf("the bookings of a %s are told after %d to %d minutes, want %d to %d", kind, lo, hi, want[0], want[1])
		}
	}
}

// What a seat reads of the bookings that distribution systems hold, worked
// by hand. BA0100 has 4 bookings and BA0102 has 1.
//
//	an online agency  2  told by the carrier at once       accepted
//	a company         1  told by the agency after 20       the money back
//	a travel agent    3  told at the airport after 100     no flight
//	a travel agent    1  not told yet
//	a travel agent    2  on BA0102, told by the agency after 10, accepted
//
// 8 of the 9 passengers are told, after (0*2 + 20 + 100*3 + 10*2) / 8 =
// 42.5 minutes. The travel agents told 5 of their 6, after (300 + 20) / 5
// = 64 minutes. On BA0100 alone 6 of 7 are told.
//
// The fares of BA0100 were 300,000 cents for 20 seats. Of the passengers
// held elsewhere whose answers are known, 1 has the money back, 3 have no
// flight and 2 keep a flight. The 4 have their fares back in full, 60,000
// cents. The list had taken a quarter of the fares of the 6, 22,500. The
// refunds are 37,500 more.
func TestWhatASeatReadsOfTheBookingsHeldElsewhere(t *testing.T) {
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB"}
	g := world.Flight{Carrier: "BA", Number: "0102", From: "XAA", To: "XBB"}
	s := &Sim{}
	s.agencies.held = map[string]*HeldBooking{
		"a": {Locator: "A", Kind: market.OTA, Seats: 2, Event: heldCancelled, f: f, done: true, Told: true, ToldBy: toldByCarrier, Answer: host.AnswerAccepted},
		"b": {Locator: "B", Kind: market.TMC, Seats: 1, Event: heldCancelled, f: f, done: true, Told: true, ToldBy: toldByAgency, AfterMin: 20, Answer: host.AnswerRefund, Refunded: true},
		"c": {Locator: "C", Kind: market.Agency, Seats: 3, Event: heldCancelled, f: f, done: true, Told: true, ToldBy: toldAtAirport, AfterMin: 100, Left: true},
		"d": {Locator: "D", Kind: market.Agency, Seats: 1, Event: heldCancelled, f: f},
		"e": {Locator: "E", Kind: market.Agency, Seats: 2, Event: heldRetimed, f: g, done: true, Told: true, ToldBy: toldByAgency, AfterMin: 10, Answer: host.AnswerAccepted},
		"x": {Locator: "X", Kind: market.OTA, Seats: 9, Event: heldCancelled, f: world.Flight{Carrier: "LH", Number: "0100", From: "XAA"}, done: true, Told: true, ToldBy: toldByAgency},
	}
	s.agencies.order = []string{"a", "b", "c", "d", "e", "x"}
	v := s.heldOf("BA", nil, true)
	if v.Bookings != 5 || v.Passengers != 9 || v.Told != 8 || v.ToTell != 1 || v.AfterMin != 42.5 || v.Refunded != 1 || v.Left != 3 || len(v.List) != 5 {
		t.Errorf("the day of BA: %+v\nwant 5 bookings of 9 passengers, 8 told after 42.5 minutes, 1 to tell, 1 with the money back and 3 with no flight", v)
	}
	if got, want := counts(v.By), "agency=3 airport=3 carrier=2"; got != want {
		t.Errorf("who told the passengers: %q, want %q", got, want)
	}
	if got, want := counts(v.Answers), "accepted=2 refund=1"; got != want {
		t.Errorf("the answers: %q, want %q", got, want)
	}
	for kind, want := range map[string]heldKind{market.OTA: {Bookings: 1, Passengers: 2, Told: 2}, market.TMC: {Bookings: 1, Passengers: 1, Told: 1, AfterMin: 20},
		market.Agency: {Bookings: 3, Passengers: 6, Told: 5, AfterMin: 64}} {
		k := v.Kinds[kind]
		if k == nil || k.Bookings != want.Bookings || k.Passengers != want.Passengers || k.Told != want.Told || k.AfterMin != want.AfterMin {
			t.Errorf("the bookings of a %s: %+v, want %+v", kind, k, want)
		}
	}
	if v.Minutes[market.OTA] != 10 || v.Minutes[market.TMC] != 30 || v.Minutes[market.Agency] != 120 {
		t.Errorf("the world's minutes are %v, want 10, 30 and 120", v.Minutes)
	}
	if one := s.heldOf("BA", &f, false); one.Bookings != 4 || one.Passengers != 7 || one.Told != 6 || len(one.List) != 0 {
		t.Errorf("BA0100 alone: %+v\nwant 4 bookings of 7 passengers, 6 told, and no list", one)
	}
	back, left, kept := s.heldSeats(f, heldCancelled)
	if back != 1 || left != 3 || kept != 2 {
		t.Errorf("the seats of BA0100 whose answers are known: %d with the money back, %d with no flight and %d that keep one, want 1, 3 and 2", back, left, kept)
	}
	if b, l, k := s.heldSeats(g, heldCancelled); b+l+k != 0 {
		t.Errorf("BA0102 was not cancelled, and has %d seats of a cancellation", b+l+k)
	}
	if got := elsewhereRefunds(300000, 20, back, left, kept); got != 37500 {
		t.Errorf("the refunds change by %d cents, want 37500", got)
	}
	if got := elsewhereRefunds(300000, 0, 1, 1, 1); got != 0 {
		t.Errorf("a flight with no seat changes the refunds by %d", got)
	}
}

// agencyOfKind is the first agency of a kind in the world.
func agencyOfKind(t *testing.T, s *Sim, kind string) distribution.Agency {
	t.Helper()
	for _, a := range s.commerce.agencies {
		if a.Kind == kind {
			return a
		}
	}
	t.Fatalf("the world has no agency of the kind %s", kind)
	return distribution.Agency{}
}

// agencyBooks has an agency book 1 passenger on a flight of today through
// the distribution system, and waits for the carrier's answer.
func agencyBooks(ctx context.Context, t *testing.T, s *Sim, a distribution.Agency, surname string, f world.Flight, email, mobile string, refused bool) string {
	t.Helper()
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{
		Passengers: []gateway.BookingPassenger{{Surname: surname, Given: "ANN", Title: "MS", Email: email, Mobile: mobile, ContactRefused: refused}},
		Segments: []gateway.BookingSegment{{Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Date: wire, Board: f.From, Off: f.To, Seats: 1,
			DepartTime: hhmm(f.DepMin), ArriveTime: hhmm(f.ArrMin)}},
		Agent: a.Code, ReceivedFrom: a.Name, Channel: "sim",
	})
	if err != nil {
		t.Fatal(err)
	}
	loc := res.PNR.RecordLocator
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		if ok, _ := s.Settled(ctx, loc); ok {
			return loc
		}
		if time.Now().After(wait) {
			t.Fatalf("the booking of %s was never confirmed", surname)
		}
	}
}

// heldBy is the world's record of an agency's booking after an event, when
// the distribution system has put it on its queue.
func heldBy(t *testing.T, s *Sim, locator, event string) *HeldBooking {
	t.Helper()
	for wait := time.Now().Add(20 * time.Second); time.Now().Before(wait); time.Sleep(25 * time.Millisecond) {
		s.agencies.mu.Lock()
		for _, hb := range s.agencies.held {
			if hb.Locator == locator && hb.Event == event {
				s.agencies.mu.Unlock()
				return hb
			}
		}
		s.agencies.mu.Unlock()
	}
	t.Fatalf("the agency of %s was never given the task of the flight that was %s", locator, event)
	return nil
}

// gdsHolds is the flights that the distribution system's record holds, each
// with its status, and the pending tasks of the record's schedule changes.
func gdsHolds(ctx context.Context, t *testing.T, s *Sim, locator string) (held string, tasks int) {
	t.Helper()
	rec, err := s.GDSStore.GetPNR(ctx, locator)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, sg := range rec.Segments {
		if sg.Status != "XX" {
			out = append(out, sg.Carrier+sg.FlightNum+" "+sg.Status)
		}
	}
	items, _ := s.GDSStore.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, PNRID: rec.ID})
	return strings.Join(out, ", "), len(items)
}

// movedBy waits until the distribution system's engine has other flights
// for an agency's booking.
func movedBy(t *testing.T, s *Sim, hb *HeldBooking) {
	t.Helper()
	for wait := time.Now().Add(40 * time.Second); time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
		s.agencies.mu.Lock()
		moved := hb.moved
		s.agencies.mu.Unlock()
		if moved {
			return
		}
	}
	t.Fatalf("the distribution system found no flight for %s", hb.Locator)
}

// fullTomorrow has every BA flight of tomorrow full, so that the ways of a
// test are those of today.
func fullTomorrow(s *Sim) {
	s.rev.mu.Lock()
	s.rev.window = map[string]fill.Result{}
	for _, f := range s.Flights["BA"] {
		s.rev.window[legName("BA", f.Number, f.From)] = fill.Result{Seats: f.Seats, Booked: f.Seats, Classes: map[string]int{"Y": f.Seats}}
	}
	s.rev.mu.Unlock()
}

// An agency tells its customer of a cancelled flight, and the customer
// answers through it. The world of the routings is at 04:00, in the
// United States. 6 agencies' bookings of 1 passenger are on BA0100 at
// 10:00, made through the distribution system:
//
//	1  an online agency  an address and a number
//	2  a company         no contact
//	3  a travel agent    refused to give a contact
//	4  an online agency  no contact
//	5  a company         an address
//	6  a travel agent    no contact
//
// BA tells its passengers at once, and cancels BA0100. The distribution
// system marks each segment and puts each booking on its queue. Its engine
// finds each booking other flights, which are TK until the agency accepts:
// the 3 seats of BA0102, and the hub.
//
// BA's own copy of bookings 1 and 5 has a contact, so BA tells those 2
// passengers itself, of the cancellation and of the new flights: 4
// notices, at 04:00. The passenger of booking 3 refused, and is not
// reached. Bookings 2, 4 and 6 are the agency's alone.
//
// No agency has told anybody at 04:04. The online agency tells its
// customers 5 to 15 minutes after the task, the company 15 to 45, and the
// travel agent 60 to 180. Each of those is before 07:10, the first minute
// at which a passenger of the flight is at the airport. So the 2
// passengers of the carrier's notices are told by the carrier after 0
// minutes, and the other 4 by their agencies after the agency's minutes.
//
// Each customer answers by its own number, as a passenger of the carrier's
// own book does. The booking of a customer who accepts, or who asks for
// another flight, holds its flights as HK with no task left. The booking
// of a customer who asks for the money back holds nothing.
func TestAnAgencyTellsItsCustomerOfACancelledFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, 200*time.Millisecond, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	fullTomorrow(s)
	ba, dead := s.Tenants["BA"], by["BA0100"]
	w := seatWorld{s}
	ota, tmc, agent := agencyOfKind(t, s, market.OTA), agencyOfKind(t, s, market.TMC), agencyOfKind(t, s, market.Agency)
	locs := []string{
		agencyBooks(ctx, t, s, ota, "ONE", dead, "one@example.com", "+1 202 555 0141", false),
		agencyBooks(ctx, t, s, tmc, "TWO", dead, "", "", false),
		agencyBooks(ctx, t, s, agent, "THREE", dead, "", "", true),
		agencyBooks(ctx, t, s, ota, "FOUR", dead, "", "", false),
		agencyBooks(ctx, t, s, tmc, "FIVE", dead, "five@example.org", "", false),
		agencyBooks(ctx, t, s, agent, "SIX", dead, "", "", false),
	}
	kinds := []string{market.OTA, market.TMC, market.Agency, market.OTA, market.TMC, market.Agency}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	held := make([]*HeldBooking, len(locs))
	for i, loc := range locs {
		held[i] = heldBy(t, s, loc, heldCancelled)
		movedBy(t, s, held[i])
	}
	for i, hb := range held {
		got, tasks := gdsHolds(ctx, t, s, hb.Locator)
		if !strings.HasSuffix(got, " TK") || strings.Contains(got, "BA0100") || tasks != 1 {
			t.Errorf("before its agency acts, booking %d holds %q with %d tasks: want its new flights as TK, and 1 task for the agent", i+1, got, tasks)
		}
		if hb.own == "" || hb.Kind != kinds[i] || hb.QueuedAt != 240 || hb.Seats != 1 {
			t.Errorf("booking %d is %+v, with the carrier's locator %q: want a %s with 1 seat, queued at minute 240", i+1, *hb, hb.own, kinds[i])
		}
		if want := 240 + agencyMinutes(kinds[i], hb.Locator); hb.TellsAt != want || hb.AirportAt < 430 || hb.AirportAt > 554 {
			t.Errorf("the agency of booking %d tells at minute %d, and the party is at the airport at %d: want %d, and from 430 to 554", i+1, hb.TellsAt, hb.AirportAt, want)
		}
	}
	// What the carrier told by itself.
	time.Sleep(200 * time.Millisecond)
	if n, _ := ba.Notices(); counts(n.ByKind) != "cancelled=2 moved=2" || counts(n.NotReached) != "refused=1" {
		t.Errorf("the carrier's own notices: %q, not reached %q\nwant cancelled=2 moved=2, and refused=1", counts(n.ByKind), counts(n.NotReached))
	}
	if v := s.heldOf("BA", nil, false); v.Bookings != 6 || v.Passengers != 6 || v.Told != 0 || v.ToTell != 6 {
		t.Errorf("before any agency acts: %+v\nwant 6 bookings of 6 passengers, none told", v)
	}
	s.agenciesAt(ctx, 244)
	s.agencies.wg.Wait()
	if v := s.heldOf("BA", nil, false); v.Told != 0 {
		t.Errorf("at 04:04 %d passengers are told, and no agency tells before 04:05", v.Told)
	}
	s.agenciesAt(ctx, 255)
	s.agencies.wg.Wait()
	if v := s.heldOf("BA", nil, false); v.Told != 2 || v.Kinds[market.OTA].Told != 2 {
		t.Errorf("at 04:15 %d passengers are told, %d of the online agency: want its 2", v.Told, v.Kinds[market.OTA].Told)
	}
	s.agenciesAt(ctx, 420)
	s.agencies.wg.Wait()
	v := s.heldOf("BA", nil, true)
	if v.Told != 6 || v.ToTell != 0 || counts(v.By) != "agency=4 carrier=2" {
		t.Fatalf("at 07:00: %+v\nwant the 6 told, 4 by their agencies and 2 by the carrier", v)
	}
	after, answers, refunded := 0, map[string]int{}, 0
	for i, hb := range held {
		wantBy, wantAfter := toldByAgency, agencyMinutes(kinds[i], hb.Locator)
		if i == 0 || i == 4 {
			wantBy, wantAfter = toldByCarrier, 0
		}
		lo, hi := agencyTells[kinds[i]]/2, agencyTells[kinds[i]]/2+agencyTells[kinds[i]]
		if m := agencyMinutes(kinds[i], hb.Locator); m < lo || m > hi {
			t.Errorf("the agency of booking %d tells after %d minutes, want %d to %d", i+1, m, lo, hi)
		}
		if !hb.Told || hb.ToldBy != wantBy || hb.AfterMin != wantAfter || hb.ToldAt != 240+wantAfter {
			t.Errorf("booking %d was told by %q at minute %d after %d minutes, want by %q after %d", i+1, hb.ToldBy, hb.ToldAt, hb.AfterMin, wantBy, wantAfter)
		}
		after += hb.AfterMin
		// The answer is the party's own.
		want := host.AnswerOf(hb.Locator, false)
		got, tasks := gdsHolds(ctx, t, s, hb.Locator)
		switch want {
		case host.AnswerRefund:
			refunded++
			if hb.Answer != want || !hb.Refunded || got != "" {
				t.Errorf("booking %d asked for the money back: answer %q, refunded %v, and it holds %q", i+1, hb.Answer, hb.Refunded, got)
			}
		case host.AnswerAnother:
			if (hb.Answer != host.AnswerAnother && hb.Answer != host.AnswerNoOther) || !strings.HasSuffix(got, " HK") || strings.Contains(got, "TK") || tasks != 0 {
				t.Errorf("booking %d asked for another flight: answer %q, and it holds %q with %d tasks", i+1, hb.Answer, got, tasks)
			}
		default:
			if hb.Answer != host.AnswerAccepted || !strings.HasSuffix(got, " HK") || strings.Contains(got, "TK") || tasks != 0 {
				t.Errorf("booking %d accepted: answer %q, and it holds %q with %d tasks", i+1, hb.Answer, got, tasks)
			}
		}
		answers[hb.Answer]++
	}
	if v.AfterMin != float64(after)/6 || v.Refunded != refunded || counts(v.Answers) != counts(answers) {
		t.Errorf("the view has the mean %v minutes, %d with the money back and the answers %q\nwant %v, %d and %q", v.AfterMin, v.Refunded, counts(v.Answers), float64(after)/6, refunded, counts(answers))
	}
	for _, kind := range []string{market.OTA, market.TMC, market.Agency} {
		if k := v.Kinds[kind]; k == nil || k.Bookings != 2 || k.Told != 2 {
			t.Errorf("the bookings of a %s: %+v, want 2, each told", kind, k)
		}
	}
	// The same through the world's own server.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	var served struct {
		Distribution struct {
			Bookings   int            `json:"bookings"`
			Passengers int            `json:"passengers"`
			Told       int            `json:"told"`
			By         map[string]int `json:"by"`
			AfterMin   float64        `json:"after_min"`
			Minutes    map[string]int `json:"minutes"`
			List       []struct {
				Locator string `json:"locator"`
				ToldBy  string `json:"told_by"`
				Kind    string `json:"kind"`
			} `json:"list"`
		} `json:"distribution"`
	}
	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/reaccom", nil))
	json.Unmarshal(page.Body.Bytes(), &served) //nolint:errcheck
	if sd := served.Distribution; page.Code != http.StatusOK || sd.Bookings != 6 || sd.Passengers != 6 || sd.Told != 6 || sd.By["carrier"] != 2 || sd.By["agency"] != 4 ||
		sd.AfterMin != v.AfterMin || sd.Minutes["agency"] != 120 || len(sd.List) != 6 || sd.List[0].ToldBy == "" || sd.List[0].Kind == "" {
		t.Errorf("the server has the bookings held elsewhere as %d %+v", page.Code, sd)
	}
}

// The money back and another flight through an agency, each made here by
// hand, because a booking's own number for its answer is the distribution
// system's to give. The world is at 04:00. 2 bookings of 1 passenger are
// on BA0100, each made by an online agency, at 1 fare. BA cancels BA0100,
// and the distribution system's engine gives each a seat of BA0102.
//
// The first customer asks for the money back. The booking then holds
// nothing, and BA0102 has 1 seat sold. The fare stays in the ledger. The
// second customer asks for another flight than BA0102 at 12:00. A
// passenger is not moved to a flight that leaves before the one that it
// holds, so the way is over the hub on BA0202 at 13:20 and BA0304. The
// agency accepts those: they are HK, and no task is left. BA0102 has no
// seat sold.
//
// The scorecard. The 2 seats are all that BA0100 had. The first passenger
// has the fare back in full, which is half of the flight's fares, and the
// second has none back. Before, a quarter of the fares of both was taken.
func TestTheMoneyBackAndAnotherFlightThroughAnAgency(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, 200*time.Millisecond, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	fullTomorrow(s)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	w := seatWorld{s}
	ota := agencyOfKind(t, s, market.OTA)
	first := agencyBooks(ctx, t, s, ota, "FIRST", dead, "", "", false)
	second := agencyBooks(ctx, t, s, ota, "SECOND", dead, "", "", false)
	fares, ledger := s.legRevenue(dead), s.Ledger.Total()
	if fares == 0 || fares%2 != 0 {
		t.Fatalf("BA0100 has fares of %d cents for its 2 passengers", fares)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	a, b := heldBy(t, s, first, heldCancelled), heldBy(t, s, second, heldCancelled)
	movedBy(t, s, a)
	movedBy(t, s, b)
	sold := func(flight string, want int) {
		t.Helper()
		for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if got := soldOn(ba, by[flight], day); got == want {
				return
			} else if time.Now().After(wait) {
				t.Fatalf("%s has %d seats sold, want %d", flight, got, want)
			}
		}
	}
	sold("BA0102", 2)
	passEnds(t, ba, dead, 1)
	if sc := w.scoreAt("BA", 240); sc.Costs["refunds"] != fares/4 {
		t.Errorf("before the customers answer the refunds are %d, want a quarter of %d", sc.Costs["refunds"], fares)
	}
	s.refund(ctx, a, a.refs, "the flight was cancelled, and the passenger asked for the money back")
	if got, _ := gdsHolds(ctx, t, s, first); got != "" {
		t.Errorf("after the money came back the first booking holds %q, want nothing", got)
	}
	sold("BA0102", 1)
	out := s.another(ctx, b, b.refs[0], nil)
	if out == nil || out.Kind != kindConnection {
		t.Fatalf("the second customer asked for another flight and has %+v, want a connection of BA's own", out)
	}
	s.accept(ctx, b, "the customer was told")
	if got, tasks := gdsHolds(ctx, t, s, second); got != "BA0202 HK, BA0304 HK" || tasks != 0 {
		t.Errorf("the second booking holds %q with %d tasks, want BA0202 and BA0304 as HK and no task", got, tasks)
	}
	sold("BA0102", 0)
	sold("BA0304", 1)
	// The world's record of the 2, as the agency's turn leaves it.
	s.agencies.mu.Lock()
	a.done, a.Refunded, a.Answer = true, true, host.AnswerRefund
	b.done, b.Answer = true, host.AnswerAnother
	s.agencies.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != ledger {
		t.Errorf("the ledger has %d cents after the money came back, want the %d that it had", got, ledger)
	}
	if sc := w.scoreAt("BA", 240); sc.Costs["refunds"] != fares/2 {
		t.Errorf("the refunds are %d cents, want the fare of the first passenger, %d", sc.Costs["refunds"], fares/2)
	}
}

// A passenger who is at the airport before the agency has told them finds
// out there. The world is at 09:15, and BA0100 leaves at 10:00: each party
// of the flight has been at the counter since 09:14 at the latest. A travel
// agent's booking of 1 passenger is on the flight, with no contact. BA
// cancels the flight. The travel agent tells its customers after 60
// minutes or more, so the passenger was told at the airport, after 0
// minutes.
//
// A second booking has a contact, and BA tells nobody: no notice goes out,
// and that passenger finds out at the airport too.
func TestAPassengerOfAnAgencyFindsOutAtTheAirport(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, 200*time.Millisecond, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	fullTomorrow(s)
	ba, dead := s.Tenants["BA"], by["BA0100"]
	w := seatWorld{s}
	agent := agencyOfKind(t, s, market.Agency)
	first := agencyBooks(ctx, t, s, agent, "FIRST", dead, "", "", false)
	second := agencyBooks(ctx, t, s, agent, "SECOND", dead, "second@example.com", "", false)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "tell", Policy: host.TellNobody}); err != nil {
		t.Fatal(err)
	}
	s.clock.Sync(time.Now(), 555, 0)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	a, b := heldBy(t, s, first, heldCancelled), heldBy(t, s, second, heldCancelled)
	movedBy(t, s, a)
	movedBy(t, s, b)
	s.agenciesAt(ctx, 555)
	s.agencies.wg.Wait()
	for i, hb := range []*HeldBooking{a, b} {
		if hb.AirportAt > 554 || hb.TellsAt < 615 || !hb.Told || hb.ToldBy != toldAtAirport || hb.AfterMin != 0 {
			t.Errorf("booking %d is %+v\nwant it at the airport by 09:14, the agency's word at 10:15 or later, and the passenger told at the airport after 0 minutes", i+1, *hb)
		}
	}
	if n, _ := ba.Notices(); len(n.Sent) != 0 {
		t.Errorf("a carrier that tells nobody sent %v", n.Sent)
	}
	if v := s.heldOf("BA", nil, false); counts(v.By) != "airport=2" || v.AfterMin != 0 {
		t.Errorf("the view: told by %q after %v minutes, want airport=2 after 0", counts(v.By), v.AfterMin)
	}
}

// An agency tells its customer of new times, and accepts them. The world
// is at 04:00 in the United States. An online agency's booking of 1
// passenger is on BA0200 at 10:30, and another on BA0102 at 12:00.
//
// BA0200 is 60 minutes late. That gives no right to the money: the
// distribution system has the segment as TK, the agency tells its customer
// and accepts, and the segment is HK with no task left. The customer has
// no answer to give.
//
// BA0102 is 200 minutes late, and lands 3 hours late or more: the customer
// answers by its own number for a delay. A customer who accepts keeps
// BA0102 as HK. One who asks for the money back holds nothing. One who asks
// for another flight has none that lands sooner, and keeps BA0102.
func TestAnAgencyTellsItsCustomerOfNewTimes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, 200*time.Millisecond, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	fullTomorrow(s)
	w := seatWorld{s}
	ota := agencyOfKind(t, s, market.OTA)
	short := agencyBooks(ctx, t, s, ota, "SHORT", by["BA0200"], "", "", false)
	long := agencyBooks(ctx, t, s, ota, "LONG", by["BA0102"], "", "", false)
	for flight, minutes := range map[string]int{"BA0200": 60, "BA0102": 200} {
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: flight, Board: "XAA", Minutes: minutes}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := heldBy(t, s, short, heldRetimed), heldBy(t, s, long, heldRetimed)
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(25 * time.Millisecond) {
		x, _ := gdsHolds(ctx, t, s, short)
		y, _ := gdsHolds(ctx, t, s, long)
		if x == "BA0200 TK" && y == "BA0102 TK" {
			break
		}
		if time.Now().After(wait) {
			t.Fatalf("the distribution system holds %q and %q, want each as TK", x, y)
		}
	}
	s.agenciesAt(ctx, 255)
	s.agencies.wg.Wait()
	if got, tasks := gdsHolds(ctx, t, s, short); got != "BA0200 HK" || tasks != 0 || !a.Told || a.ToldBy != toldByAgency || a.Answer != "" || a.Refunded {
		t.Errorf("the booking of the short delay holds %q with %d tasks, and is %+v\nwant BA0200 as HK, no task, told by the agency, and no answer", got, tasks, *a)
	}
	got, tasks := gdsHolds(ctx, t, s, long)
	switch want := host.DelayAnswerOf(long, false); want {
	case host.AnswerRefund:
		if b.Answer != want || !b.Refunded || got != "" {
			t.Errorf("the customer of the long delay asked for the money back: %+v, and the booking holds %q", *b, got)
		}
	case host.AnswerAnother:
		if b.Answer != host.AnswerNoOther || got != "BA0102 HK" || tasks != 0 {
			t.Errorf("the customer of the long delay asked for another flight: %+v, and the booking holds %q with %d tasks\nwant it to keep BA0102: no flight lands sooner", *b, got, tasks)
		}
	default:
		if b.Answer != host.AnswerAccepted || got != "BA0102 HK" || tasks != 0 {
			t.Errorf("the customer of the long delay accepted: %+v, and the booking holds %q with %d tasks", *b, got, tasks)
		}
	}
	if v := s.heldOf("BA", nil, false); v.Bookings != 2 || v.Told != 2 || counts(v.By) != "agency=2" {
		t.Errorf("the view: %+v\nwant 2 bookings, each told by its agency", v)
	}
}
