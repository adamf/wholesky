package host

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/queue"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// A party's number for a delay is its own: the same each time, between 0
// and 1, and another number than the party has for a cancellation.
func TestThePartysNumberForADelay(t *testing.T) {
	same := 0
	for _, loc := range []string{"PAX001", "PAX002", "PAX003", "ABCDEF"} {
		u := DelayDraw(loc)
		if u != DelayDraw(loc) || u <= 0 || u >= 1 {
			t.Errorf("the number of %s for a delay is %v", loc, u)
		}
		if u == AnswerDraw(loc) {
			same++
		}
	}
	if same == 4 {
		t.Error("each of 4 bookings has 1 number for a delay and for a cancellation")
	}
}

// The carrier keeps the minute at which the new times of a delay reached
// each booking. The world's clock is at minute 475, then 480.
//
//   - L1 is told the new times of BA0100 at 475, and again at 480: its
//     first word is at 475.
//   - A notice of another carrier's flight with the same number is not of
//     this flight.
//   - The notice of a cancellation is no word of new times.
func TestTheMinuteThatABookingHadTheNewTimes(t *testing.T) {
	minute := 475
	r := &reaccom{flights: map[string]*reaccomFlight{}, world: ReaccomWorld{Minute: func() int { return minute }}}
	sink := noticeSink{carrier: "BA", r: r}
	on := func(carrier, number string) notify.Flight {
		return notify.Flight{Carrier: carrier, Number: number, Board: "XAA", Off: "XBB"}
	}
	ctx := context.Background()
	sink.Deliver(ctx, notify.Notice{Kind: notify.Retimed, Locator: "L1", Flight: on("BA", "0100")})   //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Retimed, Locator: "L2", Flight: on("LH", "0100")})   //nolint:errcheck
	sink.Deliver(ctx, notify.Notice{Kind: notify.Cancelled, Locator: "L3", Flight: on("BA", "0100")}) //nolint:errcheck
	minute = 480
	sink.Deliver(ctx, notify.Notice{Kind: notify.Retimed, Locator: "L1", Flight: on("BA", "0100")}) //nolint:errcheck
	if got, ok := r.newTimes["100/XAA"]["L1"]; !ok || got != 475 {
		t.Errorf("L1 had the new times at minute %d (%v), want 475", got, ok)
	}
	if len(r.newTimes["100/XAA"]) != 1 {
		t.Errorf("the bookings that had the new times of BA0100 are %v, want L1 alone", r.newTimes["100/XAA"])
	}
}

