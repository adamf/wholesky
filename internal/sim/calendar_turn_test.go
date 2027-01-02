package sim

import (
	"context"
	"log/slog"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"

	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/rescode"
	"github.com/adamf/jetway/pkg/store"
)

// turnsLogged counts the purges at the end of a day that a world logs.
// When it has the world, it keeps the number of the day in which each
// purge was logged.
type turnsLogged struct {
	n    atomic.Int64
	of   atomic.Pointer[Sim]
	mu   sync.Mutex
	days []int64
}

func (l *turnsLogged) Enabled(_ context.Context, lv slog.Level) bool { return lv >= slog.LevelInfo }
func (l *turnsLogged) WithAttrs([]slog.Attr) slog.Handler            { return l }
func (l *turnsLogged) WithGroup(string) slog.Handler                 { return l }
func (l *turnsLogged) Handle(_ context.Context, r slog.Record) error {
	if r.Message == "end-of-day purge" {
		if s := l.of.Load(); s != nil {
			l.mu.Lock()
			l.days = append(l.days, s.utcDay())
			l.mu.Unlock()
		}
		l.n.Add(1)
	}
	return nil
}

// askSeatsOn has the distribution system ask a carrier for seats in Y on
// a flight on a date of the wire, 1 passenger for a seat. It says whether
// the system holds the seats confirmed.
//
// The system sells a flight of the day from the availability that it
// last heard, and the carrier's answer comes a moment later: a refusal
// then takes the seat back. So the answer is read until it is the one
// that the test wants, for 60 seconds. On 1 starved processor the first
// reading had a seat of a flight that is off as confirmed, 3 times in 4,
// and with 6 other programs at work 1 run in 5 had it so after 15
// seconds, with no seat in the carrier's count or in its book.
func askSeatsOn(ctx context.Context, t *testing.T, s *Sim, f world.Flight, date time.Time, name string, seats int, want bool) bool {
	t.Helper()
	var names []gateway.BookingPassenger
	for i := 0; i < seats; i++ {
		names = append(names, gateway.BookingPassenger{Surname: name + string(rune('A'+i)), Given: "SIM", Title: "MR"})
	}
	res, err := s.GDS.Book(ctx, &gateway.BookingRequest{Passengers: names,
		Segments: []gateway.BookingSegment{{Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Date: strings.ToUpper(date.Format("02Jan")), Board: f.From, Off: f.To, Seats: seats}},
		Agent:    "wholesky", Channel: "sim"})
	if err != nil {
		t.Fatal(err)
	}
	settleAll(t, s, []string{res.PNR.RecordLocator})
	confirmed := func() bool {
		rec, err := s.GDSes[0].Store.GetPNR(ctx, res.PNR.RecordLocator)
		if err != nil {
			t.Fatal(err)
		}
		for _, sg := range rec.Segments {
			if sg.Carrier == f.Carrier && rescode.ActionCode(sg.Status).Confirmed() {
				return true
			}
		}
		return false
	}
	for until := time.Now().Add(answerWait); confirmed() != want && time.Now().Before(until); {
		time.Sleep(20 * time.Millisecond)
	}
	return confirmed()
}

// answerWait is the time that a test gives a carrier's answer to come to
// the distribution system, and bookWait the time that it gives a carrier
// to write its book.
const (
	answerWait = 60 * time.Second
	bookWait   = 15 * time.Second
)

// seatsOn is the seats of the cabins of a flight on a date of the wire,
// as the carrier's inventory has them.
func seatsOn(tn *host.Tenant, f world.Flight, date time.Time) int {
	cabins, _ := tn.Inventory.Departure(f.Carrier, f.Number, strings.ToUpper(date.Format("02Jan")), f.From)
	n := 0
	for _, c := range cabins {
		n += c.Seats
	}
	return n
}

// cabinOf is what the 3 places say about a flight on a date of the wire:
// the seats of its cabins, the seats that the count has sold, and the
// seats that the book holds.
type cabinOf struct{ seats, counted, inBook int }

// cabinAt reads the 3 places until they have the figures that the test
// wants, for 15 seconds: a carrier writes its book a moment after its
// count has a sale. It gives the last reading.
func cabinAt(ctx context.Context, t *testing.T, tn *host.Tenant, f world.Flight, date time.Time, want cabinOf) cabinOf {
	t.Helper()
	read := func() cabinOf {
		return cabinOf{seatsOn(tn, f, date), soldOn(tn, f, date), placesOn(ctx, t, tn, f, date)}
	}
	got := read()
	for until := time.Now().Add(bookWait); got != want && time.Now().Before(until); got = read() {
		time.Sleep(20 * time.Millisecond)
	}
	return got
}

