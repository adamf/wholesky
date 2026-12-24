package sim

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/world"
)

// What the coupons cost a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set.
// The figures are in docs/run-a-carrier.md.
//
// The day is flown 3 times: with no coupon changed, as before 24 December
// 2026, with 1 write at the door, and with a write at each step. Each
// time the carriers' flights are filled to 85 per cent, and each flight
// has its ground timetable from the name list to the door, 8 flights at
// a time. The clock stands still: the measurement is the work of the
// steps and not the pace of the day.
//
// It is a measurement, and it holds the day to its laws. A day with no
// coupon changed writes none. A day that writes at the door changes each
// coupon once, from open to flown. A day that writes at each step flies
// the same passengers, and after the door each coupon that it changed is
// flown or open.
func TestWhatTheCouponsCostADayOnAWorld(t *testing.T) {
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
	type figures struct {
		flights, passengers, boarded, records, events, refused int
		// noBooking is the passengers on board with no booking: the
		// go-shows. sameName is those with a booking and no ticket number
		// at the airport, who have the name of another passenger of their
		// party, and noTicket the others with none.
		noBooking, sameName, noTicket int
		coupons                       map[string]int
		counts                        host.CouponCounts
		took                          time.Duration
		books, heap                   uint64
	}
	fly := func(mode string) figures {
		var all world.Manifest
		if err := json.Unmarshal(raw, &all); err != nil {
			t.Fatal(err)
		}
		want := map[string]bool{}
		for _, c := range codes {
			want[c] = true
		}
		m := &world.Manifest{Airports: all.Airports}
		for _, c := range all.Carriers {
			if want[c.Designator] {
				m.Carriers = append(m.Carriers, c)
			}
		}
		for _, f := range all.Flights {
			if want[f.Carrier] {
				m.Flights = append(m.Flights, f)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 35*time.Minute)
		defer cancel()
		s, err := Boot(ctx, m, Options{GDSCount: 1, Fill: 0.85, FillSeed: 3, IROPSInterval: time.Hour, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Stop()
		s.DSP = nil
		s.clock.Sync(time.Now(), 5*60, 0)
		s.fillDay(ctx)
		s.rebuildInventories(ctx)
		day := s.BookingDate
		var fg figures
		type leg struct {
			tn *host.Tenant
			f  world.Flight
		}
		var legs []leg
		for _, code := range codes {
			tn := s.Tenants[code]
			if tn == nil {
				t.Fatalf("the world file has no carrier %s", code)
			}
			tn.SetCoupons(mode)
			for _, f := range s.Flights[code] {
				flies(s, f)
				legs = append(legs, leg{tn, f})
			}
		}
		sort.SliceStable(legs, func(i, j int) bool { return legs[i].f.DepMin < legs[j].f.DepMin })
		fg.flights = len(legs)
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		fg.books = before.HeapAlloc
		started := time.Now()
		var mu sync.Mutex
		work := make(chan leg)
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for l := range work {
					key := dcs.Key{Flight: l.f.Carrier + l.f.Number, Date: strings.ToUpper(day.Format("02Jan")), Board: l.f.From}
					if err := l.tn.SendPNL(ctx, l.f, day); err != nil {
						t.Errorf("%s: the name list: %v", key, err)
						continue
					}
					for until := time.Now().Add(10 * time.Minute); ; time.Sleep(2 * time.Millisecond) {
						if fl, err := l.tn.DCS.Flight(key); err == nil && fl.Complete {
							break
						}
						if time.Now().After(until) {
							t.Errorf("%s: the airport did not have the name list after 10 minutes", key)
							break
						}
					}
					steps := []func() error{
						func() error { return l.tn.CheckIn(ctx, l.f, day, 150) },
						func() error { return l.tn.CheckIn(ctx, l.f, day, 120) },
						func() error { return l.tn.CheckIn(ctx, l.f, day, 90) },
						func() error { return l.tn.CheckIn(ctx, l.f, day, 60) },
						func() error { return l.tn.CheckIn(ctx, l.f, day, 46) },
						func() error { return l.tn.CloseCheckIn(ctx, l.f, day) },
						func() error { return l.tn.Board(ctx, l.f, day, 30) },
						func() error { return l.tn.Board(ctx, l.f, day, 20) },
						func() error { return l.tn.Board(ctx, l.f, day, 14) },
						func() error { return l.tn.ReportBags(ctx, l.f, day) },
						func() error { return l.tn.Close(ctx, l.f, day) },
					}
					// A step can end with an error of a message that it could
					// not send: a transfer list with a line of more than 63
					// characters. The step is done, and the errors are counted.
					bad := 0
					for _, step := range steps {
						if err := step(); err != nil && !errors.Is(err, dcs.ErrNoSeat) {
							bad++
						}
					}
					fl, err := l.tn.DCS.Flight(key)
					if err != nil {
						continue
					}
					c := fl.Counts()
					names := map[string]int{}
					for _, p := range fl.Passengers {
						names[p.Party+"/"+p.Given]++
					}
					mu.Lock()
					fg.passengers += len(fl.Passengers)
					fg.boarded += c.Boarded
					fg.refused += bad
					for _, p := range fl.Passengers {
						switch {
						case p.Status != dcs.StatusBoarded || p.Ticket != "":
						case p.Locator == "":
							fg.noBooking++
						case names[p.Party+"/"+p.Given] > 1:
							fg.sameName++
						default:
							fg.noTicket++
						}
					}
					mu.Unlock()
				}
			}()
		}
		for _, l := range legs {
			work <- l
		}
		close(work)
		wg.Wait()
		fg.took = time.Since(started)
		runtime.GC()
		var after runtime.MemStats
		runtime.ReadMemStats(&after)
		if after.HeapAlloc > before.HeapAlloc {
			fg.heap = after.HeapAlloc - before.HeapAlloc
		}
		fg.coupons = map[string]int{}
		for _, code := range codes {
			tn := s.Tenants[code]
			c := tn.Coupons()
			fg.counts.Steps += c.Steps
			fg.counts.Records += c.Records
			fg.counts.Written += c.Written
			fg.counts.Changed += c.Changed
			fg.counts.Told += c.Told
			fg.counts.Refused += c.Refused
			fg.counts.Unticketed += c.Unticketed
			fg.counts.Gone += c.Gone
			recs, err := tn.Store.ListPNRs(ctx, 10_000_000)
			if err != nil {
				t.Fatal(err)
			}
			fg.records += len(recs)
			for _, rec := range recs {
				ev, _ := tn.Store.Events(ctx, rec.ID)
				fg.events += len(ev)
				for _, tk := range rec.Tickets {
					for _, c := range tk.Coupons {
						fg.coupons[string(c.Status)]++
					}
				}
			}
		}
		return fg
	}
	modes := []string{host.CouponsNever, host.CouponsAtTheDoor, host.CouponsAtEachStep}
	got := map[string]figures{}
	for _, mode := range modes {
		got[mode] = fly(mode)
		f := got[mode]
		t.Logf("coupons %q: %d flights, %d passengers on the lists, %d on board; the ground timetable took %s; %d steps read %d records and wrote %d, for %d coupons changed, %d refused and %d messages to issuers; the steps had %d passengers with no ticket at the airport and %d bookings that were gone",
			mode, f.flights, f.passengers, f.boarded, f.took.Round(time.Millisecond), f.counts.Steps, f.counts.Records, f.counts.Written, f.counts.Changed, f.counts.Refused, f.counts.Told, f.counts.Unticketed, f.counts.Gone)
		t.Logf("    the books have %d records with %d events; the heap was %.1f MB with the day's books in, and grew by %.1f MB over the timetable; coupons by status at the end %v; %d steps ended with an error of a message",
			f.records, f.events, float64(f.books)/(1<<20), float64(f.heap)/(1<<20), f.coupons, f.refused)
		t.Logf("    on board with no ticket number at the airport: %d with no booking, %d with the name of another passenger of the party, %d others",
			f.noBooking, f.sameName, f.noTicket)
	}
	never, door, each := got[host.CouponsNever], got[host.CouponsAtTheDoor], got[host.CouponsAtEachStep]
	if never.counts != (host.CouponCounts{}) || never.coupons["F"] != 0 || never.coupons["C"] != 0 {
		t.Errorf("a day with no coupon changed has the counts %+v and the coupons %v", never.counts, never.coupons)
	}
	if door.counts.Changed != int64(door.coupons["F"]) || door.counts.Written > door.counts.Records {
		t.Errorf("a day that writes at the door changed %d coupons and has %d flown; it read %d records and wrote %d", door.counts.Changed, door.coupons["F"], door.counts.Records, door.counts.Written)
	}
	for _, f := range []figures{door, each} {
		if f.coupons["C"] != 0 || f.coupons["L"] != 0 || f.coupons["A"] != 0 {
			t.Errorf("after each door a coupon is flown or open, and the books have %v", f.coupons)
		}
		if f.passengers != never.passengers || f.boarded != never.boarded {
			t.Errorf("the day flew %d of %d passengers, and with no coupon changed %d of %d", f.boarded, f.passengers, never.boarded, never.passengers)
		}
	}
	if each.coupons["F"] != door.coupons["F"] {
		t.Errorf("a day that writes at each step has %d flown coupons, and a day that writes at the door %d", each.coupons["F"], door.coupons["F"])
	}
}
