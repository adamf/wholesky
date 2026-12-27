package sim

// A desk that solves the day. The desk of recovery.go mends 1 line with
// the aircraft of the station. When the day has broken 3 lines or more of
// a carrier, that desk works each line alone, and the lines want the same
// aircraft and the same seats. This desk gives the whole day of the
// carrier to the recovery solver of jetway (pkg/recovery): the flights
// that have not landed, the aircraft where they are, the passengers of
// each flight with their trips, and what each thing costs. It carries
// the plan out with the levers that the plan of the day has, and the plan
// of the day then works the lines again with its own rules. See
// docs/noc.md, "A desk that solves the day".

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/recovery"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The world's numbers of the desk that solves the day.
const (
	// recoveryLines is the lines in trouble from which the desk solves
	// the day. With 1 or 2 the desk of recovery.go mends each line: no 2
	// lines then want 1 aircraft.
	recoveryLines = 3
	// recoveryLate is the minutes late of a leg that make its line a
	// line in trouble.
	recoveryLate = 60
	// recoveryEvery is the least minutes between 2 plans of the desk for
	// 1 carrier.
	recoveryEvery = 60
	// recoveryCancel is a cancelled flight with no passenger counted, in
	// cents: 2 hours of a flight's delay.
	recoveryCancel = 120 * costPerDelayMin
	// recoveryPaxMinute is a minute by which 1 passenger ends the trip
	// late, in cents. The scorecard has no line for it. Of 2 plans that
	// cost the carrier as much, the desk takes the one with less delay
	// for the passengers.
	recoveryPaxMinute = 10
	// recoverySwap is a leg that flies with another aircraft, in cents.
	// The scorecard has no line for it. The plan of the day works the
	// crews of a line that changes again, and each change can leave a leg
	// with no crew: the cost keeps the plan near the day's own lines.
	// recoveryMoved is a passenger who is moved to another flight of the
	// carrier, in cents.
	recoverySwap  = 50000
	recoveryMoved = 500
	// recoveryFareLost is the share of the fare of a party with no seat
	// today that the carrier loses.
	recoveryFareLost = 0.5
	// recoveryParty is the passengers of a party where the world has the
	// count of a flight's passengers and no list.
	recoveryParty = 4
	// recoveryCancels is the flights that a plan may cancel with no
	// question to the seat, for a carrier that has set no policy.
	recoveryCancels = 5
	// recoveryDrift is the flights by which the solver's day with no move
	// may be other than the plan of the day, for the desk to carry a plan
	// out: 5 flights, or a fifth of the flights that the plan of the day
	// has cancelled when that is more. A larger difference says the
	// solver does not have the day as it is. On a recorded day the
	// aircraft follow the record and not their lines, and the solver has
	// most of the day as cancelled.
	recoveryDrift = 5
)

// recoveryDesk is the desks that solve the day, of all carriers.
type recoveryDesk struct {
	mu     sync.Mutex
	policy map[string]airline.RecoveryPolicy
	last   map[string]*airline.RecoveryPlan
	// at is the minute of each carrier's last plan, and seen the lines
	// that were in trouble after it.
	at, seen map[string]int
	busy     map[string]bool
	// limit is the time that the solver has for a plan. 0 is 5 seconds.
	limit time.Duration
	// off says no desk solves the day by itself.
	off bool
	// drift, when it is not 0, is the flights of recoveryDrift for a
	// test: below 0 is none.
	drift int
	// parties, when it is not nil, gives the parties of a carrier in
	// place of the carrier's book.
	parties func(code string) []recovery.Party
	// plans, moves and solveTime count what the desks did, for the
	// measures.
	plans, taken, moves int
	solveTime           time.Duration
}

func (d *recoveryDesk) timeLimit() time.Duration {
	if d.limit > 0 {
		return d.limit
	}
	return 5 * time.Second
}

