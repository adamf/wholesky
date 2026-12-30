// Package cabins is the cabins of the world's aircraft: which cabins an
// aircraft type has at a carrier of each kind, the seats of each, and the
// booking classes that each cabin sells.
//
// An aircraft has up to 4 cabins: first (F), business (C), premium
// economy (W) and the main cabin (Y). The codes and their order are
// jetway's (pkg/cabin). A layout is of a type and a kind of carrier. Each
// layout names the page that it was read on, or says that it is the
// world's own. docs/business.md has the table under "Cabins".
//
// The seats of a flight in the schedule, the seat map of departure
// control, the inventory, the loadsheet and the growth tool all read the
// layout from here. A type with no layout has 1 cabin of the seats that
// the schedule gives it.
package cabins

import (
	"fmt"
	"sort"
	"strings"

	"github.com/adamf/jetway/pkg/cabin"

	"github.com/adamf/wholesky/internal/equipment"
)

// The cabins, from the front.
const (
	First          = cabin.First
	Business       = cabin.Business
	PremiumEconomy = cabin.PremiumEconomy
	Main           = cabin.Economy
)

// PremiumClasses is the booking classes of premium economy in the
// world's tariff, the highest fare first. W is the letter of the cabin
// in the standard table. E and T are the 2 other letters that British
// Airways sells its premium economy cabin in.
var PremiumClasses = []string{"W", "E", "T"}

// Classes is the table of booking classes by cabin that each carrier of
// the world files: the standard table, with E and T in premium economy.
var Classes = cabin.Standard().With(cabin.PremiumEconomy, PremiumClasses...)

// Of is the cabin that sells a booking class: F, C, W or Y.
func Of(class string) string { return Classes.Of(class) }

// For is the cabin that a booking class sells from on an aircraft with
// the given cabins. A class of a cabin that the aircraft has not sells
// from the nearest cabin behind it, and then from the nearest in front.
func For(class string, have map[string]int) string {
	return Seats(Of(class), have)
}

// Seats is the cabin that seats a passenger of a booked cabin on an
// aircraft with the given cabins.
func Seats(booked string, have map[string]int) string {
	return cabin.Seats(booked, func(code string) bool {
		_, ok := have[code]
		return ok
	})
}

// Order is the cabins from the front of the aircraft.
func Order() []string { return cabin.Order() }

// Higher reports whether cabin a is in front of cabin b.
func Higher(a, b string) bool { return cabin.Higher(a, b) }

// Name is a cabin's name in a sentence.
func Name(code string) string {
	switch code {
	case First:
		return "first"
	case Business:
		return "business"
	case PremiumEconomy:
		return "premium economy"
	case Main:
		return "the main cabin"
	}
	return code
}

// Layout is the cabins of an aircraft type as a kind of carrier fits it.
type Layout struct {
	// Type is the IATA code of the aircraft type.
	Type string `json:"type"`
	// Seats is the seats of each cabin that the aircraft has.
	Seats map[string]int `json:"seats"`
	// Source is the carrier whose aircraft the layout follows, and the
	// page. It is empty for a layout that is the world's own.
	Source string `json:"source,omitempty"`
}

// Total is the seats of the aircraft.
func (l Layout) Total() int {
	n := 0
	for _, s := range l.Seats {
		n += s
	}
	return n
}

// Version is the configuration as a schedule and a load message name it:
// the seats of each cabin from the front, as C30W21Y234.
func (l Layout) Version() string { return Version(l.Seats) }

// Version is the configuration of an aircraft with the given cabins.
func Version(seats map[string]int) string {
	var b strings.Builder
	for _, c := range cabin.Order() {
		if seats[c] > 0 {
			fmt.Fprintf(&b, "%s%d", c, seats[c])
		}
	}
	return b.String()
}

// Abreast is the seat letters across a row of a cabin on a type, with a
// blank at each aisle. The front cabin of a narrow-body has 2 seats on
// each side. Business and first on a wide-body have 4 seats in a row,
// each at an aisle. Premium economy has 1 seat fewer on each side and in
// the middle than the main cabin behind it.
func Abreast(code, cab string) string {
	wide := map[string][4]string{
		"789": {"A DG K", "A DG K", "AC DEF HK", "ABC DEF HJK"},
		"77W": {"A DG K", "A DG K", "AC DEFG HK", "ABC DEFG HJK"},
	}
	if w, ok := wide[code]; ok && cabin.Rank(cab) >= 0 {
		return w[cabin.Rank(cab)]
	}
	switch code {
	case "AT7":
		return "AC DF"
	case "E75":
		if cab != Main {
			return "A CD"
		}
		return "AB CD"
	}
	if cab != Main {
		return "AC DF"
	}
	return "ABC DEF"
}

