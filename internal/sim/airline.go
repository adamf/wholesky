package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/noc"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// The seats' view of the world: what someone running a carrier sees and
// can pull. Everything here is wired to the same tenant, plan and ledger
// the autopilot uses, so a seat's action is the world's action -- an ASM on
// the wire, a fate changed in the plan -- and not a display.

// The cost shape. An airline's cost base per block minute grows with the
// aircraft: fuel, maintenance, ownership, overheads. Crews are priced by
// their agreements (internal/workforce) and the ground staff's overtime
// with them; where the world keeps no rosters, a crew's share of the block
// minute stands in. A delay past fifteen minutes costs fuel, aircraft
// time and goodwill; passengers let down are owed what the law covering
// their flight says (internal/rights), and some take their money back. A
// mishandled bag is a claim. These are the world's numbers, labelled as
// such; the comparison between seats is the point.
const (
	costPerBlockMinBase  = 1000  // cents per block minute, any aircraft
	costPerBlockMinCrew  = 1500  // cents per block minute, crews, when no roster prices them
	costPerBlockMinSeat  = 45    // cents per block minute per seat
	costPerDelayMin      = 5000  // cents per departure minute past fifteen
	costPerCancelledPax  = 30000 // cents per booked passenger, the reprotection estimate a decision quotes
	costPerReserveCall   = 800000
	costPerMishandledBag = 15000
	// refundShare is the share of a cancelled flight's fares that is
	// refunded where no list says what became of the passengers
	// (reaccom.go, cancelledFlight).
	refundShare = 0.25
)

type seatWorld struct{ s *Sim }

// Clock implements airline.World.
func (w seatWorld) Clock() (float64, int) {
	pos := w.s.utcPos(time.Now())
	warp := 0
	if w.s.Eye != nil && w.s.Eye.WarpNow != nil {
		warp = w.s.Eye.WarpNow()
	}
	return pos, warp
}

// at is a carrier's position in its own operating day, at the present: the
// minutes after 00:00 UTC of the UTC day in which its day began. A carrier
// that is still in the day before is 1,440 minutes later than the world's
// clock. The minutes of a carrier's flights, of its plan and of its
// scorecard are on this clock, and each answer to a seat about its carrier
// is at this position. Clock is the position of the world, for a
// question about no carrier: until 30 December 2026 each answer to a seat
// was at that position, and a carrier in the day before had no flight
// flown and each flight "scheduled" in its exports.
func (w seatWorld) at(code string) float64 { return w.s.posOf(strings.ToUpper(code), time.Now()) }

// OperatingDay implements airline.CarrierClock.
func (w seatWorld) OperatingDay(carrier string) airline.OperatingDay {
	s, code, now := w.s, strings.ToUpper(carrier), time.Now()
	day := airline.OperatingDay{Pos: s.posOf(code, now), Day: s.dayOf(code), Date: s.dateOf(code).Format("2006-01-02"),
		DayStart: s.dayBegins(code), Clock: "utc", UTCPos: s.utcPos(now)}
	if s.localClock() {
		day.Clock = "local"
	}
	return day
}

