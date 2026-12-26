package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
)

// policyWorld is a leverWorld whose fares lever sets a value that the
// audit reads before and after.
type policyWorld struct {
	leverWorld
	mu   sync.Mutex
	mult float64
}

func (w *policyWorld) Policy(_ string, a airline.Action) (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if a.Kind != "fares" {
		return "", false
	}
	// The world reads the value before the lever and after it: the lever
	// is taken to be in force at the second reading.
	was := w.mult
	w.mult = a.Multiplier
	if was == 1 {
		return "×1.00 over the filing", true
	}
	return "×0.90 over the filing", true
}

// The audit through the tools, on the world's own server. A model takes
// United on the world's day 2 at 1005, moves the fares at 1006 and is
// refused a lever at 1007 by the world. The audit tool gives the 3
// records with the day as the tools count it, which is 3, the time as
// HHMM, who made each change and the fares before and after. Its filters
// reach the world: the kind of change, the holder, and the time as a
// world day that counts from 1.
func TestTheAuditThroughTheTools(t *testing.T) {
	reg := airline.New(time.Minute)
	var mu sync.Mutex
	minute := 605
	reg.Audit = airline.NewAudit()
	reg.Audit.Clock = func() (int64, int) { mu.Lock(); defer mu.Unlock(); return 2, minute }
	at := func(m int) { mu.Lock(); minute = m; mu.Unlock() }
	pw := &policyWorld{mult: 1}
	mux := http.NewServeMux()
	(&airline.Server{Reg: reg, World: pw}).Routes(mux)
	world := httptest.NewServer(mux)
	defer world.Close()
	tools, sess, ctx := listTools(t, &seat{world: world.URL, client: &http.Client{Timeout: 5 * time.Second}, model: "opus"})
	m := model{t, sess, ctx}

	m.ok("take_seat", map[string]any{"carrier": "UA", "holder": "the pricing model"})
	at(606)
	m.ok("act", map[string]any{"kind": "fares", "multiplier": 0.9})
	at(607)
	// The seat gives operations control away, and is then refused in it.
	m.ok("give_role", map[string]any{"holder": "Avery", "departments": []string{"ops"}})
	at(608)
	if _, refused := m.call("act", map[string]any{"kind": "cancel", "flight": "UA0001", "board": "ORD"}); refused == "" {
		t.Fatal("the lever of a department that was given away was not refused")
	}

	out := m.ok("audit", nil)
	recs, _ := out["records"].([]any)
	if len(recs) != 4 || out["matched"] != 4.0 || out["world_day"] != 3.0 || out["day"] != nil {
		t.Fatalf("the audit tool gives %d records of world day %v: %v", len(recs), out["world_day"], out)
	}
	rec := func(i int) map[string]any { return recs[i].(map[string]any) }
	for i, want := range []map[string]any{
		{"seq": 1.0, "world_day": 3.0, "time": "1005", "act": "seat", "what": "take", "holder": "the pricing model", "kind": "model", "model": "opus", "role": "seat", "before": "autopilot", "after": "the pricing model"},
		{"seq": 2.0, "world_day": 3.0, "time": "1006", "act": "lever", "what": "fares", "department": "pricing", "before": "×1.00 over the filing", "after": "×0.90 over the filing", "result": "done: fares"},
		{"seq": 3.0, "world_day": 3.0, "time": "1007", "act": "role", "what": "give", "after": "ops"},
		{"seq": 4.0, "world_day": 3.0, "time": "1008", "act": "lever", "what": "cancel", "department": "ops", "refused": "airline: another holder has this department: Avery holds ops, and the pricing model holds crew, slots, pricing, ground, noc, labour, maintenance, network, sales, treasury"},
	} {
		for k, v := range want {
			if got := rec(i)[k]; got != v {
				t.Errorf("record %d has %s %v, want %v", i+1, k, got, v)
			}
		}
		// A model reads no hash of a record: the head has the last one.
		for _, k := range []string{"hash", "prev", "day", "minute"} {
			if _, has := rec(i)[k]; has {
				t.Errorf("record %d of the tool has %s", i+1, k)
			}
		}
	}
	if !reflect.DeepEqual(rec(1)["detail"], map[string]any{"kind": "fares", "multiplier": 0.9}) {
		t.Errorf("the detail of the fares lever: %v", rec(1)["detail"])
	}
	if head, _ := out["head"].(map[string]any); head["seq"] != 4.0 || len(head["hash"].(string)) != 64 {
		t.Errorf("the head of the chain: %v", out["head"])
	}

	// The filters. The world's day 2 is the tools' day 3.
	for name, c := range map[string]struct {
		args map[string]any
		seqs []float64
	}{
		"the levers":                    {map[string]any{"act": "lever"}, []float64{2, 4}},
		"the pricing department":        {map[string]any{"department": "pricing"}, []float64{2}},
		"a holder":                      {map[string]any{"holder": "the pricing model", "kind": "model"}, []float64{1, 2, 3, 4}},
		"the autopilot":                 {map[string]any{"kind": "autopilot"}, nil},
		"world day 3":                   {map[string]any{"from": "3", "to": "3"}, []float64{1, 2, 3, 4}},
		"world day 3 from 1007":         {map[string]any{"from": "3:1007"}, []float64{3, 4}},
		"world day 3 to 1006":           {map[string]any{"to": "3:1006"}, []float64{1, 2}},
		"world day 2, which is over":    {map[string]any{"to": "2"}, nil},
		"world day 4, which is to come": {map[string]any{"from": "4"}, nil},
		"the last 2":                    {map[string]any{"limit": 2}, []float64{3, 4}},
		"each carrier of the world":     {map[string]any{"carrier": "all", "act": "seat"}, []float64{1}},
	} {
		list, _ := m.ok("audit", c.args)["records"].([]any)
		var got []float64
		for _, r := range list {
			got = append(got, r.(map[string]any)["seq"].(float64))
		}
		if !reflect.DeepEqual(got, c.seqs) {
			t.Errorf("the audit tool with %s finds the records %v, want %v", name, got, c.seqs)
		}
	}
	for _, bad := range []string{"0", "today", "0:0600"} {
		if _, refused := m.call("audit", map[string]any{"from": bad}); !strings.Contains(refused, "is not a time: give a world day from 1") {
			t.Errorf("the audit tool took %q for a time: %q", bad, refused)
		}
	}
	// What a model reads about the audit before it uses it.
	for tool, words := range map[string][]string{
		"audit": {"who changed what at a carrier", "before and after are the value of the policy that the lever sets", "refused the reason", "detail.asked", "world_day (from 1", "time (HHMM",
			"put it back with the same lever", "the tape has those", "kept_days"},
		"tape": {"The audit tool has each change"},
	} {
		for _, w := range words {
			if !strings.Contains(tools[tool], w) {
				t.Errorf("the %s tool does not say %q", tool, w)
			}
		}
	}
}
