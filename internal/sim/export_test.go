package sim

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/world"
)

// exportWorld is a world of 1 carrier with 7 flights on Thursday 26
// November 2026, each on an aircraft of its own, and the fares of each
// in the ledger. The clock is held at 2320.
//
//	UA1 ORD-DEN 1400-1630  on time                                   $12,000  100 passengers
//	UA2 DEN-ORD 1730-1950  50 late out, 40 late in: 20 its own, 30 the aircraft's   $9,000   90
//	UA3 ORD-BOS 2100-2310  20 late, for a slot: in the air at 2320    $15,000  120
//	UA4 ORD-LAX 1500-1920  cancelled for weather                      $8,000   80
//	UA5 BOS-ORD 1200-1440  10 late out, 5 late in                     $6,000   60
//	UA6 LAX-ORD 2330-0330  still to leave                             $7,000   70
//	UA7 LAX-DEN 0200-0415  on time: it leaves on the evening of the 25th at Los Angeles   $4,000   40
func exportWorld(t *testing.T) (*Sim, []world.Flight) {
	t.Helper()
	return exportWorldOn(t, "", time.Time{})
}

// exportWorldOn is exportWorld with days for UA6, and with the date
// whose day of the week the plan flies: the zero time is a world with no
// calendar.
func exportWorldOn(t *testing.T, days string, calendar time.Time) (*Sim, []world.Flight) {
	t.Helper()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	leg := func(n, from, to string, dep, arr, km int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, KM: km, Tail: "N" + n[3:], Equipment: "738", Seats: 150}
	}
	m := &world.Manifest{
		Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}},
		Airports: []world.Airport{
			{IATA: "ORD", City: "Chicago", Country: "United States", Lat: 41.98, Lon: -87.90, TZ: "America/Chicago"},
			{IATA: "DEN", City: "Denver", Country: "United States", Lat: 39.86, Lon: -104.67, TZ: "America/Denver"},
			{IATA: "BOS", City: "Boston", Country: "United States", Lat: 42.36, Lon: -71.01, TZ: "America/New_York"},
			{IATA: "LAX", City: "Los Angeles", Country: "United States", Lat: 33.94, Lon: -118.41, TZ: "America/Los_Angeles"},
		},
		Flights: []world.Flight{
			leg("0001", "ORD", "DEN", 14*60, 16*60+30, 1426),
			leg("0002", "DEN", "ORD", 17*60+30, 19*60+50, 1426),
			leg("0003", "ORD", "BOS", 21*60, 23*60+10, 1395),
			leg("0004", "ORD", "LAX", 15*60, 19*60+20, 2807),
			leg("0005", "BOS", "ORD", 12*60, 14*60+40, 1395),
			leg("0006", "LAX", "ORD", 23*60+30, 27*60+30, 2807),
			leg("0007", "LAX", "DEN", 2*60, 4*60+15, 1385),
		},
	}
	m.Flights[5].Days = days
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, airports: map[string]world.Airport{},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Calendar: calendar}), Flights: map[string][]world.Flight{"UA": m.Flights},
		Airline: airline.New(time.Minute), Ledger: revenue.New(), BookingDate: day, Tenants: map[string]*host.Tenant{}}
	for _, a := range m.Airports {
		s.airports[a.IATA] = a
	}
	s.initRevDesk()
	s.clock.Sync(time.Now(), 23*60+20, 0)
	f := m.Flights
	s.fate.Update(f[1], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own, pf.LateAircraft = 50, 40, 20, 30 })
	s.fate.Update(f[2], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.ATFM = 20, 20, 20 })
	s.fate.Update(f[3], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "B", "weather at LAX" })
	s.fate.Update(f[4], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own = 10, 5, 10 })
	for i, fare := range []struct {
		cents int64
		seats int
	}{{1200000, 100}, {900000, 90}, {1500000, 120}, {800000, 80}, {600000, 60}, {700000, 70}, {400000, 40}} {
		key := revenue.Key("UA", f[i].Number, f[i].From)
		s.Ledger.Add(key, fare.cents)
		s.Ledger.AddSeats(key, fare.seats)
	}
	return s, f
}

// readCSV reads an export as CSV: its columns, and each row by column.
func readCSV(t *testing.T, body []byte) ([]string, []map[string]string) {
	t.Helper()
	recs, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil || len(recs) == 0 {
		t.Fatalf("the export is not CSV: %v", err)
	}
	var rows []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, c := range recs[0] {
			row[c] = rec[i]
		}
		rows = append(rows, row)
	}
	return recs[0], rows
}

