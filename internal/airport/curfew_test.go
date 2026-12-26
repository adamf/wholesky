package airport

import (
	"testing"
	"time"
)

// The hours of a night rule, on the airport's own clock. 24 November 2026
// is a Tuesday, the 28th a Saturday and the 29th a Sunday.
func TestANightRuleClosesTheAirportInItsHours(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, time.UTC) }
	cases := []struct {
		airport         string
		at              time.Time
		departure, late bool
		closed          bool
		minutes         int
	}{
		// Santa Ana: no departure from 2200 to 0700. A flight that was
		// planned before and is late has to 2230.
		{"SNA", at(24, 21, 59), true, false, false, 0},
		{"SNA", at(24, 22, 15), true, false, true, 525},
		{"SNA", at(24, 22, 15), true, true, false, 0},
		{"SNA", at(24, 22, 30), true, true, true, 510},
		{"SNA", at(24, 6, 59), true, true, true, 1},
		{"SNA", at(24, 7, 0), true, true, false, 0},
		// Arrivals from 2300, and to 2330 when late.
		{"SNA", at(24, 22, 45), false, false, false, 0},
		{"SNA", at(24, 23, 29), false, true, false, 0},
		{"SNA", at(24, 23, 30), false, true, true, 450},
		// To 0800 on a Sunday morning: from Saturday night, and on the
		// Sunday itself. Monday is 0700 again.
		{"SNA", at(28, 23, 30), true, true, true, 510},
		{"SNA", at(29, 7, 30), true, true, true, 30},
		{"SNA", at(29, 8, 0), true, true, false, 0},
		{"SNA", at(30, 7, 30), true, true, false, 0},
		{"SNA", at(29, 23, 30), true, true, true, 450},
		// San Diego: departures from 2330 to 0630, and no rule for
		// arrivals.
		{"SAN", at(24, 23, 45), true, true, true, 405},
		{"SAN", at(24, 2, 0), false, true, false, 0},
		// Frankfurt: a late landing may land to 2400, and a late take-off
		// has no such leave.
		{"FRA", at(24, 23, 30), false, true, false, 0},
		{"FRA", at(24, 23, 30), false, false, true, 330},
		{"FRA", at(24, 0, 10), false, true, true, 290},
		{"FRA", at(24, 23, 5), true, true, true, 355},
		{"FRA", at(24, 5, 0), true, true, false, 0},
		// Munich: from 0000 to 0500.
		{"MUC", at(24, 23, 59), true, true, false, 0},
		{"MUC", at(24, 0, 21), true, true, true, 279},
		// Geneva: from 2400, and to 0030 when late.
		{"GVA", at(24, 0, 29), false, true, false, 0},
		{"GVA", at(24, 0, 30), false, true, true, 330},
	}
	for _, c := range cases {
		rule, ok := CurfewOf(c.airport)
		if !ok {
			t.Fatalf("%s has no night rule", c.airport)
		}
		closed, minutes := rule.Closed(c.at, c.departure, c.late)
		if closed != c.closed || minutes != c.minutes {
			t.Errorf("%s at %s, departure %v, late %v: closed %v for %d minutes, want %v for %d", c.airport, c.at.Format("Mon 1504"), c.departure, c.late, closed, minutes, c.closed, c.minutes)
		}
	}
	// A ban that begins after midnight, with a longer Sunday morning:
	// from 0100 to 0500, and to 0600 on a Sunday.
	late := Curfew{DepFrom: 60, DepTo: 300, Sunday: 60}
	for _, c := range []struct {
		at      time.Time
		closed  bool
		minutes int
	}{{at(29, 0, 30), false, 0}, {at(29, 5, 30), true, 30}, {at(29, 6, 0), false, 0}, {at(30, 5, 30), false, 0}, {at(28, 23, 0), false, 0}} {
		if closed, minutes := late.Closed(c.at, true, false); closed != c.closed || minutes != c.minutes {
			t.Errorf("a ban from 0100 at %s: closed %v for %d minutes, want %v for %d", c.at.Format("Mon 1504"), closed, minutes, c.closed, c.minutes)
		}
	}
	// The leave for a late flight can run past midnight: a ban on
	// landings from 2350 with 30 minutes for a late flight begins at 0020
	// for it. A rule with no hours for landings has none, whatever leave
	// it names.
	past := Curfew{ArrFrom: 23*60 + 50, ArrTo: 300, ArrGrace: 30}
	if closed, _ := past.Closed(at(24, 0, 10), false, true); closed {
		t.Error("a late flight may land at 0010 when its leave runs to 0020")
	}
	if closed, minutes := past.Closed(at(24, 0, 20), false, true); !closed || minutes != 280 {
		t.Errorf("a late flight may not land at 0020: closed %v for %d minutes, want 280", closed, minutes)
	}
	if closed, _ := (Curfew{DepFrom: 1410, DepTo: 390, ArrGrace: 30}).Closed(at(24, 1, 0), false, true); closed {
		t.Error("a rule with no hours for landings closed the airport to one")
	}
	// Heathrow and Washington National have rules that are not bans.
	for _, ap := range []string{"LHR", "DCA", "ORD"} {
		if _, ok := CurfewOf(ap); ok {
			t.Errorf("%s has no ban", ap)
		}
	}
	for _, ap := range Curfews() {
		if c, _ := CurfewOf(ap); c.Rule == "" || (c.DepFrom == c.DepTo && c.ArrFrom == c.ArrTo) {
			t.Errorf("%s: a rule with no document or no hours: %+v", ap, c)
		}
	}
}

