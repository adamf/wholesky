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

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// delayedWith is the number of the first booking from a number whose
// party's own number for a delay is from lo to hi. A booking's locator is
// PAX and its number, and the party's answer to a delay is made from the
// locator (host.DelayDraw).
func delayedWith(t *testing.T, from int, lo, hi float64) int {
	t.Helper()
	for n := from; n < 1000; n++ {
		if u := host.DelayDraw(fmt.Sprintf("PAX%03d", n)); u >= lo && u < hi {
			return n
		}
	}
	t.Fatalf("no booking from %d has a number for a delay from %v to %v", from, lo, hi)
	return 0
}

// delayEnds waits for the desk to take the answers that wait for a delayed
// flight, and gives the flight's list.
func delayEnds(t *testing.T, tn *host.Tenant, f world.Flight) host.Delayed {
	t.Helper()
	for wait := time.Now().Add(worldWait); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
		if d, ok := tn.DelayOf(f); ok && !d.Working {
			return d
		}
	}
	d, _ := tn.DelayOf(f)
	t.Fatalf("the answers to the delay of %s were not all taken: %+v", f.Carrier+f.Number, d)
	return d
}

// delayBook is the book of the tests of a long delay, in the world of the
// routings at 06:00. BA0100, XAA to XBB at 10:00, has 20 passengers who
// paid 15,000 cents each for the leg: 300,000 cents. 19 are in BA's own
// book, in 8 bookings, and 1 is in a booking from a distribution system.
//
//	A  2  an address and a number    its number says: accepts
//	B  2  an address                 asks for the money back
//	C  1  a number                   asks for another flight
//	D  3  no contact                 asks for the money back
//	E  2  a number                   flies on from XBB on BA0600 at 12:40
//	G  4  an address                 asks for another flight
//	H  1  refused to give a contact  asks for another flight
//	J  4  a number                   asks for another flight
//
// A party's number for a delay is made from its locator. B is BA's own
// sale of the day, and the ledger holds it by its locator. BA0102 at 12:00
// has 3 seats and lands at 13:40. BA0200 at 10:30 and BA0302 over the hub
// land at 13:20, and BA0302 has 4 seats. BA0202 and BA0304 over the hub
// land at 20:00. Every BA flight tomorrow was full at midnight.
type delayBook struct {
	s                      *Sim
	ba                     *host.Tenant
	by                     map[string]world.Flight
	day                    time.Time
	a, b, c, d, e, g, h, j string
}

