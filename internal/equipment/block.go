package equipment

import (
	"math"
	"strings"

	"github.com/adamf/wholesky/internal/refdata"
)

// The time of a leg from gate to gate, for a type over a distance. It is 1
// function in 1 place. The law of a leg's least time (L3 of docs/laws.md)
// reads LeastBlock, dispatch reads AirMinutes for the fuel of the route,
// and a schedule's block is ScheduledBlock, which is the least block and
// the allowance of a schedule and is never under the least.
//
// Until 1 January 2027 the world had 3 formulas. The compiler gave each
// type a block at 820 km an hour over the great circle and 30 or 40
// minutes. Dispatch flew the route, 1.05 of the great circle, at the speed
// of the type. The law had the great circle at the speed of the type and
// 16 minutes. An ATR 72 flies 510 km an hour, and its schedule had legs
// that it cannot fly.

// RouteFactor is the length of a route for each kilometre of the great
// circle.
const RouteFactor = 1.05

// GroundMinutes is the least minutes of a leg on the ground at its 2 ends:
// the taxi out and the taxi in of an airport of fewer than 206 departures
// a day (internal/airport, Taxi: EUROCONTROL's standard inputs).
const GroundMinutes = 11 + 5

// speeds is the cruise speed of a type in kilometres an hour.
var speeds = map[string]float64{"AT7": 510, "320": 829, "321": 829, "789": 903, "77W": 892}

// bodySpeed is the cruise speed of a type that has no row, by its body: T
// for a turboprop, R for a regional jet, N for a narrow-body and W for a
// wide-body.
var bodySpeed = map[string]float64{"T": 510, "R": 800, "N": 829, "W": 900}

// SpeedKMH is the cruise speed of a type in kilometres an hour. A type
// that the table of aircraft does not have is taken for the type of the
// table that is nearest by seats.
func SpeedKMH(code string, seats int) float64 {
	if s := speeds[strings.ToUpper(code)]; s > 0 {
		return s
	}
	a, ok := refdata.AircraftType(code)
	if !ok {
		a = NearestBySeats(seats)
	}
	return bodySpeed[a.Body]
}

// NearestBySeats is the type of the table that is nearest by seats.
func NearestBySeats(seats int) refdata.Aircraft {
	var best refdata.Aircraft
	for i, a := range refdata.AircraftTypes() {
		if i == 0 || math.Abs(float64(a.Seats-seats)) < math.Abs(float64(best.Seats-seats)) {
			best = a
		}
	}
	return best
}

// AirMinutes is the minutes in the air of a type over km kilometres of
// great circle, in still air: the route at the speed of the type. The
// world has no wind. It is 0 for a type with no speed.
func AirMinutes(code string, seats, km int) float64 {
	return AirMinutesAt(SpeedKMH(code, seats), km)
}

// AirMinutesAt is AirMinutes for a speed in kilometres an hour. Dispatch
// has the speed of a type in its figures, and reads this.
func AirMinutesAt(speed float64, km int) float64 {
	if speed <= 0 || km <= 0 {
		return 0
	}
	return float64(km) * RouteFactor / speed * 60
}

// LeastBlock is the least minutes of a leg from gate to gate: the minutes
// in the air, as whole minutes and no less, and the least minutes on the
// ground at the 2 ends. It has no allowance. It is 0 when the type or the
// distance is not known.
func LeastBlock(code string, seats, km int) int {
	air := AirMinutes(code, seats, km)
	if air <= 0 {
		return 0
	}
	return int(math.Ceil(air)) + GroundMinutes
}

// Allowance is the minutes that a schedule adds to the least block of a
// leg: 14 minutes for a leg of less than 800 km and 24 for a longer one.
// They are the climb and the descent, which the cruise speed does not
// have, and the reference waits that a leg can make up on a good day. The
// figures are the model's: with the 16 minutes on the ground they are the
// 30 and the 40 minutes that the compiler had from its first day, and no
// page was read for them. en.wikipedia.org/wiki/Schedule_padding says that
// airlines schedule about 110 per cent of the expected flight time: that
// rule is not built.
func Allowance(km int) int {
	if km < 800 {
		return 14
	}
	return 24
}

// BlockSource gives the block that carriers schedule for a type over a
// distance, in minutes from gate to gate, and says no when it has no
// figure for them. A table of the record is such a source: the ramp
// minutes of the flown flights of a type, over the distance.
type BlockSource func(code string, seats, km int) (minutes int, ok bool)

// ScheduledBlock is the block of a schedule for a type over a distance,
// with the allowance of the model: the least block and Allowance. It is
// never under the least block.
func ScheduledBlock(code string, seats, km int) int {
	return ScheduledBlockBy(code, seats, km, nil)
}

// ScheduledBlockBy is the block of a schedule for a type over a distance,
// with the figure of a source where the source has one. The figure of a
// source that is under the least block is not taken: the block is then
// the least block, and no allowance is put on a figure of the record.
// With no source, or no figure, the block is the least block and the
// allowance of the model. It is never under the least block, and 0 when
// the type or the distance is not known.
func ScheduledBlockBy(code string, seats, km int, from BlockSource) int {
	least := LeastBlock(code, seats, km)
	if least == 0 {
		return 0
	}
	if from != nil {
		if minutes, ok := from(code, seats, km); ok {
			return max(minutes, least)
		}
	}
	return least + Allowance(km)
}
