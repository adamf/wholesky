package workforce

import (
	"fmt"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// regionalWorld is 2 mainline carriers and a regional carrier that flies
// for both and for nobody, with the regional flights under the carriers
// that sell them (world.FoldRegionals). Each aircraft flies out and back
// once, and each of its 2 legs is one duty together.
//
//	AA  4 aircraft  ORD-BOS-ORD, 120 minutes a leg, 180 seats
//	BB  4 aircraft  DEN-LAX-DEN, 120 minutes a leg, 180 seats
//	RR  6 aircraft  ORD-MSN-ORD for AA, 60 minutes a leg, 76 seats
//	    4 aircraft  DEN-ORD-DEN for BB, 60 minutes a leg
//	    2 aircraft  ORD-MSN-ORD for nobody, 60 minutes a leg
//
// RR flies 12 legs for AA, 8 for BB and 4 of its own: 720, 480 and 240
// block minutes of 1,440. That is a half, a third and a sixth.
func regionalWorld(t *testing.T) *world.Manifest {
	t.Helper()
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "DEN"}, {IATA: "LAX"}, {IATA: "MSN"}},
		Carriers: []world.Carrier{
			{Designator: "RR", Hub: "ORD", Country: "United States", Routes: 4},
			{Designator: "AA", Hub: "ORD", Country: "United States", Routes: 2},
			{Designator: "BB", Hub: "DEN", Country: "United States", Routes: 2},
		},
	}
	n := map[string]int{}
	line := func(carrier, tail, out, back string, start, block, seats int, eq, sells string) {
		dep := start
		for _, leg := range [][2]string{{out, back}, {back, out}} {
			n[carrier]++
			f := world.Flight{Carrier: carrier, Number: fmt.Sprintf("%04d", n[carrier]), From: leg[0], To: leg[1],
				DepMin: dep, ArrMin: dep + block, BlockMin: block, Seats: seats, Equipment: eq, Tail: tail}
			if sells != "" {
				f.Marketing, f.MarketingNumber = sells, fmt.Sprintf("%04d", 5000+n[carrier])
			}
			m.Flights = append(m.Flights, f)
			dep += block + 60
		}
	}
	for i := 0; i < 4; i++ {
		line("AA", fmt.Sprintf("NA%d", i), "ORD", "BOS", 360+10*i, 120, 180, "320", "")
		line("BB", fmt.Sprintf("NB%d", i), "DEN", "LAX", 360+10*i, 120, 180, "320", "")
	}
	for i := 0; i < 6; i++ {
		line("RR", fmt.Sprintf("NRA%d", i), "ORD", "MSN", 400+10*i, 60, 76, "E75", "AA")
	}
	for i := 0; i < 4; i++ {
		line("RR", fmt.Sprintf("NRB%d", i), "DEN", "ORD", 400+10*i, 60, 76, "E75", "BB")
	}
	for i := 0; i < 2; i++ {
		line("RR", fmt.Sprintf("NRR%d", i), "ORD", "MSN", 700+10*i, 60, 76, "E75", "")
	}
	// 12 flights for AA and 8 for BB move.
	if moved := world.FoldRegionals(m, 0); moved != 20 {
		t.Fatalf("%d flights moved to the carriers that sell them, want 20", moved)
	}
	return m
}

// sellerOf is the carrier that sells a duty's flights, from the duty's
// name.
func sellerOf(duty string) string {
	seller, _, _ := strings.Cut(duty, "/")
	return seller
}

