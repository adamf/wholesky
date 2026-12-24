package host

// A cancelled flight that is put back: the carrier's own systems undo what
// CancelFlight did.
//
// The airport's note that the flight does not fly goes, and with it the
// departure control record that the cancellation closed: the next name
// list opens the flight again. The classes go back to their ladder, so
// the flight is for sale. The reservation system stops moving the
// flight's passengers. A passenger whom it has moved stays on the new
// flight: the old seat is given up, the ticket is reissued, and another
// carrier may hold the new seat. A passenger who is still on the flight
// flies on it, and the task to move that passenger comes off the queue.

import (
	"context"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// codeCancelled is the code of the task that a cancellation puts on the
// schedule-change queue for each booking of the flight (jetway's
// pkg/irops).
const codeCancelled = "schedule_cnl"

// reinstateWait is how long Reinstate waits, by the wall clock, for the
// pass that is moving the flight's passengers to end the booking that it
// is at. A test shortens it.
var reinstateWait = 5 * time.Second

// Reinstatement is what the carrier's systems did when a cancelled flight
// was put back, and what became of the flight's passengers.
type Reinstatement struct {
	// Staying is the seats that are still held on the flight: those
	// passengers fly on it. Own is the part of them in the carrier's own
	// book. The others are bookings that a distribution system holds.
	Staying int `json:"staying"`
	Own     int `json:"own"`
	// Moved is the seats of the carrier's own book that the carrier moved
	// to other flights, and that stay there. A distribution system moves
	// the bookings that it holds, and they are not in this count.
	Moved int `json:"moved"`
	// Record is the flight's record of the passengers that the carrier
	// moved, and HasRecord says the carrier has one.
	Record    Reaccommodated `json:"record"`
	HasRecord bool           `json:"has_record"`
}

// Reinstate is the carrier's own systems hearing that a cancelled flight
// flies again.
func (t *Tenant) Reinstate(ctx context.Context, f world.Flight, day time.Time) Reinstatement {
	var out Reinstatement
	key := flightKey(f, day)
	t.groundMu.Lock()
	delete(t.cancelled, legKey(key))
	t.groundMu.Unlock()
	t.stopReaccom(f)
	// The record that the cancellation closed goes, with what the carrier
	// held about the departure. A new name list opens the flight.
	t.Forget(ctx, f, day)
	t.sales(f, day, "")
	// The bookings that are still on the flight.
	wire := strings.ToUpper(day.Format("02Jan"))
	recs, err := t.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 5000)
	if err != nil {
		t.log.Warn("a reinstated flight's bookings could not be read", "flight", f.Carrier+f.Number, "err", err)
	}
	for _, rec := range recs {
		for i := range rec.Segments {
			sg := &rec.Segments[i]
			if !store.SegmentOnFlight(sg, f.Carrier+f.Number, wire) || sg.Board != f.From || !rescode.ActionCode(sg.Status).Confirmed() {
				continue
			}
			out.Staying += sg.Seats
			if !reaccomMoves(rec) {
				continue
			}
			out.Own += sg.Seats
			t.workCancellationTask(ctx, rec.ID, sg.Ref)
		}
	}
	// The passengers who are still on the flight, and were told that it
	// was cancelled, are told that it flies.
	t.tellReinstated(ctx, f, day)
	if r := t.desk(); r != nil {
		r.mu.Lock()
		if fl := r.flights[reaccomKey(f)]; fl != nil {
			// The parties that were left behind are on the flight again.
			for loc, m := range fl.by {
				if m.Left != "" {
					delete(fl.by, loc)
				}
			}
			// What they were told is of a cancellation that is over. A
			// second cancellation is told afresh.
			for loc := range fl.heard {
				if _, moved := fl.by[loc]; !moved {
					delete(fl.heard, loc)
				}
			}
			fl.tally()
			fl.Reinstated, fl.Staying = true, out.Staying
			out.Moved = fl.Moved
			out.Record, out.HasRecord = fl.view(true), true
		}
		r.mu.Unlock()
	}
	return out
}

// workCancellationTask takes the task to move a booking off a cancelled
// flight from the carrier's queue: the flight flies.
func (t *Tenant) workCancellationTask(ctx context.Context, pnrID string, segment int) {
	r := t.desk()
	if r == nil {
		return
	}
	items, err := t.Store.ListQueue(ctx, store.QueueFilter{Queue: store.QueueScheduleChange, PNRID: pnrID})
	if err != nil {
		return
	}
	for _, it := range items {
		if it.Pending() && it.Code == codeCancelled && it.SegmentRef == segment {
			if err := r.queues.Work(ctx, it.ID, "reinstate", "the flight is reinstated"); err != nil {
				t.log.Debug("a reinstated flight's task was not worked", "locator", it.Locator, "err", err)
			}
		}
	}
}

// stopReaccom ends the moving of a flight's passengers. The passes that
// wait for the flight are taken off the desk's list. A pass that is at
// work on the flight ends with the booking that it is at, and stopReaccom
// waits for that, for reinstateWait at the most.
func (t *Tenant) stopReaccom(f world.Flight) {
	r := t.desk()
	if r == nil {
		return
	}
	key := reaccomKey(f)
	r.mu.Lock()
	fl := r.flights[key]
	if fl == nil {
		r.mu.Unlock()
		return
	}
	fl.stopped = true
	// A party that has not answered keeps the flight that it was given.
	for loc := range fl.waits {
		if m, ok := fl.by[loc]; ok {
			m.AnswersAt = 0
			fl.by[loc] = m
		}
	}
	fl.waits = map[string]reaccomJob{}
	rest := r.jobs[:0]
	for _, job := range r.jobs {
		if reaccomKey(job.f) == key {
			fl.waiting--
			continue
		}
		rest = append(rest, job)
	}
	r.jobs = rest
	fl.Working = fl.waiting > 0
	r.mu.Unlock()
	for until := time.Now().Add(reinstateWait); time.Now().Before(until); time.Sleep(2 * time.Millisecond) {
		r.mu.Lock()
		working := fl.waiting > 0
		r.mu.Unlock()
		if !working {
			return
		}
	}
}

// stopped says a flight's passengers are no longer moved: the flight was
// put back.
func (r *reaccom) stopped(key string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	fl := r.flights[key]
	return fl != nil && fl.stopped
}
