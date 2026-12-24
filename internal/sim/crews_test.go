package sim

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The crew line of a flight names the duty by the aircraft of the duty's
// first leg, and says which flight the crew comes off when it changes
// aircraft. The delay line has the wait for that crew.
func TestTheCrewLineNamesTheFlightThatTheCrewComesOff(t *testing.T) {
	delay, crew := fateLines(dayplan.Flight{Duty: 2}, "")
	if delay != "" || crew != "duty 2 of the tail's day · legal" {
		t.Errorf("a flight whose crew is on its aircraft: %q, %q", delay, crew)
	}
	delay, crew = fateLines(dayplan.Flight{Duty: 1, DutyTail: "N1", DepDelay: 85, LateCrew: 85}, "UA11 on N1, in at 1230")
	if delay != "85m: late crew from another aircraft 85m" {
		t.Errorf("the delay line is %q", delay)
	}
	if crew != "duty 1 of the day of N1 · the crew comes off UA11 on N1, in at 1230 · legal" {
		t.Errorf("the crew line is %q", crew)
	}
	// The second leg that the crew flies on the other aircraft.
	if _, crew = fateLines(dayplan.Flight{Duty: 1, DutyTail: "N1", Extended: true}, ""); crew != "duty 1 of the day of N1 · legal on the two-hour extension" {
		t.Errorf("the crew line is %q", crew)
	}
	// The words that a model's view of the day ranks a flight by stay.
	if _, crew = fateLines(dayplan.Flight{Duty: 1, DutyTail: "N1", Cancelled: true, Reason: "crew: the crew is at BOS"}, "UA11 on N1, which is cancelled"); crew != "duty 1 of the day of N1 · the crew comes off UA11 on N1, which is cancelled · timed out, cancelled" {
		t.Errorf("the crew line is %q", crew)
	}
}

// crewSim is a world with no machine behind it, for what a plan says of
// its crews: United, with its hub at Chicago, and 2 aircraft whose crews
// change with each other there.
//
//	N1: UA11 BOS-ORD 0800-1000, UA12 ORD-DEN 1300-1500
//	N2: UA21 LGA-ORD 0900-1100, UA22 ORD-MSP 1145-1300
func crewSim(late int) (*Sim, *world.Manifest) {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 180, Equipment: "320", Tail: tail}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0011", "BOS", "ORD", 8*60, 10*60, "N1"),
		leg("0012", "ORD", "DEN", 13*60, 15*60, "N1"),
		leg("0021", "LGA", "ORD", 9*60, 11*60, "N2"),
		leg("0022", "ORD", "MSP", 11*60+45, 13*60, "N2"),
	}}
	own := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0011" {
			return late, late
		}
		return 0, 0
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	return &Sim{Manifest: m, fate: dayplan.BuildWith(m, day, own, dayplan.Options{Calm: true, NoAirports: true})}, m
}

// UA11 lands 150 minutes late, at 1230. Its crew flies UA22 on N2 next,
// and UA22 waits 85 minutes for it.
func TestAFlightSaysWhichFlightItsCrewComesOff(t *testing.T) {
	s, m := crewSim(150)
	if got := s.crewFrom(m.Flights[3]); got != "UA11 on N1, in at 1230" {
		t.Errorf("the crew of UA22 comes off %q", got)
	}
	if got := s.crewFrom(m.Flights[1]); got != "UA21 on N2, in at 1100" {
		t.Errorf("the crew of UA12 comes off %q", got)
	}
	for _, i := range []int{0, 2} {
		if got := s.crewFrom(m.Flights[i]); got != "" {
			t.Errorf("the crew of UA%s begins its duty with it, and comes off %q", strings.TrimLeft(m.Flights[i].Number, "0"), got)
		}
	}
	fate := s.fate.Of(m.Flights[3])
	delay, crew := fateLines(fate, s.crewFrom(m.Flights[3]))
	if delay != "85m: late crew from another aircraft 85m" || crew != "duty 1 of the day of N1 · the crew comes off UA11 on N1, in at 1230 · legal" {
		t.Errorf("UA22 says %q and %q", delay, crew)
	}
	// Operations cancel UA11.
	s.fate.Update(m.Flights[0], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.fate.Replan(m, "UA", "N1", 6*60)
	if got := s.crewFrom(m.Flights[3]); got != "UA11 on N1, which is cancelled" {
		t.Errorf("the crew of UA22 comes off %q", got)
	}
	// A night rule sends UA21 to Milwaukee.
	s.fate.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Divert, pf.CurfewAt = "MKE", "ORD" })
	if got := s.crewFrom(m.Flights[1]); got != "UA21 on N2, which lands at MKE" {
		t.Errorf("the crew of UA12 comes off %q", got)
	}
}

