package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/world"
)

// A carrier's day is closed into its book when it ends: what it earned
// and spent goes to its cash, and the book says how the carrier is
// doing in the units an airline counts in.
func TestADayIsClosedIntoTheBook(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, FillSeed: 3, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.fillDay(ctx)
	s.rebuildLedger(ctx)
	// The end of the day: everything has flown.
	s.clock.Sync(time.Now(), 23*60+59, s.clock.Warp())
	w := seatWorld{s}
	var code string
	for c := range s.Tenants {
		if sc := w.score(c); sc.Flown > 10 && (code == "" || c < code) {
			code = c
		}
	}
	if code == "" {
		t.Fatal("no carrier flew anything")
	}
	v, ok := w.Finance(code)
	if !ok {
		t.Fatal("no book")
	}
	before := v.(financeView)
	if before.Cash != before.Opening || before.Opening <= 0 || len(before.Days) != 0 {
		t.Fatalf("a new book: %+v", before)
	}
	sc := w.score(code)
	// The close runs after the clock has wrapped: the wrap is seen on the
	// first tick of the next day. The day in the book must still be the
	// whole day that ended, and not the minute the clock stands at.
	s.clock.Sync(time.Now(), 1, s.clock.Warp())
	if early := w.score(code); early.Flown >= sc.Flown/2 {
		t.Fatalf("at 00:01 the scorecard has %d flown of the %d at 23:59", early.Flown, sc.Flown)
	}
	s.closeDay()
	v, _ = w.Finance(code)
	after := v.(financeView)
	if len(after.Days) != 1 {
		t.Fatalf("%d days in the book", len(after.Days))
	}
	// The close keeps the bridge of the day, with the revenue and the
	// cost of the day in the book for each seat-mile.
	if b := after.Bridge; b == nil || b.Of != fmt.Sprintf("day %d, closed", after.Days[0].Day) || b.SeatMiles <= 0 {
		t.Fatalf("the bridge after the close: %+v", b)
	} else {
		contra := sc.Costs["refunds"] + sc.Costs[costMiles]
		for _, l := range append(append([]bridgeLine{}, b.Revenue...), b.Cost...) {
			want := map[string]int64{"revenue": after.Days[0].Revenue - contra, "cost": after.Days[0].Cost - contra}
			if cents, ok := want[l.Line]; ok && math.Abs(l.Cents-float64(cents)/b.SeatMiles) > 0.001 {
				t.Errorf("the bridge of the closed day has %.3f cents of %s for a seat-mile, and the book %.3f", l.Cents, l.Line, float64(cents)/b.SeatMiles)
			}
		}
	}
	d := after.Days[0]
	t.Logf("%s: revenue %d, cost %d, profit %d; %d flown, load factor %.2f, RASK %.1f, CASK %.1f cents; opening cash %d", code,
		d.Revenue/100, d.Cost/100, d.Profit/100, d.Flown, after.All.LoadFactor, after.All.RASK, after.All.CASK, after.Opening/100)
	// The fleet's rent runs with the clock, so two readings a moment
	// apart differ by cents.
	about := func(a, b int64) bool { return a-b < 1000 && b-a < 1000 }
	// The day in the book is the day at its end: every flight that was
	// not cancelled has flown, also the few still to leave or land at
	// 23:59, so it has no fewer flights and no less cost than then.
	end := w.scoreAt(code, dayEnd)
	if d.Revenue != end.Revenue || !about(d.Cost, end.Cost) || d.Profit != d.Revenue-d.Cost || d.Flown != end.Flown || after.Cash != after.Opening+d.Profit {
		t.Errorf("the day in the book %+v is not the day's end %d and %d, or the cash %d is not the opening %d and the profit", d, end.Revenue, end.Cost, after.Cash, after.Opening)
	}
	if d.Flown < sc.Flown || d.Cost < sc.Cost || d.Flown > sc.Flown+sc.Remaining || d.Passengers < sc.Passengers {
		t.Errorf("the day in the book has %d flown and %d of cost; at 23:59 the scorecard had %d flown, %d still to go and %d of cost", d.Flown, d.Cost, sc.Flown, sc.Remaining, sc.Cost)
	}
	if after.All.LoadFactor < 0.5 || after.All.LoadFactor > 0.98 || after.All.RASK <= 0 || after.All.CASK <= 0 || d.ASK <= d.RPK {
		t.Errorf("the units: %+v", after.All)
	}
	// The opening cash is 18% of a year at about this day's revenue.
	if share := float64(after.Opening) / (float64(d.Revenue) * 365); share < 0.10 || share > 0.30 {
		t.Errorf("opening cash is %.2f of a year of this day's revenue", share)
	}
	// The same day closed again, after a restart say, counts once.
	s.closeDay()
	v, _ = w.Finance(code)
	again := v.(financeView)
	if len(again.Days) != 1 || !about(again.Cash, after.Cash) {
		t.Errorf("the day closed twice: %d days, cash %d then %d", len(again.Days), after.Cash, again.Cash)
	}
	// And the book is in the state.
	st := s.snapshot()
	if st.Economy == nil || st.Economy.Books[code] == nil || st.Economy.Books[code].Cash != again.Cash || len(st.Economy.Books[code].Days) != 1 {
		t.Error("the book is not in the state")
	}
}

