package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// The world against the laws. A small world is booted, a sequence of the
// commands that a seat and the autopilot have is given to it, and after
// each command the picture of the day is held against the laws
// (internal/laws). The sequences come from a seed. A sequence that breaks
// a law is made shorter, until no command of it can go, and printed with
// its seed.

// lawsManifest is the world of the laws: 1 carrier, 5 aircraft of 2 types
// and 20 flights. ORD is the hub. DEN has 8 of the 20 departures, and is
// the second crew base (workforce, bases). Each line joins: a leg leaves
// from where the leg before it lands.
//
//	N1 320: ORD-DEN 0600, DEN-ORD 0915, ORD-DEN 1230, DEN-ORD 1545
//	N2 320: DEN-ORD 0630, ORD-DEN 0945, DEN-ORD 1300, ORD-DEN 1615
//	N3 320: ORD-BOS 0700, BOS-ORD 0950, ORD-DEN 1300, DEN-ORD 1620
//	N4 E75: DEN-MSP 0700, MSP-DEN 0930, DEN-MSP 1210, MSP-DEN 1440
//	N5 E75: ORD-MSP 0800, MSP-DEN 1000, DEN-MSP 1230, MSP-ORD 1500
func lawsManifest() *world.Manifest {
	airport := func(iata string, lat, lon float64) world.Airport {
		return world.Airport{IATA: iata, ICAO: "K" + iata, Name: iata, City: iata, Country: "United States", Lat: lat, Lon: lon, TZ: "UTC"}
	}
	m := &world.Manifest{
		Airports: []world.Airport{airport("ORD", 41.98, -87.90), airport("DEN", 39.86, -104.67), airport("BOS", 42.36, -71.01), airport("MSP", 44.88, -93.22)},
		Carriers: []world.Carrier{{Designator: "UA", Name: "UA Airways", Country: "United States", ICAO: "UAL", Hub: "ORD", TTYAddress: "ORDRMUA", Format: "typeb", Transport: "tcp"}},
	}
	km := map[string]int{"ORD-DEN": 1430, "ORD-BOS": 1390, "DEN-MSP": 1090, "ORD-MSP": 540}
	n := 100
	leg := func(tail, typ string, seats int, from, to string, dep, block int) {
		d := km[from+"-"+to]
		if d == 0 {
			d = km[to+"-"+from]
		}
		n++
		m.Flights = append(m.Flights, world.Flight{Carrier: "UA", Number: fmt.Sprintf("%04d", n), From: from, To: to, DepMin: dep, ArrMin: dep + block, BlockMin: block,
			Equipment: typ, Seats: seats, KM: d, Tail: tail})
	}
	leg("N1", "320", 150, "ORD", "DEN", 6*60, 150)
	leg("N1", "320", 150, "DEN", "ORD", 9*60+15, 150)
	leg("N1", "320", 150, "ORD", "DEN", 12*60+30, 150)
	leg("N1", "320", 150, "DEN", "ORD", 15*60+45, 150)
	leg("N2", "320", 150, "DEN", "ORD", 6*60+30, 150)
	leg("N2", "320", 150, "ORD", "DEN", 9*60+45, 150)
	leg("N2", "320", 150, "DEN", "ORD", 13*60, 150)
	leg("N2", "320", 150, "ORD", "DEN", 16*60+15, 150)
	leg("N3", "320", 150, "ORD", "BOS", 7*60, 120)
	leg("N3", "320", 150, "BOS", "ORD", 9*60+50, 130)
	leg("N3", "320", 150, "ORD", "DEN", 13*60, 150)
	leg("N3", "320", 150, "DEN", "ORD", 16*60+20, 150)
	leg("N4", "E75", 76, "DEN", "MSP", 7*60, 110)
	leg("N4", "E75", 76, "MSP", "DEN", 9*60+30, 110)
	leg("N4", "E75", 76, "DEN", "MSP", 12*60+10, 110)
	leg("N4", "E75", 76, "MSP", "DEN", 14*60+40, 110)
	leg("N5", "E75", 76, "ORD", "MSP", 8*60, 80)
	leg("N5", "E75", 76, "MSP", "DEN", 10*60, 110)
	leg("N5", "E75", 76, "DEN", "MSP", 12*60+30, 110)
	leg("N5", "E75", 76, "MSP", "ORD", 15*60, 80)
	return m
}

