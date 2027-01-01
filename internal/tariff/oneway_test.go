package tariff

import (
	"testing"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/brand"
)

// classOf is the fare of a class in a list of fares, in cents: the first
// fare of the class, and 0 when the list has none.
func classOf(list []fare.Fare, class string) int64 {
	for _, f := range list {
		if f.Class == class {
			return f.OneWay.Amount
		}
	}
	return 0
}

// twice is a tariff that has the world's tariff in it and files each fare
// at 2 times its amount.
type twice struct{ *Synthetic }

func (d twice) Filed(carrier, origin, destination string) []fare.Fare {
	list := d.Synthetic.Filed(carrier, origin, destination)
	for i := range list {
		list[i].OneWay.Amount *= 2
	}
	return list
}

// The full fare and the lowest fare of a market are the fares of class Y
// and of class V in the list of its filed fares, for each carrier and each
// pair of airports of fuelWorld: with no fuel part, with a fuel part, with
// a fuel part under 0, and with a multiplier of 1 carrier and of 1 market.
// fuelWorld has 4 markets that a carrier flies and 1 that United sells
// over Chicago, and each of the 5 has a full fare over its lowest fare.
//
// A tariff of another type is asked for its list: a tariff that files
// each fare at 2 times its amount has 2 times the full fare.
func TestTheFareOfAClassIsTheFareOfTheList(t *testing.T) {
	airports := []string{"ORD", "DEN", "MIA", "JFK", "LHR"}
	for name, set := range map[string]func(tf *Synthetic){
		"no fuel part":      func(tf *Synthetic) {},
		"a fuel part":       func(tf *Synthetic) { tf.Fuel = func(carrier string, km int) int64 { return int64(km)*3 + 700 } },
		"a fuel part under": func(tf *Synthetic) { tf.Fuel = func(carrier string, km int) int64 { return -int64(km)*90 - 100000 } },
		"multipliers": func(tf *Synthetic) {
			tf.SetMultiplier("UA", 1.37)
			tf.SetMarketMultiplier("BA", "LHR", "JFK", 0.81)
		},
	} {
		tf := FromManifest(fuelWorld())
		set(tf)
		with := 0
		for _, carrier := range []string{"UA", "NK", "BA", "ZZ", "ua"} {
			for _, from := range airports {
				for _, to := range airports {
					list := Filed(tf, carrier, from, to)
					wantY, wantV := classOf(list, "Y"), classOf(list, brand.Lowest)
					if got := FullFare(tf, carrier, from, to); got != wantY {
						t.Fatalf("%s, %s %s-%s: the full fare is %d and class Y of the list is %d", name, carrier, from, to, got, wantY)
					}
					if got := LowestFare(tf, carrier, from, to); got != wantV {
						t.Fatalf("%s, %s %s-%s: the lowest fare is %d and class %s of the list is %d", name, carrier, from, to, got, brand.Lowest, wantV)
					}
					if got := FullFare(twice{tf}, carrier, from, to); got != 2*wantY {
						t.Fatalf("%s, %s %s-%s: a tariff that files 2 times the fares has the full fare %d, want %d", name, carrier, from, to, got, 2*wantY)
					}
					if len(list) > 0 && carrier != "ua" {
						with++
						if wantY <= wantV || wantV <= 0 {
							t.Errorf("%s, %s %s-%s: the full fare is %d and the lowest %d", name, carrier, from, to, wantY, wantV)
						}
					}
				}
			}
		}
		if with != 5 {
			t.Errorf("%s: %d markets have fares, want the 4 that a carrier flies and Denver to Miami over Chicago", name, with)
		}
	}
}

// The full fare of 1 market, with the fare of class Y read from the list
// as it was before.
func BenchmarkFullFare(b *testing.B) {
	tf := FromManifest(fuelWorld())
	tf.Fuel = func(carrier string, km int) int64 { return int64(km) * 3 }
	want := classOf(Filed(tf, "UA", "DEN", "ORD"), "Y")
	b.Run("1 class", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if FullFare(tf, "UA", "DEN", "ORD") != want {
				b.Fatal("another fare")
			}
		}
	})
	b.Run("the list", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if classOf(Filed(tf, "UA", "DEN", "ORD"), "Y") != want {
				b.Fatal("another fare")
			}
		}
	})
}

// A fare of a market that the carrier flies itself names no partner and
// no point of a connection. A fare over a connection names both. United
// flies Denver to Chicago, and sells Denver to Miami over Chicago.
func TestAFareOfAMarketThatTheCarrierFliesNamesNoPartner(t *testing.T) {
	tf := FromManifest(fuelWorld())
	tf.Partners = func(string) []string { return []string{"LH"} }
	own, over := Filed(tf, "UA", "DEN", "ORD"), Filed(tf, "UA", "DEN", "MIA")
	if len(own) == 0 || len(over) == 0 {
		t.Fatalf("%d fares from Denver to Chicago and %d to Miami, want fares of both", len(own), len(over))
	}
	for _, f := range own {
		if len(f.Rule.Carriers) != 0 || len(f.Routing.Via) != 0 {
			t.Fatalf("the fare %s of Denver to Chicago names the carriers %v and the points %v, want none", f.Basis, f.Rule.Carriers, f.Routing.Via)
		}
	}
	for _, f := range over {
		if len(f.Rule.Carriers) != 1 || f.Rule.Carriers[0] != "LH" || len(f.Routing.Via) != 1 || f.Routing.Via[0] != "ORD" {
			t.Fatalf("the fare %s of Denver to Miami names the carriers %v and the points %v, want LH and ORD", f.Basis, f.Rule.Carriers, f.Routing.Via)
		}
	}
}
