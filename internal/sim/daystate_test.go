package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// dayPicture is all that a test reads of a world's day.
type dayPicture struct {
	Fates    map[string]dayplan.Flight
	Aircraft map[string]string
	Fleet    map[string][]dayplan.Tail
	Ferries  map[string][]dayplan.Ferry
	Strays   map[string][]dayplan.Stray
	Left     map[string]string
	Starts   map[string]string
	// Crews is the crew of each duty by name, by carrier, tail and number.
	Crews     map[string][]string
	Summary   dayplan.Summary
	Announced []string
	Asked     []string
	Waits     map[string][3]int
	DayN      int
}

// pictureOf reads a world's day at a minute.
func pictureOf(s *Sim, minute int) dayPicture {
	p := dayPicture{Fates: map[string]dayplan.Flight{}, Aircraft: map[string]string{}, Fleet: map[string][]dayplan.Tail{},
		Ferries: map[string][]dayplan.Ferry{}, Strays: map[string][]dayplan.Stray{}, Crews: map[string][]string{}, Waits: map[string][3]int{}}
	for code, fs := range s.Flights {
		duties := map[string]map[int]bool{}
		for _, f := range fs {
			fate := s.fate.Of(f)
			p.Fates[dayplan.Key(f)] = fate
			p.Aircraft[dayplan.Key(f)] = s.fate.Aircraft(f)
			if duties[f.Tail] == nil {
				duties[f.Tail] = map[int]bool{}
			}
			duties[f.Tail][fate.Duty] = true
		}
		p.Fleet[code] = s.fate.Fleet(s.Manifest, code, minute)
		p.Ferries[code] = s.fate.Ferries(code)
		p.Strays[code] = s.fate.Strays(s.Manifest, code)
		for _, fe := range p.Ferries[code] {
			var n int
			fmt.Sscanf(fe.Number, "%d", &n) //nolint:errcheck
			if duties[fe.Aircraft] == nil {
				duties[fe.Aircraft] = map[int]bool{}
			}
			duties[fe.Aircraft][n] = true
		}
		for tail, ns := range duties {
			for n := range ns {
				if crew := s.Workforce.CrewOf(code, tail, n); len(crew) > 0 {
					p.Crews[fmt.Sprintf("%s/%s/%d", code, tail, n)] = crew
				}
			}
		}
		d, min, saved := s.waitsToday(code)
		p.Waits[code] = [3]int{d, min, saved}
	}
	p.Left, p.Starts = s.fate.Left(), s.fate.Starts()
	_, _, p.Summary = s.fate.Picture()
	p.Announced = keysOfMap(&s.announced)
	p.Asked = keysOfMap(&s.askedAircraft)
	_, p.DayN = s.Workforce.Day()
	return p
}

// linesByTail is a carrier's legs by tail, each in the order of departure,
// and the tails in order.
func linesByTail(s *Sim, code string) (map[string][]world.Flight, []string) {
	lines := map[string][]world.Flight{}
	for _, f := range s.Flights[code] {
		lines[f.Tail] = append(lines[f.Tail], f)
	}
	var tails []string
	for tail, legs := range lines {
		sort.Slice(legs, func(i, j int) bool { return legs[i].DepMin < legs[j].DepMin })
		tails = append(tails, tail)
	}
	sort.Strings(tails)
	return lines, tails
}

