package airline

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// fareWorld is a world with 1 policy: the multiplier of a carrier's
// fares, which the fares lever sets. It refuses a cancellation.
type fareWorld struct {
	mu   sync.Mutex
	mult float64
}

func (w *fareWorld) Carriers() []CarrierInfo        { return []CarrierInfo{{Code: "UA"}, {Code: "DL"}} }
func (w *fareWorld) Flights(string) []FlightState   { return nil }
func (w *fareWorld) Score(code string) Scorecard    { return Scorecard{Carrier: code} }
func (w *fareWorld) Clock() (pos float64, warp int) { return 600, 30 }
func (w *fareWorld) Act(_ context.Context, code string, a Action) (string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch a.Kind {
	case "fares":
		w.mult = a.Multiplier
		return fmt.Sprintf("fares now ×%.2f over the filing", w.mult), nil
	case "retime":
		return "retimed", nil
	}
	return "", fmt.Errorf("%s has departed", a.Flight)
}

func (w *fareWorld) Policy(code string, a Action) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch a.Kind {
	case "fares":
		return fmt.Sprintf("×%.2f over the filing", w.mult), true
	case "retime":
		// A lever that sets a value which the lever did not change.
		return "UA1 scheduled", true
	}
	return "", false
}

// stepClock is a clock that a test moves: the world's day and minute,
// and the wall clock.
type stepClock struct {
	mu     sync.Mutex
	day    int64
	minute int
	wall   time.Time
}

func (c *stepClock) set(day int64, minute int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.day, c.minute = day, minute
	c.wall = c.wall.Add(time.Second)
}

func (c *stepClock) world() (int64, int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.day, c.minute
}

func (c *stepClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall
}

// seqs is the numbers of the records that a request to the audit finds.
func seqs(t *testing.T, mux *http.ServeMux, path string) (list []int64, matched float64) {
	t.Helper()
	code, out, raw := call(t, mux, "GET", path, "", "")
	if code != 200 {
		t.Fatalf("GET %s: %d %s", path, code, raw)
	}
	recs, _ := out["records"].([]any)
	for _, r := range recs {
		list = append(list, int64(r.(map[string]any)["seq"].(float64)))
	}
	matched, _ = out["matched"].(float64)
	return list, matched
}

