package sim

// Recovery by hand. A cancelled flight's aircraft stays where it is, and
// the plan cancels the legs that it cannot reach (internal/dayplan,
// lines.go). A seat has 3 levers to get them back: a swap gives 2
// aircraft each other's remaining legs, a ferry flies an aircraft empty to
// where a leg needs it, and a positioning puts a reserve crew from a crew
// base on a flight to the station of a leg. This file is those levers,
// the questions that the world asks a seat when a leg has no aircraft,
// and what a ferry says on the wire and costs.

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/mvt"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// reg is the registration that a flight's aircraft reports under: the
// schedule's, or another aircraft's after a swap.
func (s *Sim) reg(f world.Flight) string {
	if s.fate != nil {
		if a := s.fate.Aircraft(f); a != "" {
			return a
		}
	}
	return regOf(f)
}

func flightName(f world.Flight) string {
	return f.Carrier + strings.TrimLeft(f.Number, "0") + " " + f.From + "-" + f.To
}

// tailNow is one aircraft of a carrier at the present.
func (s *Sim) tailNow(code, tail string, pos int) (dayplan.Tail, bool) {
	for _, t := range s.fate.Fleet(s.Manifest, code, pos) {
		if t.Tail == tail {
			return t, true
		}
	}
	return dayplan.Tail{}, false
}

// ferryBlock is the minutes that a ferry takes between 2 airports: the
// shortest block that the schedule has over the pair, or 800 km in an
// hour with 25 minutes on the ground at the 2 ends.
func (s *Sim) ferryBlock(from, to string) int {
	best := 0
	for _, f := range s.Manifest.Flights {
		if f.From != from || f.To != to {
			continue
		}
		block := f.BlockMin
		if block <= 0 {
			block = f.ArrMin - f.DepMin
		}
		if block > 0 && (best == 0 || block < best) {
			best = block
		}
	}
	if best > 0 {
		return best
	}
	a, okA := s.airports[from]
	b, okB := s.airports[to]
	if !okA || !okB {
		return 120
	}
	return int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon)/800*60) + 25
}

// tell puts on a carrier's tape what a recovery changed, and returns it in
// a few words for the seat that asked.
func (s *Sim) tell(changed []world.Flight) string {
	var later, back, lost []string
	for _, g := range changed {
		fate := s.fate.Of(g)
		text := ""
		switch {
		case fate.Cancelled:
			text = flightName(g) + ": " + fate.Reason
			lost = append(lost, text)
		case fate.DepDelay > 0:
			text = fmt.Sprintf("%s leaves %s (+%d) with %s", flightName(g), hhmm(g.DepMin+fate.DepDelay), fate.DepDelay, s.reg(g))
			later = append(later, text)
		default:
			text = fmt.Sprintf("%s leaves on time with %s", flightName(g), s.reg(g))
			back = append(back, text)
		}
		if s.Airline != nil {
			s.Airline.Emit(g.Carrier, "incident", text, map[string]any{"flight": g.Carrier + g.Number, "board": g.From, "delay": fate.DepDelay, "cancelled": fate.Cancelled})
		}
	}
	var parts []string
	for _, list := range [][]string{back, later, lost} {
		if len(list) > 4 {
			list = append(list[:4:4], fmt.Sprintf("and %d more", len(list)-4))
		}
		parts = append(parts, list...)
	}
	if len(parts) == 0 {
		return "no flight changed"
	}
	return strings.Join(parts, "; ")
}

// heard says the world has heard a flight's cancellation: it is final.
func (s *Sim) heard(f world.Flight) bool {
	_, done := s.announced.Load(dayplan.Key(f))
	return done
}

// swapTails is the swap lever.
func (s *Sim) swapTails(code, one, two string) (string, error) {
	pos := s.minute()
	changed, err := s.fate.Swap(s.Manifest, code, one, two, pos)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s and %s have each other's legs from now. %s", one, two, s.tell(changed)), nil
}

