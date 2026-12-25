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

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/rm"
)

// The frequent flyer programme, from the lever to the books. Every
// request goes through the world's own server, as a page's or a model's
// does.
//
// One carrier's day is filled after 2 days of burn-in, in a world with
// programmes. The desk has the award seats that are open, 8 in 100 by
// default, and what the programme did when the day was sold: members by
// tier, miles earned and what they are in the accounts, seats booked
// with awards and what their miles are in the accounts. The carrier's
// book has the same members and the same awards: a member's record has
// the number and a request FQTV, and an award's record has no fare and a
// request FQTR. The scorecard has the same figures, with the miles
// earned as a cost of the legs that have flown and the miles spent in
// the revenue.
//
// A seat sets the award seats with the lever, closes them, and puts the
// default back. A plan carries them, a trial tries them, and a world
// that starts again has them.
func TestTheProgrammeFromTheLeverToTheBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world and fills 3 days")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	state := filepath.Join(t.TempDir(), "state.json")
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, BurnIn: 2, Loyalty: true, StateFile: state, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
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
		if c, body := call("GET", "/carrier/"+code+"/rm?limit=1", nil, &d); c != 200 {
			t.Fatalf("the desk: %d %s", c, body)
		}
		if d.Loyalty == nil {
			t.Fatal("the desk has no programme in a world with programmes")
		}
		return d
	}

	// The desk: the default award seats, and the day's figures.
	d := desk()
	l := d.Loyalty
	if l.AwardSeats != loyalty.AwardSeats || !l.AwardSeatsDefault || l.Words == "" {
		t.Fatalf("the desk's award seats: %d, default %v", l.AwardSeats, l.AwardSeatsDefault)
	}
	today := l.Today
	members := 0
	for tier, n := range today.Members {
		members += n
		if tier != "member" && tier != "silver" && tier != "gold" && tier != "platinum" {
			t.Errorf("the members have the tier %q", tier)
		}
	}
	if members == 0 || today.Members["member"] <= today.Members["silver"] || today.Earned <= 0 || today.Awards <= 0 || today.Spent <= 0 {
		t.Fatalf("the programme's day: %+v", today)
	}
	if today.Deferred < loyalty.Deferred(today.Earned)-int64(members) || today.Deferred > loyalty.Deferred(today.Earned)+int64(members) {
		t.Errorf("%d miles earned are %d cents in the accounts; want about %d", today.Earned, today.Deferred, loyalty.Deferred(today.Earned))
	}
	if today.AwardRevenue < loyalty.Deferred(today.Spent)-int64(today.Awards) || today.AwardRevenue > loyalty.Deferred(today.Spent)+int64(today.Awards) {
		t.Errorf("%d miles spent are %d cents in the accounts; want about %d", today.Spent, today.AwardRevenue, loyalty.Deferred(today.Spent))
	}
	if d.Window == nil || d.Window.Loyalty == nil || d.Window.Loyalty.Earned != today.Earned || d.Window.Loyalty.Awards != today.Awards {
		t.Errorf("the day's booking windows have the programme as %+v", d.Window.Loyalty)
	}
	// The members are 25 in 100 of the travellers on leisure and 65 in
	// 100 of those on business, and 30 in 100 of them want an award.
	if share := float64(members) / float64(d.Window.Booked); share < 0.15 || share > 0.55 {
		t.Errorf("%d members hold seats, of %d bookings: %.2f", members, d.Window.Booked, share)
	}

	// The book: each member's record has the number and a request, and
	// each award has no fare.
	recs, err := s.Tenants[code].Store.ListPNRs(ctx, 1<<22)
	if err != nil {
		t.Fatal(err)
	}
	inBook, awards, awardSeats := 0, 0, 0
	byTier := map[string]int{}
	for _, r := range recs {
		var request *pnr.SSR
		for i := range r.SSRs {
			if pnr.IsFrequentFlyerSSR(r.SSRs[i].Code) {
				request = &r.SSRs[i]
			}
		}
		numbers := 0
		for _, p := range r.Passengers {
			numbers += len(p.FrequentFlyer)
		}
		if request == nil {
			if numbers != 0 {
				t.Fatalf("%s has %d numbers and no request: with a programme a member alone has a number", r.RecordLocator, numbers)
			}
			continue
		}
		ff, ok := pnr.ParseFrequentFlyer(request.Text)
		if !ok || ff.Carrier != code || numbers != 1 || request.PaxRef == 0 {
			t.Fatalf("%s: the request %+v, and %d numbers on its passengers", r.RecordLocator, request, numbers)
		}
		inBook++
		byTier[loyalty.TierOf(ff.Carrier+ff.Number).String()]++
		if request.Code == pnr.SSRRedemption {
			awards++
			awardSeats += r.Segments[0].Seats
			if r.Pricing == nil || r.Pricing.Base != 0 || !strings.HasSuffix(r.Segments[0].FareBasis, "AWD") || len(r.Segments) != 1 {
				t.Errorf("the award %s is priced %+v on %s", r.RecordLocator, r.Pricing, r.Segments[0].FareBasis)
			}
		}
	}
	if inBook != members || awardSeats != today.Awards || awards == 0 {
		t.Errorf("the book has %d members and %d seats of %d awards; the desk has %d and %d", inBook, awardSeats, awards, members, today.Awards)
	}
	for tier, n := range today.Members {
		if byTier[tier] != n {
			t.Errorf("the book has %d %s members and the desk %d", byTier[tier], tier, n)
		}
	}

	// The scorecard at the end of the day: the same figures, the miles
	// earned as a cost, and the miles spent in the revenue.
	sc := (seatWorld{s}).scoreAt(code, dayEnd)
	if sc.Sales.Loyalty == nil || sc.Sales.Loyalty.Earned != today.Earned || sc.Sales.Loyalty.Awards != today.Awards || sc.Sales.Loyalty.AwardRevenue != today.AwardRevenue {
		t.Fatalf("the scorecard's programme is %+v; the desk has %+v", sc.Sales.Loyalty, today)
	}
	if got := sc.Costs[costMiles]; got != today.Deferred {
		t.Errorf("the scorecard charges %d cents for the miles earned at the end of the day; want %d", got, today.Deferred)
	}
	if early := (seatWorld{s}).scoreAt(code, 1); early.Costs[costMiles] >= today.Deferred {
		t.Errorf("at 00:01 the scorecard charges %d cents for the miles earned, as much as at the end of the day", early.Costs[costMiles])
	}
	var st struct {
		Score airline.Scorecard `json:"score"`
	}
	if c, body := call("GET", "/carrier/"+code+"/state", nil, &st); c != 200 || st.Score.Sales.Loyalty == nil || st.Score.Sales.Loyalty.Earned != today.Earned {
		t.Fatalf("the state: %d %s", c, body)
	}
	// The ledger has what the awards' miles are in the accounts, as
	// revenue of their legs.
	if got := s.Ledger.AccountOf(code).Awards; got != today.AwardRevenue {
		t.Errorf("the ledger has %d cents of awards; want %d", got, today.AwardRevenue)
	}

	// The lever refuses what is no share, and says why.
	for want, a := range map[string]map[string]any{
		"needs count":  {"kind": "awards"},
		"from 0 to 30": {"kind": "awards", "count": 31},
		"takes count":  {"kind": "awards", "status": "open", "count": 5},
	} {
		if c, text := act(a); c == 200 || !strings.Contains(text, want) {
			t.Errorf("%v: %d %q, want a refusal with %q", a, c, text, want)
		}
	}
	if got := desk().Loyalty.AwardSeats; got != loyalty.AwardSeats {
		t.Fatalf("a refused lever set the award seats to %d", got)
	}
	// The lever sets 20, closes, and puts the default back.
	if c, text := act(map[string]any{"kind": "awards", "count": 20}); c != 200 || !strings.Contains(text, "20 in 100 seats of each main cabin are now open to awards") {
		t.Fatalf("the awards lever: %d %q", c, text)
	}
	if l := desk().Loyalty; l.AwardSeats != 20 || l.AwardSeatsDefault || s.awardsFor()(code) != 20 {
		t.Errorf("after the lever the desk has %d award seats, default %v, and the fill %d", l.AwardSeats, l.AwardSeatsDefault, s.awardsFor()(code))
	}
	// A world that starts again from the state has the 20.
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	again := &Sim{log: s.log, Flights: s.Flights, rm: rm.New(), state: &stateKeeper{path: state}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{}, loyal: true}
	again.initRevDesk()
	again.restoreState(ctx)
	if got := again.awardsFor()(code); got != 20 {
		t.Errorf("after a restart the carrier opens %d in 100 seats to awards, want 20", got)
	}
	if c, text := act(map[string]any{"kind": "awards", "status": "closed"}); c != 200 || !strings.Contains(text, "0 in 100 seats") {
		t.Fatalf("closing the award seats: %d %q", c, text)
	}
	if l := desk().Loyalty; l.AwardSeats != 0 || l.AwardSeatsDefault {
		t.Errorf("after closing the desk has %d award seats, default %v", l.AwardSeats, l.AwardSeatsDefault)
	}
	if c, text := act(map[string]any{"kind": "awards", "status": "clear"}); c != 200 || !strings.Contains(text, "8 in 100 seats") {
		t.Fatalf("the default again: %d %q", c, text)
	}
	if l := desk().Loyalty; l.AwardSeats != loyalty.AwardSeats || !l.AwardSeatsDefault {
		t.Errorf("after the clear the desk has %d award seats, default %v", l.AwardSeats, l.AwardSeatsDefault)
	}

	// A trial of a plan with no award seat against the plan in force: the
	// arm with none books no award, and its members buy more fares.
	var trial RevTrial
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"awards": 0}, "days": 1}, &trial); c != 200 {
		t.Fatalf("the trial of no award seat: %d %s", c, body)
	}
	if trial.InForce.Loyalty == nil || trial.Trial.Loyalty == nil || trial.InForce.Loyalty.Awards <= 0 || trial.Trial.Loyalty.Awards != 0 || trial.Trial.Loyalty.Refused <= trial.InForce.Loyalty.Refused {
		t.Errorf("the trial: in force %+v, tried %+v", trial.InForce.Loyalty, trial.Trial.Loyalty)
	}
	if trial.Trial.Fares <= trial.InForce.Fares || trial.Trial.Loyalty.Earned <= trial.InForce.Loyalty.Earned {
		t.Errorf("with no award seat the fares are %d a day against %d, and the miles earned %d against %d", trial.Trial.Fares, trial.InForce.Fares, trial.Trial.Loyalty.Earned, trial.InForce.Loyalty.Earned)
	}
	if got := desk().Loyalty.AwardSeats; got != loyalty.AwardSeats {
		t.Errorf("a trial changed the award seats to %d", got)
	}
	// A plan carries the award seats, and refuses a share that is none.
	if c, text := act(map[string]any{"kind": "plan", "plan": map[string]any{"awards": 12}}); c != 200 || !strings.Contains(text, "12 in 100 seats of each main cabin open to awards") {
		t.Fatalf("the plan lever with award seats: %d %q", c, text)
	}
	if got := desk().Loyalty.AwardSeats; got != 12 {
		t.Errorf("after the plan the desk has %d award seats", got)
	}
	if c, text := act(map[string]any{"kind": "plan", "plan": map[string]any{"awards": 40}}); c == 200 || !strings.Contains(text, "from 0 to 30") {
		t.Errorf("a plan with 40 award seats in 100: %d %q", c, text)
	}
	if c, text := act(map[string]any{"kind": "plan", "status": "clear"}); c != 200 {
		t.Fatalf("clearing the plan: %d %q", c, text)
	}
	if got := desk().Loyalty.AwardSeats; got != loyalty.AwardSeats {
		t.Errorf("after the plan is cleared the desk has %d award seats", got)
	}
	// The upgrades of the day are on the desk and on the scorecard, and
	// are forgotten when a new day is sold.
	s.rev.mu.Lock()
	s.rev.window = map[string]fill.Result{}
	s.rev.mu.Unlock()
	if l := s.revLoyalty(code); !l.Today.Empty() {
		t.Errorf("with no window the programme did %+v", l.Today)
	}
}

