package sim

import (
	"fmt"
	"math"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the time zones of the airports, where the machine has none

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/rights"
	"github.com/adamf/wholesky/internal/world"
)

// The world's side of the export (internal/airline/export.go): a
// carrier's day as tables that other tools read.
//
// The day that the world flies is read as it stands when it is asked
// for. A day that has closed is gone from the world's plan at midnight,
// so each carrier's tables are made when the day closes, with the day's
// last scorecard, and kept for the closed days that the world keeps
// (Options.KeepDays). They are kept as compressed JSON lines.

// btsColumns are the columns of the flights' table: those of "Reporting
// Carrier On-Time Performance (1987-present)" of the US Bureau of
// Transportation Statistics, in the order of the record's own file. The
// names were read on transtats.bts.gov/Fields.asp?gnoyr_VQ=FGJ and in the
// first line of a file of November 2025.
var btsColumns = []string{
	"Year", "Quarter", "Month", "DayofMonth", "DayOfWeek", "FlightDate", "Reporting_Airline", "DOT_ID_Reporting_Airline", "IATA_CODE_Reporting_Airline",
	"Tail_Number", "Flight_Number_Reporting_Airline",
	"OriginAirportID", "OriginAirportSeqID", "OriginCityMarketID", "Origin", "OriginCityName", "OriginState", "OriginStateFips", "OriginStateName", "OriginWac",
	"DestAirportID", "DestAirportSeqID", "DestCityMarketID", "Dest", "DestCityName", "DestState", "DestStateFips", "DestStateName", "DestWac",
	"CRSDepTime", "DepTime", "DepDelay", "DepDelayMinutes", "DepDel15", "DepartureDelayGroups", "DepTimeBlk", "TaxiOut", "WheelsOff", "WheelsOn", "TaxiIn",
	"CRSArrTime", "ArrTime", "ArrDelay", "ArrDelayMinutes", "ArrDel15", "ArrivalDelayGroups", "ArrTimeBlk",
	"Cancelled", "CancellationCode", "Diverted", "CRSElapsedTime", "ActualElapsedTime", "AirTime", "Flights", "Distance", "DistanceGroup",
	"CarrierDelay", "WeatherDelay", "NASDelay", "SecurityDelay", "LateAircraftDelay", "FirstDepTime", "TotalAddGTime", "LongestAddGTime",
	"DivAirportLandings", "DivReachedDest", "DivActualElapsedTime", "DivArrDelay", "DivDistance",
	"Div1Airport", "Div1AirportID", "Div1AirportSeqID", "Div1WheelsOn", "Div1TotalGTime", "Div1LongestGTime", "Div1WheelsOff", "Div1TailNum",
	"Div2Airport", "Div2AirportID", "Div2AirportSeqID", "Div2WheelsOn", "Div2TotalGTime", "Div2LongestGTime", "Div2WheelsOff", "Div2TailNum",
	"Div3Airport", "Div3AirportID", "Div3AirportSeqID", "Div3WheelsOn", "Div3TotalGTime", "Div3LongestGTime", "Div3WheelsOff", "Div3TailNum",
	"Div4Airport", "Div4AirportID", "Div4AirportSeqID", "Div4WheelsOn", "Div4TotalGTime", "Div4LongestGTime", "Div4WheelsOff", "Div4TailNum",
	"Div5Airport", "Div5AirportID", "Div5AirportSeqID", "Div5WheelsOn", "Div5TotalGTime", "Div5LongestGTime", "Div5WheelsOff", "Div5TailNum",
}

// btsIndex is the place of each column of the flights' table.
var btsIndex = func() map[string]int {
	out := make(map[string]int, len(btsColumns))
	for i, c := range btsColumns {
		out[c] = i
	}
	return out
}()

