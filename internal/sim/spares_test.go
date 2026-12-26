package sim

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// sparesWorld is a carrier with 2 flights of the type 738 from Chicago, 1
// of the type 320, and 1 flight of the type 738 from Boston. It has 3
// aircraft out of its lines at Chicago: 2 of the type 738, of which 1 is
// in a heavy check on each day, and 1 of the type 320 that is a spare.
func sparesWorld() *Sim {
	leg := func(n, from, to string, dep int, tail, eq string) world.Flight {
		return world.Flight{Carrier: "UA", Number: n, From: from, To: to, DepMin: dep, ArrMin: dep + 120, BlockMin: 120, Tail: tail, Equipment: eq, Seats: 160}
	}
	m := &world.Manifest{Carriers: []world.Carrier{{Designator: "UA", Hub: "ORD"}}, Flights: []world.Flight{
		leg("0001", "ORD", "BOS", 8*60, "N1", "738"), leg("0002", "BOS", "ORD", 11*60, "N1", "738"),
		leg("0003", "ORD", "DEN", 9*60, "N2", "738"), leg("0005", "ORD", "DTW", 10*60, "N3", "320"),
	}, Spares: []world.Spare{
		{Carrier: "UA", Tail: "SUA001", Equipment: "738", Seats: 160, At: "ORD", Checks: 1},
		{Carrier: "UA", Tail: "SUA002", Equipment: "738", Seats: 160, At: "ORD", Checks: 1},
		{Carrier: "UA", Tail: "SUA003", Equipment: "320", Seats: 150, At: "ORD"},
		{Carrier: "DL", Tail: "SDL001", Equipment: "738", Seats: 160, At: "ORD"},
	}}
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	return &Sim{clock: &simClock{}, noc: &nocDesk{}, Manifest: m, carriers: map[string]world.Carrier{"UA": m.Carriers[0]},
		fate: dayplan.BuildWith(m, day, nil, dayplan.Options{Calm: true}), Flights: map[string][]world.Flight{"UA": m.Flights}, Airline: airline.New(2 * time.Second)}
}

