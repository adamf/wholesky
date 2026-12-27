package sim

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// The size of the day's files and the time to write and read them, on a
// world file. It is a measurement and holds the files to nothing: run it
// with WHOLESKY_WORLD=world.json and -v.
//
// The whole sky is 103,688 flights and 913,411 crew members of 515
// rosters, with 55,996 duties. On an Apple M2 Max, 23 December 2026, with
// other work on the machine:
//
//	the plan built with its rosters             6.1 s
//	the day read from the plan and the rosters  0.12 s, and 0.21 s with the records
//	the day as gob                              16.8 MB in 0.09 s
//	the day as JSON                             66.5 MB in 0.26 s
//	the day file, compressed                    6.3 MB, written in 0.08 s, read in 0.17 s
//	the day file, not compressed                16.8 MB, written in 0.01 s, read in 0.09 s
//	the file of records, compressed             73.4 MB, written in 0.83 s, read in 0.83 s
//	the file of records, not compressed         183.0 MB, written in 0.09 s, read in 0.02 s
//	the day and the records put back            0.22 s
//
// The figures are of 1 run. The day's files are compressed: the day file
// is written each 6 seconds on a world of this size, and the smaller file
// is 2.7 times less to write for 0.08 s. The records are written once a
// day with the clock held, and compressed they are 110 MB less on a
// volume that holds 2 copies while 1 replaces the other.
//
// On 27 December 2026 the sky that is compiled with the cabins is
// 103,688 flights and 746,003 crew members of 515 rosters, with 50,251
// duties: the cabin crew of a flight follows its seats, and the world
// file of 26 December 2026 has 812,320 members. The day is 19.6
// MB as gob and 115.1 MB as JSON. The day file is 7.5 MB compressed, and
// the file of records is 60.1 MB compressed and 149.5 MB as it is. The
// times were not measured again: the machine had other work.
func TestTheSizeOfTheDaysFilesOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m world.Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	clock := func(what string, fn func()) time.Duration {
		started := time.Now()
		fn()
		took := time.Since(started)
		t.Logf("%-52s %v", what, took.Round(time.Millisecond))
		return took
	}
	var wf *workforce.Workforce
	var p *dayplan.Plan
	clock("the plan built with its rosters", func() {
		wf = workforce.New(&m, day, nil)
		p = dayplan.BuildWith(&m, day, delayFor, dayplan.Options{Staff: wf, MinTurn: minTurn})
	})
	members := 0
	for _, code := range wf.Carriers() {
		members += len(wf.Roster(code).Members)
	}
	_, _, sum := p.Picture()
	t.Logf("%d flights, %d crew members of %d rosters, %d duties, %d flights cancelled", len(m.Flights), members, len(wf.Carriers()), sum.Duties, sum.Cancelled)

	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: &m, Workforce: wf, fate: p, closed: map[string]bool{}}
	var st dayState
	var crew *workforce.State
	clock("the day read from the plan and the rosters", func() { st, _ = s.dayNow(false) })
	clock("the day and the records read", func() { st, crew = s.dayNow(true) })
	var body []byte
	clock("the day as gob", func() {
		if body, err = encodeDay(&st); err != nil {
			t.Fatal(err)
		}
	})
	t.Logf("the day as gob is %.1f MB", float64(len(body))/1e6)
	clock("the day as JSON", func() {
		b, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("the day as JSON is %.1f MB", float64(len(b))/1e6)
	})
	dir := t.TempDir()
	size := func(name string) float64 {
		fi, err := os.Stat(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return float64(fi.Size()) / 1e6
	}
	for _, compress := range []bool{true, false} {
		name := map[bool]string{true: "compressed", false: "not compressed"}[compress]
		clock("the day file written, "+name, func() {
			if err := writeDayFile(filepath.Join(dir, name+".day"), dayStamp{SavedAt: time.Now()}, body, compress); err != nil {
				t.Fatal(err)
			}
		})
		t.Logf("the day file, %s, is %.1f MB", name, size(name+".day"))
		clock("the day file read, "+name, func() {
			if _, _, err := readDayFile(filepath.Join(dir, name+".day")); err != nil {
				t.Fatal(err)
			}
		})
		clock("the file of records written, "+name, func() {
			if err := writeCrewFile(filepath.Join(dir, name+".crew"), time.Now(), crew, compress); err != nil {
				t.Fatal(err)
			}
		})
		t.Logf("the file of records, %s, is %.1f MB", name, size(name+".crew"))
		clock("the file of records read, "+name, func() {
			if _, err := readCrewFile(filepath.Join(dir, name+".crew")); err != nil {
				t.Fatal(err)
			}
		})
	}
	_, back, err := readDayFile(filepath.Join(dir, "compressed.day"))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := readCrewFile(filepath.Join(dir, "compressed.crew"))
	if err != nil {
		t.Fatal(err)
	}
	clock("the day and the records put back", func() {
		if err := wf.Restore(withRecords(*back.Crew, rec)); err != nil {
			t.Fatal(err)
		}
		if err := p.Restore(&m, back.Plan); err != nil {
			t.Fatal(err)
		}
	})
}
