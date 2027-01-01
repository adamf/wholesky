package laws

import (
	"strings"
	"testing"
)

// path walks a machine by hand: each event moves the thing, and the last
// state is the answer.
func path(t *testing.T, m *Machine, from State, events ...Event) State {
	t.Helper()
	s := from
	for _, e := range events {
		next, err := m.Next("a thing", s, e)
		if err != nil {
			t.Fatalf("%s: %v", m.Name, err)
		}
		s = next
	}
	return s
}

// refused says a machine has no move for an event in a state, and that the
// table has the events can for a thing in that state. The refusal lists
// the commands of those events, and not the events: see the test of what
// a command can ask.
func refused(t *testing.T, m *Machine, from State, on Event, can string) {
	t.Helper()
	_, err := m.Next("X", from, on)
	r, ok := err.(*Refusal)
	if !ok {
		t.Errorf("%s: a thing that is %s can %s", m.Name, from, on)
		return
	}
	if r.Is != from || r.Asked != on {
		t.Errorf("%s: the refusal is of a thing that is %s and was asked to %s", m.Name, r.Is, r.Asked)
	}
	var list []string
	for _, e := range m.Can(from) {
		list = append(list, string(e))
	}
	if got := strings.Join(list, ", "); got != can {
		t.Errorf("%s: a thing that is %s can %q, want %q", m.Name, from, got, can)
	}
}

// The day of a flight, each move by hand. A flight leaves, takes off,
// lands and arrives: out, off, on, in. A flight that the plan cannot
// cover is saved or cancelled. A cancelled flight is put back. A flight
// that is out is not cancelled, and a flight that is in has no move.
func TestTheDayOfAFlight(t *testing.T) {
	m := FlightDay
	if s := path(t, m, FlightScheduled, FlightRetime, FlightReassign, FlightSubstitute, FlightWait, FlightLeave, FlightTakeOff, FlightLand, FlightArrive); s != FlightIn {
		t.Errorf("a flight that leaves and arrives is %s", s)
	}
	if s := path(t, m, FlightScheduled, FlightUncover, FlightCover, FlightUncover, FlightCancel, FlightReinstate); s != FlightScheduled {
		t.Errorf("a flight that is saved, lost, cancelled and put back is %s", s)
	}
	if s := path(t, m, FlightScheduled, FlightCancel); s != FlightCancelled {
		t.Errorf("a flight that a seat cancels is %s", s)
	}
	if s := path(t, m, FlightScheduled, FlightLeave, FlightReturn); s != FlightScheduled {
		t.Errorf("a flight that returns to the gate is %s", s)
	}
	if s := path(t, m, FlightScheduled, FlightLeave, FlightTakeOff, FlightDivert); s != FlightDiverted {
		t.Errorf("a flight that lands at another airport is %s", s)
	}
	refused(t, m, FlightOut, FlightCancel, "return to the gate, take off")
	refused(t, m, FlightOff, FlightCancel, "land, land at another airport")
	refused(t, m, FlightCancelled, FlightCancel, "reinstate")
	refused(t, m, FlightCancelled, FlightLeave, "reinstate")
	refused(t, m, FlightUncovered, FlightLeave, "be covered, cancel")
	refused(t, m, FlightScheduled, FlightReinstate, "be cancelled in the plan, cancel, leave the gate, lose its aircraft or its crew, retime, substitute, take another aircraft, wait for connections")
	refused(t, m, FlightIn, FlightRetime, "")
	refused(t, m, FlightDiverted, FlightArrive, "")
	if ends := m.Ends(); len(ends) != 2 || ends[0] != FlightDiverted || ends[1] != FlightIn {
		t.Errorf("the ends of the day of a flight are %v", ends)
	}
	// The words of a refusal: what the thing is, what was asked, and what
	// can be asked.
	_, err := m.Next("UA2", FlightCancelled, FlightCancel)
	if got := err.Error(); got != "flight UA2 is cancelled and cannot cancel. It can: reinstate." {
		t.Errorf("the refusal says %q", got)
	}
}

