package sim

// Defects. An aircraft finds a defect in service, and the carrier defers
// it under its minimum equipment list: the aircraft flies with the limit
// of the item, and a maintenance station closes the defect before its
// repair interval ends (internal/dayplan, defects.go, and jetway's
// pkg/mel). This file is the maintenance desk's part. It has the levers
// that set the carrier's policy and that fix 1 defect at the gate, the
// questions that a seat is asked, what the desk of a carrier that nobody
// runs does about a leg that a limit stops, the list for the tools and
// the pages, and the cost of the work.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// limitWait is the longest delay, in minutes, with which the desk of a
// carrier that nobody runs holds a flight for a limit of a defect: for the
// weather at its destination to end, or for the work on the defect at the
// gate. A flight that would leave later is cancelled. It is the world's
// number.
const limitWait = 180

// defectSignal is 1 defect of an aircraft, for a seat.
type defectSignal struct {
	ID   string `json:"id"`
	Tail string `json:"tail"`
	// Item is the item of the equipment list, Chapter its chapter of the
	// ATA numbering, and Category its repair category: A, B, C or D.
	Item     string `json:"item"`
	Chapter  int    `json:"ata_chapter"`
	Title    string `json:"title"`
	Category string `json:"category"`
	// Limit is the limit that the aircraft flies with, in words.
	Limit string `json:"limit,omitempty"`
	// FoundDay is the day of the world on which it was found, Found the
	// time and FoundAt the airport.
	FoundDay int    `json:"found_day"`
	Found    string `json:"found,omitempty"`
	FoundAt  string `json:"found_at,omitempty"`
	// DueDay is the last day of the world on which the aircraft may fly
	// with it. DaysLeft is the days after this one: with 0 it must be
	// closed in the night to come, and below 0 the aircraft does not fly.
	DueDay   int  `json:"due_day"`
	DaysLeft int  `json:"days_left"`
	Over     bool `json:"over_interval,omitempty"`
	// WorkMin is the minutes of work that close it, and Part says where
	// the part is that the work needs.
	WorkMin int    `json:"work_min"`
	Part    string `json:"part,omitempty"`
	// Fix says a seat chose to fix it at the gate. Tonight is the station
	// where the night to come closes it as the day is planned, and NightAt
	// the station where the aircraft has that night.
	Fix     bool   `json:"fix_at_gate,omitempty"`
	Tonight string `json:"closes_tonight_at,omitempty"`
	NightAt string `json:"night_at,omitempty"`
	// Stops is the legs of today that its limit stops.
	Stops []string `json:"stops,omitempty"`
	// ClosedAt is the station that closed it and Closed the time, for a
	// defect that the day closed. Cost is what the work cost, in cents.
	ClosedAt string `json:"closed_at,omitempty"`
	Closed   string `json:"closed,omitempty"`
	Cost     int64  `json:"cost,omitempty"`
}

// defectView is a carrier's defects on the day, for the page and the
// agents.
type defectView struct {
	// Day is the day of the world, from 0: found_day and due_day are days
	// of it.
	Day int `json:"world_day"`
	// Policy is what the carrier does with a defect that is found at a
	// station, and the order in which a station closes the open defects.
	Policy      dayplan.MxPolicy `json:"policy"`
	PolicyWords string           `json:"policy_words"`
	// Open is the open defects now, the one that is due first first, and
	// Closed those that the day has closed.
	Open   []defectSignal `json:"open"`
	Closed []defectSignal `json:"closed"`
	// Found is the defects that the day has found so far, and Cost what
	// the work that is done has cost, in cents.
	Found int   `json:"found_today"`
	Cost  int64 `json:"cost"`
	// List is the equipment list: each item with its category, its limit
	// and the minutes of work.
	List []dayplan.ListItem `json:"list"`
}