// A flight that a regional carrier flies for another carrier is staffed
// from the regional carrier's roster, and no duty has the crews of 2
// carriers.
//
// By hand: an aircraft's 2 legs are one duty, so RR's roster has 6 duties
// on AA's flights, 4 on BB's and 2 on its own: 12. AA's roster has its 4
// own duties and BB's its 4. A 76-seat aircraft has a captain, a first
// officer and 2 flight attendants.
func TestARegionalFlightIsStaffedFromItsOperatorsRoster(t *testing.T) {
	m := regionalWorld(t)
	w := New(m, day, nil)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("a calm day with full rosters cancels nothing: %+v", p.Summary)
	}
	want := map[string]map[string]int{"RR": {"AA": 6, "BB": 4, "RR": 2}, "AA": {"AA": 4}, "BB": {"BB": 4}}
	for code, by := range want {
		r := w.Roster(code)
		if r == nil {
			t.Fatalf("%s has no roster", code)
		}
		got := map[string]int{}
		for id, ds := range r.duties {
			got[sellerOf(id)]++
			for _, i := range append(append([]int32(nil), ds.crew...), ds.off...) {
				if !strings.HasPrefix(r.Members[i].ID, code+"-") {
					t.Errorf("duty %s in %s's roster has the member %s", id, code, r.Members[i].ID)
				}
			}
			if code == "RR" && len(ds.crew)+ds.short != 4 {
				t.Errorf("duty %s has a crew of %d, want 4 for 76 seats", id, len(ds.crew)+ds.short)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(by) {
			t.Errorf("%s's roster has duties by seller %v, want %v", code, got, by)
		}
	}
	// The seat of AA reads the crew of its flight AA5001 on NRA0, and the
	// names are RR's.
	names := w.CrewOf("AA", "NRA0", 1)
	if len(names) < 3 || !strings.HasPrefix(names[0], "CA RR-CA-") {
		t.Errorf("the crew of AA's duty on NRA0 is %v, want RR's captain first", names)
	}
	if id := strings.Fields(names[0])[1]; true {
		if mv, ok := w.Member("AA", id); !ok || mv.ID != id || mv.Fleet != Regional {
			t.Errorf("AA cannot read the record of %s, who flies for it: %+v %v", id, mv, ok)
		}
	}
	// RR's share of its flying for each carrier, by block minutes.
	r := w.Roster("RR")
	for seller, want := range map[string]float64{"AA": 0.5, "BB": 1.0 / 3, "RR": 1.0 / 6, "ZZ": 0} {
		if got := r.share(seller); got < want-1e-9 || got > want+1e-9 {
			t.Errorf("RR flies %.4f of its block minutes for %s, want %.4f", got, seller, want)
		}
	}
}

// Each carrier is charged for the crews that fly its flights: its own
// crews for the flights that it flies, and the regional carrier's crews,
// at the regional carrier's agreements, for the flights that the
// regional carrier flies for it.
//
// By hand: RR's 12 duties are charged 6 to AA, 4 to BB and 2 to RR. RR's
// reserves on call are charged by block minutes, a half, a third and a
// sixth: AA pays 3 times what RR does and BB pays 2 times. AA's own
// roster costs what it costs in a world with no regional carrier.
func TestTheCarrierThatSellsAFlightIsChargedForItsCrew(t *testing.T) {
	m := regionalWorld(t)
	w := New(m, day, nil)
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	const end = 24 * 60
	own, ok := w.Costs("RR", end)
	if !ok {
		t.Fatal("RR has no costs")
	}
	forAA, okA := w.Purchased("AA", end)
	forBB, okB := w.Purchased("BB", end)
	if !okA || !okB {
		t.Fatalf("AA and BB buy no crews: %v %v", okA, okB)
	}
	if own.Duties != 2 || forAA.Duties != 6 || forBB.Duties != 4 {
		t.Fatalf("the duties charged are RR %d, AA %d, BB %d, want 2, 6 and 4", own.Duties, forAA.Duties, forBB.Duties)
	}
	// The test adds up RR's duties again, by the carrier that sells each.
	r := w.Roster("RR")
	pay := map[string]int64{}
	for id, ds := range r.duties {
		r.price(ds)
		pay[sellerOf(id)] += ds.pay
	}
	if own.Pay != pay["RR"] || forAA.Pay != pay["AA"] || forBB.Pay != pay["BB"] || pay["AA"] <= 0 || pay["BB"] <= 0 || pay["RR"] <= 0 {
		t.Errorf("the pay charged is RR %d, AA %d, BB %d, and the duties add up to %v", own.Pay, forAA.Pay, forBB.Pay, pay)
	}
	if own.Reserves <= 0 {
		t.Fatalf("RR has no reserves on call: %+v", own)
	}
	// Each share is rounded down to a cent.
	near := func(got, want int64) bool { return got-want <= 3 && want-got <= 3 }
	if !near(forAA.Reserves, 3*own.Reserves) || !near(forBB.Reserves, 2*own.Reserves) {
		t.Errorf("the reserves charged are RR %d, AA %d, BB %d, want 1, 3 and 2 parts", own.Reserves, forAA.Reserves, forBB.Reserves)
	}
	if _, ok := w.Purchased("RR", end); ok {
		t.Error("RR is charged for crews that another carrier flies for it, and none does")
	}
	// AA's own people cost what they cost with no regional carrier.
	alone := &world.Manifest{Airports: m.Airports, Carriers: m.Carriers}
	for _, f := range m.Flights {
		if f.Operator == "" && f.Carrier == "AA" {
			alone.Flights = append(alone.Flights, f)
		}
	}
	wa := New(alone, day, nil)
	dayplan.BuildWith(alone, day, noDelay, dayplan.Options{Calm: true, Staff: wa})
	a, _ := w.Costs("AA", end)
	b, _ := wa.Costs("AA", end)
	if a != b || a.Duties != 4 {
		t.Errorf("AA's own crews cost %+v with a regional carrier and %+v without", a, b)
	}
}

// A copy of the rosters for one carrier has the roster of the regional
// carrier that flies for it. The regional carrier's members who fly
// today for another carrier are not free in the copy.
//
// By hand: the copy for AA staffs AA's 4 own duties and RR's 6 duties on
// AA's flights. RR's members on its 4 duties for BB and its 2 own duties
// stay on them: 6 duties of 4 members, 24 at the least.
func TestACopyForACarrierKeepsTheRegionalCrewsOfTheOthersBusy(t *testing.T) {
	m := regionalWorld(t)
	w := New(m, day, nil)
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	c := w.Clone("AA")
	rr, cr := w.Roster("RR"), c.Roster("RR")
	if cr == nil || c.Roster("AA") == nil {
		t.Fatal("the copy for AA has no roster for AA or for RR, which flies for it")
	}
	if c.Roster("BB") != nil {
		t.Error("the copy for AA has BB's roster")
	}
	busy := 0
	for i := range rr.Members {
		was, is := rr.Members[i].duty, cr.Members[i].duty
		switch {
		case was == "" || sellerOf(was) == "AA":
			if is != "" {
				t.Errorf("%s was on %q and is on %q in the copy, want free", rr.Members[i].ID, was, is)
			}
		case is != was:
			t.Errorf("%s was on %q and is on %q in the copy, want the same duty", rr.Members[i].ID, was, is)
		default:
			busy++
		}
	}
	if busy < 24 {
		t.Errorf("%d of RR's members are busy in the copy, want 24 or more", busy)
	}
	// The copy staffs AA's day, and only AA's.
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: c})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("the copy cancels flights on a calm day: %+v", p.Summary)
	}
	if len(cr.duties) != 6 || len(c.Roster("AA").duties) != 4 {
		t.Errorf("the copy staffed %d duties from RR's roster and %d from AA's, want 6 and 4", len(cr.duties), len(c.Roster("AA").duties))
	}
	for id := range cr.duties {
		if sellerOf(id) != "AA" {
			t.Errorf("the copy for AA staffed %s", id)
		}
	}
}

