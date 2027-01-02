package sim

import (
	"bufio"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/transport"
)

// liveOnSwitch waits until the switch has, or does not have, a link of
// the carrier.
func liveOnSwitch(s *Sim, code string, want bool, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		live := false
		for _, p := range s.Switch.LivePeers() {
			if p == code {
				live = true
			}
		}
		if live == want {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// helloRefused dials the switch as the carrier with a token and says
// whether the switch closed the connection. A switch that takes a hello
// keeps the connection open and says nothing until a message comes.
func helloRefused(t *testing.T, addr, code, token string) bool {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	hello, _ := json.Marshal(transport.Hello{Peer: code, Role: "carrier", Format: "typeb", Token: token})
	if err := transport.DefaultFramer().WriteFrame(conn, hello); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(3 * time.Second)) //nolint:errcheck
	_, err = bufio.NewReader(conn).ReadByte()
	if err == nil {
		return false
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return false
	}
	return true
}

// The link token of a claim is the claim's own. A stranger takes a free
// seat, claims the carrier and gives the seat back. The world's own
// system is then on the switch again, and the token that the stranger
// has opens nothing: not then, and not when the next holder claims.
//
// Before, the token of each claim was the token of the carrier's name,
// which is the token of the world's own system. The switch lost it when
// the carrier was given back, and refused the world's system from then
// on. A switch that had it took the stranger's hello in place of the
// world's system or of the next holder's node.
func TestAClaimHasATokenOfItsOwn(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "claim"})
	var code string
	for _, c := range s.Manifest.Carriers {
		if c.Transport != "matip" {
			code = c.Designator
			break
		}
	}
	if !liveOnSwitch(s, code, true, 30*time.Second) {
		t.Fatalf("%s is not on the switch at the start", code)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	mux.HandleFunc("POST /carrier/{carrier}/claim", s.serveClaim)
	mux.HandleFunc("GET /carrier/{carrier}/pack", s.servePack)
	do := func(method, path string, headers map[string]string) (int, StartPack) {
		req := httptest.NewRequest(method, path, nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var pack StartPack
		json.Unmarshal(rec.Body.Bytes(), &pack) //nolint:errcheck
		return rec.Code, pack
	}
	own := linkToken("claim", code)

	_, stranger, err := s.Airline.Take(code, "a stranger")
	if err != nil {
		t.Fatal(err)
	}
	status, first := do("POST", "/carrier/"+code+"/claim", map[string]string{"X-Seat-Token": stranger})
	if status != 200 || len(first.Token) != 32 {
		t.Fatalf("the claim: %d, token %q", status, first.Token)
	}
	if first.Token == own {
		t.Fatal("the claim gave the token of the world's own system")
	}
	// The pack of a carrier is for its seat and for the operator.
	for name, h := range map[string]map[string]string{
		"no token":          nil,
		"a token of no one": {"X-Seat-Token": "0123456789abcdef01234567"},
		"a key of no one":   {secretHeader: "not the key"},
	} {
		if status, pack := do("GET", "/carrier/"+code+"/pack", h); status != http.StatusForbidden || pack.Token != "" {
			t.Errorf("the pack with %s: %d, token %q; want 403 and no token", name, status, pack.Token)
		}
	}
	if status, pack := do("GET", "/carrier/"+code+"/pack", map[string]string{"X-Seat-Token": stranger}); status != 200 || pack.Token != first.Token {
		t.Errorf("the pack for the seat: %d, token %q; want 200 and the token of the claim", status, pack.Token)
	}
	if status, pack := do("GET", "/carrier/"+code+"/pack", map[string]string{secretHeader: "claim"}); status != 200 || pack.Token != first.Token {
		t.Errorf("the pack for the operator: %d, token %q; want 200 and the token of the claim", status, pack.Token)
	}
	// A second claim by the same holder is the same claim.
	if _, again := do("POST", "/carrier/"+code+"/claim", map[string]string{"X-Seat-Token": stranger}); again.Token != first.Token {
		t.Errorf("a second claim of a claimed carrier made a new token")
	}

	// The stranger gives the seat back, and the world's system is on the
	// switch again.
	if status, _ := do("POST", "/carrier/"+code+"/release", map[string]string{"X-Seat-Token": stranger}); status != 200 {
		t.Fatalf("the release: %d", status)
	}
	if s.External(code) {
		t.Fatal("the carrier is still claimed after the release")
	}
	if !liveOnSwitch(s, code, true, 60*time.Second) {
		t.Fatalf("the world's own system of %s is not on the switch 60 s after the carrier was given back", code)
	}
	addr := s.Switch.Addr("link-net")
	if !helloRefused(t, addr, code, first.Token) {
		t.Error("the switch took the token of a claim that is over")
	}
	if !liveOnSwitch(s, code, true, 0) {
		t.Error("the world's own system lost its link to a hello with an old token")
	}

	// The next holder's claim has another token, and the old one does
	// not open it.
	_, holder, err := s.Airline.Take(code, "the next holder")
	if err != nil {
		t.Fatal(err)
	}
	status, second := do("POST", "/carrier/"+code+"/claim", map[string]string{"X-Seat-Token": holder})
	if status != 200 || len(second.Token) != 32 || second.Token == first.Token || second.Token == own {
		t.Fatalf("the second claim: %d, token %q (the first %q, the world's own %q)", status, second.Token, first.Token, own)
	}
	if !liveOnSwitch(s, code, false, 10*time.Second) {
		t.Fatal("the world's system is still on the switch after the claim")
	}
	if !helloRefused(t, addr, code, first.Token) {
		t.Error("the switch took the first claim's token for the second claim")
	}
	if !helloRefused(t, addr, code, own) {
		t.Error("the switch took the token of the world's own system for a claimed carrier")
	}
	if helloRefused(t, addr, code, second.Token) {
		t.Error("the switch refused the token of the claim that holds")
	}
	if status, pack := do("GET", "/carrier/"+code+"/pack", map[string]string{"X-Seat-Token": stranger}); status != http.StatusForbidden || pack.Token != "" {
		t.Errorf("the pack with the token of a seat that is over: %d, token %q", status, pack.Token)
	}
}