var lawsTails = []string{"N1", "N2", "N3", "N4", "N5"}
var lawsAirports = []string{"ORD", "DEN", "BOS", "MSP"}

// lawsStart is the minute of the day at which a sequence begins: 0500.
const lawsStart = 5 * 60

// bootLaws boots the world of the laws at 0500 with its clock stopped,
// and a ground delay program at ORD from 1500 to 1900 with 1 arrival an
// hour: the 4 arrivals of those hours have slots. The world is stopped
// when the test ends.
func bootLaws(t testing.TB) *Sim {
	t.Helper()
	s, stop := bootLawsRun(t)
	t.Cleanup(stop)
	return s
}

// bootLawsRun is bootLaws for a test that boots many worlds: the caller
// stops each world when it has flown it, and the test holds no world
// after that. Until 31 December 2026 the walk stopped each world and the
// test still held each of them to its end, 600 for 300 sequences.
func bootLawsRun(t testing.TB) (*Sim, func()) {
	t.Helper()
	s, stop := bootLawsWorld(t, lawsManifest())
	if _, err := s.inject(context.Background(), nocEvent{Kind: "gdp", Airport: "ORD", Start: 15 * 60, Duration: 240, Called: 1}); err != nil {
		stop()
		t.Fatalf("the program at ORD: %v", err)
	}
	return s, stop
}

// bootLawsOf boots a small world of 1 carrier at 0500 with its clock
// stopped and no program. The world is stopped when the test ends.
func bootLawsOf(t testing.TB, m *world.Manifest) *Sim {
	t.Helper()
	s, stop := bootLawsWorld(t, m)
	t.Cleanup(stop)
	return s
}