// A carrier asks what a service would do, orders it, and flies it from
// the first start of the world after it comes due.
func TestAServiceIsProjectedOrderedAndFlown(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	w := seatWorld{s}
	// A carrier and a market from its hub that another carrier flies too:
	// the service adds flights where there is somebody to take
	// travellers from.
	var code, from, to string
	for _, c := range m.Carriers {
		for _, f := range s.Flights[c.Designator] {
			if f.From == c.Hub && f.KM > 300 && len(s.rivalsIn(f.From, f.To)) >= 2 {
				code, from, to = c.Designator, f.From, f.To
				break
			}
		}
		if code != "" {
			break
		}
	}
	if code == "" {
		t.Skip("no carrier in the small world shares a market from its hub")
	}
	v, err := w.Growth(code, from, to, "320", 3)
	if err != nil {
		t.Fatal(err)
	}
	proj := v.(map[string]any)["projection"].(growth.Projection)
	t.Logf("%s %s-%s, 3 daily A320: market %.0f a day to %.0f, share %.2f, load %.2f at %d cents, contribution %d a day, break-even %.2f, start %d, payback %d days", code, from, to,
		proj.MarketNow, proj.MarketAfter, proj.Share, proj.LoadFactor, proj.Fare, proj.Contribution/100, proj.BreakEven, proj.Start/100, proj.Payback)
	// The A320 of the projection has the seats of the cabins that the
	// carrier fits to it (internal/cabins): 150 for a network carrier,
	// and 180 with 1 cabin.
	if proj.Flights != 6 || proj.Seats != 6*cabins.Total(code, "320", 180) || proj.Aircraft < 1 || proj.Fare <= 0 || proj.Share <= 0 || proj.Share > 1 || proj.Cost <= 0 || proj.Start <= 0 || len(proj.Notes) == 0 {
		t.Fatalf("projection %+v", proj)
	}
	for _, line := range []string{"fuel", "maintenance", "airports", "navigation", "ground handling", "crew", "aircraft rent", "selling"} {
		if proj.Lines[line] <= 0 {
			t.Errorf("no %s in the projection's cost: %v", line, proj.Lines)
		}
	}
	// A seat-kilometre of the service costs what a seat-kilometre of an
	// airline costs: 4 to 14 US cents.
	if cask := float64(proj.Cost) / (float64(proj.Seats) * float64(s.tariff.Distance(from, to))); cask < 4 || cask > 14 {
		t.Errorf("the service costs %.1f cents a seat-kilometre", cask)
	}
	for _, bad := range [][3]string{{"ZZZ", to, "320"}, {from, from, "320"}, {from, to, "XXX"}} {
		if _, err := w.Growth(code, bad[0], bad[1], bad[2], 3); err == nil {
			t.Errorf("a service %v was projected", bad)
		}
	}

	// The order: the cash to start leaves the book, and a carrier cannot
	// order what it cannot pay to start.
	var cash int64
	s.withBook(code, func(b *growth.Book) { cash, b.Cash = b.Cash, proj.Start-1 })
	if _, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: 3}); err == nil {
		t.Fatal("an order the carrier could not pay for was placed")
	}
	s.withBook(code, func(b *growth.Book) { b.Cash = cash })
	said, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: 3})
	if err != nil {
		t.Fatal(err)
	}
	fv, _ := w.Finance(code)
	book := fv.(financeView)
	if len(book.Orders) != 1 || book.Cash != cash-proj.Start || !strings.Contains(said, "ordered") {
		t.Fatalf("after the order: %s; cash %d (was %d, start %d); orders %+v", said, book.Cash, cash, proj.Start, book.Orders)
	}
	o := book.Orders[0]
	if o.Due != o.Placed+leadDays || o.Aircraft != proj.Aircraft || o.Flying {
		t.Errorf("order %+v", o)
	}
	flightsBefore := len(s.Flights[code])
	// Before it is due a restart changes nothing; after, the service flies.
	early, _ := json.Marshal(s.snapshot())
	if n := GrowManifest(smallWorld(t), early); n != 0 {
		t.Errorf("%d flights added before the order came due", n)
	}
	s.econ.day.Store(int64(o.Due))
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), o.ID) {
		t.Fatalf("the order is not in the state file: %v", err)
	}

	m2 := smallWorld(t)
	s2, err := Boot(ctx, m2, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	var added []world.Flight
	for _, f := range s2.Flights[code] {
		if strings.HasPrefix(f.Tail, "G"+code) {
			added = append(added, f)
		}
	}
	if len(added) != 6 || len(s2.Flights[code]) != flightsBefore+6 {
		t.Fatalf("%d flights of the order in the schedule, %d in all against %d before", len(added), len(s2.Flights[code]), flightsBefore)
	}
	out, back := 0, 0
	for _, f := range added {
		// The flights of the order have the seats of the projection: those
		// of the cabins that the carrier fits to an A320.
		if f.Equipment != "320" || f.Seats != cabins.Total(code, "320", 180) || f.Seats*6 != proj.Seats || f.KM != s.tariff.Distance(from, to) {
			t.Errorf("flight %+v", f)
		}
		if f.From == from && f.To == to {
			out++
		}
		if f.From == to && f.To == from {
			back++
		}
		// The world it was built into knows it: an aircraft in the fleet,
		// a fare in the tariff, a market at the pricing desk.
		if _, ok := s2.econ.fleets[code][f.Tail]; !ok {
			t.Errorf("tail %s is not in the fleet", f.Tail)
		}
		if len(s2.tariff.Fares(code, f.From, f.To)) == 0 {
			t.Errorf("no fare filed for %s-%s", f.From, f.To)
		}
	}
	if out != 3 || back != 3 || len(s2.rivalsIn(from, to)) == 0 {
		t.Errorf("%d out, %d back, rivals %v", out, back, s2.rivalsIn(from, to))
	}
	fv, _ = (seatWorld{s2}).Finance(code)
	if got := fv.(financeView); len(got.Orders) != 1 || !got.Orders[0].Flying || got.Cash != book.Cash {
		t.Errorf("the book after the restart: %+v", got)
	}
}