// turnADay has a world go through a midnight, and waits until the books
// of the new day are counted. n is the midnights of the world with this
// one.
func turnADay(ctx context.Context, t *testing.T, s *Sim, turns *turnsLogged, n int64) {
	t.Helper()
	s.clock.Sync(time.Now(), 0, 0)
	if s.wrapDay(ctx) {
		t.Fatal("the world ended at midnight")
	}
	within(t, "the new day's books were not counted", func() bool {
		if turns.n.Load() < n {
			return false
		}
		for _, tn := range s.Tenants {
			if tn.Loading() {
				return false
			}
		}
		return true
	})
	// The travellers shop at 0600: a flight that has left is not sold.
	s.clock.Sync(time.Now(), 6*60, 0)
}

// daysFlight is the first flight of the small world with the days 13457
// that its own carrier flies: A50009 from AJA to DCM, with 150 seats.
func daysFlight(t *testing.T, s *Sim) world.Flight {
	t.Helper()
	var fs []world.Flight
	for _, code := range tenantCodes(s) {
		for _, f := range s.timetable(code) {
			if f.Days == "13457" && f.Marketing == "" {
				fs = append(fs, f)
			}
		}
	}
	sort.Slice(fs, func(i, j int) bool {
		return fs[i].Carrier+fs[i].Number+fs[i].From < fs[j].Carrier+fs[j].Number+fs[j].From
	})
	if len(fs) == 0 || fs[0].Carrier+fs[0].Number+fs[0].From != "A50009AJA" {
		t.Fatalf("the small world has %d flights of the days 13457; want A50009 from AJA as the first", len(fs))
	}
	return fs[0]
}

// cabinLawOf reads /invariants.json some times and gives the most cabins
// that a reading has as sold over their seats, the most breaches of law
// L14, and the cabins that the law checked in the last reading. The
// inventory gives its counts in no order, so 1 reading does not show a
// fault of the order.
func cabinLawOf(s *Sim, reads int) (oversold, breaches, checked int, first string) {
	for i := 0; i < reads; i++ {
		v := s.Invariants()
		oversold = max(oversold, len(v.Oversold))
		for _, l := range v.Laws {
			if l.Law != "L14" {
				continue
			}
			checked = l.Checked
			if l.Breaches > breaches {
				breaches = l.Breaches
				if l.First != nil {
					first = l.First.Subject + ": " + l.First.Text
				}
			}
		}
	}
	return oversold, breaches, checked, first
}