// policyWords says a carrier's policy for its defects in words.
func policyWords(p dayplan.MxPolicy) string {
	fix := map[string]string{
		dayplan.FixLimits: "a defect whose limit stops a later leg of the aircraft today is fixed at the gate, when the station has the part and the flight waits 120 minutes or less; each other defect is deferred",
		dayplan.FixAll:    "each defect is fixed at the gate, when the station has the part and the flight waits 120 minutes or less",
		dayplan.FixNone:   "each defect is deferred",
	}[p.Fix]
	order := map[string]string{
		dayplan.OrderDue:    "the defect that is due first",
		dayplan.OrderLimits: "a defect with a limit, and then the one that is due first",
		dayplan.OrderShort:  "the defect with the least work",
	}[p.Order]
	return fmt.Sprintf("%s (%s). A station closes first %s (%s)", fix, p.Fix, order, p.Order)
}

// defectSignalOf is a defect as a seat reads it.
func (s *Sim) defectSignalOf(tail string, d dayplan.Defect, day int) defectSignal {
	sig := defectSignal{ID: d.ID, Tail: tail, Item: d.Item.Number, Chapter: d.Item.Chapter(), Title: d.Item.Title, Category: string(d.Item.Category),
		FoundDay: d.Day, FoundAt: d.Station, DueDay: d.Last, DaysLeft: d.Last - day, Over: day > d.Last, WorkMin: d.Work, Fix: d.Fix}
	if d.Day == day {
		sig.Found = hhmm(d.Minute)
	}
	for _, it := range dayplan.EquipmentList() {
		if it.Number == d.Item.Number {
			sig.Limit = it.Limit
		}
	}
	switch {
	case !d.Part:
	case d.PartAt != "":
		sig.Part = fmt.Sprintf("ordered at %s: at each station for a stand that begins on day %d or later", d.PartAt, d.PartDay)
	default:
		sig.Part = "needed: the hub has it, and a station that does not orders it"
	}
	if d.At != "" {
		sig.ClosedAt, sig.Cost = d.At, d.Cost
		if sig.Closed = hhmm(d.Done); d.Done < 0 {
			sig.Closed = "in the night"
		}
	}
	return sig
}

// defectsOf is a carrier's defects at a minute of the day.
func (s *Sim) defectsOf(code string, pos int) defectView {
	v := defectView{Open: []defectSignal{}, Closed: []defectSignal{}, List: dayplan.EquipmentList()}
	if !s.planned() {
		return v
	}
	v.Day, v.Policy = s.dayPlan(code).DayN(), s.dayPlan(code).MxPolicyOf(code)
	v.PolicyWords = policyWords(v.Policy)
	var byKey map[string]world.Flight
	for _, ad := range s.dayPlan(code).Defects(s.Manifest, code, pos) {
		tonight := map[string]bool{}
		for _, id := range ad.Tonight {
			tonight[id] = true
		}
		for _, d := range ad.Open {
			sig := s.defectSignalOf(ad.Tail, d, v.Day)
			if sig.NightAt = ad.NightAt; tonight[d.ID] {
				sig.Tonight = ad.NightAt
			}
			for _, k := range ad.Stops[d.ID] {
				if byKey == nil {
					byKey = map[string]world.Flight{}
					// The flights of today: a flight that the schedule
					// does not have on this day has no aircraft, and no
					// limit stops it.
					for _, f := range s.flying(code) {
						byKey[dayplan.Key(f)] = f
					}
				}
				if f, ok := byKey[k]; ok {
					sig.Stops = append(sig.Stops, flightName(f)+" "+hhmm(f.DepMin))
				}
			}
			if d.Day == v.Day {
				v.Found++
			}
			v.Open = append(v.Open, sig)
		}
		for _, d := range ad.Closed {
			if d.Day == v.Day {
				v.Found++
			}
			v.Cost += d.Cost
			v.Closed = append(v.Closed, s.defectSignalOf(ad.Tail, d, v.Day))
		}
	}
	sort.SliceStable(v.Open, func(i, j int) bool {
		if v.Open[i].DaysLeft != v.Open[j].DaysLeft {
			return v.Open[i].DaysLeft < v.Open[j].DaysLeft
		}
		return v.Open[i].ID < v.Open[j].ID
	})
	return v
}

