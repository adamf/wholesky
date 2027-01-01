package host

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// A departure as the carrier's revenue management has it: each cabin's
// seats and limit, each class's fare, authorisation and bookings, the
// demand the forecaster still expects, and the price of the next seat.
// It is what an analyst reads before leaning on the optimiser, and what
// a hold on a class or on a cabin's capacity is set against.

// ClassRM is one booking class of a departure.
type ClassRM struct {
	Class string `json:"class"`
	// Fare is the class's fare in the leg's own market, for 1 direction,
	// in cents: the dearest that is no contract's (ClassFares). Zero is a
	// class the carrier files no fare for there.
	Fare int64 `json:"fare"`
	// Authorized is the bookings the class and every class below it may
	// hold, and Optimal what the optimiser set before an analyst's hold.
	// Both are -1 for a class the ladder does not name.
	Authorized int `json:"authorized"`
	Optimal    int `json:"optimal"`
	// Sold is the bookings in the class, and Open how many more it may
	// take now.
	Sold int `json:"sold"`
	Open int `json:"open"`
	// Status is UC when the class is forced closed. Held says the
	// authorisation is an analyst's hold.
	Status string `json:"status,omitempty"`
	Held   bool   `json:"held,omitempty"`
	// ToCome is the bookings the forecaster still expects in the class
	// before departure, Spread their standard deviation, and Value what
	// a seat sold to that demand is worth to the carrier, in cents.
	ToCome float64 `json:"to_come"`
	Spread float64 `json:"spread"`
	Value  float64 `json:"value"`
}

// CabinRM is one cabin of a departure.
type CabinRM struct {
	Cabin string `json:"cabin"`
	// Seats is the cabin's seats and Limit the bookings it may hold.
	// Optimal is the limit before an analyst's hold.
	Seats      int  `json:"seats"`
	Limit      int  `json:"limit"`
	Optimal    int  `json:"optimal"`
	LimitHeld  bool `json:"limit_held,omitempty"`
	Sold       int  `json:"sold"`
	Waitlisted int  `json:"waitlisted,omitempty"`
	// Lowest is the lowest class on sale now, empty when none is.
	Lowest string `json:"lowest"`
	// BidPrice is the price of the cabin's next seat, in cents: what a
	// request must be worth to be sold. Network says the network
	// programme set it. Otherwise it is the value of the cheapest class
	// on sale, or of the highest class when none is.
	BidPrice int64     `json:"bid_price"`
	Network  bool      `json:"network,omitempty"`
	Classes  []ClassRM `json:"classes"`
}

// classFares is each class's fare in a leg's market, for 1 direction, in
// cents: the dearest fare of the class that is no contract's.
func (t *Tenant) classFares(f world.Flight) map[string]int64 {
	return ClassFares(t.tariff, f.Carrier, f.From, f.To)
}

// ClassFares is each class's fare in a market of a tariff, for 1
// direction, in cents: the dearest fare of the class that is no
// contract's. A class that is sold as a round trip has the fare of 1 of
// the 2 directions, which is what a booking in the class pays for the
// leg. Until 30 December 2026 such a class had no fare here, and the desk
// valued its bookings at 0.
func ClassFares(tr fare.Tariff, carrier, from, to string) map[string]int64 {
	out := map[string]int64{}
	if tr == nil {
		return out
	}
	for _, x := range tariff.Filed(tr, carrier, from, to) {
		if len(x.Rule.Sale.Accounts) > 0 {
			continue
		}
		if x.OneWay.Amount > out[x.Class] {
			out[x.Class] = x.OneWay.Amount
		}
	}
	return out
}

