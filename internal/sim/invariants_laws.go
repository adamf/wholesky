package sim

// The laws of the coupon, of the time of a flight and of a picture of
// the day, asked of a running world (docs/laws.md). /invariants.json has them beside the laws of the
// inventory: for each law the things that were held against it, the count
// of the breaches, and the first breach.
//
//   - C1. The passengers of each cancelled flight of the day, in the
//     carrier's own book, are the passengers on the flight, moved, left
//     and refunded.
//   - N1. For each flight of which a carrier told a time today, and that
//     has not left, the carrier's departure control, distribution and the
//     partner that sells the flight hold the time that the day's plan has.
//     The bookings are not read here: a test reads them
//     (host.TimeBreaches).
//
// The plan can move a time between 2 minutes of the world, and the
// carrier tells the parties in the next minute. A breach of N1 that
// stands for longer than that is a fault.

import (
	"context"
	"sort"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
)

// LawCheck is 1 law of a class of things as a running world holds it.
type LawCheck struct {
	// Law is the name of the invariant in docs/laws.md, and About says it
	// in a few words.
	Law   string `json:"law"`
	About string `json:"about"`
	// Checked is the things that were held against the law, Breaches the
	// count of those that break it, and First the first of them.
	Checked  int             `json:"checked"`
	Breaches int             `json:"breaches"`
	First    *laws.Violation `json:"first,omitempty"`
	// Firsts is the first breaches, with their words: a reader of a
	// tool or of a page sees if the breaches are of 1 thing or of more.
	// The report of the world has the first 20 (reportFirsts), and the
	// view of a carrier's operations centre the first 3 (viewFirsts).
	Firsts []laws.Violation `json:"firsts,omitempty"`
	// NotHeld is the things that the law was not held against, and
	// WhyNot says why. They are not in Checked and not in Breaches: a
	// reader does not take a day that the law does not bind for a day
	// that is broken.
	NotHeld int    `json:"not_held,omitempty"`
	WhyNot  string `json:"why_not_held,omitempty"`
}

// reportFirsts is the count of breaches of a law that the report of the
// world has with their words (/invariants.json). On 1 January 2027 a
// release gate had 13 breaches of L4, and the report had the words of 3:
// the causes of the other 10 were not in it. viewFirsts is the count that
// the view of a carrier's operations centre has.
const (
	reportFirsts = 20
	viewFirsts   = 3
)

// brief cuts the list of the first breaches of each law to the count of
// a carrier's view.
func brief(checks []LawCheck) []LawCheck {
	for i := range checks {
		if len(checks[i].Firsts) > viewFirsts {
			checks[i].Firsts = checks[i].Firsts[:viewFirsts]
		}
	}
	return checks
}

func (c *LawCheck) add(breaches []laws.Violation) {
	for i := range breaches {
		if c.Breaches == 0 {
			c.First = &breaches[i]
		}
		if len(c.Firsts) < reportFirsts {
			c.Firsts = append(c.Firsts, breaches[i])
		}
		c.Breaches++
	}
}

// mergeLaws folds another shard's checks of the laws into a list.
func mergeLaws(into, other []LawCheck) []LawCheck {
	for _, o := range other {
		found := false
		for i := range into {
			if into[i].Law != o.Law {
				continue
			}
			found = true
			into[i].Checked += o.Checked
			if into[i].Breaches == 0 {
				into[i].First = o.First
			}
			into[i].Breaches += o.Breaches
			for _, v := range o.Firsts {
				if len(into[i].Firsts) < reportFirsts {
					into[i].Firsts = append(into[i].Firsts, v)
				}
			}
			into[i].NotHeld += o.NotHeld
			if into[i].WhyNot == "" {
				into[i].WhyNot = o.WhyNot
			}
		}
		if !found {
			into = append(into, o)
		}
	}
	return into
}

// lawChecks holds this process's carriers against C1 and N1, and their
// days against the laws of a picture.
func (s *Sim) lawChecks(tenants map[string]*host.Tenant) []LawCheck {
	codes := make([]string, 0, len(tenants))
	for code := range tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	return append(s.disruptionChecks(codes, tenants), s.pictureChecks(codes, tenants)...)
}