// ferryTail is the ferry lever: an aircraft flies empty to an airport. f,
// when it is a flight, is the leg that the aircraft is positioned for.
func (s *Sim) ferryTail(code, tail, to string, f *world.Flight, inMinutes int) (string, error) {
	pos := s.minute()
	tl, ok := s.tailNow(code, tail, pos)
	if !ok {
		return "", fmt.Errorf("%s has no aircraft %s today", code, tail)
	}
	// An aircraft in the air is ferried from where it lands, when it has
	// turned there.
	if tl.At == to {
		return "", fmt.Errorf("%s is at %s already", tail, to)
	}
	fe := dayplan.Ferry{Carrier: code, Aircraft: tail, From: tl.At, To: to, Dep: pos + max(inMinutes, dayplan.FerryNotice), Block: s.ferryBlock(tl.At, to)}
	if f != nil {
		fe.Before = dayplan.Key(*f)
	}
	got, changed := s.fate.AddFerry(s.Manifest, fe, pos)
	if got.Failed != "" {
		return "", fmt.Errorf("the ferry does not fly: %s", got.Failed)
	}
	crew := "the crew that is with it"
	if got.Reserve {
		crew = "a reserve crew"
	}
	return fmt.Sprintf("%s flies %s-%s empty as %s%s with %s: off %s, in %s. %s", tail, got.From, got.To, code, got.Number, crew, hhmm(got.Out), hhmm(got.In), s.tell(changed)), nil
}

// ride is a flight that a reserve crew can take from a crew base to a
// station.
type ride struct {
	base string
	on   world.Flight
	in   int
}

// rides are the carrier's flights from its crew bases to a station that a
// reserve can still report for, the first to land first.
func (s *Sim) rides(code, station, only string, pos int) []ride {
	bases := []string{s.carriers[code].Hub}
	if s.Workforce != nil {
		if r := s.Workforce.Roster(code); r != nil {
			bases = r.Bases
		}
	}
	isBase := map[string]bool{}
	for _, b := range bases {
		if b != station && (only == "" || b == only) {
			isBase[b] = true
		}
	}
	var out []ride
	for _, g := range s.Flights[code] {
		if !isBase[g.From] || g.To != station {
			continue
		}
		fate := s.fate.Of(g)
		// The reserve reports an hour before the flight that it rides.
		if fate.Cancelled || g.DepMin+fate.DepDelay < pos+int(dayplan.ReportLead/time.Minute) {
			continue
		}
		out = append(out, ride{base: g.From, on: g, in: g.ArrMin + fate.ArrDelay})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].in != out[j].in {
			return out[i].in < out[j].in
		}
		return dayplan.Key(out[i].on) < dayplan.Key(out[j].on)
	})
	return out
}

// positionCrew is the position lever: a reserve crew from a crew base
// rides a flight to the station of a leg that has no crew.
func (s *Sim) positionCrew(f world.Flight, base string) (string, error) {
	pos := s.minute()
	fate := s.fate.Of(f)
	if !fate.ForCrew() {
		return "", fmt.Errorf("%s is not cancelled for crew", flightName(f))
	}
	if s.heard(f) {
		return "", fmt.Errorf("too late: the cancellation of %s has been announced", flightName(f))
	}
	list := s.rides(f.Carrier, f.From, strings.ToUpper(base), pos)
	if len(list) == 0 {
		return "", fmt.Errorf("no flight of %s goes from a crew base to %s in time", f.Carrier, f.From)
	}
	why := ""
	for _, r := range list[:min(3, len(list))] {
		got, changed := s.fate.Position(s.Manifest, f, r.base, r.on, pos)
		if got.Used {
			now := s.fate.Of(f)
			// The flight itself is said once, and then the legs after it.
			var after []world.Flight
			for _, g := range changed {
				if dayplan.Key(g) != dayplan.Key(f) {
					after = append(after, g)
				}
			}
			res := fmt.Sprintf("a reserve crew from %s rides %s, in at %s. %s leaves %s (+%d)", r.base, flightName(r.on), hhmm(got.Arrives),
				flightName(f), hhmm(f.DepMin+now.DepDelay), now.DepDelay)
			if len(after) > 0 {
				res += ". " + s.tell(after)
			}
			return res, nil
		}
		why = got.Failed
	}
	return "", fmt.Errorf("no crew could be positioned for %s: %s", flightName(f), why)
}

