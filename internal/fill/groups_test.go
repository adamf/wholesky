package fill

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

func skiTour() Group {
	return Group{ID: "G1", Name: "SKI TOUR 101", Flight: "0001", From: "AAA", Size: 12, Fare: 15000, Asked: 100, Due: 30, Early: 3, Late: 2, LateAt: 5}
}

// A group holds its seats from before the first traveller, gives some
// back, and the seats that come back are on sale from that day.
//
// The flight has 20 seats and sells full fare alone. The group SKI TOUR
// holds 12 at 150.00 a seat. It gives 3 back when its names are due, 30
// days out, and 2 more 5 days out, which it pays for. 7 passengers fly.
//
// The travellers, each alone, in the order of their bookings:
//
//   - 8 book 40 days out. The group holds 12 seats, so 8 are free: each
//     of the 8 is sold.
//   - 1 books 35 days out. The cabin holds 20, and the traveller is
//     turned away.
//   - 4 book 25 days out. 3 seats came back 30 days out: 3 of the 4 are
//     sold, the cabin holds 20, and the fourth is turned away.
//   - 1 books 4 days out. 2 more seats came back 5 days out. The cabin
//     held 18 and now holds 19.
//
// The flight leaves with 19 booked: 7 of the group and 12 travellers. 1
// seat is empty, and the group gave 2 back late: 1 seat came back too
// late to sell. The group paid 7 x 150 + 2 x 150 = 1,350.00, of which
// the carrier kept 300.00 for seats that nobody flew in.
//
// With 3 more travellers 2 days out, 1 is sold and the cabin is full: no
// seat came back too late, and the other 2 are turned away.
//
// The flight's record of demand has the 12 travellers and not the group.
func TestAGroupHoldsSeatsAndGivesSomeBack(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 20)}}
	full := TripFares(tariff.FromManifest(m), "UA", m.Flights[0])["Y"]
	if full <= 15000 {
		t.Fatalf("full fare is %d cents: the test needs it over the group's 15000", full)
	}
	pool := func(extra int) map[string][]drawn {
		p := append(people(8, 40), someone(35, 0.9))
		p = append(p, people(4, 25)...)
		p = append(p, someone(4, 0.9))
		p = append(p, people(extra, 2)...)
		return map[string][]drawn{"0001": p}
	}
	sell := func(extra int, groups []Group, mem *rm.Memory) (Plan, Result) {
		plan, each := handSold(t, m, mem, pool(extra), func(o *Options) {
			if groups != nil {
				o.Groups = func(carrier string) []Group {
					if carrier != "UA" {
						t.Errorf("the groups of %s were asked for", carrier)
					}
					return groups
				}
			}
		})
		return plan, each["0001"]
	}
	mem := rm.New()
	plan, got := sell(0, []Group{skiTour()}, mem)
	want := GroupSales{Groups: 1, Seats: 12, Early: 3, Late: 2, TooLate: 1, Passengers: 7, Fares: 135000}
	if plan.Groups != want || got.Groups != want {
		t.Errorf("the groups did %+v, and on the flight %+v; want %+v", plan.Groups, got.Groups, want)
	}
	if got.Booked != 19 || got.MainSeats != 20 || got.MainBooked != 19 || got.Spilled != 2 || got.Boarded != 19 {
		t.Errorf("the flight has %d booked (%d of %d in the main cabin), %d turned away and %d on board; want 19, 19 of 20, 2 and 19", got.Booked, got.MainBooked, got.MainSeats, got.Spilled, got.Boarded)
	}
	if fares := 12*full + 135000; plan.Fares != fares || got.Fares != fares || plan.Kept != 30000 || got.Kept != 30000 || plan.Sold != 19 {
		t.Errorf("the day's fares are %d (the flight's %d), %d kept (the flight's %d), %d sold; want %d, 30000 and 19", plan.Fares, got.Fares, plan.Kept, got.Kept, plan.Sold, fares)
	}
	if plan.Records != 13 || plan.Passengers != 19 {
		t.Errorf("the day has %d records of %d passengers; want 13 of 19: 12 travellers and 1 group of 7", plan.Records, plan.Passengers)
	}
	// The record of demand is of the travellers who book alone.
	inRecord := 0
	for _, frame := range mem.Peek(rm.Key("UA", "0001", "AAA", "Y")).Last() {
		for _, n := range frame {
			inRecord += n
		}
	}
	if inRecord != 12 {
		t.Errorf("the flight's record of demand has %d bookings; want the 12 travellers, and not the group", inRecord)
	}

	// 3 more travellers 2 days out fill the cabin.
	plan, got = sell(3, []Group{skiTour()}, rm.New())
	want.TooLate = 0
	if plan.Groups != want || got.Booked != 20 || got.Spilled != 4 {
		t.Errorf("with 3 more travellers: the groups did %+v, %d booked, %d turned away; want %+v, 20 and 4", plan.Groups, got.Booked, got.Spilled, want)
	}

	// With no group each traveller is sold: 14 of them.
	plan, got = sell(0, nil, rm.New())
	if plan.Groups != (GroupSales{}) || got.Booked != 14 || got.Spilled != 0 || plan.Fares != 14*full {
		t.Errorf("with no group: %+v, %d booked, %d turned away, %d in fares; want none, 14, 0 and %d", plan.Groups, got.Booked, got.Spilled, plan.Fares, 14*full)
	}

	// A group that gives each seat back when its names are due flies
	// nobody and pays nothing. Its 12 seats are held until 30 days out:
	// the traveller of 35 days out is turned away as before, and the 5
	// later ones are sold.
	whole := skiTour()
	whole.Early, whole.Late = 12, 0
	plan, got = sell(0, []Group{whole}, rm.New())
	if want := (GroupSales{Groups: 1, Seats: 12, Early: 12}); plan.Groups != want || got.Booked != 13 || got.Spilled != 1 || plan.Fares != 13*full || plan.Records != 13 {
		t.Errorf("a group that gives each seat back: %+v, %d booked, %d turned away, %d in fares, %d records; want %+v, 13, 1, %d and 13",
			plan.Groups, got.Booked, got.Spilled, plan.Fares, plan.Records, want, 13*full)
	}

	// What is no group of the flight: more seats than the cabin has, a
	// flight that the carrier does not fly, another boarding point, no
	// seats and no fare. A group whose numbers do not add up gives back
	// no more than it holds.
	big, other, board, none, free := skiTour(), skiTour(), skiTour(), skiTour(), skiTour()
	big.Size, other.Flight, board.From, none.Size, free.Fare = 21, "0002", "CCC", 0, 0
	plan, got = sell(0, []Group{big, other, board, none, free}, rm.New())
	if plan.Groups != (GroupSales{}) || got.Booked != 14 {
		t.Errorf("5 groups that the flight cannot hold: %+v, %d booked; want none and 14", plan.Groups, got.Booked)
	}
	odd := skiTour()
	odd.Early, odd.Late = 10, 9
	plan, _ = sell(0, []Group{odd}, rm.New())
	if want := (GroupSales{Groups: 1, Seats: 12, Early: 10, Late: 2, TooLate: 2, Fares: 30000}); plan.Groups != want {
		t.Errorf("a group that gives back 10 and 9 of 12 seats: %+v; want %+v", plan.Groups, want)
	}
	// A group that says it gives back 15 of its 12 seats gives back 12.
	odd.Early, odd.Late = 15, 0
	plan, _ = sell(0, []Group{odd}, rm.New())
	if want := (GroupSales{Groups: 1, Seats: 12, Early: 12}); plan.Groups != want {
		t.Errorf("a group that gives back 15 of 12 seats: %+v; want %+v", plan.Groups, want)
	}
	// A cabin of 20 holds a group of 20, and then nobody else until seats
	// come back: 3 of the 4 travellers of 25 days out, and the traveller
	// of 4 days out.
	all := skiTour()
	all.Size = 20
	plan, got = sell(0, []Group{all}, rm.New())
	if want := (GroupSales{Groups: 1, Seats: 20, Early: 3, Late: 2, TooLate: 1, Passengers: 15, Fares: 255000}); plan.Groups != want || got.Booked != 19 || got.Spilled != 10 {
		t.Errorf("a group of the whole cabin: %+v, %d booked, %d turned away; want %+v, 19 and 10", plan.Groups, got.Booked, got.Spilled, want)
	}
}

