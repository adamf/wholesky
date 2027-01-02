package workforce

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// pairWorld is UA, with its hub at Chicago, and 2 aircraft of 150 seats:
// N1 flies Boston to Chicago from 0800 to 1000, and N3 flies Chicago to
// Boston and lands 15 minutes before the release. With second, N2 flies
// Chicago to Boston from 1200 to 1400 and back from 1500 to 1700. Boston
// is no crew base: 1 line begins its day there and 1 ends it.
func pairWorld(release int, second bool) *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	add := func(n, tail, from, to string, dep, arr int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Equipment: "320", Tail: tail, KM: 1391})
	}
	add("0001", "N1", "BOS", "ORD", 480, 600)
	add("0002", "N3", "ORD", "BOS", release-135, release-15)
	if second {
		add("0003", "N2", "ORD", "BOS", 720, 840)
		add("0004", "N2", "BOS", "ORD", 900, 1020)
	}
	return m
}

// fresh gives each member of a roster no past, no sick call and a line
// that works each day: the day then has the figures of the test only.
func fresh(r *Roster) {
	for i := range r.Members {
		m := &r.Members[i]
		m.hist, m.sick, m.short, m.line = history{}, false, false, pattern{on: 7}
	}
}

// ready has each member of a roster well, on a line that works each day.
// The members keep their past.
func ready(r *Roster) {
	for i := range r.Members {
		m := &r.Members[i]
		m.sick, m.short, m.line = false, false, pattern{on: 7}
	}
}

// homeRides is the rides of today that go to a member's base.
func homeRides(w *Workforce) []Ride {
	var out []Ride
	for _, rd := range w.Rides("UA") {
		if rd.Home {
			out = append(out, rd)
		}
	}
	return out
}

// crewIDs is the members of a duty, in the order of their numbers.
func crewIDs(r *Roster, duty string) []string {
	ds := r.duties[duty]
	if ds == nil {
		return nil
	}
	var out []string
	for _, i := range ds.crew {
		out = append(out, r.Members[i].ID)
	}
	sort.Strings(out)
	return out
}

func calm(m *world.Manifest, w *Workforce) *dayplan.Plan {
	return dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w})
}

// A crew begins a day where its day before ended. Day 1: a crew of Chicago
// flies Chicago to Boston, lands at 2045 and is released at 2100. Day 2:
// the duty from Boston to Chicago leaves at 0800 and reports at 0700, 10
// hours after the release. The same 5 members fly it (a captain, a first
// officer and 3 flight attendants for 150 seats), and the day after they
// are at Chicago, their base, with a pairing of 0 days.
func TestACrewFliesFromWhereItsDayBeforeEnded(t *testing.T) {
	m := pairWorld(21*60, false)
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	if got := fmt.Sprint(r.Bases); got != "[ORD]" {
		t.Fatalf("the bases of UA are %s, want [ORD]: Boston has 1 line that begins and 1 that ends", got)
	}
	if !w.FirstDay("UA") {
		t.Fatal("a new roster is not in its first day")
	}
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 1 cancels %d flights", p.Summary.Cancelled)
	}
	out := crewIDs(r, "UA/N3/1")
	if len(out) != 5 {
		t.Fatalf("the crew of Chicago to Boston is %v, want 5 members", out)
	}
	if n, _ := w.Night("UA"); n.RidesIn != 0 || n.NoRideIn != 0 {
		t.Fatalf("day 1 sends %d members to Boston and lacks %d: the crew that lands at 2045 has 10 hours before 0700", n.RidesIn, n.NoRideIn)
	}
	w.NextDay()
	ready(r)
	for _, id := range out {
		if at := w.Place("UA", id); at != "BOS" {
			t.Errorf("%s is at %q after day 1, want BOS", id, at)
		}
	}
	if w.FirstDay("UA") {
		t.Error("the roster is in its first day after a day")
	}
	// A saved day that starts again has the places.
	st := w.Snapshot(true)
	w2 := New(m, day, nil)
	r2 := w2.Roster("UA")
	if err := w2.Restore(st); err != nil {
		t.Fatal(err)
	}
	ready(r2)
	for _, id := range out {
		if at := w2.Place("UA", id); at != "BOS" {
			t.Errorf("%s is at %q in the world that started again, want BOS", id, at)
		}
	}
	for name, x := range map[string]*Workforce{"the world that ran": w, "the world that started again": w2} {
		rr := x.Roster("UA")
		// The history of the day before: a report at 1745 and a release at
		// 2100, which is 195 minutes of duty.
		i := rr.byID[out[0]]
		if rec := rr.Members[i].hist.days[0]; rec.report != 1065 || rec.length != 195 || rr.Members[i].out != 1 {
			t.Errorf("%s: %s has the day before as %+v and a pairing of %d days, want a report at 1065, 195 minutes, and 1 day", name, out[0], rec, rr.Members[i].out)
		}
		if p := calm(m, x); p.Summary.Cancelled != 0 {
			t.Fatalf("%s: day 2 cancels %d flights", name, p.Summary.Cancelled)
		}
		if back := crewIDs(rr, "UA/N1/1"); fmt.Sprint(back) != fmt.Sprint(out) {
			t.Errorf("%s: Boston to Chicago on day 2 has %v, want the crew that the night left there, %v", name, back, out)
		}
		if n, _ := x.Night("UA"); n.Away != 5 || n.Joined != 5 || n.RidesHome != 0 || n.Stay != 0 {
			t.Errorf("%s: the join of day 2 is %+v, want 5 away and 5 joined", name, n)
		}
	}
	w.NextDay()
	for _, id := range out {
		if i := r.byID[id]; r.Members[i].at != "ORD" || r.Members[i].out != 0 {
			t.Errorf("%s is at %q with a pairing of %d days after day 2, want ORD and 0", id, r.Members[i].at, r.Members[i].out)
		}
	}
}

// With a release at 2200 the crew has 9 hours before the report at 0700,
// and the rest of a night is 10. No member of it flies the duty, a pilot
// or a flight attendant. No flight of UA lands at Boston by 2045, which is
// the release by 2100 that the rest needs, so the duty has no crew on day
// 2: the leg does not fly,
// with the refusal of the crew member's machine. The crew stays at Boston
// for the duty of day 3, which it flies with 33 hours of rest.
func TestACrewWithNineHoursDoesNotFlyAndTheLegHasNoCrew(t *testing.T) {
	m := pairWorld(22*60, false)
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	calm(m, w)
	out := crewIDs(r, "UA/N3/1")
	if n, _ := w.Night("UA"); len(out) != 5 || n.RidesIn != 0 || n.NoRideIn != 5 {
		t.Fatalf("day 1: the crew is %v and the join is %+v, want 5 members, no ride in and 5 positions that no ride reaches", out, n)
	}
	w.NextDay()
	ready(r)
	// Each other member of the line at Chicago is sick: the pool has the
	// members of the crew at Boston only. They are not at Chicago, and the
	// pool does not give them a duty there.
	was := map[string]bool{}
	for _, id := range out {
		was[id] = true
	}
	for i := range r.Members {
		if mm := &r.Members[i]; !mm.Reserve && !was[mm.ID] {
			mm.sick = true
		}
	}
	p := calm(m, w)
	fate := p.Of(m.Flights[0])
	// The members are at Boston, and the reason says what they lack.
	if !fate.Cancelled || !strings.Contains(fate.Reason, "is at BOS and is over a limit of the member's record (rest of 9h0m0s before report, under the 10h0m0s of a night)") {
		t.Fatalf("Boston to Chicago on day 2 with a crew at Boston that has 9 hours: %+v", fate)
	}
	if n, _ := w.Night("UA"); n.Away != 5 || n.Joined != 0 || n.Stay != 5 || n.RidesHome != 0 {
		t.Errorf("the join of day 2 is %+v, want 5 away, none joined and 5 who stay", n)
	}
	for id, ds := range r.duties {
		for _, i := range ds.crew {
			if was[r.Members[i].ID] {
				t.Errorf("%s flies %s on day 2, and is at Boston with 9 hours of rest", r.Members[i].ID, id)
			}
		}
	}
	w.NextDay()
	ready(r)
	for _, id := range out {
		if i := r.byID[id]; r.Members[i].at != "BOS" || r.Members[i].out != 2 {
			t.Errorf("%s is at %q with a pairing of %d days after day 2, want BOS and 2", id, r.Members[i].at, r.Members[i].out)
		}
	}
	calm(m, w)
	if back := crewIDs(r, "UA/N1/1"); fmt.Sprint(back) != fmt.Sprint(out) {
		t.Errorf("Boston to Chicago on day 3 has %v, want %v", back, out)
	}
}

