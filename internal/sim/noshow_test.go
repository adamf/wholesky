package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// inClass puts each flight of a booking in a class. A fare in Y has a
// refund as the tariff files it, and a fare in K has none.
func inClass(rec *pnr.PNR, class string) *pnr.PNR {
	for i := range rec.Segments {
		rec.Segments[i].Class = class
	}
	return rec
}

// flyWith has a carrier's airport open a flight from its name list, which
// must have the passengers listed, each with a ticket. It checks in each
// party that comes, has each of those passengers who boards walk on, and
// closes the door. The test says who comes and who boards: the counter's
// own draw and the gate's are not asked.
func flyWith(ctx context.Context, t *testing.T, tn *host.Tenant, f world.Flight, day time.Time, listed int, comes, boards func(p *dcs.Passenger) bool) dcs.Key {
	t.Helper()
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	if err := tn.SendPNL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	within(t, "the airport does not have the name list of "+key.Flight, func() bool {
		fl, err := tn.DCS.Flight(key)
		if err != nil {
			return false
		}
		ticketed := 0
		for _, p := range fl.Passengers {
			if p.Ticket != "" {
				ticketed++
			}
		}
		return fl.Complete && ticketed == listed
	})
	fl, _ := tn.DCS.Flight(key)
	seen := map[string]bool{}
	for _, p := range fl.Passengers {
		if seen[p.Party] || !comes(p) {
			continue
		}
		seen[p.Party] = true
		acc, err := tn.DCS.Accept(ctx, key, dcs.AcceptRequest{Locator: p.Locator, Surname: p.Surname})
		if err != nil {
			t.Fatalf("check-in of %s: %v", p.Locator, err)
		}
		tn.OnAccept(ctx, acc)
	}
	fl, _ = tn.DCS.Flight(key)
	for _, p := range fl.Passengers {
		if p.Status == dcs.StatusAccepted && boards(p) {
			if _, err := tn.DCS.Board(ctx, key, p.ID); err != nil {
				t.Fatalf("the gate, %s of %s: %v", p.Given, p.Locator, err)
			}
		}
	}
	if err := tn.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	return key
}

// listedOn is the passengers of a booking that a flight's airport has on
// its list, by their place there.
func listedOn(t *testing.T, tn *host.Tenant, key dcs.Key, locator string) map[dcs.Status]int {
	t.Helper()
	fl, err := tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	out := map[dcs.Status]int{}
	for _, p := range fl.Passengers {
		if p.Locator == locator {
			out[p.Status]++
		}
	}
	return out
}

// lhAfter is LH0950, which LH flies from XBB to XCC at 13:00: a flight of
// another carrier after BA0100.
var lhAfter = world.Flight{Carrier: "LH", Number: "0950", From: "XBB", To: "XCC", DepMin: 780, ArrMin: 840, BlockMin: 60, Seats: 10, KM: 300}

