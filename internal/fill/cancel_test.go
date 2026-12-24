package fill

import (
	"math"
	"testing"

	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// canceller is a traveller as someone is, with the draw that decides the
// cancellation.
func canceller(lead int, cancel float64) drawn {
	d := someone(lead, 0.9)
	d.cancel = cancel
	return d
}

// A booking that is cancelled gives its seat back in the time frame of
// the cancellation, and a later traveller buys it. The carrier gives
// back a fare that can be refunded and keeps one that cannot.
//
// Flight 0001 has 10 seats and sells full fare alone, which can be
// refunded. Its 13 travellers, in the order of their bookings:
//
//   - 30 days out, a traveller with a draw of 0.19. Full fare booked 30
//     days out with that draw is cancelled 20 days out
//     (TestABookingIsCancelledOnTheDayThatItsDrawGives).
//   - 25 days out, 9 travellers. The flight now holds 10 bookings.
//   - 21 days out, 1 traveller. The flight is full, and turns the
//     traveller away.
//   - 20 days out, 1 traveller. The first booking is cancelled on that
//     day, so a seat is on sale again, and the traveller buys it.
//   - 16 days out, 1 traveller, whom the full flight turns away.
//
// So the flight holds 10 bookings at departure, 1 booking was cancelled,
// and its limits turned 2 travellers away. It earns 10 full fares: the
// fare of the cancelled booking went back.
//
// Flight 0002 sells full fare and class B, which cannot be refunded and
// costs less. A traveller books B 30 days out with a draw of 0.002. The
// probability is 0.0015 on the day of the booking and 0.003 by the day
// after, so the booking is cancelled 29 days out. A second traveller
// books B 28 days out. A third books B 10 days out with the same draw,
// and cancels 9 days out, after the flight's last traveller has come.
// The flight holds 1 booking at departure and earns 3 fares of B: the
// carrier keeps the fares of the 2 cancelled bookings.
//
// The record of flight 0001 holds the bookings that are held at
// departure, by the time frame in which each was made: 9 in the frame
// of 25 days out and 1 in the frame of 20 days out. The cancelled
// booking is not a sale in it. Full fare was on sale for each look of
// those 2 frames, so the record forecasts 9 and 1. The forecast for the
// window is 10: it is of the bookings that stay.
//
// The record of cancellations has 1 booking cancelled in the frame of
// 20 days out. When that frame began the cabin held 10 bookings, and 1
// of them was cancelled later, so 0.9 of them stay. The same holds for
// the frame of 21 days out. When the frame after began, the cabin held
// 10 bookings and all of them stay.
func TestABookingThatIsCancelledGivesItsSeatBack(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		flight("0001", "AAA", "BBB", 8*60, 10*60, 10),
		flight("0002", "CCC", "DDD", 8*60, 10*60, 10),
	}}
	pool := map[string][]drawn{
		"0001": append(append([]drawn{canceller(30, 0.19)}, people(9, 25)...), someone(21, 0.9), someone(20, 0.9), someone(16, 0.9)),
		"0002": {canceller(30, 0.002), someone(28, 0.9), canceller(10, 0.002)},
	}
	rules := &rm.Plan{Rules: []rm.Rule{{Floor: ptr("Y")}, {Flight: "0002", Board: "CCC", Floor: ptr("B")}}}
	rules.Prepare()
	mem := rm.New()
	plan, each := handSold(t, m, mem, pool, func(o *Options) {
		o.Rules = func(f world.Flight) *rm.Selling { return rules.Selling(f.Number, f.From, f.To) }
	})
	tf := tariff.FromManifest(m)
	full, b := TripFares(tf, "UA", m.Flights[0])["Y"], TripFares(tf, "UA", m.Flights[1])["B"]
	if full <= b || b <= 0 {
		t.Fatalf("full fare is %d cents and class B %d", full, b)
	}
	one, two := each["0001"], each["0002"]
	if one.Booked != 10 || one.Cancelled != 1 || one.Spilled != 2 || one.Kept != 0 || one.Fares != 10*full || one.Classes["Y"] != 10 {
		t.Errorf("UA0001 holds %d bookings (%d in Y), %d cancelled, %d turned away, and earned %d cents with %d kept; want 10, 1, 2, and %d with 0",
			one.Booked, one.Classes["Y"], one.Cancelled, one.Spilled, one.Fares, one.Kept, 10*full)
	}
	if two.Booked != 1 || two.Cancelled != 2 || two.Spilled != 0 || two.Kept != 2*b || two.Fares != 3*b || two.Classes["B"] != 1 {
		t.Errorf("UA0002 holds %d bookings (%d in B), %d cancelled, %d turned away, and earned %d cents with %d kept; want 1, 2, 0, and %d with %d",
			two.Booked, two.Classes["B"], two.Cancelled, two.Spilled, two.Fares, two.Kept, 3*b, 2*b)
	}
	if plan.Sold != 11 || plan.Boarded != 11 || plan.Cancelled != 3 || plan.Kept != 2*b || plan.Refunded != full || plan.Fares != 10*full+3*b || plan.Records != 11 {
		t.Errorf("the day holds %d seats in %d records, flies %d, with %d cancelled, %d cents kept, %d given back and %d earned; want 11 in 11, 11, 3, %d, %d and %d",
			plan.Sold, plan.Records, plan.Boarded, plan.Cancelled, plan.Kept, plan.Refunded, plan.Fares, 2*b, full, 10*full+3*b)
	}
	cab := mem.Peek(rm.Key("UA", "0001", "AAA", "Y"))
	last := cab.Last()
	for frame, want := range map[int]int{rm.FrameOf(30): 0, rm.FrameOf(25): 9, rm.FrameOf(21): 0, rm.FrameOf(20): 1} {
		if got := last[frame][0]; got != want {
			t.Errorf("the record of UA0001 holds %d bookings in Y in frame %d; want %d", got, frame, want)
		}
	}
	if got := cab.ToCome(0, 1, tariff.Share)[0]; math.Abs(got.Mean-10) > 1e-3 {
		t.Errorf("the record of UA0001 forecasts %.3f in Y; want 10", got.Mean)
	}
	gone := cab.Cancellations()
	for frame, want := range map[int]float64{rm.FrameOf(30): 0, rm.FrameOf(21): 0, rm.FrameOf(20): 1} {
		if math.Abs(gone[frame]-want) > 1e-9 {
			t.Errorf("the record of UA0001 has %.2f bookings cancelled in frame %d; want %.0f", gone[frame], frame, want)
		}
	}
	for frame, want := range map[int]float64{rm.FrameOf(21): 0.9, rm.FrameOf(20): 0.9, rm.FrameOf(20) + 1: 1} {
		if got, _ := cab.Staying(frame); math.Abs(got-want) > 1e-9 {
			t.Errorf("by the record of UA0001, %.3f of the bookings held at the start of frame %d stay; want %.1f", got, frame, want)
		}
	}
}

