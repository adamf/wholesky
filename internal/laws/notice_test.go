package laws

import (
	"errors"
	"strings"
	"testing"
)

// What a party knows of BA0100, which the schedule has from 10:00 to
// 11:40: minutes 600 and 700.
//
// The party is told 10:50 and 12:30, then 14:00 and 15:40, then the
// sooner 12:00 and 13:40, then the schedule's own times. It holds each in
// its turn, and it holds a new time from the first telling. Then the
// flight is cancelled and put back: the party holds the schedule.
func TestWhatAPartyKnowsOfAFlightsTime(t *testing.T) {
	k := Knows(PartyDistribution, 600, 700)
	for _, tm := range [][2]int{{650, 750}, {840, 940}, {720, 820}, {600, 700}} {
		next, err := k.Tell("BA0100", tm[0], tm[1], false)
		if err != nil {
			t.Fatalf("told %d and %d: %v", tm[0], tm[1], err)
		}
		if next.Is != HoldsNewTime || next.Dep != tm[0] || next.Arr != tm[1] || next.Party != PartyDistribution {
			t.Fatalf("told %d and %d, the party is %+v", tm[0], tm[1], next)
		}
		k = next
	}
	gone, err := k.Cancel("BA0100")
	if err != nil || gone.Is != KnowsCancelled {
		t.Fatalf("told the cancellation, the party is %+v: %v", gone, err)
	}
	back, err := gone.FliesAgain("BA0100", 600, 700)
	if err != nil || back.Is != HoldsSchedule || back.Dep != 600 || back.Arr != 700 {
		t.Fatalf("told that it flies again, the party is %+v: %v", back, err)
	}
	// A party that held 14:00 and 15:40 when it heard the cancellation
	// holds them again when the flight flies again.
	late := Known{Party: PartyDistribution, Is: HoldsNewTime, Dep: 840, Arr: 940}
	late, _ = late.Cancel("BA0100")
	late, err = late.FliesAgain("BA0100", 600, 700)
	if err != nil || late.Is != HoldsNewTime || late.Dep != 840 || late.Arr != 940 {
		t.Fatalf("a party that held 14:00, told that the flight flies again, is %+v: %v", late, err)
	}
	if got := len(Notice.Moves); got != 6 {
		t.Errorf("the table of the party has %d moves, want 6", got)
	}
}

// A telling that says nothing new is refused, and so is a telling to a
// party that cannot hear it.
//
//   - A party that holds 10:50 and 12:30 is not told 10:50 and 12:30
//     again. The refusal has the times.
//   - A party that holds the schedule is not told the schedule.
//   - A party is not told a time of a flight that has left.
//   - A party that knows of the cancellation is not told a time, and is
//     not told the cancellation again. It can be told that the flight
//     flies again.
//   - A party that holds the schedule is not told that the flight flies
//     again.
func TestATellingThatSaysNothingNew(t *testing.T) {
	told := Known{Party: "booking PAX001", Is: HoldsNewTime, Dep: 650, Arr: 750}
	same, err := told.Tell("BA0100", 650, 750, false)
	var r *Refusal
	if !errors.As(err, &r) || same != told || !strings.Contains(r.Why, "10:50") || !strings.Contains(r.Why, "12:30") || r.Subject != "BA0100 for booking PAX001" || r.Class != ClassFlight {
		t.Errorf("told the time that it holds: %+v, %v", same, err)
	}
	if _, err := Knows(PartyControl, 600, 700).Tell("BA0100", 600, 700, false); !errors.As(err, &r) {
		t.Errorf("a party that holds the schedule was told the schedule: %v", err)
	}
	if _, err := told.Tell("BA0100", 700, 800, true); !errors.As(err, &r) || r.Why != "the flight has left" {
		t.Errorf("a party was told a time of a flight that has left: %v", err)
	}
	gone := Known{Party: PartyDistribution, Is: KnowsCancelled, Dep: 600, Arr: 700}
	if _, err := gone.Tell("BA0100", 700, 800, false); !errors.As(err, &r) || r.Why != "" || len(r.Can) != 2 || r.Can[0] != TellFliesAgain || r.Can[1] != TellFliesAgainLate {
		t.Errorf("a party that knows of the cancellation was told a time: %v", err)
	}
	if _, err := gone.Cancel("BA0100"); !errors.As(err, &r) {
		t.Errorf("a party was told the cancellation 2 times: %v", err)
	}
	if _, err := told.FliesAgain("BA0100", 600, 700); !errors.As(err, &r) {
		t.Errorf("a party that holds a time was told that the flight flies again: %v", err)
	}
}

