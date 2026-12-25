package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/world"
)

// commercialDay is a day of some carriers of a world file, sold and
// flown, for the measurements of the commercial systems: the brands, the
// groups and the loyalty programme.
//
// The carriers' booking windows are sold for 9 days that nobody flies,
// so that each cabin sells under its own record. The day's windows are
// then sold to 85 per cent and written, and each flight has its ground
// timetable from the name list to the door, 8 flights at a time. The
// clock stands still. The scorecards are read at the end of the day.
type commercialDay struct {
	flights, boarded int
	// desk is each carrier's revenue management desk after the fill, and
	// score its scorecard at the end of the day.
	desk  map[string]RevDesk
	score map[string]airline.Scorecard
	took  time.Duration
}

// sum adds a figure of each carrier's scorecard.
func (d commercialDay) sum(of func(airline.Scorecard) int64) int64 {
	var n int64
	for _, sc := range d.score {
		n += of(sc)
	}
	return n
}

// flyCommercialDay sells and flies the day. change, when set, is called
// on the world after its start and before anything is sold. between, when
// set, is called after the 9 days that nobody flies and before the day
// is sold.
func flyCommercialDay(t *testing.T, raw []byte, codes []string, opts Options, change func(s *Sim), between ...func(ctx context.Context, s *Sim)) commercialDay {
	t.Helper()
	var all world.Manifest
	if err := json.Unmarshal(raw, &all); err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{}
	for _, c := range codes {
		want[c] = true
	}
	m := &world.Manifest{Airports: all.Airports}
	for _, c := range all.Carriers {
		if want[c.Designator] {
			m.Carriers = append(m.Carriers, c)
		}
	}
	for _, f := range all.Flights {
		if want[f.Carrier] {
			m.Flights = append(m.Flights, f)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
	defer cancel()
	opts.GDSCount, opts.Fill, opts.FillSeed, opts.BurnIn, opts.IROPSInterval = 1, 0.85, 3, 9, time.Hour
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := Boot(ctx, m, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	s.clock.Sync(time.Now(), 5*60, 0)
	if change != nil {
		change(s)
	}
	started := time.Now()
	s.burnIn(ctx)
	for _, do := range between {
		do(ctx, s)
	}
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	day := s.BookingDate
	out := commercialDay{desk: map[string]RevDesk{}, score: map[string]airline.Scorecard{}}
	w := seatWorld{s}
	type leg struct {
		tn *host.Tenant
		f  world.Flight
	}
	var legs []leg
	for _, code := range codes {
		tn := s.Tenants[code]
		if tn == nil {
			t.Fatalf("the world file has no carrier %s", code)
		}
		v, ok := w.RM(code, "", 1)
		if !ok {
			t.Fatalf("no desk for %s", code)
		}
		out.desk[code] = v.(RevDesk)
		for _, f := range s.Flights[code] {
			flies(s, f)
			legs = append(legs, leg{tn, f})
		}
	}
	sort.SliceStable(legs, func(i, j int) bool { return legs[i].f.DepMin < legs[j].f.DepMin })
	out.flights = len(legs)
	var mu sync.Mutex
	work := make(chan leg)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for l := range work {
				key := dcs.Key{Flight: l.f.Carrier + l.f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: l.f.From}
				if err := l.tn.SendPNL(ctx, l.f, day); err != nil {
					t.Errorf("%s: the name list: %v", key, err)
					continue
				}
				for until := time.Now().Add(10 * time.Minute); ; time.Sleep(2 * time.Millisecond) {
					if fl, err := l.tn.DCS.Flight(key); err == nil && fl.Complete {
						break
					}
					if time.Now().After(until) {
						t.Errorf("%s: the airport did not have the name list after 10 minutes", key)
						break
					}
				}
				for _, step := range []func() error{
					func() error { return l.tn.CheckIn(ctx, l.f, day, 150) },
					func() error { return l.tn.CheckIn(ctx, l.f, day, 120) },
					func() error { return l.tn.CheckIn(ctx, l.f, day, 90) },
					func() error { return l.tn.CheckIn(ctx, l.f, day, 60) },
					func() error { return l.tn.CheckIn(ctx, l.f, day, 46) },
					func() error { return l.tn.CloseCheckIn(ctx, l.f, day) },
					func() error { return l.tn.Board(ctx, l.f, day, 30) },
					func() error { return l.tn.Board(ctx, l.f, day, 20) },
					func() error { return l.tn.Board(ctx, l.f, day, 14) },
					func() error { return l.tn.ReportBags(ctx, l.f, day) },
					func() error { return l.tn.Close(ctx, l.f, day) },
				} {
					// A step can end with the error of a message that it
					// could not send, or of a passenger with no seat. The
					// step is done.
					step() //nolint:errcheck
				}
				if fl, err := l.tn.DCS.Flight(key); err == nil {
					mu.Lock()
					out.boarded += fl.Counts().Boarded
					mu.Unlock()
				}
			}
		}()
	}
	for _, l := range legs {
		work <- l
	}
	close(work)
	wg.Wait()
	for _, code := range codes {
		out.score[code] = w.scoreAt(code, dayEnd)
	}
	out.took = time.Since(started)
	return out
}

// What the brands do to a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set.
// The figures are in docs/business.md.
//
// The day is sold and flown 2 times from the same seed: with no brands,
// as the world was before 25 December 2026, and with each carrier's
// default ladder.
// It is a measurement, and it holds the day to its laws. A day with no
// brands has none on its desks and none on its scorecards. A day with
// brands has the same seats in each brand on the desk as the scorecard's
// ledger has passengers, but for the infants on laps. It does not hold
// a seat in Basic to pay less than a seat in Main: a carrier that flies
// short and long routes sells Basic most where a fare is high.
func TestWhatTheBrandsDoToADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"AS", "A3", "BA", "JQ"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	before := flyCommercialDay(t, raw, codes, Options{NoBrands: true}, nil)
	after := flyCommercialDay(t, raw, codes, Options{}, nil)
	for _, run := range []struct {
		name string
		d    commercialDay
	}{{"no brands", before}, {"the default ladders", after}} {
		d := run.d
		var booked, fares int64
		for _, desk := range d.desk {
			if desk.Window != nil {
				booked, fares = booked+int64(desk.Window.Booked), fares+desk.Window.Fares
			}
		}
		seats := d.sum(func(sc airline.Scorecard) int64 { return sc.Extras[extras.Seat] })
		t.Logf("%s: %d flights, %d booked in the windows for $%.0f, %d on board, in %s", run.name, d.flights, booked, usd(fares), d.boarded, d.took.Round(time.Second))
		t.Logf("    revenue $%.0f; extras $%.0f, of them seats $%.0f and bags $%.0f; profit of the day $%.0f",
			usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Revenue })), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Ancillary })), usd(seats),
			usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Extras[extras.Bag] })), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Profit })))
		for _, code := range codes {
			desk, sc := d.desk[code], d.score[code]
			t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f, ladder: %s", code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit), desk.BrandsWords)
			for _, b := range desk.Brands {
				led := sc.Sales.Brands[b.Code]
				t.Logf("        %-6s %6d seats, %.3f of the seats in a brand, fares $%.0f, $%.2f a seat; the ledger has %d passengers and $%.0f", b.Code, b.Booked, b.Share, usd(b.Fares), usd(b.Fares)/float64(max(b.Booked, 1)), led.Passengers, usd(led.Fares))
				if led.Passengers < b.Booked || led.Passengers > b.Booked*106/100 {
					t.Errorf("%s: the desk has %d seats in %s and the ledger %d passengers", code, b.Booked, b.Code, led.Passengers)
				}
			}
			if run.name == "no brands" && (len(desk.Brands) != 0 || len(sc.Sales.Brands) != 0) {
				t.Errorf("%s has brands on a day with none: %+v %+v", code, desk.Brands, sc.Sales.Brands)
			}

		}
	}
	t.Logf("the profit of the day with the ladders is $%.0f more than with none", usd(after.sum(func(sc airline.Scorecard) int64 { return sc.Profit })-before.sum(func(sc airline.Scorecard) int64 { return sc.Profit })))
}

