package sim

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/api"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/ui"
)

// The front door.
//
// The root of a world's address used to be the console of its message
// switch: a booking form and a tape of messages, with nothing that said a
// world of airlines was behind it or where its pages were. The root is
// now a page that says what the world is and what can be done in it, and
// the switch's console is at /switch/, a link away on every page.

// frontRoutes mounts the front door, the world's own description, and
// the switch's console under its prefix.
func (s *Sim) frontRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.serveHome)
	mux.HandleFunc("GET /world.json", s.serveWorld)
	s.runsRoutes(mux)
	// The console's page asks for its API by relative paths, so the API
	// answers under the prefix too.
	mux.HandleFunc("GET /switch/{$}", func(w http.ResponseWriter, r *http.Request) {
		iw := &injectWriter{ResponseWriter: w}
		api.ConsolePage(iw, r)
		iw.finish(consoleWayBack("", false))
	})
	mux.Handle("/switch/", http.StripPrefix("/switch", s.switchReads(mux)))
}

// switchReads is the guard of the switch's API under /switch/. The
// console's page reads there, and so does each visitor: the status, the
// messages, the stream. A request that changes the switch, and each
// request of its admin routes, needs the operator's key. At the root of
// the address the node's own guard does this (AdminToken), and it does
// not see a path under the prefix.
func (s *Sim) switchReads(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		read := r.Method == http.MethodGet || r.Method == http.MethodHead
		if (strings.HasPrefix(p, "/api/") || p == "/ndc") && (!read || strings.HasPrefix(p, "/api/admin/")) && !s.operatorKey(r) {
			consoleRefused(w, http.StatusForbidden, "the switch's console is read-only: a change needs the operator's key, in "+secretHeader)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// operatorKey says whether a request has the operator's key, in the
// world's own header or as a jetway node takes its admin token.
func (s *Sim) operatorKey(r *http.Request) bool {
	if s.secretOK(r) {
		return true
	}
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(s.linkSecret)) == 1
}

func (s *Sim) serveHome(w http.ResponseWriter, r *http.Request) {
	pages, _ := json.Marshal(ui.Sections)
	desks, _ := json.Marshal(ui.Desks)
	page := strings.ReplaceAll(ui.HomeHTML, "{{NAV}}", ui.Nav("start"))
	page = strings.ReplaceAll(page, "{{PAGES}}", string(pages))
	page = strings.ReplaceAll(page, "{{DESKS}}", string(desks))
	ui.WritePage(w, page)
}

// WorldView is a world as its front door describes it.
type WorldView struct {
	Name string `json:"name"`
	// Date is the calendar date of the day being flown, Day how many days
	// the world has flown before it, Pos the minute of the day and Warp
	// the pace: simulated minutes for each real minute, 0 when stopped.
	Date string  `json:"date"`
	Day  int64   `json:"day"`
	Pos  float64 `json:"pos"`
	Warp int     `json:"warp"`
	// Hold is set while the clock waits for the day's books.
	Hold *HoldState `json:"hold,omitempty"`
	// Behind is set when the day's loop has not turned for longer than a
	// turn may take: the seconds since it did, and what it is at. No
	// flight leaves while it stands (behind.go).
	Behind   float64 `json:"behind_seconds,omitempty"`
	BehindAt string  `json:"behind_at,omitempty"`
	// PaceAsked is the pace that the operator set, while the world flies
	// a slower one because its messages were late at that pace
	// (links.go). PaceSlows is how many times the pace gave way,
	// LinkHolds how many times the clock was held for the messages, and
	// Refused the messages that a full link refused. A world at a pace
	// that it can carry has none of them.
	PaceAsked int    `json:"pace_asked,omitempty"`
	PaceSlows uint64 `json:"pace_slows,omitempty"`
	LinkHolds uint64 `json:"link_holds,omitempty"`
	Refused   uint64 `json:"messages_refused,omitempty"`
	// Carriers, Flights and Airports count what the world flies in a day.
	// Codes is its carriers, the one with the most flights first.
	Carriers int      `json:"carriers"`
	Flights  int      `json:"flights"`
	Airports int      `json:"airports"`
	Codes    []string `json:"codes"`
	// Systems are the distribution systems that sell the carriers.
	Systems  []string `json:"systems"`
	Airborne int      `json:"airborne"`
	// Recorded says the schedule is a recorded day and names its source.
	Recorded string `json:"recorded,omitempty"`
	// Fill is the load that the advance sales of each day are for, as the
	// share of the seats that fly with a passenger, and Memory
	// says the carriers keep a record of their flights for revenue
	// management. Crews says each carrier has a roster.
	Fill   float64 `json:"fill"`
	Memory bool    `json:"revenue_management_memory"`
	Crews  bool    `json:"crews"`
	// Seats are the seats that are held.
	Seats []airline.Seat `json:"seats"`
	// Window is how long a seat has to answer a decision, in seconds.
	Window int `json:"decision_window_seconds"`
	// Run is the run in progress, when there is one.
	Run *RunBrief `json:"run,omitempty"`
}

// RunBrief is a run in a line.
type RunBrief struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Day     int    `json:"day"`
	Days    int    `json:"days"`
	Scoring string `json:"scoring"`
}

