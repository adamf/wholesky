package fill

import (
	"context"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/market"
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
// miles, which are 30,378 cents. 4 members wanted an award, and 2 of them
// found none. The fare value of the members' own travel is 4 fares of
// 228.00 and 2 award seats at 183.00: 1,278.00. No memory of the members
// is given, so the miles are worth nothing in the choice, and the
// partners buy none.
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
	want := loyalty.Sales{Members: map[string]int{"member": 5, "silver": 1}, Earned: 5016, Deferred: 4163, Awards: 2, Spent: 36600, AwardRevenue: 30378, Wanted: 4, Refused: 2, Travel: 127800}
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
	// With each seat open the 4 have awards: 5 seats. The members' own
	// travel is the member's own seat of each award, 4 at 183.00, and the
	// 2 members' fares.
	plan, _ = sell(100, nil)
	if plan.Loyalty.Awards != 5 || plan.Loyalty.Refused != 0 || plan.Fares != 3*22800 || plan.Loyalty.Spent != 5*18300 || plan.Loyalty.Earned != 1140+1596 || plan.Loyalty.Travel != 4*18300+2*22800 {
		t.Errorf("with each seat open: %+v, %d in fares; want 5 award seats, 3 fares, 2,736 miles earned and travel of 1,188.00", plan.Loyalty, plan.Fares)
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

// aloneNeed is the number of a traveller on leisure who is a member of
// United's programme with the tier given, who wants an award or does not,
// and who brings no other member, whatever the members remember. nth
// chooses among the numbers that fit, from 0.
func aloneNeed(t *testing.T, tier loyalty.Tier, wants bool, nth int) uint64 {
	t.Helper()
	for u := uint64(1); u < 5_000_000; u++ {
		if !loyalty.IsMember(u, false) || loyalty.WantsAward(u) != wants || loyalty.TierOf(loyalty.Number("UA", u)) != tier {
			continue
		}
		if _, brings := loyalty.Pulled("UA", u, 1); brings {
			continue
		}
		if nth == 0 {
			return u
		}
		nth--
	}
	t.Fatal("no such member in 5,000,000")
	return 0
}

// bringer is the number of a member of United's programme on leisure,
// with no standing, no wish for an award and no wish for a seat chosen in
// advance, who brings 1 more member when the members remember found.
// more is the member who is brought, and wants says whether that member
// wants an award.
func bringer(t *testing.T, found float64, wants bool) (of, more uint64) {
	t.Helper()
	for u := uint64(1); u < 5_000_000; u++ {
		if !loyalty.IsMember(u, false) || loyalty.WantsAward(u) || loyalty.TierOf(loyalty.Number("UA", u)) != loyalty.Member || extras.For("UA").WantsSeat(u) {
			continue
		}
		if more, ok := loyalty.Pulled("UA", u, found); ok && loyalty.WantsAward(more) == wants {
			return u, more
		}
	}
	t.Fatal("no member in 5,000,000 brings such a member")
	return 0, 0
}

// seatless is the number of a traveller who is no member and wants no
// seat chosen in advance. The traveller's number is one that brings a
// member when it is a member's and the members remember 6 award wishes
// in 10: a traveller who is no member brings nobody.
func seatless(t *testing.T) uint64 {
	t.Helper()
	for _, u := range strangerNeeds(t, 2000) {
		if _, brings := loyalty.Pulled("UA", u, 0.6); brings && !extras.For("UA").WantsSeat(u) {
			return u
		}
	}
	t.Fatal("none of 2,000 travellers who are no members fits")
	return 0
}

// What the programme earns in a booking window, worked by hand.
//
// The flight has 100 seats and sells class K at 228.00, 20 days out. The
// market's lowest regular fare is 183.00. The carrier opens 1 in 100 of
// the main cabin to awards: 1 seat. The members remember that 6 award
// wishes in 10 were met, so a mile is worth 0.6 cents to a member. No
// member here brings another. Each traveller is alone. In order:
//
//  1. A member with no standing, who pays 222.00 at the most. K earns
//     1,140 miles, which are worth 6.84. 228.00 less 6.84 is 221.16: the
//     member buys K.
//  2. A traveller who is no member and pays 222.00 at the most: 228.00
//     is too much.
//  3. A Silver member, who pays 219.00 at the most. K earns 1,596 miles,
//     worth 9.576, and so 9.58. 228.00 less 9.58 is 218.42: buys K.
//  4. A member with no standing, who pays 219.00 at the most: 221.16 is
//     too much.
//  5. A member who wants an award and has the 1 award seat: 18,300
//     miles, which are 15,189 cents in the accounts. The fare value of
//     the seat is 183.00.
//  6. A member who wants an award and finds none. Buys K, and earns
//     1,140 miles.
//
// So 4 seats are held: 3 fares of 228.00 and 1 award. The members earned
// 1,140 + 1,596 + 1,140 = 3,876 miles, which are 946 + 1,325 + 946 =
// 3,217 cents. 2 members wanted an award and 1 found none. The members'
// own travel is 3 x 228.00 + 183.00 = 867.00. The partners pay 867.00 x
// 0.85 x 0.6 = 442.17. A half is 221.085: 221.09 is revenue at once and
// 221.08 is deferred.
//
// When the members remember each wish met, a mile is worth 1 cent:
// traveller 4 has 11.40 back, and 216.60 is under 219.00. 4 fares are
// sold, the travel is 1,095.00, and the partners pay 930.75: 465.38 at
// once and 465.37 deferred.
//
// With no memory given, the miles are worth nothing in the choice.
// Travellers 1, 3 and 4 buy nothing: 1 fare and 1 award. The travel is
// 411.00, and the partners buy nothing.
func TestWhatTheProgrammeEarnsInABookingWindow(t *testing.T) {
	who := func(need uint64, most int64) drawn {
		d := someone(20, 0.9)
		d.need = need
		if most > 0 {
			d.t.Most = most
		}
		return d
	}
	plain, plain2, silver := aloneNeed(t, loyalty.Member, false, 0), aloneNeed(t, loyalty.Member, false, 1), aloneNeed(t, loyalty.Silver, false, 0)
	a1, a2 := aloneNeed(t, loyalty.Member, true, 0), aloneNeed(t, loyalty.Member, true, 1)
	pool := map[string][]drawn{"0001": {who(plain, 22200), who(strangerNeed(t), 22200), who(silver, 21900), who(plain2, 21900), who(a1, 0), who(a2, 0)}}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	sell := func(found float64, change func(o *Options)) (Plan, Result) {
		plan, each := handSold(t, m, rm.New(), pool, func(o *Options) {
			o.Tariff, o.Rules = threeFares(), nil
			o.Awards = func(string) int { return 1 }
			if found >= 0 {
				o.Found = func(carrier string) float64 {
					if carrier != "UA" {
						t.Errorf("the memory of the members of %s was asked for", carrier)
					}
					return found
				}
			}
			if change != nil {
				change(o)
			}
		})
		return plan, each["0001"]
	}
	plan, got := sell(0.6, nil)
	want := loyalty.Sales{Members: map[string]int{"member": 3, "silver": 1}, Earned: 3876, Deferred: 3217, Awards: 1, Spent: 18300, AwardRevenue: 15189, Wanted: 2, Refused: 1,
		Travel: 86700, PartnerCash: 44217, PartnerRevenue: 22109, PartnerDeferred: 22108}
	if !reflect.DeepEqual(plan.Loyalty, want) || !reflect.DeepEqual(got.Loyalty, want) {
		t.Errorf("at 0.6 the programme did %+v, and on the flight %+v; want %+v", plan.Loyalty, got.Loyalty, want)
	}
	if plan.Sold != 4 || plan.Fares != 3*22800 || got.Booked != 4 || got.Spilled != 0 {
		t.Errorf("at 0.6 the day has %d seats sold for %d cents, %d booked and %d turned away by a limit; want 4, 68400, 4 and 0", plan.Sold, plan.Fares, got.Booked, got.Spilled)
	}
	plan, _ = sell(1, nil)
	want = loyalty.Sales{Members: map[string]int{"member": 4, "silver": 1}, Earned: 5016, Deferred: 4163, Awards: 1, Spent: 18300, AwardRevenue: 15189, Wanted: 2, Refused: 1,
		Travel: 109500, PartnerCash: 93075, PartnerRevenue: 46538, PartnerDeferred: 46537}
	if !reflect.DeepEqual(plan.Loyalty, want) || plan.Fares != 4*22800 {
		t.Errorf("at 1 the programme did %+v with %d in fares; want %+v and 91200", plan.Loyalty, plan.Fares, want)
	}
	plan, _ = sell(-1, nil)
	want = loyalty.Sales{Members: map[string]int{"member": 2}, Earned: 1140, Deferred: 946, Awards: 1, Spent: 18300, AwardRevenue: 15189, Wanted: 2, Refused: 1, Travel: 41100}
	if !reflect.DeepEqual(plan.Loyalty, want) || plan.Fares != 22800 {
		t.Errorf("with no memory the programme did %+v with %d in fares; want %+v and 22800", plan.Loyalty, plan.Fares, want)
	}

	// The miles of a brand. With the ladder at -0.2 and 1.75, Basic on K
	// is 191.00 and earns nothing, and Main is 228.00. A change costs the
	// member 30.00. Basic allows no change, which costs the member 2
	// times that: 251.00 in all. Main has a change fee: 258.00 in all.
	// With no memory the member buys Basic. When the members remember
	// each wish met, Main's 1,140 miles are worth 11.40, Main is 246.60
	// in all, and the member buys Main.
	quiet := plain
	for n := 1; extras.For("UA").WantsSeat(quiet); n++ {
		// The member wants no seat chosen in advance, so that Basic costs
		// the member no seat fee.
		quiet = aloneNeed(t, loyalty.Member, false, n)
	}
	choosy := who(quiet, 0)
	choosy.t.ChangeCost = 3000
	pool = map[string][]drawn{"0001": {choosy}}
	ladder := func(o *Options) { o.Brands = func(string) brand.Ladder { return laddered(-0.2, 1.75) } }
	if plan, _ = sell(-1, ladder); plan.Brands["BASIC"].Seats != 1 || plan.Brands["BASIC"].Fares != 19100 || plan.Loyalty.Earned != 0 {
		t.Errorf("with no memory the member bought %+v and earned %d miles; want Basic at 191.00 and none", plan.Brands, plan.Loyalty.Earned)
	}
	if plan, _ = sell(1, ladder); plan.Brands["MAIN"].Seats != 1 || plan.Brands["MAIN"].Fares != 22800 || plan.Loyalty.Earned != 1140 {
		t.Errorf("at 1 the member bought %+v and earned %d miles; want Main at 228.00 and 1,140", plan.Brands, plan.Loyalty.Earned)
	}
}

// The members whom the programme brings to a booking window, worked by
// hand.
//
// The flight has 100 seats and sells class K at 228.00, 20 days out. The
// members remember that 6 award wishes in 10 were met. The flight's
// travellers are a member with no standing, who brings 1 more member at
// that memory, and a traveller who is no member. Each pays any fare.
//
//   - 3 seats are sold: the member's, that of the member who is brought,
//     and the other traveller's. 2 members are booked, 1 of them brought.
//     Each earns 1,140 miles. Their travel is 456.00, and the partners
//     pay 456.00 x 0.85 x 0.6 = 232.56: 116.28 at once.
//   - When the members remember no award seat, the programme brings
//     nobody: 2 seats.
//   - A member who is brought and wants an award has the award seat: 2
//     fares and 1 award, and the travel is 228.00 + 183.00.
//
// A member who is brought came for the miles, and buys no fare that
// earns none. With the ladder at -0.2 and 1.75, Basic on K is 191.00 and
// earns nothing. The member and the other traveller buy Basic. The
// member who is brought buys Main at 228.00, and earns 1,140 miles. The
// travel is 191.00 + 228.00 = 419.00, and the partners pay 213.69:
// 106.845 at once, and so 106.85, and 106.84 deferred. When each of the 2
// members pays 200.00 at the most, the member buys Basic, and the member
// who is brought buys nothing: Main is 228.00 less 6.84.
func TestTheMembersThatTheProgrammeBringsToABookingWindow(t *testing.T) {
	who := func(need uint64, most int64) drawn {
		d := someone(20, 0.9)
		d.need = need
		if most > 0 {
			d.t.Most = most
		}
		return d
	}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100)}}
	sell := func(pool []drawn, found float64, change func(o *Options)) Plan {
		plan, _ := handSold(t, m, rm.New(), map[string][]drawn{"0001": pool}, func(o *Options) {
			o.Tariff, o.Rules = threeFares(), nil
			o.Awards = func(string) int { return 1 }
			o.Found = func(string) float64 { return found }
			if change != nil {
				change(o)
			}
		})
		return plan
	}
	member, more := bringer(t, 0.6, false)
	if loyalty.TierOf(loyalty.Number("UA", more)) != loyalty.Member || !loyalty.IsMember(more, false) {
		t.Fatalf("the member who is brought, %d, is not a member with no standing", more)
	}
	pool := []drawn{who(member, 0), who(seatless(t), 0)}
	plan := sell(pool, 0.6, nil)
	want := loyalty.Sales{Members: map[string]int{"member": 2}, Earned: 2280, Deferred: 1892, Pulled: 1, Travel: 45600, PartnerCash: 23256, PartnerRevenue: 11628, PartnerDeferred: 11628}
	if !reflect.DeepEqual(plan.Loyalty, want) || plan.Sold != 3 || plan.Fares != 3*22800 {
		t.Errorf("at 0.6 the programme did %+v, with %d seats for %d cents; want %+v, 3 and 68400", plan.Loyalty, plan.Sold, plan.Fares, want)
	}
	if plan = sell(pool, 0, nil); plan.Sold != 2 || plan.Loyalty.Pulled != 0 || plan.Loyalty.Members["member"] != 1 {
		t.Errorf("when the members remember no award seat: %d seats, %+v; want 2 seats and nobody brought", plan.Sold, plan.Loyalty)
	}
	// A member who is brought and wants an award.
	wisher, _ := bringer(t, 0.6, true)
	plan = sell([]drawn{who(wisher, 0), who(strangerNeed(t), 0)}, 0.6, nil)
	if plan.Loyalty.Pulled != 1 || plan.Loyalty.Awards != 1 || plan.Loyalty.Wanted != 1 || plan.Loyalty.Refused != 0 || plan.Loyalty.Travel != 22800+18300 || plan.Fares != 2*22800 || plan.Sold != 3 {
		t.Errorf("a member who is brought and wants an award: %+v, %d seats for %d cents; want 1 brought with 1 award, and 2 fares", plan.Loyalty, plan.Sold, plan.Fares)
	}
	// The brands.
	ladder := func(o *Options) { o.Brands = func(string) brand.Ladder { return laddered(-0.2, 1.75) } }
	plan = sell(pool, 0.6, ladder)
	wantBrands := map[string]BrandSales{"BASIC": {Seats: 2, Fares: 38200}, "MAIN": {Seats: 1, Fares: 22800}}
	want = loyalty.Sales{Members: map[string]int{"member": 2}, Earned: 1140, Deferred: 946, Pulled: 1, Travel: 41900, PartnerCash: 21369, PartnerRevenue: 10685, PartnerDeferred: 10684}
	if !reflect.DeepEqual(plan.Brands, wantBrands) || !reflect.DeepEqual(plan.Loyalty, want) {
		t.Errorf("with brands the 3 bought %+v and the programme did %+v; want %+v and %+v", plan.Brands, plan.Loyalty, wantBrands, want)
	}
	plan = sell([]drawn{who(member, 20000), who(seatless(t), 0)}, 0.6, ladder)
	if plan.Brands["BASIC"].Seats != 2 || plan.Brands["MAIN"].Seats != 0 || plan.Loyalty.Pulled != 0 || plan.Sold != 2 {
		t.Errorf("when the 2 members pay 200.00 at the most they bought %+v, %d seats, %d brought; want 2 in Basic and nobody brought", plan.Brands, plan.Sold, plan.Loyalty.Pulled)
	}
	// A traveller on business who is a member on business alone, and no
	// member on leisure, brings a member too: 2 seats, and 1 brought.
	// Each of the 2 pays 222.00 at the most, and each buys K at 228.00
	// less the 6.84 that its miles are worth to a member.
	var onBusiness uint64
	for u := uint64(1); onBusiness == 0; u++ {
		if u > 5_000_000 {
			t.Fatal("no member on business alone in 5,000,000 brings a member")
		}
		if !loyalty.IsMember(u, true) || loyalty.IsMember(u, false) || loyalty.WantsAward(u) {
			continue
		}
		if more, ok := loyalty.Pulled("UA", u, 0.6); ok && !loyalty.WantsAward(more) {
			onBusiness = u
		}
	}
	trip := who(onBusiness, 22200)
	trip.t.Kind = market.Business
	if plan = sell([]drawn{trip}, 0.6, nil); plan.Sold != 2 || plan.Loyalty.Pulled != 1 {
		t.Errorf("a member on business alone: %d seats and %d brought; want 2 and 1", plan.Sold, plan.Loyalty.Pulled)
	}
}

