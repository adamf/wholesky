package airline

// The dispatch desk of a carrier, as the server gives it.
//
// Each flight has a dispatch release before it leaves: its route, its
// alternate, each part of its fuel and its weights against the limits of
// the aircraft. A carrier sets 2 things about its releases, each with a
// lever of operations: the minutes of holding fuel that each flight
// carries over its rules (extrafuel), and whether a flight carries fuel
// for the next leg of its aircraft from an airport where the fuel is
// cheaper (tanker). GET /carrier/{carrier}/dispatch gives the desk: the
// policy, the day so far, the release of 1 flight in full, and the money
// of a policy before the seat sets it.

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// Release is the dispatch release of a flight. A weight is in kilograms
// and a time in minutes.
type Release struct {
	Flight string `json:"flight"`
	Board  string `json:"board"`
	To     string `json:"to"`
	Type   string `json:"type,omitempty"`
	// Released is the time at which the desk released the flight. It is
	// empty for a flight that the desk has not released yet: the release
	// is then what the desk would give now, and it can change.
	Released string `json:"released,omitempty"`
	// Rules is the rules that the fuel follows.
	Rules string `json:"rules"`
	// RouteMin is the minutes of the route in the air, with the minutes of
	// a route around an airspace.
	RouteMin int `json:"route_min"`
	// Alternate is the alternate, and AlternateKM the great circle to it
	// from the destination. AlternateRequired says the rules require an
	// alternate with the day's weather at the destination, and
	// AlternateWhy the reason. A flight carries fuel to its alternate when
	// the rules require one.
	Alternate         string `json:"alternate,omitempty"`
	AlternateKM       int    `json:"alternate_km,omitempty"`
	AlternateRequired bool   `json:"alternate_required"`
	AlternateWhy      string `json:"alternate_why,omitempty"`
	// The parts of the fuel. ExtraKg is the carrier's extra minutes
	// (ExtraMin), and TankerKg the fuel for the next leg. BlockKg is the
	// total at the gate. CarryKg is the part of TripKg that the weight of
	// the alternate, extra and tanker fuel costs.
	TaxiKg        int `json:"taxi_kg"`
	TripKg        int `json:"trip_kg"`
	ContingencyKg int `json:"contingency_kg"`
	AlternateKg   int `json:"alternate_kg"`
	ReserveKg     int `json:"final_reserve_kg"`
	ExtraKg       int `json:"extra_kg"`
	ExtraMin      int `json:"extra_min"`
	TankerKg      int `json:"tanker_kg"`
	BlockKg       int `json:"block_kg"`
	CarryKg       int `json:"carry_kg"`
	// HoldMin is the minutes that the flight can hold at its destination
	// before it must leave for its alternate. EnduranceMin is the time
	// that its fuel lasts from the take-off.
	HoldMin      int `json:"hold_min"`
	EnduranceMin int `json:"endurance_min"`
	// The weights and the limits of the aircraft. TanksKg is the fuel that
	// the tanks hold.
	ZeroFuelKg    int `json:"zero_fuel_kg"`
	TakeOffKg     int `json:"takeoff_kg"`
	LandingKg     int `json:"landing_kg"`
	MaxZeroFuelKg int `json:"max_zero_fuel_kg"`
	MaxTakeOffKg  int `json:"max_takeoff_kg"`
	MaxLandingKg  int `json:"max_landing_kg"`
	TanksKg       int `json:"tanks_kg"`
	// Passengers is the passengers of the plan and CargoKg the cargo that
	// the flight carries. CargoLeftKg and BagsLeftKg are what it leaves
	// behind to be within its limits. Over is each limit that it is still
	// over.
	Passengers  int      `json:"passengers"`
	CargoKg     int      `json:"cargo_kg"`
	CargoLeftKg int      `json:"cargo_left_kg,omitempty"`
	BagsLeftKg  int      `json:"bags_left_kg,omitempty"`
	Over        []string `json:"over,omitempty"`
	// TankerInKg is the fuel that the leg before carried for this flight.
	// TankerSaving is what the fuel for the next leg saves, in cents: its
	// price at the next airport less its price and the price of the fuel
	// that carries it at this one. FuelCost is the price of the fuel that
	// the flight takes at its gate, in cents.
	TankerInKg   int   `json:"tanker_in_kg,omitempty"`
	TankerSaving int64 `json:"tanker_saving,omitempty"`
	FuelCost     int64 `json:"fuel_cost"`
	// AirHoldMin is the minutes that the flight held in the air, and flew
	// to its alternate, when its destination took no landing. Landed is
	// the airport where it landed in place of its own.
	AirHoldMin int    `json:"air_hold_min,omitempty"`
	Landed     string `json:"landed,omitempty"`
	// Text is the release in 1 line.
	Text string `json:"text"`
}

// Line is the release in 1 line, for the board.
func (r Release) Line() string {
	alt := "no alternate"
	if r.Alternate != "" {
		alt = fmt.Sprintf("alternate %s %d km", r.Alternate, r.AlternateKM)
		if r.AlternateRequired {
			alt += " (required: " + r.AlternateWhy + ")"
		} else {
			alt += " (not required)"
		}
	} else if r.AlternateRequired {
		alt += " (required: " + r.AlternateWhy + ")"
	}
	line := fmt.Sprintf("%s · route %d min · fuel %d kg", alt, r.RouteMin, r.BlockKg)
	if r.ExtraKg > 0 {
		line += fmt.Sprintf(", %d extra", r.ExtraKg)
	}
	if r.TankerKg > 0 {
		line += fmt.Sprintf(", %d for the next leg", r.TankerKg)
	}
	line += fmt.Sprintf(" · take-off %.1f t of %.1f t", float64(r.TakeOffKg)/1000, float64(r.MaxTakeOffKg)/1000)
	if r.CargoLeftKg > 0 || r.BagsLeftKg > 0 {
		line += fmt.Sprintf(" · leaves %d kg of cargo and %d kg of bags", r.CargoLeftKg, r.BagsLeftKg)
	}
	if len(r.Over) > 0 {
		line += " · over: " + strings.Join(r.Over, ", ")
	}
	return line
}