// A trip over 2 legs that is cancelled gives back the seat on each leg.
//
// The carrier flies AAA to HHH with 1 seat and HHH to ZZZ with 2. A
// traveller books the 2 flights 30 days out at full fare and, with a
// draw of 0.19, cancels 20 days out.
//
// The first flight has 2 more travellers. The one who books 25 days out
// finds the seat taken. The one who books 10 days out buys it.
//
// The second flight has 3 travellers of its own. Of the 2 who book 25
// days out, the first takes the free seat and the second finds none.
// The one who books 10 days out buys the seat that came back.
//
// So the first flight holds 1 booking, made in the frame of 10 days
// out, and turned 1 traveller away. The second holds 2, 1 made in the
// frame of 25 days out and 1 in the frame of 10 days out, and turned 1
// away. Each flight had 1 seat cancelled. The through fare went back.
func TestACancelledTripOverTwoLegsGivesBothSeatsBack(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		flight("0010", "AAA", "HHH", 8*60, 9*60, 1),
		flight("0020", "HHH", "ZZZ", 10*60, 12*60, 2),
	}}
	through := canceller(30, 0.19)
	through.connect = 0.1
	pool := map[string][]drawn{
		"0010": {through, someone(25, 0.9), someone(10, 0.9)},
		"0020": {someone(25, 0.9), someone(25, 0.9), someone(10, 0.9)},
	}
	mem := rm.New()
	plan, each := handSold(t, m, mem, pool, nil)
	for number, w := range map[string]Result{"0010": {Booked: 1, Cancelled: 1, Spilled: 1}, "0020": {Booked: 2, Cancelled: 1, Spilled: 1}} {
		if got := each[number]; got.Booked != w.Booked || got.Cancelled != w.Cancelled || got.Spilled != w.Spilled || got.Kept != 0 {
			t.Errorf("UA%s holds %d bookings, %d cancelled, %d turned away, %d cents kept; want %d, %d, %d and 0",
				number, got.Booked, got.Cancelled, got.Spilled, got.Kept, w.Booked, w.Cancelled, w.Spilled)
		}
	}
	fare := TripFares(tariff.FromManifest(m), "UA", m.Flights[0], m.Flights[1])["Y"]
	if plan.Cancelled != 2 || plan.Connecting != 0 || plan.Sold != 3 || plan.Refunded != fare || plan.Kept != 0 || fare <= 0 {
		t.Errorf("the day has %d seats cancelled, %d trips over 2 legs, %d seats held and %d cents given back; want 2, 0, 3 and %d",
			plan.Cancelled, plan.Connecting, plan.Sold, plan.Refunded, fare)
	}
	first, second := mem.Peek(rm.Key("UA", "0010", "AAA", "Y")).Last(), mem.Peek(rm.Key("UA", "0020", "HHH", "Y")).Last()
	if a, b, c := first[rm.FrameOf(10)][0], second[rm.FrameOf(25)][0], second[rm.FrameOf(10)][0]; a != 1 || b != 1 || c != 1 {
		t.Errorf("the records hold %d bookings 10 days out on the first flight, and %d 25 days out and %d 10 days out on the second; want 1 of each", a, b, c)
	}
}

