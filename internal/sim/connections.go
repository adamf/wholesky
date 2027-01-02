package sim

// A departure that waits for its connecting passengers. When an inbound
// flight lands late, the passengers who connect off it miss their next
// flight unless that flight waits. The operations desk decides for each
// departure, 75 minutes before it: leave at the time the day has, and
// pay what those passengers are owed, or wait some minutes and carry
// them. This file is that decision: the choices and what each costs, the
// question to the operations seat, and the wait itself, which is a retime
// of the flight that the rest of its ground timetable follows.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The world's numbers for a wait.
const (
	// waitBefore is the minutes before the scheduled departure at which
	// the desk decides. A wait must be in the day's plan before the
	// counter's last wave, 46 minutes before the departure. That wave
	// accepts the passengers that the flight waits for, and the counter
	// gives the seats of absent passengers away when it closes a minute
	// later. A seat that is asked needs time before that. At 60 minutes
	// of the world to 1 minute, a question at 75 minutes is open for 25
	// seconds. The decision is no earlier because the times of the
	// inbound flights must be known. The carrier knows each flight's
	// delay 2 hours before that flight leaves. By this time an inbound
	// flight has left when its time in the air and its scheduled
	// connection are together 75 minutes longer than its delay, and a
	// flight that has left lands at the time the day gave it.
	waitBefore = 75
	// waitBound is the longest wait, in minutes. The scorecard counts a
	// departure as late from 16 minutes of delay, and the bound lets the
	// desk pay for 5 such minutes where the missed connections cost more.
	// A longer delay is a retime that a seat makes with the lever.
	waitBound = 20
	// lastCounterWave and doorCloses are the minutes before departure of
	// the counter's last wave and of the door in groundEvents.
	lastCounterWave = 46
	doorCloses      = 10
)

// flightWait is one departure that waits today.
type flightWait struct {
	carrier string
	// minutes is how long the departure waits, and saved the passengers
	// who make it because it does.
	minutes, saved int
	// from is the last minute that the day's loop had flown when it first
	// saw the wait. The ground events of the flight after that minute come
	// later by the wait. The events up to it have run.
	from atomic.Int64
}

// unseen is flightWait.from before the day's loop has seen the wait.
const unseen = math.MinInt64

// groundLater is the minutes by which one ground event of a departure
// comes later than the timetable has it, because the departure waits for
// connecting passengers. at is the event's minute by the timetable, and
// prev is the last minute that the day's loop has flown.
func (s *Sim) groundLater(f world.Flight, at, prev int) int {
	v, ok := s.waits.Load(dayplan.Key(f))
	if !ok {
		return 0
	}
	fw := v.(*flightWait)
	fw.from.CompareAndSwap(unseen, int64(prev))
	if int64(at) <= fw.from.Load() {
		return 0
	}
	return fw.minutes
}

// waitsToday is a carrier's departures that waited for connecting
// passengers today, the minutes that they waited, and the passengers who
// made their flights because of it.
func (s *Sim) waitsToday(code string) (departures, minutes, saved int) {
	s.waits.Range(func(_, v any) bool {
		if fw := v.(*flightWait); fw.carrier == code {
			departures++
			minutes += fw.minutes
			saved += fw.saved
		}
		return true
	})
	return departures, minutes, saved
}

// waitChoice is one thing the desk can do about a departure's late
// connections: wait Minutes, or leave at the time the day has when
// Minutes is 0.
type waitChoice struct {
	Minutes int
	// Saved is the passengers who make the flight because it waits, and
	// Left the passengers who miss it all the same.
	Saved, Left int
	// Delay is what the scorecard charges for the wait, Missed what it
	// charges for the passengers left, and Made what the late arrivals owe
	// the passengers that the wait brings, in cents (Sim.owedMade).
	Delay, Missed, Made int64
}

// Cost is what the choice costs the carrier, in cents.
func (c waitChoice) Cost() int64 { return c.Delay + c.Missed + c.Made }

func (c waitChoice) key() string {
	if c.Minutes == 0 {
		return "go"
	}
	return fmt.Sprintf("wait %d", c.Minutes)
}

