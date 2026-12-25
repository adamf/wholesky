package sim

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// flowFigures is the figures of 1 day for the measure of flow management.
type flowFigures struct {
	fly, cancelled, dep15, arr15, depMin, arrMin int
	// held is the flights that flow management holds, heldMin their
	// minutes, seatMin the minutes multiplied by the seats of each flight,
	// and routeMin the minutes of flying that routes add.
	held, heldMin, longest, seatMin, routed, routeMin int
}

func measureFlow(p *dayplan.Plan, m *world.Manifest) flowFigures {
	var x flowFigures
	for _, f := range m.Flights {
		a := p.Of(f)
		if a.Cancelled {
			x.cancelled++
			continue
		}
		x.fly++
		if a.DepDelay <= 15 {
			x.dep15++
		}
		if a.ArrDelay <= 15 {
			x.arr15++
		}
		x.depMin += max(a.DepDelay, 0)
		x.arrMin += max(a.ArrDelay, 0)
		if a.ATFM > 0 {
			x.held++
			x.heldMin += a.ATFM
			x.longest = max(x.longest, a.ATFM)
			x.seatMin += a.ATFM * max(f.Seats, 1)
		}
		if a.Route > 0 {
			x.routed++
			x.routeMin += a.Route
		}
	}
	return x
}

func (x flowFigures) String() string {
	n := float64(max(x.fly, 1))
	return fmt.Sprintf("%d fly, %d cancelled; within 15 minutes %.2f%% leave and %.2f%% land; mean delay %.2f out and %.2f in; flow management holds %d flights for %d minutes (the longest %d, %d seat-minutes); routes add %d minutes to %d flights",
		x.fly, x.cancelled, 100*float64(x.dep15)/n, 100*float64(x.arr15)/n, float64(x.depMin)/n, float64(x.arrMin)/n, x.held, x.heldMin, x.longest, x.seatMin, x.routeMin, x.routed)
}

// deskDay is what the flow desks do in a day, at the plan: for each
// flight, 2 hours before it leaves, the rule of askEDCT and of askRoute.
// On autopilot a desk routes a flight out of an airspace flow program,
// or holds a flight of a reroute on the ground, when that lands the
// flight sooner. With exchange, each desk also makes the exchange of
// slots that its rule finds for the flight, as a seat that takes each.
//
// The airports are worked each 30 minutes, as the day goes on: a flight
// that leaves at another time moves the queues for the pads, the runways
// and the gates. from is the minute at which the event of the day was
// added, or -1: a desk hears of a flight that is then less than 2 hours
// from its gate at that minute.
//
// It returns the counts of the exchanges, of the exchanges that the plan
// did not make because they harm a flight, of the flights routed out of
// an airspace flow program, and of the flights that wait on the ground
// in place of a required reroute.
func deskDay(p *dayplan.Plan, m *world.Manifest, from int, exchange bool) (subs, refused, routedOut, grounded int) {
	order := append([]world.Flight(nil), m.Flights...)
	sort.SliceStable(order, func(i, j int) bool { return order[i].DepMin < order[j].DepMin })
	stepped := -1
	for _, f := range order {
		now := max(f.DepMin-slotBefore, from)
		if now/30 > stepped {
			stepped = now / 30
			p.Surface(m, now)
		}
		a := p.Of(f)
		switch {
		case a.Cancelled:
		case a.CTOT > 0 && a.Program != "":
			if o, ok := p.Offer(m, f, now); ok && o.Kind == dayplan.KindAFP && o.CanAround && o.Now == dayplan.RouteGround && o.Around < a.ATFM {
				if _, err := p.Answer(m, f, dayplan.RouteAround, now); err == nil {
					routedOut++
				}
				continue
			}
			if best, ok := p.BestSub(m, f, seatsOf, now); ok && exchange {
				_, err := p.Substitute(m, best.Up, best.Down, now)
				var no *dayplan.RefusedError
				switch {
				case err == nil:
					subs++
				case errors.As(err, &no):
					refused++
				}
			}
		case a.Route > 0:
			if o, ok := p.Offer(m, f, now); ok && o.Kind == dayplan.KindReroute && o.Ground < o.Around {
				if _, err := p.Answer(m, f, dayplan.RouteGround, now); err == nil {
					grounded++
				}
			}
		}
	}
	p.Surface(m, max(order[len(order)-1].DepMin-slotBefore, from))
	return subs, refused, routedOut, grounded
}

