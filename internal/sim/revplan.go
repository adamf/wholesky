package sim

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// An analyst's own plan on the desk, and the record of whole trips.
//
// A strategy leans on the optimiser. A plan can also hold rules of the
// analyst's own (rm.Rule): the bookings each class may hold, the
// bookings a cabin may take, the lowest class sold, the price of a seat
// and a change to the forecast, each for a flight, a market or every
// flight, and for a part of the booking window. A seat sets a whole
// plan with the plan lever, and anybody may try one, or 2 against each
// other, on the next days' booking windows.
//
// The desk also shows who is on a flight: the travellers whose trip is
// the leg alone, and those who connect, from where and to where, with
// what the carrier's record of whole trips forecasts for each.

// rulesFor is the rules of the carrier's plan for a flight.
func (s *Sim) rulesFor(f world.Flight) *rm.Selling {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[f.Carrier].Selling(f.Number, f.From, f.To)
}

// rulesOfLeg is what the carrier's rules set for a leg on the day of its
// departure, which is the booking window's last time frame.
func (s *Sim) rulesOfLeg(carrier, number, board string) *rm.Frame {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	p := s.rev.plans[carrier]
	if p == nil || len(p.Rules) == 0 {
		return nil
	}
	return p.Selling(number, board, s.rev.legs[legName(carrier, number, board)]).At(rm.Frames - 1)
}

// networked reports whether the network programme prices a carrier's
// legs: it does unless the carrier's plan says not.
func (s *Sim) networked(carrier string) bool {
	s.rev.mu.RLock()
	defer s.rev.mu.RUnlock()
	return s.rev.plans[carrier].Networked()
}

// priced keeps a carrier's network prices from the day's fill, for the
// desk.
func (s *Sim) priced(carrier string, p *rm.Prices) {
	s.rev.mu.Lock()
	if s.rev.prices == nil {
		s.rev.prices = map[string]*rm.Prices{}
	}
	s.rev.prices[carrier] = p
	s.rev.mu.Unlock()
}

// planEmpty reports whether a plan sets nothing.
func planEmpty(p *rm.Plan) bool {
	return p == nil || (len(p.Scopes()) == 0 && p.Forecaster == "" && len(p.Rules) == 0 && p.Network == nil && p.Name == "" && p.Brands == nil && p.Awards == nil &&
		p.Upgrades == nil && p.Oversold == "")
}

// evBrands is a carrier's ladder of brands, changed: every machine files
// the carrier's fares by it.
const evBrands = "brands"

// ladderFor is the ladder of brands that a carrier's fares are filed by
// now, on this machine: what the travellers of the day are shown.
func (s *Sim) ladderFor(code string) brand.Ladder {
	if s.tariff == nil {
		return nil
	}
	return s.tariff.Ladder(code)
}

// ladderOf is the ladder of brands that a carrier sells under a plan: the
// plan's own, or the default of the carrier's kind. A world that was
// started with no brands has no default.
func (s *Sim) ladderOf(p *rm.Plan, code string) brand.Ladder {
	if p != nil && p.Brands != nil {
		return *p.Brands
	}
	if !s.brands {
		return nil
	}
	return brand.Default(code)
}

// fileLadder files a carrier's fares by the ladder of its plan in force,
// or by the default of its kind, and tells the other machines.
func (s *Sim) fileLadder(code string) {
	if s.tariff == nil {
		return
	}
	l := s.ladderOf(s.planOf(code), code)
	s.tariff.SetLadder(code, l)
	body, _ := json.Marshal(l)
	s.publish(worldEvent{Kind: evBrands, Carrier: code, Body: body})
}

