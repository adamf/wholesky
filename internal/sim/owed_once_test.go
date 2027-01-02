package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/atfm"
	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/mvt"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// A passenger is owed 1 time (docs/laws.md, C4). The law owes a passenger
// with 1 booking of 2 flights by the delay at the final destination of
// the booking, and a passenger whose booking ends where a late flight
// lands by that flight's delay.
//
// 3 carriers have the same 3 flights, each in the airports of its own
// law. Flight 0100 leaves at 08:00 and lands at the hub at 09:00. Flight
// 0200 leaves the hub at 10:30, and flight 0202 leaves it for the same
// airport at 17:10, which is 400 minutes later. 40 passengers are booked
// on 0100. 0200 has 60 bookings, and each fifth booking is a party of 2:
// 72 passengers. Flight 0100 is 180 minutes late for a cause of the
// carrier's own, and lands at 12:00. The counter of 0200 counts M of its
// 72 passengers as connecting off 0100, and each of them misses 0200.
// They are at the final destination 400 minutes late, on 0202.
//
// What each passenger is owed, in cents:
//
//	the law            by the delay of 0100          by the 400 minutes at the final destination
//	Regulation 261     EUR 250 for 430 km, 27,000    EUR 400 for a booking of more than 1,500 km
//	                   a meal, 1,500: 28,500         in the Community, 43,200; a meal: 44,700
//	Canada             CAD 400 for 3 hours, 29,200   CAD 700 for 6 hours, 51,100
//	                   a meal, 1,500: 30,700         a meal: 52,600
//	United States      a meal, 1,500                 a meal, 1,500
//
// The line "passenger rights" is (40 - M) passengers by the delay of
// 0100 and M passengers by the delay at the final destination:
//
//	Regulation 261, M = 17   23 * 28,500 + 17 * 44,700 = 1,415,400
//	Canada, M = 14           26 * 30,700 + 14 * 52,600 = 1,534,600
//	United States, M = 5     35 *  1,500 +  5 *  1,500 =    60,000
//
// Before 1 January 2027 the first sum had each of the 40 passengers, and
// the M passengers were owed 2 times: 1,899,900, 1,964,400 and 67,500.
//
// A flight that lands at another airport is late at its own airport by
// the time of the way on. The Canadian 0100 is 60 minutes late at an
// airport 50 km from the hub: the coaches leave 60 minutes later and take
// 60 minutes, and the passengers are at the hub 180 minutes late. The way
// on is for each of the 40, at 1,250 cents: 50,000. The line "passenger
// rights" is the same 1,534,600.
func TestAPassengerWhoMissesAConnectionIsOwedOnce(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	airport := func(iata, country string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: country, Lat: lat, Lon: lon, TZ: "UTC"}
	}
	carrier := func(code, country, hub string) world.Carrier {
		return world.Carrier{Designator: code, Name: code + " Airways", Country: country, ICAO: code + "X", Hub: hub, TTYAddress: hub + "RM" + code, Format: "typeb", Transport: "tcp"}
	}
	leg := func(code, number, from, to string, dep, block, km, seats int) world.Flight {
		return world.Flight{Carrier: code, Number: number, From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block, Seats: seats, KM: km}
	}
	// The aircraft of 0100 flies 0050 and 0060 before it: out to the hub
	// at 03:00 and back at 05:30.
	three := func(code, from, hub, to string, km1, km2 int) []world.Flight {
		line := []world.Flight{leg(code, "0050", from, hub, 180, 60, km1, 60), leg(code, "0060", hub, from, 330, 60, km1, 60), leg(code, "0100", from, hub, 480, 60, km1, 60)}
		for i := range line {
			line[i].Tail = "T" + code
		}
		// 0204 goes back from the hub at 13:30, 270 minutes after 0100 is
		// to land: a passenger off 0100, which lands at 12:00, makes it.
		return append(line, leg(code, "0200", hub, to, 630, 200, km2, 80), leg(code, "0202", hub, to, 1030, 200, km2, 80), leg(code, "0204", hub, from, 810, 60, km1, 80))
	}
	m := &world.Manifest{
		Airports: []world.Airport{
			airport("XGA", "Germany", 53.6, 10.0), airport("XGH", "Germany", 50.0, 8.6), airport("XGB", "Spain", 37.4, -5.9),
			airport("XCA", "Canada", 48.4, -89.3), airport("XCH", "Canada", 43.7, -79.6), airport("XCB", "Canada", 49.2, -123.2),
			airport("XCR", "Canada", 44.15, -79.6),
			airport("XUA", "United States", 41.9, -87.9), airport("XUH", "United States", 39.9, -104.7), airport("XUB", "United States", 33.9, -118.4),
		},
		Carriers: []world.Carrier{carrier("LH", "Germany", "XGH"), carrier("AC", "Canada", "XCH"), carrier("UA", "United States", "XUH")},
	}
	m.Flights = append(m.Flights, three("LH", "XGA", "XGH", "XGB", 430, 1880)...)
	m.Flights = append(m.Flights, three("AC", "XCA", "XCH", "XCB", 920, 3350)...)
	m.Flights = append(m.Flights, three("UA", "XUA", "XUH", "XUB", 1430, 1380)...)
	// The day is named: who connects is drawn from the date.
	// The counts of this test are of the draw of 8 June. On the days of
	// the year when no world can fly 8 June (the 16 days after it), the
	// helper gives another day, and the test does not run.
	if d := testDay(time.June, 8); d.Month() != time.June || d.Day() != 8 {
		t.Skipf("the counts of this test are of the draw of 8 June, and today a world flies %s in its place", d.Format("2 January"))
	}
	s, err := Boot(ctx, m, Options{GDSCount: 1, IROPSInterval: time.Hour, Day: testDay(time.June, 8), Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Stop)
	s.DSP = nil
	day := s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	s.clock.Sync(time.Now(), 430, 0)
	// The plan of the world has the cause that the day drew with each
	// drawn delay, and it is the draw of the flight and the date.
	drawnLate := 0
	for _, fs := range s.Flights {
		for _, f := range fs {
			switch a := s.fate.Of(f); {
			case a.Drawn > 0 && a.DrawnCause != drawCause(f, s.dateOf(f.Carrier)):
				t.Errorf("%s is drawn %d minutes late with the cause %q, and the draw of the day has %q", flightName(f), a.Drawn, a.DrawnCause, drawCause(f, s.dateOf(f.Carrier)))
			case a.Drawn > 0:
				drawnLate++
			case a.DrawnCause != "":
				t.Errorf("%s has no drawn minutes and the cause %q", flightName(f), a.DrawnCause)
			}
		}
	}
	if drawnLate == 0 {
		t.Error("the day draws no flight of the 15 late: the test needs 1")
	}
	by := map[string]world.Flight{}
	for _, fs := range s.Flights {
		for _, f := range fs {
			by[f.Carrier+f.Number] = f
			late := 0
			if f.Number == "0100" {
				late = 180
			}
			s.fate.Update(f, func(pf *dayplan.Flight) {
				*pf = dayplan.Flight{Duty: pf.Duty, Own: late, DepDelay: late, ArrDelay: late}
			})
		}
	}
	book := func(f world.Flight, n int) {
		t.Helper()
		tn := s.Tenants[f.Carrier]
		for i := 0; i < n; i++ {
			// Each fifth booking of the second flight is a party of 2.
			seats := 1
			if (f.Number == "0200" || f.Number == "0204") && i%5 == 0 {
				seats = 2
			}
			surname := fmt.Sprintf("ONCE%c%c", 'A'+i/26, 'A'+i%26)
			rec := &pnr.PNR{RecordLocator: fmt.Sprintf("%s%s%s%02d", f.Carrier, f.Number[1:2], f.Number[3:4], i), Status: pnr.StatusTicketed,
				Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: day, WireDate: wire,
					DepartTime: hhmmDigits(f.DepMin), Board: f.From, Off: f.To, Status: "HK", Seats: seats}},
			}
			for k := 0; k < seats; k++ {
				rec.Passengers = append(rec.Passengers, pnr.Passenger{Ref: k + 1, Surname: surname, Given: string(rune('A' + k)), Title: "MR", Type: pnr.PaxAdult})
			}
			if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
				t.Fatal(err)
			}
			tn.Inventory.Seed(rec.Segments[0])
		}
	}
	const onFirst, onSecond = 40, 72
	missedOff := map[string]int{}
	for _, code := range []string{"LH", "AC", "UA"} {
		tn, in, out := s.Tenants[code], by[code+"0100"], by[code+"0200"]
		book(in, onFirst)
		book(out, 60)
		if err := tn.SendPNL(ctx, out, day); err != nil {
			t.Fatal(err)
		}
		key := dcs.Key{Flight: out.Carrier + out.Number, Date: wire, Board: out.From}
		for wait := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if fl, err := tn.DCS.Flight(key); err == nil && fl.Counts().Listed == onSecond {
				break
			}
			if time.Now().After(wait) {
				t.Fatalf("the name list of %s never had its %d passengers", flightName(out), onSecond)
			}
		}
		for _, minutes := range []int{150, 120, 90, 60, 46} {
			if err := tn.CheckIn(ctx, out, day, minutes); err != nil {
				t.Fatalf("the counter's wave of %d for %s: %v", minutes, flightName(out), err)
			}
		}
		// 0100 lands 90 minutes before 0200 leaves: the room of the
		// connection is 90 less the minimum connecting time, and 0100 is
		// later than that.
		room := 90 - s.connectTime(in, out)
		for _, x := range tn.Missed() {
			if x.Flight.Number != "0200" || x.Inbound.Number != "0100" {
				t.Fatalf("%s has a missed connection of %s off %s, want 0200 off 0100 only", code, flightName(x.Flight), flightName(x.Inbound))
			}
			if x.Late != 180 || x.Room != room || x.NoFlight || x.HadTheTime() {
				t.Fatalf("%s: the counter keeps %+v for a party that missed: want 0100 180 minutes late, a room of %d minutes, and a party that had not the time", code, x, room)
			}
			missedOff[code] += x.Pax
		}
	}
	w := seatWorld{s}
	cases := []struct {
		code, law  string
		missed     int   // M, as the counter of 0200 counts it on 8 June
		each, last int64 // cents by the delay of 0100, and by the delay at the final destination
		want       int64
	}{
		{"LH", "Regulation 261", 17, 28500, 44700, 1415400},
		{"AC", "Canada", 14, 30700, 52600, 1534600},
		{"UA", "United States", 5, 1500, 1500, 60000},
	}
	for _, c := range cases {
		if got := missedOff[c.code]; got != c.missed {
			t.Errorf("%s: %d passengers missed 0200 off 0100, and the figures of the test are for %d", c.code, got, c.missed)
			continue
		}
		if hand := int64(onFirst-c.missed)*c.each + int64(c.missed)*c.last; hand != c.want {
			t.Fatalf("%s: the sum by hand is %d, and the test has %d", c.code, hand, c.want)
		}
		// The passengers are counted, and not the parties. They are off
		// 0100 from its first airport, and off no other flight. A flight
		// that carried fewer passengers than missed has none in its own sum.
		in := by[c.code+"0100"]
		if a, b, leg := s.missedOff(in), s.missedOff(world.Flight{Carrier: c.code, Number: "0300", From: in.From}), s.missedOff(world.Flight{Carrier: c.code, Number: "0100", From: in.To}); a != c.missed || b != 0 || leg != 0 {
			t.Errorf("%s: %d passengers missed a flight off 0100, %d off a flight 0300 from the same airport and %d off a flight 0100 from the hub, want %d, 0 and 0", c.code, a, b, leg, c.missed)
		}
		if here, none := s.owedHere(in, onFirst), s.owedHere(in, c.missed-1); here != onFirst-c.missed || none != 0 {
			t.Errorf("%s: 0100 has %d passengers in its own sum with 40 carried and %d with %d carried, want %d and 0", c.code, here, none, c.missed-1, onFirst-c.missed)
		}
		sc := w.scoreAt(c.code, 900)
		if sc.Misconnected != c.missed {
			t.Errorf("%s: the scorecard has %d missed connections, want %d", c.code, sc.Misconnected, c.missed)
		}
		if got := sc.Costs["passenger rights"]; got != c.want {
			t.Errorf("%s, %s: the line passenger rights is %d cents, want %d: %d passengers at %d and %d at %d\n(each of the %d passengers of 0100 and the %d again is %d)",
				c.code, c.law, got, c.want, onFirst-c.missed, c.each, c.missed, c.last, onFirst, c.missed, int64(onFirst)*c.each+int64(c.missed)*c.last)
		}
	}
	// Why the passenger missed the flight says what the passenger is owed
	// (docs/laws.md). A passenger who had the minimum connecting time is
	// owed for no disruption of a flight: the meal under Regulation 261,
	// and nothing under the other 2 laws. Each row is 1 passenger, in
	// cents, under Regulation 261, Canada's rules and the rule of the
	// United States.
	codes := []string{"LH", "AC", "UA"}
	owedFor := func(what string, late int, want [3]int64) {
		t.Helper()
		for i, code := range codes {
			in, out := by[code+"0100"], by[code+"0200"]
			room := 90 - s.connectTime(in, out)
			if room < 20 {
				t.Fatalf("%s: the connection has %d minutes of room, and the test needs 20", code, room)
			}
			owed := s.owedMisconnect(host.Missed{Flight: out, Inbound: in, Pax: 1, Late: late, Room: room})
			if got := owed.Compensation + owed.Care; got != want[i] {
				t.Errorf("%s, %s: the passenger is owed %d cents, want %d", code, what, got, want[i])
			}
		}
	}
	lines := func(what string, want [3]int64) {
		t.Helper()
		for i, code := range codes {
			if got := w.scoreAt(code, 900).Costs["passenger rights"]; got != want[i] {
				t.Errorf("%s, %s: the line passenger rights is %d cents, want %d", code, what, got, want[i])
			}
		}
	}
	owedFor("0100 on time", 0, [3]int64{1500, 0, 0})
	owedFor("0100 late by 20 minutes, which is less than the room", 20, [3]int64{1500, 0, 0})
	owedFor("0100 late by 180 minutes for the carrier's cause", 180, [3]int64{44700, 52600, 1500})
	// The desk that holds a departure reads the same rule. 2 parties
	// miss the German 0200 because 0100 is 5 minutes later than the room.
	// A wait of 10 minutes brings the party of 2. No wait brings the
	// party of 1. With no wait the 3 passengers are owed 44,700 cents
	// each, 134,100. With the wait the passenger who is left had the
	// minimum connecting time, and is owed the meal: 1,500.
	{
		in, out := by["LH0100"], by["LH0200"]
		room := 90 - s.connectTime(in, out)
		choices := s.waitChoices(out, []host.LateConnection{{Inbound: in, Pax: 2, Late: room + 5, Room: room, Wait: 10}, {Inbound: in, Pax: 1, Late: room + 5, Room: room}})
		if len(choices) != 2 || choices[0].Left != 3 || choices[0].Missed != 134100 || choices[1].Minutes != 10 || choices[1].Saved != 2 || choices[1].Left != 1 || choices[1].Missed != 1500 {
			t.Errorf("the desk's choices are %+v\nwant 3 passengers left for 134100 cents with no wait, and 1 left for 1500 with a wait of 10 minutes", choices)
		}
		// The 2 passengers whom the wait brings made the connection off
		// 0100, which is 180 minutes late for the carrier's cause: 0100
		// owes each the meal, and the desk counts 3,000 cents for them, as
		// the scorecard does (owedMade). With no wait nobody is brought.
		if choices[0].Made != 0 || choices[1].Made != 3000 || choices[1].Cost() != choices[1].Delay+1500+3000 {
			t.Errorf("the desk counts %d cents for the passengers whom no wait brings and %d for the 2 whom the wait brings, want 0 and 3000: %+v", choices[0].Made, choices[1].Made, choices)
		}
		// A flight that leaves 125 minutes late and lands 115 late has no
		// sum of its own in the scorecard, and owes the passengers whom
		// the wait brings nothing.
		s.fate.Update(in, func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, Own: 125, DepDelay: 125, ArrDelay: 115} })
		if c := s.waitChoices(out, []host.LateConnection{{Inbound: in, Pax: 2, Late: room + 5, Room: room, Wait: 10}}); len(c) != 2 || c[1].Made != 0 {
			t.Errorf("0100 lands 115 minutes late: the desk's choices are %+v, want nothing for the 2 whom the wait brings", c)
		}
		s.fate.Update(in, func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, Own: 180, DepDelay: 180, ArrDelay: 180} })
	}
	// A delay has the cause of the event that began it (cause.go). A slot
	// of air traffic control holds 0050 for 180 minutes, and 0060 and 0100
	// wait 180 minutes for the late aircraft. 0100 has no slot of its own.
	// The passenger who misses 0200 is owed the meal under Regulation
	// 261 and nothing under the other 2 laws, and so is each passenger of
	// 0100: the lines are 60,000, 0 and 0 cents. Before 1 January 2027 the
	// cause was the carrier's: 44,700, 52,600 and 1,500 cents for the
	// passenger, and the lines of the carrier's own delay.
	for _, code := range codes {
		if a, b, c := s.flightPlan(by[code+"0050"]).Aircraft(by[code+"0050"]), s.flightPlan(by[code+"0060"]).Aircraft(by[code+"0060"]), s.flightPlan(by[code+"0100"]).Aircraft(by[code+"0100"]); a == "" || a != b || b != c {
			t.Fatalf("%s: 0050, 0060 and 0100 fly on %q, %q and %q, want 1 aircraft", code, a, b, c)
		}
		s.fate.Update(by[code+"0050"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, ATFM: 180, DepDelay: 180, ArrDelay: 180} })
		for _, n := range []string{"0060", "0100"} {
			s.fate.Update(by[code+n], func(pf *dayplan.Flight) {
				*pf = dayplan.Flight{Duty: pf.Duty, LateAircraft: 180, DepDelay: 180, ArrDelay: 180}
			})
		}
	}
	owedFor("0100 late by 180 minutes for its aircraft, which a slot held 2 legs before", 180, [3]int64{1500, 0, 0})
	lines("a slot on 0050", [3]int64{60000, 0, 0})
	// The same with 180 minutes of the carrier's own on 0050.
	for _, code := range codes {
		s.fate.Update(by[code+"0050"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, Own: 180, DepDelay: 180, ArrDelay: 180} })
	}
	owedFor("0100 late by 180 minutes for its aircraft, which the carrier's own delay held 2 legs before", 180, [3]int64{44700, 52600, 1500})
	lines("the carrier's own delay on 0050", [3]int64{1415400, 1534600, 60000})
	// The leg before 0100 is 0060, and not the first leg of the aircraft:
	// with a slot of 180 minutes on 0060 the cause is air traffic control.
	for _, code := range codes {
		s.fate.Update(by[code+"0060"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, ATFM: 180, DepDelay: 180, ArrDelay: 180} })
	}
	owedFor("0100 late by 180 minutes for its aircraft, which a slot held on the leg before", 180, [3]int64{1500, 0, 0})
	for _, code := range codes {
		for _, n := range []string{"0050", "0060"} {
			s.fate.Update(by[code+n], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
		}
	}
	// The delay that the day draws has a cause (dayplan.Flight.DrawnCause).
	// 0100 is drawn 180 minutes late. For the air system, for weather and
	// for security, Regulation 261 owes the meal to each passenger and the
	// other 2 laws owe nothing: the lines are 60,000, 0 and 0, and a
	// passenger who misses 0200 is owed 1,500, 0 and 0. For the carrier's
	// cause, and for a draw with no cause, the passenger is owed 44,700,
	// 52,600 and 1,500, and the lines are those of the carrier's own delay.
	drawn := func(minutes, of int, cause string) {
		for _, code := range codes {
			s.fate.Update(by[code+"0100"], func(pf *dayplan.Flight) {
				*pf = dayplan.Flight{Duty: pf.Duty, Own: minutes, Drawn: of, DrawnCause: cause, DepDelay: minutes, ArrDelay: minutes}
			})
		}
	}
	for _, cause := range []string{dayplan.DrawnAirSystem, dayplan.DrawnWeather, dayplan.DrawnSecurity} {
		drawn(180, 180, cause)
		owedFor("0100 drawn 180 minutes late for "+cause, 180, [3]int64{1500, 0, 0})
		lines("0100 drawn late for "+cause, [3]int64{60000, 0, 0})
	}
	for _, cause := range []string{dayplan.DrawnCarrier, ""} {
		drawn(180, 180, cause)
		owedFor("0100 drawn 180 minutes late for the carrier's cause "+cause, 180, [3]int64{44700, 52600, 1500})
		lines("0100 drawn late for the carrier's cause "+cause, [3]int64{1415400, 1534600, 60000})
	}
	// A flight that is drawn 60 minutes late owes nothing for itself under
	// each law, for each cause. A drawn delay of 85 minutes is more than
	// the room of each of the 3 connections, which is 70 minutes at the
	// most: the passenger who misses 0200 is owed by the cause.
	for _, cause := range []string{dayplan.DrawnAirSystem, dayplan.DrawnCarrier} {
		drawn(60, 60, cause)
		for _, code := range codes {
			if o := s.owed(by[code+"0100"], s.fate.Of(by[code+"0100"]), false); o.Compensation != 0 || o.Care != 0 {
				t.Errorf("%s: a flight 60 minutes late for the cause %s owes %d cents of compensation and %d of care, want none", code, cause, o.Compensation, o.Care)
			}
		}
	}
	drawn(85, 85, dayplan.DrawnAirSystem)
	owedFor("0100 drawn 85 minutes late for the air system", 85, [3]int64{1500, 0, 0})
	drawn(85, 85, dayplan.DrawnCarrier)
	owedFor("0100 drawn 85 minutes late for the carrier's cause", 85, [3]int64{44700, 52600, 1500})
	// The carrier gives 0100 a new time, 180 minutes late, of which 60 are
	// the draw's for the air system: 120 minutes are the carrier's own,
	// and the cause is the carrier's.
	drawn(180, 60, dayplan.DrawnAirSystem)
	owedFor("0100 180 minutes late by the carrier's new time, 60 of them drawn for the air system", 180, [3]int64{44700, 52600, 1500})
	// A party that reads the movement message of 0100 has the cause that
	// the law has (host/delaycodes.go). The message is built and read
	// again, as the wire has it. A reader weighs the minutes of each code:
	// the weather's and the air system's against the carrier's, as the law
	// does. For the minutes of a late aircraft the reader asks the message
	// of the leg before.
	var read func(f world.Flight) (carrier, outside int)
	read = func(f world.Flight) (carrier, outside int) {
		m := &mvt.Message{Kind: mvt.KindMVT, Flight: "LH100", Day: "08", Registration: "N1", Station: f.From,
			AD: &mvt.TimePair{First: "1100", Second: "1112"}, EA: &mvt.ETA{Time: "1200", Airport: f.To}}
		m.Delays, m.ExtraDelays = s.Tenants["LH"].MovementDelays(f, day, s.fate.Of(f).DepDelay)
		text, err := m.Build()
		if err != nil {
			t.Fatal(err)
		}
		back, err := mvt.Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range append(back.Delays, back.ExtraDelays...) {
			minutes := int(d.Duration[0]-'0')*600 + int(d.Duration[1]-'0')*60 + int(d.Duration[2]-'0')*10 + int(d.Duration[3]-'0')
			switch host.CauseOfDelayCode(d.Code) {
			case host.ReadWeather, host.ReadAirSystem:
				outside += minutes
			case host.ReadLateAircraft:
				c, o := read(by["LH0060"])
				if c+o > 0 {
					carrier, outside = carrier+minutes*c/(c+o), outside+minutes*o/(c+o)
				} else {
					carrier += minutes
				}
			default:
				carrier += minutes
			}
		}
		return carrier, outside
	}
	reads := func(what string, want string, law rights.Cause) {
		t.Helper()
		in := by["LH0100"]
		text, _ := (&mvt.Message{Kind: mvt.KindMVT, Flight: "LH100", Day: "08", Registration: "N1", Station: in.From,
			AD: &mvt.TimePair{First: "1100", Second: "1112"}, EA: &mvt.ETA{Time: "1200", Airport: in.To},
			Delays: func() []mvt.Delay {
				dl, _ := s.Tenants["LH"].MovementDelays(in, day, s.fate.Of(in).DepDelay)
				return dl
			}()}).Build()
		if !strings.Contains(text, want) {
			t.Errorf("%s: the message of LH0100 is\n%s\nwant the element %s", what, text, want)
		}
		carrier, outside := read(in)
		reader := rights.Carrier
		if outside > 0 && outside >= carrier {
			reader = rights.ATC
		}
		lawful := s.causeOf(in, s.fate.Of(in), rights.EU261)
		if lawful == rights.Weather {
			lawful = rights.ATC
		}
		if reader != law || lawful != law {
			t.Errorf("%s: the reader of the message has the cause %q and the law has %q, want %q for both", what, reader, lawful, law)
		}
	}
	drawn(180, 180, dayplan.DrawnAirSystem)
	reads("drawn for the air system", "DL81/0300", rights.ATC)
	drawn(180, 180, dayplan.DrawnWeather)
	reads("drawn for weather", "DL71/0300", rights.ATC)
	drawn(180, 180, dayplan.DrawnSecurity)
	reads("drawn for security", "DL85/0300", rights.ATC)
	drawn(180, 180, dayplan.DrawnCarrier)
	reads("drawn for the carrier's cause", "DL99/0300", rights.Carrier)
	drawn(180, 60, dayplan.DrawnAirSystem)
	reads("a new time of 180 minutes, 60 of them drawn", "DL96/81/0200/0100", rights.Carrier)
	s.fate.Update(by["LH0100"], func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, Fix: 50, ATFM: 40, Cause: &atfm.Cause{Code: 'W', Location: 'A', IATA: "XGH"}, DepDelay: 90, ArrDelay: 90}
	})
	reads("a defect of 50 minutes and a slot of 40 for weather", "DL41/84/0050/0040", rights.Carrier)
	s.fate.Update(by["LH0060"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, ATFM: 180, DepDelay: 180, ArrDelay: 180} })
	s.fate.Update(by["LH0100"], func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, LateAircraft: 180, DepDelay: 180, ArrDelay: 180}
	})
	reads("late for its aircraft, which a slot held on the leg before", "DL93/0300", rights.ATC)
	s.fate.Update(by["LH0100"], func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, LateAircraft: 120, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnCarrier, DepDelay: 180, ArrDelay: 180}
	})
	reads("120 minutes for its aircraft behind a slot, and 60 drawn for the carrier", "DL93/99/0200/0100", rights.ATC)
	s.fate.Update(by["LH0060"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
	// 0100 is 180 minutes late for a slot of air traffic control. The
	// carrier did not control the cause. Regulation 261 owes the meal to
	// each of the 40 passengers and no compensation: 60,000 cents. The
	// other 2 laws owe nothing.
	for _, code := range codes {
		s.fate.Update(by[code+"0100"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, ATFM: 180, DepDelay: 180, ArrDelay: 180} })
	}
	owedFor("0100 late by 180 minutes for air traffic control", 180, [3]int64{1500, 0, 0})
	for i, want := range []int64{60000, 0, 0} {
		if got := w.scoreAt(codes[i], 900).Costs["passenger rights"]; got != want {
			t.Errorf("%s, 0100 late for air traffic control: the line passenger rights is %d cents, want %d", codes[i], got, want)
		}
	}
	// The Canadian 0100 lands 60 minutes late at XCR, 50 km from the hub.
	in := by["AC0100"]
	s.fate.Update(in, func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, Own: 60, DepDelay: 60, ArrDelay: 60, Divert: "XCR"}
	})
	how, landed, there, km, ok := s.carriedOn(in, s.fate.Of(in))
	if !ok || how != byRoad || landed != 600 || there != 720 || km != 50 {
		t.Fatalf("the passengers of AC0100 go by %q, the flight is in at minute %d, they are at the hub at %d, over %d km (%v)\nwant the road, 600, 720 and 50", how, landed, there, km, ok)
	}
	sc := w.scoreAt("AC", 900)
	if sc.Costs[costDiversions] != 50000 || sc.Costs["passenger rights"] != 1534600 {
		t.Errorf("AC0100 at another airport: the way on is %d cents and the line passenger rights is %d\nwant 50000 for the 40 passengers, and 1534600: 26 at 30700 and 14 at 52600", sc.Costs[costDiversions], sc.Costs["passenger rights"])
	}
	if d := s.diversionOf(in, s.fate.Of(in), onFirst, 900); d == nil || d.Passengers != onFirst || d.Owed != 26*30700 {
		t.Errorf("the diversion of AC0100 is %+v\nwant 40 passengers, and %d cents owed to the 26 who did not miss a flight at the hub", d, 26*30700)
	}
	// The same flight, late for its aircraft, which a slot held on 0050:
	// the cause is air traffic control, and Canada's rules owe nothing.
	s.fate.Update(by["AC0050"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, ATFM: 60, DepDelay: 60, ArrDelay: 60} })
	s.fate.Update(by["AC0060"], func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, LateAircraft: 60, DepDelay: 60, ArrDelay: 60}
	})
	s.fate.Update(in, func(pf *dayplan.Flight) {
		*pf = dayplan.Flight{Duty: pf.Duty, LateAircraft: 60, DepDelay: 60, ArrDelay: 60, Divert: "XCR"}
	})
	if d := s.diversionOf(in, s.fate.Of(in), onFirst, 900); d == nil || d.Late != 180 || d.Owed != 0 || d.Cost != 50000 {
		t.Errorf("the diversion of AC0100 behind a slot on 0050 is %+v\nwant the passengers 180 minutes late, nothing owed, and 50000 cents for the way on", d)
	}
	// A passenger who makes a connection off a late flight (docs/laws.md,
	// C4). 0100 is 180 minutes late for the carrier's cause again, and
	// lands at 12:00. 0204 leaves the hub at 13:30 with 60 bookings, and
	// the counter counts K of its 72 passengers as connecting off 0100:
	// each makes the flight. 0100 owes each of them the meal, 1,500 cents,
	// and no compensation: the delay at the final destination is 0204's,
	// and 0204 is on time. The line is (40 - M - K) passengers in full, K
	// meals, and the M who missed 0200:
	//
	//	Regulation 261, K = 9    14 * 28,500 + 9 * 1,500 + 17 * 44,700 = 1,172,400
	//	Canada, K = 6            20 * 30,700 + 6 * 1,500 + 14 * 52,600 = 1,359,400
	//	United States, K = 2     33 *  1,500 + 2 * 1,500 +  5 *  1,500 =    60,000
	//
	// Before 1 January 2027 the K passengers were owed in full for 0100:
	// 1,415,400, 1,534,600 and 60,000.
	for _, code := range codes {
		for _, n := range []string{"0050", "0060", "0200", "0202", "0204"} {
			s.fate.Update(by[code+n], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty} })
		}
		s.fate.Update(by[code+"0100"], func(pf *dayplan.Flight) { *pf = dayplan.Flight{Duty: pf.Duty, Own: 180, DepDelay: 180, ArrDelay: 180} })
	}
	for i, c := range []struct {
		made int
		want int64
	}{{9, 1172400}, {6, 1359400}, {2, 60000}} {
		code := codes[i]
		tn, back := s.Tenants[code], by[code+"0204"]
		book(back, 60)
		if err := tn.SendPNL(ctx, back, day); err != nil {
			t.Fatal(err)
		}
		key := dcs.Key{Flight: back.Carrier + back.Number, Date: wire, Board: back.From}
		for wait := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
			if fl, err := tn.DCS.Flight(key); err == nil && fl.Counts().Listed == onSecond {
				break
			}
			if time.Now().After(wait) {
				t.Fatalf("the name list of %s never had its %d passengers", flightName(back), onSecond)
			}
		}
		for _, minutes := range []int{150, 120, 90, 60, 46} {
			if err := tn.CheckIn(ctx, back, day, minutes); err != nil {
				t.Fatalf("the counter's wave of %d for %s: %v", minutes, flightName(back), err)
			}
		}
		made := 0
		for _, x := range tn.Made() {
			if x.Flight.Number != "0204" || x.Inbound.Number != "0100" || x.Late != 180 {
				t.Fatalf("%s: the counter keeps %+v for a party that made a connection, want 0204 off 0100, 180 minutes late", code, x)
			}
			made += x.Pax
		}
		if made != c.made {
			t.Errorf("%s: %d passengers made 0204 off 0100, and the figures of the test are for %d", code, made, c.made)
			continue
		}
		if got := w.scoreAt(code, 900).Costs["passenger rights"]; got != c.want {
			t.Errorf("%s: with %d passengers who made their connection the line passenger rights is %d cents, want %d", code, made, got, c.want)
		}
	}
}
