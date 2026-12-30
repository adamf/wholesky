package sim

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// eachKindOfBook runs a test 2 times: on a world that keeps its books in
// memory, and on a world that keeps them in a database. The second needs
// WHOLESKY_TEST_DSN: a PostgreSQL database that the test may write and
// empty.
func eachKindOfBook(t *testing.T, fn func(t *testing.T, dsn string)) {
	t.Run("memory", func(t *testing.T) { fn(t, "") })
	t.Run("database", func(t *testing.T) {
		dsn := os.Getenv("WHOLESKY_TEST_DSN")
		if dsn == "" {
			t.Skip("WHOLESKY_TEST_DSN is not set: it names a PostgreSQL database that the test may write and empty")
		}
		fn(t, dsn)
	})
}

// dayBooks is the bookings of the day's flights in 3 places: what the
// fill sold, the seats that the carriers' books hold, and the seats that
// the carriers' inventories count as sold.
type dayBooks struct {
	flights, filled, inBook, inInventory int
	// short is the flights whose book or inventory has not what the fill
	// sold, and first the first of them. unsold is the flights that the
	// fill did not come to: it has no result for them.
	short, unsold int
	first         string
	// otherDays is the live segments on another date of the wire in the
	// carriers' books.
	otherDays int
}

// booksOfTheDay counts the day's bookings flight by flight.
func booksOfTheDay(ctx context.Context, t *testing.T, s *Sim) dayBooks {
	t.Helper()
	wire := strings.ToUpper(s.BookingDate.Format("02Jan"))
	var out dayBooks
	for _, code := range tenantCodes(s) {
		tn := s.Tenants[code]
		for _, f := range s.flying(code) {
			s.rev.mu.RLock()
			res, came := s.rev.window[legName(f.Carrier, f.Number, f.From)]
			s.rev.mu.RUnlock()
			filled := res.Booked
			if !came {
				out.unsold++
			}
			recs, err := tn.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 100000)
			if err != nil {
				t.Fatal(err)
			}
			inBook := 0
			for _, p := range recs {
				for _, sg := range p.Segments {
					if sg.Carrier == f.Carrier && sg.FlightNum == f.Number && sg.Board == f.From && sg.WireDate == wire && sg.Status != "XX" {
						inBook += sg.Seats
					}
				}
			}
			sold, _, _ := (seatWorld{s}).inInventory(f)
			out.flights++
			out.filled, out.inBook, out.inInventory = out.filled+filled, out.inBook+inBook, out.inInventory+sold
			if inBook != filled || sold != filled {
				if out.short++; out.first == "" {
					out.first = fmt.Sprintf("%s%s from %s: the fill sold %d, the book has %d, the inventory %d", f.Carrier, f.Number, f.From, filled, inBook, sold)
				}
			}
		}
		if err := tn.Store.(store.Exporter).ExportPNRs(ctx, func(p *pnr.PNR) error {
			for _, sg := range p.Segments {
				if sg.Type == pnr.SegmentAir && sg.Status != "XX" && sg.WireDate != wire {
					out.otherDays++
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// tenantCodes is the carriers that the world runs, in the order of their
// codes.
func tenantCodes(s *Sim) []string {
	codes := make([]string, 0, len(s.Tenants))
	for c := range s.Tenants {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	return codes
}

// recordsIn is the count of the records in a book.
func recordsIn(ctx context.Context, t *testing.T, st store.Store) int {
	t.Helper()
	n := 0
	if err := st.(store.Exporter).ExportPNRs(ctx, func(*pnr.PNR) error { n++; return nil }); err != nil {
		t.Fatal(err)
	}
	return n
}

// The bookings of a new day are all in the books after midnight, in
// memory and in a database.
//
// A world of 4 carriers writes the bookings of its first day. Each flight
// then has in its carrier's book and in its inventory the seats that the
// fill sold. The first carrier's first flight is cancelled for 1 party,
// and the party is moved to the flight of the day after: the record has
// the old segment as XX and a segment on the next date of the wire, as a
// reaccommodation writes it. A traveller buys a return of that carrier
// through a distribution system: out today, back 14 days later. The
// carrier and the system each have a record, and the carrier's has a
// queue item.
//
// The world goes through a midnight. It flies the same date of the wire
// again, so the 2 records are of days that it does not fly. Each
// carrier's book gives up each record, and the new day's fill writes its
// bookings under the locators of the day before. Then each flight has
// what the fill sold, no book has a segment on another date, the
// inventory of the flight of the day after counts no seat, and the queue
// item has gone with its record. The world logs no error.
//
// Until 30 December 2026 a book in a database gave up the records of the
// flown date only. The fill met the locator of the party that was moved,
// the store refused the batch, and the carrier's fill ended there: the
// fill did not come to the 282 flights of 1 carrier of 4, and they had
// no booking. The log had "filling the day failed" with "store:
// duplicate".
//
// A book in a database is not read through while the day runs: the
// retention of flown records is for books in memory.
func TestTheBookingsOfANewDayAreAllThereAfterMidnight(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	eachKindOfBook(t, func(t *testing.T, dsn string) {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
		defer cancel()
		logged := &errorLines{}
		s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, Warp: 600, TenantDSN: dsn, GDSDSN: dsn, Log: slog.New(logged)})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Stop()
		// The first day's books, as the start of a day writes them. The
		// clock stands at 23:00.
		s.clock.Sync(time.Now(), 23*60, 0)
		s.purgeTenants(ctx, time.Now())
		s.fillDay(ctx)
		s.rebuildInventories(ctx)
		first := booksOfTheDay(ctx, t, s)
		if first.filled == 0 || first.unsold != 0 || first.short != 0 || first.inBook != first.filled || first.inInventory != first.filled {
			t.Fatalf("the first day: the fill sold %d seats on %d flights and did not come to %d, the books have %d and the inventories %d; %d flights are short, the first %s",
				first.filled, first.flights, first.unsold, first.inBook, first.inInventory, first.short, first.first)
		}

		code := tenantCodes(s)[0]
		tn, day := s.Tenants[code], s.BookingDate
		later := day.AddDate(0, 0, 14)
		moved, f := movedToTomorrow(ctx, t, s, tn, code)
		g := s.GDSes[0]
		ours := preDay(1, "RETURN", 1, day, "ota", f)
		back := ours.Segments[0]
		back.Ref, back.Depart, back.WireDate = 2, later, strings.ToUpper(later.Format("02Jan"))
		ours.Segments = append(ours.Segments, back)
		ours.RecordLocator, ours.CreatedAt, ours.UpdatedAt = "LATER1", time.Now().UTC(), time.Now().UTC()
		ours.Locators = []pnr.ExternalLocator{{Owner: g.Designator, Value: "AGENT1"}}
		if err := tn.Store.CreatePNR(ctx, ours, []store.Event{{Type: "created"}}); err != nil {
			t.Fatal(err)
		}
		if err := tn.Store.Enqueue(ctx, &store.QueueItem{Queue: "schedule_change", PNRID: ours.ID, Code: "TK", Reason: "test", PlacedBy: "test"}); err != nil {
			t.Fatal(err)
		}
		theirs := preDay(1, "RETURN", 1, day, "ota", f)
		theirs.Segments = append(theirs.Segments, back)
		theirs.RecordLocator, theirs.CreatedAt, theirs.UpdatedAt = "AGENT1", time.Now().UTC(), time.Now().UTC()
		theirs.Locators = []pnr.ExternalLocator{{Owner: code, Value: "LATER1"}}
		if err := g.Store.CreatePNR(ctx, theirs, []store.Event{{Type: "created"}}); err != nil {
			t.Fatal(err)
		}
		if got := booksOfTheDay(ctx, t, s).otherDays; got != 2 {
			t.Fatalf("before midnight the carriers' books have %d segments on another date, want 2", got)
		}
		if dsn != "" {
			// The system also has a booking of the flight alone, which left
			// more than 3 hours ago, as most of the carriers' bookings did.
			// A book in memory forgets such a record now. A book in a
			// database keeps it until midnight.
			flown := preDay(2, "FLOWN", 1, day, "ota", f)
			flown.RecordLocator = "AGENT2"
			if err := g.Store.CreatePNR(ctx, flown, []store.Event{{Type: "created"}}); err != nil {
				t.Fatal(err)
			}
			if n, _ := s.retire(ctx); n != 0 {
				t.Errorf("the retention of flown records took %d records from books in a database, want 0", n)
			}
		}

		s.clock.Sync(time.Now(), 0, 600)
		if s.wrapDay(ctx) {
			t.Fatal("the world ended at midnight")
		}
		if _, held := s.Held(); !held {
			t.Fatal("the clock was not held when the day turned")
		}
		within(t, "the new day's books were not written", func() bool { _, held := s.Held(); return !held })

		second := booksOfTheDay(ctx, t, s)
		if second.filled == 0 || second.unsold != 0 || second.short != 0 || second.inBook != second.filled || second.inInventory != second.filled {
			t.Errorf("after midnight the fill sold %d seats on %d flights and did not come to %d, the books have %d and the inventories %d; %d flights are short, the first %s",
				second.filled, second.flights, second.unsold, second.inBook, second.inInventory, second.short, second.first)
		}
		t.Logf("the first day: %d seats on %d flights; after midnight: %d seats on %d flights", first.filled, first.flights, second.filled, second.flights)
		if second.otherDays != 0 {
			t.Errorf("after midnight the carriers' books have %d segments on another date of the wire, want 0", second.otherDays)
		}
		if _, err := tn.Store.GetPNR(ctx, "LATER1"); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("after midnight the carrier has the return of the day before: %v", err)
		}
		if rec, err := tn.Store.GetPNR(ctx, moved); err == nil && len(rec.Segments) > 0 && rec.Segments[0].Status == "XX" {
			t.Errorf("after midnight %s is the record of the party that was moved, and not a booking of the new day", moved)
		}
		if n := soldOn(tn, f, day.AddDate(0, 0, 1)); n != 0 {
			t.Errorf("after midnight the inventory counts %d seats on %s%s of the day after, want 0", n, f.Carrier, f.Number)
		}
		if items, err := tn.Store.ListQueue(ctx, store.QueueFilter{Queue: "schedule_change"}); err != nil || len(items) != 0 {
			t.Errorf("after midnight the carrier's queue has %d items of records that have gone, want 0: %v", len(items), err)
		}
		if dsn != "" {
			// A distribution system's book in a database goes whole too.
			if n := recordsIn(ctx, t, g.Store); n != 0 {
				t.Errorf("after midnight the distribution system's book in the database has %d records, want 0", n)
			}
		}
		logged.mu.Lock()
		defer logged.mu.Unlock()
		if len(logged.lines) != 0 {
			t.Errorf("the world logged %d errors, want none:\n%s", len(logged.lines), strings.Join(logged.lines, "\n"))
		}
	})
}

// movedToTomorrow moves 1 party of the carrier's first flight to the same
// flight of the day after, as the reaccommodation of a cancelled flight
// writes it: the old segment is XX, and a new segment has the next date
// of the wire. It gives the record's locator and the flight.
func movedToTomorrow(ctx context.Context, t *testing.T, s *Sim, tn *host.Tenant, code string) (string, world.Flight) {
	t.Helper()
	day := s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	flights := append([]world.Flight(nil), s.flying(code)...)
	sort.Slice(flights, func(i, j int) bool {
		a, b := flights[i], flights[j]
		if a.DepMin != b.DepMin {
			return a.DepMin < b.DepMin
		}
		return a.Number+a.From < b.Number+b.From
	})
	for _, f := range flights {
		recs, err := tn.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, wire, 100000)
		if err != nil {
			t.Fatal(err)
		}
		sort.Slice(recs, func(i, j int) bool { return recs[i].RecordLocator < recs[j].RecordLocator })
		for _, rec := range recs {
			if len(rec.Segments) != 1 {
				continue
			}
			next := rec.Segments[0]
			next.Ref, next.Depart, next.WireDate = 2, day.AddDate(0, 0, 1), strings.ToUpper(day.AddDate(0, 0, 1).Format("02Jan"))
			rec.Segments[0].Status = "XX"
			rec.Segments = append(rec.Segments, next)
			rec.UpdatedAt = time.Now().UTC()
			if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, []store.Event{{Type: "segment_added", Actor: "reaccom"}}); err != nil {
				t.Fatal(err)
			}
			return rec.RecordLocator, f
		}
	}
	t.Fatalf("%s has no booking of 1 flight to move", code)
	return "", world.Flight{}
}
