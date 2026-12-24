package workforce

import (
	"bytes"
	"encoding/gob"
	"fmt"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// legsOf is the legs of a tail in the order of departure.
func legsOf(m *world.Manifest, tail string) []world.Flight {
	var out []world.Flight
	for _, f := range m.Flights {
		if f.Tail == tail {
			out = append(out, f)
		}
	}
	return out
}

func cancelByOperations(pf *dayplan.Flight) {
	pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations"
}

// restartNow is the minute at which the world of the restart test stops:
// 1250.
const restartNow = 12*60 + 50

// restartWorld is the world of the restart test: outstationWorld with the
// first leg of N000UA taken out, so that its line begins at Boston with
// the 0845 to Chicago. The tails from N002UA fly to Boston and back
// twice. N005UA is at 0650, 0935, 1235 and 1520. N006UA is at 0700, 0945,
// 1245 and 1530, and N007UA 10 minutes after it. N008UA is at 0720, 1005,
// 1305 and 1550.
func restartWorld() *world.Manifest {
	m := outstationWorld()
	m.Flights = m.Flights[1:]
	return m
}

// restartRoster is the roster of the restart test before the day: every
// member is well, and every reserve is rested.
func restartRoster(m *world.Manifest) (*Workforce, *Roster) {
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	for i := range r.Members {
		if r.Members[i].Reserve {
			r.Members[i].hist = history{}
		}
	}
	return w, r
}

// restartDay staffs the day of the restart test and changes it as a day
// is changed. Each change is one that another test of this package or of
// the plan's works out by hand.
//
//   - The night left N000UA at Chicago, and its line begins at Boston. At
//     0000 operations ask for a ferry. Chicago is a crew base, and 2
//     reserve pilots fly it: off at 0130, in at 0330. The 0845 leaves on
//     time with its own crew (TestReservePilotsFlyAFerryAndNoCabinCrew).
//   - At 0500 2 standby crews come in at Chicago: 2 captains, 2 first
//     officers and 4 flight attendants.
//   - At 1200 the captain of the second duty of N000UA calls in sick at
//     Los Angeles, for the 1700 to Chicago. A reserve captain of Chicago
//     rides the 1155 of N001UA, which lands at 1625, and the 1700 leaves
//     on time (TestAReserveIsPositionedFromABase).
//   - At 1230 a seat cancels the 1520 of N005UA from Boston. N005UA stays
//     at Boston, and its line begins at Chicago.
//   - At 1230 operations swap N006UA with N007UA. Both are at Chicago:
//     N006UA since 1200 and N007UA since 1210. N007UA flies the 1245 and
//     the 1530 of N006UA, and N006UA the 1255 and the 1540 of N007UA. Each
//     has turned in time, and the crews stay with their legs.
func restartDay(t *testing.T, m *world.Manifest) (*Workforce, *Roster, *dayplan.Plan) {
	t.Helper()
	w, r := restartRoster(m)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N000UA": "ORD"}})
	zero := legsOf(m, "N000UA")
	first, back, ride := zero[0], zero[2], legsOf(m, "N001UA")[2]
	if first.DepMin != 8*60+45 || back.From != "LAX" || back.DepMin != 17*60 || ride.To != "LAX" || ride.DepMin != 11*60+55 || ride.ArrMin != 16*60+25 {
		t.Fatalf("the flights of the test: %+v, %+v and %+v", first, back, ride)
	}
	if fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N000UA", From: "ORD", To: "BOS", Dep: dayplan.FerryNotice, Block: 120, Before: dayplan.Key(first)}, 0); fe.Failed != "" {
		t.Fatalf("the ferry: %+v", fe)
	}
	if got := w.AddStandby("UA", "ORD", 2); got != 2 {
		t.Fatalf("%d standby crews came, want 2", got)
	}
	ds := r.duties[fmt.Sprintf("UA/N000UA/%d", p.Of(back).Duty)]
	for _, i := range ds.crew {
		if r.Members[i].Group == Captain {
			r.Members[i].sick, r.Members[i].short = true, true
		}
	}
	p.Replan(m, "UA", "N000UA", 12*60)
	if a := p.Of(back); !a.ForCrew() {
		t.Fatalf("the 1700 from LAX with a sick captain: %+v", a)
	}
	if pos, _ := p.Position(m, back, "ORD", ride, 12*60); !pos.Used {
		t.Fatalf("the positioning: %+v", pos)
	}
	p.Update(legsOf(m, "N005UA")[3], cancelByOperations)
	p.Replan(m, "UA", "N005UA", 12*60+30)
	if _, err := p.Swap(m, "UA", "N006UA", "N007UA", 12*60+30); err != nil {
		t.Fatal(err)
	}
	for _, tail := range tails(m) {
		p.Replan(m, "UA", tail, restartNow)
	}
	return w, r, p
}

