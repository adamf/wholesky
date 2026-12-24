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
	// The 2 legs of a change of aircraft are the next legs of the 2
	// aircraft. The 2 lines agree at each change: each crew kept its
	// aircraft, or neither did, and a leg whose crew kept its aircraft is
	// in the duty of that aircraft.
	byTail := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if f.Tail != "" {
			byTail[f.Carrier+"/"+f.Tail] = append(byTail[f.Carrier+"/"+f.Tail], f)
		}
	}
	after := map[string]world.Flight{}
	for _, legs := range byTail {
		sort.SliceStable(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
		for i := 1; i < len(legs); i++ {
			after[dayplan.Key(legs[i-1])] = legs[i]
		}
	}
	agree := func(when string) {
		legs, alone, differ, misnamed := 0, 0, 0, 0
		kept := map[string]int{}
		for _, f := range m.Flights {
			from, ok := p.CrewChange(&m, f)
			if !ok {
				continue
			}
			legs++
			mate := after[dayplan.Key(from)]
			back, is := p.CrewChange(&m, mate)
			if !is || dayplan.Key(after[dayplan.Key(back)]) != dayplan.Key(f) {
				alone++
				continue
			}
			a, b := p.Of(f), p.Of(mate)
			if (a.Kept != "") != (b.Kept != "") {
				if differ++; differ <= 3 {
					t.Logf("      %s has %q and %s has %q", dayplan.Key(f), a.Kept, dayplan.Key(mate), b.Kept)
				}
			}
			if (a.Kept != "") != (a.DutyTail == "") {
				misnamed++
			}
			if a.Kept != "" && !a.Cancelled {
				kept[a.Kept]++
			}
		}
		t.Logf("    %s: %d legs are 1 of the 2 legs of a change; %d fly with a crew that kept its aircraft (the crew that was to come absent %d, late %d, the cause at the other leg %d)",
			when, legs, kept[dayplan.KeptAbsent]+kept[dayplan.KeptLate]+kept[dayplan.KeptOther], kept[dayplan.KeptAbsent], kept[dayplan.KeptLate], kept[dayplan.KeptOther])
		if alone != 0 || differ != 0 || misnamed != 0 {
			t.Errorf("%s: %d legs of a change have no other leg, at %d the 2 lines do not agree, and %d are in the duty of the wrong aircraft", when, alone, differ, misnamed)
		}
	}
	agree("the day as built")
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
		if a.DepDelay != b.DepDelay || a.ArrDelay != b.ArrDelay || a.Cancelled != b.Cancelled || a.Reserve != b.Reserve || a.Reason != b.Reason || a.LateCrew != b.LateCrew ||
			a.Kept != b.Kept || a.Duty != b.Duty || a.DutyTail != b.DutyTail {
			differ++
		}
	}
	if differ != 0 {
		t.Errorf("%d flights are not as they were", differ)
	}
	count()
	agree("the day worked again")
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
