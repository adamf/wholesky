package main

import (
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

// The tools over HTTP have no key, and they are at a loopback address. A
// browser on that machine reaches the address for each page that it
// shows. The tools refuse a request that a page made: one with Origin,
// one that the browser marks as from another site, and one whose Host is
// a name, which is the mark of a page whose name was pointed at this
// address to read the answers. A shell and a program send none of these.
//
// Before, a page of any site posted to /call/act and the seat acted.
func TestTheToolsTakeNoRequestFromAWebPage(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := &seat{world: "http://127.0.0.1:9", client: &http.Client{Timeout: time.Second}}
	at := make(chan net.Addr, 1)
	go serveHTTP(ctx, s, "127.0.0.1:0", func(a net.Addr) { at <- a }) //nolint:errcheck
	var addr string
	select {
	case a := <-at:
		addr = a.String()
	case <-time.After(10 * time.Second):
		t.Fatal("the tools over HTTP did not start in 10 seconds")
	}
	_, port, _ := net.SplitHostPort(addr)
	do := func(method, path, host string, headers map[string]string) int {
		t.Helper()
		req, _ := http.NewRequest(method, "http://"+addr+path, strings.NewReader("{}"))
		if host != "" {
			req.Host = host
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	for name, tc := range map[string]struct {
		method, path, host string
		headers            map[string]string
	}{
		"a post of a page of another site":       {"POST", "/call/release", "", map[string]string{"Origin": "https://a.example", "Content-Type": "text/plain"}},
		"a post that the browser marks":          {"POST", "/call/release", "", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		"a post of a page of the same site":      {"POST", "/call/release", "", map[string]string{"Sec-Fetch-Site": "same-site"}},
		"an image of a page of another site":     {"GET", "/export/DL/flights.csv", "", map[string]string{"Sec-Fetch-Site": "cross-site"}},
		"a page whose name is at this address":   {"GET", "/tools", "a.example:" + port, nil},
		"a post of a page whose name is at this": {"POST", "/call/give_role", "a.example:" + port, map[string]string{"Origin": "http://a.example:" + port}},
		"a name with no port":                    {"GET", "/tools", "a.example", nil},
	} {
		if got := do(tc.method, tc.path, tc.host, tc.headers); got != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", name, got)
		}
	}
	for name, tc := range map[string]struct {
		method, path, host string
		headers            map[string]string
	}{
		"a program at the address":        {"GET", "/tools", "", nil},
		"a program at localhost":          {"GET", "/tools", "localhost:" + port, nil},
		"a program at the IPv6 loopback":  {"GET", "/tools", "[::1]:" + port, nil},
		"a person who opens the address":  {"GET", "/tools", "", map[string]string{"Sec-Fetch-Site": "none"}},
		"a shell that posts with curl -d": {"POST", "/call/no_such_tool", "", map[string]string{"Content-Type": "application/x-www-form-urlencoded"}},
	} {
		if got := do(tc.method, tc.path, tc.host, tc.headers); got == http.StatusForbidden {
			t.Errorf("%s was refused", name)
		}
	}
}
