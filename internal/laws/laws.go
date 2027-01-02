// Package laws is the laws that a day of flying obeys, and a checker that
// holds a picture of a carrier's day against them.
//
// The package knows no simulator. A picture is plain data: each leg with
// its aircraft, its airports and its times, each crew member with the legs
// that the member works or rides, and the minute of the day. The limits
// that a law uses come with the picture, from the constants of the model
// that made it. Check gives the violations of 1 picture. Same, Exchanged
// and Answered hold 2 pictures against the laws of a change.
//
// The laws are in docs/laws.md, each with the fault that it came from.
package laws

import (
	"fmt"
	"sort"
	"strings"
)

// Law is the number of a law.
type Law string

// The laws.
const (
	// Place: an aircraft is in 1 place.
	Place Law = "L1"
	// OneThing: an aircraft does 1 thing at a time.
	OneThing Law = "L2"
	// TakesTime: a leg takes time.
	TakesTime Law = "L3"
	// CrewPlace: a crew member is in 1 place and does 1 thing at a time.
	CrewPlace Law = "L4"
	// HasCrew: a leg that leaves has its crew.
	HasCrew Law = "L5"
	// NoPast: nothing leaves in the past.
	NoPast Law = "L6"
	// Causes: a leg leaves when the last thing that it needs is there.
	Causes Law = "L7"
	// Again: to plan again with no news changes nothing.
	Again Law = "L8"
	// Exchanges: an exchange exchanges.
	// The event of a coupon has the name Exchange (coupon.go).
	Exchanges Law = "L9"
	// Trial: a trial changes nothing.
	Trial Law = "L10"
	// Choice: a choice among equals has a rule.
	Choice Law = "L11"
	// TrueAnswer: an answer is true.
	TrueAnswer Law = "L12"
	// Booking and Cabin are the laws of the books. This package has their
	// numbers and their sentences. The checks are in internal/sim
	// (invariants.go) and are not made from a picture.
	Booking Law = "L13"
	Cabin   Law = "L14"
)

// Rule is a law in words: its name, 1 sentence, and the limits that it
// uses. A limit is a field of the picture, and the model that makes the
// picture gives it from its own constants.
type Rule struct {
	Law      Law    `json:"law"`
	Name     string `json:"name"`
	Sentence string `json:"sentence"`
	Limits   string `json:"limits"`
	// Class is the class of thing whose invariant the law is. It is empty
	// for a law of a change, which holds for each class.
	Class Class `json:"class,omitempty"`
}

// Rules is each law, in the order of the numbers.
var Rules = []Rule{
	{Place, "an aircraft is in 1 place", "Each leg of an aircraft leaves from the airport at which the leg before it arrived, and the first from where the aircraft began the day.", "Aircraft.Start. A ferry is a leg. A cancelled leg does not move the aircraft.", ClassAircraft},
	{OneThing, "an aircraft does 1 thing at a time", "No 2 legs of an aircraft are in the air together, and a leg leaves a turn or more after the leg before it arrived.", "Leg.Turn, the least minutes on the ground before the leg.", ClassAircraft},
	{TakesTime, "a leg takes time", "No leg is shorter than its distance at the speed of its type, with the time on the ground at each end.", "Leg.MinBlock, the least minutes from the gate to the gate.", ClassFlight},
	{CrewPlace, "a crew member is in 1 place and does 1 thing at a time", "The legs of a member are a chain as those of an aircraft are, and a member comes to another airport only on a leg that flies.", "Member.Start, Limits.CrewConnect and Limits.PositionConnect.", ClassCrew},
	{HasCrew, "a leg that leaves has its crew", "A leg that leaves has each member that its type needs, each is qualified for the type and not sick, and each is inside the limits of the duty at the end of the leg.", "Leg.Needs, Leg.Fleet, Member.Fleet, Member.Report, Member.Release, Member.FDP and Member.Block.", ClassCrew},
	{NoPast, "nothing leaves in the past", "A leg that has not left has no departure before the present.", "Picture.Now and Picture.Grace, the length of a turn of the loop that flies the departures.", ClassFlight},
	{Causes, "a leg leaves when the last thing that it needs is there", "A leg does not leave before its time of the schedule or before its slot, and each minute of its delay has a cause.", "Leg.Earliest, Leg.Slot and Leg.Waits.", ClassFlight},
	{Again, "to plan again with no news changes nothing", "A plan that is made again from its own result is that result.", "None.", ""},
	{Exchanges, "an exchange exchanges", "2 legs that exchange slots have the 2 times that they had before, and each can be at its new time.", "Leg.SlotAt and Leg.SchedArr.", ClassSlot},
	{Trial, "a trial changes nothing", "A question of what a change would do leaves the day as it was.", "None.", ""},
	{Choice, "a choice among equals has a rule", "The same day and the same command give the same result in each run.", "None.", ""},
	{TrueAnswer, "an answer is true", "A command that says done has changed the day as it was asked, and a command that says no gives the state as it is.", "Leg.Final, which says the world has heard a cancellation.", ""},
	{Booking, "a booking stays", "A booking is there until the flight has left, or the passenger has another flight or the money back.", "Checked on the books, not on a picture.", ClassCoupon},
	{Cabin, "a cabin is not oversold", "A cabin does not sell more than it is allowed by any door, and a seat that 2 carriers sell is counted 1 time.", "Checked on the books, not on a picture.", ClassCabin},
}

