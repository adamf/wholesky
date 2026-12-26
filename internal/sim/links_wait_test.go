package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/host"
)

// The boot waits for the links of the datalink provider, the air
// navigation services and the border agency from the node's own side. The
// switch counts such a link when it has the node's hello, and the node has
// it a moment later. On 25 December 2026, on a machine with a load of 150,
// a test sent an advisory from the command centre in that moment, and the
// centre's link refused it.
//
// The world of the test has no switch, so the count of links is met with
// 0. With 1 of the 3 nodes not up the wait ends with an error that says
// so. With the 3 up it ends at once.
func TestTheBootWaitsForTheNetworkNodesOwnLinks(t *testing.T) {
	ctx := context.Background()
	for _, down := range []string{"datalink", "air navigation", "border"} {
		s := &Sim{DSP: &Datalink{netNode: &netNode{}}, ANSP: &ANSP{netNode: &netNode{}}, Border: &Border{netNode: &netNode{}}}
		s.DSP.up.Store(down != "datalink")
		s.ANSP.up.Store(down != "air navigation")
		s.Border.up.Store(down != "border")
		err := s.waitForLinks(ctx, 0, 120*time.Millisecond)
		if err == nil || !strings.Contains(err.Error(), "have theirs: false") {
			t.Errorf("with the %s node not up the wait ended with %v, want an error that says the nodes do not have their links", down, err)
		}
	}
	s := &Sim{DSP: &Datalink{netNode: &netNode{}}, ANSP: &ANSP{netNode: &netNode{}}, Border: &Border{netNode: &netNode{}}}
	s.DSP.up.Store(true)
	s.ANSP.up.Store(true)
	s.Border.up.Store(true)
	if err := s.waitForLinks(ctx, 0, 120*time.Millisecond); err != nil {
		t.Errorf("with each node up the wait ended with %v", err)
	}
	// A world with no such node, as a machine that runs a part of a world
	// has, waits for none.
	if err := (&Sim{}).waitForLinks(ctx, 0, 120*time.Millisecond); err != nil {
		t.Errorf("a world with no network node waited for one: %v", err)
	}
	// A carrier's tenant dials the switch as the nodes do, and the boot
	// waits for the tenant's own side. On 26 December 2026, on a machine
	// with a load of 50, a test had a carrier send in the moment after the
	// switch had its hello, and the carrier's link refused the message. A
	// tenant that has not dialled is not up: the wait ends with an error
	// that names the carrier. A carrier that its seat's holder runs on a
	// node of its own has no link of the tenant, and the boot does not
	// wait for it.
	down := &Sim{Tenants: map[string]*host.Tenant{"LH": {}, "BA": {}, "AF": nil}, external: map[string]bool{"BA": true}}
	if err := down.waitForLinks(ctx, 0, 120*time.Millisecond); err == nil || !strings.Contains(err.Error(), "own side is not up: [LH]") {
		t.Errorf("with the tenant of LH not up the wait ended with %v, want an error that names LH and not BA", err)
	}
	own := &Sim{Tenants: map[string]*host.Tenant{"BA": {}}, external: map[string]bool{"BA": true}}
	if err := own.waitForLinks(ctx, 0, 120*time.Millisecond); err != nil {
		t.Errorf("the boot waited for a carrier that runs on its holder's own node: %v", err)
	}
	// A node comes up while the boot waits.
	late := &Sim{ANSP: &ANSP{netNode: &netNode{}}}
	go func() {
		time.Sleep(100 * time.Millisecond)
		late.ANSP.up.Store(true)
	}()
	if err := late.waitForLinks(ctx, 0, 5*time.Second); err != nil {
		t.Errorf("the wait did not see a node that came up after 100 ms: %v", err)
	}
}