func bookDelayed(ctx context.Context, t *testing.T) delayBook {
	t.Helper()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day, late := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	na := delayedWith(t, 1, 0.20, 1)
	nb := delayedWith(t, na+1, 0, 0.08)
	nc := delayedWith(t, nb+1, 0.08, 0.20)
	nd := delayedWith(t, nc+1, 0, 0.08)
	ne := delayedWith(t, nd+1, 0, 0.08)
	ng := delayedWith(t, ne+1, 0.08, 0.20)
	nh := delayedWith(t, ng+1, 0.08, 0.20)
	nj := delayedWith(t, nh+1, 0.08, 0.20)
	nf := nj + 1
	loc := func(n int) string { return fmt.Sprintf("PAX%03d", n) }
	recs := []*pnr.PNR{
		contact(t, preDay(na, "ALPHA", 2, day, "direct", late), "alpha@example.com", "+1 202 555 0101", false),
		contact(t, preDay(nb, "BRAVO", 2, day, "direct", late), "bravo@example.org", "", false),
		contact(t, preDay(nc, "CHARLIE", 1, day, "tmc", late), "", "+44 7700 900103", false),
		preDay(nd, "DELTA", 3, day, "ota", late),
		contact(t, preDay(ne, "ECHO", 2, day, "ota", late, by["BA0600"]), "", "+1 202 555 0105", false),
		contact(t, preDay(ng, "GOLF", 4, day, "direct", late), "golf@example.net", "", false),
		contact(t, preDay(nh, "HOTEL", 1, day, "agency", late), "", "", true),
		contact(t, preDay(nj, "JULIET", 4, day, "direct", late), "", "+1 202 555 0109", false),
		preDay(nf, "THEIRS", 1, day, "typeb", late),
	}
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
	// 20 fares for BA0100 and the 2 of E for BA0600.
	if got := s.Ledger.Total(); got != 330000 || !s.Ledger.Holds(loc(nb)) {
		t.Fatalf("the ledger has %d cents for 22 fares of 150 dollars, and holds B %v: want 330000 and true", got, s.Ledger.Holds(loc(nb)))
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
	if n := soldOn(ba, late, day); n != 20 {
		t.Fatalf("BA0100 has %d seats sold before its delay, want 20", n)
	}
	return delayBook{s: s, ba: ba, by: by, day: day, a: loc(na), b: loc(nb), c: loc(nc), d: loc(nd), e: loc(ne), g: loc(ng), h: loc(nh), j: loc(nj)}
}

// partiesOf is a delayed flight's list by the locator of each booking.
func partiesOf(d host.Delayed) map[string]host.DelayedParty {
	out := map[string]host.DelayedParty{}
	for _, m := range d.List {
		out[m.Locator] = m
	}
	return out
}

// couponsOf counts the coupons of a booking by their status.
func couponsOf(t *testing.T, tn *host.Tenant, locator string) (rec *pnr.PNR, by map[pnr.CouponStatus]int) {
	t.Helper()
	rec, err := tn.Store.GetPNR(context.Background(), locator)
	if err != nil {
		t.Fatal(err)
	}
	by = map[pnr.CouponStatus]int{}
	for _, tk := range rec.Tickets {
		for _, c := range tk.Coupons {
			by[c.Status]++
		}
	}
	return rec, by
}

// The passengers of a long delay answer. The book is delayBook's, at
// 06:00. BA announces that BA0100 leaves 200 minutes late: at 13:20, and
// it lands at 15:00. The flight is domestic in the United States, where an
// arrival 3 hours late or more is a significant delay (14 CFR 260.2).
//
// The new times go to the 6 contacts of the book: 6 notices for 15
// passengers. D has no contact and H refused: 4 passengers are not
// reached. The 6 parties that were told answer at once, in the order of
// their locators.
//
//   - A accepts.
//   - B asks for the money back: 2 seats of BA0100 go back on sale, and its
//     2 tickets are refunded.
//   - C asks for another flight, and takes 1 of the 3 seats of BA0102,
//     which lands at 13:40.
//   - E misses BA0600 at 12:40 when BA0100 lands at 15:00. It is not asked.
//   - G asks for another flight. BA0102 has 2 seats left for its 4, and it
//     goes over the hub on BA0200 and BA0302, which land at 13:20.
//   - J asks for another flight. BA0102 has 2 seats and BA0302 has none.
//     BA0202 and BA0304 have room and land at 20:00, which is later than
//     15:00. J keeps BA0100.
//
// So at 06:00 BA0100 has 20 - 2 - 1 - 4 = 13 seats sold, 2 passengers have
// the money back and 5 have another flight. A seat's share of the fares is
// 300,000 / 20 = 15,000 cents, and the refunds are 30,000.
//
// Then D and H come to the airport, each at the minute of the counter's
// draw. D asks for the money back, and H takes 1 of the 2 seats that
// BA0102 has left. 5 passengers have 75,000 cents back, 6 have another
// flight, and BA0100 has 9 seats sold: A, E, J and the booking held
// elsewhere. Each fare stays in the ledger.
func TestThePassengersOfALongDelayAnswer(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookDelayed(ctx, t)
	s, ba, day, late := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
		t.Fatal(err)
	}
	d := delayEnds(t, ba, late)
	if d.DepDelay != 200 || d.ArrDelay != 200 || d.Bookings != 8 || d.Seats != 19 || d.Elsewhere != 1 || d.Connecting != 2 || d.Told != 15 || d.ToAnswer != 4 || d.Refunded != 2 || d.Moved != 5 {
		t.Fatalf("at 06:00: %+v\nwant a delay of 200 minutes, 8 bookings of 19 seats and 1 elsewhere, 2 that connect, 15 told, 4 to answer, 2 with the money back and 5 with another flight", d)
	}
	if got, want := counts(d.Answers), "accepted=1 another flight=2 another flight: none, keeps the flight=1 refund=1"; got != want {
		t.Errorf("the answers at 06:00 are %q, want %q", got, want)
	}
	if got, want := counts(d.ByKind), "own connection=4 own flight=1"; got != want {
		t.Errorf("the ways at 06:00 are %q, want %q", got, want)
	}
	list := partiesOf(d)
	for loc, want := range map[string]host.DelayedParty{
		b.a: {Told: true, ToldAt: 360, Answer: host.AnswerAccepted},
		b.b: {Told: true, ToldAt: 360, Answer: host.AnswerRefund, Refunded: true},
		b.c: {Told: true, ToldAt: 360, Answer: host.AnswerAnother, Kind: kindOwn},
		b.d: {},
		b.e: {Told: true, ToldAt: 360, Connects: true},
		b.g: {Told: true, ToldAt: 360, Answer: host.AnswerAnother, Kind: kindConnection},
		b.h: {},
		b.j: {Told: true, ToldAt: 360, Answer: host.AnswerNoOther},
	} {
		m := list[loc]
		if m.Told != want.Told || m.ToldAt != want.ToldAt || m.Answer != want.Answer || m.Refunded != want.Refunded || m.Kind != want.Kind || m.Connects != want.Connects {
			t.Errorf("%s is %+v\nwant told %v at %d, answer %q, money back %v, kind %q, connects %v", loc, m, want.Told, want.ToldAt, want.Answer, want.Refunded, want.Kind, want.Connects)
		}
	}
	// D and H answer at the airport, at the minute of the counter's draw:
	// from 170 to 46 minutes before 10:00.
	atD, atH := list[b.d].AnswersAt, list[b.h].AnswersAt
	if want := ba.CounterMinute(b.d, "DELTA", "Y", late, day); atD != want || atD < 430 || atD > 554 {
		t.Errorf("D answers at minute %d, want the %d of the counter's draw, from 430 to 554", atD, want)
	}
	if want := ba.CounterMinute(b.h, "HOTEL", "Y", late, day); atH != want || atH < 430 || atH > 554 {
		t.Errorf("H answers at minute %d, want the %d of the counter's draw, from 430 to 554", atH, want)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		b.a: "BA0100/" + wire + " HK2",
		b.b: "",
		b.c: "BA0102/" + wire + " HK1",
		b.d: "BA0100/" + wire + " HK3",
		b.e: "BA0100/" + wire + " HK2 BA0600/" + wire + " HK2",
		b.g: "BA0200/" + wire + " HK4 BA0302/" + wire + " HK4",
		b.h: "BA0100/" + wire + " HK1",
		b.j: "BA0100/" + wire + " HK4",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("at 06:00 %s holds %q, want %q", loc, got, want)
		}
	}
	for n, want := range map[string]int{"BA0100": 13, "BA0102": 1, "BA0200": 4, "BA0302": 4, "BA0202": 0, "BA0304": 0, "BA0600": 2} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("at 06:00 %s has %d seats sold, want %d", n, got, want)
		}
	}
	// B has the money back on its tickets, and holds no flight. C has a
	// new ticket for BA0102 in exchange for the old one.
	recB, byB := couponsOf(t, ba, b.b)
	if recB.Status != pnr.StatusCancelled || byB[pnr.CouponOpen] != 0 || byB[pnr.CouponRefunded] != 2 {
		t.Errorf("the booking of B is %s with the coupons %v: want it cancelled, with 2 refunded and none open", recB.Status, byB)
	}
	why := ""
	evs, _ := ba.Store.Events(ctx, recB.ID)
	for _, ev := range evs {
		if ev.Type == "refund" {
			why = ev.Detail
		}
	}
	if !strings.Contains(why, "the flight is delayed") {
		t.Errorf("the refund of B has the reason %q, want that the flight is delayed", why)
	}
	if _, by := couponsOf(t, ba, b.c); by[pnr.CouponExchanged] != 1 || by[pnr.CouponOpen] != 1 || !list[b.c].Reissued {
		t.Errorf("C has the coupons %v, reissued %v: want 1 exchanged and 1 open on a new ticket", by, list[b.c].Reissued)
	}

	// What a seat reads, and the money at 06:00.
	v, ok := w.Reaccommodation("BA", "", "")
	view, _ := v.(reaccomView)
	dv := view.Delays
	if !ok || dv.Flights != 1 || dv.Passengers != 19 || dv.Connecting != 2 || dv.Told != 15 || dv.ToAnswer != 4 || dv.Refunded != 2 || dv.RefundAsked != 30000 || dv.Moved != 5 || len(dv.List) != 1 {
		t.Errorf("the view of the delays at 06:00: %+v\nwant 1 flight, 19 passengers, 2 that connect, 15 told, 4 to answer, 2 with 30000 cents back and 5 with another flight", dv)
	}
	n := view.Notices
	if counts(n.ByKind) != "moved=2 retimed=6" || n.Passengers != 20 || counts(n.NotReached) != "no contact=3 refused=1" {
		t.Errorf("the notices: by kind %q for %d passengers, not reached %q\nwant moved=2 retimed=6 for 20, and no contact=3 refused=1", counts(n.ByKind), n.Passengers, counts(n.NotReached))
	}
	if one, ok := w.Reaccommodation("BA", "BA0100", "XAA"); !ok || len(one.(host.Delayed).List) != 8 {
		t.Errorf("the list of the delayed flight for a seat: %+v, %v: want its 8 bookings", one, ok)
	}
	// The same through the world's own server, as a page and a model's
	// tool read it.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	var served struct {
		Delays struct {
			Flights     int            `json:"flights"`
			Passengers  int            `json:"passengers"`
			Connecting  int            `json:"connecting"`
			Told        int            `json:"told"`
			Answers     map[string]int `json:"answers"`
			ToAnswer    int            `json:"to_answer"`
			Refunded    int            `json:"refunded"`
			RefundAsked int64          `json:"refund_asked"`
			Moved       int            `json:"moved"`
			List        []struct {
				Flight   string `json:"flight"`
				DepDelay int    `json:"dep_delay"`
			} `json:"list"`
		} `json:"delays"`
	}
	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/reaccom", nil))
	if err := json.Unmarshal(page.Body.Bytes(), &served); err != nil {
		t.Fatal(err)
	}
	if sd := served.Delays; page.Code != http.StatusOK || sd.Flights != 1 || sd.Passengers != 19 || sd.Connecting != 2 || sd.Told != 15 || sd.ToAnswer != 4 || sd.Refunded != 2 || sd.RefundAsked != 30000 ||
		sd.Moved != 5 || sd.Answers["refund"] != 1 || len(sd.List) != 1 || sd.List[0].Flight != "BA0100" || sd.List[0].DepDelay != 200 {
		t.Errorf("the server has the delays as %d %+v\nwant what the seat's view has", page.Code, sd)
	}
	var one struct {
		List []struct {
			Locator  string `json:"locator"`
			Answer   string `json:"answer"`
			Connects bool   `json:"connects"`
		} `json:"list"`
	}
	page = httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/reaccom?flight=BA0100&board=XAA", nil))
	json.Unmarshal(page.Body.Bytes(), &one) //nolint:errcheck
	answered, connects := 0, 0
	for _, m := range one.List {
		if m.Answer != "" {
			answered++
		}
		if m.Connects {
			connects++
		}
	}
	if page.Code != http.StatusOK || len(one.List) != 8 || answered != 5 || connects != 1 {
		t.Errorf("the server has the delayed flight as %d with %d bookings, %d answers and %d that connect, want 200, 8, 5 and 1", page.Code, len(one.List), answered, connects)
	}
	// A window for a thing that must not come: a change of the total of the ledger when B has its money back.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != 330000 || !s.Ledger.Holds(b.b) {
		t.Errorf("the ledger has %d cents after B had its money back, and holds B %v: want the 330000 that it had, and true", got, s.Ledger.Holds(b.b))
	}
	if sc := w.scoreAt("BA", 360); sc.Costs["refunds"] != 30000 || sc.Costs[costOtherCarriers] != 0 {
		t.Errorf("the scorecard at 06:00 has refunds of %d and %d for seats on other carriers, want 30000 and 0", sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}

	// A minute before the first of D and H is at the airport, nobody
	// answers. When both are there, D has the money back and H has BA0102.
	ba.AtTheAirport(min(atD, atH) - 1)
	if d := delayEnds(t, ba, late); d.ToAnswer != 4 || d.Refunded != 2 {
		t.Errorf("a minute before the first party is at the airport: %d to answer and %d with the money back, want 4 and 2", d.ToAnswer, d.Refunded)
	}
	ba.AtTheAirport(max(atD, atH))
	d = delayEnds(t, ba, late)
	if d.ToAnswer != 0 || d.Refunded != 5 || d.Moved != 6 || counts(d.Answers) != "accepted=1 another flight=3 another flight: none, keeps the flight=1 refund=2" {
		t.Fatalf("when each party has been to the airport: %+v\nwant none to answer, 5 with the money back, 6 with another flight", d)
	}
	list = partiesOf(d)
	if m := list[b.d]; m.Told || m.Answer != host.AnswerRefund || !m.Refunded || m.AnswersAt != atD {
		t.Errorf("D is %+v, want not told, the money back, and the answer at minute %d", m, atD)
	}
	if m := list[b.h]; m.Told || m.Answer != host.AnswerAnother || m.Kind != kindOwn || m.AnswersAt != atH {
		t.Errorf("H is %+v, want not told, another flight of the carrier's own, and the answer at minute %d", m, atH)
	}
	for n, want := range map[string]int{"BA0100": 9, "BA0102": 2, "BA0200": 4, "BA0302": 4} {
		if got := soldOn(ba, b.by[n], day); got != want {
			t.Errorf("at the end %s has %d seats sold, want %d", n, got, want)
		}
	}
	if rec, by := couponsOf(t, ba, b.d); rec.Status != pnr.StatusCancelled || by[pnr.CouponOpen] != 0 || by[pnr.CouponRefunded] != 3 {
		t.Errorf("the booking of D is %s with the coupons %v: want it cancelled, with 3 refunded and none open", rec.Status, by)
	}
	// E keeps its 2 legs and its 4 open coupons: nobody asked it.
	if _, by := couponsOf(t, ba, b.e); by[pnr.CouponOpen] != 4 {
		t.Errorf("E has the coupons %v, want its 4 open", by)
	}
	// A window for a thing that must not come: a change of the total of the ledger.
	time.Sleep(300 * time.Millisecond)
	if got := s.Ledger.Total(); got != 330000 {
		t.Errorf("the ledger has %d cents at the end, want the 330000 that it had", got)
	}
	// A seat that came back is sold again for 15,000 cents. The refunds
	// are a share of the fares that the flight had when the delay was
	// announced: 300,000 * 5 / 20, and not 315,000 * 5 / 20 = 78,750.
	s.Ledger.Load(priced(preDay(900, "LATER", 1, day, "direct", late), 15000))
	if got := s.legRevenue(late); got != 315000 {
		t.Fatalf("BA0100 has fares of %d cents with the seat sold again, want 315000", got)
	}
	v, _ = w.Reaccommodation("BA", "", "")
	if dv := v.(reaccomView).Delays; dv.Refunded != 5 || dv.RefundAsked != 75000 || dv.ToAnswer != 0 || dv.Moved != 6 {
		t.Errorf("the view of the delays at the end: %+v\nwant 5 with 75000 cents back, none to answer and 6 with another flight", dv)
	}
	// The flight leaves at 13:20 with its fares as revenue, and the 5
	// fares are on the line of refunds.
	s.clock.Sync(time.Now(), 801, 0)
	sc := w.scoreAt("BA", 801)
	if sc.Costs["refunds"] != 75000 || sc.Costs[costOtherCarriers] != 0 || sc.Revenue < 315000 {
		t.Errorf("the scorecard at 13:21: refunds %d, seats on other carriers %d, revenue %d\nwant 75000, 0, and the 315000 of BA0100 in the revenue", sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Revenue)
	}
}

