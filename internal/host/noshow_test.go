package host

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/world"
)

// The fares that a carrier keeps or pays back for passengers who did not
// come. The booking has 3 passengers on 2 flights with a part by land
// between them. Each passenger paid 100 dollars for the first flight and
// 60 for the second, and the third passenger's fare has no amount for the
// second flight.
//
//   - All 3 on both flights: 3 x 10,000 and 2 x 6,000, 42,000 cents.
//   - All 3 on the first flight: 30,000.
//   - 1 of the 3 on the first flight: a third of 30,000, 10,000.
//   - 2 of the 3 on the second flight: 2 thirds of 12,000, 8,000.
//   - No segment named: nothing. A booking with no fares: nothing.
func TestTheFaresOfThePassengersWhoDidNotCome(t *testing.T) {
	rec := &pnr.PNR{
		Segments: []pnr.Segment{
			{Ref: 1, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: "0100"},
			{Ref: 2, Type: pnr.SegmentSurface},
			{Ref: 3, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: "0200"},
		},
		Pricing: &pnr.Pricing{Passengers: []pnr.PassengerPricing{
			{Ref: 1, Segments: []int64{10000, 6000}}, {Ref: 2, Segments: []int64{10000, 6000}}, {Ref: 3, Segments: []int64{10000}},
		}},
	}
	for _, c := range []struct {
		n    int
		refs []int
		want int64
	}{{3, []int{1, 3}, 42000}, {3, []int{1}, 30000}, {1, []int{1}, 10000}, {2, []int{3}, 8000}, {3, nil, 0}, {3, []int{2}, 0}} {
		refs := map[int]bool{}
		for _, r := range c.refs {
			refs[r] = true
		}
		if got := faresOn(rec, c.n, refs); got != c.want {
			t.Errorf("the fares of %d passengers on the segments %v are %d cents, want %d", c.n, c.refs, got, c.want)
		}
	}
	for _, bare := range []*pnr.PNR{{Segments: rec.Segments}, {Segments: rec.Segments, Pricing: &pnr.Pricing{}}} {
		if got := faresOn(bare, 3, map[int]bool{1: true}); got != 0 {
			t.Errorf("a booking with no fares has %d cents, want 0", got)
		}
	}
}

// A fare has a refund when its brand says so, and else when its class is
// filed so. Y has a refund as the tariff files it, and K has none. FLEX
// has a refund and BASIC has none, on any class. MAIN leaves the rule of
// the class. A brand that the carrier's ladder does not have leaves it
// too, and so does any brand at a carrier with no ladder.
func TestAFareHasARefundByItsBrandAndThenByItsClass(t *testing.T) {
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, brands: brand.Default}
	for _, c := range []struct {
		class, code string
		want        bool
	}{{"Y", "", true}, {"K", "", false}, {"K", "FLEX", true}, {"Y", "BASIC", false}, {"Y", "MAIN", true}, {"K", "MAIN", false}, {"K", "NOSUCH", false}, {"Y", "NOSUCH", true}} {
		if got := tn.fareRefunds(pnr.Segment{Carrier: "UA", Class: c.class, Brand: c.code}); got != c.want {
			t.Errorf("a fare in %s of the brand %q has a refund: %v, want %v", c.class, c.code, got, c.want)
		}
	}
	tn.brands = nil
	if tn.fareRefunds(pnr.Segment{Carrier: "UA", Class: "K", Brand: "FLEX"}) {
		t.Error("a carrier with no ladder reads the brand FLEX, want the rule of the class K")
	}
}