// The aircraft out of the lines of a carrier on a day. 1 of the 2 of the
// type 738 is in a heavy check, for 1 to 21 days more, and the other is a
// spare. The desk gives the spare to a flight of the type 738 that leaves
// Chicago, 1 time in a day. A flight from Boston has no spare, and a
// flight of the type 320 has the spare of that type.
func TestTheSparesOfADay(t *testing.T) {
	s := sparesWorld()
	list, free, heavy := s.spareSignals("UA")
	if len(list) != 3 || free != 2 || heavy != 1 {
		t.Fatalf("UA has %d aircraft out of the lines, %d free and %d in a heavy check; want 3, 2 and 1: %+v", len(list), free, heavy, list)
	}
	in, spare := list[0], list[1]
	if in.State != spareHeavy {
		in, spare = list[1], list[0]
	}
	if in.State != spareHeavy || in.DaysLeft < 1 || in.DaysLeft > 21 || in.BackOnDay != in.DaysLeft || in.Type != "738" {
		t.Errorf("the aircraft in a heavy check: %+v", in)
	}
	if spare.State != spareFree || spare.DaysLeft != 0 || spare.At != "ORD" || list[2].State != spareFree || list[2].Type != "320" {
		t.Errorf("the spares: %+v and %+v", spare, list[2])
	}
	s.Tenants = map[string]*host.Tenant{"UA": nil}
	if v, ok := (seatWorld{s}).Aircraft("UA"); !ok || v.(aircraftView).SparesFree != 2 || v.(aircraftView).HeavyChecks != 1 {
		t.Errorf("the aircraft view before a spare is taken: %+v", v)
	}
	one, back, two, small := s.Manifest.Flights[0], s.Manifest.Flights[1], s.Manifest.Flights[2], s.Manifest.Flights[3]
	if got := s.spareAt(one); got != spare.Tail {
		t.Errorf("the spare for UA1 is %q, want %s", got, spare.Tail)
	}
	if got := s.spareAt(back); got != "" {
		t.Errorf("UA2 leaves Boston and has the spare %q", got)
	}
	if got := s.spareAt(small); got != "SUA003" {
		t.Errorf("the spare for UA5, of the type 320, is %q", got)
	}
	if !s.takeSpare(spare.Tail, one) {
		t.Fatal("UA1 did not get the spare")
	}
	if s.takeSpare(spare.Tail, two) || s.spareAt(two) != "" {
		t.Error("a spare has 2 flights in 1 day")
	}
	list, free, heavy = s.spareSignals("UA")
	used := list[0]
	if used.Tail != spare.Tail {
		used = list[1]
	}
	if free != 1 || heavy != 1 || used.State != spareInUse || used.Flight != "UA1" {
		t.Errorf("after UA1 took the spare: %d free, %d in a heavy check, %+v", free, heavy, used)
	}
	said := false
	for _, e := range s.Airline.Tape("UA") {
		said = said || (e.Kind == "action" && strings.Contains(e.Text, "the spare "+spare.Tail+" takes UA1 ORD-BOS"))
	}
	if !said {
		t.Error("the tape does not say that the spare took UA1")
	}
	// The aircraft tool's view.
	v, ok := seatWorld{s}.Aircraft("UA")
	if view := v.(aircraftView); !ok || len(view.Spares) != 3 || view.SparesFree != 1 || view.HeavyChecks != 1 || view.HeavyDays != 21 {
		t.Errorf("the aircraft view: %d out of the lines, %d free, %d in a heavy check, %d days", len(view.Spares), view.SparesFree, view.HeavyChecks, view.HeavyDays)
	}
	// The route of the world's server has them.
	srv := &airline.Server{Reg: s.Airline, World: &lobbyCache{inner: seatWorld{s}}}
	mux := http.NewServeMux()
	srv.Routes(mux)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/carrier/UA/aircraft", nil))
	var body struct {
		Spares []struct {
			Tail   string `json:"tail"`
			State  string `json:"state"`
			Flight string `json:"flight"`
			Left   int    `json:"days_left"`
		} `json:"spares"`
		Free  int `json:"spares_free"`
		Heavy int `json:"heavy_checks"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || rec.Code != 200 || len(body.Spares) != 3 || body.Free != 1 || body.Heavy != 1 {
		t.Fatalf("GET /carrier/UA/aircraft: %d %s (%v)", rec.Code, rec.Body.String(), err)
	}
	states := map[string]int{}
	for _, sp := range body.Spares {
		states[sp.State]++
		if (sp.State == "in use") != (sp.Flight == "UA1") || (sp.State == "heavy check") != (sp.Left > 0) {
			t.Errorf("the aircraft %+v", sp)
		}
	}
	if states["spare"] != 1 || states["heavy check"] != 1 || states["in use"] != 1 {
		t.Errorf("the states of the 3 aircraft: %v", states)
	}
	// A new day gives the spare back.
	s.spareUsed.Clear()
	if got := s.spareAt(two); got != spare.Tail {
		t.Errorf("on a new day the spare for UA3 is %q", got)
	}
}

// A flight whose aircraft goes technical. With a spare at its airport the
// desk's own choice is the spare, and nothing is sent: the flight keeps
// its cabin. A seat that runs operations is asked with 3 choices, and
// with 2 when no spare stands there.
func TestASpareTakesAFlightWhoseAircraftGoesTechnical(t *testing.T) {
	s := sparesWorld()
	one, back := s.Manifest.Flights[0], s.Manifest.Flights[1]
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	// On autopilot: the spare, and no tenant is asked for another aircraft.
	if err := s.goneTechnical(context.Background(), nil, one, day); err != nil {
		t.Fatal(err)
	}
	if _, free, _ := s.spareSignals("UA"); free != 1 {
		t.Errorf("after UA1 went technical %d spares are free, want 1", free)
	}
	if got := s.askTechnical(context.Background(), back, s.spareAt(back)); got != technicalSubstitute {
		t.Errorf("with no spare at Boston the desk's choice is %q", got)
	}
	// A seat is asked.
	s.spareUsed.Clear()
	_, token, err := s.Airline.Take("UA", "ops")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Airline.SetManual("UA", token, "ops", true); err != nil {
		t.Fatal(err)
	}
	spare := s.spareAt(one)
	got := make(chan string, 1)
	go func() { got <- s.askTechnical(context.Background(), one, spare) }()
	d := answer(t, s, "UA", token, technicalSubstitute)
	if keys := optionKeys(d); keys != "spare, substitute, cancel" || d.Default != technicalSpare || !strings.Contains(d.Detail, spare+", a spare 738, stands at ORD") {
		t.Errorf("the question with a spare: choices %q, default %q, %q", keys, d.Default, d.Detail)
	}
	if choice := <-got; choice != technicalSubstitute {
		t.Errorf("the seat answered substitute and the world has %q", choice)
	}
	go func() { got <- s.askTechnical(context.Background(), back, "") }()
	d = answer(t, s, "UA", token, technicalCancel)
	if keys := optionKeys(d); keys != "substitute, cancel" || d.Default != technicalSubstitute || strings.Contains(d.Detail, "spare") {
		t.Errorf("the question with no spare: choices %q, default %q, %q", keys, d.Default, d.Detail)
	}
	if choice := <-got; choice != technicalCancel {
		t.Errorf("the seat answered cancel and the world has %q", choice)
	}
	// The seat takes the spare.
	done := make(chan error, 1)
	go func() { done <- s.goneTechnical(context.Background(), nil, one, day) }()
	answer(t, s, "UA", token, technicalSpare)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, used := s.spareUsed.Load(spare); !used {
		t.Error("the seat took the spare and it has no flight")
	}
}
