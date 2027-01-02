package sim

import (
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// nightWorld is a carrier of 2 aircraft, with its roster. ORD is the hub
// and the only crew base: BOS has 2 of the 4 departures, and a second base
// needs 8.
//
//	N1 320: UA1 ORD-BOS 0700-0900, UA2 BOS-ORD 1000-1200
//	N2 E75: UA3 ORD-BOS 0800-1000, UA4 BOS-ORD 1100-1300
//
// N2 is of another type than N1: the desk has no aircraft to swap with N1.
// rides says the world has the line of N2. Without it no flight of the
// carrier goes from the crew base to BOS on an aircraft that is there.
func nightWorld(rides bool) *Sim { return nightWorldFrom("ORD", "BOS", rides) }

// nightWorldFrom is nightWorld with the line of N1 from an airport to
// another and back. The line of N2, when the world has it, is from ORD to
// BOS and back.
func nightWorldFrom(from, to string, rides bool) *Sim {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		{Carrier: "UA", Number: "0001", From: from, To: to, DepMin: 7 * 60, ArrMin: 9 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
		{Carrier: "UA", Number: "0002", From: to, To: from, DepMin: 10 * 60, ArrMin: 12 * 60, Tail: "N1", Seats: 150, Equipment: "320", KM: 1390},
	}}
	if rides {
		m.Flights = append(m.Flights,
			world.Flight{Carrier: "UA", Number: "0003", From: "ORD", To: "BOS", DepMin: 8 * 60, ArrMin: 10 * 60, Tail: "N2", Seats: 76, Equipment: "E75", KM: 1390},
			world.Flight{Carrier: "UA", Number: "0004", From: "BOS", To: "ORD", DepMin: 11 * 60, ArrMin: 13 * 60, Tail: "N2", Seats: 76, Equipment: "E75", KM: 1390})
	}
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, Workforce: wf,
		fate:    dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: wf}),
		Flights: map[string][]world.Flight{"UA": m.Flights}, Airline: airline.New(20 * time.Second), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	// As a booted world has it: the roster asks the plan how each duty
	// was flown when the day ends.
	s.watchRosters()
	return s
}

// nightLeavesN1AtBOS flies day 1 of the night world to 0930, has operations
// cancel UA2, and turns the midnight. N1 flew UA1 and is at BOS, which is
// no crew base, when the day ends: day 2 begins with N1 at BOS.
func nightLeavesN1AtBOS(t *testing.T, s *Sim) { nightLeavesN1(t, s, "BOS") }

// nightLeavesN1 is nightLeavesN1AtBOS for a world whose UA1 lands at an
// airport: N1 is there when day 1 ends.
func nightLeavesN1(t *testing.T, s *Sim, at string) {
	t.Helper()
	one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
	s.clock.Sync(time.Now(), 9*60+30, 0)
	s.fate.Depart(one, 7*60)
	s.fate.Update(two, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s.replan(two)
	if left := s.fate.Left(); !reflect.DeepEqual(left, map[string]string{"UA/N1": at}) {
		t.Fatalf("day 1 leaves %v, want N1 at %s", left, at)
	}
	s.clock.Sync(time.Now(), 0, 0)
	s.newDay()
	if got := s.fate.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": at}) {
		t.Fatalf("day 2 begins with %v, want N1 at %s", got, at)
	}
	// The new day drew a delay of its own for each flight. The figures of
	// the tests are of a day with none: each flight goes back to its time
	// of the schedule, and the lines are worked again with the desk's
	// ferry in them.
	for _, f := range s.Manifest.Flights {
		s.fate.Update(f, func(pf *dayplan.Flight) {
			pf.DepDelay, pf.ArrDelay, pf.Own, pf.Recover = 0, 0, 0, 0
		})
	}
	for _, tail := range []string{"N1", "N2"} {
		s.fate.Replan(s.Manifest, "UA", tail, 0)
	}
}

// byHand has a seat hold the operations of UA by hand: the desk's night
// does nothing for the carrier.
func byHand(t *testing.T, s *Sim) {
	t.Helper()
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
}

// crewPlace is the breaches of L4 in the picture of UA's day at a minute.
func crewPlace(s *Sim, now int) []string {
	var out []string
	for _, v := range laws.Check(s.lawsPictureAt("UA", now)) {
		if v.Law == laws.CrewPlace {
			out = append(out, v.Text)
		}
	}
	return out
}