// With a second aircraft the roster sends a crew the day before. The
// flight of UA from Chicago at 1200 lands at Boston at 1400: a member is
// released at 1415, and has the 10 hours by 0015. The flight that lands at
// 2145 does not give them. 5 members of Chicago ride the 1200 on day 1,
// each with no seat bought, and fly Boston to Chicago on day 2.
func TestAStationWithNoCrewHasARideInTheDayBefore(t *testing.T) {
	m := pairWorld(22*60, true)
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 1 cancels %d flights", p.Summary.Cancelled)
	}
	rides := w.Rides("UA")
	if len(rides) != 5 {
		t.Fatalf("day 1 has %d rides, want 5", len(rides))
	}
	var riders []string
	groups := map[Group]int{}
	for _, rd := range rides {
		if rd.Home || rd.For != "UA/N1/1" || rd.From != "ORD" || rd.To != "BOS" || len(rd.Legs) != 1 || rd.Legs[0].Number != "0003" || rd.Bought != 0 || rd.Base != "ORD" {
			t.Errorf("the ride of %s is %+v, want the 1200 from Chicago to Boston for UA/N1/1", rd.Member, rd)
		}
		riders = append(riders, rd.Member)
		groups[rd.Group]++
	}
	if groups[Captain] != 1 || groups[FirstOfficer] != 1 || groups[FlightAttendant] != 3 {
		t.Errorf("the riders are %v", groups)
	}
	// A ride is paid as duty. The flight is 2 hours, and the minimum day
	// of the agreement is more: 5 hours 15 minutes for a pilot and 5 hours
	// for a flight attendant, each at the member's own rate. Each of the 5
	// sleeps out: 130 dollars of hotel at the level of the country.
	var pay int64
	for _, rd := range rides {
		mm := &r.Members[r.byID[rd.Member]]
		rules := r.Contracts[mm.Group.unit()].Rules(mm.Fleet, mm.Group == Captain, mm.Years)
		hours := 5.0
		if mm.Group != FlightAttendant {
			hours = 5.25
		}
		pay += int64(float64(rules.Rate) * hours)
	}
	before, _ := w.Costs("UA", 719)
	if c, _ := w.Costs("UA", 1440); c.Rides != 5 || c.SeatsBought != 0 || c.SeatFares != 0 || c.RidePay != pay || pay == 0 || before.RidePay != 0 || c.Hotels-before.Hotels < int64(5*hotelNight*countryLevel(r.Country)*100) {
		t.Errorf("the costs of day 1 have %d rides and %d seats bought for %d, %d cents of pay for the rides (%d before the 1200 leaves) and %d of hotels, want 5 rides, no seat, %d cents and 5 hotels or more", c.Rides, c.SeatsBought, c.SeatFares, c.RidePay, before.RidePay, c.Hotels, pay)
	}
	for id, ds := range r.duties {
		for _, i := range ds.crew {
			for _, rider := range riders {
				if r.Members[i].ID == rider {
					t.Errorf("%s rides to Boston on day 1 and flies %s", rider, id)
				}
			}
		}
	}
	w.NextDay()
	ready(r)
	// The record of the ride: a report at 1100, a release at 1415, which
	// is 195 minutes of duty, and no flight time.
	i := r.byID[riders[0]]
	if rec := r.Members[i].hist.days[0]; rec.report != 660 || rec.length != 195 || rec.flight != 0 || rec.kind != kindRide || r.Members[i].at != "BOS" || r.Members[i].out != 1 {
		t.Errorf("%s after the ride: %+v at %q with a pairing of %d days", riders[0], rec, r.Members[i].at, r.Members[i].out)
	}
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 2 cancels %d flights", p.Summary.Cancelled)
	}
	if back := crewIDs(r, "UA/N1/1"); fmt.Sprint(back) != fmt.Sprint(riders) {
		t.Errorf("Boston to Chicago on day 2 has %v, want the 5 who rode in, %v", back, riders)
	}
	// The crew that landed at 2145 on day 1 stays, and flies on day 3: day
	// 2 sends nobody.
	if n, _ := w.Night("UA"); n.Stay != 5 || n.RidesIn != 0 || n.NoRideIn != 0 {
		t.Errorf("the join of day 2 is %+v, want 5 who stay and no ride in", n)
	}
}

// nightWorld is UA with its hub at Chicago and aircraft of 150 seats.
// Denver is no base: 2 lines begin their day there (T1 to Chicago at 0900,
// T2 to Boston at 0800) and 1 ends it (T3 from Chicago, 1700 to 1900).
// Boston is a base: T5 and T6 begin and end their day there, by New York.
// T4 flies Boston to Phoenix. With home, T7 is an aircraft of 76 seats
// from Chicago to Boston, 1000 to 1200: a crew of the 150 seats cannot
// fly it, and can ride it. With other, a carrier ZZ flies Chicago to
// Boston from 1300 to 1500, 1,391 km.
func nightWorld(home, other bool) *world.Manifest {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "DEN"}, {IATA: "JFK"}, {IATA: "PHX"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}, {Designator: "ZZ", Hub: "JFK", Country: "United States"}},
	}
	n := 0
	add := func(carrier, tail, from, to string, dep, arr, seats int, eq string) {
		n++
		m.Flights = append(m.Flights, world.Flight{Carrier: carrier, Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: seats, Equipment: eq, Tail: tail, KM: 1391})
	}
	add("UA", "T1", "DEN", "ORD", 540, 660, 150, "320")
	add("UA", "T2", "DEN", "BOS", 480, 720, 150, "320")
	add("UA", "T3", "ORD", "DEN", 1020, 1140, 150, "320")
	add("UA", "T4", "BOS", "PHX", 960, 1200, 150, "320")
	for i, tail := range []string{"T5", "T6"} {
		add("UA", tail, "BOS", "JFK", 360+10*i, 420+10*i, 150, "320")
		add("UA", tail, "JFK", "BOS", 480+10*i, 540+10*i, 150, "320")
	}
	if home {
		add("UA", "T7", "ORD", "BOS", 600, 720, 76, "E75")
	}
	if other {
		add("ZZ", "Z1", "ORD", "BOS", 780, 900, 150, "320")
	}
	return m
}

// left puts a crew of a base at a station as a night left it: n flight
// attendants with a captain and a first officer, of the fleet of the 150
// seats, with a pairing of some days, released at a minute of the day
// before after a duty of 195 minutes. It gives the members' numbers.
func left(t *testing.T, r *Roster, base, at string, out uint8, released, attendants int) []string {
	t.Helper()
	var ids []string
	take := func(g Group, n int) {
		for _, i := range r.pools[poolKey{base, Narrowbody, g, false}] {
			m := &r.Members[i]
			if n == 0 {
				break
			}
			if m.at != m.Base {
				continue
			}
			m.at, m.out = at, out
			m.hist.days[0] = dayRec{report: uint16(released - 195), length: 195, flight: 120, kind: kindFlight}
			ids = append(ids, m.ID)
			n--
		}
		if n != 0 {
			t.Fatalf("the pool of %s lacks %d %ss", base, n, g)
		}
	}
	take(Captain, 1)
	take(FirstOfficer, 1)
	take(FlightAttendant, attendants)
	sort.Strings(ids)
	return ids
}

// placed is a roster of a world after its first day, with each member at
// the base and no past.
func placed(m *world.Manifest) (*Workforce, *Roster) {
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	for i := range r.Members {
		r.Members[i].at = r.Members[i].Base
	}
	r.placed = true
	return w, r
}

// A member away takes the duty that ends at the member's base. 2 crews
// are at Denver. P is of Chicago, and was released at 1915. Q is of
// Boston, and was released at 2015. The duty to Boston reports at 0700 and
// the duty to Chicago at 0800: each crew has its rest for each duty (P
// 11 hours 45 minutes and 12 hours 45 minutes, Q 10 hours 45 minutes and
// 11 hours 45 minutes). P, released first, is asked first, and takes the
// duty to Chicago, which reports second. Q takes the duty to Boston. With
// the order of the release alone, P has the first duty, to Boston.
func TestAMemberAwayTakesTheDutyThatEndsAtItsBase(t *testing.T) {
	m := nightWorld(false, false)
	w, r := placed(m)
	if got := fmt.Sprint(r.Bases); got != "[ORD BOS]" {
		t.Fatalf("the bases are %s, want [ORD BOS]: Denver has 2 lines that begin and 1 that ends", got)
	}
	p := left(t, r, "ORD", "DEN", 1, 19*60+15, 3)
	q := left(t, r, "BOS", "DEN", 1, 20*60+15, 3)
	if plan := calm(m, w); plan.Summary.Cancelled != 0 {
		t.Fatalf("the day cancels %d flights", plan.Summary.Cancelled)
	}
	if home, on := crewIDs(r, "UA/T1/1"), crewIDs(r, "UA/T2/1"); fmt.Sprint(home) != fmt.Sprint(p) || fmt.Sprint(on) != fmt.Sprint(q) {
		t.Errorf("Denver to Chicago has %v and Denver to Boston has %v, want the crew of Chicago %v and the crew of Boston %v", home, on, p, q)
	}
	// The join is the same in each run: 5 rosters, 1 answer.
	want := ""
	for k := 0; k < 5; k++ {
		w2, r2 := placed(m)
		left(t, r2, "ORD", "DEN", 1, 19*60+15, 3)
		left(t, r2, "BOS", "DEN", 1, 20*60+15, 3)
		left(t, r2, "BOS", "ORD", 3, 12*60, 3)
		w2.mu.Lock()
		n := w2.nightOf(r2)
		w2.mu.Unlock()
		var lines []string
		for id, list := range n.joined {
			lines = append(lines, fmt.Sprint(id, list))
		}
		for i, rd := range n.rides {
			lines = append(lines, fmt.Sprint(i, rd.To, len(rd.Legs)))
		}
		sort.Strings(lines)
		got := fmt.Sprint(lines, n.counts)
		if want == "" {
			want = got
		}
		if got != want {
			t.Fatalf("the join of run %d is %s, and of run 1 %s", k+1, got, want)
		}
	}
}

