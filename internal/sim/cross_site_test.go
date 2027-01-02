package sim

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A page of another site does not change the world. The routes that
// need no token are open to each visitor: take a free seat, close an
// airport, add an event to the day, join a world. A browser sends a
// post to them for a page of any site, and marks it as from another
// site. The world's address is the address of its switch, and the
// switch refuses such a request for each route of the address, the
// world's own with it. The pages of the world post from the same
// origin, and a tool sends no such mark: both go through.
func TestAPageOfAnotherSiteDoesNotChangeTheWorld(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "k", Console: freeAddr(t)})
	h := s.Switch.API.Handler()
	var free []string
	for _, c := range s.Manifest.Carriers {
		free = append(free, c.Designator)
	}
	if len(free) < 3 {
		t.Fatal("the world has fewer than 3 carriers")
	}
	hub := s.Manifest.Carriers[0].Hub
	n := 0
	post := func(path, body, site string) int {
		n++
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("Content-Type", "text/plain")
		// Each request is a visitor of its own to the limits of 1 act
		// per address.
		req.RemoteAddr = fmt.Sprintf("198.51.100.%d:4000", n)
		if site != "" {
			req.Header.Set("Sec-Fetch-Site", site)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	hello := `{"name":"a guest","code":"ZW","token":"t","switch_tty":"XCHDDZW","carriers":[{"designator":"ZQ","tty_address":"MADRMZQ","format":"typeb"}]}`
	event := `{"kind":"weather","airport":"` + hub + `","duration":60}`
	routes := map[string]string{
		"/carrier/" + free[0] + "/take":        `{"holder":"a page of another site"}`,
		"/switch/carrier/" + free[0] + "/take": `{"holder":"a page of another site"}`,
		"/eye/chaos":                           `{"action":"close","airport":"` + hub + `"}`,
		"/noc/inject":                          event,
		"/federation/world":                    hello,
	}
	events := len(s.noc.events)
	for path, body := range routes {
		if code := post(path, body, "cross-site"); code != http.StatusForbidden {
			t.Errorf("a post to %s that the browser marks as from another site: %d, want 403", path, code)
		}
	}
	if _, held := s.Airline.Seat(free[0]); held {
		t.Errorf("a page of another site took the seat of %s", free[0])
	}
	if len(s.noc.events) != events || len(s.Worlds()) != 0 {
		t.Errorf("a page of another site changed the day or joined a world: %d events, %d worlds", len(s.noc.events), len(s.Worlds()))
	}
	// The world's own pages, from the same origin, and a tool with no mark.
	for i, site := range []string{"same-origin", ""} {
		who := map[string]string{"same-origin": "a page of the world", "": "a tool"}[site]
		if code := post("/carrier/"+free[i+1]+"/take", `{"holder":"`+who+`"}`, site); code != http.StatusOK {
			t.Errorf("%s takes a free seat: %d, want 200", who, code)
		}
		if _, held := s.Airline.Seat(free[i+1]); !held {
			t.Errorf("%s did not get the seat of %s", who, free[i+1])
		}
		for _, path := range []string{"/eye/chaos", "/noc/inject", "/federation/world"} {
			if code := post(path, routes[path], site); code == http.StatusForbidden {
				t.Errorf("%s posts to %s: refused with 403", who, path)
			}
		}
	}
	if len(s.noc.events) == events {
		t.Error("an event of the world's own page was not added to the day")
	}
}