// actRecovery is the levers swap, ferry and position. done says the kind
// was one of them.
func (w seatWorld) actRecovery(code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	if a.Kind != "swap" && a.Kind != "ferry" && a.Kind != "position" {
		return "", false, nil
	}
	if s.fate == nil {
		return "", true, fmt.Errorf("the day has no plan")
	}
	// A lever names an aircraft by its tail, or by a flight that it is to
	// fly.
	aircraft := func(tail, flight, board string) (string, *world.Flight, error) {
		if tail = strings.ToUpper(strings.TrimSpace(tail)); tail != "" {
			return tail, nil, nil
		}
		f, ok := w.findFlight(code, flight, board)
		if !ok {
			return "", nil, fmt.Errorf("no departure %s from %s today", flight, board)
		}
		return s.fate.Aircraft(f), &f, nil
	}
	switch a.Kind {
	case "swap":
		one, _, err := aircraft(a.Tail, a.Flight, a.Board)
		if err != nil {
			return "", true, err
		}
		// The other aircraft: a tail, or a flight when the carrier has one
		// of that number.
		two := strings.ToUpper(strings.TrimSpace(a.With))
		if g, ok := w.findFlight(code, a.With, a.WithBoard); ok {
			two = s.fate.Aircraft(g)
		}
		if two == "" {
			return "", true, fmt.Errorf("a swap needs the other aircraft: with, a tail or a flight")
		}
		res, err := s.swapTails(code, one, two)
		return res, true, err
	case "ferry":
		tail, f, err := aircraft(a.Tail, a.Flight, a.Board)
		if err != nil {
			return "", true, err
		}
		to := strings.ToUpper(a.To)
		if f != nil {
			to = f.From
		}
		if to == "" {
			return "", true, fmt.Errorf("a ferry needs the flight that it is for, or a tail and the airport to")
		}
		res, err := s.ferryTail(code, tail, to, f, a.Minutes)
		return res, true, err
	}
	f, ok := w.findFlight(code, a.Flight, a.Board)
	if !ok {
		return "", true, fmt.Errorf("no departure %s from %s today", a.Flight, a.Board)
	}
	res, err := s.positionCrew(f, a.From)
	return res, true, err
}

// spare is an aircraft that could take a leg in a swap: one of the leg's
// type that is at the leg's airport, or lands there in time to turn.
type spare struct {
	tail string
	note string
	idle bool
	next int
}

// spares are the aircraft that a swap could give a leg, the ones with no
// more legs today first, then the one whose next leg leaves last.
func (s *Sim) spares(f world.Flight, pos int) []spare {
	mine := s.fate.Aircraft(f)
	var typ string
	fleet := s.fate.Fleet(s.Manifest, f.Carrier, pos)
	for _, t := range fleet {
		if t.Tail == mine {
			typ = t.Type
		}
	}
	var out []spare
	for _, t := range fleet {
		if t.Tail == mine || t.Type != typ || t.At != f.From {
			continue
		}
		if t.Airborne && t.Since+dayplan.MinTurnMin > f.DepMin {
			continue
		}
		sp := spare{tail: t.Tail, idle: len(t.Next) == 0, note: "at " + t.At + ", no more legs today"}
		if t.Airborne {
			sp.note = "lands at " + t.At + " at " + hhmm(t.Since)
		}
		if !sp.idle {
			sp.next = t.Next[0].DepMin
			if t.Next[0].From != f.From {
				// It is here by accident of the day and its own next leg
				// leaves from another airport: not a spare.
				continue
			}
			sp.note = fmt.Sprintf("at %s, its next leg %s leaves at %s", t.At, flightName(t.Next[0]), hhmm(sp.next))
		}
		out = append(out, sp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].idle != out[j].idle {
			return out[i].idle
		}
		if out[i].next != out[j].next {
			return out[i].next > out[j].next
		}
		return out[i].tail < out[j].tail
	})
	return out
}