// waitChoices is the choices for a departure: no wait, and each wait
// that is the least for some party, the shortest first. A wait between
// two of these delays the flight more and brings nobody more.
func (s *Sim) waitChoices(f world.Flight, late []host.LateConnection) []waitChoice {
	minutes := []int{0}
	seen := map[int]bool{0: true}
	for _, lc := range late {
		if !seen[lc.Wait] {
			seen[lc.Wait] = true
			minutes = append(minutes, lc.Wait)
		}
	}
	sort.Ints(minutes)
	out := make([]waitChoice, 0, len(minutes))
	for _, m := range minutes {
		c := waitChoice{Minutes: m, Delay: s.waitCost(f, m)}
		var left []host.Missed
		for _, lc := range late {
			if lc.Wait == 0 || lc.Wait > m {
				c.Left += lc.Pax
				left = append(left, host.Missed{Flight: f, Inbound: lc.Inbound, Pax: lc.Pax, Late: lc.Late, Room: lc.Room + m})
			} else {
				c.Saved += lc.Pax
				// A passenger whom the wait brings made the connection, and
				// the scorecard then has what the late arrival owes for it.
				o := s.owedMade(host.Missed{Flight: f, Inbound: lc.Inbound, Pax: lc.Pax, Late: lc.Late, Room: lc.Room + m})
				c.Made += int64(lc.Pax) * (o.Compensation + o.Care)
			}
		}
		c.Missed = s.misconnectCost(left)
		out = append(out, c)
	}
	return out
}

// better says the desk takes choice a before choice b: the one that
// costs less, then the one that leaves fewer passengers, then the
// shorter wait. A wait that costs nothing is taken for the passengers it
// brings, and a wait that brings nobody more is not.
func better(a, b waitChoice) bool {
	if a.Cost() != b.Cost() {
		return a.Cost() < b.Cost()
	}
	if a.Left != b.Left {
		return a.Left < b.Left
	}
	return a.Minutes < b.Minutes
}

// bestWait is the choice that the autopilot takes.
func bestWait(choices []waitChoice) waitChoice {
	best := choices[0]
	for _, c := range choices[1:] {
		if better(c, best) {
			best = c
		}
	}
	return best
}

// delayCharge is what the scorecard charges a flight that leaves with a
// fate's delay: the minutes past 15, the ground staff kept on where the
// world keeps rosters, and what the law owes the passengers of a long
// delay. It follows the lines of scoreAt.
func (s *Sim) delayCharge(f world.Flight, fate dayplan.Flight) int64 {
	if fate.DepDelay <= 15 {
		return 0
	}
	cents := int64(fate.DepDelay-15) * costPerDelayMin
	roster := s.Workforce != nil && s.Workforce.Roster(f.Carrier) != nil
	if !roster && fate.ArrDelay < 120 {
		return cents
	}
	booked, seats := seatWorld{s}.booked(f)
	booked = min(booked, seats)
	if roster {
		cents += s.Workforce.GroundCost(f.Carrier, seats, fate.DepDelay, false, booked)
	}
	if fate.ArrDelay >= 120 {
		owed := s.owed(f, fate, false)
		cents += int64(booked) * (owed.Compensation + owed.Care)
	}
	return cents
}

// later is a fate with more minutes of delay.
func later(fate dayplan.Flight, minutes int) dayplan.Flight {
	fate.DepDelay += minutes
	fate.ArrDelay += minutes
	return fate
}

// waitCost is what the scorecard charges for a wait of some minutes: the
// delay of the departure, and the delay of each later leg of its aircraft
// that the wait reaches. A later leg leaves later by the minutes that its
// time on the ground cannot take up. The time on the ground that a leg
// needs is the plan's least turn, or the schedule's own turn when that is
// shorter. This is the desk's estimate. The plan works the legs out when
// the wait is made.
func (s *Sim) waitCost(f world.Flight, minutes int) int64 {
	if minutes <= 0 {
		return 0
	}
	fate := s.fateOf(f)
	cents := s.delayCharge(f, later(fate, minutes)) - s.delayCharge(f, fate)
	prev, prevFate, add := f, fate, minutes
	for _, g := range s.legsAfter(f) {
		gf := s.fateOf(g)
		if gf.Cancelled {
			continue
		}
		turn := dayplan.MinTurnMin
		if s.flightPlan(f).MinTurn != nil {
			turn = s.flightPlan(f).MinTurn(g)
		}
		turn = min(turn, max(g.DepMin-prev.ArrMin, 0))
		room := max(g.DepMin+gf.DepDelay-(prev.ArrMin+prevFate.ArrDelay)-turn, 0)
		if add = add - room; add <= 0 {
			break
		}
		cents += s.delayCharge(g, later(gf, add)) - s.delayCharge(g, gf)
		prev, prevFate = g, gf
	}
	return cents
}

