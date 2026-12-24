package sim

import (
	"bytes"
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
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// paxWith is the number of the first booking from a number whose party's
// own number for its answer is from lo to hi. A booking's locator is PAX
// and its number, and the party's answer is made from the locator
// (host.AnswerDraw), so a test chooses its bookings by it.
func paxWith(t *testing.T, from int, lo, hi float64) int {
	t.Helper()
	for n := from; n < 1000; n++ {
		if u := host.AnswerDraw(fmt.Sprintf("PAX%03d", n)); u >= lo && u < hi {
			return n
		}
	}
	t.Fatalf("no booking from %d has a number from %v to %v", from, lo, hi)
	return 0
}

// contact gives a booking a contact of its own: an e-mail address, a
// mobile number, or a refusal.
func contact(t *testing.T, rec *pnr.PNR, email, mobile string, refused bool) *pnr.PNR {
	t.Helper()
	for _, c := range []struct{ code, value string }{{pnr.SSRContactEmail, email}, {pnr.SSRContactMobile, mobile}} {
		if c.value == "" {
			continue
		}
		s, err := pnr.ContactSSR(c.code, pnr.AnyCarrier, 0, c.value, "")
		if err != nil {
			t.Fatal(err)
		}
		rec.SSRs = append(rec.SSRs, s)
	}
	if refused {
		s, _ := pnr.ContactSSR(pnr.SSRContactRefused, pnr.AnyCarrier, 0, "", "")
		rec.SSRs = append(rec.SSRs, s)
	}
	return rec
}

// told is the book of the tests of the notices, in the world of the
// routings at 06:00 with the airports in the United States. BA0100, XAA
// to XBB at 10:00, has 14 passengers who paid 15,000 cents each: 210,000
// cents. 13 are in BA's own book, in 6 bookings in the order they were
// booked, and 1 is in a booking from a distribution system.
//
//	A  2 in J  an address and a number   its number says: accepts
//	B  2 in Y  an address                 asks for the money back when it is
//	                                      told of the cancellation first, and
//	                                      for another flight when it is not
//	C  1 in Y  a number                   asks for another flight
//	D  3 in Y  no contact
//	E  4 in Y  a number
//	H  1 in Y  refused to give a contact
//
// B is BA's own sale of the day: the ledger holds it by its locator, and
// can take it out again. The others are counted as the day's fill counts
// them. BA0102 at 12:00 has 3 seats, BA0302 and BA0304 from the hub have
// 4 each, and every BA flight tomorrow was full at midnight.
type toldBook struct {
	s                *Sim
	ba               *host.Tenant
	by               map[string]world.Flight
	day              time.Time
	a, b, c, d, e, h string
}

func bookTold(ctx context.Context, t *testing.T) toldBook { return bookToldWith(ctx, t, 0, 1) }

// bookToldWith is told's book with the number of E for its answer from lo
// to hi. E has no flight in most of the tests, and then has no answer.
func bookToldWith(ctx context.Context, t *testing.T, lo, hi float64) toldBook {
	t.Helper()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	na := paxWith(t, 1, 0.26, 1)
	nb := paxWith(t, na+1, 0.08, 0.14)
	nc := paxWith(t, nb+1, 0.14, 0.20)
	nd := nc + 1
	ne := paxWith(t, nd+1, lo, hi)
	nh, nf := ne+1, ne+2
	loc := func(n int) string { return fmt.Sprintf("PAX%03d", n) }
	recs := []*pnr.PNR{
		contact(t, preDay(na, "ALPHA", 2, day, "direct", dead), "alpha@example.com", "+1 202 555 0101", false),
		contact(t, preDay(nb, "BRAVO", 2, day, "direct", dead), "bravo@example.org", "", false),
		contact(t, preDay(nc, "CHARLIE", 1, day, "tmc", dead), "", "+44 7700 900103", false),
		preDay(nd, "DELTA", 3, day, "ota", dead),
		contact(t, preDay(ne, "ECHO", 4, day, "ota", dead), "", "+1 202 555 0105", false),
		contact(t, preDay(nh, "HOTEL", 1, day, "agency", dead), "", "", true),
		preDay(nf, "THEIRS", 1, day, "typeb", dead),
	}
	recs[0].Segments[0].Class = "J"
	recs[1].Origin = pnr.Origin{Party: "BA", Agent: "web", Channel: "direct"}
	for i, rec := range recs {
		priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000)
		if i == 1 {
			s.Ledger.Record(rec)
			s.ledgerSeen.Store(rec.RecordLocator, true)
			continue
		}
		s.Ledger.Load(rec)
	}
	if got := s.Ledger.Total(); got != 210000 || !s.Ledger.Holds(loc(nb)) {
		t.Fatalf("the ledger has %d cents for 14 fares of 150 dollars, and holds B %v: want 210000 and true", got, s.Ledger.Holds(loc(nb)))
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
	if n := soldOn(ba, dead, day); n != 14 {
		t.Fatalf("BA0100 has %d seats sold before it is cancelled, want 14", n)
	}
	return toldBook{s: s, ba: ba, by: by, day: day, a: loc(na), b: loc(nb), c: loc(nc), d: loc(nd), e: loc(ne), h: loc(nh)}
}

// counts reads a map of counts as "k=n k=n", the keys in order.
func counts(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%s=%d", k, m[k])
	}
	return strings.Join(parts, " ")
}

