package airline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// The operations page reflects the carrier's code into its markup, so the
// code is a designator or nothing: markup in the path is a 404, not a
// script in the page, and the page arrives with a content security policy.
func TestOpsPageReflectsOnlyADesignator(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.Routes(mux)
	for _, p := range []string{"/ops/%3Cimg%20src=x%20onerror=alert(1)%3E", "/ops/BA%22%3E%3Cscript%3E", "/ops/ABCD", "/ops/A"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s: %d, want 404", p, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "<img") || strings.Contains(rec.Body.String(), "<script>") {
			t.Errorf("GET %s reflected markup", p)
		}
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ops/ba", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `const CODE="BA"`) {
		t.Fatalf("GET /ops/ba: %d; body lacks the code", rec.Code)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "connect-src 'self'") {
		t.Fatalf("no content security policy on the page: %q", csp)
	}
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatal("pages are served without nosniff")
	}
}

// Tokens compare in constant time and an empty token never matches.
func TestTokenMatch(t *testing.T) {
	if !tokenMatch("abc", "abc") || tokenMatch("abc", "abd") || tokenMatch("", "") || tokenMatch("abc", "") {
		t.Fatal("tokenMatch is wrong")
	}
}

// A subscription's key is the caller's to choose; cancelling one leaves
// nothing behind under it.
func TestSubscribeLeavesNoEmptyTables(t *testing.T) {
	r := New(0)
	for i := 0; i < 1000; i++ {
		_, cancel := r.Subscribe("ZZ" + string(rune('A'+i%26)) + string(rune('A'+i/26%26)))
		cancel()
	}
	r.mu.Lock()
	n := len(r.subs)
	r.mu.Unlock()
	if n != 0 {
		t.Fatalf("%d empty subscription tables left behind", n)
	}
}

// The bar across each page asks how many decisions wait for a seat, and
// whether the browser's token still holds it. A page then marks an open
// decision for the person whose seat it is, and for nobody else.
func TestTheBarLearnsOfAnOpenDecision(t *testing.T) {
	// The decision of this test stays open until the test ends.
	reg := New(time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &Server{Reg: reg}
	mux := http.NewServeMux()
	s.Routes(mux)
	_, token, err := reg.Take("UA", "Riley")
	if err != nil {
		t.Fatal(err)
	}
	ask := func(tok string) (open float64, mine bool) {
		req := httptest.NewRequest(http.MethodGet, "/carrier/ua/open", nil)
		if tok != "" {
			req.Header.Set("X-Seat-Token", tok)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			Open float64 `json:"open"`
			Mine bool    `json:"mine"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("GET /carrier/ua/open: %d %s", rec.Code, rec.Body.String())
		}
		return out.Open, out.Mine
	}
	if n, mine := ask(token); n != 0 || !mine {
		t.Errorf("with no decision open the holder is told %v open, mine %v", n, mine)
	}
	post := func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/carrier/UA/departments", strings.NewReader(body))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	// The page sets a department to manual, and then the size it asks from.
	if code := post(`{"department":"ops","manual":true}`); code != http.StatusOK {
		t.Fatalf("manual: %d", code)
	}
	if code := post(`{"department":"ops","ask_from":120}`); code != http.StatusOK {
		t.Fatalf("ask_from: %d", code)
	}
	if seat, _ := reg.Seat("UA"); !seat.Manual["ops"] || seat.AskFrom["ops"] != 120 {
		t.Errorf("after the 2 requests the seat is %+v", seat)
	}
	if code := post(`{"department":"ops"}`); code != http.StatusBadRequest {
		t.Errorf("a request that says neither manual nor ask_from answered %d", code)
	}
	go reg.Ask(ctx, Decision{Carrier: "UA", Department: "ops", Title: "an aircraft has gone technical", Options: []Option{{Key: "substitute"}}})
	var n float64
	for i := 0; i < 2000 && n == 0; i++ {
		time.Sleep(5 * time.Millisecond)
		n, _ = ask(token)
	}
	if n != 1 {
		t.Errorf("with a decision open the holder is told %v open", n)
	}
	if _, mine := ask("somebody else's token"); mine {
		t.Error("a token that does not hold the seat was told that the seat is its own")
	}
	if _, mine := ask(""); mine {
		t.Error("a request with no token was told that the seat is its own")
	}
	// Every page has the bar, and the bar has the mark.
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ops/ua", nil))
	for _, want := range []string{`id="wsdec"`, `/open`, `input.af`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("the airline's page lacks %q", want)
		}
	}
}

// The revenue management desk says which legs the network programme's
// count is of: the legs that it found short of seats. Those are the
// legs with a price, because a leg with seats to spare has a price of
// nothing. The line said "760 legs with a price" for a carrier of 2,330
// legs, which read as a fault in the other 1,570.
func TestTheRevenueDeskSaysWhichLegsHaveAPrice(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rm/ua", nil))
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `const CODE="UA"`) {
		t.Fatalf("GET /rm/ua: %d", rec.Code)
	}
	if want := `a price on the "+nw.priced+" legs that it found short of seats`; !strings.Contains(body, want) {
		t.Errorf("the desk's line of the network programme lacks %q", want)
	}
	if strings.Contains(body, "legs with a price") {
		t.Error("the desk's line still says legs with a price")
	}
}

// Each of the desk's 2 trial forms has a control for the days that each
// arm learns from first. The form sends it as learn, and the line over
// the result says how many days each arm learned from.
func TestTheRevenueDesksTrialsMayLearn(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/rm/ua", nil))
	body := rec.Body.String()
	for _, want := range []string{
		// The 2 controls, with no learning as what is chosen.
		`<select id="s-learn"><option value="0" selected>no learning</option>`,
		`<select id="p-learn"><option value="0" selected>no learning</option>`,
		`<option value="30">30 days learned</option>`,
		// What the 2 buttons send.
		`b.learn=+$("#s-learn").value;`,
		`learn:+$("#p-learn").value}`,
		// What the page says while it waits, and over the result.
		`", after "+b.learn+" days that each arm learns from"`,
		`" after "+t.learn+" days that each arm learned from"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the desk's page lacks %q", want)
		}
	}
}

