package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/ats"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// regionalRecord is a record of 4 carriers, written by hand. AA and BB
// are mainline carriers. RR is a regional carrier that flies for both and
// for nobody. SS is a regional carrier that flies only for BB. Each
// aircraft flies out and back once: 2 legs of 60 minutes and 500 km.
//
//	AA  NA1, NA2          XAA-XBB  AA0001 to AA0004   180 seats
//	BB  NB1, NB2          XBB-XCC  BB0001 to BB0004   180 seats
//	RR  NRA1, NRA2, NRA3  XAA-XCC  RR4001 to RR4006   as AA5001 to AA5006
//	    NRB1, NRB2        XBB-XDD  RR4007 to RR4010   as BB5007 to BB5010
//	    NRR1              XAA-XEE  RR4011, RR4012     its own
//	SS  NS1               XBB-XEE  SS7001, SS7002     as BB6001, BB6002
//
// The regional aircraft have 76 seats. RR has 12 flights on 6 routes,
// and AA, BB and SS each have 2 routes.
func regionalRecord() *world.Manifest {
	airport := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	carrier := func(code, hub string, routes int) world.Carrier {
		return world.Carrier{Designator: code, Name: code + " Airways", Country: "Testland", ICAO: code + "X", Hub: hub, TTYAddress: hub + "RM" + code, Format: "typeb", Transport: "tcp", Routes: routes}
	}
	m := &world.Manifest{
		Airports: []world.Airport{airport("XAA", 50, 0), airport("XBB", 50, 7), airport("XCC", 47, 4), airport("XDD", 53, 3), airport("XEE", 46, 9)},
		Carriers: []world.Carrier{carrier("RR", "XAA", 6), carrier("AA", "XAA", 2), carrier("BB", "XBB", 2), carrier("SS", "XBB", 2)},
	}
	next := map[string]int{"AA": 1, "BB": 1, "RR": 4001, "SS": 7001}
	line := func(code, tail, out, back string, start, seats int, eq, sells string, sold int) {
		dep := start
		for _, leg := range [][2]string{{out, back}, {back, out}} {
			f := world.Flight{Carrier: code, Number: fmt.Sprintf("%04d", next[code]), From: leg[0], To: leg[1],
				DepMin: dep, ArrMin: dep + 60, BlockMin: 60, Equipment: eq, Seats: seats, KM: 500, Tail: tail}
			if sells != "" {
				f.Marketing, f.MarketingNumber = sells, fmt.Sprintf("%04d", next[code]+sold)
			}
			m.Flights = append(m.Flights, f)
			next[code]++
			dep += 120
		}
	}
	line("AA", "NA1", "XAA", "XBB", 600, 180, "320", "", 0)
	line("AA", "NA2", "XAA", "XBB", 660, 180, "320", "", 0)
	line("BB", "NB1", "XBB", "XCC", 600, 180, "320", "", 0)
	line("BB", "NB2", "XBB", "XCC", 660, 180, "320", "", 0)
	line("RR", "NRA1", "XAA", "XCC", 610, 76, "E75", "AA", 1000)
	line("RR", "NRA2", "XAA", "XCC", 670, 76, "E75", "AA", 1000)
	line("RR", "NRA3", "XAA", "XCC", 730, 76, "E75", "AA", 1000)
	line("RR", "NRB1", "XBB", "XDD", 620, 76, "E75", "BB", 1000)
	line("RR", "NRB2", "XBB", "XDD", 680, 76, "E75", "BB", 1000)
	line("RR", "NRR1", "XAA", "XEE", 630, 76, "E75", "", 0)
	line("SS", "NS1", "XBB", "XEE", 640, 76, "E75", "BB", -1000)
	return m
}

