// Package loyalty is a carrier's frequent flyer programme: its members,
// their tiers, the miles that a fare earns, the miles that an award
// costs, and what a mile is in the carrier's accounts.
//
// What the carriers' own pages and reports say is in docs/business.md
// with the page that each rule was read on. Each number that is not from
// such a page is the world's own, and the comment on it says so.
package loyalty

import (
	"fmt"
	"hash/fnv"
	"math"
)

// Tier is a member's standing in a programme.
type Tier int

// The tiers, the lowest first. A member with no standing is Member.
// Delta's programme has 4 tiers with standing. The world has 3: Delta's
// highest, at 28,000 dollars a year, is not built.
const (
	Member Tier = iota
	Silver
	Gold
	Platinum
)

// Tiers is each tier, the lowest first.
var Tiers = []Tier{Member, Silver, Gold, Platinum}

func (t Tier) String() string {
	switch t {
	case Silver:
		return "silver"
	case Gold:
		return "gold"
	case Platinum:
		return "platinum"
	}
	return "member"
}

// The dollars that a member spends with the carrier in a year for each
// tier. They are those of Delta's page for 2027: Silver 5,000, Gold
// 10,000 and Platinum 15,000.
const (
	SilverSpend   = 5000
	GoldSpend     = 10000
	PlatinumSpend = 15000
)

// The world flies 1 day again and again, so a member has no year of
// flights to count. Each member has a year's spend with the carrier,
// drawn from the member's number: MedianSpend dollars times e to the
// power of a standard normal draw times SpendSpread. Both numbers are the
// world's own. They give standing to about 8 members in 100. A magazine
// page of 2007 gave 5 in 100 at American and 15 in 100 at United.
const (
	MedianSpend = 1200
	SpendSpread = 1.0
)

// Number is a member's number in a carrier's programme: the carrier's
// code and 9 digits, made from a number of the member's own.
func Number(carrier string, of uint64) string {
	return fmt.Sprintf("%s%09d", carrier, of%1_000_000_000)
}

// draw is a number from 0 up to 1 made from a member's number and a
// salt.
func draw(number string, salt uint64) float64 {
	h := fnv.New64a()
	h.Write([]byte(number))
	return unit(h.Sum64(), salt)
}

// SpendOf is the dollars that a member spends with the carrier in a
// year. The same number gives the same spend.
func SpendOf(number string) int64 {
	// A standard normal draw from 2 uniform ones, by Box and Muller.
	z := math.Sqrt(-2*math.Log(draw(number, 0x8cb92ba72f3d8dd7))) * math.Cos(2*math.Pi*draw(number, 0x165667b19e3779f9))
	return int64(MedianSpend * math.Exp(SpendSpread*z))
}

// TierFor is the tier of a member who spends an amount of dollars in a
// year.
func TierFor(spend int64) Tier {
	switch {
	case spend >= PlatinumSpend:
		return Platinum
	case spend >= GoldSpend:
		return Gold
	case spend >= SilverSpend:
		return Silver
	}
	return Member
}

// TierOf is a member's tier, from the member's number. A number of no
// member has no tier.
func TierOf(number string) Tier {
	if number == "" {
		return Member
	}
	return TierFor(SpendOf(number))
}

// PerDollar is the miles that a member of a tier earns for each dollar of
// a fare. Delta's page has 5 for a member, 7 for Silver, 8 for Gold and 9
// for Platinum.
func PerDollar(t Tier) float64 {
	switch t {
	case Silver:
		return 7
	case Gold:
		return 8
	case Platinum:
		return 9
	}
	return 5
}

// Earned is the miles that a member earns on a fare: the dollars of the
// fare, times the miles for each dollar of the member's tier, times the
// multiplier of the fare's brand. A basic brand has the multiplier 0 and
// earns nothing. The product of the tier and the brand is the world's
// own: Delta's page gives each rate alone.
func Earned(fareCents int64, t Tier, brand float64) int64 {
	if fareCents <= 0 || brand <= 0 {
		return 0
	}
	return int64(math.Round(float64(fareCents) / 100 * PerDollar(t) * brand))
}

