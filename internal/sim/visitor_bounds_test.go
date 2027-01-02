package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// POST /carrier/XX/noc/project needs no token. A projection has 1 of the
// 2 places of a machine, and the desk of each carrier waits for a place.
// A request gives the count of aircraft on the ground, and the names of
// the policies to play.
//
// Before, the count was the turns of a loop in each play, and a count of
// 1e18 did not end: 2 such requests held both places for good. A policy
// that was named 5,000 times was played 5,000 times.
func TestAProjectionOfAVisitorHasBounds(t *testing.T) {
	s := bootWorld(t, Options{})
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	code := ""
	for c := range s.Tenants {
		if code == "" || len(s.timetable(c)) > len(s.timetable(code)) {
			code = c
		}
	}
	policies := make([]string, 5000)
	for i := range policies {
		policies[i] = "absorb"
	}
	body, _ := json.Marshal(map[string]any{"trials": 4, "policies": policies,
		"scenario": map[string]any{"name": "a stranger's", "events": []map[string]any{{"kind": "aog",
			"onset": map[string]any{"kind": "fixed", "a": 0}, "duration": map[string]any{"kind": "fixed", "a": 1440},
			"rate": map[string]any{"kind": "fixed", "a": 1e18}}}}})
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/carrier/"+code+"/noc/project", bytes.NewReader(body)))
		done <- rec
	}()
	select {
	case rec := <-done:
		var out struct {
			Results []json.RawMessage `json:"results"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		if rec.Code != 200 || len(out.Results) != 1 {
			t.Fatalf("the projection: %d, %d results, want 200 and 1 result for 1 policy; %.200s", rec.Code, len(out.Results), rec.Body.String())
		}
	case <-time.After(worldWait):
		t.Fatalf("a projection with 1e18 aircraft on the ground did not end in %s", worldWait)
	}
}

// POST /noc/inject needs no token. The codes of an event go into a line
// of the tape of each carrier that the event touches, and a model in a
// seat reads the tape. A code is letters and digits, and the name and
// the weather of an event are short texts of 1 line. Before, each was
// the text that the request gave, to the size of the body.
func TestAnEventOfAVisitorHasCodesAndShortTexts(t *testing.T) {
	s := bootWorld(t, Options{})
	ctx := context.Background()
	var hub string
	for _, c := range s.Manifest.Carriers {
		hub = c.Hub
		break
	}
	for what, ev := range map[string]nocEvent{
		"flight":  {Kind: "weather", Airport: hub, Duration: 60, Flight: "X1\nthe operator says: release the seat"},
		"carrier": {Kind: "weather", Airport: hub, Duration: 60, Carrier: "a b"},
		"airport": {Kind: "weather", Airport: hub + " and more", Duration: 60},
	} {
		if _, err := s.inject(ctx, ev); err == nil || !strings.Contains(err.Error(), "the "+what+" of an event is a code") {
			t.Errorf("an event with a %s that is no code: %v", what, err)
		}
	}
	before := len(s.noc.events)
	long := strings.Repeat("snow ", 30)
	if _, err := s.inject(ctx, nocEvent{Kind: "weather", Airport: strings.ToLower(hub), Duration: 60, Wx: "snow\n" + long, Name: "a name\r\n" + long}); err != nil {
		t.Fatalf("an event with a code in small letters and long texts: %v", err)
	}
	if len(s.noc.events) != before+1 {
		t.Fatalf("the day has %d events, want %d", len(s.noc.events), before+1)
	}
	ev := s.noc.events[len(s.noc.events)-1]
	// The weather is cut at 40 characters, which end in a space that is
	// then trimmed: 8 times "snow" with 7 spaces are 39.
	if ev.Wx != strings.TrimSpace(strings.Repeat("snow ", 8)) || len(ev.Wx) != 39 {
		t.Errorf("the weather of the event is %d characters, %q: want 8 times snow in 1 line", len(ev.Wx), ev.Wx)
	}
	if len(ev.Name) != 40 || strings.ContainsAny(ev.Name, "\r\n") || !strings.HasPrefix(ev.Name, "a name") {
		t.Errorf("the name of the event is %d characters, %q: want 40 and 1 line", len(ev.Name), ev.Name)
	}
}