// A pairing has 4 days at most. A crew of Boston is at Chicago with 3 days
// of its pairing, released at 1200 the day before. The duty from Chicago
// goes to Denver. On day 4 the crew takes only a duty that ends at Boston,
// and there is none: it rides the first flight of UA to Boston, the 1000,
// with a report at 0900 and a release at 1215 (195 minutes of duty, no
// flight time). After the day it is at Boston with a pairing of 0 days.
func TestACrewOnItsFourthDayRidesHome(t *testing.T) {
	m := nightWorld(true, false)
	w, r := placed(m)
	crew := left(t, r, "BOS", "ORD", 3, 12*60, 3)
	calm(m, w)
	rides := homeRides(w)
	if len(rides) != 5 {
		t.Fatalf("%d rides home, want 5: %+v", len(rides), rides)
	}
	for _, rd := range rides {
		if !rd.Home || rd.From != "ORD" || rd.To != "BOS" || len(rd.Legs) != 1 || rd.Legs[0].Tail != "T7" || rd.Bought != 0 {
			t.Errorf("the ride of %s is %+v, want the 1000 of T7 to Boston", rd.Member, rd)
		}
	}
	// The next day at Denver, which is no base: the crew of Chicago that
	// flies there today takes the duty to Chicago, and the duty to Boston,
	// with a report at 0700, has nobody. 5 members of Chicago ride the
	// 1700 today, are released at 1915, and have 11 hours 45 minutes.
	in := 0
	for _, rd := range w.Rides("UA") {
		if !rd.Home {
			in++
			if rd.For != "UA/T2/1" || rd.Legs[0].Tail != "T3" || rd.To != "DEN" || rd.Base != "ORD" {
				t.Errorf("the ride in of %s is %+v, want the 1700 of T3 to Denver for UA/T2/1", rd.Member, rd)
			}
		}
	}
	if in != 5 {
		t.Errorf("%d members ride in, want 5", in)
	}
	for _, id := range crewIDs(r, "UA/T3/1") {
		for _, c := range crew {
			if id == c {
				t.Errorf("%s flies to Denver on day 4 of its pairing", id)
			}
		}
	}
	w.NextDay()
	for _, id := range crew {
		mm := &r.Members[r.byID[id]]
		if rec := mm.hist.days[0]; mm.at != "BOS" || mm.out != 0 || rec.report != 540 || rec.length != 195 || rec.flight != 0 || rec.kind != kindRide {
			t.Errorf("%s after the ride is at %q with %d days and the record %+v", id, mm.at, mm.out, rec)
		}
	}
	// On day 3 of its pairing the crew flies on: the duty to Denver takes
	// it, and the day after it is at Denver with 3 days.
	w, r = placed(m)
	crew = left(t, r, "BOS", "ORD", 2, 12*60, 3)
	calm(m, w)
	if got := crewIDs(r, "UA/T3/1"); fmt.Sprint(got) != fmt.Sprint(crew) || len(homeRides(w)) != 0 {
		t.Errorf("on day 3 of the pairing Chicago to Denver has %v and %d members ride home, want %v and 0", got, len(homeRides(w)), crew)
	}
	w.NextDay()
	if mm := &r.Members[r.byID[crew[0]]]; mm.at != "DEN" || mm.out != 3 {
		t.Errorf("%s is at %q with %d days, want DEN and 3", crew[0], mm.at, mm.out)
	}
	// A ride on a flight that did not fly moves nobody.
	w, r = placed(m)
	crew = left(t, r, "BOS", "ORD", 3, 12*60, 3)
	w.SetFlew(func(f world.Flight) (bool, int, int) { return f.Tail != "T7", f.DepMin, f.ArrMin })
	calm(m, w)
	w.NextDay()
	if mm := &r.Members[r.byID[crew[0]]]; mm.at != "ORD" || mm.out != 4 || mm.hist.days[0].kind != kindNone {
		t.Errorf("%s after a ride that did not fly is at %q with %d days and the record %+v, want ORD, 4 and no duty", crew[0], mm.at, mm.out, mm.hist.days[0])
	}
}

// A member with no way home is not held at the station. The world has no
// flight to Boston from Chicago, and none by Denver that connects: the
// crew on its fourth day flies the duty to Denver.
//
// With a flight of another carrier, ZZ from 1300 to 1500, the crew rides
// it, and UA buys 5 seats: 5,000 cents and 8 cents for each of the 1,391
// km, which is 16,128 cents a seat and 80,640 for the 5.
func TestAMemberWithNoWayHomeIsTakenAndASeatOnAnotherCarrierIsBought(t *testing.T) {
	m := nightWorld(false, false)
	w, r := placed(m)
	crew := left(t, r, "BOS", "ORD", 3, 12*60, 3)
	calm(m, w)
	if got := crewIDs(r, "UA/T3/1"); fmt.Sprint(got) != fmt.Sprint(crew) || len(homeRides(w)) != 0 {
		t.Errorf("with no way home Chicago to Denver has %v and %d members ride home, want %v and 0", got, len(homeRides(w)), crew)
	}
	// The join has the 5 on the duty: the roster knows in the morning
	// that they are at Denver in the evening.
	if n, _ := w.Night("UA"); n.Joined != 5 || n.Second != 0 || n.Away != 5 {
		t.Errorf("the join with no way home is %+v, want 5 away, 5 joined and none left with no duty", n)
	}
	m = nightWorld(false, true)
	w, r = placed(m)
	left(t, r, "BOS", "ORD", 3, 12*60, 3)
	calm(m, w)
	rides := homeRides(w)
	if len(rides) != 5 {
		t.Fatalf("%d rides home, want 5", len(rides))
	}
	for _, rd := range rides {
		if !rd.Home || len(rd.Legs) != 1 || rd.Legs[0].Carrier != "ZZ" || rd.Bought != 1 || rd.Fare != 16128 {
			t.Errorf("the ride of %s is %+v, want 1 seat on ZZ for 16,128 cents", rd.Member, rd)
		}
	}
	n, _ := w.Night("UA")
	c, _ := w.Costs("UA", 1440)
	if n.SeatsBought != 5 || n.SeatFares != 80640 || c.Rides != n.RidesHome+n.RidesIn || n.RidesHome != 5 || c.SeatsBought != 5 || c.SeatFares != 80640 {
		t.Errorf("the join has %d rides home and %d seats for %d, and the costs %d rides, %d seats for %d, want 5 rides home and 5 seats for 80,640", n.RidesHome, n.SeatsBought, n.SeatFares, c.Rides, c.SeatsBought, c.SeatFares)
	}
}

// A duty takes the members of its fleet. At Denver are a captain, a first
// officer and 2 flight attendants of Chicago for the 150 seats, and a
// flight attendant of the 76 seats, who was released first. The duty to
// Chicago needs 3 flight attendants. The flight attendant of the other
// fleet does not fly it. Denver is no base, so nobody else is there: the
// leg has no crew, with the refusal of the crew member's machine.
func TestADutyTakesTheMembersOfItsFleetAtItsStation(t *testing.T) {
	m := nightWorld(true, false)
	w, r := placed(m)
	left(t, r, "ORD", "DEN", 1, 19*60+15, 2)
	var other string
	for _, i := range r.pools[poolKey{"ORD", Regional, FlightAttendant, false}] {
		mm := &r.Members[i]
		mm.at, mm.out = "DEN", 1
		mm.hist.days[0] = dayRec{report: 300, length: 195, flight: 120, kind: kindFlight}
		other = mm.ID
		break
	}
	if other == "" {
		t.Fatal("the roster has no flight attendant of the 76 seats at Chicago")
	}
	p := calm(m, w)
	fate := p.Of(m.Flights[0])
	if !fate.Cancelled || !strings.Contains(fate.Reason, "flight attendant") || !strings.Contains(fate.Reason, "is at DEN: a crew comes to an aircraft only on a leg that flies there") {
		t.Fatalf("Denver to Chicago with 2 of 3 flight attendants: %+v", fate)
	}
	for id, ds := range r.duties {
		for _, i := range ds.crew {
			if r.Members[i].ID == other {
				t.Errorf("%s, of the 76 seats, flies %s", other, id)
			}
		}
	}
}

