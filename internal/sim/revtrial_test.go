package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// The most days that each arm of a trial may learn from, by hand. An
// arm of a trial that learns sells 70,000 flights' booking windows at
// most, the days that it learns from and the days that are measured
// together.
//
// A carrier of 2,330 flights has 70,000 / 2,330 = 30.04, which is 30
// days in all: 23 to learn from when 7 are measured, 16 when 14 are,
// and none when 30 are. A carrier of 4,222 flights has 16.6, which is
// 16 days: 9 when 7 are measured, 2 when 14 are, and none when 30 are.
// A carrier of 942 flights has 74 days, and 30 is the most that any
// carrier learns from. A carrier of 35,000 flights has 2 days: 1 to
// learn from when 1 is measured.
func TestTheDaysThatATrialMayLearnFrom(t *testing.T) {
	for _, c := range []struct{ flights, days, want int }{
		{2330, 7, 23}, {2330, 14, 16}, {2330, 30, 0},
		{4222, 7, 9}, {4222, 14, 2}, {4222, 30, 0},
		{942, 7, 30}, {942, 30, 30}, {35000, 1, 1}, {35001, 1, 0}, {0, 7, 30},
	} {
		if got := learnFits(c.flights, c.days, TrialWork); got != c.want {
			t.Errorf("a carrier of %d flights may learn from %d days when %d are measured, want %d", c.flights, got, c.days, c.want)
		}
	}
}

