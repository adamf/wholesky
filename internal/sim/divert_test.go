package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// nightSim is a world with no machine behind it, for a flight that a
// night rule sends to another airport. It is the world of the plan's own
// tests of the night: Santa Ana with its neighbours and Denver, in the
// United States. Santa Ana is 8 hours behind the plan's clock, and lets
// no late flight land from 2330 to 0700: from minute 450 to minute 900.
//
//	UA1  SNA-DEN  leaves at minute 300, N1
//	UA3  DEN-SNA  leaves at minute 240, at its gate at 400 (2240 local), N3
//	UA4  SNA-DEN  leaves at minute 930 (0730 local), N3
//	UA7  DEN-LGB  and, with ont, UA9 DEN-ONT: both land at minute 760
//
// UA3 has 142 passengers, and is late by the minutes given. The seat
// chose to fly it and to land at the nearest airport that is open. Long
// Beach has a night rule of its own. With ont that airport is Ontario, 49
// km from Santa Ana. With no Ontario it is Denver, 1,360 km away.
//
// The world has taxi times of its own (nightTaxi), so that the figures of
// the tests do not move with the record's table.
func nightSim(t *testing.T, ont bool, late int, hub ...string) (*Sim, map[string]world.Flight) {
	t.Helper()
	leg := func(n, from, to string, dep, arr int, tail string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Tail: tail, Equipment: "738", Seats: 160, KM: 1360}
	}
	m := &world.Manifest{
		Airports: []world.Airport{
			{IATA: "SNA", Country: "United States", Lat: 33.68, Lon: -117.87, TZ: "America/Los_Angeles"},
			{IATA: "LGB", Country: "United States", Lat: 33.82, Lon: -118.15, TZ: "America/Los_Angeles"},
			{IATA: "ONT", Country: "United States", Lat: 34.06, Lon: -117.60, TZ: "America/Los_Angeles"},
			{IATA: "DEN", Country: "United States", Lat: 39.86, Lon: -104.67, TZ: "America/Denver"},
		},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "DEN", Country: "United States"}},
		Flights: []world.Flight{
			leg("0001", "SNA", "DEN", 300, 420, "N1"),
			leg("0003", "DEN", "SNA", 240, 400, "N3"),
			leg("0004", "SNA", "DEN", 930, 1050, "N3"),
			leg("0007", "DEN", "LGB", 600, 760, "N7"),
		},
	}
	if ont {
		m.Flights = append(m.Flights, leg("0009", "DEN", "ONT", 600, 760, "N9"))
	}
	if len(hub) > 0 {
		m.Carriers[0].Hub = hub[0]
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	own := func(f world.Flight, _ time.Time) (int, int) {
		if f.Number == "0003" {
			return late, late
		}
		return 0, 0
	}
	s := &Sim{Manifest: m, BookingDate: day, clock: &simClock{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Flights: map[string][]world.Flight{"UA": m.Flights}, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		airports: map[string]world.Airport{}, Airline: airline.New(time.Second),
		revenueFeed: map[string]int64{}, seatsFeed: map[string]int{}, accountFeed: map[string]revenue.Account{"UA": {}},
		fate: dayplan.BuildWith(m, day, own, dayplan.Options{Calm: true, Taxi: nightTaxi})}
	by := map[string]world.Flight{}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	for _, f := range m.Flights {
		by[f.Number] = f
		s.revenueFeed[revenue.Key(f.Carrier, f.Number, f.From)] = 0
		s.seatsFeed[revenue.Key(f.Carrier, f.Number, f.From)] = 0
	}
	s.seatsFeed[revenue.Key("UA", "0003", "DEN")] = 142
	s.fate.Update(by["0003"], func(pf *dayplan.Flight) { pf.CurfewChoice = dayplan.CurfewDivert })
	s.fate.Surface(m, -1)
	return s, by
}

// The passengers of a flight that lands at another airport go to their
// own by road when the 2 are within 150 km. UA3 is 55 minutes late: it
// would land at Santa Ana at 2330 local, and lands at Ontario. It is at
// its gate there at minute 455.
//
// Ontario is 49 km from Santa Ana. The coaches leave 60 minutes later,
// and make 50 km in an hour: 49 km take 58.8 minutes, which is 59. The
// 142 passengers are at Santa Ana at minute 574, 174 minutes after the
// flight's time. A coach seat costs 25 cents a kilometre: 1,225 cents for
// each passenger, 173,950 for the 142. United States law owes a meal for
// a wait of 3 hours, and 174 minutes are fewer: nothing is owed.
//
// A passenger who was to connect at Santa Ana is 174 minutes late for the
// connection, and not the flight's 55.
//
// 61 minutes late, the flight is at its gate at minute 461 and the
// passengers are at Santa Ana at 580, 180 minutes late: each is owed a
// meal of 1,500 cents, 213,000 for the 142.
func TestThePassengersOfAFlightThatLandsAtAnotherAirportGoByRoad(t *testing.T) {
	s, by := nightSim(t, true, 55)
	f := by["0003"]
	fate := s.fate.Of(f)
	if fate.Divert != "ONT" || fate.Cancelled {
		t.Fatalf("UA3 lands at %q, want ONT: %+v", fate.Divert, fate)
	}
	how, landed, there, km, ok := s.carriedOn(f, fate)
	if !ok || how != byRoad || landed != 455 || there != 574 || km != 49 {
		t.Fatalf("the passengers of UA3 go by %q, the flight is in at minute %d, they are there at %d, over %d km (%v)\nwant the road, 455, 574 and 49", how, landed, there, km, ok)
	}
	for pos, where := range map[float64]string{454: "on the flight", 455: "on the road from ONT to SNA", 573: "on the road from ONT to SNA", 574: "at SNA"} {
		if d := s.diversionOf(f, fate, 142, pos); d.Where != where {
			t.Errorf("at minute %v the passengers are %q, want %q", pos, d.Where, where)
		}
	}
	d := s.diversionOf(f, fate, 142, 500)
	if d.Flight != "UA0003" || d.Board != "DEN" || d.At != "ONT" || d.To != "SNA" || d.Landed != "0735" || d.There != "0934" || d.Late != 174 || d.Passengers != 142 || d.Cost != 173950 || d.Owed != 0 {
		t.Errorf("the diversion of UA3 is %+v\nwant 142 passengers at SNA at 0934, 174 minutes late, for 173950 cents and nothing owed", d)
	}
	if want := "lands at ONT at 0735. Its 142 passengers go the 49 km to SNA by road and are there at 0934, 174 minutes late. They are on the road from ONT to SNA. The way on costs $1739.50, and the law owes them $0.00"; d.Text != want {
		t.Errorf("the diversion in words is\n  %q\nwant\n  %q", d.Text, want)
	}
	if got := s.inboundDelay(f, s.BookingDate); got != 174 {
		t.Errorf("a passenger who connects off UA3 is %d minutes late, want 174", got)
	}
	if got := s.inboundDelay(by["0001"], s.BookingDate); got != 0 {
		t.Errorf("a passenger who connects off UA1, which lands at its own airport, is %d minutes late, want 0", got)
	}
	// The board and the operations centre.
	w := seatWorld{s}
	s.clock.Sync(time.Now(), 500, 0)
	for _, st := range w.Flights("UA") {
		switch {
		case st.Flight == "UA0003" && (st.Diversion == nil || st.Diversion.Text != d.Text || st.Divert != "ONT"):
			t.Errorf("the board has UA3 with the diversion %+v, want %q", st.Diversion, d.Text)
		case st.Flight != "UA0003" && st.Diversion != nil:
			t.Errorf("the board has a diversion for %s, which lands at its own airport", st.Flight)
		}
	}
	if list := w.diversions("UA", 500); len(list) != 1 || list[0].Flight != "UA0003" || list[0].Passengers != 142 || list[0].Where != "on the road from ONT to SNA" {
		t.Errorf("the operations centre's list is %+v, want UA3 with its 142 passengers on the road", list)
	}
	// The scorecard has the cost from the minute at which the flight is at
	// its gate.
	if sc := w.scoreAt("UA", 454); sc.Costs[costDiversions] != 0 {
		t.Errorf("at minute 454 the scorecard has %d cents for diversions, want none before the flight is in", sc.Costs[costDiversions])
	}
	if sc := w.scoreAt("UA", 455); sc.Costs[costDiversions] != 173950 || sc.Costs["passenger rights"] != 0 {
		t.Errorf("at minute 455 the scorecard has %d cents for diversions and %d owed, want 173950 and 0", sc.Costs[costDiversions], sc.Costs["passenger rights"])
	}

	s, by = nightSim(t, true, 61)
	f = by["0003"]
	if d := s.diversionOf(f, s.fate.Of(f), 142, 600); d.Late != 180 || d.Owed != 213000 || d.Cost != 173950 {
		t.Errorf("61 minutes late: %+v\nwant 180 minutes late at SNA, 213000 cents owed and 173950 for the road", d)
	}
	// Under Regulation 261 a passenger who is 180 minutes late at the
	// airport of the ticket is owed EUR 250 for a flight of 1,360 km,
	// which is 27,000 cents, and a meal: 28,500 for each, and 4,047,000
	// for the 142. The same airports and the carrier are given to Germany.
	for k, a := range s.airports {
		a.Country = "Germany"
		s.airports[k] = a
	}
	german := s.carriers["UA"]
	german.Country = "Germany"
	s.carriers["UA"] = german
	if d := s.diversionOf(f, s.fate.Of(f), 142, 600); d.Owed != 4047000 {
		t.Errorf("under Regulation 261 the 142 passengers are owed %d cents, want 4047000", d.Owed)
	}
	// A flight that is itself 200 minutes late is at its gate at minute
	// 600, and its passengers are at Santa Ana at 719, 319 minutes late.
	// The law owes each a meal, once: for the time at which the passenger
	// arrives, and not also for the flight's own 200 minutes.
	s, by = nightSim(t, true, 200)
	if got := s.fate.Of(by["0003"]); got.Divert != "ONT" || got.ArrDelay != 200 {
		t.Fatalf("UA3 200 minutes late: %+v, want it at ONT", got)
	}
	if sc := (seatWorld{s}).scoreAt("UA", 600); sc.Costs[costDiversions] != 173950 || sc.Costs["passenger rights"] != 213000 {
		t.Errorf("200 minutes late: the scorecard has %d cents for diversions and %d owed, want 173950 and 213000", sc.Costs[costDiversions], sc.Costs["passenger rights"])
	}
}

// The passengers are flown on when the 2 airports are further apart than
// 150 km. With no Ontario the nearest airport that is open is Denver,
// 1,360 km from Santa Ana: UA3 goes back there, and is at its gate at
// minute 455. Santa Ana opens at 0700 local, minute 900. A flight from
// Denver takes 160 minutes, and could be there 30 minutes after that, at
// minute 645: the airport is closed then, and the flight lands at 900.
// The passengers are 500 minutes late.
//
// Each costs 30,000 cents, the estimate for a passenger who is moved to
// another flight: 4,260,000 for the 142. Each waited a night and more
// than 3 hours: the law owes a hotel of 15,000 cents and a meal of 1,500,
// 2,343,000 for the 142.
func TestThePassengersAreFlownOnWhenTheAirportsAreFarApart(t *testing.T) {
	s, by := nightSim(t, false, 55)
	f := by["0003"]
	fate := s.fate.Of(f)
	if fate.Divert != "DEN" {
		t.Fatalf("UA3 lands at %q, want DEN: %+v", fate.Divert, fate)
	}
	d := s.diversionOf(f, fate, 142, 500)
	if d.How != flownOn || d.KM != 1360 || d.Landed != "0735" || d.There != "1500" || d.Late != 500 || d.Cost != 4260000 || d.Owed != 2343000 || d.Where != "at DEN, until SNA opens" {
		t.Errorf("the diversion of UA3 is %+v\nwant the passengers flown on, at SNA at 1500, 500 minutes late, for 4260000 cents and 2343000 owed", d)
	}
	if want := "lands at DEN at 0735. Its 142 passengers are flown the 1360 km to SNA when it opens and are there at 1500, 500 minutes late. They are at DEN, until SNA opens. The way on costs $42600.00, and the law owes them $23430.00"; d.Text != want {
		t.Errorf("the diversion in words is\n  %q\nwant\n  %q", d.Text, want)
	}
	if got := s.inboundDelay(f, s.BookingDate); got != 500 {
		t.Errorf("a passenger who connects off UA3 is %d minutes late, want 500", got)
	}
}

// The road is for airports that are 150 km apart or nearer. AAA is on
// the equator, BBB is 150 km north of it and CCC 151 km. A flight to AAA
// is at its gate at minute 600 at the other airport, and neither has a
// night rule.
//
// From BBB the passengers go by road: 60 minutes, and 150 km in 180. They
// are at AAA at minute 840. From CCC they are flown on. A ferry over 151
// km takes 36 minutes, the flight leaves 30 minutes after the aircraft
// came in, and they are at AAA at minute 666.
//
// A cancelled flight lands nowhere, and has no passengers to carry on.
func TestTheRoadIsForAirportsWithin150Kilometres(t *testing.T) {
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "AAA"}, {IATA: "BBB", Lat: 1.3489}, {IATA: "CCC", Lat: 1.358}, {IATA: "ZZZ", Lat: -20}},
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ZZZ"}},
		Flights: []world.Flight{
			{Carrier: "UA", Number: "0001", From: "ZZZ", To: "AAA", DepMin: 400, ArrMin: 600, BlockMin: 200},
			{Carrier: "UA", Number: "0002", From: "ZZZ", To: "AAA", DepMin: 400, ArrMin: 600, BlockMin: 200},
			{Carrier: "UA", Number: "0003", From: "ZZZ", To: "AAA", DepMin: 400, ArrMin: 600, BlockMin: 200},
		},
	}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{Manifest: m, BookingDate: day, airports: map[string]world.Airport{},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, NoAirports: true})}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	s.fate.Update(m.Flights[0], func(pf *dayplan.Flight) { pf.Divert = "BBB" })
	s.fate.Update(m.Flights[1], func(pf *dayplan.Flight) { pf.Divert = "CCC" })
	s.fate.Update(m.Flights[2], func(pf *dayplan.Flight) { pf.Divert, pf.Cancelled = "BBB", true })
	how, landed, there, km, ok := s.carriedOn(m.Flights[0], s.fate.Of(m.Flights[0]))
	if !ok || how != byRoad || landed != 600 || there != 840 || km != 150 {
		t.Errorf("from 150 km: %q, in at %d, there at %d, %d km (%v)\nwant the road, 600, 840 and 150", how, landed, there, km, ok)
	}
	how, landed, there, km, ok = s.carriedOn(m.Flights[1], s.fate.Of(m.Flights[1]))
	if !ok || how != flownOn || landed != 600 || there != 666 || km != 151 {
		t.Errorf("from 151 km: %q, in at %d, there at %d, %d km (%v)\nwant flown on, 600, 666 and 151", how, landed, there, km, ok)
	}
	if _, _, _, _, ok := s.carriedOn(m.Flights[2], s.fate.Of(m.Flights[2])); ok {
		t.Error("a cancelled flight has passengers to carry on")
	}
	if d := s.diversionOf(m.Flights[2], s.fate.Of(m.Flights[2]), 10, 700); d != nil {
		t.Errorf("a cancelled flight has the diversion %+v", d)
	}
}