// checkRestartDay holds a plan and its roster to the day of the restart
// test, as the comment of restartDay works it out.
func checkRestartDay(t *testing.T, who string, m *world.Manifest, w *Workforce, p *dayplan.Plan) {
	t.Helper()
	r := w.Roster("UA")
	zero := legsOf(m, "N000UA")
	first, back := zero[0], zero[2]
	if a := p.Of(first); a.Cancelled || a.DepDelay != 0 || a.Reserve {
		t.Errorf("%s: the 0845 from Boston after the ferry: %+v", who, a)
	}
	fe := p.Ferries("UA")
	if len(fe) != 1 || fe[0].Number != "9001" || fe[0].Out != 90 || fe[0].In != 210 || !fe[0].Reserve {
		t.Fatalf("%s: the ferry: %+v", who, fe)
	}
	// The ferry's duty has 2 reserve pilots of Chicago and no cabin crew.
	ferry := r.duties["UA/N000UA/9001"]
	if ferry == nil || len(ferry.crew) != 2 {
		t.Fatalf("%s: the ferry's duty: %+v", who, ferry)
	}
	groups := map[Group]int{}
	for _, i := range ferry.crew {
		mb := r.Members[i]
		groups[mb.Group]++
		if !mb.Reserve || mb.Standby || mb.Base != "ORD" || !mb.called || mb.duty != "UA/N000UA/9001" {
			t.Errorf("%s: a pilot of the ferry: %+v", who, mb)
		}
	}
	if groups[Captain] != 1 || groups[FirstOfficer] != 1 {
		t.Errorf("%s: the ferry's crew is %v, want 1 captain and 1 first officer", who, groups)
	}
	// The 1700 from Los Angeles has the positioned captain, and the first
	// officer and the 4 flight attendants that it had.
	if a := p.Of(back); a.Cancelled || !a.Reserve || a.DepDelay != 0 {
		t.Errorf("%s: the 1700 from LAX with a positioned captain: %+v", who, a)
	}
	if pos, ok := p.Positioned(back); !ok || !pos.Used || pos.Base != "ORD" || pos.Arrives != 16*60+25 {
		t.Errorf("%s: the positioning: %+v, %v", who, pos, ok)
	}
	ds := r.duties[fmt.Sprintf("UA/N000UA/%d", p.Of(back).Duty)]
	if ds == nil || len(ds.called) != 1 || len(ds.off) != 1 || len(ds.crew) != 6 || len(ds.reliefs) != 1 {
		t.Fatalf("%s: the duty of the 1700 from LAX: %+v", who, ds)
	}
	if got := r.Members[ds.called[0]]; got.Group != Captain || got.Base != "ORD" || !got.Reserve || got.Standby || !got.called {
		t.Errorf("%s: the member positioned is %+v, want a reserve captain of ORD", who, got)
	}
	if off := r.Members[ds.off[0]]; off.Group != Captain || !off.sick || !off.short || !off.relieve {
		t.Errorf("%s: the member relieved is %+v, want the sick captain", who, off)
	}
	// 3 reserves are called out: the 2 pilots of the ferry and the
	// positioned captain.
	if got := called(r); got[Captain] != 2 || got[FirstOfficer] != 1 || got[FlightAttendant] != 0 {
		t.Errorf("%s: the reserves called out are %v, want 2 captains and 1 first officer", who, got)
	}
	// The 8 standby members are the last of the roster.
	if r.Standby != 8 || len(r.Members) != r.staff()+8 {
		t.Fatalf("%s: the roster has %d standby members of %d ever, want 8 and 8", who, len(r.Members)-r.staff(), r.Standby)
	}
	wantIDs := []string{"UA-CA-S0001", "UA-FO-S0002", "UA-FA-S0003", "UA-FA-S0004", "UA-CA-S0005", "UA-FO-S0006", "UA-FA-S0007", "UA-FA-S0008"}
	for n, mb := range r.Members[r.staff():] {
		if mb.ID != wantIDs[n] || mb.Base != "ORD" || !mb.Reserve || !mb.Standby || mb.duty != "" || mb.line != (pattern{on: 1, off: 6}) {
			t.Errorf("%s: standby member %d is %+v, want %s on call at ORD", who, n, mb, wantIDs[n])
		}
		if at, ok := r.byID[mb.ID]; !ok || int(at) != r.staff()+n {
			t.Errorf("%s: the roster does not find %s by its number", who, mb.ID)
		}
	}
	if o, ok := w.Overview("UA", restartNow); !ok || o.Standby != 8 || o.Called != 3 || o.Relieved != 1 {
		t.Errorf("%s: the overview has %d standby, %d called and %d relieved, want 8, 3 and 1", who, o.Standby, o.Called, o.Relieved)
	}
	// The seat's cancellation, and where it leaves N005UA.
	five := legsOf(m, "N005UA")
	if a := p.Of(five[3]); !a.Cancelled || a.Reason != "cancelled by operations" {
		t.Errorf("%s: the 1520 of N005UA: %+v", who, a)
	}
	if got := p.Left(); !reflect.DeepEqual(got, map[string]string{"UA/N005UA": "BOS"}) {
		t.Errorf("%s: the day leaves %v, want N005UA at BOS", who, got)
	}
	if got, want := p.Strays(m, "UA"), []dayplan.Stray{{Tail: "N005UA", At: "BOS", Line: "N005UA", Begins: "ORD"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("%s: the aircraft out of place are %+v, want %+v", who, got, want)
	}
	if got := p.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N000UA": "ORD"}) {
		t.Errorf("%s: the aircraft that began the day out of place: %v", who, got)
	}
	// The swap: each aircraft flies the other's last 2 legs, on time.
	six, seven := legsOf(m, "N006UA"), legsOf(m, "N007UA")
	for _, f := range []world.Flight{six[2], six[3]} {
		if a := p.Of(f); p.Aircraft(f) != "N007UA" || a.Cancelled || a.DepDelay != 0 {
			t.Errorf("%s: the %d of N006UA is flown by %s: %+v", who, f.DepMin, p.Aircraft(f), a)
		}
	}
	for _, f := range []world.Flight{seven[2], seven[3]} {
		if a := p.Of(f); p.Aircraft(f) != "N006UA" || a.Cancelled || a.DepDelay != 0 {
			t.Errorf("%s: the %d of N007UA is flown by %s: %+v", who, f.DepMin, p.Aircraft(f), a)
		}
	}
	// 1 flight is cancelled, and 1 flies with a reserve.
	if _, _, sum := p.Picture(); sum.Cancelled != 1 || sum.Reserves != 1 {
		t.Errorf("%s: the summary: %+v, want 1 cancelled and 1 reserve", who, sum)
	}
	// At 1250 N000UA is on its way to Los Angeles, N005UA to Boston, and
	// N007UA to Boston as the 1245 of N006UA. N006UA is at Chicago.
	at := map[string]dayplan.Tail{}
	for _, tl := range p.Fleet(m, "UA", restartNow) {
		at[tl.Tail] = tl
	}
	if a := at["N000UA"]; a.At != "LAX" || !a.Airborne || len(a.Next) != 1 {
		t.Errorf("%s: N000UA at 1250: %+v", who, a)
	}
	if a := at["N005UA"]; a.At != "BOS" || !a.Airborne || len(a.Next) != 0 || a.Since != 14*60+35 {
		t.Errorf("%s: N005UA at 1250: %+v", who, a)
	}
	if a := at["N006UA"]; a.At != "ORD" || a.Airborne || a.Since != 12*60 || len(a.Next) != 2 {
		t.Errorf("%s: N006UA at 1250: %+v", who, a)
	}
	if a := at["N007UA"]; a.At != "BOS" || !a.Airborne || a.Since != 14*60+45 || len(a.Next) != 1 {
		t.Errorf("%s: N007UA at 1250: %+v", who, a)
	}
}

