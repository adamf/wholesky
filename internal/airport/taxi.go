package airport

// Taxi is an airport's taxi times in minutes: the mean time from the gate
// to the take-off, and the mean time from the landing to the gate.
// departuresPerDay is the airport's departures a day, for an airport with
// no figure of its own.
//
// The figures of the table are means that were published for the airport,
// in whole minutes. No one public page has them all, so each row names
// its source:
//
//	B  US Bureau of Transportation Statistics on-time record, domestic
//	   flights, August 2025 to July 2026, as P3 Adaptive tabulates it:
//	   https://p3adaptive.com/tap/flights/which-us-airport-has-the-worst-delays/
//	D  FAA data of 2024, as The Business Journals reviewed it, read at
//	   https://seatacnoise.info/bookmark/where-sea-tac-airport-ranks-for-longest-tarmac-taxi-times/
//	   and https://simpleflying.com/why-chicago-ohare-such-notoriously-long-taxi-times/
//	A  the same record as Upgraded Points tabulates it, with no period
//	   given (December 2024):
//	   https://upgradedpoints.com/news/airports-where-passengers-waste-most-time/
//	T  FAA data of January to August 2026, as the Chicago Tribune gives it:
//	   https://www.aviationpros.com/airport-business/airport-infrastructure-operations/news/55418731/why-this-us-airport-has-the-worst-runway-taxi-times-in-the-country
//	C  EUROCONTROL, Central Office for Delay Analysis, taxi times of the
//	   summer season of 2013, the last season that it published as a
//	   document:
//	   https://www.eurocontrol.int/sites/default/files/content/documents/official-documents/facts-and-figures/coda-reports/taxi-out-summer-2013.pdf
//	   and taxi-in-summer-2013.pdf beside it
//
// A US airport with no taxi-in time of its own in these has 9 minutes: the
// mean of 83 US airports in 2024 is 8.71 (D).
//
// An airport that is not in the table has EUROCONTROL's means of 2022 for
// the airports of its size (Standard Inputs for Economic Analyses, release
// 10.0.2, table 38.1): 14.1 minutes out and 7.2 in for an airport of more
// than 150,000 movements a year, which is 206 departures a day, and 10.5
// out and 4.8 in for a smaller one.
// https://ansperformance.eu/economics/cba/standard-inputs/latest/chapters/taxiing_times.html
//
// The record of each flight's own taxi times is public too: the on-time
// record of the Bureau of Transportation Statistics has the columns
// TaxiOut, TaxiIn, WheelsOff and WheelsOn. The file of the recorded day
// that this repository has does not have them.
func Taxi(iata string, departuresPerDay int) (out, in int) {
	if t, ok := taxi[iata]; ok {
		return t[0], t[1]
	}
	if departuresPerDay >= 206 {
		return 14, 7
	}
	return 11, 5
}

// TaxiPublished says the airport's taxi times are from the table, and not
// the means for an airport of its size.
func TaxiPublished(iata string) bool {
	_, ok := taxi[iata]
	return ok
}

var taxi = map[string][2]int{
	"ORD": {28, 21}, // B
	"JFK": {28, 11}, // B
	"EWR": {25, 10}, // B
	"LGA": {26, 9},  // B
	"SFO": {23, 9},  // B
	"MIA": {22, 10}, // B
	"SEA": {22, 13}, // B
	"PHL": {22, 8},  // B
	"DCA": {22, 8},  // B
	"IAD": {22, 8},  // B
	"CLT": {23, 13}, // D
	"DFW": {19, 13}, // A out, D in
	"SAN": {21, 9},  // D out
	"MDW": {14, 5},  // A out, T in
	"ATL": {16, 9},  // A
	"DEN": {21, 9},  // A
	"LAX": {19, 9},  // A
	"PHX": {17, 9},  // A
	"IAH": {19, 9},  // A
	"MCO": {19, 9},  // A
	"BOS": {21, 9},  // A
	"MSP": {19, 9},  // A
	"DTW": {20, 9},  // A
	"LAS": {18, 9},  // A
	"BWI": {17, 9},  // A
	"SLC": {21, 9},  // A
	"FLL": {19, 9},  // A
	"TPA": {16, 9},  // A
	"BNA": {17, 9},  // A
	"AUS": {16, 9},  // A
	"HNL": {16, 9},  // A
	"PDX": {16, 9},  // A
	"STL": {13, 9},  // A
	"LHR": {20, 8},  // C
	"CDG": {15, 9},  // C
	"FRA": {14, 9},  // C
	"AMS": {14, 8},  // C
	"MAD": {16, 9},  // C
	"MUC": {13, 5},  // C
	"ZRH": {12, 5},  // C
	"FCO": {11, 7},  // C
	"BCN": {16, 5},  // C
	"LGW": {16, 7},  // C
}
