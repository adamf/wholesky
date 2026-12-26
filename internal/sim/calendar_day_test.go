package sim

import (
	"context"
	"encoding/json"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// dayLines is the schedule of the tests of a day of the calendar: United
// at Chicago with 4 aircraft.
//
//	N1  UA1 ORD-BOS 0600-0800   UA2 BOS-ORD 0900-1100
//	    UA3 ORD-DEN 1200-1400   UA4 DEN-ORD 1500-1700   on the days 13457
//	    UA5 ORD-BOS 1800-2000   UA6 BOS-ORD 2100-2300
//	N2  UA11 ORD-DEN 0900-1100  UA12 DEN-ORD 1130-1330
//	N3  UA21 ORD-DEN 1600-1800  UA22 DEN-ORD 1830-2030
//	N4  UA31 ORD-MSP 0800-0900  UA32 MSP-ORD 1000-1100  on the days 13457
//	    UA33 ORD-MSP 1300-1400  UA34 MSP-ORD 1500-1600  on the days 13457
func dayLines() *world.Manifest {
	leg := func(n, from, to string, dep, arr int, tail, days string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738", Seats: 160, KM: 1400, Days: days}
	}
	return &world.Manifest{
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
		Airports: []world.Airport{{IATA: "ORD", Country: "United States"}, {IATA: "BOS", Country: "United States"}, {IATA: "DEN", Country: "United States"}, {IATA: "MSP", Country: "United States"}},
		Flights: []world.Flight{
			leg("0001", "ORD", "BOS", 360, 480, "N1", ""), leg("0002", "BOS", "ORD", 540, 660, "N1", ""),
			leg("0003", "ORD", "DEN", 720, 840, "N1", "13457"), leg("0004", "DEN", "ORD", 900, 1020, "N1", "13457"),
			leg("0005", "ORD", "BOS", 1080, 1200, "N1", ""), leg("0006", "BOS", "ORD", 1260, 1380, "N1", ""),
			leg("0011", "ORD", "DEN", 540, 660, "N2", ""), leg("0012", "DEN", "ORD", 690, 810, "N2", ""),
			leg("0021", "ORD", "DEN", 960, 1080, "N3", ""), leg("0022", "DEN", "ORD", 1110, 1230, "N3", ""),
			leg("0031", "ORD", "MSP", 480, 540, "N4", "13457"), leg("0032", "MSP", "ORD", 600, 660, "N4", "13457"),
			leg("0033", "ORD", "MSP", 780, 840, "N4", "13457"), leg("0034", "MSP", "ORD", 900, 960, "N4", "13457"),
		},
	}
}

// dayWorld is a world with no sockets on a schedule, on a date of the
// calendar. The date of the wire is 26 November 2026 on each day.
func dayWorld(m *world.Manifest, calendar time.Time, opts dayplan.Options) *Sim {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	opts.Calendar = calendar
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{}, airports: map[string]world.Airport{},
		fate: dayplan.BuildWith(m, day, nil, opts), Flights: map[string][]world.Flight{}, Tenants: map[string]*host.Tenant{},
		Airline: airline.New(time.Minute), Ledger: revenue.New(), BookingDate: day, calendar: !calendar.IsZero()}
	for _, c := range m.Carriers {
		s.carriers[c.Designator] = c
		s.Tenants[c.Designator] = nil
	}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	for _, f := range m.Flights {
		s.Flights[f.Carrier] = append(s.Flights[f.Carrier], f)
	}
	return s
}

