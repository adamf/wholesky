package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"reflect"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/sim"
	"github.com/adamf/wholesky/internal/world"
)

// The 3 outcomes of the ready lever through the tools of a seat, on a
// booted world of 1 carrier, 2 airports and 48 flights. The test of the
// seat's route in package sim has the same day
// (TestTheReadyLeverThroughTheRouteHasThreeOutcomes), and this test has
// the same answers, field for field, from the tool act.
//
// LH has an arrival at HUB each 10 minutes from 0800, 6 an hour, each 75
// minutes from OUT. LH0500 to LH0511 land from 1400. The world is still:
// it draws no weather and no delay of its own. At 0600 the model adds
// weather that halves the rate of HUB from 1400 to 1600, with the tool
// inject: a slot each 20 minutes. LH0501 waits 10 minutes, and each flight
// behind waits 10 more: LH0511 waits 110.
//
// At 0600 LH0511 reports ready: no slot before its own is free, and the
// answer is the refusal of the machine of the slot. At 1256 LH0501 is
// cancelled. LH0502 leaves in 29 minutes, so the cancellation does not
// move it. It reports ready, and it lands at 1420 with no wait: the slot
// is given back, and it leaves at 1305. LH0505 then waits 30 minutes and
// has the controlled time 1416. At 1336 LH0504 is cancelled, and LH0505
// reports ready: it has the slot of 1500, a wait of 10 minutes and the
// controlled time 1356. The slot is improved and still held. The same
// lever again is refused.
func TestTheReadyLeverThroughTheToolHasThreeOutcomes(t *testing.T) {
	t.Cleanup(debug.FreeOSMemory)
	m := &world.Manifest{Airports: []world.Airport{{IATA: "HUB", ICAO: "XHUB", Country: "Germany", Lat: 50, Lon: 8}, {IATA: "OUT", ICAO: "XOUT", Country: "Germany", Lat: 48, Lon: 11}},
		Carriers: []world.Carrier{{Designator: "LH", ICAO: "DLH", Hub: "HUB"}}}
	arrival := func(number, arr int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "LH", Number: fmt.Sprintf("%04d", number), From: "OUT", To: "HUB", DepMin: arr - 75, ArrMin: arr, BlockMin: 75, KM: 400, Seats: 100})
	}
	for i := 0; i < 36; i++ {
		arrival(100+i, 8*60+i*10)
	}
	for i := 0; i < 12; i++ {
		arrival(500+i, 14*60+i*10)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	s, err := sim.Boot(ctx, m, sim.Options{Console: "127.0.0.1:0", AllowPrivatePeers: true, GDSCount: 1, NoCrew: true, Still: true, DecisionWindow: 30 * time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	t.Cleanup(s.Stop)
	s.HoldClock(6 * 60)
	srv := httptest.NewServer(s.Switch.API.Handler())
	t.Cleanup(srv.Close)
	b := &booted{t: t, sim: s, url: srv.URL, code: "LH"}
	b.sess, b.ctx = b.session()
	if _, refused := b.call("take_seat", map[string]any{"carrier": "LH", "holder": "the model"}); refused != "" {
		t.Fatalf("the seat of LH was not taken: %s", refused)
	}
	// Before the weather no regulation holds LH0511: its slot is open, and
	// the answer is the refusal of the slot's machine, with no command.
	{
		why := "no regulation and no program holds the flight: it has no controlled time"
		want := map[string]any{"error": "the slot of LH0511 from OUT is open and cannot be improved: " + why + ". Nothing can be asked of it.",
			"refusal": map[string]any{"class": "slot", "subject": "the slot of LH0511 from OUT", "is": "open", "asked": "be improved", "why": why, "can": []any{}}}
		if out, said := b.call("act", map[string]any{"kind": "ready", "flight": "LH0511", "board": "OUT"}); said == "" || !reflect.DeepEqual(out, want) {
			t.Fatalf("LH0511 ready with no slot answered %v\nwant the refusal %v", out, want)
		}
	}
	if out, refused := b.call("inject", map[string]any{"kind": "weather", "airport": "HUB", "in": 480, "duration": 120, "factor": 0.5}); refused != "" {
		t.Fatalf("the weather at HUB: %v %s", out, refused)
	}
	// The name of the regulation is the Network Manager's, with the day of
	// the month in it: the test reads it in the first refusal.
	act := func(kind, number string) (map[string]any, string) {
		t.Helper()
		return b.call("act", map[string]any{"kind": kind, "flight": "LH" + number, "board": "OUT"})
	}
	reg := ""
	refused := func(number, before string) map[string]any {
		subject, why := "the slot of LH"+number+" from OUT in "+reg, "the message was sent, and no time is free before "+before+" in "+reg
		return map[string]any{"error": subject + " is held and cannot be improved: " + why + ". It can: subs, ready.",
			"refusal": map[string]any{"class": "slot", "subject": subject, "is": "held", "asked": "be improved", "why": why, "can": []any{"subs", "ready"}}}
	}
	// No time is free.
	out, said := act("ready", "0511")
	if r, _ := out["refusal"].(map[string]any); r != nil {
		reg = strings.TrimPrefix(fmt.Sprint(r["subject"]), "the slot of LH0511 from OUT in ")
	}
	if want := refused("0511", "1636"); said == "" || !strings.HasPrefix(reg, "XHUBA") || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0511 ready at 0600 answered %v\nwant the refusal %v", out, want)
	}
	// The slot is given back.
	s.HoldClock(12*60 + 56)
	if out, said := act("cancel", "0501"); said != "" {
		t.Fatalf("the cancel of LH0501: %v %s", out, said)
	}
	out, said = act("ready", "0502")
	want := map[string]any{"ok": "done", "result": "REA sent; SLC: the flight is no longer held", "was": "LH502 OUT-HUB scheduled, leaves 1325", "is": "LH502 OUT-HUB scheduled, leaves 1305",
		"moves": []any{map[string]any{"class": "slot", "subject": "the slot of LH0502 from OUT in " + reg, "was": "held", "on": "be given back", "is": "open", "what": "the flight is no longer held, and leaves at 1305"}}}
	if said != "" || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0502 ready at 1256 answered %v %s\nwant %v", out, said, want)
	}
	// The slot is improved, and the flight is still held.
	s.HoldClock(13*60 + 36)
	if out, said := act("cancel", "0504"); said != "" {
		t.Fatalf("the cancel of LH0504: %v %s", out, said)
	}
	out, said = act("ready", "0505")
	want = map[string]any{"ok": "done", "result": "REA sent; SRM: new CTOT 1356", "was": "LH505 OUT-HUB scheduled, leaves 1405", "is": "LH505 OUT-HUB scheduled, leaves 1345",
		"moves": []any{map[string]any{"class": "slot", "subject": "the slot of LH0505 from OUT in " + reg, "was": "held", "on": "be improved", "is": "held", "what": "the controlled time is 1356, and was 1416"}}}
	if said != "" || !reflect.DeepEqual(out, want) {
		t.Fatalf("LH0505 ready at 1336 answered %v %s\nwant %v", out, said, want)
	}
	out, said = act("ready", "0505")
	if want := refused("0505", "1356"); said == "" || !reflect.DeepEqual(out, want) {
		t.Errorf("LH0505 ready a second time answered %v\nwant the refusal %v", out, want)
	}
}

