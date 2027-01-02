package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/transport"

	"github.com/adamf/wholesky/internal/world"
)

// A world that is joined keeps its trunk from a second hello. A world
// that starts again says hello with a new token, and its trunk is then
// down. The code of each joined world is public. Before, a hello with
// that code and a token of the stranger's choice gave the trunk to the
// stranger's token and cut the link of the world.
func TestAJoinedWorldKeepsItsTrunkFromASecondHello(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "k"})
	addr := s.Switch.Addr("link-net")
	n := 0
	join := func(token string) int {
		n++
		h := worldHello{Name: "a guest", Code: "ZW", Token: token, SwitchTTY: "XCHDDZW", URL: "http://127.0.0.1:9",
			Carriers: []world.Carrier{{Designator: "ZQ", TTYAddress: "MADRMZQ", ICAO: "ZQQ", Format: "typeb", Name: "Guest Air"}}}
		b, _ := json.Marshal(h)
		req := httptest.NewRequest("POST", "/federation/world", bytes.NewReader(b))
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", n)
		rec := httptest.NewRecorder()
		s.serveJoinWorld(rec, req)
		return rec.Code
	}
	if status := join("the first token"); status != http.StatusOK {
		t.Fatalf("the guest's hello got %d", status)
	}
	// The guest's switch dials, and holds its trunk.
	trunk, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer trunk.Close()
	hello, _ := json.Marshal(transport.Hello{Peer: "ZW", Role: "switch", Format: "typeb", Token: "the first token"})
	if err := transport.DefaultFramer().WriteFrame(trunk, hello); err != nil {
		t.Fatal(err)
	}
	if !liveOnSwitch(s, "ZW", true, 10*time.Second) {
		t.Fatal("the guest's trunk did not come up")
	}
	// A stranger says hello with the guest's code and another token.
	if status := join("a stranger's token"); status != http.StatusConflict {
		t.Errorf("a second hello with another token, while the trunk is up, got %d, want 409", status)
	}
	if !helloRefused(t, addr, "ZW", "a stranger's token") {
		t.Error("the switch took the stranger's token for the guest's trunk")
	}
	if !liveOnSwitch(s, "ZW", true, 0) {
		t.Error("the guest lost its trunk to a second hello")
	}
	// The guest says the same hello again: nothing changes.
	if status := join("the first token"); status != http.StatusOK {
		t.Errorf("the guest's own second hello got %d, want 200", status)
	}
	// The guest stops and starts again with a new token.
	trunk.Close()
	if !liveOnSwitch(s, "ZW", false, 10*time.Second) {
		t.Fatal("the guest's trunk is still up after it closed")
	}
	if status := join("the token after the restart"); status != http.StatusOK {
		t.Errorf("the hello of a guest whose trunk is down got %d, want 200", status)
	}
	if helloRefused(t, addr, "ZW", "the token after the restart") {
		t.Error("the switch refused the guest's new token")
	}
}
