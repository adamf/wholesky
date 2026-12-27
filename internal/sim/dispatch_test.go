package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	jd "github.com/adamf/jetway/pkg/dispatch"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// dispatchLeg is a flight of the dispatch tests: 1,000 km and 2 hours on
// an Airbus A320 of 180 seats.
func dispatchLeg(n, from, to string, dep int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Equipment: "320", Seats: 180, KM: 1000, Tail: tail}
}

// dispatchWorld is a carrier of the United States with 1 aircraft that
// flies HUB-OUT-HUB-OUT as UA1, UA2 and UA3. The 4 airports are on 1
// meridian inside the contiguous states: ALT is 111 km from OUT and ALH is
// 111 km from HUB, and each has a departure, so each is the alternate of
// the other. A gallon is $2.00 at each airport, and $2.60 at OUT. Each
// airport has 10 minutes of taxi out and 5 in. UA1 has 150 passengers.
// The clock is at 0820. more is flights that a test adds.
func dispatchWorld(t *testing.T, more ...world.Flight) (*Sim, func(number string) world.Flight) {
	t.Helper()
	at := func(iata string, lat float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Country: "United States", Lat: lat, Lon: -100, TZ: "UTC"}
	}
	m := &world.Manifest{
		Airports: []world.Airport{at("HUB", 40), at("OUT", 43), at("ALT", 44), at("ALH", 39)},
		Carriers: []world.Carrier{{Designator: "UA", ICAO: "UAL", Country: "United States", Hub: "HUB"}},
		// The legs of the aircraft are not in the order of their times.
		Flights: append([]world.Flight{dispatchLeg("0002", "OUT", "HUB", 780, "N1"), dispatchLeg("0003", "HUB", "OUT", 1000, "N1"), dispatchLeg("0001", "HUB", "OUT", 600, "N1"),
			dispatchLeg("0011", "ALT", "HUB", 300, "N11"), dispatchLeg("0013", "ALH", "HUB", 300, "N13")}, more...),
	}
	day := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	airports := map[string]world.Airport{}
	for _, a := range m.Airports {
		airports[a.IATA] = a
	}
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, airports: airports,
		Flights: map[string][]world.Flight{"UA": m.Flights}, Ledger: revenue.New(), BookingDate: day, Airline: airline.New(time.Second),
		log:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		seatsFeed: map[string]int{revenue.Key("UA", "0001", "HUB"): 150},
		fate:      dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Taxi: func(string, int) (int, int) { return 10, 5 }})}
	s.clock.Sync(time.Now(), 500, 0)
	s.desk.price = func(iata string) float64 {
		switch iata {
		case "OUT":
			return 2.60
		case "ALT":
			return 3.00
		}
		return 2.00
	}
	return s, func(number string) world.Flight {
		for _, f := range m.Flights {
			if f.Number == number {
				return f
			}
		}
		t.Fatalf("the world has no UA%s", number)
		return world.Flight{}
	}
}

// The figures of the Airbus A320 from the table: 2.773 kg for 1 km at 829
// km/h is 2,298.8 kg an hour, and 1,954.0 in a hold. 40 per cent of the
// cycle's 816 kg in 26 minutes is 12.554 kg a minute of taxi. The rest of
// the cycle and the 274 kg are 763.6 kg. 1,000 km are 1,050 km of route
// and 75.995 minutes, so a trip burns 763.6 + 2,911.65 = 3,675.25 kg. The
// weight costs 2,298.8 / 66,000 = 0.03483 of each kilogram for each hour.
//
// UA1 leaves HUB for OUT under 14 CFR 121.639 in good weather: 10 minutes
// of taxi (126 kg), the trip, and 45 minutes of the cruise (1,725 kg). Its
// aircraft flies UA2 from OUT, where a gallon is $2.60 against $2.00: the
// fuel of UA2 is cheaper to carry. UA2 burns 15 minutes of taxi and its
// trip, 3,863.56 kg, so UA1 carries 3,864 kg, which cost 0.03483 x
// 75.995/60 x 3,864 = 170.46 kg to carry.
func TestTheReleaseOfAFlightAndItsFuelLine(t *testing.T) {
	s, fl := dispatchWorld(t)
	f1, f2, f3 := fl("0001"), fl("0002"), fl("0003")
	cargo, mail := host.DeadLoad(f1, s.BookingDate)
	r := s.releaseOf(f1, true)
	if r == nil {
		t.Fatal("UA1 has no release")
	}
	if r.rules != "14 CFR 121.639" || r.taxi != 126 || r.trip != 3846 || r.carry != 170 || r.contingency != 0 || r.alternate != 0 || r.reserve != 1725 || r.tanker != 3864 || r.block != 9561 || r.takeOff != 9435 {
		t.Errorf("UA1: rules %s, taxi %d, trip %d (carry %d), contingency %d, alternate %d, reserve %d, tanker %d, block %d, take-off %d; want 121.639, 126, 3846 (170), 0, 0, 1725, 3864, 9561, 9435",
			r.rules, r.taxi, r.trip, r.carry, r.contingency, r.alternate, r.reserve, r.tanker, r.block, r.takeOff)
	}
	// The alternate is ALT, 111 km and 8 minutes from OUT. The rules do not
	// require it in this weather, and the flight carries no fuel to it.
	if r.alt != "ALT" || r.altKM != 111 || r.altMin != 8 || r.required || r.carried || r.routeMin != 76 || r.at != 500 {
		t.Errorf("UA1: alternate %s at %d km and %d minutes, required %v, carried %v, route %d minutes, released at %d", r.alt, r.altKM, r.altMin, r.required, r.carried, r.routeMin, r.at)
	}
	// 150 passengers at 100 kg, and the cargo and the mail: the aircraft
	// weighs 42,600 kg.
	if cargo == 0 || mail == 0 {
		t.Fatalf("UA1 has %d kg of cargo and %d kg of mail: the test reads neither", cargo, mail)
	}
	if want := int32(42600 + 15000 + cargo + mail); r.zeroFuel != want || r.passengers != 150 || r.cargo != int32(cargo+mail) || len(r.over) != 0 {
		t.Errorf("UA1: %d kg with no fuel, %d passengers and %d kg of cargo, over %v; want %d, 150 and %d", r.zeroFuel, r.passengers, r.cargo, r.over, want, cargo+mail)
	}
	// The saving: 3,864 kg at $2.60 a gallon less 4,034.46 kg at $2.00, at
	// 3.04 kg a gallon, is $650.48.
	if r.saving != 65048 {
		t.Errorf("UA1: the fuel for the next leg saves %d cents, want 65048", r.saving)
	}
	// The plan of the day has the alternate and the minutes that the
	// flight can hold. It has the 3,864 kg of UA2 over its reserve, and the
	// way to ALT takes 1,086.79 kg of them: 2,777.21 kg at 1,954.0 kg an
	// hour are 85 minutes.
	if a := s.fate.Of(f1); a.Alternate != "ALT" || a.AltMin != 8 || a.CanHold != 85 || r.hold != 85 {
		t.Errorf("the plan has the alternate %q in %d minutes and a hold of %d for UA1, want ALT, 8 and 85", a.Alternate, a.AltMin, a.CanHold)
	}
	// The fuel line of UA1: it burns 126 + 3,846 kg and 5 minutes of taxi
	// in (62.77 kg), and takes that and the 3,864 kg at HUB: 7,898.77 kg,
	// 2,598.28 gallons, $5,196.56.
	if got := s.fuelCost(f1, s.fate.Of(f1), 1); got != 519656 {
		t.Errorf("the fuel line of UA1 is %d cents, want 519656", got)
	}
	// UA2 has the 3,864 kg in its tanks. It burns 126 + 3,676 + 62.77 kg,
	// and takes the 0.77 kg that are missing at OUT: 66 cents.
	r2 := s.releaseOf(f2, true)
	if r2.tankerIn != 3864 || r2.tanker != 0 || r2.trip != 3676 || r2.block != 5527 || r2.alt != "ALH" || r2.passengers != 0 {
		t.Errorf("UA2: %d kg from the leg before, tanker %d, trip %d, block %d, alternate %s; want 3864, 0, 3676, 5527, ALH", r2.tankerIn, r2.tanker, r2.trip, r2.block, r2.alt)
	}
	if got := s.fuelCost(f2, s.fate.Of(f2), 1); got != 66 {
		t.Errorf("the fuel line of UA2 is %d cents, want 66", got)
	}
	// A flight with more fuel in its tanks than it burns takes none.
	full := *r2
	full.tankerIn = 5000
	if got := full.uplift(dayplan.Flight{}, 5); got != 0 {
		t.Errorf("a flight with 5,000 kg from the leg before takes %.2f kg at its gate", got)
	}
	// UA3 is the last leg of its aircraft, and carries fuel for none. The
	// desk has not given its release. A route around an airspace adds 30
	// minutes to it: 106 minutes, and 3,675.25 + 1,149.41 = 4,824.66 kg. It
	// has 200 bookings for its 180 seats.
	s.seatsFeed[revenue.Key("UA", "0003", "HUB")] = 200
	s.fate.Update(f3, func(pf *dayplan.Flight) { pf.Route = 30 })
	if r3 := s.releaseOf(f3, false); r3.tanker != 0 || r3.at != -1 || r3.tankerIn != 0 || r3.routeMin != 106 || r3.trip != 4825 || r3.passengers != 180 {
		t.Errorf("UA3: tanker %d, released at %d, %d kg from the leg before, route %d minutes, trip %d, %d passengers; want 0, not released, 0, 106, 4825, 180",
			r3.tanker, r3.at, r3.tankerIn, r3.routeMin, r3.trip, r3.passengers)
	}
	if _, kept := s.desk.released[dayplan.Key(f3)]; kept {
		t.Error("the desk kept a release that it did not give")
	}
	// The desk gave UA1 its fuel for UA2. UA2 is then cancelled, and UA3
	// leaves from HUB: the fuel is not in its tanks there.
	s.fate.Update(f2, func(pf *dayplan.Flight) { pf.Cancelled = true })
	if r3 := s.releaseOf(f3, true); r3.tankerIn != 0 || r3.at != 500 {
		t.Errorf("UA3 has %d kg from UA1, which landed at another airport", r3.tankerIn)
	}
	// A new day has no release of the day before.
	s.newDay()
	if len(s.desk.released) != 0 {
		t.Errorf("the new day has %d releases of the day before", len(s.desk.released))
	}
	// A world with no price for fuel keeps the cost that it had.
	s.desk.price = nil
	if got := s.fuelCost(f1, s.fate.Of(f1), 777); got != 777 {
		t.Errorf("with no price the fuel line of UA1 is %d cents, want the 777 that it had", got)
	}
}