// byLocator is a flight's list by the locator of each booking.
func byLocator(r host.Reaccommodated) map[string]host.Moved {
	out := map[string]host.Moved{}
	for _, m := range r.List {
		out[m.Locator] = m
	}
	return out
}

// A carrier tells the passengers of a cancelled flight at once, and they
// answer. The book is told's, at 06:00. BA cancels BA0100, which was to
// leave at 10:00.
//
// The word of the cancellation goes to the 9 passengers with a contact: A
// and C and E by text message, 7 passengers, and B by e-mail, 2. D has no
// contact and H refused: 4 passengers are not reached.
//
// The pass moves them in the order of the cabins and of the bookings.
//
//   - A takes 2 of the 3 seats of BA0102, and accepts.
//   - B does not fit the 1 seat left, and goes over the hub on BA0200 and
//     BA0302. It was told of the cancellation first, and its number is
//     under 0.14: it asks for the money back. Its 2 seats over the hub go
//     back on sale, and its 30,000 cents are refunded.
//   - C takes the last seat of BA0102, and asks for another flight.
//   - D fits neither BA0102 nor the 2 seats left on BA0302, and goes over
//     the hub on BA0202 and BA0304, which has 4 seats. Nobody told it.
//   - E, of 4, fits nowhere and is left: BA0304 has 1 seat.
//   - H takes 1 of the 2 seats left on BA0302, with BA0200.
//
// When the pass has ended C is moved again. The flights after BA0102 are
// BA0202 and BA0304 over the hub, with the 1 seat: C takes it, and its
// seat on BA0102 goes back on sale.
//
// So 7 are moved (A 2, C 1, D 3, H 1), 4 are left and 2 have the money
// back. The notices: 9 of the cancellation, and 6 of new flights (A 2, B
// 2, C 1 and C 1 again): 11 text messages and 4 e-mails. All 9 who were
// told were told 4 hours before the flight, before they left for the
// airport.
//
// The money at 06:00. A seat's share of the fares is 210,000 / 14 =
// 15,000 cents. The 4 who are left have 60,000 back, and B has its
// 30,000. A quarter of the 15,000 of the booking held elsewhere is 3,750.
// The refunds are 93,750. Without B's request they were 63,750. The fare
// of B stays in the ledger: its refund is counted once, on the line of
// refunds. The agents at the airport rebook the 14 less the 9 who stayed
// at home: 5 passengers.
func TestTheCarrierTellsThePassengersOfACancelledFlightAtOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b := bookTold(ctx, t)
	s, ba, day, dead := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	if got := ba.TellPolicy(); got != host.TellAtOnce {
		t.Fatalf("the desk of a carrier that nobody runs tells its passengers %q, want at once", got)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Seats != 13 || r.Elsewhere != 1 || r.Moved != 7 || r.Left != 4 || r.Refunded != 2 || r.Told != 9 || r.Home != 9 {
		t.Fatalf("after the pass: %+v\nwant 13 seats and 1 elsewhere, 7 moved, 4 left, 2 with the money back, 9 told and 9 at home", r)
	}
	if got, want := counts(r.Answers), "accepted=1 another flight=1 refund=1"; got != want {
		t.Errorf("the answers are %q, want %q", got, want)
	}
	list := byLocator(r)
	for loc, want := range map[string]host.Moved{
		b.a: {Told: true, ToldAt: 360, Home: true, Answer: host.AnswerAccepted, Kind: kindOwn},
		b.b: {Told: true, ToldAt: 360, Home: true, Answer: host.AnswerRefund, Refunded: true, Kind: kindConnection},
		b.c: {Told: true, ToldAt: 360, Home: true, Answer: host.AnswerAnother, Kind: kindConnection},
		b.d: {Kind: kindConnection},
		b.e: {Told: true, ToldAt: 360, Home: true},
		b.h: {Kind: kindConnection},
	} {
		m := list[loc]
		if m.Told != want.Told || m.ToldAt != want.ToldAt || m.Home != want.Home || m.Answer != want.Answer || m.Refunded != want.Refunded || m.Kind != want.Kind {
			t.Errorf("%s is %+v\nwant told %v at %d, at home %v, answer %q, money back %v, kind %q", loc, m, want.Told, want.ToldAt, want.Home, want.Answer, want.Refunded, want.Kind)
		}
	}
	if list[b.e].Left == "" {
		t.Errorf("E is %+v, want it left", list[b.e])
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		b.a: "BA0102/" + wire + " HK2",
		b.b: "",
		b.c: "BA0202/" + wire + " HK1 BA0304/" + wire + " HK1",
		b.d: "BA0202/" + wire + " HK3 BA0304/" + wire + " HK3",
		b.e: "BA0100/" + wire + " HK4",
		b.h: "BA0200/" + wire + " HK1 BA0302/" + wire + " HK1",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("%s holds %q, want %q", loc, got, want)
		}
	}
	for n, want := range map[string]int{"BA0100": 5, "BA0102": 2, "BA0200": 1, "BA0302": 1, "BA0202": 4, "BA0304": 4} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("%s has %d seats sold, want %d", n, got, want)
		}
	}
	// B has its money back on its tickets, and holds no flight.
	rec, err := ba.Store.GetPNR(ctx, b.b)
	if err != nil {
		t.Fatal(err)
	}
	open, refunded := 0, 0
	for _, tk := range rec.Tickets {
		for _, c := range tk.Coupons {
			switch c.Status {
			case pnr.CouponOpen:
				open++
			case pnr.CouponRefunded:
				refunded++
			}
		}
	}
	if rec.Status != pnr.StatusCancelled || open != 0 || refunded == 0 {
		t.Errorf("the booking of B is %s, with %d open coupons and %d refunded: want it cancelled, with none open", rec.Status, open, refunded)
	}

	// What the carrier told, and whom it did not reach.
	v, ok := w.Reaccommodation("BA", "", "")
	view, _ := v.(reaccomView)
	if !ok || view.Seats != 13 || view.Moved != 7 || view.Left != 4 || view.Refunded != 2 || view.Told != 9 || view.Home != 9 || view.RefundAsked != 30000 {
		t.Errorf("the view of the day: %+v\nwant 13 seats, 7 moved, 4 left, 2 with 30000 cents back, 9 told and 9 at home", view)
	}
	n := view.Notices
	if n.Policy != host.TellAtOnce || counts(n.Sent) != "email=4 sms=11" || counts(n.ByKind) != "cancelled=9 moved=6" ||
		counts(n.NotReached) != "no contact=3 refused=1" || counts(n.Answers) != "accepted=1 another flight=1 refund=1" || n.Home != 9 || n.Refunded != 2 {
		t.Errorf("the notices: policy %q, sent %q, by kind %q, not reached %q, answers %q, %d at home, %d with the money back\nwant at once, email=4 sms=11, cancelled=9 moved=6, no contact=3 refused=1, accepted=1 another flight=1 refund=1, 9 and 2",
			n.Policy, counts(n.Sent), counts(n.ByKind), counts(n.NotReached), counts(n.Answers), n.Home, n.Refunded)
	}

	// The money.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != 210000 || !s.Ledger.Holds(b.b) {
		t.Errorf("the ledger has %d cents after B had its money back, and holds B %v: want the 210000 that it had, and true", got, s.Ledger.Holds(b.b))
	}
	sc := w.scoreAt("BA", 360)
	if sc.Cancelled != 1 || sc.Revenue != 210000 || sc.Costs["refunds"] != 93750 || sc.Costs[costOtherCarriers] != 0 || sc.Costs["passenger rights"] != 21000 {
		t.Errorf("the scorecard: %d cancelled, revenue %d, refunds %d, other carriers %d, rights %d\nwant 1, 210000, 93750, 0 and 21000",
			sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Costs["passenger rights"])
	}
	seats := 0
	for _, n := range host.Cabins(dead, s.capacity) {
		seats += n
	}
	seats = max(seats, dead.Seats)
	atCounter, all := s.Workforce.GroundCost("BA", seats, 0, true, 5), s.Workforce.GroundCost("BA", seats, 0, true, 14)
	if got := sc.Costs["ground staff"]; got != atCounter || atCounter == 0 || atCounter >= all {
		t.Errorf("the agents' work at the airport is %d cents, want the %d of 5 passengers at the counter (14 passengers are %d)", got, atCounter, all)
	}
	// The tape has the count. When the pass ended C was still to be tried
	// for another flight, and the flight read as at work until then.
	said, working := "", false
	for _, ev := range s.Airline.Tape("BA") {
		if strings.HasPrefix(ev.Text, "BA100 XAA-XBB: ") {
			said = ev.Text
			working, _ = ev.Data.(map[string]any)["working"].(bool)
		}
	}
	if !strings.Contains(said, "9 were told, 9 of them before they left for the airport") || !strings.Contains(said, "2 asked for the money back") || !working {
		t.Errorf("the tape says %q, and that the flight was still at work: %v", said, working)
	}

	// A delay that BA announces is told to the passengers of that flight:
	// the 2 of A on BA0102.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: 60}); err != nil {
		t.Fatal(err)
	}
	if n, _ := ba.Notices(); counts(n.ByKind) != "cancelled=9 moved=6 retimed=2" || counts(n.Sent) != "email=4 sms=13" {
		t.Errorf("after the delay of BA0102: by kind %q, sent %q\nwant cancelled=9 moved=6 retimed=2 and email=4 sms=13", counts(n.ByKind), counts(n.Sent))
	}

	// BA puts BA0100 back. The 4 of E are still on it, and were told that
	// it was cancelled: they are told that it flies. The 7 who were moved
	// stay, and B keeps its money: the refund stays on the scorecard. The 9
	// who were moved or have the money back are owed their meals: 13,500.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := ba.Notices(); counts(n.ByKind) != "cancelled=9 moved=6 reinstated=4 retimed=2" || n.Sent["sms"] != 17 {
		t.Errorf("after the flight was put back: by kind %q, %d text messages\nwant cancelled=9 moved=6 reinstated=4 retimed=2 and 17", counts(n.ByKind), n.Sent["sms"])
	}
	sc = w.scoreAt("BA", 360)
	if sc.Cancelled != 0 || sc.Revenue != 0 || sc.Costs["refunds"] != 30000 || sc.Costs["passenger rights"] != 13500 {
		t.Errorf("with the flight put back: %d cancelled, revenue %d, refunds %d, rights %d\nwant 0, 0, 30000 and 13500", sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs["passenger rights"])
	}

	// At 09:10 BA cancels the flight a second time. E is told again, 50
	// minutes before the flight: its record has that minute, and not the
	// 06:00 of the cancellation that is over.
	s.clock.Sync(time.Now(), 550, 0)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r = passOver(t, ba, dead, 2)
	if m := byLocator(r)[b.e]; !m.Told || m.ToldAt != 550 {
		t.Errorf("E after the second cancellation: %+v, want it told at minute 550", m)
	}
	if n, _ := ba.Notices(); n.ByKind["cancelled"] != 13 {
		t.Errorf("after the second cancellation %d passengers were told of a cancellation in all, want 9 and the 4 of E again", n.ByKind["cancelled"])
	}

	// The notices are a day's, and so is the note that keeps the fare of B
	// in the ledger.
	ba.NewDay()
	if n, _ := ba.Notices(); len(n.Sent) != 0 || len(n.NotReached) != 0 || n.Policy != host.TellAtOnce {
		t.Errorf("after midnight the carrier has the notices %+v, want none and the policy that it had", n)
	}
	s.rebuildLedger(ctx)
	if _, asked := s.refundAsked.Load(b.b); asked {
		t.Error("the ledger of a new day still has B as a passenger who asked for the money back")
	}
}

