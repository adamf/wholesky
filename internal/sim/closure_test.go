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

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A person closes an airport from the globe, and opens it again. The
// world is the one of the routings, on real sockets, and the calls go
// through the route that the globe's page calls. BA0200 leaves XAA at
// 1030 and is at the hub XHB at 1130. BA0210 leaves at 1040 and is there
// at 1140. 4 passengers are in BA's book for BA0200.
//
// The 2 aircraft are of the type of the table that is nearest to 10 seats,
// a turboprop at 510 km an hour. The dispatch desk released each flight 60
// minutes before its time, under the European scheme. The alternate is
// XAA, the nearest airport that the schedule leaves: 393 km from XHB,
// which are 393 x 1.05 / 510 hours, 49 minutes. The contingency fuel is 5
// minutes of a hold, which is more than 5 % of the trip fuel: each flight
// can hold 5 minutes.
//
// XHB is closed at 1050, with both flights in the air. The plan has BA0200
// leave its hold at 1135 and land at XAA at 1224, 54 minutes late, and
// BA0210 leave its hold at 1145. Until then no message is sent. At 1135
// BA sends 1 diversion message for BA0200, and the globe turns the
// aircraft to XAA. The airport has no end to its closure: the passengers
// are taken as flown on at the end of the day, 750 minutes late.
//
// XHB is opened at 1142. BA0210 holds since 1140: it lands at XHB, 2
// minutes late, and BA sends no message for it. BA0200 has left its hold
// and lands at XAA. A ferry from XAA to XHB takes the 60 minutes of the
// schedule's flight, and leaves 30 minutes after the landing: with XHB
// open the passengers are there at 1354, 144 minutes late.
//
// XHB is closed again at 1143, and is closed when BA0200 lands at XAA at
// 1224: the carrier's tape has the passengers at XHB at the end of the
// day.
func TestAnAirportThatIsClosedFromTheGlobe(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorldIn(ctx, t, time.Hour, "",
		world.Flight{Carrier: "BA", Number: "0210", From: "XAA", To: "XHB", DepMin: 640, ArrMin: 700, BlockMin: 60, Seats: 10, KM: 500})
	ba, day, f, g := s.Tenants["BA"], s.BookingDate, by["BA0200"], by["BA0210"]
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{preDay(1, "ABOARD", 4, day, "ota", f)}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if !listed(ctx, t, ba, f, day) {
		t.Fatal("departure control never opened BA0200")
	}
	mux := http.NewServeMux()
	s.Eye.Routes(mux)
	s.airlineSrv.Routes(mux)
	// Each call of the globe is from another visitor: the world lets a
	// visitor close or open 1 airport in 30 seconds.
	globe := func(action, iata, visitor string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"action": action, "airport": iata})
		req := httptest.NewRequest(http.MethodPost, "/eye/chaos", bytes.NewReader(body))
		req.RemoteAddr = visitor + ":4000"
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("POST /eye/chaos %s %s: %d %s", action, iata, rec.Code, rec.Body)
		}
	}
	sent := func() (n int, last string) {
		t.Helper()
		msgs, err := ba.Store.ListMessages(ctx, store.MessageFilter{Limit: 10000})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range msgs {
			if m.Kind == "DIV" {
				if full, _ := ba.Store.GetMessage(ctx, m.ID); full != nil && last == "" {
					last = strings.ReplaceAll(string(full.Raw), "\r", "")
				}
				n++
			}
		}
		return n, last
	}
	diversions := func() []airline.Diversion {
		t.Helper()
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/carrier/BA/noc", nil))
		var view struct {
			Diversions []airline.Diversion `json:"diversions"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("GET /carrier/BA/noc: %d %v", rec.Code, err)
		}
		return view.Diversions
	}
	sky := s.aloftAt(day, 540)
	fly := func(from, to int) {
		t.Helper()
		desksIdle(t, s)
		s.clock.Sync(time.Now(), float64(to), 0)
		s.flyFlights(ctx, day, from, to, sky)
		desksIdle(t, s)
	}
	fly(540, 650)
	if sky.air[dayplan.Key(f)] == nil || sky.air[dayplan.Key(g)] == nil {
		t.Fatal("BA0200 and BA0210 did not leave")
	}
	for _, x := range []world.Flight{f, g} {
		rel := s.given(x)
		if rel == nil || rel.alt != "XAA" || rel.altKM != 393 || rel.altMin != 49 || rel.hold != 5 || rel.rules != "CAT.OP.MPA.181" {
			t.Fatalf("the release of %s: %+v\nwant the alternate XAA at 393 km and 49 minutes, and 5 minutes of a hold", flightName(x), rel)
		}
	}

	globe("close", "XHB", "192.0.2.1")
	if !s.closedAt("XHB") {
		t.Fatal("XHB does not read as closed")
	}
	if a := s.fate.Of(f); a.Divert != "XAA" || a.CurfewAt != "XHB" || a.DivertWhy != dayplan.ShutClosed || a.DivertAt != 695 || a.AirHold != 54 || a.ArrDelay != 54 {
		t.Errorf("BA0200 after the closure: %+v\nwant a hold to 1135 and 49 minutes to XAA", a)
	}
	if a := s.fate.Of(g); a.Divert != "XAA" || a.DivertAt != 705 || a.AirHold != 54 {
		t.Errorf("BA0210 after the closure: %+v\nwant a hold to 1145 and 49 minutes to XAA", a)
	}
	// The flights fly on to their airport, and no message is sent before
	// one of them leaves its hold. The desk tells the carrier of both.
	fly(650, 694)
	if n, _ := sent(); n != 0 {
		t.Errorf("BA sent %d diversion messages before 1135, want none", n)
	}
	tape := func() []string {
		var lines []string
		for _, ev := range s.Airline.Tape("BA") {
			lines = append(lines, ev.Text)
		}
		return lines
	}
	count := func(line string) (n int) {
		for _, l := range tape() {
			if l == line {
				n++
			}
		}
		return n
	}
	told := []string{
		"BA200 XAA-XHB lands at its alternate XAA, 54 minutes later than its time: XHB is closed when it comes",
		"BA210 XAA-XHB lands at its alternate XAA, 54 minutes later than its time: XHB is closed when it comes",
	}
	for wait := time.Now().Add(20 * time.Second); count(told[0])+count(told[1]) < 2 && time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
	}
	fly(694, 695)
	n, raw := sent()
	if n != 1 || !strings.Contains(raw, "\nBA200/") || !strings.Contains(raw, "\nEA1224 XAA\n") || !strings.Contains(raw, "SI DIVERSION AIRPORT CLOSED XHB") {
		t.Errorf("BA sent %d diversion messages at 1135, want 1 for BA200 with EA1224 XAA:\n%s", n, raw)
	}
	// The globe turns the aircraft when the message reaches it.
	turned := false
	for wait := time.Now().Add(20 * time.Second); !turned && time.Now().Before(wait); time.Sleep(25 * time.Millisecond) {
		for _, p := range s.Eye.PlanesTo("XAA") {
			turned = turned || (p.Flight == "BA200" && p.Diverted)
		}
	}
	if !turned {
		t.Error("the globe did not turn BA200 to XAA")
	}
	// The globe knows what the network carried: the message is at the
	// distribution system that watches.
	watched := false
	if msgs, err := s.GDSStore.ListMessages(ctx, store.MessageFilter{Limit: 10000}); err == nil {
		for _, m := range msgs {
			watched = watched || strings.HasPrefix(m.Kind, "DIV/")
		}
	}
	if !watched {
		t.Error("no diversion message reached the watcher")
	}
	// The airport is closed with no end: the passengers are taken as
	// flown on at the end of the day.
	if d := diversions(); len(d) != 2 || d[0].Flight != "BA0200" || d[0].At != "XAA" || d[0].KM != 393 || d[0].How != flownOn || d[0].Landed != "1224" || d[0].There != "0000" || d[0].Late != 750 {
		t.Errorf("the operations centre lists %+v\nwant BA0200 at XAA at 1224, and its passengers at XHB at the end of the day, 750 minutes late", d)
	}

	// XHB opens at 1142. BA0210 holds since 1140.
	fly(695, 702)
	globe("reopen", "XHB", "192.0.2.2")
	if s.closedAt("XHB") {
		t.Fatal("XHB is closed after the opening")
	}
	if a := s.fate.Of(g); a.Divert != "" || a.DivertWhy != "" || a.AirHold != 2 || a.ArrDelay != 2 {
		t.Errorf("BA0210 after the opening: %+v\nwant a hold of 2 minutes and a landing at XHB", a)
	}
	if a := s.fate.Of(f); a.Divert != "XAA" || a.AirHold != 54 {
		t.Errorf("BA0200 after the opening: %+v\nwant it at XAA: it left its hold at 1135", a)
	}
	// The desk tells the carrier of BA0210 again when a later closure
	// sends it away: it has told of BA0200, and not of BA0210.
	_, f0 := s.nightTold.Load(dayplan.Key(f))
	_, g0 := s.nightTold.Load(dayplan.Key(g))
	if !f0 || g0 {
		t.Errorf("the desk has told of BA0200 (%v) and of BA0210 (%v), want true and false", f0, g0)
	}
	// With XHB open the passengers of BA0200 are flown on when their
	// aircraft has turned.
	if d := diversions(); len(d) != 1 || d[0].Flight != "BA0200" || d[0].There != "1354" || d[0].Late != 144 {
		t.Errorf("the operations centre lists %+v\nwant BA0200 with its passengers at XHB at 1354, 144 minutes late", d)
	}
	fly(702, 703)
	if sky.air[dayplan.Key(g)] != nil || sky.air[dayplan.Key(f)] == nil {
		t.Error("at 1143 BA0210 is on the ground and BA0200 is in the air")
	}
	// XHB is closed again, and BA0200 is on its way to XAA.
	globe("close", "XHB", "192.0.2.3")
	if a := s.fate.Of(f); a.Divert != "XAA" || a.AirHold != 54 || a.DivertAt != 695 {
		t.Errorf("BA0200 after the second closure: %+v\nwant it at XAA as before", a)
	}
	// A world that starts again at 1143 has BA0200 in the air, and its
	// message is sent.
	if x := s.aloftAt(day, 703).air[dayplan.Key(f)]; x == nil || !x.said {
		t.Errorf("a world that starts at 1143 has BA0200 as %+v, want it in the air with its message sent", x)
	}
	if x := s.aloftAt(day, 694).air[dayplan.Key(f)]; x == nil || x.said {
		t.Errorf("a world that starts at 1134 has BA0200 as %+v, want it in the air with no message sent", x)
	}
	fly(703, 744)
	if sky.air[dayplan.Key(f)] != nil {
		t.Fatal("BA0200 is in the air at 1224")
	}
	if n, _ := sent(); n != 1 {
		t.Errorf("BA sent %d diversion messages in all, want 1", n)
	}
	carried, ok := ba.Carried(f, day)
	if !ok || carried == 0 || carried > 4 {
		t.Fatalf("the door of BA0200 counted %d passengers (%v), want those of the 4 who came", carried, ok)
	}
	for _, w := range append(told,
		"BA210 XAA-XHB lands at XHB after all, after a hold of 2 minutes in the air: the airport is open again",
		fmt.Sprintf("BA200 XAA-XHB lands at XAA at 1224. Its %d passengers are flown the 393 km to XHB when it opens and are there at 0000, 750 minutes late. They are at XAA, until XHB opens. The way on costs $%d.00, and the law owes them $0.00", carried, 300*carried)) {
		if n := count(w); n != 1 {
			t.Errorf("the carrier's tape has %d lines %q, want 1. The tape:\n  %s", n, w, strings.Join(tape(), "\n  "))
		}
	}
	if d := diversions(); len(d) != 1 || d[0].Flight != "BA0200" || d[0].There != "0000" || d[0].Passengers != carried || d[0].Cost != int64(carried)*30000 {
		t.Errorf("the operations centre lists %+v\nwant BA0200 with its %d passengers at XHB at the end of the day", d, carried)
	}

	// XHB is closed at midnight. The plan of the new day has it closed
	// from its first minute, and it is the alternate of no flight. BA0098
	// lands at XBB at 0940, and its alternate on the day of the closure
	// is XHB, 433 km from XBB, which was open then. On the new day it is
	// XAA, 500 km from XBB.
	if alt, km := s.fate.Alternate(s.Manifest, by["BA0098"]); alt != "XHB" || km != 433 {
		t.Errorf("the alternate of BA0098 is %s at %d km, want XHB at 433", alt, km)
	}
	s.newDay()
	if got, want := s.fate.Shuts(), []dayplan.Shut{{Airport: "XHB", Start: 0, End: dayplan.NoEnd, Why: dayplan.ShutClosed}}; !reflect.DeepEqual(got, want) {
		t.Errorf("the plan of the new day has the closures %v, want %v", got, want)
	}
	if alt, km := s.fate.Alternate(s.Manifest, by["BA0098"]); alt != "XAA" || km != 500 {
		t.Errorf("on the new day the alternate of BA0098 is %s at %d km, want XAA at 500", alt, km)
	}
}

// The line of the tape for a flight that lands at its own airport after
// all. On a live world of 27 December 2026 a flight that had not come to
// its airport when it opened had "after a hold of 0 minutes in the air".
func TestTheTapeOfAFlightThatLandsAfterAll(t *testing.T) {
	if got, want := landsAfterAllText("LH176 CDG-MUC", "MUC", 4), "LH176 CDG-MUC lands at MUC after all, after a hold of 4 minutes in the air: the airport is open again"; got != want {
		t.Errorf("a flight that held 4 minutes: %q, want %q", got, want)
	}
	if got, want := landsAfterAllText("LH222 NCE-MUC", "MUC", 0), "LH222 NCE-MUC lands at MUC after all: the airport is open again"; got != want {
		t.Errorf("a flight that had not come to its airport: %q, want %q", got, want)
	}
}
