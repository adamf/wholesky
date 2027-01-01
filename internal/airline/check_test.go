package airline

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// sample is a value for a field of a lever, as a request has it.
func sample(f Field) json.RawMessage {
	switch {
	case f.Name == "plan":
		return json.RawMessage(`{"name":"mine"}`)
	case f.Type == "number":
		return json.RawMessage(`2`)
	case len(f.Options) > 0 && f.Options[0] != "":
		return json.RawMessage(`"` + f.Options[0] + `"`)
	case len(f.Options) > 1:
		return json.RawMessage(`"` + f.Options[1] + `"`)
	}
	return json.RawMessage(`"X"`)
}

// Each lever of the table is held to its own fields. A request with each
// field of the lever passes. The request with 1 needed number taken out
// is refused with the name of that field, and so is the request with that
// field empty. A request with a field of another lever is refused, and
// so is a request with a field that no lever has. Half of a pair is
// refused for each lever that has the 2 fields of the pair.
func TestEachLeverIsHeldToItsFields(t *testing.T) {
	if len(Actions) != 41 {
		t.Fatalf("the table has %d levers, and this test was written for 41: read the new lever against the check", len(Actions))
	}
	needed, pairs := 0, 0
	for _, info := range Actions {
		full := map[string]json.RawMessage{"kind": json.RawMessage(`"` + info.Kind + `"`)}
		takes := map[string]bool{}
		for _, f := range info.Fields {
			full[f.Name] = sample(f)
			takes[f.Name] = true
		}
		if err := CheckAction(full); err != nil {
			t.Errorf("%s with each of its fields is refused: %v", info.Kind, err)
		}
		for _, f := range info.Fields {
			if !f.needed() {
				continue
			}
			needed++
			for _, empty := range []json.RawMessage{nil, json.RawMessage(`""`), json.RawMessage(`null`), json.RawMessage(`"  "`)} {
				less := map[string]json.RawMessage{}
				for k, v := range full {
					less[k] = v
				}
				delete(less, f.Name)
				if empty != nil {
					less[f.Name] = empty
				}
				if err := CheckAction(less); err == nil || !strings.Contains(err.Error(), "the lever "+info.Kind+" needs "+f.Name+" (") {
					t.Errorf("%s with %s as %q gave %v, want a refusal that names the field", info.Kind, f.Name, empty, err)
				}
			}
		}
		// A field of an action that this lever does not take.
		for name := range actionFields {
			if takes[name] || name == "kind" {
				continue
			}
			more := map[string]json.RawMessage{name: json.RawMessage(`"X"`)}
			if name == "plan" {
				more[name] = json.RawMessage(`{"name":"mine"}`)
			}
			for k, v := range full {
				more[k] = v
			}
			if err := CheckAction(more); err == nil || !strings.Contains(err.Error(), "the lever "+info.Kind+" does not take "+name+":") {
				t.Errorf("%s with the field %s of another lever gave %v", info.Kind, name, err)
			}
			// The same field with no value is not given, and the lever stands.
			more[name] = json.RawMessage(`""`)
			if err := CheckAction(more); err != nil {
				t.Errorf("%s with an empty %s is refused: %v", info.Kind, name, err)
			}
		}
		odd := map[string]json.RawMessage{"bogus": json.RawMessage(`1`)}
		for k, v := range full {
			odd[k] = v
		}
		if err := CheckAction(odd); err == nil || !strings.Contains(err.Error(), `the lever `+info.Kind+` has no field "bogus"`) {
			t.Errorf("%s with a field that no lever has gave %v", info.Kind, err)
		}
		for _, pair := range append(append([][2]string{}, together...), togetherFor[info.Kind]...) {
			if !takes[pair[0]] || !takes[pair[1]] {
				continue
			}
			pairs++
			for i := 0; i < 2; i++ {
				half := map[string]json.RawMessage{}
				for k, v := range full {
					half[k] = v
				}
				delete(half, pair[i])
				err := CheckAction(half)
				if err == nil {
					t.Errorf("%s with %s and no %s is taken", info.Kind, pair[1-i], pair[i])
					continue
				}
				if !strings.Contains(err.Error(), "the lever "+info.Kind+" has "+pair[1-i]+" and no "+pair[i]+":") {
					t.Errorf("%s with %s and no %s gave %v", info.Kind, pair[1-i], pair[i], err)
				}
			}
		}
	}
	// The counts by hand, from the table. 7 numbers that a lever needs:
	// the minutes of retime, the multiplier of fares, and the count of
	// authorize, capacity, hedge, grow and standby. 22 pairs: flight with
	// board for 18 levers, from with to for fares, strategy and grow, and
	// tail with to for ferry. A lever that is added changes the counts,
	// and its author reads this test.
	if needed != 7 || pairs != 22 {
		t.Errorf("the table has %d needed numbers and %d pairs, want 7 and 22", needed, pairs)
	}
}

// countWorld counts the levers that reach the world.
type countWorld struct {
	actWorld
	levers int
}

func (w *countWorld) Act(context.Context, string, Action) (string, error) {
	w.levers++
	return "done by the world", nil
}

