package dayplan

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/mel"
	"github.com/adamf/wholesky/internal/world"
)

// mxItem is an item of the world's equipment list.
func mxItem(t *testing.T, number string) ListItem {
	t.Helper()
	it, ok := listItem(number)
	if !ok {
		t.Fatalf("the list has no item %s", number)
	}
	return it
}

// mxBusy is the minutes of a night that a test gives to other work, when it
// wants the morning to close no defect.
const mxBusy = 7 * 24 * 60

// defectsOf is the defects of 1 aircraft of UA at a minute.
func defectsOf(t *testing.T, p *Plan, m *world.Manifest, tail string, now int) AircraftDefects {
	t.Helper()
	for _, ad := range p.Defects(m, "UA", now) {
		if ad.Tail == tail {
			return ad
		}
	}
	return AircraftDefects{Tail: tail}
}

func defectFate(p *Plan, m *world.Manifest, number string) Flight {
	for _, f := range m.Flights {
		if f.Number == number {
			return p.Of(f)
		}
	}
	panic("no flight " + number)
}

// The world's list is a list that jetway can defer under, its shares are
// of 1,000, and each item with a limit says the limit in words.
func TestTheEquipmentListOfTheWorld(t *testing.T) {
	shares := 0
	for _, it := range EquipmentList() {
		if err := it.Item.Check(); err != nil {
			t.Error(err)
		}
		if it.Chapter() < 21 || it.Chapter() > 80 || it.Work <= 0 || it.Share <= 0 {
			t.Errorf("item %s: chapter %d, work %d, share %d", it.Number, it.Chapter(), it.Work, it.Share)
		}
		if (it.Limit == "") != it.Limits.None() {
			t.Errorf("item %s has the limit %q in words and %+v as data", it.Number, it.Limit, it.Limits)
		}
		if it.PartCost > 0 != it.Part {
			t.Errorf("item %s: part %v, cost %d", it.Number, it.Part, it.PartCost)
		}
		shares += it.Share
	}
	if shares != 1000 {
		t.Errorf("the shares are %d in 1,000", shares)
	}
}

// A defect has the last day of the world on which the aircraft may fly
// with it, from the repair category of its item. A defect that is found
// on day 5 at 1000 has the days 6, 7 and 8 with category B. It has 10 days
// with category C, to day 15, and 120 days with category D, to day 125.
func TestADefectHasItsLastDayFromItsCategory(t *testing.T) {
	for number, want := range map[string]int{"30-41": 8, "25-21": 15, "33-21": 125} {
		d := newDefect("UA/N1", mxItem(t, number), 5, 10*60, "ORD")
		if d.Last != want || d.ID != "N1#5" || d.Aircraft != "N1" || d.Station != "ORD" {
			t.Errorf("item %s of category %s found on day 5: %+v, want the last day %d", number, d.Item.Category, d, want)
		}
		// The last minute of the last day is in the interval, and the next
		// minute is not.
		if d.Over(worldTime(want, 23*60+59), time.Time{}) || !d.Over(worldTime(want+1, 0), time.Time{}) {
			t.Errorf("item %s: the interval does not end at the midnight after day %d", number, want)
		}
	}
}

// 1 aircraft in 8 finds a defect on a day. Of 8,000 aircraft that is
// 1,000, and the count of a draw is within 3 standard deviations of it:
// the root of 8,000 x 1/8 x 7/8 is 30, and 3 of them are 90. An aircraft
// that begins the first day with no state has the defects of the 3 days
// before, in 1 aircraft of 2, of 4 and of 8: 500, 250 and 125 of 8,000,
// each within 3 standard deviations, which are 65, 47 and 34.
func TestTheDrawOfTheDefects(t *testing.T) {
	found, seen := 0, map[string]int{}
	seeds := map[int]int{}
	for i := 0; i < 8000; i++ {
		lk := fmt.Sprintf("UA/N%d", i)
		if it, minute, ok := drawDefect(lk, 0); ok {
			found++
			seen[it.Number]++
			if minute < 0 || minute >= 24*60 {
				t.Fatalf("%s finds its defect at the minute %d", lk, minute)
			}
		}
		for _, d := range seedDefects(lk, 0) {
			seeds[d.Day]++
			if _, _, ok := drawDefect(lk, d.Day); !ok || d.Day >= 0 {
				t.Fatalf("%s begins with a defect of day %d, which the draw does not have", lk, d.Day)
			}
		}
	}
	if found < 910 || found > 1090 {
		t.Errorf("%d of 8,000 aircraft find a defect, want 1,000", found)
	}
	for _, it := range EquipmentList() {
		// An item with 30 of 1,000 shares is found 30 times in 1,000.
		if want := found * it.Share / 1000; seen[it.Number] < want/2 || seen[it.Number] > want*2 {
			t.Errorf("item %s is found %d times of %d, want about %d", it.Number, seen[it.Number], found, want)
		}
	}
	// 1,000 aircraft find a defect on a day. 1 in 4 has that of the day
	// before open, 1 in 16 that of 2 days before and 1 in 64 that of 3 days
	// before: 250, 62 and 16.
	for day, want := range map[int][2]int{-1: {190, 310}, -2: {32, 93}, -3: {3, 31}} {
		if seeds[day] < want[0] || seeds[day] > want[1] {
			t.Errorf("%d aircraft begin with a defect of day %d, want %d to %d", seeds[day], day, want[0], want[1])
		}
	}
	// The same aircraft finds another defect on another day.
	same := 0
	for i := 0; i < 8000; i++ {
		_, _, a := drawDefect(fmt.Sprintf("UA/N%d", i), 0)
		_, _, b := drawDefect(fmt.Sprintf("UA/N%d", i), 1)
		if a && b {
			same++
		}
	}
	// 8,000 / 64 is 125.
	if same < 80 || same > 170 {
		t.Errorf("%d aircraft find a defect on each of 2 days, want about 125", same)
	}
}

// A station closes a deferred defect in the night.
//
// N1 has a defect of a passenger seat from day -1. It stands at Chicago,
// the hub, from 1200 to 0700: 1,140 minutes. The aircraft can wait for its
// check, so the defect has the hours first: 60 minutes, from 1200 to 1300
// of the day before, which is the minute -660 of the day. The check has
// the 1,080 minutes that are left. 60 minutes of 2 mechanics at 90
// dollars an hour are 180 dollars.
//
// N2 has the same defect and stands at Denver, which is no station: the
// defect stays open. Its last day is day 9, and N2 has 9 days more.
func TestAStationClosesADeferredDefectInTheNight(t *testing.T) {
	m := checkWorld()
	seat := mxItem(t, "25-21")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60, Defects: []Defect{newDefect("UA/N1", seat, -1, 13*60, "ORD")}},
		"UA/N2": {Days: 1, Since: 15*60 - 24*60, Defects: []Defect{newDefect("UA/N2", seat, -1, 13*60, "DEN")}},
	}})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("%d flights cancelled", p.Summary.Cancelled)
	}
	one := defectsOf(t, p, m, "N1", 0)
	if len(one.Open) != 0 || len(one.Closed) != 1 {
		t.Fatalf("N1 at 0000: %+v", one)
	}
	if d := one.Closed[0]; d.At != "ORD" || d.Done != -660 || d.Cost != 18000 || d.ID != "N1#-1" {
		t.Errorf("the defect of N1 was closed at %s at the minute %d for %d cents, want ORD, -660 and 18000", d.At, d.Done, d.Cost)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Errorf("the check of N1 is %+v, want %+v", c, want)
	}
	two := defectsOf(t, p, m, "N2", 0)
	if len(two.Open) != 1 || len(two.Closed) != 0 || two.NightAt != "" || len(two.Tonight) != 0 {
		t.Fatalf("N2 at 0000: %+v", two)
	}
	needs := p.DefectNeeds(m, "UA")
	if got, want := needs["N2"], (DefectNeed{Tail: "N2", Open: 1, Left: 9}); got != want {
		t.Errorf("the need of N2 is %+v, want %+v", got, want)
	}
	if got, want := needs["N1"], (DefectNeed{Tail: "N1", Left: NoDefect, NightAt: "ORD"}); got != want {
		t.Errorf("the need of N1 is %+v, want %+v", got, want)
	}
	if needs["N2"].Station() || needs["N2"].Grounded() {
		t.Error("N2 must come to a station with 9 days left")
	}
	// The 2 defects are of the day before: the day finds none.
	if found := p.Found(-1, 24*60); len(found) != 0 {
		t.Errorf("the day found %+v", found)
	}
	// A defect that is closed has no choice, and a seat chooses for an
	// open one at an airport that is no station, 10 minutes before UA11
	// leaves: no flight waits.
	if _, _, err := p.FixDefect(m, "UA", "N1", "N1#-1", true, 0); err == nil {
		t.Error("a seat chose for a defect that is closed")
	}
	if _, _, err := p.FixDefect(m, "UA", "N2", "N2#-1", true, 5*60+50); err != nil {
		t.Fatal(err)
	}
	if a := defectFate(p, m, "0011"); a.Fix != 0 || a.Cancelled {
		t.Errorf("UA11 after a choice to fix at Denver, which is no station: %+v", a)
	}
	// The defect of N2 is open on the next day, with 8 days more.
	p.Rebuild(m, onTime)
	if got := defectsOf(t, p, m, "N2", 0); len(got.Open) != 1 || got.Open[0].ID != "N2#-1" || !got.Open[0].Fix {
		t.Errorf("N2 on the next day: %+v", got)
	}
	if got, want := p.DefectNeeds(m, "UA")["N2"], (DefectNeed{Tail: "N2", Open: 1, Left: 8}); got != want {
		t.Errorf("the need of N2 on the next day is %+v, want %+v", got, want)
	}
}

// The hours of a stand do 1 thing at a time.
//
// N1 flies UA1 ORD-BOS 0500-0700 and UA2 BOS-ORD 2000-2200. Its night at
// Chicago is from 2200 to 0500: 420 minutes. It has a defect of its
// automatic landing system, which is 120 minutes of work.
//
// An aircraft that can wait for its check gives the defect the hours
// first. 300 minutes are left, and the check needs 360: the night gives
// no check.
//
// An aircraft that must have its check in the next 2 nights gives the
// check the hours first. 60 minutes are left, and the defect stays open.
// The night to come is of an aircraft that had its check: it closes the
// defect from 2200 to 2400, which is the minute 0 of the next day, and
// has no hours for a check.
//
// With a night of 540 minutes, from 2200 to 0700, the check and the
// defect are both done: 360 and 120 are 480.
func TestTheHoursOfAStandDoOneThingAtATime(t *testing.T) {
	night := func(dep int) *world.Manifest {
		return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
			leg738("0001", "ORD", "BOS", dep, dep+120, "N1"),
			leg738("0002", "BOS", "ORD", 20*60, 22*60, "N1"),
		}}
	}
	land := newDefect("UA/N1", mxItem(t, "22-11"), -1, 23*60, "ORD")
	build := func(m *world.Manifest, days int) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: days, Since: 22*60 - 24*60, Defects: []Defect{land}}}})
	}
	// The defect first.
	m := night(5 * 60)
	p := build(m, 1)
	got := defectsOf(t, p, m, "N1", 0)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != 0 {
		t.Fatalf("an aircraft that can wait for its check: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Days: 1, Left: 2, Tonight: "ORD"}); c != want {
		t.Errorf("its check is %+v, want %+v", c, want)
	}
	// The same for an aircraft that began the night with 1 day flown: it
	// must have its check in 3 nights, and the defect has the hours first.
	p = build(m, 2)
	if got := defectsOf(t, p, m, "N1", 0); len(got.Open) != 0 || len(got.Closed) != 1 {
		t.Fatalf("an aircraft with 1 day flown before the night: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Days: 2, Left: 1, Tonight: "ORD"}); c != want {
		t.Errorf("its check is %+v, want %+v", c, want)
	}
	// The check first.
	p = build(m, 3)
	got = defectsOf(t, p, m, "N1", 0)
	if len(got.Open) != 1 || len(got.Closed) != 0 || !reflect.DeepEqual(got.Tonight, []string{"N1#-1"}) || got.NightAt != "ORD" {
		t.Fatalf("an aircraft that must have its check: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD"}); c != want {
		t.Errorf("its check is %+v, want %+v", c, want)
	}
	p.Rebuild(m, onTime)
	got = defectsOf(t, p, m, "N1", 0)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != 0 || got.Closed[0].At != "ORD" {
		t.Fatalf("the next day: %+v", got)
	}
	// The aircraft flew 1 day and had no check in the night.
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Days: 1, Left: 2, Tonight: "ORD"}); c != want {
		t.Errorf("its check on the next day is %+v, want %+v", c, want)
	}
	// A night that has the hours for the 2.
	m = night(7 * 60)
	p = build(m, 3)
	got = defectsOf(t, p, m, "N1", 7*60)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != 360 {
		t.Fatalf("a night of 540 minutes: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD", Tonight: "ORD"}); c != want {
		t.Errorf("its check is %+v, want %+v", c, want)
	}
	// The work is done at 0600: at 0559 the defect is open.
	if got := defectsOf(t, p, m, "N1", 359); len(got.Open) != 1 || len(got.Closed) != 0 {
		t.Errorf("at 0559: %+v", got)
	}
}

