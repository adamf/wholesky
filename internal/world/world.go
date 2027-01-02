// Package world compiles a planet.
//
// Input: the OpenFlights snapshot vendored under data/ -- airports with
// coordinates and timezones, airlines, and the route graph -- plus a seed and
// a scale. Output: a deterministic Manifest naming every carrier, airport and
// scheduled flight the simulation will run. The same inputs always produce the
// same world, which is what makes a run repeatable and a bug in an emergent
// behaviour bisectable.
//
// The data is deliberately allowed to be stale. The simulation needs a
// plausible planet, not this year's planet; anyone holding a current OAG or
// Cirium snapshot can feed it through the same compiler and get today's world
// instead. Attribution: the vendored snapshot is the OpenFlights database
// (openflights.org), Open Database License.
package world

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// Airport is a place a flight can touch.
type Airport struct {
	IATA string `json:"iata"`
	// ICAO is the four-letter location indicator air traffic services use;
	// empty for a field the snapshot has none for.
	ICAO    string  `json:"icao,omitempty"`
	Name    string  `json:"name"`
	City    string  `json:"city"`
	Country string  `json:"country"`
	Lat     float64 `json:"lat"`
	Lon     float64 `json:"lon"`
	TZ      string  `json:"tz"` // IANA name, e.g. "Europe/London"
}

// Carrier is one airline the world runs.
type Carrier struct {
	// Designator is the two-character IATA code, unique within a compiled
	// world -- the compiler drops the smaller twin of a collision, because a
	// Type B address has room for exactly two characters of carrier.
	Designator string `json:"designator"`
	Name       string `json:"name"`
	Country    string `json:"country"`
	// ICAO is the carrier's three-letter designator -- BAW, DLH, AAL -- which
	// heads its callsigns and its AFTN addresses. Synthesised when the
	// snapshot lacks one.
	ICAO string `json:"icao,omitempty"`
	// Hub is the airport this carrier touches most, which anchors its
	// teletype address and its aircraft rotations.
	Hub string `json:"hub"`
	// TTYAddress is the carrier's reservations address: hub city, "RM", the
	// designator. Synthetic but shaped like the real thing.
	TTYAddress string `json:"tty_address"`
	// Format is the wire dialect this carrier speaks: "typeb" or "edifact".
	// Assigned deterministically so roughly the real-world share of each is
	// represented and a given world always assigns the same way.
	Format string `json:"format"`
	// Transport is how the carrier's circuit reaches the switch: "tcp" for
	// the plain framed link, "matip" for the airline transport (RFC 2351),
	// which carries Type B only. Assigned by the same stable hash as Format.
	Transport string `json:"transport,omitempty"`
	// Routes is how many directed route entries the carrier operates, kept
	// because it is the size measure sigma filters on.
	Routes int `json:"routes"`
	// DayStart is the minute of the UTC day, 0 to 1,439, at which the
	// carrier's operating day begins: its quiet minute, near 04:00 by
	// the clock of its hub. It is 0 in a schedule by the UTC clock, whose
	// day begins at 00:00 UTC for each carrier.
	DayStart int `json:"day_start,omitempty"`
	// Source says where the carrier's routes outside the United States
	// are from, in a schedule by the local clock. FlownSource is the
	// tables of the flights that were flown in the summer of 2026
	// (flown.go). It is empty for the route file of 2014.
	Source string `json:"source,omitempty"`
}

