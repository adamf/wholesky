package cabins

import (
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// The seats of each layout are the figures of the fleet tables that were
// read. A network carrier's Boeing 777-300ER has 4 cabins with 8, 52, 28
// and 216 seats, which is 304. Its Boeing 787-9 has 3 with 30, 21 and
// 234, which is 285. Its narrow-bodies and its regional jet have 2. A
// low-cost carrier has 1 cabin on a narrow-body and 2 on a wide-body. An
// ultra-low-cost carrier has 1 cabin on each type.
func TestTheLayoutsOfEachKindOfCarrier(t *testing.T) {
	want := map[equipment.Model]map[string]string{
		equipment.Network: {"AT7": "Y70", "E75": "C12Y64", "320": "C12Y138", "73H": "C16Y156", "321": "C20Y170", "789": "C30W21Y234", "77W": "F8C52W28Y216",
			"CNC": "Y9", "BE1": "Y19", "DHT": "Y19", "SF3": "Y34", "DH1": "Y37", "DH3": "Y50", "AT5": "Y48", "CR2": "Y50", "ER4": "Y50", "CR7": "C11Y59", "E70": "C6Y60", "E95": "C12Y88", "717": "C13Y93", "739": "C17Y161", "7M9": "C16Y177",
			"319": "C8Y120", "73G": "C12Y114", "E90": "C20Y80", "7M8": "C16Y150", "CR9": "C12Y64", "DH4": "W10Y68", "333": "C34W21Y227", "752": "C20Y179", "32Q": "C20Y176", "763": "C26W18Y172", "332": "C34W21Y168", "788": "C20W28Y186", "772": "C37W24Y212", "223": "C12Y118", "32N": "C12Y138", "359": "C40W40Y195", "744": "C67W32Y272"},
		equipment.LowCost: {"AT7": "Y70", "E75": "Y76", "320": "Y180", "73H": "Y175", "321": "Y220", "789": "C35Y340", "77W": "C40Y380",
			"CNC": "Y9", "BE1": "Y19", "DHT": "Y19", "SF3": "Y34", "DH1": "Y37", "DH3": "Y50", "AT5": "Y48", "CR2": "Y50", "ER4": "Y50", "CR7": "Y70", "E70": "Y72", "E95": "Y122", "717": "Y117", "739": "Y180", "7M9": "Y193",
			"319": "Y156", "73G": "Y137", "E90": "Y100", "7M8": "Y175", "CR9": "Y76", "DH4": "Y78", "333": "Y290", "752": "Y190", "32Q": "Y200", "763": "Y240", "332": "Y260", "788": "Y240", "772": "Y300", "223": "Y140", "32N": "Y186", "359": "Y315", "744": "Y400"},
		equipment.UltraLowCost: {"AT7": "Y70", "E75": "Y76", "320": "Y180", "73H": "Y189", "321": "Y230", "789": "Y290", "77W": "Y360",
			"CNC": "Y9", "BE1": "Y19", "DHT": "Y19", "SF3": "Y34", "DH1": "Y37", "DH3": "Y50", "AT5": "Y48", "CR2": "Y50", "ER4": "Y50", "CR7": "Y70", "E70": "Y72", "E95": "Y124", "717": "Y117", "739": "Y215", "7M9": "Y220",
			"319": "Y156", "73G": "Y137", "E90": "Y100", "7M8": "Y197", "CR9": "Y76", "DH4": "Y78", "333": "Y290", "752": "Y190", "32Q": "Y240", "763": "Y240", "332": "Y260", "788": "Y240", "772": "Y300", "223": "Y140", "32N": "Y186", "359": "Y315", "744": "Y400"},
	}
	totals := map[string]int{"C8Y120": 128, "C12Y114": 126, "C20Y80": 100, "C16Y150": 166, "W10Y68": 78, "C34W21Y227": 282, "C20Y179": 199, "C20Y176": 196, "C26W18Y172": 216, "C34W21Y168": 223, "C20W28Y186": 234, "C37W24Y212": 273, "C12Y118": 130, "C40W40Y195": 275, "C67W32Y272": 371, "C11Y59": 70, "C6Y60": 66, "C12Y88": 100, "C13Y93": 106, "C17Y161": 178, "C16Y177": 193, "F8C52W28Y216": 304, "C30W21Y234": 285, "C20Y170": 190, "C16Y156": 172, "C12Y138": 150, "C12Y64": 76, "C35Y340": 375}
	for model, types := range want {
		if got := len(Layouts(model)); got != len(types) {
			t.Errorf("%s has %d layouts, want %d", model, got, len(types))
		}
		for code, version := range types {
			l, ok := LayoutOf(model, code)
			if !ok || l.Version() != version {
				t.Errorf("%s %s is %q (%v), want %q", model, code, l.Version(), ok, version)
			}
			if n, known := totals[version]; known && l.Total() != n {
				t.Errorf("%s %s has %d seats, want %d", model, code, l.Total(), n)
			}
			if model == equipment.UltraLowCost && len(l.Seats) != 1 {
				t.Errorf("an ultra-low-cost carrier's %s has %d cabins, want 1", code, len(l.Seats))
			}
		}
	}
	// The map of a layout is a copy.
	l, _ := LayoutOf(equipment.Network, "320")
	l.Seats[Main] = 1
	if again, _ := LayoutOf(equipment.Network, "320"); again.Seats[Main] != 138 {
		t.Errorf("a change to a layout's copy changed the layout: %d main cabin seats", again.Seats[Main])
	}
	// United is a network carrier and Spirit an ultra-low-cost carrier. A
	// type with no layout has 1 cabin of the seats that the caller gives.
	// On and Total are by the kind of the carrier: United has American's
	// Boeing 787-9 there, and the Airbus A380 has no layout. At is by the
	// carrier: United has its own 787-9, with 48, 21 and 188 seats, and
	// the A380 of a network carrier of North America is Emirates'.
	if got := On("UA", "789", 290); !reflect.DeepEqual(got, map[string]int{"C": 30, "W": 21, "Y": 234}) || Total("UA", "789", 290) != 285 {
		t.Errorf("United's 787-9 is %v with %d seats", got, Total("UA", "789", 290))
	}
	if got := On("NK", "789", 290); !reflect.DeepEqual(got, map[string]int{"Y": 290}) {
		t.Errorf("Spirit's 787-9 is %v, want 1 cabin of 290", got)
	}
	if got := On("UA", "388", 500); !reflect.DeepEqual(got, map[string]int{"Y": 500}) || Total("UA", "388", 500) != 500 {
		t.Errorf("a type with no layout is %v, want 1 cabin of 500", got)
	}
	if v, n := versionAt("UA", "789"); v != "C48W21Y188" || n != 257 {
		t.Errorf("by carrier, United's 787-9 is %s with %d seats", v, n)
	}
	if _, n := versionAt("UA", "388"); n != 468 {
		t.Errorf("by carrier, United's A380 has %d seats, want Emirates' 468", n)
	}
	if got := len(Fleet("EK")); got != 45 {
		t.Errorf("Emirates has %d layouts, want 45: the 39 types of its kind and the 6 with no row of the kind", got)
	}
	if got := len(Layouts(equipment.Network)); got != 39 {
		t.Errorf("the kind has %d layouts, want 39", got)
	}
}

// A configuration as a manifest writes it. F6C38W24Y256 is 6, 38, 24
// and 256 seats. A text with a cabin 2 times, with no count, with a count
// of 0 or with a letter that is no cabin is no configuration.
func TestAConfigurationIsReadBack(t *testing.T) {
	if got, ok := Parse("F6C38W24Y256"); !ok || !reflect.DeepEqual(got, map[string]int{"F": 6, "C": 38, "W": 24, "Y": 256}) {
		t.Errorf("F6C38W24Y256 is %v (%v)", got, ok)
	}
	if got, ok := Parse("Y180"); !ok || !reflect.DeepEqual(got, map[string]int{"Y": 180}) || Version(got) != "Y180" {
		t.Errorf("Y180 is %v (%v)", got, ok)
	}
	for _, bad := range []string{"", "Y", "Y0", "Y12Y30", "X20", "C12 Y138", "12Y", "C-2Y9"} {
		if got, ok := Parse(bad); ok {
			t.Errorf("%q is read as %v", bad, got)
		}
	}
	for _, l := range Fleet("EK") {
		if got, ok := Parse(l.Version()); !ok || !reflect.DeepEqual(got, l.Seats) {
			t.Errorf("Emirates' %s: %s is read as %v", l.Type, l.Version(), got)
		}
	}
}

// versionAt is the configuration of a type at a carrier, and its seats.
func versionAt(carrier, code string) (string, int) {
	l, ok := At(carrier, code)
	if !ok {
		return "", 0
	}
	return l.Version(), l.Total()
}

// A carrier with a row in the table has its own layout. The figures are
// those of the fleet tables that were read on 31 December 2026.
//
// Emirates' Boeing 777-300ER has 6, 38, 24 and 256 seats on the first
// line of its page: 324. Its Airbus A380 has 14, 76, 56 and 322: 468.
// British Airways' 777-300ER has 8, 76, 40 and 132: 256, where the page
// gives a total of 258. American's has 8, 52, 28 and 216: 304, which
// each network carrier had before. United's Boeing 737-800 has 16 and
// 150: 166. Lufthansa's page has "var." for the cabins of its Airbus
// A320 and 168 seats: the aircraft has 1 cabin. JetBlue's A321 has 16
// seats in front on 35 of its 63 aircraft, and a low-cost carrier's has
// 1 cabin of 220.
func TestACarrierHasItsOwnLayout(t *testing.T) {
	for _, c := range []struct {
		carrier, code, version string
		seats                  int
	}{
		{"EK", "77W", "F6C38W24Y256", 324}, {"EK", "388", "F14C76W56Y322", 468}, {"BA", "77W", "F8C76W40Y132", 256},
		{"AA", "77W", "F8C52W28Y216", 304}, {"UA", "73H", "C16Y150", 166}, {"UA", "789", "C48W21Y188", 257},
		{"LH", "320", "C12Y150", 162}, {"B6", "321", "C16Y143", 159}, {"F3", "321", "Y220", 220}, {"ek", "77W", "F6C38W24Y256", 324},
	} {
		if v, n := versionAt(c.carrier, c.code); v != c.version || n != c.seats {
			t.Errorf("%s %s is %s with %d seats, want %s with %d", c.carrier, c.code, v, n, c.version, c.seats)
		}
	}
	if l, _ := At("EK", "77W"); l.Page != "https://en.wikipedia.org/wiki/Emirates_fleet" || l.Source == "" {
		t.Errorf("Emirates' 777-300ER has the page %q and the source %q", l.Page, l.Source)
	}
	// The map of a layout is a copy.
	l, _ := At("EK", "388")
	l.Seats[First] = 1
	if again, _ := At("EK", "388"); again.Seats[First] != 14 {
		t.Errorf("a change to a layout's copy changed the layout: %d seats in first", again.Seats[First])
	}
}

// A carrier with no row for a type has the row of the carrier of its
// kind and its region that has the most aircraft of the type.
//
// Iberia is a network carrier of Europe with no row. Of the network
// carriers of Europe with a row for the Boeing 777-300ER, Air France has
// 43 aircraft, Aeroflot 22, British Airways 16 and KLM 16: Iberia has
// Air France's 4, 58, 28 and 206, which is 296 seats. Lufthansa and
// British Airways have 20 Airbus A321neo each and KLM 18: the row is
// Lufthansa's, which is first in the file, with 215 seats. It has a
// divider, and 5 rows in front of it for the 20 seats in front of the
// kind's layout: 20 seats of business and 215 - 30 = 185 of economy.
// For the Airbus A380, British Airways has 12 and Lufthansa 8.
//
// Japan Airlines is a network carrier of Asia: Cathay Pacific has the
// most 777-300ER there, 35, and Singapore Airlines the most A380, 12.
// Etihad is of the Middle East, where Emirates has 113 and 116.
//
// LATAM is a network carrier of Latin America, and no carrier of that
// region has a row. It has the row of its kind for the 777-300ER, which
// is American's. No row of the kind is there for the A380: LATAM has
// the row of the network carrier with the most of them, Emirates.
//
// Qantas has its own A380. Its Boeing 747-400 is not on its page, no
// other carrier of Oceania has a row, and the row of the kind is
// Lufthansa's 67, 32 and 272. ZZ is in no region.
func TestTheLayoutOfAKindAndARegion(t *testing.T) {
	for _, c := range []struct {
		carrier, code, version string
		seats                  int
	}{
		{"IB", "77W", "F4C58W28Y206", 296}, {"IB", "32Q", "C20Y185", 205}, {"IB", "388", "F14C97W55Y303", 469},
		{"JL", "77W", "C45W48Y268", 361}, {"JL", "388", "F6C78W44Y343", 471},
		{"EY", "77W", "F6C38W24Y256", 324}, {"EY", "388", "F14C76W56Y322", 468},
		{"LA", "77W", "F8C52W28Y216", 304}, {"LA", "388", "F14C76W56Y322", 468},
		{"QF", "388", "F14C70W60Y341", 485}, {"QF", "744", "C67W32Y272", 371},
		{"ZZ", "77W", "F8C52W28Y216", 304}, {"ZZ", "320", "C12Y138", 150},
		// A low-cost carrier of Europe has easyJet's Airbus A320, of
		// which easyJet has 180 and Ryanair's group 26 at a carrier of
		// another kind.
		{"VY", "320", "Y186", 186},
	} {
		if v, n := versionAt(c.carrier, c.code); v != c.version || n != c.seats {
			t.Errorf("%s %s is %s with %d seats, want %s with %d", c.carrier, c.code, v, n, c.version, c.seats)
		}
	}
	if l, _ := At("IB", "77W"); l.Source != "AF: Boeing 777-300ER, the first of 4 configurations of the page" || l.Page != "https://en.wikipedia.org/wiki/Air_France_fleet" {
		t.Errorf("Iberia's 777-300ER has the source %q and the page %q", l.Source, l.Page)
	}
	if _, ok := At("VY", "388"); ok {
		t.Error("a low-cost carrier has a layout for the Airbus A380")
	}
}

// Each row of the table. A row of a carrier has its page, its count of
// aircraft and a carrier with a region. Each row has a type of the
// reference table and seats, and no carrier has 2 rows for a type. The
// file has the 117 rows of the 3 kinds and 266 rows of 33 carriers.
func TestEachRowOfTheLayoutsHasItsPage(t *testing.T) {
	seen, carriers, kind := map[string]bool{}, map[string]bool{}, 0
	for _, r := range refdata.CabinLayouts() {
		at := r.Carrier + "/" + r.Type
		if seen[at] {
			t.Errorf("%s has 2 rows", at)
		}
		seen[at] = true
		if _, ok := refdata.AircraftType(r.Type); !ok {
			t.Errorf("%s: the reference table has no such type", at)
		}
		if r.First < 0 || r.Business < 0 || r.PremiumEconomy < 0 || r.Main <= 0 {
			t.Errorf("%s has the seats %d, %d, %d and %d", at, r.First, r.Business, r.PremiumEconomy, r.Main)
		}
		if _, ok := kinds[r.Carrier]; ok {
			kind++
			continue
		}
		carriers[r.Carrier] = true
		if !strings.HasPrefix(r.Page, "https://en.wikipedia.org/wiki/") || r.Source == "" || r.Aircraft <= 0 {
			t.Errorf("%s has the page %q, the source %q and %d aircraft", at, r.Page, r.Source, r.Aircraft)
		}
		if refdata.CarrierRegion(r.Carrier) == "" {
			t.Errorf("%s: the carrier has no region", at)
		}
	}
	if kind != 117 || len(seen)-kind != 266 || len(carriers) != 33 {
		t.Errorf("%d rows of a kind and %d rows of %d carriers, want 117 and 266 of 33", kind, len(seen)-kind, len(carriers))
	}
}

func TestAClassHasItsCabin(t *testing.T) {
	for class, want := range map[string]string{"F": "F", "J": "C", "D": "C", "W": "W", "E": "W", "T": "W", "Y": "Y", "N": "Y", "K": "Y"} {
		if got := Of(class); got != want {
			t.Errorf("class %s is of cabin %q, want %q", class, got, want)
		}
	}
	// Class T sells from premium economy where the aircraft has it, and
	// from the main cabin where it has not. Class F on an aircraft of 2
	// cabins sells from business.
	if got := For("T", map[string]int{"C": 30, "W": 21, "Y": 234}); got != "W" {
		t.Errorf("class T sells from %q on a 787-9, want W", got)
	}
	if got := For("T", map[string]int{"C": 12, "Y": 138}); got != "Y" {
		t.Errorf("class T sells from %q on an A320, want Y", got)
	}
	if got := For("F", map[string]int{"C": 12, "Y": 138}); got != "C" {
		t.Errorf("class F sells from %q on an A320, want C", got)
	}
}

// The room of a seat, in main cabin seats: 1.5 in the front of a
// narrow-body, and 1.5, 4 and 5 for premium economy, business and first
// on a wide-body.
func TestTheRoomOfASeat(t *testing.T) {
	for _, c := range []struct {
		code, cab string
		want      float64
	}{{"320", "C", 1.5}, {"E75", "C", 1.5}, {"320", "Y", 1}, {"789", "W", 1.5}, {"789", "C", 4}, {"77W", "F", 5}, {"77W", "Y", 1}, {"789", "", 1},
		// For Room an Airbus A330 is no wide-body, as before the layouts
		// by carrier.
		{"333", "C", 1.5}} {
		if got := Room(c.code, c.cab); got != c.want {
			t.Errorf("a seat of %q on a %s has the room of %.1f, want %.1f", c.cab, c.code, got, c.want)
		}
	}
	if Abreast("77W", "W") != "AC DEFG HK" || Abreast("320", "C") != "AC DF" || Abreast("320", "Y") != "ABC DEF" || Abreast("E75", "C") != "A CD" || Abreast("388", "Y") != "ABC DEF" || Wide("333") || !Wide("789") {
		t.Errorf("seats abreast: %q %q %q %q %q", Abreast("77W", "W"), Abreast("320", "C"), Abreast("320", "Y"), Abreast("E75", "C"), Abreast("388", "Y"))
	}
	// An aircraft whose manifest names its cabins is a wide-body by the
	// reference table. The main cabin of an Airbus A380 has 10 seats in
	// a row, of an A330 8, of a Boeing 767 7 and of an A350 9.
	for _, c := range []struct {
		code, cab string
		want      float64
	}{{"333", "C", 4}, {"388", "F", 5}, {"763", "W", 1.5}, {"752", "C", 1.5}, {"ZZZ", "C", 1.5}, {"789", "C", 4}, {"320", "C", 1.5}, {"388", "Y", 1}} {
		if got := RoomOf(c.code, c.cab); got != c.want {
			t.Errorf("by its manifest, a seat of %q on a %s has the room of %.1f, want %.1f", c.cab, c.code, got, c.want)
		}
	}
	if RowOf("388", "Y") != "ABC DEFG HJK" || RowOf("333", "Y") != "AC DEFG HK" || RowOf("763", "Y") != "AB DEF HK" || RowOf("359", "Y") != "ABC DEF HJK" || RowOf("388", "F") != "A DG K" || RowOf("77W", "W") != "AC DEFG HK" || RowOf("320", "Y") != "ABC DEF" || RowOf("E75", "C") != "A CD" || !WideBody("333") || WideBody("752") {
		t.Errorf("the rows of the wide-bodies: %q %q %q %q %q", RowOf("388", "Y"), RowOf("333", "Y"), RowOf("763", "Y"), RowOf("359", "Y"), RowOf("388", "F"))
	}
}

// Passengers with no seat in their own cabin.
//
//  1. The main cabin has 3 and premium economy has 1. Business has 2
//     free seats and first has 1. Premium economy is served first: its
//     passenger takes a seat in business. The 3 of the main cabin find
//     premium economy full, then 1 seat in business and 1 in first. 2
//     move up and 1 is denied boarding.
//  2. Business has 2 with no seat. First is full, premium economy has 1
//     free seat and the main cabin 5. Both move down: 1 to premium
//     economy and 1 to the main cabin.
//  3. The same when the carrier moves no passenger down: both are denied
//     boarding.
//  4. The same as 1 when the carrier moves no passenger: all 4 are
//     denied.
func TestPassengersWithNoSeatMoveUpBeforeDown(t *testing.T) {
	ups, downs, denied := Seat(map[string]int{"Y": 3, "W": 1}, map[string]int{"C": 2, "F": 1}, true, true)
	if !reflect.DeepEqual(ups, map[string]int{"W": 1, "Y": 2}) || len(downs) != 0 || !reflect.DeepEqual(denied, map[string]int{"Y": 1}) {
		t.Errorf("case 1: up %v, down %v, denied %v; want W 1 and Y 2 up, none down, Y 1 denied", ups, downs, denied)
	}
	ups, downs, denied = Seat(map[string]int{"C": 2}, map[string]int{"F": 0, "W": 1, "Y": 5}, true, true)
	if len(ups) != 0 || !reflect.DeepEqual(downs, map[string]int{"C": 2}) || len(denied) != 0 {
		t.Errorf("case 2: up %v, down %v, denied %v; want C 2 down", ups, downs, denied)
	}
	ups, downs, denied = Seat(map[string]int{"C": 2}, map[string]int{"F": 0, "W": 1, "Y": 5}, true, false)
	if len(ups) != 0 || len(downs) != 0 || !reflect.DeepEqual(denied, map[string]int{"C": 2}) {
		t.Errorf("case 3: up %v, down %v, denied %v; want C 2 denied", ups, downs, denied)
	}
	ups, downs, denied = Seat(map[string]int{"Y": 3, "W": 1}, map[string]int{"C": 2, "F": 1}, false, false)
	if len(ups) != 0 || len(downs) != 0 || !reflect.DeepEqual(denied, map[string]int{"W": 1, "Y": 3}) {
		t.Errorf("case 4: up %v, down %v, denied %v; want W 1 and Y 3 denied", ups, downs, denied)
	}
	// A free count under 0 is no seat.
	if ups, _, denied = Seat(map[string]int{"Y": 1}, map[string]int{"C": -2}, true, true); len(ups) != 0 || denied["Y"] != 1 {
		t.Errorf("a cabin with a free count under 0 gave a seat: up %v, denied %v", ups, denied)
	}
}

// The cabin in front of a short-haul aircraft of a network carrier of
// Europe has the seats of the main cabin, with the middle seat of each
// side kept free, behind a divider that moves.
//
// British Airways' page has 40 seats of business and 83 of economy for
// its Airbus A319. 4 seats of a row of 6 are sold in front of the
// divider, so the 40 seats are 10 rows, which are 60 seats of the
// aircraft: it has 83 + 60 = 143 seats, and 10 rows are the most of the
// page. Its A320 has 108 + 48 x 6 / 4 = 180 seats and its A321neo 136 +
// 56 x 6 / 4 = 220.
//
// A flight begins its sale with the divider behind the rows that the
// seats in front of its kind's layout need. A network carrier's A319 has
// 8 seats in front: 2 rows. British Airways' A319 has 8 seats of
// business and 143 - 12 = 131 of economy, 139 seats. Its A320 has 12 and
// 180 - 18 = 162, and its A321neo 20 and 220 - 30 = 190.
//
// With the divider behind row 10 the A319 has the 40 and 83 of the page.
// Row 11 is over the most of the page. With no row in front the aircraft
// has 143 seats in 1 cabin.
//
// Lufthansa's page has "var." for the 2 cabins of its A320 of 168
// seats, so the page has no most: 28 rows are the whole aircraft, and 29
// are more than it has. American's A320 has no divider.
func TestTheCabinInFrontOfAShortHaulAircraftOfEurope(t *testing.T) {
	for _, c := range []struct {
		carrier, code, version string
		seats, all, most       int
	}{
		{"BA", "319", "C8Y131", 139, 143, 10}, {"BA", "320", "C12Y162", 174, 180, 12}, {"BA", "32Q", "C20Y190", 210, 220, 14},
		// Air France's page has 174 seats and no figure for business.
		{"LH", "320", "C12Y150", 162, 168, 0}, {"AF", "320", "C12Y156", 168, 174, 0},
	} {
		l, ok := At(c.carrier, c.code)
		if !ok || l.Version() != c.version || l.Total() != c.seats || l.Divider == nil {
			t.Errorf("%s %s is %s with %d seats, want %s with %d and a divider", c.carrier, c.code, l.Version(), l.Total(), c.version, c.seats)
			continue
		}
		if d := l.Divider; d.Sold != 4 || d.Row != 6 || d.Seats != c.all || d.Most != c.most {
			t.Errorf("the divider of %s %s is %+v, want 4 of 6, %d seats and %d rows at the most", c.carrier, c.code, *d, c.all, c.most)
		}
	}
	ba, _ := At("BA", "319")
	if ba.Rows() != 2 {
		t.Errorf("the divider of British Airways' A319 is behind row %d, want 2", ba.Rows())
	}
	for rows, want := range map[int]string{0: "Y143", 1: "C4Y137", 10: "C40Y83", 11: "", -1: ""} {
		got, ok := ba.Divide(rows)
		if ok != (want != "") || (ok && got.Version() != want) {
			t.Errorf("British Airways' A319 with %d rows in front: %s and %v, want %q", rows, got.Version(), ok, want)
		}
	}
	if ba.Version() != "C8Y131" {
		t.Errorf("a move of the divider changed the layout that it was asked of: %s", ba.Version())
	}
	lh, _ := At("LH", "320")
	if all, ok := lh.Divide(28); !ok || all.Version() != "C112" {
		t.Errorf("Lufthansa's A320 with 28 rows in front is %s and %v, want C112", all.Version(), ok)
	}
	if _, ok := lh.Divide(29); ok {
		t.Error("Lufthansa's A320 has 29 rows in front of its divider, and it has 28 rows")
	}
	aa, _ := At("AA", "320")
	if _, ok := aa.Divide(1); ok || aa.Divider != nil || aa.Rows() != 0 {
		t.Error("American's A320 has a divider")
	}
	if same, ok := aa.Divide(0); !ok || same.Version() != aa.Version() {
		t.Error("American's A320 with no row in front of a divider is another layout")
	}
	// Iberia has no row: it has the layout of the carrier of its kind and
	// region with the most aircraft of the type, with its divider.
	// British Airways has 23 Airbus A319 and Lufthansa 22.
	if ib, ok := At("IB", "319"); !ok || ib.Divider == nil || ib.Version() != "C8Y131" {
		t.Errorf("Iberia's A319 is %s, want British Airways' C8Y131 with a divider", ib.Version())
	}
}