// Carriers implements airline.World: the carriers this machine runs, with
// scorecards from the last pass -- a machine runs hundreds, and a lobby
// that computed each on every request would not answer in time.
func (w seatWorld) Carriers() []airline.CarrierInfo {
	out := append(w.OwnCarriers(), w.s.joinedCarriers()...)
	airline.RankAgainstTheWorld(out)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// OwnCarriers implements airline.OwnCarriers: this world's carriers alone,
// with no request to any joined world -- which is what a joined world asks
// for, so two lobbies never ask each other in a loop.
func (w seatWorld) OwnCarriers() []airline.CarrierInfo {
	scores := w.s.scores()
	var out []airline.CarrierInfo
	codes := map[string]bool{}
	for code := range w.s.Tenants {
		codes[code] = true
	}
	for _, code := range w.s.Externals() {
		if _, known := w.s.carriers[code]; known {
			codes[code] = true
		}
	}
	for code := range codes {
		c := w.s.carriers[code]
		sc, ok := scores[code]
		if !ok {
			sc = w.score(code)
		}
		info := airline.CarrierInfo{Code: code, Name: c.Name, Hub: c.Hub, Flights: len(w.s.flying(code)), Score: sc}
		if w.s.External(code) {
			info.External = true
		}
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// Has implements airline.HasCarrier: a carrier this machine runs or has
// handed to a node.
func (w seatWorld) Has(code string) bool {
	code = strings.ToUpper(code)
	if _, ok := w.s.Tenants[code]; ok {
		return true
	}
	return w.s.External(code)
}

// scores is every local carrier's scorecard, recomputed in one pass when
// the last is more than a few seconds old.
func (s *Sim) scores() map[string]airline.Scorecard {
	s.scoreMu.Lock()
	defer s.scoreMu.Unlock()
	if time.Since(s.scoreAt) < 10*time.Second && s.scoreCache != nil {
		return s.scoreCache
	}
	out := make(map[string]airline.Scorecard, len(s.Tenants))
	w := seatWorld{s}
	for code := range s.Tenants {
		out[code] = w.score(code)
	}
	for _, code := range s.Externals() {
		if _, ok := out[code]; !ok {
			out[code] = w.score(code)
		}
	}
	s.scoreCache, s.scoreAt = out, time.Now()
	return out
}

// flightStatus is where a flight is in its day.
func (w seatWorld) flightStatus(f world.Flight, fate dayplan.Flight, pos float64) string {
	if fate.Off {
		return statusOff
	}
	t := w.s.Tenants[f.Carrier]
	if t != nil && !w.s.External(f.Carrier) && t.Cancelled(f, w.s.dateOf(f.Carrier)) {
		return "cancelled"
	}
	if fate.Cancelled {
		// The plan's cancellation is a fact of the day only once it has
		// been announced; until then the flight is scheduled and a seat may
		// still rescue it.
		if pos >= float64(f.DepMin-cancelledBefore) {
			return "cancelled"
		}
		return "scheduled"
	}
	dep := float64(f.DepMin + fate.DepDelay)
	arr := float64(f.ArrMin + fate.ArrDelay)
	switch {
	case pos >= arr:
		return "landed"
	case pos >= dep:
		return "departed"
	case pos >= dep-30:
		return "boarding"
	case pos >= float64(f.DepMin)-180:
		return "open"
	}
	return "scheduled"
}

func (w seatWorld) booked(f world.Flight) (booked, seats int) {
	booked, seats, ok := w.inInventory(f)
	if !ok {
		// No book of the carrier's here: what the distribution systems
		// sold on the leg, from the ledger or the core's feed.
		return w.s.legSeats(f), f.Seats
	}
	if w.s.reinstatedOf(f) != nil {
		// A flight that was cancelled and put back has the passengers who
		// are still on it. The ledger still counts on the leg the fares of
		// the passengers who were moved.
		return booked, max(seats, f.Seats)
	}
	// The schedule's own seat count is the cabin when the fleet table
	// knows less; the distribution systems' word on seats sold is the
	// floor when the inventory here knows less.
	seats = max(seats, f.Seats)
	booked = max(booked, w.s.legSeats(f))
	return booked, seats
}

// inInventory is the seats that the carrier's own inventory counts as
// sold on a flight today, and the seats of its cabins. ok is false for a
// carrier whose book is not on this machine.
//
// The ledger counts a fare once, on the leg that it was sold for. The
// inventory gives up the seat of a passenger who is moved. So for a
// cancelled flight this is the passengers who are still on it, and the
// ledger's count is the passengers that the flight was sold to.
func (w seatWorld) inInventory(f world.Flight) (sold, seats int, ok bool) {
	t := w.s.Tenants[f.Carrier]
	if t == nil || t.Inventory == nil || w.s.External(f.Carrier) {
		return 0, 0, false
	}
	wire := strings.ToUpper(w.s.dateOf(f.Carrier).Format("02Jan"))
	for comp, n := range w.s.cabinsOf(f) {
		seats += n
		for _, k := range t.Inventory.SoldByClass(f.Carrier, f.Number, wire, f.From, comp) {
			sold += k
		}
	}
	return sold, seats, true
}

// statusOff is the status of a flight that the schedule does not have on
// the day of the week.
const statusOff = "off"

// Flights implements airline.World.
func (w seatWorld) Flights(carrier string) []airline.FlightState {
	code := strings.ToUpper(carrier)
	pos := w.at(code)
	t := w.s.Tenants[code]
	var out []airline.FlightState
	for _, f := range w.s.timetable(code) {
		fate := w.s.fateOf(f)
		booked, seats := w.booked(f)
		status := w.flightStatus(f, fate, pos)
		if status == "cancelled" {
			// The board has the passengers who are still on a cancelled
			// flight. The count that was sold stays in the ledger, and the
			// larger of the 2 hid every passenger that the carrier moved.
			if on, _, ok := w.inInventory(f); ok {
				booked = on
			}
		}
		st := airline.FlightState{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), ETD: hhmm(f.DepMin + fate.DepDelay), STA: hhmm(f.ArrMin + fate.ArrDelay),
			DelayMin: fate.DepDelay, Status: status, Tail: w.s.reg(f), Type: f.Equipment, Operator: f.Operator, Seats: seats, Cabins: cabins.Version(w.s.cabinsOf(f)), Booked: booked,
			Revenue: w.s.legRevenue(f)}
		st.Delay, st.Crew = fateLines(fate, w.s.crewFrom(f))
		if !fate.Cancelled {
			st.CrewWait, st.CrewKept = fate.LateCrew, fate.Kept
			if st.Stand = fate.Stand; fate.TowAt > 0 {
				st.TowAt = hhmm(fate.TowAt)
			}
		}
		if st.Airport = w.s.airportLine(f, fate); st.Airport != "" {
			st.TaxiOut, st.TaxiIn = w.s.taxi(f)
			st.RunwayWait, st.GateHold = max(fate.Queue, 0), fate.Hold
			st.GateWait, st.RemoteStand, st.Bus, st.GateChoice = fate.GateWait, fate.Remote, fate.Bus, fate.GateChoice
			st.Gate = gateSizeName(fate.GateSize)
			st.DeIce, st.DeIced, st.DeIceHold, st.DeIceCost = fate.DeIce, fate.DeIced, fate.DeIceHold, deIceCost(f, fate)
			if st.DeIceCost > 0 {
				st.Delay += " · the de-icing costs " + money(float64(st.DeIceCost))
			}
		}
		if !fate.Cancelled {
			st.Fix = fate.Fix
		}
		st.NightHold, st.NightAt, st.Divert = fate.Curfew, fate.CurfewAt, fate.Divert
		if !fate.Cancelled {
			st.SlotMin, st.Program, st.Regulation = fate.ATFM, fate.Program, fate.Regulation
			if fate.Program != "" {
				st.EDCT = hhmm(fate.CTOT)
			}
			if fate.CTA > 0 {
				st.CTA = hhmm(fate.CTA)
			}
			st.RouteMin, st.RouteFor = fate.Route, fate.RouteName
		}
		if fate.Divert != "" {
			// The passengers on board are read only for a flight that
			// lands at another airport: the board has thousands of flights.
			st.Diversion = w.s.diversionOf(f, fate, w.onBoard(f), pos)
		}
		if !fate.Cancelled {
			// The dispatch release: the desk's own for a flight that has
			// left, and what the desk would give now for another.
			if r := w.s.releaseOf(f, status == "departed" || status == "landed"); r != nil {
				rv := w.s.releaseView(f, fate, r)
				st.Release, st.Alternate, st.AlternateRequired = rv.Text, rv.Alternate, rv.AlternateRequired
				st.FuelKg, st.TakeOffKg, st.MaxTakeOffKg = rv.BlockKg, rv.TakeOffKg, rv.MaxTakeOffKg
				st.LeftKg, st.AirHold = rv.CargoLeftKg+rv.BagsLeftKg, fate.AirHold
			}
		}
		if w.s.Workforce != nil && fate.Duty > 0 {
			// The duty has the name of the aircraft of its first leg, which
			// is another aircraft when the crew has changed.
			if names := w.s.Workforce.CrewOf(code, fate.DutyOn(f.Tail), fate.Duty); len(names) > 0 {
				st.Crew += " · " + strings.Join(names[:min(2, len(names))], ", ")
				if len(names) > 2 {
					st.Crew += fmt.Sprintf(" and %d cabin", len(names)-2)
				}
			}
		}
		st.Days = f.Days
		if fate.Off {
			st.Off = fate.Reason
		} else if fate.Cancelled {
			st.Cancelled = fate.Reason
		} else if re := w.s.reinstatedOf(f); re != nil {
			st.Reinstated = fmt.Sprintf("cancelled and put back at %s: %d passengers stayed on it, %d were moved and stay on their new flights", hhmm(re.at), re.staying, re.moved)
		}
		if t != nil {
			st.Boarded = t.Boarded(f, w.s.dateOf(carrier))
			st.Slot, st.Retimed, st.Substituted, st.Rushed = t.DayNotes(f, w.s.dateOf(carrier))
			st.CabinMoves = t.MovedNote(f)
		}
		out = append(out, st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].STD < out[j].STD })
	return out
}

// Score implements airline.World: the carrier's day so far, fresh.
func (w seatWorld) Score(carrier string) airline.Scorecard { return w.score(carrier) }

func (w seatWorld) score(carrier string) airline.Scorecard {
	pos := w.at(carrier)
	return w.scoreAt(carrier, pos)
}

// dayEnd is a position past the end of any day's flying: the minute at
// which every flight of a day that was not cancelled has left and landed,
// also one that left late or lands after midnight. A day is closed into
// the book at this position, and not at the clock's, because the clock
// has already begun the next day when the close runs.
const dayEnd = 2 * dayMinutes

// scoreAt is a carrier's day as it stands at a position of the clock, in
// minutes from the day's start.
func (w seatWorld) scoreAt(carrier string, pos float64) airline.Scorecard {
	code := strings.ToUpper(carrier)
	sc := airline.Scorecard{Carrier: code, Costs: map[string]int64{}}
	t := w.s.Tenants[code]
	var roster bool
	if w.s.Workforce != nil {
		if wc, ok := w.s.Workforce.Costs(code, pos); ok {
			roster = true
			sc.Costs["crew"] = wc.Pay + wc.PerDiem + wc.Hotels
			sc.Costs["crew premiums"] = wc.Premium
			sc.Costs["reserves"] = wc.Reserves
			sc.Costs["labour"] = wc.Grievances
		}
	}
	// seatMiles is the day as scheduled: the staff and the overheads that
	// the world does not model are charged by it (overheads.go). The
	// flights that another carrier flies for this one are not in it.
	var seatMiles float64
	// bought is what the carriers that fly for this one have spent on its
	// flights, which it pays them with a margin (regional.go).
	var bought int64
	if w.s.Workforce != nil {
		if pc, ok := w.s.Workforce.Purchased(code, pos); ok {
			bought += pc.Total
		}
	}
	// sold is the fares of all the day's flights. A flight's fares are
	// revenue when it leaves, as an airline counts them: United's annual
	// report says that passenger revenue is recognised when the
	// transportation is provided. Until 24 December 2026 the scorecard had
	// every fare of the day from 00:00, and early in the day nearly all of
	// it read as profit.
	var sold int64
	for _, f := range w.s.flying(code) {
		fate := w.s.fateOf(f)
		sc.Flights++
		booked, seats := w.booked(f)
		// regional says another carrier flies the flight for this one.
		regional := f.Operator != ""
		if !regional {
			seatMiles += float64(seats) * float64(f.KM) * milesPerKM
		}
		fare := w.s.legRevenue(f)
		sold += fare
		status := w.flightStatus(f, fate, pos)
		if fate.ATFM > 0 {
			sc.Slots++
		}
		if fate.Reserve && (status == "departed" || status == "landed") {
			sc.Reserves++
			if !roster {
				sc.Costs["reserves"] += costPerReserveCall
			}
		}
		switch status {
		case "cancelled":
			// The fares of a cancelled flight are counted when it is
			// cancelled: its passengers are then moved or paid back, and
			// the refunds and the seats on other carriers are below.
			sc.Revenue += fare
			sc.Cancelled++
			// The passengers that the flight had when it was cancelled, and
			// the fares by what became of them, where the carrier has the
			// list (reaccom.go).
			had, home, refunds, others, list := w.s.cancelledFlight(f, booked)
			sc.Costs["passenger rights"] += w.s.owedCancelled(f, fate, had, home, list)
			if had > 0 {
				sc.Costs["refunds"] += refunds
				sc.Costs[costOtherCarriers] += others
			}
			if roster {
				// The agents at the airport rebook the passengers who come
				// to the counter. A passenger who was told before leaving
				// for the airport does not come (host/notices.go).
				sc.Costs["ground staff"] += w.s.Workforce.GroundCost(code, seats, 0, true, had-home)
			}
		case "departed", "landed":
			sc.Revenue += fare
			sc.Flown++
			// The passengers a flight carried are those its door counted.
			// Some who booked did not come, and a cabin the carrier
			// overbooked had more bookings than seats.
			if t != nil {
				if n, ok := t.Carried(f, w.s.dateOf(carrier)); ok {
					booked = n
				}
			}
			booked = min(booked, seats)
			sc.Passengers += booked
			sc.Seats += seats
			block := f.BlockMin
			if block <= 0 {
				block = f.ArrMin - f.DepMin
			}
			if w.s.econ != nil {
				fc := w.s.econ.flightCost(f, booked)
				// The fuel of the flight's dispatch release, in place of the
				// fuel of its distance (dispatch.go).
				fc.Fuel = w.s.fuelCost(f, fate, fc.Fuel)
				sc.Costs["fuel"] += fc.Fuel
				sc.Costs["airports"] += fc.Airports
				sc.Costs["navigation"] += fc.Navigation
				sc.Costs["ground handling"] += fc.Handling
				if regional {
					// The operator's aircraft and crew are in the fee.
					bought += fc.Maintenance + fc.Reserves
					if !roster {
						bought += int64(block) * costPerBlockMinCrew
					}
				} else {
					sc.Costs["maintenance"] += fc.Maintenance + fc.Reserves
					if !roster {
						sc.Costs["crew"] += int64(block) * costPerBlockMinCrew
					}
				}
			} else {
				perMin := costPerBlockMinBase + costPerBlockMinSeat*int64(seats)
				if !roster {
					perMin += costPerBlockMinCrew
				}
				if regional {
					bought += int64(block) * perMin
				} else {
					sc.Costs["block hours"] += int64(block) * perMin
				}
			}
			// A flight that is at its gate at another airport: its
			// passengers are carried on, and the law owes them by the time
			// at which they reach their own airport (divert.go).
			var div *airline.Diversion
			if status == "landed" {
				div = w.s.diversionOf(f, fate, booked, pos)
			}
			if div != nil {
				sc.Costs[costDiversions] += div.Cost
				sc.Costs["passenger rights"] += div.Owed
			}
			// Each de-icing of the flight is charged when the flight has left
			// its gate: an aircraft keeps its gate until its de-icing is done.
			sc.Costs[costDeIcing] += deIceCost(f, fate)
			if fate.DepDelay <= 15 {
				sc.OnTime++
			} else {
				sc.DelayMin += fate.DepDelay
				sc.Costs["delays"] += int64(fate.DepDelay-15) * costPerDelayMin
				if roster {
					sc.Costs["ground staff"] += w.s.Workforce.GroundCost(code, seats, fate.DepDelay, false, booked)
				}
				if fate.ArrDelay >= 120 && div == nil {
					// The law owes a passenger 1 time. This sum keeps the
					// passengers whom the flight brought to the airport of
					// their booking, or to a flight that they made. A
					// passenger who missed a flight here is in the sum of
					// the missed connections below (owedHere).
					owed := w.s.owed(f, fate, false)
					sc.Costs["passenger rights"] += int64(w.s.owedHere(f, booked))*(owed.Compensation+owed.Care) + w.s.madeCost(f, booked)
				}
			}
		default:
			sc.Remaining++
		}
		if re := w.s.reinstatedOf(f); re != nil && status != "cancelled" {
			// The flight was cancelled and put back. Its fares are revenue
			// when it leaves, as any flight's are, and nobody has a fare
			// back. The passengers whom the cancellation moved stay on
			// their new flights: the carrier pays the other carriers that
			// fly them, and the law owes them for the cancellation.
			sc.Costs[costOtherCarriers] += re.others
			sc.Costs["passenger rights"] += re.owed
			// A passenger who was moved and asked for the money back has
			// it, whether the flight flies again or not.
			sc.Costs["refunds"] += re.refunded
		}
		// A passenger of a long delay who asked for the money back has it,
		// and a seat that another carrier then gives is paid for
		// (delays.go).
		late, flown := w.s.delayedFlight(f)
		sc.Costs["refunds"] += late
		sc.Costs[costOtherCarriers] += flown
	}
	// earned is the share of the day's fares that is revenue now. What the
	// selling cost, and what the partners' coupons and the joint ventures
	// brought, are counted in the same share: United capitalises the cost
	// of selling a ticket and counts it as distribution expense at the
	// time of travel.
	sc.Unflown = sold - sc.Revenue
	earned := 1.0
	if sold > 0 {
		earned = float64(sc.Revenue) / float64(sold)
	}
	part := func(cents int64) int64 { return int64(math.Round(float64(cents) * earned)) }
	if t != nil {
		missed := t.Missed()
		for _, m := range missed {
			sc.Misconnected += m.Pax
		}
		// Each passenger who missed a connection, by the delay at the
		// final destination of the booking. The sums of the late flights
		// above do not have these passengers.
		sc.Costs["passenger rights"] += w.s.misconnectCost(missed)
		// What the passengers who flew bought beside the seat.
		sold, _ := t.Extras()
		// The cabins in front: the passengers who flew in another cabin
		// for want of a seat, with what the carrier owes those whom it
		// moved down, the seats in front that it sold, and those that it
		// gave to members.
		sc.Cabins = w.cabinMoves(code)
		if owed := w.s.downgradeCost(t.CabinMoves()); owed > 0 {
			sc.Costs[costDowngrades] += owed
		}
		if len(sold) > 0 {
			sc.Extras = sold
			for _, cents := range sold {
				sc.Ancillary += cents
			}
			sc.Revenue = extras.For(code).Revenue(sc.Revenue, sc.Ancillary)
		}
		// The passengers who did not come, and what the carrier did with
		// their bookings (host/noshow.go). A fare that has a refund is
		// paid back when the flight leaves without its passenger.
		ns := t.NoShows()
		sc.NoShows = airline.NoShows{Policy: t.NoShowPolicy(), Passengers: ns.Passengers, Bookings: ns.Bookings, Cancelled: ns.Cancelled,
			Seats: ns.Seats, Told: ns.Told, Kept: ns.Kept, Refunded: ns.Refunded, Elsewhere: ns.Elsewhere}
		sc.Costs["refunds"] += ns.Refunded
		denied := t.Denied()
		for _, d := range denied {
			sc.Denied++
			if d.Voluntary {
				sc.Volunteers++
			}
		}
		sc.Costs["denied boarding"] += w.s.deniedCost(denied)
		tr := t.Tracing()
		sc.Bags.Mishandled = tr.AHL
		sc.Costs["bags"] += int64(tr.AHL) * costPerMishandledBag
	}
	// A ferry that has left: the fuel, the maintenance, the airports and
	// the airspace of a flight with nobody on it.
	if w.s.planned() {
		for _, fe := range w.s.dayPlan(code).Ferries(code) {
			if fe.Failed == "" && fe.Out > 0 && float64(fe.Out) <= pos {
				sc.Costs["ferry flights"] += w.s.ferryCost(code, fe.Aircraft, fe.From, fe.To, fe.In-fe.Out)
			}
		}
	}
	// The work on the defects that the stations have closed: the labour,
	// the parts, and the sending of a part to a station (defects.go).
	if own, flown := w.s.defectCost(code, pos); own+flown > 0 {
		sc.Costs["maintenance"] += own
		bought += flown
	}
	// What the selling cost: the distribution systems' booking fees, the
	// commissions and overrides paid to sellers, and the carrier's own
	// cost of a sale under one line; the cost of taking the money under
	// another. What the carrier kept on coupons its partners flew is
	// revenue no leg of its own carries.
	acct := w.s.accountOf(code)
	sc.Costs["distribution"] += part(acct.System + acct.Commission + acct.Own)
	sc.Costs["card fees"] += part(acct.Payment)
	sc.Revenue += part(acct.Kept)
	sc.Sales = airline.Sales{Tickets: acct.Tickets, Channels: acct.Channels, Kept: acct.Kept, Paid: acct.Paid, Taxes: acct.Taxes}
	for b, v := range acct.Brands {
		if sc.Sales.Brands == nil {
			sc.Sales.Brands = map[string]airline.BrandSales{}
		}
		sc.Sales.Brands[b] = airline.BrandSales{Passengers: v.Passengers, Fares: v.Fares}
	}
	if l := w.s.revLoyalty(code); l != nil {
		// The miles that the members earned are deferred revenue: the
		// world has no balance for a programme, so the day pays for them.
		// The miles that were spent are revenue of the legs that the
		// awards fly, in the ledger.
		today := l.Today
		sc.Sales.Loyalty = &today
		sc.Costs[costMiles] += part(today.Deferred)
		// Of what the partners paid for miles, the part that is revenue
		// at once. The other part is a liability and no revenue of the
		// day.
		sc.Revenue += part(today.PartnerRevenue)
	}
	if g := w.s.revGroups(code); g != nil {
		t := g.Today
		sc.Sales.Groups = &airline.GroupSales{Asked: t.Asked, Accepted: t.Accepted, Countered: t.Countered, Refused: t.Refused, Declined: t.Declined,
			Groups: t.Groups, Seats: t.Seats, Early: t.Early, Late: t.Late, TooLate: t.TooLate, Passengers: t.Passengers, Fares: t.Fares}
	}
	// A joint venture shares what its routes earn: what the carrier
	// received from the pool, or paid into it, is revenue too.
	if pool, _ := w.s.pooled(); pool[code] != 0 {
		sc.Revenue += part(pool[code])
		sc.Sales.Pooled = pool[code]
	}
	// A carrier that flies passengers whom another carrier moved to it
	// bills that carrier, and the bill is its revenue (carried.go).
	if got := w.s.carried()[code]; got != 0 {
		sc.Revenue += got
		sc.Sales.Carried = got
	}
	if e := w.s.econ; e != nil {
		// The fleet costs what it costs whether it flies or not: the share
		// of a day's rent and ownership that has passed, and what the fuel
		// hedges paid or cost over the same hours.
		share := math.Min(1, math.Max(0, (pos-float64(w.s.dayBegins(code)))/dayMinutes))
		rent, own := e.fixedCosts(code, share)
		sc.Costs["aircraft rent"] += rent
		sc.Costs["aircraft ownership"] += own
		bought += e.regionalAircraft(code, share)
		sc.Costs["staff and overheads"] += w.s.overheadFor(code, seatMiles, share)
		// The share of the cost table is a fact of the carrier and not of
		// its day, so the scorecard has it from the first day. It was read
		// from the basis of the carrier's rate, which is set when the
		// first books are in: the first day of a world by the UTC clock
		// closed with no share, and the same carrier in a world that is
		// moved by 9 hours closed with it.
		sc.CostShare, sc.CostShareFrom = shareOf(code, w.s.regionOf(code), equipment.ModelOf(code))
		sc.Costs["fuel hedges"] -= e.hedgeResult(code, share)
		sc.Costs["fuel hedges"] += e.premiumsToday(code)
	}
	sc.Costs[regionalLine] += capacityFee(bought)
	for k, v := range sc.Costs {
		if v == 0 {
			delete(sc.Costs, k)
			continue
		}
		sc.Cost += v
	}
	if seat, ok := w.s.Airline.Seat(code); ok {
		sc.Decisions, sc.Defaulted = seat.Answered, seat.Defaulted
	}
	sc.Rank()
	return sc
}

// owed is what each passenger of a disrupted flight is owed under the
// law covering it, as the scorecard counts it: a cancelled passenger
// rebooked onto a later flight the same day, about three hours late.
func (s *Sim) owed(f world.Flight, fate dayplan.Flight, cancelled bool) rights.Owed {
	return rights.For(s.disrupted(f, fate, cancelled))
}

// disrupted is a passenger's disruption on a flight, as owed counts it.
func (s *Sim) disrupted(f world.Flight, fate dayplan.Flight, cancelled bool) rights.Disruption {
	from, to := s.airports[f.From], s.airports[f.To]
	reg := rights.Of(from.Country, to.Country, s.carriers[f.Carrier].Country)
	intra := rights.Intra(reg, from.Country, to.Country)
	d := rights.Disruption{Regime: reg, KM: f.KM, Intra: intra, Domestic: intra, Cause: s.causeOf(f, fate, reg), Cancelled: cancelled,
		ArrDelay: fate.ArrDelay, DepDelay: fate.DepDelay, Overnight: f.DepMin+fate.DepDelay >= s.dayEnds(f.Carrier)}
	if cancelled {
		d.Rerouted, d.ArrDelay, d.DepDelay = true, 180, 180
	}
	return d
}

// owedCancelled is what the passengers of a cancelled flight are owed: had
// passengers, of whom home were told before they left home and wait
// there. Those are owed the compensation and no care (rights.AtHome).
//
// list is the bookings of the carrier's own book with what became of each,
// where the carrier has them. A party of the list is owed by its own
// flights (rights.For): a party that is left was offered no re-routing,
// and a party that was moved has the minutes by which its new flights land
// late and leave early (host.Moved). Regulation 261 gives no compensation
// to a passenger whose new flights leave no more than 1 hour early and
// land less than 2 hours late, and half to one who lands no more than 2, 3
// or 4 hours late.
//
// The passengers that the list does not have are taken to land 3 hours
// late, which is the world's number: those of a booking that a distribution
// system holds, those that no pass has reached, and each passenger of a
// carrier with no list.
func (s *Sim) owedCancelled(f world.Flight, fate dayplan.Flight, had, home int, list []host.Moved) int64 {
	d := s.disrupted(f, fate, true)
	var cents int64
	for _, m := range list {
		dm := d
		dm.AtHome = m.Home
		if m.Left != "" {
			dm.Rerouted = false
		} else {
			dm.ArrDelay, dm.EarlyBy = max(m.Late, 0), m.Early
		}
		owed := rights.For(dm)
		cents += int64(m.Seats) * (owed.Compensation + owed.Care)
		had -= m.Seats
		if m.Home {
			home -= m.Seats
		}
	}
	had, home = max(had, 0), max(home, 0)
	home = min(home, had)
	owed := rights.For(d)
	d.AtHome = true
	atHome := rights.For(d)
	return cents + int64(had-home)*(owed.Compensation+owed.Care) + int64(home)*(atHome.Compensation+atHome.Care)
}

// missedOff is the passengers who missed a connection off a flight of the
// day because the flight was late, as the counters of the carrier's
// departures count them. The arrival that a passenger connects off is a
// flight of the same carrier.
func (s *Sim) missedOff(f world.Flight) int {
	t := s.Tenants[f.Carrier]
	if t == nil {
		return 0
	}
	n := 0
	for _, m := range t.Missed() {
		if m.Inbound.Number == f.Number && m.Inbound.From == f.From {
			n += m.Pax
		}
	}
	return n
}

// madeOff is the passengers who made a connection off a flight of the
// day, as the counters of the carrier's departures count them.
func (s *Sim) madeOff(f world.Flight) []host.Missed {
	t := s.Tenants[f.Carrier]
	if t == nil {
		return nil
	}
	var out []host.Missed
	for _, m := range t.Made() {
		if m.Inbound.Number == f.Number && m.Inbound.From == f.From {
			out = append(out, m)
		}
	}
	return out
}

// owedMade is what the law owes a passenger who made a connection off a
// flight that came late, for that flight. The passenger is at the final
// destination of the booking with the next flight, and the compensation
// is by the delay there: the sum of the next flight has the passenger for
// it. The flight that came late owes the care of its own delay, and no
// compensation (docs/laws.md, C4). A flight that is not late enough for a
// sum of its own owes nothing. The sum of a late flight and the desk that
// holds a departure both ask this.
func (s *Sim) owedMade(m host.Missed) rights.Owed {
	in := m.Inbound
	fate := s.fateOf(in)
	if fate.Cancelled {
		return rights.Owed{}
	}
	if _, _, there, _, ok := s.carriedOn(in, fate); ok {
		// The flight landed at another airport: the care is by the time
		// at which its passengers are at their own airport.
		late := there - in.ArrMin
		from, to := s.airports[in.From], s.airports[in.To]
		reg := rights.Of(from.Country, to.Country, s.carriers[in.Carrier].Country)
		intra := rights.Intra(reg, from.Country, to.Country)
		o := rights.For(rights.Disruption{Regime: reg, KM: in.KM, Intra: intra, Domestic: intra, Cause: s.causeOf(in, fate, reg), ArrDelay: late, DepDelay: late})
		return rights.Owed{Care: o.Care}
	}
	if fate.DepDelay <= 15 || fate.ArrDelay < 120 {
		return rights.Owed{}
	}
	return rights.Owed{Care: s.owed(in, fate, false).Care}
}

// madeCost is what a flight that came late owes the passengers who made
// a connection off it, in cents: no more of them than the flight carried
// less those who missed.
func (s *Sim) madeCost(f world.Flight, carried int) int64 {
	room := max(carried-s.missedOff(f), 0)
	var cents int64
	for _, m := range s.madeOff(f) {
		n := min(m.Pax, room)
		room -= n
		o := s.owedMade(m)
		cents += int64(n) * (o.Compensation + o.Care)
	}
	return cents
}

// owedHere is the passengers of a flight whom the law owes in full by the
// time at which the flight brings them to its airport: the passengers
// that the flight carried, less those who missed a connection off it and
// those who made one (madeCost has those).
//
// The law owes a passenger 1 time (docs/laws.md, C4). A passenger with 1
// booking of 2 flights is owed by the delay at the final destination of
// the booking, which is the destination of the last flight (Regulation
// 261, Article 2(h), and Folkerts, C-11/11, paragraph 35). Canada's
// agency counts the compensation by the arrival at the final
// destination, and 14 CFR 260.2 counts a delay by the arrival at the
// destination airport of the itinerary. The passengers who missed a
// connection are in misconnectCost, by that delay. A flight that lands
// late has the other passengers: those whose booking ends at its
// airport, and those who made their next flight.
//
// The counter of a departure draws the passengers who connect off an
// arrival. When it draws more than the arrival carried, the arrival has
// no passenger left in its own sum.
func (s *Sim) owedHere(f world.Flight, carried int) int {
	made := 0
	for _, m := range s.madeOff(f) {
		made += m.Pax
	}
	return max(carried-s.missedOff(f)-made, 0)
}

// misconnectCost is what a carrier owes the passengers who missed a
// connection, in cents. The passengers are not in the sum of the flight
// that brought them late (owedHere).
func (s *Sim) misconnectCost(missed []host.Missed) int64 {
	var cents int64
	c := s.causer()
	for _, m := range missed {
		if m.NoFlight {
			// The flight before was cancelled. The party is on the list
			// of that flight, and the sum of the cancelled flight has what
			// it is owed (owedCancelled): 1 passenger is in 1 sum.
			continue
		}
		owed := s.owedMisconnectBy(c, m)
		cents += int64(m.Pax) * (owed.Compensation + owed.Care)
	}
	return cents
}

// cabinMoves is the passengers of a carrier's flights that have left
// who sit in another cabin than the one booked first.
func (w seatWorld) cabinMoves(code string) airline.CabinMoves {
	var out airline.CabinMoves
	t := w.s.Tenants[code]
	if t == nil {
		return out
	}
	for _, m := range t.CabinMoves() {
		if m.Down() {
			out.MovedDown++
		} else {
			out.MovedUp++
		}
	}
	sold, units := t.Extras()
	out.UpgradesSold, out.UpgradeCents = units[extras.Upgrade], sold[extras.Upgrade]
	for _, n := range t.Upgrades() {
		out.UpgradesGiven += n
	}
	return out
}

// costDowngrades is the cost line of what a carrier gives back to the
// passengers whom it seated in a lower cabin than the one booked.
const costDowngrades = "downgrades"

// downgradeCost is what a carrier owes the passengers whom it seated in
// a lower cabin, in cents.
func (s *Sim) downgradeCost(moves []host.CabinMove) int64 {
	var cents int64
	for _, m := range moves {
		cents += s.owedDowngrade(m)
	}
	return cents
}

// owedDowngrade is what a carrier owes one passenger whom it seated in a
// lower cabin than the one booked (rights.Downgrade). The fare is that
// of the booked class in the leg's market, and the fare of the lower
// cabin is its lowest fare there. A passenger who was moved up is owed
// nothing.
func (s *Sim) owedDowngrade(m host.CabinMove) int64 {
	if !m.Down() || s.tariff == nil {
		return 0
	}
	f := m.Flight
	var paid, lower int64
	for _, x := range s.tariff.Filed(f.Carrier, f.From, f.To) {
		if len(x.Rule.Sale.Accounts) > 0 {
			continue
		}
		if x.Class == m.Class && x.OneWay.Amount > paid {
			paid = x.OneWay.Amount
		}
		if cabins.Of(x.Class) == m.To && x.OneWay.Amount > 0 && (lower == 0 || x.OneWay.Amount < lower) {
			lower = x.OneWay.Amount
		}
	}
	from, to := s.airports[f.From], s.airports[f.To]
	reg := rights.Of(from.Country, to.Country, s.carriers[f.Carrier].Country)
	return rights.Downgrade(reg, f.KM, rights.Intra(reg, from.Country, to.Country), paid, lower)
}

// deniedCost is what a carrier pays the passengers it denied boarding,
// in cents.
func (s *Sim) deniedCost(denied []host.Denied) int64 {
	var cents int64
	for _, d := range denied {
		cents += s.owedDenied(d)
	}
	return cents
}

// owedDenied is what a carrier pays one passenger denied boarding. A
// volunteer has the carrier's offer. A passenger turned away has what
// the law covering the flight gives, by the fare of the class booked and
// by the wait for the carrier's next flight over the same pair, later
// that day or the next morning.
//
// The fare is that of one direction: 14 CFR 250.5 counts by the fare to
// the passenger's destination or first stopover. A class sold only as a
// round trip has a fare for each half, and that half is the fare. Looked
// up among the one-way fares alone, such a class gave $0: its volunteers
// were offered nothing, and a passenger turned away had a meal.
func (s *Sim) owedDenied(d host.Denied) int64 {
	f := d.Flight
	var fare int64
	if s.tariff != nil {
		for _, x := range s.tariff.Filed(f.Carrier, f.From, f.To) {
			if x.Class == d.Class && len(x.Rule.Sale.Accounts) == 0 && x.OneWay.Amount > fare {
				fare = x.OneWay.Amount
			}
		}
	}
	if d.Voluntary {
		return rights.Offer(fare)
	}
	wait, overnight := s.nextFlight(f)
	from, to := s.airports[f.From], s.airports[f.To]
	reg := rights.Of(from.Country, to.Country, s.carriers[f.Carrier].Country)
	owed := rights.DeniedBoarding(rights.Bumped{Regime: reg, KM: f.KM, Intra: rights.Intra(reg, from.Country, to.Country),
		Outbound: reg != rights.US || from.Country == "United States", Fare: fare, Wait: wait, Overnight: overnight,
		Smaller: d.Cause == dcs.OversaleEquipment})
	return owed.Compensation + owed.Care
}

// nextFlight is the wait for the carrier's next flight over the same
// pair after f, in minutes, and whether it is the next morning's.
//
// The flight is a flight of its day: a later flight of today, or the
// first flight of the first day after today that has one. A flight that
// the schedule does not have on a day is not the next flight.
func (s *Sim) nextFlight(f world.Flight) (wait int, overnight bool) {
	for _, g := range s.flying(f.Carrier) {
		if g.From == f.From && g.To == f.To && g.DepMin > f.DepMin && (wait == 0 || g.DepMin-f.DepMin < wait) {
			wait = g.DepMin - f.DepMin
		}
	}
	if wait > 0 {
		return wait, false
	}
	// No later flight today: the first one of the next day that has a
	// flight over the pair. The flight itself flies again in a week at
	// most.
	for days := 1; days <= 7; days++ {
		first := -1
		for _, g := range s.flyingOn(f.Carrier, s.dateOf(f.Carrier).AddDate(0, 0, days)) {
			if g.From == f.From && g.To == f.To && (first < 0 || g.DepMin < first) {
				first = g.DepMin
			}
		}
		if first >= 0 {
			return days*dayMinutes - f.DepMin + first, true
		}
	}
	return dayMinutes, true
}

// owedMisconnect is what the law owes a passenger who missed a
// connection because the inbound flight was late. The journey began
// where the inbound flight did and ends where the missed flight goes.
// The passenger arrives there on the carrier's next flight over the
// same pair, later that day or the next morning, and that wait is the
// delay the law counts: under Regulation 261 the delay at the final
// destination of one booking (Folkerts, C-11/11).
//
// The cause is the cause of the inbound flight's delay, when the delay
// is the cause: it left the passenger less than the minimum connecting
// time. A passenger who had that time and missed the flight is owed for
// no disruption of a flight (rights.NoDisruption): the inbound flight was
// on time, or was late by no more than the room of the connection.
func (s *Sim) owedMisconnect(m host.Missed) rights.Owed {
	return s.owedMisconnectBy(s.causer(), m)
}

// owedMisconnectBy is owedMisconnect with a causer that the caller keeps
// for the passengers of 1 sum.
func (s *Sim) owedMisconnectBy(c *causer, m host.Missed) rights.Owed {
	f, in := m.Flight, m.Inbound
	wait, overnight := s.nextFlight(f)
	from, to := s.airports[in.From], s.airports[f.To]
	reg := rights.Of(from.Country, to.Country, s.carriers[f.Carrier].Country)
	intra := rights.Intra(reg, from.Country, to.Country)
	km := in.KM + f.KM
	if s.tariff != nil {
		if d := s.tariff.Distance(in.From, f.To); d > 0 {
			km = d
		}
	}
	cause := c.of(in, reg)
	if m.HadTheTime() {
		cause = rights.NoDisruption
	}
	return rights.For(rights.Disruption{Regime: reg, KM: km, Intra: intra, Domestic: intra, Cause: cause,
		ArrDelay: wait, DepDelay: wait, Overnight: overnight})
}

// ownCause is why a flight was disrupted by what happened to the flight
// itself: its cancellation, its slot, its crew. A flight that is late
// because its aircraft or its crew came late has the cause of the leg that
// brought them (causeOf, cause.go).
func ownCause(fate dayplan.Flight) rights.Cause {
	switch {
	case fate.Cancelled && strings.HasPrefix(fate.Reason, "crew"):
		return rights.Crew
	case fate.Cancelled && (fate.Code == "B" || strings.HasPrefix(fate.Reason, "noc")):
		return rights.Weather
	case fate.Cancelled && fate.Code == "C":
		return rights.ATC
	case fate.Cancelled:
		return rights.Carrier
	case fate.ATFM > 0 && fate.ATFM >= fate.Own:
		if fate.Cause != nil && strings.HasPrefix(fate.Cause.String(), "W") {
			return rights.Weather
		}
		return rights.ATC
	case fate.Reserve:
		return rights.Crew
	}
	return rights.Carrier
}

// findFlight is the carrier's departure by number and boarding point.
func (w seatWorld) findFlight(code, flight, board string) (world.Flight, bool) {
	flight = normaliseFlightNumber(flight)
	for _, f := range w.s.timetable(code) {
		if normaliseFlightNumber(f.Carrier+f.Number) == flight && (board == "" || f.From == strings.ToUpper(board)) {
			return f, true
		}
	}
	return world.Flight{}, false
}

// flightToday finds the flight of today that a lever names. A lever acts
// on the day. A flight that the schedule has and that is off today is
// refused, with its days: it is not flown, and nothing holds its seats,
// swaps or ferries its aircraft, moves its passengers or delays it.
func (w seatWorld) flightToday(code, flight, board string) (world.Flight, error) {
	f, ok := w.findFlight(code, flight, board)
	if !ok {
		return f, fmt.Errorf("no departure %s from %s today", flight, board)
	}
	if !w.s.fliesOn(f, w.s.dateOf(code)) {
		return f, fmt.Errorf("%s from %s is %s%s: its days are %s (1 is Monday, 7 is Sunday)", flight, board, dayplan.ReasonOff, w.s.calendarDayOf(code).Weekday(), f.Days)
	}
	return f, nil
}

func normaliseFlightNumber(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if len(s) < 3 {
		return s
	}
	return s[:2] + strings.TrimLeft(s[2:], "0")
}

// maxStandby is the most standby crews that 1 lever brings in at a crew
// base.
const maxStandby = 10

// Act implements airline.World: a lever pulled by the seat.
func (w seatWorld) Act(ctx context.Context, carrier string, a airline.Action) (string, error) {
	s := w.s
	code := strings.ToUpper(carrier)
	t, ok := s.Tenants[code]
	if !ok {
		return "", fmt.Errorf("this machine does not run %s", code)
	}
	day := s.dateOf(carrier)
	switch a.Kind {
	case "standby":
		if s.Workforce == nil || s.Workforce.Roster(code) == nil {
			return "", fmt.Errorf("this world keeps no rosters")
		}
		// Until 31 December 2026 a count of 0 or under was taken as 1 and
		// a count over 10 as 10, and the answer said "done".
		if a.Count < 1 || a.Count > maxStandby {
			return "", fmt.Errorf("standby brings in 1 to %d crews at a time: %d is not in that range", maxStandby, a.Count)
		}
		n := a.Count
		base := strings.ToUpper(a.Board)
		if base == "" {
			base = s.carriers[code].Hub
		}
		// The members who come in are on a day off, and a base has only so
		// many: the crew member's machine refuses a call when none is left
		// (workforce.Standby).
		got, err := s.Workforce.Standby(code, base, n)
		if err != nil {
			return "", err
		}
		pos := w.at(code)
		s.restaffPending(code, pos)
		res := fmt.Sprintf("%d standby crews at %s for the rest of the day", got, base)
		if got < n {
			res += fmt.Sprintf(": %d were asked for, and no more members of %s are on a day off", n, base)
		}
		airline.Made(ctx, laws.Made{Class: laws.ClassCrew, Subject: fmt.Sprintf("%d crews of %s at %s on a day off", got, code, base), Was: laws.CrewRest, On: laws.CrewStandby, Is: laws.CrewReserve,
			What: fmt.Sprintf("%d captains, %d first officers and %d flight attendants are on call for the rest of the day", got, got, 2*got)})
		return res, nil
	case "respond":
		if s.Workforce == nil {
			return "", fmt.Errorf("this world keeps no agreements")
		}
		return s.Workforce.Respond(code, workforce.Unit(strings.ToLower(a.Unit)), strings.ToLower(a.Choice))
	case "noc":
		pol, ok := noc.PolicyByName(strings.ToLower(a.Policy))
		if !ok {
			return "", fmt.Errorf("no such policy %q: absorb, thin 15%%, thin 30%%, standby crews", a.Policy)
		}
		md, err := s.nocModel(code)
		if err != nil {
			return "", err
		}
		pos := w.at(code)
		return s.applyPolicy(ctx, code, md, s.forecast(code, pos, md), pol), nil
	}
	if result, done, err := w.actRevenue(ctx, code, a); done {
		return result, err
	}
	if result, done, err := w.actRecovery(ctx, code, a); done {
		return result, err
	}
	if result, done, err := w.actSolve(ctx, code, a); done {
		return result, err
	}
	if result, done, err := w.actDefects(code, a); done {
		return result, err
	}
	if result, done, err := w.actPassengers(ctx, code, a); done {
		return result, err
	}
	if result, done, err := w.actFlow(ctx, code, a); done {
		return result, err
	}
	if result, done, err := w.actAirports(code, a); done {
		return result, err
	}
	if a.Kind == "channel" {
		return s.setChannel(code, a.Choice, a.Unit, a.Count)
	}
	if a.Kind == "extrafuel" || a.Kind == "tanker" {
		return s.actDispatch(code, a)
	}
	if a.Kind == "grow" {
		return s.order(code, a.From, a.To, a.Policy, a.Count, a.Days)
	}
	if a.Kind == "hedge" {
		return s.hedge(code, fuel.Kind(strings.ToLower(a.Policy)), a.Count, a.Minutes)
	}
	if a.Kind == "fuelfares" {
		return s.actFuelFares(code, a)
	}
	if a.Kind == "fares" {
		return w.actFares(code, a)
	}
	f, err := w.flightToday(code, a.Flight, a.Board)
	if err != nil {
		return "", err
	}
	fate := s.fateOf(f)
	pos := w.at(code)
	switch a.Kind {
	case "cancel":
		// The machine of the flight is asked first. A flight that the world
		// has heard is cancelled is refused. A flight that the plan expects
		// to cancel is uncovered: it is still there to be cancelled, and
		// the world hears now. Until 31 December 2026 the lever read the
		// plan, and answered "already cancelled" for such a flight.
		was, err := s.askFlight(f, laws.FlightCancel)
		if err != nil {
			return "", err
		}
		reason, code := a.Reason, "A"
		if reason == "" {
			reason = "cancelled by operations"
			if was == laws.FlightUncovered && fate.Reason != "" {
				reason, code = fate.Reason, fate.Code
			}
		}
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, reason, code })
		s.announceCancellation(ctx, t, f, day, reason)
		if !s.heard(f) {
			return "", s.refuseFlight(f, laws.FlightCancel, "the day's plan does not hold the cancellation, and nothing was announced")
		}
		airline.Made(ctx, madeFlight(f, was, laws.FlightCancel, reason))
		changed := s.replan(f)
		res := "cancelled: ASM CNL to distribution, the airport told, the flight plan withdrawn"
		if was == laws.FlightUncovered {
			res = fmt.Sprintf("cancelled: the plan expected to cancel it (%s), and the world has now heard. ASM CNL to distribution, the airport told, the flight plan withdrawn", fate.Reason)
		}
		// The aircraft stays where it is, and the legs that it cannot
		// reach have none.
		var stranded []string
		for _, g := range changed {
			if s.fateOf(g).NoAircraft() {
				stranded = append(stranded, flightName(g)+" "+hhmm(g.DepMin))
			}
		}
		if len(stranded) > 0 {
			res += fmt.Sprintf(". %s stays at %s, and %d later legs have no aircraft: %s. Swap or ferry to keep them, or they are cancelled 2 hours before each leaves", s.reg(f), f.From, len(stranded), strings.Join(stranded, ", "))
			s.askStranded(context.WithoutCancel(ctx), changed)
		}
		return res, nil
	case "reinstate":
		was := s.flightState(f, s.minuteOf(f.Carrier))
		res, err := s.reinstate(ctx, t, f, day, a.Minutes)
		if err == nil {
			// The move of the flight: it was cancelled and flies again, or
			// the plan expected to cancel it and has it again.
			s.flightMoved(ctx, f, was, res, laws.FlightReinstate, laws.FlightCover)
		}
		return res, err
	case "retime":
		// The moves that were made are a value of the lever (retime.go):
		// 1 line gives them to the seat when the edge is on main.
		res, _, err := s.retime(ctx, t, f, day, a.Minutes)
		return res, err
	case "substitute":
		if _, err := s.askFlight(f, laws.FlightSubstitute); err != nil {
			return "", err
		}
		typ, err := t.Substitute(ctx, f, day)
		if err != nil {
			return "", err
		}
		if typ == "" {
			// The carrier's systems gave the flight no other aircraft.
			// Until 31 December 2026 the lever answered "substituted: now
			// a" with no type.
			return "", s.refuseFlight(f, laws.FlightSubstitute, s.whyNoSubstitute(t, f, day))
		}
		airline.Made(ctx, madeFlight(f, laws.FlightScheduled, laws.FlightSubstitute, "now a "+typ))
		return "substituted: now a " + typ + "; distribution hears the EQT", nil
	case "class":
		if a.Class == "" {
			return "", fmt.Errorf("a class action needs a class")
		}
		// The lever's word for a closed class is C. The inventory's is the
		// reply a closed class gives, UC: it took a C for a code it did not
		// know and left the class open.
		//
		// Each other word goes to the inventory as it is. The inventory
		// has the rule of a forced status: a reply or a holding code, and
		// a code that confirms opens the class to the capacity of its
		// cabin and not past it (jetway, inventory.SetOverride). A word
		// that is no such code is refused there, and the lever gives that
		// refusal: it has no second rule.
		status := strings.ToUpper(strings.TrimSpace(a.Status))
		if status == "C" || status == "CLOSED" {
			status = "UC"
		}
		// The class is one of the ladder of the flight. A class that is
		// none had an override that no sale read, and the answer "done".
		class, known := strings.ToUpper(strings.TrimSpace(a.Class)), false
		if cabins, ok := t.Inventory.Departure(f.Carrier, f.Number, strings.ToUpper(day.Format("02Jan")), f.From); ok {
			for _, c := range cabins {
				for _, cl := range c.Classes {
					known = known || cl.Class == class
				}
			}
		}
		if !known {
			return "", fmt.Errorf("class %q is not on the ladder of %s%s", a.Class, f.Carrier, f.Number)
		}
		said := a.Class + " back on the ladder"
		if status != "" {
			said = a.Class + " forced " + status + " on " + f.Carrier + f.Number
		}
		// The cabin is asked: a flight that is cancelled or has left has
		// no class to force.
		made, err := s.cabinMove(t, f, laws.CabinForce, said)
		if err != nil {
			return "", err
		}
		// Until 31 December 2026 the lever did not read the inventory's
		// answer.
		if err := t.ForceClass(f, day, class, status); err != nil {
			return "", fmt.Errorf("class %s of %s%s keeps the status that it had: %w", class, f.Carrier, f.Number, err)
		}
		airline.Made(ctx, made)
		return said, nil
	case "ready":
		// A flight that no regulation and no program holds has a slot that
		// is open, and an open slot has no such move. A flight in a program
		// of the command centre has a slot that is held, and the condition
		// of the move does not hold. Each is a refusal of the slot's
		// machine. Until 1 January 2027 the 2 were errors in plain words.
		if fate.CTOT <= 0 {
			return "", laws.SlotDay.Refuse("the slot of "+flightSubject(f), laws.SlotOpen, laws.SlotImprove, "no regulation and no program holds the flight: it has no controlled time")
		}
		if fate.Program != "" {
			return "", laws.SlotDay.Refuse("the slot of "+flightSubject(f)+" in "+fate.Regulation, laws.SlotHeld, laws.SlotImprove,
				fmt.Sprintf("it is in the %s %s of the command centre of the United States, which takes no REA: its time improves by compression, by subs or by moveup", kindName(fate.Program), fate.Regulation))
		}
		// The slot of the flight is the thing that the lever moves: it is
		// improved, or given back when the flight is no longer held. A
		// message that improves nothing is a refusal of the slot's machine,
		// and not "done".
		slot := "the slot of " + flightSubject(f) + " in " + fate.Regulation
		res, err := s.readyForImprovement(ctx, t, f, day)
		if err != nil {
			return "", err
		}
		switch now := s.fateOf(f); {
		case now.CTOT <= 0:
			airline.Made(ctx, laws.Made{Class: laws.ClassSlot, Subject: slot, Was: laws.SlotHeld, On: laws.SlotGiveBack, Is: laws.SlotOpen, What: "the flight is no longer held, and leaves at " + hhmm(f.DepMin+now.DepDelay)})
		case now.ATFM < fate.ATFM:
			airline.Made(ctx, laws.Made{Class: laws.ClassSlot, Subject: slot, Was: laws.SlotHeld, On: laws.SlotImprove, Is: laws.SlotHeld, What: fmt.Sprintf("the controlled time is %s, and was %s", hhmm(now.CTOT), hhmm(fate.CTOT))})
		default:
			return "", laws.SlotDay.Refuse(slot, laws.SlotHeld, laws.SlotImprove, fmt.Sprintf("the message was sent, and no time is free before %s in %s", hhmm(fate.CTOT), fate.Regulation))
		}
		return res, nil
	case "reserves":
		// A reserve crew covers a flight that is uncovered for its crew.
		// The machine of the flight refuses each other call: a flight in
		// another state has no such move, and a flight that is uncovered
		// for another cause, or too late, does not meet its condition.
		// Until 1 January 2027 these were errors in plain words.
		was, no := s.askFlight(f, laws.FlightCover)
		if no != nil {
			return "", no
		}
		if !fate.Cancelled || !strings.HasPrefix(fate.Reason, "crew") {
			return "", laws.FlightDay.Refuse(flightSubject(f), was, laws.FlightCover, "it is not uncovered for its crew, and a reserve crew does not cover it: "+fate.Reason)
		}
		if pos >= float64(f.DepMin-cancelledBefore) {
			return "", laws.FlightDay.Refuse(flightSubject(f), was, laws.FlightCover,
				fmt.Sprintf("it is too late: the carrier announces a cancellation %d minutes before the flight, and that was at %s", cancelledBefore, hhmm(f.DepMin-cancelledBefore)))
		}
		// called tells the moves of the lever: a reserve crew is called out,
		// and the flight has a crew.
		called := func(res string) {
			airline.Made(ctx, laws.Made{Class: laws.ClassCrew, Subject: "a reserve crew at " + f.From + " for " + flightSubject(f), Was: laws.CrewReserve, On: laws.CrewCall, Is: laws.CrewDuty, What: res})
			s.flightMoved(ctx, f, was, res, laws.FlightCover)
		}
		if s.Workforce != nil && s.Workforce.Roster(code) != nil {
			res, err := s.callStandbyReserve(f)
			if err == nil {
				called(res)
			}
			return res, err
		}
		s.dayPlan(carrier).Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = false, "", ""
			pf.Reserve, pf.ByHand = true, true
			pf.DepDelay += dayplan.ReserveCall
			pf.ArrDelay += dayplan.ReserveCall
		})
		s.replan(f)
		res := fmt.Sprintf("reserves called: departs %s", hhmm(f.DepMin+fate.DepDelay+dayplan.ReserveCall))
		called(res)
		return res, nil
	}
	return "", fmt.Errorf("no such action %q", a.Kind)
}

