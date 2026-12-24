package tariff

import "testing"

// The probability that a booking is cancelled on a day on which it is
// held is 0.017 for a fare that can be refunded, 0.00075 for a fare with
// a change fee and 0.000375 for a fare that cannot be changed. It is
// twice that on the day of the booking and on the day after, and twice
// that from 7 days before departure.
func TestTheHazardOfACancellationIsByTheFareAndTheDay(t *testing.T) {
	for _, c := range []struct {
		class      string
		lead, days int
		want       float64
	}{
		{"Y", 30, 20, 0.017},    // refunded, and neither soon nor near
		{"F", 30, 20, 0.017},    // the front cabin's full fare is refunded too
		{"B", 30, 20, 0.00075},  // a change fee
		{"D", 30, 20, 0.00075},  // the front cabin's fare with a change fee
		{"N", 45, 20, 0.000375}, // no changes
		{"X", 30, 20, 0.00075},  // a class that is not on the ladder
		{"Y", 30, 30, 0.034},    // the day of the booking
		{"Y", 30, 29, 0.034},    // the day after
		{"Y", 30, 28, 0.017},    // 2 days after
		{"Y", 30, 8, 0.017},     // 8 days before departure
		{"Y", 30, 7, 0.034},     // 7 days before
		{"Y", 30, 0, 0.034},     // the day of departure
		{"Y", 1, 1, 0.068},      // booked the day before: soon and near
		{"Y", 1, 0, 0.068},      // and the day after that booking
		{"N", 30, 30, 0.00075},  // no changes, on the day of the booking
		{"V", 30, 3, 0.0015},    // a change fee, 3 days before
	} {
		if got := CancelHazard(c.class, c.lead, c.days); got < c.want-1e-12 || got > c.want+1e-12 {
			t.Errorf("a booking in %s made %d days out is cancelled %d days out with probability %v; want %v", c.class, c.lead, c.days, got, c.want)
		}
	}
}

// A booking is cancelled on the first day by which the probability of a
// cancellation is more than its draw.
//
// Full fare booked 10 days out. The probability is 0.034 on 10 days: the
// day of the booking, the day after, and the 8 days from 7 days out. It
// is 0.017 on the day 8 days out. The probability that the booking has
// been cancelled is 0.034 by the end of the first day, 1 - 0.966 * 0.966
// = 0.0668 by the second, and 1 - 0.966^10 * 0.983 = 0.3045 by
// departure.
//
// Full fare booked 30 days out. After the first 2 days 0.9332 of the
// bookings are held. Each of the next days keeps 0.983 of them: 0.8135
// are held 21 days out and 0.7997 are held 20 days out. A draw of 0.19
// is between 1 - 0.8135 = 0.1865 and 1 - 0.7997 = 0.2003, so the
// booking is cancelled 20 days out.
//
// A fare with a change fee booked 30 days out: 0.9985^10 * 0.99925^21
// = 0.9697 are held at departure, and 0.9712 the day before, so 0.0303
// are cancelled, and a draw of 0.0295 falls on the day of departure. A
// fare that cannot be changed, booked 45 days out: 0.99925^10 *
// 0.999625^36 = 0.9792 are held, and 0.0208 are cancelled.
func TestABookingIsCancelledOnTheDayThatItsDrawGives(t *testing.T) {
	for _, c := range []struct {
		class string
		lead  int
		u     float64
		days  int
		ok    bool
	}{
		{"Y", 10, 0.03, 10, true},
		{"Y", 10, 0.05, 9, true},
		{"Y", 10, 0.30, 0, true},
		{"Y", 10, 0.31, 0, false},
		{"Y", 30, 0.19, 20, true},
		{"Y", 30, 0.18, 21, true},
		{"V", 30, 0.0295, 0, true},
		{"V", 30, 0.031, 0, false},
		{"N", 45, 0.0205, 0, true},
		{"N", 45, 0.021, 0, false},
		{"B", 30, 0.002, 29, true},
		{"Y", 0, 0.06, 0, true},
		{"Y", 0, 0.07, 0, false},
	} {
		days, ok := Cancelled(c.class, c.lead, c.u)
		if days != c.days || ok != c.ok {
			t.Errorf("a booking in %s made %d days out with a draw of %v is cancelled %d days out (%v); want %d (%v)", c.class, c.lead, c.u, days, ok, c.days, c.ok)
		}
	}
}