// What the groups do to a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set.
// The figures are in docs/business.md.
//
// The day is sold and flown 2 times from the same seed: with no groups,
// and with the groups that ask each carrier, each answered with its
// default. It is a measurement, and it holds the day to its laws. A day
// with no groups has none on its scorecards. On a day with groups each
// request has 1 answer, the groups that hold seats are those accepted
// and those that took a counter-offer, the passengers who fly are the
// seats held less the seats given back, and no more seats came back too
// late than came back late.
func TestWhatTheGroupsDoToADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"AS", "A3", "BA", "JQ"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	before := flyCommercialDay(t, raw, codes, Options{}, nil)
	after := flyCommercialDay(t, raw, codes, Options{Groups: true}, nil)
	for _, run := range []struct {
		name string
		d    commercialDay
	}{{"no groups", before}, {"groups", after}} {
		d := run.d
		var booked int64
		for _, desk := range d.desk {
			if desk.Window != nil {
				booked += int64(desk.Window.Booked)
			}
		}
		t.Logf("%s: %d flights, %d booked in the windows, %d on board, revenue $%.0f, profit of the day $%.0f, in %s", run.name, d.flights, booked, d.boarded,
			usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Revenue })), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Profit })), d.took.Round(time.Second))
		var all airline.GroupSales
		for _, code := range codes {
			sc := d.score[code]
			g := sc.Sales.Groups
			if run.name == "no groups" {
				if g != nil || d.desk[code].Groups != nil {
					t.Errorf("%s has groups on a day with none: %+v", code, g)
				}
				t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f", code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit))
				continue
			}
			if g == nil {
				t.Errorf("%s has no groups on its scorecard", code)
				continue
			}
			t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f; groups: %d asked, %d accepted, %d countered (%d did not take it), %d refused; %d hold %d seats, %d given back early, %d late, %d too late; %d passengers for $%.0f",
				code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit), g.Asked, g.Accepted, g.Countered, g.Declined, g.Refused, g.Groups, g.Seats, g.Early, g.Late, g.TooLate, g.Passengers, usd(g.Fares))
			if g.Asked != g.Accepted+g.Countered+g.Refused || g.Groups != g.Accepted+g.Countered-g.Declined || g.Passengers != g.Seats-g.Early-g.Late || g.TooLate > g.Late {
				t.Errorf("%s: the groups do not add up: %+v", code, g)
			}
			all.Asked, all.Accepted, all.Countered, all.Refused, all.Declined = all.Asked+g.Asked, all.Accepted+g.Accepted, all.Countered+g.Countered, all.Refused+g.Refused, all.Declined+g.Declined
			all.Groups, all.Seats, all.Early, all.Late, all.TooLate = all.Groups+g.Groups, all.Seats+g.Seats, all.Early+g.Early, all.Late+g.Late, all.TooLate+g.TooLate
			all.Passengers, all.Fares = all.Passengers+g.Passengers, all.Fares+g.Fares
		}
		if run.name == "groups" {
			t.Logf("    all: %d asked, %d accepted, %d countered (%d did not take it), %d refused; %d groups hold %d seats, %d given back early, %d late, %d too late; %d passengers for $%.0f, $%.2f a seat that was paid for",
				all.Asked, all.Accepted, all.Countered, all.Declined, all.Refused, all.Groups, all.Seats, all.Early, all.Late, all.TooLate, all.Passengers, usd(all.Fares), usd(all.Fares)/float64(max(all.Passengers+all.Late, 1)))
		}
	}
	t.Logf("the profit of the day with the groups is $%.0f more than with none", usd(after.sum(func(sc airline.Scorecard) int64 { return sc.Profit })-before.sum(func(sc airline.Scorecard) int64 { return sc.Profit })))
}

