package sim

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
)

// The board, the turnaround and the operations centre show what the
// airports of the day do. Weather leaves the hub of the largest carrier a
// tenth of its runway's rate for the whole day. Its departures there wait
// for the runway longer than their schedule has, and the tower holds some
// at the gate. Each view has the plan's own figures for the flight.
func TestTheBoardAndTheOperationsCentreShowTheRunways(t *testing.T) {
	s := bootWorld(t, Options{DecisionWindow: 3 * time.Second})
	s.clock.Sync(time.Now(), 1, 0)
	cc := ""
	for code := range s.Tenants {
		if cc == "" || len(s.Flights[cc]) < len(s.Flights[code]) {
			cc = code
		}
	}
	hub := s.carriers[cc].Hub
	s.fate.Inject(s.Manifest, []dayplan.Cell{{Name: "HUBX", Start: 0, End: 24 * 60, Factor: 0.1, Airports: []string{hub}}}, nil, 1)
	w := seatWorld{s: s}
	var waits, held int
	for _, st := range w.Flights(cc) {
		f, ok := w.findFlight(cc, st.Flight, st.From)
		if !ok {
			t.Fatalf("the board has %s from %s, and the schedule does not", st.Flight, st.From)
		}
		fate := s.fate.Of(f)
		if fate.Cancelled {
			if st.Airport != "" {
				t.Errorf("%s is cancelled and has a taxi time: %q", st.Flight, st.Airport)
			}
			continue
		}
		out, in := s.fate.TaxiOut(f), s.fate.TaxiIn(f)
		if st.TaxiOut != out || st.TaxiIn != in || st.RunwayWait != max(fate.Queue, 0) || st.GateHold != fate.Hold {
			t.Errorf("%s: the board has taxi %d and %d, wait %d, hold %d; the plan has %d and %d, %d, %d", st.Flight, st.TaxiOut, st.TaxiIn, st.RunwayWait, st.GateHold, out, in, fate.Queue, fate.Hold)
		}
		if fate.Queue > 0 {
			waits++
			if !strings.Contains(st.Airport, "for the runway") {
				t.Errorf("%s waits %d minutes for the runway, and the board says %q", st.Flight, fate.Queue, st.Airport)
			}
		}
		if fate.Hold > 0 {
			held++
			if !strings.Contains(st.Delay, "held at the gate for the runway") {
				t.Errorf("%s is held %d minutes, and the board says %q", st.Flight, fate.Hold, st.Delay)
			}
			v, ok := w.Turn(cc, st.Flight, st.From)
			if !ok {
				t.Fatalf("no turnaround for %s", st.Flight)
			}
			var turn struct {
				TaxiOut    int `json:"taxi_out"`
				RunwayWait int `json:"runway_wait"`
				GateHold   int `json:"gate_hold"`
			}
			b, _ := json.Marshal(v)
			json.Unmarshal(b, &turn) //nolint:errcheck
			if turn.TaxiOut != out || turn.GateHold != fate.Hold || turn.RunwayWait != max(fate.Queue, 0) {
				t.Errorf("%s: the turnaround has %+v; the plan has taxi %d, wait %d, hold %d", st.Flight, turn, out, fate.Queue, fate.Hold)
			}
		}
	}
	// The board has what a night rule does to a flight.
	first := s.Flights[cc][0]
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.Curfew, pf.CurfewAt, pf.Divert = 7, "XXX", "YYY" })
	for _, st := range w.Flights(cc) {
		if st.Flight == first.Carrier+first.Number && st.From == first.From && (st.NightHold != 7 || st.NightAt != "XXX" || st.Divert != "YYY") {
			t.Errorf("the board's row for a flight that a night rule holds 7 minutes at XXX and sends to YYY: %+v", st)
		}
	}
	s.fate.Update(first, func(pf *dayplan.Flight) { pf.Curfew, pf.CurfewAt, pf.Divert = 0, "", "" })
	if waits == 0 || held == 0 {
		t.Fatalf("at a tenth of the rate, %d departures of %s wait for the runway and %d are held: the test needs both", waits, cc, held)
	}
	v, ok := w.NOC(cc)
	if !ok {
		t.Fatal("no operations centre")
	}
	var noc struct {
		Day struct {
			Queued   int `json:"queued"`
			QueueMin int `json:"queue_min"`
		} `json:"day"`
		Airports []airportSignal `json:"airports"`
	}
	b, _ := json.Marshal(v)
	if err := json.Unmarshal(b, &noc); err != nil {
		t.Fatal(err)
	}
	if noc.Day.Queued < waits || noc.Day.QueueMin <= 0 {
		t.Errorf("the operations centre counts %d departures that wait %d minutes; %d wait in the queue", noc.Day.Queued, noc.Day.QueueMin, waits)
	}
	if len(noc.Airports) == 0 || noc.Airports[0].Airport != hub {
		t.Fatalf("the hub %s is the airport with the longest waits: %+v", hub, noc.Airports)
	}
	a := noc.Airports[0]
	normal, _ := s.fate.RunwayRate(hub, 1)
	out, in := s.fate.TaxiTimes(hub)
	if a.Rate != normal || a.Now != normal*0.1 || a.TaxiOut != out || a.TaxiIn != in || a.Held != held || a.Flights < held || a.Minutes <= 0 {
		t.Errorf("the hub's runway gives %v an hour and a tenth of it now, with taxi times %d and %d and %d held: %+v", normal, out, in, held, a)
	}
}
