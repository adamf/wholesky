package sim

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// hourWorld is a world of n carriers at 0100, for the pass of the hour.
// Carrier c has its hub at cH, its only maintenance station, and 4
// aircraft of 1 type. N1 flies 1 cH-cX 0700-0900 and 2 cX-cH 1000-1200.
// N2 flies 11 cY-cX 0600-0930 and 12 cX-cY 1100-1500, and is on the last
// day before its check. N3 flies 21 cH-cY 0800-1000 and 22 cY-cH
// 1600-1800. N4 flies 31 cH-cX 0500-0700 and 32 cX-cH 1700-1900. No 2
// carriers have an airport in common.
func hourWorld(n int) *Sim {
	m := &world.Manifest{}
	checks := map[string]dayplan.CheckState{}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{}, Flights: map[string][]world.Flight{},
		Tenants: map[string]*host.Tenant{}, closed: map[string]bool{}, Airline: airline.New(20 * time.Second)}
	for i := 0; i < n; i++ {
		c := fmt.Sprintf("%c%d", 'A'+i/10, i%10)
		h, x, y := c+"H", c+"X", c+"Y"
		m.Carriers = append(m.Carriers, world.Carrier{Designator: c, Hub: h})
		leg := func(num, from, to string, dep, arr int, tail string) {
			m.Flights = append(m.Flights, world.Flight{Carrier: c, Number: num, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Tail: tail, Equipment: "738"})
		}
		leg("0001", h, x, 7*60, 9*60, "N1")
		leg("0002", x, h, 10*60, 12*60, "N1")
		leg("0011", y, x, 6*60, 9*60+30, "N2")
		leg("0012", x, y, 11*60, 15*60, "N2")
		leg("0021", h, y, 8*60, 10*60, "N3")
		leg("0022", y, h, 16*60, 18*60, "N3")
		leg("0031", h, x, 5*60, 7*60, "N4")
		leg("0032", x, h, 17*60, 19*60, "N4")
		checks[c+"/N1"] = dayplan.CheckState{Days: 1, Since: 12*60 - 24*60}
		checks[c+"/N2"] = dayplan.CheckState{Days: 3, Since: 15*60 - 24*60}
		s.carriers[c], s.Tenants[c] = m.Carriers[i], nil
		s.Flights[c] = m.Flights[8*i : 8*i+8]
	}
	s.fate = dayplan.BuildWith(m, time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), nil, dayplan.Options{Calm: true, Checks: checks})
	s.clock.Sync(time.Now(), 60, 0)
	return s
}

// The pass of the hour costs a world of 4 times the carriers 4 times the
// steps over the plan. A desk that goes over the whole plan for each
// carrier costs 16 times: on the compiled sky of 518 carriers that pass
// took 38 seconds, and the day's loop stood for them.
//
// By hand, for 12 carriers. The desk of each carrier asks for the defects
// and the checks of its 4 aircraft, and N2 is due: it asks for the fleet,
// and for the swap to the check. The plan reads the aircraft of the type,
// the checks and the defects, and gives N2 the legs of N1 from 1000, when
// the 2 are at cX. The desk then asks for the strays, and the day has
// none: N2 ends the day at the hub, where the line of N1 ends, and N1 at
// cY, where the line of N2 ends. That is 7 readers of 4 lines: 28 lines
// for each carrier, and 336 for 12.
//
// The plan finds the lines that a swap joined 5 times for the swap of a
// carrier: for N2 and for N1 before the swap, 1 line each, for the 2
// after it, 2 lines each, and for the 2 lines when it works out where the
// day leaves their aircraft, 2 lines. That is 8 lines for each carrier,
// and 96 for 12. No leg of N2 or N1 was swapped before.
func TestThePassOfTheHourCostsEachCarrierItsOwnLines(t *testing.T) {
	type steps struct{ lines, swaps int64 }
	pass := func(n int) steps {
		s := hourWorld(n)
		was := s.fate.Reads()
		s.passOfTheHour(context.Background())
		got := s.fate.Reads()
		routed := 0
		for code := range s.Tenants {
			routed += len(actions(s, code, "N2 has its check at "+code+"H in the night: it has the legs of N1 from 1000"))
			if st := s.fate.Strays(s.Manifest, code); len(st) != 0 {
				t.Errorf("%d carriers: %s has the strays %+v after the pass", n, code, st)
			}
		}
		if routed != n || got.Whole != 1 {
			t.Errorf("%d carriers: the desks swapped %d aircraft to their checks, want %d, and the plan made its index of the joined lines %d times, want 1 time", n, routed, n, got.Whole)
		}
		return steps{got.Lines - was.Lines, got.Swaps - was.Swaps}
	}
	small, large := pass(12), pass(48)
	if small.lines != 336 || small.swaps != 96 {
		t.Errorf("12 carriers: the pass went over %d lines, want 336, and over %d joined lines and swapped legs, want 96", small.lines, small.swaps)
	}
	if want := (steps{4 * small.lines, 4 * small.swaps}); large != want {
		t.Errorf("48 carriers: the pass cost %+v steps, want 4 times the %+v of 12 carriers", large, small)
	}
}

// The day's loop starts 1 pass of the hour, and an hour that comes while
// the pass is at work has its pass when that one ends. The loop once
// started a goroutine for each carrier each hour.
//
// The test holds the plan, so the first pass waits. 2 more hours come.
// When the plan is free the first pass ends, and 1 more pass is made for
// the 2 hours: 2 passes, and not 1 and not 3.
func TestOnePassOfTheHourIsAtWorkAtATime(t *testing.T) {
	s := hourWorld(3)
	ctx := context.Background()
	held, free := make(chan struct{}), make(chan struct{})
	go s.fate.Update(s.Manifest.Flights[0], func(*dayplan.Flight) {
		close(held)
		<-free
	})
	<-held
	wait := func(what string, ok func() bool) {
		t.Helper()
		for end := time.Now().Add(60 * time.Second); !ok(); time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatalf("after 60 seconds %s", what)
			}
		}
	}
	if !s.desksOfTheHour(ctx) {
		t.Fatal("the first hour started no pass")
	}
	wait("the first pass did not begin", func() bool { return s.hourPasses.Load() == 1 })
	if s.desksOfTheHour(ctx) || s.desksOfTheHour(ctx) {
		t.Fatal("an hour that came while a pass was at work started a second goroutine")
	}
	if got := s.hourPasses.Load(); got != 1 || !s.hourAtWork.Load() {
		t.Fatalf("with the plan held and 3 hours come, %d passes began, want 1, and a pass is at work: %v", got, s.hourAtWork.Load())
	}
	close(free)
	wait("the passes did not end", func() bool { return !s.hourAtWork.Load() && !s.hourAsked.Load() })
	if got := s.hourPasses.Load(); got != 2 {
		t.Errorf("%d passes were made for 3 hours of which 2 came while a pass was at work, want 2", got)
	}
	// The desks worked: each carrier's N2 has its swap, 1 time.
	for code := range s.Tenants {
		if got := actions(s, code, "N2 has its check"); len(got) != 1 {
			t.Errorf("%s: the tape has %d swaps to the check of N2, want 1: %q", code, len(got), got)
		}
	}
	// The next hour has a pass of its own.
	s.clock.Sync(time.Now(), 120, 0)
	if !s.desksOfTheHour(ctx) {
		t.Fatal("the next hour started no pass")
	}
	wait("the pass of the next hour did not end", func() bool { return s.hourPasses.Load() == 3 && !s.hourAtWork.Load() })
}
