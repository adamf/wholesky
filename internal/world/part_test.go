package world

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A part of a manifest has each fact of the whole that is not a list.
//
// The test gives each field of a manifest a value, by its kind, so a
// field that is added later is in it. The 6 fields that a part does not
// have are named: the 5 lists and the record of a day. A part of a world
// by the local clock with the layouts by carrier has that clock and
// those layouts.
func TestAPartOfAManifestKeepsHowItIsRead(t *testing.T) {
	lists := map[string]bool{"Airports": true, "Carriers": true, "Operators": true, "Flights": true, "Spares": true, "Replay": true}
	m := &Manifest{}
	v := reflect.ValueOf(m).Elem()
	for i := 0; i < v.NumField(); i++ {
		f := v.Field(i)
		switch f.Kind() {
		case reflect.String:
			f.SetString("x")
		case reflect.Int, reflect.Int64:
			f.SetInt(7)
		case reflect.Float64:
			f.SetFloat(0.5)
		case reflect.Slice:
			f.Set(reflect.MakeSlice(f.Type(), 1, 1))
		case reflect.Ptr:
			f.Set(reflect.New(f.Type().Elem()))
		case reflect.Struct:
			if _, ok := f.Interface().(time.Time); ok {
				f.Set(reflect.ValueOf(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)))
			}
		}
		if f.IsZero() {
			t.Fatalf("the test gives the field %s no value: add its kind", v.Type().Field(i).Name)
		}
	}
	m.Clock, m.Layouts = ClockLocal, LayoutsByCarrier
	p := reflect.ValueOf(m.Part()).Elem()
	kept := 0
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		switch {
		case lists[name]:
			if !p.Field(i).IsZero() {
				t.Errorf("a part has the %s of the whole", name)
			}
		case !reflect.DeepEqual(p.Field(i).Interface(), v.Field(i).Interface()):
			t.Errorf("a part loses the field %s: it has %v, and the whole %v", name, p.Field(i).Interface(), v.Field(i).Interface())
		default:
			kept++
		}
	}
	if part := m.Part(); part.Clock != ClockLocal || part.Layouts != LayoutsByCarrier || kept != v.NumField()-len(lists) {
		t.Errorf("the part has the clock %q and the layouts %q, and %d fields of the whole", part.Clock, part.Layouts, kept)
	}
	if len(m.Flights) != 1 || m.Replay == nil {
		t.Error("the whole lost a list when a part of it was made")
	}
}

// The schedule file of a part of a world has the cabins that each flight
// names. Emirates' Boeing 777-300ER of a world with the layouts by
// carrier has 324 seats in 4 cabins, F6C38W24Y256. A manifest that is
// made field by field with the flight, and with no layouts written, had
// the configuration Y324 in its schedule file until 31 December 2026: the
// layout of the kind has 304 seats, which are not the flight's, so the
// flight had 1 cabin of its seats. The start pack of a carrier that
// joins a world is written from such a part.
func TestTheScheduleFileOfAPartHasTheCabinsOfItsFlights(t *testing.T) {
	whole := &Manifest{Layouts: LayoutsByCarrier,
		Airports: []Airport{{IATA: "DXB", Country: "AE"}, {IATA: "LHR", Country: "GB"}},
		Carriers: []Carrier{{Designator: "EK", Name: "Emirates", Hub: "DXB"}},
		Flights:  []Flight{{Carrier: "EK", Number: "0001", From: "DXB", To: "LHR", DepMin: 400, ArrMin: 860, BlockMin: 460, KM: 5480, Equipment: "77W", Seats: 354}},
	}
	whole.FitCabins()
	if f := whole.Flights[0]; f.Seats != 324 || f.Cabins != "F6C38W24Y256" {
		t.Fatalf("the flight has %d seats and the cabins %q, want 324 and F6C38W24Y256", f.Seats, f.Cabins)
	}
	day := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	for name, m := range map[string]*Manifest{
		"the whole":                 whole,
		"a part":                    {Layouts: whole.Part().Layouts, Airports: whole.Airports, Carriers: whole.Carriers, Flights: whole.Flights},
		"a copy with no layouts":    {Airports: whole.Airports, Carriers: whole.Carriers, Flights: whole.Flights},
		"a copy of each other kind": {Layouts: "", Clock: ClockLocal, Airports: whole.Airports, Carriers: whole.Carriers, Flights: whole.Flights},
	} {
		var b bytes.Buffer
		if err := WriteSSIM(&b, m, day); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(b.String(), "F6C38W24Y256") || strings.Contains(b.String(), "Y324") {
			t.Errorf("%s: the schedule file does not have the configuration F6C38W24Y256", name)
		}
	}
}

