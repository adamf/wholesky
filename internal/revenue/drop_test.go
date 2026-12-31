package revenue

import (
	"testing"

	"github.com/adamf/jetway/pkg/pnr"
)

// TestTheLedgerDropsOneCarrier has the ledger when 1 carrier's day ends.
// The record is that of TestLedgerCreditsLegsWithTheirShare: 2 passengers
// on OO3991 SFO-SEA, sold by Delta, and on DL100 SEA-ATL. The operator's
// leg has 22,000 cents less Delta's 7 per cent, 20,460. Delta's leg has
// 33,000 and half of the 1,000 of carrier fees, 33,500. SkyWest also has
// 900 cents on OO7 that no record holds.
func TestTheLedgerDropsOneCarrier(t *testing.T) {
	l := New()
	l.Charge = func(ticketed, flown string) int { return 700 }
	l.Sale = func(r *pnr.PNR, ticketing string, segments int, fare, paid int64) Cost {
		return Cost{System: 230 * int64(segments), Payment: paid * 2 / 100, Own: 25, Commission: 600,
			Agent: "12345675", Incentive: 115 * int64(segments), Fee: 1500}
	}
	r := &pnr.PNR{
		RecordLocator: "ABC123",
		Origin:        pnr.Origin{Channel: "tmc"},
		Segments: []pnr.Segment{
			{Type: pnr.SegmentAir, Carrier: "DL", OperatingCarrier: "OO", FlightNum: "3991", Board: "SFO", Off: "SEA"},
			{Type: pnr.SegmentAir, Carrier: "DL", FlightNum: "0100", Board: "SEA", Off: "ATL"},
		},
		Pricing: &pnr.Pricing{Currency: "USD", Base: 55000, Taxes: 5000, CarrierFees: 1000, Total: 60000, Passengers: []pnr.PassengerPricing{
			{Ref: 1, Segments: []int64{20000, 30000}, Taxes: 4000, Total: 54000},
			{Ref: 2, Segments: []int64{2000, 3000}, Taxes: 1000, Total: 6000},
		}},
	}
	l.Record(r)
	oo, oo7, dl := Key("OO", "3991", "SFO"), Key("OO", "7", "SFO"), Key("DL", "100", "SEA")
	l.Add(oo7, 900)
	l.AddSeats(oo7, 3)
	if got := l.Total(); got != 20460+33500+900 {
		t.Fatalf("the ledger has %d cents, want 54,860", got)
	}
	epoch := l.Epoch()

	// A code that is the first letter of a carrier's code is no carrier.
	l.Drop("O")
	if got := l.Total(); got != 54860 {
		t.Fatalf("after a drop of no carrier the ledger has %d cents, want 54,860", got)
	}

	// SkyWest's day ends: its 2 legs, its seats and its account go.
	// Delta has its leg, its account and the agency's sale still.
	l.Drop("oo")
	if got := l.Sum([]string{oo, oo7}); got != 0 {
		t.Errorf("SkyWest has %d cents after its day ended", got)
	}
	if got := l.Seats([]string{oo7}); got != 0 {
		t.Errorf("SkyWest has %d seats after its day ended", got)
	}
	if got := l.AccountOf("OO"); got.Flown != 0 || got.Paid != 0 {
		t.Errorf("SkyWest's account after its day ended: %+v", got)
	}
	if got := l.Sum([]string{dl}); got != 33500 {
		t.Errorf("Delta's leg has %d cents, want 33,500", got)
	}
	if got := l.Total(); got != 33500 {
		t.Errorf("the ledger has %d cents, want 33,500", got)
	}
	if got := l.AccountOf("DL"); got.Flown != 33000 || got.Tickets != 2 {
		t.Errorf("Delta's account after SkyWest's day ended: %+v", got)
	}
	if ag := l.Agents()["12345675"]; ag.Tickets != 2 || ag.Sales != 56000 {
		t.Errorf("the agency's account after SkyWest's day ended: %+v", ag)
	}
	if !l.Holds("ABC123") {
		t.Error("the record with Delta's leg is not in the ledger")
	}
	if l.Epoch() == epoch {
		t.Error("the ledger has the same epoch after a drop: a count that began before it would replace the ledger")
	}

	// Delta's day ends: the record has no leg left, and the agency has
	// no sale. The same record is then credited again in full.
	l.Drop("DL")
	if got := l.Total(); got != 0 {
		t.Errorf("the ledger has %d cents with no carrier in it", got)
	}
	if l.Holds("ABC123") {
		t.Error("the record is in the ledger with no leg")
	}
	if ag := l.Agents()["12345675"]; ag.Tickets != 0 || ag.Sales != 0 {
		t.Errorf("the agency's account with no sale: %+v", ag)
	}
	if got := l.AccountOf("DL"); got.Flown != 0 || got.Tickets != 0 {
		t.Errorf("Delta's account after its day ended: %+v", got)
	}
	l.Record(r)
	if got := l.Total(); got != 20460+33500 {
		t.Errorf("the record written again gives %d cents, want 53,960", got)
	}
}
