package host

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"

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