// A running world takes a schedule change overnight. A carrier orders a
// service of 2 round trips a day. At the end of a day before the service
// is due the world carries on. At the end of the day it comes due the
// world stops and starts again: the carrier has 4 more flights, the
// calendar and the carrier's cash are where they were, and the order is
// marked as flying. The world does not stop again for the same order.
func TestARunningWorldTakesAScheduleChangeOvernight(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	before := len(m.Flights)
	worlds := make(chan *Sim, 4)
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, m, Options{Log: log, AllowPrivatePeers: true, LinkSecret: "keep"},
			func(_ context.Context, s *Sim) { worlds <- s })
	}()
	next := func() *Sim {
		select {
		case s := <-worlds:
			return s
		case err := <-done:
			t.Fatalf("the world ended: %v", err)
		case <-ctx.Done():
			t.Fatal("no world started")
		}
		return nil
	}
	s := next()
	var code string
	var f world.Flight
	for _, c := range m.Carriers {
		for _, g := range s.Flights[c.Designator] {
			if g.From == c.Hub && g.KM > 300 {
				code, f = c.Designator, g
				break
			}
		}
		if code != "" {
			break
		}
	}
	if code == "" {
		t.Skip("no carrier in the small world flies 300 km from its hub")
	}
	had := len(s.Flights[code])
	w := seatWorld{s}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: f.From, To: f.To, Policy: "320", Count: 2}); err != nil {
		t.Fatal(err)
	}
	day := s.econ.day.Load()

	// The service is weeks from due: the day ends and the world goes on.
	if s.wrapDay(ctx) {
		t.Fatal("the world stopped for a service that is not due")
	}
	select {
	case <-s.Rescheduled():
		t.Fatal("the world says it stopped")
	default:
	}
	// The day before it is due.
	var due int
	s.withBook(code, func(b *growth.Book) { due = b.Orders[0].Due })
	s.econ.day.Store(int64(due) - 1)
	if !s.wrapDay(ctx) {
		t.Fatal("the service came due and the world went on without it")
	}
	// What the carrier had when the world stopped, after 2 days closed.
	var cash int64
	s.withBook(code, func(b *growth.Book) { cash = b.Cash })
	s2 := next()
	if s2 == s {
		t.Fatal("the same world came back")
	}
	if got := len(s2.Flights[code]); got != had+4 {
		t.Errorf("%s flew %d flights and now flies %d; 2 round trips are 4 more", code, had, got)
	}
	added := 0
	for _, g := range s2.Flights[code] {
		if (g.From == f.From && g.To == f.To) || (g.From == f.To && g.To == f.From) {
			added++
		}
	}
	if added < 4 {
		t.Errorf("%d flights between %s and %s after the order", added, f.From, f.To)
	}
	if got := s2.econ.day.Load(); got != int64(due) || got <= day {
		t.Errorf("the calendar is at day %d; the service was due on day %d", got, due)
	}
	var flying bool
	var cash2 int64
	s2.withBook(code, func(b *growth.Book) { flying, cash2 = len(b.Orders) == 1 && b.Orders[0].Flying, b.Cash })
	if !flying {
		t.Error("the order is not marked as flying in the new world")
	}
	if cash2 != cash {
		t.Errorf("the carrier's cash was %d when the world stopped and is %d", cash, cash2)
	}
	if len(m.Flights) != before {
		t.Errorf("the manifest the world came from had %d flights and has %d", before, len(m.Flights))
	}
	// The next day ends as any day does.
	if s2.wrapDay(ctx) {
		t.Error("the world stopped again for a service it already flies")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("the world ended with %v", err)
		}
	case <-time.After(30 * time.Second):
		t.Error("the world did not end with its context")
	}
}

