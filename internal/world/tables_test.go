package world

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/refdata"
)

// statusWorld is a small world with 8 carriers and a status table.
//
//	AA flies P2-P3. It is flying.
//	BB flies P1-P4. It ceased.
//	CC flies P2-P3 and P1-P3. It merged into AA.
//	DD flies P2-P3. It merged into a new company with the code DD.
//	EE flies P3-P4. It merged into XX, which has no route in the file.
//	FF flies P1-P5. It merged, and the table has no code for its successor.
//	GG flies P2-P5. It is flying, and it was renamed.
//	HH flies P3-P5. The table does not settle it.
func statusWorld(t *testing.T) string {
	var airports, routes []string
	for i, code := range []string{"PAA", "PBB", "PCC", "PDD", "PEE"} {
		airports = append(airports, code+" 0 "+strconv.Itoa(2+2*i)+" Africa/Accra")
	}
	for _, r := range [][3]string{{"AA", "PBB", "PCC"}, {"BB", "PAA", "PDD"}, {"CC", "PBB", "PCC"}, {"CC", "PAA", "PCC"},
		{"DD", "PBB", "PCC"}, {"EE", "PCC", "PDD"}, {"FF", "PAA", "PEE"}, {"GG", "PBB", "PEE"}, {"HH", "PCC", "PEE"}} {
		routes = append(routes, both(r[0], r[1], r[2])...)
	}
	dir := localData(t, airports,
		[]string{"AA Alpha", "BB Beta", "CC Gamma", "DD Delta", "EE Echo", "FF Foxtrot", "GG Golf", "HH Hotel"}, routes)
	table := `code,name,status,date,successor_code,successor_name,note,source_url
AA,Alpha,flying,,,Alpha Other,known,
BB,Beta,ceased,2020-01-01,,,stopped,https://example.org/bb
CC,Gamma,merged,2015-10-17,AA,Alpha,then all flights under Alpha,https://example.org/cc
DD,Delta,merged,2021-10-15,DD,Delta New,the new company has the code,https://example.org/dd
EE,Echo,merged,2015-06-10,XX,Xray,fleet and routes moved to Xray,https://example.org/ee
FF,Foxtrot,merged,2018-09-04,,Foxtrot New,folded into Foxtrot New,https://example.org/ff
GG,Golf,flying,,,Golf New,known; renamed,
HH,Hotel,unchecked,,,Hotel New,,
`
	if err := os.WriteFile(filepath.Join(dir, statusFile), []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func carrierNames(m *Manifest) map[string]string {
	out := map[string]string{}
	for _, c := range m.Carriers {
		out[c.Designator] = c.Name
	}
	return out
}

// The status table in the schedule by the local clock, 1 carrier for
// each rule.
//
// AA has its own 2 routes and the 2 routes of CC between PAA and PCC.
// The 2 routes of CC between PBB and PCC are routes that AA has, and
// they are not doubled. AA then has 2 routes from PCC, which is its hub,
// and 1 from each other airport, so each of its 2 pairs has 1 rotation a
// day: 4 flights. With the pair doubled it has 6, and without the routes
// of CC it has 2 and its hub is PBB. AA is flying and the table has
// another name for it with no word of a new name: it keeps its name.
func TestTheStatusTableFoldsTheCarriers(t *testing.T) {
	dir := statusWorld(t)
	m, err := Compile(CompileOptions{DataDir: dir, Seed: 1, Clock: ClockLocal})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"AA": "Alpha", "DD": "Delta New", "XX": "Xray", "FF": "Foxtrot New", "GG": "Golf New", "HH": "Hotel"}
	if got := carrierNames(m); !reflect.DeepEqual(got, want) {
		t.Errorf("the carriers are %v, want %v", got, want)
	}
	flights := map[string][]string{}
	for _, f := range m.Flights {
		flights[f.Carrier] = append(flights[f.Carrier], f.From+"-"+f.To)
	}
	for _, fs := range flights {
		sort.Strings(fs)
	}
	if got, want := flights["AA"], []string{"PAA-PCC", "PBB-PCC", "PCC-PAA", "PCC-PBB"}; !reflect.DeepEqual(got, want) {
		t.Errorf("AA flies %v, want %v", got, want)
	}
	if got, want := flights["XX"], []string{"PCC-PDD", "PDD-PCC"}; !reflect.DeepEqual(got, want) {
		t.Errorf("XX flies %v, want %v", got, want)
	}
	for _, c := range m.Carriers {
		if c.Designator == "AA" && (c.Routes != 4 || c.Hub != "PCC") {
			t.Errorf("AA has %d routes and the hub %s, want 4 and PCC", c.Routes, c.Hub)
		}
		if c.Designator == "XX" && c.ICAO != "XXX" {
			t.Errorf("XX has the ICAO designator %q, want one made from its code", c.ICAO)
		}
	}
	if len(flights["BB"])+len(flights["CC"])+len(flights["EE"]) != 0 || len(m.Flights) != 14 {
		t.Errorf("%d flights, want 14, and none of BB, CC or EE: %v", len(m.Flights), flights)
	}
	// The schedule by the UTC clock does not read the table.
	old, err := Compile(CompileOptions{DataDir: dir, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	if got := carrierNames(old); len(got) != 8 || got["CC"] != "Gamma" || got["DD"] != "Delta" || got["GG"] != "Golf" || len(old.Flights) != 18 {
		t.Errorf("the world by the UTC clock has the carriers %v and %d flights", got, len(old.Flights))
	}
}

// A successor that itself ceased takes its carriers with it, and a
// successor that itself merged passes the routes on.
func TestASuccessorIsFollowedToItsEnd(t *testing.T) {
	agg := func() map[string]*carrierAgg {
		out := map[string]*carrierAgg{}
		for _, code := range []string{"AA", "BB", "CC", "DD"} {
			out[code] = &carrierAgg{name: code, routes: []rawRoute{{src: "P" + code, dst: "QQQ"}}, touch: map[string]int{"P" + code: 1}}
		}
		return out
	}
	a := agg()
	foldCarriers(a, map[string]carrierStatus{
		"BB": {status: "merged", successor: "CC"}, "CC": {status: "merged", successor: "DD"}, "AA": {status: "merged", successor: "ZZ", successorName: "Zulu"}, "ZZ": {status: "ceased"}})
	if len(a) != 1 || len(a["DD"].routes) != 3 || a["DD"].touch["PBB"] != 1 {
		t.Errorf("after 2 mergers and 1 successor that ceased: %v", a)
	}
}

// Spirit ceased on 2 May 2026 and US Airways flew its last flight in
// 2015. The world of the United States by the local clock has neither.
// The world by the UTC clock has both carriers, as before.
func TestSpiritIsNotInTheWorldOfTheLocalClock(t *testing.T) {
	for _, clock := range []string{ClockLocal, ClockUTC} {
		m, err := Compile(CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, Clock: clock})
		if err != nil {
			t.Fatal(err)
		}
		names := carrierNames(m)
		_, spirit := names["NK"]
		_, usAirways := names["US"]
		if local := clock == ClockLocal; spirit == local || usAirways == local || names["AA"] == "" {
			t.Errorf("clock %s: Spirit %v, US Airways %v, American %q", clock, spirit, usAirways, names["AA"])
		}
	}
}

// The table of the equipment codes has each of the 168 codes of the
// route file, and each type that it names is a type of the reference
// table.
func TestEachEquipmentCodeOfTheRouteFileHasAType(t *testing.T) {
	table, err := readEquipment("../../data/" + equipmentFile)
	if err != nil {
		t.Fatal(err)
	}
	routes, err := readRoutes("../../data/routes.dat")
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, r := range routes {
		for _, code := range strings.Fields(r.eq) {
			seen[code] = true
			if _, ok := table[code]; !ok {
				t.Fatalf("the code %s of the route file is not in the table", code)
			}
		}
	}
	if len(table) != 168 {
		t.Errorf("%d codes in the table, want 168", len(table))
	}
	none := 0
	for code, typ := range table {
		if typ == "" {
			none++
			continue
		}
		if _, ok := refdata.AircraftType(typ); !ok {
			t.Errorf("the code %s has the type %s, which the reference table does not have", code, typ)
		}
	}
	if none != 10 {
		t.Errorf("%d codes with no type, want the 10 freighters and helicopters", none)
	}
	for code, want := range map[string]string{"738": "73H", "CRJ": "CR7", "M80": "73H", "717": "717", "739": "739", "CNC": "CNC", "343": "359", "74Y": ""} {
		if table[code] != want {
			t.Errorf("the code %s has the type %q, want %q", code, table[code], want)
		}
	}
	if got := typesOf(table, "738 73H 74Y 320 32S"); !reflect.DeepEqual(got, []string{"73H", "320"}) {
		t.Errorf("the types of a row are %v", got)
	}
}

// The type of a route is the type that the route file gives it. The
// carrier is a network carrier.
//
//	HBB-SAA has the code 738: a Boeing 737-800, 16 and 156 seats.
//	HBB-SBB has the code CRJ: a CRJ700, 11 and 59 seats.
//	HBB-SCC has the code 74Y, a freighter: the type of its distance,
//	334 kilometres, which is the ATR 72.
//	SAA-SBB has 319, 320 and 321. Each of the 2 airports has 3 routes,
//	so the pair has 3 rotations a day, and each type flies 1 of them:
//	2 flights with 140 seats, 2 with 150 and 2 with 190.
//	SAA-SCC and SBB-SCC have no code, and the type of their distance.
//
// 8 more airports each have 1 route to HBB, with 1 rotation a day and
// the codes 319 and 321. Which of the 2 types a pair has is the pair's
// own draw: some of the 8 have the 319 and some the 321.
func TestTheTypeOfARouteIsFromTheRouteFile(t *testing.T) {
	airports := []string{"HBB 0 0 Africa/Accra", "SAA 0 5 Africa/Accra", "SBB 0 9 Africa/Accra", "SCC 0 3 Africa/Accra"}
	routes := []string{"ZT HBB SAA 738", "ZT SAA HBB 738", "ZT HBB SBB CRJ", "ZT SBB HBB CRJ", "ZT HBB SCC 74Y", "ZT SCC HBB 74Y",
		"ZT SAA SBB 319 320 321", "ZT SBB SAA 319 320 321", "ZT SAA SCC", "ZT SCC SAA", "ZT SBB SCC", "ZT SCC SBB"}
	for i := 0; i < 8; i++ {
		code := "T" + string(rune('A'+i)) + string(rune('A'+i))
		airports = append(airports, code+" 0 "+strconv.Itoa(12+i)+" Africa/Accra")
		routes = append(routes, "ZT HBB "+code+" 319 321", "ZT "+code+" HBB 319 321")
	}
	dir := localData(t, airports, []string{"ZT Type Air"}, routes)
	table, err := os.ReadFile("../../data/" + equipmentFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, equipmentFile), table, 0o644); err != nil {
		t.Fatal(err)
	}
	for seed := int64(1); seed <= 4; seed++ {
		m, err := Compile(CompileOptions{DataDir: dir, Seed: seed, Clock: ClockLocal})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string][]string{}
		drawn := map[string]int{}
		for _, f := range m.Flights {
			a, b := f.From, f.To
			if a > b {
				a, b = b, a
			}
			if b[0] == 'T' {
				drawn[f.Equipment]++
				continue
			}
			got[a+"-"+b] = append(got[a+"-"+b], f.Equipment+"/"+strings.TrimLeft(strings.Repeat("0", 3)+string(rune('0'+f.Seats/100))+string(rune('0'+f.Seats/10%10))+string(rune('0'+f.Seats%10)), "0"))
		}
		for _, fs := range got {
			sort.Strings(fs)
		}
		want := map[string][]string{
			"HBB-SAA": {"73H/172", "73H/172", "73H/172", "73H/172", "73H/172", "73H/172"},
			"HBB-SBB": {"CR7/70", "CR7/70", "CR7/70", "CR7/70", "CR7/70", "CR7/70"},
			"HBB-SCC": {"AT7/70", "AT7/70", "AT7/70", "AT7/70", "AT7/70", "AT7/70"},
			"SAA-SBB": {"319/140", "319/140", "320/150", "320/150", "321/190", "321/190"},
			"SAA-SCC": {"AT7/70", "AT7/70", "AT7/70", "AT7/70", "AT7/70", "AT7/70"},
			"SBB-SCC": {"320/150", "320/150", "320/150", "320/150", "320/150", "320/150"},
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("seed %d: the types are %v, want %v", seed, got, want)
		}
		if len(drawn) != 2 || drawn["319"] == 0 || drawn["321"] == 0 || drawn["319"]+drawn["321"] != 16 {
			t.Errorf("seed %d: the 8 pairs with 2 types have %v", seed, drawn)
		}
	}
	// The schedule by the UTC clock has each type by its distance.
	old, err := Compile(CompileOptions{DataDir: dir, Seed: 1})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range old.Flights {
		if f.Equipment != "AT7" && f.Equipment != "320" && f.Equipment != "321" {
			t.Errorf("the world by the UTC clock has a %s on %s-%s", f.Equipment, f.From, f.To)
		}
	}
}
