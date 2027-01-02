package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// desksIdle waits for the ground stories and the desks that run beside
// the day's loop.
func desksIdle(t *testing.T, s *Sim) {
	t.Helper()
	for wait := time.Now().Add(20 * time.Second); s.desksBusy.Load() > 0; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the desks did not come to rest")
		}
	}
}

// listedAt waits for departure control to have a flight open, and gives
// its counts of the passengers who have a booking.
//
// A passenger who comes to the airport with no booking is accepted there
// and has no locator. The airport draws such a passenger from the date,
// so a test that counts the passengers of a book leaves that passenger
// out. Until 1 January 2027 this count had each passenger: on 3 January
// the flight that was put back had 7 on its list, and 6 with a booking.
func listedAt(t *testing.T, tn *host.Tenant, f world.Flight, day time.Time) dcs.Counts {
	t.Helper()
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
		if fl, err := tn.DCS.Flight(key); err == nil && !fl.Cancelled {
			c := fl.Counts()
			for _, p := range fl.Passengers {
				if p.Locator != "" {
					continue
				}
				t.Logf("%s%s has a passenger with no booking, %s %s, who is %s: not counted", f.Carrier, f.Number, p.Surname, p.Given, p.Status)
				switch p.Status {
				case dcs.StatusListed:
					c.Listed--
				case dcs.StatusAccepted:
					c.Accepted--
				}
			}
			return c
		}
	}
	t.Fatalf("departure control never opened %s%s again", f.Carrier, f.Number)
	return dcs.Counts{}
}