// A station is a crew base when 2 or more lines begin their day there and
// 2 or more end it. Denver: A and B begin and end there, and it is a
// base. Boston: 1 line begins and ends there, and it is none. Phoenix: 2
// lines begin there and 1 ends there, and it is none. The hub is a base
// with no line.
func TestABaseIsAStationWhereTwoLinesBeginAndTwoEnd(t *testing.T) {
	var fs []world.Flight
	line := func(tail string, stops ...string) {
		for i := 0; i+1 < len(stops); i++ {
			fs = append(fs, world.Flight{Carrier: "UA", Number: fmt.Sprint(len(fs)), Tail: tail, From: stops[i], To: stops[i+1], DepMin: 400 + 200*i, ArrMin: 500 + 200*i})
		}
	}
	line("A", "DEN", "LAX", "DEN")
	line("B", "DEN", "SFO", "DEN")
	line("C", "BOS", "JFK", "BOS")
	line("D", "PHX", "LAX", "PHX")
	line("E", "PHX", "LAX")
	if got := fmt.Sprint(bases(world.Carrier{Designator: "UA", Hub: "ORD"}, fs)); got != "[ORD DEN]" {
		t.Errorf("the bases are %s, want [ORD DEN]", got)
	}
}

// The rest of a night is 600 minutes from the release to the report, for
// a flight attendant as for a pilot. A flight attendant who was released
// at 2101 cannot report at 0700, and one who was released at 2100 can.
func TestTheRestOfANightIsTenHoursForEachPosition(t *testing.T) {
	m := pairWorld(21*60, false)
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	var fa *Member
	for i := range r.Members {
		if r.Members[i].Group == FlightAttendant {
			fa = &r.Members[i]
			break
		}
	}
	at := func(min int) time.Time { return day.Add(time.Duration(min) * time.Minute) }
	fa.hist.days[0] = dayRec{report: 1065, length: 195, flight: 120, kind: kindFlight}
	if !w.rested(fa, at(420)) || w.rested(fa, at(419)) {
		t.Errorf("released at 2100: rested for 0700 %v, for 0659 %v, want true and false", w.rested(fa, at(420)), w.rested(fa, at(419)))
	}
	w.mu.Lock()
	duties := w.cuts(r, 0)
	w.mu.Unlock()
	var early jduty
	for _, d := range duties {
		if d.id == "UA/N1/1" {
			early = d
		}
	}
	if v := w.legal(fa, early.ref, true); !v.Legal {
		t.Errorf("a flight attendant with 600 minutes of rest: %+v", v)
	}
	fa.hist.days[0].length = 196
	if v := w.legal(fa, early.ref, true); v.Legal || !strings.Contains(v.Reason, "rest of 9h59m") {
		t.Errorf("a flight attendant with 599 minutes of rest: %+v", v)
	}
}

// The member who was released first is asked first. 2 crews of Chicago
// are at Denver: the first was released at 1915 and the second at 2015.
// 1 duty ends at Chicago. The first crew takes it, and the second takes
// the duty to Boston, on day 2 of its pairing.
func TestTheMemberReleasedFirstIsAskedFirst(t *testing.T) {
	m := nightWorld(false, false)
	w, r := placed(m)
	first := left(t, r, "ORD", "DEN", 1, 19*60+15, 3)
	second := left(t, r, "ORD", "DEN", 1, 20*60+15, 3)
	calm(m, w)
	if home, on := crewIDs(r, "UA/T1/1"), crewIDs(r, "UA/T2/1"); fmt.Sprint(home) != fmt.Sprint(first) || fmt.Sprint(on) != fmt.Sprint(second) {
		t.Errorf("Denver to Chicago has %v and Denver to Boston has %v, want the crew released first %v and the crew released second %v", home, on, first, second)
	}
}

// A member at the station of a duty flies it only in the member's own
// position and fleet. At Denver, with no join: a captain of the 150 seats
// and a flight attendant of the 76 seats. The duty to Chicago, of 150
// seats, asks for a flight attendant and has neither. It asks for a
// captain and has the captain.
func TestAMemberFliesInTheMembersPositionAndFleet(t *testing.T) {
	m := nightWorld(true, false)
	w, r := placed(m)
	var captain, other int32 = -1, -1
	for _, i := range r.pools[poolKey{"ORD", Narrowbody, Captain, false}] {
		captain = i
		break
	}
	for _, i := range r.pools[poolKey{"ORD", Regional, FlightAttendant, false}] {
		other = i
		break
	}
	if captain < 0 || other < 0 {
		t.Fatal("the roster lacks a captain of the 150 seats or a flight attendant of the 76 seats at Chicago")
	}
	r.Members[captain].at, r.Members[other].at = "DEN", "DEN"
	w.mu.Lock()
	defer w.mu.Unlock()
	var duty jduty
	for _, d := range w.cuts(r, 0) {
		if d.id == "UA/T1/1" {
			duty = d
		}
	}
	n := &night{away: map[string][]int32{"DEN": {other, captain}}, of: map[int32]string{}, from: map[string]string{}, joined: map[string][]int32{}}
	if i := w.present(r, n, duty.ref, Narrowbody, FlightAttendant); i != -1 {
		t.Errorf("%s flies the duty of 150 seats as a flight attendant", r.Members[i].ID)
	}
	if i := w.present(r, n, duty.ref, Narrowbody, Captain); i != captain {
		t.Errorf("the captain at Denver is not asked: %d", i)
	}
}

// A duty leaves its crew where its last leg that flew landed. N1 of UA,
// with its hub at Chicago, flies ORD-DEN 0600-0830, DEN-MSP 0915-1115 and
// MSP-ORD 1200-1330: 1 duty of 3 legs, with a report at 0500. The first 2
// legs leave. At 1130 operations cancel the third, and the world has not
// heard of it. The plan described the duty to the roster when it checked
// the second leg, with the third at its scheduled time: the roster's
// record of the duty ends at Chicago. When the day ends the plan gives the
// roster the duty as it was flown: the last leg that flew landed at
// Minneapolis. The 5 members are at Minneapolis, away from their base,
// with a pairing of 1 day.
func TestADutyLeavesItsCrewWhereItsLastLegThatFlewLanded(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "DEN"}, {IATA: "MSP"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	for i, l := range [][4]any{{"ORD", "DEN", 360, 510}, {"DEN", "MSP", 555, 675}, {"MSP", "ORD", 720, 810}} {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", i+1), From: l[0].(string), To: l[1].(string),
			DepMin: l[2].(int), ArrMin: l[3].(int), BlockMin: l[3].(int) - l[2].(int), Seats: 150, Equipment: "320", Tail: "N1"})
	}
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	p := calm(m, w)
	crew := crewIDs(r, "UA/N1/1")
	if len(crew) != 5 || len(r.duties) != 1 {
		t.Fatalf("the day has %d duties and the crew %v, want 1 duty of 5 members", len(r.duties), crew)
	}
	p.Depart(m.Flights[0], 360)
	p.Depart(m.Flights[1], 555)
	p.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	p.Replan(m, "UA", "N1", 690)
	if a := p.Of(m.Flights[2]); !a.Cancelled {
		t.Fatalf("the third leg after operations cancelled it: %+v", a)
	}
	if got := p.DutyEnds(m, "UA"); len(got) != 1 || got["UA/N1/1"] != "MSP" {
		t.Fatalf("the plan has the duties as flown as %v, want UA/N1/1 at MSP", got)
	}
	w.SetFlown(func(code string) map[string]string { return p.DutyEnds(m, code) })
	w.NextDay()
	for _, id := range crew {
		if mm := &r.Members[r.byID[id]]; mm.at != "MSP" || mm.out != 1 {
			t.Errorf("%s is at %q with a pairing of %d days, want MSP and 1: the leg to Chicago did not fly", id, mm.at, mm.out)
		}
	}
	// With no leg that flew the crew is where it began. Day 2: the crew of
	// the duty is the pool of Chicago again, and each leg is cancelled
	// before it leaves.
	ready(r)
	p = calm(m, w)
	crew = crewIDs(r, "UA/N1/1")
	for _, f := range m.Flights {
		p.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	if got := p.DutyEnds(m, "UA"); len(got) != 0 {
		t.Fatalf("a day with no leg that flew has the duties as flown as %v, want none", got)
	}
	w.SetFlown(func(code string) map[string]string { return p.DutyEnds(m, code) })
	w.NextDay()
	for _, id := range crew {
		if mm := &r.Members[r.byID[id]]; mm.at != "ORD" || mm.out != 0 {
			t.Errorf("%s is at %q with a pairing of %d days after a day with no leg, want ORD and 0", id, mm.at, mm.out)
		}
	}
}

