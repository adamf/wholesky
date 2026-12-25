package host

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/world"
)

// numberOf is the number of a member of United's programme with the tier
// given, as the name list has it: the 9 digits after the code.
func numberOf(t *testing.T, tier loyalty.Tier) string {
	t.Helper()
	for u := uint64(1); u < 5_000_000; u++ {
		if n := loyalty.Number("UA", u); loyalty.TierOf(n) == tier {
			return n[2:]
		}
	}
	t.Fatal("no such member in 5,000,000")
	return ""
}

// A member's number on the name list. The record FAM001 has 2
// passengers, and ANN is the member: the item has the number in the form
// of the name list, with ANN's name after a hyphen. The record SOLO01 has
// 1 passenger with an award: the request is FQTR, with no name.
func TestAMembersNumberOnTheNameList(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, Store: store.NewMem()}
	rec := func(locator, code string, names ...string) *pnr.PNR {
		r := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: "0100", Class: "K", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: len(names)}}}
		for i, n := range names {
			r.Passengers = append(r.Passengers, pnr.Passenger{Ref: i + 1, Surname: "HOME", Given: n, Title: "MS"})
		}
		r.SSRs = []pnr.SSR{pnr.FrequentFlyerSSR(code, "UA", pnr.FrequentFlyer{Carrier: "UA", Number: "000000123"}, 1)}
		return r
	}
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{rec("FAM001", pnr.SSRFrequentFlyer, "ANN", "BEA"), rec("SOLO01", pnr.SSRRedemption, "CAL")}, "fill"); err != nil {
		t.Fatal(err)
	}
	items, _, err := tn.nameItems(ctx, f, day)
	if err != nil || len(items) != 2 {
		t.Fatalf("%d items (%v), want 2", len(items), err)
	}
	if els := strings.Join(items["FAM001/HOME"].name.Elements, " | "); !strings.Contains(els, ".R/FQTV UA 000000123-1HOME/ANNMS") || strings.Contains(els, "FQTV HK") {
		t.Errorf("the item of the family has %q", els)
	}
	if els := strings.Join(items["SOLO01/HOME"].name.Elements, " | "); !strings.Contains(els, ".R/FQTR UA 000000123") || strings.Contains(els, "000000123-") {
		t.Errorf("the item of the award has %q", els)
	}
	// The airport reads the number from the list, for the passenger that
	// it names.
	n := items["FAM001/HOME"].name
	back, err := pnl.Parse(strings.Join(append([]string{"PNL", "UA0100/26NOV XAA PART1", "-XBB002K"}, append(pnl.NameLines(n), "ENDPNL")...), "\n"))
	if err != nil {
		t.Fatal(err)
	}
	st := dcs.NewStation("UA")
	fl, err := st.ApplyNameList(ctx, back)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range fl.Passengers {
		ff, ok := p.FrequentFlyer()
		if want := p.Given == "ANNMS"; ok != want || (want && (ff.Carrier != "UA" || ff.Number != "000000123")) {
			t.Errorf("%s/%s has the number %+v (%v)", p.Surname, p.Given, ff, ok)
		}
	}
}

// The rank of a member. A member of the carrier's own programme with no
// standing ranks 1, Silver 2, Gold 3 and Platinum 4. A passenger with no
// number ranks 0, and so does a member of another carrier's programme. A
// carrier that runs no programme ranks each passenger 0.
func TestTheRankOfAMember(t *testing.T) {
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, loyal: true}
	pax := func(text string) *dcs.Passenger {
		p := &dcs.Passenger{Surname: "X", Given: "Y"}
		if text != "" {
			p.SSRs = []dcs.SSR{{Code: "VGML"}, {Code: "FQTV", Text: text}}
		}
		return p
	}
	gold := numberOf(t, loyalty.Gold)
	for text, want := range map[string]int{
		"UA " + numberOf(t, loyalty.Member): 1, "UA " + numberOf(t, loyalty.Silver): 2, "UA " + gold: 3, "UA " + numberOf(t, loyalty.Platinum): 4,
		"": 0, "DL " + gold: 0,
	} {
		if got := tn.priority(nil, pax(text)); got != want {
			t.Errorf("a passenger with the number %q ranks %d, want %d", text, got, want)
		}
	}
	rec := &pnr.PNR{Passengers: []pnr.Passenger{{Ref: 1}, {Ref: 2, FrequentFlyer: []string{"UA" + gold}}, {Ref: 3, FrequentFlyer: []string{"DL:" + gold, "UA:" + numberOf(t, loyalty.Silver)}}, {Ref: 4}}}
	if got := tn.recordRank(rec); got != 3 {
		t.Errorf("a record with a Silver and a Gold member ranks %d, want 3", got)
	}
	if got := tn.recordRank(&pnr.PNR{Passengers: []pnr.Passenger{{Ref: 1}}}); got != 0 {
		t.Errorf("a record with no member ranks %d", got)
	}
	tn.loyal = false
	if got := tn.priority(nil, pax("UA "+gold)); got != 0 || tn.recordRank(rec) != 0 {
		t.Errorf("a carrier with no programme ranks a Gold member %d and the record %d", got, tn.recordRank(rec))
	}
}