// The next leg of an aircraft is the next that flies, from the airport
// where the flight lands. UA4 leaves OUT for ALT after UA2 and UA3.
func TestTheFuelForTheNextLegThatFlies(t *testing.T) {
	s, fl := dispatchWorld(t, dispatchLeg("0004", "OUT", "ALT", 1200, "N1"))
	f1, f2, f3, f4 := fl("0001"), fl("0002"), fl("0003"), fl("0004")
	// With UA2 cancelled the next leg of UA1 is UA3, which leaves from HUB:
	// UA1 carries no fuel for it.
	s.fate.Update(f2, func(pf *dayplan.Flight) { pf.Cancelled = true })
	if r := s.releaseOf(f1, false); r.tanker != 0 {
		t.Errorf("UA1 carries %d kg for a leg that leaves from another airport", r.tanker)
	}
	// With UA3 cancelled too the next leg is UA4, from OUT, and UA1 carries
	// its fuel: the same 3,864 kg. UA4 has it in its tanks.
	s.fate.Update(f3, func(pf *dayplan.Flight) { pf.Cancelled = true })
	if r := s.releaseOf(f1, true); r.tanker != 3864 {
		t.Errorf("UA1 carries %d kg for UA4, want 3864", r.tanker)
	}
	if r := s.releaseOf(f4, true); r.tankerIn != 3864 {
		t.Errorf("UA4 has %d kg from UA1, want 3864", r.tankerIn)
	}
	// A leg that leaves from a third airport where fuel costs more: the
	// aircraft is not there, and UA1 carries nothing for it.
	s, fl = dispatchWorld(t, dispatchLeg("0006", "ALT", "HUB", 800, "N1"))
	s.fate.Update(fl("0002"), func(pf *dayplan.Flight) { pf.Cancelled = true })
	s.fate.Update(fl("0006"), func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason = false, "" })
	if next, ok := s.nextLeg(fl("0001")); !ok || next.Number != "0006" {
		t.Fatalf("the next leg of UA1 that flies is %v, want UA6", next)
	}
	if r := s.releaseOf(fl("0001"), false); r.tanker != 0 {
		t.Errorf("UA1 carries %d kg for a leg that leaves from ALT", r.tanker)
	}
	// A route of 30 minutes more is 30 minutes more of carrying: 3,864 kg
	// for 105.995 minutes cost 237.76 kg, and save $606.21.
	s, fl = dispatchWorld(t)
	s.fate.Update(fl("0001"), func(pf *dayplan.Flight) { pf.Route = 30 })
	if r := s.releaseOf(fl("0001"), false); r.tanker != 3864 || r.trip != 5063 || r.saving != 60621 {
		t.Errorf("UA1 on a longer route: tanker %d, trip %d, saving %d; want 3864, 5063, 60621", r.tanker, r.trip, r.saving)
	}
	// A flight of a carrier of the United States to or from an airport
	// outside the 48 contiguous states is a flag operation: 14 CFR 121.645,
	// with 10 per cent of its 76 minutes at the cruise burn, 291.19 kg, and
	// 30 minutes of a hold, 977 kg.
	s.airports["HNL"] = world.Airport{IATA: "HNL", Country: "United States", Lat: 21.3, Lon: -157.9, TZ: "UTC"}
	for _, f := range []world.Flight{dispatchLeg("0031", "HUB", "HNL", 900, ""), dispatchLeg("0032", "HNL", "HUB", 900, "")} {
		r, err := s.planRelease(f, dayplan.Flight{}, dispatchPolicy{}, 0)
		if err != nil || r.rules != "14 CFR 121.645" || r.contingency != 292 || r.reserve != 977 {
			t.Errorf("UA%s %s-%s: %v, rules %s, contingency %d, reserve %d; want 121.645, 292, 977", f.Number, f.From, f.To, err, r.rules, r.contingency, r.reserve)
		}
	}
	// A carrier of the United States is one with that country, or with a
	// hub at an airport of that country. Each other carrier plans under
	// the European scheme.
	for _, c := range []struct {
		country, hub, rules string
	}{{"United States", "HUB", "14 CFR 121.639"}, {"ALASKA", "HUB", "14 CFR 121.639"}, {"United States", "LHR", "14 CFR 121.639"}, {"Germany", "LHR", "CAT.OP.MPA.181"}, {"", "", "CAT.OP.MPA.181"}} {
		s.carriers["UA"] = world.Carrier{Designator: "UA", Country: c.country, Hub: c.hub}
		if got := s.rulesOf(fl("0001"), "N").Name; got != c.rules {
			t.Errorf("a carrier of %q with its hub at %q plans under %s, want %s", c.country, c.hub, got, c.rules)
		}
	}
	// A flight with no aircraft of its own in the schedule is a line of 1.
	if legs, i := s.lineOf(world.Flight{Carrier: "UA", Number: "0099"}); len(legs) != 1 || i != 0 {
		t.Errorf("a flight with no tail is in a line of %d legs at %d", len(legs), i)
	}
}

