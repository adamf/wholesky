package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/sim"
	"github.com/adamf/wholesky/internal/world"
)

// booted is a small world that runs, with the tools of a seat on it: the
// world of the tests of package sim, with 4 carriers of 3 countries, on
// its own server. The tools call that server as they call a world on
// another machine.
type booted struct {
	t    *testing.T
	sim  *sim.Sim
	url  string
	sess *mcp.ClientSession
	ctx  context.Context
	// code is the carrier with the most flights, and other another one.
	code, other string
}

// testMinute is the minute of the day at which the world of these tests
// holds its clock: 0600. A booted world has the minute of the wall clock,
// and until 1 January 2027 these tests ran at it: after 1200 UTC the
// flights "after noon" of a test had left.
var testMinute = 6 * 60.0

func bootWorld(t *testing.T) *booted {
	t.Helper()
	t.Cleanup(debug.FreeOSMemory)
	m, err := world.Compile(world.CompileOptions{DataDir: "../../data", Seed: 1, Countries: []string{"United Kingdom", "France", "Germany"}, MaxCarriers: 4})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	t.Cleanup(cancel)
	// A decision stays open for the whole test: no desk acts for the seat
	// when a filing of fares comes while the test runs.
	s, err := sim.Boot(ctx, m, sim.Options{Console: "127.0.0.1:0", AllowPrivatePeers: true, DecisionWindow: 30 * time.Minute, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatalf("boot: %v", err)
	}
	t.Cleanup(s.Stop)
	s.HoldClock(testMinute)
	srv := httptest.NewServer(s.Switch.API.Handler())
	t.Cleanup(srv.Close)
	var codes []string
	for c := range s.Tenants {
		codes = append(codes, c)
	}
	sort.Slice(codes, func(i, j int) bool {
		if a, b := len(s.Flights[codes[i]]), len(s.Flights[codes[j]]); a != b {
			return a > b
		}
		return codes[i] < codes[j]
	})
	if len(codes) < 2 {
		t.Fatalf("the small world has %d carriers", len(codes))
	}
	b := &booted{t: t, sim: s, url: srv.URL, code: codes[0], other: codes[1]}
	b.sess, b.ctx = b.session()
	return b
}

// session is the tools of 1 more model on the world.
func (b *booted) session() (*mcp.ClientSession, context.Context) {
	b.t.Helper()
	srv := newServer(&seat{world: b.url, client: &http.Client{Timeout: 100 * time.Second}})
	ct, st := mcp.NewInMemoryTransports()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	b.t.Cleanup(cancel)
	go srv.Run(ctx, st) //nolint:errcheck
	sess, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { sess.Close() })
	return sess, ctx
}

// call calls a tool. It gives the object of the answer, and for a call
// that was refused the sentence of the refusal.
func (b *booted) call(tool string, args map[string]any) (map[string]any, string) {
	b.t.Helper()
	return callOn(b.t, b.sess, b.ctx, tool, args)
}

func callOn(t *testing.T, sess *mcp.ClientSession, ctx context.Context, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := sess.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		// The arguments are not of the tool's schema.
		return nil, err.Error()
	}
	text := res.Content[0].(*mcp.TextContent).Text
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		if res.IsError {
			return nil, text
		}
		t.Fatalf("%s %v did not answer an object: %.300s", tool, args, text)
	}
	if res.IsError {
		said, _ := out["error"].(string)
		if said == "" {
			said = text
		}
		return out, said
	}
	return out, ""
}

// markets is 3 markets that a carrier flies, as their 2 ends: the first 3
// of its flights in the order of their numbers that are of 3 markets.
func (b *booted) markets() [3][2]string {
	b.t.Helper()
	flights := append([]world.Flight(nil), b.sim.Flights[b.code]...)
	sort.Slice(flights, func(i, j int) bool {
		if flights[i].Number != flights[j].Number {
			return flights[i].Number < flights[j].Number
		}
		return flights[i].From < flights[j].From
	})
	var out [3][2]string
	seen := map[string]bool{}
	n := 0
	for _, f := range flights {
		x, y := f.From, f.To
		if x > y {
			x, y = y, x
		}
		if seen[x+y] || n == 3 {
			continue
		}
		seen[x+y] = true
		out[n] = [2]string{f.From, f.To}
		n++
	}
	if n < 3 {
		b.t.Fatalf("%s flies %d markets, and the test needs 3", b.code, n)
	}
	return out
}

