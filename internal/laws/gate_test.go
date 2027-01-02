package laws

import (
	"os"
	"strings"
	"testing"
)

// excusesOfTheGate is the most laws that the release gate may excuse. It
// gets smaller and not larger: a law comes off the list of
// scripts/gate.sh when its open entry is closed, and this figure with it.
// L4 for the pilots of a night ferry whom no leg carried, and L13 for a
// booking that a distribution system divided, came off the list on 1
// January 2027 with their fixes, and the list has no line. A law that
// the gate is to excuse needs this figure raised by a person who says
// why.
const excusesOfTheGate = 0

// The release gate excuses a law only with an open entry, and its list
// gets shorter.
//
// scripts/gate.sh flies a world past a midnight and asks /invariants.json
// for each law. A law with a breach fails the gate, but for the laws of
// its list EXCUSED: on each line a law, a bar, and the title of an entry
// of docs/known-defects.md. Each law of the list is a law of this
// package, 1 time, and its entry is in an open part of the file. The
// list has no line today.
func TestTheGateExcusesALawOnlyWithAnOpenEntry(t *testing.T) {
	gate, err := os.ReadFile("../../scripts/gate.sh")
	if err != nil {
		t.Fatal(err)
	}
	_, list, found := strings.Cut(string(gate), "\nEXCUSED='\n")
	// The list ends at the line that is a quote alone. A list with no
	// line has that line first.
	list, _, closed := strings.Cut("\n"+list, "\n'\n")
	if !found || !closed {
		t.Fatal("scripts/gate.sh has no list EXCUSED")
	}
	defects, err := os.ReadFile("../../docs/known-defects.md")
	if err != nil {
		t.Fatal(err)
	}
	// The open entries: each part of the file under a heading "## Open".
	open := ""
	for _, part := range strings.Split(string(defects), "\n## ")[1:] {
		if strings.HasPrefix(part, "Open") {
			open += part
		}
	}
	open = strings.Join(strings.Fields(open), " ")
	known := map[string]bool{}
	for _, l := range []Law{Place, OneThing, TakesTime, CrewPlace, HasCrew, NoPast, Causes, Again, Exchanges, Trial, Choice, TrueAnswer, Booking, Cabin} {
		known[string(l)] = true
	}
	lines := strings.Split(strings.TrimSpace(list), "\n")
	if strings.TrimSpace(list) == "" {
		lines = nil
	}
	seen := map[string]bool{}
	for _, line := range lines {
		law, title, ok := strings.Cut(line, "|")
		switch {
		case !ok || title == "":
			t.Errorf("the line %q of the gate's list is not a law, a bar and the title of an entry", line)
		case !known[law] || seen[law]:
			t.Errorf("the gate excuses %q: it is no law of this package, or it is on the list 2 times", law)
		case !strings.Contains(open, "- **"+title):
			t.Errorf("the gate excuses %s with the entry %q, and docs/known-defects.md has no open entry with that title", law, title)
		}
		seen[law] = true
	}
	if len(lines) > excusesOfTheGate {
		t.Errorf("the gate excuses %d laws, and the most that it may is %d: the list gets shorter and not longer", len(lines), excusesOfTheGate)
	}
}
