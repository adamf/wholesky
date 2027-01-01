// Package cabins is the cabins of the world's aircraft: which cabins an
// aircraft type has at a carrier of each kind, the seats of each, and the
// booking classes that each cabin sells.
//
// An aircraft has up to 4 cabins: first (F), business (C), premium
// economy (W) and the main cabin (Y). The codes and their order are
// jetway's (pkg/cabin). A layout is of a type and a carrier, or of a type
// and a kind of carrier. Each layout names the page that it was read on,
// or says that it is the world's own. docs/business.md has the table
// under "Cabins".
//
// The seats of a flight in the schedule, the seat map of departure
// control, the inventory, the loadsheet and the growth tool all read the
// layout from here. A type with no layout has 1 cabin of the seats that
// the schedule gives it.
package cabins

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/adamf/jetway/pkg/cabin"

	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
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
	// Source is the carrier whose aircraft the layout follows, and Page
	// the page that it was read on. Source is empty for a layout that is
	// the world's own.
	Source string `json:"source,omitempty"`
	Page   string `json:"page,omitempty"`
	// Divider is the movable divider of the aircraft, and nil for an
	// aircraft whose cabins have their own seats.
	Divider *Divider `json:"divider,omitempty"`
}

// Divider is the movable divider of a short-haul aircraft of a network
// carrier of Europe.
//
// The cabin in front has the seats of the main cabin. On an Airbus with
// 3 seats on each side the middle seat is kept free, so 4 seats of a row
// of 6 are sold, and a divider behind the last row of the cabin moves
// with what was sold. "European carriers generally offer a business
// class consisting of similar seating to economy class", with "a curtain
// to separate business from economy class, based on demand"
// (en.wikipedia.org/wiki/Business_class, read on 31 December 2026).
// British Airways: "The middle seat of the standard Airbus configured
// cabin is left free" (en.wikipedia.org/wiki/British_Airways). Its fleet
// page has 40 seats of business and 83 of economy for the Airbus A319:
// the divider behind row 10, with 40 of 60 seats sold in front of it.
// The aircraft has 83 + 60 = 143 seats.
type Divider struct {
	// Sold seats of a row of Row seats are sold in front of the divider.
	Sold int `json:"sold"`
	Row  int `json:"row"`
	// Seats is the seats of the aircraft with no row in front of the
	// divider, less the seats of the cabins that do not move.
	Seats int `json:"seats"`
	// Most is the most rows in front of the divider that the page of the
	// carrier has, and 0 when the page has no figure.
	Most int `json:"most,omitempty"`
}

// Divide is the layout with its divider behind some rows of the cabin in
// front, and whether the aircraft can have it there: the rows are not
// under 0, not over the most of the carrier's page, and not more than
// the aircraft has. A layout with no divider stays as it is with 0 rows
// and cannot have another count.
func (l Layout) Divide(rows int) (Layout, bool) {
	d := l.Divider
	if d == nil {
		return l.copy(), rows == 0
	}
	if rows < 0 || (d.Most > 0 && rows > d.Most) || rows*d.Row > d.Seats {
		return l.copy(), false
	}
	out := l.copy()
	delete(out.Seats, Business)
	delete(out.Seats, Main)
	if rows > 0 {
		out.Seats[Business] = rows * d.Sold
	}
	if left := d.Seats - rows*d.Row; left > 0 {
		out.Seats[Main] = left
	}
	return out, true
}