// The state of a leg of a picture. UA2 leaves at 0950 (590) and is at ORD
// at 1200 (720).
func TestTheStateOfALeg(t *testing.T) {
	l := Leg{ID: "UA2", Dep: 590, Arr: 720}
	for _, c := range []struct {
		name string
		leg  func(Leg) Leg
		now  int
		want State
	}{
		{"before it leaves", func(l Leg) Leg { return l }, 500, FlightScheduled},
		{"cancelled by the plan", func(l Leg) Leg { l.Cancelled = true; return l }, 500, FlightUncovered},
		{"cancelled, and the world has heard", func(l Leg) Leg { l.Cancelled, l.Final = true, true; return l }, 500, FlightCancelled},
		{"left, at 1159", func(l Leg) Leg { l.Left = true; return l }, 719, FlightOff},
		{"left, at 1200", func(l Leg) Leg { l.Left = true; return l }, 720, FlightIn},
		{"left for another airport, at 1200", func(l Leg) Leg { l.Left, l.Diverted = true, true; return l }, 720, FlightDiverted},
	} {
		if got := FlightStateOf(c.leg(l), c.now); got != c.want {
			t.Errorf("%s: the leg is %s, want %s", c.name, got, c.want)
		}
	}
}

// The move from scheduled to out. UA2 has the time 1000 (600). Its
// aircraft has turned at 1110 (670): it leaves at 1110, and the aircraft
// adds 70 minutes. With the aircraft there at 0930 and the present at 1500
// (900), it leaves at 1500: the present adds 300 minutes, and the present
// minute is not the past. With a crew that is there at 1120 (680) after an
// aircraft at 1000, the crew adds 80.
func TestALegLeavesWhenTheLastNeedIsThere(t *testing.T) {
	sum := func(ws []Wait) string {
		var parts []string
		for _, w := range ws {
			parts = append(parts, w.Cause+" "+itoa(w.Min))
		}
		return strings.Join(parts, ", ")
	}
	for _, c := range []struct {
		name  string
		d     Departure
		at    int
		waits string
	}{
		{"a late aircraft", Departure{Now: -1, Standing: 600, Needs: []Ready{{What: "aircraft", At: 670}}}, 670, "aircraft 70"},
		{"an aircraft that is there", Departure{Now: -1, Standing: 600, Needs: []Ready{{What: "aircraft", At: 570}}}, 600, "aircraft 0"},
		{"a time that has passed", Departure{Now: 900, Standing: 600, Needs: []Ready{{What: "aircraft", At: 570}}}, 900, "aircraft 0, the present 300"},
		{"a time that is the present", Departure{Now: 600, Standing: 600}, 600, "the present 0"},
		{"a time that is 1 minute before the present", Departure{Now: 601, Standing: 600}, 601, "the present 1"},
		{"an aircraft and then a crew", Departure{Now: 580, Standing: 600, Needs: []Ready{{What: "aircraft", At: 600}, {What: "crew", At: 680}}}, 680, "aircraft 0, the present 0, crew 80"},
		{"the present and then a crew", Departure{Now: 700, Standing: 600, Needs: []Ready{{What: "aircraft", At: 600}, {What: "crew", At: 830}}}, 830, "aircraft 0, the present 100, crew 130"},
		{"before the day", Departure{Now: -1, Standing: 600}, 600, ""},
		// The airports hold the leg 96 minutes after this move, to 1136: at
		// 1100 (660) its time has not passed. At 1140 (700) it has, by 4
		// minutes: the leg leaves at 1140, and this move is at 1004.
		{"a hold of the airports that has not passed", Departure{Now: 660, Standing: 600, Held: 96}, 600, "the present 0"},
		{"a hold of the airports that has passed", Departure{Now: 700, Standing: 600, Held: 96}, 604, "the present 4"},
	} {
		at, waits, err := c.d.Leaves()
		if err != nil || at != c.at || sum(waits) != c.waits {
			t.Errorf("%s: it leaves at %s with the waits %q (%v), want %s with %q", c.name, Clock(at), sum(waits), err, Clock(c.at), c.waits)
		}
	}
	// A need that can never be there refuses the move.
	_, _, err := Departure{Leg: "UA2", Now: -1, Standing: 600, Needs: []Ready{{What: "aircraft", Never: true, Why: "N1 is at BOS"}}}.Leaves()
	if got := Why(err); got != "N1 is at BOS" {
		t.Errorf("a need that cannot be there: %v", err)
	}
	if Why(nil) != "" {
		t.Error("no error has a reason")
	}
}

func itoa(n int) string {
	if n < 0 {
		return "-" + itoa(-n)
	}
	if n >= 10 {
		return itoa(n/10) + string(rune('0'+n%10))
	}
	return string(rune('0' + n))
}

