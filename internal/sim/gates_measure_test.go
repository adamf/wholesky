package sim

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// What the gates and the de-icing cost a day, on a world file. It is a
// measurement and holds the plan to nothing: run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_ROSTERS=1 staffs the day from
// the rosters.
//
// Each day is built 2 times: with the airports and with none. The days
// are a day with no weather, the day as the world draws it in the autumn
// and in the winter, and a day with snow over the busiest airport from
// 1400 for 4 hours that leaves 60 per cent of its rate. A system that the
// world draws says no kind, and brings snow to the airports under it that
// are cold enough on the day. The plan of a recorded day has no weather of
// its own, and no drawn system: the record's delays have the de-icing of
// that day. The snow is added to it, as a seat adds weather to a day. The
// figures are in docs/noc.md.
func TestWhatTheGatesAndTheDeIcingCostADayOnAWorld(t *testing.T) {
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
	autumn := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	if m.Replay != nil {
		autumn = m.Replay.Date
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
	snow := []dayplan.Cell{{Name: "SNOW", Lat: busiest.Lat, Lon: busiest.Lon, RadiusKM: 50, Start: 14 * 60, End: 18 * 60, Factor: 0.6, Airports: []string{busiest.IATA}, Kind: dayplan.KindSnow}}
	days := []struct {
		name string
		day  time.Time
		opts dayplan.Options
	}{
		{"a day with no weather", autumn, dayplan.Options{Calm: true}},
		{"the day as drawn", autumn, dayplan.Options{}},
		{"snow over " + busiest.IATA, autumn, dayplan.Options{Weather: snow}},
	}
	if m.Replay == nil {
		// 2 days of winter. On 24 January 2027 the world draws 2 warm
		// systems, and on 22 January a cold one over Amsterdam.
		for _, d := range []int{24, 22} {
			days = append(days, struct {
				name string
				day  time.Time
				opts dayplan.Options
			}{fmt.Sprintf("the day as drawn on %d January", d), time.Date(2027, 1, d, 0, 0, 0, 0, time.UTC), dayplan.Options{}})
		}
	}
	for _, d := range days {
		for _, off := range []bool{true, false} {
			opts := d.opts
			opts.MinTurn, opts.NoAirports = minTurn, off
			if os.Getenv("WHOLESKY_ROSTERS") != "" {
				opts.Staff = workforce.New(&m, d.day, nil)
			}
			started := time.Now()
			p := dayplan.BuildWith(&m, d.day, delayFor, opts)
			if m.Replay != nil && d.opts.Weather != nil {
				p.Inject(&m, d.opts.Weather, nil, -1)
			}
			took := time.Since(started)
			var n, dep15, arr15, cancelled, depMin, arrMin, waits, waitMin, longest, remote, iced, iceMin, twice, longestIce int
			var wideWaits, wideWaitMin, icings int
			var iceCost int64
			gateAt, iceAt := map[string]int{}, map[string]int{}
			for _, f := range m.Flights {
				pf := p.Of(f)
				if pf.Cancelled {
					cancelled++
					continue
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
				if pf.GateWait > 0 {
					waits++
					waitMin += pf.GateWait
					longest = max(longest, pf.GateWait)
					gateAt[f.Carrier+" at "+f.To] += pf.GateWait
					if dayplan.GateSizeOf(f.Equipment, f.Seats) == dayplan.GateWide {
						wideWaits++
						wideWaitMin += pf.GateWait
					}
				}
				icings += pf.DeIced
				iceCost += deIceCost(f, pf)
				if pf.Remote {
					remote++
				}
				if pf.DeIce > 0 {
					iced++
					iceMin += pf.DeIce
					longestIce = max(longestIce, pf.DeIce)
					iceAt[f.From] += pf.DeIce
				}
				if pf.DeIced > 1 {
					twice++
				}
			}
			with := "with the airports"
			if off {
				with = "with no airports"
			}
			cells, _, sum := p.Picture()
			t.Logf("%s, %s (%v, %d weather systems): %d flights fly, %d cancelled; within 15 minutes %.2f%% leave and %.2f%% land; mean delay %.2f out and %.2f in",
				d.name, with, took.Round(time.Millisecond), len(cells), n, cancelled, 100*float64(dep15)/float64(n), 100*float64(arr15)/float64(n), float64(depMin)/float64(n), float64(arrMin)/float64(n))
			if off {
				if waits != 0 || iced != 0 {
					t.Errorf("with no airports %d flights wait for a gate and %d are de-iced", waits, iced)
				}
				continue
			}
			t.Logf("    %d arrivals wait %d minutes for a gate, the longest %d, and %d go to a remote stand; %d departures are de-iced in %d minutes, the longest %d, and %d of them more than 1 time; the day's count: %+v",
				waits, waitMin, longest, remote, iced, iceMin, longestIce, twice, sum)
			t.Logf("    of the arrivals that wait, %d are of wide-body aircraft, and wait %d minutes; the departures are de-iced %d times for $%d", wideWaits, wideWaitMin, icings, iceCost/100)
			if sum.GateWaits != waits || sum.GateWaitMin != waitMin || sum.DeIced != iced || sum.DeIceMin != iceMin {
				t.Errorf("the day's count is not the count of the flights: %+v", sum)
			}
			for _, c := range cells {
				snows := 0
				for _, ap := range c.Airports {
					if on, _ := p.DeIcing(ap, c.Start); on {
						snows++
					}
				}
				t.Logf("    %s from %d to %d, %.2f of the rate, over %d airports: de-icing at %d of them; drawn %v, with air of %+.1f degrees from the mean of the month", c.Name, c.Start, c.End, c.Factor, len(c.Airports), snows, c.Drawn, c.Air)
			}
			top := func(by map[string]int, what string) {
				var keys []string
				for k := range by {
					keys = append(keys, k)
				}
				sort.Slice(keys, func(i, j int) bool {
					if by[keys[i]] != by[keys[j]] {
						return by[keys[i]] > by[keys[j]]
					}
					return keys[i] < keys[j]
				})
				for _, k := range keys[:min(5, len(keys))] {
					t.Logf("    %s: %d minutes of %s", k, by[k], what)
				}
			}
			top(gateAt, "wait for a gate")
			top(iceAt, "de-icing")
			// The airports worked again with nothing changed leave the day
			// as it is.
			was := map[string]dayplan.Flight{}
			for _, f := range m.Flights {
				was[dayplan.Key(f)] = p.Of(f)
			}
			p.Update(m.Flights[0], func(*dayplan.Flight) {})
			again := time.Now()
			changed := p.Surface(&m, -1)
			for _, f := range changed[:min(8, len(changed))] {
				t.Logf("      %s %s-%s %d %s: was %+v", dayplan.Key(f), f.From, f.To, f.DepMin, f.Tail, was[dayplan.Key(f)])
				t.Logf("      %s %s-%s %d %s:  is %+v", dayplan.Key(f), f.From, f.To, f.DepMin, f.Tail, p.Of(f))
			}
			began, gaveUp := p.SurfacePasses()
			t.Logf("    the airports worked again in %v: %d flights changed; they began again %d times and gave up %d times", time.Since(again).Round(time.Millisecond), len(changed), began, gaveUp)
			if len(changed) != 0 || gaveUp != 0 {
				t.Errorf("%s: the airports worked again changed %d flights and gave up %d times", d.name, len(changed), gaveUp)
			}
		}
	}
	// The counts of gates: the carriers with the most at 1 airport.
	p := dayplan.BuildWith(&m, autumn, delayFor, dayplan.Options{Calm: true, MinTurn: minTurn})
	type row struct {
		who   string
		gates int
	}
	var rows []row
	total, groups, ones, wideGates, wideGroups := 0, 0, 0, 0, 0
	seen := map[string]bool{}
	for _, f := range m.Flights {
		who := f.Carrier + " at " + f.To
		if seen[who] {
			continue
		}
		seen[who] = true
		if n := p.Gates(f.Carrier, f.To); n > 0 {
			rows = append(rows, row{who, n})
			total += n
			groups++
			if _, wide := p.GatesBySize(f.Carrier, f.To); wide > 0 {
				wideGates += wide
				wideGroups++
			}
			if n == 2 {
				ones++
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].gates != rows[j].gates {
			return rows[i].gates > rows[j].gates
		}
		return rows[i].who < rows[j].who
	})
	t.Logf("the schedule gives %d gates to %d carriers at airports; %d of those have 2 gates, for 1 aircraft at a time; %d of the gates are wide-body gates, of %d carriers at airports", total, groups, ones, wideGates, wideGroups)
	for _, r := range rows[:min(8, len(rows))] {
		t.Logf("    %s: %d gates", r.who, r.gates)
	}
}