// A world that is stopped and started again continues its day. The world
// has sockets and a state file, and the clock is the test's.
//
// The first world. 200 minutes before the first leg of a line, the seat
// that runs operations cancels that leg with the lever: the cancellation
// is announced, the aircraft stays, and the second leg has no aircraft.
// The seat is asked about it and answers ferry: the ferry leaves at the
// time the cancelled leg was to leave, when its crew is at the aircraft,
// and the second leg flies. Another departure waits 7 minutes for 5
// connecting passengers. An airport that no flight uses is closed. The
// keeper writes the day file while the world runs. Then the world is
// stopped.
//
// The second world starts from the files at the same minute. Its day is
// the day that was stopped: each flight's fate, each aircraft's place and
// legs, the ferry, the crew of each duty by name, the cancellation that
// was announced, the question that was asked, the wait and the closed
// airport. The cancellation that was announced before the stop is heard,
// which makes it final. The carrier's own system hears of it again.
// Each line worked again changes nothing. Then the last leg of another
// line is cancelled. Its aircraft then ends the day where that leg was
// to leave. The world is stopped.
//
// The third world starts 100 minutes of the clock before the minute that
// was saved: the clock has passed midnight. The saved day has ended. The
// workforce is on day 1, and the captain of a duty that flew has that
// duty in the record: the report 60 minutes before its first leg, the
// release 15 minutes after its last arrival, and the minutes in the air.
// The plan is of a new day: no ferry is in it, nothing is announced, and
// the aircraft of the cancelled last leg begins the day where that leg
// was to leave. The books are written again for the new day.
//
// The fourth world starts at the same minute as the third and continues
// its day: day 1, with the captain's record as the third world had it.
// That record comes from the file of the crews' records. Midnight in that
// world writes the records of day 2. Then a signal stops it, and the day
// is written at that moment.
func TestAWorldThatStopsAndStartsAgainContinuesItsDay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	m := smallWorld(t)
	boot := func(at float64) *Sim {
		s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, LinkSecret: "keep", DecisionWindow: time.Minute, clockAt: &at})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := boot(0)
	if s.day == nil || s.day.did != "" {
		t.Fatalf("a world with no day file put a day back: %+v", s.day)
	}
	cc := s.Manifest.Carriers[0].Designator
	lines, tails := linesByTail(s, cc)
	var first, second world.Flight
	for _, tail := range tails {
		legs := lines[tail]
		if len(legs) >= 2 && legs[0].DepMin >= 300 && legs[1].From == legs[0].To && legs[1].From != legs[0].From && !s.fate.Of(legs[0]).Cancelled && !s.fate.Of(legs[1]).Cancelled {
			first, second = legs[0], legs[1]
			break
		}
	}
	if first.Tail == "" {
		t.Fatal("the world has no line of 2 legs to cancel the first of")
	}
	now := first.DepMin - 200
	s.clock.Sync(time.Now(), float64(now), 0)
	_, token, err := s.Airline.Take(cc, "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual(cc, token, "ops", true); err != nil {
		t.Fatal(err)
	}
	if _, err := (seatWorld{s}).Act(ctx, cc, airline.Action{Kind: "cancel", Flight: first.Carrier + first.Number, Board: first.From}); err != nil {
		t.Fatal(err)
	}
	if a := s.fate.Of(second); a.Reason != "no aircraft: "+first.Tail+" is at "+first.From {
		t.Fatalf("%s after the cancellation: %+v", flightName(second), a)
	}
	answer(t, s, cc, token, "ferry")
	for wait := time.Now().Add(10 * time.Second); s.fate.Of(second).Cancelled || len(keysOfMap(&s.deciding)) > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("%s after the seat answered ferry: %+v", flightName(second), s.fate.Of(second))
		}
	}
	// A departure of another aircraft, later in the day, waits 7 minutes.
	var waits, last, flown world.Flight
	for _, tail := range tails {
		legs := lines[tail]
		if tail == first.Tail || len(legs) < 2 {
			continue
		}
		end := legs[len(legs)-1]
		clean := true
		for _, f := range legs {
			if a := s.fate.Of(f); a.Cancelled || a.Reserve || a.Duty != 1 {
				clean = false
			}
		}
		// The roster has a duty as the plan described it at the gate: the
		// record does not have the last leg's own wait for a runway or for
		// a gate. The test holds the record to the whole arrival delay, so
		// it takes a line whose last leg has no such wait. Since 26
		// December 2026 the compiled schedule has other times, and on 15
		// July the line that the test took had a last leg that waits 2
		// minutes for the runway.
		if a := s.fate.Of(end); a.Queue != 0 || a.Hold != 0 || a.GateWait != 0 || a.DeIce != 0 {
			clean = false
		}
		switch {
		case waits.Tail == "" && !s.fate.Of(legs[0]).Cancelled && legs[0].DepMin-lastCounterWave > now+10:
			waits = legs[0]
		case last.Tail == "" && !s.fate.Of(end).Cancelled && end.DepMin > now+10:
			last = end
		case flown.Tail == "" && clean && legs[0].DepMin >= 120:
			flown = legs[0]
		}
	}
	if waits.Tail == "" || last.Tail == "" || flown.Tail == "" {
		t.Fatalf("the world has no 3 other lines for the test: %q %q %q", waits.Tail, last.Tail, flown.Tail)
	}
	// The keeper writes the day while the world runs: the cancellation
	// first, and then what changes after that.
	written := func(what string, ok func(st *dayState) bool) {
		t.Helper()
		for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
			if _, st, err := readDayFile(path + ".day"); err == nil && ok(st) {
				return
			}
			if time.Now().After(wait) {
				t.Fatalf("the keeper did not write %s while the world ran", what)
			}
		}
	}
	written("the cancellation", func(st *dayState) bool { return st.Plan.Flights[dayplan.Key(first)].Cancelled })
	was := s.fate.Of(waits).DepDelay
	if n, err := s.planWait(waits, was+7, 5); err != nil || n != 7 {
		t.Fatalf("the wait: %d, %v", n, err)
	}
	// The day's loop sees the wait at this minute: the ground events of
	// the flight after it come 7 minutes later.
	if later := s.groundLater(waits, waits.DepMin-lastCounterWave, now); later != 7 {
		t.Fatalf("the counter's last wave comes %d minutes later, want 7", later)
	}
	// An airport that no flight of the world uses is closed.
	const shut = "ZZZ"
	s.closedMu.Lock()
	s.closed[shut] = true
	s.closedMu.Unlock()

	written("the wait and the closed airport", func(st *dayState) bool { return len(st.Waits) == 1 && len(st.Closed) == 1 })
	before := pictureOf(s, now)
	if len(before.Announced) != 1 || len(before.Asked) != 1 || before.Waits[cc] != [3]int{1, 7, 5} || len(before.Ferries[cc]) != 1 || before.Ferries[cc][0].Out != first.DepMin {
		t.Fatalf("the day before the stop: announced %v, asked %v, waits %v, ferries %+v", before.Announced, before.Asked, before.Waits[cc], before.Ferries[cc])
	}
	if len(before.Crews) == 0 {
		t.Fatal("the day before the stop has no crew by name")
	}
	// A second airport closes in the moment before the stop: the stop
	// writes the day as it stands, and not as the keeper last had it.
	s.closedMu.Lock()
	s.closed["YYY"] = true
	s.closedMu.Unlock()
	// The stop writes the day before it ends the world's context. A
	// question that a seat has open takes its default when the context
	// ends, and that is after the write.
	endWorld := s.cancel
	s.cancel = func() {
		if _, st, err := readDayFile(path + ".day"); err != nil || !strings.Contains(strings.Join(st.Closed, " "), "YYY") {
			t.Errorf("the world's context ends before the day is written: %v", err)
		}
		endWorld()
	}
	s.Stop()
	// Nothing is written after the stop.
	s.closedMu.Lock()
	s.closed["WWW"] = true
	s.closedMu.Unlock()
	if err := s.writeDay(); err != nil {
		t.Fatal(err)
	}

	// The second world, at the same minute.
	s2 := boot(float64(now))
	if s2.day.did != "the saved day continues" {
		t.Fatalf("the second world: %s", s2.day.did)
	}
	after := pictureOf(s2, now)
	if !reflect.DeepEqual(before, after) {
		for k, a := range before.Fates {
			if b := after.Fates[k]; !reflect.DeepEqual(a, b) {
				t.Errorf("%s was %+v and is %+v", k, a, b)
			}
		}
		for k, a := range before.Crews {
			if b := after.Crews[k]; !reflect.DeepEqual(a, b) {
				t.Errorf("the crew of %s was %v and is %v", k, a, b)
			}
		}
		t.Fatalf("the day after the restart is not the day before the stop:\nannounced %v and %v\nasked %v and %v\nwaits %v and %v\nleft %v and %v\nsummary %+v and %+v\nferries %+v and %+v",
			before.Announced, after.Announced, before.Asked, after.Asked, before.Waits, after.Waits, before.Left, after.Left, before.Summary, after.Summary, before.Ferries, after.Ferries)
	}
	if a := s2.fate.Of(first); !a.Cancelled || a.Reason != "cancelled by operations" || !s2.heard(first) {
		t.Errorf("%s in the second world: %+v, heard %v", flightName(first), a, s2.heard(first))
	}
	if a := s2.fate.Of(second); a.Cancelled || a.LateAircraft != 0 {
		t.Errorf("%s in the second world: %+v", flightName(second), a)
	}
	// The loop of the first world saw the wait at the minute of the stop.
	// A loop that asks 50 minutes on finds an event of 20 minutes on 7
	// minutes later: the wait is not seen for the first time now.
	if a := s2.fate.Of(waits); a.DepDelay != was+7 || s2.groundLater(waits, now+20, now+50) != 7 {
		t.Errorf("%s waits %d minutes in the second world, and an event after the wait was seen comes %d minutes later, want 7 and 7", flightName(waits), a.DepDelay-was, s2.groundLater(waits, now+20, now+50))
	}
	if !s2.closedAt(shut) || !s2.closedAt("YYY") || s2.closedAt("WWW") {
		t.Errorf("in the second world %s is closed %v, YYY %v and WWW %v, want the first 2 closed and WWW open", shut, s2.closedAt(shut), s2.closedAt("YYY"), s2.closedAt("WWW"))
	}
	if seat, held := s2.Airline.Seat(cc); !held || !seat.Manual["ops"] {
		t.Errorf("the seat in the second world: %+v", seat)
	}
	// The carrier's own system has forgotten the cancellation, and hears
	// of it again.
	if s2.Tenants[cc].Cancelled(first, s2.BookingDate) {
		t.Error("the carrier's system knows of the cancellation before it is told again")
	}
	s2.retellCancellations(ctx, s2.BookingDate)
	if !s2.Tenants[cc].Cancelled(first, s2.BookingDate) {
		t.Errorf("the carrier's system does not know that %s is cancelled", flightName(first))
	}
	for code := range s2.Flights {
		_, ts := linesByTail(s2, code)
		for _, tail := range ts {
			for _, g := range s2.fate.Replan(s2.Manifest, code, tail, now) {
				t.Errorf("the line of %s worked again in the second world changed %s: %+v", tail, flightName(g), s2.fate.Of(g))
			}
		}
	}
	// The last leg of another line is cancelled: its aircraft ends the day
	// where the leg was to leave.
	// The aircraft has the name of the line that it ends. The desk for the
	// checks can have swapped the line's aircraft with another: the leg is
	// then flown by that one, and that one stays.
	flies := s2.fate.Aircraft(last)
	wasLeft := s2.fate.Left()
	s2.fate.Update(last, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	s2.replan(last)
	left := s2.fate.Left()
	var stays []string
	for line, at := range left {
		if at == last.From && wasLeft[line] != at {
			stays = append(stays, strings.TrimPrefix(line, cc+"/"))
		}
	}
	if len(stays) != 1 || stays[0] != flies {
		t.Fatalf("the cancellation of %s, which %s was to fly, leaves %v at %s, want %s: before %v, after %v", flightName(last), flies, stays, last.From, flies, wasLeft, left)
	}
	// The duty that the record must have: the first duty of a line that
	// flies whole, with the crew that the roster gave it.
	duty := lines[flown.Tail]
	report := duty[0].DepMin - 60
	end := duty[len(duty)-1]
	release := end.ArrMin + s2.fate.Of(end).ArrDelay + 15
	block := 0
	for _, f := range duty {
		a := s2.fate.Of(f)
		block += f.ArrMin + a.ArrDelay - f.DepMin - a.DepDelay
	}
	captain := ""
	for _, tag := range s2.Workforce.CrewOf(cc, flown.Tail, 1) {
		if p := strings.Fields(tag); len(p) >= 2 && p[0] == "CA" {
			captain = p[1]
		}
	}
	if captain == "" {
		t.Fatalf("the first duty of %s has no captain of the line: %v", flown.Tail, s2.Workforce.CrewOf(cc, flown.Tail, 1))
	}
	s2.Stop()

	// The third world, 100 minutes before the minute that was saved.
	s3 := boot(float64(now - 100))
	if !strings.HasPrefix(s3.day.did, "the clock passed midnight while the world was down") {
		t.Fatalf("the third world: %s", s3.day.did)
	}
	if _, n := s3.Workforce.Day(); n != 1 {
		t.Errorf("the workforce of the third world is on day %d, want 1", n)
	}
	want := workforce.DayView{DaysAgo: 1, Kind: "flight duty", Report: clockOf(report), Release: clockOf(release), Block: block}
	mv, ok := s3.Workforce.Member(cc, captain)
	if !ok || len(mv.Days) == 0 || mv.Days[0] != want {
		t.Errorf("the record of %s for the day that was saved: %+v, want %+v", captain, mv.Days[:min(1, len(mv.Days))], want)
	}
	if got := s3.fate.Starts(); !reflect.DeepEqual(got, left) || got[cc+"/"+flies] != last.From {
		t.Errorf("the aircraft begin the new day at %v, and the saved day left them at %v", got, left)
	}
	for _, tl := range s3.fate.Fleet(s3.Manifest, cc, 0) {
		if tl.Tail == flies && tl.At != last.From {
			t.Errorf("%s begins the new day at %s, want %s", flies, tl.At, last.From)
		}
	}
	if len(s3.fate.Ferries(cc)) != 0 || s3.heard(first) || len(keysOfMap(&s3.askedAircraft)) != 0 {
		t.Errorf("the new day has %d ferries, and the cancellation of the day before is heard: %v", len(s3.fate.Ferries(cc)), s3.heard(first))
	}
	if d, _, _ := s3.waitsToday(cc); d != 0 || !s3.closedAt(shut) || !s3.refill {
		t.Errorf("the new day has %d waits, %s closed %v, and the books written again %v; want 0, true and true", d, shut, s3.closedAt(shut), s3.refill)
	}
	s3.Stop()

	// The fourth world, at the minute of the third.
	s4 := boot(float64(now - 100))
	defer s4.Stop()
	if s4.day.did != "the saved day continues" {
		t.Fatalf("the fourth world: %s", s4.day.did)
	}
	if _, n := s4.Workforce.Day(); n != 1 {
		t.Errorf("the workforce of the fourth world is on day %d, want 1", n)
	}
	if got, ok := s4.Workforce.Member(cc, captain); !ok || !reflect.DeepEqual(got.Days, mv.Days) || got.Days[0] != want {
		t.Errorf("the record of %s in the fourth world: %+v", captain, got.Days[:min(1, len(got.Days))])
	}
	// Midnight in the fourth world, after the keeper has written the day
	// once: the new day and the records of day 2 are in the files when
	// the day has turned.
	if err := s4.writeDay(); err != nil {
		t.Fatal(err)
	}
	s4.newDay()
	rec, err := readCrewFile(path + ".crew")
	if err != nil || rec.DayN != 2 {
		t.Fatalf("the file of records after midnight: %v, day %d, want day 2", err, rec.DayN)
	}
	if _, st, err := readDayFile(path + ".day"); err != nil || st.Crew == nil || st.Crew.DayN != 2 || len(st.Announced) != 0 {
		t.Errorf("the day file after midnight: %v, %+v", err, st.Crew)
	}
	// A signal stops the fourth world: its context ends, and nobody has
	// called Stop yet. The day is written at once, with the airport that
	// closed in the moment before.
	s4.closedMu.Lock()
	s4.closed["XXX"] = true
	s4.closedMu.Unlock()
	cancel()
	for wait := time.Now().Add(20 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, st, err := readDayFile(path + ".day"); err == nil && strings.Contains(strings.Join(st.Closed, " "), "XXX") {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("the day was not written when the world's context ended")
		}
	}
}

