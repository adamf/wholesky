package sim

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/fill"
)

// What the cabins do to a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set.
// The figures are in docs/business.md.
//
// The day is sold and flown 2 times from the same seed. The first time
// no carrier sells a seat in front to a passenger of the cabin behind,
// and the members with standing have the free seats. The second time
// each carrier has the default offer. It is a measurement, and it holds
// the day to its laws. A day with no offer sells no upgrade. The money
// of the upgrades is the extras under UPG. No cabin holds more bookings
// than its limit when its window closes, and each cabin with bookings is
// a cabin of some aircraft of the carrier.
func TestWhatTheCabinsDoToADayOnAWorld(t *testing.T) {
	path := os.Getenv("WHOLESKY_WORLD")
	if path == "" {
		t.Skip("WHOLESKY_WORLD names the world file to measure")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codes := []string{"AS", "A3", "BA", "JQ"}
	if v := os.Getenv("WHOLESKY_CARRIERS"); v != "" {
		codes = strings.Split(v, ",")
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	zero := 0.0
	// Each carrier has its programme, so the members with standing are
	// in the day: with no programme no seat is given for standing.
	none := flyCommercialDay(t, raw, codes, Options{Loyalty: true}, func(s *Sim) {
		for _, code := range codes {
			if _, err := (seatWorld{s}).Act(context.Background(), code, airline.Action{Kind: "upgrades", Price: &zero, CheckIn: &zero, First: "standing"}); err != nil {
				t.Fatalf("%s: %v", code, err)
			}
		}
	})
	with := flyCommercialDay(t, raw, codes, Options{Loyalty: true}, nil)
	for _, run := range []struct {
		name string
		d    commercialDay
	}{{"no offer", none}, {"the default offer", with}} {
		d := run.d
		by := map[string]fill.CabinSales{}
		var booked, fares int64
		for _, code := range codes {
			desk := d.desk[code]
			if desk.Window == nil {
				continue
			}
			booked, fares = booked+int64(desk.Window.Booked), fares+desk.Window.Fares
			for comp, c := range desk.Window.Cabins {
				by[comp] = by[comp].Plus(c)
				if c.Booked > c.Limit {
					t.Errorf("%s: cabin %s holds %d bookings over its limit of %d", code, comp, c.Booked, c.Limit)
				}
			}
		}
		var moves airline.CabinMoves
		var owed int64
		for _, code := range codes {
			sc := d.score[code]
			moves.MovedUp, moves.MovedDown = moves.MovedUp+sc.Cabins.MovedUp, moves.MovedDown+sc.Cabins.MovedDown
			moves.UpgradesSold, moves.UpgradeCents = moves.UpgradesSold+sc.Cabins.UpgradesSold, moves.UpgradeCents+sc.Cabins.UpgradeCents
			moves.UpgradesGiven += sc.Cabins.UpgradesGiven
			owed += sc.Costs[costDowngrades]
			if sc.Cabins.UpgradeCents != sc.Extras[extras.Upgrade] {
				t.Errorf("%s: the upgrades are %d cents and the extras under UPG %d", code, sc.Cabins.UpgradeCents, sc.Extras[extras.Upgrade])
			}
		}
		t.Logf("%s: %d flights, %d booked in the windows for $%.0f, %d on board, in %s", run.name, d.flights, booked, usd(fares), d.boarded, d.took.Round(time.Second))
		t.Logf("    revenue $%.0f; extras $%.0f, of them upgrades $%.0f; denied %d; profit of the day $%.0f",
			usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Revenue })), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Ancillary })), usd(moves.UpgradeCents),
			d.sum(func(sc airline.Scorecard) int64 { return int64(sc.Denied) }), usd(d.sum(func(sc airline.Scorecard) int64 { return sc.Profit })))
		t.Logf("    upgrades sold %d, given to members %d; moved up %d and down %d for want of a seat, with $%.0f owed for the downgrades",
			moves.UpgradesSold, moves.UpgradesGiven, moves.MovedUp, moves.MovedDown, usd(owed))
		for _, comp := range cabins.Order() {
			c, ok := by[comp]
			if !ok {
				continue
			}
			each := 0.0
			if c.Booked > 0 {
				each = usd(c.Fares) / float64(c.Booked)
			}
			t.Logf("    %-16s %7d seats, %7d booked (%.3f of the seats, %.3f of the passengers), fares $%.0f (%.3f of the fares), $%.2f a passenger; %d upgrades sold before the day for $%.0f",
				cabins.Name(comp), c.Seats, c.Booked, float64(c.Booked)/float64(max(c.Seats, 1)), float64(c.Booked)/float64(max(booked, 1)),
				usd(c.Fares), float64(c.Fares)/float64(max(fares, 1)), each, c.Upgrades, usd(c.UpgradeCents))
		}
		for _, code := range codes {
			desk, sc := d.desk[code], d.score[code]
			t.Logf("    %s: %d passengers on %d seats (%.3f), revenue $%.0f, profit $%.0f; upgrades sold %d for $%.0f, given %d, moved up %d, down %d; offer: %s; a passenger with no seat: %s",
				code, sc.Passengers, sc.Seats, sc.LoadFactor, usd(sc.Revenue), usd(sc.Profit), sc.Cabins.UpgradesSold, usd(sc.Cabins.UpgradeCents),
				sc.Cabins.UpgradesGiven, sc.Cabins.MovedUp, sc.Cabins.MovedDown, desk.Upgrades.Words, desk.Oversold)
		}
		if run.name == "no offer" && (moves.UpgradesSold != 0 || moves.UpgradeCents != 0) {
			t.Errorf("a day with no offer sold %d upgrades for %d cents", moves.UpgradesSold, moves.UpgradeCents)
		}
	}
}
