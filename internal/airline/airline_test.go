package airline

import (
	"context"
	"testing"
	"time"
)

// A seat is taken once, its token is what changes it, and a department on
// autopilot answers a decision with the default at once; taken manual, the
// decision waits for the seat and is what the seat says.
func TestSeatsDepartmentsAndDecisions(t *testing.T) {
	r := New(200 * time.Millisecond)
	seat, token, err := r.Take("ba", "Adam")
	if err != nil || seat.Carrier != "BA" || token == "" {
		t.Fatalf("take: %+v %q %v", seat, token, err)
	}
	if _, _, err := r.Take("BA", "someone else"); err != ErrHeld {
		t.Errorf("a held seat is held: %v", err)
	}
	if err := r.SetManual("BA", "wrong", "ops", true); err != ErrNotHeld {
		t.Errorf("the wrong token cannot change the seat: %v", err)
	}
	ask := Decision{Carrier: "BA", Department: "ops", Flight: "BA0117", Title: "BA117 is 52 minutes late",
		Options: []Option{{Key: "announce", Label: "announce the delay (ASM TIM)"}, {Key: "hold", Label: "hold the announcement"}}}
	// On autopilot: the default, immediately.
	start := time.Now()
	if got := r.Ask(context.Background(), ask); got != "announce" || time.Since(start) > 50*time.Millisecond {
		t.Errorf("autopilot answered %q after %s", got, time.Since(start))
	}
	if err := r.SetManual("BA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	// Manual, unanswered: the default at the deadline.
	start = time.Now()
	if got := r.Ask(context.Background(), ask); got != "announce" || time.Since(start) < 150*time.Millisecond {
		t.Errorf("deadline answered %q after %s", got, time.Since(start))
	}
	// Manual, answered: what the seat said.
	got := make(chan string, 1)
	go func() { got <- r.Ask(context.Background(), ask) }()
	var open []Decision
	for i := 0; i < 50 && len(open) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
		open = r.Inbox("BA")
	}
	if len(open) != 1 || open[0].Title != ask.Title || open[0].Deadline.Before(open[0].Opened) {
		t.Fatalf("inbox %+v", open)
	}
	if err := r.Answer("BA", token, open[0].ID, "nonsense"); err == nil {
		t.Error("an answer must be one of the options")
	}
	if err := r.Answer("BA", token, open[0].ID, "hold"); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "hold" {
		t.Errorf("the seat said hold, the simulation heard %q", v)
	}
	s, _ := r.Seat("BA")
	if s.Answered != 1 || s.Defaulted != 1 || len(r.Inbox("BA")) != 0 {
		t.Errorf("seat %+v inbox %d", s, len(r.Inbox("BA")))
	}
	tape := r.Tape("BA")
	if len(tape) < 4 || tape[0].Kind != "seat" {
		t.Errorf("tape %+v", tape)
	}
	// Releasing closes open decisions with their defaults.
	go func() { got <- r.Ask(context.Background(), ask) }()
	for i := 0; i < 50 && len(r.Inbox("BA")) == 0; i++ {
		time.Sleep(5 * time.Millisecond)
	}
	if err := r.Release("BA", token); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "announce" {
		t.Errorf("release defaulted to %q", v)
	}
	if _, ok := r.Seat("BA"); ok || r.Manual("BA", "ops") {
		t.Error("the seat is free and the autopilot is back")
	}
}