// The book of a day goes at its end, in a world with the calendar and no
// fill.
//
// The small world has 4 carriers and 1,501 flights. A50009 from AJA has
// 150 seats and the days 13457: it does not fly on a Tuesday or on a
// Saturday. The world starts on Sunday 24 January 2027 and has no fill.
// The world flies 1 date of the wire, W, again and again, and the
// calendar says which day each date is.
//
// Day 1, Sunday. W+8 is Monday 1 February: the flight has its 150 seats
// there, and 2 seats are sold. W+9 is Tuesday 2 February: the flight has
// no seat, and 1 seat is refused. 3 seats are sold on W, the Sunday. The
// law of the cabin checks 2 cabins, that of W and that of W+8, and each
// has the seats of its own date in the book: 3 and 2.
//
// Day 2, Monday 25 January. The Monday 1 February is W+7 now, and the
// flight has its 150 seats there. W+8 is the Tuesday: no seat, and no
// booking, because the book of the Sunday went at its end. The 3
// travellers of the Sunday are not on the flight of the Monday. A seat
// on W+8 is refused, 1 seat is sold on W+7 and 1 on W.
//
// Day 3, Tuesday 26 January. The flight is off on W: no seat and no
// booking. The Monday 1 February is W+6, with 150 seats. W+7 is the
// Tuesday: no seat and no booking. A seat on W and a seat on W+7 are
// refused.
//
// Until 1 January 2027 a world with no fill kept each record for 1 day
// after its day. On day 2 the cabin of W+8 had 2 seats sold of 0, and
// the cabin of W had the 3 travellers of the day before. On day 3 the
// cabin of W had 1 seat sold of 0, and that of W+7 had 1. The law of the
// cabin had 1 key for the cabins of the 2 dates of a flight: it held the
// 3 seats in the book of W against the count of W+8, which is 2.
func TestTheBookOfADayGoesAtItsEnd(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	sunday := time.Date(2027, 1, 24, 0, 0, 0, 0, time.UTC)
	turns := &turnsLogged{}
	s := bootWorld(t, Options{GDSCount: 1, Calendar: true, EconomyStart: sunday, Still: true, Log: slog.New(turns)})
	f, w := daysFlight(t, s), s.BookingDate
	tn := s.Tenants[f.Carrier]
	on := func(days int) time.Time { return w.AddDate(0, 0, days) }
	is := func(when string, days int, want cabinOf) {
		t.Helper()
		if got := cabinAt(ctx, t, tn, f, on(days), want); got != want {
			wd, _ := s.weekdayOn(on(days))
			t.Errorf("%s, W+%d (a %s): %d seats, %d in the count and %d in the book; want %d, %d and %d", when, days, wd, got.seats, got.counted, got.inBook, want.seats, want.counted, want.inBook)
		}
	}
	law := func(when string, cabins int) {
		t.Helper()
		if over, breaches, checked, first := cabinLawOf(s, 20); over != 0 || breaches != 0 || checked != cabins {
			t.Errorf("%s: %d cabins are sold over their seats, and law L14 has %d breaches in %d cabins; want none in %d. The first: %s", when, over, breaches, checked, cabins, first)
		}
	}
	s.clock.Sync(time.Now(), 6*60, 0)
	if got := s.calendarDay(); !got.Equal(sunday) {
		t.Fatalf("the world flies %s, want Sunday 24 January 2027", got.Format("Monday 2 January 2006"))
	}

	is("day 1", 8, cabinOf{150, 0, 0})
	is("day 1", 9, cabinOf{0, 0, 0})
	if !askSeatsOn(ctx, t, s, f, on(8), "MONDAY", 2, true) {
		t.Fatal("day 1: 2 seats on the Monday, W+8, were not confirmed")
	}
	if askSeatsOn(ctx, t, s, f, on(9), "TUESDAY", 1, false) {
		t.Error("day 1: a seat on the Tuesday, W+9, was confirmed, and the flight is off")
	}
	if !askSeatsOn(ctx, t, s, f, on(0), "SUNDAY", 3, true) {
		t.Fatal("day 1: 3 seats on the Sunday, W, were not confirmed")
	}
	is("day 1", 0, cabinOf{150, 3, 3})
	is("day 1", 8, cabinOf{150, 2, 2})
	is("day 1", 9, cabinOf{0, 0, 0})
	law("day 1", 2)

	turnADay(ctx, t, s, turns, 1)
	if got := s.calendarDay(); got.Weekday() != time.Monday {
		t.Fatalf("after 1 midnight the world flies a %s, want a Monday", got.Weekday())
	}
	is("day 2", 0, cabinOf{150, 0, 0})
	is("day 2", 7, cabinOf{150, 0, 0})
	is("day 2", 8, cabinOf{0, 0, 0})
	if n := recordsIn(ctx, t, tn.Store); n != 0 {
		t.Errorf("day 2: the carrier's book has %d records of the day before, want 0", n)
	}
	law("day 2", 0)
	if askSeatsOn(ctx, t, s, f, on(8), "TUESDAY", 1, false) {
		t.Error("day 2: a seat on the Tuesday, W+8, was confirmed, and the flight is off")
	}
	if !askSeatsOn(ctx, t, s, f, on(7), "MONDAY", 1, true) || !askSeatsOn(ctx, t, s, f, on(0), "TODAY", 1, true) {
		t.Fatal("day 2: a seat on the Monday, W+7, and a seat on W were not both confirmed")
	}
	is("day 2", 0, cabinOf{150, 1, 1})
	is("day 2", 7, cabinOf{150, 1, 1})
	law("day 2", 2)

	turnADay(ctx, t, s, turns, 2)
	if got := s.calendarDay(); got.Weekday() != time.Tuesday {
		t.Fatalf("after 2 midnights the world flies a %s, want a Tuesday", got.Weekday())
	}
	is("day 3", 0, cabinOf{0, 0, 0})
	is("day 3", 6, cabinOf{150, 0, 0})
	is("day 3", 7, cabinOf{0, 0, 0})
	law("day 3", 0)
	if askSeatsOn(ctx, t, s, f, on(0), "TODAY", 1, false) || askSeatsOn(ctx, t, s, f, on(7), "TUESDAY", 1, false) {
		t.Error("day 3: a seat on a Tuesday, W or W+7, was confirmed, and the flight is off")
	}
	law("day 3", 0)
}