// defectOrderWorld is the world of the test of the order. N1 flies UA1 ORD-BOS
// 0600-0800, UA2 BOS-ORD 0900-1100, UA3 ORD-DEN 1420-1620 and UA4 DEN-ORD
// 1700-1900. It stands at Chicago from 1100 to 1420, which is 200
// minutes, and from 1900 to 0600 in the night.
func defectOrderWorld() *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 6*60, 8*60, "N1"),
		leg738("0002", "BOS", "ORD", 9*60, 11*60, "N1"),
		leg738("0003", "ORD", "DEN", 14*60+20, 16*60+20, "N1"),
		leg738("0004", "DEN", "ORD", 17*60, 19*60, "N1"),
	}}
}

// The carrier sets the order in which a station closes the open defects.
//
// N1 has 3 defects, and its stand of 200 minutes at Chicago from 1100 does
// not have the hours for all. The windshield heat is 150 minutes, and its
// last day is day 1. The automatic landing system is 120 minutes, has a
// limit, and its last day is day 9. The reading light is 30 minutes, and
// its last day is day 119.
//
// Due first: the windshield heat to 1330, then the light to 1400. The
// automatic landing system needs 120 minutes and 50 are left.
// A limit first: the automatic landing system to 1300, then the light to
// 1330. The windshield heat needs 150 minutes and 80 are left.
// The least work first: the light to 1130, then the automatic landing
// system to 1330.
//
// A policy that is set at 1000 changes the stand, which ends at 1420. One
// that is set at 1500 leaves it as it was.
func TestTheCarrierSetsTheOrderOfTheWork(t *testing.T) {
	m := defectOrderWorld()
	open := []Defect{
		newDefect("UA/N1", mxItem(t, "30-41"), -2, 600, "BOS"),
		newDefect("UA/N1", mxItem(t, "22-11"), -1, 600, "BOS"),
		newDefect("UA/N1", mxItem(t, "33-21"), -1, 700, "BOS"),
	}
	// The IDs are in another order than the last days.
	open[0].ID, open[1].ID, open[2].ID = "z-heat", "land", "light"
	build := func(order string) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true,
			Defects: map[string]MxPolicy{"UA": {Fix: FixNone, Order: order}},
			Checks:  map[string]CheckState{"UA/N1": {Days: 0, Since: 19*60 - 24*60, Used: mxBusy, Defects: open}}})
	}
	closed := func(p *Plan) string {
		var out []string
		for _, d := range defectsOf(t, p, m, "N1", 24*60).Closed {
			out = append(out, fmt.Sprintf("%s %d", d.Item.Number, d.Done))
		}
		return strings.Join(out, ", ")
	}
	for order, want := range map[string]string{
		OrderDue:    "30-41 810, 33-21 840",
		OrderLimits: "22-11 780, 33-21 810",
		OrderShort:  "33-21 690, 22-11 810",
	} {
		p := build(order)
		if got := closed(p); got != want {
			t.Errorf("the order %s closes %s, want %s", order, got, want)
		}
		if p.MxPolicyOf("UA") != (MxPolicy{Fix: FixNone, Order: order}) {
			t.Errorf("the policy is %+v", p.MxPolicyOf("UA"))
		}
		if p.Summary.Cancelled != 0 {
			t.Errorf("the order %s: %d flights cancelled", order, p.Summary.Cancelled)
		}
	}
	// The work must end in the stand. Due first, the windshield heat and
	// the light are 180 minutes: a stand of 180 minutes closes the 2, and a
	// stand of 179 minutes closes the first.
	for minutes, want := range map[int]string{180: "30-41 810, 33-21 840", 179: "30-41 810"} {
		short := defectOrderWorld()
		short.Flights[2].DepMin = 11*60 + minutes
		p := BuildWith(short, testDay, onTime, Options{Calm: true, NoDefects: true, Defects: map[string]MxPolicy{"UA": {Fix: FixNone, Order: OrderDue}},
			Checks: map[string]CheckState{"UA/N1": {Days: 0, Since: 19*60 - 24*60, Used: mxBusy, Defects: open}}})
		var got []string
		for _, d := range defectsOf(t, p, short, "N1", 24*60).Closed {
			got = append(got, fmt.Sprintf("%s %d", d.Item.Number, d.Done))
		}
		if strings.Join(got, ", ") != want {
			t.Errorf("a stand of %d minutes closes %v, want %s", minutes, got, want)
		}
	}
	// A lever that sets the one keeps the other.
	keep := build(OrderLimits)
	if pol, _, err := keep.SetMxPolicy(m, "UA", MxPolicy{Fix: FixAll}, 0); err != nil || pol != (MxPolicy{Fix: FixAll, Order: OrderLimits}) {
		t.Errorf("the policy after a lever that sets fix: %+v (%v)", pol, err)
	}
	if pol, _, err := keep.SetMxPolicy(m, "UA", MxPolicy{Order: OrderShort}, 0); err != nil || pol != (MxPolicy{Fix: FixAll, Order: OrderShort}) {
		t.Errorf("the policy after a lever that sets the order: %+v (%v)", pol, err)
	}
	// A carrier that set none has the defect that is due first, and fixes
	// at the gate only for a limit.
	if got := BuildWith(m, testDay, onTime, Options{Calm: true}).MxPolicyOf("UA"); got != (MxPolicy{Fix: FixLimits, Order: OrderDue}) {
		t.Errorf("the policy of a carrier that set none is %+v", got)
	}
	p := build(OrderDue)
	pol, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Order: OrderShort}, 10*60)
	if err != nil || pol != (MxPolicy{Fix: FixNone, Order: OrderShort}) {
		t.Fatalf("the policy after the lever is %+v (%v)", pol, err)
	}
	if got, want := closed(p), "33-21 690, 22-11 810"; got != want {
		t.Errorf("a policy that is set at 1000 closes %s, want %s", got, want)
	}
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Order: OrderLimits}, 15*60); err != nil {
		t.Fatal(err)
	}
	if got, want := closed(p), "33-21 690, 22-11 810"; got != want {
		t.Errorf("a policy that is set at 1500 closes %s in the stand that ended at 1420, want %s", got, want)
	}
	// The policy stands on the next day, from its first minute.
	p.Rebuild(m, onTime)
	if got := p.MxPolicyOf("UA"); got != (MxPolicy{Fix: FixNone, Order: OrderLimits}) {
		t.Errorf("the policy on the next day is %+v", got)
	}
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Order: "soon"}, 0); err == nil {
		t.Error("an order that is none was set")
	}
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Fix: "never"}, 0); err == nil {
		t.Error("a policy that is none was set")
	}
}

// An aircraft whose defect is over its repair interval does not fly.
//
// N2 has a defect of its windshield heat from day -4. The item is of
// category B: the days -3, -2 and -1, and day 0 is over the interval. N2
// stands at Denver, which is no station. UA11 and UA12 have no aircraft.
// A ferry to Boston does not fly: Boston is no station. A ferry to
// Chicago flies with the crew of UA11, from 0600 to 0800. The night at
// Chicago closes the defect: 150 minutes from 0800, to 1030, and at the
// hub the part is there. The work is 150 minutes of 2 mechanics, 450
// dollars, and the part is 9,000 dollars.
func TestAnAircraftOverTheIntervalOfADefectDoesNotFly(t *testing.T) {
	m := checkWorld()
	heat := newDefect("UA/N2", mxItem(t, "30-41"), -4, 10*60, "DEN")
	if heat.Last != -1 {
		t.Fatalf("the last day is %d, want -1", heat.Last)
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []Defect{heat}},
	}})
	eleven, twelve := defectFate(p, m, "0011"), defectFate(p, m, "0012")
	if want := "no aircraft: N2 is over the repair interval of a defect: 30-41 windshield heat"; eleven.Reason != want || !eleven.ForInterval() || eleven.ForLimit() {
		t.Errorf("UA11: %q, want %q", eleven.Reason, want)
	}
	if want := "no aircraft: N2 is at DEN and is over the repair interval of a defect: 30-41 windshield heat"; twelve.Reason != want {
		t.Errorf("UA12: %q, want %q", twelve.Reason, want)
	}
	if p.Summary.Cancelled != 2 {
		t.Errorf("%d flights cancelled, want 2", p.Summary.Cancelled)
	}
	need := p.DefectNeeds(m, "UA")["N2"]
	if !need.Grounded() || !need.Station() || need.Left != -1 {
		t.Errorf("the need of N2 is %+v", need)
	}
	// It is not swapped to a station: it carries nobody.
	if _, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Error("an aircraft that does not fly was swapped")
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "BOS", Dep: FerryNotice, Block: 210}, 0)
	if want := "N2 is over the repair interval of a defect: 30-41 windshield heat: it flies only to a maintenance station"; fe.Failed != want {
		t.Errorf("the ferry to Boston: %q, want %q", fe.Failed, want)
	}
	fe, _ = p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "ORD", Dep: FerryNotice, Block: 120}, 0)
	if fe.Failed != "" || fe.Out != 6*60 || fe.In != 8*60 {
		t.Fatalf("the ferry to Chicago: %+v", fe)
	}
	got := defectsOf(t, p, m, "N2", 12*60)
	if len(got.Open) != 1 || got.NightAt != "ORD" || !reflect.DeepEqual(got.Tonight, []string{"N2#-4"}) {
		t.Fatalf("N2 at Chicago: %+v", got)
	}
	if need := p.DefectNeeds(m, "UA")["N2"]; need.Grounded() || need.Station() || need.Left != NoDefect {
		t.Errorf("the need of N2 at Chicago is %+v", need)
	}
	p.Rebuild(m, onTime)
	got = defectsOf(t, p, m, "N2", 0)
	if len(got.Open) != 0 || len(got.Closed) != 1 {
		t.Fatalf("N2 on the next day: %+v", got)
	}
	if d := got.Closed[0]; d.At != "ORD" || d.Done != 10*60+30-24*60 || d.Cost != 45000+900000 {
		t.Errorf("the defect was closed at %s at the minute %d for %d cents, want ORD, %d and 945000", d.At, d.Done, d.Cost, 10*60+30-24*60)
	}
	for _, f := range m.Flights {
		if a := p.Of(f); a.ForInterval() {
			t.Errorf("%s%s on the next day: %s", f.Carrier, f.Number, a.Reason)
		}
	}
}

// defectLeg is a world of 1 aircraft of UA that flies 1 leg from the hub.
func defectLeg(to string, dep, arr int) *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{leg738("0001", "ORD", to, dep, arr, "N1")}}
}

// withDefect builds a calm day on which N1 has 1 open defect that the morning
// does not close.
func withDefect(m *world.Manifest, d Defect, opts Options) *Plan {
	opts.NoDefects = true
	opts.Checks = map[string]CheckState{"UA/N1": {Days: 0, Since: -10 * 60, Used: mxBusy, Defects: []Defect{d}}}
	if opts.Weather == nil {
		opts.Calm = true
	}
	return BuildWith(m, testDay, onTime, opts)
}

// An aircraft with no automatic landing does not land in fog.
//
// N1 has a defect of its automatic landing system, and flies UA1 ORD-BOS
// 0700-0900. A weather system is over Boston from 0800 to 1000 and cuts
// the arrival rate to 0.60: the plan takes it for fog, with a visual
// range of 300 m. The aircraft may land in no less than 550 m, and UA1
// has no aircraft. A system that cuts the rate to 0.61 is no fog. A
// flight that lands at 1000 lands after the fog, and one that lands at
// 0959 does not.
func TestAnAircraftWithNoAutomaticLandingDoesNotLandInFog(t *testing.T) {
	m := defectLeg("BOS", 7*60, 9*60)
	land := newDefect("UA/N1", mxItem(t, "22-11"), -1, 600, "DEN")
	fog := func(factor float64) []Cell {
		return []Cell{{Name: "BOSA", Airports: []string{"BOS"}, Start: 8 * 60, End: 10 * 60, Factor: factor}}
	}
	p := withDefect(m, land, Options{Weather: fog(0.60)})
	one := p.Of(m.Flights[0])
	want := "no aircraft: N1 cannot fly this leg with a defect: 22-11 automatic landing system: the visual range at BOS is 300 m, and the aircraft may land in no less than 550 m"
	if one.Reason != want || !one.ForLimit() || one.ForInterval() || !one.NoAircraft() {
		t.Fatalf("UA1 into fog: %q, want %q", one.Reason, want)
	}
	if until, ok := p.LimitEnds(m.Flights[0]); !ok || until != 10*60 {
		t.Errorf("the fog ends at %d (%v), want 600", until, ok)
	}
	if tail, d, ok := p.LimitOf(m.Flights[0]); !ok || tail != "N1" || d.ID != land.ID {
		t.Errorf("the limit is of %s %s (%v)", tail, d.ID, ok)
	}
	if got := defectsOf(t, p, m, "N1", 0); !reflect.DeepEqual(got.Stops, map[string][]string{land.ID: {"UA1/ORD"}}) {
		t.Errorf("the legs that the defect stops: %+v", got.Stops)
	}
	if p := withDefect(m, land, Options{Weather: fog(0.61)}); p.Of(m.Flights[0]).Cancelled {
		t.Errorf("UA1 into a system that is no fog: %s", p.Of(m.Flights[0]).Reason)
	}
	late := func(minutes int) *Plan {
		own := func(world.Flight, time.Time) (int, int) { return minutes, minutes }
		return BuildWith(m, testDay, own, Options{Weather: fog(0.60), NoDefects: true,
			Checks: map[string]CheckState{"UA/N1": {Since: -10 * 60, Used: mxBusy, Defects: []Defect{land}}}})
	}
	if p := late(60); p.Of(m.Flights[0]).Cancelled {
		t.Errorf("UA1 lands at 1000, when the fog has ended: %s", p.Of(m.Flights[0]).Reason)
	}
	if p := late(59); !p.Of(m.Flights[0]).ForLimit() {
		t.Error("UA1 lands at 0959 in the fog, and flies")
	}
	// A leg that no limit stops has no weather to wait for.
	if _, ok := late(60).LimitEnds(m.Flights[0]); ok {
		t.Error("a leg that flies has a wait for the weather")
	}
	// The fog is there from 0800: a flight that lands at 0800 lands in it,
	// and one that lands at 0759 does not.
	for arr, stopped := range map[int]bool{8 * 60: true, 8*60 - 1: false} {
		early := defectLeg("BOS", 6*60, arr)
		if got := withDefect(early, land, Options{Weather: fog(0.60)}).Of(early.Flights[0]).ForLimit(); got != stopped {
			t.Errorf("a flight that lands at %d: stopped %v, want %v", arr, got, stopped)
		}
	}
	// An aircraft with no defect lands in the fog, and has no weather to
	// wait for.
	clean := BuildWith(m, testDay, onTime, Options{Weather: fog(0.60), NoDefects: true})
	if clean.Of(m.Flights[0]).Cancelled {
		t.Errorf("an aircraft with no defect: %s", clean.Of(m.Flights[0]).Reason)
	}
	if _, ok := clean.LimitEnds(m.Flights[0]); ok {
		t.Error("a leg that flies in the fog has a wait for the weather")
	}
	// The fog is at Boston. A flight that lands at Atlanta at 0900 lands in
	// none.
	other := defectLeg("ATL", 7*60, 9*60)
	if got := withDefect(other, land, Options{Weather: fog(0.60)}).Of(other.Flights[0]); got.Cancelled {
		t.Errorf("a flight to an airport with no fog: %s", got.Reason)
	}
}