// Revenue is a departure as the carrier's revenue management has it now.
// ok is false for a flight the carrier keeps no inventory for.
func (t *Tenant) Revenue(f world.Flight, day time.Time) ([]CabinRM, bool) {
	if t.Inventory == nil {
		return nil, false
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	cabins, ok := t.Inventory.Departure(f.Carrier, f.Number, wire, f.From)
	if !ok {
		return nil, false
	}
	fares := t.classFares(f)
	out := make([]CabinRM, 0, len(cabins))
	for _, c := range cabins {
		v := CabinRM{Cabin: c.Compartment, Seats: c.Seats, Limit: c.Limit, Optimal: c.Optimal, LimitHeld: c.LimitHeld, Sold: c.Sold, Waitlisted: c.Waitlisted}
		forecast := map[string]inventory.ClassDemand{}
		if t.controller != nil && t.controller.Forecast != nil {
			for _, d := range t.controller.Forecast(f.Carrier, f.Number, wire, f.From, c.Compartment, c.Seats) {
				forecast[d.Class] = d
			}
		}
		lowest, top := math.Inf(1), 0.0
		for i, cl := range c.Classes {
			d := forecast[cl.Class]
			row := ClassRM{Class: cl.Class, Fare: fares[cl.Class], Authorized: cl.Authorized, Optimal: cl.Optimal, Sold: cl.Sold, Open: cl.Open,
				Status: cl.Status, Held: cl.Held, ToCome: math.Max(d.Mean-float64(cl.Sold), 0), Spread: d.StdDev, Value: d.Fare}
			if row.Value == 0 {
				row.Value = float64(row.Fare)
			}
			if i == 0 {
				top = row.Value
			}
			if cl.Open > 0 && cl.Authorized >= 0 {
				v.Lowest = cl.Class
				if row.Value > 0 && row.Value < lowest {
					lowest = row.Value
				}
			}
			v.Classes = append(v.Classes, row)
		}
		price := t.BidPrice
		if t.seatPrice != nil {
			price = t.seatPrice
		}
		switch bid, priced := price(f.Carrier, f.Number, wire, f.From, c.Compartment); {
		case priced:
			v.BidPrice, v.Network = int64(math.Round(bid)), true
		case !math.IsInf(lowest, 1):
			v.BidPrice = int64(math.Round(lowest))
		default:
			v.BidPrice = int64(math.Round(top))
		}
		out = append(out, v)
	}
	return out, true
}

// HoldClass holds a class's authorisation on a departure at n bookings,
// over what the optimiser sets. A negative n lifts the hold.
func (t *Tenant) HoldClass(f world.Flight, day time.Time, class string, n int) error {
	if t.Inventory == nil {
		return fmt.Errorf("%s keeps no inventory here", f.Carrier)
	}
	class = strings.ToUpper(strings.TrimSpace(class))
	wire := strings.ToUpper(day.Format("02Jan"))
	cabins, ok := t.Inventory.Departure(f.Carrier, f.Number, wire, f.From)
	if !ok {
		return fmt.Errorf("%s%s from %s is not in the inventory", f.Carrier, f.Number, f.From)
	}
	known := false
	for _, c := range cabins {
		for _, cl := range c.Classes {
			if cl.Class != class || cl.Authorized < 0 {
				continue
			}
			known = true
			// A class holds no more than its cabin can be authorised to
			// hold. Until 31 December 2026 a class of a cabin of 180
			// seats took a hold of 100,000 bookings.
			if n > laws.CabinMost(c.Seats) {
				return fmt.Errorf("class %s of %s%s sells from a cabin of %d seats: a limit of %d is more than a fifth over them", class, f.Carrier, f.Number, c.Seats, n)
			}
		}
	}
	if !known {
		return fmt.Errorf("class %q is not on the ladder of %s%s", class, f.Carrier, f.Number)
	}
	t.Inventory.SetAuthorization(f.Carrier, f.Number, wire, f.From, class, n)
	t.Touch(f.Number, f.From)
	return nil
}

// HoldCabin holds a cabin's authorised capacity on a departure at n
// bookings. A negative n lifts the hold. It answers the cabin's seats.
func (t *Tenant) HoldCabin(f world.Flight, day time.Time, cabin string, n int) (seats int, err error) {
	if t.Inventory == nil {
		return 0, fmt.Errorf("%s keeps no inventory here", f.Carrier)
	}
	cabin = strings.ToUpper(strings.TrimSpace(cabin))
	if cabin == "" {
		cabin = "Y"
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	cabins, ok := t.Inventory.Departure(f.Carrier, f.Number, wire, f.From)
	if !ok {
		return 0, fmt.Errorf("%s%s from %s is not in the inventory", f.Carrier, f.Number, f.From)
	}
	for _, c := range cabins {
		if c.Compartment != cabin {
			continue
		}
		// No hold is believed past a fifth over the seats, which is the
		// most a record of who came is believed.
		if n > laws.CabinMost(c.Seats) {
			return c.Seats, fmt.Errorf("cabin %s of %s%s has %d seats: a limit of %d is more than a fifth over them", cabin, f.Carrier, f.Number, c.Seats, n)
		}
		t.Inventory.SetCapacity(f.Carrier, f.Number, wire, f.From, cabin, n)
		t.Touch(f.Number, f.From)
		return c.Seats, nil
	}
	return 0, fmt.Errorf("%s%s has no cabin %q", f.Carrier, f.Number, cabin)
}

// LiftHolds takes every hold and every forced class status off a
// departure, unless the flight is cancelled: a cancelled flight's
// classes stay closed.
func (t *Tenant) LiftHolds(f world.Flight, day time.Time) {
	if t.Inventory == nil {
		return
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if t.isCancelled(f, day) {
		for _, c := range cabins.Order() {
			t.Inventory.SetCapacity(f.Carrier, f.Number, wire, f.From, c, -1)
		}
		cabins, _ := t.Inventory.Departure(f.Carrier, f.Number, wire, f.From)
		for _, c := range cabins {
			for _, cl := range c.Classes {
				t.Inventory.SetAuthorization(f.Carrier, f.Number, wire, f.From, cl.Class, -1)
			}
		}
		return
	}
	t.Inventory.Lift(f.Carrier, f.Number, wire, f.From)
	t.forcedMu.Lock()
	for _, class := range tariff.Ladder() {
		delete(t.forced, forcedKey(f, wire, class))
	}
	t.forcedMu.Unlock()
	t.Touch(f.Number, f.From)
}

// ForceClass forces the answer that a class of a departure gives a
// request, for a seat of revenue management. With no status the class is
// back on its ladder. The inventory refuses a word that is no reply code
// and no holding code, and the class then keeps what it had.
//
// The carrier remembers the status. A flight that is cancelled has each
// class closed, and when it is reinstated its classes are as the seat
// left them (sales). Until 31 December 2026 a class that a seat had
// closed was open after its flight was cancelled and reinstated.
func (t *Tenant) ForceClass(f world.Flight, day time.Time, class, status string) error {
	if t.Inventory == nil {
		return fmt.Errorf("%s keeps no inventory here", f.Carrier)
	}
	class = strings.ToUpper(strings.TrimSpace(class))
	wire := strings.ToUpper(day.Format("02Jan"))
	if err := t.Inventory.SetOverride(f.Carrier, f.Number, wire, f.From, class, status); err != nil {
		return err
	}
	t.forcedMu.Lock()
	if status == "" {
		delete(t.forced, forcedKey(f, wire, class))
	} else {
		if t.forced == nil {
			t.forced = map[string]string{}
		}
		t.forced[forcedKey(f, wire, class)] = status
	}
	t.forcedMu.Unlock()
	t.Touch(f.Number, f.From)
	return nil
}

// forcedKey names a class of a departure.
func forcedKey(f world.Flight, wire, class string) string {
	return f.Carrier + strings.TrimLeft(f.Number, "0") + "/" + wire + "/" + f.From + "/" + class
}