// A cancelled flight is put back, and each thing that the cancellation
// did is undone. The book is the one of bookCancelledDay, with the
// airports in the United States: BA0100, XAA to XBB at 1000, has 13
// passengers who paid 15,000 cents each, 195,000 cents. BA0104 has 2 and
// is cancelled by the day's plan. The ledger has 225,000 cents.
//
// At 0900 BA cancels BA0100. The first pass moves 7 passengers: 3 to
// BA0102 and 4 over the hub. At the airport the 1 asks for another flight
// and goes over the hub too (bookCancelledDay). 5 are left, and a distribution system holds
// 1. The scorecard counts the 195,000 as revenue, refunds 78,750, and
// owes each of the 13 a meal of 1,500 cents: 19,500.
//
// The seat puts BA0100 back at 0900, an hour before it leaves.
//
//   - The plan flies it at 1000, and the world no longer has it as
//     announced. Every machine hears, with the minutes.
//   - Distribution hears the schedule message with RIN.
//   - The carrier has it for sale, and the airport has no cancellation.
//     The airport opens it again from a new name list, with the 6
//     passengers who are still on it.
//   - The 7 who were moved stay where they are, and the 6 fly on it: the
//     lever's answer has both counts. The task to move the 5 comes off
//     the carrier's queue.
//   - The board has 6 passengers for it, and says that it was put back.
//   - The fares are not revenue again until it leaves: revenue 0, and the
//     225,000 still to fly. Nobody has a fare back. The 7 who were moved
//     are still owed their meals: 10,500.
//
// At 1001 the flight has left: its 195,000 are revenue, once, and it has
// 6 passengers. At 1321 the plan's cancellation of BA0104 is counted:
// revenue is the ledger's 225,000, a quarter of BA0104's 30,000 is
// refunded, and the meals are 13,500. The day's loop then flies the hour
// to 1005: the counter closes, the gate boards, and the door counts no
// more than the 6.
func TestACancelledFlightIsPutBack(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	key := dayplan.Key(dead)
	var mu sync.Mutex
	var events []worldEvent
	s.onEvent = func(ev worldEvent) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}
	// The world's own server: the lever goes through the lobby's cache.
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
	w := seatWorld{s}
	if code, res := act(airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"}); code != http.StatusConflict || !strings.Contains(res, "BA0100 from XAA is scheduled and cannot reinstate") {
		t.Errorf("a flight that flies is put back: %d %q", code, res)
	}
	// The airport has the flight open, with its 13 passengers, when it is
	// cancelled: the cancellation closes that departure.
	if !listed(ctx, t, ba, dead, day) {
		t.Fatal("departure control never opened BA0100")
	}
	if code, res := act(airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); code != http.StatusOK {
		t.Fatalf("the cancellation: %d %s", code, res)
	}
	if r := passOver(t, ba, dead, 1); r.Moved != 7 || r.Left != 5 || r.Elsewhere != 1 {
		t.Fatalf("after the first pass: %+v\nwant 7 moved, 5 left and 1 held elsewhere", r)
	}
	sc := w.scoreAt("BA", 540)
	if sc.Cancelled != 1 || sc.Revenue != 195000 || sc.Costs["refunds"] != 78750 || sc.Costs["passenger rights"] != 19500 {
		t.Fatalf("with the flight cancelled: %d cancelled, revenue %d, refunds %d, rights %d\nwant 1, 195000, 78750 and 19500",
			sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs["passenger rights"])
	}
	if got := forSale(t, ba, dead, day); got != avail.Closed {
		t.Fatalf("the cancelled flight is %v for sale, want closed", got)
	}

	// 2 other tasks are on the carrier's queue for the booking of the 5:
	// one of another kind for the same segment, and a cancellation's for
	// another segment. Neither is the task of this flight's cancellation.
	five, err := ba.Store.GetPNR(ctx, "PAX003")
	if err != nil {
		t.Fatal(err)
	}
	tasks := &queue.Manager{Store: ba.Store}
	for _, it := range []*store.QueueItem{
		{Queue: store.QueueScheduleChange, PNRID: five.ID, Locator: "PAX003", Code: "schedule_tim", Reason: "another kind", SegmentRef: 1},
		{Queue: store.QueueScheduleChange, PNRID: five.ID, Locator: "PAX003", Code: "schedule_cnl", Reason: "another segment", SegmentRef: 2},
	} {
		if _, err := tasks.Place(ctx, it); err != nil {
			t.Fatal(err)
		}
	}
	code, res := act(airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"})
	if code != http.StatusOK {
		t.Fatalf("the reinstatement: %d %s", code, res)
	}
	for _, want := range []string{"reinstated: BA100 XAA-XBB leaves 1000 with ", "ASM RIN to distribution",
		"6 passengers are still on it and fly on it: 5 of our own book, and 1 whose bookings a distribution system holds",
		"7 of our own book were moved to other flights and stay there"} {
		if !strings.Contains(res, want) {
			t.Errorf("the lever's answer is %q\nwant it to say %q", res, want)
		}
	}
	// The plan, and what the world has announced.
	if a := s.fate.Of(dead); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("the plan has BA0100 as %+v, want it to fly on time", a)
	}
	if s.heard(dead) || s.notFlying(dead) {
		t.Error("the world still has the cancellation of BA0100 as announced")
	}
	// Every machine.
	told := false
	for wait := time.Now().Add(5 * time.Second); !told && time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		for _, ev := range events {
			told = told || (ev.Kind == evReinstate && ev.Carrier == "BA" && ev.Number == "0100" && ev.From == "XAA" && ev.Pos == 540 && string(ev.Body) == `{"minutes":0}`)
		}
		mu.Unlock()
	}
	if !told {
		t.Errorf("the other machines were not told of the reinstatement: %+v", events)
	}
	// Distribution.
	heard := false
	for wait := time.Now().Add(15 * time.Second); !heard && time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
		msgs, _ := s.GDSStore.ListMessages(ctx, store.MessageFilter{Limit: 10000})
		for _, m := range msgs {
			if m.Direction == store.Inbound && strings.HasPrefix(m.Kind, "ASM") {
				if full, err := s.GDSStore.GetMessage(ctx, m.ID); err == nil && strings.Contains(string(full.Raw), "RIN") && strings.Contains(string(full.Raw), "BA0100") {
					heard = true
				}
			}
		}
	}
	if !heard {
		t.Error("distribution never heard the schedule message with RIN for BA0100")
	}
	// The carrier's inventory and the airport.
	if got := forSale(t, ba, dead, day); got != avail.Open {
		t.Errorf("the flight that was put back is %v for sale, want open", got)
	}
	if ba.Cancelled(dead, day) {
		t.Error("the airport still has BA0100 as cancelled")
	}
	if c := listedAt(t, ba, dead, day); c.Listed+c.Accepted != 6 {
		t.Errorf("the airport has %d passengers on its new list for BA0100, want the 6 who are still on it", c.Listed+c.Accepted)
	}
	// The passengers.
	if got := holds(t, ba, "PAX003"); got != "BA0100/"+strings.ToUpper(day.Format("02Jan"))+" HK5" {
		t.Errorf("the 5 who were left hold %q, want their seats on BA0100", got)
	}
	// The 1 was moved to BA0102, and asked at the airport for another
	// flight (bookCancelledDay): it is over the hub, and stays there.
	if got := holds(t, ba, "PAX004"); !strings.HasPrefix(got, "BA0202/") || !strings.Contains(got, " BA0304/") {
		t.Errorf("the 1 who was moved holds %q, want the seats on BA0202 and BA0304", got)
	}
	if inv := soldOn(ba, dead, day); inv != 6 {
		t.Errorf("BA0100 has %d seats sold, want 6", inv)
	}
	items, _ := ba.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, IncludeWorked: true})
	worked, others := false, 0
	for _, it := range items {
		switch {
		case it.Locator != "PAX003":
		case it.Reason == "another kind" || it.Reason == "another segment":
			if it.Pending() {
				others++
			}
		default:
			worked = !it.Pending() && it.Note == "the flight is reinstated"
		}
	}
	if !worked || others != 2 {
		t.Errorf("the task to move the 5 is worked %v, and %d of the 2 other tasks of the booking are still open\nwant the task worked and the 2 others open: %+v", worked, others, items)
	}
	if r, ok := ba.ReaccommodationOf(dead); !ok || !r.Reinstated || r.Staying != 6 || r.Moved != 7 || r.Left != 0 || len(r.List) != 3 {
		t.Errorf("the carrier's record of the flight is %+v\nwant it put back, with 6 who stay, 7 moved in 3 bookings and nobody left", r)
	}
	if v, ok := w.Reaccommodation("BA", "", ""); !ok || v.(reaccomView).Reinstated != 1 || v.(reaccomView).Cancelled != 0 || v.(reaccomView).Moved != 7 || v.(reaccomView).Seats != 7 {
		t.Errorf("the seat's view of the day is %+v\nwant 1 flight put back, none cancelled, and the 7 who were moved", v)
	}
	if code, res := act(airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); code != http.StatusConflict || !strings.Contains(res, "is not cancelled") {
		t.Errorf("the passengers of a flight that flies are moved again: %d %q", code, res)
	}
	// The board.
	for _, f := range w.Flights("BA") {
		if f.Flight != "BA0100" {
			continue
		}
		if f.Status != "open" || f.Booked != 6 || f.Cancelled != "" || f.Reinstated != "cancelled and put back at 0900: 6 passengers stayed on it, 7 were moved and stay on their new flights" {
			t.Errorf("the board has BA0100 as %+v\nwant it open with 6 passengers, and put back at 0900", f)
		}
	}
	// The money.
	sc = w.scoreAt("BA", 540)
	if sc.Cancelled != 0 || sc.Revenue != 0 || sc.Unflown != 225000 || sc.Costs["refunds"] != 0 || sc.Costs[costOtherCarriers] != 0 || sc.Costs["passenger rights"] != 10500 {
		t.Errorf("with the flight put back: %d cancelled, revenue %d, still to fly %d, refunds %d, other carriers %d, rights %d\nwant 0, 0, 225000, 0, 0 and 10500",
			sc.Cancelled, sc.Revenue, sc.Unflown, sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Costs["passenger rights"])
	}
	sc = w.scoreAt("BA", 601)
	if sc.Revenue != 195000 || sc.Unflown != 30000 || sc.Passengers != 6 || sc.Costs["refunds"] != 0 {
		t.Errorf("at 1001: revenue %d, still to fly %d, %d passengers, refunds %d\nwant 195000, 30000, 6 and 0", sc.Revenue, sc.Unflown, sc.Passengers, sc.Costs["refunds"])
	}
	sc = w.scoreAt("BA", 801)
	if sc.Cancelled != 1 || sc.Revenue != s.Ledger.Total() || sc.Revenue != 225000 || sc.Costs["refunds"] != 7500 || sc.Costs["passenger rights"] != 13500 {
		t.Errorf("at 1321: %d cancelled, revenue %d, refunds %d, rights %d\nwant 1, the ledger's 225000, 7500 and 13500",
			sc.Cancelled, sc.Revenue, sc.Costs["refunds"], sc.Costs["passenger rights"])
	}
	// The tape.
	said := false
	for _, ev := range s.Airline.Tape("BA") {
		said = said || ev.Text == "BA100 XAA-XBB reinstated: it leaves 1000"
	}
	if !said {
		t.Error("the carrier's tape has no line for the reinstatement")
	}
	// The hour to 1005.
	desksIdle(t, s)
	sky := s.aloftAt(day, 540)
	s.clock.Sync(time.Now(), 605, 0)
	s.flyFlights(ctx, day, 540, 605, sky)
	desksIdle(t, s)
	if sky.air[key] == nil {
		t.Fatal("BA0100 did not leave at 1000")
	}
	n, ok := ba.Carried(dead, day)
	if !ok || n > 6 {
		t.Errorf("the door of BA0100 counted %d passengers (%v), want a count of no more than the 6", n, ok)
	}
	if sc = w.scoreAt("BA", 605); sc.Passengers != n {
		t.Errorf("at 1005 the scorecard has %d passengers, want the door's %d", sc.Passengers, n)
	}
}

