package host

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The answers of 100 parties with a new flight, by each party's own
// number, with each boundary worked by hand.
//
// A flight today: below 0.08 the party asks for the money back, below
// 0.08 + 0.12 = 0.20 it asks for another flight, and from there it
// accepts. A flight tomorrow: 0.25, and 0.25 + 0.12 = 0.37. The answer
// does not ask whether the party was told.
func TestTheAnswersOfTheParties(t *testing.T) {
	for _, c := range []struct {
		u        float64
		tomorrow bool
		want     string
	}{
		{0.0795, false, AnswerRefund}, {0.0805, false, AnswerAnother},
		{0.1995, false, AnswerAnother}, {0.2005, false, AnswerAccepted}, {0.9995, false, AnswerAccepted},
		{0.2495, true, AnswerRefund}, {0.2505, true, AnswerAnother},
		{0.3695, true, AnswerAnother}, {0.3705, true, AnswerAccepted},
	} {
		if got := answerFor(c.u, c.tomorrow); got != c.want {
			t.Errorf("the party %.4f, tomorrow %v: %q, want %q", c.u, c.tomorrow, got, c.want)
		}
	}
	// A party's number is its own: the same each time, and between 0 and 1.
	for _, loc := range []string{"PAX001", "PAX002", "ABCDEF"} {
		u := AnswerDraw(loc)
		if u != AnswerDraw(loc) || u <= 0 || u >= 1 {
			t.Errorf("the number of %s is %v", loc, u)
		}
		if got, want := answerOf(loc, false), answerFor(u, false); got != want {
			t.Errorf("%s answers %q, and its number %v gives %q", loc, got, u, want)
		}
	}
	if AnswerDraw("PAX001") == AnswerDraw("PAX002") && AnswerDraw("PAX002") == AnswerDraw("PAX003") {
		t.Error("3 bookings have 1 number")
	}
}

// The carrier keeps the first word that each booking had of a cancelled
// flight: the minute. BA0100 from XAA is cancelled, and the world's clock
// is at minute 123, then 200.
//
//   - L1 is told of the cancellation at 123, and of its new flight at 200:
//     its first word is the cancellation, at 123.
//   - L2 is told of its new flight at 200, with no word before it.
//   - New times and a flight that is put back are no word of a
//     cancellation.
//   - A notice of another flight, or of another carrier's flight with the
//     same number, is not of this flight.
func TestTheFirstWordThatABookingHad(t *testing.T) {
	minute := 123
	r := &reaccom{flights: map[string]*reaccomFlight{}, world: ReaccomWorld{Minute: func() int { return minute }}}
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600}
	r.flight(f, "cancelled by operations")
	sink := noticeSink{carrier: "BA", r: r}
	on := func(carrier, number string) notify.Flight {
		return notify.Flight{Carrier: carrier, Number: number, Board: "XAA", Off: "XBB"}
	}
	ctx := context.Background()
	sink.Deliver(ctx, notify.Notice{Kind: notify.Cancelled, Locator: "L1", Flight: on("BA", "0100")})  //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Retimed, Locator: "L3", Flight: on("BA", "0100")})    //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Reinstated, Locator: "L4", Flight: on("BA", "0100")}) //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Cancelled, Locator: "L5", Flight: on("LH", "0100")})  //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Cancelled, Locator: "L6", Flight: on("BA", "0102")})  //nolint:errcheck
	minute = 200
	sink.Deliver(ctx, notify.Notice{Kind: notify.Moved, Locator: "L1", Flight: on("BA", "0100")}) //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Moved, Locator: "L2", Flight: on("BA", "0100")}) //nolint:errcheck
	for loc, want := range map[string]heard{"L1": {at: 123}, "L2": {at: 200}} {
		if got, ok := r.heardOf("100/XAA", loc); !ok || got != want {
			t.Errorf("%s heard %+v (%v), want %+v", loc, got, ok, want)
		}
	}
	for _, loc := range []string{"L3", "L4", "L5", "L6"} {
		if got, ok := r.heardOf("100/XAA", loc); ok {
			t.Errorf("%s has a first word of the cancellation of BA0100: %+v", loc, got)
		}
	}
	if _, ok := r.heardOf("102/XAA", "L6"); ok {
		t.Error("a flight that is not cancelled has a first word")
	}
	// A world with no clock has every word at minute 0.
	r.world.Minute = nil
	sink.Deliver(ctx, notify.Notice{Kind: notify.Cancelled, Locator: "L7", Flight: on("BA", "0100")}) //nolint:errcheck
	if got, ok := r.heardOf("100/XAA", "L7"); !ok || got != (heard{}) {
		t.Errorf("with no clock L7 heard %+v", got)
	}
}

