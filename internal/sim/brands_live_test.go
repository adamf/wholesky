package sim

import (
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/distribution"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/market"
)

// A traveller of the live day is shown each brand of the seller's ladder,
// and the booking is a record of the brand that was chosen.
//
// 200 travellers shop. A seller with a ladder shows a traveller its lowest
// fare in each brand. For 1 itinerary in 1 channel, Basic costs less than
// Main and Main less than Flex. An offer in a brand with no change at all
// says so, and an offer in a brand with no seat has the price of a seat as
// a fee when the traveller asks for one, and no fee when the traveller
// does not. Each segment of an offer's quote is in the offer's brand.
//
// A cabin with no brands in the ladder is sold with none.
//
// The test then books 2 offers on the carrier's own site: 1 in Basic for
// a traveller who asks for a seat, and 1 in a brand for a traveller who
// does not. The first record has the brand on its segments and the seat
// request. The second has the brand on its segments, and no seat request.
func TestALiveTravellerIsShownEachBrand(t *testing.T) {
	s, carriers, ctx := bootQuiet(t)
	// An order is priced as of now, so it takes a fare with no advance
	// purchase, and of the default ladder only Main has one. So that an
	// order can be in a brand that is not the cheapest of its class, each
	// carrier with a ladder files Flex on full fare too.
	for _, code := range carriers {
		l := s.ladderFor(code).Clone()
		for i := range l["Y"] {
			if l["Y"][i].Code == "FLEX" {
				l["Y"][i].Classes = "Y" + l["Y"][i].Classes
			}
		}
		s.tariff.SetLadder(code, l)
	}
	type group struct{ price map[string]int64 }
	seen := map[string]int{}
	front := 0
	var withSeat, without, order, orderSeat *shopped
	var seatT, plainT, orderT, orderSeatT market.Traveller
	// 200 travellers at the least, and more until the test has its 4
	// offers to book. Each of the 4 is an offer of the carrier's own site
	// to 1 traveller for 1 direction, so after the 200 only such a
	// traveller shops: under the race detector a shop takes a tenth of a
	// second, and the fourth offer is rare.
	for i := 0; i < 8000 && (i < 200 || withSeat == nil || without == nil || order == nil || orderSeat == nil); i++ {
		rng := rand.New(rand.NewSource(77<<20 ^ int64(i)))
		o, d, km := s.pickMarket(rng, carriers)
		if o == "" {
			continue
		}
		tr, _ := s.travellerFor(rng, o, d, km)
		if i >= 200 && (tr.Channel != market.Direct || tr.Party != 1 || tr.RoundTrip) {
			continue
		}
		g := s.GDSes[0]
		var ag distribution.Agency
		if tr.Channel != market.Direct {
			ag, _ = distribution.Pick(rng, s.commerce.agencies, tr.Channel, s.econ.region[o])
			g = s.nodeOf(ag, g)
		}
		found := s.shop(rng, g, tr, ag, s.pathsFor(rng, o, d))
		groups := map[string]*group{}
		for k := range found {
			sh := found[k]
			seller := sh.codes[0][0]
			code := sh.quote.Passengers[0].Segments[0].Brand
			ladder := s.ladderFor(seller)
			// A cabin with no brands is sold with none: the front cabins of
			// the default ladder.
			if len(ladder[brand.Cabin(sh.quote.Passengers[0].Segments[0].Class)]) == 0 {
				if code != "" || sh.seat || sh.offer.Fees != 0 || sh.offer.NoChanges {
					t.Fatalf("%s has no ladder for the cabin and its offer is in the brand %q, seat %v, fees %d", seller, code, sh.seat, sh.offer.Fees)
				}
				if !ladder.Empty() {
					front++
				}
				continue
			}
			b, ok := ladder.Find(code)
			if !ok {
				t.Fatalf("%s offers the brand %q, which its ladder %s does not have", seller, code, ladder)
			}
			seen[code]++
			for _, p := range sh.quote.Passengers {
				for _, sg := range p.Segments {
					if sg.Brand != code {
						t.Fatalf("an offer of %s in %s has a segment in %q", seller, code, sg.Brand)
					}
				}
			}
			asks := extras.For(seller).WantsSeat(needOf(tr))
			if sh.seat != asks || sh.offer.NoChanges != (b.Changes == brand.ChangesNone) || (sh.offer.Fees > 0) != (b.NoSeat && asks) {
				t.Fatalf("an offer of %s in %s: seat %v (the traveller asks: %v), no changes %v, fees %d", seller, code, sh.seat, asks, sh.offer.NoChanges, sh.offer.Fees)
			}
			var legs []string
			for _, c := range sh.codes {
				legs = append(legs, c[0]+c[1])
			}
			key := strings.Join(legs, " ") + "/" + sh.channel + "/" + time.Duration(sh.stay).String()
			if groups[key] == nil {
				groups[key] = &group{price: map[string]int64{}}
			}
			groups[key].price[code] = sh.offer.Price
			if sh.channel == market.Direct && len(sh.out) == 1 && sh.back == nil && tr.Party == 1 {
				cp := sh
				// An order is priced as of now, so it takes a fare with no
				// advance purchase.
				now := sh.quote.Components[0].Fare.Rule.AdvancePurchaseDays == 0 && s.ownNode(seller) != nil
				switch {
				case withSeat == nil && b.NoSeat && asks:
					withSeat, seatT = &cp, tr
				case without == nil && !b.Base() && !asks:
					without, plainT = &cp, tr
				case order == nil && now && !asks && code == "FLEX":
					// Flex is not the cheapest brand of its class: a node
					// that prices the order with no price class gives Main.
					order, orderT = &cp, tr
				case orderSeat == nil && now && asks:
					orderSeat, orderSeatT = &cp, tr
				}
			}
		}
		for key, g := range groups {
			basic, hasBasic := g.price["BASIC"]
			main, hasMain := g.price["MAIN"]
			flex, hasFlex := g.price["FLEX"]
			if (hasBasic && hasMain && basic >= main) || (hasMain && hasFlex && main >= flex) {
				t.Fatalf("%s: Basic %d, Main %d, Flex %d", key, basic, main, flex)
			}
		}
	}
	if seen["BASIC"] == 0 || seen["MAIN"] == 0 || seen["FLEX"] == 0 {
		t.Fatalf("the offers by brand: %v; want some in each brand of the default ladder", seen)
	}
	if front == 0 {
		t.Fatal("no traveller was shown a front cabin of a seller with a ladder: the cabin has no brands, and its offers have none")
	}
	if withSeat == nil || without == nil || order == nil || orderSeat == nil {
		t.Fatalf("no offer to book: with a seat request %v, with none %v, for an order %v, for an order with a seat request %v", withSeat != nil, without != nil, order != nil, orderSeat != nil)
	}
	book := func(sh *shopped, tr market.Traveller, n int) *pnr.PNR {
		t.Helper()
		seller := sh.codes[0][0]
		s.bookOffer(ctx, s.GDSes[0], rand.New(rand.NewSource(int64(n))), tr, *sh, n)
		surname := "DEMAND" + strings.Repeat("0", 6-len(itoa(n))) + itoa(n)
		for wait := time.Now().Add(20 * time.Second); time.Now().Before(wait); time.Sleep(50 * time.Millisecond) {
			recs, err := s.Tenants[seller].Store.ListPNRs(ctx, 1<<20)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range recs {
				if len(r.Passengers) > 0 && r.Passengers[0].Surname == surname {
					return r
				}
			}
		}
		t.Fatalf("%s has no record of %s after 20 seconds", seller, surname)
		return nil
	}
	check := func(r *pnr.PNR, sh *shopped, seat bool) {
		t.Helper()
		want := sh.quote.Passengers[0].Segments[0].Brand
		for _, sg := range r.Segments {
			if sg.Type == pnr.SegmentAir && sg.Brand != want {
				t.Errorf("the record's segment %s is in the brand %q, want %s", sg.Describe(), sg.Brand, want)
			}
		}
		asked := false
		for _, x := range r.SSRs {
			asked = asked || x.Code == brand.SeatRequest
		}
		if asked != seat {
			t.Errorf("the record in %s has a seat request: %v, want %v", want, asked, seat)
		}
	}
	check(book(withSeat, seatT, 900001), withSeat, true)
	check(book(without, plainT, 900002), without, false)

	// A traveller on the carrier's own site, alone, on 1 flight, is an
	// NDC order 1 time in 2. The order names the brand as its price
	// class, and the carrier's record has it. An order has no seat
	// request, so a traveller who asks for a seat is never an order.
	orders := s.DemNDC.Load()
	for n := 900100; n < 900140 && s.DemNDC.Load() == orders; n++ {
		r := book(order, orderT, n)
		if s.DemNDC.Load() > orders {
			check(r, order, false)
		}
	}
	if s.DemNDC.Load() == orders {
		t.Fatal("none of 40 bookings on the carrier's own site was an NDC order")
	}
	orders = s.DemNDC.Load()
	for n := 900200; n < 900212; n++ {
		check(book(orderSeat, orderSeatT, n), orderSeat, true)
	}
	if got := s.DemNDC.Load(); got != orders {
		t.Errorf("%d bookings with a seat request were NDC orders", got-orders)
	}
}

// itoa is a number in digits.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	for ; n > 0; n /= 10 {
		b = append([]byte{byte('0' + n%10)}, b...)
	}
	return string(b)
}