// Flight is one scheduled leg, daily unless Days says otherwise.
type Flight struct {
	Carrier string `json:"carrier"`
	Number  string `json:"number"` // four digits, zero-padded
	From    string `json:"from"`
	To      string `json:"to"`
	// DepMin and ArrMin are minutes after 0000 UTC of the UTC day in which
	// the carrier's operating day begins. DepMin is from the carrier's
	// DayStart to 1,440 minutes after it, so a departure after the UTC
	// midnight has a minute over 1,440, and DepMin modulo 1,440 is the UTC
	// time of day. ArrMin may exceed 1440, meaning arrival the next
	// calendar day.
	DepMin int `json:"dep_min"`
	ArrMin int `json:"arr_min"`
	// BlockMin is the scheduled block time in minutes.
	BlockMin int `json:"block_min"`
	// Equipment is a coarse type label; Seats is the cabin it offers.
	Equipment string `json:"equipment"`
	Seats     int    `json:"seats"`
	// KM is the great-circle distance, kept because demand and delay models
	// both want it.
	KM int `json:"km"`
	// Days is the days of the week on which the flight flies, as the
	// digits 1 for Monday to 7 for Sunday, in order: "13457" is a flight
	// that does not fly on a Tuesday or a Saturday. An empty Days is each
	// day. The day is the carrier's operating day in which the flight
	// leaves: the UTC day when DayStart is 0. See days.go.
	Days string `json:"days,omitempty"`
	// Tail is the registration of the aircraft rotation this leg belongs to.
	// The compiler chains each carrier's flights into rotations -- a tail
	// departs where it last arrived, after a turnaround -- so the movement
	// stream is coherent: the same registration works its way around the
	// network instead of teleporting. On a replay it is the real one.
	Tail string `json:"tail,omitempty"`
	// Cabins is the configuration of the aircraft of the flight, as
	// F6C38W24Y256, in a manifest with the layouts by carrier
	// (Manifest.Layouts). The inventory, the departure control, the fill
	// and the load sheet read the cabins of the flight from it. It is
	// empty in a manifest with the layouts of each kind, and for a type
	// with no layout: the flight then has the cabins of its kind, or 1
	// cabin of its seats.
	Cabins string `json:"cabins,omitempty"`
	// Marketing and MarketingNumber name the codeshare the flight was sold
	// as, when that differs from who flew it: AS3000 operated by OO.
	Marketing       string `json:"marketing,omitempty"`
	MarketingNumber string `json:"marketing_number,omitempty"`
	// Operator and OperatorNumber name the carrier that flies the flight
	// for Carrier under a capacity purchase agreement, and that carrier's
	// own number for it (FoldRegionals). Carrier sells the flight and
	// controls it. The operator supplies the aircraft and the crews.
	// Empty when Carrier flies the flight itself.
	Operator       string `json:"operator,omitempty"`
	OperatorNumber string `json:"operator_number,omitempty"`
	// Ferry says the leg is a ferry: the aircraft flies it with its
	// flight crew and no passenger, and no seat of it is for sale. The
	// compiler of a recorded day adds one where the record has no leg
	// between 2 legs of an aircraft (replayLocal). A ferry has no seats
	// and no record.
	Ferry bool `json:"ferry,omitempty"`
	// Actual is what really happened, on a replayed day. Nil on a synthetic
	// one, whose delays the flight day invents.
	Actual *Actual `json:"actual,omitempty"`
}

// Manifest is a compiled world.
type Manifest struct {
	// Seed and Scale record how this world was made, so it can be made again.
	Seed  int64   `json:"seed"`
	Scale float64 `json:"scale"` // sigma: 1.0 is the whole sky
	// Region is the continent filter the compiler applied, empty for all.
	Region string `json:"region,omitempty"`
	// Clock is ClockLocal for a schedule by the local clock: each carrier
	// has an operating day that begins at its DayStart, and a flight's
	// DepMin can be over 1,440. It is empty for a schedule by the UTC
	// clock, whose day begins at 00:00 UTC for each carrier.
	Clock string `json:"clock,omitempty"`
	// Layouts says which cabin layouts the aircraft of the manifest
	// have. LayoutsByCarrier is the layout of each carrier
	// (cabins.At), and each flight and each spare aircraft then has its
	// cabins beside it (Flight.Cabins). Empty is the layout of each kind
	// of carrier, as each manifest had before 31 December 2026. The
	// compiler writes it for a schedule by the local clock.
	Layouts string `json:"layouts,omitempty"`

	// Lines says which lines the aircraft of the manifest have.
	// LinesByWeek is a line for each day of the week: an aircraft flies 1
	// rotation on Monday and another on Tuesday at the same hour
	// (week.go), so the day on which each flight flies is no day that the
	// aircraft can fly. Such a world is flown with the calendar, in
	// which a flight flies on its days (Flight.Days). Empty is 1 line for
	// each aircraft, which holds on a day with each flight too. The
	// compiler writes it for a schedule by the local clock.
	Lines string `json:"lines,omitempty"`

	// Follows is the line that an aircraft flies after a line, for each
	// line whose aircraft does not go on with the next line of the same
	// tail (follow.go). A line is the legs of 1 tail on 1 day of the
	// week, and its key is LineKey: WLH173/2 is the line of the tail
	// WLH173 on a Tuesday. Positions is the empty legs of the nights: an
	// aircraft whose next line begins at another airport than its line
	// ended goes there with no seat for sale. The compiler writes both
	// for a schedule by the local clock.
	Follows   map[string]string `json:"follows,omitempty"`
	Positions []Position        `json:"positions,omitempty"`

	Airports []Airport `json:"airports"`
	Carriers []Carrier `json:"carriers"`
	Flights  []Flight  `json:"flights"`
	// Spares is the aircraft that the schedule keeps out of the lines: the
	// spares of each fleet, and the aircraft that are in a heavy check
	// (spares.go). A recorded day and a world that was compiled before 25
	// December 2026 have none.
	Spares []Spare `json:"spares,omitempty"`
	// Operators are the carriers that fly flights for the carriers of the
	// world (Flight.Operator). An operator is in the list whether or not
	// it is also a carrier of the world.
	Operators []Carrier `json:"operators,omitempty"`
	// Replay is set when the manifest is a recording of a real day.
	Replay *Replay `json:"replay,omitempty"`

	GeneratedAt time.Time `json:"generated_at"`
}

