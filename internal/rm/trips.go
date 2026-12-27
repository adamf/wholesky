package rm

import (
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/cabins"
)

// The record of whole trips, and the network programme that reads it.
//
// A flight's own record (Cabin) is of everybody on the leg. A traveller
// who flies 2 legs is in the records of both, and neither record says
// where the traveller came from or went on to. So the carrier also keeps
// a record of each whole trip: the trip over 1 leg, which is the leg's
// local travellers, and each trip over 2 legs that it has sold. A trip's
// record is by time frame and by the lowest class on sale for the whole
// trip, as a leg's is, and it is read the same way: unconstrained by the
// time on sale, and fare adjusted. The revenue in it is the fare of the
// whole trip.
//
// The network programme takes its demand from those records. For each
// time frame of the booking window it has, for each trip and class, the
// demand still to come and what a unit of it pays. It has each leg's
// room: the bookings the cabin may take, less what the leg's record
// expects to be booked before the frame. It allocates the room to the
// trips to earn the most (jetway's inventory.DualPrices), and the price
// of a leg in the frame is what one more seat on it would earn. This is
// the deterministic linear programme of network revenue management, run
// at each of the booking window's 16 data collection points.
//
// A trip over 2 legs is then sold by what it is worth to each leg: its
// fare less the price of the other leg. That is displacement-adjusted
// virtual nesting. Belobaba's lecture on origin-destination control
// (MIT OpenCourseWare 16.75J, lecture 20, 2006) gives the method and
// the examples that the tests use.

// Hop is one leg of a trip: a flight number and where it boards.
type Hop struct{ Number, Board string }

// TripKey names a whole trip's record: the carrier and the trip's legs
// in order.
func TripKey(carrier string, hops ...Hop) string {
	parts := make([]string, len(hops))
	for i, h := range hops {
		parts[i] = FlightKey(h.Number, h.Board)
	}
	return carrier + "|" + strings.Join(parts, ">")
}

// cabinMark is between a trip's legs and its cabin in the key of a trip
// that is not of the main cabin.
const cabinMark = "@"

// TripKeyIn names the record of a whole trip in 1 cabin: the carrier,
// the trip's legs in order and the cabin. A trip of the main cabin has
// the key that TripKey gives, so the records that a carrier had keep
// their names.
func TripKeyIn(carrier, cabin string, hops ...Hop) string {
	key := TripKey(carrier, hops...)
	if cabin == "" || cabin == cabins.Main {
		return key
	}
	return key + cabinMark + cabin
}

// TripCabin is the cabin of the trip that a key names.
func TripCabin(key string) string {
	if _, cabin, ok := strings.Cut(key, cabinMark); ok && cabin != "" {
		return cabin
	}
	return cabins.Main
}

// TripHops is the carrier and the legs that a trip's key names.
func TripHops(key string) (carrier string, hops []Hop, ok bool) {
	key, _, _ = strings.Cut(key, cabinMark)
	carrier, rest, ok := strings.Cut(key, "|")
	if !ok || rest == "" {
		return "", nil, false
	}
	for _, leg := range strings.Split(rest, ">") {
		number, board, ok := strings.Cut(leg, "/")
		if !ok {
			return "", nil, false
		}
		hops = append(hops, Hop{number, board})
	}
	return carrier, hops, true
}

// carrierOf is the carrier a record's key names, for a cabin's key or a
// trip's.
func carrierOf(key string) string {
	if i := strings.IndexAny(key, "|/"); i >= 0 {
		return key[:i]
	}
	return key
}

// Top is the fare that a record's revenue is kept in shares of: the
// fare of the highest class, or 1 when there is none. A carrier that
// moves all its fares then does not find its record in yesterday's
// money.
func Top(classes []string, fare func(class string) float64) float64 {
	if len(classes) > 0 {
		if f := fare(classes[0]); f > 0 {
			return f
		}
	}
	return 1
}

