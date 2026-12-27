package market

import (
	"math"
	"testing"
	"time"
)

func near(a, b float64) bool { return math.Abs(a-b) < 0.0005 }

// A market with BusinessShare of its travellers on business has the
// count's own factor on each day of the week and in each month: the
// leisure factor is what the count leaves. The business factors have a
// mean of 1.
func TestTheFactorsOfADayGiveTheCountOfTheCheckpoints(t *testing.T) {
	var week, year float64
	for d := range weekdayAll {
		week += weekdayBusiness[d]
		if got := BusinessShare*weekdayBusiness[d] + (1-BusinessShare)*leisure(weekdayAll[d], weekdayBusiness[d]); math.Abs(got-weekdayAll[d]) > 1e-12 {
			t.Errorf("day %d of the week: the 2 purposes give %.6f, and the count has %.3f", d+1, got, weekdayAll[d])
		}
		if l := leisure(weekdayAll[d], weekdayBusiness[d]); l <= 0 {
			t.Errorf("day %d of the week has a leisure factor of %.3f", d+1, l)
		}
	}
	for m := range monthAll {
		year += monthBusiness[m]
		if got := BusinessShare*monthBusiness[m] + (1-BusinessShare)*leisure(monthAll[m], monthBusiness[m]); math.Abs(got-monthAll[m]) > 1e-12 {
			t.Errorf("month %d: the 2 purposes give %.6f, and the count has %.3f", m+1, got, monthAll[m])
		}
	}
	if math.Abs(week-7) > 1e-9 || math.Abs(year-12) > 1e-9 {
		t.Errorf("the business factors add to %.3f for the week and %.3f for the year, want 7 and 12", week, year)
	}
}

// The factors of the count are means over the mean day of the year, so
// the days of the year have a mean factor of 1. 2025 has 53 Wednesdays
// and 52 of each other day: 52 x 6.089 + 53 x 0.914 = 365.07. By the
// months, with their days, the sum is 365.00.
func TestTheFactorsOfTheCountHaveAMeanOf1(t *testing.T) {
	days := [7]float64{52, 52, 53, 52, 52, 52, 52}
	var week float64
	for d, f := range weekdayAll {
		week += days[d] * f
	}
	length := [12]float64{31, 28, 31, 30, 31, 30, 31, 31, 30, 31, 30, 31}
	var year float64
	for m, f := range monthAll {
		year += length[m] * f
	}
	if math.Abs(week/365-1) > 0.001 || math.Abs(year/365-1) > 0.001 {
		t.Errorf("the days of 2025 have a mean factor of %.4f by the day of the week and %.4f by the month, want 1", week/365, year/365)
	}
}

// 26 January 2027 is a Tuesday. Business has 1.15 for the day and 0.95
// for the month: 1.0925. Leisure has (0.871 - 0.275 x 1.15) / 0.725 =
// 0.7652 for the day and (0.854 - 0.275 x 0.95) / 0.725 = 0.8176 for the
// month: 0.6256. 18 July 2027 is a Sunday: business 0.60 x 0.85 = 0.51,
// and leisure 1.2924 x 1.2017 = 1.5531.
func TestTheTravellersOfADate(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	sunday := time.Date(2027, 7, 18, 0, 0, 0, 0, time.UTC)
	if tuesday.Weekday() != time.Tuesday || sunday.Weekday() != time.Sunday {
		t.Fatal("the dates of the test are not the days that it says")
	}
	if b, l := DayDemand(tuesday); !near(b, 1.0925) || !near(l, 0.6256) {
		t.Errorf("a Tuesday in January: business %.4f and leisure %.4f, want 1.0925 and 0.6256", b, l)
	}
	if b, l := DayDemand(sunday); !near(b, 0.51) || !near(l, 1.5531) {
		t.Errorf("a Sunday in July: business %.4f and leisure %.4f, want 0.5100 and 1.5531", b, l)
	}
	if b, l := DayDemand(time.Time{}); b != 1 || l != 1 {
		t.Errorf("a day with no calendar: business %.4f and leisure %.4f, want 1 and 1", b, l)
	}
	// A market with 3 travellers in 10 on business. On the Tuesday it has
	// 0.3 x 1.0925 + 0.7 x 0.6256 = 0.7657 of its travellers, and 0.32775
	// of 0.7657 = 0.4281 of them are on business. On the Sunday it has
	// 0.153 + 0.7 x 1.5531 = 1.2402, and 0.1234 on business.
	mix := Mix{Business: 0.30, PaidBusiness: 0.5}
	if on, volume := mix.OnDay(tuesday); !near(volume, 0.7657) || !near(on.Business, 0.4281) || on.PaidBusiness != 0.5 {
		t.Errorf("the market on the Tuesday: %.4f of its travellers, %.4f on business; want 0.7657 and 0.4281", volume, on.Business)
	}
	if on, volume := mix.OnDay(sunday); !near(volume, 1.2402) || !near(on.Business, 0.1234) {
		t.Errorf("the market on the Sunday: %.4f of its travellers, %.4f on business; want 1.2402 and 0.1234", volume, on.Business)
	}
	if on, volume := mix.OnDay(time.Time{}); volume != 1 || on != mix {
		t.Errorf("the market on a day with no calendar: %.4f of its travellers, mix %+v", volume, on)
	}
}

// Tuesday, Wednesday and Saturday are quiet: the count of each is under
// the mean day. The week from Monday 25 January 2027.
func TestTheKindOfADay(t *testing.T) {
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	want := []string{Busy, Quiet, Quiet, Busy, Busy, Quiet, Busy}
	for i, kind := range want {
		day := monday.AddDate(0, 0, i)
		if got := KindOfDay(day); got != kind {
			t.Errorf("a %s is %q, want %q", day.Weekday(), got, kind)
		}
	}
	if got := KindOfDay(time.Time{}); got != "" {
		t.Errorf("a day with no calendar is %q", got)
	}
}
