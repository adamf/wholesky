package dayplan

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// nightNames is the aircraft of standsWorld by what the plan draws for
// their names: clean has no defect on the days before day 0, on day 0 and
// on day 1, finds has one on day 0 from 05:00 to 06:00 with more than 2
// hours of work, seeded begins day 0 with an open defect, the second of
// them with the part for it at STN, and counted is clean with 1 day or more
// since its check.
type nightNames struct {
	clean, seeded  []string
	finds, counted string
}

func nightTails(t *testing.T) nightNames {
	t.Helper()
	var n nightNames
	for i := 100; i < 400000 && (len(n.clean) < 5 || len(n.seeded) < 2 || n.finds == "" || n.counted == ""); i++ {
		tail := fmt.Sprintf("K%d", i)
		lk := "YY/" + tail
		drawn := false
		for d := -SeedDays; d <= 1; d++ {
			if _, _, ok := drawDefect(lk, d); ok {
				drawn = true
			}
		}
		seed := seedDefects(lk, 0)
		it, minute, today := drawDefect(lk, 0)
		_, _, next := drawDefect(lk, 1)
		switch {
		case !drawn && n.counted == "" && hash(lk, "check")%CheckDays >= 1:
			n.counted = tail
		case !drawn && len(n.clean) < 5:
			n.clean = append(n.clean, tail)
		case len(seed) == 1 && !today && !next && len(n.seeded) < 2 && seed[0].Work <= 240 &&
			(len(n.seeded) == 0 || !seed[0].Part || draw(seed[0].ID, "part", "STN")%PartStock == 0):
			n.seeded = append(n.seeded, tail)
		case len(seed) == 0 && today && !next && minute >= 300 && minute < 360 && it.Work > 120 && n.finds == "":
			n.finds = tail
		}
	}
	if len(n.clean) < 5 || len(n.seeded) < 2 || n.finds == "" || n.counted == "" {
		t.Fatalf("the draws give no aircraft of each kind: %+v", n)
	}
	return n
}