// The policy for the later flights of a no-show is 1 of 2, and the default
// is to cancel them. A policy that is neither is refused with the 2, and
// the policy stands as it was.
func TestTheNoShowPolicyIsOneOfTwo(t *testing.T) {
	tn := &Tenant{}
	if got := tn.NoShowPolicy(); got != NoShowCancels || NoShowPolicies()[0] != NoShowCancels {
		t.Fatalf("the policy with none set is %q, and the first of the list is %q; want %q", got, NoShowPolicies()[0], NoShowCancels)
	}
	if err := tn.SetNoShowPolicy(NoShowKeeps); err != nil || tn.NoShowPolicy() != NoShowKeeps {
		t.Fatalf("keep the rest: %v, and the policy is %q", err, tn.NoShowPolicy())
	}
	if err := tn.SetNoShowPolicy("sometimes"); err == nil || !strings.Contains(err.Error(), `no such policy "sometimes": cancel the rest, keep the rest`) || tn.NoShowPolicy() != NoShowKeeps {
		t.Errorf("a policy that is neither: %v, and the policy is %q", err, tn.NoShowPolicy())
	}
	if err := tn.SetNoShowPolicy(NoShowCancels); err != nil || tn.NoShowPolicy() != NoShowCancels {
		t.Errorf("cancel the rest: %v, and the policy is %q", err, tn.NoShowPolicy())
	}
}

// The earlier flights of a booking, for the counter of a later flight.
// The booking holds UA0100 and UA0200 before UA0300, a cancelled UA0150, a
// flight of another carrier, a flight of the day after and a flight that
// UA does not have in its schedule. UA0200 leaves from 2 airports, and the
// booking is on the one from XBB. The counter of UA0300 reads UA0100 from
// XAA in K and UA0200 from XBB in Y, and no other. The counter of UA0100
// reads none: no flight is before it.
func TestTheEarlierFlightsOfABooking(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to}
	}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"},
		flights: []world.Flight{leg("0100", "XAA", "XBB"), leg("0150", "XAA", "XBB"), leg("0200", "XCC", "XBB"), leg("0200", "XBB", "XCC"), leg("0300", "XCC", "XDD"), leg("0400", "XAA", "XBB")}}
	seg := func(ref int, carrier, n, class, from, date, status string) pnr.Segment {
		return pnr.Segment{Ref: ref, Type: pnr.SegmentAir, Carrier: carrier, FlightNum: n, Class: class, Board: from, WireDate: date, Depart: day, Status: status}
	}
	rec := &pnr.PNR{RecordLocator: "EARLY1", Segments: []pnr.Segment{
		seg(1, "UA", "0100", "K", "XAA", "26NOV", "HK"),
		seg(2, "UA", "0150", "K", "XAA", "26NOV", "XX"),
		seg(3, "LH", "0900", "K", "XAA", "26NOV", "HK"),
		seg(4, "UA", "0400", "K", "XAA", "25NOV", "HK"),
		seg(5, "UA", "0999", "K", "XAA", "26NOV", "HK"),
		{Ref: 6, Type: pnr.SegmentSurface},
		seg(7, "UA", "0200", "Y", "XBB", "26NOV", "HK"),
		seg(8, "UA", "0300", "K", "XCC", "26NOV", "HK"),
	}}
	got := tn.earlierLegs(rec, 8, "26NOV")
	if len(got) != 2 || got[0].f.Number != "0100" || got[0].class != "K" || got[1].f.Number != "0200" || got[1].f.From != "XBB" || got[1].class != "Y" {
		t.Errorf("the flights before UA0300 are %+v, want UA0100 from XAA in K and UA0200 from XBB in Y", got)
	}
	if got := tn.earlierLegs(rec, 1, "26NOV"); len(got) != 0 {
		t.Errorf("the flights before UA0100 are %+v, want none", got)
	}
}

