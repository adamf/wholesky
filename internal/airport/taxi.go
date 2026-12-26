package airport

// Taxi is an airport's taxi times in minutes: the mean time from the gate
// to the take-off, and the mean time from the landing to the gate.
// departuresPerDay is the airport's departures a day, for an airport with
// no figure of its own.
//
// An airport of the United States has the means of the on-time record of
// the US Bureau of Transportation Statistics for 1 month (taxiRecord, in
// taxi_bts.go): the mean of the column TaxiOut over the flights that left
// the airport, and the mean of TaxiIn over the flights that came to it.
// The month is that of the recorded day, November 2025: 570,550 flights
// of the reporting carriers, and 321 airports with 30 flights or more
// each way. scripts/taxi_bts.py makes the table from the record, which
// is not in this repository:
// https://transtats.bts.gov/PREZIP/On_Time_Reporting_Carrier_On_Time_Performance_1987_present_2025_11.zip
//
// 10 airports of Europe have the means of EUROCONTROL's Central Office
// for Delay Analysis for the summer season of 2013, the last season that
// it published as a document:
// https://www.eurocontrol.int/sites/default/files/content/documents/official-documents/facts-and-figures/coda-reports/taxi-out-summer-2013.pdf
// and taxi-in-summer-2013.pdf beside it.
//
// An airport that is in neither has EUROCONTROL's means of 2022 for the
// airports of its size (Standard Inputs for Economic Analyses, release
// 10.0.2, table 38.1): 14.1 minutes out and 7.2 in for an airport of more
// than 150,000 movements a year, which is 206 departures a day, and 10.5
// out and 4.8 in for a smaller one.
// https://ansperformance.eu/economics/cba/standard-inputs/latest/chapters/taxiing_times.html
//
// The record has each flight's own taxi times too. The world does not
// read them: the file of the recorded day that this repository has does
// not have those columns.
func Taxi(iata string, departuresPerDay int) (out, in int) {
	if t, ok := taxiRecord[iata]; ok {
		return t[0], t[1]
	}
	if t, ok := taxi[iata]; ok {
		return t[0], t[1]
	}
	if departuresPerDay >= 206 {
		return 14, 7
	}
	return 11, 5
}

// TaxiPublished says the airport's taxi times are its own, from the record
// or from the table, and not the means for an airport of its size.
func TaxiPublished(iata string) bool {
	if _, ok := taxiRecord[iata]; ok {
		return true
	}
	_, ok := taxi[iata]
	return ok
}

// taxi is the airports of Europe with EUROCONTROL's means of the summer of
// 2013.
var taxi = map[string][2]int{
	"LHR": {20, 8},
	"CDG": {15, 9},
	"FRA": {14, 9},
	"AMS": {14, 8},
	"MAD": {16, 9},
	"MUC": {13, 5},
	"ZRH": {12, 5},
	"FCO": {11, 7},
	"BCN": {16, 5},
	"LGW": {16, 7},
}