// bookNoShowDay puts 7 bookings in BA's book. Each passenger paid 150
// dollars for each flight, and each has a BA ticket with a coupon for each
// flight. BA0100 flies XAA to XBB at 10:00, and BA0600 flies on from XBB to
// XCC at 12:40.
//
//	PAX001  2 in K  BA0100 and BA0600   no refund
//	PAX002  1 in Y  BA0100 and BA0600   the fare has a refund
//	PAX003  3 in K  BA0100 and BA0600
//	PAX004  1 in K  BA0100
//	PAX005  1 in K  BA0100 and BA0600   a distribution system holds it
//	PAX006  1 in K  BA0100 and LH0950   LH has its copy as LHX006
//	PAX007  2 in K  BA0100 and BA0600
//
// BA0100 has 11 passengers and BA0600 has 9. LH0950 has 1.
//
// The ledger has the 21 coupons, 315,000 cents. The coupon that LH flies
// is on LH's leg less the interline service charge of 9 per cent, 1,350,
// which BA keeps and which is on no leg: the legs have 313,650.
func bookNoShowDay(ctx context.Context, t *testing.T, s *Sim, by map[string]world.Flight) {
	t.Helper()
	ba, lh, day := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate
	first, on := by["BA0100"], by["BA0600"]
	recs := []*pnr.PNR{
		inClass(preDay(1, "TWO", 2, day, "direct", first, on), "K"),
		preDay(2, "FLEX", 1, day, "direct", first, on),
		inClass(preDay(3, "THREE", 3, day, "ota", first, on), "K"),
		inClass(preDay(4, "SHORT", 1, day, "ota", first), "K"),
		inClass(preDay(5, "THEIRS", 1, day, "typeb", first, on), "K"),
		inClass(preDay(6, "PARTNER", 1, day, "direct", first, by["LH0950"]), "K"),
		inClass(preDay(7, "CAME", 2, day, "tmc", first, on), "K"),
	}
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	// LH's copy of the booking that it flies a part of, as BA's request
	// for the seat made it.
	theirs := inClass(preDay(6, "PARTNER", 1, day, "typeb", by["LH0950"]), "K")
	theirs.RecordLocator, theirs.Origin.Party = "LHX006", "BA"
	theirs.Locators = []pnr.ExternalLocator{{Owner: "BA", Value: "PAX006"}}
	if err := lh.Store.LoadPNRs(ctx, []*pnr.PNR{theirs}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := lh.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if a, b, c := soldOn(ba, first, day), soldOn(ba, on, day), soldOn(lh, by["LH0950"], day); a != 11 || b != 9 || c != 1 {
		t.Fatalf("BA0100, BA0600 and LH0950 have %d, %d and %d seats sold, want 11, 9 and 1", a, b, c)
	}
	if got := s.Ledger.Total(); got != 313650 {
		t.Fatalf("the ledger has %d cents on its legs, want 313650: 21 coupons of 150 dollars, less the 1350 that BA keeps of the coupon that LH flies", got)
	}
}

// BA0100 leaves without 7 of its 11 passengers. The book is that of
// bookNoShowDay, and the airport of BA0600 has its name list already.
//
//   - The 2 of PAX001 do not check in. Their fare has no refund. BA
//     cancels BA0600 for them and the 2 seats go back to sale. The 2
//     coupons of each ticket are suspended (S): BA keeps 4 coupons of
//     15,000 cents, 60,000.
//   - The 1 of PAX002 does not check in. The fare is in Y and has a
//     refund: BA cancels BA0600, 1 seat goes back to sale, and the 2
//     coupons are refunded (R), 30,000 cents on the line refunds.
//   - The 3 of PAX003 check in, and 1 of them does not come to the gate.
//     The party came in part: BA0600 stands for the 3. The coupon of the 1
//     for BA0100 is suspended: 15,000 kept.
//   - The 1 of PAX004 does not check in and has no later flight: 15,000
//     kept.
//   - The 1 of PAX005 does not check in. A distribution system holds the
//     booking, and BA changes nothing: 1 passenger elsewhere.
//   - The 1 of PAX006 does not check in, and LH flies the later flight.
//     BA cancels LH0950 in its record and tells LH, which gives its seat
//     back. Both coupons are suspended: 30,000 kept.
//   - The 2 of PAX007 fly.
//
// So 6 passengers of 5 bookings did not come, 3 later flights are
// cancelled, 3 seats of BA's own are for sale again, 1 message went to
// another carrier, BA keeps 120,000 cents and pays 30,000 back, and 1
// passenger is elsewhere. BA0600 has 6 seats sold of the 9.
//
// The airport of BA0600 had the 9 on its list. BA sends it an amended
// list: the 2 of PAX001 and the 1 of PAX002 are deleted.
//
// BA's scorecard at 11:00 has the 11 fares of BA0100 as revenue, 165,000
// cents, as before: a fare that BA keeps stays where it was counted. It
// also has 743 of the 1,350 that BA keeps of the coupon that LH flies:
// BA's own flights have 300,000 cents of fares, and the 165,000 of BA0100
// are 55 per cent of them. Its
// refunds are the 30,000. The legs of the ledger have the 313,650 that
// they had.
func TestAPassengerWhoDoesNotComeLosesTheLaterFlights(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "", lhAfter)
	ba, lh, day, first, on := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate, by["BA0100"], by["BA0600"]
	bookNoShowDay(ctx, t, s, by)
	w := seatWorld{s}
	if got := ba.NoShowPolicy(); got != host.NoShowCancels {
		t.Fatalf("BA's policy is %q before anybody set one, want %q", got, host.NoShowCancels)
	}
	// The airport of the later flight has its list before BA0100 leaves.
	onward := dcs.Key{Flight: "BA0600", Date: strings.ToUpper(day.Format("02Jan")), Board: on.From}
	if err := ba.SendPNL(ctx, on, day); err != nil {
		t.Fatal(err)
	}
	within(t, "the airport does not have the name list of BA0600", func() bool {
		fl, err := ba.DCS.Flight(onward)
		return err == nil && fl.Complete && len(fl.Passengers) == 9
	})

	comes := func(p *dcs.Passenger) bool { return p.Locator == "PAX003" || p.Locator == "PAX007" }
	// The last of the 3 of PAX003 does not come to the gate.
	boards := func(p *dcs.Passenger) bool { return !(p.Locator == "PAX003" && p.Given == "CMS") }
	key := flyWith(ctx, t, ba, first, day, 11, comes, boards)
	if fl, _ := ba.DCS.Flight(key); fl.Counts().Boarded != 4 {
		t.Fatalf("BA0100 left with %d on board, want 4: %+v", fl.Counts().Boarded, fl.Counts())
	}

	want := host.NoShowCounts{Passengers: 6, Bookings: 5, Cancelled: 3, Seats: 3, Told: 1, Kept: 120000, Refunded: 30000, Elsewhere: 1}
	if got := ba.NoShows(); got != want {
		t.Fatalf("BA's count of the passengers who did not come is %+v\nwant %+v", got, want)
	}
	// The world was told of each booking before it changed: a changed
	// record that the ledger hears of for the first time is no new sale.
	for _, loc := range []string{"PAX001", "PAX002", "PAX003", "PAX004", "PAX006"} {
		if _, known := s.ledgerSeen.Load(loc); !known {
			t.Errorf("the ledger was not told that %s is a booking that it has counted", loc)
		}
	}
	for loc, want := range map[string]string{
		"PAX001": "BA0100 S+BA0600 S, BA0100 S+BA0600 S",
		"PAX002": "BA0100 R+BA0600 R",
		"PAX003": "BA0100 F+BA0600 O, BA0100 F+BA0600 O, BA0100 S+BA0600 O",
		"PAX004": "BA0100 S",
		"PAX005": "BA0100 O+BA0600 O",
		"PAX006": "BA0100 S+LH0950 S",
		"PAX007": "BA0100 F+BA0600 O, BA0100 F+BA0600 O",
	} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("%s holds the tickets %q, want %q", loc, got, want)
		}
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	for loc, want := range map[string]string{
		"PAX001": "BA0100/" + wire + " HK2",
		"PAX002": "BA0100/" + wire + " HK1",
		"PAX003": "BA0100/" + wire + " HK3 BA0600/" + wire + " HK3",
		"PAX005": "BA0100/" + wire + " HK1 BA0600/" + wire + " HK1",
		"PAX006": "BA0100/" + wire + " HK1",
	} {
		if got := holds(t, ba, loc); got != want {
			t.Errorf("%s holds %q, want %q", loc, got, want)
		}
	}
	if got := soldOn(ba, on, day); got != 6 {
		t.Errorf("BA0600 has %d seats sold, want 6: the 9 less the 3 that came back", got)
	}
	// LH hears, and its seat is for sale again.
	within(t, "LH did not give back the seat of the passenger who did not come for BA0100", func() bool {
		return soldOn(lh, by["LH0950"], day) == 0 && holds(t, lh, "LHX006") == ""
	})
	// The airport of BA0600 has the amended list.
	within(t, "the airport of BA0600 did not hear that 3 passengers are off its list", func() bool {
		return listedOn(t, ba, onward, "PAX001")[dcs.StatusDeleted] == 2 && listedOn(t, ba, onward, "PAX002")[dcs.StatusDeleted] == 1
	})
	for _, loc := range []string{"PAX003", "PAX005", "PAX007"} {
		if got := listedOn(t, ba, onward, loc); got[dcs.StatusDeleted] != 0 || got[dcs.StatusListed] == 0 {
			t.Errorf("the airport of BA0600 has %s as %v, want each of its passengers listed", loc, got)
		}
	}

	// The scorecard and the list that a seat reads.
	sc := w.scoreAt("BA", 660)
	if sc.Revenue-sc.Ancillary != 165743 {
		t.Errorf("BA's fares at 11:00 are %d cents, want 165743: the 11 fares of BA0100, kept or not, and 55 per cent of the 1350 kept of LH's coupon", sc.Revenue-sc.Ancillary)
	}
	if sc.Costs["refunds"] != 30000 {
		t.Errorf("BA's refunds are %d cents, want 30000: the 2 coupons of the fare that has a refund", sc.Costs["refunds"])
	}
	if got, want := sc.NoShows, (airline.NoShows{Policy: host.NoShowCancels, Passengers: 6, Bookings: 5, Cancelled: 3, Seats: 3, Told: 1, Kept: 120000, Refunded: 30000, Elsewhere: 1}); got != want {
		t.Errorf("the scorecard has the passengers who did not come as %+v\nwant %+v", got, want)
	}
	v, ok := w.Reaccommodation("BA", "", "")
	if !ok {
		t.Fatal("BA has no list of its passengers")
	}
	if got := v.(reaccomView).NoShows; got.Policy != host.NoShowCancels || strings.Join(got.Policies, ", ") != "cancel the rest, keep the rest" || got.NoShowCounts != want {
		t.Errorf("the list that a seat reads has %+v", got)
	}
	if got := s.Ledger.Total(); got != 313650 {
		t.Errorf("the ledger has %d cents, want the 313650 that it had", got)
	}
	// A new day starts the count again, and the policy stands.
	ba.NewDay()
	if got := ba.NoShows(); got != (host.NoShowCounts{}) {
		t.Errorf("after midnight the count is %+v, want none", got)
	}
}

