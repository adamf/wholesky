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
//	B  2 in Y  an address                 asks for the money back
//	C  1 in Y  a number                   asks for another flight
//	D  3 in Y  no contact                 asks for the money back
//	E  4 in Y  a number
//	H  1 in Y  refused to give a contact  accepts
//
// A party's number for its answer is made from its locator, and the
// answer is the same whether the party is told or not. B is BA's own sale
// of the day: the ledger holds it by its locator, and can take it out
// again. The others are counted as the day's fill counts them. BA0102 at
// 12:00 has 3 seats, BA0302 and BA0304 from the hub have 4 each, and
// every BA flight tomorrow was full at midnight.
//
// The pass moves the parties in the order of the cabins and of the
// bookings, whatever the carrier tells them.
//
//   - A takes 2 of the 3 seats of BA0102.
//   - B does not fit the 1 seat left, and goes over the hub on BA0200 and
//     BA0302.
//   - C takes the last seat of BA0102.
//   - D fits neither BA0102 nor the 2 seats left on BA0302, and goes over
//     the hub on BA0202 and BA0304, which has 4 seats.
//   - E, of 4, fits nowhere and is left: BA0304 has 1 seat.
//   - H takes 1 of the 2 seats left on BA0302, with BA0200.
//
// Then the parties answer. A and H keep what they have. B and D give up
// their seats and have 5 fares back, 75,000 cents. C asks for another
// flight than BA0102. The flights after it are BA0202 and BA0304 over the
// hub, and BA0304 has a seat for C before D gives up its 3 and after.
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
	return bookToldIn(ctx, t, "United States", lo, hi)
}

// bookToldIn is told's book with the airports in a country.
func bookToldIn(ctx context.Context, t *testing.T, country string, lo, hi float64) toldBook {
	t.Helper()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, country)
	s.clock.Sync(time.Now(), 360, 0)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	na := paxWith(t, 1, 0.37, 1)
	nb := paxWith(t, na+1, 0, 0.08)
	nc := paxWith(t, nb+1, 0.08, 0.20)
	nd := paxWith(t, nc+1, 0, 0.08)
	ne := paxWith(t, nd+1, lo, hi)
	nh := paxWith(t, ne+1, 0.37, 1)
	nf := nh + 1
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

// atTheAirport has each party of a cancelled flight that is at the airport
// by a minute answer, and gives the flight's list when the desk has taken
// the answers.
func atTheAirport(t *testing.T, tn *host.Tenant, f world.Flight, minute int) host.Reaccommodated {
	t.Helper()
	tn.AtTheAirport(minute)
	for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		if r, ok := tn.ReaccommodationOf(f); ok && !r.Working {
			return r
		}
	}
	r, _ := tn.ReaccommodationOf(f)
	t.Fatalf("the answers at the airport for %s were not all taken: %+v", f.Carrier+f.Number, r)
	return r
}

// agentsFor is what the agents at the airport cost for a number of the
// passengers of a cancelled flight at the counter.
func agentsFor(s *Sim, f world.Flight, atCounter int) int64 {
	seats := 0
	for _, n := range host.Cabins(f, s.capacity) {
		seats += n
	}
	return s.Workforce.GroundCost(f.Carrier, max(seats, f.Seats), 0, true, atCounter)
}

