package sim

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The limits of 1 act per address count the address of the connection.
// A header that names another address is the word of whoever sent the
// request. The world reads it only from a proxy of its own deployment,
// which connects from an address that the internet cannot reach.
//
// Before, each request named its own address in Fly-Client-IP or in
// X-Forwarded-For, and a stranger with a new value in each request had
// no limit: on the weather, on the events of a day, and on the joins.
func TestAStrangerDoesNotNameItsOwnAddress(t *testing.T) {
	req := func(remote string, headers map[string]string) *http.Request {
		r := httptest.NewRequest("POST", "/eye/chaos", nil)
		r.RemoteAddr = remote
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		return r
	}
	for _, tc := range []struct {
		name, remote string
		headers      map[string]string
		want         string
	}{
		{"a stranger with no header", "203.0.113.7:5000", nil, "203.0.113.7"},
		{"a stranger who names an address for Fly", "203.0.113.7:5000", map[string]string{"Fly-Client-IP": "1.2.3.4"}, "203.0.113.7"},
		{"a stranger who names a forwarded address", "203.0.113.7:5000", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "203.0.113.7"},
		{"a stranger on IPv6 who names both", "[2001:db8::7]:5000", map[string]string{"Fly-Client-IP": "1.2.3.4", "X-Forwarded-For": "5.6.7.8"}, "2001:db8::7"},
		{"the proxy of Fly, from its private network", "[fdaa:0:1::3]:41000", map[string]string{"Fly-Client-IP": "198.51.100.9", "X-Forwarded-For": "6.6.6.6, 198.51.100.9"}, "198.51.100.9"},
		{"a proxy that adds to the list that the client sent", "10.0.0.5:41000", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.9"}, "198.51.100.9"},
		{"a proxy with 1 address in the list", "10.0.0.5:41000", map[string]string{"X-Forwarded-For": "198.51.100.9"}, "198.51.100.9"},
		{"a proxy on this machine with no header", "127.0.0.1:41000", nil, "127.0.0.1"},
	} {
		if got := clientIP(req(tc.remote, tc.headers)); got != tc.want {
			t.Errorf("%s: the address is %q, want %q", tc.name, got, tc.want)
		}
	}
	// 3 requests of 1 stranger with 3 names are 1 address to the limit.
	l := newIPLimiter(30*time.Second, 16)
	allowed := 0
	for _, name := range []string{"1.1.1.1", "2.2.2.2", "3.3.3.3"} {
		if l.allow(clientIP(req("203.0.113.7:5000", map[string]string{"Fly-Client-IP": name, "X-Forwarded-For": name}))) {
			allowed++
		}
	}
	if allowed != 1 {
		t.Errorf("the limit allowed %d of 3 acts of 1 address in 30 s, want 1", allowed)
	}
}
