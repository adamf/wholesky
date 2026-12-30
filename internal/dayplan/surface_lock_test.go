package dayplan

import (
	"sync"
	"testing"
)

// A reader of the airports' tables holds the plan's lock. The plan of a
// new day takes the tables of that day under the lock, and the lobby of a
// world reads the taxi times each 10 seconds from another goroutine. On
// 30 December 2026 the race detector found the 2 together in a test of
// package sim, 1 time in 8: TaxiTimes read the tables with no lock.
//
// 4 readers read Santa Ana's times while the plan is built again 20
// times. Under the race detector the test fails when a reader has no
// lock. The times are the published ones before and after: 17 minutes
// from the gate to the take-off, and 7 from the landing to the gate.
func TestAReaderOfTheAirportsTablesHoldsThePlansLock(t *testing.T) {
	m := nightWorld()
	p := BuildWith(m, testDay, delays(map[string][2]int{}), Options{Calm: true, Staff: &stubStaff{}})
	f := m.Flights[0]
	if out, in := p.TaxiTimes("SNA"); out != 17 || in != 7 {
		t.Fatalf("Santa Ana has %d minutes out and %d in before the plan is built again, want 17 and 7", out, in)
	}
	stop := make(chan struct{})
	var readers sync.WaitGroup
	for i := 0; i < 4; i++ {
		readers.Add(1)
		go func() {
			defer readers.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				p.TaxiTimes("SNA")
				p.TaxiOut(f)
				p.TaxiIn(f)
				p.RunwayRate("SNA", 600)
			}
		}()
	}
	for day := 0; day < 20; day++ {
		p.Rebuild(m, nil)
	}
	close(stop)
	readers.Wait()
	if out, in := p.TaxiTimes("SNA"); out != 17 || in != 7 {
		t.Errorf("Santa Ana has %d minutes out and %d in after 20 days, want 17 and 7", out, in)
	}
	if got := p.TaxiOut(f); got < 17 {
		t.Errorf("%s%s takes %d minutes from its gate to its take-off, want the airport's 17 or more", f.Carrier, f.Number, got)
	}
}
