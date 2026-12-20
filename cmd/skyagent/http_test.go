package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A model that has a shell and no MCP holds a seat through the tools
// over HTTP. On 20 December 2026 scripts/seat-model.sh did not start
// from a Claude Code session, which does not start another, and 2
// models were seated as subagents through a bridge written for the day.
// The bridge is now the program's own: the same tools, the same seat.
func TestAModelWithAShellHoldsASeat(t *testing.T) {
	var sawToken string
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/take"):
			json.NewEncoder(w).Encode(map[string]any{"seat": map[string]any{"carrier": "DL"}, "token": "the seat's token"}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/inbox"):
			sawToken = r.Header.Get("X-Seat-Token")
			json.NewEncoder(w).Encode([]map[string]any{{"id": "d7", "title": "DL367 will leave 95 minutes late"}}) //nolint:errcheck
		case strings.HasSuffix(r.URL.Path, "/decide"):
			w.WriteHeader(400)
			json.NewEncoder(w).Encode(map[string]string{"error": "airline: no open decision d9"}) //nolint:errcheck
		default:
			w.WriteHeader(404)
			json.NewEncoder(w).Encode(map[string]string{"error": "no route " + r.URL.Path}) //nolint:errcheck
		}
	}))
	defer world.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, model: "claude-sonnet-5-5"}
	at := make(chan net.Addr, 1)
	done := make(chan error, 1)
	go func() { done <- serveHTTP(ctx, s, "127.0.0.1:0", func(a net.Addr) { at <- a }) }()
	var base string
	select {
	case a := <-at:
		base = "http://" + a.String()
	case err := <-done:
		t.Fatalf("the tools over HTTP did not start: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("the tools over HTTP did not start in 5 seconds")
	}
	do := func(method, path, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}

	// The list has each tool of the MCP server, with what it takes.
	names, err := toolNames()
	if err != nil {
		t.Fatal(err)
	}
	code, list := do("GET", "/tools", "")
	if code != 200 {
		t.Fatalf("GET /tools: %d", code)
	}
	for _, n := range names {
		if !strings.Contains(list, "\n"+n+": ") && !strings.HasPrefix(list, n+": ") {
			t.Errorf("the list over HTTP lacks the tool %s", n)
		}
	}
	if !strings.Contains(list, `"option"`) || !strings.Contains(list, "needs: ") {
		t.Errorf("the list does not say what a tool takes:\n%.400s", list)
	}

	// The seat is taken, and its token goes with the next call: the
	// model never has it.
	if code, out := do("POST", "/call/take_seat", `{"carrier":"dl","holder":"Sonnet"}`); code != 200 || strings.Contains(out, "the seat's token") {
		t.Fatalf("take_seat over HTTP: %d %s", code, out)
	}
	code, out := do("POST", "/call/inbox", `{}`)
	if code != 200 || !strings.Contains(out, "DL367 will leave 95 minutes late") || sawToken != "the seat's token" {
		t.Errorf("inbox over HTTP: %d %s, and the world saw the token %q", code, out, sawToken)
	}
	// A call with no body is a call with no arguments.
	if code, out := do("POST", "/call/inbox", ""); code != 200 || !strings.Contains(out, "decisions") {
		t.Errorf("inbox with no body: %d %s", code, out)
	}
	// What the world refuses comes back as an error that says why.
	if code, out := do("POST", "/call/decide", `{"id":"d9","option":"hold"}`); code != http.StatusBadRequest || !strings.Contains(out, "no open decision d9") {
		t.Errorf("a refused decision: %d %s", code, out)
	}
	if code, out := do("POST", "/call/fly_the_aircraft", `{}`); code != http.StatusNotFound || !strings.Contains(out, "no tool") {
		t.Errorf("a tool that is not one: %d %s", code, out)
	}
	if code, out := do("POST", "/call/inbox", `not json`); code != http.StatusBadRequest || !strings.Contains(out, "JSON") {
		t.Errorf("arguments that are not JSON: %d %s", code, out)
	}

	// The brief for such a model says how to call a tool.
	b, err := brief("DL", "Sonnet", "ops", "23:30", false, base)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{base + "/tools", base + "/call/NAME", "curl -s"} {
		if !strings.Contains(b, want) {
			t.Errorf("the brief for a model with a shell lacks %q", want)
		}
	}
	if plain, _ := brief("DL", "Sonnet", "ops", "23:30", false, ""); strings.Contains(plain, "curl") {
		t.Error("the brief for a model with MCP tells it to use curl")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the tools over HTTP ended with %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("the tools over HTTP did not stop with their context")
	}
}
