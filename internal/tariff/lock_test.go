package tariff

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/fare"

	"github.com/adamf/wholesky/internal/world"
)

// A carrier's surcharge is the world's to say, and the world's answer
// takes the economy's lock. The economy prices a carrier's book through
// the tariff with that lock held. When the tariff asked for the surcharge
// under its own lock, a sale and a book that opened at the same moment
// each waited for the other's lock, and with them every sale and every
// scorecard after.
//
// The hook here does what the other goroutine did: it needs the tariff's
// lock for writing. Under the tariff's read lock that never comes.
func TestTheSurchargeIsAskedWithTheTariffsLockFree(t *testing.T) {
	uk := world.Airport{IATA: "LHR", Country: "United Kingdom", TZ: "Europe/London", Lat: 51.47, Lon: -0.45}
	tf := FromManifest(&world.Manifest{
		Airports: []world.Airport{uk, usAirport("JFK", 40.64, -73.78)},
		Flights:  []world.Flight{{Carrier: "BA", From: "LHR", To: "JFK", KM: 5540}},
	})
	asked := 0
	tf.Surcharge = func(carrier string, km int, international bool) int64 {
		asked++
		tf.SetMultiplier(carrier, 1.0)
		if carrier != "BA" || km < 5000 || !international {
			t.Errorf("the surcharge was asked for %s over %d km, international %v", carrier, km, international)
		}
		return 12000
	}
	done := make(chan []fare.Tax, 1)
	go func() {
		done <- tf.TaxesOn([]fare.Segment{{Carrier: "ba", Origin: "lhr", Destination: "jfk"}})
	}()
	select {
	case taxes := <-done:
		var yq int64
		for _, x := range taxes {
			if x.Code == "YQ" {
				yq += x.Amount.Amount
			}
		}
		if asked != 1 || yq != 12000 {
			t.Fatalf("asked %d times, and the carrier's surcharge on the ticket is %d: %+v", asked, yq, taxes)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the tariff asked for the surcharge with its lock held: a writer inside the answer never got in")
	}
}
