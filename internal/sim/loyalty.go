package sim

import (
	"fmt"
	"sync"

	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
)

// memberMemory is what the members of each carrier's programme remember
// of the award seats that they found: the share of their award wishes
// that were met, from 0 to 1 (loyalty.Remember). The world flies 1 day
// again and again, and a member's answer to closed award seats needs the
// days before. So each carrier has 1 number that each day sold moves, and
// the state file keeps it with the last day that it has.
type memberMemory struct {
	mu    sync.Mutex
	found map[string]float64
	day   map[string]int64
}

// savedMembers is a programme's memory in the state file.
type savedMembers struct {
	Found float64 `json:"found"`
	Day   int64   `json:"day"`
}

// foundOf is what the members of a carrier's programme remember now. The
// members of a programme that has sold no day remember
// loyalty.FoundAtStart.
func (s *Sim) foundOf(code string) float64 {
	s.members.mu.Lock()
	defer s.members.mu.Unlock()
	if f, ok := s.members.found[code]; ok {
		return f
	}
	return loyalty.FoundAtStart
}

// foundFor gives the fill what each carrier's members remember, in a
// world whose carriers run frequent flyer programmes. It is nil in a
// world with none.
func (s *Sim) foundFor() func(carrier string) float64 {
	if !s.loyal.Load() {
		return nil
	}
	return s.foundOf
}

// remember has the members of each carrier's programme remember a day
// that was sold: the memory moves toward the share of the day's award
// wishes that were met. A carrier's members remember a day 1 time: a day
// that is sold again, after a restart, moves nothing.
func (s *Sim) remember(day int64, plan fill.Plan) {
	if !s.loyal.Load() {
		return
	}
	s.members.mu.Lock()
	for code, p := range plan.By {
		if last, ok := s.members.day[code]; ok && last >= day {
			continue
		}
		was, ok := s.members.found[code]
		if !ok {
			was = loyalty.FoundAtStart
		}
		if s.members.found == nil {
			s.members.found, s.members.day = map[string]float64{}, map[string]int64{}
		}
		s.members.found[code] = loyalty.Remember(was, p.Loyalty.Wanted, p.Loyalty.Refused)
		s.members.day[code] = day
	}
	s.members.mu.Unlock()
	// The memory goes into the state: a world that starts again has it.
	s.saveState()
}

// membersNow is each programme's memory, for the state file.
func (s *Sim) membersNow() map[string]savedMembers {
	s.members.mu.Lock()
	defer s.members.mu.Unlock()
	if len(s.members.found) == 0 {
		return nil
	}
	out := map[string]savedMembers{}
	for code, f := range s.members.found {
		out[code] = savedMembers{Found: f, Day: s.members.day[code]}
	}
	return out
}

// loadMembers puts the saved memories back.
func (s *Sim) loadMembers(saved map[string]savedMembers) {
	if len(saved) == 0 {
		return
	}
	s.members.mu.Lock()
	defer s.members.mu.Unlock()
	s.members.found, s.members.day = map[string]float64{}, map[string]int64{}
	for code, m := range saved {
		s.members.found[code], s.members.day[code] = m.Found, m.Day
	}
}

// costMiles is the scorecard's line for the miles that a carrier's
// members earned: what the miles are in the carrier's accounts.
const costMiles = "miles earned"

// awardsOf is the share of each main cabin that a carrier opens to
// awards under a plan, in per cent: the plan's own, or the default.
func (s *Sim) awardsOf(p *rm.Plan, _ string) int {
	if p != nil && p.Awards != nil {
		return *p.Awards
	}
	return loyalty.AwardSeats
}

// awardsFor gives the fill each carrier's award seats under its plan in
// force, in a world whose carriers run frequent flyer programmes. It is
// nil in a world with none.
func (s *Sim) awardsFor() func(carrier string) int {
	if !s.loyal.Load() {
		return nil
	}
	return func(carrier string) int { return s.awardsOf(s.planOf(carrier), carrier) }
}

