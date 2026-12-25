// Package loyalty is a carrier's frequent flyer programme: its members,
// their tiers, the miles that a fare earns, the miles that an award
// costs, and what a mile is in the carrier's accounts. It is also what
// the programme earns: what the miles are worth to a member who chooses
// a fare, and what the carrier's partners pay for the miles that they
// buy.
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

// MileWorth is what a mile is worth to a member who can spend it, in
// cents. Delta's page gives a mile "a value of up to $50 per 5,000
// miles" on a ticket, which is 1 cent.
const MileWorth = 1.0

// Worth is what the miles that a fare earns are worth to the member who
// earns them, in cents: the miles (Earned), at MileWorth, times found.
// found is the share of the members' award wishes that the programme met
// in the days before, from 0 to 1 (Remember): a mile that buys no seat is
// worth nothing. The member has that part of the fare back, so the member
// counts the fare less the worth. It is more for a higher tier, which
// earns more miles for each dollar. It is nothing on a brand that earns
// no miles, and nothing when the members found no award seat.
//
// Delta's page has the miles for each dollar and the value of a mile.
// That the 2 multiply, and that the value falls with the award seats
// that the members found, are the world's own.
func Worth(fareCents int64, t Tier, brand, found float64) int64 {
	found = math.Min(math.Max(found, 0), 1)
	return int64(math.Round(float64(Earned(fareCents, t, brand)) * MileWorth * found))
}

// A programme brings members to the carrier. A carrier's booking windows
// are sold to its own travellers, with no rival in the choice, so the
// members who fly the carrier for its programme are more travellers:
// beside each member who shops the carrier, 1 more member of the same
// tier shops it with a chance. The chance is Pull times the part of a
// fare that the miles are worth to a member of that tier (Worth): for
// each per cent of the fare that the member has back, 2 more members in
// 100 shop the carrier. Pull is the world's own. With the award seats
// that the members found at 0.75, the miles of a member with no standing
// are worth 3.75 per cent of a fare, and 7.5 more members in 100 shop the
// carrier. For Platinum it is 6.75 per cent and 13.5 in 100. When the
// members found no award seat, the programme brings nobody.
const Pull = 2.0

// PullChance is the chance that the programme brings 1 more member of a
// tier beside a member who shops the carrier.
func PullChance(t Tier, found float64) float64 {
	found = math.Min(math.Max(found, 0), 1)
	return Pull * PerDollar(t) * MileWorth / 100 * found
}

// Pulled reports whether a carrier's programme brings 1 more member
// beside a member who shops the carrier, from the member's own number,
// and gives that member a number of its own: a member of the same tier,
// on leisure and so on business too. A member who is brought at some
// memory is brought at each higher one.
func Pulled(carrier string, of uint64, found float64) (uint64, bool) {
	tier := TierOf(Number(carrier, of))
	if unit(of, 0x27d4eb2f165667c5) >= PullChance(tier, found) {
		return 0, false
	}
	for n := of*0x9e3779b97f4a7c15 + 1; ; n++ {
		if IsMember(n, false) && TierOf(Number(carrier, n)) == tier {
			return n, true
		}
	}
}

// The members of a programme remember the award seats that they found.
// The memory is 1 number for each carrier: the share of the members'
// award wishes that were met, from 0 to 1. A world starts with
// FoundAtStart. After each day the number moves 1 part in MemoryDays of
// the way to the share of that day. Both numbers are the world's own.
// With 3 days, a carrier that closes its award seats has 2 parts in 3 of
// its members' memory after 1 day and 1 part in 5 after 4.
const (
	FoundAtStart = 0.75
	MemoryDays   = 3
)

// Remember is the members' memory after a day on which wanted members
// wanted an award and refused of them found no award seat. A day on which
// no member wanted an award leaves the memory as it was.
func Remember(found float64, wanted, refused int) float64 {
	if wanted <= 0 {
		return found
	}
	met := float64(wanted-min(max(refused, 0), wanted)) / float64(wanted)
	return found + (met-found)/MemoryDays
}

