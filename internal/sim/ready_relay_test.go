package sim

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/dayplan"
)

// A carrier's REA goes to the Network Manager through the switch. The
// towers and the Network Manager are 1 node of the world, behind 1 link
// of the switch, and the REA comes up that link with 1 addressee, the
// Network Manager. The switch sends it back down the same link: 2 units
// on 1 circuit.
//
// For 1 day of work the AFTN relay of jetway sent no message back down
// the link that it came on, and the switch filed each REA as
// undeliverable: 10 of them in the last minute of a live run. The rule
// is for a trunk to another switch, which has delivered the message
// already.
func TestACarriersREAReachesTheNetworkManager(t *testing.T) {
	s := bootWorld(t, Options{})
	if s.ANSP == nil {
		t.Skip("the world has no air navigation node")
	}
	ctx := context.Background()
	var c = s.Manifest.Carriers[0]
	f := s.timetable(c.Designator)[0]
	if !liveOnSwitch(s, atcPeer(0), true, 30*time.Second) {
		t.Fatalf("%s is not on the switch", atcPeer(0))
	}
	if err := s.ANSP.Ready(ctx, c, f, s.dateOf(c.Designator), dayplan.Flight{}); err != nil {
		t.Fatal(err)
	}
	find := func(st store.Store, dir store.Direction) *store.Message {
		msgs, err := st.ListMessages(ctx, store.MessageFilter{Limit: 2000})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range msgs {
			if m.Direction == dir && strings.Contains(string(m.Raw), "-TITLE REA") {
				return m
			}
		}
		return nil
	}
	var at, back *store.Message
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		if at = find(s.Switch.Store, store.Inbound); at != nil && at.Status != store.StatusReceived {
			if back = find(s.ANSP.GW.Store, store.Inbound); back != nil {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	if at == nil {
		t.Fatal("the REA did not reach the switch")
	}
	if at.Status != store.StatusApplied {
		t.Errorf("the switch has the REA as %s (%s), want applied", at.Status, at.Error)
	}
	if back == nil {
		t.Error("the REA did not come back down the link to the Network Manager")
	}
}
