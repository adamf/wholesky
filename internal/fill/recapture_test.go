package fill

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/rm"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// someone is a leisure traveller alone who books lead days out on the
// carrier's own site and pays any fare, with the draw that decides how
// far the traveller moves to another departure. The traveller's trip is
// over 1 leg. The traveller comes, and does not cancel.
func someone(lead int, move float64) drawn {
	return drawn{t: market.Traveller{Kind: market.Leisure, Party: 1, Lead: lead, Channel: market.Direct, Most: 1 << 40}, connect: 0.9, come: 0.99, move: move, cancel: 0.99}
}

// people is n travellers of that kind who take no other departure.
func people(n, lead int) []drawn {
	out := make([]drawn, n)
	for i := range out {
		out[i] = someone(lead, 0.9)
	}
	return out
}

// handSold sells a day of flights to the travellers that a test gives
// each flight, with full fare alone on sale, and gives each flight's
// result by flight number.
func handSold(t *testing.T, m *world.Manifest, mem *rm.Memory, pool map[string][]drawn, change func(o *Options)) (Plan, map[string]Result) {
	t.Helper()
	plan := &rm.Plan{Rules: []rm.Rule{{Floor: ptr("Y")}}}
	plan.Prepare()
	each := map[string]Result{}
	var mu sync.Mutex
	o := Options{LoadFactor: 0.82, Seed: 1, Day: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC), Tariff: tariff.FromManifest(m), RM: mem, Dry: true,
		Rules: func(f world.Flight) *rm.Selling { return plan.Selling(f.Number, f.From, f.To) },
		Each: func(f world.Flight, r Result) {
			mu.Lock()
			each[f.Number] = r
			mu.Unlock()
		},
		pool: func(f world.Flight) []drawn { return pool[f.Number] }}
	if change != nil {
		change(&o)
	}
	sold, err := Day(context.Background(), m, o, nil)
	if err != nil {
		t.Fatal(err)
	}
	return sold, each
}

func flight(number, from, to string, dep, arr, seats int) world.Flight {
	return world.Flight{Carrier: "UA", Number: number, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep, Seats: seats, Equipment: "73H", KM: 1000}
}

// A traveller whom a flight turns away looks at the carrier's other
// departures over the same 2 airports, the nearest in time first.
//
// One carrier has 3 departures from AAA to BBB, each of 10 seats: at
// 07:00, 08:00 and 10:00. Full fare alone is on sale. Each traveller is
// alone, books 10 days out and pays any fare, but for the last.
//
// The 07:00 has 9 travellers of its own, and books 9. The 10:00 has 3.
// The 08:00 has 16. Its first 10 fill it. The other 6, in order:
//
//   - A leisure traveller with a draw of 0.20 moves up to
//     60 * 4 * log2(0.55/0.20) = 350 minutes. The 07:00 is 60 minutes
//     away and the 10:00 is 120, so the 07:00 is first. It has 1 seat
//     left and the traveller takes it.
//   - A leisure traveller with a draw of 0.30 moves up to 209 minutes.
//     The 07:00 is now full. The 10:00 is next, and sells the seat.
//   - A leisure traveller with a draw of 0.50 moves up to 33 minutes.
//     No departure is that near. The traveller does not travel.
//   - A business traveller with a draw of 0.30 moves up to
//     60 * 2 * log2(0.55/0.30) = 104 minutes: the 07:00, which is full,
//     and not the 10:00. The traveller does not travel.
//   - A leisure traveller with a draw of 0.60 takes no other departure:
//     the draw is not under 0.55.
//   - A traveller who pays 1 cent at most. No fare is that low, so the
//     limits are not the cause, and the traveller looks nowhere.
//
// So the 07:00 books 10, 1 of them recaptured. The 08:00 books 10 and
// its limits turn 5 away. The 10:00 books 3 and 1 recaptured.
//
// Each record keeps the looks. The 08:00 had full fare on sale for 10 of
// its 16 looks and sold 10, so its record forecasts 10 / (10/16) = 16.
// The 07:00 had 12 looks: its own 9, the traveller it took, and the 2
// who found it full. It sold 10 in 10 of 12, and forecasts 12. The
// 10:00 had 4 looks and 4 sales, and forecasts 4.
func TestATravellerWhoIsTurnedAwayTakesTheNearestDepartureThatSells(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		flight("0001", "AAA", "BBB", 7*60, 9*60, 10),
		flight("0002", "AAA", "BBB", 8*60, 10*60, 10),
		flight("0003", "AAA", "BBB", 10*60, 12*60, 10),
	}}
	business := someone(10, 0.30)
	business.t.Kind = market.Business
	poor := someone(10, 0.01)
	poor.t.Most = 1
	pool := map[string][]drawn{
		"0001": people(9, 10),
		"0002": append(people(10, 10), someone(10, 0.20), someone(10, 0.30), someone(10, 0.50), business, someone(10, 0.60), poor),
		"0003": people(3, 10),
	}
	mem := rm.New()
	plan, each := handSold(t, m, mem, pool, nil)
	want := map[string]Result{
		"0001": {Booked: 10, Recaptured: 1},
		"0002": {Booked: 10, Spilled: 5},
		"0003": {Booked: 4, Recaptured: 1},
	}
	for number, w := range want {
		got := each[number]
		if got.Booked != w.Booked || got.Spilled != w.Spilled || got.Recaptured != w.Recaptured || got.Classes["Y"] != w.Booked {
			t.Errorf("UA%s booked %d (%d in Y), turned %d away and took %d from another departure; want %d, %d and %d",
				number, got.Booked, got.Classes["Y"], got.Spilled, got.Recaptured, w.Booked, w.Spilled, w.Recaptured)
		}
	}
	if plan.Sold != 24 || plan.Spilled != 5 || plan.Recaptured != 2 {
		t.Errorf("the day sold %d seats, turned %d travellers away and recaptured %d; want 24, 5 and 2", plan.Sold, plan.Spilled, plan.Recaptured)
	}
	// What each flight's record forecasts for full fare: its bookings
	// over the share of its looks in which full fare was on sale.
	frame := rm.FrameOf(10)
	for number, demand := range map[string]float64{"0001": 12, "0002": 16, "0003": 4} {
		cab := mem.Peek(rm.Key("UA", number, "AAA", "Y"))
		if cab == nil {
			t.Fatalf("UA%s has no record", number)
		}
		if got := cab.Last()[frame][0]; got != want[number].Booked {
			t.Errorf("the record of UA%s holds %d bookings in Y 10 days out; want %d", number, got, want[number].Booked)
		}
		if got := cab.ToCome(0, 1, tariff.Share)[0]; got.Class != "Y" || math.Abs(got.Mean-demand) > 1e-3 {
			t.Errorf("the record of UA%s forecasts %.3f in %s; want %.0f in Y", number, got.Mean, got.Class, demand)
		}
	}
}

