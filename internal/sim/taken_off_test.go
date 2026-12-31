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
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// A party that the carrier has taken off a flight is not at the flight's
// counter, in each order of the 2 things that meet there.
//
// 12 parties of 1 passenger are on the name list of a flight. The waves of
// the counter at 150, 120 and 90 minutes accept some of them. Then each of
// the 12 cancels, and the carrier amends the list. The amendment goes to
// the airport as a message. When the call that sends it returns, and
// before that message can have come: each party that the counter had
// accepted is taken off the flight, and each of the 12 is marked as off.
// The waves at 60 and 46 minutes accept none of them, the gate boards
// none, and the door closes on nobody.
//
// Until 30 December 2026 the counter learned of a party that was off the
// flight only from the amendment message, and the departure control does
// not take an accepted passenger off for such a message. The steps of 2
// flights in 1 turn of the loop work side by side: a party that lost its
// second flight when the door of its first flight closed was accepted for
// the second flight in 1 run of a world and not in the next.
func TestAPartyThatTheCarrierTookOffAFlightIsNotAtItsCounter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	m := smallWorld(t)
	s, err := Boot(ctx, m, Options{GDSCount: 1, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	var f world.Flight
	for _, c := range m.Carriers {
		for _, g := range s.Flights[c.Designator] {
			if cabins := host.Cabins(g, s.capacity); len(cabins) == 1 && g.Marketing == "" && g.DepMin > 8*60 && g.DepMin < 20*60 && cabins["Y"] >= 60 && f.Number == "" {
				f = g
			}
		}
	}
	if f.Number == "" {
		t.Fatal("no flight with one cabin")
	}
	tn, day := s.Tenants[f.Carrier], s.BookingDate
	wire := strings.ToUpper(day.Format("02Jan"))
	s.clock.Sync(time.Now(), float64(f.DepMin-200), s.clock.Warp())
	const parties = 12
	party := map[string]string{}
	for i := 0; i < parties; i++ {
		locator, surname := fmt.Sprintf("OFF%c%02d", 'A'+i, i), fmt.Sprintf("LEAVER%c", 'A'+i)
		party[locator] = locator + "/" + surname
		rec := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed,
			Passengers: []pnr.Passenger{{Ref: 1, Surname: surname, Given: "PAT", Title: "MR", Type: pnr.PaxAdult}},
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
		if fl, err := tn.DCS.Flight(key); err == nil && fl.Counts().Listed == parties {
			break
		}
		if time.Now().After(wait) {
			t.Fatal("departure control never had the 12 names")
		}
	}
	for _, out := range []int{150, 120, 90} {
		if err := tn.CheckIn(ctx, f, day, out); err != nil {
			t.Fatalf("CheckIn at %d: %v", out, err)
		}
	}
	fl, err := tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	accepted := fl.Counts().Accepted
	if accepted == 0 || accepted == parties {
		t.Fatalf("the waves at 150, 120 and 90 minutes accepted %d of the 12 parties; the test needs some accepted and some not", accepted)
	}
	// Each party cancels, and the carrier amends the list.
	for locator := range party {
		if _, err := tn.Gateway.Cancel(ctx, locator, gateway.CancelOptions{By: "passenger", Reason: "the passenger does not travel"}); err != nil {
			t.Fatalf("cancel %s: %v", locator, err)
		}
	}
	if err := tn.SendADL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	// At once: no party is accepted, and each is off the flight.
	fl, err = tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	if c := fl.Counts(); c.Accepted != 0 || c.Offload != accepted {
		t.Errorf("when the amendment is sent the airport has %d accepted and %d taken off; want none accepted, and the %d that the counter had accepted taken off", c.Accepted, c.Offload, accepted)
	}
	for locator, p := range party {
		if !tn.TakenOff(f, day, p) {
			t.Errorf("the party of %s is not marked as off the flight", locator)
		}
	}
	// The rest of the flight's ground story.
	for _, out := range []int{60, 46} {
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
	fl, err = tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	if c := fl.Counts(); c.Boarded != 0 || c.Accepted != 0 {
		t.Errorf("the door closed with %d on board and %d accepted; want nobody: each party had cancelled", c.Boarded, c.Accepted)
	}
	t.Logf("%s%s: 12 parties, %d accepted before they cancelled", f.Carrier, f.Number, accepted)
}
