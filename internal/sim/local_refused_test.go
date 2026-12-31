package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A manifest with a day start and no clock does not start, on any road
// into the simulator, and the message says what to do.
func TestAManifestWithADayStartAndNoClockDoesNotStart(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	m := earlyWorld()
	m.Clock = ""
	_, err := Boot(ctx, m, Options{})
	if err == nil || !strings.Contains(err.Error(), "carrier BB has day_start 540") || !strings.Contains(err.Error(), "worldc -clock local") {
		t.Errorf("a world with a day start and no clock: %v; want it refused with the carrier and the command", err)
	}
	if _, err := bootBase(ctx, m, Options{}, false); err == nil || !strings.Contains(err.Error(), "worldc -clock local") {
		t.Errorf("the base of a machine with such a manifest: %v; want it refused", err)
	}
}

// A world by the local clock runs on 1 machine: each role of a world on
// several machines refuses its manifest, and says which role runs it. A
// manifest by the UTC clock is not refused for its clock.
func TestAWorldByTheLocalClockRunsOnOneMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	local := earlyWorld()
	for _, role := range []string{"core", "gds", "region"} {
		var err error
		switch role {
		case "core":
			_, err = BootCore(ctx, local, Options{}, "")
		case "gds":
			_, err = BootGDS(ctx, local, Options{}, "http://127.0.0.1:1", "http://127.0.0.1:2", "1G")
		case "region":
			_, err = BootRegion(ctx, local, Options{}, "http://127.0.0.1:1", "http://127.0.0.1:2", 0, 1)
		}
		if err == nil || !strings.Contains(err.Error(), "-role "+role) || !strings.Contains(err.Error(), "-role all") || !strings.Contains(err.Error(), "local clock") {
			t.Errorf("-role %s with a manifest by the local clock: %v; want it refused, with the role that runs such a world", role, err)
		}
	}
	if err := severalMachines(&world.Manifest{}, "region"); err != nil {
		t.Errorf("a manifest by the UTC clock is refused for a region: %v", err)
	}
}

// A world by the local clock does not join another world, and does not
// take one that asks to join it.
func TestAWorldByTheLocalClockJoinsNoWorld(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s := bootEarly(ctx, t)
	for _, accepting := range []bool{false, true} {
		err := s.joinWorld(ctx, worldHello{Name: "other", Code: "9Z"}, accepting)
		if err == nil || !strings.Contains(err.Error(), "local clock") {
			t.Errorf("a world by the local clock and another world (accepting: %v): %v; want the join refused for the clock", accepting, err)
		}
	}
	s.foreignMu.RLock()
	n := len(s.foreign)
	s.foreignMu.RUnlock()
	if n != 0 {
		t.Errorf("the world has %d joined worlds; want none", n)
	}
}