// The owner's item of 31 December 2026: "fares with a from but no to
// changes the fares in every market". The fares lever through the tools,
// on a world that runs, with the fares of 3 markets of the carrier before
// and after each call. A fare of a market is the multiplier of the
// carrier times the multiplier of the market, as the fares tool gives the
// 2, and 1 when no lever set it.
//
//	the call                              market 1  market 2  market 3
//	at the start                          1         1         1
//	0.9, from and no to: refused          1         1         1     (it was 0.9, 0.9, 0.9, and "done")
//	0.9, to and no from: refused          1         1         1     (it was 0.9, 0.9, 0.9)
//	1.1 with a flight: refused            1         1         1     (it was 1.1, 1.1, 1.1)
//	no multiplier, market 1: refused      1         1         1     (it restored each market)
//	0.9, market 1                         0.9       1         1
//	0.9, market 1, a second time          0.9       1         1
//	0.8, no market: each market           0.72      0.8       0.8
//	-1: refused                           0.72      0.8       0.8   (it restored each market)
//	1000 and 0.001: refused               0.72      0.8       0.8   (they were 10 and 0.1)
//	0.9, a market that it does not fly    0.72      0.8       0.8   (a multiplier was filed for it)
//	0, market 1: its filing again         0.8       0.8       0.8
//	0, no market: each filing again       1         1         1
func TestTheToolsOnAWorldThatRuns(t *testing.T) {
	b := bootWorld(t)
	if _, refused := b.call("take_seat", map[string]any{"carrier": b.code, "holder": "the model"}); refused != "" {
		t.Fatalf("the seat of %s was not taken: %s", b.code, refused)
	}
	// The clock of the world is held at 0600: a tool reads that minute.
	if st, refused := b.call("carrier_state", map[string]any{}); refused != "" || st["pos"] != testMinute {
		t.Fatalf("the world is at the minute %v (%s), want %v: the tests of a flight after noon need the clock held", st["pos"], refused, testMinute)
	}
	t.Run("the fares lever moves the market that it names", func(t *testing.T) {
		b.t = t
		mk := b.markets()
		if _, refused := b.call("set_department", map[string]any{"department": "pricing", "manual": true}); refused != "" {
			t.Fatalf("pricing is not manual: %s", refused)
		}
		fares := func() [3]float64 {
			t.Helper()
			out, refused := b.call("fares", nil)
			if refused != "" {
				t.Fatalf("the fares tool: %s", refused)
			}
			carriers, _ := out["carriers"].(map[string]any)
			byMarket, _ := out["by_market"].(map[string]any)
			all := 1.0
			if v, ok := carriers[b.code].(float64); ok {
				all = v
			}
			var got [3]float64
			for i, m := range mk {
				there, back := 1.0, 1.0
				if v, ok := byMarket[b.code+"/"+m[0]+"/"+m[1]].(float64); ok {
					there = v
				}
				if v, ok := byMarket[b.code+"/"+m[1]+"/"+m[0]].(float64); ok {
					back = v
				}
				if there != back {
					t.Errorf("the market %s-%s has %v one way and %v the other", m[0], m[1], there, back)
				}
				got[i] = all * there
			}
			return got
		}
		filed := func() int {
			out, _ := b.call("fares", nil)
			byMarket, _ := out["by_market"].(map[string]any)
			n := 0
			for k := range byMarket {
				if strings.HasPrefix(k, b.code+"/") {
					n++
				}
			}
			return n
		}
		lever := func(kv ...any) map[string]any {
			args := map[string]any{"kind": "fares"}
			for i := 0; i+1 < len(kv); i += 2 {
				args[kv[i].(string)] = kv[i+1]
			}
			return args
		}
		market1 := mk[0][0] + "-" + mk[0][1]
		steps := []struct {
			what    string
			args    map[string]any
			refused string
			result  string
			want    [3]float64
		}{
			{"from and no to", lever("multiplier", 0.9, "from", mk[0][0]), "the lever fares has from and no to", "", [3]float64{1, 1, 1}},
			{"to and no from", lever("multiplier", 0.9, "to", mk[0][1]), "the lever fares has to and no from", "", [3]float64{1, 1, 1}},
			{"a flight", lever("multiplier", 1.1, "flight", b.code+"0001", "board", mk[0][0]), "the lever fares does not take board", "", [3]float64{1, 1, 1}},
			{"no multiplier", lever("from", mk[0][0], "to", mk[0][1]), "the lever fares needs multiplier", "", [3]float64{1, 1, 1}},
			{"market 1 at 0.9", lever("multiplier", 0.9, "from", mk[0][0], "to", mk[0][1]), "", market1 + " fares now ×0.90 over the filing, both ways", [3]float64{0.9, 1, 1}},
			{"market 1 at 0.9 again", lever("multiplier", 0.9, "from", mk[0][0], "to", mk[0][1]), "", market1 + " fares now ×0.90 over the filing, both ways", [3]float64{0.9, 1, 1}},
			{"each market at 0.8", lever("multiplier", 0.8), "", "fares now ×0.80 over the filing", [3]float64{0.72, 0.8, 0.8}},
			{"a multiplier under 0", lever("multiplier", -1), "a multiplier of -1 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{0.72, 0.8, 0.8}},
			{"a multiplier of 1000", lever("multiplier", 1000), "a multiplier of 1000 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{0.72, 0.8, 0.8}},
			{"a multiplier of 0.001", lever("multiplier", 0.001), "a multiplier of 0.001 is not allowed: it is 0, which restores the filing, or from 0.1 to 10", "", [3]float64{0.72, 0.8, 0.8}},
			{"a market that is not in the world", lever("multiplier", 0.9, "from", "ZZZ", "to", "QQQ"), b.code + " flies nothing between ZZZ and QQQ: the fares lever moves a market that the carrier flies", "", [3]float64{0.72, 0.8, 0.8}},
			{"a market of 1 airport", lever("multiplier", 0.9, "from", mk[0][0], "to", mk[0][0]), b.code + " flies nothing between " + mk[0][0] + " and " + mk[0][0], "", [3]float64{0.72, 0.8, 0.8}},
			{"the filing of market 1 again", lever("multiplier", 0, "from", mk[0][1], "to", mk[0][0]), "", mk[0][1] + "-" + mk[0][0] + " fares now ×0.80 over the filing, both ways", [3]float64{0.8, 0.8, 0.8}},
			{"each filing again", lever("multiplier", 0), "", "fares now ×1.00 over the filing", [3]float64{1, 1, 1}},
		}
		if got := fares(); got != [3]float64{1, 1, 1} {
			t.Fatalf("the fares of the 3 markets at the start are %v, want 1, 1, 1", got)
		}
		for _, st := range steps {
			out, refused := b.call("act", st.args)
			switch {
			case st.refused != "" && !strings.Contains(refused, st.refused):
				t.Errorf("%s: the lever answered %v %q, want a refusal with %q", st.what, out, refused, st.refused)
			case st.refused == "" && (refused != "" || out["ok"] != "done" || out["result"] != st.result):
				t.Errorf("%s: the lever answered %v %q, want done with %q", st.what, out, refused, st.result)
			}
			got := fares()
			for i := range got {
				if math.Abs(got[i]-st.want[i]) > 1e-9 {
					t.Errorf("%s: the fares of the 3 markets are %v, want %v", st.what, got, st.want)
					break
				}
			}
			// The answer of a lever that moved a fare says the fare before
			// and after it, and the answer of one that moved none does not.
			switch st.what {
			case "market 1 at 0.9":
				if out["was"] != market1+" ×1.00 over the filing" || out["is"] != market1+" ×0.90 over the filing" {
					t.Errorf("%s: the answer has was %v and is %v", st.what, out["was"], out["is"])
				}
			case "market 1 at 0.9 again":
				if out["was"] != nil || out["is"] != nil {
					t.Errorf("%s: the answer of a lever that moved no fare has was %v and is %v", st.what, out["was"], out["is"])
				}
			case "each market at 0.8":
				if out["was"] != "×1.00 over the filing" || out["is"] != "×0.80 over the filing" {
					t.Errorf("%s: the answer has was %v and is %v", st.what, out["was"], out["is"])
				}
			}
		}
		// No multiplier is left for a market, and none was filed for a
		// market that the carrier does not fly.
		if n := filed(); n != 0 {
			t.Errorf("%d multipliers of a market are filed for %s at the end, want 0", n, b.code)
		}
		// The text of the lever says what a model must know before the call.
		tools, _, _ := listTools(t, &seat{world: b.url, client: http.DefaultClient})
		for _, w := range []string{"from with no to, or to with no from, is refused: half of a market is not each market", "It is 0, or from 0.1 to 10",
			"with 0.8 for each market and 0.9 for 1 market, the fares of that market are at 0.72", "With neither it moves the fares of each market of the carrier"} {
			if !strings.Contains(tools["act"], w) {
				t.Errorf("the act tool does not say %q", w)
			}
		}
	})
	t.Run("a call that is wrong is refused, and says what is allowed", func(t *testing.T) {
		b.t = t
		refusedWith := func(tool string, args map[string]any, want string) {
			t.Helper()
			if out, refused := b.call(tool, args); !strings.Contains(refused, want) {
				t.Errorf("%s %v answered %.200v %q, want a refusal with %q", tool, args, out, refused, want)
			}
		}
		// A carrier that is not in the world: until 31 December 2026 these
		// 4 answered an airline with nothing in it.
		for _, tool := range []string{"carrier_state", "inbox", "tape", "flights"} {
			refusedWith(tool, map[string]any{"carrier": "ZZ"}, "no carrier ZZ in this world")
		}
		// A carrier that is no code: it read the state of the second
		// carrier as the state of the first.
		refusedWith("carrier_state", map[string]any{"carrier": b.code + "/../" + b.other}, "is not the code of a carrier")
		refusedWith("act", map[string]any{"carrier": "", "kind": "solve"}, "")
		refusedWith("crew_member", map[string]any{"id": "../state"}, `"../state" is not an employee number`)
		refusedWith("crew_member", map[string]any{"id": ""}, `"" is not an employee number`)
		// A tool that takes no argument refuses one.
		for _, tool := range []string{"world", "lobby", "run", "fares", "weather"} {
			refusedWith(tool, map[string]any{"bogus": 1}, "bogus")
			if _, refused := b.call(tool, nil); refused != "" {
				t.Errorf("%s with no argument is refused: %s", tool, refused)
			}
		}
		// Half of a pair, a number under 0 and a word that is not one.
		refusedWith("reaccommodation", map[string]any{"board": "ORD"}, "the call has board and no flight")
		refusedWith("reaccommodate", map[string]any{"policy": "own", "board": "ORD"}, "the lever reaccommodate has board and no flight")
		refusedWith("dispatch", map[string]any{"flight": b.code + "0001"}, "the call has flight and no board")
		refusedWith("rm_trips", map[string]any{"from": "ORD"}, "the call has from and no to")
		refusedWith("rm_whatif", map[string]any{"to": "ORD", "protect": 1.2}, "the call has to and no from")
		refusedWith("recovery", map[string]any{"airport": "ORD"}, "the call has airport and no event")
		refusedWith("recovery", map[string]any{"event": "flood", "airport": "ORD"}, `event is "flood": it is closure, rate`)
		refusedWith("flights", map[string]any{"limit": -1}, "limit is -1")
		refusedWith("rm", map[string]any{"limit": -5}, "limit is -5")
		refusedWith("growth", map[string]any{"from": "ORD", "to": "DEN", "type": "320", "daily": -3}, "daily is -3")
		refusedWith("export", map[string]any{"set": "flights", "rows": -1}, "rows is -1")
		refusedWith("wait", map[string]any{"seconds": -1}, "seconds is -1")
		refusedWith("audit", map[string]any{"kind": "robot"}, `kind is "robot": it is person, model, autopilot`)
		refusedWith("audit", map[string]any{"act": "nope"}, `act is "nope": it is lever, decision, default, department, role, seat`)
		refusedWith("project", map[string]any{"method": "zz"}, `method is "zz": it is lhs, mc`)
		// A department is not set by a call that is refused.
		refusedWith("set_department", map[string]any{"department": "ops", "manual": true, "ask_from": -1}, "the size to ask from is from 0 to 100000")
		refusedWith("set_department", map[string]any{"department": "ops", "manual": false, "ask_from": 5}, "it does not go with manual false")
		state, _ := b.call("carrier_state", nil)
		seat, _ := state["seat"].(map[string]any)
		if manual, _ := seat["manual"].(map[string]any); manual["ops"] == true {
			t.Errorf("operations control is manual after 2 calls that were refused: %v", manual)
		}
		refusedWith("give_role", map[string]any{"holder": "Sam", "kind": "robot", "departments": []string{"labour"}}, `a holder is a person or a model, and "robot" is neither`)
		// The levers that took a number out of its range, or a field that
		// they do not read.
		refusedWith("act", map[string]any{"kind": "standby", "board": "ZZZ", "count": 0}, "standby brings in 1 to 10 crews at a time: 0 is not in that range")
		refusedWith("act", map[string]any{"kind": "standby", "board": "ZZZ", "count": 50}, "standby brings in 1 to 10 crews at a time: 50 is not in that range")
		refusedWith("act", map[string]any{"kind": "hedge", "policy": "swap", "count": 30, "minutes": -5}, "a hedge runs 1 to 730 days: -5 is under 0")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "webonly", "unit": "ota", "count": 1}, "webonly is for each channel of the carrier: it takes no unit")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "webonly", "count": 7}, "webonly takes count 1 for on, and count 0 or no count for off: 7 is neither")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "surcharge", "unit": "ota", "count": -5}, "the amount of a surcharge is 0 or more, and 0 takes it off: -5 is under 0")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "override", "unit": "ota", "count": 100000}, "an override is 1000 hundredths of a percent at the most")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "leave", "unit": "ota", "count": 3}, "leave takes a channel and no count")
		refusedWith("act", map[string]any{"kind": "channel", "choice": "surcharge", "unit": "ota", "count": 100001}, "a surcharge is 100000 cents at the most, which is $1000: 100001 is over that")
		refusedWith("act", map[string]any{"kind": "fuelfares", "count": 60, "status": "off"}, `the fuelfares lever takes count, or status off, or status clear, and not a count with a status: the count was 60 and the status "off"`)
		// A seat acts for its own carrier, and the refusal says whose seat
		// the session has.
		refusedWith("act", map[string]any{"carrier": b.other, "kind": "solve"}, "this session holds "+b.code+", and the call names "+b.other+": a seat acts for its own carrier")
		refusedWith("note", map[string]any{"carrier": b.other, "text": "a note for another carrier"}, "this session holds "+b.code+", and the call names "+b.other)
		// The same note 2 times is 1 line of the tape.
		for i, want := range []string{"noted", "noted already", "noted already"} {
			if out, refused := b.call("note", map[string]any{"text": "the same note"}); refused != "" || out["ok"] != want {
				t.Errorf("the note, call %d, answered %v %q, want %s", i+1, out, refused, want)
			}
		}
		tape, _ := b.call("tape", nil)
		same := 0
		lines, _ := tape["items"].([]any)
		for _, l := range lines {
			if m, _ := l.(map[string]any); m["text"] == "the same note" {
				same++
			}
		}
		if same != 1 {
			t.Errorf("the tape has the same note %d times, want 1", same)
		}
		if out, refused := b.call("act", map[string]any{"kind": "channel", "choice": "override", "unit": "ota", "count": 1000}); refused != "" || !strings.Contains(fmt.Sprint(out["result"]), `"override":{"ota":1000}`) {
			t.Errorf("an override of 1000 answered %v %q", out, refused)
		}
		if out, refused := b.call("act", map[string]any{"kind": "channel", "choice": "override", "unit": "ota", "count": 0}); refused != "" || strings.Contains(fmt.Sprint(out["result"]), `"override"`) {
			t.Errorf("an override of 0 answered %v %q, want the override taken off", out, refused)
		}
	})
	t.Run("a lever of a class says done with a move", func(t *testing.T) {
		b.t = t
		// Each lever that names a class in the table, on a flight of its
		// own that leaves after noon: the answer is done with 1 move or
		// more of a thing, or it is a refusal. It is not "no move", which
		// the server says for a lever of a class whose code told none, and
		// it is not done with no move. Then the same lever a second time,
		// and then each such lever on a flight that is cancelled, which
		// the machine of a flight refuses with what the flight can do.
		flights := append([]world.Flight(nil), b.sim.Flights[b.code]...)
		sort.Slice(flights, func(i, j int) bool {
			if flights[i].DepMin != flights[j].DepMin {
				return flights[i].DepMin < flights[j].DepMin
			}
			return flights[i].Number < flights[j].Number
		})
		var later []world.Flight
		for _, f := range flights {
			if f.DepMin >= 12*60 {
				later = append(later, f)
			}
		}
		n, done := 0, 0
		var cancelled world.Flight
		for _, info := range airline.Actions {
			if info.Class == "" {
				continue
			}
			f := later[n*7]
			n++
			args := map[string]any{"kind": info.Kind, "flight": f.Carrier + f.Number, "board": f.From}
			for _, fd := range info.Fields {
				if fd.Name == "minutes" {
					args["minutes"] = 30
				}
			}
			for i := 0; i < 2; i++ {
				out, refused := b.call("act", args)
				moves, _ := out["moves"].([]any)
				switch {
				case refused != "":
					// A refusal: the lever changed nothing, and says why.
				case out["ok"] == airline.NoMove || len(moves) == 0:
					t.Errorf("the lever %s of the class %s, call %d, answered %v with no move", info.Kind, info.Class, i+1, out)
				default:
					done++
					if info.Kind == "cancel" {
						cancelled = f
					}
				}
			}
		}
		if n != 16 || done == 0 {
			t.Errorf("%d levers name a class and %d calls were done with a move: the test was written for 16 levers, and 1 call or more is done", n, done)
		}
		if cancelled.Number == "" {
			t.Fatal("no flight was cancelled")
		}
		// A lever of the class flight that needs no more than the flight
		// asks the machine of the flight first. To put a flight back is
		// the 1 move of a cancelled flight, so reinstate is not in this
		// list. A swap needs its second aircraft before it asks. A lever
		// of another class (a cabin, a crew member, a slot, an aircraft)
		// asks the machine of its own thing.
		asked := 0
		for _, info := range airline.Actions {
			if string(info.Class) != "flight" || info.Kind == "reinstate" {
				continue
			}
			more := false
			for _, fd := range info.Fields {
				if !fd.Optional && fd.Name != "flight" && fd.Name != "board" && fd.Name != "minutes" {
					more = true
				}
			}
			if more {
				continue
			}
			asked++
			args := map[string]any{"kind": info.Kind, "flight": cancelled.Carrier + cancelled.Number, "board": cancelled.From, "minutes": 30}
			if info.Kind != "retime" {
				delete(args, "minutes")
			}
			out, refused := b.call("act", args)
			r, _ := out["refusal"].(map[string]any)
			subject := cancelled.Carrier + cancelled.Number + " from " + cancelled.From
			if want := "flight " + subject + " is cancelled and cannot " + info.Kind + ". It can: reinstate."; refused != want || r["class"] != "flight" || r["subject"] != subject || r["is"] != "cancelled" || r["asked"] != info.Kind || fmt.Sprint(r["can"]) != "[reinstate]" {
				t.Errorf("%s on a cancelled flight answered %q with %v, want %q with its fields", info.Kind, refused, r, want)
			}
		}
		if asked != 3 {
			t.Errorf("%d levers asked the machine of a cancelled flight: the test was written for 3 (cancel, retime, substitute)", asked)
		}
	})
	t.Run("a departure has its cabin's counts, the fares of a child and the layout of its aircraft", func(t *testing.T) {
		b.t = t
		// A flight of the carrier that leaves after 1400, through 3 tools.
		// The world has carriers of the United Kingdom, France and Germany:
		// each trip has the international fares of a child and an infant,
		// 75 %, 10 % on a lap and 75 % in a seat (laws.KindRuleOf).
		//
		// The layout of the aircraft is the seats of each cabin from the
		// front, as C12Y138, and its figures add up to the seats of the
		// flight. The tools flights and aircraft have it.
		//
		// The main cabin has seats, a limit and a count of the bookings.
		// The capacity lever holds the limit at 3 under the seats: the
		// answer is done with a move of the cabin, and the tool then reads
		// that limit, held. The lift lever takes the hold off.
		var f world.Flight
		for _, g := range b.sim.Flights[b.code] {
			if g.DepMin >= 14*60 && (f.Number == "" || g.DepMin < f.DepMin || (g.DepMin == f.DepMin && g.Number < f.Number)) {
				f = g
			}
		}
		at := map[string]any{"flight": f.Carrier + f.Number, "board": f.From}
		main := func() map[string]any {
			t.Helper()
			out, refused := b.call("rm_flight", at)
			if refused != "" {
				t.Fatalf("rm_flight for %v: %s", at, refused)
			}
			if want := map[string]any{"market": "international", "child": 0.75, "lap_infant": 0.1, "seat_infant": 0.75}; !reflect.DeepEqual(out["kinds"], want) {
				t.Errorf("rm_flight has the fares of the kinds %v, want %v", out["kinds"], want)
			}
			cabins, _ := out["cabins"].([]any)
			for _, c := range cabins {
				if cab, _ := c.(map[string]any); cab["cabin"] == "Y" {
					return cab
				}
			}
			t.Fatalf("rm_flight for %v has no main cabin: %v", at, out["cabins"])
			return nil
		}
		layout := regexp.MustCompile(`^(?:[FCWY]\d+)+$`)
		figures := regexp.MustCompile(`\d+`)
		adds := func(cabins any, seats float64) bool {
			text, _ := cabins.(string)
			sum := 0
			for _, x := range figures.FindAllString(text, -1) {
				n, _ := strconv.Atoi(x)
				sum += n
			}
			return layout.MatchString(text) && float64(sum) == seats
		}
		state, refused := b.call("flights", map[string]any{"find": at["flight"], "limit": 200})
		found := false
		list, _ := state["flights"].([]any)
		for _, x := range list {
			if fl, _ := x.(map[string]any); fl["flight"] == at["flight"] && fl["from"] == at["board"] {
				found = true
				if seats, _ := fl["seats"].(float64); !adds(fl["cabins"], seats) {
					t.Errorf("flights has the layout %v for %v seats: want the seats of each cabin, which add up", fl["cabins"], fl["seats"])
				}
			}
		}
		if refused != "" || !found {
			t.Errorf("the tool flights has no %v (%d flights) %s", at, len(list), refused)
		}
		// The tool aircraft has lists of aircraft. A list that has the
		// layout has it in each row, and 1 list or more has it. The list
		// of the checks that are due has the tail and the type alone.
		fleet, refused := b.call("aircraft", map[string]any{})
		tails := 0
		var keys []string
		for key, v := range fleet {
			keys = append(keys, key)
			rows, _ := v.([]any)
			with, bad := 0, ""
			for _, x := range rows {
				a, _ := x.(map[string]any)
				if a["tail"] == nil {
					continue
				}
				if a["cabins"] != nil {
					with++
				}
				if bad == "" && !layout.MatchString(fmt.Sprint(a["cabins"])) {
					bad = fmt.Sprintf("%v has the layout %v", a["tail"], a["cabins"])
				}
			}
			if tails += with; with > 0 && bad != "" {
				t.Errorf("in the list %s of the tool aircraft, %s", key, bad)
			}
		}
		if refused != "" || tails == 0 {
			t.Errorf("the tool aircraft has no aircraft with a layout in its lists %v %s", keys, refused)
		}
		cab := main()
		seats, _ := cab["seats"].(float64)
		if seats < 50 || cab["limit_held"] == true {
			t.Fatalf("the main cabin of %v is %v: want 50 seats or more and no hold", at, cab)
		}
		hold := map[string]any{"kind": "capacity", "flight": at["flight"], "board": at["board"], "count": int(seats) - 3}
		out, refused := b.call("act", hold)
		moves, _ := out["moves"].([]any)
		if refused != "" || out["ok"] != "done" || len(moves) == 0 || moves[0].(map[string]any)["class"] != "cabin" {
			t.Fatalf("the capacity lever answered %v %s, want done with a move of the cabin", out, refused)
		}
		if cab = main(); cab["limit"] != seats-3 || cab["limit_held"] != true {
			t.Errorf("after the hold the main cabin has the limit %v, held %v: want %v, held", cab["limit"], cab["limit_held"], seats-3)
		}
		if out, refused := b.call("act", map[string]any{"kind": "lift", "flight": at["flight"], "board": at["board"]}); refused != "" || out["ok"] != "done" {
			t.Fatalf("the lift lever answered %v %s", out, refused)
		}
		if cab = main(); cab["limit_held"] == true {
			t.Errorf("after the lift the main cabin is %v, want no hold", cab)
		}
	})
	t.Run("a flight has the times that each party holds, and an aircraft its line", func(t *testing.T) {
		b.t = t
		// A flight of the carrier that leaves after 1500, through 3 tools.
		// Before a telling times_held has no party. The model gives the
		// flight 30 minutes with the retime lever: the carrier tells each
		// party, and each holds the new time and agrees with the plan.
		//
		// The tool flights has the aircraft of the flight. Its line has 7
		// days, and the flight is a leg of the day that the world flies.
		// The schedule of this world has 1 line for each day: by_week is
		// false.
		var f world.Flight
		for _, g := range b.sim.Flights[b.code] {
			if g.DepMin >= 15*60 && (f.Number == "" || g.DepMin < f.DepMin || (g.DepMin == f.DepMin && g.Number < f.Number)) {
				f = g
			}
		}
		at := map[string]any{"flight": f.Carrier + f.Number, "board": f.From}
		hhmm := func(m int) string { return fmt.Sprintf("%02d%02d", (m/60)%24, m%60) }
		before, refused := b.call("times_held", at)
		if parties, _ := before["parties"].([]any); refused != "" || before["told"] != false || len(parties) != 0 || before["std"] != hhmm(f.DepMin) {
			t.Fatalf("before a telling times_held answered %v %s, want no party and the schedule %s", before, refused, hhmm(f.DepMin))
		}
		if out, refused := b.call("act", map[string]any{"kind": "retime", "flight": at["flight"], "board": at["board"], "minutes": 30}); refused != "" {
			t.Fatalf("the retime: %v %s", out, refused)
		}
		after, refused := b.call("times_held", at)
		parties, _ := after["parties"].([]any)
		names := map[string]bool{}
		for _, x := range parties {
			p, _ := x.(map[string]any)
			names[fmt.Sprint(p["party"])] = true
			if p["holds"] != "holds a new time" || p["dep"] != hhmm(f.DepMin+30) || p["agrees"] != true {
				t.Errorf("after the retime the party %v holds %v at %v and agrees %v: want a new time, %s, and true", p["party"], p["holds"], p["dep"], p["agrees"], hhmm(f.DepMin+30))
			}
		}
		if refused != "" || after["told"] != true || after["leaves"] != hhmm(f.DepMin+30) || !names["departure control"] || !names["distribution"] {
			t.Errorf("after the retime times_held answered %v %s, want departure control and distribution at %s", after, refused, hhmm(f.DepMin+30))
		}
		state, _ := b.call("flights", map[string]any{"find": at["flight"], "limit": 200})
		tail := ""
		list, _ := state["flights"].([]any)
		for _, x := range list {
			if fl, _ := x.(map[string]any); fl["flight"] == at["flight"] && fl["from"] == at["board"] {
				tail = fmt.Sprint(fl["tail"])
			}
		}
		line, refused := b.call("aircraft", map[string]any{"tail": tail})
		week, _ := line["week"].([]any)
		flies, today := false, 0
		for _, x := range week {
			day, _ := x.(map[string]any)
			if day["today"] == true {
				today++
				legs, _ := day["legs"].([]any)
				for _, l := range legs {
					if leg, _ := l.(map[string]any); leg["flight"] == at["flight"] && leg["from"] == at["board"] {
						flies = true
					}
				}
			}
		}
		if refused != "" || tail == "" || len(week) != 7 || today != 1 || !flies || line["by_week"] != false {
			t.Errorf("the line of the aircraft %q is %v %s: want 7 days, 1 of them today with %v among its legs, and by_week false", tail, line, refused, at["flight"])
		}
	})
	t.Run("the tool laws has each law of the carrier and of the world", func(t *testing.T) {
		b.t = t
		// For the carrier of the seat: C1, N1 and the 7 laws of the picture
		// of its day, 9 laws, each with what it says and its counts. With
		// world true: each law of the operator's report, which has those 9
		// names and the law of the cabins, L14.
		names := func(out map[string]any) []string {
			var got []string
			list, _ := out["laws"].([]any)
			for _, x := range list {
				l, _ := x.(map[string]any)
				if _, counted := l["checked"].(float64); !counted || l["about"] == "" || l["breaches"] == nil {
					t.Errorf("the law %v has no words or no count: %v", l["law"], l)
				}
				got = append(got, fmt.Sprint(l["law"]))
			}
			return got
		}
		own, refused := b.call("laws", map[string]any{})
		if want := []string{"C1", "N1", "L1", "L2", "L3", "L4", "L5", "L6", "L7"}; refused != "" || own["of"] != b.code || !reflect.DeepEqual(names(own), want) {
			t.Errorf("the tool laws answered %v %s for %s, want the laws %v", own, refused, b.code, want)
		}
		all, refused := b.call("laws", map[string]any{"world": true})
		got := strings.Join(names(all), " ")
		for _, law := range []string{"C1", "N1", "L1", "L7", "L14"} {
			if !strings.Contains(" "+got+" ", " "+law+" ") {
				t.Errorf("the laws of the world are %q, want %s among them", got, law)
			}
		}
		if refused != "" || all["of"] != "the world" {
			t.Errorf("the tool laws with world true answered of %v %s", all["of"], refused)
		}
	})
	t.Run("the crew levers move a crew member", func(t *testing.T) {
		b.t = t
		// The clock is held at 0600. The model adds a sick-out of its own
		// carrier with the tool inject: 1 member in 2 of those who have
		// not reported calls in sick, and the plan expects to cancel the
		// flights that no reserve on call takes, for crew. For such a
		// flight that leaves an airport which is no crew base the model
		// positions a reserve crew, and for one that leaves a crew base it
		// calls a standby crew. Each answer is done with 2 moves: a crew
		// member from on reserve to on duty, and the flight from uncovered
		// to scheduled. The test takes the first flight that each lever
		// moves, and does not name it: who is sick is by the date. A
		// flight that the lever does not take is refused with a sentence.
		if out, refused := b.call("inject", map[string]any{"kind": "sickout", "carrier": b.code, "rate": 0.5}); refused != "" {
			t.Fatalf("the sick-out of %s: %v %s", b.code, out, refused)
		}
		flights := append([]world.Flight(nil), b.sim.Flights[b.code]...)
		sort.Slice(flights, func(i, j int) bool {
			if flights[i].DepMin != flights[j].DepMin {
				return flights[i].DepMin < flights[j].DepMin
			}
			return flights[i].Number+flights[i].From < flights[j].Number+flights[j].From
		})
		classes := map[string]int{}
		defer func() {
			if classes["flight"] == 0 || classes["crew member"] == 0 {
				t.Errorf("the refusals were of the classes %v: want some of a flight and some of a crew member", classes)
			}
		}()
		for _, kind := range []string{"position", "reserves"} {
			tried, found := 0, false
			for _, f := range flights {
				if f.DepMin <= 10*60 {
					continue
				}
				tried++
				out, refused := b.call("act", map[string]any{"kind": kind, "flight": f.Carrier + f.Number, "board": f.From})
				if refused != "" {
					// Each refusal is that of a machine: the flight's, for
					// a flight that has its crew or cannot have one, or
					// the crew member's, when no reserve is free.
					r, _ := out["refusal"].(map[string]any)
					switch r["class"] {
					case "flight":
						if r["asked"] != "be covered" || r["subject"] != f.Carrier+f.Number+" from "+f.From || r["is"] == nil {
							t.Errorf("%s for %s%s: the refusal of the flight is %v", kind, f.Carrier, f.Number, r)
						}
					case "crew member":
						if r["asked"] != "be called out" || r["is"] != "on reserve" || r["why"] == nil || !reflect.DeepEqual(r["can"], []any{"reserves", "position"}) {
							t.Errorf("%s for %s%s: the refusal of the crew member is %v", kind, f.Carrier, f.Number, r)
						}
					default:
						t.Errorf("%s for %s%s is refused with no machine: %v %s", kind, f.Carrier, f.Number, out, refused)
					}
					classes[fmt.Sprint(r["class"])]++
					continue
				}
				found = true
				subject := f.Carrier + f.Number + " from " + f.From
				moves, _ := out["moves"].([]any)
				if out["ok"] != "done" || len(moves) != 2 {
					t.Fatalf("%s for %s answered %v, want done with 2 moves", kind, subject, out)
				}
				member, _ := moves[0].(map[string]any)
				flight, _ := moves[1].(map[string]any)
				if want := map[string]any{"class": "flight", "subject": subject, "was": "uncovered", "on": "be covered", "is": "scheduled", "what": flight["what"]}; !reflect.DeepEqual(flight, want) {
					t.Errorf("%s: the move of the flight is %v, want %v", kind, flight, want)
				}
				of := map[string]string{"position": "a reserve crew of ", "reserves": "a reserve crew at " + f.From + " for " + subject}[kind]
				if member["class"] != "crew member" || member["was"] != "on reserve" || member["on"] != "be called out" || member["is"] != "on duty" ||
					!strings.HasPrefix(fmt.Sprint(member["subject"]), of) || !strings.HasSuffix(fmt.Sprint(member["subject"]), " for "+subject) {
					t.Errorf("%s: the move of the crew member is %v, want %q from on reserve to on duty by a call", kind, member, of)
				}
				break
			}
			if !found {
				t.Errorf("the lever %s moved no crew member: %d flights were tried", kind, tried)
			}
		}
	})
	t.Run("a session holds 1 seat", func(t *testing.T) {
		second, ctx := b.session()
		call := func(tool string, args map[string]any) (map[string]any, string) {
			t.Helper()
			return callOn(t, second, ctx, tool, args)
		}
		holderOf := func(code string) string {
			t.Helper()
			out, refused := call("lobby", nil)
			if refused != "" {
				t.Fatalf("the lobby: %s", refused)
			}
			rows, _ := out["carriers"].([]any)
			for _, r := range rows {
				m, _ := r.(map[string]any)
				if m["code"] != code {
					continue
				}
				seat, _ := m["seat"].(map[string]any)
				holder, _ := seat["holder"].(string)
				return holder
			}
			t.Fatalf("the lobby has no %s", code)
			return ""
		}
		// A session with no seat changes nothing, and is told what to do.
		if _, refused := call("act", map[string]any{"carrier": b.other, "kind": "solve"}); !strings.Contains(refused, "this session holds no seat and no role, and this tool changes "+b.other+": call take_seat for "+b.other+" first") {
			t.Errorf("a lever of a session with no seat answered %q", refused)
		}
		if _, refused := call("take_seat", map[string]any{"carrier": "", "holder": "a second model"}); !strings.Contains(refused, `"" is not the code of a carrier`) {
			t.Errorf("take_seat with no carrier answered %q", refused)
		}
		if _, refused := call("take_seat", map[string]any{"carrier": b.other, "holder": "a second model"}); refused != "" {
			t.Fatalf("the second seat was not taken: %s", refused)
		}
		// Until 31 December 2026 the second take_seat was taken: the token
		// of the first seat was lost, and nobody could release that seat.
		if _, refused := call("take_seat", map[string]any{"carrier": b.code, "holder": "a second model"}); !strings.Contains(refused, "this session holds "+b.other+": a session holds 1 seat or 1 role") {
			t.Errorf("a second take_seat in 1 session answered %q", refused)
		}
		if _, refused := call("take_role", map[string]any{"carrier": b.code, "token": "a token"}); !strings.Contains(refused, "this session holds "+b.other) {
			t.Errorf("take_role in a session with a seat answered %q", refused)
		}
		if got := holderOf(b.other); got != "a second model" {
			t.Errorf("the lobby says that %q holds %s", got, b.other)
		}
		if _, refused := call("release_seat", nil); refused != "" {
			t.Fatalf("the release: %s", refused)
		}
		if got := holderOf(b.other); got != "" {
			t.Errorf("the lobby says that %q holds %s after the release", got, b.other)
		}
		if _, refused := call("take_seat", map[string]any{"carrier": b.other, "holder": "a third model"}); refused != "" {
			t.Errorf("the seat that was released is not free: %s", refused)
		}
		call("release_seat", nil)
	})
}

