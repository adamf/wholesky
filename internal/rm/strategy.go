package rm

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/brand"
)

// An analyst's strategy.
//
// Each flight's limits come from the flight's own record: how many seats
// to hold back from each class for the higher fares still to come, and
// how many bookings to take over the seats for the passengers who will
// not come. An analyst does not set those numbers flight by flight. The
// analyst leans on them: holds back more on a route where a convention
// is in town, overbooks less on the last flight of the night, closes the
// lowest classes on a market that fills at any fare. A Strategy is that
// lean. It is set for all of a carrier's flights, for a market or for 1
// flight, and it stands until it is changed. The booking window of each
// later day is sold under it, and so is the day's own selling.

// Strategy is how a booking window is sold, over what the flight's record
// sets. A field that is not set leaves the record's answer.
type Strategy struct {
	// Protect multiplies the seats held back from each class for the
	// higher fares still to come. 1 is what the record sets. 0 holds
	// nothing back, so the seats go to whoever comes first. 1.5 holds
	// back half as many again.
	Protect *float64 `json:"protect,omitempty"`
	// Overbook multiplies the bookings the main cabin may hold over its
	// seats. 1 is what the record of who came sets. 0 does not overbook.
	// 2 goes twice as far over, up to the most any record is believed.
	// It also makes a carrier that does not overbook do so.
	Overbook *float64 `json:"overbook,omitempty"`
	// Floor is the lowest class sold: the classes under it on the ladder
	// are closed for the whole window. An empty floor sells every class.
	Floor *string `json:"floor,omitempty"`
}

// Empty reports whether the strategy sets nothing.
func (s Strategy) Empty() bool { return s.Protect == nil && s.Overbook == nil && s.Floor == nil }

// over lays the fields that t sets over s.
func (s Strategy) over(t Strategy) Strategy {
	if t.Protect != nil {
		s.Protect = t.Protect
	}
	if t.Overbook != nil {
		s.Overbook = t.Overbook
	}
	if t.Floor != nil {
		s.Floor = t.Floor
	}
	return s
}

// Check reports what is wrong with a strategy's numbers, or nil.
func (s Strategy) Check(ladder []string) error {
	if s.Protect != nil && (*s.Protect < 0 || *s.Protect > 5 || math.IsNaN(*s.Protect)) {
		return fmt.Errorf("protect is from 0 to 5: 1 is what the record sets, 0 holds no seat back")
	}
	if s.Overbook != nil && (*s.Overbook < 0 || *s.Overbook > 5 || math.IsNaN(*s.Overbook)) {
		return fmt.Errorf("overbook is from 0 to 5: 1 is what the record sets, 0 does not overbook")
	}
	if s.Floor != nil && *s.Floor != "" {
		for _, c := range ladder {
			if c == strings.ToUpper(*s.Floor) {
				return nil
			}
		}
		return fmt.Errorf("no class %q on the ladder %s", *s.Floor, strings.Join(ladder, " "))
	}
	return nil
}

// Held is the seats to hold back from a class, given what the record
// holds back.
func (s Strategy) Held(protect float64) float64 {
	if s.Protect == nil {
		return protect
	}
	return protect * *s.Protect
}

// Overbooks reports whether a cabin is overbooked under the strategy,
// given whether its carrier overbooks.
func (s Strategy) Overbooks(carrier bool) bool {
	if s.Overbook == nil {
		return carrier
	}
	return *s.Overbook > 0
}

// Limit is the bookings a cabin of seats may hold, given the limit its
// record of who came sets. It is never under the seats and never over
// the most any record is believed (Over).
func (s Strategy) Limit(seats, optimal int) int {
	if s.Overbook == nil {
		return optimal
	}
	limit := seats + int(math.Round(float64(optimal-seats)**s.Overbook))
	return min(max(limit, seats), seats+int(float64(seats)*Over))
}

// Below reports whether a class is under the strategy's floor on a
// ladder that runs from the highest class to the lowest.
func (s Strategy) Below(class string, ladder []string) bool {
	if s.Floor == nil || *s.Floor == "" {
		return false
	}
	floor := strings.ToUpper(*s.Floor)
	seen := false
	for _, c := range ladder {
		if c == class {
			return seen
		}
		if c == floor {
			seen = true
		}
	}
	return false
}