// replan works a tail's day again after a seat changed one of its legs,
// and tells the seat what else changed: the flights that are now later
// because the aircraft is, and the ones whose crew now times out.
func (s *Sim) replan(f world.Flight) []world.Flight {
	if f.Tail == "" || !s.planned() {
		return nil
	}
	changed := s.dayPlan(f.Carrier).Replan(s.Manifest, f.Carrier, f.Tail, s.minuteOf(f.Carrier))
	for _, g := range changed {
		if g.Number == f.Number && g.From == f.From {
			continue
		}
		fate := s.fateOf(g)
		text := fmt.Sprintf("%s%s %s-%s now leaves %s (+%d) because the aircraft does", g.Carrier, strings.TrimLeft(g.Number, "0"), g.From, g.To, hhmm(g.DepMin+fate.DepDelay), fate.DepDelay)
		switch {
		case fate.NoAircraft():
			text = fmt.Sprintf("%s%s %s-%s: %s -- cancelled unless the aircraft is ferried or swapped", g.Carrier, strings.TrimLeft(g.Number, "0"), g.From, g.To, fate.Reason)
		case fate.Cancelled:
			text = fmt.Sprintf("%s%s %s-%s: %s -- cancelled unless reserves are called", g.Carrier, strings.TrimLeft(g.Number, "0"), g.From, g.To, fate.Reason)
		}
		if s.Airline != nil {
			s.Airline.Emit(g.Carrier, "incident", text, map[string]any{"flight": g.Carrier + g.Number, "board": g.From, "delay": fate.DepDelay, "cancelled": fate.Cancelled})
		}
	}
	return changed
}