// The audit has each change to a carrier and who made it, read through
// the world's own server. On day 4 of a world, from 1000, 2 holders and
// the autopilot make 14 changes to United, 1 for each minute, and a
// holder takes Delta. Each is 1 record with the day, the minute and the
// wall clock, the holder with its kind and its role, the department, and
// the value before and after where the change has one. A lever that the
// world refuses is a record with the refusal. A request with a token of
// nobody leaves no record. The records are 1 chain. The filters find the
// records by carrier, department, holder, kind, the kind of change and
// the time.
func TestTheAuditHasEachChangeAndWhoMadeIt(t *testing.T) {
	reg := New(time.Minute)
	clock := &stepClock{wall: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	reg.Audit = NewAudit()
	reg.Audit.Clock, reg.Audit.Now = clock.world, clock.now
	world := &fareWorld{mult: 1}
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: world}).Routes(mux)
	post := func(minute int, path, token, body string) map[string]any {
		t.Helper()
		clock.set(4, minute)
		_, out, _ := call(t, mux, "POST", path, token, body)
		return out
	}

	avery, _ := post(600, "/carrier/UA/take", "", `{"holder":"Avery"}`)["token"].(string)                                                             // 1
	riley, _ := post(601, "/carrier/UA/roles", avery, `{"holder":"Riley","kind":"model","model":"opus","departments":["pricing"]}`)["token"].(string) // 2
	post(602, "/carrier/UA/departments", riley, `{"department":"pricing","manual":true}`)                                                             // 3
	post(603, "/carrier/UA/act", riley, `{"kind":"fares","multiplier":0.9}`)                                                                          // 4
	post(604, "/carrier/UA/act", riley, `{"kind":"cancel","flight":"UA0001","board":"ORD"}`)                                                          // 5: another holder's department
	post(605, "/carrier/UA/act", avery, `{"kind":"cancel","flight":"UA0001","board":"ORD"}`)                                                          // 6: the world refuses
	post(605, "/carrier/UA/act", "the token of nobody", `{"kind":"fares","multiplier":2}`)                                                            // no record
	post(605, "/carrier/UA/act", avery, `{"kind":"no such lever"}`)                                                                                   // no record: no lever
	// 7: Riley answers a decision of pricing.
	answered := make(chan string, 1)
	go func() {
		answered <- reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "pricing", Flight: "UA0117", Board: "ORD", Title: "DL has cut ORD-DEN fares",
			Options: []Option{{Key: "desk", Label: "match the cut"}, {Key: "hold", Label: "hold your fares"}}, Default: "desk"})
	}()
	open := waitOpen(t, reg, "UA", 1)
	post(606, "/carrier/UA/decide", riley, `{"id":"`+open[0].ID+`","option":"hold"}`)
	if got := <-answered; got != "hold" {
		t.Fatalf("the world heard %q", got)
	}
	post(607, "/carrier/UA/departments", avery, `{"department":"ops","manual":true}`) // 8
	post(608, "/carrier/UA/departments", avery, `{"department":"ops","ask_from":30}`) // 9
	// 10: a decision of operations control takes its default at its time.
	clock.set(4, 609)
	if got := reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "ops", Title: "UA1 will leave 95 minutes late", Size: 95, Deadline: time.Now().Add(30 * time.Millisecond),
		Options: []Option{{Key: "announce", Label: "announce the delay (ASM TIM)"}, {Key: "hold", Label: "hold the announcement"}}, Default: "announce"}); got != "announce" {
		t.Fatalf("the decision that nobody answered took %q", got)
	}
	clock.set(4, 610)
	reg.AuditAutopilot("UA", "pricing", "fares", map[string]any{"from": "ORD", "to": "DEN"}, "ORD-DEN ×0.90 over the filing", "ORD-DEN ×0.85 over the filing", "matched DL") // 11
	post(611, "/carrier/UA/act", avery, `{"kind":"retime","flight":"UA0001","board":"ORD","minutes":20}`)                                                                    // 12: a lever that changed no value
	post(612, "/carrier/UA/roles/back", avery, `{"role":"r1"}`)                                                                                                              // 13
	post(613, "/carrier/DL/take", "", `{"holder":"Sam","kind":"model","model":"sonnet"}`)                                                                                    // 14, of Delta
	post(614, "/carrier/UA/release", avery, "")                                                                                                                              // 15

	recs, matched, err := reg.Audit.Find(AuditFilter{Limit: 1000})
	if err != nil || matched != 15 || len(recs) != 15 {
		t.Fatalf("the audit has %d records, want 15: %v", len(recs), err)
	}
	type row struct {
		minute                                                                       int
		carrier, holder, kind, role, dept, act, what, before, after, result, refused string
	}
	want := []row{
		{600, "UA", "Avery", "person", "seat", "", "seat", "take", "autopilot", "Avery", "", ""},
		{601, "UA", "Avery", "person", "seat", "", "role", "give", "", "pricing", "", ""},
		{602, "UA", "Riley", "model", "r1", "pricing", "department", "manual", "autopilot", "manual", "", ""},
		{603, "UA", "Riley", "model", "r1", "pricing", "lever", "fares", "×1.00 over the filing", "×0.90 over the filing", "fares now ×0.90 over the filing", ""},
		{604, "UA", "Riley", "model", "r1", "ops", "lever", "cancel", "", "", "", "airline: another holder has this department: Avery holds ops, and Riley holds pricing"},
		{605, "UA", "Avery", "person", "seat", "ops", "lever", "cancel", "", "", "", "UA0001 has departed"},
		{606, "UA", "Riley", "model", "r1", "pricing", "decision", "DL has cut ORD-DEN fares", "", "", "hold your fares", ""},
		{607, "UA", "Avery", "person", "seat", "ops", "department", "manual", "autopilot", "manual", "", ""},
		{608, "UA", "Avery", "person", "seat", "ops", "department", "ask from", "90 minutes of delay", "30 minutes of delay", "", ""},
		{609, "UA", "autopilot", "autopilot", "", "ops", "default", "UA1 will leave 95 minutes late", "", "", "announce the delay (ASM TIM)", ""},
		{610, "UA", "autopilot", "autopilot", "", "pricing", "lever", "fares", "ORD-DEN ×0.90 over the filing", "ORD-DEN ×0.85 over the filing", "matched DL", ""},
		{611, "UA", "Avery", "person", "seat", "ops", "lever", "retime", "", "", "retimed", ""},
		{612, "UA", "Avery", "person", "seat", "", "role", "take back", "pricing", "", "", ""},
		{613, "DL", "Sam", "model", "seat", "", "seat", "take", "autopilot", "Sam", "", ""},
		{614, "UA", "Avery", "person", "seat", "", "seat", "release", "Avery", "autopilot", "", ""},
	}
	prev := ""
	for i, r := range recs {
		got := row{r.Minute, r.Carrier, r.Holder, r.Kind, r.Role, r.Department, r.Act, r.What, r.Before, r.After, r.Result, r.Refused}
		if got != want[i] {
			t.Errorf("record %d is\n%+v\nwant\n%+v", i+1, got, want[i])
		}
		if r.Seq != int64(i+1) || r.Day != 4 || r.Prev != prev || r.Hash != r.sum() || len(r.Hash) != 64 {
			t.Errorf("record %d has the number %d, the day %d and the hash of the record before it %q, want %d, 4 and %q", i+1, r.Seq, r.Day, r.Prev, i+1, prev)
		}
		prev = r.Hash
	}
	if at := recs[0].At; at != "2026-12-25T09:00:01Z" {
		t.Errorf("the first record's wall clock is %s, want 1 second after 09:00:00", at)
	}
	if recs[3].Model != "opus" || recs[13].Model != "sonnet" || recs[0].Model != "" {
		t.Errorf("the models of the records: %q, %q and %q", recs[3].Model, recs[13].Model, recs[0].Model)
	}
	// What each change was asked with.
	for i, wantDetail := range map[int]string{
		1:  `{"departments":["pricing"],"holder":"Riley","kind":"model","role":"r1"}`,
		3:  `{"kind":"fares","multiplier":0.9}`,
		4:  `{"kind":"cancel","flight":"UA0001","board":"ORD"}`,
		6:  `{"board":"ORD","by":"seat","chosen":"hold","default":"desk","flight":"UA0117","id":"` + open[0].ID + `","options":["desk","hold"]}`,
		9:  `{"asked":"Avery","by":"deadline","chosen":"announce","default":"announce","id":"d000002","options":["announce","hold"],"size":95}`,
		10: `{"from":"ORD","to":"DEN"}`,
	} {
		if got := string(recs[i].Detail); got != wantDetail {
			t.Errorf("record %d was asked with %s, want %s", i+1, got, wantDetail)
		}
	}
	if check := reg.Audit.Check(); !check.OK || check.Records != 15 || check.Head != recs[14].Hash {
		t.Errorf("the check of the chain: %+v", check)
	}

	// The filters, through the route of 1 carrier and the route of all.
	// Each step of the test moved the wall clock by 1 second from
	// 09:00:00, and the 2 requests that left no record moved it too: the
	// record 2 is of 09:00:02, and the record 13 of 09:00:15.
	for path, want := range map[string][]int64{
		"/carrier/UA/audit":                                                        {1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 15},
		"/carrier/DL/audit":                                                        {14},
		"/audit.json?carrier=dl":                                                   {14},
		"/carrier/UA/audit?department=pricing":                                     {3, 4, 7, 11},
		"/carrier/UA/audit?department=ops":                                         {5, 6, 8, 9, 10, 12},
		"/carrier/UA/audit?holder=riley":                                           {3, 4, 5, 7},
		"/carrier/UA/audit?kind=autopilot":                                         {10, 11},
		"/audit.json?kind=model":                                                   {3, 4, 5, 7, 14},
		"/carrier/UA/audit?kind=person&act=lever":                                  {6, 12},
		"/carrier/UA/audit?act=lever":                                              {4, 5, 6, 11, 12},
		"/carrier/UA/audit?act=default":                                            {10},
		"/carrier/UA/audit?act=role":                                               {2, 13},
		"/carrier/UA/audit?from=4:1003&to=4:1005":                                  {4, 5, 6},
		"/carrier/UA/audit?from=4:1012":                                            {13, 15},
		"/carrier/UA/audit?to=4:1001":                                              {1, 2},
		"/carrier/UA/audit?from=5":                                                 nil,
		"/carrier/UA/audit?to=3":                                                   nil,
		"/carrier/UA/audit?from=4&to=4&department=ops":                             {5, 6, 8, 9, 10, 12},
		"/audit.json?from=2026-12-25T09:00:15Z":                                    {13, 14, 15},
		"/audit.json?to=2026-12-25T09:00:02Z":                                      {1, 2},
		"/carrier/UA/audit?holder=avery&department=ops&act=department&from=4:1008": {9},
	} {
		got, matched := seqs(t, mux, path)
		if !reflect.DeepEqual(got, want) || int(matched) != len(want) {
			t.Errorf("GET %s finds the records %v (%v matched), want %v", path, got, matched, want)
		}
	}
	// A request is given the last records up to its limit, and is told
	// how many match.
	if got, matched := seqs(t, mux, "/audit.json?limit=3"); !reflect.DeepEqual(got, []int64{13, 14, 15}) || matched != 15 {
		t.Errorf("with a limit of 3 the audit gives %v of %v, want the last 3 of 15", got, matched)
	}
	for _, bad := range []string{"from=yesterday", "to=4:99", "from=4:2460", "from=4:615", "to=4:06150", "from=-1", "to=2026-12-25T25:00:00Z"} {
		if code, out, _ := call(t, mux, "GET", "/carrier/UA/audit?"+bad, "", ""); code != http.StatusBadRequest {
			t.Errorf("GET /carrier/UA/audit?%s: %d %v, want 400", bad, code, out)
		}
	}
	// The answer says where the chain ends and what the world answers from.
	_, out, raw := call(t, mux, "GET", "/carrier/UA/audit?limit=1", "", "")
	head, _ := out["head"].(map[string]any)
	if head["seq"] != 15.0 || head["hash"] != recs[14].Hash || out["kept"] != 15.0 || out["day"] != 4.0 || out["saved"] != false {
		t.Errorf("the answer's account of the chain: head %v, kept %v, day %v, saved %v", head, out["kept"], out["day"], out["saved"])
	}
	if strings.Contains(raw, avery) || strings.Contains(raw, riley) {
		t.Error("the audit has a token in it")
	}
}

