package host

import (
	"context"
	"sort"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/world"
)

// What a carrier does for the members of its frequent flyer programme at
// the airport and after a cancellation (internal/loyalty). Each rule is
// the world's own. The pages that it follows are in docs/business.md.
//
//   - A member who waits for a seat with a claim to one is seated before
//     a passenger who is no member, and a higher tier before a lower.
//   - When check-in closes, the members with standing are moved into the
//     free seats of the cabins in front, the highest tier first.
//   - The passengers of a cancelled flight are moved in the order of
//     their cabins, and in a cabin a member's booking is before another,
//     and a higher tier before a lower.

// memberRank ranks a number of the carrier's own programme: 1 for a
// member with no standing, and 1 more for each tier. A number of another
// programme, and no number, rank 0.
func (t *Tenant) memberRank(f pnr.FrequentFlyer, ok bool) int {
	if !t.loyal || !ok || f.Carrier != t.Carrier.Designator {
		return 0
	}
	return int(loyalty.TierOf(f.Carrier+f.Number)) + 1
}

// priority is the rank of a passenger who waits for a seat, for the
// airport's order (dcs.Station.Priority).
func (t *Tenant) priority(_ *dcs.Flight, p *dcs.Passenger) int {
	return t.memberRank(p.FrequentFlyer())
}

// recordRank is the highest rank of a record's passengers, for the order
// of a reaccommodation.
func (t *Tenant) recordRank(rec *pnr.PNR) int {
	best := 0
	for _, p := range rec.Passengers {
		best = max(best, t.memberRank(p.FrequentFlyerOf(t.Carrier.Designator)))
	}
	return best
}

// upgradeMembers moves the carrier's members with standing from the main
// cabin into the free seats of the cabin in front, when check-in has
// closed, on an aircraft with 2 cabins (standingCabin). The highest tier
// goes first, and of 2 members of 1 tier the one who checked in first. A
// member whose brand earns no miles is not moved: Delta's page says that
// its basic fare is not eligible for a complimentary upgrade. A member
// moves alone, and the others of the party keep their seats.
func (t *Tenant) upgradeMembers(ctx context.Context, f world.Flight, key dcs.Key) {
	fl, err := t.DCS.Flight(key)
	if err != nil {
		return
	}
	type member struct {
		p    *dcs.Passenger
		tier loyalty.Tier
	}
	var who []member
	for _, p := range fl.Passengers {
		if p.Status != dcs.StatusAccepted || p.Compartment != "Y" || p.Type == dcs.PaxInfant {
			continue
		}
		rank := t.priority(fl, p)
		if rank < int(loyalty.Silver)+1 {
			continue
		}
		if b, ok := t.brandFor(f, p); ok && b.Earns() == 0 {
			continue
		}
		who = append(who, member{p, loyalty.Tier(rank - 1)})
	}
	sort.SliceStable(who, func(i, j int) bool {
		if who[i].tier != who[j].tier {
			return who[i].tier > who[j].tier
		}
		return who[i].p.ID < who[j].p.ID
	})
	var to string
	if fl.Cabin != nil {
		to = standingCabin(fl.Equipment, fl.Cabin.Compartments())
	}
	if to == "" {
		return
	}
	for _, m := range who {
		if _, err := t.DCS.UpgradeFor(ctx, key, m.p.ID, to, dcs.MoveStanding); err != nil {
			break // the cabin in front has no free seat
		}
		t.loyMu.Lock()
		if t.upgrades == nil {
			t.upgrades = map[string]int{}
		}
		t.upgrades[m.tier.String()]++
		t.loyMu.Unlock()
	}
}

// Upgrades is the members whom the carrier moved into a higher cabin
// today, by tier.
func (t *Tenant) Upgrades() map[string]int {
	t.loyMu.Lock()
	defer t.loyMu.Unlock()
	out := make(map[string]int, len(t.upgrades))
	for k, v := range t.upgrades {
		out[k] = v
	}
	return out
}

// ResetUpgrades forgets the day's count, when a new day begins.
func (t *Tenant) ResetUpgrades() {
	t.loyMu.Lock()
	t.upgrades = nil
	t.loyMu.Unlock()
}