// defectCost is what the work on a carrier's defects has cost by a
// position of the clock, in cents: own for the aircraft that the carrier
// flies, and flown for those that another carrier flies for it.
func (s *Sim) defectCost(code string, pos float64) (own, flown int64) {
	if !s.planned() {
		return 0, 0
	}
	var regional map[string]bool
	for _, ad := range s.dayPlan(code).Defects(s.Manifest, code, int(pos)) {
		if len(ad.Closed) == 0 {
			continue
		}
		if regional == nil {
			regional = map[string]bool{}
			// The timetable: an aircraft that another carrier flies for
			// this one is that on each day of its week.
			for _, f := range s.timetable(code) {
				if f.Operator != "" {
					regional[f.Tail] = true
				}
			}
		}
		for _, d := range ad.Closed {
			if regional[ad.Tail] {
				flown += d.Cost
			} else {
				own += d.Cost
			}
		}
	}
	return own, flown
}

// actDefects is the levers defects and fix. done is false for a kind that
// is neither.
func (w seatWorld) actDefects(code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	if a.Kind != "defects" && a.Kind != "fix" {
		return "", false, nil
	}
	if !s.planned() {
		return "", true, fmt.Errorf("the day has no plan")
	}
	pos := s.minuteOf(code)
	if a.Kind == "defects" {
		set := dayplan.MxPolicy{Fix: strings.ToLower(strings.TrimSpace(a.Policy)), Order: strings.ToLower(strings.TrimSpace(a.Choice))}
		if set.Fix == "" && set.Order == "" {
			return "", true, fmt.Errorf("a policy or an order is needed: policy %s, %s or %s; choice %s, %s or %s",
				dayplan.FixLimits, dayplan.FixAll, dayplan.FixNone, dayplan.OrderDue, dayplan.OrderLimits, dayplan.OrderShort)
		}
		pol, changed, err := s.dayPlan(code).SetMxPolicy(s.Manifest, code, set, pos)
		if err != nil {
			return "", true, err
		}
		return fmt.Sprintf("the policy for defects is now: %s. %s", policyWords(pol), s.tell(changed)), true, nil
	}
	tail := strings.ToUpper(strings.TrimSpace(a.Tail))
	id := strings.TrimSpace(a.Unit)
	if tail == "" || id == "" {
		return "", true, fmt.Errorf("fix needs the aircraft (tail) and the defect (unit: its id, or the number of its item)")
	}
	fix := true
	switch strings.ToLower(strings.TrimSpace(a.Choice)) {
	case "", "fix":
	case "defer":
		fix = false
	default:
		return "", true, fmt.Errorf("no such choice %q: fix or defer", a.Choice)
	}
	// A seat chooses for a defect that is found: the plan has the defects
	// of the day from its first minute.
	known := false
	for _, ad := range s.dayPlan(code).Defects(s.Manifest, code, pos) {
		for _, d := range ad.Open {
			known = known || (ad.Tail == tail && (d.ID == id || d.Item.Number == id))
		}
	}
	if !known {
		return "", true, fmt.Errorf("%s has no open defect %s", tail, id)
	}
	d, changed, err := s.dayPlan(code).FixDefect(s.Manifest, code, tail, id, fix, pos)
	if err != nil {
		return "", true, err
	}
	return s.fixWords(tail, d, fix, changed), true, nil
}

// fixWords says what a choice for 1 defect did.
func (s *Sim) fixWords(tail string, d dayplan.Defect, fix bool, changed []world.Flight) string {
	name := fmt.Sprintf("%s %s of %s", d.Item.Number, d.Item.Title, tail)
	switch {
	case !fix:
		return fmt.Sprintf("%s is deferred: it is closed at a station by the end of day %d. %s", name, d.Last, s.tell(changed))
	case d.At != "":
		when := hhmm(d.Done)
		return fmt.Sprintf("%s is fixed at %s by %s, before %s leaves. %s", name, d.At, when, tail, s.tell(changed))
	}
	return fmt.Sprintf("%s is fixed at the next stand of %s at a station that has the part: the aircraft does not leave before the work of %d minutes is done. Today has no such stand. %s", name, tail, d.Work, s.tell(changed))
}

