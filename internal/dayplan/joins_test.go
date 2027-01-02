package dayplan

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/world"
)

// carrierCode is the code of carrier i of a world of many carriers: A0,
// A1 and so on.
func carrierCode(i int) string { return fmt.Sprintf("%c%d", 'A'+i/10, i%10) }

// manyCarriers is a world of n carriers with 4 aircraft of 1 type each.
// Carrier c has its hub at cH and flies to cX and cY, and no 2 carriers
// have an airport in common. The hub is the only maintenance station.
//
// N1 flies 1 cH-cX 0700-0900 and 2 cX-cH 1000-1200: each night at the hub
// gives it its check. N2 flies 11 cY-cX 0600-0930 and 12 cX-cY 1100-1500,
// and its line gives no check. N3 flies 21 cH-cY 0800-1000 and 22 cY-cH
// 1600-1800. N4 flies 31 cH-cX 0500-0700 and 32 cX-cH 1700-1900.
func manyCarriers(n int) *world.Manifest {
	m := &world.Manifest{}
	for i := 0; i < n; i++ {
		c := carrierCode(i)
		h, x, y := c+"H", c+"X", c+"Y"
		m.Carriers = append(m.Carriers, world.Carrier{Designator: c, Hub: h})
		leg := func(num, from, to string, dep, arr int, tail string) {
			m.Flights = append(m.Flights, world.Flight{Carrier: c, Number: num, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"})
		}
		leg("0001", h, x, 7*60, 9*60, "N1")
		leg("0002", x, h, 10*60, 12*60, "N1")
		leg("0011", y, x, 6*60, 9*60+30, "N2")
		leg("0012", x, y, 11*60, 15*60, "N2")
		leg("0021", h, y, 8*60, 10*60, "N3")
		leg("0022", y, h, 16*60, 18*60, "N3")
		leg("0031", h, x, 5*60, 7*60, "N4")
		leg("0032", x, h, 17*60, 19*60, "N4")
	}
	return m
}

// brokenDay is the day of manyCarriers with swaps, ferries and cancelled
// flights. N2 of each carrier is 1 day from its check.
//
// Carrier 0, 3, 6 and so on: operations cancel flight 1 at 0600, and at
// 0630 N1 and N4 have each other's legs.
//
// Carrier 1, 4, 7 and so on: the plan routes N2 to its check. N1 is at cX
// from 0900 to 1000 and N2 from 0930 to 1100, so from 1000 N2 has flight
// 2 to the hub and N1 has flight 12. Carrier 1, 7, 13 and so on then
// gives N1 and N4 each other's legs from 1600, which joins a third line.
// Carrier 4, 10, 16 and so on gives N1 and N2 their legs back.
//
// Carrier 2, 5, 8 and so on: operations cancel flight 22 at 1200, and N3
// stays at cY, where its line does not begin. Carrier 5, 11, 17 and so on
// then ferries N3 to the hub at 1700.
func brokenDay(t *testing.T, n int) (*Plan, *world.Manifest) {
	t.Helper()
	m := manyCarriers(n)
	checks := map[string]CheckState{}
	for i := 0; i < n; i++ {
		c := carrierCode(i)
		checks[c+"/N1"] = CheckState{Days: 1, Since: 12*60 - 24*60}
		checks[c+"/N2"] = CheckState{Days: 3, Since: 15*60 - 24*60}
	}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Checks: checks})
	cancel := func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" }
	for i := 0; i < n; i++ {
		c := carrierCode(i)
		legs := m.Flights[8*i : 8*i+8]
		switch i % 3 {
		case 0:
			p.Update(legs[0], cancel)
			p.Replan(m, c, "N1", 6*60)
			if _, err := p.Swap(m, c, "N1", "N4", 6*60+30); err != nil {
				t.Fatalf("%s: the swap of N1 and N4: %v", c, err)
			}
		case 1:
			want := Routing{Tail: "N2", With: "N1", At: c + "X", From: 10 * 60, Night: c + "H"}
			if r, _, ok := p.RouteToCheck(m, c, "N2", 0, true); !ok || r != want {
				t.Fatalf("%s: the swap to the check is %+v %v, want %+v", c, r, ok, want)
			}
			if i%6 == 1 {
				if _, err := p.SwapFrom(m, c, "N1", "N4", 0, 16*60); err != nil {
					t.Fatalf("%s: the swap of N1 and N4 from 1600: %v", c, err)
				}
			} else if _, err := p.SwapFrom(m, c, "N1", "N2", 0, 10*60); err != nil {
				t.Fatalf("%s: the swap back: %v", c, err)
			}
		case 2:
			p.Update(legs[5], cancel)
			p.Replan(m, c, "N3", 12*60)
			if i%6 == 5 {
				if fe, _ := p.AddFerry(m, Ferry{Carrier: c, Aircraft: "N3", From: c + "Y", To: c + "H", Dep: 17 * 60, Block: 120}, 12*60); fe.Failed != "" {
					t.Fatalf("%s: the ferry: %+v", c, fe)
				}
			}
		}
	}
	return p, m
}

