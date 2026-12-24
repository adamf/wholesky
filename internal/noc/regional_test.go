package noc

import (
	"fmt"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// A projection for a carrier counts the crews of the regional carrier
// that flies for it, at their cost.
//
// By hand: AA flies 4 aircraft out and back itself, and RR flies 6 out
// and back for AA. Each aircraft's 2 legs are one duty. A calm day costs
// AA its own 4 duties and RR's 6 duties on AA's flights. The test staffs
// the same day again and adds the 2 up.
func TestAProjectionCountsTheCrewsThatFlyForTheCarrier(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	m := &world.Manifest{
		Airports: []world.Airport{{IATA: "ORD"}, {IATA: "BOS"}, {IATA: "MSN"}},
		Carriers: []world.Carrier{{Designator: "RR", Hub: "ORD", Country: "United States", Routes: 2}, {Designator: "AA", Hub: "ORD", Country: "United States", Routes: 2}},
	}
	n := 0
	line := func(code, tail, to string, start, block, seats int, eq, sells string) {
		dep := start
		for _, leg := range [][2]string{{"ORD", to}, {to, "ORD"}} {
			n++
			f := world.Flight{Carrier: code, Number: fmt.Sprintf("%04d", n), From: leg[0], To: leg[1], DepMin: dep, ArrMin: dep + block, BlockMin: block, Seats: seats, Equipment: eq, Tail: tail, KM: 500}
			if sells != "" {
				f.Marketing, f.MarketingNumber = sells, fmt.Sprintf("%04d", 5000+n)
			}
			m.Flights = append(m.Flights, f)
			dep += block + 60
		}
	}
	for i := 0; i < 4; i++ {
		line("AA", fmt.Sprintf("NA%d", i), "BOS", 360+10*i, 120, 180, "320", "")
	}
	for i := 0; i < 6; i++ {
		line("RR", fmt.Sprintf("NR%d", i), "MSN", 400+10*i, 60, 76, "E75", "AA")
	}
	if moved := world.FoldRegionals(m, 0); moved != 12 {
		t.Fatalf("%d flights moved to AA, want 12", moved)
	}
	md := &Model{World: m, Carrier: "AA", Day: day, Roster: workforce.New(m, day, nil)}
	if err := md.Prepare(); err != nil {
		t.Fatal(err)
	}
	im := md.Play(Realisation{}, Decided{})

	w := workforce.New(m, day, nil)
	onTime := func(world.Flight, time.Time) (int, int) { return 0, 0 }
	dayplan.BuildWith(m, day, onTime, dayplan.Options{Calm: true, Staff: w})
	own, _ := w.Costs("AA", 24*60)
	bought, ok := w.Purchased("AA", 24*60)
	if !ok || own.Duties != 4 || bought.Duties != 6 || bought.Pay <= 0 {
		t.Fatalf("the day has %d duties of AA's crews and %d of RR's for AA, want 4 and 6: %+v", own.Duties, bought.Duties, bought)
	}
	sum := func(c workforce.Costs) int64 { return c.Pay + c.PerDiem + c.Hotels + c.Reserves + c.Grievances }
	if im.Crew != sum(own)+sum(bought) || im.CrewPremium != own.Premium+bought.Premium {
		t.Errorf("the projection has crews of %d cents and premiums of %d, want %d and %d: AA's own %d and RR's %d",
			im.Crew, im.CrewPremium, sum(own)+sum(bought), own.Premium+bought.Premium, sum(own), sum(bought))
	}
}