// The passengers whom another carrier now flies stay there, and the
// carrier pays for them. The book is the one of bookCancelledDay. BA
// cancels BA0100, and its first pass moves 7 and leaves 5. The seat allows
// any carrier, and LH takes the 5: BA pays LH 68,250 cents, and a quarter
// of the fare of the 1 whom a distribution system holds is refunded,
// 3,750.
//
// The seat puts BA0100 back. The 1 flies on it, and the 12 stay where
// they are. Nobody has a fare back, and BA still pays LH the 68,250.
//
// The seat cancels BA0100 a second time. The carrier's record has the 12
// who were moved, and the flight costs what it did before it was put
// back: 3,750 refunded and 68,250 to LH, counted once.
func TestAFlightThatIsPutBackPaysForThePassengersOnOtherCarriers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, ba, dead, 1)
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "any"}); err != nil {
		t.Fatal(err)
	}
	if r := passOver(t, ba, dead, 2); r.Moved != 12 || r.Left != 0 || r.ByKind[kindOther] != 5 {
		t.Fatalf("after any carrier was allowed: %+v\nwant 12 moved, 5 of them on another airline", r)
	}
	costs := func(when string, cancelled int, refunds, others int64) {
		t.Helper()
		sc := w.scoreAt("BA", 540)
		if sc.Cancelled != cancelled || sc.Costs["refunds"] != refunds || sc.Costs[costOtherCarriers] != others {
			t.Errorf("%s: %d cancelled, refunds %d, other carriers %d\nwant %d, %d and %d", when, sc.Cancelled, sc.Costs["refunds"], sc.Costs[costOtherCarriers], cancelled, refunds, others)
		}
	}
	costs("cancelled", 1, 3750, 68250)
	res, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"1 passengers are still on it and fly on it: 0 of our own book, and 1 whose bookings a distribution system holds", "12 of our own book were moved to other flights and stay there"} {
		if !strings.Contains(res, want) {
			t.Errorf("the lever's answer is %q\nwant it to say %q", res, want)
		}
	}
	costs("put back", 0, 0, 68250)
	if got := holds(t, ba, "PAX003"); !strings.HasPrefix(got, "LH0902/") {
		t.Errorf("the 5 whom LH flies hold %q, want their seats on LH0902", got)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	if r := passOver(t, ba, dead, 3); r.Reinstated || r.Moved != 12 || r.Left != 0 {
		t.Fatalf("cancelled a second time: %+v\nwant a cancelled flight with the 12 who were moved", r)
	}
	costs("cancelled a second time", 1, 3750, 68250)
	if !ba.Cancelled(dead, day) || !s.heard(dead) || forSale(t, ba, dead, day) != avail.Closed {
		t.Error("the second cancellation was not announced: the airport, the world or the inventory does not have it")
	}

	// A cancellation and a reinstatement of 1 flight do not run together.
	// The plan cancels BA0102, and the test holds the flight's lock. The
	// announcement waits, and so does the lever. When the lock is free
	// both run, in either order, and the flight flies: the plan, the
	// world and the airport agree.
	f := by["BA0102"]
	lock := s.oneAtATime(f)
	lock.Lock()
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	done := make(chan string, 2)
	go func() {
		s.announceCancellation(ctx, ba, f, day, "cancelled by operations")
		done <- "announced"
	}()
	go func() {
		s.reinstate(ctx, ba, f, day, 0) //nolint:errcheck
		done <- "reinstated"
	}()
	select {
	case what := <-done:
		t.Errorf("%s while another had the flight's lock", what)
	case <-time.After(300 * time.Millisecond):
	}
	if s.heard(f) || !s.fate.Of(f).Cancelled {
		t.Error("the flight changed while another had its lock")
	}
	lock.Unlock()
	for i := 0; i < 2; i++ {
		select {
		case <-done:
		case <-time.After(20 * time.Second):
			t.Fatal("the announcement or the lever did not end")
		}
	}
	if s.fate.Of(f).Cancelled || s.heard(f) || ba.Cancelled(f, day) {
		t.Errorf("BA0102 after its cancellation and its reinstatement: the plan has it cancelled %v, the world heard %v, the airport has it cancelled %v\nwant it to fly", s.fate.Of(f).Cancelled, s.heard(f), ba.Cancelled(f, day))
	}
}

