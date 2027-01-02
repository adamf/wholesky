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

// An aircraft that the night left at a crew base is ferried by the
// reserve pilots of that base, as before. The line of N1 is UA1 BOS-ORD
// 0700-0900 and UA2 ORD-BOS 1000-1200, and day 1 leaves N1 at ORD, the
// crew base. At 0000 of day 2 UA1 has no aircraft at BOS, and the desk's
// night asks for a ferry of N1 to BOS. The reserve pilots of ORD were on
// call on day 1 from 0500 to 1900, and a pilot has 10 hours of rest before
// a duty: they report at 0500 at the earliest, 1 hour before the ferry.
// The ferry leaves at 0600, flies 120 minutes, and is in at 0800. UA1 has
// N1 after a turn of 30 minutes and leaves BOS at 0830, 90 minutes late.
// It is at ORD at 1030, and UA2 leaves at 1100, 60 minutes late. The
// pilots of the ferry begin at ORD, and the ferry leaves ORD: the day
// breaks no law.
//
// With operations held by hand the desk's night does nothing. UA1 has no
// aircraft. The crew of the duty of UA1 and UA2 is of ORD, and N1 is at
// ORD: the crew reports there, at its base, and flies UA2 on time. The
// picture has each of its 5 members at ORD at the start, where the first
// leg that they fly leaves, and the day breaks no law. Until 1 January
// 2027 the picture had them at BOS, where the duty begins: "is at BOS (the
// duty began there), and UA2 ORD-BOS leaves ORD at 1000".
func TestAnAircraftThatTheNightLeftAtACrewBaseHasItsPilotsThere(t *testing.T) {
	s := nightWorldFrom("BOS", "ORD", false)
	nightLeavesN1(t, s, "ORD")
	one, two := s.Manifest.Flights[0], s.Manifest.Flights[1]
	fes := s.fate.Ferries("UA")
	if len(fes) != 1 || fes[0].From != "ORD" || fes[0].To != "BOS" || fes[0].Out != 6*60 || fes[0].In != 8*60 || !fes[0].Reserve || fes[0].Ride != nil {
		t.Fatalf("the desk's ferry: %+v\nwant ORD to BOS with the reserve pilots of ORD: off 0600, in 0800", fes)
	}
	if a, b := s.fate.Of(one), s.fate.Of(two); a.Cancelled || a.DepDelay != 90 || b.Cancelled || b.DepDelay != 60 {
		t.Errorf("UA1 %+v and UA2 %+v after the ferry\nwant 90 and 60 minutes late", a, b)
	}
	pic := s.lawsPictureAt("UA", 0)
	pilots := 0
	for _, mem := range pic.Members {
		if len(mem.Tasks) == 1 && mem.Tasks[0].Leg == "UA"+fes[0].Number {
			pilots++
			if mem.Start != "ORD" || mem.Base != "ORD" {
				t.Errorf("a pilot of the ferry: %+v", mem)
			}
		}
	}
	if got := laws.Check(pic); pilots != 2 || len(got) != 0 {
		t.Errorf("%d pilots have the ferry, and day 2 breaks %v", pilots, got)
	}

	s = nightWorldFrom("BOS", "ORD", false)
	byHand(t, s)
	nightLeavesN1(t, s, "ORD")
	if fes := s.fate.Ferries("UA"); len(fes) != 0 {
		t.Fatalf("with operations held by hand the night made the ferries %+v", fes)
	}
	if a, b := s.fate.Of(one), s.fate.Of(two); a.Reason != "no aircraft: N1 is at ORD" || b.Cancelled || b.DepDelay != 0 || b.Reserve {
		t.Errorf("UA1 %+v and UA2 %+v\nwant UA1 with no aircraft, and UA2 on time with its own crew", a, b)
	}
	pic = s.lawsPictureAt("UA", 0)
	crew := 0
	for _, mem := range pic.Members {
		if len(mem.Tasks) > 0 {
			crew++
			if mem.Start != "ORD" || mem.Base != "ORD" {
				t.Errorf("a member of the duty: %+v\nwant the member at ORD at the start", mem)
			}
		}
	}
	if got := laws.Check(pic); crew != 5 || len(got) != 0 {
		t.Errorf("%d members have a leg, and day 2 breaks %v\nwant 5 members and no breach", crew, got)
	}
}
