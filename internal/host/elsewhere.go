package host

// The passengers of a booking that a distribution system holds.
//
// The system moves such a booking, and its agency tells the customer
// (internal/sim/agencies.go). The carrier has a copy of the booking, and
// the copy has the contact that the agency passed on: SSR CTCE for an
// e-mail address, SSR CTCM for a mobile number, SSR CTCR for a passenger
// who refused one. Delta's page for agencies gives the purpose of the 2
// contacts: the customer has "timely and relevant information from the
// airline" (pro.delta.com, "Compliance With IATA Standard of SSRCTCE/M/R
// Fields"). So the carrier tells such a passenger itself, under its tell
// policy. A passenger who refused is counted as not reached. A booking
// with none of the 3 is the agency's alone, and the carrier makes no
// notice for it.

import (
	"context"

	"github.com/adamf/jetway/pkg/notify"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/world"
)

// hasContact says a record has a contact for operations, or the refusal of
// one, for at least 1 of its passengers.
func hasContact(rec *pnr.PNR) bool {
	for _, p := range rec.Passengers {
		if c := rec.ContactFor(p.Ref); c.Reachable() || c.Refused {
			return true
		}
	}
	return false
}

// tells says the carrier makes its own notices for a record: a record of
// its own book, and a record that a distribution system holds when it has
// a contact.
func tells(rec *pnr.PNR) bool { return reaccomMoves(rec) || hasContact(rec) }

// TellMoved tells the passengers of a booking that a distribution system
// holds of the flights that the system gave them in place of a cancelled
// one, where the carrier's policy tells them and its copy of the booking
// has a contact. locator is the carrier's own locator of the copy.
func (t *Tenant) TellMoved(ctx context.Context, locator string, was pnr.Segment, now []pnr.Segment) {
	r := t.desk()
	if r == nil || locator == "" {
		return
	}
	n := r.telling()
	if n == nil {
		return
	}
	rec, err := t.Store.GetPNR(ctx, locator)
	if err != nil || reaccomMoves(rec) || !hasContact(rec) {
		return
	}
	n.Notify(ctx, rec, notify.Event{Kind: notify.Moved, Segment: was, To: now})
}

// WordOf is the minute of the day at which the carrier's own notice first
// reached a booking of a flight: the notice of its cancellation or of the
// flights in its place, or with newTimes that of the new times of a delay.
func (t *Tenant) WordOf(f world.Flight, locator string, newTimes bool) (int, bool) {
	r := t.desk()
	if r == nil {
		return 0, false
	}
	key := reaccomKey(f)
	if !newTimes {
		h, ok := r.heardOf(key, locator)
		return h.at, ok
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.newTimes[key][locator]
	return at, ok
}

// AnswerOf is what a party with new flights after a cancellation answers,
// by its own number: accepted, another flight or refund.
func AnswerOf(locator string, tomorrow bool) string { return answerOf(locator, tomorrow) }

// DelayAnswerOf is what a party of a long delay answers, by its own number
// for a delay. tomorrow says the flight now leaves on the next day.
func DelayAnswerOf(locator string, tomorrow bool) string {
	return answerFor(DelayDraw(locator), tomorrow)
}