// legsAfter is the legs that a flight's aircraft is to fly after it
// today, in order.
func (s *Sim) legsAfter(f world.Flight) []world.Flight {
	tail := s.flightPlan(f).Aircraft(f)
	if tail == "" {
		return nil
	}
	var out []world.Flight
	for _, g := range s.flying(f.Carrier) {
		if g.DepMin > f.DepMin && s.flightPlan(g).Aircraft(g) == tail {
			out = append(out, g)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].DepMin < out[j].DepMin })
	return out
}

// waitLimit is the longest wait that the desk may give a departure, in
// minutes. The door closes by midnight, because the day's loop does not
// carry a ground event into the next day. A departure in the last 10
// minutes of the day waits less than the bound. A departure in the first
// 75 minutes of the day does not wait. Its decision would come on the
// evening before, under the plan of a day that ends before it leaves. A
// flight that holds a slot does not wait. It leaves at the slot's time,
// and a wait would lose the slot.
func waitLimit(f world.Flight, fate dayplan.Flight) int { return waitLimitIn(0, f, fate) }

// waitLimitIn is waitLimit for a flight of a carrier whose operating day
// begins at a minute of the UTC day: the first 75 minutes and the last 10
// are of that day.
func waitLimitIn(begins int, f world.Flight, fate dayplan.Flight) int {
	if f.DepMin < begins+waitBefore || fate.Cancelled || fate.CTOT > 0 {
		return 0
	}
	return min(waitBound, begins+dayMinutes+doorCloses-f.DepMin)
}

// waitForConnections is the ground event 75 minutes before a departure:
// the desk reads the parties that miss the flight because their inbound
// flights are late, decides whether the flight waits for them, and makes
// the wait. The autopilot takes the choice that costs least. A seat that
// runs operations control is asked, with the autopilot's choice as the
// default.
func (s *Sim) waitForConnections(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time) error {
	if !s.planned() {
		return nil
	}
	fate := s.fateOf(f)
	bound := waitLimitIn(s.dayBegins(f.Carrier), f, fate)
	if bound <= 0 {
		return nil
	}
	// The desk decides once for a departure.
	if _, done := s.waits.Load(dayplan.Key(f)); done {
		return nil
	}
	late, err := t.LateConnections(f, day, bound)
	if err != nil || len(late) == 0 {
		return err
	}
	choices := s.waitChoices(f, late)
	if len(choices) < 2 {
		// No wait within the bound brings a passenger.
		return nil
	}
	do := func(ctx context.Context, c waitChoice) (string, error) {
		return s.applyWait(ctx, t, f, day, fate.DepDelay+c.Minutes, c.Saved)
	}
	pick, done := s.askWaitThen(ctx, f, fate, late, choices, do)
	if done || pick.Minutes == 0 {
		// A seat chose, and has the outcome of its choice in the answer to
		// the decision: the wait with its moves, or the refusal.
		return nil
	}
	res, err := do(ctx, pick)
	if err != nil {
		res = fmt.Sprintf("%s does not wait: %v", flightName(f), err)
	}
	if s.Airline != nil {
		s.Airline.Emit(f.Carrier, "action", res, map[string]any{"flight": f.Carrier + f.Number, "board": f.From})
	}
	return nil
}

// askWait puts the choices to the operations seat and returns the one
// taken. It offers no wait, the wait that is first by the autopilot's
// rule, and the wait that brings the most passengers. The question closes 2 minutes
// before the counter's last wave when the seat has not answered, and the
// default then stands: a wait must be made before that wave.
func (s *Sim) askWait(ctx context.Context, f world.Flight, fate dayplan.Flight, late []host.LateConnection, choices []waitChoice) waitChoice {
	pick, _ := s.askWaitThen(ctx, f, fate, late, choices, nil)
	return pick
}