// A delay breaks a connection when the delayed flight lands later than the
// minimum connecting time before the flight onward leaves. BA0100 lands at
// XBB at 11:40, minute 700. The station's own time is not known here, so a
// connection needs 45 minutes. Each case is 1 booking of BA0100 with 1
// other flight.
//
//   - BA0600 leaves XBB at 14:00, minute 840. With 95 minutes of delay
//     BA0100 lands at 795, and 795 + 45 = 840: the party makes it. With 96
//     it does not.
//   - The day has BA0600 itself 30 minutes late: with 96 minutes the party
//     makes it, and with 126 it does not.
//   - LH0700 is another carrier's, and leaves at its schedule of 14:00.
//   - A flight of another date, a flight from another airport, a flight
//     that the booking has before BA0100, and a seat that is cancelled are
//     no connection onward.
func TestADelayThatBreaksAConnection(t *testing.T) {
	late := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	onward := world.Flight{Carrier: "BA", Number: "0600", From: "XBB", To: "XCC", DepMin: 840, ArrMin: 900}
	before := world.Flight{Carrier: "BA", Number: "0050", From: "XBB", To: "XAA", DepMin: 400, ArrMin: 500}
	r := &reaccom{legs: map[string]world.Flight{"600/XBB": onward, "50/XBB": before}}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	seg := func(carrier, number, board, off, wire, dep, status string) pnr.Segment {
		return pnr.Segment{Type: pnr.SegmentAir, Carrier: carrier, FlightNum: number, Board: board, Off: off, WireDate: wire, DepartTime: dep, Status: status, Seats: 1}
	}
	first := seg("BA", "0100", "XAA", "XBB", "26NOV", "1000", "HK")
	for _, c := range []struct {
		name    string
		other   pnr.Segment
		delay   int
		onDelay int
		want    bool
	}{
		{"its own flight onward, made by 0 minutes", seg("BA", "0600", "XBB", "XCC", "26NOV", "1400", "HK"), 95, 0, false},
		{"its own flight onward, missed by 1 minute", seg("BA", "0600", "XBB", "XCC", "26NOV", "1400", "HK"), 96, 0, true},
		{"the flight onward is 30 minutes late too", seg("BA", "0600", "XBB", "XCC", "26NOV", "1400", "HK"), 96, 30, false},
		{"and that is not enough", seg("BA", "0600", "XBB", "XCC", "26NOV", "1400", "HK"), 126, 30, true},
		{"another carrier's flight, made", seg("LH", "0700", "XBB", "XCC", "26NOV", "1400", "HK"), 95, 30, false},
		{"another carrier's flight, missed", seg("LH", "0700", "XBB", "XCC", "26NOV", "1400", "HK"), 96, 30, true},
		{"another carrier's flight with the number of the carrier's own", seg("LH", "0600", "XBB", "XCC", "26NOV", "1400", "HK"), 96, 30, true},
		{"a flight of the next day", seg("BA", "0600", "XBB", "XCC", "27NOV", "1400", "HK"), 400, 0, false},
		{"a flight from another airport", seg("BA", "0600", "XHB", "XCC", "26NOV", "1400", "HK"), 400, 0, false},
		{"a flight before the delayed one", seg("BA", "0050", "XBB", "XAA", "26NOV", "0640", "HK"), 400, 0, false},
		{"a seat that is cancelled", seg("BA", "0600", "XBB", "XCC", "26NOV", "1400", "XX"), 400, 0, false},
		{"another carrier's flight with no time", seg("LH", "0700", "XBB", "XCC", "26NOV", "", "HK"), 400, 0, false},
	} {
		tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
		tn.departureDelay = func(f world.Flight, _ time.Time) int {
			if f.Number == "0600" {
				return c.onDelay
			}
			return 0
		}
		rec := &pnr.PNR{Segments: []pnr.Segment{first, c.other}}
		if got := tn.breaksConnection(r, rec, &rec.Segments[0], late, day, c.delay); got != c.want {
			t.Errorf("%s, with %d minutes of delay: breaks %v, want %v", c.name, c.delay, got, c.want)
		}
	}
}

