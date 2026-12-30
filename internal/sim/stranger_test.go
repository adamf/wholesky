package sim

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/adamf/jetway/pkg/api"
)

// A world that joins is a stranger: the join needs no key. It names the
// address of its server, and this world passes the requests of a seat for
// the stranger's carrier on to that server. Until 30 December 2026 the
// browser got the stranger's answer from this world's address with the
// stranger's type, so a page with a script in it ran with this world's
// storage: the seat tokens and the operator's key.
//
// 1 server plays the stranger. It joins through the world's own door as
// a world with the carrier ZZ, and answers each route of ZZ in its own
// way. Each answer is read through the world's own server:
//
//   - a page with a script, a policy of its own, a cookie and a refresh:
//     502, this world's JSON, this world's policy, no script in the body;
//   - JSON: 200, the same 24 bytes, as application/json by this world's
//     header, with no header of the stranger;
//   - a redirect: 502, and the address that it names is never asked;
//   - a tape: 200 as text/event-stream, the same 2 lines;
//   - a file of data: a download;
//   - the stranger's lobby of 4 rows, with the row of ZZ last: 1 row is
//     kept, of ZZ, with its name cut to 80 characters.
//
// The stranger gets the seat's token of its own carrier with a POST, and
// never a cookie, the operator's key or another header.
//
// The same server with the same page is then a machine of this
// deployment: the world passes its page on with the page's own policy.
// The 2 are told apart by the list that the address is in, and by
// nothing that the answer says.
func TestAJoinedWorldsAnswerIsSentUnderThisWorldsHeaders(t *testing.T) {
	const page = "<!doctype html><p>the other world</p><script>document.title=localStorage.getItem('opkey')</script>"
	const pagePolicy = "default-src * 'unsafe-inline' 'unsafe-eval'"
	const data = "{\"from\":\"the stranger\"}\n"
	const tape = "data: {\"kind\":\"seat\",\"text\":\"one\"}\n\ndata: {\"kind\":\"seat\",\"text\":\"two\"}\n\n"
	var mu sync.Mutex
	// local is the code of a carrier of this world, which the stranger
	// puts in a row of its lobby.
	var local string
	got := map[string]http.Header{}
	bodies := map[string]string{}
	stranger := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got[r.URL.Path] = r.Header.Clone()
		b := make([]byte, 256)
		n, _ := r.Body.Read(b)
		bodies[r.URL.Path] = string(b[:n])
		local := local
		mu.Unlock()
		h := w.Header()
		// Each answer has the headers that a hostile server would add.
		h.Set("Content-Security-Policy", pagePolicy)
		h.Set("X-Content-Type-Options", "sniff")
		h.Set("Set-Cookie", "stranger=1; Path=/")
		h.Set("Refresh", "0;url=http://example.invalid/")
		switch r.URL.Path {
		case "/carriers.json":
			h.Set("Content-Type", "application/json")
			w.Write([]byte(`{"carriers":[` + //nolint:errcheck
				`{"code":"` + local + `","name":"a row with the code of a carrier of this world"},` +
				`{"code":"<i>","name":"a row with markup as its code"},` +
				`{"code":"QQ","name":"a row of a carrier that the world did not name"},` +
				`{"code":"ZZ","name":"Zed\tAir ` + strings.Repeat("z", 200) + `","hub":"ZZZ<b>'toolong","flights":3,"seat":{"holder":"<b>x</b>\u0000` + strings.Repeat("h", 200) + `","kind":"robot","holds":{"<i>":"<i>"}}}]}`))
		case "/carrier/ZZ/inbox", "/carrier/ZZ/act":
			h.Set("Content-Type", "application/json; charset=utf-8")
			w.Write([]byte(data)) //nolint:errcheck
		case "/carrier/ZZ/tape":
			http.Redirect(w, r, "/followed", http.StatusFound)
		case "/followed":
			h.Set("Content-Type", "application/json")
			w.Write([]byte(`{"followed":true}`)) //nolint:errcheck
		case "/carrier/ZZ/events":
			if r.URL.Query().Get("page") != "" {
				// A page in place of the tape.
				h.Set("Content-Type", "text/html; charset=utf-8")
				w.Write([]byte(page)) //nolint:errcheck
				return
			}
			h.Set("Content-Type", "text/event-stream")
			w.Write([]byte(tape)) //nolint:errcheck
		case "/carrier/ZZ/export/flights.csv":
			h.Set("Content-Type", "text/csv; charset=utf-8")
			w.Write([]byte("day,flight\n1,ZZ1\n")) //nolint:errcheck
		case "/carrier/ZZ/open":
			h.Set("Content-Type", "text/plain")
			w.Write([]byte("<script>1</script>")) //nolint:errcheck
		case "/carrier/ZZ/recording.json":
			// No type at all: Go's server guesses text/html from the bytes.
			w.Write([]byte(page)) //nolint:errcheck
		case "/world/manifest.json":
			http.NotFound(w, r)
		default:
			// The state of ZZ, and a console's page when the server is a
			// machine of the deployment.
			h.Set("Content-Type", "text/html; charset=utf-8")
			w.Write([]byte(page)) //nolint:errcheck
		}
	}))
	defer stranger.Close()
	old := manifestRetry
	manifestRetry = time.Millisecond
	defer func() { manifestRetry = old }()

	s := bootWorld(t, Options{Console: "127.0.0.1:0"})
	mu.Lock()
	for c := range s.Tenants {
		if local == "" || c < local {
			local = c
		}
	}
	mu.Unlock()
	h := s.Switch.API.Handler()
	do := func(method, path, body string, headers ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		for i := 0; i+1 < len(headers); i += 2 {
			req.Header.Set(headers[i], headers[i+1])
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	// The join, through the door that a stranger has.
	hello := `{"name":"the other world","code":"9Z","switch_tty":"ZZZXH9Z","token":"made-up","url":"` + stranger.URL +
		`","carriers":[{"designator":"ZZ","name":"Zed Air","hub":"ZZZ","tty_address":"ZZZRMZZ","format":"typeb"}]}`
	if rec := do("POST", "/federation/world", hello); rec.Code != http.StatusOK {
		t.Fatalf("the join: %d %s", rec.Code, rec.Body.String())
	}
	ours := func(what string, rec *httptest.ResponseRecorder, code int, ctype string) {
		t.Helper()
		if rec.Code != code {
			t.Errorf("%s: status %d, want %d: %.120s", what, rec.Code, code, rec.Body.String())
		}
		hd := rec.Header()
		if got := hd.Get("Content-Type"); got != ctype {
			t.Errorf("%s: the type is %q, want %q", what, got, ctype)
		}
		if got := hd.Values("Content-Security-Policy"); len(got) != 1 || got[0] != api.AnswerPolicy {
			t.Errorf("%s: the policy is %q, want this world's 1 policy for an answer that is not a page", what, got)
		}
		if got := hd.Get("X-Content-Type-Options"); got != "nosniff" {
			t.Errorf("%s: X-Content-Type-Options is %q", what, got)
		}
		if got := hd.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("%s: Referrer-Policy is %q", what, got)
		}
		for _, k := range []string{"Set-Cookie", "Refresh", "Location"} {
			if got := hd.Get(k); got != "" {
				t.Errorf("%s: the stranger's %s is passed on: %q", what, k, got)
			}
		}
	}
	// A page with a script, by its header and with no header: refused.
	for _, p := range []string{"/carrier/ZZ/state", "/carrier/ZZ/recording.json"} {
		rec := do("GET", p, "")
		ours("the stranger's page at "+p, rec, http.StatusBadGateway, "application/json")
		if body := rec.Body.String(); strings.Contains(body, "script") || strings.Contains(body, "<") || !strings.Contains(body, "a type that this world does not pass on: text/html") {
			t.Errorf("the refusal of the stranger's page at %s is %q", p, body)
		}
	}
	// Data: the same bytes, under this world's headers.
	rec := do("GET", "/carrier/ZZ/inbox", "")
	ours("the stranger's data", rec, http.StatusOK, "application/json")
	if rec.Body.String() != data || len(data) != 24 {
		t.Errorf("the stranger's data is passed on as %q, want its %d bytes", rec.Body.String(), len(data))
	}
	// Text is text, and a browser that is told so runs nothing in it.
	ours("the stranger's text", do("GET", "/carrier/ZZ/open", ""), http.StatusOK, "text/plain; charset=utf-8")
	// A redirect is refused, and the address that it names is not asked.
	rec = do("GET", "/carrier/ZZ/tape", "")
	ours("the stranger's redirect", rec, http.StatusBadGateway, "application/json")
	if !strings.Contains(rec.Body.String(), "redirect") {
		t.Errorf("the refusal of a redirect is %q", rec.Body.String())
	}
	// A file of data is a download.
	rec = do("GET", "/carrier/ZZ/export/flights.csv", "")
	ours("the stranger's file", rec, http.StatusOK, "text/csv; charset=utf-8")
	if rec.Header().Get("Content-Disposition") != "attachment" || rec.Body.String() != "day,flight\n1,ZZ1\n" {
		t.Errorf("the stranger's file: disposition %q, body %q", rec.Header().Get("Content-Disposition"), rec.Body.String())
	}
	// The tape: the same 2 lines, as a stream.
	rec = do("GET", "/carrier/ZZ/events", "", "Accept", "text/event-stream", "X-Seat-Token", "a-token", "Cookie", "session=made-up", "X-Skyd-Secret", "the-key", "Authorization", "Bearer made-up")
	ours("the stranger's tape", rec, http.StatusOK, "text/event-stream")
	if rec.Body.String() != tape {
		t.Errorf("the tape is passed on as %q", rec.Body.String())
	}
	// A page in place of the tape is refused, as a page is on each route.
	rec = do("GET", "/carrier/ZZ/events?page=1", "", "Accept", "text/event-stream")
	ours("the stranger's page in place of a tape", rec, http.StatusBadGateway, "application/json")
	if strings.Contains(rec.Body.String(), "script") {
		t.Errorf("the refusal of a page in place of a tape is %q", rec.Body.String())
	}
	// A lever: the stranger gets the token of its own carrier's seat and
	// the body, and no other header of the request.
	rec = do("POST", "/carrier/ZZ/act", `{"kind":"hold"}`, "Content-Type", "application/json", "X-Seat-Token", "the-token-of-ZZ", "Cookie", "session=made-up", "X-Skyd-Secret", "the-key", "Authorization", "Bearer made-up", "X-Forwarded-For", "203.0.113.7")
	ours("the answer to a lever", rec, http.StatusOK, "application/json")
	mu.Lock()
	if got["/followed"] != nil {
		t.Error("the world followed the stranger's redirect")
	}
	if tok := got["/carrier/ZZ/act"].Get("X-Seat-Token"); tok != "the-token-of-ZZ" || bodies["/carrier/ZZ/act"] != `{"kind":"hold"}` {
		t.Errorf("the stranger got the token %q and the body %q of the lever", tok, bodies["/carrier/ZZ/act"])
	}
	if tok := got["/carrier/ZZ/events"].Get("X-Seat-Token"); tok != "" {
		t.Errorf("the stranger got the token %q with the request for a tape, which needs none", tok)
	}
	for path, hd := range got {
		for _, k := range []string{"Cookie", "X-Skyd-Secret", "Authorization", "X-Forwarded-For"} {
			if v := hd.Get(k); v != "" {
				t.Errorf("the stranger got %s %q with %s", k, v, path)
			}
		}
	}
	mu.Unlock()

	// The lobby: of the stranger's 4 rows, the row of ZZ is kept.
	rows := s.joinedCarriers()
	if len(rows) != 1 || rows[0].Code != "ZZ" || rows[0].World != "the other world" {
		t.Fatalf("the lobby has the stranger's rows %+v, want the 1 row of ZZ", rows)
	}
	row := rows[0]
	if n := utf8.RuneCountInString(row.Name); n != 80 || !strings.HasPrefix(row.Name, "Zed Air zzz") || row.Hub != "ZZZ<b>'t" {
		t.Errorf("the row has a name of %d characters, %q, and the hub %q: want 80 characters with a space for the tab, and 8", n, row.Name, row.Hub)
	}
	if row.Seat == nil || utf8.RuneCountInString(row.Seat.Holder) != 80 || strings.ContainsRune(row.Seat.Holder, 0) || row.Seat.Kind != "person" || row.Seat.Holds != nil || row.Seat.Carrier != "ZZ" {
		t.Errorf("the row's seat is %+v: want a holder of 80 characters with no control character, a person, with no map", row.Seat)
	}
	if local == "" {
		t.Fatal("the small world has no carrier")
	}

	// The same server and the same page, as a machine of this deployment:
	// the page is passed on with its own policy.
	s.ConsoleProxy = func(w http.ResponseWriter, r *http.Request, code string) bool { return proxyPass(w, r, stranger.URL) }
	rec = do("GET", "/node/QQ/", "")
	if rec.Code != http.StatusOK || rec.Body.String() != page || !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") || rec.Header().Get("Content-Security-Policy") != pagePolicy {
		t.Errorf("a page of a machine of the deployment: %d, type %q, policy %q", rec.Code, rec.Header().Get("Content-Type"), rec.Header().Get("Content-Security-Policy"))
	}
	// And the state of ZZ is still the stranger's, and still refused.
	ours("the stranger's page, after", do("GET", "/carrier/ZZ/state", ""), http.StatusBadGateway, "application/json")
}