// Room is the room of a seat of a cabin on an aircraft type, in seats of
// the main cabin. A seat of the main cabin has 1. The numbers are the
// cabin class factors by which IATA's Recommended Practice 1726 divides
// the carbon dioxide of a flight between its passengers: 1.5 for
// business and first on a narrow-body, and 1.5 for premium economy, 4
// for business and 5 for first on a wide-body. They were read in a
// search result, and the document was not opened. docs/business.md says
// what agrees with them on the pages that were opened ("Who chooses
// which cabin"). A regional jet has the room of a narrow-body.
func Room(code, cab string) float64 {
	if cab == Main || cab == "" {
		return 1
	}
	if !Wide(code) {
		return 1.5
	}
	switch cab {
	case First:
		return 5
	case Business:
		return 4
	case PremiumEconomy:
		return 1.5
	}
	return 1
}

// Wide reports whether a type of the world's layouts is a wide-body.
func Wide(code string) bool { return code == "789" || code == "77W" }

// Seat seats the passengers whom their own cabins cannot seat in the
// free seats of the other cabins, as the airport does when check-in
// closes. short is the passengers of each booked cabin who have no seat
// in it, and free is the empty seats of each cabin. The cabins are
// served from the front of the aircraft. With up, a passenger takes a
// seat of the nearest cabin in front that has one. With down, a
// passenger who has none in front takes a seat of the nearest cabin
// behind. The other passengers are denied boarding. The answers are by
// the booked cabin: the passengers moved up, moved down and denied.
func Seat(short, free map[string]int, up, down bool) (ups, downs, denied map[string]int) {
	ups, downs, denied = map[string]int{}, map[string]int{}, map[string]int{}
	left := make(map[string]int, len(free))
	for k, v := range free {
		left[k] = max(v, 0)
	}
	for _, cab := range cabin.Order() {
		n := short[cab]
		if n <= 0 {
			continue
		}
		for _, other := range cabin.Others(cab) {
			higher := cabin.Higher(other, cab)
			if (higher && !up) || (!higher && !down) {
				continue
			}
			take := min(n, left[other])
			if take <= 0 {
				continue
			}
			left[other] -= take
			n -= take
			if higher {
				ups[cab] += take
			} else {
				downs[cab] += take
			}
		}
		if n > 0 {
			denied[cab] = n
		}
	}
	return ups, downs, denied
}

type seats = map[string]int

