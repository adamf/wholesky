package sim

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// A flight of a type that the fleet of the departure control does not
// have has the seats of the schedule at the airport, as it has in the
// inventory. The flight here is of the type 388 with 260 seats, and 250
// passengers are booked on it. Each passenger who comes has a seat, and
// more than 180 come.
//
// Until 30 December 2026 the airport opened such a flight with the
// default type, an Airbus A320: 150 seats at a network carrier and 180 at
// a low-cost carrier. It denied boarding to each other passenger who came.
func TestAFlightOfATypeThatTheFleetDoesNotHaveSeatsItsPassengers(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	m := smallWorld(t)
	at := -1
	for i, g := range m.Flights {
		if g.Carrier == m.Carriers[0].Designator && g.Marketing == "" && g.DepMin > 8*60 && g.DepMin < 20*60 {
			at = i
			break
		}
	}
	if at < 0 {
		t.Fatal("no flight in the middle of the day")
	}
	// Each flight of the aircraft has the type.
	number, tail := m.Flights[at].Number, m.Flights[at].Tail
	for i := range m.Flights {
		if i == at || (tail != "" && m.Flights[i].Tail == tail) {
			m.Flights[i].Equipment, m.Flights[i].Seats = "388", 260
		}
	}
	s, err := Boot(ctx, m, Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	var f world.Flight
	for _, g := range s.Flights[m.Carriers[0].Designator] {
		if g.Number == number {
			f = g
		}
	}
	if got := host.Cabins(f, s.capacity); len(got) != 1 || got["Y"] != 260 {
		t.Fatalf("the inventory sells %v on %s%s; want 260 seats in 1 cabin", got, f.Carrier, f.Number)
	}
	tn, day := s.Tenants[f.Carrier], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	s.clock.Sync(time.Now(), float64(f.DepMin-200), s.clock.Warp())
	const booked = 250
	for i := 0; i < booked; i++ {
		rec := &pnr.PNR{RecordLocator: fmt.Sprintf("BG%c%c%02d", 'A'+i/26, 'A'+i%26, i%100), Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: fmt.Sprintf("TRAVELLER%c%c", 'A'+i/26, 'A'+i%26), Given: "PAT", Title: "MR", Type: pnr.PaxAdult}},
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Depart: day, WireDate: wire,
				DepartTime: hhmmDigits(f.DepMin), Board: f.From, Off: f.To, Status: "HK", Seats: 1}},
		}
		if err := tn.Store.CreatePNR(ctx, rec, nil); err != nil {
			t.Fatal(err)
		}
		tn.Inventory.Seed(rec.Segments[0])
	}
	key := dcs.Key{Flight: f.Carrier + f.Number, Date: wire, Board: f.From}
	if err := tn.SendPNL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	for wait := time.Now().Add(30 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if fl, err := tn.DCS.Flight(key); err == nil && fl.Counts().Listed == booked {
			break
		}
		if time.Now().After(wait) {
			fl, err := tn.DCS.Flight(key)
			if err != nil {
				t.Fatalf("departure control never opened the flight: %v", err)
			}
			t.Fatalf("departure control lists %d names; want %d", fl.Counts().Listed, booked)
		}
	}
	for _, out := range []int{150, 120, 90, 60, 46} {
		if err := tn.CheckIn(ctx, f, day, out); err != nil {
			t.Fatalf("CheckIn at %d: %v", out, err)
		}
	}
	if err := tn.CloseCheckIn(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	for _, out := range []int{30, 20, 14} {
		if err := tn.Board(ctx, f, day, out); err != nil {
			t.Fatal(err)
		}
	}
	if err := tn.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	fl, err := tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	c := fl.Counts()
	if c.Seats != 260 {
		t.Errorf("the airport has %d seats on the flight; want the 260 of the schedule", c.Seats)
	}
	if c.Denied != 0 || len(tn.Denied()) != 0 {
		t.Errorf("%d passengers were denied boarding at the door and %d are on the carrier's list; want none: the flight has 260 seats for %d passengers", c.Denied, len(tn.Denied()), booked)
	}
	if c.Boarded <= 180 || c.Boarded+c.NoShow+c.Offload != booked {
		t.Errorf("%d on board, %d who did not come and %d taken off; want more than 180 on board, and %d together", c.Boarded, c.NoShow, c.Offload, booked)
	}
	t.Logf("%s%s: %d names, %d seats; %d on board, %d did not come", f.Carrier, f.Number, booked, c.Seats, c.Boarded, c.NoShow)
}
