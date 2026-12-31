package sim

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/airline"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// The turn of a day in a world by the local clock.
//
// In a world by the UTC clock each carrier's day ends at 00:00 UTC, and
// wrapDay closes the day of the world and starts the next in 1 step. In a
// world by the local clock the UTC day of the world turns at 00:00 UTC
// (turnWorld), and each carrier's operating day turns when the clock comes
// to the carrier's DayStart (rollCarriers).

// staffOf is the rosters as the plan of a UTC day of the world has them:
// those of the carriers that are in that day (workforce.DayStaff). A
// world with no crews has none.
func (s *Sim) staffOf(day int64) dayplan.Staff {
	if s.Workforce == nil {
		return nil
	}
	return s.Workforce.ForDay(func(carrier string) bool { return s.dayOf(carrier) == day })
}

// bootPlans builds the 2 plans with which a world by the local clock
// starts: the plan of the day before day 0, for the carriers whose day 0
// has not begun at the minute of the start, and the plan of day 0.
func (s *Sim) bootPlans(m *world.Manifest, day time.Time, opts dayplan.Options) {
	s.od.opts = opts
	s.od.swaps.Store(true)
	if s.econ != nil {
		// A carrier pays the fuel price of the date of its operating day.
		s.econ.carrierDay = s.fuelDay
	}
	// Each carrier is in its day by the clock before a plan asks for its
	// roster: the roster of a carrier in the day before begins there.
	s.daysFromClock(nil)
	if s.Workforce != nil {
		s.Workforce.SetBehind(s.isBack)
	}
	// The first day of a world is built from the schedule, as the day
	// before it is: each aircraft is where its first flight leaves. Made
	// as the next day of the day before, the first day had each aircraft
	// where the plan of that day left it. That plan has its own cancelled
	// flights, and no desk had worked on the aircraft that they left out
	// of place: a world of 6 carriers cancelled 18 of the 306 flights of
	// the first 3 hours of United's first day for want of an aircraft,
	// and none of the 282 of its second day.
	was := s.planBefore(m, day, opts)
	first := opts
	first.DayN, first.Staff = 0, s.staffOf(s.utcDay())
	s.setUTCPlan(dayplan.BuildWith(m, day, delayFor, first))
	s.daysFromClock(was)
	// A carrier that is in the day before at the start begins its first
	// day in the same way: the day before is of the schedule too, and the
	// world flew only its last hours.
	s.od.mu.Lock()
	s.od.fresh = map[string]bool{}
	for code := range s.od.back {
		s.od.fresh[code] = true
	}
	s.od.mu.Unlock()
}

// planBefore builds the plan of the day before the UTC day in which a
// world starts, from the schedule.
func (s *Sim) planBefore(m *world.Manifest, day time.Time, opts dayplan.Options) *dayplan.Plan {
	before := opts
	before.DayN, before.Staff = -1, s.staffOf(s.utcDay()-1)
	if !opts.Calendar.IsZero() {
		before.Calendar = opts.Calendar.AddDate(0, 0, -1)
	}
	return dayplan.BuildWith(m, day, delayFor, before)
}

// daysNow is the carriers by the operating day that each is in: those of
// the day before the UTC day, and those of the UTC day. A set with no
// carrier is not in the list.
func (s *Sim) daysNow() []map[string]bool {
	back, in := map[string]bool{}, map[string]bool{}
	for code := range s.Tenants {
		if s.isBack(code) {
			back[code] = true
		} else {
			in[code] = true
		}
	}
	var out []map[string]bool
	for _, set := range []map[string]bool{back, in} {
		if len(set) > 0 {
			out = append(out, set)
		}
	}
	return out
}

// closePos is a position past the end of a carrier's operating day and of
// each of its flights: the minute at which its scorecard is closed.
func (s *Sim) closePos(code string) float64 { return float64(s.dayEnds(code) + dayMinutes) }

// rankClosed ranks the carriers whose day closes against the world, and
// keeps the scorecard of each. When each carrier closes at 00:00 UTC they
// are the world. A carrier that closes at its own minute is ranked
// against the last closed day of each other carrier.
func (s *Sim) rankClosed(rows []airline.CarrierInfo, some bool) []airline.CarrierInfo {
	s.od.mu.Lock()
	defer s.od.mu.Unlock()
	if some {
		mine := map[string]bool{}
		for _, r := range rows {
			mine[r.Code] = true
		}
		all := append([]airline.CarrierInfo(nil), rows...)
		var others []string
		for code := range s.od.closed {
			if !mine[code] {
				others = append(others, code)
			}
		}
		sort.Strings(others)
		for _, code := range others {
			all = append(all, airline.CarrierInfo{Code: code, Score: s.od.closed[code]})
		}
		airline.RankAgainstTheWorld(all)
		rows = all[:len(rows)]
	} else {
		airline.RankAgainstTheWorld(rows)
	}
	if s.od.closed == nil {
		s.od.closed = map[string]airline.Scorecard{}
	}
	for _, r := range rows {
		s.od.closed[r.Code] = r.Score
	}
	return rows
}