// The book of a day goes before the world is in the next day.
//
// The world starts on Monday 25 January 2027, with the calendar and no
// fill. 2 seats of A50009 are sold on W: the flight flies on a Monday and
// has 150 seats. The world goes through 1 midnight, and beside the turn
// /invariants.json is read again and again. On the Tuesday the flight is
// off: no seat, no seat in the count and none in the book. No reading has
// a cabin sold over its seats, and the purge of the turn was logged in
// the day that ended.
//
// Until 1 January 2027 the turn of the UTC day moved the day first and
// took the book after it, beside the loop. The turn of a carrier's own
// day took the book first. For the time of the purge, which waits 20
// milliseconds after each carrier, the cabin had 2 seats sold of 0.
func TestTheBookGoesBeforeTheDayTurns(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	monday := time.Date(2027, 1, 25, 0, 0, 0, 0, time.UTC)
	turns := &turnsLogged{}
	s := bootWorld(t, Options{GDSCount: 1, Calendar: true, EconomyStart: monday, Still: true, Log: slog.New(turns)})
	turns.of.Store(s)
	f, w := daysFlight(t, s), s.BookingDate
	tn := s.Tenants[f.Carrier]
	s.clock.Sync(time.Now(), 6*60, 0)
	if !askSeatsOn(ctx, t, s, f, w, "MONDAY", 2, true) {
		t.Fatal("2 seats on the Monday, W, were not confirmed")
	}
	if got, want := cabinAt(ctx, t, tn, f, w, cabinOf{150, 2, 2}), (cabinOf{150, 2, 2}); got != want {
		t.Fatalf("on the Monday W has %+v, want %+v", got, want)
	}
	day := s.utcDay()
	stop, done := make(chan struct{}), make(chan struct{})
	var seen []Oversold
	reads := 0
	go func() {
		defer close(done)
		for {
			select {
			case <-stop:
				return
			default:
			}
			if v := s.Invariants(); len(v.Oversold) > 0 && seen == nil {
				seen = v.Oversold
			}
			reads++
			time.Sleep(200 * time.Microsecond)
		}
	}()
	turnADay(ctx, t, s, turns, 1)
	close(stop)
	<-done
	if got := s.calendarDay(); got.Weekday() != time.Tuesday || s.utcDay() != day+1 {
		t.Fatalf("after 1 midnight the world flies a %s in day %d, want a Tuesday in day %d", got.Weekday(), s.utcDay(), day+1)
	}
	if len(seen) > 0 {
		t.Errorf("while the day turned, %d cabins were sold over their seats: the first is %+v", len(seen), seen[0])
	}
	turns.mu.Lock()
	logged := append([]int64(nil), turns.days...)
	turns.mu.Unlock()
	if len(logged) != 1 || logged[0] != day {
		t.Errorf("the purge of the turn was logged in the days %v, want 1 purge in day %d, the day that ended", logged, day)
	}
	if got := cabinAt(ctx, t, tn, f, w, cabinOf{}); got != (cabinOf{}) || reads < 10 {
		t.Errorf("on the Tuesday W has %+v after %d reads of the check; want no seat, no seat sold, no booking, and 10 reads or more", got, reads)
	}
}

// A world with no fill and no calendar keeps a record for 1 day after
// its day, as before: each flight flies each day, and no cabin loses its
// seats at a turn.
//
// 3 seats are sold on A50009 on W and 2 on W+8. After 1 midnight the
// book and the count have them. After the second midnight they are more
// than 1 day old, and the purge of the turn takes them.
func TestAWorldWithNoCalendarKeepsARecordForADay(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	turns := &turnsLogged{}
	s := bootWorld(t, Options{GDSCount: 1, Still: true, Log: slog.New(turns)})
	f, w := daysFlight(t, s), s.BookingDate
	tn := s.Tenants[f.Carrier]
	s.clock.Sync(time.Now(), 6*60, 0)
	if s.booksGo() {
		t.Fatal("the books of a world with no fill and no calendar go at a turn")
	}
	if !askSeatsOn(ctx, t, s, f, w, "TODAY", 3, true) || !askSeatsOn(ctx, t, s, f, w.AddDate(0, 0, 8), "LATER", 2, true) {
		t.Fatal("3 seats on W and 2 on W+8 were not both confirmed")
	}
	if got, far := cabinAt(ctx, t, tn, f, w, cabinOf{150, 3, 3}), cabinAt(ctx, t, tn, f, w.AddDate(0, 0, 8), cabinOf{150, 2, 2}); got.inBook != 3 || far.inBook != 2 {
		t.Fatalf("the carrier's book has %d seats on W and %d on W+8, want 3 and 2", got.inBook, far.inBook)
	}
	today, later := []cabinOf{{150, 3, 3}, {150, 0, 0}}, []cabinOf{{150, 2, 2}, {150, 0, 0}}
	for n := range today {
		turnADay(ctx, t, s, turns, int64(n+1))
		if got, far := cabinAt(ctx, t, tn, f, w, today[n]), cabinAt(ctx, t, tn, f, w.AddDate(0, 0, 8), later[n]); got != today[n] || far != later[n] {
			t.Errorf("after %d midnights: W has %+v and W+8 has %+v; want %+v and %+v", n+1, got, far, today[n], later[n])
		}
		if over, breaches, _, first := cabinLawOf(s, 20); over != 0 || breaches != 0 {
			t.Errorf("after %d midnights: %d cabins are sold over their seats, and law L14 has %d breaches: %s", n+1, over, breaches, first)
		}
	}
}

