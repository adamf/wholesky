// Package brand is the ladder of fare brands that a carrier sells each
// cabin as: a basic fare, a standard fare and a flexible fare, each with
// a price and with what it includes.
//
// The structure of a brand is jetway's (pkg/fare): a code, a name, a tier
// and features. This package has what is made up. A carrier's ladder, its
// prices and what each brand includes are the world's own. So is the
// rule that ties a brand to the fares that the tariff files.
//
// A booking class has 1 fare as the tariff files it. A brand's fare for
// the class is that fare plus the brand's step. A step is a share of the
// market's lowest regular fare, which is the fare of class V. A brand of
// step 0 is the fare as filed. So a step is the same amount of money for
// each class of a market, and it grows with the length of the market.
package brand

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/equipment"
)

// What a brand says about a change of the booking, and about a refund.
const (
	// AsFiled leaves the rule of the class's own fare.
	AsFiled = ""
	// ChangesFree lets the passenger change the booking for no fee, and
	// ChangesNone lets the passenger change nothing.
	ChangesFree = "free"
	ChangesNone = "none"
	// RefundYes gives the fare back when the passenger cancels, and
	// RefundNo keeps it.
	RefundYes = "yes"
	RefundNo  = "no"
)

// The services of a brand, as jetway's features name them. Bag, Seat
// and Priority are the codes of the carriers' price lists
// (internal/extras).
const (
	Bag      = "BAG"
	Seat     = "SEA"
	Priority = "PRI"
	Refund   = "REFUND"
	Change   = "CHANGE"
)

// Lowest is the booking class whose fare is a market's lowest regular
// fare. A step is a share of that fare.
const Lowest = "V"

// SeatRequest is the special service request with which a booking asks
// for a seat chosen in advance. A passenger whose brand has no seat in
// its price pays the carrier's price for the seat. Travelport's public
// list of the codes has RQST as "seat in request". docs/business.md has
// the page.
const SeatRequest = "RQST"

// Brand is 1 rung of a carrier's ladder.
type Brand struct {
	// Code is the brand's code, in capital letters, and Name its name.
	Code string `json:"code"`
	Name string `json:"name,omitempty"`
	// Step is the brand's price over the fare as filed, as a share of
	// the market's lowest regular fare. -0.2 is a fifth of that fare
	// under the fare as filed. The brand of step 0 is the fare as filed.
	Step float64 `json:"step"`
	// Classes is the booking classes that the brand is filed on, as 1
	// word: KLVSN. Empty is each class of the cabin.
	Classes string `json:"classes,omitempty"`
	// Refund and Changes say what the brand's fare allows, over the rule
	// of the class: RefundYes or RefundNo, ChangesFree or ChangesNone.
	// Empty leaves the rule of the class.
	Refund  string `json:"refund,omitempty"`
	Changes string `json:"changes,omitempty"`
	// NoSeat says that the brand is sold with no seat chosen in advance:
	// the passenger pays the carrier's price for one.
	NoSeat bool `json:"no_seat,omitempty"`
	// Bags is the checked bags that the brand's price includes. Nil
	// leaves the carrier's price list to say. 0 includes none, also
	// where the price list includes a bag in the fare.
	Bags *int `json:"bags,omitempty"`
	// Priority says that the brand includes boarding first.
	Priority bool `json:"priority,omitempty"`
	// Miles multiplies the miles that a member of the carrier's
	// programme earns on the brand. Nil is 1.
	Miles *float64 `json:"miles,omitempty"`
}

// Ladder is a carrier's brands by cabin (F, C or Y), the lowest first. A
// cabin with no brands sells each class at its fare as filed.
type Ladder map[string][]Brand

func bags(n int) *int          { return &n }
func miles(x float64) *float64 { return &x }

// The default ladder of a carrier that has not set one. Each number is
// the world's own. No public page gives the price of a brand as a share
// of a fare. docs/business.md has what was read and how the steps were
// set.
const (
	// BasicStep and FlexStep are the steps of the 2 brands beside the
	// fare as filed.
	BasicStep = -0.15
	FlexStep  = 2.00
	// basicClasses is the classes that the basic brand is filed on: those
	// that need 14 days of advance purchase or more.
	basicClasses = "KLVSN"
	// flexClasses is the classes that the flexible brand is filed on:
	// each class of the main cabin under full fare, which is flexible as
	// filed.
	flexClasses = "BMHQKLVSN"
)

