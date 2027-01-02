package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

// The seat's token goes with a request about the seat's own carrier, and
// with no other request. A tool takes the code of any carrier. The world
// passes a request for a carrier of a joined world on to that world, with
// the token that the request has. Before, each request had the token: a
// model that read the state of a carrier of a joined world gave the
// token of its own seat to that world, and a join needs no key.
func TestTheSeatsTokenGoesOnlyWithItsOwnCarrier(t *testing.T) {
	var mu sync.Mutex
	saw := map[string]string{}
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		saw[r.URL.Path] = r.Header.Get("X-Seat-Token")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"ok": true}) //nolint:errcheck
	}))
	defer world.Close()
	s := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "DL", token: "the token of DL"}
	ctx := context.Background()
	for _, path := range []string{"/carrier/DL/state", "/carrier/dl/tape?since=3", "/node/DL/api/status", "/carrier/ZQ/state", "/carrier/DLX/state", "/carriers.json", "/world.json", "/audit.json?carrier=DL"} {
		if _, err := s.call(ctx, "GET", path, nil); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := s.raw(ctx, "/carrier/ZQ/export/flights.csv"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.raw(ctx, "/carrier/DL/export/audit.csv"); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"/carrier/DL/state": "the token of DL", "/carrier/dl/tape": "the token of DL", "/node/DL/api/status": "the token of DL",
		"/carrier/DL/export/audit.csv": "the token of DL",
		"/carrier/ZQ/state":            "", "/carrier/DLX/state": "", "/carriers.json": "", "/world.json": "", "/audit.json": "",
		"/carrier/ZQ/export/flights.csv": "",
	}
	mu.Lock()
	defer mu.Unlock()
	for path, token := range want {
		got, asked := saw[path]
		if !asked || got != token {
			t.Errorf("GET %s had the token %q (asked %v), want %q", path, got, asked, token)
		}
	}
}
