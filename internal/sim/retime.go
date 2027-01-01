package sim

// The retime lever: a seat gives a flight a time.
//
// The lever asks 3 things in order. The machine of the flight says
// whether a flight in its state can be retimed. The day's plan says
// whether the flight can leave at the time asked, and works the line with
// it (dayplan.Retime). The carrier's systems then tell each party the
// time that the flight now has (host.TellTime, laws.Notice). The answer
// has that time. A lever that changed nothing gives the refusal.
//
// Until 31 December 2026 the lever took the larger of the flight's delay
// and the minutes asked, so it made a delay longer and never shorter. It
// told distribution the minutes asked 1 time in a day, and not the time
// that the plan then had. It answered "retimed" in each case.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// heldWords says what holds a flight later than a time that was asked
// for.
func (s *Sim) heldWords(f world.Flight, held *dayplan.HeldError) string {
	switch held.By {
	case dayplan.HeldPast:
		return fmt.Sprintf("it is %s now", hhmm(s.minuteOf(f.Carrier)))
	case dayplan.HeldSchedule:
		return fmt.Sprintf("its schedule has it at %s, and a flight does not leave before its schedule", hhmm(f.DepMin))
	case dayplan.HeldAircraft:
		return fmt.Sprintf("its aircraft %s is not ready before then", s.reg(f))
	case dayplan.HeldCrew:
		return "its crew is not there before then"
	case dayplan.HeldSlot:
		return "its slot is later"
	case dayplan.HeldRecord:
		return "the record of the day has it later, and no flight leaves before the record has it"
	case dayplan.HeldDay:
		return "the day's plan has it later for another cause"
	}
	return held.By + " holds it"
}

// retime is the retime lever: the flight leaves minutes after its
// schedule. It returns the answer in words and the moves that were made.
func (s *Sim) retime(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, minutes int) (string, []laws.Made, error) {
	was, err := s.askFlight(f, laws.FlightRetime)
	if err != nil {
		return "", nil, err
	}
	if !s.planned() {
		return "", nil, fmt.Errorf("the day has no plan")
	}
	pos := s.minuteOf(f.Carrier)
	before := s.fateOf(f)
	changed, err := s.flightPlan(f).Retime(s.Manifest, f, minutes, pos)
	var held *dayplan.HeldError
	var not *dayplan.NotFlownError
	var late *dayplan.TooLateError
	switch {
	case errors.As(err, &late):
		return "", nil, s.refuseFlight(f, laws.FlightRetime, fmt.Sprintf("it cannot leave %d minutes after its schedule: a flight of a day leaves less than 24 hours after its schedule. The latest that it can leave is %s on the next day, with %d minutes. A flight that does not fly today is cancelled",
			minutes, hhmm(late.Latest), dayplan.LatestDelay))
	case errors.As(err, &held):
		return "", nil, s.refuseFlight(f, laws.FlightRetime, fmt.Sprintf("it cannot leave at %s, %d minutes after its schedule: %s. The soonest that it can leave is %s, with %d minutes",
			hhmm(held.Asked), minutes, s.heldWords(f, held), hhmm(held.Soonest), held.Soonest-f.DepMin))
	case errors.As(err, &not):
		return "", nil, s.refuseFlight(f, laws.FlightRetime, fmt.Sprintf("with %d minutes of its own the plan does not fly it: %s", minutes, not.Reason))
	case errors.Is(err, dayplan.ErrLeft):
		return "", nil, laws.FlightDay.Refuse(flightSubject(f), laws.FlightOff, laws.FlightRetime, "")
	case errors.Is(err, dayplan.ErrCancelled) && was == laws.FlightUncovered:
		// The plan holds a cancellation that it does not take back by
		// itself: somebody made it, or the record of the day has it.
		return "", nil, s.refuseFlight(f, laws.FlightRetime, fmt.Sprintf("the day's plan holds it cancelled (%s), and a retime does not take that back", before.Reason))
	case errors.Is(err, dayplan.ErrCancelled):
		return "", nil, laws.FlightDay.Refuse(flightSubject(f), laws.FlightCancelled, laws.FlightRetime, "")
	case err != nil:
		return "", nil, err
	}
	now := s.fateOf(f)
	leaves, lands := f.DepMin+now.DepDelay, f.ArrMin+max(now.ArrDelay, 0)
	// Each party hears the time that the flight now has.
	told, terr := t.TellTime(ctx, f, day, now.DepDelay, now.ArrDelay)
	var same *laws.Refusal
	switch {
	case errors.As(terr, &same) && len(changed) == 0:
		return "", nil, s.refuseFlight(f, laws.FlightRetime, fmt.Sprintf("it leaves at %s (+%d) already, and each party holds that time", hhmm(leaves), now.DepDelay))
	case terr != nil && !errors.As(terr, &same):
		return "", nil, fmt.Errorf("%s leaves at %s (+%d) in the day's plan, and the parties were not told: %w", flightName(f), hhmm(leaves), now.DepDelay, terr)
	}
	what := fmt.Sprintf("it leaves at %s (+%d) and lands at %s (+%d)", hhmm(leaves), now.DepDelay, hhmm(lands), max(now.ArrDelay, 0))
	moves := append([]laws.Made{madeFlight(f, was, laws.FlightRetime, what)}, told.Moves...)
	airline.Made(ctx, moves...)
	res := fmt.Sprintf("retimed: %s leaves at %s (+%d) and lands at %s (+%d)", flightName(f), hhmm(leaves), now.DepDelay, hhmm(lands), max(now.ArrDelay, 0))
	if top := now.DepDelay - minutes; top > 0 {
		res += fmt.Sprintf(". Its own time is %s, and the airports add %d minutes", hhmm(f.DepMin+minutes), top)
	}
	if before.Cancelled {
		res += ". The plan expected to cancel it, and it now flies"
	}
	if len(told.Moves) > 0 {
		res += fmt.Sprintf(". ASM TIM to distribution, the airport told, and %d notices to %d passengers of our own book", told.Notices, told.Passengers)
	} else {
		res += ". Each party held that time already"
	}
	if s.Airline != nil {
		s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s retimed: it leaves %s (+%d)", flightName(f), hhmm(leaves), now.DepDelay),
			map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "delay": now.DepDelay, "cancelled": false})
	}
	// The other legs of the line: the ones that are now later or sooner.
	var others []world.Flight
	for _, g := range changed {
		if dayplan.Key(g) != dayplan.Key(f) {
			others = append(others, g)
		}
	}
	if len(others) > 0 {
		res += ". " + s.tell(others)
		s.askStranded(context.WithoutCancel(ctx), others)
	}
	return res, moves, nil
}