// Default is the ladder of a carrier that has not set one. A network
// carrier and a low-cost carrier sell the main cabin as 3 brands. An
// ultra-low-cost carrier sells each service apart, and has no ladder.
func Default(carrier string) Ladder {
	if equipment.ModelOf(carrier) == equipment.UltraLowCost {
		return Ladder{}
	}
	return Ladder{"Y": {
		{Code: "BASIC", Name: "Basic", Step: BasicStep, Classes: basicClasses, Refund: RefundNo, Changes: ChangesNone, NoSeat: true, Bags: bags(0), Miles: miles(0)},
		{Code: "MAIN", Name: "Main"},
		{Code: "FLEX", Name: "Flex", Step: FlexStep, Classes: flexClasses, Refund: RefundYes, Changes: ChangesFree, Bags: bags(1), Priority: true, Miles: miles(1.4)},
	}}
}

// Cabin is the compartment of a booking class as a ladder names it: F,
// C or Y.
func Cabin(class string) string {
	switch strings.ToUpper(class) {
	case "F", "A", "P":
		return "F"
	case "J", "C", "D", "I", "Z":
		return "C"
	}
	return "Y"
}

// For is the brands that sell a booking class, the lowest first. A class
// of a cabin with no ladder has none.
func (l Ladder) For(class string) []Brand {
	var out []Brand
	for _, b := range l[Cabin(class)] {
		if b.Sold(class) {
			out = append(out, b)
		}
	}
	return out
}

// Of is the brand of a cabin by its code.
func (l Ladder) Of(cabin, code string) (Brand, bool) {
	for _, b := range l[strings.ToUpper(cabin)] {
		if strings.EqualFold(b.Code, code) {
			return b, true
		}
	}
	return Brand{}, false
}

// Find is a brand by its code in any cabin.
func (l Ladder) Find(code string) (Brand, bool) {
	for _, cabin := range l.Cabins() {
		if b, ok := l.Of(cabin, code); ok {
			return b, true
		}
	}
	return Brand{}, false
}

// Cabins is the cabins that have brands, in the order F, C, Y.
func (l Ladder) Cabins() []string {
	var out []string
	for _, c := range []string{"F", "C", "Y"} {
		if len(l[c]) > 0 {
			out = append(out, c)
		}
	}
	return out
}

// Empty reports whether no cabin has a brand.
func (l Ladder) Empty() bool { return len(l.Cabins()) == 0 }

// Clone is a copy that shares nothing with the ladder.
func (l Ladder) Clone() Ladder {
	if l == nil {
		return nil
	}
	out := Ladder{}
	for cabin, brands := range l {
		cp := make([]Brand, len(brands))
		for i, b := range brands {
			if b.Bags != nil {
				b.Bags = bags(*b.Bags)
			}
			if b.Miles != nil {
				b.Miles = miles(*b.Miles)
			}
			cp[i] = b
		}
		out[cabin] = cp
	}
	return out
}

// SetStep gives a brand of a cabin another step, and keeps the ladder in
// the order of its steps. It reports whether the cabin has the brand.
func (l Ladder) SetStep(cabin, code string, step float64) bool {
	cabin = strings.ToUpper(cabin)
	found := false
	for i := range l[cabin] {
		if strings.EqualFold(l[cabin][i].Code, code) {
			l[cabin][i].Step, found = step, true
		}
	}
	sort.SliceStable(l[cabin], func(i, j int) bool { return l[cabin][i].Step < l[cabin][j].Step })
	return found
}

// The bounds of a ladder.
const (
	// MaxBrands is the most brands of a cabin.
	MaxBrands = 5
	// MinStep and MaxStep bound a step. The lowest class of the tariff is
	// filed at 0.8 of the lowest regular fare, so a step of -0.5 leaves a
	// fare over nothing.
	MinStep = -0.5
	MaxStep = 4.0
)

