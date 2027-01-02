package sim

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A carrier that the world is started without (-external) has no claim.
// Its link token is the token of its name, for the life of the link
// secret. Its start pack is the operator's: a person who held its seat 1
// time would keep the token, and anyone takes a free seat.
func TestThePackOfACarrierThatTheWorldStartsWithoutIsTheOperators(t *testing.T) {
	m := smallWorld(t)
	code := m.Carriers[0].Designator
	s := bootManifest(t, m, Options{External: []string{code}, LinkSecret: "dev"})
	mux := http.NewServeMux()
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
	_, seat, err := s.Airline.Take(code, "a holder")
	if err != nil {
		t.Fatal(err)
	}
	for name, h := range map[string]map[string]string{"no token": nil, "the seat's token": {"X-Seat-Token": seat}} {
		if status, pack := do("GET", "/carrier/"+code+"/pack", h); status != http.StatusForbidden || pack.Token != "" {
			t.Errorf("the pack with %s: %d, token %q; want 403 and no token", name, status, pack.Token)
		}
	}
	if status, pack := do("POST", "/carrier/"+code+"/claim", map[string]string{"X-Seat-Token": seat}); status != http.StatusConflict || pack.Token != "" {
		t.Errorf("a claim by the seat: %d, token %q; want 409 and no token", status, pack.Token)
	}
	if status, pack := do("GET", "/carrier/"+code+"/pack", map[string]string{secretHeader: "dev"}); status != 200 || pack.Token != linkToken("dev", code) {
		t.Errorf("the pack for the operator: %d, token %q; want 200 and the token of the carrier's name", status, pack.Token)
	}
}
