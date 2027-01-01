package laws

import "fmt"

// The slot.
//
// A programme of the flow gives each flight to an airport a time at the
// airport, and from it a controlled time of departure: the expect
// departure clearance time (EDCT) of a ground delay program. A slot is 1
// of those times. docs/laws.md has the table, the sources and what was
// not read.

// The states of a slot.
const (
	// SlotOpen: a time of the programme that no flight holds.
	SlotOpen State = "open"
	// SlotHeld: a flight holds the time.
	SlotHeld State = "held"
	// SlotUsed: the flight that held the time has left with it.
	SlotUsed State = "used"
	// SlotEnded: the programme ended or was cancelled, and the time is no
	// time of any flight.
	SlotEnded State = "ended"
)

// The events of a slot.
const (
	SlotAssign   Event = "be assigned"
	SlotExchange Event = "be exchanged"
	SlotImprove  Event = "be improved"
	SlotGiveBack Event = "be given back"
	SlotUse      Event = "be used"
	SlotEnd      Event = "end with the programme"
)

const (
	needCanUse   = "the flight can be at the airport at the time: the time is not before its time of the schedule there (L7)"
	sourceGDP    = "a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program)"
	sourceSubs   = "the substitution of a carrier's own flights in a ground delay program: the FAA's pages were not read (faa.gov answered 403). The model: internal/dayplan, flow.go"
	sourceEndGDP = "the end of a programme: not read. The model: the times end, and the rate is the airport's own"
	sourceREA    = "the ready message (REA) of a flight that can leave before its slot, and the slot revision that answers it: Eurocontrol's manual for the users of the flow management was not read. The model: internal/dayplan, Plan.Ready"
)

// SlotDay is the machine of a slot.
var SlotDay = Register(&Machine{Class: ClassSlot, Name: "a slot of a programme", Start: SlotOpen, Moves: []Move{
	{SlotOpen, SlotAssign, SlotHeld, "", []string{needCanUse, "no other flight holds the time"}, sourceGDP + ". Compression moves a flight up into a slot that nobody uses"},
	{SlotHeld, SlotExchange, SlotHeld, "subs", []string{"the 2 flights are of 1 carrier", "each of the 2 has a slot of the programme", needCanUse, "the 2 times after the exchange are the 2 times before it (L9)"}, sourceSubs},
	{SlotHeld, SlotImprove, SlotHeld, "ready", []string{"the slot is of a regulation that takes the message, and not of a program of the command centre of the United States", "an earlier time of the regulation is free", needCanUse}, sourceREA},
	{SlotHeld, SlotGiveBack, SlotOpen, "", []string{"the flight is cancelled, or has a later time"}, sourceGDP},
	{SlotHeld, SlotUse, SlotUsed, "", []string{"the flight leaves at the controlled time"}, sourceGDP},
	{SlotOpen, SlotEnd, SlotEnded, "", nil, sourceEndGDP},
	{SlotHeld, SlotEnd, SlotEnded, "", nil, sourceEndGDP},
}})

// Swap is the facts of an exchange of the slots of 2 flights: for each
// flight its slot at the airport and the earliest minute at which it can
// be there.
type Swap struct {
	One, Two               string
	OneSlot, TwoSlot       int
	OneCanBe, TwoCanBe     int
	OneCarrier, TwoCarrier string
}

// Check is the answer of the slot's machine to the exchange: nil when each
// flight can use the slot of the other, and else a refusal with the need
// that does not hold. After the exchange One has TwoSlot and Two has
// OneSlot.
func (s Swap) Check() error {
	switch {
	case s.OneSlot <= 0 || s.TwoSlot <= 0:
		none := s.One
		if s.OneSlot > 0 {
			none = s.Two
		}
		return SlotDay.Refuse(none, SlotOpen, SlotExchange, fmt.Sprintf("%s holds no slot", none))
	case s.OneCarrier != s.TwoCarrier:
		return SlotDay.Refuse(s.One, SlotHeld, SlotExchange, fmt.Sprintf("%s is of %s and %s of %s", s.One, s.OneCarrier, s.Two, s.TwoCarrier))
	case s.TwoSlot < s.OneCanBe:
		return SlotDay.Refuse(s.One, SlotHeld, SlotExchange, fmt.Sprintf("%s cannot be there before %s, and the slot of %s is at %s", s.One, Clock(s.OneCanBe), s.Two, Clock(s.TwoSlot)))
	case s.OneSlot < s.TwoCanBe:
		return SlotDay.Refuse(s.Two, SlotHeld, SlotExchange, fmt.Sprintf("%s cannot be there before %s, and the slot of %s is at %s", s.Two, Clock(s.TwoCanBe), s.One, Clock(s.OneSlot)))
	}
	return nil
}
