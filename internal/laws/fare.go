package laws

import "fmt"

// The fare of a kind of passenger.
//
// A passenger is of 1 kind on the day of a leg. The fare of a kind is a
// fact of the fare's own rule: category 19 of the rules that the
// carriers file is the discount for children. So this file has a table
// and no machine: the kind of a passenger changes at a birthday, and the
// world has no birthdays. Each place that prices or counts a sale asks
// FareOf.
//
// What was read is in docs/research/shared-money.md, section 9.

// Kind is the kind of a passenger. The empty kind is an adult.
type Kind string

// The kinds.
const (
	KindAdult Kind = "adult"
	// KindChild is a child of 2 to 11 years, in a seat.
	KindChild Kind = "child"
	// KindLapInfant is an infant under 2 years on an adult's lap, with
	// no seat.
	KindLapInfant Kind = "infant on a lap"
	// KindSeatInfant is an infant under 2 years in a seat.
	KindSeatInfant Kind = "infant in a seat"
)

func kindWords(k Kind) string {
	switch k {
	case KindChild:
		return "a child"
	case KindLapInfant:
		return "an infant on a lap"
	case KindSeatInfant:
		return "an infant in a seat"
	}
	return "an adult"
}

// FareMarket is the kind of market of a fare, for the fare of a kind of
// passenger.
type FareMarket string

// The kinds of market.
const (
	FareInternational FareMarket = "international"
	FareUnitedStates  FareMarket = "inside the United States"
)

// KindRule is the fare of each kind as a share of the adult's fare: what
// the rule of a fare files for children and infants.
type KindRule struct {
	Child, LapInfant, SeatInfant float64
}

// KindRuleOf is the rule of the model's tariff for a kind of market.
//
// International: a child pays 75 % of the adult's fare and an infant on
// a lap 10 %. Read: "Many of these fares are listed as '75% of the adult
// fare'" and "in some cases, 10% of the fare" (The Points Guy, 9
// February 2024), and the pages of Norwegian and of Brussels Airlines
// as search excerpts.
//
// Inside the United States: an infant on a lap pays nothing. Read:
// "those under two years old don't have to purchase a seat to fly if
// they will fly as a lap infant" (the same page). A child pays the
// adult's fare. Recalled: no page that was read says it in so many
// words, and the page names child discounts only on international
// flights.
//
// An infant in a seat has the child's fare. Not read: it is the
// model's.
func KindRuleOf(m FareMarket) KindRule {
	if m == FareUnitedStates {
		return KindRule{Child: 1, LapInfant: 0, SeatInfant: 1}
	}
	return KindRule{Child: 0.75, LapInfant: 0.10, SeatInfant: 0.75}
}

// FareOf is the fare of a kind of passenger, from the adult's fare in
// cents and the rule of the tariff. A half cent goes up, as the tariff
// rounds (jetway's fare.Money.Scale).
func FareOf(k Kind, adult int64, r KindRule) int64 {
	share := 1.0
	switch k {
	case KindChild:
		share = r.Child
	case KindLapInfant:
		share = r.LapInfant
	case KindSeatInfant:
		share = r.SeatInfant
	}
	return int64(float64(adult)*share + 0.5)
}

// SeatsOf is the seats that a passenger of a kind takes: none for an
// infant on a lap.
func SeatsOf(k Kind) int {
	if k == KindLapInfant {
		return 0
	}
	return 1
}

// PartyFare is the fares and the seats of a party at 1 adult's fare.
func PartyFare(kinds []Kind, adult int64, r KindRule) (fares int64, seats int) {
	for _, k := range kinds {
		fares += FareOf(k, adult, r)
		seats += SeatsOf(k)
	}
	return fares, seats
}

// The invariants of the fare of a party, as values of Law.
const (
	// FareOfKinds is F2: the sum of a party is the fares of its kinds.
	FareOfKinds Law = "F2"
	// FareLapNoSeat is F3: an infant on a lap takes no seat.
	FareLapNoSeat Law = "F3"
	// FareLapsPerAdult is F4: a party has no more infants on laps than
	// adults.
	FareLapsPerAdult Law = "F4"
)

// FareViolations holds what a book counted for the sale of a party
// against the invariants of a fare. counted is the fares that the book
// has for the party, and seats the seats that it has. F1 and F2: the sum
// is the fares of the kinds, in each book. F3: an infant on a lap takes
// no seat. F4: a party has no more infants on laps than adults.
func FareViolations(subject string, kinds []Kind, adult int64, r KindRule, counted int64, seats int) []Violation {
	var out []Violation
	fares, want := PartyFare(kinds, adult, r)
	if counted != fares {
		out = append(out, Violation{Law: FareOfKinds, Subject: subject,
			Text: fmt.Sprintf("the book has %d for the party, and the fares of its kinds are %d", counted, fares)})
	}
	if seats != want {
		out = append(out, Violation{Law: FareLapNoSeat, Subject: subject,
			Text: fmt.Sprintf("the book has %d seats for the party, and its passengers take %d", seats, want)})
	}
	adults, laps := 0, 0
	for _, k := range kinds {
		switch k {
		case KindLapInfant:
			laps++
		case KindAdult, "":
			adults++
		}
	}
	if laps > adults {
		out = append(out, Violation{Law: FareLapsPerAdult, Subject: subject,
			Text: fmt.Sprintf("the party has %d infants on laps and %d adults", laps, adults)})
	}
	return out
}