// The readers of main before 30 December 2026, each with a pass over the
// whole plan. The tests hold the readers of the index to their answers.

func groupWhole(p *Plan, line string) []string {
	if len(p.acLine) == 0 {
		return []string{line}
	}
	next := map[string][]string{}
	for key, a := range p.ac {
		l := p.acLine[key]
		other := l[:strings.Index(l, "/")+1] + a
		next[l] = append(next[l], other)
		next[other] = append(next[other], l)
	}
	seen := map[string]bool{line: true}
	todo := []string{line}
	for len(todo) > 0 {
		l := todo[0]
		todo = todo[1:]
		for _, o := range next[l] {
			if !seen[o] {
				seen[o] = true
				todo = append(todo, o)
			}
		}
	}
	out := make([]string, 0, len(seen))
	for l := range seen {
		out = append(out, l)
	}
	sort.Strings(out)
	return out
}

func straysWhole(p *Plan, m *world.Manifest, carrier string) []Stray {
	all, _ := p.lines(m)
	var out []Stray
	for lk, l := range p.left {
		legs := all[lk]
		if !strings.HasPrefix(lk, carrier+"/") || len(legs) == 0 || legs[0].From == l.at {
			continue
		}
		out = append(out, Stray{Tail: l.tail, At: l.at, Line: lk[len(carrier)+1:], Begins: legs[0].From})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tail < out[j].Tail })
	return out
}

func checksWhole(p *Plan, m *world.Manifest, carrier string) []Check {
	all, _ := p.lines(m)
	tonight := map[string]string{}
	var out []Check
	for lk := range all {
		if !strings.HasPrefix(lk, carrier+"/") {
			continue
		}
		if n, ok := p.night[lk]; ok && n.Check != "" {
			tonight[n.Tail] = n.Check
		}
		c := Check{Tail: lk[len(carrier)+1:]}
		if rec, ok := p.maint[lk]; ok {
			c.Days, c.Done = rec.Days, rec.Done
		} else {
			c.Days = p.checkOf(lk, all[lk]).Days
		}
		c.Left = CheckDays - 1 - c.Days
		c.Overdue = c.Left < 0 && !p.Replay
		out = append(out, c)
	}
	for i := range out {
		out[i].Tonight = tonight[out[i].Tail]
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tail < out[j].Tail })
	return out
}

func troubleWhole(p *Plan, m *world.Manifest, carrier string, now, late int) int {
	all, _ := p.lines(m)
	n := 0
	for lk, legs := range all {
		if !strings.HasPrefix(lk, carrier+"/") {
			continue
		}
		for _, f := range legs {
			pf := p.Flights[Key(f)]
			if pf == nil || pf.Off || gone(f, pf, now) {
				continue
			}
			if (pf.Cancelled && pf.own() && !p.released[Key(f)]) || (!pf.Cancelled && pf.DepDelay > late) {
				n++
				break
			}
		}
	}
	return n
}

// swapLegsWhole is the legs that a swap of a and b looked at on main: the
// legs of the 2 lines and of each line of the carrier that has a swapped
// leg, that a or b flies now.
func swapLegsWhole(p *Plan, m *world.Manifest, carrier, a, b string) []string {
	all, _ := p.lines(m)
	lines := map[string]bool{lineKey(carrier, a): true, lineKey(carrier, b): true}
	for key := range p.ac {
		if lk := p.acLine[key]; strings.HasPrefix(lk, carrier+"/") {
			lines[lk] = true
		}
	}
	return flownBy(p, all, lines, a, b)
}

