package sim

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The fuel part of a fare (docs/business.md, "The fuel part of a fare").
//
// The fares of the world are fitted to the Consumer Airfare Report of
// April 2025 to March 2026, and the price of fuel is that of the world's
// day. A carrier puts the difference into its fares. The rule has 4
// parts, and this file is the 1 place that works it out.
//
//   - The price. A carrier compares what it pays for a gallon today with
//     what carriers paid in the months of the fares. What it pays is the
//     mean price of jet fuel over the 60 days to today, less what its
//     hedges pay it for each gallon that it burns. It counts the
//     difference in whole steps of 15 cents a gallon, toward 0.
//   - The amount. The fuel part of 1 flight is the steps, times the fuel
//     that the carrier's own fleet burns for a passenger over that
//     distance, times the share that the carrier passes on.
//   - The form. Each fare of the flight has the amount in it, the same
//     for each class. No carrier of the world files it apart from the
//     fare, as an airline does with the fee YQ on an international
//     ticket.
//   - The choice. The share is the carrier's own, and the lever
//     fuelfares of the pricing department sets it.
//
// The tariff asks for the amount when it files a fare (tariff.Synthetic,
// Fuel). Each system that prices a ticket reads the tariff.

const (
	// fareFuel is the mean, over the months of the fares, of the index
	// that a carrier pays on, in dollars a gallon. A test works it out
	// again from the record.
	fareFuel = 2.12
	// fuelStep is 1 step of the price, in dollars a gallon. The step of
	// the surcharge tables of Japan Airlines and All Nippon Airways is
	// 1,000 yen a barrel. At the 158.44 yen for a dollar of the notice of
	// December 2026 that is 6.31 dollars a barrel of 42 gallons, and 15.0
	// cents a gallon.
	fuelStep = 0.15
	// fareLoad is the share of the seats that are full in the months of
	// the fares: the load that the calibration fills the world to. The
	// fuel of a seat over it is the fuel of a passenger.
	fareLoad = 0.82
	// maxFuelShare is the most that the lever takes, in per cent.
	maxFuelShare = 200
	// autopilotFuelShare is the share of the change in the cost of fuel
	// that a carrier on autopilot carries in its prices: all of it. The
	// new sales of United, Delta and American carried the rise of 2026 in
	// 7 or 8 weeks (docs/business.md).
	autopilotFuelShare = 1.0
)

// seatFuel is the fuel that a carrier's fleet burns for a seat on 1
// flight, in gallons: fixed for each departure, and perKM for each
// kilometre of the great circle.
type seatFuel struct {
	fixed, perKM float64
}

// seatFuels works out the fuel of a seat for each carrier of a schedule,
// and under the empty code for the schedule as 1 fleet. The burn of a
// flight is a line in its distance (fuel.Burn), so a carrier's figure is
// the sum of the lines of its flights over their seats and over their
// seat-kilometres.
func seatFuels(flights []world.Flight) map[string]seatFuel {
	type sum struct{ fixed, seats, perKM, seatKM float64 }
	sums := map[string]*sum{}
	add := func(code string, f world.Flight) {
		x := sums[code]
		if x == nil {
			x = &sum{}
			sums[code] = x
		}
		fixed := fuel.Burn(f.Equipment, f.Seats, 0)
		x.fixed += fixed
		x.seats += float64(f.Seats)
		x.perKM += fuel.Burn(f.Equipment, f.Seats, f.KM) - fixed
		x.seatKM += float64(f.Seats) * float64(f.KM)
	}
	for _, f := range flights {
		if f.Seats <= 0 || f.KM <= 0 {
			continue
		}
		// The carrier that sells a flight buys its fuel.
		add(f.Carrier, f)
		add("", f)
	}
	out := map[string]seatFuel{}
	for code, x := range sums {
		out[code] = seatFuel{fixed: fuel.Gallons(x.fixed / x.seats), perKM: fuel.Gallons(x.perKM / x.seatKM)}
	}
	return out
}

// passengerGallons is the fuel that a carrier burns for a passenger on 1
// flight of a length, in gallons: the fuel of a seat over the load of the
// months of the fares. A carrier with no flight in this world has the
// figure of the world's whole schedule.
func (e *economy) passengerGallons(carrier string, km int) float64 {
	sf, ok := e.seatFuel[carrier]
	if !ok {
		sf = e.seatFuel[""]
	}
	return (sf.fixed + sf.perKM*float64(km)) / fareLoad
}

// paidFuel is what a carrier pays for a gallon on a day, as it was
// worked out with a count of hedges and a count of shocks to the market.
type paidFuel struct {
	day, hedges, shocks int
	price               float64
}

