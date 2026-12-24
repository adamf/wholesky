package sim

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/host"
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
		passengers, toAnswer, held                              int
		notReached, answers, sent                               map[string]int
		asked, refunds, others, ground, rights, profit, revenue int64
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
		var dead []world.Flight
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
					if !busy {
						break
					}
					if time.Now().After(wait) {
						t.Fatalf("the answers of %s at the airport at minute %d did not end", code, minute)
					}
				}
			}
		}
		for _, f := range dead {
			s.clock.Sync(time.Now(), float64(f.DepMin-cancelledBefore), 0)
			airport(f.DepMin - cancelledBefore)
			if _, err := w.Act(ctx, f.Carrier, airline.Action{Kind: "cancel", Flight: f.Carrier + f.Number, Board: f.From}); err != nil {
				t.Fatal(err)
			}
			tn := s.Tenants[f.Carrier]
			for wait := time.Now().Add(10 * time.Minute); ; time.Sleep(50 * time.Millisecond) {
				if r, ok := tn.ReaccommodationOf(f); ok && r.Passes > 0 && !r.Working {
					break
				}
				if time.Now().After(wait) {
					t.Fatalf("the pass over %s%s did not end", f.Carrier, f.Number)
				}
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
						fg.held += m.Seats * (m.AnswersAt - (r.DepMin - cancelledBefore))
					}
				}
			}
			if n, _ := tn.Notices(); n.Policy != policy {
				t.Errorf("%s has the policy %q, want %q", code, n.Policy, policy)
			}
			sc := w.scoreAt(code, dayEnd)
			fg.refunds, fg.others, fg.ground, fg.rights = sc.Costs["refunds"], sc.Costs[costOtherCarriers], sc.Costs["ground staff"], sc.Costs["passenger rights"]
			fg.profit, fg.revenue = sc.Profit, sc.Revenue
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
		if base.told != 0 || base.home != 0 || len(base.sent) != 0 || base.passengers != 0 || len(base.answers) == 0 {
			t.Errorf("%s told nobody, and has %d told, %d at home, the notices %v for %d passengers, and the answers %v at the airport", code, base.told, base.home, base.sent, base.passengers, base.answers)
		}
		for _, p := range policies {
			f := got[p][code]
			if f.flights != base.flights || f.seats != base.seats || f.elsewhere != base.elsewhere {
				t.Errorf("%s under %q: %d flights with %d and %d seats, and with nobody told %d flights with %d and %d", code, p, f.flights, f.seats, f.elsewhere, base.flights, base.seats, base.elsewhere)
			}
			if f.toAnswer != 0 {
				t.Errorf("%s under %q: %d passengers have not answered at the end of the day", code, p, f.toAnswer)
			}
			t.Logf("%s, tell %q: %d cancelled flights, %d passengers in its own book and %d held elsewhere; told %d (at home %d), not reached %v; notices %v for %d passengers; answers %v; moved %d, left %d, money back %d",
				code, p, f.flights, f.seats, f.elsewhere, f.told, f.home, f.notReached, f.sent, f.passengers, f.answers, f.moved, f.left, f.refunded)
			t.Logf("    fares asked back $%.2f; refunds $%.2f; seats on other carriers $%.2f; agents at the airport $%.2f; passenger rights $%.2f; seats held before the carrier knew %.1f seat-hours; profit of the day $%.2f (%+.2f against nobody told)",
				usd(f.asked), usd(f.refunds), usd(f.others), usd(f.ground), usd(f.rights), float64(f.held)/60, usd(f.profit), usd(f.profit-base.profit))
		}
	}
}