// The fuel for the next leg is for the next leg of the aircraft, and not
// of the line.
//
// A second aircraft, N2, flies UA21 from ALT to OUT at 0950 and UA22 from
// OUT to ALT at 1320. A gallon is $3.00 at ALT and $2.60 at OUT: UA21
// carries no fuel for its next leg. The 2 aircraft are at OUT at 1230, and
// the plan swaps them from that minute: N2 flies UA2 and UA3, and N1
// flies UA22.
//
// UA1 leaves HUB with N1 at 1000. Its aircraft flies UA22 next, from OUT,
// where fuel costs more: UA1 carries the 3,864 kg that UA22 burns, and
// UA22 has them in its tanks. UA2 has the aircraft of UA21, which carried
// none. Before, the desk took the legs of the line: UA2 had the 3,864 kg
// of an aircraft that it did not fly with, and UA22 had none.
func TestTheFuelForTheNextLegFollowsTheAircraft(t *testing.T) {
	s, fl := dispatchWorld(t, dispatchLeg("0021", "ALT", "OUT", 590, "N2"), dispatchLeg("0022", "OUT", "ALT", 800, "N2"))
	if _, err := s.fate.SwapFrom(s.Manifest, "UA", "N1", "N2", 500, 750); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ number, tail string }{{"0001", "N1"}, {"0021", "N2"}, {"0002", "N2"}, {"0022", "N1"}, {"0003", "N2"}} {
		if got := s.fate.Aircraft(fl(c.number)); got != c.tail {
			t.Fatalf("UA%s has the aircraft %s after the swap, want %s", c.number, got, c.tail)
		}
	}
	for _, c := range []struct{ number, next, prev string }{
		{"0001", "0022", ""}, {"0022", "", "0001"}, {"0021", "0002", ""}, {"0002", "0003", "0021"}, {"0003", "", "0002"},
	} {
		next, _ := s.nextLeg(fl(c.number))
		prev, _ := s.prevLeg(fl(c.number))
		if next.Number != c.next || prev.Number != c.prev {
			t.Errorf("the aircraft of UA%s flies %q next and flew %q before, want %q and %q", c.number, next.Number, prev.Number, c.next, c.prev)
		}
	}
	if r := s.releaseOf(fl("0021"), true); r.tanker != 0 {
		t.Errorf("UA21 carries %d kg from ALT, where fuel costs more", r.tanker)
	}
	if r := s.releaseOf(fl("0001"), true); r.tanker != 3864 {
		t.Errorf("UA1 carries %d kg for UA22, want 3864", r.tanker)
	}
	if r := s.releaseOf(fl("0022"), true); r.tankerIn != 3864 {
		t.Errorf("UA22 has %d kg from the leg before of its aircraft, want the 3864 of UA1", r.tankerIn)
	}
	if r := s.releaseOf(fl("0002"), true); r.tankerIn != 0 {
		t.Errorf("UA2 has %d kg from the leg before of its aircraft, want 0: UA21 carried none", r.tankerIn)
	}
	// A cancelled leg of the other line is passed over: with UA22
	// cancelled, the aircraft of UA1 has no next leg.
	s.fate.Update(fl("0022"), func(pf *dayplan.Flight) { pf.Cancelled = true })
	if next, ok := s.nextLeg(fl("0001")); ok {
		t.Errorf("with UA22 cancelled the aircraft of UA1 flies UA%s next, want no leg", next.Number)
	}
}

