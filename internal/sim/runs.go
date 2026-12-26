package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/ui"
)

// Runs.
//
// A world flies its day again and again for as long as it is up, and
// nothing marked where a session of play began or how it ended. A run is
// that mark: a stretch of the world's days with a name, a length, a pace,
// the time a seat has to answer, a way to score it, and events planned
// for a day and an hour. It is started, it ends when its days are flown
// or when it is stopped, and it is kept with its standings to be read
// afterwards.
//
// The schedule of a run is the world's: the day of its manifest, flown
// once for each day of the run. The calendar moves (the price of fuel,
// the crews' hours, the orders that come due, what revenue management
// has learned), and the travellers of each day are a new draw. With the
// calendar (Options.Calendar) each day of a run is the next day of the
// week, with its flights and its travellers, and the standings are the
// mean of days of different days of the week. With no calendar there is
// no day of the week and no season.

// The ways a run is scored.
const (
	// ByScore is the lobby's score, the mean of the run's days.
	ByScore = "score"
	// ByProfit is the profit of the run's days, in money. A large
	// airline makes more.
	ByProfit = "profit"
	// ByMargin is that profit over the revenue.
	ByMargin = "margin"
	// AgainstAutopilot is the run's margin less the margin of the
	// airline's own days on autopilot before the run: where it started.
	// It compares 2 seats on airlines of different size and strength.
	AgainstAutopilot = "against autopilot"
)

// PlannedEvent is an event set up ahead of a run: weather at an airport,
// a ground stop, a closure, a sick-out at a carrier, an aircraft gone
// technical.
type PlannedEvent struct {
	// Day is the day of the run, 1 for its first, and At the hour of
	// that day, HH:MM.
	Day int    `json:"day"`
	At  string `json:"at"`
	// Kind is weather, groundstop, closure, sickout or aog.
	Kind    string `json:"kind"`
	Airport string `json:"airport,omitempty"`
	Carrier string `json:"carrier,omitempty"`
	Flight  string `json:"flight,omitempty"`
	Board   string `json:"board,omitempty"`
	// Duration is in minutes. Factor is the share of an airport's
	// arrival rate that weather leaves. Rate is the share of a carrier's
	// crews that call in sick.
	Duration int     `json:"duration,omitempty"`
	Factor   float64 `json:"factor,omitempty"`
	Rate     float64 `json:"rate,omitempty"`
	// Result is what the world said when the event was added to its day,
	// empty until then.
	Result string `json:"result,omitempty"`
}

// minute is the event's hour as a minute of the day.
func (e PlannedEvent) minute() (int, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(e.At), ":")
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if !ok || err1 != nil || err2 != nil || hh < 0 || hh > 23 || mm < 0 || mm > 59 {
		return 0, fmt.Errorf("an event's hour is HH:MM, and %q is not", e.At)
	}
	return hh*60 + mm, nil
}

// RunSetup is what a run is started with.
type RunSetup struct {
	Name string `json:"name"`
	// Days is how many days the run lasts. It ends at the midnight after
	// its last. Zero runs until it is stopped.
	Days int `json:"days"`
	// Warp is the pace: simulated minutes for each real minute. Zero
	// leaves the pace the world has.
	Warp int `json:"warp"`
	// Window is how long a seat has to answer a decision, in seconds.
	// Zero leaves what the world has.
	Window int `json:"decision_window_seconds"`
	// Scoring is how the run ranks its seats: score, profit, margin or
	// against autopilot.
	Scoring string         `json:"scoring"`
	Events  []PlannedEvent `json:"events"`
}

