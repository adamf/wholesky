package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// defectSim is a world of UA, whose hub is Chicago, at a minute of the
// day.
func defectSim(flights []world.Flight, opts dayplan.Options, minute int) (*Sim, *world.Manifest) {
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: flights}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, opts), Flights: map[string][]world.Flight{"UA": m.Flights}, closed: map[string]bool{},
		Airline: airline.New(20 * time.Second), Ledger: revenue.New(), BookingDate: day}
	s.clock.Sync(time.Now(), float64(minute), 0)
	return s, m
}

func defectLeg(n, from, to string, dep, arr int, tail string) world.Flight {
	return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Tail: tail, Equipment: "738"}
}

// defectOn is a defect of an item of the list on an aircraft of UA.
func defectOn(t *testing.T, tail, number string, day int, at string) dayplan.Defect {
	t.Helper()
	d, err := dayplan.NewDefect("UA/"+tail, number, day, 600, at)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// defectFinder is an aircraft of UA that finds a defect of an item on day
// 0 between 2 minutes, and that minute.
func defectFinder(t *testing.T, number string, lo, hi int) (string, int) {
	t.Helper()
	for i := 100; i < 400000; i++ {
		tail := fmt.Sprintf("N%d", i)
		if it, minute, ok := dayplan.Drawn("UA/"+tail, 0); ok && it.Number == number && minute >= lo && minute <= hi {
			return tail, minute
		}
	}
	t.Fatalf("no aircraft finds a defect of %s on day 0", number)
	return "", 0
}

// fogWorld is the world of the tests of a leg that fog stops. N1 flies UA1
// ORD-BOS 0700-0900 and UA2 BOS-ORD 1000-1200. N2 flies UA11 DEN-BOS
// 0600-0930 and UA12 BOS-DEN 1100-1500, and has its nights at Denver,
// which is no station. N2 has a defect of its automatic landing system,
// which was found on the day given. Fog is at Boston from 0800 to 1000.
func fogWorld(t *testing.T, minute, found int, more ...world.Flight) (*Sim, *world.Manifest) {
	flights := append([]world.Flight{
		defectLeg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		defectLeg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		defectLeg("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
		defectLeg("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
	}, more...)
	state := map[string]dayplan.CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60},
		"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []dayplan.Defect{defectOn(t, "N2", "22-11", found, "DEN")}},
	}
	for _, f := range more {
		state["UA/"+f.Tail] = dayplan.CheckState{Days: 0, Since: -10 * 60}
	}
	return defectSim(flights, dayplan.Options{NoDefects: true, Checks: state,
		Weather: []dayplan.Cell{{Name: "BOSA", Airports: []string{"BOS"}, Start: 8 * 60, End: 10 * 60, Factor: 0.55}}}, minute)
}

// The desk of a carrier that nobody runs has a flight wait for the fog.
//
// UA11 lands at Boston at 0930, in the fog, and N2 has no automatic
// landing: the leg has no aircraft. No other aircraft of the type is at
// Denver. The fog ends at 1000. The desk holds UA11 for 31 minutes: it
// leaves at 0631 and lands at 1001. UA12 leaves at 1100, on time.
func TestTheDeskHasAFlightWaitForTheFog(t *testing.T) {
	s, m := fogWorld(t, 3*60+30, -1)
	eleven, twelve := m.Flights[2], m.Flights[3]
	if a := s.fate.Of(eleven); !a.ForLimit() || !strings.Contains(a.Reason, "the visual range at BOS is 300 m") {
		t.Fatalf("UA11 before the desk: %+v", a)
	}
	// The list for the tools has the defect with the leg that it stops.
	open := s.defectsOf("UA", 3*60+30).Open
	want := defectSignal{ID: "N2#-1", Tail: "N2", Item: "22-11", Chapter: 22, Title: "automatic landing system", Category: "C",
		Limit: "no landing with a runway visual range under 550 m", FoundDay: -1, FoundAt: "DEN", DueDay: 9, DaysLeft: 9, WorkMin: 120,
		Part: "needed: the hub has it, and a station that does not orders it", Stops: []string{"UA11 DEN-BOS 0600"}}
	if len(open) != 1 || !reflect.DeepEqual(open[0], want) {
		t.Fatalf("the open defects: %+v, want %+v", open, want)
	}
	if v := s.defectsOf("UA", 3*60+30); v.Found != 0 || v.Day != 0 || len(v.Closed) != 0 {
		t.Errorf("the day has found %d defects: %+v", v.Found, v)
	}
	s.askAircraft(context.Background(), eleven)
	if a := s.fate.Of(eleven); a.Cancelled || a.DepDelay != 31 || a.ArrDelay != 31 || a.Own != 31 {
		t.Fatalf("UA11 after the desk: %+v", a)
	}
	if a := s.fate.Of(twelve); a.Cancelled || a.DepDelay != 0 {
		t.Errorf("UA12 after the desk: %+v", a)
	}
	want2 := "UA11 DEN-BOS waits for the weather at BOS: it leaves at 0631 (+31), and its aircraft flies it with the defect open"
	if got := actions(s, "UA", "waits for the weather"); len(got) != 1 || got[0] != want2 {
		t.Errorf("the tape: %q, want %q", got, want2)
	}
	if got := s.defectsOf("UA", 7*60).Open; len(got) != 1 || len(got[0].Stops) != 0 {
		t.Errorf("the open defects after the desk: %+v", got)
	}
	// The desk is asked 1 time for a leg.
	s.askAircraft(context.Background(), eleven)
	if got := actions(s, "UA", "waits for the weather"); len(got) != 1 {
		t.Errorf("the desk decided 2 times: %q", got)
	}
}

// The desk swaps an aircraft off a leg that its limit stops.
//
// N5 is of the type of N2 and stands at Denver too: it flies UA51 DEN-SLC
// 0700-0830 and UA52 SLC-DEN 0930-1100. The desk gives UA11 and UA12 to
// N5, which lands in the fog with its automatic landing system, and N2
// flies to Salt Lake City and back. No flight is cancelled and none
// waits.
func TestTheDeskSwapsAnAircraftOffALegThatItsLimitStops(t *testing.T) {
	// Denver is now a station: 2 aircraft end the day there. Its morning
	// closes the defect when it has the part. 1 station in 2 has the part of
	// a defect, and the test takes a defect whose part Denver does not have.
	var s *Sim
	var m *world.Manifest
	for day := -1; day >= -9; day-- {
		s, m = fogWorld(t, 3*60+30, day, defectLeg("0051", "DEN", "SLC", 7*60, 8*60+30, "N5"), defectLeg("0052", "SLC", "DEN", 9*60+30, 11*60, "N5"))
		if len(s.defectsOf("UA", 0).Open) == 1 {
			break
		}
	}
	eleven := m.Flights[2]
	if !s.fate.Of(eleven).ForLimit() {
		t.Fatalf("UA11 before the desk: %+v", s.fate.Of(eleven))
	}
	s.askAircraft(context.Background(), eleven)
	for _, f := range m.Flights {
		if a := s.fate.Of(f); a.Cancelled || a.DepDelay != 0 {
			t.Errorf("%s after the desk: %+v", flightName(f), a)
		}
	}
	if a, b := s.fate.Aircraft(eleven), s.fate.Aircraft(m.Flights[4]); a != "N5" || b != "N2" {
		t.Errorf("UA11 is flown by %s and UA51 by %s, want N5 and N2", a, b)
	}
	if got := actions(s, "UA", "the desk recovered the line of UA11 DEN-BOS"); len(got) != 1 {
		t.Errorf("the tape: %q", actions(s, "UA", ""))
	}
}

// A seat that has taken maintenance control is asked about a leg that a
// limit stops. It can let the desk decide, hold the flight, or cancel it.
// Denver is no station, and the defect cannot be fixed there. The seat
// answers cancel, and the flight stays cancelled. Another seat answers
// wait.
func TestTheSeatIsAskedAboutALegThatALimitStops(t *testing.T) {
	for choice, cancelled := range map[string]bool{"cancel": true, "wait": false} {
		s, m := fogWorld(t, 3*60+30, -1)
		eleven := m.Flights[2]
		_, token, err := s.Airline.Take("UA", "a test")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
			t.Fatal(err)
		}
		done := make(chan bool)
		go func() { s.askAircraft(context.Background(), eleven); close(done) }()
		d := answer(t, s, "UA", token, choice)
		<-done
		if d.Department != "maintenance" || d.Default != "desk" || optionKeys(d) != "desk, wait, cancel" || d.Title != "UA11 DEN-BOS: N2 cannot fly it with a defect" {
			t.Errorf("the question: %+v", d)
		}
		for _, words := range []string{"22-11 automatic landing system", "no landing with a runway visual range under 550 m", "the weather at BOS ends at 1000. The flight leaves 31 minutes late"} {
			if !strings.Contains(d.Detail, words) {
				t.Errorf("the question does not say %q: %s", words, d.Detail)
			}
		}
		if a := s.fate.Of(eleven); a.Cancelled != cancelled || (!cancelled && a.DepDelay != 31) {
			t.Errorf("after the answer %s: %+v", choice, a)
		}
	}
}

