package laws

import "fmt"

// The aircraft.
//
// An aircraft is on the ground at an airport, fit to fly or not, or it is
// on a leg. Nothing moves an aircraft but a leg: a flight or a ferry. A
// ferry is a leg with no passengers, and it needs a flight crew, a time
// and a turn as each leg does. docs/laws.md has the table and the sources.

// The states of an aircraft.
const (
	// AircraftReady: on the ground at an airport and fit to fly.
	AircraftReady State = "on the ground, fit"
	// AircraftGrounded: on the ground at an airport and not fit: a check
	// that is due, or a defect that grounds it.
	AircraftGrounded State = "on the ground, not fit"
	// AircraftOnLeg: on a leg, from the gate of the origin to the gate
	// where it lands.
	AircraftOnLeg State = "on a leg"
)

// The events of an aircraft.
const (
	AircraftTake    Event = "take a leg"
	AircraftFinish  Event = "end the leg"
	AircraftGround  Event = "become unfit"
	AircraftRelease Event = "become fit"
	AircraftPermit  Event = "fly to a place of repair"
)

// Airframe is the machine of an aircraft.
var Airframe = Register(&Machine{Class: ClassAircraft, Name: "an aircraft", Start: AircraftReady, Moves: []Move{
	{AircraftReady, AircraftTake, AircraftOnLeg, "swap, ferry", []string{"the aircraft is at the origin of the leg (L1)", "it is on no other leg (L2)", "it has been on the ground for the turn of the leg (L2)", "the leg has a flight crew (L5)"},
		"nothing moves an aircraft but a leg: the owner's rule of 31 December 2026. The turn is the model's: the minimum of the type, and no more than the schedule gives"},
	{AircraftOnLeg, AircraftFinish, AircraftReady, "", []string{"the leg is no shorter than its distance at the speed of its type (L3)"}, "the OOOI time in (en.wikipedia.org/wiki/OOOI)"},
	{AircraftReady, AircraftGround, AircraftGrounded, "", nil, "the model: a check that is due, or a defect that the minimum equipment list does not let fly. The list of a type: not read"},
	{AircraftGrounded, AircraftRelease, AircraftReady, "", []string{"the check or the work is done"}, "the model: the hours of a check and of the work on a defect are the world's"},
	{AircraftGrounded, AircraftPermit, AircraftOnLeg, "ferry", []string{"the leg is a ferry with no passengers", "the ferry lands at a station where the work can be done", "the aircraft is at the origin of the ferry (L1)", "the ferry has a flight crew (L5)"},
		"14 CFR 21.197(a)(1): a special flight permit for a flight to a base where repairs, alterations or maintenance are to be performed (law.cornell.edu/cfr/text/14/21.197)"},
}})

// Taking is the facts of an aircraft for the move that takes a leg.
type Taking struct {
	Tail, Leg string
	// At is the airport where the aircraft is, or where its last leg
	// lands, and From is the origin of the leg. After says how the
	// aircraft comes to At when that is by a leg after the present, as
	// "after UA101, in at 0830".
	At, From string
	After    string
	// Gone says the aircraft has left on a later leg: it is on that leg, or
	// was, and is not where the plan had it for this leg. GoneOn is that
	// leg in words, as "left BOS at 1515 on UA4".
	Gone   bool
	GoneOn string
	// Unfit is why the aircraft is not fit for the leg, and "" when it is.
	Unfit string
}

// Check is the answer of the aircraft's machine to the move: nil when the
// aircraft can take the leg, and else a refusal with the need that does
// not hold.
func (t Taking) Check() error {
	switch {
	case t.Gone:
		return Airframe.Refuse(t.Tail, AircraftOnLeg, AircraftTake, fmt.Sprintf("%s %s", t.Tail, t.GoneOn))
	case t.At != t.From && t.After != "":
		return Airframe.Refuse(t.Tail, AircraftOnLeg, AircraftTake, fmt.Sprintf("%s is at %s %s", t.Tail, t.At, t.After))
	case t.At != t.From:
		return Airframe.Refuse(t.Tail, AircraftReady, AircraftTake, fmt.Sprintf("%s is at %s", t.Tail, t.At))
	case t.Unfit != "":
		return Airframe.Refuse(t.Tail, AircraftGrounded, AircraftTake, t.Unfit)
	}
	return nil
}

// Why is the need that a refusal names, and "" for an error that is no
// refusal.
func Why(err error) string {
	if r, ok := err.(*Refusal); ok {
		return r.Why
	}
	return ""
}
