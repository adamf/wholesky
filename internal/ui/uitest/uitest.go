// Package uitest is the check that each package with a page gives its
// page in a test: the page's script writes no HTML from a value that is
// not escaped, the markup has no script in an attribute, and the page is
// served with the headers of a page.
package uitest

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/pageguard"
	"github.com/adamf/wholesky/internal/ui"
)

// Options are what the guard takes on trust in a page of the world: the
// shared helper ui.SafeJS, whose esc gives text and whose weblink gives
// an address.
func Options() pageguard.Options {
	return pageguard.Options{Trusted: []string{ui.SafeJS}, Escape: []string{"esc"}, Address: []string{"weblink"}}
}

// Guard fails the test for each place where the page can make markup or
// script from data.
func Guard(t *testing.T, name, page string) {
	t.Helper()
	if !strings.Contains(page, "<script") {
		t.Errorf("%s has no script: the guard does not read the page", name)
		return
	}
	if f := pageguard.CheckPage(page, Options()); len(f) > 0 {
		t.Errorf("%s can make markup from data in %d places:%s", name, len(f), pageguard.Describe(f))
	}
}

var (
	scriptTag = regexp.MustCompile(`<(script|style)\b([^>]*)>`)
	nonceIn   = regexp.MustCompile(`'nonce-([A-Za-z0-9+/_=-]{16,})'`)
)

// Served gets a page from a handler, checks its headers, and gives the
// page. The policy names a nonce, has no unsafe-inline for scripts, and
// each script and style element of the page has the nonce.
func Served(t *testing.T, h http.Handler, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: %d", path, rec.Code)
	}
	Headers(t, path, rec.Header(), rec.Body.String())
	return rec.Body.String()
}

// Headers checks the headers of a page and the nonces of its elements.
func Headers(t *testing.T, name string, h http.Header, page string) {
	t.Helper()
	if got := h.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("%s: X-Content-Type-Options is %q", name, got)
	}
	if got := h.Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("%s: Referrer-Policy is %q", name, got)
	}
	if got := h.Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Errorf("%s: Content-Type is %q", name, got)
	}
	csp := h.Get("Content-Security-Policy")
	m := nonceIn.FindStringSubmatch(csp)
	if m == nil {
		t.Fatalf("%s: the policy names no nonce: %q", name, csp)
	}
	var script string
	for _, d := range strings.Split(csp, ";") {
		if d = strings.TrimSpace(d); strings.HasPrefix(d, "script-src ") {
			script = d
		}
	}
	if script != "script-src 'nonce-"+m[1]+"'" {
		t.Errorf("%s: the policy for scripts is %q: it must name the nonce and nothing more", name, script)
	}
	for _, want := range []string{"default-src 'self'", "object-src 'none'", "base-uri 'none'", "frame-ancestors 'none'", "connect-src 'self'"} {
		if !strings.Contains(csp, want) {
			t.Errorf("%s: the policy lacks %s: %q", name, want, csp)
		}
	}
	n := 0
	for _, tag := range scriptTag.FindAllStringSubmatch(page, -1) {
		n++
		if !strings.Contains(tag[2], `nonce="`+m[1]+`"`) {
			t.Errorf("%s: a %s element has not the nonce of the answer: %s", name, tag[1], tag[0])
		}
	}
	if n < 2 {
		t.Errorf("%s: found %d script and style elements: the check does not read the page", name, n)
	}
}