// The name list for the airport carries the requests that the airport
// works, and no contact: no address, no number and no refusal.
func TestTheNameListCarriesNoContact(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: store.NewMem()}
	rec := &pnr.PNR{RecordLocator: "LIST01", Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "SMITH", Given: "JOHN", Title: "MR"}},
		Segments:   []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: 1}},
		SSRs:       []pnr.SSR{{Code: "VGML", Carrier: "BA", Status: "HK", Count: 1, PaxRef: 1}}}
	for _, c := range []struct{ code, value string }{{pnr.SSRContactEmail, "john@example.com"}, {pnr.SSRContactMobile, "447700900123"}, {pnr.SSRContactRefused, ""}} {
		s, err := pnr.ContactSSR(c.code, pnr.AnyCarrier, 0, c.value, "")
		if err != nil {
			t.Fatal(err)
		}
		rec.SSRs = append(rec.SSRs, s)
	}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
	items, _, err := tn.nameItems(ctx, f, day)
	if err != nil || len(items) != 1 {
		t.Fatalf("%d items (%v), want 1", len(items), err)
	}
	for _, item := range items {
		els := strings.Join(item.name.Elements, " | ")
		if !strings.Contains(els, ".R/VGML HK1") || strings.Contains(els, "CTC") || strings.Contains(els, "EXAMPLE") {
			t.Errorf("the name item has %q, want the meal and no contact", els)
		}
	}
}

// A party that asked for another flight keeps the flight that it has when
// the book no longer has that flight as its seat. BA0100 is cancelled, and
// 2 parties of its list asked for another flight. The booking of the
// first is not in the book. The second holds no confirmed seat on the
// flight that it was given: that segment is cancelled. Each keeps what it
// has, nothing is asked of the engine, and the flight is no longer at
// work.
func TestAPartyWhoseFlightIsGoneKeepsWhatItHas(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: store.NewMem(), bootCtx: ctx, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	r := &reaccom{flights: map[string]*reaccomFlight{}, queues: &queue.Manager{Store: tn.Store, Log: tn.log}}
	fl := r.flight(f, "cancelled by operations")
	fl.by["GONE01"] = Moved{Locator: "GONE01", Seats: 1, Kind: "own flight", Answer: AnswerAnother}
	fl.by["HELD01"] = Moved{Locator: "HELD01", Seats: 2, Kind: "own flight", Answer: AnswerAnother}
	fl.waiting, fl.Working = 2, true
	rec := &pnr.PNR{RecordLocator: "HELD01", Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "SMITH", Given: "JOHN"}},
		Segments: []pnr.Segment{
			{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "XX", Seats: 2},
			{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0102", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "XX", Seats: 2},
		}}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
	tn.moveAgain(r, reaccomJob{f: f, day: day, again: "GONE01", refs: []int{1}})
	if m := fl.by["GONE01"]; m.Answer != AnswerNoOther || fl.waiting != 1 || !fl.Working {
		t.Errorf("the party whose booking is gone: %+v, with %d still to work (at work %v)\nwant it to keep its flight, and 1 to work", m, fl.waiting, fl.Working)
	}
	tn.moveAgain(r, reaccomJob{f: f, day: day, again: "HELD01", refs: []int{2}})
	if m := fl.by["HELD01"]; m.Answer != AnswerNoOther || m.Kind != "own flight" || fl.waiting != 0 || fl.Working {
		t.Errorf("the party whose seat is cancelled: %+v, with %d still to work (at work %v)\nwant it to keep its flight, and nothing to work", m, fl.waiting, fl.Working)
	}
	if items, _ := tn.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, IncludeWorked: true}); len(items) != 0 {
		t.Errorf("the queue has %d tasks for parties that had no flight to decline", len(items))
	}
	if fl.Answers[AnswerNoOther] != 2 {
		t.Errorf("the flight counts the answers %v, want 2 that keep their flight", fl.Answers)
	}
}

// When a party is at the counter, by its number: 46 minutes before the
// departure at the least, and 170 at the most.
func TestWhenAPartyIsAtTheCounter(t *testing.T) {
	for h, want := range map[int]int{0: 46, 99: 46, 100: 47, 12400: 170, 12499: 170, 12500: 46, 5000: 96} {
		if got := counterAt(h); got != want {
			t.Errorf("the party %d is at the counter %d minutes before, want %d", h, got, want)
		}
	}
}