// The board and the operations centre show the crews that change aircraft
// on a world that runs. A flight is found whose crew comes off another
// aircraft, and the flight that the crew comes off is made late enough
// for the crew to be 30 minutes late for it.
//
// The carriers are tried in the order of their codes, so that the flight
// is the same in each run of a day. The first flight is taken that then
// waits for its crew: a crew that the 30 minutes take past a limit has a
// reserve, and its flight does not wait. The counts of the operations
// centre are held against the plan's own, and not against the counts
// before: a flight that is made late makes the later legs of its aircraft
// late, and one of those that waited for a crew can then wait no more.
func TestTheBoardAndTheOperationsCentreShowTheCrewsThatChangeAircraft(t *testing.T) {
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second})
	s.clock.Sync(time.Now(), 1, 0)
	w := seatWorld{s: s}
	codes := make([]string, 0, len(s.Tenants))
	for code := range s.Tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	var f, from world.Flight
	var fate dayplan.Flight
	found, tried := false, 0
	for _, code := range codes {
		for _, g := range s.Flights[code] {
			h, ok := s.fate.CrewChange(s.Manifest, g)
			if !ok || s.fate.Of(g).Cancelled || s.fate.Of(h).Cancelled || s.fate.Of(g).LateCrew != 0 || s.fate.Of(g).Reserve {
				continue
			}
			tried++
			// The flight in lands so that its crew is at the other aircraft
			// 30 minutes after that aircraft was to leave.
			was, to := s.fate.Of(h), s.fate.Of(g)
			more := g.DepMin + to.DepDelay + 30 - dayplan.CrewConnect - (h.ArrMin + was.ArrDelay)
			s.fate.Update(h, func(pf *dayplan.Flight) { pf.Own += was.DepDelay - pf.Own + more; pf.Recover = 0 })
			s.fate.Replan(s.Manifest, h.Carrier, h.Tail, 1)
			if now := s.fate.Of(g); now.LateCrew > 0 && !now.Cancelled {
				f, from, fate, found = g, h, now, true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		t.Fatalf("no flight of a carrier that this world runs waits for a crew from another aircraft, of %d that were tried: the test shows nothing", tried)
	}
	cc := f.Carrier
	var st struct {
		Crew, Delay string
		CrewWait    int
	}
	for _, x := range w.Flights(cc) {
		if x.Flight == f.Carrier+f.Number && x.From == f.From {
			st.Crew, st.Delay, st.CrewWait = x.Crew, x.Delay, x.CrewWait
		}
	}
	if want := fmt.Sprintf("duty %d of the day of %s · the crew comes off %s%s on %s", fate.Duty, from.Tail, from.Carrier, strings.TrimLeft(from.Number, "0"), s.fate.Aircraft(from)); !strings.HasPrefix(st.Crew, want) {
		t.Errorf("the board says %q of the crew, want it to begin %q", st.Crew, want)
	}
	if s.Workforce != nil {
		names := s.Workforce.CrewOf(cc, from.Tail, fate.Duty)
		if len(names) == 0 || !strings.Contains(st.Crew, names[0]) {
			t.Errorf("the board says %q of the crew, and the duty of %s has %v", st.Crew, from.Tail, names)
		}
	}
	if st.CrewWait != fate.LateCrew || !strings.Contains(st.Delay, fmt.Sprintf("late crew from another aircraft %dm", fate.LateCrew)) {
		t.Errorf("the board says %q and a wait of %d, and the plan has a wait of %d", st.Delay, st.CrewWait, fate.LateCrew)
	}
	// The plan's own counts for the carrier.
	var legs, minutes, changes int
	for _, g := range s.Flights[cc] {
		if a := s.fate.Of(g); a.LateCrew > 0 && !a.Cancelled {
			legs++
			minutes += a.LateCrew
		}
		if _, ok := s.fate.CrewChange(s.Manifest, g); ok {
			changes++
		}
	}
	v, ok := w.NOC(cc)
	if !ok {
		t.Fatalf("no operations centre for %s", cc)
	}
	b, _ := json.Marshal(v)
	var view struct {
		Day struct {
			LateCrew    int `json:"late_crew"`
			LateCrewMin int `json:"late_crew_min"`
			CrewChanges int `json:"crew_changes"`
		} `json:"day"`
	}
	if err := json.Unmarshal(b, &view); err != nil {
		t.Fatal(err)
	}
	if legs < 1 || minutes < fate.LateCrew || changes < 1 {
		t.Fatalf("the plan has %d legs that wait %d minutes and %d crews that change aircraft, and %s%s waits %d", legs, minutes, changes, f.Carrier, f.Number, fate.LateCrew)
	}
	if d := view.Day; d.LateCrew != legs || d.LateCrewMin != minutes || d.CrewChanges != changes {
		t.Errorf("the operations centre counts %+v, and the plan has %d legs that wait %d minutes and %d crews that change aircraft", d, legs, minutes, changes)
	}
}
