package laws

import "testing"

// The fare of each kind, by hand. An adult's fare of 400.00: a child
// pays 300.00 and an infant on a lap 40.00 on an international fare.
// Inside the United States the child pays 400.00 and the infant nothing.
func TestTheFareOfAKindOfPassenger(t *testing.T) {
	intl, us := KindRuleOf(FareInternational), KindRuleOf(FareUnitedStates)
	for _, tc := range []struct {
		kind  Kind
		adult int64
		rule  KindRule
		want  int64
	}{
		{KindAdult, 40000, intl, 40000},
		{"", 40000, intl, 40000},
		{KindChild, 40000, intl, 30000},
		{KindLapInfant, 40000, intl, 4000},
		{KindSeatInfant, 40000, intl, 30000},
		{KindAdult, 40000, us, 40000},
		{KindChild, 40000, us, 40000},
		{KindLapInfant, 40000, us, 0},
		{KindSeatInfant, 40000, us, 40000},
		// A half cent goes up: 333.33 at 75 % is 249.9975, and at 10 %
		// is 33.333. 0.05 at 10 % is a half cent.
		{KindChild, 33333, intl, 25000},
		{KindLapInfant, 33333, intl, 3333},
		{KindLapInfant, 5, intl, 1},
	} {
		if got := FareOf(tc.kind, tc.adult, tc.rule); got != tc.want {
			t.Errorf("the fare of %s at %d is %d, want %d", kindWords(tc.kind), tc.adult, got, tc.want)
		}
	}
	if SeatsOf(KindLapInfant) != 0 || SeatsOf(KindChild) != 1 || SeatsOf(KindSeatInfant) != 1 || SeatsOf(KindAdult) != 1 {
		t.Errorf("an infant on a lap has no seat, and each other kind has 1")
	}
}

// A party of 2 adults, a child and an infant on a lap at an adult's fare
// of 400.00 has 3 seats and pays 800.00 + 300.00 + 40.00 = 1,140.00. A
// book that counts each seat at the adult's fare has 1,200.00.
func TestAPartyHasOneSumInEachBook(t *testing.T) {
	party := []Kind{KindAdult, KindAdult, KindChild, KindLapInfant}
	rule := KindRuleOf(FareInternational)
	fares, seats := PartyFare(party, 40000, rule)
	if fares != 114000 || seats != 3 {
		t.Fatalf("the party pays %d for %d seats, want 114000 for 3", fares, seats)
	}
	if v := FareViolations("ABC123", party, 40000, rule, 114000, 3); len(v) != 0 {
		t.Errorf("a book with the fares of the kinds breaks %v", v)
	}
	// F2: each seat at the adult's fare.
	v := FareViolations("ABC123", party, 40000, rule, 3*40000, 3)
	if len(v) != 1 || v[0].Law != "F2" || v[0].Text != "the book has 120000 for the party, and the fares of its kinds are 114000" {
		t.Errorf("a child at the adult's fare gives %v", v)
	}
	// F3: the infant on a lap as a seat.
	v = FareViolations("ABC123", party, 40000, rule, 114000, 4)
	if len(v) != 1 || v[0].Law != "F3" || v[0].Text != "the book has 4 seats for the party, and its passengers take 3" {
		t.Errorf("an infant on a lap with a seat gives %v", v)
	}
	// F4: 2 infants on the lap of 1 adult.
	two := []Kind{KindAdult, KindLapInfant, KindLapInfant}
	fares, seats = PartyFare(two, 40000, rule)
	v = FareViolations("ABC124", two, 40000, rule, fares, seats)
	if len(v) != 1 || v[0].Law != "F4" || v[0].Text != "the party has 2 infants on laps and 1 adults" {
		t.Errorf("2 infants on 1 lap give %v", v)
	}
	// Inside the United States the same party pays 3 adult's fares.
	if fares, _ := PartyFare(party, 40000, KindRuleOf(FareUnitedStates)); fares != 120000 {
		t.Errorf("the party pays %d inside the United States, want 120000", fares)
	}
}