// A carrier tells the passengers of a cancelled flight at once, and they
// answer. The book is told's, at 06:00. BA cancels BA0100, which was to
// leave at 10:00.
//
// The word of the cancellation goes to the 4 contacts of the book: A, C
// and E by text message and B by e-mail, 1 notice each for 9 passengers. D
// has no contact and H refused: 4 passengers are not reached.
//
// The pass moves the parties as told's book says, and tells A, B and C of
// their new flights: 3 notices. Each of them answers at once. B has its
// 30,000 cents back, and its 2 seats over the hub go back on sale. C is
// moved again when the pass has ended, to BA0202 and BA0304, and is told:
// 1 notice. D and H were not told. They hold their new seats, and nobody
// knows yet what they will say.
//
// So at 06:00 7 are moved (A 2, C 1, D 3, H 1), 4 are left and 2 have the
// money back. 8 notices went out for 15 passengers: 6 text messages and 2
// e-mails. All 9 who were told were told 4 hours before the flight, at
// home, and their trip begins on BA0100.
//
// The money at 06:00. A seat's share of the fares is 210,000 / 14 =
// 15,000 cents. The 4 who are left have 60,000 back, and B has its
// 30,000. A quarter of the 15,000 of the booking held elsewhere is 3,750.
// The refunds are 93,750. The fare of B stays in the ledger: its refund is
// counted once, on the line of refunds. The agents at the airport rebook
// the 14 less the 9 who stayed at home: 5 passengers. United States law
// owes a meal of 1,500 cents to a passenger of a flight that the carrier
// cancels, and the world owes none to a passenger who waits at home: 5
// meals, 7,500 cents.
//
// Then D and H come to the airport, each at the minute of the counter's
// draw. A minute before the first of them nobody answers. When both are
// there D asks for the money back and H accepts: 4 are moved, 4 are left
// and 5 have 75,000 cents back. The refunds are 138,750.
func TestTheCarrierTellsThePassengersOfACancelledFlightAtOnce(t *testing.T) {
	ctx, cancel := testContext(t)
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
	r := passEnds(t, ba, dead, 1)
	if r.Seats != 13 || r.Elsewhere != 1 || r.Moved != 7 || r.Left != 4 || r.Refunded != 2 || r.Told != 9 || r.Home != 9 || r.ToAnswer != 4 {
		t.Fatalf("after the pass: %+v\nwant 13 seats and 1 elsewhere, 7 moved, 4 left, 2 with the money back, 9 told, 9 at home and 4 still to answer", r)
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
	// D and H answer at the airport, at the minute of the counter's draw:
	// from 170 to 46 minutes before 10:00.
	atD, atH := list[b.d].AnswersAt, list[b.h].AnswersAt
	if want := ba.CounterMinute(b.d, "DELTA", "Y", dead, day); atD != want || atD < 430 || atD > 554 {
		t.Errorf("D answers at minute %d, want the %d of the counter's draw, from 430 to 554", atD, want)
	}
	if want := ba.CounterMinute(b.h, "HOTEL", "Y", dead, day); atH != want || atH < 430 || atH > 554 {
		t.Errorf("H answers at minute %d, want the %d of the counter's draw, from 430 to 554", atH, want)
	}
	for _, loc := range []string{b.a, b.b, b.c, b.e} {
		if list[loc].AnswersAt != 0 {
			t.Errorf("%s was told, and answers at the airport at minute %d", loc, list[loc].AnswersAt)
		}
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
	if !ok || view.Seats != 13 || view.Moved != 7 || view.Left != 4 || view.Refunded != 2 || view.Told != 9 || view.Home != 9 || view.ToAnswer != 4 || view.RefundAsked != 30000 {
		t.Errorf("the view of the day: %+v\nwant 13 seats, 7 moved, 4 left, 2 with 30000 cents back, 9 told, 9 at home and 4 to answer", view)
	}
	n := view.Notices
	if n.Policy != host.TellAtOnce || counts(n.Sent) != "email=2 sms=6" || counts(n.ByKind) != "cancelled=4 moved=4" || n.Passengers != 15 ||
		counts(n.NotReached) != "no contact=3 refused=1" || counts(n.Answers) != "accepted=1 another flight=1 refund=1" || n.Home != 9 || n.Refunded != 2 || n.ToAnswer != 4 {
		t.Errorf("the notices: policy %q, sent %q, by kind %q, for %d passengers, not reached %q, answers %q, %d at home, %d with the money back, %d to answer\nwant at once, email=2 sms=6, cancelled=4 moved=4, 15, no contact=3 refused=1, accepted=1 another flight=1 refund=1, 9, 2 and 4",
			n.Policy, counts(n.Sent), counts(n.ByKind), n.Passengers, counts(n.NotReached), counts(n.Answers), n.Home, n.Refunded, n.ToAnswer)
	}

	// The money.
	// A window for a thing that must not come: a change of the total of the ledger when B has its money back.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != 210000 || !s.Ledger.Holds(b.b) {
		t.Errorf("the ledger has %d cents after B had its money back, and holds B %v: want the 210000 that it had, and true", got, s.Ledger.Holds(b.b))
	}
	sc := w.scoreAt("BA", 360)
	if sc.Cancelled != 1 || sc.Revenue != 210000 || sc.Costs["refunds"] != 93750 || sc.Costs[costOtherCarriers] != 0 || sc.Costs["passenger rights"] != 7500 {
		t.Errorf("the scorecard: %d cancelled, revenue %d, refunds %d, other carriers %d, rights %d\nwant 1, 210000, 93750, 0 and 7500",
			sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Costs["passenger rights"])
	}
	atCounter, all := agentsFor(s, dead, 5), agentsFor(s, dead, 14)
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
	if !strings.Contains(said, "9 were told, 9 of them before they left home") || !strings.Contains(said, "4 were not told and answer at the airport") ||
		!strings.Contains(said, "2 asked for the money back") || !working {
		t.Errorf("the tape says %q, and that the flight was still at work: %v", said, working)
	}

	// The airport. A minute before the first of D and H is there, nobody
	// answers.
	if r = atTheAirport(t, ba, dead, min(atD, atH)-1); r.ToAnswer != 4 || r.Refunded != 2 || counts(r.Answers) != "accepted=1 another flight=1 refund=1" {
		t.Fatalf("a minute before D and H are at the airport: %+v\nwant 4 still to answer", r)
	}
	r = atTheAirport(t, ba, dead, max(atD, atH))
	if r.Moved != 4 || r.Left != 4 || r.Refunded != 5 || r.ToAnswer != 0 || r.Told != 9 || r.Home != 9 || counts(r.Answers) != "accepted=2 another flight=1 refund=2" {
		t.Fatalf("with D and H at the airport: %+v\nwant 4 moved, 4 left, 5 with the money back, nobody to answer, and the answers accepted=2 another flight=1 refund=2", r)
	}
	list = byLocator(r)
	if m := list[b.d]; m.Told || !m.Refunded || m.Answer != host.AnswerRefund || m.Home {
		t.Errorf("D is %+v, want it not told, with the money back", m)
	}
	if m := list[b.h]; m.Told || m.Refunded || m.Answer != host.AnswerAccepted {
		t.Errorf("H is %+v, want it not told, and accepting", m)
	}
	if got := holds(t, ba, b.d); got != "" {
		t.Errorf("D holds %q, want no flight", got)
	}
	for n, want := range map[string]int{"BA0100": 5, "BA0102": 2, "BA0200": 1, "BA0302": 1, "BA0202": 1, "BA0304": 1} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("with D and H at the airport %s has %d seats sold, want %d", n, got, want)
		}
	}
	until(func() bool {
		sc := w.scoreAt("BA", 360)
		return sc.Costs["refunds"] == 138750 && sc.Costs["passenger rights"] == 7500 && sc.Costs["ground staff"] == atCounter && s.Ledger.Total() == 210000
	})
	sc = w.scoreAt("BA", 360)
	if sc.Costs["refunds"] != 138750 || sc.Costs["passenger rights"] != 7500 || sc.Costs["ground staff"] != atCounter || s.Ledger.Total() != 210000 {
		t.Errorf("with D and H at the airport: refunds %d, rights %d, agents %d, and the ledger has %d\nwant 138750, 7500, %d and 210000",
			sc.Costs["refunds"], sc.Costs["passenger rights"], sc.Costs["ground staff"], s.Ledger.Total(), atCounter)
	}
	if n, _ := ba.Notices(); counts(n.Sent) != "email=2 sms=6" || n.Refunded != 5 || n.ToAnswer != 0 {
		t.Errorf("the notices after the answers at the airport: sent %q, %d with the money back, %d to answer\nwant email=2 sms=6, 5 and 0", counts(n.Sent), n.Refunded, n.ToAnswer)
	}

	// A delay that BA announces is told to the passengers of that flight:
	// the 2 of A on BA0102, in 1 notice.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: 60}); err != nil {
		t.Fatal(err)
	}
	if n, _ := ba.Notices(); counts(n.ByKind) != "cancelled=4 moved=4 retimed=1" || counts(n.Sent) != "email=2 sms=7" || n.Passengers != 17 {
		t.Errorf("after the delay of BA0102: by kind %q, sent %q, for %d passengers\nwant cancelled=4 moved=4 retimed=1, email=2 sms=7 and 17", counts(n.ByKind), counts(n.Sent), n.Passengers)
	}

	// BA puts BA0100 back. The 4 of E are still on it, and were told that
	// it was cancelled: they are told that it flies, in 1 notice. The 4 who
	// were moved stay, and B and D keep their money: the refund stays on
	// the scorecard. The 9 who were moved or have the money back are owed
	// for the cancellation. 5 of them waited at home, A and B and C, and 4
	// are owed a meal: 6,000.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if n, _ := ba.Notices(); counts(n.ByKind) != "cancelled=4 moved=4 reinstated=1 retimed=1" || n.Sent["sms"] != 8 || n.Passengers != 21 {
		t.Errorf("after the flight was put back: by kind %q, %d text messages, for %d passengers\nwant cancelled=4 moved=4 reinstated=1 retimed=1, 8 and 21", counts(n.ByKind), n.Sent["sms"], n.Passengers)
	}
	sc = w.scoreAt("BA", 360)
	if sc.Cancelled != 0 || sc.Revenue != 0 || sc.Costs["refunds"] != 75000 || sc.Costs["passenger rights"] != 6000 {
		t.Errorf("with the flight put back: %d cancelled, revenue %d, refunds %d, rights %d\nwant 0, 0, 75000 and 6000", sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs["passenger rights"])
	}

	// At 09:10 BA cancels the flight a second time. E is told again, 50
	// minutes before the flight: its record has that minute, and not the
	// 06:00 of the cancellation that is over.
	s.clock.Sync(time.Now(), 550, 0)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r = passEnds(t, ba, dead, 2)
	if m := byLocator(r)[b.e]; !m.Told || m.ToldAt != 550 || m.Left == "" {
		t.Errorf("E after the second cancellation: %+v, want it left, and told at minute 550", m)
	}
	if n, _ := ba.Notices(); n.ByKind["cancelled"] != 5 {
		t.Errorf("after the second cancellation %d notices of a cancellation went out in all, want 4 and the 1 to E again", n.ByKind["cancelled"])
	}

	// The notices are a day's, and so is the note that keeps the fare of B
	// in the ledger.
	ba.NewDay()
	if n, _ := ba.Notices(); len(n.Sent) != 0 || len(n.NotReached) != 0 || n.Passengers != 0 || n.Policy != host.TellAtOnce {
		t.Errorf("after midnight the carrier has the notices %+v, want none and the policy that it had", n)
	}
	s.rebuildLedger(ctx)
	if _, asked := s.refundAsked.Load(b.b); asked {
		t.Error("the ledger of a new day still has B as a passenger who asked for the money back")
	}
}

