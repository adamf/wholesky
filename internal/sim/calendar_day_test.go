package sim

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/refdata"
	"github.com/adamf/wholesky/internal/revenue"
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
