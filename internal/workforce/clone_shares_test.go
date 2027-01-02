package workforce

import (
	"reflect"
	"sync"
	"testing"
	"unsafe"

	"github.com/adamf/wholesky/internal/dayplan"
)

// sharedWithACopy is the fields of a roster that a copy has from the
// roster itself, each with the reason that no copy writes it. Each other
// map, slice and pointer of a roster is the copy's own.
var sharedWithACopy = map[string]string{
	"Bases":   "written 1 time, when the roster is built",
	"planned": "written 1 time, when the roster is built",
	"flown":   "written 1 time, when the roster is built",
	"ended":   "the roster that a saved day is carried to gets a new map, and no copy writes one",
}

// A copy of a roster, which a projection staffs by itself beside the
// world, shares no map, slice or pointer with the roster that a copy
// writes. Clone copies the struct of a roster and then gives the copy its
// own of each such field, so a field that is added to the roster and not
// to Clone is shared with no word. That happened: the map of why a
// relief was refused (whyNot) came on 1 January 2027, each copy wrote
// the map of the world's roster, and a flown world of 8 carriers ended
// after 48 minutes with "fatal error: concurrent map writes", from 2
// projections of the operations centre at work together.
//
// The test gives each map of the roster a value, copies the roster, and
// holds each field of the 3 kinds against the copy's. A field that is
// added to the roster later is in this test with no change of it.
func TestACopyOfARosterSharesNoMapThatACopyWrites(t *testing.T) {
	w := New(positionWorld(), day, nil)
	r := w.Roster("UA")
	rv := reflect.ValueOf(r).Elem()
	for i := 0; i < rv.NumField(); i++ {
		if f := rv.Field(i); f.Kind() == reflect.Map && f.IsNil() {
			reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Set(reflect.MakeMap(f.Type()))
		}
	}
	c := w.Clone("UA")
	cv := reflect.ValueOf(c.rosters["UA"]).Elem()
	seen := map[string]bool{}
	for i := 0; i < rv.NumField(); i++ {
		name, f, g := rv.Type().Field(i).Name, rv.Field(i), cv.Field(i)
		switch f.Kind() {
		case reflect.Map, reflect.Slice, reflect.Pointer:
		default:
			continue
		}
		if f.IsNil() || g.IsNil() || f.Pointer() != g.Pointer() {
			continue
		}
		seen[name] = true
		if sharedWithACopy[name] == "" {
			t.Errorf("a copy of a roster shares the field %s with the roster: give the copy its own in Clone, or name the field in sharedWithACopy with the reason that no copy writes it", name)
		}
	}
	for name := range sharedWithACopy {
		if _, ok := rv.Type().FieldByName(name); !ok {
			t.Errorf("sharedWithACopy names %s, and a roster has no such field", name)
		}
	}
	if !seen["planned"] || !seen["flown"] {
		t.Errorf("the test found the shared fields %v, and a copy is known to share planned and flown: the test reads nothing", seen)
	}
}

// refusedWorld is the world of TestTheRosterSaysWhyNoReserveTakesADuty
// with the 1 reserve captain of ORD sick: a crew from ORD that is asked
// for UA1 is refused, and the roster writes down why.
func refusedWorld(t *testing.T) *Workforce {
	t.Helper()
	w := New(positionWorld(), day, nil)
	r := w.Roster("UA")
	well(r)
	small := FleetOf("E75", 76, false)
	n := 0
	for i := range r.Members {
		mb := &r.Members[i]
		if mb.Group != Captain || mb.Fleet != small {
			continue
		}
		switch {
		case mb.Base == "DEN":
			mb.duty, mb.called = "another day's work", mb.Reserve
		case mb.Base == "ORD" && mb.Reserve:
			mb.sick = true
			n++
		}
	}
	if n != 1 {
		t.Fatalf("ORD has %d reserve captains of the small type, and the test was written for 1", n)
	}
	return w
}

// A relief that a copy refuses is written in the copy, and the world's
// roster keeps its own. The world's roster refuses a relief first, so
// that it has the map: a roster with no refusal yet has none, and its
// copies then had nothing to share, which is why no test met the fault.
// Then 8 copies are staffed together, as the projections of the
// operations centre are: each asks for a crew from ORD, each is refused
// with the same words, and the race detector finds no write of 2 of them
// to 1 map.
func TestARefusalOfACopyIsNotARefusalOfTheRoster(t *testing.T) {
	w := refusedWorld(t)
	m := w.m
	const want = "no reserve captain of ORD is free for the duty: of 1, 1 sick, 0 called out, 0 on a day off"
	own := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	if pos, _ := own.Position(m, m.Flights[0], "ORD", m.Flights[2], 300); pos.Failed != want {
		t.Fatalf("the world's own positioning of a crew from ORD is %+v, want the refusal %q", pos, want)
	}
	if n := len(w.Roster("UA").whyNot); n != 1 {
		t.Fatalf("the world's roster has %d refusals written down after its own, want 1", n)
	}
	copies := make([]*Workforce, 8)
	for i := range copies {
		copies[i] = w.Clone("UA")
	}
	failed := make([]string, len(copies))
	var wg sync.WaitGroup
	for i := range copies {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: copies[i]})
			pos, _ := p.Position(m, m.Flights[0], "ORD", m.Flights[2], 300)
			failed[i] = pos.Failed
		}(i)
	}
	wg.Wait()
	for i, c := range copies {
		if failed[i] != want {
			t.Errorf("copy %d: the positioning of a crew from ORD is refused with %q, want %q", i, failed[i], want)
		}
		if n := len(c.rosters["UA"].whyNot); n != 1 {
			t.Errorf("copy %d has %d refusals written down, want its own 1", i, n)
		}
	}
	if n := len(w.Roster("UA").whyNot); n != 1 {
		t.Errorf("the world's roster has %d refusals written down, want its own 1 and none of its copies: %v", n, w.Roster("UA").whyNot)
	}
}
