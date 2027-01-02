package airline

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/ui"
)

// OperatingDay is where a carrier is in its own operating day. In a world
// by the UTC clock the day of each carrier is the UTC day of the world. In
// a world by the local clock a carrier's day begins at its own minute of
// the UTC day, and the carrier is in the day before until then.
type OperatingDay struct {
	// Pos is the carrier's position: the minutes after 00:00 UTC of the
	// UTC day in which its operating day began. It is from DayStart to
	// 1,440 minutes after DayStart. The minutes of the carrier's flights
	// and of its scorecard are on this clock.
	Pos float64 `json:"pos"`
	// Day is the number of the operating day, and Date its date.
	Day  int64  `json:"day"`
	Date string `json:"date"`
	// DayStart is the minute of the UTC day at which the day begins.
	DayStart int `json:"day_start"`
	// Clock is the clock of the schedule: "utc" or "local".
	Clock string `json:"clock"`
	// UTCPos is the position of the world: the minutes after 00:00 UTC of
	// the world's UTC day.
	UTCPos float64 `json:"utc_pos"`
}

// CarrierClock is the optional half of World that knows where each
// carrier is in its own operating day.
type CarrierClock interface {
	OperatingDay(carrier string) OperatingDay
}

// Operations is the optional half of World that shows a carrier's people
// and its operations centre: the crews and their agreements, the day's
// signals, and projections of what a disruption will cost.
type Operations interface {
	Crew(carrier string) (any, bool)
	CrewMember(carrier, id string) (any, bool)
	NOC(carrier string) (any, bool)
	// Project plays a scenario the request describes (or the operations
	// centre's own forecast) under the policies and returns the spread.
	Project(ctx context.Context, carrier string, req json.RawMessage) (any, error)
}

// Fleet is what a world that keeps the day's plan tells about a carrier's
// aircraft: where each one is, what it is still to fly, the legs that it
// cannot reach, and the day's ferry flights.
type Fleet interface {
	Aircraft(carrier string) (any, bool)
}

// Details is 2 views of 1 thing of a carrier. TimesHeld is the time of 1
// flight as each party holds it: the airport, distribution, and each
// booking that a notice of a time reached. LineOf is the line of 1
// aircraft for each day of the week.
type Details interface {
	TimesHeld(carrier, flight, board string) (any, bool)
	LineOf(carrier, tail string) (any, bool)
}

// FlowDesk is what a world that keeps the day's plan tells about a
// carrier's flights in the initiatives of the command centre of the
// United States: the ground delay programs, the ground stops, the
// airspace flow programs, the reroutes and the miles-in-trail
// restrictions, each with the carrier's flights and their times.
type FlowDesk interface {
	Flow(carrier string) (any, bool)
}

func (s *Server) flow(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	f, ok := s.view().(FlowDesk)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no plan of the day"))
		return
	}
	v, ok := f.Flow(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no carrier %s on this machine", code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) aircraft(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	f, ok := s.view().(Fleet)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no plan of the day"))
		return
	}
	v, ok := f.Aircraft(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no aircraft of %s here", code))
		return
	}
	writeJSON(w, v)
}

// Economics is what a world with an economy tells about a carrier's
// money: its fuel and fleet, and what an aircraft does on the ground
// before a departure.
type Economics interface {
	Economy(carrier string) (any, bool)
	Turn(carrier, flight, board string) (any, bool)
}

// Growth is what a world with an economy tells about a carrier's money
// across days and about a service it might start.
type Growth interface {
	Finance(carrier string) (any, bool)
	Growth(carrier, from, to, aircraft string, daily int) (any, error)
	// Schedule is the carrier's schedule by the day of the week.
	Schedule(carrier string) (any, bool)
}

// RevenueDesk is what a world with revenue management shows a carrier's
// analyst: the desk's first page, one departure, a strategy or a plan
// tried before it is set, and who is on a flight or flies a market.
type RevenueDesk interface {
	RM(carrier, find string, limit int) (any, bool)
	RMFlight(carrier, flight, board string) (any, bool)
	RMWhatIf(ctx context.Context, carrier string, req json.RawMessage) (any, error)
	RMTrips(carrier, flight, board, from, to string) (any, error)
}

func (s *Server) rm(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(RevenueDesk)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no revenue management desk"))
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	v, ok := d.RM(code, r.URL.Query().Get("find"), limit)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no revenue management desk for %s here", code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) rmFlight(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(RevenueDesk)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no revenue management desk"))
		return
	}
	v, ok := d.RMFlight(code, r.URL.Query().Get("flight"), r.URL.Query().Get("board"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no departure %s from %s in %s's inventory", r.URL.Query().Get("flight"), r.URL.Query().Get("board"), code))
		return
	}
	writeJSON(w, v)
}

// rmWhatIf tries a strategy. A trial changes nothing, so it needs no
// seat: an analyst who is watching can ask what a strategy would do.
func (s *Server) rmWhatIf(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(RevenueDesk)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no revenue management desk"))
		return
	}
	// A trial of a plan carries the plan, which can be a rule for each
	// flight.
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&raw); err != nil {
		raw = nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	v, err := d.RMWhatIf(ctx, code, raw)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, v)
}

