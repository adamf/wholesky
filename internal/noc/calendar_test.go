package noc

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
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

// The model's flights are the flights of its day: a flight that is off
// is not thinned, has no technical fault and costs nothing.
//
// Each of the 16 aircraft of B6 flies JFK-BOS-JFK, JFK-ORD-JFK and
// JFK-BOS-JFK, and aircraft t begins at 0600 and 15 t minutes. The 32
// flights to and from Chicago have the days 13457.
//
// Weather is at JFK from 1200 to 1700. 5 flights from Boston land in it,
// of aircraft 11 to 15 from 1200 to 1300, and 6 from Chicago, of aircraft
// 0 to 5 from 1535 to 1650. Each goes with its flight out as a round
// trip, and each trip earns the same, so the trips are in the order of
// their numbers: Chicago's first.
//
//   - On the Wednesday 11 flights land in it. 3 in 10 of 11 is 3.3, so 4
//     round trips are thinned: the 8 flights to and from Chicago of
//     aircraft 0 to 3.
//   - On the Tuesday the 6 from Chicago are off. 5 flights land in it, 3
//     in 10 of 5 is 1.5, so 2 round trips are thinned: the 4 flights to
//     and from Boston of aircraft 11 and 12. Before, the policy counted
//     the 11, and its 4 trips were 4 of Chicago's, which were off: it
//     said that it cancelled 8 flights ahead, and no flight of the day
//     was thinned.
//
// 3 aircraft go technical between 1145 and 1315. The 6 flights that leave
// in those minutes are JFK-ORD of aircraft 8 to 13. On the Wednesday the
// faults are on those flights. On the Tuesday no flight of the day leaves
// then, and no flight has a fault. Before, the flights that were off took
// the faults.
//
// A calm Tuesday has 64 flights, and none is cancelled: the ground staff
// has no overtime for a cancelled flight. Before, the model costed each of
// the 32 flights that were off as 1 more cancelled flight.
//
// On the Tuesday the duty of aircraft 8 to 15 is cut at Boston. Boston is
// no crew base of B6: each line begins and ends its day at New York. The
// roster of the model is in its first day, which has no day before: each
// member begins where the member's duty begins, and a crew of New York
// flies the duty from Boston. Until 1 January 2027 Boston was a base by
// its departures, the roster was sized from the week's lines and had no
// captain there, and the crews' duties cancelled the last flight from
// Boston of those 8 aircraft. The ground staff's overtime for 1 cancelled
// flight is still more than 0, at 123 passengers a flight: 82 in 100 of
// 150 seats.
func TestTheModelHasTheFlightsOfItsDay(t *testing.T) {
	w := hubWorld()
	for i := range w.Flights {
		if f := &w.Flights[i]; f.Carrier == "B6" && (f.From == "ORD" || f.To == "ORD") {
			f.Days = "13457"
		}
	}
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	on := func(calendar time.Time) *Model {
		m := model(w)
		m.Calendar = calendar
		if err := m.Prepare(); err != nil {
			t.Fatal(err)
		}
		return m
	}
	// leg is flight k of aircraft tail, from 0: the schedule has the 6
	// flights of each aircraft together.
	leg := func(tail, k int) string { return dayplan.Key(w.Flights[6*tail+k]) }
	keys := func(m map[string]string) string {
		var out []string
		for k := range m {
			out = append(out, k)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	storm := Scenario{Name: "weather at JFK", Events: []Event{{Kind: KindWeather, Airport: "JFK", Onset: Fixed(12 * 60), Duration: Fixed(300), Factor: Fixed(0.45)}}}
	thin := Policy{Name: "thin 30%", Thin: 0.3}
	var wednesday, tuesdays []string
	for tail := 0; tail < 4; tail++ {
		wednesday = append(wednesday, leg(tail, 2), leg(tail, 3))
	}
	for _, tail := range []int{11, 12} {
		tuesdays = append(tuesdays, leg(tail, 0), leg(tail, 1))
	}
	sort.Strings(wednesday)
	sort.Strings(tuesdays)
	if got := keys(thin.Cancellations(on(tuesday.AddDate(0, 0, 1)), storm)); got != strings.Join(wednesday, " ") {
		t.Errorf("on the Wednesday the policy thins\n  %s\nwant the 8 flights of Chicago of aircraft 0 to 3\n  %s", got, strings.Join(wednesday, " "))
	}
	if got := keys(thin.Cancellations(on(tuesday), storm)); got != strings.Join(tuesdays, " ") {
		t.Errorf("on the Tuesday the policy thins\n  %s\nwant the 4 flights of Boston of aircraft 11 and 12\n  %s", got, strings.Join(tuesdays, " "))
	}

	faults := Scenario{Name: "aircraft on the ground", Events: []Event{{Kind: KindAOG, Onset: Fixed(11*60 + 45), Duration: Fixed(90), Rate: Fixed(3)}}}
	u := make([]float64, faults.Dims())
	for i := range u {
		u[i] = 0.5
	}
	inWindow := map[string]bool{}
	for tail := 8; tail <= 13; tail++ {
		inWindow[leg(tail, 2)] = true
	}
	for trial := uint64(0); trial < 20; trial++ {
		if r := on(tuesday).Realise(faults, u, trial); len(r.Technical) != 0 {
			t.Errorf("trial %d of the Tuesday: faults on %v, and no flight of the day leaves from 1145 to 1315", trial, r.Technical)
		}
		r := on(tuesday.AddDate(0, 0, 1)).Realise(faults, u, trial)
		if len(r.Technical) == 0 || len(r.Technical) > 3 {
			t.Errorf("trial %d of the Wednesday: %d faults, want 1 to 3", trial, len(r.Technical))
		}
		for k := range r.Technical {
			if !inWindow[k] {
				t.Errorf("trial %d of the Wednesday: a fault on %s, which does not leave from 1145 to 1315", trial, k)
			}
		}
	}

	// A model with no calendar has each flight, whatever its days: the
	// flights to and from Chicago on Wednesdays only, and 96 flights.
	each := hubWorld()
	for i := range each.Flights {
		if f := &each.Flights[i]; f.Carrier == "B6" && (f.From == "ORD" || f.To == "ORD") {
			f.Days = "3"
		}
	}
	undated := &Model{World: each, Carrier: "B6", Day: day}
	if err := undated.Prepare(); err != nil {
		t.Fatal(err)
	}
	if n := undated.Play(Realisation{Technical: map[string]int{}}, Decided{}).Flights; n != 96 {
		t.Errorf("a play with no calendar has %d flights, want 96", n)
	}

	im := on(tuesday).Play(Realisation{Technical: map[string]int{}}, Decided{})
	moved := workforce.New(w, day, nil).GroundCost("B6", 150, 0, true, 123)
	if im.Flights != 64 || im.Cancelled != 0 || moved <= 0 || im.Ground != 0 {
		t.Errorf("a calm Tuesday: %d flights, %d cancelled, %d cents of ground overtime; want 64, 0 and 0, where 1 cancelled flight is %d cents", im.Flights, im.Cancelled, im.Ground, moved)
	}
}