// Trip is the record of a whole trip, made empty if there is none.
// classes are the main cabin's booking classes, highest fare first.
func (m *Memory) Trip(key string, classes []string) *Cabin {
	m.mu.RLock()
	key = m.keyed(key)
	c := m.trips[key]
	m.mu.RUnlock()
	if c != nil && same(c.h.Classes, classes) {
		return c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if old := m.trips[key]; old != nil && same(old.h.Classes, classes) {
		return old
	}
	c = &Cabin{h: inventory.NewHistory(classes, Frames)}
	m.dress(c.h, key)
	if m.trips == nil {
		m.trips = map[string]*Cabin{}
	}
	m.trips[key] = c
	return c
}

// PeekTrip is the record of a whole trip, or nil.
func (m *Memory) PeekTrip(key string) *Cabin {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.trips[m.keyed(key)]
}

// TripKeys is the keys of a carrier's trip records, in order.
func (m *Memory) TripKeys(carrier string) []string { return m.tripKeys(strings.ToUpper(carrier)) }

// tripKeys is the keys of a carrier's trip records in order, or of
// every carrier's for "".
func (m *Memory) tripKeys(carrier string) []string {
	m.mu.RLock()
	keys := make([]string, 0, len(m.trips))
	for place := range m.trips {
		// The records of the kind of day in force, each by its key.
		if k, ok := m.ofKind(place); ok && (carrier == "" || strings.HasPrefix(k, carrier+"|")) {
			keys = append(keys, k)
		}
	}
	m.mu.RUnlock()
	sort.Strings(keys)
	return keys
}

// Trips is how many whole trips have a record.
func (m *Memory) Trips() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.trips)
}

// NetLeg is a leg as the network programme has it.
type NetLeg struct {
	Number, Board, Off string
	// Limit is the bookings that the leg's cabin may take: the main
	// cabin's, or those of the cabin that the programme is run for.
	Limit int
}

// TripFares gives each class's fare for a trip over the legs given, in
// cents: the fare of the class that anyone may buy.
type TripFares func(legs []NetLeg) map[string]float64

// Prices is the price of the next seat on each of a carrier's legs at
// each time frame of the booking window, as the network programme gives
// it, in cents.
type Prices struct {
	bid map[string]*[Frames]float64
	// Legs is the legs the programme had, Trips the whole trips with a
	// forecast, and Products the trips by class in the first frame.
	// Priced is the legs that the programme found short of seats in
	// some frame: the trips over the leg wanted more than its room, so
	// the leg has a price there. A leg with seats to spare in every
	// frame has a price of nothing.
	Legs, Trips, Products, Priced int
	// Bound is the most the programme could earn from each frame on, in
	// cents: the value of its dual at the prices.
	Bound [Frames]float64
	Took  time.Duration
	// front is the prices of the legs' cabins in front, by cabin: each
	// cabin has its own programme, over the trips of that cabin (In).
	front map[string]*Prices
}

// In is the prices of 1 cabin of the legs: the prices themselves for
// the main cabin, and nil for a cabin whose trips have no forecast.
func (p *Prices) In(cabin string) *Prices {
	if p == nil || cabin == "" || cabin == cabins.Main {
		return p
	}
	return p.front[cabin]
}

// With is the prices with the prices of 1 cabin in front beside them.
// The prices of the main cabin can be nil: the answer then has the
// prices of the cabins in front alone, and its own legs have no price.
func (p *Prices) With(cabin string, of *Prices) *Prices {
	if of == nil || cabin == "" || cabin == cabins.Main {
		return p
	}
	if p == nil {
		p = &Prices{bid: map[string]*[Frames]float64{}}
	}
	if p.front == nil {
		p.front = map[string]*Prices{}
	}
	p.front[cabin] = of
	return p
}

// Cabins is the cabins in front that have prices, from the front.
func (p *Prices) Cabins() []string {
	var out []string
	if p == nil {
		return out
	}
	for _, c := range cabins.Order() {
		if p.front[c] != nil {
			out = append(out, c)
		}
	}
	return out
}

// Bid is the price of a seat on a leg in a time frame, in cents: 0 for
// a leg the programme did not price.
func (p *Prices) Bid(number, board string, frame int) float64 {
	if p == nil || frame < 0 || frame >= Frames {
		return 0
	}
	if b := p.bid[FlightKey(number, board)]; b != nil {
		return b[frame]
	}
	return 0
}

// Of is a leg's price in each time frame, and whether the programme had
// the leg.
func (p *Prices) Of(number, board string) (bids [Frames]float64, ok bool) {
	if p == nil {
		return bids, false
	}
	b := p.bid[FlightKey(number, board)]
	if b == nil {
		return bids, false
	}
	return *b, true
}