// Invariants holds a picture against the invariants of 1 class of thing:
// the violations of Check that are of the laws of the class.
func Invariants(c Class, p Picture) []Violation {
	var out []Violation
	for _, v := range Check(p) {
		if RuleOf(v.Law).Class == c {
			out = append(out, v)
		}
	}
	return out
}

// RuleOf is the words of a law.
func RuleOf(l Law) Rule {
	for _, r := range Rules {
		if r.Law == l {
			return r
		}
	}
	return Rule{Law: l}
}

// Picture is a carrier's day at 1 minute.
type Picture struct {
	Carrier string `json:"carrier"`
	// Now is the minute of the day, and -1 before the day begins. Grace is
	// the minutes for which a leg whose time has come can be on the ground:
	// the length of a turn of the loop that flies the departures.
	Now   int `json:"now"`
	Grace int `json:"grace,omitempty"`
	// Crewed says the picture names the crews. Without it the laws of the
	// crews (L4 and L5) are not checked.
	Crewed   bool       `json:"crewed"`
	Aircraft []Aircraft `json:"aircraft"`
	Legs     []Leg      `json:"legs"`
	Members  []Member   `json:"members,omitempty"`
	Limits   Limits     `json:"limits"`
}

// Limits is the limits of the model that are not of 1 leg or 1 member.
type Limits struct {
	// CrewConnect is the least minutes from a member's arrival on 1
	// aircraft to the departure of the member's next leg on another.
	// PositionConnect is the same after a leg that the member rode.
	CrewConnect     int `json:"crew_connect"`
	PositionConnect int `json:"position_connect"`
}

// Aircraft is 1 aircraft and the airport where it begins the day. With no
// Start, the aircraft begins where its first leg leaves.
type Aircraft struct {
	Tail  string `json:"tail"`
	Start string `json:"start,omitempty"`
}

