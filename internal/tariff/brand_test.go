package tariff

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/world"
)

func brandWorld() *world.Manifest {
	return &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD", Country: "United States", Lat: 41.98, Lon: -87.9}, {IATA: "DEN", Country: "United States", Lat: 39.86, Lon: -104.67}},
		Carriers: []world.Carrier{{Designator: "UA"}, {Designator: "DL"}},
		Flights: []world.Flight{
			{Carrier: "UA", Number: "0001", From: "ORD", To: "DEN", KM: 1430},
			{Carrier: "DL", Number: "0001", From: "ORD", To: "DEN", KM: 1430},
		},
	}
}

// A carrier with a ladder files each class's fare by brand. The fare of
// the brand of step 0 is the fare as filed, with the same fare basis
// code. Another brand's fare is the fare as filed plus the brand's step
// of the lowest regular fare, which is the fare of class V, in whole
// dollars. A carrier with no ladder files as before, and so does a cabin
// with no brands.
func TestTheTariffFilesAFareForEachBrand(t *testing.T) {
	tf := FromManifest(brandWorld())
	filed := map[string]fare.Fare{}
	for _, f := range tf.Fares("UA", "ORD", "DEN") {
		if len(f.Rule.Sale.Accounts) == 0 {
			filed[f.Class] = f
		}
		if f.Brand != "" {
			t.Fatalf("a fare has the brand %q before the carrier has a ladder", f.Brand)
		}
	}
	low := filed["V"].OneWay.Amount
	if low <= 0 || low%100 != 0 || LowestFare(tf, "UA", "ORD", "DEN") != low {
		t.Fatalf("the lowest regular fare is %d and LowestFare says %d", low, LowestFare(tf, "UA", "ORD", "DEN"))
	}
	// The steps in whole dollars, worked here from the lowest regular
	// fare: -0.2 of it and 1.75 of it.
	down := -int64(0.2*float64(low)/100+0.5) * 100
	up := int64(1.75*float64(low)/100+0.5) * 100
	ladder := brand.Default("UA")
	ladder.SetStep("Y", "BASIC", -0.2)
	ladder.SetStep("Y", "FLEX", 1.75)
	tf.SetLadder("UA", ladder)
	got := map[string]fare.Fare{}
	for _, f := range tf.Fares("UA", "ORD", "DEN") {
		if len(f.Rule.Sale.Accounts) == 0 {
			got[f.Class+"/"+f.Brand] = f
		}
	}
	for key, want := range map[string]struct {
		basis  string
		amount int64
		refund bool
		fixed  bool
		fee    int64
	}{
		"K/BASIC": {"KA14BA", filed["K"].OneWay.Amount + down, false, true, 0},
		"K/MAIN":  {"KA14", filed["K"].OneWay.Amount, false, false, 12500},
		"K/FLEX":  {"KA14FL", filed["K"].OneWay.Amount + up, true, false, 0},
		"N/BASIC": {"NA30BA", filed["N"].OneWay.Amount + down, false, true, 0},
		"N/FLEX":  {"NA30FL", filed["N"].OneWay.Amount + up, true, false, 0},
		"B/MAIN":  {"BA3", filed["B"].OneWay.Amount, false, false, 7500},
		"B/FLEX":  {"BA3FL", filed["B"].OneWay.Amount + up, true, false, 0},
		"Y/MAIN":  {"YOW", filed["Y"].OneWay.Amount, true, false, 0},
		"J/":      {"JOW", filed["J"].OneWay.Amount, true, false, 0},
	} {
		f, ok := got[key]
		if !ok {
			t.Errorf("no fare %s was filed", key)
			continue
		}
		if f.Basis != want.basis || f.OneWay.Amount != want.amount || f.Rule.Refundable != want.refund || f.Rule.NoChanges != want.fixed || f.Rule.ChangeFee.Amount != want.fee {
			t.Errorf("%s is %s at %d, refundable %v, no changes %v, change fee %d; want %s at %d, %v, %v, %d",
				key, f.Basis, f.OneWay.Amount, f.Rule.Refundable, f.Rule.NoChanges, f.Rule.ChangeFee.Amount, want.basis, want.amount, want.refund, want.fixed, want.fee)
		}
		if f.Rule.AdvancePurchaseDays != filed[f.Class].Rule.AdvancePurchaseDays {
			t.Errorf("%s needs %d days of advance purchase, and the class as filed %d", key, f.Rule.AdvancePurchaseDays, filed[f.Class].Rule.AdvancePurchaseDays)
		}
	}
	for _, absent := range []string{"B/BASIC", "Y/BASIC", "Y/FLEX", "J/MAIN", "K/"} {
		if _, ok := got[absent]; ok {
			t.Errorf("a fare %s was filed", absent)
		}
	}
	// The contract's fare has its brands too: class B for the account, at
	// its own amount, as Main and as Flex.
	var corp []string
	for _, f := range tf.Fares("UA", "ORD", "DEN") {
		if len(f.Rule.Sale.Accounts) > 0 && f.Class == "B" {
			corp = append(corp, f.Basis+"/"+f.Brand)
		}
	}
	if len(corp) != 2 || corp[0] != "BCORP/MAIN" || corp[1] != "BCORPFL/FLEX" {
		t.Errorf("the contract's fares in B are %v", corp)
	}
	// The fares as filed are as they were, and the other carrier's too.
	for _, f := range tf.Filed("UA", "ORD", "DEN") {
		if f.Brand != "" || (len(f.Rule.Sale.Accounts) == 0 && f.OneWay != filed[f.Class].OneWay) {
			t.Errorf("as filed, class %s is %v with the brand %q", f.Class, f.OneWay, f.Brand)
		}
	}
	if n := len(Filed(tf, "UA", "ORD", "DEN")); n != len(tf.Filed("UA", "ORD", "DEN")) || n >= len(tf.Fares("UA", "ORD", "DEN")) {
		t.Errorf("%d fares as filed, and %d with the brands", n, len(tf.Fares("UA", "ORD", "DEN")))
	}
	for _, f := range tf.Fares("DL", "ORD", "DEN") {
		if f.Brand != "" {
			t.Errorf("DL has no ladder and files %s in the brand %s", f.Class, f.Brand)
		}
	}
	// The fare engine prices a segment in its brand at that fare.
	dep := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	q, err := fare.Price(tf, fare.Request{Passengers: []fare.PaxType{fare.Adult}, Purchased: dep.AddDate(0, 0, -20),
		Segments: []fare.Segment{{Carrier: "UA", Origin: "ORD", Destination: "DEN", Class: "K", Depart: dep, Brand: "FLEX"}}})
	if err != nil || q.Base.Amount != filed["K"].OneWay.Amount+up || q.Passengers[0].Segments[0].Brand != "FLEX" {
		t.Errorf("class K in Flex is priced %+v, %v; want %d", q, err, filed["K"].OneWay.Amount+up)
	}
	// The carrier's brands, as the fare engine has them.
	if b, ok := fare.BrandOf(tf, "ua", "BASIC"); !ok || b.Tier != 1 || b.Baggage != "0PC" || len(tf.Brands("UA")) != 3 || len(tf.Brands("DL")) != 0 {
		t.Errorf("the brands of UA: %+v", tf.Brands("UA"))
	}
	// An empty ladder takes the brands away.
	tf.SetLadder("UA", brand.Ladder{})
	if l := tf.Ladder("UA"); !l.Empty() || len(tf.Fares("UA", "ORD", "DEN")) != len(tf.Filed("UA", "ORD", "DEN")) {
		t.Errorf("an empty ladder left %v", l)
	}
}