// The 2 levers. A release that the desk has given does not change. On a
// new day, with no fuel for the next leg, UA1 burns 3,864.77 kg at $2.00
// and UA2 the same at $2.60. With 20 extra minutes UA1 carries 651.33 kg
// more, which cost 28.73 kg to carry.
func TestTheLeversOfTheDispatchDesk(t *testing.T) {
	s, fl := dispatchWorld(t)
	f1, f2 := fl("0001"), fl("0002")
	if s.releaseOf(f1, true).tanker != 3864 {
		t.Fatal("UA1 does not carry fuel for UA2 under the default policy")
	}
	if got := s.dispatchPolicyText("UA", "tanker") + ", " + s.dispatchPolicyText("UA", "extrafuel"); got != "on, 0 minutes over the rules" {
		t.Errorf("the default policy is %q", got)
	}
	res, err := s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: " OFF "})
	if err != nil || !strings.Contains(res, "No flight carries fuel for the next leg") || !strings.Contains(res, "the fuel of its rules and no more") {
		t.Fatalf("the tanker lever: %q, %v", res, err)
	}
	if got := s.dispatchPolicyText("UA", "tanker"); got != "off" {
		t.Errorf("the policy is %q after the lever, want off", got)
	}
	if got := s.releaseOf(f1, true).tanker; got != 3864 {
		t.Errorf("the release that the desk gave UA1 has %d kg for the next leg after the lever, want the 3864 that it had", got)
	}
	// The next day.
	s.desk.reset()
	if r := s.releaseOf(f1, true); r.tanker != 0 || r.trip != 3676 || r.block != 5527 || r.saving != 0 {
		t.Errorf("UA1 with no fuel for the next leg: tanker %d, trip %d, block %d, saving %d; want 0, 3676, 5527, 0", r.tanker, r.trip, r.block, r.saving)
	}
	if a, b := s.fuelCost(f1, s.fate.Of(f1), 1), s.fuelCost(f2, s.fate.Of(f2), 1); a != 254261 || b != 330539 {
		t.Errorf("the fuel lines of UA1 and UA2 are %d and %d cents, want 254261 and 330539", a, b)
	}
	for _, bad := range []airline.Action{{Kind: "tanker", Policy: "maybe"}, {Kind: "tanker"}, {Kind: "extrafuel", Minutes: -1}, {Kind: "extrafuel", Minutes: 121}} {
		if _, err := s.actDispatch("UA", bad); err == nil {
			t.Errorf("the desk took the lever %+v", bad)
		}
	}
	if got := s.dispatchPolicyText("UA", "extrafuel") + ", " + s.dispatchPolicyText("UA", "tanker"); got != "0 minutes over the rules, off" {
		t.Errorf("a lever that the desk refused left the policy %q", got)
	}
	if res, err = s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "on"}); err != nil || !strings.Contains(res, "when that saves money") {
		t.Fatalf("the tanker lever back on: %q, %v", res, err)
	}
	if _, err = s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "off"}); err != nil {
		t.Fatal(err)
	}
	res, err = s.actDispatch("UA", airline.Action{Kind: "extrafuel", Minutes: 120})
	if err != nil || !strings.Contains(res, "120 minutes of holding fuel over its rules") {
		t.Fatalf("the extrafuel lever at its most: %q, %v", res, err)
	}
	if _, err = s.actDispatch("UA", airline.Action{Kind: "extrafuel", Minutes: 20}); err != nil {
		t.Fatal(err)
	}
	if got := s.dispatchPolicyText("UA", "extrafuel"); got != "20 minutes over the rules" {
		t.Errorf("the policy is %q after the lever", got)
	}
	// Another carrier has the default policy.
	if got := s.dispatchPolicyText("LH", "extrafuel"); got != "0 minutes over the rules" {
		t.Errorf("a carrier that set nothing has the policy %q", got)
	}
	s.desk.reset()
	// 20 minutes at 1,954.0 kg an hour are 651.33 kg: 652. The trip is
	// 3,675.25 + 28.73 = 3,703.98 kg. The flight has no fuel for its
	// alternate, which is 1,086.79 kg away: it cannot hold.
	r := s.releaseOf(f1, true)
	if r.extra != 652 || r.extraMin != 20 || r.carry != 29 || r.trip != 3704 || r.block != 6207 || r.hold != 0 {
		t.Errorf("UA1 with 20 extra minutes: extra %d (%d minutes), carry %d, trip %d, block %d, hold %d; want 652 (20), 29, 3704, 6207, 0", r.extra, r.extraMin, r.carry, r.trip, r.block, r.hold)
	}
	// A weather system over OUT from 1000 to 1500 with a factor of 0.6: a
	// ceiling of 1,200 feet. The rules require the alternate, and UA1
	// carries 1,086.79 kg to it: 1,087. The weight of that and of the extra
	// fuel costs 0.03483 x 75.995/60 x 1,738.12 = 76.68 kg. It can hold on
	// its 652 kg for 20 minutes.
	s.desk.reset()
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: "W1", Start: 600, End: 900, Factor: 0.6, Airports: []string{"OUT"}}}, nil, 500)
	r = s.releaseOf(f1, true)
	if !r.required || !r.carried || r.why != "ceiling 1200 ft is under 2,000 ft" || r.alternate != 1087 || r.trip != 3752 || r.carry != 77 || r.hold != 20 {
		t.Errorf("UA1 in weather: required %v, carried %v (%s), alternate %d, trip %d, carry %d, hold %d; want true, true, 1087, 3752, 77, 20", r.required, r.carried, r.why, r.alternate, r.trip, r.carry, r.hold)
	}
	if a := s.fate.Of(f1); a.Alternate != "ALT" || a.AltMin != 8 || a.CanHold != 20 {
		t.Errorf("the plan has the alternate %q in %d minutes and a hold of %d for UA1, want ALT, 8 and 20", a.Alternate, a.AltMin, a.CanHold)
	}
	// 28 minutes later at its alternate, it has burned the 1,087 kg that it
	// carried for the way and 20 minutes of a hold: 126 + 3,752 + 62.77 +
	// 1,087 + 651.33 kg.
	if got := r.burn(dayplan.Flight{AirHold: 28, Divert: "ALT", DivertWhy: dayplan.ShutWeather}, 5); math.Abs(got-5679.10) > 0.01 {
		t.Errorf("UA1 to its alternate burns %.2f kg, want 5679.10", got)
	}
	// UA2 flies to HUB, where the weather is good.
	if r2 := s.releaseOf(f2, true); r2.required || r2.alternate != 0 {
		t.Errorf("UA2 to good weather: required %v, alternate %d", r2.required, r2.alternate)
	}
}

// The fuel that a flight burns when it holds in the air and when it goes
// to its alternate. UA1 burns 126 kg of taxi, 3,676 kg of trip and 62.77
// kg of taxi in: 3,864.77 kg. 20 minutes of a hold are 651.33 kg more.
// The way to ALT is 763.6 + 323.19 = 1,086.79 kg.
func TestTheFuelOfAHoldAndOfTheWayToTheAlternate(t *testing.T) {
	s, fl := dispatchWorld(t)
	if _, err := s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "off"}); err != nil {
		t.Fatal(err)
	}
	f1 := fl("0001")
	r := s.releaseOf(f1, true)
	near := func(got, want float64) bool { return math.Abs(got-want) < 0.01 }
	if got := r.burn(dayplan.Flight{}, 5); !near(got, 3864.77) {
		t.Errorf("UA1 burns %.2f kg, want 3864.77", got)
	}
	if got := r.burn(dayplan.Flight{AirHold: 20}, 5); !near(got, 4516.10) {
		t.Errorf("UA1 with a hold of 20 minutes burns %.2f kg, want 4516.10", got)
	}
	// 28 minutes later at its alternate: 20 of a hold and the 8 of the way.
	away := dayplan.Flight{AirHold: 28, Divert: "ALT", DivertWhy: dayplan.ShutClosed}
	if got := r.burn(away, 5); !near(got, 5602.89) {
		t.Errorf("UA1 to its alternate after 20 minutes burns %.2f kg, want 5602.89", got)
	}
	// A flight that went to a nearer airport than its alternate, 5 minutes
	// away, has no hold in those minutes.
	if got := r.burn(dayplan.Flight{AirHold: 5, Divert: "ALT", DivertWhy: dayplan.ShutClosed}, 5); !near(got, 4951.56) {
		t.Errorf("UA1 to an airport 5 minutes away burns %.2f kg, want 4951.56", got)
	}
	// A flight that a night rule sends to another airport has no hold and
	// no way to an alternate in its time.
	if got := r.burn(dayplan.Flight{Divert: "ALT"}, 5); !near(got, 3864.77) {
		t.Errorf("UA1 to another airport for a night rule burns %.2f kg, want 3864.77", got)
	}
	// It takes at its gate what it burns: 5,602.89 kg are 1,843.06 gallons
	// and $3,686.11 at HUB.
	if got := s.fuelCost(f1, away, 1); got != 368611 {
		t.Errorf("the fuel line of UA1 to its alternate is %d cents, want 368611", got)
	}
	if text := alternateText(f1, dayplan.Flight{AirHold: 28, Divert: "ALT", DivertWhy: dayplan.ShutWeather, CurfewAt: "OUT"}); text != "lands at its alternate ALT, 28 minutes later than its time: OUT has weather under the limits when it comes" {
		t.Errorf("the desk says %q", text)
	}
	if text, choice := nightText(f1, dayplan.Flight{AirHold: 28, Divert: "ALT", DivertWhy: dayplan.ShutClosed, CurfewAt: "OUT"}); text != "lands at its alternate ALT, 28 minutes later than its time: OUT is closed when it comes" || choice != dayplan.CurfewDivert {
		t.Errorf("the desk says %q (%s)", text, choice)
	}
	if text, _ := nightText(f1, dayplan.Flight{Divert: "ALT", CurfewAt: "OUT"}); text != "lands at ALT: OUT is closed for the night when it comes" {
		t.Errorf("of a night rule the desk says %q", text)
	}
	for why, want := range map[string]string{dayplan.ShutClosed: "AIRPORT CLOSED", dayplan.ShutWeather: "WEATHER", "": "NIGHT RULE"} {
		if got := diversionReason(why); got != want {
			t.Errorf("the diversion message says %q for %q, want %q", got, why, want)
		}
	}
	// The passengers of a flight that landed 444 km from its airport are
	// flown on when that airport takes landings again. OUT is closed from
	// 1140 to 1500. The flight is at its gate at ALH at 1200, and the way
	// on by air takes 30 and 58 minutes: the passengers are at OUT at 1500.
	s.fate.Inject(s.Manifest, nil, []dayplan.GroundStop{{Airport: "OUT", Start: 700, End: 900, Departures: true}}, 500)
	if how, landed, there, km, ok := s.carriedOn(f1, dayplan.Flight{Divert: "ALH", DivertWhy: dayplan.ShutClosed}); !ok || how != flownOn || landed != 720 || there != 900 || km != 445 {
		t.Errorf("the passengers are %s from %d and at OUT at %d, %d km; want flown on, 720, 900, 445", how, landed, there, km)
	}
}

