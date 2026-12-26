package airline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

// actWorld is a world that takes each lever and keeps the kinds that it
// was given.
type actWorld struct {
	mu   sync.Mutex
	acts []string
}

func (w *actWorld) Carriers() []CarrierInfo        { return []CarrierInfo{{Code: "UA"}} }
func (w *actWorld) Flights(string) []FlightState   { return nil }
func (w *actWorld) Score(code string) Scorecard    { return Scorecard{Carrier: code} }
func (w *actWorld) Clock() (pos float64, warp int) { return 600, 30 }
func (w *actWorld) Act(_ context.Context, code string, a Action) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.acts = append(w.acts, a.Kind)
	return "done: " + a.Kind, nil
}

func (w *actWorld) kinds() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return strings.Join(w.acts, " ")
}

// call sends 1 request to the seats' server and reads its answer.
func call(t *testing.T, mux *http.ServeMux, method, path, token, body string) (int, map[string]any, string) {
	t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("X-Seat-Token", token)
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var out map[string]any
	json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
	return rec.Code, out, rec.Body.String()
}

// waitOpen waits until a carrier has n open decisions.
func waitOpen(t *testing.T, r *Registry, code string, n int) []Decision {
	t.Helper()
	for wait := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if in := r.Inbox(code); len(in) == n {
			return in
		}
		if time.Now().After(wait) {
			t.Fatalf("%s has %d decisions open, want %d", code, len(r.Inbox(code)), n)
		}
	}
}

