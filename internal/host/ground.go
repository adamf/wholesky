package host

// The ground side of a carrier: departure control, the sortation system and
// the arrival station, all served by the same tenant node the way a hosted
// carrier's are. Reservations sends the name list to the airport over the
// network; the airport is this same process, reached by a different address
// down the same circuit, and it answers with the messages the rest of the
// network runs on.
//
// What is real here is the system: pkg/dcs opens the flight from the PNL,
// seats and tags and boards, closes the door and builds the messages. What
// is synthetic is the passengers' behaviour -- who turns up when, who checks
// a bag, who misses a connection -- and that is drawn deterministically from
// each party's identity so a given world always tells the same story.

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/iatci"
	"github.com/adamf/jetway/pkg/paxlst"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/baggage"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/jetway/pkg/typeb"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// Office function designators on a station address: the two letters after
// the city that say which desk a message is for. RP 1704 standardises the
// vocabulary; these are the conventional ones.
const (
	deptCheckIn = "KP" // passenger handling: check-in, the DCS
	deptBaggage = "KB" // baggage: the sortation system
	deptLoad    = "KL" // load control
	deptRevenue = "RA" // revenue accounting
)

// stationAddress is this carrier's address for a desk at an airport.
func (t *Tenant) stationAddress(iata, dept string) string {
	return iata + dept + t.Carrier.Designator
}

// flightKey is how departure control names a departure.
func flightKey(f world.Flight, day time.Time) dcs.Key {
	return dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
}

// registrationOf matches the registration the movement messages carry, so
// the LDM and the MVT agree about which airframe flew.
func registrationOf(f world.Flight) string {
	if f.Tail != "" {
		return f.Tail
	}
	return fmt.Sprintf("SKY%03d", hashOf(f.Carrier+f.Number)%1000)
}

// fleetOf is the fleet of a carrier's kind: the types of the world, each
// with the cabins that a carrier of its kind fits (fleetFor). It is 1
// value for each carrier of the kind. The aircraft of a manifest with
// the layouts by carrier name their own cabins, and the departure control
// of a carrier has those (groundFleet).
func fleetOf(carrier string) *dcs.FleetData {
	return fleetFor(equipment.ModelOf(carrier))
}

// fleets is the fleet of each kind of carrier, made once.
var fleets sync.Map

// fleetFor is the fleet of a kind of carrier: a network carrier has 2
// cabins on a narrow-body and a regional jet, 3 on a Boeing 787-9 and 4
// on a Boeing 777-300ER. A low-cost carrier has 1 cabin on a narrow-body
// and 2 on a wide-body. An ultra-low-cost carrier has 1 cabin on each
// type.
func fleetFor(model equipment.Model) *dcs.FleetData {
	if fl, ok := fleets.Load(model); ok {
		return fl.(*dcs.FleetData)
	}
	got, _ := fleets.LoadOrStore(model, fleetWith(cabins.Layouts(model)))
	return got.(*dcs.FleetData)
}

// fleetWith is the fleet of the world with some layouts: a type of the
// fleet that has a layout has its cabins.
func fleetWith(layouts []cabins.Layout) *dcs.FleetData {
	fl := fleetData()
	for _, l := range layouts {
		if t, ok := fl.Types[l.Type]; ok {
			cp := *t
			cp.Cabin = dcs.CabinLayout{Sections: sectionsOf(l.Type, l.Seats), Classes: cabins.Classes}
			fl.Types[l.Type] = &cp
		}
	}
	return fl
}

// groundFleet is the fleet of a carrier's departure control: the fleet of
// its kind of carrier, and a type for each type of its timetable that
// this fleet does not have. The inventory sells a flight of such a type as
// 1 main cabin of the seats of the schedule (cabinsOf), and the departure
// control has the same cabin. A type has the most seats that 1 of the
// carrier's flights of that type has.
//
// Until 30 December 2026 the departure control opened such a flight with
// the default type, an Airbus A320, which has 150 seats at a network
// carrier. A flight of an Airbus A380 that the carrier sold 503 seats on
// had 150 seats at the airport, and each other passenger who came was
// denied boarding. A live world of 6
// carriers by the local clock denied 5,630 passengers of Emirates in 15
// hours of its day. A world by the UTC clock of before had only types of
// the fleet.
func groundFleet(carrier string, flights []world.Flight) *dcs.FleetData {
	base := fleetOf(carrier)
	want, named := map[string]int{}, map[string]map[string]int{}
	for _, f := range flights {
		if f.Equipment == "" {
			continue
		}
		// An aircraft of a manifest with the layouts by carrier names its
		// cabins (world.Flight.Cabins): the type has those at this carrier.
		if own, ok := f.Layout(); ok {
			if named[f.Equipment] == nil {
				named[f.Equipment] = own
			}
			continue
		}
		if _, ok := base.Type(f.Equipment); !ok && f.Seats > want[f.Equipment] {
			want[f.Equipment] = f.Seats
		}
	}
	if len(want)+len(named) == 0 {
		return base
	}
	// The fleet of a kind of carrier is 1 value for each carrier of the
	// kind. The types of this carrier alone are in a copy.
	own := &dcs.FleetData{DefaultType: base.DefaultType, Types: make(map[string]*dcs.AircraftType, len(base.Types)+len(want)+len(named))}
	for code, t := range base.Types {
		own.Types[code] = t
	}
	for code, seats := range want {
		if named[code] == nil {
			own.Types[code] = typeOfSeats(base, code, seats)
		}
	}
	for code, by := range named {
		own.Types[code] = typeNamed(base, code, by)
		// A type with a movable divider has 1 type more for each place of
		// the divider (dividerType), so that the airport can have the
		// cabins of a leg whose divider a seat moved.
		if l, ok := cabins.At(carrier, code); ok && l.Divider != nil {
			for rows := 0; rows <= 60; rows++ {
				at, fits := l.Divide(rows)
				if !fits {
					break
				}
				own.Types[dividerType(code, rows)] = typeNamed(base, code, at.Seats)
			}
		}
	}
	return own
}

// typeNamed is an aircraft type with the cabins that a manifest names
// for it. A type of the fleet keeps its weights and its holds, and has
// the rows of those cabins, with the zones of its load sheet over each
// row. A type that the fleet does not have is made from the cabins
// (typeOfCabins): Emirates' Airbus A380 has 14, 76, 56 and 322 seats in
// 63 rows. Each wide-body of the reference table has the rows of a
// wide-body (cabins.RowOf).
func typeNamed(fleet *dcs.FleetData, code string, by map[string]int) *dcs.AircraftType {
	from, ok := fleet.Type(code)
	if !ok {
		return typeOfCabins(fleet, code, by, cabins.RowOf)
	}
	t := *from
	t.Cabin = dcs.CabinLayout{Sections: sectionsBy(code, by, cabins.RowOf), Classes: cabins.Classes}
	t.Zones = zonesOver(from.Zones, lastRow(t.Cabin), float64(lastRow(t.Cabin))/float64(max(lastRow(from.Cabin), 1)), 1)
	return &t
}

// typeOfSeats is an aircraft type that a fleet does not have, with 1 main
// cabin of the given seats. Its load sheet is the world's own, by 1 rule:
// it is that of the type of the fleet with the nearest seats, with the
// weights and the limits of the holds in the ratio of the seats, and the
// arms and the rows of the zones in the ratio of the rows of the cabins.
// Of 2 types that are as near, the type whose code is first is taken.
func typeOfSeats(fleet *dcs.FleetData, code string, seats int) *dcs.AircraftType {
	return typeOfCabins(fleet, code, map[string]int{cabins.Main: seats}, cabins.Abreast)
}

// typeOfCabins is the same for a type with the given seats by cabin.
// rows gives the seats across a row of a cabin of the type.
func typeOfCabins(fleet *dcs.FleetData, code string, by map[string]int, rows func(code, cab string) string) *dcs.AircraftType {
	seats := 0
	for _, n := range by {
		seats += n
	}
	var from *dcs.AircraftType
	fromSeats := 0
	for _, c := range sortedKeys(fleet.Types) {
		n := layoutSeats(fleet.Types[c].Cabin)
		if n == 0 {
			continue
		}
		if d, best := n-seats, fromSeats-seats; from == nil || d*d < best*best {
			from, fromSeats = fleet.Types[c], n
		}
	}
	cabin := dcs.CabinLayout{Sections: sectionsBy(code, by, rows), Classes: cabins.Classes}
	if from == nil {
		return &dcs.AircraftType{Code: code, Name: "Type " + code, Cabin: cabin}
	}
	t := *from
	t.Code, t.Name, t.Cabin = code, "Type "+code, cabin
	last, fromRows := lastRow(cabin), lastRow(from.Cabin)
	byWeight, byRows := float64(seats)/float64(fromSeats), float64(last)/float64(fromRows)
	kilos := func(kg int) int { return int(math.Round(float64(kg) * byWeight)) }
	t.DOW, t.MZFW, t.MTOW, t.MLW = kilos(from.DOW), kilos(from.MZFW), kilos(from.MTOW), kilos(from.MLW)
	t.DOWArm, t.RefArm, t.LEMAC, t.MAC, t.FuelArm = from.DOWArm*byRows, from.RefArm*byRows, from.LEMAC*byRows, from.MAC*byRows, from.FuelArm*byRows
	t.Compartments = make([]dcs.Compartment, len(from.Compartments))
	for i, c := range from.Compartments {
		c.Max, c.Arm = kilos(c.Max), c.Arm*byRows
		t.Compartments[i] = c
	}
	t.Zones = zonesOver(from.Zones, last, byRows, byRows)
	return &t
}

// zonesOver is the zones of a load sheet over the rows 1 to rows of a
// cabin, in the order of the zones that they are from: the rows of each
// zone in the ratio byRows, and its arm in the ratio byArm.
func zonesOver(from []dcs.Zone, rows int, byRows, byArm float64) []dcs.Zone {
	out := make([]dcs.Zone, 0, len(from))
	last := 0
	for i, z := range from {
		to := int(math.Round(float64(z.ToRow) * byRows))
		if left := len(from) - 1 - i; left == 0 || to > rows-left {
			to = rows - left
		}
		if to <= last {
			continue
		}
		out = append(out, dcs.Zone{Name: z.Name, FromRow: last + 1, ToRow: to, Arm: z.Arm * byArm})
		last = to
	}
	return out
}

// layoutSeats is the seats of a cabin layout.
func layoutSeats(l dcs.CabinLayout) int {
	n := 0
	for _, sec := range l.Sections {
		n += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
	}
	return n
}

// lastRow is the number of the last row of a cabin layout.
func lastRow(l dcs.CabinLayout) int {
	n := 0
	for _, sec := range l.Sections {
		n = max(n, sec.ToRow)
	}
	return n
}

// sectionsOf is the rows of an aircraft type with the given seats by
// cabin. The cabins are in order from the front, and the rows count from
// 1. Each cabin has whole rows of its seats abreast, and then 1 row of
// the seats that are left.
func sectionsOf(code string, seats map[string]int) []dcs.Section {
	return sectionsBy(code, seats, cabins.Abreast)
}

// sectionsBy is the same with the seats across a row from rows.
func sectionsBy(code string, seats map[string]int, rows func(code, cab string) string) []dcs.Section {
	var out []dcs.Section
	row := 1
	for _, cab := range cabins.Order() {
		n := seats[cab]
		if n <= 0 {
			continue
		}
		letters := rows(code, cab)
		per := len(strings.ReplaceAll(letters, " ", ""))
		if full := n / per; full > 0 {
			out = append(out, dcs.Section{Compartment: cab, FromRow: row, ToRow: row + full - 1, Letters: letters})
			row += full
		}
		if rest := n % per; rest > 0 {
			out = append(out, dcs.Section{Compartment: cab, FromRow: row, ToRow: row, Letters: firstSeats(letters, rest)})
			row++
		}
	}
	return out
}