// askAircraft asks the operations seat what to do about legs that have no
// aircraft: the first of them is f. The default is to let them be
// cancelled, which is what the plan has. While the question is open the
// cancellations are not announced.
func (s *Sim) askAircraft(ctx context.Context, f world.Flight) {
	if s.Airline == nil || s.fate == nil {
		return
	}
	key := dayplan.Key(f)
	if _, asked := s.askedAircraft.LoadOrStore(key, true); asked {
		return
	}
	fate := s.fate.Of(f)
	if !fate.NoAircraft() || s.heard(f) {
		return
	}
	pos := s.minute()
	tail := s.fate.Aircraft(f)
	tl, _ := s.tailNow(f.Carrier, tail, pos)
	held := []string{key}
	var names []string
	for _, g := range tl.Stranded {
		held = append(held, dayplan.Key(g))
		names = append(names, flightName(g)+" "+hhmm(g.DepMin))
	}
	for _, k := range held {
		s.deciding.Store(k, true)
	}
	defer func() {
		for _, k := range held {
			s.deciding.Delete(k)
		}
	}()
	if len(names) == 0 {
		names = []string{flightName(f) + " " + hhmm(f.DepMin)}
	}
	block := s.ferryBlock(tl.At, f.From)
	opts := []airline.Option{{Key: "recover", Label: "let the desk recover the line"}, {Key: "cancel", Label: "cancel them"}}
	detail := fmt.Sprintf("%s is at %s. These legs have no aircraft: %s. Recover: the desk tries a ferry, a swap with an aircraft at the station, and a swap with a ferry. It positions a reserve crew for a leg that has an aircraft and no crew, and keeps the way that leaves the fewest flights cancelled. It cancels the legs when no way helps.", tail, tl.At, strings.Join(names, ", "))
	if tl.At != "" && tl.At != f.From {
		// The label has the time in the air and not the time of arrival:
		// the ferry leaves when its crew is at the aircraft, and the plan
		// works that out when the ferry is asked for.
		opts = append(opts, airline.Option{Key: "ferry", Label: fmt.Sprintf("ferry %s %s-%s, %d minutes in the air", tail, tl.At, f.From, block), Cost: s.ferryCost(f.Carrier, tail, tl.At, f.From, block)})
		detail += fmt.Sprintf(" Ferry: %s flies empty to %s with the crew that is with it, when that crew is at the aircraft, and %s waits for it.", tail, f.From, flightName(f))
	}
	for _, sp := range s.spares(f, pos)[:min(2, len(s.spares(f, pos)))] {
		opts = append(opts, airline.Option{Key: "swap " + sp.tail, Label: fmt.Sprintf("swap with %s (%s)", sp.tail, sp.note)})
		detail += fmt.Sprintf(" Swap with %s: it takes these legs and %s takes its legs. The crews stay with their legs.", sp.tail, tail)
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s has no aircraft: %s is at %s", flightName(f), tail, tl.At),
		Detail: detail, Options: opts, Default: "recover"})
	var res string
	var err error
	switch {
	case choice == "recover":
		res = s.deskRecovers(f)
	case choice == "ferry":
		res, err = s.ferryTail(f.Carrier, tail, f.From, &f, 0)
	case strings.HasPrefix(choice, "swap "):
		res, err = s.swapTails(f.Carrier, tail, strings.TrimPrefix(choice, "swap "))
	default:
		return
	}
	if err != nil {
		res = "not done: " + err.Error()
	}
	s.Airline.Emit(f.Carrier, "action", res, nil)
}