// sendWorld is pairWorld with a release at 2100 and a third aircraft: N4
// flies Chicago to Boston from 0600 to 0800 and back from 0900 to 1100.
func sendWorld() *world.Manifest {
	m := pairWorld(21*60, false)
	for i, l := range [][4]any{{"ORD", "BOS", 360, 480}, {"BOS", "ORD", 540, 660}} {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", 5+i), From: l[0].(string), To: l[1].(string),
			DepMin: l[2].(int), ArrMin: l[3].(int), BlockMin: 120, Seats: 150, Equipment: "320", Tail: "N4", KM: 1391})
	}
	return m
}

// A duty at a station that is no base which loses 1 member is a duty
// with 1 position open, and not a duty with no crew. Day 1 leaves 5
// members of Chicago at Boston. On day 2 a flight attendant of them is
// sick. The captain, the first officer and 2 flight attendants are on the
// duty of the 0800 to Chicago, and 1 position is open. Boston has no
// reserve. The plan sends a flight attendant of Chicago on the 0600 of
// UA, which lands at 0800: the leg waits the 30 minutes of the connection
// and leaves at 0830, 30 minutes late, with the 4 and the 1.
//
// The same for a captain who calls in sick at the report: the 4 others
// stay, and a captain of Chicago rides the 0600.
//
// With both, the flight attendant the evening before and the captain at
// the report, 2 members of Chicago ride the 0600, and neither of the 2
// who are sick is on the leg.
func TestADutyWithOnePositionOpenHasAMemberSentFromABase(t *testing.T) {
	for mode, atReport := range []bool{false, true, true} {
		m := sendWorld()
		w := New(m, day, nil)
		r := w.Roster("UA")
		fresh(r)
		if p := calm(m, w); p.Summary.Cancelled != 0 {
			t.Fatalf("day 1 cancels %d flights", p.Summary.Cancelled)
		}
		out := crewIDs(r, "UA/N3/1")
		if n, _ := w.Night("UA"); len(out) != 5 || n.RidesIn != 0 {
			t.Fatalf("day 1: the crew is %v and %d members ride in, want 5 and 0", out, n.RidesIn)
		}
		w.NextDay()
		ready(r)
		sick := ""
		for _, id := range out {
			mm := &r.Members[r.byID[id]]
			if sick == "" && ((atReport && mm.Group == Captain) || (!atReport && mm.Group == FlightAttendant)) {
				sick, mm.sick, mm.short = id, true, atReport
			}
		}
		also := ""
		for _, id := range out {
			if mm := &r.Members[r.byID[id]]; mode == 2 && also == "" && mm.Group == FlightAttendant {
				also, mm.sick = id, true
			}
		}
		p := calm(m, w)
		fate := p.Of(m.Flights[0])
		pos, ok := p.Positioned(m.Flights[0])
		if fate.Cancelled || fate.DepDelay != 30 || !fate.Reserve || !ok || !pos.Used || !pos.Auto || pos.Base != "ORD" || pos.On.Number != "0005" {
			t.Fatalf("at the report %v: Boston to Chicago with %s sick is %+v, and the plan sent %+v\nwant the leg 30 minutes late with a member of ORD who rode the 0600", atReport, sick, fate, pos)
		}
		crew := crewIDs(r, "UA/N1/1")
		same, came := 0, ""
		for _, id := range crew {
			was := false
			for _, x := range out {
				was = was || x == id
			}
			if was {
				same++
			} else {
				came = id
			}
			if id == sick || id == also {
				t.Errorf("at the report %v: %s is sick and is on the duty", atReport, id)
			}
		}
		if mode == 2 {
			if len(crew) != 5 || same != 3 {
				t.Errorf("with 2 members sick the duty has %v: %d of the crew that the night left, want 5 members and 3 of them", crew, same)
			}
			continue
		}
		if mm := r.Members[r.byID[came]]; len(crew) != 5 || same != 4 || came == "" || mm.Base != "ORD" || mm.at != "ORD" || mm.Group != r.Members[r.byID[sick]].Group {
			t.Errorf("at the report %v: the duty has %v: %d of the crew that the night left and %q, want 4 and a member of ORD in the position of %s", atReport, crew, same, came, sick)
		}
		// The line is worked again before the day: the duty has the same
		// 5 members, and the leg the same 30 minutes. A duty with a
		// position open is not a duty with a crew when the plan asks
		// again.
		p.Replan(m, "UA", "N1", -1)
		if again := p.Of(m.Flights[0]); again.Cancelled || again.DepDelay != 30 || !again.Reserve || fmt.Sprint(crewIDs(r, "UA/N1/1")) != fmt.Sprint(crew) {
			t.Errorf("at the report %v: worked again, the leg is %+v with %v, want 30 minutes late with %v", atReport, again, crewIDs(r, "UA/N1/1"), crew)
		}
	}
}

// The look 1 day on holds each member against the limits of the member's
// own record, and not the rest of the night alone. A pilot needs 30 hours
// free of duty in the 168 hours before a report (14 CFR 117.25(b)).
//
// The captain of the evening duty to Boston had 34 hours free 6 days
// before: from 2000 to 0600, 2 nights later. The captain then worked 5
// days, the last of them from 0400 to 1400 of the day before. Today's
// duty reports at 1745: the 168 hours before it have the 34 hours, and the
// captain flies. The duty of the next day from Boston reports at 0700:
// the 168 hours before it begin at 0700 of the day with no duty, and
// have 23 of the 34 hours. The longest time free is then the 27 hours 45
// minutes before today's report, under 30: the captain cannot fly it.
// The roster knows it today. A captain of Chicago rides to Boston on the
// last flight that lands with the rest, which is the evening flight
// itself, in at 2045, and flies the duty of the next day with the first
// officer and the 3 flight attendants that the night leaves there.
func TestTheLookOneDayOnHoldsTheLimitsOfEachMember(t *testing.T) {
	m := pairWorld(21*60, true)
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	// The duties are asked in the order of their lines: N1, N2, N3. The
	// third captain in turn has the evening duty.
	captains := r.pools[poolKey{"ORD", Narrowbody, Captain, false}]
	if len(captains) < 4 {
		t.Fatalf("the pool has %d captains", len(captains))
	}
	tired := &r.Members[captains[2]]
	tired.hist.days[0] = dayRec{report: 240, length: 600, flight: 120, kind: kindFlight}
	for i := 1; i <= 3; i++ {
		tired.hist.days[i] = dayRec{report: 300, length: 600, flight: 120, kind: kindFlight}
	}
	tired.hist.days[4] = dayRec{report: 360, length: 600, flight: 120, kind: kindFlight}
	tired.hist.days[6] = dayRec{report: 600, length: 600, flight: 120, kind: kindFlight}
	// The last captain in turn, who is the first that the roster asks to
	// ride, has the same record: with the ride of today in it, the duty of
	// the next day is not legal for this captain either. The roster sends
	// another captain.
	last := &r.Members[captains[len(captains)-1]]
	last.hist = tired.hist
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 1 cancels %d flights", p.Summary.Cancelled)
	}
	out := crewIDs(r, "UA/N3/1")
	on := false
	for _, id := range out {
		on = on || id == tired.ID
	}
	if !on {
		t.Fatalf("%s is not on the evening duty: %v", tired.ID, out)
	}
	rides := w.Rides("UA")
	if len(rides) != 1 || rides[0].Group != Captain || rides[0].Home || rides[0].For != "UA/N1/1" || rides[0].Legs[0].Number != "0002" || rides[0].Member == last.ID {
		t.Fatalf("day 1 has the rides %+v, want 1 captain on the 1845 for UA/N1/1, and not %s", rides, last.ID)
	}
	w.NextDay()
	ready(r)
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 2 cancels %d flights", p.Summary.Cancelled)
	}
	back := crewIDs(r, "UA/N1/1")
	same := 0
	for _, id := range back {
		for _, x := range out {
			if id == x {
				same++
			}
		}
		if id == tired.ID {
			t.Errorf("%s flies the duty of day 2 with 27 hours 45 minutes free in 168", tired.ID)
		}
	}
	rode := false
	for _, id := range back {
		rode = rode || id == rides[0].Member
	}
	if len(back) != 5 || same != 4 || !rode {
		t.Errorf("Boston to Chicago on day 2 has %v: %d of the evening crew %v, and the captain who rode in %v, want 4 and true", back, same, out, rode)
	}
}