// positionWithin is the longest delay, in minutes, for which the crew
// desk of a carrier that nobody runs positions a reserve crew. A flight
// that would leave later than that is cancelled. It is the world's
// number.
const positionWithin = 180

// callStandbyReserve rescues a crew cancellation with the roster: a
// standby crew comes in at the flight's station, which must be a crew
// base, and the tail is staffed again; the roster's reserve takes the
// duty and the flight waits the callout.
func (s *Sim) callStandbyReserve(f world.Flight) (string, error) {
	// The crews of a flight are those of the carrier that flies it.
	r := s.Workforce.Roster(f.FlownBy())
	// A refusal here is a refusal of a machine. The flight's: no reserve
	// is on call at an airport that is no crew base, and a cancellation
	// that the world has heard is final. The crew member's: the standby
	// crew is called and cannot fly the duty.
	if r == nil || !r.IsBase(f.From) {
		return "", laws.FlightDay.Refuse(flightSubject(f), laws.FlightUncovered, laws.FlightCover,
			fmt.Sprintf("%s is no crew base of %s, and no reserve is on call there: a reserve crew of a base can ride to it (position)", f.From, f.FlownBy()))
	}
	// A cancellation that the world has heard is final. A seat's answer
	// can come after that moment, and it used to bring the flight back:
	// with its passengers moved and its flight plan withdrawn.
	if s.heard(f) {
		return "", laws.FlightDay.Refuse(flightSubject(f), laws.FlightCancelled, laws.FlightCover, "the world has heard the cancellation, and it is final")
	}
	// A call that is refused changes nothing. The standby crew that it
	// brought in goes home again, with no pay, and the plan has the line
	// of the flight as it had it, with no member of that crew on a duty.
	before := s.fateOf(f)
	came := s.Workforce.AddStandby(f.FlownBy(), f.From, 1)
	s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = false, "", "" })
	s.replan(f)
	fate := s.fateOf(f)
	if fate.Cancelled {
		// The crew is off call, the plan works the line again with no
		// member of it, and the crew goes home.
		s.Workforce.Withdraw(f.FlownBy(), f.From, came)
		s.replan(f)
		s.Workforce.SendHome(f.FlownBy(), f.From, came)
		if now := s.fateOf(f); now.Cancelled {
			s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Reason, pf.Code = before.Reason, before.Code })
		}
		return "", laws.CrewDay.Refuse("a reserve crew at "+f.From+" for "+flightSubject(f), laws.CrewReserve, laws.CrewCall, "the standby crew cannot fly it either: "+fate.Reason)
	}
	return fmt.Sprintf("standby crew called: %s%s departs %s", f.Carrier, strings.TrimLeft(f.Number, "0"), hhmm(f.DepMin+fate.DepDelay)), nil
}