// A carrier sells miles to its partners: a bank buys them for the
// customers of the card that has the carrier's name, and the customers
// earn them on what they spend. The partners pay cash. A part of the
// cash is revenue at once, for the use of the carrier's name and its
// list of members. The other part is deferred, as the miles that members
// earn on fares are: it is revenue when the miles are spent on a seat.
//
// The annual reports for 2025 have the figures. Delta had 8.0 billion
// dollars of "total cash sales from marketing agreements related to our
// loyalty program" beside 51.8 billion of passenger revenue, and 3.4
// billion of it was revenue of the year "as miles are delivered".
// American had "cash payments from co-branded credit card and other
// partners" of 6.2 billion beside 49.6 billion, and 3.5 billion of
// "loyalty revenue - marketing services". The cash is 15.5 and 12.5 per
// cent of the passenger revenue, and the part that is revenue at once is
// 42 and 57 per cent of the cash. United's report for 2024 has 2.9
// billion of such revenue beside 51.8 billion.
//
// The world has no bank and no card. PartnerShare is the cash that the
// partners pay for each dollar of the members' own travel, when the
// members found each award seat that they wanted: the members are the
// bank's customers, and a mile that buys no seat sells no card. It is the
// world's own, and it is set so that the cash of a carrier with its
// default award seats is about 12 per cent of the revenue of its
// flights. PartnerNow is
// the part of the cash that is revenue at once: a half, between Delta's
// part and American's.
const (
	PartnerShare = 0.85
	PartnerNow   = 0.5
)

// Partners is what a carrier's partners pay for miles on a day, in cents:
// the cash, the part of it that is revenue at once, and the part that is
// deferred. travelCents is the fare value of the members' own travel on
// the day (Sales.Travel), and found is the members' memory of the award
// seats that they found.
func Partners(travelCents int64, found float64) (cash, now, deferred int64) {
	found = math.Min(math.Max(found, 0), 1)
	cash = int64(math.Round(float64(max(travelCents, 0)) * PartnerShare * found))
	now = int64(math.Round(float64(cash) * PartnerNow))
	return cash, now, cash - now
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
	// Wanted is the members who wanted an award in the main cabin, and
	// Refused those of them who found no award seat on sale. Upgrades is
	// the members moved into a higher cabin at the airport.
	Wanted   int `json:"awards_wanted"`
	Refused  int `json:"awards_refused"`
	Upgrades int `json:"upgrades"`
	// Pulled is the members booked whom the programme brought to the
	// carrier (Pulled). They are in Members.
	Pulled int `json:"members_pulled"`
	// Travel is the fare value of the members' own travel, in cents: the
	// fare of each member's own seat, and for an award the market's
	// lowest regular fare.
	Travel int64 `json:"members_travel"`
	// PartnerCash is what the carrier's partners paid for the miles that
	// they bought, in cents. PartnerRevenue is the part of it that is
	// revenue at once. PartnerDeferred is the other part: it is a
	// liability, and it is revenue when the miles are spent on a seat.
	PartnerCash     int64 `json:"partner_cash"`
	PartnerRevenue  int64 `json:"partner_revenue"`
	PartnerDeferred int64 `json:"partner_deferred"`
}

// Sell has the partners buy the miles of a flight or a day: it sets the
// cash, the revenue and the deferred part from the members' travel and
// the members' memory (Partners).
func (s *Sales) Sell(found float64) {
	s.PartnerCash, s.PartnerRevenue, s.PartnerDeferred = Partners(s.Travel, found)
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
	s.Wanted, s.Refused, s.Upgrades, s.Pulled = s.Wanted+o.Wanted, s.Refused+o.Refused, s.Upgrades+o.Upgrades, s.Pulled+o.Pulled
	s.Travel += o.Travel
	s.PartnerCash, s.PartnerRevenue, s.PartnerDeferred = s.PartnerCash+o.PartnerCash, s.PartnerRevenue+o.PartnerRevenue, s.PartnerDeferred+o.PartnerDeferred
}

// Empty reports whether nothing was counted.
func (s Sales) Empty() bool {
	return len(s.Members) == 0 && s.Earned == 0 && s.Awards == 0 && s.Refused == 0 && s.Upgrades == 0
}