// A party that is moved to a flight tomorrow asks for the money back more:
// 25 in 100, and 31 when it was told of the cancellation first. The book
// is told's, with the number of E from 0.26 to 0.31, and BA0098 tomorrow
// has 4 seats: it held 6 of its 10 at midnight.
//
// BA tells its passengers at once. E fits no flight today and takes the 4
// seats of BA0098 tomorrow. A party with its number accepts a flight
// today. E asks for the money back.
//
// So 7 are moved, nobody is left, and B and E have the money back: 6
// seats, 90,000 cents. The refunds are 93,750 with the quarter of the
// booking held elsewhere.
func TestAPartyThatIsMovedToTomorrowAsksForItsMoneyMore(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b := bookToldWith(ctx, t, 0.26, 0.31)
	s, ba, dead := b.s, b.ba, b.by["BA0100"]
	s.rev.mu.Lock()
	s.rev.window[legName("BA", "0098", "XAA")] = fill.Result{Seats: 10, Booked: 6, Classes: map[string]int{"Y": 6}}
	s.rev.mu.Unlock()
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Moved != 7 || r.Left != 0 || r.Refunded != 6 || counts(r.Answers) != "accepted=1 another flight=1 refund=2" {
		t.Fatalf("after the pass: %+v\nwant 7 moved, nobody left, 6 with the money back, and the answers accepted=1 another flight=1 refund=2", r)
	}
	if m := byLocator(r)[b.e]; m.Kind != kindOwn+tomorrow || !m.Refunded || m.Answer != host.AnswerRefund {
		t.Errorf("E is %+v, want it moved to an own flight tomorrow, with the money back", m)
	}
	if got := holds(t, ba, b.e); got != "" {
		t.Errorf("E holds %q, want no flight", got)
	}
	sc := w.scoreAt("BA", 360)
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); sc.Costs["refunds"] != 93750 || view.RefundAsked != 90000 || view.Refunded != 6 {
		t.Errorf("refunds %d, and the view has %d cents asked back by %d passengers\nwant 93750, 90000 and 6", sc.Costs["refunds"], view.RefundAsked, view.Refunded)
	}
}