// Each party of a flight holds 1 time (N1). BA0100 leaves at 14:00 and
// lands at 15:40 in the day's plan: minutes 840 and 940.
//
//   - Each of the 4 parties holds 14:00 and 15:40: no breach.
//   - Distribution holds the 10:50 of the first telling, and a booking
//     holds the schedule: 2 breaches, each with the 2 times.
//   - Nobody was told a time: the delay was not announced, and no party
//     is held.
//   - A party that knows of the cancellation is not held.
func TestEachPartyHoldsOneTime(t *testing.T) {
	at := func(party string, is State, dep, arr int) Known {
		return Known{Party: party, Is: is, Dep: dep, Arr: arr}
	}
	all := []Known{at(PartyControl, HoldsNewTime, 840, 940), at(PartyDistribution, HoldsNewTime, 840, 940), at("partner CX", HoldsNewTime, 840, 940), at("booking PAX001", HoldsNewTime, 840, 940)}
	if b := OneTime("BA0100", 840, 940, all); len(b) != 0 {
		t.Errorf("each party holds 14:00, and the check has %v", b)
	}
	first := []Known{at(PartyControl, HoldsNewTime, 840, 940), at(PartyDistribution, HoldsNewTime, 650, 750), at("booking PAX001", HoldsSchedule, 600, 700), at("booking PAX002", KnowsCancelled, 600, 700)}
	b := OneTime("BA0100", 840, 940, first)
	if len(b) != 2 || b[0].Law != "N1" || !strings.Contains(b[0].Text, "distribution has the departure at 10:50") || !strings.Contains(b[0].Text, "leaves at 14:00") || !strings.Contains(b[1].Text, "booking PAX001 has the departure at 10:00") {
		t.Errorf("distribution holds 10:50 and a booking the schedule: %v", b)
	}
	nobody := []Known{Knows(PartyControl, 600, 700), Knows(PartyDistribution, 600, 700)}
	if b := OneTime("BA0100", 840, 940, nobody); len(b) != 0 {
		t.Errorf("nobody was told a time, and the check has %v", b)
	}
	// A cancellation is a telling too. BA0100 is cancelled: the airport
	// knows, and distribution holds 14:00: 1 breach. A booking is not held.
	// Then the flight flies, and distribution has it as cancelled: 1
	// breach.
	gone := []Known{at(PartyControl, KnowsCancelled, 600, 700), at(PartyDistribution, HoldsNewTime, 840, 940), at("booking PAX001", HoldsNewTime, 840, 940)}
	if b := Heard("BA0100", true, gone); len(b) != 1 || b[0].Law != TimeTold || !strings.Contains(b[0].Text, "distribution holds a new time, and the flight is cancelled") {
		t.Errorf("a cancelled flight of which distribution holds a time: %v", b)
	}
	flies := []Known{at(PartyControl, HoldsSchedule, 600, 700), at(PartyDistribution, KnowsCancelled, 600, 700)}
	if b := Heard("BA0100", false, flies); len(b) != 1 || !strings.Contains(b[0].Text, "distribution has the flight as cancelled, and the flight flies") {
		t.Errorf("a flight that flies and that distribution has as cancelled: %v", b)
	}
	if b := Heard("BA0100", true, []Known{at(PartyControl, KnowsCancelled, 600, 700), at(PartyDistribution, KnowsCancelled, 840, 940)}); len(b) != 0 {
		t.Errorf("each party knows of the cancellation, and the check has %v", b)
	}
}
