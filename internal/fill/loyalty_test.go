package fill

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// memberNeed is the number of a traveller on leisure who is a member of
// United's programme with the tier given, and who wants an award or does
// not. nth chooses among the numbers that fit, from 0.
func memberNeed(t *testing.T, tier loyalty.Tier, wants bool, nth int) uint64 {
	t.Helper()
	for u := uint64(1); u < 5_000_000; u++ {
		if loyalty.IsMember(u, false) && loyalty.WantsAward(u) == wants && loyalty.TierOf(loyalty.Number("UA", u)) == tier {
			if nth == 0 {
				return u
			}
			nth--
		}
	}
	t.Fatal("no such member in 5,000,000")
	return 0
}

// strangerNeed is the number of a traveller who is no member.
func strangerNeed(t *testing.T) uint64 { return strangerNeeds(t, 1)[0] }

// strangerNeeds is the numbers of n travellers who are no members.
func strangerNeeds(t *testing.T, n int) []uint64 {
	t.Helper()
	var out []uint64
	for u := uint64(1); u < 10000 && len(out) < n; u++ {
		if !loyalty.IsMember(u, false) {
			out = append(out, u)
		}
	}
	if len(out) < n {
		t.Fatal("too few travellers in 10,000 are no members")
	}
	return out
}

