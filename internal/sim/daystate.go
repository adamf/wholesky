package sim

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"encoding/gob"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
)

// A world that is stopped and started again continues its day.
//
// The state file keeps the people and the money. It does not keep the day
// that the world is flying: the plan with each flight's fate, where each
// aircraft is, the crews by name, and what the world has announced and
// asked. Until 23 December 2026 a world that started again built the day
// from the schedule: every cancellation, swap and ferry of the day was
// gone, each aircraft was where the schedule has it, and the crews' hours
// of the days before were lost.
//
// The day is in 2 files beside the state file. The file with ".day" has
// the plan, the ops day of the rosters and what the world has told
// others. It is written each 2 seconds at the least, for at most 1 part
// in 20 of the time, and when the world stops. The file with ".crew" has
// each crew member's record of the last 28 days, 200 bytes for each
// member. A record changes only at midnight, and the file is written
// then.
//
// What continues: see docs/noc.md, "A world that stops and starts again".
// In short, the world's clock is the machine's time of day, so the world
// is later in its day when it starts again. The day's loop starts at the
// minute that the clock has, as it does for any world that starts in the
// middle of a day. A flight whose time passed while the world was down is
// taken as flown at its time. When the clock has passed midnight, the day
// that was saved has ended: the crews' records take it, and a new day is
// built with each aircraft where the saved day left it.

// dayState is the day as the day file keeps it.
type dayState struct {
	Plan dayplan.PlanState
	// Crew is the ops day of the rosters, without the records.
	Crew *workforce.State
	// What the world has told others and asked, by the plan's key of a
	// flight or by carrier and tail: the cancellations announced, the legs
	// with no aircraft that a seat was asked about, the aircraft that a
	// desk decided about for the morning, and the ones that it said stay.
	Announced, AskedAircraft, AskedTomorrow, SaidStays []string
	// AskedCheck is the aircraft whose check a seat was asked about, and
	// SaidCheck the ones that a desk said it could not route.
	AskedCheck, SaidCheck []string
	// Waits is the departures that wait for connecting passengers.
	Waits []waitState
	// Closed is the airports that are closed.
	Closed []string
	// Was is the plan of the day before the UTC day, which a world by the
	// local clock has while a carrier is still in that day, and Back is
	// the carriers that are in it.
	Was  *dayplan.PlanState
	Back []string
}

// waitState is 1 departure that waits for connecting passengers.
type waitState struct {
	Key, Carrier   string
	Minutes, Saved int
	// From is the last minute that the day's loop had flown when it first
	// saw the wait, and Seen says the loop had seen it.
	From int64
	Seen bool
}

// dayStamp is when a day file was written.
type dayStamp struct {
	SavedAt time.Time
	// Pos is the minute of the day that the world's clock had.
	Pos float64
	// EconDay is the calendar day of the economy, when the world has one.
	EconDay int64
	HasEcon bool
}

// crewStamp is the head of the file of the crews' records.
type crewStamp struct {
	SavedAt time.Time
	// DayN is the day number of the workforce that the records are of.
	DayN    int
	Rosters []crewRoster
}

// crewRoster is 1 roster's records in the file: the bytes follow the head
// in the order of Rosters.
type crewRoster struct {
	Carrier string
	Pools   []workforce.PoolState
	Bytes   int
}

// The 2 files begin with these 8 bytes, and then 1 byte that says whether
// the rest is compressed.
const (
	dayMagic  = "WSKDAY1\n"
	crewMagic = "WSKCRW1\n"
)

// compressDay says the day file and the file of records are compressed
// with DEFLATE at its fastest level. On the whole sky of 23 December
// 2026, 103,688 flights and 913,411 crew members, the day file was 6.3
// MB where it was 16.8 MB as it is, for 0.08 s more to write. The file
// of records was 73.4 MB where it was 183.0 MB, for 0.74 s more, once a
// day. With the cabins the files are 7.5 MB of 19.6 MB and 60.1 MB of
// 149.5 MB. The figures are in TestTheSizeOfTheDaysFilesOnAWorld.
const compressDay = true

// dayEvery is the least time between 2 writes of the day, and dayShare
// bounds the cost: the keeper waits 20 times as long as its last write
// took. A write of the whole sky takes 0.3 s with the reading of the day,
// so the day file of that world is at most 6 seconds old. The keeper
// does not ask whether the day has changed: on a world that flies, a
// flight leaves in each of its turns, and the day has changed.
const (
	dayEvery = 2 * time.Second
	dayShare = 20
)