// The noc tool has a broken law with its words. The view is the one that
// a booted world gives for BA when the plan moved BA0102 to 1330 and the
// 2 parties of the carrier hold 1300
// (TestABrokenLawIsOnTheOperationsCentreWithItsWords in package sim). The
// tool gives laws as the view has it: the law, what it says, the 1 flight
// that was held, the 2 breaches, and the first breach with its subject
// and its text. The page of the operations centre makes its line of the
// same fields.
func TestTheNocToolHasABrokenLawWithItsWords(t *testing.T) {
	const laws = `[{"law":"C1","about":"the passengers of a cancelled flight are on the flight, moved, left or refunded, and the counts add up","checked":0,"breaches":0},` +
		`{"law":"N1","about":"each party that was told a time of a flight holds the time that the day's plan has, and each party of the carrier knows of a cancellation","checked":1,"breaches":2,` +
		`"first":{"law":"N1","subject":"BA0102 from XAA","text":"departure control has the departure at 1300 and the arrival at 1440, and the flight leaves at 1330 and lands at 1510"}}]`
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/carrier/BA/noc" {
			w.Write([]byte(`{"carrier":"BA","laws":` + laws + `}`)) //nolint:errcheck
			return
		}
		w.Write([]byte(`{}`)) //nolint:errcheck
	}))
	defer world.Close()
	_, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "BA", token: "tok"})
	out, refused := callOn(t, sess, ctx, "noc", map[string]any{})
	got, _ := out["laws"].([]any)
	if refused != "" || len(got) != 2 {
		t.Fatalf("the noc tool answered %v %s, want the 2 laws", out, refused)
	}
	c1, _ := got[0].(map[string]any)
	n1, _ := got[1].(map[string]any)
	first, _ := n1["first"].(map[string]any)
	if c1["law"] != "C1" || c1["breaches"] != 0.0 || c1["first"] != nil {
		t.Errorf("the law C1, which holds, is %v", c1)
	}
	if n1["law"] != "N1" || n1["checked"] != 1.0 || n1["breaches"] != 2.0 || !strings.HasPrefix(fmt.Sprint(n1["about"]), "each party that was told a time of a flight holds the time") ||
		first["subject"] != "BA0102 from XAA" || first["text"] != "departure control has the departure at 1300 and the arrival at 1440, and the flight leaves at 1330 and lands at 1510" {
		t.Errorf("the law N1, which is broken, is %v: want 2 breaches in 1 flight, the words of the law and the first breach", n1)
	}
}

