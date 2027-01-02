package host

import (
	"fmt"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/world"
)

// The least wait that brings a passenger to a departure. The curve of
// internal/airport has a passenger miss a connection when the
// passenger's number of 1,000, plus a half, is under 1,000/(1+e^-x). x is
// a fifth of the minutes that the connection is short of the station's
// minimum, less 10.
//
// Passenger 119 misses at x = -1.8, where the curve gives 141.9, and
// makes the flight at x = -2, where it gives 119.2. That passenger
// makes a connection that is no shorter than the minimum. The inbound
// flight lands 12 minutes late, the connecting time is 35 minutes, and
// the departure is 40 minutes after the scheduled arrival. The
// connection is 7 minutes short, and a wait of 7 minutes brings the
// passenger. With the inbound flight 30 minutes late it is 25 minutes
// short, and 20 minutes are too few. With the inbound flight 22 minutes
// late and the departure 10 minutes late it is 7 minutes short again.
//
// Passenger 499 misses at x = 0, where the curve gives 500, and makes
// the flight at x = -0.2, where it gives 450.2. That passenger makes a
// connection that is 9 minutes short. With the inbound flight 12 minutes
// late the passenger needs no wait. With it 30 minutes late the
// connection is 25 minutes short, and a wait of 16 minutes brings the
// passenger.
func TestTheLeastWaitThatBringsAPassenger(t *testing.T) {
	const slow, middle = 7 * 119, 7 * 499
	const slack = 40 - 35
	for _, c := range []struct {
		name                         string
		h, inbound, outbound, expect int
	}{
		{"passenger 119, 12 minutes late", slow, 12, 0, 7},
		{"passenger 119, 30 minutes late", slow, 30, 0, 0},
		{"passenger 119, 22 minutes late, the departure 10 late", slow, 22, 10, 7},
		{"passenger 499, 30 minutes late", middle, 30, 0, 16},
	} {
		if !missesConnection(c.h, slack, c.inbound, c.outbound) {
			t.Errorf("%s: the passenger makes the flight with no wait", c.name)
		}
		if got := leastWait(c.h, slack, c.inbound, c.outbound, 20); got != c.expect {
			t.Errorf("%s: the least wait is %d minutes, want %d", c.name, got, c.expect)
		}
		if c.expect > 0 && (missesConnection(c.h, slack, c.inbound, c.outbound+c.expect) || !missesConnection(c.h, slack, c.inbound, c.outbound+c.expect-1)) {
			t.Errorf("%s: the counter does not have the passenger at %d minutes and absent at %d", c.name, c.expect, c.expect-1)
		}
	}
	if missesConnection(middle, slack, 12, 0) {
		t.Error("passenger 499 misses a connection that is 7 minutes short")
	}
}

