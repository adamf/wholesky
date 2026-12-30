package host

import (
	"testing"

	"github.com/adamf/jetway/pkg/fare"
)

// The revenue desk has a fare for each class that the carrier files, for
// 1 direction.
//
// A carrier files 5 fares from AAA to BBB: Y at 720.00, M at 400.00, M
// at 340.00 for the account CORP, V at 200.00 as a fare of a round trip
// with a Saturday night, and B at 500.00 for the account CORP alone. The
// desk has Y at 720.00, M at 400.00 and V at 200.00: a booking in V pays
// 200.00 for the leg. A contract's fare is no class's fare, so B has
// none.
func TestTheDeskHasTheFareOfAClassSoldAsARoundTrip(t *testing.T) {
	usd := func(c int64) fare.Money { return fare.Money{Amount: c, Currency: "USD"} }
	mk := func(class, basis string, cents int64, r fare.Rule, round bool) fare.Fare {
		return fare.Fare{Carrier: "UA", Origin: "AAA", Destination: "BBB", Class: class, Basis: basis, OneWay: usd(cents), Rule: r, RoundTrip: round, Directional: true}
	}
	corp := fare.SaleRule{Accounts: []string{"CORP"}}
	tf := &fare.Filing{Filed: []fare.Fare{
		mk("Y", "YOW", 72000, fare.Rule{Refundable: true}, false),
		mk("M", "MCORP", 34000, fare.Rule{Sale: corp}, false),
		mk("M", "MA3", 40000, fare.Rule{AdvancePurchaseDays: 3}, false),
		mk("V", "VLX21", 20000, fare.Rule{AdvancePurchaseDays: 21, SaturdayNight: true}, true),
		mk("B", "BCORP", 50000, fare.Rule{Sale: corp}, false),
	}}
	got := ClassFares(tf, "UA", "AAA", "BBB")
	if len(got) != 3 || got["Y"] != 72000 || got["M"] != 40000 || got["V"] != 20000 {
		t.Errorf("the fares by class are %v; want Y 72000, M 40000 and V 20000", got)
	}
	if got := ClassFares(tf, "UA", "BBB", "AAA"); len(got) != 0 {
		t.Errorf("the other direction has the fares %v, and the carrier files none there", got)
	}
	if got := ClassFares(nil, "UA", "AAA", "BBB"); len(got) != 0 {
		t.Errorf("a host with no tariff has the fares %v", got)
	}
}
