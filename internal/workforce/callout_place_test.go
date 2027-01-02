package workforce

import (
	"fmt"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
)

// clock4 is a minute of the day as a time of 4 digits.
func clock4(min int) string { return fmt.Sprintf("%02d%02d", min/60, min%60) }

// A member stays on a duty at a callout only when the member is at the
// station of the leg. The world is the world of the 2 crews that change
// aircraft at Chicago, with 180 seats: 2 pilots and 4 flight attendants.
// The night left a captain, a first officer and 3 flight attendants of
// Chicago at Boston, and a whole crew at New York. Boston is no crew base,
// and no flight brings a fourth flight attendant: the duty of UA11 from
// Boston has a position open, and UA11 does not fly. The 5 members are at
// Boston.
//
// The second leg of that duty is UA22 from Chicago at 1145, with the
// other aircraft. The crew that came in on that aircraft cannot keep it
// (tired). Chicago is a crew base, and the plan asks it for a crew: 6
// members of Chicago take UA22, which leaves 90 minutes later, at 1315.
// None of the 5 is on it, and the day after each of the 5 is at Boston.
//
// Until 1 January 2027 the roster kept the 5 on the duty and gave the
// open position to 1 reserve: the law of a crew member's place had "flight
// attendant AF-FA-00521 is at NUE (the day before ended there), and AF29
// CDG-CLY leaves CDG at 0321+1" at a release gate.
func TestAMemberStaysAtACalloutOnlyAtTheStationOfTheLeg(t *testing.T) {
	m := longWorld()
	w, r := placed(m)
	boston := left(t, r, "ORD", "BOS", 1, 12*60, 3)
	left(t, r, "ORD", "LGA", 1, 12*60, 4)
	p := calm(m, w)
	if a := p.Of(m.Flights[0]); !a.ForCrew() {
		t.Fatalf("UA11 from Boston with a position open and no flight in: %+v", a)
	}
	tired(t, r, "UA/N2/1")
	p.Replan(m, "UA", "N2", -1)
	two := m.Flights[3]
	a := p.Of(two)
	if a.Cancelled || !a.Reserve || a.DepDelay != 90 {
		t.Fatalf("UA22 from Chicago: %+v\nwant a crew of Chicago, 90 minutes late", a)
	}
	away := map[string]bool{}
	for _, id := range boston {
		away[id] = true
	}
	var last Stage
	for _, dc := range w.DutyCrews("UA") {
		if dc.ID == "UA/N1/1" {
			last = dc.Stages[len(dc.Stages)-1]
		}
	}
	if len(last.Members) != 6 {
		t.Errorf("UA22 has %d members, want 2 pilots and 4 flight attendants", len(last.Members))
	}
	for _, sm := range last.Members {
		if away[sm.ID] || sm.At != "ORD" {
			t.Errorf("%s %s is at %s (the day before ended there), and UA22 ORD-SEA leaves ORD at %s", sm.Group, sm.ID, sm.At, clock4(two.DepMin+a.DepDelay))
		}
	}
	// The 5 came off the duty where they are. No leg carried them, and the
	// turn of the day has them at Boston, on the second day of a pairing.
	w.NextDay()
	for _, id := range boston {
		if mm := &r.Members[r.byID[id]]; mm.at != "BOS" || mm.out != 2 {
			t.Errorf("%s is at %q on day %d of a pairing after a day with no leg, want BOS and 2", id, mm.at, mm.out)
		}
	}
}

