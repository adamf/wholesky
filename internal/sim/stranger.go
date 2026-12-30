package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"syscall"
	"time"

	"github.com/adamf/wholesky/internal/airline"
)

// A joined world is a stranger. POST /federation/world needs no key, and
// the world that joins names the address of its own server. This world
// then asks that server for 3 things: its schedule when it joins, the
// rows of its lobby every 10 seconds, and each request of a seat for a
// carrier that the other world runs, which this world passes on.
//
// The answer of a stranger decides nothing about how a browser reads it.
// The browser gets the answer from this world's address, and a page or a
// script in it would have this world's storage, with the seat tokens and
// the operator's key. So this world sends the stranger's bytes under its
// own headers: the type is this world's word for 1 of 4 types of data,
// and the policy, nosniff and the referrer rule are this world's own.
// An answer of another type is refused with 502. No header of the answer
// is passed on.
//
// A machine of this deployment is not a stranger. A region registers
// with the link secret, and the core passes its pages on with their own
// policy (proxyPass). Which of the 2 an answer is treated as is decided
// before the request is made, by where the address came from: the list
// of joined worlds, or the list of registered machines. Nothing in an
// answer moves it from 1 list to the other.

// worldTypes are the types of an answer of a joined world that this
// world passes on, with the header that this world sends for each. A
// browser runs no script from any of them. A file of data is sent as a
// download.
var worldTypes = map[string]string{
	"application/json":     "application/json",
	"application/x-ndjson": "application/x-ndjson",
	"text/csv":             "text/csv; charset=utf-8",
	"text/plain":           "text/plain; charset=utf-8",
}

// worldRefused is this world's own answer in place of an answer of a
// joined world that it does not pass on.
func worldRefused(w http.ResponseWriter, reason string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadGateway)
	json.NewEncoder(w).Encode(map[string]string{"error": reason}) //nolint:errcheck
}

// dialControl refuses a connection to an address that the internet
// cannot reach, unless the world was started with -allow-private-peers.
// It runs when the connection is made, after the name is resolved. The
// check of a stranger's URL when it is given (checkedURL) resolves the
// name 1 time, and the name can have another address later.
func (s *Sim) dialControl(_, address string, _ syscall.RawConn) error {
	if s.allowPrivate {
		return nil
	}
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return err
	}
	if privateIP(net.ParseIP(host)) {
		return fmt.Errorf("%s is an address that the internet cannot reach", host)
	}
	return nil
}

// strangerClient is the client for each request that this world's server
// makes to an address that a stranger gave: a joined world, or the node
// of a player. It follows no redirect, it connects to no private
// address, and it uses no proxy of the environment, because a proxy
// would make the connection in its place. A timeout of 0 is for a
// stream, which ends with the request.
func (s *Sim) strangerClient(timeout time.Duration) *http.Client {
	s.strangerOnce.Do(func() {
		s.strangerTransport = &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second, Control: s.dialControl}).DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 60 * time.Second,
			MaxIdleConns:          32,
			IdleConnTimeout:       60 * time.Second,
			ForceAttemptHTTP2:     true,
		}
	})
	return &http.Client{Timeout: timeout, CheckRedirect: noRedirects, Transport: s.strangerTransport}
}

// proxyWorld passes 1 request of a seat on to the joined world that runs
// the carrier, and sends the answer under this world's own headers.
//
// The other world gets the method, the path, the query, the body of a
// POST, the type of the body, and X-Seat-Token. The token is the other
// world's own: a seat of its carrier is taken through this same route,
// and the other world makes the token. It gets no cookie, no operator's
// key and no other header of the request.
func (s *Sim) proxyWorld(w http.ResponseWriter, r *http.Request, base string) bool {
	url := base + r.URL.Path
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	stream := r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/events")
	var body io.Reader
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, url, body)
	if err != nil {
		return false
	}
	timeout := 30 * time.Second
	if stream {
		// A tape needs no token, and it stays open as long as the
		// reader does.
		req.Header.Set("Accept", "text/event-stream")
		timeout = 0
	} else {
		req.Header.Set("Accept", "application/json")
		for _, h := range []string{"Content-Type", "X-Seat-Token"} {
			if v := r.Header.Get(h); v != "" {
				req.Header.Set(h, v)
			}
		}
	}
	resp, err := s.strangerClient(timeout).Do(req)
	if err != nil {
		worldRefused(w, "the world that runs this carrier did not answer")
		return true
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		worldRefused(w, "the world that runs this carrier answered with a redirect, and this world follows none")
		return true
	}
	kind, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if stream {
		if resp.StatusCode != http.StatusOK || kind != "text/event-stream" {
			worldRefused(w, "the world that runs this carrier gave no tape")
			return true
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		fl, _ := w.(http.Flusher)
		buf := make([]byte, 4096)
		for {
			n, err := resp.Body.Read(buf)
			if n > 0 {
				if _, werr := w.Write(buf[:n]); werr != nil {
					return true
				}
				if fl != nil {
					fl.Flush()
				}
			}
			if err != nil {
				return true
			}
		}
	}
	ours, ok := worldTypes[kind]
	if !ok {
		worldRefused(w, "the world that runs this carrier answered with a type that this world does not pass on: "+airline.FreeText(kind, 60))
		return true
	}
	w.Header().Set("Content-Type", ours)
	if kind == "text/csv" || kind == "application/x-ndjson" {
		w.Header().Set("Content-Disposition", "attachment")
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, io.LimitReader(resp.Body, 16<<20)) //nolint:errcheck
	return true
}

// lobbyRow gives a row of a joined world's lobby as this world shows it,
// and false for a row that it drops. The row is of a carrier that the
// world named when it joined, so a row cannot take the code of a carrier
// of this world or of a third world. Its texts are free text of a
// stranger: each has a length and no control character.
func lobbyRow(fw *foreignWorld, c airline.CarrierInfo) (airline.CarrierInfo, bool) {
	if !codeShape.MatchString(c.Code) {
		return c, false
	}
	if _, own := fw.carriers[c.Code]; !own {
		return c, false
	}
	c.Name = airline.FreeText(c.Name, airline.MaxHolderChars)
	c.Hub = airline.FreeText(c.Hub, 8)
	c.World = fw.Hello.Name
	if c.Seat != nil {
		seat := *c.Seat
		seat.Carrier = c.Code
		seat.Holder = airline.FreeText(seat.Holder, airline.MaxHolderChars)
		seat.Model = airline.FreeText(seat.Model, airline.MaxHolderChars)
		seat.Recording = ""
		if seat.Kind != airline.Model {
			seat.Kind = airline.Person
		}
		var roles []airline.Role
		for i, role := range seat.Roles {
			if i == 16 {
				break
			}
			role.ID = airline.FreeText(role.ID, 16)
			role.Holder = airline.FreeText(role.Holder, airline.MaxHolderChars)
			role.Model = airline.FreeText(role.Model, airline.MaxHolderChars)
			if role.Kind != airline.Model {
				role.Kind = airline.Person
			}
			var depts []string
			for j, d := range role.Departments {
				if j == 16 {
					break
				}
				depts = append(depts, airline.FreeText(d, 24))
			}
			role.Departments = depts
			roles = append(roles, role)
		}
		seat.Roles = roles
		// Who holds which department is in the roles. The 3 maps of a
		// seat by department are not shown in a lobby.
		seat.Holds, seat.Manual, seat.AskFrom = nil, nil, nil
		c.Seat = &seat
	}
	return c, true
}