// A party whose first flight has left keeps that flight when it has its
// money back for the rest. The world is the one of the routings at 11:00,
// with the airports in the United States. 1 passenger with an e-mail
// address flies XAA to XHB on BA0200, which left at 10:30, and on to XBB
// on BA0302 at 11:55. Each leg cost 15,000 cents.
//
// BA cancels BA0302 and tells the passenger at once. The passenger is at
// the hub, or in the air: the rest of the trip is from XHB, and BA0304 at
// 18:20 has room. The passenger's number is under 0.08, and the passenger
// asks for the money back.
//
// The seat on BA0304 goes back on sale. The seat on BA0200 stays: that
// flight has left. The refund is the fare of the leg that was cancelled,
// 15,000 cents.
func TestAPartyKeepsTheFlightThatHasLeft(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 660, 0)
	ba, day := s.Tenants["BA"], s.BookingDate
	n := paxWith(t, 1, 0, 0.08)
	loc := fmt.Sprintf("PAX%03d", n)
	rec := contact(t, preDay(n, "THROUGH", 1, day, "ota", by["BA0200"], by["BA0302"]), "through@example.net", "", false)
	s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), 1), 15000))
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if !s.segmentDeparted(rec.Segments[0]) || s.segmentDeparted(rec.Segments[1]) {
		t.Fatal("at 11:00 BA0200 has left and BA0302 has not")
	}
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0302", Board: "XHB", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, by["BA0302"], 1)
	if m := byLocator(r)[loc]; r.Seats != 1 || r.Refunded != 1 || r.Moved != 0 || !m.Refunded || !strings.HasPrefix(strings.Join(m.To, ","), "BA0304 XHB-XBB") {
		t.Fatalf("after the pass: %+v\nwant the 1 passenger moved to BA0304, with the money back", r)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, loc), "BA0200/"+wire+" HK1"; got != want {
		t.Errorf("the passenger holds %q, want %q", got, want)
	}
	if a, b := soldOn(ba, by["BA0200"], day), soldOn(ba, by["BA0304"], day); a != 1 || b != 0 {
		t.Errorf("BA0200 has %d seats sold and BA0304 %d, want 1 and 0", a, b)
	}
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.RefundAsked != 15000 {
		t.Errorf("the fares asked back are %d cents, want the 15000 of the cancelled leg", view.RefundAsked)
	}
}

