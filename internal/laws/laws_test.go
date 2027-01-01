package laws

import (
	"strconv"
	"strings"
	"testing"
)

// The day of the tests. N1 begins at ORD. UA1 leaves ORD at 0700 (420) and
// is at BOS at 0900 (540). UA2 leaves BOS at 0950 (590) and is at ORD at
// 1200 (720). The turn is 30 minutes and the least block 100. Captain C1
// and first officer F1 report at 0600 (360) and fly both legs. The duty
// ends 15 minutes after the last arrival: at 1215, 375 minutes after the
// report. Its limit is 840 minutes and 480 minutes of flying: the 2 legs
// are 120 and 130 minutes, 250.
func day() Picture {
	needs := func() map[string]int { return map[string]int{"captain": 1, "first officer": 1} }
	return Picture{Carrier: "UA", Now: -1, Crewed: true,
		Limits:   Limits{CrewConnect: 40, PositionConnect: 30},
		Aircraft: []Aircraft{{Tail: "N1", Start: "ORD"}, {Tail: "N2", Start: "BOS"}},
		Legs: []Leg{
			{ID: "UA1", Aircraft: "N1", From: "ORD", To: "BOS", SchedDep: 420, SchedArr: 540, Dep: 420, Arr: 540, Earliest: 420, Turn: 30, MinBlock: 100, Needs: needs()},
			{ID: "UA2", Aircraft: "N1", From: "BOS", To: "ORD", SchedDep: 590, SchedArr: 720, Dep: 590, Arr: 720, Earliest: 590, Turn: 30, MinBlock: 100, Needs: needs()},
		},
		Members: []Member{
			{ID: "C1", Position: "captain", Start: "ORD", Tasks: []Task{{Leg: "UA1"}, {Leg: "UA2"}}, Report: 360, Release: 15, FDP: []int{840, 840}, Block: 480},
			{ID: "F1", Position: "first officer", Start: "ORD", Tasks: []Task{{Leg: "UA1"}, {Leg: "UA2"}}, Report: 360, Release: 15, FDP: []int{840, 840}, Block: 480},
		},
	}
}

// only says the violations are of 1 law, each with its words, and no more.
func only(t *testing.T, name string, got []Violation, law Law, words ...string) {
	t.Helper()
	if len(got) != len(words) {
		t.Errorf("%s: %d violations, want %d: %v", name, len(got), len(words), got)
		return
	}
	for i, w := range words {
		if got[i].Law != law || !strings.Contains(got[i].Text, w) {
			t.Errorf("%s: violation %d is %v, want %s with %q", name, i, got[i], law, w)
		}
	}
}

func TestADayThatObeysEachLawHasNoViolation(t *testing.T) {
	only(t, "the day of the tests", Check(day()), "")
}

// L1. N1 flies UA1 to BOS and is there at 0900. A leg of N1 that leaves
// ORD at 1400 has no aircraft at ORD.
func TestAnAircraftIsIn1Place(t *testing.T) {
	p := day()
	p.Legs[1] = Leg{ID: "UA3", Aircraft: "N1", From: "ORD", To: "BOS", SchedDep: 840, SchedArr: 960, Dep: 840, Arr: 960, Earliest: 840}
	p.Members = nil
	p.Crewed = false
	only(t, "a leg from another airport", Check(p), Place, "N1 is at BOS (after UA1, in at 0900), and UA3 leaves ORD at 1400")
	// The schedule of a recorded day has the gap itself: Check passes it,
	// and Lines does not.
	p.Legs[1].GapAfter = "UA1"
	only(t, "a gap of the schedule", Check(p), "")
	// The gap is passed only after the leg that the schedule has before it.
	p.Legs[1].GapAfter = "UA7"
	only(t, "a gap after another leg", Check(p), Place, "N1 is at BOS (after UA1, in at 0900), and UA3 leaves ORD at 1400")
	p.Legs[1].GapAfter = "UA1"
	only(t, "a gap of the schedule in a manifest", Lines(p.Legs), Place, "N1 is at BOS (after UA1, in at 0900), and UA3 leaves ORD at 1400")
	// The first leg leaves from where the aircraft began the day.
	p = day()
	p.Aircraft[0].Start = "DEN"
	only(t, "the first leg", Check(p), Place, "N1 is at DEN (the day began with it there), and UA1 leaves ORD at 0700")
	// A cancelled leg does not move the aircraft: N1 stays at ORD.
	p = day()
	p.Legs[0].Cancelled = true
	p.Members = nil
	p.Crewed = false
	only(t, "after a cancelled leg", Check(p), Place, "N1 is at ORD (the day began with it there), and UA2 leaves BOS at 0950")
	// A ferry is a leg: it brings N1 to BOS at 0930 (570), 20 minutes
	// before UA2, and its turn is 20.
	p.Legs = append(p.Legs, Leg{ID: "UA9001", Ferry: true, Aircraft: "N1", From: "ORD", To: "BOS", SchedDep: 450, SchedArr: 570, Dep: 450, Arr: 570, Earliest: 450})
	p.Legs[1].Turn = 20
	only(t, "after a ferry", Check(p), "")
}