// A flight that is put back has its ground timetable from its new time,
// and the hour at which the cancelled flight would have landed no longer
// lets it go. BA0100 leaves at 1000 and lands at 1140. BA cancels it at
// 0900, and the day's loop flies to 1010: the flight's time has passed.
//
// At 1010 the seat puts it back with 100 minutes. It leaves at 1140, 90
// minutes from then. The steps of the timetable up to 90 minutes before a
// departure run at once: the name list, and the waves of the counter at
// 150, 120 and 90 minutes. The others come at their times before 1140:
// the counter closes at 1055, and the door at 1130.
//
// At 1120 the door has not closed and the flight has not left. At 1145
// it has left, and the door counted its passengers. 1140 is also the hour
// at which the cancelled flight would have landed. The airport does not
// let the departure go then: it is the departure of the flight in the
// air.
func TestAFlightThatIsPutBackHasItsGroundTimetableFromItsNewTime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	key := dayplan.Key(dead)
	w := seatWorld{s}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	passOver(t, ba, dead, 1)
	var mu sync.Mutex
	var bodies []string
	s.onEvent = func(ev worldEvent) {
		mu.Lock()
		if ev.Kind == evReinstate {
			bodies = append(bodies, string(ev.Body))
		}
		mu.Unlock()
	}
	sky := s.aloftAt(day, 540)
	fly := func(from, to int) {
		t.Helper()
		desksIdle(t, s)
		s.clock.Sync(time.Now(), float64(to), 0)
		s.flyFlights(ctx, day, from, to, sky)
		desksIdle(t, s)
	}
	fly(540, 610)
	if sky.gone[key] == nil || sky.gone[key].due != 700 {
		t.Fatalf("the loop has the cancelled BA0100 as %+v, want it let go at 1140", sky.gone[key])
	}
	res, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA", Minutes: 100})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "leaves 1140 with ") || !strings.Contains(res, "(+100)") {
		t.Errorf("the lever's answer is %q, want the flight to leave at 1140, 100 minutes late", res)
	}
	if c := listedAt(t, ba, dead, day); c.Listed+c.Accepted != 6 {
		t.Errorf("the airport has %d passengers on the new list, want 6", c.Listed+c.Accepted)
	}
	// The other machines have the minutes.
	for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
		mu.Lock()
		n := len(bodies)
		mu.Unlock()
		if n > 0 {
			break
		}
	}
	mu.Lock()
	if len(bodies) != 1 || bodies[0] != `{"minutes":100}` {
		t.Errorf("the other machines were told %q, want 1 reinstatement with 100 minutes", bodies)
	}
	mu.Unlock()
	// The delay is long enough to tell distribution of.
	if _, retimed, _, _ := ba.DayNotes(dead, day); !strings.Contains(retimed, "ETD 1140 (+100)") {
		t.Errorf("distribution was told %q of the new time, want an ASM TIM for 1140", retimed)
	}
	dkey := dcs.Key{Flight: "BA0100", Date: strings.ToUpper(day.Format("02Jan")), Board: "XAA"}
	fly(610, 680)
	if _, ok := ba.Carried(dead, day); ok || sky.air[key] != nil {
		t.Error("at 1120 the door of BA0100 has closed or the flight has left: its timetable is the schedule's")
	}
	if fl, err := ba.DCS.Flight(dkey); err != nil || fl.State != dcs.StateCheckInClosed {
		t.Errorf("at 1120 the airport has BA0100 as %+v (%v), want its counter closed and its door open", fl, err)
	}
	fly(680, 705)
	if sky.air[key] == nil {
		t.Fatal("BA0100 did not leave at 1140")
	}
	if n, ok := ba.Carried(dead, day); !ok || n > 6 {
		t.Errorf("the door of BA0100 counted %d passengers (%v), want a count of no more than the 6", n, ok)
	}
	if _, err := ba.DCS.Flight(dkey); err != nil {
		t.Errorf("at 1145 the airport has let the departure of BA0100 go (%v): the flight is in the air", err)
	}
	if sky.gone[key] != nil {
		t.Error("the loop still has BA0100 as a cancelled flight to let go")
	}
}

// The steps of the ground timetable that run when a flight is put back
// are those whose time has come, without the steps that ask a desk. The
// flight leaves at 1000.
//
// Put back at 0900 with no delay, it has 60 minutes: the name list, the
// push of the records, the crew desk, the 3 waves of the counter at 150,
// 120 and 90 minutes, and the flight plan, the amended list and the wave
// at 60 minutes. The retime at 125 minutes, the aircraft's fault at 110
// and the wait for connections at 75 are not run.
//
// Put back at 0900 with 30 minutes, it leaves at 1030 and has 90 minutes:
// the steps to the wave at 90 minutes. Put back at 0915 with no delay it
// has 45 minutes, and the counter's last wave and its close run too.
func TestTheStepsThatRunWhenAFlightIsPutBack(t *testing.T) {
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	names := func(r *reinstatement) string {
		var out []string
		for _, g := range r.passed(f) {
			out = append(out, g.what)
		}
		return strings.Join(out, ", ")
	}
	for _, c := range []struct {
		at, later int
		want      string
	}{
		{540, 0, "pnl, pnr push, crew, check-in, check-in, check-in, flight plan, adl, check-in"},
		{540, 30, "pnl, pnr push, crew, check-in, check-in, check-in"},
		{555, 0, "pnl, pnr push, crew, check-in, check-in, check-in, flight plan, adl, check-in, check-in, close check-in"},
		{539, 0, "pnl, pnr push, crew, check-in, check-in, check-in"},
	} {
		if got := names(&reinstatement{at: c.at, later: c.later}); got != c.want {
			t.Errorf("put back at minute %d with %d minutes of delay, the steps are\n  %s\nwant\n  %s", c.at, c.later, got, c.want)
		}
	}
	for name := range deskEvents {
		found := false
		for _, g := range groundEvents {
			found = found || g.what == name
		}
		if !found {
			t.Errorf("the ground timetable has no step %q", name)
		}
	}
}

// planSim is a world with no machine behind it, for what the lever says
// when it does not put a flight back: the line of 5 legs of 1 aircraft.
//
//	UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 0950-1200, UA3 ORD-LAX 1300-1700,
//	UA4 LAX-ORD 1800-2200, UA5 ORD-BOS 2300-0100
func planSim(t *testing.T, at float64, change func(m *world.Manifest)) (*Sim, []world.Flight) {
	t.Helper()
	leg := func(n, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 180, Equipment: "738", Tail: "N1"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60), leg("0002", "BOS", "ORD", 9*60+50, 12*60), leg("0003", "ORD", "LAX", 13*60, 17*60),
		leg("0004", "LAX", "ORD", 18*60, 22*60), leg("0005", "ORD", "BOS", 23*60, 25*60),
	}}
	if change != nil {
		change(m)
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{Manifest: m, BookingDate: day, clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Flights: map[string][]world.Flight{"UA": m.Flights}, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, func(world.Flight, time.Time) (int, int) { return 0, 0 }, dayplan.Options{Calm: true, NoAirports: true})}
	s.clock.Sync(time.Now(), at, 0)
	return s, m.Flights
}