// An incumbent answers an entrant with flights. A rival begins 2 round
// trips a day on a route that a carrier flies from its hub. The rival is
// losing money and has cash for a few days of it, so the carrier orders
// half as many flights again as it flies there, and no more than 4. It
// answers once. It does not answer a rival with the cash to last, and a
// carrier whose network planning is in a seat's hands is left to decide.
func TestAnIncumbentAnswersAWeakEntrant(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	// An incumbent, a route from its hub that it flies, and the flights
	// it would add: they must earn what they cost to fly.
	var inc, hub, far, typ string
	own, add := 0, 0
	for _, c := range m.Carriers {
		routes := map[string]int{}
		types := map[string]string{}
		for _, f := range s.Flights[c.Designator] {
			if f.From == c.Hub && f.KM > 300 {
				routes[f.To]++
				types[f.To] = f.Equipment
			}
		}
		for to, n := range routes {
			want := growth.Answer(n, growth.Entrant{Daily: 2, Aircraft: 1})
			p, mk, costs, err := s.proposal(c.Designator, c.Hub, to, types[to], want)
			if err == nil && growth.Project(p, mk, costs).Covers() && (inc == "" || to < far) {
				inc, hub, far, typ, own, add = c.Designator, c.Hub, to, types[to], n, want
			}
		}
		if inc != "" {
			break
		}
	}
	if inc == "" {
		t.Skip("no route in the small world would cover the cost of more flights")
	}
	var rival string
	for _, c := range m.Carriers {
		if c.Designator != inc && s.Tenants[c.Designator] != nil && c.Hub != hub && c.Hub != far {
			rival = c.Designator
			break
		}
	}
	if rival == "" {
		t.Skip("no second carrier in the small world")
	}
	day := int(s.econ.day.Load())
	enter := func(id string, cash int64) {
		s.withBook(rival, func(b *growth.Book) {
			b.Days, b.Cash = nil, cash
			b.Orders = append(b.Orders, growth.Order{ID: id, From: far, To: hub, Type: "320", Daily: 2, Aircraft: 1, Placed: day - leadDays, Due: day, Flying: true})
		})
	}
	answers := func(code string) []growth.Order {
		var out []growth.Order
		s.withBook(code, func(b *growth.Book) {
			for _, o := range b.Orders {
				if o.Answers != "" {
					out = append(out, o)
				}
			}
		})
		return out
	}
	// A rival with 10,000 dollars: the day it closes with no flights
	// flown is a loss, and it cannot pay for a second.
	enter("R-1", 10_000_00)
	s.closeDay()
	got := answers(inc)
	if len(got) != 1 {
		t.Fatalf("%s flies %d a day %s-%s and a weak rival began 2: its answers are %+v", inc, own, hub, far, got)
	}
	o := got[0]
	if o.Answers != "R-1" || o.From != hub || o.To != far || o.Daily != add || o.Type != typ || o.Due != day+leadDays || o.Paid <= 0 || o.Flying {
		t.Errorf("the answer %+v; want %d more a day %s-%s on %s, due on day %d", o, add, hub, far, typ, day+leadDays)
	}
	if add != min((own+1)/2, 4) {
		t.Errorf("%d a day answered with %d", own, add)
	}
	// The order is the autopilot's, and the audit says so.
	recs, matched, _ := s.Airline.Audit.Find(airline.AuditFilter{Carrier: inc, Department: "network"})
	if matched != 1 || recs[0].Kind != airline.Autopilot || recs[0].Act != airline.ActLever || recs[0].What != "grow" || !strings.HasPrefix(recs[0].Result, "ordered "+o.ID) ||
		string(recs[0].Detail) != fmt.Sprintf(`{"answers":"R-1","count":%d,"from":%q,"policy":%q,"rival":%q,"to":%q}`, add, hub, typ, rival, far) {
		t.Errorf("the audit's record of the answer: %+v", recs)
	}
	// The next day it has answered already.
	s.closeDay()
	if got := answers(inc); len(got) != 1 {
		t.Errorf("a second day, and the answers are %+v", got)
	}
	// An answer is not an entry: the rival does not add flights against
	// the incumbent's answer.
	if got := answers(rival); len(got) != 0 {
		t.Errorf("the rival answered the answer: %+v", got)
	}
	// A rival with the cash to last: no flights are added against it,
	// unless its fleet is small.
	s.econ.mu.Lock()
	fleet := len(s.econ.fleets[rival])
	s.econ.mu.Unlock()
	t.Logf("%s flies %d a day %s-%s on the %s and adds %d; the rival %s has %d aircraft", inc, own, hub, far, typ, add, rival, fleet)
	enter("R-2", 1_000_000_000_000_00)
	s.closeDay()
	if got := answers(inc); fleet >= 10 && len(got) != 1 {
		t.Errorf("a rival with %d aircraft and cash to last was answered: %+v", fleet, got)
	}
	// A seat that plans its own network is not answered for.
	_, token, err := s.Airline.Take(inc, "planner")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual(inc, token, "network", true); err != nil {
		t.Fatal(err)
	}
	enter("R-3", 10_000_00)
	s.closeDay()
	for _, o := range answers(inc) {
		if o.Answers == "R-3" {
			t.Errorf("network planning is in a seat's hands and the carrier answered for it: %+v", o)
		}
	}
	// The seat is asked about each of the rival's services that the
	// carrier has not answered, once, and the default is to do nothing.
	// The rival is weak now, so the autopilot would answer its second and
	// third services: the seat declines the first question and orders at
	// the second.
	title := fmt.Sprintf("%s has entered %s-%s with 2 round trips a day", rival, hub, far)
	seen := map[string]bool{}
	before := len(answers(inc))
	for wait := time.Now().Add(10 * time.Second); len(seen) < 2; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the seat was asked %d questions about the rival's 2 services: %+v", len(seen), s.Airline.Inbox(inc))
		}
		for _, d := range s.Airline.Inbox(inc) {
			if seen[d.ID] {
				continue
			}
			if d.Department != "network" || d.Title != title || d.Default != "nothing" || optionKeys(d) != "nothing, order" {
				t.Fatalf("the question to network planning: %+v, want %q with nothing and order", d, title)
			}
			if want := fmt.Sprintf("order %d round trips a day %s-%s", add, hub, far); d.Options[1].Label != want || !strings.Contains(d.Detail, fmt.Sprintf("The autopilot would order %d more round trips a day.", add)) {
				t.Errorf("the choice reads %q and the detail %q, want %q and the autopilot's number", d.Options[1].Label, d.Detail, want)
			}
			choice := "nothing"
			if len(seen) == 1 {
				choice = "order"
			}
			seen[d.ID] = true
			if err := s.Airline.Answer(inc, token, d.ID, choice); err != nil {
				t.Fatal(err)
			}
		}
	}
	for wait := time.Now().Add(10 * time.Second); len(answers(inc)) != before+1; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the seat ordered once, and the carrier's answers went from %d to %+v", before, answers(inc))
		}
	}
	if o := answers(inc)[before]; (o.Answers != "R-2" && o.Answers != "R-3") || o.Daily != add || o.From != hub || o.To != far {
		t.Errorf("the seat's order is %+v, want %d a day %s-%s in answer to the rival", o, add, hub, far)
	}
	// The service that the seat declined is not asked about again.
	s.closeDay()
	time.Sleep(300 * time.Millisecond)
	if open := s.Airline.Inbox(inc); len(open) != 0 {
		t.Errorf("the seat was asked again about a service that it has answered: %+v", open)
	}
}

