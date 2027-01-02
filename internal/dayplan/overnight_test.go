package dayplan

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

func cancelByOperations(pf *Flight) {
	pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations"
}

// The next day begins where the day left the aircraft. Until 23 December
// 2026 every aircraft began each day where the schedule has it, wherever
// the day before had left it.
//
// The line is UA1 ORD-BOS, UA2 BOS-ORD, UA3 ORD-LAX, UA4 LAX-ORD and UA5
// ORD-BOS. At 1230 operations cancel UA4. N1 stays at Los Angeles, UA5 has
// no aircraft, and the day leaves N1 at Los Angeles where its last leg was
// to land at Boston.
//
// On the next day N1 begins at Los Angeles. UA1 and UA3 leave Chicago and
// UA2 leaves Boston: none has an aircraft. UA4 leaves Los Angeles at 1800
// with N1 and its own crew, and UA5 follows. That day ends with N1 at
// Boston, and the day after it all 5 legs fly.
func TestTheNextDayBeginsWhereTheDayLeftTheAircraft(t *testing.T) {
	m := lineOfFive()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if left := p.Left(); len(left) != 0 {
		t.Fatalf("a day with every leg flown leaves aircraft out of place: %v", left)
	}
	p.Update(m.Flights[3], cancelByOperations)
	p.Replan(m, "UA", "N1", 12*60+30)
	if a := p.Of(m.Flights[4]); a.Reason != "no aircraft: N1 is at LAX" {
		t.Fatalf("UA5 after UA4 was cancelled: %+v", a)
	}
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N1": "LAX"}) {
		t.Fatalf("the day leaves %v, want N1 at LAX", left)
	}

	p.Rebuild(m, onTime)
	got := fates(p, m)
	for _, n := range []string{"1", "2", "3"} {
		if a := got[n]; a.Reason != "no aircraft: N1 is at LAX" {
			t.Errorf("UA%s on the next day, with N1 at LAX: %+v", n, a)
		}
	}
	for _, n := range []string{"4", "5"} {
		if a := got[n]; a.Cancelled || a.DepDelay != 0 || a.Reserve {
			t.Errorf("UA%s on the next day flies on time from where N1 is: %+v", n, a)
		}
	}
	if p.Summary.Cancelled != 3 {
		t.Errorf("%d flights cancelled on the next day, want UA1, UA2 and UA3", p.Summary.Cancelled)
	}
	fleet := p.Fleet(m, "UA", 0)
	if len(fleet) != 1 || fleet[0].At != "LAX" || len(fleet[0].Stranded) != 3 || len(fleet[0].Next) != 2 {
		t.Errorf("the list of aircraft on the next day: %+v", fleet)
	}
	if left := p.Left(); len(left) != 0 {
		t.Errorf("the next day ends with N1 at BOS, and the plan says %v", left)
	}

	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled on the third day, want none", p.Summary.Cancelled)
	}

	// UA5 alone is cancelled: N1 stays at Chicago, where its line begins.
	// The next day loses nothing.
	p = BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[4], cancelByOperations)
	p.Replan(m, "UA", "N1", 22*60+30)
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N1": "ORD"}) {
		t.Fatalf("the day leaves %v, want N1 at ORD", left)
	}
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled after a night at the airport where the line begins", p.Summary.Cancelled)
	}
}

// Where a day leaves an aircraft is said of the line that the aircraft was
// to end, and not of the aircraft's own line. Operations cancel UA1 at
// 0600 and swap N1 with N2 at 0630. N2 has the legs of N1 from UA2, and
// does not leave Boston: Boston is where the last of them, UA5, was to
// land, so that line has its aircraft for the morning. N1 has UA22
// BOS-JFK, the last leg of the line of N2, and is at Chicago. The line of
// N2 begins the next day at Chicago, which is where it begins in the
// schedule, and every leg flies.
func TestTheDayLeavesTheLineOfTheLastLegAnAircraftWasToFly(t *testing.T) {
	m := twoLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[0], cancelByOperations)
	p.Replan(m, "UA", "N1", 6*60)
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+30); err != nil {
		t.Fatal(err)
	}
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N2": "ORD"}) {
		t.Fatalf("the day leaves %v, want the line of N2 with its aircraft at ORD", left)
	}
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled on the next day, want none: %+v", p.Summary.Cancelled, fates(p, m))
	}
}

// overnightLine is 1 aircraft whose line begins at Boston: UA41 BOS-ORD
// 0800-1000 and UA42 ORD-DEN 1100-1300, 1 duty.
func overnightLine() *world.Manifest {
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0041", From: "BOS", To: "ORD", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0042", From: "ORD", To: "DEN", DepMin: 11 * 60, ArrMin: 13 * 60, Tail: "N1", Equipment: "738"},
	}}
}

