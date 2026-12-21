package sim

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/transport"
)

// The pace gives way to the messages.
//
// Each system of the world sends its messages down a link, and a link
// has a queue. The traffic of a day is as much as the pace makes it: at
// 360 times real time the carriers of a large world send some thousands
// of messages a second. A link whose queue is full refuses the next
// message, and the message goes to the dead letter queue. Twice a world
// that was sent forward at 180 times and more lost its messages so: on
// 19 December 2026, 33,929 of them, and on 20 December 25,979, with a
// scorecard that then had 24,619 bags mishandled. At 30 times it lost
// none.
//
// A full queue is not the only harm, and not the first. A message that
// waits a second is late by as many minutes of the day as the pace has
// in a second: half a minute at 30 times real time, and 6 minutes at
// 360. A carrier's desks send each other the bag messages and the
// hold's report, and a flight whose report is minutes late leaves its
// bags behind. A trial at 360 times with every link far from full had
// 45,390 bags mishandled in 4,063 flights.
//
// The world now looks 4 times a second at 3 things: how late the
// carriers' own messages are (the host's wire.go), how many messages
// wait on its fullest link, and whether a link refused one. When the
// messages are 1 minute of the day late or more, or the links are
// filling, it halves the pace. When they have been on time for a second
// it takes a fortieth of the pace that was asked back, up to that pace.
// A pace that the world cannot carry is so flown at the pace that it
// can, and the line under the bar of each page says which. At 30 times
// real time there is no slower pace to take, and the clock is held, as
// it is for the day's books, until the messages are home.
//
// Holding alone was tried first. Each turn of the day's loop at 360
// times is 12 minutes of the day at once, a hold can only come between
// 2 turns, and a morning of it still lost 4,508 bags. A slower pace
// makes each turn smaller. Taking a quarter of the pace back each second
// was tried next: the pace ran past what the world could carry before
// the messages showed it, and a day lost 1,924 bags. The pace comes
// back in small steps so that it meets the limit slowly.
//
// A machine that follows a core's clock does not set it. The links of a
// world on several machines are still the pace's to fill.

const (
	// linkLook is how often the world looks at its links.
	linkLook = 250 * time.Millisecond
	// linksFull is the share of the fullest queue at which the pace gives
	// way at linksPace times real time, as 1 in linksFull. At a faster
	// pace fewer messages may wait, in proportion. linksEmpty is the share
	// of that depth under which the links count as empty, and linksLeast
	// the least depth that counts as full at any pace.
	linksFull, linksEmpty = 4, 4
	linksPace, linksLeast = 30, 16
	// linksCalm is how many looks pass between 2 changes of the pace, and
	// how many in a row must find the messages on time before the pace is
	// raised or a hold let go: 1 second.
	linksCalm = 4
	// lateMinutes is how many minutes of the day a carrier's own message
	// may be late before the pace gives way, and onTimeMinutes the
	// lateness under which the messages count as on time again.
	lateMinutes, onTimeMinutes = 1.0, 0.25
	// paceSteps is how many steps the pace takes from nothing to the pace
	// that was asked, when it comes back: 1 a second.
	paceSteps = 40
)

// linkWatch is the world's watch on its messages.
type linkWatch struct {
	// read is the links' pressure, and lag how late the carriers' own
	// messages are by the wall clock. A test gives its own.
	read func() transport.Pressure
	lag  func() time.Duration
	// release lets the clock go, while this watch holds it.
	release func()
	// refused is the links' count at the last look, and unanswered the
	// messages refused since the pace last gave way for them: a refusal
	// in the second after a change is answered when the second is up.
	refused, unanswered uint64
	// calm counts the looks in a row with the messages on time, and wait
	// the looks left before the pace may change again.
	calm, wait int
	started    bool
	// asked is the pace that the operator set, while the watch flies a
	// slower one, and 0 while the clock has the pace that was asked.
	asked atomic.Int64
	// slows counts the times the pace gave way, holds the times the clock
	// was held for the messages, and turned the messages that a link
	// refused since the watch began. The pages read them.
	slows, holds, turned atomic.Uint64
}

// holdDepth is how many messages may wait on the fullest link, of the
// size given, before the pace gives way.
func holdDepth(size, pace int) int {
	d := size / linksFull
	if pace > linksPace {
		d = d * linksPace / pace
	}
	return max(d, linksLeast)
}