// RunStanding is one carrier in a run's standings.
type RunStanding struct {
	Rank    int    `json:"rank"`
	Carrier string `json:"carrier"`
	Name    string `json:"name,omitempty"`
	// Holder, Kind and Model are the seat, empty for a carrier on
	// autopilot.
	Holder string `json:"holder,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Model  string `json:"model,omitempty"`
	// Days is the run's days that have closed for the carrier, and the
	// money is theirs.
	Days    int     `json:"days"`
	Revenue int64   `json:"revenue"`
	Cost    int64   `json:"cost"`
	Profit  int64   `json:"profit"`
	Margin  float64 `json:"margin"`
	// Score is the mean of the closed days' scores, or today's so far
	// while none has closed.
	Score float64 `json:"score"`
	// BaselineDays is the carrier's days on autopilot before the run
	// that the baseline is from, at most 7, and Baseline their margin.
	// Versus is the run's margin less the baseline, when there are both.
	BaselineDays int      `json:"baseline_days"`
	Baseline     float64  `json:"baseline"`
	Versus       *float64 `json:"versus,omitempty"`
	// Answered and Defaulted are the seat's decisions, and Passed the
	// events smaller than the seat asked about.
	Answered  int `json:"answered"`
	Defaulted int `json:"defaulted"`
	Passed    int `json:"passed"`
	// ReleasedDay and ReleasedAt say when the seat was released, when it
	// was released before the run ended: the day of the run and the hour.
	ReleasedDay int    `json:"released_day,omitempty"`
	ReleasedAt  string `json:"released_at,omitempty"`
	// Value is what the run ranks by, in the run's scoring.
	Value  float64 `json:"value"`
	Ranked bool    `json:"ranked"`
}

// PlayRun is a run, in progress or over.
type PlayRun struct {
	ID string `json:"id"`
	RunSetup
	Started time.Time `json:"started"`
	// StartDay is the world's day when the run began and StartPos the
	// minute of that day.
	StartDay int64   `json:"start_day"`
	StartPos float64 `json:"start_pos"`
	// Day is the day of the run now, 1 for its first.
	Day int `json:"day"`
	// Over says the run has ended. Ended is when, EndDay the world's day
	// then, and Why the reason.
	Over   bool      `json:"over"`
	Ended  time.Time `json:"ended,omitempty"`
	EndDay int64     `json:"end_day,omitempty"`
	Why    string    `json:"why,omitempty"`
	// Before is the pace and the decision window the world had when the
	// run began, which it takes up again when the run ends.
	BeforeWarp   int `json:"before_warp"`
	BeforeWindow int `json:"before_window_seconds"`
	// Standings are the run's, worked out when asked while it runs and
	// kept when it ends.
	Standings []RunStanding `json:"standings"`
	// Released are the seats that were given back while the run was in
	// progress. A run is of the seats that played it, and a seat that
	// leaves before the end is still one of them.
	Released []RunSeat `json:"released,omitempty"`
}

// RunSeat is a seat that was released during a run, as it then was.
type RunSeat struct {
	Carrier string `json:"carrier"`
	Holder  string `json:"holder"`
	Kind    string `json:"kind"`
	Model   string `json:"model,omitempty"`
	// Since and Until are when the seat was taken and released.
	Since time.Time `json:"since"`
	Until time.Time `json:"until"`
	// Day is the day of the run at the release, and At the hour.
	Day       int    `json:"day"`
	At        string `json:"at"`
	Answered  int    `json:"answered"`
	Defaulted int    `json:"defaulted"`
	Passed    int    `json:"passed"`
}

// seatReleased keeps a seat that is given back while a run is in
// progress. The registry calls it before the release is answered.
func (s *Sim) seatReleased(seat airline.Seat) {
	now := time.Now()
	pos := s.clock.Pos(now)
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	run := s.runs.now
	if run == nil {
		return
	}
	run.Released = append(run.Released, RunSeat{Carrier: seat.Carrier, Holder: seat.Holder, Kind: seat.Kind, Model: seat.Model,
		Since: seat.Since, Until: now, Day: int(s.today()-run.StartDay) + 1, At: fmt.Sprintf("%02d:%02d", int(pos)/60%24, int(pos)%60),
		Answered: seat.Answered, Defaulted: seat.Defaulted, Passed: seat.Passed})
}

// seatOf is the seat that a run's standings give a carrier: of the seat
// that holds it now and the seats released during the run, the one that
// held the carrier for the longest part of the run.
func seatOf(run *PlayRun, code string, held *airline.Seat, now time.Time) (RunSeat, bool) {
	end := now
	if run.Over {
		end = run.Ended
	}
	tenure := func(since, until time.Time) time.Duration {
		if since.Before(run.Started) {
			since = run.Started
		}
		return until.Sub(since)
	}
	var best RunSeat
	var longest time.Duration
	found := false
	if held != nil {
		best = RunSeat{Carrier: code, Holder: held.Holder, Kind: held.Kind, Model: held.Model, Since: held.Since,
			Answered: held.Answered, Defaulted: held.Defaulted, Passed: held.Passed}
		longest, found = tenure(held.Since, end), true
	}
	for _, r := range run.Released {
		if r.Carrier != code {
			continue
		}
		if t := tenure(r.Since, r.Until); !found || t > longest {
			best, longest, found = r, t, true
		}
	}
	return best, found
}

type runDesk struct {
	mu   sync.Mutex
	now  *PlayRun
	past []*PlayRun
	seq  int
}

// maxPastRuns is how many finished runs a world keeps.
const maxPastRuns = 60

func checkSetup(setup *RunSetup) error {
	setup.Name = strings.TrimSpace(setup.Name)
	if setup.Name == "" {
		setup.Name = "run"
	}
	if len(setup.Name) > 80 {
		setup.Name = setup.Name[:80]
	}
	if setup.Days < 0 || setup.Days > 3660 {
		return fmt.Errorf("a run is of 1 to 3,660 days, or 0 to run until it is stopped")
	}
	if setup.Warp < 0 || setup.Warp > 600 {
		return fmt.Errorf("the pace is from 1 to 600 simulated minutes a real minute, or 0 to leave it")
	}
	if setup.Window < 0 || setup.Window > 3600 {
		return fmt.Errorf("the time to answer a decision is from 1 to 3,600 seconds, or 0 to leave it")
	}
	switch setup.Scoring {
	case "":
		setup.Scoring = ByScore
	case ByScore, ByProfit, ByMargin, AgainstAutopilot:
	default:
		return fmt.Errorf("no scoring %q: score, profit, margin or against autopilot", setup.Scoring)
	}
	if len(setup.Events) > 200 {
		return fmt.Errorf("a run plans 200 events at most")
	}
	for i := range setup.Events {
		e := &setup.Events[i]
		if e.Day < 1 || (setup.Days > 0 && e.Day > setup.Days) {
			return fmt.Errorf("event %d is on day %d of a run of %d days", i+1, e.Day, setup.Days)
		}
		if _, err := e.minute(); err != nil {
			return err
		}
		e.Kind = strings.ToLower(strings.TrimSpace(e.Kind))
		switch e.Kind {
		case "weather", "groundstop", "closure":
			if e.Airport == "" {
				return fmt.Errorf("event %d, %s, needs an airport", i+1, e.Kind)
			}
		case "sickout":
			if e.Carrier == "" {
				return fmt.Errorf("event %d, a sick-out, needs a carrier", i+1)
			}
		case "aog":
			if e.Flight == "" {
				return fmt.Errorf("event %d, an aircraft gone technical, needs a flight", i+1)
			}
		default:
			return fmt.Errorf("event %d: no kind %q: weather, groundstop, closure, sickout or aog", i+1, e.Kind)
		}
		e.Airport, e.Carrier, e.Flight, e.Board, e.Result = strings.ToUpper(e.Airport), strings.ToUpper(e.Carrier), strings.ToUpper(e.Flight), strings.ToUpper(e.Board), ""
	}
	return nil
}

// StartRun begins a run. A run in progress is ended first.
func (s *Sim) StartRun(ctx context.Context, setup RunSetup) (*PlayRun, error) {
	if err := checkSetup(&setup); err != nil {
		return nil, err
	}
	if _, err := s.StopRun("another run was started"); err != nil && err != errNoRun {
		return nil, err
	}
	now := time.Now()
	s.runs.mu.Lock()
	s.runs.seq++
	run := &PlayRun{ID: fmt.Sprintf("r%s-%02d", now.UTC().Format("20060102t150405"), s.runs.seq%100), RunSetup: setup, Started: now,
		StartDay: s.today(), StartPos: s.clock.Pos(now), Day: 1, BeforeWarp: s.clock.Warp()}
	if h, held := s.Held(); held {
		run.BeforeWarp = h.Resume
	}
	if s.Airline != nil {
		run.BeforeWindow = int(s.Airline.WindowNow().Seconds())
	}
	s.runs.now = run
	s.runs.mu.Unlock()
	if setup.Warp > 0 {
		if err := s.SetWarp(setup.Warp); err != nil {
			return nil, err
		}
	}
	if setup.Window > 0 && s.Airline != nil {
		s.Airline.SetWindow(time.Duration(setup.Window) * time.Second)
	}
	s.fireRunEvents(ctx)
	s.log.Info("a run began", "run", run.ID, "name", run.Name, "days", run.Days, "warp", run.Warp, "scoring", run.Scoring, "events", len(run.Events))
	s.saveState()
	return s.runView(run), nil
}

var errNoRun = fmt.Errorf("no run is in progress")

// StopRun ends the run in progress and keeps it with its standings. The
// world takes up the pace and the decision window it had before.
func (s *Sim) StopRun(why string) (*PlayRun, error) {
	s.runs.mu.Lock()
	run := s.runs.now
	if run == nil {
		s.runs.mu.Unlock()
		return nil, errNoRun
	}
	view := *run
	view.Released = append([]RunSeat(nil), run.Released...)
	s.runs.mu.Unlock()
	standings := s.standings(&view)
	s.runs.mu.Lock()
	if s.runs.now != run {
		s.runs.mu.Unlock()
		return nil, errNoRun
	}
	run.Over, run.Ended, run.EndDay, run.Why, run.Standings = true, time.Now(), s.today(), why, standings
	s.runs.now = nil
	s.runs.past = append([]*PlayRun{run}, s.runs.past...)
	if len(s.runs.past) > maxPastRuns {
		s.runs.past = s.runs.past[:maxPastRuns]
	}
	s.runs.mu.Unlock()
	if run.Warp > 0 && run.BeforeWarp > 0 {
		s.SetWarp(run.BeforeWarp) //nolint:errcheck
	}
	if run.Window > 0 && run.BeforeWindow > 0 && s.Airline != nil {
		s.Airline.SetWindow(time.Duration(run.BeforeWindow) * time.Second)
	}
	s.log.Info("a run ended", "run", run.ID, "name", run.Name, "why", why)
	s.saveState()
	return run, nil
}

// runTurned is the run at a midnight: it ends when its days are flown,
// and else the new day's planned events are added to the day.
func (s *Sim) runTurned() {
	s.runs.mu.Lock()
	run := s.runs.now
	if run == nil {
		s.runs.mu.Unlock()
		return
	}
	run.Day = int(s.today()-run.StartDay) + 1
	done := run.Days > 0 && run.Day > run.Days
	s.runs.mu.Unlock()
	if done {
		s.StopRun(fmt.Sprintf("its %d days were flown", run.Days)) //nolint:errcheck
		return
	}
	s.fireRunEvents(context.Background())
	s.saveState()
}

// fireRunEvents adds today's planned events to the day. An event whose
// hour has passed, on the day the run began, is said to be missed.
func (s *Sim) fireRunEvents(ctx context.Context) {
	s.runs.mu.Lock()
	run := s.runs.now
	if run == nil {
		s.runs.mu.Unlock()
		return
	}
	day := run.Day
	var due []int
	for i, e := range run.Events {
		if e.Day == day && e.Result == "" {
			due = append(due, i)
		}
	}
	s.runs.mu.Unlock()
	pos := s.clock.Pos(time.Now())
	for _, i := range due {
		e := run.Events[i]
		at, _ := e.minute()
		result := ""
		if float64(at) < pos {
			result = fmt.Sprintf("missed: the run began day %d after %s", day, e.At)
		} else {
			res, err := s.inject(ctx, nocEvent{Kind: e.Kind, Airport: e.Airport, Carrier: e.Carrier, Flight: e.Flight, Board: e.Board,
				Start: at, Duration: e.Duration, Factor: e.Factor, Rate: e.Rate, Source: "the run " + run.Name})
			if err != nil {
				result = "not added: " + err.Error()
			} else {
				result = res
			}
		}
		s.runs.mu.Lock()
		run.Events[i].Result = result
		s.runs.mu.Unlock()
	}
}

// standings ranks every carrier of this world by the run's scoring. A
// carrier with a seat is ranked before one without, since a run is of
// its seats, and the carriers on autopilot follow as the bar they set.
func (s *Sim) standings(run *PlayRun) []RunStanding {
	if s.lobby == nil {
		return nil
	}
	rows := s.lobby.OwnCarriers()
	end := s.today()
	if run.Over {
		end = run.EndDay
	}
	var out []RunStanding
	for _, c := range rows {
		st := RunStanding{Carrier: c.Code, Name: c.Name, Score: c.Score.Score}
		var held *airline.Seat
		if seat, ok := s.Airline.Seat(c.Code); ok {
			held = &seat
		}
		if seat, ok := seatOf(run, c.Code, held, time.Now()); ok {
			st.Holder, st.Kind, st.Model, st.Answered, st.Defaulted, st.Passed = seat.Holder, seat.Kind, seat.Model, seat.Answered, seat.Defaulted, seat.Passed
			if !seat.Until.IsZero() {
				st.ReleasedDay, st.ReleasedAt = seat.Day, seat.At
			}
		}
		var days []dayOf
		if s.econ != nil {
			s.econ.mu.Lock()
			if b := s.econ.books[c.Code]; b != nil {
				for _, d := range b.Days {
					days = append(days, dayOf{int64(d.Day), d.Revenue, d.Profit, d.Cost, d.Score, d.Holder})
				}
			}
			s.econ.mu.Unlock()
		}
		var scores float64
		var baseRev, baseProfit int64
		for i := len(days) - 1; i >= 0; i-- {
			d := days[i]
			switch {
			case d.day >= run.StartDay && d.day < end:
				st.Days++
				st.Revenue, st.Cost, st.Profit = st.Revenue+d.revenue, st.Cost+d.cost, st.Profit+d.profit
				scores += d.score
				if st.Holder == "" && d.holder != "" && run.Over {
					// The seat was released before the run was read.
					st.Holder = d.holder
				}
			case d.day < run.StartDay && d.holder == "" && st.BaselineDays < 7:
				st.BaselineDays++
				baseRev, baseProfit = baseRev+d.revenue, baseProfit+d.profit
			}
		}
		if st.Days > 0 {
			st.Score = scores / float64(st.Days)
			if st.Revenue > 0 {
				st.Margin = float64(st.Profit) / float64(st.Revenue)
			}
		}
		if st.BaselineDays > 0 && baseRev > 0 {
			st.Baseline = float64(baseProfit) / float64(baseRev)
			if st.Days > 0 {
				v := st.Margin - st.Baseline
				st.Versus = &v
			}
		}
		switch run.Scoring {
		case ByProfit:
			st.Value, st.Ranked = float64(st.Profit)/100, st.Days > 0
		case ByMargin:
			st.Value, st.Ranked = st.Margin, st.Days > 0
		case AgainstAutopilot:
			if st.Versus != nil {
				st.Value, st.Ranked = *st.Versus, true
			}
		default:
			st.Value, st.Ranked = st.Score, true
		}
		out = append(out, st)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Holder != "") != (b.Holder != "") {
			return a.Holder != ""
		}
		if a.Ranked != b.Ranked {
			return a.Ranked
		}
		if a.Value != b.Value {
			return a.Value > b.Value
		}
		return a.Carrier < b.Carrier
	})
	for i := range out {
		out[i].Rank = i + 1
	}
	return out
}

type dayOf struct {
	day                   int64
	revenue, profit, cost int64
	score                 float64
	holder                string
}

// runView is a copy of a run with its standings as they are now.
func (s *Sim) runView(run *PlayRun) *PlayRun {
	if run == nil {
		return nil
	}
	s.runs.mu.Lock()
	out := *run
	out.Events = append([]PlannedEvent(nil), run.Events...)
	out.Released = append([]RunSeat(nil), run.Released...)
	s.runs.mu.Unlock()
	if !out.Over {
		out.Standings = s.standings(&out)
	}
	return &out
}

// RunNow is the run in progress with its standings, or nil.
func (s *Sim) RunNow() *PlayRun {
	s.runs.mu.Lock()
	run := s.runs.now
	s.runs.mu.Unlock()
	return s.runView(run)
}

// PastRuns is the runs that have ended, the latest first.
func (s *Sim) PastRuns() []*PlayRun {
	s.runs.mu.Lock()
	defer s.runs.mu.Unlock()
	return append([]*PlayRun(nil), s.runs.past...)
}

// runsRoutes mounts the runs' page and their API. Starting and stopping
// a run, and planning an event, are the operator's and need the world's
// key.
func (s *Sim) runsRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /runs", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write([]byte(strings.ReplaceAll(ui.RunsHTML, "{{NAV}}", ui.Nav("runs")))) //nolint:errcheck
	})
	mux.HandleFunc("GET /runs.json", func(w http.ResponseWriter, r *http.Request) {
		now := s.RunNow()
		// With no run the standings are the world's own day, by score.
		var world []RunStanding
		if now == nil {
			world = s.standings(&PlayRun{RunSetup: RunSetup{Scoring: ByScore}, StartDay: s.today() + 1})
		}
		type brief struct {
			ID      string    `json:"id"`
			Name    string    `json:"name"`
			Started time.Time `json:"started"`
			Ended   time.Time `json:"ended"`
			Days    int64     `json:"days"`
			Scoring string    `json:"scoring"`
			Why     string    `json:"why"`
			Seats   int       `json:"seats"`
			Winner  string    `json:"winner,omitempty"`
		}
		past := []brief{}
		for _, p := range s.PastRuns() {
			b := brief{ID: p.ID, Name: p.Name, Started: p.Started, Ended: p.Ended, Days: p.EndDay - p.StartDay, Scoring: p.Scoring, Why: p.Why}
			for _, st := range p.Standings {
				if st.Holder == "" {
					continue
				}
				b.Seats++
				if b.Winner == "" && st.Ranked {
					b.Winner = st.Holder + " at " + st.Carrier
				}
			}
			past = append(past, b)
		}
		writeJSONTo(w, map[string]any{"run": now, "world": world, "past": past, "day": s.today(), "pos": s.clock.Pos(time.Now()), "warp": s.clock.Warp(),
			"scorings": []string{ByScore, ByProfit, ByMargin, AgainstAutopilot}, "max_warp": 600})
	})
	mux.HandleFunc("GET /run/{id}", func(w http.ResponseWriter, r *http.Request) {
		id := strings.TrimSuffix(r.PathValue("id"), ".json")
		if now := s.RunNow(); now != nil && now.ID == id {
			writeJSONTo(w, now)
			return
		}
		for _, p := range s.PastRuns() {
			if p.ID == id {
				writeJSONTo(w, p)
				return
			}
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("POST /run/start", s.requireSecret(func(w http.ResponseWriter, r *http.Request) {
		var setup RunSetup
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&setup); err != nil {
			failTo(w, http.StatusBadRequest, fmt.Errorf("malformed run: %w", err))
			return
		}
		run, err := s.StartRun(r.Context(), setup)
		if err != nil {
			failTo(w, http.StatusBadRequest, err)
			return
		}
		writeJSONTo(w, run)
	}))
	mux.HandleFunc("POST /run/stop", s.requireSecret(func(w http.ResponseWriter, r *http.Request) {
		run, err := s.StopRun("stopped by the operator")
		if err != nil {
			failTo(w, http.StatusConflict, err)
			return
		}
		writeJSONTo(w, run)
	}))
	mux.HandleFunc("POST /run/event", s.requireSecret(func(w http.ResponseWriter, r *http.Request) {
		var e PlannedEvent
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&e); err != nil {
			failTo(w, http.StatusBadRequest, fmt.Errorf("malformed event: %w", err))
			return
		}
		s.runs.mu.Lock()
		run := s.runs.now
		s.runs.mu.Unlock()
		if run == nil {
			failTo(w, http.StatusConflict, errNoRun)
			return
		}
		probe := RunSetup{Days: run.Days, Events: []PlannedEvent{e}}
		if err := checkSetup(&probe); err != nil {
			failTo(w, http.StatusBadRequest, err)
			return
		}
		s.runs.mu.Lock()
		if probe.Events[0].Day < run.Day {
			s.runs.mu.Unlock()
			failTo(w, http.StatusBadRequest, fmt.Errorf("day %d of the run is over; the run is on day %d", probe.Events[0].Day, run.Day))
			return
		}
		run.Events = append(run.Events, probe.Events[0])
		s.runs.mu.Unlock()
		s.fireRunEvents(r.Context())
		s.saveState()
		writeJSONTo(w, s.RunNow())
	}))
}

func writeJSONTo(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

func failTo(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()}) //nolint:errcheck
}