// programmeDay is a day of the carriers' booking windows for the
// measurement of the programmes: what was sold, and what the programmes
// did. found is the members' memory that the day was sold with, the
// carriers' mean.
type programmeDay struct {
	sold    int
	fares   int64
	found   float64
	loyalty loyalty.Sales
}

// members is the member passengers of the day.
func (d programmeDay) members() int {
	n := 0
	for _, k := range d.loyalty.Members {
		n += k
	}
	return n
}

// net is the day's fares with the programme's day: the revenue of the
// award seats and of the partners' miles, less what the miles earned are
// in the accounts.
func (d programmeDay) net() int64 {
	return d.fares + d.loyalty.AwardRevenue + d.loyalty.PartnerRevenue - d.loyalty.Deferred
}

// sellProgrammeDays sells the booking windows of n days that nobody
// flies, one after another, as the 9 days before them were sold. It
// leaves the world at the day after them.
func sellProgrammeDays(ctx context.Context, t *testing.T, s *Sim, codes []string, n int) []programmeDay {
	t.Helper()
	sub := &world.Manifest{}
	for _, code := range codes {
		sub.Flights = append(sub.Flights, s.Flights[code]...)
	}
	first := s.today()
	var out []programmeDay
	for k := 0; k < n; k++ {
		d := programmeDay{}
		for _, code := range codes {
			d.found += s.foundOf(code) / float64(len(codes))
		}
		plan, err := s.dryDay(ctx, sub, first+int64(k), s.calendarDay())
		if err != nil {
			t.Fatal(err)
		}
		d.sold, d.fares, d.loyalty = plan.Sold, plan.Fares, plan.Loyalty
		out = append(out, d)
	}
	s.rm.SetDay(first + int64(n) - 1)
	s.econ.day.Store(first + int64(n))
	return out
}