// The check of the chain is the operator's: it reads the whole file.
func TestTheCheckOfTheAuditNeedsTheOperatorsKey(t *testing.T) {
	reg := New(time.Minute)
	reg.Audit = NewAudit()
	reg.Take("UA", "Avery") //nolint:errcheck
	mux := http.NewServeMux()
	(&Server{Reg: reg, Operator: func(r *http.Request) bool { return r.Header.Get("X-Skyd-Secret") == "the key" }}).Routes(mux)
	ask := func(key string) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/audit/check.json", nil)
		req.Header.Set("X-Skyd-Secret", key)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out) //nolint:errcheck
		return rec.Code, out
	}
	if code, _ := ask("a guess"); code != http.StatusForbidden {
		t.Errorf("the check with a wrong key answered %d, want 403", code)
	}
	if code, out := ask("the key"); code != 200 || out["ok"] != true || out["records"] != 1.0 {
		t.Errorf("the check with the operator's key answered %d %v", code, out)
	}
	// A server that was given no way to know the operator checks for nobody.
	bare := http.NewServeMux()
	(&Server{Reg: reg}).Routes(bare)
	if code, _, _ := call(t, bare, "GET", "/audit/check.json", "", ""); code != http.StatusForbidden {
		t.Errorf("a server with no operator answered the check with %d, want 403", code)
	}
}

// writeAudit writes n records of fare changes to a new audit's file, and
// gives the file's lines.
func writeAudit(t *testing.T, path string, n int) [][]byte {
	t.Helper()
	a := NewAudit()
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= n; i++ {
		a.Add(AuditRecord{Carrier: "UA", Holder: "Riley", Kind: Model, Role: "r1", Department: "pricing", Act: ActLever, What: "fares",
			Before: fmt.Sprintf("×%.2f over the filing", 1-float64(i-1)/100), After: fmt.Sprintf("×%.2f over the filing", 1-float64(i)/100)})
	}
	a.Close()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	if len(lines) != n {
		t.Fatalf("the file has %d lines for %d records", len(lines), n)
	}
	return lines
}