// An aircraft that the night left at a crew base is ferried by reserve
// pilots. N1 begins the day at Chicago, and its line begins at Boston.
// UA41 from Boston has no aircraft. Its crew reports at Chicago, where the
// aircraft is, and flies UA42 on time.
//
// At 0000 operations ask for a ferry to Boston. No crew is with N1.
// Chicago is the crew base, and the reserve pilots are at the aircraft 90
// minutes after the call: off at 0130, 2 hours, in at 0330. UA41 leaves
// Boston on time at 0800 with its own crew, and UA42 leaves Chicago on
// time with that crew.
//
// Denver is no crew base, and the pilots of Chicago are not at an aircraft
// that stood there for the night: no leg brought them. The ferry does not
// fly, and the reason is the refusal of the crew member's machine. Until 1
// January 2027 the plan had pilots at the aircraft at 0600, "sent when the
// day before ended", and the ferry left then.
//
// With a second aircraft the schedule has UA61, Chicago to Denver from
// 0500 to 0700. The pilots report at Chicago at 0400 and ride it. The
// ferry leaves 30 minutes after UA61 is in, at 0730, and is at Boston 4
// hours later, at 1130. N1 has turned at 1200 and UA41 leaves then, 240
// minutes late. It lands at 1400, and UA42 leaves at 1430, 210 minutes
// late.
//
// A ride is a leg that flies from the crew base to the aircraft. UA62
// leaves Boston for Denver: the pilots are not at Boston, and Boston is no
// crew base. UA63 leaves Chicago for Boston: N1 is not there. A ride that
// is cancelled carries nobody. A ride whose report has passed is not made:
// at 0430 the report for UA61 was 30 minutes before.
func TestAFerryFromACrewBaseFliesWithReservePilots(t *testing.T) {
	m := overnightLine()
	one, two := m.Flights[0], m.Flights[1]
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "ORD"}})
	if a := p.Of(one); a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("UA41 with N1 at Chicago: %+v", a)
	}
	if a := p.Of(two); a.Cancelled || a.Reserve || a.DepDelay != 0 {
		t.Fatalf("UA42 with its crew at Chicago: %+v", a)
	}
	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "ORD", To: "BOS", Dep: FerryNotice, Block: 120, Before: Key(one)}, 0)
	if fe.Failed != "" || fe.Out != 90 || fe.In != 210 || !fe.Reserve {
		t.Fatalf("the ferry: %+v", fe)
	}
	if a := p.Of(one); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA41 after the ferry: %+v", a)
	}
	if a := p.Of(two); a.Cancelled || a.Reserve || a.DepDelay != 0 {
		t.Errorf("UA42 after the ferry, with the crew that flew UA41: %+v", a)
	}
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled after the ferry", p.Summary.Cancelled)
	}
	// At 0200 the ferry is in the air, and the line worked again is the
	// same line.
	if changed := p.Replan(m, "UA", "N1", 2*60); len(changed) != 0 {
		t.Errorf("the line worked again with the ferry in the air changed %v", changed)
	}
	if fl := p.Fleet(m, "UA", 2*60); len(fl) != 1 || fl[0].At != "BOS" || !fl[0].Airborne {
		t.Errorf("at 0200 N1 is on its way to Boston: %+v", fl)
	}

	p = BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	ask := Ferry{Carrier: "UA", Aircraft: "N1", From: "DEN", To: "BOS", Dep: FerryNotice, Block: 240, Before: Key(one)}
	fe, _ = p.AddFerry(m, ask, 0)
	if want := "no crew is with N1 at DEN: the reserve crew is at ORD, and N1 is at DEN: a crew comes to an aircraft only on a leg that flies there"; fe.Failed != want || len(p.Ferries("UA")) != 0 {
		t.Fatalf("a ferry from Denver, where the aircraft stood for the night: %+v\nwant it not to fly: %s", fe, want)
	}
	if a := p.Of(one); !a.NoAircraft() {
		t.Errorf("UA41 with no ferry: %+v", a)
	}

	m.Flights = append(m.Flights,
		world.Flight{Carrier: "UA", Number: "0061", From: "ORD", To: "DEN", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0062", From: "BOS", To: "DEN", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N3", Equipment: "738"},
		world.Flight{Carrier: "UA", Number: "0063", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N4", Equipment: "738"})
	ride, other, elsewhere := m.Flights[2], m.Flights[3], m.Flights[4]
	build := func() *Plan {
		return BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	}
	p = build()
	ask.Base, ask.Ride = "ORD", &ride
	fe, _ = p.AddFerry(m, ask, 0)
	if fe.Failed != "" || fe.Out != 7*60+30 || fe.In != 11*60+30 || !fe.Reserve || !fe.Callout {
		t.Fatalf("a ferry from Denver with pilots who ride UA61: %+v\nwant off 0730, in 1130", fe)
	}
	if a := p.Of(one); a.Cancelled || a.DepDelay != 240 || a.LateAircraft != 240 {
		t.Errorf("UA41 after the ferry from Denver: %+v", a)
	}
	if a := p.Of(two); a.Cancelled || a.DepDelay != 210 || a.Reserve {
		t.Errorf("UA42 after the ferry from Denver: %+v", a)
	}
	// The pilots were named before their report: the plan made again at
	// 0430, after the report, keeps them and the time of the ferry.
	p.Replan(m, "UA", "N1", 4*60+30)
	if got := p.Ferries("UA"); len(got) != 1 || got[0].Failed != "" || got[0].Out != 7*60+30 {
		t.Errorf("the ferry after the plan was made again at 0430: %+v", got)
	}
	for _, tc := range []struct {
		name string
		with func(p *Plan, fe *Ferry) int
		want string
	}{
		{"a ride from an airport where the pilots are not", func(p *Plan, fe *Ferry) int { fe.Ride = &other; return 0 },
			"no crew is with N1 at DEN: the reserve crew is at ORD, and UA62 leaves BOS"},
		{"a crew from an airport that is no crew base", func(p *Plan, fe *Ferry) int { fe.Ride, fe.Base = &other, "BOS"; return 0 },
			"no crew is with N1 at DEN: BOS is no crew base: no reserve is on call there"},
		{"a ride that is cancelled", func(p *Plan, fe *Ferry) int {
			p.Update(ride, func(pf *Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
			return 0
		}, "no crew is with N1 at DEN: UA61 does not fly"},
		{"a ride that lands at another airport", func(p *Plan, fe *Ferry) int { fe.Ride = &elsewhere; return 0 },
			"no crew is with N1 at DEN: UA63 lands at BOS, and N1 is at DEN"},
		{"a ride whose report has passed", func(p *Plan, fe *Ferry) int { return 4*60 + 30 },
			"no crew is with N1 at DEN: the reserve crew reports for UA61 at 0400, and it is 0430"},
	} {
		p := build()
		fe := ask
		now := tc.with(p, &fe)
		got, _ := p.AddFerry(m, fe, now)
		if got.Failed != tc.want || len(p.Ferries("UA")) != 0 {
			t.Errorf("%s: %+v\nwant it not to fly: %s", tc.name, got, tc.want)
		}
	}
}

// rideWorld is the line of the tests and UA61 of N2, which leaves Chicago
// for Los Angeles at the times given.
func rideWorld(dep, arr int) *world.Manifest {
	m := lineOfFive()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0061", From: "ORD", To: "LAX", DepMin: dep, ArrMin: arr, Tail: "N2", Equipment: "738"})
	return m
}

// Pilots ride a flight to an aircraft whose crew cannot fly it. N1 flies
// between Chicago and Minneapolis, 1 hour each way: UA71 at 0700, UA72
// back at 0900, UA73 at 1100 and UA74 back at 1300. Those 4 legs are 1
// duty. UA75 leaves Chicago for Boston at 1800 with a second crew. At 1230
// the captain of the first duty calls in sick at Minneapolis, which has no
// reserve: UA74 is cancelled for crew, N1 stays, and UA75 has no aircraft.
// Chicago is the crew base, and UA81 of N2 leaves it at 1700 and lands at
// Minneapolis at 1800.
//
// At 1530 the desk has no spare aircraft. A ferry with the crew at the
// aircraft fails, and the desk asks for a ride: pilots from Chicago ride
// UA81, are at N1 at 1830, and land it at Chicago at 1930. N1 has turned
// at 2000, and UA75 leaves then with its own crew, 120 minutes late. 1
// flight is cancelled where 2 were.
//
// When no pilot answers at Chicago, the desk does nothing. It does
// nothing with a ride that pilots cannot report for: UA73 left at 1100.
func TestTheDeskFerriesAnAircraftWithPilotsWhoRideToIt(t *testing.T) {
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Tail: tail, Equipment: "738", Seats: 160}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0071", "ORD", "MSP", 7*60, 8*60, "N1"),
		leg("0072", "MSP", "ORD", 9*60, 10*60, "N1"),
		leg("0073", "ORD", "MSP", 11*60, 12*60, "N1"),
		leg("0074", "MSP", "ORD", 13*60, 14*60, "N1"),
		leg("0075", "ORD", "BOS", 18*60, 20*60, "N1"),
		leg("0081", "ORD", "MSP", 17*60, 18*60, "N2"),
	}}
	three, four, five, ride := m.Flights[2], m.Flights[3], m.Flights[4], m.Flights[5]
	rides := func(on world.Flight) RecoverOptions {
		return RecoverOptions{
			Block: func(from, to string) int { return 60 },
			Rides: func(station string) []Ride {
				if station == "MSP" {
					return []Ride{{Base: "ORD", On: on}}
				}
				return nil
			},
		}
	}
	build := func() (*Plan, *stubStaff) {
		staff := &stubStaff{home: "ORD", pilots: true}
		p := BuildWith(m, testDay, onTime, Options{Calm: true, Staff: staff})
		if a, b := p.Of(four), p.Of(five); a.Duty != 1 || b.Duty != 2 {
			t.Fatalf("UA74 is of duty %d and UA75 of duty %d, want 1 and 2", a.Duty, b.Duty)
		}
		staff.sickID = "UA/N1/1"
		p.Replan(m, "UA", "N1", 12*60+30)
		if a := p.Of(four); !a.ForCrew() {
			t.Fatalf("UA74 with a sick captain: %+v", a)
		}
		if a := p.Of(five); a.Reason != "no aircraft: N1 is at MSP" {
			t.Fatalf("UA75 with N1 at Minneapolis: %+v", a)
		}
		return p, staff
	}
	p, asked := build()
	rec, _ := p.Recover(m, five, 15*60+30, rides(ride))
	if len(rec.Steps) != 1 || rec.Steps[0] != "ferry N1 MSP-ORD with a crew from ORD" || rec.WasCancelled != 2 || rec.Cancelled != 1 {
		t.Fatalf("the desk's recovery: %+v", rec)
	}
	// The roster hears the type and the seats of the aircraft: the pilots
	// of a ferry are of the fleet of its type.
	if n := len(asked.ferried); n == 0 || asked.ferried[n-1].Equipment != "738" || asked.ferried[n-1].Seats != 160 {
		t.Errorf("the roster was asked for the pilots of %d ferries, the last of the type %+v: want a 738 with 160 seats", n, asked.ferried)
	}
	fe := p.Ferries("UA")
	if len(fe) != 1 || fe[0].Out != 18*60+30 || fe[0].In != 19*60+30 || fe[0].Base != "ORD" || !fe[0].Reserve {
		t.Fatalf("the ferry: %+v", fe)
	}
	if a := p.Of(five); a.Cancelled || a.Reserve || a.DepDelay != 120 || a.LateAircraft != 120 {
		t.Errorf("UA75 after the ferry: %+v", a)
	}
	// The pilots report at 1600 for UA81. The plan made again at 1630 keeps
	// them: they were named before their report. Until 31 December 2026 a
	// pass after 1600 found the hour of the report passed, and the ferry
	// had no pilots.
	p.Replan(m, "UA", "N1", 16*60+30)
	if fe := p.Ferries("UA"); len(fe) != 1 || fe[0].Failed != "" || fe[0].Out != 18*60+30 || !fe[0].Reserve {
		t.Errorf("the ferry after the plan was made again at 1630: %+v", fe)
	}
	if a := p.Of(five); a.Cancelled || a.DepDelay != 120 {
		t.Errorf("UA75 after the plan was made again at 1630: %+v", a)
	}

	p, staff := build()
	staff.pilots = false
	if rec, _ := p.Recover(m, five, 15*60+30, rides(ride)); len(rec.Steps) != 0 || len(p.Ferries("UA")) != 0 {
		t.Errorf("with no pilots at Chicago the desk did %+v and has %d ferries", rec, len(p.Ferries("UA")))
	}
	p, _ = build()
	if rec, _ := p.Recover(m, five, 15*60+30, rides(three)); len(rec.Steps) != 0 || len(p.Ferries("UA")) != 0 {
		t.Errorf("with a ride that has left the desk did %+v and has %d ferries", rec, len(p.Ferries("UA")))
	}
}