// throughAFile is a state as it comes back from a file: written with gob,
// as the world writes it, and read again.
func throughAFile[T any](t *testing.T, st T) T {
	t.Helper()
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(st); err != nil {
		t.Fatalf("the state was not written: %v", err)
	}
	var out T
	if err := gob.NewDecoder(&buf).Decode(&out); err != nil {
		t.Fatalf("the state was not read: %v", err)
	}
	return out
}

func empty(v any) bool {
	r := reflect.ValueOf(v)
	return !r.IsValid() || r.Len() == 0
}

func same(a, b any) bool { return reflect.DeepEqual(a, b) || (empty(a) && empty(b)) }

// sameDuty compares 2 duties as a roster staffed them, part by part.
func sameDuty(t *testing.T, when string, a, b *dutyState) {
	t.Helper()
	times := func(d dutyState) []any {
		var legs []string
		for _, l := range d.sched.Duty.Legs {
			legs = append(legs, fmt.Sprint(l.Flight, l.Depart.Sub(day), l.Arrive.Sub(day)))
		}
		legs = append(legs, "actual")
		for _, l := range d.actual.Legs {
			legs = append(legs, fmt.Sprint(l.Flight, l.Depart.Sub(day), l.Arrive.Sub(day)))
		}
		return []any{legs, d.sched.Duty.Report.Sub(day), d.sched.Duty.Release, d.sched.Duty.Rules.Name,
			d.actual.Report.Sub(day), d.actual.Release, d.actual.Rules.Name}
	}
	ra, rb := a.sched, b.sched
	parts := []struct {
		name string
		a, b any
	}{
		{"the times", times(*a), times(*b)},
		{"the duty's name", []any{ra.Carrier, ra.Tail, ra.N, ra.Relief, ra.LongHaul, ra.Equipment, ra.Seats, ra.From, ra.To, ra.Whole}, []any{rb.Carrier, rb.Tail, rb.N, rb.Relief, rb.LongHaul, rb.Equipment, rb.Seats, rb.From, rb.To, rb.Whole}},
		{"the legs' keys", ra.Keys, rb.Keys},
		{"the crew", a.crew, b.crew},
		{"the members relieved", a.off, b.off},
		{"the reserves called", a.called, b.called},
		{"the members who cannot fly", a.failing, b.failing},
		{"the station and the fleet", []any{a.layover, a.short, a.fleet, a.base}, []any{b.layover, b.short, b.fleet, b.base}},
	}
	for _, x := range parts {
		if !same(x.a, x.b) {
			t.Errorf("%s: %s are not the same:\n%+v\n%+v", when, x.name, x.a, x.b)
		}
	}
	if len(a.reliefs) != len(b.reliefs) {
		t.Errorf("%s: %d callouts and %d", when, len(a.reliefs), len(b.reliefs))
		return
	}
	for i := range a.reliefs {
		if x, y := a.reliefs[i], b.reliefs[i]; !same(x.got, y.got) || !same(x.out, y.out) || !x.report.Equal(y.report) {
			t.Errorf("%s: callout %d is %+v and %+v", when, i, x, y)
		}
	}
}

