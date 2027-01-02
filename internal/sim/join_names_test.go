package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A world that joins brings names and addresses of its own, and takes
// none that this world has. POST /federation/world needs no key, so the
// hello is a stranger's.
//
// Before, the code of the hello was not compared with the names of this
// world. A hello with the designator of a carrier, with a token of the
// stranger's choice, gave that name that token on the switch and cut the
// carrier's link. The stranger then dialled the switch as the carrier.
// The address of a distribution system of the hello was not compared
// with the addresses of this world's carriers, nor the switch's address
// and the watcher's with any address, nor a carrier's ICAO designator:
// each took the traffic of the party that had it. A second world could
// name a carrier of a first joined world, and this world then passed the
// requests of that carrier's seat, with its token, to either of the 2.
func TestAJoinedWorldTakesNoNameOrAddressOfThisWorld(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "k"})
	var ours world.Carrier
	for _, c := range s.Manifest.Carriers {
		if c.Transport != "matip" {
			ours = c
			break
		}
	}
	gds := s.GDSes[0]
	if !liveOnSwitch(s, ours.Designator, true, 30*time.Second) || !liveOnSwitch(s, gds.Designator, true, 30*time.Second) {
		t.Fatalf("%s and %s are not on the switch at the start", ours.Designator, gds.Designator)
	}
	addr := s.Switch.Addr("link-net")
	n := 0
	join := func(h worldHello) int {
		n++
		b, _ := json.Marshal(h)
		req := httptest.NewRequest("POST", "/federation/world", bytes.NewReader(b))
		// The world takes 1 hello from an address in 10 s.
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", n)
		rec := httptest.NewRecorder()
		s.serveJoinWorld(rec, req)
		return rec.Code
	}
	owner := func(address string) string {
		p := s.Switch.Gateway.PeerByAddress(address)
		if p == nil {
			return ""
		}
		if p.Via != "" {
			return p.Via
		}
		return p.Name
	}
	guest := func(code string) worldHello {
		return worldHello{Name: "a guest", Code: code, Token: "the-guests-token", SwitchTTY: "XCHDD" + code, URL: "http://127.0.0.1:9",
			Carriers: []world.Carrier{{Designator: "ZQ", TTYAddress: "MADRMZQ", ICAO: "ZQQ", Format: "typeb", Name: "Guest Air"}},
			// The guest has a distribution system with the designator of
			// one of this world's, at another city, as the mirror world has.
			GDS: []gdsInfo{{Designator: gds.Designator, Address: "MADRM" + gds.Designator}}}
	}
	with := func(change func(*worldHello)) worldHello {
		h := guest("ZW")
		change(&h)
		return h
	}
	refused := map[string]worldHello{
		"the code is a carrier of this world":             guest(ours.Designator),
		"the code is a distribution system of this world": guest(gds.Designator),
		"the code is a network of this world":             guest(dspPeer(0)),
		"a carrier has the address of a carrier of this world": with(func(h *worldHello) {
			h.Carriers[0].TTYAddress = ours.TTYAddress
		}),
		"a carrier has the address of a distribution system of this world": with(func(h *worldHello) {
			h.Carriers[0].TTYAddress = gds.Address
		}),
		"a carrier has the designator of a distribution system of this world": with(func(h *worldHello) {
			h.Carriers[0].Designator = gds.Designator
		}),
		"a carrier has the ICAO designator of a carrier of this world": with(func(h *worldHello) {
			h.Carriers[0].ICAO = ours.ICAO
		}),
		"a carrier has an address in the addresses of a carrier of this world": with(func(h *worldHello) {
			h.Carriers[0].TTYAddress = "ZZZKK" + ours.Designator
		}),
		"a distribution system has the address of a carrier of this world": with(func(h *worldHello) {
			h.GDS[0].Address = ours.TTYAddress
		}),
		"the switch has the address of a distribution system of this world": with(func(h *worldHello) {
			h.SwitchTTY = gds.Address
		}),
		"the switch has the address of this world's switch": with(func(h *worldHello) {
			_, h.SwitchTTY = switchIdentity(0, s.worldCode)
		}),
		"the watcher is the address of a carrier of this world": with(func(h *worldHello) {
			h.Watcher = ours.TTYAddress
		}),
	}
	for name, h := range refused {
		if status := join(h); status != http.StatusConflict {
			t.Errorf("%s: the hello got %d, want 409", name, status)
		}
	}
	// Nothing of this world moved: each address has its owner, the links
	// are up, and the stranger's token opens no name of this world.
	if got := owner(ours.TTYAddress); got != ours.Designator {
		t.Errorf("the address of %s goes to %q", ours.Designator, got)
	}
	if got := owner(gds.Address); got != gds.Designator {
		t.Errorf("the address of %s goes to %q", gds.Designator, got)
	}
	if ours.ICAO != "" {
		if got := owner("EGLL" + ours.ICAO + "X"); got != ours.Designator {
			t.Errorf("the AFTN address of %s goes to %q", ours.Designator, got)
		}
	}
	for _, name := range []string{ours.Designator, gds.Designator} {
		if !helloRefused(t, addr, name, "the-guests-token") {
			t.Errorf("the switch took the guest's token for %s", name)
		}
		if !liveOnSwitch(s, name, true, 5*time.Second) {
			t.Errorf("%s lost its link", name)
		}
	}
	if len(s.Worlds()) != 0 {
		t.Fatalf("a refused world is joined: %+v", s.Worlds())
	}

	// A guest with names of its own joins, and can say hello again.
	if status := join(guest("ZW")); status != http.StatusOK {
		t.Fatalf("a guest with names of its own got %d, want 200", status)
	}
	if got := owner("MADRMZQ"); got != "ZW" {
		t.Errorf("the guest's carrier is reached by %q, want its trunk ZW", got)
	}
	if got := owner(gds.Address); got != gds.Designator {
		t.Errorf("after the guest, the address of %s goes to %q", gds.Designator, got)
	}
	if status := join(guest("ZW")); status != http.StatusOK {
		t.Errorf("the guest's second hello got %d, want 200", status)
	}
	// A second guest takes nothing of the first.
	second := guest("ZV")
	second.URL = "http://127.0.0.1:10"
	second.SwitchTTY = "XCHDDZV"
	second.GDS = []gdsInfo{{Designator: gds.Designator, Address: "BCNRM" + gds.Designator}}
	if status := join(second); status != http.StatusConflict {
		t.Errorf("a second guest with a carrier of the first got %d, want 409", status)
	}
	if got := s.worldURLOf("ZQ"); got != "http://127.0.0.1:9" {
		t.Errorf("the requests of the seat of ZQ go to %q, want the first guest", got)
	}
	second.Carriers[0] = world.Carrier{Designator: "ZR", TTYAddress: "MADRMZQ", Format: "typeb"}
	if status := join(second); status != http.StatusConflict {
		t.Errorf("a second guest with an address of the first got %d, want 409", status)
	}
	second.Carriers[0] = world.Carrier{Designator: "ZR", TTYAddress: "BCNRMZR", ICAO: "ZRR", Format: "typeb"}
	if status := join(second); status != http.StatusOK {
		t.Errorf("a second guest with names of its own got %d, want 200", status)
	}
}
