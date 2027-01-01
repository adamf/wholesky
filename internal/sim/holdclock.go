package sim

import "time"

// HoldClock puts the clock of the world at a minute of the day, and the
// clock stays at that minute: the day does not go on. A world that is
// booted has the minute of the wall clock, so a test of another package
// that reads "a flight that leaves after noon" passed in the morning and
// failed in the evening. Such a test holds the clock at its own minute.
// A test of this package sets the clock in the same way.
func (s *Sim) HoldClock(minute float64) { s.clock.Sync(time.Now(), minute, 0) }