// packWorld is a world of 1 aircraft that finds a defect of its air
// conditioning pack at the hub at the minute T, 100 minutes before it is
// to fly UA1 ORD-SFO, which is 300 minutes. The carrier defers each
// defect. With 1 pack the aircraft flies no leg of more than 180 minutes.
// The work is 180 minutes, and the stand does not have them. The clock is
// at T and some minutes.
func packWorld(t *testing.T, after int) (*Sim, *world.Manifest, string, int) {
	tail, at := defectFinder(t, "21-52", 300, 700)
	s, m := defectSim([]world.Flight{defectLeg("0001", "ORD", "SFO", at+100, at+400, tail)},
		dayplan.Options{Calm: true, Defects: map[string]dayplan.MxPolicy{"UA": {Fix: dayplan.FixNone, Order: dayplan.OrderDue}},
			Checks: map[string]dayplan.CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}}, at+after)
	return s, m, tail, at
}

// The desk has a defect fixed at the gate for a leg that its limit stops.
//
// The desk looks at UA1 150 minutes before it leaves, which is T - 50: it
// has the day as the plan has it. No other aircraft is at Chicago, and no
// weather ends. The work is 180 minutes from T, when the defect is found,
// to T + 180. UA1 was to leave at T + 100: it waits 80 minutes.
func TestTheDeskHasADefectFixedAtTheGate(t *testing.T) {
	s, m, tail, at := packWorld(t, -50)
	one := m.Flights[0]
	if a := s.fate.Of(one); !a.ForLimit() || !strings.Contains(a.Reason, "the leg needs flight level 330") {
		t.Fatalf("UA1 before the desk: %+v", a)
	}
	s.askAircraft(context.Background(), one)
	if a := s.fate.Of(one); a.Cancelled || a.Fix != 80 || a.DepDelay != 80 {
		t.Fatalf("UA1 after the desk: %+v", a)
	}
	want := fmt.Sprintf("21-52 air conditioning pack of %s is fixed at ORD by %s, before %s leaves. UA1 ORD-SFO leaves %s (+80) with %s", tail, hhmm(at+180), tail, hhmm(at+180), tail)
	if got := actions(s, "UA", "is fixed at"); len(got) != 1 || got[0] != want {
		t.Errorf("the tape: %q, want %q", got, want)
	}
	// The delay of the flight says why.
	if line, _ := fateLines(s.fate.Of(one), ""); line != "80m: work on a defect at the gate 80m" {
		t.Errorf("the delay of UA1 in words: %q", line)
	}
	// The work is on the maintenance line when it is done: 180 minutes of
	// 2 mechanics at 90 dollars an hour, and 25,000 dollars for the part.
	w := seatWorld{s}
	if got := w.scoreAt("UA", float64(at+179)).Costs["maintenance"]; got != 0 {
		t.Errorf("the maintenance line 1 minute before the work is done: %d", got)
	}
	if got := w.scoreAt("UA", float64(at+180)).Costs["maintenance"]; got != 54000+2500000 {
		t.Errorf("the maintenance line when the work is done: %d, want 2554000", got)
	}
	closed := s.defectsOf("UA", at+180)
	if len(closed.Open) != 0 || len(closed.Closed) != 1 || closed.Cost != 2554000 || closed.Found != 1 || closed.Closed[0].ClosedAt != "ORD" || closed.Closed[0].Closed != hhmm(at+180) {
		t.Errorf("the defects when the work is done: %+v", closed)
	}
	// The list has no defect before it is found.
	if early := s.defectsOf("UA", at-1); len(early.Open)+len(early.Closed) != 0 || early.Found != 0 {
		t.Errorf("the defects 1 minute before the defect is found: %+v", early)
	}
}