// A trial that teaches the forecaster. Every request goes through the
// world's own server, as a page's or a model's does.
//
// One carrier's day is filled after 9 days of burn-in, so each main
// cabin's record holds 10 departures. The plan that is tried sells
// nothing under Q: K, L, V, S and N are closed for the whole booking
// window.
//
// With learn 2, each arm first sells 2 days under its own plan and
// learns from them in its own copy of the carrier's records. Worked by
// hand for an arm under the plan:
//
//   - Its copy holds 12 departures of each main cabin, and the
//     carrier's own records hold 10. A cabin in front has a departure
//     for each day in which a traveller looked at it, so its copy holds
//     up to 2 more than the carrier's own.
//   - The last departure of each main cabin in its copy booked nothing
//     under Q.
//   - The carrier's own records, saved to a file, are the same file
//     before the trials and after them, byte for byte.
//
// Day 3 is the day that is measured. The same day, sold under the same
// plan from the carrier's own records, does not sell the same: that is
// the trial with no learning, which shows the plan's first effect only.
//
// The trial through the route is of the plan against itself. Both arms
// learn the same from the same travellers, on each day that they learn
// from and on the day that is measured, so the change is nothing, to
// the cent.
func TestATrialThatTeachesTheForecaster(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world, fills 10 days and sells 19 days of trials")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	dir := t.TempDir()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 9, StateFile: filepath.Join(dir, "state.json"), Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// The clock is at 00:00 before the world sells anything: see
	// TestTheRevenueDeskFromTheLeversToTheNextWindow.
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	flights := len(s.Flights[code])
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	// A trial needs no seat, so the requests carry no token.
	whatif := func(body map[string]any, into *RevTrial) (int, string) {
		t.Helper()
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("POST", "/carrier/"+code+"/rm/whatif", bytes.NewReader(b)))
		if rec.Code == 200 && into != nil {
			*into = RevTrial{}
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("the trial's answer: %v in %s", err, rec.Body.String())
			}
		}
		return rec.Code, rec.Body.String()
	}
	said := func(body string) string {
		var e struct {
			Error string `json:"error"`
		}
		json.Unmarshal([]byte(body), &e) //nolint:errcheck
		return e.Error
	}
	saved := func(m *rm.Memory, name string) []byte {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := m.Save(path); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	before := saved(s.rm, "before")
	low := func(w RevWindow) int {
		return w.Classes["K"] + w.Classes["L"] + w.Classes["V"] + w.Classes["S"] + w.Classes["N"]
	}
	strict := map[string]any{"name": "nothing under Q", "rules": []any{map[string]any{"floor": "Q"}}}

	// The trial through the route, of the plan against itself: 2 days
	// that each arm learns from, and 1 that is measured.
	var trial RevTrial
	if c, body := whatif(map[string]any{"plan": strict, "against": strict, "days": 1, "learn": 2}, &trial); c != 200 {
		t.Fatalf("a trial that learns: %d %s", c, body)
	}
	// The carrier is small, so 30 days fit beside the 1 that is
	// measured.
	most := min(TrialLearnDays, TrialWork/flights-1)
	if trial.Learn != 2 || trial.Days != 1 || trial.MostLearn != most || most != 30 {
		t.Errorf("the trial says that each arm learned from %d days of %d at most, and that %d were measured; want 2 of 30, and 1", trial.Learn, trial.MostLearn, trial.Days)
	}
	if took, err := time.ParseDuration(trial.Took); err != nil || took <= 0 {
		t.Errorf("the trial says that it took %q", trial.Took)
	}
	if !strings.Contains(trial.Note, "Each arm first sold 2 days under its own plan") || strings.Contains(trial.Note, "first effect") {
		t.Errorf("the trial's note: %s", trial.Note)
	}
	if low(trial.Trial) != 0 || low(trial.InForce) != 0 || trial.InForce.Flights != flights || trial.Trial.Flights != flights {
		t.Errorf("on the day that was measured the 2 arms sold %d and %d seats under Q, on %d and %d flights of %d", low(trial.InForce), low(trial.Trial), trial.InForce.Flights, trial.Trial.Flights, flights)
	}
	if trial.Fares.Mean != 0 || trial.Net.Mean != 0 || trial.InForce.Booked != trial.Trial.Booked || trial.InForce.Fares != trial.Trial.Fares || trial.InForce.Denied != trial.Trial.Denied || trial.Trial.Booked == 0 {
		t.Errorf("a plan against itself after 2 days of learning: a change of %.0f cents a day; %d bookings for %d against %d for %d", trial.Fares.Mean, trial.InForce.Booked, trial.InForce.Fares, trial.Trial.Booked, trial.Trial.Fares)
	}

	// An arm under the plan, sold again: the 2 days that it learns from
	// and the day that is measured. It is the route's arm.
	plan, err := seatWorld{s}.readPlan(code, json.RawMessage(`{"name": "nothing under Q", "rules": [{"floor": "Q"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	sub := &world.Manifest{Flights: append([]world.Flight(nil), s.Flights[code]...), Airports: s.Manifest.Airports, Carriers: s.Manifest.Carriers}
	today := s.today()
	learned, err := s.sellArm(ctx, code, sub, plan, nil, s.rm, today, 2, 1)
	if err != nil {
		t.Fatal(err)
	}
	if learned.mem == s.rm || len(learned.fares) != 1 {
		t.Fatalf("the arm that learns sold from the carrier's own records, or measured %d days", len(learned.fares))
	}
	if trial.Trial.Booked != learned.all.Booked || trial.Trial.Fares != learned.all.Fares {
		t.Errorf("the route's arm booked %d for %d cents, and the same arm sold again %d for %d", trial.Trial.Booked, trial.Trial.Fares, learned.all.Booked, learned.all.Fares)
	}
	under := func(c *rm.Cabin) int {
		n := 0
		for _, row := range c.Last() {
			for k, class := range c.Classes() {
				switch class {
				case "K", "L", "V", "S", "N":
					n += row[k]
				}
			}
		}
		return n
	}
	lowOwn, cabins := 0, 0
	for _, f := range s.Flights[code] {
		for comp := range host.Cabins(f, s.capacity) {
			key := rm.Key(code, f.Number, f.From, comp)
			own, copied := s.rm.Peek(key), learned.mem.Peek(key)
			if own == nil || copied == nil {
				t.Fatalf("%s%s from %s has no record of cabin %s", code, f.Number, f.From, comp)
			}
			cabins++
			if n := copied.Departures() - own.Departures(); n < 0 || n > 2 {
				t.Errorf("%s%s from %s, cabin %s: %d departures in the carrier's own record and %d in the arm's copy after 2 days", code, f.Number, f.From, comp, own.Departures(), copied.Departures())
			}
			if comp == "Y" {
				if own.Departures() != 10 || copied.Departures() != 12 {
					t.Fatalf("%s%s from %s: %d departures in the carrier's own record and %d in the arm's copy, want 10 and 12", code, f.Number, f.From, own.Departures(), copied.Departures())
				}
				lowOwn += under(own)
				if n := under(copied); n != 0 {
					t.Errorf("%s%s from %s: the last departure in the arm's copy booked %d under Q, and the plan sells nothing there", code, f.Number, f.From, n)
				}
			}
		}
	}
	if cabins < flights || lowOwn == 0 {
		t.Errorf("%d cabins of %d flights, and the carrier's own last departures booked %d under Q: the test needs some", cabins, flights, lowOwn)
	}

	// The same day under the same plan, from the carrier's own records:
	// the trial that does not learn.
	first, err := s.sellArm(ctx, code, sub, plan, nil, s.rm, today+2, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if first.mem != s.rm || len(first.fares) != 1 || first.all.Flights != learned.all.Flights || first.all.Seats != learned.all.Seats {
		t.Fatalf("the arm that does not learn: %d days, %d flights and %d seats against %d and %d", len(first.fares), first.all.Flights, first.all.Seats, learned.all.Flights, learned.all.Seats)
	}
	if low(first.all) != 0 {
		t.Errorf("the arm that does not learn sold %d seats under Q", low(first.all))
	}
	if first.fares[0] == learned.fares[0] && first.all.Booked == learned.all.Booked {
		t.Errorf("the day sold the same after 2 days of learning as with none: %d bookings for %.0f cents", first.all.Booked, first.fares[0])
	}
	t.Logf("the measured day under the plan: %d bookings for %d cents after 2 days of learning, and %d for %d with none", learned.all.Booked, learned.all.Fares, first.all.Booked, first.all.Fares)

	// The day that is measured is the day after the 2 that the arm
	// learns from. An arm that learns from the 2 days and measures none
	// leaves its copy of the records. Day 3, sold from that copy with no
	// learning, is the measured day of the arm above, to the cent.
	only, err := s.sellArm(ctx, code, sub, plan, nil, s.rm, today, 2, 0)
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.sellArm(ctx, code, sub, plan, nil, only.mem, today+2, 0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(only.fares) != 0 || next.mem != only.mem || len(next.fares) != 1 || next.fares[0] != learned.fares[0] || next.all.Booked != learned.all.Booked {
		t.Errorf("day 3 from the records that learned days 1 and 2 sold %v cents, and the arm that learns 2 days and measures 1 sold %v", next.fares, learned.fares)
	}

	// The bound. An arm may sell 2 days' worth of this carrier's
	// flights. With 1 day measured, 1 learning day fits, and 2 are
	// refused with what fits. With 2 days measured none fits.
	s.rev.work = 2 * flights
	if c, body := whatif(map[string]any{"plan": strict, "days": 1, "learn": 2}, nil); c != 400 || !strings.Contains(said(body), "with days 1 the most for "+code+" is 1") {
		t.Errorf("2 days of learning where 1 fits answered %d %s", c, body)
	}
	if c, body := whatif(map[string]any{"plan": strict, "days": 1, "learn": 1}, &trial); c != 200 || trial.Learn != 1 || trial.MostLearn != 1 {
		t.Errorf("1 day of learning where 1 fits answered %d, learn %d of %d: %s", c, trial.Learn, trial.MostLearn, body)
	}
	if c, body := whatif(map[string]any{"plan": strict, "days": 2, "learn": 1}, nil); c != 400 || !strings.Contains(said(body), "with days 2 the most for "+code+" is 0") {
		t.Errorf("1 day of learning beside 2 measured, where 2 days fit in all, answered %d %s", c, body)
	}
	// A trial that does not learn is as it was. It is not bounded by the
	// work, and it says what it does not show.
	s.rev.work = flights / 2
	var plain RevTrial
	if c, body := whatif(map[string]any{"plan": strict, "days": 1}, &plain); c != 200 {
		t.Fatalf("a trial with no learn, where not 1 day fits for a trial that learns: %d %s", c, body)
	}
	if plain.Learn != 0 || plain.MostLearn != 0 || plain.Days != 1 || !strings.Contains(plain.Note, "first effect") || low(plain.Trial) != 0 || plain.Trial.Booked == 0 {
		t.Errorf("a trial with no learn: learn %d of %d at most, %d bookings; note: %s", plain.Learn, plain.MostLearn, plain.Trial.Booked, plain.Note)
	}
	s.rev.work = TrialWork
	for _, n := range []int{-1, TrialLearnDays + 1} {
		if c, body := whatif(map[string]any{"plan": strict, "days": 1, "learn": n}, nil); c != 400 || !strings.Contains(said(body), "from 0 to 30") {
			t.Errorf("learn %d answered %d %s", n, c, body)
		}
	}

	// The carrier's own records are as they were before the trials.
	if after := saved(s.rm, "after"); !bytes.Equal(before, after) {
		t.Error("the trials changed the carrier's own records")
	}
}