// A flight that the schedule does not have on the day of the week is not
// a flight of the day: the scorecard does not count it, and the export
// has no row for it in the flights or in the bookings.
//
// UA6 of the 7 flights flies on each day but the Thursday, and 26
// November 2026 is a Thursday: the flight is off. The scorecard has 6
// flights: 5 flown, 1 cancelled and none still to leave. The flights have
// 6 rows, and 1 of them is cancelled: UA4, for weather. The bookings have
// 6 rows by flight.
func TestAFlightThatIsOffTodayIsNotInTheExport(t *testing.T) {
	s, f := exportWorldOn(t, "123567", time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC))
	if fate := s.fate.Of(f[5]); !fate.Off || fate.Reason != "not flown on a Thursday" {
		t.Fatalf("UA6 on the Thursday has the fate %+v", fate)
	}
	w := seatWorld{s}
	sc := w.Score("UA")
	if sc.Flights != 6 || sc.Flown != 5 || sc.Cancelled != 1 || sc.Remaining != 0 {
		t.Fatalf("the scorecard: %d flights, %d flown, %d cancelled and %d to leave; want 6, 5, 1 and 0", sc.Flights, sc.Flown, sc.Cancelled, sc.Remaining)
	}
	pos := s.clock.Pos(time.Now())
	flights := w.flightsTable("UA", pos, s.exportDate())
	number, cancelledCol := btsIndex["Flight_Number_Reporting_Airline"], btsIndex["Cancelled"]
	cancelled := 0
	for _, r := range flights.Rows {
		if r[number] == "6" {
			t.Errorf("the flights have a row for UA6, which is off today: %v", r)
		}
		if r[cancelledCol] == 1 {
			cancelled++
		}
	}
	if len(flights.Rows) != 6 || cancelled != 1 {
		t.Errorf("the flights have %d rows and %d cancelled; want the scorecard's 6 and 1", len(flights.Rows), cancelled)
	}
	bookings := w.bookingsTable("UA", 0, s.exportDate(), pos)
	byFlight := 0
	for _, r := range bookings.Rows {
		if r[3] == "UA0006" {
			t.Errorf("the bookings have a row for UA6, which is off today: %v", r)
		}
		if r[8] == "flight" {
			byFlight++
		}
	}
	if byFlight != 6 {
		t.Errorf("the bookings have %d rows by flight, want 6", byFlight)
	}
}