// The carrier's choice is a lever. BA sets "keep the rest". The 2 of
// PAX001 do not come for BA0100: their coupons for it are suspended, and
// BA keeps those 2 fares, 30,000 cents. BA0600 stands, with its 9 seats
// sold, and the coupons for it are open. The 1 of PAX002 has the fare of
// BA0100 back, 15,000, and keeps BA0600 too.
//
// The lever says what the policy is now, and refuses a policy that is
// none of the 2. A seat sets "cancel the rest" again. The seat pulls the
// lever and reads the figures through the world's own server, as a page
// and a model do.
func TestACarrierKeepsTheLaterFlightsOfANoShowWhenItSaysSo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "", lhAfter)
	ba, day, first, on := s.Tenants["BA"], s.BookingDate, by["BA0100"], by["BA0600"]
	bookNoShowDay(ctx, t, s, by)
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take("BA", "a seat")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body, into any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rd = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == 200 && into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body.String())
			}
		}
		return rec.Code, rec.Body.String()
	}
	lever := func(policy string) (int, string) {
		return call("POST", "/carrier/BA/act", airline.Action{Kind: "noshow", Policy: policy}, nil)
	}
	if code, said := lever("keep some"); code != 400 || !strings.Contains(said, `no such policy \"keep some\": cancel the rest, keep the rest`) {
		t.Fatalf("a policy that is none of the 2: %d %s, want a refusal with the choices", code, said)
	}
	if code, said := lever("Keep the rest"); code != 200 || !strings.Contains(said, `the policy is \"keep the rest\"`) || ba.NoShowPolicy() != host.NoShowKeeps {
		t.Fatalf("the lever answered %d %s, and the policy is %q", code, said, ba.NoShowPolicy())
	}
	comes := func(p *dcs.Passenger) bool { return p.Locator != "PAX001" && p.Locator != "PAX002" }
	flyWith(ctx, t, ba, first, day, 11, comes, func(*dcs.Passenger) bool { return true })
	want := host.NoShowCounts{Passengers: 3, Bookings: 2, Kept: 30000, Refunded: 15000}
	if got := ba.NoShows(); got != want {
		t.Errorf("BA's count is %+v\nwant %+v", got, want)
	}
	for loc, want := range map[string]string{"PAX001": "BA0100 S+BA0600 O, BA0100 S+BA0600 O", "PAX002": "BA0100 R+BA0600 O"} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("%s holds the tickets %q, want %q", loc, got, want)
		}
	}
	if got := soldOn(ba, on, day); got != 9 {
		t.Errorf("BA0600 has %d seats sold, want the 9 that it had", got)
	}
	// The 2 routes that a page and a model read.
	var list struct {
		Meaning string     `json:"meaning"`
		NoShows noShowView `json:"no_shows"`
	}
	if code, body := call("GET", "/carrier/BA/reaccom", nil, &list); code != 200 || list.NoShows.Policy != host.NoShowKeeps || len(list.NoShows.Policies) != 2 || list.NoShows.NoShowCounts != want {
		t.Errorf("the route of the passengers answered %d with %+v\n%s", code, list.NoShows, body)
	}
	if !strings.Contains(list.Meaning, "no_shows: A passenger who does not check in or does not come to the gate is a no-show when the flight leaves") || !strings.Contains(list.Meaning, "S suspended") {
		t.Errorf("the route of the passengers does not say what the figures mean: %s", list.Meaning)
	}
	var state struct {
		Score airline.Scorecard `json:"score"`
	}
	if code, body := call("GET", "/carrier/BA/state", nil, &state); code != 200 || state.Score.NoShows != (airline.NoShows{Policy: host.NoShowKeeps, Passengers: 3, Bookings: 2, Kept: 30000, Refunded: 15000}) || state.Score.Costs["refunds"] != 15000 {
		t.Errorf("the route of the carrier's state answered %d with %+v and refunds of %d\n%.300s", code, state.Score.NoShows, state.Score.Costs["refunds"], body)
	}
	if code, said := lever("cancel the rest"); code != 200 || !strings.Contains(said, `the policy is \"cancel the rest\"`) || ba.NoShowPolicy() != host.NoShowCancels {
		t.Errorf("the lever answered %d %s, and the policy is %q", code, said, ba.NoShowPolicy())
	}
}

