package sim

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A carrier that closes its day alone is ranked against the last closed
// day of each other carrier.
//
// BB closes a day with 20 flights flown, each on time, and 1,000 of
// revenue on 10 seats: 100 a seat. AA's last closed day has 3,000 on 10
// seats. The world has 4,000 on 20 seats, 200 a seat, so BB is at half of
// the world: its score is 50 for its punctuality, 50 for its completion,
// and 50 times -0.5 for its revenue, which is 75. Ranked alone it has
// 100. AA's kept day is not ranked again.
func TestACarrierThatClosesAloneIsRankedAgainstTheWorld(t *testing.T) {
	card := func(code string, revenue int64) airline.Scorecard {
		return airline.Scorecard{Carrier: code, Flights: 20, Flown: 20, OTP: 1, Revenue: revenue, Seats: 10}
	}
	s := &Sim{}
	s.od.closed = map[string]airline.Scorecard{"AA": card("AA", 3000)}
	rows := s.rankClosed([]airline.CarrierInfo{{Code: "BB", Score: card("BB", 1000)}}, true)
	if len(rows) != 1 || rows[0].Code != "BB" || rows[0].Score.Score != 75 {
		t.Errorf("BB, which closes alone, is ranked as %+v; want 1 row of BB with the score 75", rows)
	}
	if got := s.od.closed["BB"].Score; got != 75 {
		t.Errorf("the kept day of BB has the score %v; want 75", got)
	}
	if got := s.od.closed["AA"].Score; got != 0 {
		t.Errorf("the kept day of AA has the score %v after BB closed; want it as it was, 0", got)
	}
	// When each carrier closes at 1 time, they are the world: AA is at
	// 1.5 times the world and has 125, and BB has 75.
	s = &Sim{}
	rows = s.rankClosed([]airline.CarrierInfo{{Code: "AA", Score: card("AA", 3000)}, {Code: "BB", Score: card("BB", 1000)}}, false)
	if len(rows) != 2 || rows[0].Score.Score != 125 || rows[1].Score.Score != 75 {
		t.Errorf("AA and BB, which close together, are ranked as %+v; want 125 and 75", rows)
	}
}

// The flights that are cancelled's passengers are offered the flights of
// the carrier that have not closed at the carrier's own minute.
//
// At 05:00 UTC the carrier is at minute 1,740 of its day. Its flights from
// the hub leave at minutes 570, 1,260 and 1,920. A passenger of the first
// is offered the flight at minute 1,920, whose counter closes at minute
// 1,875, and not the flight at minute 1,260, which has left. By the minute
// of the UTC day, 300, each of the 2 had still to leave.
func TestTheAlternativesAfterACancellationAreOfTheCarriersMinute(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	s := bootEarly(ctx, t)
	date := s.dateOf("BB")
	dead := pnr.Segment{Ref: 1, Type: pnr.SegmentAir, Carrier: "BB", FlightNum: "0001", Class: "Y", Depart: date,
		WireDate: strings.ToUpper(date.Format("02Jan")), DepartTime: hhmm(570), Board: "XBH", Off: "XBS", Status: "HK", Seats: 1}
	cands, err := s.alternatives(ctx, dead)
	if err != nil {
		t.Fatal(err)
	}
	today := map[string]bool{}
	for _, c := range cands {
		if c.Depart.Equal(date) {
			today[c.FlightNum] = true
		}
	}
	if !today["0006"] || today["0003"] || today["0001"] {
		t.Errorf("the flights of today that a passenger of flight 0001 is offered: %v; want flight 0006, and not flight 0003, which has left", today)
	}
}