// flightsOfDay is the flights of some carriers on the operating day that
// each of them is in.
func (s *Sim) flightsOfDay(only map[string]bool) []world.Flight {
	codes := make([]string, 0, len(only))
	for code := range only {
		if _, runs := s.Tenants[code]; runs {
			codes = append(codes, code)
		}
	}
	sort.Strings(codes)
	var out []world.Flight
	for _, code := range codes {
		out = append(out, s.flying(code)...)
	}
	return out
}

// windowOf is the minutes of a carrier's own day that a turn of the loop
// flies, from the minutes of the UTC day that the loop has: 1,440 later
// for a carrier that is in the day before, and from the first minute of
// its day for a carrier whose day the loop has just turned.
func (s *Sim) windowOf(code string, prev, cur int) (int, int) {
	if from, turned := s.od.from[code]; turned {
		// 1 time: the next turn of the loop goes on from where this one
		// ends.
		prev = from
		delete(s.od.from, code)
	}
	if s.isBack(code) {
		// The loop flew the last minute of the UTC day before the UTC
		// day turned: the next minute of the carrier's day is 1,441.
		return max(prev, 0) + dayMinutes, cur + dayMinutes
	}
	return prev, cur
}

// turnWorld is what the world does at 00:00 UTC in a world by the local
// clock. The number of the UTC day moves on, and the plan of the new UTC
// day is built. No carrier's day ends here: each carrier stays in the day
// that it is in, with the plan of that day, until the clock comes to its
// DayStart (rollCarriers). What is of the world and not of 1 carrier is
// done here: the network plans of the carriers against each other, the
// fuel fares, the flow desk's day, the settlement and the billing between
// carriers, and the saved state.
func (s *Sim) turnWorld(ctx context.Context) {
	release := s.holdClock("starting the next UTC day", len(s.Tenants))
	defer release()
	s.loopAt("the next UTC day of the world")
	// Each carrier is in the day that ends until its own day begins.
	back := map[string]bool{}
	for code := range s.carriers {
		back[code] = true
	}
	s.setBack(back, nil)
	if s.econ != nil {
		s.answerEntrants()
		s.turnUTCDay()
		s.saveState()
		s.tapeFuelFares()
	}
	s.turn.Lock()
	if s.planned() {
		if s.Workforce != nil {
			s.Workforce.TurnDay()
		}
		old := s.utcPlan()
		day := old.CalendarDay()
		if !day.IsZero() {
			day = day.AddDate(0, 0, 1)
		}
		if s.calendar && s.econ != nil {
			_, day = s.Day()
		}
		next := old.Next(s.Manifest, delayFor, day, s.staffOf(s.utcDay()))
		s.setBack(back, old)
		s.setUTCPlan(next)
	}
	s.flowNewDay()
	s.turn.Unlock()
	s.stillClosed(0)
	s.noc.mu.Lock()
	s.noc.asked = map[string]bool{}
	s.noc.events = nil
	s.noc.mu.Unlock()
	if s.rm != nil && s.fill > 0 {
		// Each carrier has sold the day that began on the UTC day before.
		s.rm.SetDay(s.utcDay() - 1)
		s.saveRevenueMemory()
	}
	s.runTurned()
	s.dayTurned()
	// The settlement and the billing between carriers are of the UTC day.
	// They read the books, so they wait for the carriers whose day begins
	// at 00:00 UTC (flyToRolls).
	s.od.settle = true
}

// settleWorld settles and bills the UTC day that ended, after the books of
// the carriers whose day began at 00:00 UTC are written.
func (s *Sim) settleWorld(ctx context.Context) {
	if !s.od.settle {
		return
	}
	s.od.settle = false
	s.od.settling.Add(1)
	go func() {
		defer s.od.settling.Done()
		s.Settle(ctx)
		s.Bill(ctx)
		s.setOverheads()
	}()
}

// dayRoll is the carriers whose operating day begins at 1 minute of the
// UTC day.
type dayRoll struct {
	start int
	codes []string
}

