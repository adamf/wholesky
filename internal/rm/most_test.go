package rm

import (
	"path/filepath"
	"testing"
)

// The most that a time frame of a cabin's booking window was authorised.
// A cabin of 100 seats may hold 108 bookings at departure. The carrier
// counts the bookings that will be cancelled, and a frame before the last
// may hold 111.
//
//   - With no limit set the most is the seats, 100.
//   - With the limit alone it is the limit, 108.
//   - With the frames' most set it is 111, and the limit is 108 still.
//   - An aircraft of 90 seats on the day has its seats: the limit and
//     the most are of 100 seats.
//   - The file of the records keeps it, and a copy of the records has it.
//   - A new limit of 104 forgets it: the most is 104. A most of 102,
//     under the limit, is the limit.
func TestTheMostThatATimeFrameWasAuthorised(t *testing.T) {
	m := New()
	classes := []string{"Y", "Q"}
	key := Key("UA", "0117", "ORD", "Y")
	cab := m.Cabin(key, classes)
	departures(cab, 4, 9)
	if got := cab.Most(100); got != 100 {
		t.Errorf("with no limit the most is %d, want 100", got)
	}
	cab.SetLimit(100, 108)
	if got := cab.Most(100); got != 108 {
		t.Errorf("with the limit alone the most is %d, want 108", got)
	}
	cab.SetMost(111)
	if most, limit := cab.Most(100), cab.Limit(100); most != 111 || limit != 108 {
		t.Errorf("the most is %d and the limit %d, want 111 and 108", most, limit)
	}
	if got := cab.Most(90); got != 90 {
		t.Errorf("an aircraft of 90 seats has a most of %d, want 90", got)
	}
	path := filepath.Join(t.TempDir(), "records")
	if err := m.Save(path); err != nil {
		t.Fatal(err)
	}
	read := New()
	if err := read.Load(path); err != nil {
		t.Fatal(err)
	}
	if c := read.Peek(key); c == nil || c.Most(100) != 111 || c.Limit(100) != 108 {
		t.Errorf("the file gives back the cabin %v, want a most of 111 and a limit of 108", c)
	}
	twin, err := m.CopyOf("ua")
	if err != nil {
		t.Fatal(err)
	}
	if c := twin.Peek(key); c == nil || c.Most(100) != 111 {
		t.Errorf("the copy has the cabin %v, want a most of 111", c)
	}
	cab.SetLimit(100, 104)
	if got := cab.Most(100); got != 104 {
		t.Errorf("after a new limit the most is %d, want 104", got)
	}
	cab.SetMost(102)
	if got := cab.Most(100); got != 104 {
		t.Errorf("a most of 102 under a limit of 104 gives %d, want 104", got)
	}
}