// defectTick is the maintenance desk's word on the defects that the day
// found from the minute prev to the minute cur. A carrier with a seat has
// each on its tape. A seat that has taken maintenance control is asked
// about each defect that the station can fix at the gate: fix it, or
// defer it. The default is what the carrier's policy does.
func (s *Sim) defectTick(ctx context.Context, prev, cur int) {
	// The plan is not asked when nobody holds a seat: no tape has a reader.
	if !s.planned() || s.Airline == nil || len(s.Airline.Seats()) == 0 {
		return
	}
	var found []dayplan.FoundDefect
	for _, p := range s.livePlans() {
		for _, fd := range p.Found(max(prev, -1)+p.shift, cur+p.shift) {
			// A carrier is in each plan, and reads 1 of them.
			if s.dayPlan(fd.Carrier) == p.Plan {
				found = append(found, fd)
			}
		}
	}
	for _, fd := range found {
		code := fd.Carrier
		if _, held := s.Airline.Seat(code); !held || s.External(code) {
			continue
		}
		words := fmt.Sprintf("%s: %s %s is inoperative, found at %s. Category %s: it is closed by the end of day %d", fd.Aircraft, fd.Item.Number, fd.Item.Title, fd.Station, fd.Item.Category, fd.Last)
		if it := s.listLimit(fd.Item.Number); it != "" {
			words += ". Limit: " + it
		}
		s.Airline.Emit(code, "incident", words, map[string]any{"tail": fd.Aircraft, "defect": fd.ID})
		if !fd.CanFix || !s.Airline.Manual(code, checkDepartment) {
			continue
		}
		key := "defect " + fd.ID
		if _, asked := s.askedCheck.LoadOrStore(key, true); asked {
			continue
		}
		s.desksBusy.Add(1)
		go func(fd dayplan.FoundDefect) {
			defer s.desksBusy.Add(-1)
			s.deciding.Store(checkKey(key), true)
			defer s.deciding.Delete(checkKey(key))
			s.askDefect(ctx, fd)
		}(fd)
	}
}

// listLimit is the limit of an item of the equipment list in words.
func (s *Sim) listLimit(number string) string {
	for _, it := range dayplan.EquipmentList() {
		if it.Number == number {
			return it.Limit
		}
	}
	return ""
}

// askDefect asks the seat that has taken maintenance control about a
// defect that was found at a station that can fix it.
func (s *Sim) askDefect(ctx context.Context, fd dayplan.FoundDefect) {
	code, tail := fd.Carrier, fd.Aircraft
	pos := s.minuteOf(code)
	tl, _ := s.tailNow(code, tail, pos)
	next, wait := "it has no more legs today", 0
	// Its next leg: one that it is to fly, or one that the plan has with
	// no aircraft because of the defect.
	legs := append(append([]world.Flight(nil), tl.Next...), tl.Stranded...)
	sort.SliceStable(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
	if len(legs) > 0 {
		g := legs[0]
		leaves := g.DepMin + s.fateOf(g).DepDelay
		wait = max(max(pos, fd.Minute)+fd.Work-leaves, 0)
		next = fmt.Sprintf("its next leg %s is to leave at %s, and waits about %d minutes for the work", flightName(g), hhmm(leaves), wait)
	}
	limit := "The item has no limit on the operation."
	if l := s.listLimit(fd.Item.Number); l != "" {
		limit = "With the defect open the aircraft flies with this limit: " + l + "."
	}
	byDefault := "defer"
	if fd.Gate {
		byDefault = "fix"
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: checkDepartment,
		Title: fmt.Sprintf("%s: %s %s is inoperative at %s: fix it now, or defer it", tail, fd.Item.Number, fd.Item.Title, fd.Station),
		Detail: fmt.Sprintf("%s is a maintenance station and has the part. Fix: the work takes %d minutes, and %s does not leave before it is done: %s. Defer: the item is of category %s, and the defect is closed at a station by the end of day %d of the world. Today is day %d. %s A station closes an open defect in a stand that has the hours for it.",
			fd.Station, fd.Work, tail, next, fd.Item.Category, fd.Last, fd.Day, limit),
		Options: []airline.Option{
			{Key: "fix", Label: fmt.Sprintf("fix it at the gate: %d minutes of work", fd.Work), Cost: int64(max(wait-15, 0)) * costPerDelayMin},
			{Key: "defer", Label: fmt.Sprintf("defer it to day %d", fd.Last)},
		}, Default: byDefault, Size: fd.Work})
	if choice == byDefault {
		return
	}
	d, changed, err := s.dayPlan(code).FixDefect(s.Manifest, code, tail, fd.ID, choice == "fix", s.minuteOf(code))
	if err != nil {
		s.Airline.Emit(code, "action", "not done: "+err.Error(), nil)
		return
	}
	s.Airline.Emit(code, "action", s.fixWords(tail, d, choice == "fix", changed), nil)
}