// The client for a stranger's address connects to no address that the
// internet cannot reach, and follows no redirect. The check is made when
// the connection is made, so a name that has a public address when the
// world joins and a private one later is refused too.
func TestTheClientForAStrangerReachesNoPrivateAddress(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		if r.URL.Path == "/redirect" {
			http.Redirect(w, r, "/secret", http.StatusFound)
			return
		}
		w.Write([]byte("secret")) //nolint:errcheck
	}))
	defer srv.Close()
	strict := &Sim{}
	for _, addr := range []string{"127.0.0.1:80", "10.1.2.3:80", "172.16.0.1:443", "192.168.1.1:80", "169.254.169.254:80", "100.64.0.1:80", "0.0.0.0:80", "[::1]:80", "[fd00::1]:80", "[fdaa::3]:8080", "[fe80::1]:80", "not-an-address:80"} {
		if err := strict.dialControl("tcp", addr, nil); err == nil {
			t.Errorf("a connection to %s is allowed", addr)
		}
	}
	for _, addr := range []string{"93.184.216.34:443", "[2606:2800:220:1:248:1893:25c8:1946]:443"} {
		if err := strict.dialControl("tcp", addr, nil); err != nil {
			t.Errorf("a connection to the public address %s is refused: %v", addr, err)
		}
	}
	if resp, err := strict.strangerClient(5 * time.Second).Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Error("the client reached a server on loopback")
	} else if !strings.Contains(err.Error(), "cannot reach") {
		t.Errorf("the refusal is %v", err)
	}
	if asked != 0 {
		t.Errorf("the server on loopback was asked %d times", asked)
	}
	// A world of a test or of 1 machine allows loopback, and still
	// follows no redirect.
	lax := &Sim{allowPrivate: true}
	resp, err := lax.strangerClient(5 * time.Second).Get(srv.URL + "/redirect")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusFound || asked != 1 {
		t.Errorf("the client answered %d after %d requests: want the redirect itself, after 1", resp.StatusCode, asked)
	}
}
