package sim

import (
	"context"
	"log/slog"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/adamf/wholesky/internal/world"
)

// momentsWorld is a world by the local clock of 2 carriers that meet at 1
// airport, XMM. AA's day begins at 00:00 UTC and BB's at 10:00 UTC (minute
// 600). The minutes are of each carrier's own day.
//
//	AA 0001 XAA-XMM 1360-1420   it lands at 23:40 UTC
//	AA 0002 XAA-XMM 460-520     it lands at 08:40 UTC
//	AA 0003 XMM-XAA 360-420     it leaves at 06:00 UTC
//	BB 0001 XMM-XBB 1460-1520   it leaves at 00:20 UTC, in BB's day of the UTC day before
//	BB 0002 XMM-XBB 1425-1485   it leaves at 23:45 UTC
//	BB 0003 XMM-XBB 2000-2060   it leaves at 09:20 UTC
//	BB 0004 XMM-XBB 1800-1860   it leaves at 06:00 UTC
func momentsWorld() *world.Manifest {
	m := &world.Manifest{Clock: world.ClockLocal}
	for i, iata := range []string{"XMM", "XAA", "XBB"} {
		m.Airports = append(m.Airports, world.Airport{IATA: iata, ICAO: "X" + iata, Name: iata, City: iata, Country: "Testland", Lat: 40, Lon: float64(i) * 6, TZ: "Etc/UTC"})
	}
	for _, c := range []struct {
		code, hub string
		start     int
	}{{"AA", "XAA", 0}, {"BB", "XBB", 600}} {
		m.Carriers = append(m.Carriers, world.Carrier{Designator: c.code, Name: c.code + " Airways", Country: "Testland", ICAO: c.code + "X", Hub: c.hub,
			TTYAddress: c.hub + "RM" + c.code, Format: "typeb", Transport: "tcp", Routes: 2, DayStart: c.start})
	}
	leg := func(code, num, from, to string, dep, arr int, tail string) {
		m.Flights = append(m.Flights, world.Flight{Carrier: code, Number: num, From: from, To: to, DepMin: dep, ArrMin: arr, BlockMin: arr - dep,
			Equipment: "320", Seats: 100, KM: 500, Tail: tail})
	}
	leg("AA", "0001", "XAA", "XMM", 1360, 1420, "NA1")
	leg("AA", "0002", "XAA", "XMM", 460, 520, "NA2")
	leg("AA", "0003", "XMM", "XAA", 360, 420, "NA3")
	leg("BB", "0001", "XMM", "XBB", 1460, 1520, "NB1")
	leg("BB", "0002", "XMM", "XBB", 1425, 1485, "NB2")
	leg("BB", "0003", "XMM", "XBB", 2000, 2060, "NB3")
	leg("BB", "0004", "XMM", "XBB", 1800, 1860, "NB4")
	return m
}

