package main

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/airline"
)

// A brief names the departments of its focus by the world's own keys,
// and no others.
func TestABriefNamesTheDepartmentsOfItsFocus(t *testing.T) {
	asks := 0
	for _, d := range airline.Departments {
		if d.Decision != "" {
			asks++
		}
	}
	manual := func(text string) []string {
		var keys []string
		for _, line := range strings.Split(text, "\n") {
			if strings.HasPrefix(line, "- ") && strings.Contains(line, "The day asks:") {
				keys = append(keys, strings.Fields(line)[1])
			}
		}
		return keys
	}
	all, err := brief("ua", "Opus at United", "all", "", false, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := manual(all); len(got) != asks || asks < 6 {
		t.Errorf("a brief for every department sets %d to manual, and %d ask the seat", len(got), asks)
	}
	for _, d := range airline.Departments {
		if has := strings.Contains(all, "- "+d.Key+" ("); has != (d.Decision != "") {
			t.Errorf("department %s in the brief: %v; it asks the seat: %v", d.Key, has, d.Decision != "")
		}
	}
	if !strings.Contains(all, "You run the airline UA") || !strings.Contains(all, `holder "Opus at United"`) || !strings.Contains(all, "release_seat") || strings.Contains(all, "Keep the seat") {
		t.Errorf("the brief for UA:\n%s", all)
	}
	rm, _ := brief("UA", "", "rm", "23:00", true, "")
	if got := manual(rm); len(got) != 1 || got[0] != "pricing" {
		t.Errorf("a revenue management brief sets %v to manual, want pricing alone", got)
	}
	if !strings.Contains(rm, "rm_whatif") || !strings.Contains(rm, "passes 23:00") || !strings.Contains(rm, "Keep the seat") || strings.Contains(rm, "release_seat") || !strings.Contains(rm, `"a model at UA"`) {
		t.Errorf("the revenue management brief:\n%s", rm)
	}
	ops, _ := brief("UA", "", "ops", "", false, "")
	if got := manual(ops); len(got) != 5 {
		t.Errorf("an operations brief sets %v to manual, want 5 departments", got)
	}
	if _, err := brief("UA", "", "marketing", "", false, ""); err == nil {
		t.Error("a brief was written for a focus that does not exist")
	}
	if _, err := brief("", "", "all", "", false, ""); err == nil {
		t.Error("a brief was written for no carrier")
	}
	// Each tool the brief tells the model to call is a tool it has.
	names, err := toolNames()
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	for _, tool := range []string{"world", "run", "carrier_state", "take_seat", "set_department", "wait", "decide", "note", "flights", "crew", "noc", "rm", "rm_flight", "rm_whatif", "act", "weather", "project", "reaccommodation", "reaccommodate", "release_seat"} {
		if !have[tool] {
			t.Errorf("the briefs name the tool %s, which the model does not have", tool)
		}
		if !strings.Contains(all+rm+ops, tool) {
			t.Errorf("no brief names %s; the check is not reading the briefs", tool)
		}
	}
}

// The commands print what an agent runtime takes: the tools by the names
// it knows them under, and a configuration that starts this program.
func TestTheSeatCommandsPrintWhatARuntimeTakes(t *testing.T) {
	var out bytes.Buffer
	if err := seatCommand("tools", []string{"-server", "sky"}, &out); err != nil {
		t.Fatal(err)
	}
	names := strings.Split(strings.TrimSpace(out.String()), ",")
	if len(names) < 25 {
		t.Fatalf("%d tools listed", len(names))
	}
	for _, n := range names {
		if !strings.HasPrefix(n, "mcp__sky__") || strings.ContainsAny(n, " \n") {
			t.Errorf("a tool is listed as %q", n)
		}
	}
	t.Setenv("SKYAGENT_CARRIER", "UA")
	t.Setenv("SKYAGENT_TOKEN", "tok")
	out.Reset()
	if err := seatCommand("config", []string{"-world", "http://world:8080", "-model-name", "claude-opus-5-5", "-record", "/tmp/run.jsonl"}, &out); err != nil {
		t.Fatal(err)
	}
	var cfg struct {
		Servers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(out.Bytes(), &cfg); err != nil {
		t.Fatalf("the configuration is not JSON: %v\n%s", err, out.String())
	}
	srv, ok := cfg.Servers["wholesky"]
	if !ok || srv.Command == "" || strings.Join(srv.Args, " ") != "-world http://world:8080 -model-name claude-opus-5-5 -record /tmp/run.jsonl" {
		t.Errorf("the server in the configuration: %+v", srv)
	}
	// A seat that a person hands over goes with its token.
	if srv.Env["SKYAGENT_CARRIER"] != "UA" || srv.Env["SKYAGENT_TOKEN"] != "tok" {
		t.Errorf("the seat in the configuration: %v", srv.Env)
	}
	out.Reset()
	if err := seatCommand("brief", []string{"-carrier", "DL", "-focus", "ops"}, &out); err != nil || !strings.Contains(out.String(), "You run the airline DL") {
		t.Errorf("the brief command: %v\n%s", err, out.String())
	}
	if err := seatCommand("brief", []string{"-focus", "ops", "-carrier", ""}, &out); err == nil {
		t.Error("the brief command wrote a brief for no carrier")
	}
}
