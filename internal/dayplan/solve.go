package dayplan

// The day of 1 carrier as a problem for the recovery solver of jetway
// (pkg/recovery), and a plan of the solver carried out with the levers
// that the plan has. Recover mends 1 line with the aircraft of the
// station. The solver has all the lines of the carrier, the passengers of
// each flight with their trips, and the costs. See docs/noc.md, "A desk
// that solves the day".

import (
	"fmt"
	"sort"
	"strconv"

	"github.com/adamf/jetway/pkg/recovery"

	"github.com/adamf/wholesky/internal/world"
)

// The world's numbers of a solved day.
const (
	// SolveEnd is the last minute at which a flight of the day may land:
	// 0600 of the next day. The plan is of 1 day.
	SolveEnd = 30 * 60
	// SolveConnect is the least minutes of a passenger between 2 flights
	// of the carrier, where the world gives the solver none.
	SolveConnect = 40
	// SolveHold is the most minutes that the solver holds a flight for
	// passengers who connect. It is the bound of the desk's own wait.
	SolveHold = 20
	// ReasonPlan is the reason of a flight that a recovery plan cancels.
	ReasonPlan = "cancelled by the recovery plan"
)

// sameWait does not compile when the solver's wait of a crew after a
// flight that it rides (recovery.Problem.Sit, which Problem sets to
// MinTurnMin) is other than the plan's wait of the pilots of a ferry after
// their ride (PositionConnect). The solver and the plan of the day then
// have a ferry leave at the same minute after the same ride.
var sameWait = [1]struct{}{}[PositionConnect-MinTurnMin]

// SolveOptions is what the plan needs from the world to give a carrier's
// day to the solver.
type SolveOptions struct {
	// Costs is what each thing costs the carrier, in cents.
	Costs recovery.Costs
	// Parties is the parties of the carrier's flights. A leg of a party
	// is the plan's key of a flight (Key).
	Parties []recovery.Party
	// Cabins is the seats of each cabin of the aircraft that the schedule
	// gives a flight. With nil, an aircraft has 1 cabin of the flight's
	// seats.
	Cabins func(f world.Flight) []int
	// Block is the minutes that a ferry takes between 2 airports, and 0
	// when none can fly.
	Block func(from, to string) int
	// Rides are the flights from a crew base to a station that reserve
	// pilots of an aircraft can still report for, the first to land first:
	// the flights that the desk which mends a line has (RecoverOptions).
	// The pilots of a ferry ride one to an aircraft that has no crew with
	// it and is at no crew base. With nil, no pilots ride.
	Rides func(tail, station string) []Ride
	// Final says the world has heard the cancellation of a flight: no
	// plan puts the flight back.
	Final func(f world.Flight) bool
	// Connect is the least minutes of a passenger between 2 flights. 0 is
	// SolveConnect.
	Connect int
	// Add is what the airports cannot take beside what the day has: an
	// event that somebody asks about before it happens.
	Add map[string]recovery.Airport
	// AsFlown gives the day as the plan has it, to be counted and not to
	// be solved: each flight of the day leaves at the time that the plan
	// gives it, with an aircraft of its own, and each cancelled flight is
	// a flight with no aircraft. The solver's count of such a day has the
	// passengers of each cancelled flight and of each missed connection on
	// the flights that are left.
	AsFlown bool
}