// The choices for a leg that a limit of a defect stops.
const (
	limitDesk   = "desk"
	limitWaits  = "wait"
	limitFix    = "fix"
	limitCancel = "cancel"
)

// askLimit asks what becomes of a leg that a limit of a defect of its
// aircraft stops. The seat that has taken maintenance control is asked.
// The default is the desk's own rule: a swap with an aircraft of the type
// that is at the station, then a wait for the weather to end, then the
// work at the gate, and the leg is cancelled when none of them has it
// leave limitWait minutes late or less. While the question is open the
// cancellation is not announced.
func (s *Sim) askLimit(ctx context.Context, f world.Flight) {
	key := dayplan.Key(f)
	if _, asked := s.askedAircraft.LoadOrStore(key, true); asked {
		return
	}
	fate := s.fateOf(f)
	if !fate.ForLimit() || s.heard(f) {
		return
	}
	s.deciding.Store(key, true)
	defer s.deciding.Delete(key)
	defer s.sendHome(ctx, f.Carrier)
	tail, d, _ := s.flightPlan(f).LimitOf(f)
	pos := s.minuteOf(f.Carrier)
	leaves := f.DepMin + fate.DepDelay
	opts := []airline.Option{{Key: limitDesk, Label: "let the desk decide"}}
	detail := fmt.Sprintf("%s has the defect %s %s open, and flies with this limit: %s. %s. Desk: the desk swaps %s with an aircraft of its type that is at %s, when the swap leaves no more passengers on cancelled flights. With no swap it has the flight wait, or has the defect fixed at the gate, when the flight then leaves %d minutes late or less. It cancels the flight when none of these helps, and sends the aircraft empty to the nearest maintenance station that has the part when it then has no leg to fly today.",
		tail, d.Item.Number, d.Item.Title, s.listLimit(d.Item.Number), fate.Reason, tail, f.From, limitWait)
	// wait is the delay with which the flight lands when the weather has
	// ended.
	wait := 0
	if until, ok := s.flightPlan(f).LimitEnds(f); ok {
		wait = max(until-f.ArrMin+1, 1)
		opts = append(opts, airline.Option{Key: limitWaits, Label: fmt.Sprintf("hold the flight until the weather at %s ends: it leaves %d minutes late", f.To, wait), Cost: int64(max(wait-15, 0)) * costPerDelayMin})
		detail += fmt.Sprintf(" Wait: the weather at %s ends at %s. The flight leaves %d minutes late and lands after it.", f.To, hhmm(until), wait)
	}
	// The work begins now, or when the defect is found.
	fixWait := -1
	if d.ID != "" && s.dayPlan(f.Carrier).CanFixNow(s.Manifest, f.Carrier, tail, d, pos) {
		begins := pos
		if d.Day == s.flightPlan(f).DayN() {
			begins = max(begins, d.Minute)
		}
		fixWait = max(begins+d.Work-leaves, 0)
	}
	if fixWait >= 0 {
		opts = append(opts, airline.Option{Key: limitFix, Label: fmt.Sprintf("fix the defect at the gate: %d minutes of work", d.Work), Cost: int64(max(fixWait-15, 0)) * costPerDelayMin})
		detail += fmt.Sprintf(" Fix: %s is a maintenance station. The work takes %d minutes, and the flight leaves about %d minutes late.", f.From, d.Work, fixWait)
	}
	opts = append(opts, airline.Option{Key: limitCancel, Label: "cancel the flight", Cost: costPerCancelledPax * int64(f.Seats) / 2})
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: checkDepartment, Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s: %s cannot fly it with a defect", flightName(f), tail),
		Detail: detail, Options: opts, Default: limitDesk})
	res := ""
	switch choice {
	case limitDesk:
		res = s.deskRecovers(f)
		if now := s.fateOf(f); now.ForLimit() {
			switch {
			case wait > 0 && wait <= limitWait && (fixWait < 0 || wait <= fixWait):
				res = s.holdForLimit(ctx, f, wait)
			case fixWait >= 0 && fixWait <= limitWait:
				res = s.fixForLimit(f, tail, d)
			}
		}
	case limitWaits:
		res = s.holdForLimit(ctx, f, wait)
	case limitFix:
		res = s.fixForLimit(f, tail, d)
	default:
		return
	}
	s.Airline.Emit(f.Carrier, "action", res, nil)
	// When nothing helps, the flight stays cancelled.
	s.ferryForLimit(f.Carrier, tail, d)
}

