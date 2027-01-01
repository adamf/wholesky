package sim

import (
	"context"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/inventory"

	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
)

// The carriers' revenue management memory.
//
// Each carrier keeps a record of every flight's booking window, departure
// by departure (internal/rm). The fill writes a day's windows to it and
// sells the next day's flights under the limits it gives. The day's own
// forecaster reads the booking curve on what a flight's record says the
// flight draws, in place of the tariff's fixed mix. The records are in a
// file beside the state file, written after each day is filled, so a
// world that starts again knows what its flights have taught it.
//
// Each record also holds who came. When a flight's door closes, departure
// control counts each cabin: the bookings it held and the passengers who
// stayed away. From that the carrier sets how many bookings the main
// cabin may hold the next time it is sold, at or over its seats. The
// day's own selling holds the cabin to the limit its fill set.

// initRevenueMemory makes the memory and reads what an earlier run kept.
func (s *Sim) initRevenueMemory(opts Options) {
	s.rmBase.Store(&sync.Map{})
	if opts.Fill <= 0 || opts.NoRevenueMemory {
		return
	}
	s.rm, s.burn = rm.New(), opts.BurnIn
	if opts.StateFile == "" {
		return
	}
	s.rmPath = opts.StateFile + ".rm"
	if err := s.rm.Load(s.rmPath); err != nil {
		s.log.Warn("the carriers' revenue management records were not read; they start again", "file", s.rmPath, "err", err)
		s.rm = rm.New()
		return
	}
	if n := s.rm.Len(); n > 0 {
		s.log.Info("revenue management records read", "cabins", n, "file", s.rmPath)
	}
}

// saveRevenueMemory writes the records to their file.
func (s *Sim) saveRevenueMemory() {
	if s.rm == nil || s.rmPath == "" {
		return
	}
	started := time.Now()
	if err := s.rm.Save(s.rmPath); err != nil {
		s.log.Warn("the carriers' revenue management records were not saved", "file", s.rmPath, "err", err)
		return
	}
	s.log.Debug("revenue management records saved", "cabins", s.rm.Len(), "took", time.Since(started).Round(time.Millisecond).String())
}

// remembered reports whether the carriers' records already hold a day's
// booking windows. A day filled a second time, after a restart say, is
// sold under the records and adds nothing to them.
func (s *Sim) remembered(day int64) bool {
	if s.rm == nil {
		return false
	}
	held, ok := s.rm.Day()
	return ok && held >= day
}

// fillOptions is how a day's booking windows are sold. The travellers of
// each day are their own draw, so a flight's record is of days that
// differ, as a real flight's is.
func (s *Sim) fillOptions(day int64) fill.Options {
	return s.fillOptionsOn(day, s.calendarDay())
}