// A member whom a limit turns away, worked by hand. The members remember
// that 6 award wishes in 10 were met, so the 1,140 miles of class K at
// 228.00 are worth 6.84: K is 221.16 to a member with no standing.
//
// The first flight has 100 seats, and the carrier sells full fare alone:
// class K is closed. A member who pays 222.00 at the most would buy K,
// so the limit turned the member away. A traveller who is no member and
// pays 222.00 would not buy K at 228.00: nobody turned that one away.
//
// The second flight has 10 seats, and 10 travellers who pay any fare
// fill it. The same member and the same other traveller come after
// them. The full aircraft turned the member away, and not the other.
//
// With no memory given, K is 228.00 to the member too, and no limit
// turned anyone away.
func TestAMemberWhomALimitTurnsAway(t *testing.T) {
	who := func(need uint64, most int64) drawn {
		d := someone(20, 0.9)
		d.need = need
		if most > 0 {
			d.t.Most = most
		}
		return d
	}
	plain, stranger := aloneNeed(t, loyalty.Member, false, 0), strangerNeed(t)
	full := []drawn{}
	for _, u := range strangerNeeds(t, 10) {
		full = append(full, who(u, 0))
	}
	pool := map[string][]drawn{
		"0001": {who(plain, 22200), who(stranger, 22200)},
		"0002": append(full, who(plain, 22200), who(stranger, 22200)),
	}
	m := &world.Manifest{Flights: []world.Flight{flight("0001", "AAA", "BBB", 8*60, 10*60, 100), flight("0002", "CCC", "DDD", 9*60, 11*60, 10)}}
	fares := threeFares()
	for _, f := range threeFares().Filed {
		f.Origin, f.Destination = "CCC", "DDD"
		fares.Filed = append(fares.Filed, f)
	}
	sell := func(found float64) (Plan, map[string]Result) {
		return handSold(t, m, rm.New(), pool, func(o *Options) {
			o.Tariff = fares
			o.Awards = func(string) int { return 0 }
			if found >= 0 {
				o.Found = func(string) float64 { return found }
			}
		})
	}
	plan, each := sell(0.6)
	if each["0001"].Spilled != 1 || each["0001"].Booked != 0 || each["0002"].Spilled != 1 || each["0002"].Booked != 10 || plan.Spilled != 2 {
		t.Errorf("at 0.6 the limits turned away %d on the first flight (%d booked) and %d on the second (%d booked), %d in all; want 1, 0, 1, 10 and 2",
			each["0001"].Spilled, each["0001"].Booked, each["0002"].Spilled, each["0002"].Booked, plan.Spilled)
	}
	plan, each = sell(-1)
	if plan.Spilled != 0 || each["0002"].Booked != 10 {
		t.Errorf("with no memory the limits turned away %d, and the second flight has %d booked; want 0 and 10", plan.Spilled, each["0002"].Booked)
	}
}