// An aircraft with 1 thrust reverser does not land in snow, and one with
// 1 air conditioning pack flies no leg of more than 180 minutes. One with
// 1 fuel pump of the centre tank flies no more than 300 minutes.
//
// The snow is that of a system which says its kind, or that of a system
// which the world drew. A drawn system says no kind, and brings snow to
// the airports under it that are cold enough: Boston in drawnSnow, and
// New York alone in drawnWarm, where the landing at Boston is in rain.
func TestTheLimitsOfTheListAgainstALeg(t *testing.T) {
	snow := []Cell{{Name: "BOSA", Airports: []string{"BOS"}, Start: 8 * 60, End: 10 * 60, Factor: 0.70, Kind: KindSnow}}
	rain := []Cell{{Name: "BOSA", Airports: []string{"BOS"}, Start: 8 * 60, End: 10 * 60, Factor: 0.70}}
	drawnSnow := []Cell{{Name: "BOSA", Airports: []string{"BOS", "JFK"}, Start: 8 * 60, End: 10 * 60, Factor: 0.70, Drawn: true, Air: -6, Snow: []string{"BOS"}}}
	drawnWarm := []Cell{{Name: "BOSA", Airports: []string{"BOS", "JFK"}, Start: 8 * 60, End: 10 * 60, Factor: 0.70, Drawn: true, Air: -1, Snow: []string{"JFK"}}}
	for _, c := range []struct {
		name    string
		number  string
		m       *world.Manifest
		weather []Cell
		want    string
	}{
		{"a thrust reverser into snow", "78-31", defectLeg("BOS", 7*60, 9*60), snow, "78-31 thrust reverser: the aircraft has no landing on a contaminated runway, which the leg needs"},
		{"a thrust reverser into rain", "78-31", defectLeg("BOS", 7*60, 9*60), rain, ""},
		{"a thrust reverser into the snow of a drawn system", "78-31", defectLeg("BOS", 7*60, 9*60), drawnSnow, "78-31 thrust reverser: the aircraft has no landing on a contaminated runway, which the leg needs"},
		{"a thrust reverser under a drawn system that has no snow at the airport", "78-31", defectLeg("BOS", 7*60, 9*60), drawnWarm, ""},
		{"a pack and 181 minutes", "21-52", defectLeg("SFO", 6*60, 9*60+1), nil, "21-52 air conditioning pack: the leg needs flight level 330, and the aircraft may fly no higher than 250"},
		{"a pack and 180 minutes", "21-52", defectLeg("SFO", 6*60, 9*60), nil, ""},
		{"a fuel pump and 301 minutes", "28-22", defectLeg("SFO", 6*60, 11*60+1), nil, "28-22 fuel pump of the centre tank: the flight is 301 minutes, and the aircraft may fly no more than 300"},
		{"a fuel pump and 300 minutes", "28-22", defectLeg("SFO", 6*60, 11*60), nil, ""},
		{"a seat and 301 minutes", "25-21", defectLeg("SFO", 6*60, 11*60+1), nil, ""},
	} {
		p := withDefect(c.m, newDefect("UA/N1", mxItem(t, c.number), -1, 600, "DEN"), Options{Weather: c.weather})
		got := p.Of(c.m.Flights[0])
		switch {
		case c.want == "" && got.Cancelled:
			t.Errorf("%s: %s", c.name, got.Reason)
		case c.want != "" && got.Reason != "no aircraft: N1 cannot fly this leg with a defect: "+c.want:
			t.Errorf("%s: %q, want %q", c.name, got.Reason, c.want)
		}
	}
}

// defectSea is 2 airports on the equator, 40 degrees of longitude from
// each other, with the airports between them that a test names. XX flies
// XX1 AAA-BBB 0600-1100 with X1. Each airport between has a flight of
// another aircraft, so that the schedule serves it.
func defectSea(between map[string]float64) *world.Manifest {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}},
		Airports: []world.Airport{{IATA: "AAA"}, {IATA: "BBB", Lon: 40}},
		Flights:  []world.Flight{leg738("0001", "AAA", "BBB", 6*60, 11*60, "N1")}}
	n := 2
	for code, lon := range between {
		m.Airports = append(m.Airports, world.Airport{IATA: code, Lon: lon})
		m.Flights = append(m.Flights, leg738(fmt.Sprintf("%04d", n), code, code, 12*60, 13*60, fmt.Sprintf("N%d", n)))
		n++
	}
	return m
}

// The time of a route from an airport, and an aircraft with no auxiliary
// power unit.
//
// 1 degree of the equator is 111.195 km. The route from AAA to BBB is 40
// degrees, 4,447.8 km, and the plan looks at 89 points of it, 0.4494
// degrees from each other. An aircraft with 1 engine flies 741 km in an
// hour.
//
// With no airport between, the farthest point is the one nearest the
// middle: point 44, at 19.775 degrees, 2,198.9 km from AAA. That is 178.05
// minutes, and the plan has 179.
// With an airport at 20 degrees, it is point 22 at 9.888 degrees: 1,099.5
// km, 89.02 minutes, and the plan has 90.
// With airports at 10, 20 and 30 degrees, it is point 11 at 4.944
// degrees: 549.7 km, 44.51 minutes, and the plan has 45.
//
// The aircraft may be no more than 60 minutes from an airport: it flies
// the last route, and no other.
func TestTheTimeOfARouteFromAnAirport(t *testing.T) {
	unit := newDefect("UA/N1", mxItem(t, "49-11"), -1, 600, "DEN")
	for _, c := range []struct {
		between map[string]float64
		minutes int
	}{
		{nil, 179},
		{map[string]float64{"CCC": 20}, 90},
		{map[string]float64{"CCC": 20, "DDD": 10, "EEE": 30}, 45},
	} {
		m := defectSea(c.between)
		p := withDefect(m, unit, Options{})
		if got := p.Diversion(m, "AAA", "BBB"); got != c.minutes {
			t.Errorf("with %d airports between, the route is %d minutes from an airport, want %d", len(c.between), got, c.minutes)
		}
		if got := p.Diversion(m, "BBB", "AAA"); got != c.minutes {
			t.Errorf("the route back is %d minutes from an airport, want %d", got, c.minutes)
		}
		one := p.Of(m.Flights[0])
		want := fmt.Sprintf("no aircraft: N1 cannot fly this leg with a defect: 49-11 auxiliary power unit: the route is %d minutes from an adequate airport, and the aircraft may be no more than 60", c.minutes)
		switch {
		case c.minutes > 60 && one.Reason != want:
			t.Errorf("the leg: %q, want %q", one.Reason, want)
		case c.minutes <= 60 && one.Cancelled:
			t.Errorf("a route of %d minutes: %s", c.minutes, one.Reason)
		}
		// A limit on the route has no weather to wait for.
		if _, ok := p.LimitEnds(m.Flights[0]); ok {
			t.Error("a limit on the route has a wait for the weather")
		}
	}
	// An airport that the schedule has no flight to is not adequate: with
	// one at 20 degrees the route is 179 minutes from an airport, as with
	// none.
	bare := defectSea(nil)
	bare.Airports = append(bare.Airports, world.Airport{IATA: "XXX", Lon: 20})
	if got := withDefect(bare, unit, Options{}).Diversion(bare, "AAA", "BBB"); got != 179 {
		t.Errorf("with an airport that has no flight, the route is %d minutes from an airport, want 179", got)
	}
	// A route to an airport that the schedule does not have is not known.
	m := defectSea(nil)
	if got := withDefect(m, unit, Options{}).Diversion(m, "AAA", "ZZZ"); got != 0 {
		t.Errorf("a route to no airport is %d minutes", got)
	}
}

// defectFinder is an aircraft of UA that finds a defect of an item on day 0,
// at a minute between 2, and that minute.
func defectFinder(t *testing.T, number string, lo, hi int) (string, int) {
	t.Helper()
	for i := 100; i < 400000; i++ {
		tail := fmt.Sprintf("N%d", i)
		if it, minute, ok := drawDefect("UA/"+tail, 0); ok && it.Number == number && minute >= lo && minute <= hi {
			return tail, minute
		}
	}
	t.Fatalf("no aircraft finds a defect of %s on day 0", number)
	return "", 0
}

// fixWorld is a world of 1 aircraft that stands at the hub in the night,
// and flies ORD-BOS and BOS-SFO. The first leg leaves at dep and is 120
// minutes. The second leaves 60 minutes after the first lands, and is 300
// minutes.
func fixWorld(tail string, dep int) *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", dep, dep+120, tail),
		leg738("0002", "BOS", "SFO", dep+180, dep+480, tail),
	}}
}