// L2. UA1 is at BOS at 0900 and the turn is 30 minutes: UA2 leaves at 0930
// (570) or later.
func TestAnAircraftDoes1ThingAtATime(t *testing.T) {
	for _, c := range []struct {
		dep  int
		want string
	}{
		{530, "UA2 leaves at 0850, and N1 is in the air on UA1 until 0900"},
		{560, "UA2 leaves at 0920, 20 minutes after UA1 arrived at 0900: the turn is 30 minutes"},
		{569, "UA2 leaves at 0929, 29 minutes after UA1 arrived at 0900: the turn is 30 minutes"},
		{570, ""},
	} {
		p := day()
		p.Members, p.Crewed = nil, false
		p.Legs[1].Dep, p.Legs[1].Arr, p.Legs[1].Earliest, p.Legs[1].SchedDep = c.dep, c.dep+130, c.dep, c.dep
		if c.want == "" {
			only(t, Clock(c.dep), Check(p), "")
		} else {
			only(t, Clock(c.dep), Check(p), OneThing, c.want)
		}
	}
}

// L3. The least block is 100 minutes: UA1, off at 0700, is not at BOS
// before 0840 (520).
func TestALegTakesTime(t *testing.T) {
	p := day()
	p.Legs[0].Arr = 519
	only(t, "99 minutes", Check(p), TakesTime, "UA1 takes 99 minutes from ORD to BOS, and the least is 100")
	p.Legs[0].Arr = 520
	only(t, "100 minutes", Check(p), "")
}

// L4. A member is where the member's last leg landed, and is on 1 leg at a
// time. F1 comes off UA1 at BOS at 0900. On another aircraft, N2, the
// connection is 40 minutes: a leg of N2 from BOS has F1 from 0940 (580).
func TestACrewMemberIsIn1PlaceAndDoes1Thing(t *testing.T) {
	other := func(from string, dep int) Picture {
		p := day()
		p.Legs[1] = Leg{ID: "UA7", Aircraft: "N2", From: from, To: "ORD", SchedDep: dep, SchedArr: dep + 130, Dep: dep, Arr: dep + 130, Earliest: dep}
		p.Aircraft[1].Start = from
		p.Legs[0].Needs = nil
		p.Members = p.Members[1:]
		p.Members[0].Tasks = []Task{{Leg: "UA1"}, {Leg: "UA7"}}
		return p
	}
	only(t, "at another airport", Check(other("DEN", 700)), CrewPlace, "first officer F1 is at BOS (after UA1, in at 0900), and UA7 leaves DEN at 1140")
	only(t, "in the air", Check(other("BOS", 530)), CrewPlace, "UA7 leaves at 0850, and first officer F1 is on UA1 until 0900")
	only(t, "20 minutes", Check(other("BOS", 560)), CrewPlace, "UA7 leaves at 0920, 20 minutes after first officer F1 came in on UA1 at 0900: the connection is 40 minutes")
	only(t, "39 minutes", Check(other("BOS", 579)), CrewPlace, "39 minutes after")
	only(t, "40 minutes", Check(other("BOS", 580)), "")
	// On the same aircraft the member needs no connection: the turn of the
	// aircraft is the limit, and that is L2.
	p := day()
	p.Legs[1].Turn = 0
	p.Legs[1].Dep, p.Legs[1].SchedDep, p.Legs[1].Earliest = 540, 540, 540
	only(t, "the same aircraft", Check(p), "")
	// The first leg leaves from where the member began.
	p = day()
	p.Members[0].Start = "BOS"
	only(t, "the first leg", Check(p), CrewPlace, "captain C1 is at BOS (the duty began there), and UA1 leaves ORD at 0700")
	// A reserve from LAX rides UA4 to ORD, in at 0500 (300), and works UA5
	// from ORD. The connection after a ride is 30 minutes: 0530 (330).
	ride := func(dep int) Picture {
		return Picture{Now: -1, Crewed: true, Limits: Limits{CrewConnect: 40, PositionConnect: 30},
			Legs: []Leg{
				{ID: "UA4", Aircraft: "N4", From: "LAX", To: "ORD", SchedDep: 60, SchedArr: 300, Dep: 60, Arr: 300, Earliest: 60},
				{ID: "UA5", Aircraft: "N1", From: "ORD", To: "BOS", SchedDep: dep, SchedArr: dep + 120, Dep: dep, Arr: dep + 120, Earliest: dep},
			},
			Members: []Member{{ID: "R1", Position: "captain", Start: "LAX", Tasks: []Task{{Leg: "UA4", Ride: true}, {Leg: "UA5"}}}}}
	}
	only(t, "29 minutes after a ride", Check(ride(329)), CrewPlace, "UA5 leaves at 0529, 29 minutes after captain R1 came in on UA4 at 0500: the connection is 30 minutes")
	only(t, "30 minutes after a ride", Check(ride(330)), "")
	// A member who rides a leg does not work it: UA4 has no need in this
	// picture, and a reserve who is at LAX is not at ORD without the ride.
	p = ride(330)
	p.Members[0].Tasks = p.Members[0].Tasks[1:]
	only(t, "with no ride", Check(p), CrewPlace, "captain R1 is at LAX (the duty began there), and UA5 leaves ORD at 0530")
}