// Leg is 1 flight or 1 ferry of the day.
type Leg struct {
	// ID names the leg in the picture. Ferry says it is a ferry.
	ID    string `json:"id"`
	Ferry bool   `json:"ferry,omitempty"`
	// Aircraft is the tail that flies the leg, and "" when the schedule
	// names none: such a leg is in no chain.
	Aircraft string `json:"aircraft"`
	// From is where the leg leaves, and To where it lands: the airport of
	// a diversion for a leg that lands at another airport.
	From string `json:"from"`
	To   string `json:"to"`
	// SchedDep and SchedArr are the times of the schedule. Dep and Arr are
	// the times of the plan, or the times at which the leg flew. All are
	// minutes of the day.
	SchedDep int `json:"sched_dep"`
	SchedArr int `json:"sched_arr"`
	Dep      int `json:"dep"`
	Arr      int `json:"arr"`
	// Cancelled says the leg does not fly. Final says the world has heard
	// the cancellation. Left says the leg has left. Diverted says To is
	// another airport than the destination of the schedule.
	Cancelled bool `json:"cancelled,omitempty"`
	Final     bool `json:"final,omitempty"`
	Left      bool `json:"left,omitempty"`
	Diverted  bool `json:"diverted,omitempty"`
	// Turn is the least minutes on the ground that the aircraft needs
	// before the leg. MinBlock is the least minutes of the leg from the
	// gate to the gate. 0 is no limit.
	Turn     int `json:"turn"`
	MinBlock int `json:"min_block"`
	// GapAfter is the ID of the leg before this one on its line, when the
	// schedule itself does not join the 2: a recorded day has such legs,
	// and the record has no positioning flight between them. Check does
	// not call that gap a violation. Lines does.
	GapAfter string `json:"gap_after,omitempty"`
	// Earliest is the minute before which the leg does not leave: its
	// time of the schedule, or the time of the record of a recorded day.
	// Slot is the minute before which its slot does not let it leave, and
	// 0 with no slot. SlotAt is the time of the slot that it holds at the
	// airport or the airspace, and 0 with none.
	Earliest int `json:"earliest"`
	Slot     int `json:"slot,omitempty"`
	SlotAt   int `json:"slot_at,omitempty"`
	// Waits is the causes of the delay, each with its minutes.
	Waits []Wait `json:"waits,omitempty"`
	// Needs is the members that the leg needs, by position. Fleet is the
	// qualification that a member needs for the leg's type, and "" when
	// the model has none.
	Needs map[string]int `json:"needs,omitempty"`
	Fleet string         `json:"fleet,omitempty"`
	// GateArr is the arrival that the desk had when it decided on the
	// crew at the gate, before the waits for de-icing, for the runway and
	// for a gate, and before a hold in the air. The limits of a duty are
	// held against it. 0 is Arr. GateDep is the departure that the desk
	// had at that decision, before the tower's hold and the de-icing. 0
	// is Dep.
	//
	// A limit is held at the decision, before the leg leaves: a carrier
	// does not give, and a pilot does not take, a leg that will pass the
	// limit. A wait that comes after the take-off can pass it: 14 CFR
	// 117.11(b) lets the flight time go over "to the extent necessary to
	// safely land the aircraft at the next destination airport", and
	// 117.19(b) says the same of the duty period.
	GateArr int `json:"gate_arr,omitempty"`
	GateDep int `json:"gate_dep,omitempty"`
}

// Wait is 1 cause of a delay and its minutes.
type Wait struct {
	Cause string `json:"cause"`
	Min   int    `json:"min"`
}

// Member is 1 crew member, or 1 crew that the model does not name.
type Member struct {
	ID       string `json:"id"`
	Position string `json:"position"`
	// Fleet is the qualification of the member, and Base the member's crew
	// base.
	Fleet string `json:"fleet,omitempty"`
	Base  string `json:"base,omitempty"`
	// Start is the airport where the member is before the first task, and
	// "" when the picture does not say.
	Start string `json:"start,omitempty"`
	// Night says Start is where the member's day before ended, as the
	// roster has it. Without it Start is where the member's duty begins:
	// the first day of a roster has no day before.
	Night bool `json:"night,omitempty"`
	// Sick says the member cannot fly.
	Sick  bool   `json:"sick,omitempty"`
	Tasks []Task `json:"tasks"`
	// Report is the minute at which the member's duty began, and Release
	// the minutes from the last arrival to the end of the duty. FDP is the
	// most minutes of the duty by the count of the legs that the member
	// has worked: FDP[0] with 1 leg. Block is the most minutes of flying.
	// With no FDP the member has no limit in the picture.
	Report  int   `json:"report,omitempty"`
	Release int   `json:"release,omitempty"`
	FDP     []int `json:"fdp,omitempty"`
	Block   int   `json:"block,omitempty"`
}

// Task is 1 leg of a member. Ride says the member is a passenger on it.
type Task struct {
	Leg  string `json:"leg"`
	Ride bool   `json:"ride,omitempty"`
}