// The lever says why it does not put a flight back, and then nothing is
// announced. The line is the one of planSim, at 0600.
//
// A seat cancelled UA1, and the world heard. Its aircraft stays at
// Chicago, and UA2 from Boston has none: the world heard of that too. The
// seat asks for UA2 alone. The aircraft is still at Chicago, the plan
// cancels UA2 again, and the world still has its cancellation.
//
// At 0616 UA1, which leaves at 0700, is 44 minutes away: it is not put
// back with no minutes, and the lever says that 1 minute is enough. A
// flight is not put back with less than 0 minutes, to or from a closed
// airport, or for a carrier on its own node. A flight that the record of
// a recorded day cancelled is not put back.
func TestTheLeverSaysWhyAFlightIsNotPutBack(t *testing.T) {
	ctx := context.Background()
	s, fl := planSim(t, 360, nil)
	for _, f := range fl[:2] {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		s.announced.Store(dayplan.Key(f), true)
	}
	s.fate.Replan(s.Manifest, "UA", "N1", 360)
	refused := func(f world.Flight, minutes int, want string) {
		t.Helper()
		res, err := s.reinstate(ctx, nil, f, s.BookingDate, minutes)
		if err == nil || err.Error() != want {
			t.Errorf("the lever answers %q and %v\nwant the refusal %q", res, err, want)
		}
		if !s.fate.Of(f).Cancelled || !s.heard(f) {
			t.Errorf("after the refusal the plan has %s cancelled %v and the world heard %v, want both", flightName(f), s.fate.Of(f).Cancelled, s.heard(f))
		}
	}
	refused(fl[1], 0, "UA2 BOS-ORD is not reinstated: no aircraft: N1 is at ORD. Nothing is announced")
	refused(fl[0], -5, "a flight is not put back earlier than its schedule: the minutes are 0 or more")
	s.clock.Sync(time.Now(), 376, 0)
	refused(fl[0], 0, "UA1 ORD-BOS is not reinstated: it would leave at 0700, less than 45 minutes from now. Give it minutes: with 1 it leaves 45 minutes from now")
	s.closed = map[string]bool{"BOS": true}
	refused(fl[0], 1, "UA1 ORD-BOS is not reinstated: its airport is closed")
	s.closed = nil
	s.external = map[string]bool{"UA": true}
	refused(fl[0], 1, "UA runs on its own node, which announces its own flights")
	s.external = nil

	s, fl = planSim(t, 300, func(m *world.Manifest) {
		m.Replay = &world.Replay{Source: "bts"}
		for i := range m.Flights {
			m.Flights[i].Actual = &world.Actual{}
		}
		m.Flights[0].Actual = &world.Actual{Cancelled: true, CancelCode: "A"}
	})
	if _, err := s.reinstate(ctx, nil, fl[0], s.BookingDate, 0); err == nil || err.Error() != "UA1 ORD-BOS is not reinstated: the record of the day cancelled it, and it did not fly" {
		t.Errorf("a flight that the record cancelled: %v", err)
	}
	if !s.fate.Of(fl[0]).Cancelled {
		t.Error("the record's cancellation does not stand")
	}
}

