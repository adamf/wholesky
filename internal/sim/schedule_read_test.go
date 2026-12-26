package sim

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestTheScheduleIsReadInOnePlace holds the rule of calendar.go. The
// schedule has the flights of each day of the week, and a loop over it
// takes a flight that is off as a flight of the day. So the code of this
// package asks for the flights of today (flying) or for the timetable by
// name, and only calendar.go reads the schedule itself.
func TestTheScheduleIsReadInOnePlace(t *testing.T) {
	raw := regexp.MustCompile(`\b(s|Sim)\.(Manifest\.)?Flights\b`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 50 {
		t.Fatalf("the files of the package: %d, %v", len(files), err)
	}
	read := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if !raw.MatchString(code) {
				continue
			}
			if name == "calendar.go" {
				read++
				continue
			}
			t.Errorf("%s:%d reads the schedule itself: %s\n\ts.flying(code) has the carrier's flights of today, and s.timetable(code) has each flight of its week (calendar.go)", name, i+1, strings.TrimSpace(line))
		}
	}
	// The test reads the files that it thinks it reads: calendar.go has
	// the schedule in its 5 lists.
	if read != 5 {
		t.Errorf("calendar.go reads the schedule on %d lines, and the test knows 5: flyingOn, timetable, timetables, everyFlight and flightsOn", read)
	}
}