// Violation is 1 law that a picture breaks: the law, the aircraft, the
// member or the leg that breaks it, and 1 sentence with the figures.
type Violation struct {
	Law     Law    `json:"law"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

func (v Violation) String() string { return string(v.Law) + " " + v.Subject + ": " + v.Text }

// Clock is a minute of the day as 4 digits, with the days after the first.
func Clock(min int) string {
	if min < 0 {
		return fmt.Sprintf("%d", min)
	}
	s := fmt.Sprintf("%02d%02d", (min/60)%24, min%60)
	if d := min / 1440; d > 0 {
		s += fmt.Sprintf("+%d", d)
	}
	return s
}

func sortViolations(vs []Violation) []Violation {
	sort.SliceStable(vs, func(i, j int) bool {
		a, b := vs[i], vs[j]
		if a.Law != b.Law {
			return lawRank(a.Law) < lawRank(b.Law)
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Text < b.Text
	})
	return vs
}

func lawRank(l Law) int {
	for i, r := range Rules {
		if r.Law == l {
			return i
		}
	}
	return len(Rules)
}

// flown is the legs of a list that fly, in the order of their departures.
func flown(legs []*Leg) []*Leg {
	out := legs[:0:0]
	for _, l := range legs {
		if !l.Cancelled {
			out = append(out, l)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Dep != out[j].Dep {
			return out[i].Dep < out[j].Dep
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Check holds 1 picture against the laws of 1 state of the day: L1 to L7.
// The violations are in the order of the laws, and then of the subjects.
func Check(p Picture) []Violation {
	var out []Violation
	say := func(l Law, subject, format string, args ...any) {
		out = append(out, Violation{Law: l, Subject: subject, Text: fmt.Sprintf(format, args...)})
	}
	byID := make(map[string]*Leg, len(p.Legs))
	byTail := map[string][]*Leg{}
	var tails []string
	for i := range p.Legs {
		l := &p.Legs[i]
		byID[l.ID] = l
		if l.Aircraft == "" {
			continue
		}
		if _, ok := byTail[l.Aircraft]; !ok {
			tails = append(tails, l.Aircraft)
		}
		byTail[l.Aircraft] = append(byTail[l.Aircraft], l)
	}
	sort.Strings(tails)
	start := map[string]string{}
	for _, a := range p.Aircraft {
		start[a.Tail] = a.Start
	}
	// L1 and L2: the chain of each aircraft.
	for _, tail := range tails {
		at, came := start[tail], "the day began with it there"
		var prev *Leg
		for _, l := range flown(byTail[tail]) {
			gap := prev != nil && l.GapAfter != "" && l.GapAfter == prev.ID
			if at != "" && l.From != at && !gap {
				say(Place, tail, "%s is at %s (%s), and %s leaves %s at %s", tail, at, came, l.ID, l.From, Clock(l.Dep))
			}
			if prev != nil {
				switch {
				case l.Dep < prev.Arr:
					say(OneThing, tail, "%s leaves at %s, and %s is in the air on %s until %s", l.ID, Clock(l.Dep), tail, prev.ID, Clock(prev.Arr))
				case l.Dep < prev.Arr+l.Turn:
					say(OneThing, tail, "%s leaves at %s, %d minutes after %s arrived at %s: the turn is %d minutes", l.ID, Clock(l.Dep), l.Dep-prev.Arr, prev.ID, Clock(prev.Arr), l.Turn)
				}
			}
			at, came, prev = l.To, "after "+l.ID+", in at "+Clock(l.Arr), l
		}
	}
	for i := range p.Legs {
		l := &p.Legs[i]
		if l.Cancelled {
			continue
		}
		// L3.
		if l.MinBlock > 0 && l.Arr-l.Dep < l.MinBlock {
			say(TakesTime, l.ID, "%s takes %d minutes from %s to %s, and the least is %d", l.ID, l.Arr-l.Dep, l.From, l.To, l.MinBlock)
		}
		// L6.
		if !l.Left && p.Now >= 0 && l.Dep < p.Now-p.Grace {
			say(NoPast, l.ID, "%s has not left and leaves at %s: it is %s now", l.ID, Clock(l.Dep), Clock(p.Now))
		}
		// L7.
		if l.Dep < l.Earliest {
			say(Causes, l.ID, "%s leaves at %s, before its time of %s", l.ID, Clock(l.Dep), Clock(l.Earliest))
		}
		if l.Slot > 0 && l.Dep < l.Slot {
			say(Causes, l.ID, "%s leaves at %s, before its slot lets it leave at %s", l.ID, Clock(l.Dep), Clock(l.Slot))
		}
		if late := l.Dep - l.SchedDep; late > 0 {
			sum := 0
			var parts []string
			for _, w := range l.Waits {
				if w.Min > 0 {
					sum += w.Min
					parts = append(parts, fmt.Sprintf("%s %d", w.Cause, w.Min))
				}
			}
			if late > sum {
				why := "it has no cause"
				if len(parts) > 0 {
					why = "its causes make " + fmt.Sprint(sum) + " (" + strings.Join(parts, ", ") + ")"
				}
				say(Causes, l.ID, "%s leaves %d minutes late, and %s", l.ID, late, why)
			}
		}
	}
	if p.Crewed {
		out = append(out, checkCrews(p, byID)...)
	}
	return sortViolations(out)
}

// checkCrews is L4 and L5.
func checkCrews(p Picture, byID map[string]*Leg) []Violation {
	var out []Violation
	say := func(l Law, subject, format string, args ...any) {
		out = append(out, Violation{Law: l, Subject: subject, Text: fmt.Sprintf(format, args...)})
	}
	type job struct {
		l    *Leg
		ride bool
	}
	has := map[string]map[string]int{} // by leg and position
	for i := range p.Members {
		m := &p.Members[i]
		var jobs []job
		for _, t := range m.Tasks {
			if l := byID[t.Leg]; l != nil && !l.Cancelled {
				jobs = append(jobs, job{l, t.Ride})
			}
		}
		sort.SliceStable(jobs, func(i, j int) bool {
			if jobs[i].l.Dep != jobs[j].l.Dep {
				return jobs[i].l.Dep < jobs[j].l.Dep
			}
			return jobs[i].l.ID < jobs[j].l.ID
		})
		name := m.Position + " " + m.ID
		at, came := m.Start, "the duty began there"
		if m.Night {
			came = "the day before ended there"
		}
		var prev *job
		worked, block := 0, 0
		for k := range jobs {
			j := &jobs[k]
			l := j.l
			if at != "" && l.From != at {
				say(CrewPlace, m.ID, "%s is at %s (%s), and %s leaves %s at %s", name, at, came, l.ID, l.From, Clock(l.Dep))
			}
			if prev != nil {
				connect := p.Limits.CrewConnect
				switch {
				case prev.ride:
					connect = p.Limits.PositionConnect
				case !j.ride && prev.l.Aircraft == l.Aircraft:
					connect = 0
				}
				switch {
				case l.Dep < prev.l.Arr:
					say(CrewPlace, m.ID, "%s leaves at %s, and %s is on %s until %s", l.ID, Clock(l.Dep), name, prev.l.ID, Clock(prev.l.Arr))
				case l.Dep < prev.l.Arr+connect:
					say(CrewPlace, m.ID, "%s leaves at %s, %d minutes after %s came in on %s at %s: the connection is %d minutes", l.ID, Clock(l.Dep), l.Dep-prev.l.Arr, name, prev.l.ID, Clock(prev.l.Arr), connect)
				}
			}
			at, came, prev = l.To, "after "+l.ID+", in at "+Clock(l.Arr), j
			if j.ride {
				continue
			}
			if has[l.ID] == nil {
				has[l.ID] = map[string]int{}
			}
			has[l.ID][m.Position]++
			if m.Sick && !l.Left {
				say(HasCrew, l.ID, "%s has %s, who is sick", l.ID, name)
			}
			if l.Fleet != "" && m.Fleet != "" && l.Fleet != m.Fleet {
				say(HasCrew, l.ID, "%s needs a %s crew, and %s is qualified for %s", l.ID, l.Fleet, name, m.Fleet)
			}
			worked++
			// The flying of the member at the decision on this leg: each
			// leg before it as it was flown, and this leg as the desk had
			// it at the gate. The waits of this leg that come after the
			// decision are in the flying when the next leg is decided.
			end, begin := l.GateArr, l.GateDep
			if end == 0 {
				end = l.Arr
			}
			if begin == 0 {
				begin = l.Dep
			}
			planned := block + end - begin
			block += l.Arr - l.Dep
			if len(m.FDP) == 0 {
				continue
			}
			limit := m.FDP[min(worked, len(m.FDP))-1]
			if fdp := end + m.Release - m.Report; fdp > limit {
				say(HasCrew, l.ID, "%s ends the duty of %s at %s, %d minutes after the report at %s: the limit with %d legs is %d", l.ID, name, Clock(end+m.Release), fdp, Clock(m.Report), worked, limit)
			}
			if m.Block > 0 && planned > m.Block {
				say(HasCrew, l.ID, "%s gives %s %d minutes of flying: the limit is %d", l.ID, name, planned, m.Block)
			}
		}
	}
	for i := range p.Legs {
		l := &p.Legs[i]
		if l.Cancelled || len(l.Needs) == 0 {
			continue
		}
		var short []string
		for _, pos := range sortedKeys(l.Needs) {
			if got := has[l.ID][pos]; got < l.Needs[pos] {
				short = append(short, fmt.Sprintf("%d of %d %s", got, l.Needs[pos], pos))
			}
		}
		if len(short) > 0 {
			say(HasCrew, l.ID, "%s leaves at %s with %s", l.ID, Clock(l.Dep), strings.Join(short, ", "))
		}
	}
	return out
}

func sortedKeys(m map[string]int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Lines holds the legs of a schedule alone against L1, L2 and L3: no plan,
// no crew and no clock. Each leg has its times of the schedule as its
// times, and a gap that the schedule has in a line is a violation. It is
// for a manifest before a world flies it.
func Lines(legs []Leg) []Violation {
	p := Picture{Now: -1, Legs: make([]Leg, len(legs))}
	for i, l := range legs {
		l.Dep, l.Arr, l.Earliest, l.GapAfter = l.SchedDep, l.SchedArr, l.SchedDep, ""
		l.Cancelled, l.Left, l.Slot, l.Waits = false, false, 0, nil
		p.Legs[i] = l
	}
	return Check(p)
}

// Same holds 2 pictures against a law that says they are the same: L8 for
// a plan that is made again, L10 for the day before and after a trial, and
// L11 for 2 runs of 1 command on 1 state. what names the 2 pictures in the
// sentence, as "after the plan was made again".
func Same(law Law, what string, a, b Picture) []Violation {
	var out []Violation
	say := func(subject, format string, args ...any) {
		out = append(out, Violation{Law: law, Subject: subject, Text: fmt.Sprintf(format, args...) + " " + what})
	}
	was := make(map[string]*Leg, len(a.Legs))
	for i := range a.Legs {
		was[a.Legs[i].ID] = &a.Legs[i]
	}
	seen := map[string]bool{}
	for i := range b.Legs {
		l := &b.Legs[i]
		seen[l.ID] = true
		w := was[l.ID]
		switch {
		case w == nil:
			say(l.ID, "%s is a new leg", l.ID)
		case w.Cancelled != l.Cancelled && l.Cancelled:
			say(l.ID, "%s is cancelled", l.ID)
		case w.Cancelled != l.Cancelled:
			say(l.ID, "%s is no longer cancelled", l.ID)
		case w.Aircraft != l.Aircraft:
			say(l.ID, "%s has %s where it had %s", l.ID, l.Aircraft, w.Aircraft)
		case w.Cancelled:
		case w.Dep != l.Dep:
			say(l.ID, "%s leaves at %s where it left at %s", l.ID, Clock(l.Dep), Clock(w.Dep))
		case w.Arr != l.Arr:
			say(l.ID, "%s arrives at %s where it arrived at %s", l.ID, Clock(l.Arr), Clock(w.Arr))
		}
	}
	for i := range a.Legs {
		if id := a.Legs[i].ID; !seen[id] {
			say(id, "%s is no longer a leg of the day", id)
		}
	}
	tasks := func(p Picture) map[string]string {
		m := map[string]string{}
		for _, mem := range p.Members {
			var ts []string
			for _, t := range mem.Tasks {
				s := t.Leg
				if t.Ride {
					s += " (rides)"
				}
				ts = append(ts, s)
			}
			sort.Strings(ts)
			m[mem.ID] = strings.Join(ts, ", ")
		}
		return m
	}
	ta, tb := tasks(a), tasks(b)
	ids := map[string]bool{}
	for id := range ta {
		ids[id] = true
	}
	for id := range tb {
		ids[id] = true
	}
	for id := range ids {
		if ta[id] != tb[id] {
			say(id, "%s has the legs [%s] where the member had [%s]", id, tb[id], ta[id])
		}
	}
	return sortViolations(out)
}

// Exchanged holds an exchange of the slots of 2 legs against L9. The 2
// legs have, after it, the 2 slots that they had before it, and no leg
// has a slot at the airport before its time of the schedule there.
func Exchanged(before, after Picture, one, two string) []Violation {
	var out []Violation
	find := func(p Picture, id string) *Leg {
		for i := range p.Legs {
			if p.Legs[i].ID == id {
				return &p.Legs[i]
			}
		}
		return nil
	}
	a0, b0, a1, b1 := find(before, one), find(before, two), find(after, one), find(after, two)
	if a0 == nil || b0 == nil || a1 == nil || b1 == nil {
		return []Violation{{Law: Exchanges, Subject: one, Text: fmt.Sprintf("%s and %s are not 2 legs of the day before and after the exchange", one, two)}}
	}
	if a1.SlotAt != b0.SlotAt || b1.SlotAt != a0.SlotAt {
		out = append(out, Violation{Law: Exchanges, Subject: one, Text: fmt.Sprintf("%s had the slot at %s and %s the slot at %s: after the exchange they have %s and %s",
			one, Clock(a0.SlotAt), two, Clock(b0.SlotAt), Clock(a1.SlotAt), Clock(b1.SlotAt))})
	}
	for _, l := range []*Leg{a1, b1} {
		if l.SlotAt > 0 && l.SlotAt < l.SchedArr {
			out = append(out, Violation{Law: Exchanges, Subject: l.ID, Text: fmt.Sprintf("%s has the slot at %s, and its schedule has it there at %s", l.ID, Clock(l.SlotAt), Clock(l.SchedArr))})
		}
	}
	return sortViolations(out)
}

// Answer is what a command said: the kind of the command, the leg that it
// was about, and whether it said that it was done.
type Answer struct {
	// Kind is "cancel", "reinstate" or "retime". Minutes is the delay that
	// a retime asked for.
	Kind    string
	Leg     string
	Minutes int
	// Done says the command said that it did what was asked. Said is its
	// words when it did not.
	Done bool
	Said string
}

// Answered holds the answer of a command against L12, with the day before
// the command and after it.
func Answered(before, after Picture, a Answer) []Violation {
	find := func(p Picture) *Leg {
		for i := range p.Legs {
			if p.Legs[i].ID == a.Leg {
				return &p.Legs[i]
			}
		}
		return nil
	}
	was, is := find(before), find(after)
	if was == nil || is == nil {
		return nil
	}
	var out []Violation
	say := func(format string, args ...any) {
		out = append(out, Violation{Law: TrueAnswer, Subject: a.Leg, Text: fmt.Sprintf(format, args...)})
	}
	switch a.Kind {
	case "cancel":
		switch {
		case a.Done && !is.Cancelled:
			say("the cancel said done, and %s is not cancelled", a.Leg)
		case !a.Done && strings.Contains(a.Said, "already cancelled") && !(was.Cancelled && was.Final):
			say("the cancel said %q, and the world has heard no cancellation of %s", a.Said, a.Leg)
		}
	case "reinstate":
		if a.Done && is.Cancelled {
			say("the reinstate said done, and %s is cancelled", a.Leg)
		}
	case "retime":
		if a.Done && !is.Cancelled && is.Dep != is.SchedDep+a.Minutes {
			say("the retime said done for %d minutes, and %s leaves at %s, %d minutes after its time of %s", a.Minutes, a.Leg, Clock(is.Dep), is.Dep-is.SchedDep, Clock(is.SchedDep))
		}
	}
	return out
}
