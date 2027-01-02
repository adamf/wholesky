package sim

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"sync/atomic"
	"time"
)

// The day's loop, and what the world says when it does not turn.
//
// One loop flies the day: every 2 seconds it reads the clock and does
// what came due. Whatever stops that loop stops every flight in the
// world, and the clock goes on without them. Twice a search for lock-ups
// found it stopped: once behind a lock that 2 parts of the world took in
// opposite orders, and once behind 4,000 callers of one carrier's record
// store. Both times each page still answered, and nothing on a page said
// that the day had stopped.
//
// The loop now writes down when it last turned and what it turned to.
// The world's summary says how far behind it is, each page shows it in
// the line under the bar, and the log has it once for each time.

type dayLoop struct {
	// turned is when the loop last finished a turn, in nanoseconds of the
	// wall clock, and 0 before its first. stage is what it began last.
	turned atomic.Int64
	stage  atomic.Value
}

// behindAfter is how long the loop may take over a turn before the world
// says it is behind: 5 turns.
const behindAfter = 10 * time.Second

// loopAt names what the loop begins now.
func (s *Sim) loopAt(stage string) { s.loop.stage.Store(stage) }

// loopTurned is the end of a turn.
func (s *Sim) loopTurned(at time.Time) {
	s.loop.turned.Store(at.UnixNano())
	s.loop.stage.Store("")
}

// Behind is how long ago the day's loop last turned and what it is at,
// when that is longer than a turn may take. The loop turns every 2
// seconds whatever the pace, with the clock stopped or held too: so a
// loop that stands is said to stand whatever the clock does.
func (s *Sim) Behind(now time.Time) (time.Duration, string) {
	last := s.loop.turned.Load()
	if last == 0 {
		return 0, ""
	}
	d := now.Sub(time.Unix(0, last))
	if d < behindAfter {
		return 0, ""
	}
	stage, _ := s.loop.stage.Load().(string)
	if stage == "" {
		stage = "between 2 turns"
	}
	return d, stage
}

// watchLoop writes a line to the log when the day's loop falls behind and
// another when it goes on.
func (s *Sim) watchLoop(ctx context.Context) {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	// since is the turn the loop was at when the log last said it stood:
	// it turns again when that changes, and not when the clock is stopped
	// for a moment.
	var since int64
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			since = s.watchOnce(now, since)
		}
	}
}

// watchOnce is 1 look of the watch at the day's loop. since is the turn
// at which the log last said that the loop stood, and 0 when it did not;
// the answer is the same for the next look.
//
// A loop that stands is said 1 time. With a directory for it
// (Options.StallDir) the world also writes what each goroutine does at
// that moment, and the line of the log names the file. On 1 January 2027
// a flown world of 8 carriers stood for 31 and 33 seconds "between 2
// turns", and a carrier lost its link in the same minute: the log had
// the count of the goroutines, 347 and 1,480, and nothing that said what
// they waited for.
func (s *Sim) watchOnce(now time.Time, since int64) int64 {
	last := s.loop.turned.Load()
	d, stage := s.Behind(now)
	switch {
	case d >= 3*behindAfter && since != last:
		since = last
		args := []any{"for", d.Round(time.Second).String(), "at", stage, "goroutines", runtime.NumGoroutine()}
		if file, err := s.writeStall(now, d, stage); err != nil {
			args = append(args, "stacks_error", err.Error())
		} else if file != "" {
			args = append(args, "stacks", file)
		}
		s.log.Warn("the day's loop has not turned; no flight leaves until it does", args...)
	case since != 0 && since != last:
		since = 0
		s.log.Info("the day's loop turns again")
	}
	return since
}

// writeStall writes what each goroutine of the process does, with what
// it waits for and for how long, to a new file of the world's directory
// for that. It gives the name of the file, and "" for a world with no
// such directory. The form is that of the profile of the goroutines
// (`skyd -pprof`, /debug/pprof/goroutine?debug=2). The file can name the
// arguments of a call, so the directory is the operator's: the world
// makes it for its user only.
func (s *Sim) writeStall(now time.Time, d time.Duration, stage string) (string, error) {
	if s.stallDir == "" {
		return "", nil
	}
	if err := os.MkdirAll(s.stallDir, 0o700); err != nil {
		return "", err
	}
	name := filepath.Join(s.stallDir, "stall-"+now.UTC().Format("20060102T150405.000Z")+".txt")
	f, err := os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(f, "the day's loop has not turned for %s, at %s; %d goroutines\n\n", d.Round(time.Second), stage, runtime.NumGoroutine())
	err = pprof.Lookup("goroutine").WriteTo(f, 2)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return name, err
}