// BTSEmpty are the columns of the flights' table that the world cannot
// fill, and leaves empty in each row: the identifiers that the US
// Department of Transportation gives a carrier, an airport and a city,
// the state of an airport, the gate returns, and what a diverted flight
// did after it landed at the other airport.
var BTSEmpty = []string{
	"DOT_ID_Reporting_Airline",
	"OriginAirportID", "OriginAirportSeqID", "OriginCityMarketID", "OriginState", "OriginStateFips", "OriginStateName", "OriginWac",
	"DestAirportID", "DestAirportSeqID", "DestCityMarketID", "DestState", "DestStateFips", "DestStateName", "DestWac",
	"FirstDepTime", "TotalAddGTime", "LongestAddGTime",
	"DivReachedDest", "DivActualElapsedTime", "DivArrDelay",
	"Div1AirportID", "Div1AirportSeqID", "Div1WheelsOn", "Div1TotalGTime", "Div1LongestGTime", "Div1WheelsOff", "Div1TailNum",
	"Div2Airport", "Div2AirportID", "Div2AirportSeqID", "Div2WheelsOn", "Div2TotalGTime", "Div2LongestGTime", "Div2WheelsOff", "Div2TailNum",
	"Div3Airport", "Div3AirportID", "Div3AirportSeqID", "Div3WheelsOn", "Div3TotalGTime", "Div3LongestGTime", "Div3WheelsOff", "Div3TailNum",
	"Div4Airport", "Div4AirportID", "Div4AirportSeqID", "Div4WheelsOn", "Div4TotalGTime", "Div4LongestGTime", "Div4WheelsOff", "Div4TailNum",
	"Div5Airport", "Div5AirportID", "Div5AirportSeqID", "Div5WheelsOn", "Div5TotalGTime", "Div5LongestGTime", "Div5WheelsOff", "Div5TailNum",
}

// delayCoded is the least arrival delay, in minutes, for which the
// record has the causes of a delay: 14 CFR 234.4(j).
const delayCoded = 15

// exportStore keeps the tables of the closed days.
type exportStore struct {
	mu sync.Mutex
	// days is each closed day's tables, by carrier and by set.
	days map[int64]map[string]map[string]airline.PackedTable
	// zones is each time zone that was asked for, by its name.
	zones map[string]*time.Location
}

// zone is the time zone of an airport, or UTC for an airport whose zone
// the world does not know.
func (s *Sim) zone(iata string) *time.Location {
	ap, ok := s.airports[iata]
	if !ok || ap.TZ == "" {
		return time.UTC
	}
	s.exports.mu.Lock()
	defer s.exports.mu.Unlock()
	if loc, ok := s.exports.zones[ap.TZ]; ok {
		return loc
	}
	loc, err := time.LoadLocation(ap.TZ)
	if err != nil {
		loc = time.UTC
	}
	if s.exports.zones == nil {
		s.exports.zones = map[string]*time.Location{}
	}
	s.exports.zones[ap.TZ] = loc
	return loc
}

// hhmmAt is a minute of the world's day as the local time of an airport,
// HHMM.
func (s *Sim) hhmmAt(day time.Time, minute int, iata string) string {
	return day.Add(time.Duration(minute) * time.Minute).In(s.zone(iata)).Format("1504")
}

// delayGroup is the number of a delay's interval of 15 minutes, as the
// record has it: from -2 for a flight more than 15 minutes early to 12
// for a delay of 180 minutes or more.
func delayGroup(minutes int) int {
	return max(-2, min(12, int(math.Floor(float64(minutes)/15))))
}

// timeBlock is the hour of a local time HHMM as the record's block of
// departure or arrival times: 2000-2059.
func timeBlock(hhmm string) string {
	if len(hhmm) != 4 {
		return ""
	}
	return hhmm[:2] + "00-" + hhmm[:2] + "59"
}