// Problem is the day of 1 carrier, from the present, as the solver takes
// it. A flight is in it when it has not landed and no cancellation of it
// is final. The earliest time of a flight is the delay that the day gives
// it without its aircraft and its crew: its own, its slot, the queue for
// the runway, the de-icing and the night rule. The aircraft are where the
// plan has them. An aircraft must end the day where its line ends, or at
// the station of a check that is due in the night to come. An aircraft
// may not fly a leg that a limit of a defect stops. The airports that
// take no landing are closed for that time.
//
// The crews are the duties of the plan, and each keeps its flights: the
// desk has no lever that gives a leg to another crew. A crew is where its
// duty has brought it, so a leg whose crew did not come does not fly in
// the solver's day. A leg that the plan has cancelled for its crew has no
// crew. The solver has no limit of a duty and no reserve: the plan of the
// day works those when the plan is carried out.
//
// An aircraft says from which minute it can leave as a ferry from where it
// stands, or that it cannot (ferryFrom): the plan's own rule for the
// pilots of a ferry. Until 1 January 2027 the solver had pilots for a
// ferry at each airport after 45 minutes, and the plan of the day then
// refused a ferry from a station that no crew could come to. An aircraft
// that is in the air says nothing: it is not at the airport of the field.
//
// Pilots who ride a flight to the aircraft ride a flight of the problem:
// the rule takes a flight of the carrier that has not left. The aircraft
// then names that flight (recovery.Aircraft.FerryRide), and the solver has
// the ferry leave Sit minutes after the flight lands in its own plan, and
// not fly when its plan does not fly that flight before the ferry. A plan
// can give the ride to the aircraft that waits for the pilots, and a
// minute alone does not say that. A ride that is no flight of the problem
// gives the minute alone: 30 minutes after it lands as the day has it.
func (p *Plan) Problem(m *world.Manifest, carrier string, now int, opt SolveOptions) recovery.Problem {
	if p == nil {
		return recovery.Problem{}
	}
	all, hubs := p.lines(m)
	checks := p.Checks(m, carrier)
	shuts := p.Shuts()
	p.mu.RLock()
	defer p.mu.RUnlock()
	pr := recovery.Problem{Now: max(now, p.od.Begins(carrier)), End: p.od.Begins(carrier) + SolveEnd, Turn: MinTurnMin, Connect: opt.Connect, FerryNotice: FerryNotice, MaxHold: SolveHold,
		Costs: opt.Costs, Block: opt.Block, Parties: opt.Parties, Airports: map[string]recovery.Airport{}}
	if pr.Connect == 0 {
		pr.Connect = SolveConnect
	}
	for _, sh := range shuts {
		a := pr.Airports[sh.Airport]
		a.Closed = append(a.Closed, recovery.Window{From: sh.Start, To: sh.End})
		pr.Airports[sh.Airport] = a
	}
	for iata, add := range opt.Add {
		a := pr.Airports[iata]
		a.Closed = append(a.Closed, add.Closed...)
		a.NoLanding = append(a.NoLanding, add.NoLanding...)
		a.NoTakeoff = append(a.NoTakeoff, add.NoTakeoff...)
		a.Arrivals = append(a.Arrivals, add.Arrivals...)
		a.Departures = append(a.Departures, add.Departures...)
		pr.Airports[iata] = a
	}
	lines := p.linesOf(all, carrier)
	// air is the leg that each aircraft in the air is on, and barred the
	// legs that a limit of a defect stops for an aircraft.
	air := map[string]world.Flight{}
	barred := map[string]map[string]bool{}
	// duties is the legs of each crew: at is the minute of the leg, to
	// where it lands when it has flown, and from where the crew stays
	// when the leg is cancelled for good. in says the leg is in the
	// problem.
	type dutyLeg struct {
		at       int
		from, to string
		in, flew bool
	}
	duties := map[string][]dutyLeg{}
	// inProblem is the flights of the problem: the flights that the pilots
	// of a ferry can ride in the solver's plan.
	inProblem := map[string]bool{}
	for _, lk := range lines {
		legs := all[lk]
		for i, f := range legs {
			key := Key(f)
			pf := p.Flights[key]
			if pf == nil || pf.Off {
				continue
			}
			crew := pf.DutyOn(f.Tail) + "/" + strconv.Itoa(pf.Duty)
			if pf.Reserve {
				crew += "/reserve"
			}
			if opt.AsFlown {
				fl := recovery.Flight{ID: key, From: f.From, To: f.To, Dep: f.DepMin, Arr: f.ArrMin, Type: f.Equipment}
				if fl.Arr <= fl.Dep {
					fl.Arr = fl.Dep + max(f.BlockMin, 1)
				}
				if !pf.Cancelled {
					fl.Aircraft, fl.Earliest = "flown/"+key, f.DepMin+pf.DepDelay
					ac := recovery.Aircraft{Tail: fl.Aircraft, Type: f.Equipment, At: f.From, Cabins: []int{f.Seats}}
					if opt.Cabins != nil {
						ac.Cabins = opt.Cabins(f)
					}
					pr.Aircraft = append(pr.Aircraft, ac)
				}
				pr.Flights = append(pr.Flights, fl)
				continue
			}
			left := gone(f, pf, now)
			if left && (pf.Cancelled || f.ArrMin+pf.ArrDelay <= now) {
				duties[crew] = append(duties[crew], dutyLeg{at: f.DepMin, from: f.From, to: f.To, flew: !pf.Cancelled})
				continue
			}
			if pf.Cancelled && (!pf.own() || p.released[key] || (opt.Final != nil && opt.Final(f))) {
				duties[crew] = append(duties[crew], dutyLeg{at: f.DepMin, from: f.From, to: f.To})
				continue
			}
			// A leg that the plan has cancelled for its crew has no crew in
			// the problem: the roster found none, and the solver has no
			// reserve. The crew desk can still give it one (a reserve that
			// rides a flight), and the day is then better than the plan.
			if pf.ForCrew() {
				duties[crew] = append(duties[crew], dutyLeg{at: f.DepMin, from: f.From, to: f.To})
				crew = ""
			} else {
				duties[crew] = append(duties[crew], dutyLeg{at: f.DepMin, from: f.From, to: f.To, in: true})
			}
			tail := p.aircraft(f)
			fl := recovery.Flight{ID: key, From: f.From, To: f.To, Dep: f.DepMin, Arr: f.ArrMin, Aircraft: tail, Crew: crew, Type: f.Equipment, Left: left, Held: heldTo(f, pf)}
			if fl.Arr <= fl.Dep {
				fl.Arr = fl.Dep + max(f.BlockMin, 1)
			}
			switch {
			case left:
				fl.Earliest = f.DepMin + pf.DepDelay
				air[tail] = f
			case pf.Cancelled:
				fl.Earliest = f.DepMin + max(pf.Own+pf.ATFM, 0)
				if pf.ForLimit() {
					if barred[tail] == nil {
						barred[tail] = map[string]bool{}
					}
					barred[tail][key] = true
				}
			default:
				fl.Earliest = f.DepMin + max(pf.DepDelay-pf.LateAircraft-pf.LateCrew, 0)
			}
			turn := MinTurnMin
			if p.MinTurn != nil {
				turn = p.MinTurn(f)
			}
			if i > 0 {
				turn = min(turn, max(f.DepMin-legs[i-1].ArrMin, 0))
			}
			fl.Turn = max(turn, 1)
			pr.Flights = append(pr.Flights, fl)
			inProblem[key] = true
		}
	}
	if opt.AsFlown {
		pr.Now = 0
		return pr
	}
	// Each crew is where the legs of its duty that are not in the problem
	// left it: where the last of them that flew landed, or where the first
	// of them that was cancelled begins.
	var crews []string
	for id := range duties {
		crews = append(crews, id)
	}
	sort.Strings(crews)
	// Sit is also the minutes after which the pilots of a ferry are at the
	// aircraft when the flight that they ride has landed, in the solver.
	// The plan of the day has PositionConnect for that: sameWait holds the
	// 2 to the same minutes.
	pr.FixedCrews, pr.Sit = true, MinTurnMin
	for _, id := range crews {
		legs := duties[id]
		sort.SliceStable(legs, func(i, j int) bool { return legs[i].at < legs[j].at })
		at, in := "", false
		for _, l := range legs {
			if l.in {
				if at == "" {
					at = l.from
				}
				in = true
				break
			}
			switch {
			case l.flew:
				at = l.to
			case at == "":
				at = l.from
			}
		}
		if in {
			pr.Crews = append(pr.Crews, recovery.Crew{ID: id, At: at})
		}
	}
	due := map[string]string{}
	for _, c := range checks {
		if c.Left <= 0 && c.Tonight != "" {
			due[c.Tail] = c.Tonight
		}
	}
	for _, t := range p.fleet(m, carrier, now) {
		ac := recovery.Aircraft{Tail: t.Tail, Type: t.Type, At: t.At}
		if t.Since >= 0 {
			ac.Free = t.Since + MinTurnMin
		}
		if f, ok := air[t.Tail]; ok {
			// The leg that it is on brings it to where the fleet has it.
			ac.At, ac.Free = f.From, 0
		} else if opt.Block != nil {
			// No ferry leaves before the notice. The pilots who ride a
			// flight of the problem have their minute from the solver's
			// plan, and the notice is the solver's own.
			from, ride, ok := p.ferryFrom(carrier, t, hubs, now, opt.Rides)
			switch {
			case !ok:
				ac.FerryFrom = -1
			case ride != nil && inProblem[Key(*ride)]:
				ac.FerryRide = Key(*ride)
			default:
				ac.FerryFrom = max(from, pr.Now+FerryNotice)
			}
		}
		own := all[lineKey(carrier, t.Tail)]
		if len(own) > 0 {
			ac.Must = own[len(own)-1].To
			ac.Cabins = []int{own[0].Seats}
			if opt.Cabins != nil {
				ac.Cabins = opt.Cabins(own[0])
			}
		}
		if at, ok := due[t.Tail]; ok {
			// A check that is due costs more than a morning out of place.
			ac.Must, ac.MustCost = at, 4*opt.Costs.AircraftOut
		}
		if no := barred[t.Tail]; no != nil {
			ac.Bars = func(f recovery.Flight) string {
				if no[f.ID] {
					return "a limit of a defect stops the leg"
				}
				return ""
			}
		}
		pr.Aircraft = append(pr.Aircraft, ac)
	}
	return pr
}

