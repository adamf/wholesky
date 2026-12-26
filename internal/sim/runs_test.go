package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
)

// A run from its start to its standings.
//
// The world flies 1 day on autopilot. A run of 2 days is then started,
// scored against each airline's own autopilot, with an event planned for
// each of its days and 1 for an hour that has passed. A model takes a
// seat. The run ends by itself at the midnight after its second day, and
// is kept with its standings.
func TestARunFromItsStartToItsStandings(t *testing.T) {
	// The test sells and closes 3 days. Under the race detector on a
	// machine with a load it took 222 seconds: with a limit of 2 minutes
	// the last day was sold after the limit, and had no fares.
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Warp: 30, Fill: 0.8, LinkSecret: "key", Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// Each day has its bookings, so that it has revenue and a margin.
	book := func() {
		s.purgeTenants(ctx, time.Now())
		s.fillDay(ctx)
		s.rebuildInventories(ctx)
		// The last day's books are garbage now, and they are as large as
		// these: this test alone took 9 GB under the race detector.
		debug.FreeOSMemory()
		if err := ctx.Err(); err != nil {
			t.Fatalf("the test's limit of time passed while a day was sold: %v", err)
		}
	}
	book()
	// The world's own server, for the export of each day that closes
	// (export_test.go).
	seats := http.NewServeMux()
	s.airlineSrv.Routes(seats)
	firstDay := s.today()
	turn := func() {
		s.clock.Sync(time.Now(), 23*60+59, s.clock.Warp())
		closing := s.today()
		s.closeDay()
		s.newDay()
		// The day that closed stays exportable after its midnight.
		closedDayIsExported(t, s, seats, "key", closing)
		book()
		s.clock.Sync(time.Now(), 1, s.clock.Warp())
		s.lobby.refresh()
	}
	mux := http.NewServeMux()
	s.runsRoutes(mux)
	call := func(method, path, key string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		req := httptest.NewRequest(method, path, bytes.NewReader(b))
		if key != "" {
			req.Header.Set(secretHeader, key)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	// Day 0, with every airline on autopilot: the baseline.
	turn()
	if _, err := s.StopRun("nothing to stop"); err != errNoRun {
		t.Fatalf("stopping when no run is in progress: %v", err)
	}
	for _, bad := range []RunSetup{{Days: -1}, {Scoring: "luck"}, {Warp: 6000}, {Days: 2, Events: []PlannedEvent{{Day: 5, At: "10:00", Kind: "weather", Airport: "LHR"}}},
		{Events: []PlannedEvent{{Day: 1, At: "10:00", Kind: "weather"}}}, {Events: []PlannedEvent{{Day: 1, At: "25:00", Kind: "closure", Airport: "LHR"}}}, {Events: []PlannedEvent{{Day: 1, At: "10:00", Kind: "flood", Airport: "LHR"}}}} {
		if _, err := s.StartRun(ctx, bad); err == nil {
			t.Errorf("a run was started with %+v", bad)
		}
	}
	if s.RunNow() != nil {
		t.Fatal("a refused run is in progress")
	}

	airport := s.Manifest.Airports[0].IATA
	s.clock.Sync(time.Now(), 10*60, 30)
	windowBefore := s.Airline.WindowNow()
	run, err := s.StartRun(ctx, RunSetup{Name: "league", Days: 2, Warp: 120, Window: 90, Scoring: AgainstAutopilot, Events: []PlannedEvent{
		{Day: 1, At: "05:00", Kind: "weather", Airport: airport, Duration: 60, Factor: 0.5},
		{Day: 1, At: "20:00", Kind: "weather", Airport: airport, Duration: 60, Factor: 0.5},
		{Day: 2, At: "09:00", Kind: "groundstop", Airport: airport, Duration: 30},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if run.Day != 1 || run.Over || run.StartDay != s.today() || run.BeforeWarp != 30 || s.clock.Warp() != 120 || s.Airline.WindowNow() != 90*time.Second {
		t.Fatalf("the run at its start: day %d, over %v, pace %d from %d, %s to answer", run.Day, run.Over, s.clock.Warp(), run.BeforeWarp, s.Airline.WindowNow())
	}
	// The event for 05:00 was missed, the one for 20:00 is in the day,
	// and the one for day 2 waits.
	ev := run.Events
	if !strings.HasPrefix(ev[0].Result, "missed") || ev[1].Result == "" || strings.HasPrefix(ev[1].Result, "missed") || strings.HasPrefix(ev[1].Result, "not added") || ev[2].Result != "" {
		t.Fatalf("the planned events after the start: %q / %q / %q", ev[0].Result, ev[1].Result, ev[2].Result)
	}
	// The weather is in the world's day.
	found := false
	s.noc.mu.Lock()
	for _, e := range s.noc.events {
		if e.Kind == "weather" && e.Airport == airport && e.Start == 20*60 {
			found = true
		}
	}
	s.noc.mu.Unlock()
	if !found {
		t.Error("the weather planned for 20:00 is not in the day")
	}

	// A model takes a seat. It is first in the standings, and unranked
	// until a day of the run has closed.
	code := s.Manifest.Carriers[0].Designator
	if _, _, err := s.Airline.TakeAs(code, "Opus", airline.Model, "claude-opus-5-5"); err != nil {
		t.Fatal(err)
	}
	s.lobby.refresh()
	now := s.RunNow()
	if st := now.Standings; len(st) < 2 || st[0].Carrier != code || st[0].Kind != airline.Model || st[0].Model != "claude-opus-5-5" || st[0].Ranked || st[0].Days != 0 || st[0].BaselineDays != 1 {
		t.Fatalf("the standings with a seat taken and no day closed: %+v", now.Standings[0])
	}
	if w := s.World(); w.Run == nil || w.Run.Name != "league" || w.Run.Day != 1 || len(w.Seats) != 1 || w.Seats[0].Kind != airline.Model {
		t.Errorf("the world's own description: run %+v, seats %+v", w.Run, w.Seats)
	}

	// Midnight: day 2 of the run, and its event is added.
	turn()
	now = s.RunNow()
	if now == nil || now.Day != 2 || now.Events[2].Result == "" || strings.HasPrefix(now.Events[2].Result, "not added") {
		t.Fatalf("the run on its second day: %+v", now)
	}
	first := now.Standings[0]
	if first.Carrier != code || first.Days != 1 || !first.Ranked || first.Versus == nil || first.Revenue == 0 {
		t.Fatalf("the seat after 1 day of the run: %+v", first)
	}
	// Against autopilot is the run's margin less the baseline's.
	if d := *first.Versus - (first.Margin - first.Baseline); d < -1e-9 || d > 1e-9 || first.Value != *first.Versus {
		t.Errorf("against autopilot: %.4f, with a margin of %.4f and a baseline of %.4f", *first.Versus, first.Margin, first.Baseline)
	}
	if m := float64(first.Profit) / float64(first.Revenue); m-first.Margin > 1e-9 || first.Margin-m > 1e-9 {
		t.Errorf("the margin %.4f is not the profit %d over the revenue %d", first.Margin, first.Profit, first.Revenue)
	}
	// The book has the day with its holder, so a later baseline leaves
	// it out.
	s.econ.mu.Lock()
	days := s.econ.books[code].Days
	last := days[len(days)-1]
	s.econ.mu.Unlock()
	if last.Holder != "Opus" || last.Kind != airline.Model || days[0].Holder != "" || last.Score == 0 {
		t.Errorf("the book's days: the first held by %q, the last by %q (%s) with a score of %.1f", days[0].Holder, last.Holder, last.Kind, last.Score)
	}

	// A day of the run that is over takes no new event.
	if code, _ := call("POST", "/run/event", "key", PlannedEvent{Day: 1, At: "23:00", Kind: "groundstop", Airport: airport, Duration: 20}); code != http.StatusBadRequest {
		t.Errorf("an event planned for day 1 of a run on its day 2 answered %d", code)
	}

	// The run is in the world's state while it runs.
	if st := s.snapshot(); st.Run == nil || st.Run.Name != "league" || len(st.Run.Events) != 3 {
		t.Errorf("the state's run: %+v", st.Run)
	}

	// The midnight after day 2: the run is over, by itself.
	turn()
	if s.RunNow() != nil {
		t.Fatal("a run of 2 days is in progress on its third")
	}
	// The world has closed 3 days, and keeps the tables of the last 2.
	twoClosedDaysAreKept(t, s, seats, "key", code, firstDay)
	past := s.PastRuns()
	if len(past) != 1 || !past[0].Over || past[0].Why != "its 2 days were flown" || past[0].EndDay-past[0].StartDay != 2 || len(past[0].Standings) == 0 {
		t.Fatalf("the run as it is kept: %+v", past)
	}
	if st := past[0].Standings[0]; st.Carrier != code || st.Days != 2 || st.Holder != "Opus" {
		t.Errorf("the kept standings' first: %+v", st)
	}
	// The world has its pace and its time to answer back.
	if s.clock.Warp() != 30 || s.Airline.WindowNow() != windowBefore {
		t.Errorf("after the run the pace is %d and a seat has %s to answer; before it they were 30 and %s", s.clock.Warp(), s.Airline.WindowNow(), windowBefore)
	}
	if st := s.snapshot(); st.Run != nil || len(st.Runs) != 1 {
		t.Errorf("the state after the run: in progress %v, kept %d", st.Run != nil, len(st.Runs))
	}

	// Over HTTP a run is the operator's to start and to stop.
	if code, _ := call("POST", "/run/start", "", RunSetup{Name: "nobody's"}); code != http.StatusForbidden {
		t.Errorf("a run started with no key answered %d", code)
	}
	if code, _ := call("POST", "/run/start", "wrong", RunSetup{Name: "nobody's"}); code != http.StatusForbidden {
		t.Errorf("a run started with a wrong key answered %d", code)
	}
	if code, out := call("POST", "/run/start", "key", RunSetup{Name: "open", Scoring: ByProfit}); code != 200 || out["name"] != "open" {
		t.Fatalf("a run started with the key: %d %v", code, out)
	}
	// A baseline is of days on autopilot. The seat's 2 days in the first
	// run are not in its airline's, which has day 0 alone. An airline
	// that nobody took has all 3 days.
	for _, st := range s.RunNow().Standings {
		want := 3
		if st.Carrier == code {
			want = 1
		}
		if st.BaselineDays != want {
			t.Errorf("%s has a baseline of %d days, want %d", st.Carrier, st.BaselineDays, want)
		}
	}
	if code, out := call("POST", "/run/event", "key", PlannedEvent{Day: 1, At: "23:00", Kind: "groundstop", Airport: airport, Duration: 20}); code != 200 || len(out["events"].([]any)) != 1 {
		t.Errorf("an event planned for the run in progress: %d %v", code, out["events"])
	}
	if code, _ := call("POST", "/run/event", "key", PlannedEvent{Day: 1, At: "23:00", Kind: "groundstop"}); code != http.StatusBadRequest {
		t.Errorf("an event with no airport answered %d", code)
	}
	code2, list := call("GET", "/runs.json", "", nil)
	if code2 != 200 || list["run"] == nil || len(list["past"].([]any)) != 1 {
		t.Fatalf("the runs: %d %v", code2, list)
	}
	if p := list["past"].([]any)[0].(map[string]any); p["winner"] != "Opus at "+code || p["seats"] != float64(1) {
		t.Errorf("the kept run in the list: %v", p)
	}
	id := list["run"].(map[string]any)["id"].(string)
	if code, out := call("GET", "/run/"+id, "", nil); code != 200 || out["scoring"] != ByProfit {
		t.Errorf("the run by its id: %d %v", code, out["scoring"])
	}
	// A second model takes another airline and gives the seat back
	// before the run's first midnight. The run keeps it: it is in the
	// standings while the run goes on, and when the run is kept.
	other := s.Manifest.Carriers[1].Designator
	_, token, err := s.Airline.TakeAs(other, "Haiku", airline.Model, "claude-haiku-5-5")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.Release(other, token); err != nil {
		t.Fatal(err)
	}
	released := func(list []RunStanding) RunStanding {
		for _, st := range list {
			if st.Carrier == other {
				return st
			}
		}
		return RunStanding{}
	}
	if st := released(s.RunNow().Standings); st.Holder != "Haiku" || st.Kind != airline.Model || st.ReleasedDay != 1 || st.ReleasedAt == "" {
		t.Errorf("the standing of a seat released during the run: %+v", st)
	}
	if code, _ := call("POST", "/run/stop", "key", nil); code != 200 {
		t.Errorf("stopping the run answered %d", code)
	}
	if st := released(s.PastRuns()[0].Standings); st.Holder != "Haiku" || st.ReleasedDay != 1 {
		t.Errorf("the kept standing of a seat released during the run: %+v", st)
	}
	if st := s.snapshot(); len(st.Runs) != 2 || len(st.Runs[0].Released) != 1 {
		t.Errorf("the state keeps the run's released seats: %+v", st.Runs[0].Released)
	}
	if code, _ := call("POST", "/run/stop", "key", nil); code != http.StatusConflict {
		t.Errorf("stopping when none is in progress answered %d", code)
	}
	// With no run the list has the world's own day.
	if _, list := call("GET", "/runs.json", "", nil); list["run"] != nil || len(list["world"].([]any)) == 0 || len(list["past"].([]any)) != 2 {
		t.Errorf("the runs with none in progress: %v", list["run"])
	}
}
