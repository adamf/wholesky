package airline

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The audit.
//
// The tape has events, and it forgets all but the last 200 lines of a
// carrier. It does not answer "who changed this, when, from what to
// what". The audit does. Each change that a holder or the autopilot
// makes to a carrier is 1 record: a lever, an answer to a decision, a
// decision that took its default, a department set to manual or back, a
// role given or taken, a seat taken or released. A record says when, in
// the world's day and minute and by the wall clock, who, what, the value
// before and the value after where the lever sets a policy, and the
// result or the refusal.
//
// The records are in 1 order for the world, and each has the hash of the
// record before it. A record that is taken out, put in or changed breaks
// the chain at that place, and Verify says where. The chain has no key:
// whoever can write the file can write a whole new chain. The route that
// reads the audit gives the hash of the last record, and a reader who
// keeps that hash can see later that the records up to it are the same.

// AuditRecord is 1 change to a carrier.
type AuditRecord struct {
	// Seq counts the world's records from 1.
	Seq int64 `json:"seq"`
	// Day is the world's day, from 0 as /world.json counts it, and Minute
	// the minute of that day. At is the wall clock, in UTC.
	Day    int64  `json:"day"`
	Minute int    `json:"minute"`
	At     string `json:"at"`
	// Carrier is the carrier that was changed.
	Carrier string `json:"carrier"`
	// Holder, Kind, Model and Role say who made the change. Kind is
	// person, model or autopilot. Role is "seat" for the seat's holder and
	// the role's id for the holder of a role. It is empty for the
	// autopilot.
	Holder string `json:"holder"`
	Kind   string `json:"kind"`
	Model  string `json:"model,omitempty"`
	Role   string `json:"role,omitempty"`
	// Department is the department of the change, where it has one.
	Department string `json:"department,omitempty"`
	// Act is the kind of the change: lever, decision (a holder's answer),
	// default (a decision that took its default), department, role or
	// seat. What names it: the lever's kind, the decision's title, manual
	// or autopilot, give or take back.
	Act  string `json:"act"`
	What string `json:"what"`
	// Detail is the change as it was asked for: the lever with its
	// fields, the decision with its options, the role with its
	// departments.
	Detail json.RawMessage `json:"detail,omitempty"`
	// Before and After are the value that the change replaced and the
	// value that it set, where the lever sets a policy or the change has
	// a value.
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Result is what the world answered, and Refused why it refused. A
	// record has 1 of the 2.
	Result  string `json:"result,omitempty"`
	Refused string `json:"refused,omitempty"`
	// Prev is the hash of the record before this one, empty for the
	// first, and Hash the hash of this record.
	Prev string `json:"prev"`
	Hash string `json:"hash"`
}

// The kinds of change that a record has in Act.
const (
	ActLever      = "lever"
	ActDecision   = "decision"
	ActDefault    = "default"
	ActDepartment = "department"
	ActRole       = "role"
	ActSeat       = "seat"
)

