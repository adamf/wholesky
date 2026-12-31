package dayplan

import (
	"fmt"
	"math"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/mel"
	"github.com/adamf/wholesky/internal/world"
)

// Defects. An aircraft in service finds defects: a pump that does not run,
// a light that does not come on. A defect that the carrier's minimum
// equipment list lets the aircraft fly with is deferred. The aircraft
// flies with the limit of the item, and the defect is closed at a
// maintenance station of the carrier before the repair interval of the
// item ends. An aircraft whose defect is over its interval does not fly.
//
// The deferral, its repair category, the day by which it is closed and
// the check of a limit against a leg are jetway's (pkg/mel). The plan has
// what the world makes up: which aircraft finds which defect and when,
// the list of items, the hours of work, the parts, and what the weather
// and the route of a leg need of the aircraft.
//
// A defect that cannot be deferred is not here. 1 flight in 150 has its
// aircraft go technical after check-in opens, and a spare or a smaller
// aircraft takes the flight (internal/sim).
//
// The numbers of this file are the world's own, except where a comment
// names a page. docs/noc.md has each with its source.
const (
	// DefectIn is the aircraft among which 1 finds a defect that can be
	// deferred on a day.
	DefectIn = 8
	// PartDays is the days from the order of a part to the day on which it
	// is at the station where the aircraft stands.
	PartDays = 1
	// PartStock is the stations among which 1 has the part of a defect in
	// its store. The hub of the carrier has each part.
	PartStock = 2
	// FixWait is the longest delay, in minutes, that the desk of a carrier
	// that nobody runs gives a flight to fix a defect at the gate.
	FixWait = 120
	// LabourRate is the cost of 1 hour of work of 1 mechanic, in cents, and
	// Mechanics the mechanics who work on 1 defect.
	LabourRate = 9000
	Mechanics  = 2
	// ShipCost is the cost of sending a part to a station that does not
	// have it, in cents.
	ShipCost = 150000
	// LowVisibility is the share of an airport's arrival rate at or under
	// which the weather system that cuts it is fog: an aircraft needs an
	// automatic landing there. FogRVR is the runway visual range in such a
	// system, in metres.
	LowVisibility = 0.60
	FogRVR        = 300
	// DivertKMH is the speed of an aircraft with 1 engine inoperative, in
	// kilometres in an hour: 400 knots.
	DivertKMH = 741
	// HighBlock is the block time, in minutes, from which a leg needs a
	// flight level above LowLevel to have the fuel for it, and HighLevel
	// the level that it then needs.
	HighBlock = 180
	LowLevel  = 250
	HighLevel = 330
	// SeedDays is the days before the first day whose defects the plan
	// draws for an aircraft that begins with no state.
	SeedDays = 3
)

// Contaminated is the name of what a leg needs when snow or freezing rain
// is at its destination: a landing on a runway that is not dry.
const Contaminated = "landing on a contaminated runway"

// ListItem is 1 item of the world's equipment list: an item as jetway has
// it, and what the world makes up for it.
type ListItem struct {
	mel.Item
	// Share is the item's part of the defects that are found, in 1,000.
	Share int `json:"share"`
	// Work is the minutes of work that close a defect of the item. Part
	// says the work needs a part, and PartCost is the price of that part in
	// cents.
	Work     int   `json:"work_min"`
	Part     bool  `json:"part,omitempty"`
	PartCost int64 `json:"part_cost,omitempty"`
	// Limit is the limit of the item in words; "" for an item with none.
	Limit string `json:"limit,omitempty"`
}

// equipmentList is the world's equipment list. It is 1 list for each type
// and each carrier. The numbers of the items are chapters of the ATA
// numbering with a section of the world's own.
var equipmentList = []ListItem{
	{Item: mel.Item{Number: "21-52", Title: "air conditioning pack", Category: mel.C, Installed: 2, Required: 1, Maintenance: true, Operations: true,
		Limits: mel.Limits{MaxLevel: LowLevel}}, Share: 40, Work: 180, Part: true, PartCost: 2500000,
		Limit: "no flight above flight level 250: no leg of more than 180 minutes"},
	{Item: mel.Item{Number: "22-11", Title: "automatic landing system", Category: mel.C, Operations: true,
		Limits: mel.Limits{MinRVR: 550}}, Share: 40, Work: 120, Part: true, PartCost: 1500000,
		Limit: "no landing with a runway visual range under 550 m"},
	{Item: mel.Item{Number: "28-22", Title: "fuel pump of the centre tank", Category: mel.C, Installed: 2, Required: 1, Maintenance: true, Operations: true,
		Limits: mel.Limits{MaxFlight: 300}}, Share: 30, Work: 150, Part: true, PartCost: 800000,
		Limit: "no flight of more than 300 minutes"},
	{Item: mel.Item{Number: "49-11", Title: "auxiliary power unit", Category: mel.C, Installed: 1, Maintenance: true, Operations: true,
		Limits: mel.Limits{MaxDiversion: 60}}, Share: 50, Work: 240, Part: true, PartCost: 3000000,
		Limit: "no route more than 60 minutes from an airport"},
	{Item: mel.Item{Number: "78-31", Title: "thrust reverser", Category: mel.C, Installed: 2, Required: 1, Maintenance: true, Operations: true,
		Limits: mel.Limits{Without: []string{Contaminated}}}, Share: 30, Work: 180, Part: true, PartCost: 2000000,
		Limit: "no landing in snow or freezing rain"},
	{Item: mel.Item{Number: "30-41", Title: "windshield heat", Category: mel.B, Installed: 2, Required: 1, Operations: true}, Share: 60, Work: 150, Part: true, PartCost: 900000},
	{Item: mel.Item{Number: "34-41", Title: "weather radar display", Category: mel.B, Installed: 2, Required: 1}, Share: 60, Work: 90, Part: true, PartCost: 600000},
	{Item: mel.Item{Number: "23-31", Title: "passenger address handset", Category: mel.C}, Share: 110, Work: 45},
	{Item: mel.Item{Number: "25-21", Title: "passenger seat", Category: mel.C}, Share: 180, Work: 60},
	{Item: mel.Item{Number: "33-41", Title: "exterior light", Category: mel.C}, Share: 130, Work: 45, Part: true, PartCost: 40000},
	{Item: mel.Item{Number: "38-31", Title: "lavatory", Category: mel.C}, Share: 110, Work: 90},
	{Item: mel.Item{Number: "25-31", Title: "galley oven", Category: mel.D}, Share: 90, Work: 60, Part: true, PartCost: 300000},
	{Item: mel.Item{Number: "33-21", Title: "reading light", Category: mel.D}, Share: 70, Work: 30},
}