// The day names the aircraft that it leaves where their lines do not
// begin. Operations cancel UA4 and UA5 at 1230. N1 flies UA3 to Los
// Angeles and has no more legs. Its line begins at Chicago, so N1 at Los
// Angeles is out of place for the morning. When UA5 alone is cancelled,
// N1 ends the day at Chicago, where its line begins, and is not.
//
// At 1730 operations ferry N1 to Chicago. The crew of UA4 is with it, and
// the ferry needs 45 minutes of notice: off at 1815, 4 hours, in at 2215.
// The day then leaves N1 at Chicago, and the next day loses nothing.
//
// A ferry that is asked for at 2330 cannot leave before midnight, and the
// plan does not keep it.
func TestTheDayNamesTheAircraftItLeavesOutOfPlace(t *testing.T) {
	m := lineOfFive()
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	p.Update(m.Flights[4], cancelByOperations)
	p.Replan(m, "UA", "N1", 12*60+30)
	if got := p.Strays(m, "UA"); len(got) != 0 {
		t.Errorf("with UA5 cancelled N1 ends the day where its line begins, and the plan says %+v", got)
	}
	p.Update(m.Flights[3], cancelByOperations)
	p.Replan(m, "UA", "N1", 12*60+30)
	want := []Stray{{Tail: "N1", At: "LAX", Line: "N1", Begins: "ORD"}}
	if got := p.Strays(m, "UA"); !reflect.DeepEqual(got, want) {
		t.Fatalf("the aircraft out of place are %+v, want %+v", got, want)
	}
	if got := p.Strays(m, "DL"); len(got) != 0 {
		t.Errorf("another carrier has %+v", got)
	}

	late, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "LAX", To: "ORD", Dep: 23*60 + 30 + FerryNotice, Block: 240}, 23*60+30)
	if late.Failed != "it cannot leave before midnight" || len(p.Ferries("UA")) != 0 {
		t.Errorf("a ferry asked for at 2330: %+v, and the plan keeps %d", late, len(p.Ferries("UA")))
	}

	fe, _ := p.AddFerry(m, Ferry{Carrier: "UA", Aircraft: "N1", From: "LAX", To: "ORD", Dep: 17*60 + 30 + FerryNotice, Block: 240}, 17*60+30)
	if fe.Failed != "" || fe.Out != 18*60+15 || fe.In != 22*60+15 || fe.Reserve {
		t.Fatalf("the ferry for the morning: %+v", fe)
	}
	if got := p.Strays(m, "UA"); len(got) != 0 {
		t.Errorf("after the ferry the plan still has %+v out of place", got)
	}
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N1": "ORD"}) {
		t.Errorf("the day leaves %v, want N1 at ORD", left)
	}
	p.Rebuild(m, onTime)
	if p.Summary.Cancelled != 0 {
		t.Errorf("%d flights cancelled on the next day, want none", p.Summary.Cancelled)
	}
}