// The name list of a flight gives the counter the earlier flights of each
// party. The booking of 2 passengers of 2 surnames holds UA0100 and then
// UA0200. The list of UA0200 has the party under each surname with UA0100
// before it, and the list of UA0100 has no earlier flight for it. A
// booking that holds UA0200 alone has none.
func TestTheNameListGivesTheCounterTheEarlierFlights(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	first := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	second := world.Flight{Carrier: "UA", Number: "0200", From: "XBB", To: "XCC", DepMin: 800, ArrMin: 900}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, Store: store.NewMem(), flights: []world.Flight{first, second}}
	seg := func(ref int, f world.Flight) pnr.Segment {
		return pnr.Segment{Ref: ref, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: f.Number, Class: "K", Board: f.From, Off: f.To, WireDate: "26NOV", Depart: day, Status: "HK", Seats: 2}
	}
	both := &pnr.PNR{RecordLocator: "BOTH01", Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "ONE", Given: "ANN"}, {Ref: 2, Surname: "TWO", Given: "BOB"}},
		Segments:   []pnr.Segment{seg(1, first), seg(2, second)}}
	alone := &pnr.PNR{RecordLocator: "ALONE1", Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "SOLO", Given: "CAL"}}, Segments: []pnr.Segment{seg(1, second)}}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{both, alone}, "fill"); err != nil {
		t.Fatal(err)
	}
	for _, f := range []world.Flight{first, second} {
		if _, _, err := tn.nameItems(ctx, f, day); err != nil {
			t.Fatal(err)
		}
	}
	for _, party := range []string{"BOTH01/ONE", "BOTH01/TWO"} {
		if got := tn.earlierOf(second, party); len(got) != 1 || got[0].f.Number != "0100" {
			t.Errorf("the counter of UA0200 has %+v before it for %s, want UA0100", got, party)
		}
		if got := tn.earlierOf(first, party); len(got) != 0 {
			t.Errorf("the counter of UA0100 has %+v before it for %s, want none", got, party)
		}
	}
	if got := tn.earlierOf(second, "ALONE1/SOLO"); len(got) != 0 {
		t.Errorf("the counter of UA0200 has %+v before it for the booking of UA0200 alone, want none", got)
	}
}

// seatsBack is an inventory that counts the seats that come back to it.
type seatsBack struct {
	mu    sync.Mutex
	seats int
}

func (s *seatsBack) Decide(context.Context, *pnr.PNR, *gateway.Peer) (map[string]string, error) {
	return nil, nil
}

func (s *seatsBack) Release(_ context.Context, sg pnr.Segment, _ string) {
	s.mu.Lock()
	s.seats += sg.Seats
	s.mu.Unlock()
}

// away is a passenger of BA0100 who never came, as the door leaves one.
func away(locator string, ticket int) *dcs.Passenger {
	p := at(locator, ticket, dcs.StatusNoShow)
	p.Party = locator + "/SMITH"
	return p
}

// The process for the passengers who did not come works for the carrier's
// own bookings, and for a party that the carrier did not bring late. BA0100
// leaves, and 5 parties of 1 are not on board. Each holds BA0100 and
// BA0600, with a fare in Y that has a refund.
//
//   - OWN001 did not come: BA0600 is cancelled, the seat comes back, and
//     both coupons are refunded.
//   - LATE01 missed its connection off BA's own late flight. It is no
//     no-show: the booking is as it was.
//   - CODE01 is BA's copy of a booking that another carrier sold under
//     its own number. BA changes nothing, and counts the passenger
//     elsewhere.
//   - GDS001 came over the link from a distribution system: the same.
//   - NOTK01 has no ticket, and the airport has no ticket number for its
//     passenger. The passenger is counted, and BA0600 is cancelled.
//
// MOVED1 is on the airport's list, and its record no longer holds BA0100:
// nothing is done for it.
//
// The door also had a passenger with no booking, whom the list never
// carried: that passenger is nobody's no-show.
func TestTheNoShowProcessIsForTheCarriersOwnBookings(t *testing.T) {
	tn, _ := couponTenant(t)
	ctx := context.Background()
	inv := &seatsBack{}
	tn.Gateway.Responder = inv
	leg := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB"}
	tn.flights = []world.Flight{leg, {Carrier: "BA", Number: "0600", From: "XBB", To: "XCC"}}
	tn.missed = map[string]Missed{"LATE01/SMITH" + "BA" + "0100": {Flight: leg, Pax: 1}}
	for i, loc := range []string{"OWN001", "LATE01", "CODE01", "GDS001", "NOTK01"} {
		booked(t, tn, loc, i+1, "ANN")
	}
	bare, err := tn.Store.GetPNR(ctx, "NOTK01")
	if err != nil {
		t.Fatal(err)
	}
	bare.Tickets = nil
	if err := tn.Store.UpdatePNR(ctx, bare, bare.Version, nil); err != nil {
		t.Fatal(err)
	}
	unticketed := away("NOTK01", 5)
	unticketed.Ticket = ""
	// MOVED1 was on the airport's list, and its record holds another
	// flight in place of BA0100 now: the booking was changed after the
	// list went.
	booked(t, tn, "MOVED1", 6, "ANN")
	moved, err := tn.Store.GetPNR(ctx, "MOVED1")
	if err != nil {
		t.Fatal(err)
	}
	moved.Segments[0].FlightNum = "0102"
	if err := tn.Store.UpdatePNR(ctx, moved, moved.Version, nil); err != nil {
		t.Fatal(err)
	}
	for loc, channel := range map[string]string{"CODE01": "codeshare", "GDS001": "typeb"} {
		rec, err := tn.Store.GetPNR(ctx, loc)
		if err != nil {
			t.Fatal(err)
		}
		rec.Origin.Channel = channel
		if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
			t.Fatal(err)
		}
	}
	walkUp := &dcs.Passenger{Surname: "GOSHOW", Status: dcs.StatusNoShow, Party: "GOSHOW/PAX"}
	fl := &dcs.Flight{Key: ba0100, Passengers: []*dcs.Passenger{away("OWN001", 1), away("LATE01", 2), away("CODE01", 3), away("GDS001", 4), unticketed, away("MOVED1", 6), walkUp}}
	tn.noShows(ctx, leg, fl, nil)
	if got, want := tn.NoShows(), (NoShowCounts{Passengers: 2, Bookings: 2, Cancelled: 2, Seats: 2, Elsewhere: 2}); got != want {
		t.Errorf("the count is %+v\nwant %+v", got, want)
	}
	if inv.seats != 2 {
		t.Errorf("%d seats came back to the inventory, want 2", inv.seats)
	}
	if rec, _ := tn.Store.GetPNR(ctx, "NOTK01"); rec.Segments[1].Status != "XX" {
		t.Errorf("the booking with no ticket holds BA0600 as %s, want it cancelled", rec.Segments[1].Status)
	}
	for loc, want := range map[string]string{"OWN001": "RR", "LATE01": "OO", "CODE01": "OO", "GDS001": "OO", "MOVED1": "OO"} {
		if got, _ := statuses(t, tn, loc); got != want {
			t.Errorf("%s has the coupons %q, want %q", loc, got, want)
		}
	}
}

