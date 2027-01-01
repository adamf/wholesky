package airline

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// cacheWorld gives the same rows to each request, as the lobby's cache of
// a world that runs does.
type cacheWorld struct {
	actWorld
	rows []CarrierInfo
}

func (w *cacheWorld) Carriers() []CarrierInfo { return w.rows }

// The lobby has each seat as it is now. The world gives the same 3 rows
// to each request: United with a score of 1, Delta with 2, and XX of
// another machine, which a holder of that machine has. Riley takes United
// and the lobby says so. Riley releases it, and the lobby has no seat for
// United at once. The row of XX keeps the seat that its machine gave.
// The world's row of Delta has a seat that the registry of this machine
// does not have, and the lobby has none for Delta.
// The world's own rows are not written and not sorted: until 31 December
// 2026 each request wrote the seat into them and sorted them in place, so
// a seat that was released stayed in the lobby until the world made its
// rows again, and 2 requests at 1 time wrote the same rows.
func TestTheLobbyHasEachSeatAsItIsNow(t *testing.T) {
	reg := New(time.Minute)
	w := &cacheWorld{rows: []CarrierInfo{{Code: "UA", Score: Scorecard{Score: 1}}, {Code: "DL", Score: Scorecard{Score: 2}, Seat: &Seat{Holder: "a holder who left"}}, {Code: "XX", Seat: &Seat{Holder: "a holder of another machine"}}}}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: w, Local: func(code string) bool { return code != "XX" }}).Routes(mux)
	lobby := func() string {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carriers.json", nil))
		var out struct {
			Carriers []CarrierInfo `json:"carriers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		var said []string
		for _, c := range out.Carriers {
			holder := "nobody"
			if c.Seat != nil {
				holder = c.Seat.Holder
			}
			said = append(said, c.Code+" "+holder)
		}
		return strings.Join(said, ", ")
	}
	// The answer is in the order of the scores: Delta, United, XX.
	if got, want := lobby(), "DL nobody, UA nobody, XX a holder of another machine"; got != want {
		t.Fatalf("the lobby at the start is %q, want %q", got, want)
	}
	_, token, err := reg.Take("UA", "Riley")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := lobby(), "DL nobody, UA Riley, XX a holder of another machine"; got != want {
		t.Errorf("the lobby with the seat taken is %q, want %q", got, want)
	}
	if err := reg.Release("UA", token); err != nil {
		t.Fatal(err)
	}
	if got, want := lobby(), "DL nobody, UA nobody, XX a holder of another machine"; got != want {
		t.Errorf("the lobby after the release is %q, want %q", got, want)
	}
	if w.rows[0].Code != "UA" || w.rows[1].Code != "DL" || w.rows[2].Code != "XX" || w.rows[0].Seat != nil || w.rows[1].Seat == nil {
		t.Errorf("the requests changed the world's own rows: %+v", w.rows)
	}
}

// A read of a carrier that the world does not have is refused with the
// status 404, and says so. Until 31 December 2026 the state of ZZ was a
// carrier with no flight, its inbox no decision and its tape null, each
// with the status 200. The tape of a carrier with no line is an empty
// list.
func TestAReadOfACarrierThatIsNotInTheWorldIsRefused(t *testing.T) {
	reg := New(time.Minute)
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: &actWorld{}}).Routes(mux)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, strings.TrimSpace(rec.Body.String())
	}
	for _, part := range []string{"state", "inbox", "inbox?mine=1", "tape"} {
		if code, body := get("/carrier/ZZ/" + part); code != http.StatusNotFound || body != `{"error":"no carrier ZZ in this world: the lobby lists the carriers"}` {
			t.Errorf("GET /carrier/ZZ/%s answered %d %s", part, code, body)
		}
		if code, body := get("/carrier/ua/" + part); code != http.StatusOK {
			t.Errorf("GET /carrier/ua/%s answered %d %s", part, code, body)
		}
	}
	if code, body := get("/carrier/UA/tape"); code != http.StatusOK || body != "[]" {
		t.Errorf("the tape of a carrier with no line is %d %s, want an empty list", code, body)
	}
}

// A request that is refused sets nothing. The seat of United has
// operations control and pricing on autopilot.
//
// manual true with a size of -1 for operations control is refused, and
// the department stays on autopilot: until 31 December 2026 the request
// was refused and the department was manual. manual true with a size for
// pricing, which has no measure, is refused in the same way. A size with
// manual false is refused: it was dropped. manual true with a size of 5
// is taken. A holder of the kind robot is refused for a role and for a
// seat: it was taken as a person.
func TestARequestThatIsRefusedSetsNothing(t *testing.T) {
	reg := New(time.Minute)
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: &actWorld{}}).Routes(mux)
	_, token, err := reg.Take("UA", "Riley")
	if err != nil {
		t.Fatal(err)
	}
	post := func(path, body string) (int, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			Error string `json:"error"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out.Error
	}
	manual := func(dept string) bool { return reg.Manual("UA", dept) }
	for _, c := range []struct{ body, want, dept string }{
		{`{"department":"ops","manual":true,"ask_from":-1}`, "airline: the size to ask from is from 0 to 100000 ", "ops"},
		{`{"department":"ops","manual":true,"ask_from":100001}`, "airline: the size to ask from is from 0 to 100000 ", "ops"},
		{`{"department":"pricing","manual":true,"ask_from":5}`, "airline: pricing asks about each of its events: they have no size", "pricing"},
		{`{"department":"ops","manual":false,"ask_from":5}`, "airline: ask_from is the size from which a manual department asks: it does not go with manual false", "ops"},
	} {
		if code, said := post("/carrier/UA/departments", c.body); code != http.StatusBadRequest || !strings.HasPrefix(said, c.want) {
			t.Errorf("%s answered %d %q, want 400 %q", c.body, code, said, c.want)
		}
		if manual(c.dept) {
			t.Errorf("%s was refused, and %s is manual", c.body, c.dept)
		}
	}
	if code, said := post("/carrier/UA/departments", `{"department":"ops","manual":true,"ask_from":5}`); code != http.StatusOK || !manual("ops") {
		t.Errorf("manual with a size answered %d %q", code, said)
	}
	if seat, _ := reg.Seat("UA"); seat.AskFrom["ops"] != 5 {
		t.Errorf("operations control asks from %d, want 5", seat.AskFrom["ops"])
	}
	// A size alone, for a department that is manual.
	if code, said := post("/carrier/UA/departments", `{"department":"ops","ask_from":7}`); code != http.StatusOK {
		t.Errorf("a size alone answered %d %q", code, said)
	}
	if seat, _ := reg.Seat("UA"); seat.AskFrom["ops"] != 7 {
		t.Errorf("operations control asks from %d, want 7", seat.AskFrom["ops"])
	}
	if code, said := post("/carrier/UA/roles", `{"holder":"Sam","kind":"robot","departments":["labour"]}`); code != http.StatusBadRequest || said != `airline: a holder is a person or a model, and "robot" is neither` {
		t.Errorf("a role for a robot answered %d %q", code, said)
	}
	if seat, _ := reg.Seat("UA"); len(seat.Roles) != 0 {
		t.Errorf("the refused role is in the seat: %+v", seat.Roles)
	}
	if code, said := post("/carrier/UA/take", `{"holder":"Sam","kind":"robot"}`); code != http.StatusBadRequest || said != `airline: a holder is a person or a model, and "robot" is neither` {
		t.Errorf("a seat for a robot answered %d %q", code, said)
	}
	for _, kind := range []string{"person", "model", ""} {
		if err := holderKind(kind); err != nil {
			t.Errorf("the kind %q is refused: %v", kind, err)
		}
	}
}
