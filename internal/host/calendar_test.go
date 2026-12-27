package host

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/avs"
	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/typeb"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The tests of the calendar use 1 week. The date of the wire is 26
// November 2026, and the world's calendar has it as a Tuesday on the
// first day and as a Wednesday on the day after: the world flies the same
// date of the wire each day.
var wireDay = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)

// calendarOn is the world's calendar when the date of the wire is a
// given day of the week.
func calendarOn(today time.Weekday) func(time.Time) (time.Weekday, bool) {
	return func(day time.Time) (time.Weekday, bool) {
		days := int(day.Sub(wireDay).Hours() / 24)
		return daysOn(today, days), true
	}
}

// TestTheListOfFlightsIsReadInOnePlace holds the rule of calendar.go. The
// carrier's list has the flights of each day of the week, and a loop over
// it takes a flight that is off as a flight of the day. So the code of
// this package asks for the flights of a date (flightsOn) or for the
// timetable by name, and only calendar.go reads the lists themselves.
func TestTheListOfFlightsIsReadInOnePlace(t *testing.T) {
	raw := regexp.MustCompile(`\bt\.(flights|marketed)\b`)
	files, err := filepath.Glob("*.go")
	if err != nil || len(files) < 20 {
		t.Fatalf("the files of the package: %d, %v", len(files), err)
	}
	read := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(src), "\n") {
			code, _, _ := strings.Cut(line, "//")
			if !raw.MatchString(code) {
				continue
			}
			if name == "calendar.go" {
				read++
				continue
			}
			t.Errorf("%s:%d reads the carrier's list itself: %s\n\tt.flightsOn(day) has the flights of a date, and t.timetable() has each flight of the week (calendar.go)", name, i+1, strings.TrimSpace(line))
		}
	}
	// The test reads the files that it thinks it reads: calendar.go has
	// the lists on 5 lines.
	if read != 5 {
		t.Errorf("calendar.go reads the lists on %d lines, and the test knows 5", read)
	}
}

// The flights of a date are those that the schedule has on its day of the
// week. UA2 flies on the days 13457. On the Tuesday the carrier has 2
// flights, and on the Wednesday 3. With no calendar each flight flies on
// each date.
func TestTheFlightsOfADate(t *testing.T) {
	fl := []world.Flight{
		{Carrier: "UA", Number: "0001", From: "ORD", To: "DEN", DepMin: 600},
		{Carrier: "UA", Number: "0002", From: "ORD", To: "DEN", DepMin: 720, Days: "13457"},
		{Carrier: "UA", Number: "0003", From: "ORD", To: "DEN", DepMin: 900},
	}
	tn := &Tenant{flights: fl, dayOfWeek: calendarOn(time.Tuesday)}
	numbers := func(fs []world.Flight) string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Number)
		}
		return strings.Join(out, " ")
	}
	if got := numbers(tn.flightsOn(wireDay)); got != "0001 0003" {
		t.Errorf("the flights of the Tuesday: %s", got)
	}
	if got := numbers(tn.flightsOn(wireDay.AddDate(0, 0, 1))); got != "0001 0002 0003" {
		t.Errorf("the flights of the Wednesday: %s", got)
	}
	if tn.Flies(fl[1], wireDay) || !tn.Flies(fl[1], wireDay.AddDate(0, 0, 1)) || !tn.Flies(fl[0], wireDay) {
		t.Error("UA2 flies on the Tuesday, or does not fly on the Wednesday")
	}
	// The bags that UA1 leaves behind go on the next flight of the date
	// over the sector: UA3 on the Tuesday, 300 minutes later, and UA2 on
	// the Wednesday, 120 minutes later.
	if next, ok := tn.rushFlight(fl[0], wireDay); !ok || next.Number != "0003" {
		t.Errorf("on the Tuesday the bags of UA1 are rushed on %s (%v), want UA3", next.Number, ok)
	}
	if next, ok := tn.rushFlight(fl[0], wireDay.AddDate(0, 0, 1)); !ok || next.Number != "0002" {
		t.Errorf("on the Wednesday the bags of UA1 are rushed on %s (%v), want UA2", next.Number, ok)
	}
	// The day before a Sunday is a Saturday, the day after a Saturday is
	// a Sunday, and 8 days before a Monday is a Sunday.
	if daysOn(time.Sunday, -1) != time.Saturday || daysOn(time.Saturday, 1) != time.Sunday || daysOn(time.Monday, -8) != time.Sunday {
		t.Errorf("the days of the week: %v %v %v", daysOn(time.Sunday, -1), daysOn(time.Saturday, 1), daysOn(time.Monday, -8))
	}
	plain := &Tenant{flights: fl}
	if got := numbers(plain.flightsOn(wireDay)); got != "0001 0002 0003" || !plain.Flies(fl[1], wireDay) {
		t.Errorf("with no calendar the flights of the date are %s", got)
	}
	silent := &Tenant{flights: fl, dayOfWeek: func(time.Time) (time.Weekday, bool) { return time.Tuesday, false }}
	if got := numbers(silent.flightsOn(wireDay)); got != "0001 0002 0003" || !silent.Flies(fl[1], wireDay) {
		t.Errorf("with a calendar that does not count the flights of the date are %s", got)
	}
}