// A party that is told before it leaves for the airport stays at home.
// The flight leaves at 10:00, and the party leaves home 45 minutes before
// it is at the counter. A party that is at the counter 96 minutes before
// the departure leaves home at 10:00 less 141 minutes: 07:39. Told at
// 07:39 it stays at home, and told at 07:40 it is on its way.
//
// A party that connects off another flight is on its way whenever it is
// told. A party that was not coming is at home whenever it is told.
func TestAPartyThatIsToldBeforeItLeavesStaysAtHome(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	in := world.Flight{Carrier: "BA", Number: "0050", From: "XCC", To: "XAA", DepMin: 400, ArrMin: 500}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
	// The parties of this test, found by the counter's own draw: 1 that
	// comes from home, and 1 that does not come. Y is a class of which few
	// stay away.
	comer, absent := "", ""
	for i := 0; i < 5000 && (comer == "" || absent == ""); i++ {
		loc := "LOC" + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)) + string(rune('A'+(i/676)%26))
		h, _, comes, _ := tn.drawn(party{key: loc + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day)
		switch {
		case !comes && absent == "":
			absent = loc
		case comes && comer == "" && h%100 >= 14:
			comer = loc
		}
	}
	if comer == "" || absent == "" {
		t.Fatalf("no party that comes (%q) or none that stays away (%q): the share that stays away in Y is %v", comer, absent, tariff.NoShow("Y"))
	}
	h, _, _, _ := tn.drawn(party{key: comer + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day)
	leaves := 600 - counterAt(h) - 45
	if !tn.stayedHome(comer, "SMITH", "Y", f, day, leaves) {
		t.Errorf("a party that leaves home at minute %d and is told at that minute is on its way", leaves)
	}
	if tn.stayedHome(comer, "SMITH", "Y", f, day, leaves+1) {
		t.Errorf("a party that leaves home at minute %d and is told a minute later stays at home", leaves)
	}
	if !tn.stayedHome(comer, "SMITH", "Y", f, day, 0) {
		t.Error("a party that is told at midnight is on its way")
	}
	if !tn.stayedHome(absent, "SMITH", "Y", f, day, 599) {
		t.Error("a party that was not coming is on its way to the airport")
	}
	// With an arrival to connect off, 14 parties in 100 connect: 1 of them
	// is on its way, whenever it is told.
	tn.flights = []world.Flight{f, in}
	connecting := ""
	for i := 0; i < 5000 && connecting == ""; i++ {
		loc := "CON" + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)) + string(rune('A'+(i/676)%26))
		if _, _, comes, connects := tn.drawn(party{key: loc + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day); comes && connects {
			connecting = loc
		}
	}
	if connecting == "" {
		t.Fatal("no party connects off the arrival")
	}
	if tn.stayedHome(connecting, "SMITH", "Y", f, day, 0) {
		t.Error("a party that connects off another flight stays at home")
	}
}

// locatorWith is the first locator of a prefix whose party answers as
// wanted to a flight today.
func locatorWith(t *testing.T, prefix, answer string) string {
	t.Helper()
	for i := 0; i < 1000; i++ {
		if loc := prefix + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)); answerOf(loc, false) == answer {
			return loc
		}
	}
	t.Fatalf("no locator from %s answers %q", prefix, answer)
	return ""
}

