package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The revenue management desk.
//
// Each carrier's revenue management runs by itself: a forecast from the
// flight's own booking record, a ladder of class limits from the
// forecast, a limit over the seats from the record of who came. A seat
// used to see none of it and could close 1 class on 1 flight. The desk
// shows a seat what the optimiser knows and gives it the levers an
// analyst has:
//
//   - a hold on a class's limit or on a cabin's limit, for 1 departure;
//   - a strategy that leans on the optimiser for a flight, a market or
//     the whole carrier, and stands until it is changed;
//   - the forecaster the carrier reads its records with;
//   - a trial: the next days' booking windows sold twice from the same
//     seeds, under the strategy in force and under another, before the
//     other is set. Each arm may first sell some days that it learns
//     from, in its own copy of the carrier's records.
//
// Nearly every seat of a day is sold in its booking window, which the
// fill sells at midnight. So a strategy acts mostly on the next day, and
// the trial is how its effect is seen without waiting for it.

type revDesk struct {
	mu    sync.RWMutex
	plans map[string]*rm.Plan
	// legs is each leg's destination, by carrier, flight number without
	// zeros, and boarding point.
	legs map[string]string
	// window is what each flight's booking window did when the day was
	// last filled, by the key of legs.
	window map[string]fill.Result
	// trials allows one trial for a carrier at a time.
	trials sync.Map
	// prices is each carrier's network prices from the day's fill.
	prices map[string]*rm.Prices
	// work is the most booking windows of a flight that each arm of a
	// trial that learns may sell: TrialWork.
	work int
}

// TrialLearnDays is the most days that each arm of a trial may learn
// from. A forecast remembers 26 departures, and after 30 new ones 9
// parts in 10 of a record's weight are new.
const TrialLearnDays = 30

// TrialWork bounds a trial that learns: the carrier's flights, times
// the days that each arm learns from and the days that are measured
// together. Each of those days sells every booking window of the
// carrier again under each arm. A learning day also adds the windows to
// the arm's records and runs the network programme from them.
//
// Measured on the recorded US day with a carrier sold alone and the 2
// arms side by side, a learning day is 0.75 ms for a flight of a
// carrier of 2,330 flights and 0.80 ms for one of 4,222, and a day that
// is measured is 0.6 ms. In a world of 2 carriers that flies its day, a
// learning day of a carrier of 2,194 flights took 0.85 ms for a flight,
// and a trial of 18 learning days and 7 measured days took 47 seconds.
// 70,000 flights' windows are then about a minute. The server gives a
// trial 90 seconds.
const TrialWork = 70000

// learnFits is the most days that each arm of a trial may learn from,
// for a carrier of so many flights and a trial that measures so many
// days.
func learnFits(flights, days, work int) int {
	if flights <= 0 {
		return TrialLearnDays
	}
	return min(TrialLearnDays, max(work/flights-days, 0))
}

func legName(carrier, number, board string) string {
	return carrier + "/" + strings.TrimLeft(number, "0") + "/" + board
}

// initRevDesk indexes the legs. It is called once the flights are known.
func (s *Sim) initRevDesk() {
	d := &s.rev
	d.mu.Lock()
	defer d.mu.Unlock()
	d.plans, d.legs, d.window, d.prices = map[string]*rm.Plan{}, map[string]string{}, map[string]fill.Result{}, map[string]*rm.Prices{}
	d.work = TrialWork
	for code, fs := range s.timetables() {
		for _, f := range fs {
			d.legs[legName(code, f.Number, f.From)] = f.To
		}
	}
}

// strategyFor is the strategy a flight is sold under.
func (s *Sim) strategyFor(f world.Flight) rm.Strategy {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[f.Carrier].For(f.Number, f.From, f.To)
}

// strategyOfLeg is strategyFor for a leg named as the inventory names it.
func (s *Sim) strategyOfLeg(carrier, number, board string) rm.Strategy {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	p := s.rev.plans[carrier]
	if p == nil {
		return rm.Strategy{}
	}
	return p.For(number, board, s.rev.legs[legName(carrier, number, board)])
}

// cabinStrategyFor is the strategy that a cabin of a flight is sold
// under.
func (s *Sim) cabinStrategyFor(f world.Flight, cabin string) rm.Strategy {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[f.Carrier].ForCabin(f.Number, f.From, f.To, cabin)
}

// cabinStrategyOfLeg is cabinStrategyFor for a leg named as the
// inventory names it.
func (s *Sim) cabinStrategyOfLeg(carrier, number, board, cabin string) rm.Strategy {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	p := s.rev.plans[carrier]
	if p == nil {
		return rm.Strategy{}
	}
	return p.ForCabin(number, board, s.rev.legs[legName(carrier, number, board)], cabin)
}

// oversoldOf is what a carrier's airport does with a passenger whose
// cabin has no seat.
func (s *Sim) oversoldOf(carrier string) (up, down bool) {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[carrier].OversoldMoves()
}

// upgradesOf is a carrier's offer of a seat in the next cabin in front.
func (s *Sim) upgradesOf(carrier string) rm.Upgrades {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[carrier].UpgradesOf()
}

// cabinPolicyOf is a carrier's policies for the cabins at its airports.
func (s *Sim) cabinPolicyOf(carrier string) host.CabinPolicy {
	up, down := s.oversoldOf(carrier)
	return host.CabinPolicy{Up: up, Down: down, Upgrades: s.upgradesOf(carrier)}
}

// planOf is a copy of a carrier's plan.
func (s *Sim) planOf(carrier string) *rm.Plan {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[carrier].Clone()
}

// windowed keeps what a flight's booking window did, for the desk.
func (s *Sim) windowed(f world.Flight, r fill.Result) {
	s.rev.mu.Lock()
	s.rev.window[legName(f.Carrier, f.Number, f.From)] = r
	s.rev.mu.Unlock()
}

// revScope reads the scope an action names: a flight, a market or all the
// carrier's flights.
func (w seatWorld) revScope(code string, a airline.Action) (scope, words string, err error) {
	switch {
	case a.Flight != "":
		f, ok := w.findFlight(code, a.Flight, a.Board)
		if !ok {
			return "", "", fmt.Errorf("no departure %s from %s today", a.Flight, a.Board)
		}
		return rm.FlightKey(f.Number, f.From), f.Carrier + strings.TrimLeft(f.Number, "0") + " from " + f.From, nil
	case a.From != "" || a.To != "":
		if a.From == "" || a.To == "" {
			return "", "", fmt.Errorf("a market has 2 ends: from and to")
		}
		key := rm.MarketKey(a.From, a.To)
		found := false
		for _, f := range w.s.timetable(code) {
			if rm.MarketKey(f.From, f.To) == key {
				found = true
				break
			}
		}
		if !found {
			return "", "", fmt.Errorf("%s flies nothing between %s and %s", code, strings.ToUpper(a.From), strings.ToUpper(a.To))
		}
		return key, "the market " + key, nil
	}
	return "", "every flight", nil
}

// cabinScope is revScope with the cabin that the action's class names:
// a strategy for 1 cabin of the scope.
func (w seatWorld) cabinScope(code string, a airline.Action) (scope, words string, err error) {
	scope, words, err = w.revScope(code, a)
	cab := strings.ToUpper(strings.TrimSpace(a.Class))
	if err != nil || cab == "" {
		return scope, words, err
	}
	known := false
	for _, c := range cabins.Order() {
		known = known || c == cab
	}
	if !known {
		return "", "", fmt.Errorf("no cabin %q: a cabin is F, C, W or Y", a.Class)
	}
	return rm.CabinScope(scope, cab), words + ", " + cabins.Name(cab), nil
}