// A leg that a limit stops at an airport that is no station, with no
// other aircraft and no weather to wait for, stays cancelled. N2 has a
// defect of its air conditioning pack, and UA11 is 210 minutes.
//
// N2 then has no leg to fly: UA12 leaves from Boston. The desk chooses
// the work on the pack, and sends N2 empty to Chicago, the nearest station
// that has the part, with the crew of UA11: off 0600, in 0800. Chicago is
// the hub. N2 flies no more on the day, and its stand at Chicago is its
// night: the list says that the night closes the defect, and on the next
// day the defect is closed. The work is 180 minutes: 540 dollars of work
// and 25,000 dollars for the part.
//
// At 0830 the operations desk sends N2 back to Denver. N2 does not leave
// before the work is done: off 1100, in 1300, and the defect is closed at
// 1100.
//
// With a leg from Denver to Chicago at 1200, N2 has a leg to fly. The desk
// sends no ferry, and N2 flies UA13.
func TestALegThatNothingHelpsStaysCancelled(t *testing.T) {
	build := func(more ...world.Flight) (*Sim, *world.Manifest) {
		return defectSim(append([]world.Flight{
			defectLeg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
			defectLeg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
			defectLeg("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
			defectLeg("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
		}, more...), dayplan.Options{Calm: true, NoDefects: true, Checks: map[string]dayplan.CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60},
			"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []dayplan.Defect{defectOn(t, "N2", "21-52", -1, "DEN")}},
		}}, 3*60+30)
	}
	s, m := build()
	eleven := m.Flights[2]
	s.askAircraft(context.Background(), eleven)
	if a := s.fate.Of(eleven); !a.ForLimit() {
		t.Fatalf("UA11 after the desk: %+v", a)
	}
	if got := actions(s, "UA", "the desk found no way to give UA11 DEN-BOS an aircraft"); len(got) != 1 {
		t.Errorf("the tape: %q", actions(s, "UA", ""))
	}
	got := actions(s, "UA", "N2 flies to the work on its defect at ORD")
	if len(got) != 1 || !strings.Contains(got[0], "N2 flies DEN-ORD empty") || !strings.Contains(got[0], "off 0600, in 0800") {
		t.Fatalf("the ferry of N2: %q", actions(s, "UA", ""))
	}
	if all := actions(s, "UA", ""); len(all) != 2 || all[1] != got[0] {
		t.Errorf("the tape has the ferry after the words of the desk: %q", all)
	}
	if v := s.defectsOf("UA", 11*60); len(v.Open) != 1 || v.Open[0].NightAt != "ORD" || v.Open[0].Tonight != "ORD" || len(v.Closed) != 0 {
		t.Errorf("the defect after the ferry: open %+v, closed %+v", v.Open, v.Closed)
	}
	s.fate.Rebuild(m, nil)
	if v := s.defectsOf("UA", 0); len(v.Open) != 0 || len(v.Closed) != 1 || v.Closed[0].ClosedAt != "ORD" || v.Closed[0].Closed != "in the night" || v.Cost != 2554000 {
		t.Errorf("the defect on the next day: open %+v, closed %+v, cost %d", v.Open, v.Closed, v.Cost)
	}
	// The ferry back.
	s, m = build()
	s.askAircraft(context.Background(), m.Flights[2])
	s.clock.Sync(time.Now(), float64(8*60+30), 0)
	res, err := s.ferryTail("UA", "N2", "DEN", nil, 0)
	if err != nil || !strings.Contains(res, "N2 flies ORD-DEN empty") || !strings.Contains(res, "off 1100, in 1300") {
		t.Fatalf("the ferry back to Denver: %q (%v), want off 1100", res, err)
	}
	if v := s.defectsOf("UA", 11*60); len(v.Open) != 0 || len(v.Closed) != 1 || v.Closed[0].ClosedAt != "ORD" || v.Closed[0].Closed != "1100" || v.Cost != 2554000 {
		t.Errorf("the defect at 1100: open %+v, closed %+v, cost %d", v.Open, v.Closed, v.Cost)
	}
	if v := s.defectsOf("UA", 11*60-1); len(v.Open) != 1 || len(v.Closed) != 0 {
		t.Errorf("the defect at 1059: open %+v, closed %+v", v.Open, v.Closed)
	}
	// A leg to fly.
	s, m = build(defectLeg("0013", "DEN", "ORD", 12*60, 14*60, "N2"))
	s.askAircraft(context.Background(), m.Flights[2])
	if a, b := s.fate.Of(m.Flights[2]), s.fate.Of(m.Flights[4]); !a.ForLimit() || b.Cancelled {
		t.Fatalf("UA11 and UA13 after the desk: %+v, %+v", a, b)
	}
	if got := actions(s, "UA", "flies to the work on its defect"); len(got) != 0 {
		t.Errorf("N2 has UA13 to fly, and the desk sent it away: %q", got)
	}
}

