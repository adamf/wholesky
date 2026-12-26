package airport

import "time"

// The climate of an airport is its mean temperature of each month of the
// year (climateRecord, in climate_ghcn.go). The figures are of the Global
// Historical Climatology Network of the National Oceanic and Atmospheric
// Administration of the United States: the adjusted monthly mean
// temperatures of version 4 (GHCN-M), over the years 1991 to 2020.
// scripts/climate_ghcn.py makes the table from the record, which is not in
// this repository:
// https://www.ncei.noaa.gov/pub/data/ghcn/v4/ghcnm.tavg.latest.qcf.tar.gz
//
// An airport has, for each month, the mean of the nearest station that has
// 20 of the 30 years or more for that month. The table has an airport only
// when each of those stations is no more than 150 km from it. That limit
// is the world's number. An airport with no such station has no
// temperature, and the world draws no snow there (internal/dayplan,
// climate.go).
//
// The temperature is that of the station. The world has no elevation for
// an airport, and does not correct for the difference in height.

// climateRow is 1 airport's row of the table.
type climateRow struct {
	// t is the mean temperature of each month in tenths of a degree
	// Celsius, January first.
	t [12]int16
	// km is the distance to the furthest of the stations of the row, in
	// kilometres.
	km int
}

// MeanTemp is the mean temperature of a month at an airport, in degrees
// Celsius. ok is false for an airport that the table does not have.
func MeanTemp(iata string, month time.Month) (celsius float64, ok bool) {
	row, ok := climateRecord[iata]
	if !ok || month < time.January || month > time.December {
		return 0, false
	}
	return float64(row.t[month-1]) / 10, true
}

// ClimateStationKM is the distance from an airport to the furthest of the
// stations that its temperatures are from, in kilometres. ok is false for
// an airport that the table does not have.
func ClimateStationKM(iata string) (km int, ok bool) {
	row, ok := climateRecord[iata]
	return row.km, ok
}

// ClimateAirports is the count of the airports that the table has.
func ClimateAirports() int { return len(climateRecord) }