// The layouts by kind of carrier and type. Each layout with a source was
// read in the fleet table of the carrier's article in Wikipedia on 26
// December 2026: the carriers' own fleet pages refused the reader.
// docs/business.md has the table ("Cabins"). A network carrier's
// aircraft follow American Airlines' fleet, because 1 carrier's table
// gives each type of the world with 2, 3 and 4 cabins. A carrier's
// seats with more room for the legs are seats of its main cabin. A
// low-cost carrier's narrow-bodies have 1 cabin. An ultra-low-cost
// carrier has 1 cabin on each type. A layout with no source is the
// world's own.
//
// The 15 types from CNC to 7M9 came with the schedule by the local clock
// (internal/world). A type of 50 seats or fewer has 1 cabin at each kind
// of carrier. The seats of the Embraer 170 and 195, the Boeing 717 and
// the Boeing 737 MAX 9 are the figures of the type's article in
// Wikipedia, read on 30 December 2026: 6 and 60, 12 and 88, 106 in 2
// classes, and 16 and 177. The 717's 106 are divided as the Embraer
// 195's. A network carrier's CRJ700 has the business share of its
// Embraer 175, 12 in 76, and its 737-900 the seats of its 737-800 for
// 180 seats in place of 174. The other counts are the seats of the
// reference table, and the most seats that the article gives for an
// ultra-low-cost carrier's 737-900, 737 MAX 9 and Embraer 195. Each of
// those is the world's own.
//
// The 17 types from 319 to 744 are the types with no layout that the
// schedule by the local clock has on more than 200 flights a day. A
// layout with a carrier's name was read on 30 December 2026 in the fleet
// table of that carrier's article in Wikipedia; seats with more room
// for the legs are seats of the main cabin. A network carrier's A320neo
// has the cabin of its A320. A layout with no source at a low-cost or
// an ultra-low-cost carrier is 1 cabin of the seats of the reference
// table, and is the world's own.
var layouts = map[equipment.Model]map[string]Layout{
	equipment.Network: {
		"AT7": {Type: "AT7", Seats: seats{Main: 70}},
		"E75": {Type: "E75", Seats: seats{Business: 12, Main: 64}, Source: "American Eagle, Embraer 175"},
		"320": {Type: "320", Seats: seats{Business: 12, Main: 138}, Source: "American Airlines, Airbus A320-200"},
		"73H": {Type: "73H", Seats: seats{Business: 16, Main: 156}, Source: "American Airlines, Boeing 737-800"},
		"321": {Type: "321", Seats: seats{Business: 20, Main: 170}, Source: "American Airlines, Airbus A321-200"},
		"789": {Type: "789", Seats: seats{Business: 30, PremiumEconomy: 21, Main: 234}, Source: "American Airlines, Boeing 787-9"},
		"77W": {Type: "77W", Seats: seats{First: 8, Business: 52, PremiumEconomy: 28, Main: 216}, Source: "American Airlines, Boeing 777-300ER"},
		"CNC": {Type: "CNC", Seats: seats{Main: 9}},
		"BE1": {Type: "BE1", Seats: seats{Main: 19}},
		"DHT": {Type: "DHT", Seats: seats{Main: 19}},
		"SF3": {Type: "SF3", Seats: seats{Main: 34}},
		"DH1": {Type: "DH1", Seats: seats{Main: 37}},
		"DH3": {Type: "DH3", Seats: seats{Main: 50}},
		"AT5": {Type: "AT5", Seats: seats{Main: 48}},
		"CR2": {Type: "CR2", Seats: seats{Main: 50}},
		"ER4": {Type: "ER4", Seats: seats{Main: 50}},
		"CR7": {Type: "CR7", Seats: seats{Business: 11, Main: 59}},
		"E70": {Type: "E70", Seats: seats{Business: 6, Main: 60}, Source: "Embraer 170, 2 classes"},
		"E95": {Type: "E95", Seats: seats{Business: 12, Main: 88}, Source: "Embraer 195, 2 classes"},
		"717": {Type: "717", Seats: seats{Business: 13, Main: 93}, Source: "Boeing 717-200, 106 seats in 2 classes"},
		"739": {Type: "739", Seats: seats{Business: 17, Main: 161}},
		"7M9": {Type: "7M9", Seats: seats{Business: 16, Main: 177}, Source: "Boeing 737 MAX 9, 2 classes"},
		"319": {Type: "319", Seats: seats{Business: 8, Main: 120}, Source: "American Airlines, Airbus A319"},
		"73G": {Type: "73G", Seats: seats{Business: 12, Main: 114}, Source: "United Airlines, Boeing 737-700"},
		"E90": {Type: "E90", Seats: seats{Business: 20, Main: 80}, Source: "KLM Cityhopper, Embraer 190"},
		"7M8": {Type: "7M8", Seats: seats{Business: 16, Main: 150}, Source: "United Airlines, Boeing 737 MAX 8"},
		"CR9": {Type: "CR9", Seats: seats{Business: 12, Main: 64}, Source: "American Eagle, Bombardier CRJ900"},
		"DH4": {Type: "DH4", Seats: seats{PremiumEconomy: 10, Main: 68}, Source: "WestJet Encore, De Havilland Dash 8-400"},
		"333": {Type: "333", Seats: seats{Business: 34, PremiumEconomy: 21, Main: 227}, Source: "Delta Air Lines, Airbus A330-300"},
		"752": {Type: "752", Seats: seats{Business: 20, Main: 179}, Source: "Delta Air Lines, Boeing 757-200"},
		"32Q": {Type: "32Q", Seats: seats{Business: 20, Main: 176}, Source: "American Airlines, Airbus A321neo"},
		"763": {Type: "763", Seats: seats{Business: 26, PremiumEconomy: 18, Main: 172}, Source: "Delta Air Lines, Boeing 767-300ER"},
		"332": {Type: "332", Seats: seats{Business: 34, PremiumEconomy: 21, Main: 168}, Source: "Delta Air Lines, Airbus A330-200"},
		"788": {Type: "788", Seats: seats{Business: 20, PremiumEconomy: 28, Main: 186}, Source: "American Airlines, Boeing 787-8"},
		"772": {Type: "772", Seats: seats{Business: 37, PremiumEconomy: 24, Main: 212}, Source: "American Airlines, Boeing 777-200ER"},
		"223": {Type: "223", Seats: seats{Business: 12, Main: 118}, Source: "Delta Air Lines, Airbus A220-300"},
		"32N": {Type: "32N", Seats: seats{Business: 12, Main: 138}},
		"359": {Type: "359", Seats: seats{Business: 40, PremiumEconomy: 40, Main: 195}, Source: "Delta Air Lines, Airbus A350-900"},
		"744": {Type: "744", Seats: seats{Business: 67, PremiumEconomy: 32, Main: 272}, Source: "Lufthansa, Boeing 747-400"},
	},
	equipment.LowCost: {
		"AT7": {Type: "AT7", Seats: seats{Main: 70}},
		"E75": {Type: "E75", Seats: seats{Main: 76}},
		"320": {Type: "320", Seats: seats{Main: 180}, Source: "easyJet, Airbus A320-200"},
		"73H": {Type: "73H", Seats: seats{Main: 175}, Source: "Southwest Airlines, Boeing 737-800"},
		"321": {Type: "321", Seats: seats{Main: 220}},
		"789": {Type: "789", Seats: seats{Business: 35, Main: 340}, Source: "Scoot, Boeing 787-9"},
		"77W": {Type: "77W", Seats: seats{Business: 40, Main: 380}},
		"CNC": {Type: "CNC", Seats: seats{Main: 9}},
		"BE1": {Type: "BE1", Seats: seats{Main: 19}},
		"DHT": {Type: "DHT", Seats: seats{Main: 19}},
		"SF3": {Type: "SF3", Seats: seats{Main: 34}},
		"DH1": {Type: "DH1", Seats: seats{Main: 37}},
		"DH3": {Type: "DH3", Seats: seats{Main: 50}},
		"AT5": {Type: "AT5", Seats: seats{Main: 48}},
		"CR2": {Type: "CR2", Seats: seats{Main: 50}},
		"ER4": {Type: "ER4", Seats: seats{Main: 50}},
		"CR7": {Type: "CR7", Seats: seats{Main: 70}},
		"E70": {Type: "E70", Seats: seats{Main: 72}},
		"E95": {Type: "E95", Seats: seats{Main: 122}},
		"717": {Type: "717", Seats: seats{Main: 117}, Source: "Boeing 717-200, 1 class"},
		"739": {Type: "739", Seats: seats{Main: 180}},
		"7M9": {Type: "7M9", Seats: seats{Main: 193}},
		"319": {Type: "319", Seats: seats{Main: 156}, Source: "easyJet, Airbus A319"},
		"73G": {Type: "73G", Seats: seats{Main: 137}, Source: "Southwest Airlines, Boeing 737-700"},
		"E90": {Type: "E90", Seats: seats{Main: 100}},
		"7M8": {Type: "7M8", Seats: seats{Main: 175}, Source: "Southwest Airlines, Boeing 737 MAX 8"},
		"CR9": {Type: "CR9", Seats: seats{Main: 76}},
		"DH4": {Type: "DH4", Seats: seats{Main: 78}},
		"333": {Type: "333", Seats: seats{Main: 290}},
		"752": {Type: "752", Seats: seats{Main: 190}},
		"32Q": {Type: "32Q", Seats: seats{Main: 200}, Source: "JetBlue, Airbus A321neo"},
		"763": {Type: "763", Seats: seats{Main: 240}},
		"332": {Type: "332", Seats: seats{Main: 260}},
		"788": {Type: "788", Seats: seats{Main: 240}},
		"772": {Type: "772", Seats: seats{Main: 300}},
		"223": {Type: "223", Seats: seats{Main: 140}, Source: "JetBlue, Airbus A220-300"},
		"32N": {Type: "32N", Seats: seats{Main: 186}, Source: "easyJet, Airbus A320neo"},
		"359": {Type: "359", Seats: seats{Main: 315}},
		"744": {Type: "744", Seats: seats{Main: 400}},
	},
	equipment.UltraLowCost: {
		"AT7": {Type: "AT7", Seats: seats{Main: 70}},
		"E75": {Type: "E75", Seats: seats{Main: 76}},
		"320": {Type: "320", Seats: seats{Main: 180}, Source: "Frontier Airlines, Airbus A320-200"},
		"73H": {Type: "73H", Seats: seats{Main: 189}, Source: "Ryanair, Boeing 737-800"},
		"321": {Type: "321", Seats: seats{Main: 230}, Source: "Frontier Airlines, Airbus A321-200"},
		"789": {Type: "789", Seats: seats{Main: 290}},
		"77W": {Type: "77W", Seats: seats{Main: 360}},
		"CNC": {Type: "CNC", Seats: seats{Main: 9}},
		"BE1": {Type: "BE1", Seats: seats{Main: 19}},
		"DHT": {Type: "DHT", Seats: seats{Main: 19}},
		"SF3": {Type: "SF3", Seats: seats{Main: 34}},
		"DH1": {Type: "DH1", Seats: seats{Main: 37}},
		"DH3": {Type: "DH3", Seats: seats{Main: 50}},
		"AT5": {Type: "AT5", Seats: seats{Main: 48}},
		"CR2": {Type: "CR2", Seats: seats{Main: 50}},
		"ER4": {Type: "ER4", Seats: seats{Main: 50}},
		"CR7": {Type: "CR7", Seats: seats{Main: 70}},
		"E70": {Type: "E70", Seats: seats{Main: 72}},
		"E95": {Type: "E95", Seats: seats{Main: 124}},
		"717": {Type: "717", Seats: seats{Main: 117}, Source: "Boeing 717-200, 1 class"},
		"739": {Type: "739", Seats: seats{Main: 215}},
		"7M9": {Type: "7M9", Seats: seats{Main: 220}},
		"319": {Type: "319", Seats: seats{Main: 156}, Source: "Allegiant Air, Airbus A319"},
		"73G": {Type: "73G", Seats: seats{Main: 137}},
		"E90": {Type: "E90", Seats: seats{Main: 100}},
		"7M8": {Type: "7M8", Seats: seats{Main: 197}, Source: "Ryanair, Boeing 737 MAX 8-200"},
		"CR9": {Type: "CR9", Seats: seats{Main: 76}},
		"DH4": {Type: "DH4", Seats: seats{Main: 78}},
		"333": {Type: "333", Seats: seats{Main: 290}},
		"752": {Type: "752", Seats: seats{Main: 190}},
		"32Q": {Type: "32Q", Seats: seats{Main: 240}, Source: "Frontier Airlines, Airbus A321neo"},
		"763": {Type: "763", Seats: seats{Main: 240}},
		"332": {Type: "332", Seats: seats{Main: 260}},
		"788": {Type: "788", Seats: seats{Main: 240}},
		"772": {Type: "772", Seats: seats{Main: 300}},
		"223": {Type: "223", Seats: seats{Main: 140}},
		"32N": {Type: "32N", Seats: seats{Main: 186}, Source: "Frontier Airlines, Airbus A320neo"},
		"359": {Type: "359", Seats: seats{Main: 315}},
		"744": {Type: "744", Seats: seats{Main: 400}},
	},
}

