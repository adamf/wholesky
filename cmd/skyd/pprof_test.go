package main

import (
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

// The profiles of -pprof do not give the command line of the process,
// which has the link secret when it is given as -link-secret, and they
// answer no web page. Before, GET /debug/pprof/cmdline gave each
// argument to each program on the machine, and to a page whose name was
// pointed at the loopback address.
func TestTheProfilesGiveNoCommandLineAndAnswerNoPage(t *testing.T) {
	h := profiles()
	do := func(path, host string, headers map[string]string) (int, string) {
		req := httptest.NewRequest("GET", path, nil)
		req.Host = host
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		b, _ := io.ReadAll(rec.Body)
		return rec.Code, string(b)
	}
	code, body := do("/debug/pprof/cmdline", "127.0.0.1:6060", nil)
	if code != http.StatusNotFound || strings.Contains(body, os.Args[0]) {
		t.Errorf("the command line: %d %.80q, want 404 and no argument of the process", code, body)
	}
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/goroutine?debug=1", "/debug/pprof/heap?debug=1"} {
		for _, host := range []string{"127.0.0.1:6060", "localhost:6060", "[::1]:6060"} {
			if code, _ := do(path, host, nil); code != 200 {
				t.Errorf("GET %s at %s: %d, want 200", path, host, code)
			}
		}
	}
	for name, tc := range map[string]struct {
		host    string
		headers map[string]string
	}{
		"a page whose name is at this address": {"a.example:6060", nil},
		"a name with no port":                  {"a.example", nil},
		"an address that is not loopback":      {"192.0.2.7:6060", nil},
		"a page of another site":               {"127.0.0.1:6060", map[string]string{"Origin": "https://a.example"}},
		"a request that the browser marks":     {"127.0.0.1:6060", map[string]string{"Sec-Fetch-Site": "cross-site"}},
	} {
		if code, _ := do("/debug/pprof/goroutine?debug=1", tc.host, tc.headers); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, code)
		}
	}
}

// The world warns when the link secret is an argument of the process.
func TestAFlagThatWasGivenIsKnown(t *testing.T) {
	fs := flag.NewFlagSet("skyd", flag.ContinueOnError)
	fs.String("link-secret", "from the environment", "")
	fs.String("world", "", "")
	if err := fs.Parse([]string{"-world", "w.json"}); err != nil || given(fs, "link-secret") {
		t.Errorf("a secret from the environment is read as given on the command line: %v", err)
	}
	if err := fs.Parse([]string{"-link-secret", "dev"}); err != nil || !given(fs, "link-secret") {
		t.Errorf("a secret on the command line is not seen: %v", err)
	}
}
