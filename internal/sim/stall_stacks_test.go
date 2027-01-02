package sim

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// parkedForTheStallTest says that it has begun and waits for the test to
// end: the file of a stall must name it. It is not to be made a part of
// its caller, and the test waits for its word: under the race detector a
// first form of this test took the list before the goroutine had begun,
// and the name was not in the file.
//
//go:noinline
func parkedForTheStallTest(begun chan<- struct{}, done <-chan struct{}) {
	close(begun)
	<-done
}

// A world whose day's loop stands writes what each goroutine does, 1
// time for each time that the loop stands, when it has a directory for
// that. On 1 January 2027 a flown world stood for 31 and 33 seconds and a
// carrier lost its link in the same minute: the log had the count of the
// goroutines and nothing that said what they waited for.
//
// The times by hand. The watch says that the loop stands from 30 seconds
// (3 times behindAfter). The loop turned 40 seconds before the first
// look: 1 file. The second look finds the same turn: no file. The loop
// turns, and the third look says so. The loop then stands 35 seconds:
// the fourth look writes a second file. A loop that stands 29 seconds
// writes none.
func TestAWorldWritesWhatEachGoroutineDoesWhenItsDayStands(t *testing.T) {
	begun, done := make(chan struct{}), make(chan struct{})
	defer close(done)
	go parkedForTheStallTest(begun, done)
	<-begun

	dir := filepath.Join(t.TempDir(), "stalls")
	var log bytes.Buffer
	s := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(&log, nil)), stallDir: dir}
	s.clock.Sync(time.Now(), 6*60, 60)
	files := func() []string {
		t.Helper()
		list, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		var names []string
		for _, e := range list {
			names = append(names, e.Name())
		}
		return names
	}
	now := time.Date(2027, 1, 26, 16, 38, 22, 0, time.UTC)

	// 29 seconds: the world's summary says that the loop is behind, and
	// the watch does not yet say that it stands.
	s.loopTurned(now.Add(-29 * time.Second))
	if since := s.watchOnce(now, 0); since != 0 || len(files()) != 0 || log.Len() != 0 {
		t.Fatalf("after 29 seconds the watch says %d, the directory has %v and the log has %q; want nothing", since, files(), log.String())
	}

	// 40 seconds, at a stage with a name.
	first := now.Add(-40 * time.Second)
	s.loopTurned(first)
	s.loopAt("starting the new day")
	since := s.watchOnce(now, 0)
	got := files()
	if since != first.UnixNano() || len(got) != 1 || got[0] != "stall-20270126T163822.000Z.txt" {
		t.Fatalf("the loop stood 40 seconds: the watch says %d and the directory has %v; want the turn %d and the file stall-20270126T163822.000Z.txt", since, got, first.UnixNano())
	}
	text, err := os.ReadFile(filepath.Join(dir, got[0]))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(text), "the day's loop has not turned for 40s, at starting the new day; ") {
		t.Errorf("the file begins %q; want the time that the loop stood and its stage", strings.SplitN(string(text), "\n", 2)[0])
	}
	for _, want := range []string{"parkedForTheStallTest", "goroutine ", "TestAWorldWritesWhatEachGoroutineDoesWhenItsDayStands"} {
		if !strings.Contains(string(text), want) {
			t.Errorf("the file does not have %q: it is to have each goroutine with what it waits for", want)
		}
	}
	if !strings.Contains(log.String(), "stacks="+filepath.Join(dir, got[0])) || strings.Count(log.String(), "level=WARN") != 1 {
		t.Errorf("the log is %q; want 1 warning that names the file", log.String())
	}
	if info, err := os.Stat(filepath.Join(dir, got[0])); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the file has the mode %v (%v); want 0600: a list of goroutines can name the arguments of a call", info.Mode().Perm(), err)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the directory has the mode %v (%v); want 0700", info.Mode().Perm(), err)
	}

	// The next look, 5 seconds on, finds the same turn.
	if again := s.watchOnce(now.Add(5*time.Second), since); again != since || len(files()) != 1 || strings.Count(log.String(), "level=WARN") != 1 {
		t.Fatalf("a second look at the same turn: the watch says %d, the directory has %v and the log has %d warnings; want the same turn, 1 file and 1 warning", again, files(), strings.Count(log.String(), "level=WARN"))
	}

	// The loop turns.
	s.loopTurned(now.Add(8 * time.Second))
	if since = s.watchOnce(now.Add(10*time.Second), since); since != 0 || !strings.Contains(log.String(), "the day's loop turns again") || len(files()) != 1 {
		t.Fatalf("after a turn the watch says %d, the log is %q and the directory has %v; want 0, the line that the loop turns again, and 1 file", since, log.String(), files())
	}

	// It stands again, for 35 seconds, between 2 turns.
	later := now.Add(43 * time.Second)
	since = s.watchOnce(later, since)
	got = files()
	if since == 0 || len(got) != 2 || got[1] != "stall-20270126T163905.000Z.txt" {
		t.Fatalf("the loop stood again: the watch says %d and the directory has %v; want a second file, stall-20270126T163905.000Z.txt", since, got)
	}
	if text, _ := os.ReadFile(filepath.Join(dir, got[1])); !strings.HasPrefix(string(text), "the day's loop has not turned for 35s, at between 2 turns; ") {
		t.Errorf("the second file begins %q; want 35s between 2 turns", strings.SplitN(string(text), "\n", 2)[0])
	}

	// A world with no directory says that the loop stands and writes no
	// file.
	var plain bytes.Buffer
	p := &Sim{clock: &simClock{}, log: slog.New(slog.NewTextHandler(&plain, nil))}
	p.clock.Sync(time.Now(), 6*60, 60)
	p.loopTurned(first)
	if since := p.watchOnce(now, 0); since != first.UnixNano() || strings.Count(plain.String(), "level=WARN") != 1 || strings.Contains(plain.String(), "stacks") {
		t.Errorf("a world with no directory: the watch says %d and the log is %q; want the warning with no file", since, plain.String())
	}
	if got := files(); len(got) != 2 {
		t.Errorf("a world with no directory wrote a file: %v", got)
	}
}