// A record of a saved audit that is changed, taken out, put in or moved
// shows, and the check says where the chain breaks. The file has 6
// records of a fare that falls by a hundredth each time: record 3 takes
// it from ×0.98 to ×0.97. Each case changes the file in 1 way, and the
// check gives the line, the number of the record there, and how many
// records before it hold.
func TestAChangedRecordOfASavedAuditShows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json.audit")
	lines := writeAudit(t, path, 6)
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the audit's file has the mode %v, want 0600: %v", info.Mode().Perm(), err)
	}
	join := func(ls ...[]byte) []byte { return append(bytes.Join(ls, []byte("\n")), '\n') }
	if c := VerifyAudit(bytes.NewReader(join(lines...))); !c.OK || c.Records != 6 || c.Line != 0 {
		t.Fatalf("the file as it was written does not hold: %+v", c)
	}
	var third AuditRecord
	if err := json.Unmarshal(lines[2], &third); err != nil || third.Seq != 3 || third.After != "×0.97 over the filing" {
		t.Fatalf("the third line is not record 3: %+v %v", third, err)
	}
	// The third record with another value after it, and its own hash made
	// again: what a person does who knows how the chain is made.
	forged := third
	forged.After = "×0.50 over the filing"
	forged.Hash = forged.sum()
	forgedLine, _ := json.Marshal(forged)
	// Record 5 with the hash of record 3 where it names the record before
	// it, and its own hash as it was: record 4 is then taken out.
	var fifth AuditRecord
	json.Unmarshal(lines[4], &fifth) //nolint:errcheck
	fifth.Prev = third.Hash
	rejoined, _ := json.Marshal(fifth)
	// A record that was never written, put at the end with the right
	// hash of the record before it and a number that does not follow.
	var sixth AuditRecord
	json.Unmarshal(lines[5], &sixth) //nolint:errcheck
	added := AuditRecord{Seq: 9, Carrier: "UA", Holder: "nobody", Kind: Person, Act: ActLever, What: "fares", Prev: sixth.Hash}
	added.Hash = added.sum()
	addedLine, _ := json.Marshal(added)
	for name, c := range map[string]struct {
		file    []byte
		line    int
		seq     int64
		records int
		why     string
	}{
		"a value of record 3 is changed":                                {join(lines[0], lines[1], bytes.Replace(lines[2], []byte("0.97"), []byte("0.50"), 1), lines[3], lines[4], lines[5]), 3, 3, 2, "the record was changed"},
		"the holder of record 5 is changed":                             {join(lines[0], lines[1], lines[2], lines[3], bytes.Replace(lines[4], []byte(`"holder":"Riley"`), []byte(`"holder":"Avery"`), 1), lines[5]), 5, 5, 4, "the record was changed"},
		"record 3 is changed and its hash is made again":                {join(lines[0], lines[1], forgedLine, lines[3], lines[4], lines[5]), 4, 4, 3, "does not follow the record before it"},
		"record 4 is taken out":                                         {join(lines[0], lines[1], lines[2], lines[4], lines[5]), 4, 5, 3, "does not follow the record before it"},
		"record 4 is taken out and record 5 is told to follow record 3": {join(lines[0], lines[1], lines[2], rejoined, lines[5]), 4, 5, 3, "the record was changed"},
		"the first record is taken out":                                 {join(lines[1], lines[2], lines[3], lines[4], lines[5]), 1, 2, 0, "does not follow the record before it"},
		"records 2 and 3 change places":                                 {join(lines[0], lines[2], lines[1], lines[3], lines[4], lines[5]), 2, 3, 1, "does not follow the record before it"},
		"record 2 is there 2 times":                                     {join(lines[0], lines[1], lines[1], lines[2], lines[3], lines[4], lines[5]), 3, 2, 2, "does not follow the record before it"},
		"the last line is cut":                                          {join(lines[0], lines[1], lines[2], lines[3], lines[4], lines[5][:len(lines[5])/2]), 6, 0, 5, "the line is not a record"},
		"a record is put at the end":                                    {join(lines[0], lines[1], lines[2], lines[3], lines[4], lines[5], addedLine), 7, 9, 6, "the record's number is 9, and 7 follows the record before it"},
	} {
		got := VerifyAudit(bytes.NewReader(c.file))
		if got.OK || got.Line != c.line || got.Seq != c.seq || got.Records != c.records || !strings.Contains(got.Why, c.why) {
			t.Errorf("%s: the check says ok %v, line %d, record %d, %d records hold, %q; want a break at line %d, record %d, %d records hold, %q",
				name, got.OK, got.Line, got.Seq, got.Records, got.Why, c.line, c.seq, c.records, c.why)
		}
	}
	// The last record of the file that is taken out leaves a chain that
	// holds: the hash of the last record, which the route gives, is what
	// shows it.
	short := VerifyAudit(bytes.NewReader(join(lines[:5]...)))
	if !short.OK || short.Records != 5 || short.Head == sixth.Hash {
		t.Errorf("a file with its last record taken out: %+v", short)
	}

	// A world that starts from a file that was changed goes on: the new
	// record follows the last one, and the check still says where the
	// first break is.
	changed := join(lines[0], lines[1], bytes.Replace(lines[2], []byte("0.97"), []byte("0.50"), 1), lines[3], lines[4], lines[5])
	if err := os.WriteFile(path, changed, 0o600); err != nil {
		t.Fatal(err)
	}
	a := NewAudit()
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	next := a.Add(AuditRecord{Carrier: "UA", Holder: "Riley", Kind: Model, Act: ActLever, What: "fares"})
	if next.Seq != 7 || next.Prev != sixth.Hash {
		t.Errorf("the record after a restart has the number %d and follows %q, want 7 and the hash of record 6", next.Seq, next.Prev)
	}
	if c := a.Check(); c.OK || c.Line != 3 || c.Seq != 3 || c.Records != 2 {
		t.Errorf("the check of a world that started from a changed file: %+v", c)
	}
	if _, _, kept := a.Head(); kept != 7 {
		t.Errorf("the world has %d records in memory after the restart, want 7", kept)
	}
}