// deskRecovers is what the operations desk does about a leg with no
// aircraft when nobody answers for it: the plan tries the ways that a
// seat has and keeps the best (dayplan.Recover). It says what was done.
// No ferry flies to or from an airport that is closed, and a leg at a
// closed airport is left alone.
func (s *Sim) deskRecovers(f world.Flight) string {
	if s.isClosed(f.From, f.To) {
		return fmt.Sprintf("the desk leaves %s: its airport is closed", flightName(f))
	}
	pos := s.minute()
	var tails []string
	for _, sp := range s.spares(f, pos) {
		if len(tails) < 4 {
			tails = append(tails, sp.tail)
		}
	}
	isBase := map[string]bool{s.carriers[f.Carrier].Hub: true}
	if s.Workforce != nil {
		if r := s.Workforce.Roster(f.Carrier); r != nil {
			isBase = map[string]bool{}
			for _, b := range r.Bases {
				isBase[b] = true
			}
		}
	}
	rec, changed := s.fate.Recover(s.Manifest, f, pos, dayplan.RecoverOptions{
		Spares: tails,
		Block: func(from, to string) int {
			if s.closedAt(from) || s.closedAt(to) {
				return 0
			}
			return s.ferryBlock(from, to)
		},
		// The plan asks for rides with its lock held, so this answer is
		// from the schedule alone: the plan itself passes over a ride that
		// is cancelled, and counts a ride's delay. An answer that read the
		// day's fates waited for the plan's lock, which its caller held,
		// and the world stopped.
		Rides: func(station string) []dayplan.Ride {
			var out []dayplan.Ride
			for _, g := range s.Flights[f.Carrier] {
				if isBase[g.From] && g.From != station && g.To == station && g.DepMin >= pos+int(dayplan.ReportLead/time.Minute) {
					out = append(out, dayplan.Ride{Base: g.From, On: g})
				}
			}
			sort.Slice(out, func(i, j int) bool {
				if out[i].On.ArrMin != out[j].On.ArrMin {
					return out[i].On.ArrMin < out[j].On.ArrMin
				}
				return dayplan.Key(out[i].On) < dayplan.Key(out[j].On)
			})
			return out[:min(3, len(out))]
		},
	})
	if len(rec.Steps) == 0 {
		return fmt.Sprintf("the desk found no way to give %s an aircraft: the legs stay cancelled", flightName(f))
	}
	return fmt.Sprintf("the desk recovered the line of %s: %s. %d flights cancelled where %d were. %s", flightName(f), strings.Join(rec.Steps, ", "), rec.Cancelled, rec.WasCancelled, s.tell(changed))
}

// askStranded asks about each aircraft that a change left legs without.
func (s *Sim) askStranded(ctx context.Context, changed []world.Flight) {
	first := map[string]world.Flight{}
	for _, g := range changed {
		if !s.fate.Of(g).NoAircraft() {
			continue
		}
		a := g.Carrier + "/" + s.fate.Aircraft(g)
		if cur, ok := first[a]; !ok || g.DepMin < cur.DepMin {
			first[a] = g
		}
	}
	for _, g := range first {
		go s.askAircraft(ctx, g)
	}
}

// ferryFlight is a ferry as a flight, for what it costs and what it says.
func (s *Sim) ferryFlight(fe dayplan.Ferry) world.Flight {
	f := world.Flight{Carrier: fe.Carrier, Number: fe.Number, From: fe.From, To: fe.To, DepMin: fe.Out, ArrMin: fe.In, BlockMin: fe.In - fe.Out, Tail: fe.Aircraft}
	for _, g := range s.Flights[fe.Carrier] {
		if g.Tail == fe.Aircraft {
			f.Equipment, f.Seats = g.Equipment, g.Seats
			break
		}
	}
	if a, ok := s.airports[fe.From]; ok {
		if b, ok := s.airports[fe.To]; ok {
			f.KM = int(kmBetween(a.Lat, a.Lon, b.Lat, b.Lon))
		}
	}
	return f
}

// ferryCost is what a ferry costs, in cents: the fuel, the maintenance,
// the airports and the airspace of a flight with nobody on it.
func (s *Sim) ferryCost(code, tail, from, to string, block int) int64 {
	if s.econ == nil {
		return int64(block) * (costPerBlockMinBase + costPerBlockMinCrew)
	}
	fc := s.econ.flightCost(s.ferryFlight(dayplan.Ferry{Carrier: code, Aircraft: tail, From: from, To: to, Out: 0, In: block}), 0)
	return fc.total()
}

// flyFerries sends what the day's ferries owe the minutes from prev to
// cur: a movement message when one leaves, and one when it lands. A ferry
// carries nobody: it has no name list, no check-in and no load.
func (s *Sim) flyFerries(ctx context.Context, t *host.Tenant, code string, day time.Time, prev, cur int) {
	for _, fe := range s.fate.Ferries(code) {
		if fe.Failed != "" || fe.Out <= 0 {
			continue
		}
		var m *mvt.Message
		switch {
		case fe.Out > prev && fe.Out <= cur:
			m = ferryMovement(fe, day, true)
		case fe.In > prev && fe.In <= cur:
			m = ferryMovement(fe, day, false)
		default:
			continue
		}
		if err := t.SendOps(ctx, m); err != nil {
			s.log.Debug("ferry movement not sent", "flight", code+fe.Number, "err", err)
		}
	}
}