// The frequent flyer programme in a booking window, worked by hand.
//
// The flight has 100 seats and sells class K at 228.00, 20 days out. The
// market's lowest regular fare is 183.00. The carrier opens 2 in 100 of
// the main cabin to awards: 2 seats. The travellers, in order:
//
//  1. A member with no standing, who wants no award. Buys K. 228 dollars
//     at 5 miles are 1,140 miles, which are 946.20 cents in the accounts,
//     and so 946.
//  2. A Silver member, who wants no award. Buys K. 228 at 7 miles are
//     1,596 miles, and 1,324.68 cents, and so 1,325.
//  3. A traveller who is no member. Buys K, and earns nothing.
//  4. A member who wants an award, alone. The flight has 2 award seats:
//     the member has 1 for 18,300 miles, which are 15,189 cents in the
//     accounts. No fare is paid.
//  5. A member who wants an award, with 1 other passenger. 1 award seat
//     is left and the party needs 2: no award. The 2 buy K, and the
//     member earns 1,140 miles on the member's own fare.
//  6. A member who wants an award, alone: the last award seat.
//  7. A member who wants an award, alone: none is left. Buys K and earns
//     1,140 miles.
//
// So 8 seats are held: 6 fares of 228.00 and 2 awards. 6 members have a
// seat, 1 of them Silver. The members earned 1,140 x 3 + 1,596 = 5,016
// miles, which are 946 x 3 + 1,325 = 4,163 cents. The awards cost 36,600
// miles, which are 30,378 cents. 2 members who wanted an award found
// none.
//
// With no programme the same travellers buy 8 fares, and nothing is
// counted.
func TestTheProgrammeInABookingWindow(t *testing.T) {
	who := func(need uint64, party int) drawn {
		d := someone(20, 0.9)
		d.need, d.t.Party = need, party
		return d
	}
	plain, silver := memberNeed(t, loyalty.Member, false, 0), memberNeed(t, loyalty.Silver, false, 0)
	a1, a2, a3, a4 := memberNeed(t, loyalty.Member, true, 0), memberNeed(t, loyalty.Member, true, 1), memberNeed(t, loyalty.Member, true, 2), memberNeed(t, loyalty.Member, true, 3)
	pool := map[string][]drawn{"0001": {who(plain, 1), who(silver, 1), who(strangerNeed(t), 1), who(a1, 1), who(a2, 2), who(a3, 1), who(a4, 1)}}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	sell := func(open int, change func(o *Options)) (Plan, Result) {
		plan, each := handSold(t, m, rm.New(), pool, func(o *Options) {
			o.Tariff, o.Rules = threeFares(), nil
			if open >= 0 {
				o.Awards = func(carrier string) int {
					if carrier != "UA" {
						t.Errorf("the awards of %s were asked for", carrier)
					}
					return open
				}
			}
			if change != nil {
				change(o)
			}
		})
		return plan, each["0001"]
	}
	plan, got := sell(2, nil)
	want := loyalty.Sales{Members: map[string]int{"member": 5, "silver": 1}, Earned: 5016, Deferred: 4163, Awards: 2, Spent: 36600, AwardRevenue: 30378, Refused: 2}
	if !reflect.DeepEqual(plan.Loyalty, want) || !reflect.DeepEqual(got.Loyalty, want) {
		t.Errorf("the programme did %+v, and on the flight %+v; want %+v", plan.Loyalty, got.Loyalty, want)
	}
	if plan.Sold != 8 || plan.Fares != 6*22800 || got.Booked != 8 || got.Fares != 6*22800 || plan.Records != 7 || plan.Passengers != 8 {
		t.Errorf("the day has %d seats sold for %d cents, %d booked on the flight for %d, %d records of %d passengers; want 8, 136800, 8, 136800, 7 and 8",
			plan.Sold, plan.Fares, got.Booked, got.Fares, plan.Records, plan.Passengers)
	}
	// The awards are in the lowest class with a fare, and the fares in K.
	if plan.Classes["K"] != 6 || plan.Classes["V"] != 2 {
		t.Errorf("the seats by class are %v; want 6 in K and 2 awards in V", plan.Classes)
	}

	// With no award seat open each member who wants one buys a fare.
	plan, _ = sell(0, nil)
	if plan.Loyalty.Awards != 0 || plan.Loyalty.Refused != 4 || plan.Fares != 8*22800 || plan.Loyalty.Earned != 5016+2*1140 || plan.Loyalty.Members["member"] != 5 {
		t.Errorf("with no award seat: %+v, %d in fares; want no award, 4 refused, 8 fares and 7,296 miles", plan.Loyalty, plan.Fares)
	}
	// With each seat open the 4 have awards: 5 seats.
	plan, _ = sell(100, nil)
	if plan.Loyalty.Awards != 5 || plan.Loyalty.Refused != 0 || plan.Fares != 3*22800 || plan.Loyalty.Spent != 5*18300 || plan.Loyalty.Earned != 1140+1596 {
		t.Errorf("with each seat open: %+v, %d in fares; want 5 award seats, 3 fares and 2,736 miles earned", plan.Loyalty, plan.Fares)
	}
	// With no programme nothing is counted, and 8 fares are sold.
	plan, got = sell(-1, nil)
	if !plan.Loyalty.Empty() || !got.Loyalty.Empty() || plan.Fares != 8*22800 || plan.Sold != 8 {
		t.Errorf("with no programme: %+v, %d seats for %d", plan.Loyalty, plan.Sold, plan.Fares)
	}

	// A brand multiplies the miles. With the ladder at -0.2 and 1.75,
	// Basic on K is 191.00 and earns nothing, Main is 228.00, and Flex is
	// 548.00 and earns 1.4 times: 548 x 5 x 1.4 = 3,836 miles.
	//   - A member who puts no cost on anything buys Basic: no miles.
	//   - A member for whom a change costs 50.00 buys Main: 1,140 miles.
	//   - A Silver member for whom no refund and a change cost 200.00 each
	//     buys Flex: 548 x 7 x 1.4 = 5,370.4 miles, and so 5,370.
	main, flex := who(memberNeed(t, loyalty.Member, false, 1), 1), who(silver, 1)
	main.t.ChangeCost = 5000
	flex.t.ChangeCost, flex.t.NonRefundableCost = 20000, 20000
	pool = map[string][]drawn{"0001": {who(plain, 1), main, flex}}
	plan, _ = sell(2, func(o *Options) { o.Brands = func(string) brand.Ladder { return laddered(-0.2, 1.75) } })
	wantBrands := map[string]BrandSales{"BASIC": {Seats: 1, Fares: 19100}, "MAIN": {Seats: 1, Fares: 22800}, "FLEX": {Seats: 1, Fares: 54800}}
	if !reflect.DeepEqual(plan.Brands, wantBrands) {
		t.Fatalf("the 3 members bought %+v; want %+v", plan.Brands, wantBrands)
	}
	if plan.Loyalty.Earned != 1140+5370 || plan.Loyalty.Deferred != 946+4457 || plan.Loyalty.Members["member"] != 2 || plan.Loyalty.Members["silver"] != 1 {
		t.Errorf("by brand the members earned %+v; want 6,510 miles and 5,403 cents", plan.Loyalty)
	}
	// A member on business is a member too: 65 in 100 are.
	if !loyalty.IsMember(plain, true) {
		t.Error("a member on leisure is no member on business")
	}
}

