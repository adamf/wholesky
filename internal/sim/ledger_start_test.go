package sim

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/revenue"
)

// ledgerCounts keeps the count of the books of each "ledger rebuilt" line
// that a world logs.
type ledgerCounts struct {
	mu    sync.Mutex
	books []int64
}

func (l *ledgerCounts) Enabled(context.Context, slog.Level) bool { return true }
func (l *ledgerCounts) WithAttrs([]slog.Attr) slog.Handler       { return l }
func (l *ledgerCounts) WithGroup(string) slog.Handler            { return l }
func (l *ledgerCounts) Handle(_ context.Context, r slog.Record) error {
	if r.Message != "ledger rebuilt" {
		return nil
	}
	r.Attrs(func(a slog.Attr) bool {
		if a.Key == "books" {
			l.mu.Lock()
			l.books = append(l.books, a.Value.Int64())
			l.mu.Unlock()
		}
		return true
	})
	return nil
}

func (l *ledgerCounts) read() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]int64(nil), l.books...)
}

// The start of a world by the local clock counts each carrier's book 1
// time: the fill counts it as it writes it, and the ledger that is rebuilt
// after the fills reads the book of the distribution system only. The
// world has 2 carriers, 16 flights, and 1 distribution system: the start
// reads 1 book, where it read 3. A recount of each book then gives the
// same ledger: the same total, the same account of each carrier, and the
// same money on each of the 16 flights.
func TestTheStartOfAWorldByTheLocalClockCountsEachBookOnce(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	log := &ledgerCounts{}
	m := localWorld(localCarrier{"AA", 0, "Etc/UTC"}, localCarrier{"BB", 540, "Etc/GMT+9"})
	s, err := Boot(ctx, m, Options{GDSCount: 1, Still: true, Fill: 0.8, FillSeed: 3, Log: slog.New(log)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if !s.localClock() || len(s.Tenants) != 2 || len(s.GDSes) != 1 || len(m.Flights) != 16 {
		t.Fatalf("the world: local clock %v, %d carriers, %d systems, %d flights; want a local clock, 2, 1 and 16", s.localClock(), len(s.Tenants), len(s.GDSes), len(m.Flights))
	}
	// The books and the ledger of the start, as FlyDay makes them.
	s.purgeTenants(ctx, time.Now())
	s.fillAtStart(ctx)
	s.rebuildInventories(ctx)
	s.rebuildLedger(ctx)
	if got := log.read(); len(got) != 1 || got[0] != 1 {
		t.Errorf("the start rebuilt the ledger from %v books, want 1 time from 1 book: the book of the distribution system", got)
	}
	type ledger struct {
		total    int64
		accounts map[string]revenue.Account
		flights  map[string]int64
	}
	read := func() ledger {
		l := ledger{total: s.Ledger.Total(), accounts: map[string]revenue.Account{}, flights: map[string]int64{}}
		for code := range s.Tenants {
			l.accounts[code] = s.Ledger.AccountOf(code)
		}
		for _, f := range m.Flights {
			k := revenue.Key(f.Carrier, f.Number, f.From)
			l.flights[k] = s.Ledger.Sum([]string{k})
		}
		return l
	}
	start := read()
	if start.total <= 0 || start.accounts["AA"].Tickets == 0 || start.accounts["BB"].Tickets == 0 {
		t.Fatalf("the ledger of the start has %d cents, %d tickets of AA and %d of BB: the fill sold nothing", start.total, start.accounts["AA"].Tickets, start.accounts["BB"].Tickets)
	}
	with := 0
	for _, cents := range start.flights {
		if cents > 0 {
			with++
		}
	}
	if with != 16 {
		t.Errorf("%d of 16 flights have money in the ledger of the start", with)
	}
	// The ledger again from each book, as the start made it until 1
	// January 2027. No record holds a booking that was cancelled before
	// the day, so the recount has not the fares that the carriers kept of
	// such bookings (Ledger.Keep): the fill tells the ledger of them. The
	// start of a world by the local clock lost that money of its first day,
	// and each later day had it. The 2 ledgers are the same in each other
	// figure.
	s.ledgerFilled.Store(false)
	s.rebuildLedger(ctx)
	if got := log.read(); len(got) != 2 || got[1] != 3 {
		t.Fatalf("the recount of each book read %v books, want 3 in its line: 2 carriers and 1 system", got)
	}
	books := read()
	kept := start.accounts["AA"].Forfeited + start.accounts["BB"].Forfeited
	if kept <= 0 {
		t.Fatalf("the carriers kept %d cents of bookings cancelled before the day: the test holds nothing", kept)
	}
	if got := start.total - books.total; got != kept {
		t.Errorf("the ledger of the start has %d cents more than the ledger of the books, want the %d that the carriers kept", got, kept)
	}
	var onFlights int64
	for k, cents := range start.flights {
		if cents < books.flights[k] {
			t.Errorf("%s has %d cents at the start and %d in the books", k, cents, books.flights[k])
		}
		onFlights += cents - books.flights[k]
	}
	if onFlights != kept {
		t.Errorf("the flights of the start have %d cents more than those of the books, want the %d that the carriers kept", onFlights, kept)
	}
	for code, a := range start.accounts {
		b := books.accounts[code]
		if b.Forfeited != 0 {
			t.Errorf("the recount of the books gave %s %d cents of kept fares: no record holds them", code, b.Forfeited)
		}
		a.Forfeited = 0
		if !reflect.DeepEqual(a, b) {
			t.Errorf("the account of %s at the start is not its account from the books, the kept fares apart:\n start %+v\n books %+v", code, a, b)
		}
	}
}
