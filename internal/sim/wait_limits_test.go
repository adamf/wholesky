package sim

import (
	"context"
	"testing"
	"time"
)

// The limits of the waits of the tests of this package, by the wall clock.
//
// A test waits for things that another goroutine, another node or a
// database brings about. Such a thing takes milliseconds when the test
// runs alone. In a run of the package on a machine with other work it
// took 40 times as long: on 31 December 2026 a test of 19 seconds took
// 788, and a sell that crosses a trunk in 1.2 seconds did not cross it
// in 60. A limit of seconds then fails a test of a world that works.
//
// A wait is for a condition of the world, and it ends when the condition
// holds: a long limit costs a test that passes no time. A world that does
// not bring the thing about fails its test at the limit, as before.
// worldWait is the limit of 1 wait for the world.
const worldWait = 5 * time.Minute

// testContext is the context of a test: of its world and of each call
// that it makes. Its limit is the limit of the run, which the person or
// the CI that runs the tests chose (go test -timeout): it ends 30 seconds
// before the run does. A run with no limit gives a context with none.
//
// A test that stalls thus shows at the end of the run, and not after some
// minutes of its own: it fails with its own words 30 seconds before the
// run ends, and a test that waits on no context ends with the run and its
// dump of each goroutine. Give a run the limit that a stall may cost: a
// run of 120 minutes waits 2 hours for a test that stalls.
//
// Before, each test gave its context 2 to 4 minutes by the wall clock. The
// work of a test is the same on a machine with other work, and it takes
// longer: a test of 19 seconds took 788, its context ended in the middle
// of a fill, and it failed with words about the fill.
func testContext(t testing.TB) (context.Context, context.CancelFunc) {
	if d, ok := t.(interface{ Deadline() (time.Time, bool) }); ok {
		if at, limited := d.Deadline(); limited {
			return context.WithDeadline(context.Background(), at.Add(-30*time.Second))
		}
	}
	return context.WithCancel(context.Background())
}

// until waits until a condition of the world holds, for worldWait at the
// most, and it says nothing: the check that follows it has the words of
// the failure. It is in the place of a pause of 300 ms before the check of
// a figure that another goroutine counts. On a machine with other work
// the figure came after the pause, and on a machine with none the pause
// was time that the test did not need.
func until(cond func() bool) {
	for end := time.Now().Add(worldWait); !cond() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
}