// recoveryPolicyOf is what a carrier wants of a recovery plan.
func (s *Sim) recoveryPolicyOf(code string) airline.RecoveryPolicy {
	s.rec.mu.Lock()
	defer s.rec.mu.Unlock()
	if p, ok := s.rec.policy[code]; ok {
		return p
	}
	// A carrier that sets nothing has a desk that does not solve the day
	// by itself. On the 5 days that were measured on 27 December 2026, a
	// plan that the desk carried out cancelled more flights than the desk
	// that mends line by line (docs/noc.md, "The days that break"): the
	// solver's day has no reserve and no crew desk. A carrier asks for a
	// plan, pulls the lever solve, or sets auto=on.
	return airline.RecoveryPolicy{Passengers: 1, Cost: 1, Morning: 1, Cancels: recoveryCancels}
}

// recoveryCosts is what each thing costs a carrier, for the solver. Each
// is a line of the scorecard or the world's own number:
//
//   - a minute of delay past 15 minutes is the scorecard's line "delays";
//   - a passenger who lands 2 hours or 3 hours late, and one who misses a
//     connection, is the mean of what the carrier's flights owe under the
//     law of each (the line "passenger rights");
//   - a passenger with no seat today is the estimate that a decision
//     quotes for a passenger of a cancelled flight, and half the fare
//     (the lines "refunds" and "other carriers");
//   - a minute of a ferry is the scorecard's line "ferry flights", and an
//     aircraft out of place tonight is a ferry of 2 hours.
//
// The solver has no cost for the lines "reserves", "crew premiums" and
// "denied boarding": it has no crews in the world's problem, and it
// takes no more parties on a flight than the flight has seats.
func (s *Sim) recoveryCosts(code string) recovery.Costs {
	c := recovery.Costs{DelayMinute: costPerDelayMin, Grace: 15, Cancel: recoveryCancel, PaxMinute: recoveryPaxMinute, Moved: recoveryMoved,
		NoSeat: costPerCancelledPax, FareLost: recoveryFareLost, Swap: recoverySwap}
	flights := s.flying(code)
	var at2, at3 int64
	n := 0
	for i := 0; i < len(flights); i += max(len(flights)/200, 1) {
		f := flights[i]
		o2 := s.owed(f, dayplan.Flight{DepDelay: 120, ArrDelay: 120, LateAircraft: 120}, false)
		o3 := s.owed(f, dayplan.Flight{DepDelay: 180, ArrDelay: 180, LateAircraft: 180}, false)
		at2 += o2.Compensation + o2.Care
		at3 += o3.Compensation + o3.Care
		n++
	}
	if n > 0 {
		c.Late = []recovery.Step{{Minutes: 120, Cost: at2 / int64(n)}, {Minutes: 180, Cost: at3 / int64(n)}}
		c.Misconnect = at3 / int64(n)
	}
	per := int64(costPerBlockMinBase + costPerBlockMinCrew)
	if len(flights) > 0 {
		f := flights[0]
		if block := f.ArrMin - f.DepMin; block > 0 {
			per = s.ferryCost(code, f.Tail, f.From, f.To, block) / int64(block)
		}
	}
	c.FerryMinute, c.AircraftOut = per, 120*per
	pol := s.recoveryPolicyOf(code)
	return c.Weigh(pol.Passengers, pol.Cost, pol.Morning)
}

// liveSegment says a segment of a booking holds a seat.
func liveSegment(status string) bool {
	switch status {
	case "XX", "HX", "UN", "UC", "NO", "":
		return false
	}
	return true
}