// L5. A leg that leaves has its crew.
func TestALegThatLeavesHasItsCrew(t *testing.T) {
	// UA2 with no first officer.
	p := day()
	p.Members[1].Tasks = p.Members[1].Tasks[:1]
	only(t, "a seat with nobody", Check(p), HasCrew, "UA2 leaves at 0950 with 0 of 1 first officer")
	// A cancelled leg needs nobody.
	p.Legs[1].Cancelled = true
	only(t, "a cancelled leg", Check(p), "")
	// A member who rides a leg does not fill a seat of it.
	p = day()
	p.Members[0].Tasks[1].Ride = true
	only(t, "a member who rides", Check(p), HasCrew, "UA2 leaves at 0950 with 0 of 1 captain")
	// A sick member flies no leg that is still to leave.
	p = day()
	p.Members[0].Sick = true
	only(t, "a sick captain", Check(p), HasCrew, "UA1 has captain C1, who is sick", "UA2 has captain C1, who is sick")
	p.Legs[0].Left, p.Legs[1].Left = true, true
	only(t, "legs that left before the sick call", Check(p), "")
	// The duty: report at 0600 (360), 840 minutes, and 15 minutes after the
	// last arrival. UA2 is at the gate at 1945 (1185) at the latest:
	// 1185 + 15 - 360 = 840. At 1946 the duty is 841 minutes.
	late := func(arr int) Picture {
		p := day()
		p.Legs[1].Dep, p.Legs[1].Arr = arr-130, arr
		p.Legs[1].Waits = []Wait{{"late aircraft", arr - 130 - 590}}
		p.Members = p.Members[:1]
		p.Legs[0].Needs, p.Legs[1].Needs = nil, nil
		return p
	}
	only(t, "840 minutes", Check(late(1185)), "")
	only(t, "841 minutes", Check(late(1186)), HasCrew, "UA2 ends the duty of captain C1 at 2001, 841 minutes after the report at 0600: the limit with 2 legs is 840")
	// The desk decides at the gate: 20 minutes of de-icing after that are
	// not held against the limit.
	p = late(1205)
	p.Legs[1].GateArr = 1185
	only(t, "a wait after the gate", Check(p), "")
	// The limit is by the count of the legs: 900 minutes with 1 leg.
	p = late(1186)
	p.Members[0].FDP = []int{900, 840}
	p.Members[0].Tasks = p.Members[0].Tasks[1:]
	p.Members[0].Start = "BOS"
	only(t, "1 leg", Check(p), "")
	// The flying: 120 and 130 minutes are 250.
	p = day()
	p.Members[0].Block = 249
	only(t, "249 minutes of flying", Check(p), HasCrew, "UA2 gives captain C1 250 minutes of flying: the limit is 249")
	p.Members[0].Block = 250
	only(t, "250 minutes of flying", Check(p), "")
	// The flying is held at the decision on a leg (14 CFR 117.11). The 2
	// legs are the limit of 250 minutes and no more. UA2 then waits 1
	// minute for a gate at ORD, and is in at 1201: the captain has flown
	// 251 minutes. The desk decided at the gate at BOS with 250, and a
	// wait that comes after the take-off is no breach (117.11(b)). The
	// owner's world had "541 minutes of flying: the limit is 540" for such
	// a minute on 1 January 2027.
	p.Legs[1].Arr, p.Legs[1].GateArr = 721, 720
	only(t, "a wait for a gate after the decision", Check(p), "")
	// A leg that the desk gives the captain with 251 minutes is a breach.
	p.Legs[1].GateArr = 0
	only(t, "251 minutes at the decision", Check(p), HasCrew, "UA2 gives captain C1 251 minutes of flying: the limit is 250")
	// The tower holds UA2 at its gate for 10 minutes after the decision:
	// it leaves at 1000 and is in at 1210. The desk had 0950 and 1200. The
	// hold is not flying that the desk gave: 250.
	p = day()
	p.Members[0].Block = 250
	p.Legs[1].Dep, p.Legs[1].Arr, p.Legs[1].GateDep, p.Legs[1].GateArr = 600, 730, 590, 720
	p.Legs[1].Waits = []Wait{{"tower", 10}}
	only(t, "a hold at the gate after the decision", Check(p), "")
	// The wait of a leg is in the flying when the next leg is decided.
	// UA2 waited 1 minute for its gate: 251 minutes flown. UA3 leaves ORD
	// at 1300 and is at BOS at 1500: 120 minutes more are 371. With a
	// limit of 371 the captain flies it, and with 370 the captain does
	// not.
	third := func(limit int) Picture {
		p := day()
		p.Legs[1].Arr, p.Legs[1].GateArr = 721, 720
		p.Legs = append(p.Legs, Leg{ID: "UA3", Aircraft: "N1", From: "ORD", To: "BOS", SchedDep: 780, SchedArr: 900, Dep: 780, Arr: 900, Earliest: 780, Turn: 30, MinBlock: 100,
			Needs: map[string]int{"captain": 1, "first officer": 1}})
		for i := range p.Members {
			p.Members[i].Tasks = append(p.Members[i].Tasks, Task{Leg: "UA3"})
			p.Members[i].FDP = []int{840, 840, 840}
		}
		p.Members[0].Block = limit
		return p
	}
	only(t, "371 minutes at the decision on the third leg", Check(third(371)), "")
	only(t, "the wait of the second leg at the decision on the third", Check(third(370)), HasCrew, "UA3 gives captain C1 371 minutes of flying: the limit is 370")
	// A member is qualified for 1 fleet: a pilot of the regional fleet does
	// not fly a narrow-body leg.
	p = day()
	p.Legs[1].Fleet, p.Members[0].Fleet, p.Members[1].Fleet = "narrowbody", "narrowbody", "regional"
	only(t, "a pilot of another fleet", Check(p), HasCrew, "UA2 needs a narrowbody crew, and first officer F1 is qualified for regional")
	p.Members[1].Fleet = "narrowbody"
	only(t, "a pilot of the fleet", Check(p), "")
	// A picture that names no crews is not held against L4 and L5.
	p = day()
	p.Members, p.Crewed = nil, false
	only(t, "no crews named", Check(p), "")
}

