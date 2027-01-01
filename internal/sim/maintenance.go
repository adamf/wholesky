package sim

// The checks. Each aircraft flies a number of days between 2 routine
// checks, and has its check when it stands long enough at a maintenance
// station of its carrier (internal/dayplan, maint.go). An aircraft whose
// line ends at no station needs a swap in the day: it takes the remaining
// legs of an aircraft whose day ends at a station. This file is the
// operations desk's part: it looks each hour for the aircraft that are
// due, plans the swap or asks the seat that has taken maintenance control,
// and sends
// an aircraft that is over its limit to a station.

import (
	"context"
	"fmt"
	"sort"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// checkDepartment is the department of the seat that is asked about the
// checks.
const checkDepartment = "maintenance"

// checkKey is the mark of a question about the check of an aircraft that
// a seat still has open.
func checkKey(k string) string { return "check " + k }

// checkSignal is one aircraft that needs something done for its check.
type checkSignal struct {
	Tail string `json:"tail"`
	Type string `json:"type"`
	At   string `json:"at"`
	// Days is the days that it has flown since its last check, and Left
	// the days after this one that it can fly with no check: with 0 it
	// must have its check in the night to come.
	Days    int  `json:"days_since_check"`
	Left    int  `json:"days_left"`
	Overdue bool `json:"overdue,omitempty"`
	// Due says when in words, and Swap is the swap that the desk found
	// when it last looked.
	Due  string `json:"due"`
	Swap string `json:"swap,omitempty"`
	// Defect says it must come to a station for a defect whose repair
	// interval ends, and DefectLeft is the days after this one on which it
	// can fly with that defect.
	Defect     bool `json:"for_defect,omitempty"`
	DefectLeft int  `json:"defect_days_left,omitempty"`
}

// dueWords says by when an aircraft must have its check.
func dueWords(c dayplan.Check) string {
	switch {
	case c.Overdue:
		return "over its limit: it does not fly"
	case c.Left < 0:
		// A recorded day holds no aircraft: the record flew it.
		return "past its limit, and the recorded day flies it"
	case c.Left == 0:
		return "in the night to come"
	case c.Left == 1:
		return "in the night to come or in the next night"
	}
	return fmt.Sprintf("in %d nights at the latest", c.Left+1)
}

// needsCheck says the day as planned does not give an aircraft the check
// that it must have in the next nights.
func needsCheck(c dayplan.Check) bool {
	return c.Tonight == "" && (c.Overdue || c.Left < dayplan.RouteAhead)
}

// needsStation says the day as planned does not take an aircraft to the
// station that it must come to in the next nights: for its check, or for
// a defect whose repair interval ends (defects.go).
func needsStation(c dayplan.Check, n dayplan.DefectNeed) bool {
	return needsCheck(c) || n.Station()
}

// dueFor says by when an aircraft must be at a station, and for what.
func dueFor(c dayplan.Check, n dayplan.DefectNeed) string {
	if needsCheck(c) || !n.Station() {
		return dueWords(c)
	}
	switch {
	case n.Grounded():
		return "a defect is over its repair interval: it does not fly"
	case n.Left == 0:
		return "a defect must be closed in the night to come"
	}
	return "a defect must be closed in the night to come or in the next night"
}

// checkSignals is the check of each aircraft of a carrier by its tail,
// and the aircraft that need something done.
func (s *Sim) checkSignals(code string, fleet []dayplan.Tail) (map[string]dayplan.Check, []checkSignal) {
	by := map[string]dayplan.Check{}
	where := map[string]dayplan.Tail{}
	for _, t := range fleet {
		where[t.Tail] = t
	}
	var due []checkSignal
	needs := s.dayPlan(code).DefectNeeds(s.Manifest, code)
	for _, c := range s.dayPlan(code).Checks(s.Manifest, code) {
		by[c.Tail] = c
		n := needs[c.Tail]
		if !needsStation(c, n) {
			continue
		}
		sig := checkSignal{Tail: c.Tail, Type: where[c.Tail].Type, At: where[c.Tail].At, Days: c.Days, Left: c.Left, Overdue: c.Overdue, Due: dueFor(c, n)}
		if n.Station() {
			sig.Defect, sig.DefectLeft = true, n.Left
		}
		if r, ok := s.checkPlans.Load(code + "/" + c.Tail); ok {
			sig.Swap = r.(dayplan.Routing).String()
		}
		due = append(due, sig)
	}
	sort.Slice(due, func(i, j int) bool {
		if due[i].Left != due[j].Left {
			return due[i].Left < due[j].Left
		}
		return due[i].Tail < due[j].Tail
	})
	return by, due
}

// routeToChecks is the operations desk's care for the checks. Once in
// each hour of the clock it looks at the aircraft of a carrier that must
// have a check in the next 2 nights and that the day as planned gives
// none. The desk of a carrier that nobody runs plans the swap that the
// plan finds. A seat that has taken maintenance control is asked once for
// each aircraft, with the swap as the default. The questions are of their
// own department: a seat that takes operations control is not asked 20
// times a day about routine checks. An aircraft that is over its
// limit is sent empty to the nearest station.
func (s *Sim) routeToChecks(ctx context.Context, code string) {
	if !s.planned() || s.Airline == nil || s.External(code) {
		return
	}
	pos := s.minuteOf(code)
	if last, ok := s.routedAt.Swap(code, pos/60); ok && last.(int) == pos/60 {
		return
	}
	manual := s.Airline.Manual(code, checkDepartment)
	var fleet map[string]dayplan.Tail
	// The aircraft that are nearest their limit first: 2 aircraft can need
	// the night of 1 other.
	var due []dayplan.Check
	needs := s.dayPlan(code).DefectNeeds(s.Manifest, code)
	for _, c := range s.dayPlan(code).Checks(s.Manifest, code) {
		if needsStation(c, needs[c.Tail]) {
			due = append(due, c)
		}
	}
	sort.SliceStable(due, func(i, j int) bool {
		return min(due[i].Left, needs[due[i].Tail].Left) < min(due[j].Left, needs[due[j].Tail].Left)
	})
	for _, c := range due {
		if fleet == nil {
			fleet = map[string]dayplan.Tail{}
			for _, tl := range s.dayPlan(code).Fleet(s.Manifest, code, pos) {
				fleet[tl.Tail] = tl
			}
		}
		tl, ok := fleet[c.Tail]
		if !ok {
			continue
		}
		n := needs[c.Tail]
		if !manual {
			s.deskRoutes(code, c, n, tl, pos)
			continue
		}
		if _, asked := s.askedCheck.LoadOrStore(code+"/"+c.Tail, true); asked {
			continue
		}
		s.desksBusy.Add(1)
		go func(c dayplan.Check, tl dayplan.Tail) {
			defer s.desksBusy.Add(-1)
			// The question is open until it is answered: a world that
			// stops meanwhile does not keep it as asked (daystate.go).
			s.deciding.Store(checkKey(code+"/"+c.Tail), true)
			defer s.deciding.Delete(checkKey(code + "/" + c.Tail))
			s.askCheck(ctx, code, c, n, tl)
		}(c, tl)
	}
}

// deskRoutes is what the desk of a carrier that nobody runs does for the
// check of 1 aircraft. It plans the swap that the plan finds. On the last
// day, when no swap is found and the aircraft has flown its last leg, it
// sends the aircraft empty to a station for the night.
func (s *Sim) deskRoutes(code string, c dayplan.Check, n dayplan.DefectNeed, tl dayplan.Tail, pos int) {
	if !c.Overdue && !n.Grounded() {
		if r, changed, ok := s.dayPlan(code).RouteToCheck(s.Manifest, code, c.Tail, pos, true); ok {
			s.Airline.Emit(code, "action", s.routedWords(r, changed, !needsCheck(c)), nil)
			return
		}
		if min(c.Left, n.Left) > 0 || len(tl.Next) > 0 || len(tl.Stranded) > 0 {
			return
		}
	}
	s.ferryToCheck(code, c.Tail, tl, !needsCheck(c))
}

// routedWords says a swap for a check in words, for the tape. defect says
// the aircraft comes to the station for a defect, and not for its check.
func (s *Sim) routedWords(r dayplan.Routing, changed []world.Flight, defect bool) string {
	what := "has its check at"
	if defect {
		what = "has its defect closed at"
	}
	return fmt.Sprintf("%s %s %s in the night: it has the legs of %s from %s, when the 2 are at %s, and %s has its legs. %s",
		r.Tail, what, r.Night, r.With, hhmm(r.From), r.At, r.With, s.tell(changed))
}

// nearestStation is the maintenance station of a carrier that an aircraft
// reaches in the shortest time, and that time; "" when the aircraft is at
// a station or no station is open.
func (s *Sim) nearestStation(code, at string) (string, int) {
	best, block := "", 0
	for _, st := range s.dayPlan(code).Stations(s.Manifest, code) {
		if st == at {
			return "", 0
		}
		if s.isClosed(at, st) {
			continue
		}
		if b := s.ferryBlock(at, st); best == "" || b < block {
			best, block = st, b
		}
	}
	return best, block
}

// ferryToCheck sends an aircraft empty to the nearest maintenance
// station, when it is on the ground away from one. It says once when the
// ferry does not fly, and the desk tries again in the next hour: a crew
// comes on call, or a flight that pilots can ride comes into reach. An
// aircraft that a ferry takes to a station has its check there in the
// plan, and the desk does not come to it again.
func (s *Sim) ferryToCheck(code, tail string, tl dayplan.Tail, defect bool) {
	if tl.Airborne || tl.At == "" {
		return
	}
	what := "its check"
	if defect {
		what = "the work on its defect"
	}
	station, _ := s.nearestStation(code, tl.At)
	s.ferryToStation(code, tail, tl.At, station, what)
}

// ferryToStation sends an aircraft empty to a station for its check or
// for the work on a defect, and says so. With no station it does nothing.
func (s *Sim) ferryToStation(code, tail, at, station, what string) {
	if station == "" {
		return
	}
	res, err := s.ferryTail(code, tail, station, nil, 0)
	if err != nil {
		if _, said := s.saidCheck.LoadOrStore(code+"/"+tail, true); !said {
			s.Airline.Emit(code, "action", fmt.Sprintf("%s is due %s and stays at %s: %s", tail, what, at, tapeWords(err)), nil)
		}
		return
	}
	s.Airline.Emit(code, "action", fmt.Sprintf("%s flies to %s at %s. %s", tail, what, station, res), nil)
}

// askCheck asks the seat that has taken maintenance control about the
// check of 1
// aircraft. The default is what the desk does by itself.
func (s *Sim) askCheck(ctx context.Context, code string, c dayplan.Check, n dayplan.DefectNeed, tl dayplan.Tail) {
	key := code + "/" + c.Tail
	stations := s.dayPlan(code).Stations(s.Manifest, code)
	// defect says the aircraft must come to a station for a defect, and not
	// for its check.
	defect := !needsCheck(c)
	if defect && n.Grounded() {
		station, block := s.nearestStation(code, tl.At)
		if station == "" || tl.Airborne {
			s.askedCheck.Delete(key)
			return
		}
		choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: checkDepartment,
			Title: fmt.Sprintf("%s has a defect over its repair interval, and does not fly", c.Tail),
			Detail: fmt.Sprintf("%s is at %s, which is no maintenance station. It carries nobody until a station has closed the defect: %v. Ferry: it flies empty to %s, %d minutes in the air, and the work is done there. Leave: it stays, and its legs have no aircraft.",
				c.Tail, tl.At, stations, station, block),
			Options: []airline.Option{
				{Key: "ferry", Label: fmt.Sprintf("ferry %s %s-%s, %d minutes in the air", c.Tail, tl.At, station, block), Cost: s.ferryCost(code, c.Tail, tl.At, station, block)},
				{Key: "leave", Label: "leave it at " + tl.At},
			}, Default: "ferry"})
		if choice == "ferry" {
			s.ferryToCheck(code, c.Tail, tl, true)
		}
		return
	}
	if c.Overdue {
		station, block := s.nearestStation(code, tl.At)
		if station == "" || tl.Airborne {
			s.askedCheck.Delete(key)
			return
		}
		choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: checkDepartment,
			Title: fmt.Sprintf("%s is over its limit of %d days with no check, and does not fly", c.Tail, dayplan.CheckDays),
			Detail: fmt.Sprintf("%s is at %s, which is no maintenance station. It carries nobody until it has stood %d hours at a station: %v. Ferry: it flies empty to %s, %d minutes in the air, and has its check there. Leave: it stays, and its legs have no aircraft.",
				c.Tail, tl.At, dayplan.CheckHours, stations, station, block),
			Options: []airline.Option{
				{Key: "ferry", Label: fmt.Sprintf("ferry %s %s-%s, %d minutes in the air", c.Tail, tl.At, station, block), Cost: s.ferryCost(code, c.Tail, tl.At, station, block)},
				{Key: "leave", Label: "leave it at " + tl.At},
			}, Default: "ferry"})
		if choice == "ferry" {
			s.ferryToCheck(code, c.Tail, tl, false)
		}
		return
	}
	r, _, ok := s.dayPlan(code).RouteToCheck(s.Manifest, code, c.Tail, s.minuteOf(code), false)
	if !ok {
		// No swap now. The desk looks again in the next hour, and says
		// once that the aircraft is on its last day.
		s.askedCheck.Delete(key)
		s.checkPlans.Delete(key)
		if _, said := s.saidCheck.LoadOrStore(key, true); !said && min(c.Left, n.Left) == 0 {
			what := "must have its check in the night to come"
			if defect {
				what = "has a defect that must be closed in the night to come"
			}
			s.Airline.Emit(code, "incident", fmt.Sprintf("%s %s, and no swap takes it to a maintenance station now. The stations are %v. A ferry with tail and to takes it to one when it has flown its last leg.", c.Tail, what, stations), nil)
		}
		return
	}
	s.checkPlans.Store(key, r)
	title := fmt.Sprintf("%s must have its check %s: swap it with %s at %s from %s", c.Tail, dueWords(c), r.With, r.At, hhmm(r.From))
	if defect {
		title = fmt.Sprintf("%s must be at a station: %s. Swap it with %s at %s from %s", c.Tail, dueFor(c, n), r.With, r.At, hhmm(r.From))
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: checkDepartment,
		Title: title,
		Detail: fmt.Sprintf("%s has flown %d days since its last check, and the limit is %d. A check needs %d hours on the ground at a maintenance station: %v. The day leaves %s at no station. Swap: from %s, when the 2 aircraft are at %s, %s has the legs of %s and ends the day at %s, where it has its check. %s has the legs of %s. The crews stay with their legs. Leave: nothing is done now. You can swap 2 aircraft of 1 type by hand, and an aircraft that is over its limit does not fly.",
			c.Tail, c.Days, dayplan.CheckDays, dayplan.CheckHours, stations, c.Tail, hhmm(r.From), r.At, c.Tail, r.With, r.Night, r.With, c.Tail),
		Options: []airline.Option{
			{Key: "swap", Label: fmt.Sprintf("swap %s with %s at %s from %s", c.Tail, r.With, r.At, hhmm(r.From))},
			{Key: "leave", Label: "leave it"},
		}, Default: "swap"})
	if choice != "swap" {
		return
	}
	r, changed, ok := s.dayPlan(code).RouteToCheck(s.Manifest, code, c.Tail, s.minuteOf(code), true)
	if !ok {
		s.askedCheck.Delete(key)
		s.Airline.Emit(code, "action", fmt.Sprintf("not done: the swap for the check of %s cannot be flown any more", c.Tail), nil)
		return
	}
	s.checkPlans.Delete(key)
	s.Airline.Emit(code, "action", s.routedWords(r, changed, defect), nil)
}