// partiesOf is the parties of a carrier's flights of today, from its own
// book: each booking with the flights of its trip that the carrier flies
// today, in order, its passengers and its fare. A booking of 2 flights is
// a party that connects. The fare of a party is its share of what its
// flights have sold. A carrier with no book here has parties of 4
// passengers on each flight, by the count of the flight's passengers, and
// no party that connects.
func (s *Sim) partiesOf(code string) []recovery.Party {
	if s.rec.parties != nil {
		return s.rec.parties(code)
	}
	flights := s.flying(code)
	w := seatWorld{s}
	perSeat := func(f world.Flight) int64 {
		booked, _ := w.booked(f)
		if booked <= 0 || s.Ledger == nil {
			return 0
		}
		return s.legRevenue(f) / int64(booked)
	}
	var out []recovery.Party
	if t := s.Tenants[code]; t != nil && t.Store != nil {
		by := map[string]world.Flight{}
		for _, f := range flights {
			by[strings.TrimLeft(f.Number, "0")+"/"+f.From] = f
		}
		wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		seen := map[string]bool{}
		for _, f := range flights {
			recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
			if err != nil {
				continue
			}
			for _, rec := range recs {
				if seen[rec.RecordLocator] {
					continue
				}
				seen[rec.RecordLocator] = true
				pt := recovery.Party{ID: rec.RecordLocator}
				for _, sg := range rec.Segments {
					g, ok := by[strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
					if !ok || sg.Carrier != code || !liveSegment(sg.Status) || strings.ToUpper(sg.Depart.Format("02Jan")) != wire {
						continue
					}
					pt.Legs = append(pt.Legs, dayplan.Key(g))
					pt.Count = max(pt.Count, sg.Seats)
					pt.Fare += perSeat(g) * int64(sg.Seats)
				}
				if len(pt.Legs) > 0 && pt.Count > 0 {
					out = append(out, pt)
				}
			}
		}
		return out
	}
	for _, f := range flights {
		booked, seats := w.booked(f)
		booked = min(booked, seats)
		fare := perSeat(f)
		for k := 0; booked > 0; k++ {
			n := min(booked, recoveryParty)
			out = append(out, recovery.Party{ID: dayplan.Key(f) + "#" + strconv.Itoa(k), Count: n, Fare: fare * int64(n), Legs: []string{dayplan.Key(f)}})
			booked -= n
		}
	}
	return out
}

// solveOptions is what the plan of the day needs to give a carrier's day
// to the solver. add is what the airports cannot take beside what the day
// has.
func (s *Sim) solveOptions(code string, add map[string]recovery.Airport) dayplan.SolveOptions {
	// The minutes of a ferry: the shortest block that the carrier's
	// schedule has over the pair, or the distance.
	blocks := map[string]int{}
	for _, f := range s.timetable(code) {
		block := f.BlockMin
		if block <= 0 {
			block = f.ArrMin - f.DepMin
		}
		if k := f.From + f.To; block > 0 && (blocks[k] == 0 || block < blocks[k]) {
			blocks[k] = block
		}
	}
	return dayplan.SolveOptions{Costs: s.recoveryCosts(code), Parties: s.partiesOf(code), Add: add,
		Final: func(f world.Flight) bool { return s.heard(f) },
		Block: func(from, to string) int {
			if s.closedAt(from) || s.closedAt(to) {
				return 0
			}
			if b := blocks[from+to]; b > 0 {
				return b
			}
			a, okA := s.airports[from]
			b, okB := s.airports[to]
			if !okA || !okB {
				return 120
			}
			return int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon)/800*60) + 25
		}}
}

func recoveryCounts(c recovery.Counts) airline.RecoveryCounts {
	return airline.RecoveryCounts{Cancelled: c.Cancelled, Late: c.Late, DelayMin: c.DelayMin, NoSeat: c.NoSeat, Missed: c.Missed, Moved: c.Moved,
		PaxDelayMin: c.PaxDelayMin, Ferries: c.Ferries, AircraftOut: c.AircraftOut}
}