// The next flight over a pair is a flight of its day.
//
// United has 3 flights from Chicago to Denver: UA11 at 0900, UA3 at 1200
// on the days 13457, and UA21 at 1600. On a Wednesday the next flight
// after UA11 leaves 180 minutes later. On a Tuesday UA3 is off, and the
// next is UA21, 420 minutes later: a passenger who is denied boarding or
// misses a connection waits that long, and the law counts that wait.
// After UA21 the next is UA11 of the next morning: 1,440 less 960 plus
// 540, which is 1,020 minutes.
//
// The 2 flights from Chicago to Minneapolis have the days 13457. After
// UA33 at 1300 on a Monday there is no flight on the Tuesday. The next is
// UA31 at 0800 on the Wednesday: 2 days of 1,440 minutes less 780 plus
// 480, which is 2,580 minutes. Before, the world took the Tuesday's UA31,
// which does not fly: 1,140 minutes.
func TestTheNextFlightIsAFlightOfItsDay(t *testing.T) {
	m := dayLines()
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	byNumber := map[string]world.Flight{}
	for _, f := range m.Flights {
		byNumber[f.Number] = f
	}
	for _, c := range []struct {
		day       time.Time
		after     string
		wait      int
		overnight bool
	}{
		{monday.AddDate(0, 0, 2), "0011", 180, false},
		{monday.AddDate(0, 0, 1), "0011", 420, false},
		{monday.AddDate(0, 0, 1), "0021", 1020, true},
		{monday, "0033", 2580, true},
		{monday.AddDate(0, 0, 2), "0033", 1140, true},
		{time.Time{}, "0011", 180, false},
		{time.Time{}, "0033", 1140, true},
	} {
		s := dayWorld(m, c.day, dayplan.Options{Calm: true})
		if wait, overnight := s.nextFlight(byNumber[c.after]); wait != c.wait || overnight != c.overnight {
			t.Errorf("on %s the next flight after UA%s is %d minutes later (overnight %v), want %d (%v)", dateName(c.day), strings.TrimLeft(c.after, "0"), wait, overnight, c.wait, c.overnight)
		}
	}
}

// A carrier is told of the arrivals of today that fall in a weather
// system. Weather is at Denver from 1000 to 1500. UA11 lands there at
// 1100, and UA3, on the days 13457, at 1400. On a Wednesday 2 of the
// carrier's arrivals fall in it, and on a Tuesday 1.
func TestTheWeatherCountsTheArrivalsOfToday(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		day  time.Time
		want string
	}{{tuesday, "1 of your arrivals fall in it"}, {tuesday.AddDate(0, 0, 1), "2 of your arrivals fall in it"}} {
		s := dayWorld(dayLines(), c.day, dayplan.Options{Weather: []dayplan.Cell{{Name: "snow", Airports: []string{"DEN"}, Start: 600, End: 900, Factor: 0.5}}})
		s.weatherIncidents(599, 600)
		var said []string
		for _, e := range s.Airline.Tape("UA") {
			said = append(said, e.Text)
		}
		if len(said) != 1 || !strings.HasSuffix(said[0], c.want) {
			t.Errorf("on the %s the tape has %q, want a line that ends %q", c.day.Weekday(), said, c.want)
		}
	}
}

// The turnaround before a departure is after the aircraft's last flight
// of today. N1 flies UA5 from Chicago at 1800. On a Wednesday it comes in
// as UA4 from Denver at 1700, and is 60 minutes on the ground. On a
// Tuesday UA4 is off: it came in as UA2 from Boston at 1100, and is 420
// minutes on the ground.
func TestTheTurnaroundIsAfterAFlightOfToday(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		day     time.Time
		inbound string
		arrives string
		ground  int
	}{{tuesday, "UA0002 from BOS", "1100", 420}, {tuesday.AddDate(0, 0, 1), "UA0004 from DEN", "1700", 60}} {
		s := dayWorld(dayLines(), c.day, dayplan.Options{Calm: true})
		v, ok := seatWorld{s}.Turn("UA", "UA0005", "ORD")
		if !ok {
			t.Fatal("no turnaround for UA5")
		}
		var got struct {
			Inbound string `json:"inbound"`
			Arrives string `json:"arrives"`
			Ground  int    `json:"ground_time"`
		}
		raw, _ := json.Marshal(v)
		if err := json.Unmarshal(raw, &got); err != nil || got.Inbound != c.inbound || got.Arrives != c.arrives || got.Ground != c.ground {
			t.Errorf("on the %s UA5 turns after %q at %s with %d minutes on the ground (%v); want %q at %s with %d", c.day.Weekday(), got.Inbound, got.Arrives, got.Ground, err, c.inbound, c.arrives, c.ground)
		}
	}
}

