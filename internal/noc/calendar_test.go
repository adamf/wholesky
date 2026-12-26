package noc

import (
	"testing"
	"time"
)

// The model plays the day of the calendar. B6 has 96 flights, and the 32
// to and from Chicago do not fly on a Tuesday or a Saturday. A play of
// Tuesday 26 January 2027 has 64 flights and no cancellation. A play
// with no calendar has the 96.
func TestACalendarDayInTheModel(t *testing.T) {
	w := hubWorld()
	for i := range w.Flights {
		if f := &w.Flights[i]; f.Carrier == "B6" && (f.From == "ORD" || f.To == "ORD") {
			f.Days = "13457"
		}
	}
	for _, c := range []struct {
		calendar time.Time
		flights  int
	}{{time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC), 64}, {time.Date(2027, 1, 27, 0, 0, 0, 0, time.UTC), 96}, {time.Time{}, 96}} {
		m := &Model{World: w, Carrier: "B6", Day: day, Calendar: c.calendar}
		if err := m.Prepare(); err != nil {
			t.Fatal(err)
		}
		im := m.Play(Realisation{Technical: map[string]int{}}, Decided{})
		if im.Flights != c.flights || im.Cancelled != 0 {
			t.Errorf("a play of %s: %d flights and %d cancelled, want %d and 0", c.calendar.Format("Monday 2 January 2006"), im.Flights, im.Cancelled, c.flights)
		}
	}
}