// ByIATA indexes the manifest's airports.
func (m *Manifest) ByIATA() map[string]*Airport {
	out := make(map[string]*Airport, len(m.Airports))
	for i := range m.Airports {
		out[m.Airports[i].IATA] = &m.Airports[i]
	}
	return out
}

// CarrierByCode indexes the manifest's carriers.
func (m *Manifest) CarrierByCode() map[string]*Carrier {
	out := make(map[string]*Carrier, len(m.Carriers))
	for i := range m.Carriers {
		out[m.Carriers[i].Designator] = &m.Carriers[i]
	}
	return out
}

// Stats summarises a world in one line, the way a compile step should.
func (m *Manifest) Stats() string {
	seats := 0
	for _, f := range m.Flights {
		seats += f.Seats
	}
	out := fmt.Sprintf("%d airports, %d carriers, %d flights/day, %d seats/day",
		len(m.Airports), len(m.Carriers), len(m.Flights), seats)
	if len(m.Spares) > 0 {
		out += fmt.Sprintf(", %d aircraft out of the lines", len(m.Spares))
	}
	return out
}

// haversineKM is the great-circle distance between two points.
func haversineKM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	p1, p2 := lat1*math.Pi/180, lat2*math.Pi/180
	dp := (lat2 - lat1) * math.Pi / 180
	dl := (lon2 - lon1) * math.Pi / 180
	a := math.Sin(dp/2)*math.Sin(dp/2) + math.Cos(p1)*math.Cos(p2)*math.Sin(dl/2)*math.Sin(dl/2)
	return 2 * r * math.Asin(math.Sqrt(a))
}

// LinesByWeek is the value of Manifest.Lines for a manifest whose
// aircraft have a line for each day of the week.
const LinesByWeek = "week"

// LayoutsByCarrier is the value of Manifest.Layouts for a manifest whose
// aircraft have the layout of their carrier.
const LayoutsByCarrier = "carrier"

// FitCabins gives each flight and each spare aircraft the seats of the
// cabins that its carrier fits to its type (internal/cabins). A world
// that was compiled before the layouts had the seats of a type with 1
// cabin. A type with no layout keeps the seats that it has. It reports
// the flights whose seats it changed.
//
// The manifest says which layouts its aircraft have (Layouts). With the
// layouts by carrier each flight and each spare also has its
// configuration (Cabins): each system of the simulator reads the cabins
// of an aircraft from the manifest, and 2 worlds in 1 process have their
// own. Nothing outside the manifest says which layouts a world has.
//
// An aircraft that names its cabins keeps them, whatever Layouts says:
// the cabins are a fact of the aircraft. A manifest that some code
// copied field by field, without Layouts, has its aircraft with their
// cabins still. On 31 December 2026 the measure of the money copied a
// world in that way, and the boot gave each aircraft the cabins of its
// kind again.
func (m *Manifest) FitCabins() int {
	byCarrier := m.Layouts == LayoutsByCarrier
	fit := func(carrier, code string, seats int, named string) (int, string) {
		if own, ok := cabins.Parse(named); ok {
			sum := 0
			for _, n := range own {
				sum += n
			}
			return sum, named
		}
		return fitted(byCarrier, carrier, code, seats)
	}
	// An aircraft that has its seats and its cabins is not written again.
	// A world that starts a second time from 1 manifest, as a world that
	// comes back from its state does, boots while the first still reads
	// the flights: until 1 January 2027 each boot wrote each flight, with
	// the values that it had, and that was a data race.
	changed := 0
	for i, f := range m.Flights {
		seats, version := fit(f.Carrier, f.Equipment, f.Seats, f.Cabins)
		if seats != f.Seats {
			changed++
		}
		if seats != f.Seats || version != f.Cabins {
			m.Flights[i].Seats, m.Flights[i].Cabins = seats, version
		}
	}
	for i, sp := range m.Spares {
		if seats, version := fit(sp.Carrier, sp.Equipment, sp.Seats, sp.Cabins); seats != sp.Seats || version != sp.Cabins {
			m.Spares[i].Seats, m.Spares[i].Cabins = seats, version
		}
	}
	return changed
}