// standbyCost is what a standby crew costs the day, for a decision's quote.
func (s *Sim) standbyCost(f world.Flight) int64 {
	c, ok := s.Workforce.Contract(f.FlownBy(), workforce.Pilots)
	k, ok2 := s.Workforce.Contract(f.FlownBy(), workforce.FlightAttendants)
	if !ok || !ok2 {
		return costPerReserveCall
	}
	fl := workforce.FleetOf(f.Equipment, f.Seats, false)
	day := c.Rules(fl, true, 8).ReserveDay() + c.Rules(fl, false, 8).ReserveDay() + 2*k.Rules(fl, false, 8).ReserveDay()
	return day * 3 / 2
}

// readyForImprovement is the carrier's REA: the flight is ready and would
// take an earlier slot at short notice. The Network Manager improves it
// only when a slot ahead of it is free, which happens when a flight in
// the regulation has been cancelled or has itself moved up.
func (s *Sim) readyForImprovement(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time) (string, error) {
	fate := s.fateOf(f)
	if s.ANSP == nil {
		return "", fmt.Errorf("this world has no Network Manager")
	}
	if err := s.ANSP.Ready(ctx, s.carriers[f.Carrier], f, day, fate); err != nil {
		return "", err
	}
	pos := s.minuteOf(f.Carrier)
	changes := s.flightPlan(f).Ready(s.Manifest, f, pos)
	s.publish(worldEvent{Kind: evReady, Carrier: f.Carrier, Number: f.Number, From: f.From, Pos: pos})
	s.slotsImproved(ctx, changes, f.Carrier+strings.TrimLeft(f.Number, "0")+" reported ready", pos)
	now := s.fateOf(f)
	if now.ATFM >= fate.ATFM {
		return "REA sent; no slot is free ahead of this one in " + fate.Regulation, nil
	}
	if now.CTOT <= 0 {
		return "REA sent; SLC: the flight is no longer held", nil
	}
	return fmt.Sprintf("REA sent; SRM: new CTOT %s", hhmm(now.CTOT)), nil
}

