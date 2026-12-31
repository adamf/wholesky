package world

import "fmt"

// dayMinutes is the minutes of a day.
const dayMinutes = 24 * 60

// CheckClock reports a manifest whose minutes the simulator cannot fly.
//
// A manifest by the UTC clock has each carrier's day at 00:00 UTC: a
// carrier of it has no day start. A manifest by the local clock says so
// ("clock": "local"), each carrier's day begins at its day start, a minute
// of the UTC day, and each flight of a carrier leaves at a minute from
// that day start to 1,440 minutes after it.
//
// A manifest with a day start and no clock is refused: the plan would
// have the bounds of the carriers' days, and the loop of the day would
// turn each day at 00:00 UTC.
func (m *Manifest) CheckClock() error {
	switch m.Clock {
	case "":
		for _, c := range m.Carriers {
			if c.DayStart != 0 {
				return fmt.Errorf("carrier %s has day_start %d and the manifest has no clock: a day that does not begin at 00:00 UTC is of a schedule by the local clock. Compile the world again with `worldc -clock local`, which writes \"clock\": %q, or take day_start out of each carrier",
					c.Designator, c.DayStart, ClockLocal)
			}
		}
		return nil
	case ClockLocal:
	default:
		return fmt.Errorf("the manifest has the clock %q: the simulator knows %q, and no clock for a schedule by the UTC clock", m.Clock, ClockLocal)
	}
	begins := map[string]int{}
	for _, c := range m.Carriers {
		if c.DayStart < 0 || c.DayStart >= dayMinutes {
			return fmt.Errorf("carrier %s has day_start %d: a day start is a minute of the UTC day, from 0 to 1439", c.Designator, c.DayStart)
		}
		begins[c.Designator] = c.DayStart
	}
	for _, f := range m.Flights {
		b, ok := begins[f.Carrier]
		if !ok {
			continue
		}
		if f.DepMin < b || f.DepMin >= b+dayMinutes {
			return fmt.Errorf("flight %s%s from %s leaves at minute %d, and the day of %s is from minute %d to minute %d: in a manifest by the local clock a flight has the minutes of its carrier's operating day",
				f.Carrier, f.Number, f.From, f.DepMin, f.Carrier, b, b+dayMinutes)
		}
	}
	return nil
}

// IntoCarrierDays gives each flight of a manifest by the local clock the
// minutes of the operating day of its carrier: a departure from the
// carrier's day start to 1,440 minutes after it, and the arrival moved
// with it. A flight that goes from 1 carrier to another has the minutes
// of the day of the carrier that it was of: a regional flight that is put
// under the carrier that sells it (FoldRegionals). It returns how many
// flights it moved. A manifest by the UTC clock is left as it is.
func (m *Manifest) IntoCarrierDays() int {
	if m.Clock != ClockLocal {
		return 0
	}
	begins := map[string]int{}
	for _, c := range m.Carriers {
		begins[c.Designator] = c.DayStart
	}
	moved := 0
	for i := range m.Flights {
		f := &m.Flights[i]
		b, ok := begins[f.Carrier]
		if !ok {
			continue
		}
		by := 0
		for f.DepMin+by < b {
			by += dayMinutes
		}
		for f.DepMin+by >= b+dayMinutes {
			by -= dayMinutes
		}
		if by != 0 {
			f.DepMin, f.ArrMin = f.DepMin+by, f.ArrMin+by
			moved++
		}
	}
	return moved
}