// The parties that were not told answer at the airport, when they are
// there. BA0100 leaves at 10:00, minute 600. 4 parties of its list were
// not told: W1 is at the counter at minute 480, W2 and W3 at 500, and W4
// at 520.
//
// At minute 479 nobody is there. At minute 500 the desk has 3 answers to
// take, in the order of the minutes and then of the locators: W1, W2, W3.
// The flight is at work with 3. W4 waits, and is taken at minute 520.
//
// A party that waits for 2 flights at 1 minute answers in the order of
// the flights. W5 was moved off BA0100 and off BA0090, and is at the
// counter of each at minute 530: the desk takes its answer for BA0100
// first, whose key 100/XAA is before 90/XAA.
func TestThePartiesAtTheAirportAnswerInTheirOrder(t *testing.T) {
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	// The desk is marked as at work, so that the test reads its list and no
	// answer is taken.
	r := &reaccom{flights: map[string]*reaccomFlight{}, running: true}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, reaccom: r}
	fl := r.flight(f, "cancelled by operations")
	for loc, at := range map[string]int{"W3": 500, "W1": 480, "W4": 520, "W2": 500} {
		fl.waits[loc] = reaccomJob{f: f, again: loc, asks: true, at: at}
		fl.by[loc] = Moved{Locator: loc, Seats: 2, Kind: "own flight", AnswersAt: at}
	}
	fl.tally()
	if fl.ToAnswer != 8 || fl.Moved != 8 {
		t.Fatalf("the flight has %d seats to answer of %d moved, want 8 of 8", fl.ToAnswer, fl.Moved)
	}
	tn.AtTheAirport(479)
	if len(r.jobs) != 0 || len(fl.waits) != 4 || fl.Working {
		t.Fatalf("at minute 479: %d answers to take, %d parties that wait, at work %v\nwant 0, 4 and false", len(r.jobs), len(fl.waits), fl.Working)
	}
	tn.AtTheAirport(500)
	got := ""
	for _, j := range r.jobs {
		got += j.again + " "
	}
	if got != "W1 W2 W3 " || len(fl.waits) != 1 || fl.waiting != 3 || !fl.Working {
		t.Fatalf("at minute 500 the desk takes %q, %d wait, the flight has %d to work (at work %v)\nwant W1 W2 W3, 1, 3 and true", got, len(fl.waits), fl.waiting, fl.Working)
	}
	tn.AtTheAirport(520)
	if len(r.jobs) != 4 || r.jobs[3].again != "W4" || len(fl.waits) != 0 || fl.waiting != 4 {
		t.Errorf("at minute 520: %d answers to take, %d wait, %d to work\nwant 4, 0 and 4", len(r.jobs), len(fl.waits), fl.waiting)
	}
	early := world.Flight{Carrier: "BA", Number: "0090", From: "XAA", To: "XBB", DepMin: 590, ArrMin: 690}
	other := r.flight(early, "cancelled by operations")
	for i := 0; i < 20; i++ {
		// The desk reads its flights from a map: the order must not come
		// from it, whichever flight the map gives first.
		r.jobs = nil
		fl.waits["W5"] = reaccomJob{f: f, again: "W5", asks: true, at: 530}
		other.waits["W5"] = reaccomJob{f: early, again: "W5", asks: true, at: 530}
		tn.AtTheAirport(530)
		if len(r.jobs) != 2 || r.jobs[0].f.Number != "0100" || r.jobs[1].f.Number != "0090" {
			t.Fatalf("the answers of W5 are taken for %+v, want BA0100 and then BA0090", r.jobs)
		}
	}
	// A carrier with no desk has nobody to ask.
	(&Tenant{}).AtTheAirport(600)
}