// A seat is shared by role, through the world's own server. Avery takes
// United and gives pricing and sales to Riley, a model. From then on each
// of the 2 acts in its own departments and is refused in the other's: a
// lever, a department's mode and an answer to a decision. Each reads the
// whole carrier. The world asks 2 questions, 1 of pricing and 1 of
// operations control: Riley's inbox has 1, Avery's has 1, and a stranger
// reads 2. Avery takes sales back, and Riley then holds pricing alone.
// Riley gives the role back, and its token holds nothing.
func TestASeatIsSharedByRole(t *testing.T) {
	reg := New(time.Minute)
	world := &actWorld{}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: world}).Routes(mux)

	code, out, _ := call(t, mux, "POST", "/carrier/UA/take", "", `{"holder":"Avery"}`)
	avery, _ := out["token"].(string)
	if code != 200 || avery == "" {
		t.Fatalf("take: %d %v", code, out)
	}
	// A seat with 1 holder is as it was: it says nothing of roles.
	_, _, raw := call(t, mux, "GET", "/carrier/UA/state", "", "")
	if strings.Contains(raw, `"roles"`) || strings.Contains(raw, `"holds"`) {
		t.Errorf("the state of a seat with 1 holder names roles:\n%s", raw)
	}

	give := `{"holder":"Riley","kind":"model","model":"opus","departments":["pricing","sales"]}`
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/roles", "not the token", give); code != http.StatusForbidden {
		t.Errorf("a stranger gave a role: %d", code)
	}
	code, out, _ = call(t, mux, "POST", "/carrier/UA/roles", avery, give)
	riley, _ := out["token"].(string)
	role, _ := out["role"].(map[string]any)
	if code != 200 || len(riley) != 24 || riley == avery || role["id"] != "r1" || role["holder"] != "Riley" || role["kind"] != "model" || role["model"] != "opus" {
		t.Fatalf("give: %d %v", code, out)
	}
	for body, want := range map[string]string{
		`{"holder":"Sam","departments":["pricing"]}`:  "Riley holds pricing: take it back first",
		`{"holder":"Sam","departments":["catering"]}`: `no department "catering"`,
		`{"holder":"Sam","departments":[]}`:           "a role needs a department",
		`{"holder":" ","departments":["ops"]}`:        "a role needs a holder",
	} {
		code, out, _ := call(t, mux, "POST", "/carrier/UA/roles", avery, body)
		if got, _ := out["error"].(string); code != http.StatusBadRequest || !strings.Contains(got, want) {
			t.Errorf("give %s: %d %q, want 400 and %q", body, code, got, want)
		}
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/roles", riley, `{"holder":"Sam","departments":["ops"]}`); code != http.StatusForbidden || !strings.Contains(out["error"].(string), "only Avery, who holds the seat, gives a department") {
		t.Errorf("the holder of a role gave a role: %d %v", code, out)
	}

	// Everyone reads who holds what, and no token is in it.
	_, out, raw = call(t, mux, "GET", "/carrier/UA/state", "", "")
	seat := out["seat"].(map[string]any)
	roles := seat["roles"].([]any)
	if len(roles) != 1 || !reflect.DeepEqual(roles[0].(map[string]any)["departments"], []any{"pricing", "sales"}) ||
		!reflect.DeepEqual(seat["holds"], map[string]any{"pricing": "Riley", "sales": "Riley"}) || seat["holder"] != "Avery" {
		t.Errorf("the seat in the state: %v", seat)
	}
	if strings.Contains(raw, riley) || strings.Contains(raw, avery) {
		t.Error("the state has a token in it")
	}
	// The token of a role is not the seat's: the whole carrier is not its
	// holder's to release or to claim.
	if reg.Authorised("UA", riley) || !reg.Authorised("UA", avery) {
		t.Error("the role's token is taken for the seat's, or the seat's is not")
	}
	if err := reg.Release("UA", riley); err != ErrNotHeld {
		t.Errorf("the registry released the seat for the token of a role: %v", err)
	}
	if s, _ := reg.Seat("UA"); s.token != "" || len(s.Roles) != 1 || s.Roles[0].token != "" {
		t.Error("the seat as others see it has a token in it")
	}

	// A lever is used by the holder of its department.
	for _, c := range []struct {
		who, token, body string
		status           int
		why              string
	}{
		{"Riley", riley, `{"kind":"fares","multiplier":0.9}`, 200, ""},
		{"Riley", riley, `{"kind":"channel","choice":"webonly","count":1}`, 200, ""},
		{"Riley", riley, `{"kind":"cancel","flight":"UA0001","board":"ORD"}`, 403, "Avery holds ops, and Riley holds pricing, sales"},
		{"Avery", avery, `{"kind":"cancel","flight":"UA0001","board":"ORD"}`, 200, ""},
		{"Avery", avery, `{"kind":"fares","multiplier":1.1}`, 403, "Riley holds pricing, and Avery holds ops, crew, slots, ground, noc, labour, maintenance, network, treasury"},
		{"nobody", "not the token", `{"kind":"fares","multiplier":1.1}`, 403, "seat is not held by this token"},
		// A kind that is no lever goes to the world from a holder, and from
		// nobody else.
		{"nobody", "not the token", `{"kind":"no such lever"}`, 403, "seat is not held by this token"},
		{"nobody", "", `{"kind":"no such lever"}`, 403, "seat is not held by this token"},
	} {
		code, out, _ := call(t, mux, "POST", "/carrier/UA/act", c.token, c.body)
		got, _ := out["error"].(string)
		if code != c.status || !strings.Contains(got, c.why) {
			t.Errorf("%s sends %s: %d %q, want %d %q", c.who, c.body, code, got, c.status, c.why)
		}
	}
	if got := world.kinds(); got != "fares channel cancel" {
		t.Errorf("the world was given the levers %q, want fares channel cancel", got)
	}

	// A department's mode is set by its holder.
	for _, c := range []struct {
		who, token, body string
		status           int
	}{
		{"Riley", riley, `{"department":"pricing","manual":true}`, 200},
		{"Riley", riley, `{"department":"ops","manual":true}`, 403},
		{"Avery", avery, `{"department":"ops","manual":true,"ask_from":0}`, 200},
		{"Avery", avery, `{"department":"pricing","manual":false}`, 403},
		{"Riley", riley, `{"department":"ops","ask_from":5}`, 403},
	} {
		if code, out, _ := call(t, mux, "POST", "/carrier/UA/departments", c.token, c.body); code != c.status {
			t.Errorf("%s sets %s: %d %v, want %d", c.who, c.body, code, out, c.status)
		}
	}
	if s, _ := reg.Seat("UA"); !s.Manual["pricing"] || !s.Manual["ops"] || s.AskFrom["ops"] != 0 {
		t.Fatalf("the seat after the 2 holders set their departments: %+v", s)
	}

	// The world asks 1 question of each department.
	answers := make(chan string, 2)
	ask := func(dept, title string) {
		answers <- dept + "=" + reg.Ask(context.Background(), Decision{Carrier: "UA", Department: dept, Title: title,
			Options: []Option{{Key: "yes"}, {Key: "no"}}, Default: "no"})
	}
	go ask("pricing", "a rival cut a fare")
	go ask("ops", "UA1 will leave 95 minutes late")
	open := waitOpen(t, reg, "UA", 2)
	id := map[string]string{}
	for _, d := range open {
		id[d.Department] = d.ID
	}
	mine := func(token string) []string {
		req := httptest.NewRequest("GET", "/carrier/UA/inbox?mine=1", nil)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var list []Decision
		json.Unmarshal(rec.Body.Bytes(), &list) //nolint:errcheck
		var depts []string
		for _, d := range list {
			depts = append(depts, d.Department)
		}
		return depts
	}
	if got := mine(riley); !reflect.DeepEqual(got, []string{"pricing"}) {
		t.Errorf("Riley's inbox has the decisions of %v, want pricing alone", got)
	}
	if got := mine(avery); !reflect.DeepEqual(got, []string{"ops"}) {
		t.Errorf("Avery's inbox has the decisions of %v, want ops alone", got)
	}
	if got := mine("not the token"); len(got) != 2 {
		t.Errorf("a stranger reads %d open decisions, want 2", len(got))
	}
	for token, want := range map[string][3]any{riley: {1.0, true, "r1"}, avery: {1.0, true, "seat"}, "": {2.0, false, nil}} {
		_, out, _ := call(t, mux, "GET", "/carrier/UA/open", token, "")
		if out["open"] != want[0] || out["mine"] != want[1] || out["role"] != want[2] {
			t.Errorf("the bar of %q is told %v, want open, mine and role %v", token, out, want)
		}
	}
	_, out, _ = call(t, mux, "GET", "/carrier/UA/open", riley, "")
	if !reflect.DeepEqual(out["departments"], []any{"pricing", "sales"}) || out["holder"] != "Riley" {
		t.Errorf("Riley's token is said to hold %v as %v", out["departments"], out["holder"])
	}
	// A decision is answered by the holder of its department.
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/decide", riley, `{"id":"`+id["ops"]+`","option":"yes"}`); code != 403 || !strings.Contains(out["error"].(string), "Avery holds ops") {
		t.Errorf("Riley answered a decision of operations control: %d %v", code, out)
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/decide", avery, `{"id":"`+id["pricing"]+`","option":"yes"}`); code != 403 || !strings.Contains(out["error"].(string), "Riley holds pricing") {
		t.Errorf("Avery answered a decision of pricing: %d %v", code, out)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/decide", "not the token", `{"id":"`+id["ops"]+`","option":"yes"}`); code != 403 {
		t.Errorf("a stranger answered a decision: %d", code)
	}
	// A stranger is refused before the world says whether a decision is open.
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/decide", "not the token", `{"id":"d999999","option":"yes"}`); code != 403 {
		t.Errorf("a stranger who names no open decision is answered %d, want 403", code)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/decide", riley, `{"id":"d999999","option":"yes"}`); code != 400 {
		t.Errorf("a holder who names no open decision is answered %d, want 400", code)
	}
	if len(reg.Inbox("UA")) != 2 {
		t.Fatal("a refused answer closed a decision")
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/decide", riley, `{"id":"`+id["pricing"]+`","option":"yes"}`); code != 200 {
		t.Fatalf("Riley's answer: %d %v", code, out)
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/decide", avery, `{"id":"`+id["ops"]+`","option":"yes"}`); code != 200 {
		t.Fatalf("Avery's answer: %d %v", code, out)
	}
	got := map[string]bool{<-answers: true, <-answers: true}
	if !got["pricing=yes"] || !got["ops=yes"] {
		t.Errorf("the world heard %v, want yes for each", got)
	}
	// Each answer counts for the seat, and Riley's for the role too.
	for wait := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if s, _ := reg.Seat("UA"); s.Answered == 2 && len(s.Roles) == 1 && s.Roles[0].Answered == 1 && s.Defaulted == 0 {
			break
		} else if time.Now().After(wait) {
			t.Fatalf("the counts after 2 answers: seat %d answered, role %+v", s.Answered, s.Roles)
		}
	}
	// A note is any holder's, and the tape says whose a role's is.
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/note", riley, `{"text":"the rival is weak: I hold my fares"}`); code != 200 {
		t.Errorf("Riley's note: %d", code)
	}
	tape := reg.Tape("UA")
	if last := tape[len(tape)-1]; last.Kind != "agent" || !reflect.DeepEqual(last.Data, map[string]string{"holder": "Riley", "role": "r1"}) {
		t.Errorf("the note on the tape: %+v", last)
	}

	// The seats are saved with each role's token, and a restart keeps them.
	again := New(time.Minute)
	again.Restore(reg.Snapshot())
	if who, err := again.May("UA", riley, "pricing"); err != nil || who.Holder != "Riley" || who.Role != "r1" || who.Kind != Model {
		t.Errorf("after a restart Riley's token holds pricing as %+v: %v", who, err)
	}
	if _, err := again.May("UA", riley, "ops"); !Refused(err) {
		t.Errorf("after a restart Riley's token holds ops: %v", err)
	}

	// Avery takes sales back: Riley has pricing alone.
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/roles/back", riley, `{"role":"r1"}`); code != 403 {
		t.Errorf("the holder of a role took a role back: %d", code)
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/roles/back", avery, `{"role":"r1","departments":["ops"]}`); code != 400 || !strings.Contains(out["error"].(string), "does not hold ops: it holds pricing, sales") {
		t.Errorf("a department that the role does not hold was taken back: %d %v", code, out)
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/roles/back", avery, `{"role":"r9"}`); code != 400 {
		t.Errorf("a role that is not there was taken back: %d %v", code, out)
	}
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/roles/back", avery, `{"role":"r1","departments":["sales"]}`); code != 200 {
		t.Fatalf("take back: %d %v", code, out)
	}
	if s, _ := reg.Seat("UA"); len(s.Roles) != 1 || !reflect.DeepEqual(s.Roles[0].Departments, []string{"pricing"}) || !reflect.DeepEqual(s.Holds, map[string]string{"pricing": "Riley"}) {
		t.Errorf("the seat after sales was taken back: %+v", s)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/act", riley, `{"kind":"channel","choice":"webonly","count":0}`); code != 403 {
		t.Errorf("Riley used a lever of sales after it was taken back: %d", code)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/act", avery, `{"kind":"channel","choice":"webonly","count":0}`); code != 200 {
		t.Errorf("Avery used a lever of sales after taking it back: %d", code)
	}

	// Riley gives the role back. The seat stays held, and the token is dead.
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/release", riley, ""); code != 200 || out["ok"] != "the role is given back" {
		t.Fatalf("Riley's release: %d %v", code, out)
	}
	if s, held := reg.Seat("UA"); !held || len(s.Roles) != 0 || s.Holds != nil || s.Holder != "Avery" {
		t.Errorf("the seat after the role was given back: held %v %+v", held, s)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/act", riley, `{"kind":"fares","multiplier":0.8}`); code != 403 {
		t.Errorf("the token of a role that ended used a lever: %d", code)
	}
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/act", avery, `{"kind":"fares","multiplier":1}`); code != 200 {
		t.Errorf("Avery used a lever of pricing after the role ended: %d", code)
	}
	// The next role has the next id, and it ends when the seat is released.
	_, out, _ = call(t, mux, "POST", "/carrier/UA/roles", avery, `{"holder":"Sam","departments":["crew"]}`)
	sam, _ := out["token"].(string)
	if id := out["role"].(map[string]any)["id"]; id != "r2" || out["role"].(map[string]any)["kind"] != "person" {
		t.Errorf("the second role: %v", out["role"])
	}
	// Whole role taken back with no department named.
	if code, _, _ := call(t, mux, "POST", "/carrier/UA/roles/back", avery, `{"role":"r2"}`); code != 200 {
		t.Errorf("the whole role was not taken back: %d", code)
	}
	if _, _, ok := reg.Holder("UA", sam); ok {
		t.Error("the token of a role that was taken back still holds a part of the seat")
	}
	_, out, _ = call(t, mux, "POST", "/carrier/UA/roles", avery, `{"holder":"Sam","departments":["crew"]}`)
	sam, _ = out["token"].(string)
	if code, out, _ := call(t, mux, "POST", "/carrier/UA/release", avery, ""); code != 200 || out["ok"] != "released" {
		t.Fatalf("Avery's release: %d %v", code, out)
	}
	if _, held := reg.Seat("UA"); held {
		t.Error("the seat is held after its holder released it")
	}
	if _, _, ok := reg.Holder("UA", sam); ok {
		t.Error("a role outlived its seat")
	}
	var seatLines []string
	for _, e := range reg.Tape("UA") {
		if e.Kind == "seat" {
			seatLines = append(seatLines, e.Text)
		}
	}
	want := []string{
		"Avery took the seat",
		"Avery gave pricing, sales to Riley, a model (opus), as role r1",
		"Avery took sales back from Riley",
		"Riley gave pricing back to Avery: role r1 has ended",
		"Avery gave crew to Sam, as role r2",
		"Avery took crew back from Sam: role r2 has ended",
		"Avery gave crew to Sam, as role r3",
		"Avery released the seat; autopilot resumes",
	}
	if !reflect.DeepEqual(seatLines, want) {
		t.Errorf("the tape's lines of the seat:\n%s\nwant\n%s", strings.Join(seatLines, "\n"), strings.Join(want, "\n"))
	}
}

