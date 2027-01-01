package laws

import (
	"fmt"
	"strings"
)

// What a party knows of a flight's time.
//
// A flight has 1 time of departure and 1 of arrival at a moment. The
// carrier tells 4 kinds of party a time: its departure control, each
// distribution system that sells the flight, each partner that sells the
// flight under its own code, and each booking of its own book that has a
// contact. A party holds the schedule's time until it is told another.
// The core has no class for this. The machine is of the class flight: the
// thing is 1 flight as 1 party knows it. docs/laws.md has the table and
// the sources.

// The states of a party.
const (
	HoldsSchedule  State = "holds the schedule"
	HoldsNewTime   State = "holds a new time"
	KnowsCancelled State = "knows it is cancelled"
)

// The events of a party.
const (
	TellTime       Event = "tell a time"
	TellCancelled  Event = "tell the cancellation"
	TellFliesAgain Event = "tell that it flies again"
	// TellFliesAgainLate is the word that a cancelled flight flies again,
	// for a party that held another time than the schedule's when it
	// heard the cancellation: it holds that time again.
	TellFliesAgainLate Event = "tell that it flies again at the time that it held"
)

// The kinds of party. A party's name begins with its kind.
const (
	PartyControl      = "departure control"
	PartyDistribution = "distribution"
	PartyPartner      = "partner"
	PartyBooking      = "booking"
)

// Notice is what 1 party knows of the time of 1 flight.
var Notice = Register(&Machine{Class: ClassNotice, Name: "what a party knows of a flight's time", Start: HoldsSchedule, Moves: []Move{
	{HoldsSchedule, TellTime, HoldsNewTime, "retime", []string{"the time is another one than the schedule's", "the flight has not left"}, "the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes)"},
	{HoldsNewTime, TellTime, HoldsNewTime, "retime", []string{"the time is another one than the party holds", "the flight has not left"}, "the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes)"},
	{HoldsSchedule, TellCancelled, KnowsCancelled, "cancel", []string{"the world has heard the cancellation"}, "the segment status UN; Regulation (EC) 261/2004, Article 5(4)"},
	{HoldsNewTime, TellCancelled, KnowsCancelled, "cancel", []string{"the world has heard the cancellation"}, "the segment status UN; Regulation (EC) 261/2004, Article 5(4)"},
	{KnowsCancelled, TellFliesAgain, HoldsSchedule, "reinstate", []string{"the flight is reinstated", "the party held the schedule's time"}, "the model"},
	{KnowsCancelled, TellFliesAgainLate, HoldsNewTime, "reinstate", []string{"the flight is reinstated", "the party held another time than the schedule's"}, "the model"},
}})

// StatusChange is the minutes from which a move of a flight's time is a
// change of its status, which a carrier tells. 14 CFR 259.8(a) has "a
// delay of 30 minutes or more in the planned operation of a flight" as a
// change in the status of a flight, and has the carrier tell it within 30
// minutes (law.cornell.edu/cfr/text/14/259.8, read on 31 December 2026).
// A carrier's desk tells a time that moved by less when a seat asks for
// it, and not by itself: a time that moves by 1 minute 5 times is no
// message, and 1 message when it has moved by 30 minutes.
const StatusChange = 30

// Changed says a time is a change of status for a party: its departure or
// its arrival is StatusChange minutes or more from the one that the party
// holds, later or sooner.
func (k Known) Changed(dep, arr int) bool {
	far := func(a, b int) bool { return a-b >= StatusChange || b-a >= StatusChange }
	return far(k.Dep, dep) || far(k.Arr, arr)
}

// Known is what 1 party holds of 1 flight: its state, and the minutes of
// the day at which the flight leaves and lands as the party has them.
type Known struct {
	Party    string
	Is       State
	Dep, Arr int
}

// Knows is a party that holds the schedule's times.
func Knows(party string, dep, arr int) Known {
	return Known{Party: party, Is: HoldsSchedule, Dep: dep, Arr: arr}
}

// clock writes a minute of the day as HH:MM.
func clock(min int) string {
	min = ((min % 1440) + 1440) % 1440
	return Clock(min)
}