// The carrier's own system hears again of a cancellation that the world
// announced before it stopped, when the day's loop starts. The system is
// new with the world and knows of no cancellation. The world does not
// announce the cancellation again: it has the flight as announced. So the
// loop tells the carrier's system before its first turn, and the flight
// is closed there.
func TestTheCarriersSystemHearsAgainOfACancellation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	m := smallWorld(t)
	boot := func(at float64) *Sim {
		s, err := Boot(ctx, m, Options{Log: log, AllowPrivatePeers: true, StateFile: path, clockAt: &at})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := boot(0)
	cc := s.Manifest.Carriers[0].Designator
	var f world.Flight
	for _, g := range s.Flights[cc] {
		if !s.fate.Of(g).Cancelled && g.DepMin >= 600 && (f.Tail == "" || g.DepMin < f.DepMin) {
			f = g
		}
	}
	if f.Tail == "" {
		t.Fatal("the carrier has no flight after 1000")
	}
	// 200 minutes before the flight, a seat cancels it.
	now := float64(f.DepMin - 200)
	s.clock.Sync(time.Now(), now, 0)
	if _, err := (seatWorld{s}).Act(ctx, cc, airline.Action{Kind: "cancel", Flight: f.Carrier + f.Number, Board: f.From}); err != nil {
		t.Fatal(err)
	}
	if !s.Tenants[cc].Cancelled(f, s.BookingDate) || !s.heard(f) {
		t.Fatal("the cancellation was not announced in the first world")
	}
	s.Stop()

	s2 := boot(now)
	defer s2.Stop()
	if !s2.heard(f) || s2.Tenants[cc].Cancelled(f, s2.BookingDate) {
		t.Fatalf("at the start of the second world the cancellation is heard %v and the carrier's system has it %v, want true and false", s2.heard(f), s2.Tenants[cc].Cancelled(f, s2.BookingDate))
	}
	go s2.FlyDay(ctx)
	for wait := time.Now().Add(60 * time.Second); !s2.Tenants[cc].Cancelled(f, s2.BookingDate); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the day's loop did not tell the carrier's system that %s is cancelled", flightName(f))
		}
	}
}