// The levers and the list through the world's server.
//
// The seat reads its defects, sets its policy, and fixes 1 defect at the
// gate. The aircraft found a defect of its pack at the hub at T, and UA1
// leaves at T + 100. The seat's choice comes at T + 10: the work is from
// T + 10 to T + 190, and UA1 waits 90 minutes.
func TestTheLeversOfTheDefectsThroughTheWorldsServer(t *testing.T) {
	s, _, tail, at := packWorld(t, 10)
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	srv := &airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}
	mux := http.NewServeMux()
	srv.Routes(mux)
	call := func(method, path, token string, body any) (int, map[string]any) {
		t.Helper()
		var buf bytes.Buffer
		if body != nil {
			json.NewEncoder(&buf).Encode(body) //nolint:errcheck
		}
		req := httptest.NewRequest(method, path, &buf)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	code, taken := call("POST", "/carrier/UA/take", "", map[string]string{"holder": "a test"})
	token, _ := taken["token"].(string)
	if code != 200 || token == "" {
		t.Fatalf("take: %d %v", code, taken)
	}
	defects := func() map[string]any {
		t.Helper()
		code, out := call("GET", "/carrier/UA/aircraft", "", nil)
		d, _ := out["defects"].(map[string]any)
		if code != 200 || d == nil {
			t.Fatalf("GET /carrier/UA/aircraft: %d %v", code, out)
		}
		return d
	}
	d := defects()
	open, _ := d["open"].([]any)
	if len(open) != 1 || num(d["world_day"]) != 0 || num(d["found_today"]) != 1 || len(d["list"].([]any)) != 13 {
		t.Fatalf("the defects: %v", d)
	}
	if pol := d["policy"].(map[string]any); pol["fix"] != "defer" || pol["order"] != "due" || !strings.Contains(fmt.Sprint(d["policy_words"]), "each defect is deferred (defer)") {
		t.Errorf("the policy: %v, %v", d["policy"], d["policy_words"])
	}
	one := open[0].(map[string]any)
	for field, want := range map[string]any{"id": tail + "#0", "tail": tail, "item": "21-52", "ata_chapter": 21.0, "category": "C", "found_day": 0.0, "found": hhmm(at), "found_at": "ORD",
		"due_day": 10.0, "days_left": 10.0, "work_min": 180.0, "limit": "no flight above flight level 250: no leg of more than 180 minutes"} {
		if one[field] != want {
			t.Errorf("the defect has %s %v, want %v", field, one[field], want)
		}
	}
	if stops, _ := one["stops"].([]any); len(stops) != 1 || stops[0] != "UA1 ORD-SFO "+hhmm(at+100) {
		t.Errorf("the legs that the defect stops: %v", one["stops"])
	}
	// The policy.
	if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "defects"}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "a policy or an order is needed") {
		t.Errorf("a lever with no policy: %d %v", code, out)
	}
	if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "defects", Policy: "always"}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), `no such policy "always"`) {
		t.Errorf("a policy that is none: %d %v", code, out)
	}
	code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "defects", Choice: "short"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "each defect is deferred (defer). A station closes first the defect with the least work (short)") {
		t.Errorf("the lever defects: %d %v", code, out)
	}
	if pol := defects()["policy"].(map[string]any); pol["fix"] != "defer" || pol["order"] != "short" {
		t.Errorf("the policy after the lever: %v", pol)
	}
	// What the audit keeps as the policy of the lever, and its department.
	if got, ok := (seatWorld{s}).Policy("UA", airline.Action{Kind: "defects"}); !ok || got != "fix defer, order short" {
		t.Errorf("the policy for the audit: %q", got)
	}
	for _, kind := range []string{"defects", "fix"} {
		if dept, ok := airline.DepartmentOfAction(kind); !ok || dept != "maintenance" {
			t.Errorf("the lever %s is of the department %q", kind, dept)
		}
	}
	// 1 defect, fixed at the gate.
	if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "fix", Tail: tail}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "fix needs the aircraft (tail) and the defect") {
		t.Errorf("a fix with no defect: %d %v", code, out)
	}
	if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "fix", Tail: tail, Unit: "49-11"}); code != 400 || !strings.Contains(fmt.Sprint(out["error"]), "has no open defect 49-11") {
		t.Errorf("a fix of a defect that the aircraft has not: %d %v", code, out)
	}
	if code, out := call("POST", "/carrier/UA/act", token, airline.Action{Kind: "fix", Tail: tail, Unit: "21-52", Choice: "soon"}); code != 400 {
		t.Errorf("a choice that is none: %d %v", code, out)
	}
	code, out = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "fix", Tail: strings.ToLower(tail), Unit: "21-52"})
	want := fmt.Sprintf("21-52 air conditioning pack of %s is fixed at ORD by %s, before %s leaves.", tail, hhmm(at+190), tail)
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), want) {
		t.Fatalf("the lever fix: %d %v, want %q", code, out, want)
	}
	// The board has the wait of the flight.
	_, state := call("GET", "/carrier/UA/state", "", nil)
	flights, _ := state["flights"].([]any)
	if len(flights) != 1 {
		t.Fatalf("the board: %v", state)
	}
	if f := flights[0].(map[string]any); num(f["fix"]) != 90 || num(f["delay_min"]) != 90 || f["delay"] != "90m: work on a defect at the gate 90m" {
		t.Errorf("UA1 on the board: %v", f)
	}
	// The seat takes it back.
	code, out = call("POST", "/carrier/UA/act", token, airline.Action{Kind: "fix", Tail: tail, Unit: tail + "#0", Choice: "defer"})
	if code != 200 || !strings.Contains(fmt.Sprint(out["result"]), "is deferred: it is closed at a station by the end of day 10") {
		t.Errorf("the lever fix with defer: %d %v", code, out)
	}
	_, state = call("GET", "/carrier/UA/state", "", nil)
	if f := state["flights"].([]any)[0].(map[string]any); num(f["fix"]) != 0 || !strings.Contains(fmt.Sprint(f["cancelled"]), "cannot fly this leg with a defect") {
		t.Errorf("UA1 on the board after the defect was deferred: %v", f)
	}
	// A seat does not choose for a defect that is not found yet.
	early, _, _, _ := packWorld(t, -1)
	early.Tenants = map[string]*host.Tenant{"UA": nil}
	if _, _, err := (seatWorld{early}).actDefects("UA", airline.Action{Kind: "fix", Tail: tail, Unit: "21-52"}); err == nil || !strings.Contains(err.Error(), "has no open defect 21-52") {
		t.Errorf("a fix 1 minute before the defect is found: %v", err)
	}
	// A holder with no seat pulls no lever.
	if code, _ := call("POST", "/carrier/UA/act", "", airline.Action{Kind: "defects", Policy: "fix"}); code != 403 {
		t.Errorf("a lever with no token answered %d", code)
	}
}