// An aircraft, each move by hand: it takes a leg and ends it, it becomes
// unfit and fit again, and an aircraft that is not fit flies to a place of
// repair. An aircraft on a leg takes no other leg.
func TestTheAircraft(t *testing.T) {
	m := Airframe
	if s := path(t, m, AircraftReady, AircraftTake, AircraftFinish, AircraftGround, AircraftRelease); s != AircraftReady {
		t.Errorf("an aircraft that flew, was grounded and was released is %s", s)
	}
	if s := path(t, m, AircraftReady, AircraftGround, AircraftPermit, AircraftFinish); s != AircraftReady {
		t.Errorf("an aircraft after a ferry to a place of repair is %s", s)
	}
	refused(t, m, AircraftOnLeg, AircraftTake, "end the leg")
	refused(t, m, AircraftGrounded, AircraftTake, "become fit, fly to a place of repair")
	refused(t, m, AircraftReady, AircraftFinish, "become unfit, take a leg")
	// The facts of the move that takes a leg.
	for _, c := range []struct {
		name string
		t    Taking
		want string
	}{
		{"at the origin", Taking{Tail: "N1", At: "BOS", From: "BOS"}, ""},
		{"at another airport", Taking{Tail: "N1", At: "BOS", From: "ORD"}, "aircraft N1 is on the ground, fit and cannot take a leg: N1 is at BOS. It can: swap, ferry."},
		{"gone on a later leg", Taking{Tail: "N1", At: "BOS", From: "BOS", Gone: true, GoneOn: "left BOS at 1515 on UA4"}, "aircraft N1 is on a leg and cannot take a leg: N1 left BOS at 1515 on UA4. Nothing can be asked of it."},
		{"not fit", Taking{Tail: "N1", At: "BOS", From: "BOS", Unfit: "N1 is due its check"}, "aircraft N1 is on the ground, not fit and cannot take a leg: N1 is due its check. It can: ferry."},
	} {
		got := ""
		if err := c.t.Check(); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A crew member, each move by hand: a line holder reports, flies 2 legs
// and is released. A reserve goes on call, is called out, rides a leg to a
// station and flies a leg from it. A member who flies does not call in
// sick, and a sick member flies no leg.
func TestTheCrewMember(t *testing.T) {
	m := CrewDay
	if s := path(t, m, CrewRest, CrewReport, CrewBoard, CrewLand, CrewBoard, CrewLand, CrewRelease); s != CrewRest {
		t.Errorf("a member after a duty of 2 legs is %s", s)
	}
	if s := path(t, m, CrewRest, CrewStandby, CrewCall, CrewRide, CrewLand, CrewBoard, CrewLand); s != CrewDuty {
		t.Errorf("a reserve after a ride and a leg is %s", s)
	}
	if s := path(t, m, CrewRest, CrewStandby, CrewSickEv, CrewWell); s != CrewRest {
		t.Errorf("a reserve who was sick is %s", s)
	}
	if s := path(t, m, CrewRest, CrewReport, CrewSickEv); s != CrewSick {
		t.Errorf("a member who calls in sick at the report is %s", s)
	}
	refused(t, m, CrewFlying, CrewSickEv, "end the leg")
	refused(t, m, CrewFlying, CrewBoard, "end the leg")
	refused(t, m, CrewRiding, CrewBoard, "end the leg")
	refused(t, m, CrewSick, CrewBoard, "be fit again")
	refused(t, m, CrewRest, CrewBoard, "call in sick, go on call, report")
	refused(t, m, CrewReserve, CrewBoard, "be called out, be released, call in sick")
	for _, c := range []struct {
		name string
		b    Boarding
		want string
	}{
		{"at the origin", Boarding{Who: "the crew", At: "BOS", From: "BOS"}, ""},
		{"where the crew is not told", Boarding{Who: "the crew", From: "BOS"}, ""},
		{"at another airport", Boarding{Who: "the crew", At: "BOS", From: "ORD"}, "the crew is at BOS"},
		{"gone on a later leg", Boarding{Who: "the crew", At: "BOS", From: "BOS", Gone: true, GoneOn: "left BOS at 1515 on UA4"}, "the crew left BOS at 1515 on UA4"},
		{"sick", Boarding{Who: "the crew", At: "BOS", From: "BOS", Sick: "captain C1 called in sick"}, "captain C1 called in sick"},
		{"over the limit", Boarding{Who: "the crew", At: "BOS", From: "BOS", Over: "duty 16h0m0s over the 12h0m0s limit even extended"}, "duty 16h0m0s over the 12h0m0s limit even extended"},
	} {
		if got := Why(c.b.Check()); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	if err := (Boarding{Who: "the crew", At: "BOS", From: "ORD"}).Check(); err.Error() != "crew member the crew is on duty and cannot fly a leg: the crew is at BOS. Nothing can be asked of it." {
		t.Errorf("the refusal says %q", err)
	}
}

// A slot, each move by hand, and the exchange of 2 slots. UA601 has the
// slot at 1830 (1110) and can be at the airport at 1650 (1010). UA602 has
// the slot at 1930 (1170) and can be there at 1710 (1030): each can use
// the slot of the other. A flight that can be there at 1900 (1140) at the
// earliest cannot use the slot at 1830.
func TestTheSlot(t *testing.T) {
	m := SlotDay
	if s := path(t, m, SlotOpen, SlotAssign, SlotExchange, SlotGiveBack, SlotAssign, SlotUse); s != SlotUsed {
		t.Errorf("a slot that was exchanged, given back, assigned and used is %s", s)
	}
	if s := path(t, m, SlotOpen, SlotAssign, SlotEnd); s != SlotEnded {
		t.Errorf("a slot of a programme that ended is %s", s)
	}
	refused(t, m, SlotOpen, SlotExchange, "be assigned, end with the programme")
	refused(t, m, SlotUsed, SlotExchange, "")
	refused(t, m, SlotEnded, SlotAssign, "")
	ok := Swap{One: "UA601", Two: "UA602", OneSlot: 1110, TwoSlot: 1170, OneCanBe: 1010, TwoCanBe: 1030, OneCarrier: "UA", TwoCarrier: "UA"}
	if err := ok.Check(); err != nil {
		t.Errorf("an exchange that each flight can use: %v", err)
	}
	for _, c := range []struct {
		name string
		edit func(*Swap)
		want string
	}{
		{"a flight that cannot be there", func(s *Swap) { s.TwoCanBe = 1140 }, "UA602 cannot be there before 1900, and the slot of UA601 is at 1830"},
		{"the other flight cannot be there", func(s *Swap) { s.OneCanBe = 1171 }, "UA601 cannot be there before 1931, and the slot of UA602 is at 1930"},
		{"a flight at the minute of the slot", func(s *Swap) { s.TwoCanBe = 1110 }, ""},
		{"a flight with no slot", func(s *Swap) { s.TwoSlot = 0 }, "UA602 holds no slot"},
		{"the first flight with no slot", func(s *Swap) { s.OneSlot = 0 }, "UA601 holds no slot"},
		{"2 carriers", func(s *Swap) { s.TwoCarrier = "AA" }, "UA601 is of UA and UA602 of AA"},
	} {
		s := ok
		c.edit(&s)
		if got := Why(s.Check()); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// The walk of 2 pictures: the change of each flight is a chain of moves.
// UA2 leaves at 0950 (590) and is at ORD at 1200 (720).
func TestTheChangeOfAFlightIsAChainOfMoves(t *testing.T) {
	at := func(now int, edit func(*Leg)) Picture {
		p := day()
		p.Now = now
		if edit != nil {
			edit(&p.Legs[1])
		}
		return p
	}
	left := func(l *Leg) { l.Left = true }
	// Scheduled at 0900 and in at 1300: leave, take off, land, arrive.
	only(t, "a flight that flew", Walked(at(540, nil), at(780, left)), "")
	// Out at 1000, and then scheduled again: no command has a flight
	// return to the gate.
	only(t, "a flight that left and has not", Walked(at(600, left), at(610, nil)), Moved, "UA2 was off and is scheduled")
	// Out at 1000, and then cancelled.
	only(t, "a flight that left and is cancelled", Walked(at(600, left), at(610, func(l *Leg) { l.Cancelled, l.Final = true, true })), Moved, "was off and is cancelled")
	// In at 1300, and then out again at 1310 with a new time of arrival.
	only(t, "a flight that arrived and is in the air", Walked(at(780, left), at(790, func(l *Leg) { l.Left, l.Arr = true, 900 })), Moved, "was in and is off")
	// Out at 1000, and out at 1010 with another time of departure.
	only(t, "a flight that left 2 times", Walked(at(600, left), at(610, func(l *Leg) { l.Left, l.Dep = true, 605 })), Moved, "left at 0950, and now it left at 1005")
	// Cancelled and put back, and uncovered and saved.
	only(t, "a flight that is put back", Walked(at(500, func(l *Leg) { l.Cancelled, l.Final = true, true }), at(510, nil)), "")
	only(t, "a flight that is saved", Walked(at(500, func(l *Leg) { l.Cancelled = true }), at(510, nil)), "")
}

// The invariants of a class are the laws of the class. The day of the
// tests with N1 at DEN and with UA2 and no first officer breaks L1, of the
// aircraft, and L5, of the crew member.
func TestTheInvariantsOfAClass(t *testing.T) {
	p := day()
	p.Aircraft[0].Start = "DEN"
	p.Members[1].Tasks = p.Members[1].Tasks[:1]
	only(t, "the aircraft", Invariants(ClassAircraft, p), Place, "N1 is at DEN")
	only(t, "the crew member", Invariants(ClassCrew, p), HasCrew, "0 of 1 first officer")
	only(t, "the flight", Invariants(ClassFlight, p), "")
	for _, r := range Rules {
		switch r.Law {
		case Again, Trial, Choice, TrueAnswer:
			if r.Class != "" {
				t.Errorf("%s is a law of a change, and has the class %q", r.Law, r.Class)
			}
		default:
			if r.Class == "" {
				t.Errorf("%s has no class", r.Law)
			}
		}
	}
}

// The refusal of a command says what the carrier can ask next: the
// commands of the moves from the state, and not the events. The table has
// 8 moves from scheduled. 5 have a command: retime, swap (the flight takes
// another aircraft), substitute, wait N (the answer of the decision of a
// wait, with its minutes) and cancel. To leave the gate, to lose its aircraft or its crew and to be
// cancelled in the plan have none: no party asks them. A flight that is
// uncovered can be covered by 6 commands, or cancelled. A flight that is cancelled can be reinstated.
// A flight that is out has 2 moves in the table, return to the gate and
// take off, and neither has a command: nothing can be asked of it.
func TestTheRefusalOfACommandListsWhatACommandCanAsk(t *testing.T) {
	cases := []struct {
		is    State
		asked Event
		moves int
		want  string
	}{
		{FlightScheduled, FlightReinstate, 8, "flight UA1 from ORD is scheduled and cannot reinstate. It can: retime, swap, substitute, wait N, cancel."},
		{FlightUncovered, FlightCover, 2, "flight UA1 from ORD is uncovered and cannot be covered. It can: swap, ferry, position, reserves, retime, reinstate, cancel."},
		{FlightCancelled, FlightCancel, 1, "flight UA1 from ORD is cancelled and cannot cancel. It can: reinstate."},
		{FlightOut, FlightRetime, 2, "flight UA1 from ORD is out and cannot retime. Nothing can be asked of it."},
		{FlightOff, FlightCancel, 2, "flight UA1 from ORD is off and cannot cancel. Nothing can be asked of it."},
		{FlightIn, FlightCancel, 0, "flight UA1 from ORD is in and cannot cancel. Nothing can be asked of it."},
	}
	for _, c := range cases {
		if got := len(FlightDay.Can(c.is)); got != c.moves {
			t.Errorf("the table has %d moves from %s, want %d", got, c.is, c.moves)
		}
		r := FlightDay.Refuse("UA1 from ORD", c.is, c.asked, "")
		if r.Error() != c.want || r.Is != c.is || r.Asked != c.asked {
			t.Errorf("the refusal of %s for a flight that is %s:\n got %s\nwant %s", c.asked, c.is, r.Error(), c.want)
		}
	}
	if r := FlightDay.Refuse("UA1 from ORD", FlightScheduled, FlightReinstate, "it was not cancelled"); r.Why != "it was not cancelled" || r.Class != ClassFlight || r.Subject != "UA1 from ORD" {
		t.Errorf("the refusal keeps its reason, its class and its subject: %+v", r)
	}
	// Each machine that is registered is sound with its commands, and a
	// command is 1 line.
	for _, m := range Machines() {
		if err := m.Sound(); err != nil {
			t.Error(err)
		}
	}
}