// The counter keeps why a party missed its flight. A departure from
// Denver has 1 inbound flight, which lands 90 minutes before it at a
// station that needs 45: the connection has 45 minutes of room.
//
// The inbound flight is 60 minutes late, which is more than the room:
// the delay is the cause, and no party that misses had the time. When
// the departure leaves 20 minutes late the room is 65 minutes: the 47
// parties in 1,000 that miss all the same had the minimum connecting
// time.
//
// When the inbound flight is cancelled, a party is not here only when
// the flight is of its own booking. The bookings of the first 10 parties
// have the inbound flight: each of them that comes for its flights is
// counted as missed, with no flight, whatever the draw. No other party is
// counted: the draw gives some of them the cancelled flight, they were
// not on it, and they come for the departure. Until 1 January 2027 each
// party that the draw gave the cancelled flight was counted as missed.
//
// A second station has a connection of the minimum time, 45 minutes,
// and both flights on time. x is (0 - 0 - 10)/5 = -2, and the curve has
// 119 in 1,000 of the connecting passengers miss. Each had the time.
func TestTheCounterKeepsWhyAPartyMissed(t *testing.T) {
	out := world.Flight{Carrier: "ZZ", Number: "0200", From: "DEN", To: "SFO", DepMin: 600, ArrMin: 750}
	in := world.Flight{Carrier: "ZZ", Number: "0100", From: "ORD", To: "DEN", DepMin: 350, ArrMin: 510}
	short := world.Flight{Carrier: "ZZ", Number: "0102", From: "ORD", To: "DEN", DepMin: 395, ArrMin: 555}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	late, held, cancelled := 60, 0, false
	parties := make([]party, 2000)
	for i := range parties {
		parties[i] = party{key: fmt.Sprintf("P%04d", i), pax: make([]*dcs.Passenger, 1+i%3)}
	}
	counter := func(flights ...world.Flight) (connected, missed, hadTheTime int) {
		tn := &Tenant{flights: flights, missed: map[string]Missed{},
			inboundDelay:     func(world.Flight, time.Time) int { return late },
			departureDelay:   func(world.Flight, time.Time) int { return held },
			inboundCancelled: func(world.Flight, time.Time) bool { return cancelled }}
		for _, pt := range parties {
			if _, _, comes, connects := tn.drawn(pt, out, day); comes && connects {
				connected += len(pt.pax)
			}
			tn.arrival(pt, out, day)
		}
		room := out.DepMin - flights[0].ArrMin - 45 + held
		for _, lc := range tn.lateConnections(parties, out, day, 20) {
			if lc.Late != late || lc.Room != room {
				t.Fatalf("the desk reads %+v: want an arrival %d minutes late and a room of %d minutes", lc, late, room)
			}
		}
		for _, m := range tn.Missed() {
			missed += m.Pax
			if m.HadTheTime() {
				hadTheTime += m.Pax
			}
			if m.NoFlight != cancelled || (!cancelled && (m.Late != late || m.Room != room)) {
				t.Fatalf("the counter keeps %+v: want an arrival %d minutes late, a room of %d minutes, and cancelled %v", m, late, room, cancelled)
			}
		}
		// The counter keeps the parties that made the connection too: each
		// connecting passenger is in 1 of the 2 lists.
		made := 0
		for _, m := range tn.Made() {
			made += m.Pax
			if m.NoFlight || m.Late != late || m.Room != room {
				t.Fatalf("the counter keeps %+v for a party that made the connection: want an arrival %d minutes late and a room of %d minutes", m, late, room)
			}
		}
		if want := connected - missed; !cancelled && made != want {
			t.Fatalf("%d passengers made the connection in the counter's list, want the %d of the %d connecting who did not miss", made, want, connected)
		}
		if cancelled && made != 0 {
			t.Fatalf("%d passengers made a connection off a cancelled arrival", made)
		}
		return connected, missed, hadTheTime
	}
	connected, missed, had := counter(in, out)
	if share := float64(missed) / float64(connected); had != 0 || share < 0.66 || share > 0.80 {
		t.Errorf("60 minutes late with 45 of room: %d of %d connecting passengers miss and %d had the time; about 731 in 1,000 should miss, and none had the time", missed, connected, had)
	}
	held = 20
	if _, missed, had = counter(in, out); had != missed || missed == 0 || float64(missed)/float64(connected) > 0.08 {
		t.Errorf("the departure 20 minutes late: %d of %d miss and %d had the time; about 47 in 1,000 should miss, and each had the time", missed, connected, had)
	}
	held, cancelled = 0, true
	if _, missed, had = counter(in, out); missed != 0 || had != 0 {
		t.Errorf("the arrival cancelled, and no booking has it: %d passengers miss and %d had the time, want none", missed, had)
	}
	{
		tn := &Tenant{flights: []world.Flight{in, out}, missed: map[string]Missed{},
			inboundCancelled: func(world.Flight, time.Time) bool { return true },
			legEarlier:       map[string]map[string][]earlierLeg{brandKey(out): {}}}
		for _, pt := range parties[:10] {
			tn.legEarlier[brandKey(out)][pt.key] = []earlierLeg{{f: in, class: "Y"}}
		}
		want, here := 0, 0
		for i, pt := range parties[:200] {
			_, _, comes, _ := tn.drawn(pt, out, day)
			_, _, ok := tn.arrival(pt, out, day)
			switch {
			case i < 10 && comes:
				want += len(pt.pax)
				if ok {
					t.Errorf("%s has the cancelled flight in its booking and comes for the departure", pt.key)
				}
			case i >= 10 && ok != comes:
				t.Errorf("%s has not the cancelled flight in its booking: it comes %v, and the counter has it here %v", pt.key, comes, ok)
			case ok:
				here += len(pt.pax)
			}
		}
		got := 0
		for _, m := range tn.Missed() {
			got += m.Pax
			if !m.NoFlight || m.Inbound.Number != in.Number || m.HadTheTime() {
				t.Errorf("the counter keeps %+v: want a party with no flight off ZZ0100", m)
			}
		}
		if got != want || want == 0 || here == 0 {
			t.Errorf("the arrival cancelled: %d passengers are counted as missed and %d are here; want the %d whose booking has the flight, and the others here", got, here, want)
		}
	}
	// A party that made the connection at 1 wave of the counter and
	// misses it at the next, because the arrival is later, is in the list
	// of those that missed and not in the list of those that made it.
	{
		minutes := 0
		tn := &Tenant{flights: []world.Flight{in, out}, missed: map[string]Missed{},
			inboundDelay: func(world.Flight, time.Time) int { return minutes }}
		for _, pt := range parties {
			tn.arrival(pt, out, day)
		}
		before := len(tn.Made())
		minutes = 300
		for _, pt := range parties {
			tn.arrival(pt, out, day)
		}
		if before == 0 || len(tn.Made()) != 0 || len(tn.Missed()) != before {
			t.Errorf("%d parties made the connection with the arrival on time; with the arrival 300 minutes late %d are in the list of those that made it and %d missed, want 0 and %d", before, len(tn.Made()), len(tn.Missed()), before)
		}
	}
	// The room is the limit: an arrival that is late by the room left the
	// minimum connecting time.
	if !(Missed{Late: 15, Room: 15}).HadTheTime() || (Missed{Late: 16, Room: 15}).HadTheTime() || (Missed{NoFlight: true}).HadTheTime() {
		t.Error("a party had the time when the arrival was late by the room or less, and had not when it was later or was cancelled")
	}
	late, cancelled = 0, false
	connected, missed, had = counter(short, out)
	if share := float64(missed) / float64(connected); had != missed || share < 0.09 || share > 0.15 {
		t.Errorf("a connection of the minimum time with both flights on time: %d of %d miss and %d had the time; about 119 in 1,000 should miss, and each had the time", missed, connected, had)
	}
}