// fuelPaid is what a carrier pays for a gallon on a day, in dollars,
// before the differential of a region and the charge of a station: the
// index, less what the carrier's hedges pay it that day for each gallon
// that it burns. A hedge settles against the index (fuel.Hedge.Settle),
// so a swap on all of a carrier's fuel leaves it the swap's price. The
// premium of an option is not in it. The answer of a day is kept: the
// tariff asks for it with each fare that it files.
func (e *economy) fuelPaid(carrier string, day int) float64 {
	e.mu.Lock()
	hedges := len(e.hedges[carrier])
	was, ok := e.paid[carrier]
	e.mu.Unlock()
	shocks := len(e.fuel.Shocks())
	if ok && was.day == day && was.hedges == hedges && was.shocks == shocks {
		return was.price
	}
	e.mu.Lock()
	hs := append([]fuel.Hedge(nil), e.hedges[carrier]...)
	burn := e.burn[carrier]
	e.mu.Unlock()
	price := e.fuelIndex(day)
	if burn > 0 {
		var settled float64
		for _, h := range hs {
			settled += h.Settle(e.fuel, day)
		}
		price -= settled / burn
	}
	e.mu.Lock()
	e.paid[carrier] = paidFuel{day, len(hs), shocks, price}
	e.mu.Unlock()
	return price
}

// fuelSteps is the whole steps between what a carrier pays for a gallon
// on a day and the index of the months of the fares. It is under 0 when
// the carrier pays less than carriers paid in those months. A difference
// of less than 1 step is no step.
func (e *economy) fuelSteps(carrier string, day int) int {
	return int((e.fuelPaid(carrier, day) - fareFuel) / fuelStep)
}

// fuelShare is the share that a carrier passes on, and whether a lever
// set it.
func (s *Sim) fuelShare(carrier string) (share float64, own bool) {
	carrier = strings.ToUpper(carrier)
	if s.commerce != nil {
		s.commerce.mu.RLock()
		share, own = s.commerce.fuelShare[carrier]
		s.commerce.mu.RUnlock()
	}
	if !own {
		share = autopilotFuelShare
	}
	return share, own
}

// fuelPart is the fuel part of a carrier's fares of 1 flight of a length
// today, in cents. It is a whole number of dollars, as each fare of the
// world is. It is the tariff's Fuel.
func (s *Sim) fuelPart(carrier string, km int) int64 {
	if s.econ == nil {
		return 0
	}
	share, _ := s.fuelShare(carrier)
	steps := s.econ.fuelSteps(strings.ToUpper(carrier), int(s.dayOf(carrier)))
	dollars := share * float64(steps) * fuelStep * s.econ.passengerGallons(carrier, km)
	return int64(math.Round(dollars)) * 100
}

// The travellers of a market when the price of fuel moves each fare.
//
// A traveller will pay up to a sum that is measured from the lowest
// regular fare of the market (market.Draw). The half of the leisure
// travellers who will pay the most pay 1.2 times that fare. That curve
// is the choice among the fares of 1 market as they are filed. It is not
// the answer of the travellers to a price that each carrier raises. Until
// 30 December 2026 the world used it for both: the lowest regular fare
// was that of the months of the fares, and each fare had the fuel part
// over it. At 9 steps a fare of 1,000 miles had 21 dollars more, which
// is 13 % of the lowest regular fare of 165 dollars. A network carrier
// files class V at 1.06 times that fare. Of 100 leisure travellers, 81
// will pay class V with no part, and 52 with it.
//
// The study that InterVISTAS made for the International Air Transport
// Association in 2007 has the answer of the count of travellers to a
// price by how wide the change is (docs/research/rm-fares.md, 4.8): an
// elasticity of -1.4 for the fares of 1 route, -0.8 for each route of a
// country, and -0.6 for a group of countries. In the third quarter of
// 2022 United paid 3.81 dollars for a gallon. Its revenue for a seat-mile
// was more than 25 % over 2019 and its flights were 87.1 % full, a point
// fuller (airwaysmag.com, 19 October 2022).
//
// So the world has 2 parts:
//
//   - The fare from which a traveller's money is measured has the fuel
//     part of the market in it (marketFuel). A carrier that carries more
//     than that part is over the market, and its travellers answer as
//     they answer any dear fare. A carrier that carries less is under it.
//   - The count of the travellers of the market falls with the price, by
//     fuelElasticity (fuelDemand).
//
// The fuel part of the market does not read the lever of any carrier. It
// is what the carriers of the market carry at the rule of the autopilot,
// each with its hedges and its own fleet, as a mean by their seats.