// Rows is the rows in front of the divider of the layout.
func (l Layout) Rows() int {
	if l.Divider == nil || l.Divider.Sold == 0 {
		return 0
	}
	return l.Seats[Business] / l.Divider.Sold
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

// The rows of the wide-bodies, from first to the main cabin. nine is the
// Boeing 787 and each wide-body with no rows of its own, with 9 seats
// across the main cabin. ten is the Boeing 777-300ER, the 747 and the
// Airbus A380, eight the Airbus A330 and seven the Boeing 767. The rows
// of the 787-9 and the 777-300ER were here before. The others are the
// world's own: no page was read for them. Abreast has the rows of the
// 787-9 and the 777-300ER only, and RowOf those of each wide-body.
var (
	nine  = [4]string{"A DG K", "A DG K", "AC DEF HK", "ABC DEF HJK"}
	ten   = [4]string{"A DG K", "A DG K", "AC DEFG HK", "ABC DEFG HJK"}
	eight = [4]string{"A DG K", "A DG K", "AC DEF HK", "AC DEFG HK"}
	seven = [4]string{"A DG K", "A DG K", "AC DF HK", "AB DEF HK"}

	abreast = map[string][4]string{
		"789": nine, "77W": ten, "744": ten, "74H": ten, "388": ten,
		"332": eight, "333": eight, "339": eight, "763": seven,
	}
)

// Abreast is the seat letters across a row of a cabin on a type, with a
// blank at each aisle. The front cabin of a narrow-body has 2 seats on
// each side. Business and first on a wide-body have 4 seats in a row,
// each at an aisle. Premium economy has 1 seat fewer on each side and in
// the middle than the main cabin behind it.
func Abreast(code, cab string) string {
	if Wide(code) && cabin.Rank(cab) >= 0 {
		return abreast[code][cabin.Rank(cab)]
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
func Room(code, cab string) float64 { return room(Wide(code), cab) }

func room(wide bool, cab string) float64 {
	if cab == Main || cab == "" {
		return 1
	}
	if !wide {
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

// Wide reports whether a type of the layouts of the kinds is a
// wide-body: the Boeing 787-9 and the 777-300ER. WideBody has each
// wide-body of the reference table.
func Wide(code string) bool { return code == "789" || code == "77W" }

// WideBody reports whether a type is a wide-body by the reference table.
// An aircraft whose manifest names its cabins is read with it (RoomOf,
// RowOf): a business seat of an Airbus A330 then has the room of 4 seats
// of the main cabin, where Room gives it 1.5.
func WideBody(code string) bool {
	a, ok := refdata.AircraftType(code)
	return ok && a.Widebody()
}

// RoomOf is Room for an aircraft whose manifest names its cabins.
func RoomOf(code, cab string) float64 { return room(WideBody(code), cab) }

// RowOf is Abreast for an aircraft whose manifest names its cabins: each
// wide-body of the reference table has the rows of a wide-body.
func RowOf(code, cab string) string {
	if !WideBody(code) || cabin.Rank(cab) < 0 {
		return Abreast(code, cab)
	}
	if w, ok := abreast[code]; ok {
		return w[cabin.Rank(cab)]
	}
	return nine[cabin.Rank(cab)]
}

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

// The layouts.
//
// The table of the layouts is internal/refdata/data/cabin-layouts.csv,
// and each row with a source names the page that it was read on. A row
// is of a carrier or of a kind of carrier.
//
// A carrier's aircraft of a type have the first of these that the table
// has (At):
//
//  1. The carrier's own row: the fleet table of its article in
//     Wikipedia, read on 31 December 2026. A type with 2 or more
//     configurations has the one of the most aircraft, where the page
//     has the count of each, and the first of the page where not. Seats
//     with more room for the legs are seats of the main cabin. A cabin
//     for which the page has no count ("var." for the business cabin of
//     a European short-haul aircraft) has no seats in the world: the
//     aircraft has 1 cabin of the seats of the page.
//  2. The row of the carrier of its kind and its region that has the
//     most aircraft of the type, of the carriers that have a row. The
//     region is that of refdata.CarrierRegion.
//  3. The row of its kind. Each such row was in this file until 31
//     December 2026: a network carrier's aircraft follow American
//     Airlines' fleet, with the types that American does not fly from
//     the carrier that the row names. A layout with no source is the
//     world's own.
//  4. For a type with no row of its kind, the row of the carrier of its
//     kind that has the most aircraft of the type.
//
// Until 31 December 2026 the world had only the rows of a kind. Each
// network carrier had American's Boeing 777-300ER, with 304 seats.
// Emirates' has 324 on the first line of its page, and British Airways'
// 256. The Airbus A380 had no row, so it had 1 cabin. A world by the UTC
// clock has the rows of a kind still: a manifest says which layouts its
// aircraft have (world.Manifest.Layouts), and each aircraft of a manifest
// with the layouts by carrier has its cabins beside it
// (world.Flight.Cabins). No value of this package says it.
type table struct {
	own, region, kind, any map[string]map[string]Layout
}

var (
	tableOnce sync.Once
	rows      table
)

// kinds is the name of each kind of carrier in the table.
var kinds = map[string]equipment.Model{"network": equipment.Network, "lcc": equipment.LowCost, "ulcc": equipment.UltraLowCost}

func layoutTable() *table {
	tableOnce.Do(func() {
		rows = table{own: map[string]map[string]Layout{}, region: map[string]map[string]Layout{}, kind: map[string]map[string]Layout{}, any: map[string]map[string]Layout{}}
		put := func(m map[string]map[string]Layout, key string, l Layout) {
			if m[key] == nil {
				m[key] = map[string]Layout{}
			}
			m[key][l.Type] = l
		}
		// most is the count of aircraft of the row that a region or a
		// kind has for a type so far.
		most := map[string]int{}
		for _, r := range refdata.CabinLayouts() {
			l := Layout{Type: r.Type, Seats: map[string]int{}, Source: r.Source, Page: r.Page}
			for cab, n := range map[string]int{First: r.First, Business: r.Business, PremiumEconomy: r.PremiumEconomy, Main: r.Main} {
				if n > 0 {
					l.Seats[cab] = n
				}
			}
			if model, ok := kinds[r.Carrier]; ok {
				put(rows.kind, string(model), l)
				continue
			}
			if r.Sold > 0 && r.Row > 0 {
				l.Divider = &Divider{Sold: r.Sold, Row: r.Row, Seats: r.Main + r.Business*r.Row/r.Sold, Most: r.Business / r.Sold}
			}
			put(rows.own, r.Carrier, l)
			// The row is also the row of its region and of its kind for
			// the type, when no carrier before it in the file has as many
			// aircraft of the type.
			l.Source = r.Carrier + ": " + l.Source
			model := string(equipment.ModelOf(r.Carrier))
			for _, into := range []struct {
				m   map[string]map[string]Layout
				key string
			}{{rows.region, model + "/" + refdata.CarrierRegion(r.Carrier)}, {rows.any, model}} {
				if at := into.key + "/" + r.Type; r.Aircraft > most[at] {
					most[at] = r.Aircraft
					put(into.m, into.key, l)
				}
			}
		}
	})
	return &rows
}

// At is the layout of an aircraft type at a carrier, and whether the
// world has one. The map of the answer is a copy.
func At(carrier, code string) (Layout, bool) {
	t := layoutTable()
	carrier = strings.ToUpper(carrier)
	model := string(equipment.ModelOf(carrier))
	for _, m := range []map[string]Layout{t.own[carrier], t.region[model+"/"+refdata.CarrierRegion(carrier)], t.kind[model], t.any[model]} {
		if l, ok := m[code]; ok {
			return placed(l, t.kind[model][code]), true
		}
	}
	return Layout{}, false
}

// placed is a layout with its divider where a flight begins its sale:
// behind the whole rows that the seats of business of the
// kind's layout of the type fill. A kind with no layout of the type, or
// with 1 cabin, has no row in front. The layout of a network carrier's
// Airbus A319 has 8 seats in front: 2 rows of 4. The divider moves from
// there with what is sold, and that move is the cabin machine's
// (internal/laws/cabin.go). A layout with no divider is a copy, and so
// is a layout that cannot have those rows.
func placed(l, kind Layout) Layout {
	if l.Divider == nil {
		return l.copy()
	}
	out, _ := l.Divide(kind.Seats[Business] / l.Divider.Sold)
	return out
}

func (l Layout) copy() Layout {
	out := Layout{Type: l.Type, Source: l.Source, Page: l.Page, Divider: l.Divider, Seats: make(map[string]int, len(l.Seats))}
	for k, v := range l.Seats {
		out.Seats[k] = v
	}
	return out
}

// Of a kind of carrier and a type: the layout of the kind, and whether
// the world has one. A carrier's own aircraft can have another (At). The
// map of the answer is a copy.
func LayoutOf(model equipment.Model, code string) (Layout, bool) {
	if l, ok := layoutTable().kind[string(model)][code]; ok {
		return l.copy(), true
	}
	return Layout{}, false
}

// Layouts is each layout of a kind of carrier, in the order of the type
// codes.
func Layouts(model equipment.Model) []Layout {
	var out []Layout
	for code := range layoutTable().kind[string(model)] {
		l, _ := LayoutOf(model, code)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// Fleet is each layout that a carrier has by its own rows, in the order
// of the type codes: its own, and those of its region and its kind for
// the types that it has no row for (At).
func Fleet(carrier string) []Layout {
	t := layoutTable()
	carrier = strings.ToUpper(carrier)
	model := string(equipment.ModelOf(carrier))
	codes := map[string]bool{}
	for _, m := range []map[string]Layout{t.own[carrier], t.region[model+"/"+refdata.CarrierRegion(carrier)], t.kind[model], t.any[model]} {
		for code := range m {
			codes[code] = true
		}
	}
	out := make([]Layout, 0, len(codes))
	for code := range codes {
		l, _ := At(carrier, code)
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Type < out[j].Type })
	return out
}

// On is the seats by cabin of an aircraft type at a carrier of a world
// with the layouts of each kind of carrier (LayoutOf). A type with no
// layout has 1 cabin of the seats that the caller gives: the seats of
// the schedule, or of the reference table. An aircraft of a world with
// the layouts by carrier has its cabins in its manifest
// (world.Flight.Cabins, world.Manifest.CabinsOf).
func On(carrier, code string, fallback int) map[string]int {
	if l, ok := LayoutOf(equipment.ModelOf(carrier), code); ok {
		return l.Seats
	}
	return map[string]int{Main: fallback}
}

// Parse reads a configuration as Version writes it, as F6C38W24Y256: the
// seats of each cabin. It reports false for a text that is no
// configuration.
func Parse(version string) (map[string]int, bool) {
	out := map[string]int{}
	for i := 0; i < len(version); {
		cab := version[i : i+1]
		j := i + 1
		for j < len(version) && version[j] >= '0' && version[j] <= '9' {
			j++
		}
		n, err := strconv.Atoi(version[i+1 : j])
		if cabin.Rank(cab) < 0 || err != nil || n <= 0 || out[cab] != 0 {
			return nil, false
		}
		out[cab], i = n, j
	}
	return out, len(out) > 0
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