// The fares of a cancelled flight when passengers asked for the money
// back, worked by hand. The flight had 10 seats sold at 10,000 cents:
// 100,000 cents, and a seat's share is 10,000.
//
//   - 2 are left: 20,000 back.
//   - 3 were moved to LH and 1 of those bookings, of 2 seats, asked for
//     the money back: 20,000 back, and BA pays LH for the 1 seat that is
//     still held, 10,000 less 9 per cent, 9,100.
//   - 4 are on BA's own flights, and 1 of those asked for the money back:
//     10,000.
//   - 1 is held elsewhere: a quarter, 2,500.
//
// The refunds are 20,000 + 20,000 + 10,000 + 2,500 = 52,500, of which
// 30,000 were asked for, and LH has 9,100. A record with no seats has no
// refund.
func TestTheFaresOfPassengersWhoAskedForTheMoneyBack(t *testing.T) {
	r := host.Reaccommodated{Seats: 9, Elsewhere: 1, Moved: 4, Left: 2, Refunded: 3, List: []host.Moved{
		{Locator: "L1", Seats: 2, Left: "no alternative with a seat"},
		{Locator: "L2", Seats: 2, Kind: kindOther, Carrier: "LH", Refunded: true},
		{Locator: "L3", Seats: 1, Kind: kindOther, Carrier: "LH"},
		{Locator: "L4", Seats: 3, Kind: kindOwn},
		{Locator: "L5", Seats: 1, Kind: kindConnection, Refunded: true},
	}}
	refunds, others := faresByList(100000, r, func(string) int { return 900 })
	if refunds != 52500 || others != 9100 || refundsAsked(100000, r) != 30000 {
		t.Errorf("%d refunded, %d to LH and %d asked for\nwant 52500, 9100 and 30000", refunds, others, refundsAsked(100000, r))
	}
	if got := refundsAsked(100000, host.Reaccommodated{Refunded: 3}); got != 0 {
		t.Errorf("a record with no seats has %d cents asked for", got)
	}
}

