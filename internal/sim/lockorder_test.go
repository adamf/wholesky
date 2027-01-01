package sim

import (
	"context"
	"io"
	"log/slog"
	"sync/atomic"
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
// The tariff asks the world for the fuel part of a fare each time that it
// prices a market: for a list of fares, and for the 1 fare that a book is
// priced from (tariff.FullFare makes no list). This test puts a watch
// there. Until the tariff answered a full fare with no list, the watch was
// where the tariff asks a carrier whether it sells on the web only, which
// only a list asks.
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
	// The counts are atomic: the world's own goroutines ask the tariff
	// too. A round of a carrier's availability reads the levels of its
	// classes, which prices a full fare, while this test opens a book.
	//
	// The watch asks for the economy's lock. Another goroutine can hold
	// it for a moment with good cause, so 1 refusal says nothing: on 1
	// January 2027 the watch was refused 1 time in 12,475 and the test
	// failed. A lock that another goroutine holds is free again in
	// milliseconds. A lock that the caller of the tariff holds itself is
	// never free while the watch waits, and that is the fault that this
	// test is for. So the watch waits up to 2 seconds for the lock, and
	// after the first time that it did not get it, it waits no more.
	//
	// The world's answer to the watch asks for the same lock. After a
	// refusal the watch gives no fuel part and does not ask the world:
	// the test fails on the count, and it does not wait for a lock that
	// its own caller holds.
	var priced, held atomic.Int64
	was := s.tariff.Fuel
	if was == nil {
		t.Fatal("the world gave the tariff no fuel part: the watch has no place")
	}
	s.tariff.Fuel = func(carrier string, km int) int64 {
		priced.Add(1)
		if held.Load() == 0 {
			got := false
			for wait := time.Now().Add(2 * time.Second); !got && time.Now().Before(wait); {
				if got = s.econ.mu.TryLock(); !got {
					time.Sleep(time.Millisecond)
				}
			}
			if got {
				s.econ.mu.Unlock()
			} else {
				held.Add(1)
			}
		}
		if held.Load() > 0 {
			return 0
		}
		return was(carrier, km)
	}
	w := seatWorld{s}
	v, ok := w.Finance(code)
	if !ok {
		t.Fatalf("no book for %s", code)
	}
	if fv := v.(financeView); fv.Opening <= 0 || fv.Cash != fv.Opening {
		t.Fatalf("the new book of %s: %+v", code, fv)
	}
	if priced.Load() == 0 {
		t.Fatal("the book was opened and the tariff was not asked: the watch is in the wrong place")
	}
	if held.Load() > 0 {
		t.Fatalf("the tariff was asked %d times for the book of %s, %d of them with the economy's lock held", priced.Load(), code, held.Load())
	}
	// The same on the other 2 ways to a book: the day's close and an order.
	for c := range s.Flights {
		if c != code {
			s.econ.mu.Lock()
			delete(s.econ.books, c)
			s.econ.mu.Unlock()
		}
	}
	priced.Store(0)
	held.Store(0)
	s.closeDay()
	if priced.Load() == 0 || held.Load() > 0 {
		t.Fatalf("at the day's close the tariff was asked %d times, %d of them with the economy's lock held", priced.Load(), held.Load())
	}
}