// The turnaround of a flight that is off says so. UA5 leaves Chicago at
// 1800 on each day. UA3 leaves Chicago at 1200 on the days 13457, after
// UA2 lands at 1100. On a Tuesday the view of UA3 says that the flight is
// not flown on a Tuesday, and has no inbound leg: UA2 does not come in for
// a flight that does not leave. On a Wednesday it has UA2 and 60 minutes.
// UA5 on the Tuesday has no such word.
func TestTheTurnaroundOfAFlightThatIsOffSaysSo(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		day     time.Time
		flight  string
		off     string
		inbound string
		ground  int
	}{
		{tuesday, "UA0003", "not flown on a Tuesday", "", 0},
		{tuesday.AddDate(0, 0, 1), "UA0003", "", "UA0002 from BOS", 60},
		{tuesday, "UA0005", "", "UA0002 from BOS", 420},
	} {
		s := dayWorld(dayLines(), c.day, dayplan.Options{Calm: true})
		v, ok := seatWorld{s}.Turn("UA", c.flight, "ORD")
		if !ok {
			t.Fatalf("no turnaround for %s", c.flight)
		}
		var got struct {
			Off     string `json:"off"`
			Inbound string `json:"inbound"`
			Ground  int    `json:"ground_time"`
			Slack   int    `json:"slack"`
		}
		raw, _ := json.Marshal(v)
		if err := json.Unmarshal(raw, &got); err != nil || got.Off != c.off || got.Inbound != c.inbound || got.Ground != c.ground {
			t.Errorf("on the %s the turnaround of %s has off %q, inbound %q and %d minutes (%v); want %q, %q and %d", c.day.Weekday(), c.flight, got.Off, got.Inbound, got.Ground, err, c.off, c.inbound, c.ground)
		}
		if c.off != "" && got.Slack != 0 {
			t.Errorf("the turnaround of %s, which is off, has a slack of %d minutes", c.flight, got.Slack)
		}
	}
}

// A joint venture's parties share what its routes earn by the seats that
// each flies on the day. United has 3 flights between Chicago and
// Frankfurt and Lufthansa 2, of the same aircraft. UA944 flies on the days
// 13457.
//
// On a Tuesday UA944 is off and earns nothing. United earns 450,000
// dollars on 2 flights and Lufthansa 200,000 on 2: the pool is 650,000.
// Each flies half of the seats, so each is due 325,000, and United pays
// Lufthansa 125,000. Before, United's seats had UA944 in them: 3 fifths,
// a due of 390,000, and it paid 60,000.
//
// On a Wednesday UA944 flies and earns 150,000. United earns 600,000 with
// 3 fifths of the seats: of the pool of 800,000 it is due 480,000, and
// pays 120,000.
func TestAJointVentureSharesBySeatsOfTheDay(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	fl := func(c, n, from, to, days string) world.Flight {
		return world.Flight{Carrier: c, Number: n, From: from, To: to, Seats: 300, KM: 6970, Days: days}
	}
	for _, c := range []struct {
		day    time.Time
		ua944  int64
		ua, lh int64
		pool   int64
	}{{tuesday, 0, -125_000_00, 125_000_00, 650_000_00}, {tuesday.AddDate(0, 0, 1), 150_000_00, -120_000_00, 120_000_00, 800_000_00}} {
		s := &Sim{Flights: map[string][]world.Flight{
			"UA": {fl("UA", "0906", "ORD", "FRA", ""), fl("UA", "0907", "FRA", "ORD", ""), fl("UA", "0944", "ORD", "FRA", "13457")},
			"LH": {fl("LH", "0431", "ORD", "FRA", ""), fl("LH", "0430", "FRA", "ORD", "")},
		}, Ledger: revenue.New(), BookingDate: tuesday,
			fate: dayplan.BuildWith(&world.Manifest{}, tuesday, nil, dayplan.Options{Calm: true, Calendar: c.day})}
		s.airports = map[string]world.Airport{"ORD": {Country: "United States"}, "FRA": {Country: "Germany"}}
		s.econ = &economy{region: map[string]string{"ORD": refdata.NorthAmerica, "FRA": refdata.Europe}}
		s.commerce = &commerce{partners: partners.New([]string{"UA", "LH"}, nil)}
		for key, cents := range map[string]int64{
			revenue.Key("UA", "0906", "ORD"): 250_000_00, revenue.Key("UA", "0907", "FRA"): 200_000_00, revenue.Key("UA", "0944", "ORD"): c.ua944,
			revenue.Key("LH", "0431", "ORD"): 120_000_00, revenue.Key("LH", "0430", "FRA"): 80_000_00,
		} {
			s.Ledger.Add(key, cents)
		}
		pool, views := s.pooled()
		if pool["UA"] != c.ua || pool["LH"] != c.lh || len(views) != 1 || views[0].Pool != c.pool {
			t.Errorf("on the %s United receives %d and Lufthansa %d of a pool of %+v; want %d, %d and %d", c.day.Weekday(), pool["UA"], pool["LH"], views, c.ua, c.lh, c.pool)
		}
	}
}

