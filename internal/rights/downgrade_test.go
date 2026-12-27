package rights

import "testing"

// A passenger paid 2,000.00 for a seat in business and was seated in
// premium economy, where the fare is 700.00.
//
//   - Under Regulation 261, on a flight of 1,200 kilometres: 30 % of the
//     fare, 600.00.
//   - On a flight of 1,500 kilometres: 30 % still.
//   - On a flight of 2,400 kilometres: 50 %, 1,000.00.
//   - On a flight of 5,000 kilometres inside the Community: 50 %.
//   - On a flight of 5,000 kilometres to another country: 75 %, 1,500.00.
//   - On a flight of 3,500 kilometres to another country: 50 %.
//   - Under the rule of the United States: the difference in fare,
//     1,300.00, at each distance.
//   - A passenger who paid less than the fare of the lower cabin is owed
//     nothing there.
func TestWhatADowngradeOwes(t *testing.T) {
	for _, c := range []struct {
		regime Regime
		km     int
		intra  bool
		want   int64
	}{
		{EU261, 1200, true, 60000},
		{EU261, 1500, false, 60000},
		{EU261, 2400, false, 100000},
		{EU261, 5000, true, 100000},
		{EU261, 5000, false, 150000},
		{EU261, 3500, false, 100000},
		{UK261, 5000, false, 150000},
		{US, 1200, false, 130000},
		{US, 5000, false, 130000},
		{None, 5000, false, 130000},
	} {
		if got := Downgrade(c.regime, c.km, c.intra, 200000, 70000); got != c.want {
			t.Errorf("%s at %d km (inside %v): %d cents, want %d", c.regime, c.km, c.intra, got, c.want)
		}
	}
	if got := Downgrade(US, 1200, false, 50000, 70000); got != 0 {
		t.Errorf("a fare under the fare of the lower cabin: %d, want 0", got)
	}
	if got := Downgrade(EU261, 1200, false, 0, 70000); got != 0 {
		t.Errorf("no fare: %d, want 0", got)
	}
	if got := Downgrade(US, 1200, false, 50000, -5); got != 50000 {
		t.Errorf("a lower fare under 0 counts as 0: %d, want 50000", got)
	}
}