// firstSeats is the first n seat letters of a row, with the blanks of the
// aisles between them.
func firstSeats(letters string, n int) string {
	var b strings.Builder
	for _, r := range letters {
		if r != ' ' {
			if n == 0 {
				break
			}
			n--
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

// fleetData is jetway's representative fleet plus the two types a replayed
// US day is mostly made of: the 76-seat regional jet and the 737-800.
// Representative figures, like the rest -- not an operator's AHM 560.
func fleetData() *dcs.FleetData {
	fl := dcs.DefaultFleet()
	fl.Types["E75"] = &dcs.AircraftType{
		Code: "E75", Name: "Embraer 175",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 19, Letters: "AB CD"}}},
		DOW:   21500, DOWArm: 15.4, MZFW: 31700, MTOW: 38790, MLW: 34000,
		RefArm: 15.2, C: 500, K: 50, LEMAC: 14.6, MAC: 2.6, FwdMAC: 14, AftMAC: 36, FuelArm: 15.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1200, Arm: 9.8}, {Name: "3", Max: 1600, Arm: 21.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 7, Arm: 11.5}, {Name: "OB", FromRow: 8, ToRow: 13, Arm: 15.3}, {Name: "OC", FromRow: 14, ToRow: 19, Arm: 19.2}},
	}
	fl.Types["73H"] = &dcs.AircraftType{
		Code: "73H", Name: "Boeing 737-800",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 29, Letters: "ABC DEF"}}},
		DOW:   41400, DOWArm: 18.9, MZFW: 62700, MTOW: 79000, MLW: 66300,
		RefArm: 18.6, C: 1000, K: 50, LEMAC: 17.5, MAC: 3.96, FwdMAC: 15, AftMAC: 33, FuelArm: 18.7,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3600, Arm: 12.0}, {Name: "3", Max: 2500, Arm: 25.4}, {Name: "4", Max: 1900, Arm: 28.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 13.2}, {Name: "OB", FromRow: 11, ToRow: 20, Arm: 18.7}, {Name: "OC", FromRow: 21, ToRow: 29, Arm: 24.3}},
	}
	// The 15 types that came with the schedule by the local clock
	// (internal/world). The take-off weight of each is the one of the
	// reference table, which was read in the type's article in Wikipedia.
	// The dry operating weight is the empty weight of that article for 12
	// of them. Each other figure is the world's own, by 1 rule: the
	// weights and the limits of the holds are those of the ATR 72, the
	// Embraer 175 or the 737-800 of this fleet in the ratio of the
	// take-off weights, and the arms are in the ratio of the rows of the
	// cabins. The Cessna, the ATR 42 and the 737 MAX 9 have their dry
	// operating weight by that rule too. docs/noc.md has the table.
	fl.Types["CNC"] = &dcs.AircraftType{
		Code: "CNC", Name: "Cessna 208B Grand Caravan",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 3, Letters: "A BC"}}},
		DOW:   2340, DOWArm: 2.02, MZFW: 3610, MTOW: 3995, MLW: 3880,
		RefArm: 2.01, C: 500, K: 50, LEMAC: 1.91, MAC: 0.38, FwdMAC: 18, AftMAC: 37, FuelArm: 2.0,
		Compartments: []dcs.Compartment{{Name: "1", Max: 160, Arm: 1.1}, {Name: "2", Max: 70, Arm: 3.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 1, Arm: 1.6}, {Name: "OB", FromRow: 2, ToRow: 2, Arm: 2.2}, {Name: "OC", FromRow: 3, ToRow: 3, Arm: 2.8}},
	}
	fl.Types["BE1"] = &dcs.AircraftType{
		Code: "BE1", Name: "Beechcraft 1900D",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 9, Letters: "A C"}, {Compartment: "Y", FromRow: 10, ToRow: 10, Letters: "A"}}},
		DOW:   4932, DOWArm: 6.72, MZFW: 7020, MTOW: 7764, MLW: 7540,
		RefArm: 6.69, C: 500, K: 50, LEMAC: 6.37, MAC: 1.28, FwdMAC: 18, AftMAC: 37, FuelArm: 6.8,
		Compartments: []dcs.Compartment{{Name: "1", Max: 310, Arm: 3.8}, {Name: "2", Max: 140, Arm: 11.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 3, Arm: 5.3}, {Name: "OB", FromRow: 4, ToRow: 6, Arm: 7.3}, {Name: "OC", FromRow: 7, ToRow: 10, Arm: 9.4}},
	}
	fl.Types["DHT"] = &dcs.AircraftType{
		Code: "DHT", Name: "DHC-6 Twin Otter",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 6, Letters: "A BC"}, {Compartment: "Y", FromRow: 7, ToRow: 7, Letters: "A"}}},
		DOW:   3363, DOWArm: 4.71, MZFW: 5130, MTOW: 5670, MLW: 5510,
		RefArm: 4.69, C: 500, K: 50, LEMAC: 4.46, MAC: 0.89, FwdMAC: 18, AftMAC: 37, FuelArm: 4.8,
		Compartments: []dcs.Compartment{{Name: "1", Max: 230, Arm: 2.7}, {Name: "2", Max: 100, Arm: 8.4}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 2, Arm: 3.7}, {Name: "OB", FromRow: 3, ToRow: 4, Arm: 5.1}, {Name: "OC", FromRow: 5, ToRow: 7, Arm: 6.6}},
	}
	fl.Types["SF3"] = &dcs.AircraftType{
		Code: "SF3", Name: "Saab 340B",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 11, Letters: "A BC"}, {Compartment: "Y", FromRow: 12, ToRow: 12, Letters: "A"}}},
		DOW:   8618, DOWArm: 8.07, MZFW: 11900, MTOW: 13154, MLW: 12780,
		RefArm: 8.03, C: 500, K: 50, LEMAC: 7.65, MAC: 1.53, FwdMAC: 18, AftMAC: 37, FuelArm: 8.2,
		Compartments: []dcs.Compartment{{Name: "1", Max: 530, Arm: 4.6}, {Name: "2", Max: 230, Arm: 14.3}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 4, Arm: 6.3}, {Name: "OB", FromRow: 5, ToRow: 8, Arm: 8.8}, {Name: "OC", FromRow: 9, ToRow: 12, Arm: 11.3}},
	}
	fl.Types["DH1"] = &dcs.AircraftType{
		Code: "DH1", Name: "Dash 8-100",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 9, Letters: "AB CD"}, {Compartment: "Y", FromRow: 10, ToRow: 10, Letters: "A"}}},
		DOW:   10477, DOWArm: 6.72, MZFW: 14110, MTOW: 15600, MLW: 15160,
		RefArm: 6.69, C: 500, K: 50, LEMAC: 6.37, MAC: 1.28, FwdMAC: 18, AftMAC: 37, FuelArm: 6.8,
		Compartments: []dcs.Compartment{{Name: "1", Max: 630, Arm: 3.8}, {Name: "2", Max: 270, Arm: 11.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 3, Arm: 5.3}, {Name: "OB", FromRow: 4, ToRow: 6, Arm: 7.3}, {Name: "OC", FromRow: 7, ToRow: 10, Arm: 9.4}},
	}
	fl.Types["DH3"] = &dcs.AircraftType{
		Code: "DH3", Name: "Dash 8-300",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 12, Letters: "AB CD"}, {Compartment: "Y", FromRow: 13, ToRow: 13, Letters: "AB"}}},
		DOW:   11793, DOWArm: 8.74, MZFW: 17640, MTOW: 19505, MLW: 18950,
		RefArm: 8.70, C: 500, K: 50, LEMAC: 8.28, MAC: 1.66, FwdMAC: 18, AftMAC: 37, FuelArm: 8.9,
		Compartments: []dcs.Compartment{{Name: "1", Max: 790, Arm: 5.0}, {Name: "2", Max: 340, Arm: 15.5}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 4, Arm: 6.9}, {Name: "OB", FromRow: 5, ToRow: 8, Arm: 9.5}, {Name: "OC", FromRow: 9, ToRow: 13, Arm: 12.2}},
	}
	fl.Types["AT5"] = &dcs.AircraftType{
		Code: "AT5", Name: "ATR 42-500",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 12, Letters: "AC DF"}}},
		DOW:   10920, DOWArm: 8.07, MZFW: 16820, MTOW: 18600, MLW: 18070,
		RefArm: 8.03, C: 500, K: 50, LEMAC: 7.65, MAC: 1.53, FwdMAC: 18, AftMAC: 37, FuelArm: 8.2,
		Compartments: []dcs.Compartment{{Name: "1", Max: 750, Arm: 4.6}, {Name: "2", Max: 320, Arm: 14.3}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 4, Arm: 6.3}, {Name: "OB", FromRow: 5, ToRow: 8, Arm: 8.8}, {Name: "OC", FromRow: 9, ToRow: 12, Arm: 11.3}},
	}
	fl.Types["CR2"] = &dcs.AircraftType{
		Code: "CR2", Name: "CRJ200",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 12, Letters: "AB CD"}, {Compartment: "Y", FromRow: 13, ToRow: 13, Letters: "AB"}}},
		DOW:   13835, DOWArm: 10.54, MZFW: 19650, MTOW: 24041, MLW: 21070,
		RefArm: 10.40, C: 500, K: 50, LEMAC: 9.99, MAC: 1.78, FwdMAC: 14, AftMAC: 36, FuelArm: 10.5,
		Compartments: []dcs.Compartment{{Name: "1", Max: 740, Arm: 6.7}, {Name: "3", Max: 990, Arm: 15.0}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 4, Arm: 7.9}, {Name: "OB", FromRow: 5, ToRow: 8, Arm: 10.5}, {Name: "OC", FromRow: 9, ToRow: 13, Arm: 13.1}},
	}
	fl.Types["ER4"] = &dcs.AircraftType{
		Code: "ER4", Name: "Embraer ERJ 145",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 16, Letters: "A BC"}, {Compartment: "Y", FromRow: 17, ToRow: 17, Letters: "AB"}}},
		DOW:   12591, DOWArm: 13.78, MZFW: 19700, MTOW: 24100, MLW: 21120,
		RefArm: 13.60, C: 500, K: 50, LEMAC: 13.06, MAC: 2.33, FwdMAC: 14, AftMAC: 36, FuelArm: 13.7,
		Compartments: []dcs.Compartment{{Name: "1", Max: 750, Arm: 8.8}, {Name: "3", Max: 990, Arm: 19.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 5, Arm: 10.3}, {Name: "OB", FromRow: 6, ToRow: 11, Arm: 13.7}, {Name: "OC", FromRow: 12, ToRow: 17, Arm: 17.2}},
	}
	fl.Types["CR7"] = &dcs.AircraftType{
		Code: "CR7", Name: "CRJ700",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 17, Letters: "AB CD"}, {Compartment: "Y", FromRow: 18, ToRow: 18, Letters: "AB"}}},
		DOW:   20069, DOWArm: 14.59, MZFW: 26970, MTOW: 33000, MLW: 28920,
		RefArm: 14.40, C: 500, K: 50, LEMAC: 13.83, MAC: 2.46, FwdMAC: 14, AftMAC: 36, FuelArm: 14.5,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1020, Arm: 9.3}, {Name: "3", Max: 1360, Arm: 20.7}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 10.9}, {Name: "OB", FromRow: 7, ToRow: 12, Arm: 14.5}, {Name: "OC", FromRow: 13, ToRow: 18, Arm: 18.2}},
	}
	fl.Types["E70"] = &dcs.AircraftType{
		Code: "E70", Name: "Embraer 170",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 18, Letters: "AB CD"}}},
		DOW:   21141, DOWArm: 14.59, MZFW: 31540, MTOW: 38600, MLW: 33830,
		RefArm: 14.40, C: 500, K: 50, LEMAC: 13.83, MAC: 2.46, FwdMAC: 14, AftMAC: 36, FuelArm: 14.5,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1190, Arm: 9.3}, {Name: "3", Max: 1590, Arm: 20.7}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 10.9}, {Name: "OB", FromRow: 7, ToRow: 12, Arm: 14.5}, {Name: "OC", FromRow: 13, ToRow: 18, Arm: 18.2}},
	}
	fl.Types["E95"] = &dcs.AircraftType{
		Code: "E95", Name: "Embraer 195",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 30, Letters: "AB CD"}, {Compartment: "Y", FromRow: 31, ToRow: 31, Letters: "AB"}}},
		DOW:   28667, DOWArm: 25.13, MZFW: 42730, MTOW: 52290, MLW: 45830,
		RefArm: 24.80, C: 500, K: 50, LEMAC: 23.82, MAC: 4.24, FwdMAC: 14, AftMAC: 36, FuelArm: 25.0,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1620, Arm: 16.0}, {Name: "3", Max: 2160, Arm: 35.7}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 18.8}, {Name: "OB", FromRow: 11, ToRow: 20, Arm: 25.0}, {Name: "OC", FromRow: 21, ToRow: 31, Arm: 31.3}},
	}
	fl.Types["717"] = &dcs.AircraftType{
		Code: "717", Name: "Boeing 717-200",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 23, Letters: "AB CDE"}, {Compartment: "Y", FromRow: 24, ToRow: 24, Letters: "AB"}}},
		DOW:   30617, DOWArm: 19.45, MZFW: 40780, MTOW: 49895, MLW: 43730,
		RefArm: 19.20, C: 500, K: 50, LEMAC: 18.44, MAC: 3.28, FwdMAC: 14, AftMAC: 36, FuelArm: 19.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1540, Arm: 12.4}, {Name: "3", Max: 2060, Arm: 27.7}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 8, Arm: 14.5}, {Name: "OB", FromRow: 9, ToRow: 16, Arm: 19.3}, {Name: "OC", FromRow: 17, ToRow: 24, Arm: 24.3}},
	}
	fl.Types["739"] = &dcs.AircraftType{
		Code: "739", Name: "Boeing 737-900ER",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 30, Letters: "ABC DEF"}}},
		DOW:   44677, DOWArm: 19.55, MZFW: 67570, MTOW: 85139, MLW: 71450,
		RefArm: 19.24, C: 1000, K: 50, LEMAC: 18.10, MAC: 4.10, FwdMAC: 15, AftMAC: 33, FuelArm: 19.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3880, Arm: 12.4}, {Name: "3", Max: 2690, Arm: 26.3}, {Name: "4", Max: 2050, Arm: 29.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 13.7}, {Name: "OB", FromRow: 11, ToRow: 20, Arm: 19.3}, {Name: "OC", FromRow: 21, ToRow: 30, Arm: 25.1}},
	}
	fl.Types["7M9"] = &dcs.AircraftType{
		Code: "7M9", Name: "Boeing 737 MAX 9",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 32, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 33, ToRow: 33, Letters: "A"}}},
		DOW:   46270, DOWArm: 21.51, MZFW: 70080, MTOW: 88300, MLW: 74100,
		RefArm: 21.17, C: 1000, K: 50, LEMAC: 19.91, MAC: 4.51, FwdMAC: 15, AftMAC: 33, FuelArm: 21.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 4020, Arm: 13.7}, {Name: "3", Max: 2790, Arm: 28.9}, {Name: "4", Max: 2120, Arm: 32.5}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 11, Arm: 15.0}, {Name: "OB", FromRow: 12, ToRow: 22, Arm: 21.3}, {Name: "OC", FromRow: 23, ToRow: 33, Arm: 27.7}},
	}
	// The 17 types with no row that the schedule by the local clock has
	// on more than 200 flights a day, by the same rule, from the A320,
	// the A321, the 737-800, the Embraer 175, the ATR 72 and the 787-9 of
	// this fleet. The dry operating weight of the 737-700, the Embraer
	// 190 and the Dash 8-400 is the empty weight of the type's article.
	// A wide-body has the positions of the 787-9's holds.
	fl.Types["319"] = &dcs.AircraftType{
		Code: "319", Name: "Airbus A319",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 23, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 24, ToRow: 24, Letters: "AB"}}},
		DOW:   41230, DOWArm: 15.36, MZFW: 60500, MTOW: 75500, MLW: 63880,
		RefArm: 15.08, C: 1000, K: 50, LEMAC: 14.24, MAC: 3.35, FwdMAC: 17, AftMAC: 37, FuelArm: 15.1,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3290, Arm: 9.9}, {Name: "3", Max: 2350, Arm: 20.8}, {Name: "4", Max: 2040, Arm: 23.4}, {Name: "5", Max: 1450, Arm: 25.0}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 8, Arm: 10.8}, {Name: "OB", FromRow: 9, ToRow: 16, Arm: 15.2}, {Name: "OC", FromRow: 17, ToRow: 24, Arm: 19.8}},
	}
	fl.Types["73G"] = &dcs.AircraftType{
		Code: "73G", Name: "Boeing 737-700",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 22, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 23, ToRow: 23, Letters: "ABCDE"}}},
		DOW:   37648, DOWArm: 14.99, MZFW: 55640, MTOW: 70100, MLW: 58830,
		RefArm: 14.75, C: 1000, K: 50, LEMAC: 13.88, MAC: 3.14, FwdMAC: 15, AftMAC: 33, FuelArm: 14.8,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3190, Arm: 9.5}, {Name: "3", Max: 2220, Arm: 20.1}, {Name: "4", Max: 1690, Arm: 22.7}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 7, Arm: 10.5}, {Name: "OB", FromRow: 8, ToRow: 15, Arm: 14.8}, {Name: "OC", FromRow: 16, ToRow: 23, Arm: 19.3}},
	}
	fl.Types["7M8"] = &dcs.AircraftType{
		Code: "7M8", Name: "Boeing 737 MAX 8",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 29, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 30, ToRow: 30, Letters: "A"}}},
		DOW:   43080, DOWArm: 19.55, MZFW: 65240, MTOW: 82200, MLW: 68990,
		RefArm: 19.24, C: 1000, K: 50, LEMAC: 18.10, MAC: 4.10, FwdMAC: 15, AftMAC: 33, FuelArm: 19.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3750, Arm: 12.4}, {Name: "3", Max: 2600, Arm: 26.3}, {Name: "4", Max: 1980, Arm: 29.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 13.7}, {Name: "OB", FromRow: 11, ToRow: 20, Arm: 19.3}, {Name: "OC", FromRow: 21, ToRow: 30, Arm: 25.1}},
	}
	fl.Types["32N"] = &dcs.AircraftType{
		Code: "32N", Name: "Airbus A320neo",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 30, Letters: "ABC DEF"}}},
		DOW:   43150, DOWArm: 19.20, MZFW: 63300, MTOW: 79000, MLW: 66850,
		RefArm: 18.85, C: 1000, K: 50, LEMAC: 17.80, MAC: 4.19, FwdMAC: 17, AftMAC: 37, FuelArm: 18.9,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3450, Arm: 12.4}, {Name: "3", Max: 2460, Arm: 26.0}, {Name: "4", Max: 2140, Arm: 29.3}, {Name: "5", Max: 1520, Arm: 31.2}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 13.5}, {Name: "OB", FromRow: 11, ToRow: 20, Arm: 19.0}, {Name: "OC", FromRow: 21, ToRow: 30, Arm: 24.8}},
	}
	fl.Types["32Q"] = &dcs.AircraftType{
		Code: "32Q", Name: "Airbus A321neo",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 36, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 37, ToRow: 37, Letters: "ABCD"}}},
		DOW:   50320, DOWArm: 21.60, MZFW: 76560, MTOW: 97000, MLW: 80710,
		RefArm: 21.20, C: 1000, K: 50, LEMAC: 20.15, MAC: 4.19, FwdMAC: 17, AftMAC: 37, FuelArm: 21.2,
		Compartments: []dcs.Compartment{{Name: "1", Max: 4710, Arm: 13.6}, {Name: "3", Max: 3110, Arm: 29.0}, {Name: "4", Max: 2590, Arm: 32.4}, {Name: "5", Max: 1550, Arm: 34.6}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 12, Arm: 14.4}, {Name: "OB", FromRow: 13, ToRow: 24, Arm: 21.2}, {Name: "OC", FromRow: 25, ToRow: 37, Arm: 28.5}},
	}
	fl.Types["223"] = &dcs.AircraftType{
		Code: "223", Name: "Airbus A220-300",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 28, Letters: "AB CDE"}}},
		DOW:   38180, DOWArm: 17.92, MZFW: 56010, MTOW: 69900, MLW: 59150,
		RefArm: 17.59, C: 1000, K: 50, LEMAC: 16.61, MAC: 3.91, FwdMAC: 17, AftMAC: 37, FuelArm: 17.6,
		Compartments: []dcs.Compartment{{Name: "1", Max: 3050, Arm: 11.6}, {Name: "3", Max: 2170, Arm: 24.3}, {Name: "4", Max: 1890, Arm: 27.3}, {Name: "5", Max: 1340, Arm: 29.1}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 9, Arm: 12.6}, {Name: "OB", FromRow: 10, ToRow: 18, Arm: 17.7}, {Name: "OC", FromRow: 19, ToRow: 28, Arm: 23.1}},
	}
	fl.Types["752"] = &dcs.AircraftType{
		Code: "752", Name: "Boeing 757-200",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 31, Letters: "ABC DEF"}, {Compartment: "Y", FromRow: 32, ToRow: 32, Letters: "ABCD"}}},
		DOW:   60020, DOWArm: 18.68, MZFW: 91320, MTOW: 115700, MLW: 96270,
		RefArm: 18.34, C: 1000, K: 50, LEMAC: 17.43, MAC: 3.62, FwdMAC: 17, AftMAC: 37, FuelArm: 18.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 5610, Arm: 11.8}, {Name: "3", Max: 3710, Arm: 25.1}, {Name: "4", Max: 3090, Arm: 28.0}, {Name: "5", Max: 1850, Arm: 29.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 10, Arm: 12.5}, {Name: "OB", FromRow: 11, ToRow: 21, Arm: 18.3}, {Name: "OC", FromRow: 22, ToRow: 32, Arm: 24.6}},
	}
	fl.Types["E90"] = &dcs.AircraftType{
		Code: "E90", Name: "Embraer 190",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 25, Letters: "AB CD"}}},
		DOW:   27837, DOWArm: 20.26, MZFW: 42330, MTOW: 51800, MLW: 45400,
		RefArm: 20.00, C: 500, K: 50, LEMAC: 19.21, MAC: 3.42, FwdMAC: 14, AftMAC: 36, FuelArm: 20.1,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1600, Arm: 12.9}, {Name: "3", Max: 2140, Arm: 28.8}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 8, Arm: 15.1}, {Name: "OB", FromRow: 9, ToRow: 16, Arm: 20.1}, {Name: "OC", FromRow: 17, ToRow: 25, Arm: 25.3}},
	}
	fl.Types["CR9"] = &dcs.AircraftType{
		Code: "CR9", Name: "CRJ900",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 19, Letters: "AB CD"}}},
		DOW:   21230, DOWArm: 15.40, MZFW: 31300, MTOW: 38300, MLW: 33570,
		RefArm: 15.20, C: 500, K: 50, LEMAC: 14.60, MAC: 2.60, FwdMAC: 14, AftMAC: 36, FuelArm: 15.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1180, Arm: 9.8}, {Name: "3", Max: 1580, Arm: 21.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 11.5}, {Name: "OB", FromRow: 7, ToRow: 12, Arm: 15.3}, {Name: "OC", FromRow: 13, ToRow: 19, Arm: 19.2}},
	}
	fl.Types["DH4"] = &dcs.AircraftType{
		Code: "DH4", Name: "Dash 8-400",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 19, Letters: "AB CD"}, {Compartment: "Y", FromRow: 20, ToRow: 20, Letters: "AB"}}},
		DOW:   17819, DOWArm: 13.44, MZFW: 27580, MTOW: 30500, MLW: 29640,
		RefArm: 13.39, C: 500, K: 50, LEMAC: 12.74, MAC: 2.56, FwdMAC: 18, AftMAC: 37, FuelArm: 13.7,
		Compartments: []dcs.Compartment{{Name: "1", Max: 1230, Arm: 7.7}, {Name: "2", Max: 530, Arm: 23.9}},
		Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 10.6}, {Name: "OB", FromRow: 7, ToRow: 13, Arm: 14.7}, {Name: "OC", FromRow: 14, ToRow: 20, Arm: 18.8}},
	}
	fl.Types["333"] = &dcs.AircraftType{
		Code: "333", Name: "Airbus A330-300",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 32, Letters: "ABC DEF HJK"}, {Compartment: "Y", FromRow: 33, ToRow: 33, Letters: "AB"}}},
		DOW:   122900, DOWArm: 26.40, MZFW: 183660, MTOW: 242000, MLW: 183660,
		RefArm: 26.14, C: 5000, K: 100, LEMAC: 24.62, MAC: 6.08, FwdMAC: 15, AftMAC: 40, FuelArm: 26.1,
		Compartments: []dcs.Compartment{{Name: "1", Max: 17150, Arm: 17.8, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 19050, Arm: 35.3, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 2380, Arm: 39.9}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 11, Arm: 14.8}, {Name: "OB", FromRow: 12, ToRow: 22, Arm: 23.4}, {Name: "OC", FromRow: 23, ToRow: 33, Arm: 33.4}},
	}
	fl.Types["332"] = &dcs.AircraftType{
		Code: "332", Name: "Airbus A330-200",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 28, Letters: "ABC DEF HJK"}, {Compartment: "Y", FromRow: 29, ToRow: 29, Letters: "ABCDEFHJ"}}},
		DOW:   122900, DOWArm: 23.20, MZFW: 183660, MTOW: 242000, MLW: 183660,
		RefArm: 22.97, C: 5000, K: 100, LEMAC: 21.64, MAC: 5.34, FwdMAC: 15, AftMAC: 40, FuelArm: 22.9,
		Compartments: []dcs.Compartment{{Name: "1", Max: 17150, Arm: 15.6, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 19050, Arm: 31.0, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 2380, Arm: 35.1}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 9, Arm: 13.0}, {Name: "OB", FromRow: 10, ToRow: 19, Arm: 20.6}, {Name: "OC", FromRow: 20, ToRow: 29, Arm: 29.4}},
	}
	fl.Types["763"] = &dcs.AircraftType{
		Code: "763", Name: "Boeing 767-300ER",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 34, Letters: "AB CDE FG"}, {Compartment: "Y", FromRow: 35, ToRow: 35, Letters: "AB"}}},
		DOW:   94920, DOWArm: 28.00, MZFW: 141840, MTOW: 186900, MLW: 141840,
		RefArm: 27.72, C: 5000, K: 100, LEMAC: 26.11, MAC: 6.45, FwdMAC: 15, AftMAC: 40, FuelArm: 27.6,
		Compartments: []dcs.Compartment{{Name: "1", Max: 13240, Arm: 18.9, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 14720, Arm: 37.4, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 1840, Arm: 42.4}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 11, Arm: 15.7}, {Name: "OB", FromRow: 12, ToRow: 23, Arm: 24.9}, {Name: "OC", FromRow: 24, ToRow: 35, Arm: 35.5}},
	}
	fl.Types["788"] = &dcs.AircraftType{
		Code: "788", Name: "Boeing 787-8",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 26, Letters: "ABC DEF HJK"}, {Compartment: "Y", FromRow: 27, ToRow: 27, Letters: "ABCDEF"}}},
		DOW:   115740, DOWArm: 21.60, MZFW: 172960, MTOW: 227900, MLW: 172960,
		RefArm: 21.39, C: 5000, K: 100, LEMAC: 20.14, MAC: 4.97, FwdMAC: 15, AftMAC: 40, FuelArm: 21.3,
		Compartments: []dcs.Compartment{{Name: "1", Max: 16150, Arm: 14.6, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 17940, Arm: 28.8, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 2240, Arm: 32.7}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 9, Arm: 12.1}, {Name: "OB", FromRow: 10, ToRow: 18, Arm: 19.2}, {Name: "OC", FromRow: 19, ToRow: 27, Arm: 27.4}},
	}
	fl.Types["772"] = &dcs.AircraftType{
		Code: "772", Name: "Boeing 777-200ER",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 33, Letters: "ABC DEF HJK"}, {Compartment: "Y", FromRow: 34, ToRow: 34, Letters: "ABC"}}},
		DOW:   151140, DOWArm: 27.20, MZFW: 225860, MTOW: 297600, MLW: 225860,
		RefArm: 26.93, C: 5000, K: 100, LEMAC: 25.37, MAC: 6.26, FwdMAC: 15, AftMAC: 40, FuelArm: 26.8,
		Compartments: []dcs.Compartment{{Name: "1", Max: 21090, Arm: 18.3, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 23430, Arm: 36.3, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 2930, Arm: 41.2}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 11, Arm: 15.2}, {Name: "OB", FromRow: 12, ToRow: 22, Arm: 24.2}, {Name: "OC", FromRow: 23, ToRow: 34, Arm: 34.4}},
	}
	fl.Types["359"] = &dcs.AircraftType{
		Code: "359", Name: "Airbus A350-900",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 35, Letters: "ABC DEF HJK"}}},
		DOW:   143720, DOWArm: 28.00, MZFW: 214780, MTOW: 283000, MLW: 214780,
		RefArm: 27.72, C: 5000, K: 100, LEMAC: 26.11, MAC: 6.45, FwdMAC: 15, AftMAC: 40, FuelArm: 27.6,
		Compartments: []dcs.Compartment{{Name: "1", Max: 20050, Arm: 18.9, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 22280, Arm: 37.4, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 2790, Arm: 42.4}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 11, Arm: 15.7}, {Name: "OB", FromRow: 12, ToRow: 23, Arm: 24.9}, {Name: "OC", FromRow: 24, ToRow: 35, Arm: 35.5}},
	}
	fl.Types["744"] = &dcs.AircraftType{
		Code: "744", Name: "Boeing 747-400",
		Cabin: dcs.CabinLayout{Sections: []dcs.Section{{Compartment: "Y", FromRow: 1, ToRow: 40, Letters: "ABC DEFG HJK"}}},
		DOW:   201570, DOWArm: 32.00, MZFW: 301220, MTOW: 396900, MLW: 301220,
		RefArm: 31.68, C: 5000, K: 100, LEMAC: 29.84, MAC: 7.37, FwdMAC: 15, AftMAC: 40, FuelArm: 31.6,
		Compartments: []dcs.Compartment{{Name: "1", Max: 28130, Arm: 21.6, ULD: true, ULDMax: 1588,
			Positions: []string{"11L", "11R", "12L", "12R", "13L", "13R", "14L", "14R", "21L", "21R", "22L", "22R", "23L", "23R", "24L", "24R"}}, {Name: "3", Max: 31250, Arm: 42.7, ULD: true, ULDMax: 1588,
			Positions: []string{"31L", "31R", "32L", "32R", "33L", "33R", "34L", "34R", "35L", "35R", "41L", "41R", "42L", "42R", "43L", "43R", "44L", "44R", "45L", "45R"}}, {Name: "5", Max: 3910, Arm: 48.4}},
		Zones: []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 13, Arm: 17.9}, {Name: "OB", FromRow: 14, ToRow: 26, Arm: 28.4}, {Name: "OC", FromRow: 27, ToRow: 40, Arm: 40.5}},
	}
	return fl
}