// A flight of 7,000 km on the same aircraft: 532 minutes, and a trip of
// 763.6 + 20,381.55 = 21,145.15 kg at the weight of the figures. The
// figures are for a reserve of 1,725 kg, which is the 1,724.11 kg of 45
// minutes as the plan rounds it: the flight lands 0.89 kg lighter, and
// in 8.87 hours that saves 0.27 kg. The trip is 21,145 kg. With its taxi
// and its 45 minutes the flight needs 22,996 kg, which is 1,150 kg more
// than the tanks hold. With 180 passengers it leaves its cargo and all
// 2,880 kg of its bags, and is still 2,590 kg over its take-off limit of
// 78,000 kg.
func TestAFlightThatIsOverItsLimitsOnTheDesk(t *testing.T) {
	long := dispatchLeg("0021", "HUB", "OUT", 900, "N21")
	long.KM = 7000
	s, fl := dispatchWorld(t, long)
	f := fl("0021")
	s.seatsFeed[revenue.Key("UA", "0021", "HUB")] = 180
	cargo, mail := host.DeadLoad(f, s.BookingDate)
	r := s.releaseOf(f, true)
	if r.trip != 21145 || r.block != 22996 || r.cargo != 0 || r.cargoLeft != int32(cargo+mail) || r.bagsLeft != 2880 || r.passengers != 180 || r.tanker != 0 {
		t.Errorf("UA21: trip %d, block %d, cargo %d and %d left, bags left %d, passengers %d; want 21145, 22996, 0 and %d, 2880, 180", r.trip, r.block, r.cargo, r.cargoLeft, r.bagsLeft, r.passengers, cargo+mail)
	}
	if want := []jd.Excess{{Limit: jd.LimitTakeOff, Kg: 2590}, {Limit: jd.LimitFuel, Kg: 1150}}; fmt.Sprint(r.over) != fmt.Sprint(want) {
		t.Errorf("UA21 is over %v, want %v", r.over, want)
	}
	v := s.releaseView(f, s.fate.Of(f), r)
	if want := []string{"take-off weight by 2590 kg", "fuel capacity by 1150 kg"}; fmt.Sprint(v.Over) != fmt.Sprint(want) || v.CargoLeftKg != cargo+mail || v.BagsLeftKg != 2880 || v.TakeOffKg != 80590 || v.Released != "0820" {
		t.Errorf("the release of UA21: over %v, cargo left %d, bags left %d, take-off %d, released %q", v.Over, v.CargoLeftKg, v.BagsLeftKg, v.TakeOffKg, v.Released)
	}
	if !strings.HasSuffix(v.Text, fmt.Sprintf("leaves %d kg of cargo and 2880 kg of bags · over: take-off weight by 2590 kg, fuel capacity by 1150 kg", cargo+mail)) {
		t.Errorf("the release of UA21 in 1 line: %q", v.Text)
	}
	// The desk's day has it as a flight that leaves payload and as a
	// flight over a limit, and its list has it before the desk gives it.
	s.desk.reset()
	d, err := seatWorld{s}.Dispatch("UA", airline.DispatchQuery{})
	if err != nil || len(d.Releases) != 1 || d.Releases[0].Flight != "UA0021" || d.Releases[0].Released != "" {
		t.Fatalf("the desk's list: %v, %+v", err, d.Releases)
	}
	on := true
	d, _ = seatWorld{s}.Dispatch("UA", airline.DispatchQuery{Tanker: &on})
	if day := d.Trial.InForce; day.LeftBehind != 1 || day.CargoLeftKg != int64(cargo+mail) || day.BagsLeftKg != 2880 || day.Over != 1 || day.Flights != 6 {
		t.Errorf("the day with UA21: %+v", day)
	}
}

