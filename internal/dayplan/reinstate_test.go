package dayplan

import (
	"errors"
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// heardCancelled cancels a flight as a seat does, at a minute of the day:
// the plan has the cancellation, the line is worked again, and the world
// has heard.
func heardCancelled(p *Plan, m *world.Manifest, f world.Flight, now int) {
	p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, f.Carrier, f.Tail, now)
	p.Release(m, f, now)
}

// A flight that is put back flies, and the legs that its aircraft could
// not reach fly again. The line is the 5 legs of lineOfFive, with any
// crew legal.
//
// At 0830 a seat cancels UA2, Boston to Chicago at 0950. The aircraft
// stays at Boston: UA3, UA4 and UA5 have none. At 0840 the seat puts UA2
// back. It leaves at 0950 with the aircraft that UA1 brought, and the 3
// legs after it fly on time: 4 legs change, and no flight is cancelled.
//
// Put back with 40 minutes, UA2 leaves at 1030 and lands at 1240. UA3 is
// to leave Chicago at 1300. The aircraft needs 30 minutes on the ground,
// so UA3 leaves at 1310, 10 minutes late, and lands at 1710. UA4 leaves
// Los Angeles at 1800, 50 minutes later, on time.
func TestAFlightThatIsPutBackFliesWithItsAircraft(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	heardCancelled(p, m, ua2, 510)
	got := fates(p, m)
	for _, n := range []string{"3", "4", "5"} {
		if !got[n].NoAircraft() {
			t.Fatalf("UA%s has no aircraft after UA2 was cancelled: %+v", n, got[n])
		}
	}
	changed, err := p.Reinstate(m, ua2, 0, 520, 45)
	if err != nil {
		t.Fatal(err)
	}
	got = fates(p, m)
	for _, n := range []string{"2", "3", "4", "5"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 || a.ArrDelay != 0 || a.Reason != "" || a.Code != "" {
			t.Errorf("UA%s flies on time after UA2 was put back: %+v", n, a)
		}
	}
	if len(changed) != 4 || changed[0].Number != "0002" || changed[3].Number != "0005" {
		t.Errorf("the legs that changed are %v, want UA2 to UA5", changed)
	}
	if _, _, sum := p.Picture(); sum.Cancelled != 0 {
		t.Errorf("%d flights are cancelled after UA2 was put back, want 0", sum.Cancelled)
	}
	// The world can hear of a cancellation of the flight again.
	heardCancelled(p, m, ua2, 525)
	if a := p.Of(ua2); !a.Cancelled {
		t.Fatalf("UA2 was not cancelled a second time: %+v", a)
	}
	if _, err := p.Reinstate(m, ua2, 40, 530, 45); err != nil {
		t.Fatal(err)
	}
	got = fates(p, m)
	for n, want := range map[string][2]int{"2": {40, 40}, "3": {10, 10}, "4": {0, 0}, "5": {0, 0}} {
		if a := got[n]; a.Cancelled || a.DepDelay != want[0] || a.ArrDelay != want[1] {
			t.Errorf("UA%s leaves %d and lands %d minutes late, want %d and %d: %+v", n, a.DepDelay, a.ArrDelay, want[0], want[1], a)
		}
	}
	if a := got["2"]; a.Own != 40 || got["3"].LateAircraft != 10 {
		t.Errorf("the 40 minutes are UA2's own delay (%d), and UA3 waits 10 for the aircraft (%d)", a.Own, got["3"].LateAircraft)
	}
}

