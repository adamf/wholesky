package loyalty

import (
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
	all.Add(Sales{Members: map[string]int{"member": 3, "gold": 1}, Earned: 4000, Deferred: 3320, Awards: 1, Spent: 18300, AwardRevenue: 15189, Refused: 2, Upgrades: 1})
	all.Add(Sales{Members: map[string]int{"member": 2}, Earned: 1000, Deferred: 830, Upgrades: 2})
	want := Sales{Members: map[string]int{"member": 5, "gold": 1}, Earned: 5000, Deferred: 4150, Awards: 1, Spent: 18300, AwardRevenue: 15189, Refused: 2, Upgrades: 3}
	if !reflect.DeepEqual(all, want) || all.Empty() {
		t.Errorf("the sum is %+v, want %+v", all, want)
	}
	for _, one := range []Sales{{Members: map[string]int{"member": 1}}, {Earned: 1}, {Awards: 1}, {Refused: 1}, {Upgrades: 1}} {
		if one.Empty() {
			t.Errorf("%+v is empty", one)
		}
	}
}