// crewFor is the cockpit/cabin complement the LDM reports, by type.
func crewFor(equipment string) string {
	switch equipment {
	case "AT7", "E75":
		return "2/2"
	case "73H":
		return "2/4"
	case "320":
		return "2/4"
	case "321":
		return "2/5"
	case "789":
		return "3/10"
	case "77W":
		return "4/13"
	}
	return "2/4"
}

// nopStore is the departure control store for a simulated carrier: nothing
// is persisted, because five hundred carriers' manifests as JSON documents
// is memory the region machines do not have, and a simulated day has no
// restart to survive. A real deployment gives the station a durable store.
type nopStore struct{}

func (nopStore) SaveFlight(context.Context, *dcs.Flight) error { return nil }
func (nopStore) LoadFlight(context.Context, dcs.Key) (*dcs.Flight, error) {
	return nil, dcs.ErrNotFound
}
func (nopStore) ListFlights(context.Context) ([]dcs.Key, error) { return nil, nil }
func (nopStore) DeleteFlight(context.Context, dcs.Key) error    { return nil }

// startGround stands up the carrier's departure control and plugs it into
// the gateway's Ground seam.
func (t *Tenant) startGround(accountingCode string) {
	t.flightsByNum = map[string]world.Flight{}
	for _, f := range t.timetable() {
		t.flightsByNum[f.Carrier+f.Number] = f
	}
	if accountingCode == "" {
		accountingCode = fmt.Sprintf("%03d", hashOf(t.Carrier.Designator)%900+100)
	}
	st := dcs.NewStation(t.Carrier.Designator)
	// A member of the carrier's programme who waits for a seat is seated
	// before a passenger who is no member (loyalty.go).
	st.Priority = t.priority
	// A passenger whose cabin has no seat moves as the carrier's policy
	// says (cabins.go).
	st.OtherCabins = t.otherCabins
	st.AccountingCode = accountingCode
	st.Store = nopStore{}
	st.Fleet = groundFleet(t.Carrier.Designator, t.timetable())
	st.Log = t.log
	st.Equipment = func(k dcs.Key) (dcs.Equipment, bool) {
		f, ok := t.flightsByNum[k.Flight]
		if !ok {
			return dcs.Equipment{}, false
		}
		// A leg whose divider was moved today has the type with its
		// divider at that row (divider.go).
		typ := f.Equipment
		if _, rows, ok := t.divided.get(f.Carrier, f.Number, k.Board); ok && k.Board == f.From {
			typ = dividerType(f.Equipment, rows)
		}
		return dcs.Equipment{Type: typ, Registration: registrationOf(f), Dest: f.To, Crew: crewFor(f.Equipment)}, true
	}
	t.DCS = st
	t.sortation = map[string]map[string]bool{}
	t.boarded = map[string]int{}
	t.carried = map[string]int{}
	t.cancelled = map[string]cancelMark{}
	t.Gateway.Ground = t
}

// cancelMark is a cancellation the airport has heard: why, and which
// departure, so that the day's end can give the flight back. past says
// that the hour the flight would have landed has gone: the airport has
// let the departure go, and the flight is still closed for sale.
type cancelMark struct {
	reason string
	f      world.Flight
	day    time.Time
	past   bool
}