// sum is the hash of a record: SHA-256 of the record's own JSON with no
// hash in it. The hash of the record before it is in that JSON, as Prev.
func (r AuditRecord) sum() string {
	r.Hash = ""
	b, _ := json.Marshal(r)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// auditDetailMost is the most bytes of detail that a record keeps. A plan
// of revenue management can be megabytes: a record of one has its size
// and its hash in place of it.
const auditDetailMost = 4096

// auditDetail is a change's detail as a record keeps it.
func auditDetail(v any) json.RawMessage {
	if v == nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil || string(b) == "null" || string(b) == "{}" {
		return nil
	}
	if len(b) > auditDetailMost {
		h := sha256.Sum256(b)
		b, _ = json.Marshal(map[string]any{"too_large": true, "bytes": len(b), "sha256": hex.EncodeToString(h[:])})
	}
	return b
}

// auditMost is the most records that the audit keeps in memory. The file
// keeps each record.
const auditMost = 200000

// Audit is the world's audit: its records in order, in memory and in a
// file when it has one.
type Audit struct {
	// Clock is the world's day and the minute of it, and Now the wall
	// clock.
	Clock func() (day int64, minute int)
	Now   func() time.Time
	// KeepDays is how many closed days of records stay in memory with the
	// day that is flown. 0 keeps the day alone.
	KeepDays int

	mu   sync.Mutex
	recs []AuditRecord
	seq  int64
	head string
	path string
	file *os.File
	// most is the most records kept in memory: auditMost.
	most int
}

// NewAudit is an audit with no file.
func NewAudit() *Audit {
	return &Audit{Now: time.Now, most: auditMost}
}

// Open reads the audit's file, if it is there, and writes each later
// record to its end. The chain goes on from the last record of the file.
// A file whose chain is broken is not mended: the records after the break
// are read as they are, the new records follow the last one, and Check
// says where the break is.
func (a *Audit) Open(path string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if old, err := os.Open(path); err == nil {
		// The file is read as a stream, and the records in memory stay
		// under the bound while it is read: the file has no bound.
		in := &lastByte{r: old}
		_, recs := verifyAudit(in, true, a.most)
		old.Close()
		a.recs = recs
		if n := len(recs); n > 0 {
			a.seq, a.head = recs[n-1].Seq, recs[n-1].Hash
		}
		a.trimLocked()
		if in.read && in.last != '\n' {
			// A write that was cut left a part of a line. The next record
			// begins a line of its own.
			f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0o600)
			if err != nil {
				return err
			}
			f.Write([]byte("\n")) //nolint:errcheck
			f.Close()
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	// The file names who did what: the process's own to read.
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	a.path, a.file = path, f
	return nil
}

// lastByte reads through to a reader and remembers the last byte.
type lastByte struct {
	r    io.Reader
	last byte
	read bool
}

func (l *lastByte) Read(p []byte) (int, error) {
	n, err := l.r.Read(p)
	if n > 0 {
		l.last, l.read = p[n-1], true
	}
	return n, err
}

// Close ends the writes to the file.
func (a *Audit) Close() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.file != nil {
		a.file.Close()
		a.file = nil
	}
}

// Path is the audit's file, or empty.
func (a *Audit) Path() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.path
}

// Add puts a record at the end of the chain. The audit sets its number,
// its times and its hashes.
func (a *Audit) Add(r AuditRecord) AuditRecord {
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now
	if a.Now != nil {
		now = a.Now
	}
	if a.Clock != nil {
		r.Day, r.Minute = a.Clock()
	}
	r.At = now().UTC().Format(time.RFC3339Nano)
	a.seq++
	r.Seq, r.Prev = a.seq, a.head
	r.Hash = r.sum()
	a.head = r.Hash
	a.recs = append(a.recs, r)
	a.trimLocked()
	if a.file != nil {
		if b, err := json.Marshal(r); err == nil {
			a.file.Write(append(b, '\n')) //nolint:errcheck
		}
	}
	return r
}

// trimLocked lets go of the records in memory that are older than the
// days kept, and of the oldest over the bound. The records over the bound
// go an eighth of the bound at a time: to let go of 1 record is to copy
// the others.
func (a *Audit) trimLocked() {
	n := len(a.recs)
	if n == 0 {
		return
	}
	first := a.recs[n-1].Day - int64(a.KeepDays)
	cut := 0
	if a.recs[0].Day < first {
		cut = sort.Search(n, func(i int) bool { return a.recs[i].Day >= first })
	}
	if n-cut > a.most+max(a.most/8, 1) {
		cut = n - a.most
	}
	if cut > 0 {
		a.recs = append([]AuditRecord(nil), a.recs[cut:]...)
	}
}

// AuditFilter says which records a reader wants. An empty field takes
// each record.
type AuditFilter struct {
	Carrier, Department, Holder, Kind, Act string
	// From and To bound the records by time, both counted. Each is a
	// world's day, as 3, a day and a time of it, as 3:0615, or a time by
	// the wall clock in RFC 3339.
	From, To string
	// Limit is the most records wanted, the last ones. 0 is 200.
	Limit int
}

// auditBound is a bound of a filter as it was read.
type auditBound struct {
	set    bool
	wall   bool
	at     time.Time
	day    int64
	minute int
}

// readBound reads a bound. end says it is the later bound: a day with no
// time then reaches to the day's end.
func readBound(v string, end bool) (auditBound, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return auditBound{}, nil
	}
	if strings.Contains(v, "T") {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return auditBound{}, fmt.Errorf("airline: %q is not a time: give a day as 3, a day and a time as 3:0615, or a wall clock time as 2026-12-25T10:00:00Z", v)
		}
		return auditBound{set: true, wall: true, at: t}, nil
	}
	day, hm, timed := strings.Cut(v, ":")
	d, err := strconv.ParseInt(day, 10, 64)
	if err != nil || d < 0 {
		return auditBound{}, fmt.Errorf("airline: %q is not a time: give a day as 3, a day and a time as 3:0615, or a wall clock time as 2026-12-25T10:00:00Z", v)
	}
	b := auditBound{set: true, day: d}
	if end {
		b.minute = 1 << 30
	}
	if timed {
		n, err := strconv.Atoi(hm)
		if err != nil || len(hm) != 4 || n < 0 || n%100 > 59 {
			return auditBound{}, fmt.Errorf("airline: %q is not a time of the day: give it as HHMM", hm)
		}
		b.minute = n/100*60 + n%100
	}
	return b, nil
}

