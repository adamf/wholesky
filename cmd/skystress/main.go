// skystress drives a running world through its pages, its levers and its
// run controls at once. It reports the slowest call of each kind, the
// calls that timed out, how far the day's loop fell behind the clock, and
// the longest time the clock stood still when it was meant to run.
//
// It is how the lock-ups in docs/lock-ups.md were found. Start a world
// with a link secret and a profiler, run this against it across at least
// 1 midnight, and read the goroutines of the world when a call times
// out:
//
//	skyd -world world.json -fill 0.8 -warp 360 -link-secret demo -pprof 127.0.0.1:6060
//	go run ./cmd/skystress -world http://127.0.0.1:8090 -secret demo -dur 9m
//	curl -s '127.0.0.1:6060/debug/pprof/goroutine?debug=2'
//
// It takes seats, cancels flights and closes airports: point it at a
// world that is there to be tested.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	world  = flag.String("world", "http://127.0.0.1:8090", "the world")
	secret = flag.String("secret", "demo", "the operator's key")
	dur    = flag.Duration("dur", 5*time.Minute, "how long")
	nseats = flag.Int("seats", 6, "seats to take")
	pace   = flag.Int("warp", 360, "the pace the operator comes back to")
	client = &http.Client{Timeout: 60 * time.Second}
)

type stat struct {
	n, errs, timeouts, s5xx int
	max, sum                time.Duration
	last                    string
}

var (
	mu    sync.Mutex
	stats = map[string]*stat{}
)

func do(ctx context.Context, method, label, path string, body any, hdr map[string]string) (int, []byte) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, *world+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	start := time.Now()
	resp, err := client.Do(req)
	var out []byte
	code := 0
	if err == nil {
		out, _ = io.ReadAll(io.LimitReader(resp.Body, 256<<20))
		resp.Body.Close()
		code = resp.StatusCode
	}
	took := time.Since(start)
	if ctx.Err() != nil {
		return code, out
	}
	mu.Lock()
	st := stats[label]
	if st == nil {
		st = &stat{}
		stats[label] = st
	}
	st.n++
	st.sum += took
	if took > st.max {
		st.max = took
	}
	if err != nil {
		st.errs++
		if strings.Contains(err.Error(), "Timeout") || strings.Contains(err.Error(), "deadline") {
			st.timeouts++
		}
		st.last = err.Error()
	} else if code >= 500 {
		st.s5xx++
		st.last = fmt.Sprintf("%d %s", code, strings.TrimSpace(string(out[:min(len(out), 160)])))
	}
	mu.Unlock()
	return code, out
}

type flight struct{ Carrier, Number, From, To string }

