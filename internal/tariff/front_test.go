package tariff

import (
	"math"
	"testing"

	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/wholesky/internal/world"
)

// The discount class of the front cabin has the advance purchase of its
// market. BA flies London to Edinburgh, inside 1 region, and London to
// New York, between 2. Class D needs 7 days on the first and 21 days on
// the second, and its fare basis says so. It has no refund and a change
// fee on both. Inside the region it is filed at 0.65 of its level: 1.11
// x 0.65 = 0.7215 of full fare, and 1.11 of full fare to New York. The
// classes of business that have a refund, and the lowest class of premium
// economy with its 21 days, are the same on the 2 markets.
func TestTheDiscountClassOfTheFrontCabinByMarket(t *testing.T) {
	uk := world.Airport{IATA: "LHR", Country: "United Kingdom", TZ: "Europe/London", Lat: 51.47, Lon: -0.45}
	m := &world.Manifest{
		Airports: []world.Airport{uk, usAirport("JFK", 40.64, -73.78), {IATA: "EDI", Country: "United Kingdom", TZ: "Europe/London", Lat: 55.95, Lon: -3.37}},
		Flights:  []world.Flight{{Carrier: "BA", From: "LHR", To: "JFK", KM: 5540}, {Carrier: "BA", From: "LHR", To: "EDI", KM: 530}},
	}
	tf := FromManifest(m)
	class := func(to, class string) fare.Fare {
		for _, f := range Filed(tf, "BA", "LHR", to) {
			if f.Class == class && f.Brand == "" {
				return f
			}
		}
		t.Fatalf("BA files no class %s from LHR to %s", class, to)
		return fare.Fare{}
	}
	for _, c := range []struct {
		to    string
		basis string
		days  int
		share float64
	}{{"EDI", "DA7", 7, 0.7215}, {"JFK", "DA21", 21, 1.11}} {
		d, y := class(c.to, "D"), class(c.to, "Y")
		if d.Basis != c.basis || d.Rule.AdvancePurchaseDays != c.days || d.Rule.Refundable || d.Rule.ChangeFee.Amount != 15000 {
			t.Errorf("LHR-%s: class D is %s with %d days, refund %v and a change fee of %d; want %s with %d days, no refund and 15000", c.to, d.Basis, d.Rule.AdvancePurchaseDays, d.Rule.Refundable, d.Rule.ChangeFee.Amount, c.basis, c.days)
		}
		if got := float64(d.OneWay.Amount) / float64(y.OneWay.Amount); math.Abs(got-c.share) > 0.002 {
			t.Errorf("LHR-%s: class D is %.4f of full fare, want %.4f", c.to, got, c.share)
		}
		for cl, basis := range map[string]string{"J": "JOW", "C": "COW", "T": "TA21"} {
			if f := class(c.to, cl); f.Basis != basis || (cl == "T" && f.Rule.AdvancePurchaseDays != 21) || (cl != "T" && (!f.Rule.Refundable || f.Rule.AdvancePurchaseDays != 0)) {
				t.Errorf("LHR-%s: class %s is %s with %d days and refund %v", c.to, cl, f.Basis, f.Rule.AdvancePurchaseDays, f.Rule.Refundable)
			}
		}
	}
}
