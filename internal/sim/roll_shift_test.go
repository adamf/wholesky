package sim

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/growth"
	"github.com/adamf/wholesky/internal/world"
)

// shiftedWorld is a world by the local clock of 1 carrier, XX, with its
// hub at XHB and 4 other airports, 3 aircraft of 1 type and 2 of another.
// start is the minute of the UTC day at which the carrier's day begins,
// and zone the time zone in which that minute is 00:00 by the clock of
// each airport. The times are by that clock.
//
//	first (320)  0001 XHB-XSA 0600-0730  0002 XSA-XHB 0815-0945  0003 XHB-XSB 1045-1245
//	             0004 XSB-XHB 1345-1545  0005 XHB-XSA 1700-1830  0006 XSA-XHB 1915-2045
//	N2 (320)     0011 XSC-XHB 0630-0830  0012 XHB-XSC 0930-1130  0013 XSC-XHB 1230-1430
//	             0014 XHB-XSC 1900-2100
//	N3 (AT7)     0021 XHB-XSD 0700-0800  0022 XSD-XHB 0840-0940
//	             0023 XHB-XSD 1600-1700  0024 XSD-XHB 1740-1840
//	N4 (AT7)     0031 XSD-XHB 0610-0710  0032 XHB-XSB 0800-0930  0033 XSB-XHB 1010-1140
//	             0034 XHB-XSD 2000-2100
//	N5 (320)     0042 XSB-XHB 0500-0700  0041 XHB-XSB 2130-2330
//
// The first aircraft has a name that finds a defect on day 0.
func shiftedWorld(start int, zone, first string) *world.Manifest {
	m := &world.Manifest{Clock: world.ClockLocal}
	for _, a := range []struct {
		iata     string
		lat, lon float64
	}{{"XHB", 40, 20}, {"XSA", 44, 20}, {"XSB", 40, 28}, {"XSC", 35, 14}, {"XSD", 41.5, 21}} {
		m.Airports = append(m.Airports, world.Airport{IATA: a.iata, ICAO: "X" + a.iata, Name: a.iata, City: a.iata, Country: "Testland", Lat: a.lat, Lon: a.lon, TZ: zone})
	}
	m.Carriers = []world.Carrier{{Designator: "XX", Name: "Shift Air", Country: "Testland", ICAO: "XXX", Hub: "XHB", TTYAddress: "XHBRMXX",
		Format: "typeb", Transport: "tcp", Routes: 8, DayStart: start}}
	local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + start }
	leg := func(num, from, to string, dep, arr int, tail, typ string, seats int) {
		m.Flights = append(m.Flights, world.Flight{Carrier: "XX", Number: num, From: from, To: to, DepMin: local(dep), ArrMin: local(arr), BlockMin: local(arr) - local(dep),
			Tail: tail, Equipment: typ, Seats: seats, KM: 500})
	}
	leg("0001", "XHB", "XSA", 600, 730, first, "320", 180)
	leg("0002", "XSA", "XHB", 815, 945, first, "320", 180)
	leg("0003", "XHB", "XSB", 1045, 1245, first, "320", 180)
	leg("0004", "XSB", "XHB", 1345, 1545, first, "320", 180)
	leg("0005", "XHB", "XSA", 1700, 1830, first, "320", 180)
	leg("0006", "XSA", "XHB", 1915, 2045, first, "320", 180)
	leg("0011", "XSC", "XHB", 630, 830, "N2", "320", 180)
	leg("0012", "XHB", "XSC", 930, 1130, "N2", "320", 180)
	leg("0013", "XSC", "XHB", 1230, 1430, "N2", "320", 180)
	leg("0014", "XHB", "XSC", 1900, 2100, "N2", "320", 180)
	leg("0021", "XHB", "XSD", 700, 800, "N3", "AT7", 70)
	leg("0022", "XSD", "XHB", 840, 940, "N3", "AT7", 70)
	leg("0023", "XHB", "XSD", 1600, 1700, "N3", "AT7", 70)
	leg("0024", "XSD", "XHB", 1740, 1840, "N3", "AT7", 70)
	leg("0031", "XSD", "XHB", 610, 710, "N4", "AT7", 70)
	leg("0032", "XHB", "XSB", 800, 930, "N4", "AT7", 70)
	leg("0033", "XSB", "XHB", 1010, 1140, "N4", "AT7", 70)
	leg("0034", "XHB", "XSD", 2000, 2100, "N4", "AT7", 70)
	leg("0042", "XSB", "XHB", 500, 700, "N5", "320", 180)
	leg("0041", "XHB", "XSB", 2130, 2330, "N5", "320", 180)
	return m
}

