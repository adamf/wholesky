package workforce

import (
	"sort"
	"time"
)

// What the roster has for a reader that holds a carrier's day against the
// laws of a day of flying (internal/laws). Nothing here changes the
// roster.

// DutyCrew is the members of 1 duty: those who began it, and those who
// fly it after each callout.
type DutyCrew struct {
	// ID is the duty's name: the carrier, the tail of the line on which it
	// begins, and its number on that line (dayplan.DutyRef.ID). From is
	// where it begins.
	ID   string
	From string
	// Need is the members that the duty needs, by position, less the
	// flight attendants that it flies without, with their seats blocked.
	Need map[Group]int
	// Stages[0] is the crew that the roster gave the duty, and Stages[n]
	// the crew after n callouts.
	Stages []Stage
}

// Stage is the members who fly a duty after a count of callouts.
type Stage struct {
	// Report is when these members reported: for Stages[0] the report of
	// the duty, and after a callout the report of the reserves.
	Report  time.Time
	Members []StageMember
	// FDP is the most minutes of a pilot's duty from that report, with the
	// extension, by the count of its legs: FDP[0] with 1 leg. Block is the
	// most minutes of flying. They are of the rules that the roster holds
	// the duty to. The limits of a member's own history are not in them.
	FDP   []int
	Block int
}

// StageMember is 1 member of a stage.
type StageMember struct {
	ID    string
	Group Group
	// Fleet is the fleet that the member is qualified for. Base is the
	// member's crew base. Called says the member is a reserve who was
	// called out, and came on at this stage or a later one. Sick says the
	// member has called in sick.
	Fleet  Fleet
	Base   string
	Called bool
	Sick   bool
	// At is the airport where the member was when the day began: where
	// the member's day before ended, or the member's base. It is "" on
	// the first day of a roster, which has no day before.
	At string
}

// DutyCrews is the crews of the duties of the lines that a carrier sells,
// in the order of their names. The crews are of the carrier that flies
// each line.
func (w *Workforce) DutyCrews(carrier string) []DutyCrew {
	if w == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var out []DutyCrew
	for _, r := range w.rosters {
		if r == nil {
			// A carrier that this machine does not staff.
			continue
		}
		for id, ds := range r.duties {
			if ds.sched.Carrier != carrier {
				continue
			}
			block, length := dutySpan(ds.sched.Duty)
			dc := DutyCrew{ID: id, From: ds.sched.From, Need: complement(ds.sched.Seats, ds.sched.LongHaul, block, length)}
			// A ferry's own duty has no legs of the schedule, and pilots
			// only (Ferry).
			ferry := len(ds.sched.Keys) == 0
			if ferry {
				delete(dc.Need, FlightAttendant)
			}
			if dc.Need[FlightAttendant] > 0 {
				dc.Need[FlightAttendant] = max(dc.Need[FlightAttendant]-ds.short, 0)
			}
			// A roster with no day before says no place: each member
			// begins where the member's duty begins.
			at := func(m *Member) string {
				if !r.placed {
					return ""
				}
				return m.at
			}
			rules := rulesFor(ds.sched.LongHaul)
			stage := func(members []int32, report time.Time, from int) Stage {
				st := Stage{Report: report, Block: int(rules.FlightTimeLimit(report) / time.Minute)}
				for n := 1; n <= 8; n++ {
					st.FDP = append(st.FDP, int((rules.FDPLimit(report, n)+rules.Extension)/time.Minute))
				}
				for _, i := range members {
					m := &r.Members[i]
					called := false
					for _, rl := range ds.reliefs[:from] {
						for _, j := range rl.got {
							called = called || j == i
						}
					}
					if ferry {
						called = true
					}
					st.Members = append(st.Members, StageMember{ID: m.ID, Group: m.Group, Fleet: m.Fleet, Base: m.Base, Called: called, Sick: m.sick, At: at(m)})
				}
				return st
			}
			members := append([]int32(nil), ds.crew...)
			stages := make([]Stage, len(ds.reliefs)+1)
			for n := len(ds.reliefs); n >= 0; n-- {
				report := ds.sched.Duty.Report
				if n > 0 {
					report = ds.reliefs[n-1].report
				}
				stages[n] = stage(members, report, n)
				if n > 0 {
					members = append(without(members, ds.reliefs[n-1].got), ds.reliefs[n-1].out...)
				}
			}
			dc.Stages = stages
			out = append(out, dc)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