// A party of a long delay that the counter has accepted before it answers
// is taken off the flight, and then has its refund. The book is
// delayBook's, and BA0100 leaves 200 minutes late. At 06:00 the flight has
// 13 seats sold, and B has 30,000 cents back. D, a party of 3 with no
// contact, answers at the airport and asks for the money back.
//
//   - checked in: the counter accepts D before its minute. D is then
//     offloaded, its 3 coupons are refunded, its 3 seats are on sale again,
//     and the refunds are 5 seats of 15,000 cents: 75,000.
//   - another airport: D's coupons are under the control of another
//     carrier's airport. D cannot give the flight back. It has the answer
//     "refund: none, the passenger is on the flight", it holds its 3 seats,
//     and the refunds stay at 30,000 cents.
//
// H, a party of 1, asks for another flight at its own minute. When that
// minute is not after D's, H has left BA0100 too.
func TestAPartyOfALongDelayAtTheAirportAsksForTheMoneyBack(t *testing.T) {
	for _, c := range []struct {
		name     string
		refunded bool
	}{{"checked in", true}, {"another airport", false}} {
		t.Run(c.name, func(t *testing.T) {
			ctx, cancel := testContext(t)
			defer cancel()
			b := bookDelayed(ctx, t)
			s, ba, day, late := b.s, b.ba, b.day, b.by["BA0100"]
			w := seatWorld{s}
			if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
				t.Fatal(err)
			}
			list := partiesOf(delayEnds(t, ba, late))
			atD, atH := list[b.d].AnswersAt, list[b.h].AnswersAt
			if got := soldOn(ba, late, day); got != 13 {
				t.Fatalf("BA0100 has %d seats sold at 06:00, want 13", got)
			}
			key := dcs.Key{Flight: "BA0100", Date: strings.ToUpper(day.Format("02Jan")), Board: late.From}
			if c.refunded {
				// The airport has the name list, and the counter accepts D.
				if err := ba.SendPNL(ctx, late, day); err != nil {
					t.Fatal(err)
				}
				within(t, "the airport does not have the name list of BA0100 with D", func() bool {
					fl, err := ba.DCS.Flight(key)
					if err != nil || !fl.Complete {
						return false
					}
					n := 0
					for _, p := range fl.Passengers {
						if p.Locator == b.d {
							n++
						}
					}
					return n == 3
				})
				acc, err := ba.DCS.Accept(ctx, key, dcs.AcceptRequest{Locator: b.d, Surname: "DELTA"})
				if err != nil {
					t.Fatalf("check-in of D: %v", err)
				}
				ba.OnAccept(ctx, acc)
				if got := placeOn(t, ba, late, day, b.d); got != dcs.StatusAccepted {
					t.Fatalf("the airport has D as %s after check-in, want accepted", got)
				}
			} else {
				rec, err := ba.Store.GetPNR(ctx, b.d)
				if err != nil {
					t.Fatal(err)
				}
				for i := range rec.Tickets {
					for j := range rec.Tickets[i].Coupons {
						rec.Tickets[i].Coupons[j].Status = pnr.CouponAirport
					}
				}
				if err := ba.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
					t.Fatal(err)
				}
			}
			ba.AtTheAirport(atD)
			d := delayEnds(t, ba, late)
			m := partiesOf(d)[b.d]
			sold, hGone := 13, 0
			if atH <= atD {
				sold, hGone = 12, 1
			}
			wire := strings.ToUpper(day.Format("02Jan"))
			if c.refunded {
				if m.Answer != host.AnswerRefund || !m.Refunded || d.Refunded != 5 {
					t.Errorf("D is %+v and the flight has %d with the money back: want the answer refund, and 5", m, d.Refunded)
				}
				if got := placeOn(t, ba, late, day, b.d); got != dcs.StatusOffloaded {
					t.Errorf("the airport has D as %s after its refund, want offloaded", got)
				}
				if rec, by := couponsOf(t, ba, b.d); rec.Status != pnr.StatusCancelled || by[pnr.CouponRefunded] != 3 || by[pnr.CouponOpen] != 0 || by[pnr.CouponCheckedIn] != 0 {
					t.Errorf("the booking of D is %s with the coupons %v: want it cancelled, with 3 refunded", rec.Status, by)
				}
				if got := soldOn(ba, late, day); got != sold-3 {
					t.Errorf("BA0100 has %d seats sold, want %d", got, sold-3)
				}
				if got := w.scoreAt("BA", float64(atD)).Costs["refunds"]; got != 75000 {
					t.Errorf("the refunds are %d cents, want 75000", got)
				}
				return
			}
			if m.Answer != host.AnswerNoRefund || m.Refunded || d.Refunded != 2 || d.Moved != 5+hGone {
				t.Errorf("D is %+v and the flight has %d with the money back and %d moved: want the answer %q, 2 and %d", m, d.Refunded, d.Moved, host.AnswerNoRefund, 5+hGone)
			}
			if got, want := holds(t, ba, b.d), "BA0100/"+wire+" HK3"; got != want {
				t.Errorf("D holds %q, want %q", got, want)
			}
			if got := soldOn(ba, late, day); got != sold {
				t.Errorf("BA0100 has %d seats sold, want %d", got, sold)
			}
			if got := w.scoreAt("BA", float64(atD)).Costs["refunds"]; got != 30000 {
				t.Errorf("the refunds are %d cents, want the 30000 of B", got)
			}
		})
	}
}

