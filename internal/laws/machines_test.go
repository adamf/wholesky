package laws

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
)

// The data of the diagrams. The pages of the laws and the plates of the
// atlas draw each machine, and no hand copies a table for them: this test
// writes the registered machines to 1 file of the atlas's data, and
// scripts/atlas.py draws from that file.
const (
	machinesPath = "../../docs/atlas/machines.json"
	examplesPath = "../../docs/atlas/machine-examples.json"
	diagramsDir  = "../../docs/laws/"
)

type machinesData struct {
	About    string        `json:"about"`
	Machines []machineData `json:"machines"`
}

type machineData struct {
	ID     string            `json:"id"`
	Class  Class             `json:"class"`
	Name   string            `json:"name"`
	Start  State             `json:"start"`
	States []State           `json:"states"`
	Ends   []State           `json:"ends"`
	Moves  []json.RawMessage `json:"moves"`
}

// plain writes a value as JSON with the letters of the code: a refusal
// has its quotation marks, and a source its ampersand.
func plain(t *testing.T, v any) []byte {
	t.Helper()
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		t.Fatal(err)
	}
	return bytes.TrimSpace(buf.Bytes())
}

// moveFields is 1 move as the data has it: each field of Move in the order
// of the type, with its name in small letters. A field that the type gets
// later is in the data with no change here. A list with nothing in it is
// an empty list.
func moveFields(t *testing.T, mv Move) json.RawMessage {
	t.Helper()
	v := reflect.ValueOf(mv)
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		if f.Kind() == reflect.Slice && f.IsNil() {
			f = reflect.MakeSlice(f.Type(), 0, 0)
		}
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.Write(plain(t, strings.ToLower(v.Type().Field(i).Name)))
		buf.WriteByte(':')
		buf.Write(plain(t, f.Interface()))
	}
	buf.WriteByte('}')
	return buf.Bytes()
}

const machinesAbout = "The state machines of internal/laws, as the code has them. The test TestTheDocsDataHasEachMachine of that package writes this file, with each field of a move: `LAWS_DOCS=write go test ./internal/laws -run TheDocs`. Do not edit it by hand. scripts/atlas.py draws each machine from it, for the pages of the laws (docs/laws/ID.svg) and for the plates of the atlas. The hints of the drawing are in machine-hints.json, and the examples in machine-examples.json."