// A carrier fixes a defect at the gate, and the flight waits.
//
// An aircraft finds a defect of its air conditioning pack at the hub, at
// the minute T. The work is 180 minutes, and the hub has the part. With 1
// pack the aircraft flies no leg of more than 180 minutes, and its second
// leg is 300 minutes.
//
// UA1 is to leave at T + 80. The work ends at T + 180, so UA1 waits 100
// minutes. It lands 100 minutes late, and UA2 leaves 70 minutes late: it
// had 60 minutes on the ground, and the aircraft needs 30.
// The work is 180 minutes of 2 mechanics, 540 dollars, and the part is
// 25,000 dollars.
//
// The carrier's own policy fixes it, because the limit stops UA2. With
// the policy defer, UA1 leaves on time with the defect open, and UA2 has
// no aircraft. With a wait of 121 minutes the desk does not fix: it
// waits 120 at the most. A seat's choice has no longest wait.
func TestACarrierFixesADefectAtTheGate(t *testing.T) {
	tail, at := defectFinder(t, "21-52", 300, 700)
	lk := "UA/" + tail
	id := tail + "#0"
	state := map[string]CheckState{lk: {Days: 0, Since: -10 * 60}}
	m := fixWorld(tail, at+80)
	one, two := m.Flights[0], m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	a, b := p.Of(one), p.Of(two)
	if a.Cancelled || a.Fix != 100 || a.DepDelay != 100 || a.ArrDelay != 100 {
		t.Fatalf("UA1 with the work at the gate: %+v", a)
	}
	if b.Cancelled || b.LateAircraft != 70 || b.DepDelay != 70 || b.Fix != 0 {
		t.Errorf("UA2 after the work: %+v", b)
	}
	got := defectsOf(t, p, m, tail, 24*60)
	if len(got.Open) != 0 || len(got.Closed) != 1 {
		t.Fatalf("the defects when the day ends: %+v", got)
	}
	if d := got.Closed[0]; d.ID != id || d.At != "ORD" || d.Done != at+180 || d.Minute != at || d.Cost != 54000+2500000 {
		t.Errorf("the defect: found at %d, closed at %s at %d for %d cents; want %d, ORD, %d and 2554000", d.Minute, d.At, d.Done, d.Cost, at, at+180)
	}
	// Nobody knows of the defect before it is found.
	if got := defectsOf(t, p, m, tail, at-1); len(got.Open)+len(got.Closed) != 0 {
		t.Errorf("1 minute before the defect is found: %+v", got)
	}
	if got := defectsOf(t, p, m, tail, at); len(got.Open) != 1 || len(got.Closed) != 0 || got.Open[0].At != "" || got.Open[0].Cost != 0 {
		t.Errorf("when the defect is found: %+v", got)
	}
	if found := p.Found(at-1, at); len(found) != 1 || found[0].Carrier != "UA" || found[0].ID != id || !found[0].CanFix || !found[0].Gate {
		t.Errorf("the defects found in that minute: %+v", found)
	}
	if found := p.Found(at, 24*60); len(found) != 0 {
		t.Errorf("the defects found after that minute: %+v", found)
	}
	// The policy defer.
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state, Defects: map[string]MxPolicy{"UA": {Fix: FixNone, Order: OrderDue}}})
	a, b = q.Of(one), q.Of(two)
	if a.Cancelled || a.Fix != 0 || a.DepDelay != 0 {
		t.Errorf("UA1 with the policy defer: %+v", a)
	}
	if !b.ForLimit() {
		t.Errorf("UA2 with the policy defer: %+v", b)
	}
	if found := q.Found(-1, 24*60); len(found) != 1 || !found[0].CanFix || found[0].Gate {
		t.Errorf("the defect with the policy defer: %+v", found)
	}
	// A seat fixes it: the same day as with the carrier's own policy. A
	// choice that a desk makes before the defect is found is a choice of
	// the minute at which it is found.
	d, changed, err := q.FixDefect(m, "UA", tail, "21-52", true, at-60)
	if err != nil || d.At != "ORD" || d.Done != at+180 || len(changed) != 2 {
		t.Fatalf("the seat's choice: %+v, %d legs changed (%v)", d, len(changed), err)
	}
	if a, b := q.Of(one), q.Of(two); a.Fix != 100 || b.Cancelled || b.DepDelay != 70 {
		t.Errorf("after the seat's choice: UA1 %+v, UA2 %+v", a, b)
	}
	// A choice that comes 10 minutes after the defect is found: the work
	// begins then, and ends at T + 190. UA1 waits 110 minutes.
	q2 := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state, Defects: map[string]MxPolicy{"UA": {Fix: FixNone, Order: OrderDue}}})
	if d, _, err := q2.FixDefect(m, "UA", tail, id, true, at+10); err != nil || d.Done != at+190 || q2.Of(one).Fix != 110 {
		t.Errorf("a choice at T + 10: closed at %d, UA1 waits %d (%v); want %d and 110", d.Done, q2.Of(one).Fix, err, at+190)
	}
	// The policy changes before UA1 leaves: the carrier fixes no defect
	// from then, and the defect is not one that it fixes at the gate.
	q3 := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	if _, _, err := q3.SetMxPolicy(m, "UA", MxPolicy{Fix: FixNone}, 0); err != nil {
		t.Fatal(err)
	}
	if found := q3.Found(-1, 24*60); len(found) != 1 || found[0].Gate || q3.Of(one).Fix != 0 {
		t.Errorf("after the policy changed to defer: %+v, UA1 waits %d", found, q3.Of(one).Fix)
	}
	// The seat takes it back.
	if _, _, err := q.FixDefect(m, "UA", tail, id, false, at+1); err != nil {
		t.Fatal(err)
	}
	if a, b := q.Of(one), q.Of(two); a.Fix != 0 || !b.ForLimit() {
		t.Errorf("after the seat took it back: UA1 %+v, UA2 %+v", a, b)
	}
	// The seat's defer stands over the carrier's policy.
	if _, _, err := p.FixDefect(m, "UA", tail, id, false, at); err != nil {
		t.Fatal(err)
	}
	if a, b := p.Of(one), p.Of(two); a.Fix != 0 || !b.ForLimit() {
		t.Errorf("after the seat deferred: UA1 %+v, UA2 %+v", a, b)
	}
	if _, _, err := p.FixDefect(m, "UA", tail, "N0#9", true, at); err == nil {
		t.Error("a seat chose for a defect that the aircraft has not")
	}
	// The longest wait of the desk is 120 minutes.
	for wait, fixed := range map[int]bool{120: true, 121: false} {
		m := fixWorld(tail, at+180-wait)
		p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
		if a := p.Of(m.Flights[0]); (a.Fix == wait) != fixed || (!fixed && a.Fix != 0) {
			t.Errorf("a wait of %d minutes: UA1 waits %d", wait, a.Fix)
		}
		// A seat has no longest wait.
		if _, _, err := p.FixDefect(m, "UA", tail, id, true, at); err != nil {
			t.Fatal(err)
		}
		if a := p.Of(m.Flights[0]); a.Fix != wait {
			t.Errorf("a seat's choice with a wait of %d minutes: UA1 waits %d", wait, a.Fix)
		}
	}
	// The policy fix has each defect fixed: also one whose limit stops no
	// leg. A carrier that fixes only for a limit defers that one.
	short := fixWorld(tail, at+80)
	short.Flights = short.Flights[:1]
	for policy, wait := range map[string]int{FixAll: 100, FixLimits: 0} {
		p := BuildWith(short, testDay, onTime, Options{Calm: true, Checks: state, Defects: map[string]MxPolicy{"UA": {Fix: policy, Order: OrderDue}}})
		if a := p.Of(short.Flights[0]); a.Fix != wait || a.Cancelled {
			t.Errorf("the policy %s with no leg that the limit stops: UA1 waits %d, want %d", policy, a.Fix, wait)
		}
	}
	// The carrier's own policy looks at the legs that the aircraft is still
	// to fly. A leg of 300 minutes that landed before the defect was found
	// is no cause to fix it.
	before := fixWorld(tail, at+80)
	before.Flights = []world.Flight{leg738("0000", "SFO", "ORD", at-400, at-100, tail), before.Flights[0]}
	if p := BuildWith(before, testDay, onTime, Options{Calm: true, Checks: state}); p.Of(before.Flights[1]).Fix != 0 || p.Of(before.Flights[1]).Cancelled {
		t.Errorf("with a long leg before the defect and none after: UA1 %+v", p.Of(before.Flights[1]))
	}
	// A leg that has left is not asked again: the policy changes after
	// UA1 left, and the work at the gate stands.
	p = BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	if !p.Depart(one, at+180) {
		t.Fatal("UA1 does not leave")
	}
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Fix: FixNone}, at+200); err != nil {
		t.Fatal(err)
	}
	if a, b := p.Of(one), p.Of(two); a.Fix != 100 || b.Cancelled {
		t.Errorf("after the policy changed: UA1 %+v, UA2 %+v", a, b)
	}
	if got := defectsOf(t, p, m, tail, 24*60); len(got.Closed) != 1 || got.Closed[0].Done != at+180 {
		t.Errorf("after the policy changed: %+v", got)
	}
}

// defectPartWorld is the world of the test of the parts. Miami is a station of
// UA: N3 and N4 end the day there. N3 flies UA21 ORD-MIA 0800-1100.
func defectPartWorld() *world.Manifest {
	m := checkWorld()
	m.Flights = append(m.Flights, leg738("0021", "ORD", "MIA", 8*60, 11*60, "N3"), leg738("0022", "ORD", "MIA", 9*60, 12*60, "N4"))
	return m
}

// A part that is not at the station costs a day.
//
// N3 has a defect of a galley oven, and has its nights at Miami, which is
// a station and not the hub. 1 station in 2 has the part of a defect.
//
// With the part at Miami, the first night closes the defect: 60 minutes
// from 1100, to 1200. That is 180 dollars of work and 3,000 dollars for
// the part.
// With no part at Miami, the station orders it in that night. The
// aircraft flies the day with the defect open. The part is there for the
// next night, which closes the defect. Sending the part costs 1,500
// dollars more.
func TestAPartThatIsNotAtTheStationCostsADay(t *testing.T) {
	m := defectPartWorld()
	oven := mxItem(t, "25-31")
	// A defect whose part Miami has, and one whose part it does not have:
	// the 2 differ in the day on which they were found.
	var here, away Defect
	for day := -1; day > -40 && (here.ID == "" || away.ID == ""); day-- {
		d := newDefect("UA/N3", oven, day, 600, "MIA")
		if draw(d.ID, "part", "MIA")%PartStock == 0 {
			if here.ID == "" {
				here = d
			}
		} else if away.ID == "" {
			away = d
		}
	}
	build := func(d Defect) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N3": {Days: 1, Since: 11*60 - 24*60, Was: "MIA", Defects: []Defect{d}}}})
	}
	p := build(here)
	got := defectsOf(t, p, m, "N3", 0)
	if len(got.Open) != 0 || len(got.Closed) != 1 {
		t.Fatalf("with the part at Miami: %+v", got)
	}
	if d := got.Closed[0]; d.At != "MIA" || d.Done != 12*60-24*60 || d.Cost != 18000+300000 || d.Shipped {
		t.Errorf("with the part at Miami: closed at %s at %d for %d cents", d.At, d.Done, d.Cost)
	}
	p = build(away)
	got = defectsOf(t, p, m, "N3", 0)
	if len(got.Open) != 1 || len(got.Closed) != 0 {
		t.Fatalf("with no part at Miami: %+v", got)
	}
	if d := got.Open[0]; d.PartAt != "MIA" || d.PartDay != 0 || !d.Shipped {
		t.Errorf("the part: ordered at %s for day %d", d.PartAt, d.PartDay)
	}
	if !reflect.DeepEqual(got.Tonight, []string{away.ID}) || got.NightAt != "MIA" {
		t.Errorf("the night to come: %+v at %s", got.Tonight, got.NightAt)
	}
	if p.Of(m.Flights[4]).Cancelled {
		t.Errorf("UA21 with the oven open: %s", p.Of(m.Flights[4]).Reason)
	}
	// A seat chooses to fix it, 10 minutes before UA21 leaves. Miami has no
	// part, and UA21 does not wait.
	hold := build(away)
	if _, _, err := hold.FixDefect(m, "UA", "N3", away.ID, true, 7*60+50); err != nil {
		t.Fatal(err)
	}
	if a := hold.Of(m.Flights[4]); a.Fix != 0 || a.Cancelled {
		t.Errorf("UA21 after a choice to fix with no part: %+v", a)
	}
	p.Rebuild(m, onTime)
	got = defectsOf(t, p, m, "N3", 0)
	if len(got.Open) != 0 || len(got.Closed) != 1 {
		t.Fatalf("the next day: %+v", got)
	}
	if d := got.Closed[0]; d.At != "MIA" || d.Done != 12*60-24*60 || d.Cost != 18000+300000+150000 {
		t.Errorf("the next day: closed at %s at %d for %d cents, want MIA, %d and 468000", d.At, d.Done, d.Cost, 12*60-24*60)
	}
	// The hub has each part: the same defect on N1 is closed in the first
	// night.
	far := newDefect("UA/N1", oven, away.Day, 600, "ORD")
	far.ID = away.ID
	q := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60, Defects: []Defect{far}}}})
	if got := defectsOf(t, q, m, "N1", 0); len(got.Closed) != 1 || got.Closed[0].Cost != 18000+300000 {
		t.Errorf("the same defect at the hub: %+v", got)
	}
	// Where a stand can fix a defect at the gate. N1 is at the hub. N3
	// lands at Miami at 1100: Miami has the part of the one defect and not
	// of the other. N2 is at Denver, which is no station, and N3 is in the
	// air at 1000.
	for _, c := range []struct {
		tail string
		d    Defect
		now  int
		want bool
	}{
		{"N1", away, 0, true}, {"N3", here, 11 * 60, true}, {"N3", away, 11 * 60, false}, {"N2", here, 0, false}, {"N3", here, 10 * 60, false}, {"N9", here, 0, false},
		// A defect that needs no part, at an airport that is no station.
		{"N2", newDefect("UA/N2", mxItem(t, "25-21"), -1, 600, "DEN"), 0, false},
	} {
		if got := q.CanFixNow(m, "UA", c.tail, c.d, c.now); got != c.want {
			t.Errorf("the stand of %s at %d can fix %s: %v, want %v", c.tail, c.now, c.d.ID, got, c.want)
		}
	}
	// The part that Miami ordered in the night is not there for that
	// night's stand, and is there for a stand that begins on the day. N6
	// flies UA61 MIA-ORD 0800-1100 and UA62 ORD-MIA 1300-1600, and has its
	// nights at Miami.
	m6 := defectPartWorld()
	m6.Flights = append(m6.Flights, leg738("0061", "MIA", "ORD", 8*60, 11*60, "N6"), leg738("0062", "ORD", "MIA", 13*60, 16*60, "N6"))
	var six Defect
	for day := -1; day > -40 && six.ID == ""; day-- {
		if d := newDefect("UA/N6", oven, day, 600, "MIA"); draw(d.ID, "part", "MIA")%PartStock != 0 {
			six = d
		}
	}
	p6 := BuildWith(m6, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N6": {Days: 1, Since: 16*60 - 24*60, Defects: []Defect{six}}}})
	ordered := defectsOf(t, p6, m6, "N6", 0).Open
	if len(ordered) != 1 || ordered[0].PartAt != "MIA" || ordered[0].PartDay != 0 {
		t.Fatalf("N6 in the morning: %+v", ordered)
	}
	if p6.CanFixNow(m6, "UA", "N6", ordered[0], 0) {
		t.Error("the part that was ordered in the night is there for the stand of that night")
	}
	if !p6.CanFixNow(m6, "UA", "N6", ordered[0], 16*60) {
		t.Error("the part that was ordered in the night is not there for the stand of the next evening")
	}
	// The carrier sends the part to where the aircraft is. Miami orders
	// the part in a stand that begins on day 5: the part is at each station
	// for a stand that begins on day 6. A stand on day 5 at another station
	// that does not have the part does not close the defect, and orders no
	// second part. A stand there that begins on day 6 has the part. A
	// station that has the part in its store has it on day 5.
	var none, store string
	for _, c := range []string{"ATL", "BOS", "DEN", "IAH", "LAX", "PHX", "SEA", "SFO"} {
		if has := draw(away.ID, "part", c)%PartStock == 0; has && store == "" {
			store = c
		} else if !has && none == "" {
			none = c
		}
	}
	if none == "" || store == "" {
		t.Fatalf("no station of the 8 has the part of %s, or each has it", away.ID)
	}
	sent := away
	if partThere(&sent, &standState{place: "MIA", began: 5}, false) || sent.PartAt != "" || sent.Shipped {
		t.Errorf("a stand that orders nothing: %+v", sent)
	}
	if partThere(&sent, &standState{place: "MIA", began: 5}, true) || sent.PartAt != "MIA" || sent.PartDay != 6 || !sent.Shipped {
		t.Errorf("the order at Miami on day 5: %+v", sent)
	}
	if partThere(&sent, &standState{place: none, began: 5}, true) || sent.PartAt != "MIA" || sent.PartDay != 6 {
		t.Errorf("a stand at %s on day 5: the part is there, or was ordered again: %+v", none, sent)
	}
	if !partThere(&sent, &standState{place: none, began: 6}, true) || sent.PartAt != "MIA" {
		t.Errorf("a stand at %s that begins on day 6 does not have the part that Miami ordered: %+v", none, sent)
	}
	if !partThere(&sent, &standState{place: store, began: 5}, true) {
		t.Errorf("%s has the part in its store, and a stand on day 5 does not have it", store)
	}
	if _, err := NewDefect("UA/N1", "99-99", 0, 0, "ORD"); err == nil {
		t.Error("a defect of an item that the list has not was made")
	}
	if _, err := NewDefect("N1", "25-31", 0, 0, "ORD"); err == nil {
		t.Error("a defect of a line with no carrier was made")
	}
	if d, err := NewDefect("UA/N1", "25-31", 3, 600, "ORD"); err != nil || d.ID != "N1#3" || d.Last != 123 {
		t.Errorf("a defect of the oven on day 3: %+v (%v)", d, err)
	}
}

