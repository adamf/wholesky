package sim

import (
	"fmt"

	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
)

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
	if !s.loyal {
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
	"Of 100 members 30 want to pay for a trip of 1 flight with miles. A member has an award when the flight has an award seat left: award_seats is the per cent of each main cabin that you open, and act (kind awards, count) sets it. " +
	"An award costs 100 miles for each dollar of the market's lowest regular fare, and award_revenue is what those miles are in your accounts: it is revenue when the flight leaves. A member who finds no award seat (awards_refused) shops for a fare. " +
	"When check-in closes, the members with standing are moved into the free seats in front, the highest tier first (upgrades). A member who waits for a seat on an oversold flight is seated before a passenger who is no member, and a member's booking is moved before another when a flight is cancelled."

// revLoyalty is a carrier's programme for the desk and the scorecard.
func (s *Sim) revLoyalty(code string) *RevLoyalty {
	if !s.loyal {
		return nil
	}
	plan := s.planOf(code)
	out := &RevLoyalty{AwardSeats: s.awardsOf(plan, code), AwardSeatsDefault: plan == nil || plan.Awards == nil, Words: loyaltyWords}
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