// The fares of a delayed flight by what its passengers answered, worked by
// hand. The flight had fares of 300,000 cents and 20 seats when its delay
// was announced: 18 of the carrier's own book and 2 held elsewhere. A
// seat's share is 15,000 cents.
//
//   - 5 passengers have the money back: 75,000.
//   - A party of 2 flies on LH, which has a service charge of 6 per cent:
//     30,000 less 1,800 is 28,200.
//   - A party of 1 flies on QF at 9 per cent: 15,000 less 1,350 is 13,650.
//   - A party of 3 has the carrier's own flight, and costs nothing.
//   - A party of 2 asked for another carrier's flight, then for the money
//     back: it is among the 5, and no carrier is paid for it.
func TestTheFaresOfADelayedFlight(t *testing.T) {
	d := host.Delayed{Seats: 18, Elsewhere: 2, Refunded: 5, List: []host.DelayedParty{
		{Locator: "R1", Seats: 3, Answer: host.AnswerRefund, Refunded: true},
		{Locator: "R2", Seats: 2, Answer: host.AnswerRefund, Refunded: true, Kind: kindPartner, Carrier: "LH"},
		{Locator: "M1", Seats: 2, Answer: host.AnswerAnother, Kind: kindPartner, Carrier: "LH"},
		{Locator: "M2", Seats: 1, Answer: host.AnswerAnother, Kind: kindOther, Carrier: "QF"},
		{Locator: "M3", Seats: 3, Answer: host.AnswerAnother, Kind: kindOwn},
		{Locator: "A1", Seats: 7, Answer: host.AnswerAccepted},
	}}
	charge := func(flown string) int { return map[string]int{"LH": 600, "QF": 900}[flown] }
	if refunds, others := faresOfDelay(300000, d, charge); refunds != 75000 || others != 28200+13650 {
		t.Errorf("refunds %d and seats on other carriers %d, want 75000 and 41850", refunds, others)
	}
	if refunds, others := faresOfDelay(300000, host.Delayed{}, charge); refunds != 0 || others != 0 {
		t.Errorf("a flight with no seat has refunds %d and seats on other carriers %d", refunds, others)
	}
}