// The answer at the airport of a party that accepts, and of 2 parties
// that no longer hold the flight that they were given. The first holds
// its seat on BA0102, and has its answer. The booking of the second is not
// in the book, and the seat of the third on BA0102 is cancelled: another
// cancellation moved it. Neither answers for this flight, and neither is
// still to answer. The flight is at work until the last of them is done.
func TestAPartyAnswersAtTheAirport(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: store.NewMem(), bootCtx: ctx, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	r := &reaccom{flights: map[string]*reaccomFlight{}, queues: &queue.Manager{Store: tn.Store, Log: tn.log}}
	fl := r.flight(f, "cancelled by operations")
	yes, gone, off := locatorWith(t, "YES", AnswerAccepted), locatorWith(t, "GON", AnswerRefund), locatorWith(t, "OFF", AnswerRefund)
	booking := func(loc, status string) *pnr.PNR {
		return &pnr.PNR{RecordLocator: loc, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "SMITH", Given: "JOHN"}},
			Segments: []pnr.Segment{
				{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "XX", Seats: 1},
				{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0102", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: status, Seats: 1},
			}}
	}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{booking(yes, "HK"), booking(off, "XX")}, "fill"); err != nil {
		t.Fatal(err)
	}
	fl.by[yes] = Moved{Locator: yes, Seats: 1, Kind: "own flight", AnswersAt: 500}
	fl.by[gone] = Moved{Locator: gone, Seats: 3, Kind: "own flight", AnswersAt: 510}
	fl.by[off] = Moved{Locator: off, Seats: 1, Kind: "own flight", AnswersAt: 520}
	fl.waiting, fl.Working = 3, true
	fl.tally()
	if fl.ToAnswer != 5 {
		t.Fatalf("%d seats to answer, want 5", fl.ToAnswer)
	}
	tn.answerAtAirport(r, reaccomJob{f: f, day: day, again: yes, refs: []int{2}, asks: true, at: 500})
	if m := fl.by[yes]; m.Answer != AnswerAccepted || m.Refunded || fl.waiting != 2 || !fl.Working || fl.ToAnswer != 4 {
		t.Errorf("the party that accepts: %+v, %d to work (at work %v), %d seats to answer\nwant accepted, 2, true and 4", m, fl.waiting, fl.Working, fl.ToAnswer)
	}
	tn.answerAtAirport(r, reaccomJob{f: f, day: day, again: gone, refs: []int{2}, asks: true, at: 510})
	if m := fl.by[gone]; m.Answer != "" || m.Refunded || m.AnswersAt != 0 || fl.waiting != 1 || fl.ToAnswer != 1 {
		t.Errorf("the party whose booking is gone: %+v, %d to work, %d seats to answer\nwant no answer, 1 and 1", m, fl.waiting, fl.ToAnswer)
	}
	tn.answerAtAirport(r, reaccomJob{f: f, day: day, again: off, refs: []int{2}, asks: true, at: 520})
	if m := fl.by[off]; m.Answer != "" || m.Refunded || m.AnswersAt != 0 || fl.waiting != 0 || fl.Working || fl.ToAnswer != 0 {
		t.Errorf("the party whose seat is cancelled: %+v, %d to work (at work %v), %d seats to answer\nwant no answer, 0, false and 0", m, fl.waiting, fl.Working, fl.ToAnswer)
	}
	if len(fl.Answers) != 1 || fl.Answers[AnswerAccepted] != 1 || fl.Moved != 5 || fl.Refunded != 0 {
		t.Errorf("the flight counts %v, %d moved and %d refunded", fl.Answers, fl.Moved, fl.Refunded)
	}
	// An answer for a flight that the desk has no record of changes nothing.
	r.endAnswer("999/XZZ", yes, func(m *Moved) { m.Answer = AnswerRefund })
	if fl.by[yes].Answer != AnswerAccepted || fl.waiting != 0 {
		t.Errorf("an answer for another flight changed this one: %+v", fl.by[yes])
	}
}

// failingReads is a store whose first reads of a booking fail.
type failingReads struct {
	store.Store
	fail, reads int
}

func (f *failingReads) GetPNR(ctx context.Context, locator string) (*pnr.PNR, error) {
	if f.reads++; f.reads <= f.fail {
		return nil, context.DeadlineExceeded
	}
	return f.Store.GetPNR(ctx, locator)
}

// A read of a booking that fails is not a party that gave its flight up.
// The store fails 2 times and then answers: the desk reads 3 times, and
// the party has its answer. A store that fails 3 times leaves the party
// still to answer, where the desk once counted it as a party with no
// answer to give. The party of 1 seat accepts, and the party of 2 seats
// is still to answer: 2 seats.
func TestAPartyAnswersWhenAReadOfItsBookingFails(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	mem := store.NewMem()
	slow := &failingReads{Store: mem, fail: 2}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: slow, bootCtx: ctx, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	r := &reaccom{flights: map[string]*reaccomFlight{}, queues: &queue.Manager{Store: tn.Store, Log: tn.log}}
	fl := r.flight(f, "cancelled by operations")
	yes, two := locatorWith(t, "YES", AnswerAccepted), locatorWith(t, "TWO", AnswerAccepted)
	booking := func(loc string, seats int) *pnr.PNR {
		return &pnr.PNR{RecordLocator: loc, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "SMITH", Given: "JOHN"}},
			Segments: []pnr.Segment{
				{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "XX", Seats: seats},
				{Ref: 2, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0102", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: seats},
			}}
	}
	if err := mem.LoadPNRs(ctx, []*pnr.PNR{booking(yes, 1), booking(two, 2)}, "fill"); err != nil {
		t.Fatal(err)
	}
	fl.by[yes] = Moved{Locator: yes, Seats: 1, Kind: "own flight", AnswersAt: 500}
	fl.by[two] = Moved{Locator: two, Seats: 2, Kind: "own flight", AnswersAt: 510}
	fl.waiting, fl.Working = 2, true
	fl.tally()
	tn.answerAtAirport(r, reaccomJob{f: f, day: day, again: yes, refs: []int{2}, asks: true, at: 500})
	if m := fl.by[yes]; m.Answer != AnswerAccepted || slow.reads != 3 || fl.ToAnswer != 2 {
		t.Errorf("the party whose booking the store gave at the third read: %+v after %d reads, %d seats to answer\nwant accepted, 3 and 2", m, slow.reads, fl.ToAnswer)
	}
	slow.fail, slow.reads = 3, 0
	tn.answerAtAirport(r, reaccomJob{f: f, day: day, again: two, refs: []int{2}, asks: true, at: 510})
	if m := fl.by[two]; m.Answer != "" || m.AnswersAt != 510 || slow.reads != 3 || fl.ToAnswer != 2 || fl.waiting != 0 {
		t.Errorf("the party whose booking the store did not give: %+v after %d reads, %d seats to answer, %d to work\nwant no answer, still to answer at 510, 3 reads, 2 seats and 0", m, slow.reads, fl.ToAnswer, fl.waiting)
	}
}

