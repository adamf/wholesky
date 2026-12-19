package sim

import (
	"sync"
	"time"
)

// The hold on the clock while the day's books are written.
//
// A world started with a fill writes the bookings its flights already
// hold before the day runs, and writes them again at each midnight. On a
// large world that takes minutes. The clock used to run meanwhile: at 30
// times real time, 10 minutes of writing was 5 hours of the day in which
// nothing left, because the day's loop waits for the books, or in which
// flights closed on the part of their name lists that was written. The
// globe was empty and the scorecards counted flights as flown with nobody
// on them.
//
// The clock now stops while the books are written and goes on when they
// are in. A pace that the operator sets during the hold takes effect at
// its end. A machine that follows a core's clock does not hold its own.
//
// At midnight the hold begins before the day is closed and the next is
// planned, and not after: those 2 steps wait for locks that the day's
// work holds, and a clock that ran through them left the first hours of
// the new day without their flights.

// HoldState is the hold as the pages show it.
type HoldState struct {
	Why   string    `json:"why"`
	Since time.Time `json:"since"`
	// Resume is the pace the clock takes up when the hold ends.
	Resume int `json:"resume"`
	// Carriers is how many carriers' books are to be written, Done how
	// many are, and Passengers the passengers written so far.
	Carriers   int   `json:"carriers"`
	Done       int   `json:"done"`
	Passengers int64 `json:"passengers"`
}

type clockHold struct {
	mu     sync.Mutex
	active bool
	state  HoldState
}

// holdClock stops the day's clock and returns the call that lets it go.
// It does nothing when the clock is another machine's to set, or when a
// hold is in force already.
//
// A clock that is stopped already is held too, to go on stopped. A pace
// that is set while the books are written then waits for them like any
// other. Without the hold it started the clock at once.
func (s *Sim) holdClock(why string, carriers int) (release func()) {
	if s.coreURL != "" || s.clock == nil {
		return func() {}
	}
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	if s.hold.active {
		return func() {}
	}
	w := s.clock.Warp()
	now := time.Now()
	if w != 0 {
		s.clock.SetWarp(now, 0)
	}
	s.hold.active = true
	s.hold.state = HoldState{Why: why, Since: now, Resume: w, Carriers: carriers}
	s.log.Info("the clock is held", "why", why, "pos", int(s.clock.Pos(now)))
	return func() {
		s.hold.mu.Lock()
		defer s.hold.mu.Unlock()
		if !s.hold.active {
			return
		}
		s.hold.active = false
		// The pace it had, or the one set during the hold. A clock that
		// was stopped and was given no pace stays stopped.
		if s.clock.Warp() == 0 && s.hold.state.Resume > 0 {
			s.clock.SetWarp(time.Now(), s.hold.state.Resume)
		}
		s.log.Info("the clock runs again", "warp", s.clock.Warp(), "held", time.Since(s.hold.state.Since).Round(time.Second).String())
	}
}

// holdFor says what the hold in force is now for: the hold at midnight
// is first for the turn of the day and then for the books.
func (s *Sim) holdFor(why string) {
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	if s.hold.active {
		s.hold.state.Why = why
	}
}

// Held is the hold in force, if there is one.
func (s *Sim) Held() (HoldState, bool) {
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	return s.hold.state, s.hold.active
}

// wrote counts a batch of records into the hold's progress, and filled
// counts a carrier whose book is written.
func (s *Sim) wrote(passengers int) {
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	if s.hold.active {
		s.hold.state.Passengers += int64(passengers)
	}
}

func (s *Sim) filled(carrier string) {
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	if s.hold.active {
		s.hold.state.Done++
	}
}
