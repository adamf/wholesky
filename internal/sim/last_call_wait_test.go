package sim

import (
	"context"
	"testing"
	"time"
)

// The day of a carrier waits for the desks of that carrier and for no
// other desk. A desk of BB is at work for the whole test. The wait for AA
// ends at once, and the wait for BB, and the wait for each carrier, run to
// their limit of 200 ms. Then a desk of AA is at work for 100 ms: the wait
// for AA ends when that desk ends, after 100 ms and before the limit of 5
// seconds.
func TestADayWaitsForTheDesksOfItsOwnCarrier(t *testing.T) {
	s := &Sim{}
	other := s.deskAtWork("BB")
	defer other()
	took := func(only map[string]bool, limit time.Duration) time.Duration {
		start := time.Now()
		s.awaitDesks(only, limit)
		return time.Since(start)
	}
	if d := took(map[string]bool{"AA": true}, 5*time.Second); d > 2*time.Second {
		t.Errorf("the day of AA waited %s for a desk of BB", d)
	}
	if d := took(map[string]bool{"BB": true}, 200*time.Millisecond); d < 200*time.Millisecond {
		t.Errorf("the day of BB waited %s, and a desk of BB was at work: want the limit of 200 ms", d)
	}
	if d := took(map[string]bool{"AA": true, "BB": true}, 200*time.Millisecond); d < 200*time.Millisecond {
		t.Errorf("the day of AA and BB waited %s, and a desk of BB was at work: want the limit of 200 ms", d)
	}
	if d := took(nil, 200*time.Millisecond); d < 200*time.Millisecond {
		t.Errorf("the day of each carrier waited %s, and a desk was at work: want the limit of 200 ms", d)
	}

	own := s.deskAtWork("AA")
	if got := s.desksBusy.Load(); got != 2 {
		t.Errorf("the world counts %d desks at work, want the 2", got)
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		own()
	}()
	if d := took(map[string]bool{"AA": true}, 5*time.Second); d < 100*time.Millisecond || d > 3*time.Second {
		t.Errorf("the day of AA waited %s for its own desk, which was at work for 100 ms", d)
	}
	if got, of := s.desksBusy.Load(), s.desksOf("AA").Load(); got != 1 || of != 0 {
		t.Errorf("after the desk of AA ended the world counts %d desks and AA %d, want 1 and 0", got, of)
	}
}

// The last call of a turn waits for the desks of the carriers that turn.
// The world is the world of the laws: 20 flights of UA. A desk of another
// carrier is at work for the whole test. The last call for UA does not
// wait for it. The last call for each carrier waits the 3 seconds of its
// limit, as before.
func TestTheLastCallOfATurnDoesNotWaitForAnotherCarrier(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	s := bootLawsOf(t, lawsManifest())
	ctx := context.Background()
	other := s.deskAtWork("ZZ")
	defer other()
	start := time.Now()
	s.lastCallOf(ctx, s.BookingDate, map[string]bool{"UA": true})
	if d := time.Since(start); d > lastCallWait/2 {
		t.Errorf("the last call for UA took %s while a desk of ZZ was at work: it waited for a desk of another carrier", d)
	}
	start = time.Now()
	s.lastCall(ctx, s.BookingDate)
	if d := time.Since(start); d < lastCallWait {
		t.Errorf("the last call for each carrier took %s while a desk was at work, want the limit of %s", d, lastCallWait)
	}
}