// The tools give 2 lines that a page shows: what a carrier earned for the
// passengers of other carriers, and the waits for connecting passengers.
// The world is a stub with the 2 views as a world gives them.
//
// United flew passengers of another carrier for fares of 412.50: the
// scorecard has carried_for_others 41250 under sales, the tool
// carrier_state gives it, and its text says what the line is. On the day 3
// departures waited for connecting passengers, 41 minutes in all, and 17
// connections were saved: the tool noc gives the 3 figures under day.
func TestTheToolsHaveTheFaresCarriedForOthersAndTheWaits(t *testing.T) {
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/carrier/UA/state":
			w.Write([]byte(`{"carrier":"UA","pos":600,"score":{"revenue":1041250,"sales":{"tickets":3,"carried_for_others":41250}},"flights":[]}`)) //nolint:errcheck
		case "/carrier/UA/noc":
			w.Write([]byte(`{"carrier":"UA","day":{"waited":3,"wait_min":41,"connections_saved":17}}`)) //nolint:errcheck
		default:
			w.Write([]byte(`{}`)) //nolint:errcheck
		}
	}))
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "UA", token: "tok"})
	state, refused := callOn(t, sess, ctx, "carrier_state", map[string]any{})
	score, _ := state["score"].(map[string]any)
	sales, _ := score["sales"].(map[string]any)
	if refused != "" || sales["carried_for_others"] != 41250.0 {
		t.Errorf("carrier_state answered %v %s, want carried_for_others 41250 under score.sales", state, refused)
	}
	if !strings.Contains(tools["carrier_state"], "carried_for_others is revenue in cents") {
		t.Errorf("the text of carrier_state does not say what carried_for_others is")
	}
	noc, refused := callOn(t, sess, ctx, "noc", map[string]any{})
	day, _ := noc["day"].(map[string]any)
	if refused != "" || day["waited"] != 3.0 || day["wait_min"] != 41.0 || day["connections_saved"] != 17.0 {
		t.Errorf("noc answered %v %s, want 3 waits, 41 minutes and 17 connections saved under day", noc, refused)
	}
	for _, word := range []string{"waited", "wait_min", "connections_saved"} {
		if !strings.Contains(tools["noc"], word) {
			t.Errorf("the text of noc does not name %s", word)
		}
	}
}