// A swap takes an aircraft to the station that closes its defect.
//
// N2 stands at Denver each night, which is no station. It has a defect of
// a passenger seat whose last day is day 1: the defect must be closed in
// this night or in the next. Its check can wait 3 days. The plan swaps
// N2 with N1 at Boston from 1000. N2 flies UA2 to Chicago, and the night
// there closes the defect.
//
// The plan does not swap when the other aircraft has a defect of its own
// that the swap would leave open over its interval: N1 has a defect whose
// last day is day 0, and its own night at Chicago closes it.
func TestASwapTakesAnAircraftToTheStationForItsDefect(t *testing.T) {
	m := checkWorld()
	seat := newDefect("UA/N2", mxItem(t, "25-21"), -9, 600, "DEN")
	if seat.Last != 1 {
		t.Fatalf("the last day is %d, want 1", seat.Last)
	}
	build := func(one []Defect) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60, Used: mxBusy, Defects: one},
			"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []Defect{seat}},
		}})
	}
	p := build(nil)
	if need := p.DefectNeeds(m, "UA")["N2"]; !need.Station() || need.Grounded() || need.Left != 1 {
		t.Fatalf("the need of N2 is %+v", need)
	}
	if c := checkOfTail(t, p, m, "N2"); c.Left != 3 {
		t.Fatalf("the check of N2 is %+v", c)
	}
	r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true)
	if want := (Routing{Tail: "N2", With: "N1", At: "BOS", From: 10 * 60, Night: "ORD"}); !ok || r != want {
		t.Fatalf("the swap is %+v (%v), want %+v", r, ok, want)
	}
	if got := defectsOf(t, p, m, "N2", 0); got.NightAt != "ORD" || !reflect.DeepEqual(got.Tonight, []string{seat.ID}) {
		t.Errorf("N2 after the swap: %+v", got)
	}
	if need := p.DefectNeeds(m, "UA")["N2"]; need.Station() || need.Left != NoDefect {
		t.Errorf("the need of N2 after the swap is %+v", need)
	}
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled", p.Summary.Cancelled)
	}
	// N1 has a defect that its own night closes, and that Denver does not.
	oven := newDefect("UA/N1", mxItem(t, "25-31"), -120, 600, "ORD")
	if oven.Last != 0 {
		t.Fatalf("the last day is %d, want 0", oven.Last)
	}
	p = build([]Defect{oven})
	if need := p.DefectNeeds(m, "UA")["N1"]; need.Left != NoDefect || need.NightAt != "ORD" {
		t.Fatalf("the need of N1 is %+v", need)
	}
	if r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Errorf("the plan took the night of an aircraft that needs it: %+v", r)
	}
	if got := defectsOf(t, p, m, "N1", 0); got.NightAt != "ORD" || !reflect.DeepEqual(got.Tonight, []string{oven.ID}) {
		t.Errorf("N1 after the swap that was not kept: %+v", got)
	}
}

// A saved plan keeps the defects, the policy and a seat's choice.
//
// The aircraft finds a defect of its air conditioning pack at the hub, and
// the carrier's policy fixes it at the gate. A seat sets another order and
// defers the defect. The plan that takes the state has the defect
// deferred too, also when it works the line again.
func TestASavedPlanKeepsTheDefects(t *testing.T) {
	tail, at := defectFinder(t, "21-52", 300, 700)
	m := fixWorld(tail, at+80)
	state := map[string]CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Order: OrderShort}, 100); err != nil {
		t.Fatal(err)
	}
	if _, _, err := p.FixDefect(m, "UA", tail, tail+"#0", false, at); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(m.Flights[0]); a.Fix != 0 {
		t.Fatalf("UA1 waits %d minutes for a defect that the seat deferred", a.Fix)
	}
	save := func(p *Plan) PlanState {
		var file bytes.Buffer
		if err := gob.NewEncoder(&file).Encode(p.Snapshot(m)); err != nil {
			t.Fatal(err)
		}
		var st PlanState
		if err := gob.NewDecoder(&file).Decode(&st); err != nil {
			t.Fatal(err)
		}
		return st
	}
	// The plan that takes the state is of the same world, and has the
	// carrier's own policy before: it fixes the defect at the gate.
	q := BuildWith(m, testDay, onTime, Options{Calm: true})
	if reflect.DeepEqual(q.Defects(m, "UA", 24*60), p.Defects(m, "UA", 24*60)) {
		t.Fatal("the 2 plans have the same defects before the state goes back")
	}
	if err := q.Restore(m, save(p)); err != nil {
		t.Fatal(err)
	}
	same := func(when string) {
		t.Helper()
		if got, want := q.Defects(m, "UA", 24*60), p.Defects(m, "UA", 24*60); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s the defects are %+v, want %+v", when, got, want)
		}
		if got, want := q.MxPolicyOf("UA"), (MxPolicy{Fix: FixLimits, Order: OrderShort}); got != want {
			t.Fatalf("%s the policy is %+v, want %+v", when, got, want)
		}
		for _, f := range m.Flights {
			if a, b := q.Of(f), p.Of(f); a.Fix != b.Fix || a.DepDelay != b.DepDelay || a.Cancelled != b.Cancelled || a.Reason != b.Reason {
				t.Fatalf("%s %s%s is %+v, want %+v", when, f.Carrier, f.Number, a, b)
			}
		}
	}
	same("after the state went back")
	q.Replan(m, "UA", tail, at+1)
	p.Replan(m, "UA", tail, at+1)
	same("after the line was worked again")
	if a, b := q.Of(m.Flights[0]), q.Of(m.Flights[1]); a.Fix != 0 || !b.ForLimit() {
		t.Errorf("on the plan that took the state: UA1 %+v, UA2 %+v", a, b)
	}
	// The policy stands on the next day of the 2 plans, and the choices of
	// the day end with it.
	if len(p.Snapshot(m).Fixes) != 1 {
		t.Fatalf("the saved state has the choices %+v", p.Snapshot(m).Fixes)
	}
	p.Rebuild(m, onTime)
	q.Rebuild(m, onTime)
	if st := p.Snapshot(m); len(st.Fixes) != 0 || len(st.Gate) != 0 {
		t.Errorf("the next day has the choices %+v and %v", st.Fixes, st.Gate)
	}
	if p.DayN() != 1 || q.DayN() != 1 || q.MxPolicyOf("UA") != (MxPolicy{Fix: FixLimits, Order: OrderShort}) {
		t.Errorf("the next day is %d and %d, with the policy %+v", p.DayN(), q.DayN(), q.MxPolicyOf("UA"))
	}

	// The day of the world is in the state. A plan of day 4 has a defect of
	// day 2, and the plan that takes its state is of day 4.
	light := newDefect("UA/"+tail, mxItem(t, "33-21"), 2, 600, "BOS")
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/" + tail: {Days: 0, Since: -10 * 60, Used: mxBusy, Day: 4, Defects: []Defect{light}}}})
	if p.DayN() != 4 {
		t.Fatalf("the plan is of day %d, want 4", p.DayN())
	}
	st := save(p)
	q = BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true})
	if err := q.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	if got := defectsOf(t, q, m, tail, 0); q.DayN() != 4 || len(got.Open) != 1 || got.Open[0].ID != light.ID || got.Open[0].Last != 122 {
		t.Errorf("the plan that took the state is of day %d, with %+v", q.DayN(), got)
	}
	// A world that starts again after the saved day ended has the day
	// after it.
	fresh := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true})
	next := fresh.ChecksAfter(m, st)
	// The night of the saved day is at the hub, where the line begins: it
	// closes the light.
	if c := next["UA/"+tail]; c.Day != 5 || len(c.Defects) != 0 || len(c.Closed) != 1 || c.Closed[0].ID != light.ID {
		t.Errorf("the state after the saved day: %+v", c)
	}
	fresh.RebuildFrom(m, onTime, nil, next)
	if got := defectsOf(t, fresh, m, tail, 0); fresh.DayN() != 5 || len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].At != "ORD" {
		t.Errorf("the plan after the saved day is of day %d: %+v", fresh.DayN(), got)
	}
	// A world that sets its calendar keeps its day.
	fresh.SetCalendar(m, onTime, time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC))
	if fresh.DayN() != 5 {
		t.Errorf("the plan after the calendar was set is of day %d", fresh.DayN())
	}
}

// A leg that has left keeps the work at its gate.
//
// The aircraft lands at the hub at T - 100 and is to leave at T + 80. At
// the minute T it finds a defect of its air conditioning pack, and the
// carrier fixes it at the gate: the work ends at T + 180, and UA1 waits
// 100 minutes. The aircraft has a defect of its windshield heat too, 150
// minutes of work, which is due sooner. The stand is 280 minutes: the
// work at the gate is first, and 100 minutes are left for the windshield
// heat.
//
// UA1 leaves. The plan that works the line again has the same day: the
// pack was fixed at the gate, also when the policy has changed since. A
// plan that did not keep this would close the windshield heat first, as
// the order has it, and leave the pack open: UA2 would have no aircraft.
// A saved plan keeps it too.
func TestALegThatHasLeftKeepsTheWorkAtItsGate(t *testing.T) {
	tail, at := defectFinder(t, "21-52", 400, 700)
	m := fixWorld(tail, at+80)
	m.Flights = append([]world.Flight{leg738("0000", "BOS", "ORD", at-220, at-100, tail)}, m.Flights...)
	one, two := m.Flights[1], m.Flights[2]
	heat := newDefect("UA/"+tail, mxItem(t, "30-41"), -1, 600, "BOS")
	state := map[string]CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60, Used: mxBusy, Defects: []Defect{heat}}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	check := func(p *Plan, when string) {
		t.Helper()
		if a, b := p.Of(one), p.Of(two); a.Fix != 100 || a.Cancelled || b.Cancelled {
			t.Fatalf("%s: UA1 %+v, UA2 %+v", when, a, b)
		}
		got := defectsOf(t, p, m, tail, 24*60)
		if len(got.Closed) != 1 || got.Closed[0].ID != tail+"#0" || got.Closed[0].Done != at+180 || len(got.Open) != 1 || got.Open[0].ID != heat.ID {
			t.Fatalf("%s: %+v", when, got)
		}
	}
	check(p, "as planned")
	if !p.Depart(one, at+180) {
		t.Fatal("UA1 does not leave")
	}
	if _, _, err := p.SetMxPolicy(m, "UA", MxPolicy{Fix: FixNone}, at+200); err != nil {
		t.Fatal(err)
	}
	check(p, "after UA1 left and the policy changed")
	var file bytes.Buffer
	if err := gob.NewEncoder(&file).Encode(p.Snapshot(m)); err != nil {
		t.Fatal(err)
	}
	var st PlanState
	if err := gob.NewDecoder(&file).Decode(&st); err != nil {
		t.Fatal(err)
	}
	q := BuildWith(m, testDay, onTime, Options{Calm: true, Defects: map[string]MxPolicy{"UA": {Fix: FixNone, Order: OrderDue}}})
	if a := q.Of(one); a.Fix != 0 {
		t.Fatalf("UA1 waits %d minutes on a plan with the policy defer", a.Fix)
	}
	if err := q.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	q.Replan(m, "UA", tail, at+200)
	check(q, "on the plan that took the state")
}

// A recorded day finds no defect, as it holds no aircraft for a check.
func TestARecordedDayFindsNoDefect(t *testing.T) {
	tail, at := defectFinder(t, "21-52", 300, 700)
	m := fixWorld(tail, at+80)
	if p := BuildWith(m, testDay, onTime, Options{Calm: true}); len(p.Found(-1, 24*60)) != 1 {
		t.Fatal("the day finds no defect")
	}
	m.Replay = &world.Replay{Source: "a record"}
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if found := p.Found(-1, 24*60); len(found) != 0 || len(p.Defects(m, "UA", 24*60)) != 0 || p.Summary.Cancelled != 0 {
		t.Errorf("a recorded day found %+v", found)
	}
	// A day that is built with no defects finds none either.
	m.Replay = nil
	if p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true}); len(p.Found(-1, 24*60)) != 0 {
		t.Error("a day with no defects found one")
	}
}