// A day that passed while the world was down has ended, whatever minute
// the clock has. The world was saved at 0500 of day 0, with UA4 and UA5
// cancelled, N1 left at Los Angeles, and the pilots' agreement settled at
// 7 in 100 more. It starts 1,500 minutes of its clock later, at 0640: the
// clock is after the minute that was saved, and a midnight has passed.
//
// The saved day is taken as flown. The workforce is on day 1 with the
// settled agreement. The captain of the first duty has that duty in the
// record: UA1, UA2 and UA3, with the report at 0600, the release at
// 1715, 15 minutes after UA3 lands, and 490 minutes in the air. N1 begins
// the new day at Los Angeles.
func TestADayThatPassedWhileTheWorldWasDownHasEnded(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := handLine()
	a := handWorld(m, day, nil)
	for _, f := range m.Flights[3:] {
		a.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	a.fate.Replan(m, "UA", "N1", 5*60)
	if c, ok := a.Workforce.Contract("UA", workforce.Pilots); ok {
		c.Settle(0.07, day)
	}
	captain := ""
	for _, tag := range a.Workforce.CrewOf("UA", "N1", 1) {
		if p := strings.Fields(tag); len(p) >= 2 && p[0] == "CA" {
			captain = p[1]
		}
	}
	st, rec := a.dayNow(true)

	b := handWorld(m, day, nil)
	did := b.applyDay(dayStamp{Pos: 5 * 60}, &st, rec, 6*60+40, 1500)
	if !strings.HasPrefix(did, "the clock passed midnight while the world was down") {
		t.Fatalf("the world that starts a day later: %s", did)
	}
	if _, n := b.Workforce.Day(); n != 1 {
		t.Errorf("the workforce is on day %d, want 1", n)
	}
	if c, _ := b.Workforce.Contract("UA", workforce.Pilots); c == nil || c.Raise < 1.069 || c.Raise > 1.071 {
		t.Errorf("the pilots' agreement: %+v", c)
	}
	want := workforce.DayView{DaysAgo: 1, Kind: "flight duty", Report: "0600", Release: "1715", Block: 490}
	if mv, ok := b.Workforce.Member("UA", captain); !ok || mv.Days[0] != want {
		t.Errorf("the record of %s for the saved day: %+v, want %+v", captain, mv.Days[:min(1, len(mv.Days))], want)
	}
	if got := b.fate.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": "LAX"}) {
		t.Errorf("the aircraft begin the new day at %v, want N1 at LAX", got)
	}
	if len(keysOfMap(&b.announced)) != 0 || !b.refill {
		t.Error("the new day has the announcements of the day before, or its books are not written again")
	}
}

