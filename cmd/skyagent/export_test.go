package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
)

// flightsWorld is a world that exports 3 flights of a carrier for the day
// 2 that it flies, and 1 for the closed day 1.
type flightsWorld struct{ leverWorld }

func (w *flightsWorld) ExportDays(carrier string) (airline.ExportDays, bool) {
	return airline.ExportDays{Day: 2, Date: "2026-11-26", Closed: []int64{1}, KeepDays: 2, Bytes: 4096}, carrier == "UA"
}

func (w *flightsWorld) Export(carrier, set string, day int64) (*airline.Table, error) {
	if set != "flights" {
		return nil, fmt.Errorf("no %s in this world", set)
	}
	t := &airline.Table{Name: "flights", Columns: []string{"FlightDate", "Flight_Number_Reporting_Airline", "Origin", "DepDelay", "CancellationCode"}}
	t.Rows = [][]any{{"2026-11-26", "1", "ORD", 0, nil}}
	if day == 2 {
		t.Rows = append(t.Rows, []any{"2026-11-26", "2", "DEN", 50, nil}, []any{"2026-11-26", "4", "ORD", nil, "B"})
	}
	return t, nil
}

// The export through the tools, on the world's own server. A model with
// a seat asks for the flights of its carrier's day: the answer has the
// address of the file, its columns, how many rows it has and the first
// rows. The day is the day that the world flies, which is the tools' day
// 3, or the closed day 2. The whole file goes to a file on the tools'
// machine when the model names one, and to the model's shell over the
// tools' own HTTP address. A model with no seat is refused.
func TestTheExportThroughTheTools(t *testing.T) {
	reg := airline.New(time.Minute)
	mux := http.NewServeMux()
	(&airline.Server{Reg: reg, World: &flightsWorld{}}).Routes(mux)
	world := httptest.NewServer(mux)
	defer world.Close()
	dir := filepath.Join(t.TempDir(), "exports")
	st := &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, model: "opus", exportDir: dir}
	tools, sess, ctx := listTools(t, st)
	m := model{t, sess, ctx}
	if _, refused := m.call("export", map[string]any{"carrier": "UA", "set": "flights"}); !strings.Contains(refused, "needs the token of its seat") {
		t.Errorf("a model with no seat was given the export: %q", refused)
	}
	m.ok("take_seat", map[string]any{"carrier": "UA", "holder": "the model"})

	out := m.ok("export", map[string]any{"set": "flights"})
	rows, _ := out["rows"].([]any)
	if out["url"] != world.URL+"/carrier/UA/export/flights.csv" || out["world_day"] != 3.0 || out["row_count"] != 3.0 || out["format"] != "csv" || len(rows) != 3 ||
		!reflect.DeepEqual(out["columns"], []any{"FlightDate", "Flight_Number_Reporting_Airline", "Origin", "DepDelay", "CancellationCode"}) ||
		// 4 lines of CSV: the header and the 3 flights.
		out["bytes"] != float64(len("FlightDate,Flight_Number_Reporting_Airline,Origin,DepDelay,CancellationCode\n2026-11-26,1,ORD,0,\n2026-11-26,2,DEN,50,\n2026-11-26,4,ORD,,B\n")) {
		t.Fatalf("the export tool answered %v", out)
	}
	// A row of CSV has the cells that are filled, by column.
	if !reflect.DeepEqual(rows[2], map[string]any{"FlightDate": "2026-11-26", "Flight_Number_Reporting_Airline": "4", "Origin": "ORD", "CancellationCode": "B"}) {
		t.Errorf("the third row of the answer: %v", rows[2])
	}
	if needs, _ := out["needs"].(string); !strings.Contains(needs, "X-Seat-Token") || !strings.Contains(out["money_unit"].(string), "cents") {
		t.Errorf("the answer does not say what the address needs, or the unit of its money: %v", out)
	}
	// The closed day, as JSON lines, and 1 row of it.
	out = m.ok("export", map[string]any{"set": "flights", "format": "jsonl", "world_day": 2, "rows": 1})
	rows, _ = out["rows"].([]any)
	if out["url"] != world.URL+"/carrier/UA/export/flights.jsonl?day=1" || out["world_day"] != 2.0 || out["row_count"] != 1.0 || len(rows) != 1 ||
		!reflect.DeepEqual(rows[0], map[string]any{"FlightDate": "2026-11-26", "Flight_Number_Reporting_Airline": "1", "Origin": "ORD", "DepDelay": 0.0, "CancellationCode": nil}) ||
		!reflect.DeepEqual(out["columns"], []any{"FlightDate", "Flight_Number_Reporting_Airline", "Origin", "DepDelay", "CancellationCode"}) {
		t.Errorf("the export of the closed day as JSON lines: %v", out)
	}
	out = m.ok("export", map[string]any{"set": "flights", "rows": 2})
	if rows, _ = out["rows"].([]any); len(rows) != 2 || out["row_count"] != 3.0 {
		t.Errorf("with rows 2 the tool gives %d rows of %v", len(rows), out["row_count"])
	}
	// The whole file, on the machine of the tools: under the name that
	// the model gives, in the tools' directory for exports.
	file := filepath.Join(dir, "ua-flights.csv")
	out = m.ok("export", map[string]any{"set": "flights", "save": "ua-flights.csv"})
	b, err := os.ReadFile(file)
	if err != nil || out["saved"] != file || string(b) != "FlightDate,Flight_Number_Reporting_Airline,Origin,DepDelay,CancellationCode\n2026-11-26,1,ORD,0,\n2026-11-26,2,DEN,50,\n2026-11-26,4,ORD,,B\n" {
		t.Errorf("the file that the tool saved: %q %v, at %v", b, err, out["saved"])
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the saved file's mode: %v %v", info, err)
	}
	// A model names a file, and no place on the machine.
	outside := filepath.Join(t.TempDir(), "elsewhere.csv")
	for _, name := range []string{outside, "../elsewhere.csv", "sub/flights.csv", ".profile", " ", `a\b.csv`} {
		if _, refused := m.call("export", map[string]any{"set": "flights", "save": name}); !strings.Contains(refused, "with no directory") && name != " " {
			t.Errorf("the tool took %q for a name to save under: %q", name, refused)
		}
	}
	if _, err := os.Stat(outside); err == nil {
		t.Error("the tool wrote a file outside its directory for exports")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("the directory for exports has %d files, want the 1 that was saved", len(entries))
	}
	// With no set: what there is, with the days as the tools count them.
	out = m.ok("export", nil)
	days, _ := out["days"].(map[string]any)
	if sets, _ := out["sets"].([]any); len(sets) != 6 || days["world_day"] != 3.0 || !reflect.DeepEqual(days["closed_world_days"], []any{2.0}) || days["kept_days"] != 2.0 || days["kept_bytes"] != 4096.0 || days["day"] != nil || days["closed"] != nil {
		t.Errorf("the export tool with no set: %v", out)
	}
	// What the world refuses comes back as the tool's refusal.
	for args, want := range map[string]string{"scorecard": "no scorecard in this world", "weather": "the sets are flights, scorecard"} {
		if _, refused := m.call("export", map[string]any{"set": args}); !strings.Contains(refused, want) {
			t.Errorf("the export of %s was refused with %q, want %q", args, refused, want)
		}
	}
	if _, refused := m.call("export", map[string]any{"set": "flights", "format": "xml"}); !strings.Contains(refused, "csv or jsonl") {
		t.Errorf("an export as xml: %q", refused)
	}
	if _, refused := m.call("export", map[string]any{"set": "flights", "world_day": 9}); !strings.Contains(refused, "the world does not have day 8 of UA") {
		t.Errorf("an export of a day that the world does not have: %q", refused)
	}

	// The same file for a model that has a shell: the tools' own address
	// gives it, and the token stays in the tools.
	h, stop, err := toolsOverHTTP(context.Background(), st)
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	served := httptest.NewServer(h)
	defer served.Close()
	read := func(path string) (int, string) {
		resp, err := http.Get(served.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := read("/export/ua/flights.csv"); code != 200 || body != string(b) {
		t.Errorf("GET /export/ua/flights.csv on the tools' address: %d %q", code, body)
	}
	if code, body := read("/export/UA/flights.jsonl?world_day=2"); code != 200 || body != `{"FlightDate":"2026-11-26","Flight_Number_Reporting_Airline":"1","Origin":"ORD","DepDelay":0,"CancellationCode":null}`+"\n" {
		t.Errorf("the closed day on the tools' address: %d %q", code, body)
	}
	if code, body := read("/export/UA/weather.csv"); code != http.StatusBadRequest || !strings.Contains(body, "the sets are flights") {
		t.Errorf("a set that is not there, on the tools' address: %d %q", code, body)
	}
	if code, body := read("/"); code != 200 || !strings.Contains(body, "GET  /export/<carrier>/<set>.<csv|jsonl>?world_day=N") {
		t.Errorf("the tools' address does not say that it has the export: %q", body)
	}

	// What a model reads about the export before it uses it.
	for _, w := range []string{"- flights: each flight of the day, in the columns of the on-time record", "- bookings:", "- audit:", "X-Seat-Token", "give save a file name", "/export/<carrier>/<set>.<format>",
		"Money is in US cents", "local to each airport, as HHMM", "CancellationCode (A the carrier, B weather, C the National Aviation System)", "they sum to ArrDelay", "kept_days closed days", "it is world_day less 1",
		"the DepDelayMinutes over 15 of the flights that left sum to its delay_min"} {
		if !strings.Contains(tools["export"], w) {
			t.Errorf("the export tool does not say %q", w)
		}
	}
}