// planView is a plan of the solver for the page and the tools.
func planView(pl *recovery.Plan, pr recovery.Problem, pos int, why string) *airline.RecoveryPlan {
	v := &airline.RecoveryPlan{At: hhmm(max(pos, 0)), Why: why, Flights: len(pr.Flights), Aircraft: len(pr.Aircraft), Parties: len(pr.Parties),
		Cost: pl.Cost.Total(), Before: pl.Before.Total(), Bound: pl.Bound, Count: recoveryCounts(pl.Count), BeforeCount: recoveryCounts(pl.BeforeCount),
		SolveMS: int(pl.Elapsed / time.Millisecond), Stopped: pl.Stopped, Steps: pl.Steps, Lines: []airline.RecoveryLine{}, Moves: []airline.RecoveryMove{}}
	for _, pt := range pr.Parties {
		v.Passengers += pt.Count
	}
	before := map[string]int64{}
	for _, l := range pl.Before.Lines() {
		before[l.Name] = l.Cost
	}
	seen := map[string]bool{}
	for _, l := range pl.Cost.Lines() {
		v.Lines = append(v.Lines, airline.RecoveryLine{Name: l.Name, Cost: l.Cost, Before: before[l.Name]})
		seen[l.Name] = true
	}
	for _, l := range pl.Before.Lines() {
		if !seen[l.Name] {
			v.Lines = append(v.Lines, airline.RecoveryLine{Name: l.Name, Before: l.Cost})
		}
	}
	for _, mv := range pl.Moves {
		v.Moves = append(v.Moves, airline.RecoveryMove{Kind: mv.Kind, Flight: mv.Flight, Aircraft: mv.Aircraft, Was: mv.Was, Minutes: mv.Minutes, From: mv.From, To: mv.To,
			Forced: mv.Forced, Cost: mv.Cost, Saves: mv.Saves, Why: mv.Why, Passengers: mv.Passengers, Connecting: mv.Connecting})
	}
	// The moves that the plan chose first, and of them the costliest.
	sort.SliceStable(v.Moves, func(i, j int) bool {
		if v.Moves[i].Forced != v.Moves[j].Forced {
			return !v.Moves[i].Forced
		}
		return v.Moves[i].Cost > v.Moves[j].Cost
	})
	return v
}

// planFor asks the solver for a plan of a carrier's day from the present.
func (s *Sim) planFor(code string, add map[string]recovery.Airport, limit time.Duration) (*recovery.Plan, recovery.Problem, dayplan.SolveOptions) {
	opt := s.solveOptions(code, add)
	pr := s.fate.Problem(s.Manifest, code, s.minute(), opt)
	return recovery.Solve(pr, recovery.Options{Limit: limit}), pr, opt
}

// dayAsFlown is a carrier's day as the plan of the day has it, in the
// solver's numbers: each flight at its time or cancelled, and each party
// on the flights that are left.
func (s *Sim) dayAsFlown(code string, opt dayplan.SolveOptions) *recovery.Plan {
	opt.AsFlown = true
	return recovery.Evaluate(s.fate.Problem(s.Manifest, code, s.minute(), opt))
}

// brokenNow is the flights of a carrier still to come that the plan of
// the day has cancelled for their aircraft or their crew, and whose
// cancellation the world has not heard: the flights that do not fly in
// the solver's problem when the solver has the day as it is.
func (s *Sim) brokenNow(code string, pos int) int {
	n := 0
	for _, f := range s.flying(code) {
		fate := s.fate.Of(f)
		if fate.Cancelled && !fate.Off && !fate.Left && (fate.NoAircraft() || fate.ForCrew()) && !s.heard(f) && f.DepMin+fate.DepDelay > pos {
			n++
		}
	}
	return n
}

// recoveryDue says the desk of a carrier solves the day now: 3 lines or
// more are in trouble, and the desk made no plan in the last hour, or more
// lines are in trouble than its last plan left.
func (s *Sim) recoveryDue(code string, cur int) bool {
	if s.fate == nil || s.rec.off || s.External(code) || !s.recoveryPolicyOf(code).Auto {
		return false
	}
	n := s.fate.Trouble(s.Manifest, code, cur, recoveryLate)
	if n < recoveryLines {
		return false
	}
	s.rec.mu.Lock()
	defer s.rec.mu.Unlock()
	at, made := s.rec.at[code]
	if made && at > cur {
		// The plan is of the day before.
		made = false
	}
	return !s.rec.busy[code] && (!made || (cur-at >= recoveryEvery && n > s.rec.seen[code]))
}

// recoveryTick has each carrier's desk look at its day each half hour.
func (s *Sim) recoveryTick(ctx context.Context, prev, cur int) {
	if s.Airline == nil || s.fate == nil || prev < 0 || cur/30 == prev/30 {
		return
	}
	for code := range s.Tenants {
		if !s.recoveryDue(code, cur) {
			continue
		}
		s.desksBusy.Add(1)
		go func(code string) {
			defer s.desksBusy.Add(-1)
			s.solveDay(ctx, code, "")
		}(code)
	}
}

