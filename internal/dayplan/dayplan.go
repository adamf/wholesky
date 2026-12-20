// Package dayplan decides how the day goes wrong before it begins, and for
// the right reasons. The synthetic delay model drew each flight's delay on
// its own; a real day's delays have causes that chain: weather closes half
// an airport's arrival rate and the Network Manager slots every arrival
// into what is left (a SAM with a calculated take-off time, a regulation
// cause of WA 84); the aircraft arrives late and its next departure waits
// for it (late aircraft, code 93); the crew that has flown it all day runs
// out of duty time under 14 CFR 117 and the last leg is cancelled unless a
// reserve crew is at the base. The plan computes all of that once from the
// schedule, deterministically from the day, so every machine in a
// federated world agrees on it and the simulation reads the fate of a
// flight instead of inventing it as it goes. On a recorded day the record
// is the plan: its delays stand, its NAS and weather minutes become the
// slots that explain them, and crew legality is reported, not enforced.
// A recorded day can still be changed while it runs: see record.go for
// what the record keeps when weather or a ground stop is added to it.
package dayplan

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/jetway/pkg/crew"
	"github.com/adamf/wholesky/internal/world"
)

// Flight is one flight's fate.
type Flight struct {
	// DepDelay and ArrDelay are the minutes the flight will run late; the
	// three parts of the departure delay are the flight's own (the
	// carrier's), the slot's (ATFM) and the inbound aircraft's.
	DepDelay, ArrDelay      int
	Own, ATFM, LateAircraft int
	// CTOT is the calculated take-off time the slot gave, minutes into the
	// day, when the flight is regulated; Regulation and Cause name why.
	CTOT       int
	Regulation string
	Cause      *atfm.Cause
	// Cancelled says the plan cancels the flight; Reason says why and Code
	// is the record's letter (A carrier, B weather, C airspace).
	Cancelled bool
	Reason    string
	Code      string
	// Duty is which of the tail's crew duties flies the leg; Extended says
	// the crew needed the two-hour extension; Reserve says a reserve crew
	// was called at the base, which is what the extra delay is.
	Duty     int
	Extended bool
	Reserve  bool
}

// Cell is one weather system: a centre, a radius and a window during
// which the airports under it accept arrivals at a fraction of their rate.
type Cell struct {
	Name     string   `json:"name"`
	Lat      float64  `json:"lat"`
	Lon      float64  `json:"lon"`
	RadiusKM float64  `json:"radius_km"`
	Start    int      `json:"start"`
	End      int      `json:"end"`
	Factor   float64  `json:"factor"`
	Airports []string `json:"airports"`
}

// Regulation is one ATFM regulation: an airport's arrivals in a window
// held to a rate, and what it cost.
type Regulation struct {
	Name       string      `json:"name"`
	Airport    string      `json:"airport"`
	Start      int         `json:"start"`
	End        int         `json:"end"`
	Rate       int         `json:"rate"`
	NormalRate int         `json:"normal_rate"`
	Cause      *atfm.Cause `json:"-"`
	// Mode is the regime a slot given back is shared out under: ModeCASA
	// or ModeGDP. See slots.go.
	Mode      string `json:"mode,omitempty"`
	CauseText string `json:"cause"`
	Flights   int    `json:"flights"`
	DelayMin  int    `json:"delay_min"`
	// Recorded says the regulation is read from a record's causes: the
	// record gives its flights and their minutes, and no rate.
	Recorded bool `json:"recorded,omitempty"`
	// book is the regulation's slot list; nil for a recorded regulation,
	// whose slots are read from the record and do not move.
	book *slotBook
}

// Summary is the day's plan in numbers, for the instruments.
type Summary struct {
	Flights      int `json:"flights"`
	Cells        int `json:"cells"`
	Regulations  int `json:"regulations"`
	Slotted      int `json:"slotted"`
	SlotDelayMin int `json:"slot_delay_min"`
	LateAircraft int `json:"late_aircraft"`
	Duties       int `json:"duties"`
	Extended     int `json:"extended"`
	Reserves     int `json:"reserves"`
	TimedOut     int `json:"timed_out"`
	Cancelled    int `json:"cancelled"`
}