// AwardMiles is the miles that an award seat costs: 100 for each dollar
// of the fare that the member does not pay. Delta's page gives a mile "a
// value of up to $50 per 5,000 miles", which is 1 cent.
func AwardMiles(fareCents int64) int64 {
	return max(fareCents, 0)
}

// DeferredPerMile is what a mile is in a carrier's accounts, in cents:
// the revenue that the carrier defers when a member earns the mile, and
// has when the member spends it. Delta's annual report for 2007 has
// "deferred revenue equal to $0.0083 for each mile".
const DeferredPerMile = 0.83

// Deferred is what an amount of miles is in the carrier's accounts, in
// cents.
func Deferred(miles int64) int64 {
	return int64(math.Round(float64(miles) * DeferredPerMile))
}

// The share of the travellers who are members of the carrier's programme:
// 25 in 100 of those on leisure and 65 in 100 of those on business. They
// are the shares of the traveller model (internal/market, Join), which
// are estimates.
const (
	LeisureMembers  = 0.25
	BusinessMembers = 0.65
)

// AwardWish is the share of a member's trips that the member wants to
// pay for with miles. The world's own. With the members above it is
// about 1 trip in 10 of all travellers. Delta's annual report for 2025
// has 12 % of its revenue miles from award travel, and United's and
// American's have 9 %.
const AwardWish = 0.30

// AwardSeats is the default share of the main cabin of each flight that
// a carrier opens to awards, in per cent, and AwardSeatsMost the most
// that the lever sets. The world's own. Delta's page says "Awards are
// subject to capacity controls."
const (
	AwardSeats     = 8
	AwardSeatsMost = 30
)

// IsMember reports whether a traveller is a member of the carrier's
// programme, from a number of the traveller's own.
func IsMember(of uint64, business bool) bool {
	share := LeisureMembers
	if business {
		share = BusinessMembers
	}
	return unit(of, 0x9e3779b97f4a7c15) < share
}

// WantsAward reports whether a member wants to pay for this trip with
// miles, from a number of the traveller's own.
func WantsAward(of uint64) bool {
	return unit(of, 0xc2b2ae3d27d4eb4f) < AwardWish
}

// unit is a number from 0 up to 1 made from a traveller's number and a
// salt.
func unit(of, salt uint64) float64 {
	x := of ^ salt
	x ^= x >> 33
	x *= 0xff51afd7ed558ccd
	x ^= x >> 33
	x *= 0xc4ceb9fe1a85ec53
	x ^= x >> 33
	return (float64(x>>11) + 0.5) / (1 << 53)
}

// Sales is what a programme did on a flight, for a carrier or on a day.
type Sales struct {
	// Members is the member passengers booked at departure by tier, with
	// a fare or with an award.
	Members map[string]int `json:"members,omitempty"`
	// Earned is the miles that the members earned on their fares, and
	// Deferred what those miles are in the carrier's accounts, in cents.
	Earned   int64 `json:"miles_earned"`
	Deferred int64 `json:"deferred"`
	// Awards is the seats booked with miles. Spent is the miles that they
	// cost, and AwardRevenue what those miles are in the carrier's
	// accounts when the seats are flown, in cents.
	Awards       int   `json:"awards"`
	Spent        int64 `json:"miles_spent"`
	AwardRevenue int64 `json:"award_revenue"`
	// Refused is the members who wanted an award and found no award seat
	// on sale. Upgrades is the members moved into a higher cabin at the
	// airport.
	Refused  int `json:"awards_refused"`
	Upgrades int `json:"upgrades"`
}

// Add adds another count to this one.
func (s *Sales) Add(o Sales) {
	for tier, n := range o.Members {
		if s.Members == nil {
			s.Members = map[string]int{}
		}
		s.Members[tier] += n
	}
	s.Earned, s.Deferred = s.Earned+o.Earned, s.Deferred+o.Deferred
	s.Awards, s.Spent, s.AwardRevenue = s.Awards+o.Awards, s.Spent+o.Spent, s.AwardRevenue+o.AwardRevenue
	s.Refused, s.Upgrades = s.Refused+o.Refused, s.Upgrades+o.Upgrades
}

// Empty reports whether nothing was counted.
func (s Sales) Empty() bool {
	return len(s.Members) == 0 && s.Earned == 0 && s.Awards == 0 && s.Refused == 0 && s.Upgrades == 0
}
