package refdata

import "testing"

// The table of the allowance of a scheduled block (block-allowance.csv)
// has 6 bands of distance, from 0, 500, 1,000, 1,500, 2,500 and 4,000 km,
// with 4.1, 4.8, 5.4, 5.4, 7.3 and 8.4 minutes. A band starts at its
// first kilometre, and the last has no end.
//
// The spread of the first band has -15.6 at the point 5, -2.3 at 50,
// -1.2 at 55, 14.3 at 90 and 23.4 at 95. Between 2 points it is a
// straight line: 52.5 is half of the way from -2.3 to -1.2, which is
// -1.75, and 92.5 is half of the way from 14.3 to 23.4, 18.85. A point
// under 5 has the figure of 5 and a point over 95 that of 95.
func TestTheTableOfTheAllowance(t *testing.T) {
	for _, c := range []struct {
		km, from  int
		allowance float64
	}{{0, 0, 4.1}, {499, 0, 4.1}, {500, 500, 4.8}, {999, 500, 4.8}, {1000, 1000, 5.4}, {1500, 1500, 5.4}, {2499, 1500, 5.4}, {2500, 2500, 7.3}, {3999, 2500, 7.3}, {4000, 4000, 8.4}, {15000, 4000, 8.4}} {
		if b := BlockAllowance(c.km); b.FromKM != c.from || b.Allowance != c.allowance {
			t.Errorf("%d km: the band from %d km with %v minutes, want from %d with %v", c.km, b.FromKM, b.Allowance, c.from, c.allowance)
		}
	}
	for _, km := range []int{0, 500, 1000, 1500, 2500, 4000} {
		b := BlockAllowance(km)
		for i := 1; i < len(b.Spread); i++ {
			if b.Spread[i] <= b.Spread[i-1] {
				t.Errorf("the band from %d km: the point %d has %v and the point before it %v", km, 5+5*i, b.Spread[i], b.Spread[i-1])
			}
		}
		if b.Spread[0] > -15 || b.Spread[0] < -25 || b.Spread[18] < 22 || b.Spread[18] > 28 || b.Spread[9] > -1 || b.Spread[9] < -3 {
			t.Errorf("the band from %d km has %v at the point 5, %v at 50 and %v at 95", km, b.Spread[0], b.Spread[9], b.Spread[18])
		}
	}
	first := BlockAllowance(300)
	for _, c := range [][2]float64{{50, -2.3}, {52.5, -1.75}, {5, -15.6}, {3, -15.6}, {0, -15.6}, {95, 23.4}, {99, 23.4}, {92.5, 18.85}, {90, 14.3}} {
		if got := first.Over(c[0]); got < c[1]-0.001 || got > c[1]+0.001 {
			t.Errorf("the point %v of the first band is %v minutes over the mean, want %v", c[0], got, c[1])
		}
	}
}
