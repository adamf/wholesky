package sim

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// A carrier's book is opened the first time it is asked for, and its
// opening cash is priced from the tariff. The tariff has its own lock and
// asks the world for a surcharge, and the world's answer takes the
// economy's lock. So the book must be priced with the economy's lock
// free: priced under it, a book that opened while a ticket was priced
// stopped both, and every scorecard and sale after them.
//
// The tariff asks each carrier whether it sells on the web only while it
// builds a fare ladder. This test puts a watch there.
func TestABookIsPricedWithTheEconomysLockFree(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if s.econ == nil {
		t.Fatal("the world has no economy")
	}
	var code string
	for c, fl := range s.Flights {
		if len(fl) > 0 && (code == "" || c < code) {
			code = c
		}
	}
	priced, held := 0, 0
	was := s.tariff.WebOnly
	s.tariff.WebOnly = func(carrier string) bool {
		priced++
		if !s.econ.mu.TryLock() {
			held++
		} else {
			s.econ.mu.Unlock()
		}
		return was != nil && was(carrier)
	}
	w := seatWorld{s}
	v, ok := w.Finance(code)
	if !ok {
		t.Fatalf("no book for %s", code)
	}
	if fv := v.(financeView); fv.Opening <= 0 || fv.Cash != fv.Opening {
		t.Fatalf("the new book of %s: %+v", code, fv)
	}
	if priced == 0 {
		t.Fatal("the book was opened and the tariff was not asked: the watch is in the wrong place")
	}
	if held > 0 {
		t.Fatalf("the tariff was asked %d times for the book of %s, %d of them with the economy's lock held", priced, code, held)
	}
	// The same on the other 2 ways to a book: the day's close and an order.
	for c := range s.Flights {
		if c != code {
			s.econ.mu.Lock()
			delete(s.econ.books, c)
			s.econ.mu.Unlock()
		}
	}
	priced, held = 0, 0
	s.closeDay()
	if priced == 0 || held > 0 {
		t.Fatalf("at the day's close the tariff was asked %d times, %d of them with the economy's lock held", priced, held)
	}
}
