package rm

import (
	"path/filepath"
	"testing"
)

// A cabin may hold more bookings in a time frame when its record says
// that some of them are cancelled before departure.
//
// A cabin of 100 seats has the same 7 departures on its record. No
// booking is held when the window opens. From the second time frame on
// the cabin holds 100 bookings when each frame begins. Of those held at
// the start of frames 1 to 7, 20 are cancelled before departure. Of
// those held at the start of frames 8 to 14, 10 are. Of those held at
// the start of the last frame, 2 are. So 0.80, 0.90 and 0.98 of the
// bookings stay.
//
// The cabin may hold 107 bookings at departure. In a frame it may hold
// 107 over the share that stays, rounded down, and no more than 120:
// 107 / 0.80 = 133.75 gives 120, 107 / 0.90 = 118.9 gives 118, and
// 107 / 0.98 = 109.2 gives 109. The first frame has 107.
//
// Given that the last frame's limit is 109, the limit of a frame is 109
// times 0.98 over the share that stays: 118.7 gives 118, and 133.5
// gives 120.
func TestACabinMayHoldMoreBookingsWhileSomeWillBeCancelled(t *testing.T) {
	m := New()
	m.Departures = 1e12 // remembered in full, so the figures are the ones worked above
	key := Key("UA", "123", "ORD", "Y")
	c := m.Cabin(key, []string{"Y", "Q"})
	var held, lost, taken [Frames]int
	for g := 1; g < Frames; g++ {
		held[g] = 100
		switch {
		case g <= 7:
			lost[g] = 20
		case g <= 14:
			lost[g] = 10
		default:
			lost[g] = 2
		}
	}
	taken[8] = 5
	same := func(got [Frames]int, want func(g int) int) bool {
		for g := range got {
			if got[g] != want(g) {
				return false
			}
		}
		return true
	}
	for d := 0; d < Warm-1; d++ {
		c.Cancelled(held, lost, taken)
	}
	// 6 departures are not a record yet: each frame has the limit at
	// departure.
	if share, ok := c.Staying(1); ok || share < 0.7999 || share > 0.8001 {
		t.Errorf("after %d departures %.4f of the bookings stay from frame 1 (%v); want 0.80 and no record yet", Warm-1, share, ok)
	}
	if got := c.Profile(100, 107, Frames); !same(got, func(int) int { return 107 }) {
		t.Errorf("after %d departures the cabin may hold %v; want 107 in each frame", Warm-1, got)
	}
	c.Cancelled(held, lost, taken)
	for g, want := range map[int]float64{0: 1, 1: 0.80, 7: 0.80, 8: 0.90, 14: 0.90, 15: 0.98} {
		if share, ok := c.Staying(g); !ok || share < want-1e-9 || share > want+1e-9 {
			t.Errorf("%.4f of the bookings stay from frame %d (%v); want %.2f", share, g, ok, want)
		}
	}
	profile := func(g int) int {
		switch {
		case g == 0:
			return 107
		case g <= 7:
			return 120
		case g <= 14:
			return 118
		}
		return 109
	}
	if got := c.Profile(100, 107, Frames); !same(got, profile) {
		t.Errorf("with 107 bookings at departure the cabin may hold %v; want 107, then 120, then 118, and 109 in the last frame", got)
	}
	if got := c.Profile(100, 109, Frames-1); !same(got, func(g int) int { return max(profile(g), 109) }) {
		t.Errorf("with 109 bookings in the last frame the cabin may hold %v; want 109, then 120, then 118, and 109", got)
	}
	// A limit that is over a fifth above the seats is not raised.
	if got := c.Profile(100, 125, Frames); !same(got, func(int) int { return 125 }) {
		t.Errorf("with 125 bookings at departure the cabin may hold %v; want 125 in each frame", got)
	}
	// The record has 5 bookings cancelled in frame 8 at each departure.
	if got := c.Cancellations(); got[8] < 4.999 || got[8] > 5.001 || got[7] != 0 {
		t.Errorf("the record has %.3f bookings cancelled in frame 8 and %.3f in frame 7; want 5 and 0", got[8], got[7])
	}
	// The record is in the file.
	path := filepath.Join(t.TempDir(), "state.json.rm")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	back := New()
	if err := back.Load(path); err != nil {
		t.Fatal(err)
	}
	if got := back.Peek(key).Profile(100, 107, Frames); !same(got, profile) {
		t.Errorf("read back, the cabin may hold %v", got)
	}
	// A copy of the carrier's records has the record, and a departure
	// that is added to the copy is not added to the carrier's. With 8
	// more departures in which no booking is cancelled, 7 of 15 times
	// 20 of 100 are cancelled from frame 1: 0.9067 stay, and 107 over
	// that is 118.
	twin, err := m.CopyOf("UA")
	if err != nil {
		t.Fatal(err)
	}
	if got := twin.Peek(key).Profile(100, 107, Frames); !same(got, profile) {
		t.Errorf("in a copy of the records the cabin may hold %v", got)
	}
	for d := 0; d < 8; d++ {
		twin.Peek(key).Cancelled(held, [Frames]int{}, [Frames]int{})
	}
	if got := twin.Peek(key).Profile(100, 107, Frames); got[1] != 118 {
		t.Errorf("after 8 departures with no cancellation the copy may hold %d bookings in frame 1; want 118", got[1])
	}
	if got := c.Profile(100, 107, Frames); !same(got, profile) {
		t.Errorf("after 8 departures were added to a copy, the carrier's own cabin may hold %v", got)
	}
}
