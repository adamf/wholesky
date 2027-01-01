package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/world"
)

// flownLeg is a flight of a measured day, the carrier that has its
// passengers, and the date of the wire of that carrier's day.
type flownLeg struct {
	tn  *host.Tenant
	f   world.Flight
	day time.Time
}

// flyLegs gives each flight its ground timetable from the name list to
// the door, 8 flights at a time, and says how many passengers boarded,
// in all and on each flight by the name of its leg (legName). The clock
// stands still.
func flyLegs(ctx context.Context, t *testing.T, legs []flownLeg) (int, map[string]int) {
	t.Helper()
	var mu sync.Mutex
	boarded := 0
	byLeg := map[string]int{}
	work := make(chan flownLeg)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for l := range work {
				day := l.day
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
					boarded += fl.Counts().Boarded
					byLeg[legName(l.f.Carrier, l.f.Number, l.f.From)] = fl.Counts().Boarded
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
	return boarded, byLeg
}

// moneyRow is a carrier's day of a measured world: its scorecard at the
// end of the day, and its bridge.
type moneyRow struct {
	Day                       string `json:"day"`
	Date                      string `json:"date"`
	Carrier                   string `json:"carrier"`
	Kind                      string `json:"kind"`
	Flights, Flown, Cancelled int
	Passengers, Seats         int
	Revenue, Cost, Taxes      int64
	Costs                     map[string]int64
	// Defects is the work on defects, which is a part of the maintenance
	// line.
	Defects int64
	// Scheduled is the seat-miles of the carrier's own flights of the day
	// as scheduled: the rate for staff and overheads is charged on them.
	Scheduled float64
	// Fuel is the world's reference price of jet fuel on the day, in
	// dollars a gallon.
	Fuel float64
	// Business and Leisure are the travellers of the date against an
	// ordinary day, and Travellers is the 2 together. A world with no
	// calendar has none.
	Business, Leisure, Travellers float64
	Bridge                        bridge
	// FuelPaid is what the carrier pays for a gallon over 60 days with
	// its hedges, in dollars. FuelSteps is the steps of that price over
	// the months of the fares, and FuelShare the share of the change that
	// the carrier's prices carry (fuelfare.go).
	FuelPaid  float64
	FuelSteps int
	FuelShare float64
	// FuelPart is an estimate of the fuel part in the carrier's revenue,
	// in cents: for each flight that flew, the passengers booked times the
	// fuel part of a nonstop fare of the flight's length. A passenger on
	// a connection has a little less than that, and a passenger with an
	// award has none.
	FuelPart int64
	// Fares is the value of the coupons that the carrier flies and its
	// own fees on its tickets, in cents, and Ticketed the passengers that
	// it ticketed: the ledger's account of the carrier.
	Fares    int64
	Ticketed int
	// PassengerKM is the kilometres of the passengers who are booked on
	// the flights that flew, and SeatKM the kilometres of the seats of
	// those flights. FlownKM is the kilometres of the passengers who
	// boarded: a report's load factor is FlownKM over SeatKM.
	PassengerKM, SeatKM, FlownKM float64
	// Target is the load that the booking windows were sold to. Denied
	// and Volunteers are the passengers of the day with no seat at the
	// gate.
	Target             float64
	Denied, Volunteers int
	// Misconnected is the passengers who missed a connection because the
	// flight before was late, and NoShows what the scorecard has of the
	// passengers who did not come for a flight that left.
	Misconnected int
	NoShows      airline.NoShows
	// Windows is what the booking windows of the carrier's flights did,
	// by the kind of flight: "long" between 2 regions and "short" inside
	// 1. Cabins is the same by kind and cabin, as "long/C".
	Windows map[string]windowSum
	Cabins  map[string]fill.CabinSales
}

// windowSum is the booking windows of some flights together: the seats,
// the seats that the pools were drawn for, the travellers of the pools,
// and where they went. Each count is in passengers.
type windowSum struct {
	Flights, Seats, Target, Pool, Booked, Cancelled, Refused, Spilled, Recaptured, NoShows, Awards int
	Fares                                                                                          int64
	SeatKM, BookedKM                                                                               float64
}

// flyMoneyDay boots a world, sells its booking windows for the days of
// opts.BurnIn that nobody flies, sells and writes the day, and gives each
// flight that the day's plan flies its ground timetable. The plan of the
// day stays as the world drew it: a flight that it cancels is not flown,
// and a delay stays. No seat acts and nobody recovers a cancellation.
func flyMoneyDay(t *testing.T, m *world.Manifest, opts Options) []moneyRow {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Minute)
	defer cancel()
	opts.GDSCount, opts.IROPSInterval, opts.AllowPrivatePeers = 1, time.Hour, true
	opts.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	s, err := Boot(ctx, m, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	s.DSP = nil
	// WHOLESKY_FUELFARES=off flies the day with no fuel part in any
	// carrier's prices: each carrier has the lever fuelfares at off
	// before a booking window is sold.
	switch v := os.Getenv("WHOLESKY_FUELFARES"); v {
	case "off":
		for code := range s.Tenants {
			s.setFuelShare(code, 0, false)
		}
	case "":
	default:
		t.Fatalf("WHOLESKY_FUELFARES is %q: want off, or nothing for the rule of the autopilot", v)
	}
	s.clock.Sync(time.Now(), 5*60, 0)
	// A world by the local clock puts each carrier in a day by the wall
	// clock of its start. The measure flies, for each carrier, the
	// operating day that begins in the UTC day of the world: no carrier
	// is in the day before.
	s.setBack(nil, nil)
	// The start of a day of a filled world, as FlyDay has it.
	s.burnIn(ctx)
	if s.localClock() {
		for _, in := range s.daysNow() {
			s.fillDayOf(ctx, in)
		}
	} else {
		s.fillDay(ctx)
	}
	s.rebuildInventories(ctx)
	s.rebuildLedger(ctx)
	s.Settle(ctx)
	s.Bill(ctx)
	s.setOverheads()
	w := seatWorld{s}
	var codes []string
	for code := range s.Tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	var legs []flownLeg
	for _, code := range codes {
		for _, f := range s.flying(code) {
			if fate := s.fateOf(f); fate.Cancelled || fate.Off {
				continue
			}
			// The bookings of a carrier have the date of the wire of its
			// own day: in a world by the local clock that is the date at
			// its hub.
			legs = append(legs, flownLeg{s.Tenants[code], f, s.dateOf(code)})
		}
	}
	sort.SliceStable(legs, func(i, j int) bool { return legs[i].f.DepMin < legs[j].f.DepMin })
	_, boardedOn := flyLegs(ctx, t, legs)
	var rows []moneyRow
	for _, code := range codes {
		// The date of the calendar and the price of fuel are of the
		// carrier's own day.
		date := s.calendarDayOf(code)
		fuel := s.econ.fuel.Reference(s.fuelDay(code))
		var business, leisure, travellers float64
		if opts.Calendar {
			business, leisure = market.DayDemand(date)
			travellers = market.BusinessShare*business + (1-market.BusinessShare)*leisure
		}
		sc := w.scoreAt(code, dayEnd)
		own, _ := s.defectCost(code, dayEnd)
		var scheduled, paxKM, seatKM, flownKM float64
		var fuelPart int64
		for _, f := range s.flying(code) {
			if f.Operator == "" {
				_, seats := w.booked(f)
				scheduled += float64(seats) * float64(f.KM) * milesPerKM
			}
			if fate := s.fateOf(f); !fate.Cancelled && !fate.Off {
				on, seats := w.booked(f)
				fuelPart += int64(on) * s.fuelPart(code, f.KM)
				paxKM += float64(on) * float64(f.KM)
				seatKM += float64(seats) * float64(f.KM)
				flownKM += float64(boardedOn[legName(f.Carrier, f.Number, f.From)]) * float64(f.KM)
			}
		}
		// What the booking windows did, by the kind of flight and by cabin.
		windows, inCabins := map[string]windowSum{}, map[string]fill.CabinSales{}
		s.rev.mu.Lock()
		for _, f := range s.flying(code) {
			r, ok := s.rev.window[legName(f.Carrier, f.Number, f.From)]
			if !ok {
				continue
			}
			kind := "short"
			if s.econ.region[f.From] != s.econ.region[f.To] {
				kind = "long"
			}
			x := windows[kind]
			x.Flights, x.Seats, x.Target, x.Pool, x.Booked = x.Flights+1, x.Seats+r.Seats, x.Target+r.Target, x.Pool+r.Pool, x.Booked+r.Booked
			x.Cancelled, x.Refused, x.Spilled, x.Recaptured, x.NoShows = x.Cancelled+r.Cancelled, x.Refused+r.Refused, x.Spilled+r.Spilled, x.Recaptured+r.Recaptured, x.NoShows+r.NoShows
			x.Awards, x.Fares = x.Awards+r.Loyalty.Awards, x.Fares+r.Fares
			x.SeatKM, x.BookedKM = x.SeatKM+float64(r.Seats)*float64(f.KM), x.BookedKM+float64(r.Booked)*float64(f.KM)
			windows[kind] = x
			for cab, c := range r.Cabins {
				inCabins[kind+"/"+cab] = inCabins[kind+"/"+cab].Plus(c)
			}
		}
		s.rev.mu.Unlock()
		share, _ := s.fuelShare(code)
		acct := s.Ledger.AccountOf(code)
		rows = append(rows, moneyRow{Day: date.Weekday().String(), Date: date.Format("2006-01-02"), Carrier: code, Kind: w.bridgeAt(code, sc, dayEnd, "").Kind,
			Flights: sc.Flights, Flown: sc.Flown, Cancelled: sc.Cancelled, Passengers: sc.Passengers, Seats: sc.Seats,
			Revenue: sc.Revenue, Cost: sc.Cost, Taxes: sc.Sales.Taxes, Costs: sc.Costs, Defects: own, Scheduled: scheduled,
			Fuel: fuel, Business: business, Leisure: leisure, Travellers: travellers,
			Bridge:   w.bridgeAt(code, sc, dayEnd, date.Weekday().String()),
			FuelPaid: s.econ.fuelPaid(code, 0), FuelSteps: s.econ.fuelSteps(code, 0), FuelShare: share, FuelPart: fuelPart,
			Fares: acct.Flown + acct.Fees, Ticketed: acct.Passengers, PassengerKM: paxKM, SeatKM: seatKM, FlownKM: flownKM, Target: opts.Fill, Denied: sc.Denied, Volunteers: sc.Volunteers, Misconnected: sc.Misconnected, NoShows: sc.NoShows,
			Windows: windows, Cabins: inCabins})
	}
	// WHOLESKY_SEGMENTS names markets of a carrier, as "AC:YVR-LAX
	// UA:ORD-DEN". The measure says what the flights of each market
	// carried, in both directions, to hold against the record of the
	// market.
	for _, word := range strings.Fields(os.Getenv("WHOLESKY_SEGMENTS")) {
		code, pair, ok := strings.Cut(word, ":")
		a, b, pairOK := strings.Cut(pair, "-")
		if !ok || !pairOK {
			t.Fatalf("WHOLESKY_SEGMENTS has %q: want a market as AC:YVR-LAX", word)
		}
		var n, seats, booked, flew int
		s.rev.mu.Lock()
		for _, f := range s.flying(code) {
			if (f.From != a || f.To != b) && (f.From != b || f.To != a) {
				continue
			}
			name := legName(f.Carrier, f.Number, f.From)
			n, seats, booked, flew = n+1, seats+f.Seats, booked+s.rev.window[name].Booked, flew+boardedOn[name]
		}
		s.rev.mu.Unlock()
		if seats > 0 {
			t.Logf("SEGMENT %s %s-%s: %d flights, %d seats, %.3f booked, %.3f flown", code, a, b, n, seats, float64(booked)/float64(seats), float64(flew)/float64(seats))
		}
	}
	return rows
}

// What a week of money is, and what a day of a world file is. It is a
// measurement, and it is skipped when WHOLESKY_MONEY is not set. The
// figures are in docs/business.md.
//
// WHOLESKY_MONEY=week boots the test world of 12 carriers of the United
// States 1 time for each day of a week, with the calendar. The week
// begins on the Monday that WHOLESKY_MONDAY names, as "2026-01-26", and
// on 1 March 2027 when it is not set. The date is the date of the world's
// economy: the travellers and the price of fuel are of it. Each day is
// sold to 0.82 with the travellers of its date, after the booking windows
// of the 21 days before it, and flown. WHOLESKY_DAYS
// names the days to fly, as "0 1 6", and is each day when it is not set.
//
// Fly each day in a process of its own, 1 at a time, and with a limit on
// its memory (GOMEMLIMIT). The rows of a day are written when the day
// ends. On 27 December 2026 a run of the 7 days in 1 process, with the
// collector told to wait (GOGC=300), ended on its fourth day with no
// figure, and the machine ran out of memory. A day of 4 large carriers
// took 40 minutes and 29 GB.
//
// WHOLESKY_MONEY=day sells and flies the day of the world file that
// WHOLESKY_WORLD names, for the carriers that WHOLESKY_CARRIERS names
// ("UA AA DL WN"), sold to 0.85 as the hosted recorded day is.
// WHOLESKY_DATE gives the world's economy another date than its default
// day. With WHOLESKY_CALENDAR=1 the date has its day of the week and its
// month, and the booking windows of 21 days are sold first, as skyd sells
// them. The world file can be a schedule by the local clock: each carrier
// then flies the operating day that begins in the UTC day of the date.
//
// Each carrier's day is 1 line of the output that begins with MONEY, as
// JSON. The measurement holds each day to 1 law: a carrier's bridge has
// the revenue and the cost of its scorecard, and its lines add up.
func TestWhatAWeekOfMoneyIsOnAWorld(t *testing.T) {
	what := os.Getenv("WHOLESKY_MONEY")
	if what == "" {
		t.Skip("WHOLESKY_MONEY=week measures a week of the test world of the United States, and WHOLESKY_MONEY=day a day of the world file of WHOLESKY_WORLD")
	}
	// write gives the rows of a day as it ends, so that a day that does
	// not end loses no other day.
	write := func(rows []moneyRow) {
		for _, r := range rows {
			line, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("MONEY %s", line)
			margin := 0.0
			if r.Revenue > 0 {
				margin = float64(r.Revenue-r.Cost) / float64(r.Revenue)
			}
			booked, seats := 0, 0
			for _, w := range r.Windows {
				booked, seats = booked+w.Booked, seats+w.Seats
			}
			t.Logf("%-9s %s %s (%s): %d flights, %d cancelled, sold for a load of %.2f, %.3f of the seats booked, %.3f flown, revenue $%d, cost $%d, margin %.3f, in the bridge %.3f; fuel $%.3f a gallon, travellers %.3f",
				r.Day, r.Date, r.Carrier, r.Kind, r.Flights, r.Cancelled, r.Target, float64(booked)/float64(max(seats, 1)), r.Bridge.Load, r.Revenue/100, r.Cost/100, margin, r.Bridge.Margin, r.Fuel, r.Travellers)
			t.Logf("          the carrier pays $%.3f a gallon over 60 days: %d steps at a share of %.2f, and about $%d of its revenue is the fuel part; fares $%d of %d passengers ticketed",
				r.FuelPaid, r.FuelSteps, r.FuelShare, r.FuelPart/100, r.Fares/100, r.Ticketed)
			checkBridge(t, r.Carrier, airline.Scorecard{Revenue: r.Revenue, Cost: r.Cost, Costs: r.Costs}, r.Bridge)
		}
	}
	switch what {
	case "week":
		m, err := world.Compile(world.CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United States"}, MaxCarriers: 12})
		if err != nil {
			t.Fatal(err)
		}
		// WHOLESKY_CARRIERS names the carriers of the test world to fly,
		// and is each of the 12 when it is not set. A carrier's booking
		// windows are sold to its own travellers, so its day is the same
		// with the other carriers and without them.
		if want := strings.Fields(os.Getenv("WHOLESKY_CARRIERS")); len(want) > 0 {
			m = onlyCarriers(m, want)
		}
		monday := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
		if v := os.Getenv("WHOLESKY_MONDAY"); v != "" {
			if monday, err = time.Parse("2006-01-02", v); err != nil || monday.Weekday() != time.Monday {
				t.Fatalf("WHOLESKY_MONDAY is %q: want a Monday as 2026-01-26 (%v)", v, err)
			}
		}
		want := os.Getenv("WHOLESKY_DAYS")
		for d := 0; d < 7; d++ {
			if want != "" && !strings.Contains(" "+want+" ", " "+string(rune('0'+d))+" ") {
				continue
			}
			started := time.Now()
			// The booking windows of 21 days are sold first, as skyd sells
			// them. With the calendar a carrier keeps 2 records of a flight,
			// and a flight overbooks after 7 departures of a record: 9 days
			// give a record 4 or 5. With 9 days United flew 0.616 full on
			// Monday 26 January 2026.
			rows := flyMoneyDay(t, m, Options{Calendar: true, EconomyStart: monday.AddDate(0, 0, d), Fill: 0.82, FillSeed: 3, BurnIn: 21, Groups: true, Loyalty: true})
			t.Logf("%s flown in %s", monday.AddDate(0, 0, d).Weekday(), time.Since(started).Round(time.Second))
			write(rows)
		}
	case "day":
		raw, err := os.ReadFile(os.Getenv("WHOLESKY_WORLD"))
		if err != nil {
			t.Fatal(err)
		}
		var all world.Manifest
		if err := json.Unmarshal(raw, &all); err != nil {
			t.Fatal(err)
		}
		m := onlyCarriers(&all, strings.Fields(os.Getenv("WHOLESKY_CARRIERS")))
		started := time.Now()
		// WHOLESKY_DATE is the date of the world's economy, as
		// "2025-11-26", and is the world's default day when it is not set.
		// The price of fuel is of that date.
		opts := Options{Fill: 0.85, FillSeed: 3, BurnIn: 9, Groups: true, Loyalty: true}
		if os.Getenv("WHOLESKY_CALENDAR") == "1" {
			opts.Calendar, opts.BurnIn = true, 21
		}
		// WHOLESKY_FILL is the load that the booking windows are sold to,
		// in place of 0.85.
		if v := os.Getenv("WHOLESKY_FILL"); v != "" {
			if opts.Fill, err = strconv.ParseFloat(v, 64); err != nil || opts.Fill <= 0 || opts.Fill > 1 {
				t.Fatalf("WHOLESKY_FILL is %q: want a load over 0 and to 1 (%v)", v, err)
			}
		}
		if v := os.Getenv("WHOLESKY_DATE"); v != "" {
			if opts.EconomyStart, err = time.Parse("2006-01-02", v); err != nil {
				t.Fatalf("WHOLESKY_DATE is %q: want a date as 2025-11-26 (%v)", v, err)
			}
		}
		rows := flyMoneyDay(t, m, opts)
		t.Logf("the day flown in %s", time.Since(started).Round(time.Second))
		write(rows)
	default:
		t.Fatalf("WHOLESKY_MONEY is %q: want week or day", what)
	}
}

// The world of a measure is some carriers of a world file, with each
// airport and with the seed of the file. The price of fuel after the end
// of the record is drawn from the seed: a measure that does not keep it
// flies a world of seed 1 with the fuel of seed 0.
func TestTheWorldOfAMeasureKeepsTheSeed(t *testing.T) {
	all := &world.Manifest{Seed: 7, Clock: world.ClockLocal,
		Airports: []world.Airport{{IATA: "AAA"}, {IATA: "BBB"}, {IATA: "CCC"}},
		Carriers: []world.Carrier{{Designator: "XA"}, {Designator: "XB"}, {Designator: "XC"}},
		Flights: []world.Flight{{Carrier: "XA", Number: "1", From: "AAA", To: "BBB"}, {Carrier: "XB", Number: "2", From: "BBB", To: "CCC", Operator: "RB"},
			{Carrier: "XC", Number: "3", From: "CCC", To: "AAA", Operator: "RC"}, {Carrier: "XA", Number: "4", From: "BBB", To: "AAA"}},
		Operators: []world.Carrier{{Designator: "RB"}, {Designator: "RC"}},
		Spares:    []world.Spare{{Carrier: "XA", Tail: "S1"}, {Carrier: "XB", Tail: "S2"}, {Carrier: "XC", Tail: "S3"}}}
	m := onlyCarriers(all, []string{"XA", "XC"})
	if m.Seed != 7 {
		t.Errorf("the world of the measure has the seed %d, and the world file has 7", m.Seed)
	}
	// The world file is by the local clock, RC flies a flight of XC, and
	// XA and XC have 1 spare each.
	if m.Clock != world.ClockLocal {
		t.Errorf("the world of the measure has the clock %q, and the world file is by the local clock", m.Clock)
	}
	if len(m.Operators) != 1 || m.Operators[0].Designator != "RC" {
		t.Errorf("the world of the measure has the operators %+v; want RC alone", m.Operators)
	}
	if len(m.Spares) != 2 || m.Spares[0].Tail != "S1" || m.Spares[1].Tail != "S3" {
		t.Errorf("the world of the measure has the spares %+v; want S1 and S3", m.Spares)
	}
	if len(m.Airports) != 3 || len(m.Carriers) != 2 || m.Carriers[0].Designator != "XA" || m.Carriers[1].Designator != "XC" {
		t.Errorf("the world of the measure has %d airports and the carriers %+v; want 3 airports, XA and XC", len(m.Airports), m.Carriers)
	}
	if len(m.Flights) != 3 || m.Flights[0].Number != "1" || m.Flights[1].Number != "3" || m.Flights[2].Number != "4" {
		t.Errorf("the world of the measure has the flights %+v; want 1, 3 and 4", m.Flights)
	}
	if len(all.Flights) != 4 || len(all.Carriers) != 3 {
		t.Errorf("the world file was changed: %d flights and %d carriers", len(all.Flights), len(all.Carriers))
	}
}

// onlyCarriers is a world with some of the carriers of another, and their
// flights.
func onlyCarriers(all *world.Manifest, codes []string) *world.Manifest {
	want := map[string]bool{}
	for _, c := range codes {
		want[c] = true
	}
	// The seed of the world is kept: the price of fuel after the end of
	// the record is drawn from it. Until 27 December 2026 the seed was not
	// kept, and a world of seed 1 was flown with the fuel of seed 0: 4.00
	// dollars a gallon on 25 January 2027, where seed 1 has 3.32. The
	// record of a recorded day's movements is not kept, as in the measures
	// of the brands: the day is then the world's default day.
	//
	// The clock of the schedule is kept. Until 30 December 2026 it was
	// not, and a schedule by the local clock was flown as one by the UTC
	// clock. The operators of the flights that are kept and the spares of
	// the carriers that are kept stay too, as a world of some carriers
	// that skyd flies has them.
	//
	// The copy is made with Part, which keeps each fact of how a flight of
	// the world is read. Until 1 January 2027 the copy named its fields,
	// and the layouts of the aircraft by carrier were not among them: the
	// measure flew each carrier with the layouts of its kind.
	m := all.Part()
	m.Airports = all.Airports
	for _, c := range all.Carriers {
		if want[c.Designator] {
			m.Carriers = append(m.Carriers, c)
		}
	}
	flies := map[string]bool{}
	for _, f := range all.Flights {
		if want[f.Carrier] {
			m.Flights = append(m.Flights, f)
			flies[f.Operator] = true
		}
	}
	for _, o := range all.Operators {
		if flies[o.Designator] {
			m.Operators = append(m.Operators, o)
		}
	}
	for _, sp := range all.Spares {
		if want[sp.Carrier] {
			m.Spares = append(m.Spares, sp)
		}
	}
	return m
}

// checkBridge holds a bridge to the scorecard that it was made from: its
// lines of revenue and of cost add up to the scorecard's, with the
// refunds and the miles earned taken from both.
func checkBridge(t *testing.T, code string, sc airline.Scorecard, b bridge) {
	t.Helper()
	if b.SeatMiles <= 0 {
		return
	}
	contra := sc.Costs["refunds"] + sc.Costs[costMiles]
	cents := func(lines []bridgeLine, name string) float64 {
		for _, l := range lines {
			if l.Line == name {
				return l.Cents
			}
		}
		t.Errorf("%s: the bridge has no line %q", code, name)
		return 0
	}
	// Each line is rounded to a thousandth of a cent, so a sum of 10 lines
	// is within a hundredth.
	if got, want := cents(b.Revenue, "revenue"), float64(sc.Revenue-contra)/b.SeatMiles; got < want-0.001 || got > want+0.001 {
		t.Errorf("%s: the bridge has %.3f cents of revenue for a seat-mile, and the scorecard %.3f", code, got, want)
	}
	if got, want := cents(b.Cost, "cost"), float64(sc.Cost-contra)/b.SeatMiles; got < want-0.001 || got > want+0.001 {
		t.Errorf("%s: the bridge has %.3f cents of cost for a seat-mile, and the scorecard %.3f", code, got, want)
	}
	var sum float64
	for _, name := range []string{"fuel", "maintenance", "aircraft", "airports and airspace", "selling", "crews", "ground handling", "events of the day", "staff and overheads", "regional carriers"} {
		sum += cents(b.Cost, name)
	}
	if total := cents(b.Cost, "cost"); sum < total-0.01 || sum > total+0.01 {
		t.Errorf("%s: the lines of cost add up to %.3f cents, and the cost is %.3f", code, sum, total)
	}
	sum = cents(b.Revenue, "fares and extras") + cents(b.Revenue, "partners and other") + cents(b.Revenue, "cargo")
	if total := cents(b.Revenue, "revenue"); sum < total-0.01 || sum > total+0.01 {
		t.Errorf("%s: the lines of revenue add up to %.3f cents, and the revenue is %.3f", code, sum, total)
	}
}