// A world that starts again goes on with the chain of its file, and a
// write that was cut does not join the next record to a part of a line.
func TestTheAuditGoesOnAfterARestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json.audit")
	lines := writeAudit(t, path, 3)
	var third AuditRecord
	json.Unmarshal(lines[2], &third) //nolint:errcheck
	a := NewAudit()
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	fourth := a.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Role: SeatRole, Act: ActSeat, What: "release"})
	a.Close()
	if fourth.Seq != 4 || fourth.Prev != third.Hash {
		t.Errorf("the first record after the restart has the number %d and follows %q, want 4 and the hash of record 3", fourth.Seq, fourth.Prev)
	}
	f, _ := os.Open(path)
	c := VerifyAudit(f)
	f.Close()
	if !c.OK || c.Records != 4 || c.Head != fourth.Hash {
		t.Errorf("the file after a restart: %+v", c)
	}
	// A file with nothing in it stays so until the first record: the
	// world that opens it writes no line of its own.
	empty := filepath.Join(t.TempDir(), "empty.audit")
	if err := os.WriteFile(empty, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	none := NewAudit()
	if err := none.Open(empty); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Stat(empty); info.Size() != 0 {
		t.Errorf("a world that opened an empty file wrote %d bytes to it", info.Size())
	}
	one := none.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Act: ActSeat, What: "take"})
	none.Close()
	if text, _ := os.ReadFile(empty); one.Seq != 1 || one.Prev != "" || bytes.Count(text, []byte("\n")) != 1 || text[0] != '{' {
		t.Errorf("the first record in a file that was empty: number %d, and the file is %q", one.Seq, text)
	}
	// The world stops in the middle of a write: the file ends with a part
	// of a line. The next world's first record is on a line of its own.
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, append(b, []byte(`{"seq":5,"carrier":"UA","hol`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	again := NewAudit()
	if err := again.Open(path); err != nil {
		t.Fatal(err)
	}
	fifth := again.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Role: SeatRole, Act: ActSeat, What: "take"})
	again.Close()
	b, _ = os.ReadFile(path)
	got := bytes.Split(bytes.TrimSuffix(b, []byte("\n")), []byte("\n"))
	var last AuditRecord
	if len(got) != 6 || json.Unmarshal(got[5], &last) != nil || last.Seq != 5 || last.Hash != fifth.Hash || fifth.Prev != fourth.Hash {
		t.Errorf("after a write that was cut the file has %d lines and its last is record %d, want 6 lines and record 5", len(got), last.Seq)
	}
	if c := VerifyAudit(bytes.NewReader(b)); c.OK || c.Line != 5 || !strings.Contains(c.Why, "the line is not a record") {
		t.Errorf("the check of a file with a cut line: %+v", c)
	}
}

// The audit answers from the day that the world flies and the closed days
// that it is told to keep. The file keeps each record. A world writes 2
// records on each of the days 0 to 3 and keeps 1 closed day: it answers
// from the 4 records of days 2 and 3, and its file has 8.
func TestTheAuditKeepsTheDaysThatItIsToldToKeep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json.audit")
	clock := &stepClock{wall: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	a := NewAudit()
	a.Clock, a.Now, a.KeepDays = clock.world, clock.now, 1
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	for day := int64(0); day < 4; day++ {
		for _, minute := range []int{600, 1200} {
			clock.set(day, minute)
			a.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Act: ActLever, What: "fares"})
		}
	}
	a.Close()
	recs, matched, _ := a.Find(AuditFilter{})
	if seq, _, kept := a.Head(); matched != 4 || kept != 4 || seq != 8 || recs[0].Seq != 5 || recs[0].Day != 2 {
		t.Errorf("the audit answers from %d records, the first of day %d with the number %d, and the chain has %d; want 4, day 2, number 5 and 8", kept, recs[0].Day, recs[0].Seq, seq)
	}
	if got := a.Day("UA", 3); len(got) != 2 || got[0].Seq != 7 || got[1].Seq != 8 {
		t.Errorf("the records of day 3: %+v", got)
	}
	if got := a.Day("UA", 1); len(got) != 0 {
		t.Errorf("the audit still answers for day 1, which it does not keep: %+v", got)
	}
	b, _ := os.ReadFile(path)
	if c := VerifyAudit(bytes.NewReader(b)); !c.OK || c.Records != 8 {
		t.Errorf("the file of the audit: %+v, want 8 records that hold", c)
	}
	// A world that starts again from the file keeps the same days.
	again := NewAudit()
	again.KeepDays = 1
	if err := again.Open(path); err != nil {
		t.Fatal(err)
	}
	defer again.Close()
	if seq, _, kept := again.Head(); seq != 8 || kept != 4 {
		t.Errorf("after a restart the audit answers from %d records of a chain of %d, want 4 of 8", kept, seq)
	}
}