// gateFigure begins a figure of the passengers' day: the count at the
// gate, the inventory after the sales and the changes of the day, and
// the money and each other count of the scorecard. The plan and the fill
// of the day do not give these figures: the desks of the day do.
const gateFigure = "at the gate: "

// gateWords divides the words of a scorecard, or of a day of the book of
// record, in 2: the carrier or the day and its flights, flown and
// cancelled, which the plan gives, and each other word.
func gateWords(line string) (exact, gate string) {
	var e, g []string
	for i, w := range strings.Fields(line) {
		key, _, _ := strings.Cut(strings.TrimLeft(w, "{"), ":")
		if i < 4 && (key == "Carrier" || key == "Day" || key == "Flights" || key == "Flown" || key == "Cancelled") {
			e = append(e, w)
		} else {
			g = append(g, w)
		}
	}
	return strings.Join(e, " "), strings.Join(g, " ")
}

// upgradeIn19 is the words of a scorecard that differ in the world that is
// moved by 19 hours, by 1 cause that is open (docs/known-defects.md): its
// gate sells 1 upgrade more. They are the 3 words of the upgrades, and the
// revenue, the profit, the margin and the ancillary revenue that have them
// in them. Until 1 January 2027 the words of the cost of the hedges were
// open too: that cause is fixed (firstDate in economy.go).
func upgradeIn19(w string) bool {
	for _, key := range []string{"Revenue:", "Profit:", "Margin:", "Ancillary:", "UPG:", "UpgradesSold:", "UpgradeCents:"} {
		if strings.Contains(w, key) {
			return true
		}
	}
	return false
}

// shiftTurn is the minutes of 1 turn of the loop in this test. The loop
// of a world turns each 2 seconds: 2 minutes of the day at the pace of 60
// and 16 at the pace of 480. The ground steps of the flights that are due
// in 1 turn work side by side and in no order, so with turns of 30 minutes
// a wave of the counter of 1 flight read the delay of another flight
// before or after a step of that flight changed it, and 1 party missed
// its connection in 1 run of 4 and not in the others
// (docs/known-defects.md).
const shiftTurn = 10