// disruptionChecks holds some carriers against C1 and N1. The operations
// centre of a carrier reads them for that carrier.
func (s *Sim) disruptionChecks(codes []string, tenants map[string]*host.Tenant) []LawCheck {
	c1 := LawCheck{Law: "C1", About: "the passengers of a cancelled flight are on the flight, moved, left or refunded, and the counts add up"}
	n1 := LawCheck{Law: "N1", About: "each party that was told a time of a flight holds the time that the day's plan has, and each party of the carrier knows of a cancellation"}
	ctx := context.Background()
	for _, code := range codes {
		t := tenants[code]
		if t == nil || s.External(code) {
			continue
		}
		for _, r := range t.Reaccommodation(false) {
			c1.Checked++
			c1.add(r.Counted().Breaches())
		}
		flights, breaches := t.TimeBreaches(ctx, s.minuteOf(code), false)
		n1.Checked += flights
		n1.add(breaches)
	}
	return []LawCheck{c1, n1}
}

// pictureChecks holds the day of each carrier of this process against the
// laws of a picture (L1 to L7 of docs/laws.md): the aircraft, the legs and
// the crews as the plan and the roster have them at the present. The
// subject of a breach has the carrier first. A running world takes a leg
// whose time has come for a leg that has left, so L6 has no breach here:
// the walk of the laws holds it, with a loop of its own.
//
// A recorded day is not held to 3 of the laws (recordedNotHeld): their
// things are counted as not held, with the cause, and not as broken.
func (s *Sim) pictureChecks(codes []string, tenants map[string]*host.Tenant) []LawCheck {
	rules := laws.Rules[:7]
	out := make([]LawCheck, len(rules))
	at := map[laws.Law]int{}
	for i, r := range rules {
		out[i], at[r.Law] = LawCheck{Law: string(r.Law), About: r.Name}, i
	}
	if !s.planned() {
		return out
	}
	for _, code := range codes {
		if tenants[code] == nil || s.External(code) {
			continue
		}
		pic := s.lawsLive(code)
		recorded := s.dayPlan(code).Replay
		// The first day of a roster has no day before: L4 is not held on
		// it, and a day that the law does not bind is not a pass.
		first := s.Workforce.FirstDay(code)
		for _, r := range rules {
			n := len(pic.Legs)
			switch r.Class {
			case laws.ClassAircraft:
				n = len(pic.Aircraft)
			case laws.ClassCrew:
				n = len(pic.Members)
			}
			if why := recordedNotHeld[r.Law]; recorded && why != "" {
				out[at[r.Law]].NotHeld += n
				out[at[r.Law]].WhyNot = why
				continue
			}
			if r.Law == laws.CrewPlace && first {
				out[at[r.Law]].NotHeld += n
				out[at[r.Law]].WhyNot = firstDayNotHeld
				continue
			}
			out[at[r.Law]].Checked += n
		}
		for _, v := range laws.Check(pic) {
			i, ok := at[v.Law]
			if !ok || (recorded && recordedNotHeld[v.Law] != "") || (first && v.Law == laws.CrewPlace) {
				continue
			}
			v.Subject = code + " " + v.Subject
			out[i].add([]laws.Violation{v})
		}
	}
	return out
}

// firstDayNotHeld is why L4 is not held on the first day of a roster.
const firstDayNotHeld = "the first day of a world has no day before: each crew member begins where the member's first duty begins, and the roster has the member's place from the second day"

// recordedNotHeld is the laws of a picture that a recorded day is not held
// to, each with the cause. A recorded day has the times of each leg from
// the record of the day, and the plan flies each leg at those times. The
// plan makes no decision for the crew of a leg or for its slot on such a
// day (dayplan, Replay), and the record does not say who flew a leg or
// which slot it had.
//
// The laws of an aircraft and of the time of a leg (L1, L2, L3, L6) are
// held on a recorded day: the record says which aircraft flew each leg,
// and when.
var recordedNotHeld = map[laws.Law]string{
	laws.CrewPlace: "a recorded day: the record has the times of each leg and not its crew. The crews are the model's pairing of the schedule, and the plan does not hold a leg for its crew on such a day",
	laws.HasCrew:   "a recorded day: the record does not say who flew a leg. The plan flies each leg of the record, also when a member of the model's crew is sick or over a limit",
	laws.Causes:    "a recorded day: a leg leaves at the minute of the record. The slots and the causes of a delay are the model's, and the record does not have them",
}