// The dispatch desk as the server gives it: the day of the releases that
// the desk has given, the release of 1 flight, and the money of a policy
// before the seat sets it. A flight with no fuel to carry burns 3,864.77
// kg: $2,542.61 at $2.00 a gallon, $3,305.39 at OUT and $3,813.92 at ALT.
// Under the default policy the 5 flights cost $5,196.56 (UA1), $0.66
// (UA2), $2,542.61 (UA3 and the flight from ALH) and $3,813.92 (the flight
// from ALT). With no fuel for the next leg UA1 costs $2,542.61 and UA2
// $3,305.39: $650.78 more.
func TestTheDispatchDeskAndTheTrialOfAPolicy(t *testing.T) {
	s, fl := dispatchWorld(t)
	w := seatWorld{s}
	v, err := w.Dispatch("ua", airline.DispatchQuery{})
	if err != nil {
		t.Fatal(err)
	}
	// At 0820 the 2 flights of 0500 have left. No release has anything to
	// say.
	if v.Carrier != "UA" || v.Policy != (airline.DispatchPolicy{Tanker: true}) || v.Day.Flights != 2 || v.Day.BlockKg != 2*5527 || v.Day.BurnKg != 2*3865 || v.Day.FuelCost != 254261+381392 || len(v.Releases) != 0 || v.Flight != nil || v.Trial != nil {
		t.Errorf("the desk at 0820: %+v", v)
	}
	if !strings.Contains(v.PolicyText, "the fuel of its rules and no more") || !strings.Contains(v.PolicyText, "when that saves money") {
		t.Errorf("the policy in words: %q", v.PolicyText)
	}
	// The release of UA1, which the desk has not given yet.
	v, err = w.Dispatch("UA", airline.DispatchQuery{Flight: "ua0001", Board: "HUB"})
	if err != nil || v.Flight == nil {
		t.Fatalf("the release of UA1: %v, %+v", err, v.Flight)
	}
	rel := *v.Flight
	if rel.Released != "" || rel.Rules != "14 CFR 121.639" || rel.Alternate != "ALT" || rel.AlternateKM != 111 || rel.AlternateRequired || rel.RouteMin != 76 || rel.To != "OUT" || rel.Type != "320" ||
		rel.TaxiKg != 126 || rel.TripKg != 3846 || rel.CarryKg != 170 || rel.ReserveKg != 1725 || rel.TankerKg != 3864 || rel.BlockKg != 9561 || rel.TankerSaving != 65048 || rel.FuelCost != 519656 {
		t.Errorf("the release of UA1: %+v", rel)
	}
	if rel.TakeOffKg != rel.ZeroFuelKg+9435 || rel.LandingKg != rel.TakeOffKg-3846 || rel.MaxTakeOffKg != 78000 || rel.MaxLandingKg != 66000 || rel.MaxZeroFuelKg != 62500 || rel.TanksKg != 21846 || rel.Passengers != 150 {
		t.Errorf("the weights of UA1: %+v", rel)
	}
	// 5,589 kg after the trip are 145 minutes of the cruise: 221 in all.
	if rel.EnduranceMin != 221 {
		t.Errorf("the endurance of UA1 is %d minutes, want 221", rel.EnduranceMin)
	}
	if want := "alternate ALT 111 km (not required) · route 76 min · fuel 9561 kg, 3864 for the next leg · take-off " + tonnes(rel.TakeOffKg) + " t of 78.0 t"; rel.Text != want {
		t.Errorf("the release in 1 line is %q, want %q", rel.Text, want)
	}
	// A flight is named by its number, and by its airport when the request
	// gives one.
	if _, err = w.Dispatch("UA", airline.DispatchQuery{Flight: "UA0001"}); err != nil {
		t.Errorf("the release of UA1 with no airport: %v", err)
	}
	for _, q := range []airline.DispatchQuery{{Flight: "UA0009"}, {Flight: "UA0001", Board: "OUT"}} {
		if _, err = w.Dispatch("UA", q); err == nil {
			t.Errorf("the desk gave the release of %+v, a flight that the carrier does not have", q)
		}
	}
	if _, err = w.Dispatch("ZZ", airline.DispatchQuery{}); err == nil {
		t.Error("the desk answered for a carrier that the world does not have")
	}
	// The trial.
	off := false
	v, err = w.Dispatch("UA", airline.DispatchQuery{Tanker: &off})
	if err != nil || v.Trial == nil {
		t.Fatalf("the trial: %v", err)
	}
	tr := *v.Trial
	if tr.InForce.Flights != 5 || tr.InForce.FuelCost != 519656+66+2*254261+381392 || tr.InForce.Tankered != 1 || tr.InForce.TankerKg != 3864 || tr.InForce.TankerSaving != 65048 || tr.InForce.CarryKg != 170 || tr.InForce.BlockKg != 9561+4*5527 {
		t.Errorf("the day under the policy in force: %+v", tr.InForce)
	}
	if tr.Trial.Flights != 5 || tr.Trial.FuelCost != 254261+330539+2*254261+381392 || tr.Trial.Tankered != 0 || tr.Trial.Policy.Tanker || tr.Saving != -65078 {
		t.Errorf("the day under the trial: %+v, saving %d; want a fuel cost of 1474714 and a saving of -65078", tr.Trial, tr.Saving)
	}
	if !strings.Contains(tr.Text, "The policy costs $650.78 a day") || !strings.Contains(tr.Text, "fuel for the next leg off") {
		t.Errorf("the trial in words: %q", tr.Text)
	}
	// A trial sets nothing.
	if got := s.dispatchPolicyText("UA", "tanker"); got != "on" {
		t.Errorf("after the trial the policy is %q", got)
	}
	// 20 extra minutes on each of the 5 flights: 652 kg each, and the fuel
	// to carry them.
	extra := 20
	v, err = w.Dispatch("UA", airline.DispatchQuery{Extra: &extra})
	if err != nil || v.Trial == nil || v.Trial.Trial.ExtraKg != 5*652 || v.Trial.Trial.Policy.ExtraMin != 20 || v.Trial.Saving >= 0 || !strings.Contains(v.Trial.Text, "The policy costs $") {
		t.Errorf("the trial of 20 extra minutes: %v, %+v", err, v.Trial)
	}
	for _, bad := range []int{-1, 121} {
		if _, err = w.Dispatch("UA", airline.DispatchQuery{Extra: &bad}); err == nil {
			t.Errorf("the desk tried %d extra minutes", bad)
		}
	}
	for _, most := range []int{0, 120} {
		if _, err = w.Dispatch("UA", airline.DispatchQuery{Extra: &most}); err != nil {
			t.Errorf("the desk did not try %d extra minutes: %v", most, err)
		}
	}
	// A carrier that carries no fuel for the next leg tries it: the trial
	// saves the $650.78.
	if _, err = s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "off"}); err != nil {
		t.Fatal(err)
	}
	on := true
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{Tanker: &on}); v.Trial.Saving != 65078 || !strings.Contains(v.Trial.Text, "The policy saves $650.78 a day") || !strings.Contains(v.Trial.Text, "fuel for the next leg on") {
		t.Errorf("the trial of fuel for the next leg: saving %d, %q", v.Trial.Saving, v.Trial.Text)
	}
	if _, err = s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "on"}); err != nil {
		t.Fatal(err)
	}
	// At 1140 UA1 has left. The desk gave its release, which is on the
	// list for its fuel for the next leg. UA2 has not left: its release is
	// not the desk's yet, and it has nothing to say.
	s.clock.Sync(time.Now(), 700, 0)
	v, _ = w.Dispatch("UA", airline.DispatchQuery{})
	if v.Day.Flights != 3 || v.Day.Tankered != 1 || len(v.Releases) != 1 || v.Releases[0].Flight != "UA0001" || v.Releases[0].Released != "1140" {
		t.Errorf("the desk at 1140: %+v, %+v", v.Day, v.Releases)
	}
	// It holds 20 minutes in the air, and then goes to its alternate: the
	// day has each.
	s.fate.Update(fl("0001"), func(pf *dayplan.Flight) { pf.AirHold = 20 })
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{}); v.Day.Held != 1 || v.Day.Diverted != 0 || v.Releases[0].AirHoldMin != 20 || v.Releases[0].Landed != "" {
		t.Errorf("a flight that holds: %+v, %+v", v.Day, v.Releases)
	}
	s.fate.Update(fl("0001"), func(pf *dayplan.Flight) { pf.AirHold, pf.Divert, pf.DivertWhy = 28, "ALT", dayplan.ShutClosed })
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{}); v.Day.Held != 0 || v.Day.Diverted != 1 || v.Releases[0].Landed != "ALT" {
		t.Errorf("a flight that went to its alternate: %+v, %+v", v.Day, v.Releases)
	}
	// A flight whose rules require an alternate is on the list before the
	// desk gives its release. UA3 lands at OUT at 1840, under a system.
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: "W1", Start: 1000, End: 1300, Factor: 0.6, Airports: []string{"OUT"}}}, nil, 700)
	v, _ = w.Dispatch("UA", airline.DispatchQuery{})
	if len(v.Releases) != 2 || v.Releases[1].Flight != "UA0003" || !v.Releases[1].AlternateRequired || v.Releases[1].Released != "" || v.Day.Required != 0 {
		t.Errorf("the list with a flight that needs an alternate: %+v", v.Releases)
	}
	// A system over each airport that could be the alternate: the rules
	// require one for UA3, and the schedule has none. It carries no fuel
	// to one. UA2 has left by now: 4 flights are in the day's count that
	// the desk gave, and the desk's own count of the day has UA3.
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: "W2", Start: 1000, End: 1300, Factor: 0.6, Airports: []string{"HUB", "ALT", "ALH"}}}, nil, 700)
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{Tanker: &on}); v.Trial.InForce.Required != 1 || v.Trial.InForce.Carried != 0 || v.Releases[1].Alternate != "" || v.Releases[1].AlternateKg != 0 {
		t.Errorf("a flight with no airport for its alternate: required %d, carried %d, %+v", v.Trial.InForce.Required, v.Trial.InForce.Carried, v.Releases[1])
	}
	// The desk gives UA3 its release, and with it the release of UA2, the
	// leg before it: 5 releases. UA3 is then cancelled, and the operations
	// centre does not count it.
	if s.releaseOf(fl("0003"), true) == nil {
		t.Fatal("UA3 has no release")
	}
	if sig := w.dispatchSignalOf("UA"); sig.Day.Flights != 5 || sig.Day.Required != 1 {
		t.Errorf("the operations centre has %d releases and %d with a required alternate, want 5 and 1", sig.Day.Flights, sig.Day.Required)
	}
	// A flight that does not fly has no release, and is in no day.
	s.fate.Update(fl("0003"), func(pf *dayplan.Flight) { pf.Cancelled, pf.Off = true, true })
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{Tanker: &on}); v.Trial.InForce.Flights != 4 || len(v.Releases) != 1 {
		t.Errorf("the day has %d flights with UA3 off, want 4", v.Trial.InForce.Flights)
	}
	if s.releaseOf(fl("0003"), true) != nil {
		t.Error("a flight that is off has a release")
	}
	if got := s.fuelCost(fl("0003"), s.fate.Of(fl("0003")), 55); got != 55 {
		t.Errorf("the fuel line of a flight with no release is %d cents, want the 55 that it had", got)
	}
	// The operations centre has the releases that the desk gave to the
	// flights that fly.
	if sig := w.dispatchSignalOf("UA"); sig.Day.Flights != 4 || sig.Day.Required != 0 || !sig.Policy.Tanker || sig.PolicyText == "" || sig.Day.Diverted != 1 {
		t.Errorf("the operations centre has %+v", sig)
	}
}