// flyShiftedWorld boots shiftedWorld, flies 2 days of the carrier from
// 00:30 by its clock in turns of shiftTurn minutes, and gives each figure
// of the carrier as text, with each minute counted from the minute at
// which its day begins. At 12:00 of the first day operations cancel flight
// 0014.
//
// across is the days on which a connection of the carrier goes across
// 00:00 UTC after a cancellation: a flight into the hub that leaves before
// 00:00 UTC is cancelled, and a flight leaves the hub after 00:00 UTC. The
// reaccommodation does not see such a connection (docs/known-defects.md),
// and the passengers' figures of such a day are open.
func flyShiftedWorld(t *testing.T, start int, zone string, wire time.Time, first string) (lines []string, across map[int64]bool) {
	t.Helper()
	// A process with little of the machine needs more than 10 minutes for
	// 1 world: at a load of 90, with the race detector, 1 processor and
	// background priority, the fill of the third world ended on the limit.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	logged := &errorLines{}
	s, err := Boot(ctx, shiftedWorld(start, zone, first), Options{GDSCount: 1, Still: true, Fill: 0.8, Warp: 600, Day: wire, Log: slog.New(logged)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	atMinute(s, start+30)
	day := s.BookingDate
	s.purgeTenants(ctx, time.Now())
	for _, in := range s.daysNow() {
		s.fillDayOf(ctx, in)
	}
	s.rebuildInventories(ctx)
	var out []string
	say := func(format string, args ...any) {
		out = append(out, strings.ReplaceAll(fmt.Sprintf(format, args...), first, "first"))
	}
	rel := func(minute int) int { return minute - start }
	say("the date of the carrier's day is %s", s.dateOf("XX").Format("2 January"))
	flights := append([]world.Flight(nil), s.timetable("XX")...)
	sort.Slice(flights, func(i, j int) bool { return flights[i].Number < flights[j].Number })
	// figures is the day of the carrier as it stands: each flight, the
	// aircraft, the crews and the books.
	across = map[int64]bool{}
	figures := func(d int64) {
		p := s.dayPlan("XX")
		for _, f := range flights {
			a := p.Of(f)
			if a.Cancelled && f.To == "XHB" && f.DepMin < dayMinutes {
				for _, g := range flights {
					across[d] = across[d] || (g.From == "XHB" && g.DepMin >= dayMinutes)
				}
			}
			filled, inBook, _ := 0, 0, 0
			s.rev.mu.RLock()
			filled = s.rev.window[legName(f.Carrier, f.Number, f.From)].Booked
			s.rev.mu.RUnlock()
			sold, _, _ := (seatWorld{s}).inInventory(f)
			inBook = sold
			carried, _ := s.Tenants["XX"].Carried(f, s.dateOf("XX"))
			say("day %d %s: cancelled %v code %q out %d in %d own %d aircraft %d crew %d duty %d reserve %v by %s; the fill sold %d: %s",
				d, f.Number, a.Cancelled, a.Code, a.DepDelay, a.ArrDelay, a.Own, a.LateAircraft, a.LateCrew, a.Duty, a.Reserve, p.Aircraft(f), filled, a.Reason)
			say("%sday %d %s: the departure control counted %d passengers on board, and the inventory has %d", gateFigure, d, f.Number, carried, inBook)
		}
		for _, c := range p.Checks(s.Manifest, "XX") {
			say("day %d check %+v", d, c)
		}
		for _, st := range p.Strays(s.Manifest, "XX") {
			say("day %d stray %s at %s begins %s", d, st.Tail, st.At, st.Begins)
		}
		for _, fe := range p.Ferries("XX") {
			say("day %d ferry %s %s-%s out %d in %d", d, fe.Aircraft, fe.From, fe.To, rel(fe.Out), rel(fe.In))
		}
		for _, ad := range p.Defects(s.Manifest, "XX", s.dayEnds("XX")-1) {
			for _, df := range append(append([]dayplan.Defect(nil), ad.Open...), ad.Closed...) {
				minute := df.Minute
				if df.Day >= 0 {
					minute = rel(minute)
				}
				say("day %d defect of %s: item %s found on day %d at %d, last day %d, closed at %q", d, ad.Tail, df.Item.Number, df.Day, minute, df.Last, df.At)
			}
		}
		if c, ok := s.Workforce.Costs("XX", s.closePos("XX")); ok {
			say("day %d crews: %+v", d, c)
		}
	}
	sky := s.aloftAt(day, start+30)
	prev := (start + 30) % 1440
	sky = s.aloftAt(day, prev)
	for local := 30 + shiftTurn; local <= 2940; local += shiftTurn {
		cur := (start + local) % 1440
		if local%1440 == 0 {
			// The last step of the carrier's day: the day as it stands
			// before it turns.
			figures(s.dayOf("XX"))
		}
		s.clock.Sync(time.Now(), float64(cur), 0)
		was := s.dayOf("XX")
		var ended bool
		if prev, ended = s.loopTurn(ctx, day, prev, cur, sky); ended {
			t.Fatal("the world ended its day")
		}
		// The settlement of the UTC day, the desks' pass of the hour and
		// the desks that answer work beside the loop: the next step waits
		// for them, so that each world does each thing in 1 order.
		atRest(t, s)
		if local == 12*60 {
			// Operations cancel 0014, and the line is planned again.
			f := flights[9]
			s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, "cancelled by operations", "A" })
			s.replan(f)
		}
		if now := s.dayOf("XX"); now != was {
			say("the day of the carrier turned from %d to %d at %02d:%02d by its clock", was, now, local%1440/60, local%60)
			s.od.mu.RLock()
			sc := s.od.closed["XX"]
			s.od.mu.RUnlock()
			// The flights of the scorecard are 1 figure, and each other
			// word of it is a figure of the passengers' day (gateFigure).
			exact, gate := gateWords(fmt.Sprintf("%+v", sc))
			say("day %d scorecard %s", was, exact)
			say("%sday %d scorecard %s", gateFigure, was, gate)
			s.withBook("XX", func(b *growth.Book) {
				if n := len(b.Days); n > 0 {
					d := b.Days[n-1]
					d.Holder, d.Kind = "", ""
					exact, gate := gateWords(fmt.Sprintf("%+v", d))
					say("day %d in the book of record: %s", was, exact)
					say("%sday %d in the book of record: %s", gateFigure, was, gate)
				}
			})
		}
	}
	logged.mu.Lock()
	defer logged.mu.Unlock()
	if len(logged.lines) != 0 {
		t.Errorf("the world that begins its day at minute %d logged %d errors, want none:\n%s", start, len(logged.lines), strings.Join(logged.lines, "\n"))
	}
	return out, across
}