// actRevenue is the revenue management levers. done is false for a kind
// that is not one of them.
func (w seatWorld) actRevenue(ctx context.Context, code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	t := s.Tenants[code]
	day := s.dateOf(code)
	switch a.Kind {
	case "upgrades":
		if err := clearOrNone("upgrades", a.Status); err != nil {
			return "", true, err
		}
		offer := s.upgradesOf(code)
		if strings.EqualFold(a.Status, "clear") {
			s.rev.mu.Lock()
			if s.rev.plans[code] != nil {
				s.rev.plans[code].Upgrades = nil
			}
			s.rev.mu.Unlock()
			s.strategyChanged(code)
			return "the offer of a seat in front is the default again: " + s.upgradesOf(code).String(), true, nil
		}
		if a.Price == nil && a.Before == nil && a.CheckIn == nil && a.Keep == nil && a.First == "" {
			return "", true, fmt.Errorf("the upgrades lever sets price, before, check_in, keep or first, or status clear. The offer is now: %s", offer)
		}
		if a.Price != nil {
			offer.Price = *a.Price
		}
		if a.Before != nil {
			offer.Days = *a.Before
		}
		if a.CheckIn != nil {
			offer.CheckIn = *a.CheckIn
		}
		if a.Keep != nil {
			offer.Keep = *a.Keep
		}
		if a.First != "" {
			offer.First = strings.ToLower(strings.TrimSpace(a.First))
		}
		if err := offer.Check(); err != nil {
			return "", true, err
		}
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Upgrades = &offer
		s.rev.mu.Unlock()
		s.strategyChanged(code)
		return fmt.Sprintf("the offer of a seat in front is now: %s. The airports follow it now, and each booking window from the next midnight", offer), true, nil
	case "oversold":
		name := a.Status
		if strings.EqualFold(name, "clear") {
			name = rm.OversoldUpThenDown
		}
		policy, ok := rm.OversoldPolicy(name)
		if !ok || strings.TrimSpace(a.Status) == "" {
			up, down := s.oversoldOf(code)
			return "", true, fmt.Errorf("the oversold lever takes status: %q, %q, %q or clear. A passenger is now moved up: %v, and down: %v",
				rm.OversoldUpThenDown, rm.OversoldUp, rm.OversoldStay, up, down)
		}
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Oversold = policy
		if policy == rm.OversoldUpThenDown {
			s.rev.plans[code].Oversold = ""
		}
		s.rev.mu.Unlock()
		s.strategyChanged(code)
		return fmt.Sprintf("a passenger whose cabin has no seat: %s. The airports follow it now", policy), true, nil
	case "strategy":
		if err := clearOrNone("strategy", a.Status); err != nil {
			return "", true, err
		}
		scope, words, err := w.cabinScope(code, a)
		if err != nil {
			return "", true, err
		}
		if strings.EqualFold(a.Status, "clear") {
			s.rev.mu.Lock()
			had := s.rev.plans[code] != nil && s.rev.plans[code].Clear(scope)
			s.rev.mu.Unlock()
			if !had {
				return "", true, fmt.Errorf("%s has no strategy of its own to clear", words)
			}
			s.strategyChanged(code)
			return "the strategy for " + words + " is cleared", true, nil
		}
		st := rm.Strategy{Protect: a.Protect, Overbook: a.Overbook, Floor: a.Floor, Overflow: a.Overflow}
		if st.Floor != nil {
			up := strings.ToUpper(strings.TrimSpace(*st.Floor))
			st.Floor = &up
		}
		if st.Empty() {
			return "", true, fmt.Errorf("a strategy sets protect, overbook, floor or overflow")
		}
		if _, cab := rm.ScopeCabin(scope); st.Overflow != nil && cab != "" && cab != cabins.Main {
			return "", true, fmt.Errorf("overflow is of the main cabin: it sells main cabin seats on the empty seats in front")
		}
		if err := st.Check(tariff.Ladder()); err != nil {
			return "", true, err
		}
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Set(scope, st)
		s.rev.mu.Unlock()
		s.strategyChanged(code)
		return fmt.Sprintf("%s: %s. %s", words, st, strategyWhen(st)), true, nil
	case "plan":
		if strings.EqualFold(a.Status, "clear") {
			s.rev.mu.RLock()
			had := !planEmpty(s.rev.plans[code])
			s.rev.mu.RUnlock()
			if !had {
				return "", true, fmt.Errorf("%s has no plan to clear", code)
			}
			s.setPlan(code, nil)
			return "the plan is cleared: every flight is sold as its record sets, and the network programme prices the legs", true, nil
		}
		if a.Plan == nil {
			return "", true, fmt.Errorf("the plan lever needs a plan, or status clear")
		}
		raw, err := json.Marshal(a.Plan)
		if err != nil {
			return "", true, err
		}
		p, err := w.readPlan(code, raw)
		if err != nil {
			return "", true, err
		}
		if planEmpty(p) {
			return "", true, fmt.Errorf("the plan sets nothing; status clear takes a plan away")
		}
		s.setPlan(code, p)
		return fmt.Sprintf("the plan is %s. It stands in place of the plan before it. The day's selling follows it now, and each booking window from the next midnight", planWords(p)), true, nil
	case "brand":
		if s.tariff == nil {
			return "", true, fmt.Errorf("this world files no fares")
		}
		if err := clearOrNone("brand", a.Status); err != nil {
			return "", true, err
		}
		if strings.EqualFold(a.Status, "clear") {
			s.rev.mu.Lock()
			had := s.rev.plans[code] != nil && s.rev.plans[code].Brands != nil
			if had {
				s.rev.plans[code].Brands = nil
			}
			s.rev.mu.Unlock()
			if !had {
				return "", true, fmt.Errorf("%s sells by the default ladder of its kind already", code)
			}
			s.fileLadder(code)
			s.strategyChanged(code)
			return "the ladder is the default of the carrier's kind again: " + s.ladderFor(code).String(), true, nil
		}
		cabin := strings.ToUpper(strings.TrimSpace(a.Class))
		if cabin == "" {
			cabin = "Y"
		}
		ladder, err := stepped(s.ladderOf(s.planOf(code), code), cabin, a.Unit, a.Step)
		if err != nil {
			return "", true, err
		}
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Brands = &ladder
		s.rev.mu.Unlock()
		s.fileLadder(code)
		s.strategyChanged(code)
		return fmt.Sprintf("the ladder is now %s. A brand's fare is the fare of the class as filed plus its step. The day's own sales follow it now, and each booking window from the next midnight", ladder), true, nil
	case "awards":
		if !s.loyal.Load() {
			return "", true, fmt.Errorf("this world's carriers run no frequent flyer programme (start it with -loyalty)")
		}
		var set *int
		switch status := strings.ToLower(strings.TrimSpace(a.Status)); {
		case status == "clear":
		case status == "closed":
			none := 0
			set = &none
		case status != "":
			return "", true, fmt.Errorf("the awards lever takes count, the per cent of each main cabin that is open to awards, from 1 to %d; or status closed for no award seat; or status clear for the default of %d", loyalty.AwardSeatsMost, loyalty.AwardSeats)
		case a.Count < 1:
			return "", true, fmt.Errorf("the awards lever needs count, the per cent of each main cabin that is open to awards, from 1 to %d; or status closed for no award seat; or status clear for the default of %d", loyalty.AwardSeatsMost, loyalty.AwardSeats)
		default:
			if err := readAwards(a.Count); err != nil {
				return "", true, err
			}
			n := a.Count
			set = &n
		}
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Awards = set
		s.rev.mu.Unlock()
		s.strategyChanged(code)
		return fmt.Sprintf("%d in 100 seats of each main cabin are now open to awards. A member who wants an award and finds no award seat shops for a fare. Your members remember the award seats that they find (found on rm, now %.2f): when they find fewer, the programme brings fewer members and your partners buy fewer miles on the days after. Each booking window follows it from the next midnight", s.awardsOf(s.planOf(code), code), s.foundOf(code)), true, nil
	case "forecaster":
		if s.rm == nil {
			return "", true, fmt.Errorf("this world's carriers keep no record of their flights (start it with -fill)")
		}
		method, ok := rm.MethodByName(a.Policy)
		if !ok {
			return "", true, fmt.Errorf("no forecaster %q: fare adjusted, unconstrained or sales as demand", a.Policy)
		}
		s.rm.SetMethod(code, method)
		s.rev.mu.Lock()
		if s.rev.plans[code] == nil {
			s.rev.plans[code] = &rm.Plan{}
		}
		s.rev.plans[code].Forecaster = rm.MethodName(method)
		s.rev.mu.Unlock()
		s.strategyChanged(code)
		return code + " now reads its flights' records " + rm.MethodName(method), true, nil
	case "authorize", "capacity", "lift", "divider":
	default:
		return "", false, nil
	}
	f, err := w.flightToday(code, a.Flight, a.Board)
	if err != nil {
		return "", true, err
	}
	if pos := w.at(code); pos >= float64(f.DepMin+s.fateOf(f).DepDelay) {
		return "", true, fmt.Errorf("%s has departed", a.Flight)
	}
	name := f.Carrier + strings.TrimLeft(f.Number, "0")
	// Each of the 3 is a move of the cabin (internal/laws/cabin.go): the
	// cabin is asked first, and a flight that is cancelled has no cabin
	// to change.
	on := map[string]laws.Event{"authorize": laws.CabinHoldClass, "capacity": laws.CabinAuthorize, "lift": laws.CabinLift, "divider": laws.CabinDivide}[a.Kind]
	made, err := s.cabinMove(t, f, on, "")
	if err != nil {
		return "", true, err
	}
	switch a.Kind {
	case "divider":
		// The divider parts 2 cabins, and the move is 1 move of each: the
		// cabin in front and the cabin behind have other seats in 1 step
		// (host.MoveDivider). The machine of the cabin refuses the move
		// with the figures of the condition that does not hold.
		was, is, err := t.MoveDivider(ctx, f, day, a.Row)
		if err != nil {
			return "", true, err
		}
		result = fmt.Sprintf("the divider of %s stands behind row %d, and stood behind row %d: cabin %s has %d seats and cabin %s has %d, for the day. The bookings stay: %d in cabin %s and %d in cabin %s",
			name, is.Row, was.Row, is.Front, is.Seats[is.Front], is.Behind, is.Seats[is.Behind], is.Sold[is.Front], is.Front, is.Sold[is.Behind], is.Behind)
		for _, c := range []string{is.Front, is.Behind} {
			m, err := laws.CabinSeats.Make(laws.CabinCount{Flight: f.Carrier + f.Number, Board: f.From, Cabin: c}.Subject(), laws.CabinOnSale, laws.CabinDivide,
				fmt.Sprintf("it has %d seats with the divider behind row %d, and had %d with it behind row %d; %d are sold", is.Seats[c], is.Row, was.Seats[c], was.Row, is.Sold[c]))
			if err != nil {
				return "", true, err
			}
			airline.Made(ctx, m)
		}
		return result, true, nil
	case "authorize":
		if a.Class == "" {
			return "", true, fmt.Errorf("a hold needs a class")
		}
		if a.Count < 0 {
			return "", true, fmt.Errorf("a hold is of 0 bookings or more; the lift lever takes it off")
		}
		if err := t.HoldClass(f, day, a.Class, a.Count); err != nil {
			return "", true, err
		}
		result = fmt.Sprintf("%s and the classes below it may hold %d bookings on %s, until the day ends or the hold is lifted", strings.ToUpper(a.Class), a.Count, name)
	case "capacity":
		if a.Count <= 0 {
			return "", true, fmt.Errorf("a cabin's limit is a number of bookings over 0")
		}
		seats, err := t.HoldCabin(f, day, a.Class, a.Count)
		if err != nil {
			return "", true, err
		}
		cabin := strings.ToUpper(a.Class)
		if cabin == "" {
			cabin = "Y"
		}
		result = fmt.Sprintf("cabin %s of %s may hold %d bookings in its %d seats, until the day ends or the hold is lifted", cabin, name, a.Count, seats)
	default:
		t.LiftHolds(f, day)
		result = name + " is the optimiser's again"
	}
	made.What = result
	airline.Made(ctx, made)
	return result, true, nil
}

