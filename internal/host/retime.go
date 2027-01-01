package host

// The carrier tells each party the time of a flight.
//
// A flight has 1 time at a moment, and 4 kinds of party hold a time of
// it: the carrier's departure control, the distribution systems, a
// partner that sells the flight under its own code, and each booking of
// the carrier's own book that has a contact (laws.Notice, docs/laws.md).
// TellTime is the 1 function that tells them. Each command and each desk
// that moves the time of a flight calls it: the ground timetable 125
// minutes before the departure, the retime lever, a wait for connecting
// passengers, a hold for a defect, a flight that is put back.
//
// Until 31 December 2026 the carrier told a time 1 time for a flight in a
// day. When the delay grew, or the carrier made it shorter, the day's plan
// had the new time and nobody else had: the distribution systems and the
// passengers kept the first time, and a passenger of a delay that grew to
// 4 hours was not asked whether the money back was wanted. The command
// that moved the time said that it was done.
//
// The plan moves a time with no command too: an aircraft that is later, a
// slot that improves, a swap. AtTheAirport hears each minute of the
// world, and timesMoved then tells the parties of each flight whose time
// in the plan is a change of status against the time that they hold: 30
// minutes or more, later or sooner (laws.StatusChange, from 14 CFR
// 259.8). A command of a seat tells the time that it gave, to the minute.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// flightTimes is what each party holds of the time of 1 flight.
type flightTimes struct {
	f   world.Flight
	day time.Time
	// parties are the carrier's departure control, the distribution
	// systems, and the partner that sells the flight under its own code.
	parties []laws.Known
	// books is the bookings that a notice of a time reached, by their
	// locators, and at the minute of the day of the last notice to each.
	books map[string]laws.Known
	at    map[string]int
}

// timesOf is the record of a flight's time, made when the flight has
// none: each party then holds the schedule. The caller holds the lock.
func (r *reaccom) timesOf(f world.Flight, day time.Time) *flightTimes {
	if r.times == nil {
		r.times = map[string]*flightTimes{}
	}
	key := reaccomKey(f)
	ft := r.times[key]
	if ft == nil {
		ft = &flightTimes{f: f, books: map[string]laws.Known{}, at: map[string]int{}}
		ft.parties = []laws.Known{laws.Knows(laws.PartyControl, f.DepMin, f.ArrMin), laws.Knows(laws.PartyDistribution, f.DepMin, f.ArrMin)}
		if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" {
			ft.parties = append(ft.parties, laws.Knows(laws.PartyPartner+" "+f.Marketing, f.DepMin, f.ArrMin))
		}
		r.times[key] = ft
	}
	if !day.IsZero() {
		ft.day = day
	}
	return ft
}

// toldTimes is told that a notice of new times reached a booking: the
// booking holds those times. The caller holds the lock.
func (r *reaccom) toldTimes(key, locator string, at int, departs, arrives string) {
	f, ok := r.legs[key]
	if !ok {
		return
	}
	ft := r.timesOf(f, time.Time{})
	dep, okd := minutesOfHHMM(departs)
	arr, oka := minutesOfHHMM(arrives)
	if !okd || !oka {
		return
	}
	ft.books[locator] = laws.Known{Party: laws.PartyBooking + " " + locator, Is: laws.HoldsNewTime, Dep: dep, Arr: arr}
	ft.at[locator] = at
}

// Told is what a telling of a flight's time did.
type Told struct {
	// Dep and Arr are the minutes of the day at which the flight leaves
	// and lands, as each party now holds them.
	Dep, Arr int
	// Notices is the notices to the bookings of the carrier's own book,
	// and Passengers the passengers whom they were for.
	Notices, Passengers int
	// Moves is the tellings that were made, 1 for each party and 1 for
	// the bookings.
	Moves []laws.Made
}

// TellTime tells each party of a flight the time at which it now leaves
// and lands: depDelay and arrDelay minutes after the schedule. A party
// that holds that time already is not told again. When no party is told,
// TellTime gives the *laws.Refusal of the telling: each party holds the
// time, or the flight is cancelled.
//
// The passengers of the carrier's own book are told the new times. When
// the delay is long, each passenger who holds the flight answers it
// (delays.go), and answers again when the delay grows.
func (t *Tenant) TellTime(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) (Told, error) {
	return t.tellTime(ctx, f, day, depDelay, arrDelay, "command")
}