// standsWorld is a world of 1 carrier, YY, for the nights and the stands
// of its aircraft. Its hub is HUB. 2 lines end the day at STN, so STN is a
// maintenance station. The plan has no roster: the hub is the 1 crew base.
// start is the minute of the UTC day at which the carrier's day begins,
// and zone the time zone in which that minute is 00:00. The times are by
// that clock.
//
//	b1, b2   STN-HUB 0600-0700 and 0630-0730, HUB-STN 2000-2100 and 2030-2130
//	finds    HUB-SA1 0600-0700, SA1-HUB 0800-0900. A ferry takes it to STN at 1100.
//	away     HUB-SA2 0610-0710, SA2-HUB 0810-0910. A ferry takes it to STN at 1600.
//	left     SA1-HUB 0700-0800, HUB-SA1 1900-2000. Operations cancel the second.
//	counted  SA2-SA1 0900-1000, SA1-SA2 1100-1200, on Mondays and Tuesdays
//	monday   HUB-SA1 1000-1100, SA1-HUB 1200-1300, on Mondays. It has an open defect.
//	stray    HUB-SA2 1030-1130, SA2-HUB 1230-1330, on Mondays. It has an open
//	         defect, and the day before left it at STN.
//	morning  HUB-SA1 0700-0800, SA1-HUB 2000-2100. It has an open defect and 2
//	         days since its check, and it came to the hub in the night.
func standsWorld(start int, zone string, n nightNames) (*world.Manifest, func(hhmm int) int) {
	m := &world.Manifest{}
	if start != 0 {
		m.Clock = world.ClockLocal
	}
	for _, a := range []struct {
		iata     string
		lat, lon float64
	}{{"HUB", 40, 20}, {"STN", 44, 20}, {"SA1", 40, 28}, {"SA2", 35, 14}} {
		m.Airports = append(m.Airports, world.Airport{IATA: a.iata, Name: a.iata, City: a.iata, Country: "Nowhere", Lat: a.lat, Lon: a.lon, TZ: zone})
	}
	m.Carriers = []world.Carrier{{Designator: "YY", Name: "Night Air", Hub: "HUB", DayStart: start, Routes: 8}}
	local := func(hhmm int) int { return hhmm/100*60 + hhmm%100 + start }
	num := 0
	leg := func(from, to string, dep, arr int, tail, days string) {
		num++
		m.Flights = append(m.Flights, world.Flight{Carrier: "YY", Number: fmt.Sprintf("%04d", num), From: from, To: to, DepMin: local(dep), ArrMin: local(arr), BlockMin: local(arr) - local(dep),
			Tail: tail, Equipment: "738", Seats: 160, KM: 500, Days: days})
	}
	leg("STN", "HUB", 600, 700, n.clean[0], "")   // 0001
	leg("HUB", "STN", 2000, 2100, n.clean[0], "") // 0002
	leg("STN", "HUB", 630, 730, n.clean[1], "")   // 0003
	leg("HUB", "STN", 2030, 2130, n.clean[1], "") // 0004
	leg("HUB", "SA1", 600, 700, n.finds, "")      // 0005
	leg("SA1", "HUB", 800, 900, n.finds, "")      // 0006
	leg("HUB", "SA2", 610, 710, n.clean[2], "")   // 0007
	leg("SA2", "HUB", 810, 910, n.clean[2], "")   // 0008
	leg("SA1", "HUB", 700, 800, n.clean[3], "")   // 0009
	leg("HUB", "SA1", 1900, 2000, n.clean[3], "") // 0010
	leg("SA2", "SA1", 900, 1000, n.counted, "12") // 0011
	leg("SA1", "SA2", 1100, 1200, n.counted, "12")
	leg("HUB", "SA1", 1000, 1100, n.seeded[0], "1") // 0013
	leg("SA1", "HUB", 1200, 1300, n.seeded[0], "1")
	leg("HUB", "SA2", 1030, 1130, n.seeded[1], "1") // 0015
	leg("SA2", "HUB", 1230, 1330, n.seeded[1], "1")
	leg("HUB", "SA1", 700, 800, n.clean[4], "")   // 0017
	leg("SA1", "HUB", 2000, 2100, n.clean[4], "") // 0018
	return m, local
}

