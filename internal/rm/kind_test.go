package rm

import (
	"reflect"
	"testing"
)

// A memory keeps a record of a flight for each kind of day. The record
// of the busy days is not the record of the quiet days, and neither is
// the record of a memory with no kind in force. Each is there again when
// its kind is in force again.
func TestAMemoryKeepsARecordForEachKindOfDay(t *testing.T) {
	m := New()
	classes := []string{"Y", "B", "M"}
	key := Key("UA", "0123", "ORD", "Y")
	none := m.Cabin(key, classes)
	m.SetKind("busy")
	if m.Kind() != "busy" {
		t.Fatalf("the kind in force is %q", m.Kind())
	}
	if m.Peek(key) != nil {
		t.Fatal("the busy days have the record of a memory with no kind")
	}
	busy := m.Cabin(key, classes)
	m.SetKind("quiet")
	if m.Peek(key) != nil {
		t.Fatal("the quiet days have the record of the busy days")
	}
	quiet := m.Cabin(key, classes)
	if busy == quiet || busy == none || quiet == none {
		t.Fatal("2 kinds of day have 1 record")
	}
	if m.Len() != 3 {
		t.Errorf("the memory has %d records, want 3", m.Len())
	}
	for kind, want := range map[string]*Cabin{"busy": busy, "quiet": quiet, "": none} {
		m.SetKind(kind)
		if got := m.Peek(key); got != want {
			t.Errorf("with the kind %q in force the record is not the one of that kind", kind)
		}
		if got := m.Cabin(key, classes); got != want {
			t.Errorf("with the kind %q in force Cabin made a new record", kind)
		}
	}
}

// The records of whole trips are by the kind of day too, and the list of
// a carrier's trips has those of the kind in force, each by its key.
func TestTheTripsOfAKindOfDay(t *testing.T) {
	m := New()
	classes := []string{"Y", "B"}
	one := TripKey("UA", Hop{Number: "0123", Board: "ORD"})
	two := TripKey("UA", Hop{Number: "0123", Board: "ORD"}, Hop{Number: "0456", Board: "DEN"})
	m.SetKind("busy")
	busy := m.Trip(one, classes)
	m.SetKind("quiet")
	if m.PeekTrip(one) != nil {
		t.Fatal("the quiet days have the trip of the busy days")
	}
	m.Trip(two, classes)
	if got := m.TripKeys("UA"); !reflect.DeepEqual(got, []string{two}) {
		t.Errorf("the trips of the quiet days: %v, want %v", got, []string{two})
	}
	m.SetKind("busy")
	if got := m.TripKeys("UA"); !reflect.DeepEqual(got, []string{one}) {
		t.Errorf("the trips of the busy days: %v, want %v", got, []string{one})
	}
	if m.PeekTrip(one) != busy || m.Trip(one, classes) != busy {
		t.Error("the trip of the busy days is not there when its kind is in force again")
	}
	if m.Trips() != 2 {
		t.Errorf("the memory has %d trips, want 2", m.Trips())
	}
	// A copy for a trial has the kind in force and the records of each
	// kind.
	c, err := m.CopyOf("UA")
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind() != "busy" || c.PeekTrip(one) == nil || c.PeekTrip(two) != nil {
		t.Errorf("the copy has the kind %q, and the trips %v", c.Kind(), c.TripKeys("UA"))
	}
	c.SetKind("quiet")
	if c.PeekTrip(two) == nil {
		t.Error("the copy does not have the trip of the quiet days")
	}
}
