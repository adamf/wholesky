package sim

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// A world whose aircraft have a line for each day of the week is flown
// with the calendar, also when the options do not ask for it.
//
// In such a manifest (world.Manifest.Lines is world.LinesByWeek) an
// aircraft flies 1 rotation on Monday and another on Tuesday at the same
// hour. With each flight on each day the aircraft has the legs of 7 days
// on 1: in the world by the local clock of 1 January 2027, 589 aircraft
// then broke the laws of an aircraft's day. The manifest said how it is
// flown and the simulator did not read it.
//
// The small world gets the mark, and 1 of its flights flies on Mondays
// only. It boots on Tuesday 26 January 2027 with no calendar in its
// options: the world has the date, and the flight of Mondays is off.
// The same world with no mark flies that flight (the test of a world with
// no calendar holds that).
func TestAWorldOfWeekLinesIsFlownWithTheCalendar(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	m := smallWorld(t)
	m.Lines = world.LinesByWeek
	var monday world.Flight
	for i, f := range m.Flights {
		if f.Days == "" {
			m.Flights[i].Days = "1"
			monday = m.Flights[i]
			break
		}
	}
	if monday.Number == "" {
		t.Fatal("the small world has no flight with no days")
	}
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, LinkSecret: "keep", EconomyStart: tuesday})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if got := s.calendarDay(); !got.Equal(tuesday) {
		t.Fatalf("a world of week lines flies the date %v, want Tuesday 26 January 2027", got)
	}
	if fate := s.fate.Of(monday); !fate.Off {
		t.Errorf("%s%s flies on Mondays only and is not off on a Tuesday", monday.Carrier, monday.Number)
	}
	flown := 0
	for code := range s.Tenants {
		for _, f := range s.Flights[code] {
			if f.Days == "" && !s.fate.Of(f).Off {
				flown++
			}
		}
	}
	if flown == 0 {
		t.Error("no flight of each day flies on the Tuesday")
	}
}
