package host

import (
	"context"
	"testing"

	"github.com/adamf/jetway/pkg/ats"
	"github.com/adamf/wholesky/internal/world"
)

// A flight that a regional carrier flies for this carrier has the
// regional carrier's callsign: its ICAO designator and its own number
// for the flight. The operations desk files what air traffic services
// say about that callsign against the carrier's own flight.
//
// By hand: AA's designator is AAL and RR's is RPA. AA0012 is AA's own
// flight and AA5001 is RR's 4001. Their callsigns are AAL12 and RPA4001.
// RPA9999 is a flight of RR that is not AA's.
func TestARegionalFlightHasItsOperatorsCallsign(t *testing.T) {
	own := world.Flight{Carrier: "AA", Number: "0012", From: "JFK", To: "BOS"}
	bought := world.Flight{Carrier: "AA", Number: "5001", From: "JFK", To: "ALB", Operator: "RR", OperatorNumber: "4001"}
	tn := &Tenant{Carrier: world.Carrier{Designator: "AA", ICAO: "AAL"}, flights: []world.Flight{own, bought},
		atsSeen: map[ats.Type]int{}, atsByFlight: map[string]map[ats.Type]int{}}
	tn.setOperators(map[string]world.Carrier{"RR": {Designator: "RR", ICAO: "RPA"}})
	if got := tn.callsign(own); got != "AAL12" {
		t.Errorf("AA0012 has the callsign %s, want AAL12", got)
	}
	if got := tn.callsign(bought); got != "RPA4001" {
		t.Errorf("AA5001, which RR flies as 4001, has the callsign %s, want RPA4001", got)
	}
	for callsign, want := range map[string]string{"RPA4001": "AA5001", "AAL12": "AA0012", "RPA9999": "", "BAW12": ""} {
		if got := tn.flightFromCallsign(callsign); got != want {
			t.Errorf("the callsign %s is the flight %q, want %q", callsign, got, want)
		}
	}
	// The tower's departure message about RPA4001 is on AA5001's record.
	if err := tn.ATS(context.Background(), &ats.Message{Type: ats.TypeDEP, AircraftID: "RPA4001"}, nil); err != nil {
		t.Fatal(err)
	}
	if n := tn.atsByFlight["AA5001"][ats.TypeDEP]; n != 1 {
		t.Errorf("AA5001 has %d departure messages from the tower, want 1: %v", n, tn.atsByFlight)
	}
	// A carrier that has no record of the operator files the flight under
	// its own designator and its own number.
	alone := &Tenant{Carrier: world.Carrier{Designator: "AA", ICAO: "AAL"}, flights: []world.Flight{own, bought}}
	alone.setOperators(nil)
	if got := alone.callsign(bought); got != "AAL5001" {
		t.Errorf("with no record of the operator the callsign is %s, want AAL5001", got)
	}
}
