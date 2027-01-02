package sim

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
)

// memberIDs is the numbers of the members of a duty, in order.
func memberIDs(s *Sim, tail string, n int) []string {
	var out []string
	for _, tag := range s.Workforce.CrewOf("UA", tail, n) {
		if f := strings.Fields(tag); len(f) > 1 {
			out = append(out, f[1])
		}
	}
	sort.Strings(out)
	return out
}

// The first day of a world has no day before: the report has L4 as not
// held on it, with the cause, and not as a pass. From the second day L4 is
// held, and the picture has each member where the roster has the member's
// place, with the words "the day before ended there".
//
// In the world of the laws the first duty of N1 is ORD-DEN, DEN-ORD and
// ORD-DEN: its crew, of Chicago, lands at Denver at 1500 and is released
// at 1515. On day 2 the first duty from Denver that ends at Chicago is the
// first duty of N2, with a report at 0530: 14 hours 15 minutes of rest.
// Its members fly it, and the picture has them at Denver when the day
// begins.
func TestTheReportHoldsL4FromTheSecondDay(t *testing.T) {
	s := bootLaws(t)
	l4 := func() LawCheck {
		for _, c := range s.Invariants().Laws {
			if c.Law == "L4" {
				return c
			}
		}
		return LawCheck{}
	}
	pic := s.lawsPictureAt("UA", lawsStart)
	if c := l4(); len(pic.Members) == 0 || c.Checked != 0 || c.Breaches != 0 || c.NotHeld != len(pic.Members) || !strings.HasPrefix(c.WhyNot, "the first day of a world has no day before") {
		t.Fatalf("L4 on the first day: %+v, want the %d members not held, with the cause", c, len(pic.Members))
	}
	for _, m := range pic.Members {
		if m.Night {
			t.Errorf("%s has a day before on the first day", m.ID)
		}
	}
	out := memberIDs(s, "N1", 1)
	if len(out) != 5 {
		t.Fatalf("the first duty of N1 has %v, want 5 members", out)
	}
	s.Workforce.NextDay()
	s.planNewDay()
	for _, id := range out {
		if at := s.Workforce.Place("UA", id); at != "DEN" {
			t.Errorf("%s is at %q after day 1, want DEN", id, at)
		}
	}
	// Each member of a duty from Denver was at Denver when the day began.
	// The night left 2 crews of Chicago at Denver: the crew of N1, and the
	// crew of N3, which is to land at 1530. 2 duties of day 2 from Denver
	// end at Chicago: the first duty of N2, with a report at 0530, and the
	// second duty of N1, with a report at 1445. The crew that was
	// released first has the first of the 2, and the other crew the
	// second. The world of the laws draws delays for its day: on a day
	// with none the crew of N1 is released first, and on 1 January 2027
	// its last leg was 92 minutes late and the crew of N3 was. Until then
	// this test had the crew of N1 on the first duty of N2 on each day.
	// A member of the crew who is sick on day 2, or over a limit of the
	// member's own record, does not fly: 4 of the 5 or more are the same.
	var back []string
	same := -1
	for _, duty := range []struct {
		tail string
		n    int
	}{{"N2", 1}, {"N1", 2}} {
		ids, n := memberIDs(s, duty.tail, duty.n), 0
		for _, id := range ids {
			if at := s.Workforce.Place("UA", id); at != "DEN" {
				t.Errorf("%s flies duty %d of %s from Denver on day 2, and began the day at %q", id, duty.n, duty.tail, at)
			}
			for _, was := range out {
				if id == was {
					n++
				}
			}
		}
		if n > same {
			back, same = ids, n
		}
	}
	if len(back) != 5 || same < 4 {
		t.Errorf("of the 2 duties of day 2 from Denver to Chicago, the one with the most of the crew that the night left at Denver, %v, has %v\nwant 4 or more of that crew on 1 duty", out, back)
	}
	pic = s.lawsPictureAt("UA", lawsStart)
	seen := 0
	for _, m := range pic.Members {
		at := s.Workforce.Place("UA", m.ID)
		if !m.Night || at == "" || m.Start != at {
			t.Errorf("%s begins day 2 at %q in the picture (the day before: %v), and the roster has the member at %q", m.ID, m.Start, m.Night, at)
		}
		for _, id := range out {
			if m.ID == id {
				seen++
				if m.Start != "DEN" {
					t.Errorf("%s begins day 2 at %q in the picture, want DEN", id, m.Start)
				}
			}
		}
	}
	if seen != 5 {
		t.Errorf("the picture of day 2 has %d of the 5 members", seen)
	}
	if c := l4(); c.Checked != len(pic.Members) || c.Checked == 0 || c.NotHeld != 0 || c.WhyNot != "" || c.Breaches != 0 {
		t.Errorf("L4 on the second day: %+v, want the %d members held and no breach", c, len(pic.Members))
	}
}

// The roster of a carrier whose own day turns is told how the day that
// ends was flown. In a world by the local clock the carrier is in the new
// day of the world when its roster closes the day, and the world has the
// plan of the new day by then.
//
// The line of N1 is UA1 BOS-ORD 0700-0900 and UA2 ORD-BOS 1000-1200. UA1
// flies, and operations cancel UA2. The world then has the plan of the
// next day, in which each leg flies. The roster closes the day of UA with
// the plan of the day that ends: the last leg that flew landed at ORD, and
// the 5 members of the duty are at ORD. By the plan of the new day the
// duty ends at BOS.
func TestTheRosterOfACarrierWhoseOwnDayTurnsHasTheDayThatEnds(t *testing.T) {
	s := nightWorldFrom("BOS", "ORD", false)
	one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
	crew := memberIDs(s, "N1", 1)
	if len(crew) != 5 {
		t.Fatalf("the duty of N1 has %v, want 5 members", crew)
	}
	s.clock.Sync(time.Now(), 9*60+30, 0)
	s.fate.Depart(one, 7*60)
	s.fate.Update(two, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.replan(two)
	old := s.fate
	s.fate = dayplan.BuildWith(s.Manifest, old.Day.AddDate(0, 0, 1), nil, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true})
	if s.dayPlan("UA") == old || s.fateOf(two).Cancelled {
		t.Fatal("the world does not have the plan of the new day, in which UA2 flies")
	}
	s.turnRosters(old, []string{"UA"})
	for _, id := range crew {
		if at := s.Workforce.Place("UA", id); at != "ORD" {
			t.Errorf("%s is at %q after the day, want ORD: UA2 did not fly", id, at)
		}
	}
	if s.od.ending.Load() != nil || s.endPlan("UA") != s.fate {
		t.Error("after the turn the world still answers from the plan of the day that ended")
	}
}