// A ferry lands at an airport with a night rule when that airport opens.
// UA3 landed at Ontario, and its aircraft N3 is there. UA4 leaves Santa
// Ana at minute 930 and has no aircraft. At minute 500 the seat ferries
// N3 to Santa Ana for it.
//
// No crew is at Ontario, and pilots from Denver ride UA9, which lands at
// minute 760. A ferry of 49 km takes 28 minutes. Santa Ana opens at
// minute 900, 0700 local: the ferry leaves at 872 and lands at 900. By
// the lever's 45 minutes of notice alone it would land at minute 818,
// 0538 local, at a closed airport.
func TestAFerryLandsWhenTheAirportOpens(t *testing.T) {
	s, by := nightSim(t, true, 55)
	s.clock.Sync(time.Now(), 500, 0)
	ua4 := by["0004"]
	if a := s.fate.Of(ua4); !a.NoAircraft() || a.Reason != "no aircraft: N3 is at ONT" {
		t.Fatalf("UA4 after UA3 landed at Ontario: %+v", a)
	}
	res, err := s.ferryTail("UA", "N3", "SNA", &ua4, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res, "N3 flies ONT-SNA empty") || !strings.Contains(res, ": off 1432, in 1500.") {
		t.Errorf("the lever answers %q\nwant the ferry off at 1432 and in at 1500, when Santa Ana opens", res)
	}
	fe := s.fate.Ferries("UA")
	if len(fe) != 1 || fe[0].Failed != "" || fe[0].Out != 872 || fe[0].In != 900 {
		t.Errorf("the day's ferries are %+v, want 1 that leaves at minute 872 and lands at 900", fe)
	}
	// A ferry to an airport with no night rule waits for no opening. To
	// Denver it leaves when its pilots are there, 30 minutes after UA9
	// lands: at minute 790.
	s, _ = nightSim(t, true, 55)
	s.clock.Sync(time.Now(), 500, 0)
	if _, err := s.ferryTail("UA", "N3", "DEN", nil, 0); err != nil {
		t.Fatal(err)
	}
	if fe := s.fate.Ferries("UA"); len(fe) != 1 || fe[0].Failed != "" || fe[0].Out != 790 {
		t.Errorf("the ferry to Denver is %+v, want it to leave at minute 790", fe)
	}
}