// clearOrNone refuses a status of a lever that takes the status clear
// and no other. Until 31 December 2026 the strategy, brand and upgrades
// levers dropped a status that was not clear and set the value.
func clearOrNone(lever, status string) error {
	if s := strings.TrimSpace(status); s != "" && !strings.EqualFold(s, "clear") {
		return fmt.Errorf("the status of the %s lever is clear, or it is not given: %q is neither", lever, status)
	}
	return nil
}

// stepped is a ladder with 1 brand of a cabin at another step, checked.
// It leaves the ladder that it was given as it is.
func stepped(l brand.Ladder, cabin, code string, step *float64) (brand.Ladder, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" || step == nil {
		return nil, fmt.Errorf("the brand lever needs unit, the brand's code, and step, its price over the fare as filed as a share of the lowest regular fare; or status clear")
	}
	out := l.Clone()
	if out == nil {
		out = brand.Ladder{}
	}
	if !out.SetStep(cabin, code, *step) {
		var codes []string
		for _, b := range out[cabin] {
			codes = append(codes, b.Code)
		}
		if len(codes) == 0 {
			return nil, fmt.Errorf("cabin %s has no brands: set a ladder under brands with the plan lever", cabin)
		}
		return nil, fmt.Errorf("cabin %s has no brand %s: it has %s", cabin, code, strings.Join(codes, ", "))
	}
	if err := out.Check(tariff.Ladder()); err != nil {
		return nil, err
	}
	return out, nil
}

// strategyChanged tells the carrier's systems and the state file that a
// plan changed: availability is worked out again on every flight.
func (s *Sim) strategyChanged(code string) {
	// What each cabin still draws today is worked out once and kept: a
	// plan may change the forecast, so it is worked out again.
	s.rmBase.Store(&sync.Map{})
	if t := s.Tenants[code]; t != nil {
		for _, f := range s.flying(code) {
			t.Touch(f.Number, f.From)
		}
	}
	s.saveState()
}

// RevFlight is one departure on the desk's list.
type RevFlight struct {
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	STD    string `json:"std"`
	Status string `json:"status"`
	// Seats, Limit and Booked are of all the cabins together.
	Seats  int `json:"seats"`
	Limit  int `json:"limit"`
	Booked int `json:"booked"`
	// Lowest is the lowest class on sale in the main cabin and BidPrice
	// the price of its next seat, in cents.
	Lowest   string `json:"lowest"`
	BidPrice int64  `json:"bid_price"`
	Revenue  int64  `json:"revenue"`
	// Held says an analyst's hold is on the departure. Strategy is the
	// strategy it is sold under, in words, when one is set.
	Held     bool   `json:"held,omitempty"`
	Strategy string `json:"strategy,omitempty"`
}

// RevMarket is one market on the desk: the carrier's flights between 2
// airports in both directions.
type RevMarket struct {
	Market  string `json:"market"`
	Flights int    `json:"flights"`
	Seats   int    `json:"seats"`
	Booked  int    `json:"booked"`
	Revenue int64  `json:"revenue"`
	// Strategy is the market's own strategy, in words, when it has one.
	Strategy string `json:"strategy,omitempty"`
}

// RevWindow is what a set of booking windows did.
type RevWindow struct {
	Flights int `json:"flights"`
	Seats   int `json:"seats"`
	// Limit is the bookings the cabins were authorised.
	Limit   int   `json:"limit"`
	Booked  int   `json:"booked"`
	Fares   int64 `json:"fares"`
	NoShows int   `json:"no_shows"`
	Boarded int   `json:"boarded"`
	Denied  int   `json:"denied"`
	Spoiled int   `json:"spoiled"`
	// LoadFactor is the passengers who fly over the seats, and Yield the
	// fare for each booking, in cents.
	LoadFactor float64        `json:"load_factor"`
	Yield      float64        `json:"yield"`
	Classes    map[string]int `json:"classes,omitempty"`
	// Cancelled is the seats of the bookings that were cancelled before
	// the day: they are not in Booked. Kept is the fares of those
	// bookings that the carrier did not give back, in cents: it is in
	// Fares.
	Cancelled int   `json:"cancelled"`
	Kept      int64 `json:"kept"`
	// Spilled is the travellers whom the flights' limits turned away, and
	// Recaptured the passengers booked whom another departure of the
	// carrier had turned away: they are in Booked.
	Spilled    int `json:"spilled"`
	Recaptured int `json:"recaptured"`
	// Brands is the bookings by brand, where the carrier sells by brand:
	// the seats booked in each brand and the legs' part of what their
	// passengers paid, in cents. The bookings of a class with no brands
	// are in none.
	Brands map[string]fill.BrandSales `json:"brands,omitempty"`
	// Cabins is what each cabin did: its seats, the bookings it may
	// hold, the passengers booked and the legs' part of their fares in
	// cents, the passengers whom the airport seats in front (up) or
	// behind (down) or denies because the cabin has no seat, and the
	// seats that the carrier sold in it before the day to passengers of
	// the cabin behind, with what they paid in cents.
	Cabins map[string]fill.CabinSales `json:"cabins,omitempty"`
	// Loyalty is what the carrier's frequent flyer programme did, where
	// the world has programmes: the members booked by tier, the miles
	// earned and what they are in the accounts, the seats booked with
	// awards and what their miles are in the accounts.
	Loyalty *loyalty.Sales `json:"loyalty,omitempty"`
}

func (w *RevWindow) add(r fill.Result) {
	if !r.Loyalty.Empty() {
		if w.Loyalty == nil {
			w.Loyalty = &loyalty.Sales{}
		}
		w.Loyalty.Add(r.Loyalty)
	}
	w.Flights++
	w.Seats, w.Limit, w.Booked, w.Fares = w.Seats+r.Seats, w.Limit+r.Limit, w.Booked+r.Booked, w.Fares+r.Fares
	w.NoShows, w.Boarded, w.Denied, w.Spoiled = w.NoShows+r.NoShows, w.Boarded+r.Boarded, w.Denied+r.Denied, w.Spoiled+r.Spoiled
	w.Cancelled, w.Kept, w.Spilled, w.Recaptured = w.Cancelled+r.Cancelled, w.Kept+r.Kept, w.Spilled+r.Spilled, w.Recaptured+r.Recaptured
	if w.Classes == nil {
		w.Classes = map[string]int{}
	}
	for c, n := range r.Classes {
		w.Classes[c] += n
	}
	for code, b := range r.Brands {
		if w.Brands == nil {
			w.Brands = map[string]fill.BrandSales{}
		}
		was := w.Brands[code]
		w.Brands[code] = fill.BrandSales{Seats: was.Seats + b.Seats, Fares: was.Fares + b.Fares}
	}
	for comp, c := range r.Cabins {
		if w.Cabins == nil {
			w.Cabins = map[string]fill.CabinSales{}
		}
		w.Cabins[comp] = w.Cabins[comp].Plus(c)
	}
}