// A saved role with no token, or with no department, is not put back. No
// token matches it, and it would keep its departments from the seat's
// holder for as long as the seat is held.
func TestARestoredRoleNeedsItsToken(t *testing.T) {
	reg := New(time.Minute)
	reg.Restore([]SeatState{{Carrier: "UA", Holder: "Avery", Token: "the seat's token", Roles: []RoleState{
		{ID: "r1", Holder: "Riley", Departments: []string{"pricing"}},
		{ID: "r2", Holder: "Sam", Token: "sam's token"},
		{ID: "r3", Holder: "Kim", Token: "kim's token", Departments: []string{"crew"}},
	}}})
	s, held := reg.Seat("UA")
	if !held || len(s.Roles) != 1 || s.Roles[0].ID != "r3" || !reflect.DeepEqual(s.Holds, map[string]string{"crew": "Kim"}) {
		t.Fatalf("the seat that was put back: held %v, roles %+v, holds %v; want the role r3 alone", held, s.Roles, s.Holds)
	}
	if _, err := reg.May("UA", "the seat's token", "pricing"); err != nil {
		t.Errorf("the seat's holder does not hold pricing, which a role with no token had: %v", err)
	}
	if _, err := reg.May("UA", "kim's token", "crew"); err != nil {
		t.Errorf("the role that was put back does not hold its department: %v", err)
	}
}

