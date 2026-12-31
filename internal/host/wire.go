package host

import (
	"context"
	"time"

	"github.com/adamf/jetway/pkg/baggage"
	"github.com/adamf/jetway/pkg/dcs"
)

// The wire between a carrier's own desks.
//
// A carrier's check-in desk, its sortation system and its departure
// control are this tenant at 3 addresses. What one desk tells another
// crosses the switch and comes back down the carrier's own circuit. The
// ground timetable gives each message minutes: the bag messages go at
// check-in, the sortation system reports the hold at 12 minutes to
// departure, and the door closes at 10.
//
// At 30 times real time, 2 minutes of the day are 4 seconds, and a
// message is home in a hundredth of that. At 360 times the report and
// the door fall in the same turn of the day's loop, a few thousandths of
// a second apart. The door closed before the report was home, and
// departure control counted each bag of the flight as left behind: in a
// trial on 20 December 2026, 45,390 bags in 4,063 flights, with no link
// full and no message refused. At 30 times the same hours had none.
//
// A desk now waits for what it was sent. The sortation system reports
// when the bag messages that check-in sent it have arrived, and the door
// closes when the report has. Each waits a bounded time by the wall
// clock, so a message that is lost costs its flight that time and no
// more. At the pace a person plays at, neither waits at all.

// wireWait is how long a desk waits for a message of its own carrier to
// come down the circuit, by the wall clock. A test shortens it.
var wireWait = 3 * time.Second

// holdMayReport says the sortation system has heard of each bag that
// check-in told it of.
func holdMayReport(w wire) bool { return w.heard >= w.announced }

// doorMayClose says the hold's report is home. A departure with no bag
// announced has no report to wait for.
func doorMayClose(w wire) bool {
	return w.announced <= 0 || (w.made && w.applied >= w.reported)
}

// bagMessageHome counts a bag message that came down the circuit: a bag
// source message at the sortation system, or the hold's report at
// departure control.
func (t *Tenant) bagMessageHome(m *baggage.Message) {
	wk, ok := wireOf(m)
	if !ok {
		return
	}
	n := bagTags(m)
	switch m.Kind {
	case baggage.KindBSM:
		if m.Change == "DEL" {
			n = -n
		}
		t.onWire(wk, false, func(w *wire) { w.heard += n })
	case baggage.KindBPM:
		t.onWire(wk, false, func(w *wire) { w.applied += n })
	}
}

// wire counts, for one departure, the bag tags that the desks have sent
// each other and the ones that have arrived.
type wire struct {
	// announced is the tags that check-in has told the sortation system
	// of, less the ones it told it to pull. heard is the same as the
	// sortation system has it.
	announced, heard int
	// reported is the tags in the hold report, made says the report was
	// sent, and applied is the tags that departure control has from it.
	reported, applied int
	made              bool
	// since is when a desk began to wait for a message that is not home
	// yet, and zero while each message sent is home.
	since time.Time
}

// waiting says a message that a desk sent is not home.
func (w wire) waiting() bool {
	return w.heard < w.announced || (w.made && w.applied < w.reported)
}

// wireLost is how long a message may be on its way before the world
// takes it for lost and stops counting how late it is.
const wireLost = 10 * time.Second

// WireLag is how late the carrier's own messages are, by the wall clock:
// the longest that a desk has waited for a message that is not home yet.
// A message that has been on its way for longer than wireLost is taken
// for lost and not counted. The world holds its clock on this figure
// when it is too many minutes of the day (the simulator's links.go).
func (t *Tenant) WireLag(now time.Time) time.Duration {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	var lag time.Duration
	for _, w := range t.wires {
		if w.since.IsZero() {
			continue
		}
		if d := now.Sub(w.since); d > lag && d <= wireLost {
			lag = d
		}
	}
	return lag
}

// wireKey names a departure for the wire: its flight, its date and its
// boarding point. A number flies several legs a day, and each leg's bags
// are its own.
func wireKey(flight, date, board string) string { return flight + "/" + date + "/" + board }

// wireOf is the departure that a bag message is about. Its version
// element names the station: 1LDEN is a local bag at DEN.
func wireOf(m *baggage.Message) (string, bool) {
	if m == nil || m.Outbound == nil || len(m.Version) < 5 {
		return "", false
	}
	return wireKey(m.Outbound.Flight, m.Outbound.Date, m.Version[2:]), true
}

// onWire changes a departure's counts under the ground lock. A desk that
// sends opens the departure's counts. A message that arrives changes
// counts that are open and opens none: the door's close ends them, and a
// message that comes after it has nobody waiting.
func (t *Tenant) onWire(key string, sends bool, fn func(w *wire)) {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	if t.wires == nil {
		t.wires = map[string]*wire{}
	}
	w := t.wires[key]
	if w == nil {
		if !sends {
			return
		}
		w = &wire{}
		t.wires[key] = w
	}
	fn(w)
	switch {
	case !w.waiting():
		w.since = time.Time{}
	case w.since.IsZero():
		w.since = time.Now()
	}
}

// bagTags is how many tags a bag message carries.
func bagTags(m *baggage.Message) int {
	n := 0
	for _, tag := range m.Tags {
		n += max(1, tag.Count)
	}
	return n
}

// awaitWire waits until a departure's counts satisfy done, for wireWait
// at most. It reports whether they did.
func (t *Tenant) awaitWire(ctx context.Context, key dcs.Key, done func(w wire) bool) bool {
	k := wireKey(key.Flight, key.Date, key.Board)
	return t.waitFor(ctx, wireWait, func() bool {
		t.groundMu.Lock()
		var w wire
		if p := t.wires[k]; p != nil {
			w = *p
		}
		t.groundMu.Unlock()
		return done(w)
	})
}

// stoodWait is how long a desk waits for a message of its own carrier
// while the world's clock stands, by the wall clock. A test shortens it.
var stoodWait = time.Minute

// waitFor waits until done reports true, and reports whether it did. It
// gives up when the world's clock has run for limit while it waited.
//
// The time in which the clock stands is not counted. A world that is
// held or stopped loses no minute of its day while a message is on its
// way, so a message that is late then costs its flight nothing. Until 31
// December 2026 the limit was of the wall clock alone. A test stops the
// clock at each step, and on a machine with much other work a bag
// message took longer than the 3 seconds of wireWait: the hold's report
// went without the bag, and the day had a cost line for bags that the
// same day on a quiet machine did not have.
//
// A wait while the clock stands ends after stoodWait: a message that is
// lost must not stop a world for good.
func (t *Tenant) waitFor(ctx context.Context, limit time.Duration, done func() bool) bool {
	var ran, stood time.Duration
	last := time.Now()
	for {
		if done() {
			return true
		}
		if ctx.Err() != nil || ran > limit || stood > stoodWait {
			return false
		}
		time.Sleep(2 * time.Millisecond)
		now := time.Now()
		if t.clockRuns == nil || t.clockRuns() {
			ran += now.Sub(last)
		} else {
			stood += now.Sub(last)
		}
		last = now
	}
}