// A new service is planned by the night rules. A carrier asks for 20
// round trips a day from an airport with a rule. The view says the rule,
// and how many round trips the day has room for. An order for more is
// refused before the cash leaves, and its answer names the count. An
// order for that count is flown, and each of its flights is outside the
// hours of the rule when it is 60 minutes late.
func TestANewServiceIsPlannedAroundANightRule(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	w := seatWorld{s}
	// The first flight of the schedule that leaves an airport with a rule
	// for one with none. The order of the schedule does not change.
	var code, from, to string
	for _, f := range m.Flights {
		_, ruled := airport.CurfewOf(f.From)
		if _, other := airport.CurfewOf(f.To); ruled && !other && f.KM > 300 && f.KM < 1500 {
			code, from, to = f.Carrier, f.From, f.To
			break
		}
	}
	if code == "" {
		t.Fatal("the small world has no flight from an airport with a night rule")
	}
	v, err := w.Growth(code, from, to, "320", 20)
	if err != nil {
		t.Fatal(err)
	}
	service := v.(map[string]any)["service"].(map[string]any)
	fits, rules := service["fits"].(int), service["night_rules"].([]string)
	if len(rules) != 1 || !strings.HasPrefix(rules[0], from+" has no take-off from ") || service["night_room_min"] != 60 {
		t.Fatalf("the view's night rules: %v, room %v", rules, service["night_room_min"])
	}
	p, _, _, _ := s.proposal(code, from, to, "320", 20)
	proj := v.(map[string]any)["projection"].(growth.Projection)
	_, free := s.fits(p, proj.Aircraft)
	if fits <= 0 || fits >= free || free > 20 {
		t.Fatalf("the day has room for %d round trips with the rule and %d with none", fits, free)
	}
	var cash int64
	s.withBook(code, func(b *growth.Book) { cash = b.Cash })
	_, err = w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: 20})
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("the night rules leave room for %d round trips a day", fits)) || !strings.Contains(err.Error(), fmt.Sprintf("Order %d or fewer", fits)) {
		t.Fatalf("the order for 20 round trips: %v", err)
	}
	s.withBook(code, func(b *growth.Book) {
		if b.Cash != cash || len(b.Orders) != 0 {
			t.Errorf("a refused order changed the book: cash %d, was %d; orders %d", b.Cash, cash, len(b.Orders))
		}
	})
	// The same aircraft fly the count that fits: the projection of that
	// count can need fewer aircraft, and then has room for no more.
	said, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: fits})
	for n := fits - 1; err != nil && n > 0; n-- {
		said, err = w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: n})
	}
	if err != nil {
		t.Fatalf("no order was placed: %v", err)
	}
	var o growth.Order
	s.withBook(code, func(b *growth.Book) { o = b.Orders[0] })
	s.econ.day.Store(int64(o.Due))
	state, _ := json.Marshal(s.snapshot())
	m2 := smallWorld(t)
	before := len(m2.Flights)
	if n := GrowManifest(m2, state); n != 2*o.Daily {
		t.Fatalf("%d flights added for an order of %d round trips (%s)", n, o.Daily, said)
	}
	rule, _ := airport.CurfewOf(from)
	loc, err := time.LoadLocation(s.airports[from].TZ)
	if err != nil {
		t.Fatal(err)
	}
	perDay := 0
	for _, f := range m2.Flights[:before] {
		if f.From == from {
			perDay++
		}
	}
	out, in := airport.Taxi(from, perDay)
	for _, f := range m2.Flights[before:] {
		for _, date := range []time.Time{time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC), time.Date(2027, 7, 15, 0, 0, 0, 0, time.UTC)} {
			minute, departure := f.ArrMin-in, false
			if f.From == from {
				minute, departure = f.DepMin+out, true
			}
			for _, late := range []int{0, world.NightRoom} {
				local := date.Add(time.Duration(minute+late) * time.Minute).In(loc)
				if closed, _ := rule.Closed(local, departure, false); closed {
					t.Errorf("%s%s %s-%s, %d minutes late on %s, is at %s at %s: in the hours of the rule", f.Carrier, f.Number, f.From, f.To, late, date.Format("2 January"), from, local.Format("1504"))
				}
			}
		}
	}
}