// A seat that has taken maintenance control is asked about a defect that
// is found at a station which can fix it. The carrier defers each defect,
// and the default is defer. The seat answers fix at T: the work is to
// T + 180, and UA1 waits 80 minutes. A carrier with a seat has the defect
// on its tape.
func TestTheSeatIsAskedAboutADefectThatIsFound(t *testing.T) {
	s, m, tail, at := packWorld(t, 0)
	ctx := context.Background()
	// A carrier that nobody holds has no line on its tape: in a world with
	// no seat, and in a world where another carrier has one.
	s.defectTick(ctx, at-1, at)
	if got := s.Airline.Tape("UA"); len(got) != 0 {
		t.Fatalf("the tape of a carrier with no seat: %+v", got)
	}
	if _, _, err := s.Airline.Take("DL", "another"); err != nil {
		t.Fatal(err)
	}
	s.defectTick(ctx, at-1, at)
	if got := s.Airline.Tape("UA"); len(got) != 0 {
		t.Fatalf("the tape of a carrier with no seat, when another has one: %+v", got)
	}
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	// With the department on autopilot the seat is told and not asked.
	s.defectTick(ctx, at-1, at)
	told := fmt.Sprintf("%s: 21-52 air conditioning pack is inoperative, found at ORD. Category C: it is closed by the end of day 10. Limit: no flight above flight level 250: no leg of more than 180 minutes", tail)
	var incidents []string
	for _, e := range s.Airline.Tape("UA") {
		if e.Kind == "incident" {
			incidents = append(incidents, e.Text)
		}
	}
	if len(incidents) != 1 || incidents[0] != told || len(s.Airline.Inbox("UA")) != 0 {
		t.Fatalf("the tape: %q, want %q; %d questions", incidents, told, len(s.Airline.Inbox("UA")))
	}
	if _, asked := s.askedCheck.Load("defect " + tail + "#0"); asked {
		t.Fatal("the world keeps the defect as asked about, and the seat was on autopilot")
	}
	// A minute in which nothing is found.
	s.defectTick(ctx, at, at+1)
	if n := len(s.Airline.Tape("UA")); n != 2 {
		// The take and the incident.
		t.Errorf("the tape has %d lines after a minute with no defect", n)
	}
	if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
		t.Fatal(err)
	}
	s.defectTick(ctx, at-1, at)
	d := answer(t, s, "UA", token, "fix")
	if d.Department != "maintenance" || d.Default != "defer" || optionKeys(d) != "fix, defer" || d.Size != 180 ||
		d.Title != tail+": 21-52 air conditioning pack is inoperative at ORD: fix it now, or defer it" {
		t.Errorf("the question: %+v", d)
	}
	for _, words := range []string{"the work takes 180 minutes", "waits about 80 minutes for the work", "category C", "by the end of day 10 of the world. Today is day 0", "no leg of more than 180 minutes"} {
		if !strings.Contains(d.Detail, words) {
			t.Errorf("the question does not say %q: %s", words, d.Detail)
		}
	}
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(m.Flights[0]).Fix != 80; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("UA1 after the answer: %+v", s.fate.Of(m.Flights[0]))
		}
	}
	// The seat is asked 1 time about a defect.
	s.defectTick(ctx, at-1, at)
	time.Sleep(50 * time.Millisecond)
	if n := len(s.Airline.Inbox("UA")); n != 0 {
		t.Errorf("the seat was asked again: %d questions", n)
	}
}