// ferryMovement is the movement message of a ferry: its departure, with
// the times off the blocks and off the ground, the time it is expected and
// nobody on board, or its arrival, with the times on the ground and on the
// blocks. The form is the one of every movement message that the world
// sends (jetway's pkg/mvt).
func ferryMovement(fe dayplan.Ferry, day time.Time, leaving bool) *mvt.Message {
	at := func(min int) string { return day.Add(time.Duration(min) * time.Minute).Format("1504") }
	m := &mvt.Message{Kind: mvt.KindMVT, Flight: fe.Carrier + fe.Number, Day: fmt.Sprintf("%02d", day.Day()), Registration: fe.Aircraft, SI: "FERRY FLIGHT NO PASSENGERS"}
	if leaving {
		m.Station = fe.From
		m.AD = &mvt.TimePair{First: at(fe.Out), Second: at(fe.Out + 12)}
		m.EA = &mvt.ETA{Time: at(fe.In), Airport: fe.To}
		m.Pax = []int{0}
		return m
	}
	m.Station = fe.To
	m.AA = &mvt.TimePair{First: at(fe.In - 8), Second: at(fe.In)}
	m.FLD = fmt.Sprintf("%02d", day.Day())
	return m
}

// tailSignal is one aircraft on the operations centre's list: where it
// is, and the legs that it cannot reach.
type tailSignal struct {
	Tail     string   `json:"tail"`
	Type     string   `json:"type"`
	At       string   `json:"at"`
	Since    string   `json:"since,omitempty"`
	Airborne bool     `json:"airborne,omitempty"`
	Next     []string `json:"next,omitempty"`
	Stranded []string `json:"stranded,omitempty"`
	// Free says it has no more legs today: a swap can give it another
	// aircraft's.
	Free bool `json:"free,omitempty"`
}

// aircraftView is a carrier's aircraft for the page and the agents.
type aircraftView struct {
	Carrier string `json:"carrier"`
	Clock   string `json:"clock"`
	// OutOfPlace are the aircraft with legs that they cannot reach, and
	// Stranded counts those legs.
	OutOfPlace []tailSignal    `json:"out_of_place"`
	Stranded   int             `json:"stranded"`
	Ferries    []dayplan.Ferry `json:"ferries"`
	Fleet      []tailSignal    `json:"fleet,omitempty"`
}

func (s *Sim) tailSignals(code string, pos int) (all, out []tailSignal, stranded int) {
	legs := func(list []world.Flight) []string {
		var names []string
		for _, g := range list {
			names = append(names, flightName(g)+" "+hhmm(g.DepMin))
		}
		return names
	}
	for _, t := range s.fate.Fleet(s.Manifest, code, pos) {
		sig := tailSignal{Tail: t.Tail, Type: t.Type, At: t.At, Airborne: t.Airborne, Next: legs(t.Next), Stranded: legs(t.Stranded), Free: len(t.Next) == 0 && len(t.Stranded) == 0}
		if t.Since >= 0 {
			sig.Since = hhmm(t.Since)
		}
		all = append(all, sig)
		if len(t.Stranded) > 0 {
			out = append(out, sig)
			stranded += len(t.Stranded)
		}
	}
	return all, out, stranded
}

// Aircraft implements airline.Operations: where each aircraft of a
// carrier is, what it is still to fly, and the legs that it cannot reach.
func (w seatWorld) Aircraft(code string) (any, bool) {
	s := w.s
	if _, ok := s.Tenants[code]; !ok || s.fate == nil {
		return nil, false
	}
	pos := s.minute()
	v := aircraftView{Carrier: code, Clock: hhmm(pos), Ferries: s.fate.Ferries(code)}
	v.Fleet, v.OutOfPlace, v.Stranded = s.tailSignals(code, pos)
	if v.Ferries == nil {
		v.Ferries = []dayplan.Ferry{}
	}
	if v.OutOfPlace == nil {
		v.OutOfPlace = []tailSignal{}
	}
	return v, true
}