// The audit keeps a bound of records in memory, whatever the days. A
// world with a bound of 8 lets go of the oldest when it has more than 9,
// down to 8: after 20 records of 1 day it answers from the last 8, the
// records 13 to 20. The bound of a world is 200,000.
func TestTheAuditKeepsABoundOfRecordsInMemory(t *testing.T) {
	a := NewAudit()
	if a.most != 200000 {
		t.Errorf("a new audit keeps %d records in memory at the most, want 200,000", a.most)
	}
	a.most = 8
	for i := 0; i < 20; i++ {
		a.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Act: ActLever, What: "fares"})
		// Up to 9 records are kept. The 10th makes more than 9, and the
		// audit goes down to 8: from then on it has 8 after each record
		// with an even number and 9 after each with an odd one.
		want := i + 1
		if want >= 10 {
			want = 8 + want%2
		}
		if _, _, kept := a.Head(); kept != want {
			t.Fatalf("after %d records the audit has %d in memory, want %d", i+1, kept, want)
		}
	}
	recs, matched, _ := a.Find(AuditFilter{})
	if seq, _, kept := a.Head(); seq != 20 || kept != 8 || matched != 8 || recs[0].Seq != 13 || recs[7].Seq != 20 {
		t.Errorf("after 20 records the audit answers from %d, the first with the number %d; want 8, from the number 13", kept, recs[0].Seq)
	}
	if c := a.Check(); !c.OK || c.Records != 8 {
		t.Errorf("the check of the records in memory: %+v", c)
	}
	// A world that starts from a file of 20 records reads it with the
	// same bound: it never has more than 9 in memory.
	path := filepath.Join(t.TempDir(), "state.json.audit")
	lines := writeAudit(t, path, 20)
	file := append(bytes.Join(lines, []byte("\n")), '\n')
	check, read := verifyAudit(bytes.NewReader(file), true, 8)
	if !check.OK || check.Records != 20 || len(read) != 8 || read[0].Seq != 13 || read[7].Seq != 20 {
		t.Errorf("a file of 20 records read with a bound of 8: %d records in memory from the number %d, check %+v", len(read), read[0].Seq, check)
	}
	if _, whole := verifyAudit(bytes.NewReader(file), true, 0); len(whole) != 20 {
		t.Errorf("a file of 20 records read with no bound: %d records", len(whole))
	}
	started := NewAudit()
	started.most = 8
	if err := started.Open(path); err != nil {
		t.Fatal(err)
	}
	if seq, _, kept := started.Head(); seq != 20 || kept != 8 {
		t.Errorf("a world that starts from a file of 20 records has %d in memory and the chain at %d; want 8 and 20", kept, seq)
	}
	started.Close()
	// A world with no file checks the records that it has in memory.
	a.recs[2].After = "×0.50 over the filing"
	if c := a.Check(); c.OK || c.Line != 3 || c.Seq != 15 || c.Records != 2 {
		t.Errorf("the check of records in memory of which the third was changed: %+v", c)
	}
}

// A decision of a department that a role holds, which takes its default:
// the record says that the world had asked the role's holder, and the
// default counts for the role and for the seat.
func TestADecisionOfARoleThatTakesItsDefaultNamesTheRole(t *testing.T) {
	reg := New(time.Minute)
	reg.Audit = NewAudit()
	_, avery, _ := reg.Take("UA", "Avery")
	_, kim, err := reg.Give("UA", avery, "Kim", Person, "", []string{"crew"})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.SetManual("UA", kim, "crew", true); err != nil {
		t.Fatal(err)
	}
	if got := reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "crew", Title: "UA1: the crew cannot fly it", Deadline: time.Now().Add(30 * time.Millisecond),
		Options: []Option{{Key: "cancel"}, {Key: "reserves"}}, Default: "cancel"}); got != "cancel" {
		t.Fatalf("the decision that nobody answered took %q", got)
	}
	recs, _, _ := reg.Audit.Find(AuditFilter{Act: ActDefault})
	if len(recs) != 1 || recs[0].Holder != Autopilot || string(recs[0].Detail) != `{"asked":"Kim","by":"deadline","chosen":"cancel","default":"cancel","id":"d000001","options":["cancel","reserves"]}` {
		t.Errorf("the record of the default: %+v", recs)
	}
	if s, _ := reg.Seat("UA"); s.Defaulted != 1 || s.Roles[0].Defaulted != 1 || s.Answered != 0 || s.Roles[0].Answered != 0 {
		t.Errorf("the counts after 1 default: the seat %d, the role %d", s.Defaulted, s.Roles[0].Defaulted)
	}
}

// A record of a lever keeps the lever as it was sent, up to 4,096 bytes.
// A plan of revenue management can be megabytes: its record has the size
// and the hash of the plan in place of it.
func TestARecordOfALargeLeverHasItsHash(t *testing.T) {
	small := auditDetail(Action{Kind: "plan", Plan: PlanJSON{"name": "mine"}})
	if string(small) != `{"kind":"plan","plan":{"name":"mine"}}` {
		t.Errorf("a small plan is kept as %s", small)
	}
	rules := make([]any, 400)
	for i := range rules {
		rules[i] = map[string]any{"flight": fmt.Sprintf("%04d", i), "board": "ORD", "floor": "Q"}
	}
	large := auditDetail(Action{Kind: "plan", Plan: PlanJSON{"name": "mine", "rules": rules}})
	var got map[string]any
	if json.Unmarshal(large, &got) != nil || got["too_large"] != true || got["bytes"].(float64) < 4096 || len(got["sha256"].(string)) != 64 || len(large) > 200 {
		t.Errorf("a plan of 400 rules is kept as %s", large)
	}
	if auditDetail(nil) != nil || auditDetail(map[string]any{}) != nil {
		t.Error("a change with no detail has a detail in its record")
	}
}