// perDay is a window of n days as a day's average. The rates are of all
// the days together, and not of the rounded averages.
func (w RevWindow) perDay(n int) RevWindow {
	out := RevWindow{Flights: w.Flights / n, Seats: w.Seats / n, Limit: w.Limit / n, Booked: w.Booked / n, Fares: w.Fares / int64(n),
		NoShows: w.NoShows / n, Boarded: w.Boarded / n, Denied: w.Denied / n, Spoiled: w.Spoiled / n, Classes: map[string]int{},
		Cancelled: w.Cancelled / n, Kept: w.Kept / int64(n), Spilled: w.Spilled / n, Recaptured: w.Recaptured / n}
	for c, k := range w.Classes {
		out.Classes[c] = k / n
	}
	for code, b := range w.Brands {
		if out.Brands == nil {
			out.Brands = map[string]fill.BrandSales{}
		}
		out.Brands[code] = fill.BrandSales{Seats: b.Seats / n, Fares: b.Fares / int64(n)}
	}
	for comp, c := range w.Cabins {
		if out.Cabins == nil {
			out.Cabins = map[string]fill.CabinSales{}
		}
		out.Cabins[comp] = c.Over(n)
	}
	if l := w.Loyalty; l != nil {
		day := loyalty.Sales{Earned: l.Earned / int64(n), Deferred: l.Deferred / int64(n), Awards: l.Awards / n, Spent: l.Spent / int64(n),
			AwardRevenue: l.AwardRevenue / int64(n), Wanted: l.Wanted / n, Refused: l.Refused / n, Pulled: l.Pulled / n, Travel: l.Travel / int64(n),
			PartnerCash: l.PartnerCash / int64(n), PartnerRevenue: l.PartnerRevenue / int64(n), PartnerDeferred: l.PartnerDeferred / int64(n), Members: map[string]int{}}
		for tier, k := range l.Members {
			day.Members[tier] = k / n
		}
		out.Loyalty = &day
	}
	if w.Seats > 0 {
		out.LoadFactor = float64(w.Boarded) / float64(w.Seats)
	}
	if w.Booked > 0 {
		out.Yield = float64(w.Fares) / float64(w.Booked)
	}
	return out
}

func (w *RevWindow) rates() {
	if w.Seats > 0 {
		w.LoadFactor = float64(w.Boarded) / float64(w.Seats)
	}
	if w.Booked > 0 {
		w.Yield = float64(w.Fares) / float64(w.Booked)
	}
}

// RevUpgrades is a carrier's offer of a seat in front and what the
// cabins in front did today.
type RevUpgrades struct {
	// Offer is the offer: price and check_in are shares of the
	// difference between the lowest fares of the 2 cabins, days is the
	// days before departure of the offer, keep is the seats of each
	// cabin kept out of it, and first is who has a free seat first at
	// the airport. Default says that the seat set none, and Words is the
	// offer in words.
	Offer   rm.Upgrades `json:"offer"`
	Default bool        `json:"default"`
	Words   string      `json:"words"`
	// Today is the passengers of the flights that have left who sit in
	// another cabin than the one booked first: the seats sold before the
	// day and at check-in with what they paid in cents, the seats given
	// to members, and the passengers moved up and down for want of a
	// seat.
	Today airline.CabinMoves `json:"today"`
}

// RevDesk is the desk's first page: the carrier's revenue management in
// all, its strategies, its markets and a list of its departures.
type RevDesk struct {
	Carrier string  `json:"carrier"`
	Clock   string  `json:"clock"`
	Pos     float64 `json:"pos"`
	// Memory says the carrier keeps a record of its flights, and Learned
	// how many of its cabins sell under their own record.
	Memory     bool   `json:"memory"`
	Cabins     int    `json:"cabins"`
	Learned    int    `json:"learned"`
	Forecaster string `json:"forecaster"`
	// Overbooks says the carrier overbooks its main cabin as a rule.
	Overbooks bool `json:"overbooks"`
	// Ladder is the booking classes, the highest first.
	Ladder []string `json:"ladder"`
	// Plan is the plan in force: its strategies, its rules, its
	// forecaster and whether the network programme prices the legs.
	// Scopes is the strategies in words, and Rules the rules.
	Plan    *rm.Plan   `json:"plan"`
	Scopes  []RevScope `json:"scopes"`
	Rules   []RevRule  `json:"rules"`
	Network RevNetwork `json:"network"`
	// Brands is the ladder of brands that the carrier's fares are filed
	// by now, each cabin's lowest brand first, with what today's booking
	// windows sold of each. BrandsDefault says the ladder is the default
	// of the carrier's kind, and BrandsWords is the ladder in words.
	Brands        []RevBrand `json:"brands"`
	BrandsDefault bool       `json:"brands_default"`
	BrandsWords   string     `json:"brands_words"`
	// Upgrades is the carrier's offer of a seat in the next cabin in
	// front, and what it did today. Oversold is the policy for a
	// passenger whose cabin has no seat: "up then down", "up" or "stay".
	Upgrades RevUpgrades `json:"upgrades"`
	Oversold string      `json:"oversold"`
	// Groups is the groups that asked for space: today's, with what the
	// day's fill did with them, and tomorrow's requests. Nil in a world
	// with no groups.
	Groups *RevGroups `json:"groups,omitempty"`
	// Loyalty is the carrier's frequent flyer programme: the award seats
	// that are open, and what the programme did today. Nil in a world
	// with no programmes.
	Loyalty *RevLoyalty `json:"loyalty,omitempty"`
	// Window is what the booking windows of today's flights did when the
	// day was filled. Nil when this world fills no day.
	Window  *RevWindow  `json:"window,omitempty"`
	Markets []RevMarket `json:"markets"`
	Flights []RevFlight `json:"flights"`
	// Matched is how many departures matched the search, of Of.
	Matched int `json:"matched"`
	Of      int `json:"of"`
}

// RevBrand is one brand of a carrier's ladder on the desk.
type RevBrand struct {
	// Cabin is the cabin that the brand is sold in: F, C or Y.
	Cabin string `json:"cabin"`
	brand.Brand
	// Gives is what the brand includes, in words.
	Gives string `json:"gives"`
	// Booked is the seats that today's booking windows sold in the brand,
	// Fares what their passengers paid in cents, and Share the brand's
	// share of the seats sold in a brand.
	Booked int     `json:"booked"`
	Fares  int64   `json:"fares"`
	Share  float64 `json:"share"`
}

// revBrands is a ladder on the desk, with what a window sold of each
// brand.
func revBrands(l brand.Ladder, w *RevWindow) []RevBrand {
	out := []RevBrand{}
	all := 0
	if w != nil {
		for _, b := range w.Brands {
			all += b.Seats
		}
	}
	for _, cabin := range l.Cabins() {
		for _, b := range l[cabin] {
			row := RevBrand{Cabin: cabin, Brand: b, Gives: b.Gives()}
			if w != nil {
				row.Booked, row.Fares = w.Brands[b.Code].Seats, w.Brands[b.Code].Fares
				if all > 0 {
					row.Share = float64(row.Booked) / float64(all)
				}
			}
			out = append(out, row)
		}
	}
	return out
}

// RevScope is one strategy of a plan.
type RevScope struct {
	Scope    string      `json:"scope"`
	What     string      `json:"what"`
	Strategy rm.Strategy `json:"strategy"`
	Words    string      `json:"words"`
}

func scopeWords(scope string) string {
	base, cab := rm.ScopeCabin(scope)
	words := "market " + base
	switch {
	case base == "":
		words = "every flight"
	case strings.Contains(base, "/"):
		words = "flight " + strings.Replace(base, "/", " from ", 1)
	}
	if cab != "" {
		words += ", " + cabins.Name(cab)
	}
	return words
}

// cabinSources is the strategies for 1 cabin that reach a flight, in
// words: for each cabin from the front, the carrier's, the market's and
// the flight's, the widest scope first.
func cabinSources(plan *rm.Plan, f world.Flight) []string {
	if plan == nil {
		return nil
	}
	var out []string
	for _, cab := range cabins.Order() {
		for _, sc := range [][2]string{
			{"", "every flight"},
			{rm.MarketKey(f.From, f.To), "market " + rm.MarketKey(f.From, f.To)},
			{rm.FlightKey(f.Number, f.From), "this flight"},
		} {
			if st, ok := plan.Cabins[rm.CabinScope(sc[0], cab)]; ok {
				out = append(out, sc[1]+", "+cabins.Name(cab)+": "+st.String())
			}
		}
	}
	return out
}