// The desk takes an aircraft to a station for a defect whose repair
// interval ends, as it does for a check.
//
// N2 stands at Denver each night, which is no station. Its defect of a
// passenger seat has day 1 as its last day: it must be closed in this
// night or in the next. The desk swaps N2 with N1 at Boston from 1000,
// and the night at Chicago closes the defect.
//
// Another N2 has a defect that is over its interval, and does not fly.
// The desk sends it empty to Chicago, with the crew of UA11 from 0600.
func TestTheDeskTakesAnAircraftToAStationForItsDefect(t *testing.T) {
	flights := []world.Flight{
		defectLeg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		defectLeg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		defectLeg("0011", "DEN", "BOS", 6*60, 9*60+30, "N2"),
		defectLeg("0012", "BOS", "DEN", 11*60, 15*60, "N2"),
	}
	build := func(day int) *Sim {
		s, _ := defectSim(flights, dayplan.Options{Calm: true, NoDefects: true, Checks: map[string]dayplan.CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60},
			"UA/N2": {Days: 0, Since: 15*60 - 24*60, Defects: []dayplan.Defect{defectOn(t, "N2", "25-21", day, "DEN")}},
		}}, 60)
		return s
	}
	ctx := context.Background()
	// Found on day -9, category C: the last day is day 1.
	s := build(-9)
	_, _, _, due := s.tailSignals("UA", 60)
	want := []checkSignal{{Tail: "N2", Type: "738", At: "DEN", Days: 0, Left: 3, Due: "a defect must be closed in the night to come or in the next night", Defect: true, DefectLeft: 1}}
	if !reflect.DeepEqual(due, want) {
		t.Fatalf("the aircraft that must come to a station: %+v, want %+v", due, want)
	}
	s.routeToChecks(ctx, "UA")
	words := "N2 has its defect closed at ORD in the night: it has the legs of N1 from 1000, when the 2 are at BOS, and N1 has its legs. no flight changed"
	if got := actions(s, "UA", "has its defect closed"); len(got) != 1 || got[0] != words {
		t.Fatalf("the tape after the desk looked: %q, want %q", got, words)
	}
	if open := s.defectsOf("UA", 60).Open; len(open) != 1 || open[0].Tonight != "ORD" || open[0].NightAt != "ORD" {
		t.Errorf("the defect after the swap: %+v", open)
	}
	if _, _, _, due := s.tailSignals("UA", 60); len(due) != 0 {
		t.Errorf("after the swap: %+v", due)
	}
	// Found on day -10: the last day is today. The aircraft flies, and the
	// defect is not over its interval. A passenger seat needs no part.
	s = build(-10)
	if open := s.defectsOf("UA", 60).Open; len(open) != 1 || open[0].Over || open[0].DaysLeft != 0 || open[0].DueDay != 0 || open[0].Part != "" {
		t.Errorf("the defect on its last day: %+v", open)
	}
	// Found on day -11: the last day was day -1.
	s = build(-11)
	_, _, _, due = s.tailSignals("UA", 60)
	if len(due) != 1 || due[0].Due != "a defect is over its repair interval: it does not fly" || due[0].DefectLeft != -1 {
		t.Fatalf("the aircraft that does not fly: %+v", due)
	}
	s.routeToChecks(ctx, "UA")
	got := actions(s, "UA", "flies to the work on its defect at ORD")
	if len(got) != 1 || !strings.Contains(got[0], "N2 flies DEN-ORD empty") || !strings.Contains(got[0], "off 0600") {
		t.Fatalf("the tape after the desk looked: %q", actions(s, "UA", ""))
	}
	if open := s.defectsOf("UA", 60).Open; len(open) != 1 || open[0].Tonight != "ORD" || !open[0].Over {
		t.Errorf("the defect after the ferry: %+v", open)
	}
}

// The work on the defects of an aircraft that another carrier flies is in
// what the carrier pays that carrier, and not on its maintenance line.
func TestTheWorkOnARegionalAircraftIsInTheFee(t *testing.T) {
	mine, theirs := defectLeg("0001", "BOS", "ORD", 6*60, 8*60, "N1"), defectLeg("0002", "BOS", "ORD", 6*60, 8*60, "N2")
	theirs.Operator = "OO"
	more := []world.Flight{defectLeg("0003", "ORD", "BOS", 14*60, 16*60, "N1"), defectLeg("0004", "ORD", "BOS", 14*60, 16*60, "N2")}
	more[1].Operator = "OO"
	// Each aircraft has a defect of a passenger seat, and stands at the hub
	// from 0800 to 1400: 60 minutes of work, 180 dollars, done at 0900. The
	// night at Boston had other work.
	s, _ := defectSim(append([]world.Flight{mine, theirs}, more...), dayplan.Options{Calm: true, NoDefects: true, Checks: map[string]dayplan.CheckState{
		"UA/N1": {Days: 0, Since: -10 * 60, Used: 7 * 24 * 60, Defects: []dayplan.Defect{defectOn(t, "N1", "25-21", -1, "BOS")}},
		"UA/N2": {Days: 0, Since: -10 * 60, Used: 7 * 24 * 60, Defects: []dayplan.Defect{defectOn(t, "N2", "25-21", -1, "BOS")}},
	}}, 0)
	if own, flown := s.defectCost("UA", 9*60-1); own != 0 || flown != 0 {
		t.Errorf("at 0859: %d and %d", own, flown)
	}
	if own, flown := s.defectCost("UA", 9*60); own != 18000 || flown != 18000 {
		t.Errorf("at 0900: %d on the maintenance line and %d in the fee, want 18000 and 18000", own, flown)
	}
}

