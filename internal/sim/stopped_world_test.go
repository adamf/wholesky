package sim

import (
	"context"
	"io"
	"log/slog"
	"runtime"
	"testing"
	"time"
	"weak"

	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/metrics"
	"github.com/adamf/jetway/pkg/node"

	"github.com/adamf/wholesky/internal/host"
)

// stoppedWorld is what a test keeps of a world that it booted and stopped:
// weak pointers to the world, to its tenants, to their inventories and to
// its switches. A weak pointer does not hold its value.
type stoppedWorld struct {
	sim         weak.Pointer[Sim]
	tenants     []weak.Pointer[host.Tenant]
	inventories []weak.Pointer[inventory.Inventory]
	switches    []weak.Pointer[node.Node]
}

// bootAndStop boots the world of the laws, 20 flights of 1 carrier with 1
// distribution system, and stops it.
//
//go:noinline
func bootAndStop(t *testing.T) stoppedWorld {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, lawsManifest(), Options{GDSCount: 1, IROPSInterval: time.Hour, DecisionWindow: 20 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	s.clock.Sync(time.Now(), lawsStart, 0)
	w := stoppedWorld{sim: weak.Make(s)}
	for _, tn := range s.Tenants {
		w.tenants = append(w.tenants, weak.Make(tn))
		w.inventories = append(w.inventories, weak.Make(tn.Inventory))
	}
	for _, sw := range s.Switches {
		w.switches = append(w.switches, weak.Make(sw))
	}
	s.Stop()
	return w
}

// held counts what the process still holds of some stopped worlds: the
// worlds, the tenants, the inventories and the switches.
func held(worlds []stoppedWorld) (n [4]int) {
	for _, w := range worlds {
		if w.sim.Value() != nil {
			n[0]++
		}
		for _, p := range w.tenants {
			if p.Value() != nil {
				n[1]++
			}
		}
		for _, p := range w.inventories {
			if p.Value() != nil {
				n[2]++
			}
		}
		for _, p := range w.switches {
			if p.Value() != nil {
				n[3]++
			}
		}
	}
	return n
}

// A world that is stopped is let go: the process holds no more after the
// fifth world than after the first. The test boots and stops the world of
// the laws 5 times, 20 flights each time. After some collections the
// process holds none of the 5 worlds, of their 5 tenants, of their 5
// inventories and of their 5 switches, and the metrics registry of the
// process has the hooks that it had before the first world.
//
// Before, the registry held a hook of each tenant's inventory and 2 hooks
// of each switch for as long as the process ran, and through them each
// world that was ever stopped. The tests of this package boot about 400
// worlds in 1 process: the part of them that CI runs under the race
// detector held 12.5 GB after 63 tests and was stopped.
func TestAWorldThatIsStoppedIsLetGo(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world 5 times")
	}
	hooks := metrics.Default.Hooks()
	var worlds []stoppedWorld
	for i := 0; i < 5; i++ {
		worlds = append(worlds, bootAndStop(t))
	}
	if n := len(worlds[0].tenants) + len(worlds[0].inventories) + len(worlds[0].switches); n != 3 {
		t.Fatalf("a world has %d tenants, inventories and switches in all, want 1 of each", n)
	}
	// The goroutines of a world end after Stop, and each holds the world
	// until it ends.
	var n [4]int
	for wait := time.Now().Add(30 * time.Second); time.Now().Before(wait); time.Sleep(100 * time.Millisecond) {
		runtime.GC()
		if n = held(worlds); n == [4]int{} {
			break
		}
	}
	if n != [4]int{} {
		t.Errorf("of 5 stopped worlds the process still holds %d worlds, %d tenants, %d inventories and %d switches, with %d goroutines", n[0], n[1], n[2], n[3], runtime.NumGoroutine())
	}
	if got := metrics.Default.Hooks(); got != hooks {
		t.Errorf("the metrics registry has %d hooks after the 5 worlds, want the %d of before", got, hooks)
	}
}