// delayCauses divides a flight's arrival delay among the causes that the
// record has, by the parts of the delay that the day's plan names. The
// parts are weights: the 3 causes sum to the arrival delay.
//
// The carrier's cause is the flight's own delay, its wait for a crew and
// its wait at the gate for the work on a defect of its aircraft.
// The National Aviation System's is the slot or the program of flow
// management, the queue for the runway and the hold at the gate for it,
// de-icing, a night rule, the wait for a gate and a route around an
// airspace: 14 CFR 234.4(i)(3) names weather that is not extreme, airport
// operations, heavy traffic volume and air traffic control. The late
// aircraft's is the part that the inbound aircraft brought. A delay with
// no part named is the carrier's.
func delayCauses(fate dayplan.Flight) (carrier, weather, nas, security, late int) {
	total := fate.ArrDelay
	if total <= 0 {
		return 0, 0, 0, 0, 0
	}
	// The drawn minutes of the flight's own delay have the cause that the
	// day drew (dayplan.Flight.DrawnCause), and the others are the
	// carrier's.
	own := max(fate.Own, 0)
	drawn := [5]int{}
	switch d := min(own, max(fate.Drawn, 0)); fate.DrawnCause {
	case dayplan.DrawnWeather:
		drawn[1] = d
	case dayplan.DrawnAirSystem:
		drawn[2] = d
	case dayplan.DrawnSecurity:
		drawn[3] = d
	}
	w := [5]int{
		own - drawn[1] - drawn[2] - drawn[3] + max(fate.LateCrew, 0) + max(fate.Fix, 0),
		drawn[1],
		max(fate.ATFM, 0) + max(fate.Queue, 0) + max(fate.Hold, 0) + max(fate.DeIce, 0) + max(fate.Curfew, 0) + max(fate.GateWait, 0) + max(fate.Route, 0) + drawn[2],
		drawn[3],
		max(fate.LateAircraft, 0),
	}
	sum := w[0] + w[1] + w[2] + w[3] + w[4]
	if sum == 0 {
		return total, 0, 0, 0, 0
	}
	// Each cause has its share rounded down, and the minutes that are
	// left go to the causes with the largest parts of a minute left.
	var out [5]int
	type rest struct{ i, left int }
	var rests []rest
	given := 0
	for i := range w {
		out[i] = total * w[i] / sum
		given += out[i]
		rests = append(rests, rest{i, total * w[i] % sum})
	}
	sort.SliceStable(rests, func(a, b int) bool { return rests[a].left > rests[b].left })
	for k := 0; k < total-given; k++ {
		out[rests[k%5].i]++
	}
	return out[0], out[1], out[2], out[3], out[4]
}

// cancellationCode is the record's letter for a cancelled flight: A for
// the carrier, B for weather and C for the National Aviation System
// (14 CFR 234.4(h)). The plan has the letter for most cancellations. One
// with no letter is the weather's when the operations centre cancelled
// it ahead of weather, and else the carrier's.
func cancellationCode(fate dayplan.Flight) string {
	switch fate.Code {
	case "A", "B", "C", "D":
		return fate.Code
	}
	if ownCause(fate) == rights.Weather {
		return "B"
	}
	return "A"
}

// exportDate is the date of the day that the world flies.
func (s *Sim) exportDate() time.Time {
	_, date := s.Day()
	return time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.UTC)
}

