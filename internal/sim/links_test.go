package sim

import (
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/transport"
)

// The pace gives way to the messages. A world that was sent forward at
// 180 and 360 times real time sent more than it could carry: on 20
// December 2026 the log had 697,416 warnings of a link that was not
// read, 25,979 lines of dead letters, and a scorecard with 24,619 bags
// mishandled. Nothing slowed the clock. The looks here are counted by
// hand: 4 a second, a change of pace at most once a second, the pace
// halved when the carriers' own messages are 1 minute of the day late,
// and a fortieth of the pace asked taken back after a second on time.
func TestThePaceGivesWayToTheMessages(t *testing.T) {
	// At a faster pace fewer messages may wait on a link, in proportion.
	for _, c := range []struct{ size, pace, want int }{
		{512, 30, 128}, {512, 12, 128}, {512, 60, 64}, {4096, 30, 1024}, {4096, 360, 85}, {4096, 600, 51}, {512, 360, 16}, {512, 600, 16}} {
		if got := holdDepth(c.size, c.pace); got != c.want {
			t.Errorf("a queue of %d at %d times real time is full at %d waiting, want %d", c.size, c.pace, got, c.want)
		}
	}
	s := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.clock.Sync(time.Now(), 600, 360)
	now := transport.Pressure{Links: 20, Size: 512, Peer: "UA"}
	var lag time.Duration
	s.links.read = func() transport.Pressure { return now }
	s.links.lag = func() time.Duration { return lag }
	// looks is a number of looks with a lateness, in milliseconds, and so
	// many messages waiting on the fullest link.
	looks := func(n int, lateMS, deepest int) {
		lag, now.Deepest = time.Duration(lateMS)*time.Millisecond, deepest
		for i := 0; i < n; i++ {
			s.lookAtLinks()
		}
	}
	pace := func() int { return s.clock.Warp() }
	asked := func() int { return int(s.links.asked.Load()) }

	// On time, the clock has the pace that was asked.
	looks(8, 0, 0)
	if pace() != 360 || asked() != 0 {
		t.Fatalf("on time: pace %d, asked %d", pace(), asked())
	}
	// At 360 times a sixth of a second is 1 minute of the day. 165 ms is
	// 0.99 minutes: not yet late.
	looks(1, 165, 0)
	if pace() != 360 {
		t.Fatalf("with the messages 0.99 minutes late the pace is %d", pace())
	}
	// 170 ms is 1.02 minutes: the pace is halved, and the world says what
	// was asked.
	looks(1, 170, 0)
	if pace() != 180 || asked() != 360 {
		t.Fatalf("with the messages 1.02 minutes late: pace %d, asked %d, want 180 of 360", pace(), asked())
	}
	if w := s.World(); w.PaceAsked != 360 || w.PaceSlows != 1 || w.Warp != 180 {
		t.Errorf("the world's own description: pace %d of %d asked, %d slows", w.Warp, w.PaceAsked, w.PaceSlows)
	}
	// The pace changes once a second at most: 3 more looks at late
	// messages leave it, and the fourth halves it again. At 180 times,
	// 700 ms is 2.1 minutes.
	looks(3, 700, 0)
	if pace() != 180 {
		t.Fatalf("the pace changed again %d looks after it changed: %d", 3, pace())
	}
	looks(1, 700, 0)
	if pace() != 90 {
		t.Fatalf("a second later, still late: pace %d, want 90", pace())
	}
	// 90 to 45, and 45 to 30: there is no pace under 30 to take.
	looks(4, 1400, 0)
	looks(4, 2800, 0)
	if pace() != 30 || asked() != 360 {
		t.Fatalf("after 4 halvings: pace %d, asked %d, want 30 of 360", pace(), asked())
	}
	// Late at 30 times too (4.1 seconds are 2.05 minutes): the clock is
	// held, and the page says for what.
	looks(4, 4100, 0)
	h, is := s.Held()
	if !is || !h.Links || pace() != 0 || h.Resume != 30 || !strings.Contains(h.Why, "2 minutes of the day late") {
		t.Fatalf("late at the slowest pace: held %v, %+v, pace %d", is, h, pace())
	}
	if w := s.World(); w.LinkHolds != 1 || w.PaceSlows != 4 {
		t.Errorf("the world counts %d holds and %d slows, want 1 and 4", w.LinkHolds, w.PaceSlows)
	}
	// On time for 3 looks is not yet a second. The fourth lets it go.
	looks(3, 0, 0)
	if _, is := s.Held(); !is {
		t.Fatal("the clock went on after 3 looks on time, and it waits for 4")
	}
	looks(1, 0, 0)
	if _, is := s.Held(); is || pace() != 30 {
		t.Fatalf("after a second on time: held %v, pace %d", is, pace())
	}
	// Each second on time gives a fortieth of the 360 asked back: 9.
	looks(4, 0, 0)
	if pace() != 39 {
		t.Fatalf("a second on time at 30: pace %d, want 39", pace())
	}
	looks(4, 0, 0)
	if pace() != 48 {
		t.Fatalf("a second on time at 39: pace %d, want 48", pace())
	}
	// 35 more seconds are 315 more, which is 363: the 360 asked.
	looks(4*34, 0, 0)
	if pace() != 354 || asked() != 360 {
		t.Fatalf("after 36 seconds on time: pace %d of %d asked, want 354 of 360", pace(), asked())
	}
	looks(4, 0, 0)
	if pace() != 360 || asked() != 0 {
		t.Fatalf("after 37 seconds on time: pace %d, asked %d, want 360 and no more asked", pace(), asked())
	}
	looks(8, 0, 0)
	if pace() != 360 {
		t.Fatalf("the pace went past what was asked: %d", pace())
	}

	// A link that fills slows the pace too. At 360 times a queue of 512
	// is full at 16.
	looks(1, 0, 15)
	if pace() != 360 {
		t.Fatalf("with 15 of 512 waiting the pace is %d", pace())
	}
	looks(1, 0, 16)
	if pace() != 180 {
		t.Fatalf("with 16 of 512 waiting the pace is %d, want 180", pace())
	}
	// And so does a link that refused messages.
	now.Refused = 7
	looks(4, 0, 0)
	if pace() != 90 {
		t.Fatalf("after a link refused 7 messages the pace is %d, want 90", pace())
	}
	if w := s.World(); w.Refused != 7 {
		t.Errorf("the world counts %d messages refused, want 7", w.Refused)
	}
	looks(8, 0, 0) // on time: the pace comes back, and nothing is owed

	// At the slowest pace a link that refuses holds the clock, and a
	// second with no refusal lets it go.
	if err := s.SetWarp(30); err != nil {
		t.Fatal(err)
	}
	looks(4, 0, 0) // the second since the last change
	now.Refused = 9
	looks(1, 0, 0)
	if h, is := s.Held(); !is || !strings.Contains(h.Why, "refused 2 messages") {
		t.Fatalf("a link refused 2 messages at 30 times: held %v, %q", is, h.Why)
	}
	looks(3, 0, 0)
	now.Refused = 10
	looks(1, 0, 0) // another refusal: the second starts again
	looks(3, 0, 0)
	if _, is := s.Held(); !is {
		t.Fatal("the clock went on 3 looks after a link refused a message")
	}
	looks(1, 0, 0)
	if _, is := s.Held(); is || pace() != 30 {
		t.Fatalf("a second after the last refusal: held %v, pace %d", is, pace())
	}

	// A pace that the operator sets is the pace asked from then on.
	if err := s.SetWarp(60); err != nil {
		t.Fatal(err)
	}
	if pace() != 60 || asked() != 0 {
		t.Fatalf("the operator set 60: pace %d, asked %d", pace(), asked())
	}
	looks(12, 0, 0)
	if pace() != 60 {
		t.Fatalf("the pace left what the operator set: %d", pace())
	}
	// A clock that somebody stopped sends nothing new, and is left alone.
	s.clock.Sync(time.Now(), 700, 0)
	looks(8, 9000, 500)
	if _, is := s.Held(); is || pace() != 0 {
		t.Errorf("a stopped clock: held %v, pace %d", is, pace())
	}
}

