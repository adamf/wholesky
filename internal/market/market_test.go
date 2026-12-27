package market

import (
	"math"
	"math/rand"
	"testing"
)

// Willingness to pay, against the table the PODS formula gives: of
// leisure travellers 42 in 100 will pay 1.25 times the lowest fare, 18
// will pay 1.5 times and 3 twice; of business travellers all will pay
// twice, 93 three times, 81 four times and half 7.5 times.
func TestWillingnessToPay(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	const base = 20000
	n := map[Kind]int{}
	pay := map[Kind]map[float64]int{Leisure: {}, Business: {}}
	for i := 0; i < 200000; i++ {
		tr := Draw(rng, base, Mix{Business: 0.5, Leisure: [4]float64{1}, Corporate: [4]float64{1}})
		if tr.Cabin != "" {
			t.Fatal("a market with no premium share drew a front-cabin traveller")
		}
		n[tr.Kind]++
		for _, m := range []float64{1.25, 1.5, 2, 3, 4, 7.5} {
			if float64(tr.Most) >= m*base {
				pay[tr.Kind][m]++
			}
		}
	}
	for _, c := range []struct {
		k    Kind
		m    float64
		want float64
	}{{Leisure, 1.25, 0.42}, {Leisure, 1.5, 0.18}, {Leisure, 2, 0.03}, {Business, 2, 1.00}, {Business, 3, 0.93}, {Business, 4, 0.81}, {Business, 7.5, 0.50}} {
		got := float64(pay[c.k][c.m]) / float64(n[c.k])
		if math.Abs(got-c.want) > 0.012 {
			t.Errorf("%v travellers who will pay %.2f times the lowest fare: %.3f, the formula gives %.2f", c.k, c.m, got, c.want)
		}
	}
}

// The PODS example structure: Y 800, M 400, B 300, Q 200, with M wanting
// a Saturday night, B that and a change fee, Q those and no refund. The
// model's coefficients were tuned so that business travellers on average
// rank them Y, M, B, Q and leisure travellers Q, B, M, Y, with
// generalised costs of 800, 850, 900, 950 and 800, 750, 700, 650.
func TestRestrictionsSortTheTravellers(t *testing.T) {
	rng := rand.New(rand.NewSource(2))
	offers := []Offer{
		{Price: 80000, Refundable: true},
		{Price: 40000, Refundable: true, SaturdayNight: true},
		{Price: 30000, Refundable: true, SaturdayNight: true, ChangeFee: true},
		{Price: 20000, SaturdayNight: true, ChangeFee: true},
	}
	sum := map[Kind][4]float64{}
	n := map[Kind]float64{}
	for i := 0; i < 100000; i++ {
		tr := Draw(rng, 20000, Mix{Business: 0.5, Leisure: [4]float64{1}, Corporate: [4]float64{1}})
		// The traveller who does not want the Saturday night, with money
		// no object, at the hour they like, in their own channel.
		tr.SaturdayNight, tr.Most, tr.HourCost, tr.Channel = false, 1<<40, 0, ""
		s := sum[tr.Kind]
		for k, o := range offers {
			c, _ := tr.Cost(o)
			s[k] += float64(c) / 100
		}
		sum[tr.Kind] = s
		n[tr.Kind]++
	}
	want := map[Kind][4]float64{Business: {800, 850, 900, 950}, Leisure: {800, 750, 700, 650}}
	for k, s := range sum {
		for i := range s {
			if got := s[i] / n[k]; math.Abs(got-want[k][i]) > 6 {
				t.Errorf("%v: generalised cost of fare %d is %.0f, PODS gives %.0f", k, i+1, got, want[k][i])
			}
		}
	}
}