// rowStrategy is the strategies that a flight is sold under, in words,
// for its row on the desk: the flight's, and after it each cabin that
// has a strategy of its own, with the strategy that the cabin is sold
// under. has says whether the flight has a cabin.
func rowStrategy(plan *rm.Plan, f world.Flight, has func(cab string) bool) string {
	var parts []string
	if st := plan.For(f.Number, f.From, f.To); !st.Empty() {
		parts = append(parts, st.String())
	}
	if plan == nil {
		return strings.Join(parts, "; ")
	}
	for _, cab := range cabins.Order() {
		own := false
		for _, scope := range []string{"", rm.MarketKey(f.From, f.To), rm.FlightKey(f.Number, f.From)} {
			_, ok := plan.Cabins[rm.CabinScope(scope, cab)]
			own = own || ok
		}
		if own && has(cab) {
			parts = append(parts, cabins.Name(cab)+": "+plan.ForCabin(f.Number, f.From, f.To, cab).String())
		}
	}
	return strings.Join(parts, "; ")
}

// strategyWhen says when a strategy that a seat has set begins. The
// day's own selling takes the protection and the floor at once
// (rm.Strategy.Levels). The bookings that a cabin may hold are set when
// its booking window is sold, so the overbooking and the seats sold on
// the empty seats in front begin at the next midnight.
func strategyWhen(st rm.Strategy) string {
	now := st.Protect != nil || st.Floor != nil
	later := st.Overbook != nil || st.Overflow != nil
	switch {
	case now && later:
		return "The day's selling follows its protection and its floor now. The bookings that a cabin may hold stay as they are today, and each booking window follows all of it from the next midnight"
	case later:
		return "The bookings that a cabin may hold stay as they are today. Each booking window follows it from the next midnight"
	}
	return "The day's selling follows it now, and each booking window from the next midnight"
}

// RM implements airline.RevenueDesk: the desk's first page.
func (w seatWorld) RM(carrier, find string, limit int) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	t := s.Tenants[code]
	if t == nil || t.Inventory == nil || s.External(code) {
		return nil, false
	}
	pos := w.at(code)
	plan := s.planOf(code)
	offer := plan.UpgradesOf()
	oversold, _ := rm.OversoldPolicy(plan.Oversold)
	d := RevDesk{Carrier: code, Clock: hhmm(int(pos)), Pos: pos, Memory: s.rm != nil, Overbooks: rm.Overbooks(code), Ladder: tariff.Ladder(), Plan: plan,
		Upgrades: RevUpgrades{Offer: offer, Default: plan.Upgrades == nil, Words: offer.String(), Today: w.cabinMoves(code)}, Oversold: oversold,
		Forecaster: rm.MethodName(inventory.FareAdjusted), Scopes: []RevScope{}, Markets: []RevMarket{}, Flights: []RevFlight{}}
	if s.rm != nil {
		d.Forecaster = rm.MethodName(s.rm.MethodOf(code))
	}
	d.Rules, d.Network = revRules(plan), s.revNetwork(code, plan)
	for _, scope := range plan.Scopes() {
		st := plan.Of(scope)
		d.Scopes = append(d.Scopes, RevScope{Scope: scope, What: scopeWords(scope), Strategy: st, Words: st.String()})
	}
	if limit <= 0 {
		limit = 150
	}
	limit = min(limit, 600)
	words := strings.Fields(strings.ToLower(find))
	flights := append([]world.Flight(nil), s.flying(code)...)
	sort.Slice(flights, func(i, j int) bool {
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin < flights[j].DepMin
		}
		return flights[i].Number+flights[i].From < flights[j].Number+flights[j].From
	})
	markets := map[string]*RevMarket{}
	var window RevWindow
	s.rev.mu.RLock()
	for _, f := range flights {
		if r, ok := s.rev.window[legName(code, f.Number, f.From)]; ok {
			window.add(r)
		}
	}
	s.rev.mu.RUnlock()
	if window.Flights > 0 {
		window.rates()
		d.Window = &window
	}
	ladder := s.ladderFor(code)
	d.Brands, d.BrandsDefault, d.BrandsWords = revBrands(ladder, d.Window), plan.Brands == nil, ladder.String()
	d.Groups = s.revGroups(code)
	d.Loyalty = s.revLoyalty(code)
	d.Of = len(flights)
	for _, f := range flights {
		booked, seats := w.booked(f)
		rev := s.legRevenue(f)
		key := rm.MarketKey(f.From, f.To)
		m := markets[key]
		if m == nil {
			m = &RevMarket{Market: key}
			if st, ok := plan.Markets[key]; ok {
				m.Strategy = st.String()
			}
			markets[key] = m
		}
		m.Flights, m.Seats, m.Booked, m.Revenue = m.Flights+1, m.Seats+seats, m.Booked+booked, m.Revenue+rev
		if s.rm != nil {
			for comp := range s.cabinsOf(f) {
				if cab := s.rm.Peek(rm.Key(code, f.Number, f.From, comp)); cab != nil {
					d.Cabins++
					if cab.Learned() {
						d.Learned++
					}
				}
			}
		}
		fate := s.fateOf(f)
		status := w.flightStatus(f, fate, pos)
		hay := strings.ToLower(f.Carrier + f.Number + " " + f.Carrier + strings.TrimLeft(f.Number, "0") + " " + f.From + " " + f.To + " " + key + " " + status)
		match := true
		for _, word := range words {
			if !strings.Contains(hay, word) {
				match = false
			}
		}
		// With no search the list is the flights still to leave.
		if len(words) == 0 && (status == "departed" || status == "landed" || status == "cancelled") {
			match = false
		}
		if !match {
			continue
		}
		d.Matched++
		if len(d.Flights) >= limit {
			continue
		}
		row := RevFlight{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), Status: status, Seats: seats, Limit: seats, Booked: booked, Revenue: rev}
		layout := s.cabinsOf(f)
		row.Strategy = rowStrategy(plan, f, func(cab string) bool { return layout[cab] > 0 })
		if n := len(plan.Selling(f.Number, f.From, f.To).Words()); n > 0 {
			row.Strategy = strings.TrimPrefix(row.Strategy+fmt.Sprintf("; %d rules", n), "; ")
		}
		if cabins, ok := t.Revenue(f, s.dateOf(carrier)); ok {
			row.Limit = 0
			for _, c := range cabins {
				row.Limit += c.Limit
				row.Held = row.Held || c.LimitHeld
				for _, cl := range c.Classes {
					row.Held = row.Held || cl.Held || cl.Status != ""
				}
				if c.Cabin == "Y" || len(cabins) == 1 {
					row.Lowest, row.BidPrice = c.Lowest, c.BidPrice
				}
			}
		}
		d.Flights = append(d.Flights, row)
	}
	for _, m := range markets {
		d.Markets = append(d.Markets, *m)
	}
	sort.Slice(d.Markets, func(i, j int) bool {
		if d.Markets[i].Seats != d.Markets[j].Seats {
			return d.Markets[i].Seats > d.Markets[j].Seats
		}
		return d.Markets[i].Market < d.Markets[j].Market
	})
	if len(d.Markets) > 60 {
		d.Markets = d.Markets[:60]
	}
	return d, true
}

// RevFrame is one time frame of a cabin's booking window.
type RevFrame struct {
	// From is the fewest days before departure in the frame.
	From int `json:"from"`
	// Record is the seats the record's departures booked in the frame,
	// by class in the ladder's order, and Last what this departure
	// booked. Last is nil when this run did not sell the window.
	Record []float64 `json:"record"`
	Last   []int     `json:"last,omitempty"`
	// Protect is the seats the record holds back from each class at the
	// frame's start, with the strategy applied, and Closed the classes it
	// does not put on sale in the frame.
	Protect []float64 `json:"protect"`
	Closed  []bool    `json:"closed"`
}

// RevCabin is one cabin on a flight's page: the inventory now, who comes,
// and the booking window frame by frame.
type RevCabin struct {
	host.CabinRM
	// State is the state of the cabin's machine: loading, on sale, closed
	// or cancelled. Most is the most bookings that the cabin was
	// authorised to hold at a time when it sold, and 0 where the carrier
	// keeps no such figure. InBooks is the seats that the bookings of the
	// carrier's own book hold in the cabin, and -1 when the book was not
	// read: law L14 holds the count of the cabin against it.
	State   string `json:"state"`
	Most    int    `json:"most"`
	InBooks int    `json:"in_books"`
	// Departures is how many departures the cabin's record holds, and
	// Learned says its limits come from the record.
	Departures int  `json:"departures"`
	Learned    bool `json:"learned"`
	// ShowRate is the share of the booked passengers who come, with its
	// deviation from one departure to the next, when the record has them.
	ShowRate      float64 `json:"show_rate"`
	ShowDeviation float64 `json:"show_deviation"`
	ShowKnown     bool    `json:"show_known"`
	// ExpectedDenied and ExpectedSpoiled are the passengers with no seat
	// and the seats left empty that the cabin's limit is expected to
	// give, by the record of who came.
	ExpectedDenied  float64 `json:"expected_denied"`
	ExpectedSpoiled float64 `json:"expected_spoiled"`
	// Ladder is the cabin's classes, the highest first, for the frames.
	Ladder []string   `json:"ladder"`
	Frames []RevFrame `json:"frames"`
	// Strategy is the strategy that the cabin is sold under, in force and
	// in words: the flight's as it stands for the cabin, with each
	// strategy for the cabin over it (rm.Plan.ForCabin).
	Strategy rm.Strategy `json:"strategy"`
	Words    string      `json:"words"`
}