// The distribution systems' list of other flights for a cancelled flight
// has each flight on a day that the schedule has it.
//
// United flies Chicago to Denver at 0900 (UA11), at 1200 on the days 13457
// (UA3) and at 1600 (UA21).
//
// On a Tuesday at 0800 UA11 is cancelled. UA21 leaves today. UA3 is off
// today and flies on the Wednesday: it is tomorrow's. Before, a flight
// that was off today was not in the list for tomorrow.
//
// On a Monday at 1700 UA21 is cancelled. No flight is left today. UA11
// flies on the Tuesday. UA3 flies on the Monday and has left, and is off
// on the Tuesday: it is not in the list. Before, it was tomorrow's, and a
// booking could be moved onto a flight that does not fly.
func TestTheOtherFlightsOfACancelledFlightFlyOnTheirDay(t *testing.T) {
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		day  time.Time
		now  float64
		dead string
		want string
	}{
		{monday.AddDate(0, 0, 1), 8 * 60, "0011", "UA0021 today, UA0003 tomorrow"},
		{monday, 17 * 60, "0021", "UA0011 tomorrow"},
		{monday.AddDate(0, 0, 2), 8 * 60, "0011", "UA0003 today, UA0021 today"},
		{time.Time{}, 17 * 60, "0021", "UA0011 tomorrow, UA0003 tomorrow"},
	} {
		s := dayWorld(dayLines(), c.day, dayplan.Options{Calm: true})
		s.clock.Sync(time.Now(), c.now, 0)
		dead := pnr.Segment{Carrier: "UA", FlightNum: c.dead, Board: "ORD", Off: "DEN", Depart: s.BookingDate}
		got, err := s.alternatives(context.Background(), dead)
		if err != nil {
			t.Fatal(err)
		}
		var list []string
		for _, a := range got {
			when := "today"
			if a.Depart.After(dead.Depart) {
				when = "tomorrow"
			}
			list = append(list, a.Carrier+a.FlightNum+" "+when)
		}
		if strings.Join(list, ", ") != c.want {
			t.Errorf("on %s at %s, with UA%s cancelled: %q, want %q", dateName(c.day), hhmm(int(c.now)), strings.TrimLeft(c.dead, "0"), strings.Join(list, ", "), c.want)
		}
	}
}