// A traveller whose trip goes on over a second leg is recaptured over
// another first leg that connects to the same airport.
//
// One carrier flies AAA to HHH at 08:00 with 2 seats and at 10:00 with
// 10, each for 1 hour. It flies HHH to ZZZ at 10:00 and at 12:30. The
// 10:00 from HHH connects from the first flight alone. The 12:30
// connects from both: 210 minutes after the first lands and 90 after
// the second.
//
// The 08:00 has 3 travellers. The first 2 fly to HHH and fill it. The
// third connects: the draw of 0.1 is under the fifth of travellers who
// go on. The first choice of onward flight is the 10:00 to ZZZ, so the
// trip is to ZZZ. The 08:00 is full. With a draw of 0.20 the traveller
// moves up to 350 minutes, and the 10:00 from AAA is 120 away. The only
// flight to ZZZ that connects from it is the 12:30. The traveller books
// those 2 legs.
//
// So the 08:00 books 2 and turns 1 away. The 10:00 from AAA books 1,
// recaptured. The 12:30 books 1 and the 10:00 from HHH none. The day
// has 1 trip over 2 legs and 4 seats sold, leg by leg.
func TestATravellerWhoConnectsIsRecapturedOverAnotherFirstLeg(t *testing.T) {
	m := &world.Manifest{Flights: []world.Flight{
		flight("0010", "AAA", "HHH", 8*60, 9*60, 2),
		flight("0011", "AAA", "HHH", 10*60, 11*60, 10),
		flight("0020", "HHH", "ZZZ", 10*60, 12*60, 10),
		flight("0021", "HHH", "ZZZ", 12*60+30, 14*60+30, 10),
	}}
	through := someone(10, 0.20)
	through.connect = 0.1
	pool := map[string][]drawn{"0010": append(people(2, 10), through)}
	plan, each := handSold(t, m, rm.New(), pool, nil)
	for number, w := range map[string]Result{
		"0010": {Booked: 2, Spilled: 1},
		"0011": {Booked: 1, Recaptured: 1},
		"0020": {},
		"0021": {Booked: 1},
	} {
		if got := each[number]; got.Booked != w.Booked || got.Spilled != w.Spilled || got.Recaptured != w.Recaptured {
			t.Errorf("UA%s booked %d, turned %d away and took %d from another departure; want %d, %d and %d",
				number, got.Booked, got.Spilled, got.Recaptured, w.Booked, w.Spilled, w.Recaptured)
		}
	}
	if plan.Connecting != 1 || plan.Sold != 4 || plan.Recaptured != 1 {
		t.Errorf("the day has %d trips over 2 legs, %d seats sold and %d travellers recaptured; want 1, 4 and 1", plan.Connecting, plan.Sold, plan.Recaptured)
	}
}
