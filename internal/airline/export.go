package airline

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// The export.
//
// A carrier's day leaves the world in forms that other tools read. Each
// set of the day is a table: the flights as the on-time record of the US
// Bureau of Transportation Statistics has them, the scorecard, its cost
// lines, the bookings by class and brand, the decisions, and the audit.
// Each is served as CSV and as JSON lines, for a carrier and a day, to
// the holder of the carrier's seat or of a role of it, and to the
// operator for each carrier. The world gives the tables of its own data
// (Exporter). The decisions and the audit are tables of the audit's
// records.

// Table is 1 set of a carrier's day: its columns, and a row of values
// for each record. A value is a string, a whole number, a float64, a
// bool, or nil for a cell that is empty.
type Table struct {
	Name    string
	Columns []string
	Rows    [][]any
}

// cell is a value as CSV has it.
func cell(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case bool:
		if x {
			return "1"
		}
		return "0"
	case json.RawMessage:
		return string(x)
	}
	return fmt.Sprint(v)
}

// notAFormula is a text as a cell of a CSV file that a spreadsheet opens.
// A spreadsheet reads a cell that begins with =, +, - or @ as a formula,
// and a formula can ask another program for data. A holder gives its own
// name, and the name is a cell of the audit. Such a text gets an
// apostrophe before it, which a spreadsheet shows as text. A number is
// not a text, and a number below 0 stays as it is. The JSON lines have
// the text as it was given.
func notAFormula(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r", rune(text[0])) {
		return "'" + text
	}
	return text
}

// WriteCSV writes a table as CSV: a line of the columns' names, and a
// line for each row. An empty cell is an empty field.
func (t *Table) WriteCSV(w io.Writer) error {
	cw := csv.NewWriter(w)
	if err := cw.Write(t.Columns); err != nil {
		return err
	}
	rec := make([]string, len(t.Columns))
	for _, row := range t.Rows {
		for i := range rec {
			rec[i] = ""
			if i < len(row) {
				rec[i] = cell(row[i])
				if text, ok := row[i].(string); ok {
					rec[i] = notAFormula(text)
				}
			}
		}
		if err := cw.Write(rec); err != nil {
			return err
		}
	}
	cw.Flush()
	return cw.Error()
}

// WriteJSONL writes a table as JSON lines: an object for each row, with
// the columns in their order. An empty cell is null.
func (t *Table) WriteJSONL(w io.Writer) error {
	bw := bufio.NewWriter(w)
	names := make([][]byte, len(t.Columns))
	for i, c := range t.Columns {
		names[i], _ = json.Marshal(c)
	}
	for _, row := range t.Rows {
		bw.WriteByte('{')
		for i := range t.Columns {
			if i > 0 {
				bw.WriteByte(',')
			}
			bw.Write(names[i])
			bw.WriteByte(':')
			var v any
			if i < len(row) {
				v = row[i]
			}
			b, err := json.Marshal(v)
			if err != nil {
				return err
			}
			bw.Write(b)
		}
		bw.WriteString("}\n")
	}
	return bw.Flush()
}

// Pack is a table as a world keeps it for a closed day: its JSON lines,
// compressed. Unpack gives the table back.
func (t *Table) Pack() (PackedTable, error) {
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err := t.WriteJSONL(z); err != nil {
		return PackedTable{}, err
	}
	if err := z.Close(); err != nil {
		return PackedTable{}, err
	}
	return PackedTable{Name: t.Name, Columns: t.Columns, Rows: len(t.Rows), Lines: buf.Bytes()}, nil
}

// PackedTable is a table kept small: the rows as compressed JSON lines.
type PackedTable struct {
	Name    string
	Columns []string
	Rows    int
	Lines   []byte
}

// Unpack reads a packed table back. A number comes back as it was
// written: a whole number as an int64, and another as a float64.
func (p PackedTable) Unpack() (*Table, error) {
	t := &Table{Name: p.Name, Columns: p.Columns, Rows: make([][]any, 0, p.Rows)}
	z, err := gzip.NewReader(bytes.NewReader(p.Lines))
	if err != nil {
		return nil, err
	}
	defer z.Close()
	sc := bufio.NewScanner(z)
	sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
	for sc.Scan() {
		var obj map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &obj); err != nil {
			return nil, err
		}
		row := make([]any, len(p.Columns))
		for i, c := range p.Columns {
			row[i] = unpackValue(obj[c])
		}
		t.Rows = append(t.Rows, row)
	}
	return t, sc.Err()
}

