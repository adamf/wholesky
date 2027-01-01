package sim

import "github.com/adamf/wholesky/internal/world"

// part is a part of the simulator's world with some of its flights. It
// has each fact of the world that says how a flight is read: the clock
// of its minutes and the layouts of its aircraft (world.Manifest.Part).
// Until 31 December 2026 each part was a manifest made field by field,
// with no clock and no layouts: the schedule file of the start pack of
// a carrier of a world with the layouts by carrier had 1 cabin for each
// aircraft whose cabins are not those of its kind.
func (s *Sim) part(flights []world.Flight) *world.Manifest {
	sub := new(world.Manifest)
	if s.Manifest != nil {
		sub = s.Manifest.Part()
	}
	sub.Flights = flights
	return sub
}
