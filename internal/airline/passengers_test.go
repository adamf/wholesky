package airline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// movers is a world that moves passengers: 1 carrier with 1 cancelled
// flight.
type movers struct{ plain }

func (movers) Reaccommodation(carrier, flight, board string) (any, bool) {
	switch {
	case carrier != "UA":
		return nil, false
	case flight == "":
		return map[string]any{"carrier": "UA", "cancelled": 1}, true
	case flight == "UA0117" && board == "ORD":
		return map[string]any{"flight": "UA0117", "left": 4}, true
	}
	return nil, false
}

// plain is a world with nothing optional.
type plain struct{}

func (plain) Carriers() []CarrierInfo                             { return nil }
func (plain) Flights(string) []FlightState                        { return nil }
func (plain) Score(string) Scorecard                              { return Scorecard{} }
func (plain) Act(context.Context, string, Action) (string, error) { return "", nil }
func (plain) Clock() (float64, int)                               { return 0, 0 }

// What became of a cancelled flight's passengers is the carrier's to
// read: its list, or one flight with a board point. A flight that is not
// on the list, a carrier that is not here, and a world that moves no
// passengers each answer 404 and say which.
func TestTheReaccommodationOfACarrierIsServed(t *testing.T) {
	get := func(w World, path string) (int, map[string]any) {
		mux := http.NewServeMux()
		(&Server{World: w, Reg: New(0)}).Routes(mux)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		var body map[string]any
		json.Unmarshal(rec.Body.Bytes(), &body) //nolint:errcheck
		return rec.Code, body
	}
	if code, body := get(movers{}, "/carrier/ua/reaccom"); code != 200 || body["cancelled"] != float64(1) {
		t.Errorf("the carrier's list: %d %v", code, body)
	}
	if code, body := get(movers{}, "/carrier/UA/reaccom?flight=UA0117&board=ORD"); code != 200 || body["left"] != float64(4) {
		t.Errorf("one flight: %d %v", code, body)
	}
	for path, want := range map[string]string{
		"/carrier/UA/reaccom?flight=UA0200&board=ORD": "UA0200 from ORD is not a cancelled flight of UA today",
		"/carrier/DL/reaccom":                         "DL moves no passengers here",
	} {
		if code, body := get(movers{}, path); code != 404 || body["error"] != want {
			t.Errorf("GET %s: %d %v, want 404 %q", path, code, body, want)
		}
	}
	if code, body := get(plain{}, "/carrier/UA/reaccom"); code != 404 || body["error"] != "this world moves no passengers" {
		t.Errorf("a world that moves no passengers: %d %v", code, body)
	}
}

// The carrier's page has the list of cancelled flights, asks the world
// for it, and pulls the reaccommodate lever from it.
func TestTheCarriersPageListsTheCancelledFlights(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ops/UA", nil))
	page := rec.Body.String()
	for _, want := range []string{`<section class="wide" id="paxsec" hidden>`, `fetch("/carrier/"+CODE+"/reaccom")`, `{kind:"reaccommodate",flight,board,policy}`, `{kind:"reinstate",flight,board}`, `pax(); setInterval(pax, 5000);`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	// The lever is one of the operations department's.
	found := false
	for _, a := range Actions {
		found = found || (a.Kind == "reaccommodate" && a.Department == "ops")
	}
	if !found {
		t.Error("the operations department has no reaccommodate lever")
	}
	// So is the lever that puts a cancelled flight back. Its minutes are
	// optional, and a form does not ask before it sends.
	found = false
	for _, a := range Actions {
		if a.Kind != "reinstate" {
			continue
		}
		found = a.Department == "ops" && !a.Danger && len(a.Fields) == 3 && a.Fields[2].Name == "minutes" && a.Fields[2].Optional && !a.Fields[0].Optional && !a.Fields[1].Optional
	}
	if !found {
		t.Error("the operations department has no reinstate lever with a flight, a boarding point and optional minutes")
	}
	// Each booking of the list has its tickets, with what the statuses of
	// a coupon mean.
	for _, want := range []string{`m.coupons`, `tickets: "+esc(m.coupons)`, `O open, C checked in, L lifted (through the gate), F flown`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	// The page has what the passengers were told and what they answered,
	// and pulls the tell lever. The lever has the 3 policies.
	for _, want := range []string{`<div id="paxtold"`, `d.notices||{}`, `n.not_reached`, `n.answers`, `money(d.refund_asked||0)`, `{kind:"tell",policy}`, `m.told_at`,
		`(n.passengers||0)`, `(d.to_answer||0)`, `(f.to_answer||0)`, `m.answers_at`, `<th title="passengers with a new flight who were not told, and have not been to the airport yet: they hold the new seats">to answer</th>`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page has no %q", want)
		}
	}
	found = false
	for _, a := range Actions {
		if a.Kind == "tell" {
			found = a.Department == "ops" && len(a.Fields) == 1 && a.Fields[0].Name == "policy" && strings.Join(a.Fields[0].Options, ", ") == "at once, with the flight, nobody"
		}
	}
	if !found {
		t.Error("the operations department has no tell lever with the 3 policies")
	}
	// The operations centre has the day's line of it.
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/noc/UA", nil))
	page = rec.Body.String()
	for _, want := range []string{`id="told"`, `fetch("/carrier/" + CODE + "/reaccom")`, `kv(n.not_reached)`, `(n.passengers || 0)`, `(v.to_answer || 0)`, `told(); setInterval(told, 10000);`} {
		if !strings.Contains(page, want) {
			t.Errorf("the operations centre has no %q", want)
		}
	}
}
