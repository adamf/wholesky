package sim

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/rm"

	"github.com/adamf/wholesky/internal/laws"
)

// The world's side of the audit (internal/airline/audit.go).
//
// The seats' registry writes a record of each change that a holder makes.
// The world gives the audit its clock and its file, says what a lever's
// policy is before and after the lever, and writes a record when the
// autopilot uses a lever that sets a policy of a carrier for the days to
// come: a fare that a pricing desk files, a service that a carrier orders
// in answer to a rival, the policy that an operations centre takes for
// forecast weather, and an answer to a union. The autopilot's choices for
// each flight are not in the audit: the announcement of a delay, a slot, a
// wait for passengers, the recovery of a line. The tape has those.

// DefaultKeepDays is how many closed days a world keeps for the audit's
// reader and for the export, with the day that it flies, when its
// options say no other number.
const DefaultKeepDays = 2

// keepDays is the closed days that this world keeps.
func (s *Sim) keepDays() int {
	if s.keep < 0 {
		return 0
	}
	if s.keep == 0 {
		return DefaultKeepDays
	}
	return s.keep
}

// initAudit gives the seats' registry its audit. With a state file the
// records are kept in a file beside it, and a world that starts again
// goes on from the last record.
func (s *Sim) initAudit(opts Options) {
	s.keep = opts.KeepDays
	a := airline.NewAudit()
	a.KeepDays = s.keepDays()
	a.Clock = func() (int64, int) {
		if s.clock == nil {
			return s.utcDay(), 0
		}
		return s.utcDay(), int(s.utcPos(time.Now()))
	}
	s.Airline.Audit = a
	if opts.StateFile == "" {
		return
	}
	if err := a.Open(opts.StateFile + ".audit"); err != nil {
		s.log.Warn("the audit's file was not opened; the audit is kept in memory", "path", opts.StateFile+".audit", "err", err)
		return
	}
	if check := a.Check(); !check.OK {
		s.log.Warn("the audit's file does not hold together: the chain of its records breaks", "path", a.Path(), "line", check.Line, "seq", check.Seq, "why", check.Why)
	}
}

// auditAutopilot records a lever that the autopilot used for a carrier.
func (s *Sim) auditAutopilot(carrier, dept, lever string, detail any, before, after, result string) {
	if s.Airline != nil {
		s.Airline.AuditAutopilot(carrier, dept, lever, detail, before, after, result)
	}
}

// fareWords is a carrier's fare level in a market, or over all its
// markets, as the audit says it.
func (s *Sim) fareWords(code, from, to string) string {
	if from != "" && to != "" {
		return fmt.Sprintf("%s-%s ×%.2f over the filing", strings.ToUpper(from), strings.ToUpper(to), s.tariff.EffectiveMultiplier(code, from, to))
	}
	return fmt.Sprintf("×%.2f over the filing", s.tariff.Multiplier(code))
}

// Policy implements airline.Policies: what the policy that a lever sets
// is now. The seats' server asks before and after a lever, and the audit
// keeps the 2. A lever on a flight has the flight's state. ok is false
// for a lever with no value that the world can say in a line.
func (w seatWorld) Policy(carrier string, a airline.Action) (string, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	t := s.Tenants[code]
	switch a.Kind {
	case "fares":
		if s.tariff == nil {
			return "", false
		}
		return s.fareWords(code, a.From, a.To), true
	case "fuelfares":
		return s.fuelPolicyText(code), true
	case "strategy":
		scope, words, err := w.cabinScope(code, a)
		if err != nil {
			return "", false
		}
		return words + ": " + s.planOf(code).Of(scope).String(), true
	case "upgrades":
		return s.upgradesOf(code).String(), true
	case "oversold":
		name := rm.OversoldUpThenDown
		if p := s.planOf(code); p != nil {
			name, _ = rm.OversoldPolicy(p.Oversold)
		}
		return name, true
	case "plan":
		return planWords(s.planOf(code)), true
	case "brand":
		if s.tariff == nil {
			return "", false
		}
		return s.ladderFor(code).String(), true
	case "awards":
		if !s.loyal.Load() {
			return "", false
		}
		return fmt.Sprintf("%d in 100 seats of each main cabin", s.awardsOf(s.planOf(code), code)), true
	case "forecaster":
		name := rm.MethodName(0)
		if p := s.planOf(code); p != nil && p.Forecaster != "" {
			name = p.Forecaster
		}
		return name, true
	case "tell":
		if t == nil {
			return "", false
		}
		return t.TellPolicy(), true
	case "noshow":
		if t == nil {
			return "", false
		}
		return t.NoShowPolicy(), true
	case "defects":
		if !s.planned() {
			return "", false
		}
		pol := s.dayPlan(code).MxPolicyOf(code)
		return "fix " + pol.Fix + ", order " + pol.Order, true
	case "deice":
		if !s.planned() {
			return "", false
		}
		return s.deicePolicy(code), true
	case "recovery":
		return s.recoveryPolicyOf(code).String(), true
	case "reaccommodate":
		if a.Flight == "" {
			if t == nil {
				return "", false
			}
			return t.ReaccomPolicy(), true
		}
	case "channel":
		b, err := json.Marshal(s.policyOf(code))
		return string(b), err == nil
	case "extrafuel", "tanker":
		return s.dispatchPolicyText(code, a.Kind), true
	case "hedge":
		if s.econ == nil {
			return "", false
		}
		return fmt.Sprintf("%.0f %% of the fuel hedged", 100*s.econ.hedgedShare(code)), true
	}
	if a.Flight == "" || !s.planned() {
		return "", false
	}
	f, ok := w.findFlight(code, a.Flight, a.Board)
	if !ok {
		return "", false
	}
	fate := s.fateOf(f)
	pos := w.at(code)
	// The state of the flight is the machine's (laws.FlightDay), read by
	// the 1 reader that the levers ask. Until 31 December 2026 this was
	// the word of the flights' list, which has a flight that the plan
	// expects to cancel as scheduled: the answer of a cancel then had
	// "scheduled" here and "uncovered" in its move.
	status := string(s.flightState(f, int(pos)))
	if status == string(laws.FlightCancelled) {
		// A cancelled flight has no time at which it leaves.
		return flightName(f) + " cancelled", true
	}
	return fmt.Sprintf("%s %s, leaves %s", flightName(f), status, hhmm(f.DepMin+fate.DepDelay)), true
}

// nodeURLOf is where a carrier's own node answers, as its seat said.
func (s *Sim) nodeURLOf(code string) string {
	s.externalMu.RLock()
	defer s.externalMu.RUnlock()
	return s.nodeURL[code]
}

// hedgedShare is the share of a carrier's fuel that its hedges cover
// after today, as the hedge lever counts it: a new hedge begins tomorrow.
func (e *economy) hedgedShare(code string) float64 {
	day := int(e.utcDay())
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.burn[code] <= 0 {
		return 0
	}
	var gallons float64
	for _, h := range e.hedges[code] {
		if h.To > day {
			gallons += h.Gallons
		}
	}
	return gallons / e.burn[code]
}
