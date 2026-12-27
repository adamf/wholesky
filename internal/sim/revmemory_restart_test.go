package sim

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
)

// A world that starts again has what its carriers learned.
//
// A world with a calendar keeps 2 records of each cabin: 1 for a busy day
// and 1 for a quiet day. Its carriers learn for 14 days, and the world
// writes the records to their file. A second memory reads the file as a
// world that starts again does. For each kind of day, each cabin of each
// flight has the departures that the first memory has. The 14 days have
// 10 busy days and 4 quiet days, and a record sets a cabin's limits after
// 7 departures (rm.Warm): the cabins have learned for a busy day, and not
// yet for a quiet day.
//
// Found on a live world of 27 December 2026: a world that was started
// again read 8,300 records and no cabin had learned. No cabin was
// overbooked, and no seat in front was sold before the day.
func TestAWorldThatStartsAgainHasWhatItsCarriersLearned(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and sells 14 days")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	state := t.TempDir() + "/state.json"
	// Monday 25 January 2027: the 14 days before it have 2 Tuesdays and 2
	// Saturdays, which are the quiet days.
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	s := bootManifest(t, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 14, StateFile: state, Calendar: true, EconomyStart: monday})
	s.burnIn(ctx)
	if s.calendarDay().IsZero() {
		t.Fatal("the world has no calendar")
	}
	back := rm.New()
	if err := back.Load(state + ".rm"); err != nil {
		t.Fatal(err)
	}
	if back.Len() != s.rm.Len() || back.Trips() != s.rm.Trips() || back.Len() == 0 {
		t.Fatalf("the file has %d cabins and %d trips, and the world has %d and %d", back.Len(), back.Trips(), s.rm.Len(), s.rm.Trips())
	}
	now := s.rm.Kind()
	defer s.rm.SetKind(now)
	for kind, departures := range map[string]int{"busy": 10, "quiet": 4} {
		s.rm.SetKind(kind)
		back.SetKind(kind)
		cabins, learned := 0, 0
		for code, fs := range s.Flights {
			for _, f := range fs {
				for comp := range host.Cabins(f, s.capacity) {
					key := rm.Key(code, f.Number, f.From, comp)
					was := s.rm.Peek(key)
					if was == nil {
						continue
					}
					cabins++
					got := back.Peek(key)
					if got == nil || got.Departures() != was.Departures() || got.Learned() != was.Learned() {
						t.Fatalf("on a %s day %s has %d departures in the world, and the file has %v", kind, key, was.Departures(), got)
					}
					if got.Learned() {
						learned++
					}
				}
			}
		}
		if want := departures >= rm.Warm; cabins == 0 || (learned > 0) != want {
			t.Errorf("on a %s day %d cabins have a record and %d have learned, after %d departures", kind, cabins, learned, departures)
		}
	}
}
