package dispatch

import (
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	jd "github.com/adamf/jetway/pkg/dispatch"

	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/world"
)

func near(got, want, by float64) bool { return math.Abs(got-want) <= by }

// The figures of the Airbus A320 from the table: 816 kg for the cycle,
// 274 kg fixed and 2.773 kg for 1 km, at 829 km/h.
func TestTheFiguresOfAType(t *testing.T) {
	f := Of("320", 180, dcs.DefaultFleet())
	p := f.Performance
	// 2.773 x 829 = 2,298.8 kg an hour, and 85 per cent of it in a hold.
	if !near(p.Cruise, 2298.8, 0.05) || !near(p.Hold, 1954.0, 0.05) {
		t.Errorf("cruise %.1f and hold %.1f kg an hour, want 2298.8 and 1954.0", p.Cruise, p.Hold)
	}
	// 40 per cent of 816 kg in 26 minutes is 12.55 kg a minute. The rest
	// of the cycle and the 274 kg are 763.6 kg.
	if !near(p.Taxi, 12.554, 0.001) || !near(p.Climb, 763.6, 0.001) {
		t.Errorf("taxi %.3f kg a minute and %.1f kg fixed, want 12.554 and 763.6", p.Taxi, p.Climb)
	}
	// 829 km/h is 447.6 knots. 2,298.8 kg an hour over a landing weight of
	// 66,000 kg is 3.48 per cent for each hour.
	if !near(p.Speed, 447.6, 0.05) || f.SpeedKMH != 829 || !near(p.Carry, 0.03483, 0.00001) {
		t.Errorf("speed %.1f knots, %v km/h, carry %.5f; want 447.6, 829, 0.03483", p.Speed, f.SpeedKMH, p.Carry)
	}
	if want := (jd.Weights{DryOperating: 42600, MaxZeroFuel: 62500, MaxTakeOff: 78000, MaxLanding: 66000, MaxFuel: 21846}); f.Weights != want || f.Body != "N" {
		t.Errorf("weights %+v and body %q, want %+v and N", f.Weights, f.Body, want)
	}
	// 1,050 km of route at 829 km/h are 76 minutes.
	if got := f.AirMinutes(1000); !near(got, 75.995, 0.001) {
		t.Errorf("1,000 km take %.3f minutes, want 75.995", got)
	}
	// A cabin of 198 seats for the type's 180 is a tenth more seats, and
	// burns a hundredth more.
	if d := Of("320", 198, dcs.DefaultFleet()).Performance; !near(d.Cruise, 2321.8, 0.05) || !near(d.Taxi, 12.679, 0.001) || !near(d.Climb, 771.24, 0.01) {
		t.Errorf("a dense cabin: cruise %.1f, taxi %.3f, fixed %.2f; want 2321.8, 12.679, 771.24", d.Cruise, d.Taxi, d.Climb)
	}
	// The other tanks, and the speeds.
	for code, want := range map[string][2]float64{"AT7": {5000, 510}, "321": {24119, 829}, "789": {101522, 903}, "77W": {145538, 892}} {
		if g := Of(code, 0, dcs.DefaultFleet()); float64(g.Weights.MaxFuel) != want[0] || g.SpeedKMH != want[1] {
			t.Errorf("%s: tanks of %d kg at %v km/h, want %v and %v", code, g.Weights.MaxFuel, g.SpeedKMH, want[0], want[1])
		}
	}
	// A type with no row in the fleet data: the Boeing 737 MAX 8 has 82.2
	// tonnes in the table, and its weights are shares of that: 55, 80, 85
	// and 26 per cent. It has the speed of its body.
	g := Of("7M8", 0, dcs.DefaultFleet())
	if want := (jd.Weights{DryOperating: 45210, MaxZeroFuel: 65760, MaxTakeOff: 82200, MaxLanding: 69870, MaxFuel: 21372}); g.Weights != want || g.SpeedKMH != 829 {
		t.Errorf("a type with no row: weights %+v at %v km/h, want %+v at 829", g.Weights, g.SpeedKMH, want)
	}
	if g = Of("7M8", 0, nil); g.Weights.MaxTakeOff != 82200 {
		t.Errorf("with no fleet data the take-off limit is %d, want 82200", g.Weights.MaxTakeOff)
	}
	// With no fleet data the A320 has its tanks, and weights as shares.
	if g = Of("320", 0, nil); g.Weights.MaxFuel != 21846 || g.Weights.DryOperating != 42900 {
		t.Errorf("with no fleet data the A320 has tanks of %d kg and weighs %d kg, want 21846 and 42900", g.Weights.MaxFuel, g.Weights.DryOperating)
	}
	// A code that the table does not have is the type that is nearest by
	// its seats: 70 seats are the ATR 72.
	if g = Of("XXX", 70, nil); g.Body != "T" || g.SpeedKMH != 510 {
		t.Errorf("an unknown type of 70 seats has the body %q at %v km/h, want T at 510", g.Body, g.SpeedKMH)
	}
}