// No manifest is made field by field from another.
//
// The test reads each Go file of the repository. In a file that is not a
// test, outside this package, a manifest is made by a compiler, read
// from a file or made with Part: a composite literal of world.Manifest
// there is a fault. In a test a literal is the usual way to make a small
// world, also from the lists of another. The fault there is the literal
// that takes a fact of how a world is read from another value, as
// Clock: all.Clock: its writer wants the facts of that world, and gets
// those that were fields on the day of the writing.
//
// known is the places that are not yet changed, each with what it loses
// and why that does no harm, or who changes it. A place of known that
// the source no longer has fails the test, so the list does not outlive
// its reasons.
func TestNoManifestIsMadeFieldByFieldFromAnother(t *testing.T) {
	known := map[string]string{
		// It reads a manifest from a file into the value.
		"cmd/worldc/main.go": "read from a file",
		// The UTC days of a list of flights, for 3 tests of the package.
		"internal/workforce/workforce.go": "an empty manifest",
		// The rotations read the flights only; the days are given beside.
		"internal/dayplan/pairing.go": "the flights for the rotations",
		// The measure of the money: the file is not of the fleet stream.
		// The copy has the seed and the clock, and not the layouts.
		"internal/sim/money_measure_test.go": "onlyCarriers",
	}
	root := filepath.Join("..", "..")
	found := map[string]bool{}
	fset := token.NewFileSet()
	for _, dir := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
			own := strings.HasPrefix(rel, "internal/world/")
			test := strings.HasSuffix(rel, "_test.go")
			if own && !test {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(file, func(n ast.Node) bool {
				lit, ok := n.(*ast.CompositeLit)
				if !ok || !isManifest(lit.Type, own) {
					return true
				}
				if test && !copiesAField(lit) {
					return true
				}
				found[rel] = true
				if _, ok := known[rel]; !ok {
					t.Errorf("%s: a manifest is made field by field; make a part of a world with (*world.Manifest).Part", fset.Position(lit.Pos()))
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for rel, what := range known {
		if !found[rel] {
			t.Errorf("%s (%s) makes no manifest field by field now: take it out of the list", rel, what)
		}
	}
}

// isManifest says a type of a composite literal is the manifest of this
// package: world.Manifest, or Manifest in a file of the package.
func isManifest(e ast.Expr, own bool) bool {
	switch x := e.(type) {
	case *ast.SelectorExpr:
		pkg, ok := x.X.(*ast.Ident)
		return ok && pkg.Name == "world" && x.Sel.Name == "Manifest"
	case *ast.Ident:
		return own && x.Name == "Manifest"
	}
	return false
}

// copiesAField says a literal gives a field that is no list the field of
// the same name of another value.
func copiesAField(lit *ast.CompositeLit) bool {
	lists := map[string]bool{"Airports": true, "Carriers": true, "Operators": true, "Flights": true, "Spares": true, "Replay": true}
	for _, el := range lit.Elts {
		kv, ok := el.(*ast.KeyValueExpr)
		if !ok {
			continue
		}
		key, ok := kv.Key.(*ast.Ident)
		if !ok || lists[key.Name] {
			continue
		}
		copies := false
		ast.Inspect(kv.Value, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == key.Name {
				copies = true
			}
			return !copies
		})
		if copies {
			return true
		}
	}
	return false
}