// fillOptionsOn is fillOptions for a day that has the date of the
// calendar date: the zero time for a world whose calendar does not count.
func (s *Sim) fillOptionsOn(day int64, date time.Time) fill.Options {
	// The carriers' records of the day are of its kind: busy or quiet.
	if s.rm != nil {
		s.rm.SetKind(market.KindOfDay(date))
	}
	return fill.Options{LoadFactor: s.fill, Seed: s.fillSeed + day*7919, Day: s.utcDate(), Tariff: s.tariff, KindRule: s.kindRuleOf,
		Cabins: func(f world.Flight) map[string]int { return host.Cabins(f, s.capacity) },
		// The seats sold before the day are sold to the same travellers
		// the day's own are: the market's, at the carrier's fares, in the
		// channels it sells in. The travellers of a date follow its day of
		// the week and its month: their count, and the share of them on
		// business (market.DayDemand). What a traveller will pay is
		// measured from the lowest regular fare with the fuel part of the
		// market, and the count of the travellers follows that part
		// (fuelDemand). The pool of a flight between 2 regions is larger
		// by the travellers who will not pay a fare there (poolOf).
		Base: s.travellerFare,
		Mix: func(o, d string, km int) market.Mix {
			mix, _ := s.mixFor(o, d, km).OnDay(date)
			return mix
		},
		Offered: func(carrier, channel string) bool { return s.policyOf(carrier).Offered(channel) },
		Share: func(f world.Flight) float64 {
			_, volume := s.mixFor(f.From, f.To, f.KM).OnDay(date)
			return s.shareOf(f) * volume * s.fuelDemand(f.From, f.To, f.KM) * s.poolOf(f)
		},
		Seller: s.seller,
		Channels: func() []string {
			var out []string
			for _, g := range gdsSlots {
				out = append(out, g.Designator)
			}
			return out
		}(),
		// A connection sold in advance makes the station's minimum
		// connecting time, as one sold on the day does.
		Connect: s.connectTime,
		RM:      s.rm,
		// Each carrier's analyst's strategy leans on what its flights'
		// records set, and the rules of the analyst's own stand over it.
		Strategy: s.strategyFor,
		Rules:    s.rulesFor,
		// The strategy for each cabin, the policy for a passenger whose
		// cabin has no seat, and the offer of a seat in front.
		CabinStrategy: s.cabinStrategyFor,
		Oversold:      s.oversoldOf,
		Upgrades:      s.upgradesOf,
		// Each carrier sells its cabins as its ladder of brands, and the
		// pool of travellers is that of a world with brands.
		Brands: s.ladderFor,
		Pool:   s.pool(),
		// The groups that the carrier accepted hold their seats first.
		Groups: s.groupsFor(day),
		// Each carrier's frequent flyer programme, with the award seats
		// of its plan and what its members remember.
		Awards: s.awardsFor(),
		Found:  s.foundFor(),
		// Each carrier's network programme prices its legs from its
		// record of whole trips, unless its analyst has it not do so.
		Network: s.networked,
		// A ticket sold before the day is on the same stock as one sold
		// during it, so that settlement and interline billing find its
		// carrier.
		Accounting: s.accountingCode,
	}
}

// pool is the travellers who consider a flight for each seat that it is
// meant to fly full: the figure of a world whose carriers sell by brand,
// or the fill's own where the world was started with no brands. A world
// that a test builds by hand has no brands.
func (s *Sim) pool() float64 {
	if !s.brands {
		return 0
	}
	return fill.BrandedPool
}

// burnIn sells the booking windows of the days before the world's first,
// when the carriers have no record: the travellers shop and the carriers'
// records fill, and no booking is written. A simulation of revenue
// management is run this way, because a forecaster that has seen nothing
// forecasts nothing.
func (s *Sim) burnIn(ctx context.Context) {
	if s.rm == nil || s.burn <= 0 || s.rm.Len() > 0 || len(s.Tenants) == 0 {
		return
	}
	started := time.Now()
	day := s.utcDay()
	flights := 0
	for back := s.burn; back >= 1; back-- {
		if ctx.Err() != nil {
			return
		}
		// Each day before the first is sold as the day of the calendar
		// that it is: with the flights of its day of the week.
		date := s.calendarDay()
		if !date.IsZero() {
			date = date.AddDate(0, 0, -back)
		}
		sub := &world.Manifest{Flights: s.flightsOn(date)}
		flights = max(flights, len(sub.Flights))
		if _, err := s.dryDay(ctx, sub, day-int64(back), date); err != nil {
			s.log.Warn("burn-in stopped", "err", err)
			return
		}
	}
	s.rm.SetDay(day - 1)
	s.saveRevenueMemory()
	s.log.Info("revenue management burned in", "days", s.burn, "flights", flights, "cabins", s.rm.Len(),
		"took", time.Since(started).Round(time.Millisecond).String())
}

// dryDay sells the booking windows of a day and writes no booking: the
// travellers shop, the carriers' records fill, and the members of each
// programme remember the day. date is the day's date of the calendar: the
// zero time for a world whose calendar does not count.
func (s *Sim) dryDay(ctx context.Context, sub *world.Manifest, day int64, date time.Time) (fill.Plan, error) {
	opts := s.fillOptionsOn(day, date)
	opts.Dry = true
	// What each flight did, for the groups that ask for it next.
	opts.Each = s.groupSeen
	plan, err := fill.Day(ctx, sub, opts, nil)
	if err != nil {
		return plan, err
	}
	s.remember(day, plan)
	return plan, nil
}

