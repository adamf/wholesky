package host

// The delay codes of a movement message.
//
// A movement message of a departure gives the parts of its delay: a
// code and the minutes of each (the element DL has 2, and EDL the
// others: jetway's pkg/mvt). The codes are IATA's, as the page
// en.wikipedia.org/wiki/IATA_delay_codes has them. IATA's manual (AHM 730
// and 780) was not read.
//
// The world sends these codes, each for 1 part of the delay that the
// plan keeps (dayplan.Flight):
//
//	99  MX  miscellaneous, not elsewhere specified: the minutes that the
//	        day drew with the carrier's cause. The draw names no event.
//	81  AT  ATC restriction en-route or capacity: the minutes that the day
//	        drew for the air system, and a slot that is not for weather and
//	        not at the destination.
//	83  AE  ATC restriction at destination: a slot at the destination.
//	84  AW  ATC restriction due to weather at destination: a slot for
//	        weather.
//	71  WO  weather at the departure station: the minutes that the day
//	        drew for weather.
//	85  AS  mandatory security: the minutes that the day drew for security.
//	96  RO  operations control: the minutes of the carrier's new time.
//	91  RL  passenger or load connection, awaiting passengers from another
//	        flight: the minutes that the desk held the departure.
//	93  RA  aircraft rotation, late arrival of aircraft from another flight
//	        or previous sector.
//	95  RC  crew rotation, awaiting crew from another flight.
//	41  TD  aircraft defects: the wait for the work on a defect.
//	75  WI  de-icing of aircraft.
//	87  AF  airport facilities, parking stands: a remote stand.
//	88  AD  restrictions at airport of destination: the hold for a night
//	        rule.
//	89  AM  restrictions at airport of departure: the tower's hold at the
//	        gate.
//
// A flight of a recorded day sends the codes of its record.

import (
	"fmt"
	"sort"
	"time"

	"github.com/adamf/jetway/pkg/mvt"
	"github.com/adamf/wholesky/internal/world"
)

// The delay codes that the world sends.
const (
	CodeCarrier       = "99"
	CodeAirSystem     = "81"
	CodeSlotAtArrival = "83"
	CodeSlotWeather   = "84"
	CodeWeather       = "71"
	CodeSecurity      = "85"
	CodeNewTime       = "96"
	CodeConnection    = "91"
	CodeLateAircraft  = "93"
	CodeLateCrew      = "95"
	CodeDefect        = "41"
	CodeDeIcing       = "75"
	CodeStand         = "87"
	CodeNightRule     = "88"
	CodeTowerHold     = "89"
)

// DelayCode is 1 part of the delay of a departure: its code and its
// minutes.
type DelayCode struct {
	Code    string
	Minutes int
}

// The causes that a reader of a movement message has for a delay code.
const (
	ReadCarrier      = "carrier"
	ReadWeather      = "weather"
	ReadAirSystem    = "air system"
	ReadLateAircraft = "late aircraft"
	ReadLateCrew     = "late crew"
)

// CauseOfDelayCode is the cause that a reader of a movement message has
// for a delay code. The codes 71 to 77 are the weather's. The codes 81 to
// 89 are the air system's: air traffic control, the airport, security and
// the authorities. 93 is a late aircraft and 94 and 95 a late crew: the
// message does not say what began them, and the reader asks the message of
// the flight that brought the aircraft or the crew. Each other code is the
// carrier's.
func CauseOfDelayCode(code string) string {
	switch {
	case code >= "71" && code <= "77":
		return ReadWeather
	case code >= "81" && code <= "89":
		return ReadAirSystem
	case code == CodeLateAircraft:
		return ReadLateAircraft
	case code == "94" || code == CodeLateCrew:
		return ReadLateCrew
	}
	return ReadCarrier
}

// wireDelays is the parts of a delay as a movement message has them: the
// 2 parts of the most minutes in the element DL, and the others in EDL. A
// part of no minutes is not sent.
func wireDelays(parts []DelayCode) (dl, edl []mvt.Delay) {
	var kept []DelayCode
	for _, p := range parts {
		if p.Minutes > 0 {
			kept = append(kept, p)
		}
	}
	sort.SliceStable(kept, func(i, j int) bool { return kept[i].Minutes > kept[j].Minutes })
	for i, p := range kept {
		d := mvt.Delay{Code: p.Code, Duration: fmt.Sprintf("%02d%02d", p.Minutes/60, p.Minutes%60)}
		if i < 2 {
			dl = append(dl, d)
		} else {
			edl = append(edl, d)
		}
	}
	return dl, edl
}

// MovementDelays is the delay elements of the movement message of a
// departure that leaves delayMin minutes late. A flight of a recorded day
// says why it was late in the record's 5 causes. A flight of a drawn day
// has the parts of its delay from the plan, each with its code. A world
// that gives no parts blames the inbound aircraft, which is the commonest
// reason on any real day.
func (t *Tenant) MovementDelays(f world.Flight, day time.Time, delayMin int) (dl, edl []mvt.Delay) {
	if delayMin <= 0 {
		return nil, nil
	}
	if f.Actual != nil {
		for _, c := range f.Actual.DelayCodes() {
			dl = append(dl, mvt.Delay{Code: c.Code, Duration: fmt.Sprintf("%02d%02d", c.Minutes/60, c.Minutes%60)})
		}
	}
	if len(dl) == 0 && t.delayCodes != nil {
		dl, edl = wireDelays(t.delayCodes(f, day))
	}
	if len(dl) == 0 {
		dl = []mvt.Delay{{Code: CodeLateAircraft, Duration: fmt.Sprintf("%02d%02d", delayMin/60, delayMin%60)}}
	}
	return dl, edl
}