// The flights of 2 carriers are compared by their UTC moments.
//
// AA's day begins at 00:00 UTC and BB's at 10:00 UTC. A traveller goes
// from XAA to XBB over XMM: AA to XMM, and BB from there. A connection
// needs 30 minutes at XMM and is not longer than 300.
//
// At 20:00 UTC each carrier is in the UTC day. AA 1 lands at 23:40 UTC.
// BB 1 leaves at minute 1,460 of BB's day, which is 00:20 UTC: 40 minutes
// after, across minute 1,440. The shop offers the 2. BB 2 leaves at 23:45
// UTC, 5 minutes after AA 1 lands: no connection.
//
// At 05:00 UTC of the next UTC day BB is in the day before, until 10:00.
// AA 2 lands at 08:40 UTC. BB 3 leaves at minute 2,000 of BB's day, which
// is 09:20 UTC of this UTC day: 40 minutes after. By the minutes alone the
// wait is 1,480, and the shop offers the 2 by the UTC moments. BB 1, at
// minute 1,460, left at 00:20 UTC of this day: by the minutes alone it
// leaves 40 minutes after AA 1 lands at 1,420, and it is gone.
//
// A closure of XMM at 05:00 UTC is in the plan of each carrier's day: at
// minute 300 in the plan of the UTC day, which AA reads, and at minute
// 1,740 in the plan of the day before, which BB reads. AA 3 and BB 4 leave
// XMM at 06:00 UTC, and the 2 are cancelled. A weather system over XMM
// from 06:00 to 08:00 UTC halves the runway's rate at 06:40 UTC in the 2
// plans: at minute 400 of the one and at minute 1,840 of the other.
func TestTwoCarriersMeetAtAUTCMoment(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a world")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, err := Boot(ctx, momentsWorld(), Options{GDSCount: 1, Still: true, Warp: 600, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	offered := func() map[string]bool {
		out := map[string]bool{}
		for i := 0; i < 20; i++ {
			for _, p := range s.pathsFor(rand.New(rand.NewSource(int64(i))), "XAA", "XBB") {
				var legs []string
				for _, f := range p {
					legs = append(legs, f.Carrier+strings.TrimLeft(f.Number, "0"))
				}
				out[strings.Join(legs, "+")] = true
			}
		}
		return out
	}
	atMinute(s, 20*60)
	if s.isBack("AA") || s.isBack("BB") {
		t.Fatal("at 20:00 UTC a carrier is in the day before")
	}
	got := offered()
	if !got["AA1+BB1"] {
		t.Errorf("at 20:00 UTC the shop offers %v, and not AA 1 with BB 1, which leaves 40 minutes after AA 1 lands, across 00:00 UTC", got)
	}
	if got["AA1+BB2"] {
		t.Errorf("the shop offers AA 1 with BB 2, which leaves 5 minutes after AA 1 lands")
	}

	atMinute(s, 5*60)
	if s.isBack("AA") || !s.isBack("BB") {
		t.Fatal("at 05:00 UTC AA is in the day before, or BB is not")
	}
	got = offered()
	if !got["AA2+BB3"] {
		t.Errorf("at 05:00 UTC the shop offers %v, and not AA 2 with BB 3, which leaves at 09:20 UTC, 40 minutes after AA 2 lands", got)
	}
	if got["AA1+BB1"] {
		t.Errorf("at 05:00 UTC the shop offers AA 1 with BB 1, which left at 00:20 UTC of this day")
	}

	// A traveller at XMM at 05:00 UTC can buy the flights of BB that are
	// still to leave by the UTC clock: BB 4 at 06:00 and BB 3 at 09:20.
	// BB 2 left at 23:45 UTC and BB 1 at 00:20 UTC, though their minutes,
	// 1,425 and 1,460, are after minute 300.
	direct := map[string]bool{}
	for i := 0; i < 20; i++ {
		for _, p := range s.pathsFor(rand.New(rand.NewSource(int64(i))), "XMM", "XBB") {
			if len(p) == 1 {
				direct[p[0].Carrier+strings.TrimLeft(p[0].Number, "0")] = true
			}
		}
	}
	if !direct["BB3"] || !direct["BB4"] || direct["BB1"] || direct["BB2"] {
		t.Errorf("at 05:00 UTC the shop offers %v from XMM to XBB, want BB 3 and BB 4 and no flight that has left", direct)
	}
	// The weather of 06:00 to 08:00 UTC, in each plan at its own minutes.
	if _, err := s.applyInject(ctx, nocEvent{Kind: "weather", Airport: "XMM", Start: 360, Duration: 120, Factor: 0.5}); err != nil {
		t.Fatal(err)
	}
	day, before := s.dayPlan("AA"), s.dayPlan("BB")
	if day == before {
		t.Fatal("the 2 carriers read 1 plan at 05:00 UTC")
	}
	normal, now := day.RunwayRate("XMM", 400)
	normalB, nowB := before.RunwayRate("XMM", 1840)
	if now >= normal || now != nowB || normal != normalB {
		t.Errorf("at 06:40 UTC the runway of XMM has %v of %v an hour in the plan of the UTC day and %v of %v in the plan of the day before, want the same lower rate", now, normal, nowB, normalB)
	}
	if _, clear := before.RunwayRate("XMM", 400); clear != normalB {
		t.Errorf("the plan of the day before has the weather at its minute 400, which is 06:40 UTC of the day before")
	}

	// The closure at 05:00 UTC.
	var aa3, bb4 world.Flight
	for _, f := range s.everyFlight() {
		switch f.Carrier + f.Number {
		case "AA0003":
			aa3 = f
		case "BB0004":
			bb4 = f
		}
	}
	if err := s.chaos("close", "XMM"); err != nil {
		t.Fatal(err)
	}
	within(t, "the flights that leave XMM at 06:00 UTC were not cancelled", func() bool {
		return s.fateOf(aa3).Cancelled && s.fateOf(bb4).Cancelled
	})
	if shut := day.ShutFor("XMM", 360); shut <= 0 {
		t.Errorf("the plan of the UTC day does not have XMM shut at 06:00 UTC")
	}
	if shut := before.ShutFor("XMM", 1800); shut <= 0 {
		t.Errorf("the plan of the day before does not have XMM shut at its minute 1,800, which is 06:00 UTC")
	}
}
