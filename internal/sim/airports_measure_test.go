package sim

import (
	"encoding/json"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// What the airports cost a day, on a world file. It is a measurement and
// holds the plan to nothing: run it with WHOLESKY_WORLD=world.json and -v.
// WHOLESKY_ROSTERS=1 staffs the day from the rosters, which takes 6 s more
// for each plan on the whole sky.
//
// Each day is built 2 times: with the airports and with none. The days
// are the day as the world draws it, a day with no weather, and a day
// with a storm over the busiest airport from 1400 for 4 hours that leaves
// 45 per cent of its rate. The figures are in docs/noc.md.
func TestWhatTheAirportsCostADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m world.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	if m.Replay != nil {
		day = m.Replay.Date
	}
	deps := map[string]int{}
	for _, f := range m.Flights {
		deps[f.From]++
	}
	var busiest world.Airport
	for _, a := range m.Airports {
		if deps[a.IATA] > deps[busiest.IATA] {
			busiest = a
		}
	}
	storm := []dayplan.Cell{{Name: "STORM", Lat: busiest.Lat, Lon: busiest.Lon, RadiusKM: 50, Start: 14 * 60, End: 18 * 60, Factor: 0.45, Airports: []string{busiest.IATA}}}
	days := []struct {
		name string
		opts dayplan.Options
	}{
		{"the day as drawn", dayplan.Options{}},
		{"a day with no weather", dayplan.Options{Calm: true}},
		{"a storm over " + busiest.IATA, dayplan.Options{Weather: storm}},
	}
	for _, d := range days {
		for _, off := range []bool{true, false} {
			opts := d.opts
			opts.MinTurn, opts.NoAirports = minTurn, off
			if os.Getenv("WHOLESKY_ROSTERS") != "" {
				opts.Staff = workforce.New(&m, day, nil)
			}
			started := time.Now()
			p := dayplan.BuildWith(&m, day, delayFor, opts)
			took := time.Since(started)
			var n, dep15, arr15, cancelled, depMin, arrMin, queued, queueMin, held, holdMin, longest int
			var nightCancelled, nightHeld, nightMin int
			byAirport := map[string]int{}
			for _, f := range m.Flights {
				pf := p.Of(f)
				if pf.ForCurfew() {
					nightCancelled++
				}
				if pf.Cancelled {
					cancelled++
					continue
				}
				if pf.Curfew > 0 {
					nightHeld++
					nightMin += pf.Curfew
				}
				n++
				if pf.DepDelay <= 15 {
					dep15++
				}
				if pf.ArrDelay <= 15 {
					arr15++
				}
				depMin += max(pf.DepDelay, 0)
				arrMin += max(pf.ArrDelay, 0)
				if pf.Queue > 0 {
					queued++
					queueMin += pf.Queue
				}
				if pf.Hold > 0 {
					held++
					holdMin += pf.Hold
				}
				longest = max(longest, pf.Queue+pf.Hold)
				byAirport[f.From] += pf.Queue + pf.Hold
			}
			with := "with the airports"
			if off {
				with = "with no airports"
			}
			t.Logf("%s, %s (%v): %d flights fly, %d cancelled; within 15 minutes %.2f%% leave and %.2f%% land; mean delay %.2f out and %.2f in; %d wait %d minutes in the queue, %d are held %d minutes at the gate, the longest %d",
				d.name, with, took.Round(time.Millisecond), n, cancelled, 100*float64(dep15)/float64(n), 100*float64(arr15)/float64(n),
				float64(depMin)/float64(n), float64(arrMin)/float64(n), queued, queueMin, held, holdMin, longest)
			if off {
				continue
			}
			t.Logf("    the night rules cancel %d flights and hold %d for %d minutes", nightCancelled, nightHeld, nightMin)
			// The airports worked again in the day with 1 flight changed,
			// which is what a turn of the world's loop pays.
			was := map[string]dayplan.Flight{}
			nightAt := map[string]int{}
			for _, f := range m.Flights {
				pf := p.Of(f)
				was[dayplan.Key(f)] = pf
				if pf.ForCurfew() {
					nightAt[strings.Fields(pf.Reason)[2]]++
				}
			}
			t.Logf("    the night rules by airport: %v", nightAt)
			p.Update(m.Flights[0], func(*dayplan.Flight) {})
			again := time.Now()
			changed := p.Surface(&m, 12*60)
			t.Logf("    the airports worked again at 1200 in %v, %d flights changed", time.Since(again).Round(time.Millisecond), len(changed))
			for _, f := range changed[:min(6, len(changed))] {
				t.Logf("      %s %s-%s %d: was %+v", dayplan.Key(f), f.From, f.To, f.DepMin, was[dayplan.Key(f)])
				t.Logf("      %s %s-%s %d:  is %+v", dayplan.Key(f), f.From, f.To, f.DepMin, p.Of(f))
			}
			var aps []string
			for ap := range byAirport {
				aps = append(aps, ap)
			}
			sort.Slice(aps, func(i, j int) bool { return byAirport[aps[i]] > byAirport[aps[j]] })
			for _, ap := range aps[:min(5, len(aps))] {
				normal, _ := p.RunwayRate(ap, 0)
				t.Logf("    %s: %d minutes, %d departures a day, %.0f an hour", ap, byAirport[ap], deps[ap], normal)
			}
		}
	}
}