// A member who rode in for a duty has that duty. At Denver are a crew of
// Chicago that landed late, released at 2130, and 5 members of Chicago
// who rode in and were released at 1415, for the duty to Boston, which
// reports at 0700: the crew that landed has 9 hours 30 minutes before it,
// and 10 hours 30 minutes before the duty to Chicago at 0800. The 5 who
// rode in fly to Boston, and the crew flies to Chicago. Asked in the
// order of the release alone, the 5 take the duty that ends at their
// base, and the duty to Boston has nobody.
func TestAMemberWhoRodeInHasTheDutyOfTheRide(t *testing.T) {
	m := nightWorld(false, false)
	w, r := placed(m)
	crew := left(t, r, "ORD", "DEN", 1, 21*60+30, 3)
	rode := left(t, r, "ORD", "DEN", 1, 14*60+15, 3)
	for _, id := range rode {
		r.Members[r.byID[id]].sent = "UA/T2/1"
	}
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("the day cancels %d flights", p.Summary.Cancelled)
	}
	if east, home := crewIDs(r, "UA/T2/1"), crewIDs(r, "UA/T1/1"); fmt.Sprint(east) != fmt.Sprint(rode) || fmt.Sprint(home) != fmt.Sprint(crew) {
		t.Errorf("Denver to Boston has %v and Denver to Chicago has %v, want the 5 who rode in %v and the crew %v", east, home, rode, crew)
	}
	// The duty is the member's for 1 day.
	w.NextDay()
	for _, id := range rode {
		if mm := &r.Members[r.byID[id]]; mm.sent != "" {
			t.Errorf("%s still has the duty of the ride after the day", id)
		}
	}
}

// The plan sends a member on the last flight that lands in time. With 2
// more flights of UA from Chicago to Boston, in at 0500 and at 0600, each
// with a flight back 45 minutes later so that its crew does not stay, and
// the flight that is in at 0800: the leg leaves at 0800, and a member who
// lands at 0600 has the 30 minutes of the connection and 90 more. The
// member rides that flight, and not the one that lands at 0500: the leg
// does not wait, and the member's duty begins 1 hour later. The plan of
// day 2 is the plan of day 1 built again, as the world builds a new day:
// it has the crew that its own build sent.
func TestThePlanSendsAMemberOnTheLastFlightThatLandsInTime(t *testing.T) {
	m := sendWorld()
	for i, dep := range []int{180, 240} {
		tail := fmt.Sprintf("N%d", 5+i)
		m.Flights = append(m.Flights,
			world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", 7+2*i), From: "ORD", To: "BOS", DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Seats: 150, Equipment: "320", Tail: tail, KM: 1391},
			world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", 8+2*i), From: "BOS", To: "ORD", DepMin: dep + 165, ArrMin: dep + 285, BlockMin: 120, Seats: 150, Equipment: "320", Tail: tail, KM: 1391})
	}
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	p := calm(m, w)
	out := crewIDs(r, "UA/N3/1")
	w.NextDay()
	ready(r)
	for _, id := range out {
		if mm := &r.Members[r.byID[id]]; mm.Group == FlightAttendant {
			mm.sick = true
			break
		}
	}
	p.Rebuild(m, noDelay)
	fate := p.Of(m.Flights[0])
	pos, ok := p.Positioned(m.Flights[0])
	if fate.Cancelled || fate.DepDelay != 0 || !fate.Reserve || !ok || !pos.Used || pos.On.DepMin != 240 || pos.Arrives != 360 {
		t.Fatalf("Boston to Chicago is %+v, and the plan sent %+v (%v)\nwant the leg on time with a member who rode the 0400, in at 0600", fate, pos, ok)
	}
}

// A duty whose first leg has no crew is cut again where its aircraft is.
// N1 of UA, with its hub at Chicago, flies DEN-ORD 0800-1000, ORD-BOS
// 1100-1300 and BOS-ORD 1400-1600: 1 duty of 3 legs that begins at
// Denver, which is no crew base. On day 2 nobody is at Denver.
//
// With N1 at Denver, where its line begins, the first leg has no crew,
// and the aircraft does not come to Chicago: the 2 later legs do not fly
// either, and each of the 3 says that nobody is at Denver for the duty.
// No member has a leg that no leg brought the member to.
//
// With N1 at Chicago, where the night left it, the first leg has no
// aircraft. The 2 later legs are a duty of their own: the roster is asked
// at Chicago, a crew of Chicago reports at 1000, 1 hour before the 1100,
// and the 2 legs fly on time. Until 1 January 2027 the crew of such a
// duty was wherever the duty began.
func TestADutyWhoseFirstLegHasNoCrewIsCutAgainWhereItsAircraftIs(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "DEN"}, {IATA: "BOS"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	for i, l := range [][4]any{{"DEN", "ORD", 480, 600}, {"ORD", "BOS", 660, 780}, {"BOS", "ORD", 840, 960}} {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", i+1), From: l[0].(string), To: l[1].(string),
			DepMin: l[2].(int), ArrMin: l[3].(int), BlockMin: 120, Seats: 150, Equipment: "320", Tail: "N1"})
	}
	for _, at := range []string{"DEN", "ORD"} {
		w, r := placed(m)
		if got := fmt.Sprint(r.Bases); got != "[ORD]" {
			t.Fatalf("the bases are %s, want [ORD]", got)
		}
		p := dayplan.BuildWith(m, day, noDelay, dayplan.Options{Calm: true, Staff: w, Starts: map[string]string{"UA/N1": at}})
		one, two, three := p.Of(m.Flights[0]), p.Of(m.Flights[1]), p.Of(m.Flights[2])
		ds := r.duties["UA/N1/1"]
		if at == "DEN" {
			for n, fate := range []dayplan.Flight{one, two, three} {
				if !fate.Cancelled || !strings.Contains(fate.Reason, "the duty is at DEN: a crew comes to an aircraft only on a leg that flies there") {
					t.Errorf("N1 at Denver: leg %d is %+v, want no crew, with nobody at Denver as the reason", n+1, fate)
				}
			}
			if ds != nil {
				t.Errorf("N1 at Denver: the roster has a crew for the duty: %v", crewIDs(r, "UA/N1/1"))
			}
			continue
		}
		if one.Reason != "no aircraft: N1 is at ORD" || two.Cancelled || two.DepDelay != 0 || three.Cancelled || three.DepDelay != 0 {
			t.Errorf("N1 at Chicago: the legs are %+v, %+v and %+v, want the first with no aircraft and the 2 later legs on time", one, two, three)
		}
		if ds == nil || len(ds.crew) != 5 || ds.sched.From != "ORD" || len(ds.sched.Duty.Legs) != 2 || ds.sched.Duty.Report.Sub(day) != 10*time.Hour {
			t.Fatalf("N1 at Chicago: the roster has the duty as %+v, want 5 members for 2 legs from ORD with a report at 1000", ds)
		}
		for _, i := range ds.crew {
			if mm := &r.Members[i]; mm.Base != "ORD" || mm.at != "ORD" {
				t.Errorf("N1 at Chicago: %s of %s is at %q, want a member of Chicago who is there", mm.ID, mm.Base, mm.at)
			}
		}
		if where := w.CrewAt(dayplan.DutyRef{Carrier: "UA", Tail: "N1", N: 1}); where != "ORD" {
			t.Errorf("N1 at Chicago: the roster has the crew at %q, want ORD", where)
		}
	}
}

// A member who rides goes as far as the flights carry the member. A crew
// of Boston is at Chicago on day 4 of its pairing. UA has no flight from
// Chicago to Boston: the crew rides T8 to New York, 0500 to 0700, and the
// 0800 of T5 from New York to Boston, in at 0900, with 60 minutes between
// the 2. It reports at 0400 and is released at 0915: 315 minutes of duty.
//
// T8 lands 30 minutes late, at 0730. The 0800 leaves 30 minutes after it,
// which is the connection of a member who rides: the crew is at Boston
// with a pairing of 0 days. T8 lands 35 minutes late, at 0735. The 0800
// leaves 25 minutes after it, without the crew: the crew is at New York
// with a pairing of 4 days, and its record has the ride to New York, from
// the report at 0400 to 0715, which is 15 minutes after T8 was to land:
// 195 minutes. The 0800 does not fly: the same. T8 does not fly: the crew
// is at Chicago with no duty in its record.
//
// A member who rides in for a duty has that duty the next day only when
// the ride reached its station.
func TestAMemberWhoRidesGoesAsFarAsTheFlightsCarryTheMember(t *testing.T) {
	for _, tc := range []struct {
		name          string
		late          int
		first, second bool
		at            string
		out           uint8
		rec           dayRec
		sent          string
	}{
		{"on time", 0, true, true, "BOS", 0, dayRec{report: 240, length: 315, kind: kindRide}, "UA/T4/1"},
		{"30 minutes late", 30, true, true, "BOS", 0, dayRec{report: 240, length: 315, kind: kindRide}, "UA/T4/1"},
		{"35 minutes late", 35, true, true, "JFK", 4, dayRec{report: 240, length: 195, kind: kindRide}, ""},
		{"the second does not fly", 0, true, false, "JFK", 4, dayRec{report: 240, length: 195, kind: kindRide}, ""},
		{"the first does not fly", 0, false, true, "ORD", 4, dayRec{}, ""},
	} {
		m := nightWorld(false, false)
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0900", From: "ORD", To: "JFK", DepMin: 300, ArrMin: 420, BlockMin: 120, Seats: 76, Equipment: "E75", Tail: "T8", KM: 1188})
		w, r := placed(m)
		crew := left(t, r, "BOS", "ORD", 3, 12*60, 3)
		w.SetFlew(func(f world.Flight) (bool, int, int) {
			switch {
			case f.Tail == "T8":
				return tc.first, f.DepMin + tc.late, f.ArrMin + tc.late
			case f.From == "JFK":
				return tc.second, f.DepMin, f.ArrMin
			}
			return true, f.DepMin, f.ArrMin
		})
		calm(m, w)
		rides := homeRides(w)
		if len(rides) != 5 {
			t.Fatalf("%s: %d rides home, want 5: %+v", tc.name, len(rides), rides)
		}
		for _, rd := range rides {
			if len(rd.Legs) != 2 || rd.Legs[0].Tail != "T8" || rd.Legs[1].Tail != "T5" || rd.Legs[1].DepMin != 480 || rd.To != "BOS" {
				t.Fatalf("%s: the ride of %s is %+v, want T8 to New York and the 0800 of T5 to Boston", tc.name, rd.Member, rd)
			}
		}
		// The first member rides in for a duty, and the others ride home.
		in := r.byID[crew[0]]
		r.night.rides[in].Home, r.night.rides[in].For = false, "UA/T4/1"
		w.NextDay()
		for _, id := range crew {
			mm := &r.Members[r.byID[id]]
			if rec := mm.hist.days[0]; mm.at != tc.at || mm.out != tc.out || rec != tc.rec {
				t.Errorf("%s: %s is at %q with a pairing of %d days and the record %+v, want %s, %d and %+v", tc.name, id, mm.at, mm.out, rec, tc.at, tc.out, tc.rec)
			}
			if want := map[bool]string{true: tc.sent}[id == crew[0]]; mm.sent != want {
				t.Errorf("%s: %s has the duty %q of a ride in, want %q", tc.name, id, mm.sent, want)
			}
		}
	}
}

