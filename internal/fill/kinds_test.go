package fill

import (
	"context"
	"fmt"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// What a party pays at an adult's fare of 400.00. 2 adults, a child and
// an infant on a lap pay 800.00 + 300.00 + 40.00 on an international
// trip, and 3 adult's fares inside the United States. A party of adults
// pays the adult's fare for each seat.
func TestWhatAPartyPaysByItsKinds(t *testing.T) {
	us := map[string]bool{"ORD": true, "DEN": true}
	rule := func(legs []world.Flight) laws.KindRule {
		for _, f := range legs {
			if !us[f.From] || !us[f.To] {
				return laws.KindRuleOf(laws.FareInternational)
			}
		}
		return laws.KindRuleOf(laws.FareUnitedStates)
	}
	family := market.Traveller{Party: 3, Children: 1, Infant: true}
	abroad, home := []world.Flight{{From: "ORD", To: "YYZ"}}, []world.Flight{{From: "ORD", To: "DEN"}}
	if got := partyFare(40000, family, rule, abroad); got != 114000 {
		t.Errorf("the family pays %d on an international trip, want 114000", got)
	}
	if got := partyFare(40000, family, rule, home); got != 120000 {
		t.Errorf("the family pays %d inside the United States, want 120000", got)
	}
	if got := partyFare(40000, family, nil, abroad); got != 114000 {
		t.Errorf("with no rule of the market the family pays %d, want the 114000 of an international trip", got)
	}
	if got := partyFare(40000, market.Traveller{Party: 3}, rule, abroad); got != 120000 {
		t.Errorf("3 adults pay %d, want 120000", got)
	}
	// The draw: a party of 1 has no child, a party has 1 adult at the
	// least, and 28 parties in 100 of 2 or more have children.
	rng := rand.New(rand.NewSource(7))
	with, laps := 0, 0
	for i := 0; i < 20000; i++ {
		if c, _ := partyKinds(rng, 1); c != 0 {
			t.Fatalf("a party of 1 has %d children", c)
		}
		party := 2 + i%4
		c, lap := partyKinds(rng, party)
		if c < 0 || c > party-1 || c > 3 {
			t.Fatalf("a party of %d has %d children", party, c)
		}
		if c > 0 {
			with++
		}
		if lap {
			laps++
		}
	}
	if with < 5300 || with > 5900 || laps < 480 || laps > 720 {
		t.Errorf("of 20000 parties %d have children and %d an infant on a lap, want about 5600 and 600", with, laps)
	}
}

// 1 sale has 1 sum: the fares that the advance sales count for a party
// are the fares of its record. A party of 2 adults, a child and an infant
// on a lap buys Chicago to Toronto, and the same party buys Chicago to
// Denver. At an adult's fare of X the record to Toronto is priced
// 2 X + 0.75 X + 0.10 X, and the record to Denver 3 X: inside the United
// States a child pays the adult's fare and an infant on a lap nothing.
// The day's fares are the 2 records together. A party of an adult and a
// child cancels its booking to Toronto before the day: the fare that is
// kept or given back is 1.75 X.
//
// Until 31 December 2026 the sale counted 3 X for each trip, the record
// had the children that its own draw gave it, and the kept fare was 2 X.
func TestASaleHasOneSumInTheCountAndInTheRecord(t *testing.T) {
	home, abroad := flight("0010", "ORD", "DEN", 8*60, 10*60+30, 20), flight("0030", "ORD", "YYZ", 9*60, 10*60+30, 20)
	home.KM, abroad.KM = 1430, 700
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD", Country: "United States", Lat: 41.98, Lon: -87.9}, {IATA: "DEN", Country: "United States", Lat: 39.86, Lon: -104.67},
			{IATA: "YYZ", Country: "Canada", Lat: 43.68, Lon: -79.63}},
		Carriers: []world.Carrier{{Designator: "UA"}},
		Flights:  []world.Flight{home, abroad},
	}
	tf := tariff.FromManifest(m)
	tf.SetLadder("UA", laddered(-0.2, 1.75))
	_, not := seatWish(t)
	family := someone(20, 0.9)
	family.t.Party, family.t.Children, family.t.Infant, family.need = 3, 1, true, not
	quits := someone(20, 0.9)
	quits.t.Party, quits.t.Children, quits.cancel, quits.need = 2, 1, 0.0012, not
	var mu sync.Mutex
	recs := map[string]*pnr.PNR{}
	sink := func(_ context.Context, _ string, batch []*pnr.PNR) error {
		mu.Lock()
		defer mu.Unlock()
		for _, r := range batch {
			recs[r.Segments[0].FlightNum] = r
		}
		return nil
	}
	each := map[string]Result{}
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tf, Brands: tf.Ladder,
		pool: func(f world.Flight) []drawn {
			if f.Number == "0030" {
				return []drawn{family, quits}
			}
			return []drawn{family}
		},
		Each: func(f world.Flight, r Result) {
			mu.Lock()
			each[f.Number] = r
			mu.Unlock()
		}}
	plan, err := Day(context.Background(), m, o, sink)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 {
		t.Fatalf("%d records were written, want 1 for each flight", len(recs))
	}
	lines := func(r *pnr.PNR) (adult, child, infant int64, n int) {
		for _, pp := range r.Pricing.Passengers {
			switch pp.Type {
			case "CHD":
				child = pp.Base
			case "INF":
				infant = pp.Base
			default:
				adult = pp.Base
			}
			n++
		}
		return adult, child, infant, n
	}
	var day int64
	for number, want := range map[string]func(x int64) (child, infant, all int64){
		"0030": func(x int64) (int64, int64, int64) { return x * 3 / 4, x / 10, 2*x + x*3/4 + x/10 },
		"0010": func(x int64) (int64, int64, int64) { return x, 0, 3 * x },
	} {
		r := recs[number]
		if r.Pricing == nil || len(r.Passengers) != 4 {
			t.Fatalf("the record of UA%s has %d passengers and the pricing %+v, want 4 passengers with a price", number, len(r.Passengers), r.Pricing)
		}
		if got := kindsIn(r); got != "adults 2, children 1, infants 1, CHLD 1, INFT 1" {
			t.Errorf("the record of UA%s has %s, want 2 adults, 1 child and 1 infant with a request for each", number, got)
		}
		x, child, infant, n := lines(r)
		if x <= 0 || x%20 != 0 {
			t.Fatalf("the adult's fare of UA%s is %d: the test needs a fare of which 75 %% and 10 %% are whole cents", number, x)
		}
		wantChild, wantInfant, all := want(x)
		if n != 4 || child != wantChild || infant != wantInfant || r.Pricing.Base != all {
			t.Errorf("UA%s at an adult's fare of %d: %d lines, the child %d, the infant %d, the record %d\nwant 4 lines, %d, %d and %d",
				number, x, n, child, infant, r.Pricing.Base, wantChild, wantInfant, all)
		}
		// The fares of a flight have the fare that was kept of a booking
		// that was cancelled before the day.
		if got := each[number]; got.Fares-got.Kept != all || got.Booked != 3 {
			t.Errorf("the advance sales of UA%s count %d beside the %d that was kept, for %d seats, want the %d of the record for 3 seats",
				number, got.Fares-got.Kept, got.Kept, got.Booked, all)
		}
		day += all
		if number == "0030" {
			// The fare is kept whole or given back whole, by its rule.
			back := x + x*3/4
			kept, given := plan.Kept == back && plan.Refunded == 0, plan.Kept == 0 && plan.Refunded == back
			if !(kept || given) || plan.Cancelled != 2 {
				t.Errorf("the booking that was cancelled had %d kept and %d given back for %d seats, want %d kept or given back for 2: an adult and a child",
					plan.Kept, plan.Refunded, plan.Cancelled, back)
			}
		}
	}
	if plan.Fares-plan.Kept != day {
		t.Errorf("the day's fares are %d with %d kept, want the %d of the 2 records beside what was kept", plan.Fares, plan.Kept, day)
	}
	// The fares by brand are the fares of the 2 records also.
	var byBrand int64
	for _, b := range plan.Brands {
		byBrand += b.Fares
	}
	if len(plan.Brands) == 0 || byBrand != day {
		t.Errorf("the fares by brand are %d in %d brands, want the %d of the 2 records", byBrand, len(plan.Brands), day)
	}
}