// The taxi times of the record, of the table and of an airport's size.
// The record's rows are means of November 2025, a half up: New York JFK
// 26.66 out of 8,382 flights and 9.83 in of 8,374, St. Louis 12.68 and
// 5.52, Chicago O'Hare 27.78 and 20.28, Chicago Midway 16.33 and 5.00,
// and Abilene, a small airport, 14.31 and 4.36 of 136 flights each way.
func TestAnAirportsTaxiTimes(t *testing.T) {
	for _, c := range []struct {
		airport  string
		perDay   int
		out, in  int
		ownTimes bool
	}{
		{"JFK", 500, 27, 10, true}, {"STL", 100, 13, 6, true}, {"ORD", 1200, 28, 20, true},
		{"MDW", 250, 16, 5, true}, {"ABI", 5, 14, 4, true}, {"MUC", 400, 13, 5, true},
		{"XXX", 206, 14, 7, false}, {"XXX", 205, 11, 5, false}, {"XXX", 0, 11, 5, false},
	} {
		if out, in := Taxi(c.airport, c.perDay); out != c.out || in != c.in || TaxiPublished(c.airport) != c.ownTimes {
			t.Errorf("%s with %d departures a day: %d out and %d in, want %d and %d", c.airport, c.perDay, out, in, c.out, c.in)
		}
	}
}

// The record's table is of 1 month and of the airports that the script
// keeps, each time is one that an aircraft can taxi in, and no airport is
// in 2 tables.
func TestTheTaxiTimesOfTheRecord(t *testing.T) {
	if taxiRecordMonth != "2025-11" || len(taxiRecord) != 321 {
		t.Errorf("the record is of %s with %d airports, want 2025-11 with 321", taxiRecordMonth, len(taxiRecord))
	}
	for ap, m := range taxiRecord {
		if m[0] < 8 || m[0] > 32 || m[1] < 3 || m[1] > 20 {
			t.Errorf("%s: %d out and %d in are outside the record's own range, 8 to 32 and 3 to 20", ap, m[0], m[1])
		}
		if _, ok := taxi[ap]; ok {
			t.Errorf("%s is in the record and in the table of Europe", ap)
		}
	}
	if len(taxi) != 10 {
		t.Errorf("%d airports of Europe, want 10", len(taxi))
	}
}