// A party that connects comes off a flight of its day.
//
// UA20 leaves Chicago at 1200. 2 flights land there in time: UA10 at
// 1000, which flies on the days 13457, and UA12 at 1030, each day. On the
// Tuesday a party connects off UA12 only. On the Wednesday it connects off
// either.
//
// UA40 leaves Chicago at 0230. UA30 lands at 0100 and UA32 at 0130: both
// left the evening before. UA30 flies on the days 13457 and UA32 on
// Tuesdays. On the Tuesday the flight of Monday evening lands: UA30. On
// the Wednesday the flight of Tuesday evening lands: UA32.
func TestAPartyConnectsOffAFlightOfItsDay(t *testing.T) {
	leg := func(n, from, to string, dep, arr int, days string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Days: days}
	}
	fl := []world.Flight{
		leg("0010", "DEN", "ORD", 480, 600, "13457"),
		leg("0012", "BOS", "ORD", 500, 630, ""),
		leg("0020", "ORD", "LAX", 720, 960, ""),
		leg("0030", "LAX", "ORD", 1260, 1500, "13457"),
		leg("0032", "SFO", "ORD", 1290, 1530, "2"),
		leg("0040", "ORD", "BOS", 150, 270, ""),
	}
	// Each party draws 1 of the arrivals by its own number: the numbers 0
	// and 1000 draw the first and the second.
	inbound := func(tn *Tenant, f world.Flight, day time.Time) string {
		seen := map[string]bool{}
		for _, h := range []int{0, 1000, 2000, 3000} {
			if g, ok := tn.inboundFor(f, day, h); ok {
				seen[g.Number] = true
			}
		}
		var out []string
		for n := range seen {
			out = append(out, n)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	tn := &Tenant{flights: fl, dayOfWeek: calendarOn(time.Tuesday)}
	wednesday := wireDay.AddDate(0, 0, 1)
	for _, c := range []struct {
		what string
		f    world.Flight
		day  time.Time
		want string
	}{
		{"UA20 on the Tuesday", fl[2], wireDay, "0012"},
		{"UA20 on the Wednesday", fl[2], wednesday, "0010 0012"},
		{"UA40 on the Tuesday", fl[5], wireDay, "0030"},
		{"UA40 on the Wednesday", fl[5], wednesday, "0032"},
	} {
		if got := inbound(tn, c.f, c.day); got != c.want {
			t.Errorf("the arrivals that a party of %s connects off: %q, want %q", c.what, got, c.want)
		}
	}
	// With no calendar the draw is as it was: each arrival in the order of
	// the schedule.
	plain := &Tenant{flights: fl}
	if a, _ := plain.inboundFor(fl[2], wireDay, 0); a.Number != "0010" {
		t.Errorf("with no calendar the first arrival for UA20 is UA%s, want UA10", a.Number)
	}
	if b, _ := plain.inboundFor(fl[2], wireDay, 1000); b.Number != "0012" {
		t.Errorf("with no calendar the second arrival for UA20 is UA%s, want UA12", b.Number)
	}
	if got := inbound(plain, fl[5], wireDay); got != "0030 0032" {
		t.Errorf("with no calendar the arrivals for UA40: %q", got)
	}
}

// A passenger is checked through to a flight of its day.
//
// UA50 lands at Chicago at 1000. UA60 leaves at 1100 on the days 13457,
// and UA62 at 1140 each day. On the Tuesday the onward flight is UA62; on
// the Wednesday it is UA60 or UA62.
//
// UA70 lands at 0100 on the day after it leaves, and UA80 leaves at 0230
// on Wednesdays. A passenger of the Tuesday's UA70 lands on the Wednesday
// and connects to UA80. A passenger of the Wednesday's UA70 lands on the
// Thursday, and has no onward flight.
//
// UA90 lands at 2300, and UA92 leaves at 0100 on Wednesdays. From the
// Tuesday's UA90 the next 0100 is the Wednesday's: UA92. From the
// Wednesday's UA90 it is the Thursday's, which does not fly.
func TestAPassengerIsCheckedThroughToAFlightOfItsDay(t *testing.T) {
	leg := func(n, from, to string, dep, arr int, days string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, Days: days}
	}
	fl := []world.Flight{
		leg("0050", "BOS", "ORD", 480, 600, ""),
		leg("0060", "ORD", "DEN", 660, 800, "13457"),
		leg("0062", "ORD", "LAX", 700, 940, ""),
		leg("0070", "LAX", "MSP", 1260, 1500, ""),
		leg("0080", "MSP", "BOS", 150, 300, "3"),
		leg("0090", "DEN", "SEA", 1200, 1380, ""),
		leg("0092", "SEA", "LAX", 60, 220, "3"),
	}
	// The numbers 0, 7, 14 and 21 are each of the 18 in 100 that connect.
	// 0 and 7 take a partner's flight when there is one, and the first
	// and the second of the carrier's own when there is none. 14 and 21
	// take the first and the second of the carrier's own.
	onward := func(tn *Tenant, f world.Flight, day time.Time) string {
		seen := map[string]bool{}
		for _, h := range []int{0, 7, 14, 21} {
			if c := tn.onwardFor(f, day, h); c != nil {
				seen[c.Flight] = true
			}
		}
		var out []string
		for n := range seen {
			out = append(out, n)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	tn := &Tenant{flights: fl, dayOfWeek: calendarOn(time.Tuesday)}
	wednesday := wireDay.AddDate(0, 0, 1)
	for _, c := range []struct {
		what string
		f    world.Flight
		day  time.Time
		want string
	}{
		{"UA50 on the Tuesday", fl[0], wireDay, "UA0062"},
		{"UA50 on the Wednesday", fl[0], wednesday, "UA0060 UA0062"},
		{"UA70 of the Tuesday", fl[3], wireDay, "UA0080"},
		{"UA70 of the Wednesday", fl[3], wednesday, ""},
		{"UA90 of the Tuesday", fl[5], wireDay, "UA0092"},
		{"UA90 of the Wednesday", fl[5], wednesday, ""},
	} {
		if got := onward(tn, c.f, c.day); got != c.want {
			t.Errorf("the onward flights of %s: %q, want %q", c.what, got, c.want)
		}
	}
	// A partner's flight is of its day too.
	tn.interline = func(world.Flight) []world.Flight {
		return []world.Flight{{Carrier: "AA", Number: "0900", From: "ORD", To: "MIA", DepMin: 690, ArrMin: 900, Days: "13457"}}
	}
	if got := onward(tn, fl[0], wireDay); got != "UA0062" {
		t.Errorf("with a partner's flight that is off on the Tuesday: %q", got)
	}
	if got := onward(tn, fl[0], wednesday); got != "AA0900 UA0060 UA0062" {
		t.Errorf("with a partner's flight on the Wednesday: %q", got)
	}
	plain := &Tenant{flights: fl}
	if got := onward(plain, fl[0], wireDay); got != "UA0060 UA0062" {
		t.Errorf("with no calendar the onward flights of UA50: %q", got)
	}
}

// A date as a message writes it is the date with that day and month that
// is nearest to a known date. From 26 November 2026, 2 January is 37 days
// after it in 2027. 20 May is 175 days after it in 2027 and 190 days
// before it in 2026. 30 June is 149 days before it in 2026 and 216 days
// after it in 2027.
func TestTheDateOfTheWire(t *testing.T) {
	for _, c := range []struct{ wire, want string }{
		{"26NOV", "2026-11-26"}, {"27NOV", "2026-11-27"}, {"25Nov", "2026-11-25"},
		{"02JAN", "2027-01-02"}, {"20MAY", "2027-05-20"}, {"30JUN", "2026-06-30"},
	} {
		if got, ok := dayOfWire(c.wire, wireDay); !ok || got.Format("2006-01-02") != c.want {
			t.Errorf("%s is %s (%v), want %s", c.wire, got.Format("2006-01-02"), ok, c.want)
		}
	}
	if _, ok := dayOfWire("NOV26", wireDay); ok {
		t.Error("NOV26 was read as a date")
	}
}

// A flight is for sale on the dates that the schedule has it.
//
// UA1 ORD-DEN flies each day, and UA2 ORD-DEN on the days 13457: each is
// an A320 with 162 seats in the main cabin. On the Tuesday a request for a
// seat on UA2 gets UN, which says that the flight does not operate, and
// the inventory has no line for UA2 in its availability. UA1 confirms. For
// the date after, which is the Wednesday, UA2 confirms. The same holds for
// UA5200, which the carrier markets and a partner flies on the days
// 13457. A world with no calendar sells each flight on each date.
func TestAFlightIsForSaleOnItsDays(t *testing.T) {
	own := world.Flight{Carrier: "UA", Number: "0001", From: "ORD", To: "DEN", Equipment: "320", Seats: 180}
	off := world.Flight{Carrier: "UA", Number: "0002", From: "ORD", To: "DEN", Equipment: "320", Seats: 180, Days: "13457"}
	sold := world.Flight{Carrier: "NK", Number: "0200", From: "DEN", To: "BOS", Equipment: "320", Seats: 180, Marketing: "UA", MarketingNumber: "5200", Days: "13457"}
	all := []world.Flight{own, off, sold}
	tuesday, wednesday := "26NOV", "27NOV"
	for _, c := range []struct {
		what     string
		calendar func(time.Time) (time.Weekday, bool)
		want     map[string]string // flight and date to the answer
	}{
		{"a world on the Tuesday", calendarOn(time.Tuesday), map[string]string{
			"1/" + tuesday: "KK", "2/" + tuesday: "UN", "5200/" + tuesday: "UN",
			"1/" + wednesday: "KK", "2/" + wednesday: "KK", "5200/" + wednesday: "KK"}},
		{"a world on the Wednesday", calendarOn(time.Wednesday), map[string]string{
			"1/" + tuesday: "KK", "2/" + tuesday: "KK", "5200/" + tuesday: "KK"}},
		{"a world with no calendar", nil, map[string]string{
			"1/" + tuesday: "KK", "2/" + tuesday: "KK", "5200/" + tuesday: "KK"}},
	} {
		inv := inventory.New("UA", onItsDays(capacityFor("UA", all, 0), "UA", all, c.calendar, wireDay))
		for key, want := range c.want {
			number, wire, _ := strings.Cut(key, "/")
			board, to := "ORD", "DEN"
			if number == "5200" {
				board, to = "DEN", "BOS"
			}
			p := &pnr.PNR{Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: number, WireDate: wire, Board: board, Off: to, Class: "Y", Status: "HN", Seats: 1}}}
			out, err := inv.Decide(context.Background(), p, nil)
			if err != nil {
				t.Fatal(err)
			}
			if got := out[p.Segments[0].Key()]; got != want {
				t.Errorf("%s: a seat on UA%s on %s gets %s, want %s", c.what, number, wire, got, want)
			}
			date, _ := dayOfWire(wire, wireDay)
			lines := inv.Availability([]avail.Key{avail.NewKey("UA", number, date, board, to, "Y")}, time.Now())
			if open := len(lines) == 1 && lines[0].Status == avail.Open; open != (want == "KK") {
				t.Errorf("%s: the inventory's availability of UA%s on %s: %+v", c.what, number, wire, lines)
			}
		}
	}
	// A request with no boarding point is of the number's first leg, and
	// a date that cannot be read stops nothing.
	gate := onItsDays(capacityFor("UA", all, 0), "UA", all, calendarOn(time.Tuesday), wireDay)
	if _, ok := gate("UA", "2", tuesday, ""); ok {
		t.Error("UA2 with no boarding point has cabins on the Tuesday")
	}
	// United's A320 has 138 seats in the main cabin (internal/cabins).
	if c, ok := gate("UA", "0002", wednesday, ""); !ok || c["Y"] != 138 {
		t.Errorf("UA2 with no boarding point on the Wednesday: %v %v", c, ok)
	}
	if _, ok := gate("UA", "2", "", "ORD"); !ok {
		t.Error("a request with no date has no cabins")
	}
	// UA3 flies on Tuesdays only. A date that cannot be read is no day of
	// the week, and the flight has its cabins.
	tuesdays := []world.Flight{{Carrier: "UA", Number: "0003", From: "ORD", To: "DEN", Equipment: "320", Seats: 180, Days: "2"}}
	gate = onItsDays(capacityFor("UA", tuesdays, 0), "UA", tuesdays, calendarOn(time.Tuesday), wireDay)
	if _, ok := gate("UA", "3", "", "ORD"); !ok {
		t.Error("UA3 on a date that cannot be read has no cabins")
	}
	if _, ok := gate("UA", "3", wednesday, "ORD"); ok {
		t.Error("UA3 has cabins on the Wednesday")
	}
}