// A flight is put back only when it leaves at least the notice after the
// present. UA2 leaves at 0950, minute 590. At 0905, minute 545, it is 45
// minutes away, and it is put back. At 0906 it is 44 minutes away: it is
// not put back, and the plan is as it was. With 1 minute of delay it
// leaves at 0951, 45 minutes after 0906, and it is put back.
//
// A flight that is not cancelled is not put back, and neither is a flight
// that the record of a recorded day cancelled.
func TestAFlightIsPutBackOnlyWithNotice(t *testing.T) {
	m := lineOfFive()
	ua2 := m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if _, err := p.Reinstate(m, ua2, 0, 500, 45); !errors.Is(err, ErrNotCancelled) {
		t.Errorf("UA2 flies, and to put it back gives %v, want that it is not cancelled", err)
	}
	heardCancelled(p, m, ua2, 510)
	before := p.Snapshot(m)
	_, err := p.Reinstate(m, ua2, 0, 546, 45)
	var soon *TooSoonError
	if !errors.As(err, &soon) || soon.Leaves != 590 || soon.Notice != 45 {
		t.Fatalf("at 0906 UA2 is 44 minutes away: got %v, want a refusal that names minute 590 and the 45 minutes", err)
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Errorf("the plan changed when the flight was refused:\n before %+v\n after  %+v", before.Flights, after.Flights)
	}
	if _, err := p.Reinstate(m, ua2, 1, 546, 45); err != nil {
		t.Errorf("with 1 minute of delay UA2 leaves at 0951, 45 minutes after 0906: %v", err)
	}
	if a := p.Of(ua2); a.Cancelled || a.DepDelay != 1 {
		t.Errorf("UA2 leaves 1 minute late: %+v", a)
	}
	heardCancelled(p, m, ua2, 520)
	if _, err := p.Reinstate(m, ua2, 0, 545, 45); err != nil {
		t.Errorf("at 0905 UA2 is 45 minutes away, and it is put back: %v", err)
	}

	rec := &world.Manifest{Replay: &world.Replay{Source: "bts"}, Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "BOS", DepMin: 420, ArrMin: 540, Tail: "N1", Actual: &world.Actual{Cancelled: true, CancelCode: "A"}},
		{Carrier: "UA", Number: "0002", From: "BOS", To: "ORD", DepMin: 590, ArrMin: 720, Tail: "N1", Actual: &world.Actual{}},
	}}
	rp := Build(rec, testDay, nil)
	if _, err := rp.Reinstate(rec, rec.Flights[0], 0, 300, 45); !errors.Is(err, ErrRecorded) {
		t.Errorf("the record cancelled UA1, and to put it back gives %v, want a refusal", err)
	}
	if a := rp.Of(rec.Flights[0]); !a.Cancelled {
		t.Errorf("the record's cancellation stands: %+v", a)
	}
}