// Levels leans a ladder that the optimiser made. The cabin's limit is the
// highest class's authorisation. A class's protection is the limit less
// its authorisation, and the strategy multiplies it. A class under the
// floor is authorised nothing. The ladder stays nested.
func (s Strategy) Levels(lv []inventory.Level) []inventory.Level {
	if len(lv) == 0 || (s.Protect == nil && (s.Floor == nil || *s.Floor == "")) {
		return lv
	}
	out := make([]inventory.Level, len(lv))
	copy(out, lv)
	limit := lv[0].Authorized
	classes := make([]string, len(lv))
	for i, l := range lv {
		classes[i] = strings.ToUpper(l.Class)
	}
	for i := 1; i < len(out); i++ {
		held := s.Held(float64(limit - lv[i].Authorized))
		auth := limit - int(math.Round(held))
		auth = min(max(auth, 0), out[i-1].Authorized)
		if s.Below(classes[i], classes) {
			auth = 0
		}
		out[i].Authorized = auth
	}
	return out
}

// Plan is how a carrier's analyst has its flights sold. It holds the
// carrier's strategies: one for all its flights, and others for a
// market or for a flight that stand over it. It also holds the rules of
// the analyst's own (rules.go), the forecaster, and whether the network
// programme prices the legs.
type Plan struct {
	// Name is the analyst's name for the plan.
	Name string   `json:"name,omitempty"`
	All  Strategy `json:"all"`
	// Markets is by market, the 2 airports in order of the alphabet with
	// a dash between: DEN-ORD is both directions.
	Markets map[string]Strategy `json:"markets,omitempty"`
	// Flights is by flight number without its leading zeros, a stroke,
	// and the boarding point: 117/ORD.
	Flights map[string]Strategy `json:"flights,omitempty"`
	// Forecaster is how the carrier reads its flights' records: fare
	// adjusted when empty, or unconstrained, or sales as demand.
	Forecaster string `json:"forecaster,omitempty"`
	// Rules are the analyst's own numbers, each for a scope and for a
	// part of the booking window.
	Rules []Rule `json:"rules,omitempty"`
	// Network says whether the network programme prices the carrier's
	// legs in the booking window, so that a trip over 2 legs is sold by
	// what it is worth less what it displaces. It does when Network is
	// not given. False sells each leg by its own classes alone.
	Network *bool `json:"network,omitempty"`
	// Brands is the ladder of brands that the carrier sells each cabin
	// as (internal/brand). Nil is the default ladder of the carrier's
	// kind. A ladder with no brands sells each class at its fare as filed.
	Brands *brand.Ladder `json:"brands,omitempty"`
	// Awards is the share of the main cabin of each flight that the
	// carrier opens to the awards of its frequent flyer programme, in per
	// cent. Nil is the default of the world.
	Awards *int `json:"awards,omitempty"`

	idx *ruleIndex
}

// MarketKey names a market in both directions.
func MarketKey(a, b string) string {
	a, b = strings.ToUpper(strings.TrimSpace(a)), strings.ToUpper(strings.TrimSpace(b))
	if b < a {
		a, b = b, a
	}
	return a + "-" + b
}

// FlightKey names a flight's leg.
func FlightKey(number, board string) string {
	number = strings.TrimLeft(strings.TrimSpace(number), "0")
	return number + "/" + strings.ToUpper(strings.TrimSpace(board))
}

// For is the strategy a flight is sold under: the carrier's, with the
// market's over it and the flight's over that.
func (p *Plan) For(number, from, to string) Strategy {
	if p == nil {
		return Strategy{}
	}
	s := p.All
	if m, ok := p.Markets[MarketKey(from, to)]; ok {
		s = s.over(m)
	}
	if f, ok := p.Flights[FlightKey(number, from)]; ok {
		s = s.over(f)
	}
	return s
}