// unpackValue is a JSON value as a table has it.
func unpackValue(raw json.RawMessage) any {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	switch raw[0] {
	case '"':
		var s string
		json.Unmarshal(raw, &s) //nolint:errcheck
		return s
	case 't':
		return true
	case 'f':
		return false
	case '{', '[':
		return json.RawMessage(append([]byte(nil), raw...))
	}
	if n, err := strconv.ParseInt(string(raw), 10, 64); err == nil {
		return n
	}
	f, _ := strconv.ParseFloat(string(raw), 64)
	return f
}

// ExportSet says what 1 set of the export is.
type ExportSet struct {
	Name  string `json:"name"`
	About string `json:"about"`
}

// ExportSets are the sets of a carrier's day, in the order a reader is
// shown them.
var ExportSets = []ExportSet{
	{"flights", "each flight of the day, in the columns of the on-time record of the US Bureau of Transportation Statistics (Reporting Carrier On-Time Performance): the dates, the carrier, the tail, the flight number, origin and destination, the scheduled times and the times on the day in the local time of each airport, the delays in minutes, taxi out and in, wheels off and on, cancelled with its code, diverted, and the 5 causes of delay. A column that the world cannot fill is empty"},
	{"scorecard", "the carrier's scorecard of the day in 1 row: flights, flown, cancelled, on time, delay minutes, passengers, seats, revenue, cost and profit in cents, and the counts of the day"},
	{"costs", "the cost lines of the scorecard, 1 row for each line, in cents: they sum to the scorecard's cost"},
	{"bookings", "the bookings of each flight: 1 row for the flight with its passengers, its seats and its fares in cents, 1 row for each class with its passengers, and 1 row for each brand with its passengers and the leg's part of their fares in cents"},
	{"decisions", "each decision of the day that a holder answered or that took its default: its department, title, options, default, the option chosen, by whom and when"},
	{"audit", "each record of the audit of the day: who changed what, the value before and after, the result or the refusal, and the hashes of the chain"},
}

// exportSet finds a set by its name.
func exportSet(name string) (ExportSet, bool) {
	for _, s := range ExportSets {
		if s.Name == name {
			return s, true
		}
	}
	return ExportSet{}, false
}

// ExportDays says which days of a carrier a world can export.
type ExportDays struct {
	// Day is the day that the world flies, from 0 as /world.json counts,
	// and Date its date. Closed is the closed days that the world still
	// keeps, the newest first, and KeepDays how many it keeps.
	Day      int64   `json:"day"`
	Date     string  `json:"date,omitempty"`
	Closed   []int64 `json:"closed"`
	KeepDays int     `json:"kept_days"`
	// Bytes is the memory that the closed days of this carrier take.
	Bytes int `json:"kept_bytes"`
}

// Exporter is the optional half of World that gives a carrier's day as
// tables. Export gives 1 set of the world's own: flights, scorecard,
// costs or bookings. day is the day wanted, and below 0 it is the day
// that the world flies.
type Exporter interface {
	ExportDays(carrier string) (ExportDays, bool)
	Export(carrier, set string, day int64) (*Table, error)
}

// decisionsTable is the decisions of a carrier's day, from the audit.
func decisionsTable(recs []AuditRecord) *Table {
	t := &Table{Name: "decisions", Columns: []string{"seq", "day", "minute", "at", "carrier", "department", "id", "flight", "board", "title", "options", "default", "chosen", "by",
		"holder", "kind", "role", "asked", "size", "result"}}
	for _, r := range recs {
		if r.Act != ActDecision && r.Act != ActDefault {
			continue
		}
		var d struct {
			ID      string   `json:"id"`
			Flight  string   `json:"flight"`
			Board   string   `json:"board"`
			Options []string `json:"options"`
			Default string   `json:"default"`
			Chosen  string   `json:"chosen"`
			By      string   `json:"by"`
			Asked   string   `json:"asked"`
			Size    int      `json:"size"`
		}
		json.Unmarshal(r.Detail, &d) //nolint:errcheck
		var size any
		if d.Size > 0 {
			size = d.Size
		}
		t.Rows = append(t.Rows, []any{r.Seq, r.Day, r.Minute, r.At, r.Carrier, r.Department, d.ID, d.Flight, d.Board, r.What, strings.Join(d.Options, "|"), d.Default, d.Chosen, d.By,
			r.Holder, r.Kind, r.Role, d.Asked, size, r.Result})
	}
	return t
}

// auditTable is the audit's records of a carrier's day.
func auditTable(recs []AuditRecord) *Table {
	t := &Table{Name: "audit", Columns: []string{"seq", "day", "minute", "at", "carrier", "holder", "kind", "model", "role", "department", "act", "what", "detail", "before", "after",
		"result", "refused", "prev", "hash"}}
	for _, r := range recs {
		var detail any
		if len(r.Detail) > 0 {
			detail = r.Detail
		}
		t.Rows = append(t.Rows, []any{r.Seq, r.Day, r.Minute, r.At, r.Carrier, r.Holder, r.Kind, r.Model, r.Role, r.Department, r.Act, r.What, detail, r.Before, r.After, r.Result, r.Refused, r.Prev, r.Hash})
	}
	return t
}

