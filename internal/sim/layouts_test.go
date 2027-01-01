package sim

import (
	"reflect"
	"strings"
	"testing"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// The cabins of an aircraft are in the manifest of its world, and 2
// worlds of 1 process have their own. The test boots a world by the UTC
// clock, which has the layouts of each kind of carrier, and a world by
// the local clock, which has the layouts by carrier, in each order. Both
// run when it looks at them.
//
// At each door a flight has the cabins of its own world: the manifest,
// the fill and the pages (host.Cabins), the count of the carrier that
// flies it (the cabins that its inventory has for the departure on the
// world's date, when the flight flies on that day of the week), the
// departure control (the rows of the type at the carrier's station) and
// the load sheet (the zones of that type over its rows). In the world by
// the local clock some flights have other cabins than those of their
// kind of carrier, and in the world by the UTC clock none has.
//
// What an aircraft has is the manifest's. Who may sell it is the
// count's: the test asks the count for each flight, and the count has
// the seats of the aircraft in each cabin, no more and no less.
func TestEachWorldOfAProcessHasItsOwnCabins(t *testing.T) {
	compile := func(clock string) *world.Manifest {
		m, err := world.Compile(world.CompileOptions{
			DataDir: "../../data", Seed: 1, Clock: clock,
			Countries: []string{"United Kingdom", "France", "Germany"}, MaxCarriers: 4,
		})
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	check := func(when string, s *Sim) {
		t.Helper()
		byCarrier := s.Manifest.Layouts == world.LayoutsByCarrier
		if byCarrier != (s.Manifest.Clock == world.ClockLocal) {
			t.Fatalf("%s: the world by the clock %q has the layouts %q", when, s.Manifest.Clock, s.Manifest.Layouts)
		}
		own, named, counted := 0, 0, 0
		for _, f := range s.Manifest.Flights {
			want := cabins.On(f.Carrier, f.Equipment, f.Seats)
			if by, ok := f.Layout(); ok {
				if named++; !reflect.DeepEqual(by, want) {
					own++
				}
				want = by
			}
			if !byCarrier && f.Cabins != "" {
				t.Fatalf("%s: %s%s names the cabins %q in a world with the layouts of each kind", when, f.Carrier, f.Number, f.Cabins)
			}
			sum := 0
			for _, n := range want {
				sum += n
			}
			if sum != f.Seats {
				t.Fatalf("%s: %s%s has %d seats and the cabins %v", when, f.Carrier, f.Number, f.Seats, want)
			}
			if got := host.Cabins(f, 0); !reflect.DeepEqual(got, want) {
				t.Fatalf("%s: the inventory of %s%s (%s) has %v, want %v", when, f.Carrier, f.Number, f.Equipment, got, want)
			}
			tn := s.Tenants[f.Carrier]
			if tn == nil || tn.DCS == nil || tn.DCS.Fleet == nil || tn.Inventory == nil {
				t.Fatalf("%s: %s has no departure control or no inventory", when, f.Carrier)
			}
			wire := strings.ToUpper(s.dateOf(f.Carrier).Format("02Jan"))
			if views, flies := tn.Inventory.Departure(f.Carrier, f.Number, wire, f.From); flies {
				count := map[string]int{}
				for _, v := range views {
					count[v.Compartment] = v.Seats
				}
				if counted++; !reflect.DeepEqual(count, want) {
					t.Fatalf("%s: the count of %s%s (%s) has %v, want %v", when, f.Carrier, f.Number, f.Equipment, count, want)
				}
			}
			at, ok := tn.DCS.Fleet.Type(f.Equipment)
			if !ok {
				t.Fatalf("%s: the departure control of %s has no type %s", when, f.Carrier, f.Equipment)
			}
			seats, last := map[string]int{}, 0
			for _, sec := range at.Cabin.Sections {
				seats[sec.Compartment] += len(strings.ReplaceAll(sec.Letters, " ", "")) * (sec.ToRow - sec.FromRow + 1)
				last = max(last, sec.ToRow)
			}
			if !reflect.DeepEqual(seats, want) {
				t.Fatalf("%s: the departure control of %s%s (%s) has %v, want %v", when, f.Carrier, f.Number, f.Equipment, seats, want)
			}
			// The load sheet of a type whose cabins the manifest names has
			// a zone over each row.
			if f.Cabins != "" {
				next := 1
				for _, z := range at.Zones {
					if z.FromRow != next {
						t.Fatalf("%s: the zone %s of %s's %s begins at row %d, want %d", when, z.Name, f.Carrier, f.Equipment, z.FromRow, next)
					}
					next = z.ToRow + 1
				}
				if next != last+1 {
					t.Fatalf("%s: the zones of %s's %s end at row %d of %d", when, f.Carrier, f.Equipment, next-1, last)
				}
			}
		}
		if (named > 0) != byCarrier || (own > 0) != byCarrier {
			t.Errorf("%s: %d flights name their cabins, and %d of them have other cabins than those of their kind", when, named, own)
		}
		// A flight of the local clock flies on some days of the week, and
		// the count has it on those days only.
		if 2*counted < len(s.Manifest.Flights) {
			t.Errorf("%s: the count has %d of %d flights on the world's date", when, counted, len(s.Manifest.Flights))
		}
	}
	for _, order := range [][]string{{world.ClockUTC, world.ClockLocal}, {world.ClockLocal, world.ClockUTC}} {
		first := bootManifest(t, compile(order[0]), Options{})
		check("the world by the "+order[0]+" clock, alone", first)
		second := bootManifest(t, compile(order[1]), Options{})
		check("the world by the "+order[1]+" clock, second", second)
		check("the world by the "+order[0]+" clock, after the other booted", first)
		second.Stop()
		first.Stop()
	}
}
