package airline

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
)

// The check of a lever's arguments.
//
// A lever names what it acts on with its fields. A field that is not
// given does not mean "each one": until 31 December 2026 the fares lever
// with from and no to changed the fares of each market, the strategy
// lever with board and no flight set the strategy of each flight, the
// fares lever with a flight changed each market, and the authorize lever
// with no count held a class at 0 bookings. The world read the fields
// that it knew and dropped the others.
//
// The server checks each lever against the table of the levers (Actions)
// before the world has it:
//
//   - the kind is a lever of the table;
//   - each field that is given is a field of that lever;
//   - each number that the lever needs is given;
//   - the 2 fields that name 1 thing are given together: flight with
//     board, from with to, and for a ferry tail with to.
//
// A field is given when the request has it with a value: a number, with 0,
// or a text that is not empty. A lever that is refused here changes
// nothing, and the refusal says what was wrong and what the lever takes.
//
// The check asks for a number that a lever needs, because the world
// cannot tell a number that was not given from 0: a count of 0 closes a
// class, and a multiplier of 0 restores a filing. It does not ask for a
// text that a lever needs. A text that was not given is empty in the
// world, and the world refuses it in its own words, which for a lever
// that sets a policy say what the policy is now.

// together is the pairs of fields that name 1 thing, for each lever that
// has the 2 fields. A lever that has 1 of the 2 only, such as position
// with its from, is not held to the pair.
var together = [][2]string{{"flight", "board"}, {"from", "to"}}

// togetherFor is the pairs of 1 lever alone.
var togetherFor = map[string][][2]string{
	"ferry": {{"tail", "to"}},
}

// actionFields is the JSON name of each field of an Action.
var actionFields = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(Action{})
	for i := 0; i < t.NumField(); i++ {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		if name != "" && name != "-" {
			out[name] = true
		}
	}
	return out
}()

// MaxNameChars is the most characters of a name of the request that an
// error of the check repeats: the kind of a lever, or the name of a field.
const MaxNameChars = 40

// ActionOf is the lever of a kind, from the table of the levers.
func ActionOf(kind string) (ActionInfo, bool) {
	for _, a := range Actions {
		if a.Kind == kind {
			return a, true
		}
	}
	return ActionInfo{}, false
}

// needed says the lever does not work without the field, and the world
// cannot see that the field was not given: a number that is not optional.
func (f Field) needed() bool {
	return !f.Optional && f.Type == "number"
}

// given says a request has a value for a field: not null, and not a text
// that is empty.
func given(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return false
	}
	if raw[0] == '"' {
		var text string
		if json.Unmarshal(raw, &text) == nil {
			return strings.TrimSpace(text) != ""
		}
	}
	return true
}

// CheckAction holds the fields of a request for a lever against the table
// of the levers. raw is the request as it came: the check needs to know
// which fields were given, and a number that is 0 is given.
func CheckAction(raw map[string]json.RawMessage) error {
	var kind string
	if k, ok := raw["kind"]; ok {
		json.Unmarshal(k, &kind) //nolint:errcheck
	}
	kind = strings.TrimSpace(kind)
	info, ok := ActionOf(kind)
	if !ok {
		kinds := make([]string, 0, len(Actions))
		for _, a := range Actions {
			kinds = append(kinds, a.Kind)
		}
		if kind == "" {
			return fmt.Errorf("a lever needs its kind: %s", strings.Join(kinds, ", "))
		}
		return fmt.Errorf("no lever %q: the levers are %s", FreeText(kind, MaxNameChars), strings.Join(kinds, ", "))
	}
	takes := map[string]Field{}
	names := make([]string, 0, len(info.Fields))
	for _, f := range info.Fields {
		takes[f.Name] = f
		names = append(names, f.Name)
	}
	list := "no field"
	if len(names) > 0 {
		list = strings.Join(names, ", ")
	}
	var has []string
	for name := range raw {
		if name != "kind" {
			has = append(has, name)
		}
	}
	sort.Strings(has)
	for _, name := range has {
		if !actionFields[name] {
			// The name is the request's own text, and the error goes to the
			// answer, to the audit and to the tape. A name was repeated to
			// the size of the body, which is 8 MB.
			return fmt.Errorf("the lever %s has no field %q: it takes %s", kind, FreeText(name, MaxNameChars), list)
		}
		if _, ok := takes[name]; !ok && given(raw[name]) {
			return fmt.Errorf("the lever %s does not take %s: it takes %s (%s)", kind, name, list, info.Needs)
		}
	}
	for _, f := range info.Fields {
		if f.needed() && !given(raw[f.Name]) {
			what := f.Label
			if len(f.Options) > 0 {
				what += ": " + strings.Join(f.Options, ", ")
			}
			return fmt.Errorf("the lever %s needs %s (%s). It takes %s", kind, f.Name, what, info.Needs)
		}
	}
	for _, pair := range append(append([][2]string{}, together...), togetherFor[kind]...) {
		_, a := takes[pair[0]]
		_, b := takes[pair[1]]
		if !a || !b {
			continue
		}
		if ga, gb := given(raw[pair[0]]), given(raw[pair[1]]); ga != gb {
			have, lack := pair[0], pair[1]
			if gb {
				have, lack = pair[1], pair[0]
			}
			return fmt.Errorf("the lever %s has %s and no %s: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none", kind, have, lack)
		}
	}
	return nil
}
