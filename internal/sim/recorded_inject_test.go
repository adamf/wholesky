package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A recorded day flies the record's delays. Weather, a ground stop or a
// closure added to one changed no flight, and the world answered as it
// does for an event that it took: "0 flights changed across 0 carriers".
// The event went on the forecast of each operations centre. On 20
// December 2026 a model in a seat projected such a ground stop, was told
// that to thin the schedule was the cheapest plan, and cancelled 12
// flights ahead of a stop that never came. The world now refuses the
// event and says why.
func TestARecordedDayRefusesAnEventThatItWouldIgnore(t *testing.T) {
	// A clock, an airport and a day's plan are all of a world that this needs.
	s := &Sim{
		clock:    &simClock{},
		noc:      &nocDesk{},
		airports: map[string]world.Airport{"ATL": {IATA: "ATL"}},
		Manifest: &world.Manifest{Replay: &world.Replay{Source: "a record"}},
		fate:     &dayplan.Plan{Replay: true},
	}
	s.clock.Sync(time.Now(), 12*60, 30)
	ctx := context.Background()
	for _, kind := range []string{"weather", "groundstop", "closure"} {
		res, err := s.applyInject(ctx, nocEvent{Kind: kind, Airport: "ATL", In: 180, Duration: 90})
		if err == nil {
			t.Errorf("%s added to a recorded day: the world answered %q, want a refusal", kind, res)
			continue
		}
		if !strings.Contains(err.Error(), "recorded day") {
			t.Errorf("%s added to a recorded day: the refusal is %q, want it to name the recorded day", kind, err)
		}
	}
	if n := len(s.noc.events); n != 0 {
		t.Errorf("the forecast of a recorded day has %d events that the day ignores, want 0", n)
	}

	// The same event is taken on a day that is not a record.
	s.Manifest, s.fate = &world.Manifest{}, &dayplan.Plan{}
	if _, err := s.applyInject(ctx, nocEvent{Kind: "groundstop", Airport: "ATL", In: 180, Duration: 90}); err != nil {
		t.Errorf("a ground stop added to a day that is not a record: %v", err)
	}
	if n := len(s.noc.events); n != 1 {
		t.Errorf("the forecast has %d events after 1 was taken, want 1", n)
	}
}