// The desk's list has the flights that hold in the air first, then the
// flights that leave payload or are over a limit, then the others, each
// group in the order of its times. It has 200 flights at most.
func TestTheDesksListHasTheFlightsThatHoldFirst(t *testing.T) {
	long := dispatchLeg("0021", "HUB", "OUT", 900, "N21")
	long.KM = 7000
	full := dispatchLeg("0022", "HUB", "OUT", 950, "N22")
	full.KM = 6000
	s, fl := dispatchWorld(t, long, full)
	s.seatsFeed[revenue.Key("UA", "0022", "HUB")] = 180
	// At 2140 each flight has left. UA1 carried fuel for UA2, UA21 is over
	// its limits, UA22 leaves payload and is then in its limits, and UA3
	// held 20 minutes.
	s.clock.Sync(time.Now(), 1300, 0)
	s.fate.Update(fl("0003"), func(pf *dayplan.Flight) { pf.AirHold = 20 })
	v, err := seatWorld{s}.Dispatch("UA", airline.DispatchQuery{})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range v.Releases {
		got = append(got, r.Flight)
		if r.Flight == "UA0022" && (r.CargoLeftKg+r.BagsLeftKg == 0 || len(r.Over) != 0) {
			t.Errorf("UA22 leaves %d kg of cargo and %d kg of bags and is over %v; the test wants a flight that leaves payload and is in its limits", r.CargoLeftKg, r.BagsLeftKg, r.Over)
		}
	}
	if want := "[UA0003 UA0021 UA0022 UA0001]"; fmt.Sprint(got) != want {
		t.Errorf("the desk's list is %v, want %s", got, want)
	}
	// 205 flights over their limits. The last of them holds, and UA3
	// holds and leaves after it.
	var many []world.Flight
	for i := 0; i < 205; i++ {
		f := dispatchLeg(fmt.Sprintf("2%03d", i), "HUB", "OUT", 700+i, fmt.Sprintf("L%d", i))
		f.KM = 7000
		many = append(many, f)
	}
	s, fl = dispatchWorld(t, many...)
	s.clock.Sync(time.Now(), 1300, 0)
	s.fate.Update(fl("0003"), func(pf *dayplan.Flight) { pf.AirHold = 20 })
	s.fate.Update(fl("2204"), func(pf *dayplan.Flight) { pf.AirHold = 5 })
	v, _ = seatWorld{s}.Dispatch("UA", airline.DispatchQuery{})
	got = nil
	for _, r := range v.Releases {
		got = append(got, r.Flight)
	}
	if len(got) != 200 || fmt.Sprintf("%v %s", got[:3], got[199]) != "[UA2204 UA0003 UA2000] UA2197" {
		t.Errorf("the desk's list has %d flights, %v to %s; want 200, [UA2204 UA0003 UA2000] to UA2197", len(got), got[:min(3, len(got))], got[len(got)-1])
	}
}

// The scorecard's fuel line is the fuel of the releases. At 1140 the 2
// flights of 0500 have landed and UA1 has left: $3,813.92 for the flight
// from ALT, $2,542.61 for the flight from ALH, and $5,196.56 for UA1 with
// the fuel that it carries for UA2.
func TestTheScorecardsFuelLineIsTheFuelOfTheReleases(t *testing.T) {
	s, _ := dispatchWorld(t)
	s.initEconomy(s.Manifest, Options{Day: s.BookingDate})
	sc := seatWorld{s}.scoreAt("UA", 700)
	if got := sc.Costs["fuel"]; got != 381392+254261+519656 || sc.Flown != 3 {
		t.Errorf("the fuel line is %d cents for %d flights, want %d for 3", got, sc.Flown, 381392+254261+519656)
	}
}

// What the rules ask about a destination. An airport with 250 departures
// a day has 2 separate runways for the European rule, and an airport with
// 249 has 1. Each airport has an approach with a minimum of 200 feet and
// 800 metres. The forecast has no ceiling and 9,999 metres, and under it
// the weather of each system over the airport.
func TestWhatTheRulesAskAboutADestination(t *testing.T) {
	var more []world.Flight
	for i := 0; i < 248; i++ {
		more = append(more, dispatchLeg(fmt.Sprintf("1%03d", i), "HUB", "ALH", 400, fmt.Sprintf("X%d", i)))
	}
	// HUB has UA1, UA3 and the 248: 250 departures. UA2 lands there at 1500.
	s, fl := dispatchWorld(t, more...)
	d := s.destinationOf(fl("0002"), dayplan.Flight{ArrDelay: 30})
	if d.Runways != 2 || d.Minimum != 200 || d.MinimumVisibility != 800 || !d.ETA.Equal(s.BookingDate.Add(930*time.Minute)) {
		t.Errorf("HUB with 250 departures: %d runways, minima %d ft and %d m, arrival at %s", d.Runways, d.Minimum, d.MinimumVisibility, d.ETA)
	}
	if len(d.Forecast) != 1 || d.Forecast[0].Ceiling != jd.NoCeiling || d.Forecast[0].Visibility != 9999 {
		t.Errorf("the forecast of a calm day: %+v", d.Forecast)
	}
	// OUT has 1 departure.
	if d = s.destinationOf(fl("0001"), dayplan.Flight{}); d.Runways != 1 {
		t.Errorf("OUT with 1 departure has %d runways", d.Runways)
	}
	s, fl = dispatchWorld(t, more[:247]...)
	if d = s.destinationOf(fl("0002"), dayplan.Flight{}); d.Runways != 1 {
		t.Errorf("HUB with 249 departures has %d runways", d.Runways)
	}
	// A system over HUB from 1400 to 1600 with a factor of 0.5: 1,000 feet
	// and 4,000 metres.
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: "W1", Start: 840, End: 960, Factor: 0.5, Airports: []string{"HUB"}}}, nil, 500)
	d = s.destinationOf(fl("0002"), dayplan.Flight{})
	if len(d.Forecast) != 2 || d.Forecast[1].Ceiling != 1000 || d.Forecast[1].Visibility != 4000 || !d.Forecast[1].From.Equal(s.BookingDate.Add(840*time.Minute)) || !d.Forecast[1].To.Equal(s.BookingDate.Add(960*time.Minute)) {
		t.Errorf("the forecast under a system: %+v", d.Forecast)
	}
}

