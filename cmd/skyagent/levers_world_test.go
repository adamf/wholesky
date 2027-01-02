package main

import (
	"context"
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
