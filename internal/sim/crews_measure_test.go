package sim

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// What the crews that change aircraft do to a day, on a world file. Run
// it with WHOLESKY_WORLD=world.json and -v. WHOLESKY_ROSTERS=1 staffs the
// day from the rosters. The figures are in docs/noc.md.
//
// It is a measurement, and it holds the plan to 1 thing: a day that is
// worked again with nothing changed comes out as it was. The airports are
// worked again, then each line, then the airports, and no flight may
// change. A line is worked alone, and a crew that changes aircraft joins 2
// lines. An answer that did not stand would show here as flights that
// change each time.
func TestWhatTheCrewsThatChangeAircraftDoToADayOnAWorld(t *testing.T) {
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
	opts := dayplan.Options{MinTurn: minTurn}
	if os.Getenv("WHOLESKY_ROSTERS") != "" {
		opts.Staff = workforce.New(&m, day, nil)
	}
	started := time.Now()
	p := dayplan.BuildWith(&m, day, delayFor, opts)
	changes, all := p.CrewChanges(&m)
	t.Logf("the day is built in %v: %d of %d connections of the duties change aircraft, %.1f%%",
		time.Since(started).Round(time.Millisecond), changes, all, 100*float64(changes)/float64(max(all, 1)))
	count := func() {
		var wait, waitMin, longest, firsts, reserves, crew, away, tooLate, noAircraft, other, late15, late90 int
		for _, f := range m.Flights {
			pf := p.Of(f)
			if _, ok := p.CrewChange(&m, f); ok {
				firsts++
				if pf.Reserve {
					reserves++
				}
			}
			switch {
			case !pf.Cancelled:
				if pf.LateCrew > 0 {
					wait++
					waitMin += pf.LateCrew
					longest = max(longest, pf.LateCrew)
					if pf.LateCrew > 15 {
						late15++
					}
					if pf.LateCrew > dayplan.ReserveCall {
						late90++
					}
				}
			case pf.ForCrew():
				crew++
				switch {
				case strings.HasPrefix(pf.Reason, "crew: the crew is at "):
					away++
				case strings.Contains(pf.Reason, " minutes late off "):
					tooLate++
				}
			case pf.NoAircraft():
				noAircraft++
			default:
				other++
			}
		}
		_, _, sum := p.Picture()
		t.Logf("    %d legs are the first of a crew on another aircraft; %d wait %d minutes for the crew (%d more than 15 minutes, %d more than 90, the longest %d); a reserve flies %d of them",
			firsts, wait, waitMin, late15, late90, longest, reserves)
		t.Logf("    cancelled: for crew %d (of them %d with the crew at another airport and %d with a crew more than 180 minutes late), no aircraft %d, other %d; the day's count: %+v",
			crew, away, tooLate, noAircraft, other, sum)
	}
	count()
	was := map[string]dayplan.Flight{}
	for _, f := range m.Flights {
		was[dayplan.Key(f)] = p.Of(f)
	}
	show := func(what string, changed []world.Flight) {
		if len(changed) == 0 {
			return
		}
		t.Errorf("%s changed %d flights", what, len(changed))
		for _, f := range changed[:min(6, len(changed))] {
			t.Logf("      %s %s-%s %d: was %+v", dayplan.Key(f), f.From, f.To, f.DepMin, was[dayplan.Key(f)])
			t.Logf("      %s %s-%s %d:  is %+v", dayplan.Key(f), f.From, f.To, f.DepMin, p.Of(f))
		}
	}
	again := time.Now()
	p.Update(m.Flights[0], func(*dayplan.Flight) {})
	show("the airports worked again", p.Surface(&m, -1))
	t.Logf("    the airports worked again in %v", time.Since(again).Round(time.Millisecond))
	again = time.Now()
	seen := map[string]bool{}
	var changed []world.Flight
	lines := 0
	for _, f := range m.Flights {
		if lk := f.Carrier + "/" + f.Tail; f.Tail != "" && !seen[lk] {
			seen[lk] = true
			lines++
			changed = append(changed, p.Replan(&m, f.Carrier, f.Tail, -1)...)
		}
	}
	show("each line worked again", changed)
	t.Logf("    %d lines worked again in %v", lines, time.Since(again).Round(time.Millisecond))
	show("the airports worked again after the lines", p.Surface(&m, -1))
	differ := 0
	for _, f := range m.Flights {
		a, b := was[dayplan.Key(f)], p.Of(f)
		if a.DepDelay != b.DepDelay || a.ArrDelay != b.ArrDelay || a.Cancelled != b.Cancelled || a.Reserve != b.Reserve || a.Reason != b.Reason || a.LateCrew != b.LateCrew {
			differ++
		}
	}
	if differ != 0 {
		t.Errorf("%d flights are not as they were", differ)
	}
	count()
	// A line that the plan gave up does not agree with the line of a crew
	// that it shares.
	if n := p.FollowDrops(); n != 0 {
		t.Errorf("the plan gave up %d times on a line that it had worked again too often for its crews", n)
	}
	again2, gaveUp := p.SurfacePasses()
	t.Logf("    the airports began again %d times for a flight that had another time than the time at which they had worked it", again2)
	if gaveUp != 0 {
		t.Errorf("the airports gave up %d times: a flight can have the runway's wait of another time than its own", gaveUp)
	}
}