// announceCancellation is everything a cancellation says on the wire: the
// ASM CNL to distribution (and the marketing carrier's for a codeshare),
// the airport's departure control told, the flight plan withdrawn. Once
// per departure however many times the day asks.
//
// A cancellation is announced whole within one day, and only while the
// day's plan holds it. The day's end waits for an announcement that is
// on its way. One that starts after midnight finds the new day's plan,
// and says nothing unless that plan cancels the flight too. Without
// this, an announcement begun in the last minute of a day could mark the
// flight cancelled at the airport after the day's cancellations had been
// let go, and the mark then stood all the next day.
func (s *Sim) announceCancellation(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time, reason string) {
	s.turn.RLock()
	defer s.turn.RUnlock()
	// A seat can put the flight back while this runs (reinstate.go). The
	// cancellation is announced whole first, or not at all.
	mu := s.oneAtATime(f)
	mu.Lock()
	defer mu.Unlock()
	if _, done := s.announced.LoadOrStore(dayplan.Key(f), true); done {
		return
	}
	// The plan is told first, and holds the cancellation from here. The
	// flight's slots go back to the regulation and the flights behind it
	// move up. A desk that works the plan while the messages go out does
	// not then take back a cancellation that the airport has heard. A
	// flight that the plan does not hold cancelled is not announced.
	if !s.holdCancellation(ctx, f, reason) {
		s.announced.Delete(dayplan.Key(f))
		return
	}
	if s.beforeMessages != nil {
		s.beforeMessages()
	}
	s.sendSchedule(ctx, t, "CNL", f, day)
	if err := t.CancelFlight(ctx, f, day, reason); err != nil {
		s.log.Debug("dcs cancellation failed", "flight", f.Carrier+f.Number, "err", err)
	}
	if s.ANSP != nil {
		if err := s.ANSP.Cancellation(ctx, s.carriers[f.Carrier], f, day); err != nil {
			s.log.Debug("flight plan cancellation not sent", "flight", f.Carrier+f.Number, "err", err)
		}
	}
	if s.Airline != nil {
		s.Airline.Emit(f.Carrier, "incident", f.Carrier+strings.TrimLeft(f.Number, "0")+" "+f.From+"-"+f.To+" cancelled: "+reason, nil)
	}
}

// The seat's decisions, asked from the day's events where the autopilot
// used to act alone. Each returns what to do; on autopilot that is what
// the autopilot always did.

func (s *Sim) askRetime(ctx context.Context, f world.Flight, dep, arr int) bool {
	if s.Airline == nil {
		return true
	}
	d := airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s%s %s-%s will leave %d minutes late", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To, dep),
		Detail:  fmt.Sprintf("STD %s, now expected %s. Announce: an ASM TIM goes to distribution, the systems that sold the flight move their bookings to the new times and queue the advice, and the passengers of your own book are told. Each party then hears each time that the flight's time moves. Hold: passengers learn of the delay at the airport.", hhmm(f.DepMin), hhmm(f.DepMin+dep)),
		Options: []airline.Option{{Key: "announce", Label: "announce the delay (ASM TIM)"}, {Key: "hold", Label: "hold the announcement"}}, Default: "announce", Size: dep}
	t := s.Tenants[f.Carrier]
	if t == nil || !s.Airline.Manual(f.Carrier, "ops") {
		return s.Airline.Ask(ctx, d) == "announce"
	}
	// A seat that chose hears what the telling did: the moves, or the
	// refusal. The caller's own telling then says nothing new.
	choice, _, _ := s.Airline.AskThen(ctx, d, func(ctx context.Context, choice string) (string, error) {
		if choice != "announce" {
			return "", nil
		}
		told, err := t.TellTime(context.WithoutCancel(ctx), f, s.dateOf(f.Carrier), dep, arr)
		if err != nil {
			return "", err
		}
		airline.Made(ctx, told.Moves...)
		return fmt.Sprintf("%s: each party has its time. It leaves at %s (+%d): ASM TIM to distribution, the airport told, and %d notices to %d passengers of our own book", flightName(f), hhmm(told.Dep), dep, told.Notices, told.Passengers), nil
	})
	return choice == "announce"
}

// The choices for a flight whose aircraft has gone technical.
const (
	technicalSpare      = "spare"
	technicalSubstitute = "substitute"
	technicalCancel     = "cancel"
)

