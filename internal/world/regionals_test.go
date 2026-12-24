package world

import (
	"fmt"
	"testing"
)

// regionalWorld is a record of 4 carriers, written by hand. AA and BB are
// mainline carriers. RR is a regional carrier that flies for both and for
// nobody. SS is a regional carrier that flies only for BB.
//
//	AA  tail A1  AA0001 AAA-BBB, AA0002 BBB-AAA                    2 flights
//	BB  tail B1  BB0001 BBB-CCC, BB0002 CCC-BBB
//	    tail B2  BB0003 BBB-DDD, BB0004 DDD-BBB                    4 flights
//	RR  tail R1  RR4001 AAA-CCC as AA5001, RR4002 CCC-AAA as AA5002
//	    tail R2  RR4003 AAA-DDD as AA5003
//	    tail R3  RR4011 BBB-EEE as BB6001, RR4012 EEE-BBB as BB6002
//	    tail R4  RR4021 AAA-EEE, RR4022 EEE-AAA                    its own
//	    tail R5  RR4031 CCC-DDD as AA5031, RR4032 DDD-CCC          mixed
//	    tail R6  RR4041 EEE-CCC, RR4042 CCC-EEE, RR4043 EEE-DDD    its own
//	                                                              12 flights
//	SS  tail S1  SS7001 BBB-AAA as BB6101, SS7002 AAA-BBB as BB6102
//	                                                               2 flights
//
// Each flight of a carrier is on a route of its own, so a carrier has as
// many routes as flights: RR 12, BB 4, AA 2, SS 2.
func regionalWorld() *Manifest {
	m := &Manifest{}
	for _, c := range []Carrier{
		{Designator: "RR", Name: "Regional", ICAO: "RRR", Hub: "AAA", Routes: 12},
		{Designator: "BB", Name: "Mainline B", ICAO: "BBB", Hub: "BBB", Routes: 4},
		{Designator: "AA", Name: "Mainline A", ICAO: "AAA", Hub: "AAA", Routes: 2},
		{Designator: "SS", Name: "Second regional", ICAO: "SSS", Hub: "BBB", Routes: 2},
	} {
		m.Carriers = append(m.Carriers, c)
	}
	dep := 600
	add := func(carrier, number, tail, from, to, marketing, mnumber string) {
		m.Flights = append(m.Flights, Flight{Carrier: carrier, Number: number, From: from, To: to, DepMin: dep, ArrMin: dep + 60, BlockMin: 60,
			Equipment: "E75", Seats: 76, KM: 500, Tail: tail, Marketing: marketing, MarketingNumber: mnumber})
		dep += 5
	}
	add("AA", "0001", "A1", "AAA", "BBB", "", "")
	add("AA", "0002", "A1", "BBB", "AAA", "", "")
	add("BB", "0001", "B1", "BBB", "CCC", "", "")
	add("BB", "0002", "B1", "CCC", "BBB", "", "")
	add("BB", "0003", "B2", "BBB", "DDD", "", "")
	add("BB", "0004", "B2", "DDD", "BBB", "", "")
	add("RR", "4001", "R1", "AAA", "CCC", "AA", "5001")
	add("RR", "4002", "R1", "CCC", "AAA", "AA", "5002")
	add("RR", "4003", "R2", "AAA", "DDD", "AA", "5003")
	add("RR", "4011", "R3", "BBB", "EEE", "BB", "6001")
	add("RR", "4012", "R3", "EEE", "BBB", "BB", "6002")
	add("RR", "4021", "R4", "AAA", "EEE", "", "")
	add("RR", "4022", "R4", "EEE", "AAA", "", "")
	add("RR", "4031", "R5", "CCC", "DDD", "AA", "5031")
	add("RR", "4032", "R5", "DDD", "CCC", "", "")
	add("RR", "4041", "R6", "EEE", "CCC", "", "")
	add("RR", "4042", "R6", "CCC", "EEE", "", "")
	add("RR", "4043", "R6", "EEE", "DDD", "", "")
	add("SS", "7001", "S1", "BBB", "AAA", "BB", "6101")
	add("SS", "7002", "S1", "AAA", "BBB", "BB", "6102")
	return m
}

// sizes is the carriers of a manifest in order, each with its routes and
// with the flights that it has: "BB 8/8 RR 7/7".
func sizes(m *Manifest) string {
	flights := map[string]int{}
	for _, f := range m.Flights {
		flights[f.Carrier]++
	}
	out := ""
	for _, c := range m.Carriers {
		out += fmt.Sprintf(" %s %d/%d", c.Designator, c.Routes, flights[c.Designator])
	}
	return out[1:]
}

