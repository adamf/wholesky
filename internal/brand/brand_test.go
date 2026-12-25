package brand

import (
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/fare"
)

var classes = []string{"F", "J", "C", "D", "Y", "B", "M", "H", "Q", "K", "L", "V", "S", "N"}

func usd(cents int64) fare.Money { return fare.Money{Amount: cents, Currency: "USD"} }

// A brand's fare is the class's fare as filed plus the step, and a step
// is a share of the market's lowest regular fare, rounded to a whole
// dollar. The lowest regular fare is 183.00 and class K is filed at
// 228.00. A step of -0.2 is -36.60, which is -37 dollars: the brand's
// fare is 191.00. A step of 1.75 is 320.25, which is 320 dollars: 548.00.
// A step of 0 is the fare as filed.
func TestABrandsFareIsTheClassFareAndTheStep(t *testing.T) {
	for _, c := range []struct {
		step        float64
		cents, want int64
	}{{-0.2, -3700, 19100}, {1.75, 32000, 54800}, {0, 0, 22800}, {0.0027, 0, 22800}, {0.003, 100, 22900}} {
		b := Brand{Code: "X", Step: c.step}
		if got := b.StepCents(18300); got != c.cents {
			t.Errorf("a step of %v of 183.00 is %d cents, want %d", c.step, got, c.cents)
		}
		if got := b.Amount(22800, 18300); got != c.want {
			t.Errorf("class K at 228.00 with a step of %v is %d cents, want %d", c.step, got, c.want)
		}
	}
}

// The default ladder of a network carrier has 3 brands in the main
// cabin, in the order of their steps, and no other cabin has brands. An
// ultra-low-cost carrier has no ladder. Basic is filed on the 5 classes
// that need 14 days of advance purchase or more, and Flex on each class
// of the main cabin under full fare.
func TestTheDefaultLadder(t *testing.T) {
	l := Default("UA")
	if err := l.Check(classes); err != nil {
		t.Fatal(err)
	}
	if got := l.Cabins(); len(got) != 1 || got[0] != "Y" || len(l["Y"]) != 3 {
		t.Fatalf("the default ladder has the cabins %v with %d brands in Y", got, len(l["Y"]))
	}
	codes := func(class string) string {
		var out []string
		for _, b := range l.For(class) {
			out = append(out, b.Code)
		}
		return strings.Join(out, " ")
	}
	for class, want := range map[string]string{"Y": "MAIN", "B": "MAIN FLEX", "Q": "MAIN FLEX", "K": "BASIC MAIN FLEX", "N": "BASIC MAIN FLEX", "J": "", "F": ""} {
		if got := codes(class); got != want {
			t.Errorf("class %s is sold as %q, want %q", class, got, want)
		}
	}
	basic, _ := l.Of("Y", "basic")
	flex, _ := l.Find("FLEX")
	main, _ := l.Of("y", "MAIN")
	if basic.Step != BasicStep || flex.Step != FlexStep || !main.Base() || basic.Base() {
		t.Errorf("the steps are %v, %v and %v", basic.Step, main.Step, flex.Step)
	}
	if !basic.NoSeat || main.NoSeat || flex.NoSeat || *basic.Bags != 0 || main.Bags != nil || *flex.Bags != 1 || !flex.Priority || main.Priority {
		t.Errorf("what the brands include: %+v %+v %+v", basic, main, flex)
	}
	if basic.Earns() != 0 || main.Earns() != 1 || flex.Earns() != 1.4 {
		t.Errorf("the miles of the 3 brands are ×%v, ×%v and ×%v, want 0, 1 and 1.4", basic.Earns(), main.Earns(), flex.Earns())
	}
	if got := Default("NK"); !got.Empty() || got.String() != "no brands: each class sells at its fare as filed" {
		t.Errorf("an ultra-low-cost carrier has the ladder %v", got)
	}
	if _, ok := l.Of("C", "FLEX"); ok {
		t.Error("the business cabin has a FLEX brand")
	}
	if _, ok := l.Find("PLUS"); ok {
		t.Error("the ladder has a PLUS brand")
	}
}