// bootLawsWorld boots a small world of 1 carrier at 0500 with its clock
// stopped and no program. stop stops the world, 1 time.
func bootLawsWorld(t testing.TB, m *world.Manifest) (*Sim, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	s, err := Boot(ctx, m, Options{GDSCount: 1, IROPSInterval: time.Hour, DecisionWindow: 20 * time.Second, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	s.DSP = nil
	s.clock.Sync(time.Now(), lawsStart, 0)
	var once sync.Once
	return s, func() {
		once.Do(func() {
			s.Stop()
			cancel()
		})
	}
}

// lawCmd is 1 command of a sequence. It names its flights, its aircraft
// and its airport by their places in the lists of the world, and has the
// same meaning in each state of the day: a sequence with a command taken
// out is a sequence.
type lawCmd struct {
	Kind       string
	F, G, T, U int
	To, N      int
}

// The kinds of the commands, each with the lever or the desk that it is.
var lawKinds = []string{
	"clock",     // the day goes on N minutes: the loop flies the departures and announces the cancellations
	"swap",      // the swap lever, by 2 tails
	"ferry",     // the ferry lever, by tail and destination
	"ferryfor",  // the ferry lever, for a flight
	"position",  // the position lever
	"reserves",  // the reserves lever
	"cancel",    // the cancel lever
	"reinstate", // the reinstate lever
	"retime",    // the retime lever
	"subs",      // the lever that exchanges 2 slots
	"sick",      // a sick call of the crews
	"defect",    // an aircraft that goes technical before a flight
	"trial",     // a swap that the desk tries and takes back (dayplan.Recover)
	"desk",      // the desk of the hour: the checks and the aircraft that go home
	"solve",     // the desk that solves the day
}

func (c lawCmd) String() string {
	m := lawsManifest()
	f, g := m.Flights[c.F%len(m.Flights)], m.Flights[c.G%len(m.Flights)]
	t, u := lawsTails[c.T%len(lawsTails)], lawsTails[c.U%len(lawsTails)]
	switch c.Kind {
	case "clock":
		return fmt.Sprintf("clock +%d", c.N)
	case "swap", "trial":
		return fmt.Sprintf("%s %s %s", c.Kind, t, u)
	case "ferry":
		return fmt.Sprintf("ferry %s to %s", t, lawsAirports[c.To%len(lawsAirports)])
	case "reinstate", "retime":
		return fmt.Sprintf("%s %s +%d", c.Kind, flightName(f), c.N)
	case "subs":
		return fmt.Sprintf("subs %s with %s", flightName(f), flightName(g))
	case "sick", "desk", "solve":
		return c.Kind
	}
	return c.Kind + " " + flightName(f)
}

// lawCmds is the sequence of a seed.
func lawCmds(seed int64, n int) []lawCmd {
	r := rand.New(rand.NewSource(seed))
	out := make([]lawCmd, n)
	for i := range out {
		c := lawCmd{F: r.Intn(20), G: r.Intn(20), T: r.Intn(5), U: r.Intn(5), To: r.Intn(4), N: 15 * (1 + r.Intn(12))}
		// The clock, a cancellation and a swap come more than the others:
		// most faults need a day that has gone on and is out of place.
		switch k := r.Intn(len(lawKinds) + 9); {
		case k < len(lawKinds):
			c.Kind = lawKinds[k]
		case k < len(lawKinds)+4:
			c.Kind = "clock"
		case k < len(lawKinds)+7:
			c.Kind = "cancel"
		default:
			c.Kind = "swap"
		}
		if (c.Kind == "swap" || c.Kind == "trial") && r.Intn(4) > 0 {
			// 3 swaps of 4 are of 2 aircraft of 1 type: the plan refuses
			// the others. N1, N2 and N3 are of 1 type, and N4 and N5.
			if c.T < 3 {
				c.U = (c.T + 1 + r.Intn(2)) % 3
			} else {
				c.U = 7 - c.T
			}
		}
		out[i] = c
	}
	return out
}

// lawFinding is 1 violation that a command of a sequence made: it was not
// in the day before the command.
type lawFinding struct {
	Step int
	Cmd  lawCmd
	V    laws.Violation
}

func (f lawFinding) String() string { return fmt.Sprintf("after %d (%s): %s", f.Step+1, f.Cmd, f.V) }

// idle waits until no desk is at work: a desk decides beside the command
// that asked it.
func (s *Sim) idle() {
	for until := time.Now().Add(10 * time.Second); s.desksBusy.Load() > 0 && time.Now().Before(until); {
		time.Sleep(200 * time.Microsecond)
	}
}

// lawsRun is a world of the laws with a sequence under way.
type lawsRun struct {
	s    *Sim
	m    *world.Manifest
	now  int
	seen map[string]bool
	// pics is the picture after each command, for the second run of the
	// same commands (L11).
	pics  []laws.Picture
	found []lawFinding
}

func (r *lawsRun) note(step int, c lawCmd, vs []laws.Violation) {
	for _, v := range vs {
		// A violation stays in the day when it is made: it is counted for
		// the command that made it.
		k := string(v.Law) + " " + v.Subject
		if r.seen[k] {
			continue
		}
		r.seen[k] = true
		r.found = append(r.found, lawFinding{Step: step, Cmd: c, V: v})
	}
}

// do gives the world 1 command and holds the day against the laws.
func (r *lawsRun) do(step int, c lawCmd) {
	s, ctx := r.s, context.Background()
	w := seatWorld{s}
	f, g := r.m.Flights[c.F%len(r.m.Flights)], r.m.Flights[c.G%len(r.m.Flights)]
	t, u := lawsTails[c.T%len(lawsTails)], lawsTails[c.U%len(lawsTails)]
	before := s.lawsPictureAt("UA", r.now)
	act := func(a airline.Action) (string, error) { return w.Act(ctx, "UA", a) }
	number := f.Carrier + f.Number
	var said string
	var err error
	switch c.Kind {
	case "clock":
		r.now += c.N
		s.clock.Sync(time.Now(), float64(r.now), 0)
		// The loop: it announces a cancellation 2 hours before the time of
		// the flight, and flies each departure whose time has come.
		for _, h := range r.m.Flights {
			fate := s.fateOf(h)
			_, deciding := s.deciding.Load(dayplan.Key(h))
			if fate.Cancelled && !deciding && h.DepMin-cancelledBefore <= r.now {
				s.announceCancellation(ctx, s.Tenants["UA"], h, s.dateOf("UA"), fate.Reason)
			}
			if !fate.Cancelled && h.DepMin+fate.DepDelay <= r.now {
				s.fate.Depart(h, r.now)
			}
		}
	case "swap":
		said, err = act(airline.Action{Kind: "swap", Tail: t, With: u})
	case "ferry":
		said, err = act(airline.Action{Kind: "ferry", Tail: t, To: lawsAirports[c.To%len(lawsAirports)]})
	case "ferryfor":
		said, err = act(airline.Action{Kind: "ferry", Flight: number, Board: f.From})
	case "position", "reserves", "cancel":
		said, err = act(airline.Action{Kind: c.Kind, Flight: number, Board: f.From})
	case "reinstate", "retime":
		said, err = act(airline.Action{Kind: c.Kind, Flight: number, Board: f.From, Minutes: c.N})
	case "subs":
		said, err = act(airline.Action{Kind: "subs", Flight: number, Board: f.From, With: g.Carrier + g.Number, WithBoard: g.From})
	case "sick":
		said, err = s.inject(ctx, nocEvent{Kind: "sickout", Carrier: "UA", Rate: 0.15})
	case "defect":
		said, err = s.inject(ctx, nocEvent{Kind: "aog", Flight: number, Board: f.From})
	case "trial":
		// The desk tries a swap and takes it back with the same swap
		// (dayplan.Recover).
		if _, err = s.fate.Swap(r.m, "UA", t, u, r.now); err == nil {
			s.fate.Swap(r.m, "UA", t, u, r.now) //nolint:errcheck
		}
	case "desk":
		s.positionForTomorrow(ctx, "UA")
	case "solve":
		said, err = act(airline.Action{Kind: "solve"})
	}
	s.idle()
	after := s.lawsPictureAt("UA", r.now)
	r.note(step, c, laws.Check(after))
	// The machines: the change of each flight is a chain of moves.
	r.note(step, c, laws.Walked(before, after))
	done := err == nil
	if err != nil {
		said = "no: " + err.Error()
	}
	if os.Getenv("LAWS_SAY") != "" {
		fmt.Printf("%2d %s at %s: %s\n", step+1, c, laws.Clock(r.now), said)
	}
	switch c.Kind {
	case "cancel", "reinstate", "retime":
		r.note(step, c, laws.Answered(before, after, laws.Answer{Kind: c.Kind, Leg: lawID(f), Minutes: c.N, Done: done, Said: said}))
	case "subs":
		if done {
			r.note(step, c, laws.Exchanged(before, after, lawID(f), lawID(g)))
		}
	case "trial":
		r.note(step, c, laws.Same(laws.Trial, "after a swap that was tried and taken back", before, after))
	}
	// L8: the plan of each line is made again with no news.
	for _, tail := range lawsTails {
		s.fate.Replan(r.m, "UA", tail, r.now)
	}
	again := s.lawsPictureAt("UA", r.now)
	r.note(step, c, laws.Same(laws.Again, "after the plan was made again with no news", after, again))
	r.note(step, c, laws.Walked(after, again))
	r.pics = append(r.pics, again)
}

// flyLaws flies a sequence on a new world, and then on a second new world
// when twice is set: the 2 runs have the same picture after each command
// (L11). It returns the violations, each with the command that made it.
func flyLaws(t testing.TB, cmds []lawCmd, twice bool) []lawFinding {
	t.Helper()
	fly := func() *lawsRun {
		s, stop := bootLawsRun(t)
		r := &lawsRun{s: s, m: s.Manifest, now: lawsStart, seen: map[string]bool{}}
		// The world is stopped and let go when the sequence has flown: the
		// run keeps its pictures and its findings.
		defer func() {
			stop()
			r.s = nil
		}()
		r.note(-1, lawCmd{Kind: "boot"}, laws.Check(r.s.lawsPictureAt("UA", r.now)))
		for i, c := range cmds {
			r.do(i, c)
		}
		return r
	}
	a := fly()
	if !twice {
		return a.found
	}
	b := fly()
	for i := range cmds {
		a.note(i, cmds[i], laws.Same(laws.Choice, "in a second run of the same commands", a.pics[i], b.pics[i]))
	}
	sort.SliceStable(a.found, func(i, j int) bool { return a.found[i].Step < a.found[j].Step })
	return a.found
}

// shrinkLaws makes a sequence that breaks a law shorter: it ends at the
// command that made the violation, and each command before it is taken
// out when the law is broken without it.
func shrinkLaws(t testing.TB, cmds []lawCmd, law laws.Law) []lawCmd {
	breaks := func(seq []lawCmd) (int, bool) {
		for _, f := range flyLaws(t, seq, law == laws.Choice) {
			if f.V.Law == law {
				return f.Step, true
			}
		}
		return 0, false
	}
	step, ok := breaks(cmds)
	if !ok {
		return cmds
	}
	seq := append([]lawCmd(nil), cmds[:step+1]...)
	for i := len(seq) - 2; i >= 0; i-- {
		shorter := append(append([]lawCmd(nil), seq[:i]...), seq[i+1:]...)
		if _, ok := breaks(shorter); ok {
			seq = shorter
		}
	}
	return seq
}

// lawsOpen is the laws that the world does not obey yet after a kind of
// command, each with the fault that is its cause. The test counts their
// violations and does not fail for them. The key is the law and the kind
// of the command, as "L8 after clock". It is empty since the join of the
// streams of 31 December 2026: the walk fails for each law that a command
// breaks.
var lawsOpen = map[string]string{}

func envInt(name string, def int) int {
	if v, err := strconv.Atoi(os.Getenv(name)); err == nil {
		return v
	}
	return def
}

// TestTheWorldObeysTheLaws flies sequences of commands and fails on the
// first law that is broken, with the sequence made short. LAWS_SEQS is the
// count of the sequences (8), LAWS_LEN the commands of each (12), and
// LAWS_SEED the first seed (1). LAWS_FOR is a time, as 60s: the test then
// flies sequences for that long and says how many it flew. LAWS_TABLE=1
// counts each violation by its law and the kind of its command, breaks no
// test, and prints the table.
func TestTheWorldObeysTheLaws(t *testing.T) {
	seqs, length, first := envInt("LAWS_SEQS", 8), envInt("LAWS_LEN", 12), int64(envInt("LAWS_SEED", 1))
	table := os.Getenv("LAWS_TABLE") != ""
	var until time.Time
	if d, err := time.ParseDuration(os.Getenv("LAWS_FOR")); err == nil {
		until, seqs = time.Now().Add(d), 1<<30
	}
	type cell struct {
		n     int
		seeds map[int64]bool
		first string
	}
	count := map[string]*cell{}
	broken, flown, cmds := 0, 0, 0
	began := time.Now()
	for seed := first; seed < first+int64(seqs); seed++ {
		if !until.IsZero() && time.Now().After(until) {
			break
		}
		seq := lawCmds(seed, length)
		found := flyLaws(t, seq, true)
		flown++
		cmds += len(seq)
		bad := false
		for _, f := range found {
			k := string(f.V.Law) + " after " + f.Cmd.Kind
			c := count[k]
			if c == nil {
				c = &cell{seeds: map[int64]bool{}, first: fmt.Sprintf("seed %d, %s", seed, f)}
				count[k] = c
			}
			c.n++
			c.seeds[seed] = true
			if _, open := lawsOpen[k]; open || table {
				continue
			}
			bad = true
			short := shrinkLaws(t, seq, f.V.Law)
			var lines []string
			for _, c := range short {
				lines = append(lines, c.String())
			}
			t.Errorf("seed %d breaks %s (%s): %s\nthe short sequence, %d of %d commands:\n  %s", seed, f.V.Law, laws.RuleOf(f.V.Law).Name, f.V, len(short), len(seq), strings.Join(lines, "\n  "))
			break
		}
		if bad {
			broken++
			if broken >= 3 {
				break
			}
		}
	}
	took := time.Since(began)
	t.Logf("%d sequences of %d commands, each flown 2 times: %d commands in %s", flown, length, 2*cmds, took.Round(time.Millisecond))
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := count[k]
		open := ""
		if why, ok := lawsOpen[k]; ok {
			open = " (open: " + why + ")"
		}
		t.Logf("%-22s %4d violations in %3d sequences%s; the first: %s", k, c.n, len(c.seeds), open, c.first)
	}
}