// A figure for a day of the schedule that is of no 1 day is of the
// average day of the week: a flight on the days 13457 is 5 sevenths of a
// flight a day.
//
// The flights a day that a carrier has over a pair are a whole number.
// United has 3 from Chicago to Denver: 2 each day and 1 on 5 days, which
// is 2.71 a day and 3 to the nearest. It has 2 to Minneapolis on 5 days
// each: 1.43 a day, and 1. Before, the world counted 2, and a carrier
// that answered a rival added flights for 2.
//
// A rival's flights a day in a market are not rounded. American flies
// Chicago to Denver 1 time each day and 1 time on 5 days: 1.71 round
// trips a day. Before, 2.
//
// Where no report counts the travellers of a market, the seats a day
// stand in, at 82 in 100 full and 3 in 4 of them local. American has 2
// flights of 160 seats between 2 airports that no report has, 1 each day
// and 1 on 5 days: 274.3 seats a day, and 168.7 travellers. Before, 320
// seats and 196.8.
//
// In a world with no calendar each flight flies each day: 3 and 2 for
// United, 2 for American, and 196.8 travellers.
func TestTheFlightsADayOfAScheduleWithDays(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	lines := func() *world.Manifest {
		m := dayLines()
		m.Carriers = append(m.Carriers, world.Carrier{Designator: "AA", Hub: "ORD", Country: "United States"})
		m.Flights = append(m.Flights,
			world.Flight{Carrier: "AA", Number: "0001", From: "ORD", To: "DEN", DepMin: 600, ArrMin: 720, BlockMin: 120, Tail: "A1", Equipment: "738", Seats: 160, KM: 1400},
			world.Flight{Carrier: "AA", Number: "0003", From: "ORD", To: "DEN", DepMin: 900, ArrMin: 1020, BlockMin: 120, Tail: "A2", Equipment: "738", Seats: 160, KM: 1400, Days: "13457"},
			world.Flight{Carrier: "AA", Number: "0005", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 720, BlockMin: 120, Tail: "A3", Equipment: "738", Seats: 160, KM: 900},
			world.Flight{Carrier: "AA", Number: "0007", From: "XAA", To: "XBB", DepMin: 900, ArrMin: 1020, BlockMin: 120, Tail: "A4", Equipment: "738", Seats: 160, KM: 900, Days: "13457"})
		return m
	}
	for _, c := range []struct {
		day        time.Time
		den, msp   int
		rival      float64
		travellers float64
	}{{tuesday, 3, 1, 12.0 / 7, 160 * 12.0 / 7 * 0.82 * 0.75}, {tuesday.AddDate(0, 0, 1), 3, 1, 12.0 / 7, 160 * 12.0 / 7 * 0.82 * 0.75}, {time.Time{}, 3, 2, 2, 196.8}} {
		m := lines()
		s := dayWorld(m, c.day, dayplan.Options{Calm: true})
		s.tariff = tariff.FromManifest(m)
		s.commerce = &commerce{pair: map[string][]world.Flight{}}
		for _, f := range m.Flights {
			s.commerce.pair[f.From+"/"+f.To] = append(s.commerce.pair[f.From+"/"+f.To], f)
		}
		if n, types := s.dailyOver("UA", "ORD", "DEN"); n != c.den || types["738"] != 3 {
			t.Errorf("on %s United has %d flights a day from Chicago to Denver, of %v; want %d of 3 in the schedule", dateName(c.day), n, types, c.den)
		}
		if n, _ := s.dailyOver("UA", "ORD", "MSP"); n != c.msp {
			t.Errorf("on %s United has %d flights a day from Chicago to Minneapolis, want %d", dateName(c.day), n, c.msp)
		}
		mk := s.marketFor("UA", "ORD", "DEN", 1400)
		if len(mk.Rivals) != 1 || mk.Rivals[0].Carrier != "AA" || math.Abs(mk.Rivals[0].Daily-c.rival) > 1e-9 {
			t.Errorf("on %s the rivals from Chicago to Denver are %+v, want American with %.2f flights a day", dateName(c.day), mk.Rivals, c.rival)
		}
		if mk := s.marketFor("UA", "XAA", "XBB", 900); mk.Measured || math.Abs(mk.Passengers-c.travellers) > 1e-6 {
			t.Errorf("on %s the market that no report counts has %.1f travellers (measured %v), want %.1f", dateName(c.day), mk.Passengers, mk.Measured, c.travellers)
		}
	}
}