// The airline's page shows who holds each department, and has the forms
// of a seat that is shared: the seat's holder gives a role and takes it
// back, and the holder of a role enters its token. The page asks the
// world what its token holds, and enables the controls of those
// departments only.
func TestTheAirlinesPageHasTheRoles(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	_, _, ops := call(t, mux, "GET", "/ops/UA", "", "")
	for _, want := range []string{
		`id='givebtn'`, `post("/carrier/"+CODE+"/roles",{holder,kind,model:`, `post("/carrier/"+CODE+"/roles/back",{role:b.dataset.role})`,
		`id='roletok'`, `class='heldby'`, `me=await fetch("/carrier/"+CODE+"/open",{headers:{"X-Seat-Token":token}})`,
		`b.disabled=!can;`, `(has(d.department)?"":"disabled title='the holder of "`, `const mine=has("ops");`,
	} {
		if !strings.Contains(ops, want) {
			t.Errorf("the airline's page lacks %q", want)
		}
	}
	_, _, lobby := call(t, mux, "GET", "/ops/", "", "")
	if want := `(roles.length===1?" role":" roles")`; !strings.Contains(lobby, want) {
		t.Errorf("the lobby does not count a seat's roles: it lacks %q", want)
	}
	_, _, rm := call(t, mux, "GET", "/rm/UA", "", "")
	if want := `mine=!!(o.mine&&(o.departments||[]).includes("pricing"))`; !strings.Contains(rm, want) {
		t.Errorf("the revenue management desk does not ask who holds pricing: it lacks %q", want)
	}
}