func flownBy(p *Plan, all map[string][]world.Flight, lines map[string]bool, a, b string) []string {
	var out []string
	for lk := range lines {
		for _, f := range all[lk] {
			if ac := p.aircraft(f); ac == a || ac == b {
				out = append(out, Key(f))
			}
		}
	}
	sort.Strings(out)
	return out
}

// sameAsWhole holds each reader of 1 carrier to the answer of a pass over
// the whole plan, at a minute of the day.
func sameAsWhole(t *testing.T, p *Plan, m *world.Manifest, n, now int) {
	t.Helper()
	all, _ := p.lines(m)
	for i := 0; i < n; i++ {
		c := carrierCode(i)
		if got, want := p.Strays(m, c), straysWhole(p, m, c); !reflect.DeepEqual(got, want) {
			t.Errorf("%s at %d: the strays are %+v, and a pass over the plan has %+v", c, now, got, want)
		}
		if got, want := p.Checks(m, c), checksWhole(p, m, c); !reflect.DeepEqual(got, want) {
			t.Errorf("%s at %d: the checks are %+v, and a pass over the plan has %+v", c, now, got, want)
		}
		if got, want := p.Trouble(m, c, now, 60), troubleWhole(p, m, c, now, 60); got != want {
			t.Errorf("%s at %d: %d lines in trouble, and a pass over the plan has %d", c, now, got, want)
		}
		// The aircraft of 1 type are the aircraft of the carrier here, and
		// the list of 1 type is the list.
		if got, want := p.fleetOfType(m, c, now, "738"), p.Fleet(m, c, now); !reflect.DeepEqual(got, want) || len(got) != 4 {
			t.Errorf("%s at %d: the aircraft of the type are %+v, and the fleet is %+v", c, now, got, want)
		}
		if got := p.fleetOfType(m, c, now, "320"); len(got) != 0 {
			t.Errorf("%s at %d: the carrier has no A320, and the list has %+v", c, now, got)
		}
		for _, tail := range []string{"N1", "N2", "N3", "N4"} {
			lk := lineKey(c, tail)
			if got, want := p.group(lk), groupWhole(p, lk); !reflect.DeepEqual(got, want) {
				t.Errorf("%s at %d: the lines joined with %s are %v, and a pass over each swapped leg has %v", c, now, lk, got, want)
			}
		}
		for _, pair := range [][2]string{{"N1", "N2"}, {"N1", "N4"}, {"N3", "N4"}, {"N2", "N3"}} {
			lines := map[string]bool{lineKey(c, pair[0]): true, lineKey(c, pair[1]): true}
			for _, tail := range pair {
				for _, lk := range p.beside(lineKey(c, tail)) {
					lines[lk] = true
				}
			}
			if got, want := flownBy(p, all, lines, pair[0], pair[1]), swapLegsWhole(p, m, c, pair[0], pair[1]); !reflect.DeepEqual(got, want) {
				t.Errorf("%s at %d: a swap of %s and %s has the legs %v, and a pass over each swapped leg has %v", c, now, pair[0], pair[1], got, want)
			}
		}
	}
	// The index as it was kept is the index made new from the swaps.
	kept := p.jn.next
	fresh := &Plan{ac: p.ac, acLine: p.acLine}
	fresh.group("")
	if !reflect.DeepEqual(kept, fresh.jn.next) {
		t.Errorf("at %d: the index that the plan kept is %v, and the swaps give %v", now, kept, fresh.jn.next)
	}
}

