package sim

import "math"

// What a carrier pays the regional carriers that fly for it.
//
// With Options.Regionals set to RegionalsMainline a carrier has the
// flights that regional carriers fly for it (world.FoldRegionals). It
// keeps the fares. The scorecard charges it for those flights as a
// capacity purchase agreement does.
//
// The carrier pays 4 costs itself, on its own lines and with no margin:
// the fuel, the airports, the airspace and the handler at the gate.
// SkyWest's annual report for 2023 says that its partners pay for or
// reimburse the fuel, which is "passed through" to them. Republic's
// report for 2015 says that it is "generally reimbursed" for the landing
// fees, and its report for 2012 says that its partners supply the fuel
// "directly".
//
// The carrier pays the operator a fee for the rest: the operator's crews
// at the operator's own agreements, the maintenance of the operator's
// aircraft, and the rent or the ownership of those aircraft. SkyWest's
// report says that its partners pay "fixed rates" by the completed
// flights, the flight time and the number of aircraft under contract.
// The world has no rate card. Its fee is the operator's costs for the 3
// and a margin on top, on one line of the scorecard, "regional capacity
// purchase". United's income statement has a line of that name.
//
// The margin is the world's number, taken from the one agreement found
// that states its own. ExpressJet's annual report for 2003 says that its
// agreement with Continental has a formula "designed to provide" an
// operating margin of about 10 %, held between 8.5 and 11.5 %. An
// operating margin of 10 % makes the fee the costs divided by 0.9.
//
// The fee leaves out the incentives and the penalties that an agreement
// has for completed flights and for flights on time, and the regional
// carrier's own overheads. A regional carrier that is also a carrier of
// the world has no line for the fees that it earns.
//
// Sources: SkyWest, Inc., Form 10-K for 2023; Republic Airways Holdings,
// Form 10-K for 2012 and for 2015; ExpressJet Holdings, Form 10-K for
// 2003. All 4 are at sec.gov, and docs/known-defects.md has the links.

// regionalMargin is the operating margin that the fee gives an operator:
// ExpressJet's agreement with Continental, 2003.
const regionalMargin = 0.10

// regionalLine is the scorecard's line for the fee.
const regionalLine = "regional capacity purchase"

// capacityFee is the fee for an operator's costs, in cents: the costs,
// and the margin as a share of the fee.
func capacityFee(costs int64) int64 {
	if costs <= 0 {
		return 0
	}
	return int64(math.Round(float64(costs) / (1 - regionalMargin)))
}

// regionalAircraft is what the aircraft that other carriers fly for a
// carrier cost their operators for the share of the day that has passed,
// in cents: the rent of the leased ones, and the depreciation and the
// interest of the owned ones.
func (e *economy) regionalAircraft(carrier string, dayShare float64) int64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	var sum int64
	for _, ac := range e.regional[carrier] {
		sum += cents(ac.Rent * 12 / 365 * dayShare)
	}
	return sum
}