// solveDay is the desk that solves a carrier's day. It asks the solver for
// a plan and carries it out when the plan costs less than the day with no
// move. A plan that cancels more flights than the carrier's policy takes
// is a decision of the operations seat: take the plan, mend line by line,
// or leave the day. The default is to mend line by line, which is what
// the desk of a carrier that nobody runs then does. It returns what was
// done, in words.
func (s *Sim) solveDay(ctx context.Context, code, why string) string {
	if s.fate == nil || s.Airline == nil || s.External(code) {
		return ""
	}
	s.rec.mu.Lock()
	if s.rec.busy == nil {
		s.rec.busy, s.rec.last, s.rec.at, s.rec.seen = map[string]bool{}, map[string]*airline.RecoveryPlan{}, map[string]int{}, map[string]int{}
	}
	if s.rec.busy[code] {
		s.rec.mu.Unlock()
		return "the desk is at work on a plan"
	}
	s.rec.busy[code] = true
	s.rec.mu.Unlock()
	pos := s.minute()
	trouble := s.fate.Trouble(s.Manifest, code, pos, recoveryLate)
	if why == "" {
		why = fmt.Sprintf("%d lines are in trouble", trouble)
	}
	pl, pr, opt := s.planFor(code, nil, s.rec.timeLimit())
	view := planView(pl, pr, pos, why)
	pol := s.recoveryPolicyOf(code)
	extra := pl.Count.Cancelled - pl.BeforeCount.Cancelled
	saves := pl.Before.Total() - pl.Cost.Total()
	chosen := 0
	for _, mv := range pl.Moves {
		if !mv.Forced {
			chosen++
		}
	}
	// The solver's day with no move against the plan of the day.
	own := s.brokenNow(code, pos)
	drift := max(recoveryDrift, own/5)
	if s.rec.drift != 0 {
		drift = max(s.rec.drift, 0)
	}
	res := ""
	switch {
	case pl.BeforeCount.Cancelled-own > drift || own-pl.BeforeCount.Cancelled > drift:
		view.Choice = "lines"
		why = fmt.Sprintf("%s; the plan is not carried out: the solver has %d flights that do not fly with no move, and the day has %d", why, pl.BeforeCount.Cancelled, own)
		view.Why = why
	case saves <= 0 || chosen == 0:
		view.Choice = "leave"
		res = fmt.Sprintf("the desk solved the day (%s) and found no plan that costs less than the day as it is, %s", why, money(float64(pl.Before.Total())))
	case extra > pol.Cancels:
		view.Choice = s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: "ops",
			Title: fmt.Sprintf("A recovery plan cancels %d flights more than the day has: %s", extra, why),
			Detail: fmt.Sprintf("The solver has a plan for the %d flights of the day that have not landed. The day costs %s with no move and %s under the plan: %d flights cancelled where %d are, %d passengers with no seat today where %d are, %d who miss a connection where %d do. Your policy takes a plan that cancels %d flights more with no question. Take: the desk carries the plan out. Lines: the desk mends each line alone, with the aircraft of its station. Leave: the day stays as it is.",
				len(pr.Flights), money(float64(pl.Before.Total())), money(float64(pl.Cost.Total())), pl.Count.Cancelled, pl.BeforeCount.Cancelled,
				pl.Count.NoSeat, pl.BeforeCount.NoSeat, pl.Count.Missed, pl.BeforeCount.Missed, pol.Cancels),
			Options: []airline.Option{{Key: "take", Label: "take the plan", Cost: pl.Cost.Total()}, {Key: "lines", Label: "mend line by line"},
				{Key: "leave", Label: "leave the day as it is", Cost: pl.Before.Total()}},
			Default: "lines"})
	default:
		view.Choice = "take"
	}
	switch view.Choice {
	case "take":
		done, changed := s.fate.CarryOut(s.Manifest, code, pl, s.minute(), opt)
		if t := s.Tenants[code]; t != nil {
			for _, f := range done.Gone {
				s.announceCancellation(ctx, t, f, s.BookingDate, dayplan.ReasonPlan)
			}
		}
		then := s.dayAsFlown(code, opt)
		view.Done = &airline.RecoveryDone{Steps: done.Steps, Swapped: done.Swapped, Cancelled: done.Cancelled, Held: done.Held, Ferried: done.Ferried, Refused: done.Refused,
			Then: recoveryCounts(then.Count), ThenCost: then.Cost.Total()}
		if view.Done.Steps == nil {
			view.Done.Steps = []string{}
		}
		res = fmt.Sprintf("the desk solved the day (%s) and carried the plan out: %d legs with another aircraft, %d flights cancelled, %d held, %d ferries. The solver has the day at %s where it was %s. %s",
			why, done.Swapped, done.Cancelled, done.Held, done.Ferried, money(float64(pl.Cost.Total())), money(float64(pl.Before.Total())), s.tell(changed))
	case "lines":
		n := s.mendLines(code)
		res = fmt.Sprintf("the desk mends line by line (%s): it worked %d lines", why, n)
	case "leave":
		if res == "" {
			res = fmt.Sprintf("the day stays as it is (%s)", why)
		}
	}
	cur := s.minute()
	s.rec.mu.Lock()
	s.rec.last[code], s.rec.at[code] = view, cur
	s.rec.seen[code] = s.fate.Trouble(s.Manifest, code, cur, recoveryLate)
	s.rec.busy[code] = false
	s.rec.plans++
	s.rec.solveTime += pl.Elapsed
	if view.Choice == "take" {
		s.rec.taken++
		s.rec.moves += chosen
	}
	s.rec.mu.Unlock()
	if !s.Airline.Manual(code, "ops") {
		s.auditAutopilot(code, "ops", "solve", map[string]any{"why": why, "choice": view.Choice, "cancelled": pl.Count.Cancelled, "was_cancelled": pl.BeforeCount.Cancelled}, "", "", res)
	}
	s.Airline.Emit(code, "action", res, nil)
	return res
}