// A cancellation that the world has not heard is taken back with no
// message. The plan cancels UA3 for its own reason, and nobody was told.
// The seat puts it back at 0600: the plan flies it, and the answer says
// that no message goes out. The lever needs no tenant for it.
func TestAFlightThatNobodyHeardOfIsPutBackWithNoMessage(t *testing.T) {
	s, fl := planSim(t, 360, nil)
	s.fate.Update(fl[2], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.nightTold.Store(dayplan.Key(fl[2]), true)
	s.gateTold.Store(dayplan.Key(fl[2]), true)
	s.askedAircraft.Store(dayplan.Key(fl[2]), true)
	s.waits.Store(dayplan.Key(fl[2]), &flightWait{carrier: "UA", minutes: 10})
	res, err := s.reinstate(context.Background(), nil, fl[2], s.BookingDate, 20)
	if err != nil {
		t.Fatal(err)
	}
	if want := "reinstated: UA3 ORD-LAX leaves 1320 with N1 (+20). The world had not heard of the cancellation, and no message goes out"; res != want {
		t.Errorf("the lever answers %q\nwant %q", res, want)
	}
	if a := s.fate.Of(fl[2]); a.Cancelled || a.DepDelay != 20 {
		t.Errorf("the plan has UA3 as %+v, want it to fly 20 minutes late", a)
	}
	if s.reinstatedOf(fl[2]) != nil {
		t.Error("the world keeps a record for a flight whose cancellation nobody heard: its ground timetable never stopped")
	}
	// The desks decide about the flight afresh, and its wait is of the
	// time that it had.
	_, told := s.nightTold.Load(dayplan.Key(fl[2]))
	_, asked := s.askedAircraft.Load(dayplan.Key(fl[2]))
	_, waits := s.waits.Load(dayplan.Key(fl[2]))
	if told || asked || waits {
		t.Errorf("the desks still have the flight as told of the night %v, asked about its aircraft %v, and waiting %v", told, asked, waits)
	}
	if _, gate := s.gateTold.Load(dayplan.Key(fl[2])); gate {
		t.Errorf("the desk still has the flight as told of its wait for a gate")
	}
}

// Another machine's reinstatement is done on this machine's copy of the
// day. The plan has UA2 cancelled, and the world heard. The event says
// that it was put back at 0600 with 30 minutes: this machine's plan flies
// it 30 minutes late, and has the record that keeps a distribution system
// from moving its passengers.
func TestAnotherMachinesReinstatementIsDoneHere(t *testing.T) {
	s, fl := planSim(t, 360, nil)
	f := fl[1]
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.fate.Release(s.Manifest, f, 350)
	s.applyEvent(context.Background(), worldEvent{ID: "1", Kind: evReinstate, Carrier: "UA", Number: "0002", From: "BOS", Pos: 360, Body: json.RawMessage(`{"minutes":30}`)})
	if a := s.fate.Of(f); a.Cancelled || a.DepDelay != 30 {
		t.Errorf("the plan has UA2 as %+v, want it to fly 30 minutes late", a)
	}
	if re := s.reinstatedOf(f); re == nil || re.at != 360 || re.later != 30 {
		t.Errorf("this machine's record of the reinstatement is %+v, want one of 0600 with 30 minutes", re)
	}
	// An event for a flight that this machine's plan flies changes nothing.
	s.applyEvent(context.Background(), worldEvent{ID: "2", Kind: evReinstate, Carrier: "UA", Number: "0003", From: "ORD", Pos: 360})
	if a := s.fate.Of(fl[2]); a.Cancelled || a.DepDelay != 0 || s.reinstatedOf(fl[2]) != nil {
		t.Errorf("UA3 was not cancelled, and the event changed it: %+v", a)
	}
}

// A distribution system does not move a passenger off a flight that was
// put back. The world is the one of the routings, where the plan has
// BA0100 cancelled: the passenger of a booking that a distribution system
// holds has ways to go. BA0100 is put back, and the passenger has none:
// the engine leaves the booking where it is. Cancelled a second time, the
// flight's passengers have their ways again.
func TestADistributionSystemLeavesThePassengersOfAFlightThatWasPutBack(t *testing.T) {
	s, _, by := rerouteWorld(t)
	s.clock.Sync(time.Now(), 540, 0)
	dead := by["BA0100"]
	trip := irops.Trip{Board: "XAA", Off: "XBB", Dead: heldSegment(dead, s.BookingDate, 1), Held: []pnr.Segment{heldSegment(dead, s.BookingDate, 1)}, Seats: 1}
	ways := func() int {
		t.Helper()
		rs, err := s.routings(context.Background(), trip)
		if err != nil {
			t.Fatal(err)
		}
		return len(rs)
	}
	if ways() == 0 {
		t.Fatal("the passenger of a cancelled flight has no way to go")
	}
	if _, err := s.fate.Reinstate(s.Manifest, dead, 0, 540, 45); err != nil {
		t.Fatal(err)
	}
	s.reinstated.Store(dayplan.Key(dead), &reinstatement{carrier: "BA", at: 540})
	if n := ways(); n != 0 {
		t.Errorf("the passenger of a flight that was put back is offered %d ways off it, want none", n)
	}
	s.fate.Update(dead, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	if ways() == 0 {
		t.Error("the passenger of a flight that was cancelled a second time has no way to go")
	}
}

// A flight that is put back hears of its slot, and is for sale. The world
// is the one of the routings at 0900, with no bookings. 3 flights an hour
// land at XBB at the most, so a ground stop there lets 1 flight leave each
// 20 minutes when it ends.
//
// A stop holds the departures to XBB from 0930 to 1030. BA0100 was to
// leave at 1000 and LH0902 at 1010: BA0100 has the slot at 1030 and
// LH0902 the slot at 1050. BA cancels BA0100, and LH0902 moves up to 1030.
// BA puts BA0100 back: it has the slot at 1050, and leaves 50 minutes
// late. Its scheduled time is less than 2 hours away, so the Network
// Manager's slot message goes to it now. 50 minutes is a delay to tell
// distribution of.
//
// A second stop holds BA0304, which leaves at 1820, for 20 minutes. It is
// cancelled and put back, and has its slot again. Its slot message is not
// due until 1620, and none goes now. 20 minutes is no delay to tell
// distribution of.
//
// A delay is told from 46 minutes: BA0202 put back with 45 minutes has no
// schedule message for its time, and with 46 it has one.
//
// A distribution system is refused a seat on the cancelled BA0100, and
// is confirmed one when the flight is put back. At midnight the world
// lets the day's reinstatements go.
func TestAFlightThatIsPutBackHearsOfItsSlot(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day := s.Tenants["BA"], s.BookingDate
	w := seatWorld{s}
	lever := func(kind, flight string, minutes int) string {
		t.Helper()
		f := by[flight]
		res, err := w.Act(ctx, "BA", airline.Action{Kind: kind, Flight: flight, Board: f.From, Minutes: minutes})
		if err != nil {
			t.Fatalf("%s %s: %v", kind, flight, err)
		}
		return res
	}
	booking := func(f world.Flight, surname string) string {
		t.Helper()
		res, err := s.Book(ctx, f, "Y", 0, surname)
		if err != nil {
			return "refused: " + err.Error()
		}
		for wait := time.Now().Add(20 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
			if ok, _ := s.Settled(ctx, res.PNR.RecordLocator); ok {
				rec, err := s.GDSStore.GetPNR(ctx, res.PNR.RecordLocator)
				if err != nil {
					t.Fatal(err)
				}
				return rec.Segments[0].Status
			}
		}
		t.Fatalf("the carrier never answered the request of %s", surname)
		return ""
	}
	s.fate.Inject(s.Manifest, nil, []dayplan.GroundStop{{Airport: "XBB", Start: 570, End: 630}, {Airport: "XBB", Start: 1080, End: 1120}}, 540)
	dead, other, late := by["BA0100"], by["LH0902"], by["BA0304"]
	if a, b, c := s.fate.Of(dead), s.fate.Of(other), s.fate.Of(late); a.ATFM != 30 || b.ATFM != 40 || c.ATFM != 20 {
		t.Fatalf("the stops hold BA0100, LH0902 and BA0304 for %d, %d and %d minutes, want 30, 40 and 20", a.ATFM, b.ATFM, c.ATFM)
	}
	lever("cancel", "BA0100", 0)
	if b := s.fate.Of(other); b.ATFM != 20 {
		t.Fatalf("LH0902 is held %d minutes after BA0100 was cancelled, want 20", b.ATFM)
	}
	if got := booking(dead, "TOOSOON"); got == "HK" {
		t.Error("a distribution system was confirmed a seat on the cancelled BA0100")
	}
	issued := s.ANSP.SlotsIssued()
	res := lever("reinstate", "BA0100", 0)
	a := s.fate.Of(dead)
	if a.Cancelled || a.ATFM != 50 || a.DepDelay != 50 || a.CTOT <= 0 {
		t.Errorf("BA0100 put back: %+v\nwant the slot at 1050, 50 minutes late", a)
	}
	if want := ", a slot with CTOT " + hhmm(a.CTOT) + " under " + a.Regulation; !strings.Contains(res, "leaves 1050 with ") || !strings.Contains(res, want) {
		t.Errorf("the lever's answer is %q\nwant the flight to leave at 1050, and %q", res, want)
	}
	if got := s.ANSP.SlotsIssued() - issued; got != 1 {
		t.Errorf("the Network Manager sent %d slot messages when BA0100 was put back, want 1", got)
	}
	if _, retimed, _, _ := ba.DayNotes(dead, day); !strings.Contains(retimed, "(+50)") {
		t.Errorf("distribution was told %q of BA0100's new time, want an ASM TIM for 50 minutes", retimed)
	}
	if got := booking(dead, "LATECOMER"); got != "HK" {
		t.Errorf("a distribution system asked for a seat on BA0100 after it was put back and has %q, want HK", got)
	}

	lever("cancel", "BA0304", 0)
	issued = s.ANSP.SlotsIssued()
	res = lever("reinstate", "BA0304", 0)
	if a := s.fate.Of(late); a.Cancelled || a.ATFM != 20 || a.DepDelay != 20 || !strings.Contains(res, ", a slot with CTOT "+hhmm(a.CTOT)) {
		t.Errorf("BA0304 put back: %+v, and the lever answers %q\nwant its slot again, 20 minutes late", a, res)
	}
	if got := s.ANSP.SlotsIssued() - issued; got != 0 {
		t.Errorf("the Network Manager sent %d slot messages for BA0304 at 0900, want none before 1620", got)
	}
	if _, retimed, _, _ := ba.DayNotes(late, day); retimed != "" {
		t.Errorf("distribution was told %q of a delay of 20 minutes, want nothing", retimed)
	}

	lever("cancel", "BA0202", 0)
	if res = lever("reinstate", "BA0202", 45); strings.Contains(res, "a slot with") {
		t.Errorf("BA0202 holds no slot, and the lever answers %q", res)
	}
	if _, retimed, _, _ := ba.DayNotes(by["BA0202"], day); retimed != "" {
		t.Errorf("distribution was told %q of a delay of 45 minutes, want nothing", retimed)
	}
	lever("cancel", "BA0202", 0)
	lever("reinstate", "BA0202", 46)
	if _, retimed, _, _ := ba.DayNotes(by["BA0202"], day); !strings.Contains(retimed, "(+46)") {
		t.Errorf("distribution was told %q of a delay of 46 minutes, want an ASM TIM", retimed)
	}

	if s.reinstatedOf(dead) == nil {
		t.Fatal("the world has no record of the reinstatement of BA0100")
	}
	s.newDay()
	if s.reinstatedOf(dead) != nil {
		t.Error("the new day still has the reinstatement of yesterday's BA0100")
	}
}

// A flight that is put back 45 minutes before it leaves has its counter
// open and closed at once, and its flight plan is filed once. The book is
// the one of bookCancelledDay.
//
// BA cancels BA0100 at 0900 and puts it back at 0915. Each step of its
// timetable to the counter's close is due: the name list goes, the
// passengers who are still on the flight and who come are accepted, and
// the counter closes. The flight leaves at 1000 with them.
//
// The day's loop has flown to 1005. BA0102 leaves at 1200. BA cancels it,
// and at 1105 puts it back: its flight plan was due at 1100, and it is
// filed when the flight is put back. The loop then flies from 1005 to
// 1110, and does not file the plan a second time.
func TestAFlightThatIsPutBackAtTheLastMinuteHasItsCounter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	lever := func(kind, flight string) {
		t.Helper()
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: kind, Flight: flight, Board: by[flight].From}); err != nil {
			t.Fatalf("%s %s: %v", kind, flight, err)
		}
	}
	lever("cancel", "BA0100")
	passOver(t, ba, dead, 1)
	sky := s.aloftAt(day, 540)
	s.clock.Sync(time.Now(), 555, 0)
	lever("reinstate", "BA0100")
	desksIdle(t, s)
	dkey := dcs.Key{Flight: "BA0100", Date: strings.ToUpper(day.Format("02Jan")), Board: "XAA"}
	fl, err := ba.DCS.Flight(dkey)
	if err != nil || fl.State != dcs.StateCheckInClosed {
		t.Fatalf("at 0915 the airport has BA0100 as %+v (%v), want its counter closed", fl, err)
	}
	accepted := fl.Counts().Accepted
	if accepted == 0 || accepted > 6 {
		t.Errorf("the counter of BA0100 accepted %d passengers, want those of the 6 who came", accepted)
	}
	s.clock.Sync(time.Now(), 605, 0)
	s.flyFlights(ctx, day, 540, 605, sky)
	desksIdle(t, s)
	if n, ok := ba.Carried(dead, day); !ok || n == 0 || n > accepted {
		t.Errorf("the door of BA0100 counted %d passengers (%v), want those of the %d accepted who boarded", n, ok, accepted)
	}

	next := by["BA0102"]
	plans := func() int {
		t.Helper()
		msgs, err := ba.Store.ListMessages(ctx, store.MessageFilter{Limit: 10000})
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, m := range msgs {
			if m.Kind == "ATS/FPL/"+host.Callsign(s.carriers["BA"], next) {
				n++
			}
		}
		return n
	}
	lever("cancel", "BA0102")
	passOver(t, ba, next, 1)
	if n := plans(); n != 0 {
		t.Fatalf("BA filed %d flight plans for BA0102 before 1100, want none", n)
	}
	s.clock.Sync(time.Now(), 665, 0)
	lever("reinstate", "BA0102")
	desksIdle(t, s)
	if n := plans(); n != 1 {
		t.Fatalf("BA filed %d flight plans for BA0102 when it was put back at 1105, want 1", n)
	}
	s.clock.Sync(time.Now(), 670, 0)
	s.flyFlights(ctx, day, 605, 670, sky)
	desksIdle(t, s)
	if n := plans(); n != 1 {
		t.Errorf("BA has filed %d flight plans for BA0102 at 1110, want the 1", n)
	}
}