// The programme at the airport. A carrier's day is filled in a world with
// programmes, and its first 60 flights go through the airport from the
// name list to the door. When check-in closes, the members with standing
// are moved into the free seats in front. Each passenger who was moved is
// a member of the carrier's programme with standing, holds a seat in a
// cabin in front, and was booked in the main cabin. The carrier's count
// of the day's upgrades is the passengers who were moved, and the desk
// and the scorecard have it. The airport ranks those who wait by the
// carrier's rule.
func TestTheProgrammeAtTheAirport(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world, fills a day and flies 60 flights")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, Loyalty: true, IROPSInterval: time.Hour, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	s.clock.Sync(time.Now(), 5*60, 0)
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	tn, day := s.Tenants[code], s.BookingDate
	if tn.DCS.Priority == nil {
		t.Fatal("the airport has no rule for the order of those who wait")
	}
	moved, members := 0, 0
	for n, f := range s.Flights[code] {
		if n >= 60 {
			break
		}
		flies(s, f)
		key := dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
		if err := tn.SendPNL(ctx, f, day); err != nil {
			t.Fatalf("%s: the name list: %v", key, err)
		}
		for until := time.Now().Add(time.Minute); ; time.Sleep(2 * time.Millisecond) {
			if fl, err := tn.DCS.Flight(key); err == nil && fl.Complete {
				break
			}
			if time.Now().After(until) {
				t.Fatalf("%s: the airport did not have the name list after 1 minute", key)
			}
		}
		for _, minutes := range []int{150, 120, 90, 60, 46} {
			tn.CheckIn(ctx, f, day, minutes) //nolint:errcheck
		}
		tn.CloseCheckIn(ctx, f, day) //nolint:errcheck
		fl, err := tn.DCS.Flight(key)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range fl.Passengers {
			ff, ok := p.FrequentFlyer()
			if ok && ff.Carrier == code {
				members++
			}
			if p.UpgradedFrom == "" {
				continue
			}
			moved++
			tier := loyalty.TierOf(ff.Carrier + ff.Number)
			if !ok || ff.Carrier != code || tier < loyalty.Silver || p.UpgradedFrom != "Y" || p.Compartment == "Y" || p.Seat == "" {
				t.Errorf("%s: %s/%s was moved from %q to %s seat %s with the number %+v (%s)", key, p.Surname, p.Given, p.UpgradedFrom, p.Compartment, p.Seat, ff, tier)
			}
		}
	}
	if members == 0 {
		t.Fatal("no passenger of 60 flights has a number of the carrier's programme at the airport")
	}
	if moved == 0 {
		t.Fatal("no member was moved into a higher cabin on 60 flights")
	}
	counted := 0
	for tier, n := range tn.Upgrades() {
		counted += n
		if tier == "member" {
			t.Errorf("%d members with no standing were moved", n)
		}
	}
	if counted != moved {
		t.Errorf("the carrier counts %d upgrades, and %d passengers were moved", counted, moved)
	}
	if got := s.revLoyalty(code).Today.Upgrades; got != moved {
		t.Errorf("the desk has %d upgrades, want %d", got, moved)
	}
	if sc := (seatWorld{s}).scoreAt(code, dayEnd); sc.Sales.Loyalty == nil || sc.Sales.Loyalty.Upgrades != moved {
		t.Errorf("the scorecard has the programme %+v, want %d upgrades", sc.Sales.Loyalty, moved)
	}
	// A new day's fill forgets the upgrades of the day before.
	s.fillDay(ctx)
	if got := s.revLoyalty(code).Today.Upgrades; got != 0 {
		t.Errorf("after a new day was sold the desk has %d upgrades", got)
	}
}

// A world with no programmes has none on its desk and none on its
// scorecard, its fill runs none, and the lever says so.
func TestAWorldWithNoProgramme(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	s, err := Boot(ctx, oneCarrier(t), Options{GDSCount: 1, Fill: 0.8, Day: oversoldDay, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	if s.awardsFor() != nil || s.revLoyalty(code) != nil || s.fillOptions(1).Awards != nil {
		t.Error("a world with no programmes has one")
	}
	sc := (seatWorld{s}).scoreAt(code, 600)
	if _, has := sc.Costs[costMiles]; has || sc.Sales.Loyalty != nil {
		t.Errorf("the scorecard has the programme %+v and the cost %d", sc.Sales.Loyalty, sc.Costs[costMiles])
	}
	if _, err := (seatWorld{s}).Act(ctx, code, airline.Action{Kind: "awards", Count: 10}); err == nil || !strings.Contains(err.Error(), "no frequent flyer programme") {
		t.Errorf("the awards lever in a world with no programmes: %v", err)
	}
}