// Plan is the day.
type Plan struct {
	Day         time.Time
	Replay      bool
	Flights     map[string]*Flight
	Weather     []Cell
	Regulations []Regulation
	Summary     Summary
	// Staff, when set, is the carriers' crew rosters: who flies each duty
	// and whether a reserve answers. Unset, any crew flies and reserves
	// wait at every carrier's hub.
	Staff Staff
	// MinTurn, when set, is the least time the aircraft of a leg needs on
	// the ground before it: the type's turnaround for the carrier's way
	// of working. Unset, every aircraft turns in MinTurnMin.
	MinTurn func(f world.Flight) int
	// mu guards Flights once the plan is in use: whoever runs a carrier may
	// change a flight's fate (call reserves, take a slot improvement) while
	// the simulation reads it.
	mu sync.RWMutex
	// released are the flights whose cancellation the world has heard:
	// they hold no slot. ready are the flights that have reported ready
	// and may take an earlier slot at short notice.
	released, ready map[string]bool
	// rec is the fate the record gives each flight of a recorded day, as
	// the plan was built. It does not change; see record.go.
	rec map[string]Flight
	// rot caches the schedule's rotations for the manifest the plan was
	// built from: a day with thousands of cancellations works thousands of
	// tails again, and each must not cost a pass over every flight.
	rotMu  sync.Mutex
	rotOf  *world.Manifest
	rotAll map[string][]world.Flight
}

// Update changes one flight's fate under the lock.
func (p *Plan) Update(f world.Flight, fn func(*Flight)) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	pf, ok := p.Flights[Key(f)]
	if !ok {
		return false
	}
	fn(pf)
	return true
}

// Key names a flight the way the plan does: carrier, number and boarding
// point, because one number flies several legs a day.
func Key(f world.Flight) string { return f.Carrier + strings.TrimLeft(f.Number, "0") + "/" + f.From }