// A flight that is put back keeps the passengers that the carrier has not
// moved yet. The book is the one of bookCancelledDay, and the test holds
// the carrier's reaccommodation at the first booking of a flight until it
// lets it go.
//
// The airport hears that BA0104 is cancelled, and the carrier's desk is
// at its 2 passengers. BA cancels BA0100: its pass waits behind. BA puts
// BA0100 back. The pass that waited is taken off the desk's list: no
// pass ran, all 13 passengers are on the flight, and nobody was moved.
//
// BA cancels BA0100 again, and the desk is at its first booking, the 2 in
// the first cabin. BA puts the flight back while the desk works. The desk
// ends that booking: the 2 go to BA0102. It moves no other. 11 passengers
// fly on BA0100, and 2 stay where they were moved.
func TestAFlightThatIsPutBackKeepsThePassengersNotYetMoved(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	// 3 passengers hold another leg of the number BA0100, from XHB. They
	// are no passengers of the flight from XAA.
	// 2 more are on the waitlist of the flight from XAA, and hold no seat
	// on it.
	leg := world.Flight{Carrier: "BA", Number: "0100", From: "XHB", To: "XBB", DepMin: 900, ArrMin: 960}
	listed := preDay(10, "WAITING", 2, day, "ota", dead)
	listed.Segments[0].Status = "HL"
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{preDay(9, "OTHERLEG", 3, day, "ota", leg), listed}, "fill"); err != nil {
		t.Fatal(err)
	}
	gates := map[string]chan struct{}{"0104": make(chan struct{}), "0100": make(chan struct{})}
	at := make(chan string, 16)
	ba.SetReaccommodation(host.ReaccomWorld{
		Router: func(carrier string, f world.Flight, day time.Time, policy string) irops.Router {
			inner := &reroutes{s: s, code: carrier, day: day, policy: policy, left: map[string]map[string]int{}}
			return irops.RouterFunc(func(ctx context.Context, tr irops.Trip) ([]irops.Routing, error) {
				at <- f.Number
				<-gates[f.Number]
				return inner.Routings(ctx, tr)
			})
		},
		Departed: s.segmentDeparted,
		Address:  func(carrier string) string { return s.carriers[carrier].TTYAddress },
		Known:    func(locator string) { s.ledgerSeen.Store(locator, true) },
	})
	w := seatWorld{s}
	deskAt := func(number string) {
		t.Helper()
		select {
		case got := <-at:
			if got != number {
				t.Fatalf("the desk is at a booking of BA%s, want BA%s", got, number)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("the desk never came to a booking of BA%s", number)
		}
	}
	s.announceCancellation(ctx, ba, by["BA0104"], day, "cancelled by operations")
	deskAt("0104")
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	if r, _ := ba.ReaccommodationOf(dead); !r.Working || r.Passes != 0 {
		t.Fatalf("the pass over BA0100 does not wait behind the desk's work: %+v", r)
	}
	// The pass over another cancelled flight waits too, and it is not
	// taken off the list: BA0400 has no passengers.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0400", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	res, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "13 passengers are still on it and fly on it: 12 of our own book") || !strings.Contains(res, ". 0 of our own book were moved to other flights") {
		t.Errorf("the lever's answer is %q\nwant 13 who fly on it and nobody moved", res)
	}
	if r, _ := ba.ReaccommodationOf(dead); r.Working || r.Passes != 0 || !r.Reinstated || r.Staying != 13 {
		t.Errorf("the carrier's record of BA0100 is %+v\nwant no pass, none at work, and 13 who stay", r)
	}
	close(gates["0104"])
	passOver(t, ba, by["BA0104"], 1)
	passOver(t, ba, by["BA0400"], 1)
	if r, _ := ba.ReaccommodationOf(dead); r.Passes != 0 || soldOn(ba, dead, day) != 13 {
		t.Errorf("a pass ran over BA0100 after it was put back: %+v, with %d seats sold", r, soldOn(ba, dead, day))
	}

	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	deskAt("0100")
	answer := make(chan string, 1)
	go func() {
		res, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0100", Board: "XAA"})
		if err != nil {
			res = "refused: " + err.Error()
		}
		answer <- res
	}()
	select {
	case res := <-answer:
		t.Fatalf("the lever answered %q while the desk was at a booking of the flight", res)
	case <-time.After(300 * time.Millisecond):
	}
	close(gates["0100"])
	select {
	case res = <-answer:
	case <-time.After(20 * time.Second):
		t.Fatal("the lever did not answer")
	}
	if !strings.Contains(res, "11 passengers are still on it and fly on it: 10 of our own book") || !strings.Contains(res, ". 2 of our own book were moved to other flights") {
		t.Errorf("the lever's answer is %q\nwant 11 who fly on it and 2 moved", res)
	}
	if r, _ := ba.ReaccommodationOf(dead); r.Working || r.Passes != 1 || r.Moved != 2 || r.Staying != 11 || soldOn(ba, dead, day) != 11 {
		t.Errorf("the carrier's record of BA0100 is %+v, with %d seats sold\nwant 1 pass, 2 moved and 11 who stay", r, soldOn(ba, dead, day))
	}
	if got := holds(t, ba, "PAX001"); !strings.HasPrefix(got, "BA0102/") {
		t.Errorf("the 2 in the first cabin hold %q, want their seats on BA0102", got)
	}
}