// askWaitThen is askWait, and carries a seat's choice out. do makes the
// wait of a choice. A seat's choice is carried out here, with
// Registry.AskThen, and done is then true: the seat hears what the wait
// did, or why the flight does not wait. The autopilot's choice is given
// back for the caller to carry out.
func (s *Sim) askWaitThen(ctx context.Context, f world.Flight, fate dayplan.Flight, late []host.LateConnection, choices []waitChoice, do func(context.Context, waitChoice) (string, error)) (pick waitChoice, done bool) {
	pick = bestWait(choices)
	if s.Airline == nil || !s.Airline.Manual(f.Carrier, "ops") {
		return pick, false
	}
	offered := []waitChoice{choices[0], bestWait(choices[1:])}
	if most := choices[len(choices)-1]; most.Minutes != offered[1].Minutes {
		offered = append(offered, most)
	}
	leaves := f.DepMin + fate.DepDelay
	total := choices[0].Left
	opts := []airline.Option{{Key: "go", Label: fmt.Sprintf("leave at %s: %d passengers miss the flight", hhmm(leaves), total), Cost: choices[0].Cost()}}
	for _, c := range offered[1:] {
		opts = append(opts, airline.Option{Key: c.key(), Cost: c.Cost(),
			Label: fmt.Sprintf("wait %d minutes, until %s: %d of the %d make the flight", c.Minutes, hhmm(leaves+c.Minutes), c.Saved, total)})
	}
	// The passengers by the flight that brings them, the most first.
	type group struct {
		in   world.Flight
		late int
		pax  int
	}
	by := map[string]*group{}
	var groups []*group
	for _, lc := range late {
		g := by[dayplan.Key(lc.Inbound)]
		if g == nil {
			g = &group{in: lc.Inbound, late: lc.Late}
			by[dayplan.Key(lc.Inbound)] = g
			groups = append(groups, g)
		}
		g.pax += lc.Pax
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].pax > groups[j].pax })
	var from []string
	for _, g := range groups[:min(3, len(groups))] {
		from = append(from, fmt.Sprintf("%d off %s%s from %s, which lands at %s, %d minutes late", g.pax, g.in.Carrier, strings.TrimLeft(g.in.Number, "0"), g.in.From, hhmm(g.in.ArrMin+g.late), max(g.late, 0)))
	}
	if len(groups) > 3 {
		from = append(from, fmt.Sprintf("the others off %d more flights", len(groups)-3))
	}
	next := fmt.Sprintf("%s has no later flight to %s today, and they travel tomorrow.", f.Carrier, f.To)
	if wait, overnight := s.nextFlight(f); !overnight {
		next = fmt.Sprintf("The next %s flight to %s leaves at %s.", f.Carrier, f.To, hhmm(f.DepMin+wait))
	}
	detail := fmt.Sprintf("The flight leaves at %s as the day stands. %d passengers who connect miss it: %s. %s Wait: the flight leaves later, the passengers learn of it at the gate, the counter and the door follow the new time, and the later legs of the aircraft leave later where the turn has no room. Distribution is told when the flight is then 46 minutes late or more. Leave: the passengers miss the flight, and the carrier owes them what the law gives for the wait until its next flight. Each cost is what the scorecard charges for the delay and for the passengers who miss the flight.",
		hhmm(leaves), total, strings.Join(from, "; "), next)
	closes := f.DepMin - lastCounterWave - 2
	ctx, closed := s.untilMinute(ctx, f.Carrier, closes)
	defer closed()
	// The question closes by the world's clock. The seat is shown that
	// time, where the clock runs: at 60 times real time it is 27 seconds
	// away, and the seat's own window would say 45.
	var deadline time.Time
	if warp := s.clock.Warp(); warp > 0 {
		deadline = time.Now().Add(time.Duration(float64(closes-s.minuteOf(f.Carrier)) / float64(warp) * float64(time.Minute)))
	}
	picked := choices[0]
	s.Airline.AskThen(ctx, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From, //nolint:errcheck
		Deadline: deadline,
		Title:    fmt.Sprintf("%s: %d connecting passengers miss it", flightName(f), total),
		Detail:   detail,
		Options:  opts, Default: pick.key(),
		// The size is the delay of the flight with the longest wait on
		// offer, in minutes, as a delay announcement's size is its delay.
		Size: fate.DepDelay + offered[len(offered)-1].Minutes},
		func(ctx context.Context, key string) (string, error) {
			for _, c := range offered {
				if c.key() == key {
					picked = c
				}
			}
			if picked.Minutes == 0 || do == nil {
				return "", nil
			}
			// The question's context ends when the question closes, and
			// the wait is made after that.
			return do(context.WithoutCancel(ctx), picked)
		})
	return picked, true
}

