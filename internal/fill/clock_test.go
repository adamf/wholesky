package fill

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// A booking is made at a minute of a day by the clock of the flight's
// airport.
//
// The same day is filled 3 times. The first fill is the day as it is. In
// the second and the third each flight is 9 hours later on the UTC clock,
// and each airport's clock is 9 hours behind UTC: each flight leaves at
// the same hour at its airport. The second fill has that clock
// (Options.Clock), and each of its bookings is made at the same time as in
// the first. The third has no clock and reads the UTC minute: it has the
// same bookings, and some of them are made at another time.
//
// Until 1 January 2027 the fill had no clock. The desk that moves the
// passengers of a cancelled flight takes the first booked first, so a
// world that was moved by 9 hours gave the last seat of the next flight to
// another passenger than the same world at 00:00 UTC.
func TestABookingIsMadeByTheClockOfTheAirport(t *testing.T) {
	ctx := context.Background()
	m := smallDay()
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	moved := *m
	moved.Flights = append([]world.Flight(nil), m.Flights...)
	for i := range moved.Flights {
		f := &moved.Flights[i]
		f.DepMin, f.ArrMin = (f.DepMin+540)%1440, (f.ArrMin+540)%1440
	}
	clock := func(f world.Flight) int { return (f.DepMin - 540 + 1440) % 1440 }
	hour := func(f world.Flight) int { return clock(f) / 60 }
	made := func(m *world.Manifest, opts Options) map[string]time.Time {
		out := map[string]time.Time{}
		opts.LoadFactor, opts.Seed, opts.Day, opts.Tariff = 0.85, 7, day, tariff.FromManifest(m)
		if _, err := Day(ctx, m, opts, func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
			for _, r := range recs {
				out[carrier+":"+r.RecordLocator] = r.CreatedAt
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
	first := made(m, Options{})
	byClock := made(&moved, Options{Hour: hour, Clock: clock})
	byUTC := made(&moved, Options{Hour: hour})
	if len(first) == 0 || len(byClock) != len(first) || len(byUTC) != len(first) {
		t.Fatalf("the 3 fills have %d, %d and %d bookings; want the same count, over 0", len(first), len(byClock), len(byUTC))
	}
	other, otherUTC := 0, 0
	for locator, at := range first {
		if got, ok := byClock[locator]; !ok || !got.Equal(at) {
			other++
		}
		if got, ok := byUTC[locator]; !ok || !got.Equal(at) {
			otherUTC++
		}
	}
	if other != 0 {
		t.Errorf("with the clock of the airports %d of %d bookings are made at another time than in the first fill; want none", other, len(first))
	}
	if otherUTC == 0 {
		t.Errorf("with no clock each of the %d bookings is made at the same time: the test needs a fill that reads the minute of a flight", len(first))
	}
	t.Logf("%d bookings; with no clock %d are made at another time", len(first), otherUTC)
}
