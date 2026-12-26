package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/ats"
	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// A world with the calendar flies through a midnight by the day's own
// loop, and a flight that is off is no flight of the day and no
// cancellation.
//
// The world starts on Tuesday 26 January 2027 at 2140, and its books are
// written. Some of its flights do not fly on a Tuesday. The loop flies the
// evening, flies the day's last minutes, makes its last call for the
// cancellations that nobody was told of, closes the day and starts the
// Wednesday. The test sets the clock, which stands between: to 2330, to
// 2359 and to 0002. The loop reads it at each of its turns, so the test
// takes the same turns on a machine that is loaded. Until 26 December 2026 the last call announced each flight
// that was off as a cancellation: on a live world Lufthansa's tape had 24
// incidents "cancelled: not flown on a Tuesday", each with the messages
// of a cancellation.
//
// While the Tuesday flies, a flight that is off is not for sale: a
// request for a seat gets UN and the inventory has no line for it. No
// cancellation of it is on the list of announcements, and the airport
// does not have it as cancelled. No party misses a connection off it, and
// no bag is rushed on it.
//
// After the midnight no tape has a cancellation of it, and the
// distribution system got no ASM CNL for it. Air traffic control got no
// more cancelled flight plans than the tapes have cancellations. The
// scorecard of the closed Tuesday counts the flights of the Tuesday, and
// its export has 1 row for each. The new day is the Wednesday: each
// flight flies, and each is in the inventory.
func TestAFlightThatIsOffIsNoCancellationAtMidnight(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Minute)
	defer cancel()
	tuesday := time.Date(2027, 1, 26, 0, 0, 0, 0, time.UTC)
	// The carriers' records are of the 6 days before: from the Wednesday,
	// which is a quiet day as the Tuesday is, and on which each flight
	// flew.
	s, err := Boot(ctx, smallWorld(t), Options{GDSCount: 1, Fill: 0.8, BurnIn: 6, Calendar: true, EconomyStart: tuesday,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	w := seatWorld{s}
	day := s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))

	// The flights of the Tuesday by carrier, and those that are off.
	flying, off := map[string]int{}, map[string]world.Flight{}
	offOver := map[string]bool{} // a flight that is off, by its name on the tape and its sector
	for code := range s.Tenants {
		for _, f := range s.Flights[code] {
			if f.Flies(time.Tuesday) {
				flying[code]++
				continue
			}
			off[dayplan.Key(f)] = f
			offOver[f.Carrier+strings.TrimLeft(f.Number, "0")+" "+f.From+"-"+f.To] = true
		}
	}
	if len(off) < 5 {
		t.Fatalf("the small world has %d flights that are off on a Tuesday: the test needs some", len(off))
	}
	forSale := func(f world.Flight) (lines int, answer string) {
		tn := s.Tenants[f.Carrier]
		lines = len(tn.Inventory.Availability([]avail.Key{avail.NewKey(f.Carrier, f.Number, day, f.From, f.To, "Y")}, time.Now()))
		p := &pnr.PNR{Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, WireDate: wire, Board: f.From, Off: f.To, Class: "Y", Status: "HN", Seats: 1}}}
		out, err := tn.Inventory.Decide(ctx, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		return lines, out[p.Segments[0].Key()]
	}
	for _, f := range off {
		if f.Marketing != "" && f.Marketing != f.Carrier {
			continue
		}
		if lines, answer := forSale(f); lines != 0 || answer != "UN" {
			t.Fatalf("%s%s is off on the Tuesday: its availability has %d lines and a request for a seat gets %s, want none and UN", f.Carrier, f.Number, lines, answer)
		}
	}

	// look is 1 look at the Tuesday for a flight that is off and is
	// taken as a flight of the day.
	leak := map[string]bool{}
	look := func(board bool) {
		for key, f := range off {
			if _, said := s.announced.Load(key); said {
				leak[fmt.Sprintf("%s%s is on the list of announced cancellations", f.Carrier, f.Number)] = true
			}
			if s.Tenants[f.Carrier].Cancelled(f, day) {
				leak[fmt.Sprintf("the airport has %s%s as cancelled", f.Carrier, f.Number)] = true
			}
		}
		for code, tn := range s.Tenants {
			for _, ms := range tn.Missed() {
				// An arrival after midnight left on the Monday.
				left := time.Tuesday
				if ms.Inbound.ArrMin >= 24*60 {
					left = time.Monday
				}
				if !ms.Inbound.Flies(left) {
					leak[fmt.Sprintf("a party of %s%s missed its connection off %s%s, which did not fly", code, ms.Flight.Number, ms.Inbound.Carrier, ms.Inbound.Number)] = true
				}
			}
			if !board {
				continue
			}
			for _, st := range w.Flights(code) {
				if _, on, ok := strings.Cut(st.Rushed, "rushed on "); ok && offOver[on+" "+st.From+"-"+st.To] {
					leak[fmt.Sprintf("the bags of %s were rushed on %s, which is off", st.Flight, on)] = true
				}
			}
		}
	}
	// turns waits for the loop to end some turns, and looks at the day
	// while it waits. The loop reads the clock at the start of a turn: 2
	// turns after the clock is set, 1 whole turn has flown to that minute.
	looks := 0
	turns := func(n int) {
		t.Helper()
		for last := s.loop.turned.Load(); n > 0; time.Sleep(50 * time.Millisecond) {
			if ctx.Err() != nil {
				stage, _ := s.loop.stage.Load().(string)
				t.Fatalf("the day's loop did not turn: the clock is at %s and the loop at %q", hhmm(int(s.clock.Pos(time.Now()))), stage)
			}
			if now := s.loop.turned.Load(); now != last {
				last, n = now, n-1
			}
			if s.today() == 0 {
				look(looks%20 == 0)
				looks++
			}
		}
	}
	s.clock.Sync(time.Now(), 21*60+40, 0)
	go s.FlyDay(ctx)
	turns(2) // the books are in, and the loop turns
	// A trial of the revenue desk sells days like today: the flights of
	// the Tuesday. Before, each of its days sold each flight of the week
	// to the travellers of the Tuesday. The desk's record of trips has
	// no trip over a flight that is off.
	for code, n := range flying {
		if s.External(code) || n == 0 {
			continue
		}
		raw, _ := json.Marshal(RevTrialRequest{Overbook: ptrTo(0.0), Days: 1})
		tv, err := w.RMWhatIf(ctx, code, raw)
		if err != nil {
			t.Fatalf("a trial for %s: %v", code, err)
		}
		if trial := tv.(RevTrial); trial.InForce.Flights != n || trial.Trial.Flights != n {
			t.Errorf("a day of a trial for %s sells %d flights in force and %d as tried, want the %d of a Tuesday", code, trial.InForce.Flights, trial.Trial.Flights, n)
		}
		break
	}
	asked, listed := 0, 0
	for _, f := range off {
		if f.Marketing != "" && f.Marketing != f.Carrier {
			continue
		}
		if asked == 0 {
			if _, err := w.RMTrips(f.Carrier, f.Carrier+f.Number, f.From, "", ""); err == nil || !strings.Contains(err.Error(), "not flown on a Tuesday") {
				t.Errorf("the trips over %s%s, which is off: %v", f.Carrier, f.Number, err)
			}
		}
		// The trips of the flight's market are over the flights of the
		// Tuesday. The carrier's records have trips over the flight
		// too, from the days on which it flies.
		tv, err := w.RMTrips(f.Carrier, "", "", f.From, f.To)
		if err != nil {
			t.Fatalf("the trips of the market %s-%s: %v", f.From, f.To, err)
		}
		name := fmt.Sprintf("%s%s %s-%s", f.Carrier, f.Number, f.From, f.To)
		for _, trip := range tv.(RevTrips).Trips {
			listed++
			if strings.Contains(trip.Trip, name) {
				t.Errorf("the trips of the market %s-%s have %q, with %.1f passengers to come on a flight that is off", f.From, f.To, trip.Trip, trip.ToCome)
			}
		}
		if asked++; asked == 40 {
			break
		}
	}
	if listed == 0 {
		t.Error("the markets of 40 flights that are off have no trip on the Tuesday")
	}

	for _, minute := range []float64{23*60 + 30, 23*60 + 59} {
		s.clock.Sync(time.Now(), minute, 0)
		turns(2)
	}
	look(true)
	// The midnight: the world's day number moves when the Tuesday is
	// closed.
	s.clock.Sync(time.Now(), 2, 0)
	for s.today() == 0 {
		if ctx.Err() != nil {
			stage, _ := s.loop.stage.Load().(string)
			t.Fatalf("the midnight did not come: the loop is at %q", stage)
		}
		look(false)
		looks++
		time.Sleep(20 * time.Millisecond)
	}
	// The books of the Wednesday, and the announcements that the last
	// minutes began.
	for {
		if _, held := s.Held(); !held && s.desksBusy.Load() == 0 {
			break
		}
		if ctx.Err() != nil {
			t.Fatal("the clock is still held for the books of the Wednesday")
		}
		time.Sleep(50 * time.Millisecond)
	}
	time.Sleep(500 * time.Millisecond)
	for l := range leak {
		t.Error(l)
	}

	// The tapes: no cancellation of a flight that is off.
	cancellations := map[string]int{}
	for code := range s.Tenants {
		for _, e := range s.Airline.Tape(code) {
			if e.Kind != "incident" || !strings.Contains(e.Text, " cancelled: ") {
				continue
			}
			cancellations[code]++
			if name, _, _ := strings.Cut(e.Text, " cancelled: "); offOver[name] || strings.Contains(e.Text, dayplan.ReasonOff) {
				t.Errorf("the tape of %s has %q", code, e.Text)
			}
		}
	}
	// The distribution system: no ASM CNL for a flight that is off.
	msgs, err := s.GDSStore.ListMessages(ctx, store.MessageFilter{Limit: 100000})
	if err != nil {
		t.Fatal(err)
	}
	asms := 0
	for _, m := range msgs {
		if m.Direction != store.Inbound || !strings.HasPrefix(m.Kind, "ASM") {
			continue
		}
		full, err := s.GDSStore.GetMessage(ctx, m.ID)
		if err != nil || !strings.Contains(string(full.Raw), "CNL") {
			continue
		}
		asms++
		for _, f := range off {
			if strings.Contains(string(full.Raw), f.Carrier+f.Number+"/"+wire) {
				t.Errorf("the distribution system got an ASM CNL for %s%s, which is off:\n%s", f.Carrier, f.Number, full.Raw)
			}
		}
	}
	// Air traffic control: 1 cancelled flight plan at most for each
	// cancellation on a tape.
	for code, tn := range s.Tenants {
		if n := tn.ATSMessages()[ats.TypeCNL]; n > cancellations[code] {
			t.Errorf("%s heard of %d cancelled flight plans, and its tape has %d cancellations", code, n, cancellations[code])
		}
	}

	// The scorecard of the closed Tuesday, and its flights.
	for code, n := range flying {
		sc, err := w.Export(code, "scorecard", 0)
		if err != nil || len(sc.Rows) != 1 {
			t.Fatalf("the scorecard of the closed day of %s: %v", code, err)
		}
		row := map[string]string{}
		for i, c := range sc.Columns {
			row[c] = fmt.Sprint(sc.Rows[0][i])
		}
		if row["flights"] != fmt.Sprint(n) || row["closed"] != "true" {
			t.Errorf("the scorecard of the closed Tuesday of %s counts %s flights (%s flown, %s cancelled), want the %d of a Tuesday", code, row["flights"], row["flown"], row["cancelled"], n)
		}
		fl, err := w.Export(code, "flights", 0)
		if err != nil || len(fl.Rows) != n {
			t.Errorf("the flights of the closed Tuesday of %s: %d rows, want %d (%v)", code, len(fl.Rows), n, err)
		}
	}

	// The Wednesday.
	if got := s.calendarDay(); got.Weekday() != time.Wednesday || s.today() != 1 {
		t.Errorf("after the midnight the world is on day %d, %s", s.today(), got.Format("Monday 2 January 2006"))
	}
	for key, f := range off {
		if fate := s.fate.Of(f); fate.Off {
			t.Errorf("%s%s is off on the Wednesday: %+v", f.Carrier, f.Number, fate)
		}
		if _, said := s.announced.Load(key); said {
			t.Errorf("%s%s is on the Wednesday's list of announced cancellations", f.Carrier, f.Number)
		}
		if f.Marketing != "" && f.Marketing != f.Carrier {
			continue
		}
		if lines, _ := forSale(f); lines != 1 {
			t.Errorf("%s%s flies on the Wednesday, and its availability has %d lines", f.Carrier, f.Number, lines)
		}
	}
	// The books of the Wednesday are in. A world that starts and finds
	// them keeps them when it continues a saved day. When it does not,
	// it writes them again: the books are of the wire's date, which each
	// day of the week has, and the world does not know which day's they
	// are. A world with no calendar keeps the books that it finds.
	if !s.dayFilled(ctx) {
		t.Error("the books of the Wednesday are not in")
	}
	kept := func(calendar, continues, refill bool) bool {
		s.calendar, s.dayContinues, s.refill = calendar, continues, refill
		return s.keepsBooks(ctx)
	}
	if kept(true, false, false) || !kept(true, true, false) || !kept(false, false, false) || kept(true, true, true) || kept(false, false, true) {
		t.Errorf("a world keeps the books that it finds: with the calendar and no saved day %v, with a saved day that continues %v, with no calendar %v, when the day is new %v and %v; want false, true, true, false, false",
			kept(true, false, false), kept(true, true, false), kept(false, false, false), kept(true, true, true), kept(false, false, true))
	}
	s.calendar, s.dayContinues, s.refill = true, false, false

	told := 0
	for _, n := range cancellations {
		told += n
	}
	t.Logf("%d flights fly on the Tuesday and %d are off; %d cancellations on the tapes, %d ASM CNL at the distribution system; %d looks; the test took %s",
		len(s.everyFlight())-len(off), len(off), told, asms, looks, time.Since(started).Round(time.Second))
}