// untilMinute is a context that ends when the world's clock reaches a
// minute of a carrier's operating day.
func (s *Sim) untilMinute(ctx context.Context, code string, minute int) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if s.minuteOf(code) >= minute {
					cancel()
					return
				}
			}
		}
	}()
	return ctx, cancel
}

// applyWait makes a departure wait for its connecting passengers, as the
// retime lever does. The day's plan has the new time, the plan works the
// aircraft's later legs again, and distribution hears the new times.
// delay is the flight's whole delay with the wait, in minutes.
func (s *Sim) applyWait(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, delay, saved int) (string, error) {
	minutes, err := s.planWait(f, delay, saved)
	if err != nil {
		return "", err
	}
	fate := s.fateOf(f)
	airline.Made(ctx, madeFlight(f, laws.FlightScheduled, laws.FlightWait, fmt.Sprintf("it waits %d minutes for %d connecting passengers and leaves at %s (+%d)", minutes, saved, hhmm(f.DepMin+fate.DepDelay), fate.DepDelay)))
	// A wait is a delay of minutes, and the passengers learn of it at the
	// gate. Distribution is told, as of any delay, when the flight is then
	// 46 minutes late or more: a schedule message for each wait moved the
	// sold segments of 177 flights a day for 8 minutes each. A flight whose
	// delay was announced before has its new time told to each party that
	// holds the old one: until 31 December 2026 distribution kept the time
	// of the first announcement.
	told := "the passengers learn of it at the gate"
	_, before, _, _ := t.DayNotes(f, day)
	if fate.DepDelay >= announceFrom || before != "" {
		// A party that was told a time of the flight hears each time
		// after it (laws.Notice).
		// A wait of some minutes on a time that was told is told when the
		// flight is then a change of status from that time
		// (laws.StatusChange).
		told = "ASM TIM to distribution"
		tl, err := t.TellChanged(ctx, f, day, fate.DepDelay, fate.ArrDelay)
		var same *laws.Refusal
		switch {
		case errors.As(err, &same):
			told = "each party keeps the time that it was told, which is less than 30 minutes from this one"
		case err != nil:
			s.log.Debug("wait not announced", "flight", f.Carrier+f.Number, "err", err)
		}
		airline.Made(ctx, tl.Moves...)
	}
	return fmt.Sprintf("%s waits %d minutes for %d connecting passengers and leaves at %s: %s, and the counter and the door follow", flightName(f), minutes, saved, hhmm(f.DepMin+fate.DepDelay), told), nil
}

// planWait puts a wait in the day's plan and returns its minutes. The
// flight leaves and lands later, and that delay is the flight's own, so
// it stands when the plan works the line again. The ground events of the
// flight that are still to come then follow the wait (groundLater). A
// wait is made before the counter's last wave, or not at all. After that
// wave the counter gives the seats away.
func (s *Sim) planWait(f world.Flight, delay, saved int) (int, error) {
	if pos := s.minuteOf(f.Carrier); pos >= f.DepMin-lastCounterWave {
		return 0, fmt.Errorf("the counter has taken its last passengers")
	}
	// The machine of the flight is asked, and then the day's plan: a wait
	// is its minutes on the time that the flight has, and what follows
	// down the line is those minutes at the most (dayplan.Wait).
	if _, err := s.askFlight(f, laws.FlightWait); err != nil {
		return 0, err
	}
	was := s.fateOf(f).DepDelay
	if delay <= was {
		return 0, fmt.Errorf("the day has it leaving at %s with no wait", hhmm(f.DepMin+was))
	}
	changed, err := s.flightPlan(f).Wait(s.Manifest, f, delay-was, s.minuteOf(f.Carrier))
	if err != nil {
		return 0, err
	}
	now := s.fateOf(f).DepDelay
	fw := &flightWait{carrier: f.Carrier, minutes: now - was, saved: saved}
	fw.from.Store(unseen)
	s.waits.Store(dayplan.Key(f), fw)
	// The later legs that the wait reaches.
	var others []world.Flight
	for _, g := range changed {
		if dayplan.Key(g) != dayplan.Key(f) {
			others = append(others, g)
		}
	}
	if len(others) > 0 {
		s.tell(others)
	}
	return now - was, nil
}