// The order in which the bookings of a cancelled flight are moved. The
// flight has 5 bookings:
//
//   - FRONT in business, made last, of no member
//   - EARLY in class Y, made first, of no member
//   - LATER in class Y, made second, of a Gold member
//   - CHEAP in class M, made third, of a Platinum member
//   - PLAIN in class M, made fourth, of a member with no standing
//
// A carrier with no programme moves the cabins from the front, the
// higher fare first, and then the first booked: FRONT, EARLY, LATER,
// CHEAP, PLAIN. A carrier with a programme moves the business cabin
// first, and in the main cabin the higher tier first: FRONT, CHEAP,
// LATER, PLAIN, EARLY.
func TestTheOrderOfAReaccommodationWithMembers(t *testing.T) {
	at := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	rec := func(locator string, hours int, numbers ...string) *pnr.PNR {
		return &pnr.PNR{RecordLocator: locator, CreatedAt: at.Add(time.Duration(hours) * time.Hour), Passengers: []pnr.Passenger{{Ref: 1, FrequentFlyer: numbers}}}
	}
	recs := []*pnr.PNR{
		rec("FRONT", 9), rec("EARLY", 1), rec("LATER", 2, "UA:"+numberOf(t, loyalty.Gold)),
		rec("CHEAP", 3, "UA:"+numberOf(t, loyalty.Platinum)), rec("PLAIN", 4, "UA:"+numberOf(t, loyalty.Member)),
	}
	class := map[string]string{"FRONT": "J", "EARLY": "Y", "LATER": "Y", "CHEAP": "M", "PLAIN": "M"}
	order := func(loyal bool) string {
		tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, loyal: loyal}
		got := append([]*pnr.PNR{}, recs...)
		sort.SliceStable(got, func(i, j int) bool { return tn.callOrder(class)(got[i], got[j]) })
		var out []string
		for _, r := range got {
			out = append(out, r.RecordLocator)
		}
		return strings.Join(out, " ")
	}
	if got := order(false); got != "FRONT EARLY LATER CHEAP PLAIN" {
		t.Errorf("with no programme the order is %s", got)
	}
	if got := order(true); got != "FRONT CHEAP LATER PLAIN EARLY" {
		t.Errorf("with a programme the order is %s", got)
	}
}