// openLevers is the fields of levers that take a value that is no value
// and say "done", each with the stream that has the lever. The guard does
// not fail for them. An entry that is not needed fails the guard, so the
// list is the list of what is open, and each fix takes its line out.
var openLevers = map[string]string{}

// No lever says "done" for an argument that is no value. For each lever
// of the table, and each field of it, the call has a right value in each
// other field and a value that is no value in that one: the text ZZ9~ in
// a field of text, and -7 in a field that is a number. The world refuses
// each such call. A field of free text (reason) takes each text, and the
// plan is held by its own reader.
//
// How far this goes. It finds a field that the world reads and does not
// check, and a field that the world does not read. It does not find a
// number that is in the range of numbers and out of the range of the
// thing, such as a delay of 100000 minutes. It does not hold a lever
// whose right call the world refuses on this world for another cause (no
// frequent flyer programme, a flight that is not cancelled): the refusal
// then says nothing of the field.
func TestNoLeverSaysDoneForAnArgumentThatIsNoValue(t *testing.T) {
	b := bootWorld(t)
	if _, refused := b.call("take_seat", map[string]any{"carrier": b.code, "holder": "the model"}); refused != "" {
		t.Fatalf("the seat of %s was not taken: %s", b.code, refused)
	}
	// 2 flights of the carrier that leave last, on 2 aircraft.
	flights := append([]world.Flight(nil), b.sim.Flights[b.code]...)
	sort.Slice(flights, func(i, j int) bool {
		if flights[i].DepMin != flights[j].DepMin {
			return flights[i].DepMin > flights[j].DepMin
		}
		return flights[i].Number < flights[j].Number
	})
	f, g := flights[0], flights[1]
	for _, x := range flights[1:] {
		if x.Tail != f.Tail {
			g = x
			break
		}
	}
	right := func(lever string, fd airline.Field) any {
		switch fd.Name {
		case "flight":
			return f.Carrier + f.Number
		case "board":
			if lever == "standby" {
				return f.From
			}
			return f.From
		case "from":
			return f.From
		case "to":
			return f.To
		case "tail":
			return f.Tail
		case "with":
			return g.Carrier + g.Number
		case "with_board":
			return g.From
		case "class":
			if len(fd.Options) > 0 {
				return "Y"
			}
			return "K"
		case "floor":
			return "Q"
		case "days":
			return "135"
		case "unit":
			if lever == "brand" {
				return "BASIC"
			}
		}
		for _, o := range fd.Options {
			if o != "" {
				return o
			}
		}
		if fd.Type == "number" {
			switch fd.Name {
			case "multiplier", "protect", "overbook":
				return 0.9
			case "price", "check_in", "overflow", "step":
				return 0.5
			case "minutes":
				return 60
			}
			return 2
		}
		if fd.Hint != "" {
			return fd.Hint
		}
		return "X"
	}
	seen := map[string]bool{}
	tried := 0
	for _, info := range airline.Actions {
		for _, wrong := range info.Fields {
			if wrong.Name == "reason" || wrong.Name == "plan" {
				continue
			}
			args := map[string]any{"kind": info.Kind}
			for _, fd := range info.Fields {
				if fd.Name == "reason" || fd.Name == "plan" {
					continue
				}
				// A lever with a choice of 1 of 2 ways takes the fields of 1
				// way: the status alone clears, and a ferry is for a flight
				// or for a tail.
				if fd.Name == "status" && fd.Optional && wrong.Name != "status" {
					continue
				}
				if (info.Kind == "ferry" || info.Kind == "swap") && (fd.Name == "tail" || fd.Name == "to") && (wrong.Name == "flight" || wrong.Name == "board") {
					continue
				}
				if (info.Kind == "ferry" || info.Kind == "swap") && (fd.Name == "flight" || fd.Name == "board") && wrong.Name != "flight" && wrong.Name != "board" {
					continue
				}
				if info.Kind == "strategy" && (fd.Name == "flight" || fd.Name == "board") && wrong.Name != "flight" && wrong.Name != "board" {
					continue
				}
				if info.Kind == "strategy" && (fd.Name == "from" || fd.Name == "to") && (wrong.Name == "flight" || wrong.Name == "board") {
					continue
				}
				// A world with no calendar refuses each order that has days.
				if info.Kind == "grow" && fd.Name == "days" && wrong.Name != "days" {
					continue
				}
				args[fd.Name] = right(info.Kind, fd)
			}
			if wrong.Type == "number" {
				args[wrong.Name] = -7
			} else {
				args[wrong.Name] = "ZZ9~"
			}
			tried++
			out, refused := b.call("act", args)
			key := info.Kind + "." + wrong.Name
			if refused != "" {
				continue
			}
			seen[key] = true
			if openLevers[key] == "" {
				t.Errorf("the lever %s said done for %s = %v: %v\n the call: %v", info.Kind, wrong.Name, args[wrong.Name], out["result"], args)
			}
		}
	}
	for key, whose := range openLevers {
		if !seen[key] {
			t.Errorf("%s is in the list of the open levers (%s), and the world refuses it now: take it out", key, whose)
		}
	}
	// The count by hand: the table has 118 fields, of which 2 are a reason
	// and 1 the plan. The lever divider has 3 of them: flight, board and
	// row.
	if tried != 115 {
		t.Errorf("the guard tried %d fields of levers, want 115", tried)
	}
}