// flyNight flies 2 days of standsWorld and gives each figure of the carrier
// as text, with each minute counted from the minute at which the carrier's
// day begins.
func flyNight(t *testing.T, start int, zone string, utc time.Time, n nightNames) []string {
	t.Helper()
	m, local := standsWorld(start, zone, n)
	rel := func(minute int) int { return minute - start }
	name := func(s string) string {
		for old, role := range map[string]string{n.clean[0]: "b1", n.clean[1]: "b2", n.finds: "finds", n.clean[2]: "away", n.clean[3]: "left",
			n.counted: "counted", n.seeded[0]: "monday", n.seeded[1]: "stray", n.clean[4]: "morning"} {
			s = strings.ReplaceAll(s, old, role)
		}
		return s
	}
	// The item of the list with the most work. The morning aircraft came
	// to the hub that many minutes and 350 more before its first leg, at
	// 07:00: its stand has the minutes of the work and then 350, which
	// are not the 360 of a check.
	var item ListItem
	for _, it := range equipmentList {
		if it.Work > item.Work {
			item = it
		}
	}
	if item.Work < 90 {
		t.Fatalf("the equipment list has no item with 90 minutes of work: the most is %d", item.Work)
	}
	morning := "YY/" + n.clean[4]
	since := local(700) - item.Work - 350
	open := newDefect(morning, item, -1, 600, "SA1")
	opts := Options{Calm: true, Calendar: utc,
		Checks: map[string]CheckState{morning: {Days: 2, Since: since, Defects: []Defect{open}}},
		Starts: map[string]string{"YY/" + n.seeded[1]: "STN"},
		Cancel: map[string]string{Key(m.Flights[9]): "cancelled by operations"}}
	p := BuildWith(m, utc, onTime, opts)
	var out []string
	say := func(format string, args ...any) { out = append(out, name(fmt.Sprintf(format, args...))) }
	ferry := func(d int, what, tail, from, to string, dep, block, now int, ride *world.Flight) {
		ask := Ferry{Carrier: "YY", Aircraft: tail, From: from, To: to, Dep: dep, Block: block}
		if ride != nil {
			ask.Base, ask.Ride = ride.From, ride
		}
		fe, _ := p.AddFerry(m, ask, now)
		if fe.Failed != "" {
			fe.Out, fe.In = start, start
		}
		say("day %d ferry %s: out %d in %d failed %q", d, what, rel(fe.Out), rel(fe.In), fe.Failed)
	}
	for d := 0; d < 2; d++ {
		if d == 0 {
			// At 09:30 the airline asks for a ferry of the aircraft that
			// found a defect to STN, and at 14:00 for one of the aircraft
			// with none, to leave at 16:00.
			ferry(d, "of finds to STN", n.finds, "HUB", "STN", local(1000), 60, local(930), nil)
			ferry(d, "of away to STN", n.clean[2], "HUB", "STN", local(1600), 60, local(1400), nil)
			// At 13:00 a seat chooses to fix the defect of stray, which
			// stands at STN with the part for it.
			id := n.seeded[1] + "#-1"
			if _, _, err := p.FixDefect(m, "YY", n.seeded[1], id, true, local(1300)); err != nil {
				say("day %d the seat cannot choose for stray: %v", d, err)
			}
		} else {
			// Before the day begins it asks for a ferry from STN, which is
			// no crew base, as early as it can leave. No pilot is at STN.
			// Then it asks for the same ferry with pilots of the hub who
			// ride the 2000 of b1 to STN.
			ferry(d, "of away from STN", n.clean[2], "STN", "HUB", local(0), 60, -1, nil)
			ride := m.Flights[1]
			ferry(d, "of away from STN with a ride", n.clean[2], "STN", "HUB", local(0), 60, -1, &ride)
		}
		flights := append([]world.Flight(nil), m.Flights...)
		sort.Slice(flights, func(i, j int) bool { return flights[i].Number < flights[j].Number })
		for _, f := range flights {
			a := p.Of(f)
			say("day %d %s: off %v cancelled %v out %d in %d by %s: %s", d, f.Number, a.Off, a.Cancelled, a.DepDelay, a.ArrDelay, p.Aircraft(f), a.Reason)
		}
		for _, c := range p.Checks(m, "YY") {
			say("day %d check %+v", d, c)
		}
		for _, s := range p.Strays(m, "YY") {
			say("day %d stray %s at %s begins %s", d, s.Tail, s.At, s.Begins)
		}
		for _, ad := range p.Defects(m, "YY", start+24*60-1) {
			for _, df := range ad.Open {
				// A defect of a day before day 0 has the minute of the draw.
				minute := df.Minute
				if df.Day >= 0 {
					minute = rel(minute)
				}
				say("day %d open defect of %s: found on day %d at %d, last day %d, tonight %v at %q", d, ad.Tail, df.Day, minute, df.Last, ad.Tonight, ad.NightAt)
			}
			for _, df := range ad.Closed {
				say("day %d closed defect of %s: found on day %d, closed at %s at minute %d, on day %d at %s", d, ad.Tail, df.Day, df.At, rel(df.Done), worldDay(df.Closed), df.Closed.Format("15:04"))
			}
		}
		p.Rebuild(m, onTime)
	}
	return out
}

