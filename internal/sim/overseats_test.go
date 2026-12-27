package sim

import "testing"

// What a cabin over its seats is. A cabin of 138 seats may hold 144
// bookings at departure, and a time frame of its booking window was
// authorised 146.
//
//   - 144 bookings: at its limit, overbooked as the carrier meant.
//   - 145 and 146: over the limit at departure and no more than the
//     frame's 146. The bookings that the carrier expected to be cancelled
//     were not.
//   - 147: more than the carrier authorised at any time. Oversold.
//   - A carrier that keeps no figure for its frames has 0 there: 145 is
//     then oversold.
func TestWhatACabinOverItsSeatsIs(t *testing.T) {
	for _, c := range []struct {
		sold, authorized, most, want int
	}{
		{139, 144, 146, overbooked},
		{144, 144, 146, overbooked},
		{145, 144, 146, notCancelled},
		{146, 144, 146, notCancelled},
		{147, 144, 146, oversold},
		{145, 144, 0, oversold},
		{145, 144, 144, oversold},
	} {
		if got := overTheSeats(c.sold, c.authorized, c.most); got != c.want {
			t.Errorf("%d bookings with a limit of %d and a most of %d: %d, want %d", c.sold, c.authorized, c.most, got, c.want)
		}
	}
}