// EquipmentList is the world's equipment list.
func EquipmentList() []ListItem {
	out := make([]ListItem, len(equipmentList))
	copy(out, equipmentList)
	return out
}

// listItem is the item of the world's list with a number.
func listItem(number string) (ListItem, bool) {
	for _, it := range equipmentList {
		if it.Number == number {
			return it, true
		}
	}
	return ListItem{}, false
}

// Defect is a defect of an aircraft that was found in service and
// deferred.
type Defect struct {
	mel.Deferral
	// Day is the day of the world on which it was found, and Minute the
	// minute of that day. Last is the last day of the world on which the
	// aircraft may fly with it.
	Day    int `json:"day"`
	Minute int `json:"minute"`
	Last   int `json:"last_day"`
	// Work is the minutes of work that close it.
	Work int `json:"work_min"`
	// Part says the work needs a part. PartAt is the station that ordered
	// the part, and PartDay the day of the world from which the part is at
	// each station where the aircraft stands.
	Part    bool   `json:"part,omitempty"`
	PartAt  string `json:"part_at,omitempty"`
	PartDay int    `json:"part_day,omitempty"`
	// Fix says a seat chose to fix it at the gate: at the next stand at a
	// station that has the part, the aircraft does not leave before the
	// work is done.
	Fix bool `json:"fix,omitempty"`
	// At is the station where it was closed, and Done the minute of the
	// day: below 0 for a minute of the night before. Both are of a defect
	// that the day closed.
	At   string `json:"closed_at,omitempty"`
	Done int    `json:"closed_minute,omitempty"`
	// Gate is the minutes that a flight waited at its gate for the work.
	Gate int `json:"gate_min,omitempty"`
	// Cost is what the work cost, in cents: the labour, the part and the
	// sending of the part.
	Cost int64 `json:"cost,omitempty"`
	// Shipped says a part was sent to a station for it.
	Shipped bool `json:"shipped,omitempty"`
}

// worldEpoch is day 0 of the calendar that the plan gives jetway: jetway
// counts a repair interval in calendar days, and the world counts its days
// from 0.
var worldEpoch = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// worldTime is a minute of a day of the world as a time.
func worldTime(day, minute int) time.Time {
	return worldEpoch.AddDate(0, 0, day).Add(time.Duration(minute) * time.Minute)
}

// worldDay is the day of the world of a time.
func worldDay(t time.Time) int {
	return int(math.Floor(t.Sub(worldEpoch).Hours() / 24))
}

// The policies of a carrier for its defects.
const (
	// FixLimits fixes at the gate a defect whose limit stops a later leg of
	// the aircraft on the day, and defers each other. It is the policy of a
	// carrier that set none.
	FixLimits = "limits"
	// FixAll fixes at the gate each defect that the station can fix.
	FixAll = "fix"
	// FixNone defers each defect.
	FixNone = "defer"
	// OrderDue closes first the defect whose repair interval ends first.
	// It is the order of a carrier that set none.
	OrderDue = "due"
	// OrderLimits closes first a defect that has a limit.
	OrderLimits = "limits"
	// OrderShort closes first the defect with the least work.
	OrderShort = "short"
)

// MxPolicy is what a carrier does with its defects.
type MxPolicy struct {
	// Fix says which defects the carrier fixes at the gate when they are
	// found at a station that can: FixLimits, FixAll or FixNone.
	Fix string `json:"fix"`
	// Order is the order in which a station closes the open defects of an
	// aircraft when the stand does not have the hours for all: OrderDue,
	// OrderLimits or OrderShort.
	Order string `json:"order"`
}

// PolicyFrom is a policy and the minute of the day from which it stands.
type PolicyFrom struct {
	MxPolicy
	From int
}

// FixChoice is what a seat chose for 1 defect, and the minute of the day
// at which it chose.
type FixChoice struct {
	Fix bool
	At  int
}

// startDefects gives a plan that is built its day of the world and the
// carriers' policies.
func (p *Plan) startDefects(opts Options) {
	p.dayN, p.noDefects = opts.DayN, opts.NoDefects
	for _, c := range opts.Checks {
		p.dayN = max(p.dayN, c.Day)
	}
	for carrier, pol := range opts.Defects {
		if p.mxPolicy == nil {
			p.mxPolicy = map[string][]PolicyFrom{}
		}
		p.mxPolicy[carrier] = []PolicyFrom{{MxPolicy: pol, From: -never}}
	}
}

// mxPolicies is each carrier's policy as it stands, for the plan of the
// next day.
func (p *Plan) mxPolicies() map[string]MxPolicy {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if len(p.mxPolicy) == 0 {
		return nil
	}
	out := make(map[string]MxPolicy, len(p.mxPolicy))
	for carrier := range p.mxPolicy {
		out[carrier] = p.policyAt(carrier, never)
	}
	return out
}

func defaultPolicy() MxPolicy { return MxPolicy{Fix: FixLimits, Order: OrderDue} }

// policyAt is the policy of a carrier at a minute of the day.
func (p *Plan) policyAt(carrier string, minute int) MxPolicy {
	pol := defaultPolicy()
	for _, pf := range p.mxPolicy[carrier] {
		if pf.From <= minute {
			pol = pf.MxPolicy
		}
	}
	return pol
}