// L6. At 1000 (600), UA2 has not left and its time is 0950 (590).
func TestNothingLeavesInThePast(t *testing.T) {
	p := day()
	p.Now = 600
	p.Legs[0].Left = true
	only(t, "10 minutes in the past", Check(p), NoPast, "UA2 has not left and leaves at 0950: it is 1000 now")
	p.Legs[1].Left = true
	only(t, "a leg that left", Check(p), "")
	p.Legs[1].Left, p.Legs[1].Cancelled = false, true
	only(t, "a cancelled leg", Check(p), "")
	// The loop flies a departure in the turn that ends after its time: with
	// turns of 10 minutes, UA2 can be on the ground until 1000.
	p = day()
	p.Now, p.Grace = 600, 10
	p.Legs[0].Left = true
	only(t, "in the turn of the loop", Check(p), "")
	p.Now = 601
	only(t, "after the turn of the loop", Check(p), NoPast, "UA2 has not left and leaves at 0950: it is 1001 now")
	// Before the day nothing is in the past.
	p.Now = -1
	only(t, "before the day", Check(p), "")
}

// L7. UA2 does not leave before 0950, and not before its slot. A delay of
// 60 minutes has causes that make 60.
func TestALegLeavesWhenTheLastThingIsThere(t *testing.T) {
	p := day()
	p.Legs[1].Dep, p.Legs[1].Arr = 580, 710
	only(t, "before the schedule", Check(p), Causes, "UA2 leaves at 0940, before its time of 0950")
	// A slot that lets it leave at 1010 (610).
	p = day()
	p.Legs[1].Slot = 610
	only(t, "before the slot", Check(p), Causes, "UA2 leaves at 0950, before its slot lets it leave at 1010")
	p.Legs[1].Dep, p.Legs[1].Arr, p.Legs[1].Waits = 610, 740, []Wait{{"slot", 20}}
	only(t, "at the slot", Check(p), "")
	// 60 minutes late, at 1050 (650).
	p = day()
	p.Legs[1].Dep, p.Legs[1].Arr = 650, 780
	only(t, "no cause", Check(p), Causes, "UA2 leaves 60 minutes late, and it has no cause")
	p.Legs[1].Waits = []Wait{{"late aircraft", 40}, {"crew", 0}}
	only(t, "causes of 40", Check(p), Causes, "UA2 leaves 60 minutes late, and its causes make 40 (late aircraft 40)")
	p.Legs[1].Waits = []Wait{{"late aircraft", 40}, {"crew", 20}}
	only(t, "causes of 60", Check(p), "")
}