// kindsIn counts the passengers of a record by kind, and the requests for
// a child and for an infant.
func kindsIn(r *pnr.PNR) string {
	adults, children, infants, chld, inft := 0, 0, 0, 0, 0
	for _, p := range r.Passengers {
		switch {
		case p.Infant:
			infants++
		case p.Type == pnr.PaxChild:
			children++
		default:
			adults++
		}
	}
	for _, s := range r.SSRs {
		switch s.Code {
		case "CHLD":
			chld++
		case "INFT":
			inft++
		}
	}
	return fmt.Sprintf("adults %d, children %d, infants %d, CHLD %d, INFT %d", adults, children, infants, chld, inft)
}

// A record draws its own passengers, and is then made to agree with the
// kinds that were drawn for the party before the sale.
func TestARecordAgreesWithTheKindsOfTheSale(t *testing.T) {
	person := func(ref int, typ pnr.PassengerType, given string) pnr.Passenger {
		return pnr.Passenger{Ref: ref, Surname: "LEE", Given: given, Type: typ}
	}
	req := func(code string, ref int) pnr.SSR { return ssr(code, "UA", ref, 1, "") }
	// The record drew 2 children and 1 adult, with an infant. The party
	// has no child and no infant: the 2 children are adults, and the
	// infant and each request for a child or an infant are gone.
	r := &pnr.PNR{Passengers: []pnr.Passenger{person(1, pnr.PaxChild, "MIA"), person(2, pnr.PaxChild, "LEO"), person(3, pnr.PaxAdult, "ANN"),
		{Ref: 4, Surname: "LEE", Given: "SAM", Type: pnr.PaxInfant, Infant: true}},
		SSRs: []pnr.SSR{req("CHLD", 1), req("UMNR", 1), req("CHLD", 2), req("WCHR", 3), req("INFT", 4)}}
	agreeKinds(r, 0, false, "UA", 1)
	if got := kindsIn(r); got != "adults 3, children 0, infants 0, CHLD 0, INFT 0" || len(r.SSRs) != 1 || r.SSRs[0].Code != "WCHR" {
		t.Errorf("a party of adults has %s and the requests %+v, want 3 adults and the wheelchair alone", got, r.SSRs)
	}
	// The record drew 3 adults. The party has 2 children and an infant:
	// the last 2 adults are children, and the first adult, who has the
	// member's number, stays an adult.
	r = &pnr.PNR{Passengers: []pnr.Passenger{person(1, pnr.PaxAdult, "ANN"), person(2, pnr.PaxAdult, "BOB"), person(3, pnr.PaxAdult, "CAT")}}
	r.Passengers[0].FrequentFlyer, r.Passengers[2].FrequentFlyer = []string{"UA000000001"}, []string{"UA000000002"}
	agreeKinds(r, 2, true, "UA", 1)
	if got := kindsIn(r); got != "adults 1, children 2, infants 1, CHLD 2, INFT 1" {
		t.Errorf("a party with 2 children and an infant has %s", got)
	}
	if r.Passengers[0].Type != pnr.PaxAdult || len(r.Passengers[0].FrequentFlyer) != 1 || r.Passengers[2].FrequentFlyer != nil || len(r.Passengers) != 4 || r.Passengers[3].Ref != 4 {
		t.Errorf("the first adult is %+v and the last passenger %+v: want the member an adult with the number, and the infant as passenger 4", r.Passengers[0], r.Passengers[len(r.Passengers)-1])
	}
	// A party that is given 3 children in 3 seats keeps 1 adult: the
	// first, who has the member's number.
	r = &pnr.PNR{Passengers: []pnr.Passenger{person(1, pnr.PaxAdult, "ANN"), person(2, pnr.PaxAdult, "BOB"), person(3, pnr.PaxAdult, "CAT")}}
	agreeKinds(r, 3, false, "UA", 1)
	if got := kindsIn(r); got != "adults 1, children 2, infants 0, CHLD 2, INFT 0" || r.Passengers[0].Type != pnr.PaxAdult {
		t.Errorf("a party of 3 with 3 children has %s, and its first passenger is %+v", got, r.Passengers[0])
	}
	// The record drew 1 child of 3 and the party has 1: nothing changes.
	r = &pnr.PNR{Passengers: []pnr.Passenger{person(1, pnr.PaxChild, "MIA"), person(2, pnr.PaxAdult, "ANN"), person(3, pnr.PaxAdult, "BOB")}, SSRs: []pnr.SSR{req("CHLD", 1)}}
	agreeKinds(r, 1, false, "UA", 1)
	if got := kindsIn(r); got != "adults 2, children 1, infants 0, CHLD 1, INFT 0" || r.Passengers[0].Given != "MIA" || r.Passengers[0].Type != pnr.PaxChild {
		t.Errorf("a record that agrees was changed: %s, %+v", got, r.Passengers[0])
	}
	// A party of 2 seats with 1 child, and the record put a cello in the
	// second seat: the cello's seat is the adult's, and the party has no
	// cello.
	r = &pnr.PNR{Passengers: []pnr.Passenger{person(1, pnr.PaxAdult, "ANN"), {Ref: 2, Surname: "LEE", Given: "CBBG", Type: pnr.PaxAdult}}, SSRs: []pnr.SSR{req("CBBG", 2)}}
	agreeKinds(r, 1, false, "UA", 1)
	if got := kindsIn(r); got != "adults 1, children 1, infants 0, CHLD 1, INFT 0" || r.Passengers[0].Type != pnr.PaxAdult || r.Passengers[1].Given == "CBBG" || len(r.SSRs) != 1 {
		t.Errorf("a party of an adult and a child with a cello in its second seat has %s, %+v and the requests %+v", got, r.Passengers, r.SSRs)
	}
}