// The availability that a carrier broadcasts says that a flight is
// closed on a date that the schedule does not have it.
//
// The carrier has UA1, each day, and UA2 on the days 13457. It markets
// UA5200, which a partner flies on the days 13457. The broadcast of the 4
// classes has 3 dates for each flight: the date before the date of the
// wire, the date and the date after. On a Tuesday they are a Monday, a
// Tuesday and a Wednesday. UA2 and UA5200 are closed in their 4 classes
// on the Tuesday and open on the other 2 dates: 8 closed lines of 36.
//
// The other classes of the ladder are told when they change. On the first
// look each class of UA2 that the broadcast leaves out is told as
// closed, though it is not the flight's turn. On the next day, a
// Wednesday, the first look has UA2 again, and no class of it is closed.
// A carrier that starts on a Sunday tells of a flight that is off on a
// Sunday at its first look.
func TestTheBroadcastClosesAFlightThatIsOff(t *testing.T) {
	own := world.Flight{Carrier: "UA", Number: "0001", From: "ORD", To: "DEN", DepMin: 600, Equipment: "320", Seats: 180}
	off := world.Flight{Carrier: "UA", Number: "0002", From: "ORD", To: "DEN", DepMin: 720, Equipment: "320", Seats: 180, Days: "13457"}
	sold := world.Flight{Carrier: "NK", Number: "0200", From: "DEN", To: "BOS", DepMin: 800, Equipment: "320", Seats: 180, Marketing: "UA", MarketingNumber: "5200", Days: "13457"}
	all := []world.Flight{own, off}
	today := time.Tuesday
	calendar := func(day time.Time) (time.Weekday, bool) { return calendarOn(today)(day) }
	sells := append(append([]world.Flight{}, all...), sold)
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, flights: all, marketed: marketedBy([]world.Flight{sold}), dayOfWeek: calendar, touched: map[string]bool{},
		Inventory: inventory.New("UA", onItsDays(capacityFor("UA", sells, 0), "UA", sells, calendar, wireDay))}
	groups := tn.flightDates(wireDay)
	if len(groups) != 9 {
		t.Fatalf("%d flight-dates, want 9", len(groups))
	}
	closed, open := map[string]int{}, map[string]int{}
	for _, e := range tn.availabilityOf(groups, wireDay, time.Now()) {
		key := e.Key.FlightNum + " " + e.Key.Date
		if e.Status == avail.Closed {
			closed[key]++
		} else if e.Status == avail.Open {
			open[key]++
		}
	}
	if len(closed) != 2 || closed["0002 2026-11-26"] != 4 || closed["5200 2026-11-26"] != 4 {
		t.Errorf("the closed lines of the broadcast: %v, want the 4 classes of UA2 and of UA5200 on 26 November", closed)
	}
	if len(open) != 7 || open["0002 2026-11-25"] != 4 || open["0002 2026-11-27"] != 4 || open["0001 2026-11-26"] != 4 || open["5200 2026-11-27"] != 4 {
		t.Errorf("the open lines of the broadcast: %v", open)
	}

	ladder := func() (closedOf2, of2, of1 int) {
		for _, e := range tn.ladderOfTheDay(wireDay) {
			switch {
			case e.Key.FlightNum == "0002" && e.Status == avail.Closed:
				closedOf2++
				of2++
			case e.Key.FlightNum == "0002":
				of2++
			case e.Key.FlightNum == "5200":
			default:
				of1++
			}
		}
		return
	}
	rest := 0
	for _, cls := range tariff.Ladder() {
		if !broadcastClasses[cls] {
			rest++
		}
	}
	// The first look is the fifth flight's turn of 20, and the carrier
	// has 3: UA2 is told because the day is new.
	tn.avsTurn = 5
	if c, n, _ := ladder(); c != rest || n != rest {
		t.Errorf("on the Tuesday %d of %d classes of UA2 are told as closed, want each of the %d", c, n, rest)
	}
	// A later look on the same day, when it is not the flight's turn, has
	// nothing to say of it again.
	tn.avsTurn = 5
	if _, n, _ := ladder(); n != 0 {
		t.Errorf("a later look on the Tuesday has %d classes of UA2", n)
	}
	today = time.Wednesday
	tn.avsTurn = 5
	if c, n, _ := ladder(); c != 0 || n != rest {
		t.Errorf("on the Wednesday %d classes of UA2 are told, %d of them closed; want %d and none", n, c, rest)
	}
	tn.avsTurn = 5
	if _, n, _ := ladder(); n != 0 {
		t.Errorf("a later look on the Wednesday has %d classes of UA2", n)
	}
	weekdays := world.Flight{Carrier: "UA", Number: "0002", From: "ORD", To: "DEN", DepMin: 720, Equipment: "320", Seats: 180, Days: "123456"}
	sunday := calendarOn(time.Sunday)
	tn = &Tenant{Carrier: world.Carrier{Designator: "UA"}, flights: []world.Flight{own, weekdays}, dayOfWeek: sunday, touched: map[string]bool{}, avsTurn: 5,
		Inventory: inventory.New("UA", onItsDays(capacityFor("UA", []world.Flight{own, weekdays}, 0), "UA", []world.Flight{own, weekdays}, sunday, wireDay))}
	if c, n, _ := ladder(); c != rest || n != rest {
		t.Errorf("a carrier that starts on a Sunday tells %d of %d classes of UA2 as closed, want each of the %d", c, n, rest)
	}
}