// The lever divider through the tools of a seat, on a booted world of 1
// carrier, 2 airports and 1 flight, still. BA0100 is an Airbus A319 of
// British Airways: 143 seats with no row in front of the movable divider,
// rows of 6 seats, and 4 of a row sold in front. The sale starts with the
// divider behind row 2: 8 seats of business and 131 of the main cabin. 8
// seats of business are sold.
//
// rm_flight has the divider: row 2, 10 rows at the most, and the seats
// and the bookings of the 2 cabins. Behind row 4 the cabins have 16 and
// 143 - 24 = 119 seats: the tool act answers done with 2 moves, 1 of each
// cabin. Behind row 2 again: done with 2 moves, because 8 seats hold the 8
// that are sold. Behind row 1 the cabin in front has 4 seats: the answer
// is the refusal of the cabin's machine. Row 0 is a value and not "no
// row": it is refused by the machine, with 0 seats for the 8 sold.
func TestTheDividerLeverThroughTheTool(t *testing.T) {
	t.Cleanup(debug.FreeOSMemory)
	if l, ok := cabins.At("BA", "319"); !ok || l.Version() != "C8Y131" {
		t.Fatalf("the Airbus A319 of British Airways has the layout %v (%v), and the test was written for C8Y131", l.Seats, ok)
	}
	m := &world.Manifest{Layouts: world.LayoutsByCarrier,
		Airports: []world.Airport{{IATA: "XAA", ICAO: "XXAA", Name: "XAA", City: "XAA", Country: "Testland", Lat: 50, Lon: 0, TZ: "UTC"}, {IATA: "XBB", ICAO: "XXBB", Name: "XBB", City: "XBB", Country: "Testland", Lat: 50, Lon: 7, TZ: "UTC"}},
		Carriers: []world.Carrier{{Designator: "BA", Name: "BA Airways", Country: "Testland", ICAO: "BAX", Hub: "XAA", TTYAddress: "XAARMBA", Format: "typeb", Transport: "tcp"}},
		Flights:  []world.Flight{{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700, BlockMin: 100, KM: 500, Equipment: "319", Seats: 139, Cabins: "C8Y131"}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	t.Cleanup(cancel)
	s, err := sim.Boot(ctx, m, sim.Options{Console: "127.0.0.1:0", AllowPrivatePeers: true, GDSCount: 1, NoCrew: true, Still: true, DecisionWindow: 30 * time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	t.Cleanup(s.Stop)
	s.HoldClock(6 * 60)
	srv := httptest.NewServer(s.Switch.API.Handler())
	t.Cleanup(srv.Close)
	b := &booted{t: t, sim: s, url: srv.URL, code: "BA"}
	b.sess, b.ctx = b.session()
	if _, refused := b.call("take_seat", map[string]any{"carrier": "BA", "holder": "the model"}); refused != "" {
		t.Fatalf("the seat of BA was not taken: %s", refused)
	}
	for i := 0; i < 8; i++ {
		if _, err := s.Book(ctx, s.Flights["BA"][0], "J", 0, fmt.Sprintf("FRONT%d", i)); err != nil {
			t.Fatalf("booking %d: %v", i+1, err)
		}
	}
	at := map[string]any{"flight": "BA0100", "board": "XAA"}
	divider := func(row, c, y float64) map[string]any {
		return map[string]any{"row": row, "most": 10.0, "front": "C", "behind": "Y", "sold_of_a_row": 4.0, "row_seats": 6.0,
			"seats": map[string]any{"C": c, "Y": y}, "sold": map[string]any{"C": 8.0, "Y": 0.0}}
	}
	// The bookings come to the count in their own time.
	var got any
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end) && !reflect.DeepEqual(got, divider(2, 8, 131)); time.Sleep(25 * time.Millisecond) {
		out, _ := b.call("rm_flight", at)
		got = out["divider"]
	}
	if !reflect.DeepEqual(got, divider(2, 8, 131)) {
		t.Fatalf("rm_flight has the divider %v, want %v", got, divider(2, 8, 131))
	}
	move := func(row int) (map[string]any, string) {
		t.Helper()
		return b.call("act", map[string]any{"kind": "divider", "flight": "BA0100", "board": "XAA", "row": row})
	}
	done := func(row, was, c, y, cWas, yWas int) {
		t.Helper()
		out, said := move(row)
		cabin := func(name string, seats, before, sold int) map[string]any {
			return map[string]any{"class": "cabin", "subject": "BA0100 from XAA, cabin " + name, "was": "on sale", "on": "move the divider", "is": "on sale",
				"what": fmt.Sprintf("it has %d seats with the divider behind row %d, and had %d with it behind row %d; %d are sold", seats, row, before, was, sold)}
		}
		if moves := []any{cabin("C", c, cWas, 8), cabin("Y", y, yWas, 0)}; said != "" || out["ok"] != "done" || !reflect.DeepEqual(out["moves"], moves) {
			t.Fatalf("the divider behind row %d answered %v %s\nwant done with the moves %v", row, out, said, moves)
		}
		if view, _ := b.call("rm_flight", at); !reflect.DeepEqual(view["divider"], divider(float64(row), float64(c), float64(y))) {
			t.Fatalf("after the move rm_flight has the divider %v, want %v", view["divider"], divider(float64(row), float64(c), float64(y)))
		}
	}
	refused := func(row int, why string) {
		t.Helper()
		out, said := move(row)
		subject := "BA0100 from XAA, cabin C"
		want := map[string]any{"error": "cabin " + subject + " is on sale and cannot move the divider: " + why + ". It can: capacity, authorize, class, divider, lift.",
			"refusal": map[string]any{"class": "cabin", "subject": subject, "is": "on sale", "asked": "move the divider", "why": why, "can": []any{"capacity", "authorize", "class", "divider", "lift"}}}
		if said == "" || !reflect.DeepEqual(out, want) {
			t.Errorf("the divider behind row %d answered %v\nwant the refusal %v", row, out, want)
		}
	}
	done(4, 2, 16, 119, 8, 131)
	done(2, 4, 8, 131, 16, 119)
	refused(1, "8 seats are sold in front of the divider, and 1 row has 4 at the most: 4 of a row of 6")
	refused(0, "8 seats are sold in front of the divider, and 0 rows have 0 at the most: 4 of a row of 6")
	if view, _ := b.call("rm_flight", at); !reflect.DeepEqual(view["divider"], divider(2, 8, 131)) {
		t.Errorf("after the 2 refusals rm_flight has the divider %v, want it behind row 2", view["divider"])
	}
	if !strings.Contains(actionsText(), "divider") {
		t.Errorf("the text of the tool act does not name the lever divider")
	}
}

// The tool laws gives a law with the first 3 breaches in words, and a law
// that a day is not held to with its cause. The world is a stub. The view
// of the operations centre of BA has N1 with 2 breaches of BA0102, and L4
// with 40 crew members that a recorded day does not hold. The operator's
// report has 1 law of the cabins. The tool gives each list as it is, with
// the carrier or the world that it is of.
func TestTheLawsToolHasTheBreachesAndWhatIsNotHeld(t *testing.T) {
	const own = `[{"law":"N1","about":"each party that was told a time of a flight holds the time that the day's plan has","checked":1,"breaches":2,` +
		`"first":{"law":"N1","subject":"BA0102 from XAA","text":"departure control has the departure at 1300"},` +
		`"firsts":[{"law":"N1","subject":"BA0102 from XAA","text":"departure control has the departure at 1300"},{"law":"N1","subject":"BA0102 from XAA","text":"distribution has the departure at 1300"}]},` +
		`{"law":"L4","about":"a crew member is where the leg begins","checked":0,"breaches":0,"not_held":40,"why_not_held":"a recorded day: the record has the times of each leg and not its crew"}]`
	const whole = `[{"law":"L14","about":"a cabin is not sold over the most that it is authorised to hold","checked":28,"breaches":0}]`
	var asked []string
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/carrier/BA/noc":
			w.Write([]byte(`{"carrier":"BA","laws":` + own + `}`)) //nolint:errcheck
		case "/invariants.json":
			w.Write([]byte(`{"ok":true,"laws":` + whole + `}`)) //nolint:errcheck
		default:
			w.Write([]byte(`{}`)) //nolint:errcheck
		}
	}))
	defer world.Close()
	_, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "BA", token: "tok"})
	decoded := func(text string) []any {
		var v []any
		json.Unmarshal([]byte(text), &v) //nolint:errcheck
		return v
	}
	out, refused := callOn(t, sess, ctx, "laws", map[string]any{})
	if refused != "" || out["of"] != "BA" || !reflect.DeepEqual(out["laws"], decoded(own)) {
		t.Errorf("the tool laws answered %v %s\nwant the laws of BA as the view has them", out, refused)
	}
	list, _ := out["laws"].([]any)
	if len(list) == 2 {
		n1, _ := list[0].(map[string]any)
		l4, _ := list[1].(map[string]any)
		if firsts, _ := n1["firsts"].([]any); len(firsts) != 2 || firsts[1].(map[string]any)["text"] != "distribution has the departure at 1300" {
			t.Errorf("N1 has the first breaches %v, want the 2 with their words", n1["firsts"])
		}
		if l4["not_held"] != 40.0 || !strings.HasPrefix(fmt.Sprint(l4["why_not_held"]), "a recorded day") {
			t.Errorf("L4 is %v, want 40 crew members not held, with the cause", l4)
		}
	}
	out, refused = callOn(t, sess, ctx, "laws", map[string]any{"world": true})
	if refused != "" || out["of"] != "the world" || !reflect.DeepEqual(out["laws"], decoded(whole)) {
		t.Errorf("the tool laws with world true answered %v %s\nwant the laws of the operator's report", out, refused)
	}
	if want := []string{"GET /carrier/BA/noc", "GET /invariants.json"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("the world was asked %v, want %v", asked, want)
	}
}