// Set lays a strategy's fields over the one a scope has. A scope is ""
// for all the carrier's flights, a market's key or a flight's key.
func (p *Plan) Set(scope string, s Strategy) {
	switch {
	case scope == "":
		p.All = p.All.over(s)
	case strings.Contains(scope, "/"):
		if p.Flights == nil {
			p.Flights = map[string]Strategy{}
		}
		p.Flights[scope] = p.Flights[scope].over(s)
	default:
		if p.Markets == nil {
			p.Markets = map[string]Strategy{}
		}
		p.Markets[scope] = p.Markets[scope].over(s)
	}
}

// Clear takes a scope's strategy away, and reports whether it had one.
func (p *Plan) Clear(scope string) bool {
	switch {
	case scope == "":
		had := !p.All.Empty()
		p.All = Strategy{}
		return had
	case strings.Contains(scope, "/"):
		_, had := p.Flights[scope]
		delete(p.Flights, scope)
		return had
	}
	_, had := p.Markets[scope]
	delete(p.Markets, scope)
	return had
}

// Clone is a copy that shares nothing with the plan.
func (p *Plan) Clone() *Plan {
	if p == nil {
		return &Plan{}
	}
	out := &Plan{Name: p.Name, All: p.All, Forecaster: p.Forecaster}
	if p.Network != nil {
		on := *p.Network
		out.Network = &on
	}
	if p.Brands != nil {
		l := p.Brands.Clone()
		out.Brands = &l
	}
	if p.Awards != nil {
		n := *p.Awards
		out.Awards = &n
	}
	if len(p.Rules) > 0 {
		// Prepare makes each rule's maps anew, so the copy shares none.
		out.Rules = append([]Rule(nil), p.Rules...)
		out.Prepare()
	}
	if len(p.Markets) > 0 {
		out.Markets = make(map[string]Strategy, len(p.Markets))
		for k, v := range p.Markets {
			out.Markets[k] = v
		}
	}
	if len(p.Flights) > 0 {
		out.Flights = make(map[string]Strategy, len(p.Flights))
		for k, v := range p.Flights {
			out.Flights[k] = v
		}
	}
	return out
}

// Scopes is the plan's scopes that have a strategy, the carrier's first,
// then the markets and the flights in order.
func (p *Plan) Scopes() []string {
	if p == nil {
		return nil
	}
	var out []string
	if !p.All.Empty() {
		out = append(out, "")
	}
	var ms, fs []string
	for k := range p.Markets {
		ms = append(ms, k)
	}
	for k := range p.Flights {
		fs = append(fs, k)
	}
	sort.Strings(ms)
	sort.Strings(fs)
	return append(append(out, ms...), fs...)
}

// String says a strategy in words, for a tape.
func (s Strategy) String() string {
	var parts []string
	if s.Protect != nil {
		parts = append(parts, fmt.Sprintf("protection ×%.2f", *s.Protect))
	}
	if s.Overbook != nil {
		if *s.Overbook == 0 {
			parts = append(parts, "no overbooking")
		} else {
			parts = append(parts, fmt.Sprintf("overbooking ×%.2f", *s.Overbook))
		}
	}
	if s.Floor != nil {
		if *s.Floor == "" {
			parts = append(parts, "every class on sale")
		} else {
			parts = append(parts, "nothing sold under "+strings.ToUpper(*s.Floor))
		}
	}
	if len(parts) == 0 {
		return "as the record sets"
	}
	return strings.Join(parts, ", ")
}

// MethodByName is a forecaster by the name an analyst gives it.
func MethodByName(name string) (inventory.Method, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "fare adjusted", "fare-adjusted", "fareadjusted":
		return inventory.FareAdjusted, true
	case "unconstrained":
		return inventory.Unconstrained, true
	case "sales as demand", "sales-as-demand", "salesasdemand":
		return inventory.SalesAsDemand, true
	}
	return inventory.FareAdjusted, false
}

// MethodName is a forecaster's name.
func MethodName(m inventory.Method) string {
	switch m {
	case inventory.Unconstrained:
		return "unconstrained"
	case inventory.SalesAsDemand:
		return "sales as demand"
	}
	return "fare adjusted"
}