// The law of the cabin holds the books of a date against the count of
// that date, and names the date of a cabin that is not of the day.
//
// 3 seats of A50009 are sold on W and 2 on W+8. The law checks 2 cabins
// and has no breach. A record with 1 seat on W is then written into the
// carrier's book beside the count, as a door that does not ask the count
// writes it. The cabin of the day has 1 breach: its books hold 4 seats
// and its count has 3. The breach names the flight with no date, as the
// board names the flight of the day.
//
// A second record beside the count has 1 seat on W+8, and the clock goes
// to 23:00. The flight of the day has left, and the pass that forgets
// flown records can take its bookings: the law does not hold the books
// of its cabin. The flight of W+8 has not left: the plan of the day is
// about the date that the carrier flies. Its cabin has 1 breach: the
// books hold 3 seats and the count has 2. The breach names the flight
// with its date, as A59 of 08FEB when W is 31 January.
func TestTheLawOfTheCabinNamesTheDate(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s := bootWorld(t, Options{GDSCount: 1, Still: true})
	f, w := daysFlight(t, s), s.BookingDate
	tn, later := s.Tenants[f.Carrier], w.AddDate(0, 0, 8)
	s.clock.Sync(time.Now(), 6*60, 0)
	if !askSeatsOn(ctx, t, s, f, w, "TODAY", 3, true) || !askSeatsOn(ctx, t, s, f, later, "LATER", 2, true) {
		t.Fatal("3 seats on W and 2 on W+8 were not both confirmed")
	}
	if got, far := cabinAt(ctx, t, tn, f, w, cabinOf{150, 3, 3}), cabinAt(ctx, t, tn, f, later, cabinOf{150, 2, 2}); got.inBook != 3 || far.inBook != 2 {
		t.Fatalf("the carrier's book has %d seats on W and %d on W+8, want 3 and 2", got.inBook, far.inBook)
	}
	if over, breaches, checked, first := cabinLawOf(s, 20); over != 0 || breaches != 0 || checked != 2 {
		t.Fatalf("with the 5 seats sold: %d cabins over their seats, %d breaches of law L14 in %d cabins; want none in 2. The first: %s", over, breaches, checked, first)
	}
	beside := func(n int, day time.Time) {
		t.Helper()
		rec := preDay(n, "BESIDE", 1, day, "ota", f)
		rec.CreatedAt, rec.UpdatedAt = time.Now().UTC(), time.Now().UTC()
		if err := tn.Store.CreatePNR(ctx, rec, []store.Event{{Type: "created"}}); err != nil {
			t.Fatal(err)
		}
	}
	holds := func(when, want string) {
		t.Helper()
		for i := 0; i < 20; i++ {
			if _, breaches, checked, first := cabinLawOf(s, 1); breaches != 1 || checked != 2 || first != want {
				t.Fatalf("%s, reading %d: %d breaches of law L14 in %d cabins, the first: %s; want 1 in 2: %s", when, i+1, breaches, checked, first, want)
			}
		}
	}
	beside(1, w)
	holds("with a record of the day beside the count", "A59 from AJA, cabin Y: the books hold 4 seats of the cabin and the count has 3: the count is 1 short")
	beside(2, later)
	s.clock.Sync(time.Now(), 23*60, 0)
	holds("at 23:00, with a record of W+8 beside the count too", "A59 of "+strings.ToUpper(later.Format("02Jan"))+" from AJA, cabin Y: the books hold 3 seats of the cabin and the count has 2: the count is 1 short")
}

// placesOn is the seats that live segments of a carrier's book hold on a
// flight on a date of the wire.
func placesOn(ctx context.Context, t *testing.T, tn *host.Tenant, f world.Flight, date time.Time) int {
	t.Helper()
	rows, err := tn.Store.SoldSeats(ctx, f.Carrier, strings.ToUpper(date.Format("02Jan")))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, r := range rows {
		if strings.TrimLeft(r.FlightNum, "0") == strings.TrimLeft(f.Number, "0") && r.Board == f.From && liveSegment(r.Status) {
			n += r.Seats
		}
	}
	return n
}