// Check reports the first thing wrong with a ladder, or nil. classes is
// the booking classes of the tariff. A cabin that has brands has from 1
// to MaxBrands of them, each with its own code and its own mark, in the
// order of their steps, and no 2 at 1 step. 1 of them has step 0 and is
// filed on each class: the fare as filed. A step is from MinStep to
// MaxStep.
func (l Ladder) Check(classes []string) error {
	for cabin, brands := range l {
		if Cabin(cabin) != cabin {
			return fmt.Errorf("a ladder is by cabin, F, C or Y, and %q is none of them", cabin)
		}
		if len(brands) > MaxBrands {
			return fmt.Errorf("cabin %s has %d brands, and the most is %d", cabin, len(brands), MaxBrands)
		}
		seen, marks, base := map[string]bool{}, map[string]string{}, 0
		for i, b := range brands {
			switch {
			case b.Code == "" || b.Code != strings.ToUpper(b.Code) || strings.ContainsAny(b.Code, " /"):
				return fmt.Errorf("a brand's code is 1 word in capital letters, and cabin %s has %q", cabin, b.Code)
			case len(b.Code) < 2 || len(b.Code) > 10:
				return fmt.Errorf("the code %s has %d letters, and a brand's code has from 2 to 10", b.Code, len(b.Code))
			case seen[b.Code]:
				return fmt.Errorf("cabin %s has the brand %s 2 times", cabin, b.Code)
			case math.IsNaN(b.Step) || b.Step < MinStep || b.Step > MaxStep:
				return fmt.Errorf("the step of %s is %.2f, and a step is from %.1f to %.1f of the lowest regular fare", b.Code, b.Step, MinStep, MaxStep)
			case i > 0 && b.Step <= brands[i-1].Step:
				return fmt.Errorf("%s at %.2f is not over %s at %.2f: the brands of a cabin are in the order of their steps, and no 2 have 1 step", b.Code, b.Step, brands[i-1].Code, brands[i-1].Step)
			case b.Refund != AsFiled && b.Refund != RefundYes && b.Refund != RefundNo:
				return fmt.Errorf("the refund of %s is %q: yes, no, or empty for the rule of the class", b.Code, b.Refund)
			case b.Changes != AsFiled && b.Changes != ChangesFree && b.Changes != ChangesNone:
				return fmt.Errorf("the changes of %s are %q: free, none, or empty for the rule of the class", b.Code, b.Changes)
			case b.Bags != nil && (*b.Bags < 0 || *b.Bags > 3):
				return fmt.Errorf("%s includes %d bags, and a brand includes from 0 to 3", b.Code, *b.Bags)
			case b.Miles != nil && (math.IsNaN(*b.Miles) || *b.Miles < 0 || *b.Miles > 5):
				return fmt.Errorf("%s multiplies the miles by %.2f, and the multiplier is from 0 to 5", b.Code, *b.Miles)
			}
			if other, dup := marks[b.Mark()]; dup {
				return fmt.Errorf("%s and %s begin with the same 2 letters, and a fare basis code has those 2 letters for the brand", other, b.Code)
			}
			seen[b.Code], marks[b.Mark()] = true, b.Code
			for _, c := range b.Classes {
				ok := false
				for _, known := range classes {
					ok = ok || (known == string(c) && Cabin(known) == cabin)
				}
				if !ok {
					return fmt.Errorf("%s is filed on class %c, which is no class of cabin %s", b.Code, c, cabin)
				}
			}
			if b.Step == 0 {
				base++
				if b.Classes != "" {
					return fmt.Errorf("%s has step 0 and is the fare as filed, so it is filed on each class of the cabin", b.Code)
				}
			}
		}
		if len(brands) > 0 && base == 0 {
			return fmt.Errorf("cabin %s has no brand of step 0: 1 brand is the fare as filed", cabin)
		}
	}
	return nil
}

// Sold reports whether the brand is filed on a booking class.
func (b Brand) Sold(class string) bool {
	return b.Classes == "" || strings.Contains(b.Classes, strings.ToUpper(class))
}

// Base reports whether the brand is the fare as filed.
func (b Brand) Base() bool { return b.Step == 0 }

// Amount is the brand's fare for a class, in cents: the class's fare as
// filed plus the step.
func (b Brand) Amount(filed, lowest int64) int64 { return filed + b.StepCents(lowest) }

// StepCents is the brand's step in a market, in cents: its share of the
// market's lowest regular fare, rounded to a whole dollar.
func (b Brand) StepCents(lowest int64) int64 {
	return int64(math.Round(b.Step*float64(lowest)/100)) * 100
}

// Mark is the 2 letters that a fare basis code has for the brand.
func (b Brand) Mark() string {
	if len(b.Code) < 2 {
		return b.Code
	}
	return b.Code[:2]
}

// Basis is the fare basis code of the brand's fare, from the code of the
// fare as filed. The brand of step 0 keeps the code. Another brand adds
// its mark: KA14 is KA14BA for a brand BASIC.
func (b Brand) Basis(filed string) string {
	if b.Base() {
		return filed
	}
	return filed + b.Mark()
}

