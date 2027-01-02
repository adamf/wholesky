package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// oneTime holds a flight against N1 after a step of a walk: the day's
// plan, the carrier's departure control, distribution and each booking
// that was told have 1 time. want is the flight's delay in minutes.
func oneTime(t *testing.T, step string, s *Sim, tn *host.Tenant, f world.Flight, want int) {
	t.Helper()
	ctx := context.Background()
	if got := s.fateOf(f).DepDelay; got != want {
		t.Errorf("%s: the plan has %s %d minutes late, want %d", step, flightName(f), got, want)
	}
	parties, _ := tn.TimesKnown(ctx, f, s.BookingDate)
	for _, k := range parties {
		if k.Dep != f.DepMin+want {
			t.Errorf("%s: %s holds the departure of %s at %s, want %s", step, k.Party, flightName(f), hhmm(k.Dep), hhmm(f.DepMin+want))
		}
	}
	if _, breaches := tn.TimeBreaches(ctx, s.minuteOf(f.Carrier), true); len(breaches) != 0 {
		t.Errorf("%s: %v", step, breaches)
	}
}

// Distribution holds the last time of a flight. The world is that of the
// routings at 06:00. A passenger books BA0102, XAA to XBB from 12:00 to
// 13:40, through the distribution system, which holds the booking.
//
// BA gives the flight 60 minutes, then 150, then 30, then 0. After each,
// the answer has the time, the plan has it, and the distribution system's
// segment has it: 13:00, 14:30, 12:30 and 12:00. Until 31 December 2026
// the system kept 13:00, the plan kept 150 minutes when 30 were asked,
// and each answer said "retimed".
//
// The same time again is no move: the lever refuses, and says that each
// party holds the time.
func TestDistributionHoldsTheLastTimeOfAFlight(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "United States")
	s.clock.Sync(time.Now(), 360, 0)
	ba, f := s.Tenants["BA"], by["BA0102"]
	res, err := s.Book(ctx, f, "Y", 0, "RETIME")
	if err != nil {
		t.Fatal(err)
	}
	settleAll(t, s, []string{res.PNR.RecordLocator})
	w := seatWorld{s}
	held := func(want string) {
		t.Helper()
		got := "no record"
		for until := time.Now().Add(20 * time.Second); time.Now().Before(until); time.Sleep(25 * time.Millisecond) {
			rec, err := s.GDSStore.GetPNR(ctx, res.PNR.RecordLocator)
			if err == nil && len(rec.Segments) > 0 {
				if got = rec.Segments[0].DepartTime + " " + rec.Segments[0].Status; got == want+" TK" {
					return
				}
			}
		}
		t.Fatalf("the distribution system holds the segment at %s, want %s TK", got, want)
	}
	for _, c := range []struct {
		minutes int
		at      string
	}{{60, "1300"}, {150, "1430"}, {30, "1230"}, {0, "1200"}} {
		step := fmt.Sprintf("with %d minutes", c.minutes)
		answer, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: c.minutes})
		if err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if want := fmt.Sprintf("leaves at %s (+%d)", c.at, c.minutes); !strings.Contains(answer, want) || !strings.Contains(answer, "ASM TIM to distribution") {
			t.Errorf("%s the answer is %q, want %q and the message to distribution in it", step, answer, want)
		}
		held(c.at)
		oneTime(t, step, s, ba, f, c.minutes)
	}
	if _, note, _, _ := ba.DayNotes(f, s.BookingDate); !strings.Contains(note, "on its schedule again") {
		t.Errorf("the airport's note of the flight is %q, want that it is on its schedule again", note)
	}
	_, err = w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: 0})
	var refused *laws.Refusal
	if !errors.As(err, &refused) || refused.Asked != laws.FlightRetime || refused.Is != laws.FlightScheduled || !strings.Contains(refused.Why, "it leaves at 1200 (+0) already") {
		t.Errorf("the same time again: %v, want the refusal of a retime that changes nothing", err)
	}

	// The plan moves the time with no command: the flight's aircraft is
	// late, and the flight leaves at 13:30. What a running world reports
	// has the breach of N1: the airport and distribution hold 12:00. In
	// the next minute of the world the carrier tells them, and the breach
	// is gone.
	n1 := func() LawCheck {
		t.Helper()
		for _, c := range s.Invariants().Laws {
			if c.Law == "N1" {
				return c
			}
		}
		t.Fatal("the report of a running world has no law N1")
		return LawCheck{}
	}
	if c := n1(); c.Checked != 1 || c.Breaches != 0 {
		t.Errorf("with each party at 12:00 the world reports %+v, want 1 flight and no breach", c)
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.LateAircraft = 90, 90, 90 })
	if c := n1(); c.Checked != 1 || c.Breaches != 2 || c.First == nil || !strings.Contains(c.First.Text, "departure control has the departure at 1200") || !strings.Contains(c.First.Text, "the flight leaves at 1330") {
		t.Errorf("with the plan at 13:30 and the parties at 12:00 the world reports %+v, want 2 breaches, the first of the airport", c)
	}
	ba.AtTheAirport(361)
	held("1330")
	oneTime(t, "after the plan moved the time", s, ba, f, 90)
	if c := n1(); c.Breaches != 0 {
		t.Errorf("after the carrier told the parties the world reports %+v, want no breach", c)
	}

	// The pass tells a change of status, and no smaller move. The plan
	// moves the flight to 13:40, 10 minutes from the 13:30 that each party
	// holds: nobody is told, the segment keeps 13:30, and no law is broken.
	// Then the plan moves it to 14:05, 35 minutes from 13:30: the carrier
	// tells each party, and the segment has 14:05.
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.LateAircraft = 100, 100, 100 })
	ba.AtTheAirport(362)
	if c := n1(); c.Checked != 1 || c.Breaches != 0 {
		t.Errorf("with the plan 10 minutes from the time that was told the world reports %+v, want no breach", c)
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.LateAircraft = 125, 125, 125 })
	if parties, _ := ba.TimesKnown(ctx, f, s.BookingDate); len(parties) < 2 || parties[1].Dep != 720+90 {
		t.Errorf("after a move of 10 minutes the parties hold %+v, want distribution at 13:30 still", parties)
	}
	if c := n1(); c.Breaches != 2 {
		t.Errorf("with the plan 35 minutes from the time that was told the world reports %+v, want 2 breaches", c)
	}
	ba.AtTheAirport(363)
	held("1405")
	oneTime(t, "after the plan moved the time by 35 minutes", s, ba, f, 125)

	// A cancellation and a reinstatement are tellings too. BA cancels the
	// flight: the airport and distribution know it, and no law is broken.
	// BA puts it back, and the plan flies it at its schedule, 12:00. The
	// distribution system's segment kept 14:05 through the cancellation:
	// the carrier tells the time of now with the reinstatement, and the
	// segment has 12:00.
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0102", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	parties, _ := ba.TimesKnown(ctx, f, s.BookingDate)
	for _, k := range parties {
		if k.Is != laws.KnowsCancelled {
			t.Errorf("after the cancellation %s %s, want that it knows of it", k.Party, k.Is)
		}
	}
	if flights, breaches := ba.TimeBreaches(ctx, s.minuteOf("BA"), true); flights != 1 || len(breaches) != 0 {
		t.Errorf("after the cancellation %d flights are held and the breaches are %v, want 1 and none", flights, breaches)
	}
	if _, err := w.Act(ctx, "BA", airline.Action{Kind: "reinstate", Flight: "BA0102", Board: "XAA"}); err != nil {
		t.Fatal(err)
	}
	held("1200")
	oneTime(t, "after the reinstatement", s, ba, f, 0)
	if c := n1(); c.Breaches != 0 {
		t.Errorf("after the reinstatement the world reports %+v, want no breach", c)
	}
}