// readLadder reads a ladder of brands as a plan gives it: the cabins and
// the codes in capital letters, and checked.
func readLadder(in brand.Ladder) (brand.Ladder, error) {
	out := brand.Ladder{}
	for cabin, brands := range in {
		list := make([]brand.Brand, len(brands))
		for i, b := range brands {
			b.Code, b.Classes = strings.ToUpper(strings.TrimSpace(b.Code)), strings.ToUpper(strings.TrimSpace(b.Classes))
			b.Refund, b.Changes = strings.ToLower(strings.TrimSpace(b.Refund)), strings.ToLower(strings.TrimSpace(b.Changes))
			list[i] = b
		}
		out[strings.ToUpper(strings.TrimSpace(cabin))] = list
	}
	out = out.Clone()
	if err := out.Check(tariff.Ladder()); err != nil {
		return nil, err
	}
	return out, nil
}

// readPlan reads a plan as a seat or a trial gives it, and reports what
// is wrong with it. The flights and markets it names must be the
// carrier's, and it comes back with them named as the world names them.
func (w seatWorld) readPlan(code string, raw json.RawMessage) (*rm.Plan, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("a plan is a JSON object: name, all, markets, flights, cabins, forecaster, network, rules, brands, awards, upgrades, oversold")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var in rm.Plan
	if err := dec.Decode(&in); err != nil {
		return nil, fmt.Errorf("the plan does not read: %w", err)
	}
	ladder := tariff.Ladder()
	out := &rm.Plan{Name: strings.TrimSpace(in.Name), Network: in.Network}
	if len(out.Name) > 80 {
		return nil, fmt.Errorf("a plan's name is 80 characters at most")
	}
	if in.Brands != nil {
		l, err := readLadder(*in.Brands)
		if err != nil {
			return nil, fmt.Errorf("brands: %w", err)
		}
		out.Brands = &l
	}
	if in.Awards != nil {
		if err := readAwards(*in.Awards); err != nil {
			return nil, err
		}
		n := *in.Awards
		out.Awards = &n
	}
	clean := func(st rm.Strategy) (rm.Strategy, error) {
		if st.Floor != nil {
			up := strings.ToUpper(strings.TrimSpace(*st.Floor))
			st.Floor = &up
		}
		return st, st.Check(ladder)
	}
	var err error
	if out.All, err = clean(in.All); err != nil {
		return nil, err
	}
	markets := map[string]bool{}
	for _, f := range w.s.timetable(code) {
		markets[rm.MarketKey(f.From, f.To)] = true
	}
	for key, st := range in.Markets {
		a, b, ok := strings.Cut(key, "-")
		if !ok || !markets[rm.MarketKey(a, b)] {
			return nil, fmt.Errorf("markets: %s flies nothing in %q; a market is 2 airports with a dash, as DEN-ORD", code, key)
		}
		if st, err = clean(st); err != nil {
			return nil, fmt.Errorf("market %s: %w", key, err)
		}
		if out.Markets == nil {
			out.Markets = map[string]rm.Strategy{}
		}
		out.Markets[rm.MarketKey(a, b)] = st
	}
	for key, st := range in.Flights {
		number, board, ok := strings.Cut(key, "/")
		f, found := w.findFlight(code, code+strings.TrimPrefix(strings.ToUpper(number), code), board)
		if !ok || !found {
			return nil, fmt.Errorf("flights: no departure %q today; a flight is its number, a stroke and its boarding point, as 117/ORD", key)
		}
		if st, err = clean(st); err != nil {
			return nil, fmt.Errorf("flight %s: %w", key, err)
		}
		if out.Flights == nil {
			out.Flights = map[string]rm.Strategy{}
		}
		out.Flights[rm.FlightKey(f.Number, f.From)] = st
	}
	// A strategy for 1 cabin: the scope, an at sign and the cabin.
	for key, st := range in.Cabins {
		base, cab := rm.ScopeCabin(key)
		cab = strings.ToUpper(strings.TrimSpace(cab))
		if cabins.Of(cab) != cab || (cab != cabins.Main && len(tariff.ClassesOf(cab)) == 0) {
			return nil, fmt.Errorf("cabins: %q names no cabin; a key is a scope, an at sign and F, C, W or Y, as @C or DEN-ORD@W or 117/ORD@Y", key)
		}
		switch {
		case base == "":
		case strings.Contains(base, "/"):
			number, board, _ := strings.Cut(base, "/")
			f, found := w.findFlight(code, code+strings.TrimPrefix(strings.ToUpper(number), code), board)
			if !found {
				return nil, fmt.Errorf("cabins: no departure %q today", base)
			}
			base = rm.FlightKey(f.Number, f.From)
		default:
			a, b, ok := strings.Cut(base, "-")
			if !ok || !markets[rm.MarketKey(a, b)] {
				return nil, fmt.Errorf("cabins: %s flies nothing in %q", code, base)
			}
			base = rm.MarketKey(a, b)
		}
		if st, err = clean(st); err != nil {
			return nil, fmt.Errorf("cabin %s: %w", key, err)
		}
		if st.Overflow != nil && cab != cabins.Main {
			return nil, fmt.Errorf("cabin %s: overflow is of the main cabin", key)
		}
		if out.Cabins == nil {
			out.Cabins = map[string]rm.Strategy{}
		}
		out.Cabins[rm.CabinScope(base, cab)] = st
	}
	if in.Upgrades != nil {
		u := *in.Upgrades
		u.First = strings.ToLower(strings.TrimSpace(u.First))
		if err := u.Check(); err != nil {
			return nil, fmt.Errorf("upgrades: %w", err)
		}
		out.Upgrades = &u
	}
	if in.Oversold != "" {
		policy, ok := rm.OversoldPolicy(in.Oversold)
		if !ok {
			return nil, fmt.Errorf("oversold: %q is no policy: %q, %q or %q", in.Oversold, rm.OversoldUpThenDown, rm.OversoldUp, rm.OversoldStay)
		}
		out.Oversold = policy
	}
	if in.Forecaster != "" {
		method, ok := rm.MethodByName(in.Forecaster)
		if !ok {
			return nil, fmt.Errorf("no forecaster %q: fare adjusted, unconstrained or sales as demand", in.Forecaster)
		}
		out.Forecaster = rm.MethodName(method)
	}
	if len(in.Rules) > rm.MaxRules {
		return nil, fmt.Errorf("a plan holds %d rules at most, and this one has %d", rm.MaxRules, len(in.Rules))
	}
	for i, r := range in.Rules {
		switch {
		case r.Flight != "":
			f, found := w.findFlight(code, code+strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(r.Flight)), code), r.Board)
			if !found || r.Board == "" {
				return nil, fmt.Errorf("rule %d: no departure %s from %s today", i+1, r.Flight, r.Board)
			}
			r.Flight, r.Board = f.Carrier+f.Number, f.From
		case r.From != "" && r.To != "":
			if !markets[rm.MarketKey(r.From, r.To)] {
				return nil, fmt.Errorf("rule %d: %s flies nothing between %s and %s", i+1, code, strings.ToUpper(r.From), strings.ToUpper(r.To))
			}
		}
		out.Rules = append(out.Rules, r)
	}
	if err := out.CheckRules(ladder); err != nil {
		return nil, err
	}
	out.Prepare()
	return out, nil
}