// A crew that is relieved while it is at another airport stays where it
// is. The aircraft of this world have 50 seats: 2 pilots and 1 flight
// attendant, which the reserves of Chicago can give. The plan says that
// the crew of the duty is at Denver when it asks Chicago for a whole crew:
// a leg that did not fly left it there. The 3 reserves take the duty, and
// the 3 members come off it at Denver. The day after each of them is at
// Denver. Until 1 January 2027 the roster had them where the reserves took
// the duty over: at Chicago, with no leg that carried them.
func TestACrewThatIsRelievedAtAnotherAirportStaysThere(t *testing.T) {
	m := sickWorld()
	for i := range m.Flights {
		m.Flights[i].Seats = 50
	}
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, NoDefects: true, Staff: w})
	ds := r.duties["UA/N1/1"]
	if ds == nil || len(ds.crew) != 3 {
		t.Fatalf("duty 1 of N1: %+v", ds)
	}
	was := append([]int32(nil), ds.crew...)
	d := ds.sched
	d.Relief, d.Whole, d.CrewAt = 1, true, "DEN"
	if !w.Reserve(d, "ORD") {
		t.Fatalf("no reserves of ORD took the duty: %s", w.WhyNoRelief(d))
	}
	if len(ds.reliefs) != 1 || ds.reliefs[0].at != "DEN" || len(ds.reliefs[0].out) != 3 {
		t.Fatalf("the callout: %+v, want the 3 members off the duty at DEN", ds.reliefs)
	}
	w.NextDay()
	for _, i := range was {
		if mm := &r.Members[i]; mm.at != "DEN" {
			t.Errorf("%s %s is at %q the day after, want DEN: the member came off the duty there", mm.Group, mm.ID, mm.at)
		}
	}
}

// A leg with a reserve for a part of its crew waits for the members who
// stay. The minutes are those of a release gate of 1 January 2027, which
// had TO188 leave at 1703, 37 minutes after 5 flight attendants came in on
// another aircraft at 1626.
//
// UA11 lands at Chicago at 1626, 86 minutes late. Its crew takes UA22 on
// the other aircraft, and needs 40 minutes to it: the crew is there at
// 1706. UA22 is scheduled at 1640, and waits 26 minutes. The captain of
// the crew called in sick at 1533: a reserve is at the aircraft 90 minutes
// later, at 1703. The first officer and the 4 flight attendants stay on
// the duty. UA22 leaves at the later of the 2 minutes, 1706, and not at
// 1703.
func TestALegWithAReserveForAPartOfItsCrewWaitsForTheMembersWhoStay(t *testing.T) {
	m := longWorld()
	m.Flights[0].DepMin, m.Flights[0].ArrMin = 13*60, 15*60
	m.Flights[1].DepMin, m.Flights[1].ArrMin = 18*60, 20*60
	m.Flights[2].DepMin, m.Flights[2].ArrMin = 13*60+55, 15*60+55
	m.Flights[3].DepMin, m.Flights[3].ArrMin = 16*60+40, 22*60+40
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, NoAirports: true, Staff: w})
	tired(t, r, "UA/N2/1")
	p.Update(m.Flights[0], func(pf *dayplan.Flight) { pf.Own = 86 })
	p.Replan(m, "UA", "N1", -1)
	one, two := m.Flights[0], m.Flights[3]
	in := one.ArrMin + p.Of(one).ArrDelay
	if a := p.Of(two); in != 16*60+26 || a.Cancelled || a.Reserve || a.LateCrew != 26 || a.DepDelay != 26 {
		t.Fatalf("UA11 is in at %s, and UA22 before the call is %+v\nwant in at 1626 and a wait of 26 minutes for the crew", clock4(in), a)
	}
	stays := ""
	for _, i := range r.duties["UA/N1/1"].crew {
		switch mm := &r.Members[i]; mm.Group {
		case Captain:
			mm.sick, mm.short, mm.sickAt = true, true, day.Add((15*60+33)*time.Minute)
		case FirstOfficer:
			stays = string(mm.Group) + " " + mm.ID
		}
	}
	p.Replan(m, "UA", "N2", 15*60+35)
	a := p.Of(two)
	if out := two.DepMin + a.DepDelay; a.Cancelled || !a.Reserve || out < in+dayplan.CrewConnect {
		t.Fatalf("UA22 ORD-SEA leaves at %s, %d minutes after %s came in on UA11 BOS-ORD at %s: the connection is %d minutes\n%+v", clock4(out), out-in, stays, clock4(in), dayplan.CrewConnect, a)
	}
	// The callout is 23 of the 26 minutes, and the late crew is the cause
	// of the 3 after it: each minute of the delay has a cause.
	if a.DepDelay != 26 || a.LateCrew != 3 {
		t.Errorf("UA22 leaves %d minutes late, %d of them for the late crew, want 26 and 3: at 1706, the later of the callout (1703) and the crew (1706)", a.DepDelay, a.LateCrew)
	}
	ds := r.duties["UA/N1/1"]
	captains, came := 0, 0
	for _, i := range ds.crew {
		if mm := &r.Members[i]; mm.Group == Captain {
			captains++
			if mm.Reserve && mm.called && !mm.sick {
				came++
			}
		}
	}
	if len(ds.crew) != 6 || captains != 1 || came != 1 {
		t.Errorf("the duty has %d members with %d captains, %d of them a reserve who came: want 6, 1 and 1", len(ds.crew), captains, came)
	}
}