// Leisure travellers book early and business travellers late: half of
// business demand arrives inside two weeks and five in six leisure
// travellers have booked by then.
func TestBookingCurves(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	inside := map[Kind]int{}
	n := map[Kind]int{}
	for i := 0; i < 100000; i++ {
		tr := Draw(rng, 20000, MixFor("North America", false))
		n[tr.Kind]++
		if tr.Lead < 14 {
			inside[tr.Kind]++
		}
		if tr.Lead < 0 || tr.Lead > 160 {
			t.Fatalf("lead of %d days", tr.Lead)
		}
	}
	if b := float64(inside[Business]) / float64(n[Business]); b < 0.45 || b > 0.55 {
		t.Errorf("business travellers booking inside two weeks: %.2f", b)
	}
	if l := float64(inside[Leisure]) / float64(n[Leisure]); l < 0.13 || l > 0.21 {
		t.Errorf("leisure travellers booking inside two weeks: %.2f", l)
	}
	if share := float64(n[Business]) / float64(n[Business]+n[Leisure]); math.Abs(share-0.30) > 0.01 {
		t.Errorf("business share %.2f", share)
	}
}

// A traveller takes the offer that costs them least in all. A cut on one
// carrier wins leisure travellers from the other and few business
// travellers; the business traveller pays more for the nonstop at the
// right hour; and an offer over what a traveller will pay is not an
// offer.
func TestChoice(t *testing.T) {
	rng := rand.New(rand.NewSource(4))
	take := func(aPrice, bPrice int64) (leisureA, businessA float64) {
		var la, ln, ba, bn float64
		for i := 0; i < 40000; i++ {
			tr := Draw(rng, 20000, MixFor("Europe", false))
			tr.Channel = Direct
			offers := []Offer{
				{Carriers: []string{"AA"}, Price: aPrice, Depart: 9 * 60, Channel: Direct},
				{Carriers: []string{"BB"}, Price: bPrice, Depart: 15 * 60, Channel: Direct},
			}
			pick := tr.Choose(offers)
			if pick < 0 {
				continue
			}
			if tr.Kind == Leisure {
				ln++
				if pick == 0 {
					la++
				}
			} else {
				bn++
				if pick == 0 {
					ba++
				}
			}
		}
		return la / ln, ba / bn
	}
	evenL, evenB := take(22000, 22000)
	cutL, cutB := take(22000, 19800) // B cuts ten per cent
	if evenL < 0.35 || evenL > 0.65 {
		t.Errorf("at the same fare the two carriers split leisure travellers %.2f", evenL)
	}
	if evenL-cutL < 0.15 {
		t.Errorf("a ten per cent cut moved leisure travellers from %.2f to %.2f", evenL, cutL)
	}
	if evenB-cutB > evenL-cutL {
		t.Errorf("the cut moved business travellers (%.2f to %.2f) more than leisure travellers (%.2f to %.2f)", evenB, cutB, evenL, cutL)
	}

	b := Traveller{Kind: Business, Most: 200000, ConnectionCost: 12000, HourCost: 1600, Preferred: 8 * 60, Channel: TMC, SwitchCost: 2000, Loyal: "AA", LoyaltyValue: 3000}
	offers := []Offer{
		{Carriers: []string{"ZZ"}, Connections: 1, Price: 30000, Depart: 8 * 60, Refundable: true, Channel: TMC},
		{Carriers: []string{"AA"}, Price: 41000, Depart: 8*60 + 30, Refundable: true, Channel: TMC},
		{Carriers: []string{"AA"}, Price: 250000, Depart: 8 * 60, Refundable: true, Channel: TMC},
		{Carriers: []string{"YY"}, Price: 39500, Depart: 8*60 + 30, Refundable: true, Channel: Direct},
	}
	if pick := b.Choose(offers); pick != 1 {
		t.Errorf("the business traveller takes the nonstop on their own airline in their own channel: took %d", pick)
	}
	if c, ok := b.Cost(offers[2]); ok {
		t.Errorf("an offer over what the traveller will pay was costed at %d", c)
	}
	if none := (Traveller{Most: 100}).Choose(offers); none != -1 {
		t.Error("a traveller who can afford nothing bought something")
	}
	// The miles that a fare earns are worth a part of the fare to a
	// member: the traveller holds the price less the reward against the
	// most that the traveller will pay, and against the other offers. A
	// traveller who pays 400.00 at the most takes a fare of 405.00 whose
	// miles are worth 6.00, and no fare of 405.00 whose miles are worth
	// 4.00. With 2 fares on offer the traveller takes the one of 405.00
	// with 6.00 back over the one of 400.00 with nothing back.
	m := Traveller{Kind: Leisure, Most: 40000, Channel: Direct, Preferred: 8 * 60}
	plain := Offer{Price: 40000, Depart: 8 * 60, Refundable: true, Channel: Direct}
	back6 := Offer{Price: 40500, Depart: 8 * 60, Refundable: true, Channel: Direct, Reward: 600}
	back4 := Offer{Price: 40500, Depart: 8 * 60, Refundable: true, Channel: Direct, Reward: 400}
	if c, ok := m.Cost(back6); !ok || c != 39900 {
		t.Errorf("405.00 with 6.00 back costs a traveller who pays 400.00 at the most %d (%v), want 39900", c, ok)
	}
	if _, ok := m.Cost(back4); ok {
		t.Error("405.00 with 4.00 back is 401.00, and a traveller who pays 400.00 at the most took it")
	}
	if pick := m.Choose([]Offer{plain, back4, back6}); pick != 2 {
		t.Errorf("of 400.00, 405.00 with 4.00 back and 405.00 with 6.00 back the traveller took %d, want the last", pick)
	}
	// A partner of the traveller's airline is worth half as much as the
	// airline itself.
	own, _ := b.Cost(Offer{Carriers: []string{"AA"}, Price: 40000, Depart: 8 * 60, Refundable: true, Channel: TMC})
	partner, _ := b.Cost(Offer{Carriers: []string{"BA"}, Partner: true, Price: 40000, Depart: 8 * 60, Refundable: true, Channel: TMC})
	other, _ := b.Cost(Offer{Carriers: []string{"ZZ"}, Price: 40000, Depart: 8 * 60, Refundable: true, Channel: TMC})
	if !(own < partner && partner < other) || other-partner != 1500 {
		t.Errorf("own airline %d, its partner %d, another %d", own, partner, other)
	}
}