func clockOf(min int) string { return fmt.Sprintf("%02d%02d", (min/60)%24, min%60) }

// handWorld is a world with no sockets around a plan and its rosters.
func handWorld(m *world.Manifest, day time.Time, starts map[string]string) *Sim {
	wf := workforce.New(m, day, nil)
	s := &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{}, Workforce: wf,
		fate:    dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true, Staff: wf, Starts: starts}),
		Flights: map[string][]world.Flight{}, closed: map[string]bool{}, Airline: airline.New(20 * time.Second),
		log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	for _, c := range m.Carriers {
		s.carriers[c.Designator] = c
	}
	for _, f := range m.Flights {
		s.Flights[f.Carrier] = append(s.Flights[f.Carrier], f)
	}
	return s
}

// handLine is the line of 5 legs that the plan's tests use: UA1 ORD-BOS
// 0700, UA2 BOS-ORD 0950, UA3 ORD-LAX 1300, UA4 LAX-ORD 1800 and UA5
// ORD-BOS 2300, all of N1.
func handLine() *world.Manifest {
	leg := func(n, from, to string, dep, arr int) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: 150, Tail: "N1", Equipment: "738"}
	}
	return &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD", Country: "United States"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 7*60, 9*60), leg("0002", "BOS", "ORD", 9*60+50, 12*60), leg("0003", "ORD", "LAX", 13*60, 17*60),
		leg("0004", "LAX", "ORD", 18*60, 22*60), leg("0005", "ORD", "BOS", 23*60, 25*60)}}
}