// TestTheNightOfAShiftedCarrierIsTheSameNight is the guard of the nights
// and the stands in the plan, beside TestAShiftedDayOfACarrierIsTheSameDay.
// It flies 2 days of standsWorld with the carrier's day from 00:00 UTC, and
// with the DayStart, each minute and each time zone moved by 9 hours and
// by 19 hours. Each figure is the same in the 3 runs.
func TestTheNightOfAShiftedCarrierIsTheSameNight(t *testing.T) {
	n := nightTails(t)
	date := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	base := flyNight(t, 0, "Etc/UTC", date, n)
	for _, r := range []struct {
		name  string
		start int
		zone  string
		utc   time.Time
	}{{"9 hours", 540, "Etc/GMT+9", date}, {"19 hours", 1140, "Etc/GMT-5", date.AddDate(0, 0, -1)}} {
		got := flyNight(t, r.start, r.zone, r.utc, n)
		if len(got) != len(base) {
			t.Errorf("moved by %s the carrier has %d figures, and %d at 00:00 UTC", r.name, len(got), len(base))
		}
		shown := 0
		for i := range base {
			if i < len(got) && got[i] != base[i] {
				if shown++; shown <= 8 {
					t.Errorf("moved by %s:\n\tat 00:00 UTC: %s\n\tmoved:        %s", r.name, base[i], got[i])
				}
			}
		}
	}
	// The figures at 00:00 UTC that are worked by hand.
	has := func(want string) {
		t.Helper()
		for _, line := range base {
			if strings.HasPrefix(line, want) {
				return
			}
		}
		t.Errorf("the carrier has no figure %q", want)
	}
	// The ferry of 09:30 waits the 90 minutes of the callout: 11:00 to
	// 12:00. The ferry of 14:00 leaves when it was asked for, at 16:00.
	has(`day 0 ferry of finds to STN: out 660 in 720 failed ""`)
	has(`day 0 ferry of away to STN: out 960 in 1020 failed ""`)
	// away is at STN from 17:00, where its line has no leg. A ferry can
	// leave at the first minute of the next day: the night is 7 hours,
	// more than the 6 of a check, and STN is a station.
	has("day 0 check {Tail:away Days:0 Left:3 Done:STN Tonight:STN ")
	// finds is at STN from 12:00 with the defect that it found: the 12
	// hours of its night give the check there too.
	has("day 0 check {Tail:finds Days:0 Left:3 Done:HUB Tonight:STN ")
	// The stand of morning began on the day before, when it had flown 1
	// day: the check is not yet first. The station closes the defect, at
	// 350 minutes before 07:00, which is minute 70, and the 350 minutes
	// that are left are no check: it has its 2 days still.
	has("day 0 closed defect of morning: found on day -1, closed at HUB at minute 70, on day 0 at 01:10")
	has("day 0 check {Tail:morning Days:2 Left:1 Done: ")
	// counted flew on the Monday: it has the days since its check that its
	// name gives it, and not the 0 of an aircraft that stood the day.
	has(fmt.Sprintf("day 0 check {Tail:counted Days:%d ", hash("YY/"+n.counted, "check")%CheckDays))
	// monday has no leg before the next Monday. Its stand at the hub does
	// the work on its defect from the first minute of day 0.
	has("day 1 closed defect of monday: found on day -1, closed at HUB at minute ")
	// stray stands at STN, where the day before left it, and its line
	// has no leg from there. The seat chose at 13:00, minute 780: the
	// work begins then and ends its minutes later, on day 0. Day 1 has
	// that minute as a minute of the day before, 1,440 less.
	work := seedDefects("YY/"+n.seeded[1], 0)[0].Work
	has(fmt.Sprintf("day 1 closed defect of stray: found on day -1, closed at STN at minute %d, on day 0 at %02d:%02d", 780+work-1440, (780+work)/60, (780+work)%60))
	// finds stands at the hub before its first leg at 06:00, and finds
	// its defect at the minute of the draw, counted from the first minute
	// of the carrier's day. The 2 hours at the hub after its legs are not
	// the hours of the work, and the defect is open at STN in the night.
	_, drawn, _ := drawDefect("YY/"+n.finds, 0)
	has(fmt.Sprintf("day 0 open defect of finds: found on day 0 at %d, last day ", drawn))
	// No pilot is at an aircraft that stood the night away from a crew
	// base: the ferry does not fly. Pilots of the hub ride the 2000 of b1,
	// which is at STN at 2100: the ferry leaves 30 minutes later, at
	// minute 1,290, and is in at 1,350.
	has(`day 1 ferry of away from STN: out 0 in 0 failed "no crew is with away at STN: the reserve crew is at HUB, and away is at STN: a crew comes to an aircraft only on a leg that flies there"`)
	has(`day 1 ferry of away from STN with a ride: out 1290 in 1350 failed ""`)
	if testing.Verbose() {
		t.Log("\n" + strings.Join(base, "\n"))
	}
}
