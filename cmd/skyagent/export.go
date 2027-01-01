package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
)

// The export tool: a carrier's day in forms that other tools read.

type exportArgs struct {
	Carrier  string `json:"carrier,omitempty" jsonschema:"two-letter carrier code; the seat's own when omitted"`
	Set      string `json:"set,omitempty" jsonschema:"flights, scorecard, costs, bookings, decisions or audit. With no set the answer lists the sets and the days that the world has"`
	Format   string `json:"format,omitempty" jsonschema:"csv or jsonl; csv when not given"`
	WorldDay int    `json:"world_day,omitempty" jsonschema:"the day of the world, from 1 as the world tool gives world_day: the day that the world flies when not given, or a closed day that the world still keeps"`
	Rows     int    `json:"rows,omitempty" jsonschema:"how many of the first rows to give, 5 when not given, 50 at most"`
	Save     string `json:"save,omitempty" jsonschema:"a name for a file, with no directory: the tools write the whole export under that name in their own directory for exports, and the answer has the path"`
}

func exportText() string {
	var b strings.Builder
	b.WriteString("A carrier's day as data that other tools read, as CSV or as JSON lines. Each set is 1 table of a carrier and a day:")
	for _, s := range airline.ExportSets {
		fmt.Fprintf(&b, "\n- %s: %s.", s.Name, s.About)
	}
	b.WriteString("\nThe answer has the address of the file (url), which needs the seat's token in the header X-Seat-Token, or the operator's key in X-Skyd-Secret: the token stays in these tools, so give save a file name to have the whole export written on the machine of these tools, in their directory for exports (the answer has the path under saved), or read it through the tools' own HTTP address when they are served with -http, at /export/<carrier>/<set>.<format>. It also has the columns, row_count, bytes and the first rows as objects (rows: 5 when not given). Money is in US cents. The times of the flights are local to each airport, as HHMM, and the delays are minutes. In flights an empty cell is a fact that the world does not have, or a time that has not come: a flight that has not left has no DepTime, and a cancelled flight has Cancelled 1 and its CancellationCode (A the carrier, B weather, C the National Aviation System). CarrierDelay, WeatherDelay, NASDelay, SecurityDelay and LateAircraftDelay are filled for a flight that is at its gate 15 minutes late or more, and they sum to ArrDelay. world_day names the day: with none it is the day that the world flies, as it stands now, and a closed day is as it was when it closed. Inside a file the column day counts from 0, as the world's own routes count: it is world_day less 1. The world keeps kept_days closed days: the answer with no set lists them. What you can do with it: give the file to a program of your own, compare 2 days of your carrier, and check a figure of the scorecard against the flights that make it: the rows of flights are the scorecard's flights, the DepDelayMinutes over 15 of the flights that left sum to its delay_min, and the fares_cents of the rows of bookings with by flight, for the flights that left or were cancelled, are its fares_cents.")
	return b.String()
}

// raw fetches a path of the world as it is, with the seat's token, and
// gives the body and the headers.
func (s *seat) raw(ctx context.Context, path string) ([]byte, http.Header, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(s.world, "/")+path, nil)
	if err != nil {
		return nil, nil, err
	}
	s.mu.Lock()
	if s.token != "" {
		req.Header.Set("X-Seat-Token", s.token)
	}
	s.mu.Unlock()
	resp, err := s.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<20))
	if err != nil {
		return nil, nil, err
	}
	s.logCall(http.MethodGet, path, nil, resp.StatusCode, nil)
	if resp.StatusCode >= 400 {
		var e struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &e) == nil && e.Error != "" {
			return nil, nil, fmt.Errorf("%s", e.Error)
		}
		return nil, nil, fmt.Errorf("GET %s: HTTP %d", path, resp.StatusCode)
	}
	return body, resp.Header, nil
}

