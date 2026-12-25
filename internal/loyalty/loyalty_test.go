package loyalty

import (
	"math"
	"reflect"
	"sort"
	"testing"
)

// The tier of a member is from the dollars of the member's year: 5,000
// for Silver, 10,000 for Gold and 15,000 for Platinum. A dollar under a
// tier is the tier below.
func TestTheTierOfAYearsSpend(t *testing.T) {
	for spend, want := range map[int64]Tier{0: Member, 4999: Member, 5000: Silver, 9999: Silver, 10000: Gold, 14999: Gold, 15000: Platinum, 28000: Platinum} {
		if got := TierFor(spend); got != want {
			t.Errorf("a member who spends %d a year is %s, want %s", spend, got, want)
		}
	}
	if TierOf("") != Member {
		t.Error("no number has a tier")
	}
	names := []string{}
	for _, tier := range Tiers {
		names = append(names, tier.String())
	}
	if !reflect.DeepEqual(names, []string{"member", "silver", "gold", "platinum"}) {
		t.Errorf("the tiers are %v", names)
	}
}

// The miles of a fare, worked by hand.
//
//   - A member with no standing earns 5 miles a dollar: 1,000 on 200.00.
//   - Silver earns 7: 1,400. Platinum earns 9: 1,800.
//   - Gold earns 8, and a flexible brand multiplies by 1.4: 200 x 8 x
//     1.4 = 2,240.
//   - A basic brand multiplies by 0: nothing, for each tier.
//   - 123.45 at 5 is 617.25, and so 617. At 7 it is 864.15, and so 864.
//   - 99.99 at 9 and 1.4 is 1,259.874, and so 1,260.
//
// An award seat costs 100 miles for each dollar of the fare: 18,300 for
// 183.00. A mile is 0.83 cents in the accounts: 1,000 miles are 8.30, and
// the 18,300 are 151.89.
func TestTheMilesOfAFare(t *testing.T) {
	for _, c := range []struct {
		fare  int64
		tier  Tier
		brand float64
		want  int64
	}{
		{20000, Member, 1, 1000}, {20000, Silver, 1, 1400}, {20000, Platinum, 1, 1800}, {20000, Gold, 1.4, 2240},
		{20000, Member, 0, 0}, {20000, Platinum, 0, 0}, {12345, Member, 1, 617}, {12345, Silver, 1, 864}, {9999, Platinum, 1.4, 1260},
		{0, Gold, 1, 0}, {-500, Gold, 1, 0}, {20000, Gold, 1, 1600},
	} {
		if got := Earned(c.fare, c.tier, c.brand); got != c.want {
			t.Errorf("a fare of %d cents earns a %s member %d miles on a brand of %.1f, want %d", c.fare, c.tier, got, c.brand, c.want)
		}
	}
	for fare, want := range map[int64]int64{18300: 18300, 1: 1, 0: 0, -100: 0} {
		if got := AwardMiles(fare); got != want {
			t.Errorf("an award for a fare of %d cents costs %d miles, want %d", fare, got, want)
		}
	}
	for miles, want := range map[int64]int64{1000: 830, 18300: 15189, 1: 1, 0: 0, 100: 83, 2: 2, 3: 2} {
		if got := Deferred(miles); got != want {
			t.Errorf("%d miles are %d cents in the accounts, want %d", miles, got, want)
		}
	}
}

