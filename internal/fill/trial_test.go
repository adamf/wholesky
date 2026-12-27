package fill

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// A trial's day that the carrier learns from goes into the records that
// the fill is given, and into no other.
//
// One carrier's first 400 flights have a record of 12 busy days. A copy
// of the records is taken. Days 13, 14 and 15 are sold into the copy as
// a trial's days that the carrier learns from, under an analyst's plan:
// nothing is sold under Q, and no cabin is overbooked. Worked by hand:
//
//   - Each main cabin holds 15 departures in the copy and 12 in the
//     carrier's own records. A cabin in front has a departure for each
//     day in which a traveller looked at it, so its copy holds up to 3
//     more. Each whole trip that had a record holds 3 more.
//   - K, L, V, S and N are the classes under Q. In the copy the last
//     departure of each main cabin booked nothing in them. In the
//     carrier's own the last departure booked some.
//   - In the copy each main cabin may hold its seats and no more. In the
//     carrier's own some cabins may hold more.
//   - The carrier's own records, saved to a file, are the same file as
//     before the 3 days, byte for byte.
//
// Day 16 is then sold as a trial's day that nobody learns from, under
// the same plan, from the copy and from the carrier's own records. The
// travellers are the same. The copy has 3 departures more, all with
// nothing on sale under Q, so it does not forecast as the carrier's own
// records do, and the 2 do not sell the same day. That day leaves the
// copy as it was.
func TestATrialsDayThatTheCarrierLearnsFrom(t *testing.T) {
	l := learn(t)
	dir := t.TempDir()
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
	before := saved(l.mem, "before")
	tripsWere := map[string]int{}
	for _, key := range l.mem.TripKeys("UA") {
		tripsWere[key] = l.mem.PeekTrip(key).Departures()
	}
	twin, err := l.mem.CopyOf("UA")
	if err != nil {
		t.Fatal(err)
	}
	plan := &rm.Plan{All: rm.Strategy{Overbook: ptr(0.0)}, Rules: []rm.Rule{{Floor: ptr("Q")}}}
	plan.Prepare()
	sell := func(d int, mem *rm.Memory, learns bool) Plan {
		t.Helper()
		o := l.opts(d)
		o.RM, o.Trial, o.Learn = mem, true, learns
		o.Strategy = func(f world.Flight) rm.Strategy { return plan.For(f.Number, f.From, f.To) }
		o.Rules = func(f world.Flight) *rm.Selling { return plan.Selling(f.Number, f.From, f.To) }
		p, err := Day(context.Background(), l.m, o, nil)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	for d := 12; d < 15; d++ {
		sell(d, twin, true)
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
	lowOwn, overOwn, counted := 0, 0, 0
	for _, f := range l.m.Flights {
		for comp, seats := range host.Cabins(f, 0) {
			key := rm.Key("UA", f.Number, f.From, comp)
			own, copied := l.mem.Peek(key), twin.Peek(key)
			if own == nil || copied == nil {
				t.Fatalf("UA%s from %s has no record of cabin %s", f.Number, f.From, comp)
			}
			counted++
			if n := copied.Departures() - own.Departures(); n < 0 || n > 3 {
				t.Errorf("UA%s from %s, cabin %s: %d departures in the carrier's own record and %d in the copy after 3 days", f.Number, f.From, comp, own.Departures(), copied.Departures())
			}
			if comp != "Y" {
				continue
			}
			if own.Departures() != 12 || copied.Departures() != 15 {
				t.Fatalf("UA%s from %s: %d departures in the carrier's own record and %d in the copy, want 12 and 15", f.Number, f.From, own.Departures(), copied.Departures())
			}
			if n := under(copied); n != 0 {
				t.Errorf("UA%s from %s: the copy's last departure booked %d under Q, and the plan sells nothing there", f.Number, f.From, n)
			}
			if got := copied.Limit(seats); got != seats {
				t.Errorf("UA%s from %s: the copy's cabin of %d seats may hold %d, and the plan does not overbook", f.Number, f.From, seats, got)
			}
			lowOwn += under(own)
			if own.Limit(seats) > seats {
				overOwn++
			}
		}
	}
	if counted < 400 || lowOwn == 0 || overOwn == 0 {
		t.Errorf("%d cabins; the carrier's own last departures booked %d under Q, and %d main cabins may hold more than their seats: the test needs some of each", counted, lowOwn, overOwn)
	}
	if len(tripsWere) < 400 {
		t.Fatalf("%d whole trips had a record", len(tripsWere))
	}
	for key, n := range tripsWere {
		if got := twin.PeekTrip(key); got == nil || got.Departures() != n+3 || l.mem.PeekTrip(key).Departures() != n {
			t.Fatalf("the trip %s had %d departures: the copy now holds %v and the carrier's own %d, want %d and %d", key, n, got.Departures(), l.mem.PeekTrip(key).Departures(), n+3, n)
		}
	}
	// Each passenger of a cabin is on 1 whole trip of that cabin, so in
	// the copy the trips of a cabin over a flight hold what the cabin
	// booked at the last departure. A trip's key names its cabin.
	last := func(c *rm.Cabin) int {
		n := 0
		for _, row := range c.Last() {
			for _, seats := range row {
				n += seats
			}
		}
		return n
	}
	onLeg := map[string]int{}
	for _, key := range twin.TripKeys("UA") {
		_, hops, _ := rm.TripHops(key)
		for _, h := range hops {
			onLeg[rm.TripCabin(key)+" "+rm.FlightKey(h.Number, h.Board)] += last(twin.PeekTrip(key))
		}
	}
	booked, front := 0, 0
	for _, f := range l.m.Flights {
		for _, comp := range cabins.Order() {
			rec := twin.Peek(rm.Key("UA", f.Number, f.From, comp))
			if rec == nil {
				continue
			}
			n := last(rec)
			if comp == cabins.Main {
				booked += n
			} else {
				front += n
			}
			if got := onLeg[comp+" "+rm.FlightKey(f.Number, f.From)]; got != n {
				t.Errorf("UA%s from %s: the copy's cabin %s booked %d at its last departure, and the copy's whole trips of that cabin over it hold %d", f.Number, f.From, comp, n, got)
			}
		}
	}
	if front == 0 {
		t.Error("the copy's last departures booked nobody in a cabin in front")
	}
	if booked == 0 {
		t.Error("the copy's last departures booked nobody")
	}
	if after := saved(l.mem, "after"); !bytes.Equal(before, after) {
		t.Error("the carrier's own records changed when the copy learned")
	}

	// Day 16, from the copy and from the carrier's own records.
	learned := saved(twin, "learned")
	fromCopy, fromOwn := sell(15, twin, false), sell(15, l.mem, false)
	if fromCopy.Flights != fromOwn.Flights || fromCopy.Seats != fromOwn.Seats {
		t.Fatalf("the 2 days are not of the same flights: %d and %d", fromCopy.Flights, fromOwn.Flights)
	}
	if fromCopy.Sold == fromOwn.Sold && fromCopy.Fares == fromOwn.Fares {
		t.Errorf("after 3 days of learning the day sells as before them: %d seats for %d cents", fromCopy.Sold, fromCopy.Fares)
	}
	t.Logf("day 16 under the plan: %d seats for %d cents from the records that learned, and %d for %d from the carrier's own", fromCopy.Sold, fromCopy.Fares, fromOwn.Sold, fromOwn.Fares)
	if !bytes.Equal(learned, saved(twin, "measured")) {
		t.Error("a trial's day that nobody learns from changed the records")
	}
	if !bytes.Equal(before, saved(l.mem, "last")) {
		t.Error("a trial's day changed the carrier's own records")
	}
}