// ferryForLimit is for an aircraft that a limit of a defect leaves with no
// leg to fly today. The carrier chooses the work on the defect: at a
// station that has the part, the aircraft does not leave before the work
// is done. The aircraft flies empty to the nearest such station of its
// carrier. With no ferry it stands where no station is, its defect stays
// open, and the limit stops the same leg on each day until the repair
// interval ends. An aircraft that has a leg to fly flies it.
func (s *Sim) ferryForLimit(code, tail string, d dayplan.Defect) {
	pos := s.minuteOf(code)
	tl, ok := s.tailNow(code, tail, pos)
	if !ok || len(tl.Next) > 0 {
		return
	}
	s.dayPlan(code).FixDefect(s.Manifest, code, tail, d.ID, true, pos)
	s.ferryToStation(code, tail, tl.At, s.stationWithPart(code, tl.At, d), "the work on its defect")
}

// stationWithPart is the maintenance station of a carrier that has the
// part of a defect and that an aircraft reaches in the shortest time: ""
// when the aircraft is at such a station, or no such station is open.
func (s *Sim) stationWithPart(code, at string, d dayplan.Defect) string {
	best, block := "", 0
	for _, st := range s.dayPlan(code).Stations(s.Manifest, code) {
		if !s.dayPlan(code).HasPart(code, st, d) {
			continue
		}
		if st == at {
			return ""
		}
		if s.isClosed(at, st) {
			continue
		}
		if b := s.ferryBlock(at, st); best == "" || b < block {
			best, block = st, b
		}
	}
	return best
}

// holdForLimit holds a flight at its gate until the weather that a limit
// of a defect is against has ended at its destination: the flight leaves
// that many minutes late. The delay is the carrier's own, and
// distribution hears it as each delay that the carrier announces.
func (s *Sim) holdForLimit(ctx context.Context, f world.Flight, minutes int) string {
	s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
		// The flight makes up none of this wait in the air.
		pf.Own = max(pf.Own, minutes+pf.Recover)
	})
	s.replan(f)
	now := s.fateOf(f)
	if now.Cancelled {
		return fmt.Sprintf("not done: %s does not fly with a wait of %d minutes: %s", flightName(f), minutes, now.Reason)
	}
	if t := s.Tenants[f.Carrier]; t != nil && now.DepDelay >= announceFrom {
		if err := t.Retime(ctx, f, s.dateOf(f.Carrier), now.DepDelay, now.ArrDelay); err != nil {
			s.log.Debug("the hold for a limit was not announced", "flight", f.Carrier+f.Number, "err", err)
		}
	}
	return fmt.Sprintf("%s waits for the weather at %s: it leaves at %s (+%d), and its aircraft flies it with the defect open", flightName(f), f.To, hhmm(f.DepMin+now.DepDelay), now.DepDelay)
}

// fixForLimit has the defect that stops a leg fixed at the gate.
func (s *Sim) fixForLimit(f world.Flight, tail string, d dayplan.Defect) string {
	fixed, changed, err := s.dayPlan(f.Carrier).FixDefect(s.Manifest, f.Carrier, tail, d.ID, true, s.minuteOf(f.Carrier))
	if err != nil {
		return "not done: " + err.Error()
	}
	return s.fixWords(tail, fixed, true, changed)
}