// before reports whether a record is before the bound.
func (b auditBound) before(r AuditRecord) bool {
	if b.wall {
		t, err := time.Parse(time.RFC3339Nano, r.At)
		return err == nil && t.Before(b.at)
	}
	return r.Day < b.day || (r.Day == b.day && r.Minute < b.minute)
}

// after reports whether a record is after the bound.
func (b auditBound) after(r AuditRecord) bool {
	if b.wall {
		t, err := time.Parse(time.RFC3339Nano, r.At)
		return err == nil && t.After(b.at)
	}
	return r.Day > b.day || (r.Day == b.day && r.Minute > b.minute)
}

// Find is the records that a filter takes, oldest first, of those that
// the audit has in memory. matched counts them all, and the list is the
// last Limit of them.
func (a *Audit) Find(f AuditFilter) (recs []AuditRecord, matched int, err error) {
	from, err := readBound(f.From, false)
	if err != nil {
		return nil, 0, err
	}
	to, err := readBound(f.To, true)
	if err != nil {
		return nil, 0, err
	}
	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	carrier := strings.ToUpper(strings.TrimSpace(f.Carrier))
	dept, kind, act := strings.ToLower(strings.TrimSpace(f.Department)), strings.ToLower(strings.TrimSpace(f.Kind)), strings.ToLower(strings.TrimSpace(f.Act))
	holder := strings.ToLower(strings.TrimSpace(f.Holder))
	a.mu.Lock()
	defer a.mu.Unlock()
	recs = []AuditRecord{}
	for _, r := range a.recs {
		if (carrier != "" && r.Carrier != carrier) || (dept != "" && r.Department != dept) || (kind != "" && r.Kind != kind) ||
			(act != "" && r.Act != act) || (holder != "" && strings.ToLower(r.Holder) != holder) {
			continue
		}
		if (from.set && from.before(r)) || (to.set && to.after(r)) {
			continue
		}
		matched++
		recs = append(recs, r)
	}
	if len(recs) > limit {
		recs = recs[len(recs)-limit:]
	}
	return recs, matched, nil
}

// Day is the records of 1 carrier on 1 day of the world, oldest first,
// of those that the audit has in memory.
func (a *Audit) Day(carrier string, day int64) []AuditRecord {
	carrier = strings.ToUpper(carrier)
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []AuditRecord
	for _, r := range a.recs {
		if r.Carrier == carrier && r.Day == day {
			out = append(out, r)
		}
	}
	return out
}

// Head is the number and the hash of the last record, and how many
// records are in memory.
func (a *Audit) Head() (seq int64, hash string, kept int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.seq, a.head, len(a.recs)
}

// AuditCheck is what a check of the chain found.
type AuditCheck struct {
	// OK says each record follows the one before it and is as it was
	// written. Records counts the records that were read.
	OK      bool `json:"ok"`
	Records int  `json:"records"`
	// Line is the line of the file at which the chain breaks, from 1, and
	// Seq the number that the record there gives itself. Why says what is
	// wrong with it.
	Line int    `json:"line,omitempty"`
	Seq  int64  `json:"seq,omitempty"`
	Why  string `json:"why,omitempty"`
	// Head is the hash of the last record read.
	Head string `json:"head,omitempty"`
}

// VerifyAudit reads an audit's records, 1 JSON object on each line, and
// checks the chain. It stops at the first break and says where it is.
func VerifyAudit(r io.Reader) AuditCheck {
	check, _ := verifyAudit(r, false, 0)
	return check
}