// A carrier's plan of its costs, and the revenue of a year that its book
// opens with, are of the average day of its week. The test works both out
// from the schedule: each flight counts for the days of 7 on which it
// flies. The plan is the same on a Tuesday, when the flights of some days
// are off, as on a Wednesday. Before, each flight was in the plan and in
// the year as a flight of each day.
func TestTheCostPlanIsOfTheAverageDayOfTheWeek(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	var plans []costPlan
	for _, start := range []time.Time{tuesday, tuesday.AddDate(0, 0, 1)} {
		s := bootWorld(t, Options{Calendar: true, EconomyStart: start})
		code := s.Manifest.Carriers[0].Designator
		flights, each, year := 0.0, 0, 0.0
		for _, f := range s.Flights[code] {
			share := float64(f.DaysAWeek()) / 7
			year += share * float64(f.Seats) * 0.82 * float64(tariff.AverageFare(s.tariff, f.Carrier, f.From, f.To))
			if f.Operator == "" {
				flights += share
				each++
			}
		}
		p := s.costPlanOf(code)
		if math.Abs(p.flights-flights) > 1e-6 || flights >= float64(each) || p.seats <= 0 || p.seatMiles <= 0 {
			t.Fatalf("the plan of %s on a %s has %.3f flights; the schedule has %d, which are %.3f a day", code, start.Weekday(), p.flights, each, flights)
		}
		var opening int64
		s.withBook(code, func(b *growth.Book) { opening = b.Opening })
		if want := int64(year * 365 * 0.18); opening != want {
			t.Errorf("the book of %s opens with %d cents, want %d: 18 in 100 of a year of the average day", code, opening, want)
		}
		plans = append(plans, p)
	}
	if a, b := plans[0], plans[1]; a.flights != b.flights || a.seats != b.seats || a.seatMiles != b.seatMiles {
		t.Errorf("the plan of the Tuesday has %.3f flights and %.0f seat-miles, and the plan of the Wednesday %.3f and %.0f", a.flights, a.seatMiles, b.flights, b.seatMiles)
	}
}