// Pilots of the ferry's own fly it when the crew at the aircraft cannot.
// N1 is at Los Angeles at 1730 with the crew of UA4, which reported at
// 1700. A ferry of 14 hours is over that crew's limit, and Los Angeles has
// no reserve. UA61 leaves Chicago at 1830 and lands at 2230: pilots from
// Chicago ride it and fly the ferry, off at 2300. Without such a ride the
// ferry does not fly.
func TestPilotsOfItsOwnFlyAFerryThatTheCrewAtTheAircraftCannot(t *testing.T) {
	m := rideWorld(18*60+30, 22*60+30)
	build := func() *Plan {
		p := BuildWith(m, testDay, onTime, Options{Calm: true})
		p.Update(m.Flights[3], cancelByOperations)
		p.Update(m.Flights[4], cancelByOperations)
		p.Replan(m, "UA", "N1", 12*60+30)
		return p
	}
	ask := Ferry{Carrier: "UA", Aircraft: "N1", From: "LAX", To: "ORD", Dep: 17*60 + 30 + FerryNotice, Block: 14 * 60}
	fe, _ := build().AddFerry(m, ask, 17*60+30)
	if !strings.HasPrefix(fe.Failed, "the crew at LAX cannot fly it") {
		t.Fatalf("a ferry of 14 hours with the crew of UA4: %+v", fe)
	}
	ride := m.Flights[5]
	ask.Base, ask.Ride = "ORD", &ride
	fe, _ = build().AddFerry(m, ask, 17*60+30)
	if fe.Failed != "" || fe.Out != 23*60 || !fe.Reserve {
		t.Errorf("the ferry with pilots who ride UA61: %+v", fe)
	}
}