// No defect is lost. Over 40 days, each defect that an aircraft finds is
// closed or is still open, and each aircraft that has its nights at the
// hub flies each day.
//
// The world has 6 aircraft that fly from the hub and back, and stand
// there from 1200 to 0700.
func TestNoDefectIsLostOver40Days(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}}
	for i := 1; i <= 6; i++ {
		tail := fmt.Sprintf("N%d", i)
		m.Flights = append(m.Flights,
			leg738(fmt.Sprintf("%04d", 2*i-1), "ORD", "BOS", 7*60, 9*60, tail),
			leg738(fmt.Sprintf("%04d", 2*i), "BOS", "ORD", 10*60, 12*60, tail))
	}
	state := map[string]CheckState{}
	for i := 1; i <= 6; i++ {
		state[fmt.Sprintf("UA/N%d", i)] = CheckState{Days: 1, Since: 12*60 - 24*60}
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state})
	found, closed := map[string]bool{}, map[string]bool{}
	want := 0
	for day := 0; day < 40; day++ {
		for i := 1; i <= 6; i++ {
			if _, _, ok := drawDefect(fmt.Sprintf("UA/N%d", i), day); ok {
				want++
			}
		}
		if p.DayN() != day {
			t.Fatalf("the plan is of day %d, want %d", p.DayN(), day)
		}
		if p.Summary.Cancelled != 0 {
			t.Fatalf("day %d: %d flights cancelled", day, p.Summary.Cancelled)
		}
		open := 0
		for _, ad := range p.Defects(m, "UA", 24*60) {
			open += len(ad.Open)
			for _, d := range ad.Open {
				found[d.ID] = true
				if closed[d.ID] {
					t.Fatalf("day %d: %s is open and was closed", day, d.ID)
				}
				if day > d.Last {
					t.Fatalf("day %d: %s is over its interval", day, d.ID)
				}
			}
			for _, d := range ad.Closed {
				found[d.ID], closed[d.ID] = true, true
			}
		}
		if open > 6 {
			t.Fatalf("day %d: %d defects are open", day, open)
		}
		p.Rebuild(m, onTime)
	}
	if len(found) != want || want < 15 || want > 50 {
		t.Errorf("the plan found %d defects and the draw has %d", len(found), want)
	}
	// Each defect of a day before the last is closed: the hub has each
	// part, and the night has 19 hours.
	for id := range found {
		if !closed[id] && !strings.HasSuffix(id, "#39") {
			t.Errorf("%s was not closed", id)
		}
	}
}

// The limits of an aircraft are those of its open defects together, and
// a leg is checked against each.
func TestAnAircraftWith2DefectsHasTheLimitsOfTheTwo(t *testing.T) {
	m := defectLeg("SFO", 6*60, 11*60+1)
	pack := newDefect("UA/N1", mxItem(t, "21-52"), -1, 600, "DEN")
	pump := newDefect("UA/N1", mxItem(t, "28-22"), -2, 600, "DEN")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true,
		Checks: map[string]CheckState{"UA/N1": {Since: -10 * 60, Used: mxBusy, Defects: []Defect{pack, pump}}}})
	// The first defect that stops the leg is in the reason.
	if got := p.Of(m.Flights[0]); !strings.Contains(got.Reason, "21-52 air conditioning pack") {
		t.Errorf("the reason is %q", got.Reason)
	}
	leg := p.needs(m.Flights[0], &Flight{}, []Defect{pack, pump})
	if leg.Level != HighLevel || leg.Arrive.Sub(leg.Depart) != 301*time.Minute || leg.RVR != 0 || leg.Diversion != 0 {
		t.Errorf("what the leg needs: %+v", leg)
	}
	if got := mel.Stops([]mel.Deferral{pack.Deferral, pump.Deferral}, leg); len(got) != 2 {
		t.Errorf("the reasons of jetway: %+v", got)
	}
}

// A defect that is drawn for a minute at which the aircraft flies is found
// when it lands.
//
// The draw has a defect of a passenger seat for the minute T. The aircraft
// flies UA0 BOS-ORD from T - 30 to T + 60, and UA1 ORD-BOS from T + 200.
// The defect is found at T + 60 at Chicago. The stand there is 140
// minutes, and the work is 60: the station closes the defect at T + 120.
func TestADefectIsFoundWhenTheAircraftLands(t *testing.T) {
	tail, at := defectFinder(t, "25-21", 400, 900)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0000", "BOS", "ORD", at-30, at+60, tail),
		leg738("0001", "ORD", "BOS", at+200, at+320, tail),
	}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}})
	if found := p.Found(-1, at+59); len(found) != 0 {
		t.Errorf("the defect is found in the air: %+v", found)
	}
	found := p.Found(at+59, at+60)
	if len(found) != 1 || found[0].Minute != at+60 || found[0].Station != "ORD" || !found[0].CanFix || found[0].Gate {
		t.Fatalf("the defect when the aircraft lands: %+v", found)
	}
	got := defectsOf(t, p, m, tail, 24*60)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != at+120 || got.Closed[0].At != "ORD" {
		t.Errorf("the defect when the day ends: %+v", got)
	}
	if p.Summary.Cancelled != 0 || p.Of(m.Flights[1]).DepDelay != 0 {
		t.Errorf("UA1: %+v", p.Of(m.Flights[1]))
	}
	// An aircraft that leaves at the minute T finds the defect before it
	// leaves, at Boston. One that leaves at T - 1 finds it when it lands at
	// Chicago, at T + 89.
	for dep, want := range map[int]Defect{
		at:     {Minute: at, Deferral: mel.Deferral{Station: "BOS"}},
		at - 1: {Minute: at + 89, Deferral: mel.Deferral{Station: "ORD"}},
	} {
		m.Flights[0].DepMin, m.Flights[0].ArrMin = dep, dep+90
		p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}})
		found := p.Found(-1, 24*60)
		if len(found) != 1 || found[0].Minute != want.Minute || found[0].Station != want.Station {
			t.Errorf("an aircraft that leaves at T%+d: %+v, want the minute %d at %s", dep-at, found, want.Minute, want.Station)
		}
	}
	// An aircraft that finds a defect at an airport that is no station: the
	// defect cannot be fixed at the gate there. The aircraft has its nights
	// at Denver, as N2 of the tests of the check.
	early, min := defectFinder(t, "25-21", 60, 350)
	w := checkWorld()
	w.Flights[2].Tail, w.Flights[3].Tail = early, early
	q := BuildWith(w, testDay, onTime, Options{Calm: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/" + early: {Days: 0, Since: 15*60 - 24*60}}})
	seen := false
	for _, fd := range q.Found(-1, 24*60) {
		if fd.Aircraft == early {
			seen = true
			if fd.Minute != min || fd.Station != "DEN" || fd.CanFix {
				t.Errorf("the defect that is found at Denver: %+v", fd)
			}
		}
	}
	if !seen {
		t.Error("the aircraft at Denver found no defect")
	}
}

// The work on a defect that holds an aircraft comes before its check.
//
// N1 has a night of 420 minutes at Chicago, and must have its check in
// the next 2 nights. Its defect of the windshield heat is over its
// interval: the aircraft does not leave before the 150 minutes of work
// are done, from 2200 to 0030. 270 minutes are left, and the check needs
// 360: the aircraft flies the day, and has its check in the night to
// come.
func TestTheWorkThatHoldsAnAircraftComesBeforeItsCheck(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 5*60, 7*60, "N1"),
		leg738("0002", "BOS", "ORD", 20*60, 22*60, "N1"),
	}}
	heat := newDefect("UA/N1", mxItem(t, "30-41"), -4, 600, "BOS")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 3, Since: 22*60 - 24*60, Defects: []Defect{heat}}}})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("%d flights cancelled: %s", p.Summary.Cancelled, p.Of(m.Flights[0]).Reason)
	}
	got := defectsOf(t, p, m, "N1", 24*60)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != 30 {
		t.Errorf("the defect: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Days: 3, Left: 0, Tonight: "ORD"}); c != want {
		t.Errorf("the check of N1 is %+v, want %+v", c, want)
	}
}

// A leg that leaves after the midnight of the last day of a defect does
// not fly.
//
// N1 has a defect whose last day is day 0, and flies UA1 ORD-BOS at 2300.
// With a delay of 59 minutes UA1 leaves at 2359, on the last day. With 60
// minutes it leaves at midnight, when the interval has ended.
func TestALegAfterTheMidnightOfTheLastDayDoesNotFly(t *testing.T) {
	m := defectLeg("BOS", 23*60, 25*60)
	seat := newDefect("UA/N1", mxItem(t, "25-21"), -10, 600, "DEN")
	if seat.Last != 0 {
		t.Fatalf("the last day is %d, want 0", seat.Last)
	}
	for minutes, flies := range map[int]bool{59: true, 60: false} {
		own := func(world.Flight, time.Time) (int, int) { return minutes, minutes }
		p := BuildWith(m, testDay, own, Options{Calm: true, NoDefects: true,
			Checks: map[string]CheckState{"UA/N1": {Since: -10 * 60, Used: mxBusy, Defects: []Defect{seat}}}})
		got := p.Of(m.Flights[0])
		if got.Cancelled == flies {
			t.Errorf("with a delay of %d minutes: %+v", minutes, got)
		}
		if want := "no aircraft: N1 is over the repair interval of a defect: 25-21 passenger seat"; !flies && got.Reason != want {
			t.Errorf("the reason is %q, want %q", got.Reason, want)
		}
	}
}

// A seat's choice does not change a stand that has ended.
//
// N1 has a night of 420 minutes at Chicago, and must have its check: the
// check has the hours first, and the defect of its automatic landing
// system stays open. UA1 leaves at 0500. At 0600 a seat chooses to fix the
// defect. The night that ended keeps what it did: the check is done, and
// the defect is open until the next stand at a station.
//
// A choice of a day before stands: the same aircraft with the choice in
// its state has the defect fixed first, from 2200 to 2400, and 300
// minutes are left, which is no check.
func TestAChoiceDoesNotChangeAStandThatHasEnded(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 5*60, 7*60, "N1"),
		leg738("0002", "BOS", "ORD", 20*60, 22*60, "N1"),
	}}
	land := newDefect("UA/N1", mxItem(t, "22-11"), -1, 600, "BOS")
	build := func(d Defect) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: 3, Since: 22*60 - 24*60, Defects: []Defect{d}}}})
	}
	p := build(land)
	if !p.Depart(m.Flights[0], 5*60) {
		t.Fatal("UA1 does not leave")
	}
	if _, _, err := p.FixDefect(m, "UA", "N1", land.ID, true, 6*60); err != nil {
		t.Fatal(err)
	}
	if got := defectsOf(t, p, m, "N1", 12*60); len(got.Open) != 1 || len(got.Closed) != 0 || !got.Open[0].Fix {
		t.Errorf("the defect after the choice: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Left: 3, Done: "ORD"}); c != want {
		t.Errorf("the check of N1 is %+v, want %+v", c, want)
	}
	chosen := land
	chosen.Fix = true
	p = build(chosen)
	if got := defectsOf(t, p, m, "N1", 0); len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].Done != 0 {
		t.Errorf("the defect with a choice of the day before: %+v", got)
	}
	if c, want := checkOfTail(t, p, m, "N1"), (Check{Tail: "N1", Days: 3, Left: 0, Tonight: "ORD"}); c != want {
		t.Errorf("the check of N1 is %+v, want %+v", c, want)
	}
}

// A line that is not held to the hours of a check closes a defect in the
// time that it has, as it has its check.
//
// N6 flies ANC-HNL 0030-0530, HNL-ANC 0630-1130, ANC-HNL 1230-1730 and
// HNL-ANC 1830-2330. No stand is 6 hours, and Anchorage is no station.
func TestALineNotHeldToTheHoursClosesItsDefects(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0061", "ANC", "HNL", 30, 5*60+30, "N6"),
		leg738("0062", "HNL", "ANC", 6*60+30, 11*60+30, "N6"),
		leg738("0063", "ANC", "HNL", 12*60+30, 17*60+30, "N6"),
		leg738("0064", "HNL", "ANC", 18*60+30, 23*60+30, "N6"),
	}}
	seat := newDefect("UA/N6", mxItem(t, "25-21"), -1, 600, "HNL")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N6": {Days: 1, Since: 23*60 + 30 - 24*60, Waive: true, Defects: []Defect{seat}}}})
	if len(p.Stations(m, "UA")) != 1 {
		t.Fatalf("the stations of UA are %v", p.Stations(m, "UA"))
	}
	// The work is done when N6 leaves, at 0030.
	got := defectsOf(t, p, m, "N6", 30)
	if len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].At != "ANC" || got.Closed[0].Done != 30 {
		t.Fatalf("the defect of N6: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N6"); c.Done != "ANC" || c.Tonight != "ANC" || p.Summary.Cancelled != 0 {
		t.Errorf("the check of N6 is %+v, with %d flights cancelled", c, p.Summary.Cancelled)
	}
	// The night closes a defect of the day too.
	seat.ID = "today"
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N6": {Days: 1, Since: 23*60 + 30 - 24*60, Used: mxBusy, Defects: []Defect{seat}}}})
	if got := defectsOf(t, p, m, "N6", 12*60); len(got.Open) != 1 || got.NightAt != "ANC" || !reflect.DeepEqual(got.Tonight, []string{"today"}) {
		t.Errorf("the defect of N6 with a morning that had other work: %+v", got)
	}
}