// A right follows the last time. The book is delayBook's, at 06:00:
// BA0100, XAA to XBB from 10:00 to 11:40, is domestic in the United
// States, where an arrival 3 hours late gives the money back.
//
//   - 50 minutes. The 6 contacts are told 10:50: 6 notices for 15
//     passengers. Nobody has the right to the money, and no party answers.
//   - 240 minutes: 14:00 and 15:40. The 6 contacts are told again, and the
//     parties answer as in TestThePassengersOfALongDelayAnswer: B has the
//     money back, C and G have another flight, J finds none, A accepts,
//     and D and H answer at the airport. 2 seats are refunded, 5 are
//     moved, and BA0100 has 13 seats sold. Until 31 December 2026 the
//     passengers kept 10:50, and nobody was asked.
//   - 300 minutes: 15:00 and 16:40. A, E and J hold the flight and have a
//     contact: 3 notices. A and J answer again and say the same: BA0202
//     and BA0304 over the hub land at 20:00, which is later than 16:40.
//   - 540 minutes: 19:00 and 20:40. 3 notices. J answers again, and the
//     way over the hub now lands 40 minutes sooner than BA0100: its 4 go
//     on BA0202 and BA0304. 9 are moved, and BA0100 has 9 seats sold.
//   - 120 minutes, which is sooner: 12:00 and 13:40. A and E are told: 2
//     notices. The arrival is 2 hours late, and nobody has the right. D
//     and H, who had not answered, are not asked at the airport.
//
// After each step each party holds the time that the plan has.
func TestARightFollowsTheLastTime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	b := bookDelayed(ctx, t)
	s, ba, day, late := b.s, b.ba, b.day, b.by["BA0100"]
	w := seatWorld{s}
	retime := func(minutes int) {
		t.Helper()
		if _, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: minutes}); err != nil {
			t.Fatalf("with %d minutes: %v", minutes, err)
		}
	}
	notices := func(step, kinds string) {
		t.Helper()
		n, _ := ba.Notices()
		if got := counts(n.ByKind); got != kinds {
			t.Errorf("%s: the notices by kind are %q, want %q", step, got, kinds)
		}
	}
	retime(50)
	if d, ok := ba.DelayOf(late); ok {
		t.Fatalf("50 minutes give no right to the money, and the desk has %+v", d)
	}
	notices("with 50 minutes", "retimed=6")
	oneTime(t, "with 50 minutes", s, ba, late, 50)
	if parties, told := ba.TimesKnown(ctx, late, day); !told || len(parties) != 8 {
		t.Errorf("with 50 minutes %d parties hold a time, told %v: want the airport, distribution and 6 bookings", len(parties), told)
	}

	retime(240)
	d := delayEnds(t, ba, late)
	if d.DepDelay != 240 || d.ArrDelay != 240 || d.Bookings != 8 || d.Seats != 19 || d.Connecting != 2 || d.Told != 15 || d.ToAnswer != 4 || d.Refunded != 2 || d.Moved != 5 {
		t.Fatalf("with 240 minutes: %+v\nwant 8 bookings of 19 seats, 2 that connect, 15 told, 4 to answer, 2 with the money back and 5 with another flight", d)
	}
	answers := "accepted=1 another flight=2 another flight: none, keeps the flight=1 refund=1"
	if got := counts(d.Answers); got != answers {
		t.Errorf("the answers with 240 minutes are %q, want %q", got, answers)
	}
	if got := soldOn(ba, late, day); got != 13 {
		t.Errorf("BA0100 has %d seats sold with 240 minutes, want 13", got)
	}
	notices("with 240 minutes", "moved=2 retimed=12")
	oneTime(t, "with 240 minutes", s, ba, late, 240)

	retime(300)
	d = delayEnds(t, ba, late)
	if d.DepDelay != 300 || d.Refunded != 2 || d.Moved != 5 || d.ToAnswer != 4 || d.Seats != 19 || counts(d.Answers) != answers {
		t.Errorf("with 300 minutes: %+v\nwant the 2 refunded, the 5 moved, the 4 to answer and the answers %q", d, answers)
	}
	list := partiesOf(d)
	if a, j := list[b.a], list[b.j]; a.Answer != host.AnswerAccepted || j.Answer != host.AnswerNoOther || a.ToldAt != 360 {
		t.Errorf("with 300 minutes A answers %q and J %q, want that A accepts and that J finds no other flight", a.Answer, j.Answer)
	}
	notices("with 300 minutes", "moved=2 retimed=15")
	oneTime(t, "with 300 minutes", s, ba, late, 300)

	retime(540)
	d = delayEnds(t, ba, late)
	if d.DepDelay != 540 || d.Refunded != 2 || d.Moved != 9 || d.ToAnswer != 4 || d.Seats != 19 {
		t.Errorf("with 540 minutes: %+v\nwant the 2 refunded, 9 moved and the 4 to answer", d)
	}
	if got, want := counts(d.Answers), "accepted=1 another flight=3 refund=1"; got != want {
		t.Errorf("the answers with 540 minutes are %q, want %q", got, want)
	}
	if j := partiesOf(d)[b.j]; j.Kind != kindConnection {
		t.Errorf("with 540 minutes J is %+v, want it over the hub", j)
	}
	if got := soldOn(ba, late, day); got != 9 {
		t.Errorf("BA0100 has %d seats sold with 540 minutes, want 9", got)
	}
	notices("with 540 minutes", "moved=3 retimed=18")
	oneTime(t, "with 540 minutes", s, ba, late, 540)

	retime(120)
	d = delayEnds(t, ba, late)
	if d.DepDelay != 120 || d.ToAnswer != 0 || d.Refunded != 2 || d.Moved != 9 {
		t.Errorf("with 120 minutes: %+v\nwant nobody to answer, the 2 refunded and the 9 moved", d)
	}
	notices("with 120 minutes", "moved=3 retimed=20")
	oneTime(t, "with 120 minutes", s, ba, late, 120)
	// D and H come to the airport, and are not asked.
	ba.AtTheAirport(600)
	d = delayEnds(t, ba, late)
	if d.Refunded != 2 || d.Moved != 9 || soldOn(ba, late, day) != 9 {
		t.Errorf("at the airport with 120 minutes: %+v and %d seats sold\nwant the 2 refunded, the 9 moved and 9 seats", d, soldOn(ba, late, day))
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, b.d), "BA0100/"+wire+" HK3"; got != want {
		t.Errorf("D holds %q, want %q", got, want)
	}
}