// sameRoster compares all that 2 rosters keep, part by part.
func sameRoster(t *testing.T, when string, a, b *Roster) {
	t.Helper()
	parts := []struct {
		name string
		a, b any
	}{
		{"the members, their records and their ops day", a.Members, b.Members},
		{"the pools", a.pools, b.pools},
		{"the next member in turn", a.cursor, b.cursor},
		{"the duties of each tail", a.byTail, b.byTail},
		{"the list by number", a.byID, b.byID},
		{"the agreements", a.Contracts, b.Contracts},
		{"the counts", []int{a.Grievances, a.Junior, a.Standby}, []int{b.Grievances, b.Junior, b.Standby}},
	}
	for _, x := range parts {
		if !same(x.a, x.b) {
			t.Errorf("%s: %s are not the same", when, x.name)
		}
	}
	if len(a.duties) != len(b.duties) {
		t.Errorf("%s: %d duties and %d", when, len(a.duties), len(b.duties))
	}
	for id, da := range a.duties {
		db := b.duties[id]
		if db == nil {
			t.Errorf("%s: the duty %s is on 1 roster only", when, id)
			continue
		}
		sameDuty(t, when+": "+id, da, db)
	}
}

// Rosters that are saved and put back on rosters built from the schedule
// are the rosters that were saved, and the plan with them is the plan.
// The day has every kind of change in it: see restartDay, which works
// each out. The world stops at 1250.
//
// The roster that is built from the schedule knows none of it: no ferry
// has pilots, nobody is called out, and no standby member is in it. With
// the state back, each duty has the crew that it had, by name. The
// records are the ones that were saved: a mark in the record of the first
// member comes back. Each line worked again at 1250 changes nothing, and
// no crew changes.
//
// Then the day goes on, on the world that ran and on the world that was
// restored. At 1300 the captain of N008UA calls in sick at Chicago, for
// the 1305 to Boston. The same reserve captain takes the duty in both
// worlds, and the flight leaves 90 minutes late, at 1435. It lands at
// 1635, and the 1550 from Boston leaves when the aircraft has turned, at
// 1705: 75 minutes late.
func TestRestoredRostersAreTheRosters(t *testing.T) {
	m := restartWorld()
	w, r, p := restartDay(t, m)
	// A mark in a record, to find again: 2 days before the ops day the
	// first member reported at 0700 for 9 hours and flew 301 minutes.
	r.Members[0].hist.days[1] = dayRec{report: 420, length: 540, flight: 301, kind: kindFlight}
	r.Members[0].hist.year = 54321
	r.Contracts[Pilots].Settle(0.07, day)
	// A day-off assignment that the union grieved, marked by hand as the
	// sick calls are: the first officer of the first duty of N003UA.
	for _, i := range r.duties["UA/N003UA/1"].crew {
		if r.Members[i].Group == FirstOfficer {
			r.Members[i].junior = true
			r.Junior, r.Grievances = 1, 1
		}
	}
	checkRestartDay(t, "the world that ran", m, w, p)

	var crew State
	plan := throughAFile(t, p.Snapshot(m, func() { crew = w.Snapshot(true) }))
	crew = throughAFile(t, crew)
	if n := len(crew.Rosters[0].Records); n != r.staff()*RecordBytes || RecordBytes != 200 {
		t.Fatalf("the state has %d bytes of records for %d members, want 200 for each", n, r.staff())
	}

	w2, r2 := restartRoster(m)
	p2 := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w2})
	if len(r2.duties) == 0 || len(called(r2)) != 0 || r2.Standby != 0 {
		t.Fatalf("the roster from the schedule already has the day's changes: %v called, %d standby", called(r2), r2.Standby)
	}
	if err := w2.Restore(crew); err != nil {
		t.Fatal(err)
	}
	if err := p2.Restore(m, plan); err != nil {
		t.Fatal(err)
	}
	checkRestartDay(t, "the restored world", m, w2, p2)
	sameRoster(t, "after the restart", r, r2)
	if got := r2.Members[0].hist; got.days[1] != (dayRec{report: 420, length: 540, flight: 301, kind: kindFlight}) || got.year != 54321 {
		t.Errorf("the record of the first member came back as %+v and %d", got.days[1], got.year)
	}
	if c := r2.Contracts[Pilots]; math.Abs(c.Raise-1.07) > 1e-9 || c.Status != InForce || !c.Signed.Equal(day) {
		t.Errorf("the pilots' agreement came back as %+v, want the raise of 7%% that was settled", c)
	}
	before := crews(r)
	if after := crews(r2); !reflect.DeepEqual(before, after) {
		t.Errorf("the crews by name are not the same:\n%v\n%v", before, after)
	}
	if o, _ := w2.Overview("UA", restartNow); o.Junior != 1 || o.Grievances != 1 {
		t.Errorf("the restored roster has %d day-off assignments and %d grievances, want 1 and 1", o.Junior, o.Grievances)
	}

	// Each line worked again is as it was, and no crew changes.
	for _, tail := range tails(m) {
		for _, g := range p2.Replan(m, "UA", tail, restartNow) {
			t.Errorf("the restored line of %s was worked again with nothing changed, and %s%s is now %+v", tail, g.Carrier, g.Number, p2.Of(g))
		}
	}
	checkRestartDay(t, "the restored world worked again", m, w2, p2)
	sameRoster(t, "after every line was worked again", r, r2)

	// The day goes on in the same way in both worlds.
	eight := legsOf(m, "N008UA")
	var relief [2]string
	for n, world := range []struct {
		w *Workforce
		p *dayplan.Plan
	}{{w, p}, {w2, p2}} {
		ro := world.w.Roster("UA")
		ds := ro.duties[fmt.Sprintf("UA/N008UA/%d", world.p.Of(eight[2]).Duty)]
		for _, i := range ds.crew {
			if ro.Members[i].Group == Captain {
				ro.Members[i].sick, ro.Members[i].short = true, true
			}
		}
		world.p.Replan(m, "UA", "N008UA", 13*60)
		if a := world.p.Of(eight[2]); a.Cancelled || !a.Reserve || a.DepDelay != 90 {
			t.Errorf("the 1305 of N008UA with a reserve captain: %+v", a)
		}
		if a := world.p.Of(eight[3]); a.Cancelled || a.DepDelay != 75 || a.LateAircraft != 75 {
			t.Errorf("the 1550 of N008UA behind it: %+v", a)
		}
		if len(ds.called) != 1 {
			t.Fatalf("%d reserves called for N008UA, want the captain", len(ds.called))
		}
		relief[n] = ro.Members[ds.called[0]].ID
	}
	if relief[0] != relief[1] || relief[0] == "" {
		t.Errorf("the reserve captain is %s in the world that ran and %s in the restored one", relief[0], relief[1])
	}
	sameRoster(t, "after the day went on", r, r2)

	// Midnight files the day in the records of both in the same way.
	w.NextDay()
	w2.NextDay()
	sameRoster(t, "after midnight", w.Roster("UA"), w2.Roster("UA"))
}