// flightsTable is a carrier's flights of the day as the on-time record
// has them, as the day stands at a minute of the clock.
func (w seatWorld) flightsTable(code string, pos float64, date time.Time) *airline.Table {
	s := w.s
	t := &airline.Table{Name: "flights", Columns: btsColumns}
	flights := append([]world.Flight(nil), s.flying(code)...)
	sort.SliceStable(flights, func(i, j int) bool {
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin < flights[j].DepMin
		}
		return flights[i].Number+flights[i].From < flights[j].Number+flights[j].From
	})
	for _, f := range flights {
		fate := s.fateOf(f)
		status := w.flightStatus(f, fate, pos)
		row := make([]any, len(btsColumns))
		set := func(col string, v any) { row[btsIndex[col]] = v }
		// The date is that of the scheduled departure at the origin.
		local := date.Add(time.Duration(f.DepMin) * time.Minute).In(s.zone(f.From))
		set("Year", local.Year())
		set("Quarter", (int(local.Month())+2)/3)
		set("Month", int(local.Month()))
		set("DayofMonth", local.Day())
		// The record counts the days of the week from Monday, which is 1.
		set("DayOfWeek", (int(local.Weekday())+6)%7+1)
		set("FlightDate", local.Format("2006-01-02"))
		set("Reporting_Airline", f.Carrier)
		set("IATA_CODE_Reporting_Airline", f.Carrier)
		set("Tail_Number", s.reg(f))
		set("Flight_Number_Reporting_Airline", strings.TrimLeft(f.Number, "0"))
		set("Origin", f.From)
		set("OriginCityName", s.airports[f.From].City)
		set("Dest", f.To)
		set("DestCityName", s.airports[f.To].City)
		crsDep, crsArr := s.hhmmAt(date, f.DepMin, f.From), s.hhmmAt(date, f.ArrMin, f.To)
		set("CRSDepTime", crsDep)
		set("DepTimeBlk", timeBlock(crsDep))
		set("CRSArrTime", crsArr)
		set("ArrTimeBlk", timeBlock(crsArr))
		set("CRSElapsedTime", f.ArrMin-f.DepMin)
		set("Flights", 1)
		miles := int(math.Round(float64(f.KM) * milesPerKM))
		set("Distance", miles)
		set("DistanceGroup", miles/250+1)
		set("Cancelled", 0)
		set("Diverted", 0)
		set("DivAirportLandings", 0)
		switch status {
		case "cancelled":
			set("Cancelled", 1)
			set("CancellationCode", cancellationCode(fate))
		case "departed", "landed":
			out, in := s.taxi(f)
			dep := f.DepMin + fate.DepDelay
			set("DepTime", s.hhmmAt(date, dep, f.From))
			set("DepDelay", fate.DepDelay)
			set("DepDelayMinutes", max(fate.DepDelay, 0))
			set("DepDel15", b2i(fate.DepDelay >= 15))
			set("DepartureDelayGroups", delayGroup(fate.DepDelay))
			set("TaxiOut", out)
			set("WheelsOff", s.hhmmAt(date, dep+out, f.From))
			divert := fate.Divert
			if divert == "" && f.Actual != nil && f.Actual.Diverted {
				// A flight that the record of a recorded day diverted.
				divert = f.Actual.DivertedTo
			}
			if divert != "" || (f.Actual != nil && f.Actual.Diverted) {
				// The record has no arrival for a flight that lands at
				// another airport: it names the airport.
				set("Diverted", 1)
				set("DivAirportLandings", 1)
				if divert != "" {
					set("Div1Airport", divert)
				}
				if at, ok := s.airports[divert]; ok {
					to := s.airports[f.To]
					set("DivDistance", int(math.Round(world.Haversine(at.Lat, at.Lon, to.Lat, to.Lon)*milesPerKM)))
				}
				break
			}
			if status != "landed" {
				break
			}
			arr := f.ArrMin + fate.ArrDelay
			set("ArrTime", s.hhmmAt(date, arr, f.To))
			set("ArrDelay", fate.ArrDelay)
			set("ArrDelayMinutes", max(fate.ArrDelay, 0))
			set("ArrDel15", b2i(fate.ArrDelay >= 15))
			set("ArrivalDelayGroups", delayGroup(fate.ArrDelay))
			set("TaxiIn", in)
			set("WheelsOn", s.hhmmAt(date, arr-in, f.To))
			set("ActualElapsedTime", arr-dep)
			set("AirTime", arr-dep-out-in)
			if fate.ArrDelay >= delayCoded {
				carrier, weather, nas, security, late := 0, 0, 0, 0, 0
				if a := f.Actual; a != nil && a.DepDelay == fate.DepDelay && a.ArrDelay == fate.ArrDelay && a.Carrier+a.Weather+a.NAS+a.Security+a.LateAircraft > 0 {
					// The flight of a recorded day that the world flew as
					// the record has it: the causes are the record's own.
					carrier, weather, nas, security, late = a.Carrier, a.Weather, a.NAS, a.Security, a.LateAircraft
				} else {
					carrier, weather, nas, security, late = delayCauses(fate)
				}
				set("CarrierDelay", carrier)
				set("WeatherDelay", weather)
				set("NASDelay", nas)
				set("SecurityDelay", security)
				set("LateAircraftDelay", late)
			}
		}
		t.Rows = append(t.Rows, row)
	}
	return t
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// faresOf is the fares of a carrier's flights that have left or were
// cancelled, at a minute of the clock: the part of the scorecard's
// revenue that the legs' own fares are.
func (w seatWorld) faresOf(code string, pos float64) int64 {
	var cents int64
	for _, f := range w.s.flying(code) {
		switch w.flightStatus(f, w.s.fateOf(f), pos) {
		case "cancelled", "departed", "landed":
			cents += w.s.legRevenue(f)
		}
	}
	return cents
}