// MxPolicyOf is the policy of a carrier for its defects, as it stands.
func (p *Plan) MxPolicyOf(carrier string) MxPolicy {
	if p == nil {
		return defaultPolicy()
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.policyAt(carrier, never)
}

// SetMxPolicy sets the policy of a carrier for its defects from a minute
// of the day, and works the carrier's lines again. An empty field leaves
// what the carrier has. A stand that ended before that minute keeps what
// it did. It returns the policy as it stands and the legs whose fate
// changed.
func (p *Plan) SetMxPolicy(m *world.Manifest, carrier string, set MxPolicy, now int) (MxPolicy, []world.Flight, error) {
	if p == nil {
		return MxPolicy{}, nil, fmt.Errorf("the day has no plan")
	}
	switch set.Fix {
	case "", FixLimits, FixAll, FixNone:
	default:
		return MxPolicy{}, nil, fmt.Errorf("no such policy %q: %s, %s or %s", set.Fix, FixLimits, FixAll, FixNone)
	}
	switch set.Order {
	case "", OrderDue, OrderLimits, OrderShort:
	default:
		return MxPolicy{}, nil, fmt.Errorf("no such order %q: %s, %s or %s", set.Order, OrderDue, OrderLimits, OrderShort)
	}
	all, _ := p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	pol := p.policyAt(carrier, never)
	if set.Fix != "" {
		pol.Fix = set.Fix
	}
	if set.Order != "" {
		pol.Order = set.Order
	}
	if p.mxPolicy == nil {
		p.mxPolicy = map[string][]PolicyFrom{}
	}
	p.mxPolicy[carrier] = append(p.mxPolicy[carrier], PolicyFrom{MxPolicy: pol, From: max(now, 0)})
	return pol, p.reworkCarrier(m, all, carrier, now), nil
}

// reworkCarrier works each line of a carrier that has a defect again, and
// returns the legs whose fate changed. The caller holds the lock.
func (p *Plan) reworkCarrier(m *world.Manifest, all map[string][]world.Flight, carrier string, now int) []world.Flight {
	var keys []string
	for _, lk := range p.linesOf(all, carrier) {
		if len(p.maint[lk].Defects) > 0 {
			keys = append(keys, lk)
		}
	}
	seen := map[string]bool{}
	var changed []world.Flight
	for _, lk := range keys {
		if seen[lk] {
			continue
		}
		group := p.group(lk)
		for _, o := range group {
			seen[o] = true
		}
		changed = append(changed, p.reworkLines(m, group, now)...)
	}
	return changed
}

// FixDefect is a choice for 1 defect of an aircraft that the day has and
// has not closed by the minute now: fix it at the gate, or defer it. With
// fix, the aircraft does not leave its next stand at a station that has
// the part before the work is done. It returns the defect and the legs
// whose fate changed. The plan has each defect of the day from its first
// minute: a caller that speaks for a seat asks first whether the defect is
// found (Defects).
func (p *Plan) FixDefect(m *world.Manifest, carrier, tail, id string, fix bool, now int) (Defect, []world.Flight, error) {
	if p == nil {
		return Defect{}, nil, fmt.Errorf("the day has no plan")
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	lk := lineKey(carrier, tail)
	var found *Defect
	for i, d := range p.maint[lk].Defects {
		if (d.ID == id || d.Item.Number == id) && (d.At == "" || d.Done > now) {
			found = &p.maint[lk].Defects[i]
			break
		}
	}
	if found == nil {
		return Defect{}, nil, fmt.Errorf("%s has no open defect %s", tail, id)
	}
	// A desk decides about a leg 150 minutes before it leaves, with what
	// the plan has for the day: it can choose for a defect that the day
	// finds later. The work on a defect begins when the defect is found.
	if p.fix == nil {
		p.fix = map[string]FixChoice{}
	}
	p.fix[found.ID] = FixChoice{Fix: fix, At: max(now, 0)}
	d := *found
	if p.night[lk].Stood {
		// The aircraft has no leg on the day. The choice is for its
		// stand, and no leg changes.
		p.stand(lk, rotations(m, nil)[lk])
		return d, nil, nil
	}
	changed := p.rework(m, lk, now)
	for _, after := range p.maint[lk].Defects {
		if after.ID == d.ID {
			d = after
		}
	}
	return d, changed, nil
}

// mxRun is the defects of 1 aircraft as the pass works it.
type mxRun struct {
	// open is its open defects, and closed those that the day closed.
	open, closed []Defect
	// used is the minutes of the stand at which it is that work took: the
	// work on defects, and the routine check when the stand has done it,
	// as checked says.
	used    int
	checked bool
	// drawn says the day's draw is done, and fresh is the ID of the defect
	// that was found in the stand at which it is.
	drawn bool
	fresh string
	// stops is the legs that a limit of each defect stops, by its ID.
	stops map[string][]string
}

// beginDefects gives an aircraft the defects with which it begins the day.
func (p *Plan) beginDefects(a *acRun, c CheckState) {
	a.mx = mxRun{open: append([]Defect(nil), c.Defects...), closed: append([]Defect(nil), c.Closed...), used: c.Used}
}

// defects says the plan finds defects: a recorded day has none, as it
// holds no aircraft for a check.
func (p *Plan) defects() bool { return !p.Replay && !p.noDefects }

// draw is a draw of this file from some words. The plan's hash changes
// its low bits only with the low bits of its words: 2 days whose numbers
// differ in 1 digit never have the same hash in 8. The draw mixes each bit
// of the hash into each bit of the number.
func draw(parts ...string) uint64 {
	h := hash(parts...)
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	h *= 0xc4ceb9fe1a85ec53
	h ^= h >> 33
	return h
}

// drawDefect is the defect that the aircraft of a name finds on a day of
// the world, when it finds one: the item and the minute of the day.
func drawDefect(lk string, day int) (ListItem, int, bool) {
	d := strconv.Itoa(day)
	if draw(lk, "defect", d)%DefectIn != 0 {
		return ListItem{}, 0, false
	}
	h := draw(lk, "defect item", d)
	n := int(h >> 16 % 1000)
	for _, it := range equipmentList {
		if n < it.Share {
			return it, int(h % (24 * 60)), true
		}
		n -= it.Share
	}
	return ListItem{}, 0, false
}

// Drawn is the defect that the aircraft of a line finds on a day of the
// world, when the draw has one for it: the item, and the minute of the
// day from which it is found. The line is the carrier and the tail:
// "UA/N123". An aircraft that flies at that minute finds the defect when
// it lands.
func Drawn(line string, day int) (ListItem, int, bool) { return drawDefect(line, day) }

// newDefect is a defect of an item that an aircraft finds at a station.
func newDefect(lk string, it ListItem, day, minute int, at string) Defect {
	tail := lk[strings.Index(lk, "/")+1:]
	dl, err := mel.Defer(tail, it.Item, worldTime(day, minute))
	if err != nil {
		// The world's own list has no item that cannot be deferred under.
		panic(err)
	}
	dl.ID, dl.Station = fmt.Sprintf("%s#%d", tail, day), at
	return Defect{Deferral: dl, Day: day, Minute: minute, Last: worldDay(dl.Due) - 1, Work: it.Work, Part: it.Part}
}

// seedDefects is the open defects with which an aircraft begins the first
// day of a plan that has no state for it: the defects that the draw gives
// it on the SeedDays days before, each as old as it is. A defect of the
// day before is open in 1 aircraft of 4, and one of each day before that
// in a quarter as many: an airline closes most defects in the first
// night. The 14 days of docs/noc.md have fewer open on a morning: the
// defect of the day before in 1 aircraft of 6, and that of 2 days before
// in 1 of 88. The first day closes those that are too many.
func seedDefects(lk string, day int) []Defect {
	var out []Defect
	for back := SeedDays; back >= 1; back-- {
		it, minute, ok := drawDefect(lk, day-back)
		if !ok || draw(lk, "defect open", strconv.Itoa(day-back))%(1<<(2*back)) != 0 {
			continue
		}
		out = append(out, newDefect(lk, it, day-back, minute, ""))
	}
	return out
}

// find gives an aircraft the defect of the day, when the day has one for
// it and the aircraft is on the ground by the minute dep. A defect that is
// drawn for a minute at which the aircraft flies is found when it lands.
func (p *Plan) find(a *acRun, dep int) {
	if a.mx.drawn || !p.defects() {
		return
	}
	lk := lineKey(a.carrier, a.name)
	it, minute, ok := drawDefect(lk, p.dayN)
	if !ok {
		a.mx.drawn = true
		return
	}
	// The draw is a minute of a day, and the day is the carrier's.
	minute += p.od.Begins(a.carrier)
	if minute > dep {
		return
	}
	a.mx.drawn = true
	// The interval of a defect counts the days of the carrier: the moment
	// that it is found is of the carrier's day, from its first minute.
	at := max(minute, a.since, 0)
	d := newDefect(lk, it, p.dayN, at-p.od.Begins(a.carrier), a.at)
	d.Minute = at
	a.mx.open, a.mx.fresh = append(a.mx.open, d), d.ID
}

// standState is an aircraft on the ground, for the work that a station
// does on it.
type standState struct {
	carrier string
	// place is the maintenance station where it stands, or "". hub says
	// that station is the hub of the carrier.
	place string
	hub   bool
	// since is the minute at which it came, and all says the stand is not
	// held to its hours: the aircraft does not leave before the work is
	// done, or its line is not held to the hours of a check.
	since int
	all   bool
	// days is the days that it has flown since its check when the stand
	// begins, and used the minutes of the stand that work on defects took.
	// began is the day of the world on which the stand began.
	days, used, began int
	open              []Defect
}

// partThere says the part of a defect is at the station of a stand. The
// hub of the carrier has each part, and 1 other station in PartStock has
// the part of a defect in its store. The first station that does not have
// it orders it, when order says so, and the carrier sends the part to
// where the aircraft is: the part is at each station for a stand that
// begins PartDays days after the stand that ordered it, or later. A part
// is ordered 1 time.
func partThere(d *Defect, st *standState, order bool) bool {
	switch {
	case !d.Part, st.hub:
		return true
	case d.PartAt != "" && st.began >= d.PartDay:
		return true
	case draw(d.ID, "part", st.place)%PartStock == 0:
		return true
	}
	if order && d.PartAt == "" {
		d.PartAt, d.PartDay, d.Shipped = st.place, st.began+PartDays, true
	}
	return false
}

// limited says a defect has a limit on the operation.
func limited(d Defect) bool { return !d.Item.Limits.None() }

// workOrder puts the open defects of an aircraft in the carrier's order:
// the order in which a station closes them when the stand does not have
// the hours for all.
func workOrder(open []Defect, order string) []int {
	idx := make([]int, len(open))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(x, y int) bool {
		a, b := open[idx[x]], open[idx[y]]
		switch order {
		case OrderLimits:
			if limited(a) != limited(b) {
				return limited(a)
			}
		case OrderShort:
			if a.Work != b.Work {
				return a.Work < b.Work
			}
		}
		if a.Last != b.Last {
			return a.Last < b.Last
		}
		return a.ID < b.ID
	})
	return idx
}

// workStand does the work of a stand that ends at the minute dep: it
// closes the open defects that the stand has the time and the parts for,
// and says whether the stand has the hours of the routine check. The
// hours of a stand do 1 thing at a time, and a piece of work that does
// not end in the stand is not begun.
//
// The order is this. First the defects that hold the aircraft: one that
// is over its interval, and one that a seat chose to fix. Then the
// routine check, when the aircraft must have it in the next RouteAhead
// nights. Then the other defects in the carrier's order. The check of an
// aircraft that can wait for it has the hours that are left.
func (p *Plan) workStand(st *standState, dep, day int, fix func(Defect) bool) (check bool, closed []Defect) {
	if st.place == "" {
		return false, nil
	}
	free := dep - st.since - st.used
	if st.all {
		free = never
	}
	pol := p.policyAt(st.carrier, dep)
	at := st.since + st.used
	done := map[int]bool{}
	work := func(i int) {
		d := &st.open[i]
		// The work on a defect that the day found does not begin before the
		// defect is found.
		if d.Day == day && d.Work > dep-d.Minute && !st.all {
			return
		}
		if !partThere(d, st, true) || d.Work > free {
			return
		}
		free -= d.Work
		st.used += d.Work
		if d.Day == day {
			at = max(at, d.Minute)
		}
		if c, chose := p.fix[d.ID]; chose && c.Fix {
			// The work that a seat chose does not begin before the choice.
			at = max(at, c.At)
		}
		at += d.Work
		d.At, d.Done = st.place, min(at, dep)
		d.Closed = worldTime(day, d.Done-p.od.Begins(st.carrier))
		d.Cost = int64(d.Work) * LabourRate * Mechanics / 60
		if it, ok := listItem(d.Item.Number); ok && d.Part {
			d.Cost += it.PartCost
		}
		if d.Shipped {
			d.Cost += ShipCost
		}
		done[i] = true
		closed = append(closed, *d)
	}
	order := workOrder(st.open, pol.Order)
	for _, i := range order {
		if d := st.open[i]; day > d.Last || fix(d) {
			work(i)
		}
	}
	first := st.days >= CheckDays-RouteAhead && free >= CheckHours*60
	if first {
		free -= CheckHours * 60
		at += CheckHours * 60
	}
	for _, i := range order {
		if !done[i] {
			work(i)
		}
	}
	rest := st.open[:0]
	for i, d := range st.open {
		if !done[i] {
			rest = append(rest, d)
		}
	}
	st.open = rest
	return first || free >= CheckHours*60, closed
}

// fixes says a seat chose to fix a defect at the gate, for a stand that
// ends after the minute of the choice.
func (p *Plan) fixes(d Defect, dep int) bool {
	if c, ok := p.fix[d.ID]; ok && c.At < dep {
		return c.Fix
	}
	return d.Fix
}

// standOf is the stand of an aircraft of the pass.
func (p *Plan) standOf(a *acRun) standState {
	st := standState{carrier: a.carrier, since: a.since, days: a.days, used: a.mx.used, open: a.mx.open}
	// An aircraft that is in place had its night at 2 airports. The night
	// was planned at the one where the day before left it, when that is a
	// station (nightOf), and the part of a defect is ordered there.
	switch {
	case a.was != "" && p.station(a.carrier, a.was):
		st.place = a.was
	case p.station(a.carrier, a.at):
		st.place = a.at
	case a.waive:
		st.place = a.at
	}
	st.all, st.hub, st.began = a.waive, p.hubs[a.carrier] == st.place, p.dayN
	if a.since < p.od.Begins(a.carrier) {
		// The stand began on the day before: it is the night of that day,
		// and the aircraft had flown 1 day fewer when it began.
		st.days--
		st.began--
	}
	return st
}

// workDefects does the work of the stand that an aircraft of the pass
// leaves at the minute dep, when it has open defects.
func (p *Plan) workDefects(a *acRun, dep int) {
	st := p.standOf(a)
	check, closed := p.workStand(&st, dep, p.dayN, func(d Defect) bool { return p.fixes(d, dep) || p.gate[d.ID] })
	a.mx.open, a.mx.used = st.open, st.used
	a.mx.closed = append(a.mx.closed, closed...)
	if check {
		a.days, a.done = 0, st.place
		a.checkTook()
	}
}

// checkTook counts the hours of the routine check in the stand at which
// an aircraft is, 1 time: a stand that goes on has them no more for a
// defect.
func (a *acRun) checkTook() {
	if !a.mx.checked {
		a.mx.checked = true
		a.mx.used += CheckHours * 60
	}
}

// dayEnds is what the day does for the maintenance of an aircraft when it
// ends. An aircraft with no open defect that has stood long enough at a
// station has had its check, also when it flew no leg after. The night of
// an aircraft with an open defect is planned as 1 stand, to its first leg
// of the next day (nightOf).
func (p *Plan) dayEnds(a *acRun) MaintState {
	if p.find(a, p.od.Ends(a.carrier)); len(a.mx.open) == 0 {
		p.stood(a, p.od.Ends(a.carrier))
	}
	ms := MaintState{Days: a.days, Done: a.done}
	if len(a.mx.open)+len(a.mx.closed) > 0 {
		ms.Defects = append(append([]Defect(nil), a.mx.closed...), a.mx.open...)
		for i := range ms.Defects {
			if d := &ms.Defects[i]; d.At == "" {
				d.Fix = p.fixes(*d, never)
			}
		}
	}
	if len(a.mx.stops) > 0 {
		ms.Stops = a.mx.stops
	}
	return ms
}

// overInterval is the open defect of an aircraft that is over its repair
// interval on the plan's day: the aircraft does not fly.
func (p *Plan) overInterval(a *acRun) (Defect, bool) {
	for _, d := range a.mx.open {
		if p.dayN > d.Last {
			return d, true
		}
	}
	return Defect{}, false
}

// dueWhy says in words why an aircraft does not fly: it is over the limit
// of its check, or a defect is over its repair interval. It is "" for an
// aircraft that flies.
func (p *Plan) dueWhy(a *acRun) string {
	if p.Replay {
		return ""
	}
	if a.days >= CheckDays {
		return "is due its check"
	}
	if d, ok := p.overInterval(a); ok {
		return fmt.Sprintf("is over the repair interval of a defect: %s %s", d.Item.Number, d.Item.Title)
	}
	return ""
}

// reasonDefect is in the reason of a leg that a limit of a defect stops.
const reasonDefect = "cannot fly this leg with a defect"

// ForLimit says a flight is cancelled because a limit of a defect of its
// aircraft stops the leg.
func (f Flight) ForLimit() bool {
	return f.NoAircraft() && strings.Contains(f.Reason, reasonDefect)
}

// ForInterval says a flight is cancelled because a defect of its aircraft
// is over its repair interval.
func (f Flight) ForInterval() bool {
	return f.NoAircraft() && strings.Contains(f.Reason, "repair interval")
}

// dispatch is what the maintenance of an aircraft does to a leg that it is
// to fly: the stand before the leg ends when the leg leaves. The day's
// defect is found, a defect that the carrier fixes at the gate holds the
// leg, the stand does its work, and the aircraft is checked against the
// leg. It returns why the aircraft does not fly the leg, or "".
func (p *Plan) dispatch(a *acRun, f world.Flight, pf *Flight) string {
	pf.Fix = 0
	dep := f.DepMin + pf.DepDelay
	p.find(a, dep)
	if wait := p.gateFix(a, f, pf, dep); wait > 0 {
		pf.Fix = wait
		pf.DepDelay += wait
		pf.ArrDelay += wait
		dep += wait
	}
	p.stood(a, dep)
	if why := p.dueWhy(a); why != "" {
		return fmt.Sprintf("%s: %s %s", reasonNoAircraft, a.name, why)
	}
	if len(a.mx.open) == 0 {
		return ""
	}
	leg := p.needs(f, pf, a.mx.open)
	for _, d := range a.mx.open {
		if d.Over(leg.Depart, leg.Arrive) {
			// The leg leaves after the midnight at which the interval ends.
			return fmt.Sprintf("%s: %s is over the repair interval of a defect: %s %s", reasonNoAircraft, a.name, d.Item.Number, d.Item.Title)
		}
		why := d.Item.Limits.Stops(leg)
		if len(why) == 0 {
			continue
		}
		if a.mx.stops == nil {
			a.mx.stops = map[string][]string{}
		}
		a.mx.stops[d.ID] = append(a.mx.stops[d.ID], Key(f))
		return fmt.Sprintf("%s: %s %s: %s %s: %s", reasonNoAircraft, a.name, reasonDefect, d.Item.Number, d.Item.Title, why[0].Text)
	}
	return ""
}

// gateFix is the minutes that a leg waits at its gate for the work on
// defects that the carrier fixes at the gate. That work begins when the
// other work of the stand is done, and for a defect that was found in this
// stand no sooner than it was found.
//
// The desk of a carrier that nobody runs fixes a defect at the gate by
// the carrier's policy, when the wait is FixWait minutes or less. A seat's
// choice for a defect stands over the policy, and has no longest wait.
// The plan keeps what the policy chose for a defect: a leg that has left
// is not asked again.
func (p *Plan) gateFix(a *acRun, f world.Flight, pf *Flight, dep int) int {
	if len(a.mx.open) == 0 {
		return 0
	}
	delete(p.gate, a.mx.fresh)
	st := p.standOf(a)
	if st.place == "" {
		return 0
	}
	start, work := a.since+a.mx.used, 0
	for i := range a.mx.open {
		d := &a.mx.open[i]
		if !partThere(d, &st, false) {
			continue
		}
		fresh := d.ID == a.mx.fresh
		switch c, chose := p.fix[d.ID]; {
		case chose && c.At < dep:
			if !c.Fix {
				continue
			}
			// The work does not begin before the seat chose.
			start = max(start, c.At)
		case d.Fix:
		case fresh && p.policyFix(a, *d, f, pf):
			// The policy's own choice, which the longest wait limits.
			if max(d.Minute, start)+work+d.Work-dep > FixWait {
				continue
			}
			if p.gate == nil {
				p.gate = map[string]bool{}
			}
			p.gate[d.ID] = true
		default:
			continue
		}
		if fresh {
			start = max(start, d.Minute)
		}
		work += d.Work
	}
	if work == 0 {
		return 0
	}
	return max(start+work-dep, 0)
}

// fixHold is the minute at which the work that the carrier chose for the
// open defects of an aircraft is done at the station where it stands,
// and the minutes of that work: 0 and 0 when the stand has no such work.
// The aircraft does not leave before the work is done, and a ferry that
// was to leave at dep waits for it, as a leg does (gateFix).
func (p *Plan) fixHold(a *acRun, dep int) (done, work int) {
	st := p.standOf(a)
	if st.place == "" {
		return 0, 0
	}
	start := a.since + a.mx.used
	for i := range a.mx.open {
		d := &a.mx.open[i]
		if !p.fixes(*d, dep) || !partThere(d, &st, false) {
			continue
		}
		if c, chose := p.fix[d.ID]; chose && c.At < dep {
			// The work does not begin before the choice.
			start = max(start, c.At)
		}
		work += d.Work
	}
	if work == 0 {
		return 0, 0
	}
	return start + work, work
}

// HasPart says a maintenance station of a carrier has the part of a
// defect for a stand that begins on the day: the hub has each part, 1
// other station in PartStock has it in its store, and a part that was
// ordered is at each station from its day.
func (p *Plan) HasPart(carrier, station string, d Defect) bool {
	if p == nil {
		return false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	st := standState{place: station, hub: p.hubs[carrier] == station, began: p.dayN}
	return partThere(&d, &st, false)
}

// policyFix says the carrier's policy fixes a defect at the gate when it
// is found before a leg.
func (p *Plan) policyFix(a *acRun, d Defect, f world.Flight, pf *Flight) bool {
	switch p.policyAt(a.carrier, d.Minute).Fix {
	case FixAll:
		return true
	case FixNone:
		return false
	}
	if !limited(d) {
		return false
	}
	// A leg that the aircraft is still to fly on its line, from this one.
	for _, g := range p.rotAll[lineKey(a.carrier, a.name)] {
		if g.DepMin < f.DepMin {
			continue
		}
		pg := p.Flights[Key(g)]
		if pg == nil || (pg.Cancelled && !pg.own()) {
			continue
		}
		if len(d.Item.Limits.Stops(p.needs(g, pg, []Defect{d}))) > 0 {
			return true
		}
	}
	return false
}

// needs is what a leg needs of its aircraft, as far as the limits of some
// defects ask: the visual range at its destination when it lands, the
// time of its route from an airport, its length and its flight level.
func (p *Plan) needs(f world.Flight, pf *Flight, open []Defect) mel.Leg {
	dep, arr := f.DepMin+pf.DepDelay, f.ArrMin+pf.ArrDelay
	leg := mel.Leg{From: f.From, To: f.To, Depart: worldTime(p.dayN, dep), Arrive: worldTime(p.dayN, arr)}
	var all mel.Limits
	for _, d := range open {
		all = mel.Merge(all, d.Item.Limits)
	}
	if all.MinRVR > 0 || len(all.Without) > 0 {
		fog, ice, _ := p.weatherAt(f.To, arr)
		if fog {
			leg.RVR = FogRVR
		}
		if ice {
			leg.Needs = append(leg.Needs, Contaminated)
		}
	}
	if all.MaxDiversion > 0 {
		leg.Diversion = p.diversion(f.From, f.To)
	}
	if all.MaxLevel > 0 {
		leg.Level = LowLevel
		if f.ArrMin-f.DepMin > HighBlock {
			leg.Level = HighLevel
		}
	}
	return leg
}

// weatherAt says what the weather at an airport at a minute of the day
// asks of an aircraft that lands there: fog, under which a landing needs
// an automatic landing system, and snow or freezing rain on the runway.
// until is the minute at which the last such weather ends.
//
// The world's weather systems have no visibility. The plan takes a system
// that cuts an airport's arrival rate to LowVisibility or less for fog:
// low visibility procedures cut the rate of a runway more than wind or
// rain does.
func (p *Plan) weatherAt(airport string, minute int) (fog, ice bool, until int) {
	for _, c := range p.Weather {
		if minute < c.Start || minute >= c.End {
			continue
		}
		i := sort.SearchStrings(c.Airports, airport)
		if i >= len(c.Airports) || c.Airports[i] != airport {
			continue
		}
		if c.Factor <= LowVisibility {
			fog, until = true, max(until, c.End)
		}
		// The kind at this airport: a system that the world drew says no
		// kind, and brings snow to the airports under it that are cold
		// enough.
		if Freezing(c.KindAt(airport)) {
			ice, until = true, max(until, c.End)
		}
	}
	return fog, ice, until
}

// diversions is the time of each route from an airport, by the 2 airports
// of the route, with the airports of the schedule in a grid.
type diversions struct {
	of   *world.Manifest
	at   map[string]world.Airport
	grid map[[2]int][]world.Airport
	min  map[string]int
}

// gridDeg is the side of a cell of the grid, in degrees.
const gridDeg = 5

// diversion is the minutes from the farthest point of the route between 2
// airports to the nearest airport of the schedule, at DivertKMH. The
// route is the great circle, and the plan looks at a point each 50 km of
// it. An airport is adequate when the schedule has a flight there.
func (p *Plan) diversion(from, to string) int {
	m := p.rotOf
	if m == nil {
		return 0
	}
	dv := p.div
	if dv == nil || dv.of != m {
		dv = &diversions{of: m, at: map[string]world.Airport{}, grid: map[[2]int][]world.Airport{}, min: map[string]int{}}
		served := map[string]bool{}
		for _, f := range m.Flights {
			served[f.From], served[f.To] = true, true
		}
		for _, a := range m.Airports {
			if !served[a.IATA] {
				continue
			}
			dv.at[a.IATA] = a
			k := [2]int{int(math.Floor(a.Lat / gridDeg)), int(math.Floor(a.Lon / gridDeg))}
			dv.grid[k] = append(dv.grid[k], a)
		}
		p.div = dv
	}
	key := from + "/" + to
	if v, ok := dv.min[key]; ok {
		return v
	}
	a, okA := dv.at[from]
	b, okB := dv.at[to]
	far := 0.0
	if okA && okB {
		far = dv.farthest(a, b)
	}
	v := int(math.Ceil(far / DivertKMH * 60))
	dv.min[key] = v
	return v
}

// farthest is the distance in kilometres from the farthest point of the
// great circle between 2 airports to the nearest airport of the grid.
func (dv *diversions) farthest(a, b world.Airport) float64 {
	total := distKM(a.Lat, a.Lon, b.Lat, b.Lon)
	steps := int(total/50) + 1
	// A point of the route is no farther from an airport than from the
	// nearer of its 2 ends.
	far := 0.0
	for i := 1; i < steps; i++ {
		lat, lon := along(a, b, float64(i)/float64(steps))
		ends := math.Min(distKM(lat, lon, a.Lat, a.Lon), distKM(lat, lon, b.Lat, b.Lon))
		if ends <= far {
			continue
		}
		if near := dv.nearest(lat, lon, ends); near > far {
			far = near
		}
	}
	return far
}

// nearest is the distance from a point to the nearest airport of the
// grid, and no more than limit: the caller knows an airport at that
// distance.
func (dv *diversions) nearest(lat, lon, limit float64) float64 {
	best := limit
	rows := int(math.Ceil(limit/111/gridDeg)) + 1
	width := math.Cos(lat * math.Pi / 180)
	cols := 360 / gridDeg
	if width > 0.05 {
		cols = min(cols, int(math.Ceil(limit/(111*width)/gridDeg))+1)
	}
	r0, c0 := int(math.Floor(lat/gridDeg)), int(math.Floor(lon/gridDeg))
	for r := r0 - rows; r <= r0+rows; r++ {
		for dc := -cols; dc <= cols; dc++ {
			c := ((c0+dc+36)%72+72)%72 - 36
			for _, ap := range dv.grid[[2]int{r, c}] {
				if d := distKM(lat, lon, ap.Lat, ap.Lon); d < best {
					best = d
				}
			}
		}
	}
	return best
}

// along is the point of the great circle from a to b at a share of the
// way.
func along(a, b world.Airport, share float64) (lat, lon float64) {
	rad := math.Pi / 180
	la1, lo1, la2, lo2 := a.Lat*rad, a.Lon*rad, b.Lat*rad, b.Lon*rad
	d := 2 * math.Asin(math.Sqrt(math.Pow(math.Sin((la1-la2)/2), 2)+math.Cos(la1)*math.Cos(la2)*math.Pow(math.Sin((lo1-lo2)/2), 2)))
	if d == 0 {
		return a.Lat, a.Lon
	}
	x := math.Sin((1-share)*d) / math.Sin(d)
	y := math.Sin(share*d) / math.Sin(d)
	px := x*math.Cos(la1)*math.Cos(lo1) + y*math.Cos(la2)*math.Cos(lo2)
	py := x*math.Cos(la1)*math.Sin(lo1) + y*math.Cos(la2)*math.Sin(lo2)
	pz := x*math.Sin(la1) + y*math.Sin(la2)
	return math.Atan2(pz, math.Sqrt(px*px+py*py)) / rad, math.Atan2(py, px) / rad
}

// Diversion is the minutes from the farthest point of the route between 2
// airports to the nearest airport of the schedule: see diversion.
func (p *Plan) Diversion(m *world.Manifest, from, to string) int {
	if p == nil {
		return 0
	}
	p.lines(m)
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.diversion(from, to)
}

// nightWork plans the night of an aircraft with open defects as 1 stand,
// from the minute at which it came to the minute dep of the next day at
// which it leaves. It returns whether the night has the hours of the
// check, the defects that are still open when it ends, those that it
// closes, and the minutes that the work on defects takes.
func (p *Plan) nightWork(carrier, place string, since, dep, days, used int, all bool, open []Defect) (check bool, rest, closed []Defect, took int) {
	st := standState{carrier: carrier, place: place, hub: p.hubs[carrier] == place, since: since, all: all, days: days, used: used, began: p.dayN,
		open: append([]Defect(nil), open...)}
	for i := range st.open {
		st.open[i].Fix = p.fixes(st.open[i], never)
	}
	check, closed = p.workStand(&st, dep, p.dayN, func(d Defect) bool { return d.Fix })
	for i := range closed {
		// The minute of the next day.
		closed[i].Done -= 24 * 60
	}
	if rest = st.open; len(rest) == 0 {
		// A list with nothing in it is no list: a state that was saved and
		// read is the state that was saved.
		rest = nil
	}
	return check, rest, closed, st.used
}

// AircraftDefects is the defects of 1 aircraft of a carrier on the day.
type AircraftDefects struct {
	Tail string `json:"tail"`
	// Open is its open defects at the minute that was asked for, and
	// Closed those that the day has closed by then.
	Open   []Defect `json:"open"`
	Closed []Defect `json:"closed,omitempty"`
	// Tonight is the IDs of the open defects that the night to come closes
	// as the day is planned, and NightAt the station of that night: "" for
	// a night at no station.
	Tonight []string `json:"tonight,omitempty"`
	NightAt string   `json:"night_at,omitempty"`
	// Stops is the legs of the day that a limit of each open defect stops,
	// by the ID of the defect: the plan's keys of the legs.
	Stops map[string][]string `json:"stops,omitempty"`
}

// Defects is the defects of each aircraft of a carrier that has one on
// the day, at a minute of the day, in the order of the tails. A defect
// that the day finds later is not in the list.
func (p *Plan) Defects(m *world.Manifest, carrier string, now int) []AircraftDefects {
	if p == nil {
		return nil
	}
	all, _ := p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	// The lines of the day, and the aircraft that have no leg on the day
	// and have a defect: an aircraft that stands is in the list too.
	mine := p.linesOf(all, carrier)
	if stood := p.stands[carrier]; len(stood) > 0 {
		mine = append(append([]string(nil), mine...), stood...)
	}
	night := map[string]NightState{}
	for _, lk := range mine {
		if n, ok := p.night[lk]; ok {
			night[n.Tail] = n
		}
	}
	var out []AircraftDefects
	for _, lk := range mine {
		ms, ok := p.maint[lk]
		if !ok || len(ms.Defects) == 0 {
			continue
		}
		ad := AircraftDefects{Tail: lk[len(carrier)+1:], Open: []Defect{}}
		for _, d := range ms.Defects {
			switch {
			case d.Day == p.dayN && d.Minute > now:
			case d.At != "" && d.Done <= now:
				ad.Closed = append(ad.Closed, d)
			default:
				// A defect that the day closes later is open now.
				d.At, d.Done, d.Cost, d.Closed = "", 0, 0, time.Time{}
				ad.Open = append(ad.Open, d)
			}
		}
		if len(ad.Open)+len(ad.Closed) == 0 {
			continue
		}
		n := night[ad.Tail]
		ad.NightAt = n.Place
		for _, c := range n.Closed {
			ad.Tonight = append(ad.Tonight, c.ID)
		}
		for _, d := range ad.Open {
			if legs := ms.Stops[d.ID]; len(legs) > 0 {
				if ad.Stops == nil {
					ad.Stops = map[string][]string{}
				}
				ad.Stops[d.ID] = append([]string(nil), legs...)
			}
		}
		out = append(out, ad)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Tail < out[j].Tail })
	return out
}

// carrierLines is the lines of a schedule by carrier, in order. The world
// asks for the defects of each carrier each time it works out the
// scorecards, and a pass over each line of the schedule for each carrier
// is 8 million steps on the whole sky.
type carrierLines struct {
	mu sync.Mutex
	id uintptr
	n  int
	by map[string][]string
}

// of is the lines of a carrier among the lines all.
func (c *carrierLines) of(all map[string][]world.Flight, carrier string) []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if id := reflect.ValueOf(all).Pointer(); c.by == nil || c.id != id || c.n != len(all) {
		c.id, c.n, c.by = id, len(all), map[string][]string{}
		for lk := range all {
			code := lk[:strings.Index(lk, "/")]
			c.by[code] = append(c.by[code], lk)
		}
		for code := range c.by {
			sort.Strings(c.by[code])
		}
	}
	return c.by[carrier]
}

