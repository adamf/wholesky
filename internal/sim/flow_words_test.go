package sim

import (
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/jetway/pkg/tfm"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The words of the command centre and of an event: 1 rule each.

func TestTheImpactingConditionOfAnAdvisory(t *testing.T) {
	for _, c := range []struct {
		wx, cause string
		want      tfm.Condition
	}{
		{dayplan.KindSnow, "WA 84", tfm.Condition{Category: "WEATHER", Detail: "SNOW-ICE"}},
		{dayplan.KindFreezingRain, "WA 84", tfm.Condition{Category: "WEATHER", Detail: "SNOW-ICE"}},
		{dayplan.KindThunderstorm, "WE 81", tfm.Condition{Category: "WEATHER", Detail: "THUNDERSTORMS"}},
		{dayplan.KindCloud, "WA 84", tfm.Condition{Category: "WEATHER", Detail: "LOW CEILINGS"}},
		{dayplan.KindWind, "WA 84", tfm.Condition{Category: "WEATHER", Detail: "WIND"}},
		{"", "WA 84", tfm.Condition{Category: "WEATHER", Detail: "WEATHER"}},
		{dayplan.KindRain, "WA 84", tfm.Condition{Category: "WEATHER", Detail: "RAIN"}},
		{dayplan.KindSnow, "CE 81", tfm.Condition{Category: "VOLUME", Detail: "VOLUME"}},
	} {
		if got := condition(c.wx, c.cause); got != c.want {
			t.Errorf("the condition of %q with the cause %q is %+v, want %+v", c.wx, c.cause, got, c.want)
		}
	}
}

func TestTheScopeOfAnAdvisory(t *testing.T) {
	s := &Sim{airports: map[string]world.Airport{"YYZ": {IATA: "YYZ", ICAO: "CYYZ"}, "XXX": {IATA: "XXX"}}}
	scope, canadian, exempt := s.scopeOf(nil)
	if scope.Name != "ALL" || len(scope.Facilities) != 20 || scope.DistanceNM != 0 || len(canadian) != 0 || len(exempt) != 0 {
		t.Errorf("no scope is %+v, %v and %v: want all 20 centres", scope, canadian, exempt)
	}
	scope, _, _ = s.scopeOf(&dayplan.Scope{DistanceNM: 400})
	if scope.DistanceNM != 400 || scope.Name != "" || len(scope.Facilities) != 0 {
		t.Errorf("a distance is %+v", scope)
	}
	scope, canadian, exempt = s.scopeOf(&dayplan.Scope{Centres: []string{"ZNY", "ZDC"}, Airports: []string{"YYZ", "XXX", "ZZZ"}, Exempt: []string{"TEB"}})
	if scope.Name != "MANUAL" || !reflect.DeepEqual(scope.Facilities, []string{"ZNY", "ZDC"}) || !reflect.DeepEqual(canadian, []string{"CYYZ"}) || !reflect.DeepEqual(exempt, []string{"TEB"}) {
		t.Errorf("2 centres are %+v, with the airports of Canada %v and the exempt %v", scope, canadian, exempt)
	}
}

func TestTheScopeInWords(t *testing.T) {
	for _, c := range []struct {
		sc   *dayplan.Scope
		want string
	}{
		{nil, ""},
		{&dayplan.Scope{}, "all departures of the contiguous United States"},
		{&dayplan.Scope{DistanceNM: 525}, "departures within 525 NM"},
		{&dayplan.Scope{Centres: []string{"ZNY", "ZDC"}}, "departures of ZNY ZDC"},
		{&dayplan.Scope{Airports: []string{"YYZ"}, Exempt: []string{"TEB", "HPN"}}, "all departures of the contiguous United States and of YYZ but for TEB HPN"},
	} {
		if got := scopeText(c.sc); got != c.want {
			t.Errorf("the scope %+v is %q, want %q", c.sc, got, c.want)
		}
	}
}

// A place as a flight plan writes it: degrees and minutes. 33.5 south is
// 3330S, and 151.25 east is 15115E.
func TestAPlaceAsAFlightPlanWritesIt(t *testing.T) {
	for _, c := range []struct {
		lat, lon float64
		want     string
	}{{35, -90, "3500N09000W"}, {-33.5, 151.25, "3330S15115E"}, {33.5, -78, "3330N07800W"}} {
		if got := latLon(c.lat, c.lon); got != c.want {
			t.Errorf("%v, %v is %s, want %s", c.lat, c.lon, got, c.want)
		}
	}
}

func TestAnInitiativeInOneLine(t *testing.T) {
	for _, c := range []struct {
		r      dayplan.Regulation
		number int
		want   string
	}{
		{dayplan.Regulation{Kind: dayplan.KindGDP, Name: "KORDA26A", Airport: "ORD", Start: 14 * 60, End: 16*60 + 30, Rates: []int{3, 3, 6}, NormalRate: 6}, 4,
			"ADVZY 004 ground delay program KORDA26A at ORD, 1400 to 1630, 3/3/6 an hour of 6"},
		{dayplan.Regulation{Kind: dayplan.KindGDP, Name: "KORDA26A", Airport: "ORD", Start: 14 * 60, End: 16*60 + 30, Rates: []int{3}, NormalRate: 6}, 0,
			"ground delay program KORDA26A at ORD, 1400 to 1630, 3 an hour of 6"},
		{dayplan.Regulation{Kind: dayplan.KindGS, Name: "KORDGS26", Airport: "ORD", Start: 13 * 60, End: 14*60 + 15}, 12, "ADVZY 012 ground stop KORDGS26 for ORD, 1300 to 1415"},
		{dayplan.Regulation{Kind: dayplan.KindAFP, Name: "FCAJX7", Start: 14 * 60, End: 15 * 60, Rates: []int{6}, NormalRate: 12}, 1, "ADVZY 001 airspace flow program FCAJX7, entries 1400 to 1500, 6 an hour of 12"},
		{dayplan.Regulation{Kind: dayplan.KindReroute, Name: "RTE261", Start: 14 * 60, End: 15 * 60}, 2, "ADVZY 002 required reroute RTE261, departures 1400 to 1500"},
		{dayplan.Regulation{Kind: dayplan.KindMIT, Name: "KORDMIT26", Airport: "ORD", Miles: 20, Start: 14 * 60, End: 15 * 60}, 3, "miles-in-trail KORDMIT26: 20 miles to ORD, 1400 to 1500"},
		{dayplan.Regulation{Name: "EDDFA26A"}, 5, "EDDFA26A"},
	} {
		if got := programLine(c.r, c.number); got != c.want {
			t.Errorf("the line is %q, want %q", got, c.want)
		}
	}
}

func TestTheRateOfARegulationInWords(t *testing.T) {
	for _, c := range []struct {
		r    dayplan.Regulation
		want string
	}{
		{dayplan.Regulation{Recorded: true, Kind: dayplan.KindGDP, Rates: []int{3}}, "from the record"},
		{dayplan.Regulation{Kind: dayplan.KindMIT, Miles: 20, Rates: []int{3}}, "20 miles in trail"},
		{dayplan.Regulation{Kind: dayplan.KindReroute, Rates: []int{3}}, "a route around the airspace"},
		{dayplan.Regulation{Kind: dayplan.KindGDP, Rates: []int{3, 6}, NormalRate: 6, Rate: 3}, "3/6 of 6 an hour"},
		{dayplan.Regulation{Kind: dayplan.KindGS, NormalRate: 6}, "none, then 6 an hour"},
		{dayplan.Regulation{Rate: 3, NormalRate: 6}, "3 of 6 an hour"},
	} {
		if got := rateText(c.r); got != c.want {
			t.Errorf("the rate of %+v is %q, want %q", c.r, got, c.want)
		}
	}
}

func TestWhatOperationsFileForAFlightInAProgram(t *testing.T) {
	if got := edctLine(dayplan.Flight{CTOT: 14*60 + 5, ATFM: 40, Program: dayplan.KindGDP, Regulation: "KORDA26A", CTA: 15*60 + 20}); got != "EDCT 1405 (+40) · GDP KORDA26A · CTA 1520" {
		t.Errorf("a flight of a ground delay program: %q", got)
	}
	if got := edctLine(dayplan.Flight{CTOT: 14*60 + 5, ATFM: 40, Program: dayplan.KindGS, Regulation: "KORDGS26"}); got != "EDCT 1405 (+40) · GS KORDGS26" {
		t.Errorf("a flight of a ground stop: %q", got)
	}
	for kind, want := range map[string]string{dayplan.KindGDP: "ground delay program", dayplan.KindGS: "ground stop", dayplan.KindAFP: "airspace flow program",
		dayplan.KindMIT: "miles-in-trail restriction", dayplan.KindReroute: "reroute", "": "regulation"} {
		if got := kindName(kind); got != want {
			t.Errorf("the kind %q is %q, want %q", kind, got, want)
		}
	}
}

// What an event that asks the command centre for an initiative becomes.
func TestAnEventForTheCommandCentre(t *testing.T) {
	s := &Sim{airports: map[string]world.Airport{
		"ORD": {IATA: "ORD", Country: "United States", Lat: 41.98, Lon: -87.90},
		"YYZ": {IATA: "YYZ", Country: "Canada", Lat: 43.68, Lon: -79.63}}}
	// A program with a called rate keeps the fraction that the event has.
	// With no rate and no fraction, the fraction is a half.
	fl, err := s.flowOf(nocEvent{Kind: "gdp", Airport: "ORD", Start: 840, Duration: 120, Called: 40, Factor: 1.5, Wx: " Snow ", DistanceNM: 1200,
		Centres: []string{" zny ", ""}, Airports: []string{"yyz"}, Exempt: []string{"teb"}})
	want := dayplan.Flow{Kind: "gdp", Airport: "ORD", Start: 840, End: 960, Rate: 40, Factor: 1.5, Wx: "snow",
		Scope: dayplan.Scope{DistanceNM: 1200, Centres: []string{"ZNY"}, Airports: []string{"YYZ"}, Exempt: []string{"TEB"}}}
	if err != nil || !reflect.DeepEqual(fl, want) {
		t.Errorf("a program with a called rate is %+v, %v: want %+v", fl, err, want)
	}
	for _, factor := range []float64{0, 1, -0.2, 1.5} {
		if fl, _ := s.flowOf(nocEvent{Kind: "gdp", Airport: "ORD", Factor: factor}); fl.Factor != 0.5 || fl.Rate != 0 {
			t.Errorf("a program with the fraction %v and no rate has %v and the rate %d, want a half", factor, fl.Factor, fl.Rate)
		}
	}
	if fl, _ := s.flowOf(nocEvent{Kind: "gdp", Airport: "ORD", Factor: 0.3, Called: -4, DistanceNM: -5}); fl.Factor != 0.3 || fl.Rate != 0 || fl.Scope.DistanceNM != 0 {
		t.Errorf("a program with the fraction 0.3 is %+v", fl)
	}
	// An airport that the world does not have, and an airport of Canada.
	for _, kind := range []string{"gdp", "mit"} {
		if _, err := s.flowOf(nocEvent{Kind: kind, Airport: "XXX"}); err == nil || !strings.Contains(err.Error(), `no airport "XXX"`) {
			t.Errorf("a %s at an airport that the world does not have: %v", kind, err)
		}
		if _, err := s.flowOf(nocEvent{Kind: kind, Airport: "YYZ"}); err == nil || !strings.Contains(err.Error(), "YYZ is not in the United States") {
			t.Errorf("a %s at Toronto: %v", kind, err)
		}
	}
	// Miles-in-trail with no miles are 20 miles. A program takes no miles.
	if fl, _ := s.flowOf(nocEvent{Kind: "mit", Airport: "ORD", From: []string{" zid", " "}}); fl.Miles != 20 || !reflect.DeepEqual(fl.From, []string{"ZID"}) {
		t.Errorf("miles-in-trail with no miles: %+v", fl)
	}
	for _, from := range []string{"z", "abcdef", "k-ord"} {
		if _, err := s.flowOf(nocEvent{Kind: "reroute", Airport: "ORD", From: []string{"zid", from}}); err == nil || !strings.Contains(err.Error(), "is neither") {
			t.Errorf("a reroute for the departures of %q: %v", from, err)
		}
	}
	if fl, _ := s.flowOf(nocEvent{Kind: "mit", Airport: "ORD", Miles: 35}); fl.Miles != 35 {
		t.Errorf("miles-in-trail of 35 miles: %+v", fl)
	}
	if fl, _ := s.flowOf(nocEvent{Kind: "gdp", Airport: "ORD"}); fl.Miles != 0 {
		t.Errorf("a program has %d miles", fl.Miles)
	}
	// An airspace: its centre is a place, or the place of an airport. It
	// has 150 km when the event has no radius, and 1,000 km at the most.
	for _, kind := range []string{"afp", "reroute"} {
		fl, err := s.flowOf(nocEvent{Kind: kind, Name: " fcajx7 ", Airport: "ORD", Lat: 33.5, Lon: -78, RadiusKM: 250})
		if err != nil || fl.Area != (dayplan.Area{Lat: 33.5, Lon: -78, RadiusKM: 250}) || fl.Airport != "" || fl.Name != "FCAJX7" {
			t.Errorf("an %s about a place is %+v, %v", kind, fl, err)
		}
		fl, err = s.flowOf(nocEvent{Kind: kind, Airport: "ORD"})
		if err != nil || fl.Area != (dayplan.Area{Lat: 41.98, Lon: -87.90, RadiusKM: 150}) {
			t.Errorf("an %s about an airport is %+v, %v", kind, fl, err)
		}
		if fl, _ := s.flowOf(nocEvent{Kind: kind, Lat: 33.5, RadiusKM: 5000}); fl.Area != (dayplan.Area{Lat: 33.5, RadiusKM: 1000}) {
			t.Errorf("an %s of 5,000 km is %+v", kind, fl.Area)
		}
		if fl, _ := s.flowOf(nocEvent{Kind: kind, Lon: -78, RadiusKM: 1000}); fl.Area != (dayplan.Area{Lon: -78, RadiusKM: 1000}) {
			t.Errorf("an %s of 1,000 km on the equator is %+v", kind, fl.Area)
		}
		if _, err := s.flowOf(nocEvent{Kind: kind, Airport: "XXX"}); err == nil || !strings.Contains(err.Error(), "needs the centre of its airspace") {
			t.Errorf("an %s with no place: %v", kind, err)
		}
	}
}