// TripForecast is one whole trip as its record forecasts it.
type TripForecast struct {
	Key  string
	Hops []Hop
	// Classes are the main cabin's classes, and Fares each class's fare
	// for the trip in cents.
	Classes []string
	Fares   []float64
	// Departures is how many departures the record holds.
	Departures int
	// Demand and Value are by time frame and class: the demand that the
	// class adds in the frame, and what a unit of it pays in cents.
	Demand, Value [][]float64
	// Curve is the record's bookings by time frame and class at a
	// departure, and Last what the last departure booked. Last is nil
	// when this run has sold none.
	Curve [][]float64
	Last  [][]int
}

// ToCome is the trip's demand still to come from a time frame on and
// what it pays in all, in cents.
func (t *TripForecast) ToCome(frame int) (demand, revenue float64) {
	for f := max(frame, 0); f < len(t.Demand); f++ {
		for c := range t.Demand[f] {
			demand += t.Demand[f][c]
			revenue += t.Demand[f][c] * t.Value[f][c]
		}
	}
	return demand, revenue
}

// Forecast is a whole trip as its record forecasts it, or nil for a
// trip with no record. fares gives each class's fare for the trip in
// cents.
func (m *Memory) Forecast(key string, in inventory.Influence, fares func(class string) float64) *TripForecast {
	c := m.PeekTrip(key)
	_, hops, ok := TripHops(key)
	if c == nil || !ok {
		return nil
	}
	classes := c.Classes()
	top := Top(classes, fares)
	out := &TripForecast{Key: key, Hops: hops, Classes: classes, Fares: make([]float64, len(classes)), Departures: c.Departures()}
	for i, cl := range classes {
		out.Fares[i] = fares(cl)
	}
	out.Demand, out.Value = c.ByFrame(in, func(class string) float64 { return fares(class) / top })
	for f := range out.Value {
		for i := range out.Value[f] {
			out.Value[f][i] *= top
		}
	}
	out.Curve, out.Last = c.Curve(), c.Last()
	return out
}

// Programme is what the network programme reads beside the records.
type Programme struct {
	// Fares gives each class's fare for a trip.
	Fares TripFares
	// Influence, when set, is an analyst's change to the forecast of the
	// trips over a leg: another reading of the records, or a class's
	// demand multiplied. A trip over 2 legs takes the mean of its 2
	// legs' multipliers.
	Influence func(leg NetLeg) inventory.Influence
}

// Prices runs the network programme for the main cabin of a carrier's
// legs: the price of each leg's next seat at each time frame of the
// booking window. It reads the record of each whole trip over the legs
// that has flown long enough to forecast (Warm departures), and each
// leg's own record for the bookings expected before a frame. It answers
// nil when no trip has a forecast.
func (m *Memory) Prices(carrier string, legs []NetLeg, pr Programme) *Prices {
	return m.PricesIn(carrier, cabins.Main, legs, pr)
}