// What a cabin is worth to a traveller. The traveller puts 35.00 on 1
// hour in a seat with the room of 1 more main cabin seat.
//
//   - Premium economy on a wide-body has the room of 1.5 seats. On a
//     flight of 480 minutes it is worth 35.00 x 8 x 0.5 = 140.00.
//   - Business there has the room of 4: 35.00 x 8 x 3 = 840.00.
//   - The main cabin, and a flight of no minutes, are worth nothing.
//   - A traveller whose employer pays for premium economy from 360
//     minutes: premium economy on the flight of 480 minutes is worth 10
//     times as much, 1,400.00. Business is not paid for, and is worth
//     840.00. On a flight of 300 minutes nothing is paid for: premium
//     economy is worth 35.00 x 5 x 0.5 = 87.50.
//   - A traveller whose employer pays for business: business and
//     premium economy are both paid for, and first is not.
func TestWhatACabinIsWorth(t *testing.T) {
	own := Traveller{Comfort: 3500}
	for _, c := range []struct {
		cab     string
		minutes int
		room    float64
		want    int64
	}{{"W", 480, 1.5, 14000}, {"C", 480, 4, 84000}, {"Y", 480, 1, 0}, {"", 480, 1, 0}, {"W", 0, 1.5, 0}, {"C", 150, 1.5, 4375}} {
		if got := own.Worth(c.cab, c.minutes, c.room); got != c.want {
			t.Errorf("cabin %q for %d minutes with room %.1f is worth %d, want %d", c.cab, c.minutes, c.room, got, c.want)
		}
	}
	paid := Traveller{Comfort: 3500, Paid: "W", PaidFrom: 360}
	if got := paid.Worth("W", 480, 1.5); got != 140000 {
		t.Errorf("premium economy that the employer pays for is worth %d, want 140000", got)
	}
	if got := paid.Worth("C", 480, 4); got != 84000 {
		t.Errorf("business that the employer does not pay for is worth %d, want 84000", got)
	}
	if got := paid.Worth("W", 300, 1.5); got != 8750 {
		t.Errorf("premium economy on a flight under the employer's hours is worth %d, want 8750", got)
	}
	if !paid.Pays("W", 360) || paid.Pays("W", 359) || paid.Pays("C", 480) || paid.Pays("Y", 480) || paid.Pays("", 480) {
		t.Errorf("an employer that pays for premium economy from 360 minutes: W at 360 %v, W at 359 %v, C %v, Y %v",
			paid.Pays("W", 360), paid.Pays("W", 359), paid.Pays("C", 480), paid.Pays("Y", 480))
	}
	boss := Traveller{Comfort: 3500, Paid: "C", PaidFrom: 360}
	if !boss.Pays("C", 480) || !boss.Pays("W", 480) || boss.Pays("F", 480) || own.Pays("W", 480) {
		t.Errorf("an employer that pays for business: C %v, W %v, F %v; no employer: %v", boss.Pays("C", 480), boss.Pays("W", 480), boss.Pays("F", 480), own.Pays("W", 480))
	}
}