// authorized is the bookings a flight's cabin may hold today: the limit
// the carrier set when the day was filled, or the seats when it set none
// or when another aircraft has the flight.
func (s *Sim) authorized(carrier, flightNum, board, compartment string, seats int) int {
	limit := seats
	if s.rm != nil {
		if cab := s.rm.Peek(rm.Key(carrier, flightNum, board, compartment)); cab != nil {
			limit = cab.Limit(seats)
		}
	}
	// A rule of the analyst's own plan may set the bookings the main
	// cabin may take, over its seats or under them.
	if compartment == "Y" {
		limit = s.rulesOfLeg(carrier, flightNum, board).CabinLimit(seats, limit)
	}
	return limit
}

// mostAuthorized is the most bookings that a time frame of a cabin's
// booking window was authorised when the window was last sold: the limit
// at departure, or more where the carrier counted the bookings that will
// be cancelled (rm.Cabin.Profile). A cabin with no record has its seats.
func (s *Sim) mostAuthorized(carrier, flightNum, board, compartment string, seats int) int {
	if s.rm == nil {
		return seats
	}
	if cab := s.rm.Peek(rm.Key(carrier, flightNum, board, compartment)); cab != nil {
		return cab.Most(seats)
	}
	return seats
}

// shown adds a closed flight's cabin to the carrier's record of who
// came: the bookings it held, and the passengers who stayed away.
func (s *Sim) shown(carrier, flightNum, board, compartment string, booked, away int) {
	if s.rm == nil {
		return
	}
	if cab := s.rm.Peek(rm.Key(carrier, flightNum, board, compartment)); cab != nil {
		cab.Show(booked, away)
	}
}

// learned is what a flight's cabin draws on the day of its departure, by
// class, as the carrier's record has it, or nil while the flight has not
// flown long enough to have one. The answer is the day's: it is worked
// out once for a flight and kept until the next day is filled.
func (s *Sim) learned(carrier, flightNum, board, off, compartment string) []inventory.ClassDemand {
	if s.rm == nil || s.tariff == nil {
		return nil
	}
	key := rm.Key(carrier, flightNum, board, compartment)
	kept := s.rmBase.Load()
	if v, ok := kept.Load(key); ok {
		return v.([]inventory.ClassDemand)
	}
	var base []inventory.ClassDemand
	if cab := s.rm.Peek(key); cab != nil && cab.Learned() {
		// A class's fare is the one that is no contract's, for 1 direction.
		// A class that is sold as a round trip has the fare of 1 of the 2
		// directions, as the fill sells it (host.ClassFares). The record is
		// in shares of the cabin's highest fare, and the forecast is in
		// today's money.
		fares := host.ClassFares(s.tariff, carrier, board, off)
		if top := float64(fares[cab.Classes()[0]]); top > 0 {
			// The day is the last time frame of the booking window: the
			// frames before it were sold when the day was filled, and
			// their bookings are in the cabin's count. The demand still
			// to come is that frame's alone. This took the whole window's
			// demand, so a flight 2 hours from its departure was forecast
			// 270 more passengers for its 33 seats, and held its low
			// classes shut all day for travellers who had booked already.
			// A rule of the analyst's own plan may multiply what a class
			// is forecast to draw.
			var in inventory.Influence
			if set := s.rulesOfLeg(carrier, flightNum, board); set != nil && compartment == "Y" {
				in.Demand = func(_ int, class string) float64 { return set.Demand(class) }
			}
			base = cab.ToComeUnder(in, rm.Frames-1, 1, func(class string) float64 { return float64(fares[class]) / top })
			for i := range base {
				base[i].Fare *= top
			}
		}
	}
	kept.Store(key, base)
	return base
}
