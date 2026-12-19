package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"
)

// A world whose day has stopped says so. The day's loop was found
// stopped behind a lock while each page went on answering: the clock
// ran, no flight left, and nothing said why.
func TestAWorldSaysWhenItsDayIsBehind(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Warp: 60, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	said := func() (float64, string) {
		t.Helper()
		b, err := json.Marshal(s.World())
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			Behind float64 `json:"behind_seconds"`
			At     string  `json:"behind_at"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v.Behind, v.At
	}
	// Before the day's loop has turned once there is nothing to be behind.
	if b, at := said(); b != 0 || at != "" {
		t.Fatalf("a world whose day has not begun says it is %v seconds behind at %q", b, at)
	}
	now := time.Now()
	s.loopTurned(now.Add(-3 * time.Second))
	if b, _ := said(); b != 0 {
		t.Fatalf("3 seconds after a turn the world says it is %v seconds behind", b)
	}
	// The loop began the new day 40 seconds ago and has not come back.
	s.loopTurned(now.Add(-40 * time.Second))
	s.loopAt("starting the new day")
	b, at := said()
	if b < 39 || b > 45 || at != "starting the new day" {
		t.Fatalf("the loop last turned 40 seconds ago, starting the new day; the world says %v seconds at %q", b, at)
	}
	// The loop turns every 2 seconds with the clock held or stopped too:
	// a loop that stands is said to stand whatever the clock does.
	release := s.holdClock("a test", 1)
	if b, _ := said(); b < 39 {
		t.Errorf("with the clock held the world says the loop has stood %v seconds; it is 40", b)
	}
	release()
	if err := s.SetWarp(0); err != nil {
		t.Fatal(err)
	}
	if b, _ := said(); b < 39 {
		t.Errorf("with the clock stopped the world says the loop has stood %v seconds; it is 40", b)
	}
	if err := s.SetWarp(60); err != nil {
		t.Fatal(err)
	}
	// It turns again.
	s.loopTurned(time.Now())
	if b, at := said(); b != 0 || at != "" {
		t.Errorf("the loop has turned and the world says %v seconds at %q", b, at)
	}
}

// A world that is started with its clock stopped writes its books like
// any other. A pace set while they were being written used to start the
// clock at once, since a stopped clock took no hold, and the day then ran
// on books that were part written. The hold is now taken whatever the
// pace, and a pace set during it waits for its end.
func TestAStoppedClockIsHeldWhileTheBooksAreWritten(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Warp: 60, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if err := s.SetWarp(0); err != nil {
		t.Fatal(err)
	}
	release := s.holdClock("writing the books in a test", 1)
	h, held := s.Held()
	if !held || h.Resume != 0 {
		t.Fatalf("a stopped clock while the books are written: held %v, to go on at %d", held, h.Resume)
	}
	// The operator sets a pace before the books are in.
	if err := s.SetWarp(30); err != nil {
		t.Fatal(err)
	}
	if w := s.clock.Warp(); w != 0 {
		t.Fatalf("a pace set while the books are written started the clock at %d", w)
	}
	if h, _ := s.Held(); h.Resume != 30 {
		t.Fatalf("the pace asked for is 30; the hold will go on at %d", h.Resume)
	}
	release()
	if w := s.clock.Warp(); w != 30 {
		t.Errorf("the books are in and the clock runs at %d; 30 was asked for", w)
	}
	// With no pace asked for, the clock stays stopped at the end.
	if err := s.SetWarp(0); err != nil {
		t.Fatal(err)
	}
	release = s.holdClock("again", 1)
	release()
	if _, held := s.Held(); held {
		t.Error("the hold is still in force after its release")
	}
	if w := s.clock.Warp(); w != 0 {
		t.Errorf("nobody set a pace and the clock runs at %d after the hold", w)
	}
}

// The clock waits while the day is closed and the next is planned, as it
// waits for the books. The close reads each carrier's costs and the new
// day waits for each cancellation that is being announced: under load
// they took 3 minutes, the clock ran 17 hours into the new day meanwhile,
// and the flights of those hours never left.
func TestTheClockIsHeldWhileTheDayTurns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Warp: 120, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 2, 120)
	// A cancellation is being announced: the new day waits for it, here
	// for 1 second. At this pace that is 2 minutes of the day.
	s.turn.RLock()
	seen := make(chan HoldState, 1)
	go func() {
		time.Sleep(500 * time.Millisecond)
		h, _ := s.Held()
		seen <- h
		time.Sleep(500 * time.Millisecond)
		s.turn.RUnlock()
	}()
	before := s.clock.Pos(time.Now())
	start := time.Now()
	if s.wrapDay(ctx) {
		t.Fatal("the world stopped for a schedule change")
	}
	took, after := time.Since(start), s.clock.Pos(time.Now())
	if took < 900*time.Millisecond {
		t.Fatalf("the turn of the day took %s; the test holds it for 1 second", took)
	}
	if h := <-seen; h.Why == "" || h.Resume != 120 {
		t.Errorf("in the middle of the turn the hold is %+v; the clock is held, to go on at 120", h)
	}
	// Not held, the clock goes on 2 minutes in that second. Held, it
	// goes on for the moment between the end of the hold and this line.
	if moved := after - before; moved > 0.5 {
		t.Errorf("the clock went on %.1f minutes while the day turned for %s", moved, took)
	}
	// This world writes no books at midnight: the clock runs again.
	if _, held := s.Held(); held || s.clock.Warp() != 120 {
		t.Errorf("after the turn: held %v, pace %d", held, s.clock.Warp())
	}
}

// The clock stays held at the start until the day's loop is about to
// turn. The hold used to end when the books were in, and the ledger, the
// settlement and the billing of what was sold before the day came after
// it and before the loop's first turn. On a world of 35,000 flights under
// load they took 10 minutes: the clock went through 2 midnights and no
// flight left.
func TestTheClockWaitsAtTheStartForTheDaysLoop(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, Warp: 60, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 5*60, 60) // 05:00, at 1 minute of the day a second
	go s.FlyDay(ctx)
	// Watch for the first moment the clock runs, and ask then whether
	// the loop has said that it is turning.
	deadline := time.Now().Add(60 * time.Second)
	held := false
	for time.Now().Before(deadline) {
		_, h := s.Held()
		held = held || h
		if held && !h {
			break
		}
		time.Sleep(200 * time.Microsecond)
	}
	if !held {
		t.Fatal("the clock was never held while the first day's books were written")
	}
	if s.clock.Warp() != 60 {
		t.Fatalf("the hold ended and the clock runs at %d", s.clock.Warp())
	}
	if s.loop.turned.Load() == 0 {
		t.Error("the clock runs and the day's loop has not begun: the day goes by with no flights until it does")
	}
	if pos := s.clock.Pos(time.Now()); pos > 5*60+5 {
		t.Errorf("the clock stands at %.1f when the loop begins; the day began at 300", pos)
	}
}
