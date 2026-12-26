package host

import (
	"context"
	"testing"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/pnr"
)

var ba0600 = dcs.Key{Flight: "BA0600", Date: "26NOV", Board: "XBB"}

// airportOf gives a tenant a departure control that has BA0600 of 26
// November with the bookings named, each of 1 passenger, and accepts each.
func airportOf(t *testing.T, tn *Tenant, locators ...string) {
	t.Helper()
	ctx := context.Background()
	st := dcs.NewStation("BA")
	st.Fleet = dcs.DefaultFleet()
	st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "320", Dest: "XCC"}, true }
	g := pnl.Group{Dest: "XCC", Class: "Y", Count: len(locators)}
	for i, loc := range locators {
		g.Names = append(g.Names, pnl.Name{Party: 1, Surname: "SMITH", Givens: []string{"ANNMR"},
			Elements: []string{".L/" + loc, ".R/TKNE HK1 " + ticketNo(i+1).String() + "C2"}})
	}
	if _, err := st.ApplyNameList(ctx, &pnl.Message{Kind: pnl.KindPNL, Flight: "BA0600", Date: "26NOV", Board: "XBB", Part: 1, Final: true, Groups: []pnl.Group{g}}); err != nil {
		t.Fatal(err)
	}
	for _, loc := range locators {
		if _, err := st.Accept(ctx, ba0600, dcs.AcceptRequest{Locator: loc, Surname: "SMITH"}); err != nil {
			t.Fatal(err)
		}
	}
	tn.DCS = st
}

// placeAt is the place of a booking's passenger on BA0600.
func placeAt(t *testing.T, tn *Tenant, locator string) dcs.Status {
	t.Helper()
	fl, err := tn.DCS.Flight(ba0600)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range fl.Passengers {
		if p.Locator == locator {
			return p.Status
		}
	}
	return ""
}

// setCoupon gives a coupon of a booking's first ticket a status.
func setCoupon(t *testing.T, tn *Tenant, locator string, coupon int, s pnr.CouponStatus) {
	t.Helper()
	ctx := context.Background()
	rec, err := tn.Store.GetPNR(ctx, locator)
	if err != nil {
		t.Fatal(err)
	}
	rec.Tickets[0].Coupons[coupon-1].Status = s
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
}

// A party that asks for the money back for a flight is taken off that
// flight first. Each booking is 1 passenger on BA0100 and on BA0600, with
// coupon 1 and coupon 2, and gives BA0600 back.
//
//   - TAKE01 is accepted on BA0600, and its coupon 2 is checked in: the
//     passenger is offloaded and the coupon is open again. OTHER1, which
//     is accepted on the same flight, stays accepted.
//   - PRIOR1 flew BA0100 before: the flown coupon 1 is not of the flight
//     that it gives back, and the party is taken off BA0600.
//   - FLOWN1 has flown BA0600, and the airport has let the flight go: the
//     party cannot give it back.
//   - THEIR1 has its coupon 2 under another carrier's airport control: it
//     cannot give the flight back.
//   - A booking that the book does not have gives nothing back.
func TestAPartyIsTakenOffTheFlightThatItGivesBack(t *testing.T) {
	tn, _ := couponTenant(t)
	ctx := context.Background()
	for i, loc := range []string{"TAKE01", "OTHER1", "PRIOR1", "FLOWN1", "THEIR1"} {
		booked(t, tn, loc, i+1, "ANN")
	}
	airportOf(t, tn, "TAKE01", "OTHER1", "PRIOR1")
	setCoupon(t, tn, "TAKE01", 2, pnr.CouponCheckedIn)
	setCoupon(t, tn, "PRIOR1", 1, pnr.CouponFlown)
	setCoupon(t, tn, "FLOWN1", 2, pnr.CouponFlown)
	setCoupon(t, tn, "THEIR1", 2, pnr.CouponAirport)
	for loc, want := range map[string]bool{"TAKE01": true, "PRIOR1": true, "FLOWN1": false, "THEIR1": false, "NOSUCH": false} {
		if got := tn.takeOff(ctx, loc, []int{2}); got != want {
			t.Errorf("%s gives BA0600 back: %v, want %v", loc, got, want)
		}
	}
	for loc, want := range map[string]dcs.Status{"TAKE01": dcs.StatusOffloaded, "OTHER1": dcs.StatusAccepted, "PRIOR1": dcs.StatusOffloaded} {
		if got := placeAt(t, tn, loc); got != want {
			t.Errorf("the airport of BA0600 has %s as %s, want %s", loc, got, want)
		}
	}
	for loc, want := range map[string]string{"TAKE01": "OO", "OTHER1": "OO", "PRIOR1": "FO", "FLOWN1": "OF", "THEIR1": "OA"} {
		if got, _ := statuses(t, tn, loc); got != want {
			t.Errorf("%s has the coupons %q, want %q", loc, got, want)
		}
	}
}