// setPaceForLinks sets the clock's pace for the watch. It is set under
// the hold's lock, as the operator's pace is, and a hold for the books
// takes it up when it ends.
func (s *Sim) setPaceForLinks(w int) {
	s.hold.mu.Lock()
	defer s.hold.mu.Unlock()
	if s.hold.active {
		s.hold.state.Resume = w
		return
	}
	s.clock.SetWarp(time.Now(), w)
}

// lookAtLinks is one look: it slows the pace when the messages are late
// or the links are filling, holds the clock when there is no slower pace
// to take, and gives the pace back when the messages are on time.
func (s *Sim) lookAtLinks() {
	w := &s.links
	read := w.read
	if read == nil {
		read = transport.LinkPressure
	}
	p := read()
	if !w.started {
		// What was refused before the watch began is not this pace's.
		w.started, w.refused = true, p.Refused
	}
	w.turned.Add(p.Refused - w.refused)
	w.unanswered += p.Refused - w.refused
	w.refused = p.Refused
	fresh := w.unanswered
	if s.clock == nil || s.coreURL != "" {
		return
	}
	// The pace is the clock's, or the one it takes up when a hold ends.
	pace := s.clock.Warp()
	h, held := s.Held()
	if held {
		pace = h.Resume
	}
	full := p.Size > 0 && p.Deepest >= holdDepth(p.Size, pace)
	// How late the carriers' own messages are, in minutes of the day at
	// the pace.
	late := s.messagesLate().Seconds() * float64(pace) / 60
	pressed := full || fresh > 0 || late >= lateMinutes
	onTime := !full && fresh == 0 && late <= onTimeMinutes
	if onTime {
		w.calm++
	} else {
		w.calm = 0
	}
	if w.wait > 0 {
		w.wait--
	}
	why := func() string {
		switch {
		case fresh > 0:
			return fmt.Sprintf("a link was full and refused %d messages", fresh)
		case full:
			return fmt.Sprintf("%d of %d messages wait on the link to %s", p.Deepest, p.Size, p.Peer)
		}
		return fmt.Sprintf("the carriers' own messages are %.0f minutes of the day late", late)
	}
	switch {
	case held && w.release == nil:
		// The books hold the clock: nothing new is sent, and the pace
		// waits for the hold to end.
		w.unanswered = 0
	case w.release != nil:
		// The watch holds the clock, at the slowest pace it takes. The
		// hold is the answer to a refusal, and a second with none ends it.
		w.unanswered = 0
		if w.calm >= linksCalm {
			w.release()
			w.release, w.calm, w.wait = nil, 0, linksCalm
		}
	case pressed && pace == 0:
		// A clock that somebody stopped sends nothing new.
		w.unanswered = 0
	case pressed && w.wait > 0:
		// The last change has not had its second.
	case pressed && pace > linksPace:
		if w.asked.Load() == 0 {
			w.asked.Store(int64(pace))
		}
		slower := max(linksPace, pace/2)
		s.setPaceForLinks(slower)
		w.slows.Add(1)
		w.wait, w.unanswered = linksCalm, 0
		s.log.Info("the pace gives way to the messages", "from", pace, "to", slower, "asked", w.asked.Load(), "why", why())
	case pressed:
		// No slower pace to take: the clock waits for the messages.
		w.release = s.holdClockForLinks("waiting for its messages at this pace: " + why())
		w.holds.Add(1)
		w.calm, w.unanswered = 0, 0
	case w.calm >= linksCalm && w.wait == 0:
		asked := int(w.asked.Load())
		if asked == 0 || pace == 0 {
			break
		}
		faster := min(asked, pace+max(asked/paceSteps, 1))
		s.setPaceForLinks(faster)
		w.calm, w.wait = 0, linksCalm
		if faster >= asked {
			w.asked.Store(0)
			s.log.Info("the clock has the pace that was asked again", "pace", faster)
		}
	}
}

// messagesLate is the longest that a desk of any carrier here has waited
// for a message of its own that is not home, by the wall clock.
func (s *Sim) messagesLate() time.Duration {
	if s.links.lag != nil {
		return s.links.lag()
	}
	now := time.Now()
	var lag time.Duration
	for _, t := range s.Tenants {
		lag = max(lag, t.WireLag(now))
	}
	return lag
}

// watchLinks looks at the links until the world stops.
func (s *Sim) watchLinks(ctx context.Context) {
	tick := time.NewTicker(linkLook)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			s.lookAtLinks()
		}
	}
}