// A party that waits to answer a delay does not answer it when the flight
// is cancelled first. The cancellation has the party. P is 5 passengers on
// BA0100 with no contact, and its number for a delay says that it asks for
// the money back. BA0100 is 200 minutes late, and then BA cancels it. No
// other flight has 5 seats, so P is left on the cancelled flight and holds
// its seats. When P is at the airport it answers nothing for the delay:
// the delay has nobody with the money back, and the cancellation has the 5
// passengers left.
func TestAPartyOfADelayedFlightThatIsThenCancelled(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day, late := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	w := seatWorld{s}
	np := delayedWith(t, 1, 0, 0.08)
	rec := preDay(np, "PAPA", 5, day, "direct", late)
	s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), 1), 15000))
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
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
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
		t.Fatal(err)
	}
	if d := delayEnds(t, ba, late); d.ToAnswer != 5 {
		t.Fatalf("after the delay: %+v\nwant the 5 passengers to answer at the airport", d)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if r := passEnds(t, ba, late, 1); r.Left != 5 || r.Seats != 5 {
		t.Fatalf("after the cancellation: %+v\nwant the 5 passengers left", r)
	}
	ba.AtTheAirport(554)
	d := delayEnds(t, ba, late)
	if d.Refunded != 0 || d.ToAnswer != 0 || len(d.Answers) != 0 {
		t.Errorf("the delay of a flight that was then cancelled: %+v\nwant no answer and nobody with the money back", d)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, rec.RecordLocator), "BA0100/"+wire+" HK5"; got != want {
		t.Errorf("P holds %q, want %q", got, want)
	}
}