// A party that is moved to a flight tomorrow asks for the money back more:
// 25 in 100, and 8 in 100 for a flight today. The book is told's, with
// the number of E from 0.20 to 0.25, and BA0098 tomorrow has 4 seats: it
// held 6 of its 10 at midnight.
//
// BA tells its passengers at once. E fits no flight today and takes the 4
// seats of BA0098 tomorrow. A party with its number accepts a flight
// today. E asks for the money back.
//
// So at 06:00 7 are moved, nobody is left, and B and E have the money
// back: 6 seats, 90,000 cents. The refunds are 93,750 with the quarter of
// the booking held elsewhere. D and H have not been to the airport.
func TestAPartyThatIsMovedToTomorrowAsksForItsMoneyMore(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookToldWith(ctx, t, 0.20, 0.25)
	s, ba, dead := b.s, b.ba, b.by["BA0100"]
	s.rev.mu.Lock()
	s.rev.window[legName("BA", "0098", "XAA")] = fill.Result{Seats: 10, Booked: 6, Classes: map[string]int{"Y": 6}}
	s.rev.mu.Unlock()
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, dead, 1)
	if r.Moved != 7 || r.Left != 0 || r.Refunded != 6 || r.ToAnswer != 4 || counts(r.Answers) != "accepted=1 another flight=1 refund=2" {
		t.Fatalf("after the pass: %+v\nwant 7 moved, nobody left, 6 with the money back, 4 to answer, and the answers accepted=1 another flight=1 refund=2", r)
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

// A party whose first flight has left keeps that flight, and the money
// for it, when it has its money back for the rest. The world is the one
// of the routings at 11:00, with the airports in the United States. 1
// passenger with an e-mail address flies XAA to XHB on BA0200, which left
// at 10:30, and on to XBB on BA0302 at 11:55. Each leg cost 15,000 cents.
//
// BA cancels BA0302 and tells the passenger at once. The passenger is at
// the hub, or in the air: the rest of the trip is from XHB, and BA0304 at
// 18:20 has room. The passenger's number is under 0.08, and the passenger
// asks for the money back.
//
// The seat on BA0304 goes back on sale. The seat on BA0200 stays: that
// flight has left. The refund is the fare of the leg that was cancelled,
// 15,000 cents.
//
// The ticket. The world's doors lift no coupon, so the coupon of BA0200
// is open after that flight has left. The first ticket had a coupon for
// each leg, and the pass exchanged it for a ticket with a coupon for
// BA0200 and 1 for BA0304. The refund is of the coupon for BA0304 alone.
// The coupon for BA0200 stays open: until 24 December 2026 the refund
// took each open coupon, and paid the flown leg back too.
//
// The passenger's trip did not begin on BA0302, so the passenger did
// not wait at home.
func TestAPartyKeepsTheFlightThatHasLeft(t *testing.T) {
	ctx, cancel := testContext(t)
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
	if got, want := documents(t, ba, loc), "BA0200 O+BA0302 O"; got != want {
		t.Fatalf("before the cancellation the passenger holds the ticket %q, want %q", got, want)
	}
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0302", Board: "XHB", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, by["BA0302"], 1)
	m := byLocator(r)[loc]
	if r.Seats != 1 || r.Refunded != 1 || r.Moved != 0 || !m.Refunded || !m.Told || m.Home || !strings.HasPrefix(strings.Join(m.To, ","), "BA0304 XHB-XBB") {
		t.Fatalf("after the pass: %+v\nwant the 1 passenger told, not at home, moved to BA0304, with the money back", r)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, loc), "BA0200/"+wire+" HK1"; got != want {
		t.Errorf("the passenger holds %q, want %q", got, want)
	}
	if a, b := soldOn(ba, by["BA0200"], day), soldOn(ba, by["BA0304"], day); a != 1 || b != 0 {
		t.Errorf("BA0200 has %d seats sold and BA0304 %d, want 1 and 0", a, b)
	}
	if got, want := documents(t, ba, loc), "BA0200 E+BA0302 E, new BA0200 O+BA0304 R"; got != want {
		t.Errorf("after the refund the passenger holds the tickets %q, want %q", got, want)
	}
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.RefundAsked != 15000 {
		t.Errorf("the fares asked back are %d cents, want the 15000 of the cancelled leg", view.RefundAsked)
	}
}

// A party is at home when it is told before it leaves home and its
// trip begins on the cancelled flight. The world is the one of the
// routings at 06:00, with the airports in the United States. BA0302
// leaves the hub XHB for XBB at 11:55, and 2 passengers hold it, each
// with an e-mail address and a number that accepts.
//
//   - LOCAL begins the trip at XHB.
//   - THROUGH comes from XAA on BA0200 at 10:30.
//
// BA cancels BA0302 and tells both at once, almost 6 hours before the
// flight. Both go to BA0304. LOCAL waits at home. THROUGH is on its way:
// it flies to the hub and waits there.
//
// So 1 of the 2 is at home. The agents at the hub rebook 1 passenger, and
// BA owes 1 meal: 1,500 cents. The 2 fares of 15,000 cents for the leg
// are not refunded.
func TestAPartyWhoseTripBeganBeforeIsNotAtHome(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0302"]
	// LOCAL is a booking that the counter's draw of the date has at home at
	// 06:00. On some dates the draw has a party on its way from another
	// airport: on 15 July it had the first booking so, and the test failed.
	nl := paxWith(t, 1, 0.37, 1)
	for !ba.StaysHome(fmt.Sprintf("PAX%03d", nl), "LOCAL", "Y", dead, day, 360) {
		nl = paxWith(t, nl+1, 0.37, 1)
	}
	nt := paxWith(t, nl+1, 0.37, 1)
	local, through := fmt.Sprintf("PAX%03d", nl), fmt.Sprintf("PAX%03d", nt)
	recs := []*pnr.PNR{
		contact(t, preDay(nl, "LOCAL", 1, day, "ota", dead), "local@example.com", "", false),
		contact(t, preDay(nt, "THROUGH", 1, day, "ota", by["BA0200"], dead), "through@example.net", "", false),
	}
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0302", Board: "XHB", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, dead, 1)
	list := byLocator(r)
	if r.Seats != 2 || r.Moved != 2 || r.Told != 2 || r.Home != 1 || r.ToAnswer != 0 || counts(r.Answers) != "accepted=2" {
		t.Fatalf("after the pass: %+v\nwant 2 moved, 2 told, 1 at home, and both accepting", r)
	}
	if !list[local].Home || list[through].Home || list[local].ToldAt != 360 || list[through].ToldAt != 360 {
		t.Errorf("LOCAL is %+v and THROUGH is %+v\nwant both told at minute 360, LOCAL at home and THROUGH not", list[local], list[through])
	}
	sc := w.scoreAt("BA", 360)
	if got, one := sc.Costs["ground staff"], agentsFor(s, dead, 1); sc.Costs["passenger rights"] != 1500 || got != one || one == 0 || sc.Costs["refunds"] != 0 {
		t.Errorf("rights %d, agents %d and refunds %d\nwant 1500 for 1 meal, the %d of 1 passenger at the counter, and 0", sc.Costs["passenger rights"], got, sc.Costs["refunds"], one)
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
// Nobody is told when BA cancels BA0100. The pass moves the parties as
// told's book says, and tells each party that has a contact of its new
// flights: A, B and C, 3 notices. E has no flight, and is told of the
// cancellation when the pass has found none: 1 notice. Each of the 9
// passengers is told at 06:00, at home.
//
// The answers are the same as when the carrier tells them at once. B has
// its money back. C is moved to BA0202 and BA0304 and told again: 1
// notice. D and H have not been to the airport.
//
// So 7 are moved, 4 are left and 2 have the money back, and the refunds
// are 93,750, as they are at 06:00 for a carrier that tells at once. The
// notices are 5, for 10 passengers: 4 text messages and 1 e-mail. A
// carrier that tells at once sent 8.
func TestTheCarrierHoldsTheWordUntilThePassengerHasAFlight(t *testing.T) {
	ctx, cancel := testContext(t)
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
	r := passEnds(t, ba, dead, 1)
	if r.Seats != 13 || r.Moved != 7 || r.Left != 4 || r.Refunded != 2 || r.Told != 9 || r.Home != 9 || r.ToAnswer != 4 {
		t.Fatalf("after the pass: %+v\nwant 13 seats, 7 moved, 4 left, 2 with the money back, 9 told, 9 at home and 4 to answer", r)
	}
	if got, want := counts(r.Answers), "accepted=1 another flight=1 refund=1"; got != want {
		t.Errorf("the answers are %q, want %q", got, want)
	}
	list := byLocator(r)
	if m := list[b.b]; m.Answer != host.AnswerRefund || !m.Refunded || !m.Told || m.ToldAt != 360 {
		t.Errorf("B is %+v, want it told at minute 360, with the money back", m)
	}
	if m := list[b.c]; m.Answer != host.AnswerAnother || m.Kind != kindConnection || len(m.To) != 2 || !strings.HasPrefix(m.To[0], "BA0202 ") {
		t.Errorf("C is %+v, want it on BA0202 and BA0304", m)
	}
	if m := list[b.e]; !m.Told || m.ToldAt != 360 || !m.Home || m.Left == "" {
		t.Errorf("E is %+v, want it left, and told at minute 360 at home", m)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		b.b: "",
		b.c: "BA0202/" + wire + " HK1 BA0304/" + wire + " HK1",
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
	// The task of C's request is done, and stays on no queue.
	rec, err := ba.Store.GetPNR(ctx, b.c)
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
		t.Errorf("C has %d tasks for its request and %d tasks open, want 1 and 0: %+v", asked, open, items)
	}
	n, _ := ba.Notices()
	if n.Policy != host.TellWithFlight || counts(n.Sent) != "email=1 sms=4" || counts(n.ByKind) != "cancelled=1 moved=4" || n.Passengers != 10 ||
		counts(n.NotReached) != "no contact=3 refused=1" || n.Refunded != 2 {
		t.Errorf("the notices: policy %q, sent %q, by kind %q, for %d passengers, not reached %q, %d with the money back\nwant with the flight, email=1 sms=4, cancelled=1 moved=4, 10, no contact=3 refused=1 and 2",
			n.Policy, counts(n.Sent), counts(n.ByKind), n.Passengers, counts(n.NotReached), n.Refunded)
	}
	until(func() bool {
		sc := w.scoreAt("BA", 360)
		return sc.Revenue == 210000 && sc.Costs["refunds"] == 93750 && sc.Costs["passenger rights"] == 7500 && s.Ledger.Total() == 210000
	})
	sc := w.scoreAt("BA", 360)
	if sc.Revenue != 210000 || sc.Costs["refunds"] != 93750 || sc.Costs["passenger rights"] != 7500 || s.Ledger.Total() != 210000 {
		t.Errorf("revenue %d, refunds %d, rights %d, and the ledger has %d\nwant 210000, 93750, 7500 and 210000", sc.Revenue, sc.Costs["refunds"], sc.Costs["passenger rights"], s.Ledger.Total())
	}
	// What a seat reads has the policy and its choices.
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.Notices.Policy != host.TellWithFlight || strings.Join(view.Notices.Policies, ", ") != "at once, with the flight, nobody" || view.RefundAsked != 30000 {
		t.Errorf("the view: %+v", view.Notices)
	}
	// With D and H at the airport the day is as it is for a carrier that
	// tells at once: 4 moved, 4 left, 5 with the money back, and 138,750
	// cents of refunds.
	r = atTheAirport(t, ba, dead, 554)
	until(func() bool {
		sc := w.scoreAt("BA", 360)
		return sc.Costs["refunds"] == 138750 && sc.Costs["passenger rights"] == 7500 && sc.Costs["ground staff"] == agentsFor(s, dead, 5)
	})
	if sc = w.scoreAt("BA", 360); r.Moved != 4 || r.Left != 4 || r.Refunded != 5 || r.ToAnswer != 0 || sc.Costs["refunds"] != 138750 || sc.Costs["passenger rights"] != 7500 || sc.Costs["ground staff"] != agentsFor(s, dead, 5) {
		t.Errorf("with D and H at the airport: %+v\nrefunds %d, rights %d, agents %d\nwant 4 moved, 4 left, 5 with the money back, and 138750, 7500 and the %d of 5 passengers at the counter",
			r, sc.Costs["refunds"], sc.Costs["passenger rights"], sc.Costs["ground staff"], agentsFor(s, dead, 5))
	}
}

// A carrier that tells nobody has the same passengers ask for the money
// back, and learns of it later. The book is told's. BA cancels BA0100 at
// 06:00 and tells nobody.
//
// The pass moves the parties as told's book says. At 06:00 nobody has
// answered: 9 are moved, 4 are left, and the 9 hold their new seats. The
// refunds are the 60,000 of E and the 3,750 of the booking held
// elsewhere, 63,750.
//
// Then the parties come to the airport, from 170 to 46 minutes before
// 10:00, and each answers as it does when it is told. B and D ask for
// the money back, C asks for another flight and is moved to BA0202 and
// BA0304, and A and H accept. So 4 are moved, 4 are left and 5 have
// 75,000 cents back: the refunds are 138,750, as they are for a carrier
// that tells its passengers.
//
// What the carrier did not save. All 14 passengers were at the counter,
// and the agents rebook 14: a carrier that tells them has 5 there. No
// passenger waited at home, so 14 meals are owed, 21,000 cents: a carrier
// that tells them owes 7,500. Until the parties were at the airport the
// 5 seats of B and D were held, and no other passenger could have them.
func TestACarrierThatTellsNobody(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookTold(ctx, t)
	s, ba, day, dead := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "tell", Policy: "nobody"}); err != nil {
		t.Fatal(err)
	}
	// The name list of BA0202 has gone to the airport, with nobody on it.
	if !listed(ctx, t, ba, b.by["BA0202"], day) {
		t.Fatal("BA0202 did not open at the airport")
	}
	onList := func(when string, want int) {
		t.Helper()
		got := -1
		for wait := time.Now().Add(worldWait); got != want && time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
			c := listedAt(t, ba, b.by["BA0202"], day)
			got = c.Listed + c.Accepted
		}
		if got != want {
			t.Errorf("%s the airport has %d passengers on its list for BA0202, want %d", when, got, want)
		}
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, dead, 1)
	if r.Moved != 9 || r.Left != 4 || r.Refunded != 0 || r.Told != 0 || r.Home != 0 || len(r.Answers) != 0 || r.ToAnswer != 9 {
		t.Fatalf("after the pass: %+v\nwant 9 moved, 4 left, nobody told, no answer, and 9 to answer", r)
	}
	onList("after the pass, with the 3 of D,", 3)
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, b.c), "BA0102/"+wire+" HK1"; got != want {
		t.Errorf("C holds %q, want %q", got, want)
	}
	for n, want := range map[string]int{"BA0102": 3, "BA0200": 3, "BA0302": 3, "BA0202": 3, "BA0304": 3} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("before the parties are at the airport %s has %d seats sold, want %d", n, got, want)
		}
	}
	sc := w.scoreAt("BA", 360)
	if sc.Costs["refunds"] != 63750 || sc.Costs["passenger rights"] != 21000 || sc.Costs["ground staff"] != agentsFor(s, dead, 14) {
		t.Errorf("at 06:00: refunds %d, rights %d, agents %d\nwant 63750, 21000 and the %d of 14 passengers at the counter", sc.Costs["refunds"], sc.Costs["passenger rights"], sc.Costs["ground staff"], agentsFor(s, dead, 14))
	}
	// The tape says how many are still to answer, and nothing of notices
	// that were not sent. No party is still to be tried when the pass ends.
	for _, ev := range s.Airline.Tape("BA") {
		if !strings.HasPrefix(ev.Text, "BA100 XAA-XBB: ") {
			continue
		}
		if !strings.Contains(ev.Text, "9 were not told and answer at the airport") || strings.Contains(ev.Text, "were told,") || strings.Contains(ev.Text, "answers:") || strings.Contains(ev.Text, "money") {
			t.Errorf("the tape of a carrier that tells nobody says %q", ev.Text)
		}
		if working, _ := ev.Data.(map[string]any)["working"].(bool); working {
			t.Errorf("the pass of a carrier that tells nobody ended with a party still to try: %q", ev.Text)
		}
	}

	// The airport's list for BA0202 when 1 of C and D has been at the
	// counter and the other has not. The minutes are the counter's draw.
	// D gives up its 3 seats, and the list loses them at that minute. C
	// comes onto the list when it has asked for another flight.
	atC, atD := ba.CounterMinute(b.c, "CHARLIE", "Y", dead, day), ba.CounterMinute(b.d, "DELTA", "Y", dead, day)
	switch {
	case atD < atC:
		atTheAirport(t, ba, dead, atD)
		onList("with D at the airport and C not yet there,", 0)
	case atC < atD:
		atTheAirport(t, ba, dead, atC)
		onList("with C at the airport and D not yet there,", 4)
	}
	// At 09:14 each party has been at the counter.
	r = atTheAirport(t, ba, dead, 554)
	if r.Moved != 4 || r.Left != 4 || r.Refunded != 5 || r.Told != 0 || r.Home != 0 || r.ToAnswer != 0 || counts(r.Answers) != "accepted=2 another flight=1 refund=2" {
		t.Fatalf("with the parties at the airport: %+v\nwant 4 moved, 4 left, 5 with the money back, nobody told, and the answers accepted=2 another flight=1 refund=2", r)
	}
	for loc, want := range map[string]string{
		b.a: "BA0102/" + wire + " HK2",
		b.b: "",
		b.c: "BA0202/" + wire + " HK1 BA0304/" + wire + " HK1",
		b.d: "",
		b.e: "BA0100/" + wire + " HK4",
		b.h: "BA0200/" + wire + " HK1 BA0302/" + wire + " HK1",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("%s holds %q, want %q", loc, got, want)
		}
	}
	for n, want := range map[string]int{"BA0100": 5, "BA0102": 2, "BA0200": 1, "BA0302": 1, "BA0202": 1, "BA0304": 1} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("with the parties at the airport %s has %d seats sold, want %d", n, got, want)
		}
	}
	// The airport's list for BA0202 lost the 3 of D, who have the money
	// back, and gained C.
	onList("with the parties at the airport, with C alone,", 1)
	until(func() bool {
		sc := w.scoreAt("BA", 360)
		return sc.Costs["refunds"] == 138750 && sc.Costs["passenger rights"] == 21000 && sc.Costs["ground staff"] == agentsFor(s, dead, 14) && s.Ledger.Total() == 210000
	})
	sc = w.scoreAt("BA", 360)
	if sc.Costs["refunds"] != 138750 || sc.Costs["passenger rights"] != 21000 || sc.Costs["ground staff"] != agentsFor(s, dead, 14) || s.Ledger.Total() != 210000 {
		t.Errorf("with the parties at the airport: refunds %d, rights %d, agents %d, and the ledger has %d\nwant 138750, 21000, the %d of 14 passengers at the counter, and 210000",
			sc.Costs["refunds"], sc.Costs["passenger rights"], sc.Costs["ground staff"], s.Ledger.Total(), agentsFor(s, dead, 14))
	}
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.RefundAsked != 75000 || view.Refunded != 5 || view.Told != 0 {
		t.Errorf("the view has %d cents asked back by %d passengers, and %d told\nwant 75000, 5 and 0", view.RefundAsked, view.Refunded, view.Told)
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
	passEnds(t, ba, dead, 2)
	n, _ := ba.Notices()
	if n.Policy != host.TellNobody || len(n.Sent) != 0 || len(n.ByKind) != 0 || len(n.NotReached) != 0 || n.Passengers != 0 || counts(n.Answers) != "accepted=2 another flight=1 refund=2" {
		t.Errorf("the notices of a carrier that tells nobody: %+v\nwant no notice, and the answers at the airport", n)
	}
	sc = w.scoreAt("BA", 360)
	if got, want := sc.Costs["ground staff"], agentsFor(s, dead, 14); sc.Costs["refunds"] != 138750 || got != want {
		t.Errorf("after the second cancellation: refunds %d and the agents' work %d\nwant 138750 and the %d of 14 passengers at the counter", sc.Costs["refunds"], got, want)
	}
	// A carrier of another machine has no policy to set.
	if _, err := w.Act(ctx, "ZZ", airline.Action{Kind: "tell", Policy: "nobody"}); err == nil {
		t.Error("a carrier that this machine does not run took the lever")
	}
}