// The desks' readers of 1 carrier answer as a pass over the whole plan
// did, on a day with swaps, ferries and cancelled flights.
//
// The figures by hand, for 12 carriers. Carriers 2 and 8 have N3 at cY,
// where its line does not begin: 1 stray each. Carriers 5 and 11 ferried
// N3 to the hub: no stray, and 1 ferry each. Carriers 1 and 7 have 3
// lines joined: N2 has flight 2 of N1, N1 has flight 12 of N2 and flight
// 32 of N4. N1 is at cY at 1700 and does not fly flight 32, so N4 stays
// at cX: 1 stray. Carriers 4 and 10 swapped back: no line is joined.
// Carriers 0, 3, 6 and 9 have 2 lines joined, N1 and N4: flight 32 is
// N1's and flight 2 is N4's. N1 is at the hub and does not fly flight
// 32. The crew of flight 2 is at the hub with N1, so N4 does not fly
// flight 2 and stays at cX: 1 stray. The day has 4 times 2 and 2 times 3
// swapped legs: 14.
func TestTheReadersOfOneCarrierAnswerAsAPassOverThePlan(t *testing.T) {
	const n = 12
	p, m := brokenDay(t, n)
	for _, now := range []int{-1, 6*60 + 30, 10 * 60, 16*60 + 30, 23 * 60} {
		sameAsWhole(t, p, m, n, now)
	}
	for i := 0; i < n; i++ {
		c := carrierCode(i)
		var strays []Stray
		ferries, joined := 0, []string{lineKey(c, "N1")}
		n4 := []Stray{{Tail: "N4", At: c + "X", Line: "N4", Begins: c + "H"}}
		switch i % 6 {
		case 0, 3:
			strays, joined = n4, []string{c + "/N1", c + "/N4"}
		case 1:
			strays, joined = n4, []string{c + "/N1", c + "/N2", c + "/N4"}
		case 2:
			strays = []Stray{{Tail: "N3", At: c + "Y", Line: "N3", Begins: c + "H"}}
		case 5:
			ferries = 1
		}
		if got := p.Strays(m, c); !reflect.DeepEqual(got, strays) {
			t.Errorf("%s: the strays are %+v, want %+v", c, got, strays)
		}
		if got := len(p.Ferries(c)); got != ferries {
			t.Errorf("%s: %d ferries, want %d", c, got, ferries)
		}
		if got := p.group(lineKey(c, "N1")); !reflect.DeepEqual(got, joined) {
			t.Errorf("%s: the lines joined with N1 are %v, want %v", c, got, joined)
		}
	}
	// Carrier 1: N2 has its check at the hub in the night, and N1 gave its
	// night away.
	if got := p.Checks(m, "A1"); len(got) != 4 || got[1].Tail != "N2" || got[1].Tonight != "A1H" {
		t.Errorf("the checks of A1: %+v", got)
	}

	// A saved day comes back with its joined lines, on a plan that has
	// other swaps of the same number of legs.
	st := p.Snapshot(m)
	q, _ := brokenDay(t, n)
	for i := 0; i < n; i++ {
		if c := carrierCode(i); i%6 == 1 {
			// N4 has flight 32 back from N1, and then N3 has it: 3
			// swapped legs before and after, and N4 is joined with N3
			// where it was joined with N1.
			if _, err := q.SwapFrom(m, c, "N1", "N4", 0, 16*60); err != nil {
				t.Fatal(err)
			}
			if _, err := q.SwapFrom(m, c, "N3", "N4", 0, 17*60); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(p.ac) != 14 {
		t.Fatalf("the day has %d swapped legs, want 14", len(p.ac))
	}
	if got := q.group("A1/N3"); !reflect.DeepEqual(got, []string{"A1/N3", "A1/N4"}) || len(q.ac) != len(p.ac) {
		t.Fatalf("the other day: N3 of A1 is joined with %v, and the day has %d swapped legs where the saved day has %d", got, len(q.ac), len(p.ac))
	}
	if err := q.Restore(m, st); err != nil {
		t.Fatal(err)
	}
	sameAsWhole(t, q, m, n, 10*60)
	if got, want := q.group("A1/N1"), []string{"A1/N1", "A1/N2", "A1/N4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after the saved day came back the lines joined with N1 of A1 are %v, want %v", got, want)
	}
	// A new day has no swap.
	q.Rebuild(m, onTime)
	if got := q.group("A1/N1"); !reflect.DeepEqual(got, []string{"A1/N1"}) {
		t.Errorf("on a new day the lines joined with N1 of A1 are %v", got)
	}
	// Swaps that were set as a whole give the index again.
	r := &Plan{ac: map[string]string{"a": "B"}, acLine: map[string]string{"a": "UA/A"}}
	if got := r.group("UA/A"); !reflect.DeepEqual(got, []string{"UA/A", "UA/B"}) {
		t.Fatalf("1 swapped leg joins %v", got)
	}
	r.ac, r.acLine = map[string]string{"a": "B", "b": "C"}, map[string]string{"a": "UA/A", "b": "UA/B"}
	if got := r.group("UA/A"); !reflect.DeepEqual(got, []string{"UA/A", "UA/B", "UA/C"}) {
		t.Errorf("2 swapped legs that were set as a whole join %v", got)
	}

	// A swapped leg that goes to a third aircraft joins its line with
	// that aircraft's, and no more with the second. Carrier 4 has no swap.
	// From 1600 N1 has flight 32 of N4. From 1700 N3 has it: N1 is joined
	// with no line.
	if _, err := p.SwapFrom(m, "A4", "N1", "N4", 0, 16*60); err != nil {
		t.Fatal(err)
	}
	if got, want := p.group("A4/N1"), []string{"A4/N1", "A4/N4"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the lines joined with N1 of A4 are %v, want %v", got, want)
	}
	if _, err := p.SwapFrom(m, "A4", "N1", "N3", 0, 17*60); err != nil {
		t.Fatal(err)
	}
	sameAsWhole(t, p, m, n, 10*60)
	if got, want := p.group("A4/N1"), []string{"A4/N1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the lines joined with N1 of A4 are %v, want %v", got, want)
	}
	if got, want := p.group("A4/N4"), []string{"A4/N3", "A4/N4"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the lines joined with N4 of A4 are %v, want %v", got, want)
	}
}