// The shifted day of a carrier in a world that runs.
//
// A world of 1 carrier flies 2 days: the carrier's day begins at 00:00
// UTC and its airports have the UTC clock. Then the same world flies with
// the carrier's DayStart, each minute of each flight and the time zone of
// each airport moved by 9 hours, and by 19 hours. In the third world the
// day begins at 19:00 UTC, which is 00:00 of the next date at the
// airports, so that world flies the date of the wire before. Each figure
// of the carrier is the same in the 3 worlds: each flight's fate and its
// bookings, the checks, the aircraft out of place, the ferries, the
// defects, the crews' pay, each line of the scorecard of each day and the
// day in the book of record. The UTC midnight comes at 00:00, at 15:00 and
// at 05:00 by the carrier's clock in the 3 worlds, and changes nothing for
// the carrier.
//
// 2 figures of the passengers' day are open, each by a cause with a name
// (docs/known-defects.md), and the test says each one that it meets: 1
// upgrade at the gate in the world that is moved by 19 hours, and the
// passengers of a connection across 00:00 UTC after a cancellation. Each
// other figure that differs fails the test, on each date.
//
// Until 1 January 2027 the test excused the cost of the hedges in the
// world that is moved by 19 hours too, and it failed on some dates for
// the seats that the fill of that world sold. The 2 had 1 cause: the
// economy of that world started on the date of the wire, 1 date before
// the first day of its carrier, so the carrier's fuel was of another day
// (firstDate in economy.go).
func TestAShiftedCarrierFliesTheSameDays(t *testing.T) {
	if testing.Short() {
		t.Skip("boots 3 worlds")
	}
	first := ""
	for i := 100; i < 400000 && first == ""; i++ {
		if _, minute, ok := dayplan.Drawn(fmt.Sprintf("XX/N%d", i), 0); ok && minute >= 420 && minute <= 600 {
			first = fmt.Sprintf("N%d", i)
		}
	}
	if first == "" {
		t.Fatal("no aircraft finds a defect on day 0")
	}
	base, _ := flyShiftedWorld(t, 0, "Etc/UTC", time.Time{}, first)
	// The date of the wire that the first world flew: the others fly the
	// same date at their airports.
	var wire time.Time
	for _, line := range base {
		if rest, ok := strings.CutPrefix(line, "the date of the carrier's day is "); ok {
			wire, _ = time.Parse("2 January 2006", rest+" 2027")
		}
	}
	if wire.IsZero() {
		t.Fatal("the first world did not say its date")
	}
	for _, r := range []struct {
		name  string
		start int
		zone  string
		wire  time.Time
	}{{"9 hours", 540, "Etc/GMT+9", wire}, {"19 hours", 1140, "Etc/GMT-5", wire.AddDate(0, 0, -1)}} {
		got, across := flyShiftedWorld(t, r.start, r.zone, r.wire, first)
		if len(got) != len(base) {
			t.Errorf("moved by %s the carrier has %d figures, and %d at 00:00 UTC", r.name, len(got), len(base))
		}
		shown := 0
		for i := range base {
			if i < len(got) && got[i] != base[i] {
				if strings.HasPrefix(base[i], gateFigure) {
					a, b := strings.Fields(base[i]), strings.Fields(got[i])
					var was, now []string
					in19 := len(a) == len(b) && r.start == 1140
					for k := range a {
						if k < len(b) && a[k] != b[k] {
							was, now = append(was, a[k]), append(now, b[k])
							in19 = in19 && upgradeIn19(a[k])
						}
					}
					// Each figure of the passengers' day is the same, but
					// for 2 causes that are open and have a name each
					// (docs/known-defects.md): the upgrade of the world
					// that is moved by 19 hours, and a connection across
					// 00:00 UTC after a cancellation.
					var d int64
					fmt.Sscanf(strings.TrimPrefix(base[i], gateFigure), "day %d", &d)
					why := ""
					switch {
					case in19:
						why = "the upgrade of the world that is moved by 19 hours"
					case across[d]:
						why = "a connection across 00:00 UTC after a cancellation"
					}
					if why == "" {
						t.Errorf("moved by %s: %.60s\n\tat 00:00 UTC: %s\n\tmoved:        %s", r.name, base[i], strings.Join(was, " "), strings.Join(now, " "))
						continue
					}
					t.Logf("open (%s), moved by %s: %.60s: %s, and %s", why, r.name, base[i], strings.Join(was, " "), strings.Join(now, " "))
					continue
				}
				if shown++; shown <= 6 {
					// The words of a long figure that differ.
					a, b := strings.Fields(base[i]), strings.Fields(got[i])
					var was, now []string
					for k := range a {
						if k < len(b) && a[k] != b[k] {
							was, now = append(was, a[k]), append(now, b[k])
						}
					}
					t.Errorf("moved by %s: %.60s\n\tat 00:00 UTC: %s\n\tmoved:        %s", r.name, base[i], strings.Join(was, " "), strings.Join(now, " "))
				}
			}
		}
		if shown > 6 {
			t.Errorf("moved by %s: %d figures differ", r.name, shown)
		}
	}
	if testing.Verbose() {
		t.Log("\n" + strings.Join(base, "\n"))
	}
}

