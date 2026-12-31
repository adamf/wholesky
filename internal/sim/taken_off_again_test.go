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

// A party that is on a flight again, after the carrier took it off, is at
// the flight's counter.
//
// 12 parties of 1 passenger are on the name list of a flight. The carrier
// takes the segment of each out of its book and amends the list: each of
// the 12 is marked as off the flight. The carrier puts each segment back
// and amends the list again: none of the 12 is marked, and the waves of
// the counter accept parties of the 12.
//
// A mark that stayed kept a party from the counter of that flight for the
// rest of the day. Until 31 December 2026 no test held the step that
// takes the mark away.
func TestAPartyThatIsOnAFlightAgainIsAtItsCounter(t *testing.T) {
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
		locator, surname := fmt.Sprintf("AGN%c%02d", 'A'+i, i), fmt.Sprintf("COMER%c", 'A'+i)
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
	within(t, "the departure control did not have the 12 names", func() bool {
		fl, err := tn.DCS.Flight(key)
		return err == nil && fl.Counts().Listed == parties
	})
	// amend gives the segment of each party a status in the book, and
	// sends the amendment of the list.
	amend := func(status string) {
		t.Helper()
		for locator := range party {
			rec, err := tn.Store.GetPNR(ctx, locator)
			if err != nil {
				t.Fatal(err)
			}
			rec.Segments[0].Status = status
			if err := tn.Store.UpdatePNR(ctx, rec, rec.Version, nil); err != nil {
				t.Fatal(err)
			}
		}
		if err := tn.SendADL(ctx, f, day); err != nil {
			t.Fatal(err)
		}
	}
	amend("XX")
	for locator, p := range party {
		if !tn.TakenOff(f, day, p) {
			t.Errorf("the party of %s is not marked as off the flight after the carrier took it off", locator)
		}
	}
	amend("HK")
	for locator, p := range party {
		if tn.TakenOff(f, day, p) {
			t.Errorf("the party of %s is marked as off the flight, and the carrier's book has it on the flight again", locator)
		}
	}
	for _, out := range []int{150, 120, 90, 60, 46} {
		if err := tn.CheckIn(ctx, f, day, out); err != nil {
			t.Fatalf("CheckIn at %d: %v", out, err)
		}
	}
	fl, err := tn.DCS.Flight(key)
	if err != nil {
		t.Fatal(err)
	}
	if c := fl.Counts(); c.Accepted == 0 {
		t.Errorf("the 5 waves of the counter accepted none of the 12 parties that are on the flight again: %+v", c)
	}
}