// The desk sends the aircraft of a diverted flight to where its line
// begins. N3 is at Ontario at minute 500, and its line begins at Denver.
// The desk was asked about UA4, the leg that N3 cannot reach, and left
// it. Nobody runs the carrier: the desk ferries N3 to Denver. Pilots from
// Denver ride UA9, which lands at Ontario at minute 760, and the ferry
// leaves 30 minutes later.
func TestTheDeskSendsTheAircraftOfADivertedFlightHome(t *testing.T) {
	s, by := nightSim(t, true, 55)
	s.clock.Sync(time.Now(), 500, 0)
	s.askedAircraft.Store(dayplan.Key(by["0004"]), true)
	s.sendHome(context.Background(), "UA")
	desksIdle(t, s)
	fe := s.fate.Ferries("UA")
	if len(fe) != 1 || fe[0].Aircraft != "N3" || fe[0].From != "ONT" || fe[0].To != "DEN" || fe[0].Failed != "" || fe[0].Out != 790 {
		t.Errorf("the day's ferries are %+v, want N3 from ONT to DEN, off at minute 790", fe)
	}
}

// The world says where the passengers go when the flight is at its gate
// at the other airport. The world is the one of the routings, on real
// sockets. BA0200 leaves XAA at 1030 for the hub XHB, and is in at 1130.
// 4 passengers are in BA's book for it, and the ledger has 6 more who are
// not: the passengers of a diversion are those that the door counted.
//
// The flight is in the air when the plan has it land at XCC, 671 km from
// XHB. No airport of this world has a night rule: the passengers are
// flown on, a ferry takes 75 minutes, and they are at XHB at 1315, 105
// minutes late. Each costs 30,000 cents. The carrier's tape has the
// line, the carrier sends 1 diversion message, and the operations centre
// lists the flight.
func TestTheTapeSaysWhereThePassengersOfADivertedFlightGo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, day, f := s.Tenants["BA"], s.BookingDate, by["BA0200"]
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{preDay(1, "ABOARD", 4, day, "ota", f)}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := ba.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	s.Ledger.Load(priced(preDay(2, "LEDGER", 6, day, "ota", f), 15000))
	if !listed(ctx, t, ba, f, day) {
		t.Fatal("departure control never opened BA0200")
	}
	sky := s.aloftAt(day, 540)
	fly := func(from, to int) {
		t.Helper()
		desksIdle(t, s)
		s.clock.Sync(time.Now(), float64(to), 0)
		s.flyFlights(ctx, day, from, to, sky)
		desksIdle(t, s)
	}
	fly(540, 640)
	if sky.air[dayplan.Key(f)] == nil {
		t.Fatal("BA0200 did not leave at 1030")
	}
	s.fate.Update(f, func(pf *dayplan.Flight) { pf.Divert, pf.CurfewAt = "XCC", "XHB" })
	// A flight that a night rule sends away has no hold to leave: the
	// carrier sends the message when the flight is at its gate, and not
	// at 1100.
	fly(640, 660)
	if msgs, err := ba.Store.ListMessages(ctx, store.MessageFilter{Limit: 10000}); err != nil {
		t.Fatal(err)
	} else {
		for _, m := range msgs {
			if m.Kind == "DIV" {
				t.Error("BA sent a diversion message at 1100, before the flight is at its gate")
			}
		}
	}
	fly(660, 700)
	if sky.air[dayplan.Key(f)] != nil {
		t.Fatal("BA0200 is still in the air at 1140")
	}
	n, ok := ba.Carried(f, day)
	if !ok || n == 0 || n > 4 {
		t.Fatalf("the door of BA0200 counted %d passengers (%v), want those of the 4 who came", n, ok)
	}
	want := fmt.Sprintf("BA200 XAA-XHB lands at XCC at 1130. Its %d passengers are flown the 671 km to XHB when it opens and are there at 1315, 105 minutes late. They are at XCC, until XHB opens. The way on costs $%d.00, and the law owes them $0.00", n, 300*n)
	said := false
	var lines []string
	for _, ev := range s.Airline.Tape("BA") {
		said = said || ev.Text == want
		lines = append(lines, ev.Text)
	}
	if !said {
		t.Errorf("the carrier's tape has no line for the passengers of BA0200:\n  %s\nwant\n  %s", strings.Join(lines, "\n  "), want)
	}
	msgs, err := ba.Store.ListMessages(ctx, store.MessageFilter{Limit: 10000})
	if err != nil {
		t.Fatal(err)
	}
	sent := 0
	for _, m := range msgs {
		if m.Kind == "DIV" {
			sent++
		}
	}
	if sent != 1 {
		t.Errorf("BA sent %d diversion messages, want 1", sent)
	}
	// The operations centre, through the world's own server.
	mux := http.NewServeMux()
	s.airlineSrv.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/carrier/BA/noc", nil))
	var view struct {
		Diversions []airline.Diversion `json:"diversions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("GET /carrier/BA/noc: %d %v", rec.Code, err)
	}
	if len(view.Diversions) != 1 || view.Diversions[0].Flight != "BA0200" || view.Diversions[0].Passengers != n || view.Diversions[0].Cost != int64(n)*30000 || view.Diversions[0].Where != "at XCC, until XHB opens" {
		t.Errorf("the operations centre lists %+v\nwant BA0200 with its %d passengers at XCC", view.Diversions, n)
	}
	if sc := (seatWorld{s}).scoreAt("BA", 700); sc.Costs[costDiversions] != int64(n)*30000 {
		t.Errorf("the scorecard has %d cents for diversions, want %d", sc.Costs[costDiversions], int64(n)*30000)
	}
}

// An airport with a night rule opens to a late landing when its ban
// ends. Santa Ana is 8 hours behind the day's clock, lets no flight land
// from 2300 to 0700, and gives a late flight 30 minutes more.
//
// Minute 449 is 2329 local, and a late flight can land. Minute 450 is
// 2330: the airport is closed for the 450 minutes to 0700. At minute 455
// it is closed for 445, and at minute 899 for 1. Minute 900 is 0700, and
// it is open. Denver has no night rule. An airport whose clock the world
// does not know is taken as open: minute 60 is 0100 by the day's clock,
// and Santa Ana with no clock is not closed then.
func TestWhenAnAirportOpensToALanding(t *testing.T) {
	s, _ := nightSim(t, true, 0)
	for minute, want := range map[int]int{449: 0, 450: 450, 455: 445, 899: 1, 900: 0} {
		if got := s.opensIn("SNA", minute); got != want {
			t.Errorf("at minute %d Santa Ana opens to a landing in %d minutes, want %d", minute, got, want)
		}
	}
	if got := s.opensIn("DEN", 455); got != 0 {
		t.Errorf("Denver opens in %d minutes, want 0: it has no night rule", got)
	}
	a := s.airports["SNA"]
	a.TZ = ""
	s.airports["SNA"] = a
	if got := s.opensIn("SNA", 60); got != 0 {
		t.Errorf("Santa Ana with no clock opens in %d minutes at minute 60, want 0", got)
	}
	a.TZ = "Nowhere/None"
	s.airports["SNA"] = a
	if got := s.opensIn("SNA", 455); got != 0 {
		t.Errorf("Santa Ana with a clock that the machine does not know opens in %d minutes, want 0", got)
	}
}

// The desk's own recovery flies no ferry that would land while a night
// rule closes the airport. The world is nightSim with the carrier's hub
// at Ontario, so reserve pilots are there 90 minutes after a call. N3 is
// at Ontario, and UA4 leaves Santa Ana at minute 930 with no aircraft. A
// ferry takes 28 minutes, and the desk's ferry leaves 45 minutes from the
// present.
//
// At minute 780 the ferry would land at minute 853, 0613 local, and Santa
// Ana opens at 0700: the desk flies none, and UA4 stays cancelled. At
// minute 830 it would land at 903. The desk ferries N3: the pilots are
// there at minute 920, the ferry lands at 948, and UA4 leaves at 978, 48
// minutes late.
func TestTheDeskFliesNoFerryIntoTheNight(t *testing.T) {
	s, by := nightSim(t, true, 55, "ONT")
	ua4 := by["0004"]
	s.clock.Sync(time.Now(), 780, 0)
	if res := s.deskRecovers(ua4); res != "the desk found no way to give UA4 SNA-DEN an aircraft: the legs stay cancelled" {
		t.Errorf("at minute 780 the desk says %q, want that it found no way", res)
	}
	if fe := s.fate.Ferries("UA"); len(fe) != 0 || !s.fate.Of(ua4).NoAircraft() {
		t.Errorf("at minute 780 the day has the ferries %+v and UA4 as %+v, want no ferry and no aircraft", fe, s.fate.Of(ua4))
	}
	s.clock.Sync(time.Now(), 830, 0)
	res := s.deskRecovers(ua4)
	fe := s.fate.Ferries("UA")
	if len(fe) != 1 || fe[0].From != "ONT" || fe[0].To != "SNA" || fe[0].Failed != "" || fe[0].Out != 920 || fe[0].In != 948 {
		t.Fatalf("at minute 830 the desk says %q and the ferries are %+v\nwant N3 from ONT to SNA, off at 920 and in at 948", res, fe)
	}
	if a := s.fate.Of(ua4); a.Cancelled || a.DepDelay != 48 {
		t.Errorf("UA4 after the ferry: %+v, want it to leave 48 minutes late", a)
	}
}

// nightTaxi is the taxi times of the tests of the night, as the plan's own
// tests of the night have them: 21 minutes out and 9 in at Denver, and 11
// out and 5 in at Santa Ana, Long Beach and Ontario. Another airport has
// its published times.
func nightTaxi(iata string, perDay int) (out, in int) {
	switch iata {
	case "DEN":
		return 21, 9
	case "SNA", "LGB", "ONT":
		return 11, 5
	}
	return airport.Taxi(iata, perDay)
}