// The clock is held for the books and for the links at once, and goes
// on when neither holds it. A hold for the links that ended during the
// writing of the books used to be the only hold there was: it would
// have started the clock in the middle of the writing.
func TestTheClockIsHeldForTheBooksAndTheLinksAtOnce(t *testing.T) {
	s := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.clock.Sync(time.Now(), 23*60+59, 360)
	links := s.holdClockForLinks("waiting for its message links to empty")
	// Midnight comes while the links are held.
	books := s.holdClock("closing the day and starting the next", 5)
	h, is := s.Held()
	if !is || h.Links || h.Why != "closing the day and starting the next" || h.Carriers != 5 || h.Resume != 360 {
		t.Fatalf("held for both, the page shows the books: %+v", h)
	}
	s.holdFor("writing the new day's bookings")
	links()
	h, is = s.Held()
	if !is || s.clock.Warp() != 0 || h.Why != "writing the new day's bookings" {
		t.Fatalf("the links emptied during the writing: held %v at pace %d, %+v", is, s.clock.Warp(), h)
	}
	links() // twice is once
	books()
	if _, is := s.Held(); is || s.clock.Warp() != 360 {
		t.Fatalf("with the books in and the links empty the clock is held %v at pace %d", is, s.clock.Warp())
	}

	// The other order: the links fill while the books are written.
	books = s.holdClock("writing the bookings", 5)
	links = s.holdClockForLinks("waiting for its message links to empty")
	books()
	h, is = s.Held()
	if !is || !h.Links || s.clock.Warp() != 0 || h.Why != "waiting for its message links to empty" {
		t.Fatalf("the books are in and the links are full: held %v at pace %d, %+v", is, s.clock.Warp(), h)
	}
	links()
	if _, is := s.Held(); is || s.clock.Warp() != 360 {
		t.Fatalf("after both the clock is held %v at pace %d", is, s.clock.Warp())
	}
}