// The pilots of a ferry come to the aircraft on a leg. 2 live worlds of 1
// January 2027 showed, after their first midnight, 6 breaches of L4:
// "captain A5-CA-00256 is at LYS (the duty began there), and A59071 leaves
// LRH at 0600". An aircraft had stood the night at a station that is no
// crew base, and the plan had pilots of the crew base at it at 0600 with
// no leg that carried them.
//
// Day 1 leaves N1 at BOS. At 0000 of day 2 UA1, ORD to BOS at 0700, has no
// aircraft, and the desk's night asks for a ferry of N1 to ORD. No crew is
// with N1, and BOS has no reserve. The pilots are reserves of ORD. UA3
// leaves ORD at 0800 and is at BOS at 1000: they report at 0700 and ride
// it. The ferry leaves 30 minutes after the ride lands, at 1030, flies the
// 120 minutes of the shortest block from BOS to ORD, and is in at 1230.
// UA1 has N1 after a turn of 30 minutes: it leaves at 1300, 360 minutes
// late, and is at BOS at 1500. UA2 leaves at 1530, 330 minutes late.
// Before the ferry 2 flights were cancelled: UA1 had no aircraft, and UA2
// had no crew at BOS.
//
// In the picture each of the 2 pilots begins at ORD and has 2 tasks: the
// ride on UA3, and the ferry. The day breaks no law.
func TestThePilotsOfANightFerryRideALegToTheAircraft(t *testing.T) {
	s := nightWorld(true)
	nightLeavesN1AtBOS(t, s)
	one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
	fes := s.fate.Ferries("UA")
	if len(fes) != 1 {
		t.Fatalf("the desk's night made %d ferries, want 1: %+v\nthe tape: %+v", len(fes), fes, s.Airline.Tape("UA"))
	}
	fe := fes[0]
	if got := crewPlace(s, 0); len(got) != 0 {
		t.Errorf("day 2 breaks L4: %q", got)
	}
	if fe.From != "BOS" || fe.To != "ORD" || fe.Ride == nil || fe.Ride.Number != "0003" || fe.Base != "ORD" || fe.Out != 10*60+30 || fe.In != 12*60+30 || !fe.Reserve {
		t.Errorf("the ferry: %+v\nwant BOS to ORD with pilots of ORD who ride UA3: off 1030, in 1230", fe)
	}
	if a, b := s.fate.Of(one), s.fate.Of(two); a.Cancelled || a.DepDelay != 360 || a.ArrDelay != 360 || b.Cancelled || b.DepDelay != 330 {
		t.Errorf("UA1 %+v and UA2 %+v\nwant UA1 360 minutes late and UA2 330", a, b)
	}
	said := false
	for _, e := range s.Airline.Tape("UA") {
		said = said || (e.Kind == "action" && strings.Contains(e.Text, "the desk recovered the line of UA1 ORD-BOS: ferry N1 BOS-ORD with a crew from ORD. 0 flights cancelled where 2 were"))
	}
	if !said {
		t.Errorf("the tape of day 2: %+v", s.Airline.Tape("UA"))
	}
	pilots := 0
	for _, mem := range s.lawsPictureAt("UA", 0).Members {
		if len(mem.Tasks) == 0 || mem.Tasks[len(mem.Tasks)-1].Leg != "UA"+fe.Number {
			continue
		}
		pilots++
		if mem.Start != "ORD" || mem.Base != "ORD" || len(mem.Tasks) != 2 || mem.Tasks[0] != (laws.Task{Leg: "UA3 ORD-BOS", Ride: true}) {
			t.Errorf("a pilot of the ferry: %+v\nwant a member of ORD who rides UA3 and then flies the ferry", mem)
		}
	}
	if pilots != 2 {
		t.Errorf("%d members have the ferry, want a captain and a first officer", pilots)
	}
	if got := laws.Check(s.lawsPictureAt("UA", 0)); len(got) != 0 {
		t.Errorf("day 2 breaks %v", got)
	}
}

// With no flight to the aircraft the ferry of the night has no crew. The
// world has the line of N1 and no other: the 1 flight from the crew base
// to BOS is UA1, which has no aircraft. The desk's night tries the ferry,
// and the crew member's machine refuses it: the reserve crew is at ORD.
// The desk pulls no lever, N1 stays at BOS, and the tape has the refusal.
//
// The crew of the duty of UA1 and UA2 is at ORD too, where the duty
// begins, and UA2 leaves BOS at 1000: it has an aircraft and no crew, and
// is cancelled for crew. Until 1 January 2027 that crew reported at BOS,
// where the night had left N1, with no leg that carried it, and the day
// broke L4 with the 5 members of the duty.
func TestANightFerryWithNoRideDoesNotFly(t *testing.T) {
	s := nightWorld(false)
	nightLeavesN1AtBOS(t, s)
	one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
	if fes := s.fate.Ferries("UA"); len(fes) != 0 {
		t.Errorf("the desk's night made the ferries %+v, want none", fes)
	}
	if a, b := s.fate.Of(one), s.fate.Of(two); a.Reason != "no aircraft: N1 is at BOS" || b.Reason != "crew: the crew is at ORD" {
		t.Errorf("UA1 %+v and UA2 %+v\nwant UA1 with no aircraft: N1 is at BOS, and UA2 with no crew: the crew is at ORD", a, b)
	}
	if tl, _ := s.tailNow("UA", "N1", 0); tl.At != "BOS" {
		t.Errorf("N1 is at %s, want BOS", tl.At)
	}
	const want = "the desk found no way to give UA1 ORD-BOS an aircraft: the legs stay cancelled. The ferry of N1 from BOS to ORD does not fly: no crew is with N1 at BOS: the reserve crew is at ORD, and N1 is at BOS: a crew comes to an aircraft only on a leg that flies there"
	said := false
	for _, e := range s.Airline.Tape("UA") {
		said = said || (e.Kind == "action" && e.Text == want)
	}
	if !said {
		t.Errorf("the tape of day 2: %+v\nwant the action: %s", s.Airline.Tape("UA"), want)
	}
	if got := laws.Check(s.lawsPictureAt("UA", 0)); len(got) != 0 {
		t.Errorf("day 2 breaks %v", got)
	}
}

