package sim

import (
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
)

// A run is of the seats that played it. Until 20 December 2026 its
// standings were of the seats held at its end. In a run of 1 day, 2
// models gave their seats back 30 minutes before midnight, as their
// brief told them to. The run was kept with 1 seat, its standings gave
// the 2 airlines to the autopilot with 0 decisions, and the winner was
// the seat with the lowest margin of the 4 large airlines.
func TestARunKeepsASeatThatWasReleased(t *testing.T) {
	began := time.Now().Add(-10 * time.Hour)
	s := &Sim{clock: &simClock{}}
	// 23:26, and the day paused.
	s.clock.Sync(time.Now(), 23*60+26, 0)
	run := &PlayRun{ID: "r1", Started: began, Day: 1}
	s.runs.now = run

	// A seat taken before the run began and given back now.
	s.seatReleased(airline.Seat{Carrier: "DL", Holder: "Sonnet", Kind: airline.Model, Model: "claude-sonnet-5-5",
		Since: began.Add(-time.Hour), Answered: 354, Defaulted: 0, Passed: 12})
	if len(run.Released) != 1 {
		t.Fatalf("the run keeps %d released seats, want 1", len(run.Released))
	}
	if r := run.Released[0]; r.Carrier != "DL" || r.Holder != "Sonnet" || r.Model != "claude-sonnet-5-5" || r.Day != 1 || r.At != "23:26" || r.Answered != 354 || r.Passed != 12 {
		t.Errorf("the seat as the run keeps it: %+v", r)
	}

	// With nobody in the seat now, the standings give DL to the seat
	// that was released.
	seat, ok := seatOf(run, "DL", nil, time.Now())
	if !ok || seat.Holder != "Sonnet" || seat.Until.IsZero() || seat.Answered != 354 {
		t.Errorf("DL's seat in the run: %+v, %v", seat, ok)
	}
	if _, ok := seatOf(run, "AA", nil, time.Now()); ok {
		t.Error("an airline that nobody took has a seat in the run")
	}
	// A person who takes DL for the last minutes does not take the run
	// from the model that flew 10 hours of it.
	late := &airline.Seat{Carrier: "DL", Holder: "Riley", Kind: airline.Person, Since: time.Now().Add(-2 * time.Minute)}
	if seat, _ := seatOf(run, "DL", late, time.Now()); seat.Holder != "Sonnet" {
		t.Errorf("DL's seat in the run with a late holder: %+v", seat)
	}
	// A holder of the whole run keeps it over a seat that came and went.
	run.Released = append(run.Released, RunSeat{Carrier: "UA", Holder: "a visitor", Since: began.Add(time.Hour), Until: began.Add(time.Hour + 5*time.Minute)})
	whole := &airline.Seat{Carrier: "UA", Holder: "Riley", Kind: airline.Person, Since: began.Add(-time.Minute), Answered: 1, Defaulted: 180}
	if seat, _ := seatOf(run, "UA", whole, time.Now()); seat.Holder != "Riley" || !seat.Until.IsZero() || seat.Defaulted != 180 {
		t.Errorf("UA's seat in the run: %+v", seat)
	}

	// A seat given back when no run is in progress is nobody's to keep.
	s.runs.now = nil
	s.seatReleased(airline.Seat{Carrier: "AA", Holder: "Haiku", Kind: airline.Model})
	if len(run.Released) != 2 {
		t.Errorf("a seat released after the run is in the run: %+v", run.Released)
	}
}