// A small world's day is exported and read back, through the world's own
// server. The count of the flights, the sum of the delay minutes and the
// revenue are the scorecard's own.
//
// At 2320 the scorecard has 7 flights: 5 flown, 1 cancelled, 1 still to
// leave. 3 of the 5 left within 15 minutes, and the other 2 left 50 and
// 20 minutes late: 70 delay minutes. The revenue is the fares of the 5
// flown and of the cancelled one: 12,000 + 9,000 + 15,000 + 8,000 +
// 6,000 + 4,000 = 54,000 dollars, and 7,000 dollars are still to fly.
//
// The flights are in the columns of the on-time record. UA2 from Denver
// at 1730 UTC is 1030 at Denver in November, and it lands at Chicago at
// 1350 by its schedule: it left at 1120 and was at its gate at 1430. Its
// 40 minutes of arrival delay are 16 of the carrier's and 24 of the late
// aircraft's: 40 by 20 and 30 parts of 50.
func TestADayIsExportedAndReadBack(t *testing.T) {
	s, f := exportWorld(t)
	w := seatWorld{s}
	mux := http.NewServeMux()
	(&airline.Server{Reg: s.Airline, World: &lobbyCache{inner: w}, Operator: func(r *http.Request) bool { return r.Header.Get(secretHeader) == "the key" }}).Routes(mux)
	_, token, err := s.Airline.Take("UA", "Avery")
	if err != nil {
		t.Fatal(err)
	}
	get := func(path, tok string) (int, []byte) {
		req := httptest.NewRequest("GET", path, nil)
		if tok != "" {
			req.Header.Set("X-Seat-Token", tok)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	sc := w.Score("UA")
	if sc.Flights != 7 || sc.Flown != 5 || sc.Cancelled != 1 || sc.Remaining != 1 || sc.OnTime != 3 || sc.DelayMin != 70 || sc.Revenue != 5400000 || sc.Unflown != 700000 {
		t.Fatalf("the scorecard at 2320: %d flights, %d flown, %d cancelled, %d to leave, %d on time, %d delay minutes, revenue %d and %d unflown; want 7, 5, 1, 1, 3, 70, 5400000 and 700000",
			sc.Flights, sc.Flown, sc.Cancelled, sc.Remaining, sc.OnTime, sc.DelayMin, sc.Revenue, sc.Unflown)
	}

	// The flights, read back.
	code, body := get("/carrier/UA/export/flights.csv", token)
	if code != 200 {
		t.Fatalf("GET flights.csv: %d %s", code, body)
	}
	cols, rows := readCSV(t, body)
	if len(cols) != 109 || cols[0] != "Year" || cols[5] != "FlightDate" || cols[6] != "Reporting_Airline" || cols[29] != "CRSDepTime" || cols[108] != "Div5TailNum" {
		t.Errorf("the flights have %d columns, from %s to %s; want the 109 of the on-time record", len(cols), cols[0], cols[len(cols)-1])
	}
	if len(rows) != sc.Flights {
		t.Errorf("the export has %d flights and the scorecard %d", len(rows), sc.Flights)
	}
	delay, left, cancelled := 0, 0, 0
	by := map[string]map[string]string{}
	for _, r := range rows {
		by[r["Flight_Number_Reporting_Airline"]] = r
		if r["Cancelled"] == "1" {
			cancelled++
		}
		if r["DepTime"] == "" {
			continue
		}
		left++
		if d, _ := strconv.Atoi(r["DepDelayMinutes"]); d > 15 {
			delay += d
		}
	}
	if delay != sc.DelayMin || left != sc.Flown || cancelled != sc.Cancelled {
		t.Errorf("the export has %d delay minutes over 15, %d flights that left and %d cancelled; the scorecard has %d, %d and %d", delay, left, cancelled, sc.DelayMin, sc.Flown, sc.Cancelled)
	}
	out2, in2 := s.taxi(f[1])
	for flight, want := range map[string]map[string]string{
		"2": {"Year": "2026", "Quarter": "4", "Month": "11", "DayofMonth": "26", "DayOfWeek": "4", "FlightDate": "2026-11-26", "Reporting_Airline": "UA", "IATA_CODE_Reporting_Airline": "UA",
			"Tail_Number": "N2", "Origin": "DEN", "OriginCityName": "Denver", "Dest": "ORD", "DestCityName": "Chicago",
			"CRSDepTime": "1030", "DepTime": "1120", "DepDelay": "50", "DepDelayMinutes": "50", "DepDel15": "1", "DepartureDelayGroups": "3", "DepTimeBlk": "1000-1059",
			"TaxiOut": strconv.Itoa(out2), "WheelsOff": hhmm(11*60 + 20 + out2), "WheelsOn": hhmm(14*60 + 30 - in2), "TaxiIn": strconv.Itoa(in2),
			"CRSArrTime": "1350", "ArrTime": "1430", "ArrDelay": "40", "ArrDelayMinutes": "40", "ArrDel15": "1", "ArrivalDelayGroups": "2", "ArrTimeBlk": "1300-1359",
			"Cancelled": "0", "CancellationCode": "", "Diverted": "0", "CRSElapsedTime": "140", "ActualElapsedTime": "130", "AirTime": strconv.Itoa(130 - out2 - in2), "Flights": "1",
			// 1,426 km are 886 miles, in the fourth interval of 250.
			"Distance": "886", "DistanceGroup": "4",
			"CarrierDelay": "16", "WeatherDelay": "0", "NASDelay": "0", "SecurityDelay": "0", "LateAircraftDelay": "24", "DivAirportLandings": "0"},
		// In the air at 2320: it has left, and it has no arrival yet.
		"3": {"CRSDepTime": "1500", "DepTime": "1520", "DepDelay": "20", "DepDel15": "1", "DepartureDelayGroups": "1", "ArrTime": "", "ArrDelay": "", "WheelsOn": "", "ActualElapsedTime": "", "NASDelay": "", "CRSArrTime": "1810"},
		"4": {"Cancelled": "1", "CancellationCode": "B", "DepTime": "", "DepDelay": "", "TaxiOut": "", "ArrTime": "", "CRSDepTime": "0900", "CRSArrTime": "1120", "Distance": "1744", "DistanceGroup": "7"},
		// 5 minutes late at its gate: the record has the causes from 15 minutes.
		"5": {"DepDelay": "10", "DepDel15": "0", "DepartureDelayGroups": "0", "ArrDelay": "5", "ArrDel15": "0", "ArrivalDelayGroups": "0", "CarrierDelay": "", "LateAircraftDelay": "", "CRSDepTime": "0700", "ArrTime": "0845"},
		"6": {"FlightDate": "2026-11-26", "CRSDepTime": "1530", "CRSArrTime": "2130", "DepTime": "", "Cancelled": "0", "DepTimeBlk": "1500-1559"},
		// 0200 UTC on the 26th is 1800 on Wednesday the 25th at Los Angeles.
		"7": {"FlightDate": "2026-11-25", "DayofMonth": "25", "DayOfWeek": "3", "CRSDepTime": "1800", "DepTime": "1800", "DepDelay": "0", "DepartureDelayGroups": "0", "CRSArrTime": "2115", "ArrTime": "2115", "ArrDelay": "0"},
		"1": {"CRSDepTime": "0800", "CRSArrTime": "0930", "DepTime": "0800", "ArrTime": "0930", "DepDel15": "0", "ArrDel15": "0", "CarrierDelay": ""},
	} {
		for col, v := range want {
			if got := by[flight][col]; got != v {
				t.Errorf("UA%s has %s %q, want %q", flight, col, got, v)
			}
		}
	}
	// A column that the world cannot fill is empty in each row, and each
	// other column is filled in the row of UA2 but the cancellation's code.
	empty := map[string]bool{}
	for _, c := range BTSEmpty {
		empty[c] = true
		for _, r := range rows {
			if r[c] != "" {
				t.Errorf("the column %s, which the world cannot fill, has %q", c, r[c])
			}
		}
	}
	for _, c := range cols {
		if !empty[c] && c != "CancellationCode" && c != "DivDistance" && c != "Div1Airport" && by["2"][c] == "" {
			t.Errorf("the column %s is empty for UA2, and it is not among those that the world cannot fill", c)
		}
	}
	if len(BTSEmpty) != 60 {
		t.Errorf("the world leaves %d columns empty, want 60 of the 109", len(BTSEmpty))
	}

	// The same rows as JSON lines: a number is a number, and an empty cell
	// is null.
	_, body = get("/carrier/UA/export/flights.jsonl", token)
	lines := bytes.Split(bytes.TrimSpace(body), []byte("\n"))
	if len(lines) != 7 {
		t.Fatalf("flights.jsonl has %d lines, want 7", len(lines))
	}
	var first map[string]any
	if err := json.Unmarshal(lines[0], &first); err != nil || len(first) != 109 || first["Flight_Number_Reporting_Airline"] != "7" || first["DepDelay"] != 0.0 || first["CRSDepTime"] != "1800" || first["OriginAirportID"] != nil {
		t.Errorf("the first line of flights.jsonl: %v %v", first, err)
	}

	// The scorecard, its cost lines and the bookings.
	_, body = get("/carrier/UA/export/scorecard.csv", token)
	_, card := readCSV(t, body)
	for col, v := range map[string]string{"day": "0", "date": "2026-11-26", "carrier": "UA", "closed": "0", "minute": "1400", "flights": "7", "flown": "5", "cancelled": "1", "remaining": "1",
		"on_time": "3", "otp": "0.6", "delay_min": "70", "revenue_cents": "5400000", "fares_cents": "5400000", "other_revenue_cents": "0", "unflown_cents": "700000",
		"cost_cents": strconv.FormatInt(sc.Cost, 10), "profit_cents": strconv.FormatInt(sc.Profit, 10)} {
		if len(card) != 1 || card[0][col] != v {
			t.Errorf("the scorecard's row has %s %q, want %q", col, card[0][col], v)
		}
	}
	_, body = get("/carrier/UA/export/costs.csv", token)
	_, costs := readCSV(t, body)
	var cost int64
	for _, r := range costs {
		c, _ := strconv.ParseInt(r["cents"], 10, 64)
		cost += c
		if c != sc.Costs[r["line"]] {
			t.Errorf("the cost line %s is %d in the export and %d on the scorecard", r["line"], c, sc.Costs[r["line"]])
		}
	}
	if cost != sc.Cost || len(costs) != len(sc.Costs) || len(costs) == 0 {
		t.Errorf("the %d cost lines of the export sum to %d, and the scorecard has %d lines and a cost of %d", len(costs), cost, len(sc.Costs), sc.Cost)
	}
	_, body = get("/carrier/UA/export/bookings.csv", token)
	_, bookings := readCSV(t, body)
	var fares int64
	passengers := 0
	for _, r := range bookings {
		if r["by"] != "flight" {
			t.Errorf("a world with no book of the carrier's and no booking window has a row by %s", r["by"])
		}
		if st := r["status"]; st == "cancelled" || st == "departed" || st == "landed" {
			c, _ := strconv.ParseInt(r["fares_cents"], 10, 64)
			fares += c
		}
		n, _ := strconv.Atoi(r["passengers"])
		passengers += n
	}
	if fares != sc.Revenue || len(bookings) != 7 || passengers != 560 {
		t.Errorf("the bookings of the flights that left or were cancelled have fares of %d, and the scorecard's revenue is %d; %d rows with %d passengers, want 7 with 560", fares, sc.Revenue, len(bookings), passengers)
	}
	if r := bookings[1]; r["flight"] != "UA0005" || r["origin"] != "BOS" || r["std"] != "1200" || r["status"] != "landed" || r["passengers"] != "60" || r["seats"] != "150" || r["fares_cents"] != "600000" {
		t.Errorf("the second row of the bookings: %v", r)
	}

	// Who may have the export: the seat, a role of it and the operator.
	_, role, err := s.Airline.Give("UA", token, "Riley", airline.Model, "opus", []string{"pricing"})
	if err != nil {
		t.Fatal(err)
	}
	for name, tok := range map[string]string{"nobody": "", "a token of nobody": "a guess"} {
		for _, path := range []string{"/carrier/UA/export", "/carrier/UA/export/flights.csv", "/carrier/UA/export/audit.jsonl"} {
			if code, _ := get(path, tok); code != http.StatusForbidden {
				t.Errorf("GET %s for %s: %d, want 403", path, name, code)
			}
		}
	}
	if code, _ := get("/carrier/UA/export/scorecard.csv", role); code != 200 {
		t.Errorf("the holder of a role is refused the export: %d", code)
	}
	req := httptest.NewRequest("GET", "/carrier/UA/export/scorecard.jsonl", nil)
	req.Header.Set(secretHeader, "the key")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Header().Get("X-Export-Rows") != "1" || rec.Header().Get("X-Export-Day") != "0" || !strings.Contains(rec.Body.String(), `"revenue_cents":5400000`) {
		t.Errorf("the operator's export of the scorecard: %d %s", rec.Code, rec.Body.String())
	}
	// The decisions and the audit of the day are the audit's records.
	s.Airline.Audit = airline.NewAudit()
	s.Airline.Audit.Clock = func() (int64, int) { return 0, 1400 }
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	_, body = get("/carrier/UA/export/audit.csv", token)
	if _, recs := readCSV(t, body); len(recs) != 1 || recs[0]["act"] != "department" || recs[0]["what"] != "manual" || recs[0]["holder"] != "Avery" || recs[0]["minute"] != "1400" || len(recs[0]["hash"]) != 64 {
		t.Errorf("the audit of the day in the export: %v", recs)
	}
	if code, body := get("/carrier/UA/export/decisions.jsonl", token); code != 200 || len(bytes.TrimSpace(body)) != 0 {
		t.Errorf("the decisions of a day with none: %d %q", code, body)
	}
	// The index, and what the world refuses.
	code, body = get("/carrier/UA/export", token)
	var index struct {
		Sets []airline.ExportSet `json:"sets"`
		Days airline.ExportDays  `json:"days"`
	}
	if json.Unmarshal(body, &index) != nil || code != 200 || len(index.Sets) != 6 || index.Days.Day != 0 || index.Days.Date != "2026-11-26" || len(index.Days.Closed) != 0 || index.Days.KeepDays != 2 {
		t.Errorf("the index of the export: %d %s", code, body)
	}
	for path, want := range map[string]int{"/carrier/UA/export/weather.csv": 404, "/carrier/UA/export/flights.xml": 404, "/carrier/UA/export/flights.csv?day=x": 400,
		"/carrier/UA/export/flights.csv?day=-1": 400, "/carrier/UA/export/flights.csv?day=3": 404, "/carrier/UA/export/audit.csv?day=3": 404, "/carrier/UA/export/flights.csv?day=0": 200} {
		if code, body := get(path, token); code != want {
			t.Errorf("GET %s: %d %s, want %d", path, code, bytes.TrimSpace(body), want)
		}
	}
}

// closedDayIsExported checks, after a midnight, that the day that closed
// is exported as it was when it closed, through the world's own server
// and with the operator's key. For each carrier the scorecard of the
// export is the day that the carrier's book has. Each flight that was not
// cancelled has left and is at its gate. The delay minutes of the
// flights, the fares of the bookings' rows of the flights and the cost
// lines are the scorecard's. The test of a run calls it at each of its
// midnights: that world closes 3 days, and this test boots none.
func closedDayIsExported(t *testing.T, s *Sim, mux *http.ServeMux, key string, day int64) {
	t.Helper()
	get := func(path string) (int, []byte) {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set(secretHeader, key)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.Bytes()
	}
	if s.today() != day+1 {
		t.Fatalf("after the midnight of day %d the world flies day %d", day, s.today())
	}
	for cc := range s.Tenants {
		var book growth.Day
		s.withBook(cc, func(b *growth.Book) { book = b.Days[len(b.Days)-1] })
		if book.Day != int(day) {
			t.Fatalf("the last day of the book of %s is %d, want %d", cc, book.Day, day)
		}
		code, body := get(fmt.Sprintf("/carrier/%s/export/scorecard.csv?day=%d", cc, day))
		if code != 200 {
			t.Fatalf("the scorecard of %s of day %d after its midnight: %d %s", cc, day, code, body)
		}
		_, card := readCSV(t, body)
		for col, want := range map[string]int64{"day": day, "closed": 1, "minute": 1440, "revenue_cents": book.Revenue, "cost_cents": book.Cost, "flown": int64(book.Flown),
			"passengers": int64(book.Passengers), "seats": int64(book.Seats), "cancelled": int64(book.Cancelled), "flights": int64(len(s.Flights[cc])), "remaining": 0} {
			if got, _ := strconv.ParseInt(card[0][col], 10, 64); got != want {
				t.Errorf("the scorecard of %s of day %d that the world kept has %s %s, and the book has %d", cc, day, col, card[0][col], want)
			}
		}
		_, body = get(fmt.Sprintf("/carrier/%s/export/flights.csv?day=%d", cc, day))
		_, rows := readCSV(t, body)
		delay, flown, cancelled := 0, 0, 0
		for _, r := range rows {
			switch {
			case r["Cancelled"] == "1":
				cancelled++
				if r["CancellationCode"] == "" || r["DepTime"] != "" {
					t.Errorf("a cancelled flight of %s of day %d: %v", cc, day, r)
				}
			case r["DepTime"] == "" || (r["ArrTime"] == "" && r["Diverted"] != "1"):
				t.Errorf("flight %s%s of the closed day %d has not left or is not at its gate", cc, r["Flight_Number_Reporting_Airline"], day)
			default:
				flown++
				if d, _ := strconv.Atoi(r["DepDelayMinutes"]); d > 15 {
					delay += d
				}
			}
		}
		wantDelay, _ := strconv.Atoi(card[0]["delay_min"])
		if len(rows) != len(s.Flights[cc]) || flown != book.Flown || cancelled != book.Cancelled || delay != wantDelay {
			t.Errorf("the flights of %s of day %d: %d rows, %d flown, %d cancelled, %d delay minutes; the scorecard has %d, %d, %d and %d", cc, day, len(rows), flown, cancelled, delay, len(s.Flights[cc]), book.Flown, book.Cancelled, wantDelay)
		}
		_, body = get(fmt.Sprintf("/carrier/%s/export/bookings.jsonl?day=%d", cc, day))
		var fares int64
		by := map[string]int{}
		for _, line := range bytes.Split(bytes.TrimSpace(body), []byte("\n")) {
			var r struct {
				By    string `json:"by"`
				Fares int64  `json:"fares_cents"`
			}
			if err := json.Unmarshal(line, &r); err != nil {
				t.Fatalf("a line of the bookings of %s of day %d: %v", cc, day, err)
			}
			by[r.By]++
			if r.By == "flight" {
				fares += r.Fares
			}
		}
		// The world's books are filled: the flights' bookings have their
		// classes, and the brands that their booking windows sold.
		if want, _ := strconv.ParseInt(card[0]["fares_cents"], 10, 64); fares != want || by["flight"] != len(s.Flights[cc]) || by["class"] == 0 || by["brand"] == 0 {
			t.Errorf("the bookings of %s of day %d have fares of %d by flight, and the scorecard has %d; rows by %v", cc, day, fares, want, by)
		}
		_, body = get(fmt.Sprintf("/carrier/%s/export/costs.csv?day=%d", cc, day))
		_, costs := readCSV(t, body)
		var cost int64
		for _, r := range costs {
			c, _ := strconv.ParseInt(r["cents"], 10, 64)
			cost += c
		}
		if cost != book.Cost {
			t.Errorf("the cost lines of %s of day %d sum to %d, and the book has %d", cc, day, cost, book.Cost)
		}
	}
}

// twoClosedDaysAreKept checks, after a world has closed 3 days from first,
// that it keeps the tables of the last 2 and has let go of the first: a
// world keeps 2 closed days when its options say no other number.
func twoClosedDaysAreKept(t *testing.T, s *Sim, mux *http.ServeMux, key, cc string, first int64) {
	t.Helper()
	days, _ := seatWorld{s}.ExportDays(cc)
	if days.Day != first+3 || len(days.Closed) != 2 || days.Closed[0] != first+2 || days.Closed[1] != first+1 || days.KeepDays != 2 || days.Bytes == 0 {
		t.Errorf("after 3 midnights the world has the days %+v of %s, want day %d and the closed days %d and %d", days, cc, first+3, first+2, first+1)
	}
	req := httptest.NewRequest("GET", fmt.Sprintf("/carrier/%s/export/flights.csv?day=%d", cc, first), nil)
	req.Header.Set(secretHeader, key)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "keeps 2 closed days") {
		t.Errorf("the first day after 3 midnights: %d %s", rec.Code, rec.Body.String())
	}
	// The day that the world flies is exported as it stands.
	req = httptest.NewRequest("GET", "/carrier/"+cc+"/export/scorecard.csv", nil)
	req.Header.Set(secretHeader, key)
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if _, card := readCSV(t, rec.Body.Bytes()); rec.Code != 200 || card[0]["day"] != strconv.FormatInt(first+3, 10) || card[0]["closed"] != "0" {
		t.Errorf("the scorecard of the day that the world flies: %d %v", rec.Code, card)
	}
}

// A world that keeps no closed day keeps no table at midnight.
func TestAWorldThatKeepsNoClosedDayKeepsNoTable(t *testing.T) {
	s, _ := exportWorld(t)
	w := seatWorld{s}
	scores := map[string]airline.Scorecard{"UA": w.scoreAt("UA", dayEnd)}
	s.keep = -1
	if n := s.keepExports(0, scores); n != 0 || len(s.exports.days) != 0 {
		t.Errorf("a world that keeps no closed day kept %d bytes of tables", n)
	}
	// With 1 day kept, the day that closes takes the place of the day
	// before it.
	s.keep = 1
	for day := int64(0); day < 3; day++ {
		if n := s.keepExports(day, scores); n == 0 {
			t.Fatalf("the tables of day %d take no memory", day)
		}
		if _, kept := s.exports.days[day]; len(s.exports.days) != 1 || !kept {
			t.Errorf("after day %d closed the world keeps %d days", day, len(s.exports.days))
		}
	}
	// The kept day is the closed day: each flight that was not cancelled
	// has left, UA6 too, and the revenue has its fares.
	p := s.exports.days[2]["UA"]
	flights, err := p["flights"].Unpack()
	card, err2 := p["scorecard"].Unpack()
	if err != nil || err2 != nil || len(flights.Rows) != 7 {
		t.Fatalf("the kept tables: %v %v", err, err2)
	}
	left := 0
	for _, r := range flights.Rows {
		if r[btsIndex["DepTime"]] != nil {
			left++
		}
	}
	col := func(name string) any {
		for i, c := range card.Columns {
			if c == name {
				return card.Rows[0][i]
			}
		}
		return nil
	}
	// 54,000 dollars at 2320, and the 7,000 of UA6 when the day has closed.
	if left != 6 || col("flown") != int64(6) || col("revenue_cents") != int64(6100000) || col("unflown_cents") != int64(0) || col("closed") != true || col("delay_min") != int64(70) {
		t.Errorf("the kept day has %d flights that left, %v flown, revenue %v, unflown %v, closed %v", left, col("flown"), col("revenue_cents"), col("unflown_cents"), col("closed"))
	}
}

// The rules of a delay in the on-time record. A delay of 15 minutes is
// a delay of 15 minutes or more, and one of 14 is not: the indicator, the
// interval and the causes begin there. The intervals are of 15 minutes
// and end at -2 and at 12. A block is the hour of a time.
func TestTheOnTimeRecordsRulesOfADelay(t *testing.T) {
	for minutes, want := range map[int]int{-40: -2, -16: -2, -15: -1, -1: -1, 0: 0, 14: 0, 15: 1, 29: 1, 30: 2, 179: 11, 180: 12, 181: 12, 600: 12} {
		if got := delayGroup(minutes); got != want {
			t.Errorf("a delay of %d minutes is in the interval %d, want %d", minutes, got, want)
		}
	}
	for at, want := range map[string]string{"0000": "0000-0059", "0559": "0500-0559", "2005": "2000-2059", "2359": "2300-2359", "": "", "905": ""} {
		if got := timeBlock(at); got != want {
			t.Errorf("the block of %q is %q, want %q", at, got, want)
		}
	}
	s, f := exportWorld(t)
	// UA1 leaves and lands 15 minutes late, and UA5 14 minutes late.
	s.fate.Update(f[0], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own = 15, 15, 15 })
	s.fate.Update(f[4], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own = 14, 14, 14 })
	// UA7 is a flight of a recorded day, and the world flies it as the
	// record has it: 30 minutes late out and 25 late in, 10 for weather
	// and 15 for the National Aviation System.
	f[6].Actual = &world.Actual{DepDelay: 30, ArrDelay: 25, Weather: 10, NAS: 15}
	s.Flights["UA"][6] = f[6]
	s.fate.Update(f[6], func(pf *dayplan.Flight) { pf.DepDelay, pf.ArrDelay, pf.Own = 30, 25, 30 })
	// UA2 is one too, and the world has changed its day: the record had
	// it 10 minutes late, and it is 50 late out and 40 late in.
	f[1].Actual = &world.Actual{DepDelay: 10, ArrDelay: 10, Weather: 10}
	s.Flights["UA"][1] = f[1]
	tab := seatWorld{s}.flightsTable("UA", 23*60+20, s.exportDate())
	row := func(number string) map[string]any {
		for _, r := range tab.Rows {
			if r[btsIndex["Flight_Number_Reporting_Airline"]] == number {
				out := map[string]any{}
				for i, c := range tab.Columns {
					out[c] = r[i]
				}
				return out
			}
		}
		t.Fatalf("no flight %s in the table", number)
		return nil
	}
	for number, want := range map[string]map[string]any{
		"1": {"DepDelay": 15, "DepDel15": 1, "DepartureDelayGroups": 1, "ArrDelay": 15, "ArrDel15": 1, "ArrivalDelayGroups": 1, "CarrierDelay": 15, "WeatherDelay": 0, "NASDelay": 0, "SecurityDelay": 0, "LateAircraftDelay": 0},
		"5": {"DepDelay": 14, "DepDel15": 0, "DepartureDelayGroups": 0, "ArrDelay": 14, "ArrDel15": 0, "ArrivalDelayGroups": 0, "CarrierDelay": nil, "WeatherDelay": nil, "NASDelay": nil, "SecurityDelay": nil, "LateAircraftDelay": nil},
		"7": {"DepDelay": 30, "ArrDelay": 25, "CarrierDelay": 0, "WeatherDelay": 10, "NASDelay": 15, "SecurityDelay": 0, "LateAircraftDelay": 0},
		"2": {"DepDelay": 50, "ArrDelay": 40, "CarrierDelay": 16, "WeatherDelay": 0, "NASDelay": 0, "SecurityDelay": 0, "LateAircraftDelay": 24},
	} {
		got := row(number)
		for col, v := range want {
			if got[col] != v {
				t.Errorf("UA%s has %s %v, want %v", number, col, got[col], v)
			}
		}
	}
}

