package dayplan

import "github.com/adamf/wholesky/internal/world"

// The centres. The contiguous United States has 20 air route traffic
// control centres, and a program of the command centre can take the
// departures of some of them. The world has no map of their boundaries:
// the FAA publishes the boundaries as data files, and no file was opened.
// The plan therefore takes an airport to be in the centre of the nearest
// airport of the table below. An airport near a boundary can be given the
// wrong centre.
//
// Each row of the table is from a page that was read on 24 December 2026.
// An advisory of the FAA's advisories database names an airport with its
// centre in its header (MSP/ZMP), and a route advisory names the airports
// that it leaves out of a centre (ZJX(-CAE -CHS -JAX -SAV)). The
// advisories are those of 23 December 2026 and 9 July 2026
// (https://www.fly.faa.gov/adv/advAdvisoryForm). A centre with no airport
// in those advisories has the airport of the city that it is named for
// (https://en.wikipedia.org/wiki/List_of_U.S._Air_Route_Traffic_Control_Centers).

// Centres is the 20 centres of the contiguous United States, in the order
// in which an advisory lists them.
var Centres = []string{"ZLA", "ZAU", "ZLC", "ZTL", "ZDC", "ZNY", "ZHU", "ZJX", "ZFW", "ZOB", "ZDV", "ZOA", "ZSE", "ZBW", "ZMA", "ZKC", "ZME", "ZID", "ZAB", "ZMP"}

// centreAnchors is airports whose centre a page names.
var centreAnchors = map[string]string{
	// From the headers of advisories.
	"MSP": "ZMP", "JFK": "ZNY", "LGA": "ZNY", "EWR": "ZNY", "PHL": "ZNY", "DEN": "ZDV", "ASE": "ZDV",
	"LAS": "ZLA", "SAN": "ZLA", "MEM": "ZME", "ATL": "ZTL", "DCA": "ZDC", "IAD": "ZDC", "BWI": "ZDC",
	"DFW": "ZFW", "SFO": "ZOA", "BOS": "ZBW", "MCO": "ZJX",
	// From the airports that route advisories leave out of a centre.
	"BNA": "ZME", "STL": "ZKC", "DTW": "ZOB", "CHS": "ZJX", "SAV": "ZJX", "CAE": "ZJX", "MYR": "ZJX", "JAX": "ZJX",
	"RSW": "ZMA", "TPA": "ZMA", "CLT": "ZTL", "MSY": "ZHU",
	// From the titles of advisories that name a centre with its airports.
	"ORD": "ZAU", "MDW": "ZAU", "IAH": "ZHU", "HOU": "ZHU", "PHX": "ZAB",
	// The airport of the city that the centre is named for.
	"LAX": "ZLA", "SLC": "ZLC", "CLE": "ZOB", "OAK": "ZOA", "SEA": "ZSE", "MIA": "ZMA", "MCI": "ZKC", "IND": "ZID", "ABQ": "ZAB",
}

// geography is the airports of a schedule by code, and the places of
// those of the table of centres.
type geography struct {
	airports map[string]world.Airport
	anchors  map[string][2]float64
}

func newGeography(airports []world.Airport) *geography {
	g := &geography{airports: make(map[string]world.Airport, len(airports)), anchors: map[string][2]float64{}}
	for _, a := range airports {
		g.airports[a.IATA] = a
		if _, ok := centreAnchors[a.IATA]; ok {
			g.anchors[a.IATA] = [2]float64{a.Lat, a.Lon}
		}
	}
	return g
}

// centre is the centre of an airport of the contiguous United States:
// its own in the table, or that of the nearest airport of the table that
// the schedule has. It is empty for an airport outside the contiguous
// United States.
func (g *geography) centre(a world.Airport) string {
	if !Contiguous(a) {
		return ""
	}
	if c, ok := centreAnchors[a.IATA]; ok {
		return c
	}
	best, bestKM := "", 0.0
	for code, at := range g.anchors {
		if km := distKM(a.Lat, a.Lon, at[0], at[1]); best == "" || km < bestKM || (km == bestKM && code < best) {
			best, bestKM = code, km
		}
	}
	return centreAnchors[best]
}

// CentreOf is the centre of an airport of the plan's schedule, by its
// code. It is empty for an airport outside the contiguous United States.
func (p *Plan) CentreOf(m *world.Manifest, iata string) string {
	if p == nil {
		return ""
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	g := p.geo(m)
	return g.centre(g.airports[iata])
}