// A flight with 26 minutes of taxi and no fuel to carry burns what the
// scorecard gave it before: 816 + 274 + 2.773 x 1,050 = 4,001.65 kg over
// 1,000 km.
func TestAFlightBurnsWhatTheTableGivesIt(t *testing.T) {
	f := world.Flight{Carrier: "UA", Number: "0001", From: "DEN", To: "ORD", Equipment: "320", Seats: 180, KM: 1000}
	r, err := Plan(Input{Flight: f, Rules: jd.Domestic, Figures: Of("320", 180, dcs.DefaultFleet()), TaxiOut: 26, Passengers: 150})
	if err != nil {
		t.Fatal(err)
	}
	was := fuel.Burn("320", 180, 1000)
	if !near(was, 4001.65, 0.01) {
		t.Fatalf("the table gives %.2f kg, want 4001.65", was)
	}
	// Each of the 2 parts is a whole number of kilograms, rounded up.
	if got := r.Plan.Taxi + r.Plan.Trip; got != 4003 || r.Plan.Carry != 0 {
		t.Errorf("taxi and trip are %d kg with %d kg to carry weight, want 4003 and 0", got, r.Plan.Carry)
	}
}

// The rules of a flight, by the carrier's country, the 2 airports and the
// body.
func TestTheRulesOfAFlight(t *testing.T) {
	for _, c := range []struct {
		country    string
		contiguous bool
		body, want string
	}{
		{"United States", true, "N", "14 CFR 121.639"},
		{"United States", true, "T", "14 CFR 121.639"},
		{"United States", false, "N", "14 CFR 121.645"},
		{"United States", false, "W", "14 CFR 121.645"},
		{"United States", false, "T", "14 CFR 121.641"},
		{"Germany", true, "N", "CAT.OP.MPA.181"},
		{"Germany", false, "T", "CAT.OP.MPA.181"},
		{"", false, "N", "CAT.OP.MPA.181"},
	} {
		if got := RulesFor(c.country, c.contiguous, c.body).Name; got != c.want {
			t.Errorf("a carrier of %q, contiguous %v, body %s: %s, want %s", c.country, c.contiguous, c.body, got, c.want)
		}
	}
}

// plain is an aircraft whose figures make the sums easy: 2,400 kg an hour
// in the cruise, 2,000 in a hold, 10 kg a minute on the ground, 840 km/h,
// and 0.03 kg for each kilogram and hour.
func plain() Figures {
	return Figures{Body: "N", SpeedKMH: 840, Performance: jd.Performance{Cruise: 2400, Hold: 2000, Taxi: 10, Carry: 0.03},
		Weights: jd.Weights{DryOperating: 40000, MaxZeroFuel: 60000, MaxTakeOff: 70000, MaxLanding: 62000, MaxFuel: 20000}}
}

