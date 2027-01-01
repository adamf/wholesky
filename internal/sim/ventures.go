package sim

import (
	"net/http"
	"sort"
	"time"

	"encoding/json"

	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/world"
)

// Joint ventures share what their routes earn. Each venture's parties
// put the revenue of the flights they fly on its routes into a pool, and
// each takes out its share of the seats flown there (internal/laws, the
// pool of a joint venture).
// A party that sold more than its share of the seats pays the others
// the difference, so none of them gains by taking a passenger from
// another. The scorecard shows what a carrier received or paid.

// ventureView is one venture's pool, for the instruments.
type ventureView struct {
	partners.JointVenture
	// Pool is what its routes earned, in cents, and Shares what each
	// party received (or, below nothing, paid).
	Pool   int64            `json:"pool"`
	Shares map[string]int64 `json:"shares"`
	// Agreement is the rule by which the venture divides its pool, in
	// words.
	Agreement string `json:"agreement"`
}

// agreementOf is the rule by which a venture divides its pool. No free
// page gives the rule of a venture (docs/research/shared-money.md,
// section 5), so each venture of the world divides by the capacity that
// its partners flew, which is the model's estimate. A venture with
// another rule gets another laws.Agreement here.
func agreementOf(partners.JointVenture) laws.Agreement { return laws.ByCapacityFlown }

// notCancelled says that a flight of the day is not cancelled: the carrier's
// systems have heard no cancellation of it, and the plan of the day has
// none. At the close of the day each such flight has left. Through the
// day the scorecard takes the part of the pool that the day has earned.
func (s *Sim) notCancelled(f world.Flight) bool {
	if t := s.Tenants[f.Carrier]; t != nil && !s.External(f.Carrier) && t.Cancelled(f, s.dateOf(f.Carrier)) {
		return false
	}
	return !s.fateOf(f).Cancelled
}

// pooled is what each carrier received from the joint ventures it is in,
// in cents, and each venture's pool. It is worked out again every ten
// seconds at most.
func (s *Sim) pooled() (map[string]int64, []ventureView) {
	if s.commerce == nil || s.commerce.partners == nil {
		return nil, nil
	}
	s.commerce.poolMu.Lock()
	defer s.commerce.poolMu.Unlock()
	if s.commerce.poolAt.After(time.Now().Add(-10*time.Second)) && s.commerce.pool != nil {
		return s.commerce.pool, s.commerce.pools
	}
	out := map[string]int64{}
	var views []ventureView
	for _, v := range s.commerce.partners.Ventures() {
		// The pool asks the machine of a share (internal/laws, share.go).
		// A flight that is cancelled flew no seat and earned no coupon: it
		// adds nothing to its carrier's part. Until 31 December 2026 the
		// pool counted the seats and the fares of each flight of the day,
		// and a partner that cancelled a flight kept its full part.
		pool := laws.NewPool(v.Name, agreementOf(v))
		for _, code := range v.Parties {
			for _, f := range s.flying(code) {
				from, to := s.airports[f.From], s.airports[f.To]
				var fromRegion, toRegion string
				if s.econ != nil {
					fromRegion, toRegion = s.econ.region[f.From], s.econ.region[f.To]
				}
				if !v.Covers(fromRegion, from.Country, toRegion, to.Country) {
					continue
				}
				pool.Flight(code, s.notCancelled(f), f.Seats, f.KM, s.legRevenue(f))
			}
		}
		// A venture of which fewer than 2 partners fly today has no pool:
		// the machine refuses the division.
		if _, err := pool.Divide(); err != nil {
			continue
		}
		view := ventureView{JointVenture: v, Shares: pool.Payments, Pool: pool.Total(), Agreement: pool.Agreement.Name}
		for code, adj := range pool.Payments {
			out[code] += adj
		}
		views = append(views, view)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Pool > views[j].Pool })
	s.commerce.pool, s.commerce.pools, s.commerce.poolAt = out, views, time.Now()
	return out, views
}

// serveVentures is GET /ventures.json: each joint venture, its pool and
// what each party received from it.
func (s *Sim) serveVentures(w http.ResponseWriter, r *http.Request) {
	_, views := s.pooled()
	if views == nil {
		views = []ventureView{}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"ventures": views, //nolint:errcheck
		"note": "Money is in cents. A venture's pool is what its parties' flights earned on its routes. A party's share is its part of the seats flown there, and the figure is that less what it earned itself."})
}