func (s *Server) exportRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /carrier/{carrier}/export", s.exportIndex)
	mux.HandleFunc("GET /carrier/{carrier}/export/{file}", s.exportFile)
}

// mayExport says whether a request may have a carrier's export: it has
// the token of the seat or of a role of it, or the operator's secret.
func (s *Server) mayExport(w http.ResponseWriter, r *http.Request, code string) bool {
	if _, _, ok := s.Reg.Holder(code, s.token(r)); ok {
		return true
	}
	if s.Operator != nil && s.Operator(r) {
		return true
	}
	fail(w, http.StatusForbidden, fmt.Errorf("the export of %s needs the token of its seat or of a role of it, in X-Seat-Token, or the operator's key, in X-Skyd-Secret", code))
	return false
}

// exportDay reads the day that a request wants: the day that the world
// flies when it names none.
func exportDay(r *http.Request) (int64, error) {
	v := strings.TrimSpace(r.URL.Query().Get("day"))
	if v == "" {
		return -1, nil
	}
	day, err := strconv.ParseInt(v, 10, 64)
	if err != nil || day < 0 {
		return 0, fmt.Errorf("airline: %q is not a day of the world: days count from 0, as /world.json counts them", v)
	}
	return day, nil
}

// exportIndex is GET /carrier/{carrier}/export: the sets, the forms and
// the days that can be exported.
func (s *Server) exportIndex(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	if !s.mayExport(w, r, code) {
		return
	}
	ex, ok := s.view().(Exporter)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("this world has no export"))
		return
	}
	days, ok := ex.ExportDays(code)
	if !ok {
		fail(w, http.StatusNotFound, fmt.Errorf("no carrier %s on this machine", code))
		return
	}
	writeJSON(w, map[string]any{"carrier": code, "sets": ExportSets, "formats": []string{"csv", "jsonl"}, "days": days,
		"path": "/carrier/" + code + "/export/{set}.{format}?day={day}",
		"note": "day is a day of the world, from 0 as /world.json counts: the day that the world flies when it is not given, or a closed day that the world still keeps. Money is in US cents. Times of the flights are local to each airport, as HHMM."})
}

// exportTable is 1 set of a carrier's day.
func (s *Server) exportTable(code, set string, day int64) (*Table, int64, error) {
	ex, ok := s.view().(Exporter)
	if !ok {
		return nil, 0, fmt.Errorf("this world has no export")
	}
	days, ok := ex.ExportDays(code)
	if !ok {
		return nil, 0, fmt.Errorf("no carrier %s on this machine", code)
	}
	if day < 0 {
		day = days.Day
	}
	kept := day == days.Day
	for _, d := range days.Closed {
		kept = kept || d == day
	}
	if !kept {
		return nil, day, fmt.Errorf("the world does not have day %d of %s: it flies day %d and keeps %d closed days before it", day, code, days.Day, days.KeepDays)
	}
	switch set {
	case "decisions", "audit":
		if s.Reg.Audit == nil {
			return nil, day, fmt.Errorf("this world keeps no audit")
		}
		recs := s.Reg.Audit.Day(code, day)
		if set == "decisions" {
			return decisionsTable(recs), day, nil
		}
		return auditTable(recs), day, nil
	}
	t, err := ex.Export(code, set, day)
	return t, day, err
}

// exportFile is GET /carrier/{carrier}/export/{set}.{csv|jsonl}: 1 set of
// a carrier's day.
func (s *Server) exportFile(w http.ResponseWriter, r *http.Request) {
	if s.forwarded(w, r) {
		return
	}
	code := strings.ToUpper(r.PathValue("carrier"))
	if !s.mayExport(w, r, code) {
		return
	}
	name, format, _ := strings.Cut(r.PathValue("file"), ".")
	if _, ok := exportSet(name); !ok || (format != "csv" && format != "jsonl") {
		var names []string
		for _, e := range ExportSets {
			names = append(names, e.Name)
		}
		fail(w, http.StatusNotFound, fmt.Errorf("no export %q: the sets are %s, each as .csv or as .jsonl", r.PathValue("file"), strings.Join(names, ", ")))
		return
	}
	day, err := exportDay(r)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	t, day, err := s.exportTable(code, name, day)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	w.Header().Set("X-Export-Rows", strconv.Itoa(len(t.Rows)))
	w.Header().Set("X-Export-Day", strconv.FormatInt(day, 10))
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-day%d-%s.%s"`, code, day, name, format))
	if format == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		t.WriteCSV(w) //nolint:errcheck
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	t.WriteJSONL(w) //nolint:errcheck
}
