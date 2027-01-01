package laws

import "fmt"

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
)

// The kinds of party. A party's name begins with its kind.
const (
	PartyControl      = "departure control"
	PartyDistribution = "distribution"
	PartyPartner      = "partner"
	PartyBooking      = "booking"
)

// Notice is what 1 party knows of the time of 1 flight.
var Notice = Register(&Machine{Class: ClassFlight, Name: "what a party knows of a flight's time", Start: HoldsSchedule, Moves: []Move{
	{HoldsSchedule, TellTime, HoldsNewTime, []string{"the time is another one than the schedule's", "the flight has not left"}, "the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes)"},
	{HoldsNewTime, TellTime, HoldsNewTime, []string{"the time is another one than the party holds", "the flight has not left"}, "the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes)"},
	{HoldsSchedule, TellCancelled, KnowsCancelled, []string{"the world has heard the cancellation"}, "the segment status UN; Regulation (EC) 261/2004, Article 5(4)"},
	{HoldsNewTime, TellCancelled, KnowsCancelled, []string{"the world has heard the cancellation"}, "the segment status UN; Regulation (EC) 261/2004, Article 5(4)"},
	{KnowsCancelled, TellFliesAgain, HoldsSchedule, []string{"the flight is reinstated"}, "the model"},
}})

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
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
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
// again: it holds the schedule's times, which are given.
func (k Known) FliesAgain(flight string, dep, arr int) (Known, error) {
	to, err := Notice.Next(flight+" for "+k.Party, k.Is, TellFliesAgain)
	if err != nil {
		return k, err
	}
	return Known{Party: k.Party, Is: to, Dep: dep, Arr: arr}, nil
}

// TimeTold is the invariant N1: each party that was told a time of a
// flight holds the time that the day's plan has.
const TimeTold Law = "N1"

// OneTime holds the parties of 1 flight against N1. dep and arr are the
// minutes of the day at which the flight leaves and lands in the day's
// plan. When 1 party or more was told a time, each party holds the plan's
// times. A party that knows that the flight is cancelled is not held. A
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
		if k.Is == KnowsCancelled || (k.Dep == dep && k.Arr == arr) {
			continue
		}
		out = append(out, Violation{Law: TimeTold, Subject: flight, Text: fmt.Sprintf("%s has the departure at %s and the arrival at %s, and the flight leaves at %s and lands at %s",
			k.Party, clock(k.Dep), clock(k.Arr), clock(dep), clock(arr))})
	}
	return out
}
