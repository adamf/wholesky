package airline

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

// A table is written as CSV and as JSON lines, and a table that is packed
// comes back as it was. The table has each kind of value: a word, a word
// that CSV must put in quotes, a whole number, a number with a fraction,
// yes and no, an empty cell, and the JSON of a detail.
func TestATableAsCSVAndAsJSONLines(t *testing.T) {
	tab := &Table{Name: "things", Columns: []string{"flight", "note", "minutes", "share", "cancelled", "code", "detail"}, Rows: [][]any{
		{"UA0117", `late, "very"`, 95, 0.25, false, nil, json.RawMessage(`{"kind":"cancel"}`)},
		{"UA0002", "", int64(-3), 1.0, true, "B", nil},
		{"UA0003"},
	}}
	var out bytes.Buffer
	if err := tab.WriteCSV(&out); err != nil {
		t.Fatal(err)
	}
	want := "flight,note,minutes,share,cancelled,code,detail\n" +
		`UA0117,"late, ""very""",95,0.25,0,,"{""kind"":""cancel""}"` + "\n" +
		"UA0002,,-3,1,1,B,\n" +
		"UA0003,,,,,,\n"
	if out.String() != want {
		t.Errorf("the table as CSV is\n%s\nwant\n%s", out.String(), want)
	}
	recs, err := csv.NewReader(&out).ReadAll()
	if err != nil || len(recs) != 4 || recs[1][1] != `late, "very"` || recs[1][6] != `{"kind":"cancel"}` {
		t.Errorf("the CSV read back: %v %v", recs, err)
	}
	out.Reset()
	if err := tab.WriteJSONL(&out); err != nil {
		t.Fatal(err)
	}
	want = `{"flight":"UA0117","note":"late, \"very\"","minutes":95,"share":0.25,"cancelled":false,"code":null,"detail":{"kind":"cancel"}}` + "\n" +
		`{"flight":"UA0002","note":"","minutes":-3,"share":1,"cancelled":true,"code":"B","detail":null}` + "\n" +
		`{"flight":"UA0003","note":null,"minutes":null,"share":null,"cancelled":null,"code":null,"detail":null}` + "\n"
	if out.String() != want {
		t.Errorf("the table as JSON lines is\n%s\nwant\n%s", out.String(), want)
	}
	packed, err := tab.Pack()
	if err != nil || packed.Rows != 3 || packed.Name != "things" || len(packed.Lines) == 0 {
		t.Fatalf("the packed table: %+v %v", packed, err)
	}
	back, err := packed.Unpack()
	if err != nil {
		t.Fatal(err)
	}
	// A whole number comes back as a whole number, also one that was
	// written from a float64 with no fraction.
	wantRows := [][]any{
		{"UA0117", `late, "very"`, int64(95), 0.25, false, nil, json.RawMessage(`{"kind":"cancel"}`)},
		{"UA0002", "", int64(-3), int64(1), true, "B", nil},
		{"UA0003", nil, nil, nil, nil, nil, nil},
	}
	if !reflect.DeepEqual(back.Rows, wantRows) || !reflect.DeepEqual(back.Columns, tab.Columns) || back.Name != "things" {
		t.Errorf("the table that was packed comes back as %v", back.Rows)
	}
	// The table that comes back is written as the first was.
	var again bytes.Buffer
	back.WriteJSONL(&again) //nolint:errcheck
	if again.String() != want {
		t.Errorf("the table that was packed is written as\n%s", again.String())
	}
}

// dayWorld is a world that exports 1 table of 2 rows for a carrier, of
// the day 5 that it flies and of the closed day 4.
type dayWorld struct{ actWorld }

func (w *dayWorld) ExportDays(carrier string) (ExportDays, bool) {
	if carrier != "UA" {
		return ExportDays{}, false
	}
	return ExportDays{Day: 5, Date: "2026-11-26", Closed: []int64{4}, KeepDays: 1, Bytes: 1234}, true
}