// rollsDue is the carriers that are in the day before and whose operating
// day begins at or before a minute of the UTC day, by the minute.
func (s *Sim) rollsDue(cur int) []dayRoll {
	by := map[int][]string{}
	s.od.mu.RLock()
	for code := range s.od.back {
		if at := s.dayBegins(code); at <= cur {
			by[at] = append(by[at], code)
		}
	}
	s.od.mu.RUnlock()
	out := make([]dayRoll, 0, len(by))
	for at, codes := range by {
		sort.Strings(codes)
		out = append(out, dayRoll{at, codes})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].start < out[j].start })
	return out
}

// flyToRolls flies the world to each minute, from prev to cur, at which a
// carrier's operating day begins, and turns the day of those carriers
// there. It returns the minute to which it has flown.
func (s *Sim) flyToRolls(ctx context.Context, day time.Time, prev, cur int, sky *skyState) int {
	if !s.od.any.Load() {
		s.settleWorld(ctx)
		return prev
	}
	defer s.settleWorld(ctx)
	for _, r := range s.rollsDue(cur) {
		if r.start > prev {
			// The last minutes of the day that ends, for each carrier.
			s.flyFlights(ctx, day, prev, r.start, sky)
			prev = r.start
		}
		s.rollCarriers(ctx, day, r, sky)
	}
	return prev
}

// rollCarriers turns the operating day of some carriers: the day that
// ends is closed into the books, and the next begins. It is what wrapDay
// does at 00:00 UTC for each carrier of a world by the UTC clock, done for
// the carriers whose day begins at this minute.
//
// The book of a carrier is purged and written again here, when its day
// begins. A flight of the day that ends that is on the ground or in the
// air has no record from then, and a flight that leaves in the first 3
// hours of the new day has its first steps before the book is written
// (docs/known-defects.md).
func (s *Sim) rollCarriers(ctx context.Context, day time.Time, r dayRoll, sky *skyState) {
	only := map[string]bool{}
	for _, code := range r.codes {
		only[code] = true
	}
	release := s.holdClock("closing the day of "+strings.Join(r.codes, " ")+" and starting the next", len(r.codes))
	s.loopAt("the end of the operating day of " + strings.Join(r.codes, " "))
	s.lastCallOf(ctx, day, only)
	sky.overnightOf(s, day, only)
	s.closeDayOf(only)
	s.desk.resetOf(only)
	// The book of the day that ends goes before the carriers are in the
	// new day, and their inventories with it. The seats of a flight are
	// those of the day that its carrier is in: a flight that does not fly
	// on the new day of the week has no seat from the moment that the day
	// turns. With the book of the day before still counted, each cabin of
	// such a flight had bookings and no seat until the new book was
	// written: on 30 December 2026 /invariants.json showed 101 such
	// cabins of United in the seconds of a turn, as cabins sold over
	// their seats.
	books := s.fill > 0 && len(s.Tenants) > 0
	if books {
		s.loopAt("the books of the operating day of " + strings.Join(r.codes, " ") + " that ends")
		if left := s.awaitCoupons(ctx, couponGrace); left > 0 {
			s.log.Warn("a carrier's books go, and coupon messages of its day have no answer", "carriers", strings.Join(r.codes, " "), "messages", left)
		}
		before := time.Now()
		s.od.mu.RLock()
		for _, code := range r.codes {
			if at, ok := s.od.started[code]; ok && at.Before(before) {
				before = at
			}
		}
		s.od.mu.RUnlock()
		s.purgeTenantsOf(ctx, before, only)
		s.rebuildInventoriesOf(ctx, only)
	}
	s.turn.Lock()
	old := s.dayPlan(r.codes[0])
	// The carriers are in the UTC day of the world from here.
	s.od.mu.Lock()
	for _, code := range r.codes {
		delete(s.od.back, code)
	}
	if len(s.od.back) == 0 {
		s.od.back, s.od.was = nil, nil
		s.od.any.Store(false)
	}
	if s.od.from == nil {
		s.od.from, s.od.started = map[string]int{}, map[string]time.Time{}
	}
	for _, code := range r.codes {
		// The loop flies the new day from its first minute.
		s.od.from[code] = r.start - 1
		s.od.started[code] = time.Now()
	}
	s.od.mu.Unlock()
	for _, code := range r.codes {
		if s.Workforce != nil {
			s.Workforce.NextDayOf(code)
		}
		s.od.mu.Lock()
		fresh := s.od.fresh[code]
		delete(s.od.fresh, code)
		s.od.mu.Unlock()
		// The first day that a carrier begins in a world is of the
		// schedule (bootPlans). Each later day begins where the day
		// before left each aircraft.
		if s.planned() && old != s.utcPlan() && !fresh {
			s.utcPlan().StartCarrier(s.Manifest, old, code)
		}
		if t := s.Tenants[code]; t != nil {
			t.NewDay()
			t.ForgetNameLists()
		}
	}
	for _, m := range []*sync.Map{&s.announced, &s.askedAircraft, &s.askedTomorrow, &s.saidStays, &s.askedCheck, &s.spareUsed, &s.saidCheck,
		&s.routedAt, &s.checkPlans, &s.waits, &s.nightTold, &s.gateTold, &s.reinstated} {
		clearOf(m, only)
	}
	s.turn.Unlock()
	s.recoverOvernightOf(only)
	for _, code := range r.codes {
		s.routeToChecks(ctx, code)
	}
	if books {
		s.loopAt("the books of the new operating day of " + strings.Join(r.codes, " "))
		s.fillDayOf(ctx, only)
		s.rebuildInventoriesOf(ctx, only)
	}
	s.setOverheads()
	s.openEarly(ctx, day, only)
	release()
	s.askGroupsOf(ctx, s.utcDay()+1, only)
	s.log.Info("a carrier's operating day began", "carriers", strings.Join(r.codes, " "), "day", s.utcDay(), "minute", r.start)
}

