package sim

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/api"
	"github.com/adamf/wholesky/internal/ui"
	"github.com/adamf/wholesky/internal/ui/uitest"
	"github.com/adamf/wholesky/internal/world"
)

// Each page and each answer of a running world has its headers, through
// the world's own server. A seat is held by a holder whose name is
// markup, with a role and a note of markup. Each of the 13 pages has a
// policy with a new nonce and no other source of script, each script and
// style element of the page has the nonce, the scripts that the world
// adds to a console's page have it too, and the guard finds no place in
// a page that writes HTML from a value. Each of the 8 answers of data
// has the policy that runs nothing, and its bytes have no angle bracket.
// A stranger's world whose carrier has a designator of markup is
// refused, and the name of a run is cut and has no control character.
func TestEachPageAndAnswerOfTheWorldHasItsHeaders(t *testing.T) {
	// With an address for its console the switch has the server that a
	// running world has: jetway's handler, with the world's routes in it.
	s := bootWorld(t, Options{Console: "127.0.0.1:0"})
	var code string
	for c := range s.Tenants {
		if code == "" || c < code {
			code = c
		}
	}
	if code == "" {
		t.Skip("no tenants in the small world")
	}
	const mark = "<img src=x onerror=a()>'\""
	_, token, err := s.Airline.TakeAs(code, "holder"+mark, "model", "model"+mark)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Airline.Give(code, token, "role"+mark, "person", "", []string{"ops"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.Note(code, token, "note"+mark); err != nil {
		t.Fatal(err)
	}
	h := s.Switch.API.Handler()
	for _, p := range []string{"/", "/ops/", "/ops/" + code, "/rm/" + code, "/noc/" + code, "/replay/" + code, "/audit", "/audit/" + code, "/runs", "/eye", "/fleet", "/stats"} {
		uitest.Guard(t, "GET "+p, uitest.Served(t, h, p))
	}
	// The consoles are jetway's page, with the scripts that the world
	// adds: the seat's token for the page's requests, and the way back.
	for _, p := range []string{"/node/" + code + "/", "/switch/"} {
		page := uitest.Served(t, h, p)
		if !strings.Contains(page, "<title>Jetway") || !strings.Contains(page, "wholesky") {
			t.Errorf("GET %s is not the console with the way back", p)
		}
		if n, want := strings.Count(page, "<script nonce="), map[bool]int{true: 3, false: 2}[strings.HasPrefix(p, "/node/")]; n != want {
			t.Errorf("GET %s has %d script elements with a nonce, want %d", p, n, want)
		}
	}
	answers := 0
	for _, p := range []string{"/world.json", "/carriers.json", "/carrier/" + code + "/state", "/carrier/" + code + "/tape", "/carrier/" + code + "/recording.json", "/runs.json", "/worlds.json", "/node/" + code + "/api/status"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		body := rec.Body.String()
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s: %d %.200s", p, rec.Code, body)
			continue
		}
		answers++
		for k, want := range map[string]string{"X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer", "Content-Security-Policy": api.AnswerPolicy, "Content-Type": "application/json"} {
			if got := rec.Header().Get(k); got != want {
				t.Errorf("GET %s has %s %q, want %q", p, k, got, want)
			}
		}
		if strings.ContainsAny(body, "<>") {
			t.Errorf("GET %s has an angle bracket in its bytes", p)
		}
	}
	if answers != 8 {
		t.Errorf("%d answers were read, want 8", answers)
	}
	// The holder's markup is in the lobby's data, as text.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/carriers.json", nil))
	if !strings.Contains(rec.Body.String(), "holder\\u003cimg") {
		// The lobby is built in the background: the world's own page of the seats has it at once.
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/world.json", nil))
		if !strings.Contains(rec.Body.String(), "holder\\u003cimg") {
			t.Errorf("no answer has the holder's name: the test does not read the data")
		}
	}
	if ui.AnswerPolicy != api.AnswerPolicy {
		t.Errorf("the 2 servers have 2 policies for an answer that is not a page: %q and %q", ui.AnswerPolicy, api.AnswerPolicy)
	}

	// A stranger's hello: a carrier's designator is 2 or 3 capital
	// letters and digits.
	hello := func(code, designator string) error {
		return s.vetHello(context.Background(), &worldHello{Name: "other\x00 world\n", Code: code, Token: "t",
			Carriers: []world.Carrier{{Designator: designator, Name: "Other\tAir\x07"}}})
	}
	for _, bad := range []string{"<b>", "Q", "QQQQ", "q1", "Q 1", "Q'"} {
		if err := hello("9Z", bad); err == nil {
			t.Errorf("a hello with the carrier %q was taken", bad)
		}
	}
	if err := hello("9<", "Q1"); err == nil {
		t.Error("a hello with a switch named 9< was taken")
	}
	good := &worldHello{Name: "other\x00 world\n", Code: "9Z", Token: "t", Carriers: []world.Carrier{{Designator: "Q1", Name: "Other\tAir\x07"}}}
	if err := s.vetHello(context.Background(), good); err != nil {
		t.Errorf("a hello with the carrier Q1 was refused: %v", err)
	}
	if good.Name != "other world" || good.Carriers[0].Name != "Other Air" {
		t.Errorf("the hello keeps the names %q and %q, want other world and Other Air", good.Name, good.Carriers[0].Name)
	}
	// The name of a run: 100 characters and a line end are kept as 80.
	setup := RunSetup{Name: strings.Repeat("n", 100) + "\n\x00"}
	if err := checkSetup(&setup); err != nil || setup.Name != strings.Repeat("n", 80) {
		t.Errorf("the run's name is kept as %q (%v)", setup.Name, err)
	}
}

// A core passes a page of a region on with the page's own policy. The
// page has the nonce of its answer on its script elements, and with
// another policy the browser runs none of them.
func TestTheProxyPassesAPagesPolicyOn(t *testing.T) {
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ui.WritePage(w, "<!doctype html><style>b{}</style><script>1</script>")
	}))
	defer peer.Close()
	h := ui.Secure(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !proxyPass(w, r, peer.URL) {
			t.Error("the proxy did not answer")
		}
	}))
	page := uitest.Served(t, h, "/node/ZZ/")
	if !strings.Contains(page, "<script nonce=") {
		t.Errorf("the page that the proxy passed on has no nonce: %s", page)
	}
}