// stateOfParty is the state of a booking of a delayed flight in the
// machine of the passenger of a disrupted leg.
func stateOfParty(m host.DelayedParty) laws.State {
	switch {
	case m.Refunded:
		return laws.PaxRefunded
	case m.Kind != "":
		return laws.PaxMoved
	}
	return laws.OnTheFlight
}

// A walk of retimes from a seed. The book is delayBook's, at 06:00. Each
// seed gives BA0100 8 times in a row, later and sooner, from 0 to 400
// minutes. After each time the laws are held: the answer is the time or a
// refusal, the plan and each party have 1 time, each booking is in a state
// of its machine, and a booking changes its state only by a move of the
// table. A booking that has the money back keeps it.
func TestAWalkOfRetimes(t *testing.T) {
	for seed := int64(1); seed <= 3; seed++ {
		// Each seed is a test of its own, so that its world stops before
		// the next one boots: 1 world of 14 flights lives at a time.
		t.Run(fmt.Sprintf("seed %d", seed), func(t *testing.T) { walkOfRetimes(t, seed) })
	}
}

// walkOfRetimes is the walk of 1 seed.
func walkOfRetimes(t *testing.T, seed int64) {
	{
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		b := bookDelayed(ctx, t)
		s, ba, late := b.s, b.ba, b.by["BA0100"]
		w := seatWorld{s}
		rng := rand.New(rand.NewSource(seed))
		was := map[string]laws.State{}
		var walk []int
		for step := 0; step < 8; step++ {
			minutes := []int{0, 20, 50, 120, 190, 240, 300, 400}[rng.Intn(8)]
			walk = append(walk, minutes)
			name := fmt.Sprintf("seed %d, the times %v", seed, walk)
			before := s.fateOf(late).DepDelay
			answer, err := w.Act(ctx, "BA", airline.Action{Kind: "retime", Flight: "BA0100", Board: "XAA", Minutes: minutes})
			var refused *laws.Refusal
			switch {
			case errors.As(err, &refused):
				if minutes != before {
					t.Errorf("%s: a retime from %d to %d minutes was refused: %v", name, before, minutes, err)
				}
			case err != nil:
				t.Fatalf("%s: %v", name, err)
			case !strings.Contains(answer, fmt.Sprintf("leaves at %s (+%d)", hhmm(late.DepMin+minutes), minutes)):
				t.Errorf("%s: the answer %q has not the time", name, answer)
			}
			if _, ok := ba.DelayOf(late); ok {
				d := delayEnds(t, ba, late)
				sum := 0
				for _, m := range d.List {
					sum += m.Seats
					now := stateOfParty(m)
					if prev, seen := was[m.Locator]; seen && prev != now {
						if _, ok := laws.Disrupted.Move(prev, map[laws.State]laws.Event{laws.PaxMoved: laws.MoveToAnother, laws.PaxRefunded: laws.Refund}[now]); !ok {
							t.Errorf("%s: %s went from %s to %s, which is no move of the table", name, m.Locator, prev, now)
						}
					}
					was[m.Locator] = now
				}
				if sum != d.Seats {
					t.Errorf("%s: the list has %d seats, and the flight %d", name, sum, d.Seats)
				}
			}
			oneTime(t, name, s, ba, late, minutes)
		}
	}
}

