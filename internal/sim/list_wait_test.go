package sim

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// Each step of a flight that reads the name list waits for the list: a
// wave of the counter, the close of the counter, the gate and the door.
//
// Flight 0006 has 12 bookings of 1 passenger, and its list is at the
// airport. The clock stands. Before each step 1 message of the list is on
// its way: the carrier has sent it and the airport has not taken it. The
// step is started, and after 200 milliseconds it has not run, with a
// limit of 50 milliseconds for the wait: the limit counts the time in
// which the clock runs. The message comes, and the step runs.
//
// Until 31 December 2026 a step ran with the record as it was. A wave of
// the counter took the parties that were in the record at that moment,
// and on a machine with much other work the first flights of a carrier's
// day closed with each name on the list and nobody on board.
func TestEachStepOfAFlightWaitsForItsNameList(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	at := 700.0
	s, err := Boot(ctx, earlyWorld(), Options{GDSCount: 1, Warp: 600, clockAt: &at, Log: slog.New(&errorLines{})})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	limit := host.ListWait
	host.ListWait = 50 * time.Millisecond
	defer func() { host.ListWait = limit }()
	tn, date := s.Tenants["BB"], s.dateOf("BB")
	var f world.Flight
	for _, g := range s.timetable("BB") {
		if g.Number == "0006" {
			f = g
		}
	}
	wire := strings.ToUpper(date.Format("02Jan"))
	for i := 0; i < 12; i++ {
		rec := &pnr.PNR{RecordLocator: fmt.Sprintf("WAIT%02d", i), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: "WAITER" + string(rune('A'+i)), Given: "PAT", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: date, WireDate: wire,
				DepartTime: hhmm(f.DepMin), Board: f.From, Off: f.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := tn.SendPNL(ctx, f, date); err != nil {
		t.Fatal(err)
	}
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: wire, Board: f.From}
	within(t, "the name list of flight 0006 did not come to the airport", func() bool {
		fl, err := tn.DCS.Flight(key)
		return err == nil && len(fl.Passengers) == 12 && tn.ListArrived(f, date)
	})
	for _, step := range []struct {
		name string
		do   func() error
	}{
		{"a wave of the counter", func() error { return tn.CheckIn(ctx, f, date, 150) }},
		{"the close of the counter", func() error { return tn.CloseCheckIn(ctx, f, date) }},
		{"the gate", func() error { return tn.Board(ctx, f, date, 14) }},
		{"the door", func() error { return tn.Close(ctx, f, date) }},
	} {
		if step.name == "the door" {
			// The door waits for the report of the hold, as in the loop.
			if err := tn.ReportBags(ctx, f, date); err != nil {
				t.Fatal(err)
			}
		}
		came := tn.ListOnItsWay(f, date)
		if tn.ListArrived(f, date) {
			t.Fatalf("before %s the airport has the list, and 1 message of it is on its way", step.name)
		}
		done := make(chan error, 1)
		go func() { done <- step.do() }()
		ran := false
		select {
		case <-done:
			ran = true
			t.Errorf("%s did not wait for the message of the list that was on its way", step.name)
		case <-time.After(200 * time.Millisecond):
		}
		came()
		if ran {
			continue
		}
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatalf("%s did not run when the message came", step.name)
		}
	}
}