// The pages' scripts parse. A page is a Go string with its script in it,
// and a slip in the script leaves a page that loads and does nothing. Each
// script of the Airline tab, the operations centre, the revenue desk and
// the audit is given to node to parse. The test is skipped where node is
// not installed.
func TestThePagesScriptsParse(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	s := &Server{}
	mux := http.NewServeMux()
	s.Routes(mux)
	// A script element has the nonce of the answer since 30 December 2026.
	script := regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`)
	for _, p := range []string{"/ops/", "/ops/UA", "/noc/UA", "/rm/UA", "/replay/UA", "/audit", "/audit/UA"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: %d", p, rec.Code)
			continue
		}
		found := script.FindAllStringSubmatch(rec.Body.String(), -1)
		if len(found) == 0 {
			t.Errorf("GET %s has no script", p)
		}
		for i, m := range found {
			file := filepath.Join(t.TempDir(), fmt.Sprintf("page%d.js", i))
			if err := os.WriteFile(file, []byte(m[1]), 0o600); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command(node, "--check", file).CombinedOutput(); err != nil {
				t.Errorf("script %d of %s does not parse: %s", i, p, out)
			}
		}
	}
}

// A page puts text that a stranger gave between single quotes, as in
// title='...' for the name of a model: the page's escape function escapes
// the apostrophe. Until 25 December 2026 it did not. A person who took a
// seat as a model named x' onmouseover='... had a script in the lobby of
// each visitor, and a visitor's seat tokens are in the browser's storage.
func TestThePagesEscapeAnApostrophe(t *testing.T) {
	s := &Server{}
	mux := http.NewServeMux()
	s.Routes(mux)
	for _, p := range []string{"/ops/", "/ops/UA", "/rm/UA", "/replay/UA", "/audit", "/audit/UA"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		body := rec.Body.String()
		if !strings.Contains(body, "function esc(s)") {
			t.Errorf("GET %s has no escape function: the test does not read the page", p)
			continue
		}
		if !strings.Contains(body, `.replace(/[&<>"']/g,`) || !strings.Contains(body, `"'":"&#39;"`) {
			t.Errorf("the escape function of %s does not escape an apostrophe", p)
		}
	}
}