// scorecardTable is a scorecard in 1 row.
func (w seatWorld) scorecardTable(code string, sc airline.Scorecard, day int64, date time.Time, pos float64, closed bool) *airline.Table {
	fares := w.faresOf(code, pos)
	minute := int(math.Min(pos, float64(w.s.dayEnds(code))))
	cols := []string{"day", "date", "carrier", "closed", "minute",
		"flights", "flown", "cancelled", "remaining", "on_time", "otp", "delay_min", "passengers", "seats", "load_factor",
		"revenue_cents", "fares_cents", "other_revenue_cents", "unflown_cents", "cost_cents", "profit_cents", "margin", "score",
		"ancillary_cents", "tickets", "taxes_collected_cents", "kept_from_partners_cents", "paid_to_partners_cents", "joint_venture_cents",
		"bags_rushed", "bags_mishandled", "slots", "reserves", "misconnected", "denied", "volunteers", "decisions", "defaulted",
		"moved_up", "moved_down", "upgrades_sold", "upgrade_cents", "upgrades_given"}
	row := []any{day, date.Format("2006-01-02"), code, closed, minute,
		sc.Flights, sc.Flown, sc.Cancelled, sc.Remaining, sc.OnTime, sc.OTP, sc.DelayMin, sc.Passengers, sc.Seats, sc.LoadFactor,
		sc.Revenue, fares, sc.Revenue - fares, sc.Unflown, sc.Cost, sc.Profit, sc.Margin, sc.Score,
		sc.Ancillary, sc.Sales.Tickets, sc.Sales.Taxes, sc.Sales.Kept, sc.Sales.Paid, sc.Sales.Pooled,
		sc.Bags.Rushed, sc.Bags.Mishandled, sc.Slots, sc.Reserves, sc.Misconnected, sc.Denied, sc.Volunteers, sc.Decisions, sc.Defaulted,
		sc.Cabins.MovedUp, sc.Cabins.MovedDown, sc.Cabins.UpgradesSold, sc.Cabins.UpgradeCents, sc.Cabins.UpgradesGiven}
	return &airline.Table{Name: "scorecard", Columns: cols, Rows: [][]any{row}}
}

// costsTable is a scorecard's cost lines, the largest first.
func costsTable(code string, sc airline.Scorecard, day int64, date time.Time) *airline.Table {
	t := &airline.Table{Name: "costs", Columns: []string{"day", "date", "carrier", "line", "cents"}}
	lines := make([]string, 0, len(sc.Costs))
	for line := range sc.Costs {
		lines = append(lines, line)
	}
	sort.Slice(lines, func(i, j int) bool {
		if sc.Costs[lines[i]] != sc.Costs[lines[j]] {
			return sc.Costs[lines[i]] > sc.Costs[lines[j]]
		}
		return lines[i] < lines[j]
	})
	for _, line := range lines {
		t.Rows = append(t.Rows, []any{day, date.Format("2006-01-02"), code, line, sc.Costs[line]})
	}
	return t
}