// A carrier that tells nobody has the same answers to a long delay, and
// has them later. The book and the delay are those of the test above. No
// notice goes out. At 06:00 nobody has answered: each of the 17 passengers
// who are asked holds the seat on BA0100, and E is not asked.
//
// When each party has been to the airport, the same 2 parties have the
// money back: B and D, 5 passengers and 75,000 cents. C, G, H and J asked
// for another flight, in the order of the minutes of the counter's draw,
// and each has one or keeps BA0100.
//
// A cancels its own booking at 06:30, before it comes to the airport. A
// party that no longer holds the flight is not asked: nobody accepted.
func TestTheAnswersToADelayAreTheSameWithNobodyTold(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookDelayed(ctx, t)
	s, ba, day, late := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	if res, err := w.Act(ctx, "BA", airline.Action{Kind: "tell", Policy: host.TellNobody}); err != nil || !strings.Contains(res, `"nobody"`) {
		t.Fatalf("the tell lever answered %q, %v: want the policy nobody", res, err)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
		t.Fatal(err)
	}
	d := delayEnds(t, ba, late)
	if d.Seats != 19 || d.Connecting != 2 || d.Told != 0 || d.ToAnswer != 17 || d.Refunded != 0 || d.Moved != 0 || len(d.Answers) != 0 {
		t.Fatalf("at 06:00 with nobody told: %+v\nwant 19 seats, 2 that connect, nobody told, 17 to answer and no answer", d)
	}
	if got := soldOn(ba, late, day); got != 20 {
		t.Errorf("at 06:00 BA0100 has %d seats sold, want the 20 that it had", got)
	}
	if n, _ := ba.Notices(); len(n.Sent) != 0 || n.Passengers != 0 {
		t.Errorf("a carrier that tells nobody sent %v for %d passengers", n.Sent, n.Passengers)
	}
	if sc := w.scoreAt("BA", 360); sc.Costs["refunds"] != 0 {
		t.Errorf("the scorecard at 06:00 has refunds of %d, want none", sc.Costs["refunds"])
	}
	if _, err := ba.Gateway.Cancel(ctx, b.a, gateway.CancelOptions{By: "passenger", Reason: "the passenger does not travel"}); err != nil {
		t.Fatal(err)
	}
	ba.AtTheAirport(554)
	d = delayEnds(t, ba, late)
	other := d.Answers[host.AnswerAnother] + d.Answers[host.AnswerNoOther]
	if d.ToAnswer != 0 || d.Refunded != 5 || d.Answers[host.AnswerRefund] != 2 || d.Answers[host.AnswerAccepted] != 0 || other != 4 {
		t.Fatalf("when each party has been to the airport: %+v\nwant none to answer, 5 with the money back in 2 bookings, none that accepted and 4 that asked for another flight", d)
	}
	list := partiesOf(d)
	for _, loc := range []string{b.b, b.d} {
		if m := list[loc]; !m.Refunded || m.Told {
			t.Errorf("%s is %+v, want the money back and not told", loc, m)
		}
	}
	if m := list[b.e]; !m.Connects || m.Answer != "" {
		t.Errorf("E is %+v, want it not asked", m)
	}
	v, _ := w.Reaccommodation("BA", "", "")
	if dv := v.(reaccomView).Delays; dv.Refunded != 5 || dv.RefundAsked != 75000 || dv.Told != 0 {
		t.Errorf("the view of the delays: %+v\nwant 5 with 75000 cents back and nobody told", dv)
	}
	if sc := w.scoreAt("BA", 554); sc.Costs["refunds"] != 75000 {
		t.Errorf("the scorecard has refunds of %d, want the same 75000 as with the passengers told", sc.Costs["refunds"])
	}
}

// The length of a delay from which a passenger answers, on a domestic
// flight of the United States: an arrival 180 minutes late (14 CFR 260.2).
// P is on BA0102 and Q on BA0200, each 1 passenger with a number, and the
// number of each for a delay says that it asks for the money back.
//
// BA0102 is 179 minutes late. Its passengers have the new times, and
// nobody answers: P holds the seat. BA0200 is 180 minutes late, and Q has
// the money back.
//
// R is on BA0304, which leaves at 18:20. Its number is between 0.20 and
// 0.25: R accepts a new time of today, and asks for the money back when the
// flight leaves on the next day. BA0304 is 340 minutes late and leaves at
// 24:00. R has the money back.
//
// S is on BA0098, which leaves at 08:00, and has no contact. At 07:15 each
// party of that flight is at the airport: the counter's draw is from 170
// to 46 minutes before the departure. BA0098 is then 180 minutes late, and
// S answers at once: it has the money back, and nobody waits.
//
// Q flies on from the hub on BA0304. It has the money back for BA0200 and
// keeps its seat on BA0304. A party answers 1 delay in a day, so Q is not
// asked about BA0304: that flight has 2 passengers, and 1 with the money
// back.
func TestTheLengthOfADelayThatAPassengerAnswers(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day := s.Tenants["BA"], s.BookingDate
	w := seatWorld{s}
	np := delayedWith(t, 1, 0, 0.08)
	nq := delayedWith(t, np+1, 0, 0.08)
	nr := delayedWith(t, nq+1, 0.20, 0.25)
	ns := delayedWith(t, nr+1, 0, 0.08)
	loc := func(n int) string { return fmt.Sprintf("PAX%03d", n) }
	recs := []*pnr.PNR{
		contact(t, preDay(np, "PAPA", 1, day, "direct", by["BA0102"]), "", "+1 202 555 0116", false),
		contact(t, preDay(nq, "QUEBEC", 1, day, "direct", by["BA0200"], by["BA0304"]), "", "+1 202 555 0117", false),
		contact(t, preDay(nr, "ROMEO", 1, day, "direct", by["BA0304"]), "", "+1 202 555 0118", false),
		preDay(ns, "SIERRA", 1, day, "ota", by["BA0098"]),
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
	for _, c := range []struct {
		flight  string
		minutes int
	}{{"BA0102", 179}, {"BA0200", 180}, {"BA0304", 340}} {
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: c.flight, Board: by[c.flight].From, Minutes: c.minutes}); err != nil {
			t.Fatal(err)
		}
	}
	if d, ok := ba.DelayOf(by["BA0102"]); ok {
		t.Errorf("BA0102 is 179 minutes late, and its passengers are asked: %+v", d)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, loc(np)), "BA0102/"+wire+" HK1"; got != want {
		t.Errorf("P holds %q, want %q", got, want)
	}
	for _, c := range []struct {
		flight, loc, holds string
		seats              int
	}{{"BA0200", loc(nq), "BA0304/" + wire + " HK1", 1}, {"BA0304", loc(nr), "", 2}} {
		d := delayEnds(t, ba, by[c.flight])
		if d.Seats != c.seats || d.Told != c.seats || d.Refunded != 1 || counts(d.Answers) != "refund=1" {
			t.Errorf("%s: %+v\nwant %d passengers told, and 1 with the money back", c.flight, d, c.seats)
		}
		if got := holds(t, ba, c.loc); got != c.holds {
			t.Errorf("%s holds %q after the money came back, want %q", c.loc, got, c.holds)
		}
	}
	if _, by := couponsOf(t, ba, loc(nq)); by[pnr.CouponRefunded] != 1 || by[pnr.CouponOpen] != 1 {
		t.Errorf("Q has the coupons %v, want 1 refunded for BA0200 and 1 open for BA0304", by)
	}
	s.clock.Sync(time.Now(), 435, 0)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0098", Board: "XAA", Minutes: 180}); err != nil {
		t.Fatal(err)
	}
	if d := delayEnds(t, ba, by["BA0098"]); d.Seats != 1 || d.Told != 0 || d.ToAnswer != 0 || d.Refunded != 1 {
		t.Errorf("BA0098 at 07:15: %+v\nwant its 1 passenger not told, at the airport, with the money back", d)
	}
	if got := len(ba.Delays(false)); got != 3 {
		t.Errorf("the day has %d flights with a long delay, want 3", got)
	}
	if n, _ := ba.Notices(); n.ByKind["retimed"] != 4 {
		t.Errorf("the notices of new times are %d, want 4: a passenger of a shorter delay is told too, and Q of each of its 2 flights", n.ByKind["retimed"])
	}
}