// What the frequent flyer programmes do to a day, on a world file. Run it
// with WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the
// carriers of the world file to fly, and is AS, A3, BA and JQ when it is
// not set. The figures are in docs/business.md.
//
// The world is sold 3 times from the same seed: with no programme, with
// each carrier's programme at its default award seats, and with each
// carrier's award seats closed after the 9 days that each world sells
// first. Each carrier has its default ladder of brands and its groups
// each time. After the 9 days each world sells the booking windows of 9
// more days that nobody flies, so that the members' answer to the closed
// award seats shows, and then the day that is flown. Each of those days
// is sold to the same travellers in each world.
//
// It is a measurement, and it holds the days to their laws. A day with
// no programme has none on its scorecards. On a day with programmes the
// cost line of the miles earned is what the scorecard says they are in
// the accounts, each award seat cost miles, the partners' cash is its 2
// parts, and the members remember what they found. With the award seats
// closed no award is booked, the members' memory falls each day, and
// fewer members book than on the same day with the award seats open.
func TestWhatTheProgrammesDoToADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"AS", "A3", "BA", "JQ"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	const later = 9
	type arm struct {
		name   string
		opts   Options
		closed bool
		days   []programmeDay
		d      commercialDay
	}
	arms := []*arm{
		{name: "no programme", opts: Options{Groups: true}},
		{name: "programmes", opts: Options{Groups: true, Loyalty: true}},
		{name: "award seats closed", opts: Options{Groups: true, Loyalty: true}, closed: true},
	}
	for _, a := range arms {
		a.d = flyCommercialDay(t, raw, codes, a.opts, nil, func(ctx context.Context, s *Sim) {
			if a.closed {
				for _, code := range codes {
					if _, err := (seatWorld{s}).Act(ctx, code, airline.Action{Kind: "awards", Status: "closed"}); err != nil {
						t.Fatalf("%s closes its award seats: %v", code, err)
					}
				}
			}
			a.days = sellProgrammeDays(ctx, t, s, codes, later)
		})
	}
	none, open, closed := arms[0], arms[1], arms[2]
	for _, a := range arms {
		d := a.d
		var booked int64
		for _, desk := range d.desk {
			if desk.Window != nil {
				booked += int64(desk.Window.Booked)
			}
		}
		t.Logf("%s, the day that is flown: %d flights, %d booked in the windows, %d on board, revenue $%.0f, profit of the day $%.0f, in %s", a.name, d.flights, booked, d.boarded,
			usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Revenue })), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Profit })), d.took.Round(time.Second))
		var all loyalty.Sales
		for _, code := range codes {
			sc := d.score[code]
			l := sc.Sales.Loyalty
			if a == none {
				if _, has := sc.Costs[costMiles]; l != nil || has || d.desk[code].Loyalty != nil {
					t.Errorf("%s has a programme on a day with none: %+v", code, l)
				}
				t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f", code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit))
				continue
			}
			if l == nil || d.desk[code].Loyalty == nil {
				t.Errorf("%s has no programme on its scorecard or on its desk", code)
				continue
			}
			t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f; members %v; %d miles earned ($%.0f deferred); %d award seats for %d miles ($%.0f of revenue); %d wanted an award and %d found none; the members remember %.3f; their travel $%.0f; the partners paid $%.0f, $%.0f of it revenue at once; %d upgrades",
				code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit), l.Members, l.Earned, usd(l.Deferred), l.Awards, l.Spent, usd(l.AwardRevenue), l.Wanted, l.Refused,
				d.desk[code].Loyalty.Found, usd(l.Travel), usd(l.PartnerCash), usd(l.PartnerRevenue), l.Upgrades)
			if sc.Costs[costMiles] != l.Deferred || (l.Awards > 0) != (l.Spent > 0) || l.Deferred <= 0 || l.AwardRevenue > l.Spent {
				t.Errorf("%s: the programme does not add up: %+v, and the cost line is %d", code, l, sc.Costs[costMiles])
			}
			if l.PartnerCash != l.PartnerRevenue+l.PartnerDeferred || l.PartnerCash < 0 || l.PartnerCash > l.Travel || l.Wanted < l.Refused {
				t.Errorf("%s: the partners' cash or the award wishes do not add up: %+v", code, l)
			}
			if a == closed && (l.Awards != 0 || l.Wanted != l.Refused || d.desk[code].Loyalty.Found >= 0.05) {
				t.Errorf("%s has its award seats closed, and %d award seats, %d of %d wishes refused, and a memory of %.3f", code, l.Awards, l.Refused, l.Wanted, d.desk[code].Loyalty.Found)
			}
			all.Add(*l)
		}
		if a != none {
			members := 0
			for _, n := range all.Members {
				members += n
			}
			revenue := d.sum(func(sc airline.Scorecard) int64 { return sc.Revenue })
			t.Logf("    all: members %v (%d, %.3f of the bookings, %d of them brought by the programme); %d miles earned, $%.0f deferred; %d award seats (%.3f of the bookings) for %d miles, $%.0f of revenue; %d wanted an award and %d found none; the members' travel $%.0f; the partners paid $%.0f (%.3f of the revenue of the flights), $%.0f of it revenue at once and $%.0f deferred; %d upgrades",
				all.Members, members, float64(members)/float64(max(booked, 1)), all.Pulled, all.Earned, usd(all.Deferred), all.Awards, float64(all.Awards)/float64(max(booked, 1)), all.Spent, usd(all.AwardRevenue), all.Wanted, all.Refused,
				usd(all.Travel), usd(all.PartnerCash), float64(all.PartnerCash)/float64(max(revenue-all.PartnerRevenue, 1)), usd(all.PartnerRevenue), usd(all.PartnerDeferred), all.Upgrades)
		}
	}
	// The days that nobody flies, day by day: the same travellers in each
	// world.
	for k := 0; k < later; k++ {
		n, o, c := none.days[k], open.days[k], closed.days[k]
		t.Logf("day %d after the 9: no programme %d seats, fares $%.0f | programmes: memory %.3f, %d seats, %d members (%d brought), fares $%.0f, %d award seats, partners $%.0f at once, net $%.0f (%+.0f) | closed: memory %.3f, %d seats, %d members (%d brought), fares $%.0f, partners $%.0f at once, net $%.0f (%+.0f)",
			k+1, n.sold, usd(n.fares), o.found, o.sold, o.members(), o.loyalty.Pulled, usd(o.fares), o.loyalty.Awards, usd(o.loyalty.PartnerRevenue), usd(o.net()), usd(o.net()-n.net()),
			c.found, c.sold, c.members(), c.loyalty.Pulled, usd(c.fares), usd(c.loyalty.PartnerRevenue), usd(c.net()), usd(c.net()-n.net()))
		if c.loyalty.Awards != 0 || c.loyalty.Wanted != c.loyalty.Refused {
			t.Errorf("day %d: the closed award seats sold %d, and %d of %d wishes were refused", k+1, c.loyalty.Awards, c.loyalty.Refused, c.loyalty.Wanted)
		}
		if k > 0 && c.found >= closed.days[k-1].found {
			t.Errorf("day %d: the members' memory of closed award seats is %.3f after %.3f", k+1, c.found, closed.days[k-1].found)
		}
	}
	// On the first day of closed award seats the members still remember
	// the award seats that they found, and the programme brings members
	// to the carriers as it did. On the last day the members remember
	// nearly no award seat: the programme brings under a quarter of those
	// members, and fewer members book.
	last := later - 1
	if first, end := closed.days[0], closed.days[last]; end.loyalty.Pulled*4 >= first.loyalty.Pulled || end.members() >= first.members() || first.loyalty.Pulled == 0 {
		t.Errorf("with the award seats closed %d members book on the first day, %d of them brought by the programme, and %d on the last, %d of them brought: the members did not answer",
			first.members(), first.loyalty.Pulled, end.members(), end.loyalty.Pulled)
	}
	profit := func(a *arm) int64 { return a.d.sum(func(sc airline.Scorecard) int64 { return sc.Profit }) }
	t.Logf("the profit of the day that is flown: $%.0f with no programme, $%.0f with the programmes (%+.0f), $%.0f with the award seats closed for %d days (%+.0f)",
		usd(profit(none)), usd(profit(open)), usd(profit(open)-profit(none)), usd(profit(closed)), later, usd(profit(closed)-profit(none)))
	t.Logf("the first day of closed award seats has $%+.0f against the programmes' day, and the last has $%+.0f", usd(closed.days[0].net()-open.days[0].net()), usd(closed.days[last].net()-open.days[last].net()))
}