// Another flight for a party of a delayed flight is of the same day and
// lands before the delayed flight now lands, at minute 900. BA0102 lands
// at 820 by its schedule, and BA0304 at 1200.
//
//   - BA0102 lands sooner. With the day's 79 minutes of delay it lands at
//     899, and with 80 at 900, which is not sooner.
//   - A way over 2 flights is read at its last flight.
//   - A flight of tomorrow is no way, and neither is a way with no flight.
//   - Another carrier's flight lands at its schedule: 14:59 is sooner and
//     15:00 is not. Its arrival after midnight is of the next day.
func TestAnotherFlightLandsBeforeTheDelayedOne(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	r := &reaccom{legs: map[string]world.Flight{
		"102/XAA": {Carrier: "BA", Number: "0102", From: "XAA", To: "XBB", DepMin: 720, ArrMin: 820},
		"200/XAA": {Carrier: "BA", Number: "0200", From: "XAA", To: "XHB", DepMin: 630, ArrMin: 690},
		"304/XHB": {Carrier: "BA", Number: "0304", From: "XHB", To: "XBB", DepMin: 1100, ArrMin: 1200},
	}}
	job := reaccomJob{day: day, sooner: 900}
	leg := func(carrier, number, board string, on time.Time, dep, arr string) irops.Candidate {
		return irops.Candidate{Carrier: carrier, FlightNum: number, Board: board, Depart: on, DepartTime: dep, ArriveTime: arr}
	}
	for _, c := range []struct {
		name  string
		legs  []irops.Candidate
		delay int
		want  bool
	}{
		{"the carrier's own flight on time", []irops.Candidate{leg("BA", "0102", "XAA", day, "1200", "1340")}, 0, true},
		{"79 minutes late", []irops.Candidate{leg("BA", "0102", "XAA", day, "1200", "1340")}, 79, true},
		{"80 minutes late", []irops.Candidate{leg("BA", "0102", "XAA", day, "1200", "1340")}, 80, false},
		{"over the hub, landing at 20:00", []irops.Candidate{leg("BA", "0200", "XAA", day, "1030", "1130"), leg("BA", "0304", "XHB", day, "1820", "2000")}, 0, false},
		{"a flight of tomorrow", []irops.Candidate{leg("BA", "0102", "XAA", day.AddDate(0, 0, 1), "1200", "1340")}, 0, false},
		{"no flight", nil, 0, false},
		{"another carrier's flight at 14:59", []irops.Candidate{leg("LH", "0900", "XAA", day, "1050", "1459")}, 0, true},
		{"another carrier's flight at 15:00", []irops.Candidate{leg("LH", "0900", "XAA", day, "1050", "1500")}, 0, false},
		{"another carrier's flight with the number of the carrier's own", []irops.Candidate{leg("LH", "0102", "XAA", day, "1050", "1500")}, 0, false},
		{"another carrier's flight that lands after midnight", []irops.Candidate{leg("LH", "0900", "XAA", day, "1450", "0010")}, 0, false},
		{"another carrier's flight with no time", []irops.Candidate{leg("LH", "0900", "XAA", day, "", "")}, 0, false},
	} {
		tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
		tn.inboundDelay = func(world.Flight, time.Time) int { return c.delay }
		if got := tn.landsBefore(r, irops.Routing{Legs: c.legs}, job); got != c.want {
			t.Errorf("%s: lands before %v, want %v", c.name, got, c.want)
		}
	}
}