// A workforce that has worked 2 days comes back on day 2. Each midnight
// files the day in the records, moves each line a day on, and the plan
// staffs the new day with the next members in turn. The rosters that are
// built from the schedule are on day 0, with the crews of day 0 and the
// turn of day 0. With the state back they are on day 2: the records, the
// crews by name and the next member in turn of each pool are those of the
// world that ran. The third day is then staffed with the same crews in
// both worlds.
func TestAWorkforceComesBackOnItsDay(t *testing.T) {
	m := restartWorld()
	w, r, p := restartDay(t, m)
	for n := 0; n < 2; n++ {
		w.NextDay()
		p.Rebuild(m, noDelay)
	}
	var crew State
	plan := throughAFile(t, p.Snapshot(m, func() { crew = w.Snapshot(true) }))
	crew = throughAFile(t, crew)

	w2, r2 := restartRoster(m)
	p2 := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w2})
	if same(r.cursor, r2.cursor) || reflect.DeepEqual(crews(r), crews(r2)) {
		t.Fatal("day 2 has the crews and the turn of day 0: the test shows nothing")
	}
	if err := w2.Restore(crew); err != nil {
		t.Fatal(err)
	}
	if err := p2.Restore(m, plan); err != nil {
		t.Fatal(err)
	}
	if _, n := w2.Day(); n != 2 {
		t.Errorf("the restored workforce is on day %d, want 2", n)
	}
	sameRoster(t, "on day 2", r, r2)
	if a, b := crews(r), crews(r2); !reflect.DeepEqual(a, b) || len(a) == 0 {
		t.Errorf("the crews of day 2 by name are not the same:\n%v\n%v", a, b)
	}
	w.NextDay()
	p.Rebuild(m, noDelay)
	w2.NextDay()
	p2.Rebuild(m, noDelay)
	sameRoster(t, "on day 3", r, r2)
	if a, b := crews(r), crews(r2); !reflect.DeepEqual(a, b) || len(a) == 0 {
		t.Errorf("the crews of day 3 by name are not the same:\n%v\n%v", a, b)
	}
	if a, b := p.Summary, p2.Summary; a != b {
		t.Errorf("day 3 is %+v in the world that ran and %+v in the restored one", a, b)
	}
}

