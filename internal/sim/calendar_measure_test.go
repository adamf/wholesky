package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/world"
)

// What a week of the calendar carries, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS is the count of the
// carriers of the world file to sell, the largest first, and is 12 when
// it is not set. WHOLESKY_MONTH is the month of the week, and is 3. The
// figures are in docs/business.md.
//
// The carriers sell the booking windows of 21 days, so that each flight
// has a record of each kind of day. They then sell the 7 days of a week
// from a Monday, each with the flights of its day of the week and the
// travellers of its date. No booking is written and no flight is flown:
// the figures are the seats that are sold before each day.
//
// It is a measurement, and it holds the week to its laws. A Tuesday and a
// Saturday have fewer flights than the other days, which have each
// flight. A day's passengers are no more than its seats.
func TestWhatAWeekOfTheCalendarCarriesOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := &world.Manifest{}
	if err := json.Unmarshal(raw, m); err != nil {
		t.Fatal(err)
	}
	carriers, month := 12, 3
	if v, err := strconv.Atoi(os.Getenv("WHOLESKY_CARRIERS")); err == nil {
		carriers = v
	}
	if v, err := strconv.Atoi(os.Getenv("WHOLESKY_MONTH")); err == nil {
		month = v
	}
	// The first Monday of the month in 2027.
	monday := time.Date(2027, time.Month(month), 1, 0, 0, 0, 0, time.UTC)
	for monday.Weekday() != time.Monday {
		monday = monday.AddDate(0, 0, 1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Minute)
	defer cancel()
	s, err := Boot(ctx, m, Options{Log: slog.New(slog.NewTextHandler(io.Discard, nil)), AllowPrivatePeers: true, LinkSecret: "keep",
		Carriers: carriers, Calendar: true, EconomyStart: monday, Fill: 0.82, FillSeed: 3, NoCrew: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	sell := func(day int64, date time.Time) fill.Plan {
		opts := s.fillOptionsOn(day, date)
		opts.Dry = true
		plan, err := fill.Day(ctx, &world.Manifest{Airports: m.Airports, Flights: s.flightsOn(date)}, opts, nil)
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}
	for back := 21; back >= 1; back-- {
		sell(int64(-back), monday.AddDate(0, 0, -back))
	}
	all := len(s.flightsOn(time.Time{}))
	t.Logf("%d carriers, %d flights; the week from Monday %s", len(s.Tenants), all, monday.Format("2 January 2006"))
	for d := 0; d < 7; d++ {
		date := monday.AddDate(0, 0, d)
		plan := sell(int64(d), date)
		b, l := market.DayDemand(date)
		t.Logf("%-9s %s: %6d flights, %8d seats, %8d passengers booked, %.3f of the seats, fares $%d; travellers %.3f on business and %.3f on leisure; %s",
			date.Weekday(), date.Format("2006-01-02"), plan.Flights, plan.Seats, plan.Sold, float64(plan.Sold)/float64(max(plan.Seats, 1)), plan.Fares/100, b, l, market.KindOfDay(date))
		quiet := date.Weekday() == time.Tuesday || date.Weekday() == time.Saturday
		if (plan.Flights == all) == quiet || plan.Flights > all {
			t.Errorf("%s has %d flights of %d", date.Weekday(), plan.Flights, all)
		}
		if plan.Sold > plan.Seats || plan.Sold <= 0 {
			t.Errorf("%s has %d passengers for %d seats", date.Weekday(), plan.Sold, plan.Seats)
		}
	}
}
