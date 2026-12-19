package sim

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

// The clock stops while the day's books are written and takes up its pace
// again when they are in. With the clock running, 10 minutes of writing
// at 30 times real time was 5 hours of the day in which nothing left.
func TestTheClockWaitsForTheBooks(t *testing.T) {
	s := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	start := time.Now().Add(-time.Minute)
	s.clock.Sync(start, 6*60, 30) // 06:00 a minute ago, at 30 times real time
	if got := s.clock.Pos(start.Add(time.Minute)); got < 6*60+29 || got > 6*60+31 {
		t.Fatalf("the clock before the hold: %.1f, want 06:30", got)
	}
	release := s.holdClock("writing the day's bookings", 3)
	at := s.clock.Pos(time.Now())
	if h, held := s.Held(); !held || h.Resume != 30 || h.Carriers != 3 || h.Why == "" {
		t.Fatalf("the hold: %+v %v", h, held)
	}
	// Held, an hour of real time moves the day nowhere.
	if got := s.clock.Pos(time.Now().Add(time.Hour)); got != at {
		t.Errorf("the held clock moved from %.2f to %.2f", at, got)
	}
	// The fill reports what it has written.
	s.wrote(100)
	s.wrote(50)
	s.filled("AA")
	s.wrote(25)
	if h, _ := s.Held(); h.Done != 1 || h.Passengers != 175 {
		t.Errorf("progress after AA and part of DL: %d carriers done, %d passengers", h.Done, h.Passengers)
	}
	// A second hold while one is in force is not another hold, and its
	// release lets nothing go.
	s.holdClock("again", 1)()
	if _, held := s.Held(); !held {
		t.Fatal("a second hold's release ended the first")
	}
	// A pace set during the hold is the pace afterwards.
	if err := s.SetWarp(60); err != nil {
		t.Fatal(err)
	}
	if got := s.clock.Warp(); got != 0 {
		t.Errorf("the clock ran at %d during the hold", got)
	}
	release()
	if _, held := s.Held(); held {
		t.Error("the hold outlived its release")
	}
	if got := s.clock.Warp(); got != 60 {
		t.Errorf("the pace after the hold: %d, want the 60 set during it", got)
	}
	now := time.Now()
	if got := s.clock.Pos(now.Add(time.Minute)) - s.clock.Pos(now); got < 59 || got > 61 {
		t.Errorf("a minute after the hold moved the day %.1f minutes, want 60", got)
	}
	release() // twice is once
	if got := s.clock.Warp(); got != 60 {
		t.Errorf("a second release changed the pace to %d", got)
	}
}