// tellTime is TellTime. by says who asks, for the log: a command or a
// desk, or the minute's pass.
func (t *Tenant) tellTime(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int, by string) (Told, error) {
	depDelay, arrDelay = max(depDelay, 0), max(arrDelay, 0)
	dep, arr := f.DepMin+depDelay, f.ArrMin+arrDelay
	name := f.Carrier + f.Number + " from " + f.From
	out := Told{Dep: dep, Arr: arr}
	if t.isCancelled(f, day) {
		return out, laws.Notice.Refuse(name+" for "+laws.PartyDistribution, laws.KnowsCancelled, laws.TellTime, "")
	}
	r := t.desk()
	if r == nil {
		// A carrier with no desk keeps no record of the times: it tells
		// distribution each time that it is asked.
		return out, t.sendTimes(ctx, f, day, depDelay, arrDelay)
	}
	// 1 telling of a flight at a time: the lever and the minute's pass can
	// ask together.
	r.timeMu.Lock()
	defer r.timeMu.Unlock()
	r.mu.Lock()
	ft := r.timesOf(f, day)
	next := make([]laws.Known, len(ft.parties))
	var refused error
	what := fmt.Sprintf("it leaves at %s (+%d) and lands at %s (+%d)", hhmmOf(dep), depDelay, hhmmOf(arr), arrDelay)
	for i, k := range ft.parties {
		n, err := k.Tell(name, dep, arr, false)
		if err != nil {
			refused, next[i] = err, k
			continue
		}
		next[i] = n
		out.Moves = append(out.Moves, laws.Made{Class: laws.ClassFlight, Subject: name + " for " + k.Party, Was: k.Is, On: laws.TellTime, Is: n.Is, What: what})
	}
	was, heldDep := ft.parties[0].Is, ft.parties[0].Dep
	r.mu.Unlock()
	if len(out.Moves) == 0 {
		return out, refused
	}
	// 1 schedule message tells the distribution systems, and the partner
	// under its own code.
	if err := t.sendTimes(ctx, f, day, depDelay, arrDelay); err != nil {
		out.Moves = nil
		return out, err
	}
	r.mu.Lock()
	ft.parties = next
	r.mu.Unlock()
	// The passengers in the carrier's own book are told the new times.
	out.Notices, out.Passengers = t.tellRetimed(ctx, f, day, depDelay, arrDelay)
	if out.Notices > 0 {
		out.Moves = append(out.Moves, laws.Made{Class: laws.ClassFlight, Subject: fmt.Sprintf("%s for %d bookings", name, out.Notices), Was: was, On: laws.TellTime, Is: laws.HoldsNewTime,
			What: fmt.Sprintf("%d notices for %d passengers: %s", out.Notices, out.Passengers, what)})
	}
	// A passenger of a long delay may ask for the money back (delays.go).
	t.answerDelay(ctx, f, day, depDelay, arrDelay)
	minute := 0
	if r.world.Minute != nil {
		minute = r.world.Minute()
	}
	t.log.Info("flight retimed", "flight", f.Carrier+f.Number, "board", f.From, "delay", depDelay, "held", heldDep-f.DepMin, "by", by, "minute", minute, "std", f.DepMin)
	return out, nil
}

// toldCancelled is told that the world has heard a flight's cancellation:
// the carrier's departure control, distribution and the partner know it
// (laws.Notice). The messages go out from the world's own code, which
// tells the airport last, and that is when this is called.
func (t *Tenant) toldCancelled(r *reaccom, f world.Flight, day time.Time) {
	name := f.Carrier + f.Number + " from " + f.From
	r.mu.Lock()
	defer r.mu.Unlock()
	ft := r.timesOf(f, day)
	for i, k := range ft.parties {
		if n, err := k.Cancel(name); err == nil {
			ft.parties[i] = n
		}
	}
}

// toldFliesAgain is told that a cancelled flight flies again: each party
// holds the time that it held before. A party that held another time than
// the schedule's is then told the time that the flight now has: a
// distribution system's segment keeps its times through a cancellation,
// and the flight can have another time when it is put back.
func (t *Tenant) toldFliesAgain(ctx context.Context, r *reaccom, f world.Flight, day time.Time) {
	name := f.Carrier + f.Number + " from " + f.From
	held := false
	r.mu.Lock()
	if ft := r.times[reaccomKey(f)]; ft != nil {
		for i, k := range ft.parties {
			if n, err := k.FliesAgain(name, f.DepMin, f.ArrMin); err == nil {
				ft.parties[i] = n
				held = held || n.Is == laws.HoldsNewTime
			}
		}
	}
	r.mu.Unlock()
	if !held || t.departureDelay == nil {
		return
	}
	dep, arr := t.timeNow(f, day)
	if _, err := t.tellTime(ctx, f, day, dep-f.DepMin, arr-f.ArrMin, "reinstatement"); err != nil {
		var refused *laws.Refusal
		if !errors.As(err, &refused) {
			t.log.Warn("the time of a flight that was put back was not told", "flight", f.Carrier+strings.TrimLeft(f.Number, "0"), "err", err)
		}
	}
}

