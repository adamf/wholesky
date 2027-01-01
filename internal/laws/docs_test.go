package laws

import (
	"os"
	"strings"
	"testing"
)

// docsPaths is the pages of the laws: the frame with the classes of the
// streams "laws" and "irops", the page of the money, and the page of the
// cabin. A machine has its part in 1 of them.
var docsPaths = []string{"../../docs/laws.md", "../../docs/laws-money.md", "../../docs/laws-cabin.md"}

// The pages of the laws have each machine as its table and its diagram,
// between the mark of the machine and the end mark, and docs/laws.md has
// each law with its sentence. A machine that is registered and is in none
// of the pages fails this test, and so does a table of a page that is not
// the table of the code.
//
// LAWS_DOCS=write writes the part of each machine that has its 2 marks in
// a page. A stream that adds a machine adds the 2 marks where its part
// goes, and runs the test 1 time with LAWS_DOCS=write.
func TestTheDocsHaveEachMachineAndEachLaw(t *testing.T) {
	texts := map[string]string{}
	for _, path := range docsPaths {
		raw, err := os.ReadFile(path)
		if err != nil {
			if path == docsPaths[0] {
				t.Fatal(err)
			}
			continue
		}
		texts[path] = string(raw)
	}
	write := os.Getenv("LAWS_DOCS") == "write"
	changed := map[string]bool{}
	for _, m := range Machines() {
		mark := DocMark(m)
		path := ""
		for _, p := range docsPaths {
			if strings.Contains(texts[p], mark) {
				path = p
				break
			}
		}
		if path == "" {
			t.Errorf("no page of the laws has a part for the machine %q of the class %q: add the line %s and the line %s", m.Name, m.Class, mark, DocEnd)
			continue
		}
		text := texts[path]
		i := strings.Index(text, mark)
		j := strings.Index(text[i:], DocEnd)
		if j < 0 {
			t.Errorf("the part of %q in %s has no end mark", m.Name, path)
			continue
		}
		want := mark + "\n\n" + Doc(m) + "\n"
		if got := text[i : i+j]; got != want {
			if write {
				texts[path], changed[path] = text[:i]+want+text[i+j:], true
				continue
			}
			t.Errorf("the part of %q in %s is not the machine of the code: run the test with LAWS_DOCS=write", m.Name, path)
		}
	}
	for path := range changed {
		if err := os.WriteFile(path, []byte(texts[path]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	text := texts[docsPaths[0]]
	for _, r := range Rules {
		if !strings.Contains(text, "| "+string(r.Law)+" | "+r.Name+" | "+r.Sentence+" |") {
			t.Errorf("docs/laws.md has no row for %s with its name and its sentence: | %s | %s | %s |", r.Law, r.Law, r.Name, r.Sentence)
		}
	}
}