// sentDay is day 2 of a world in which some of the flight attendants that
// day 1 left at Boston are sick, and all of them but 2 are: the duty of
// the 0800 from Boston, which needs 3, has 4 members and 1 position open.
// It gives the roster, with the day turned. at is the count of the flight
// attendants that day 1 leaves at Boston.
func sentDay(t *testing.T, m *world.Manifest, at int) (*Workforce, *Roster) {
	t.Helper()
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	if p := calm(m, w); p.Summary.Cancelled != 0 {
		t.Fatalf("day 1 cancels %d flights", p.Summary.Cancelled)
	}
	w.NextDay()
	ready(r)
	there := 0
	for i := range r.Members {
		if mm := &r.Members[i]; mm.Group == FlightAttendant && mm.at == "BOS" {
			there++
			mm.sick = there > 2
		}
	}
	if there != at {
		t.Fatalf("day 1 left %d flight attendants at Boston, want %d", there, at)
	}
	return w, r
}

// The plan looks at the ride of a member again when the day changes the
// flight. On day 2 of sendWorld the plan sends a flight attendant of
// Chicago on the 0600, in at 0800: the 0800 from Boston leaves at 0830, 30
// minutes late.
//
// The 0600 then has 60 minutes of its own, and only its own line is worked
// again. It lands at 0900: the leg leaves at 0930, 90 minutes late, with
// the same 5 members. With 180 minutes the flight lands at 1100. The leg
// would leave at 1130, after 210 minutes, and the desk waits 180 at most.
// The day has no other flight from Chicago in time, because the 1845 lands
// at 2045: the leg has no crew. Until 1 January 2027 the leg kept its 30
// minutes in each case, and left before its member was in.
func TestALegWaitsForTheRideOfItsMemberAsTheDayFliesIt(t *testing.T) {
	for _, tc := range []struct {
		own, late int
		flies     bool
	}{{60, 90, true}, {180, 0, false}} {
		m := sendWorld()
		w, r := sentDay(t, m, 3)
		p := calm(m, w)
		leg, ride := m.Flights[0], m.Flights[2]
		pos, ok := p.Positioned(leg)
		if fate := p.Of(leg); fate.Cancelled || fate.DepDelay != 30 || !ok || !pos.Used || pos.On.Number != "0005" || pos.Arrives != 480 {
			t.Fatalf("Boston to Chicago is %+v, and the plan sent %+v\nwant the leg 30 minutes late for a member on the 0600, in at 0800", fate, pos)
		}
		crew := crewIDs(r, "UA/N1/1")
		p.Update(ride, func(pf *dayplan.Flight) { pf.Own = tc.own })
		p.Replan(m, "UA", "N4", -1)
		if got := p.Of(ride); got.ArrDelay != tc.own {
			t.Fatalf("the 0600 with %d minutes of its own is %+v", tc.own, got)
		}
		fate := p.Of(leg)
		pos, ok = p.Positioned(leg)
		if !tc.flies {
			if !fate.Cancelled || !strings.Contains(fate.Reason, "called in sick: the position is open") || (ok && pos.Used) {
				t.Errorf("the 0600 is %d minutes late: Boston to Chicago is %+v with the positioning %+v, want no crew: the leg waits 180 minutes at most", tc.own, fate, pos)
			}
			continue
		}
		if fate.Cancelled || fate.DepDelay != tc.late || !ok || !pos.Used || pos.Arrives != 480+tc.own || fmt.Sprint(crewIDs(r, "UA/N1/1")) != fmt.Sprint(crew) {
			t.Errorf("the 0600 is %d minutes late: Boston to Chicago is %+v with %v and the positioning %+v\nwant the leg %d minutes late with %v, and the member in at %d", tc.own, fate, crewIDs(r, "UA/N1/1"), pos, tc.late, crew, 480+tc.own)
		}
	}
}

// A member does not ride to a leg on a flight that the aircraft of the
// leg flies after the leg. In pairWorld with a release at 2100, N1 flies
// the 0800 from Boston to Chicago and then a flight from Chicago to Boston
// from 1030 to 1230. Day 1 leaves 2 crews at Boston, with 6 flight
// attendants. On day 2, 4 of the 6 are sick, and the
// 0800 has 150 minutes of its own: it leaves at 1030 at the earliest. The
// flight of N1 to Boston is the only flight from Chicago that is in by
// 1330, which is 180 minutes after 1030, and it leaves when the leg has
// flown. The plan sends nobody on it, and the leg has no crew. Until 1
// January 2027 the plan sent a member on that flight: the leg waited for
// the member to 1300, and the flight of the member then left after 1500.
func TestAMemberDoesNotRideAFlightThatTheAircraftOfTheLegFliesAfterIt(t *testing.T) {
	m := pairWorld(21*60, false)
	m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: "0009", From: "ORD", To: "BOS", DepMin: 630, ArrMin: 750, BlockMin: 120, Seats: 150, Equipment: "320", Tail: "N1", KM: 1391})
	w, _ := sentDay(t, m, 6)
	leg := m.Flights[0]
	own := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == leg.Number {
			return 150, 150
		}
		return 0, 0
	}
	p := dayplan.BuildWith(m, day, own, dayplan.Options{Calm: true, Staff: w})
	fate := p.Of(leg)
	if pos, ok := p.Positioned(leg); !fate.Cancelled || !strings.Contains(fate.Reason, "called in sick: the position is open") || ok {
		t.Errorf("Boston to Chicago is %+v with the positioning %+v (%v), want no crew and nobody sent on the next flight of its own aircraft", fate, pos, ok)
	}
	// A seat that names that flight for a reserve crew has the cause.
	got, _ := p.Position(m, leg, "ORD", m.Flights[2], -1)
	if want := "the aircraft of UA1 flies UA9 to BOS after it: a crew for the leg cannot come on that flight"; got.Used || got.Failed != want {
		t.Errorf("a crew positioned on the next flight of the leg's own aircraft is %+v, want it not used: %s", got, want)
	}
	// With a flight of another aircraft, N4 from Chicago from 1100 to
	// 1300 and back from 1400 to 1600, the plan sends the member on it:
	// it lands 30 minutes after the flight of N1 was to, and 30 minutes
	// before 1330. The leg leaves at 1330, 330 minutes late.
	m.Flights = append(m.Flights,
		world.Flight{Carrier: "UA", Number: "0010", From: "ORD", To: "BOS", DepMin: 660, ArrMin: 780, BlockMin: 120, Seats: 150, Equipment: "320", Tail: "N4", KM: 1391},
		world.Flight{Carrier: "UA", Number: "0011", From: "BOS", To: "ORD", DepMin: 840, ArrMin: 960, BlockMin: 120, Seats: 150, Equipment: "320", Tail: "N4", KM: 1391})
	w, _ = sentDay(t, m, 6)
	p = dayplan.BuildWith(m, day, own, dayplan.Options{Calm: true, Staff: w})
	fate = p.Of(leg)
	if pos, ok := p.Positioned(leg); fate.Cancelled || fate.DepDelay != 330 || !ok || !pos.Used || pos.On.Number != "0010" || pos.Arrives != 780 {
		t.Errorf("with a flight of N4 in at 1300, Boston to Chicago is %+v with the positioning %+v\nwant the leg 330 minutes late for a member on that flight", fate, pos)
	}
}