// Part is a manifest with each fact of this one that says how a flight
// of it is read: the clock of its minutes, the layouts of its aircraft,
// the seed. It has no airports, carriers, operators, flights and spares,
// and no record of a day: the caller gives it the lists that it wants.
//
// A part of a world is made with Part, and not field by field. A
// manifest that is made field by field from another loses each fact
// that its writer did not name: the measure of the money lost the clock
// until 30 December 2026 and the layouts until 31 December, and the plan
// of a play of the operations centre had the UTC days of a world by the
// local clock. TestNoManifestIsMadeFieldByFieldFromAnother reads the
// source and fails on such a copy.
func (m *Manifest) Part() *Manifest {
	p := *m
	p.Airports, p.Carriers, p.Operators, p.Flights, p.Spares, p.Replay = nil, nil, nil, nil, nil, nil
	return &p
}

// CabinsOf is the seats by cabin of an aircraft type at a carrier of
// this manifest: by the carrier's own layout in a manifest with the
// layouts by carrier, and by the layout of its kind when not. A type with
// no layout has 1 main cabin of the fallback.
func (m *Manifest) CabinsOf(carrier, code string, fallback int) map[string]int {
	if l, ok := layoutAt(m.Layouts == LayoutsByCarrier, carrier, code); ok {
		return l.Seats
	}
	return map[string]int{cabins.Main: fallback}
}

// SeatsOf is the sum of CabinsOf.
func (m *Manifest) SeatsOf(carrier, code string, fallback int) int {
	return seatsAt(m.Layouts == LayoutsByCarrier, carrier, code, fallback)
}

// Layout is the seats by cabin of the aircraft of the flight, when its
// manifest names them (Cabins).
func (f Flight) Layout() (map[string]int, bool) { return cabins.Parse(f.Cabins) }

// Room is the room of a seat of a cabin on the aircraft of the flight, in
// seats of the main cabin (cabins.Room). An aircraft whose manifest names
// its cabins is a wide-body by the reference table.
func (f Flight) Room(cab string) float64 {
	if f.Cabins != "" {
		return cabins.RoomOf(f.Equipment, cab)
	}
	return cabins.Room(f.Equipment, cab)
}

// layoutAt is the layout of an aircraft type at a carrier: the carrier's
// own with byCarrier, and that of its kind when not.
func layoutAt(byCarrier bool, carrier, code string) (cabins.Layout, bool) {
	if byCarrier {
		return cabins.At(carrier, code)
	}
	return cabins.LayoutOf(equipment.ModelOf(carrier), code)
}

// seatsAt is the seats of that layout, or the fallback for a type with
// no layout.
func seatsAt(byCarrier bool, carrier, code string, fallback int) int {
	if l, ok := layoutAt(byCarrier, carrier, code); ok {
		return l.Total()
	}
	return fallback
}

// fitted is the seats of an aircraft and the configuration that a
// manifest names for it: the configuration is empty when the layouts are
// those of the kinds, and for a type with no layout.
func fitted(byCarrier bool, carrier, code string, seats int) (int, string) {
	l, ok := layoutAt(byCarrier, carrier, code)
	switch {
	case !ok:
		return seats, ""
	case byCarrier:
		return l.Total(), l.Version()
	}
	return l.Total(), ""
}

// equipmentFor picks a coarse aircraft type and cabin size by stage length.
//
// The bands are deliberately crude -- the point is that a Helsinki puddle-jump
// does not fly on a 777 and a transpacific leg does not fly on a turboprop,
// so capacities and block times land in the right order of magnitude.
func equipmentFor(km float64) (string, int) {
	switch {
	case km < 500:
		return "AT7", 70
	case km < 1500:
		return "320", 180
	case km < 4000:
		return "321", 220
	case km < 8000:
		return "789", 290
	default:
		return "77W", 360
	}
}

// TableBlock is the block time of a type over km kilometres of great
// circle by the table of the block times (refdata.BlockTime): the line
// of the minutes ramp to ramp that were flown. It is a source of
// equipment.ScheduledBlockBy, and it has no figure for a type that the
// table does not have.
func TableBlock(code string, seats, km int) (int, bool) {
	ground, kmh, ok := refdata.BlockTime(code)
	if !ok || km <= 0 {
		return 0, false
	}
	return int(math.Round(ground + float64(km)*60/kmh)), true
}