// DayN is the day of the world that the plan is of: 0 for the first day
// of a plan, and 1 more for each new day.
func (p *Plan) DayN() int {
	if p == nil {
		return 0
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.dayN
}

// LimitEnds is the minute of the day at which the weather that stops a
// leg for a limit of a defect ends at its destination, and whether there
// is such a minute: a leg that a limit on the route or on the length of
// the flight stops has none.
func (p *Plan) LimitEnds(f world.Flight) (int, bool) {
	if p == nil {
		return 0, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	pf := p.Flights[Key(f)]
	if pf == nil || !pf.ForLimit() {
		return 0, false
	}
	fog, ice, until := p.weatherAt(f.To, f.ArrMin+pf.ArrDelay)
	if !fog && !ice {
		return 0, false
	}
	return until, true
}

// FoundDefect is a defect that an aircraft of a carrier found on the day.
type FoundDefect struct {
	Carrier string
	Defect
	// CanFix says the station where it was found can fix it at the gate:
	// it is a maintenance station of the carrier, and the part is there.
	// Gate says the carrier's policy, or a seat, fixes it at the gate.
	CanFix, Gate bool
}

// Found is the defects that the aircraft of the world found after the
// minute prev of the day and at the minute cur or before it, in the order
// of their IDs.
func (p *Plan) Found(prev, cur int) []FoundDefect {
	if p == nil {
		return nil
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []FoundDefect
	for lk, ms := range p.maint {
		for _, d := range ms.Defects {
			if d.Day != p.dayN || d.Minute <= prev || d.Minute > cur {
				continue
			}
			carrier := lk[:strings.Index(lk, "/")]
			fd := FoundDefect{Carrier: carrier, Defect: d, Gate: p.gate[d.ID] || p.fixes(d, never)}
			if p.station(carrier, d.Station) {
				st := standState{place: d.Station, hub: p.hubs[carrier] == d.Station, began: p.dayN}
				part := d
				fd.CanFix = partThere(&part, &st, false)
			}
			out = append(out, fd)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// CanFixNow says the stand at which an aircraft of a carrier is at a
// minute of the day can fix a defect at the gate: the aircraft is on the
// ground at a maintenance station of the carrier, and the part is there.
func (p *Plan) CanFixNow(m *world.Manifest, carrier, tail string, d Defect, now int) bool {
	if p == nil {
		return false
	}
	p.lines(m)
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, t := range p.fleet(m, carrier, now) {
		if t.Tail != tail {
			continue
		}
		if t.Airborne || !p.station(carrier, t.At) {
			return false
		}
		st := standState{place: t.At, hub: p.hubs[carrier] == t.At, began: p.dayN}
		if t.Since < 0 {
			// It has not moved today: the stand began on the day before.
			st.began--
		}
		return partThere(&d, &st, false)
	}
	return false
}

// NewDefect is a defect of an item of the world's list, which the
// aircraft of a line found on a day of the world, at a minute and at an
// airport. It is for a caller that gives a plan its first state
// (Options.Checks). The line is the carrier and the tail: "UA/N123".
func NewDefect(line, number string, day, minute int, at string) (Defect, error) {
	it, ok := listItem(number)
	if !ok {
		return Defect{}, fmt.Errorf("the equipment list has no item %s", number)
	}
	if !strings.Contains(line, "/") {
		return Defect{}, fmt.Errorf("%q is no line: a carrier and a tail, as UA/N123", line)
	}
	return newDefect(line, it, day, minute, at), nil
}

// LimitOf is the aircraft and the defect whose limit stops a leg, when
// the plan has the leg cancelled for a limit.
func (p *Plan) LimitOf(f world.Flight) (tail string, d Defect, ok bool) {
	if p == nil {
		return "", Defect{}, false
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	if pf := p.Flights[Key(f)]; pf == nil || !pf.ForLimit() {
		return "", Defect{}, false
	}
	tail = p.aircraft(f)
	ms := p.maint[lineKey(f.Carrier, tail)]
	for _, d := range ms.Defects {
		for _, k := range ms.Stops[d.ID] {
			if k == Key(f) {
				return tail, d, true
			}
		}
	}
	return tail, Defect{}, false
}