func main() {
	flag.Parse()
	ctx, cancel := context.WithTimeout(context.Background(), *dur)
	defer cancel()
	op := map[string]string{"X-Skyd-Secret": *secret}

	var lobby struct {
		Carriers []struct {
			Code     string `json:"code"`
			Hub      string `json:"hub"`
			External bool   `json:"external"`
			World    string `json:"world"`
		} `json:"carriers"`
	}
	_, b := do(ctx, "GET", "GET carriers.json", "/carriers.json", nil, nil)
	json.Unmarshal(b, &lobby)
	var man struct {
		Flights []flight `json:"flights"`
	}
	_, b = do(ctx, "GET", "GET manifest", "/world/manifest.json", nil, nil)
	json.Unmarshal(b, &man)
	byCarrier := map[string][]flight{}
	for _, f := range man.Flights {
		byCarrier[f.Carrier] = append(byCarrier[f.Carrier], f)
	}
	type seat struct {
		code, hub, token string
	}
	var seats []seat
	var codes []string
	for _, c := range lobby.Carriers {
		if c.World != "" || c.External || len(byCarrier[c.Code]) == 0 {
			continue
		}
		codes = append(codes, c.Code)
		if len(seats) < *nseats {
			_, b := do(ctx, "POST", "POST take", "/carrier/"+c.Code+"/take", map[string]string{"holder": "stress " + c.Code, "kind": "model", "model": "stress"}, nil)
			var t struct {
				Token string `json:"token"`
			}
			json.Unmarshal(b, &t)
			if t.Token != "" {
				seats = append(seats, seat{c.Code, c.Hub, t.Token})
			}
		}
	}
	fmt.Printf("carriers %d, flights %d, seats %d\n", len(codes), len(man.Flights), len(seats))
	if len(codes) == 0 {
		fmt.Println("no carriers: is the world up?")
		return
	}
	depts := []string{"ops", "crew", "slots", "ground", "pricing", "noc", "labour", "network"}
	for _, s := range seats {
		for _, d := range depts {
			do(ctx, "POST", "POST departments", "/carrier/"+s.code+"/departments", map[string]any{"department": d, "manual": true}, map[string]string{"X-Seat-Token": s.token})
		}
	}
	pick := func(r *rand.Rand, code string) flight {
		fl := byCarrier[code]
		return fl[r.Intn(len(fl))]
	}
	var wg sync.WaitGroup
	spawn := func(f func(r *rand.Rand)) {
		wg.Add(1)
		seed := rand.Int63()
		go func() { defer wg.Done(); f(rand.New(rand.NewSource(seed))) }()
	}
	nap := func(d time.Duration) bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(d):
			return true
		}
	}

	// Readers: every page's data.
	pagesOf := []string{"/carriers.json", "/world.json", "/runs.json", "/fares.json", "/eye/planes.json", "/eye/world.json", "/stats/data.json", "/fleet/nodes.json",
		"/dayplan.json", "/economy.json", "/invariants.json", "/settlement.json", "/billing.json", "/agencies.json", "/ventures.json", "/recordings.json", "/worlds.json", "/", "/runs", "/ops/"}
	per := []string{"state", "finance", "growth", "inbox", "noc", "rm", "tape", "turn", "economy", "crew", "pack"}
	for i := 0; i < 10; i++ {
		spawn(func(r *rand.Rand) {
			for ctx.Err() == nil {
				if r.Intn(3) == 0 {
					p := pagesOf[r.Intn(len(pagesOf))]
					do(ctx, "GET", "GET "+p, p, nil, nil)
				} else {
					code := codes[r.Intn(len(codes))]
					k := per[r.Intn(len(per))]
					path := "/carrier/" + code + "/" + k
					if k == "rm" && r.Intn(2) == 0 {
						f := pick(r, code)
						path += "/flight?flight=" + f.Carrier + f.Number + "&board=" + f.From
						k = "rm/flight"
					}
					do(ctx, "GET", "GET carrier/"+k, path, nil, nil)
				}
				nap(time.Duration(20+r.Intn(60)) * time.Millisecond)
			}
		})
	}
	// Pages too: they are built on each request.
	spawn(func(r *rand.Rand) {
		for ctx.Err() == nil {
			code := codes[r.Intn(len(codes))]
			for _, p := range []string{"/ops/", "/rm/", "/noc/", "/replay/"} {
				do(ctx, "GET", "GET page "+p, p+code, nil, nil)
			}
			nap(500 * time.Millisecond)
		}
	})
	// Each seat answers what it is asked and pulls levers.
	for _, s := range seats {
		tok := map[string]string{"X-Seat-Token": s.token}
		spawn(func(r *rand.Rand) {
			for ctx.Err() == nil {
				_, b := do(ctx, "GET", "GET carrier/inbox", "/carrier/"+s.code+"/inbox", nil, tok)
				var in struct {
					Decisions []struct {
						ID      string `json:"id"`
						Options []struct {
							Key string `json:"key"`
						} `json:"options"`
					} `json:"items"`
				}
				json.Unmarshal(b, &in)
				for _, d := range in.Decisions {
					if len(d.Options) > 0 && r.Intn(3) > 0 {
						do(ctx, "POST", "POST decide", "/carrier/"+s.code+"/decide", map[string]string{"id": d.ID, "option": d.Options[r.Intn(len(d.Options))].Key}, tok)
					}
				}
				nap(time.Duration(400+r.Intn(800)) * time.Millisecond)
			}
		})
		spawn(func(r *rand.Rand) {
			f64 := func(v float64) *float64 { return &v }
			str := func(v string) *string { return &v }
			for ctx.Err() == nil {
				f := pick(r, s.code)
				fl, board := f.Carrier+f.Number, f.From
				var a map[string]any
				switch r.Intn(22) {
				case 0:
					a = map[string]any{"kind": "retime", "flight": fl, "board": board, "minutes": 50}
				case 1:
					if r.Intn(4) == 0 {
						a = map[string]any{"kind": "cancel", "flight": fl, "board": board, "reason": "stress"}
					}
				case 2:
					a = map[string]any{"kind": "substitute", "flight": fl, "board": board}
				case 3:
					a = map[string]any{"kind": "class", "flight": fl, "board": board, "class": "Q", "status": []string{"closed", "open"}[r.Intn(2)]}
				case 4:
					a = map[string]any{"kind": "fares", "multiplier": 0.9 + r.Float64()*0.2}
				case 5:
					a = map[string]any{"kind": "fares", "multiplier": 0.9 + r.Float64()*0.2, "from": f.From, "to": f.To}
				case 6:
					a = map[string]any{"kind": "authorize", "flight": fl, "board": board, "class": "Q", "count": r.Intn(30)}
				case 7:
					a = map[string]any{"kind": "capacity", "flight": fl, "board": board, "count": 120 + r.Intn(40)}
				case 8:
					a = map[string]any{"kind": "lift", "flight": fl, "board": board}
				case 9:
					a = map[string]any{"kind": "strategy", "protect": f64(0.8 + r.Float64()*0.6)}
				case 10:
					a = map[string]any{"kind": "strategy", "overbook": f64(r.Float64()), "from": f.From, "to": f.To}
				case 11:
					a = map[string]any{"kind": "strategy", "floor": str("Q"), "flight": fl, "board": board}
				case 12:
					a = map[string]any{"kind": "forecaster", "policy": []string{"pickup", "record", "emsr", "lp"}[r.Intn(4)]}
				case 13:
					a = map[string]any{"kind": "ready", "flight": fl, "board": board}
				case 14:
					a = map[string]any{"kind": "reserves", "flight": fl, "board": board}
				case 15:
					a = map[string]any{"kind": "standby", "board": s.hub, "count": 2}
				case 16:
					a = map[string]any{"kind": "noc", "policy": []string{"wait", "thin", "cancel"}[r.Intn(3)]}
				case 17:
					a = map[string]any{"kind": "hedge", "policy": "swap", "count": 30, "minutes": 90}
				case 18:
					a = map[string]any{"kind": "grow", "from": f.From, "to": f.To, "policy": "320", "count": 1}
				case 19:
					do(ctx, "POST", "POST note", "/carrier/"+s.code+"/note", map[string]string{"text": "stress note"}, tok)
				case 20:
					do(ctx, "POST", "POST departments", "/carrier/"+s.code+"/departments", map[string]any{"department": depts[r.Intn(len(depts))], "manual": r.Intn(4) > 0}, tok)
				case 21:
					a = map[string]any{"kind": "channel", "choice": "gds", "unit": "tmc", "count": 1}
				}
				if a != nil {
					do(ctx, "POST", "POST act "+a["kind"].(string), "/carrier/"+s.code+"/act", a, tok)
				}
				nap(time.Duration(300+r.Intn(900)) * time.Millisecond)
			}
		})
	}
	if len(seats) > 0 {
		// The heavy calls: a trial of a strategy, and a projection.
		spawn(func(r *rand.Rand) {
			for ctx.Err() == nil {
				s := seats[r.Intn(len(seats))]
				do(ctx, "POST", "POST rm/whatif", "/carrier/"+s.code+"/rm/whatif", map[string]any{"overbook": 0.0, "days": 2}, map[string]string{"X-Seat-Token": s.token})
				nap(8 * time.Second)
			}
		})
		spawn(func(r *rand.Rand) {
			for ctx.Err() == nil {
				s := seats[r.Intn(len(seats))]
				do(ctx, "POST", "POST noc/project", "/carrier/"+s.code+"/noc/project", map[string]any{}, map[string]string{"X-Seat-Token": s.token})
				nap(12 * time.Second)
			}
		})
	}
	// The operator: runs, the pace, weather and a closed airport.
	spawn(func(r *rand.Rand) {
		scoring := []string{"score", "profit", "margin", "against autopilot"}
		for i := 0; ctx.Err() == nil; i++ {
			hub := lobby.Carriers[r.Intn(len(lobby.Carriers))].Hub
			do(ctx, "POST", "POST run/start", "/run/start", map[string]any{"name": fmt.Sprintf("stress %d", i), "days": 1 + i%2, "warp": *pace, "decision_window_seconds": 5, "scoring": scoring[i%4],
				"events": []map[string]any{{"day": 1, "at": "23:50", "kind": "weather", "airport": hub, "duration": 120, "factor": 0.5}, {"day": 2, "at": "06:00", "kind": "sickout", "carrier": codes[0], "rate": 0.2, "duration": 240}}}, op)
			if !nap(15 * time.Second) {
				return
			}
			do(ctx, "POST", "POST eye/time", "/eye/time", map[string]int{"warp": 600}, op)
			nap(6 * time.Second)
			do(ctx, "POST", "POST eye/time", "/eye/time", map[string]int{"warp": 0}, op)
			nap(3 * time.Second)
			do(ctx, "POST", "POST eye/time", "/eye/time", map[string]int{"warp": *pace}, op)
			do(ctx, "POST", "POST noc/inject", "/noc/inject", map[string]any{"kind": "weather", "airport": hub, "in": 60, "duration": 120, "factor": 0.4}, nil)
			do(ctx, "POST", "POST eye/chaos", "/eye/chaos", map[string]string{"action": "close", "airport": hub}, nil)
			nap(10 * time.Second)
			do(ctx, "POST", "POST eye/chaos", "/eye/chaos", map[string]string{"action": "reopen", "airport": hub}, nil)
			do(ctx, "POST", "POST run/event", "/run/event", map[string]any{"day": 1, "at": "23:55", "kind": "weather", "airport": hub, "duration": 60, "factor": 0.6}, op)
			nap(8 * time.Second)
			if i%3 == 2 {
				do(ctx, "POST", "POST run/stop", "/run/stop", map[string]any{}, op)
			}
		}
	})
	// Streams, one of them a browser that never reads.
	for i, p := range []string{"/eye/stream", "/eye/stream", "/carrier/" + codes[0] + "/events"} {
		spawn(func(r *rand.Rand) {
			req, _ := http.NewRequestWithContext(ctx, "GET", *world+p, nil)
			resp, err := (&http.Client{}).Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if i == 1 {
				<-ctx.Done()
				return
			}
			io.Copy(io.Discard, resp.Body)
		})
	}
	// The watch: does the clock move when it is meant to?
	var stood, longest time.Duration
	var worst string
	var holds, fails int
	var airborneMax int
	var behindMax float64
	var behindAt string
	spawn(func(r *rand.Rand) {
		quick := &http.Client{Timeout: 10 * time.Second}
		var lastPos float64 = -1
		var lastDay int64
		lastMove := time.Now()
		for ctx.Err() == nil {
			resp, err := quick.Get(*world + "/world.json")
			if err != nil {
				if ctx.Err() == nil {
					fails++
				}
				nap(time.Second)
				continue
			}
			var w struct {
				Pos      float64         `json:"pos"`
				Day      int64           `json:"day"`
				Warp     int             `json:"warp"`
				Hold     json.RawMessage `json:"hold"`
				Airborne int             `json:"airborne"`
				Behind   float64         `json:"behind_seconds"`
				BehindAt string          `json:"behind_at"`
			}
			json.NewDecoder(resp.Body).Decode(&w)
			resp.Body.Close()
			airborneMax = max(airborneMax, w.Airborne)
			if w.Behind > behindMax {
				behindMax, behindAt = w.Behind, w.BehindAt
			}
			held := len(w.Hold) > 0 && string(w.Hold) != "null"
			if held {
				holds++
			}
			if w.Pos != lastPos || w.Day != lastDay || w.Warp == 0 || held {
				lastPos, lastDay, lastMove = w.Pos, w.Day, time.Now()
			} else if d := time.Since(lastMove); d > longest {
				longest = d
				worst = fmt.Sprintf("day %d pos %.1f warp %d", w.Day, w.Pos, w.Warp)
			}
			_ = stood
			nap(time.Second)
		}
	})
	wg.Wait()

	var labels []string
	for l := range stats {
		labels = append(labels, l)
	}
	sort.Slice(labels, func(i, j int) bool { return stats[labels[i]].max > stats[labels[j]].max })
	fmt.Printf("\n%-34s %7s %8s %8s %5s %5s %5s  %s\n", "call", "n", "mean", "max", "err", "tmo", "5xx", "last failure")
	for _, l := range labels {
		s := stats[l]
		fmt.Printf("%-34s %7d %8s %8s %5d %5d %5d  %s\n", l, s.n, (s.sum / time.Duration(max(s.n, 1))).Round(time.Millisecond), s.max.Round(time.Millisecond), s.errs, s.timeouts, s.s5xx, s.last)
	}
	fmt.Printf("\nthe day's loop: most behind %.0f s (%s)\n", behindMax, behindAt)
	fmt.Printf("\nthe clock: longest stand with a pace and no hold %s (%s); samples in a hold %d; /world.json failures %d; most aircraft in the air %d\n", longest.Round(time.Second), worst, holds, fails, airborneMax)
}
