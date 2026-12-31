package sim

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// Retention: what a machine forgets while the day runs.
//
// A region runs a couple of hundred carriers' reservation systems in one
// process, and each keeps every record and its history until the day
// wraps. The day is long: the machines were running out of memory hours
// before the wrap. A journey that has flown is finished business for the
// simulator (the real systems archive it; nothing here reads it again), so
// every few minutes each book drops the records whose last segment left
// more than a few hours ago, and each distribution system drops the
// availability beliefs whose flights have gone.

// flownAfter is how long after its last departure a record is kept, so a
// late departure and its movements are still on the book.
const flownAfter = 3 * time.Hour

// simNow is the world's clock as an instant on the booking day, UTC: the
// world keeps every time UTC, so a segment's date and time compare to it
// directly.
func (s *Sim) simNow() time.Time {
	return s.utcDate().UTC().Truncate(24 * time.Hour).Add(time.Duration(s.utcPos(time.Now()) * float64(time.Minute)))
}

// departureOf is a segment's departure instant, UTC, or zero when the
// segment does not carry one.
//
// A segment with a date and no time has not flown, as far as the record
// says: its departure is taken as the end of its date. A booking made on
// the day carries no time. Taken as leaving at 00:00, it was dropped from
// the carrier's book 3 hours into the day, before its flight had left,
// and the passenger was on no name list. schedule, when given, is the
// departure minute of a segment's flight, and settles it.
func departureOf(sg pnr.Segment, schedule func(pnr.Segment) (minute int, ok bool)) time.Time {
	if sg.Depart.IsZero() {
		return time.Time{}
	}
	d := sg.Depart.UTC()
	if hm := sg.DepartTime; len(hm) == 4 {
		h, herr := strconv.Atoi(hm[:2])
		m, merr := strconv.Atoi(hm[2:])
		if herr == nil && merr == nil {
			return d.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
		}
	}
	if schedule != nil {
		if minute, ok := schedule(sg); ok {
			return d.Truncate(24 * time.Hour).Add(time.Duration(minute) * time.Minute)
		}
	}
	return d.Truncate(24 * time.Hour).Add(24 * time.Hour)
}