// The flights that a party is offered, against the trip that it had,
// worked by hand. BA0100 from XAA to XBB was to leave at 10:00, minute 600,
// and to land at 11:40, minute 700. The carrier's own flights have the
// times of the schedule, and another carrier's those of the segment.
//
//   - BA0102 lands at 13:40: 120 minutes late.
//   - BA0200 and BA0302 over the hub land at 13:20: 100 minutes late.
//   - BA0098 leaves at 08:00 and lands at 09:40: 120 minutes early, and
//     120 minutes sooner.
//   - BA0102 of the next day lands 24 hours and 120 minutes late.
//   - The party flew on to XCC on BA0600, which lands at 13:40, minute 820.
//     BA0400 direct lands at 11:40: 120 minutes sooner than the trip was
//     to end.
//   - The party reaches XBB on LH0902 and keeps BA0600: the end of its
//     trip is as it was.
//   - LH0950 leaves at 23:00 and lands at 01:00 on the next day, minute
//     1500: 800 minutes late.
//   - The party came in on BA0050 at 06:40 and keeps it: its first flight
//     is no earlier than it was.
func TestTheFlightsThatAPartyIsOffered(t *testing.T) {
	leg := func(number, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "BA", Number: number, From: from, To: to, DepMin: dep, ArrMin: arr}
	}
	r := &reaccom{legs: map[string]world.Flight{}}
	for _, f := range []world.Flight{leg("0098", "XAA", "XBB", 480, 580), leg("0102", "XAA", "XBB", 720, 820), leg("0200", "XAA", "XHB", 630, 690),
		leg("0302", "XHB", "XBB", 715, 800), leg("0600", "XBB", "XCC", 760, 820), leg("0400", "XAA", "XCC", 640, 700), leg("0050", "XDD", "XAA", 400, 500)} {
		r.legs[strings.TrimLeft(f.Number, "0")+"/"+f.From] = f
	}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
	dead := leg("0100", "XAA", "XBB", 600, 700)
	seg := func(carrier, number, board, wire, dep, arr string) pnr.Segment {
		return pnr.Segment{Type: pnr.SegmentAir, Carrier: carrier, FlightNum: number, Board: board, WireDate: wire, DepartTime: dep, ArriveTime: arr, Status: "HK"}
	}
	for _, c := range []struct {
		name          string
		held, dropped []pnr.Segment
		before        []string
		late, early   int
	}{
		{"the next flight of the pair", []pnr.Segment{seg("BA", "0102", "XAA", "26NOV", "", "")}, nil, nil, 120, 0},
		{"over the hub", []pnr.Segment{seg("BA", "0200", "XAA", "26NOV", "", ""), seg("BA", "0302", "XHB", "26NOV", "", "")}, nil, nil, 100, 0},
		{"an earlier flight", []pnr.Segment{seg("BA", "0098", "XAA", "26NOV", "", "")}, nil, nil, -120, 120},
		{"the next day", []pnr.Segment{seg("BA", "0102", "XAA", "27NOV", "", "")}, nil, nil, 1560, 0},
		{"direct, where the trip went on", []pnr.Segment{seg("BA", "0400", "XAA", "26NOV", "", "")}, []pnr.Segment{seg("BA", "0600", "XBB", "26NOV", "", "")}, nil, -120, 0},
		{"the flight onward is kept", []pnr.Segment{seg("LH", "0902", "XAA", "26NOV", "1010", "1150"), seg("BA", "0600", "XBB", "26NOV", "", "")}, nil, []string{"BA600/XBB/26NOV"}, 0, 0},
		{"another carrier's flight over midnight", []pnr.Segment{seg("LH", "0950", "XAA", "26NOV", "2300", "0100")}, nil, nil, 800, 0},
		{"another carrier's flight at 09:00", []pnr.Segment{seg("LH", "0890", "XAA", "26NOV", "0900", "1040")}, nil, nil, -60, 60},
		{"another carrier's flight with the number of the carrier's own", []pnr.Segment{seg("LH", "0102", "XAA", "26NOV", "0900", "1040")}, nil, nil, -60, 60},
		{"the flight that came in is kept", []pnr.Segment{seg("BA", "0050", "XDD", "26NOV", "", ""), seg("BA", "0102", "XAA", "26NOV", "", "")}, nil, []string{"BA50/XDD/26NOV"}, 120, 0},
		{"a segment with no time", []pnr.Segment{seg("LH", "0950", "XAA", "26NOV", "", "")}, nil, nil, 0, 0},
		{"no flight", nil, nil, nil, 0, 0},
	} {
		before := map[string]bool{}
		for _, k := range c.before {
			before[k] = true
		}
		late, early := tn.offered(r, dead, "26NOV", irops.Outcome{Held: c.held, Dropped: c.dropped}, before)
		if late != c.late || early != c.early {
			t.Errorf("%s: %d minutes late and %d early, want %d and %d", c.name, late, early, c.late, c.early)
		}
	}
	// What a booking held beside the cancelled flight: its live flights.
	rec := &pnr.PNR{Segments: []pnr.Segment{seg("BA", "0100", "XAA", "26NOV", "", ""), seg("BA", "0600", "XBB", "26NOV", "", ""), seg("BA", "0050", "XDD", "26NOV", "", "")}}
	rec.Segments[2].Status = "XX"
	if got := heldBeside(rec, &rec.Segments[0]); len(got) != 1 || !got["BA600/XBB/26NOV"] {
		t.Errorf("the booking held %v beside BA0100, want BA0600 alone", got)
	}
}