// sendTimes sends the schedule message with a flight's times to
// distribution, and writes the airport's note of them.
func (t *Tenant) sendTimes(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) error {
	if err := t.sendASM(ctx, f, day, fmt.Sprintf("TIM\n%s%s/%s\n%s", "%s", "%s", "%s", legLine(f, f.DepMin+depDelay, f.ArrMin+arrDelay))); err != nil {
		return err
	}
	note := fmt.Sprintf("STD %s → ETD %s (+%d), ASM TIM to distribution", hhmmOf(f.DepMin), hhmmOf(f.DepMin+depDelay), depDelay)
	if depDelay == 0 {
		note = fmt.Sprintf("STD %s: on its schedule again, ASM TIM to distribution", hhmmOf(f.DepMin))
	}
	t.groundMu.Lock()
	t.retimed[flightKey(f, day)] = note
	t.groundMu.Unlock()
	return nil
}

// TellChanged tells each party the time of a flight when it is a change of
// status against the time that the parties hold (laws.StatusChange). It is
// TellTime for a desk that moved the time by some minutes with no command
// of a seat: a wait for connecting passengers. A time that is less than
// that from the time that the parties hold is not told, and TellChanged
// gives the refusal of the telling.
func (t *Tenant) TellChanged(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) (Told, error) {
	dep, arr := f.DepMin+max(depDelay, 0), f.ArrMin+max(arrDelay, 0)
	if r := t.desk(); r != nil {
		r.mu.Lock()
		ft := r.times[reaccomKey(f)]
		var held laws.Known
		if ft != nil {
			held = ft.parties[0]
		}
		r.mu.Unlock()
		if ft != nil && held.Is == laws.HoldsNewTime && !held.Changed(dep, arr) {
			name := f.Carrier + f.Number + " from " + f.From
			return Told{Dep: held.Dep, Arr: held.Arr}, laws.Notice.Refuse(name+" for "+laws.PartyDistribution, held.Is, laws.TellTime,
				fmt.Sprintf("it holds the departure at %s, and %s is less than %d minutes from it", hhmmOf(held.Dep), hhmmOf(dep), laws.StatusChange))
		}
	}
	return t.tellTime(ctx, f, day, depDelay, arrDelay, "desk")
}

// Retime tells each party the time of a flight that leaves depDelay
// minutes late and lands arrDelay minutes late. It is TellTime for a
// caller that does not read the answer: a telling that says nothing new
// is no error.
func (t *Tenant) Retime(ctx context.Context, f world.Flight, day time.Time, depDelay, arrDelay int) error {
	_, err := t.TellTime(ctx, f, day, depDelay, arrDelay)
	var refused *laws.Refusal
	if errors.As(err, &refused) {
		return nil
	}
	return err
}

// TimesKnown is the time of a flight as each party holds it: the 3 kinds
// of party of the carrier, and each booking that a notice of a time
// reached and that still holds the flight, in the order of the locators.
// told says the carrier told a time of the flight today. A booking that
// was made after the last telling, and one with no contact, is not in the
// list: nobody told it a time.
func (t *Tenant) TimesKnown(ctx context.Context, f world.Flight, day time.Time) (parties []laws.Known, told bool) {
	r := t.desk()
	if r == nil {
		return nil, false
	}
	r.mu.Lock()
	ft := r.times[reaccomKey(f)]
	if ft == nil {
		r.mu.Unlock()
		return nil, false
	}
	parties = append(parties, ft.parties...)
	books := make(map[string]laws.Known, len(ft.books))
	for loc, k := range ft.books {
		books[loc] = k
	}
	r.mu.Unlock()
	for _, k := range parties {
		told = told || k.Is == laws.HoldsNewTime
	}
	var locs []string
	for rec := range t.ownOnFlight(ctx, f, day) {
		if _, ok := books[rec.RecordLocator]; ok {
			locs = append(locs, rec.RecordLocator)
		}
	}
	sort.Strings(locs)
	for _, loc := range locs {
		k := books[loc]
		// A notice has a time of the day. The flight leaves no sooner than
		// its schedule, and can leave or land on the next day.
		for k.Dep < f.DepMin {
			k.Dep += 24 * 60
		}
		for k.Arr < f.ArrMin {
			k.Arr += 24 * 60
		}
		parties = append(parties, k)
	}
	return parties, told
}