// Carried is what the plan did with a plan of the solver.
type Carried struct {
	// Steps are the levers pulled, in words.
	Steps []string `json:"steps"`
	// Swapped is the legs that have another aircraft, Cancelled the
	// flights that the plan cancelled, Held the flights that it holds,
	// Ferried the ferries that fly, and Refused the moves that the day
	// did not take, with the reason of each in Steps.
	Swapped   int `json:"swapped"`
	Cancelled int `json:"cancelled"`
	Held      int `json:"held"`
	Ferried   int `json:"ferried"`
	Refused   int `json:"refused"`
	// Gone are the flights that the plan cancelled, for the world to
	// announce.
	Gone []world.Flight `json:"-"`
}

// CarryOut makes the moves of a plan of the solver on the day, with the
// levers that a seat has: an aircraft for a leg, a cancelled flight, a
// flight that is held, and a ferry. The lines are then worked again, with
// their crews, their slots and their airports, so the day after it is the
// plan's own and can be other than the solver's. A move for a flight that
// has left, or for an aircraft of another type, is not made. It returns
// what it did and the legs whose fate changed.
func (p *Plan) CarryOut(m *world.Manifest, carrier string, pl *recovery.Plan, now int, opt SolveOptions) (Carried, []world.Flight) {
	var done Carried
	if p == nil || pl == nil {
		return done, nil
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	byKey := map[string]world.Flight{}
	before := map[string]Flight{}
	for _, lk := range p.linesOf(all, carrier) {
		for _, f := range all[lk] {
			if pf := p.Flights[Key(f)]; pf != nil {
				byKey[Key(f)], before[Key(f)] = f, *pf
			}
		}
	}
	touched := map[string]bool{}
	open := func(id string) (world.Flight, *Flight, bool) {
		f, ok := byKey[id]
		if !ok {
			return f, nil, false
		}
		pf := p.Flights[id]
		return f, pf, pf != nil && !pf.Off && !gone(f, pf, now) && !p.released[id]
	}
	// The aircraft of each leg. A leg that the plan does not fly has the
	// aircraft of the plan too. The solver gives 2 aircraft each other's
	// legs, and a leg that went to an aircraft at another airport does not
	// fly in its day. The plan of the day must have that leg with that
	// aircraft, and not with the aircraft that the plan needs for another
	// leg: the leg would fly first and take the aircraft away.
	for _, fp := range pl.Flights {
		f, _, ok := open(fp.ID)
		was := p.aircraft(f)
		if !ok || fp.Aircraft == "" || fp.Aircraft == was {
			continue
		}
		if ta, tb := typeOf(all, carrier, fp.Aircraft), typeOf(all, carrier, f.Tail); ta != tb {
			done.Refused++
			done.Steps = append(done.Steps, fmt.Sprintf("%s keeps %s: %s is a %s", fp.ID, was, fp.Aircraft, ta))
			continue
		}
		if fp.Aircraft == f.Tail {
			p.ownLeg(fp.ID)
		} else {
			p.giveLeg(fp.ID, fp.Aircraft, lineKey(f.Carrier, f.Tail))
		}
		for _, t := range []string{was, fp.Aircraft, f.Tail} {
			touched[lineKey(carrier, t)] = true
		}
		if fp.Cancelled {
			done.Steps = append(done.Steps, fmt.Sprintf("%s has %s in place of %s, and the plan does not fly it", fp.Aircraft, fp.ID, was))
			continue
		}
		done.Swapped++
		done.Steps = append(done.Steps, fmt.Sprintf("%s flies %s in place of %s", fp.Aircraft, fp.ID, was))
	}
	// The flights that the plan cancels and those that it holds. A flight
	// that the plan holds keeps the minute of its hold: the plan of the day
	// works it at the place of that minute, as the solver flew it (heldTo).
	held := map[string]int{}
	for _, fp := range pl.Flights {
		held[fp.ID] = fp.Held
	}
	for _, mv := range pl.Moves {
		f, pf, ok := open(mv.Flight)
		if !ok || mv.Forced {
			continue
		}
		switch mv.Kind {
		case recovery.MoveCancel:
			if pf.Cancelled && !pf.own() {
				continue
			}
			pf.Cancelled, pf.Reason, pf.Code = true, ReasonPlan, "A"
			done.Cancelled++
			done.Gone = append(done.Gone, f)
			done.Steps = append(done.Steps, fmt.Sprintf("cancel %s", mv.Flight))
		case recovery.MoveDelay:
			if mv.Minutes <= pf.DepDelay {
				continue
			}
			pf.Own, pf.HeldTo = max(pf.Own, mv.Minutes), held[mv.Flight]
			done.Held++
			done.Steps = append(done.Steps, fmt.Sprintf("hold %s to %d minutes after its time", mv.Flight, mv.Minutes))
		default:
			continue
		}
		touched[lineKey(carrier, f.Tail)] = true
		touched[lineKey(carrier, p.aircraft(f))] = true
	}
	group := map[string]bool{}
	for lk := range touched {
		for _, g := range p.group(lk) {
			group[g] = true
		}
	}
	var keys []string
	for lk := range group {
		if len(all[lk]) > 0 {
			keys = append(keys, lk)
		}
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		p.reworkLines(m, keys, now)
	}
	// The ferries, when the legs have their aircraft.
	for _, mv := range pl.Moves {
		if mv.Kind != recovery.MoveFerry || opt.Block == nil {
			continue
		}
		block := opt.Block(mv.From, mv.To)
		if block <= 0 {
			done.Refused++
			done.Steps = append(done.Steps, fmt.Sprintf("no ferry %s %s-%s: an airport takes none", mv.Aircraft, mv.From, mv.To))
			continue
		}
		// The desk asks as the desk that mends a line does: with pilots who
		// ride a flight to the aircraft, when no crew is with it and none
		// is on call where it is (askFerry). Until 1 January 2027 it asked
		// with no ride.
		var rides func() []Ride
		if opt.Rides != nil {
			rides = func() []Ride { return opt.Rides(mv.Aircraft, mv.From) }
		}
		fe, base := p.askFerry(m, Ferry{Carrier: carrier, Aircraft: mv.Aircraft, From: mv.From, To: mv.To, Dep: max(now, 0) + FerryNotice, Block: block, Before: mv.Flight}, now, rides)
		if fe.Failed != "" {
			done.Refused++
			done.Steps = append(done.Steps, fmt.Sprintf("no ferry %s %s-%s: %s", mv.Aircraft, mv.From, mv.To, fe.Failed))
			continue
		}
		done.Ferried++
		how := ""
		if base != "" {
			how = " with a crew from " + base
		}
		done.Steps = append(done.Steps, fmt.Sprintf("ferry %s %s-%s%s", mv.Aircraft, fe.From, fe.To, how))
	}
	p.Summary.Duties = p.dutiesCut + p.Summary.Reserves
	var changed []world.Flight
	for key, f := range byKey {
		pf, b := p.Flights[key], before[key]
		if b.DepDelay != pf.DepDelay || p.landsLater(f, b, pf) || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, f)
		}
	}
	sort.Slice(changed, func(i, j int) bool { return Key(changed[i]) < Key(changed[j]) })
	return done, changed
}

// Trouble is the lines of a carrier that the day has broken, from the
// present: the aircraft with a leg still to come that has no aircraft or
// no crew, or that leaves late more than the minutes late.
func (p *Plan) Trouble(m *world.Manifest, carrier string, now, late int) int {
	if p == nil {
		return 0
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	n := 0
	for _, lk := range p.linesOf(all, carrier) {
		for _, f := range all[lk] {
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
