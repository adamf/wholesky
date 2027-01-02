package laws

import "fmt"

// The crew member.
//
// A member is at rest, on reserve, on duty between legs, on a leg as crew,
// on a leg as a passenger, or sick. A member is moved only by a leg that
// flies. The limits of a duty are the published ones where the model has
// them: 14 CFR part 117 for pilots and 14 CFR 121.467 for cabin crew.
// docs/laws.md has the table, the sources and where the model is simpler.

// The states of a crew member.
const (
	// CrewRest: free of duty.
	CrewRest State = "at rest"
	// CrewReserve: on call at a crew base.
	CrewReserve State = "on reserve"
	// CrewDuty: reported for a duty, and on the ground between legs.
	CrewDuty State = "on duty"
	// CrewFlying: on a leg as crew.
	CrewFlying State = "on a leg as crew"
	// CrewRiding: on a leg as a passenger, to the station of a leg
	// (positioning, a deadhead).
	CrewRiding State = "on a leg as a passenger"
	// CrewSick: called in sick, and off each leg.
	CrewSick State = "sick"
)

// The events of a crew member.
const (
	CrewReport  Event = "report"
	CrewStandby Event = "go on call"
	CrewCall    Event = "be called out"
	CrewBoard   Event = "fly a leg"
	CrewRide    Event = "ride a leg"
	CrewLand    Event = "end the leg"
	CrewRelease Event = "be released"
	CrewSickEv  Event = "call in sick"
	CrewWell    Event = "be fit again"
)

const (
	needAtAirport = "the member is at the origin of the leg, by a leg or by the start of the duty (L4)"
	needOffLeg    = "the member is off the leg before, with the connection when the aircraft is another (L4)"
	needLimits    = "the duty to the end of the leg is inside the flight duty period and the flight time (L5)"
	needRest      = "10 hours of rest before the duty, and 30 hours free in the 168 before"
	source117     = "14 CFR 117.11 and Table A, 117.13 and Table B, 117.19(a)(1) (law.cornell.edu/cfr/text/14/part-117)"
)

// CrewDay is the machine of a crew member.
var CrewDay = Register(&Machine{Class: ClassCrew, Name: "a crew member", Start: CrewRest, Moves: []Move{
	{CrewRest, CrewReport, CrewDuty, "", []string{needRest, "the member has a duty of the day"}, "14 CFR 117.25(b) and (e) (law.cornell.edu/cfr/text/14/117.25). The report is 1 hour before the first leg: the model"},
	{CrewRest, CrewStandby, CrewReserve, "standby", []string{needRest, "the member holds a reserve line, or is brought in for the day"}, "14 CFR 117.21 (law.cornell.edu/cfr/text/14/117.21). The model has 1 kind of reserve"},
	{CrewReserve, CrewCall, CrewDuty, "reserves, position", []string{"the member is on call at a crew base", "the callout time has passed before the member is at an aircraft", "the rest of the duty is inside the limits from the report of the callout"},
		"14 CFR 117.21(c). The callout of 90 minutes is the model's: the notice of a short-call reserve is the carrier's contract, not read"},
	{CrewDuty, CrewBoard, CrewFlying, "", []string{needAtAirport, needOffLeg, needLimits, "the member is not sick"}, source117},
	{CrewDuty, CrewRide, CrewRiding, "", []string{needAtAirport, "the leg flies", "the member reports 1 hour before it"}, "the model: a positioning is a seat on a leg that flies. Duty and not flight time (14 CFR 117.3, deadhead transportation: not read)"},
	{CrewFlying, CrewLand, CrewDuty, "", nil, "the OOOI time in (en.wikipedia.org/wiki/OOOI)"},
	{CrewRiding, CrewLand, CrewDuty, "", nil, "the OOOI time in (en.wikipedia.org/wiki/OOOI)"},
	{CrewDuty, CrewRelease, CrewRest, "", []string{"15 minutes after the last arrival"}, "the model: the release of 15 minutes is the world's"},
	{CrewReserve, CrewRelease, CrewRest, "", nil, "the model: a reserve that is not called is released when the day ends"},
	{CrewRest, CrewSickEv, CrewSick, "", nil, "the model: a member who has not reported can call in sick"},
	{CrewReserve, CrewSickEv, CrewSick, "", nil, "the model: a reserve who calls in sick is off the list of reserves"},
	{CrewDuty, CrewSickEv, CrewSick, "", []string{"the member has flown no leg of the duty"}, "the model: a call at the report. A member who is flying is not asked"},
	{CrewSick, CrewWell, CrewRest, "", nil, "the model: the next day"},
}})