// The defects that an aircraft has before the first day.
//
// An aircraft that begins the first day with no state has the defects that
// the draw gives it for the 3 days before, in 1 aircraft of 2, of 4 and of
// 8. A day that is not the first has none, a day with no defects has
// none, and a recorded day has none.
func TestTheDefectsBeforeTheFirstDay(t *testing.T) {
	tail := ""
	for i := 100; i < 100000 && tail == ""; i++ {
		name := fmt.Sprintf("N%d", i)
		if _, _, today := drawDefect("UA/"+name, 0); !today && len(seedDefects("UA/"+name, 0)) == 1 {
			tail = name
		}
	}
	// It stands at Denver, which is no station: nothing closes the defect.
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0011", "DEN", "BOS", 6*60, 9*60+30, tail),
		leg738("0012", "BOS", "DEN", 11*60, 15*60, tail),
		leg738("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		leg738("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
	}}
	want := seedDefects("UA/"+tail, 0)[0]
	count := func(opts Options, replay bool) int {
		w := *m
		if replay {
			w.Replay = &world.Replay{Source: "a record"}
		}
		opts.Calm = true
		p := BuildWith(&w, testDay, onTime, opts)
		got := defectsOf(t, p, &w, tail, 24*60)
		for _, d := range got.Open {
			if d.ID != want.ID || d.Day >= 0 {
				t.Errorf("the aircraft begins with %+v, want %s", d, want.ID)
			}
		}
		return len(got.Open) + len(got.Closed)
	}
	if n := count(Options{}, false); n != 1 {
		t.Errorf("the first day begins with %d defects, want 1", n)
	}
	if n := count(Options{DayN: 3}, false); n != 0 {
		t.Errorf("day 3 begins with %d defects for an aircraft with no state", n)
	}
	if n := count(Options{NoDefects: true}, false); n != 0 {
		t.Errorf("a day with no defects begins with %d", n)
	}
	if n := count(Options{}, true); n != 0 {
		t.Errorf("a recorded day begins with %d defects", n)
	}
}

// An aircraft that the day leaves out of place has its night where it
// is. N2 has a defect of a passenger seat, and UA12 from Boston is
// cancelled: N2 has its night at Boston, which is no station, and the
// defect stays open.
func TestAnAircraftOutOfPlaceHasItsDefectClosedOnlyAtAStation(t *testing.T) {
	m := checkWorld()
	seat := newDefect("UA/N2", mxItem(t, "25-21"), -1, 600, "DEN")
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Cancel: map[string]string{Key(m.Flights[3]): "cancelled by operations"},
		Checks: map[string]CheckState{"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []Defect{seat}}}})
	if got := p.Left()["UA/N2"]; got != "BOS" {
		t.Fatalf("the day leaves N2 at %q, want BOS", got)
	}
	if got := defectsOf(t, p, m, "N2", 24*60); len(got.Open) != 1 || got.NightAt != "" || len(got.Tonight) != 0 {
		t.Errorf("N2 at Boston for the night: %+v", got)
	}
}

// The night has the hours after midnight, and an aircraft that had its
// check can give them to a defect first.
//
// N1 lands at Chicago at 2200 and leaves at 0500: 420 minutes. Its defect
// of the windshield heat is 150 minutes, and the morning had other work.
// The night closes the defect from 2200 to 0030 of the next day.
//
// N1 has flown 1 day since its check when the day begins, and 2 when the
// night begins: it must have its check in 2 nights more, so the defect
// has the hours first. With 2 days at the begin of the day, the check has
// the hours first, and 60 minutes are left: the defect stays open. The
// night is at a station, so the desk has no station to take N1 to.
func TestTheNightAfterMidnightAndTheDaysOfTheCheck(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "BOS", 5*60, 7*60, "N1"),
		leg738("0002", "BOS", "ORD", 20*60, 22*60, "N1"),
	}}
	// Found on day -2, category B: the last day is day 1.
	heat := newDefect("UA/N1", mxItem(t, "30-41"), -2, 600, "BOS")
	build := func(days int) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: days, Since: 22*60 - 24*60, Used: mxBusy, Defects: []Defect{heat}}}})
	}
	p := build(1)
	if got := defectsOf(t, p, m, "N1", 24*60); len(got.Open) != 1 || !reflect.DeepEqual(got.Tonight, []string{heat.ID}) {
		t.Fatalf("the night of an aircraft that can wait for its check: %+v", got)
	}
	if need := p.DefectNeeds(m, "UA")["N1"]; need.Left != NoDefect || need.NightAt != "ORD" || need.Open != 1 {
		t.Errorf("its need is %+v", need)
	}
	p.Rebuild(m, onTime)
	if got := defectsOf(t, p, m, "N1", 30); len(got.Closed) != 1 || got.Closed[0].Done != 30 || got.Closed[0].At != "ORD" {
		t.Errorf("the next day at 0030: %+v", got)
	}
	if got := defectsOf(t, p, m, "N1", 29); len(got.Open) != 1 || len(got.Closed) != 0 {
		t.Errorf("the next day at 0029: %+v", got)
	}
	p = build(2)
	if got := defectsOf(t, p, m, "N1", 24*60); len(got.Open) != 1 || len(got.Tonight) != 0 || got.NightAt != "ORD" {
		t.Fatalf("the night of an aircraft that must have its check: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N1"); c.Tonight != "ORD" {
		t.Errorf("its check is %+v", c)
	}
	// The defect must be closed in the next night, and N1 is at a station
	// in this one.
	if need, want := p.DefectNeeds(m, "UA")["N1"], (DefectNeed{Tail: "N1", Open: 1, Left: 1, NightAt: "ORD"}); need != want || need.Station() {
		t.Errorf("its need is %+v, want %+v", need, want)
	}
}

// When an aircraft must come to a station for a defect.
//
// N2 has its nights at Denver, which is no station. With 2 days left the
// desk does not look for a station yet. With 1 day or 0 days it does. On
// the last day the aircraft flies, and on the day after it does not.
func TestWhenAnAircraftMustComeToAStationForADefect(t *testing.T) {
	m := checkWorld()
	for last, want := range map[int][2]bool{2: {false, false}, 1: {true, false}, 0: {true, false}, -1: {true, true}} {
		// Category C: found 10 days before its last day.
		seat := newDefect("UA/N2", mxItem(t, "25-21"), last-10, 600, "DEN")
		p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []Defect{seat}}}})
		need := p.DefectNeeds(m, "UA")["N2"]
		if need.Left != last || need.Station() != want[0] || need.Grounded() != want[1] {
			t.Errorf("with the last day %d: %+v, station %v, grounded %v", last, need, need.Station(), need.Grounded())
		}
		if cancelled := p.Summary.Cancelled > 0; cancelled != want[1] {
			t.Errorf("with the last day %d: %d flights cancelled", last, p.Summary.Cancelled)
		}
	}
}

// The plan keeps no swap to a station that does not close the defect.
//
// N2 stands at Denver each night. N3 flies UA21 ORD-BOS 0700-0900 and
// UA22 BOS-MIA 1000-1300, and N4 ends the day at Miami too: Miami is a
// station. N2 and N3 are at Boston together from 0930 to 1000. The defect
// of N2 must be closed in the next night. A swap takes N2 to Miami for
// the night. With a defect that needs no part, the night closes it, and
// the plan keeps the swap. With a defect whose part Miami does not have,
// the night orders the part and closes nothing: the plan keeps no swap.
func TestThePlanKeepsNoSwapToAStationThatDoesNotCloseTheDefect(t *testing.T) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
		leg738("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
		leg738("0021", "ORD", "BOS", 7*60, 9*60, "N3"),
		leg738("0022", "BOS", "MIA", 10*60, 13*60, "N3"),
		leg738("0031", "ORD", "MIA", 9*60, 12*60, "N4"),
	}}
	build := func(d Defect) *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []Defect{d}},
			"UA/N3": {Days: 0, Since: 13*60 - 24*60, Was: "MIA"}, "UA/N4": {Days: 0, Since: 12*60 - 24*60, Was: "MIA"}}})
	}
	// Category C, found on day -10: the last day is day 0.
	seat := newDefect("UA/N2", mxItem(t, "25-21"), -10, 600, "DEN")
	p := build(seat)
	if got := p.Stations(m, "UA"); !reflect.DeepEqual(got, []string{"MIA", "ORD"}) {
		t.Fatalf("the stations of UA are %v", got)
	}
	r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true)
	if want := (Routing{Tail: "N2", With: "N3", At: "BOS", From: 10 * 60, Night: "MIA"}); !ok || r != want {
		t.Fatalf("the swap for a defect with no part is %+v (%v), want %+v", r, ok, want)
	}
	// The same with a defect whose part Miami does not have.
	light := newDefect("UA/N2", mxItem(t, "33-41"), -10, 600, "DEN")
	for i := 0; draw(light.ID, "part", "MIA")%PartStock == 0; i++ {
		light.ID = fmt.Sprintf("light%d", i)
	}
	p = build(light)
	if r, _, ok := p.RouteToCheck(m, "UA", "N2", 0, true); ok {
		t.Errorf("the plan kept a swap to a station with no part: %+v", r)
	}
	if got := defectsOf(t, p, m, "N2", 0); got.NightAt != "" || len(got.Open) != 1 || got.Open[0].PartAt != "" {
		t.Errorf("N2 after the swap that was not kept: %+v", got)
	}
}

// The day of the world moves on in a world with no aircraft, and a world
// that was built with no defects finds none on a later day.
func TestTheDayOfTheWorldAndAWorldWithNoDefects(t *testing.T) {
	bare := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 420, ArrMin: 540, Equipment: "738"}}}
	p := BuildWith(bare, testDay, onTime, Options{Calm: true})
	p.Rebuild(bare, onTime)
	p.Rebuild(bare, onTime)
	if p.DayN() != 2 {
		t.Errorf("the plan of a world with no aircraft is of day %d after 2 nights, want 2", p.DayN())
	}
	// An aircraft that finds a defect on day 1, in a world with none.
	tail := ""
	for i := 100; i < 100000 && tail == ""; i++ {
		if _, _, ok := drawDefect(fmt.Sprintf("UA/N%d", i), 1); ok {
			tail = fmt.Sprintf("N%d", i)
		}
	}
	m := fixWorld(tail, 12*60)
	state := map[string]CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}
	with, without := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: state}), BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: state})
	with.Rebuild(m, onTime)
	without.Rebuild(m, onTime)
	if len(with.Found(-1, 24*60)) != 1 || len(without.Found(-1, 24*60)) != 0 {
		t.Errorf("on day 1 the world finds %d defects, and the world with no defects %d", len(with.Found(-1, 24*60)), len(without.Found(-1, 24*60)))
	}
}

// The hours of a check are not given to a defect as well.
//
// N1 stands at Chicago from 2200, and must have its check. It has a defect
// of its air conditioning pack, which is 180 minutes of work. UA1 to San
// Francisco is to leave at 0500, when the stand is 420 minutes: the check
// has 360 of them, and the pack stays open. UA1 is 300 minutes, and with 1
// pack the aircraft does not fly it. The aircraft stays, and UA3 to
// Boston leaves later.
//
// With UA3 at 0530 the stand is 450 minutes: 90 are left after the check,
// and the pack stays open. With UA3 at 0800 the stand is 600 minutes: the
// work on the pack is from 0400 to 0700.
func TestTheHoursOfACheckAreNotGivenToADefectAsWell(t *testing.T) {
	pack := newDefect("UA/N1", mxItem(t, "21-52"), -1, 600, "BOS")
	for dep, done := range map[int]int{5*60 + 30: 0, 8 * 60: 7 * 60} {
		m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
			leg738("0001", "ORD", "SFO", 5*60, 10*60, "N1"),
			leg738("0003", "ORD", "BOS", dep, dep+120, "N1"),
			leg738("0004", "BOS", "ORD", 20*60, 22*60, "N1"),
		}}
		p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: 3, Since: 22*60 - 24*60, Defects: []Defect{pack}}}})
		if a := p.Of(m.Flights[0]); !a.ForLimit() {
			t.Fatalf("UA1 with the pack open: %+v", a)
		}
		if a := p.Of(m.Flights[1]); a.Cancelled {
			t.Fatalf("UA3 at %d: %s", dep, a.Reason)
		}
		got := defectsOf(t, p, m, "N1", 12*60)
		switch {
		case done == 0 && (len(got.Open) != 1 || len(got.Closed) != 0):
			t.Errorf("with UA3 at %d the pack is closed in a stand of 450 minutes that had the check: %+v", dep, got)
		case done != 0 && (len(got.Closed) != 1 || got.Closed[0].Done != done):
			t.Errorf("with UA3 at %d: %+v, want the pack closed at %d", dep, got, done)
		}
		if c := checkOfTail(t, p, m, "N1"); c.Done != "ORD" || c.Days != 0 {
			t.Errorf("the check of N1 is %+v", c)
		}
	}
}

