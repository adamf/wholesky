package rm

import (
	"bufio"
	"compress/gzip"
	"encoding/gob"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The records of each kind of day are saved and read.
//
// A carrier of a world with a calendar keeps 2 records of a flight's
// cabin and of a trip: 1 for a busy day and 1 for a quiet day. Here the
// busy record of the cabin has 4 departures and the quiet record 2, and
// the trip has 3 and 1. A flight with no kind has 5. The file is written
// with each kind in force in turn, and with none. Each time the memory
// that reads it has each record under its own kind.
//
// Found on a live world of 27 December 2026: a world that was started
// again read 8,300 records and had learned nothing. With a kind in force
// the file had no cabin's record, and its trips were read as cabins.
func TestTheRecordsOfEachKindOfDayAreSavedAndRead(t *testing.T) {
	classes := []string{"Y", "Q"}
	cabin := Key("UA", "0117", "ORD", "Y")
	trip := TripKey("UA", Hop{"0117", "ORD"}, Hop{"0455", "DEN"})
	other := Key("UA", "0200", "DEN", "Y")
	m := New()
	departures(m.Cabin(other, classes), 5, 7)
	m.SetKind("busy")
	departures(m.Cabin(cabin, classes), 4, 9)
	departures(m.Trip(trip, classes), 3, 5)
	m.SetKind("quiet")
	departures(m.Cabin(cabin, classes), 2, 6)
	departures(m.Trip(trip, classes), 1, 2)
	m.SetDay(12)
	if m.Len() != 3 || m.Trips() != 2 {
		t.Fatalf("the memory has %d cabins and %d trips; want 3 and 2", m.Len(), m.Trips())
	}
	for _, inForce := range []string{"busy", "quiet", ""} {
		m.SetKind(inForce)
		path := filepath.Join(t.TempDir(), "rm")
		if err := m.Save(path); err != nil {
			t.Fatal(err)
		}
		back := New()
		if err := back.Load(path); err != nil {
			t.Fatalf("saved with the kind %q in force: %v", inForce, err)
		}
		if back.Len() != 3 || back.Trips() != 2 {
			t.Errorf("saved with the kind %q in force: read %d cabins and %d trips; want 3 and 2", inForce, back.Len(), back.Trips())
		}
		if day, dated := back.Day(); day != 12 || !dated {
			t.Errorf("saved with the kind %q in force: the day read is %d, %v", inForce, day, dated)
		}
		for _, c := range []struct {
			kind         string
			cabin, trips int
			none         int
		}{{"busy", 4, 3, 0}, {"quiet", 2, 1, 0}, {"", 0, 0, 5}} {
			back.SetKind(c.kind)
			got, gotTrip, gotNone := 0, 0, 0
			if r := back.Peek(cabin); r != nil {
				got = r.Departures()
			}
			if r := back.PeekTrip(trip); r != nil {
				gotTrip = r.Departures()
			}
			if r := back.Peek(other); r != nil {
				gotNone = r.Departures()
			}
			if got != c.cabin || gotTrip != c.trips || gotNone != c.none {
				t.Errorf("saved with the kind %q in force, read with %q: the cabin has %d departures, the trip %d and the flight with no kind %d; want %d, %d and %d",
					inForce, c.kind, got, gotTrip, gotNone, c.cabin, c.trips, c.none)
			}
		}
	}
}

// A file with a trip's record among the cabins is not read.
//
// The fault above wrote such files: the count of the cabins in the head,
// no cabin's record, and then the trips. A world that reads one must
// start its records again, and not take the trips for cabins.
func TestAFileWithATripAmongTheCabinsIsNotRead(t *testing.T) {
	classes := []string{"Y", "Q"}
	m := New()
	c := m.Trip(TripKey("UA", Hop{"0117", "ORD"}), classes)
	departures(c, 2, 3)
	record, err := c.h.MarshalBinary()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "rm")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	bw := bufio.NewWriter(f)
	zw := gzip.NewWriter(bw)
	enc := gob.NewEncoder(zw)
	// The head says 1 cabin and 1 trip, and the file has the trip alone.
	if err := enc.Encode(header{Cabins: 1, Day: 3, Dated: true, Trips: 1}); err != nil {
		t.Fatal(err)
	}
	if err := enc.Encode(saved{Key: TripKey("UA", Hop{"0117", "ORD"}), Record: record}); err != nil {
		t.Fatal(err)
	}
	zw.Close() //nolint:errcheck
	bw.Flush() //nolint:errcheck
	f.Close()  //nolint:errcheck
	back := New()
	err = back.Load(path)
	if err == nil || !strings.Contains(err.Error(), "a trip's record among the cabins") {
		t.Fatalf("the file was read with the error %v, and the memory has %d cabins", err, back.Len())
	}
	if back.Len() != 0 || back.Trips() != 0 {
		t.Errorf("a file that was not read left %d cabins and %d trips in the memory", back.Len(), back.Trips())
	}
}