// A later flight that has left is not cancelled, and a fare's brand says
// whether it has a refund. The clock is at 13:20: BA0600 left at 12:40.
// BA0100 was held, and its door closes now.
//
// The 2 of PAX001 did not come. BA0600 has left with their seats, and BA
// does not cancel it: no seat comes back. The coupons for BA0100 are
// suspended and the coupons for BA0600 stay open: 30,000 kept.
//
// PAX002 is in Y, which has a refund as filed, and its fare is of the
// brand BASIC, which has none: BA keeps the 15,000 of BA0100. PAX004 is in
// K, which has no refund as filed, and its fare is of the brand FLEX, which
// has one: BA pays the 15,000 back.
func TestALaterFlightThatHasLeftIsNotCancelledAndTheBrandSaysTheRefund(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "", lhAfter)
	ba, day, first, on := s.Tenants["BA"], s.BookingDate, by["BA0100"], by["BA0600"]
	bookNoShowDay(ctx, t, s, by)
	for loc, code := range map[string]string{"PAX002": "BASIC", "PAX004": "FLEX"} {
		rec, err := ba.Store.GetPNR(ctx, loc)
		if err != nil {
			t.Fatal(err)
		}
		rec.Segments[0].Brand = code
		if err := ba.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
			t.Fatal(err)
		}
	}
	s.clock.Sync(time.Now(), 800, 0)
	comes := func(p *dcs.Passenger) bool {
		return p.Locator != "PAX001" && p.Locator != "PAX002" && p.Locator != "PAX004"
	}
	flyWith(ctx, t, ba, first, day, 11, comes, func(*dcs.Passenger) bool { return true })
	want := host.NoShowCounts{Passengers: 4, Bookings: 3, Kept: 45000, Refunded: 15000}
	if got := ba.NoShows(); got != want {
		t.Errorf("BA's count is %+v\nwant %+v", got, want)
	}
	for loc, want := range map[string]string{"PAX001": "BA0100 S+BA0600 O, BA0100 S+BA0600 O", "PAX002": "BA0100 S+BA0600 O", "PAX004": "BA0100 R"} {
		if got := documents(t, ba, loc); got != want {
			t.Errorf("%s holds the tickets %q, want %q", loc, got, want)
		}
	}
	if got := soldOn(ba, on, day); got != 9 {
		t.Errorf("BA0600 has %d seats sold, want the 9 that it left with", got)
	}
}

