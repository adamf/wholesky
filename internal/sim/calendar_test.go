package sim

import (
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/distribution"
	"github.com/adamf/wholesky/internal/groups"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/noc"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/world"

	"github.com/adamf/jetway/pkg/irops"
	"github.com/adamf/jetway/pkg/pnr"
)

// A carrier's schedule by the day of the week. UA has 4 flights of 160
// seats that fly each day and 4 that do not fly on Tuesday and Saturday:
// to Denver and back, and to Detroit and back. 26 January 2027 is a
// Tuesday: 4 flights fly and 4 are off. The week has 8 flights and 1,280
// seats on each day but Tuesday and Saturday, which have 4 and 640. The
// travellers of the Tuesday are 1.2166 of an ordinary day on business
// and 0.6967 on leisure, for each seat of the schedule: 1.0925 and 0.6256
// by the count, over the 0.898 of the seats that the airlines fly in
// January. The day is quiet.
func TestACarriersScheduleByTheDayOfTheWeek(t *testing.T) {
	leg := func(n, from, to string, dep int, tail, days string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: "738", Seats: 160, Days: days}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 6*60, "N1", ""), leg("0002", "BOS", "ORD", 9*60, "N1", ""),
		leg("0003", "ORD", "DEN", 12*60, "N1", "13457"), leg("0004", "DEN", "ORD", 15*60, "N1", "13457"),
		leg("0005", "ORD", "BOS", 18*60, "N1", ""), leg("0006", "BOS", "ORD", 21*60, "N1", ""),
		leg("0011", "ORD", "DTW", 9*60, "N2", "13457"), leg("0012", "DTW", "ORD", 12*60, "N2", "13457"),
	}}
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]}, calendar: true,
		fate:    dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Calendar: tuesday}),
		Flights: map[string][]world.Flight{"UA": m.Flights}, Airline: airline.New(time.Second)}
	w := seatWorld{s}
	v, ok := w.Schedule("ua")
	if !ok {
		t.Fatal("UA has no schedule")
	}
	got := v.(scheduleView)
	if !got.Calendar || got.Date != "2027-01-26" || got.Weekday != "Tuesday" || got.Flying != 4 || got.Off != 4 {
		t.Errorf("the day of the schedule: %+v", got)
	}
	for i, d := range got.Week {
		flights, seats := 8, 1280
		if i == 1 || i == 5 {
			flights, seats = 4, 640
		}
		if d.Flights != flights || d.Seats != seats || d.Day != weekdayNames[i] || d.Digit != string(rune('1'+i)) {
			t.Errorf("%s: %+v, want %d flights and %d seats", weekdayNames[i], d, flights, seats)
		}
	}
	// The 4 services in the order of their airports: Denver to Chicago,
	// Detroit to Chicago, Chicago to Denver, Chicago to Detroit.
	if len(got.Services) != 4 || got.Services[0].From != "DEN" || got.Services[0].Days != "13457" || strings.Join(got.Services[2].Flights, ",") != "UA0003" ||
		got.Services[3].To != "DTW" || strings.Join(got.Services[3].Flights, ",") != "UA0011" || got.ServicesMore != 0 {
		t.Errorf("the services that do not fly each day: %+v", got.Services)
	}
	if got.Demand == nil || math.Abs(got.Demand.Business-1.2166) > 0.001 || math.Abs(got.Demand.Leisure-0.6967) > 0.001 || got.Demand.Kind != market.Quiet {
		t.Errorf("the travellers of the Tuesday: %+v", got.Demand)
	}
	// A flight that is off has the status off at each minute of the day, is
	// not offered, and is not in the day's fill.
	off, on := m.Flights[2], m.Flights[0]
	for _, pos := range []float64{0, 12 * 60, 23 * 60} {
		if st := w.flightStatus(off, s.fate.Of(off), pos); st != "off" {
			t.Errorf("UA3 at minute %.0f has the status %q", pos, st)
		}
	}
	if st := w.flightStatus(on, s.fate.Of(on), 0); st != "scheduled" {
		t.Errorf("UA1 at midnight has the status %q", st)
	}
	if !s.notFlying(off) || s.notFlying(on) {
		t.Errorf("UA3 is offered: %v; UA1 is not offered: %v", !s.notFlying(off), s.notFlying(on))
	}
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	if n := len(s.flightsOn(s.calendarDay())); n != 4 {
		t.Errorf("the fill of the Tuesday has %d flights, want 4", n)
	}
	if n := len(s.flightsOn(tuesday.AddDate(0, 0, 1))); n != 8 {
		t.Errorf("the fill of a Wednesday has %d flights, want 8", n)
	}
	if n := len(s.flightsOn(time.Time{})); n != 8 {
		t.Errorf("the fill of a day with no calendar has %d flights, want 8", n)
	}
	// A flight of a Tuesday only is in the fill of a Tuesday and of a day
	// with no calendar, and not in that of a Wednesday. A carrier that
	// this machine does not run has no flight in the fill.
	only := &Sim{Tenants: map[string]*host.Tenant{"UA": nil}, Flights: map[string][]world.Flight{
		"UA": {{Carrier: "UA", Number: "0020", Days: "2"}}, "DL": {{Carrier: "DL", Number: "0030"}}}}
	for _, c := range []struct {
		day  time.Time
		want int
	}{{tuesday, 1}, {tuesday.AddDate(0, 0, 1), 0}, {time.Time{}, 1}} {
		if fl := only.flightsOn(c.day); len(fl) != c.want || (len(fl) == 1 && fl[0].Carrier != "UA") {
			t.Errorf("the fill of %s has %+v, want %d flights of UA", c.day.Format("Monday"), fl, c.want)
		}
	}
	// The route of the world's server has the view.
	srv := &airline.Server{Reg: s.Airline, World: &lobbyCache{inner: w}}
	mux := http.NewServeMux()
	srv.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/UA/schedule", nil))
	var body struct {
		Weekday string `json:"weekday"`
		Off     int    `json:"off_today"`
		Week    []struct {
			Flights int `json:"flights"`
		} `json:"week"`
		Demand struct {
			Kind string `json:"kind_of_day"`
		} `json:"demand"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || body.Weekday != "Tuesday" || body.Off != 4 || len(body.Week) != 7 || body.Week[1].Flights != 4 || body.Demand.Kind != "quiet" {
		t.Errorf("GET /carrier/UA/schedule: %d %s (%v)", rec.Code, rec.Body.String(), err)
	}

	// In a world whose calendar does not count, the plan has no date and
	// each flight flies.
	plain := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: s.carriers,
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: s.Flights, Airline: airline.New(time.Second)}
	pv, _ := seatWorld{plain}.Schedule("UA")
	if p := pv.(scheduleView); p.Calendar || p.Date != "" || p.Flying != 8 || p.Off != 0 || p.Demand != nil || !strings.HasPrefix(p.Note, "This world flies each flight on each day") {
		t.Errorf("the schedule of a world with no calendar: %+v", p)
	}
	if plain.notFlying(off) || !plain.calendarDay().IsZero() {
		t.Error("a world with no calendar has a flight that is off")
	}
}

// A world with a calendar flies a flight on its days. The world starts on
// Tuesday 26 January 2027. A flight that does not fly on a Tuesday is on
// the board with the status off, the scorecard does not count it, a lever
// on it is refused, and the day's loop announces no cancellation of it.
// The next day is a Wednesday, and the flight flies. A carrier orders a
// service for Monday, Wednesday and Friday, and each flight of the service
// has those days.
func TestAWorldFliesAFlightOnItsDays(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := testContext(t)
	defer cancel()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep", Calendar: true, EconomyStart: tuesday})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	w := seatWorld{s}
	if got := s.calendarDay(); !got.Equal(tuesday) {
		t.Fatalf("the world flies %s, want Tuesday 26 January 2027", got.Format("Monday 2 January 2006"))
	}
	// The first flight of the schedule that does not fly on a Tuesday, and
	// the count of its carrier's flights that do.
	var off world.Flight
	for _, f := range m.Flights {
		if _, runs := s.Tenants[f.Carrier]; runs && f.Days == "13457" {
			off = f
			break
		}
	}
	if off.Carrier == "" {
		t.Fatal("the small world has no flight of the days 13457")
	}
	code, flying, quiet := off.Carrier, 0, 0
	for _, f := range s.Flights[code] {
		if f.Days == "" {
			flying++
		} else {
			quiet++
		}
	}
	board := map[string]airline.FlightState{}
	for _, st := range w.Flights(code) {
		board[st.Flight+"/"+st.From] = st
	}
	st := board[off.Carrier+off.Number+"/"+off.From]
	if st.Status != "off" || st.Off != "not flown on a Tuesday" || st.Days != "13457" || st.Cancelled != "" || st.Booked != 0 {
		t.Errorf("the board has the flight as %+v", st)
	}
	offs := 0
	for _, b := range board {
		if b.Status == "off" {
			offs++
		}
	}
	if offs != quiet || len(board) != flying+quiet {
		t.Errorf("the board has %d flights off of %d, want %d of %d", offs, len(board), quiet, flying+quiet)
	}
	// A flight that is off is no cancellation. A flight that the plan of
	// the day cancels for a cause is one, from 2 hours before it was to
	// leave: the day of a test draws its own defects and weather, and on
	// some days 1 flight of this carrier has no aircraft before 1200. The
	// test counts those from the plan, and holds that the scorecard and
	// the operations centre count them and no flight that is off. Until
	// 1 January 2027 it wanted 0, which was true of the days and the
	// schedule that it was written with.
	cancelled := 0
	for _, f := range s.flying(code) {
		if a := s.fateOf(f); a.Cancelled && !a.Off && f.DepMin-120 <= 12*60 {
			cancelled++
		}
	}
	if sc := w.scoreAt(code, 12*60); sc.Flights != flying || sc.Cancelled != cancelled {
		t.Errorf("the scorecard counts %d flights and %d cancelled, want %d and the %d that the plan cancelled for a cause", sc.Flights, sc.Cancelled, flying, cancelled)
	}
	// The operations centre counts the flights of the Tuesday, and a
	// weather system over the airport where the flight would land has the
	// arrivals of the Tuesday.
	// The operations centre counts at the clock's minute, as the
	// scorecard above counts at 1200: a flight that the plan cancels is
	// a cancellation from 2 hours before it was to leave. The test sets
	// the clock. With the clock of the wall, the count was of the hour
	// at which the test ran.
	s.clock.Sync(time.Now(), 12*60, 0)
	nv, ok := w.NOC(code)
	if d := nv.(nocView).Day; !ok || d.Flights != flying || d.Cancelled != cancelled {
		t.Errorf("the operations centre counts %d flights and %d cancelled, want %d and the %d that the plan cancelled for a cause", d.Flights, d.Cancelled, flying, cancelled)
	}
	// The lobby and the front door count the flights of the Tuesday too,
	// as the scorecard does.
	for _, c := range w.OwnCarriers() {
		if c.Code == code && c.Flights != flying {
			t.Errorf("the lobby has %d flights for %s, want the %d of a Tuesday", c.Flights, code, flying)
		}
	}
	ofTheDay := 0
	for _, f := range m.Flights {
		if f.Flies(time.Tuesday) {
			ofTheDay++
		}
	}
	if got := s.World().Flights; got != ofTheDay || ofTheDay == len(m.Flights) {
		t.Errorf("the front door has %d flights, want the %d of a Tuesday of the schedule's %d", got, ofTheDay, len(m.Flights))
	}
	all := dayplan.Cell{Airports: []string{off.To}, Start: 0, End: 2 * 24 * 60}
	arrivals := 0
	for _, f := range s.Flights[code] {
		if f.To == off.To && f.Days == "" {
			arrivals++
		}
	}
	if got := s.arrivalsUnder(code, all); got != arrivals {
		t.Errorf("%d flights of %s arrive at %s under a system of the whole day, want the %d of a Tuesday", got, code, off.To, arrivals)
	}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "cancel", Flight: off.Carrier + off.Number, Board: off.From}); err == nil || !strings.Contains(err.Error(), "not flown on a Tuesday") || !strings.Contains(err.Error(), "13457") {
		t.Errorf("a cancellation of a flight that is off: %v", err)
	}
	// Each lever that names a flight refuses one that is off: the levers
	// of operations, of the aircraft and the crews, of the seats for
	// sale, of the passengers and of the slots. Before, only the first
	// group was refused. A lever that names a second flight refuses it
	// too, and so does an aircraft that the world makes technical.
	var flies world.Flight
	for _, f := range s.Flights[code] {
		if f.Days == "" && f.DepMin > 14*60 {
			flies = f
			break
		}
	}
	name, other := off.Carrier+off.Number, flies.Carrier+flies.Number
	for _, a := range []airline.Action{
		{Kind: "delay", Flight: name, Board: off.From, Minutes: 30},
		{Kind: "authorize", Flight: name, Board: off.From, Class: "Y", Count: 10},
		{Kind: "capacity", Flight: name, Board: off.From, Class: "Y", Count: 10},
		{Kind: "lift", Flight: name, Board: off.From},
		{Kind: "swap", Flight: name, Board: off.From, With: other, WithBoard: flies.From},
		{Kind: "swap", Flight: other, Board: flies.From, With: name, WithBoard: off.From},
		{Kind: "ferry", Flight: name, Board: off.From},
		{Kind: "position", Flight: name, Board: off.From, From: s.carriers[code].Hub},
		{Kind: "reaccommodate", Flight: name, Board: off.From, Policy: "own"},
		{Kind: "reroute", Flight: name, Board: off.From, Choice: "file"},
		{Kind: "subs", Flight: name, Board: off.From, With: other, WithBoard: flies.From},
		{Kind: "moveup", Flight: other, Board: flies.From, With: name, WithBoard: off.From},
	} {
		if _, err := w.Act(ctx, code, a); err == nil || !strings.Contains(err.Error(), "not flown on a Tuesday") || !strings.Contains(err.Error(), "13457") {
			t.Errorf("the lever %s on %s with %s: %v", a.Kind, a.Flight, a.With, err)
		}
	}
	if _, err := s.inject(ctx, nocEvent{Kind: "aog", Carrier: code, Flight: name, Board: off.From}); err == nil || !strings.Contains(err.Error(), "not flown on a Tuesday") {
		t.Errorf("an aircraft that goes technical before a flight that is off: %v", err)
	}
	if fate := s.fate.Of(off); fate.Own != 0 || fate.DepDelay != 0 {
		t.Errorf("the flight that is off has a delay: %+v", fate)
	}
	// The revenue desk has the flights of the Tuesday: its count, its
	// markets and its list. A flight that is off has no classes on sale,
	// and the desk has no view of it.
	rv, ok := w.RM(code, "", 100000)
	if !ok {
		t.Fatal("no revenue desk")
	}
	desk := rv.(RevDesk)
	// Each market that the desk lists has the flights of the Tuesday,
	// and some of them have more flights in the week.
	ofTuesday, ofWeek := map[string]int{}, map[string]int{}
	for _, f := range s.Flights[code] {
		ofWeek[rm.MarketKey(f.From, f.To)]++
		if f.Flies(time.Tuesday) {
			ofTuesday[rm.MarketKey(f.From, f.To)]++
		}
	}
	fewer := 0
	for _, mk := range desk.Markets {
		if mk.Flights != ofTuesday[mk.Market] {
			t.Errorf("the revenue desk has %d flights in the market %s, want the %d of a Tuesday of the week's %d", mk.Flights, mk.Market, ofTuesday[mk.Market], ofWeek[mk.Market])
		}
		fewer += ofWeek[mk.Market] - mk.Flights
	}
	if desk.Of != flying || fewer == 0 || desk.Matched > flying {
		t.Errorf("the revenue desk has %d flights and %d on its list, and its markets have %d fewer flights than in the week; want the %d of a Tuesday", desk.Of, desk.Matched, fewer, flying)
	}
	for _, row := range desk.Flights {
		if row.Status == "off" || (row.Flight == off.Carrier+off.Number && row.From == off.From) {
			t.Errorf("the revenue desk lists %s from %s, which is %s", row.Flight, row.From, row.Status)
		}
	}
	if _, ok := w.RMFlight(code, off.Carrier+off.Number, off.From); ok {
		t.Error("the revenue desk has a view of the classes of a flight that is off")
	}
	// The groups that ask for the flights of a day ask for the flights
	// that the schedule has on that day: for the Tuesday, the flights of
	// the Tuesday, and for the Wednesday, each flight. Before, a group
	// could ask for a flight that is off: the desk answered and counted
	// it, and it held no seat.
	seats := func(f world.Flight) int { return host.Cabins(f, s.capacity)["Y"] }
	// A group offers a share of the lowest regular fare without the fuel
	// part of the day (groupLow).
	low := s.groupLow
	var tuesdays []world.Flight
	for _, f := range s.Flights[code] {
		if f.Flies(time.Tuesday) {
			tuesdays = append(tuesdays, f)
		}
	}
	if got, want := s.groupRequests(code, s.today()), groups.Requests(code, tuesdays, s.today(), s.fillSeed, seats, low); len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("%d groups ask %s for the Tuesday, and the flights of the Tuesday draw %d", len(got), code, len(want))
	}
	if got, want := s.groupRequests(code, s.today()+1), groups.Requests(code, s.Flights[code], s.today()+1, s.fillSeed, seats, low); len(want) == 0 || !reflect.DeepEqual(got, want) {
		t.Errorf("%d groups ask %s for the Wednesday, and the flights of the Wednesday draw %d", len(got), code, len(want))
	}
	// The operations centre's model plays the Tuesday: a flight that is
	// off is not a cancellation that each play keeps, and a play has the
	// flights of the Tuesday.
	md, err := s.nocModel(code)
	if err != nil {
		t.Fatal(err)
	}
	if _, kept := md.Base[dayplan.Key(off)]; kept || !md.Calendar.Equal(tuesday) {
		t.Errorf("the model has the date %s, and keeps the flight that is off as a cancellation: %v", md.Calendar.Format("2006-01-02"), kept)
	}
	if err := md.Prepare(); err != nil {
		t.Fatal(err)
	}
	if im := md.Play(noc.Realisation{Technical: map[string]int{}}, noc.Decided{}); im.Flights != flying {
		t.Errorf("a play of the Tuesday has %d flights, want %d", im.Flights, flying)
	}
	// The day's loop passes over it at the minute at which the
	// cancellation of a cancelled flight is announced.
	at := off.DepMin - cancelledBefore
	s.clock.Sync(time.Now(), float64(at), 0)
	s.flyFlights(ctx, s.BookingDate, at-1, at, s.aloftAt(s.BookingDate, at-1))
	// A window for a thing that must not come: the announcement of a flight that is off.
	time.Sleep(300 * time.Millisecond)
	if _, said := s.announced.Load(dayplan.Key(off)); said {
		t.Error("the world announced the cancellation of a flight that is off")
	}
	for _, e := range s.Airline.Tape(code) {
		if e.Kind == "incident" && strings.Contains(e.Text, strings.TrimLeft(off.Number, "0")+" "+off.From+"-"+off.To+" cancelled") {
			t.Errorf("the tape has %q", e.Text)
		}
	}
	// A world that starts in the minutes of the flight has it neither in
	// the air nor as a cancelled flight to let go.
	if sky := s.aloftAt(s.BookingDate, off.DepMin+1); sky.gone[dayplan.Key(off)] != nil || sky.air[dayplan.Key(off)] != nil {
		t.Error("a world that starts in the minutes of a flight that is off has the flight in its lists")
	}

	// An order for some days.
	var from, to string
	for _, f := range s.Flights[code] {
		if f.From == s.carriers[code].Hub && f.KM > 300 {
			from, to = f.From, f.To
			break
		}
	}
	if _, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: 1, Days: "1-5"}); err == nil || !strings.Contains(err.Error(), "digits 1 for Monday to 7 for Sunday") {
		t.Errorf("an order with the days 1-5: %v", err)
	}
	said, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: from, To: to, Policy: "320", Count: 1, Days: "5 3 1"})
	if err != nil {
		t.Fatalf("the order %s-%s: %v", from, to, err)
	}
	var o growth.Order
	s.withBook(code, func(b *growth.Book) { o = b.Orders[0] })
	if o.Days != "135" || !strings.Contains(said, "on Monday, Wednesday, Friday") {
		t.Errorf("the order has the days %q and the answer is %q", o.Days, said)
	}
	state := s.snapshot()
	state.Economy.Day = int64(o.Due)
	raw, _ := json.Marshal(state)
	m2 := smallWorld(t)
	before := len(m2.Flights)
	if n := GrowManifest(m2, raw); n != 2 {
		t.Fatalf("%d flights added for 1 round trip", n)
	}
	for _, f := range m2.Flights[before:] {
		if f.Days != "135" {
			t.Errorf("%s%s of the service has the days %q, want 135", f.Carrier, f.Number, f.Days)
		}
	}

	// The next day is a Wednesday.
	s.newDay()
	if got := s.calendarDay(); got.Weekday() != time.Wednesday {
		t.Fatalf("after midnight the world flies a %s", got.Weekday())
	}
	if fate := s.fate.Of(off); fate.Off || fate.Cancelled {
		t.Errorf("on the Wednesday the flight has the fate %+v", fate)
	}
	if sc := w.scoreAt(code, 0); sc.Flights != flying+quiet {
		t.Errorf("on the Wednesday the scorecard counts %d flights, want %d", sc.Flights, flying+quiet)
	}
	// A world that starts again from its state file is on the same day of
	// the calendar: the file has the world's day number, and the plan has
	// the date of that day. The test takes the files of the saved day
	// away: with them, a clock that is before the minute saved begins the
	// day after.
	if err := s.writeState(); err != nil {
		t.Fatal(err)
	}
	s.Stop()
	os.Remove(path + ".day")  //nolint:errcheck
	os.Remove(path + ".crew") //nolint:errcheck
	s2, err := Boot(ctx, smallWorld(t), Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep", Calendar: true, EconomyStart: tuesday})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Stop()
	if got := s2.calendarDay(); !got.Equal(tuesday.AddDate(0, 0, 1)) {
		t.Errorf("the world that started again flies %s, want the Wednesday", got.Format("Monday 2 January 2006"))
	}
	if fate := s2.fate.Of(off); fate.Off {
		t.Error("in the world that started again the flight is off on a Wednesday")
	}
}

// A world with no calendar flies each flight on each day, and refuses an
// order with days: nothing would fly them.
func TestAWorldWithNoCalendarFliesEachFlight(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := testContext(t)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, LinkSecret: "keep", EconomyStart: time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	w := seatWorld{s}
	quiet := 0
	for code := range s.Tenants {
		for _, f := range s.Flights[code] {
			if f.Days != "" {
				quiet++
			}
			if fate := s.fate.Of(f); fate.Off {
				t.Fatalf("%s%s is off in a world with no calendar", f.Carrier, f.Number)
			}
		}
		if _, err := w.Act(ctx, code, airline.Action{Kind: "grow", From: s.carriers[code].Hub, To: "LHR", Policy: "320", Count: 1, Days: "135"}); err == nil || !strings.Contains(err.Error(), "its calendar does not count") {
			t.Errorf("%s ordered a service with days: %v", code, err)
		}
	}
	if quiet == 0 {
		t.Fatal("the small world has no flight with days")
	}
	if !s.calendarDay().IsZero() || !s.fate.CalendarDay().IsZero() {
		t.Error("a world with no calendar has a date")
	}
}

// The seats that are sold before a day are sold to the travellers of its
// date, and a carrier's records are of the kind of that day. The world
// starts on Tuesday 26 January 2027. On that date a market with 3
// travellers in 10 on business has 0.8526 of its travellers, and 0.4281
// of them are on business. A long market has 2 in 10 on business: 0.2 x
// 1.2166 + 0.8 x 0.6967 = 0.8007 of its travellers, and 0.3039 of them on
// business. The Tuesday is a quiet day. A day with no date has the
// travellers of an ordinary day and no kind. The carrier's fleet has its
// aircraft out of the lines, and pays their rent.
//
// The world of that date has a fuel part in each fare, and the pool of a
// flight has the count of that part too (fuelDemand), with a date and
// with no date.
func TestTheFillSellsToTheTravellersOfTheDate(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := testContext(t)
	defer cancel()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, LinkSecret: "keep", Calendar: true, EconomyStart: tuesday, Fill: 0.8, FillSeed: 3})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	if s.rm == nil {
		t.Fatal("a world with a fill has no revenue management records")
	}
	checked := map[float64]bool{}
	for code := range s.Tenants {
		for _, f := range s.Flights[code] {
			business := s.mixFor(f.From, f.To, f.KM).Business
			if checked[business] {
				continue
			}
			checked[business] = true
			volume := business*1.2166 + (1-business)*0.6967
			share := business * 1.2166 / volume
			// The pool of a flight has the count of the fuel part and the
			// factor of its kind of market (poolOf).
			fuel := s.fuelDemand(f.From, f.To, f.KM) * s.poolOf(f)
			if fuel <= 0.5 || fuel >= 1.2 {
				t.Fatalf("%s-%s: the fuel part of 26 January 2027 leaves %.4f of the travellers", f.From, f.To, fuel)
			}
			on := s.fillOptionsOn(0, tuesday)
			if got := on.Share(f) / s.shareOf(f) / fuel; math.Abs(got-volume) > 0.0005 {
				t.Errorf("%s-%s, %.2f on business: the Tuesday has %.4f of its travellers, want %.4f", f.From, f.To, business, got, volume)
			}
			if got := on.Mix(f.From, f.To, f.KM).Business; math.Abs(got-share) > 0.0005 {
				t.Errorf("%s-%s: %.4f of the travellers of the Tuesday are on business, want %.4f", f.From, f.To, got, share)
			}
			if s.rm.Kind() != market.Quiet {
				t.Errorf("the records of the Tuesday are of the kind %q", s.rm.Kind())
			}
			plain := s.fillOptionsOn(0, time.Time{})
			if got := plain.Share(f); math.Abs(got-s.shareOf(f)*fuel) > 1e-12 || plain.Mix(f.From, f.To, f.KM).Business != business || s.rm.Kind() != "" {
				t.Errorf("%s-%s on a day with no date: share %.4f of %.4f, kind %q", f.From, f.To, got, s.shareOf(f), s.rm.Kind())
			}
			if s.fillOptionsOn(0, tuesday.AddDate(0, 0, 2)); s.rm.Kind() != market.Busy {
				t.Errorf("the records of a Thursday are of the kind %q", s.rm.Kind())
			}
		}
	}
	if !checked[0.30] || len(checked) < 1 {
		t.Errorf("the markets of the test have these shares on business: %v", checked)
	}
	// The options of the day that the world flies are of its date.
	if s.fillOptions(0); s.rm.Kind() != market.Quiet {
		t.Errorf("the day that the world flies is of the kind %q, want quiet", s.rm.Kind())
	}
	// The day's fill writes no booking for a flight that is off.
	s.fillDay(ctx)
	s.rebuildInventories(ctx)
	sold, offs := 0, 0
	for code, tn := range s.Tenants {
		for _, f := range s.Flights[code] {
			n := soldOn(tn, f, s.BookingDate)
			if f.Days == "" {
				sold += n
				continue
			}
			offs++
			if n != 0 {
				t.Errorf("%s%s does not fly on a Tuesday, and the fill sold %d of its seats", f.Carrier, f.Number, n)
			}
		}
	}
	if sold == 0 || offs == 0 {
		t.Errorf("the fill sold %d seats, and %d flights are off", sold, offs)
	}
	// The fleet: the aircraft of the lines and those out of them.
	for code := range s.Tenants {
		lines := map[string]bool{}
		for _, f := range s.Flights[code] {
			lines[f.Tail] = true
		}
		out := 0
		for _, sp := range m.Spares {
			if sp.Carrier == code {
				out++
				if _, has := s.econ.fleets[code][sp.Tail]; !has {
					t.Errorf("%s is not in the fleet of %s", sp.Tail, code)
				}
			}
		}
		if got := len(s.econ.fleets[code]); got != len(lines)+out {
			t.Errorf("%s has %d aircraft in its fleet, want %d of the lines and %d out of them", code, got, len(lines), out)
		}
	}
	if len(m.Spares) == 0 {
		t.Fatal("the small world has no aircraft out of the lines")
	}
}

// A passenger of a cancelled flight is moved to a flight of the next day
// only when the schedule has that flight on the next day. The day is
// Monday 25 January 2027. BA0098, BA0200 and LH0902 do not fly on a
// Tuesday, and CX0500 flies on a Tuesday only. The ways are those of
// TestTheWaysToCarryACancelledFlightsPassengers, less the flights that
// the schedule does not have: CX0500 today, and BA0098, the connection
// over BA0200 and LH0902 tomorrow.
func TestTheWaysOfTomorrowAreTheFlightsOfTomorrow(t *testing.T) {
	s, m, by := rerouteWorld(t)
	days := map[string]string{"BA0098": "13457", "BA0200": "13457", "LH0902": "13457", "CX0500": "2"}
	set := func(fs []world.Flight) {
		for i := range fs {
			if d, ok := days[fs[i].Carrier+fs[i].Number]; ok {
				fs[i].Days = d
			}
		}
	}
	set(m.Flights)
	for _, fs := range s.Flights {
		set(fs)
	}
	for _, fs := range s.flightsByOrigin {
		set(fs)
	}
	for _, fs := range s.commerce.pair {
		set(fs)
	}
	s.calendar = true
	s.fate = dayplan.BuildWith(m, s.BookingDate, nil, dayplan.Options{Calendar: time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)})
	for _, n := range []string{"BA0100", "BA0104"} {
		s.fate.Update(by[n], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	s.clock.Sync(time.Now(), 540, 0)
	trip := irops.Trip{Board: "XAA", Off: "XBB", Seats: 2, Dead: heldSegment(by["BA0100"], s.BookingDate, 2)}
	trip.Held = []pnr.Segment{trip.Dead}
	sameWays(t, "on a Monday, with the days of each flight", waysOf(s, host.ReaccomAny, trip), []string{
		"own flight: BA0102",
		"own flight: BA5100",
		"own connection: BA0200 BA0302",
		"own connection: BA0202 BA0304",
		"own flight tomorrow: BA0100",
		"own flight tomorrow: BA0102",
		"own flight tomorrow: BA5100",
		"own flight tomorrow: BA0104",
		"own connection tomorrow: BA0202 BA0304",
		"partner tomorrow: CX0500",
		"other airline: LH0902",
		"other airline: LH0900",
		"other airline tomorrow: LH0900",
	})
	// In a world whose calendar does not count, each flight flies today
	// and tomorrow, whatever its days.
	s.calendar = false
	s.fate = dayplan.BuildWith(m, s.BookingDate, nil, dayplan.Options{})
	for _, n := range []string{"BA0100", "BA0104"} {
		s.fate.Update(by[n], func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	all := strings.Join(waysOf(s, host.ReaccomAny, trip), "\n")
	for _, want := range []string{"own flight tomorrow: BA0098", "own connection tomorrow: BA0200 BA0302", "partner: CX0500", "other airline tomorrow: LH0902"} {
		if !strings.Contains(all, want) {
			t.Errorf("with no calendar the ways do not have %q:\n%s", want, all)
		}
	}
}

// The way home of an offer is over flights of the day of the return. The
// world is on a Monday, when each flight flies. 200 travellers shop. A
// traveller who goes out today and comes home after a stay of some days
// is offered a flight home that the schedule has on that day: a return on
// a Tuesday or a Saturday is not on a flight of the days 13457. Before,
// the way home was the carrier's first flight back on any day, and the
// carrier's system refused the seat on a day that the flight is off.
func TestTheWayHomeOfAnOfferFliesOnItsDay(t *testing.T) {
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	s := bootWorld(t, Options{GDSCount: 1, Calendar: true, EconomyStart: monday})
	// The travellers shop at 0600: a flight that has left is not offered.
	s.clock.Sync(time.Now(), 6*60, 0)
	var carriers []string
	for code := range s.Tenants {
		carriers = append(carriers, code)
	}
	sort.Strings(carriers)
	home, quietDay := 0, 0
	for i := 0; i < 200; i++ {
		rng := rand.New(rand.NewSource(int64(i) + 1))
		o, d, km := s.pickMarket(rng, carriers)
		if o == "" {
			continue
		}
		tr, _ := s.travellerFor(rng, o, d, km)
		g := s.GDSes[0]
		var ag distribution.Agency
		if tr.Channel != market.Direct {
			ag, _ = distribution.Pick(rng, s.commerce.agencies, tr.Channel, s.econ.region[o])
			g = s.nodeOf(ag, g)
		}
		for _, sh := range s.shop(rng, g, tr, ag, s.pathsFor(rng, o, d)) {
			if sh.back == nil {
				continue
			}
			home++
			on := s.BookingDate.AddDate(0, 0, sh.stay)
			if wd, _ := s.weekdayOn(on); wd == time.Tuesday || wd == time.Saturday {
				quietDay++
			}
			for _, f := range sh.back {
				if !s.fliesOn(f, on) {
					wd, _ := s.weekdayOn(on)
					t.Fatalf("a traveller from %s to %s is offered %s%s home after %d days, on a %s, and its days are %s", o, d, f.Carrier, f.Number, sh.stay, wd, f.Days)
				}
			}
		}
	}
	if home < 50 || quietDay == 0 {
		t.Errorf("%d offers have a way home, %d of them on a Tuesday or a Saturday: the test needs some", home, quietDay)
	}
}