// The list says what the night to come closes.
//
// N1 lands at Chicago at 2200 and leaves at 0500: 420 minutes. It must
// have its check, which has the hours first, and its defect of the
// automatic landing system needs 120 minutes: the night at Chicago does
// not close it. The same aircraft with 1 day flown gives the defect the
// hours first, and the night closes it.
func TestTheListSaysWhatTheNightCloses(t *testing.T) {
	for days, tonight := range map[int]string{2: "", 1: "ORD"} {
		s, _ := defectSim([]world.Flight{
			defectLeg("0001", "ORD", "BOS", 5*60, 7*60, "N1"),
			defectLeg("0002", "BOS", "ORD", 20*60, 22*60, "N1"),
		}, dayplan.Options{Calm: true, NoDefects: true, Checks: map[string]dayplan.CheckState{
			"UA/N1": {Days: days, Since: 22*60 - 24*60, Used: 7 * 24 * 60, Defects: []dayplan.Defect{defectOn(t, "N1", "22-11", -1, "BOS")}}}}, 12*60)
		open := s.defectsOf("UA", 12*60).Open
		if len(open) != 1 || open[0].NightAt != "ORD" || open[0].Tonight != tonight {
			t.Errorf("with %d days flown: %+v, want the night at ORD and closed at %q", days, open, tonight)
		}
	}
}

// A seat is not asked about a defect that the station cannot fix, and an
// answer that is the default changes nothing.
//
// An aircraft finds a defect of a passenger seat at Denver, which is no
// station of the carrier: the seat has it on its tape, and no question.
// Another finds a defect of its pack at the hub. The carrier defers each
// defect, the seat answers defer, and the tape has no action.
func TestTheSeatIsNotAskedWhenTheStationCannotFix(t *testing.T) {
	tail, at := defectFinder(t, "25-21", 60, 350)
	s, _ := defectSim([]world.Flight{
		defectLeg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		defectLeg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		defectLeg("0011", "DEN", "BOS", 6*60, 9*60+30, tail),
		defectLeg("0012", "BOS", "DEN", 11*60, 15*60, tail),
	}, dayplan.Options{Calm: true, Checks: map[string]dayplan.CheckState{
		"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/" + tail: {Days: 0, Since: 15*60 - 24*60}}}, at)
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
		t.Fatal(err)
	}
	s.defectTick(context.Background(), at-1, at)
	time.Sleep(100 * time.Millisecond)
	said := 0
	for _, e := range s.Airline.Tape("UA") {
		if e.Kind == "incident" && strings.Contains(e.Text, tail+": 25-21 passenger seat is inoperative, found at DEN") {
			said++
		}
	}
	if said != 1 || len(s.Airline.Inbox("UA")) != 0 {
		t.Errorf("a defect at an airport that is no station: %d lines on the tape and %d questions", said, len(s.Airline.Inbox("UA")))
	}
	// The default.
	s, m, _, at := packWorld(t, 0)
	if _, token, err = s.Airline.Take("UA", "a test"); err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
		t.Fatal(err)
	}
	s.defectTick(context.Background(), at-1, at)
	answer(t, s, "UA", token, "defer")
	for wait := time.Now().Add(5 * time.Second); s.desksBusy.Load() > 0 && time.Now().Before(wait); {
		time.Sleep(5 * time.Millisecond)
	}
	if got := actions(s, "UA", ""); len(got) != 0 || s.fate.Of(m.Flights[0]).Fix != 0 {
		t.Errorf("after the answer that is the default: %q", got)
	}
}

// The seat is asked about a leg that a limit stops at a station that can
// fix the defect, and the desk takes the shorter of the wait and the
// work.
//
// The pack: the desk looks at T - 50. The work is 180 minutes from T, and
// UA1 was to leave at T + 100: the question says about 80 minutes late.
// The seat answers fix.
//
// The automatic landing system: an aircraft finds the defect at the hub
// at T, and is to fly UA1 ORD-BOS from T + 100 to T + 220. Fog is at
// Boston from T + 200 to T + 300. The flight can wait for the fog, 81
// minutes, or for the work of 120 minutes from T, which is 20 minutes.
// The desk has the defect fixed, and UA1 leaves 20 minutes late.
func TestTheDeskTakesTheShorterOfTheWaitAndTheWork(t *testing.T) {
	s, m, tail, _ := packWorld(t, -50)
	_, token, err := s.Airline.Take("UA", "a test")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "maintenance", true); err != nil {
		t.Fatal(err)
	}
	done := make(chan bool)
	go func() { s.askAircraft(context.Background(), m.Flights[0]); close(done) }()
	d := answer(t, s, "UA", token, "fix")
	<-done
	if optionKeys(d) != "desk, fix, cancel" || !strings.Contains(d.Detail, "The work takes 180 minutes, and the flight leaves about 80 minutes late") || d.Title != "UA1 ORD-SFO: "+tail+" cannot fly it with a defect" {
		t.Errorf("the question: %+v", d)
	}
	if a := s.fate.Of(m.Flights[0]); a.Cancelled || a.Fix != 80 {
		t.Errorf("UA1 after the answer fix: %+v", a)
	}

	tail, at := defectFinder(t, "22-11", 300, 700)
	s, m = defectSim([]world.Flight{defectLeg("0001", "ORD", "BOS", at+100, at+220, tail)},
		dayplan.Options{Defects: map[string]dayplan.MxPolicy{"UA": {Fix: dayplan.FixNone, Order: dayplan.OrderDue}},
			Weather: []dayplan.Cell{{Name: "BOSA", Airports: []string{"BOS"}, Start: at + 200, End: at + 300, Factor: 0.55}},
			Checks:  map[string]dayplan.CheckState{"UA/" + tail: {Days: 0, Since: -10 * 60}}}, at-50)
	one := m.Flights[0]
	if !s.fate.Of(one).ForLimit() {
		t.Fatalf("UA1 before the desk: %+v", s.fate.Of(one))
	}
	s.askAircraft(context.Background(), one)
	if a := s.fate.Of(one); a.Cancelled || a.Fix != 20 || a.DepDelay != 20 {
		t.Errorf("UA1 after the desk: %+v", a)
	}
	if got := actions(s, "UA", "is fixed at ORD"); len(got) != 1 {
		t.Errorf("the tape: %q", actions(s, "UA", ""))
	}
}

