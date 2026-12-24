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

// The answers of 100 parties that are told of a new flight, by each
// party's own number, with each boundary worked by hand.
//
// Told of a flight today, with no word before it: below 0.08 the party
// asks for the money back, below 0.08 + 0.12 = 0.20 it asks for another
// flight, and from there it accepts. Told of a flight tomorrow: 0.25, and
// 0.25 + 0.12 = 0.37. A party that was told of the cancellation before it
// had a flight asks for the money back in 6 more of 100: 0.14 and 0.26
// today, 0.31 and 0.43 tomorrow.
func TestTheAnswersOfThePartiesThatAreTold(t *testing.T) {
	for _, c := range []struct {
		u                     float64
		tomorrow, cancelFirst bool
		want                  string
	}{
		{0.0795, false, false, AnswerRefund}, {0.0805, false, false, AnswerAnother},
		{0.1995, false, false, AnswerAnother}, {0.2005, false, false, AnswerAccepted}, {0.9995, false, false, AnswerAccepted},
		{0.2495, true, false, AnswerRefund}, {0.2505, true, false, AnswerAnother},
		{0.3695, true, false, AnswerAnother}, {0.3705, true, false, AnswerAccepted},
		{0.1395, false, true, AnswerRefund}, {0.1405, false, true, AnswerAnother},
		{0.2595, false, true, AnswerAnother}, {0.2605, false, true, AnswerAccepted},
		{0.3095, true, true, AnswerRefund}, {0.3105, true, true, AnswerAnother},
		{0.4295, true, true, AnswerAnother}, {0.4305, true, true, AnswerAccepted},
	} {
		if got := answerFor(c.u, c.tomorrow, c.cancelFirst); got != c.want {
			t.Errorf("the party %.4f, tomorrow %v, told of the cancellation first %v: %q, want %q", c.u, c.tomorrow, c.cancelFirst, got, c.want)
		}
	}
	// A party's number is its own: the same each time, and between 0 and 1.
	for _, loc := range []string{"PAX001", "PAX002", "ABCDEF"} {
		u := AnswerDraw(loc)
		if u != AnswerDraw(loc) || u <= 0 || u >= 1 {
			t.Errorf("the number of %s is %v", loc, u)
		}
		if got, want := answerOf(loc, false, false), answerFor(u, false, false); got != want {
			t.Errorf("%s answers %q, and its number %v gives %q", loc, got, u, want)
		}
	}
	if AnswerDraw("PAX001") == AnswerDraw("PAX002") && AnswerDraw("PAX002") == AnswerDraw("PAX003") {
		t.Error("3 bookings have 1 number")
	}
}

// The carrier keeps the first word that each booking had of a cancelled
// flight: the minute, and whether it was the cancellation with no flight
// yet. BA0100 from XAA is cancelled, and the world's clock is at minute
// 123, then 200.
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
	for loc, want := range map[string]heard{"L1": {at: 123, cancelFirst: true}, "L2": {at: 200}} {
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
	if got, _ := r.heardOf("100/XAA", "L7"); got != (heard{cancelFirst: true}) {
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