// A swap moves each leg that an earlier swap gave to 1 of its 2 aircraft.
// On carriers 1 and 7 of brokenDay N1 has flight 32 of the line of N4. A
// swap of N1 and N2 from 1600 gives flight 32 to N2, whichever of the 2
// is named first: the leg is found from the lines beside each of them.
func TestASwapMovesALegThatAnEarlierSwapGave(t *testing.T) {
	p, m := brokenDay(t, 12)
	for _, tc := range []struct{ carrier, a, b string }{{"A1", "N2", "N1"}, {"A7", "N1", "N2"}} {
		var late world.Flight
		for _, f := range m.Flights {
			if f.Carrier == tc.carrier && f.Number == "0032" {
				late = f
			}
		}
		if got := p.Aircraft(late); got != "N1" {
			t.Fatalf("%s: flight 32 is flown by %s before the swap, want N1", tc.carrier, got)
		}
		if _, err := p.SwapFrom(m, tc.carrier, tc.a, tc.b, 0, 16*60); err != nil {
			t.Fatal(err)
		}
		if got := p.Aircraft(late); got != "N2" {
			t.Errorf("%s: after the swap of %s and %s flight 32 is flown by %s, want N2", tc.carrier, tc.a, tc.b, got)
		}
	}
}

// A reader of 1 carrier goes over the lines of that carrier, and the
// lines that a swap joined are found with no pass over each swapped leg.
// A world of 4 times the carriers costs 4 times the steps. A reader that
// goes over the whole plan for each carrier costs 16 times.
//
// By hand, for 12 carriers, which have 48 lines. Strays, Fleet, Checks,
// DefectNeeds and Trouble for each carrier go over 5 times 48 lines: 240.
// The lines joined with each of the 48 lines: carriers 0, 3, 6 and 9 have
// N1 and N4 joined, which is 2 and 2 lines, and 1 and 1 for N2 and N3: 6
// each. Carriers 1 and 7 have N1, N2 and N4 joined: 3, 3, 3 and 1, which
// is 10 each. The other 6 carriers have 4 each. The sum is 24, 20 and 24:
// 68. The day of 48 carriers is 4 times the day of 12.
func TestAReaderGoesOverTheLinesOfItsCarrier(t *testing.T) {
	type steps struct{ lines, groups, routes, found int64 }
	count := func(n int) steps {
		var out steps
		p, m := brokenDay(t, n)
		p.group(lineKey("A0", "N1"))
		was := p.Reads()
		for i := 0; i < n; i++ {
			c := carrierCode(i)
			p.Strays(m, c)
			p.Fleet(m, c, 10*60)
			p.Checks(m, c)
			p.DefectNeeds(m, c)
			p.Trouble(m, c, 10*60, 60)
		}
		got := p.Reads()
		out.lines, was = got.Lines-was.Lines, got
		for i := 0; i < n; i++ {
			for _, tail := range []string{"N1", "N2", "N3", "N4"} {
				p.group(lineKey(carrierCode(i), tail))
			}
		}
		got = p.Reads()
		out.groups, was = got.Swaps-was.Swaps, got
		// A desk asks for a swap to the check of N2 for each carrier, and
		// the plan keeps none. The plan tries each swap by doing it.
		for i := 0; i < n; i++ {
			if _, _, ok := p.RouteToCheck(m, carrierCode(i), "N2", 0, false); ok {
				out.found++
			}
		}
		got = p.Reads()
		out.routes = got.Swaps - was.Swaps
		if got.Whole != 1 {
			t.Errorf("%d carriers: the plan made its index of the joined lines %d times, want 1 time", n, got.Whole)
		}
		return out
	}
	small, large := count(12), count(48)
	if small.lines != 240 || small.groups != 68 {
		t.Errorf("12 carriers: the readers went over %d lines, want 240, and the joined lines were found from %d lines, want 68", small.lines, small.groups)
	}
	if small.found < 4 || small.routes == 0 {
		t.Errorf("12 carriers: the plan found a swap to the check for %d carriers and went over %d lines for it: the test tries nothing", small.found, small.routes)
	}
	if want := (steps{4 * small.lines, 4 * small.groups, 4 * small.routes, 4 * small.found}); large != want {
		t.Errorf("48 carriers cost %+v steps, want 4 times the %+v of 12 carriers: %+v", large, small, want)
	}
}

