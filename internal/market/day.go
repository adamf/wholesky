package market

import "time"

// The travellers of a day of the calendar.
//
// The Transportation Security Administration of the United States
// publishes the count of the passengers at its checkpoints for each day.
// The table of 2025 has 365 days and 906,735,976 passengers
// (https://www.tsa.gov/travel/passenger-volumes/2025, read on 25 December
// 2026). weekdayAll is the mean of each day of the week over the mean of
// all days, and monthAll the mean day of each month over it. A Sunday
// has 1.102 of the mean day and a Tuesday 0.871. July has 1.105 and
// January 0.854.
//
// The count does not say why a passenger travels. Airlines for America
// has 25 to 30 per cent of the passengers of the United States on
// business (https://www.airlines.org/dataset/air-travelers-in-america-annual-survey),
// and BusinessShare is the middle of that. No public figure for the
// share of business by the day of the week or by the month was read.
// weekdayBusiness and monthBusiness are the world's numbers. A trip on
// business is made from Monday to Friday, most on Monday and Thursday,
// and fewer are made in July, August and December. The quarters of
// monthBusiness follow the trips on business of the residents of Canada
// in 2023, by all means of transport: 0.98, 1.10, 0.89 and 1.04 of the
// mean quarter (Statistics Canada,
// https://www150.statcan.gc.ca/n1/daily-quotidien/230825/t001c-eng.htm
// and the 3 tables after it).
//
// The leisure travellers of a day are what the count leaves: the count
// less the share on business at the business factor. A market with
// BusinessShare of its travellers on business therefore has the count's
// own factor on each day of the week, and in each month. The factor of a
// date is the factor of its day of the week multiplied by that of its
// month.
//
// The count is of 1 country and 1 year. November 2025 has the flight cuts
// of a government shutdown, and its factor is probably low.
//
// The count of a month is not the travellers for each seat of the world.
// An airline flies fewer seats in a month with fewer travellers, and the
// schedule of the world is the same in each month. The Bureau of
// Transportation Statistics publishes the seats and the passengers of
// each month, by carrier and segment, in its table T-100 Segment (All
// Carriers) (https://www.transtats.bts.gov/DL_SelectFields.aspx?gnoyr_VQ=FMG).
// scripts/t100_months.py works the months out from the files of the
// table. The 12 files of July 2025 to June 2026 have, in scheduled
// passenger service to, from and in the United States, 3,777,161 seats
// on the mean day. The mean day of January 2026 has
// 3,392,103 seats, which is 0.898 of that, and the mean day of July 2025
// has 4,067,988, which is 1.077. The passengers of the same files are
// within 0.03 of the count of the checkpoints in each month: 0.853 in
// January and 1.127 in July. monthSeats is the seats of the mean day of
// each month over the mean day of the 12 months.
//
// The travellers of a date are for the seats of the world's schedule. So
// each factor of a month is divided by the seats of that month: a
// January day has 0.854 / 0.898 = 0.951 of the travellers of the mean
// day, and a July day 1.105 / 1.077 = 1.026. Until 30 December 2026 the
// world gave a January day 0.854 of the travellers for each seat that it
// flies on the mean day.
//
// No public table of the seats of each day of the week was read. The
// schedule of the world has its own days of the week (world.Flight.Days),
// so the factor of a day of the week stays the count's.

// BusinessShare is the share of travellers on business that the factors
// of leisure are worked out with.
const BusinessShare = 0.275

// The factors, each from Monday to Sunday or from January to December.
var (
	weekdayAll      = [7]float64{1.056, 0.871, 0.914, 1.065, 1.079, 0.916, 1.102}
	weekdayBusiness = [7]float64{1.30, 1.15, 1.15, 1.30, 1.10, 0.40, 0.60}
	monthAll        = [12]float64{0.854, 0.900, 1.003, 0.996, 1.031, 1.097, 1.105, 1.043, 0.967, 1.027, 0.963, 1.005}
	monthBusiness   = [12]float64{0.95, 1.00, 1.05, 1.05, 1.08, 1.02, 0.85, 0.85, 1.08, 1.12, 1.05, 0.90}
	monthSeats      = [12]float64{0.898, 0.941, 1.003, 1.027, 1.015, 1.051, 1.077, 1.035, 0.977, 1.008, 0.971, 0.992}
)

// leisure is the factor of the leisure travellers where all travellers
// have the factor all and those on business the factor business.
func leisure(all, business float64) float64 {
	return (all - BusinessShare*business) / (1 - BusinessShare)
}

// monday is a day of the week as a place in the tables: 0 for Monday.
func monday(day time.Weekday) int { return (int(day) + 6) % 7 }

// DayDemand is the travellers of a date against an ordinary day, for the
// seats of a schedule that is the same in each month: a factor for those
// on business and one for those on leisure. Each is the factor of the
// count over the seats that the airlines fly in the month (monthSeats).
// Both are 1 for the zero time, which is a day with no calendar.
func DayDemand(date time.Time) (business, leisureFactor float64) {
	if date.IsZero() {
		return 1, 1
	}
	d, m := monday(date.Weekday()), int(date.Month())-1
	seats := monthSeats[m]
	return weekdayBusiness[d] * monthBusiness[m] / seats, leisure(weekdayAll[d], weekdayBusiness[d]) * leisure(monthAll[m], monthBusiness[m]) / seats
}

// OnDay is a market's travellers on a date: the mix with the share on
// business of that date, and the count of the travellers against an
// ordinary day.
func (m Mix) OnDay(date time.Time) (Mix, float64) {
	b, l := DayDemand(date)
	volume := m.Business*b + (1-m.Business)*l
	if volume > 0 {
		m.Business = m.Business * b / volume
	}
	return m, volume
}

// The kinds of day. A carrier keeps its record of a flight by the kind of
// the day, because the travellers of the 2 kinds differ.
const (
	Busy  = "busy"
	Quiet = "quiet"
)

// KindOfDay is the kind of a date: Quiet for a day of the week on which
// the count of passengers is under the mean day (Tuesday, Wednesday and
// Saturday), and Busy for the others. It is "" for the zero time.
func KindOfDay(date time.Time) string {
	switch {
	case date.IsZero():
		return ""
	case weekdayAll[monday(date.Weekday())] < 1:
		return Quiet
	}
	return Busy
}