// The record of a group at departure. The group SKI TOUR flies 7
// passengers at 150.00 each. Its record has the group's name and size,
// the 7 passengers by name, the service request GRPS with the 7 seats
// and the name, GRPF with the fare basis code, and a ticket for each
// passenger with a coupon of 150.00. The fare basis code is the class
// that the seats are counted in and GRP. That class is the highest class
// whose fare is 150.00 or less. The record was made 100 days before the
// flight, and its tickets were issued when the names were due.
func TestTheRecordOfAGroup(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 20)}}
	tf := tariff.FromManifest(m)
	var mu sync.Mutex
	var recs []*pnr.PNR
	sink := func(_ context.Context, _ string, batch []*pnr.PNR) error {
		mu.Lock()
		recs = append(recs, batch...)
		mu.Unlock()
		return nil
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	o := Options{LoadFactor: 0.82, Seed: 1, Day: day, Tariff: tf, RM: rm.New(),
		Groups: func(string) []Group { return []Group{skiTour()} },
		pool:   func(world.Flight) []drawn { return nil }}
	plan, err := Day(context.Background(), m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 1 || plan.Records != 1 || plan.Passengers != 7 {
		t.Fatalf("%d records were written, and the plan counts %d of %d passengers; want 1 of 7", len(recs), plan.Records, plan.Passengers)
	}
	r := recs[0]
	if r.Group == nil || r.Group.Name != "SKI TOUR 101" || r.Group.Size != 7 || len(r.Passengers) != 7 || r.Unnamed() != 0 {
		t.Fatalf("the record is of the group %+v with %d passengers", r.Group, len(r.Passengers))
	}
	surnames := map[string]bool{}
	for i, p := range r.Passengers {
		surnames[p.Surname] = true
		if p.Ref != i+1 || p.Surname == "" || p.Given == "" || p.Infant || p.Type != pnr.PaxAdult {
			t.Errorf("passenger %d is %+v", i+1, p)
		}
	}
	if len(surnames) < 3 {
		t.Errorf("the 7 passengers have %d surnames: a group is not 1 family", len(surnames))
	}
	sg := r.Segments[0]
	fares := TripFares(tf, "UA", m.Flights[0])
	if own := fares[sg.Class]; own <= 0 || own > 15000 {
		t.Errorf("the group is counted in class %s, whose fare is %d; want a class at 15000 or less", sg.Class, own)
	}
	for class, cents := range fares {
		if cents <= 15000 && cents > fares[sg.Class] {
			t.Errorf("class %s at %d is nearer under the group's fare than class %s at %d", class, cents, sg.Class, fares[sg.Class])
		}
	}
	if len(r.Segments) != 1 || sg.Seats != 7 || sg.Status != "HK" || sg.FareBasis != sg.Class+"GRP" || sg.Brand != "" || sg.FlightNum != "0001" || sg.Board != "AAA" {
		t.Errorf("the segment is %+v", sg)
	}
	found := map[string]pnr.SSR{}
	for _, s := range r.SSRs {
		found[s.Code] = s
	}
	if s := found[pnr.SSRGroup]; s.Count != 7 || s.Text != "SKI TOUR 101" || s.Carrier != "UA" {
		t.Errorf("GRPS is %+v", s)
	}
	if s := found[pnr.SSRGroupFare]; s.Count != 7 || s.Text != sg.Class+"GRP" {
		t.Errorf("GRPF is %+v", s)
	}
	if r.Pricing == nil || r.Pricing.Base != 105000 || r.Pricing.Total != 105000 || len(r.Pricing.Passengers) != 7 || r.Pricing.Passengers[6].Segments[0] != 15000 {
		t.Errorf("the record is priced %+v; want 7 fares of 15000", r.Pricing)
	}
	if len(r.Tickets) != 7 {
		t.Fatalf("%d tickets", len(r.Tickets))
	}
	numbers := map[string]bool{}
	for i, tk := range r.Tickets {
		numbers[tk.Number.Serial] = true
		if tk.PaxRef != i+1 || len(tk.Coupons) != 1 || tk.Coupons[0].Amount != "150.00" || tk.Coupons[0].Status != pnr.CouponOpen || tk.Coupons[0].SegmentRef != 1 {
			t.Errorf("ticket %d is %+v", i+1, tk)
		}
		if got := day.Sub(tk.IssuedAt); got < 29*24*time.Hour || got > 30*24*time.Hour {
			t.Errorf("ticket %d was issued %s before the day; want when the names were due, 30 days out", i+1, got)
		}
	}
	if len(numbers) != 7 {
		t.Errorf("the 7 tickets have %d numbers", len(numbers))
	}
	if got := day.Sub(r.CreatedAt); got < 99*24*time.Hour || got > 100*24*time.Hour {
		t.Errorf("the record was made %s before the day; want 100 days", got)
	}
	if r.Origin.Party != "UA" || r.Origin.Channel != "direct" || r.Status != pnr.StatusTicketed {
		t.Errorf("the record's origin is %+v and its status %s", r.Origin, r.Status)
	}
}