// RevDeparture is a flight's page on the desk.
type RevDeparture struct {
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	STD    string `json:"std"`
	Status string `json:"status"`
	Clock  string `json:"clock"`
	// Strategy is the strategy the flight is sold under, in force and in
	// words, and Sources the scopes it comes from. Rules is the rules of
	// the plan that reach the flight, the widest scope first: of 2 that
	// set the same thing, the later stands.
	Strategy rm.Strategy `json:"strategy"`
	Words    string      `json:"words"`
	Sources  []string    `json:"sources"`
	Rules    []string    `json:"rules"`
	Cabins   []RevCabin  `json:"cabins"`
	// Window is what the flight's booking window did when the day was
	// filled.
	Window  *RevWindow `json:"window,omitempty"`
	Revenue int64      `json:"revenue"`
	// Divider is the movable divider of the aircraft, for a flight that
	// has one: the rows in front of it now, the most that the layout
	// allows, and the seats and the bookings of the 2 cabins that it
	// parts. The lever divider moves it.
	Divider *host.DividerView `json:"divider,omitempty"`
	// Kinds is what a child and an infant pay on a trip that is this
	// flight alone, as shares of the adult's fare.
	Kinds KindFares `json:"kinds"`
}

// KindFares is the fares of the kinds of passenger in a sale, as shares of
// the fare of an adult (laws.KindRule). Market is "international" or
// "United States": a trip with a leg outside the United States has the
// international shares on each of its legs. A child is 2 to 11 years old.
// An infant is under 2, on a lap or in a seat of its own.
type KindFares struct {
	Market     string  `json:"market"`
	Child      float64 `json:"child"`
	LapInfant  float64 `json:"lap_infant"`
	SeatInfant float64 `json:"seat_infant"`
}

// kindFaresOf is the shares of a trip of these legs, as a view has them.
func (s *Sim) kindFaresOf(legs []world.Flight) KindFares {
	r := s.kindRuleOf(legs)
	market := "international"
	if r == laws.KindRuleOf(laws.FareUnitedStates) {
		market = "United States"
	}
	return KindFares{Market: market, Child: r.Child, LapInfant: r.LapInfant, SeatInfant: r.SeatInfant}
}

// RMFlight implements airline.RevenueDesk: one departure.
func (w seatWorld) RMFlight(carrier, flight, board string) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	t := s.Tenants[code]
	if t == nil || t.Inventory == nil || s.External(code) {
		return nil, false
	}
	f, ok := w.findFlight(code, flight, board)
	if !ok {
		return nil, false
	}
	// A flight that is off today has no cabins in the carrier's
	// inventory, and so no view here.
	cabins, ok := t.Revenue(f, s.dateOf(carrier))
	if !ok {
		return nil, false
	}
	pos := w.at(code)
	plan := s.planOf(code)
	inBooks := s.seatsInBooks(t, f)
	st := plan.For(f.Number, f.From, f.To)
	out := RevDeparture{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), Status: w.flightStatus(f, s.fateOf(f), pos), Clock: hhmm(int(pos)),
		Strategy: st, Words: st.String(), Sources: []string{}, Revenue: s.legRevenue(f), Kinds: s.kindFaresOf([]world.Flight{f})}
	if d, has := t.Divider(f, s.dateOf(carrier)); has {
		out.Divider = &d
	}
	if !plan.All.Empty() {
		out.Sources = append(out.Sources, "every flight: "+plan.All.String())
	}
	if m, ok := plan.Markets[rm.MarketKey(f.From, f.To)]; ok {
		out.Sources = append(out.Sources, "market "+rm.MarketKey(f.From, f.To)+": "+m.String())
	}
	if fl, ok := plan.Flights[rm.FlightKey(f.Number, f.From)]; ok {
		out.Sources = append(out.Sources, "this flight: "+fl.String())
	}
	out.Sources = append(out.Sources, cabinSources(plan, f)...)
	selling := plan.Selling(f.Number, f.From, f.To)
	if out.Rules = selling.Words(); out.Rules == nil {
		out.Rules = []string{}
	}
	s.rev.mu.RLock()
	if r, ok := s.rev.window[legName(code, f.Number, f.From)]; ok {
		win := RevWindow{}
		win.add(r)
		win.rates()
		out.Window = &win
	}
	s.rev.mu.RUnlock()
	for _, c := range cabins {
		// The cabin is sold under the flight's strategy as it stands for
		// the cabin, with each strategy for the cabin over it.
		st := plan.ForCabin(f.Number, f.From, f.To, c.Cabin)
		rc := RevCabin{CabinRM: c, Frames: []RevFrame{}, Ladder: []string{}, Strategy: st, Words: st.String()}
		// The figures of the cabin's machine (laws.CabinCount): its state,
		// the most that it was authorised to hold at a time when it sold,
		// and the seats that the bookings of the carrier's book hold.
		rc.State, rc.Most, rc.InBooks = string(s.cabinState(t, f)), t.MostAuthorized(f.Number, f.From, c.Cabin, c.Seats), inBooks[c.Cabin]
		for _, cl := range c.Classes {
			if cl.Authorized >= 0 {
				rc.Ladder = append(rc.Ladder, cl.Class)
			}
		}
		var cab *rm.Cabin
		if s.rm != nil {
			cab = s.rm.Peek(rm.Key(code, f.Number, f.From, c.Cabin))
		}
		if cab != nil {
			rc.Departures, rc.Learned = cab.Departures(), cab.Learned()
			if mean, dev, ok := cab.ShowRate(c.Seats); ok {
				rc.ShowRate, rc.ShowDeviation, rc.ShowKnown = mean, dev, true
				rc.ExpectedDenied, rc.ExpectedSpoiled = inventory.Expected(c.Seats, c.Limit, mean, dev)
			}
			rc.Ladder = cab.Classes()
			fares := map[string]float64{}
			top := 0.0
			for _, cl := range c.Classes {
				fares[cl.Class] = float64(cl.Fare)
			}
			if len(rc.Ladder) > 0 {
				top = fares[rc.Ladder[0]]
			}
			share := func(class string) float64 {
				if top <= 0 {
					return tariff.Share(class)
				}
				return fares[class] / top
			}
			curve, last := cab.Curve(), cab.Last()
			for fr := 0; fr < rm.Frames; fr++ {
				row := RevFrame{From: rm.FrameFrom(fr), Record: curve[fr], Protect: make([]float64, len(rc.Ladder)), Closed: make([]bool, len(rc.Ladder))}
				if last != nil {
					row.Last = last[fr]
				}
				if rc.Learned {
					set := selling.At(fr)
					in := inventory.Influence{}
					if selling.Influences() {
						in.Demand = func(frame int, class string) float64 { return selling.At(frame).Demand(class) }
					}
					for k, ctl := range cab.ControlsUnder(in, fr, 1, share) {
						row.Protect[k] = math.Round(st.Held(ctl.Protect)*10) / 10
						row.Closed[k] = ctl.Closed || st.Below(ctl.Class, rc.Ladder) || set.Below(ctl.Class, rc.Ladder)
					}
				}
				rc.Frames = append(rc.Frames, row)
			}
		}
		out.Cabins = append(out.Cabins, rc)
	}
	return out, true
}