// A flight that is in the air when a carrier's day begins lands at its own
// time, whether it is of that carrier or of another.
//
// The world has BB, whose day begins at 09:00 UTC (minute 540), and AA,
// whose day begins at 00:00 UTC. A flight of AA leaves at minute 500 and
// lands at minute 620, and BB's flight 0006 leaves at 08:00 UTC and lands
// at 09:40 UTC: both are in the air at 09:00 UTC, when the day of BB
// turns. At 09:20 UTC both are in the air, and at 10:30 UTC both have
// landed.
//
// At 09:20 UTC the airport has each of the 2 flights with its passengers
// on board. The book of AA has each passenger of its flight. The book of
// BB was written again at 09:00 UTC: the bookings of the passengers of
// flight 0006 went with the day that ended.
func TestAFlightInTheAirWhenADayBegins(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	m := earlyWorld()
	for j, iata := range []string{"XAH", "XAS"} {
		m.Airports = append(m.Airports, world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: 50, Lon: 30 + float64(j)*5, TZ: "Etc/UTC"})
	}
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "AA", Name: "AA Airways", Country: "Testland", ICAO: "AAX", Hub: "XAH",
		TTYAddress: "XAHRMAA", Format: "typeb", Transport: "tcp", Routes: 2})
	m.Flights = append(m.Flights,
		world.Flight{Carrier: "AA", Number: "0001", From: "XAH", To: "XAS", DepMin: 500, ArrMin: 620, BlockMin: 120, Equipment: "320", Seats: 100, KM: 800, Tail: "NAA1"},
		world.Flight{Carrier: "AA", Number: "0002", From: "XAS", To: "XAH", DepMin: 800, ArrMin: 920, BlockMin: 120, Equipment: "320", Seats: 100, KM: 800, Tail: "NAA1"})
	s := bootEarlyWith(ctx, t, m, false)
	// The world starts at 04:40 UTC: the name list of BB's flight 0006 is
	// due at 05:00 UTC.
	atMinute(s, 280)
	day := s.BookingDate
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	flight := func(code, number string) world.Flight {
		for _, f := range s.timetable(code) {
			if f.Number == number {
				return f
			}
		}
		t.Fatalf("no flight %s%s", code, number)
		return world.Flight{}
	}
	other, own := flight("AA", "0001"), flight("BB", "0006")
	inBook := func(code string, fl *dcs.Flight) (names, kept int) {
		for _, p := range fl.Passengers {
			// A passenger who came to the airport with no booking has
			// no record in a book, on each day. Until 31 December 2026
			// the test counted such a passenger, and failed on a date
			// on which the flight of AA had 1.
			if p.Locator == "" {
				continue
			}
			names++
			if _, err := s.Tenants[code].Store.GetPNR(ctx, p.Locator); err == nil {
				kept++
			}
		}
		return names, kept
	}
	record := func(f world.Flight) (*dcs.Flight, error) {
		return s.Tenants[f.Carrier].DCS.Flight(dcs.Key{Flight: f.Carrier + f.Number, Date: strings.ToUpper(s.dateOf(f.Carrier).Format("02Jan")), Board: f.From})
	}
	sky := s.aloftAt(day, 280)
	prev := 280
	for cur := 290; cur <= 630; cur += 10 {
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
		_, otherUp := sky.air[dayplan.Key(other)]
		_, ownUp := sky.air[dayplan.Key(own)]
		switch cur {
		case 560:
			if !otherUp || !ownUp || s.dayOf("BB") != 0 {
				t.Fatalf("at 09:20 UTC, with BB in day %d: the flight of AA is in the air: %v, and flight 0006 of BB: %v; want both in the air, and BB in day 0", s.dayOf("BB"), otherUp, ownUp)
			}
			for _, f := range []world.Flight{other, own} {
				fl, err := record(f)
				if err != nil {
					t.Fatalf("at 09:20 UTC the airport does not have %s%s: %v", f.Carrier, f.Number, err)
				}
				names, kept := inBook(f.Carrier, fl)
				if c := fl.Counts(); c.Boarded == 0 || names == 0 {
					t.Fatalf("%s%s has %d names and %d on board", f.Carrier, f.Number, names, c.Boarded)
				}
				// The book of AA is as it was. The book of BB was written
				// again at 09:00 UTC: a locator of the flight in the air
				// that it has is of a booking of the new day, to which the
				// fill gave the same locator.
				if f.Carrier == "AA" && kept != names {
					t.Errorf("at 09:20 UTC the book of AA has %d of the %d passengers of its flight in the air; want each", kept, names)
				}
				t.Logf("at 09:20 UTC %s%s is in the air with %d names, and the book of its carrier has %d of their locators", f.Carrier, f.Number, names, kept)
			}
		case 630:
			if otherUp || ownUp {
				t.Errorf("at 10:30 UTC the flight of AA is in the air: %v, and flight 0006 of BB: %v; want both landed", otherUp, ownUp)
			}
		}
	}
}

// A carrier that is in the day before hears of the defects that the plan
// of that day finds.
//
// The carrier's day begins at 19:00 UTC (minute 1,140), and its first
// aircraft has a name that finds a defect on the first day between 07:00
// and 10:00 by the carrier's clock. That is from 02:00 to 05:00 UTC of the
// next UTC day, when the carrier is in the day before and reads the plan
// of that day. A person holds the carrier's seat. The loop flies the world
// from the day start to 12:00 by the carrier's clock, and the tape of the
// seat has the defect.
func TestACarrierInTheDayBeforeHearsOfItsDefects(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	first := ""
	for i := 100; i < 400000 && first == ""; i++ {
		if _, minute, ok := dayplan.Drawn(fmt.Sprintf("XX/N%d", i), 0); ok && minute >= 420 && minute <= 600 {
			first = fmt.Sprintf("N%d", i)
		}
	}
	if first == "" {
		t.Fatal("no aircraft finds a defect on day 0")
	}
	const start = 1140
	at := float64(start)
	s, err := Boot(ctx, shiftedWorld(start, "Etc/GMT-5", first), Options{GDSCount: 1, Warp: 600, clockAt: &at, Log: slog.New(&errorLines{})})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if _, _, err := s.Airline.Take("XX", "a person"); err != nil {
		t.Fatal(err)
	}
	day := s.BookingDate
	prev := start
	sky := s.aloftAt(day, prev)
	for local := 10; local <= 720; local += 10 {
		cur := (start + local) % 1440
		s.clock.Sync(time.Now(), float64(cur), 0)
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		atRest(t, s)
	}
	if !s.isBack("XX") || s.dayOf("XX") != 0 {
		t.Fatalf("at 12:00 by its clock the carrier is in day %d, in the day before the UTC day: %v; want day 0, and in the day before", s.dayOf("XX"), s.isBack("XX"))
	}
	told := 0
	for _, e := range s.Airline.Tape("XX") {
		if e.Kind == "incident" && strings.Contains(e.Text, first) && strings.Contains(e.Text, "is inoperative, found at") {
			told++
		}
	}
	if told != 1 {
		t.Errorf("the tape of the seat has the defect of %s %d times; want 1 time", first, told)
	}
}
