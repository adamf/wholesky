package dayplan

import (
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/crew"

	"github.com/adamf/wholesky/internal/world"
)

// oneReserveCrew is a roster with 1 reserve crew, at ORD, the 1 crew base.
// The crew takes the duty that asks first, for a callout at ORD or for a
// positioning from ORD, and is on call again when the plan takes each
// callout of that duty back. sick is the duties whose own crew has called
// in sick, and over the duties whose reserve crew cannot fly 2 legs. until
// is the minute of the day after which the reserve crew of a duty cannot
// be on a leg.
type oneReserveCrew struct {
	has        string
	sick, over map[string]bool
	until      map[string]int
	// rewinds is the callouts that the plan kept at each Rewind of a duty,
	// by the duty.
	rewinds map[string][]int
}

// tooLate says the last leg of a duty is in after the minute until which
// the reserve crew of the duty can be on a leg.
func (s *oneReserveCrew) tooLate(d DutyRef) bool {
	n := len(d.Duty.Legs)
	return s.until[d.ID()] > 0 && n > 0 && d.Duty.Legs[n-1].Arrive.After(testDay.Add(time.Duration(s.until[d.ID()])*time.Minute))
}

func (s *oneReserveCrew) take(d DutyRef) bool {
	if (s.has != "" && s.has != d.ID()) || s.tooLate(d) {
		return false
	}
	s.has = d.ID()
	return true
}
func (s *oneReserveCrew) Assign(DutyRef) (bool, string) { return true, "" }
func (s *oneReserveCrew) Check(d DutyRef) crew.Verdict  { return s.Could(d) }
func (s *oneReserveCrew) Could(d DutyRef) crew.Verdict {
	switch {
	case d.Relief == 0 && s.sick[d.ID()]:
		return crew.Verdict{Reason: "captain UA-CA-00001 called in sick"}
	case d.Relief > 0 && s.over[d.ID()] && len(d.Duty.Legs) > 1:
		return crew.Verdict{Reason: "2 legs are over the limit of the reserve crew"}
	case d.Relief > 0 && s.tooLate(d):
		return crew.Verdict{Reason: "the duty of the reserve crew ends after its limit"}
	}
	return crew.Verdict{Legal: true}
}
func (s *oneReserveCrew) Reserve(d DutyRef, station string) bool {
	return station == "ORD" && s.take(d)
}
func (s *oneReserveCrew) Position(d DutyRef, base string) bool { return base == "ORD" && s.take(d) }
func (s *oneReserveCrew) Rewind(d DutyRef, keep int) {
	if s.rewinds == nil {
		s.rewinds = map[string][]int{}
	}
	s.rewinds[d.ID()] = append(s.rewinds[d.ID()], keep)
	if keep == 0 && s.has == d.ID() {
		s.has = ""
	}
}
func (s *oneReserveCrew) Base(_, _, station string) bool        { return station == "ORD" }
func (s *oneReserveCrew) BaseFor(string, string, string) string { return "ORD" }
func (s *oneReserveCrew) Ferry(DutyRef, string) bool            { return false }
func (s *oneReserveCrew) Unassign(DutyRef)                      {}
func (s *oneReserveCrew) Flown(DutyRef)                         {}

// positionedWorld is 3 aircraft of a carrier whose 1 crew base is ORD.
//
//	N1: UA2 LAX-ORD 1700-2100. Its crew is at LAX, which has no reserve.
//	N2: UA13 ORD-LAX 1200-1645, the flight that a crew from ORD can ride.
//	N3: UA21 ORD-BOS 1500-1700.
func positionedWorld() (*world.Manifest, world.Flight, world.Flight, world.Flight) {
	leg := func(n, tail, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738"}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0002", "N1", "LAX", "ORD", 17*60, 21*60),
		leg("0013", "N2", "ORD", "LAX", 12*60, 16*60+45),
		leg("0021", "N3", "ORD", "BOS", 15*60, 17*60),
	}}
	return m, m.Flights[0], m.Flights[1], m.Flights[2]
}