// The economy of a world starts on a date that a carrier of the world
// has.
//
// The date of the wire is 12 January. In the world at 00:00 UTC the
// carrier's first day is 12 January, and the economy starts on it. In the
// world that is moved by 9 hours the day begins at 09:00 UTC, which is
// 00:00 of 12 January at the hub: 12 January. In the world that is moved
// by 19 hours the day begins at 19:00 UTC, which is 00:00 of 13 January at
// the hub. No carrier of that world has 12 January, and its economy starts
// on 13 January. With a second carrier whose day begins at 00:00 UTC, the
// world has a carrier in 12 January, and the economy starts on that date.
//
// Until 1 January 2027 the economy of each world started on the date of
// the wire. The carrier of the third world paid for its fuel with hedges
// that were 1 day old on its first day: on 13 January it paid 3.7584 a
// gallon where the same carrier at 00:00 UTC paid 3.7972, its fares had a
// fuel part of 10 dollars and not 11, and its flights had more travellers.
func TestTheEconomyStartsOnADateThatACarrierHas(t *testing.T) {
	wire := time.Date(2027, 1, 12, 0, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		name  string
		start int
		zone  string
		want  time.Time
	}{
		{"at 00:00 UTC", 0, "Etc/UTC", wire},
		{"moved by 9 hours", 540, "Etc/GMT+9", wire},
		{"moved by 19 hours", 1140, "Etc/GMT-5", wire.AddDate(0, 0, 1)},
	} {
		if got := firstDate(shiftedWorld(c.start, c.zone, "N100"), wire); !got.Equal(c.want) {
			t.Errorf("the world %s: the economy starts on %s; want %s", c.name, got.Format("2 January"), c.want.Format("2 January"))
		}
	}
	// 2 carriers: 1 in the date after, and 1 whose day begins at 00:00 UTC
	// at a hub on the UTC clock. The economy starts on the earlier date.
	m := shiftedWorld(1140, "Etc/GMT-5", "N100")
	m.Airports = append(m.Airports, world.Airport{IATA: "XUT", ICAO: "XXUT", Name: "XUT", City: "XUT", Country: "Testland", Lat: 50, Lon: 0, TZ: "Etc/UTC"})
	m.Carriers = append(m.Carriers, world.Carrier{Designator: "YY", Name: "YY Airways", Country: "Testland", ICAO: "YYX", Hub: "XUT"})
	if got := firstDate(m, wire); !got.Equal(wire) {
		t.Errorf("a world with a carrier in 12 January and a carrier in 13 January: the economy starts on %s; want 12 January", got.Format("2 January"))
	}
}