// Of a kind of carrier and a type: the layout, and whether the world has
// one. The map of the answer is a copy.
func LayoutOf(model equipment.Model, code string) (Layout, bool) {
	l, ok := layouts[model][code]
	if !ok {
		return Layout{}, false
	}
	out := Layout{Type: l.Type, Source: l.Source, Seats: make(map[string]int, len(l.Seats))}
	for k, v := range l.Seats {
		out.Seats[k] = v
	}
	return out, true
}

// Layouts is each layout of a kind of carrier, in the order of the type
// codes.
func Layouts(model equipment.Model) []Layout {
	var out []Layout
	for code := range layouts[model] {
		l, _ := LayoutOf(model, code)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// On is the seats by cabin of an aircraft type at a carrier. A type with
// no layout has 1 cabin of the seats that the caller gives: the seats of
// the schedule, or of the reference table.
func On(carrier, code string, fallback int) map[string]int {
	if l, ok := LayoutOf(equipment.ModelOf(carrier), code); ok {
		return l.Seats
	}
	return map[string]int{Main: fallback}
}

// Total is the seats of an aircraft type at a carrier: the sum of its
// cabins, or the fallback for a type with no layout.
func Total(carrier, code string, fallback int) int {
	n := 0
	for _, s := range On(carrier, code, fallback) {
		n += s
	}
	return n
}
