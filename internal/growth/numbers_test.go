package growth

import (
	"fmt"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A carrier has 9,999 flight numbers. An order that came due for a
// carrier that had used each of them looked for a free one for ever, and
// the world that was starting with the order in its schedule never
// started.
func TestAnOrderForACarrierWithNoFlightNumberLeft(t *testing.T) {
	existing := func(free ...int) []world.Flight {
		skip := map[int]bool{}
		for _, n := range free {
			skip[n] = true
		}
		var out []world.Flight
		for n := 1; n <= 9999; n++ {
			if !skip[n] {
				out = append(out, world.Flight{Carrier: "ZZ", Number: fmt.Sprintf("%04d", n), From: "AAA", To: "BBB", DepMin: 6 * 60})
			}
		}
		return out
	}
	schedule := func(ex []world.Flight) []world.Flight {
		t.Helper()
		done := make(chan []world.Flight, 1)
		go func() {
			done <- Schedule("ZZ", Order{From: "AAA", To: "CCC", Type: "320", Daily: 3, Aircraft: 1}, ex, map[string]bool{}, 800, 90, 40, 180, nil)
		}()
		select {
		case fs := <-done:
			return fs
		case <-time.After(10 * time.Second):
			t.Fatal("the schedule of an order is still looking for a flight number after 10 seconds")
			return nil
		}
	}
	if fs := schedule(existing()); len(fs) != 0 {
		t.Errorf("the carrier has no flight number left and the order was given %d flights", len(fs))
	}
	// 2 numbers left: 1 round trip, on those 2, and no third flight
	// without a way back.
	fs := schedule(existing(4321, 77))
	if len(fs) != 2 {
		t.Fatalf("2 flight numbers are left; the order was given %d flights: %+v", len(fs), fs)
	}
	got := map[string]bool{fs[0].Number: true, fs[1].Number: true}
	if !got["4321"] || !got["0077"] || fs[0].From != "AAA" || fs[1].From != "CCC" {
		t.Errorf("the round trip is %s %s-%s and %s %s-%s; the free numbers are 0077 and 4321", fs[0].Number, fs[0].From, fs[0].To, fs[1].Number, fs[1].From, fs[1].To)
	}
	// 3 numbers left: still 1 round trip.
	if fs := schedule(existing(4321, 77, 5000)); len(fs) != 2 {
		t.Errorf("3 flight numbers are left; the order was given %d flights", len(fs))
	}
}