// The calls that a model makes when it is wrong, on the world's server.
// Each is refused with the status 400 and a sentence that says what was
// wrong and what the lever takes, and the world does not have the lever.
// Until 31 December 2026 the world had each of them: fares with from and
// no to moved the fares of each market, strategy with board and no flight
// set the strategy of each flight, fares with a flight moved each market,
// authorize with no count held the class at 0 bookings, and a kind that
// is no lever was answered with "no departure from today".
func TestALeverWithHalfAnArgumentIsRefusedBeforeTheWorld(t *testing.T) {
	reg := New(time.Minute)
	w := &countWorld{}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: w}).Routes(mux)
	_, token, err := reg.Take("UA", "the holder")
	if err != nil {
		t.Fatal(err)
	}
	post := func(body string) (int, string) {
		req := httptest.NewRequest("POST", "/carrier/UA/act", strings.NewReader(body))
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out struct {
			Error string `json:"error"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out.Error
	}
	for body, want := range map[string]string{
		`{"kind":"fares","multiplier":0.9,"from":"ORD"}`:                   "the lever fares has from and no to: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"fares","multiplier":0.9,"to":"DEN"}`:                     "the lever fares has to and no from: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"fares","multiplier":1.1,"flight":"UA0117"}`:              "the lever fares does not take flight: it takes multiplier, from, to (multiplier, optionally from and to)",
		`{"kind":"fares","from":"ORD","to":"DEN"}`:                         "the lever fares needs multiplier (multiplier). It takes multiplier, optionally from and to",
		`{"kind":"strategy","protect":1.2,"board":"ORD"}`:                  "the lever strategy has board and no flight: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"strategy","protect":1.2,"flight":"UA0117"}`:              "the lever strategy has flight and no board: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"authorize","flight":"UA0117","board":"ORD","class":"K"}`: "the lever authorize needs count (bookings). It takes flight, board, class, count",
		`{"kind":"cancel","flight":"UA0117"}`:                              "the lever cancel has flight and no board: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"retime","flight":"UA0117","board":"ORD"}`:                "the lever retime needs minutes (minutes late). It takes flight, board, minutes",
		`{"kind":"reaccommodate","policy":"own","board":"ORD"}`:            "the lever reaccommodate has board and no flight: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"ferry","to":"DEN"}`:                                      "the lever ferry has to and no tail: the 2 name 1 thing, and 1 of them alone names nothing. Give the 2, or neither where the lever takes none",
		`{"kind":"retime","flight":"UA0117","board":"ORD","count":30}`:     "the lever retime does not take count: it takes flight, board, minutes (flight, board, minutes)",
		`{"kind":"cancel","flight":"UA0117","board":"ORD","mintues":30}`:   `the lever cancel has no field "mintues": it takes flight, board, reason`,
		`{"kind":"solve","flight":"UA0117"}`:                               "the lever solve does not take flight: it takes no field ()",
		`{"kind":""}`:                                                      "a lever needs its kind: " + kindsOfTheTable(),
		`{"multiplier":0.9}`:                                               "a lever needs its kind: " + kindsOfTheTable(),
		`{"kind":"fare","multiplier":0.9}`:                                 `no lever "fare": the levers are ` + kindsOfTheTable(),
	} {
		if code, said := post(body); code != http.StatusBadRequest || said != want {
			t.Errorf("%s\n answered %d %q\n want 400 %q", body, code, said, want)
		}
	}
	if w.levers != 0 {
		t.Errorf("the world had %d of the levers that were refused", w.levers)
	}
	// What the check lets through. A number that is 0 is given. A choice
	// that has the empty choice needs no value. The position lever has
	// from and no to, and from is the crew base there.
	for _, body := range []string{
		`{"kind":"fares","multiplier":0}`,
		`{"kind":"fares","multiplier":0.9,"from":"ORD","to":"DEN"}`,
		`{"kind":"authorize","flight":"UA0117","board":"ORD","class":"K","count":0}`,
		`{"kind":"class","flight":"UA0117","board":"ORD","class":"K","status":""}`,
		`{"kind":"class","flight":"UA0117","board":"ORD","class":"K"}`,
		`{"kind":"brand","status":"clear"}`,
		`{"kind":"strategy","protect":1.2}`,
		`{"kind":"strategy","floor":"","status":"clear","from":"ORD","to":"DEN"}`,
		`{"kind":"position","flight":"UA0117","board":"ORD","from":"DEN"}`,
		`{"kind":"ferry","tail":"N1","to":"DEN","minutes":60}`,
		`{"kind":"swap","tail":"N1","with":"N2"}`,
		`{"kind":"extrafuel"}`,
		`{"kind":"solve"}`,
		`{"kind":"cancel","flight":"UA0117","board":"ORD","reason":"","minutes":null}`,
		// A text that a lever needs and that is not given goes to the
		// world, which refuses it with the policy as it is now.
		`{"kind":"tell"}`,
	} {
		if code, said := post(body); code != http.StatusOK {
			t.Errorf("%s is refused: %d %s", body, code, said)
		}
	}
	if w.levers != 15 {
		t.Errorf("the world had %d levers, want the 15 that the check lets through", w.levers)
	}
	// A request that is no object.
	if code, said := post(`["fares"]`); code != http.StatusBadRequest || !strings.Contains(said, "a lever is a JSON object") {
		t.Errorf("a list in place of a lever answered %d %q", code, said)
	}
}

func kindsOfTheTable() string {
	var kinds []string
	for _, a := range Actions {
		kinds = append(kinds, a.Kind)
	}
	return strings.Join(kinds, ", ")
}