// machinesFile is the bytes of docs/atlas/machines.json: each registered
// machine with its class, its name, its start, its states in the order of
// the table, its ends, and each move.
func machinesFile(t *testing.T) []byte {
	t.Helper()
	data := machinesData{About: machinesAbout}
	seen := map[string]string{}
	for _, m := range Machines() {
		id := DocID(m)
		if other, ok := seen[id]; ok || id == "" {
			t.Fatalf("the machines %q and %q have the ID %q: the file of a diagram has the ID as its name", other, m.Name, id)
		}
		seen[id] = m.Name
		md := machineData{ID: id, Class: m.Class, Name: m.Name, Start: m.Start, States: m.States(), Ends: m.Ends(), Moves: []json.RawMessage{}}
		if md.Ends == nil {
			md.Ends = []State{}
		}
		for _, mv := range m.Moves {
			md.Moves = append(md.Moves, moveFields(t, mv))
		}
		data.Machines = append(data.Machines, md)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(data); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// docs/atlas/machines.json is the machines of the code, and each machine
// has the file of its diagram. A table that changes fails this test until
// the file is written again: LAWS_DOCS=write writes it, as it writes the
// parts of the pages. scripts/atlas.py then draws the diagrams, and its
// check fails on a diagram that is not what the file gives.
func TestTheDocsDataHasEachMachine(t *testing.T) {
	want := machinesFile(t)
	if again := machinesFile(t); !bytes.Equal(want, again) {
		t.Fatal("the data of the machines is not the same bytes 2 times")
	}
	got, err := os.ReadFile(machinesPath)
	if !bytes.Equal(got, want) {
		if os.Getenv("LAWS_DOCS") != "write" {
			t.Fatalf("docs/atlas/machines.json is not the machines of the code (%v): run the test with LAWS_DOCS=write, and then scripts/atlas.py", err)
		}
		if err := os.WriteFile(machinesPath, want, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, m := range Machines() {
		if _, err := os.Stat(diagramsDir + DocID(m) + ".svg"); err != nil {
			t.Errorf("the machine %q has no diagram docs/laws/%s.svg: run scripts/atlas.py", m.Name, DocID(m))
		}
	}
}

// The ID of a machine, by hand: small letters, a hyphen for each space,
// and no apostrophe.
func TestTheIDOfAMachine(t *testing.T) {
	for name, want := range map[string]string{
		"the day of a flight":                   "the-day-of-a-flight",
		"what a party knows of a flight's time": "what-a-party-knows-of-a-flights-time",
		"A slot,  of 1 programme ":              "a-slot-of-1-programme",
	} {
		if got := DocID(&Machine{Name: name}); got != want {
			t.Errorf("the ID of %q is %q, want %q", name, got, want)
		}
	}
}

// An example of the atlas: things that move through their machines on 1
// day. docs/atlas/machine-examples.json has them, and each names the test
// whose hand-worked figures it has.
type exampleData struct {
	Things []struct {
		Machine string `json:"machine"`
		Subject string `json:"subject"`
		Begins  State  `json:"begins"`
		Steps   []struct {
			On      Event  `json:"on"`
			Refused bool   `json:"refused"`
			Why     string `json:"why"`
			Says    string `json:"says"`
		} `json:"steps"`
	} `json:"things"`
}

// Each step of each example of the atlas is a move of its machine, from
// the state in which the step before left the thing. A step that the
// example has as refused has the words of the machine's refusal: the plates
// of the atlas quote those words, and a table that changes them fails this
// test. A command to a flight has the refusal of a command (RefuseFlight).
//
// LAWS_DOCS=write puts the words of each refusal in the file as the code
// gives them now. It changes those words and no other byte of the file.
func TestTheDocsExamplesAreMovesOfTheMachines(t *testing.T) {
	raw, err := os.ReadFile(examplesPath)
	if err != nil {
		t.Fatal(err)
	}
	write, changed := os.Getenv("LAWS_DOCS") == "write", false
	var file struct {
		Examples map[string]exampleData `json:"examples"`
	}
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Examples) == 0 {
		t.Fatal("docs/atlas/machine-examples.json has no example")
	}
	byID := map[string]*Machine{}
	for _, m := range Machines() {
		byID[DocID(m)] = m
	}
	for name, ex := range file.Examples {
		for _, th := range ex.Things {
			m := byID[th.Machine]
			if m == nil {
				t.Errorf("%s: %s names the machine %q, which is not registered", name, th.Subject, th.Machine)
				continue
			}
			at := m.Start
			if th.Begins != "" {
				at = th.Begins
				known := false
				for _, s := range m.States() {
					known = known || s == at
				}
				if !known {
					t.Errorf("%s: %s begins as %q, which is no state of %s", name, th.Subject, at, m.Name)
					continue
				}
			}
			for i, st := range th.Steps {
				if st.Refused {
					r := m.Refuse(th.Subject, at, st.On, st.Why)
					if m == FlightDay {
						r = RefuseFlight(th.Subject, at, st.On, st.Why)
					}
					if _, ok := m.Move(at, st.On); ok && st.Why == "" {
						t.Errorf("%s: step %d of %s is refused with no reason, and %s has the move %q from %q", name, i+1, th.Subject, m.Name, st.On, at)
					}
					if st.Says != r.Error() {
						old := append([]byte(`"says": `), plain(t, st.Says)...)
						if write && bytes.Count(raw, old) == 1 {
							raw = bytes.Replace(raw, old, append([]byte(`"says": `), plain(t, r.Error())...), 1)
							changed = true
							continue
						}
						t.Errorf("%s: step %d of %s says\n  %s\nand the machine says\n  %s\nrun the test with LAWS_DOCS=write", name, i+1, th.Subject, st.Says, r.Error())
					}
					continue
				}
				next, err := m.Next(th.Subject, at, st.On)
				if err != nil {
					t.Errorf("%s: step %d of %s is no move of the table: %v", name, i+1, th.Subject, err)
					break
				}
				at = next
			}
		}
	}
	if changed {
		if err := os.WriteFile(examplesPath, raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