// Tell is the party after it is told a time of a flight. left says the
// flight has left. A party that holds that time already, a party that
// knows that the flight is cancelled and a flight that has left give a
// *Refusal, and the party stays as it is.
func (k Known) Tell(flight string, dep, arr int, left bool) (Known, error) {
	subject := flight + " for " + k.Party
	mv, ok := Notice.Move(k.Is, TellTime)
	switch {
	case !ok:
		return k, Notice.Refuse(subject, k.Is, TellTime, "")
	case left:
		return k, Notice.Refuse(subject, k.Is, TellTime, "the flight has left")
	case k.Dep == dep && k.Arr == arr:
		return k, Notice.Refuse(subject, k.Is, TellTime, fmt.Sprintf("it holds the departure at %s and the arrival at %s already", clock(dep), clock(arr)))
	}
	return Known{Party: k.Party, Is: mv.To, Dep: dep, Arr: arr}, nil
}

// Cancel is the party after it is told that the flight is cancelled.
func (k Known) Cancel(flight string) (Known, error) {
	to, err := Notice.Next(flight+" for "+k.Party, k.Is, TellCancelled)
	if err != nil {
		return k, err
	}
	return Known{Party: k.Party, Is: to, Dep: k.Dep, Arr: k.Arr}, nil
}

// FliesAgain is the party after it is told that a cancelled flight flies
// again. dep and arr are the schedule's times. A party that held those
// times holds the schedule again. A party that held another time holds
// that time again, as a distribution system's segment does, and the
// carrier then tells it the time that the flight now has.
func (k Known) FliesAgain(flight string, dep, arr int) (Known, error) {
	on := TellFliesAgain
	if k.Dep != dep || k.Arr != arr {
		on = TellFliesAgainLate
	}
	to, err := Notice.Next(flight+" for "+k.Party, k.Is, on)
	if err != nil {
		return k, err
	}
	return Known{Party: k.Party, Is: to, Dep: k.Dep, Arr: k.Arr}, nil
}

// Heard holds the departure control, distribution and the partner of 1
// flight against the part of N1 that is about a cancellation. cancelled
// says the world has heard that the flight is cancelled. Each of those
// parties then knows it, and none of them has a flight that flies as
// cancelled. A booking is not held here: the carrier's policy says
// whether and when a passenger is told.
func Heard(flight string, cancelled bool, parties []Known) []Violation {
	var out []Violation
	for _, k := range parties {
		switch {
		case strings.HasPrefix(k.Party, PartyBooking):
		case cancelled && k.Is != KnowsCancelled:
			out = append(out, Violation{Law: TimeTold, Subject: flight, Text: fmt.Sprintf("%s %s, and the flight is cancelled", k.Party, k.Is)})
		case !cancelled && k.Is == KnowsCancelled:
			out = append(out, Violation{Law: TimeTold, Subject: flight, Text: fmt.Sprintf("%s has the flight as cancelled, and the flight flies", k.Party)})
		}
	}
	return out
}

// TimeTold is the invariant N1: each party that was told a time of a
// flight holds the time that the day's plan has.
const TimeTold Law = "N1"

// OneTime holds the parties of 1 flight against N1. dep and arr are the
// minutes of the day at which the flight leaves and lands in the day's
// plan. When 1 party or more was told a time, each party holds a time
// that is less than a change of status (StatusChange) from the plan's. A party that knows that the flight is cancelled is not held. A
// flight of which nobody was told a time has no breach: its delay was not
// announced.
func OneTime(flight string, dep, arr int, parties []Known) []Violation {
	told := false
	for _, k := range parties {
		told = told || k.Is == HoldsNewTime
	}
	if !told {
		return nil
	}
	var out []Violation
	for _, k := range parties {
		// A time that is less than a change of status from the plan's is
		// the time that the party was told: the carrier tells the next one
		// when the flight's time has moved that far.
		if k.Is == KnowsCancelled || !k.Changed(dep, arr) {
			continue
		}
		out = append(out, Violation{Law: TimeTold, Subject: flight, Text: fmt.Sprintf("%s has the departure at %s and the arrival at %s, and the flight leaves at %s and lands at %s",
			k.Party, clock(k.Dep), clock(k.Arr), clock(dep), clock(arr))})
	}
	return out
}