// bookingsTable is the bookings of a carrier's flights: a row for each
// flight, a row for each class that has passengers, and a row for each
// brand that the flight's booking window sold.
func (w seatWorld) bookingsTable(code string, day int64, date time.Time, pos float64) *airline.Table {
	s := w.s
	t := &airline.Table{Name: "bookings", Columns: []string{"day", "date", "carrier", "flight", "origin", "dest", "std", "status", "by", "cabin", "code", "passengers", "seats", "fares_cents"}}
	tenant := s.Tenants[code]
	own := tenant != nil && tenant.Inventory != nil && !s.External(code)
	wire := strings.ToUpper(s.dateOf(code).Format("02Jan"))
	flights := append([]world.Flight(nil), s.flying(code)...)
	sort.SliceStable(flights, func(i, j int) bool {
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin < flights[j].DepMin
		}
		return flights[i].Number+flights[i].From < flights[j].Number+flights[j].From
	})
	for _, f := range flights {
		fate := s.fateOf(f)
		status := w.flightStatus(f, fate, pos)
		booked, seats := w.booked(f)
		head := []any{day, date.Format("2006-01-02"), code, f.Carrier + f.Number, f.From, f.To, hhmm(f.DepMin), status}
		row := func(by, cabin, code string, passengers int, seats, fares any) {
			t.Rows = append(t.Rows, append(append([]any(nil), head...), by, cabin, code, passengers, seats, fares))
		}
		row("flight", "", "", booked, seats, s.legRevenue(f))
		s.rev.mu.RLock()
		window, windowed := s.rev.window[legName(f.Carrier, f.Number, f.From)]
		s.rev.mu.RUnlock()
		if own {
			// The carrier's own inventory has the passengers who hold a
			// seat in each class now.
			cabins := s.cabinsOf(f)
			comps := make([]string, 0, len(cabins))
			for comp := range cabins {
				comps = append(comps, comp)
			}
			sort.Strings(comps)
			for _, comp := range comps {
				sold := tenant.Inventory.SoldByClass(f.Carrier, f.Number, wire, f.From, comp)
				classes := make([]string, 0, len(sold))
				for class, n := range sold {
					if n > 0 {
						classes = append(classes, class)
					}
				}
				sort.Strings(classes)
				for _, class := range classes {
					row("class", comp, class, sold[class], nil, nil)
				}
			}
		} else if windowed {
			classes := make([]string, 0, len(window.Classes))
			for class, n := range window.Classes {
				if n > 0 {
					classes = append(classes, class)
				}
			}
			sort.Strings(classes)
			for _, class := range classes {
				row("class", "", class, window.Classes[class], nil, nil)
			}
		}
		if windowed {
			brands := make([]string, 0, len(window.Brands))
			for b := range window.Brands {
				brands = append(brands, b)
			}
			sort.Strings(brands)
			for _, b := range brands {
				row("brand", "", b, window.Brands[b].Seats, nil, window.Brands[b].Fares)
			}
		}
	}
	return t
}

// exportOf is 1 set of a carrier's day as it stands at a minute of the
// clock, with the scorecard of that minute.
func (w seatWorld) exportOf(code, set string, sc airline.Scorecard, day int64, date time.Time, pos float64, closed bool) (*airline.Table, error) {
	switch set {
	case "flights":
		return w.flightsTable(code, pos, date), nil
	case "scorecard":
		return w.scorecardTable(code, sc, day, date, pos, closed), nil
	case "costs":
		return costsTable(code, sc, day, date), nil
	case "bookings":
		return w.bookingsTable(code, day, date, pos), nil
	}
	return nil, fmt.Errorf("no export %q", set)
}

// worldSets are the sets of the export that the world makes from its own
// data. The decisions and the audit are the seats' server's.
var worldSets = []string{"flights", "scorecard", "costs", "bookings"}