// rmTrips is who is on a flight, or who flies a market: the carrier's
// record of whole trips.
func (s *Server) rmTrips(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(RevenueDesk)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no revenue management desk"))
		return
	}
	q := r.URL.Query()
	v, err := d.RMTrips(code, q.Get("flight"), q.Get("board"), q.Get("from"), q.Get("to"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) rmPage(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if !codeRe.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	ui.WritePage(w, carrierPage(rmHTML, code, "rm"))
}

func (s *Server) finance(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	g, ok := s.view().(Growth)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no economy"))
		return
	}
	v, ok := g.Finance(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no book for %s here", code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) schedule(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	g, ok := s.view().(Growth)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no economy"))
		return
	}
	v, ok := g.Schedule(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no schedule for %s here", code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) growth(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	g, ok := s.view().(Growth)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no economy"))
		return
	}
	q := r.URL.Query()
	daily, _ := strconv.Atoi(q.Get("daily"))
	if daily == 0 {
		daily = 1
	}
	v, err := g.Growth(code, q.Get("from"), q.Get("to"), q.Get("type"), daily)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) economy(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	e, ok := s.view().(Economics)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no economy"))
		return
	}
	v, ok := e.Economy(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no economy for %s here", code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) turn(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	e, ok := s.view().(Economics)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no economy"))
		return
	}
	v, ok := e.Turn(code, r.URL.Query().Get("flight"), r.URL.Query().Get("board"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no departure %s from %s", r.URL.Query().Get("flight"), r.URL.Query().Get("board")))
		return
	}
	writeJSON(w, v)
}

// timesHeld is GET /carrier/{carrier}/times?flight=&board=: the time of 1
// flight as each party holds it.
func (s *Server) timesHeld(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(Details)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no times of the parties"))
		return
	}
	v, ok := d.TimesHeld(code, r.URL.Query().Get("flight"), r.URL.Query().Get("board"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no departure %s from %s", r.URL.Query().Get("flight"), r.URL.Query().Get("board")))
		return
	}
	writeJSON(w, v)
}

// lineOf is GET /carrier/{carrier}/line?tail=: the line of 1 aircraft for
// each day of the week.
func (s *Server) lineOf(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	d, ok := s.view().(Details)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no lines of its aircraft"))
		return
	}
	v, ok := d.LineOf(code, r.URL.Query().Get("tail"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no aircraft %s of %s has a flight in the schedule", r.URL.Query().Get("tail"), code))
		return
	}
	writeJSON(w, v)
}

func (s *Server) operations() (Operations, bool) {
	o, ok := s.view().(Operations)
	return o, ok
}

func (s *Server) operationsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /carrier/{carrier}/crew", s.crew)
	mux.HandleFunc("GET /carrier/{carrier}/crew/{id}", s.crewMember)
	mux.HandleFunc("GET /carrier/{carrier}/noc", s.nocState)
	mux.HandleFunc("GET /carrier/{carrier}/aircraft", s.aircraft)
	mux.HandleFunc("GET /carrier/{carrier}/times", s.timesHeld)
	mux.HandleFunc("GET /carrier/{carrier}/line", s.lineOf)
	mux.HandleFunc("GET /carrier/{carrier}/flow", s.flow)
	mux.HandleFunc("POST /carrier/{carrier}/noc/project", s.nocProject)
	mux.HandleFunc("GET /noc/{carrier}", s.nocPage)
	mux.HandleFunc("GET /carrier/{carrier}/rm", s.rm)
	mux.HandleFunc("GET /carrier/{carrier}/rm/flight", s.rmFlight)
	mux.HandleFunc("POST /carrier/{carrier}/rm/whatif", s.rmWhatIf)
	mux.HandleFunc("GET /carrier/{carrier}/rm/trips", s.rmTrips)
	mux.HandleFunc("GET /rm/{carrier}", s.rmPage)
	mux.HandleFunc("GET /carrier/{carrier}/economy", s.economy)
	mux.HandleFunc("GET /carrier/{carrier}/turn", s.turn)
	mux.HandleFunc("GET /carrier/{carrier}/finance", s.finance)
	mux.HandleFunc("GET /carrier/{carrier}/growth", s.growth)
	mux.HandleFunc("GET /carrier/{carrier}/schedule", s.schedule)
	mux.HandleFunc("GET /carrier/{carrier}/reaccom", s.reaccommodation)
	mux.HandleFunc("GET /carrier/{carrier}/dispatch", s.dispatch)
	mux.HandleFunc("GET /carrier/{carrier}/recovery", s.recovery)
}

func (s *Server) crew(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	o, ok := s.operations()
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no rosters"))
		return
	}
	v, ok := o.Crew(strings.ToUpper(r.PathValue("carrier")))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no roster for %s here", strings.ToUpper(r.PathValue("carrier"))))
		return
	}
	writeJSON(w, v)
}

func (s *Server) crewMember(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	o, ok := s.operations()
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world keeps no rosters"))
		return
	}
	v, ok := o.CrewMember(strings.ToUpper(r.PathValue("carrier")), r.PathValue("id"))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no crew member %s", r.PathValue("id")))
		return
	}
	writeJSON(w, v)
}

func (s *Server) nocState(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	o, ok := s.operations()
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no operations centres"))
		return
	}
	v, ok := o.NOC(strings.ToUpper(r.PathValue("carrier")))
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no operations centre for %s here", strings.ToUpper(r.PathValue("carrier"))))
		return
	}
	writeJSON(w, v)
}

func (s *Server) nocProject(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	o, ok := s.operations()
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no operations centres"))
		return
	}
	var raw json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&raw); err != nil {
		raw = nil
	}
	v, err := o.Project(r.Context(), strings.ToUpper(r.PathValue("carrier")), raw)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, v)
}

func (s *Server) nocPage(w http.ResponseWriter, r *http.Request) {
	code := strings.ToUpper(r.PathValue("carrier"))
	if !codeRe.MatchString(code) {
		http.NotFound(w, r)
		return
	}
	ui.WritePage(w, carrierPage(nocHTML, code, "noc"))
}