// A crew is where its day before ended, as it was flown. The line of N1
// is UA1 BOS-ORD 0700-0900 and UA2 ORD-BOS 1000-1200. On day 1 UA1 flies,
// and operations cancel UA2: the last leg that flew landed at ORD, so N1
// is at ORD and the 5 members of the duty are at ORD, their base.
//
// On day 2 the duty of UA1 and UA2 begins at BOS. BOS is no crew base, and
// the night left no member there. The roster is asked at ORD, where the
// night left N1, for the duty from UA2: the pool of ORD gives its 5
// members. UA1 has no aircraft. UA2 leaves ORD at 1000, on time, with its
// own crew. The picture has each of the 5 at ORD at the start, and the
// day breaks no law.
//
// The desk's night makes no ferry. A ferry of N1 to BOS brings the
// aircraft to a station where no crew is: UA1 then has no crew, and UA2
// no aircraft. With operations held by hand the day is the same.
//
// Until 1 January 2027 the roster had the end of a duty as the plan had
// last described it: UA2 was in that description, and the crew was at BOS
// with the aircraft at ORD. Before that the plan had a crew wherever its
// duty began: the desk ferried N1 to BOS with the reserve pilots of ORD,
// and UA1 left BOS 90 minutes late with a crew that no leg had brought.
//
// Nobody rides: the crew of UA2 is at BOS in the evening, for the duty of
// day 3.
func TestAnAircraftThatTheNightLeftAtACrewBaseHasItsPilotsThere(t *testing.T) {
	for _, hand := range []bool{false, true} {
		s := nightWorldFrom("BOS", "ORD", false)
		if hand {
			byHand(t, s)
		}
		one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
		was := map[string]bool{}
		for _, tag := range s.Workforce.CrewOf("UA", "N1", 1) {
			if f := strings.Fields(tag); len(f) > 1 {
				was[f[1]] = true
			}
		}
		nightLeavesN1(t, s, "ORD")
		if len(was) != 5 {
			t.Fatalf("by hand %v: the crew of day 1 is %v, want 5 members", hand, was)
		}
		for id := range was {
			if at := s.Workforce.Place("UA", id); at != "ORD" {
				t.Errorf("by hand %v: %s is at %q after day 1, want ORD: UA2 did not fly", hand, id, at)
			}
		}
		if fes := s.fate.Ferries("UA"); len(fes) != 0 {
			t.Fatalf("by hand %v: the night made the ferries %+v, want none", hand, fes)
		}
		if a, b := s.fate.Of(one), s.fate.Of(two); a.Reason != "no aircraft: N1 is at ORD" || b.Cancelled || b.DepDelay != 0 || b.Reserve {
			t.Errorf("by hand %v: UA1 %+v and UA2 %+v\nwant UA1 with no aircraft, and UA2 on time with its own crew", hand, a, b)
		}
		pic := s.lawsPictureAt("UA", 0)
		crew, riders := 0, 0
		for _, mem := range pic.Members {
			switch {
			case len(mem.Tasks) == 0:
			case mem.Tasks[0].Ride:
				riders++
				if mem.Start != "ORD" || len(mem.Tasks) != 1 || mem.Tasks[0].Leg != "UA2 ORD-BOS" {
					t.Errorf("by hand %v: a member who rides: %+v\nwant a ride on UA2 from ORD", hand, mem)
				}
			default:
				crew++
				if mem.Start != "ORD" || mem.Base != "ORD" || !mem.Night || len(mem.Tasks) != 1 || mem.Tasks[0].Leg != "UA2 ORD-BOS" {
					t.Errorf("by hand %v: a member of the duty: %+v\nwant the member at ORD at the start, on UA2", hand, mem)
				}
			}
		}
		if got := laws.Check(pic); crew != 5 || riders != 0 || len(got) != 0 {
			t.Errorf("by hand %v: %d members fly a leg and %d ride, and day 2 breaks %v\nwant 5, 0 and no breach", hand, crew, riders, got)
		}
	}
}