// A question that a seat has open when the world stops is asked again by
// the world that starts: the day file does not have it as asked. UA4 and
// UA5 are cancelled, and N1 ends the day at Los Angeles, where its line
// does not begin. At 1730 the seat that runs operations is asked whether
// to ferry it. While the question is open, the day as the file keeps it
// has no aircraft that was asked about. When the seat has answered, it
// has N1. The same holds for a leg with no aircraft: UA2 was asked about
// and decided, and UA3 is asked about now.
//
// The seat answered that N1 stays, and the desk said so once. A world
// that starts from that day at the same minute has N1 as asked about and
// as said: its desk, which nobody runs, does not ferry N1 and does not
// say again that it stays.
func TestAQuestionThatIsOpenAtTheStopIsAskedAgain(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := handLine()
	s := handWorld(m, day, nil)
	for _, f := range m.Flights[3:] {
		s.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	s.fate.Replan(m, "UA", "N1", 12*60+30)
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	s.clock.Sync(time.Now(), 17*60+30, 0)
	s.askedAircraft.Store(dayplan.Key(m.Flights[1]), true)
	s.askedAircraft.Store(dayplan.Key(m.Flights[2]), true)
	s.deciding.Store(dayplan.Key(m.Flights[2]), true)
	s.positionForTomorrow(context.Background(), "UA")
	for wait := time.Now().Add(10 * time.Second); len(s.Airline.Inbox("UA")) == 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatal("the seat was not asked about N1")
		}
	}
	st, _ := s.dayNow(false)
	if len(st.AskedTomorrow) != 0 || !reflect.DeepEqual(st.AskedAircraft, []string{dayplan.Key(m.Flights[1])}) {
		t.Errorf("with the questions open the day file has %v and %v as asked, want none and UA2", st.AskedTomorrow, st.AskedAircraft)
	}
	answer(t, s, "UA", token, "leave")
	s.deciding.Delete(dayplan.Key(m.Flights[2]))
	for wait := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		st, _ = s.dayNow(false)
		if len(st.AskedTomorrow) == 1 {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("the answered question is not in the day file as asked")
		}
	}
	if st.AskedTomorrow[0] != "UA/N1" || len(st.AskedAircraft) != 2 {
		t.Errorf("with the questions answered the day file has %v and %v as asked, want UA/N1 and 2 legs", st.AskedTomorrow, st.AskedAircraft)
	}

	s.saidStays.Store("UA/N1", true)
	st, _ = s.dayNow(false)
	b := handWorld(m, day, nil)
	b.clock.Sync(time.Now(), 17*60+30, 0)
	if did := b.applyDay(dayStamp{Pos: 17*60 + 30}, &st, nil, 17*60+30, 0); did != "the saved day continues" {
		t.Fatalf("the world that starts: %s", did)
	}
	if got := keysOfMap(&b.askedTomorrow); !reflect.DeepEqual(got, []string{"UA/N1"}) {
		t.Errorf("the world that starts has %v as asked about for the morning, want UA/N1", got)
	}
	if got := keysOfMap(&b.saidStays); !reflect.DeepEqual(got, []string{"UA/N1"}) {
		t.Errorf("the world that starts has said that %v stay, want UA/N1", got)
	}
	if got := b.fate.Strays(m, "UA"); len(got) != 1 || got[0].Tail != "N1" || got[0].At != "LAX" {
		t.Fatalf("the world that starts has %+v out of place, want N1 at LAX", got)
	}
	b.positionForTomorrow(context.Background(), "UA")
	time.Sleep(200 * time.Millisecond)
	if n := len(b.fate.Ferries("UA")); n != 0 {
		t.Errorf("the desk of the world that starts ferried N1, which the seat had left at Los Angeles: %d ferries", n)
	}
}