// A carrier holds the word of a cancellation until each passenger has a
// flight. The book is told's, and the seat sets the policy with the lever,
// through the world's server.
//
// Nobody is told when BA cancels BA0100. The pass moves A, B, C, D and H
// as it does in the test above, and tells each party that has a contact of
// its new flights: A, B and C. E has no flight, and is told of the
// cancellation when the pass has found none.
//
// B was not told of the cancellation first, and its number is from 0.08
// to 0.14: it asks for another flight, and not for the money. When the
// pass has ended B is tried first. BA0102 has no seat, and BA0304 has 1
// for its 2: B keeps BA0200 and BA0302. Then C takes that seat of BA0304.
//
// So 9 are moved and 4 are left, and nobody has the money back: the
// refunds are the 60,000 of E and the 3,750, 63,750. The notices are 6 of
// new flights (A 2, B 2, C 1 and C 1 again) and 4 of the cancellation: 8
// text messages and 2 e-mails.
func TestTheCarrierHoldsTheWordUntilThePassengerHasAFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b := bookTold(ctx, t)
	s, ba, day, dead := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take("BA", "tester")
	if err != nil {
		t.Fatal(err)
	}
	act := func(a airline.Action) (int, string) {
		t.Helper()
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(a) //nolint:errcheck
		req := httptest.NewRequest(http.MethodPost, "/carrier/BA/act", &buf)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]string
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out["result"] + out["error"]
	}
	if code, res := act(airline.Action{Kind: "tell", Policy: "when we like"}); code != http.StatusBadRequest || !strings.Contains(res, "at once, with the flight, nobody") {
		t.Errorf("a policy that does not exist: %d %q", code, res)
	}
	if code, res := act(airline.Action{Kind: "tell", Policy: "With the flight"}); code != http.StatusOK || res != `the passengers of a cancelled flight are now told "with the flight"` || ba.TellPolicy() != host.TellWithFlight {
		t.Fatalf("the lever: %d %q, and the policy is %q", code, res, ba.TellPolicy())
	}
	if code, res := act(airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); code != http.StatusOK {
		t.Fatalf("the cancellation: %d %s", code, res)
	}
	r := passOver(t, ba, dead, 1)
	if r.Seats != 13 || r.Moved != 9 || r.Left != 4 || r.Refunded != 0 || r.Told != 9 || r.Home != 9 {
		t.Fatalf("after the pass: %+v\nwant 13 seats, 9 moved, 4 left, nobody with the money back, 9 told and 9 at home", r)
	}
	if got, want := counts(r.Answers), "accepted=1 another flight=1 another flight: none, keeps the flight=1"; got != want {
		t.Errorf("the answers are %q, want %q", got, want)
	}
	list := byLocator(r)
	if m := list[b.b]; m.Answer != host.AnswerNoOther || m.Refunded || m.Kind != kindConnection {
		t.Errorf("B is %+v, want it to keep its connection, with no other flight", m)
	}
	if m := list[b.c]; m.Answer != host.AnswerAnother || m.Kind != kindConnection || len(m.To) != 2 || !strings.HasPrefix(m.To[0], "BA0202 ") {
		t.Errorf("C is %+v, want it on BA0202 and BA0304", m)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		b.b: "BA0200/" + wire + " HK2 BA0302/" + wire + " HK2",
		b.c: "BA0202/" + wire + " HK1 BA0304/" + wire + " HK1",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("%s holds %q, want %q", loc, got, want)
		}
	}
	for n, want := range map[string]int{"BA0100": 5, "BA0102": 2, "BA0200": 3, "BA0302": 3, "BA0202": 4, "BA0304": 4} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("%s has %d seats sold, want %d", n, got, want)
		}
	}
	// The task of B's request is done, and stays on no queue.
	rec, err := ba.Store.GetPNR(ctx, b.b)
	if err != nil {
		t.Fatal(err)
	}
	items, _ := ba.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, PNRID: rec.ID, IncludeWorked: true})
	asked, open := 0, 0
	for _, it := range items {
		if it.Code == "passenger_asked" {
			asked++
		}
		if it.Pending() {
			open++
		}
	}
	if asked != 1 || open != 0 {
		t.Errorf("B has %d tasks for its request and %d tasks open, want 1 and 0: %+v", asked, open, items)
	}
	n, _ := ba.Notices()
	if n.Policy != host.TellWithFlight || counts(n.Sent) != "email=2 sms=8" || counts(n.ByKind) != "cancelled=4 moved=6" || counts(n.NotReached) != "no contact=3 refused=1" || n.Refunded != 0 {
		t.Errorf("the notices: policy %q, sent %q, by kind %q, not reached %q, %d with the money back\nwant with the flight, email=2 sms=8, cancelled=4 moved=6, no contact=3 refused=1 and 0",
			n.Policy, counts(n.Sent), counts(n.ByKind), counts(n.NotReached), n.Refunded)
	}
	sc := w.scoreAt("BA", 360)
	if sc.Revenue != 210000 || sc.Costs["refunds"] != 63750 || s.Ledger.Total() != 210000 {
		t.Errorf("revenue %d, refunds %d, and the ledger has %d\nwant 210000, 63750 and 210000", sc.Revenue, sc.Costs["refunds"], s.Ledger.Total())
	}
	// What a seat reads has the policy and its choices.
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.Notices.Policy != host.TellWithFlight || strings.Join(view.Notices.Policies, ", ") != "at once, with the flight, nobody" || view.RefundAsked != 0 {
		t.Errorf("the view: %+v", view.Notices)
	}
}