// A member's number is the carrier's code and 9 digits. The same number
// has the same year's spend. Of 100,000 members about 8 in 100 have
// standing: the median spend is 1,200 dollars, and each tier has fewer
// members than the tier below it.
func TestTheMembersOfAProgramme(t *testing.T) {
	if a, b := Number("UA", 123), Number("UA", 1234567890123); a != "UA000000123" || b != "UA567890123" {
		t.Errorf("the numbers are %s and %s", a, b)
	}
	by := map[Tier]int{}
	var spends []int64
	for i := uint64(0); i < 100000; i++ {
		n := Number("UA", i*7919+1)
		if SpendOf(n) != SpendOf(n) || TierOf(n) != TierFor(SpendOf(n)) {
			t.Fatalf("%s has 2 spends or 2 tiers", n)
		}
		by[TierOf(n)]++
		spends = append(spends, SpendOf(n))
	}
	sort.Slice(spends, func(i, j int) bool { return spends[i] < spends[j] })
	if median := spends[len(spends)/2]; median < 1150 || median > 1250 {
		t.Errorf("the median spend is %d dollars, want about 1,200", median)
	}
	standing := by[Silver] + by[Gold] + by[Platinum]
	if standing < 7000 || standing > 8500 || !(by[Silver] > by[Gold] && by[Gold] > by[Platinum] && by[Platinum] > 300) {
		t.Errorf("of 100,000 members %d have standing: %d silver, %d gold, %d platinum; want about 7,700, and fewer in each higher tier", standing, by[Silver], by[Gold], by[Platinum])
	}
	// Another carrier's member with the same digits has another year.
	same := 0
	for i := uint64(1); i <= 1000; i++ {
		if SpendOf(Number("UA", i)) == SpendOf(Number("DL", i)) {
			same++
		}
	}
	if same > 20 {
		t.Errorf("%d of 1,000 numbers have the same spend at 2 carriers", same)
	}
}

// Who is a member, and who wants an award. Of 100,000 travellers on
// leisure 25 in 100 are members, and of those on business 65 in 100. Of
// the members 30 in 100 want to pay for the trip with miles, and so do 30
// in 100 of the others: the 2 draws are apart.
func TestWhoIsAMemberAndWhoWantsAnAward(t *testing.T) {
	leisure, business, wishes, both := 0, 0, 0, 0
	const n = 100000
	for i := uint64(0); i < n; i++ {
		of := i*0x9e3779b97f4a7c15 + 12345
		if IsMember(of, false) {
			leisure++
			if WantsAward(of) {
				both++
			}
		}
		if IsMember(of, true) {
			business++
		}
		if !IsMember(of, true) && IsMember(of, false) {
			t.Fatalf("traveller %d is a member on leisure and not on business", of)
		}
		if WantsAward(of) {
			wishes++
		}
	}
	if leisure < 24400 || leisure > 25600 || business < 64400 || business > 65600 {
		t.Errorf("of 100,000 travellers %d are members on leisure and %d on business; want about 25,000 and 65,000", leisure, business)
	}
	if wishes < 29400 || wishes > 30600 {
		t.Errorf("%d of 100,000 want an award, want about 30,000", wishes)
	}
	if share := float64(both) / float64(leisure); share < 0.28 || share > 0.32 {
		t.Errorf("%.3f of the members want an award, want about 0.30", share)
	}
}

// What 2 flights' counts add up to.
func TestTheSalesOfAProgrammeAddUp(t *testing.T) {
	var all Sales
	if !all.Empty() {
		t.Error("a count of nothing is not empty")
	}
	all.Add(Sales{Members: map[string]int{"member": 3, "gold": 1}, Earned: 4000, Deferred: 3320, Awards: 1, Spent: 18300, AwardRevenue: 15189, Wanted: 3, Refused: 2, Upgrades: 1,
		Pulled: 1, Travel: 86700, PartnerCash: 44217, PartnerRevenue: 22109, PartnerDeferred: 22108})
	all.Add(Sales{Members: map[string]int{"member": 2}, Earned: 1000, Deferred: 830, Wanted: 1, Upgrades: 2, Pulled: 2, Travel: 13300, PartnerCash: 783, PartnerRevenue: 392, PartnerDeferred: 391})
	want := Sales{Members: map[string]int{"member": 5, "gold": 1}, Earned: 5000, Deferred: 4150, Awards: 1, Spent: 18300, AwardRevenue: 15189, Wanted: 4, Refused: 2, Upgrades: 3,
		Pulled: 3, Travel: 100000, PartnerCash: 45000, PartnerRevenue: 22501, PartnerDeferred: 22499}
	if !reflect.DeepEqual(all, want) || all.Empty() {
		t.Errorf("the sum is %+v, want %+v", all, want)
	}
	for _, one := range []Sales{{Members: map[string]int{"member": 1}}, {Earned: 1}, {Awards: 1}, {Refused: 1}, {Upgrades: 1}} {
		if one.Empty() {
			t.Errorf("%+v is empty", one)
		}
	}
}