// A world that runs every carrier gives each mainline carrier the
// aircraft that a regional carrier flies for it alone.
//
// By hand: tails R1 and R2 go to AA (3 flights), and R3 and S1 go to BB
// (4 flights): 7 flights move. AA then has 2 + 3 = 5 flights on 5 routes
// and BB has 4 + 4 = 8 on 8. RR keeps R4, R5 and R6: 12 - 5 = 7 flights
// on 7 routes. R5 stays whole, because RR flies one of its legs for
// nobody. SS has no flight left: it is an operator and not a carrier.
// Largest first the carriers are BB 8, RR 7, AA 5.
func TestARegionalFlightGoesToTheCarrierThatSellsIt(t *testing.T) {
	m := regionalWorld()
	if got := sizes(m); got != "RR 12/12 BB 4/4 AA 2/2 SS 2/2" {
		t.Fatalf("the record is not the one that the test was worked from: %s", got)
	}
	if n := FoldRegionals(m, 0); n != 7 {
		t.Fatalf("%d flights moved, want 7", n)
	}
	if got, want := sizes(m), "BB 8/8 RR 7/7 AA 5/5"; got != want {
		t.Fatalf("the carriers are %s, want %s", got, want)
	}
	if len(m.Operators) != 2 || m.Operators[0].Designator != "RR" || m.Operators[1].Designator != "SS" {
		t.Fatalf("the operators are %+v, want RR and SS", m.Operators)
	}
	if op := m.OperatorByCode()["SS"]; op.ICAO != "SSS" || op.Hub != "BBB" || op.Routes != 2 {
		t.Errorf("the operator SS did not keep its record: %+v", op)
	}
	by := map[string]Flight{}
	for _, f := range m.Flights {
		by[f.Carrier+f.Number] = f
	}
	if len(by) != 20 {
		t.Fatalf("%d flights with a name of their own, want 20", len(by))
	}
	// The flight is AA's 5001 in every field, and it keeps who flies it,
	// that carrier's number and the aircraft.
	f, ok := by["AA5001"]
	if !ok || f.Operator != "RR" || f.OperatorNumber != "4001" || f.Tail != "R1" || f.From != "AAA" || f.To != "CCC" || f.Marketing != "" || f.MarketingNumber != "" {
		t.Errorf("AA5001 is %+v, want RR's 4001 on R1 with no marketing carrier", f)
	}
	if f.FlownBy() != "RR" || f.FlownNumber() != "4001" {
		t.Errorf("AA5001 is flown by %s as %s, want RR as 4001", f.FlownBy(), f.FlownNumber())
	}
	if f := by["BB6102"]; f.Operator != "SS" || f.OperatorNumber != "7002" || f.Tail != "S1" {
		t.Errorf("BB6102 is %+v, want SS's 7002 on S1", f)
	}
	// The mixed aircraft is RR's, and its leg for AA is a codeshare as
	// before.
	if f := by["RR4031"]; f.Operator != "" || f.Marketing != "AA" || f.MarketingNumber != "5031" {
		t.Errorf("RR4031 is %+v, want RR's own flight sold also as AA5031", f)
	}
	if f := by["RR4021"]; f.Operator != "" || f.FlownBy() != "RR" || f.FlownNumber() != "4021" {
		t.Errorf("RR4021 is %+v, want RR's own flight", f)
	}
	if _, moved := by["AA5031"]; moved {
		t.Error("the leg of the mixed aircraft R5 moved to AA")
	}
	// A second fold of the same manifest moves nothing.
	if n := FoldRegionals(m, 0); n != 0 || sizes(m) != "BB 8/8 RR 7/7 AA 5/5" || len(m.Operators) != 2 {
		t.Errorf("a second fold moved %d flights and left %s with %d operators", n, sizes(m), len(m.Operators))
	}
}