// A traveller of today wants a trip that today's flights make, and goes
// home on a flight of the day of the return.
//
// Minneapolis has 4 flights, each on the days 13457. On a Tuesday no
// traveller of 3,000 wants a trip to or from Minneapolis: not on its own
// flights, and not over Chicago from Boston, where UA2 lands at 1100
// before UA33 leaves at 1300. Before, the trips were drawn from the
// flights of the week, and those travellers found no offer. On a
// Wednesday some want one.
//
// A traveller who flies UA31 to Minneapolis goes home on UA32 at 1000
// when the return is on a Wednesday. A return on a Tuesday has no way
// home. A traveller who flies UA11 to Denver goes home on UA12 at 1130
// on each day.
func TestATravellerWantsATripOfTheDay(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	on := func(day time.Time) *Sim {
		m := dayLines()
		s := dayWorld(m, day, dayplan.Options{Calm: true})
		s.tariff = tariff.FromManifest(m)
		s.commerce = &commerce{pair: map[string][]world.Flight{}}
		s.flightsByOrigin = map[string][]world.Flight{}
		for _, f := range m.Flights {
			s.commerce.pair[f.From+"/"+f.To] = append(s.commerce.pair[f.From+"/"+f.To], f)
			s.flightsByOrigin[f.From] = append(s.flightsByOrigin[f.From], f)
		}
		return s
	}
	toMinneapolis := func(s *Sim) (direct, over int) {
		rng := rand.New(rand.NewSource(7))
		for i := 0; i < 3000; i++ {
			switch o, d, _ := s.pickMarket(rng, []string{"UA"}); {
			case (o == "MSP" && d == "ORD") || (o == "ORD" && d == "MSP"):
				direct++
			case o == "MSP" || d == "MSP":
				over++
			}
		}
		return
	}
	if direct, over := toMinneapolis(on(tuesday)); direct != 0 || over != 0 {
		t.Errorf("on the Tuesday %d travellers want Minneapolis and %d a trip over Chicago to it, and no flight to it flies", direct, over)
	}
	if direct, over := toMinneapolis(on(tuesday.AddDate(0, 0, 1))); direct == 0 || over == 0 {
		t.Errorf("on the Wednesday %d travellers want Minneapolis and %d a trip over Chicago to it; want some of each", direct, over)
	}
	if direct, over := toMinneapolis(on(time.Time{})); direct == 0 || over == 0 {
		t.Errorf("with no calendar %d travellers want Minneapolis and %d a trip over Chicago to it; want some of each", direct, over)
	}

	s := on(tuesday)
	byNumber := map[string]world.Flight{}
	for _, f := range s.everyFlight() {
		byNumber[f.Number] = f
	}
	home := func(out string, on time.Time) string {
		back := s.returnOn(path{byNumber[out]}, on)
		if back == nil {
			return "none"
		}
		return back[0].Number
	}
	wire := s.BookingDate // a Tuesday of the calendar
	for _, c := range []struct {
		out  string
		days int
		want string
	}{{"0031", 1, "0032"}, {"0031", 7, "none"}, {"0031", 4, "none"}, {"0011", 7, "0012"}, {"0011", 1, "0012"}} {
		if got := home(c.out, wire.AddDate(0, 0, c.days)); got != c.want {
			t.Errorf("the way home from UA%s after %d days: %s, want %s", strings.TrimLeft(c.out, "0"), c.days, got, c.want)
		}
	}
	if got := s.returnOf(path{byNumber["0031"]}); len(got) != 1 || got[0].Number != "0032" {
		t.Errorf("the way home from UA31 on no day: %v", got)
	}
}

// The airport asks the world whether an arrival of the day is cancelled.
// A flight that lands after midnight left the day before. UA41 flies
// Denver to Chicago at 2200 on the days 13457 and lands at 0100. On a
// Tuesday the Monday's flight lands, and the plan of the Tuesday has UA41
// as off: it is not cancelled, and a party that connects off it has not
// missed its connection. Before, the plan's fate of a flight that is off
// answered, and each such party was a missed connection with its
// compensation. A flight of today that the plan cancels is cancelled.
func TestAFlightThatIsOffIsNotACancelledArrival(t *testing.T) {
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	m := dayLines()
	late := world.Flight{Carrier: "UA", Number: "0041", From: "DEN", To: "ORD", DepMin: 1320, ArrMin: 1500, BlockMin: 180, Tail: "N5", Equipment: "738", Seats: 160, KM: 1400, Days: "13457"}
	m.Flights = append(m.Flights, late)
	s := dayWorld(m, tuesday, dayplan.Options{Calm: true})
	day := s.BookingDate
	if fate := s.fate.Of(late); !fate.Off || !fate.Cancelled {
		t.Fatalf("UA41 on the Tuesday has the fate %+v", fate)
	}
	if s.inboundCancelled(late, day) {
		t.Error("the arrival of the Monday's UA41 is cancelled on the Tuesday, when UA41 is off")
	}
	if dep, arr := s.departureDelay(late, day), s.inboundDelay(late, day); dep != 0 || arr != 0 {
		t.Errorf("the Monday's UA41 is %d minutes late out and %d in", dep, arr)
	}
	daily := m.Flights[0]
	if s.inboundCancelled(daily, day) {
		t.Error("UA1 is cancelled on a calm day")
	}
	s.fate.Update(daily, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason = true, "cancelled by operations" })
	if !s.inboundCancelled(daily, day) {
		t.Error("UA1, which the plan cancels, is not a cancelled arrival")
	}
}