// fuelElasticity is the elasticity of the count of a market's travellers
// to a price that each carrier of each market moves: the study's figure
// for each route of a country. The price of fuel moves the fares of more
// than 1 country, and the study has -0.6 for that. The world uses the
// figure that loses more travellers: a carrier's hedges and its lever
// make the change uneven.
const fuelElasticity = -0.8

// rulePart is the fuel part that a carrier's fares of 1 flight of a
// length carry at the rule of the autopilot on a day of the fuel market,
// in dollars: its own steps of that day, with its hedges, times the fuel
// of its own fleet for a passenger. The carrier's lever is not in it.
func (s *Sim) rulePart(carrier string, km, day int) float64 {
	steps := s.econ.fuelSteps(strings.ToUpper(carrier), day)
	return autopilotFuelShare * float64(steps) * fuelStep * s.econ.passengerGallons(carrier, km)
}

// marketFuel is the fuel part of the fares of a market between 2 airports
// when each carrier follows the rule of the autopilot, in cents and in
// whole dollars. It is the mean of the parts of the carriers that fly
// the market nonstop, by their seats (rulePart). A market that no carrier
// flies nonstop has the part of the home carrier of its origin. A market
// with neither, and a flight of a length with no market, has the part of
// a carrier with no hedge and the fleet of the world's whole schedule.
// No lever of a carrier is in it.
//
// The part of a market is of the UTC day of the world for each of its
// carriers. A traveller compares the carriers of a market at 1 moment,
// so a market has 1 amount, also when 2 of its carriers are in 2
// operating days. A carrier's own fares have the part of its own
// operating day (fuelPart).
func (s *Sim) marketFuel(o, d string, km int) int64 {
	if s.econ == nil {
		return 0
	}
	day := int(s.utcDay())
	var sum, n float64
	if s.commerce != nil {
		a, b := o, d
		if a > b {
			a, b = b, a
		}
		by := s.commerce.seats[a+"/"+b]
		codes := make([]string, 0, len(by))
		for code := range by {
			codes = append(codes, code)
		}
		// The sum is made in 1 order, so that 2 machines have 1 amount.
		sort.Strings(codes)
		for _, code := range codes {
			sum += s.rulePart(code, km, day) * float64(by[code])
			n += float64(by[code])
		}
		if home := s.commerce.home[o]; n == 0 && home != "" {
			sum, n = s.rulePart(home, km, day), 1
		}
	}
	if n == 0 {
		// A carrier with no code has no hedge, and the fleet of the
		// world's whole schedule.
		sum, n = s.rulePart("", km, day), 1
	}
	return int64(math.Round(sum/n)) * 100
}

// fareWithFuel is the fare from which a traveller's money is measured: a
// market's lowest regular fare of the months of the fares, base, with the
// fuel part of the market. A part under 0 takes no more than half of the
// fare, as in the tariff.
func fareWithFuel(base, part int64) int64 {
	return base + max(part, -(base/200)*100)
}

// fuelCount is the count of a market's travellers at a fuel part, against
// their count with no part. The price is the mean fare that travellers
// pay in the market: the lowest regular fare times the tariff's mix
// ratio. The count is that price with the part over the price without
// it, to the power of fuelElasticity.
func fuelCount(base, part int64) float64 {
	if base <= 0 {
		return 1
	}
	mean := float64(base) * tariff.MixRatio()
	return math.Pow(1+float64(fareWithFuel(base, part)-base)/mean, fuelElasticity)
}

// fuelDemand is fuelCount for a market of the world: what the fuel part
// of the market does to the count of the travellers who consider a
// flight between 2 airports.
func (s *Sim) fuelDemand(o, d string, km int) float64 {
	if s.econ == nil || s.tariff == nil {
		return 1
	}
	if direct := s.tariff.Distance(o, d); direct > 0 {
		km = direct
	}
	return fuelCount(s.tariff.BaseFare(o, d, km), s.marketFuel(o, d, km))
}

// evFuelFare is a carrier's share of the fuel, changed: each machine
// prices with it.
const evFuelFare = "fuel-fare"

type fuelFareBody struct {
	Share float64 `json:"share"`
	// Clear says that the carrier goes back to the rule of the autopilot.
	Clear bool `json:"clear,omitempty"`
}

