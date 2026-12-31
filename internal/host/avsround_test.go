package host

import (
	"fmt"
	"testing"

	"github.com/adamf/jetway/pkg/transport"
)

// A round of 5 parts. The links are free: the round sends parts 0 to 4.
// In the next round a link fills after 2 parts and stays full for the
// time of the round: that round sends parts 0 and 1 and stops. The round
// after it, with the links free again, begins at part 2 and sends each
// part 1 time: 2, 3, 4, 0, 1.
func TestARoundOfAvailabilityGoesOnWhereItStopped(t *testing.T) {
	var r avsRound
	var got []int
	send := func(part int) { got = append(got, part) }
	free := func() bool { return false }
	never := func() bool { t.Fatal("the round waited with the links free"); return false }

	if n := r.run(5, free, never, send); n != 5 || fmt.Sprint(got) != "[0 1 2 3 4]" {
		t.Fatalf("the first round sent %d parts, %v; want 5, [0 1 2 3 4]", n, got)
	}

	got = nil
	full := func() bool { return len(got) >= 2 }
	looks := 0
	timeOver := func() bool { looks++; return false }
	if n := r.run(5, full, timeOver, send); n != 2 || fmt.Sprint(got) != "[0 1]" || looks != 1 {
		t.Fatalf("the round with a full link sent %d parts, %v, and waited %d times; want 2, [0 1], 1", n, got, looks)
	}

	got = nil
	if n := r.run(5, free, never, send); n != 5 || fmt.Sprint(got) != "[2 3 4 0 1]" {
		t.Errorf("the round after it sent %d parts, %v; want 5, [2 3 4 0 1]", n, got)
	}
}

// A link that is full for 3 looks and then free: the round waits 3 times
// before its first part and then sends each part.
func TestARoundOfAvailabilityWaitsWhileALinkFills(t *testing.T) {
	var r avsRound
	var got []int
	looks := 0
	full := func() bool { return looks < 3 }
	wait := func() bool { looks++; return true }
	if n := r.run(4, full, wait, func(part int) { got = append(got, part) }); n != 4 || fmt.Sprint(got) != "[0 1 2 3]" || looks != 3 {
		t.Errorf("the round sent %d parts, %v, after %d waits; want 4, [0 1 2 3], 3", n, got, looks)
	}
	// A carrier with fewer flights than before has fewer parts: the round
	// begins inside them.
	got = nil
	r.next = 7
	if n := r.run(3, func() bool { return false }, wait, func(part int) { got = append(got, part) }); n != 3 || fmt.Sprint(got) != "[1 2 0]" {
		t.Errorf("a round of 3 parts from part 7 sent %v, want [1 2 0]", got)
	}
}

// A round waits when the fullest queue of the links has a 128th of its
// size or more, and 16 messages at the least: 32 of 4,096, and 16 of 512.
func TestARoundWaitsAtA128thOfAQueue(t *testing.T) {
	was := linkPressure
	defer func() { linkPressure = was }()
	for _, c := range []struct {
		deepest, size int
		want          bool
	}{{31, 4096, false}, {32, 4096, true}, {15, 512, false}, {16, 512, true}, {5, 0, false}, {4000, 4096, true}} {
		linkPressure = func() transport.Pressure { return transport.Pressure{Deepest: c.deepest, Size: c.size} }
		if got := linksFilling(); got != c.want {
			t.Errorf("%d of %d messages wait: the round waits is %v, want %v", c.deepest, c.size, got, c.want)
		}
	}
}
