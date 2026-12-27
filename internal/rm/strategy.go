package rm

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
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
	// Overflow is the share of the seats that the record expects empty
	// in the cabins in front that the main cabin may sell over its own
	// seats. 0 sells none of them, which is what a carrier does when the
	// strategy does not say. 1 sells each of them. The airport seats
	// those passengers in front. It is of the main cabin alone.
	Overflow *float64 `json:"overflow,omitempty"`
}

// Empty reports whether the strategy sets nothing.
func (s Strategy) Empty() bool {
	return s.Protect == nil && s.Overbook == nil && s.Floor == nil && s.Overflow == nil
}

// Overflows is the seats that a main cabin may sell over its own on the
// empty seats in front, given the seats that the record expects empty
// there.
func (s Strategy) Overflows(empty float64) int {
	if s.Overflow == nil || *s.Overflow <= 0 || empty <= 0 {
		return 0
	}
	// A record weighs its departures, so a count of whole seats can be a
	// hair under the whole number.
	return int(*s.Overflow*empty + 1e-6)
}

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
	if t.Overflow != nil {
		s.Overflow = t.Overflow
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
	if s.Overflow != nil && (*s.Overflow < 0 || *s.Overflow > 1 || math.IsNaN(*s.Overflow)) {
		return fmt.Errorf("overflow is from 0 to 1: the share of the seats expected empty in front that the main cabin may sell")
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
	// Cabins is the strategies for 1 cabin: by the scope, an at sign and
	// the cabin's code. "@C" is business on each flight, "DEN-ORD@W" is
	// premium economy on a market, and "117/ORD@Y" is the main cabin of a
	// flight. A strategy for a cabin stands over each strategy with no
	// cabin (ForCabin).
	Cabins map[string]Strategy `json:"cabins,omitempty"`
	// Upgrades is the carrier's offer of a seat in a higher cabin for a
	// price (cabins.go). Nil is the offer of the carrier's kind.
	Upgrades *Upgrades `json:"upgrades,omitempty"`
	// Oversold is what the airport does with a passenger whose cabin has
	// no seat (cabins.go). Empty is OversoldUpThenDown.
	Oversold string `json:"oversold,omitempty"`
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

// ForCabin is the strategy that a cabin of a flight is sold under: the
// strategy of the flight (For) as it stands for the cabin (In), with
// the strategies for the cabin over it. Of those the carrier's is first,
// then the market's, then the flight's. A strategy for a cabin therefore
// stands over each strategy with no cabin, field by field.
func (p *Plan) ForCabin(number, from, to, cabin string) Strategy {
	s := p.For(number, from, to).In(cabin)
	if p == nil || cabin == "" || len(p.Cabins) == 0 {
		return s
	}
	for _, scope := range []string{"", MarketKey(from, to), FlightKey(number, from)} {
		if c, ok := p.Cabins[CabinScope(scope, cabin)]; ok {
			s = s.over(c)
		}
	}
	return s
}

// In is a strategy with no cabin as it stands for 1 cabin. Its overbook
// and its overflow are of the main cabin: a carrier overbooks a cabin in
// front only by a strategy for that cabin. Its protect and its floor are
// of each cabin. A floor names a class, so it closes classes in the
// cabin of that class alone.
func (s Strategy) In(cabin string) Strategy {
	if cabin != "" && cabin != cabins.Main {
		s.Overbook, s.Overflow = nil, nil
	}
	return s
}

// CabinScope is a scope for 1 cabin: the scope, an at sign and the
// cabin's code. A scope with no cabin is itself.
func CabinScope(scope, cabin string) string {
	cabin = strings.ToUpper(strings.TrimSpace(cabin))
	if cabin == "" {
		return scope
	}
	return scope + "@" + cabin
}

// ScopeCabin divides a scope into its part with no cabin and its cabin,
// which is "" for a scope of each cabin.
func ScopeCabin(scope string) (base, cabin string) {
	base, cabin, _ = strings.Cut(scope, "@")
	return base, cabin
}

// Set lays a strategy's fields over the one a scope has. A scope is ""
// for all the carrier's flights, a market's key or a flight's key, and
// each of those with a cabin (CabinScope).
func (p *Plan) Set(scope string, s Strategy) {
	switch {
	case strings.Contains(scope, "@"):
		if p.Cabins == nil {
			p.Cabins = map[string]Strategy{}
		}
		p.Cabins[scope] = p.Cabins[scope].over(s)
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
	case strings.Contains(scope, "@"):
		_, had := p.Cabins[scope]
		delete(p.Cabins, scope)
		return had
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
	out := &Plan{Name: p.Name, All: p.All, Forecaster: p.Forecaster, Oversold: p.Oversold}
	if p.Upgrades != nil {
		u := *p.Upgrades
		out.Upgrades = &u
	}
	if len(p.Cabins) > 0 {
		out.Cabins = make(map[string]Strategy, len(p.Cabins))
		for k, v := range p.Cabins {
			out.Cabins[k] = v
		}
	}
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
	var ms, fs, cs []string
	for k := range p.Markets {
		ms = append(ms, k)
	}
	for k := range p.Flights {
		fs = append(fs, k)
	}
	for k := range p.Cabins {
		cs = append(cs, k)
	}
	sort.Strings(ms)
	sort.Strings(fs)
	sort.Strings(cs)
	return append(append(append(out, ms...), fs...), cs...)
}

// Of is the strategy that a scope has, as it was set: with no other
// scope laid under it.
func (p *Plan) Of(scope string) Strategy {
	switch {
	case p == nil:
		return Strategy{}
	case strings.Contains(scope, "@"):
		return p.Cabins[scope]
	case scope == "":
		return p.All
	case strings.Contains(scope, "/"):
		return p.Flights[scope]
	}
	return p.Markets[scope]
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
	if s.Overflow != nil {
		if *s.Overflow == 0 {
			parts = append(parts, "no main cabin seat sold on the empty seats in front")
		} else {
			parts = append(parts, fmt.Sprintf("the main cabin sells %.2f of the seats expected empty in front", *s.Overflow))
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