// The desk tells a carrier of a flight that goes to its alternate, and
// asks its seat nothing: the crew decided by its fuel. The seat runs
// operations by hand, and a question would wait 30 seconds for it.
func TestTheDeskAsksNoSeatAboutAFlightThatGoesToItsAlternate(t *testing.T) {
	s, fl := dispatchWorld(t)
	s.Airline = airline.New(30 * time.Second)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	f1 := fl("0001")
	s.fate.Update(f1, func(pf *dayplan.Flight) {
		pf.AirHold, pf.Divert, pf.DivertWhy, pf.CurfewAt = 28, "ALT", dayplan.ShutClosed, "OUT"
	})
	done := make(chan struct{})
	go func() {
		s.askNight(context.Background(), f1)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("the desk asked the seat about UA1: %+v", s.Airline.Inbox("UA"))
	}
	if open := s.Airline.Inbox("UA"); len(open) != 0 {
		t.Errorf("the seat has a question about UA1: %+v", open)
	}
	said := false
	for _, e := range s.Airline.Tape("UA") {
		if e.Kind == "incident" && strings.Contains(e.Text, "UA1 HUB-OUT lands at its alternate ALT, 28 minutes later than its time: OUT is closed when it comes") {
			said = true
		}
	}
	if !said {
		t.Errorf("the tape of UA does not say that UA1 goes to its alternate: %+v", s.Airline.Tape("UA"))
	}
}

// tonnes is a weight in tonnes with 1 decimal, as the release has it.
func tonnes(kg int) string { return fmt.Sprintf("%.1f", float64(kg)/1000) }

// dispatchThroughTheServer reads the dispatch desk of a carrier whose seat
// has set 20 extra minutes and no fuel for the next leg, through the
// world's own server.
func dispatchThroughTheServer(t *testing.T, s *Sim, cc string, call func(method, path, token string, body any) (int, map[string]any)) {
	t.Helper()
	code, out := call("GET", "/carrier/"+cc+"/dispatch", "", nil)
	pol, _ := out["policy"].(map[string]any)
	text, _ := out["policy_text"].(string)
	if code != 200 || pol["extra_min"] != 20.0 || pol["tanker"] != false || !strings.Contains(text, "20 minutes of holding fuel") || !strings.Contains(text, "No flight carries fuel for the next leg") {
		t.Errorf("GET /carrier/%s/dispatch: %d, policy %v, %q", cc, code, pol, text)
	}
	// The trial of the default policy: no extra fuel on any flight, and
	// the saving is the difference of the 2 fuel costs.
	code, out = call("GET", "/carrier/"+cc+"/dispatch?extra=0&tanker=on", "", nil)
	trial, _ := out["trial"].(map[string]any)
	inForce, _ := trial["in_force"].(map[string]any)
	tried, _ := trial["trial"].(map[string]any)
	if code != 200 || trial == nil || inForce["extra_kg"].(float64) <= 0 || tried["extra_kg"] != 0.0 || inForce["flights"] != tried["flights"] || inForce["flights"].(float64) <= 0 ||
		trial["saving"] != inForce["fuel_cost"].(float64)-tried["fuel_cost"].(float64) || tried["block_kg"].(float64) >= inForce["block_kg"].(float64) {
		t.Errorf("GET /carrier/%s/dispatch?extra=0&tanker=on: %d, in force %v, tried %v, saving %v", cc, code, inForce, tried, trial["saving"])
	}
	for _, q := range []string{"extra=121", "extra=x", "tanker=maybe"} {
		if code, _ := call("GET", "/carrier/"+cc+"/dispatch?"+q, "", nil); code != 400 {
			t.Errorf("GET /carrier/%s/dispatch?%s answered %d, want 400", cc, q, code)
		}
	}
	// The board has the release of each flight that flies.
	_, state := call("GET", "/carrier/"+cc+"/state", "", nil)
	flights, _ := state["flights"].([]any)
	var seen map[string]any
	for _, x := range flights {
		// A flight that the plan has cancelled has the reason, before the
		// carrier says so and after.
		if f, _ := x.(map[string]any); f["cancelled"] == nil && f["off"] == nil {
			seen = f
			if text, _ := f["release"].(string); !strings.Contains(text, "fuel ") || !strings.Contains(text, " extra") || !strings.Contains(text, "take-off ") || f["fuel_kg"].(float64) <= 0 || f["takeoff_kg"].(float64) <= 0 || f["max_takeoff_kg"].(float64) < f["takeoff_kg"].(float64) {
				t.Fatalf("the board has %v for the release of %v", f["release"], f["flight"])
			}
		} else if f["release"] != nil {
			t.Errorf("the board has a release for %v, which does not fly", f["flight"])
		}
	}
	if seen == nil {
		t.Fatalf("the board of %s has no flight that flies", cc)
	}
	// The release of that flight in full: each part of its fuel, which
	// adds up, and the carrier's 20 minutes.
	code, out = call("GET", "/carrier/"+cc+"/dispatch?flight="+seen["flight"].(string)+"&board="+seen["from"].(string), "", nil)
	rel, _ := out["flight"].(map[string]any)
	if code != 200 || rel == nil {
		t.Fatalf("GET /carrier/%s/dispatch for %v: %d %v", cc, seen["flight"], code, out)
	}
	sum := 0.0
	for _, part := range []string{"taxi_kg", "trip_kg", "contingency_kg", "alternate_kg", "final_reserve_kg", "extra_kg", "tanker_kg"} {
		sum += rel[part].(float64)
	}
	if rel["block_kg"] != sum || rel["extra_min"] != 20.0 || rel["extra_kg"].(float64) <= 0 || rel["tanker_kg"] != 0.0 || rel["rules"] == "" || rel["text"] != seen["release"] || rel["takeoff_kg"] != seen["takeoff_kg"] ||
		rel["alternate"] != seen["alternate"] || rel["block_kg"] != seen["fuel_kg"] || rel["max_takeoff_kg"] != seen["max_takeoff_kg"] {
		t.Errorf("the release of %v: %v; its parts add up to %v", seen["flight"], rel, sum)
	}
	// The operations centre has the desk.
	_, noc := call("GET", "/carrier/"+cc+"/noc", "", nil)
	desk, _ := noc["dispatch"].(map[string]any)
	if p, _ := desk["policy"].(map[string]any); p["extra_min"] != 20.0 || p["tanker"] != false {
		t.Errorf("the operations centre of %s has the dispatch desk %v", cc, desk)
	}
	// The scorecard's fuel line is the fuel cost of the releases that the
	// desk gave.
	score, _ := state["score"].(map[string]any)
	costs, _ := score["costs"].(map[string]any)
	day, _ := desk["day"].(map[string]any)
	if fuel, _ := costs["fuel"].(float64); fuel != day["fuel_cost"] {
		t.Errorf("the scorecard of %s has a fuel line of %v cents, and the releases of the desk cost %v", cc, costs["fuel"], day["fuel_cost"])
	}
}