// Of is a flight's fate; the zero fate for one the plan never saw.
func (p *Plan) Of(f world.Flight) Flight {
	if p == nil {
		return Flight{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if pf, ok := p.Flights[Key(f)]; ok {
		return *pf
	}
	return Flight{}
}

// Lookup is a flight's fate and whether the plan knows the flight.
func (p *Plan) Lookup(f world.Flight) (Flight, bool) {
	if p == nil {
		return Flight{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	pf, ok := p.Flights[Key(f)]
	if !ok {
		return Flight{}, false
	}
	return *pf, true
}

// Own is the flight's own delay model: what the carrier does to itself.
type Own func(f world.Flight, day time.Time) (dep, arr int)

// The plan's constants: the taxi time a CTOT stands off from off-block, the
// minimum turnaround a tail needs, the report lead and release a crew has,
// the reserve callout, and how far a slot may push a flight before the
// regulation would suspend it instead.
const (
	TaxiMin      = 15
	MinTurnMin   = 30
	ReportLead   = 60 * time.Minute
	Release      = 15 * time.Minute
	ReserveCall  = 90
	MaxSlotDelay = 180
	// LongHaulMin is the block time from which a leg is flown augmented.
	LongHaulMin = 8 * 60
)

// Build computes the day.
func Build(m *world.Manifest, day time.Time, own Own) *Plan {
	return BuildWith(m, day, own, Options{})
}

// BuildWith computes the day with a scenario's weather, ground stops and
// cancellations in place of the drawn ones, and a crew roster.
func BuildWith(m *world.Manifest, day time.Time, own Own, opts Options) *Plan {
	p := &Plan{Day: day, Replay: m.Replay != nil, Flights: map[string]*Flight{}, Staff: opts.Staff, MinTurn: opts.MinTurn, released: map[string]bool{}, ready: map[string]bool{}}
	for _, f := range m.Flights {
		pf := &Flight{}
		if f.Actual != nil {
			pf.DepDelay, pf.ArrDelay = f.Actual.DepDelay, f.Actual.ArrDelay
			pf.Own = pf.DepDelay
			if f.Actual.Cancelled {
				pf.Cancelled, pf.Code, pf.Reason = true, f.Actual.CancelCode, "cancelled as recorded, code "+f.Actual.CancelCode
			}
		} else if own != nil {
			pf.Own, pf.ArrDelay = own(f, day)
			pf.DepDelay = pf.Own
		}
		if reason, ok := opts.Cancel[Key(f)]; ok && !pf.Cancelled {
			pf.Cancelled, pf.Code, pf.Reason = true, "A", reason
		}
		if pf.Cancelled {
			// Cancelled before the day: the world already knows, and the
			// flight takes no slot.
			p.released[Key(f)] = true
		}
		p.Flights[Key(f)] = pf
	}
	p.Summary.Flights = len(m.Flights)
	if p.Replay {
		p.recordedSlots(m)
		p.keepRecord(m)
	} else {
		switch {
		case opts.Weather != nil:
			p.Weather = placeCells(m, opts.Weather)
			p.Summary.Cells = len(p.Weather)
		case !opts.Calm:
			p.weather(m)
		}
		p.regulate(m, p.Weather, -1)
		p.groundStops(m, opts.GroundStops, -1)
		p.rotate(m)
	}
	p.crews(m)
	for _, pf := range p.Flights {
		if pf.Cancelled {
			p.Summary.Cancelled++
		}
	}
	return p
}

// hash is the plan's deterministic draw.
func hash(parts ...string) uint64 {
	var h uint64 = 1469598103934665603
	for _, s := range parts {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= '/'
		h *= 1099511628211
	}
	return h
}

// weather draws the day's cells: two to four systems centred on busy
// airports, each a few hundred kilometres across for three to six hours,
// cutting arrival rates to between half and three quarters.
func (p *Plan) weather(m *world.Manifest) {
	arrivals := map[string]int{}
	for _, f := range m.Flights {
		arrivals[f.To]++
	}
	byIATA := map[string]world.Airport{}
	var busy []world.Airport
	for _, a := range m.Airports {
		byIATA[a.IATA] = a
		if arrivals[a.IATA] >= 20 {
			busy = append(busy, a)
		}
	}
	if len(busy) == 0 {
		return
	}
	sort.Slice(busy, func(i, j int) bool {
		if arrivals[busy[i].IATA] != arrivals[busy[j].IATA] {
			return arrivals[busy[i].IATA] > arrivals[busy[j].IATA]
		}
		return busy[i].IATA < busy[j].IATA
	})
	if len(busy) > 60 {
		busy = busy[:60]
	}
	dayKey := p.Day.Format("20060102")
	n := 2 + int(hash(dayKey, "cells")%3)
	used := map[string]bool{}
	for i := 0; i < n; i++ {
		h := hash(dayKey, "cell", fmt.Sprint(i))
		centre := busy[int(h%uint64(len(busy)))]
		if used[centre.IATA] {
			continue
		}
		used[centre.IATA] = true
		c := Cell{
			Name: fmt.Sprintf("%s%s", centre.IATA, string(rune('A'+i))), Lat: centre.Lat, Lon: centre.Lon,
			RadiusKM: 200 + float64(h>>8%300), Start: 6*60 + int(h>>16%(14*60)),
			Factor: 0.5 + float64(h>>24%26)/100,
		}
		c.End = c.Start + 180 + int(h>>32%180)
		for _, a := range m.Airports {
			if arrivals[a.IATA] > 0 && distKM(c.Lat, c.Lon, a.Lat, a.Lon) <= c.RadiusKM {
				c.Airports = append(c.Airports, a.IATA)
			}
		}
		sort.Strings(c.Airports)
		p.Weather = append(p.Weather, c)
	}
	p.Summary.Cells = len(p.Weather)
}

func distKM(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	toRad := math.Pi / 180
	dLat := (lat2 - lat1) * toRad
	dLon := (lon2 - lon1) * toRad
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*toRad)*math.Cos(lat2*toRad)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// regulate runs the flow management over every airport under the cells:
// its arrivals in the window are held to the reduced rate. The regulation
// is a list of slots, one every 60/rate minutes; each arrival takes the
// first free slot at or after its scheduled time, first planned first
// served, and one that has to wait gets a calculated take-off time -- its
// off-block plus the wait plus the taxi -- with the weather cause. A
// flight whose cancellation the world has heard takes no slot. A flight
// that has left by `now` (minutes into the day; -1 before the day) keeps
// its fate and holds the slot it will land in: a cell that develops in
// the afternoon slots the arrivals still on the ground behind the ones in
// the air. The slot lists are kept; see slots.go for what happens to a
// slot that is given back.
func (p *Plan) regulate(m *world.Manifest, cells []Cell, now int) {
	icao, country := map[string]string{}, map[string]string{}
	for _, a := range m.Airports {
		icao[a.IATA] = a.ICAO
		country[a.IATA] = a.Country
	}
	arrivalsAt := map[string][]world.Flight{}
	for _, f := range m.Flights {
		arrivalsAt[f.To] = append(arrivalsAt[f.To], f)
	}
	if p.released == nil {
		p.released = map[string]bool{}
	}
	for _, c := range cells {
		for _, ap := range c.Airports {
			arr := arrivalsAt[ap]
			if len(arr) == 0 {
				continue
			}
			// The airport's normal rate is its busiest hour of arrivals.
			perHour := map[int]int{}
			for _, f := range arr {
				perHour[(f.ArrMin/60)%24]++
			}
			normal := 0
			for _, n := range perHour {
				normal = max(normal, n)
			}
			if normal < 4 {
				continue
			}
			rate := max(1, int(math.Floor(float64(normal)*c.Factor)))
			period := "M"
			switch {
			case c.Start >= 21*60 || c.Start < 5*60:
				period = "N"
			case c.Start >= 12*60:
				period = "A"
			case c.Start < 7*60:
				period = "E"
			}
			loc := icao[ap]
			if loc == "" {
				loc = ap
			}
			reg := Regulation{Name: p.regName(fmt.Sprintf("%sA%02d%s", loc, p.Day.Day(), period)), Airport: ap, Start: c.Start, End: c.End,
				Rate: rate, NormalRate: normal, Cause: atfm.NewCause(atfm.CauseWeather, 'A'), Mode: modeFor(country[ap])}
			reg.CauseText = reg.Cause.String()
			book := newSlotBook(float64(c.Start), 60.0/float64(rate), false)
			var held []world.Flight
			for _, f := range arr {
				if p.released[Key(f)] || p.Flights[Key(f)] == nil {
					continue
				}
				if f.ArrMin >= c.Start && f.ArrMin < c.End {
					held = append(held, f)
				}
			}
			sort.Slice(held, func(i, j int) bool {
				if held[i].ArrMin != held[j].ArrMin {
					return held[i].ArrMin < held[j].ArrMin
				}
				return Key(held[i]) < Key(held[j])
			})
			for _, f := range held {
				key := Key(f)
				pf := p.Flights[key]
				if now >= 0 && f.DepMin+pf.DepDelay <= now {
					// In the air already: it lands when it lands, and the
					// flights behind it are rationed around it.
					book.take(f, float64(f.ArrMin+pf.ArrDelay))
					book.frozen[key] = true
					continue
				}
				at := book.take(f, float64(f.ArrMin))
				if d := book.wait(f, book.slot[key], float64(f.ArrMin)); d > 0 && at > float64(f.ArrMin) {
					book.delay[key] = d
				}
			}
			reg.book = book
			reg.Flights, reg.DelayMin = book.counts()
			if reg.Flights == 0 {
				continue
			}
			p.Regulations = append(p.Regulations, reg)
			p.Summary.Regulations++
			for _, f := range held {
				if p.settle(f) {
					p.hold(f)
				}
			}
		}
	}
	p.recount()
}

// RecordedRegulation is the least number of flights that a record must
// hold into one airport in one part of the day, for one cause, before the
// plan calls it a regulation. A record gives each flight its minutes of
// airspace and of weather delay, and does not say which programme held
// it. A programme holds many flights. In the record of 26 November 2025,
// half of the 524 groups are 1 flight, and the groups of 5 or more hold 2
// in 3 of the flights: Chicago's has 235. The number is the world's.
const RecordedRegulation = 5

// recordedSlots reads the record's causes back into slots: a flight the
// record delays for the national airspace or for weather was held, and
// the plan says for which cause. Where the record holds
// RecordedRegulation flights or more together, the plan names the
// regulation and gives each its calculated take-off time. A flight held
// on its own keeps its minutes and its cause, and no regulation.
func (p *Plan) recordedSlots(m *world.Manifest) {
	icao := map[string]string{}
	for _, a := range m.Airports {
		icao[a.IATA] = a.ICAO
	}
	regs := map[string]*Regulation{}
	held := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if f.Actual == nil || f.Actual.Cancelled {
			continue
		}
		var cause *atfm.Cause
		mins := 0
		switch {
		case f.Actual.Weather >= 15 && f.Actual.Weather >= f.Actual.NAS:
			cause, mins = atfm.NewCause(atfm.CauseWeather, 'A'), f.Actual.Weather
		case f.Actual.NAS >= 15:
			cause, mins = atfm.NewCause(atfm.CauseATCCapacity, 'A'), f.Actual.NAS
		default:
			continue
		}
		loc := icao[f.To]
		if loc == "" {
			loc = f.To
		}
		period := "M"
		if f.ArrMin >= 12*60 {
			period = "A"
		}
		if f.ArrMin >= 21*60 {
			period = "N"
		}
		name := fmt.Sprintf("%sA%02d%s", loc, p.Day.Day(), period)
		group := name + cause.String()
		reg := regs[group]
		if reg == nil {
			reg = &Regulation{Name: name, Airport: f.To, Start: f.ArrMin, End: f.ArrMin, Cause: cause, CauseText: cause.String(), Recorded: true}
			regs[group] = reg
		}
		// The window is the hours that its flights were due in.
		reg.Start, reg.End = min(reg.Start, (f.ArrMin/60)*60), max(reg.End, (f.ArrMin/60+1)*60)
		pf := p.Flights[Key(f)]
		pf.ATFM, pf.Cause = mins, cause
		held[group] = append(held[group], f)
		reg.Flights++
		reg.DelayMin += mins
	}
	groups := make([]string, 0, len(regs))
	for k := range regs {
		groups = append(groups, k)
	}
	sort.Strings(groups)
	for _, k := range groups {
		// Every flight that the record holds is counted, in a regulation
		// or not.
		p.Summary.Slotted += regs[k].Flights
		p.Summary.SlotDelayMin += regs[k].DelayMin
		if regs[k].Flights < RecordedRegulation {
			continue
		}
		reg := *regs[k]
		// 2 causes at 1 airport in 1 part of the day are 2 regulations,
		// and each has a name of its own.
		reg.Name = p.regName(reg.Name)
		for _, f := range held[k] {
			pf := p.Flights[Key(f)]
			pf.Regulation = reg.Name
			pf.CTOT = f.DepMin + pf.DepDelay + TaxiMin
		}
		p.Regulations = append(p.Regulations, reg)
	}
	p.Summary.Regulations = len(p.Regulations)
}

// regName is a regulation's name, with a number after it when the day
// already has a regulation of that name.
func (p *Plan) regName(name string) string {
	taken := func(n string) bool {
		for i := range p.Regulations {
			if p.Regulations[i].Name == n {
				return true
			}
		}
		return false
	}
	if !taken(name) {
		return name
	}
	for i := 2; ; i++ {
		if n := fmt.Sprintf("%s%d", name, i); !taken(n) {
			return n
		}
	}
}

// Replan recomputes a tail's fate after someone changed one of its legs:
// a cancellation, a retime, reserves called. The legs' own delays, slots
// and reserve callouts stand; the late-aircraft chain and the crews'
// legality are worked again down the tail, and a leg whose crew now times
// out away from the base is cancelled for crew, as the boot plan would
// have. It returns the legs whose fate changed, for the world to announce.
func (p *Plan) Replan(m *world.Manifest, carrier, tail string) []world.Flight {
	if p == nil || tail == "" {
		return nil
	}
	legs := p.rotation(m, carrier, tail)
	if len(legs) == 0 {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	before := map[string]Flight{}
	for _, f := range legs {
		if pf := p.Flights[Key(f)]; pf != nil {
			before[Key(f)] = *pf
			// Back to the leg's own fate: what the carrier, the slot and a
			// reserve callout did to it, without the chain. On a recorded
			// day that is the record, and what was added to it.
			if p.Staff != nil {
				// The roster calls the reserves again as it works the tail.
				pf.Reserve = false
			}
			pf.LateAircraft = 0
			pf.DepDelay, pf.ArrDelay = p.standing(f, pf)
			if strings.HasPrefix(pf.Reason, "crew") {
				// A crew cancellation from before is worked again below.
				pf.Cancelled, pf.Reason, pf.Code = false, "", ""
			}
		}
	}
	sub := &world.Manifest{Carriers: m.Carriers, Flights: legs}
	if p.Staff != nil {
		p.Staff.Release(carrier, tail)
	}
	p.rotate(sub)
	p.crews(sub)
	var changed []world.Flight
	for _, f := range legs {
		pf := p.Flights[Key(f)]
		if pf == nil {
			continue
		}
		b := before[Key(f)]
		if b.DepDelay != pf.DepDelay || b.ArrDelay != pf.ArrDelay || b.Cancelled != pf.Cancelled || b.Reserve != pf.Reserve || b.Reason != pf.Reason {
			changed = append(changed, f)
		}
	}
	return changed
}

// rotation is one tail's legs in departure order, from the cache when the
// manifest is the one last asked about.
func (p *Plan) rotation(m *world.Manifest, carrier, tail string) []world.Flight {
	p.rotMu.Lock()
	defer p.rotMu.Unlock()
	if p.rotOf != m || p.rotAll == nil {
		p.rotOf, p.rotAll = m, rotations(m)
	}
	return p.rotAll[carrier+"/"+tail]
}

// rotations groups a carrier's flights by tail in departure order.
func rotations(m *world.Manifest) map[string][]world.Flight {
	tails := map[string][]world.Flight{}
	for _, f := range m.Flights {
		if f.Tail == "" {
			continue
		}
		tails[f.Carrier+"/"+f.Tail] = append(tails[f.Carrier+"/"+f.Tail], f)
	}
	for k := range tails {
		legs := tails[k]
		sort.Slice(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
		tails[k] = legs
	}
	return tails
}

// rotate passes a late aircraft's delay to its next leg: a departure
// cannot leave before the aircraft has arrived and turned. The turn is
// the type's minimum for the carrier, and never more than the time the
// schedule itself gave the aircraft: a schedule that plans a turn is
// taken to know its own ground operation. What the schedule gave beyond
// the minimum is the slack that absorbs a late arrival.
func (p *Plan) rotate(m *world.Manifest) {
	for _, legs := range rotations(m) {
		prevIn, prevSched := -1, -1
		var prev world.Flight
		for _, f := range legs {
			pf := p.Flights[Key(f)]
			if pf.Cancelled {
				prevIn, prevSched = -1, -1
				continue
			}
			dep := f.DepMin + pf.DepDelay
			turn := MinTurnMin
			if p.MinTurn != nil {
				turn = p.MinTurn(f)
			}
			if prevSched >= 0 && f.DepMin-prevSched < turn {
				turn = max(f.DepMin-prevSched, 0)
			}
			if prevSched >= 0 {
				turn = p.recordedTurn(prev, f, turn)
			}
			prev = f
			if prevIn >= 0 && prevIn+turn > dep {
				late := prevIn + turn - dep
				pf.LateAircraft = late
				pf.DepDelay += late
				pf.ArrDelay += late
				p.Summary.LateAircraft++
			}
			prevIn, prevSched = f.ArrMin+pf.ArrDelay, f.ArrMin
		}
	}
}

// crews gives each tail its crews. The tail's day is cut into duties as
// scheduled: a duty runs as many legs as Part 117 allows, then a fresh
// crew takes the aircraft. A long-haul leg is a duty of its own, flown
// augmented. When the plan has a roster, each duty is staffed by name, and
// a duty no legal crew can be found for is cancelled for crew. Then each
// duty is checked again with the day's delays (and, with a roster, against
// the named crew's own history): one that only fits on the two-hour
// extension is noted, and one that does not fit at all is either rescued
// by a reserve crew where one answers -- at the carrier's hub without a
// roster, at a crew base with reserves left with one -- or cancelled for
// crew, a carrier-caused cancellation, code A. On a recorded day the
// duties are reported and nothing is cancelled: the record already says
// what did not fly. The exception is a duty that the record kept and a
// change to the day breaks; see record.go. Tails are worked in a fixed
// order so every machine staffs the same crews.
func (p *Plan) crews(m *world.Manifest) {
	hubs := map[string]string{}
	for _, c := range m.Carriers {
		hubs[c.Designator] = c.Hub
	}
	rot := rotations(m)
	keys := make([]string, 0, len(rot))
	for k := range rot {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := rot[keys[i]][0], rot[keys[j]][0]
		if a.DepMin != b.DepMin {
			return a.DepMin < b.DepMin
		}
		return keys[i] < keys[j]
	})
	for _, k := range keys {
		p.crewTail(rot[k], hubs)
	}
}

// cutDuty is one duty of a tail's day as scheduled: the legs, by index.
type cutDuty struct {
	idx  []int
	long bool
}

// cut divides a tail's legs into duties as scheduled.
func (p *Plan) cut(legs []world.Flight) []cutDuty {
	var out []cutDuty
	var cur crew.Duty
	var idx []int
	flush := func() {
		if len(idx) > 0 {
			out = append(out, cutDuty{idx: idx})
			idx = nil
		}
	}
	for i, f := range legs {
		leg := crew.Leg{Flight: f.Carrier + f.Number, Depart: p.at(f.DepMin), Arrive: p.at(f.ArrMin)}
		// A long-haul leg flies with an augmented crew: relief pilots and
		// rest on board, its own duty, outside Table B (Part 117 Table C
		// allows up to seventeen hours with four pilots). The unaugmented
		// tables would cancel every eleven-hour flight.
		if f.ArrMin-f.DepMin >= LongHaulMin {
			flush()
			out = append(out, cutDuty{idx: []int{i}, long: true})
			continue
		}
		if len(idx) > 0 {
			trial := cur
			trial.Legs = append(append([]crew.Leg(nil), cur.Legs...), leg)
			if v := trial.Check(); !v.Legal || v.Extended {
				flush()
			}
		}
		if len(idx) == 0 {
			cur = crew.Duty{Rules: crew.Part117, Report: p.at(f.DepMin).Add(-ReportLead), Release: Release}
		}
		cur.Legs = append(cur.Legs, leg)
		idx = append(idx, i)
	}
	flush()
	return out
}

func (p *Plan) at(min int) time.Time { return p.Day.Add(time.Duration(min) * time.Minute) }

// The times a duty is described at: the schedule's, the day's as it now
// stands, or the record's.
const (
	asScheduled = iota
	asFlown
	asRecorded
)

// ref describes a duty to the roster: the legs given, at scheduled times,
// as the day has them, or as the record has them.
func (p *Plan) ref(legs []world.Flight, idx []int, n, relief int, long bool, times int, report time.Time) DutyRef {
	f := legs[idx[0]]
	r := DutyRef{Carrier: f.Carrier, Tail: f.Tail, N: n, Relief: relief, LongHaul: long, Equipment: f.Equipment, Seats: f.Seats, From: f.From, To: legs[idx[len(idx)-1]].To}
	r.Duty = crew.Duty{Rules: crew.Part117, Report: report, Release: Release}
	for _, i := range idx {
		g := legs[i]
		pf := p.Flights[Key(g)]
		r.Keys = append(r.Keys, Key(g))
		fate := *pf
		if rec, ok := p.rec[Key(g)]; ok && times == asRecorded {
			fate = rec
		}
		if times != asScheduled && fate.Cancelled {
			continue
		}
		dep, arr := g.DepMin, g.ArrMin
		if times != asScheduled {
			dep, arr = dep+fate.DepDelay, arr+fate.ArrDelay
		}
		r.Duty.Legs = append(r.Duty.Legs, crew.Leg{Flight: g.Carrier + g.Number, Depart: p.at(dep), Arrive: p.at(arr)})
		r.Seats = max(r.Seats, g.Seats)
	}
	return r
}

func (p *Plan) crewTail(legs []world.Flight, hubs map[string]string) {
	duties := p.cut(legs)
	staff := p.Staff
	// Staffed as scheduled.
	for n, d := range duties {
		for _, i := range d.idx {
			p.Flights[Key(legs[i])].Duty = n + 1
		}
		p.Summary.Duties++
		if staff == nil {
			continue
		}
		ok, reason := staff.Assign(p.ref(legs, d.idx, n+1, 0, d.long, asScheduled, p.at(legs[d.idx[0]].DepMin).Add(-ReportLead)))
		if ok || p.Replay {
			continue
		}
		for _, i := range d.idx {
			if pf := p.Flights[Key(legs[i])]; !pf.Cancelled {
				pf.Cancelled, pf.Code, pf.Reason = true, "A", "crew: "+reason
				p.Summary.TimedOut++
			}
		}
	}
	// As the day runs.
	for n, d := range duties {
		report := p.at(legs[d.idx[0]].DepMin).Add(-ReportLead)
		start, relief := 0, 0
		for k, i := range d.idx {
			f := legs[i]
			pf := p.Flights[Key(f)]
			if pf.Cancelled {
				continue
			}
			check := func(times int) crew.Verdict {
				r := p.ref(legs, d.idx[start:k+1], n+1, relief, d.long, times, report)
				switch {
				case staff != nil:
					return staff.Check(r)
				case !d.long:
					return r.Duty.Check()
				}
				return crew.Verdict{Legal: true}
			}
			v := check(asFlown)
			enforce := !p.Replay
			if !v.Legal && p.Replay && p.changed(legs, d.idx[start:k+1]) {
				// A change to a recorded day made this duty later. It is held
				// to the limits when the record's own times kept them.
				enforce = check(asRecorded).Legal
				// The roster keeps the last check's verdict for the reserves.
				v = check(asFlown)
			}
			switch {
			case v.Legal && v.Extended:
				pf.Extended = true
				p.Summary.Extended++
			case !v.Legal && enforce:
				// A reserve crew reports for the rest of the duty; the
				// flight waits for them.
				rreport := p.at(f.DepMin + pf.DepDelay + ReserveCall).Add(-ReportLead)
				answered := false
				if staff != nil {
					answered = staff.Reserve(p.ref(legs, d.idx[k:], n+1, relief+1, d.long, asFlown, rreport), f.From)
				} else {
					answered = hubs[f.Carrier] == f.From
				}
				if answered {
					pf.Reserve = true
					pf.DepDelay += ReserveCall
					pf.ArrDelay += ReserveCall
					p.Summary.Reserves++
					p.Summary.Duties++
					start, relief, report = k, relief+1, rreport
				} else {
					pf.Cancelled, pf.Code = true, "A"
					pf.Reason = "crew duty limit: " + v.Reason
					p.Summary.TimedOut++
				}
			case !v.Legal:
				pf.Extended = true
				p.Summary.TimedOut++
			}
		}
	}
}