// The desk reads the draw that the counter reads. A departure from
// Denver has 1 inbound flight, which lands 90 minutes before it at a
// station that needs 45: 45 minutes in hand. The inbound flight is 60
// minutes late, so x is (60 - 45 - 10)/5 = 1 and the curve has 731 in
// 1,000 of the connecting passengers miss. With a wait of 5 minutes x is
// 0 and half miss. With 20 minutes x is -3 and 47 in 1,000 miss. Those
// are the parties that no wait within the bound brings.
//
// The list of late connections is the parties that the counter counts
// as missed. When the departure then leaves 5 minutes late, or 20, the
// counter counts as missed the parties whose least wait is longer, and
// no others.
func TestTheDeskReadsTheCountersDraw(t *testing.T) {
	out := world.Flight{Carrier: "ZZ", Number: "0200", From: "DEN", To: "SFO", DepMin: 600, ArrMin: 750}
	in := world.Flight{Carrier: "ZZ", Number: "0100", From: "ORD", To: "DEN", DepMin: 350, ArrMin: 510}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	held := 0
	tn := &Tenant{flights: []world.Flight{in, out}, missed: map[string]Missed{},
		inboundDelay:   func(world.Flight, time.Time) int { return 60 },
		departureDelay: func(world.Flight, time.Time) int { return held }}
	parties := make([]party, 2000)
	for i := range parties {
		parties[i] = party{key: fmt.Sprintf("P%04d", i), pax: make([]*dcs.Passenger, 1+i%3)}
	}
	counter := func() (connected, missed int) {
		tn.NewDay()
		for _, pt := range parties {
			if _, _, comes, connects := tn.drawn(pt, out, day); comes && connects {
				connected++
			}
			tn.arrival(pt, out, day)
		}
		return connected, tn.Misconnected()
	}
	connected, missed := counter()
	late := tn.lateConnections(parties, out, day, 20)
	longer := func(than int) (parties, pax int) {
		for _, lc := range late {
			if lc.Wait == 0 || lc.Wait > than {
				parties++
				pax += lc.Pax
			}
		}
		return
	}
	n, pax := longer(0)
	if n != len(late) || pax != missed || missed == 0 {
		t.Fatalf("the desk has %d passengers in %d late connections; the counter counts %d missed", pax, len(late), missed)
	}
	if share := float64(n) / float64(connected); share < 0.66 || share > 0.80 {
		t.Errorf("%d of %d connecting parties miss with no wait; about 731 in 1,000 should", n, connected)
	}
	for _, lc := range late {
		if lc.Inbound.Number != in.Number || lc.Late != 60 || lc.Wait < 0 || lc.Wait > 20 || lc.Pax < 1 {
			t.Fatalf("a late connection %+v; want off %s, 60 minutes late, with a wait of 0 to 20", lc, in.Number)
		}
	}
	for _, wait := range []int{5, 20} {
		held = wait
		n, pax := longer(wait)
		if _, missed := counter(); missed != pax {
			t.Errorf("with the departure %d minutes late the counter counts %d missed; the desk expects %d", wait, missed, pax)
		}
		share := float64(n) / float64(connected)
		if wait == 5 && (share < 0.43 || share > 0.57) {
			t.Errorf("%d of %d connecting parties need more than 5 minutes; about half should", n, connected)
		}
		if wait == 20 && (share < 0.02 || share > 0.09) {
			t.Errorf("%d of %d connecting parties have no wait within 20 minutes; about 47 in 1,000 should", n, connected)
		}
	}
	// With the departure already as late as that, nobody else is late:
	// the list is of the parties that miss the flight as the day stands.
	if still := tn.lateConnections(parties, out, day, 20); len(still) == 0 || len(still) >= len(late) {
		t.Errorf("with the departure 20 minutes late %d parties are late connections, and %d were", len(still), len(late))
	}
	// The wait is counted from the time that the day has. With the
	// departure 5 minutes late already, a party that needed 12 minutes
	// needs 7 more, and so for each wait from 6 to 20 minutes.
	held = 5
	first, more := map[int]int{}, map[int]int{}
	for _, lc := range late {
		first[lc.Wait]++
	}
	for _, lc := range tn.lateConnections(parties, out, day, 20) {
		more[lc.Wait]++
	}
	moved := 0
	for k := 1; k <= 15; k++ {
		moved += first[k+5]
		if more[k] != first[k+5] {
			t.Errorf("%d parties needed %d minutes, and with the departure 5 minutes late %d need %d more; want the same parties", first[k+5], k+5, more[k], k)
		}
	}
	if moved == 0 {
		t.Error("no party needed a wait of 6 to 20 minutes")
	}
}