// A flight that is put back alone can take its aircraft from the legs
// after it, and the lever says so. The line is the one of planSim at
// 0600. The plan has UA1, Chicago to Boston, cancelled, and nobody was
// told. UA2 back to Chicago is cancelled, and the world heard. The
// aircraft is at Chicago, and UA3 to UA5 fly.
//
// The seat puts UA1 back. The aircraft goes to Boston and stays there:
// UA3, UA4 and UA5 have none. The answer names them, and the desk is
// asked about the first.
func TestAFlightThatIsPutBackAloneTakesItsAircraftAway(t *testing.T) {
	s, fl := planSim(t, 360, nil)
	s.Airline = airline.New(time.Second)
	s.fate.Update(fl[0], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.fate.Update(fl[1], func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	s.announced.Store(dayplan.Key(fl[1]), true)
	s.fate.Release(s.Manifest, fl[1], 360)
	s.fate.Replan(s.Manifest, "UA", "N1", 360)
	if a := s.fate.Of(fl[2]); a.Cancelled {
		t.Fatalf("UA3 flies while the aircraft is at Chicago: %+v", a)
	}
	res, err := s.reinstate(context.Background(), nil, fl[0], s.BookingDate, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "reinstated: UA1 ORD-BOS leaves 0700 with N1. The world had not heard of the cancellation, and no message goes out. " +
		"UA3 ORD-LAX: no aircraft: N1 is at BOS; UA4 LAX-ORD: no aircraft: N1 is at BOS; UA5 ORD-BOS: no aircraft: N1 is at BOS"
	if res != want {
		t.Errorf("the lever answers\n  %q\nwant\n  %q", res, want)
	}
	desksIdle(t, s)
	if _, asked := s.askedAircraft.Load(dayplan.Key(fl[2])); !asked {
		t.Error("the desk was not asked about UA3, the first leg that the aircraft cannot reach")
	}
}

// A schedule message goes out under each code that a flight is sold
// under. CX7000 is sold by BA as BA5100: the message with RIN is CX's for
// CX7000 and BA's for BA5100. BA0100 is sold under 1 code.
func TestAScheduleMessageGoesOutUnderEachCode(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	shared := world.Flight{Carrier: "CX", Number: "7000", From: "XAA", To: "XBB", Marketing: "BA", MarketingNumber: "5100"}
	got := scheduleNotices("RIN", shared, day)
	if len(got) != 2 || got["CX"] != "ASM\nUTC\nRIN\nCX7000/26NOV\nXAA XBB" || got["BA"] != "ASM\nUTC\nRIN\nBA5100/26NOV\nXAA XBB" {
		t.Errorf("the messages for a codeshare are %q", got)
	}
	own := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", Marketing: "BA"}
	if got := scheduleNotices("CNL", own, day); len(got) != 1 || got["BA"] != "ASM\nUTC\nCNL\nBA0100/26NOV\nXAA XBB" {
		t.Errorf("the messages for a flight under 1 code are %q", got)
	}
}