// CancelFlight is the airport hearing that a flight will not fly: departure
// control closes it, offloading whoever was accepted and pulling their
// bags, and the rest of the day's ground story for it is skipped. A flight
// not yet under control is remembered so its counter never opens.
func (t *Tenant) CancelFlight(ctx context.Context, f world.Flight, day time.Time, reason string) error {
	key := flightKey(f, day)
	t.groundMu.Lock()
	t.cancelled[legKey(key)] = cancelMark{reason: reason, f: f, day: day}
	t.groundMu.Unlock()
	// A cancelled flight is closed for sale at once. Left open, the
	// carrier went on confirming seats on it until its counter would have
	// closed, to passengers whom nobody would move: the queue of bookings
	// to move was made when the cancellation went out.
	t.sales(f, day, "UN")
	// Departure control closes the flight and offloads each passenger whom
	// it had accepted. Their coupons are open again before the passengers
	// are moved: the reissue of a moved passenger's ticket exchanges an
	// open coupon, and leaves one that is checked in.
	c, err := t.DCS.CancelFlight(ctx, key, reason)
	if err == nil {
		t.couponsAt(ctx, key, false, c.Offloaded...)
	}
	// The passengers in the carrier's own book are moved from here. The
	// airport has heard, so the cancellation is final.
	if r := t.desk(); r != nil {
		// The passengers are told first, when the carrier tells them at
		// once: the word of the cancellation comes before a new flight.
		t.tellCancelled(ctx, r, f, day, reason)
		t.enqueueReaccom(r, f, day, reason, "")
	}
	if errors.Is(err, dcs.ErrFlightNotFound) || errors.Is(err, dcs.ErrFlightClosed) {
		return nil
	}
	if err != nil {
		return err
	}
	var firstErr error
	for _, p := range c.Offloaded {
		if err := t.announceBags(ctx, c.Flight, p, "DEL"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// isCancelled reports whether the day has cancelled a flight.
func (t *Tenant) isCancelled(f world.Flight, day time.Time) bool {
	key := flightKey(f, day)
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	m, ok := t.cancelled[legKey(key)]
	return ok && !m.past
}

// NameList implements gateway.Ground: reservations' PNL or ADL arriving at
// the airport, which is this tenant at a different address.
func (t *Tenant) NameList(ctx context.Context, m *pnl.Message, origin typeb.Address) error {
	_, err := t.DCS.ApplyNameList(ctx, m)
	// The airport has taken the message, also when it refused it: the
	// steps of the flight wait for it no more (AwaitList).
	t.listCame(listKey(m.Flight, m.Date, m.Board))
	return err
}

// Baggage implements gateway.Ground. A BSM is check-in telling the sortation
// system a bag exists; this tenant plays the sortation system and remembers
// the tag. A BPM is the sortation system reporting what it loaded; this
// tenant's departure control reconciles it.
func (t *Tenant) Baggage(ctx context.Context, m *baggage.Message, origin typeb.Address) error {
	if m.Outbound == nil {
		return fmt.Errorf("bag message names no flight")
	}
	switch m.Kind {
	case baggage.KindBSM:
		t.bagMessageHome(m)
		key := m.Outbound.Flight + "/" + m.Outbound.Date
		t.groundMu.Lock()
		defer t.groundMu.Unlock()
		tags := t.sortation[key]
		if tags == nil {
			tags = map[string]bool{}
			t.sortation[key] = tags
		}
		for _, tag := range m.Tags {
			for i := 0; i < max(1, tag.Count); i++ {
				n := tag.Number
				if i > 0 && len(n) == 10 {
					var seq int
					fmt.Sscanf(n[4:], "%d", &seq)
					n = fmt.Sprintf("%s%06d", n[:4], seq+i)
				}
				if m.Change == "DEL" {
					delete(tags, n)
				} else {
					tags[n] = true
				}
			}
		}
		return nil
	case baggage.KindBPM:
		_, _, err := t.DCS.ApplyBagReport(ctx, m)
		// Applied or refused, the report is home.
		t.bagMessageHome(m)
		return err
	case baggage.KindBUM:
		// A bag is coming without its passenger: the station it is going
		// to expects it, counted by the flight's destination. The message
		// goes to 2 desks of the carrier, the sortation system where the
		// bag is and the station where it goes, and this tenant is both: a
		// bag is counted 1 time.
		t.groundMu.Lock()
		if t.rushIn[m.Outbound.City] == nil {
			t.rushIn[m.Outbound.City] = map[string]bool{}
		}
		for _, tag := range m.Tags {
			t.rushIn[m.Outbound.City][tag.Number] = true
		}
		t.groundMu.Unlock()
		return nil
	}
	return nil
}

// Departure implements gateway.Ground: departure control output arriving
// at the desk it was addressed to. Final sales come home to reservations
// and are written onto the records; the arrival station's messages are
// counted, which is all a simulated station does with them.
func (t *Tenant) Departure(ctx context.Context, m *dcs.Message, origin typeb.Address) error {
	switch m.Kind {
	case dcs.KindPFS:
		return t.applyFinalSales(ctx, m.PFS)
	default:
		t.groundMu.Lock()
		t.arrivals[m.Kind]++
		t.groundMu.Unlock()
		return nil
	}
}

// applyFinalSales writes what the airport reported onto the bookings:
// a no-show or an offload becomes a remark and an event on the record,
// which is what a reservations system does with a PFS before revenue
// management does the rest.
func (t *Tenant) applyFinalSales(ctx context.Context, m *dcs.PFS) error {
	if m == nil {
		return nil
	}
	var firstErr error
	for _, g := range m.Groups {
		for _, item := range g.Items {
			if item.Category != "NOSHO" && item.Category != "OFFLD" {
				continue
			}
			loc := ""
			for _, e := range item.Name.Elements {
				if strings.HasPrefix(e, ".L/") {
					loc = strings.TrimPrefix(e, ".L/")
				}
			}
			if loc == "" {
				continue
			}
			rec, err := t.Store.GetPNR(ctx, loc)
			if err != nil {
				continue // cancelled since the list went out; nothing to mark
			}
			expected := rec.Version
			rec.UpdatedAt = time.Now().UTC()
			rec.Remarks = append(rec.Remarks, pnr.Remark{Text: fmt.Sprintf("%s %s/%s %s", item.Category, m.Flight, m.Date, m.Board)})
			ev := store.Event{Type: "final_sales", Detail: item.Category + " " + m.Flight + "/" + m.Date, Actor: "dcs", At: time.Now().UTC()}
			if err := t.Store.UpdatePNR(ctx, rec, expected, []store.Event{ev}); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// ArrivalMessages reports how many of each departure control message this
// tenant received as an arrival station or revenue desk.
func (t *Tenant) ArrivalMessages() map[dcs.Kind]int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	out := map[dcs.Kind]int{}
	for k, v := range t.arrivals {
		out[k] = v
	}
	return out
}

// party is one name item's members as departure control holds them.
type party struct {
	key  string
	lead *dcs.Passenger
	pax  []*dcs.Passenger
}

func partiesOf(f *dcs.Flight, status dcs.Status) []party {
	var order []string
	byKey := map[string]*party{}
	for _, p := range f.Passengers {
		if p.Status != status {
			continue
		}
		pt, ok := byKey[p.Party]
		if !ok {
			pt = &party{key: p.Party, lead: p}
			byKey[p.Party] = pt
			order = append(order, p.Party)
		}
		pt.pax = append(pt.pax, p)
	}
	out := make([]party, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out
}

// arrival is when a party turns up at the airport, in minutes before the
// scheduled departure, or false if they never do. It is drawn from the
// party's identity so it is the same on every tick, and it is where the
// synthetic behaviour lives: about 1 party in 11 does not come, more of
// those on fares that can be refunded (tariff.NoShow); a share connect
// off an inbound flight and miss the connection when that flight is late.
func (t *Tenant) arrival(pt party, f world.Flight, day time.Time) (minutesOut int, inbound *dcs.Connection, ok bool) {
	h, inb, comes, connects := t.drawn(pt, f, day)
	if !comes {
		return 0, nil, false // no-show
	}
	// A flight of the party's own booking that was to bring it here was
	// cancelled: the party is not here. The list of the cancelled flight
	// has the party, and what the party is owed is in the sum of that
	// flight (docs/laws.md, C4).
	if t.inboundCancelled != nil {
		for _, e := range t.earlierOf(f, pt.key) {
			if e.f.To == f.From && t.inboundCancelled(e.f, day) {
				t.missedMu.Lock()
				t.missed[pt.key+f.Carrier+f.Number] = Missed{Flight: f, Inbound: e.f, Pax: len(pt.pax), NoFlight: true}
				delete(t.made, pt.key+f.Carrier+f.Number)
				t.missedMu.Unlock()
				return 0, nil, false
			}
		}
	}
	if connects && t.inboundCancelled != nil && t.inboundCancelled(inb, day) {
		// The draw gives the party an arrival that was cancelled, and that
		// arrival is not a flight of its booking: the party was not on it,
		// and does not connect. Until 1 January 2027 such a party was
		// counted as a missed connection, and the passengers of the
		// cancelled flight were counted too.
		connects = false
		t.missedMu.Lock()
		delete(t.made, pt.key+f.Carrier+f.Number)
		t.missedMu.Unlock()
	}
	if connects {
		delay, held := 0, 0
		if t.inboundDelay != nil {
			delay = t.inboundDelay(inb, day)
		}
		if t.departureDelay != nil {
			held = t.departureDelay(f, day)
		}
		gap := f.DepMin - t.inDay(inb.ArrMin)
		if slack := gap - t.connectTime(inb, f); missesConnection(h, slack, delay, held) {
			// Misconnected: they are not on this flight.
			t.missedMu.Lock()
			t.missed[pt.key+f.Carrier+f.Number] = Missed{Flight: f, Inbound: inb, Pax: len(pt.pax), Late: delay, Room: slack + held}
			delete(t.made, pt.key+f.Carrier+f.Number)
			t.missedMu.Unlock()
			return 0, nil, false
		}
		// The party makes the connection. The counter keeps it, as it
		// keeps a party that misses: the law owes a connecting passenger
		// by the delay at the final destination, and the flight that
		// brought the party late owes it the care only.
		t.missedMu.Lock()
		if t.made == nil {
			t.made = map[string]Missed{}
		}
		t.made[pt.key+f.Carrier+f.Number] = Missed{Flight: f, Inbound: inb, Pax: len(pt.pax), Late: delay, Room: gap - t.connectTime(inb, f) + held}
		t.missedMu.Unlock()
		arrives := gap - delay + held // minutes before the departure leaves
		conn := &dcs.Connection{Flight: inb.Carrier + inb.Number, Date: strings.ToUpper(day.Format("02Jan")), Station: f.From, Dest: f.To}
		// A passenger who makes the connection was checked in where the
		// journey began, and is taken at the last wave of the counter at
		// the latest. Returned as under that wave's 46 minutes, a party
		// with a short connection was never accepted and closed as a
		// no-show although it had made the flight.
		return max(min(arrives-10, 170), lastWave), conn, true
	}
	return counterAt(h), nil, true // 46..170 minutes before departure
}

// drawn is what a party's identity gives it for a flight: its own number,
// whether it comes, and the arrival that it connects off when it is one
// of the 14 parties in 100 that connect and the carrier has such an
// arrival. The counter and the operations desk read the same draw.
func (t *Tenant) drawn(pt party, f world.Flight, day time.Time) (h int, inb world.Flight, comes, connects bool) {
	h = hashOf(pt.key + f.Carrier + f.Number + day.Format("0102"))
	class := ""
	if pt.lead != nil {
		class = pt.lead.Class
	}
	if staysAway(h, class) {
		return h, world.Flight{}, false, false
	}
	// A party that does not come for an earlier flight of its booking is
	// not at this airport: that flight was to bring it here. The draw of
	// the earlier flight is the one that its own counter reads. Until 25
	// December 2026 each flight had its own draw and no other, and a
	// party that stayed away from the first flight boarded the second.
	for _, e := range t.earlierOf(f, pt.key) {
		if staysAway(hashOf(pt.key+e.f.Carrier+e.f.Number+day.Format("0102")), e.class) {
			return h, world.Flight{}, false, false
		}
	}
	if h%100 < 14 {
		// Connecting off one of this carrier's own arrivals into f.From.
		inb, connects = t.inboundFor(f, day, h)
	}
	return h, inb, true, connects
}

// staysAway says whether a party booked in a class does not come for the
// flight. The party's own number decides, against the share of its fare's
// travellers who stay away.
func staysAway(h int, class string) bool {
	return (float64((h/13)%10000)+0.5)/10000 < tariff.NoShow(class)
}

// volunteerShare is the share of seated passengers who give up the seat
// for the carrier's offer when it asks. An estimate: with 150 passengers
// seated, 6 take it. Worked out once over the oversold flights of a
// filled US world, which are short of 3.7 seats on average, this share
// finds a volunteer for 91 in 100 of the passengers without a seat: 11
// volunteers for each passenger turned away. Airlines reported 9 to 1 in
// 2012 and 33 to 1 in 2018 (GAO-20-191). A share of 0.06 gives 50 to 1.
const volunteerShare = 0.04

// volunteers says whether a seated passenger takes the carrier's offer.
// An infant on a lap is not asked: it has no seat to give up. Asked like
// the others, 1 infant in 25 became a volunteer and was paid as one.
func volunteers(p *dcs.Passenger, f world.Flight) bool {
	if p.Type == dcs.PaxInfant {
		return false
	}
	h := hashOf(p.Party + fmt.Sprint(p.ID) + f.Number + "offer")
	return (float64((h/7)%1000)+0.5)/1000 < volunteerShare
}

// Denied is one passenger denied boarding today: the flight, the class
// booked, whether the passenger agreed, and the cause.
type Denied struct {
	Flight    world.Flight
	Class     string
	Voluntary bool
	Cause     dcs.Oversale
}

// Denied is the passengers denied boarding today.
func (t *Tenant) Denied() []Denied {
	t.missedMu.Lock()
	defer t.missedMu.Unlock()
	return append([]Denied(nil), t.denied...)
}

func (t *Tenant) noteDenied(f world.Flight, p *dcs.Passenger) {
	if p.Type == dcs.PaxInfant {
		// An infant on a lap held no seat. It does not fly when its adult
		// does not, and nothing is owed to it.
		return
	}
	t.missedMu.Lock()
	t.denied = append(t.denied, Denied{Flight: f, Class: p.Class, Voluntary: p.Volunteer, Cause: p.Oversale})
	t.missedMu.Unlock()
}

// lastWave is the last wave of the counter, in minutes before departure.
const lastWave = 46

// minimumConnection is the minutes a connection needs at a station whose
// own time is not known here.
const minimumConnection = 45

// connectTime is the least time a passenger needs between two flights:
// the station's minimum connecting time, where the world has told the
// carrier what it is.
func (t *Tenant) connectTime(in, out world.Flight) int {
	if t.connect != nil {
		if m := t.connect(in, out); m > 0 {
			return m
		}
	}
	return minimumConnection
}

// missesConnection says whether a passenger misses a connection that was
// scheduled with slack minutes over the minimum connecting time, when
// the inbound flight is late by inbound minutes and the outbound leaves
// late by outbound. The chance is the curve of internal/airport; the
// passenger's own number decides which side of it they fall, so the
// answer is the same every time it is asked.
func missesConnection(h, slack, inbound, outbound int) bool {
	return (float64((h/7)%1000)+0.5)/1000 < airport.Misconnect(slack, inbound, outbound)
}

// Missed is one party that missed a connection today: the departure it
// was booked on, the arrival that brought it in late, and how many
// passengers it is.
type Missed struct {
	Flight, Inbound world.Flight
	Pax             int
	// Late is the minutes by which the arrival was late when the counter
	// counted the party. Room is the minutes that the connection had over
	// the minimum connecting time, with the minutes by which the
	// departure left late. NoFlight says the arrival was cancelled.
	Late, Room int
	NoFlight   bool
}

// HadTheTime says the party had the minimum connecting time and missed
// the departure: the arrival flew, and was not later than the room of
// the connection. No flight of the booking is then the cause.
func (m Missed) HadTheTime() bool { return !m.NoFlight && m.Late <= m.Room }

// Misconnected is the passengers who missed a connection onto one of
// this carrier's departures today because their inbound flight was late.
func (t *Tenant) Misconnected() int {
	n := 0
	for _, m := range t.Missed() {
		n += m.Pax
	}
	return n
}

// Made is the parties that made a connection today: the departure, the
// arrival that brought the party, and how late that arrival was when the
// counter last counted the party.
func (t *Tenant) Made() []Missed {
	t.missedMu.Lock()
	defer t.missedMu.Unlock()
	out := make([]Missed, 0, len(t.made))
	for _, m := range t.made {
		out = append(out, m)
	}
	return out
}

// Missed is the parties that missed a connection today.
func (t *Tenant) Missed() []Missed {
	t.missedMu.Lock()
	defer t.missedMu.Unlock()
	out := make([]Missed, 0, len(t.missed))
	for _, m := range t.missed {
		out = append(out, m)
	}
	return out
}

// LateConnection is one party that misses a departure as the day stands,
// because its inbound flight lands late.
type LateConnection struct {
	Inbound world.Flight
	Pax     int
	// Late is the minutes by which the inbound flight lands late, and
	// Room the minutes that the connection has over the minimum
	// connecting time as the day stands (Missed).
	Late, Room int
	// Wait is the least number of minutes that the departure must leave
	// later than the day has it for the party to make it. It is 0 when no
	// wait within the bound brings the party.
	Wait int
}

// LateConnections is the parties on a departure's list that the counter
// has not accepted and that miss the departure because their inbound
// flight is late. It reads the draw that the counter reads, with the
// delays of the day as it stands, so a departure that waits the minutes
// given here has the party at its counter. It gives nothing for a flight
// whose counter has closed.
func (t *Tenant) LateConnections(f world.Flight, day time.Time, bound int) ([]LateConnection, error) {
	if t.isCancelled(f, day) {
		return nil, nil
	}
	fl, err := t.DCS.Flight(flightKey(f, day))
	if err != nil {
		return nil, err
	}
	if fl.State != dcs.StateOpen {
		return nil, nil
	}
	return t.lateConnections(partiesOf(fl, dcs.StatusListed), f, day, bound), nil
}

func (t *Tenant) lateConnections(parties []party, f world.Flight, day time.Time, bound int) []LateConnection {
	var out []LateConnection
	for _, pt := range parties {
		h, inb, comes, connects := t.drawn(pt, f, day)
		if !comes || !connects || (t.inboundCancelled != nil && t.inboundCancelled(inb, day)) {
			// The party stays away, or it does not connect. A party off a
			// cancelled flight is not on its way, and no wait brings it.
			continue
		}
		delay, held := 0, 0
		if t.inboundDelay != nil {
			delay = t.inboundDelay(inb, day)
		}
		if t.departureDelay != nil {
			held = t.departureDelay(f, day)
		}
		slack := f.DepMin - t.inDay(inb.ArrMin) - t.connectTime(inb, f)
		if !missesConnection(h, slack, delay, held) {
			continue
		}
		out = append(out, LateConnection{Inbound: inb, Pax: len(pt.pax), Late: delay, Room: slack + held, Wait: leastWait(h, slack, delay, held, bound)})
	}
	return out
}

// leastWait is the least number of minutes, from 1 to bound, that a
// departure must leave later for a passenger to make a connection that
// the passenger misses now. It is 0 when bound minutes are too few. The
// passenger's own number h and the curve of missesConnection decide, so
// the answer agrees with the counter's.
func leastWait(h, slack, inbound, outbound, bound int) int {
	for k := 1; k <= bound; k++ {
		if !missesConnection(h, slack, inbound, outbound+k) {
			return k
		}
	}
	return 0
}

// NewDay starts the counts that are a day's over: the bag office's
// files, the missed connections and the denied boardings. The day that ended has been closed
// into the carrier's book with them.
//
// A cancellation is a day's too. The flight that was cancelled is let
// go, and the next day's flight of the same number is for sale again and
// is the new day's plan's to fly or to cancel. The world flies the same
// date each day, so the 2 flights have the same key, and a cancellation
// that outlived its day closed the next day's flight with no check-in.
func (t *Tenant) NewDay() {
	// An analyst's hold on a class or on a cabin is for one departure.
	// The date is sold again from here, and the holds go with the day
	// they were set in. A cancellation ends with its day too: its
	// classes are given back with the rest.
	if t.Inventory != nil {
		t.Inventory.LiftAll()
	}
	// The key of a flight at the airport is the same each day: the
	// parties that were taken off yesterday's flight are not off today's.
	t.offMu.Lock()
	t.off = nil
	t.offMu.Unlock()
	t.groundMu.Lock()
	t.advisories = nil
	t.couponCount = CouponCounts{}
	t.noShowCount = NoShowCounts{}
	t.tracing = Tracing{}
	t.carried = map[string]int{}
	t.extras, t.extraUnits = map[string]int64{}, map[string]int{}
	t.cabinMoves, t.upSold = nil, 0
	lifted := t.cancelled
	t.cancelled = map[string]cancelMark{}
	t.groundMu.Unlock()
	t.resetReaccom()
	t.missedMu.Lock()
	t.missed = map[string]Missed{}
	t.made = map[string]Missed{}
	t.denied = nil
	t.missedMu.Unlock()
	for _, m := range lifted {
		if !m.past {
			// Still held at midnight: a flight that would have landed
			// after it. One let go earlier has nothing left here, and
			// what is under its key now is the next flight's.
			t.Forget(context.Background(), m.f, m.day)
		}
		t.sales(m.f, m.day, "")
	}
}

// inboundFor picks one of the carrier's arrivals into f.From that a
// passenger could plausibly connect from: landing between five hours and
// forty-five minutes before f departs. The arrival is a flight of its
// day: one that lands after midnight left the day before, and the
// schedule has it on that day.
func (t *Tenant) inboundFor(f world.Flight, day time.Time, h int) (world.Flight, bool) {
	var cands []world.Flight
	wd, counts := t.weekdayOf(day)
	for _, g := range t.timetable() {
		if g.To != f.From || g.Carrier != f.Carrier {
			continue
		}
		if counts && !g.Flies(daysOn(wd, -t.daysAfter(g.ArrMin))) {
			continue
		}
		gap := f.DepMin - t.inDay(g.ArrMin)
		if gap >= t.connectTime(g, f) && gap <= 300 {
			cands = append(cands, g)
		}
	}
	if len(cands) == 0 {
		return world.Flight{}, false
	}
	return cands[(h/1000)%len(cands)], true
}

// onwardFor picks a same-carrier departure from f.To that a passenger could
// connect to, or nothing.
func (t *Tenant) onwardFor(f world.Flight, day time.Time, h int) *dcs.Connection {
	if (h/3)%100 >= 18 {
		return nil
	}
	arr := t.inDay(f.ArrMin)
	wd, counts := t.weekdayOf(day)
	fits := func(g world.Flight) bool {
		if g.From != f.To {
			return false
		}
		// The onward flight leaves on the day that f lands, or on the day
		// after when it leaves at an earlier minute than f lands. The
		// schedule has it on that day.
		after := t.daysAfter(f.ArrMin)
		gap := g.DepMin - arr
		if gap < 0 {
			gap += 1440
			after++
		}
		if counts && !g.Flies(daysOn(wd, after)) {
			return false
		}
		return gap >= minimumConnection && gap <= 300
	}
	var own, other []world.Flight
	for _, g := range t.timetable() {
		if g.Carrier == f.Carrier && fits(g) {
			own = append(own, g)
		}
	}
	if t.interline != nil {
		for _, g := range t.interline(f) {
			if g.Carrier != f.Carrier && fits(g) {
				other = append(other, g)
			}
		}
	}
	// One connection in four crosses carriers when a partner's flight fits:
	// those are the ones the IATCI dialogue exists for.
	cands := own
	if len(other) > 0 && ((h/11)%4 == 0 || len(own) == 0) {
		cands = other
	}
	if len(cands) == 0 {
		return nil
	}
	g := cands[(h/7)%len(cands)]
	c := &dcs.Connection{Flight: g.Carrier + g.Number, Date: strings.ToUpper(day.Format("02Jan")), Station: f.To, Dest: g.To, Class: "Y"}
	if g.Carrier != f.Carrier {
		c.Carrier = g.Carrier
	}
	return c
}

// throughPending is a through check-in request awaiting the other carrier's
// answer, keyed by the passenger reference the request carried.
type throughPending struct {
	key dcs.Key
	pid int
}

// ThroughCheck asks the other carrier's departure control to check the
// party's connecting passengers in on its flight: the delivering side of
// IATCI. The request goes to the network addressed to the receiving carrier;
// the answer arrives as a DCRCKA and lands in onThroughCheckIn.
func (t *Tenant) ThroughCheck(ctx context.Context, f world.Flight, day time.Time, key dcs.Key, fl *dcs.Flight, pax []*dcs.Passenger) error {
	byCarrier := map[string][]*dcs.Passenger{}
	for _, p := range pax {
		if p.Onward != nil && p.Onward.Carrier != "" && p.Onward.Carrier != t.Carrier.Designator {
			byCarrier[p.Onward.Carrier] = append(byCarrier[p.Onward.Carrier], p)
		}
	}
	var firstErr error
	for carrier, ps := range byCarrier {
		on := ps[0].Onward
		req := &iatci.CheckInRequest{
			Requestor: t.Carrier.Designator, RequestorStation: f.From,
			Inbound:  iatci.Flight{Carrier: f.Carrier, Number: f.Number, Date: day.Add(time.Duration(f.DepMin) * time.Minute), Arrives: day.Add(time.Duration(f.ArrMin) * time.Minute), Board: f.From, Off: f.To},
			Outbound: iatci.Flight{Carrier: carrier, Number: strings.TrimPrefix(on.Flight, carrier), Date: day, Board: on.Station, Off: on.Dest},
		}
		for _, p := range ps {
			ref := fmt.Sprintf("%d", p.ID)
			ip := iatci.Passenger{Ref: ref, Surname: p.Surname, Given: p.Given, Type: "A", Locator: p.Locator, Class: on.Class, Pieces: len(p.Bags)}
			if p.Type == dcs.PaxChild {
				ip.Type = "C"
			}
			for _, b := range p.Bags {
				ip.Weight += b.Weight
				ip.Tags = append(ip.Tags, iatci.Tag{Carrier: t.Carrier.Designator, Serial: b.Tag, Count: 1, Dest: on.Dest})
			}
			for _, ssr := range p.SSRs {
				ip.SSRs = append(ip.SSRs, ssr.Code)
			}
			req.Passengers = append(req.Passengers, ip)
			t.pendingMu.Lock()
			t.pendingThrough[carrier+"/"+ref] = throughPending{key: key, pid: p.ID}
			t.pendingMu.Unlock()
		}
		peer := &gateway.Peer{Name: "net", Carrier: carrier, Format: store.FormatEDIFACT}
		if err := t.Gateway.RequestThroughCheckIn(ctx, peer, req); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// onThroughCheckIn hears the receiving carrier's answer and writes the seat
// or the refusal onto the passenger's connection, so the manifest and the
// transfer message carry it.
func (t *Tenant) onThroughCheckIn(ctx context.Context, peer *gateway.Peer, res *iatci.CheckInResponse) {
	for _, r := range res.Passengers {
		t.pendingMu.Lock()
		pend, ok := t.pendingThrough[res.Flight.Carrier+"/"+r.Ref]
		if ok {
			delete(t.pendingThrough, res.Flight.Carrier+"/"+r.Ref)
		}
		t.pendingMu.Unlock()
		if !ok {
			continue
		}
		refused := ""
		if r.Status != "" && r.Status != "H" {
			refused = "refused"
			if len(r.Errors) > 0 {
				refused = strings.ToLower(r.Errors[0].Text)
				if refused == "" {
					refused = "code " + r.Errors[0].Code
				}
			}
		}
		if err := t.DCS.RecordOnward(ctx, pend.key, pend.pid, r.Seat, r.Sequence, refused); err != nil {
			t.log.Debug("through check-in answer not recorded", "flight", pend.key.Flight, "pid", pend.pid, "err", err)
		}
	}
}

// international reports whether a flight crosses a border, where the
// world has told the carrier each airport's country.
func (t *Tenant) international(f world.Flight) bool {
	if t.countryOf == nil {
		return false
	}
	a, b := t.countryOf(f.From), t.countryOf(f.To)
	return a != "" && b != "" && a != b
}

// sellExtras counts what the passengers who flew bought beside the seat:
// their bags at the carrier's price for them, a seat, and what they took
// on board (internal/extras). It is counted at the door, for the
// passengers who boarded. A flight that does not fly sells nothing, and a
// passenger who does not come or is turned away buys nothing: the law
// has the fee for a service not provided refunded (14 CFR 260.4).
func (t *Tenant) sellExtras(leg world.Flight, fl *dcs.Flight) {
	sold, units := extrasWith(leg, fl, t.international(leg), func(p *dcs.Passenger) (brand.Brand, bool) { return t.brandFor(leg, p) })
	t.groundMu.Lock()
	if t.extras == nil {
		t.extras, t.extraUnits = map[string]int64{}, map[string]int{}
	}
	for code, cents := range sold {
		t.extras[code] += cents
		t.extraUnits[code] += units[code]
	}
	t.groundMu.Unlock()
}

// extrasOf is what the passengers who boarded a flight bought beside the
// seat, in cents and in units by service. A passenger who came off a
// connecting flight paid for the bags where the journey began.
func extrasOf(leg world.Flight, fl *dcs.Flight, intl bool) (sold map[string]int64, units map[string]int) {
	return extrasWith(leg, fl, intl, nil)
}

// extrasWith is extrasOf where a passenger's fare can have a brand.
// brandOf gives the brand. What the brand includes is not sold to the
// passenger: its bags, and boarding first. A passenger whose brand has no
// seat in its price pays for a seat when the booking asked for one, with
// the request that the name list carries (brand.SeatRequest).
func extrasWith(leg world.Flight, fl *dcs.Flight, intl bool, brandOf func(p *dcs.Passenger) (brand.Brand, bool)) (sold map[string]int64, units map[string]int) {
	menu := extras.For(leg.Carrier)
	minutes := leg.BlockMin
	if minutes <= 0 {
		minutes = leg.ArrMin - leg.DepMin
	}
	sold, units = map[string]int64{}, map[string]int{}
	for _, p := range fl.Passengers {
		// An infant on a lap buys nothing: it has no seat to choose and
		// no fare of its own. The figures for extras are fitted on a day
		// that is sold by the seat.
		if p.Status != dcs.StatusBoarded || p.Type == dcs.PaxInfant {
			continue
		}
		cabin := p.Compartment
		if fl.Cabin != nil {
			cabin = fl.Cabin.CompartmentFor(p.Class)
		}
		bags := 0
		for _, b := range p.Bags {
			if !b.Offloaded {
				bags++
			}
		}
		who := extras.Passenger{Class: p.Class, Cabin: cabin, KM: leg.KM, Minutes: minutes, International: intl,
			Bags: bags, Continuing: p.Inbound != nil}
		if brandOf != nil {
			if b, ok := brandOf(p); ok {
				who.Branded, who.NoSeat, who.FreeBags, who.Priority = true, b.NoSeat, b.Bags, b.Priority
				for _, s := range p.SSRs {
					who.SeatAsked = who.SeatAsked || s.Code == brand.SeatRequest
				}
			}
		}
		for _, s := range menu.Buy(who, uint64(hashOf(p.Party+"/"+p.Surname+"/"+p.Given+"/"+fl.Flight+"/"+fmt.Sprint(p.ID)))) {
			sold[s.Code] += s.Cents
			units[s.Code] += s.Units
		}
	}
	return sold, units
}

// Extras is what the day's passengers bought beside the seat, in cents
// by service, and how many of each.
func (t *Tenant) Extras() (cents map[string]int64, units map[string]int) {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	cents, units = map[string]int64{}, map[string]int{}
	for k, v := range t.extras {
		cents[k] = v
	}
	for k, v := range t.extraUnits {
		units[k] = v
	}
	return cents, units
}

// CheckIn is one wave of the counter: every listed party that has arrived
// by now and has not yet been accepted is checked in, seated, tagged, and
// its bags announced to the sortation system.
func (t *Tenant) CheckIn(ctx context.Context, f world.Flight, day time.Time, minutesOut int) error {
	if t.isCancelled(f, day) {
		return nil
	}
	t.AwaitList(ctx, f, day)
	key := flightKey(f, day)
	fl, err := t.DCS.Flight(key)
	if err != nil {
		return err
	}
	if fl.State != dcs.StateOpen {
		return nil
	}
	var firstErr error
	for _, pt := range partiesOf(fl, dcs.StatusListed) {
		at, inbound, arrives := t.arrival(pt, f, day)
		if !arrives || at < minutesOut {
			continue
		}
		h := hashOf(pt.key + f.Carrier + f.Number)
		req := dcs.AcceptRequest{
			Locator: pt.lead.Locator, Surname: pt.lead.Surname,
			Bags: extras.For(f.Carrier).Bags(uint64(h)), Onward: t.onwardFor(f, day, h), Inbound: inbound,
		}
		if pt.lead.Locator == "" {
			req.PassengerID = pt.lead.ID
		}
		// A party that the carrier has taken off the flight is not
		// accepted, whether the amendment list has come or not (takenOff).
		t.offMu.Lock()
		if t.off[offKey(key, pt.key)] {
			t.offMu.Unlock()
			continue
		}
		acc, err := t.DCS.Accept(ctx, key, req)
		t.offMu.Unlock()
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		// A party that is here did not miss the flight. An earlier wave
		// may have judged that it would, before the flight was held.
		t.missedMu.Lock()
		delete(t.missed, pt.key+f.Carrier+f.Number)
		t.missedMu.Unlock()
		if len(acc.Passengers) > 0 && acc.Passengers[0].Status != dcs.StatusAccepted {
			// The cabin is full and the party waits for seats with a claim
			// to them. Its bags are held until it has them.
			continue
		}
		// The party is accepted: its coupons are checked in.
		t.couponsAt(ctx, key, false, acc.Passengers...)
		if len(acc.Tags) > 0 {
			if err := t.announceBags(ctx, acc.Flight, acc.Passengers[0], ""); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if req.Onward != nil && req.Onward.Carrier != "" {
			if err := t.ThroughCheck(ctx, f, day, key, acc.Flight, acc.Passengers); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	// One flight in a hundred has somebody at the counter the list never
	// carried: a ticket and no record. That is what NOREC is for.
	if minutesOut == 90 && hashOf(f.Carrier+f.Number+day.Format("0102"))%100 == 0 {
		g := dcs.GoShow{Surname: "GOSHOW", Given: fmt.Sprintf("PAX%02dMR", hashOf(f.Number)%100), Class: "Y", Bags: []int{15}}
		if acc, err := t.DCS.AcceptGoShow(ctx, key, g); err == nil && len(acc.Tags) > 0 && acc.Passengers[0].Status == dcs.StatusAccepted {
			_ = t.announceBags(ctx, acc.Flight, acc.Passengers[0], "")
		}
	}
	return firstErr
}

// announceBags sends the BSM for one passenger's bags to the sortation
// system at the departure airport.
func (t *Tenant) announceBags(ctx context.Context, fl *dcs.Flight, p *dcs.Passenger, change string) error {
	if len(p.Bags) == 0 {
		return nil
	}
	m := t.DCS.BSMFor(fl, p, change)
	text, err := baggage.Build(m)
	if err != nil {
		return err
	}
	// The count is made before the message goes: it can be home before
	// the send returns.
	wk, counted := wireOf(m)
	n := bagTags(m)
	if change == "DEL" {
		n = -n
	}
	if counted {
		t.onWire(wk, true, func(w *wire) { w.announced += n })
	}
	if err := t.sendTypeBFrom(ctx, t.stationAddress(fl.Board, deptCheckIn), []string{t.stationAddress(fl.Board, deptBaggage)}, text, "BSM"); err != nil {
		if counted {
			t.onWire(wk, false, func(w *wire) { w.announced -= n })
		}
		return err
	}
	return nil
}

// OnAccept is the console hook: an agent's acceptance announces bags the
// same way the wave does.
func (t *Tenant) OnAccept(ctx context.Context, acc *dcs.Acceptance) {
	if acc == nil || len(acc.Passengers) == 0 {
		return
	}
	// A passenger whom the agent accepted has a coupon that is checked
	// in. One who waits for a seat keeps an open coupon.
	t.couponsAt(ctx, acc.Flight.Key, false, acc.Passengers...)
	if len(acc.Tags) == 0 {
		return
	}
	if err := t.announceBags(ctx, acc.Flight, acc.Passengers[0], ""); err != nil {
		t.log.Debug("bsm not sent", "err", err)
	}
}

// OnOffload is the console hook: an offloaded passenger's bags must come off.
func (t *Tenant) OnOffload(ctx context.Context, fl *dcs.Flight, p *dcs.Passenger) {
	// The coupon of a passenger whom the agent took off is open again.
	t.couponsAt(ctx, fl.Key, false, p)
	if err := t.announceBags(ctx, fl, p, "DEL"); err != nil {
		t.log.Debug("bsm del not sent", "err", err)
	}
}

// CloseCheckIn closes the counter; standbys clear into whatever is left,
// the booked passengers who wait for a seat first. If some of those
// still wait, the agent asks for volunteers.
func (t *Tenant) CloseCheckIn(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) {
		return nil
	}
	t.AwaitList(ctx, f, day)
	key := flightKey(f, day)
	fl, cleared, err := t.DCS.CloseCheckIn(ctx, key)
	if err != nil {
		return err
	}
	for _, p := range cleared {
		if aerr := t.announceBags(ctx, fl, p, ""); aerr != nil && err == nil {
			err = aerr
		}
	}
	if serr := t.solicit(ctx, f, key, fl); serr != nil && err == nil {
		err = serr
	}
	// The seats in front that are still free are sold at check-in and
	// given to the members with standing (cabins.go, loyalty.go).
	t.frontSeats(ctx, f, day, key)
	return err
}

// solicit asks the seated passengers, in the order they checked in, to
// give up their seats while booked passengers wait for one. Each who
// agrees is a denied boarding by agreement. Their seat goes to the
// passenger who has waited longest, and their bags come off.
func (t *Tenant) solicit(ctx context.Context, f world.Flight, key dcs.Key, fl *dcs.Flight) error {
	waiting := fl.Counts().Waiting
	var firstErr error
	for _, p := range fl.Passengers {
		if waiting <= 0 {
			break
		}
		if p.Status != dcs.StatusAccepted || !volunteers(p, f) {
			continue
		}
		v, err := t.DCS.Volunteer(ctx, key, p.ID)
		if errors.Is(err, dcs.ErrNotOversold) {
			break
		}
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		t.noteDenied(f, v.Volunteer)
		if err := t.announceBags(ctx, v.Flight, v.Volunteer, "DEL"); err != nil && firstErr == nil {
			firstErr = err
		}
		// An infant on the volunteer's lap came off with them.
		for _, in := range v.With {
			if err := t.announceBags(ctx, v.Flight, in, "DEL"); err != nil && firstErr == nil {
				firstErr = err
			}
		}
		if v.Seated != nil {
			waiting--
			if err := t.announceBags(ctx, v.Flight, v.Seated, ""); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

// Board is one wave of the gate: every accepted passenger whose turn has
// come walks on. One in a few hundred never does.
func (t *Tenant) Board(ctx context.Context, f world.Flight, day time.Time, minutesOut int) error {
	if t.isCancelled(f, day) {
		return nil
	}
	t.AwaitList(ctx, f, day)
	key := flightKey(f, day)
	fl, err := t.DCS.Flight(key)
	if err != nil {
		return err
	}
	if fl.State == dcs.StateClosed {
		return nil
	}
	var firstErr error
	var boarded []*dcs.Passenger
	for _, p := range fl.Passengers {
		if p.Status != dcs.StatusAccepted {
			continue
		}
		h := hashOf(p.Party + fmt.Sprint(p.ID) + f.Number)
		if (h/17)%300 == 0 {
			continue // gate no-show: at the bar, on the phone, gone
		}
		at := 14 + (h/11)%22 // boards 14..35 minutes before departure
		if at < minutesOut {
			continue
		}
		on, err := t.DCS.Board(ctx, key, p.ID)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		boarded = append(boarded, on)
	}
	// The coupons of the passengers of this wave are lifted, with 1 write
	// for each booking.
	t.couponsAt(ctx, key, false, boarded...)
	return firstErr
}

// ReportBags is the sortation system's word: everything it was told about
// and not told to pull is on board. It goes to check-in as a BPM, and
// departure control reconciles it against the manifest.
func (t *Tenant) ReportBags(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) {
		return nil
	}
	key := flightKey(f, day)
	// The sortation system reports when it has heard of each bag that
	// check-in told it of (wire.go).
	t.awaitWire(ctx, key, holdMayReport)
	t.groundMu.Lock()
	tags := t.sortation[key.Flight+"/"+key.Date]
	var list []string
	for tag := range tags {
		list = append(list, tag)
	}
	delete(t.sortation, key.Flight+"/"+key.Date)
	t.groundMu.Unlock()
	// A flight that is over a weight limit leaves bags behind
	// (dispatch.go): the last tags are not loaded.
	sortStrings(list)
	list = list[:len(list)-t.bagsToLeave(f, day, len(list))]
	t.onWire(wireKey(key.Flight, key.Date, key.Board), true, func(w *wire) { w.reported, w.made = len(list), true })
	if len(list) == 0 {
		return nil
	}
	// A message carries sixty lines; forty tags to a BPM keeps it legal.
	for i := 0; i < len(list); i += 40 {
		end := min(i+40, len(list))
		m := &baggage.Message{
			Kind: baggage.KindBPM, Version: "1L" + f.From,
			Outbound: &baggage.FlightLeg{Flight: key.Flight, Date: key.Date, City: f.To},
		}
		for _, tag := range list[i:end] {
			m.Tags = append(m.Tags, baggage.Tag{Number: tag, Count: 1})
		}
		text, err := baggage.Build(m)
		if err != nil {
			return err
		}
		if err := t.sendTypeBFrom(ctx, t.stationAddress(f.From, deptBaggage), []string{t.stationAddress(f.From, deptCheckIn)}, text, "BPM"); err != nil {
			return err
		}
	}
	return nil
}

// holdReported says the report of the hold of a departure is complete:
// the sortation system has made it, with or without a bag in it, and
// departure control has each tag of it.
func (t *Tenant) holdReported(key dcs.Key) bool {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	w := t.wires[wireKey(key.Flight, key.Date, key.Board)]
	return w != nil && w.made && w.applied >= w.reported
}

// fuelFor is the flight plan's fuel by type and block time: a burn rate
// times the trip, a reserve on top. Load control needs a number; this is
// the number a dispatcher would hand over.
func fuelFor(f world.Flight) dcs.FuelPlan {
	rate := map[string]int{"AT7": 650, "320": 2500, "321": 2900, "789": 5600, "77W": 7600}[f.Equipment]
	if rate == 0 {
		rate = 2500
	}
	trip := rate * f.BlockMin / 60
	return dcs.FuelPlan{Trip: trip, TakeOff: trip*13/10 + rate/4}
}

// cargoFor is the dead load a flight carries besides bags.
func cargoFor(f world.Flight, h int) (cargo, mail int) {
	switch f.Equipment {
	case "789", "77W":
		return 1500 + h%6000, h / 7 % 400
	case "AT7":
		return h % 120, 0
	default:
		return h % 900, h / 7 % 60
	}
}

// Close is the door closing: departure control finalises the flight and
// this tenant transmits what it produced, each message to the desk that
// reads it.
func (t *Tenant) Close(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) {
		return nil
	}
	t.AwaitList(ctx, f, day)
	key := flightKey(f, day)
	// The door closes when the hold's report is home (wire.go). A
	// departure with no bag announced has no report to wait for.
	t.awaitWire(ctx, key, doorMayClose)
	defer func() {
		t.groundMu.Lock()
		delete(t.wires, wireKey(key.Flight, key.Date, key.Board))
		t.groundMu.Unlock()
	}()
	h := hashOf(f.Carrier + f.Number + day.Format("0102"))
	cargo, mail := cargoFor(f, h)
	// The door does not close over a loaded bag whose passenger is not on
	// board: reconciliation names them, sortation is told to pull each
	// (BSM DEL), and the door closes on the second try with the hold
	// matching the cabin.
	opts := dcs.CloseOptions{Fuel: fuelFor(f), Cargo: cargo, Mail: mail, Force: true, RequireReconciled: true}
	// When the report of the hold is home (ReportBags), a bag of a
	// passenger on board that is not in it was left behind, and the
	// loadsheet does not weigh it. When the report was lost on its way,
	// the loadsheet weighs each checked bag.
	opts.HoldReported = t.holdReported(key)
	if r, ok := t.releaseOf(f, day); ok {
		// The fuel of the dispatch release, and the cargo that it leaves.
		opts.Fuel, opts.Cargo = r.Fuel, max(0, cargo-r.CargoLeft)
	}
	cl, err := t.DCS.CloseFlight(ctx, key, opts)
	var ue *dcs.UnreconciledError
	if errors.As(err, &ue) {
		t.pullBags(ctx, key, ue.Bags)
		opts.RequireReconciled = false
		cl, err = t.DCS.CloseFlight(ctx, key, opts)
	}
	if err != nil {
		return err
	}
	err = t.SendClosure(ctx, cl)
	// And the same state its PNR push at departure: the records as booked,
	// now with the seat, sequence and bags the door gave each traveller.
	if perr := t.sendPNRGOV(ctx, f, day, cl.Flight); perr != nil && err == nil {
		err = perr
	}
	// The bags the hold never reported follow on the next flight over the
	// sector: sortation is told to load them on it and the arrival station
	// is told to expect a bag without its passenger (a BUM), which is what
	// a bag office reunites from.
	if rerr := t.rushBags(ctx, f, day, cl.Flight); rerr != nil && err == nil {
		err = rerr
	}
	return err
}

// rushBags sends a closed flight's short-shipped bags on the carrier's next
// flight over the same sector today. Without one, the bags wait for
// tomorrow and the panel says so.
func (t *Tenant) rushBags(ctx context.Context, f world.Flight, day time.Time, fl *dcs.Flight) error {
	if fl == nil || fl.Reconciliation == nil || len(fl.Reconciliation.NotLoaded) == 0 {
		return nil
	}
	short := fl.Reconciliation.NotLoaded
	key := dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}
	bags := make([]shortBag, 0, len(short))
	for _, b := range short {
		bags = append(bags, shortBag{tag: b.Tag, surname: b.Surname, ex: key})
	}
	next, ok := t.rushFlight(f, day)
	if ok && t.rushDecision != nil && !t.rushDecision(ctx, f, day, len(short)) {
		ok = false
	}
	if !ok {
		t.recordShort(f, day, nil, bags)
		t.groundMu.Lock()
		t.rushed[key] = fmt.Sprintf("%d short-shipped, no later flight today: held for tomorrow", len(short))
		t.groundMu.Unlock()
		return nil
	}
	t.recordShort(f, day, &next, bags)
	wire := strings.ToUpper(day.Format("02Jan"))
	var firstErr error
	for _, b := range short {
		m := &baggage.Message{Kind: baggage.KindBUM, Version: "1" + f.From,
			Outbound: &baggage.FlightLeg{Flight: next.Carrier + next.Number, Date: wire, City: f.To},
			Tags:     []baggage.Tag{{Number: b.Tag, Count: 1}}, Surname: b.Surname,
			Elements: []string{".X/RUSH EX " + fl.Flight}}
		text, err := baggage.Build(m)
		if err != nil {
			return err
		}
		// Sortation loads it on the rush flight; the arrival station expects it.
		if err := t.sendTypeBFrom(ctx, t.stationAddress(f.From, deptCheckIn),
			[]string{t.stationAddress(f.From, deptBaggage), t.stationAddress(f.To, deptBaggage)}, text, "BUM"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	t.groundMu.Lock()
	t.rushed[key] = fmt.Sprintf("%d short-shipped, rushed on %s%s", len(short), next.Carrier, strings.TrimLeft(next.Number, "0"))
	t.groundMu.Unlock()
	t.log.Info("bags rushed", "flight", fl.Flight, "board", fl.Board, "bags", len(short), "on", next.Carrier+next.Number)
	return firstErr
}

// rushFlightFor is the carrier's next departure over the same sector after
// the flight given, today.
func rushFlightFor(flights []world.Flight, f world.Flight) (world.Flight, bool) {
	var best world.Flight
	found := false
	for _, g := range flights {
		if g.From != f.From || g.To != f.To || g.DepMin <= f.DepMin || g.Carrier != f.Carrier {
			continue
		}
		if !found || g.DepMin < best.DepMin {
			best, found = g, true
		}
	}
	return best, found
}

func (t *Tenant) rushedFor(fl *dcs.Flight) string {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.rushed[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}]
}

// RushExpected is how many unaccompanied bags a station has been told to
// expect.
func (t *Tenant) RushExpected(station string) int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return len(t.rushIn[station])
}

// SendClosure transmits a closure's messages. It is also the console's
// OnClose hook, so an agent closing a flight by hand sends the same set.
func (t *Tenant) SendClosure(ctx context.Context, cl *dcs.Closure) error {
	fl := cl.Flight
	leg, known := t.legOf(fl.Flight, fl.Board)
	tally := fl.Tally()
	// The door's count says who came only when the airport had the whole
	// list and its counter opened. A world that starts after a flight's
	// check-in hours, or that is still writing the day's bookings when
	// the name list goes, closes the flight on part of its passengers or
	// on none. Such a flight is not counted as flown that empty, and the
	// record of who came does not take it.
	whole := known && cl.Counts.Boarded > 0 && t.listedAll(leg, fl, tally)
	t.groundMu.Lock()
	t.boarded[legKey(fl.Key)] = cl.Counts.Boarded
	if t.carried != nil && whole {
		t.carried[fl.Flight+"/"+fl.Date+"/"+fl.Board] = inSeats(fl)
	}
	t.groundMu.Unlock()

	// The door is closed and the flight leaves: the coupon of each
	// passenger on board is flown, and the coupon of a passenger who was
	// accepted and did not fly is open again.
	t.doorCoupons(ctx, fl)
	// The passengers who did not come lose the later flights of their
	// bookings (noshow.go). A flight that closed on part of its list has
	// no word of who came.
	if whole {
		t.noShows(ctx, leg, fl, cl.Offloaded)
	}

	var firstErr error
	checkIn, loadControl := t.stationAddress(fl.Board, deptCheckIn), t.stationAddress(fl.Board, deptLoad)
	send := func(from string, addrs []string, texts []string, kind string) {
		for _, text := range texts {
			if text == "" {
				continue
			}
			if err := t.sendTypeBFrom(ctx, from, addrs, text, kind); err != nil && firstErr == nil {
				firstErr = err
			}
		}
	}
	// Bags of passengers who did not board come off before anything else.
	for _, p := range cl.Offloaded {
		if err := t.announceBags(ctx, fl, p, "DEL"); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	// What the passengers who flew bought beside the seat.
	if known {
		t.sellExtras(leg, fl)
	}
	// A passenger who took a seat at the door has bags that were tagged
	// then.
	for _, p := range cl.Onloaded {
		if err := t.announceBags(ctx, fl, p, ""); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	// The passengers turned away at the door are owed what the law says.
	// The volunteers were counted when they agreed.
	for _, p := range cl.Denied {
		if known && !p.Volunteer {
			t.noteDenied(leg, p)
		}
	}
	// The passengers who flew in another cabin for want of a seat. One
	// who was moved down is owed a part of the fare.
	if known {
		t.noteMoved(leg, cl.Flight)
	}
	// Revenue management hears who came, cabin by cabin. A passenger who
	// checked in and did not fly, other than one denied boarding, left
	// the seat empty as a no-show does.
	if t.shown != nil && whole {
		for comp, c := range tally {
			t.shown(leg.Carrier, leg.Number, leg.From, comp, c.Booked, c.NoShows+c.Offloaded)
		}
	}
	send(checkIn, []string{t.Carrier.TTYAddress, t.watch}, cl.PFS, "PFS")
	send(checkIn, []string{t.stationAddress(fl.Dest, deptCheckIn)}, cl.PTM, "PTM")
	send(checkIn, []string{t.stationAddress(fl.Dest, deptCheckIn)}, cl.PSM, "PSM")
	send(checkIn, []string{t.stationAddress("HDQ", deptRevenue)}, cl.ETL, "ETL")
	send(loadControl, []string{t.stationAddress(fl.Dest, deptLoad), t.watch}, []string{cl.LDM}, "LDM")
	// A border crossed owes the arrival country its passenger list: who is on
	// board, with the document the record carried, before the aircraft
	// leaves. The agency's answer, when it has one, is its own message.
	if err := t.sendAPIS(ctx, cl.Flight); err != nil && firstErr == nil {
		firstErr = err
	}
	send(loadControl, []string{t.stationAddress(fl.Dest, deptLoad)}, []string{cl.CPM}, "CPM")
	return firstErr
}

// Cancelled says whether this carrier's departure control has the flight
// cancelled today.
func (t *Tenant) Cancelled(f world.Flight, day time.Time) bool { return t.isCancelled(f, day) }

// Boarded is the departure's boarded count at the door, 0 before it
// closed. It gave 8 tenths of the seats for a flight with no count, which
// is the figure the movement message carries when no door reported, and
// the carrier's own board then showed every flight of the day as boarded.
func (t *Tenant) Boarded(f world.Flight, day time.Time) int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.boarded[legKey(flightKey(f, day))]
}

// DayNotes is what the day has done to one departure, as the carrier's
// own desks hold it: its slot, a retime, a substituted aircraft, bags
// rushed after it. It reads the carrier's notes and not the airport's
// record, so it answers for a flight the airport does not have yet.
func (t *Tenant) DayNotes(f world.Flight, day time.Time) (slot, retimed, substituted, rushed string) {
	key := flightKey(f, day)
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.slots[normaliseFlight(key.Flight)+"/"+key.Date], t.retimed[key], t.substituted[key], t.rushed[key]
}

// listedAll reports whether the airport's list held the flight's
// bookings: at least 9 in 10 of the seats the carrier's inventory has
// sold on it. The few sold after the last list went are not on it.
func (t *Tenant) listedAll(leg world.Flight, fl *dcs.Flight, tally map[string]dcs.Tally) bool {
	if t.Inventory == nil || t.capacity == nil {
		return true
	}
	cabins, ok := t.capacity(leg.Carrier, leg.Number, fl.Date, leg.From)
	if !ok {
		return true
	}
	sold, listed := 0, 0
	for comp := range cabins {
		for _, n := range t.Inventory.SoldByClass(leg.Carrier, leg.Number, fl.Date, leg.From, comp) {
			sold += n
		}
	}
	for _, c := range tally {
		listed += c.Booked
	}
	return 10*listed >= 9*sold
}

// inSeats is the passengers who flew in seats. An infant on a lap is on
// board and is in the door's count, and is not a passenger carried for a
// fare: the seats sold and the load factor do not have it.
func inSeats(fl *dcs.Flight) int {
	n := 0
	for _, p := range fl.Passengers {
		if p.Status == dcs.StatusBoarded && p.Type != dcs.PaxInfant {
			n++
		}
	}
	return n
}

// Carried is the passengers a departure left with in seats, as its door
// counted them. ok is false for a flight departure control has not closed, and
// for one it closed without the whole list or without a counter. The
// count is kept until the day ends, after the flight has landed and its
// departure control record is gone.
func (t *Tenant) Carried(f world.Flight, day time.Time) (n int, ok bool) {
	key := flightKey(f, day)
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	n, ok = t.carried[key.Flight+"/"+key.Date+"/"+key.Board]
	return n, ok
}

// boardedFor is the departure's boarded count, for the movement message.
// A flight departure control never closed -- a boot mid-day, a chaos cut
// -- reports the schedule's typical load instead, and says so in the log.
func (t *Tenant) boardedFor(f world.Flight, day time.Time) int {
	key := flightKey(f, day)
	t.groundMu.Lock()
	n, ok := t.boarded[legKey(key)]
	t.groundMu.Unlock()
	if ok {
		return n
	}
	return f.Seats * 8 / 10
}

// Forget releases a flight's departure control record after it has landed.
//
// What the carrier holds about this departure goes with it: that it was
// retimed or flown by a smaller aircraft, and its door count. The world
// flies the same date again tomorrow, so the next departure of the flight
// has the same key, and what is left here would be taken for its own. A
// flight retimed once was never retimed again, and a smaller aircraft
// stayed on the flight for good.
//
// A cancellation does not go with it. The flight that lands in the
// morning left yesterday, and a cancellation under its key is today's:
// the landing once took it, and today's cancelled flight went back on
// sale. A cancellation ends with its day, in NewDay.
//
// A flight number that flies several legs has each leg's state under its
// own boarding point, so that one leg cancelled or landed does not cancel
// or forget the others. The sortation system's tags are still by flight
// number.
func (t *Tenant) Forget(ctx context.Context, f world.Flight, day time.Time) {
	key := flightKey(f, day)
	_ = t.DCS.Forget(ctx, key)
	t.groundMu.Lock()
	delete(t.boarded, legKey(key))
	delete(t.sortation, key.Flight+"/"+key.Date)
	delete(t.retimed, key)
	delete(t.substituted, key)
	t.groundMu.Unlock()
	if t.overrides != nil {
		t.overrides.clear(f.Carrier, f.Number, f.From)
	}
	t.divided.clear(f.Carrier, f.Number, f.From)
}

// ForgetCancelled releases a cancelled flight at the hour it would have
// landed: its departure control record, and the airport's note that it
// will not fly. A flight in the first hours of a day has its name list
// sent the evening before, and that note would stop the list of the next
// day's flight. The flight stays closed for sale until the day ends.
func (t *Tenant) ForgetCancelled(ctx context.Context, f world.Flight, day time.Time) {
	t.Forget(ctx, f, day)
	k := legKey(flightKey(f, day))
	t.groundMu.Lock()
	if m, ok := t.cancelled[k]; ok {
		m.past = true
		t.cancelled[k] = m
	}
	t.groundMu.Unlock()
}

// sales forces the answer every class of a flight gives a request, or
// with an empty status gives the classes back: each to the status that a
// seat of revenue management forced on it (ForceClass), and the others to
// their ladder. The flight that is put back has its cabins as they were.
func (t *Tenant) sales(f world.Flight, day time.Time, status string) {
	if t.Inventory == nil {
		return
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for _, class := range tariff.Ladder() {
		to := status
		if status == "" {
			t.forcedMu.Lock()
			to = t.forced[forcedKey(f, wire, class)]
			t.forcedMu.Unlock()
		}
		if err := t.Inventory.SetOverride(f.Carrier, f.Number, wire, f.From, class, to); err != nil {
			t.log.Warn("the classes of a flight did not take a forced status", "flight", f.Carrier+f.Number, "status", to, "err", err)
			return
		}
	}
}

// legKey names one leg's departure: the flight, the date and where it
// boards.
func legKey(k dcs.Key) string { return k.Flight + "/" + k.Date + "/" + k.Board }

// Summary is what the globe's drill-through shows about a departure.
type Summary struct {
	State  dcs.State  `json:"state"`
	Counts dcs.Counts `json:"counts"`
	Alerts int        `json:"alerts"`
	Dest   string     `json:"dest"`
	Board  string     `json:"board"`
	// Equipment and Version name the aircraft and its cabin: 321, Y220.
	Equipment    string `json:"equipment"`
	Version      string `json:"version"`
	Registration string `json:"registration,omitempty"`
	Crew         string `json:"crew,omitempty"`

	// The departure's clock: when control opened, when check-in closed,
	// when the flight closed. Sim time, as the station saw it.
	OpenedAt        time.Time  `json:"opened_at"`
	CheckInClosedAt *time.Time `json:"checkin_closed_at,omitempty"`
	ClosedAt        *time.Time `json:"closed_at,omitempty"`
	Cancelled       bool       `json:"cancelled,omitempty"`
	CancelReason    string     `json:"cancel_reason,omitempty"`

	// What reservations sent: how many PNL parts, whether the last arrived,
	// and how many ADLs followed.
	Parts    int  `json:"parts"`
	Complete bool `json:"complete"`
	ADLs     int  `json:"adls"`

	// Cabins is the seat map by compartment, with who holds it.
	Cabins []CabinSummary `json:"cabins"`
	// SSRs counts special service requests across the manifest, by code.
	SSRs map[string]int `json:"ssrs,omitempty"`
	// Inbound and Onward count passengers connecting onto and off this
	// flight; Infants and Children the passenger types on the list.
	Inbound  int `json:"inbound"`
	Onward   int `json:"onward"`
	Infants  int `json:"infants"`
	Children int `json:"children"`

	AlertList []dcs.Alert `json:"alert_list,omitempty"`

	// Load and Loadsheet exist once the flight has closed.
	Load      *dcs.Load `json:"load,omitempty"`
	Loadsheet string    `json:"loadsheet,omitempty"`
	// Bags is the door's reconciliation of the hold against the cabin.
	Bags *dcs.Reconciliation `json:"bags,omitempty"`
	// APIS is how many travellers the border agency was told about at the
	// door, when the flight crosses one.
	APIS int `json:"apis,omitempty"`
	// Substituted describes an aircraft change on the day, when there was one.
	Substituted string `json:"substituted,omitempty"`
	// PNRGOV is how many records the state's passenger information unit
	// was pushed for the flight, when it crosses a border.
	PNRGOV int `json:"pnrgov,omitempty"`
	// Retimed describes the day's time change, when the carrier announced
	// one to distribution.
	Retimed string `json:"retimed,omitempty"`
	// Rushed describes what became of the door's short-shipped bags.
	Rushed string `json:"rushed,omitempty"`
	// Traced is the bag office's story of them at the other end: the AHL
	// files raised when their passengers arrived without them, and the
	// matches that forwarded them.
	Traced string `json:"traced,omitempty"`
	// Slot is the flow management slot operations heard for the flight;
	// Delay is the day plan's account of the delay in its parts; Crew is
	// the crew's legality on the day. The last two are the world's, set
	// by the simulation, since the carrier does not hold the plan.
	Slot     string `json:"slot,omitempty"`
	Delay    string `json:"delay,omitempty"`
	CrewDuty string `json:"crew_duty,omitempty"`

	// Passengers is the manifest as departure control holds it, first
	// names first; Total says how long the whole list is.
	Passengers []PassengerRow `json:"passengers"`
	Total      int            `json:"total"`

	// Ops is the operations desk's side of the same flight.
	Ops OpsSummary `json:"ops"`
}

// CabinSummary is one compartment of the seat map.
type CabinSummary struct {
	Compartment string `json:"compartment"`
	Seats       int    `json:"seats"`
	Listed      int    `json:"listed"`
	Flying      int    `json:"flying"`
	Rows        string `json:"rows"` // e.g. "1-30 ABC DEF"
}

// PassengerRow is one line of the manifest.
type PassengerRow struct {
	Name     string `json:"name"` // as the wire writes it: SMITH/JOHNMR
	Class    string `json:"class"`
	Cabin    string `json:"cabin"`
	Seat     string `json:"seat,omitempty"`
	Status   string `json:"status"`
	Category string `json:"category,omitempty"`
	Sequence int    `json:"sequence,omitempty"`
	Bags     int    `json:"bags"`
	Locator  string `json:"locator,omitempty"`
	Onward   string `json:"onward,omitempty"`
	Inbound  string `json:"inbound,omitempty"`
	SSRs     string `json:"ssrs,omitempty"`
	Reason   string `json:"reason,omitempty"`
	// Ticket is the passenger's ticket as the name list gave it. Coupon is
	// the status of the passenger's coupon for this flight on the
	// carrier's record of the booking (CouponMeaning). Both are empty for
	// a passenger with no ticket.
	Ticket string `json:"ticket,omitempty"`
	Coupon string `json:"coupon,omitempty"`
}

// OpsSummary is what the operations desk knows: the callsign it filed
// under, the type on the plan, whether the plan went, and what the towers
// have said back.
type OpsSummary struct {
	Callsign   string         `json:"callsign,omitempty"`
	ICAOType   string         `json:"icao_type,omitempty"`
	AFTN       string         `json:"aftn,omitempty"`
	FlightPlan bool           `json:"flight_plan"`
	ATS        map[string]int `json:"ats,omitempty"`
}

// Summarise reports a flight under departure control, by flight number in
// wire form (BA0117) or as the movement messages abbreviate it (BA117):
// everything the station and the ops desk hold on it. A carrier flies the
// same number over several legs in a day, so the boarding point picks the
// leg; "" takes whichever the station holds.
//
// The flight is asked for by its key. This used to copy every flight the
// station held, each with its passengers, and look through the copies.
// The carrier's board asks once for each of its flights, so a carrier
// with 2,000 flights copied its whole station 2,000 times for a page.
func (t *Tenant) Summarise(flight, board string) (*Summary, bool) {
	flight = normaliseFlight(flight)
	wire := strings.ToUpper(t.bookingDate.Format("02Jan"))
	var fl *dcs.Flight
	if board != "" {
		fl, _ = t.DCS.Flight(dcs.Key{Flight: flight, Date: wire, Board: board})
	} else {
		// No boarding point: the first leg of the number that the station
		// holds, in the order the schedule flies them.
		for _, leg := range t.timetable() {
			if normaliseFlight(leg.Carrier+leg.Number) != flight {
				continue
			}
			if got, err := t.DCS.Flight(dcs.Key{Flight: flight, Date: wire, Board: leg.From}); err == nil {
				fl = got
				break
			}
		}
	}
	if fl == nil && t.bookingDate.IsZero() {
		// A tenant that was given no date cannot name the key.
		for _, f := range t.DCS.Flights() {
			if f.Flight == flight && (board == "" || f.Board == board) {
				fl = f
				break
			}
		}
	}
	if fl == nil {
		return nil, false
	}
	sum := &Summary{State: fl.State, Counts: fl.Counts(), Alerts: len(fl.Alerts), Dest: fl.Dest, Board: fl.Board,
		Equipment: fl.Equipment, Version: fl.Version, Registration: fl.Registration, Crew: fl.Crew,
		OpenedAt: fl.OpenedAt, CheckInClosedAt: fl.CheckInClosedAt, ClosedAt: fl.ClosedAt,
		Cancelled: fl.Cancelled, CancelReason: fl.CancelReason,
		Parts: len(fl.PartsSeen), Complete: fl.Complete, ADLs: fl.ADLs,
		AlertList: fl.Alerts, Load: fl.Load, Loadsheet: fl.Loadsheet, Bags: fl.Reconciliation, APIS: t.apisSentFor(fl), Substituted: t.substitutedFor(fl), PNRGOV: t.pnrgovSentFor(fl), Retimed: t.retimedFor(fl), Rushed: t.rushedFor(fl), Traced: t.tracedFor(fl), Slot: t.slotFor(fl), Total: len(fl.Passengers),
		SSRs: map[string]int{}, Passengers: []PassengerRow{}}
	listed, flying := map[string]int{}, map[string]int{}
	for _, p := range fl.Passengers {
		if p.Active() {
			listed[p.Compartment]++
		}
		if p.Flying() {
			flying[p.Compartment]++
		}
		for _, r := range p.SSRs {
			sum.SSRs[r.Code]++
		}
		if p.Inbound != nil {
			sum.Inbound++
		}
		if p.Onward != nil {
			sum.Onward++
		}
		switch p.Type {
		case dcs.PaxInfant:
			sum.Infants++
		case dcs.PaxChild:
			sum.Children++
		}
		if len(sum.Passengers) < 60 {
			row := PassengerRow{Name: p.Display(), Class: p.Class, Cabin: p.Compartment, Seat: p.Seat,
				Status: string(p.Status), Category: string(p.Category), Sequence: p.Sequence,
				Bags: len(p.Bags), Locator: p.Locator, Reason: p.OffloadReason, Ticket: p.Ticket}
			if p.Onward != nil {
				row.Onward = p.Onward.Flight + " " + p.Onward.Dest
				switch {
				case p.Onward.Refused != "":
					row.Onward += " · through check-in refused: " + p.Onward.Refused
				case p.Onward.Seat != "":
					row.Onward += " · through-checked, seat " + p.Onward.Seat
				case p.Onward.Carrier != "":
					row.Onward += " · through check-in requested"
				}
			}
			if p.Inbound != nil {
				row.Inbound = p.Inbound.Flight
			}
			var codes []string
			for _, r := range p.SSRs {
				codes = append(codes, r.Code)
			}
			row.SSRs = strings.Join(codes, " ")
			sum.Passengers = append(sum.Passengers, row)
		}
	}
	if fl.Cabin != nil {
		for _, sec := range fl.Cabin.Layout.Sections {
			perRow := len(strings.ReplaceAll(sec.Letters, " ", ""))
			sum.Cabins = append(sum.Cabins, CabinSummary{Compartment: sec.Compartment,
				Seats: perRow * (sec.ToRow - sec.FromRow + 1), Listed: listed[sec.Compartment], Flying: flying[sec.Compartment],
				Rows: fmt.Sprintf("%d-%d %s", sec.FromRow, sec.ToRow, sec.Letters)})
		}
	}
	if len(sum.SSRs) == 0 {
		sum.SSRs = nil
	}
	t.rowCoupons(fl.Key, sum.Passengers)
	if wf, ok := t.legOf(flight, fl.Board); ok {
		sum.Ops.Callsign = t.callsign(wf)
		if typ, ok := icaoTypes[wf.Equipment]; ok {
			sum.Ops.ICAOType = typ.code
		}
		sum.Ops.AFTN = t.AFTNAddress(wf.From)
	}
	t.groundMu.Lock()
	sum.Ops.FlightPlan = t.filed[flight]
	if seen := t.atsByFlight[flight]; len(seen) > 0 {
		sum.Ops.ATS = map[string]int{}
		for k, v := range seen {
			sum.Ops.ATS[string(k)] = v
		}
	}
	t.groundMu.Unlock()
	return sum, true
}

// legOf finds the scheduled leg of a flight number that boards at a station.
func (t *Tenant) legOf(flight, board string) (world.Flight, bool) {
	for _, f := range t.timetable() {
		if f.Carrier+f.Number == flight && f.From == board {
			return f, true
		}
	}
	f, ok := t.flightsByNum[flight]
	return f, ok
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// pullBags tells the sortation system to take unaccompanied bags off the
// aircraft, one BSM DEL per passenger whose bags are named.
func (t *Tenant) pullBags(ctx context.Context, key dcs.Key, bags []dcs.BagRef) {
	fl, err := t.DCS.Flight(key)
	if err != nil {
		return
	}
	pulled := map[int]bool{}
	for _, b := range bags {
		if pulled[b.PassengerID] {
			continue
		}
		pulled[b.PassengerID] = true
		for _, p := range fl.Passengers {
			if p.ID == b.PassengerID {
				if err := t.announceBags(ctx, fl, p, "DEL"); err != nil {
					t.log.Debug("bag pull not announced", "flight", key.Flight, "tag", b.Tag, "err", err)
				}
			}
		}
	}
	t.log.Info("unaccompanied bags pulled at the door", "flight", key.Flight, "board", key.Board, "bags", len(bags))
}

// sendAPIS sends the flight-close passenger list to the border control
// agency when the flight lands in another country.
func (t *Tenant) sendAPIS(ctx context.Context, fl *dcs.Flight) error {
	if t.border == "" || t.countryOf == nil || fl == nil {
		return nil
	}
	from, to := t.countryOf(fl.Board), t.countryOf(fl.Dest)
	if from == "" || to == "" || from == to {
		return nil
	}
	m := gateway.APISFor(fl, gateway.APISOptions{
		Function: paxlst.FuncCloseOnBoard, OnBoardOnly: true,
		TxnRef:         fl.Flight + "-" + fl.Date + "-" + fl.Board,
		ContactSurname: t.Carrier.Designator + " OPS", ContactGiven: fl.Board,
	})
	if len(m.People) == 0 {
		return nil
	}
	peer := &gateway.Peer{Name: "net", Carrier: t.border, Format: store.FormatEDIFACT}
	if err := t.Gateway.SendAPIS(ctx, peer, m); err != nil {
		return err
	}
	t.groundMu.Lock()
	t.apisSent[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}] = len(m.People)
	t.groundMu.Unlock()
	return nil
}

func (t *Tenant) apisSentFor(fl *dcs.Flight) int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.apisSent[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}]
}

// Substitute is the aircraft going technical before departure: a smaller
// type from the fleet takes the flight. Departure control rebuilds the cabin
// and re-seats or displaces, the inventory's cabins shrink to the new
// aircraft's, and distribution hears the change as an ASM EQT -- under the
// marketing carrier's code too when the leg is a codeshare -- so the
// bookings land on the schedule-change queue for agents to reprotect. It
// returns the type substituted, or "" when the fleet offers nothing smaller.
func (t *Tenant) Substitute(ctx context.Context, f world.Flight, day time.Time) (string, error) {
	if t.isCancelled(f, day) {
		return "", nil
	}
	key := flightKey(f, day)
	fl, err := t.DCS.Flight(key)
	if err != nil || fl.State == dcs.StateClosed {
		return "", nil
	}
	best := SmallerType(f.Carrier, typeOf(fl.Equipment))
	if best == "" {
		return "", nil
	}
	reg := "SUB" + strings.TrimLeft(f.Number, "0")
	ch, err := t.DCS.ChangeEquipment(ctx, key, dcs.Equipment{Type: best, Registration: reg, Dest: f.To, Crew: crewFor(best)})
	if err != nil {
		return "", err
	}
	t.overrides.set(f.Carrier, f.Number, f.From, best)
	t.divided.clear(f.Carrier, f.Number, f.From)
	t.groundMu.Lock()
	t.substituted[key] = fmt.Sprintf("%s → %s, %d re-seated, %d denied boarding", ch.From, ch.To, len(ch.Reseated), len(ch.Displaced))
	t.groundMu.Unlock()
	err = t.sendASM(ctx, f, day, fmt.Sprintf("EQT\n%s%s/%s\nJ %s\n%s", "%s", "%s", "%s", best, legLine(f, f.DepMin, f.ArrMin)))
	t.log.Info("aircraft substituted", "flight", key.Flight, "board", key.Board, "from", ch.From, "to", ch.To,
		"kept", ch.Kept, "reseated", len(ch.Reseated), "displaced", len(ch.Displaced))
	return best, err
}

// sendASM sends one ad hoc schedule message about a flight to every
// distribution system, and the same again under the marketing carrier's
// code when the leg is a codeshare: a change only the operating code hears
// about strands the codeshare's bookings. The body names the flight with
// three %s verbs for carrier, number and date.
func (t *Tenant) sendASM(ctx context.Context, f world.Flight, day time.Time, body string) error {
	date := strings.ToUpper(day.Format("02Jan"))
	err := t.SendSchedule(ctx, "ASM\nUTC\n"+fmt.Sprintf(body, f.Carrier, f.Number, date))
	if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" {
		if merr := t.SendSchedule(ctx, "ASM\nUTC\n"+fmt.Sprintf(body, f.Marketing, f.MarketingNumber, date)); merr != nil && err == nil {
			err = merr
		}
	}
	return err
}

// legLine is the schedule message's leg: board point and time, off point
// and time, the way the SSIM chapter 7 leg line reads them.
func legLine(f world.Flight, depMin, arrMin int) string {
	return fmt.Sprintf("%s%s %s%s", f.From, hhmmOf(depMin), f.To, hhmmOf(arrMin))
}

func (t *Tenant) retimedFor(fl *dcs.Flight) string {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.retimed[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}]
}

// PushPNRGOV is the reservations push a state's PNR regime takes before
// departure -- here once, when the name list goes to the airport -- with
// the records as booked and no check-in data yet. The door's push follows
// at close with the seats and bags.
func (t *Tenant) PushPNRGOV(ctx context.Context, f world.Flight, day time.Time) error {
	if t.isCancelled(f, day) || !t.crossesBorder(f.From, f.To) {
		return nil
	}
	key := flightKey(f, day)
	fl, err := t.DCS.Flight(key)
	if err != nil {
		// Not under control yet: the push is the reservation's alone.
		fl = &dcs.Flight{Key: key, Carrier: f.Carrier, Dest: f.To}
	}
	return t.sendPNRGOV(ctx, f, day, fl)
}

// crossesBorder reports whether a sector leaves one country for another,
// as far as the world's country table knows.
func (t *Tenant) crossesBorder(from, to string) bool {
	if t.border == "" || t.countryOf == nil {
		return false
	}
	a, b := t.countryOf(from), t.countryOf(to)
	return a != "" && b != "" && a != b
}

// sendPNRGOV pushes the flight's records to the state, and remembers how
// many for the panel.
func (t *Tenant) sendPNRGOV(ctx context.Context, f world.Flight, day time.Time, fl *dcs.Flight) error {
	if fl == nil || !t.crossesBorder(fl.Board, fl.Dest) {
		return nil
	}
	push, err := t.Gateway.PNRGOVFor(ctx, fl, gateway.PNRGOVOptions{
		Departs: day.Add(time.Duration(f.DepMin) * time.Minute), Arrives: day.Add(time.Duration(f.ArrMin) * time.Minute), Station: f.From,
	})
	if err != nil {
		return err
	}
	if len(push.Records) == 0 {
		return nil
	}
	peer := &gateway.Peer{Name: "net", Carrier: t.border, Format: store.FormatEDIFACT}
	if err := t.Gateway.SendPNRGOV(ctx, peer, push); err != nil {
		return err
	}
	t.groundMu.Lock()
	t.pnrgovSent[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}] = len(push.Records)
	t.groundMu.Unlock()
	return nil
}

func (t *Tenant) pnrgovSentFor(fl *dcs.Flight) int {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.pnrgovSent[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}]
}

func hhmmOf(min int) string {
	min = ((min % 1440) + 1440) % 1440
	return fmt.Sprintf("%02d%02d", min/60, min%60)
}

// Downgauged reports whether a leg flies a smaller aircraft than it sold:
// its inventory may then rightly hold more than the cabin, and the live
// invariant check says so rather than calling it an oversell.
func (t *Tenant) Downgauged(flightNum, board string) bool {
	return t.overrides != nil && t.overrides.get(t.Carrier.Designator, flightNum, board) != ""
}

// MostAuthorized is the most bookings that the carrier authorised for a
// cabin in a time frame of its booking window, or 0 where the carrier
// keeps none. A carrier that counts the bookings that will be cancelled
// lets an earlier frame hold more than the limit at departure. A cabin
// that holds as many at departure is as the carrier meant: the bookings
// that it expected to be cancelled were not. The live invariant check
// does not call it an oversell.
func (t *Tenant) MostAuthorized(flightNum, board, compartment string, seats int) int {
	if t.mostAuthorized == nil {
		return 0
	}
	return t.mostAuthorized(t.Carrier.Designator, flightNum, board, compartment, seats)
}

func (t *Tenant) substitutedFor(fl *dcs.Flight) string {
	t.groundMu.Lock()
	defer t.groundMu.Unlock()
	return t.substituted[dcs.Key{Flight: fl.Flight, Date: fl.Date, Board: fl.Board}]
}

// SmallerType is the aircraft the fleet would substitute for one that has
// gone technical: the nearest smaller type, between three fifths and
// nineteen twentieths of the seats -- a real substitution, not a toy -- or
// "" when the fleet offers none. The seats are those of the carrier's
// own layouts.
func SmallerType(carrier, current string) string {
	fleet := fleetOf(carrier)
	cur, ok := fleet.Type(current)
	if !ok {
		return ""
	}
	have := cur.Cabin.Seats()
	best, bestSeats := "", 0
	for code, at := range fleet.Types {
		n := at.Cabin.Seats()
		if n >= have || n < have*3/5 || n > have*19/20 {
			continue
		}
		if n > bestSeats || (n == bestSeats && code < best) {
			best, bestSeats = code, n
		}
	}
	return best
}

// inDay is a minute of a flight as a minute of the carrier's operating
// day: from the minute at which the day begins to 1,440 after it. A flight
// that lands after the day's end is, for the flights that it connects to,
// at that minute of the day: the schedule is the same on each day. With a
// day that begins at 00:00 UTC it is the minute of the UTC day.
func (t *Tenant) inDay(minute int) int {
	return t.begins + ((minute-t.begins)%1440+1440)%1440
}

// daysAfter is the count of the operating days from the day of a flight
// to the day in which a minute of it is: 0, or 1 for a landing after the
// day's end.
func (t *Tenant) daysAfter(minute int) int {
	if minute < t.begins {
		return 0
	}
	return (minute - t.begins) / 1440
}
