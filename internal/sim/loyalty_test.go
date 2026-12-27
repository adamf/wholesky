package sim

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/distribution"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"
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
//
// The desk has what the programme earns too. found is what the members
// remember of the award seats: after the day it is the memory from before
// the day, moved 1 part in 3 of the way to the day's share of award
// wishes that were met. The partners' cash is 85 cents for each dollar of
// the members' travel, times the memory that the day was sold with, and
// its 2 parts add up to it. The programme brought some of the members.
// The scorecard's revenue has the part of the cash that is revenue of the
// day. A trial's net has the programme's day, each arm's first day is
// sold with what the members remember now, and an arm with no award seat
// loses that memory day by day. With the award seats closed for 3 days
// the members remember 8 parts in 27 of what they did, and the programme
// brings fewer members. A world that starts again has the memory.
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
	// What each carrier's members remember before the day is sold.
	before := map[string]float64{}
	for c := range s.Tenants {
		before[c] = s.foundOf(c)
	}
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	s.clock.Sync(time.Now(), 0, s.clock.Warp())
	var code string
	for c := range s.Tenants {
		if len(s.Flights[c]) > len(s.Flights[code]) {
			code = c
		}
	}
	// A leg's figures are in whole cents, so a day's sum is within half a
	// cent for each flight of what the day's totals give.
	legs := int64(len(s.Flights[code]))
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
	// What the programme earns. The members remember the day.
	if want := loyalty.Remember(before[code], today.Wanted, today.Refused); math.Abs(l.Found-want) > 1e-9 || today.Wanted <= today.Refused || today.Refused <= 0 || before[code] == loyalty.FoundAtStart {
		t.Errorf("the members remember %.6f after a day with %d award wishes and %d refused, from %.6f; want %.6f", l.Found, today.Wanted, today.Refused, before[code], want)
	}
	cash, _, _ := loyalty.Partners(today.Travel, before[code])
	if d := today.PartnerCash - cash; d < -legs || d > legs || cash <= 0 || today.PartnerCash != today.PartnerRevenue+today.PartnerDeferred || today.PartnerRevenue < today.PartnerDeferred || today.PartnerRevenue-today.PartnerDeferred > legs {
		t.Errorf("the partners paid %d cents, %d at once and %d deferred, for travel of %d at a memory of %.4f; want about %d and its 2 halves", today.PartnerCash, today.PartnerRevenue, today.PartnerDeferred, today.Travel, before[code], cash)
	}
	if today.Pulled <= 0 || today.Pulled*4 >= members {
		t.Errorf("the programme brought %d of the %d members booked", today.Pulled, members)
	}
	if w := d.Window.Loyalty; w.PartnerCash != today.PartnerCash || w.PartnerRevenue != today.PartnerRevenue || w.PartnerDeferred != today.PartnerDeferred || w.Wanted != today.Wanted || w.Pulled != today.Pulled || w.Travel != today.Travel {
		t.Errorf("the day's booking windows have what the programme earns as %+v; the desk has %+v", w, today)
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
	if got := sc.Sales.Loyalty; got.PartnerCash != today.PartnerCash || got.PartnerRevenue != today.PartnerRevenue || got.PartnerDeferred != today.PartnerDeferred || got.Pulled != today.Pulled || got.Wanted != today.Wanted {
		t.Errorf("the scorecard has what the programme earns as %+v; the desk has %+v", got, today)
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
	again := &Sim{log: s.log, Flights: s.Flights, rm: rm.New(), state: &stateKeeper{path: state}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{}}
	again.loyal.Store(true)
	again.initRevDesk()
	again.restoreState(ctx)
	if got := again.awardsFor()(code); got != 20 {
		t.Errorf("after a restart the carrier opens %d in 100 seats to awards, want 20", got)
	}
	// It has what the members remember, and the day that they remember:
	// the day sold again moves nothing, and the next day does.
	none := fill.Plan{By: map[string]fill.Plan{code: {Loyalty: loyalty.Sales{Wanted: 10, Refused: 10}}}}
	if got := again.foundOf(code); got != l.Found {
		t.Errorf("after a restart the members remember %.6f, want %.6f", got, l.Found)
	}
	// The second world writes no state: the file is the first world's.
	again.state = nil
	if again.remember(s.today(), none); again.foundOf(code) != l.Found {
		t.Errorf("after a restart the day sold again moved the members' memory to %.6f", again.foundOf(code))
	}
	if again.remember(s.today()+1, none); math.Abs(again.foundOf(code)-l.Found*2/3) > 1e-9 {
		t.Errorf("after a restart the next day moved the members' memory to %.6f, want %.6f", again.foundOf(code), l.Found*2/3)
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
	// The trial's net has the programme's day: the fares, less each denied
	// boarding at its cost, with the revenue of the award seats and of the
	// partners' miles, less what the miles earned are in the accounts.
	net := func(w RevWindow) float64 {
		n := float64(w.Fares)
		if w.Booked > 0 {
			n -= rm.DeniedCost * float64(w.Fares) / float64(w.Booked) * float64(w.Denied)
		}
		return n + float64(w.Loyalty.AwardRevenue+w.Loyalty.PartnerRevenue-w.Loyalty.Deferred)
	}
	if got, want := trial.Net.Mean, net(trial.Trial)-net(trial.InForce); math.Abs(got-want) > 1 || trial.Net.Mean == trial.Fares.Mean {
		t.Errorf("the trial's net is %.0f cents a day and its fares %.0f; want a net of %.0f", got, trial.Fares.Mean, want)
	}
	// Each arm's first day is sold with what the members remember now.
	now := desk().Loyalty.Found
	for name, w := range map[string]RevWindow{"in force": trial.InForce, "tried": trial.Trial} {
		cash, _, _ := loyalty.Partners(w.Loyalty.Travel, now)
		if d := w.Loyalty.PartnerCash - cash; d < -legs || d > legs || cash <= 0 {
			t.Errorf("the arm %s: the partners paid %d cents for travel of %d at a memory of %.4f; want about %d", name, w.Loyalty.PartnerCash, w.Loyalty.Travel, now, cash)
		}
	}
	if !strings.Contains(trial.Note, "Each arm's members remember the award seats that they found on the arm's own days") {
		t.Errorf("the trial's note does not say what the members remember: %s", trial.Note)
	}
	// The arms' windows have the award wishes and the 2 parts of the
	// partners' cash: each wish of the arm with no award seat is refused.
	if w := trial.Trial.Loyalty; w.Wanted <= 0 || w.Wanted != w.Refused || w.PartnerDeferred <= 0 || w.PartnerCash != w.PartnerRevenue+w.PartnerDeferred {
		t.Errorf("the arm with no award seat has %d wishes and %d refused, and the partners' cash of %d as %d and %d", w.Wanted, w.Refused, w.PartnerCash, w.PartnerRevenue, w.PartnerDeferred)
	}
	if w := trial.InForce.Loyalty; w.Wanted <= w.Refused || w.PartnerCash != w.PartnerRevenue+w.PartnerDeferred {
		t.Errorf("the arm in force has %d wishes and %d refused, and the partners' cash of %d as %d and %d", w.Wanted, w.Refused, w.PartnerCash, w.PartnerRevenue, w.PartnerDeferred)
	}
	// Over 3 days the arm with no award seat is sold with a memory that
	// falls by 1 part in 3 a day: 1, 2/3 and 4/9 of what it was, which is
	// 0.70 on average. Its partners pay under 0.8 of what they pay at the
	// memory of now, and the programme brings it fewer members than it
	// brings the arm in force.
	var long RevTrial
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"awards": 0}, "days": 3}, &long); c != 200 {
		t.Fatalf("the trial of 3 days with no award seat: %d %s", c, body)
	}
	if cash, _, _ := loyalty.Partners(long.Trial.Loyalty.Travel, now); long.Trial.Loyalty.PartnerCash*10 >= cash*8 || long.Trial.Loyalty.PartnerCash*10 <= cash*6 ||
		long.Trial.Loyalty.Pulled >= long.InForce.Loyalty.Pulled || long.InForce.Loyalty.Pulled <= 0 {
		t.Errorf("over 3 days with no award seat the partners paid %d cents a day, against %d at the memory of now, and the programme brought %d members a day against %d in force",
			long.Trial.Loyalty.PartnerCash, cash, long.Trial.Loyalty.Pulled, long.InForce.Loyalty.Pulled)
	}
	// An arm that learns from 1 day first has its members remember that
	// day: the day that is measured is sold with 2 parts in 3 of the
	// memory of now, where the arm has no award seat.
	var learned RevTrial
	if c, body := call("POST", "/carrier/"+code+"/rm/whatif", map[string]any{"plan": map[string]any{"awards": 0}, "days": 1, "learn": 1}, &learned); c != 200 {
		t.Fatalf("the trial that learns for 1 day with no award seat: %d %s", c, body)
	}
	if cash, _, _ := loyalty.Partners(learned.Trial.Loyalty.Travel, now*2/3); cash <= 0 || learned.Trial.Loyalty.PartnerCash-cash < -legs || learned.Trial.Loyalty.PartnerCash-cash > legs {
		t.Errorf("after 1 day learned with no award seat the partners paid %d cents for travel of %d; want about %d, at 2 parts in 3 of the memory of %.4f",
			learned.Trial.Loyalty.PartnerCash, learned.Trial.Loyalty.Travel, cash, now)
	}
	if got := desk().Loyalty.Found; got != now {
		t.Errorf("a trial moved the members' memory from %.6f to %.6f", now, got)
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
	// The scorecard's revenue has the partners' revenue of the day, and
	// not the part of their cash that is a liability: with that revenue
	// taken out of the day's windows, the revenue is less by it and the
	// cost is the same.
	with := (seatWorld{s}).scoreAt(code, dayEnd)
	s.rev.mu.Lock()
	for k, r := range s.rev.window {
		r.Loyalty.PartnerRevenue = 0
		s.rev.window[k] = r
	}
	s.rev.mu.Unlock()
	without := (seatWorld{s}).scoreAt(code, dayEnd)
	if with.Revenue-without.Revenue != today.PartnerRevenue || with.Cost != without.Cost || today.PartnerRevenue <= 0 {
		t.Errorf("the scorecard's revenue is %d with the partners' revenue of %d and %d without; the costs are %d and %d", with.Revenue, today.PartnerRevenue, without.Revenue, with.Cost, without.Cost)
	}

	// The award seats closed, over the 3 days that follow. Each day's
	// windows are sold as the days before the first were. No award is
	// booked, each member who wanted one is refused, and after the 3 days
	// the members remember 8 parts in 27 of what they did. The third day
	// is sold with 4 parts in 9 of the first day's memory: the programme
	// brings under 7 in 10 of the members that it brought on the first.
	if c, text := act(map[string]any{"kind": "awards", "status": "closed"}); c != 200 || !strings.Contains(text, fmt.Sprintf("found on rm, now %.2f)", s.foundOf(code))) || s.foundOf(code) < 0.3 {
		t.Fatalf("closing the award seats: %d %q, and the members remember %.2f", c, text, s.foundOf(code))
	}
	sub := &world.Manifest{Flights: s.Flights[code]}
	from := s.foundOf(code)
	var brought []int
	for k := int64(1); k <= 3; k++ {
		plan, err := s.dryDay(ctx, sub, s.today()+k, s.calendarDay())
		if err != nil {
			t.Fatal(err)
		}
		did := plan.By[code].Loyalty
		if did.Awards != 0 || did.Wanted == 0 || did.Wanted != did.Refused {
			t.Errorf("day %d of closed award seats: %d award seats, %d of %d wishes refused", k, did.Awards, did.Refused, did.Wanted)
		}
		brought = append(brought, did.Pulled)
	}
	if got, want := s.foundOf(code), from*8/27; math.Abs(got-want) > 1e-9 {
		t.Errorf("after 3 days of closed award seats the members remember %.6f, want %.6f", got, want)
	}
	if brought[0] <= 0 || brought[2]*10 >= brought[0]*7 {
		t.Errorf("the programme brought %v members on the 3 days of closed award seats; want fewer than 7 in 10 of the first on the third", brought)
	}
	if got := desk().Loyalty.Found; math.Abs(got-from*8/27) > 1e-9 {
		t.Errorf("the desk has the members' memory as %.6f, want %.6f", got, from*8/27)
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

// What the members of a world's programmes remember, worked by hand. A
// world starts with 0.75 for each carrier. Day 5, with 6 award wishes in
// 10 met, takes United's members to 0.70. The same day sold again moves
// nothing, and nor does an earlier day. Day 6, with no wish met, takes
// them to 0.70 x 2 / 3 = 0.4667. Day 7, on which no member wanted an
// award, leaves that, and is a day that the members remember. Another
// carrier's members are as they were. The memory is written to the state
// file when it moves, and comes back with its day: day 7 sold again
// moves nothing in the world that starts from the file, and day 8 does. A
// world with no programme remembers nothing.
func TestTheMembersOfAWorldRemember(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	s := &Sim{log: slog.New(slog.NewTextHandler(io.Discard, nil)), state: &stateKeeper{path: path}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{}}
	s.loyal.Store(true)
	s.initRevDesk()
	day := func(wanted, refused int) fill.Plan {
		return fill.Plan{By: map[string]fill.Plan{"UA": {Loyalty: loyalty.Sales{Wanted: wanted, Refused: refused}}}}
	}
	is := func(s *Sim, code string, want float64, when string) {
		t.Helper()
		if got := s.foundOf(code); math.Abs(got-want) > 1e-9 {
			t.Errorf("%s the members of %s remember %.6f, want %.6f", when, code, got, want)
		}
	}
	is(s, "UA", 0.75, "at the start")
	if s.membersNow() != nil {
		t.Errorf("a world that has sold no day has the memories %v for its state", s.membersNow())
	}
	s.remember(5, day(10, 4))
	is(s, "UA", 0.70, "after a day with 6 wishes in 10 met")
	s.remember(5, day(10, 10))
	is(s, "UA", 0.70, "after the same day sold again")
	s.remember(4, day(10, 10))
	is(s, "UA", 0.70, "after an earlier day")
	s.remember(6, day(10, 10))
	is(s, "UA", 0.70*2/3, "after the next day with no wish met")
	s.remember(7, day(0, 0))
	is(s, "UA", 0.70*2/3, "after a day with no wish")
	s.remember(7, day(10, 0))
	is(s, "UA", 0.70*2/3, "after the day with no wish sold again")
	is(s, "DL", 0.75, "with United's days sold")
	if got := s.foundFor()("UA"); math.Abs(got-0.70*2/3) > 1e-9 {
		t.Errorf("the fill is given %.6f for United's members", got)
	}
	saved := s.membersNow()
	if len(saved) != 1 || saved["UA"].Day != 7 || math.Abs(saved["UA"].Found-0.70*2/3) > 1e-9 {
		t.Fatalf("the state has the memories %+v", saved)
	}
	// The world wrote its state when the memory moved: the stop writes
	// what waits, and nothing else was asked to be written.
	s.stopState()
	var file worldState
	if b, err := os.ReadFile(path); err != nil {
		t.Fatalf("the memory moved and the state file was not written: %v", err)
	} else if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	if got := file.Members["UA"]; got.Day != 7 || math.Abs(got.Found-0.70*2/3) > 1e-9 {
		t.Errorf("the state file has United's members as %+v", got)
	}
	again := &Sim{log: s.log, state: &stateKeeper{path: path}, Airline: airline.New(0), external: map[string]bool{}, nodeURL: map[string]string{}}
	again.loyal.Store(true)
	again.initRevDesk()
	is(again, "UA", 0.75, "before the state is read")
	again.restoreState(context.Background())
	// The second world writes no state: the file is the first world's.
	again.state = nil
	is(again, "UA", 0.70*2/3, "from the state")
	again.loadMembers(nil)
	is(again, "UA", 0.70*2/3, "from the state, after a state with no memory is read")
	again.remember(7, day(10, 10))
	is(again, "UA", 0.70*2/3, "from the state, after the day sold again")
	again.remember(8, day(10, 10))
	is(again, "UA", 0.70*4/9, "from the state, after the next day")
	plain := &Sim{}
	plain.remember(0, day(10, 10))
	if plain.foundFor() != nil || plain.membersNow() != nil {
		t.Errorf("a world with no programme has a memory for the fill or for its state: %v", plain.membersNow())
	}
}

// holdTheLobby stops the lobby's loop from building the lobby again. The
// loop reads the world each 10 seconds, on a goroutine of its own. A test
// that changes the world after its boot must not change it under such a
// read. A build that is running ends first.
func holdTheLobby(t *testing.T, s *Sim) {
	t.Helper()
	for wait := time.Now().Add(5 * time.Minute); time.Now().Before(wait); time.Sleep(10 * time.Millisecond) {
		s.lobby.mu.Lock()
		if !s.lobby.busy {
			s.lobby.busy = true
			s.lobby.mu.Unlock()
			return
		}
		s.lobby.mu.Unlock()
	}
	t.Fatal("a build of the lobby did not end in 5 minutes")
}

// A member of the live day counts the miles of the member's own carrier.
//
// In a world with no programme a traveller who belongs to a carrier's
// programme has the traveller model's 1 estimate of what flying the
// carrier is worth, no number, and no offer with a reward.
//
// In a world with programmes the member has a number in the carrier's
// programme and no such estimate. The members of each programme remember
// that 6 award wishes in 10 were met. An offer that the member's own
// carrier sells has a reward: what the miles of the fare for 1 passenger
// and 1 direction are worth to a member of that tier, on the offer's
// brand, at 0.6. So an offer in a brand that earns no miles has none. An
// offer of another carrier has none, and a traveller who is no member has
// no reward on any offer.
//
// The test then makes 2 carriers partners: the member's carrier and the
// other carrier that sells its members the most offers. An offer of the
// partner has a half of the reward. When the members remember no award
// seat, no offer has a reward.
func TestALiveMemberCountsTheMilesOfTheMembersOwnCarrier(t *testing.T) {
	s, carriers, _ := bootQuiet(t)
	shopFor := func(i int) (market.Traveller, []shopped) {
		rng := rand.New(rand.NewSource(91<<20 ^ int64(i)))
		o, d, km := s.pickMarket(rng, carriers)
		if o == "" {
			return market.Traveller{}, nil
		}
		tr, _ := s.travellerFor(rng, o, d, km)
		g := s.GDSes[0]
		var ag distribution.Agency
		if tr.Channel != market.Direct {
			ag, _ = distribution.Pick(rng, s.commerce.agencies, tr.Channel, s.econ.region[o])
			g = s.nodeOf(ag, g)
		}
		return tr, s.shop(rng, g, tr, ag, s.pathsFor(rng, o, d))
	}
	members := 0
	for i := 0; i < 60; i++ {
		tr, found := shopFor(i)
		if tr.Number != "" {
			t.Fatalf("with no programme a traveller has the number %s", tr.Number)
		}
		if tr.Loyal != "" {
			members++
			if tr.LoyaltyValue <= 0 {
				t.Fatalf("with no programme a member of %s has no estimate of what the carrier is worth", tr.Loyal)
			}
		}
		for _, sh := range found {
			if sh.offer.Reward != 0 {
				t.Fatalf("with no programme an offer has a reward of %d", sh.offer.Reward)
			}
		}
	}
	if members == 0 {
		t.Fatal("none of 60 travellers belongs to a programme")
	}

	// From here the test changes the world: the programmes are on, and
	// later 2 carriers become partners. The lobby's loop reads both.
	holdTheLobby(t, s)
	s.loyal.Store(true)
	remember := func(found float64) {
		s.members.mu.Lock()
		s.members.found, s.members.day = map[string]float64{}, map[string]int64{}
		for _, c := range carriers {
			s.members.found[c] = found
		}
		s.members.mu.Unlock()
	}
	remember(0.6)
	// look shops for n travellers and holds each offer to the rule. It
	// counts the offers by kind, and the offers of each other carrier to
	// the members of each carrier.
	type counts struct {
		own, basic, partner, other, strangers int
		tiers                                 map[loyalty.Tier]int
		pairs                                 map[[2]string]int
	}
	look := func(n int) counts {
		c := counts{tiers: map[loyalty.Tier]int{}, pairs: map[[2]string]int{}}
		for i := 0; i < n; i++ {
			tr, found := shopFor(i)
			if tr.Loyal == "" {
				if tr.Number != "" {
					t.Fatalf("a traveller who is no member has the number %s", tr.Number)
				}
				for _, sh := range found {
					if sh.offer.Reward != 0 {
						t.Fatalf("a traveller who is no member has a reward of %d on an offer", sh.offer.Reward)
					}
				}
				c.strangers++
				continue
			}
			if !strings.HasPrefix(tr.Number, tr.Loyal) || len(tr.Number) != len(tr.Loyal)+9 || tr.LoyaltyValue != 0 {
				t.Fatalf("a member of %s has the number %q and the estimate %d", tr.Loyal, tr.Number, tr.LoyaltyValue)
			}
			tier := loyalty.TierOf(tr.Number)
			c.tiers[tier]++
			for _, sh := range found {
				seller := sh.codes[0][0]
				dirs := int64(1)
				if sh.back != nil {
					dirs = 2
				}
				earns := 1.0
				if b, ok := s.ladderFor(seller).Find(sh.quote.Passengers[0].Segments[0].Brand); ok {
					earns = b.Earns()
				}
				worth := loyalty.Worth(sh.quote.Base.Amount/int64(tr.Party)/dirs, tier, earns, 0.6)
				switch {
				case seller == tr.Loyal:
					if sh.offer.Reward != worth || sh.offer.Partner {
						t.Fatalf("an offer of the member's own carrier %s at %d cents on a brand that earns %.1f has a reward of %d for a %s member, want %d", seller, sh.quote.Base.Amount, earns, sh.offer.Reward, tier, worth)
					}
					if earns == 0 {
						c.basic++
					} else if worth > 0 {
						c.own++
					}
				case sh.offer.Partner:
					if sh.offer.Reward != worth/2 {
						t.Fatalf("an offer of %s, a partner of %s, at %d cents has a reward of %d for a %s member, want %d", seller, tr.Loyal, sh.quote.Base.Amount, sh.offer.Reward, tier, worth/2)
					}
					if worth > 1 && earns > 0 {
						c.partner++
					}
				default:
					if sh.offer.Reward != 0 {
						t.Fatalf("an offer of %s has a reward of %d for a member of %s", seller, sh.offer.Reward, tr.Loyal)
					}
					c.other++
					c.pairs[[2]string{tr.Loyal, seller}]++
				}
			}
		}
		return c
	}
	c := look(250)
	if c.own == 0 || c.basic == 0 || c.other == 0 || c.strangers == 0 || c.tiers[loyalty.Member] == 0 || len(c.tiers) < 2 {
		t.Fatalf("the offers: %d of the member's own carrier with a reward, %d in a brand that earns none, %d of another carrier; %d travellers are no members; the members' tiers are %v", c.own, c.basic, c.other, c.strangers, c.tiers)
	}
	// The carrier that sells the most offers to another carrier's members
	// becomes that carrier's partner.
	var pair [2]string
	for p, n := range c.pairs {
		if n > c.pairs[pair] || (n == c.pairs[pair] && (p[0] < pair[0] || (p[0] == pair[0] && p[1] < pair[1]))) {
			pair = p
		}
	}
	s.commerce.partners = partners.New(carriers, [][2]string{pair})
	if with := look(250); with.partner == 0 || with.other >= c.other || with.own == 0 {
		t.Errorf("with %s and %s partners, %d offers of a partner have a half of the reward, %d of another carrier have none where %d had, and %d of the member's own carrier have it all",
			pair[0], pair[1], with.partner, with.other, c.other, with.own)
	}
	// The same travellers when the members remember no award seat.
	remember(0)
	for i := 0; i < 60; i++ {
		_, found := shopFor(i)
		for _, sh := range found {
			if sh.offer.Reward != 0 {
				t.Fatalf("when the members remember no award seat an offer has a reward of %d", sh.offer.Reward)
			}
		}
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
	paid, inFront, boarding := 0, 0, 0 // the seats sold at check-in, and the passengers in front and in all
	free, late, expected := 0, 0, 0.0  // the free seats in front, the passengers who booked after the offer, and the bookings that the forecast still expects
	early := 0.0                       // the bookings that the forecast expects at 05:00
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
		// What the forecast of the cabins in front expects at 05:00.
		s.clock.Sync(time.Now(), 5*60, 0)
		if rev, ok := tn.Revenue(f, day); ok {
			for _, c := range rev {
				for _, cl := range c.Classes {
					if c.Cabin != "Y" {
						early += cl.ToCome
					}
				}
			}
		}
		// The world's clock is at the close of check-in of the flight, 46
		// minutes before its time. A cabin's forecast expects the share
		// of the day's bookings that is still to come at the clock's
		// time, so at the close it expects few. With the clock left at
		// 05:00 the forecast of each cabin in front still expected most
		// of its day, and the offer at check-in sold no seat.
		s.clock.Sync(time.Now(), float64(max(f.DepMin-46, 0)), 0)
		// What the cabins in front have for the offer at check-in: their
		// free seats, the bookings that their forecast still expects,
		// and the passengers who booked after the day of the offer.
		if open, err := tn.DCS.Flight(key); err == nil && open.Cabin != nil {
			if rev, ok := tn.Revenue(f, day); ok {
				for _, c := range rev {
					if c.Cabin == "Y" {
						continue
					}
					free += open.Cabin.Free(c.Cabin)
					for _, cl := range c.Classes {
						expected += cl.ToCome
					}
				}
			}
		}
		if recs, err := tn.Store.FindPNRsByFlight(ctx, f.Carrier+f.Number, key.Date, 5000); err == nil {
			for _, r := range recs {
				if r.Status != pnr.StatusCancelled && !r.CreatedAt.IsZero() && day.Sub(r.CreatedAt) <= 24*time.Hour {
					late += len(r.Passengers)
				}
			}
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
			if p.Seat != "" {
				boarding++
				if p.Compartment != "Y" {
					inFront++
				}
			}
			if p.UpgradedFrom != "" && p.Moved == dcs.MovePaid {
				paid++
			}
			// A passenger who bought the seat in front at check-in, and
			// one who was moved for want of a seat, are not upgrades of
			// the programme.
			if p.UpgradedFrom == "" || p.Moved != dcs.MoveStanding {
				continue
			}
			moved++
			tier := loyalty.TierOf(ff.Carrier + ff.Number)
			if !ok || ff.Carrier != code || tier < loyalty.Silver || p.UpgradedFrom != "Y" || p.Compartment == "Y" || p.Seat == "" {
				t.Errorf("%s: %s/%s was moved from %q to %s seat %s with the number %+v (%s)", key, p.Surname, p.Given, p.UpgradedFrom, p.Compartment, p.Seat, ff, tier)
			}
		}
	}
	s.clock.Sync(time.Now(), 5*60, 0)
	if members == 0 {
		t.Fatal("no passenger of 60 flights has a number of the carrier's programme at the airport")
	}
	if moved == 0 {
		t.Fatal("no member was moved into a higher cabin on 60 flights")
	}
	t.Logf("60 flights: %d passengers with a seat, %d of them in front; %d members were moved, and %d seats in front were sold at check-in", boarding, inFront, moved, paid)
	t.Logf("before check-in closed the cabins in front had %d free seats, and their forecast still expected %.1f bookings, where it expected %.1f at 05:00; %d passengers booked after the day of the offer", free, expected, early, late)
	// The seats that the offer at check-in holds back are the bookings
	// that the forecast still expects in the time that is left. At the
	// close of check-in that is under 1 booking for each flight, and
	// under a quarter of what the forecast expected at 05:00.
	if expected <= 0 || expected >= 60 || expected*4 > early {
		t.Errorf("at the close of check-in the forecast of the cabins in front still expects %.1f bookings on 60 flights, and it expected %.1f at 05:00", expected, early)
	}
	// The seats sold at check-in are few against the seats given for
	// standing. Of American's upgrades in 2019, 5.6 in 100 were paid for
	// on the day of departure and 75 were complimentary
	// (docs/business.md), which is 1 seat sold for 13 given. This world
	// sells 13 seats and gives 52, which is 1 for 4, and a day of 4
	// carriers sold 347 and gave 1,219. The test holds no more than 1
	// for 3. Until the calibration of 27 December 2026 the worth of room
	// was a fifth of what it is: the world then sold no seat and gave
	// 78, and the test held 1 for 5. With a price of 0.3 of the
	// difference at check-in it sold 148 seats and moved 4 members.
	if paid == 0 || paid*3 > moved {
		t.Errorf("%d seats in front were sold at check-in and %d members were moved: want some, and no more than 1 seat sold for 3 given", paid, moved)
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