// The audit has its pages: 1 for each carrier, among the carrier's tabs,
// and 1 for the world, in the bar. Each asks the route for its records
// with the filters of its form.
func TestTheAuditHasItsPages(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	_, _, one := call(t, mux, "GET", "/audit/ua", "", "")
	for _, want := range []string{`const CODE="UA"`, `href="/audit/UA" class="on"`, `url="/carrier/"+CODE+"/audit"`, `fetch("/audit/check.json",{headers:{"X-Skyd-Secret":key}})`, `"The chain breaks at line "+d.line`} {
		if !strings.Contains(one, want) {
			t.Errorf("the audit's page of a carrier lacks %q", want)
		}
	}
	_, _, all := call(t, mux, "GET", "/audit", "", "")
	for _, want := range []string{`const CODE=""`, `<a href="/audit" class="on" aria-current="page"`, `let url="/audit.json"`} {
		if !strings.Contains(all, want) {
			t.Errorf("the audit's page of the world lacks %q", want)
		}
	}
	if strings.Contains(all, `id="wstabs"`) {
		t.Error("the audit's page of the world has a carrier's tabs")
	}
	if code, _, _ := call(t, mux, "GET", "/audit/%3Cscript%3E", "", ""); code != http.StatusNotFound {
		t.Errorf("the audit's page of a name that is no designator answered %d", code)
	}
	// Each airline's page has the tab.
	_, _, ops := call(t, mux, "GET", "/ops/UA", "", "")
	if !strings.Contains(ops, `<a href="/audit/UA"`) {
		t.Error("the airline's page has no tab for the audit")
	}
}

// A decision that is open when its seat is released takes its default,
// and that is the autopilot's: the record says that the release closed
// it, and whom the world had asked. The tape says so too. Until 25
// December 2026 the tape said that the seat had answered.
func TestADecisionOpenAtTheReleaseIsTheAutopilots(t *testing.T) {
	reg := New(time.Minute)
	reg.Audit = NewAudit()
	_, token, _ := reg.Take("UA", "Avery")
	if err := reg.SetManual("UA", token, "crew", true); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 1)
	go func() {
		got <- reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "crew", Title: "UA1: the crew cannot fly it",
			Options: []Option{{Key: "cancel", Label: "cancel the flight"}, {Key: "reserves", Label: "bring in a standby crew"}}, Default: "cancel"})
	}()
	waitOpen(t, reg, "UA", 1)
	if err := reg.Release("UA", token); err != nil {
		t.Fatal(err)
	}
	if v := <-got; v != "cancel" {
		t.Fatalf("the decision took %q at the release", v)
	}
	var recs []AuditRecord
	for wait := time.Now().Add(5 * time.Second); len(recs) < 4; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(wait) {
			t.Fatalf("the audit has %d records, want 4", len(recs))
		}
		recs, _, _ = reg.Audit.Find(AuditFilter{})
	}
	last := recs[3]
	if recs[2].What != "release" || last.Act != ActDefault || last.Holder != Autopilot || last.Kind != Autopilot || last.Role != "" || last.Department != "crew" || last.Result != "cancel the flight" ||
		string(last.Detail) != `{"asked":"Avery","by":"release","chosen":"cancel","default":"cancel","id":"d000001","options":["cancel","reserves"]}` {
		t.Errorf("the record of the decision that the release closed: %+v %s", last, last.Detail)
	}
	tape := reg.Tape("UA")
	if text := tape[len(tape)-1].Text; text != "UA1: the crew cannot fly it → cancel the flight (release)" {
		t.Errorf("the tape says %q", text)
	}
}