// dayKeeper writes the day to its files.
type dayKeeper struct {
	path string
	// mu serialises the writes and guards what follows.
	mu sync.Mutex
	// took is how long the last write took, with the reading of the day.
	took time.Duration
	// crewDay and crewRosters say which records the file of records has.
	crewDay, crewRosters int
	crewSaved            bool
	// stopped says the day was written for the last time: nothing is
	// written after that.
	stopped bool
	// retell is the cancellations that the world had announced before it
	// stopped, for the carriers' own systems to hear again.
	retell []string
	// did says what the start did with the files, for the log.
	did string
}

func (k *dayKeeper) dayPath() string  { return k.path + ".day" }
func (k *dayKeeper) crewPath() string { return k.path + ".crew" }

// keysOfMap is the keys of a sync.Map of flags, in order.
func keysOfMap(m *sync.Map) []string {
	var out []string
	m.Range(func(k, _ any) bool {
		if s, ok := k.(string); ok {
			out = append(out, s)
		}
		return true
	})
	sort.Strings(out)
	return out
}

// tomorrowKey is the mark of a question about an aircraft for the morning
// that a seat still has open.
func tomorrowKey(k string) string { return "tomorrow " + k }

// dayNow is the day as it stands, and the crews' records when records
// says so. The day does not turn while it is read, and the plan is held
// still while the roster is read: the 2 are of the same moment.
func (s *Sim) dayNow(records bool) (dayState, *workforce.State) {
	s.turn.RLock()
	defer s.turn.RUnlock()
	var st dayState
	var full *workforce.State
	st.Plan = s.utcPlan().Snapshot(s.Manifest, func() {
		if s.Workforce != nil {
			crew := s.Workforce.Snapshot(records)
			full = &crew
		}
	})
	if s.localClock() {
		s.od.mu.RLock()
		was := s.od.was
		for code := range s.od.back {
			st.Back = append(st.Back, code)
		}
		s.od.mu.RUnlock()
		sort.Strings(st.Back)
		if was != nil {
			before := was.Snapshot(s.Manifest)
			st.Was = &before
		}
	}
	if full != nil {
		// The day file has the ops day, and the records go to their own.
		day := *full
		day.Rosters = append([]workforce.RosterState(nil), full.Rosters...)
		for i := range day.Rosters {
			day.Rosters[i].Records = nil
		}
		st.Crew = &day
	}
	st.Announced = keysOfMap(&s.announced)
	// A question that a seat still has open is asked again by the world
	// that starts: it is not kept as asked.
	for _, k := range keysOfMap(&s.askedAircraft) {
		if _, open := s.deciding.Load(k); !open {
			st.AskedAircraft = append(st.AskedAircraft, k)
		}
	}
	for _, k := range keysOfMap(&s.askedTomorrow) {
		if _, open := s.deciding.Load(tomorrowKey(k)); !open {
			st.AskedTomorrow = append(st.AskedTomorrow, k)
		}
	}
	st.SaidStays = keysOfMap(&s.saidStays)
	for _, k := range keysOfMap(&s.askedCheck) {
		if _, open := s.deciding.Load(checkKey(k)); !open {
			st.AskedCheck = append(st.AskedCheck, k)
		}
	}
	st.SaidCheck = keysOfMap(&s.saidCheck)
	s.waits.Range(func(k, v any) bool {
		fw := v.(*flightWait)
		ws := waitState{Key: k.(string), Carrier: fw.carrier, Minutes: fw.minutes, Saved: fw.saved}
		if from := fw.from.Load(); from != unseen {
			ws.From, ws.Seen = from, true
		}
		st.Waits = append(st.Waits, ws)
		return true
	})
	sort.Slice(st.Waits, func(i, j int) bool { return st.Waits[i].Key < st.Waits[j].Key })
	s.closedMu.Lock()
	for iata, shut := range s.closed {
		if shut {
			st.Closed = append(st.Closed, iata)
		}
	}
	s.closedMu.Unlock()
	sort.Strings(st.Closed)
	return st, full
}

// writeAtomic writes a file whole: to a file beside it, which then takes
// its name.
func writeAtomic(path string, fill func(w io.Writer) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	w := bufio.NewWriterSize(f, 1<<20)
	err = fill(w)
	if err == nil {
		err = w.Flush()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(tmp) //nolint:errcheck
		return err
	}
	return os.Rename(tmp, path)
}

// packed writes through DEFLATE when compress says so.
func packed(w io.Writer, compress bool, fill func(w io.Writer) error) error {
	if !compress {
		return fill(w)
	}
	z, err := flate.NewWriter(w, flate.BestSpeed)
	if err != nil {
		return err
	}
	if err := fill(z); err != nil {
		return err
	}
	return z.Close()
}

func flag(compress bool) byte {
	if compress {
		return 1
	}
	return 0
}

