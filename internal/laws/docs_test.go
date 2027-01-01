package laws

import (
	"os"
	"strings"
	"testing"
)

const docsPath = "../../docs/laws.md"

// docs/laws.md has each machine as its table and its diagram, between the
// mark of the machine and the end mark, and each law with its sentence. A
// machine that is registered and is not in the docs fails this test, and
// so does a table of the docs that is not the table of the code.
//
// LAWS_DOCS=write writes the part of each machine that has its 2 marks in
// the file. A stream that adds a machine adds the 2 marks where its part
// goes, and runs the test 1 time with LAWS_DOCS=write.
func TestTheDocsHaveEachMachineAndEachLaw(t *testing.T) {
	raw, err := os.ReadFile(docsPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	write := os.Getenv("LAWS_DOCS") == "write"
	for _, m := range Machines() {
		mark := DocMark(m)
		i := strings.Index(text, mark)
		if i < 0 {
			t.Errorf("docs/laws.md has no part for the machine %q of the class %q: add the line %s and the line %s", m.Name, m.Class, mark, DocEnd)
			continue
		}
		j := strings.Index(text[i:], DocEnd)
		if j < 0 {
			t.Errorf("the part of %q in docs/laws.md has no end mark", m.Name)
			continue
		}
		want := mark + "\n\n" + Doc(m) + "\n"
		if got := text[i : i+j]; got != want {
			if write {
				text = text[:i] + want + text[i+j:]
				continue
			}
			t.Errorf("the part of %q in docs/laws.md is not the machine of the code: run the test with LAWS_DOCS=write", m.Name)
		}
	}
	if write {
		if err := os.WriteFile(docsPath, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range Rules {
		if !strings.Contains(text, "| "+string(r.Law)+" | "+r.Name+" | "+r.Sentence+" |") {
			t.Errorf("docs/laws.md has no row for %s with its name and its sentence: | %s | %s | %s |", r.Law, r.Law, r.Name, r.Sentence)
		}
	}
}
