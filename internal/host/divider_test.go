package host

import (
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/world"
)

// The airport has a type for each place of a movable divider. British
// Airways' Airbus A319 has 143 seats with no row in front of the divider,
// and 4 seats of a row of 6 are sold in front of it. The sale starts with
// the divider behind row 2: the type "319/2" has 8 seats of business and
// 143 - 12 = 131 of the main cabin. Behind row 10 it has 40 and 83, as the
// page of the carrier has them. The layout allows 0 to 10 rows: there is
// no type for row 11. Each type is of the aircraft of the schedule.
func TestTheAirportHasATypeForEachPlaceOfTheDivider(t *testing.T) {
	l, ok := cabins.At("BA", "319")
	if !ok || l.Divider == nil || l.Divider.Sold != 4 || l.Divider.Row != 6 || l.Divider.Seats != 143 || l.Divider.Most != 10 || l.Version() != "C8Y131" {
		t.Fatalf("the layout of British Airways' A319 is %+v with the divider %+v, want C8Y131 and 4 of 6 in 143 seats, 10 rows at the most", l.Seats, l.Divider)
	}
	fleet := groundFleet("BA", []world.Flight{{Carrier: "BA", Number: "0100", From: "LHR", To: "EDI", Equipment: "319", Seats: 139, Cabins: "C8Y131"}})
	for rows, want := range map[int][2]int{0: {0, 143}, 2: {8, 131}, 9: {36, 89}, 10: {40, 83}} {
		typ, ok := fleet.Type(dividerType("319", rows))
		if !ok {
			t.Errorf("the airport has no type for the divider behind row %d", rows)
			continue
		}
		seats := map[string]int{}
		for _, sec := range typ.Cabin.Sections {
			seats[sec.Compartment] += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
		}
		if seats["C"] != want[0] || seats["Y"] != want[1] || len(seats) > 2 {
			t.Errorf("behind row %d the type of the airport has the seats %v, want %d of business and %d of the main cabin", rows, seats, want[0], want[1])
		}
	}
	if _, ok := fleet.Types[dividerType("319", 11)]; ok {
		t.Errorf("the airport has a type for row 11, which the layout does not allow")
	}
	if got := typeOf(dividerType("319", 8)); got != "319" || typeOf("77W") != "77W" {
		t.Errorf("the type of the schedule of %q is %q, want 319", dividerType("319", 8), got)
	}
}