// The causes of a delay are the parts of the delay that the day's plan
// names, made to sum to the arrival delay. Each cause has its share
// rounded down, and the minutes that are left go to the causes with the
// largest parts of a minute left.
func TestTheCausesOfADelay(t *testing.T) {
	for name, c := range map[string]struct {
		fate               dayplan.Flight
		carrier, nas, late int
	}{
		// 40 minutes by 20 and 30 parts of 50: 16 and 24.
		"its own and the aircraft's": {dayplan.Flight{ArrDelay: 40, Own: 20, LateAircraft: 30}, 16, 0, 24},
		// 50 minutes in 3 equal parts are 16 each and 2 over: the first 2 causes have 1 more.
		"3 equal parts": {dayplan.Flight{ArrDelay: 50, Own: 10, ATFM: 10, LateAircraft: 10}, 17, 17, 16},
		// 31 minutes by 1 and 2 parts of 3: 10 and a third, 20 and 2 thirds. The minute over goes to the larger part of a minute.
		"the larger part of a minute": {dayplan.Flight{ArrDelay: 31, Own: 1, Queue: 2}, 10, 21, 0},
		"no part named":               {dayplan.Flight{ArrDelay: 20}, 20, 0, 0},
		"no delay":                    {dayplan.Flight{ArrDelay: 0, Own: 30}, 0, 0, 0},
		"an early arrival":            {dayplan.Flight{ArrDelay: -5, Own: 30}, 0, 0, 0},
		// The wait for a crew is the carrier's.
		"a crew": {dayplan.Flight{ArrDelay: 60, Own: 10, LateCrew: 20, LateAircraft: 30}, 30, 0, 30},
		// The wait for the work on a defect is the carrier's: 80 and 20 parts of 100.
		"the work on a defect": {dayplan.Flight{ArrDelay: 100, Fix: 80, LateAircraft: 20}, 80, 0, 20},
		// Each part of the National Aviation System's: 7 parts of 5 minutes, and 5 of the carrier's.
		"the airports and the airspace": {dayplan.Flight{ArrDelay: 40, Own: 5, ATFM: 5, Queue: 5, Hold: 5, DeIce: 5, Curfew: 5, GateWait: 5, Route: 5}, 5, 35, 0},
		// A part below 0 is no part.
		"a part below 0": {dayplan.Flight{ArrDelay: 30, Own: -10, Queue: 10, LateAircraft: 20}, 0, 10, 20},
	} {
		if carrier, weather, nas, security, late := delayCauses(c.fate); weather != 0 || security != 0 {
			t.Errorf("%s: %d minutes of weather and %d of security with no drawn cause, want none", name, weather, security)
		} else if carrier != c.carrier || nas != c.nas || late != c.late || carrier+nas+late != max(c.fate.ArrDelay, 0) {
			t.Errorf("%s: the causes are %d the carrier's, %d the National Aviation System's and %d the late aircraft's; want %d, %d and %d", name, carrier, nas, late, c.carrier, c.nas, c.late)
		}
	}
	// The code of a cancellation is the plan's letter, and a cancellation
	// with no letter has it from its reason.
	for name, c := range map[string]struct {
		fate dayplan.Flight
		want string
	}{
		"the plan's letter":         {dayplan.Flight{Cancelled: true, Code: "C", Reason: "ground stop"}, "C"},
		"weather":                   {dayplan.Flight{Cancelled: true, Code: "B", Reason: "closed"}, "B"},
		"the operations centre":     {dayplan.Flight{Cancelled: true, Reason: "noc: thinned ahead of the weather"}, "B"},
		"a crew":                    {dayplan.Flight{Cancelled: true, Reason: "crew timed out"}, "A"},
		"a seat's own cancellation": {dayplan.Flight{Cancelled: true, Reason: "cancelled by operations"}, "A"},
		"a letter that is no code":  {dayplan.Flight{Cancelled: true, Code: "X", Reason: "cancelled by operations"}, "A"},
	} {
		if got := cancellationCode(c.fate); got != c.want {
			t.Errorf("%s: the code is %q, want %q", name, got, c.want)
		}
	}
}

