package sim

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"runtime"
	"runtime/pprof"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"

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
// The measurement also counts what the carriers did with the passengers
// who did not come (host/noshow.go), and what the carriers bill each other
// after the day. WHOLESKY_DAY_CODESHARES, when it is a number, sells that
// many codeshare bookings through the distribution system before the
// timetable, 1 passenger on each of the first legs that 1 of the carriers
// flies under another's number, and counts how many of their coupons the
// billing has.
//
// WHOLESKY_MODES names the days to fly, with a comma between them, and is
// the 3 when it is not set. WHOLESKY_HEAP is the first part of the name of
// a file: the measurement then writes the profile of the heap before the
// timetable and after it, for each day. WHOLESKY_TENANT_DSN names a
// Postgres database for the carriers' books, as skyd -tenant-dsn does. The
// measurement empties the day of that database before it fills a day.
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
		// noShows is what the carriers did with the passengers who did not
		// come. billed is the coupons that the carriers bill each other
		// after the day, and net their amount in cents. daySold is the
		// codeshare bookings that were sold on the day, advised those
		// whose ticket the carrier that flies had before the timetable,
		// and dayBilled those whose coupon the billing has.
		noShows                     host.NoShowCounts
		billed                      int
		net                         int64
		daySold, advised, dayBilled int
	}
	heapTo := func(mode, when string) {
		prefix := os.Getenv("WHOLESKY_HEAP")
		if prefix == "" {
			return
		}
		f, err := os.Create(prefix + "-" + strings.ReplaceAll(mode, " ", "-") + "-" + when + ".pb.gz")
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		if err := pprof.Lookup("heap").WriteTo(f, 0); err != nil {
			t.Fatal(err)
		}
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
		s, err := Boot(ctx, m, Options{GDSCount: 1, Fill: 0.85, FillSeed: 3, IROPSInterval: time.Hour, TenantDSN: os.Getenv("WHOLESKY_TENANT_DSN"),
			Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
		if err != nil {
			t.Fatal(err)
		}
		defer s.Stop()
		s.DSP = nil
		s.clock.Sync(time.Now(), 5*60, 0)
		if s.tenantDB != nil {
			// The database can have the day of the measurement before.
			s.purgeTenants(ctx, time.Now())
			for _, code := range codes {
				if recs, err := s.Tenants[code].Store.ListPNRs(ctx, 10); err != nil || len(recs) > 0 {
					t.Fatalf("the database has records of %s before the day is filled (%d, %v)", code, len(recs), err)
				}
			}
		}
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
		// The codeshare bookings of the day: the distribution system sells
		// the leg under the marketing carrier's number and issues the
		// ticket on that carrier's stock.
		soldDocs := map[string]bool{}
		if n, _ := strconv.Atoi(os.Getenv("WHOLESKY_DAY_CODESHARES")); n > 0 {
			wire := strings.ToUpper(day.Format("02Jan"))
			type sale struct {
				locator string
				f       world.Flight
			}
			var sales []sale
			for _, l := range legs {
				f := l.f
				if len(sales) == n {
					break
				}
				if f.Marketing == "" || f.Marketing == f.Carrier || f.MarketingNumber == "" || !want[f.Marketing] {
					continue
				}
				k := len(sales)
				res, err := s.GDS.Book(ctx, &gateway.BookingRequest{
					Passengers: []gateway.BookingPassenger{{Surname: "DAYSALE" + string(rune('A'+k/26%26)) + string(rune('A'+k%26)), Given: "SIM", Title: "MR"}},
					Segments:   []gateway.BookingSegment{{Carrier: f.Marketing, FlightNum: f.MarketingNumber, Class: "Y", Date: wire, Board: f.From, Off: f.To, Seats: 1}},
					Agent:      "wholesky", Channel: "sim",
				})
				if err != nil {
					continue
				}
				sales = append(sales, sale{res.PNR.RecordLocator, f})
			}
			g := s.GDSes[0]
			for _, sl := range sales {
				for until := time.Now().Add(time.Minute); time.Now().Before(until); time.Sleep(20 * time.Millisecond) {
					if ok, _ := s.Settled(ctx, sl.locator); ok {
						break
					}
				}
				rec, err := g.GW.IssueTickets(ctx, sl.locator, gateway.IssueOptions{AirlineCode: s.accountingCode(sl.f.Marketing), IssuedBy: g.Designator})
				if err != nil || len(rec.Tickets) == 0 {
					continue
				}
				fg.daySold++
				soldDocs[rec.Tickets[0].Number.Compact()] = true
			}
			// The carriers that fly have the tickets, or have them 20
			// seconds later, or do not have them.
			have := func() int {
				n := 0
				for _, code := range codes {
					recs, _ := s.Tenants[code].Store.ListPNRs(ctx, 10_000_000)
					for _, rec := range recs {
						for _, tk := range rec.Tickets {
							if soldDocs[tk.Number.Compact()] && tk.AdvisedBy != "" && tk.AdvisedBy != g.Designator {
								n++
							}
						}
					}
				}
				return n
			}
			for until := time.Now().Add(20 * time.Second); time.Now().Before(until) && have() < fg.daySold; time.Sleep(500 * time.Millisecond) {
			}
			fg.advised = have()
		}
		runtime.GC()
		var before runtime.MemStats
		runtime.ReadMemStats(&before)
		fg.books = before.HeapAlloc
		heapTo(mode, "before")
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
		heapTo(mode, "after")
		// The billing of the day. A coupon message of the last doors can
		// be on its way: the count of the day's codeshare sales is read
		// until it stands for 2 seconds, and for 30 at the most.
		billing := func() (coupons int, net int64, ofDay int) {
			s.Bill(ctx)
			b := s.Billing()
			if b == nil {
				return 0, 0, 0
			}
			for _, inv := range b.ByPair {
				for _, ln := range inv.Lines {
					if soldDocs[ln.Document] {
						ofDay++
					}
				}
			}
			return b.Coupons, b.Net, ofDay
		}
		fg.billed, fg.net, fg.dayBilled = billing()
		for until, last := time.Now().Add(30*time.Second), -1; len(soldDocs) > 0 && time.Now().Before(until) && last != fg.dayBilled; {
			last = fg.dayBilled
			time.Sleep(2 * time.Second)
			fg.billed, fg.net, fg.dayBilled = billing()
		}
		fg.coupons = map[string]int{}
		for _, code := range codes {
			tn := s.Tenants[code]
			ns := tn.NoShows()
			fg.noShows.Passengers += ns.Passengers
			fg.noShows.Bookings += ns.Bookings
			fg.noShows.Cancelled += ns.Cancelled
			fg.noShows.Seats += ns.Seats
			fg.noShows.Told += ns.Told
			fg.noShows.Kept += ns.Kept
			fg.noShows.Refunded += ns.Refunded
			fg.noShows.Elsewhere += ns.Elsewhere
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
	if v := os.Getenv("WHOLESKY_MODES"); v != "" {
		modes = strings.Split(v, ",")
	}
	got := map[string]figures{}
	for _, mode := range modes {
		if mode != host.CouponsNever && mode != host.CouponsAtTheDoor && mode != host.CouponsAtEachStep {
			t.Fatalf("WHOLESKY_MODES has %q, want a choice of %q", mode, host.CouponModes())
		}
		got[mode] = fly(mode)
		f := got[mode]
		t.Logf("coupons %q: %d flights, %d passengers on the lists, %d on board; the ground timetable took %s; %d steps read %d records and wrote %d, for %d coupons changed, %d refused and %d messages to issuers; the steps had %d passengers with no ticket at the airport and %d bookings that were gone",
			mode, f.flights, f.passengers, f.boarded, f.took.Round(time.Millisecond), f.counts.Steps, f.counts.Records, f.counts.Written, f.counts.Changed, f.counts.Refused, f.counts.Told, f.counts.Unticketed, f.counts.Gone)
		t.Logf("    the books have %d records with %d events; the heap was %.1f MB with the day's books in, and grew by %.1f MB over the timetable; coupons by status at the end %v; %d steps ended with an error of a message",
			f.records, f.events, float64(f.books)/(1<<20), float64(f.heap)/(1<<20), f.coupons, f.refused)
		t.Logf("    on board with no ticket number at the airport: %d with no booking, %d with the name of another passenger of the party, %d others",
			f.noBooking, f.sameName, f.noTicket)
		t.Logf("    did not come, in the carriers' own books: %d passengers of %d bookings; %d later flights cancelled, %d seats back to sale, %d messages to other carriers; fares kept %d cents and paid back %d cents; %d passengers in bookings that another system holds",
			f.noShows.Passengers, f.noShows.Bookings, f.noShows.Cancelled, f.noShows.Seats, f.noShows.Told, f.noShows.Kept, f.noShows.Refunded, f.noShows.Elsewhere)
		t.Logf("    the carriers bill each other %d coupons, %d cents net; of %d codeshare bookings sold on the day the carrier that flies had the ticket of %d, and the billing has %d",
			f.billed, f.net, f.daySold, f.advised, f.dayBilled)
	}
	if len(got) < 3 {
		// The laws compare the 3 days.
		return
	}
	never, door, each := got[host.CouponsNever], got[host.CouponsAtTheDoor], got[host.CouponsAtEachStep]
	if never.counts != (host.CouponCounts{}) || never.coupons["F"] != 0 || never.coupons["C"] != 0 {
		t.Errorf("a day with no coupon changed has the counts %+v and the coupons %v", never.counts, never.coupons)
	}
	// The laws below are of a day whose carriers fly their own tickets.
	// Where a carrier of the measure flies for another, a coupon is on 2
	// records, the second changes when a message comes, and a booking that
	// is sold on the day has a locator of the run, with its own draw of
	// who comes. The measure of such a day gives its figures and holds no
	// law.
	if door.billed > 0 || each.billed > 0 || never.daySold > 0 {
		return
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