// A crew reports where the night left its aircraft, when that is the
// crew's own base. The line of N1 is UA41 BOS-ORD 0800-1000 and UA42
// ORD-DEN 1100-1300, 1 duty, and Chicago is the crew base: the crew of a
// duty that begins at Boston is of Chicago. N1 begins the day at Chicago.
// UA41 has no aircraft. The airline knew in the night where N1 was, and
// the crew reports at Chicago, its base, at 1000. UA42 leaves on time with
// that crew and no reserve. Only UA41 is cancelled, and the day ends with
// N1 where its line has it.
//
// A crew does not report at an airport that is not its base: no leg
// brought it there. The line of 5 legs begins at Chicago with UA1 at 0700,
// and N1 begins the day at Boston. UA1 has no aircraft. The crew of UA1,
// UA2 and UA3 is at Chicago, and UA2 leaves Boston: the crew member's
// machine refuses the move, and UA2 is cancelled for crew. N1 stays at
// Boston and each of the 5 legs is cancelled. Until 1 January 2027 that
// crew reported at Boston at 0850 with no leg that carried it, and the
// picture of the laws had each of its members at Chicago: the day broke
// L4.
//
// A cancellation in the day is not known in the night. Operations cancel
// UA1 at 0600 and swap N1 with N2, which is at Boston. UA2 has an aircraft
// there, and its crew is at Chicago: TestASwapAndAFerryRecoverALine.
func TestACrewReportsWhereTheNightLeftItsAircraft(t *testing.T) {
	m := overnightLine()
	staff := &stubStaff{home: "ORD"}
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Staff: staff, Starts: map[string]string{"UA/N1": "ORD"}})
	got := fates(p, m)
	if a := got["41"]; a.Reason != "no aircraft: N1 is at ORD" {
		t.Fatalf("UA41 with N1 at Chicago: %+v", a)
	}
	if a := got["42"]; a.Cancelled || a.DepDelay != 0 || a.Reserve {
		t.Errorf("UA42 flies on time with its own crew: %+v", a)
	}
	if p.Summary.Cancelled != 1 {
		t.Errorf("%d flights cancelled, want UA41", p.Summary.Cancelled)
	}
	if left := p.Left(); len(left) != 0 {
		t.Errorf("the day leaves %v out of place", left)
	}
	// The roster checks the duty from UA42, with the report at 1000.
	var first *DutyRef
	for i := range staff.checked {
		if d := staff.checked[i]; d.N == 1 {
			first = &staff.checked[i]
			break
		}
	}
	if first == nil || len(first.Duty.Legs) != 1 || first.Duty.Legs[0].Flight != "UA0042" || !first.Duty.Report.Equal(testDay.Add(10*time.Hour)) {
		t.Errorf("the first check of the duty: %+v", first)
	}

	m = lineOfFive()
	p = BuildWith(m, testDay, onTime, Options{Calm: true, Staff: &stubStaff{home: "ORD"}, Starts: map[string]string{"UA/N1": "BOS"}})
	got = fates(p, m)
	if a := got["1"]; a.Reason != "no aircraft: N1 is at BOS" {
		t.Fatalf("UA1 with N1 at Boston: %+v", a)
	}
	if a := got["2"]; a.Reason != "crew: the crew is at ORD" {
		t.Errorf("UA2 from Boston, with its crew at Chicago: %+v\nwant it cancelled for crew: the crew is at ORD", a)
	}
	for _, n := range []string{"3", "4", "5"} {
		if a := got[n]; !a.NoAircraft() {
			t.Errorf("UA%s with N1 at Boston: %+v", n, a)
		}
	}
	if fl := p.Fleet(m, "UA", 24*60); p.Summary.Cancelled != 5 || len(fl) != 1 || fl[0].At != "BOS" {
		t.Errorf("%d flights cancelled, and the day ends with %+v: want 5, and N1 at BOS", p.Summary.Cancelled, fl)
	}

	// The base is the crew's own. The carrier has 2 crew bases, Chicago
	// and Denver. The line of N1 is UA41 DEN-ORD 0800-1000 and UA42 ORD-BOS
	// 1100-1300: the crew of that duty is of Denver. The night left N1 at
	// Chicago, which is a crew base and not that crew's. The crew is at
	// Denver, and UA42 leaves Chicago with no crew.
	m = &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0041", From: "DEN", To: "ORD", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N1", Equipment: "738"},
		{Carrier: "UA", Number: "0042", From: "ORD", To: "BOS", DepMin: 11 * 60, ArrMin: 13 * 60, Tail: "N1", Equipment: "738"},
	}}
	p = BuildWith(m, testDay, onTime, Options{Calm: true, Staff: &basesStaff{bases: map[string]bool{"ORD": true, "DEN": true}}, Starts: map[string]string{"UA/N1": "ORD"}})
	got = fates(p, m)
	if a, b := got["41"], got["42"]; a.Reason != "no aircraft: N1 is at ORD" || b.Reason != "crew: the crew is at DEN" {
		t.Errorf("UA41 %+v and UA42 %+v\nwant UA42 from Chicago with no crew: the crew of Denver is at DEN", a, b)
	}
}