// A brand's rule is the rule of the class, with what the brand says of a
// refund and of a change laid over it. Class K as filed cannot be
// refunded and has a change fee of 125.00.
func TestABrandsRule(t *testing.T) {
	filed := fare.Rule{AdvancePurchaseDays: 14, ChangeFee: usd(12500)}
	l := Default("UA")
	basic, _ := l.Find("BASIC")
	main, _ := l.Find("MAIN")
	flex, _ := l.Find("FLEX")
	if r := basic.Rule(filed); r.Refundable || !r.NoChanges || r.ChangeFee.Amount != 0 || r.AdvancePurchaseDays != 14 {
		t.Errorf("Basic on K: %+v", r)
	}
	if r := main.Rule(filed); r.Refundable || r.NoChanges || r.ChangeFee.Amount != 12500 {
		t.Errorf("Main on K: %+v", r)
	}
	if r := flex.Rule(filed); !r.Refundable || r.NoChanges || r.ChangeFee.Amount != 0 || r.AdvancePurchaseDays != 14 {
		t.Errorf("Flex on K: %+v", r)
	}
	// A brand that says a refund is not given takes it from a fare that
	// has one, and a brand with free changes lets a fare with none change.
	if r := (Brand{Refund: RefundNo}).Rule(fare.Rule{Refundable: true}); r.Refundable {
		t.Error("a brand with no refund left the refund of the class")
	}
	if r := (Brand{Changes: ChangesFree}).Rule(fare.Rule{NoChanges: true}); r.NoChanges {
		t.Error("a brand with free changes left the class with none")
	}
}

// The fare basis code of a brand's fare is the code as filed with the
// first 2 letters of the brand's code. The brand of step 0 keeps the code.
func TestABrandsFareBasis(t *testing.T) {
	l := Default("UA")
	for code, want := range map[string]string{"BASIC": "KA14BA", "MAIN": "KA14", "FLEX": "KA14FL"} {
		b, _ := l.Find(code)
		if got := b.Basis("KA14"); got != want {
			t.Errorf("the basis of %s on KA14 is %s, want %s", code, got, want)
		}
	}
}

// SetStep moves 1 brand and keeps the order of the steps. Flex at 0.1
// stays over Main. Basic at 0.5 goes over Main, and the ladder still
// checks. Main at 0.5 leaves no brand of step 0, and does not check.
func TestSetStep(t *testing.T) {
	order := func(l Ladder) string {
		var out []string
		for _, b := range l["Y"] {
			out = append(out, b.Code)
		}
		return strings.Join(out, " ")
	}
	l := Default("UA")
	if !l.SetStep("y", "flex", 0.1) || order(l) != "BASIC MAIN FLEX" || l.Check(classes) != nil {
		t.Errorf("Flex at 0.1: %s, %v", order(l), l.Check(classes))
	}
	if !l.SetStep("Y", "BASIC", 0.5) || order(l) != "MAIN FLEX BASIC" || l.Check(classes) != nil {
		t.Errorf("Basic at 0.5: %s, %v", order(l), l.Check(classes))
	}
	if l.SetStep("Y", "PLUS", 1) || l.SetStep("C", "FLEX", 1) {
		t.Error("a brand that the cabin does not have was given a step")
	}
	l = Default("UA")
	l.SetStep("Y", "MAIN", 0.5)
	if err := l.Check(classes); err == nil || !strings.Contains(err.Error(), "no brand of step 0") {
		t.Errorf("a ladder with no brand at step 0 checks: %v", err)
	}
	// A copy shares nothing with the ladder that it was made from.
	a := Default("UA")
	b := a.Clone()
	b.SetStep("Y", "FLEX", 3)
	*b["Y"][0].Bags = 2
	if f, _ := a.Find("FLEX"); f.Step != FlexStep || *a["Y"][0].Bags != 0 {
		t.Errorf("a change to a copy changed the ladder: %+v", a)
	}
}