// PricesIn is Prices for 1 cabin of the legs: the programme over the
// records of the whole trips in that cabin, with each leg's room in that
// cabin. The cabins of an aircraft share no seat, so each cabin has a
// programme of its own.
func (m *Memory) PricesIn(carrier, cabin string, legs []NetLeg, pr Programme) *Prices {
	if m == nil || pr.Fares == nil || len(legs) == 0 {
		return nil
	}
	if cabin == "" {
		cabin = cabins.Main
	}
	started := time.Now()
	carrier = strings.ToUpper(carrier)
	at := make(map[string]int, len(legs))
	for i, l := range legs {
		at[FlightKey(l.Number, l.Board)] = i
	}
	// Each leg's room at each frame: the bookings it may take, less
	// what its record expects to hold by then.
	room := make([][Frames]float64, len(legs))
	for i, l := range legs {
		booked := 0.0
		var curve [][]float64
		if cab := m.Peek(Key(carrier, l.Number, l.Board, cabin)); cab != nil && cab.Learned() {
			curve = cab.Curve()
		}
		for g := 0; g < Frames; g++ {
			room[i][g] = max(float64(l.Limit)-booked, 0)
			if curve != nil {
				for _, n := range curve[g] {
					booked += n
				}
			}
		}
	}
	type product struct {
		legs         []string
		demand, paid [Frames]float64 // from each frame on
	}
	var products []product
	trips := 0
	for _, key := range m.tripKeys(carrier) {
		if TripCabin(key) != cabin {
			continue
		}
		_, hops, ok := TripHops(key)
		rec := m.PeekTrip(key)
		if !ok || rec == nil || !rec.Learned() {
			continue
		}
		over := make([]NetLeg, 0, len(hops))
		names := make([]string, 0, len(hops))
		for _, h := range hops {
			i, ok := at[FlightKey(h.Number, h.Board)]
			if !ok {
				break
			}
			over = append(over, legs[i])
			names = append(names, FlightKey(h.Number, h.Board))
		}
		if len(over) != len(hops) {
			continue // a leg of the trip is not flown today
		}
		fares := pr.Fares(over)
		classes := rec.Classes()
		fare := func(class string) float64 { return fares[class] }
		top := Top(classes, fare)
		var in inventory.Influence
		if pr.Influence != nil {
			in = meanInfluence(pr.Influence, over)
		}
		demand, value := rec.ByFrame(in, func(class string) float64 { return fares[class] / top })
		any := false
		for c := range classes {
			p := product{legs: names}
			var d, r float64
			for g := Frames - 1; g >= 0; g-- {
				d += demand[g][c]
				r += demand[g][c] * value[g][c] * top
				p.demand[g], p.paid[g] = d, r
			}
			if d > 0 && r > 0 {
				products = append(products, p)
				any = true
			}
		}
		if any {
			trips++
		}
	}
	if trips == 0 {
		return nil
	}
	out := &Prices{bid: make(map[string]*[Frames]float64, len(legs)), Legs: len(legs), Trips: trips}
	// The legs and the products are the same in every frame, so the
	// network is made once and its names are read once. The legs are in
	// the order of their names, which is the order that the descent
	// steps them in.
	names := make([]string, 0, len(at))
	for key := range at {
		names = append(names, key)
		out.bid[key] = &[Frames]float64{}
	}
	sort.Strings(names)
	leg := make([]int, len(names))
	for i, key := range names {
		leg[i] = at[key]
	}
	uses := make([][]string, len(products))
	for k := range products {
		uses[k] = products[k].legs
	}
	net := inventory.NewDualNetwork(names, uses)
	capacity := make([]float64, len(names))
	fare, demand := make([]float64, len(products)), make([]float64, len(products))
	var last []float64
	for g := 0; g < Frames; g++ {
		for i := range names {
			capacity[i] = room[leg[i]][g]
		}
		// A product with nothing to come from the frame on has a demand
		// of 0, and takes no part.
		selling := 0
		for k := range products {
			p := &products[k]
			fare[k], demand[k] = 0, 0
			if p.demand[g] > 0 && p.paid[g] > 0 {
				fare[k], demand[k] = p.paid[g]/p.demand[g], p.demand[g]
				selling++
			}
		}
		if g == 0 {
			out.Products = selling
		}
		// The first frame is priced from nothing. Each later frame is the
		// same network with a little less room and a little less to come,
		// and is priced from the frame before.
		bids, bound := net.Prices(capacity, fare, demand, last, last != nil)
		last = bids
		out.Bound[g] = bound
		for i, key := range names {
			out.bid[key][g] = bids[i]
		}
	}
	for _, b := range out.bid {
		for _, v := range b {
			if v > 0 {
				out.Priced++
				break
			}
		}
	}
	out.Took = time.Since(started)
	return out
}

// meanInfluence is the influence on a trip over the legs given: the
// first leg's reading of the record, and the mean of the legs' demand
// multipliers.
func meanInfluence(of func(NetLeg) inventory.Influence, legs []NetLeg) inventory.Influence {
	ins := make([]inventory.Influence, len(legs))
	any := false
	for i, l := range legs {
		ins[i] = of(l)
		any = any || ins[i].Demand != nil
	}
	out := inventory.Influence{Method: ins[0].Method}
	if !any {
		return out
	}
	out.Demand = func(frame int, class string) float64 {
		sum := 0.0
		for _, in := range ins {
			m := 1.0
			if in.Demand != nil {
				m = in.Demand(frame, class)
			}
			sum += m
		}
		return sum / float64(len(ins))
	}
	return out
}