// A fare's terms decide who cancels and who does not come. A brand lays
// its terms over the class's.
func TestTheTermsOfAFare(t *testing.T) {
	l := brand.Default("UA")
	basic, _ := l.Find("BASIC")
	flex, _ := l.Find("FLEX")
	main, _ := l.Find("MAIN")
	if got := TermsOf("Y"); !got.Refundable || got.NoChanges {
		t.Errorf("full fare: %+v", got)
	}
	if got := TermsOf("K"); got.Refundable || got.NoChanges {
		t.Errorf("class K: %+v", got)
	}
	if got := TermsOf("N"); got.Refundable || !got.NoChanges {
		t.Errorf("class N: %+v", got)
	}
	if got := TermsOf("K").Under(basic); got.Refundable || !got.NoChanges {
		t.Errorf("class K in Basic: %+v", got)
	}
	if got := TermsOf("K").Under(flex); !got.Refundable || got.NoChanges {
		t.Errorf("class K in Flex: %+v", got)
	}
	if got := TermsOf("N").Under(main); got != TermsOf("N") {
		t.Errorf("class N in Main: %+v", got)
	}
	// A fare that can be refunded has 0.17 of its bookings stay away, and
	// another fare 0.085.
	if NoShowOn(Terms{Refundable: true}) != 0.17 || NoShowOn(Terms{NoChanges: true}) != 0.085 || NoShowOn(Terms{}) != 0.085 {
		t.Error("the shares of bookings that do not come")
	}
	// A booking 20 days out with a draw of 0.19 is cancelled 10 days out
	// on a fare that can be refunded, and is held on a fare with a change
	// fee. With a draw of 0.0012 it is cancelled on the day of the booking
	// with a change fee, at 0.0015, and on the day after on a fare that
	// cannot be changed, at 0.00075 a day.
	if d, ok := CancelledOn(Terms{Refundable: true}, 20, 0.19); !ok || d != 10 {
		t.Errorf("a fare that can be refunded: cancelled %v, %d days out; want 10", ok, d)
	}
	if _, ok := CancelledOn(Terms{}, 20, 0.19); ok {
		t.Error("a fare with a change fee was cancelled with a draw of 0.19")
	}
	if d, ok := CancelledOn(Terms{}, 20, 0.0012); !ok || d != 20 {
		t.Errorf("a fare with a change fee: cancelled %v, %d days out; want 20", ok, d)
	}
	if d, ok := CancelledOn(Terms{NoChanges: true}, 20, 0.0012); !ok || d != 19 {
		t.Errorf("a fare with no changes: cancelled %v, %d days out; want 19", ok, d)
	}
	if d, ok := Cancelled("Y", 20, 0.19); !ok || d != 10 {
		t.Errorf("full fare by its class: cancelled %v, %d days out", ok, d)
	}
}
