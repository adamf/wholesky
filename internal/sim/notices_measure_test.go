package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/gateway"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/fill"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/world"
)

// What the notices do to a day, on a world file. Run it with
// WHOLESKY_WORLD=world.json and -v. WHOLESKY_CARRIERS names the carriers
// of the world file to fly, and is AS, A3, BA and JQ when it is not set:
// a carrier in the United States, one under Regulation 261, one under the
// United Kingdom's copy of it, and one under neither. The figures are in
// docs/run-a-carrier.md.
//
// The day is flown 3 times, once for each policy of the tell lever. Each
// time the carriers' flights are filled to 85 per cent, and each carrier
// cancels the 6 fullest of its flights that leave after 08:00, each 2
// hours before it leaves: that is when the plan announces a cancellation.
// Before each cancellation the parties that were not told, and are at the
// airport by that minute, answer. At the end of the day each party has
// been to the airport, and the scorecard is read.
//
// Each carrier also announces a delay of 6 hours of the next 6 of those
// flights, each 125 minutes before it leaves: that is when the plan
// announces a delay. 6 hours is a long delay under each law. Before the day
// an online agency, a travel management company and a travel agent each
// book 1 passenger on each of the 12 flights through the distribution
// system, with the contact that the day's fill gives the channel. The
// distribution system's engine works its queue after each cancellation.
// The agencies tell their customers at their minutes.
//
// WHOLESKY_MEASURE names a part of the day to fly alone: cancellations or
// delays. A party of a long delay that asks for another flight can go to a
// flight that is cancelled later, and it asks sooner when it is told, so
// the 2 parts together do not show what the notice does by itself.
//
// It is a measurement, and it holds the day to its laws. Each passenger
// of a carrier's own book is moved, is left or has the money back, and
// no party is still to answer. A carrier that tells nobody has nobody
// told and no notice, and its passengers answer at the airport. The 3
// days cancel the same flights with the same passengers.
func TestWhatTheNoticesDoToADayOnAWorld(t *testing.T) {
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
		flights, seats, elsewhere, moved, left, refunded, told, home int
		// passengers is the passengers whom the notices were for, and held
		// the minutes for which the seats of the passengers who asked for
		// the money back were held before the carrier knew: a seat for a
		// minute is 1.
		passengers, toAnswer, heldMin                           int
		notReached, answers, sent                               map[string]int
		asked, refunds, others, ground, rights, profit, revenue int64
		// The long delays, the bookings that a distribution system holds,
		// and what the law owes for the cancelled flights by the rule
		// before 25 December 2026 and by the flights that each party was
		// offered.
		delays              delaysView
		held                heldView
		owedFlat, owedByWay int64
	}
	fly := func(policy string) map[string]figures {
		var all world.Manifest
		if err := json.Unmarshal(raw, &all); err != nil {
			t.Fatal(err)
		}
		// The carriers named, and their flights. Every airport stays.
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
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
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
		w := seatWorld{s}
		var dead, late []world.Flight
		for _, code := range codes {
			tn := s.Tenants[code]
			if tn == nil {
				t.Fatalf("the world file has no carrier %s", code)
			}
			if err := tn.SetTellPolicy(policy); err != nil {
				t.Fatal(err)
			}
			var later []world.Flight
			for _, f := range s.Flights[code] {
				flies(s, f)
				if f.DepMin >= 8*60 {
					later = append(later, f)
				}
			}
			sort.Slice(later, func(i, j int) bool {
				if a, b := soldOn(tn, later[i], day), soldOn(tn, later[j], day); a != b {
					return a > b
				}
				return later[i].Number+later[i].From < later[j].Number+later[j].From
			})
			dead = append(dead, later[:min(6, len(later))]...)
			if len(later) > 6 {
				late = append(late, later[6:min(12, len(later))]...)
			}
		}
		switch os.Getenv("WHOLESKY_MEASURE") {
		case "cancellations":
			late = nil
		case "delays":
			dead = nil
		}
		// The agencies' bookings, through the distribution system.
		wire := strings.ToUpper(day.Format("02Jan"))
		booked := map[string]int{}
		var kinds []struct{ code, name, kind string }
		for _, kind := range []string{market.OTA, market.TMC, market.Agency} {
			for _, a := range s.commerce.agencies {
				if a.Kind == kind {
					kinds = append(kinds, struct{ code, name, kind string }{a.Code, a.Name, a.Kind})
					break
				}
			}
		}
		n := 0
		for _, f := range append(append([]world.Flight(nil), dead...), late...) {
			for _, a := range kinds {
				n++
				surname := fmt.Sprintf("AGENCY%c%c%c", 'A'+n/676%26, 'A'+n/26%26, 'A'+n%26)
				email, mobile, refused := fill.ContactFor(a.kind, "ANN", surname, fill.ContactNumber(surname))
				res, err := s.GDS.Book(ctx, &gateway.BookingRequest{
					Passengers: []gateway.BookingPassenger{{Surname: surname, Given: "ANN", Title: "MS", Email: email, Mobile: mobile, ContactRefused: refused}},
					Segments: []gateway.BookingSegment{{Carrier: f.Carrier, FlightNum: f.Number, Class: "Y", Date: wire, Board: f.From, Off: f.To, Seats: 1,
						DepartTime: hhmm(f.DepMin), ArriveTime: hhmm(f.ArrMin)}},
					Agent: a.code, ReceivedFrom: a.name, Channel: "sim",
				})
				if err != nil {
					continue
				}
				for wait := time.Now().Add(10 * time.Second); time.Now().Before(wait); time.Sleep(20 * time.Millisecond) {
					if ok, _ := s.Settled(ctx, res.PNR.RecordLocator); ok {
						booked[f.Carrier+f.Number+f.From]++
						break
					}
				}
			}
		}
		// heldOn is the agencies' bookings of a flight that the distribution
		// system has put on its queue.
		heldOn := func(f world.Flight) int {
			s.agencies.mu.Lock()
			defer s.agencies.mu.Unlock()
			k := 0
			for _, hb := range s.agencies.held {
				if hb.f.Carrier == f.Carrier && hb.f.Number == f.Number && hb.f.From == f.From {
					k++
				}
			}
			return k
		}
		queued := func(f world.Flight) {
			for wait := time.Now().Add(15 * time.Second); time.Now().Before(wait) && heldOn(f) < booked[f.Carrier+f.Number+f.From]; time.Sleep(20 * time.Millisecond) {
			}
		}
		// Each flight is cancelled 2 hours before it leaves, in the order
		// of the clock, and its pass ends before the next is cancelled.
		sort.SliceStable(dead, func(i, j int) bool {
			if dead[i].DepMin != dead[j].DepMin {
				return dead[i].DepMin < dead[j].DepMin
			}
			return dead[i].Carrier+dead[i].Number < dead[j].Carrier+dead[j].Number
		})
		// airport has each party that was not told, and is at the airport
		// by a minute, answer.
		airport := func(minute int) {
			for _, code := range codes {
				tn := s.Tenants[code]
				tn.AtTheAirport(minute)
				for wait := time.Now().Add(10 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
					busy := false
					for _, r := range tn.Reaccommodation(false) {
						busy = busy || r.Working
					}
					for _, d := range tn.Delays(false) {
						busy = busy || d.Working
					}
					if !busy {
						break
					}
					if time.Now().After(wait) {
						t.Fatalf("the answers of %s at the airport at minute %d did not end", code, minute)
					}
				}
			}
			// The agencies whose minute has come tell their customers.
			s.agenciesAt(ctx, minute)
			s.agencies.wg.Wait()
		}
		// The cancellations and the delays of the day, in the order of the
		// clock: a cancellation 2 hours before its flight, and a delay 125
		// minutes before.
		type event struct {
			f      world.Flight
			at     int
			cancel bool
		}
		var events []event
		for _, f := range dead {
			events = append(events, event{f, f.DepMin - cancelledBefore, true})
		}
		for _, f := range late {
			events = append(events, event{f, f.DepMin - 125, false})
		}
		sort.SliceStable(events, func(i, j int) bool {
			if events[i].at != events[j].at {
				return events[i].at < events[j].at
			}
			return events[i].f.Carrier+events[i].f.Number < events[j].f.Carrier+events[j].f.Number
		})
		for _, ev := range events {
			f := ev.f
			s.clock.Sync(time.Now(), float64(ev.at), 0)
			airport(ev.at)
			tn := s.Tenants[f.Carrier]
			if !ev.cancel {
				if _, err := w.Act(ctx, f.Carrier, airline.Action{Kind: "retime", Flight: f.Carrier + f.Number, Board: f.From, Minutes: 360}); err != nil {
					t.Fatal(err)
				}
				for wait := time.Now().Add(10 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
					if d, ok := tn.DelayOf(f); ok && !d.Working {
						break
					}
					if time.Now().After(wait) {
						t.Fatalf("the answers to the delay of %s%s did not end", f.Carrier, f.Number)
					}
				}
				queued(f)
				continue
			}
			if _, err := w.Act(ctx, f.Carrier, airline.Action{Kind: "cancel", Flight: f.Carrier + f.Number, Board: f.From}); err != nil {
				t.Fatal(err)
			}
			for wait := time.Now().Add(10 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
				if r, ok := tn.ReaccommodationOf(f); ok && r.Passes > 0 && !r.Working {
					break
				}
				if time.Now().After(wait) {
					t.Fatalf("the pass over %s%s did not end", f.Carrier, f.Number)
				}
			}
			// The distribution system's engine works its queue, after the
			// carrier's own passengers have had the first call on the seats.
			queued(f)
			if _, err := s.irops[0].Work(ctx); err != nil {
				t.Logf("the distribution system's engine: %v", err)
			}
		}
		airport(24 * 60)
		out := map[string]figures{}
		for _, code := range codes {
			tn := s.Tenants[code]
			v, ok := w.Reaccommodation(code, "", "")
			if !ok {
				t.Fatalf("%s has no list", code)
			}
			view := v.(reaccomView)
			fg := figures{flights: view.Cancelled, seats: view.Seats, moved: view.Moved, left: view.Left, refunded: view.Refunded, told: view.Told, home: view.Home,
				passengers: view.Notices.Passengers, toAnswer: view.ToAnswer,
				notReached: view.Notices.NotReached, answers: view.Notices.Answers, sent: view.Notices.Sent, asked: view.RefundAsked}
			for _, r := range view.Flights {
				fg.elsewhere += r.Elsewhere
				if r.Moved+r.Left+r.Refunded != r.Seats {
					t.Errorf("%s under %q: %d moved, %d left and %d with the money back are not the %d seats of the carrier's own book", r.Flight, policy, r.Moved, r.Left, r.Refunded, r.Seats)
				}
			}
			// How long the seats of a passenger who asked for the money
			// back were held: from the cancellation to the minute at which
			// a party that was not told was at the airport. A party that
			// was told, or was at the airport already, answered at once.
			for _, r := range tn.Reaccommodation(true) {
				for _, m := range r.List {
					if m.Refunded && m.AnswersAt > r.DepMin-cancelledBefore {
						fg.heldMin += m.Seats * (m.AnswersAt - (r.DepMin - cancelledBefore))
					}
				}
			}
			if n, _ := tn.Notices(); n.Policy != policy {
				t.Errorf("%s has the policy %q, want %q", code, n.Policy, policy)
			}
			sc := w.scoreAt(code, dayEnd)
			fg.refunds, fg.others, fg.ground, fg.rights = sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Costs["ground staff"], sc.Costs["passenger rights"]
			fg.profit, fg.revenue = sc.Profit, sc.Revenue
			fg.delays, fg.held = view.Delays, view.Distribution
			if fg.delays.ToAnswer != 0 || fg.held.ToTell != 0 {
				t.Errorf("%s under %q: %d passengers of a delay and %d of a distribution system have not answered at the end of the day", code, policy, fg.delays.ToAnswer, fg.held.ToTell)
			}
			for _, f := range dead {
				if f.Carrier != code {
					continue
				}
				sold, _ := w.booked(f)
				had, home, _, _, list := s.cancelledFlight(f, sold)
				fg.owedFlat += s.owedCancelled(f, s.fate.Of(f), had, home, nil)
				fg.owedByWay += s.owedCancelled(f, s.fate.Of(f), had, home, list)
			}
			out[code] = fg
		}
		return out
	}
	usd := func(cents int64) float64 { return float64(cents) / 100 }
	policies := []string{host.TellNobody, host.TellAtOnce, host.TellWithFlight}
	got := map[string]map[string]figures{}
	for _, p := range policies {
		got[p] = fly(p)
	}
	for _, code := range codes {
		base := got[host.TellNobody][code]
		if base.told != 0 || base.home != 0 || len(base.sent) != 0 || base.passengers != 0 || (len(base.answers) == 0 && os.Getenv("WHOLESKY_MEASURE") != "delays") {
			t.Errorf("%s told nobody, and has %d told, %d at home, the notices %v for %d passengers, and the answers %v at the airport", code, base.told, base.home, base.sent, base.passengers, base.answers)
		}
		for _, p := range policies {
			f := got[p][code]
			// The 3 days cancel the same flights. A party of a long delay
			// that asks for another flight can go to a flight that is
			// cancelled later, and it asks sooner when it is told: the
			// passengers of the cancelled flights can differ by those.
			if f.flights != base.flights {
				t.Errorf("%s under %q: %d flights with %d and %d seats, and with nobody told %d flights with %d and %d", code, p, f.flights, f.seats, f.elsewhere, base.flights, base.seats, base.elsewhere)
			}
			if f.toAnswer != 0 {
				t.Errorf("%s under %q: %d passengers have not answered at the end of the day", code, p, f.toAnswer)
			}
			t.Logf("%s, tell %q: %d cancelled flights, %d passengers in its own book and %d held elsewhere; told %d (at home %d), not reached %v; notices %v for %d passengers; answers %v; moved %d, left %d, money back %d",
				code, p, f.flights, f.seats, f.elsewhere, f.told, f.home, f.notReached, f.sent, f.passengers, f.answers, f.moved, f.left, f.refunded)
			t.Logf("    fares asked back $%.2f; refunds $%.2f; seats on other carriers $%.2f; agents at the airport $%.2f; passenger rights $%.2f; seats held before the carrier knew %.1f seat-hours; profit of the day $%.2f (%+.2f against nobody told)",
				usd(f.asked), usd(f.refunds), usd(f.others), usd(f.ground), usd(f.rights), float64(f.heldMin)/60, usd(f.profit), usd(f.profit-base.profit))
			d, h := f.delays, f.held
			t.Logf("    long delays: %d flights, %d passengers in its own book, %d that connect, %d told; answers %v; %d with the money back ($%.2f), %d with another flight %v",
				d.Flights, d.Passengers, d.Connecting, d.Told, d.Answers, d.Refunded, usd(d.RefundAsked), d.Moved, d.ByKind)
			line := ""
			for _, kind := range []string{market.OTA, market.TMC, market.Agency} {
				if k := h.Kinds[kind]; k != nil {
					line += fmt.Sprintf(" %s %d of %d told after %.1f min;", kind, k.Told, k.Passengers, k.AfterMin)
				}
			}
			t.Logf("    held by a distribution system: %d bookings of %d passengers; told %d by %v, after %.1f min;%s answers %v; %d with the money back, %d with no flight",
				h.Bookings, h.Passengers, h.Told, h.By, h.AfterMin, line, h.Answers, h.Refunded, h.Left)
			t.Logf("    owed for the cancelled flights: $%.2f with each passenger 3 hours late, $%.2f by the flights that each party was offered",
				usd(f.owedFlat), usd(f.owedByWay))
		}
	}
}