// The counter of a later flight reads the draw of an earlier flight of the
// booking with the class that the booking holds on that flight. A fare in
// Y has a refund, and 17 in 100 of its travellers stay away. A fare in K
// has none, and 8.5 in 100 stay away. The test takes a party whose own
// number for UA0100 is between the 2 shares: it stays away from UA0100 in
// Y, and would come in K. It comes for UA0200 by that flight's own draw.
//
// The booking holds UA0100 in Y and UA0200 in K. The party is not at the
// counter of UA0200. With UA0100 in K too it is there.
func TestTheDrawOfAnEarlierFlightIsReadWithItsClass(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	first := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	second := world.Flight{Carrier: "UA", Number: "0200", From: "XBB", To: "XCC", DepMin: 800, ArrMin: 900}
	key := ""
	for n := 0; n < 5000 && key == ""; n++ {
		k := "DRAW" + string(rune('A'+n/676%26)) + string(rune('A'+n/26%26)) + string(rune('A'+n%26)) + "/SMITH"
		h := hashOf(k + "UA0100" + day.Format("0102"))
		if staysAway(h, "Y") && !staysAway(h, "K") && !staysAway(hashOf(k+"UA0200"+day.Format("0102")), "K") {
			key = k
		}
	}
	if key == "" {
		t.Fatal("no party of the first 5000 has the draws that the test needs")
	}
	pt := party{key: key, lead: &dcs.Passenger{Class: "K"}}
	for class, comes := range map[string]bool{"Y": false, "K": true} {
		tn := &Tenant{Carrier: world.Carrier{Designator: "UA"},
			legEarlier: map[string]map[string][]earlierLeg{brandKey(second): {key: {{f: first, class: class}}}}}
		if _, _, got, _ := tn.drawn(pt, second, day); got != comes {
			t.Errorf("with UA0100 in %s the party comes for UA0200: %v, want %v", class, got, comes)
		}
	}
	// A party with no earlier flight comes by the flight's own draw.
	if _, _, got, _ := (&Tenant{Carrier: world.Carrier{Designator: "UA"}}).drawn(pt, second, day); !got {
		t.Error("a party with no earlier flight does not come for UA0200, and its own draw has it coming")
	}
}