// Subscribers hear the tape as it is written.
func TestSubscribersHearEvents(t *testing.T) {
	r := New(time.Second)
	ch, cancel := r.Subscribe("")
	defer cancel()
	r.Emit("AF", "incident", "weather over CDG", nil)
	select {
	case e := <-ch:
		if e.Carrier != "AF" || e.Kind != "incident" {
			t.Errorf("event %+v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("no event")
	}
}

// A department whose events come by the hundred asks its seat from a
// size. On 20 December 2026 a person set 3 departments of an airline to
// manual and was sent 181 decisions in 10 hours of a day, 1 for each
// delay, crew and bag: 180 passed their deadline. A smaller event now
// goes to the autopilot at once and is counted, and the seat sets the
// size.
func TestAManualDepartmentAsksFromASize(t *testing.T) {
	r := New(200 * time.Millisecond)
	_, token, err := r.Take("UA", "Riley")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetAskFrom("UA", token, "ops", 60); err == nil {
		t.Error("a department on autopilot took a size to ask from")
	}
	if err := r.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	// Operations control starts at 90 minutes of delay.
	if s, _ := r.Seat("UA"); s.AskFrom["ops"] != 90 {
		t.Fatalf("operations control set to manual asks from %d minutes, want 90", s.AskFrom["ops"])
	}
	late := func(min int) Decision {
		return Decision{Carrier: "UA", Department: "ops", Title: "a delay", Size: min,
			Options: []Option{{Key: "announce", Label: "announce"}, {Key: "hold", Label: "hold"}}}
	}
	// 52 minutes: the autopilot's, at once.
	start := time.Now()
	if got := r.Ask(context.Background(), late(52)); got != "announce" || time.Since(start) > 50*time.Millisecond {
		t.Errorf("a delay of 52 minutes was answered %q after %s, want the default at once", got, time.Since(start))
	}
	if s, _ := r.Seat("UA"); s.Passed != 1 || s.Defaulted != 0 || len(r.Inbox("UA")) != 0 {
		t.Errorf("after a delay of 52 minutes the seat has %d passed and %d defaulted, want 1 and 0", s.Passed, s.Defaulted)
	}
	// 90 minutes: the seat's, and it waits for the seat.
	start = time.Now()
	if got := r.Ask(context.Background(), late(90)); got != "announce" || time.Since(start) < 150*time.Millisecond {
		t.Errorf("a delay of 90 minutes was answered %q after %s, want the default at the deadline", got, time.Since(start))
	}
	if s, _ := r.Seat("UA"); s.Passed != 1 || s.Defaulted != 1 {
		t.Errorf("after a delay of 90 minutes the seat has %d passed and %d defaulted, want 1 and 1", s.Passed, s.Defaulted)
	}
	// The seat asks for each one: 52 minutes now waits.
	if err := r.SetAskFrom("UA", token, "ops", 0); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	r.Ask(context.Background(), late(52))
	if time.Since(start) < 150*time.Millisecond {
		t.Errorf("with the size at 0 a delay of 52 minutes was answered after %s, want the deadline", time.Since(start))
	}
	// An event with no size is always the seat's: an aircraft gone technical.
	if err := r.SetAskFrom("UA", token, "ops", 500); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	r.Ask(context.Background(), late(0))
	if time.Since(start) < 150*time.Millisecond {
		t.Errorf("an event with no size was answered after %s, want the deadline", time.Since(start))
	}
	// Crew control's events have no size.
	if err := r.SetManual("UA", token, "crew", true); err != nil {
		t.Fatal(err)
	}
	if err := r.SetAskFrom("UA", token, "crew", 3); err == nil {
		t.Error("crew control took a size to ask from, and its events have none")
	}
	// Back on autopilot the size is gone, and it starts at 90 again.
	r.SetManual("UA", token, "ops", false) //nolint:errcheck
	if s, _ := r.Seat("UA"); len(s.AskFrom) != 0 {
		t.Errorf("a department given back keeps a size to ask from: %v", s.AskFrom)
	}
	// The seat's sizes and its count come back after a restart.
	r.SetManual("UA", token, "ground", true) //nolint:errcheck
	r.SetAskFrom("UA", token, "ground", 25)  //nolint:errcheck
	again := New(time.Second)
	again.Restore(r.Snapshot())
	if s, _ := again.Seat("UA"); s.AskFrom["ground"] != 25 || s.Passed != 1 {
		t.Errorf("the seat after a restart asks about bags from %d and has %d passed, want 25 and 1", s.AskFrom["ground"], s.Passed)
	}
}

// A release hands the seat, as it was, to whoever the world set to hear
// of it, before the release returns: a run keeps the seats that played it.
func TestAReleaseTellsTheWorldWhoHeldTheSeat(t *testing.T) {
	r := New(50 * time.Millisecond)
	var heard []Seat
	r.OnRelease = func(s Seat) {
		// The registry holds none of its locks here.
		r.Seats()
		heard = append(heard, s)
	}
	_, token, _ := r.TakeAs("DL", "Sonnet", Model, "claude-sonnet-5-5")
	r.SetManual("DL", token, "crew", true) //nolint:errcheck
	r.Ask(context.Background(), Decision{Carrier: "DL", Department: "crew", Title: "a crew", Options: []Option{{Key: "cancel"}}})
	if err := r.Release("DL", "not the token"); err != ErrNotHeld || len(heard) != 0 {
		t.Fatalf("a release with the wrong token: %v, and the world heard of %d", err, len(heard))
	}
	if err := r.Release("DL", token); err != nil {
		t.Fatal(err)
	}
	if len(heard) != 1 || heard[0].Carrier != "DL" || heard[0].Holder != "Sonnet" || heard[0].Kind != Model || heard[0].Model != "claude-sonnet-5-5" || heard[0].Defaulted != 1 {
		t.Errorf("the world heard of %+v", heard)
	}
}

// A question that the world closes sooner than the seat's window says so.
// The window is 20 seconds, and the asker gives a time 150 ms away: the
// seat is shown that time, and the default is taken then. A time that is
// later than the window does not make the window longer.
func TestAQuestionClosesWhenItsAskerSays(t *testing.T) {
	r := New(20 * time.Second)
	_, token, err := r.Take("BA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.SetManual("BA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	ask := func(deadline time.Time) (string, time.Duration, time.Time) {
		start := time.Now()
		shown := make(chan time.Time, 1)
		go func() {
			for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(5 * time.Millisecond) {
				if in := r.Inbox("BA"); len(in) == 1 {
					shown <- in[0].Deadline
					return
				}
			}
			shown <- time.Time{}
		}()
		got := r.Ask(context.Background(), Decision{Carrier: "BA", Department: "ops", Title: "a departure can wait",
			Options: []Option{{Key: "go", Label: "leave"}, {Key: "wait", Label: "wait"}}, Default: "wait", Deadline: deadline})
		return got, time.Since(start), <-shown
	}
	soon := time.Now().Add(150 * time.Millisecond)
	got, took, shown := ask(soon)
	if got != "wait" || took < 100*time.Millisecond || took > 3*time.Second {
		t.Errorf("the question that closes in 150 ms answered %q after %s", got, took)
	}
	if d := shown.Sub(soon); d < -20*time.Millisecond || d > 20*time.Millisecond {
		t.Errorf("the seat was shown %s, want the asker's time %s", shown.Format("15:04:05.000"), soon.Format("15:04:05.000"))
	}
	// A time after the window: the window stands. The seat answers, so
	// that the test does not wait for it.
	done := make(chan time.Time, 1)
	go func() {
		for wait := time.Now().Add(5 * time.Second); time.Now().Before(wait); time.Sleep(5 * time.Millisecond) {
			if in := r.Inbox("BA"); len(in) == 1 {
				done <- in[0].Deadline
				r.Answer("BA", token, in[0].ID, "go") //nolint:errcheck
				return
			}
		}
		done <- time.Time{}
	}()
	opened := time.Now()
	r.Ask(context.Background(), Decision{Carrier: "BA", Department: "ops", Title: "a departure can wait",
		Options: []Option{{Key: "go", Label: "leave"}, {Key: "wait", Label: "wait"}}, Default: "wait", Deadline: opened.Add(time.Hour)})
	if late := (<-done).Sub(opened); late < 19*time.Second || late > 21*time.Second {
		t.Errorf("a question whose asker gave 1 hour closes %s after it was opened, want the window of 20 s", late)
	}
}