// Whose booking it is to move. A record that came over a link from a
// distribution system is that system's: a teletype link gives it the
// channel typeb, and an EDIFACT link gives it the system as its party and
// no channel. A record that the carrier sold, or that the day's fill wrote
// for an agency's sale, has a channel, and the carrier moves it.
func TestWhoseBookingItIsToMove(t *testing.T) {
	for _, c := range []struct {
		origin pnr.Origin
		want   bool
	}{
		{pnr.Origin{Party: "1G", Channel: "typeb"}, false},
		{pnr.Origin{Party: "1G", Channel: "edifact"}, false},
		{pnr.Origin{Party: "1G", Agent: "12345678"}, false},
		{pnr.Origin{}, true},
		{pnr.Origin{Party: "BA", Agent: "web", Channel: "direct"}, true},
		{pnr.Origin{Party: "BA", Channel: "api"}, true},
		{pnr.Origin{Party: "BA", Agent: "12345678", Channel: "ndc"}, true},
		{pnr.Origin{Party: "1G", Agent: "12345678", Channel: "ota"}, true},
		{pnr.Origin{Party: "1G", Agent: "1G0001", Channel: "gds"}, true},
	} {
		if got := reaccomMoves(&pnr.PNR{Origin: c.origin}); got != c.want {
			t.Errorf("a record with the origin %+v: the carrier moves it %v, want %v", c.origin, got, c.want)
		}
	}
}

// An answer that is in the desk's queue when the right goes is not taken.
// BA0100 is 240 minutes late, which gives the right to the money back,
// and the party of 2 seats, whose own number says that it asks for the
// money back, was told: its answer is in the desk's queue. Before the desk
// takes it, the carrier makes the delay 120 minutes, which gives no right.
// The desk then comes to the answer, and the machine of the passenger
// refuses it: the party has no refund, no answer and its 2 seats, and the
// world is not told of a refund.
func TestAnAnswerInTheDesksQueueWhenTheRightGoes(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	loc := ""
	for n := 1; loc == ""; n++ {
		if l := fmt.Sprintf("ASK%03d", n); DelayDraw(l) < refundToday {
			loc = l
		}
	}
	mem := store.NewMem()
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Store: mem, bootCtx: ctx, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	refunded := false
	r := &reaccom{flights: map[string]*reaccomFlight{}, queues: &queue.Manager{Store: tn.Store, Log: tn.log}, world: ReaccomWorld{
		// An arrival 3 hours late gives the right, as on a domestic flight
		// of the United States.
		MayRefund: func(_ world.Flight, _, arr int) bool { return arr >= 180 },
		Refunded:  func(string) { refunded = true },
	}}
	tn.reaccom = r
	rec := &pnr.PNR{RecordLocator: loc, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day, Origin: pnr.Origin{Party: "BA", Channel: "direct"},
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "SMITH", Given: "JOHN"}},
		Segments:   []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0100", Class: "Y", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: 2}}}
	if err := mem.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
	fl := &delayedFlight{by: map[string]DelayedParty{loc: {Locator: loc, Seats: 2, Class: "Y", Told: true, ToldAt: 360}}, waits: map[string]reaccomJob{}, right: true, waiting: 1}
	fl.Flight, fl.Board, fl.Off, fl.DepMin, fl.DepDelay, fl.ArrDelay = "BA0100", "XAA", "XBB", 600, 240, 240
	r.delays = map[string]*delayedFlight{reaccomKey(f): fl}
	job := reaccomJob{f: f, day: day, reason: whyDelayed, again: loc, refs: []int{1}, delay: true, sooner: 940}
	// The right goes while the answer waits for the desk.
	tn.answerDelay(ctx, f, day, 120, 120)
	if fl.right || fl.DepDelay != 120 {
		t.Fatalf("with 120 minutes the flight's record is %+v with the right %v, want 120 minutes and no right", fl.Delayed, fl.right)
	}
	tn.answerDelayed(r, job)
	m := fl.by[loc]
	if m.Answer != "" || m.Refunded || m.Kind != "" || refunded || fl.waiting != 0 || fl.Refunded != 0 {
		t.Errorf("the party whose answer was in the queue: %+v, the world told of a refund %v, %d answers to take\nwant no answer, no refund and 0", m, refunded, fl.waiting)
	}
	if got, _ := mem.GetPNR(ctx, loc); got == nil || got.Segments[0].Status != "HK" {
		t.Errorf("the party's booking after the answer: %+v, want its 2 seats on BA0100", got)
	}
}