// A world that starts on a changed schedule keeps its crews' records and
// its aircraft where they are. The world before had N1 begin its day at
// Los Angeles, had worked 3 days, and had settled with its pilots for 7
// in 100 more. The new schedule has 1 more aircraft. The saved plan does
// not go back on it. The workforce is on day 3 with the settled
// agreement, N1 begins the day at Los Angeles, and UA1, UA2 and UA3 have
// no aircraft, as in the plan's own test of a night away.
func TestADayOnAChangedScheduleKeepsTheCrewsAndTheAircraft(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := handLine()
	a := handWorld(m, day, map[string]string{"UA/N1": "LAX"})
	for n := 0; n < 3; n++ {
		a.Workforce.NextDay()
	}
	a.fate.RebuildFrom(m, nil, map[string]string{"UA/N1": "LAX"}, nil)
	if c, ok := a.Workforce.Contract("UA", workforce.Pilots); ok {
		c.Settle(0.07, day)
	}
	st, rec := a.dayNow(true)
	captain := a.Workforce.Roster("UA").Members[0].ID
	was, _ := a.Workforce.Member("UA", captain)

	bigger := handLine()
	bigger.Flights = append(bigger.Flights, world.Flight{Carrier: "UA", Number: "0021", From: "ORD", To: "BOS", DepMin: 5 * 60, ArrMin: 7 * 60, BlockMin: 120, Seats: 150, Tail: "N2", Equipment: "738"})
	b := handWorld(bigger, day, nil)
	did := b.applyDay(dayStamp{Pos: 300}, &st, rec, 300, 0)
	if !strings.HasPrefix(did, "the schedule has changed") {
		t.Fatalf("the world on the bigger schedule: %s", did)
	}
	if _, n := b.Workforce.Day(); n != 3 {
		t.Errorf("the workforce is on day %d, want 3", n)
	}
	if c, _ := b.Workforce.Contract("UA", workforce.Pilots); c == nil || c.Raise < 1.069 || c.Raise > 1.071 {
		t.Errorf("the pilots' agreement: %+v", c)
	}
	if got, ok := b.Workforce.Member("UA", captain); !ok || !reflect.DeepEqual(got.Days, was.Days) {
		t.Errorf("the record of %s did not go to the new roster", captain)
	}
	if got := b.fate.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": "LAX"}) {
		t.Errorf("the aircraft begin the day at %v, want N1 at LAX", got)
	}
	for i, f := range bigger.Flights[:5] {
		a := b.fate.Of(f)
		if i < 3 && a.Reason != "no aircraft: N1 is at LAX" {
			t.Errorf("UA%d with N1 at Los Angeles: %+v", i+1, a)
		}
		if i >= 3 && a.Cancelled {
			t.Errorf("UA%d flies from where N1 is: %+v", i+1, a)
		}
	}
	if !b.refill {
		t.Error("the books of the day on the new schedule are not written again")
	}
}

