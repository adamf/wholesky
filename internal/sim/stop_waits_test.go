package sim

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
)

// warnLines keeps the lines of a world's log at the level of a warning.
type warnLines struct {
	mu    sync.Mutex
	lines []string
}

func (w *warnLines) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelWarn }
func (w *warnLines) WithAttrs([]slog.Attr) slog.Handler           { return w }
func (w *warnLines) WithGroup(string) slog.Handler                { return w }
func (w *warnLines) Handle(_ context.Context, r slog.Record) error {
	line := r.Message
	r.Attrs(func(a slog.Attr) bool {
		line += " " + a.Key + "=" + a.Value.String()
		return true
	})
	w.mu.Lock()
	w.lines = append(w.lines, line)
	w.mu.Unlock()
	return nil
}

func (w *warnLines) has(words string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, l := range w.lines {
		if strings.Contains(l, words) {
			return true
		}
	}
	return false
}

// Stop ends the day's loop and waits for it. The world is the world of the
// laws, 20 flights. Its loop flies with a context of the test that does
// not end. When Stop returns, 0 loops run and FlyDay has returned. Until 1
// January 2027 that loop flew on in the world that was stopped, for as
// long as the context of its caller lived.
func TestStopEndsTheDaysLoopAndWaitsForIt(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	s := bootLawsOf(t, lawsManifest())
	returned := make(chan struct{})
	go func() {
		s.FlyDay(context.Background())
		close(returned)
	}()
	within(t, "the day's loop does not run", func() bool { return s.loops.Load() == 1 })
	// The loop is past its start: it flies.
	time.Sleep(300 * time.Millisecond)
	began := time.Now()
	s.Stop()
	took := time.Since(began)
	select {
	case <-returned:
	default:
		t.Errorf("Stop returned after %s and the day's loop still flies", took)
	}
	if n := s.loops.Load(); n != 0 {
		t.Errorf("%d loops run when Stop has returned, want 0", n)
	}
	if took >= stopWaitDefault {
		t.Errorf("Stop took %s, the whole of its limit: the loop did not end when the world stopped", took)
	}
}

// Stop waits for a desk that is at work, and for its limit at the most.
// The world is the world of the laws, 20 flights, booted 2 times. A desk
// of the first world is at work for 150 ms more: Stop returns when the
// desk has ended, after 150 ms and before its limit of 2 seconds. A desk of
// the second world does not end, and the limit of that world is 300 ms:
// Stop returns after 300 ms, and the log says that 1 desk did not end.
func TestStopWaitsForADeskAtWorkAndForItsLimitAtTheMost(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world 2 times")
	}
	s := bootLawsOf(t, lawsManifest())
	ends := s.deskAtWork("UA")
	go func() {
		time.Sleep(150 * time.Millisecond)
		ends()
	}()
	began := time.Now()
	s.Stop()
	if took := time.Since(began); took < 150*time.Millisecond || took >= stopWaitDefault {
		t.Errorf("Stop took %s with a desk at work for 150 ms, want 150 ms or more and less than the limit of %s", took, stopWaitDefault)
	}
	if n := s.desksBusy.Load(); n != 0 {
		t.Errorf("%d desks are at work when Stop has returned, want 0", n)
	}

	s = bootLawsOf(t, lawsManifest())
	log := &warnLines{}
	s.log = slog.New(log)
	s.stopWait = 300 * time.Millisecond
	never := s.deskAtWork("UA")
	began = time.Now()
	s.Stop()
	if took := time.Since(began); took < 300*time.Millisecond || took > 30*time.Second {
		t.Errorf("Stop took %s with a desk that does not end and a limit of 300 ms", took)
	}
	if !log.has("the world stops, and work that it started has not ended loops=0 desks=1 waited=300ms") {
		t.Errorf("the log does not say that 1 desk did not end: %q", log.lines)
	}
	// The world is stopped again when the test ends: the desk ends first.
	never()
}

// The wait of Stop is for the day's loop too. A world of no flights has 1
// loop that runs for 150 ms more: the wait ends when the loop has ended,
// after 150 ms and before the limit of 2 seconds. With a loop that does
// not end and a limit of 100 ms the wait takes 100 ms.
func TestTheWaitOfStopIsForTheDaysLoop(t *testing.T) {
	s := &Sim{}
	s.loops.Add(1)
	go func() {
		time.Sleep(150 * time.Millisecond)
		s.loops.Add(-1)
	}()
	began := time.Now()
	s.awaitStopped()
	if took := time.Since(began); took < 150*time.Millisecond || took >= stopWaitDefault {
		t.Errorf("the wait took %s with a loop that ran for 150 ms, want 150 ms or more and less than %s", took, stopWaitDefault)
	}
	s.loops.Add(1)
	s.stopWait = 100 * time.Millisecond
	began = time.Now()
	s.awaitStopped()
	if took := time.Since(began); took < 100*time.Millisecond || took > 30*time.Second {
		t.Errorf("the wait took %s with a loop that does not end and a limit of 100 ms", took)
	}
}