// openEarly gives the airports the first steps of the flights that leave
// in the first hours of a carrier's day: each step that the timetable has
// before the minute at which the day begins. A flight 30 minutes after
// the day start has its name list, the passengers who came to the counter
// before then, and its amendments here, and its boarding in the loop.
//
// The book of a carrier's day is written when the day begins, so these
// steps cannot be on the evening before, as they are in a world by the
// UTC clock. There they read the book of the day that ended: the airport
// had the names of the passengers of yesterday's flight, it accepted
// them, and the passengers of the day found the seats taken and were
// denied boarding. On 30 December 2026 a live world of 6 carriers denied
// 5,698 passengers of Emirates in 15 hours.
//
// The clock is held while this runs, and the steps of 1 flight are in
// their order. The loop does the steps from the day's first minute on.
func (s *Sim) openEarly(ctx context.Context, day time.Time, only map[string]bool) {
	var wg sync.WaitGroup
	some := make(chan struct{}, 8)
	for code := range only {
		t := s.Tenants[code]
		if t == nil || s.External(code) {
			continue
		}
		begins, date := s.dayBegins(code), s.dayDate(code, day)
		for _, f := range s.timetable(code) {
			if f.DepMin-groundEvents[0].before >= begins || !s.fliesOn(f, date) || s.isClosed(f.From, f.To) {
				continue
			}
			wg.Add(1)
			some <- struct{}{}
			go func(t *host.Tenant, f world.Flight) {
				defer wg.Done()
				defer func() { <-some }()
				s.earlySteps(ctx, t, f, date, begins)
			}(t, f)
		}
	}
	wg.Wait()
}

// earlySteps does the ground steps of 1 flight that the timetable has
// before the minute at which its carrier's day begins.
func (s *Sim) earlySteps(ctx context.Context, t *host.Tenant, f world.Flight, date time.Time, begins int) {
	for _, g := range groundEvents {
		if f.DepMin-g.before >= begins {
			continue
		}
		if s.fateOf(f).Cancelled && g.before < cancelledBefore {
			continue
		}
		if err := g.do(ctx, s, t, f, date); err != nil && !errors.Is(err, dcs.ErrFlightNotFound) {
			s.log.Debug(g.what+" failed", "flight", f.Carrier+f.Number, "err", err)
		}
		if g.what != "pnl" {
			continue
		}
		// The name list goes as messages. The counter opens when the
		// airport has each name, and not before.
		until := time.Now().Add(earlyListWait)
		for !t.ListArrived(f, date) && ctx.Err() == nil {
			if time.Now().After(until) {
				s.log.Warn("the name list of a flight of the first hours of a day is not whole at the airport", "flight", f.Carrier+f.Number, "waited", earlyListWait)
				break
			}
			time.Sleep(2 * time.Millisecond)
		}
	}
}

// earlyListWait is how long the first steps of a flight wait, by the wall
// clock, for the name list to come to the airport when the day begins.
// The clock of the world is held for that time.
var earlyListWait = 30 * time.Second

// clearOf takes out of a map of the day each key that is of 1 of some
// carriers: a key begins with the carrier's code, and a flight number or
// a "/" follows it.
func clearOf(m *sync.Map, only map[string]bool) {
	m.Range(func(k, _ any) bool {
		if key, ok := k.(string); ok && keyOf(only, key) {
			m.Delete(k)
		}
		return true
	})
}

// keyOf reports whether a key of a flight or of an aircraft is of 1 of
// some carriers.
func keyOf(only map[string]bool, key string) bool {
	for n := 2; n <= 3 && n < len(key); n++ {
		if c := key[n]; only[key[:n]] && (c == '/' || (c >= '0' && c <= '9')) {
			return true
		}
	}
	return false
}