// A world that stopped while it wrote a midnight begins the new day. The
// file of records is written before the day file. The world stops between
// the 2: the day file is of day 0 at 2350, with UA4 and UA5 cancelled and
// N1 left at Los Angeles, and the records are of day 1. The saved day is
// in the records already, so it is not filed again: the workforce is on
// day 1, with the record of the first member as the midnight wrote it.
// The plan is of the new day, and N1 begins it at Los Angeles.
func TestAWorldThatStoppedAtMidnightBeginsTheNewDay(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := handLine()
	a := handWorld(m, day, nil)
	for _, f := range m.Flights[3:] {
		a.fate.Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Code, pf.Reason = true, "A", "cancelled by operations" })
	}
	a.fate.Replan(m, "UA", "N1", 12*60+30)
	st, _ := a.dayNow(false)
	a.Workforce.NextDay()
	rec := a.Workforce.Snapshot(true)
	captain := a.Workforce.Roster("UA").Members[0].ID
	was, _ := a.Workforce.Member("UA", captain)

	b := handWorld(m, day, nil)
	did := b.applyDay(dayStamp{Pos: 23*60 + 50}, &st, &rec, 5, 15)
	if !strings.HasPrefix(did, "the world stopped at midnight") {
		t.Fatalf("the world that starts: %s", did)
	}
	if _, n := b.Workforce.Day(); n != 1 {
		t.Errorf("the workforce is on day %d, want 1", n)
	}
	if got, ok := b.Workforce.Member("UA", captain); !ok || !reflect.DeepEqual(got.Days, was.Days) {
		t.Errorf("the record of %s is not the one that the midnight wrote", captain)
	}
	if got := b.fate.Starts(); !reflect.DeepEqual(got, map[string]string{"UA/N1": "LAX"}) {
		t.Errorf("the aircraft begin the day at %v, want N1 at LAX", got)
	}
	if a := b.fate.Of(m.Flights[3]); a.Cancelled {
		t.Errorf("UA4 on the new day: %+v", a)
	}
}