// regionalScaffold is the world of a record with no socket: its plan, its
// rosters and its economy. The clock is at 00:00, before any flight, and
// the day is calm with every flight on time.
func regionalScaffold(t *testing.T, opts Options) *Sim {
	t.Helper()
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	opts.Day = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s, err := bootBase(context.Background(), regionalRecord(), opts, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.clock.Sync(time.Now(), 0, 0)
	var staff dayplan.Staff
	if s.Workforce != nil {
		staff = s.Workforce
	}
	onTime := func(world.Flight, time.Time) (int, int) { return 0, 0 }
	// The scorecards of these tests are worked by hand for the flights
	// alone: the day finds no defect, whose work is on the maintenance line.
	s.fate = dayplan.BuildWith(s.Manifest, s.BookingDate, onTime, dayplan.Options{Calm: true, Staff: staff, NoDefects: true})
	return s
}

// flightsOf is the flights that a world runs by carrier: "AA 10, BB 10".
func flightsOf(s *Sim) string {
	var parts []string
	for code, fs := range s.Flights {
		parts = append(parts, fmt.Sprintf("%s %d", code, len(fs)))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

// A world counts its largest carriers after the regional flights have
// moved, and it does not move them unless it is asked to.
//
// By hand, from the record: 6 flights of RR go to AA, and 4 of RR and 2
// of SS go to BB. AA then has 4 + 6 = 10 flights on 4 routes, BB has
// 4 + 4 + 2 = 10 on 6 routes, RR keeps 2 on 2 routes and SS has none.
// Largest first that is BB, AA, RR. A world of 2 carriers is BB and AA.
// Without the option the 2 largest are RR, with its 12 flights, and AA
// with its own 4.
func TestAWorldCountsItsCarriersAfterTheRegionalFlightsMove(t *testing.T) {
	asNow := regionalScaffold(t, Options{Carriers: 2, NoCrew: true})
	if got, want := flightsOf(asNow), "AA 4, RR 12"; got != want {
		t.Errorf("with the option off the world of 2 carriers runs %s, want %s", got, want)
	}
	if len(asNow.operators) != 0 {
		t.Errorf("with the option off the world has the operators %v", asNow.operators)
	}
	two := regionalScaffold(t, Options{Carriers: 2, NoCrew: true, Regionals: RegionalsMainline})
	if got, want := flightsOf(two), "AA 10, BB 10"; got != want {
		t.Errorf("the world of 2 carriers runs %s, want %s", got, want)
	}
	if cs := two.Manifest.Carriers; len(cs) != 2 || cs[0].Designator != "BB" || cs[0].Routes != 6 || cs[1].Designator != "AA" || cs[1].Routes != 4 {
		t.Errorf("the carriers of the world of 2 are %+v, want BB with 6 routes and AA with 4", cs)
	}
	if two.operators["RR"].ICAO != "RRX" || two.operators["SS"].ICAO != "SSX" || len(two.operators) != 2 {
		t.Errorf("the operators are %v, want RR and SS with their records", two.operators)
	}
	all := regionalScaffold(t, Options{NoCrew: true, Regionals: RegionalsMainline})
	if got, want := flightsOf(all), "AA 10, BB 10, RR 2"; got != want {
		t.Errorf("the world of every carrier runs %s, want %s", got, want)
	}
	if _, runs := all.carriers["SS"]; runs {
		t.Error("SS has no flight of its own and is a carrier of the world")
	}
	// The flight is AA's 5001 and RR flies it as 4001 on NRA1.
	var f world.Flight
	for _, g := range all.Flights["AA"] {
		if g.Number == "5001" {
			f = g
		}
	}
	if f.Operator != "RR" || f.OperatorNumber != "4001" || f.Tail != "NRA1" || f.From != "XAA" || f.Marketing != "" {
		t.Errorf("AA5001 is %+v, want the flight that RR flies as 4001 on NRA1", f)
	}
	// Nothing is sold as a codeshare: no flight has a marketing carrier
	// left, and RR has no fare for the route that it flies for AA.
	marketed, _ := codeshares(all.Manifest.Carriers, all.Flights)
	if len(marketed) != 0 || len(all.marketedBy) != 0 {
		t.Errorf("flights are still sold as codeshares: %v, %v", marketed, all.marketedBy)
	}
	if n := len(all.tariff.Fares("RR", "XAA", "XCC")); n != 0 {
		t.Errorf("RR has %d fares from XAA to XCC, which it flies only for AA", n)
	}
	if len(all.tariff.Fares("AA", "XAA", "XCC")) == 0 {
		t.Error("AA has no fare from XAA to XCC, which RR flies for it")
	}
	// A world of one carrier is BB with its 10 flights. AA is not in that
	// world, so the 6 flights that RR flies for AA stay RR's, sold also as
	// AA's, as the record has them: RR has those 6 and its own 2.
	one := regionalScaffold(t, Options{Carriers: 1, NoCrew: true, Regionals: RegionalsMainline})
	if got, want := flightsOf(one), "BB 10"; got != want {
		t.Errorf("the world of one carrier runs %s, want %s", got, want)
	}
	stay := 0
	for _, g := range one.Manifest.Flights {
		if g.Carrier == "RR" && g.Operator == "" {
			stay++
		}
	}
	if stay != 8 {
		t.Errorf("%d flights stay RR's in the world of one carrier, want 8", stay)
	}
	if _, err := bootBase(context.Background(), regionalRecord(), Options{Regionals: "regional", NoCrew: true}, false); err == nil {
		t.Error("a value of the option that is not known was accepted")
	}
}

// The fee for an operator's costs gives the operator an operating margin
// of 10 %, which is the costs divided by 0.9.
//
// By hand: costs of $9,000.00 make a fee of $10,000.00, of which the
// margin is $1,000.00, 10 % of the fee. Costs of 1 cent make 1.11 cents,
// which is 1 cent. No costs make no fee.
func TestTheFeeForARegionalCarriersCosts(t *testing.T) {
	for costs, want := range map[int64]int64{900000: 1000000, 1: 1, 0: 0, -5: 0, 540000: 600000, 123456: 137173} {
		if got := capacityFee(costs); got != want {
			t.Errorf("costs of %d cents make a fee of %d cents, want %d", costs, got, want)
		}
	}
}

// rentADay is what an aircraft costs to have for a day, in cents.
func rentADay(ac equipment.Aircraft) int64 { return cents(ac.Rent * 12 / 365) }

// upkeep is what a flight of 60 minutes costs in maintenance on an
// aircraft, in cents: the block hour, and for a leased aircraft the
// lessor's reserves for 0.7 of a flight hour.
func upkeep(ac equipment.Aircraft) int64 {
	c := cents(ac.Maintenance)
	if ac.Leased {
		c += cents(ac.Reserves * 0.7)
	}
	return c
}

// The carrier that sells a regional flight keeps the fare and pays for
// the flying. It pays the fuel, the airports, the airspace and the
// handler on its own lines, and it pays the operator a fee: the
// operator's crew, maintenance and aircraft, at the operator's rates,
// and a margin.
//
// By hand, for AA on a calm day with no rosters, when every flight has
// flown. AA has 10 flights: 4 of its own with 180 seats and 6 that RR
// flies with 76, 1,176 seats in all. A crew with no roster costs $15.00
// a block minute. AA's own crews fly 4 legs of 60 minutes: $3,600.00.
// RR's crews fly 6 for it: $5,400.00, which goes into the fee. AA's
// maintenance line and its aircraft lines have its own 2 aircraft only.
// The fee is RR's crews, the maintenance of 6 flights on RR's aircraft
// NRA1 to NRA3 and a day of those 3 aircraft, divided by 0.9. The
// aircraft are RR's: the test makes each again as RR's and adds them up.
func TestTheSellerOfARegionalFlightPaysTheOperatorAFee(t *testing.T) {
	s := regionalScaffold(t, Options{NoCrew: true, Regionals: RegionalsMainline})
	w := seatWorld{s}
	sc := w.scoreAt("AA", dayEnd)
	if sc.Flights != 10 || sc.Flown != 10 || sc.Seats != 4*180+6*76 {
		t.Fatalf("AA's day has %d flights, %d flown and %d seats, want 10, 10 and 1,176", sc.Flights, sc.Flown, sc.Seats)
	}
	if got := sc.Costs["crew"]; got != 4*60*1500 {
		t.Errorf("AA's own crews cost %d cents, want 360,000", got)
	}
	var ownUpkeep, ownAircraft, boughtUpkeep, boughtAircraft, wrongUpkeep, wrongAircraft int64
	for _, tail := range []string{"NA1", "NA2"} {
		ac := equipment.New("AA", tail, "320", 180)
		ownUpkeep += 2 * upkeep(ac)
		ownAircraft += rentADay(ac)
	}
	for _, tail := range []string{"NRA1", "NRA2", "NRA3"} {
		ac := equipment.New("RR", tail, "E75", 76)
		boughtUpkeep += 2 * upkeep(ac)
		boughtAircraft += rentADay(ac)
		// The same tails as AA's aircraft would cost something else.
		not := equipment.New("AA", tail, "E75", 76)
		wrongUpkeep += 2 * upkeep(not)
		wrongAircraft += rentADay(not)
	}
	if wrongUpkeep == boughtUpkeep || wrongAircraft == boughtAircraft {
		t.Fatalf("the test cannot tell RR's aircraft from AA's: upkeep %d and %d, a day %d and %d", boughtUpkeep, wrongUpkeep, boughtAircraft, wrongAircraft)
	}
	if got := sc.Costs["maintenance"]; got != ownUpkeep {
		t.Errorf("AA's maintenance line is %d cents, want %d for its own 4 flights", got, ownUpkeep)
	}
	if got := sc.Costs["aircraft rent"] + sc.Costs["aircraft ownership"]; got != ownAircraft {
		t.Errorf("AA's aircraft cost %d cents a day, want %d for its own 2", got, ownAircraft)
	}
	crews := int64(6 * 60 * 1500)
	want := int64(math.Round(float64(crews+boughtUpkeep+boughtAircraft) / 0.9))
	if got := sc.Costs[regionalLine]; got != want {
		t.Errorf("AA pays its regional carrier %d cents, want %d: crews %d, maintenance %d and aircraft %d, divided by 0.9", got, want, crews, boughtUpkeep, boughtAircraft)
	}
	// The 4 costs that AA pays itself are for all 10 flights. The fuel of
	// a flight is the fuel of its dispatch release (dispatch.go).
	var fuel, airports, airspace, handler int64
	for _, f := range s.Flights["AA"] {
		fc := s.econ.flightCost(f, 0)
		fuel, airports, airspace, handler = fuel+s.fuelCost(f, s.fate.Of(f), -1), airports+fc.Airports, airspace+fc.Navigation, handler+fc.Handling
	}
	if sc.Costs["fuel"] != fuel || sc.Costs["airports"] != airports || sc.Costs["navigation"] != airspace || sc.Costs["ground handling"] != handler || fuel == 0 {
		t.Errorf("AA's own lines are fuel %d, airports %d, airspace %d, handler %d, want %d, %d, %d, %d for its 10 flights",
			sc.Costs["fuel"], sc.Costs["airports"], sc.Costs["navigation"], sc.Costs["ground handling"], fuel, airports, airspace, handler)
	}
	// The staff and the overheads that the world does not model are of
	// the flights that AA flies itself: 4 flights of 180 seats over 500
	// km, 360,000 seat-kilometres, which is 223,694 seat-miles.
	if p := s.costPlanOf("AA"); p.flights != 4 || math.Abs(p.seatMiles-223693.6) > 1 {
		t.Errorf("AA's plan for its overheads has %.2f flights and %.1f seat-miles, want 4 and 223,693.6", p.flights, p.seatMiles)
	}
	// At a rate of 1 cent a seat-mile the day's line is 223,694 cents.
	s.econ.mu.Lock()
	s.econ.overhead = map[string]float64{"AA": 1}
	s.econ.mu.Unlock()
	if got := w.scoreAt("AA", dayEnd).Costs["staff and overheads"]; got != 223694 {
		t.Errorf("at 1 cent a seat-mile AA's staff and overheads are %d cents, want 223,694", got)
	}
	// BB has 2 operators. RR flies 4 flights for it on NRB1 and NRB2, and
	// SS flies 2 on NS1: 6 flights, $5,400.00 of crews.
	var bbUpkeep, bbAircraft int64
	for tail, op := range map[string]string{"NRB1": "RR", "NRB2": "RR", "NS1": "SS"} {
		ac := equipment.New(op, tail, "E75", 76)
		bbUpkeep += 2 * upkeep(ac)
		bbAircraft += rentADay(ac)
	}
	if got, want := w.scoreAt("BB", dayEnd).Costs[regionalLine], int64(math.Round(float64(crews+bbUpkeep+bbAircraft)/0.9)); got != want {
		t.Errorf("BB pays its 2 regional carriers %d cents, want %d", got, want)
	}
	// RR is charged for its own 2 flights and its own aircraft NRR1, and
	// it pays no fee.
	rr := w.scoreAt("RR", dayEnd)
	own := equipment.New("RR", "NRR1", "E75", 76)
	if rr.Flights != 2 || rr.Costs["crew"] != 2*60*1500 || rr.Costs["maintenance"] != 2*upkeep(own) ||
		rr.Costs["aircraft rent"]+rr.Costs["aircraft ownership"] != rentADay(own) || rr.Costs[regionalLine] != 0 {
		t.Errorf("RR's day is %d flights with costs %v, want its own 2 flights and the aircraft NRR1", rr.Flights, rr.Costs)
	}
	// With the option off AA has its own 4 flights and no such line.
	off := regionalScaffold(t, Options{NoCrew: true})
	if sc := (seatWorld{off}).scoreAt("AA", dayEnd); sc.Flights != 4 || sc.Costs[regionalLine] != 0 {
		t.Errorf("with the option off AA has %d flights and a regional line of %d cents", sc.Flights, sc.Costs[regionalLine])
	}
}

// With rosters, the crews of a regional flight are the operator's. The
// seat that sells the flight sees their names, pays for them in the fee,
// and brings in a standby crew of the operator's.
//
// By hand: an aircraft's 2 legs are one duty. AA's own roster has 2
// duties, and RR's roster has 3 duties on AA's flights, 2 on BB's and 1
// of its own. A standby crew is a captain, a first officer and 2 flight
// attendants: 4 members.
func TestTheCrewsOfARegionalFlightAreItsOperators(t *testing.T) {
	s := regionalScaffold(t, Options{Regionals: RegionalsMainline})
	w := seatWorld{s}
	if s.Workforce == nil {
		t.Fatal("the world has no rosters")
	}
	own, _ := s.Workforce.Costs("AA", dayEnd)
	bought, ok := s.Workforce.Purchased("AA", dayEnd)
	if !ok || own.Duties != 2 || bought.Duties != 3 {
		t.Fatalf("AA is charged for %d duties of its own crews and %d of its operator's, want 2 and 3", own.Duties, bought.Duties)
	}
	if rr, _ := s.Workforce.Costs("RR", dayEnd); rr.Duties != 1 {
		t.Errorf("RR is charged for %d duties, want 1 on its own aircraft", rr.Duties)
	}
	// The flight board of AA names RR's crew on AA5001 and AA's on AA0001.
	crew := map[string]string{}
	operator := map[string]string{}
	for _, st := range w.Flights("AA") {
		crew[st.Flight], operator[st.Flight] = st.Crew, st.Operator
	}
	if !strings.Contains(crew["AA5001"], "CA RR-CA-") || strings.Contains(crew["AA5001"], "AA-CA-") || operator["AA5001"] != "RR" {
		t.Errorf("AA5001 has the crew %q and the operator %q, want RR's captain and RR", crew["AA5001"], operator["AA5001"])
	}
	if !strings.Contains(crew["AA0001"], "CA AA-CA-") || operator["AA0001"] != "" {
		t.Errorf("AA0001 has the crew %q and the operator %q, want AA's captain and no operator", crew["AA0001"], operator["AA0001"])
	}
	// The scorecard: AA's crew lines are its own roster's, and the fee has
	// the operator's crews with the maintenance and the aircraft.
	sc := w.scoreAt("AA", dayEnd)
	if got, want := sc.Costs["crew"], own.Pay+own.PerDiem+own.Hotels; got != want || got == 0 {
		t.Errorf("AA's crew line is %d cents, want %d from its own roster", got, want)
	}
	var upkeepRR, aircraftRR int64
	for _, f := range s.Flights["AA"] {
		if f.Operator != "" && !s.fate.Of(f).Cancelled {
			upkeepRR += upkeep(equipment.New("RR", f.Tail, "E75", 76))
		}
	}
	for _, tail := range []string{"NRA1", "NRA2", "NRA3"} {
		aircraftRR += rentADay(equipment.New("RR", tail, "E75", 76))
	}
	if got, want := sc.Costs[regionalLine], int64(math.Round(float64(bought.Total+upkeepRR+aircraftRR)/0.9)); got != want || bought.Total == 0 {
		t.Errorf("AA pays its regional carrier %d cents, want %d: crews %d, maintenance %d and aircraft %d, divided by 0.9", got, want, bought.Total, upkeepRR, aircraftRR)
	}
	// A standby crew for AA5001 at XAA, which is RR's hub, is RR's.
	var f world.Flight
	for _, g := range s.Flights["AA"] {
		if g.Number == "5001" {
			f = g
		}
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "crew: no legal captain" })
	if _, err := s.callStandbyReserve(f); err != nil {
		t.Fatalf("the standby crew did not come: %v", err)
	}
	if rr, aa := s.Workforce.Roster("RR").Standby, s.Workforce.Roster("AA").Standby; rr != 4 || aa != 0 {
		t.Errorf("the standby crew is %d members of RR's roster and %d of AA's, want 4 and 0", rr, aa)
	}
	// BB5008 leaves XDD, which is no crew base of RR, who flies it: no
	// line of RR begins or ends its day there. No standby crew of RR can
	// come there. Until 1 January 2027 the test asked at XBB, which was no
	// base of RR by its departures. 2 lines of RR begin their day at XBB
	// and 2 end it, and XBB is a base of RR now.
	for _, g := range s.Flights["BB"] {
		if g.Number == "5008" {
			f = g
		}
	}
	if f.From != "XDD" || f.Operator != "RR" || s.Workforce.Roster("RR").IsBase("XDD") || !s.Workforce.Roster("RR").IsBase("XBB") {
		t.Fatalf("BB5008 is %+v, want a flight of RR's from XDD, which is no base of RR, and XBB a base of RR", f)
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "crew: no legal captain" })
	if res, err := s.callStandbyReserve(f); err == nil {
		t.Errorf("a standby crew came for BB5008 at XDD, where RR has no crews: %s", res)
	}
	// The quote for a standby crew is at the operator's agreements: a
	// captain, a first officer and 2 flight attendants on reserve for a
	// day, and half as much again.
	quote := func(code string) int64 {
		c, _ := s.Workforce.Contract(code, workforce.Pilots)
		k, _ := s.Workforce.Contract(code, workforce.FlightAttendants)
		day := c.Rules(workforce.Regional, true, 8).ReserveDay() + c.Rules(workforce.Regional, false, 8).ReserveDay() + 2*k.Rules(workforce.Regional, false, 8).ReserveDay()
		return day * 3 / 2
	}
	if quote("RR") == quote("BB") {
		t.Fatalf("the test cannot tell RR's agreements from BB's: both quote %d", quote("RR"))
	}
	if got := s.standbyCost(f); got != quote("RR") {
		t.Errorf("a standby crew for BB5007 is quoted at %d cents, want %d at RR's agreements (BB's would be %d)", got, quote("RR"), quote("BB"))
	}
	// The quote is of the fleet of the aircraft type, whatever the seats
	// of its cabin: an Airbus A321 with 230 seats is a narrow-body, and a
	// Boeing 787-9 with 220 seats is a wide-body.
	of := func(fl workforce.Fleet) int64 {
		c, _ := s.Workforce.Contract("RR", workforce.Pilots)
		k, _ := s.Workforce.Contract("RR", workforce.FlightAttendants)
		day := c.Rules(fl, true, 8).ReserveDay() + c.Rules(fl, false, 8).ReserveDay() + 2*k.Rules(fl, false, 8).ReserveDay()
		return day * 3 / 2
	}
	if of(workforce.Narrowbody) == of(workforce.Widebody) {
		t.Fatalf("the test cannot tell a narrow-body quote from a wide-body one: both are %d", of(workforce.Narrowbody))
	}
	narrow, wide := f, f
	narrow.Equipment, narrow.Seats = "321", 230
	wide.Equipment, wide.Seats = "789", 220
	if a, b := s.standbyCost(narrow), s.standbyCost(wide); a != of(workforce.Narrowbody) || b != of(workforce.Widebody) {
		t.Errorf("a standby crew is quoted at %d cents for an A321 with 230 seats and %d for a 787 with 220, want %d and %d", a, b, of(workforce.Narrowbody), of(workforce.Widebody))
	}
}

// A world on its sockets: the carrier that sells a regional flight has
// it in its own book and files its flight plan, and the flight flies
// under the operator's callsign.
//
// By hand: AA5001 is RR's 4001, and RR's designator is RRX, so the
// callsign is RRX4001. AA's own designator is AAX. One seat sold on
// AA5001 is one record in AA's book and none in RR's.
func TestARegionalFlightIsSoldByItsSellerAndFliesAsItsOperator(t *testing.T) {
	ctx, cancel := testContext(t)
	defer cancel()
	s, err := Boot(ctx, regionalRecord(), Options{GDSCount: 1, NoCrew: true, Regionals: RegionalsMainline,
		Day: testDay(time.November, 26), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 0, 0)
	if len(s.Tenants) != 3 || s.Tenants["AA"] == nil || s.Tenants["BB"] == nil || s.Tenants["RR"] == nil {
		t.Fatalf("the world runs %d carriers, want AA, BB and RR", len(s.Tenants))
	}
	var f world.Flight
	for _, g := range s.Flights["AA"] {
		if g.Number == "5001" {
			f = g
		}
	}
	aa, rr, day := s.Tenants["AA"], s.Tenants["RR"], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(worldWait)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("never saw %s", what)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	// One seat on AA5001, sold through the distribution system.
	res, err := s.Book(ctx, f, "Y", 0, "REGIONAL")
	if err != nil {
		t.Fatalf("book AA5001: %v", err)
	}
	waitFor("the booking on AA5001 settled", func() bool { ok, _ := s.Settled(ctx, res.PNR.RecordLocator); return ok })
	if recs, _ := aa.Store.FindPNRsByFlight(ctx, "AA5001", wire, 100); len(recs) != 1 {
		t.Errorf("AA's book has %d records on AA5001, want 1", len(recs))
	}
	for _, flight := range []string{"AA5001", "RR4001"} {
		if recs, _ := rr.Store.FindPNRsByFlight(ctx, flight, wire, 100); len(recs) != 0 {
			t.Errorf("RR's book has %d records on %s, want none", len(recs), flight)
		}
	}
	if n := aa.Codeshares(); n != 0 {
		t.Errorf("AA sent %d sales on to an operator, want none", n)
	}
	// AA's operations desk files the plan, under RR's callsign.
	inbound := func(st store.Store, kind, contains string) string {
		msgs, _ := st.ListMessages(ctx, store.MessageFilter{Limit: 5000})
		for _, msg := range msgs {
			if strings.HasPrefix(msg.Kind, kind) && msg.Direction == store.Inbound {
				if full, _ := st.GetMessage(ctx, msg.ID); full != nil && strings.Contains(string(full.Raw), contains) {
					return string(full.Raw)
				}
			}
		}
		return ""
	}
	if err := aa.FileFlightPlan(ctx, f, day); err != nil {
		t.Fatalf("FileFlightPlan: %v", err)
	}
	waitFor("the flight plan of RRX4001 at air traffic services", func() bool { return inbound(s.ANSP.Store, "ATS/FPL/", "(FPL-RRX4001-") != "" })
	if plan := inbound(s.ANSP.Store, "ATS/FPL/", "(FPL-RRX4001-"); !strings.Contains(plan, "REG/NRA1") {
		t.Errorf("the flight plan does not have the aircraft NRA1:\n%s", plan)
	}
	if inbound(s.ANSP.Store, "ATS/FPL/", "(FPL-AAX5001-") != "" {
		t.Error("a flight plan was filed under AA's own callsign AAX5001")
	}
	// The tower's departure message has the same callsign and goes to AA,
	// which has the flight.
	s.departure(ctx, aa, f, day, "NRA1", 0)
	waitFor("the tower's departure message at AA", func() bool { return aa.ATSMessages()[ats.TypeDEP] >= 1 })
	if dep := inbound(aa.Store, "ATS/DEP/", "(DEP-RRX4001-"); dep == "" {
		t.Error("the tower's departure message at AA is not about RRX4001")
	}
	if n := rr.ATSMessages()[ats.TypeDEP]; n != 0 {
		t.Errorf("RR's operations desk had %d departure messages, want none: AA has the flight", n)
	}
}