// The changed classes go out in messages that the network takes: 60
// lines of 63 characters.
//
// The 10 classes of a flight that the broadcast of the 4 leaves out are
// open again with 220 seats each, as on the day after the flight was off.
// On 1 line they are 69 characters. They go out in 2 messages, of 8 and 2
// classes. 2 such flights go out as 16 and 4.
//
// 96 flights have 1 changed class each, as at a midnight: 2 lines for
// each flight are 192 lines. They go out in 4 messages of 24 flights.
//
// 30 flights whose whole ladders move are 300 classes. Each message has
// 24 flights at the most and 8 classes of a flight, and each class is
// told 1 time. Before, each of these was 1 message or was cut at 96
// classes: the message was refused when it was made, was tried again at
// each turn, and the distribution systems never heard the changes.
func TestTheChangedClassesGoOutInMessagesThatFit(t *testing.T) {
	origin, _ := typeb.ParseAddress("LONRMU2")
	dest, _ := typeb.ParseAddress("HDQRM1G")
	ladder := func(number int, classes int) []avail.Entry {
		var es []avail.Entry
		for _, cls := range tariff.Ladder() {
			if !broadcastClasses[cls] && len(es) < classes {
				es = append(es, avail.Entry{Key: avail.NewKey("U2", fmt.Sprintf("%04d", number), wireDay, "LGW", "AMS", cls), Source: avail.SourceAVS, Status: avail.Open, Seats: 220, SeatsKnown: true})
			}
		}
		return es
	}
	// The ladder has 17 classes since premium economy has its 3, so the
	// broadcast of the 4 leaves 13 out. The cases of 10 classes are 10
	// of them.
	if n := len(ladder(1, 99)); n != 13 {
		t.Fatalf("the ladder has %d classes that the broadcast leaves out, and the test knows 13", n)
	}
	many := func(flights, classes int) []avail.Entry {
		var es []avail.Entry
		for f := 0; f < flights; f++ {
			es = append(es, ladder(700+f, classes)...)
		}
		return es
	}
	for _, c := range []struct {
		what    string
		entries []avail.Entry
		sizes   []int // nil: the test checks the limits only
	}{
		{"1 flight of 10 classes", many(1, 10), []int{8, 2}},
		{"1 flight of its 13 classes", many(1, 13), []int{8, 5}},
		{"2 flights of 10 classes", many(2, 10), []int{16, 4}},
		{"1 flight of 8 classes", many(1, 8), []int{8}},
		{"96 flights of 1 class", many(96, 1), []int{24, 24, 24, 24}},
		{"30 flights of 10 classes", many(30, 10), nil},
		{"nothing", nil, []int{}},
	} {
		msgs := avsMessages(c.entries)
		told := map[avail.Key]int{}
		var sizes []int
		for _, msg := range msgs {
			sizes = append(sizes, len(msg))
			classes := map[string]int{}
			for _, e := range msg {
				told[e.Key]++
				classes[e.Key.FlightNum]++
			}
			if len(classes) > 24 {
				t.Errorf("%s: a message has %d flights", c.what, len(classes))
			}
			for number, n := range classes {
				if n > 8 {
					t.Errorf("%s: a message has %d classes of U2%s", c.what, n, number)
				}
			}
			out := &typeb.Message{Priority: "QU", Destinations: []typeb.Address{dest}, Origin: origin, Text: avs.Build(msg)}
			if _, err := out.Encode(typeb.EncodeOptions{Charset: typeb.CharsetITA2, CRLF: true}); err != nil {
				t.Errorf("%s: a message of %d classes is refused: %v", c.what, len(msg), err)
			}
		}
		if len(told) != len(c.entries) {
			t.Errorf("%s: %d of %d classes are told", c.what, len(told), len(c.entries))
		}
		for k, n := range told {
			if n != 1 {
				t.Errorf("%s: %v is told %d times", c.what, k, n)
			}
		}
		if c.sizes != nil && fmt.Sprint(sizes) != fmt.Sprint(c.sizes) {
			t.Errorf("%s goes out in messages of %v classes, want %v", c.what, sizes, c.sizes)
		}
	}
}