// ScheduledBlock is the block time that the schedule gives a leg of a
// type over km kilometres of great circle: the figure of the table of
// the block times, and never under the least block of the type
// (equipment.ScheduledBlockBy with TableBlock). A type that the table
// does not have has the least block and the allowance of the model.
//
// Until 1 January 2027 each type had the block of the distance at 820
// kilometres an hour and 30 or 40 minutes. An ATR 72 flies 510 kilometres
// an hour: its leg of 496 km from London Luton to Belfast had 66 minutes
// in the schedule, and the least that the type can fly is 78.
func ScheduledBlock(code string, seats int, km float64) int {
	return equipment.ScheduledBlockBy(code, seats, int(km), TableBlock)
}

// Haversine is the great-circle distance between two points in
// kilometres.
func Haversine(lat1, lon1, lat2, lon2 float64) float64 { return haversineKM(lat1, lon1, lat2, lon2) }

// icaoDesignator gives a carrier a three-letter ICAO designator: the one the
// snapshot has, or one made from its IATA code so callsigns and AFTN
// addresses have something to carry. A made-up one is not any real
// carrier's; the digits real IATA codes contain map onto letters.
func icaoDesignator(iata, icao string) string {
	if len(icao) == 3 && icao != "N/A" {
		return icao
	}
	var b []byte
	for _, r := range iata {
		switch {
		case r >= 'A' && r <= 'Z':
			b = append(b, byte(r))
		case r >= '0' && r <= '9':
			b = append(b, byte('Q'+(r-'0')%10))
		}
	}
	for len(b) < 3 {
		b = append(b, 'X')
	}
	return string(b[:3])
}

// sortCarriers orders carriers largest first, then by code for determinism.
func sortCarriers(cs []Carrier) {
	sort.Slice(cs, func(i, j int) bool {
		if cs[i].Routes != cs[j].Routes {
			return cs[i].Routes > cs[j].Routes
		}
		return cs[i].Designator < cs[j].Designator
	})
}

// Mirror renames every carrier in a manifest so the world is disjoint from
// the one it was compiled beside; taken is every designator the mirror must
// not use -- Designators(dataDir) gives the whole data's, which is what a
// world compiled from the same data can fly, whatever countries it kept.
// It renames the world two worlds compiled from the same data
// carry the same designators, and in the network a designator is an
// address. Each carrier gets a code from the prefix letter and a running
// index (Q0, Q1, ... QZ, then R0 ...), its teletype address and ICAO
// designator follow, and every flight and codeshare is re-pointed. A
// world compiled -mirror joins one that was not.
func Mirror(m *Manifest, prefix string, taken map[string]bool) {
	if m == nil || len(prefix) == 0 {
		return
	}
	const alphabet = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	// Every designator the data knows is taken: a mirror must not collide
	// with a real carrier the other world flies (QF, QR and QZ are real; Q0
	// is not), so the codes are drawn from the prefix on and any that the
	// source world already uses are skipped.
	if taken == nil {
		taken = map[string]bool{}
	}
	for _, c := range m.Carriers {
		taken[c.Designator] = true
	}
	// The world's own network nodes have designators too.
	for _, reserved := range []string{"XS", "GV", "AT"} {
		taken[reserved] = true
	}
	codes := map[string]string{}
	p := strings.ToUpper(prefix)[0]
	next := 0
	for i := range m.Carriers {
		c := &m.Carriers[i]
		var code string
		for {
			code = string([]byte{p + byte(next/len(alphabet)), alphabet[next%len(alphabet)]})
			next++
			if !taken[code] {
				break
			}
		}
		taken[code] = true
		codes[c.Designator] = code
		if len(c.TTYAddress) >= 2 {
			c.TTYAddress = c.TTYAddress[:len(c.TTYAddress)-2] + code
		}
		if c.ICAO != "" {
			c.ICAO = string(p) + code
		}
		c.Name = c.Name + " (mirror)"
		c.Designator = code
	}
	for i := range m.Flights {
		f := &m.Flights[i]
		if code, ok := codes[f.Carrier]; ok {
			f.Carrier = code
		}
		if code, ok := codes[f.Marketing]; ok {
			f.Marketing = code
		}
	}
	for i := range m.Spares {
		if code, ok := codes[m.Spares[i].Carrier]; ok {
			m.Spares[i].Carrier = code
		}
	}
}