// The world's carriers are the largest after the fold, and a flight goes
// only to a carrier of the world.
//
// By hand, for 2 carriers. With every carrier in the world the sizes are
// BB 8, RR 7, AA 5, so the 2 largest are BB and RR. AA is then not a
// carrier of the world: R1 and R2 stay RR's, and RR has 12 - 2 = 10
// flights. BB has 8. Only R3 and S1 moved: 4 flights. The 2 largest are
// BB and RR again, and the world is those 2. Without the fold the 2
// largest were RR 12 and BB 4, and BB had no regional flight.
func TestTheLargestCarriersAreCountedAfterTheFold(t *testing.T) {
	m := regionalWorld()
	if n := FoldRegionals(m, 2); n != 4 {
		t.Fatalf("%d flights moved, want 4", n)
	}
	if got, want := sizes(m), "RR 10/10 BB 8/8 AA 2/2"; got != want {
		t.Fatalf("the carriers are %s, want %s", got, want)
	}
	for _, f := range m.Flights {
		switch f.Tail {
		case "R1", "R2":
			// AA is not in the world: the flight is RR's, sold also as
			// AA's, as it was.
			if f.Carrier != "RR" || f.Operator != "" || f.Marketing != "AA" {
				t.Errorf("%s%s on %s is %+v, want RR's own flight with AA as its marketing carrier", f.Carrier, f.Number, f.Tail, f)
			}
		case "R3":
			if f.Carrier != "BB" || f.Operator != "RR" {
				t.Errorf("%s%s on R3 is %+v, want BB's flight that RR flies", f.Carrier, f.Number, f)
			}
		}
	}
	// One carrier: with every carrier in, the largest is BB with 8. With
	// only BB in, RR keeps R1 and R2 and has 10, which is more than 8.
	// With only RR in, nothing moves and RR has 12. The world of one
	// carrier is RR with its whole record, and the manifest is as it was.
	m = regionalWorld()
	if n := FoldRegionals(m, 1); n != 0 {
		t.Fatalf("%d flights moved in a world of one carrier, want 0", n)
	}
	if got, want := sizes(m), "RR 12/12 BB 4/4 AA 2/2 SS 2/2"; got != want {
		t.Errorf("the carriers are %s, want the record's %s", got, want)
	}
	if len(m.Operators) != 0 {
		t.Errorf("the operators are %+v, want none", m.Operators)
	}
}

// Two flights of a carrier cannot have one number from one airport. An
// aircraft with a flight that the carrier already has stays with the
// carrier that flies it.
//
// By hand: AA has AA0001 from AAA. A new aircraft R7 flies RR4051 from
// AAA and RR4052 back, sold as AA0001 and AA5052. AA0001 from AAA is
// taken, so R7 stays RR's whole, RR4052 too. The 7 flights of the first
// test move as before, and RR has 12 + 2 - 5 = 9 flights.
func TestAnAircraftWithANumberThatIsTakenDoesNotMove(t *testing.T) {
	m := regionalWorld()
	m.Flights = append(m.Flights,
		Flight{Carrier: "RR", Number: "4051", From: "AAA", To: "FFF", DepMin: 900, ArrMin: 960, BlockMin: 60, Equipment: "E75", Seats: 76, KM: 500, Tail: "R7", Marketing: "AA", MarketingNumber: "0001"},
		Flight{Carrier: "RR", Number: "4052", From: "FFF", To: "AAA", DepMin: 1000, ArrMin: 1060, BlockMin: 60, Equipment: "E75", Seats: 76, KM: 500, Tail: "R7", Marketing: "AA", MarketingNumber: "5052"})
	if n := FoldRegionals(m, 0); n != 7 {
		t.Fatalf("%d flights moved, want 7", n)
	}
	names := map[string]int{}
	for _, f := range m.Flights {
		names[flightKey(f.Carrier, f.Number, f.From)]++
		if f.Tail == "R7" && (f.Carrier != "RR" || f.Operator != "" || f.Marketing != "AA") {
			t.Errorf("%s%s on R7 is %+v, want RR's own flight", f.Carrier, f.Number, f)
		}
	}
	for name, n := range names {
		if n != 1 {
			t.Errorf("%d flights are %s", n, name)
		}
	}
	if got, want := sizes(m), "RR 9/9 BB 8/8 AA 5/5"; got != want {
		t.Errorf("the carriers are %s, want %s", got, want)
	}
}

// A record in which no carrier flies for another comes back as it was:
// the same carriers in the same order with the same sizes.
func TestAWorldWithNoRegionalFlightIsNotChanged(t *testing.T) {
	m := regionalWorld()
	for i := range m.Flights {
		m.Flights[i].Marketing, m.Flights[i].MarketingNumber = "", ""
	}
	// An order that is not largest first, and a size that is not the
	// number of the carrier's routes.
	m.Carriers[0], m.Carriers[3] = m.Carriers[3], m.Carriers[0]
	m.Carriers[1].Routes = 40
	if n := FoldRegionals(m, 2); n != 0 {
		t.Fatalf("%d flights moved, want 0", n)
	}
	if got, want := sizes(m), "SS 2/2 BB 40/4 AA 2/2 RR 12/12"; got != want {
		t.Errorf("the carriers are %s, want %s", got, want)
	}
}