// saveExport writes an export under a name in the tools' directory for
// exports, and gives the file's path. The name is a model's. It names a
// file and no directory: a model writes nowhere else on the machine.
func (s *seat) saveExport(name string, body []byte) (string, error) {
	name = strings.TrimSpace(name)
	if name != filepath.Base(name) || strings.HasPrefix(name, ".") || strings.ContainsAny(name, `/\`) {
		return "", fmt.Errorf("save takes a name for a file, such as ua-flights.csv, with no directory: the tools write it in their own directory for exports")
	}
	dir := s.exportDir
	if dir == "" {
		dir = "skyagent-exports"
	}
	dir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("the directory for exports was not made: %w", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, body, 0o600); err != nil {
		return "", fmt.Errorf("the export was not written to %s: %w", path, err)
	}
	return path, nil
}

// exportPath is the world's path of 1 set of a carrier's day. worldDay
// counts from 1, and 0 is the day that the world flies.
func exportPath(code, set, format string, worldDay int) string {
	path := "/carrier/" + code + "/export/" + set + "." + format
	if worldDay > 0 {
		path += "?day=" + strconv.Itoa(worldDay-1)
	}
	return path
}

// firstRows reads the first rows of an export as objects, by its
// columns, and the columns.
func firstRows(body []byte, format string, n int) (cols []string, rows []map[string]any) {
	rows = []map[string]any{}
	if format == "jsonl" {
		sc := bufio.NewScanner(bytes.NewReader(body))
		sc.Buffer(make([]byte, 0, 64<<10), 8<<20)
		for sc.Scan() && len(rows) < n {
			line := sc.Bytes()
			var obj map[string]any
			if json.Unmarshal(line, &obj) != nil {
				continue
			}
			if cols == nil {
				// The columns in the order of the line.
				dec := json.NewDecoder(bytes.NewReader(line))
				dec.Token() //nolint:errcheck
				for dec.More() {
					key, err := dec.Token()
					if err != nil {
						break
					}
					cols = append(cols, fmt.Sprint(key))
					var skip json.RawMessage
					if dec.Decode(&skip) != nil {
						break
					}
				}
			}
			rows = append(rows, obj)
		}
		return cols, rows
	}
	r := csv.NewReader(bytes.NewReader(body))
	r.FieldsPerRecord = -1
	cols, err := r.Read()
	if err != nil {
		return nil, rows
	}
	for len(rows) < n {
		rec, err := r.Read()
		if err != nil {
			break
		}
		obj := map[string]any{}
		for i, c := range cols {
			// An empty cell is left out: a row of flights has 109 columns.
			if i < len(rec) && rec[i] != "" {
				obj[c] = rec[i]
			}
		}
		rows = append(rows, obj)
	}
	return cols, rows
}

func addExportTool(srv *mcp.Server, s *seat) {
	addTool(srv, &mcp.Tool{Name: "export", Description: exportText()},
		func(ctx context.Context, _ *mcp.CallToolRequest, a exportArgs) (*mcp.CallToolResult, any, error) {
			code, err := s.carrier(a.Carrier)
			if err != nil {
				return nil, nil, err
			}
			set := strings.ToLower(strings.TrimSpace(a.Set))
			if set == "" {
				out, err := s.call(ctx, "GET", "/carrier/"+code+"/export", nil)
				if err != nil {
					return nil, nil, err
				}
				// The world's days count from 0, and a model's from 1.
				if days, ok := out["days"].(map[string]any); ok {
					if d, ok := days["day"].(float64); ok {
						days["world_day"] = d + 1
						delete(days, "day")
					}
					if closed, ok := days["closed"].([]any); ok {
						for i := range closed {
							if d, ok := closed[i].(float64); ok {
								closed[i] = d + 1
							}
						}
						days["closed_world_days"] = closed
						delete(days, "closed")
					}
				}
				delete(out, "path")
				delete(out, "note")
				return money(out), nil, nil
			}
			format := strings.ToLower(strings.TrimSpace(a.Format))
			if format == "" {
				format = "csv"
			}
			if format != "csv" && format != "jsonl" {
				return nil, nil, fmt.Errorf("an export is csv or jsonl")
			}
			if err := count("rows", a.Rows); err != nil {
				return nil, nil, err
			}
			if a.WorldDay < 0 {
				return nil, nil, fmt.Errorf("a world day counts from 1, as the world tool gives world_day")
			}
			path := exportPath(code, set, format, a.WorldDay)
			body, head, err := s.raw(ctx, path)
			if err != nil {
				return nil, nil, err
			}
			n := a.Rows
			if n == 0 {
				n = 5
			}
			cols, rows := firstRows(body, format, min(n, 50))
			count, _ := strconv.Atoi(head.Get("X-Export-Rows"))
			day, _ := strconv.Atoi(head.Get("X-Export-Day"))
			out := map[string]any{"carrier": code, "set": set, "format": format, "world_day": day + 1,
				"url": strings.TrimRight(s.world, "/") + path, "needs": "the header X-Seat-Token with the token of the seat or of a role of it, or X-Skyd-Secret with the operator's key",
				"columns": cols, "row_count": count, "bytes": len(body), "rows": rows}
			if a.Save != "" {
				path, err := s.saveExport(a.Save, body)
				if err != nil {
					return nil, nil, err
				}
				out["saved"] = path
			}
			return money(out), nil, nil
		})
}

// exportOverHTTP serves a seat's exports to a model that has a shell:
// GET /export/<carrier>/<set>.<format>?world_day=N on the tools' own
// address gives the file, and the token stays in this process.
func exportOverHTTP(s *seat) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		day, _ := strconv.Atoi(r.URL.Query().Get("world_day"))
		set, format, _ := strings.Cut(r.PathValue("file"), ".")
		body, head, err := s.raw(r.Context(), exportPath(strings.ToUpper(r.PathValue("carrier")), set, format, day))
		if err != nil {
			http.Error(w, "error: "+err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", head.Get("Content-Type"))
		w.Write(body) //nolint:errcheck
	}
}