// The records of the programme. A member who buys a fare has the number
// on the record's first adult and a request FQTV for the carrier. A
// member with an award has a record with no fare, a request FQTR, the
// fare basis code of an award and a remark with the miles. A traveller
// who is no member has no number: with a programme the fill gives a
// number to its members alone.
func TestTheRecordsOfTheProgramme(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	who := func(need uint64) drawn {
		d := someone(20, 0.9)
		d.need = need
		return d
	}
	paying, flying, strangers := memberNeed(t, loyalty.Silver, false, 0), memberNeed(t, loyalty.Member, true, 0), strangerNeeds(t, 12)
	var mu sync.Mutex
	var recs []*pnr.PNR
	sink := func(_ context.Context, _ string, batch []*pnr.PNR) error {
		mu.Lock()
		recs = append(recs, batch...)
		mu.Unlock()
		return nil
	}
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: threeFares(), RM: rm.New(),
		Awards: func(string) int { return 10 },
		pool: func(world.Flight) []drawn {
			out := []drawn{who(paying), who(flying)}
			for _, u := range strangers {
				out = append(out, who(u))
			}
			return out
		}}
	plan, err := Day(context.Background(), m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 14 || plan.Records != 14 || plan.Loyalty.Awards != 1 {
		t.Fatalf("%d records, the plan counts %d and %d awards; want 14, 14 and 1", len(recs), plan.Records, plan.Loyalty.Awards)
	}
	by := map[string]*pnr.PNR{}
	plain := 0
	for _, r := range recs {
		kind := "stranger"
		for _, s := range r.SSRs {
			switch s.Code {
			case pnr.SSRFrequentFlyer:
				kind = "fare"
			case pnr.SSRRedemption:
				kind = "award"
			}
		}
		by[kind] = r
		if kind == "stranger" {
			// With a programme the fill gives a number to its members
			// alone: none of the 12 has one.
			plain++
			for _, p := range r.Passengers {
				if len(p.FrequentFlyer) != 0 {
					t.Errorf("a traveller who is no member has the numbers %v", p.FrequentFlyer)
				}
			}
		}
	}
	if plain != 12 {
		t.Fatalf("%d records are of no member, want 12", plain)
	}
	if len(by) != 3 {
		t.Fatalf("the records are %d kinds, want a fare, an award and a stranger's", len(by))
	}
	number := func(need uint64) (string, string) {
		n := loyalty.Number("UA", need)
		return "UA:" + n[2:], n
	}
	fare := by["fare"]
	kept, text := number(paying)
	if got := fare.Passengers[0].FrequentFlyer; len(got) != 1 || got[0] != kept {
		t.Errorf("the member who paid a fare has the numbers %v, want %s", got, kept)
	}
	for _, s := range fare.SSRs {
		if s.Code == pnr.SSRFrequentFlyer && (s.Text != text || s.PaxRef != 1 || s.Carrier != "UA" || s.Count != 1) {
			t.Errorf("the member's request is %+v, want %s for passenger 1", s, text)
		}
	}
	if fare.Pricing == nil || fare.Pricing.Base != 22800 || fare.Segments[0].Class != "K" {
		t.Errorf("the member's fare is %+v in class %s; want 22800 in K", fare.Pricing, fare.Segments[0].Class)
	}
	award := by["award"]
	kept, text = number(flying)
	if got := award.Passengers[0].FrequentFlyer; len(got) != 1 || got[0] != kept {
		t.Errorf("the member with an award has the numbers %v, want %s", got, kept)
	}
	sg := award.Segments[0]
	if sg.Class != "V" || sg.FareBasis != "VAWD" || sg.Brand != "" || sg.Seats != 1 {
		t.Errorf("the award's segment is in class %s on %s with %d seats; want V, VAWD and 1", sg.Class, sg.FareBasis, sg.Seats)
	}
	if award.Pricing == nil || award.Pricing.Base != 0 || award.Pricing.Total != 0 || len(award.Pricing.Passengers) != 1 || award.Pricing.Passengers[0].Segments[0] != 0 || award.Pricing.Passengers[0].Bases[0] != "VAWD" {
		t.Errorf("the award is priced %+v; want nothing", award.Pricing)
	}
	if c := award.Tickets[0].Coupons[0]; c.Amount != "0.00" || c.Status != pnr.CouponOpen {
		t.Errorf("the award's coupon is %+v", c)
	}
	remark, requests := false, 0
	for _, r := range award.Remarks {
		remark = remark || r.Text == "AWARD 18300 MILES A PASSENGER"
		if len(r.Text) >= 14 && r.Text[:14] == "FARE AS CHOSEN" {
			t.Errorf("the award has the remark %q", r.Text)
		}
	}
	for _, s := range award.SSRs {
		if pnr.IsFrequentFlyerSSR(s.Code) {
			requests++
			if s.Code != pnr.SSRRedemption || s.Text != text || s.PaxRef != 1 {
				t.Errorf("the award's request is %+v, want FQTR %s for passenger 1", s, text)
			}
		}
	}
	if !remark || requests != 1 {
		t.Errorf("the award has the remarks %+v and %d frequent flyer requests", award.Remarks, requests)
	}
	if got := by["stranger"].Passengers[0].FrequentFlyer; len(got) != 0 {
		t.Errorf("a traveller who is no member has the numbers %v", got)
	}
}