// planWords says a plan in a line, for a tape.
func planWords(p *rm.Plan) string {
	if planEmpty(p) {
		return "as each flight's record sets, with the network programme"
	}
	var parts []string
	if n := len(p.Scopes()); n > 0 {
		parts = append(parts, fmt.Sprintf("%d strategies", n))
	}
	if n := len(p.Rules); n > 0 {
		parts = append(parts, fmt.Sprintf("%d rules over %d scopes", n, len(p.RuleScopes())))
	}
	if p.Forecaster != "" {
		parts = append(parts, "forecaster "+p.Forecaster)
	}
	if !p.Networked() {
		parts = append(parts, "each leg by its own classes")
	}
	if p.Brands != nil {
		parts = append(parts, "brands: "+p.Brands.String())
	}
	if p.Awards != nil {
		parts = append(parts, fmt.Sprintf("%d in 100 seats of each main cabin open to awards", *p.Awards))
	}
	if p.Upgrades != nil {
		parts = append(parts, "upgrades: "+p.Upgrades.String())
	}
	if p.Oversold != "" {
		parts = append(parts, "an oversold cabin: "+p.Oversold)
	}
	if len(parts) == 0 {
		parts = append(parts, "as each flight's record sets")
	}
	out := strings.Join(parts, ", ")
	if p.Name != "" {
		out = fmt.Sprintf("%q: %s", p.Name, out)
	}
	return out
}