// askTechnical asks what becomes of a flight whose aircraft has gone
// technical. spare is a spare of the flight's type that stands at its
// airport, or "". With a spare the desk's own choice is the spare, and
// the flight keeps its cabin. With none it is a smaller aircraft, as
// before the world had spares.
func (s *Sim) askTechnical(ctx context.Context, f world.Flight, spare string) string {
	byDefault := technicalSubstitute
	if spare != "" {
		byDefault = technicalSpare
	}
	if s.Airline == nil {
		return byDefault
	}
	s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s%s %s-%s: aircraft unserviceable after check-in opened", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To), nil)
	detail := "The aircraft became unserviceable after check-in opened. Substitute: a smaller type takes the flight, the cabin is re-seated, some passengers may be denied boarding, and distribution receives an ASM EQT. Cancel: every passenger is reprotected."
	opts := []airline.Option{{Key: technicalSubstitute, Label: "substitute a smaller aircraft"}, {Key: technicalCancel, Label: "cancel the flight", Cost: costPerCancelledPax * int64(f.Seats) / 2}}
	if spare != "" {
		detail = fmt.Sprintf("The aircraft became unserviceable after check-in opened. Spare: %s, a spare %s, stands at %s and takes the flight. The cabin stays, and the spare has no other flight today. ", spare, f.Equipment, f.From) + strings.TrimPrefix(detail, "The aircraft became unserviceable after check-in opened. ")
		opts = append([]airline.Option{{Key: technicalSpare, Label: "take the spare " + spare}}, opts...)
	}
	return s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "ops", Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s%s %s-%s has gone technical", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To),
		Detail: detail, Options: opts, Default: byDefault})
}

// goneTechnical is what the world does with a flight whose aircraft has
// gone technical after check-in opened: a spare takes it, a smaller
// aircraft takes it, or it is cancelled.
func (s *Sim) goneTechnical(ctx context.Context, t *host.Tenant, f world.Flight, day time.Time) error {
	spare := s.spareAt(f)
	choice := s.askTechnical(ctx, f, spare)
	if choice == technicalSpare && spare != "" && s.takeSpare(spare, f) {
		return nil
	}
	if choice == technicalCancel {
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = true, "cancelled: aircraft unserviceable", "A"
		})
		s.announceCancellation(ctx, t, f, day, "cancelled: aircraft unserviceable")
		s.askStranded(ctx, s.replan(f))
		return nil
	}
	typ, err := t.Substitute(ctx, f, day)
	if err == nil && typ == "" && s.Airline != nil {
		// No aircraft took the flight. The tape has the refusal: until 31
		// December 2026 nothing said so.
		s.Airline.Did(f.Carrier, flightName(f)+" has gone technical: substitute a smaller aircraft", "", s.refuseFlight(f, laws.FlightSubstitute, s.whyNoSubstitute(t, f, day)))
	}
	return err
}

func (s *Sim) askCrew(ctx context.Context, f world.Flight, fate dayplan.Flight) {
	if s.Airline == nil {
		return
	}
	// The cancellation is not announced while the desk decides.
	s.deciding.Store(dayplan.Key(f), true)
	defer s.deciding.Delete(dayplan.Key(f))
	s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s%s %s-%s: crew timed out (%s)", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To, fate.Reason), nil)
	if s.Workforce != nil && s.Workforce.Roster(f.FlownBy()) != nil {
		r := s.Workforce.Roster(f.FlownBy())
		opts := []airline.Option{{Key: "cancel", Label: "cancel the flight"}}
		byDefault := "cancel"
		detail := fate.Reason + ". No reserve on call at " + f.From + " can take the duty."
		if r.IsBase(f.From) {
			opts = append(opts, airline.Option{Key: "reserves", Label: "bring in a standby crew (+90 min)", Cost: s.standbyCost(f)})
			detail += " Bring in a standby crew: volunteers on a day off, paid half again; the flight leaves 90 minutes later."
		} else if rides := s.rides(f.Carrier, f.FlownBy(), f.From, "", s.minuteOf(f.Carrier)); len(rides) > 0 {
			ride := rides[0]
			leaves := max(f.DepMin+fate.DepDelay, ride.in+dayplan.PositionConnect)
			opts = append(opts, airline.Option{Key: "position", Label: fmt.Sprintf("position a reserve crew from %s on %s (leaves %s)", ride.base, flightName(ride.on), hhmm(leaves))})
			if leaves-f.DepMin <= positionWithin {
				// The desk of a carrier that nobody runs positions a crew
				// when the flight then leaves no more than 3 hours late.
				byDefault = "position"
			}
			detail += fmt.Sprintf(" %s is no crew base. Position a reserve crew: it rides %s from %s, in at %s, and the flight leaves at %s.", f.From, flightName(ride.on), ride.base, hhmm(ride.in), hhmm(leaves))
		} else {
			detail += " " + f.From + " is no crew base, and no flight from a crew base gets there in time."
		}
		choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "crew", Flight: f.Carrier + f.Number, Board: f.From,
			Title:   fmt.Sprintf("%s%s %s-%s: the crew cannot fly it", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To),
			Detail:  detail,
			Options: opts, Default: byDefault})
		switch choice {
		case "reserves":
			if res, err := s.callStandbyReserve(f); err == nil {
				s.Airline.Emit(f.Carrier, "action", res, nil)
			}
		case "position":
			res, err := s.positionCrew(f, "")
			if err != nil {
				res = "not done: " + err.Error()
			}
			s.Airline.Emit(f.Carrier, "action", res, nil)
		}
		return
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "crew", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s%s %s-%s: the crew has timed out", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To),
		Detail:  fate.Reason + ". Cancel: the default away from the base. Call reserves: the flight leaves 90 minutes later than planned, and the callout is charged to the scorecard.",
		Options: []airline.Option{{Key: "cancel", Label: "cancel the flight"}, {Key: "reserves", Label: "call reserves (+90 min)", Cost: costPerReserveCall}}, Default: "cancel"})
	if choice == "reserves" && !s.heard(f) {
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
			pf.Cancelled, pf.Reason, pf.Code = false, "", ""
			pf.Reserve, pf.ByHand = true, true
			pf.DepDelay += dayplan.ReserveCall
			pf.ArrDelay += dayplan.ReserveCall
		})
		s.replan(f)
	}
}

func (s *Sim) askSlot(ctx context.Context, t *host.Tenant, f world.Flight, fate dayplan.Flight) {
	if s.Airline == nil {
		return
	}
	s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s%s %s-%s slotted: CTOT %s (+%d) under %s", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To, hhmm(fate.CTOT), fate.ATFM, fate.Regulation), nil)
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "slots", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s%s %s-%s has a slot: CTOT %s (+%d)", f.Carrier, strings.TrimLeft(f.Number, "0"), f.From, f.To, hhmm(fate.CTOT), fate.ATFM),
		Detail:  fmt.Sprintf("Regulation %s, cause %s. Take the slot, or send REA (ready) to take an earlier one at short notice. An earlier slot exists only when a flight ahead in the regulation has been cancelled.", fate.Regulation, fate.Cause),
		Options: []airline.Option{{Key: "accept", Label: "take the slot"}, {Key: "ready", Label: "send REA, ask for a better one"}}, Default: "accept", Size: fate.ATFM})
	if choice == "ready" {
		if res, err := s.readyForImprovement(ctx, t, f, s.dateOf(f.Carrier)); err == nil {
			s.Airline.Emit(f.Carrier, "incident", f.Carrier+strings.TrimLeft(f.Number, "0")+": "+res, nil)
		}
	}
}

func (s *Sim) askRush(ctx context.Context, f world.Flight, day time.Time, bags int) bool {
	if s.Airline == nil {
		return true
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "ground", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s%s left %d bags behind at %s", f.Carrier, strings.TrimLeft(f.Number, "0"), bags, f.From),
		Detail:  "Rush: the bags travel on the next flight over the sector, a BUM goes ahead of each, and the arrival station traces and delivers them. Hold: the bags travel tomorrow and the passengers file claims.",
		Options: []airline.Option{{Key: "rush", Label: "rush on the next flight"}, {Key: "hold", Label: "hold for tomorrow", Cost: costPerMishandledBag * int64(bags)}}, Default: "rush", Size: bags})
	return choice == "rush"
}

// legRevenue is what a leg was sold for: the distribution systems' word
// where the core feeds it (a region's own books may carry no fare), else
// this machine's ledger.
func (s *Sim) legRevenue(f world.Flight) int64 {
	key := revenue.Key(f.Carrier, f.Number, f.From)
	s.revenueMu.RLock()
	v, ok := s.revenueFeed[key]
	s.revenueMu.RUnlock()
	if ok {
		return v
	}
	return s.Ledger.Sum([]string{key})
}

// legSeats is how many passengers a leg was sold to, from the core's feed
// where it has one, else this machine's ledger.
func (s *Sim) legSeats(f world.Flight) int {
	key := revenue.Key(f.Carrier, f.Number, f.From)
	s.revenueMu.RLock()
	v, ok := s.seatsFeed[key]
	s.revenueMu.RUnlock()
	if ok {
		return v
	}
	return s.Ledger.Seats([]string{key})
}

// accountOf is a carrier's sales account, from the core's feed where it
// has one, else this machine's ledger.
func (s *Sim) accountOf(carrier string) revenue.Account {
	s.revenueMu.RLock()
	a, ok := s.accountFeed[carrier]
	s.revenueMu.RUnlock()
	if ok {
		return a
	}
	return s.Ledger.AccountOf(carrier)
}

// LegFeed is what the distribution systems sold on every leg: money and
// passengers. On a distribution system's machine it is that system's word
// for every leg of the world; the core sums the systems' and hands the
// total to every region.
type LegFeed struct {
	Revenue map[string]int64 `json:"revenue"`
	Seats   map[string]int   `json:"seats"`
	// Accounts is each carrier's sales: what its tickets earned, cost to
	// sell and collected in taxes.
	Accounts map[string]revenue.Account `json:"accounts,omitempty"`
	// Agents is each agency's sales, by its number.
	Agents map[string]revenue.Agent `json:"agents,omitempty"`
}

// RevenueByLeg is this machine's ledger as a feed.
func (s *Sim) RevenueByLeg() LegFeed {
	out := LegFeed{Revenue: map[string]int64{}, Seats: s.Ledger.SeatsByLeg(), Accounts: s.Ledger.Accounts(), Agents: s.Ledger.Agents()}
	for _, fs := range s.timetables() {
		for _, f := range fs {
			key := revenue.Key(f.Carrier, f.Number, f.From)
			if v := s.Ledger.Sum([]string{key}); v != 0 {
				out.Revenue[key] = v
			}
		}
	}
	return out
}

// SetRevenueFeed installs the core's federated view of what every leg was
// sold for, which the scorecards then read instead of the local ledger.
func (s *Sim) SetRevenueFeed(f LegFeed) {
	s.revenueMu.Lock()
	s.revenueFeed, s.seatsFeed, s.accountFeed, s.agentFeed = f.Revenue, f.Seats, f.Accounts, f.Agents
	s.revenueMu.Unlock()
	s.scoreMu.Lock()
	s.scoreAt = time.Time{}
	s.scoreMu.Unlock()
}

// serveRevenue is GET /shard/revenue.json and POST /shard/revenue.
func (s *Sim) serveRevenue(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		if !s.secretOK(r) {
			http.Error(w, "the revenue feed is the world's own to write", http.StatusForbidden)
			return
		}
		var f LegFeed
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&f); err != nil {
			http.Error(w, "malformed revenue feed", http.StatusBadRequest)
			return
		}
		s.SetRevenueFeed(f)
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.RevenueByLeg()) //nolint:errcheck
}