// basesStaff is stubStaff for a carrier with more than 1 crew base. A
// station that is a base is the base for the duties that begin there, and
// ORD is the base for each other station. No base has a reserve.
type basesStaff struct {
	stubStaff
	bases map[string]bool
}

func (s *basesStaff) Base(_, _, station string) bool { return s.bases[station] }
func (s *basesStaff) BaseFor(_, _, station string) string {
	if s.bases[station] {
		return station
	}
	return "ORD"
}

// The night rule holds when the line is worked again in the day. At 0900
// UA41 has passed with no aircraft, and the crew is still at Chicago for
// UA42: nothing changes.
func TestACrewAtItsAircraftStaysThereWhenTheLineIsWorkedAgain(t *testing.T) {
	m := overnightLine()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "ORD"}})
	if changed := p.Replan(m, "UA", "N1", 9*60); len(changed) != 0 {
		t.Errorf("the line worked again at 0900 changed %v", changed)
	}
	if a := p.Of(m.Flights[1]); a.Cancelled || a.Reserve || a.DepDelay != 0 {
		t.Errorf("UA42 at 0900, with the crew at Chicago: %+v", a)
	}
}

// Aircraft that a swap joined are given to the lines by where they are.
// The lines are A, DEN-BOS; B, ORD-DEN; and C, JFK-MIA.
//
// Aircraft A is at Denver, B at Seattle and C at Miami. B's line ends at
// Denver, and the aircraft that is there is its aircraft for the morning:
// that is A. C is where its line ends. The aircraft left over is B, at
// Seattle, and the line left over is A: that line begins the next day at
// Seattle.
//
// Aircraft A is at Los Angeles, B at Seattle and C at Phoenix, and the
// lines are A, ORD-BOS; B, DEN-LAX and LAX-DEN; and C, JFK-MIA. No
// aircraft is where a line ends. B's line leaves Los Angeles, so the
// aircraft at Los Angeles is given to it: it can fly LAX-DEN on the next
// day. The other 2 are given in the order of their names.
func TestTheDayGivesEachLineAnAircraftByWhereItIs(t *testing.T) {
	leg := func(tail, from, to string, dep int) world.Flight {
		return world.Flight{Carrier: "UA", Number: tail + from, From: from, To: to, DepMin: dep, ArrMin: dep + 120, Tail: tail, Equipment: "738"}
	}
	lines := []string{"UA/A", "UA/B", "UA/C"}
	// A leg of A's line is flown by B, and a leg of B's line by C: a swap
	// joined the 3 lines.
	joined := func() *Plan {
		return &Plan{ac: map[string]string{"a": "B", "b": "C"}, acLine: map[string]string{"a": "UA/A", "b": "UA/B"}}
	}
	p := joined()
	p.leave(map[string][]world.Flight{
		"UA/A": {leg("A", "DEN", "BOS", 600)},
		"UA/B": {leg("B", "ORD", "DEN", 600)},
		"UA/C": {leg("C", "JFK", "MIA", 600)},
	}, lines, map[string]*acRun{"UA/A": {name: "A", at: "DEN"}, "UA/B": {name: "B", at: "SEA"}, "UA/C": {name: "C", at: "MIA"}})
	if want := map[string]leftAt{"UA/A": {tail: "B", at: "SEA"}}; !reflect.DeepEqual(p.left, want) {
		t.Errorf("the day leaves %v, want %v", p.left, want)
	}

	p = joined()
	p.leave(map[string][]world.Flight{
		"UA/A": {leg("A", "ORD", "BOS", 600)},
		"UA/B": {leg("B", "DEN", "LAX", 480), leg("B", "LAX", "DEN", 660)},
		"UA/C": {leg("C", "JFK", "MIA", 600)},
	}, lines, map[string]*acRun{"UA/A": {name: "A", at: "LAX"}, "UA/B": {name: "B", at: "SEA"}, "UA/C": {name: "C", at: "PHX"}})
	want := map[string]leftAt{"UA/A": {tail: "B", at: "SEA"}, "UA/B": {tail: "A", at: "LAX"}, "UA/C": {tail: "C", at: "PHX"}}
	if !reflect.DeepEqual(p.left, want) {
		t.Errorf("the day leaves %v, want %v", p.left, want)
	}

	// Lines that no swap joined keep their own aircraft. Aircraft A is at
	// Denver, where B's line ends, and B is at Boston, where A's line
	// ends. Nobody swapped them, and both are out of place.
	p = &Plan{}
	p.leave(map[string][]world.Flight{
		"UA/A": {leg("A", "ORD", "BOS", 600)},
		"UA/B": {leg("B", "JFK", "DEN", 600)},
	}, []string{"UA/A", "UA/B"}, map[string]*acRun{"UA/A": {name: "A", at: "DEN"}, "UA/B": {name: "B", at: "BOS"}})
	want = map[string]leftAt{"UA/A": {tail: "A", at: "DEN"}, "UA/B": {tail: "B", at: "BOS"}}
	if !reflect.DeepEqual(p.left, want) {
		t.Errorf("with no swap the day leaves %v, want %v", p.left, want)
	}
}