// setPlan puts a whole plan in force for a carrier: the day's selling
// follows it now, and each booking window from the next midnight.
func (s *Sim) setPlan(code string, p *rm.Plan) {
	method := inventory.FareAdjusted
	if p != nil && p.Forecaster != "" {
		method, _ = rm.MethodByName(p.Forecaster)
	}
	if s.rm != nil {
		s.rm.SetMethod(code, method)
	}
	s.rev.mu.Lock()
	if planEmpty(p) {
		delete(s.rev.plans, code)
	} else {
		s.rev.plans[code] = p
	}
	s.rev.mu.Unlock()
	s.fileLadder(code)
	s.strategyChanged(code)
}

// RevRule is one rule of a plan on the desk.
type RevRule struct {
	Scope string  `json:"scope"`
	What  string  `json:"what"`
	Words string  `json:"words"`
	Rule  rm.Rule `json:"rule"`
}

// RevNetwork is the carrier's network programme on the desk.
type RevNetwork struct {
	// On says the programme prices the carrier's legs in the booking
	// window. Ran says it priced the windows of today's flights.
	On  bool `json:"on"`
	Ran bool `json:"ran"`
	// Legs is the legs it had, Trips the whole trips with a forecast,
	// and Products those trips by class. Priced is the legs that it found
	// short of seats in some time frame, which are the legs with a
	// price. A leg with seats to spare has a price of nothing.
	Legs     int    `json:"legs,omitempty"`
	Trips    int    `json:"trips,omitempty"`
	Products int    `json:"products,omitempty"`
	Priced   int    `json:"priced,omitempty"`
	Took     string `json:"took,omitempty"`
	// Records is how many whole trips the carrier keeps a record of.
	Records int `json:"records"`
}

func (s *Sim) revNetwork(code string, plan *rm.Plan) RevNetwork {
	out := RevNetwork{On: plan.Networked()}
	if s.rm != nil {
		out.Records = len(s.rm.TripKeys(code))
	}
	s.rev.mu.RLock()
	p := s.rev.prices[code]
	s.rev.mu.RUnlock()
	if p != nil {
		out.Ran, out.Legs, out.Trips, out.Products, out.Priced = true, p.Legs, p.Trips, p.Products, p.Priced
		out.Took = p.Took.Round(1e6).String()
	}
	return out
}

func revRules(plan *rm.Plan) []RevRule {
	out := []RevRule{}
	for i, r := range plan.Rules {
		if i == 200 {
			break // the desk lists the first 200; the plan has them all
		}
		out = append(out, RevRule{Scope: r.Scope(), What: scopeWords(r.Scope()), Words: r.String(), Rule: r})
	}
	return out
}

// RevTrip is one whole trip on the desk: a trip over 1 leg or over 2.
type RevTrip struct {
	// Trip names the legs, and From, Via and To the airports. Via is
	// empty for a trip over 1 leg. Cabin is the cabin of the trip: F, C,
	// W or Y. Each cabin has its own record of the trip and its own
	// network programme.
	Trip  string `json:"trip"`
	Cabin string `json:"cabin"`
	From  string `json:"from"`
	Via   string `json:"via,omitempty"`
	To    string `json:"to"`
	// Kind is local for a trip over the leg asked about alone, onward
	// for a trip that goes on from it, and inbound for a trip that came
	// in on another flight. A market's trips are nonstop or connecting.
	Kind string `json:"kind"`
	// Departures is how many departures the trip's record holds.
	Departures int `json:"departures"`
	// Record is the passengers a departure booked on the trip, as the
	// record weighs its departures. Booked is what this departure's
	// booking window sold, or -1 when this run did not sell it.
	Record float64 `json:"record"`
	Booked int     `json:"booked"`
	// Forecast is the demand of the whole booking window with every
	// class on sale that is worth having on sale, and ToCome the part of
	// it still to come now.
	Forecast float64 `json:"forecast"`
	ToCome   float64 `json:"to_come"`
	// Worth is what a passenger of the forecast pays for the whole trip,
	// in cents. Net, for a flight's trips, is what that is worth to the
	// leg asked about: less the price of a seat on the other leg now.
	Worth int64 `json:"worth"`
	Net   int64 `json:"net,omitempty"`
	// Classes is the record's bookings by class.
	Classes map[string]float64 `json:"classes,omitempty"`
}

