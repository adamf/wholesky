package host

import (
	"math"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/refdata"
)

// The departure control has the 15 types that came with the schedule by
// the local clock, and the 17 more that the schedule has on more than
// 200 flights a day. Each has the seats and the take-off weight of the
// reference table, and weights in their order. The Boeing 717 has 117
// seats, 5 abreast: 23 rows and 1 row of 2. Its take-off weight is
// 49,895 kg and its dry operating weight is the 30,617 kg of the type's
// article. The Embraer 175 of the fleet has 34,000 kg as its landing
// weight and 38,790 kg as its take-off weight, so the 717 has 34,000 x
// 49,895 / 38,790 = 43,730 kg, to 10 kg. A network carrier's 717 has
// the 2 cabins of its layout, 13 and 93 seats.
func TestTheDepartureControlHasTheTypesOfTheLocalClock(t *testing.T) {
	fl := fleetData()
	codes := strings.Fields("CNC BE1 DHT SF3 DH1 DH3 AT5 CR2 ER4 CR7 E70 E95 717 739 7M9 " +
		"319 73G 7M8 32N 32Q 223 752 E90 CR9 DH4 333 332 763 788 772 359 744")
	if len(fl.Types) != 39 {
		t.Errorf("the fleet has %d types, want 39", len(fl.Types))
	}
	for _, code := range codes {
		at, ok := fl.Type(code)
		ref, known := refdata.AircraftType(code)
		if !ok || !known {
			t.Errorf("the type %s is in the fleet: %v, in the reference table: %v", code, ok, known)
			continue
		}
		seats := 0
		for _, sec := range at.Cabin.Sections {
			seats += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
		}
		if seats != ref.Seats || at.Code != code {
			t.Errorf("%s has %d seats, want the %d of the reference table", code, seats, ref.Seats)
		}
		if math.Abs(float64(at.MTOW)-ref.MTOW*1000) > 1 {
			t.Errorf("%s has a take-off weight of %d kg, want %.0f", code, at.MTOW, ref.MTOW*1000)
		}
		if at.DOW <= 0 || at.DOW >= at.MZFW || at.MZFW >= at.MTOW || at.MLW > at.MTOW || at.MLW < at.MZFW || len(at.Compartments) == 0 || len(at.Zones) == 0 {
			t.Errorf("%s has the weights %d, %d, %d and %d", code, at.DOW, at.MZFW, at.MLW, at.MTOW)
		}
		last := at.Cabin.Sections[len(at.Cabin.Sections)-1].ToRow
		if z := at.Zones[len(at.Zones)-1]; z.ToRow != last || at.Zones[0].FromRow != 1 {
			t.Errorf("%s has zones from row %d to row %d, and %d rows", code, at.Zones[0].FromRow, z.ToRow, last)
		}
	}
	b717, _ := fl.Type("717")
	if n := len(b717.Cabin.Sections); n != 2 || b717.Cabin.Sections[0].ToRow != 23 || b717.Cabin.Sections[1].Letters != "AB" || b717.DOW != 30617 || b717.MLW != 43730 || b717.MTOW != 49895 {
		t.Errorf("the 717 is %+v", b717)
	}
	network, _ := fleetFor(equipment.Network).Type("717")
	seats := map[string]int{}
	for _, sec := range network.Cabin.Sections {
		seats[sec.Compartment] += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
	}
	if want := cabins.On("DL", "717", 0); seats["C"] != 13 || seats["Y"] != 93 || want["C"] != 13 {
		t.Errorf("a network carrier's 717 has the cabins %v, want 13 and 93", seats)
	}
}