// Rule is the rule of the brand's fare, from the rule of the fare as
// filed.
func (b Brand) Rule(r fare.Rule) fare.Rule {
	switch b.Refund {
	case RefundYes:
		r.Refundable = true
	case RefundNo:
		r.Refundable = false
	}
	switch b.Changes {
	case ChangesFree:
		r.ChangeFee, r.NoChanges = fare.Money{}, false
	case ChangesNone:
		r.ChangeFee, r.NoChanges = fare.Money{}, true
	}
	return r
}

// Earns is the multiplier of the miles that a member earns on the brand.
func (b Brand) Earns() float64 {
	if b.Miles == nil {
		return 1
	}
	return *b.Miles
}

// Allowance is the brand's free baggage allowance as a ticket prints it,
// 0PC or 1PC, or "" where the brand leaves it to the carrier's price
// list.
func (b Brand) Allowance() string {
	if b.Bags == nil {
		return ""
	}
	return strconv.Itoa(*b.Bags) + "PC"
}

// Fare is the brand as jetway's fare engine has a brand: the code, the
// name, the tier, the allowance, and each service with how the brand has
// it.
func (b Brand) Fare(carrier, cabin string, tier int) fare.Brand {
	out := fare.Brand{Carrier: carrier, Code: b.Code, Name: b.Name, Cabin: cabin, Tier: tier, Baggage: b.Allowance()}
	add := func(service string, a fare.Application, text string) {
		out.Features = append(out.Features, fare.Feature{Service: service, Application: a, Text: text})
	}
	switch {
	case b.Bags == nil:
	case *b.Bags == 0:
		add(Bag, fare.Chargeable, "a checked bag for the carrier's price")
	default:
		add(Bag, fare.Included, fmt.Sprintf("%d checked bags in the price", *b.Bags))
	}
	if b.NoSeat {
		add(Seat, fare.Chargeable, "a seat chosen in advance for the carrier's price")
	} else {
		add(Seat, fare.Included, "a seat chosen in advance")
	}
	if b.Priority {
		add(Priority, fare.Included, "boarding first")
	}
	switch b.Refund {
	case RefundYes:
		add(Refund, fare.Included, "the fare back on a cancellation")
	case RefundNo:
		add(Refund, fare.NotOffered, "no refund")
	}
	switch b.Changes {
	case ChangesFree:
		add(Change, fare.Included, "a change for no fee")
	case ChangesNone:
		add(Change, fare.NotOffered, "no change")
	}
	return out
}

// Brands is the ladder as jetway's fare engine has brands, for a
// carrier: each cabin's brands with their tiers, from 1.
func (l Ladder) Brands(carrier string) []fare.Brand {
	var out []fare.Brand
	for _, cabin := range l.Cabins() {
		for i, b := range l[cabin] {
			out = append(out, b.Fare(carrier, cabin, i+1))
		}
	}
	return out
}

// Gives is what a brand includes, in words.
func (b Brand) Gives() string {
	var parts []string
	switch b.Refund {
	case RefundYes:
		parts = append(parts, "refund")
	case RefundNo:
		parts = append(parts, "no refund")
	}
	switch b.Changes {
	case ChangesFree:
		parts = append(parts, "free changes")
	case ChangesNone:
		parts = append(parts, "no changes")
	}
	if b.NoSeat {
		parts = append(parts, "no seat in advance")
	}
	if b.Bags != nil {
		parts = append(parts, fmt.Sprintf("%d bags", *b.Bags))
	}
	if b.Priority {
		parts = append(parts, "boards first")
	}
	if b.Miles != nil {
		parts = append(parts, fmt.Sprintf("miles ×%.2g", *b.Miles))
	}
	if len(parts) == 0 {
		return "the fare as filed"
	}
	return strings.Join(parts, ", ")
}

// String is the ladder in words, for a lever's answer and a tape: each
// cabin's brands with their steps.
func (l Ladder) String() string {
	if l.Empty() {
		return "no brands: each class sells at its fare as filed"
	}
	var cabins []string
	for _, cabin := range l.Cabins() {
		var parts []string
		for _, b := range l[cabin] {
			step := "the fare as filed"
			if !b.Base() {
				step = fmt.Sprintf("%+.2f of the lowest regular fare", b.Step)
			}
			on := ""
			if b.Classes != "" {
				on = " on " + b.Classes
			}
			parts = append(parts, fmt.Sprintf("%s at %s%s", b.Code, step, on))
		}
		cabins = append(cabins, "cabin "+cabin+": "+strings.Join(parts, ", "))
	}
	return strings.Join(cabins, "; ")
}