// An aircraft that a swap left with no legs is given the line that has no
// aircraft. N1 begins the day at Los Angeles, and UA1, UA2 and UA3 have no
// aircraft. At 1510 operations swap N1 with N2, which left Boston for New
// York at 1500. N2 has UA4 and UA5 and is not at Los Angeles: they have no
// aircraft. N1 has no leg. The day leaves N2 at New York, where its own
// line ends, and N1 at Los Angeles: the line of N1 begins the next day
// there, and UA4 and UA5 fly.
func TestAnAircraftWithNoLegsIsGivenTheLineThatHasNone(t *testing.T) {
	m := twoLines()
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "LAX"}})
	if _, err := p.Swap(m, "UA", "N1", "N2", 15*60+10); err != nil {
		t.Fatal(err)
	}
	if a := p.Of(m.Flights[3]); a.Reason != "no aircraft: N2 is at JFK" {
		t.Fatalf("UA4 after the swap: %+v", a)
	}
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N1": "LAX"}) {
		t.Fatalf("the day leaves %v, want the line of N1 with its aircraft at LAX", left)
	}
	if got, want := p.Strays(m, "UA"), []Stray{{Tail: "N1", At: "LAX", Line: "N1", Begins: "ORD"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aircraft out of place are %+v, want %+v", got, want)
	}
	p.Rebuild(m, onTime)
	got := fates(p, m)
	for _, n := range []string{"4", "5", "21", "22"} {
		if a := got[n]; a.Cancelled {
			t.Errorf("UA%s on the next day: %+v", n, a)
		}
	}
	if p.Summary.Cancelled != 3 {
		t.Errorf("%d flights cancelled on the next day, want UA1, UA2 and UA3", p.Summary.Cancelled)
	}
}