// A holder that the world refuses in another holder's department is in
// the audit, with the refusal: the mode of a department, the size that it
// asks from, and an answer to a decision. A token of nobody leaves no
// record. Riley holds pricing, and Avery the other departments.
func TestAHolderRefusedInAnotherDepartmentIsInTheAudit(t *testing.T) {
	reg := New(time.Minute)
	reg.Audit = NewAudit()
	_, avery, _ := reg.Take("UA", "Avery")
	_, riley, err := reg.Give("UA", avery, "Riley", Model, "opus", []string{"pricing"})
	if err != nil {
		t.Fatal(err)
	}
	if err := reg.SetManual("UA", avery, "ops", true); err != nil {
		t.Fatal(err)
	}
	go reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "ops", Title: "UA1 will leave 95 minutes late", Size: 95, Options: []Option{{Key: "announce"}, {Key: "hold"}}})
	id := waitOpen(t, reg, "UA", 1)[0].ID
	before, _, _ := reg.Audit.Head()
	if before != 3 {
		t.Fatalf("the audit has %d records before the refusals, want 3", before)
	}
	why := "airline: another holder has this department: Avery holds ops, and Riley holds pricing"
	for i, try := range []func() error{
		func() error { return reg.SetManual("UA", riley, "ops", false) },
		func() error { return reg.SetAskFrom("UA", riley, "ops", 10) },
		func() error { return reg.Answer("UA", riley, id, "hold") },
	} {
		if err := try(); err == nil || err.Error() != why {
			t.Fatalf("the world did not refuse Riley in operations control: %v", err)
		}
		recs, _, _ := reg.Audit.Find(AuditFilter{Holder: "Riley"})
		want := []struct{ act, what string }{{ActDepartment, "autopilot"}, {ActDepartment, "ask from"}, {ActDecision, "UA1 will leave 95 minutes late"}}[i]
		if len(recs) != i+1 {
			t.Fatalf("after %d refusals the audit has %d records of Riley", i+1, len(recs))
		}
		if r := recs[i]; r.Act != want.act || r.What != want.what || r.Refused != why || r.Department != "ops" || r.Role != "r1" || r.Kind != Model || r.Before != "" || r.After != "" || r.Result != "" {
			t.Errorf("the record of refusal %d: %+v", i+1, r)
		}
	}
	// A token of nobody is refused, and nobody is in the audit for it.
	for _, try := range []func() error{
		func() error { return reg.SetManual("UA", "the token of nobody", "ops", false) },
		func() error { return reg.SetAskFrom("UA", "the token of nobody", "ops", 10) },
		func() error { return reg.Answer("UA", "the token of nobody", id, "hold") },
	} {
		if err := try(); err != ErrNotHeld {
			t.Errorf("a token of nobody was answered %v", err)
		}
	}
	if seq, _, _ := reg.Audit.Head(); seq != 6 {
		t.Errorf("the audit has %d records, want the 3 of the seat and the 3 refusals", seq)
	}
	// Riley gives the role back: that is a record of Riley's.
	if left, err := reg.LeaveRole("UA", riley); !left || err != nil {
		t.Fatalf("Riley did not give the role back: %v", err)
	}
	recs, _, _ := reg.Audit.Find(AuditFilter{Act: ActRole})
	if r := recs[len(recs)-1]; len(recs) != 2 || r.Seq != 7 || r.What != "give back" || r.Holder != "Riley" || r.Role != "r1" || r.Before != "pricing" || r.After != "" ||
		string(r.Detail) != `{"departments":["pricing"],"holder":"Riley","kind":"model","role":"r1"}` {
		t.Errorf("the record of the role that was given back: %+v %s", r, r.Detail)
	}
	if s, _ := reg.Seat("UA"); !s.Manual["ops"] || s.AskFrom["ops"] != 90 || len(reg.Inbox("UA")) != 1 {
		t.Errorf("a refused request changed the seat: %+v", s)
	}
}

// What a record of the audit takes, in memory and in the file. Run it
// with -v. The records are of 3 kinds in equal parts, as a day has them:
// a fare that a desk of the autopilot files, a holder's lever with its
// result, and a holder's answer to a decision. The figures are in
// docs/run-a-carrier.md. The test holds them to a bound: a record of
// these is less than 1,200 bytes in memory and less than 700 in the file.
func TestWhatARecordOfTheAuditTakes(t *testing.T) {
	const n = 30000
	path := filepath.Join(t.TempDir(), "state.json.audit")
	a := NewAudit()
	if err := a.Open(path); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	for i := 0; i < n; i += 3 {
		// Each record has words of its own, as the records of a day have:
		// a word that 2 records share is in memory once.
		flight, mult := fmt.Sprintf("UA%04d", i%9000), fmt.Sprintf("×%.2f", 0.5+float64(i%100)/100)
		move := map[string]any{"Carrier": "UA", "A": "DEN", "B": "ORD", "Mult": 0.5 + float64(i%100)/100, "Kind": "match", "Rival": "DL", "Why": "matched DL's cut to " + mult, "Proposal": false}
		a.Add(AuditRecord{Carrier: "UA", Holder: Autopilot, Kind: Autopilot, Department: "pricing", Act: ActLever, What: "fares", Detail: auditDetail(move),
			Before: "DEN-ORD ×1.00 over the filing, " + flight, After: "DEN-ORD " + mult + " over the filing", Result: "matched DL's cut to " + mult})
		a.Add(AuditRecord{Carrier: "UA", Holder: "Riley", Kind: Model, Model: "opus", Role: "r1", Department: "ops", Act: ActLever, What: "cancel",
			Detail: auditDetail(Action{Kind: "cancel", Flight: flight, Board: "ORD", Reason: "the crew is out of hours"}), Before: flight + " ORD-DEN scheduled, leaves 1043", After: flight + " ORD-DEN cancelled",
			Result: flight + " cancelled: ASM CNL to distribution, the airport told, the flight plan withdrawn"})
		a.Add(AuditRecord{Carrier: "UA", Holder: "Avery", Kind: Person, Role: SeatRole, Department: "ops", Act: ActDecision, What: flight + " ORD-DEN will leave 95 minutes late",
			Detail: auditDetail(map[string]any{"id": fmt.Sprintf("d%06d", i), "flight": flight, "board": "ORD", "options": []string{"announce", "hold"}, "default": "announce", "chosen": "hold", "by": "seat", "size": 95}),
			Result: "hold the announcement of " + flight})
	}
	took := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	a.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	inMemory := float64(after.HeapAlloc-before.HeapAlloc) / n
	inFile := float64(info.Size()) / n
	t.Logf("%d records: %.0f bytes each in memory, %.0f bytes each in the file, %.1f microseconds to write one", n, inMemory, inFile, float64(took.Microseconds())/n)
	if _, _, kept := a.Head(); kept != n {
		t.Fatalf("the audit has %d records in memory, want %d", kept, n)
	}
	if inMemory > 1200 || inFile > 700 || inFile < 300 || inMemory < 300 {
		t.Errorf("a record takes %.0f bytes in memory and %.0f in the file: over the bound of 1,200 and 700", inMemory, inFile)
	}
}