// What the miles of a fare are worth to a member, worked by hand. A mile
// is worth 1 cent to a member who can spend it, times the share of the
// members' award wishes that were met.
//
//   - A member with no standing earns 1,000 miles on 200.00. With each
//     wish met they are worth 10.00. With 3 wishes in 4 met they are
//     worth 7.50.
//   - Silver earns 1,400. With 1 wish in 2 met they are worth 7.00.
//   - Gold on a flexible brand earns 2,240. With 1 wish in 4 met they
//     are worth 5.60.
//   - A basic brand earns nothing, so it is worth nothing to Platinum.
//   - With no wish met the miles are worth nothing.
//   - A memory over 1 is 1, and one under 0 is 0.
//   - 617 miles at 0.75 are 462.75 cents, and so 463.
//   - 1,140 miles on 228.00 at 0.5 are 5.70.
func TestWhatTheMilesAreWorthToAMember(t *testing.T) {
	for _, c := range []struct {
		fare  int64
		tier  Tier
		brand float64
		found float64
		want  int64
	}{
		{20000, Member, 1, 1, 1000}, {20000, Member, 1, 0.75, 750}, {20000, Silver, 1, 0.5, 700}, {20000, Gold, 1.4, 0.25, 560},
		{20000, Platinum, 0, 1, 0}, {20000, Member, 1, 0, 0}, {20000, Member, 1, 1.5, 1000}, {20000, Member, 1, -0.5, 0},
		{12345, Member, 1, 0.75, 463}, {22800, Member, 1, 0.5, 570},
	} {
		if got := Worth(c.fare, c.tier, c.brand, c.found); got != c.want {
			t.Errorf("the miles of %d cents are worth %d cents to a %s member on a brand of %.1f with %.2f of the wishes met, want %d", c.fare, got, c.tier, c.brand, c.found, c.want)
		}
	}
}

// What the members remember, worked by hand. The memory moves 1 part in
// 3 of the way to the day's share of award wishes that were met.
//
//   - From 0.75, a day with 6 wishes in 10 met: 0.75 - 0.15 / 3 = 0.70.
//   - From 0.75, a day with none of 10 met: 0.50. The next such day:
//     0.3333. After 4 such days: 0.75 x 16 / 81 = 0.1481.
//   - A day on which no member wanted an award leaves 0.40 at 0.40.
//   - 9 refused of 5 is 5 of 5: from 0.60 to 0.40. Fewer than none
//     refused is none: from 0.40 to 0.60.
//   - From nothing, a day with each of 8 met: 0.3333.
func TestWhatTheMembersRemember(t *testing.T) {
	for _, c := range []struct {
		found           float64
		wanted, refused int
		want            float64
	}{
		{0.75, 10, 4, 0.70}, {0.75, 10, 10, 0.50}, {0.50, 10, 10, 1.0 / 3}, {0.40, 0, 0, 0.40}, {0.40, 0, 3, 0.40}, {0.40, -2, 0, 0.40},
		{0.60, 5, 9, 0.40}, {0.40, 5, -2, 0.60}, {0, 8, 0, 1.0 / 3},
	} {
		// The test is written so that a memory that is no number fails.
		if got := Remember(c.found, c.wanted, c.refused); !(math.Abs(got-c.want) <= 1e-9) {
			t.Errorf("from %.4f, a day with %d wishes and %d refused leaves %.4f, want %.4f", c.found, c.wanted, c.refused, got, c.want)
		}
	}
	found := FoundAtStart
	for day := 0; day < 4; day++ {
		found = Remember(found, 7, 7)
	}
	if math.Abs(found-0.75*16/81) > 1e-9 || FoundAtStart != 0.75 || MemoryDays != 3 {
		t.Errorf("after 4 days with no award seat the members remember %.4f, want 0.1481", found)
	}
}