// Check refuses each thing that is wrong with a ladder.
func TestALadderIsChecked(t *testing.T) {
	three := 3
	bad := map[string]Ladder{
		"is none of them":            {"W": {{Code: "MAIN"}}},
		"and the most is 5":          {"Y": {{Code: "AA", Step: -0.4}, {Code: "BB", Step: -0.3}, {Code: "CC", Step: -0.2}, {Code: "DD", Step: -0.1}, {Code: "EE"}, {Code: "FF", Step: 0.1}}},
		"1 word in capital letters":  {"Y": {{Code: "main"}}},
		"from 2 to 10":               {"Y": {{Code: "M"}}},
		"2 times":                    {"Y": {{Code: "MAIN"}, {Code: "MAIN", Step: 0.5}}},
		"is from -0.5 to 4.0":        {"Y": {{Code: "BASIC", Step: -0.6}, {Code: "MAIN"}}},
		"in the order of their step": {"Y": {{Code: "MAIN"}, {Code: "BASIC", Step: -0.2}}},
		"the order of their step":    {"Y": {{Code: "MAIN"}, {Code: "PLUS", Step: 0.5}, {Code: "FLEX", Step: 0.5}}},
		"yes, no, or empty":          {"Y": {{Code: "MAIN", Refund: "maybe"}}},
		"free, none, or empty":       {"Y": {{Code: "MAIN", Changes: "fee"}}},
		"from 0 to 3":                {"Y": {{Code: "MAIN", Bags: bags(4)}}},
		"the multiplier is from 0":   {"Y": {{Code: "MAIN", Miles: miles(6)}}},
		"the same 2 letters":         {"Y": {{Code: "MAIN"}, {Code: "MAX", Step: 1}}},
		"no class of cabin Y":        {"Y": {{Code: "BASIC", Step: -0.2, Classes: "KJ"}, {Code: "MAIN"}}},
		"filed on each class":        {"Y": {{Code: "MAIN", Classes: "YB"}}},
		"no brand of step 0":         {"Y": {{Code: "BASIC", Step: -0.2}}},
	}
	for want, l := range bad {
		if err := l.Check(classes); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want a refusal with %q, got %v", want, err)
		}
	}
	good := Ladder{"C": {{Code: "BUSINESS"}, {Code: "FLEXBIZ", Step: 4, Classes: "JC", Bags: &three, Miles: miles(5)}},
		"Y": {{Code: "LIGHT", Step: -0.5, Classes: "N"}, {Code: "SAVER", Step: -0.2}, {Code: "MAIN"}, {Code: "PLUS", Step: 0.5}, {Code: "FULL", Step: 1}}}
	if err := good.Check(classes); err != nil {
		t.Errorf("a ladder at each bound does not check: %v", err)
	}
	if got := good.Cabins(); len(got) != 2 || got[0] != "C" || got[1] != "Y" {
		t.Errorf("the cabins are %v", got)
	}
}

// The ladder as jetway's fare engine has it: each brand with its tier,
// its allowance and its features.
func TestTheLadderAsFareBrands(t *testing.T) {
	brands := Default("UA").Brands("UA")
	if len(brands) != 3 {
		t.Fatalf("%d brands", len(brands))
	}
	for i, want := range []struct {
		code, bags string
		has        map[string]fare.Application
		absent     []string
	}{
		{"BASIC", "0PC", map[string]fare.Application{Bag: fare.Chargeable, Seat: fare.Chargeable, Refund: fare.NotOffered, Change: fare.NotOffered}, []string{Priority}},
		{"MAIN", "", map[string]fare.Application{Seat: fare.Included}, []string{Bag, Priority, Refund, Change}},
		{"FLEX", "1PC", map[string]fare.Application{Bag: fare.Included, Seat: fare.Included, Priority: fare.Included, Refund: fare.Included, Change: fare.Included}, nil},
	} {
		b := brands[i]
		if b.Code != want.code || b.Tier != i+1 || b.Cabin != "Y" || b.Carrier != "UA" || b.Baggage != want.bags || b.Validate() != nil {
			t.Errorf("brand %d is %+v, want %s at tier %d with the allowance %q", i, b, want.code, i+1, want.bags)
		}
		for service, app := range want.has {
			if got, ok := b.Has(service); !ok || got != app {
				t.Errorf("%s has %s as %q, want %q", b.Code, service, got, app)
			}
		}
		for _, service := range want.absent {
			if _, ok := b.Has(service); ok {
				t.Errorf("%s says how it has %s", b.Code, service)
			}
		}
	}
}

// The ladder in words, for a lever's answer.
func TestTheLadderInWords(t *testing.T) {
	got := Default("UA").String()
	want := "cabin Y: BASIC at -0.15 of the lowest regular fare on KLVSN, MAIN at the fare as filed, FLEX at +2.00 of the lowest regular fare on BMHQKLVSN"
	if got != want {
		t.Errorf("the default ladder reads\n%s\nwant\n%s", got, want)
	}
	basic, _ := Default("UA").Find("BASIC")
	if got := basic.Gives(); got != "no refund, no changes, no seat in advance, 0 bags, miles ×0" {
		t.Errorf("Basic gives %q", got)
	}
	flex, _ := Default("UA").Find("FLEX")
	if got := flex.Gives(); got != "refund, free changes, 1 bags, boards first, miles ×1.4" {
		t.Errorf("Flex gives %q", got)
	}
	if got := (Brand{Code: "MAIN"}).Gives(); got != "the fare as filed" {
		t.Errorf("Main gives %q", got)
	}
}