// TimeBreaches holds the parties of each flight whose time the carrier
// told today against the time that the flight has in the day's plan
// (laws.OneTime). It gives the count of the flights that were held, and
// each breach. With books, each booking that was told a time and still
// holds the flight is held too: that reads the book 1 time for a flight.
func (t *Tenant) TimeBreaches(ctx context.Context, minute int, books bool) (flights int, breaches []laws.Violation) {
	r := t.desk()
	if r == nil || t.departureDelay == nil {
		return 0, nil
	}
	for _, ft := range t.timesTold(true) {
		name := ft.f.Carrier + ft.f.Number + " from " + ft.f.From
		// A cancellation is a telling too: each party of the carrier knows
		// of it.
		if t.isCancelled(ft.f, ft.day) {
			flights++
			breaches = append(breaches, laws.Heard(name, true, ft.parties)...)
			continue
		}
		dep, arr := t.timeNow(ft.f, ft.day)
		if minute >= dep {
			continue
		}
		heard := laws.Heard(name, false, ft.parties)
		parties, told := ft.parties, false
		for _, k := range ft.parties {
			told = told || k.Is == laws.HoldsNewTime
		}
		if books && told {
			parties, told = t.TimesKnown(ctx, ft.f, ft.day)
		}
		if !told && len(heard) == 0 {
			continue
		}
		flights++
		breaches = append(breaches, heard...)
		if told {
			breaches = append(breaches, laws.OneTime(name, dep, arr, parties)...)
		}
	}
	return flights, breaches
}

// timeNow is the minutes of the day at which a flight leaves and lands
// in the day's plan.
func (t *Tenant) timeNow(f world.Flight, day time.Time) (dep, arr int) {
	depDelay := max(t.departureDelay(f, day), 0)
	arrDelay := depDelay
	if t.inboundDelay != nil {
		arrDelay = max(t.inboundDelay(f, day), 0)
	}
	return f.DepMin + depDelay, f.ArrMin + arrDelay
}

// timesTold is the flights of which the carrier told a party a time
// today, in the order of their keys. With all, it is each flight that has
// a record: those of which a party was told a cancellation too.
func (t *Tenant) timesTold(all bool) []flightTimes {
	r := t.desk()
	if r == nil {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	keys := make([]string, 0, len(r.times))
	for k, ft := range r.times {
		if ft.day.IsZero() {
			continue
		}
		for _, p := range ft.parties {
			if all || p.Is == laws.HoldsNewTime {
				keys = append(keys, k)
				break
			}
		}
	}
	sort.Strings(keys)
	out := make([]flightTimes, 0, len(keys))
	for _, k := range keys {
		out = append(out, flightTimes{f: r.times[k].f, day: r.times[k].day, parties: append([]laws.Known(nil), r.times[k].parties...)})
	}
	return out
}

// timesMoved tells the parties of each flight whose time in the day's
// plan is another one than they hold, at a minute of the world's day. A
// flight of which nobody was told a time is not told here: its delay was
// not announced. A flight that has left is not told.
func (t *Tenant) timesMoved(minute int) {
	r := t.desk()
	if r == nil || t.departureDelay == nil {
		return
	}
	var moved []flightTimes
	for _, ft := range t.timesTold(false) {
		dep, arr := t.timeNow(ft.f, ft.day)
		// The pass tells a change of status, and no smaller move
		// (laws.StatusChange): a schedule message for each minute by which
		// the plan moves a time is more than a carrier's desk sends.
		if minute >= dep || !ft.parties[0].Changed(dep, arr) {
			continue
		}
		moved = append(moved, ft)
	}
	if len(moved) == 0 {
		return
	}
	r.mu.Lock()
	if r.sweeping {
		r.mu.Unlock()
		return
	}
	r.sweeping = true
	r.mu.Unlock()
	go func() {
		defer func() {
			r.mu.Lock()
			r.sweeping = false
			r.mu.Unlock()
		}()
		for _, ft := range moved {
			ctx, cancel := context.WithTimeout(t.bootCtx, time.Minute)
			dep, arr := t.timeNow(ft.f, ft.day)
			if _, err := t.tellTime(ctx, ft.f, ft.day, dep-ft.f.DepMin, arr-ft.f.ArrMin, "pass"); err != nil {
				var refused *laws.Refusal
				if !errors.As(err, &refused) {
					t.log.Warn("the new time of a flight was not told", "flight", ft.f.Carrier+strings.TrimLeft(ft.f.Number, "0"), "err", err)
				}
			}
			cancel()
		}
	}()
}