// A party that was not told answers in the pass when it is at the airport
// by then, and at the airport when it is not. The book is told's, and BA
// tells nobody. The world's clock is at the minute at which D is at the
// counter of BA0100, by the counter's own draw.
//
// BA cancels BA0100 at that minute. D is at the airport, and answers when
// the pass has its flights: it asks for the money back. Each other party
// with a new flight has answered if the minute of its own draw has come,
// and has not if it is later.
func TestAPartyAtTheAirportAnswersWhenItHasAFlight(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookTold(ctx, t)
	s, ba, day, dead := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	at := map[string]int{}
	for loc, surname := range map[string]string{b.a: "ALPHA", b.b: "BRAVO", b.c: "CHARLIE", b.d: "DELTA", b.h: "HOTEL"} {
		class := "Y"
		if loc == b.a {
			class = "J"
		}
		at[loc] = ba.CounterMinute(loc, surname, class, dead, day)
	}
	now := at[b.d]
	if now < 430 || now > 554 {
		t.Fatalf("D is at the counter at minute %d, want from 430 to 554", now)
	}
	s.clock.Sync(time.Now(), float64(now), 0)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "tell", Policy: "nobody"}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, dead, 1)
	list := byLocator(r)
	if m := list[b.d]; m.Told || m.Answer != host.AnswerRefund || !m.Refunded || m.AnswersAt != 0 {
		t.Errorf("D, at the counter at minute %d, with the pass at that minute: %+v\nwant its answer in the pass, and the money back", now, m)
	}
	waiting := 0
	for loc, minute := range at {
		m := list[loc]
		if here := minute <= now; here != (m.Answer != "") || here != (m.AnswersAt == 0) {
			t.Errorf("%s is at the counter at minute %d and the pass was at %d: answer %q, and to answer at %d", loc, minute, now, m.Answer, m.AnswersAt)
		}
		if minute > now {
			waiting += m.Seats
			if m.AnswersAt != minute {
				t.Errorf("%s answers at minute %d, want the %d of its draw", loc, m.AnswersAt, minute)
			}
		}
	}
	if r.ToAnswer != waiting || r.Told != 0 {
		t.Errorf("%d seats are still to answer and %d were told, want %d and 0", r.ToAnswer, r.Told, waiting)
	}
}

