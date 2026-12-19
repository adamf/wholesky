package fill

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// severalCarriers is a day of 8 carriers. 2 of them fly for others, so
// their fills write to the books of the carriers that market the flights.
func severalCarriers() *world.Manifest {
	m := &world.Manifest{}
	stations := []string{"ORD", "DEN", "IAH", "EWR", "SFO", "ATL", "DFW", "SEA"}
	for ci, c := range []string{"AA", "DL", "UA", "WN", "B6", "AS", "OO", "YX"} {
		for k := 0; k < 30; k++ {
			from, to := stations[(ci+k)%8], stations[(ci+k+1+k%3)%8]
			if from == to {
				to = stations[(ci+k+2)%8]
			}
			dep := 5*60 + (k*37+ci*11)%(17*60)
			f := world.Flight{Carrier: c, Number: fmt.Sprintf("%04d", 100+k), From: from, To: to, DepMin: dep, ArrMin: dep + 150, BlockMin: 150, Seats: 76 + 20*(k%5), Equipment: "73H", KM: 1400}
			switch c {
			case "OO":
				f.Marketing, f.MarketingNumber = []string{"UA", "DL", "AA"}[k%3], fmt.Sprintf("%04d", 5000+k)
			case "YX":
				f.Marketing, f.MarketingNumber = []string{"AA", "UA"}[k%2], fmt.Sprintf("%04d", 6000+k)
			}
			m.Flights = append(m.Flights, f)
		}
	}
	return m
}

type filledDay struct {
	mu sync.Mutex
	// by is each carrier's records in the order its book received them.
	by map[string][]*pnr.PNR
	// now counts the sink's calls in progress for each carrier.
	now     map[string]int
	overlap bool
}

func (d *filledDay) sink(ctx context.Context, carrier string, recs []*pnr.PNR) error {
	d.mu.Lock()
	if d.by == nil {
		d.by, d.now = map[string][]*pnr.PNR{}, map[string]int{}
	}
	d.now[carrier]++
	if d.now[carrier] > 1 {
		d.overlap = true
	}
	d.mu.Unlock()
	time.Sleep(50 * time.Microsecond) // long enough for a second writer to arrive
	d.mu.Lock()
	d.by[carrier] = append(d.by[carrier], recs...)
	d.now[carrier]--
	d.mu.Unlock()
	return nil
}

func fillWith(t *testing.T, workers int) (*filledDay, Plan) {
	t.Helper()
	m := severalCarriers()
	d := &filledDay{}
	var done sync.Map
	plan, err := Day(context.Background(), m, Options{LoadFactor: 0.85, Seed: 3, Day: time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC),
		Tariff: tariff.FromManifest(m), Workers: workers, Batch: 40, Done: func(c string) { done.Store(c, true) }}, d.sink)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	done.Range(func(_, _ any) bool { n++; return true })
	if n != 8 {
		t.Errorf("%d carriers were reported done, want 8", n)
	}
	return d, plan
}

// The carriers are filled side by side and the day comes out the same as
// when they are filled one after another: each carrier holds the same
// records, and its own flights' records reach its book in the same order.
func TestCarriersFilledSideBySideGiveTheSameDay(t *testing.T) {
	one, planOne := fillWith(t, 1)
	many, planMany := fillWith(t, 8)
	if planOne.Records == 0 || planOne.Marketed == 0 {
		t.Fatalf("the day has %d records and %d marketed copies; the test needs both", planOne.Records, planOne.Marketed)
	}
	a, _ := json.Marshal(planOne)
	b, _ := json.Marshal(planMany)
	if string(a) != string(b) {
		t.Errorf("the plans differ:\n one %s\nmany %s", a, b)
	}
	if many.overlap || one.overlap {
		t.Error("the sink was called for one carrier twice at one time")
	}
	whole := func(recs []*pnr.PNR) []string {
		out := make([]string, len(recs))
		for i, r := range recs {
			b, err := json.Marshal(r)
			if err != nil {
				t.Fatal(err)
			}
			out[i] = string(b)
		}
		sort.Strings(out)
		return out
	}
	// A flight's records in the order they arrived.
	byFlight := func(carrier string, recs []*pnr.PNR) map[string][]string {
		out := map[string][]string{}
		for _, r := range recs {
			if len(r.Segments) == 0 {
				continue
			}
			k := r.Segments[0].Carrier + r.Segments[0].FlightNum + "/" + r.Segments[0].Board
			out[k] = append(out[k], r.RecordLocator)
		}
		return out
	}
	for carrier, recs := range one.by {
		w, g := whole(recs), whole(many.by[carrier])
		if len(w) != len(g) {
			t.Fatalf("%s holds %d records filled alone and %d side by side", carrier, len(w), len(g))
		}
		for i := range w {
			if w[i] != g[i] {
				t.Fatalf("%s: a record differs:\n one %.300s\nmany %.300s", carrier, w[i], g[i])
			}
		}
		fw, fg := byFlight(carrier, recs), byFlight(carrier, many.by[carrier])
		for k, locs := range fw {
			if fmt.Sprint(locs) != fmt.Sprint(fg[k]) {
				t.Fatalf("%s: the records of %s arrived in another order", carrier, k)
			}
		}
	}
	if len(one.by) != len(many.by) || len(one.by) < 8 {
		t.Errorf("%d carriers' books filled alone, %d side by side", len(one.by), len(many.by))
	}
}

// A channel's locators are its own: no 2 records of the day, at any
// carrier, carry the same locator of the same distribution system.
func TestAChannelsLocatorsAreUniqueAcrossCarriers(t *testing.T) {
	d, _ := fillWith(t, 8)
	seen := map[string]string{}
	n := 0
	for carrier, recs := range d.by {
		for _, r := range recs {
			if r.Origin.Channel == "codeshare" {
				continue // the operator's copy carries the marketing carrier's locator
			}
			for _, l := range r.Locators {
				k := l.Owner + "/" + l.Value
				if other, dup := seen[k]; dup && other != r.RecordLocator {
					t.Fatalf("%s is on %s's record %s and on record %s", k, carrier, r.RecordLocator, other)
				}
				seen[k] = r.RecordLocator
				n++
			}
		}
	}
	if n < 1000 {
		t.Fatalf("only %d channel locators in the day", n)
	}
}