// What flow management costs a day, on a world file. It is a measurement
// and holds the plan to nothing: run it with WHOLESKY_WORLD=world.json
// and -v. WHOLESKY_ROSTERS=1 staffs the day from the rosters.
// WHOLESKY_FLOW_DAY=2027-01-15 is the date of the day.
//
// The days are a day with no weather, the day as the world draws it, a
// day with a winter system over Chicago O'Hare that is known when the day
// begins, the same system with 30 minutes of warning, and a day with a
// line of storms across the routes from New York to Florida, as an
// airspace flow program and as a required reroute. Each day with a
// program is measured 3 times: as the command centre issues it, after the
// flow desks of all carriers did what they do on autopilot, and after
// desks that also make each exchange of slots that their rule finds. On a
// recorded day each event is added to the record. The figures are in
// docs/noc.md.
func TestWhatFlowManagementCostsADayOnAWorld(t *testing.T) {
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
	day := time.Date(2027, 1, 15, 0, 0, 0, 0, time.UTC)
	if v := os.Getenv("WHOLESKY_FLOW_DAY"); v != "" {
		if day, err = time.Parse("2006-01-02", v); err != nil {
			t.Fatal(err)
		}
	}
	if m.Replay != nil {
		day = m.Replay.Date
	}
	var ord world.Airport
	for _, a := range m.Airports {
		if a.IATA == "ORD" {
			ord = a
		}
	}
	if ord.IATA == "" {
		t.Skip("the world has no Chicago O'Hare")
	}
	winter := []dayplan.Cell{{Name: "ORDW", Lat: ord.Lat, Lon: ord.Lon, RadiusKM: 50, Start: 14 * 60, End: 20 * 60, Factor: 0.4, Airports: []string{"ORD"}, Kind: dayplan.KindSnow}}
	// The line of storms: a circle of 250 km off the coast of the
	// Carolinas, on the paths from New York to Florida.
	storms := dayplan.Area{Lat: 33.5, Lon: -78, RadiusKM: 250}
	days := []struct {
		name  string
		opts  dayplan.Options
		cells []dayplan.Cell
		flows []dayplan.Flow
		at    int
	}{
		{name: "a day with no weather", opts: dayplan.Options{Calm: true}, at: -1},
		{name: "the day as drawn", at: -1},
		{name: "a winter system over ORD from 1400 to 2000 at 0.4, known when the day begins", cells: winter, at: -1},
		{name: "the same system with 30 minutes of warning", cells: winter, at: 13*60 + 30},
		{name: "a line of storms on the routes from New York to Florida, 1600 to 2100 at 0.5, as an airspace flow program", at: -1,
			flows: []dayplan.Flow{{Kind: dayplan.KindAFP, Name: "FCAJX7", Area: storms, Start: 16 * 60, End: 21 * 60, Factor: 0.5, Wx: dayplan.KindThunderstorm}}},
		{name: "the same line as a required reroute for the departures from 1500 to 2000", at: -1,
			flows: []dayplan.Flow{{Kind: dayplan.KindReroute, Name: "FLORIDA_TO_NE", Area: storms, Start: 15 * 60, End: 20 * 60, Wx: dayplan.KindThunderstorm}}},
	}
	for _, d := range days {
		opts := d.opts
		opts.MinTurn = minTurn
		if os.Getenv("WHOLESKY_ROSTERS") != "" {
			opts.Staff = workforce.New(&m, day, nil)
		}
		started := time.Now()
		build := func() *dayplan.Plan {
			p := dayplan.BuildWith(&m, day, delayFor, opts)
			if len(d.cells) > 0 {
				p.Inject(&m, d.cells, nil, d.at)
			}
			if len(d.flows) > 0 {
				p.Flows(&m, d.flows, d.at)
			}
			return p
		}
		p := build()
		cells, regs, _ := p.Picture()
		t.Logf("%s (%v, %d weather systems): %v", d.name, time.Since(started).Round(time.Millisecond), len(cells), measureFlow(p, &m))
		kinds := map[string][3]int{}
		for _, r := range regs {
			k := r.Kind
			if k == "" {
				k = "regulation"
				if r.Recorded {
					k = "recorded"
				}
			}
			n := kinds[k]
			n[0]++
			n[1] += r.Flights
			n[2] += r.DelayMin
			kinds[k] = n
			if r.Kind != "" && (len(d.cells)+len(d.flows) > 0 || os.Getenv("WHOLESKY_FLOW_LIST") != "") {
				t.Logf("    %s %s %s %s to %s: rates %v of %d, %d flights, %d minutes, the longest %d", r.Kind, r.Name, r.Airport, hhmm(r.Start), hhmm(r.End), r.Rates, r.NormalRate, r.Flights, r.DelayMin, r.MaxDelay)
			}
		}
		t.Logf("    by kind, as count, flights and minutes: %v", kinds)
		before := measureFlow(p, &m)
		if before.held+before.routed == 0 || m.Replay != nil && len(d.cells)+len(d.flows) == 0 {
			continue
		}
		for _, exchange := range []bool{false, true} {
			who := "after the desks on autopilot"
			if exchange {
				// The exchanges are made on a plan of their own.
				p, who = build(), "after desks that make each exchange"
			}
			subs, refused, out, ground := deskDay(p, &m, d.at, exchange)
			if subs+refused+out+ground == 0 {
				continue
			}
			after := measureFlow(p, &m)
			t.Logf("    %s: %d exchanges of slots and %d that the plan did not make, %d flights routed out, %d flights on the ground in place of a route: %v", who, subs, refused, out, ground, after)
			t.Logf("    the desks change: %+d cancelled, %+d minutes held, %+d seat-minutes held, %+d minutes of delay in", after.cancelled-before.cancelled, after.heldMin-before.heldMin, after.seatMin-before.seatMin, after.arrMin-before.arrMin)
		}
	}
}
