package sim

// Irregular operations in the world: the distribution systems run jetway's
// irops engine against the schedule-change queue, with the manifest as the
// schedule it looks alternatives up in. When Heathrow closes and every
// flight touching it is cancelled by ASM, the bookings those cancellations
// queued are moved to the next flights over the same city pairs -- real
// sells and real cancels on the wire -- and the halos on the globe fade as
// they go. What nothing can carry stays on the queue, which is where a
// person would find it.

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// alternatives implements irops.Schedule from the manifest: flights over the
// dead segment's city pair departing after it, the same day and then the
// next, nearest first within each tier. The tiers are the carrier's own
// flights, the flights it markets under its own code, its joint venture
// partners, its codeshare partners, its alliance, and then anyone.
func (s *Sim) alternatives(ctx context.Context, dead pnr.Segment) ([]irops.Candidate, error) {
	sameNum := func(a, b string) bool { return strings.TrimLeft(a, "0") == strings.TrimLeft(b, "0") }
	// The dead flight's own departure, whether the passenger held it under
	// the operator's code or a marketing carrier's.
	deadDep := -1
	for _, f := range s.timetable(dead.Carrier) {
		// A number that flies several legs: the leg the passenger held.
		if sameNum(f.Number, dead.FlightNum) && (dead.Board == "" || f.From == dead.Board) {
			deadDep = f.DepMin
			break
		}
	}
	if deadDep < 0 {
		for _, fs := range s.timetables() {
			for _, f := range fs {
				if f.Marketing == dead.Carrier && sameNum(f.MarketingNumber, dead.FlightNum) {
					deadDep = f.DepMin
				}
			}
		}
	}
	now := 0
	if s.clock != nil {
		now = int(s.utcPos(time.Now()))
	}
	type cand struct {
		f       world.Flight
		carrier string // the code the seat is sold under
		number  string
		day     int // 0 same day, 1 next
		sortBy  int
	}
	var out []cand
	for code, fs := range s.timetables() {
		for _, f := range fs {
			if f.From != dead.Board || f.To != dead.Off {
				continue
			}
			if f.Actual != nil && f.Actual.Cancelled {
				continue // the record says this one did not fly either
			}
			// A flight is an alternative on a day that the schedule has
			// it: today, or tomorrow. One that is off today can be
			// tomorrow's, and one that flies today can be off tomorrow.
			today, next := s.fliesOn(f, s.dateOf(f.Carrier)), s.fliesOn(f, s.dateOf(f.Carrier).AddDate(0, 0, 1))
			// Nor one the day has cancelled, nor one at an airport that
			// is closed: a passenger moved onto it is stranded again, and
			// its own cancellation has already gone out, so nobody would
			// move the passenger a second time.
			fate := s.fateOf(f)
			if (today && fate.Cancelled) || s.isClosed(f.From, f.To) {
				continue
			}
			isDead := (code == dead.Carrier && sameNum(f.Number, dead.FlightNum)) ||
				(f.Marketing == dead.Carrier && sameNum(f.MarketingNumber, dead.FlightNum))
			if isDead {
				continue
			}
			// Own metal first, however much later it leaves: a carrier
			// protects its stranded passengers on its own flights and
			// interlines them only when it has nothing, because another
			// carrier's seat is another carrier's revenue. Its own code on a
			// partner's aircraft -- a codeshare it markets -- comes next,
			// sold under its own number so the booking stays its own.
			// After that the partners, closest first: a joint venture
			// partner's seat is revenue the two share, an alliance
			// partner's costs a smaller service charge than a stranger's.
			// Within each tier, the nearest departure.
			carrier, number, tier := code, f.Number, 5
			switch {
			case code == dead.Carrier:
				tier = 0
			case f.Marketing == dead.Carrier && f.MarketingNumber != "":
				carrier, number, tier = f.Marketing, f.MarketingNumber, 1
			case s.commerce != nil:
				tier = 1 + s.commerce.partners.Rank(dead.Carrier, code)
			}
			// Today's flight is an alternative while a passenger can
			// still check in for it. One that has left is tomorrow's.
			switch {
			case today && s.utcOf(f.Carrier, f.DepMin) > s.utcOf(dead.Carrier, deadDep) && s.nowOf(f.Carrier, now) < f.DepMin+fate.DepDelay-checkinCloses:
				out = append(out, cand{f: f, carrier: carrier, number: number, day: 0, sortBy: tier*10000 + f.DepMin})
			case next:
				out = append(out, cand{f: f, carrier: carrier, number: number, day: 1, sortBy: tier*10000 + dayMinutes + f.DepMin})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].sortBy < out[j].sortBy })
	if len(out) > 12 {
		out = out[:12]
	}
	res := make([]irops.Candidate, 0, len(out))
	for _, c := range out {
		dep := dead.Depart.AddDate(0, 0, c.day)
		res = append(res, irops.Candidate{
			Carrier: c.carrier, FlightNum: c.number, Board: c.f.From, Off: c.f.To,
			Depart:     dep,
			DepartTime: hhmm(c.f.DepMin), ArriveTime: hhmm(c.f.ArrMin),
		})
	}
	return res, nil
}