var eta = time.Date(2027, 1, 24, 18, 0, 0, 0, time.UTC)

func sky(ceiling, visibility int) jd.Destination {
	return jd.Destination{ETA: eta, Forecast: []jd.Forecast{{From: eta.Add(-12 * time.Hour), To: eta.Add(12 * time.Hour), Ceiling: ceiling, Visibility: visibility}}}
}

// in is a domestic flight of 1,600 km, which is 1,680 km of route and 2
// hours, with 100 passengers and 1,000 kg of cargo: 51,000 kg with no
// fuel. Its alternate is 400 km away, which is 30 minutes.
func in() Input {
	return Input{Flight: world.Flight{Carrier: "UA", Number: "0001", From: "DEN", To: "ORD", Equipment: "320", KM: 1600},
		Rules: jd.Domestic, Figures: plain(), TaxiOut: 12, Alternate: "MKE", AlternateKM: 400, Destination: sky(jd.NoCeiling, 9999),
		Passengers: 100, Cargo: 1000}
}

func plan(t *testing.T, in Input) *Release {
	t.Helper()
	r, err := Plan(in)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// The release of a flight in good weather: 120 kg of taxi, 4,800 kg of
// trip and the 45 minutes, 1,800 kg. It names its alternate and carries no
// fuel to it.
func TestTheReleaseOfAFlight(t *testing.T) {
	r := plan(t, in())
	p := r.Plan
	if p.Taxi != 120 || p.Trip != 4800 || p.Reserve != 1800 || p.Alternate != 0 || p.Block != 6720 || p.Carry != 0 {
		t.Errorf("taxi %d, trip %d, reserve %d, alternate %d, block %d, carry %d; want 120, 4800, 1800, 0, 6720, 0", p.Taxi, p.Trip, p.Reserve, p.Alternate, p.Block, p.Carry)
	}
	if r.RouteMin != 120 || r.Alternate != "MKE" || r.AlternateKM != 400 || r.Required || r.Carried || r.Why == "" {
		t.Errorf("route %d minutes, alternate %s at %d km, required %v, carried %v (%q)", r.RouteMin, r.Alternate, r.AlternateKM, r.Required, r.Carried, r.Why)
	}
	// 51,000 kg with no fuel, 57,600 at the take-off, 52,800 at the landing.
	if p.ZeroFuelWeight != 51000 || p.TakeOffWeight != 57600 || p.LandingWeight != 52800 || len(r.Over) != 0 {
		t.Errorf("weights %d, %d, %d, over %v; want 51000, 57600, 52800 and none", p.ZeroFuelWeight, p.TakeOffWeight, p.LandingWeight, r.Over)
	}
	if r.Passengers != 100 || r.Cargo != 1000 || r.CargoLeft != 0 || r.BagsLeft != 0 {
		t.Errorf("the flight carries %d passengers and %d kg of cargo and leaves %d kg and %d kg of bags", r.Passengers, r.Cargo, r.CargoLeft, r.BagsLeft)
	}

	// A ceiling of 1,000 feet: the rules require the alternate, and the
	// flight carries 1,200 kg to it. That weight at the landing costs 0.03
	// x 2 hours x 1,200 = 72 kg.
	bad := in()
	bad.Destination = sky(1000, 4000)
	r = plan(t, bad)
	if p = r.Plan; !r.Required || !r.Carried || p.Alternate != 1200 || p.Carry != 72 || p.Trip != 4872 || p.Block != 7992 || p.AlternateFor != "MKE" {
		t.Errorf("required %v, carried %v, alternate %d, carry %d, trip %d, block %d; want true, true, 1200, 72, 4872, 7992", r.Required, r.Carried, p.Alternate, p.Carry, p.Trip, p.Block)
	}
	if p.HoldMinutes != 0 {
		t.Errorf("the flight can hold %v minutes with the fuel of the rule and no more", p.HoldMinutes)
	}
	// The rules require an alternate and the schedule has none: the
	// release says so and carries none.
	bad.Alternate, bad.AlternateKM = "", 0
	if r = plan(t, bad); !r.Required || r.Carried || r.Plan.Alternate != 0 {
		t.Errorf("with no airport for it: required %v, carried %v, alternate %d kg", r.Required, r.Carried, r.Plan.Alternate)
	}

	// A route around an airspace adds 30 minutes: 2.5 hours, 6,000 kg.
	routed := in()
	routed.Route = 30
	if r = plan(t, routed); r.RouteMin != 150 || r.Plan.Trip != 6000 {
		t.Errorf("route %d minutes and trip %d kg, want 150 and 6000", r.RouteMin, r.Plan.Trip)
	}

	// The carrier's 30 minutes of a hold: 1,000 kg, which cost 60 kg to
	// carry, and with which the flight can hold 30 minutes.
	extra := in()
	extra.ExtraMinutes = 30
	if r = plan(t, extra); r.Plan.Extra != 1000 || r.Plan.Carry != 60 || r.Plan.Trip != 4860 || r.Plan.HoldMinutes != 30 || r.ExtraMinutes != 30 {
		t.Errorf("extra %d, carry %d, trip %d, hold %v minutes; want 1000, 60, 4860, 30", r.Plan.Extra, r.Plan.Carry, r.Plan.Trip, r.Plan.HoldMinutes)
	}
}

// The European scheme requires an alternate for a flight of more than 6
// hours. 6,000 km are 6,300 km of route and 7.5 hours.
func TestTheTimeOfTheFlightIsTheTimeOfItsRoute(t *testing.T) {
	long := in()
	long.Rules, long.Flight.KM = jd.EASA, 6000
	long.Destination.Runways = 2
	r := plan(t, long)
	if !r.Required || r.Why != "the flight is more than 6 hours" || r.RouteMin != 450 {
		t.Errorf("required %v (%q), route %d minutes; want true for the 6 hours, 450", r.Required, r.Why, r.RouteMin)
	}
	long.Flight.KM = 1600
	if r = plan(t, long); r.Required {
		t.Errorf("a flight of 2 hours to 2 runways in good weather requires an alternate: %s", r.Why)
	}
}

// Fuel for the next leg is loaded in the room that the limits leave.
func TestTheFuelForTheNextLeg(t *testing.T) {
	// The room is 9,200 kg under the landing limit. 3,000 kg fit, and cost
	// 0.03 x 2 x 3,000 = 180 kg to carry.
	tank := in()
	tank.Tanker = 3000
	r := plan(t, tank)
	if r.Tanker != 3000 || r.Plan.Tanker != 3000 || r.Plan.Carry != 180 || r.Plan.Trip != 4980 || r.Plan.Block != 9900 {
		t.Errorf("tanker %d, carry %d, trip %d, block %d; want 3000, 180, 4980, 9900", r.Tanker, r.Plan.Carry, r.Plan.Trip, r.Plan.Block)
	}
	// A landing limit of 54,000 kg leaves 1,200 kg. Each kilogram is 1.06
	// kg at the take-off, and the desk loads 1,200 / 1.06 = 1,132 kg.
	tank.Figures.Weights.MaxLanding = 54000
	if r = plan(t, tank); r.Tanker != 1132 || len(r.Over) != 0 || r.Plan.LandingWeight != 53932 {
		t.Errorf("tanker %d, over %v, landing weight %d; want 1132, none, 53932", r.Tanker, r.Over, r.Plan.LandingWeight)
	}
	// A flight at its landing limit takes none.
	tank.Figures.Weights.MaxLanding = 52800
	if r = plan(t, tank); r.Tanker != 0 || r.Plan.Tanker != 0 || len(r.Over) != 0 {
		t.Errorf("tanker %d with no room, over %v", r.Tanker, r.Over)
	}
	// A flight that is over a limit takes none, and leaves cargo.
	tank.Figures.Weights.MaxLanding = 52500
	if r = plan(t, tank); r.Tanker != 0 || r.CargoLeft != 300 {
		t.Errorf("tanker %d and %d kg of cargo left, want 0 and 300", r.Tanker, r.CargoLeft)
	}
}

// A flight that is over a limit: the desk takes off the carrier's extra
// minutes, then the cargo, then checked bags.
func TestAFlightOverALimitLeavesCargoAndThenBags(t *testing.T) {
	// The take-off weight is 57,600 kg. With a limit of 57,000 kg the
	// flight leaves 600 kg of its 1,000 kg of cargo.
	over := in()
	over.Figures.Weights.MaxTakeOff = 57000
	r := plan(t, over)
	if r.CargoLeft != 600 || r.Cargo != 400 || r.BagsLeft != 0 || len(r.Over) != 0 || r.Plan.TakeOffWeight != 57000 {
		t.Errorf("cargo left %d, carried %d, bags left %d, over %v, take-off %d; want 600, 400, 0, none, 57000", r.CargoLeft, r.Cargo, r.BagsLeft, r.Over, r.Plan.TakeOffWeight)
	}
	// With 30 extra minutes the flight is 1,660 kg over. The extra minutes
	// go first, and the flight is then the one above.
	over.ExtraMinutes = 30
	if r = plan(t, over); r.ExtraMinutes != 0 || r.Plan.Extra != 0 || r.CargoLeft != 600 {
		t.Errorf("extra minutes %d (%d kg) and %d kg of cargo left; want 0, 0, 600", r.ExtraMinutes, r.Plan.Extra, r.CargoLeft)
	}
	// Extra minutes that fit stay: a limit of 58,660 kg is the weight with
	// them.
	over.Figures.Weights.MaxTakeOff = 58660
	if r = plan(t, over); r.ExtraMinutes != 30 || r.CargoLeft != 0 || len(r.Over) != 0 {
		t.Errorf("extra minutes %d, cargo left %d, over %v; want 30, 0, none", r.ExtraMinutes, r.CargoLeft, r.Over)
	}
	// A limit of 56,000 kg: 1,600 kg over. All the cargo, and 600 kg of
	// the 1,600 kg of bags that 100 passengers have.
	over = in()
	over.Figures.Weights.MaxTakeOff = 56000
	if r = plan(t, over); r.CargoLeft != 1000 || r.Cargo != 0 || r.BagsLeft != 600 || len(r.Over) != 0 || r.Passengers != 100 {
		t.Errorf("cargo left %d, bags left %d, over %v, passengers %d; want 1000, 600, none, 100", r.CargoLeft, r.BagsLeft, r.Over, r.Passengers)
	}
	// A limit of 54,000 kg: 3,600 kg over. The cargo and all the bags are
	// 2,600 kg, and the flight is still 1,000 kg over.
	over.Figures.Weights.MaxTakeOff = 54000
	r = plan(t, over)
	if want := []jd.Excess{{Limit: jd.LimitTakeOff, Kg: 1000}}; r.CargoLeft != 1000 || r.BagsLeft != 1600 || !reflect.DeepEqual(r.Over, want) {
		t.Errorf("cargo left %d, bags left %d, over %v; want 1000, 1600, %v", r.CargoLeft, r.BagsLeft, r.Over, want)
	}
	// Tanks of 6,000 kg do not hold the 6,720 kg of the plan. No payload
	// that the flight leaves changes that.
	over = in()
	over.Figures.Weights.MaxFuel = 6000
	r = plan(t, over)
	if want := []jd.Excess{{Limit: jd.LimitFuel, Kg: 720}}; r.CargoLeft != 0 || r.BagsLeft != 0 || !reflect.DeepEqual(r.Over, want) {
		t.Errorf("cargo left %d, bags left %d, over %v; want 0, 0, %v", r.CargoLeft, r.BagsLeft, r.Over, want)
	}
}
