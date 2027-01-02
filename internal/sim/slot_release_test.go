package sim

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// busiestArrivals is the airport most of the world's flights land at.
func busiestArrivals(s *Sim) string {
	n := map[string]int{}
	for _, f := range s.Manifest.Flights {
		n[f.To]++
	}
	best := ""
	for ap, c := range n {
		if c > n[best] || (c == n[best] && ap < best) {
			best = ap
		}
	}
	return best
}

// behindOf is the flight after a flight in a queue.
func behindOf(queue []world.Flight, f world.Flight) world.Flight {
	for i := range queue[:len(queue)-1] {
		if dayplan.Key(queue[i]) == dayplan.Key(f) {
			return queue[i+1]
		}
	}
	return world.Flight{}
}

// A cancellation gives its slot back. Weather holds the arrivals at the
// world's busiest airport; one of the held flights is cancelled; the
// flights behind it in the regulation move up, the carriers that fly them
// read it on their tapes, and the Network Manager revises the slots it
// had already issued. Before, the cancelled flight kept its place in the
// queue and every flight behind it waited for an aircraft that never came.
func TestACancellationGivesItsSlotToTheFlightsBehind(t *testing.T) {
	s := bootWorld(t, Options{})
	ctx := context.Background()
	hub := busiestArrivals(s)
	a := s.airports[hub]
	cell := dayplan.Cell{Name: hub + "T", Lat: a.Lat, Lon: a.Lon, Start: 0, End: 26 * 60, Factor: 0.3, Airports: []string{hub}}
	s.fate.Inject(s.Manifest, []dayplan.Cell{cell}, nil, 0)
	var held []world.Flight
	for _, f := range s.Manifest.Flights {
		if f.To == hub && len(s.fate.Slots(f)) > 0 {
			held = append(held, f)
		}
	}
	if len(held) < 6 {
		t.Skipf("only %d flights held at %s", len(held), hub)
	}
	// The first flight in the queue that waits, of a carrier this machine
	// runs, with a flight that waits in the slot behind it: the flights
	// behind it have its slot to gain. Since 25 December 2026 the compiled
	// schedule has flights in the first hour of the day. The first flight
	// that waits was then alone in the queue, and its slot helped nobody.
	//
	// The flight behind gains the slot only when it was at the airport by
	// the time of that slot: its own slot less its wait is the minute at
	// which it asked to land. With the blocks of 1 January 2027 the first
	// 2 flights that wait are U2598, which has the slot of 0240, and U2556
	// behind it, which lands at 0247 by the schedule and has the slot of
	// 0300. A slot of 0240 is before U2556 can land: the cancellation of
	// U2598 moved no flight. The test now takes the first flight whose
	// slot the flight behind can use.
	sort.SliceStable(held, func(i, j int) bool { return s.fate.Slots(held[i])[0].At < s.fate.Slots(held[j])[0].At })
	var gone world.Flight
	found := false
	for i, f := range held[:len(held)-1] {
		behind := s.fate.Slots(held[i+1])[0]
		if s.Tenants[f.Carrier] == nil || s.fate.Slots(f)[0].Wait == 0 || behind.Wait == 0 || behind.At-behind.Wait > s.fate.Slots(f)[0].At {
			continue
		}
		gone, found = f, true
		break
	}
	if !found {
		t.Skip("no held flight of a carrier this machine runs")
	}
	wait := func() int {
		n := 0
		for _, f := range held {
			if dayplan.Key(f) != dayplan.Key(gone) {
				n += s.fate.Of(f).ATFM
			}
		}
		return n
	}
	before := wait()
	t.Logf("the test cancels %s, which has the slot of %s at %s; %s behind it asked to land at %s and has the slot of %s", flightName(gone), hhmm(s.fate.Slots(gone)[0].At), hub, flightName(behindOf(held, gone)), hhmm(s.fate.Slots(behindOf(held, gone))[0].At-s.fate.Slots(behindOf(held, gone))[0].Wait), hhmm(s.fate.Slots(behindOf(held, gone))[0].At))
	s.fate.Update(gone, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	changes, told := s.holdCancellationAt(ctx, gone, "cancelled by operations", 0)
	if !told {
		t.Fatal("the plan does not hold the cancellation that the test made")
	}
	if len(s.fate.Slots(gone)) != 0 {
		t.Errorf("the cancelled flight still holds %+v", s.fate.Slots(gone))
	}
	if after := wait(); after >= before || len(changes) == 0 {
		t.Fatalf("the flights behind waited %d minutes before the cancellation and %d after; %d moved", before, after, len(changes))
	}
	if s.SlotsImproved.Load() == 0 {
		t.Error("no carrier here was told its slot improved")
	}
	// The carrier whose flight moved reads it on the tape.
	said := false
	for _, c := range changes {
		for _, ev := range s.Airline.Tape(c.Flight.Carrier) {
			if ev.Kind == "incident" && (strings.Contains(ev.Text, "slot improved") || strings.Contains(ev.Text, "slot lifted")) {
				said = true
			}
		}
	}
	if !said {
		t.Error("no tape says a slot improved")
	}
	// A flight that already held its slot message hears the revision.
	if s.ANSP != nil {
		s.slotsImproved(ctx, changes, "the test says so", 26*60)
		deadline := time.Now().Add(worldWait)
		for {
			heard := 0
			for _, c := range changes {
				if tn := s.Tenants[c.Flight.Carrier]; tn != nil {
					heard += tn.SlotsHeard()["SRM"] + tn.SlotsHeard()["SLC"]
				}
			}
			if heard > 0 {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("operations never heard a revised slot")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

// The lever: a seat cancels a held flight and the slot goes back with the
// cancellation's other messages. A flight cancelled twice gives back once.
func TestSeatCancellationReleasesTheSlot(t *testing.T) {
	s := bootWorld(t, Options{})
	ctx := context.Background()
	hub := busiestArrivals(s)
	a := s.airports[hub]
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: hub + "T", Lat: a.Lat, Lon: a.Lon, Start: 0, End: 26 * 60, Factor: 0.3, Airports: []string{hub}}}, nil, 0)
	pos, _ := seatWorld{s}.Clock()
	var f world.Flight
	found := false
	for _, g := range s.Manifest.Flights {
		if g.To == hub && s.Tenants[g.Carrier] != nil && len(s.fate.Slots(g)) > 0 && float64(g.DepMin+s.fate.Of(g).DepDelay) > pos+5 {
			f, found = g, true
			break
		}
	}
	if !found {
		t.Skip("no held flight still on the ground at this hour")
	}
	if _, err := (seatWorld{s}).Act(ctx, f.Carrier, airline.Action{Kind: "cancel", Flight: f.Carrier + f.Number, Board: f.From}); err != nil {
		t.Fatal(err)
	}
	if sl := s.fate.Slots(f); len(sl) != 0 {
		t.Errorf("a cancelled flight holds %+v", sl)
	}
	if again := s.fate.Release(s.Manifest, f, int(pos)); len(again) != 0 {
		t.Errorf("a second release moved %d flights", len(again))
	}
}