// weatherIncidents tells each carrier when a weather system that touches
// its stations comes into force.
func (s *Sim) weatherIncidents(prev, cur int) {
	if s.Airline == nil || !s.planned() {
		return
	}
	cells, _, _ := s.utcPlan().Picture()
	for _, c := range cells {
		if !(c.Start > prev && c.Start <= cur) {
			continue
		}
		touched := map[string]int{}
		for code := range s.Tenants {
			for _, f := range s.flying(code) {
				for _, ap := range c.Airports {
					if f.To == ap && f.ArrMin >= c.Start && f.ArrMin < c.End {
						touched[code]++
					}
				}
			}
		}
		for code, n := range touched {
			s.Airline.Emit(code, "incident", fmt.Sprintf("weather %s in force until %s: arrivals at %s at ×%.2f of the rate; %d of your arrivals fall in it", c.Name, hhmm(c.End), strings.Join(c.Airports, " "), c.Factor, n), nil)
		}
	}
}

// lobbyCache answers the lobby from the last build and rebuilds it in the
// background: the build asks every machine for hundreds of scorecards and
// every joined world for its rows, which is seconds, and a page should not
// wait for it. The first request after boot builds once, synchronously.
type lobbyCache struct {
	inner airline.World
	mu    sync.RWMutex
	rows  []airline.CarrierInfo
	at    time.Time
	busy  bool
}

func (c *lobbyCache) Clock() (float64, int) { return c.inner.Clock() }
func (c *lobbyCache) OperatingDay(code string) airline.OperatingDay {
	if o, ok := c.inner.(airline.CarrierClock); ok {
		return o.OperatingDay(code)
	}
	pos, _ := c.inner.Clock()
	return airline.OperatingDay{Pos: pos, Clock: "utc", UTCPos: pos}
}
func (c *lobbyCache) Flights(code string) []airline.FlightState { return c.inner.Flights(code) }
func (c *lobbyCache) Score(code string) airline.Scorecard       { return c.inner.Score(code) }
func (c *lobbyCache) Act(ctx context.Context, code string, a airline.Action) (string, error) {
	return c.inner.Act(ctx, code, a)
}

// Crew, CrewMember, NOC and Project pass the operations centre through.
func (c *lobbyCache) Crew(code string) (any, bool) {
	if o, ok := c.inner.(airline.Operations); ok {
		return o.Crew(code)
	}
	return nil, false
}

func (c *lobbyCache) CrewMember(code, id string) (any, bool) {
	if o, ok := c.inner.(airline.Operations); ok {
		return o.CrewMember(code, id)
	}
	return nil, false
}

func (c *lobbyCache) NOC(code string) (any, bool) {
	if o, ok := c.inner.(airline.Operations); ok {
		return o.NOC(code)
	}
	return nil, false
}

func (c *lobbyCache) Project(ctx context.Context, code string, req json.RawMessage) (any, error) {
	if o, ok := c.inner.(airline.Operations); ok {
		return o.Project(ctx, code, req)
	}
	return nil, fmt.Errorf("this world has no operations centres")
}

// Aircraft passes the list of a carrier's aircraft through.
// Flow passes the flow desk through.
func (c *lobbyCache) Flow(code string) (any, bool) {
	if f, ok := c.inner.(airline.FlowDesk); ok {
		return f.Flow(code)
	}
	return nil, false
}

func (c *lobbyCache) TimesHeld(code, flight, board string) (any, bool) {
	if d, ok := c.inner.(airline.Details); ok {
		return d.TimesHeld(code, flight, board)
	}
	return nil, false
}

func (c *lobbyCache) LineOf(code, tail string) (any, bool) {
	if d, ok := c.inner.(airline.Details); ok {
		return d.LineOf(code, tail)
	}
	return nil, false
}

func (c *lobbyCache) Aircraft(code string) (any, bool) {
	if f, ok := c.inner.(airline.Fleet); ok {
		return f.Aircraft(code)
	}
	return nil, false
}

// Reaccommodation passes the list of a cancelled flight's passengers
// through.
func (c *lobbyCache) Reaccommodation(code, flight, board string) (any, bool) {
	if p, ok := c.inner.(airline.Passengers); ok {
		return p.Reaccommodation(code, flight, board)
	}
	return nil, false
}

// The revenue management desk, as the seats' server asks for it.
func (c *lobbyCache) RM(code, find string, limit int) (any, bool) {
	if d, ok := c.inner.(airline.RevenueDesk); ok {
		return d.RM(code, find, limit)
	}
	return nil, false
}

func (c *lobbyCache) RMFlight(code, flight, board string) (any, bool) {
	if d, ok := c.inner.(airline.RevenueDesk); ok {
		return d.RMFlight(code, flight, board)
	}
	return nil, false
}

func (c *lobbyCache) RMWhatIf(ctx context.Context, code string, req json.RawMessage) (any, error) {
	if d, ok := c.inner.(airline.RevenueDesk); ok {
		return d.RMWhatIf(ctx, code, req)
	}
	return nil, fmt.Errorf("no revenue management desk for %s here", code)
}

func (c *lobbyCache) RMTrips(code, flight, board, from, to string) (any, error) {
	if d, ok := c.inner.(airline.RevenueDesk); ok {
		return d.RMTrips(code, flight, board, from, to)
	}
	return nil, fmt.Errorf("no revenue management desk for %s here", code)
}

// Economy and Turn pass the economy through.
func (c *lobbyCache) Economy(code string) (any, bool) {
	if e, ok := c.inner.(airline.Economics); ok {
		return e.Economy(code)
	}
	return nil, false
}

func (c *lobbyCache) Turn(code, flight, board string) (any, bool) {
	if e, ok := c.inner.(airline.Economics); ok {
		return e.Turn(code, flight, board)
	}
	return nil, false
}

// Finance and Growth pass the carrier's book and projections through.
func (c *lobbyCache) Finance(code string) (any, bool) {
	if g, ok := c.inner.(airline.Growth); ok {
		return g.Finance(code)
	}
	return nil, false
}

func (c *lobbyCache) Schedule(code string) (any, bool) {
	if g, ok := c.inner.(airline.Growth); ok {
		return g.Schedule(code)
	}
	return nil, false
}

func (c *lobbyCache) Growth(code, from, to, aircraft string, daily int) (any, error) {
	if g, ok := c.inner.(airline.Growth); ok {
		return g.Growth(code, from, to, aircraft, daily)
	}
	return nil, fmt.Errorf("this world keeps no economy")
}

// Export and ExportDays pass the export of a carrier's day through.
func (c *lobbyCache) Export(code, set string, day int64) (*airline.Table, error) {
	if e, ok := c.inner.(airline.Exporter); ok {
		return e.Export(code, set, day)
	}
	return nil, fmt.Errorf("this world has no export")
}

func (c *lobbyCache) ExportDays(code string) (airline.ExportDays, bool) {
	if e, ok := c.inner.(airline.Exporter); ok {
		return e.ExportDays(code)
	}
	return airline.ExportDays{}, false
}

// Recovery passes the recovery desk through.
func (c *lobbyCache) Recovery(code string, q airline.RecoveryQuery) (airline.RecoveryView, error) {
	if d, ok := c.inner.(airline.Recoverer); ok {
		return d.Recovery(code, q)
	}
	return airline.RecoveryView{}, fmt.Errorf("this world has no recovery desks")
}

// Policy passes on what a lever's policy is now, for the audit.
// Dispatch passes the dispatch desk through.
func (c *lobbyCache) Dispatch(code string, q airline.DispatchQuery) (airline.DispatchView, error) {
	if d, ok := c.inner.(airline.Dispatcher); ok {
		return d.Dispatch(code, q)
	}
	return airline.DispatchView{}, fmt.Errorf("this world has no dispatch desks")
}

func (c *lobbyCache) Policy(code string, a airline.Action) (string, bool) {
	if p, ok := c.inner.(airline.Policies); ok {
		return p.Policy(code, a)
	}
	return "", false
}

// Has answers cheaply from the inner world.
func (c *lobbyCache) Has(code string) bool {
	if h, ok := c.inner.(airline.HasCarrier); ok {
		return h.Has(code)
	}
	for _, r := range c.Carriers() {
		if r.Code == code {
			return true
		}
	}
	return false
}

// Carriers is the lobby as last built, rebuilt if stale.
func (c *lobbyCache) Carriers() []airline.CarrierInfo {
	c.mu.RLock()
	rows, at := c.rows, c.at
	c.mu.RUnlock()
	if rows != nil && time.Since(at) < 30*time.Second {
		return rows
	}
	if rows != nil {
		go c.refresh()
		return rows
	}
	return c.refresh()
}

// OwnCarriers is this world's rows from the same build. Before the
// first build it asks the world for its own rows and nothing else: a
// build asks every joined world for its rows, a joined world asks for
// these to make its own, and two worlds that both started cold would
// each wait on the other until the request timed out.
func (c *lobbyCache) OwnCarriers() []airline.CarrierInfo {
	c.mu.RLock()
	cold := c.rows == nil
	c.mu.RUnlock()
	if own, ok := c.inner.(airline.OwnCarriers); ok && cold {
		return own.OwnCarriers()
	}
	var out []airline.CarrierInfo
	for _, r := range c.Carriers() {
		if r.World == "" {
			out = append(out, r)
		}
	}
	return out
}

// refresh builds the lobby once; a build already running is not doubled.
func (c *lobbyCache) refresh() []airline.CarrierInfo {
	c.mu.Lock()
	if c.busy {
		rows := c.rows
		c.mu.Unlock()
		return rows
	}
	c.busy = true
	c.mu.Unlock()
	rows := c.inner.Carriers()
	c.mu.Lock()
	c.rows, c.at, c.busy = rows, time.Now(), false
	c.mu.Unlock()
	return rows
}

// run keeps the lobby fresh while the world lives.
func (c *lobbyCache) run(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			c.refresh()
		}
	}
}

// federatedCarriers is the core's lobby: every peer's carriers, merged.
type federatedCarriers struct {
	seatWorld
	peers func() []string
	mu    sync.Mutex
	cache []airline.CarrierInfo
	at    time.Time
}

// Carriers is the core's merged lobby: every peer's carriers, then the
// joined worlds'.
func (f *federatedCarriers) Carriers() []airline.CarrierInfo {
	out := append(f.OwnCarriers(), f.s.joinedCarriers()...)
	airline.RankAgainstTheWorld(out)
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}

// OwnCarriers is every peer's carriers merged, without the joined worlds'.
func (f *federatedCarriers) OwnCarriers() []airline.CarrierInfo {
	f.mu.Lock()
	defer f.mu.Unlock()
	if time.Since(f.at) < 5*time.Second {
		return f.cache
	}
	// The peers' rows first; the core's own view of a carrier (an external
	// one it only knows the token of) fills in where no peer listed it.
	byCode := map[string]int{}
	var out []airline.CarrierInfo
	client := &http.Client{Timeout: 15 * time.Second}
	// Every peer at once: the lobby is as slow as the slowest, not the sum.
	urls := f.peers()
	lists := make([][]airline.CarrierInfo, len(urls))
	var wg sync.WaitGroup
	for i, url := range urls {
		wg.Add(1)
		go func(i int, url string) {
			defer wg.Done()
			// A peer's own rows only: the core adds the joined worlds' once.
			resp, err := client.Get(url + "/carriers.json?own=1")
			if err != nil {
				return
			}
			var body struct {
				Carriers []airline.CarrierInfo `json:"carriers"`
			}
			json.NewDecoder(resp.Body).Decode(&body) //nolint:errcheck
			resp.Body.Close()
			lists[i] = body.Carriers
		}(i, url)
	}
	wg.Wait()
	for _, list := range lists {
		for _, c := range list {
			if _, seen := byCode[c.Code]; seen || c.World != "" {
				continue
			}
			byCode[c.Code] = len(out)
			out = append(out, c)
		}
	}
	for _, c := range f.seatWorld.OwnCarriers() {
		if _, seen := byCode[c.Code]; !seen {
			byCode[c.Code] = len(out)
			out = append(out, c)
		}
	}
	f.cache, f.at = out, time.Now()
	return out
}