// A carrier that overbooks counts the bookings that will be cancelled.
//
// Flight 0001 has 10 seats and sells full fare alone. Each day it has
// the 13 travellers of TestABookingThatIsCancelledGivesItsSeatBack, and
// all who are booked at departure come.
//
// For 7 days the flight has no record and sells to its seats: 10
// bookings, 2 travellers turned away, nobody denied boarding. Its
// record then says that everybody comes, so the cabin may hold 10
// bookings at departure. Its record of cancellations says that 0.9 of
// the bookings held at the start of the frames of 21 and of 20 days out
// stay. In those frames the cabin may therefore hold 10 / 0.9 = 11.1
// bookings, which is 11.
//
// On day 8 the traveller who books 21 days out is the 11th booking and
// is sold. The first booking is cancelled 20 days out, which leaves 10.
// The traveller who books 20 days out is sold, which makes 11. The
// traveller who books 16 days out is in a frame with a limit of 10, and
// is turned away. No booking is cancelled after that, so 11 passengers
// come for 10 seats, and 1 is denied boarding.
//
// The 7 days are also sold as the days that a trial learns from, into
// a copy of the records. The copy learns the same, and day 8 is the
// same day.
func TestACarrierThatOverbooksCountsTheBookingsThatWillBeCancelled(t *testing.T) {
	for _, learning := range []bool{false, true} {
		countsTheBookingsThatWillBeCancelled(t, learning)
	}
}

func countsTheBookingsThatWillBeCancelled(t *testing.T, learning bool) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 10)}}
	pool := map[string][]drawn{
		"0001": append(append([]drawn{canceller(30, 0.19)}, people(9, 25)...), someone(21, 0.9), someone(20, 0.9), someone(16, 0.9)),
	}
	mem := rm.New()
	var change func(o *Options)
	if learning {
		// The carrier's own records hold the flight with no departure,
		// and the trial learns in a copy of them.
		key := rm.Key("UA", "0001", "AAA", "Y")
		mem.Cabin(key, tariff.Ladder()[4:])
		own := mem
		var err error
		if mem, err = own.CopyOf("UA"); err != nil {
			t.Fatal(err)
		}
		change = func(o *Options) { o.Trial, o.Learn = true, true }
		defer func() {
			if c := own.Peek(key); c.Departures() != 0 || c.Cancellations()[rm.FrameOf(20)] != 0 {
				t.Errorf("the carrier's own record holds %d departures after a trial learned in a copy", c.Departures())
			}
		}()
	}
	for day := 1; day <= rm.Warm; day++ {
		_, each := handSold(t, m, mem, pool, change)
		if got := each["0001"]; got.Booked != 10 || got.Limit != 10 || got.Spilled != 2 || got.Denied != 0 || got.Cancelled != 1 {
			t.Fatalf("on day %d UA0001 holds %d bookings of %d, turned %d away, denied %d and had %d cancelled; want 10 of 10, 2, 0 and 1",
				day, got.Booked, got.Limit, got.Spilled, got.Denied, got.Cancelled)
		}
	}
	cab := mem.Peek(rm.Key("UA", "0001", "AAA", "Y"))
	if got := cab.Profile(10, 10, rm.Frames); got[rm.FrameOf(21)] != 11 || got[rm.FrameOf(20)] != 11 || got[rm.FrameOf(16)] != 10 || got[rm.Frames-1] != 10 {
		t.Fatalf("by its record the cabin may hold %v; want 11 in the frames of 21 and of 20 days out, and 10 after them", got)
	}
	if learning {
		// The day that is measured leaves the records as they are.
		change = func(o *Options) { o.Trial = true }
	}
	_, each := handSold(t, m, mem, pool, change)
	if learning && cab.Departures() != rm.Warm {
		t.Errorf("the copy holds %d departures after the day that was measured; want %d", cab.Departures(), rm.Warm)
	}
	if got := each["0001"]; got.Booked != 11 || got.Limit != 10 || got.Spilled != 1 || got.Boarded != 10 || got.Denied != 1 || got.Cancelled != 1 {
		t.Errorf("on day %d UA0001 holds %d bookings, with %d at departure allowed, turned %d away, flew %d, denied %d and had %d cancelled; want 11, 10, 1, 10, 1 and 1",
			rm.Warm+1, got.Booked, got.Limit, got.Spilled, got.Boarded, got.Denied, got.Cancelled)
	}
}