// Under Regulation 261 the length is a departure 5 hours late (Article
// 6(1)(iii)). The world of the routings is in Germany. P is on BA0102 and
// Q on BA0200, as in the test above. BA0102 is 299 minutes late, and
// nobody answers. BA0200 is 300 minutes late, and Q has the money back.
func TestTheLengthOfADelayUnderRegulation261(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "Germany")
	s.clock.Sync(time.Now(), 360, 0)
	ba, day := s.Tenants["BA"], s.BookingDate
	w := seatWorld{s}
	np := delayedWith(t, 1, 0, 0.08)
	nq := delayedWith(t, np+1, 0, 0.08)
	recs := []*pnr.PNR{
		contact(t, preDay(np, "PAPA", 1, day, "direct", by["BA0102"]), "", "+44 7700 900116", false),
		contact(t, preDay(nq, "QUEBEC", 1, day, "direct", by["BA0200"]), "", "+44 7700 900117", false),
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
	for _, c := range []struct {
		flight  string
		minutes int
	}{{"BA0102", 299}, {"BA0200", 300}} {
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: c.flight, Board: "XAA", Minutes: c.minutes}); err != nil {
			t.Fatal(err)
		}
	}
	if d, ok := ba.DelayOf(by["BA0102"]); ok {
		t.Errorf("BA0102 is 299 minutes late, and its passengers are asked: %+v", d)
	}
	if d := delayEnds(t, ba, by["BA0200"]); d.Seats != 1 || d.Refunded != 1 {
		t.Errorf("BA0200 is 300 minutes late: %+v\nwant its 1 passenger with the money back", d)
	}
}

// A party that asks for another flight than a delayed one goes to another
// carrier when the carrier's policy says so, and the carrier pays for the
// seat. The book and the delay are delayBook's, and BA's policy is any.
// LH0902 leaves at 10:10 and lands at 11:50, before 15:00.
//
// C takes BA0102 and G goes over the hub, as under the policy partners:
// the carrier's own flights are first. J finds no flight of BA's own that
// lands sooner, and takes 4 seats of LH0902. BA pays LH the share of J in
// the fares, 4 * 15,000 = 60,000 cents, less the service charge between 2
// carriers with no agreement, 9 per cent: 54,600 cents. B has its 30,000
// back.
func TestAPartyOfADelayedFlightGoesToAnotherCarrier(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookDelayed(ctx, t)
	s, ba, late := b.s, b.ba, b.by["BA0100"]
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Policy: host.ReaccomAny}); err != nil {
		t.Fatal(err)
	}
	if got := s.commerce.charge("BA", "LH"); got != 900 {
		t.Fatalf("the service charge between BA and LH is %d hundredths of a per cent, want 900", got)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: 200}); err != nil {
		t.Fatal(err)
	}
	d := delayEnds(t, ba, late)
	if got, want := counts(d.ByKind), "other airline=4 own connection=4 own flight=1"; got != want || d.Moved != 9 || d.Refunded != 2 {
		t.Fatalf("at 06:00 under the policy any: %+v\nwant the ways %q, 9 with another flight and 2 with the money back", d, want)
	}
	if m := partiesOf(d)[b.j]; m.Kind != kindOther || m.Carrier != "LH" || len(m.To) != 1 || !strings.HasPrefix(m.To[0], "LH0902 ") {
		t.Errorf("J is %+v, want it on LH0902", m)
	}
	until(func() bool {
		sc := w.scoreAt("BA", 360)
		return sc.Costs["refunds"] == 30000 && sc.Costs[costOtherCarriers] == 54600
	})
	if sc := w.scoreAt("BA", 360); sc.Costs["refunds"] != 30000 || sc.Costs[costOtherCarriers] != 54600 {
		t.Errorf("the scorecard has refunds of %d and %d for seats on other carriers, want 30000 and 54600", sc.Costs["refunds"], sc.Costs[costOtherCarriers])
	}
}