// verifyAudit checks a chain. With all it reads on after a break, for a
// world that starts from a file that was changed: the check is of the
// first break. It gives the records back, and with keep over 0 only the
// last of them, about that many.
func verifyAudit(r io.Reader, all bool, keep int) (AuditCheck, []AuditRecord) {
	check := AuditCheck{OK: true}
	var recs []AuditRecord
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	prev, seq, line := "", int64(0), 0
	fail := func(at int64, why string) {
		if check.OK {
			check.OK, check.Line, check.Seq, check.Why = false, line, at, why
		}
	}
	for sc.Scan() {
		line++
		text := bytes.TrimSpace(sc.Bytes())
		if len(text) == 0 {
			continue
		}
		var rec AuditRecord
		if err := json.Unmarshal(text, &rec); err != nil {
			fail(0, "the line is not a record: a write was cut, or the line was changed")
			if !all {
				break
			}
			continue
		}
		switch {
		case rec.Hash != rec.sum():
			fail(rec.Seq, "the record's hash is not the hash of what the record says: the record was changed")
		case rec.Prev != prev:
			fail(rec.Seq, "the record does not follow the record before it: a record was taken out, put in or moved")
		case rec.Seq != seq+1:
			fail(rec.Seq, fmt.Sprintf("the record's number is %d, and %d follows the record before it", rec.Seq, seq+1))
		}
		if !check.OK && !all {
			break
		}
		prev, seq = rec.Hash, rec.Seq
		check.Records++
		check.Head = rec.Hash
		recs = append(recs, rec)
		if keep > 0 && len(recs) > keep+max(keep/8, 1) {
			recs = append([]AuditRecord(nil), recs[len(recs)-keep:]...)
		}
	}
	if err := sc.Err(); err != nil && check.OK {
		line++
		fail(0, "the file was not read to its end: "+err.Error())
	}
	return check, recs
}

// Check checks the chain: of the audit's file when it has one, and else
// of the records in memory.
func (a *Audit) Check() AuditCheck {
	a.mu.Lock()
	path := a.path
	a.mu.Unlock()
	if path != "" {
		f, err := os.Open(path)
		if err != nil {
			return AuditCheck{Why: "the audit's file was not read: " + err.Error()}
		}
		defer f.Close()
		return VerifyAudit(f)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	check := AuditCheck{OK: true, Records: len(a.recs), Head: a.head}
	for i, r := range a.recs {
		if r.Hash != r.sum() || (i > 0 && r.Prev != a.recs[i-1].Hash) {
			return AuditCheck{Records: i, Line: i + 1, Seq: r.Seq, Why: "a record in memory does not follow the record before it"}
		}
	}
	return check
}

// audit writes a record of a change to a carrier, when the registry has
// an audit. It is called with the registry's lock held or not: the audit
// has its own.
func (r *Registry) audit(carrier string, who Who, dept, act, what string, detail any, before, after, result, refused string) {
	if r.Audit == nil {
		return
	}
	// A refusal and a result are sentences of the world, and some of them
	// repeat a text of the request. A record has them as 1 line with a
	// length: the audit is public, a model reads it, and its file has no
	// bound of its own.
	result, refused = FreeText(result, MaxAuditText), FreeText(refused, MaxAuditText)
	r.Audit.Add(AuditRecord{Carrier: carrier, Holder: who.Holder, Kind: who.Kind, Model: who.Model, Role: who.Role, Department: dept,
		Act: act, What: what, Detail: auditDetail(detail), Before: before, After: after, Result: result, Refused: refused})
}

// MaxAuditText is the most characters of the result or of the refusal
// in a record of the audit.
const MaxAuditText = 600

// autopilot is who a change is by when no holder made it.
var autopilot = Who{Holder: Autopilot, Kind: Autopilot}

// AuditLever records a lever that a holder used, with what the world
// answered or why it refused.
func (r *Registry) AuditLever(carrier string, who Who, dept string, a Action, before, after, result string, err error) {
	refused := ""
	if err != nil {
		refused, before, after = err.Error(), "", ""
	}
	if before == after {
		// A lever that changed no value says none.
		before, after = "", ""
	}
	r.audit(carrier, who, dept, ActLever, a.Kind, a, before, after, result, refused)
}

// AuditAutopilot records a change that the autopilot made to a carrier
// with one of its levers.
func (r *Registry) AuditAutopilot(carrier, dept, lever string, detail any, before, after, result string) {
	r.audit(carrier, autopilot, dept, ActLever, lever, detail, before, after, result, "")
}

// AuditSeat records an act on the whole carrier by its seat's holder,
// such as a claim for the holder's own node.
func (r *Registry) AuditSeat(carrier, token, what, before, after, result string, err error) {
	who, _, ok := r.Holder(carrier, token)
	if !ok {
		return
	}
	refused := ""
	if err != nil {
		refused = err.Error()
	}
	r.audit(carrier, who, "", ActSeat, what, nil, before, after, result, refused)
}