// A traveller picks a cabin where a seller shows 1 cabin at a time. The
// main cabin is 400.00, premium economy 700.00 and business 2,500.00.
//
//   - Premium economy is worth 140.00 and business 840.00 to the first
//     traveller. The 3 cost 400.00, 560.00 and 1,660.00 in all: the main
//     cabin.
//   - To the second they are worth 800.00 and 4,800.00. The 3 cost
//     400.00, -100.00 and -2,300.00: business.
//   - The third is as the second, and will pay 500.00 at most. The
//     prices of business and of premium economy are over that, so the
//     traveller has the main cabin. With 700.00 at most the traveller
//     has premium economy.
//   - The fourth will pay 300.00 at most: no price is within that, and
//     the answer is the main cabin.
//   - With business not shown, the second has premium economy.
func TestATravellerPicksACabin(t *testing.T) {
	offers := func(w, c int64) []CabinOffer {
		return []CabinOffer{{Cabin: "C", Price: 250000, Worth: c}, {Cabin: "W", Price: 70000, Worth: w}, {Cabin: "Y", Price: 40000}}
	}
	rich := Traveller{Most: 1 << 40}
	if got := rich.Pick(offers(14000, 84000)); got != "" {
		t.Errorf("the first traveller picks %q, want the main cabin", got)
	}
	if got := rich.Pick(offers(80000, 480000)); got != "C" {
		t.Errorf("the second traveller picks %q, want C", got)
	}
	if got := (Traveller{Most: 50000}).Pick(offers(80000, 480000)); got != "" {
		t.Errorf("the third traveller picks %q, want the main cabin", got)
	}
	if got := (Traveller{Most: 70000}).Pick(offers(80000, 480000)); got != "W" {
		t.Errorf("the third traveller with 700.00 picks %q, want W", got)
	}
	if got := (Traveller{Most: 30000}).Pick(offers(0, 0)); got != "" {
		t.Errorf("the fourth traveller picks %q, want the main cabin", got)
	}
	if got := rich.Pick(offers(80000, 480000)[1:]); got != "W" {
		t.Errorf("with no business the second traveller picks %q, want W", got)
	}
	// The worth of an offer's cabin is in what the offer costs: 700.00
	// less 140.00 is 560.00. It is not in what the traveller will pay,
	// which is held against the price of 700.00.
	tr := Traveller{Most: 70000, Channel: Direct}
	o := Offer{Price: 70000, Comfort: 14000, Refundable: true, Channel: Direct}
	if cost, ok := tr.Cost(o); !ok || cost != 56000 {
		t.Errorf("an offer of 700.00 with a cabin worth 140.00 costs %d (%v), want 56000", cost, ok)
	}
	tr.Most = 69999
	if _, ok := tr.Cost(o); ok {
		t.Error("the traveller pays 700.00 with a most of 699.99")
	}
	if !(Traveller{Cabin: "W"}).Sells("T") || (Traveller{Cabin: "W"}).Sells("Y") || !(Traveller{}).Sells("K") || (Traveller{}).Sells("T") || !(Traveller{Cabin: "C"}).Sells("D") {
		t.Error("a traveller is sold a class of another cabin than the one picked")
	}
}

