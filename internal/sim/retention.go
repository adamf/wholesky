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

// keepByDay is the retention policy of a world by the local clock: a
// record stays while a segment of it has still to leave, or left within
// flownAfter, by the operating day of the segment's carrier. A segment
// of a flight that this world's schedule does not have is taken by its
// own date and time, as in a world by the UTC clock.
//
// Until 31 December 2026 each segment was taken by its date and time as
// an instant of the UTC day. A carrier whose date of the wire is the UTC
// date lost the bookings of each flight that leaves after 00:00 UTC, hours
// before the flight: in a live world of 6 carriers 715 of the 1,287
// flights of United and Air Canada that left after 00:00 UTC closed
// their doors with no name on the list.
func (s *Sim) keepByDay() func(*pnr.PNR) bool {
	byInstant := keepUntilFlown(s.simNow().Add(-flownAfter), s.scheduled)
	return func(p *pnr.PNR) bool {
		if len(p.Segments) == 0 {
			return true
		}
		for _, sg := range p.Segments {
			ago, ok := s.leftAgo(sg)
			if !ok {
				if one := (&pnr.PNR{Segments: []pnr.Segment{sg}}); byInstant(one) {
					return true
				}
				continue
			}
			if ago <= int(flownAfter/time.Minute) {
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
	cutoff := s.simNow().Add(-flownAfter)
	keep := keepUntilFlown(cutoff, s.scheduled)
	if s.localClock() {
		keep = s.keepByDay()
	}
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
