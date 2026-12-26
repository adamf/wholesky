package sim

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// dispatchWorld is a carrier of the United States with 1 aircraft that
// flies HUB-OUT-HUB-OUT, each leg 1,000 km on an Airbus A320. The 4
// airports are on 1 meridian inside the contiguous states: ALT is 111 km
// from OUT and ALH is 111 km from HUB, and each has a departure, so each
// is the alternate of the other 2. A gallon is $2.00 at each airport and
// $2.60 at OUT. Each airport has 10 minutes of taxi out and 5 in. The
// clock is at 0820.
func dispatchWorld(t *testing.T) (*Sim, *world.Manifest) {
	t.Helper()
	at := func(iata string, lat float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Country: "United States", Lat: lat, Lon: -100, TZ: "UTC"}
	}
	leg := func(n, from, to string, dep int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Equipment: "320", Seats: 180, KM: 1000, Tail: tail}
	}
	m := &world.Manifest{
		Airports: []world.Airport{at("HUB", 40), at("OUT", 43), at("ALT", 44), at("ALH", 39)},
		Carriers: []world.Carrier{{Designator: "UA", ICAO: "UAL", Country: "United States", Hub: "HUB"}},
		Flights: []world.Flight{leg("0001", "HUB", "OUT", 600, "N1"), leg("0002", "OUT", "HUB", 780, "N1"), leg("0003", "HUB", "OUT", 1000, "N1"),
			leg("0011", "ALT", "HUB", 300, "N11"), leg("0013", "ALH", "HUB", 300, "N13")},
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
		if iata == "OUT" {
			return 2.60
		}
		return 2.00
	}
	return s, m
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
	s, m := dispatchWorld(t)
	f1, f2, f3 := m.Flights[0], m.Flights[1], m.Flights[2]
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
	// 150 passengers at 100 kg, and the cargo: the aircraft weighs 42,600 kg.
	if want := int32(42600 + 15000 + cargo + mail); r.zeroFuel != want || r.passengers != 150 || len(r.over) != 0 {
		t.Errorf("UA1: %d kg with no fuel and %d passengers, over %v; want %d and 150", r.zeroFuel, r.passengers, r.over, want)
	}
	// The saving: 3,864 kg at $2.60 a gallon less 4,034.46 kg at $2.00, at
	// 3.04 kg a gallon, is $650.48.
	if r.saving != 65048 {
		t.Errorf("UA1: the fuel for the next leg saves %d cents, want 65048", r.saving)
	}
	// The plan of the day has the alternate, and no minutes to hold: the
	// flight has no fuel over its reserve but the fuel for UA2, and the way
	// to ALT takes more than that leaves.
	if a := s.fate.Of(f1); a.Alternate != "ALT" || a.AltMin != 8 {
		t.Errorf("the plan has the alternate %q in %d minutes for UA1, want ALT in 8", a.Alternate, a.AltMin)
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
	if r2.tankerIn != 3864 || r2.tanker != 0 || r2.trip != 3676 || r2.block != 5527 || r2.alt != "ALH" {
		t.Errorf("UA2: %d kg from the leg before, tanker %d, trip %d, block %d, alternate %s; want 3864, 0, 3676, 5527, ALH", r2.tankerIn, r2.tanker, r2.trip, r2.block, r2.alt)
	}
	if got := s.fuelCost(f2, s.fate.Of(f2), 1); got != 66 {
		t.Errorf("the fuel line of UA2 is %d cents, want 66", got)
	}
	// UA3 is the last leg of its aircraft, and carries fuel for none.
	if r3 := s.releaseOf(f3, false); r3.tanker != 0 || r3.at != -1 || r3.tankerIn != 0 {
		t.Errorf("UA3: tanker %d, released at %d, %d kg from the leg before; want 0, not released, 0", r3.tanker, r3.at, r3.tankerIn)
	}
	// A world with no price for fuel keeps the cost that it had.
	s.desk.price = nil
	if got := s.fuelCost(f1, s.fate.Of(f1), 777); got != 777 {
		t.Errorf("with no price the fuel line of UA1 is %d cents, want the 777 that it had", got)
	}
}