// The airport's own word decides where the coupon does not say. A carrier
// that changes no coupon has an open coupon for a passenger who is on
// board. The door of BA0600 has closed with the passenger of BOARD1 on it:
// the party cannot give the flight back. NOLIST gives back BA0100, which
// the airport does not have under control yet, and BA0600, whose list does
// not have it. LATER1 is on the list and not accepted. Each gives the
// flight back, and nobody is offloaded. A
// booking on another carrier's flight is not asked at this airport.
func TestTheAirportSaysWhetherAPartyCanGiveAFlightBack(t *testing.T) {
	tn, _ := couponTenant(t)
	ctx := context.Background()
	tn.SetCoupons(CouponsNever)
	for i, loc := range []string{"BOARD1", "LATER1", "NOLIST", "OTHERS"} {
		booked(t, tn, loc, i+1, "ANN")
	}
	rec, err := tn.Store.GetPNR(ctx, "OTHERS")
	if err != nil {
		t.Fatal(err)
	}
	rec.Segments[1].Carrier, rec.Segments[1].FlightNum = "LH", "0950"
	if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
		t.Fatal(err)
	}
	if !tn.takeOff(ctx, "OTHERS", []int{2}) {
		t.Error("a booking on another carrier's flight with an open coupon cannot give the flight back, want that it can")
	}
	airportOf(t, tn, "BOARD1")
	// The airport has BA0600 and not BA0100.
	if !tn.takeOff(ctx, "NOLIST", []int{1}) || !tn.takeOff(ctx, "NOLIST", []int{2}) {
		t.Error("a booking on a flight that the airport does not have, or that is not on the flight's list, cannot give the flight back; want that it can")
	}
	// LATER1 comes on the list after check-in has taken BOARD1.
	add := &pnl.Message{Kind: pnl.KindADL, Flight: "BA0600", Date: "26NOV", Board: "XBB", Part: 1, Final: true, Groups: []pnl.Group{{Dest: "XCC", Class: "Y", Count: 2,
		Sections: []pnl.Section{{Change: pnl.ChangeADD, Names: []pnl.Name{{Party: 1, Surname: "SMITH", Givens: []string{"ANNMR"}, Elements: []string{".L/LATER1"}}}}}}}}
	if _, err := tn.DCS.ApplyNameList(ctx, add); err != nil {
		t.Fatal(err)
	}
	if !tn.takeOff(ctx, "LATER1", []int{2}) || placeAt(t, tn, "LATER1") != dcs.StatusListed {
		t.Errorf("a passenger who is on the list and not accepted: the place is %s, want listed and the flight given back", placeAt(t, tn, "LATER1"))
	}
	fl, _ := tn.DCS.Flight(ba0600)
	for _, p := range fl.Passengers {
		if p.Locator == "BOARD1" {
			if _, err := tn.DCS.Board(ctx, ba0600, p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := tn.DCS.CloseFlight(ctx, ba0600, dcs.CloseOptions{Force: true}); err != nil {
		t.Fatal(err)
	}
	if tn.takeOff(ctx, "BOARD1", []int{2}) || placeAt(t, tn, "BOARD1") != dcs.StatusBoarded {
		t.Errorf("a passenger who left on the flight gives it back, or is %s; want boarded and no flight given back", placeAt(t, tn, "BOARD1"))
	}
}