// A carrier that tells nobody is as every carrier was before the notices.
// The book is told's. Nobody is told and nobody answers: A, B, C, D and H
// are moved as the pass moves them, C stays on BA0102, and E is left. The
// refunds are 63,750, and the agents at the airport rebook all 14.
func TestACarrierThatTellsNobody(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b := bookTold(ctx, t)
	s, ba, day, dead := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "tell", Policy: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passOver(t, ba, dead, 1)
	if r.Moved != 9 || r.Left != 4 || r.Refunded != 0 || r.Told != 0 || r.Home != 0 || len(r.Answers) != 0 {
		t.Fatalf("after the pass: %+v\nwant 9 moved, 4 left, and nobody told", r)
	}
	if got, want := holds(t, ba, b.c), "BA0102/"+strings.ToUpper(day.Format("02Jan"))+" HK1"; got != want {
		t.Errorf("C holds %q, want %q", got, want)
	}
	// A delay is told to nobody either, and a flight that is put back.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: 60}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, ba, dead, 2)
	n, _ := ba.Notices()
	if n.Policy != host.TellNobody || len(n.Sent) != 0 || len(n.ByKind) != 0 || len(n.NotReached) != 0 || len(n.Answers) != 0 {
		t.Errorf("the notices of a carrier that tells nobody: %+v", n)
	}
	sc := w.scoreAt("BA", 360)
	seats := 0
	for _, k := range host.Cabins(dead, s.capacity) {
		seats += k
	}
	if got, want := sc.Costs["ground staff"], s.Workforce.GroundCost("BA", max(seats, dead.Seats), 0, true, 14); sc.Costs["refunds"] != 63750 || got != want {
		t.Errorf("refunds %d and the agents' work %d\nwant 63750 and the %d of 14 passengers at the counter", sc.Costs["refunds"], got, want)
	}
	// The tape says nothing of notices that were not sent, and no party is
	// still to be tried when a pass ends.
	for _, ev := range s.Airline.Tape("BA") {
		if !strings.HasPrefix(ev.Text, "BA100 XAA-XBB: ") {
			continue
		}
		if strings.Contains(ev.Text, "told") || strings.Contains(ev.Text, "answers") || strings.Contains(ev.Text, "money") {
			t.Errorf("the tape of a carrier that tells nobody says %q", ev.Text)
		}
		if working, _ := ev.Data.(map[string]any)["working"].(bool); working {
			t.Errorf("the pass of a carrier that tells nobody ended with a party still to try: %q", ev.Text)
		}
	}
	// A carrier of another machine has no policy to set.
	if _, err := w.Act(ctx, "ZZ", airline.Action{Kind: "tell", Policy: "nobody"}); err == nil {
		t.Error("a carrier that this machine does not run took the lever")
	}
}
