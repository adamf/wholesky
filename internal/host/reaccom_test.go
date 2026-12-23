package host

import (
	"strings"
	"testing"
)

// A passenger who is moved off a cancelled flight is asked for in the
// class they hold and then in the highest class of the cabin they paid
// for: Y for the main cabin, J for business and F for first. A carrier
// seats a disrupted passenger in their cabin when the fare class is
// closed. It does not move them down a cabin.
func TestTheClassesAMovedPassengerIsAskedIn(t *testing.T) {
	for own, want := range map[string]string{"Q": "Q Y", "Y": "Y", "N": "N Y", "D": "D J", "C": "C J", "J": "J", "F": "F", "": "Y"} {
		if got := strings.Join(ReaccomClasses(own), " "); got != want {
			t.Errorf("a passenger in %q is asked for in %q, want %q", own, got, want)
		}
	}
	// The call on the last seat: the cabins from the front, and the higher
	// fare first in a cabin. A class the tariff does not know is last.
	order := []string{"F", "J", "D", "Y", "B", "Q", "N", "?"}
	for i := 1; i < len(order); i++ {
		if classRank(order[i-1]) >= classRank(order[i]) {
			t.Errorf("%s has the call after %s", order[i-1], order[i])
		}
	}
}