// The compensation of Regulation 261 for a cancelled flight follows the
// flights that each party is offered. The book is told's, with the
// airports in Germany, at 06:00. BA cancels BA0100, 500 km, for a cause of
// its own, and tells its passengers at once. BA0100 was to land at 11:40.
// Article 7(1)(a) is EUR 250: 27,000 cents, and half is 13,500.
//
//	A  2  BA0102, lands 13:40, 120 minutes late        half: 27,000
//	B  2  BA0200 and BA0302, land 13:20, 100 late      none
//	C  1  BA0102, 120 late                             half: 13,500
//	D  3  BA0202 and BA0304, land 20:00, 500 late      full: 81,000
//	E  4  no flight                                    full: 108,000
//	H  1  BA0200 and BA0302, 100 late                  none
//	   1  held by a distribution system: 180 late      full: 27,000
//
// That is 256,500 cents. B asks for the money back and C asks for another
// flight: each keeps the times of the flights that it was offered. The
// care is a meal of 1,500 cents for each passenger who was not told at
// home: D, H and the 1 held elsewhere, 7,500 cents. The line is 264,000.
// Before 25 December 2026 each of the 14 passengers was taken to land 3
// hours late: 378,000 and the same care.
//
// The line is the same when D and H have been to the airport.
func TestTheCompensationOfACancelledFlightByTheNewFlights(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	b := bookToldIn(ctx, t, "Germany", 0, 1)
	s, ba, dead := b.s, b.ba, b.by["BA0100"]
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passEnds(t, ba, dead, 1)
	r := atTheAirport(t, ba, dead, 0)
	list := byLocator(r)
	for loc, want := range map[string]int{b.a: 120, b.b: 100, b.c: 120, b.d: 500, b.e: 0, b.h: 100} {
		if m := list[loc]; m.Late != want || m.Early != 0 {
			t.Errorf("%s is %d minutes late and %d early, want %d and 0: %+v", loc, m.Late, m.Early, want, m)
		}
	}
	if list[b.e].Left == "" || !list[b.b].Refunded || list[b.c].Answer != host.AnswerAnother {
		t.Fatalf("E is %+v, B %+v and C %+v: want E left, B with the money back and C on another flight", list[b.e], list[b.b], list[b.c])
	}
	until(func() bool { return w.scoreAt("BA", 360).Costs["passenger rights"] == 264000 })
	if sc := w.scoreAt("BA", 360); sc.Costs["passenger rights"] != 264000 {
		t.Errorf("the scorecard owes the passengers %d cents at 06:00, want 264000", sc.Costs["passenger rights"])
	}
	atTheAirport(t, ba, dead, 554)
	if sc := w.scoreAt("BA", 554); sc.Costs["passenger rights"] != 264000 {
		t.Errorf("the scorecard owes the passengers %d cents when each party has been to the airport, want 264000", sc.Costs["passenger rights"])
	}
	// A flight of 2,000 km, worked by hand: Article 7(1)(b) is EUR 400,
	// 43,200 cents, and Article 7(2) gives half to a passenger who lands
	// no more than 3 hours late. The flight had 11 passengers, and 3 were
	// told at home.
	//
	//	2  left                              2 * 43,200 = 86,400
	//	1  180 minutes late                  half: 21,600
	//	1  181 minutes late                  43,200
	//	1  30 minutes sooner                 none
	//	1  61 minutes early, on time         half: 21,600
	//	3  500 minutes late, told at home    129,600, and no meal
	//	2  not in the list: 180 late         half: 43,200
	//
	// That is 345,600 cents. 8 passengers have a meal of 1,500: 12,000.
	long := dead
	long.KM = 2000
	parties := []host.Moved{{Seats: 2, Left: "no flight has room"}, {Seats: 1, Late: 180}, {Seats: 1, Late: 181}, {Seats: 1, Late: -30},
		{Seats: 1, Early: 61}, {Seats: 3, Late: 500, Home: true}}
	if got := s.owedCancelled(long, s.fate.Of(dead), 11, 3, parties); got != 357600 {
		t.Errorf("the passengers of a flight of 2,000 km are owed %d cents, want 357600", got)
	}
	// A seat reads the 2 numbers of each booking through the world's server.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	var one struct {
		List []struct {
			Locator string `json:"locator"`
			Late    int    `json:"late"`
		} `json:"list"`
	}
	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/reaccom?flight=BA0100&board=XAA", nil))
	json.Unmarshal(page.Body.Bytes(), &one) //nolint:errcheck
	late := map[string]int{}
	for _, m := range one.List {
		late[m.Locator] = m.Late
	}
	if page.Code != http.StatusOK || late[b.d] != 500 || late[b.a] != 120 {
		t.Errorf("the server has D %d and A %d minutes late, want 500 and 120", late[b.d], late[b.a])
	}
}

// A party that reaches the end of its trip on the flight that it held is
// not late. The world of the routings is in Germany at 06:00, and BA0104
// at 15:00 flies. K is 1 passenger from XAA to XCC: BA0100 at 10:00, and
// on from XBB on BA0602 at 21:40. BA0400 direct is full.
//
// BA cancels BA0100. K goes to XBB on BA0104, which lands at 16:40, and
// keeps BA0602: its trip ends when it was to end. Regulation 261 owes it
// no compensation, and the scorecard has its meal of 1,500 cents and no
// more. Read against the cancelled flight alone, BA0602 lands 660 minutes
// after BA0100, and K was owed 27,000 cents.
func TestAPartyThatKeepsItsFlightOnwardIsNotLate(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "Germany")
	s.clock.Sync(time.Now(), 360, 0)
	flies(s, by["BA0104"])
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	w := seatWorld{s}
	nk := paxWith(t, 1, 0.37, 1)
	recs := []*pnr.PNR{preDay(nk, "KILO", 1, day, "ota", dead, by["BA0602"]), preDay(nk+1, "FULL", 10, day, "direct", by["BA0400"])}
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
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
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	r := passEnds(t, ba, dead, 1)
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, recs[0].RecordLocator), "BA0602/"+wire+" HK1 BA0104/"+wire+" HK1"; got != want {
		t.Fatalf("K holds %q, want %q", got, want)
	}
	if m := byLocator(r)[recs[0].RecordLocator]; m.Late != 0 || m.Early != 0 || m.Kind != kindConnection {
		t.Errorf("K is %+v, want it over a connection of the carrier's own, 0 minutes late", m)
	}
	until(func() bool { return w.scoreAt("BA", 360).Costs["passenger rights"] == 1500 })
	if sc := w.scoreAt("BA", 360); sc.Costs["passenger rights"] != 1500 {
		t.Errorf("the scorecard owes the passengers %d cents, want the 1500 of the meal of K", sc.Costs["passenger rights"])
	}
}