// What the partners pay, worked by hand. The partners pay 85 cents for
// each dollar of the members' own travel, times the share of the award
// wishes that the members found met. A half of the cash is revenue at
// once, and the other part is deferred.
//
//   - Travel of 1,000.00 with 1 wish in 2 met: 425.00 of cash, 212.50
//     at once and 212.50 deferred.
//   - Travel of 867.00 with 6 wishes in 10 met: 867 x 0.85 x 0.6 =
//     442.17. A half is 221.085: 221.09 at once, and 221.08 deferred.
//   - Travel of 123.45 with 1 in 2: 52.46625, and so 52.47. A half is
//     26.235: 26.24 at once and 26.23 deferred.
//   - With no wish met the partners buy nothing. Travel under nothing is
//     nothing. A memory over 1 is 1: 850.00 for 1,000.00.
func TestWhatThePartnersPay(t *testing.T) {
	for _, c := range []struct {
		travel              int64
		found               float64
		cash, now, deferred int64
	}{
		{100000, 0.5, 42500, 21250, 21250}, {86700, 0.6, 44217, 22109, 22108}, {12345, 0.5, 5247, 2624, 2623},
		{100000, 0, 0, 0, 0}, {-500, 1, 0, 0, 0}, {100000, 2, 85000, 42500, 42500}, {100000, -1, 0, 0, 0},
	} {
		cash, now, deferred := Partners(c.travel, c.found)
		if cash != c.cash || now != c.now || deferred != c.deferred {
			t.Errorf("for travel of %d cents with %.2f of the wishes met the partners pay %d, %d at once and %d deferred; want %d, %d and %d", c.travel, c.found, cash, now, deferred, c.cash, c.now, c.deferred)
		}
	}
	day := Sales{Travel: 86700, Earned: 5}
	day.Sell(0.6)
	if want := (Sales{Travel: 86700, Earned: 5, PartnerCash: 44217, PartnerRevenue: 22109, PartnerDeferred: 22108}); !reflect.DeepEqual(day, want) {
		t.Errorf("the day's miles sold are %+v, want %+v", day, want)
	}
}

// The members whom a programme brings, worked by hand and counted. The
// chance that 1 more member shops the carrier beside a member is 2 times
// the part of a fare that the miles are worth.
//
//   - No standing, 3 wishes in 4 met: 2 x 5 x 0.01 x 0.75 = 0.075.
//   - Platinum, the same: 2 x 9 x 0.01 x 0.75 = 0.135.
//   - Silver with each wish met: 0.14. Gold with 1 in 2: 0.08.
//   - With no wish met the chance is nothing, and a memory over 1 is 1.
//
// Of 100,000 members on leisure about 92 in 100 have no standing, so at
// 0.75 about 7.7 in 100 bring a member. The member who is brought is
// another member, of the same tier, and is a member on leisure and so on
// business too. A member who brings one at 0.5 brings the same one at
// 0.75, and none brings one at 0.
func TestTheMembersThatAProgrammeBrings(t *testing.T) {
	for _, c := range []struct {
		tier  Tier
		found float64
		want  float64
	}{{Member, 0.75, 0.075}, {Platinum, 0.75, 0.135}, {Silver, 1, 0.14}, {Gold, 0.5, 0.08}, {Gold, 0, 0}, {Member, 2, 0.10}, {Member, -1, 0}} {
		if got := PullChance(c.tier, c.found); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("a %s member brings another with the chance %.4f at %.2f, want %.4f", c.tier, got, c.found, c.want)
		}
	}
	members, brought, atHalf, standing := 0, 0, 0, 0
	for i := uint64(1); members < 100000; i++ {
		of := i*0x9e3779b97f4a7c15 + 7
		if !IsMember(of, false) {
			continue
		}
		members++
		if _, ok := Pulled("UA", of, 0); ok {
			t.Fatalf("member %d brings a member when no award wish was met", of)
		}
		more, ok := Pulled("UA", of, 0.75)
		half, okHalf := Pulled("UA", of, 0.5)
		if okHalf {
			atHalf++
			if !ok || half != more {
				t.Fatalf("member %d brings %d at 0.5 and %d (%v) at 0.75", of, half, more, ok)
			}
		}
		if !ok {
			continue
		}
		brought++
		tier := TierOf(Number("UA", of))
		if more == of || !IsMember(more, false) || !IsMember(more, true) || TierOf(Number("UA", more)) != tier {
			t.Fatalf("member %d, %s, brings %d, who is a member: %v, and %s", of, tier, more, IsMember(more, false), TierOf(Number("UA", more)))
		}
		if tier != Member {
			standing++
		}
	}
	if brought < 7200 || brought > 8200 || atHalf < 4700 || atHalf > 5600 || standing < 600 || standing > 1100 {
		t.Errorf("of 100,000 members %d bring a member at 0.75 and %d at 0.5, and %d of those brought at 0.75 have standing; want about 7,700, 5,150 and 830", brought, atHalf, standing)
	}
}
