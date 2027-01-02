package sim

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A restart does not forget the people: the seat, its token and its manual
// departments, the carrier handed to a node and where the node is, all come
// back from the state file, and the handed carrier is severed again with
// its token demanded.
func TestStateSurvivesARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	code := m.Carriers[0].Designator
	_, token, err := s.Airline.Take(code, "Adam")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual(code, token, "ops", true); err != nil {
		t.Fatal(err)
	}
	claimed, err := s.Claim(code)
	if err != nil {
		t.Fatal(err)
	}
	s.SetNodeURL(code, "http://node.example:8080")
	// A fare filed is a fare after the restart.
	f := s.Flights[code][0]
	s.fileFare(code, f.From, f.To, 0.85)
	deadline := time.Now().Add(5 * time.Second)
	for {
		if b, err := os.ReadFile(path); err == nil && len(b) > 0 && time.Since(time.Now()) < time.Second {
			if string(b) != "" && containsAll(string(b), code, "Adam", "node.example", "0.85") {
				break
			}
		}
		if time.Now().After(deadline) {
			b, _ := os.ReadFile(path)
			t.Fatalf("state never written: %s", b)
		}
		time.Sleep(100 * time.Millisecond)
	}
	s.Stop()

	s2, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	seat, held := s2.Airline.Seat(code)
	if !held || seat.Holder != "Adam" || !seat.Manual["ops"] || !s2.Airline.Authorised(code, token) {
		t.Fatalf("seat after restart: %+v held %v authorised %v", seat, held, s2.Airline.Authorised(code, token))
	}
	if !s2.External(code) || !s2.Tenants[code].Severed() {
		t.Errorf("the handed carrier is not handed after restart: external %v severed %v", s2.External(code), s2.Tenants[code].Severed())
	}
	if s2.NodeURL(code) != "http://node.example:8080" {
		t.Errorf("node url %q", s2.NodeURL(code))
	}
	if out, back := s2.tariff.EffectiveMultiplier(code, f.From, f.To), s2.tariff.EffectiveMultiplier(code, f.To, f.From); out != 0.85 || back != 0.85 {
		t.Errorf("the filed fare after restart: ×%.2f out, ×%.2f back", out, back)
	}
	// The token of the claim is in the state file, and the holder's node
	// has its link after the restart. It is the claim's own token, and
	// not the token of the carrier's name (claim_token_test.go).
	if pack, err := s2.Pack(code); err != nil || pack.Token != claimed.Token || pack.Token == linkToken("keep", code) {
		t.Errorf("the pack after the restart has the token %q, %v: want the token of the claim %q", pack.Token, err, claimed.Token)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !contains(s, sub) {
			return false
		}
	}
	return true
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

// A world that stops writes its state at once, and then no more. A change
// schedules its write half a second later. The world is stopped 0 seconds
// after a seat is taken: the file has the seat when Stop returns. The file
// is then removed, a second change is made, and 800 ms later there is no
// file: the stopped world wrote nothing.
func TestAStoppedWorldWritesItsStateOnceAndNoMore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	code := m.Carriers[0].Designator
	// The writes of the start are done before the change under test.
	time.Sleep(700 * time.Millisecond)
	if _, _, err := s.Airline.Take(code, "Late"); err != nil {
		s.Stop()
		t.Fatal(err)
	}
	s.saveState()
	s.Stop()
	b, err := os.ReadFile(path)
	if err != nil || !containsAll(string(b), code, "Late") {
		t.Fatalf("the world stopped with a change that waited for its write, and the file has: %s (%v)", b, err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s.saveState()
	time.Sleep(800 * time.Millisecond)
	// The day's files are the day keeper's: they are written at the stop
	// and they stay.
	left, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range left {
		if e.Name() == "state.json" || e.Name() == "state.json.tmp" {
			t.Fatalf("a stopped world wrote its state: the directory has %s", e.Name())
		}
	}
}