// section writes a part of a file with its length before it.
func section(w io.Writer, b []byte) error {
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(b)))
	if _, err := w.Write(n[:]); err != nil {
		return err
	}
	_, err := w.Write(b)
	return err
}

func readSection(r io.Reader, limit uint64) ([]byte, error) {
	var n [8]byte
	if _, err := io.ReadFull(r, n[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint64(n[:])
	if size > limit {
		return nil, fmt.Errorf("a part of %d bytes is not a part of this file", size)
	}
	b := make([]byte, size)
	_, err := io.ReadFull(r, b)
	return b, err
}

// encodeDay is the day as the bytes of its file's body, before they are
// compressed.
func encodeDay(st *dayState) ([]byte, error) {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(st); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// writeDayFile writes the day file: the stamp, then the body.
func writeDayFile(path string, stamp dayStamp, body []byte, compress bool) error {
	return writeAtomic(path, func(w io.Writer) error {
		if _, err := w.Write(append([]byte(dayMagic), flag(compress))); err != nil {
			return err
		}
		var head bytes.Buffer
		if err := gob.NewEncoder(&head).Encode(stamp); err != nil {
			return err
		}
		if err := section(w, head.Bytes()); err != nil {
			return err
		}
		return packed(w, compress, func(w io.Writer) error {
			_, err := w.Write(body)
			return err
		})
	})
}

// opened reads the first bytes of a file of the day and gives the rest.
func opened(path, magic string) (*os.File, *bufio.Reader, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, false, err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	head := make([]byte, len(magic)+1)
	if _, err := io.ReadFull(r, head); err != nil || string(head[:len(magic)]) != magic {
		f.Close()
		return nil, nil, false, fmt.Errorf("%s is not a file of the day", path)
	}
	return f, r, head[len(magic)] == 1, nil
}

// readDayFile reads a day file.
func readDayFile(path string) (dayStamp, *dayState, error) {
	var stamp dayStamp
	f, r, compressed, err := opened(path, dayMagic)
	if err != nil {
		return stamp, nil, err
	}
	defer f.Close()
	head, err := readSection(r, 1<<20)
	if err != nil {
		return stamp, nil, err
	}
	if err := gob.NewDecoder(bytes.NewReader(head)).Decode(&stamp); err != nil {
		return stamp, nil, err
	}
	var body io.Reader = r
	if compressed {
		z := flate.NewReader(r)
		defer z.Close()
		body = z
	}
	st := &dayState{}
	if err := gob.NewDecoder(body).Decode(st); err != nil {
		return stamp, nil, err
	}
	return stamp, st, nil
}

// writeCrewFile writes the file of the crews' records: the head, then
// each roster's records. The records are not copied again to write them.
func writeCrewFile(path string, at time.Time, crew *workforce.State, compress bool) error {
	stamp := crewStamp{SavedAt: at, DayN: crew.DayN}
	for _, r := range crew.Rosters {
		stamp.Rosters = append(stamp.Rosters, crewRoster{Carrier: r.Carrier, Pools: r.Pools, Bytes: len(r.Records)})
	}
	return writeAtomic(path, func(w io.Writer) error {
		if _, err := w.Write(append([]byte(crewMagic), flag(compress))); err != nil {
			return err
		}
		var head bytes.Buffer
		if err := gob.NewEncoder(&head).Encode(stamp); err != nil {
			return err
		}
		if err := section(w, head.Bytes()); err != nil {
			return err
		}
		return packed(w, compress, func(w io.Writer) error {
			for _, r := range crew.Rosters {
				if _, err := w.Write(r.Records); err != nil {
					return err
				}
			}
			return nil
		})
	})
}

// readCrewFile reads the file of the crews' records: the day number, and
// each roster's pools and records by carrier.
func readCrewFile(path string) (*workforce.State, error) {
	f, r, compressed, err := opened(path, crewMagic)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	head, err := readSection(r, 64<<20)
	if err != nil {
		return nil, err
	}
	var stamp crewStamp
	if err := gob.NewDecoder(bytes.NewReader(head)).Decode(&stamp); err != nil {
		return nil, err
	}
	var body io.Reader = r
	if compressed {
		z := flate.NewReader(r)
		defer z.Close()
		body = z
	}
	out := &workforce.State{DayN: stamp.DayN}
	for _, cr := range stamp.Rosters {
		members := 0
		for _, p := range cr.Pools {
			members += p.N
		}
		if cr.Bytes != members*workforce.RecordBytes {
			return nil, fmt.Errorf("the records of %s are %d bytes for %d members", cr.Carrier, cr.Bytes, members)
		}
		rec := make([]byte, cr.Bytes)
		if _, err := io.ReadFull(body, rec); err != nil {
			return nil, fmt.Errorf("the records of %s: %w", cr.Carrier, err)
		}
		out.Rosters = append(out.Rosters, workforce.RosterState{Carrier: cr.Carrier, Pools: cr.Pools, Records: rec})
	}
	return out, nil
}

// writeDay reads the day and writes it. The records are written with it
// when the file of records does not have this day's: at the first write
// after a start, and at midnight. The plan's lock is not held while a
// file is written.
func (s *Sim) writeDay() error {
	k := s.day
	if k == nil || !s.planned() {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.stopped {
		return nil
	}
	started := time.Now()
	defer func() { k.took = time.Since(started) }()
	records := false
	if s.Workforce != nil {
		_, dayN := s.Workforce.Day()
		records = !k.crewSaved || k.crewDay != dayN || k.crewRosters != len(s.Workforce.Carriers())
	}
	now := time.Now()
	stamp := dayStamp{SavedAt: now, Pos: s.utcPos(now)}
	if s.econ != nil {
		stamp.EconDay, stamp.HasEcon = s.utcDay(), true
	}
	st, crew := s.dayNow(records)
	body, err := encodeDay(&st)
	if err != nil {
		return err
	}
	if records && crew != nil {
		// The records first: a day file never names a day whose records
		// are not yet in their file.
		if err := writeCrewFile(k.crewPath(), now, crew, compressDay); err != nil {
			return err
		}
		k.crewSaved, k.crewDay, k.crewRosters = true, crew.DayN, len(crew.Rosters)
	}
	return writeDayFile(k.dayPath(), stamp, body, compressDay)
}

// keepDay writes the day as it changes, until the world stops. A world
// that a signal stops is written at once when its context ends.
func (s *Sim) keepDay(ctx context.Context) {
	k := s.day
	for {
		k.mu.Lock()
		wait := max(dayEvery, dayShare*k.took)
		k.mu.Unlock()
		select {
		case <-ctx.Done():
			s.stopDay()
			return
		case <-time.After(wait):
		}
		if ctx.Err() != nil {
			s.stopDay()
			return
		}
		if err := s.writeDay(); err != nil {
			s.log.Warn("the day was not saved", "path", k.dayPath(), "err", err)
		}
	}
}

// stopDay writes the day for the last time: when the world's owner stops
// it, or when its context ends, whichever is first. Nothing is written
// after it. A question that a seat has open takes its default when the
// context ends, and what that default does comes after this write or
// with it: the day file of a world that a signal stopped can have it.
func (s *Sim) stopDay() {
	k := s.day
	if k == nil {
		return
	}
	if err := s.writeDay(); err != nil {
		s.log.Warn("the day was not saved at the stop", "path", k.dayPath(), "err", err)
	}
	k.mu.Lock()
	k.stopped = true
	k.mu.Unlock()
}

// dayTurned writes the new day and the crews' records at midnight. The
// clock is held while the day turns, so the write costs the day nothing.
func (s *Sim) dayTurned() {
	if s.day == nil {
		return
	}
	if err := s.writeDay(); err != nil {
		s.log.Warn("the new day was not saved", "path", s.day.dayPath(), "err", err)
	}
}

// leftOf is where a saved plan leaves each aircraft that it leaves out of
// place, by line.
func leftOf(st dayplan.PlanState) map[string]string {
	out := make(map[string]string, len(st.Left))
	for lk, l := range st.Left {
		out[lk] = l.At
	}
	return out
}

// withRecords is the ops day of the rosters with each roster's records
// from the file of records, where that file has the roster. The place of
// each member goes with the member's record: the file of records is
// written at a midnight, and it has where that midnight left each member.
func withRecords(day workforce.State, rec *workforce.State) workforce.State {
	out := day
	out.Rosters = append([]workforce.RosterState(nil), day.Rosters...)
	if rec == nil {
		return out
	}
	by := map[string]*workforce.RosterState{}
	for i := range rec.Rosters {
		by[rec.Rosters[i].Carrier] = &rec.Rosters[i]
	}
	for i := range out.Rosters {
		r := by[out.Rosters[i].Carrier]
		if r == nil {
			out.Rosters[i].Records = nil
			continue
		}
		out.Rosters[i].Records = r.Records
		if len(r.Place) > 0 {
			out.Rosters[i].Airports, out.Rosters[i].Place, out.Rosters[i].Out, out.Rosters[i].Placed = r.Airports, r.Place, r.Out, r.Placed
		}
	}
	return out
}

// restoreDay reads the files of the day when the world starts, puts the
// day back, and starts the keeper. It runs after the state file is read.
func (s *Sim) restoreDay(ctx context.Context) {
	// The state file has the world's day number. The plan was built before
	// it was read, and has the calendar date of that day from here.
	s.syncCalendar()
	if s.state == nil || s.state.path == "" || !s.planned() {
		return
	}
	// A world puts its day back once, at its start. The state can be
	// read again while the world runs, and the day then stays as it is:
	// a second keeper would write the same files, and the first reads
	// s.day with no lock.
	if s.day != nil {
		return
	}
	k := &dayKeeper{path: s.state.path}
	s.day = k
	defer func() { go s.keepDay(ctx) }()
	stamp, st, err := readDayFile(k.dayPath())
	if err != nil {
		if !os.IsNotExist(err) {
			s.log.Warn("the day file was not read; the day is built from the schedule", "path", k.dayPath(), "err", err)
		}
		return
	}
	rec, err := readCrewFile(k.crewPath())
	if err != nil {
		rec = nil
		if !os.IsNotExist(err) {
			s.log.Warn("the file of the crews' records was not read", "path", k.crewPath(), "err", err)
		}
	}
	now := time.Now()
	k.did = s.applyDay(stamp, st, rec, s.utcPos(now), now.Sub(stamp.SavedAt).Minutes()*float64(s.clock.Warp()))
	s.log.Info("the day after the restart: "+k.did, "path", k.dayPath(), "saved_at", stamp.SavedAt, "saved_minute", int(stamp.Pos), "minute", int(s.utcPos(now)))
}

// dateName is a date of the calendar in words, and "no date" for a day
// with no calendar.
func dateName(day time.Time) string {
	if day.IsZero() {
		return "no date"
	}
	return day.Format("Monday 2 January 2006")
}

// applyDay puts a saved day on the world. pos is the minute of the day
// that the clock has now, and passed is the minutes of the world's time
// since the day was saved. It says what it did.
//
// The saved day continues when the clock has not passed midnight since
// it was saved: the clock is at or after the minute saved, and less than
// a day has passed. A clock that is before the minute saved has passed
// midnight, or was set back: the world takes it that the saved day has
// ended.
func (s *Sim) applyDay(stamp dayStamp, st *dayState, rec *workforce.State, pos, passed float64) string {
	if s.localClock() {
		return s.applyLocalDay(stamp, st, rec, pos, passed)
	}
	m := s.Manifest
	same := pos >= stamp.Pos && passed < dayMinutes
	if stamp.HasEcon && s.econ != nil && stamp.EconDay < s.utcDay() {
		// The state file is of a later day of the calendar.
		same = false
	}
	wf := s.Workforce
	// filed says the file of records is of the day after the saved day:
	// the world stopped while a midnight was written, and the saved day
	// is in the records already.
	filed := wf != nil && st.Crew != nil && rec != nil && rec.DayN == st.Crew.DayN+1
	if wf != nil && st.Crew != nil && rec != nil && rec.DayN != st.Crew.DayN && !filed {
		s.log.Warn("the crews' records are of another day than the day file; they are not used", "records_day", rec.DayN, "day", st.Crew.DayN)
		rec = nil
	}
	fits := s.utcPlan().Fits(m, st.Plan)
	otherDate := false
	if want := s.planDate(); fits == nil && same && !st.Plan.Calendar.Equal(want) {
		otherDate = true
		// The fates of the saved day are of its day of the week: which
		// flights fly, and the lines of the aircraft. A saved day of
		// another date does not continue, and a day that was saved with
		// no calendar does not continue in a world that has one, nor the
		// reverse. The day is built from the schedule.
		fits = fmt.Errorf("the saved day is of %s in the calendar, and the world's day is of %s", dateName(st.Plan.Calendar), dateName(want))
	}
	if fits == nil && wf != nil && st.Crew != nil {
		fits = wf.Fits(*st.Crew)
	}
	s.closedMu.Lock()
	for _, iata := range st.Closed {
		s.closed[iata] = true
	}
	s.closedMu.Unlock()
	switch {
	case fits != nil || filed:
		// Another schedule, or a midnight half written: the plan is built
		// from the schedule. The crews keep their records, and each
		// aircraft begins where the saved day has it.
		starts, checks := st.Plan.Starts, st.Plan.Checks
		if !same || filed {
			starts, checks = leftOf(st.Plan), s.utcPlan().ChecksAfter(m, st.Plan)
		}
		if wf != nil && st.Crew != nil {
			crew := withRecords(*st.Crew, rec)
			if filed {
				crew.DayN = rec.DayN
			}
			wf.Carry(crew)
			if !same && !filed {
				wf.NextDay()
			}
		}
		s.utcPlan().RebuildFrom(m, s.drawOf(), starts, checks)
		s.newDayAfterRestart()
		if otherDate {
			return fmt.Sprintf("%v: the day is built from the schedule, with the crews' records and each aircraft where the saved day has it", fits)
		}
		if fits != nil {
			return fmt.Sprintf("the schedule has changed (%v): the day is built from it, with the crews' records and each aircraft where the saved day has it", fits)
		}
		return "the world stopped at midnight: the new day is built, with the crews' records and each aircraft where the day before left it"
	case !same:
		// The saved day ended while the world was down. The crews' records
		// take it as the plan had it, and the new day begins where it left
		// each aircraft, as at midnight.
		if wf != nil && st.Crew != nil {
			if err := wf.Restore(withRecords(*st.Crew, rec)); err != nil {
				return "the rosters did not take the saved day: " + err.Error()
			}
		}
		if err := s.utcPlan().Restore(m, st.Plan); err != nil {
			return "the plan did not take the saved day: " + err.Error()
		}
		if wf != nil {
			wf.NextDay()
		}
		// The new day has the date of the world's day number. A plan
		// that counted the days by itself here was 1 day ahead of the
		// world from then on, when the midnight was not in the books.
		s.planNewDay()
		s.newDayAfterRestart()
		return "the clock passed midnight while the world was down: the saved day is taken as flown, and the new day begins where it left each aircraft"
	}
	if wf != nil && st.Crew != nil {
		if err := wf.Restore(withRecords(*st.Crew, rec)); err != nil {
			return "the rosters did not take the saved day: " + err.Error()
		}
	}
	if err := s.utcPlan().Restore(m, st.Plan); err != nil {
		return "the plan did not take the saved day: " + err.Error()
	}
	s.dayContinues = true
	for _, key := range st.Announced {
		s.announced.Store(key, true)
	}
	for _, key := range st.AskedAircraft {
		s.askedAircraft.Store(key, true)
	}
	for _, key := range st.AskedTomorrow {
		s.askedTomorrow.Store(key, true)
	}
	for _, key := range st.SaidStays {
		s.saidStays.Store(key, true)
	}
	for _, key := range st.AskedCheck {
		s.askedCheck.Store(key, true)
	}
	for _, key := range st.SaidCheck {
		s.saidCheck.Store(key, true)
	}
	for _, ws := range st.Waits {
		fw := &flightWait{carrier: ws.Carrier, minutes: ws.Minutes, saved: ws.Saved}
		fw.from.Store(unseen)
		if ws.Seen {
			fw.from.Store(ws.From)
		}
		s.waits.Store(ws.Key, fw)
	}
	if s.day != nil {
		s.day.retell = st.Announced
	}
	// A closure cancels its flights one at a time. The ones that it had
	// not reached when the world stopped are cancelled now.
	for _, iata := range st.Closed {
		go s.cancelFlightsTouching(iata)
	}
	return "the saved day continues"
}

// applyLocalDay is applyDay for a world by the local clock. Such a world
// has 2 plans while a carrier is in the operating day before the UTC day:
// the plan of the UTC day, and the plan of the day before. The world that
// starts has built both from the schedule, and each carrier is in its day
// by the clock.
//
// A world that starts in the UTC day in which it stopped continues: each
// plan takes its saved state, and each roster comes back in its carrier's
// day. A carrier that was in the day before at the stop, and whose day
// start has passed since, begins its new day as it does in a world that
// runs: its aircraft are where the plan of the day before has them, its
// roster turns its day, and its book is written again when the loop
// starts (rolledDown).
//
// A world that starts after the next 00:00 UTC does not continue the
// saved day: the days of its carriers are built from the schedule
// (docs/known-defects.md).
func (s *Sim) applyLocalDay(stamp dayStamp, st *dayState, rec *workforce.State, pos, passed float64) string {
	m, wf := s.Manifest, s.Workforce
	s.closedMu.Lock()
	for _, iata := range st.Closed {
		s.closed[iata] = true
	}
	s.closedMu.Unlock()
	same := pos >= stamp.Pos && passed < dayMinutes && !(stamp.HasEcon && s.econ != nil && stamp.EconDay < s.utcDay())
	fits := s.utcPlan().Fits(m, st.Plan)
	if want := s.planDate(); fits == nil && !st.Plan.Calendar.Equal(want) {
		fits = fmt.Errorf("the saved day is of %s in the calendar, and the world's day is of %s", dateName(st.Plan.Calendar), dateName(want))
	}
	if fits == nil && wf != nil && st.Crew != nil {
		fits = wf.Fits(*st.Crew)
	}
	if rec != nil && st.Crew != nil && rec.DayN != st.Crew.DayN {
		rec = nil
	}
	// nights is how many times the clock passed 00:00 UTC while the world
	// was down.
	nights := int((stamp.Pos + passed) / dayMinutes)
	if nights == 0 && !same {
		nights = 1
	}
	switch {
	case fits != nil:
		s.newDayAfterRestart()
		return fmt.Sprintf("the saved day does not fit (%v): the days of the carriers are built from the schedule", fits)
	case !same && nights == 1 && stamp.HasEcon && s.econ != nil && stamp.EconDay == s.utcDay():
		return s.applyDayBefore(stamp, st, rec)
	case !same:
		s.newDayAfterRestart()
		return "the clock passed 00:00 UTC 2 times or more while the world was down: the days of the carriers are built from the schedule"
	}
	s.od.mu.RLock()
	was := s.od.was
	back := map[string]bool{}
	for code := range s.od.back {
		back[code] = true
	}
	s.od.mu.RUnlock()
	// rolled is the carriers whose day began while the world was down.
	rolled := map[string]bool{}
	for _, code := range st.Back {
		if !back[code] {
			rolled[code] = true
		}
	}
	if wf != nil && st.Crew != nil {
		if err := wf.Restore(withRecords(*st.Crew, rec)); err != nil {
			return "the rosters did not take the saved day: " + err.Error()
		}
	}
	if err := s.utcPlan().Restore(m, st.Plan); err != nil {
		return "the plan did not take the saved day: " + err.Error()
	}
	if st.Was != nil {
		if was == nil {
			// No carrier is in the day before now. The plan of that day is
			// built to take its saved state: a carrier whose day began
			// while the world was down starts from it.
			was = s.planBefore(m, s.utcDate(), s.od.opts)
		}
		if err := was.Restore(m, *st.Was); err != nil {
			return "the plan of the day before did not take the saved day: " + err.Error()
		}
	}
	codes := make([]string, 0, len(rolled))
	for code := range rolled {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		if was != nil {
			s.utcPlan().StartCarrier(m, was, code)
		}
		if wf != nil {
			wf.NextDayOf(code)
		}
	}
	s.od.mu.Lock()
	s.od.rolledDown = rolled
	// The world continues a day that it flew: no carrier begins a day of
	// the schedule.
	s.od.fresh = nil
	s.od.mu.Unlock()
	s.dayContinues = true
	// What the world told and asked about a flight is of the flight's
	// day: a carrier whose day began since has none of it.
	keep := func(keys []string, to *sync.Map) {
		for _, key := range keys {
			if !keyOf(rolled, key) {
				to.Store(key, true)
			}
		}
	}
	keep(st.Announced, &s.announced)
	keep(st.AskedAircraft, &s.askedAircraft)
	keep(st.AskedTomorrow, &s.askedTomorrow)
	keep(st.SaidStays, &s.saidStays)
	keep(st.AskedCheck, &s.askedCheck)
	keep(st.SaidCheck, &s.saidCheck)
	for _, ws := range st.Waits {
		if rolled[ws.Carrier] {
			continue
		}
		fw := &flightWait{carrier: ws.Carrier, minutes: ws.Minutes, saved: ws.Saved}
		fw.from.Store(unseen)
		if ws.Seen {
			fw.from.Store(ws.From)
		}
		s.waits.Store(ws.Key, fw)
	}
	if s.day != nil {
		for _, key := range st.Announced {
			if !keyOf(rolled, key) {
				s.day.retell = append(s.day.retell, key)
			}
		}
	}
	for _, iata := range st.Closed {
		go s.cancelFlightsTouching(iata)
	}
	if len(codes) > 0 {
		return "the saved day continues, and the day of " + strings.Join(codes, " ") + " began while the world was down"
	}
	return "the saved day continues"
}

// applyDayBefore is applyLocalDay for a world that starts in the UTC day
// after the day in which it stopped. The saved plan of the UTC day is now
// the plan of the day before, and the plan of the new UTC day is made
// from it, as at 00:00 UTC in a world that runs. A carrier that was in
// the day before at the stop began its next day while the world was down:
// in the plan of the saved UTC day it begins where the saved plan of the
// day before has its aircraft. Each roster turns to the day of its
// carrier. The day number of the world moves on by 1. No scorecard of the
// days that ended while the world was down is closed, and each book is
// written again when the loop starts.
func (s *Sim) applyDayBefore(stamp dayStamp, st *dayState, rec *workforce.State) string {
	m, wf := s.Manifest, s.Workforce
	if wf != nil && st.Crew != nil {
		if err := wf.Restore(withRecords(*st.Crew, rec)); err != nil {
			return "the rosters did not take the saved day: " + err.Error()
		}
	}
	behind := map[string]bool{}
	for _, code := range st.Back {
		behind[code] = true
	}
	// The saved plan of the UTC day, as the plan of the day before.
	was := s.planBefore(m, s.utcDate(), s.od.opts)
	if err := was.Restore(m, st.Plan); err != nil {
		return "the plan did not take the saved day: " + err.Error()
	}
	if st.Was != nil {
		before := s.planBefore(m, s.utcDate(), s.od.opts)
		if err := before.Restore(m, *st.Was); err != nil {
			return "the plan of the day before did not take the saved day: " + err.Error()
		}
		for _, code := range st.Back {
			was.StartCarrier(m, before, code)
		}
	}
	s.setUTCDay(stamp.EconDay + 1)
	s.setUTCPlan(was.Next(m, s.drawOf(), s.planDate(), s.staffOf(s.utcDay())))
	s.daysFromClock(was)
	if wf != nil {
		wf.TurnDay()
		for code := range s.carriers {
			// A roster is 1 day behind the world when its carrier is in
			// the day before. It turns to the day of its carrier now.
			turns := 1
			if behind[code] {
				turns++
			}
			if s.isBack(code) {
				turns--
			}
			for ; turns > 0; turns-- {
				wf.NextDayOf(code)
			}
		}
	}
	s.od.mu.Lock()
	s.od.fresh, s.od.rolledDown = nil, nil
	s.od.mu.Unlock()
	// What the world told and asked about a flight stays for a carrier
	// that is in the operating day in which the world stopped: it was in
	// the UTC day then, and it is in the day before now.
	same := map[string]bool{}
	for code := range s.carriers {
		if !behind[code] && s.isBack(code) {
			same[code] = true
		}
	}
	keep := func(keys []string, to *sync.Map) {
		for _, key := range keys {
			if keyOf(same, key) {
				to.Store(key, true)
			}
		}
	}
	keep(st.Announced, &s.announced)
	keep(st.AskedAircraft, &s.askedAircraft)
	keep(st.AskedTomorrow, &s.askedTomorrow)
	keep(st.SaidStays, &s.saidStays)
	keep(st.AskedCheck, &s.askedCheck)
	keep(st.SaidCheck, &s.saidCheck)
	s.newDayAfterRestart()
	return "the clock passed 00:00 UTC while the world was down: the saved day is the day before, and each carrier is in its day"
}

// newDayAfterRestart is what a world owes a day that it begins when it
// starts: the books are written for the new day, as at midnight, and an
// airport that is still closed cancels the new day's flights.
func (s *Sim) newDayAfterRestart() {
	s.refill = true
	s.stillClosed(max(s.utcMinute(), 0))
}

// stillClosed is what a new day owes each airport that a person closed
// and did not open. The plan of the new day has the airport take no
// landing from a minute of the day, with no end, so that it is the
// alternate of no flight (dayplan.Plan.Close). And the airport cancels
// the new day's flights as it cancelled yesterday's: the new plan has
// them flying, and the day's loop passes over a flight at a closed
// airport. Left alone they were neither flown nor cancelled.
func (s *Sim) stillClosed(now int) {
	s.closedMu.Lock()
	var shut []string
	for iata := range s.closed {
		shut = append(shut, iata)
	}
	s.closedMu.Unlock()
	sort.Strings(shut)
	for _, iata := range shut {
		s.utcPlan().Close(s.Manifest, iata, now)
		go s.cancelFlightsTouching(iata)
	}
}

// retellCancellations tells each carrier's own system again of the
// cancellations that the world had announced before it stopped. The
// carrier's system starts with the world and has forgotten them: it would
// sell the flight, and the passengers in its book would stay on it. The
// airport hears it as it did the first time: the flight is closed for
// sale, and the passengers still on it are queued to be moved.
// Distribution, the airport's flight plan and the slots heard it before
// the stop, and nothing is sent to them again.
func (s *Sim) retellCancellations(ctx context.Context, day time.Time) {
	k := s.day
	if k == nil || len(k.retell) == 0 {
		return
	}
	keys := setOfKeys(k.retell)
	k.retell = nil
	told := 0
	for code, t := range s.Tenants {
		if t == nil || s.External(code) {
			continue
		}
		for _, f := range s.flying(code) {
			if !keys[dayplan.Key(f)] {
				continue
			}
			fate := s.fateOf(f)
			if !fate.Cancelled {
				continue
			}
			if err := t.CancelFlight(ctx, f, day, fate.Reason); err != nil {
				s.log.Debug("a cancellation from before the stop was not told again", "flight", f.Carrier+f.Number, "err", err)
			}
			told++
		}
	}
	if told > 0 {
		s.log.Info("the carriers heard again the cancellations from before the stop", "flights", told)
	}
}

func setOfKeys(keys []string) map[string]bool {
	out := make(map[string]bool, len(keys))
	for _, k := range keys {
		out[k] = true
	}
	return out
}