// L8, L10 and L11: 2 pictures that a law says are the same.
func TestTwoPicturesThatALawSaysAreTheSame(t *testing.T) {
	a, b := day(), day()
	only(t, "the same day", Same(Again, "after the plan was made again", a, b), "")
	b.Legs[1].Dep, b.Legs[1].Arr = 620, 750
	only(t, "a leg that moved", Same(Again, "after the plan was made again", a, b), Again, "UA2 leaves at 1020 where it left at 0950 after the plan was made again")
	b = day()
	b.Legs[1].Arr = 730
	only(t, "a leg that lands later", Same(Trial, "after the trial", a, b), Trial, "UA2 arrives at 1210 where it arrived at 1200 after the trial")
	b = day()
	b.Legs[1].Cancelled = true
	only(t, "a leg that a trial cancelled", Same(Trial, "after the trial", a, b), Trial, "UA2 is cancelled after the trial")
	only(t, "a leg that a trial put back", Same(Trial, "after the trial", b, a), Trial, "UA2 is no longer cancelled after the trial")
	b = day()
	b.Legs[1].Aircraft = "N2"
	only(t, "another aircraft", Same(Choice, "in the second run", a, b), Choice, "UA2 has N2 where it had N1 in the second run")
	b = day()
	b.Members[1].Tasks = b.Members[1].Tasks[:1]
	only(t, "another crew", Same(Choice, "in the second run", a, b), Choice, "F1 has the legs [UA1] where the member had [UA1, UA2] in the second run")
	b = day()
	b.Legs = append(b.Legs, Leg{ID: "UA9001", Ferry: true})
	only(t, "a new leg", Same(Trial, "after the trial", a, b), Trial, "UA9001 is a new leg after the trial")
	only(t, "a leg that is gone", Same(Trial, "after the trial", b, a), Trial, "UA9001 is no longer a leg of the day after the trial")
}

// L9. UA601 has the slot at 1830 (1110) and UA602 the slot at 1930
// (1170). The schedule has UA601 at the airport at 1650 (1010) and UA602
// at 1710 (1030). After an exchange UA601 has 1930 and UA602 has 1830.
func TestAnExchangeExchanges(t *testing.T) {
	pic := func(a, b, schedB int) Picture {
		return Picture{Legs: []Leg{{ID: "UA601", SlotAt: a, SchedArr: 1010}, {ID: "UA602", SlotAt: b, SchedArr: schedB}}}
	}
	before := pic(1110, 1170, 1030)
	only(t, "the 2 times", Exchanged(before, pic(1170, 1110, 1030), "UA601", "UA602"), "")
	// UA602 at 1800 (1080) is a time that no leg had.
	only(t, "a time that is made", Exchanged(before, pic(1170, 1080, 1030), "UA601", "UA602"), Exchanges,
		"UA601 had the slot at 1830 and UA602 the slot at 1930: after the exchange they have 1930 and 1800")
	// A leg whose schedule has it at the airport at 1900 (1140) cannot have
	// the slot at 1830.
	late := pic(1110, 1170, 1140)
	only(t, "a time that the leg cannot be at", Exchanged(late, pic(1170, 1110, 1140), "UA601", "UA602"), Exchanges,
		"UA602 has the slot at 1830, and its schedule has it there at 1900")
	only(t, "a leg that is not there", Exchanged(before, before, "UA601", "UA999"), Exchanges, "are not 2 legs of the day")
}