// A machine that runs AA and not BB or RR keeps the part of RR's roster
// that flies for AA.
//
// By hand: that part flies 12 legs of 60 minutes, all for AA, in 6
// duties. BB's flights and RR's own are not staffed on this machine.
func TestAMachineKeepsThePartOfARegionalRosterThatFliesForItsCarriers(t *testing.T) {
	m := regionalWorld(t)
	w := New(m, day, func(code string) bool { return code == "AA" })
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
	if p.Summary.Cancelled != 0 {
		t.Fatalf("a calm day cancels nothing: %+v", p.Summary)
	}
	r := w.Roster("RR")
	if r == nil {
		t.Fatal("the machine that runs AA has no roster for RR, which flies for AA")
	}
	if r.flownAll != 720 || r.share("AA") != 1 || len(r.duties) != 6 {
		t.Errorf("RR's roster here flies %d block minutes, %.2f of them for AA, in %d duties, want 720, 1 and 6", r.flownAll, r.share("AA"), len(r.duties))
	}
	if w.Roster("BB") != nil {
		t.Error("the machine that runs AA has a roster for BB")
	}
}

// The pilots of a ferry are of the carrier that flies the aircraft. NRA0
// is an aircraft of 76 seats that RR flies for AA, and its line begins at
// Chicago. It stood for the night at Boston, which is no crew base of RR.
// 2 reserve pilots of RR from Chicago, RR's hub, ride the 0600 of AA's own
// NA0, which is at Boston at 0800. They fly the ferry of 2 hours from
// 0830. AA's own pilots do not fly an aircraft of RR.
func TestThePilotsOfAFerryAreOfTheCarrierThatFliesTheAircraft(t *testing.T) {
	m := regionalWorld(t)
	w := New(m, day, nil)
	r := w.Roster("RR")
	well(r)
	for i := range r.Members {
		if r.Members[i].Reserve {
			r.Members[i].hist = history{}
		}
	}
	// The bases of RR are Chicago, its hub, and Denver, where 4 of its
	// lines begin their day and 4 end it. Madison is no base: each line
	// that comes to it begins and ends its day at Chicago. Until 1 January
	// 2027 a base was a station with a tenth of the departures, Madison
	// was a base of RR by its 8 departures of 24, and Denver was one too.
	if w.Base("AA", "NRA0", "BOS") || w.BaseFor("AA", "NRA0", "BOS") != "ORD" || w.Base("AA", "NRA0", "MSN") || w.BaseFor("AA", "NRA0", "MSN") != "ORD" || !w.Base("BB", "NRB0", "DEN") || w.Base("AA", "NA0", "DEN") || len(r.Bases) != 2 {
		t.Fatalf("the bases for an aircraft that RR flies for AA: RR has %v; at BOS %v, for BOS %q, at MSN %v, for MSN %q; at DEN for an aircraft that RR flies for BB %v; AA's own aircraft at DEN %v",
			r.Bases, w.Base("AA", "NRA0", "BOS"), w.BaseFor("AA", "NRA0", "BOS"), w.Base("AA", "NRA0", "MSN"), w.BaseFor("AA", "NRA0", "MSN"), w.Base("BB", "NRB0", "DEN"), w.Base("AA", "NA0", "DEN"))
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"AA/NRA0": "BOS"}})
	var first world.Flight
	for _, f := range m.Flights {
		if f.Tail == "NRA0" && f.From == "ORD" {
			first = f
		}
	}
	if a := p.Of(first); a.Reason != "no aircraft: NRA0 is at BOS" {
		t.Fatalf("the first leg of NRA0 with the aircraft at Boston: %+v", a)
	}
	var ride world.Flight
	for _, f := range m.Flights {
		if f.Tail == "NA0" && f.From == "ORD" {
			ride = f
		}
	}
	if ride.To != "BOS" || ride.DepMin != 6*60 || ride.ArrMin != 8*60 {
		t.Fatalf("the flight that the pilots ride: %+v", ride)
	}
	fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "AA", Aircraft: "NRA0", From: "BOS", To: "ORD", Dep: dayplan.FerryNotice, Block: 120, Before: dayplan.Key(first), Base: "ORD", Ride: &ride}, 0)
	if fe.Failed != "" || fe.Out != 8*60+30 || fe.In != 10*60+30 {
		t.Fatalf("the ferry: %+v\nwant off 0830, in 1030", fe)
	}
	ds := r.duties["AA/NRA0/"+fe.Number]
	if ds == nil || len(ds.crew) != 2 {
		t.Fatalf("RR's roster has the ferry's duty as %+v", ds)
	}
	for _, i := range ds.crew {
		if mb := r.Members[i]; !strings.HasPrefix(mb.ID, "RR-") || mb.Base != "ORD" || mb.Fleet != Regional || !mb.Reserve {
			t.Errorf("a pilot of the ferry: %+v", mb)
		}
	}
	w.Unassign(dayplan.DutyRef{Carrier: "AA", Tail: "NRA0", N: 9001})
	if r.duties["AA/NRA0/"+fe.Number] != nil {
		t.Error("the ferry's duty is still in RR's roster after it was let go")
	}
}
