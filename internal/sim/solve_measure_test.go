package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/recovery"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// fillParties is the passengers of a carrier's day for a measure of a
// world that has no bookings. Each flight has passengers in 85 of 100 of
// its seats, in parties of 4. 14 parties in 100 connect off an arrival of
// the carrier that lands from 45 to 180 minutes before the flight leaves,
// when that arrival has seats: the share is the one of the carriers'
// counters (internal/host). A passenger pays 50 dollars and 12 cents a
// kilometre for a flight. The fill is the measure's own.
func fillParties(flights []world.Flight) []recovery.Party {
	order := append([]world.Flight(nil), flights...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].DepMin < order[j].DepMin })
	into := map[string][]world.Flight{}
	for _, f := range order {
		into[f.To] = append(into[f.To], f)
	}
	fare := func(f world.Flight) int64 { return 4 * int64(5000+12*f.KM) }
	used := map[string]int{}
	var out []recovery.Party
	for _, f := range order {
		key := dayplan.Key(f)
		for k := 0; used[key]+4 <= f.Seats*85/100; k++ {
			pt := recovery.Party{ID: key + "#" + strconv.Itoa(k), Count: 4, Fare: fare(f), Legs: []string{key}}
			if h := seedOf(key, strconv.Itoa(k)); h%100 < 14 {
				var from []world.Flight
				for _, g := range into[f.From] {
					if g.ArrMin+45 <= f.DepMin && g.ArrMin+180 >= f.DepMin && g.From != f.To && used[dayplan.Key(g)]+4 <= g.Seats {
						from = append(from, g)
					}
				}
				if len(from) > 0 {
					g := from[int(h/100)%len(from)]
					used[dayplan.Key(g)] += 4
					pt.Legs, pt.Fare = []string{dayplan.Key(g), key}, pt.Fare+fare(g)
				}
			}
			used[key] += 4
			out = append(out, pt)
		}
	}
	return out
}

// measureSim is a world of 1 day with no carrier's systems: the plan of
// the day, the rosters, and the desks of the carriers.
func measureSim(m *world.Manifest, day time.Time, opts dayplan.Options) *Sim {
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{}, Workforce: wf, Flights: map[string][]world.Flight{}, airports: map[string]world.Airport{},
		Airline: airline.New(time.Second), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, c := range m.Carriers {
		s.carriers[c.Designator] = c
	}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	for _, f := range m.Flights {
		s.Flights[f.Carrier] = append(s.Flights[f.Carrier], f)
	}
	opts.Staff, opts.MinTurn = wf, minTurn
	s.fate = dayplan.BuildWith(m, day, delayFor, opts)
	s.Ledger, s.BookingDate, s.seatsFeed = revenue.New(), day, map[string]int{}
	for _, f := range m.Flights {
		s.seatsFeed[revenue.Key(f.Carrier, f.Number, f.From)] = f.Seats * 85 / 100
	}
	return s
}