// The 2 levers. A release that the desk has given does not change. On a
// new day, with no fuel for the next leg, UA1 burns 3,864.77 kg at $2.00
// and UA2 the same at $2.60. With 20 extra minutes UA1 carries 651.33 kg
// more, which cost 28.73 kg to carry.
func TestTheLeversOfTheDispatchDesk(t *testing.T) {
	s, m := dispatchWorld(t)
	f1, f2 := m.Flights[0], m.Flights[1]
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
	s.fate.Inject(m, []dayplan.Cell{{Name: "W1", Start: 600, End: 900, Factor: 0.6, Airports: []string{"OUT"}}}, nil, 500)
	r = s.releaseOf(f1, true)
	if !r.required || !r.carried || r.why != "ceiling 1200 ft is under 2,000 ft" || r.alternate != 1087 || r.trip != 3752 || r.carry != 77 || r.hold != 20 {
		t.Errorf("UA1 in weather: required %v, carried %v (%s), alternate %d, trip %d, carry %d, hold %d; want true, true, 1087, 3752, 77, 20", r.required, r.carried, r.why, r.alternate, r.trip, r.carry, r.hold)
	}
	if a := s.fate.Of(f1); a.Alternate != "ALT" || a.AltMin != 8 || a.CanHold != 20 {
		t.Errorf("the plan has the alternate %q in %d minutes and a hold of %d for UA1, want ALT, 8 and 20", a.Alternate, a.AltMin, a.CanHold)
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
	s, m := dispatchWorld(t)
	if _, err := s.actDispatch("UA", airline.Action{Kind: "tanker", Policy: "off"}); err != nil {
		t.Fatal(err)
	}
	f1 := m.Flights[0]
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
}

// The dispatch desk as the server gives it: the day of the releases that
// the desk has given, the release of 1 flight, and the money of a policy
// before the seat sets it. Under the default policy the 5 flights cost
// $5,196.56 (UA1), $0.66 (UA2) and 3 times $2,542.61. With no fuel for the
// next leg they cost $2,542.61 (UA1), $3,305.39 (UA2) and the same 3:
// $650.78 more.
func TestTheDispatchDeskAndTheTrialOfAPolicy(t *testing.T) {
	s, m := dispatchWorld(t)
	w := seatWorld{s}
	v, err := w.Dispatch("ua", airline.DispatchQuery{})
	if err != nil {
		t.Fatal(err)
	}
	// At 0820 the 2 flights of 0500 have left. No release has anything to
	// say.
	if v.Carrier != "UA" || v.Policy != (airline.DispatchPolicy{Tanker: true}) || v.Day.Flights != 2 || v.Day.BlockKg != 2*5527 || v.Day.FuelCost != 2*254261 || len(v.Releases) != 0 || v.Flight != nil || v.Trial != nil {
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
	if rel.Released != "" || rel.Rules != "14 CFR 121.639" || rel.Alternate != "ALT" || rel.AlternateKM != 111 || rel.AlternateRequired || rel.RouteMin != 76 ||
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
	if _, err = w.Dispatch("UA", airline.DispatchQuery{Flight: "UA0009"}); err == nil {
		t.Error("the desk gave the release of a flight that the carrier does not have")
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
	if tr.InForce.Flights != 5 || tr.InForce.FuelCost != 519656+66+3*254261 || tr.InForce.Tankered != 1 || tr.InForce.TankerKg != 3864 || tr.InForce.TankerSaving != 65048 || tr.InForce.CarryKg != 170 {
		t.Errorf("the day under the policy in force: %+v", tr.InForce)
	}
	if tr.Trial.Flights != 5 || tr.Trial.FuelCost != 254261+330539+3*254261 || tr.Trial.Tankered != 0 || tr.Trial.Policy.Tanker || tr.Saving != -65078 {
		t.Errorf("the day under the trial: %+v, saving %d; want a fuel cost of 1347583 and a saving of -65078", tr.Trial, tr.Saving)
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
	// A flight that does not fly has no release, and is in no day.
	s.fate.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Cancelled, pf.Off = true, true })
	on := true
	if v, _ = w.Dispatch("UA", airline.DispatchQuery{Tanker: &on}); v.Trial.InForce.Flights != 4 {
		t.Errorf("the day has %d flights with UA3 off, want 4", v.Trial.InForce.Flights)
	}
	if s.releaseOf(m.Flights[2], true) != nil {
		t.Error("a flight that is off has a release")
	}
	// The operations centre has the releases that the desk gave.
	if sig := w.dispatchSignalOf("UA"); sig.Day.Flights != 2 || !sig.Policy.Tanker || sig.PolicyText == "" {
		t.Errorf("the operations centre has %+v", sig)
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
	if rel["block_kg"] != sum || rel["extra_min"] != 20.0 || rel["extra_kg"].(float64) <= 0 || rel["tanker_kg"] != 0.0 || rel["rules"] == "" || rel["text"] != seen["release"] || rel["takeoff_kg"] != seen["takeoff_kg"] {
		t.Errorf("the release of %v: %v; its parts add up to %v", seen["flight"], rel, sum)
	}
	// The operations centre has the desk.
	_, noc := call("GET", "/carrier/"+cc+"/noc", "", nil)
	desk, _ := noc["dispatch"].(map[string]any)
	if p, _ := desk["policy"].(map[string]any); p["extra_min"] != 20.0 || p["tanker"] != false {
		t.Errorf("the operations centre of %s has the dispatch desk %v", cc, desk)
	}
}