// mendLines is the desk of recovery.go for each aircraft of a carrier
// that has a leg with no aircraft, the legs in the order of their
// departures. It returns the lines that it worked.
func (s *Sim) mendLines(code string) int {
	var first []world.Flight
	for _, tl := range s.fate.Fleet(s.Manifest, code, s.minute()) {
		if len(tl.Stranded) > 0 {
			first = append(first, tl.Stranded[0])
		}
	}
	sort.Slice(first, func(i, j int) bool {
		if first[i].DepMin != first[j].DepMin {
			return first[i].DepMin < first[j].DepMin
		}
		return dayplan.Key(first[i]) < dayplan.Key(first[j])
	})
	for _, f := range first {
		if s.fate.Of(f).NoAircraft() {
			s.Airline.Emit(code, "action", s.deskRecovers(f), nil)
		}
	}
	return len(first)
}

// Recovery implements airline.Recoverer: the recovery desk of a carrier,
// and a plan of the solver when the request asks for one. A plan that is
// asked for changes nothing.
func (w seatWorld) Recovery(code string, q airline.RecoveryQuery) (airline.RecoveryView, error) {
	s := w.s
	if s.fate == nil || len(s.flying(code)) == 0 {
		return airline.RecoveryView{}, fmt.Errorf("no carrier %q flies here today", code)
	}
	pos := s.minute()
	v := airline.RecoveryView{Carrier: code, Clock: hhmm(max(pos, 0)), Policy: s.recoveryPolicyOf(code), SolveAt: recoveryLines, LateMin: recoveryLate,
		Trouble: s.fate.Trouble(s.Manifest, code, pos, recoveryLate)}
	s.rec.mu.Lock()
	if last := s.rec.last[code]; last != nil {
		cp := *last
		v.Last = &cp
	}
	s.rec.mu.Unlock()
	if !q.Plan && q.Event == "" {
		return v, nil
	}
	var add map[string]recovery.Airport
	event := ""
	if q.Event != "" {
		if _, ok := s.airports[q.Airport]; !ok {
			return v, fmt.Errorf("no airport %q in this world", q.Airport)
		}
		if q.Duration <= 0 {
			q.Duration = 180
		}
		from := max(pos, 0) + q.In
		switch q.Event {
		case "closure":
			add = map[string]recovery.Airport{q.Airport: {Closed: []recovery.Window{{From: from, To: from + q.Duration}}}}
			event = fmt.Sprintf("%s closed from %s for %d minutes", q.Airport, hhmm(from), q.Duration)
		case "rate":
			if q.Rate <= 0 {
				return v, fmt.Errorf("a rate needs the arrivals in an hour: rate")
			}
			add = map[string]recovery.Airport{q.Airport: {Arrivals: []recovery.Rate{{From: from, To: from + q.Duration, PerHour: q.Rate}}}}
			event = fmt.Sprintf("%s takes %d arrivals an hour from %s for %d minutes", q.Airport, q.Rate, hhmm(from), q.Duration)
		default:
			return v, fmt.Errorf("an event of a plan is closure or rate")
		}
	}
	limit := s.rec.timeLimit()
	if q.Seconds > 0 {
		limit = time.Duration(min(q.Seconds, 60)) * time.Second
	}
	pl, pr, _ := s.planFor(code, add, limit)
	v.Plan = planView(pl, pr, pos, "asked for")
	v.Plan.Event = event
	return v, nil
}