// What the desk that solves the day does to a day that breaks, on a
// world file. It is a measurement and holds the plan to nothing: run it
// with WHOLESKY_WORLD=world.json and -v. The days are a winter system
// over Chicago O'Hare from 1400 to 2000, the day as the world draws it
// (WHOLESKY_FLOW_DAY names its date), a hub that is closed from 1400 to
// 1700 with 1 hour of warning, and a morning with 10 aircraft of 1
// carrier out of place. WHOLESKY_BREAK names the days to fly: winter,
// drawn, closure and morning. WHOLESKY_SOLVE_MS is the time that the
// solver has for a plan, 20 seconds with nothing set.
//
// Each day is flown 2 times for 1 carrier, the one with the most flights
// at the airport of the event: with the desks as they were, and with the
// desk that solves the day beside them. The other carriers have no desk
// in either. The passengers are the fill of fillParties. The figures are
// in docs/noc.md.
func TestWhatTheDeskThatSolvesTheDayDoesOnAWorld(t *testing.T) {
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
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	if v := os.Getenv("WHOLESKY_FLOW_DAY"); v != "" {
		if day, err = time.Parse("2006-01-02", v); err != nil {
			t.Fatal(err)
		}
	}
	if m.Replay != nil {
		day = m.Replay.Date
	}
	limit := 20 * time.Second
	if v, err := strconv.Atoi(os.Getenv("WHOLESKY_SOLVE_MS")); err == nil && v > 0 {
		limit = time.Duration(v) * time.Millisecond
	}
	// The carrier with the most flights at an airport, and the airport
	// with the most departures of a carrier.
	most := func(iata string) string {
		n := map[string]int{}
		for _, f := range m.Flights {
			if (f.From == iata || f.To == iata) && f.Operator == "" {
				n[f.Carrier]++
			}
		}
		best := ""
		for c, k := range n {
			if best == "" || k > n[best] || (k == n[best] && c < best) {
				best = c
			}
		}
		return best
	}
	hubOf := func(code string) string {
		n := map[string]int{}
		for _, f := range m.Flights {
			if f.Carrier == code {
				n[f.From]++
			}
		}
		best := ""
		for a, k := range n {
			if best == "" || k > n[best] || (k == n[best] && a < best) {
				best = a
			}
		}
		return best
	}
	ord := s2airport(&m, "ORD")
	type broken struct {
		name    string
		carrier string
		opts    dayplan.Options
		start   func(s *Sim)
		at      int
		event   func(s *Sim)
	}
	var days []broken
	want := os.Getenv("WHOLESKY_BREAK")
	if ord.IATA != "" && (want == "" || strings.Contains(want, "winter")) {
		winter := []dayplan.Cell{{Name: "ORDW", Lat: ord.Lat, Lon: ord.Lon, RadiusKM: 50, Start: 14 * 60, End: 20 * 60, Factor: 0.4, Airports: []string{"ORD"}, Kind: dayplan.KindSnow}}
		days = append(days, broken{name: "a winter system over ORD from 1400 to 2000 at 0.4, known when the day begins", carrier: most("ORD"), at: -1,
			start: func(s *Sim) { s.fate.Inject(&m, winter, nil, -1) }})
	}
	if m.Replay == nil && (want == "" || strings.Contains(want, "drawn")) {
		days = append(days, broken{name: "the day as the world draws it", carrier: most("MCO"), at: -1})
	}
	if want == "" || strings.Contains(want, "closure") {
		code := most(ord.IATA)
		if ord.IATA == "" {
			code = m.Carriers[0].Designator
		}
		hub := hubOf(code)
		days = append(days, broken{name: fmt.Sprintf("%s closed from 1400 to 1700, known at 1300", hub), carrier: code, at: 13 * 60,
			event: func(s *Sim) {
				s.fate.Inject(&m, nil, []dayplan.GroundStop{{Airport: hub, Start: 14 * 60, End: 17 * 60, Departures: true}}, 13*60)
			}})
	}
	if want == "" || strings.Contains(want, "morning") {
		code := most(ord.IATA)
		if ord.IATA == "" {
			code = m.Carriers[0].Designator
		}
		// 10 aircraft of the carrier begin the day where their first leg
		// lands: the first 10 tails, by name, with 4 legs or more.
		legs := map[string][]world.Flight{}
		for _, f := range m.Flights {
			if f.Carrier == code {
				legs[f.Tail] = append(legs[f.Tail], f)
			}
		}
		var tails []string
		for tail, l := range legs {
			if len(l) >= 4 {
				tails = append(tails, tail)
			}
		}
		sort.Strings(tails)
		starts := map[string]string{}
		for _, tail := range tails[:min(10, len(tails))] {
			l := legs[tail]
			sort.SliceStable(l, func(i, j int) bool { return l[i].DepMin < l[j].DepMin })
			starts[code+"/"+tail] = l[0].To
		}
		days = append(days, broken{name: fmt.Sprintf("10 aircraft of %s begin the day where their first leg lands", code), carrier: code, at: -1, opts: dayplan.Options{Starts: starts}})
	}
	ctx := context.Background()
	for _, d := range days {
		code := d.carrier
		t.Logf("%s; the carrier is %s, the date %s", d.name, code, day.Format("2006-01-02"))
		for _, solver := range []bool{false, true} {
			started := time.Now()
			s := measureSim(&m, day, d.opts)
			s.rec.off, s.rec.limit = !solver, limit
			// The measure has the desk solve by itself, which a carrier
			// sets with auto=on.
			s.rec.policy = map[string]airline.RecoveryPolicy{code: {Passengers: 1, Cost: 1, Morning: 1, Cancels: recoveryCancels, Auto: true}}
			parties := fillParties(s.flying(code))
			s.rec.parties = func(string) []recovery.Party { return parties }
			if d.start != nil {
				d.start(s)
			}
			idle := func() {
				for wait := time.Now().Add(worldWait); s.desksBusy.Load() > 0 && time.Now().Before(wait); {
					time.Sleep(10 * time.Millisecond)
				}
			}
			var first *airline.RecoveryPlan
			// The ferries that the plan of the day refused for their pilots,
			// in the plans that the desk carried out: the plans with one,
			// the ferries, and of them those of an aircraft that had flown
			// a leg of the day. counted is the last plan that was read.
			var counted *airline.RecoveryPlan
			noPilots := [3]int{}
			for at := 0; at < 24*60; at += 30 {
				s.clock.Sync(time.Now(), float64(at), 0)
				if d.event != nil && at == d.at {
					d.event(s)
				}
				s.fate.Surface(&m, at)
				if solver && s.recoveryDue(code, at) {
					s.solveDay(ctx, code, "")
					if first == nil {
						first = s.rec.last[code]
					}
					if last := s.rec.last[code]; last != nil && last != counted && last.Done != nil {
						counted = last
						flown := map[string]bool{}
						for _, tl := range s.fate.Fleet(&m, code, at) {
							flown[tl.Tail] = tl.Since >= 0
						}
						in := 0
						for _, step := range last.Done.Steps {
							if tail, ok := strings.CutPrefix(step, "no ferry "); ok && strings.Contains(step, ": no crew is with ") {
								in++
								noPilots[1]++
								t.Logf("      refused for its pilots at %04d: %s", at/60*100+at%60, step)
								if flown[strings.SplitN(tail, " ", 2)[0]] {
									noPilots[2]++
								}
							}
						}
						if in > 0 {
							noPilots[0]++
						}
					}
				}
				for _, f := range s.flying(code) {
					if w := f.DepMin - 150; (w > at-30 && w <= at) || (at == 0 && w <= 0) {
						if a := s.fate.Of(f); a.Cancelled && strings.HasPrefix(a.Reason, "crew") {
							s.askCrew(ctx, f, a)
						}
						if s.fate.Of(f).NoAircraft() {
							s.askAircraft(ctx, f)
						}
					}
				}
				if at%60 == 0 && at > 0 {
					s.positionForTomorrow(ctx, code)
				}
				idle()
			}
			s.fate.Surface(&m, 24*60)
			cancelled, flown, delay := 0, 0, 0
			for _, f := range s.flying(code) {
				switch a := s.fate.Of(f); {
				case a.Off:
				case a.Cancelled:
					cancelled++
				default:
					flown++
					delay += max(a.DepDelay, 0)
				}
			}
			_, _, sum := s.fate.Picture()
			opt, _ := s.solveOptions(code, nil)
			asFlown := s.dayAsFlown(code, opt)
			who := "the desks as they were"
			if solver {
				who = "with the desk that solves the day"
			}
			t.Logf("  %s (%s): %d flights fly and %d are cancelled (all carriers %d), %d minutes of delay out; passengers: %d of %d have no seat today, %d miss a connection, %d are moved, %d minutes of delay; %d aircraft end the day out of place, %d ferries; the solver's sum of the day as flown is $%d",
				who, time.Since(started).Round(time.Second), flown, cancelled, sum.Cancelled, delay, asFlown.Count.NoSeat, 4*len(parties), asFlown.Count.Missed, asFlown.Count.Moved, asFlown.Count.PaxDelayMin,
				len(s.fate.Strays(&m, code)), len(s.fate.Ferries(code)), asFlown.Cost.Total()/100)
			var lines []string
			for _, l := range asFlown.Cost.Lines() {
				lines = append(lines, fmt.Sprintf("%s $%d", l.Name, l.Cost/100))
			}
			t.Logf("      the solver's lines: %s", strings.Join(lines, ", "))
			func() {
				defer func() {
					if r := recover(); r != nil {
						t.Logf("      the scorecard is not worked out in this world: %v", r)
					}
				}()
				sc := seatWorld{s}.scoreAt(code, dayEnd)
				var names []string
				for name := range sc.Costs {
					names = append(names, name)
				}
				sort.Strings(names)
				lines = lines[:0]
				var total int64
				for _, name := range names {
					if sc.Costs[name] != 0 {
						lines = append(lines, fmt.Sprintf("%s $%d", name, sc.Costs[name]/100))
						total += sc.Costs[name]
					}
				}
				t.Logf("      the scorecard: flown %d, cancelled %d, costs $%d: %s", sc.Flown, sc.Cancelled, total/100, strings.Join(lines, ", "))
			}()
			if solver {
				t.Logf("      the desk made %d plans and carried out %d, with %d moves that it chose; the solver worked %s in all", s.rec.plans, s.rec.taken, s.rec.moves, s.rec.solveTime.Round(time.Millisecond))
				t.Logf("      %d plans that were carried out had a ferry that the day refused for its pilots: %d ferries, %d of them of an aircraft that had flown a leg of the day", noPilots[0], noPilots[1], noPilots[2])
				if first != nil {
					t.Logf("      the first plan, at %s: %d flights, %d aircraft, %d passengers; the day at $%d with no move and $%d under the plan, bound $%d; cancelled %d to %d, no seat %d to %d, missed %d to %d; %d ms, stopped %v; choice %s",
						first.At, first.Flights, first.Aircraft, first.Passengers, first.Before/100, first.Cost/100, first.Bound/100, first.BeforeCount.Cancelled, first.Count.Cancelled,
						first.BeforeCount.NoSeat, first.Count.NoSeat, first.BeforeCount.Missed, first.Count.Missed, first.SolveMS, first.Stopped, first.Choice)
					if first.Done != nil {
						t.Logf("      carried out: %d legs with another aircraft, %d cancelled, %d held, %d ferries, %d refused; the day then, by the solver's count: $%d, cancelled %d, no seat %d, missed %d, moved %d",
							first.Done.Swapped, first.Done.Cancelled, first.Done.Held, first.Done.Ferried, first.Done.Refused, first.Done.ThenCost/100, first.Done.Then.Cancelled, first.Done.Then.NoSeat, first.Done.Then.Missed, first.Done.Then.Moved)
					}
				}
			}
		}
	}
}

func s2airport(m *world.Manifest, iata string) world.Airport {
	for _, a := range m.Airports {
		if a.IATA == iata {
			return a
		}
	}
	return world.Airport{}
}