// RevTrips is who is on a flight, or who flies a market.
type RevTrips struct {
	Carrier string `json:"carrier"`
	// What says what the trips are of: a flight or a market.
	What  string `json:"what"`
	Clock string `json:"clock"`
	// BidPrice is the price of a seat on the flight asked about in each
	// time frame of its booking window, in cents, as the network
	// programme set it when the day was filled. Frames is the fewest
	// days before departure in each.
	BidPrice []int64 `json:"bid_price,omitempty"`
	Frames   []int   `json:"frames,omitempty"`
	// Local and Connecting are the record's passengers a departure: on
	// trips over the leg alone, and on trips over 2 legs.
	Local      float64   `json:"local"`
	Connecting float64   `json:"connecting"`
	Trips      []RevTrip `json:"trips"`
	// Of is how many trips matched, where the list is cut.
	Of   int    `json:"of"`
	Note string `json:"note"`
}

// tripFares is each class's fare for a trip over the legs, in cents.
func (s *Sim) tripFares(code string, legs []world.Flight) func(class string) float64 {
	fares := fill.TripFares(s.tariff, code, legs...)
	return func(class string) float64 { return float64(fares[class]) }
}

// RMTrips implements airline.RevenueDesk: who is on a flight, or who
// flies a market, from the carrier's record of whole trips.
func (w seatWorld) RMTrips(carrier, flight, board, from, to string) (any, error) {
	s := w.s
	code := strings.ToUpper(carrier)
	if s.Tenants[code] == nil || s.External(code) {
		return nil, fmt.Errorf("this machine does not run %s", code)
	}
	if s.rm == nil || s.tariff == nil {
		return nil, fmt.Errorf("this world's carriers keep no record of their trips (start it with -fill)")
	}
	// A trip of today is over legs of today: it has passengers still to
	// come on no leg that is off.
	byLeg := map[string]world.Flight{}
	for _, f := range s.flying(code) {
		byLeg[rm.FlightKey(f.Number, f.From)] = f
	}
	pos, _ := w.Clock()
	out := RevTrips{Carrier: code, Clock: hhmm(int(pos)), Trips: []RevTrip{}}
	var leg *world.Flight
	market := ""
	switch {
	case flight != "":
		f, err := w.flightToday(code, flight, board)
		if err != nil {
			return nil, err
		}
		leg = &f
		out.What = fmt.Sprintf("%s%s %s-%s", f.Carrier, f.Number, f.From, f.To)
		s.rev.mu.RLock()
		prices := s.rev.prices[code]
		s.rev.mu.RUnlock()
		if bids, ok := prices.Of(f.Number, f.From); ok {
			for g, b := range bids {
				out.BidPrice = append(out.BidPrice, int64(math.Round(b)))
				out.Frames = append(out.Frames, rm.FrameFrom(g))
			}
		}
	case from != "" && to != "":
		market = rm.MarketKey(from, to)
		out.What = "the market " + market
	default:
		return nil, fmt.Errorf("name a flight (flight and board) or a market (from and to)")
	}
	s.rev.mu.RLock()
	prices := s.rev.prices[code]
	s.rev.mu.RUnlock()
	// The day is the last time frame of the booking window, and what is
	// still to come is the part of it after now.
	left := func(f world.Flight) float64 {
		if f.DepMin <= 0 {
			return 0
		}
		return math.Max(0, math.Min(1, (float64(f.DepMin)-pos)/float64(f.DepMin)))
	}
	for _, key := range s.rm.TripKeys(code) {
		_, hops, ok := rm.TripHops(key)
		if !ok {
			continue
		}
		legs := make([]world.Flight, 0, len(hops))
		for _, h := range hops {
			if f, ok := byLeg[rm.FlightKey(h.Number, h.Board)]; ok {
				legs = append(legs, f)
			}
		}
		if len(legs) != len(hops) {
			continue
		}
		first, last := legs[0], legs[len(legs)-1]
		t := RevTrip{From: first.From, To: last.To, Booked: -1, Cabin: rm.TripCabin(key)}
		other := -1 // the leg of the trip that is not the one asked about
		switch {
		case leg != nil:
			at := -1
			for i, f := range legs {
				if f.Number == leg.Number && f.From == leg.From {
					at = i
				}
			}
			if at < 0 {
				continue
			}
			switch {
			case len(legs) == 1:
				t.Kind = "local"
			case at == 0:
				t.Kind, other = "onward", 1
			default:
				t.Kind, other = "inbound", 0
			}
		case rm.MarketKey(first.From, last.To) != market:
			continue
		case len(legs) == 1:
			t.Kind = "nonstop"
		default:
			t.Kind = "connecting"
		}
		names := make([]string, len(legs))
		for i, f := range legs {
			names[i] = fmt.Sprintf("%s%s %s-%s", f.Carrier, f.Number, f.From, f.To)
		}
		t.Trip = strings.Join(names, ", ")
		if len(legs) == 2 {
			t.Via = first.To
		}
		fc := s.rm.Forecast(key, inventory.Influence{}, s.tripFares(code, legs))
		if fc == nil {
			continue
		}
		t.Departures = fc.Departures
		t.Classes = map[string]float64{}
		for _, row := range fc.Curve {
			for c, n := range row {
				if n > 0 {
					t.Record += n
					t.Classes[fc.Classes[c]] += n
				}
			}
		}
		for c, n := range t.Classes {
			t.Classes[c] = math.Round(n*10) / 10
		}
		if fc.Last != nil {
			t.Booked = 0
			for _, row := range fc.Last {
				for _, n := range row {
					t.Booked += n
				}
			}
		}
		demand, revenue := fc.ToCome(0)
		t.Forecast = demand
		if demand > 0 {
			t.Worth = int64(math.Round(revenue / demand))
		}
		day, _ := fc.ToCome(rm.Frames - 1)
		t.ToCome = day * left(first)
		if other >= 0 && t.Worth > 0 {
			// The price of the seat on the other leg is that of the
			// trip's own cabin.
			t.Net = t.Worth - int64(math.Round(prices.In(t.Cabin).Bid(legs[other].Number, legs[other].From, rm.Frames-1)))
		}
		if len(legs) == 1 {
			out.Local += t.Record
		} else {
			out.Connecting += t.Record
		}
		t.Record, t.Forecast, t.ToCome = math.Round(t.Record*10)/10, math.Round(t.Forecast*10)/10, math.Round(t.ToCome*10)/10
		out.Trips = append(out.Trips, t)
	}
	out.Local, out.Connecting = math.Round(out.Local*10)/10, math.Round(out.Connecting*10)/10
	sort.SliceStable(out.Trips, func(i, j int) bool {
		a, b := out.Trips[i], out.Trips[j]
		if (a.Via == "") != (b.Via == "") {
			return a.Via == ""
		}
		if a.Record != b.Record {
			return a.Record > b.Record
		}
		if a.Trip != b.Trip {
			return a.Trip < b.Trip
		}
		return cabins.Higher(a.Cabin, b.Cabin)
	})
	out.Of = len(out.Trips)
	if len(out.Trips) > 80 {
		out.Trips = out.Trips[:80]
	}
	out.Note = "A trip's record holds what was booked on it at each departure, by time frame and by the lowest class on sale for the whole trip. The forecast is that record with each class's bookings over the time it was on sale, and fare adjusted. A trip with fewer than 7 departures has a record and no forecast yet in the network programme."
	return out, nil
}