// The draw of a traveller. What an hour of room is worth has a mean of
// 35.00. Of the travellers on business 35 in 100 have an employer that
// pays for business from 360 minutes, and 25 in 100 one that pays for
// premium economy. No traveller on leisure has one.
func TestTheDrawOfTheChoiceOfACabin(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	const n = 200000
	var sum float64
	business, paidC, paidW := 0, 0, 0
	for i := 0; i < n; i++ {
		tr := Draw(rng, 20000, MixFor("Europe", true))
		sum += float64(tr.Comfort)
		if tr.Cabin != "" {
			t.Fatalf("a traveller is drawn with the cabin %q: the cabin is a choice", tr.Cabin)
		}
		if tr.Kind != Business {
			if tr.Paid != "" {
				t.Fatal("a traveller on leisure has an employer that pays for a cabin")
			}
			continue
		}
		business++
		switch tr.Paid {
		case "C":
			paidC++
		case "W":
			paidW++
		}
		if tr.Paid != "" && tr.PaidFrom != 360 {
			t.Fatalf("the employer pays from %d minutes, want 360", tr.PaidFrom)
		}
	}
	if mean := sum / n; math.Abs(mean-18000) > 180 {
		t.Errorf("the mean worth of an hour of room is %.0f cents, want 18000", mean)
	}
	if c, w := float64(paidC)/float64(business), float64(paidW)/float64(business); math.Abs(c-0.35) > 0.01 || math.Abs(w-0.25) > 0.01 {
		t.Errorf("of the travellers on business %.3f have business paid and %.3f premium economy; want 0.35 and 0.25", c, w)
	}
}

// How far a traveller whom a departure turns away moves to another
// departure of the carrier. The share who will move m minutes is 0.55,
// halved for each 4 hours for a leisure traveller and for each 2 hours
// for a business traveller. A traveller with a draw of u therefore moves
// 60 * half * log2(0.55/u) minutes at most.
//
//   - A draw of 0.55 or more: no other departure.
//   - A draw of 0.275, half of 0.55: 240 minutes on leisure, 120 on
//     business.
//   - A draw of 0.1375, a quarter of 0.55: 480 minutes and 240.
//   - A draw of 0.20: log2(2.75) is 1.4594, so 350 minutes and 175.
//   - A draw of 0.50: log2(1.1) is 0.1375, so 33 minutes and 16.
//   - A draw of 0: the whole day, which is 1,440 minutes.
func TestATravellerMovesLessFarAsTheHoursGrow(t *testing.T) {
	for _, c := range []struct {
		u                 float64
		leisure, business int
		ok                bool
	}{
		{0.55, 0, 0, false},
		{0.80, 0, 0, false},
		{0.275, 240, 120, true},
		{0.1375, 480, 240, true},
		{0.20, 350, 175, true},
		{0.50, 33, 16, true},
		{0, 1440, 1440, true},
		{1e-9, 1440, 1440, true},
	} {
		l, lok := Traveller{Kind: Leisure}.Moves(c.u)
		b, bok := Traveller{Kind: Business}.Moves(c.u)
		if l != c.leisure || b != c.business || lok != c.ok || bok != c.ok {
			t.Errorf("with a draw of %v a leisure traveller moves %d minutes (%v) and a business traveller %d (%v); want %d and %d (%v)",
				c.u, l, lok, b, bok, c.leisure, c.business, c.ok)
		}
	}
}
