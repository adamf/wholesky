package dayplan

import (
	"fmt"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// idleWorld is 2 aircraft of United at Chicago, the hub. The first flies
// to Boston and back at 0700 and 1000. The second flies to Boston and back
// at 0100 and 0400, and is at Chicago again at 0600.
func idleWorld(first, second string) *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 7*60, 9*60, first),
		leg738("0002", "BOS", "ORD", 10*60, 12*60, first),
		leg738("0011", "ORD", "BOS", 1*60, 3*60, second),
		leg738("0012", "BOS", "ORD", 4*60, 6*60, second),
	}}
}

// An aircraft that a swap leaves with no leg keeps the defects of the day.
//
// N1 has a passenger seat from the day before, and came to Chicago at
// 1200. Its stand to its first leg at 0700 closes the seat. At 0615 the
// desk swaps N1 and N2 from 0630: N2 flies the 2 legs of N1, and N1 has
// the legs of N2 from 0630, which are none. N1 now stands at Chicago the
// whole day, and no leg ends its stand: the seat is open, and the night
// closes it. The next day has the seat as closed, for 180 dollars.
//
// Before, the pass had no aircraft N1, because no leg named it. The list
// of the day kept what the pass before the swap said, and the night began
// with the defects of the morning: the seat was closed on the day and
// closed again in the night, for 180 dollars each time.
func TestAnAircraftWithNoLegAfterASwapKeepsItsDay(t *testing.T) {
	m := idleWorld("N1", "N2")
	seat := mxItem(t, "25-21")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60, Defects: []Defect{newDefect("UA/N1", seat, -1, 13*60, "BOS")}},
	}})
	if ad := defectsOf(t, p, m, "N1", 12*60); len(ad.Open) != 0 || len(ad.Closed) != 1 || ad.Closed[0].Cost != 18000 {
		t.Fatalf("N1 before the swap: %+v, want its seat closed in the stand before its first leg", ad)
	}
	if _, err := p.SwapFrom(m, "UA", "N1", "N2", 6*60+15, 6*60+30); err != nil {
		t.Fatal(err)
	}
	if a, b := p.Aircraft(m.Flights[0]), p.Aircraft(m.Flights[1]); a != "N2" || b != "N2" {
		t.Fatalf("the legs of N1 have the aircraft %s and %s after the swap, want N2", a, b)
	}
	ad := defectsOf(t, p, m, "N1", 12*60)
	if len(ad.Open) != 1 || len(ad.Closed) != 0 || ad.NightAt != "ORD" || len(ad.Tonight) != 1 {
		t.Errorf("N1 after the swap, with no leg: %+v, want its seat open and closed in the night at ORD", ad)
	}
	cost := int64(0)
	for _, d := range ad.Closed {
		cost += d.Cost
	}
	p.Rebuild(m, onTime)
	next := defectsOf(t, p, m, "N1", 0)
	for _, d := range next.Closed {
		cost += d.Cost
	}
	if len(next.Open) != 0 || len(next.Closed) != 1 || cost != 18000 {
		t.Errorf("N1 on the next day: %+v, and the work of the 2 days cost %d cents, want the seat closed 1 time for 18000", next, cost)
	}
}

// The defect that an aircraft finds on a day is not lost when a swap
// leaves the aircraft with no leg. The first aircraft has a name for
// which the draw gives a defect on day 0, and the second a name for which
// it gives none on the 2 days.
func TestADefectOfTheDayStaysWithAnAircraftThatASwapLeavesWithNoLeg(t *testing.T) {
	finds, clean := "", ""
	for i := 1; i < 400 && (finds == "" || clean == ""); i++ {
		name := fmt.Sprintf("N%d", 100+i)
		_, _, on0 := drawDefect("UA/"+name, 0)
		_, _, on1 := drawDefect("UA/"+name, 1)
		switch {
		case on0 && finds == "":
			finds = name
		case !on0 && !on1 && clean == "":
			clean = name
		}
	}
	if finds == "" || clean == "" {
		t.Fatal("no name finds a defect on day 0, or each name does")
	}
	m := idleWorld(finds, clean)
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{
		"UA/" + finds: {Days: 1, Since: 12*60 - 24*60},
		"UA/" + clean: {Days: 1, Since: 6*60 - 24*60},
	}})
	id := finds + "#0"
	has := func(ad AircraftDefects) bool {
		for _, d := range append(append([]Defect(nil), ad.Open...), ad.Closed...) {
			if d.ID == id {
				return true
			}
		}
		return false
	}
	if !has(defectsOf(t, p, m, finds, 48*60)) {
		t.Fatalf("%s finds no defect %s on day 0", finds, id)
	}
	if _, err := p.SwapFrom(m, "UA", finds, clean, 6*60+15, 6*60+30); err != nil {
		t.Fatal(err)
	}
	if ad := defectsOf(t, p, m, finds, 48*60); !has(ad) {
		t.Errorf("%s after the swap: %+v, want the defect %s", finds, ad, id)
	}
	p.Rebuild(m, onTime)
	if ad := defectsOf(t, p, m, finds, 48*60); !has(ad) {
		t.Errorf("%s on the next day: %+v, want the defect %s open or closed: it was open when the day before ended", finds, ad, id)
	}
}