func (w *dayWorld) Export(carrier, set string, day int64) (*Table, error) {
	if set == "bookings" {
		return nil, fmt.Errorf("the world has no bookings")
	}
	return &Table{Name: set, Columns: []string{"day", "set", "flight"}, Rows: [][]any{{day, set, "UA0001"}, {day, set, "UA0002"}}}, nil
}

// The export's routes. A set of a carrier's day is given to the holder
// of the carrier's seat, to the holder of a role of it and to the
// operator, and to nobody else. The day is the day that the world flies
// when the request names none, and a closed day that the world keeps.
// The decisions and the audit are the audit's records of the carrier and
// the day.
func TestTheExportsRoutes(t *testing.T) {
	reg := New(time.Minute)
	clock := &stepClock{wall: time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)}
	reg.Audit = NewAudit()
	reg.Audit.Clock, reg.Audit.Now, reg.Audit.KeepDays = clock.world, clock.now, 1
	mux := http.NewServeMux()
	(&Server{Reg: reg, World: &dayWorld{}, Operator: func(r *http.Request) bool { return r.Header.Get("X-Skyd-Secret") == "the key" }}).Routes(mux)
	get := func(path, token, key string) (int, string, http.Header) {
		req := httptest.NewRequest("GET", path, nil)
		if token != "" {
			req.Header.Set("X-Seat-Token", token)
		}
		if key != "" {
			req.Header.Set("X-Skyd-Secret", key)
		}
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String(), rec.Header()
	}
	// Day 4: the seat is taken, pricing is given, and a decision of
	// operations control takes its default. Day 5: the role's holder
	// answers a decision of pricing.
	clock.set(4, 600)
	_, avery, _ := reg.Take("UA", "Avery")
	_, riley, _ := reg.Give("UA", avery, "Riley", Model, "opus", []string{"pricing"})
	reg.SetManual("UA", avery, "ops", true)     //nolint:errcheck
	reg.SetManual("UA", riley, "pricing", true) //nolint:errcheck
	clock.set(4, 700)
	reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "ops", Flight: "UA0117", Board: "ORD", Title: "UA117 will leave 95 minutes late", Size: 95, Deadline: time.Now().Add(20 * time.Millisecond),
		Options: []Option{{Key: "announce", Label: "announce the delay"}, {Key: "hold", Label: "hold the announcement"}}, Default: "announce"})
	clock.set(5, 30)
	done := make(chan string, 1)
	go func() {
		done <- reg.Ask(context.Background(), Decision{Carrier: "UA", Department: "pricing", Title: "DL has cut ORD-DEN fares", Options: []Option{{Key: "desk", Label: "match"}, {Key: "hold", Label: "hold your fares"}}, Default: "desk"})
	}()
	id := waitOpen(t, reg, "UA", 1)[0].ID
	if err := reg.Answer("UA", riley, id, "hold"); err != nil {
		t.Fatal(err)
	}
	<-done
	_, sam, _ := reg.Take("DL", "Sam")

	// Who may have it.
	for name, c := range map[string]struct {
		path, token, key string
		want             int
	}{
		"nobody":                           {"/carrier/UA/export/flights.csv", "", "", 403},
		"a token of nobody":                {"/carrier/UA/export/flights.csv", "a guess", "", 403},
		"the seat of another carrier":      {"/carrier/UA/export/flights.csv", sam, "", 403},
		"a wrong key":                      {"/carrier/UA/export/flights.csv", "", "a guess", 403},
		"the seat's holder":                {"/carrier/UA/export/flights.csv", avery, "", 200},
		"the holder of a role":             {"/carrier/UA/export/flights.csv", riley, "", 200},
		"the operator":                     {"/carrier/UA/export/flights.csv", "", "the key", 200},
		"the operator, a carrier not held": {"/carrier/UA/export", "", "the key", 200},
		"nobody, the index":                {"/carrier/UA/export", "", "", 403},
		"the audit, nobody":                {"/carrier/UA/export/audit.csv", "", "", 403},
		"a carrier that is not here":       {"/carrier/DL/export/flights.csv", sam, "", 404},
		"the index of a carrier not here":  {"/carrier/DL/export", sam, "", 404},
	} {
		if code, body, _ := get(c.path, c.token, c.key); code != c.want {
			t.Errorf("%s asks for %s: %d %s, want %d", name, c.path, code, strings.TrimSpace(body), c.want)
		}
	}

	// The day, the form and the name of the file.
	code, body, head := get("/carrier/ua/export/flights.csv", avery, "")
	if code != 200 || body != "day,set,flight\n5,flights,UA0001\n5,flights,UA0002\n" || head.Get("X-Export-Rows") != "2" || head.Get("X-Export-Day") != "5" ||
		head.Get("Content-Type") != "text/csv; charset=utf-8" || head.Get("Content-Disposition") != `attachment; filename="UA-day5-flights.csv"` {
		t.Errorf("flights.csv of the day that the world flies: %d %q %v", code, body, head)
	}
	code, body, head = get("/carrier/UA/export/costs.jsonl?day=4", avery, "")
	if code != 200 || body != `{"day":4,"set":"costs","flight":"UA0001"}`+"\n"+`{"day":4,"set":"costs","flight":"UA0002"}`+"\n" || head.Get("X-Export-Day") != "4" || head.Get("Content-Type") != "application/x-ndjson" {
		t.Errorf("costs.jsonl of the closed day: %d %q %v", code, body, head)
	}
	for path, want := range map[string]int{
		"/carrier/UA/export/flights.csv?day=5":  200,
		"/carrier/UA/export/flights.csv?day=3":  404, // a day that the world let go of
		"/carrier/UA/export/flights.csv?day=6":  404, // a day that is to come
		"/carrier/UA/export/audit.csv?day=3":    404,
		"/carrier/UA/export/flights.csv?day=-1": 400,
		"/carrier/UA/export/flights.csv?day=x":  400,
		"/carrier/UA/export/flights.xml":        404,
		"/carrier/UA/export/flights":            404,
		"/carrier/UA/export/weather.csv":        404,
		"/carrier/UA/export/bookings.csv":       404, // the world's own refusal
	} {
		if code, body, _ := get(path, avery, ""); code != want {
			t.Errorf("GET %s: %d %s, want %d", path, code, strings.TrimSpace(body), want)
		}
	}
	if _, body, _ := get("/carrier/UA/export/flights.csv?day=3", avery, ""); !strings.Contains(body, "the world does not have day 3 of UA: it flies day 5 and keeps 1 closed days before it") {
		t.Errorf("a day that the world let go of is refused with %s", body)
	}

	// The decisions of each day, from the audit.
	_, body, _ = get("/carrier/UA/export/decisions.csv?day=4", avery, "")
	recs, _ := csv.NewReader(strings.NewReader(body)).ReadAll()
	wantCols := "seq,day,minute,at,carrier,department,id,flight,board,title,options,default,chosen,by,holder,kind,role,asked,size,result"
	if len(recs) != 2 || strings.Join(recs[0], ",") != wantCols {
		t.Fatalf("the decisions of day 4: %q", body)
	}
	if got := strings.Join(recs[1], ","); got != "5,4,700,2026-12-25T09:00:02Z,UA,ops,d000001,UA0117,ORD,UA117 will leave 95 minutes late,announce|hold,announce,announce,deadline,autopilot,autopilot,,Avery,95,announce the delay" {
		t.Errorf("the decision of day 4 that took its default: %s", got)
	}
	_, body, _ = get("/carrier/UA/export/decisions.jsonl", riley, "")
	var d map[string]any
	if err := json.Unmarshal([]byte(strings.TrimSpace(body)), &d); err != nil || d["day"] != 5.0 || d["minute"] != 30.0 || d["department"] != "pricing" || d["chosen"] != "hold" || d["by"] != "seat" ||
		d["holder"] != "Riley" || d["kind"] != "model" || d["role"] != "r1" || d["result"] != "hold your fares" || d["size"] != nil || d["options"] != "desk|hold" || d["flight"] != "" {
		t.Errorf("the decision of day 5 that Riley answered: %s %v", body, err)
	}
	// The audit of a day is the records of the carrier and the day: the
	// 4 of day 4 and the 1 of day 5, and not the record of Delta's seat.
	_, body, head = get("/carrier/UA/export/audit.jsonl?day=4", "", "the key")
	lines := strings.Split(strings.TrimSpace(body), "\n")
	var last AuditRecord
	if len(lines) != 5 || head.Get("X-Export-Rows") != "5" || json.Unmarshal([]byte(lines[4]), &last) != nil || last.Act != ActDefault || last.Seq != 5 || last.Hash != last.sum() || string(last.Detail) == "" {
		t.Errorf("the audit of day 4 has %d lines, and its last is %+v", len(lines), last)
	}
	_, body, _ = get("/carrier/UA/export/audit.csv", avery, "")
	recs, _ = csv.NewReader(strings.NewReader(body)).ReadAll()
	if len(recs) != 2 || recs[0][12] != "detail" || recs[1][0] != "6" || recs[1][10] != "decision" || !strings.HasPrefix(recs[1][12], `{"by":"seat","chosen":"hold"`) || len(recs[1][18]) != 64 {
		t.Errorf("the audit of day 5 as CSV: %q", body)
	}

	// The index says what there is.
	code, body, _ = get("/carrier/UA/export", riley, "")
	var index struct {
		Carrier string      `json:"carrier"`
		Sets    []ExportSet `json:"sets"`
		Formats []string    `json:"formats"`
		Days    ExportDays  `json:"days"`
		Path    string      `json:"path"`
	}
	if json.Unmarshal([]byte(body), &index) != nil || code != 200 || index.Carrier != "UA" || len(index.Sets) != 6 || index.Sets[0].Name != "flights" || index.Sets[5].Name != "audit" ||
		!reflect.DeepEqual(index.Formats, []string{"csv", "jsonl"}) || !reflect.DeepEqual(index.Days, ExportDays{Day: 5, Date: "2026-11-26", Closed: []int64{4}, KeepDays: 1, Bytes: 1234}) ||
		index.Path != "/carrier/UA/export/{set}.{format}?day={day}" {
		t.Errorf("the index of the export: %d %s", code, body)
	}
	// A world with no export says so.
	bare := http.NewServeMux()
	(&Server{Reg: reg, World: &actWorld{}}).Routes(bare)
	for _, path := range []string{"/carrier/UA/export", "/carrier/UA/export/flights.csv"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("X-Seat-Token", avery)
		rec := httptest.NewRecorder()
		bare.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), "this world has no export") {
			t.Errorf("GET %s on a world with no export: %d %s", path, rec.Code, rec.Body.String())
		}
	}
}

// The airline's page has the day as data: a button for each set and
// form, which asks for the file with the token in a header.
func TestTheAirlinesPageHasTheExport(t *testing.T) {
	mux := http.NewServeMux()
	(&Server{}).Routes(mux)
	_, _, ops := call(t, mux, "GET", "/ops/UA", "", "")
	for _, want := range []string{`<select id="expday">`, `fetch("/carrier/"+CODE+"/export",{headers:{"X-Seat-Token":token}})`, `class='exp' data-f='"+esc(s.name)+".csv'`,
		`path="/carrier/"+CODE+"/export/"+file+"?day="+encodeURIComponent(day)`, `a.download=CODE+"-day"+day+"-"+file`, `flights(); exportsLoad();`} {
		if !strings.Contains(ops, want) {
			t.Errorf("the airline's page lacks %q", want)
		}
	}
	// The token is in a header, and in no address that the page makes.
	if strings.Contains(ops, `?token=`) || strings.Contains(ops, `&token=`) {
		t.Error("the airline's page puts a token in an address")
	}
}
