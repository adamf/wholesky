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
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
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
	for wait := time.Now().Add(worldWait); ; time.Sleep(25 * time.Millisecond) {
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
	for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(25 * time.Millisecond) {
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
	for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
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
	ctx, cancel := testContext(t)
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
	// A seventh booking is of no agency of the world: nobody tells its
	// customer, and it is not among the 6.
	agencyBooks(ctx, t, s, distribution.Agency{Code: "wholesky", Name: "nobody"}, "SEVEN", by["BA0100"], "", "", false)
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
		surname := []string{"ONE", "TWO", "THREE", "FOUR", "FIVE", "SIX"}[i]
		if want := ba.CounterMinute(hb.own, surname, "Y", dead, s.BookingDate); hb.AirportAt != want {
			t.Errorf("the party of booking %d is at the airport at minute %d, want the %d of the counter's draw", i+1, hb.AirportAt, want)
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
	// An agency acts 1 time for a booking. A turn at a later minute
	// writes nothing to a record of the distribution system, and the
	// day's counts stay.
	type state struct {
		version int64
		events  int
	}
	recordOf := func(locator string) state {
		rec, err := s.GDSStore.GetPNR(ctx, locator)
		if err != nil {
			t.Fatal(err)
		}
		evs, _ := s.GDSStore.Events(ctx, rec.ID)
		return state{rec.Version, len(evs)}
	}
	was := map[string]state{}
	for _, hb := range held {
		was[hb.Locator] = recordOf(hb.Locator)
	}
	refundsWas := seatWorld{s}.scoreAt("BA", 420).Costs["refunds"]
	s.agenciesAt(ctx, 480)
	s.agencies.wg.Wait()
	for _, hb := range held {
		if got := recordOf(hb.Locator); got != was[hb.Locator] {
			t.Errorf("a second turn wrote to the record of %s: version and events %+v, and they were %+v", hb.Locator, got, was[hb.Locator])
		}
	}
	if again := s.heldOf("BA", nil, true); again.Told != 6 || again.ToTell != 0 || counts(again.By) != counts(v.By) || again.Refunded != v.Refunded {
		t.Errorf("after a second turn: %+v\nwant what the first turn left: %+v", again, v)
	}
	if got := (seatWorld{s}).scoreAt("BA", 420).Costs["refunds"]; got != refundsWas {
		t.Errorf("a second turn changed the refunds from %d to %d", refundsWas, got)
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
	ctx, cancel := testContext(t)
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
		for wait := time.Now().Add(worldWait); ; time.Sleep(50 * time.Millisecond) {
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
	// A window for a thing that must not come: a sum that the money back adds to the total of the ledger or takes from it.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != ledger {
		t.Errorf("the ledger has %d cents after the money came back, want the %d that it had", got, ledger)
	}
	// A third customer asks for another flight, and the ways are narrowed to
	// none: the booking keeps what it holds, and the task is worked.
	third := agencyBooks(ctx, t, s, ota, "THIRD", by["BA0098"], "", "", false)
	rec3, _ := s.GDSStore.GetPNR(ctx, third)
	c := &HeldBooking{Locator: third, Agency: ota.Code, g: s.GDSes[0], f: by["BA0098"]}
	none := func(irops.Router) irops.Router {
		return irops.RouterFunc(func(context.Context, irops.Trip) ([]irops.Routing, error) { return nil, nil })
	}
	if out := s.another(ctx, c, rec3.Segments[0].Ref, none); out != nil {
		t.Errorf("with no way to go the third customer has %+v", out)
	}
	if got, tasks := gdsHolds(ctx, t, s, third); got != "BA0098 HK" || tasks != 0 {
		t.Errorf("the third booking holds %q with %d tasks, want BA0098 as HK and no task", got, tasks)
	}
	// A fourth booking is on BA0602 at 21:40, the last flight from XBB to XCC.
	// BA cancels it, and the engine finds no flight. The agency tells its
	// customer so: the passenger is left, and has the fare back in full.
	fourth := agencyBooks(ctx, t, s, ota, "FOURTH", by["BA0602"], "", "", false)
	last := by["BA0602"]
	// The ledger hears of a sale from the bus, a moment after the booking
	// is confirmed. Starved of processor, the test read the fare of the leg
	// before that moment: 0.
	until(func() bool { return s.legRevenue(last) != 0 })
	fare := s.legRevenue(last)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0602", Board: "XBB", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	d := heldBy(t, s, fourth, heldCancelled)
	passEnds(t, ba, last, 1)
	// A pause before the turn of the agency, with no condition that the test can read.
	time.Sleep(600 * time.Millisecond)
	s.agenciesAt(ctx, d.TellsAt)
	s.agencies.wg.Wait()
	if got, _ := gdsHolds(ctx, t, s, fourth); !d.Told || !d.Left || d.Answer != "" || d.Refunded || got != "BA0602 UN" {
		t.Errorf("the fourth booking is %+v and holds %q\nwant it told, left with no flight, and BA0602 as UN", *d, got)
	}
	if refunds, _ := s.cancelledRefunds(last); fare == 0 || refunds != fare {
		t.Errorf("the refunds of BA0602 are %d cents, want the fare of its 1 passenger, %d", refunds, fare)
	}
	until(func() bool { return w.scoreAt("BA", 240).Costs["refunds"] == fares/2+fare })
	if sc := w.scoreAt("BA", 240); sc.Costs["refunds"] != fares/2+fare {
		t.Errorf("the refunds are %d cents, want the fare of the first passenger and that of the passenger of BA0602, %d", sc.Costs["refunds"], fares/2+fare)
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
	ctx, cancel := testContext(t)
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
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, 200*time.Millisecond, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	fullTomorrow(s)
	w := seatWorld{s}
	ota := agencyOfKind(t, s, market.OTA)
	short := agencyBooks(ctx, t, s, ota, "SHORT", by["BA0200"], "short@example.com", "", false)
	long := agencyBooks(ctx, t, s, ota, "LONG", by["BA0102"], "", "", false)
	gone := agencyBooks(ctx, t, s, ota, "GONE", by["BA0304"], "", "", false)
	back := agencyBooks(ctx, t, s, ota, "BACK", by["BA0202"], "", "", false)
	// A delay takes the fares that its flight has in the ledger, 1 time
	// (mayRefund). The ledger hears of a sale from the bus, a moment after
	// the booking is confirmed. Starved of processor, the test delayed
	// BA0202 before that moment, the delay took fares of 0, and the refund
	// of its passenger was 0 for as long as the test waited.
	until(func() bool {
		for _, n := range []string{"BA0200", "BA0102", "BA0304", "BA0202"} {
			if s.legRevenue(by[n]) == 0 {
				return false
			}
		}
		return true
	})
	for _, c := range []struct {
		flight, board string
		minutes       int
	}{{"BA0200", "XAA", 60}, {"BA0102", "XAA", 200}, {"BA0304", "XHB", 60}, {"BA0202", "XAA", 200}} {
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: c.flight, Board: c.board, Minutes: c.minutes}); err != nil {
			t.Fatal(err)
		}
	}
	// The customer on BA0202 asks for the money back for the delay, made
	// here by hand: the fare of the flight's 1 passenger is on the line
	// of refunds.
	y := heldBy(t, s, back, heldRetimed)
	until(func() bool { return s.legRevenue(by["BA0202"]) != 0 })
	fareBack := s.legRevenue(by["BA0202"])
	s.refund(ctx, y, []int{y.ref}, "the flight is delayed, and the passenger asked for the money back")
	s.agencies.mu.Lock()
	y.done, y.Told, y.ToldBy, y.Refunded, y.Answer = true, true, toldByAgency, true, host.AnswerRefund
	s.agencies.mu.Unlock()
	until(func() bool { return w.scoreAt("BA", 240).Costs["refunds"] == fareBack })
	if sc := w.scoreAt("BA", 240); fareBack == 0 || sc.Costs["refunds"] != fareBack {
		t.Errorf("the refunds are %d cents, want the fare of the passenger of BA0202, %d", sc.Costs["refunds"], fareBack)
	}
	// BA0304 is cancelled after its new times: the agency has no answer to
	// take for the new times, and the segment is the cancellation's.
	x := heldBy(t, s, gone, heldRetimed)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0304", Board: "XHB", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	heldBy(t, s, gone, heldCancelled)
	a, b := heldBy(t, s, short, heldRetimed), heldBy(t, s, long, heldRetimed)
	for wait := time.Now().Add(worldWait); ; time.Sleep(25 * time.Millisecond) {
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
	if got, tasks := gdsHolds(ctx, t, s, short); got != "BA0200 HK" || tasks != 0 || !a.Told || a.ToldBy != toldByCarrier || a.AfterMin != 0 || a.Answer != "" || a.Refunded {
		t.Errorf("the booking of the short delay holds %q with %d tasks, and is %+v\nwant BA0200 as HK, no task, told by the carrier's own notice of the new times, and no answer", got, tasks, *a)
	}
	if got, _ := gdsHolds(ctx, t, s, gone); !x.Told || x.Answer != "" || x.Refunded || got != "BA0304 UN" {
		t.Errorf("the booking of the flight that was then cancelled holds %q, and its new times are %+v\nwant BA0304 as UN, and no answer to the new times", got, *x)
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
	if v := s.heldOf("BA", nil, false); v.Bookings != 5 || v.Told != 5 || counts(v.By) != "agency=4 carrier=1" {
		t.Errorf("the view: %+v\nwant 5 tasks of 4 bookings, each told: 4 by the agency and 1 by the carrier", v)
	}
}

// Who told a party first, with each boundary. The agency tells at minute
// 300 and the party is at the airport at 400: the agency is first. With
// the airport at 299 the party finds out there, and at 300 the agency is
// not later. The carrier's own notice is first when it is no later than
// both: at 300 it is, and at 301 the agency was first.
func TestWhoToldAPartyFirst(t *testing.T) {
	for _, c := range []struct {
		tells, airport, word int
		heard                bool
		at                   int
		by                   string
	}{
		{300, 400, 0, false, 300, toldByAgency},
		{300, 299, 0, false, 299, toldAtAirport},
		{300, 300, 0, false, 300, toldByAgency},
		{300, 400, 240, true, 240, toldByCarrier},
		{300, 400, 300, true, 300, toldByCarrier},
		{300, 400, 301, true, 300, toldByAgency},
		{300, 250, 250, true, 250, toldByCarrier},
		{300, 250, 251, true, 250, toldAtAirport},
		{300, 400, 0, true, 0, toldByCarrier},
	} {
		if at, by := firstWord(c.tells, c.airport, c.word, c.heard); at != c.at || by != c.by {
			t.Errorf("the agency at %d, the airport at %d, the carrier at %d (%v): told by %q at %d, want %q at %d", c.tells, c.airport, c.word, c.heard, by, at, c.by, c.at)
		}
	}
}

// The minute at which an agency's turn comes, and what the engine's other
// flights do to the world's record, with no distribution system: the
// booking's event is none that an agency answers.
//
//   - A is told by its agency at 300, and is at the airport at 400. At 299
//     nobody has told it. At 300 the agency has, 60 minutes after the task.
//   - B is at the airport at 450, before its agency's 500. At 449 it does
//     not know, and at 450 it finds out there.
//   - E had its turn at 250. A turn at a later minute is not E's again.
//
// The engine then has flights for C, which the agency had told that there
// was none: 1 of them leaves on the next day. The record has the 2
// segments, says tomorrow, and is the agency's to tell again.
func TestTheMinuteOfAnAgencysTurn(t *testing.T) {
	ctx := context.Background()
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB"}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{BookingDate: day}
	a := &HeldBooking{Locator: "A", Kind: market.OTA, Seats: 1, Event: "other", f: f, QueuedAt: 240, TellsAt: 300, AirportAt: 400}
	b := &HeldBooking{Locator: "B", Kind: market.Agency, Seats: 2, Event: "other", f: f, QueuedAt: 240, TellsAt: 500, AirportAt: 450}
	c := &HeldBooking{Locator: "C", Kind: market.TMC, Seats: 1, Event: heldCancelled, f: f, pnrID: "P3", ref: 1, QueuedAt: 240, TellsAt: 260, AirportAt: 450, done: true, Told: true, Left: true}
	// E had its turn at 250, when the carrier's own notice was first. Its
	// agency's minute is 280: no later turn is E's, and it keeps who told it.
	e := &HeldBooking{Locator: "E", Kind: market.OTA, Seats: 1, Event: "other", f: f, QueuedAt: 240, TellsAt: 280, AirportAt: 400, done: true, Told: true, ToldBy: toldByCarrier, ToldAt: 250, AfterMin: 10}
	s.agencies.held = map[string]*HeldBooking{"a": a, "b": b, heldKey("1G", "P3", 1, heldCancelled): c, "e": e}
	s.agencies.order = []string{"a", "b", heldKey("1G", "P3", 1, heldCancelled), "e"}
	turn := func(minute int) {
		s.agenciesAt(ctx, minute)
		s.agencies.wg.Wait()
	}
	turn(299)
	if a.Told || b.Told {
		t.Fatalf("at minute 299 A is told %v and B %v, want neither", a.Told, b.Told)
	}
	turn(300)
	if !a.Told || a.ToldBy != toldByAgency || a.ToldAt != 300 || a.AfterMin != 60 || b.Told {
		t.Errorf("at minute 300 A is %+v and B is told %v\nwant A told by its agency after 60 minutes, and B not told", *a, b.Told)
	}
	turn(449)
	if b.Told {
		t.Error("at minute 449 B is told, and it is at the airport at 450")
	}
	if e.ToldBy != toldByCarrier || e.ToldAt != 250 || e.AfterMin != 10 {
		t.Errorf("E had its turn before, and is now %+v: want it told by the carrier at minute 250, after 10 minutes", *e)
	}
	turn(450)
	if !b.Told || b.ToldBy != toldAtAirport || b.ToldAt != 450 || b.AfterMin != 210 {
		t.Errorf("at minute 450 B is %+v\nwant it told at the airport after 210 minutes", *b)
	}
	s.agencyMoved(ctx, &GDSNode{Designator: "1G"}, &store.QueueItem{PNRID: "P3", SegmentRef: 1}, irops.Outcome{Kind: kindOwn + tomorrow, Legs: []string{"BA0102 27NOV XAA-XBB"},
		Held: []pnr.Segment{{Ref: 4, WireDate: "26NOV"}, {Ref: 5, WireDate: "27NOV"}}})
	if !c.moved || !c.tomorrow || len(c.refs) != 2 || c.refs[1] != 5 || c.Way != kindOwn+tomorrow || c.Left || c.done {
		t.Errorf("after the engine found flights C is %+v, moved %v, tomorrow %v, with the segments %v\nwant it moved to 2 segments, 1 of tomorrow, not left, and to tell again", *c, c.moved, c.tomorrow, c.refs)
	}
	today := &HeldBooking{Locator: "D", Event: heldCancelled, f: f, pnrID: "P4", ref: 1}
	s.agencies.held[heldKey("1G", "P4", 1, heldCancelled)] = today
	s.agencyMoved(ctx, &GDSNode{Designator: "1G"}, &store.QueueItem{PNRID: "P4", SegmentRef: 1}, irops.Outcome{Kind: kindOwn, Held: []pnr.Segment{{Ref: 2, WireDate: "26NOV"}}})
	if !today.moved || today.tomorrow {
		t.Errorf("a booking with a flight of today is moved %v, tomorrow %v: want moved, and not tomorrow", today.moved, today.tomorrow)
	}
}

// An agency's customer who misses the flight onward is not asked about a
// delay, and another flight for a delay lands sooner, by the day's times.
// The world is that of the routings. BA0200 lands at the hub at 11:30,
// minute 690, and BA0302 leaves it at 11:55, minute 715.
//
//   - With BA0200 late by the minutes that are left after the station's
//     connecting time, the customer makes BA0302. With 1 minute more it
//     does not.
//   - BA0302 itself 30 minutes late takes 30 minutes more.
//   - A flight from another airport, and a cancelled seat, are no flight
//     onward.
//
// BA0102 lands at 13:40, minute 820: it lands before minute 821 and not
// before 820. 10 minutes late, it lands before 831 and not before 830. A
// flight of tomorrow, a flight that the world does not have, and no flight
// do not land sooner.
func TestAnAgencysCustomerAndTheDaysTimes(t *testing.T) {
	s, _, by := rerouteWorld(t)
	first, onward := by["BA0200"], by["BA0302"]
	room := onward.DepMin - first.ArrMin - s.connectTime(first, onward)
	if room < 0 {
		t.Fatalf("the world's connection has %d minutes over the station's time", room)
	}
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	seg := func(ref int, f world.Flight, status string) pnr.Segment {
		return pnr.Segment{Ref: ref, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Board: f.From, Off: f.To, WireDate: wire, Status: status}
	}
	late := func(f world.Flight, dep, arr int) {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.DepDelay, pf.ArrDelay = false, dep, arr })
	}
	rec := &pnr.PNR{Segments: []pnr.Segment{seg(1, first, "HK"), seg(2, onward, "HK")}}
	for _, c := range []struct {
		name            string
		delay, onwardBy int
		want            bool
	}{{"made by 0 minutes", room, 0, false}, {"missed by 1 minute", room + 1, 0, true}, {"the flight onward is late too", room + 30, 30, false}, {"and that is not enough", room + 31, 30, true}} {
		late(first, c.delay, c.delay)
		late(onward, c.onwardBy, c.onwardBy)
		if got := s.missesOnward(rec, 1, first); got != c.want {
			t.Errorf("%s: misses %v, want %v", c.name, got, c.want)
		}
	}
	late(first, 600, 600)
	late(onward, 0, 0)
	for name, other := range map[string]pnr.Segment{"a flight from another airport": seg(2, by["BA0102"], "HK"), "a cancelled seat": seg(2, onward, "XX")} {
		if s.missesOnward(&pnr.PNR{Segments: []pnr.Segment{seg(1, first, "HK"), other}}, 1, first) {
			t.Errorf("%s is taken for a flight onward", name)
		}
	}
	way := func(f world.Flight, on time.Time) irops.Routing {
		return irops.Routing{Legs: []irops.Candidate{{Carrier: f.Carrier, FlightNum: f.Number, Board: f.From, Off: f.To, Depart: on}}}
	}
	next := by["BA0102"]
	late(next, 0, 0)
	if !s.landsBefore(way(next, s.BookingDate), 821) || s.landsBefore(way(next, s.BookingDate), 820) {
		t.Error("BA0102 lands at minute 820: want it before 821, and not before 820")
	}
	late(next, 10, 10)
	if !s.landsBefore(way(next, s.BookingDate), 831) || s.landsBefore(way(next, s.BookingDate), 830) {
		t.Error("BA0102 10 minutes late lands at minute 830: want it before 831, and not before 830")
	}
	if s.landsBefore(way(next, s.BookingDate.AddDate(0, 0, 1)), 2000) || s.landsBefore(irops.Routing{}, 2000) ||
		s.landsBefore(way(world.Flight{Carrier: "ZZ", Number: "0001", From: "XAA"}, s.BookingDate), 2000) {
		t.Error("a flight of tomorrow, no flight, or a flight that the world does not have lands sooner")
	}
}

// A flight that is put back before the distribution system has moved an
// agency's booking keeps the booking. The world is at 04:00, and the
// system's engine does not run in the time of the test. An online agency's
// booking of 1 passenger is on BA0100. BA cancels the flight: the segment
// is UN. BA puts the flight back: the segment is TK. The agency tells its
// customer that the flight flies again and accepts: the segment is HK, no
// task is left, and the passenger is not left with no flight.
func TestAnAgencysBookingOfAFlightThatIsPutBack(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 240, 0)
	w := seatWorld{s}
	loc := agencyBooks(ctx, t, s, agencyOfKind(t, s, market.OTA), "BACK", by["BA0100"], "", "", false)
	holds := func(want string) {
		t.Helper()
		for wait := time.Now().Add(worldWait); ; time.Sleep(25 * time.Millisecond) {
			got, _ := gdsHolds(ctx, t, s, loc)
			if got == want {
				return
			}
			if time.Now().After(wait) {
				t.Fatalf("the distribution system's booking holds %q, want %q", got, want)
			}
		}
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	hb := heldBy(t, s, loc, heldCancelled)
	holds("BA0100 UN")
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	holds("BA0100 TK")
	s.agenciesAt(ctx, 420)
	s.agencies.wg.Wait()
	holds("BA0100 HK")
	if _, tasks := gdsHolds(ctx, t, s, loc); tasks != 0 || !hb.Told || hb.Left || hb.Answer != "" || hb.Refunded {
		t.Errorf("after the agency's turn the booking has %d tasks and is %+v\nwant no task, and the passenger told, with the flight", tasks, *hb)
	}
}