// actSolve is the levers of the desk that solves the day: recovery
// sets the carrier's policy, and solve has the desk solve the day now.
func (w seatWorld) actSolve(ctx context.Context, code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	switch a.Kind {
	case "solve":
		if s.fate == nil {
			return "", true, fmt.Errorf("the day has no plan")
		}
		res := s.solveDay(context.WithoutCancel(ctx), code, "a seat asked")
		if res == "" {
			return "", true, fmt.Errorf("this world flies no day of %s", code)
		}
		return res, true, nil
	case "recovery":
	default:
		return "", false, nil
	}
	pol := s.recoveryPolicyOf(code)
	fields := strings.FieldsFunc(a.Policy, func(r rune) bool { return r == ' ' || r == ',' })
	if len(fields) == 0 {
		return "", true, fmt.Errorf("a policy for recovery names what it sets: passengers=, cost= and morning= (weights from 0 to 10), cancels= (flights from 0 to 500), auto= (on or off). The policy is now %s", pol)
	}
	for _, fd := range fields {
		name, raw, ok := strings.Cut(fd, "=")
		if !ok {
			return "", true, fmt.Errorf("%q is not name=value", fd)
		}
		switch strings.ToLower(name) {
		case "auto":
			switch strings.ToLower(raw) {
			case "on":
				pol.Auto = true
			case "off":
				pol.Auto = false
			default:
				return "", true, fmt.Errorf("auto is on or off")
			}
		case "cancels":
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > 500 {
				return "", true, fmt.Errorf("cancels is a count of flights from 0 to 500")
			}
			pol.Cancels = n
		case "passengers", "cost", "morning":
			x, err := strconv.ParseFloat(raw, 64)
			if err != nil || x < 0 || x > 10 {
				return "", true, fmt.Errorf("%s is a weight from 0 to 10", name)
			}
			switch strings.ToLower(name) {
			case "passengers":
				pol.Passengers = x
			case "cost":
				pol.Cost = x
			default:
				pol.Morning = x
			}
		default:
			return "", true, fmt.Errorf("no such part of the policy %q: passengers, cost, morning, cancels or auto", name)
		}
	}
	s.rec.mu.Lock()
	if s.rec.policy == nil {
		s.rec.policy = map[string]airline.RecoveryPolicy{}
	}
	s.rec.policy[code] = pol
	s.rec.mu.Unlock()
	return fmt.Sprintf("the policy for recovery is now %s: a plan weighs what the passengers have by %g, what the day's flying costs by %g and what the day leaves for the next one by %g, and the desk carries out a plan that cancels up to %d flights more than the day has with no question. %s",
		pol, pol.Passengers, pol.Cost, pol.Morning, pol.Cancels, map[bool]string{true: "The desk solves the day by itself from 3 lines in trouble", false: "The desk solves the day when you pull the lever solve, and at no other time"}[pol.Auto]), true, nil
}