// The export has the drawn minutes of a delay under the cause that the
// day drew: weather, the National Aviation System for the air system,
// security, and the carrier. The carrier's new time is the carrier's.
func TestTheExportHasTheDrawnCause(t *testing.T) {
	for _, c := range []struct {
		fate dayplan.Flight
		want [5]int
	}{
		{dayplan.Flight{ArrDelay: 60, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnWeather}, [5]int{0, 60, 0, 0, 0}},
		{dayplan.Flight{ArrDelay: 60, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnAirSystem}, [5]int{0, 0, 60, 0, 0}},
		{dayplan.Flight{ArrDelay: 60, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnSecurity}, [5]int{0, 0, 0, 60, 0}},
		{dayplan.Flight{ArrDelay: 60, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnCarrier}, [5]int{60, 0, 0, 0, 0}},
		{dayplan.Flight{ArrDelay: 90, Own: 90, Drawn: 60, DrawnCause: dayplan.DrawnAirSystem}, [5]int{30, 0, 60, 0, 0}},
		{dayplan.Flight{ArrDelay: 90, Own: 60, Drawn: 60, DrawnCause: dayplan.DrawnWeather, LateAircraft: 30}, [5]int{0, 60, 0, 0, 30}},
	} {
		if a, b, d, e, f := delayCauses(c.fate); [5]int{a, b, d, e, f} != c.want {
			t.Errorf("%+v: the carrier %d, weather %d, the system %d, security %d, the late aircraft %d; want %v", c.fate, a, b, d, e, f, c.want)
		}
	}
}