func hhmm(min int) string {
	min = ((min % dayMinutes) + dayMinutes) % dayMinutes
	return time.Date(2000, 1, 1, min/60, min%60, 0, 0, time.UTC).Format("1504")
}

// startIROPS runs the engine on one distribution system.
func (s *Sim) startIROPS(ctx context.Context, g *GDSNode, every time.Duration, log *slog.Logger) *irops.Engine {
	eng := s.iropsEngine(g, log)
	if every <= 0 {
		every = 15 * time.Second
	}
	go eng.Run(ctx, every)
	return eng
}

// iropsEngine is the engine of one distribution system. An agency asks a
// new one for another flight than the one that a passenger declines
// (agencies.go).
func (s *Sim) iropsEngine(g *GDSNode, log *slog.Logger) *irops.Engine {
	return &irops.Engine{
		Gateway: g.GW, Store: g.Store, Queues: g.GW.Queues,
		Schedule: irops.ScheduleFunc(s.alternatives),
		// The rest of the trip, over a connection when no flight of the
		// pair has room (reaccom.go). The engine then uses these and
		// not the flights of Schedule.
		Routes:     irops.RouterFunc(s.routings),
		Departed:   s.segmentDeparted,
		ClassOrder: host.ReaccomClasses,
		By:         "irops-" + strings.ToLower(g.Designator),
		Log:        log,
		// The booking of an agency of the world has its new flights as TK
		// until the agency accepts them (agencies.go).
		Advise: s.agencyOf,
		// Full flights are the normal case on a filled day: ask the carriers
		// for what the cache does not offer on free sale, and give each
		// answer the time a real link takes.
		AskCarriers:  true,
		ReplyTimeout: 15 * time.Second,
		OnRebooked: func(ctx context.Context, item *store.QueueItem, out irops.Outcome) {
			s.Rebooked.Add(1)
			s.Stats.OnRebooked()
			s.Eye.OnRebooked(item.Reason)
			s.agencyMoved(ctx, g, item, out)
			// A reprotected passenger's ticket still covers the dead leg;
			// the involuntary reissue puts a document on the new one, and
			// settlement carries the exchange.
			if rec, err := g.Store.GetPNR(ctx, item.Locator); err == nil && len(rec.FlightTickets()) > 0 {
				if _, err := g.GW.Exchange(ctx, item.Locator, gateway.ExchangeOptions{By: "irops", Reason: item.Reason}); err == nil {
					s.Exchanged.Add(1)
				} else {
					log.Debug("involuntary reissue failed", "locator", item.Locator, "err", err)
				}
			}
		},
	}
}