// setFuelShare puts a carrier's share on this machine. With clear the
// carrier has the rule of the autopilot again.
func (s *Sim) setFuelShare(carrier string, share float64, clear bool) {
	carrier = strings.ToUpper(carrier)
	s.commerce.mu.Lock()
	defer s.commerce.mu.Unlock()
	if clear {
		delete(s.commerce.fuelShare, carrier)
		return
	}
	s.commerce.fuelShare[carrier] = math.Max(0, math.Min(maxFuelShare/100.0, share))
}

// fuelSharesNow is each share that a lever set, for the state file and
// for a machine that joins late.
func (s *Sim) fuelSharesNow() map[string]float64 {
	if s.commerce == nil {
		return nil
	}
	s.commerce.mu.RLock()
	defer s.commerce.mu.RUnlock()
	if len(s.commerce.fuelShare) == 0 {
		return nil
	}
	out := make(map[string]float64, len(s.commerce.fuelShare))
	for code, v := range s.commerce.fuelShare {
		out[code] = v
	}
	return out
}

// actFuelFares is the lever fuelfares of the pricing department. count is
// the per cent of the change in the cost of fuel that the carrier's
// prices carry. status off is none of it, and status clear is the rule of
// the autopilot again.
func (s *Sim) actFuelFares(code string, a airline.Action) (string, error) {
	if s.econ == nil || s.commerce == nil {
		return "", fmt.Errorf("this world keeps no economy")
	}
	body := fuelFareBody{}
	// A count and a status are 2 answers. Until 31 December 2026 the lever
	// took the status and dropped the count.
	if strings.TrimSpace(a.Status) != "" && a.Count != 0 {
		return "", fmt.Errorf("the fuelfares lever takes count, or status off, or status clear, and not a count with a status: the count was %d and the status %q", a.Count, a.Status)
	}
	switch status := strings.ToLower(strings.TrimSpace(a.Status)); {
	case status == "clear":
		body.Clear = true
	case status == "off":
		body.Share = 0
	case status != "":
		return "", fmt.Errorf("status is off or clear")
	case a.Count < 1 || a.Count > maxFuelShare:
		return "", fmt.Errorf("count is the per cent of the change in the cost of fuel that your prices carry, from 1 to %d: status off is none of it, and status clear is the rule of the autopilot", maxFuelShare)
	default:
		body.Share = float64(a.Count) / 100
	}
	code = strings.ToUpper(code)
	s.setFuelShare(code, body.Share, body.Clear)
	raw, _ := json.Marshal(body)
	s.publish(worldEvent{Kind: evFuelFare, Carrier: code, Body: raw})
	s.saveState()
	return "the fuel part of your prices is now: " + s.fuelFareOf(code).Text, nil
}

// fuelPolicyText is a carrier's policy for the fuel part, for the audit.
func (s *Sim) fuelPolicyText(code string) string {
	share, own := s.fuelShare(code)
	switch {
	case !own:
		return fmt.Sprintf("%.0f %% of the fuel, the rule of the autopilot", 100*share)
	case share == 0:
		return "off"
	}
	return fmt.Sprintf("%.0f %% of the fuel", 100*share)
}

// tapeFuelFares tells each carrier that a seat holds when the new day has
// another count of steps for it than the day before. The fuel part of its
// prices changed at midnight, and each price that is worked out from now
// on has the new part.
func (s *Sim) tapeFuelFares() {
	if s.Airline == nil {
		return
	}
	day := int(s.utcDay())
	for code := range s.Tenants {
		was, now := s.econ.fuelSteps(code, day-1), s.econ.fuelSteps(code, day)
		if _, held := s.Airline.Seat(code); !held || was == now {
			continue
		}
		v := s.fuelFareOf(code)
		s.Airline.Emit(code, "pricing", fmt.Sprintf("What you pay for fuel went from %d steps to %d over the months of the fares, and your prices follow from today. %s", was, now, v.Text), v)
	}
}

// fuelFareLengths are the lengths of a flight, in miles, at which a view
// gives the fuel part.
var fuelFareLengths = []int{250, 500, 1000, 1500, 2500, 5000}

// fuelFarePart is the fuel part of a carrier's price of 1 flight of a
// length.
type fuelFarePart struct {
	Miles int `json:"miles"`
	// Gallons is the fuel that the carrier burns for a passenger on the
	// flight.
	Gallons float64 `json:"gallons"`
	// Cents is the fuel part of the flight: each fare of the flight has
	// it.
	Cents int64 `json:"cents"`
	// Market is the fuel part of a flight of that length for a carrier
	// with no hedge at the rule of the autopilot, in cents. The fuel part
	// of a market is the mean of what its carriers carry at that rule,
	// each with its hedges (marketFuel). What a traveller will pay is
	// measured from the lowest regular fare with it.
	Market int64 `json:"market_cents"`
}