// A pilot who began a duty is held against that pilot's own report on
// each leg, also after a member who was sent has come.
//
// N1 flies Boston to Chicago from 0555 to 0755, and Chicago to Honolulu
// from 0840 to 1430: a duty with a report at 0455, which ends at 1445, 590
// minutes after the report. A pilot who reports between 0400 and 0459 has
// 10 hours, and 2 more with the extension: 720 minutes (14 CFR 117, Table
// B, as jetway has it). Day 1 leaves a crew of Chicago at Boston, released
// at 1855, with 10 hours to the report. On day 2 a flight attendant of
// that crew is sick. The plan sends a flight attendant of Chicago on the
// 0625, in at 0825, who reports at 0525: the first leg waits 180 minutes
// and leaves at 0855. It lands at 1055, 135 minutes after the second leg
// was to leave. The second leg then lands 135 minutes late or more, at
// 1645 at the earliest: the duty of the 2 pilots ends at 1700 or later,
// 725 minutes after 0455, and the limit is 720. They do not fly the
// second leg: reserve pilots of Chicago do, or the leg has no crew.
//
// From the report of the flight attendant who rode, 0525, the duty is 695
// minutes, and a pilot who reports between 0500 and 0559 has 840. Until 1
// January 2027 the roster held each member against that report, and the 2
// pilots flew to Honolulu.
func TestAPilotWhoBeganADutyIsHeldAgainstThePilotsOwnReport(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "HNL"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	for _, l := range [][6]any{{"0001", "N1", "BOS", "ORD", 355, 475}, {"0009", "N1", "ORD", "HNL", 520, 870}, {"0002", "N3", "ORD", "BOS", 1000, 1120},
		{"0005", "N4", "ORD", "BOS", 385, 505}, {"0006", "N4", "BOS", "ORD", 600, 720}} {
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: l[0].(string), Tail: l[1].(string), From: l[2].(string), To: l[3].(string),
			DepMin: l[4].(int), ArrMin: l[5].(int), BlockMin: l[5].(int) - l[4].(int), Seats: 150, Equipment: "320", KM: 1391})
	}
	w, r := sentDay(t, m, 3)
	p := calm(m, w)
	first, second := p.Of(m.Flights[0]), p.Of(m.Flights[1])
	pos, ok := p.Positioned(m.Flights[0])
	if first.Cancelled || first.DepDelay != 180 || !ok || !pos.Used || pos.On.Number != "0005" {
		t.Fatalf("Boston to Chicago is %+v, and the plan sent %+v, want the leg 180 minutes late for a member on the 0625", first, pos)
	}
	ds := r.duties["UA/N1/1"]
	if ds == nil || ds.sched.Duty.Report.Sub(w.day) != 295*time.Minute || len(ds.reliefs) == 0 || ds.reliefs[0].report.Sub(w.day) != 325*time.Minute {
		t.Fatalf("the duty is %+v, want a report at 0455 and a callout with a report at 0525", ds)
	}
	began := 0
	for _, i := range ds.off {
		if mm := &r.Members[i]; mm.Group != FlightAttendant && mm.at == "BOS" {
			began++
		}
	}
	for _, i := range ds.crew {
		if mm := &r.Members[i]; mm.Group != FlightAttendant && ds.came(i) == 0 {
			t.Errorf("%s began the duty at 0455 and is on it at the end: %d minutes or more, with a limit of 720", mm.ID, 725)
		}
	}
	if began != 2 || !(second.Cancelled || second.Reserve) {
		t.Errorf("Chicago to Honolulu is %+v, and %d pilots who began the duty at Boston came off it\nwant the 2 off the duty, and the leg with reserve pilots or with no crew", second, began)
	}
}

// A pilot who stays on a duty when a reserve comes has the legs that the
// pilot flew before the callout, and the pilot's own report.
//
// N1 flies 4 legs between Chicago and Boston: 0800 to 0930, 1000 to 1130,
// and 2 more. The report is at 0700. The first 2 legs fly on time. The
// captain then calls in sick, and a reserve captain of Chicago reports at
// 1730 for the third leg, 1830 to 2000, and the fourth. The first officer
// stays. A pilot who reports between 0700 and 1159 and flies 4 legs has 13
// hours, and 2 more with the extension: 900 minutes (14 CFR 117, Table B,
// as jetway has it). The fourth leg lands at 2145: the duty of the first
// officer ends at 2200, 900 minutes after 0700, and the crew can fly. It
// lands at 2200: 915 minutes, and the first officer cannot.
//
// From the report of the reserve captain, with the 2 legs after the
// callout, that duty is 285 minutes of the 960 that 2 legs have. Until 1
// January 2027 the roster held the first officer against it.
func TestAPilotWhoStaysAfterACalloutHasTheLegsBeforeIt(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
	}
	for i, dep := range []int{480, 600, 720, 840} {
		from, to := "ORD", "BOS"
		if i%2 == 1 {
			from, to = to, from
		}
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", i+1), Tail: "N1", From: from, To: to,
			DepMin: dep, ArrMin: dep + 90, BlockMin: 90, Seats: 150, Equipment: "320", KM: 1391})
	}
	w := New(m, day, nil)
	r := w.Roster("UA")
	fresh(r)
	w.AddStandby("UA", "ORD", 1)
	calm(m, w)
	ds := r.duties["UA/N1/1"]
	if ds == nil || len(ds.sched.Duty.Legs) != 4 || ds.sched.Duty.Report.Sub(day) != 7*time.Hour {
		t.Fatalf("the duty of N1 is %+v, want 4 legs with a report at 0700", ds)
	}
	at := func(min int) time.Time { return day.Add(time.Duration(min) * time.Minute) }
	var captain, first int32
	for _, i := range ds.crew {
		switch r.Members[i].Group {
		case Captain:
			captain = i
		case FirstOfficer:
			first = i
		}
	}
	// The third leg is late, and the captain calls in sick before it.
	flown := ds.sched
	flown.Duty.Legs = append([]crew.Leg(nil), ds.sched.Duty.Legs[:3]...)
	flown.Duty.Legs[2].Depart, flown.Duty.Legs[2].Arrive = at(1110), at(1200)
	r.Members[captain].sick, r.Members[captain].short = true, true
	if v := w.Check(flown); v.Legal || !strings.Contains(v.Reason, "called in sick") {
		t.Fatalf("the check before the third leg says %+v, want a captain who called in sick", v)
	}
	for _, tc := range []struct {
		in    int
		legal bool
	}{{21*60 + 45, true}, {22 * 60, false}} {
		after := ds.sched
		after.Relief = 1
		after.Duty.Report = at(1050)
		after.Duty.Legs = append([]crew.Leg(nil), ds.sched.Duty.Legs[2:]...)
		after.Duty.Legs[0].Depart, after.Duty.Legs[0].Arrive = at(1110), at(1200)
		after.Duty.Legs[1].Depart, after.Duty.Legs[1].Arrive = at(tc.in-90), at(tc.in)
		if len(ds.reliefs) == 0 && !w.Reserve(after, "ORD") {
			t.Fatal("no reserve captain took the duty")
		}
		if on := ds.came(first) == 0 && ds.came(captain) == 0 && len(ds.crew) == 5 && len(ds.reliefs[0].before) == 2; !on {
			t.Fatalf("after the callout the duty has %v, with %d legs before it, want the first officer with a reserve captain and 2 legs", crewIDs(r, "UA/N1/1"), len(ds.reliefs[0].before))
		}
		v := w.Check(after)
		if v.Legal != tc.legal || (!tc.legal && !strings.Contains(v.Reason, "first officer "+r.Members[first].ID)) {
			t.Errorf("the fourth leg in at %d: the roster says %+v, want legal %v, and the first officer over the limit of 900 minutes when not", tc.in, v, tc.legal)
		}
		if tc.legal {
			continue
		}
		// The callout is made again with the fourth leg in at 2200: the
		// first officer cannot fly the rest of the duty, and does not stay
		// on it. A reserve first officer comes too, or the roster has no
		// relief.
		w.Rewind(ds.sched, 0)
		if v := w.Check(flown); v.Legal || ds.came(first) != 0 || len(ds.reliefs) != 0 {
			t.Fatalf("with the callout taken back the check says %+v with %d callouts", v, len(ds.reliefs))
		}
		if w.Reserve(after, "ORD") {
			for _, i := range ds.crew {
				if i == first || i == captain {
					t.Errorf("%s stays on a duty of 915 minutes with a limit of 900", r.Members[i].ID)
				}
			}
		}
	}
}