// acceptor is the number of the first booking from a number whose party
// accepts the flights that it is given, today and tomorrow.
func acceptor(from int) int {
	for n := from; ; n++ {
		if host.AnswerDraw(fmt.Sprintf("PAX%03d", n)) >= 0.40 {
			return n
		}
	}
}

// A flight that is cancelled, put back and cancelled again counts each
// passenger 1 time. The book is that of bookCancelledDay at 09:00: BA0100
// has 12 passengers of BA's own book in 4 bookings, and 1 that a
// distribution system holds.
//
//   - BA cancels BA0100. 7 are moved and 5 are left: 12, with nobody on
//     the flight.
//   - BA puts it back. The 7 stay on their new flights, and the 5 are on
//     the flight again: 7 moved and 5 on the flight are 12.
//   - 2 bookings buy seats on it: 2 passengers and 1. BA0100 has 9 seats
//     sold: the 5, the 3 and the 1 of the distribution system.
//   - BA cancels it again. The pass comes to the 5, the 2 and the 1. The 5
//     fit nowhere, as before. The 2 go over the hub on BA0202 and BA0304,
//     which has 3 seats left. The 1 takes the seat of BA0102 that was
//     given back. The flight had 15 passengers: the 7 of the first time,
//     and the 8 on it now. 10 are moved and 5 are left.
//
// Until 31 December 2026 the list kept the 12 of the first pass, and had
// 10 moved and 5 left for them.
func TestAFlightThatIsCancelledAgainCountsEachPassengerOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, dead := s.Tenants["BA"], s.BookingDate, by["BA0100"]
	bookCancelledDay(ctx, t, s, by)
	w := seatWorld{s}
	states := map[string]laws.State{}
	counted := func(step string, r host.Reaccommodated, seats, onFlight, moved, left int) {
		t.Helper()
		if r.Seats != seats || r.OnFlight != onFlight || r.Moved != moved || r.Left != left || r.Refunded != 0 {
			t.Errorf("%s: %d passengers, %d on the flight, %d moved, %d left, %d refunded\nwant %d, %d, %d, %d and 0", step, r.Seats, r.OnFlight, r.Moved, r.Left, r.Refunded, seats, onFlight, moved, left)
		}
		if b := r.Counted().Breaches(); len(b) != 0 {
			t.Errorf("%s: %v", step, b)
		}
		// Each booking is in a state of its machine, and changes it only by
		// a move of the table.
		seen := map[string]bool{}
		for _, m := range r.List {
			now := laws.PaxMoved
			if m.Left != "" {
				now = laws.PaxLeft
			}
			seen[m.Locator] = true
			if prev, ok := states[m.Locator]; ok && prev != now {
				on := map[laws.State]laws.Event{laws.PaxMoved: laws.MoveToAnother, laws.PaxLeft: laws.FindNoFlight}[now]
				if _, ok := laws.Disrupted.Move(prev, on); !ok {
					t.Errorf("%s: %s went from %s to %s, which is no move of the table", step, m.Locator, prev, now)
				}
			}
			states[m.Locator] = now
		}
		for loc, prev := range states {
			if !seen[loc] {
				// A booking that is not in the list is on the flight.
				if _, ok := laws.Disrupted.Move(prev, laws.PutBack); !ok && prev != laws.OnTheFlight {
					t.Errorf("%s: %s went from %s to the flight, which is no move of the table", step, loc, prev)
				}
				states[loc] = laws.OnTheFlight
			}
		}
	}
	act := func(kind string) string {
		t.Helper()
		res, err := w.Act(ctx, "BA", airline.Action{Kind: kind, Flight: "BA0100", Board: "XAA"})
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		return res
	}
	act("cancel")
	counted("cancelled", passOver(t, ba, dead, 1), 12, 0, 7, 5)
	act("reinstate")
	r, _ := ba.ReaccommodationOf(dead)
	counted("put back", r, 12, 5, 7, 0)
	if !r.Reinstated || r.Staying != 6 {
		t.Errorf("put back: %+v, want 6 that fly on it", r)
	}
	// 2 bookings buy seats on the flight that is back.
	n1 := acceptor(7)
	n2 := acceptor(n1 + 1)
	more := []*pnr.PNR{preDay(n1, "NEWA", 2, day, "direct", dead), preDay(n2, "NEWB", 1, day, "direct", dead)}
	for i, rec := range more {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), 10+i), 15000))
	}
	if err := ba.Store.LoadPNRs(ctx, more, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if got := soldOn(ba, dead, day); got != 9 {
		t.Fatalf("BA0100 has %d seats sold after 3 more were bought, want 9", got)
	}
	act("cancel")
	r = passOver(t, ba, dead, 2)
	counted("cancelled again", r, 15, 0, 10, 5)
	if r.Bookings != 6 || r.Elsewhere != 1 || r.Reinstated {
		t.Errorf("cancelled again: %d bookings, %d seats elsewhere, put back %v\nwant 6 bookings, 1 seat and a cancelled flight", r.Bookings, r.Elsewhere, r.Reinstated)
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	if got, want := holds(t, ba, fmt.Sprintf("PAX%03d", n1)), "BA0202/"+wire+" HK2 BA0304/"+wire+" HK2"; got != want {
		t.Errorf("the 2 hold %q, want %q", got, want)
	}
	if got, want := holds(t, ba, fmt.Sprintf("PAX%03d", n2)), "BA0102/"+wire+" HK1"; got != want {
		t.Errorf("the 1 holds %q, want %q", got, want)
	}
	// The 5 are tried again under the policy of partners, which moved
	// nobody: the lever waits for the pass and gives the refusal of the
	// machine of the passenger, with the 5 who are still left. Until 31
	// December 2026 it answered that they were tried again.
	_, err := w.Act(ctx, "BA", airline.Action{Kind: "reaccommodate", Flight: "BA0100", Board: "XAA", Policy: "partners"})
	var nobody *laws.Refusal
	if !errors.As(err, &nobody) || nobody.Class != laws.ClassCoupon || nobody.Is != laws.PaxLeft || nobody.Asked != laws.MoveToAnother || !strings.Contains(nobody.Why, "5 passengers are still left") {
		t.Errorf("a pass that moves nobody: %v, want the refusal with the 5 who are left", err)
	}
	if r, _ = ba.ReaccommodationOf(dead); r.Passes != 3 || r.Moved != 10 || r.Left != 5 {
		t.Errorf("after the pass that moved nobody: %d passes, %d moved, %d left: want 3, 10 and 5", r.Passes, r.Moved, r.Left)
	}
	// What a seat reads has the same counts, and so has the world's own
	// server, which a page and a model's tool read.
	v, _ := w.Reaccommodation("BA", "", "")
	if view := v.(reaccomView); view.Seats != 15 || view.Moved != 10 || view.Left != 5 {
		t.Errorf("the seat reads %d passengers, %d moved and %d left: want 15, 10 and 5", view.Seats, view.Moved, view.Left)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	var served struct {
		Flights []struct {
			Seats    int `json:"seats"`
			OnFlight int `json:"on_flight"`
			Moved    int `json:"moved"`
			Left     int `json:"left"`
		} `json:"flights"`
	}
	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/reaccom", nil))
	json.Unmarshal(page.Body.Bytes(), &served) //nolint:errcheck
	if len(served.Flights) != 1 || served.Flights[0].Seats != 15 || served.Flights[0].OnFlight != 0 || served.Flights[0].Moved != 10 || served.Flights[0].Left != 5 {
		t.Errorf("the server has %s\nwant 1 flight with 15 seats, 0 on the flight, 10 moved and 5 left", page.Body.String()[:min(400, page.Body.Len())])
	}
	if c := s.Invariants().Laws; len(c) < 2 || c[0].Law != "C1" || c[0].Checked != 1 || c[0].Breaches != 0 {
		t.Errorf("the report of the running world has %+v, want the law C1 with 1 flight and no breach", c)
	}
	// The operations centre of the carrier has the 2 laws, as its page
	// and the tool noc read them: BA0100 is held against each, and no law
	// is broken.
	var noc struct {
		Laws []LawCheck `json:"laws"`
	}
	page = httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/carrier/BA/noc", nil))
	json.Unmarshal(page.Body.Bytes(), &noc) //nolint:errcheck
	// From 1 January 2027 the view has each law of the carrier's things:
	// C1 and N1 first, and then the 7 laws of the picture of its day, L1
	// to L7. It had C1 and N1 alone, and this test held it at 2 laws.
	if len(noc.Laws) != 9 || noc.Laws[0].Law != "C1" || noc.Laws[0].Checked != 1 || noc.Laws[1].Law != "N1" || noc.Laws[1].Checked != 1 || noc.Laws[0].Breaches+noc.Laws[1].Breaches != 0 || noc.Laws[2].Law != "L1" || noc.Laws[8].Law != "L7" {
		t.Errorf("the operations centre has the laws %+v, want C1 and N1 with 1 flight each and no breach, and then L1 to L7", noc.Laws)
	}
}

// A seat hears the moves and the refusal of a retime, through the world's
// own server. BA0102 is given 60 minutes: the answer has the status 200,
// the time, and 3 moves: the retime of the flight, and the tellings of
// the airport and of distribution. The same time again has the status 409
// and the refusal whole: the flight is scheduled, and the retime changes
// nothing.
func TestASeatHearsTheMovesAndTheRefusalOfARetime(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, _ := bootRerouteWorld(ctx, t, time.Hour)
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take("BA", "tester")
	if err != nil {
		t.Fatal(err)
	}
	type answer struct {
		Result string `json:"result"`
		Error  string `json:"error"`
		Moves  []struct {
			Class string `json:"class"`
			On    string `json:"on"`
		} `json:"moves"`
		Refusal struct {
			Class string   `json:"class"`
			Is    string   `json:"is"`
			Asked string   `json:"asked"`
			Why   string   `json:"why"`
			Can   []string `json:"can"`
		} `json:"refusal"`
	}
	act := func() (int, answer, string) {
		t.Helper()
		var buf bytes.Buffer
		json.NewEncoder(&buf).Encode(airline.Action{Kind: "retime", Flight: "BA0102", Board: "XAA", Minutes: 60}) //nolint:errcheck
		req := httptest.NewRequest(http.MethodPost, "/carrier/BA/act", &buf)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out answer
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out, rec.Body.String()
	}
	code, out, body := act()
	if code != http.StatusOK || !strings.Contains(out.Result, "leaves at 1300 (+60)") || len(out.Moves) != 3 {
		t.Fatalf("the retime: %d %s\nwant 200, the time and 3 moves", code, body)
	}
	code, out, body = act()
	if code != http.StatusConflict || out.Refusal.Class != "flight" || out.Refusal.Is != "scheduled" || out.Refusal.Asked != "retime" || !strings.Contains(out.Refusal.Why, "it leaves at 1300 (+60) already") {
		t.Errorf("the same retime again: %d %s\nwant 409 and the refusal of a retime that changes nothing", code, body)
	}
}

// A command says what the machine of the flight says. The world is that
// of the routings at 09:00, and the day's plan expects to cancel BA0104 at
// 15:00: nobody has heard.
//
//   - cancel BA0104. The flight is uncovered, and it is cancelled now: the
//     world hears. Until 31 December 2026 the lever answered that it was
//     already cancelled. A second cancel is refused: it is cancelled, and
//     it can be reinstated.
//   - substitute BA0100. Departure control does not have the flight yet,
//     and no aircraft is substituted: the lever refuses, with the reason.
//     Until 31 December 2026 it answered "substituted: now a" and no type.
//   - retime BA0104 before that cancel: the plan holds it cancelled, and
//     a retime does not take that back. The refusal says so.
//   - retime BA0098, which left at 08:00: refused, and nothing can be
//     asked of it.
//   - BA0100 has 120 minutes and leaves at 12:00. At 11:00 it is asked to
//     leave at 10:30, with 30 minutes: refused, with the present and the
//     soonest time, 11:00. Asked for 100,000 minutes, it is refused with
//     the latest time, 1,439 minutes after its schedule. It keeps its 120
//     minutes.
func TestACommandSaysWhatTheMachineSays(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day := s.Tenants["BA"], s.BookingDate
	w := seatWorld{s}
	act := func(kind, flight string, minutes int) (string, *laws.Refusal) {
		t.Helper()
		res, err := w.Act(ctx, "BA", airline.Action{Kind: kind, Flight: flight, Board: by[flight].From, Minutes: minutes})
		var refused *laws.Refusal
		if err != nil && !errors.As(err, &refused) {
			t.Fatalf("%s %s: %v", kind, flight, err)
		}
		return res, refused
	}
	gone := by["BA0104"]
	if got := s.flightState(gone, s.minuteOf(gone.Carrier)); got != laws.FlightUncovered {
		t.Fatalf("BA0104 is %s before the cancel, want uncovered", got)
	}
	if _, refused := act("retime", "BA0104", 30); refused == nil || refused.Is != laws.FlightUncovered || !strings.Contains(refused.Why, "the day's plan holds it cancelled (cancelled by operations)") {
		t.Errorf("a retime of a flight that the plan holds cancelled: %v, want the refusal of an uncovered flight with the plan's reason", refused)
	}
	res, refused := act("cancel", "BA0104", 0)
	if refused != nil || !strings.Contains(res, "the plan expected to cancel it (cancelled by operations), and the world has now heard") {
		t.Errorf("cancel of a flight that the plan expects to cancel: %q, %v", res, refused)
	}
	// The record of the lever has the state of the machine before and
	// after: 1 reader of 1 state.
	if before, _ := w.Policy("BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA"}); !strings.Contains(before, "scheduled, leaves 1000") {
		t.Errorf("the record of a lever has BA0100 as %q, want the machine's state, scheduled", before)
	}
	if after, _ := w.Policy("BA", airline.Action{Kind: "cancel", Flight: "BA0104", Board: "XAA"}); !strings.Contains(after, "cancelled") {
		t.Errorf("the record of a lever has BA0104 after its cancel as %q, want cancelled", after)
	}
	// Put back with 100,000 minutes, the flight is refused for the day
	// and not for a crew: a flight of a day leaves less than 24 hours
	// after its schedule. A flight that is scheduled has no move
	// reinstate.
	if _, refused = act("reinstate", "BA0104", 100000); refused == nil || refused.Is != laws.FlightCancelled || !strings.Contains(refused.Why, "less than 24 hours after its schedule") {
		t.Errorf("a reinstatement with 100000 minutes: %v, want the refusal of the day", refused)
	}
	if _, refused = act("reinstate", "BA0100", 0); refused == nil || refused.Is != laws.FlightScheduled || refused.Asked != laws.FlightReinstate || refused.Why != "" {
		t.Errorf("a reinstatement of a flight that is scheduled: %v, want the machine's refusal", refused)
	}
	if !s.heard(gone) || !ba.Cancelled(gone, day) || s.flightState(gone, s.minuteOf(gone.Carrier)) != laws.FlightCancelled {
		t.Errorf("after the cancel the world heard %v, the airport has it cancelled %v, and the flight is %s", s.heard(gone), ba.Cancelled(gone, day), s.flightState(gone, s.minuteOf(gone.Carrier)))
	}
	if _, refused = act("cancel", "BA0104", 0); refused == nil || refused.Is != laws.FlightCancelled || refused.Asked != laws.FlightCancel || len(refused.Can) != 1 || refused.Can[0] != "reinstate" {
		t.Errorf("a second cancel: %v, want the refusal of a flight that is cancelled and can be reinstated", refused)
	}
	if res, refused = act("substitute", "BA0100", 0); refused == nil || refused.Asked != laws.FlightSubstitute || !strings.Contains(refused.Why, "departure control does not have the flight yet") {
		t.Errorf("substitute with no flight at the airport: %q, %v", res, refused)
	}
	if _, refused = act("retime", "BA0098", 30); refused == nil || refused.Is != laws.FlightOff || len(refused.Can) != 0 {
		t.Errorf("a retime of a flight that has left: %v", refused)
	}
	if res, refused = act("retime", "BA0100", 120); refused != nil || !strings.Contains(res, "leaves at 1200 (+120)") {
		t.Fatalf("a retime of BA0100 with 120 minutes: %q, %v", res, refused)
	}
	s.clock.Sync(time.Now(), 660, 0)
	_, refused = act("retime", "BA0100", 30)
	if refused == nil || !strings.Contains(refused.Why, "it cannot leave at 1030") || !strings.Contains(refused.Why, "it is 1100 now") || !strings.Contains(refused.Why, "The soonest that it can leave is 1100, with 60 minutes") {
		t.Errorf("a retime into the past: %v", refused)
	}
	// 100,000 minutes: a flight of a day leaves less than 24 hours after
	// its schedule. Until 31 December 2026 the lever took them, and the
	// flight was 100,000 minutes late.
	if _, refused = act("retime", "BA0100", 100000); refused == nil || !strings.Contains(refused.Why, "The latest that it can leave is 0959 on the next day, with 1439 minutes") {
		t.Errorf("a retime with 100000 minutes: %v", refused)
	}
	if got := s.fateOf(by["BA0100"]).DepDelay; got != 120 {
		t.Errorf("BA0100 is %d minutes late after the refusals, want the 120 that it had", got)
	}
}
