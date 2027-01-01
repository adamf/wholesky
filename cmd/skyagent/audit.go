package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The audit tool: who changed what at a carrier, when, from what to what.

type auditArgs struct {
	Carrier    string `json:"carrier,omitempty" jsonschema:"two-letter carrier code; the seat's own when omitted, and all for each carrier of the world"`
	Department string `json:"department,omitempty" jsonschema:"a department's key, such as pricing or ops"`
	Holder     string `json:"holder,omitempty" jsonschema:"the name of a holder, or autopilot"`
	Kind       string `json:"kind,omitempty" jsonschema:"who made the change: person, model or autopilot"`
	Act        string `json:"act,omitempty" jsonschema:"the kind of change: lever, decision, default, department, role or seat"`
	From       string `json:"from,omitempty" jsonschema:"the first time wanted: a world day as the world tool gives world_day, such as 3; a day and a time of it, such as 3:0615; or a wall clock time, such as 2026-12-25T10:00:00Z"`
	To         string `json:"to,omitempty" jsonschema:"the last time wanted, as from. A day with no time is the whole day"`
	Limit      int    `json:"limit,omitempty" jsonschema:"how many records, the last ones: 40 when not given, 200 at most"`
}

const auditText = "The audit: who changed what at a carrier, when, and from what to what. Each record is 1 change that a holder or the autopilot made. act is its kind. lever: a lever was used. what is the lever's kind and detail the fields that it was sent with. before and after are the value of the policy that the lever sets, where it sets one: the fares' multiplier, the strategy of the scope, the plan in a line, the ladder of brands, the award seats, the forecaster, the policy for the passengers of a cancelled flight, the policy for the later flights of a passenger who does not come, the channels, the share of the fuel hedged, and for a lever on a flight the flight's state. result is the world's answer, and refused the reason when the world refused the lever. decision: a holder answered a decision. what is its title, detail has its id, options, default and the option chosen, and result is the option in words. default: a decision took its default, at its deadline, at the release of the seat or when the world stopped. Its holder is autopilot, and detail.asked is the holder whom the world had asked. department: a department was set to manual or to autopilot, or the size that it asks from was set. role: a role was given, taken back or given back, with the role's departments before and after. seat: the seat was taken or released, or the carrier was claimed for the holder's own node. Each record has seq (its number in the world's chain), world_day (from 1, as the world tool counts) with time (HHMM of the world's day) and at (the wall clock, UTC), and who: holder, kind (person, model or autopilot), role (seat, or the id of a role) and department. Filter by department, holder, kind, act, and by time with from and to. matched counts the records that match, and records has the last of them, oldest first. head is the number and the hash of the last record of the chain. Each record carries the hash of the record before it, so a record that is changed or taken out shows when the operator checks the chain. The world answers from the day that it flies and the kept_days closed days before it. What you can do with it: read what a lever's value was before a change, and put it back with the same lever; find which holder, or which desk of the autopilot, moved a fare or cancelled a flight; and see the decisions that took their default because nobody answered in time. The autopilot's choices for each flight are not in the audit: the tape has those."

// auditTime is a time of the audit as the world's route takes it. A model
// counts the world's days from 1, as the world tool gives world_day, and
// the route counts them from 0.
func auditTime(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" || strings.Contains(v, "T") {
		return v, nil
	}
	day, rest, timed := strings.Cut(v, ":")
	n, err := strconv.Atoi(day)
	if err != nil || n < 1 {
		return "", fmt.Errorf("%q is not a time: give a world day from 1, as 3, a day and a time as 3:0615, or a wall clock time as 2026-12-25T10:00:00Z", v)
	}
	out := strconv.Itoa(n - 1)
	if timed {
		out += ":" + rest
	}
	return out, nil
}

// compactAudit gives each record the world's day as the tools count it,
// and leaves out the 2 hashes of each record: head has the last one.
func compactAudit(out map[string]any) map[string]any {
	recs, _ := out["records"].([]any)
	for _, r := range recs {
		m, _ := r.(map[string]any)
		if m == nil {
			continue
		}
		if d, ok := m["day"].(float64); ok {
			m["world_day"] = d + 1
			delete(m, "day")
		}
		if min, ok := m["minute"].(float64); ok {
			m["time"] = fmt.Sprintf("%02d%02d", int(min)/60%24, int(min)%60)
			delete(m, "minute")
		}
		delete(m, "prev")
		delete(m, "hash")
	}
	if d, ok := out["day"].(float64); ok {
		out["world_day"] = d + 1
		delete(out, "day")
	}
	return out
}

func addAuditTool(srv *mcp.Server, s *seat) {
	addTool(srv, &mcp.Tool{Name: "audit", Description: auditText},
		func(ctx context.Context, _ *mcp.CallToolRequest, a auditArgs) (*mcp.CallToolResult, any, error) {
			path := "/audit.json"
			if !strings.EqualFold(strings.TrimSpace(a.Carrier), "all") {
				code, err := s.carrier(a.Carrier)
				if err != nil {
					return nil, nil, err
				}
				path = "/carrier/" + code + "/audit"
			}
			from, err := auditTime(a.From)
			if err != nil {
				return nil, nil, err
			}
			to, err := auditTime(a.To)
			if err != nil {
				return nil, nil, err
			}
			// A word that is no kind and no act matched no record, and the
			// answer was an empty list with no word of why.
			if err := errors.Join(count("limit", a.Limit), oneOf("kind", a.Kind, "person", "model", "autopilot"),
				oneOf("act", a.Act, "lever", "decision", "default", "department", "role", "seat")); err != nil {
				return nil, nil, err
			}
			limit := a.Limit
			if limit <= 0 {
				limit = 40
			}
			q := url.Values{"limit": {strconv.Itoa(min(limit, 200))}}
			for k, v := range map[string]string{"department": a.Department, "holder": a.Holder, "kind": a.Kind, "act": a.Act, "from": from, "to": to} {
				if v != "" {
					q.Set(k, v)
				}
			}
			out, err := s.call(ctx, "GET", path+"?"+q.Encode(), nil)
			if err != nil {
				return nil, nil, err
			}
			return text(compactAudit(out)), nil, nil
		})
}
