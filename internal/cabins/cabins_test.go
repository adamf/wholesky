package cabins

import (
	"reflect"
	"testing"

	"github.com/adamf/wholesky/internal/equipment"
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
	if got := On("UA", "789", 290); !reflect.DeepEqual(got, map[string]int{"C": 30, "W": 21, "Y": 234}) || Total("UA", "789", 290) != 285 {
		t.Errorf("United's 787-9 is %v with %d seats", got, Total("UA", "789", 290))
	}
	if got := On("NK", "789", 290); !reflect.DeepEqual(got, map[string]int{"Y": 290}) {
		t.Errorf("Spirit's 787-9 is %v, want 1 cabin of 290", got)
	}
	if got := On("UA", "388", 500); !reflect.DeepEqual(got, map[string]int{"Y": 500}) || Total("UA", "388", 500) != 500 {
		t.Errorf("a type with no layout is %v, want 1 cabin of 500", got)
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
	}{{"320", "C", 1.5}, {"E75", "C", 1.5}, {"320", "Y", 1}, {"789", "W", 1.5}, {"789", "C", 4}, {"77W", "F", 5}, {"77W", "Y", 1}, {"789", "", 1}} {
		if got := Room(c.code, c.cab); got != c.want {
			t.Errorf("a seat of %q on a %s has the room of %.1f, want %.1f", c.cab, c.code, got, c.want)
		}
	}
	if Abreast("77W", "W") != "AC DEFG HK" || Abreast("320", "C") != "AC DF" || Abreast("320", "Y") != "ABC DEF" || Abreast("E75", "C") != "A CD" {
		t.Errorf("seats abreast: %q %q %q %q", Abreast("77W", "W"), Abreast("320", "C"), Abreast("320", "Y"), Abreast("E75", "C"))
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
