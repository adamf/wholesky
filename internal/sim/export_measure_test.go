package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/world"
)

// What the export of a carrier's day takes, on a world file. Run it with
// WHOLESKY_WORLD=thanksgiving.json and -v. WHOLESKY_CARRIERS names the
// carriers of the world file to measure, and is UA when it is not set.
// The figures are in docs/run-a-carrier.md.
//
// Each carrier's flights are filled to 85 per cent, and the day is read
// at its end: each flight that the day's plan does not cancel has left
// and is at its gate. For each set of the export the test says the rows,
// the bytes as CSV and as JSON lines, the time to make the table and to
// write it, and the bytes that the world keeps for the closed day.
//
// It is a measurement, and it holds the export to the scorecard: the
// flights are the scorecard's flights, the delay minutes over 15 of the
// flights that left are its delay minutes, the cost lines sum to its
// cost, and the fares of the flights' rows of the bookings are its fares.
func TestWhatAnExportTakesOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"UA"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	var all world.Manifest
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, c := range codes {
		want[c] = true
	}
	m := &world.Manifest{Airports: all.Airports, Replay: all.Replay}
	for _, c := range all.Carriers {
		if want[c.Designator] {
			m.Carriers = append(m.Carriers, c)
		}
	}
	for _, f := range all.Flights {
		if want[f.Carrier] {
			m.Flights = append(m.Flights, f)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, err := Boot(ctx, m, Options{GDSCount: 1, Fill: 0.85, FillSeed: 3, IROPSInterval: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	s.clock.Sync(time.Now(), 5*60, 0)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	w := seatWorld{s}
	date := s.exportDate()
	for _, code := range codes {
		if len(s.Flights[code]) == 0 {
			t.Fatalf("the world file has no carrier %s", code)
		}
		started := time.Now()
		sc := w.scoreAt(code, dayEnd)
		t.Logf("%s on %s: %d flights, the scorecard of the closed day in %s", code, date.Format("2 January 2006"), len(s.Flights[code]), time.Since(started).Round(time.Millisecond))
		tables := map[string]*airline.Table{}
		var csvAll, jsonAll, packedAll int
		var took time.Duration
		for _, set := range worldSets {
			start := time.Now()
			tab, err := w.exportOf(code, set, sc, s.today(), date, dayEnd, true)
			if err != nil {
				t.Fatal(err)
			}
			made := time.Since(start)
			var asCSV, asJSON bytes.Buffer
			start = time.Now()
			tab.WriteCSV(&asCSV) //nolint:errcheck
			wroteCSV := time.Since(start)
			start = time.Now()
			tab.WriteJSONL(&asJSON) //nolint:errcheck
			wroteJSON := time.Since(start)
			start = time.Now()
			packed, err := tab.Pack()
			if err != nil {
				t.Fatal(err)
			}
			packedIn := time.Since(start)
			t.Logf("%s %-9s %6d rows: made in %s; CSV %d bytes in %s; JSON lines %d bytes in %s; kept for a closed day as %d bytes in %s", code, set, len(tab.Rows),
				made.Round(100*time.Microsecond), asCSV.Len(), wroteCSV.Round(100*time.Microsecond), asJSON.Len(), wroteJSON.Round(100*time.Microsecond), len(packed.Lines), packedIn.Round(100*time.Microsecond))
			tables[set] = tab
			csvAll, jsonAll, packedAll = csvAll+asCSV.Len(), jsonAll+asJSON.Len(), packedAll+len(packed.Lines)
			took += made + wroteCSV
		}
		start := time.Now()
		kept := s.keepExports(s.today(), map[string]airline.Scorecard{code: sc})
		t.Logf("%s, the 4 sets of the day: %d bytes as CSV, made and written in %s; %d bytes as JSON lines; the world keeps the closed day as %d bytes, made in %s", code,
			csvAll, took.Round(time.Millisecond), jsonAll, kept, time.Since(start).Round(time.Millisecond))
		if kept != packedAll {
			t.Errorf("the world keeps %d bytes for the closed day of %s, and the 4 sets packed are %d", kept, code, packedAll)
		}
		// The export against the scorecard.
		flights := tables["flights"]
		dep, depDelay, cancelled := btsIndex["DepTime"], btsIndex["DepDelayMinutes"], btsIndex["Cancelled"]
		delay, flown, cancels := 0, 0, 0
		for _, r := range flights.Rows {
			if r[cancelled] == 1 {
				cancels++
			}
			if r[dep] == nil {
				continue
			}
			flown++
			if d := r[depDelay].(int); d > 15 {
				delay += d
			}
		}
		if len(flights.Rows) != sc.Flights || flown != sc.Flown || cancels != sc.Cancelled || delay != sc.DelayMin {
			t.Errorf("%s: the export has %d flights, %d flown, %d cancelled and %d delay minutes; the scorecard has %d, %d, %d and %d", code, len(flights.Rows), flown, cancels, delay, sc.Flights, sc.Flown, sc.Cancelled, sc.DelayMin)
		}
		var cost, fares int64
		for _, r := range tables["costs"].Rows {
			cost += r[4].(int64)
		}
		classes, brands := 0, 0
		for _, r := range tables["bookings"].Rows {
			switch r[8] {
			case "flight":
				fares += r[13].(int64)
			case "class":
				classes++
			case "brand":
				brands++
			}
		}
		card := tables["scorecard"].Rows[0]
		if cost != sc.Cost || fares != card[16].(int64) || card[15].(int64) != sc.Revenue {
			t.Errorf("%s: the cost lines sum to %d and the scorecard's cost is %d; the bookings' fares are %d and the scorecard's fares %d of a revenue of %d", code, cost, sc.Cost, fares, card[16], sc.Revenue)
		}
		t.Logf("%s: %d flown, %d cancelled, %d delay minutes, revenue %d cents of which fares %d; the bookings have %d rows by class and %d by brand", code, sc.Flown, sc.Cancelled, sc.DelayMin, sc.Revenue, fares, classes, brands)
	}
}
