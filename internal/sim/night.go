package sim

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/mvt"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// An airport's night rule closes it to a flight that the day pushes into
// its hours. The plan has the operations desk's own rule for such a
// flight: it is held at its gate until the airport opens when that is no
// more than 3 hours away, and cancelled when it is more. A flight in the
// air goes to the nearest airport that is open. The desk tells the
// carrier of each such flight once, and a seat that runs operations is
// asked: hold, cancel, or fly to the nearest open airport when it is the
// landing that the rule stops. See internal/dayplan/surface.go.

// nightDesk tells each carrier of the flights that a night rule stops,
// and asks the seats.
func (s *Sim) nightDesk(ctx context.Context) {
	var nights []world.Flight
	for _, p := range s.livePlans() {
		for _, f := range p.Nights() {
			// A flight is in each plan, and its carrier reads 1 of them.
			if s.flightPlan(f) == p.Plan {
				nights = append(nights, f)
			}
		}
	}
	for _, f := range nights {
		if _, told := s.nightTold.LoadOrStore(dayplan.Key(f), true); told {
			continue
		}
		if s.Tenants[f.Carrier] == nil || s.External(f.Carrier) {
			continue
		}
		go s.askNight(ctx, f)
	}
}

// nightText is what a night rule does to a flight, in words, and the
// choice that it is: "" for a flight that no rule stops.
func nightText(f world.Flight, fate dayplan.Flight) (text, choice string) {
	switch {
	case fate.Divert != "" && fate.DivertWhy != "":
		// A destination that takes no landing, and no night rule
		// (dispatch.go).
		return alternateText(f, fate), dayplan.CurfewDivert
	case fate.Divert != "":
		return fmt.Sprintf("lands at %s: %s is closed for the night when it comes", fate.Divert, fate.CurfewAt), dayplan.CurfewDivert
	case fate.Curfew > 0 && !fate.Cancelled:
		return fmt.Sprintf("is held %d minutes at its gate and leaves at %s: %s is closed for the night", fate.Curfew, hhmm(f.DepMin+fate.DepDelay), fate.CurfewAt), dayplan.CurfewHold
	case fate.ForCurfew():
		return "is cancelled: " + fate.Reason, dayplan.CurfewCancel
	}
	return "", ""
}

// readyAt is the minute at which a flight would be ready to leave its
// gate with no hold of a night rule: its time without that hold, the
// tower's hold and its de-icing.
func readyAt(f world.Flight, fate dayplan.Flight) int {
	return f.DepMin + fate.DepDelay - fate.Curfew - fate.Hold - fate.DeIce
}

// askNight tells a carrier what the desk does with a flight that a night
// rule stops, and asks the seat that runs operations. The answer goes to
// the plan, and the airports are worked again with it.
func (s *Sim) askNight(ctx context.Context, f world.Flight) {
	if s.Airline == nil {
		return
	}
	fate := s.fateOf(f)
	text, def := nightText(f, fate)
	if text == "" {
		return
	}
	s.Airline.Emit(f.Carrier, "incident", flightName(f)+" "+text, map[string]any{"flight": f.Carrier + f.Number, "board": f.From, "delay": fate.DepDelay, "cancelled": fate.Cancelled})
	if fate.Left || fate.CurfewChoice != "" || fate.DivertWhy != "" {
		// In the air, or the seat has chosen. A flight that goes to its
		// alternate for a closure or for weather is in the air too, and its
		// crew decided by its fuel (dispatch.go).
		return
	}
	key := dayplan.Key(f)
	s.deciding.Store(key, true)
	defer s.deciding.Delete(key)
	at := fate.CurfewAt
	if at == "" {
		at = f.From
		if strings.Contains(fate.Reason, " at "+f.To+":") {
			at = f.To
		}
	}
	rule, _ := airport.CurfewOf(at)
	opts := []airline.Option{
		{Key: dayplan.CurfewHold, Label: "hold the flight at its gate until " + at + " opens"},
		{Key: dayplan.CurfewCancel, Label: "cancel the flight"},
	}
	detail := fmt.Sprintf("The day has pushed %s into the hours of the night rule of %s (%s). Hold: the flight leaves when the airport opens. Its passengers wait, the legs of its aircraft after it leave later, and its crew can pass a limit. Cancel: the passengers are moved to other flights, and the aircraft stays where it is.", flightName(f), at, rule.Rule)
	if at == f.To {
		opts = append(opts, airline.Option{Key: dayplan.CurfewDivert, Label: "fly at the flight's time and land at the nearest airport that is open"})
		detail += " Fly: the flight lands at another airport. Its passengers go to their own airport by road when it is within 150 km, or are flown on when it opens, and the scorecard has the cost of each passenger. The aircraft and the crew are at the other airport for their next legs."
	}
	// The question closes when the flight would be ready to leave.
	ask, done := s.untilMinute(ctx, f.Carrier, readyAt(f, fate))
	defer done()
	choice := s.Airline.Ask(ask, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s %s", flightName(f), text),
		Detail:  detail,
		Options: opts, Default: def})
	if choice == def {
		return
	}
	s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.CurfewChoice = choice })
	s.flightPlan(f).Surface(s.Manifest, s.minuteOf(f.Carrier))
	if now, _ := nightText(f, s.fateOf(f)); now != "" {
		s.Airline.Emit(f.Carrier, "incident", flightName(f)+" "+now+", as the seat chose", nil)
	}
}

// divert is the landing of a flight at another airport than its own: a
// diversion message to the network, and the flight's passengers let go.
// said says the carrier sent the message when the flight left its hold.
func (s *Sim) divert(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg, to string, said bool) {
	if !said {
		s.diversion(ctx, t, f, day, reg, to, time.Now().UTC().Add(15*time.Minute))
	}
	t.Forget(ctx, f, day)
}

// diversion sends the diversion message of a flight to the network: the
// airport that it lands at, and the time at which it is there.
func (s *Sim) diversion(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reg, to string, eta time.Time) {
	m := &mvt.Message{
		Kind: mvt.KindDIV, Flight: f.Carrier + strings.TrimLeft(f.Number, "0"),
		Day: fmt.Sprintf("%02d", day.Day()), Registration: reg, Station: f.To,
		EA: &mvt.ETA{Time: eta.Format("1504"), Airport: to},
		SI: "DIVERSION " + diversionReason(s.fateOf(f).DivertWhy) + " " + f.To,
	}
	if err := t.SendOps(ctx, m); err != nil {
		s.log.Debug("diversion not sent", "flight", f.Carrier+f.Number, "err", err)
	}
}