// The upgrades when check-in closes. The aircraft has 1 seat in first,
// 4 in business and 6 in the main cabin. BIZP is a Platinum member who
// is booked in business and has seat 2A. Nobody is booked in first. 6
// passengers of the main cabin have checked in:
//
//   - PLAT is a Platinum member in the basic brand, which earns no miles:
//     not moved.
//   - GOLD is a Gold member: moved first, to 2C.
//   - SILV is a Silver member: moved second, to 3A.
//   - LAST is a Silver member who is after SILV on the list: moved
//     third, to 3C. Business is then full.
//   - MEMB is a member with no standing, and NONE is no member: not
//     moved.
//
// The seat in first stays empty: BIZP is not in the main cabin, and
// nobody else has standing. The carrier counts 1 upgrade of a Gold member
// and 2 of Silver members. A carrier with no programme moves nobody.
func TestTheUpgradesWhenCheckInCloses(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	key := flightKey(f, day)
	run := func(loyal bool) (*Tenant, *dcs.Flight) {
		st := dcs.NewStation("UA")
		st.Fleet = &dcs.FleetData{DefaultType: "SMALL", Types: map[string]*dcs.AircraftType{"SMALL": {
			Code: "SMALL", DOW: 1000, MZFW: 5000, MTOW: 6000, MLW: 5500, RefArm: 5, C: 100, K: 50, LEMAC: 4, MAC: 2, FwdMAC: 10, AftMAC: 90, FuelArm: 5,
			Cabin: dcs.CabinLayout{Sections: []dcs.Section{
				{Compartment: "F", FromRow: 1, ToRow: 1, Letters: "A"},
				{Compartment: "C", FromRow: 2, ToRow: 3, Letters: "AC"},
				{Compartment: "Y", FromRow: 4, ToRow: 6, Letters: "AC"},
			}},
			Compartments: []dcs.Compartment{{Name: "1", Max: 500, Arm: 4}},
			Zones:        []dcs.Zone{{Name: "OA", FromRow: 1, ToRow: 6, Arm: 5}},
		}}}
		st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "SMALL", Dest: "XBB"}, true }
		tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, DCS: st, loyal: loyal, brands: brand.Default,
			legBrand: map[string]map[string]string{brandKey(f): {"PPP001": "BASIC", "GGG002": "MAIN"}}}
		m, err := pnl.Parse(strings.Join([]string{
			"PNL", "UA0100/26NOV XAA PART1", "-XBB001C",
			"1BIZP/BEAMS .L/BBB000 .R/FQTV UA " + numberOf(t, loyalty.Platinum),
			"-XBB006Y",
			"1PLAT/PATMS .L/PPP001 .R/FQTV UA " + numberOf(t, loyalty.Platinum),
			"1GOLD/GUSMR .L/GGG002 .R/FQTV UA " + numberOf(t, loyalty.Gold),
			"1SILV/SIDMR .L/SSS003 .R/FQTV UA " + numberOf(t, loyalty.Silver),
			"1MEMB/MEGMS .L/MMM004 .R/FQTV UA " + numberOf(t, loyalty.Member),
			"1NONE/NEDMR .L/NNN005",
			"1LAST/LEAMS .L/LLL006 .R/FQTV UA " + numberOf(t, loyalty.Silver),
			"ENDPNL",
		}, "\n"))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.ApplyNameList(ctx, m); err != nil {
			t.Fatal(err)
		}
		for _, loc := range []string{"BBB000", "PPP001", "NNN005", "MMM004", "SSS003", "GGG002", "LLL006"} {
			if _, err := st.Accept(ctx, key, dcs.AcceptRequest{Locator: loc}); err != nil {
				t.Fatalf("%s: %v", loc, err)
			}
		}
		if _, _, err := st.CloseCheckIn(ctx, key); err != nil {
			t.Fatal(err)
		}
		tn.upgradeMembers(ctx, f, key)
		fl, err := st.Flight(key)
		if err != nil {
			t.Fatal(err)
		}
		return tn, fl
	}
	tn, fl := run(true)
	where := map[string]string{}
	for _, p := range fl.Passengers {
		where[p.Surname] = p.Compartment + "/" + p.UpgradedFrom
		if want := map[string]string{"BIZP": "2A", "GOLD": "2C", "SILV": "3A", "LAST": "3C"}[p.Surname]; want != "" && p.Seat != want {
			t.Errorf("%s has seat %s", p.Surname, p.Seat)
		}
	}
	for name, want := range map[string]string{"BIZP": "C/", "PLAT": "Y/", "GOLD": "C/Y", "SILV": "C/Y", "MEMB": "Y/", "NONE": "Y/", "LAST": "C/Y"} {
		if where[name] != want {
			t.Errorf("%s is in %q (the cabin, and the cabin booked when moved), want %q", name, where[name], want)
		}
	}
	if got := tn.Upgrades(); len(got) != 2 || got["gold"] != 1 || got["silver"] != 2 {
		t.Errorf("the carrier counts the upgrades %v, want 1 gold and 2 silver", got)
	}
	if free := fl.Cabin.Free("F"); free != 1 {
		t.Errorf("%d seats are free in first, want the 1", free)
	}
	tn.ResetUpgrades()
	if got := tn.Upgrades(); len(got) != 0 {
		t.Errorf("after the day is over the carrier counts %v", got)
	}
	tn, fl = run(false)
	for _, p := range fl.Passengers {
		if (p.Compartment != "Y" && p.Surname != "BIZP") || p.UpgradedFrom != "" {
			t.Errorf("a carrier with no programme moved %s to %s", p.Surname, p.Compartment)
		}
	}
	if got := tn.Upgrades(); len(got) != 0 {
		t.Errorf("a carrier with no programme counts %v", got)
	}
}
