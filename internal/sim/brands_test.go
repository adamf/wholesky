package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
)

// A passenger of a cancelled flight keeps the brand on the flight that
// the carrier moves the passenger to. BA0100 has 2 bookings in the
// carrier's own book, of 1 passenger each: one in Flex and one in Basic.
// The flight is cancelled, and the carrier moves the 2 to its own later
// flight. Each record then holds 1 flight that is not BA0100, in the
// brand that was sold. Until 24 December 2026 a record had no brand.
func TestAPassengerWhoIsMovedKeepsTheBrand(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day := s.Tenants["BA"], s.BookingDate
	dead := by["BA0100"]
	recs := []*pnr.PNR{preDay(1, "FLEXIBLE", 1, day, "direct", dead), preDay(2, "BARE", 1, day, "direct", dead)}
	recs[0].Segments[0].Brand, recs[1].Segments[0].Brand = "FLEX", "BASIC"
	if err := ba.Store.LoadPNRs(ctx, recs, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := (seatWorld{s}).Act(ctx, "BA", airline.Action{Kind: "cancel", Flight: "BA0100", Board: "XAA", Reason: "aircraft unserviceable"}); err != nil {
		t.Fatal(err)
	}
	if r := passOver(t, ba, dead, 1); r.Moved != 2 || r.Left != 0 {
		t.Fatalf("the pass moved %d passengers and left %d; want 2 and 0", r.Moved, r.Left)
	}
	for i, want := range []string{"FLEX", "BASIC"} {
		rec, err := ba.Store.GetPNR(ctx, recs[i].RecordLocator)
		if err != nil {
			t.Fatal(err)
		}
		var live []pnr.Segment
		for _, sg := range rec.Segments {
			if sg.Status != "XX" {
				live = append(live, sg)
			}
		}
		if len(live) != 1 || live[0].FlightNum == dead.Number || live[0].Carrier != "BA" || live[0].Brand != want {
			t.Errorf("the booking in %s holds %s, and its segments are in the brands %v; want 1 other flight of BA in %s", want, holds(t, ba, rec.RecordLocator), brandsOf(live), want)
		}
	}
}

// brandsOf is the brand of each segment.
func brandsOf(segs []pnr.Segment) []string {
	var out []string
	for _, sg := range segs {
		out = append(out, sg.Brand)
	}
	return out
}

// The ladder of brands, from the lever to the books. Every request goes
// through the world's own server, as a page's or a model's does.
//
// One carrier's day is filled after 2 days of burn-in. The carrier files
// its fares by the default ladder of its kind: Basic, Main and Flex in
// the main cabin. The desk lists the ladder with what the day's booking
// windows sold of each brand, and the carrier's book of record has the
// same seats in each brand. The scorecard has the day's bookings by
// brand. A seat moves 1 step with the brand lever, sets a whole ladder
// with the plan lever, and tries a step and a ladder before it sets
// them.
func TestTheBrandLadderFromTheLeverToTheBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and fills 3 days")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	state := filepath.Join(t.TempDir(), "state.json")
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 2, StateFile: state, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// The clock is at 00:00 before the world sells anything: see
	// TestTheRevenueDeskFromTheLeversToTheNextWindow.
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	s.burnIn(ctx)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	if brand.Default(code).Empty() {
		t.Fatalf("%s is of a kind with no default ladder: the test needs a network or a low-cost carrier", code)
	}
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	_, token, err := s.Airline.Take(code, "an analyst")
	if err != nil {
		t.Fatal(err)
	}
	call := func(method, path string, body any, into any) (int, string) {
		t.Helper()
		var rd io.Reader
		if body != nil {
			b, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			rd = bytes.NewReader(b)
		}
		req := httptest.NewRequest(method, path, rd)
		req.Header.Set("X-Seat-Token", token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code == 200 && into != nil {
			if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
				t.Fatalf("%s %s: %v in %s", method, path, err, rec.Body.String())
			}
		}
		return rec.Code, rec.Body.String()
	}
	said := func(body string) string {
		var e struct {
			Error  string `json:"error"`
			Result string `json:"result"`
		}
		json.Unmarshal([]byte(body), &e) //nolint:errcheck
		return e.Error + e.Result
	}
	act := func(a map[string]any) (int, string) {
		c, body := call("POST", "/carrier/"+code+"/act", a, nil)
		return c, said(body)
	}
	desk := func() RevDesk {
		t.Helper()
		var d RevDesk
		if c, body := call("GET", "/carrier/"+code+"/rm?limit=5", nil, &d); c != 200 {
			t.Fatalf("the desk: %d %s", c, body)
		}
		return d
	}

	// The desk has the default ladder, with what the windows sold.
	d := desk()
	if len(d.Brands) != 3 || !d.BrandsDefault || d.BrandsWords != brand.Default(code).String() {
		t.Fatalf("the desk's ladder: %+v, default %v, %q", d.Brands, d.BrandsDefault, d.BrandsWords)
	}
	if d.Window == nil || len(d.Window.Brands) == 0 {
		t.Fatalf("the day's booking windows have no brands: %+v", d.Window)
	}
	// The carrier's book of record has the same seats in each brand as
	// the desk has: each segment of each record has its brand.
	inBook := map[string]int{}
	recs, err := s.Tenants[code].Store.ListPNRs(ctx, 1<<22)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range recs {
		for _, sg := range r.Segments {
			if sg.Brand != "" && sg.Type == pnr.SegmentAir {
				inBook[sg.Brand] += sg.Seats
			}
		}
	}
	all, share := 0, 0.0
	for i, b := range d.Brands {
		want := []string{"BASIC", "MAIN", "FLEX"}[i]
		if b.Code != want || b.Cabin != "Y" || b.Booked != d.Window.Brands[b.Code].Seats || b.Fares != d.Window.Brands[b.Code].Fares || b.Booked == 0 || b.Gives == "" {
			t.Errorf("row %d of the ladder is %+v; the window has %+v", i, b, d.Window.Brands[b.Code])
		}
		if inBook[b.Code] != b.Booked {
			t.Errorf("the desk has %d seats in %s and the carrier's book %d", b.Booked, b.Code, inBook[b.Code])
		}
		all += b.Booked
		share += b.Share
	}
	if all > d.Window.Booked || all < d.Window.Booked*8/10 || share < 0.999 || share > 1.001 {
		t.Errorf("%d seats are in a brand of %d booked, and the shares add up to %.3f", all, d.Window.Booked, share)
	}
	basic, main, flex := d.Brands[0], d.Brands[1], d.Brands[2]
	if !(basic.Fares/int64(basic.Booked) < main.Fares/int64(main.Booked) && main.Fares/int64(main.Booked) < flex.Fares/int64(flex.Booked)) {
		t.Errorf("a seat pays %d in Basic, %d in Main and %d in Flex", basic.Fares/int64(basic.Booked), main.Fares/int64(main.Booked), flex.Fares/int64(flex.Booked))
	}
	if main.Booked <= basic.Booked || main.Booked <= flex.Booked {
		t.Errorf("Main has %d seats, Basic %d and Flex %d", main.Booked, basic.Booked, flex.Booked)
	}

	// The scorecard has the day's bookings by brand, from the ledger. A
	// ledger counts each priced passenger, so an infant on a lap is in it
	// and is in no seat: the book has each such infant with its party.
	priced := map[string]int{}
	for _, r := range recs {
		infants := 0
		for _, p := range r.Passengers {
			if p.Type == pnr.PaxInfant {
				infants++
			}
		}
		for _, sg := range r.Segments {
			if sg.Brand != "" && sg.Type == pnr.SegmentAir {
				priced[sg.Brand] += sg.Seats + infants
			}
		}
	}
	var st struct {
		Score airline.Scorecard `json:"score"`
	}
	if c, body := call("GET", "/carrier/"+code+"/state", nil, &st); c != 200 {
		t.Fatalf("the state: %d %s", c, body)
	}
	for _, b := range d.Brands {
		got := st.Score.Sales.Brands[b.Code]
		if got.Passengers != priced[b.Code] || got.Passengers < b.Booked || got.Fares <= 0 {
			t.Errorf("the scorecard has %d passengers and %d cents in %s; the desk has %d seats, and the book has %d passengers with the infants on laps", got.Passengers, got.Fares, b.Code, b.Booked, priced[b.Code])
		}
	}

	// A market's fares, before and after a step is moved.
	f := s.Flights[code][0]
	fareOf := func(class, code2 string) int64 {
		for _, x := range s.tariff.Fares(code, f.From, f.To) {
			if x.Class == class && x.Brand == code2 && len(x.Rule.Sale.Accounts) == 0 {
				return x.OneWay.Amount
			}
		}
		return -1
	}
	low, k := tariff.LowestFare(s.tariff, code, f.From, f.To), fareOf("K", "MAIN")
	if low <= 0 || k <= 0 {
		t.Fatalf("the lowest regular fare of %s-%s is %d and class K is %d", f.From, f.To, low, k)
	}
	dollars := func(share float64) int64 { return int64(share*float64(low)/100+0.5) * 100 }

	// The lever refuses what is no step of the ladder, and says why.
	for want, a := range map[string]map[string]any{
		"needs unit":                {"kind": "brand", "step": 1.0},
		"and step":                  {"kind": "brand", "unit": "FLEX"},
		"has no brand PLUS":         {"kind": "brand", "unit": "PLUS", "step": 1.0},
		"cabin C has no brands":     {"kind": "brand", "unit": "FLEX", "step": 1.0, "class": "C"},
		"no brand of step 0":        {"kind": "brand", "unit": "MAIN", "step": 0.3},
		"is from -0.5 to 4.0":       {"kind": "brand", "unit": "FLEX", "step": 4.5},
		"no 2 have 1 step":          {"kind": "brand", "unit": "FLEX", "step": 0.0},
		"the default ladder of its": {"kind": "brand", "status": "clear"},
	} {
		if c, text := act(a); c == 200 || !strings.Contains(text, want) {
			t.Errorf("%v: %d %q, want a refusal with %q", a, c, text, want)
		}
	}
	if got := s.ladderFor(code).String(); got != brand.Default(code).String() {
		t.Fatalf("a refused lever changed the ladder to %s", got)
	}

	// A trial of a step changes nothing, and says what each arm sold by
	// brand. A deeper Basic sells more seats in Basic.
	var trial RevTrial
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"brand": "BASIC", "step": -0.4, "days": 1}, &trial); c != 200 {
		t.Fatalf("the trial of a step: %d %s", c, body)
	}
	if trial.What != "the ladder of brands" || !strings.Contains(trial.Tried, "BASIC at -0.40") || trial.Now != brand.Default(code).String() {
		t.Errorf("the trial tried %q against %q: %q", trial.Tried, trial.Now, trial.What)
	}
	if was, now := trial.InForce.Brands["BASIC"].Seats, trial.Trial.Brands["BASIC"].Seats; was <= 0 || now <= was {
		t.Errorf("Basic sold %d seats a day at its step and %d at -0.40", was, now)
	}
	if got := s.ladderFor(code).String(); got != brand.Default(code).String() {
		t.Errorf("a trial changed the ladder to %s", got)
	}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"brand": "BASIC", "step": -0.4, "from": f.From, "to": f.To}, nil); c == 200 || !strings.Contains(said(body), "every flight") {
		t.Errorf("a trial of a step with a scope: %d %s", c, body)
	}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"brand": "PLUS", "step": 1.0}, nil); c == 200 || !strings.Contains(said(body), "has no brand PLUS") {
		t.Errorf("a trial of a brand that the ladder does not have: %d %s", c, body)
	}
	// A trial of a step needs the brand and the step.
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"brand": "BASIC"}, nil); c == 200 || !strings.Contains(said(body), "and step") {
		t.Errorf("a trial of a brand with no step: %d %s", c, body)
	}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"step": -0.3}, nil); c == 200 || !strings.Contains(said(body), "needs unit") {
		t.Errorf("a trial of a step with no brand: %d %s", c, body)
	}
	// A whole plan with no brands, tried against the plan in force.
	var none RevTrial
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"brands": map[string]any{}}, "days": 1}, &none); c != 200 {
		t.Fatalf("the trial of no brands: %d %s", c, body)
	}
	if len(none.Trial.Brands) != 0 || none.InForce.Brands["MAIN"].Seats == 0 || !strings.Contains(none.Tried, "no brands") {
		t.Errorf("with no brands the trial sold %+v, and the plan in force %+v: %q", none.Trial.Brands, none.InForce.Brands, none.Tried)
	}
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"brands": map[string]any{"Y": []any{map[string]any{"code": "SAVER", "step": -0.2}}}}}, nil); c == 200 || !strings.Contains(said(body), "brands: cabin Y has no brand of step 0") {
		t.Errorf("a plan with a ladder that does not check: %d %s", c, body)
	}

	// The lever moves Flex to 1.2 of the lowest regular fare. The answer
	// says what the ladder is now, the tariff files the fare, the desk has
	// the ladder as the seat's, and the plan is the seat's to keep.
	c, text := act(map[string]any{"kind": "brand", "unit": "flex", "step": 1.2})
	if c != 200 || !strings.Contains(text, "FLEX at +1.20 of the lowest regular fare") || !strings.Contains(text, "MAIN at the fare as filed") {
		t.Fatalf("the brand lever: %d %q", c, text)
	}
	if got := fareOf("K", "FLEX"); got != k+dollars(1.2) {
		t.Errorf("class K in Flex is %d after the lever, want %d", got, k+dollars(1.2))
	}
	if got := fareOf("K", "MAIN"); got != k {
		t.Errorf("class K in Main is %d after the lever, want %d", got, k)
	}
	if d = desk(); d.BrandsDefault || d.Brands[2].Step != 1.2 || d.Plan == nil || d.Plan.Brands == nil {
		t.Errorf("the desk after the lever: default %v, %+v", d.BrandsDefault, d.Brands)
	}
	// Clear goes back to the default.
	if c, text := act(map[string]any{"kind": "brand", "status": "clear"}); c != 200 || !strings.Contains(text, "default") {
		t.Fatalf("clearing the ladder: %d %q", c, text)
	}
	if d = desk(); !d.BrandsDefault || fareOf("K", "FLEX") != k+dollars(brand.FlexStep) {
		t.Errorf("after a clear the ladder is %s and class K in Flex %d", d.BrandsWords, fareOf("K", "FLEX"))
	}

	// A whole ladder with the plan lever: a brand of the seat's own under
	// the fare as filed, on class N alone.
	plan := map[string]any{"name": "saver", "brands": map[string]any{"y": []any{
		map[string]any{"code": "saver", "step": -0.1, "classes": "n", "changes": "NONE", "no_seat": true},
		map[string]any{"code": "MAIN", "step": 0},
	}}}
	if c, text := act(map[string]any{"kind": "plan", "plan": plan}); c != 200 || !strings.Contains(text, "SAVER at -0.10") {
		t.Fatalf("the plan lever with a ladder: %d %q", c, text)
	}
	low2 := int64(0.1*float64(low)/100+0.5) * 100
	if got, n := fareOf("N", "SAVER"), fareOf("N", "MAIN"); n <= 0 || got != n-low2 || fareOf("K", "SAVER") != -1 || fareOf("K", "FLEX") != -1 {
		t.Errorf("class N is %d in Main and %d in the seat's brand; class K has the brand at %d and Flex at %d", n, got, fareOf("K", "SAVER"), fareOf("K", "FLEX"))
	}
	if d = desk(); len(d.Brands) != 2 || d.Brands[0].Code != "SAVER" || d.Brands[0].Classes != "N" || !d.Brands[0].NoSeat || d.Brands[0].Changes != brand.ChangesNone || d.BrandsDefault {
		t.Errorf("the desk after the plan: %+v", d.Brands)
	}
	// The plan is in the world's state, and a plan that is cleared gives
	// the default ladder back.
	if p := s.planOf(code); p.Brands == nil || len((*p.Brands)["Y"]) != 2 {
		t.Errorf("the plan in force has the ladder %+v", p.Brands)
	}
	// A world that starts again from the state files the carrier's fares
	// by the plan's ladder.
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	again := &Sim{log: s.log, Flights: s.Flights, rm: rm.New(), state: &stateKeeper{path: state}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{},
		tariff: tariff.FromManifest(oneCarrier(t))}
	again.initRevDesk()
	again.restoreState(ctx)
	if got := again.ladderFor(code).String(); !strings.Contains(got, "SAVER at -0.10") {
		t.Errorf("after a restart %s files by %s", code, got)
	}
	if c, text := act(map[string]any{"kind": "plan", "status": "clear"}); c != 200 {
		t.Fatalf("clearing the plan: %d %q", c, text)
	}
	if got := s.ladderFor(code).String(); got != brand.Default(code).String() {
		t.Errorf("after the plan is cleared the ladder is %s", got)
	}
}