// The words of a night rule for a seat. Frankfurt has a ban on take-offs
// and one on landings. San Diego has one on take-offs only. London
// Heathrow has none in the table.
func TestTheWordsOfANightRule(t *testing.T) {
	for iata, want := range map[string]string{
		"FRA": "FRA has no take-off from 2300 to 0500 and no landing from 2300 to 0500, by its own clock. The schedule leaves 60 minutes before a ban begins.",
		"SAN": "SAN has no take-off from 2330 to 0630, by its own clock. The schedule leaves 60 minutes before a ban begins.",
		"LHR": "",
	} {
		if got := nightRuleText(iata); got != want {
			t.Errorf("%s: %q, want %q", iata, got, want)
		}
	}
}

// A service that comes due is planned by the night rules when the world
// takes it into its schedule. ZZ has no flight from Santa Ana, so the
// first aircraft of a service from there would leave at 0600 UTC. Santa
// Ana is closed to a take-off until 1600 UTC, and its taxi time out is 11
// minutes: the flight leaves its gate at 1549, minute 949. The flight
// back leaves a turnaround after the flight out is at its gate.
func TestAServiceThatComesDueWaitsForTheAirportToOpen(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "SNA", TZ: "America/Los_Angeles", Lat: 33.68, Lon: -117.87}, {IATA: "PHX", TZ: "America/Phoenix", Lat: 33.43, Lon: -112.01}, {IATA: "DEN", TZ: "America/Denver", Lat: 39.86, Lon: -104.67}},
		Carriers: []world.Carrier{{Designator: "ZZ", Hub: "DEN"}},
		Flights:  []world.Flight{{Carrier: "ZZ", Number: "0001", From: "DEN", To: "PHX", DepMin: 7 * 60, ArrMin: 9 * 60, BlockMin: 120, Equipment: "320", Seats: 180, Tail: "WZZ001"}},
	}
	state, err := json.Marshal(worldState{Economy: &savedEconomy{Day: 50, Books: map[string]*growth.Book{
		"ZZ": {Orders: []growth.Order{{ID: "ZZ-1-1", From: "SNA", To: "PHX", Type: "320", Daily: 1, Aircraft: 1, Due: 42, Days: "135"}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	if n := GrowManifest(m, state); n != 2 {
		t.Fatalf("%d flights added for 1 round trip", n)
	}
	// The take-off is at 1600 UTC, minute 960, and the flight leaves its
	// gate the airport's taxi time before that: at 949 with 11 minutes.
	taxi, _ := airport.Taxi("SNA", 0)
	out, back := m.Flights[1], m.Flights[2]
	if out.From != "SNA" || out.DepMin != 960-taxi || back.From != "PHX" || back.DepMin < out.ArrMin || out.Days != "135" || back.Days != "135" {
		t.Errorf("the flight out leaves %s at minute %d and the flight back leaves %s at %d, with the days %q: want SNA at %d", out.From, out.DepMin, back.From, back.DepMin, out.Days, 960-taxi)
	}
}