// L12. An answer is true.
func TestAnAnswerIsTrue(t *testing.T) {
	a := day()
	// The plan has UA2 cancelled and the world has not heard it.
	cancelled := day()
	cancelled.Legs[1].Cancelled = true
	heard := day()
	heard.Legs[1].Cancelled, heard.Legs[1].Final = true, true
	no := Answer{Kind: "cancel", Leg: "UA2", Said: "UA2 is already cancelled"}
	only(t, "already cancelled, and it is not final", Answered(cancelled, cancelled, no), TrueAnswer, `the cancel said "UA2 is already cancelled", and the world has heard no cancellation of UA2`)
	only(t, "already cancelled, and it is final", Answered(heard, heard, no), "")
	only(t, "a cancel that is done", Answered(a, heard, Answer{Kind: "cancel", Leg: "UA2", Done: true}), "")
	only(t, "a cancel that is not done", Answered(a, a, Answer{Kind: "cancel", Leg: "UA2", Done: true}), TrueAnswer, "the cancel said done, and UA2 is not cancelled")
	only(t, "a reinstate that is done", Answered(heard, a, Answer{Kind: "reinstate", Leg: "UA2", Done: true}), "")
	only(t, "a reinstate that is not done", Answered(heard, cancelled, Answer{Kind: "reinstate", Leg: "UA2", Done: true}), TrueAnswer, "the reinstate said done, and UA2 is cancelled")
	// UA2 is 60 minutes late, at 1050 (650). A retime to 30 minutes that
	// says done has it at 1020 (620).
	late := day()
	late.Legs[1].Dep, late.Legs[1].Arr = 650, 780
	retime := Answer{Kind: "retime", Leg: "UA2", Minutes: 30, Done: true}
	only(t, "a retime that did not shorten the delay", Answered(late, late, retime), TrueAnswer, "the retime said done for 30 minutes, and UA2 leaves at 1050, 60 minutes after its time of 0950")
	at := day()
	at.Legs[1].Dep, at.Legs[1].Arr = 620, 750
	only(t, "a retime that did", Answered(late, at, retime), "")
	only(t, "a retime that says no", Answered(late, late, Answer{Kind: "retime", Leg: "UA2", Minutes: 30, Said: "UA2 is 60 minutes late for its aircraft"}), "")
}

// Each law has its number, a name, 1 sentence and its limits, and the
// minutes of a day after the first say so.
func TestEachLawHasItsWords(t *testing.T) {
	if len(Rules) != 14 {
		t.Fatalf("%d laws, want 14", len(Rules))
	}
	for i, r := range Rules {
		if want := Law("L" + strconv.Itoa(i+1)); r.Law != want {
			t.Errorf("law %d has the number %s", i+1, r.Law)
		}
		if r.Name == "" || r.Sentence == "" || r.Limits == "" || strings.Count(r.Sentence, ".") != 1 {
			t.Errorf("%s has no name, no limits, or not 1 sentence: %+v", r.Law, r)
		}
		if RuleOf(r.Law).Name != r.Name {
			t.Errorf("RuleOf(%s) is %+v", r.Law, RuleOf(r.Law))
		}
	}
	if Clock(1500) != "0100+1" || Clock(590) != "0950" || Clock(-1) != "-1" {
		t.Errorf("the clock says %s, %s and %s", Clock(1500), Clock(590), Clock(-1))
	}
}

// The violations come in the order of the laws and then of the subjects,
// so that 2 runs print the same list.
func TestTheViolationsHaveAnOrder(t *testing.T) {
	p := day()
	p.Now = 600
	p.Legs[0].Arr = 519                         // L3 on UA1
	p.Members[1].Tasks = p.Members[1].Tasks[:1] // L5 on UA2
	p.Legs[0].Left = true                       // UA2 has not left: L6
	p.Aircraft[0].Start = "DEN"                 // L1 on N1
	got := Check(p)
	var laws []string
	for _, v := range got {
		laws = append(laws, string(v.Law)+" "+v.Subject)
	}
	if s := strings.Join(laws, ", "); s != "L1 N1, L3 UA1, L5 UA2, L6 UA2" {
		t.Errorf("the order is %s", s)
	}
}