// World is the world as its front door describes it, now.
func (s *Sim) World() WorldView {
	now := time.Now()
	v := WorldView{Name: s.worldName, Day: s.utcDay(), Pos: s.utcPos(now), Warp: s.clock.Warp(), Fill: s.fill, Memory: s.rm != nil, Crews: s.Workforce != nil, Seats: []airline.Seat{}}
	if h, held := s.Held(); held {
		v.Hold = &h
		// Held, the clock says 0. The pace is the one it takes up again.
		v.Warp = 0
	}
	if d, at := s.Behind(now); d > 0 {
		v.Behind, v.BehindAt = d.Seconds(), at
	}
	v.PaceAsked, v.PaceSlows = int(s.links.asked.Load()), s.links.slows.Load()
	v.LinkHolds, v.Refused = s.links.holds.Load(), s.links.turned.Load()
	if s.econ != nil {
		_, date := s.Day()
		v.Date = date.Format("2 January 2006")
	}
	s.flightsMu.RLock()
	type sized struct {
		code string
		n    int
	}
	var by []sized
	// The flights of the world are the flights of today, as each
	// scorecard counts them.
	for code := range s.timetables() {
		n := len(s.flying(code))
		v.Flights += n
		by = append(by, sized{code, n})
	}
	s.flightsMu.RUnlock()
	sort.Slice(by, func(i, j int) bool {
		if by[i].n != by[j].n {
			return by[i].n > by[j].n
		}
		return by[i].code < by[j].code
	})
	v.Carriers = len(by)
	for _, b := range by {
		v.Codes = append(v.Codes, b.code)
	}
	v.Airports = len(s.airports)
	for _, g := range s.GDSes {
		v.Systems = append(v.Systems, g.Designator)
	}
	if s.Eye != nil {
		v.Airborne = s.Eye.Airborne()
	}
	if s.Manifest != nil && s.Manifest.Replay != nil {
		v.Recorded = s.Manifest.Replay.Source + ", " + s.Manifest.Replay.Date.Format("2 January 2006")
	}
	if s.Airline != nil {
		v.Seats = append(v.Seats, s.Airline.Seats()...)
		v.Window = int(s.Airline.WindowNow().Seconds())
	}
	s.runs.mu.Lock()
	if run := s.runs.now; run != nil {
		v.Run = &RunBrief{ID: run.ID, Name: run.Name, Day: run.Day, Days: run.Days, Scoring: run.Scoring}
	}
	s.runs.mu.Unlock()
	return v
}

func (s *Sim) serveWorld(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.World()) //nolint:errcheck
}