// Boarding is the facts of a crew, or of 1 member, for the move that flies
// a leg.
type Boarding struct {
	// Who names the crew or the member, as "the crew" or "captain X".
	Who, Leg string
	// At is the airport where the crew is, and From the origin of the leg.
	At, From string
	// Gone says the crew has left on a later leg of its duty, and GoneOn
	// is that leg in words, as "left BOS at 1515 on UA4".
	Gone   bool
	GoneOn string
	// Sick is the members who called in sick, in words.
	Sick string
	// Over is the limit of the duty that the leg would break, in words.
	Over string
}

// Check is the answer of the crew member's machine to the move: nil when
// the crew can fly the leg, and else a refusal with the need that does not
// hold.
func (b Boarding) Check() error {
	switch {
	case b.Gone:
		return CrewDay.Refuse(b.Who, CrewFlying, CrewBoard, fmt.Sprintf("%s %s", b.Who, b.GoneOn))
	case b.Sick != "":
		return CrewDay.Refuse(b.Who, CrewSick, CrewBoard, b.Sick)
	case b.At != "" && b.At != b.From:
		return CrewDay.Refuse(b.Who, CrewDuty, CrewBoard, fmt.Sprintf("%s is at %s", b.Who, b.At))
	case b.Over != "":
		return CrewDay.Refuse(b.Who, CrewDuty, CrewBoard, b.Over)
	}
	return nil
}

// Sending is the facts of a crew that a carrier sends to an aircraft at
// another airport: the reserve pilots of a ferry. A member is at an
// airport because a leg that flew brought the member there, because the
// member's day before ended there, or because it is the member's crew
// base. A crew of a crew base is at an aircraft at another airport only
// after a leg that it rode there.
type Sending struct {
	// Who names the crew, as "the reserve crew". Aircraft is the tail that
	// waits for it, and At the airport where that aircraft is.
	Who, Aircraft, At string
	// Base is the crew base where the crew is. NoBase says the carrier has
	// no crew base there, and so no reserve on call.
	Base   string
	NoBase bool
	// Ride is the leg that the crew rides, in words, and "" when the
	// carrier named none. From and To are its airports. Cancelled says it
	// does not fly.
	Ride, From, To string
	Cancelled      bool
	// Report is the time at which the crew reports for the ride, and Now
	// the present, each as 4 digits. Passed says the report is before the
	// present, and the crew was not named before it.
	Report, Now string
	Passed      bool
}

// Check is the answer of the crew member's machine to the moves that
// bring the crew to the aircraft: nil when the crew rides a leg that
// flies from its base to the airport of the aircraft, and else a refusal
// with the need that does not hold.
func (s Sending) Check() error {
	switch {
	case s.Ride == "":
		return CrewDay.Refuse(s.Who, CrewDuty, CrewBoard, fmt.Sprintf("%s is at %s, and %s is at %s: a crew comes to an aircraft only on a leg that flies there", s.Who, s.Base, s.Aircraft, s.At))
	case s.NoBase:
		return CrewDay.Refuse(s.Who, CrewReserve, CrewCall, fmt.Sprintf("%s is no crew base: no reserve is on call there", s.Base))
	case s.From != s.Base:
		return CrewDay.Refuse(s.Who, CrewDuty, CrewRide, fmt.Sprintf("%s is at %s, and %s leaves %s", s.Who, s.Base, s.Ride, s.From))
	case s.Cancelled:
		return CrewDay.Refuse(s.Who, CrewDuty, CrewRide, fmt.Sprintf("%s does not fly", s.Ride))
	case s.To != s.At:
		return CrewDay.Refuse(s.Who, CrewDuty, CrewBoard, fmt.Sprintf("%s lands at %s, and %s is at %s", s.Ride, s.To, s.Aircraft, s.At))
	case s.Passed:
		return CrewDay.Refuse(s.Who, CrewDuty, CrewRide, fmt.Sprintf("%s reports for %s at %s, and it is %s", s.Who, s.Ride, s.Report, s.Now))
	}
	return nil
}