// Export implements airline.Exporter: 1 set of a carrier's day. The day
// that the world flies is read as it stands, and a closed day is as it
// was kept when it closed.
func (w seatWorld) Export(carrier, set string, day int64) (*airline.Table, error) {
	s := w.s
	code := strings.ToUpper(carrier)
	if len(s.timetable(code)) == 0 || !s.planned() {
		return nil, fmt.Errorf("no carrier %s on this machine", code)
	}
	if today := s.dayOf(carrier); day < 0 || day == today {
		pos := w.at(code)
		var sc airline.Scorecard
		if set == "scorecard" || set == "costs" {
			sc = w.scoreAt(code, pos)
		}
		return w.exportOf(code, set, sc, today, s.exportDate(), pos, false)
	}
	s.exports.mu.Lock()
	packed, ok := s.exports.days[day][code][set]
	s.exports.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("the world does not have %s of day %d of %s", set, day, code)
	}
	return packed.Unpack()
}

// ExportDays implements airline.Exporter: the days of a carrier that the
// world can export.
func (w seatWorld) ExportDays(carrier string) (airline.ExportDays, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	if len(s.timetable(code)) == 0 || !s.planned() {
		return airline.ExportDays{}, false
	}
	out := airline.ExportDays{Day: s.dayOf(carrier), Date: s.exportDate().Format("2006-01-02"), Closed: []int64{}, KeepDays: s.keepDays()}
	s.exports.mu.Lock()
	for day, carriers := range s.exports.days {
		if sets, ok := carriers[code]; ok {
			out.Closed = append(out.Closed, day)
			for _, p := range sets {
				out.Bytes += len(p.Lines)
			}
		}
	}
	s.exports.mu.Unlock()
	sort.Slice(out.Closed, func(i, j int) bool { return out.Closed[i] > out.Closed[j] })
	return out, true
}

// keepExports keeps each carrier's tables of the day that closes, with
// the scorecards that the day closed with, and lets go of the days that
// are older than the world keeps. It runs before the plan of the new day
// is built. It reports the bytes that the day's tables take.
func (s *Sim) keepExports(day int64, scores map[string]airline.Scorecard) int {
	keep := s.keepDays()
	if keep <= 0 || !s.planned() {
		return 0
	}
	w := seatWorld{s}
	date := s.exportDate()
	kept := map[string]map[string]airline.PackedTable{}
	bytes := 0
	// The clock is held while the day closes, so the carriers' tables are
	// made side by side: a carrier of 2,330 flights takes 0.3 s.
	var mu sync.Mutex
	var wg sync.WaitGroup
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	for code, sc := range scores {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			sets := map[string]airline.PackedTable{}
			size := 0
			for _, set := range worldSets {
				t, err := w.exportOf(code, set, sc, day, date, s.closePos(code), true)
				if err != nil {
					continue
				}
				p, err := t.Pack()
				if err != nil {
					s.log.Warn("a table of the closed day was not kept", "carrier", code, "set", set, "err", err)
					continue
				}
				sets[set] = p
				size += len(p.Lines)
			}
			mu.Lock()
			kept[code] = sets
			bytes += size
			mu.Unlock()
		}()
	}
	wg.Wait()
	s.exports.mu.Lock()
	defer s.exports.mu.Unlock()
	if s.exports.days == nil {
		s.exports.days = map[int64]map[string]map[string]airline.PackedTable{}
	}
	// The carriers of a world by the local clock close 1 day of the world
	// at their own minutes: the day has the tables of each of them.
	if s.exports.days[day] == nil {
		s.exports.days[day] = map[string]map[string]airline.PackedTable{}
	}
	for code, sets := range kept {
		s.exports.days[day][code] = sets
	}
	for d := range s.exports.days {
		if d <= day-int64(keep) {
			delete(s.exports.days, d)
		}
	}
	return bytes
}