// A positioned crew that has reported for its ride is on its way, and the
// plan made again keeps it (item C of the owner's lists of 31 December
// 2026: "a positioned reserve crew can vanish without a word").
//
// At 1000 the crew of UA2, the 1700 from LAX, calls in sick. LAX has no
// reserve, and UA2 is cancelled for crew. A seat positions the reserve
// crew of ORD on UA13, which leaves ORD at 1200 and is at LAX at 1645. The
// crew reports at 1100, 1 hour before its ride. It is at the aircraft 30
// minutes after the ride is in, at 1715: UA2 leaves at 1715, 15 minutes
// late.
//
// The plan is made again at 1100, the minute of the report. At 1230 UA13
// is in the air with the crew on board, and the crew of UA21, the 1500 from ORD,
// calls in sick. The lines of N1 and N3 are worked in 1 pass, and UA21 is
// worked before UA2: it leaves first. The reserve crew is not at ORD. UA21
// has no reserve and is cancelled for crew, and UA2 leaves at 1715 with the
// crew that rode to it. Until 1 January 2027 the pass took the callout of
// UA2 back, UA21 had the reserve crew, and UA2 was cancelled for crew with
// its crew in the air on UA13.
func TestAPositionedCrewThatHasReportedKeepsItsLeg(t *testing.T) {
	m, two, ride, base := positionedWorld()
	staff := &oneReserveCrew{sick: map[string]bool{}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	staff.sick["UA/N1/1"] = true
	p.Replan(m, "UA", "N1", 10*60)
	if a := p.Of(two); !a.ForCrew() {
		t.Fatalf("UA2 with a sick crew at LAX: %+v", a)
	}
	pos, _ := p.Position(m, two, "ORD", ride, 10*60)
	if a := p.Of(two); !pos.Used || pos.Arrives != 16*60+45 || pos.Reported || a.Cancelled || !a.Reserve || a.DepDelay != 15 {
		t.Fatalf("the positioning at 1000: %+v, and UA2 %+v\nwant the crew at LAX at 1645, and UA2 at 1715", pos, a)
	}
	p.Replan(m, "UA", "N1", 10*60+59)
	if pos, _ := p.Positioned(two); !pos.Used || pos.Reported {
		t.Fatalf("the positioning at 1059, 1 minute before the report: %+v", pos)
	}
	p.Replan(m, "UA", "N1", 11*60)
	if pos, _ := p.Positioned(two); !pos.Used || !pos.Reported {
		t.Fatalf("the positioning at 1100, the minute of the report: %+v", pos)
	}
	p.Depart(ride, 12*60)
	staff.sick["UA/N3/1"] = true
	both := func(now int) {
		p.mu.Lock()
		p.work(m, []string{"UA/N1", "UA/N3"}, now, true)
		p.mu.Unlock()
	}
	both(12*60 + 30)
	pos, _ = p.Positioned(two)
	if a := p.Of(two); a.Cancelled || !a.Reserve || a.DepDelay != 15 || !pos.Used || pos.Lost != "" || staff.has != "UA/N1/1" {
		t.Errorf("UA2 at 1230, with its crew in the air on UA13: %+v, the positioning %+v, and the reserve crew has %q\nwant UA2 at 1715 with that crew", a, pos, staff.has)
	}
	if a := p.Of(base); !a.ForCrew() || a.Reserve {
		t.Errorf("UA21 at 1230: %+v\nwant it cancelled for crew: the reserve crew is on its way to LAX", a)
	}
	if got := staff.rewinds["UA/N1/1"]; len(got) == 0 || got[len(got)-1] != 1 {
		t.Errorf("the pass of 1230 kept %v callouts of the duty of UA2, want 1 in the last", got)
	}
	// The same pass again is the same plan.
	both(12*60 + 30)
	if a, b := p.Of(two), p.Of(base); a.Cancelled || a.DepDelay != 15 || !b.ForCrew() {
		t.Errorf("after the same pass again: UA2 %+v and UA21 %+v", a, b)
	}
}

// A positioned crew that has not reported is at its base, and a leg that
// the pass works first has it. The crew of UA2 is sick at 1000 and the
// reserve crew of ORD is positioned on UA13: it reports at 1100. At 1030
// the crew of UA21, the 1500 from ORD, calls in sick, and the 2 lines are
// worked in 1 pass. UA21 leaves before UA2 and asks first: it has the
// reserve crew, 90 minutes after its time, at 1630. UA2 has no crew, and
// its reason says that the positioned crew does not come.
func TestAPositionedCrewThatHasNotReportedCanBeTaken(t *testing.T) {
	m, two, ride, base := positionedWorld()
	staff := &oneReserveCrew{sick: map[string]bool{"UA/N1/1": true}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	p.Replan(m, "UA", "N1", 10*60)
	if pos, _ := p.Position(m, two, "ORD", ride, 10*60); !pos.Used || pos.Reported {
		t.Fatalf("the positioning at 1000: %+v", pos)
	}
	staff.sick["UA/N3/1"] = true
	p.mu.Lock()
	p.work(m, []string{"UA/N1", "UA/N3"}, 10*60+30, true)
	p.mu.Unlock()
	if a := p.Of(base); a.Cancelled || !a.Reserve || a.DepDelay != 90 || staff.has != "UA/N3/1" {
		t.Errorf("UA21 at 1030: %+v, and the reserve crew has %q\nwant UA21 at 1630 with the reserve crew", a, staff.has)
	}
	pos, _ := p.Positioned(two)
	if a := p.Of(two); !a.ForCrew() || pos.Used || pos.Reported || !strings.HasSuffix(a.Reason, ", and the reserve crew from ORD does not come: no reserve at ORD can fly the rest of the duty") {
		t.Errorf("UA2 at 1030: %+v, and the positioning %+v\nwant it cancelled for crew, with the words of the crew that does not come", a, pos)
	}
}

// A positioned crew that has reported does not come when its ride does not
// fly, and is on call again. The crew reported at 1100 for UA13. At 1145
// operations cancel UA13. UA2 is cancelled for crew, its reason says that
// the crew does not come, and the reserve crew is free for another leg.
//
// A positioned crew that has reported, and that cannot fly the leg at the
// times of the day as it now is, does not take it. The reserve crew of the
// duty of UA2 cannot be on a leg after 2400. At 1130 the crew has reported
// and UA2 is at 1715, in at 2115. At 1140 UA2 has a delay of its own of 300
// minutes: it would leave at 2200 and be in at 0200. The crew does not
// take it, and the roster, which is then asked as for each other leg, has
// no reserve that can. UA2 is cancelled for crew, its reason says that the
// crew does not come, and the reserve crew is on call again.
//
// The callouts of a duty stand in their order. The reserve crew cannot
// fly 2 legs. The duty of N4 is UA31 ORD-LAX 1300 and UA32 LAX-ORD 1800,
// and at 1000 its crew calls in sick: the reserve crew has the duty from
// UA31, and cannot fly UA32. The seat positions the crew on UA13 for UA32:
// 1 crew has the 2 callouts. UA31 has not left, and it had a reserve crew:
// no callout of the duty stands when the plan is made again after the
// report, and each is asked again.
func TestAPositionedCrewThatHasReportedAndDoesNotCome(t *testing.T) {
	m, two, ride, _ := positionedWorld()
	staff := &oneReserveCrew{sick: map[string]bool{"UA/N1/1": true}}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	p.Replan(m, "UA", "N1", 10*60)
	p.Position(m, two, "ORD", ride, 10*60)
	p.Replan(m, "UA", "N1", 11*60+30)
	if pos, _ := p.Positioned(two); !pos.Used || !pos.Reported || staff.has != "UA/N1/1" {
		t.Fatalf("the positioning at 1130: %+v, and the reserve crew has %q", pos, staff.has)
	}
	p.Update(ride, func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 11*60+45)
	pos, _ := p.Positioned(two)
	if a := p.Of(two); !a.ForCrew() || pos.Used || pos.Reported || pos.Lost != "the flight that the crew was to ride is cancelled" || staff.has != "" {
		t.Errorf("UA2 at 1145, with UA13 cancelled: %+v, the positioning %+v, and the reserve crew has %q\nwant UA2 cancelled for crew and the reserve crew on call again", a, pos, staff.has)
	}

	staff = &oneReserveCrew{sick: map[string]bool{"UA/N1/1": true}, until: map[string]int{"UA/N1/1": 24 * 60}}
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	p.Replan(m, "UA", "N1", 10*60)
	p.Position(m, two, "ORD", ride, 10*60)
	p.Replan(m, "UA", "N1", 11*60+30)
	if pos, _ := p.Positioned(two); !pos.Used || !pos.Reported || p.Of(two).DepDelay != 15 {
		t.Fatalf("the positioning at 1130: %+v, and UA2 %+v", pos, p.Of(two))
	}
	p.Update(two, func(pf *Flight) { pf.Own = 300 })
	p.Replan(m, "UA", "N1", 11*60+40)
	pos, _ = p.Positioned(two)
	if a := p.Of(two); !a.ForCrew() || pos.Used || staff.has != "" ||
		!strings.HasSuffix(a.Reason, ", and the reserve crew from ORD does not come: no reserve at ORD can fly the rest of the duty") {
		t.Errorf("UA2 at 1140, with 300 minutes of its own: %+v, the positioning %+v, and the reserve crew has %q\nwant UA2 cancelled for crew: the crew that rode cannot fly it", a, pos, staff.has)
	}

	m.Flights = append(m.Flights,
		world.Flight{Carrier: "UA", Number: "0031", From: "ORD", To: "LAX", DepMin: 13 * 60, ArrMin: 17 * 60, Tail: "N4", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0032", From: "LAX", To: "ORD", DepMin: 18 * 60, ArrMin: 22 * 60, Tail: "N4", Equipment: "738"})
	out, back := m.Flights[3], m.Flights[4]
	staff = &oneReserveCrew{sick: map[string]bool{"UA/N4/1": true}, over: map[string]bool{"UA/N4/1": true}}
	p = BuildWith(m, testDay, onTime, Options{Calm: true, NoAirports: true, NoDefects: true, Staff: staff})
	p.Replan(m, "UA", "N4", 10*60)
	if a, b := p.Of(out), p.Of(back); a.Cancelled || !a.Reserve || !b.ForCrew() {
		t.Fatalf("the duty of N4 at 1000: UA31 %+v and UA32 %+v\nwant UA31 with the reserve crew, and UA32 cancelled for crew", a, b)
	}
	if pos, _ := p.Position(m, back, "ORD", ride, 10*60); !pos.Used {
		t.Fatalf("the positioning for UA32: %+v", pos)
	}
	p.Replan(m, "UA", "N4", 11*60+30)
	if pos, _ := p.Positioned(back); !pos.Used || !pos.Reported {
		t.Fatalf("the positioning for UA32 at 1130: %+v", pos)
	}
	staff.rewinds = nil
	p.Replan(m, "UA", "N4", 11*60+40)
	if got := staff.rewinds["UA/N4/1"]; len(got) != 1 || got[0] != 0 {
		t.Errorf("the pass of 1140 kept %v callouts of the duty of N4, want 0: UA31 has not left, and had a reserve crew", got)
	}
	if a, b := p.Of(out), p.Of(back); a.Cancelled || !a.Reserve || b.Cancelled || !b.Reserve {
		t.Errorf("the duty of N4 at 1140: UA31 %+v and UA32 %+v\nwant each with a reserve crew", a, b)
	}
}