// The day's own loop has the parties at the airport answer. The book is
// told's, BA tells nobody, and BA cancels BA0100 at 06:00: 9 passengers
// hold new seats and have not answered. The loop then flies the minute at
// which the first of the 5 parties is at the counter, by the counter's own
// draw. Each party of that minute has answered when the turn has ended,
// and each later party has not.
func TestTheDaysLoopHasThePartiesAtTheAirportAnswer(t *testing.T) {
	ctx, cancel := testContext(t)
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
	r := passEnds(t, ba, dead, 1)
	if r.ToAnswer != 9 {
		t.Fatalf("after the pass %d passengers are to answer, want 9", r.ToAnswer)
	}
	first := 24 * 60
	for _, m := range r.List {
		if m.AnswersAt > 0 {
			first = min(first, m.AnswersAt)
		}
	}
	if first < 430 || first > 554 {
		t.Fatalf("the first party is at the counter at minute %d, want from 430 to 554", first)
	}
	// The turn before that minute, and the turn of the minute.
	sky := s.aloftAt(day, first-2)
	s.flyFlights(ctx, day, first-2, first-1, sky)
	if r = atTheAirport(t, ba, dead, 0); r.ToAnswer != 9 {
		t.Fatalf("a minute before the first party is at the counter %d passengers are to answer, want 9", r.ToAnswer)
	}
	s.flyFlights(ctx, day, first-1, first, sky)
	r = atTheAirport(t, ba, dead, 0)
	here := 0
	for _, m := range r.List {
		switch {
		case m.Left != "":
		case m.AnswersAt == first:
			here += m.Seats
			if m.Answer == "" {
				t.Errorf("%s is at the counter at minute %d and has no answer after the turn of that minute", m.Locator, first)
			}
		case m.Answer != "":
			t.Errorf("%s is at the counter at minute %d and answers %q at minute %d", m.Locator, m.AnswersAt, m.Answer, first)
		}
	}
	if here == 0 || r.ToAnswer != 9-here {
		t.Errorf("%d passengers were at the counter at minute %d, and %d are still to answer: want 9 less those", here, first, r.ToAnswer)
	}
}