// A clock that someone stopped is not held, and stays stopped. A machine
// that follows a core's clock leaves its clock to the core.
func TestAHoldLeavesAStoppedClockAndAFollowersAlone(t *testing.T) {
	s := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	s.clock.Sync(time.Now(), 600, 0)
	s.holdClock("writing", 1)()
	if _, held := s.Held(); held || s.clock.Warp() != 0 {
		t.Errorf("a stopped clock: held %v, pace %d", held, s.clock.Warp())
	}
	f := &Sim{clock: &simClock{}, coreURL: "http://core", log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	f.clock.Sync(time.Now(), 600, 30)
	release := f.holdClock("writing", 1)
	if _, held := f.Held(); held || f.clock.Warp() != 30 {
		t.Errorf("a follower's clock: held %v, pace %d", held, f.clock.Warp())
	}
	release()
	// Someone who sets the clock running during a hold keeps that pace.
	s.clock.Sync(time.Now(), 600, 30)
	release = s.holdClock("writing", 1)
	s.clock.Sync(time.Now(), 700, 12)
	release()
	if got := s.clock.Warp(); got != 12 {
		t.Errorf("the pace after a hold that was overridden: %d, want 12", got)
	}
}

// A filled world's first day flies from where the clock stood at the
// start: the books are written with the clock stopped.
func TestAFilledWorldFliesItsFirstDayFromTheStart(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, Warp: 600, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 5*60, 600) // 05:00, at 10 hours a minute
	go s.FlyDay(ctx)
	// While the books are written the clock is held near 05:00, and it
	// stays held until the day's loop is about to turn: the ledger, the
	// settlement and the billing come between. On a slow machine under
	// the race detector that is more than 20 seconds. The day's own
	// midnight, which holds the clock too, is 114 seconds of running
	// clock away.
	var sawHold bool
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		if _, held := s.Held(); held {
			if pos := s.clock.Pos(time.Now()); pos < 5*60 || pos > 5*60+15 {
				t.Fatalf("the clock stood at %.0f during the hold; the day began at 300", pos)
			}
			sawHold = true
		} else if sawHold {
			break
		}
		time.Sleep(2 * time.Millisecond)
	}
	if !sawHold {
		t.Fatal("the clock was never held while the first day's books were written")
	}
	if _, held := s.Held(); held {
		t.Fatal("the hold did not end when the books were in")
	}
	if got := s.clock.Warp(); got != 600 {
		t.Errorf("the pace after the books were written: %d, want 600", got)
	}
	// The clock is let go when the day's loop is about to turn. It used
	// to be let go when the books were in, with the ledger, the settlement
	// and the billing still to do before the loop's first turn. On a world
	// of 35,000 flights under load they took 10 minutes: the clock went
	// through 2 midnights and no flight left.
	if s.loop.turned.Load() == 0 {
		t.Error("the clock runs and the day's loop has not begun: the day goes by with no flights until it does")
	}
}

// At midnight the new day's books are written with the clock stopped, so
// the first flights of the day do not close on part of their name lists.
func TestTheClockWaitsAtMidnightForTheNewDaysBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, Warp: 600, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.clock.Sync(time.Now(), 0, 600)
	if s.wrapDay(ctx) {
		t.Fatal("the world ended at midnight")
	}
	if _, held := s.Held(); !held {
		t.Fatal("the clock was not held when the day turned")
	}
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		if _, held := s.Held(); !held {
			break
		}
		if pos := s.clock.Pos(time.Now()); pos > 15 {
			t.Fatalf("the clock reached %.0f while the new day's books were written", pos)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if _, held := s.Held(); held {
		t.Fatal("the hold never ended")
	}
	if got := s.clock.Warp(); got != 600 {
		t.Errorf("the pace after midnight's books: %d, want 600", got)
	}
	// The books are in: the carriers' flights hold bookings.
	booked := 0
	for code := range s.Tenants {
		for _, f := range (seatWorld{s}).Flights(code) {
			booked += f.Booked
		}
	}
	if booked == 0 {
		t.Error("the hold ended with no booking written")
	}
}

// A filled carrier keeps the bookings of all its flights, whatever bound
// the world was started with. The bound on a carrier's records used to be
// the one given for every node, 20,000 unless set: a large carrier's fill
// wrote more than that, and the store dropped the earliest flights'
// bookings as the latest were written.
func TestAFilledCarrierKeepsItsFirstFlightsBookings(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, MaxRecords: 40, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	empty, flights := 0, 0
	var first string
	for code := range s.Tenants {
		for _, f := range (seatWorld{s}).Flights(code) {
			recs, err := s.Tenants[code].Store.FindPNRsByFlight(ctx, f.Flight, s.BookingDate.Format("02Jan"), 10)
			if err != nil {
				t.Fatal(err)
			}
			flights++
			if len(recs) == 0 {
				empty++
				if first == "" {
					first = f.Flight + " " + f.From + " " + f.STD
				}
			}
		}
	}
	if flights == 0 {
		t.Fatal("the world has no flights")
	}
	// A flight or 2 may sell nothing. Most of the day sold nothing when
	// the bound stood at 40.
	if empty*10 > flights {
		t.Errorf("%d of %d flights hold no booking after the fill, the first %s", empty, flights, first)
	}
}
