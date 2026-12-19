package sim

import (
	"context"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"
)

// WHOLESKY_TEST_DAY=MM-DD runs the suite's synthetic worlds on that day
// and month. Who comes for a flight, which aircraft goes technical and
// what the weather does are drawn from the date, so a test that passes
// today can fail on another day. The suite is run on several dates before
// a change to those draws is pushed.
func TestMain(m *testing.M) {
	if v := os.Getenv("WHOLESKY_TEST_DAY"); v != "" {
		d, err := time.Parse("2006-01-02", "2000-"+v)
		if err != nil {
			panic("WHOLESKY_TEST_DAY is MM-DD: " + err.Error())
		}
		defaultDay = d
	}
	os.Exit(m.Run())
}

// A world that names its day flies that day and month, on the next such
// date, and says so in its books.
func TestAWorldFliesTheDayItNames(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Day: time.Date(2000, 6, 8, 0, 0, 0, 0, time.UTC), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	d := s.BookingDate
	if d.Month() != time.June || d.Day() != 8 {
		t.Fatalf("the world flies %s, want 8 June", d.Format("2 January 2006"))
	}
	now := time.Now().UTC()
	if d.Before(now.AddDate(0, 0, -1)) || d.After(now.AddDate(1, 0, 1)) {
		t.Errorf("8 June resolved to %s, which is not the next one after %s", d.Format("2006-01-02"), now.Format("2006-01-02"))
	}
	// A world that names no day flies 30 days from now.
	s2, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	if !defaultDay.IsZero() {
		return // the suite itself was given a day
	}
	want := now.AddDate(0, 0, 30)
	if got := s2.BookingDate; got.YearDay() != want.YearDay() && got.YearDay() != want.AddDate(0, 0, 1).YearDay() {
		t.Errorf("a world that names no day flies %s, want %s", got.Format("2006-01-02"), want.Format("2006-01-02"))
	}
}
