package sim

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The world's address is the address of its switch, and the switch is a
// jetway node with an API of its own: a booking form, an order endpoint,
// a route that sends a stored message again, and an export. A stranger
// reads the switch and changes nothing. The operator changes it with the
// operator's key.
//
// Before, each of those routes answered a stranger at the root of the
// world's address and under /switch/. A stranger sent any message of any
// carrier through the switch again, by the id that the public list of
// messages gives.
func TestTheSwitchsOwnAPIIsTheOperators(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "the-key", Console: freeAddr(t)})
	h := s.Switch.API.Handler()
	do := func(method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// The reads of the console's page stay open under /switch/, and the
	// list of messages gives a stranger the id of a message that came in.
	var id string
	deadline := time.Now().Add(worldWait)
	for id == "" {
		rec := do("GET", "/switch/api/messages?limit=200", "", nil)
		if rec.Code != 200 {
			t.Fatalf("a stranger does not read the messages of the switch: %d %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Messages []struct {
				ID        string `json:"id"`
				Direction string `json:"direction"`
			} `json:"messages"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		for _, m := range out.Messages {
			if m.Direction == "in" {
				id = m.ID
			}
		}
		if id == "" {
			if time.Now().After(deadline) {
				t.Fatalf("no message came in to the switch in %s", worldWait)
			}
			time.Sleep(250 * time.Millisecond)
		}
	}
	for _, path := range []string{"/switch/", "/switch/api/status", "/switch/api/message/" + id, "/healthz"} {
		if rec := do("GET", path, "", nil); rec.Code != 200 {
			t.Errorf("a stranger reads GET %s: %d, want 200", path, rec.Code)
		}
	}
	// At the root of the address the switch's API is the node's own, and
	// a node with an admin token guards each read of it. A stranger reads
	// the same under /switch/, and the operator reads at the root.
	for _, path := range []string{"/api/status", "/api/flights", "/api/stream", "/api/messages"} {
		if rec := do("GET", path, "", nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("a stranger reads GET %s at the root: %d, want 401", path, rec.Code)
		}
	}
	if rec := do("GET", "/api/status", "", map[string]string{"Authorization": "Bearer the-key"}); rec.Code != 200 {
		t.Errorf("the operator reads GET /api/status at the root: %d, want 200", rec.Code)
	}
	// Each change is refused, at the root and under the prefix, with the
	// prefix once or 2 times.
	changes := []struct{ method, path, body string }{
		{"POST", "/api/message/" + id + "/replay", ""},
		{"POST", "/api/book", "{}"},
		{"POST", "/ndc", "<OrderCreateRQ/>"},
		{"POST", "/api/admin/retire", `{"before":"2099-01-01T00:00:00Z"}`},
		{"GET", "/api/admin/export", ""},
		{"POST", "/api/pnr/ABC123/cancel", "{}"},
		{"POST", "/api/queue/item/1/work", "{}"},
		{"DELETE", "/api/message/" + id, ""},
	}
	for _, c := range changes {
		for _, prefix := range []string{"", "/switch", "/switch/switch"} {
			for name, hdr := range map[string]map[string]string{
				"no key":          nil,
				"a key of no one": {secretHeader: "the-kex", "Authorization": "Bearer the-kex"},
			} {
				rec := do(c.method, prefix+c.path, c.body, hdr)
				if rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
					t.Errorf("a stranger with %s: %s %s%s: %d %.80s; want 401 or 403", name, c.method, prefix, c.path, rec.Code, rec.Body.String())
				}
			}
		}
	}
	// The operator sends the message again, with the key as the world's
	// pages send it and as a jetway node takes it.
	for _, tc := range []struct {
		path string
		hdr  map[string]string
	}{
		{"/switch/api/message/" + id + "/replay", map[string]string{secretHeader: "the-key"}},
		{"/api/message/" + id + "/replay", map[string]string{"Authorization": "Bearer the-key"}},
	} {
		rec := do("POST", tc.path, "", tc.hdr)
		var out struct {
			From string `json:"replayed_from"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		if rec.Code != 200 || out.From != id {
			t.Errorf("the operator's POST %s: %d %.120s; want 200 and replayed_from %s", tc.path, rec.Code, rec.Body.String(), id)
		}
	}
	// The world's own routes under the prefix keep their own guards.
	code := s.Manifest.Carriers[0].Designator
	if rec := do("GET", "/switch/carrier/"+code+"/state", "", nil); rec.Code != 200 {
		t.Errorf("GET /switch/carrier/%s/state: %d, want 200", code, rec.Code)
	}
	if rec := do("POST", "/switch/carrier/"+code+"/take", `{"holder":"a person"}`, nil); rec.Code != 200 {
		t.Errorf("a take under the prefix: %d %s, want 200", rec.Code, rec.Body.String())
	}
}