// A ferry waits for the work that the carrier chose.
//
// N2 has a defect of its air conditioning pack, and stands at Denver,
// which is no station. UA11 is 210 minutes: the pack stops it. N2 flies
// empty to Chicago with the crew of UA11, from 0600 to 0800. A ferry back
// to Denver was to leave at 0830.
//
// With no choice the ferry leaves at 0830, and the defect stays open.
// When the carrier chose the work, the stand at Chicago has it: 180
// minutes from 0800. The ferry leaves at 1100, and the defect is closed
// at 1100 for 540 dollars of work and 25,000 dollars for the part.
//
// N2 on its last day before its check has the check at Chicago too: the
// stand has the 180 minutes of the work and the 360 minutes of the check,
// to 1700. With a choice that comes at 1500, the work is from 1500 to
// 1800, and the check is done before. The crew of UA11 reported at 0500
// and does not fly a ferry so late: a reserve at Chicago takes it, 90
// minutes after the call. The ferry leaves at 1830, and at 1930.
func TestAFerryWaitsForTheWorkThatTheCarrierChose(t *testing.T) {
	m := checkWorld()
	pack := newDefect("UA/N2", mxItem(t, "21-52"), -1, 10*60, "DEN")
	build := func(days int) *Plan {
		p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60},
			"UA/N2": {Days: days, Since: 15*60 - 24*60, Defects: []Defect{pack}},
		}})
		if a := defectFate(p, m, "0011"); !a.ForLimit() {
			t.Fatalf("UA11 with 1 pack: %+v", a)
		}
		if fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N2", From: "DEN", To: "ORD", Dep: FerryNotice, Block: 120}, 0); fe.Failed != "" || fe.Out != 6*60 || fe.In != 8*60 {
			t.Fatalf("the ferry to Chicago: %+v", fe)
		}
		return p
	}
	back := Ferry{Carrier: "UA", Aircraft: "N2", From: "ORD", To: "DEN", Dep: 8*60 + 30, Block: 120}
	p := build(0)
	if fe, _ := p.AddFerry(m, back, 0); fe.Failed != "" || fe.Out != 8*60+30 {
		t.Fatalf("the ferry back with no choice: %+v", fe)
	}
	if got := defectsOf(t, p, m, "N2", 24*60); len(got.Open) != 1 || len(got.Closed) != 0 {
		t.Errorf("with no choice: %+v", got)
	}
	p = build(0)
	if _, _, err := p.FixDefect(m, "UA", "N2", pack.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	if fe, _ := p.AddFerry(m, back, 0); fe.Failed != "" || fe.Out != 11*60 || fe.In != 13*60 {
		t.Fatalf("the ferry back after the choice: %+v, want 1100 to 1300", fe)
	}
	if got := defectsOf(t, p, m, "N2", 11*60); len(got.Open) != 0 || len(got.Closed) != 1 || got.Closed[0].At != "ORD" || got.Closed[0].Done != 11*60 || got.Closed[0].Cost != 54000+2500000 {
		t.Errorf("after the choice: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N2"); c.Done != "" {
		t.Errorf("N2 had a check at %s, and the stand had 180 minutes", c.Done)
	}
	// The check and the work.
	p = build(3)
	if _, _, err := p.FixDefect(m, "UA", "N2", pack.ID, true, 0); err != nil {
		t.Fatal(err)
	}
	if fe, _ := p.AddFerry(m, back, 0); fe.Failed != "" || !fe.Reserve || fe.Out != 17*60+ReserveCall {
		t.Fatalf("the ferry back after the work and the check: %+v, want 1830 with a reserve", fe)
	}
	if got := defectsOf(t, p, m, "N2", 11*60); len(got.Closed) != 1 || got.Closed[0].Done != 11*60 {
		t.Errorf("the work before the check: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N2"); c.Done != "ORD" {
		t.Errorf("N2 after the stand of 540 minutes at Chicago: %+v", c)
	}
	// The choice comes at 1500.
	p = build(3)
	if _, _, err := p.FixDefect(m, "UA", "N2", pack.ID, true, 15*60); err != nil {
		t.Fatal(err)
	}
	late := back
	late.Dep = 15*60 + 45
	if fe, _ := p.AddFerry(m, late, 15*60); fe.Failed != "" || !fe.Reserve || fe.Out != 18*60+ReserveCall {
		t.Fatalf("the ferry back after a choice at 1500: %+v, want 1930 with a reserve", fe)
	}
	if got := defectsOf(t, p, m, "N2", 18*60); len(got.Closed) != 1 || got.Closed[0].Done != 18*60 {
		t.Errorf("the work from 1500: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N2"); c.Done != "ORD" {
		t.Errorf("N2 after the choice at 1500: %+v", c)
	}
	// The ferry back waits for the check, to 1400, and the choice comes
	// at 1000: the work is from 1000 to 1300, and the stand has the 540
	// minutes of the 2 at 1700.
	p = build(3)
	if fe, _ := p.AddFerry(m, back, 0); fe.Failed != "" || fe.Out != 14*60 {
		t.Fatalf("the ferry back after the check: %+v, want 1400", fe)
	}
	if _, _, err := p.FixDefect(m, "UA", "N2", pack.ID, true, 10*60); err != nil {
		t.Fatal(err)
	}
	if got := defectsOf(t, p, m, "N2", 13*60); len(got.Closed) != 1 || got.Closed[0].Done != 13*60 {
		t.Errorf("the work from 1000: %+v", got)
	}
	if c := checkOfTail(t, p, m, "N2"); c.Done != "ORD" {
		t.Errorf("N2 after the choice at 1000: %+v", c)
	}
	for _, fe := range p.Ferries("UA") {
		if fe.From == "ORD" && (!fe.Reserve || fe.Out != 17*60+ReserveCall) {
			t.Errorf("the ferry back after the choice at 1000: %+v, want 1830 with a reserve", fe)
		}
	}
	// The check has the hours that the work on defects did not take. N1
	// flies UA1 ORD-SFO 0700-1100 and UA2 SFO-ORD 1200-1600, and is on its
	// last day before its check. It came to Chicago at 2300, and work on
	// other defects took 400 minutes of its night. It has a defect of its
	// pack and one of a passenger seat, and no work is chosen. At 0700 the
	// stand has 80 minutes: the seat is closed, 60 minutes, at 0640. The
	// pack and the check are not done, and the pack stops UA1. A ferry was
	// to leave at 0730. The check has its 360 minutes after the 460 of
	// the work on defects: 820 minutes from 2300 is 1240.
	m4 := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg738("0001", "ORD", "SFO", 7*60, 11*60, "N1"),
		leg738("0002", "SFO", "ORD", 12*60, 16*60, "N1"),
	}}
	one := newDefect("UA/N1", mxItem(t, "21-52"), -1, 10*60, "SFO")
	chair := newDefect("UA/N1", mxItem(t, "25-21"), -2, 10*60, "SFO")
	p = BuildWith(m4, testDay, onTime, Options{Calm: true, NoDefects: true, Checks: map[string]CheckState{
		"UA/N1": {Days: 3, Since: -60, Used: 400, Defects: []Defect{one, chair}},
	}})
	if a := defectFate(p, m4, "0001"); !a.ForLimit() {
		t.Fatalf("UA1 with 1 pack: %+v", a)
	}
	fe, _ := p.AddFerry(m4, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "SFO", Dep: 7*60 + 30, Block: 240}, 0)
	if fe.Failed != "" || fe.Out != 12*60+40 {
		t.Fatalf("the ferry after the seat and the check: %+v, want 1240", fe)
	}
	if got := defectsOf(t, p, m4, "N1", 24*60); len(got.Open) != 1 || got.Open[0].ID != one.ID || len(got.Closed) != 1 || got.Closed[0].ID != chair.ID || got.Closed[0].Done != 6*60+40 {
		t.Errorf("the defects of N1: %+v", got)
	}
	if c := checkOfTail(t, p, m4, "N1"); c.Done != "ORD" {
		t.Errorf("N1 after 460 minutes of work on defects and 360 for the check: %+v", c)
	}
}

// The work that holds an aircraft at a station, and the station that has
// a part.
//
// Miami is a station of UA and not the hub. An aircraft came to Miami at
// 1000 with a defect of a galley oven, which is 60 minutes of work. The
// carrier chose the work at 1140: it is done at 1240. A choice of the day
// before has the work from 1000, and after 30 minutes of other work from
// 1030. A choice that comes when the aircraft was to leave is too late.
func TestTheWorkThatHoldsAnAircraftAtAStation(t *testing.T) {
	m := defectPartWorld()
	oven, seat := mxItem(t, "25-31"), mxItem(t, "25-21")
	var here, away Defect
	for day := -1; day > -40 && (here.ID == "" || away.ID == ""); day-- {
		d := newDefect("UA/N3", oven, day, 600, "MIA")
		if draw(d.ID, "part", "MIA")%PartStock == 0 {
			if here.ID == "" {
				here = d
			}
		} else if away.ID == "" {
			away = d
		}
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoDefects: true})
	run := func(at string, open ...Defect) *acRun {
		return &acRun{carrier: "UA", name: "N3", at: at, since: 10 * 60, mx: mxRun{open: open}}
	}
	hold := func(a *acRun, dep int) [2]int {
		done, work := p.fixHold(a, dep)
		return [2]int{done, work}
	}
	p.fix = map[string]FixChoice{here.ID: {Fix: true, At: 11*60 + 40}, away.ID: {Fix: true, At: 11*60 + 40}}
	if got := hold(run("MIA", here), 12*60); got != [2]int{12*60 + 40, 60} {
		t.Errorf("the work that was chosen at 1140: done at %d, %d minutes", got[0], got[1])
	}
	if got := hold(run("MIA", here), 11*60+40); got != [2]int{} {
		t.Errorf("a choice at the minute at which the aircraft was to leave holds it: %v", got)
	}
	if got := hold(run("MIA", away), 12*60); got != [2]int{} {
		t.Errorf("Miami does not have the part, and the work holds the aircraft: %v", got)
	}
	chair := newDefect("UA/N3", seat, -2, 600, "MIA")
	chair.Fix = true
	if got := hold(run("DEN", chair), 12*60); got != [2]int{} {
		t.Errorf("Denver is no station, and the work holds the aircraft: %v", got)
	}
	if got := hold(run("MIA", chair), 12*60); got != [2]int{11 * 60, 60} {
		t.Errorf("the seat at Miami: %v, want 1100", got)
	}
	if got := hold(run("MIA"), 12*60); got != [2]int{} {
		t.Errorf("an aircraft with no defect is held: %v", got)
	}
	// The choice of the day before is in the defect.
	p.fix = nil
	kept := here
	kept.Fix = true
	if got := hold(run("MIA", kept), 12*60); got != [2]int{11 * 60, 60} {
		t.Errorf("the work that was chosen on the day before: %v, want 1100", got)
	}
	busy := run("MIA", kept)
	busy.mx.used = 30
	if got := hold(busy, 12*60); got != [2]int{11*60 + 30, 60} {
		t.Errorf("after 30 minutes of other work: %v, want 1130", got)
	}
	// A choice that comes at 1320, after the aircraft was to leave, does
	// not move the work of the choice of the day before.
	p.fix = map[string]FixChoice{here.ID: {Fix: true, At: 13*60 + 20}}
	if got := hold(run("MIA", kept), 12*60); got != [2]int{11 * 60, 60} {
		t.Errorf("a choice at 1320 for an aircraft that was to leave at 1200: %v, want 1100", got)
	}
	// The choice to defer it today is over the choice of the day before.
	p.fix = map[string]FixChoice{here.ID: {Fix: false, At: 0}}
	if got := hold(run("MIA", kept), 12*60); got != [2]int{} {
		t.Errorf("a defect that the carrier defers holds the aircraft: %v", got)
	}
	// 2 defects: the oven, and a passenger seat that needs no part.
	chair.Fix = false
	p.fix = map[string]FixChoice{here.ID: {Fix: true, At: 0}, chair.ID: {Fix: true, At: 0}}
	if got := hold(run("MIA", here, chair, away), 12*60); got != [2]int{12 * 60, 120} {
		t.Errorf("the work on 2 defects: %v, want 1200 and 120", got)
	}

	// The station that has a part: the hub, a station with the part in its
	// store, and each station from the day of a part that was ordered. The
	// hub has the part of a defect that the draw of a store does not give
	// it.
	p.fix = nil
	var hub Defect
	for day := -1; day > -40 && hub.ID == ""; day-- {
		if d := newDefect("UA/N3", oven, day, 600, "MIA"); draw(d.ID, "part", "ORD")%PartStock != 0 {
			hub = d
		}
	}
	if hub.ID == "" {
		t.Fatal("the draw gives Chicago the part of each defect of 39 days")
	}
	for _, c := range []struct {
		station string
		d       Defect
		want    bool
	}{{"ORD", away, true}, {"ORD", hub, true}, {"MIA", here, true}, {"MIA", away, false}, {"MIA", chair, true}} {
		if got := p.HasPart("UA", c.station, c.d); got != c.want {
			t.Errorf("%s has the part of %s: %v, want %v", c.station, c.d.ID, got, c.want)
		}
	}
	sent := away
	sent.PartAt, sent.PartDay = "ORD", 1
	if p.HasPart("UA", "MIA", sent) {
		t.Error("a part that comes on day 1 is at Miami on day 0")
	}
	sent.PartDay = 0
	if !p.HasPart("UA", "MIA", sent) {
		t.Error("a part that comes on day 0 is not at Miami on day 0")
	}
	var none *Plan
	if none.HasPart("UA", "ORD", away) {
		t.Error("a day with no plan has a part")
	}
}