// DispatchPolicy is what a carrier has set for its releases.
type DispatchPolicy struct {
	// ExtraMin is the minutes of holding fuel that each flight carries
	// over its rules. Tanker says a flight carries fuel for the next leg
	// of its aircraft when that saves money.
	ExtraMin int  `json:"extra_min"`
	Tanker   bool `json:"tanker"`
}

// DispatchDay is the releases of a carrier's flights of the day under a
// policy, in numbers. A weight is in kilograms and money in cents.
type DispatchDay struct {
	Policy DispatchPolicy `json:"policy"`
	// Flights is the flights that fly. Required is those whose rules
	// require an alternate with the day's weather, and Carried those that
	// carry fuel to one.
	Flights  int `json:"flights"`
	Required int `json:"alternate_required"`
	Carried  int `json:"alternate_carried"`
	// BlockKg is the fuel at the gate of all the flights, BurnKg the fuel
	// that they burn, and FuelCost its price where each flight takes it.
	BlockKg  int64 `json:"block_kg"`
	BurnKg   int64 `json:"burn_kg"`
	FuelCost int64 `json:"fuel_cost"`
	// ExtraKg is the fuel of the carrier's extra minutes, and CarryKg the
	// fuel that the flights burn to carry fuel.
	ExtraKg int64 `json:"extra_kg"`
	CarryKg int64 `json:"carry_kg"`
	// Tankered is the flights that carry fuel for the next leg, TankerKg
	// that fuel, and TankerSaving what it saves.
	Tankered     int   `json:"tankered"`
	TankerKg     int64 `json:"tanker_kg"`
	TankerSaving int64 `json:"tanker_saving"`
	// LeftBehind is the flights that leave cargo or bags behind,
	// CargoLeftKg and BagsLeftKg what they leave, and Over the flights
	// that are still over a limit: most often the fuel that the tanks
	// hold.
	LeftBehind  int   `json:"left_behind"`
	CargoLeftKg int64 `json:"cargo_left_kg"`
	BagsLeftKg  int64 `json:"bags_left_kg"`
	Over        int   `json:"over"`
	// Held is the flights that held in the air for a destination that took
	// no landing, and Diverted those that went to their alternate.
	Held     int `json:"held"`
	Diverted int `json:"diverted"`
}

// DispatchTrial is the money of a policy before the seat sets it: the day
// under the policy in force and under the policy that is tried, each
// worked out for all the flights of the day that fly. Saving is the fuel
// cost in force less the fuel cost of the trial, in cents: it is negative
// when the trial costs more.
type DispatchTrial struct {
	InForce DispatchDay `json:"in_force"`
	Trial   DispatchDay `json:"trial"`
	Saving  int64       `json:"saving"`
	Text    string      `json:"text"`
}

// DispatchView is a carrier's dispatch desk.
type DispatchView struct {
	Carrier string `json:"carrier"`
	// Policy is the policy in force, and PolicyText the same in words.
	Policy     DispatchPolicy `json:"policy"`
	PolicyText string         `json:"policy_text"`
	// Day is the releases of the flights that have left, or that the desk
	// has released.
	Day DispatchDay `json:"day"`
	// Releases is the releases that have something to say: an alternate
	// that the rules require, payload left behind, a limit that the flight
	// is over, fuel for the next leg, or a hold in the air. It has 200 at
	// most: the flights that held in the air, then the flights that leave
	// payload or are over a limit, then the others, each group in the
	// order of the flights' times.
	Releases []Release `json:"releases"`
	// Flight is the release of the flight that the request names.
	Flight *Release `json:"flight,omitempty"`
	// Trial is the money of the policy that the request names.
	Trial *DispatchTrial `json:"trial,omitempty"`
}

// DispatchQuery is what a request for the dispatch desk names.
type DispatchQuery struct {
	// Flight and Board name 1 flight, for its release in full.
	Flight, Board string
	// Extra and Tanker name a policy to try. A nil field is the policy in
	// force.
	Extra  *int
	Tanker *bool
}

// Dispatcher is a world that releases its flights.
type Dispatcher interface {
	Dispatch(carrier string, q DispatchQuery) (DispatchView, error)
}

// dispatch is GET /carrier/{carrier}/dispatch. It changes nothing, so it
// needs no seat. The query names a flight (flight, board) for its release
// in full, and a policy to try (extra as minutes, tanker as on or off).
func (s *Server) dispatch(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	d, ok := s.view().(Dispatcher)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no dispatch desks"))
		return
	}
	q := DispatchQuery{Flight: strings.ToUpper(r.URL.Query().Get("flight")), Board: strings.ToUpper(r.URL.Query().Get("board"))}
	if v := r.URL.Query().Get("extra"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			fail(w, http.StatusBadRequest, fmt.Errorf("extra is a count of minutes"))
			return
		}
		q.Extra = &n
	}
	switch v := strings.ToLower(r.URL.Query().Get("tanker")); v {
	case "":
	case "on", "off":
		on := v == "on"
		q.Tanker = &on
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("tanker is on or off"))
		return
	}
	v, err := d.Dispatch(strings.ToUpper(r.PathValue("carrier")), q)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, v)
}