// A world that is started with no brands files each class's fare as it
// was, and its desk has no ladder until a seat sets one.
func TestAWorldWithNoBrands(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, NoBrands: true, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	filed := 0
	for code := range s.Tenants {
		if !s.ladderFor(code).Empty() || s.pool() != 0 {
			t.Errorf("%s has the ladder %s and the pool %v", code, s.ladderFor(code), s.pool())
		}
		for _, f := range s.Flights[code][:min(len(s.Flights[code]), 1)] {
			for _, x := range s.tariff.Fares(code, f.From, f.To) {
				filed++
				if x.Brand != "" {
					t.Fatalf("%s files class %s in the brand %s", code, x.Class, x.Brand)
				}
			}
		}
	}
	if filed == 0 {
		t.Fatal("no carrier of the world filed a fare")
	}
	// A plan that sets no ladder leaves the carrier with none, and so
	// does a plan that is cleared. A trial sells each arm with none.
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	w := seatWorld{s}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "plan", Plan: airline.PlanJSON{"name": "no ladder", "all": map[string]any{"overbook": 0.5}}}); err != nil {
		t.Fatal(err)
	}
	if l := s.ladderFor(code); !l.Empty() {
		t.Errorf("a plan with no ladder gave %s the ladder %s", code, l)
	}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "plan", Status: "clear"}); err != nil {
		t.Fatal(err)
	}
	if l := s.ladderFor(code); !l.Empty() {
		t.Errorf("a plan that is cleared gave %s the ladder %s", code, l)
	}
	if l := s.ladderOf(&rm.Plan{}, code); !l.Empty() {
		t.Errorf("an arm of a trial with no ladder of its own sells %s by %s", code, l)
	}
	// The word of a ladder from another machine files the carrier's
	// fares by it on this machine.
	body, _ := json.Marshal(brand.Default("UA"))
	s.eventHandlers[evBrands](ctx, worldEvent{Kind: evBrands, Carrier: code, Body: body})
	if got := s.ladderFor(code).String(); got != brand.Default("UA").String() {
		t.Errorf("after another machine's word the ladder is %s", got)
	}
	s.eventHandlers[evBrands](ctx, worldEvent{Kind: evBrands, Carrier: code, Body: []byte("null")})
	if l := s.ladderFor(code); !l.Empty() {
		t.Errorf("after another machine's word of no ladder it is %s", l)
	}
	// A seat sets a ladder, and the carrier then files by it.
	ladder := airline.PlanJSON{"brands": map[string]any{"Y": []any{map[string]any{"code": "MAIN"}, map[string]any{"code": "PLUS", "step": 0.5}}}}
	if text, err := w.Act(ctx, code, airline.Action{Kind: "plan", Plan: ladder}); err != nil || !strings.Contains(text, "PLUS at +0.50") {
		t.Fatalf("the plan lever with a ladder: %q %v", text, err)
	}
	if got := s.ladderFor(code).String(); !strings.Contains(got, "PLUS at +0.50") {
		t.Errorf("after a plan with a ladder the carrier files by %s", got)
	}
}