// fuelFareView is a carrier's fuel part for the tools and the page.
type fuelFareView struct {
	// Share is the share of the change in the cost of fuel that the
	// carrier's prices carry: 1 is all of it and 0 is none. Default says
	// that no lever set it: it is the rule of the autopilot.
	Share   float64 `json:"share"`
	Default bool    `json:"default"`
	// Policy is the policy as the audit has it.
	Policy string `json:"policy"`
	// Index is the mean price of jet fuel over the 60 days to today. Paid
	// is what the carrier pays: the index less what its hedges pay it for
	// each gallon that it burns. FareMonths is the mean of the index in
	// the months of the fares. Step is 1 step of the price. Each is in
	// dollars a gallon. Steps is the whole steps from FareMonths to Paid.
	Index      float64 `json:"index"`
	Paid       float64 `json:"paid"`
	FareMonths float64 `json:"fare_months"`
	Step       float64 `json:"step"`
	Steps      int     `json:"steps"`
	// Parts is the fuel part of a flight of each length.
	Parts []fuelFarePart `json:"parts"`
	// Text says the whole in 1 line.
	Text string `json:"text"`
}

// fuelFareOf is a carrier's fuel part now.
func (s *Sim) fuelFareOf(code string) fuelFareView {
	code = strings.ToUpper(code)
	var v fuelFareView
	day := int(s.dayOf(code))
	share, own := s.fuelShare(code)
	v.Share, v.Default = share, !own
	v.Policy = s.fuelPolicyText(code)
	v.Index, v.Paid, v.FareMonths, v.Step, v.Steps = round2(s.econ.fuelIndex(day)), round2(s.econ.fuelPaid(code, day)), fareFuel, fuelStep, s.econ.fuelSteps(code, day)
	for _, miles := range fuelFareLengths {
		km := int(math.Round(float64(miles) / milesPerKM))
		v.Parts = append(v.Parts, fuelFarePart{Miles: miles, Gallons: math.Round(s.econ.passengerGallons(code, km)*10) / 10, Cents: s.fuelPart(code, km), Market: s.marketFuel("", "", km)})
	}
	at := v.Parts[2]
	v.Text = fmt.Sprintf("%s. You pay $%.2f a gallon over 60 days, and carriers paid $%.2f in the months of the fares: %d steps of %.0f cents. A fare of %s miles has $%d of fuel in it, and the part of a carrier with no hedge is $%d.",
		v.Policy, v.Paid, v.FareMonths, v.Steps, 100*fuelStep, thousands(at.Miles), at.Cents/100, at.Market/100)
	return v
}

// thousands writes a whole number with a comma at each thousand.
func thousands(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return fmt.Sprintf("%d,%03d", n/1000, n%1000)
}

// fuelFaresView is the fuel part of each carrier's prices, for the
// world's list of fares.
func (s *Sim) fuelFaresView() map[string]any {
	if s.econ == nil {
		return nil
	}
	day := int(s.utcDay())
	carriers := map[string]any{}
	for code := range s.carriers {
		v := s.fuelFareOf(code)
		carriers[code] = map[string]any{"share": v.Share, "default": v.Default, "paid": v.Paid, "steps": v.Steps, "cents_at_1000_miles": v.Parts[2].Cents}
	}
	// The fuel part of a flight of 1,000 miles for a carrier with no hedge
	// at the rule of the autopilot.
	market := s.marketFuel("", "", int(math.Round(float64(fuelFareLengths[2])/milesPerKM)))
	return map[string]any{"index": round2(s.econ.fuelIndex(day)), "fare_months": fareFuel, "step": fuelStep, "market_cents_at_1000_miles": market, "carriers": carriers}
}

// fuelLevel is what a carrier's fuel part does to its level against its
// rivals in a market, as a part of its multiplier: its fuel part less the
// mean fuel part of the market's seats, over its lowest regular fare. A
// market whose carriers pass the same amount on has 0 for each: nobody
// goes to another carrier for a rise that each carrier makes.
func (s *Sim) fuelLevel(carrier, a, b string, by map[string]int) float64 {
	km := s.tariff.Distance(a, b)
	var sum, n float64
	for code, seats := range by {
		sum += float64(s.fuelPart(code, km)) * float64(seats)
		n += float64(seats)
	}
	lowest := float64(s.tariff.BaseFare(a, b, km)) * tariff.Level(carrier)
	return (float64(s.fuelPart(carrier, km)) - sum/n) / lowest
}