// The desk sends an aircraft to the nearest station that has the part.
//
// Miami is a station of UA, and not the hub: N3 and N4 end the day
// there. N2 stands at Tampa, which is no station, with a defect of its
// pack. UA11 TPA-SEA is 330 minutes, and the pack stops it. Miami is 330
// km from Tampa and Chicago is 1,620 km. With the part at Miami, N2 flies
// to Miami. With no part at Miami it flies to Chicago, which is the hub
// and has each part. An aircraft that stands at a station which has the
// part goes nowhere. With Miami closed, the aircraft goes to Chicago.
func TestTheDeskSendsAnAircraftToTheStationThatHasThePart(t *testing.T) {
	flights := []world.Flight{
		defectLeg("0001", "ORD", "BOS", 7*60, 9*60, "N1"),
		defectLeg("0002", "BOS", "ORD", 10*60, 12*60, "N1"),
		defectLeg("0021", "ORD", "MIA", 8*60, 11*60, "N3"),
		defectLeg("0022", "ORD", "MIA", 9*60, 12*60, "N4"),
		defectLeg("0011", "TPA", "SEA", 6*60, 11*60+30, "N2"),
	}
	build := func(d dayplan.Defect) *Sim {
		s, _ := defectSim(flights, dayplan.Options{Calm: true, NoDefects: true, Checks: map[string]dayplan.CheckState{
			"UA/N1": {Days: 1, Since: 12*60 - 24*60}, "UA/N3": {Days: 1, Since: 11*60 - 24*60}, "UA/N4": {Days: 1, Since: 12*60 - 24*60},
			"UA/N2": {Days: 0, Since: -10 * 60, Defects: []dayplan.Defect{d}},
		}}, 3*60+30)
		return s
	}
	var here, away dayplan.Defect
	look := build(defectOn(t, "N2", "21-52", -1, "TPA"))
	if got := strings.Join(look.fate.Stations(look.Manifest, "UA"), " "); !strings.Contains(got, "MIA") || !strings.Contains(got, "ORD") || strings.Contains(got, "TPA") {
		t.Fatalf("the stations of UA: %s", got)
	}
	for day := -1; day >= -9; day-- {
		d := defectOn(t, "N2", "21-52", day, "TPA")
		if look.fate.HasPart("UA", "MIA", d) {
			if here.ID == "" {
				here = d
			}
		} else if away.ID == "" {
			away = d
		}
	}
	if here.ID == "" || away.ID == "" {
		t.Fatal("no defect of 9 days has its part at Miami, or each has it")
	}
	for _, c := range []struct {
		d  dayplan.Defect
		to string
	}{{here, "MIA"}, {away, "ORD"}} {
		s := build(c.d)
		eleven := s.Manifest.Flights[4]
		s.askAircraft(context.Background(), eleven)
		if a := s.fate.Of(eleven); !a.ForLimit() {
			t.Fatalf("UA11 after the desk: %+v", a)
		}
		got := actions(s, "UA", "N2 flies to the work on its defect at "+c.to)
		if len(got) != 1 || !strings.Contains(got[0], "N2 flies TPA-"+c.to+" empty") {
			t.Errorf("with the defect %s the desk sends N2 to %s: %q", c.d.ID, c.to, actions(s, "UA", ""))
		}
	}
	s := build(away)
	for _, c := range []struct {
		at   string
		d    dayplan.Defect
		want string
	}{{"TPA", here, "MIA"}, {"TPA", away, "ORD"}, {"MIA", here, ""}, {"MIA", away, "ORD"}, {"ORD", away, ""}, {"ORD", here, ""}} {
		if got := s.stationWithPart("UA", c.at, c.d); got != c.want {
			t.Errorf("from %s with the defect %s the station is %q, want %q", c.at, c.d.ID, got, c.want)
		}
	}
	s.closed["MIA"] = true
	if got := s.stationWithPart("UA", "TPA", here); got != "ORD" {
		t.Errorf("with Miami closed the station is %q, want ORD", got)
	}
}

// The maintenance desk decides only about a leg that a limit stops.
//
// UA1 ORD-BOS has its aircraft, and lands at Boston when the fog has
// ended: the desk says nothing about it, asks nothing, and changes
// nothing.
func TestTheDeskDecidesOnlyAboutALegThatALimitStops(t *testing.T) {
	s, m := fogWorld(t, 3*60+30, -1)
	one := m.Flights[0]
	before := s.fate.Of(one)
	if before.Cancelled {
		t.Fatalf("UA1 before the desk: %+v", before)
	}
	s.askLimit(context.Background(), one)
	if got := actions(s, "UA", ""); len(got) != 0 || len(s.Airline.Inbox("UA")) != 0 {
		t.Errorf("the desk decided about UA1: %q, and %d questions", got, len(s.Airline.Inbox("UA")))
	}
	if after := s.fate.Of(one); !reflect.DeepEqual(after, before) || s.fate.Aircraft(one) != "N1" {
		t.Errorf("UA1 after the desk: %+v, want %+v", after, before)
	}
}