// No reader goes over each line or each swapped leg of the plan but the
// ones that are named here. A reader of 1 carrier has its lines from
// linesOf, and the lines that a swap joined from group and beside. Only
// joins.go writes the swapped legs.
func TestTheWholePlanIsReadInNamedPlaces(t *testing.T) {
	whole := regexp.MustCompile(`range (all|p\.rotAll|p\.ac|p\.acLine|p\.left|p\.night|p\.maint|p\.ferries)\s*\{`)
	writes := regexp.MustCompile(`(p\.ac(Line)?\[[^\]]*\]\s*(,[^=]*)?=[^=])|(p\.ac(Line)?\s*(,[^=]*)?=[^=])|(delete\(p\.ac(Line)?\b)`)
	// The passes over the whole plan: the build of the day and of its
	// indexes, the saved day, and the 3 lists that a page asks for.
	want := map[string]int{
		"dayplan.go":  1, // each line of the day is worked when the day is built
		"defects.go":  2, // the index of the lines by carrier, and the defects of each aircraft for a saved day
		"flow.go":     2, // a list of airports that is named all
		"gates.go":    1, // the gates of each airport
		"joins.go":    1, // the index of the joined lines made again
		"lines.go":    4, // the lines that rested, Left and Ferries, and the look again at the ride of a ferry's pilots (rideAgain: the lines that have a ferry, which are few)
		"maint.go":    1, // the maintenance stations of the schedule
		"pairing.go":  1, // the duties of the schedule
		"snapshot.go": 2, // the saved day
	}
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 20 {
		t.Fatalf("the files of the package: %d, %v", len(files), err)
	}
	got := map[string]int{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if whole.MatchString(code) {
				got[name]++
				if want[name] == 0 {
					t.Errorf("%s:%d goes over the whole plan: %s\n\ta reader of 1 carrier has its lines from p.linesOf(all, carrier), and the lines that a swap joined from p.group(line)", name, i+1, strings.TrimSpace(line))
				}
			}
			if name != "joins.go" && writes.MatchString(code) {
				t.Errorf("%s:%d writes the swapped legs: %s\n\tgiveLeg, ownLeg and setSwaps of joins.go keep the index of the joined lines", name, i+1, strings.TrimSpace(line))
			}
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the passes over the whole plan by file are %v, and the test knows %v", got, want)
	}
}