// A snapshot without the records has the ops day and leaves each member's
// record as it is. A state goes back whole only on rosters with the same
// members: a roster of a schedule with 1 more aircraft has more members,
// and Restore changes nothing and says so.
func TestAStateWithoutRecordsAndAStateOfAnotherSchedule(t *testing.T) {
	m := restartWorld()
	w, r, _ := restartDay(t, m)
	r.Members[0].hist.year = 54321
	small := throughAFile(t, w.Snapshot(false))
	if small.Rosters[0].Records != nil {
		t.Fatal("a snapshot without the records has them")
	}
	w2, r2 := restartRoster(m)
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w2})
	was := r2.Members[0].hist
	if err := w2.Restore(small); err != nil {
		t.Fatal(err)
	}
	if r2.Members[0].hist != was || was.year == 54321 {
		t.Errorf("a state without records changed the record of the first member to %+v", r2.Members[0].hist.year)
	}
	if got := called(r2); got[Captain] != 2 || got[FirstOfficer] != 1 || r2.Standby != 8 {
		t.Errorf("the ops day did not come back: %v called, %d standby", got, r2.Standby)
	}

	bigger := restartWorld()
	bigger.Flights = append(bigger.Flights, world.Flight{Carrier: "UA", Number: "0900", From: "ORD", To: "BOS", DepMin: 9 * 60, ArrMin: 11 * 60, BlockMin: 120, Seats: 180, Equipment: "320", Tail: "N900UA"})
	w3 := New(bigger, day, nil)
	r3 := w3.Roster("UA")
	if len(r3.Members) <= r.staff() {
		t.Fatalf("the roster of the bigger schedule has %d members and the other %d", len(r3.Members), r.staff())
	}
	dayplan.BuildWith(bigger, day, noDelay, dayplan.Options{Calm: true, Staff: w3})
	duties, standby := len(r3.duties), r3.Standby
	if err := w3.Restore(w.Snapshot(true)); err == nil {
		t.Error("a state went back whole on a roster with other members")
	}
	if len(r3.duties) != duties || r3.Standby != standby || len(called(r3)) != 0 {
		t.Errorf("the roster of the bigger schedule changed: %d duties, %d standby, %v called", len(r3.duties), r3.Standby, called(r3))
	}
}