// A party that stays away from the first flight of its booking is not at
// the airport of the second. The counter of each flight has its own draw
// for a party. The test reads the draws and takes 2 bookings of 1
// passenger on BA0100 and BA0600: one that the draw of BA0100 has staying
// away and the draw of BA0600 has coming, and one that comes for both.
//
// The counter of BA0600 has its waves before BA0100 leaves, as a counter
// that opens 150 minutes before its flight does for a connection of 2
// hours. It accepts the second passenger and not the first. Until 25
// December 2026 it accepted both, and the first boarded BA0600.
//
// BA0100 then has its own waves and leaves without the first passenger,
// who loses BA0600: the airport of BA0600 has the passenger deleted from
// its list, and the 1 seat is for sale again.
func TestAPartyThatStaysAwayFromItsFirstFlightIsNotAtTheSecond(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "", lhAfter)
	ba, day, first, on := s.Tenants["BA"], s.BookingDate, by["BA0100"], by["BA0600"]
	away, both := 0, 0
	for n := 1; n < 1000 && (away == 0 || both == 0); n++ {
		loc := fmt.Sprintf("PAX%03d", n)
		a, b := host.StaysAway(loc, "PARTY", "K", first, day), host.StaysAway(loc, "PARTY", "K", on, day)
		switch {
		case a && !b && away == 0:
			away = n
		case !a && !b && both == 0:
			both = n
		}
	}
	if away == 0 || both == 0 {
		t.Fatalf("no booking of the first 999 has the draws that the test needs: %d and %d", away, both)
	}
	recs := []*pnr.PNR{inClass(preDay(away, "PARTY", 1, day, "direct", first, on), "K"), inClass(preDay(both, "PARTY", 1, day, "direct", first, on), "K")}
	for i, rec := range recs {
		s.Ledger.Load(priced(ticketed(rec, s.accountingCode("BA"), i+1), 15000))
	}
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	stays, flies := recs[0].RecordLocator, recs[1].RecordLocator
	keyOf := func(f world.Flight) dcs.Key {
		return dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	}
	for _, f := range []world.Flight{first, on} {
		if err := ba.SendPNL(ctx, f, day); err != nil {
			t.Fatal(err)
		}
		within(t, "the airport does not have the name list of "+f.Carrier+f.Number, func() bool {
			fl, err := ba.DCS.Flight(keyOf(f))
			return err == nil && fl.Complete && len(fl.Passengers) == 2
		})
	}
	waves := func(f world.Flight) {
		t.Helper()
		for _, out := range []int{150, 120, 90, 60, 46} {
			if err := ba.CheckIn(ctx, f, day, out); err != nil {
				t.Fatal(err)
			}
		}
	}
	waves(on)
	if got := listedOn(t, ba, keyOf(on), stays); got[dcs.StatusListed] != 1 {
		t.Fatalf("the counter of BA0600 has the passenger who stays away from BA0100 as %v, want listed and not accepted", got)
	}
	if got := listedOn(t, ba, keyOf(on), flies); got[dcs.StatusAccepted] != 1 {
		t.Fatalf("the counter of BA0600 has the passenger who comes for both flights as %v, want accepted", got)
	}
	waves(first)
	if err := ba.CloseCheckIn(ctx, first, day); err != nil {
		t.Fatal(err)
	}
	// The gate's own draw can keep the passenger who came off the flight:
	// the test boards that passenger.
	fl, _ := ba.DCS.Flight(keyOf(first))
	for _, p := range fl.Passengers {
		if p.Status == dcs.StatusAccepted {
			if _, err := ba.DCS.Board(ctx, keyOf(first), p.ID); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := ba.Close(ctx, first, day); err != nil {
		t.Fatal(err)
	}
	if got, want := ba.NoShows(), (host.NoShowCounts{Passengers: 1, Bookings: 1, Cancelled: 1, Seats: 1, Kept: 30000}); got != want {
		t.Fatalf("BA's count is %+v\nwant %+v", got, want)
	}
	within(t, "the airport of BA0600 did not hear that the passenger is off its list", func() bool {
		return listedOn(t, ba, keyOf(on), stays)[dcs.StatusDeleted] == 1
	})
	if got := soldOn(ba, on, day); got != 1 {
		t.Errorf("BA0600 has %d seats sold, want 1", got)
	}
}