// RevTrialRequest asks for a trial: of a strategy laid over the plan in
// force, or of a whole plan.
type RevTrialRequest struct {
	// Protect, Overbook and Floor are the strategy to try, laid over the
	// one in force for the scope. Clear tries the scope with no strategy
	// of its own.
	Protect  *float64 `json:"protect,omitempty"`
	Overbook *float64 `json:"overbook,omitempty"`
	Floor    *string  `json:"floor,omitempty"`
	Overflow *float64 `json:"overflow,omitempty"`
	Clear    bool     `json:"clear,omitempty"`
	// Brand and Step try the ladder of brands with 1 brand at another
	// step, as the brand lever sets one: the brand's code, and its price
	// over the fare as filed as a share of the lowest regular fare. Cabin
	// is the brand's cabin, Y when not given. A trial of a step is of every
	// flight, and takes no scope and no strategy.
	Brand string   `json:"brand,omitempty"`
	Step  *float64 `json:"step,omitempty"`
	Cabin string   `json:"cabin,omitempty"`
	// The scope: a flight, a market, or neither for every flight.
	Flight string `json:"flight,omitempty"`
	Board  string `json:"board,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	// Plan is a whole plan to try, as the plan lever takes one. It is
	// tried in place of the plan in force, and not laid over it: what it
	// does not name is as each flight's record sets. Against is a
	// second plan to try it against, in place of the plan in force. An
	// empty object is the plan that sets nothing.
	Plan    json.RawMessage `json:"plan,omitempty"`
	Against json.RawMessage `json:"against,omitempty"`
	// Days is how many days' booking windows are sold, 5 when not given
	// and 30 at most.
	Days int `json:"days,omitempty"`
	// Learn is how many days each arm first sells under its own plan and
	// learns from, in its own copy of the carrier's records. The days
	// that are measured come after them. It is 0 when not given, and no
	// more than TrialLearnDays or than TrialWork allows the carrier.
	Learn int `json:"learn,omitempty"`
}

// RevTrialScope is the flights of one scope under each arm of a trial.
type RevTrialScope struct {
	Scope   string    `json:"scope"`
	What    string    `json:"what"`
	InForce RevWindow `json:"in_force"`
	Trial   RevWindow `json:"trial"`
	// Fares is the change in a day's fares on the scope's flights.
	Fares RevDelta `json:"fares"`
}

// RevTrial is a strategy or a plan tried: the same days' booking windows
// sold under the plan in force and under the other.
type RevTrial struct {
	Carrier string `json:"carrier"`
	Scope   string `json:"scope"`
	What    string `json:"what"`
	Days    int    `json:"days"`
	// Learn is how many days each arm sold under its own plan and
	// learned from before the days that were measured. MostLearn is the
	// most that a trial of this carrier that measures Days may ask for.
	Learn     int `json:"learn"`
	MostLearn int `json:"most_learn"`
	// Now and Tried are the 2 arms in words: the strategies of the
	// scope, or the plans. Against says that the first arm is a plan
	// that the request gave, and not the plan in force.
	Now     string `json:"now"`
	Tried   string `json:"tried"`
	Against bool   `json:"against,omitempty"`
	// Carrier-wide, a day's average under each. Flights and the counts
	// are for 1 day.
	InForce RevWindow `json:"in_force"`
	Trial   RevWindow `json:"trial"`
	// The same for the flights of the scope alone, when a strategy was
	// tried on a scope that is not every flight.
	ScopeInForce *RevWindow `json:"scope_in_force,omitempty"`
	ScopeTrial   *RevWindow `json:"scope_trial,omitempty"`
	// Scopes is the same for the flights of each scope that either arm
	// names: up to 24 of them, the widest first.
	Scopes []RevTrialScope `json:"scopes,omitempty"`
	// Fares is the change in a day's fares, the trial less the strategy
	// in force, with the standard error of the mean over the days. Net
	// is the same after each denied boarding is counted at DeniedCost
	// average fares, which is how the carrier sets its own limits. In a
	// world with frequent flyer programmes Net has the programme's day
	// too: the revenue of the award seats and of the partners' miles,
	// less what the miles earned are in the accounts.
	Fares      RevDelta `json:"fares"`
	Net        RevDelta `json:"net"`
	DeniedCost float64  `json:"denied_cost"`
	// NetworkInForce and NetworkTrial say whether the network programme
	// priced the legs under each arm.
	NetworkInForce bool `json:"network_in_force"`
	NetworkTrial   bool `json:"network_trial"`
	// Took is how long the trial took, the learning and the measured
	// days together.
	Took string `json:"took"`
	Note string `json:"note"`
}

// RevDelta is a difference between 2 arms of a trial, in cents a day.
type RevDelta struct {
	Mean float64 `json:"mean"`
	SE   float64 `json:"se"`
	// Share is the mean as a share of the arm in force.
	Share float64 `json:"share"`
}

func delta(diffs []float64, base float64) RevDelta {
	n := float64(len(diffs))
	if n == 0 {
		return RevDelta{}
	}
	var sum float64
	for _, d := range diffs {
		sum += d
	}
	mean := sum / n
	var ss float64
	for _, d := range diffs {
		ss += (d - mean) * (d - mean)
	}
	out := RevDelta{Mean: mean}
	if n > 1 {
		out.SE = math.Sqrt(ss/(n-1)) / math.Sqrt(n)
	}
	if base != 0 {
		out.Share = mean / base
	}
	return out
}

// trialArm is what one arm of a trial sold on the days that were
// measured.
type trialArm struct {
	all   RevWindow
	by    []RevWindow // by scope
	fares []float64
	net   []float64
	scope [][]float64 // a day's fares, by scope and day
	// mem is the records that the arm sold the measured days from: the
	// records that it was given, or its copy of them when it learned.
	mem *rm.Memory
}

// sellArm sells one arm of a trial: the booking windows of a carrier's
// flights under a plan, to the travellers of a trial, from the records
// given. The days are those after the day given. On the first learn of
// them the arm learns: each day's windows go into the arm's own copy of
// the records, and the next day is sold from the copy. The days after
// those are measured, and add nothing to any record. With learn 0 the
// arm sells from the records given and leaves them as they are.
func (s *Sim) sellArm(ctx context.Context, code string, sub *world.Manifest, plan *rm.Plan, scopes []string, from *rm.Memory, after int64, learn, days int) (trialArm, error) {
	out := trialArm{by: make([]RevWindow, len(scopes)), scope: make([][]float64, len(scopes)), mem: from}
	inScope := func(scope string, f world.Flight) bool {
		if strings.Contains(scope, "/") {
			return rm.FlightKey(f.Number, f.From) == scope
		}
		return rm.MarketKey(f.From, f.To) == scope
	}
	method, _ := rm.MethodByName(plan.Forecaster)
	if learn > 0 {
		var err error
		if out.mem, err = from.CopyOf(code); err != nil {
			return out, err
		}
	}
	// The arm's members remember the award seats that they found on the
	// arm's own days. The arm's first day is sold with what the carrier's
	// members remember now.
	found := s.foundOf(code)
	// selling is how the arm sells a day: as a trial's day, to each
	// flight's own travellers, under the arm's plan.
	selling := func(day int64) fill.Options {
		opts := s.fillOptions(day)
		opts.RM = out.mem
		opts.Dry, opts.Trial, opts.Workers, opts.Done = true, true, 1, nil
		opts.Strategy = func(f world.Flight) rm.Strategy { return plan.For(f.Number, f.From, f.To) }
		// The arm's own strategy for each cabin, its policy for an
		// oversold cabin and its offer of a seat in front.
		opts.CabinStrategy = func(f world.Flight, cabin string) rm.Strategy {
			return plan.ForCabin(f.Number, f.From, f.To, cabin)
		}
		opts.Oversold = func(string) (bool, bool) { return plan.OversoldMoves() }
		opts.Upgrades = func(string) rm.Upgrades { return plan.UpgradesOf() }
		opts.Rules = func(f world.Flight) *rm.Selling { return plan.Selling(f.Number, f.From, f.To) }
		opts.Network = func(string) bool { return plan.Networked() }
		opts.Forecaster = func(string) (inventory.Method, bool) { return method, true }
		// The arm's own ladder of brands, and not the one that the
		// carrier's fares are filed by.
		opts.Brands = func(c string) brand.Ladder { return s.ladderOf(plan, c) }
		// A trial sells to the travellers who book alone. It holds no
		// group, so that the days that it sells ask no seat and keep no
		// answer.
		opts.Groups = nil
		// The arm's own award seats, and the arm's own members' memory.
		if s.loyal.Load() {
			opts.Awards = func(c string) int { return s.awardsOf(plan, c) }
			opts.Found = func(string) float64 { return found }
		}
		return opts
	}
	// The days that the arm learns from. Each goes into the arm's
	// records, and the network programme prices the next from them.
	for d := 1; d <= learn; d++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		opts := selling(after + int64(d))
		opts.Learn = true
		sold, err := fill.Day(ctx, sub, opts, nil)
		if err != nil {
			return out, err
		}
		found = loyalty.Remember(found, sold.By[code].Loyalty.Wanted, sold.By[code].Loyalty.Refused)
	}
	// The records do not change through the days that are measured, so
	// the network's prices are worked out for the first of them and
	// kept.
	var prices *rm.Prices
	for d := 1; d <= days; d++ {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		opts := selling(after + int64(learn+d))
		opts.Prices = func(string) *rm.Prices { return prices }
		var dayAll RevWindow
		dayScope := make([]float64, len(scopes))
		var mu sync.Mutex
		opts.Each = func(f world.Flight, r fill.Result) {
			mu.Lock()
			dayAll.add(r)
			out.all.add(r)
			for i, sc := range scopes {
				if inScope(sc, f) {
					out.by[i].add(r)
					dayScope[i] += float64(r.Fares)
				}
			}
			mu.Unlock()
		}
		sold, err := fill.Day(ctx, sub, opts, nil)
		if err != nil {
			return out, err
		}
		if prices == nil {
			prices = sold.By[code].Network
		}
		found = loyalty.Remember(found, sold.By[code].Loyalty.Wanted, sold.By[code].Loyalty.Refused)
		fares := float64(dayAll.Fares)
		net := fares
		if dayAll.Booked > 0 {
			net -= rm.DeniedCost * fares / float64(dayAll.Booked) * float64(dayAll.Denied)
		}
		if l := dayAll.Loyalty; l != nil {
			// The day of the programme: what the miles that were spent and
			// the partners' miles are as revenue, less what the miles that
			// were earned are in the accounts.
			net += float64(l.AwardRevenue + l.PartnerRevenue - l.Deferred)
		}
		out.fares, out.net = append(out.fares, fares), append(out.net, net)
		for i := range scopes {
			out.scope[i] = append(out.scope[i], dayScope[i])
		}
	}
	return out, nil
}

// RMWhatIf implements airline.RevenueDesk: a strategy or a whole plan
// tried on the carrier's next booking windows before it is set.
func (w seatWorld) RMWhatIf(ctx context.Context, carrier string, raw json.RawMessage) (any, error) {
	s := w.s
	code := strings.ToUpper(carrier)
	if s.Tenants[code] == nil || s.External(code) {
		return nil, fmt.Errorf("this machine does not run %s", code)
	}
	if s.rm == nil || s.fill <= 0 {
		return nil, fmt.Errorf("this world sells no booking windows to try a strategy on (start it with -fill)")
	}
	var req RevTrialRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, fmt.Errorf("malformed request: %w", err)
		}
	}
	days := req.Days
	if days <= 0 {
		days = 5
	}
	days = min(days, 30)
	// A trial that learns is bounded by its work: each day, learned from
	// or measured, is every booking window of the carrier, sold again
	// under each arm.
	// A day of a trial is a day like today: the flights of today, sold to
	// the travellers of today. A trial sold each flight of the week on
	// each of its days, with the flights that are off today.
	today := s.flying(code)
	learn, most := req.Learn, learnFits(len(today), days, s.rev.work)
	if learn < 0 || learn > TrialLearnDays {
		return nil, fmt.Errorf("learn is the days that each arm learns from before the days that are measured, from 0 to %d", TrialLearnDays)
	}
	if learn > most {
		return nil, fmt.Errorf("learn is %d, and with days %d the most for %s is %d: each day of a trial that learns sells the booking windows of its %d flights again under each arm, and an arm sells %d flights' windows at most, which is about a minute. Measure fewer days to learn from more", learn, days, code, most, len(today), s.rev.work)
	}
	res := RevTrial{Carrier: code, Days: days, Learn: learn, MostLearn: most, DeniedCost: rm.DeniedCost}
	inForce := s.planOf(code)
	var tried *rm.Plan
	var scopes []string
	if len(req.Plan) > 0 {
		// A whole plan, against the plan in force or against another.
		var err error
		if tried, err = w.readPlan(code, req.Plan); err != nil {
			return nil, err
		}
		if len(req.Against) > 0 {
			if inForce, err = w.readPlan(code, req.Against); err != nil {
				return nil, fmt.Errorf("against: %w", err)
			}
			res.Against = true
		}
		res.What, res.Now, res.Tried = "every flight", planWords(inForce), planWords(tried)
		seen := map[string]bool{"": true}
		for _, list := range [][]string{inForce.Scopes(), inForce.RuleScopes(), tried.Scopes(), tried.RuleScopes()} {
			for _, sc := range list {
				if !seen[sc] {
					seen[sc] = true
					scopes = append(scopes, sc)
				}
			}
		}
		sort.SliceStable(scopes, func(i, j int) bool {
			return strings.Contains(scopes[j], "/") && !strings.Contains(scopes[i], "/")
		})
		if len(scopes) > 24 {
			scopes = scopes[:24]
		}
	} else if req.Brand != "" || req.Step != nil {
		// 1 step of the ladder, laid over the ladder in force.
		if req.Flight != "" || req.From != "" || req.To != "" || req.Protect != nil || req.Overbook != nil || req.Floor != nil || req.Clear {
			return nil, fmt.Errorf("a trial of a brand's step is of every flight: give brand and step, and no scope and no strategy")
		}
		cabin := strings.ToUpper(strings.TrimSpace(req.Cabin))
		if cabin == "" {
			cabin = "Y"
		}
		ladder, err := stepped(s.ladderOf(inForce, code), cabin, req.Brand, req.Step)
		if err != nil {
			return nil, err
		}
		tried = inForce.Clone()
		tried.Brands = &ladder
		res.What, res.Now, res.Tried = "the ladder of brands", s.ladderOf(inForce, code).String(), ladder.String()
	} else {
		// With no brand, the cabin is the cabin of the strategy.
		a := airline.Action{Flight: req.Flight, Board: req.Board, From: req.From, To: req.To, Class: req.Cabin}
		scope, words, err := w.cabinScope(code, a)
		if err != nil {
			return nil, err
		}
		st := rm.Strategy{Protect: req.Protect, Overbook: req.Overbook, Floor: req.Floor, Overflow: req.Overflow}
		if st.Floor != nil {
			up := strings.ToUpper(strings.TrimSpace(*st.Floor))
			st.Floor = &up
		}
		if st.Empty() && !req.Clear {
			return nil, fmt.Errorf("a trial tries protect, overbook or floor, or clear, or a brand and its step, or a whole plan")
		}
		if err := st.Check(tariff.Ladder()); err != nil {
			return nil, err
		}
		tried = inForce.Clone()
		if req.Clear {
			tried.Clear(scope)
		}
		if !st.Empty() {
			tried.Set(scope, st)
		}
		scoped := func(p *rm.Plan) string {
			switch {
			case scope == "":
				return p.All.String()
			case strings.Contains(scope, "/"):
				return p.Flights[scope].String()
			}
			return p.Markets[scope].String()
		}
		res.Scope, res.What, res.Now, res.Tried = scope, words, scoped(inForce), scoped(tried)
		if scope != "" {
			scopes = []string{scope}
		}
	}
	res.NetworkInForce, res.NetworkTrial = inForce.Networked(), tried.Networked()
	if _, busy := s.rev.trials.LoadOrStore(code, true); busy {
		return nil, fmt.Errorf("a trial for %s is running; wait for it", code)
	}
	defer s.rev.trials.Delete(code)

	sub := s.part(append([]world.Flight(nil), today...))
	if s.Manifest != nil {
		sub.Airports, sub.Carriers = s.Manifest.Airports, s.Manifest.Carriers
	}
	started := time.Now()
	run := func(plan *rm.Plan) (trialArm, error) {
		return s.sellArm(ctx, code, sub, plan, scopes, s.rm, s.dayOf(carrier), learn, days)
	}
	var a1, a2 trialArm
	var e1, e2 error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); a1, e1 = run(inForce) }()
	go func() { defer wg.Done(); a2, e2 = run(tried) }()
	wg.Wait()
	if e1 != nil {
		return nil, e1
	}
	if e2 != nil {
		return nil, e2
	}
	perDay := func(w RevWindow) RevWindow { return w.perDay(days) }
	diff := func(x, y []float64) RevDelta {
		var d []float64
		var base float64
		for i := range x {
			d = append(d, y[i]-x[i])
			base += x[i]
		}
		return delta(d, base/float64(days))
	}
	res.InForce, res.Trial = perDay(a1.all), perDay(a2.all)
	res.Took = time.Since(started).Round(time.Millisecond).String()
	for i, sc := range scopes {
		res.Scopes = append(res.Scopes, RevTrialScope{Scope: sc, What: scopeWords(sc), InForce: perDay(a1.by[i]), Trial: perDay(a2.by[i]), Fares: diff(a1.scope[i], a2.scope[i])})
	}
	if res.Scope != "" && len(res.Scopes) == 1 {
		res.ScopeInForce, res.ScopeTrial = &res.Scopes[0].InForce, &res.Scopes[0].Trial
	}
	res.Fares, res.Net = diff(a1.fares, a2.fares), diff(a1.net, a2.net)
	res.Note = "In a trial each flight's travellers are drawn from the flight's own seed, and how many are drawn does not depend on what the carrier sells, so both arms meet the same travellers. The carrier's flights are sold alone: a traveller this carrier turns away does not go to a rival, and a rival's closed class sends no one here."
	if s.loyal.Load() {
		res.Note += " Net has the day of the frequent flyer programme: the revenue of the award seats and of the partners' miles, less what the miles earned are in the accounts. Each arm's members remember the award seats that they found on the arm's own days, from what your members remember now, and the programme brings each arm its own members. So an arm with fewer award seats sells more fares on its first day and loses members and partners' cash on its later days: measure 5 days or more."
	}
	if learn > 0 {
		res.Note += fmt.Sprintf(" Each arm first sold %d days under its own plan and learned from them in its own copy of the carrier's records. The days that were measured came after. The carrier's own records are as they were.", learn)
	} else {
		res.Note += fmt.Sprintf(" The trial adds nothing to the flights' records, so a plan that changes what the forecaster would learn shows only its first effect. With learn, each arm first sells that many days under its own plan and learns from them: with days %d, learn is %d at most for this carrier.", days, most)
	}
	return res, nil
}