// The crews' records go with the crews to a changed schedule. The world
// has worked 3 days, and the first line captain of Chicago has a mark in
// the record: on the day before he reported at 0700 for 9 hours and flew
// 301 minutes. So has the last reserve captain. The new schedule has 1
// more aircraft, and its roster has more members in each pool.
//
// Each record is with the member in the same place of the same pool. A
// line captain whom the old roster did not have keeps the past that the
// new roster drew. The workforce is on day 3, the pilots' agreement is
// the one that was settled, no duty has a crew, and nobody is called out.
func TestTheRecordsGoToAChangedSchedule(t *testing.T) {
	m := restartWorld()
	w, r, _ := restartDay(t, m)
	for n := 0; n < 3; n++ {
		w.NextDay()
	}
	r = w.Roster("UA")
	line, reserve := poolKey{"ORD", Narrowbody, Captain, false}, poolKey{"ORD", Narrowbody, Captain, true}
	mark := dayRec{report: 420, length: 540, flight: 301, kind: kindFlight}
	firstLine, lastReserve := r.pools[line][0], r.pools[reserve][len(r.pools[reserve])-1]
	r.Members[firstLine].hist.days[0] = mark
	r.Members[lastReserve].hist.days[0] = mark
	r.Contracts[Pilots].Settle(0.07, day)
	st := throughAFile(t, w.Snapshot(true))

	bigger := restartWorld()
	bigger.Flights = append(bigger.Flights, world.Flight{Carrier: "UA", Number: "0900", From: "ORD", To: "BOS", DepMin: 9 * 60, ArrMin: 11 * 60, BlockMin: 120, Seats: 180, Equipment: "320", Tail: "N900UA"})
	w2 := New(bigger, day, nil)
	r2 := w2.Roster("UA")
	if len(r2.pools[line]) <= len(r.pools[line]) {
		t.Fatalf("the bigger schedule has %d line captains at Chicago and the other %d", len(r2.pools[line]), len(r.pools[line]))
	}
	dayplan.BuildWith(bigger, day, noDelay, dayplan.Options{Calm: true, Staff: w2})
	fresh := New(bigger, day, nil).Roster("UA")
	added := r2.pools[line][len(r2.pools[line])-1]
	w2.Carry(st)
	if _, n := w2.Day(); n != 3 {
		t.Errorf("the workforce is on day %d, want 3", n)
	}
	if got := r2.Members[r2.pools[line][0]].hist.days[0]; got != mark {
		t.Errorf("the record of the first line captain of Chicago: %+v", got)
	}
	if got := r2.Members[r2.pools[reserve][len(r.pools[reserve])-1]].hist.days[0]; got != mark {
		t.Errorf("the record of the reserve captain in the place of the last one: %+v", got)
	}
	for n, i := range r.pools[line] {
		if a, b := r.Members[i].hist, r2.Members[r2.pools[line][n]].hist; a != b {
			t.Fatalf("line captain %d of Chicago has another record after the change", n)
		}
	}
	if a, b := fresh.Members[added].hist, r2.Members[added].hist; a != b {
		t.Errorf("a captain whom the old roster did not have lost the past that the roster drew")
	}
	if c := r2.Contracts[Pilots]; math.Abs(c.Raise-1.07) > 1e-9 {
		t.Errorf("the pilots' agreement: %+v", c)
	}
	if len(r2.duties) != 0 || len(called(r2)) != 0 || r2.Standby != 8 || len(r2.Members) != r2.staff() {
		t.Errorf("the ops day is not cleared: %d duties, %v called, %d standby ever, %d standby members", len(r2.duties), called(r2), r2.Standby, len(r2.Members)-r2.staff())
	}
	for i := range r2.Members {
		if mb := r2.Members[i]; mb.duty != "" || mb.called || mb.relieve {
			t.Fatalf("%s still has the ops day of the plan that was built first: %+v", mb.ID, mb)
		}
	}
	// The plan staffs the new day afresh.
	p := dayplan.BuildWith(bigger, day, noDelay, dayplan.Options{Calm: true, Staff: w2})
	if len(r2.duties) == 0 || p.Summary.Duties == 0 {
		t.Errorf("the plan staffed %d duties after the records were carried", len(r2.duties))
	}
}