// An aircraft that flies no leg in the day is where the night left it. N1
// begins the day at Denver, which its line does not leave. N2 flew its 1
// leg to Boston at 0500. At 0650 operations swap them: N2 has every leg of
// N1, and N1 has none. The line of N1 ends at Boston, where N2 is. The
// line of N2 is left with N1, which is still at Denver.
func TestAnAircraftThatFliesNoLegIsWhereTheNightLeftIt(t *testing.T) {
	m := lineOfFive()
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, Tail: "N2", Equipment: "738"})
	p := BuildWith(m, testDay, onTime, Options{Calm: true, Starts: map[string]string{"UA/N1": "DEN"}})
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+50); err != nil {
		t.Fatal(err)
	}
	if left := p.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N2": "DEN"}) {
		t.Errorf("the day leaves %v, want the line of N2 with its aircraft at DEN", left)
	}
	if got, want := p.Strays(m, "UA"), []Stray{{Tail: "N1", At: "DEN", Line: "N2", Begins: "ORD"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the aircraft out of place are %+v, want %+v", got, want)
	}
}

// A flight that the world has flown has left, whatever minute a change is
// made with. The world flies UA1 at 0700. A swap that was asked for at
// 0655 is made after that: UA1 stays the leg of N1, which flew it, and the
// legs still to come go to N2. Without the world's word the plan took UA1
// for a leg still to come and gave it to N2.
//
// The plan does not let a flight leave that it has cancelled, or that it
// has leave later than the turn of the loop.
func TestAFlightThatTheWorldHasFlownHasLeft(t *testing.T) {
	m := twoLines()
	one, two, three := m.Flights[0], m.Flights[1], m.Flights[2]
	p := BuildWith(m, testDay, onTime, Options{Calm: true})
	if p.Depart(one, 6*60+59) {
		t.Fatal("UA1 leaves at 0700, and the plan let it leave in the turn that ends at 0659")
	}
	if !p.Depart(one, 7*60) || !p.Of(one).Left {
		t.Fatalf("UA1 in the turn that ends at 0700: %+v", p.Of(one))
	}
	if _, err := p.Swap(m, "UA", "N1", "N2", 6*60+55); err != nil {
		t.Fatal(err)
	}
	if p.Aircraft(one) != "N1" || p.Aircraft(two) != "N2" {
		t.Errorf("after the swap UA1 is flown by %s and UA2 by %s, want N1 and N2", p.Aircraft(one), p.Aircraft(two))
	}
	p.Update(three, cancelByOperations)
	if p.Depart(three, 13*60) || p.Of(three).Left {
		t.Errorf("the plan let UA3 leave, which is cancelled: %+v", p.Of(three))
	}
}
