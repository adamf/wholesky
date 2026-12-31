package host

import (
	"time"

	"github.com/adamf/jetway/pkg/transport"
)

// The round of a carrier's availability.
//
// Each carrier sends the 4 classes of each of its flights to the
// distribution systems and to its partners on a timer, 30 seconds of the
// wall clock by default. A change to a class does not wait for the round:
// the round is a refresh of what the systems have already.
//
// The round does not follow the clock of the world. A world of 432
// carriers and 105,073 flights sends 13,134 messages in a round, the
// switch relays each to 5 distribution systems, and those systems read
// what the processors of the machine let them read. On 31 December 2026 a
// machine that had other work could not read that much. The links of the
// distribution systems filled, the pace of the world gave way and then
// held the clock for the links, and the round went on filling them: the
// clock stood for the 12 minutes of the run.
//
// So a round looks at the links before each message. While a link of the
// world is filling, it waits. When its time is over it stops, and the next
// round goes on from the message at which it stopped, so each flight has
// its turn when the links carry less than a round in the time of a round.

const (
	// roundYield is the share of the fullest queue of the links, as 1 in
	// roundYield, at which a round waits, and roundLeast the least count
	// of messages that is such a share. The pace of the world gives way
	// at a quarter of a queue at 30 times real time, and at less in
	// proportion at a faster pace: a 128th is under what it gives way at
	// to 600 times real time. A round that waits there does not slow the
	// world, and lets a clock that is held for the links go again.
	roundYield, roundLeast = 128, 16
	// roundLook is how long a round waits before it looks at the links
	// again.
	roundLook = 250 * time.Millisecond
)

// linkPressure reads the links of the process. A test gives its own.
var linkPressure = transport.LinkPressure

// linksFilling reports whether a link of the world has so many messages
// in its queue that a round of availability waits.
func linksFilling() bool {
	p := linkPressure()
	return p.Size > 0 && p.Deepest >= max(p.Size/roundYield, roundLeast)
}

// avsRound is where the round of a carrier's availability is: next is the
// part, a message of 24 flight-dates, that it sends next.
type avsRound struct{ next int }

// run sends 1 round of n parts, from the part at which the round before
// it stopped. Before each part it asks filling: while a link is filling
// it waits. wait reports false when the time of the round is over, and
// the round stops there, so the next round begins with the part that this
// one did not send. It returns the parts that it sent.
func (r *avsRound) run(n int, filling func() bool, wait func() bool, send func(part int)) int {
	if n <= 0 {
		return 0
	}
	for sent := 0; sent < n; sent++ {
		for filling() {
			if !wait() {
				return sent
			}
		}
		r.next %= n
		send(r.next)
		r.next++
	}
	return n
}