// scheduled is the minute a segment's flight leaves by the schedule and
// the day's delay, for a segment that carries no time.
func (s *Sim) scheduled(sg pnr.Segment) (int, bool) {
	s.depOnce.Do(func() {
		s.depOf = map[string]world.Flight{}
		for _, fs := range s.timetables() {
			for _, f := range fs {
				s.depOf[dayplan.Key(f)] = f
				if f.Marketing != "" && f.MarketingNumber != "" {
					s.depOf[f.Marketing+strings.TrimLeft(f.MarketingNumber, "0")+"/"+f.From] = f
				}
			}
		}
	})
	f, ok := s.depOf[sg.Carrier+strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
	if !ok {
		return 0, false
	}
	dep, _ := s.flightDelays(f, s.dateOf(f.Carrier))
	return f.DepMin + dep, true
}

// leftAgo is how many minutes ago a segment's flight left, by the
// operating day of the carrier that flies it: under 0 for a flight that
// has still to leave. It reports false for a segment with no date, and
// for a flight that the schedule of this world does not have.
//
// A segment of a carrier's operating day has the 1 date of that day and
// the UTC time of its flight. A flight that leaves after 00:00 UTC has a
// time that is early on that date, and it leaves hours after that instant.
func (s *Sim) leftAgo(sg pnr.Segment) (int, bool) {
	minute, ok := s.scheduled(sg)
	if !ok || sg.Depart.IsZero() {
		return 0, false
	}
	f := s.depOf[sg.Carrier+strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
	date := s.dateOf(f.Carrier).UTC().Truncate(24 * time.Hour)
	days := int(math.Round(sg.Depart.UTC().Truncate(24*time.Hour).Sub(date).Hours() / 24))
	return s.minuteOf(f.Carrier) - (minute + days*dayMinutes), true
}

// flightHasLeft reports whether a flight of its carrier's day has left,
// by what happened: the loop has flown its departure, or the minute at
// which the plan has it leave is past. The second is for a flight of the
// hours before the world began, which the loop did not fly. A flight
// that is cancelled has not left.
//
// It is the day stream's question until the machine of a flight
// (internal/laws/flight.go) is on main: a flight has left when it is out.
func (s *Sim) flightHasLeft(f world.Flight) bool {
	if !s.planned() {
		dep, _ := s.flightDelays(f, s.dateOf(f.Carrier))
		return s.minuteOf(f.Carrier) >= f.DepMin+dep
	}
	fate := s.fateOf(f)
	if fate.Cancelled {
		return false
	}
	return fate.Left || s.minuteOf(f.Carrier) >= f.DepMin+fate.DepDelay
}

// couponAtEnd reports whether the right of a passenger to the leg of a
// segment is at an end: the leg is flown, or the segment is no place on
// the flight any more, because the passenger has another flight or the
// money back (exchanged, refunded or void). known is false for a segment
// with no date and for a flight that this world's schedule does not
// have: the world cannot say where that coupon is.
//
// A booking of the simulator has 1 segment for each leg, and a coupon of
// a ticket only where the world keeps coupons. So the segment answers:
// a segment that holds a seat on a flight that has not left is a coupon
// that is open, checked in or at the airport.
//
// It is the day stream's question until the machine of a coupon
// (internal/laws/coupon.go) is on main.
func (s *Sim) couponAtEnd(sg pnr.Segment) (end, known bool) {
	if _, ok := s.scheduled(sg); !ok || sg.Depart.IsZero() {
		return false, false
	}
	if !liveSegment(sg.Status) {
		return true, true
	}
	f := s.depOf[sg.Carrier+strings.TrimLeft(sg.FlightNum, "0")+"/"+sg.Board]
	date := s.dateOf(f.Carrier).UTC().Truncate(24 * time.Hour)
	switch on := sg.Depart.UTC().Truncate(24 * time.Hour); {
	case on.After(date):
		return false, true
	case on.Before(date):
		return true, true
	}
	return s.flightHasLeft(f), true
}

// keepByDay is the retention policy of the pass that runs while a day is
// flown: a record goes when each of its coupons is at an end (flown,
// exchanged, refunded or void), and the last leg that was flown left
// more than flownAfter ago. A record with a place on a flight that has
// not left stays, and so does a record with a place on a flight that is
// cancelled: that passenger has no other flight yet and no money back.
// A leg is flown by what happened: the flight has left, with the delay
// that it has. A segment of a flight that this world's schedule does not
// have is taken by its own date and time, and so is a segment that the
// passenger gave up: it stays as long as it did before.
//
// Until 31 December 2026 each segment of a world by the UTC clock was
// taken by the date and the time that the booking has, which is the time
// of the schedule. A flight that was more than 3 hours late lost its
// bookings before it left. When such a flight was then cancelled, the
// book had nobody to give another flight to. A flight that was cancelled
// lost them 3 hours after its time of the schedule in each clock.
//
// A world by the local clock had the delay in this policy from the
// morning of that day, without the cancelled flight. Before that, each
// segment was taken as an instant of the UTC day. A carrier whose date of
// the wire is the UTC date lost the bookings of each flight that leaves
// after 00:00 UTC, hours before the flight: in a live world of 6 carriers
// 715 of the 1,287 flights of United and Air Canada that left after
// 00:00 UTC closed their doors with no name on the list.
func (s *Sim) keepByDay() func(*pnr.PNR) bool {
	byInstant := keepUntilFlown(s.simNow().Add(-flownAfter), s.scheduled)
	return func(p *pnr.PNR) bool {
		if len(p.Segments) == 0 {
			return true
		}
		for _, sg := range p.Segments {
			end, known := s.couponAtEnd(sg)
			if known && !end {
				return true
			}
			if known && liveSegment(sg.Status) {
				// Flown: the record stays for the hours after the departure.
				if ago, _ := s.leftAgo(sg); ago <= int(flownAfter/time.Minute) {
					return true
				}
				continue
			}
			if one := (&pnr.PNR{Segments: []pnr.Segment{sg}}); byInstant(one) {
				return true
			}
		}
		return false
	}
}

// keepUntilFlown is the retention policy: a record stays while any of its
// segments is still to depart, or departed within flownAfter. A record
// with no dated segment stays; nothing about it says it is finished.
func keepUntilFlown(cutoff time.Time, schedule func(pnr.Segment) (int, bool)) func(*pnr.PNR) bool {
	return func(p *pnr.PNR) bool {
		if len(p.Segments) == 0 {
			return true
		}
		var latest time.Time
		for _, sg := range p.Segments {
			d := departureOf(sg, schedule)
			if d.IsZero() {
				return true
			}
			if d.After(latest) {
				latest = d
			}
		}
		return latest.After(cutoff)
	}
}

// retire runs the retention policy over every book on this machine and
// the availability caches, and reports what went.
func (s *Sim) retire(ctx context.Context) (records, beliefs int) {
	keep := s.keepByDay()
	// A book in a database is not in this machine's memory, and it is not
	// read through every few minutes to forget what has flown: the day's
	// partitions go at midnight (purgeTenants).
	for _, t := range s.Tenants {
		if ctx.Err() != nil {
			return
		}
		if p, ok := t.Store.(store.Pruner); ok && s.tenantDB == nil {
			if got, err := p.PruneRecords(ctx, keep); err == nil {
				records += got.Records
			}
		}
		if t.Gateway != nil && t.Gateway.Avail != nil {
			beliefs += t.Gateway.Avail.Purge()
		}
	}
	for _, g := range s.GDSes {
		if p, ok := g.Store.(store.Pruner); ok && s.gdsDB == nil {
			if got, err := p.PruneRecords(ctx, keep); err == nil {
				records += got.Records
			}
		}
		if g.GW != nil && g.GW.Avail != nil {
			beliefs += g.GW.Avail.Purge()
		}
	}
	return records, beliefs
}

// retentionLoop retires on a timer for the life of the world.
func (s *Sim) retentionLoop(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			records, beliefs := s.retire(ctx)
			if records > 0 || beliefs > 0 {
				s.log.Info("retired flown records", "records", records, "beliefs", beliefs)
			}
		}
	}
}
