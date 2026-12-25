package fill

import (
	"fmt"
	"strings"

	"github.com/adamf/jetway/pkg/pnr"
)

// AwardBasis is the fare basis code of an award in a class: the class
// and AWD. The code is the world's own.
func AwardBasis(class string) string { return class + "AWD" }

// awardRecord makes a record that the fill wrote into the record of an
// award. It has no fare: each passenger's price and each coupon are 0.
// Its segments are in the class that the seats are counted in, with the
// fare basis code of an award and no brand. The member's request is FQTR,
// for a redemption, in place of FQTV, and a remark has the miles that
// each passenger's seat cost.
func awardRecord(rec *pnr.PNR, class string, miles int64) {
	basis := AwardBasis(class)
	for i := range rec.Segments {
		rec.Segments[i].Class, rec.Segments[i].FareBasis, rec.Segments[i].Brand = class, basis, ""
	}
	pr := &pnr.Pricing{Currency: "USD", PricedAt: rec.CreatedAt}
	for _, p := range rec.Passengers {
		pp := pnr.PassengerPricing{Ref: p.Ref, Type: "ADT"}
		for range rec.Segments {
			pp.Bases, pp.Segments = append(pp.Bases, basis), append(pp.Segments, 0)
		}
		pr.Passengers = append(pr.Passengers, pp)
	}
	rec.Pricing = pr
	for ti := range rec.Tickets {
		for ci := range rec.Tickets[ti].Coupons {
			rec.Tickets[ti].Coupons[ci].Amount, rec.Tickets[ti].Coupons[ci].Currency, rec.Tickets[ti].Coupons[ci].Baggage = "0.00", "USD", ""
		}
	}
	for i := range rec.SSRs {
		if rec.SSRs[i].Code == pnr.SSRFrequentFlyer {
			rec.SSRs[i].Code = pnr.SSRRedemption
		}
	}
	var remarks []pnr.Remark
	for _, r := range rec.Remarks {
		// The record was priced as a fare of the class first, and a class
		// that the tariff would not sell left a remark.
		if !strings.HasPrefix(r.Text, "FARE AS CHOSEN") {
			remarks = append(remarks, r)
		}
	}
	rec.Remarks = append(remarks, pnr.Remark{Text: fmt.Sprintf("AWARD %d MILES A PASSENGER", miles)})
}