// When the plan cancels the flight again, the day is as it was and the
// caller has the reason.
//
// A seat cancels UA1, Chicago to Boston, at 0600. The aircraft stays at
// Chicago, and UA2 from Boston has none. The world hears of both. The
// seat then asks for UA2 alone. The aircraft is still at Chicago: the
// plan cancels UA2 again, with the reason that it had.
func TestThePlanSaysWhyAFlightIsNotPutBack(t *testing.T) {
	m := lineOfFive()
	ua1, ua2 := m.Flights[0], m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	heardCancelled(p, m, ua1, 360)
	if a := p.Of(ua2); a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("UA2 after UA1 was cancelled: %+v", a)
	}
	p.Release(m, ua2, 360)
	before := p.Snapshot(m)
	changed, err := p.Reinstate(m, ua2, 0, 400, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "no aircraft: N1 is at ORD" || changed != nil {
		t.Fatalf("UA2 with its aircraft at Chicago: got %v and %v, want the plan's reason and no change", err, changed)
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Errorf("the plan changed when it cancelled the flight again:\n before %+v\n after  %+v", before.Flights, after.Flights)
	}
	if p.ripple != nil {
		t.Error("the plan still keeps the record of the legs that the trial reached")
	}
	// UA1 is put back first, and then UA2 flies.
	if _, err := p.Reinstate(m, ua1, 0, 370, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(ua2); !a.Cancelled {
		t.Fatalf("the world heard of UA2's cancellation, and it stands until UA2 is put back: %+v", a)
	}
	if _, err := p.Reinstate(m, ua2, 0, 400, 45); err != nil {
		t.Errorf("UA2 with its aircraft on the way to Boston: %v", err)
	}
	if _, _, sum := p.Picture(); sum.Cancelled != 0 {
		t.Errorf("%d flights are cancelled, want 0", sum.Cancelled)
	}
}

// The airports are worked in the trial. The world is nightWorld: UA1
// leaves Santa Ana at 2100 local, minute 300 of the plan's day, and takes
// off 11 minutes later. A seat cancels it at minute 200.
//
// Put back with 78 minutes it takes off at 2229, inside the 30 minutes
// that the airport gives a late flight, and it flies. Put back with 79
// minutes it would take off at 2230. The airport is closed to it for 510
// minutes, the desk does not hold a flight for more than 180, and the
// plan cancels it again.
func TestANightRuleCanStopAFlightThatIsPutBack(t *testing.T) {
	m := nightWorld()
	ua1 := m.Flights[0]
	p := nightPlan(m, nil)
	heardCancelled(p, m, ua1, 200)
	before := p.Snapshot(m)
	_, err := p.Reinstate(m, ua1, 79, 210, 45)
	var again *AgainError
	if !errors.As(err, &again) || again.Reason != "curfew at SNA: the flight cannot take off there for 510 minutes" {
		t.Fatalf("UA1 with 79 minutes: got %v, want the night rule's reason", err)
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Errorf("the plan changed when the night rule stopped the flight:\n before %+v\n after  %+v", before.Flights, after.Flights)
	}
	if _, err := p.Reinstate(m, ua1, 78, 210, 45); err != nil {
		t.Fatalf("UA1 with 78 minutes takes off at 2229: %v", err)
	}
	if a := p.Of(ua1); a.Cancelled || a.DepDelay != 78 || a.Curfew != 0 {
		t.Errorf("UA1 leaves 78 minutes late: %+v", a)
	}
}

// A seat's choice to cancel a flight for a night rule ends when the seat
// puts the flight back. UA1 is 570 minutes late and would take off at
// 0641 local. Santa Ana opens at 0700, in 19 minutes, and the desk's own
// rule holds the flight. The seat chose to cancel it. Put back, it has
// the desk's rule: it is held 19 minutes and leaves 589 minutes late.
func TestAFlightThatIsPutBackHasTheDesksRuleForTheNight(t *testing.T) {
	m := nightWorld()
	ua1 := m.Flights[0]
	p := nightPlan(m, map[string][2]int{"0001": {570, 570}})
	p.Update(ua1, func(pf *Flight) { pf.CurfewChoice = CurfewCancel })
	p.Surface(m, 100)
	if a := p.Of(ua1); !a.ForCurfew() {
		t.Fatalf("the seat chose to cancel UA1: %+v", a)
	}
	p.Release(m, ua1, 100)
	if _, err := p.Reinstate(m, ua1, 0, 600, 45); err != nil {
		t.Fatalf("UA1 with the desk's own rule: %v", err)
	}
	if a := p.Of(ua1); a.Cancelled || a.Curfew != 19 || a.CurfewAt != "SNA" || a.DepDelay != 589 || a.CurfewChoice != "" {
		t.Errorf("UA1 is held 19 minutes and leaves 589 minutes late: %+v", a)
	}
}

// A flight that is put back asks for its slot again, and has the first
// that is free. The airport is the one of queueManifest: 12 arrivals 10
// minutes apart from 1400, and a regulation that gives a slot each 20
// minutes from 1400. Arrival i has slot i at 1400 plus 20 times i, and
// waits 10 times i minutes: 660 minutes in all.
//
// At 1100 the carrier cancels arrival 9, due at 1530 with the slot at
// 1700 and a wait of 90 minutes. The 2 arrivals behind it move up, to 80
// and 90 minutes: the regulation has 530 minutes. At 1105 the flight is
// put back. Slots 4 to 10 are taken, and it has slot 11 at 1740: it waits
// 130 minutes, where it waited 90. The 2 that moved up keep their slots,
// and the regulation has 660 minutes.
//
// With 120 minutes of its own it is over the airport at 1730, and still
// has the slot at 1740: it leaves 130 minutes late. With 140 minutes it
// is there at 1750, after the slot's time, and the slot does not hold it.
func TestAFlightThatIsPutBackAsksForItsSlotAgain(t *testing.T) {
	plan := func() (*Plan, *world.Manifest, []world.Flight) {
		m := queueManifest("Germany", "LH")
		p := BuildWith(m, slotDay, calm, Options{Weather: hubWeather()})
		held := inWindow(m)
		if a := p.Of(held[9]); a.ATFM != 90 || p.Summary.SlotDelayMin != 660 {
			t.Fatalf("arrival 9 waits %d minutes and the regulation has %d, want 90 and 660", a.ATFM, p.Summary.SlotDelayMin)
		}
		p.Update(held[9], func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		p.Release(m, held[9], 660)
		if a, b := p.Of(held[10]), p.Of(held[11]); a.ATFM != 80 || b.ATFM != 90 || p.Summary.SlotDelayMin != 530 {
			t.Fatalf("after the cancellation arrivals 10 and 11 wait %d and %d and the regulation has %d, want 80, 90 and 530", a.ATFM, b.ATFM, p.Summary.SlotDelayMin)
		}
		return p, m, held
	}
	p, m, held := plan()
	f := held[9]
	changed, err := p.Reinstate(m, f, 0, 665, 45)
	if err != nil {
		t.Fatal(err)
	}
	if len(changed) != 1 || Key(changed[0]) != Key(f) {
		t.Errorf("the flights that changed are %v, want the flight alone", changed)
	}
	a := p.Of(f)
	if a.Cancelled || a.ATFM != 130 || a.DepDelay != 130 || a.ArrDelay != 130 || a.CTOT != f.DepMin+130+smallTaxi || a.Regulation != "XHUBA26A" {
		t.Errorf("arrival 9 put back: %+v\nwant a wait of 130 minutes for the slot at 1740", a)
	}
	if s := p.Slots(f); len(s) != 1 || s[0].At != 17*60+40 || s[0].Wait != 130 {
		t.Errorf("arrival 9 holds %+v, want the slot at 1740 with a wait of 130", s)
	}
	if a, b := p.Of(held[10]), p.Of(held[11]); a.ATFM != 80 || b.ATFM != 90 {
		t.Errorf("arrivals 10 and 11 wait %d and %d, want the 80 and 90 that they moved up to", a.ATFM, b.ATFM)
	}
	if _, regs, sum := p.Picture(); sum.SlotDelayMin != 660 || regs[0].DelayMin != 660 || regs[0].Flights != 11 {
		t.Errorf("the regulation has %d minutes for %d flights and the day %d, want 660 for 11 and 660", regs[0].DelayMin, regs[0].Flights, sum.SlotDelayMin)
	}
	// Cancelled a second time, the flight gives the slot back a second
	// time: the world has not heard of a flight that was put back.
	p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Release(m, f, 670)
	if s := p.Slots(f); len(s) != 0 || p.Summary.SlotDelayMin != 530 {
		t.Errorf("cancelled again, the flight holds %+v and the regulation has %d minutes, want no slot and 530", s, p.Summary.SlotDelayMin)
	}

	p, m, held = plan()
	if _, err := p.Reinstate(m, held[9], 120, 665, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(held[9]); a.ATFM != 130 || a.DepDelay != 130 || a.Own != 120 {
		t.Errorf("with 120 minutes of its own: %+v\nwant the slot at 1740 to hold it, 130 minutes", a)
	}
	p, m, held = plan()
	if _, err := p.Reinstate(m, held[9], 140, 665, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(held[9]); a.ATFM != 0 || a.CTOT != 0 || a.DepDelay != 140 || a.ArrDelay != 140 {
		t.Errorf("with 140 minutes of its own: %+v\nwant no wait for a slot, and 140 minutes late", a)
	}
	if s := p.Slots(held[9]); len(s) != 1 || s[0].At != 17*60+40 || s[0].Wait != 0 {
		t.Errorf("with 140 minutes it holds %+v, want the slot at 1740 with no wait", s)
	}

	// A trial that fails gives the slot back. With 150 minutes the flight
	// is over the airport at 1800 and takes slot 12, which no flight had.
	p, m, held = plan()
	before := p.Snapshot(m)
	if _, err := p.Reinstate(m, held[9], 150, 665, 1000); err == nil {
		t.Fatal("a flight that leaves at 1645 was put back with a notice of 1,000 minutes at 1105")
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Errorf("the slots changed when the flight was refused:\n before %+v\n after  %+v", before.Regulations[0].Book, after.Regulations[0].Book)
	}
}

// Where a slot stays with its carrier a slot that nobody could use stays
// open, and a flight that is put back can take it. The hub is in Canada:
// a program of the United States has other slots after the weather, and
// tests of its own in flow_test.go. 1 carrier flies the 12
// arrivals. It cancels arrival 5 at 1100. Its arrivals 6 to 11 move up 1
// slot each, and slot 11 at 1740 is open. Arrival 5 is put back: slots 2
// to 10 are taken, and it has slot 11. It was due at 1450, and it waits
// 170 minutes. The list of open slots no longer has slot 11.
func TestAFlightThatIsPutBackTakesAnOpenSlot(t *testing.T) {
	m := queueManifest("Canada", "UA")
	p := BuildWith(m, slotDay, calm, Options{Weather: hubWeather()})
	held := inWindow(m)
	f := held[5]
	p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	p.Release(m, f, 660)
	if open := p.Snapshot(m).Regulations[0].Book.Open; len(open) != 1 || open[0] != 11 {
		t.Fatalf("after the cancellation the open slots are %v, want slot 11", open)
	}
	// A trial that fails leaves the slot open, with no wait in the list.
	before := p.Snapshot(m)
	if _, err := p.Reinstate(m, f, 0, 665, 1000); err == nil {
		t.Fatal("the flight was put back with a notice of 1,000 minutes")
	}
	if after := p.Snapshot(m); !reflect.DeepEqual(before, after) {
		t.Errorf("the slots changed when the flight was refused:\n before %+v\n after  %+v", before.Regulations[0].Book, after.Regulations[0].Book)
	}
	if _, err := p.Reinstate(m, f, 0, 665, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.ATFM != 170 || a.DepDelay != 170 {
		t.Errorf("arrival 5 put back: %+v\nwant a wait of 170 minutes for the slot at 1740", a)
	}
	book := p.Snapshot(m).Regulations[0].Book
	if len(book.Open) != 0 || book.Taken[11] != Key(f) {
		t.Errorf("the open slots are %v and slot 11 is held by %q, want none open and the flight in slot 11", book.Open, book.Taken[11])
	}
}

// A cancellation that the world has not heard gave no slot back, and the
// flight that is put back has the slot that it had. Arrival 9 has slot 9
// at 1700 and waits 90 minutes. The plan holds it cancelled, and nobody
// was told. Put back, it has slot 9 and no other, and the regulation has
// its 660 minutes.
func TestAFlightThatKeptItsSlotHasItWhenItIsPutBack(t *testing.T) {
	m := queueManifest("Germany", "LH")
	p := BuildWith(m, slotDay, calm, Options{Weather: hubWeather()})
	f := inWindow(m)[9]
	p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
	if _, err := p.Reinstate(m, f, 0, 665, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.Cancelled || a.ATFM != 90 || a.DepDelay != 90 {
		t.Errorf("arrival 9 put back: %+v\nwant the wait of 90 minutes that it had", a)
	}
	if s := p.Slots(f); len(s) != 1 || s[0].At != 17*60 || s[0].Wait != 90 {
		t.Errorf("arrival 9 holds %+v, want the slot at 1700 with a wait of 90", s)
	}
	held := 0
	for _, key := range p.Snapshot(m).Regulations[0].Book.Taken {
		if key == Key(f) {
			held++
		}
	}
	if held != 1 || p.Summary.SlotDelayMin != 660 {
		t.Errorf("arrival 9 holds %d slots and the regulation has %d minutes, want 1 and 660", held, p.Summary.SlotDelayMin)
	}
}

// A flight that is put back does not take a slot that it cannot make.
// Arrival 9 leaves its gate at 1415 by the schedule. The carrier cancels
// it at 1100, and at 1420 it cancels arrival 5, which had the slot at
// 1540. No flight behind arrival 5 can be told in time to take that
// slot: each needs 30 minutes of notice, and is over the airport at 1605
// at the earliest.
//
// At 1420 arrival 9 is put back. Its scheduled time has passed. With the
// notice it is off its gate at 1450 at the earliest, and over the airport
// at 1605: the slot at 1540 is too early for it. Slots 6 to 10 are taken,
// and it has slot 11 at 1740. It waits 130 minutes and leaves at 1625.
// Given the slot at 1540 it would leave at 1425, 5 minutes after the
// present, and the plan would refuse it.
func TestAFlightThatIsPutBackTakesASlotThatItCanMake(t *testing.T) {
	m := queueManifest("Germany", "LH")
	p := BuildWith(m, slotDay, calm, Options{Weather: hubWeather()})
	held := inWindow(m)
	cancel := func(f world.Flight, now int) {
		p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		p.Release(m, f, now)
	}
	cancel(held[9], 660)
	cancel(held[5], 860)
	if _, taken := p.Snapshot(m).Regulations[0].Book.Taken[5]; taken {
		t.Fatal("a flight took the slot at 1540 with less than 30 minutes of notice")
	}
	f := held[9]
	if _, err := p.Reinstate(m, f, 0, 860, 45); err != nil {
		t.Fatalf("arrival 9 at 1420: %v", err)
	}
	if a := p.Of(f); a.ATFM != 130 || a.DepDelay != 130 {
		t.Errorf("arrival 9 put back at 1420: %+v\nwant a wait of 130 minutes for the slot at 1740", a)
	}
	if s := p.Slots(f); len(s) != 1 || s[0].At != 17*60+40 {
		t.Errorf("arrival 9 holds %+v, want the slot at 1740", s)
	}
}

// A ground stop gives its slots as times off the gate, and a flight that
// is put back asks for one by its own time off the gate. A stop holds the
// departures to the airport from 1300 to 1400, and then lets 1 leave each
// 10 minutes. 6 flights are held, the arrivals 2 to 7 of the afternoon:
// they were to leave at 1305, 1315 and so on, and each leaves 55 minutes
// late, at 1400, 1410 and so on.
//
// At 1140 the carrier cancels the third of them, which was to leave at
// 1325 and had the slot at 1420. The 3 behind it move up 10 minutes each,
// and the slot at 1450 is free. At 1145 the flight is put back. It has
// the slot at 1450 and leaves 85 minutes late.
//
// Put back with 90 minutes of its own, it is ready at 1455. It has the
// same slot, the first that is free, and the slot does not hold it.
func TestAFlightThatIsPutBackAsksAGroundStopByItsDeparture(t *testing.T) {
	plan := func() (*Plan, *world.Manifest, world.Flight) {
		m := queueManifest("Germany", "LH")
		p := BuildWith(m, slotDay, calm, Options{Calm: true, GroundStops: []GroundStop{{Airport: "HUB", Start: 13 * 60, End: 14 * 60}}})
		held := inWindow(m)
		for i := 2; i <= 7; i++ {
			if a := p.Of(held[i]); a.ATFM != 55 || a.DepDelay != 55 {
				t.Fatalf("arrival %d is held %d minutes by the stop, want 55: %+v", i, a.ATFM, a)
			}
		}
		f := held[4]
		p.Update(f, func(pf *Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
		p.Release(m, f, 700)
		if a := p.Of(held[5]); a.ATFM != 45 {
			t.Fatalf("the flight behind the cancelled one is held %d minutes, want 45", a.ATFM)
		}
		return p, m, f
	}
	p, m, f := plan()
	if _, err := p.Reinstate(m, f, 0, 705, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.ATFM != 85 || a.DepDelay != 85 || a.CTOT != f.DepMin+85+smallTaxi {
		t.Errorf("the flight put back: %+v\nwant 85 minutes for the slot at 1450", a)
	}
	if s := p.Slots(f); len(s) != 1 || s[0].At != 14*60+50 || s[0].Wait != 85 {
		t.Errorf("the flight holds %+v, want the slot at 1450 with a wait of 85", s)
	}
	p, m, f = plan()
	if _, err := p.Reinstate(m, f, 90, 705, 45); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(f); a.ATFM != 0 || a.DepDelay != 90 {
		t.Errorf("with 90 minutes of its own: %+v\nwant no wait for the slot, and 90 minutes late", a)
	}
	if s := p.Slots(f); len(s) != 1 || s[0].At != 14*60+50 || s[0].Wait != 0 {
		t.Errorf("with 90 minutes it holds %+v, want the slot at 1450 with no wait", s)
	}
}

// A flight that is put back gives its crew back to the aircraft that the
// crew changes to. The world is crewWorld: the crew of UA11 flies UA22 on
// another aircraft, N2, and no reserve answers at Chicago. The crew that
// came in on N2 cannot fly UA22 in this test (noStay), so it does not
// keep its aircraft when the crew of UA11 does not come: see
// TestAFlightThatIsPutBackFliesWithTheCrewThatKeptItsAircraft for the
// crew that does.
//
// At 0600 a seat cancels UA11, Boston to Chicago at 0800. Its aircraft
// and its crew stay at Boston: UA12 has no aircraft, and UA22 has its
// aircraft and no crew. At 0610 the seat puts UA11 back. The 3 legs fly
// on time, and the answer has all 3: UA22 is on the line of N2.
//
// Put back with 150 minutes, UA11 lands at 1230. Its crew is at N2 40
// minutes later, at 1310. UA22 was to leave at 1145, and waits 85 minutes
// for the crew. N1 has turned by 1300, and UA12 leaves on time.
func TestAFlightThatIsPutBackGivesItsCrewToTheOtherAircraft(t *testing.T) {
	plan := func() (*Plan, *world.Manifest) {
		m := crewWorld("DEN")
		p := waitPlan(m, onTime, false)
		heardCancelled(p, m, m.Flights[0], 360)
		got := fates(p, m)
		if a, b := got["12"], got["22"]; !a.NoAircraft() || !b.ForCrew() || b.Reason != "crew: the crew is at BOS" {
			t.Fatalf("after UA11 was cancelled UA12 has no aircraft and UA22 no crew: %+v, %+v", a, b)
		}
		return p, m
	}
	p, m := plan()
	changed, err := p.Reinstate(m, m.Flights[0], 0, 370, 45)
	if err != nil {
		t.Fatal(err)
	}
	if got := numbers(changed); got != "11 12 22" {
		t.Errorf("the legs that changed are %q, want UA11, UA12 and UA22", got)
	}
	for n, a := range fates(p, m) {
		if a.Cancelled || a.DepDelay != 0 || a.Reserve {
			t.Errorf("UA%s flies on time with its own crew: %+v", n, a)
		}
	}
	p, m = plan()
	if _, err := p.Reinstate(m, m.Flights[0], 150, 370, 45); err != nil {
		t.Fatal(err)
	}
	got := fates(p, m)
	if a := got["22"]; a.Cancelled || a.LateCrew != 85 || a.DepDelay != 85 {
		t.Errorf("UA22 waits 85 minutes for the crew off UA11: %+v", a)
	}
	if a := got["12"]; a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA12 leaves on time: %+v", a)
	}
	if a := got["11"]; a.Cancelled || a.DepDelay != 150 {
		t.Errorf("UA11 leaves 150 minutes late: %+v", a)
	}
}
