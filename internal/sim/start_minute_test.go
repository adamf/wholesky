package sim

import (
	"context"
	"io"
	"log/slog"
	"math"
	"strings"
	"testing"
	"time"
)

// A world starts at the minute that it names, and its clock goes on.
//
// At warp 240 the wall clock gives a world the minute (seconds / 60 x 240)
// of its day: another minute each quarter of a second, and the same one
// each 6 minutes. The world of this test names the minute 12 hours from
// that one. It starts there, and 2 seconds later it is 8 minutes on: 2
// seconds of warp 240. A world that names no minute has the minute of the
// wall clock, as before.
//
// A day has the minutes 0 to 1,439: the boot refuses 1,440 and -1.
func TestAWorldStartsAtTheMinuteThatItNames(t *testing.T) {
	const warp = 240
	wall := func(at time.Time) float64 { return math.Mod(float64(at.Unix())/60*warp, dayMinutes) }
	// The minutes from a to b on the clock of a day, forwards.
	on := func(a, b float64) float64 { return math.Mod(b-a+dayMinutes, dayMinutes) }

	named := math.Mod(wall(time.Now())+12*60, dayMinutes)
	before := time.Now()
	s := bootWorld(t, Options{Warp: warp, StartMinute: &named})
	read := time.Now()
	// The clock was set between the 2 instants, at the minute named.
	most := read.Sub(before).Minutes()*warp + 1
	if got := on(named, s.utcPos(read)); got > most {
		t.Fatalf("the world that names minute %.0f is %.1f minutes after it, %.1f s after its boot began; want %.1f at most", named, got, read.Sub(before).Seconds(), most)
	}
	if got := on(s.utcPos(read), s.utcPos(read.Add(2*time.Second))); math.Abs(got-8) > 0.01 {
		t.Errorf("2 seconds on, the clock is %.2f minutes on; want 8, which is 2 seconds at warp 240", got)
	}

	plain := bootWorld(t, Options{Warp: warp})
	at := time.Now()
	// The anchor of the wall clock has whole seconds, and 1 second is 4
	// minutes at this warp: the clock is within 4 minutes of the minute
	// of the wall clock, before it or after it.
	if got := math.Abs(math.Mod(plain.utcPos(at)-wall(at)+1.5*dayMinutes, dayMinutes) - dayMinutes/2); got > 4.01 {
		t.Errorf("a world that names no minute is %.1f minutes from the minute of the wall clock, want 4 at most", got)
	}

	for _, bad := range []float64{dayMinutes, -1} {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		minute := bad
		w, err := Boot(ctx, smallWorld(t), Options{Warp: warp, StartMinute: &minute, AllowPrivatePeers: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err == nil {
			w.Stop()
			t.Errorf("a world booted at minute %v", bad)
		} else if !strings.Contains(err.Error(), "a day has the minutes 0 to 1,439") {
			t.Errorf("the refusal of minute %v: %v", bad, err)
		}
		cancel()
	}
}