// RevLoyalty is a carrier's frequent flyer programme on its revenue
// management desk.
type RevLoyalty struct {
	// AwardSeats is the share of each flight's main cabin that is open to
	// awards, in per cent, and AwardSeatsDefault says that it is the
	// default.
	AwardSeats        int  `json:"award_seats"`
	AwardSeatsDefault bool `json:"award_seats_default"`
	// Found is what the programme's members remember of the award seats
	// that they found: the share of their award wishes that were met in
	// the days before, from 0 to 1. The next booking windows are sold
	// with it.
	Found float64 `json:"found"`
	// Today is what the programme did when today's booking windows were
	// sold, and the members that the carrier moved into a higher cabin
	// today.
	Today loyalty.Sales `json:"today"`
	// Words says how the programme works, for a seat.
	Words string `json:"words"`
}

// loyaltyWords says how the programme works.
const loyaltyWords = "Of 100 travellers on leisure 25 are members, and of 100 on business 65. A member earns 5 miles for each dollar of the fare, 7 as silver, 8 as gold and 9 as platinum, times the multiplier of the fare's brand: a basic brand earns nothing. " +
	"deferred is what the miles earned are in your accounts, at 0.83 cents a mile: it is the cost line miles earned. " +
	"The programme earns in 3 ways. " +
	"First, it brings members. found is the share of their award wishes that your members remember as met, from 0 to 1, and a mile is worth that part of 1 cent to a member. A member counts each fare less what its miles are worth. Beside each member who shops your flights 1 more member comes, with a chance of 2 times the part of a fare that the miles are worth: members_pulled is those of them who booked, and such a member buys no fare of a brand that earns no miles. " +
	"Second, your partners buy miles. partner_cash is 85 cents for each dollar of members_travel, times found: members_travel is the fares of the members' own seats, with the market's lowest regular fare for an award seat. A half of the cash is revenue of the day (partner_revenue). The other half is a liability and no revenue (partner_deferred). " +
	"Third, an award seat earns what its miles are in your accounts when the flight leaves (award_revenue): an award costs 100 miles for each dollar of the market's lowest regular fare. " +
	"Of 100 members 30 want to pay for a trip of 1 flight with miles (awards_wanted). A member has an award when the flight has an award seat left: award_seats is the per cent of each main cabin that you open, and act (kind awards, count) sets it. A member who finds no award seat (awards_refused) shops for a fare. " +
	"After each day found moves 1 part in 3 of the way to the share of that day's award wishes that were met. So fewer award seats sell more fares on the first day, and then bring fewer members and less cash from your partners day after day: with the award seats closed, found is 1 part in 5 of what it was after 4 days. " +
	"When check-in closes, the members with standing are moved into the free seats in front, the highest tier first (upgrades). A member who waits for a seat on an oversold flight is seated before a passenger who is no member, and a member's booking is moved before another when a flight is cancelled."

// revLoyalty is a carrier's programme for the desk and the scorecard.
func (s *Sim) revLoyalty(code string) *RevLoyalty {
	if !s.loyal.Load() {
		return nil
	}
	plan := s.planOf(code)
	out := &RevLoyalty{AwardSeats: s.awardsOf(plan, code), AwardSeatsDefault: plan == nil || plan.Awards == nil, Found: s.foundOf(code), Words: loyaltyWords}
	s.rev.mu.RLock()
	for _, f := range s.Flights[code] {
		if r, ok := s.rev.window[legName(code, f.Number, f.From)]; ok {
			out.Today.Add(r.Loyalty)
		}
	}
	s.rev.mu.RUnlock()
	if t := s.Tenants[code]; t != nil {
		for _, n := range t.Upgrades() {
			out.Today.Upgrades += n
		}
	}
	return out
}

// readAwards checks the award seats that a plan or a lever gives.
func readAwards(n int) error {
	if n < 0 || n > loyalty.AwardSeatsMost {
		return fmt.Errorf("awards is the per cent of each main cabin that is open to awards, from 0 to %d: got %d", loyalty.AwardSeatsMost, n)
	}
	return nil
}
