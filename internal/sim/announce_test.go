package sim

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The world tells the plan of a cancellation before it sends the first
// message, and the plan then keeps the cancellation.
//
// A flight is found with a next leg of the same aircraft. Operations
// cancel the flight, the aircraft stays, and the plan cancels the next leg
// for no aircraft. The world announces that cancellation. While its
// messages go out, the first flight is put back and its line is worked
// again: the next leg has its aircraft. The plan does not fly it, because
// the airport has heard that it is cancelled.
//
// Until 24 December 2026 the plan was told last. On 1 run of the suite
// in many, a desk worked the plan in that time, and a flight was
// cancelled at its airport and flew in the plan.
//
// A flight that the plan flies is not announced: no message goes out, and
// nothing is kept of it, so that a later cancellation of it is announced.
func TestTheWorldTellsThePlanOfACancellationBeforeItsMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second})
	s.clock.Sync(time.Now(), 1, 0)
	codes := make([]string, 0, len(s.Tenants))
	for code := range s.Tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	byOps := func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" }
	back := func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = false, "", "" }
	// The first 2 legs of 1 aircraft of a carrier that this world runs,
	// where the plan cancels the second for no aircraft when operations
	// cancel the first.
	var first, next world.Flight
	found := false
	for _, code := range codes {
		lines := map[string][]world.Flight{}
		for _, f := range s.Flights[code] {
			if f.Tail != "" {
				lines[f.Tail] = append(lines[f.Tail], f)
			}
		}
		tails := make([]string, 0, len(lines))
		for tail := range lines {
			tails = append(tails, tail)
		}
		sort.Strings(tails)
		for _, tail := range tails {
			legs := lines[tail]
			sort.Slice(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
			if len(legs) < 2 || legs[0].To != legs[1].From || legs[0].From == legs[1].From || s.fate.Of(legs[0]).Cancelled || s.fate.Of(legs[1]).Cancelled {
				continue
			}
			s.fate.Update(legs[0], byOps)
			s.fate.Replan(s.Manifest, code, tail, 1)
			if s.fate.Of(legs[1]).NoAircraft() {
				first, next, found = legs[0], legs[1], true
				break
			}
			s.fate.Update(legs[0], back)
			s.fate.Replan(s.Manifest, code, tail, 1)
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatal("no aircraft of this world has 2 legs of which the plan cancels the second when the first is cancelled: the test shows nothing")
	}
	tn, day, key := s.Tenants[next.Carrier], s.BookingDate, dayplan.Key(next)

	// A flight that the plan flies is not announced.
	other := first
	s.fate.Update(first, back)
	s.fate.Replan(s.Manifest, first.Carrier, first.Tail, 1)
	said := 0
	s.beforeMessages = func() { said++ }
	s.announceCancellation(ctx, tn, other, day, "cancelled by operations")
	if _, kept := s.announced.Load(dayplan.Key(other)); said != 0 || kept {
		t.Fatalf("a flight that the plan flies was announced as cancelled: %d announcements, kept %v", said, kept)
	}

	// The cancellation of the next leg is announced, and the first flight
	// is put back while the messages go out.
	s.fate.Update(first, byOps)
	s.fate.Replan(s.Manifest, first.Carrier, first.Tail, 1)
	reason := s.fate.Of(next).Reason
	if !s.fate.Of(next).NoAircraft() {
		t.Fatalf("the plan cancels the next leg for no aircraft: %+v", s.fate.Of(next))
	}
	s.beforeMessages = func() {
		said++
		s.fate.Update(first, back)
		s.fate.Replan(s.Manifest, first.Carrier, first.Tail, 1)
	}
	s.announceCancellation(ctx, tn, next, day, reason)
	if _, kept := s.announced.Load(key); said != 1 || !kept {
		t.Fatalf("the cancellation of the next leg was announced %d times, kept %v; want 1 time", said, kept)
	}
	if a := s.fate.Of(first); a.Cancelled {
		t.Fatalf("the first flight was put back: %+v", a)
	}
	if a := s.fate.Of(next); !a.Cancelled || a.Reason != reason {
		t.Errorf("the plan has the next leg as %+v\nwant it cancelled as the world was told (%q): its aircraft came back while the messages went out", a, reason)
	}
	// A second announcement says nothing more.
	s.announceCancellation(ctx, tn, next, day, reason)
	if said != 1 {
		t.Errorf("the cancellation was announced %d times, want 1", said)
	}
}