// A duty's times are minutes from the midnight of the ops day. A world
// that starts again under the next date has each duty at the same time of
// its day: the second duty of N001UA reports at 1610 for the 1710 from
// Los Angeles, on the 26th and on the 27th.
func TestADutyKeepsItsTimeOfDayUnderAnotherDate(t *testing.T) {
	m := restartWorld()
	w, r, _ := restartDay(t, m)
	id := "UA/N001UA/2"
	if ds := r.duties[id]; ds == nil || !ds.sched.Duty.Report.Equal(day.Add(16*time.Hour+10*time.Minute)) {
		t.Fatalf("the second duty of N001UA: %+v", ds)
	}
	st := throughAFile(t, w.Snapshot(true))
	next := day.AddDate(0, 0, 1)
	w2 := New(m, next, nil)
	well(w2.Roster("UA"))
	dayplan.BuildWith(m, next, noDelay, dayplan.Options{Calm: true, Staff: w2})
	if err := w2.Restore(st); err != nil {
		t.Fatal(err)
	}
	ds := w2.Roster("UA").duties[id]
	if ds == nil || !ds.sched.Duty.Report.Equal(next.Add(16*time.Hour+10*time.Minute)) || len(ds.sched.Duty.Legs) != 1 ||
		!ds.sched.Duty.Legs[0].Depart.Equal(next.Add(17*time.Hour+10*time.Minute)) || !ds.actual.Legs[0].Arrive.Equal(next.Add(21*time.Hour+10*time.Minute)) {
		t.Errorf("the second duty of N001UA under the next date: %+v", ds)
	}
}