// The tools times_held and aircraft (with tail) ask the 2 routes of 1
// thing, with the flight or the aircraft in the address, and give the
// view as the world has it. The world is a stub.
func TestTheToolsOfOneFlightAndOfOneAircraft(t *testing.T) {
	const times = `{"flight":"BA0102","from":"XAA","to":"XBB","std":"1200","sta":"1340","leaves":"1330","lands":"1510","told":true,"parties":[{"party":"departure control","holds":"holds a new time","dep":"1300","arr":"1440","agrees":false}]}`
	const line = `{"tail":"N1","by_week":true,"today":"Sun","week":[{"day":"Mon","digit":1,"legs":[{"flight":"UA0001","from":"ORD","to":"BOS","std":"0700","sta":"0900"}]}]}`
	var asked []string
	world := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.Method+" "+r.URL.RequestURI())
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/carrier/BA/times":
			w.Write([]byte(times)) //nolint:errcheck
		case "/carrier/BA/line":
			w.Write([]byte(line)) //nolint:errcheck
		default:
			w.Write([]byte(`{"carrier":"BA","out_of_place":[]}`)) //nolint:errcheck
		}
	}))
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, code: "BA", token: "tok"})
	decoded := func(text string) map[string]any {
		var v map[string]any
		json.Unmarshal([]byte(text), &v) //nolint:errcheck
		return v
	}
	if out, refused := callOn(t, sess, ctx, "times_held", map[string]any{"flight": "BA0102", "board": "XAA"}); refused != "" || !reflect.DeepEqual(out, decoded(times)) {
		t.Errorf("times_held answered %v %s\nwant the view of the flight", out, refused)
	}
	if out, refused := callOn(t, sess, ctx, "aircraft", map[string]any{"tail": "N1"}); refused != "" || !reflect.DeepEqual(out, decoded(line)) {
		t.Errorf("aircraft with a tail answered %v %s\nwant the line of the aircraft", out, refused)
	}
	if out, refused := callOn(t, sess, ctx, "aircraft", map[string]any{}); refused != "" || out["carrier"] != "BA" {
		t.Errorf("aircraft with no tail answered %v %s, want the aircraft of the carrier", out, refused)
	}
	if want := []string{"GET /carrier/BA/times?flight=BA0102&board=XAA", "GET /carrier/BA/line?tail=N1", "GET /carrier/BA/aircraft"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("the world was asked %v, want %v", asked, want)
	}
	for tool, word := range map[string]string{"times_held": "agrees", "aircraft": "by_week", "rm_flight": "in_books"} {
		if !strings.Contains(tools[tool], word) {
			t.Errorf("the text of %s does not name %s", tool, word)
		}
	}
}