// The ferry of an aircraft whose pilots ride a flight to it leaves after
// that flight has landed, also when the flight becomes late after the
// ferry was asked for. N000UA stood for the night at Los Angeles, which is
// no crew base. Reserve pilots of Chicago ride the 1155 of N001UA, which
// lands at 1625: the ferry is off at 1655, 30 minutes later. Then the 1155
// gets 60 minutes and lands at 1725. The line of the ferry's aircraft is
// worked again: the ferry is off at 1755 and in at 2155.
//
// Until 1 January 2027 the ferry kept 1655, and its 2 pilots were on the
// flight until 1725. On a calm day of the default world the law of a crew
// member's place had "DL9455 leaves at 1706, and captain DL-CA-03196 is on
// DL2095 NRT-BKK until 1806".
func TestAFerryWaitsForTheFlightThatItsPilotsRideWhenItIsLate(t *testing.T) {
	m := outstationWorld()
	w := New(m, day, nil)
	r := w.Roster("UA")
	well(r)
	for i := range r.Members {
		if r.Members[i].Reserve {
			r.Members[i].hist = history{}
		}
	}
	p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N000UA": "LAX"}})
	first, ride := m.Flights[0], m.Flights[6]
	if ride.From != "ORD" || ride.To != "LAX" || ride.Tail != "N001UA" || ride.ArrMin != 16*60+25 {
		t.Fatalf("the flight that the pilots ride: %+v", ride)
	}
	fe, _ := p.AddFerry(m, dayplan.Ferry{Carrier: "UA", Aircraft: "N000UA", From: "LAX", To: "ORD", Dep: dayplan.FerryNotice, Block: 240, Before: dayplan.Key(first), Base: "ORD", Ride: &ride}, 0)
	if fe.Failed != "" || fe.Out != 16*60+55 || fe.In != 20*60+55 {
		t.Fatalf("the ferry: %+v\nwant off 1655, in 2055", fe)
	}
	p.Update(ride, func(pf *dayplan.Flight) { pf.Own = 60 })
	p.Replan(m, "UA", "N001UA", 0)
	lands := ride.ArrMin + p.Of(ride).ArrDelay
	var now dayplan.Ferry
	for _, f := range p.Ferries("UA") {
		if f.Aircraft == "N000UA" {
			now = f
		}
	}
	// The line is worked again 1 time: the ferry then has the minute of
	// the flight, and the plan gives up on no line.
	if n := p.FollowDrops(); n != 0 {
		t.Errorf("the plan gave up on %d lines, want 0", n)
	}
	if lands != 17*60+25 || now.Failed != "" || now.Out != 17*60+55 || now.In != 21*60+55 {
		t.Errorf("UA%s leaves at %s, and its pilots are on UA%s ORD-LAX until %s\nthe ferry: %+v, want off 1755 and in 2155", now.Number, clock4(now.Out), ride.Number, clock4(lands), now)
	}
}