// When a party is at the counter of its flight, as a minute of the day.
// The flight leaves at 10:00, minute 600, and the party is at the counter
// from 46 to 170 minutes before that, by its own number: minute 430 to
// 554. The minute is 600 less what the counter's draw gives the party.
func TestTheMinuteAtWhichAPartyIsAtTheCounter(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
	seen := map[int]bool{}
	for _, loc := range []string{"PAX001", "PAX002", "PAX003", "PAX004", "PAX005", "PAX006"} {
		h, _, _, _ := tn.drawn(party{key: loc + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day)
		got := tn.CounterMinute(loc, "SMITH", "Y", f, day)
		if got != 600-counterAt(h) || got < 430 || got > 554 {
			t.Errorf("%s is at the counter at minute %d, and its number gives %d minutes before 600", loc, got, counterAt(h))
		}
		seen[got] = true
	}
	if len(seen) < 3 {
		t.Errorf("6 parties are at the counter at %d different minutes", len(seen))
	}
}

// A booking's trip begins on its first flight. A booking from XCC to
// XAA and on to XBB begins on the first of the 2. A booking with a part
// by road before its flight begins on the flight.
func TestWhereABookingsTripBegins(t *testing.T) {
	air := func(ref int, board, off string) pnr.Segment {
		return pnr.Segment{Ref: ref, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Board: board, Off: off}
	}
	rec := &pnr.PNR{Segments: []pnr.Segment{air(1, "XCC", "XAA"), air(2, "XAA", "XBB")}}
	if !beginsOn(rec, &rec.Segments[0]) || beginsOn(rec, &rec.Segments[1]) {
		t.Errorf("a booking of 2 flights begins on the first %v and on the second %v: want true and false", beginsOn(rec, &rec.Segments[0]), beginsOn(rec, &rec.Segments[1]))
	}
	road := &pnr.PNR{Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentSurface}, air(2, "XAA", "XBB")}}
	if !beginsOn(road, &road.Segments[1]) || beginsOn(road, &road.Segments[0]) {
		t.Error("a booking with a part by road before its flight does not begin on the flight")
	}
	if beginsOn(&pnr.PNR{}, &rec.Segments[0]) {
		t.Error("a booking with no flight begins on one")
	}
}

// A flight that is put back keeps the parties that were moved on their
// new flights. A party that had not answered then is not asked: it is no
// longer to answer, and the desk forgets that it waits.
func TestAFlightThatIsPutBackAsksNobody(t *testing.T) {
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	r := &reaccom{flights: map[string]*reaccomFlight{}}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, reaccom: r}
	fl := r.flight(f, "cancelled by operations")
	fl.waits["W1"] = reaccomJob{f: f, again: "W1", asks: true, at: 480}
	fl.by["W1"] = Moved{Locator: "W1", Seats: 2, Kind: "own flight", AnswersAt: 480}
	fl.by["A1"] = Moved{Locator: "A1", Seats: 1, Kind: "own flight", Answer: AnswerAccepted, Told: true}
	fl.tally()
	if fl.ToAnswer != 2 {
		t.Fatalf("%d seats to answer before the flight is put back, want 2", fl.ToAnswer)
	}
	tn.stopReaccom(f)
	fl.tally()
	if len(fl.waits) != 0 || fl.by["W1"].AnswersAt != 0 || fl.ToAnswer != 0 || fl.Moved != 3 {
		t.Errorf("after the flight is put back: %d wait, W1 answers at %d, %d seats to answer, %d moved\nwant 0, 0, 0 and 3", len(fl.waits), fl.by["W1"].AnswersAt, fl.ToAnswer, fl.Moved)
	}
	tn.AtTheAirport(600)
	if len(r.jobs) != 0 {
		t.Errorf("the desk has %d answers to take for a flight that flies", len(r.jobs))
	}
}
