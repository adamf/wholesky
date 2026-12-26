package sim

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"
)

// slowWrites is a carrier's book in which the write of 1 record takes a
// time, as a write does on a machine under load. It keeps the statuses
// that the record's first coupon had at each write.
type slowWrites struct {
	store.Store
	locator string
	delay   time.Duration
	mu      sync.Mutex
	wrote   []pnr.CouponStatus
	// tried counts the writes that have ended, done or refused.
	tried int
}

func (b *slowWrites) UpdatePNR(ctx context.Context, p *pnr.PNR, expected int64, events []store.Event) error {
	if p.RecordLocator != b.locator {
		return b.Store.UpdatePNR(ctx, p, expected, events)
	}
	time.Sleep(b.delay)
	err := b.Store.UpdatePNR(ctx, p, expected, events)
	b.mu.Lock()
	b.tried++
	if err == nil && len(p.Tickets) > 0 && len(p.Tickets[0].Coupons) > 0 {
		b.wrote = append(b.wrote, p.Tickets[0].Coupons[0].Status)
	}
	b.mu.Unlock()
	return err
}

// errorLines is a log that keeps the lines at the level of an error.
type errorLines struct {
	mu    sync.Mutex
	lines []string
}

func (e *errorLines) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelError }
func (e *errorLines) WithAttrs([]slog.Attr) slog.Handler           { return e }
func (e *errorLines) WithGroup(string) slog.Handler                { return e }
func (e *errorLines) Handle(_ context.Context, r slog.Record) error {
	line := r.Message
	r.Attrs(func(a slog.Attr) bool {
		line += " " + a.Key + "=" + a.Value.String()
		return true
	})
	e.mu.Lock()
	e.lines = append(e.lines, line)
	e.mu.Unlock()
	return nil
}

// A coupon message of the last door of a day is recorded before the day's
// books go. BA sold a passenger a seat on LH0902 on a BA ticket, and LH
// has the booking with that ticket, as BA advised it. LH checks the
// passenger in, and BA's ticket has the coupon under airport control (A).
//
// LH's door closes in the last minute of the day: LH tells BA that the
// coupon is flown. BA's book takes 2 seconds to write the record, and the
// day ends at once. The world writes its books again each night, so the
// end of the day takes each record. The end of the day waits for BA's answer to LH: BA
// writes the flown coupon, and then the books go. BA's reservation system
// logs no error.
//
// Until 25 December 2026 the books went while BA was writing. BA's write
// found no record, and BA's gateway logged "could not record a coupon
// status change".
func TestACouponMessageIsRecordedBeforeTheDaysBooksGo(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, lh, day, f := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate, by["LH0902"]
	ours := priced(ticketed(preDay(1, "OVER", 1, day, "direct", f), s.accountingCode("BA"), 1), 15000)
	s.Ledger.Load(ours)
	if err := ba.Store.LoadPNRs(ctx, []*pnr.PNR{ours}, "fill"); err != nil {
		t.Fatal(err)
	}
	theirs := preDay(1, "OVER", 1, day, "typeb", f)
	theirs.RecordLocator, theirs.Origin.Party = "LHX001", "BA"
	theirs.Locators = []pnr.ExternalLocator{{Owner: "BA", Value: "PAX001"}}
	theirs.Tickets = []pnr.Ticket{{Number: ours.Tickets[0].Number, PaxRef: 1, IssuedAt: theirs.CreatedAt, IssuedBy: "BA", AdvisedBy: "BA",
		Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 1, Status: pnr.CouponOpen}}}}
	if err := lh.Store.LoadPNRs(ctx, []*pnr.PNR{theirs}, "fill"); err != nil {
		t.Fatal(err)
	}
	if _, err := lh.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if _, fl := atTheCounter(ctx, t, lh, f, day, 1); fl.Counts().Accepted != 1 {
		t.Fatalf("LH's check-in accepted %d of 1", fl.Counts().Accepted)
	}
	within(t, "BA was not told that LH has the coupon", func() bool { return documents(t, ba, "PAX001") == "LH0902 A" })
	within(t, "LH does not have BA's answer to its first message", func() bool { return len(lh.Gateway.TicketControlAwaited()) == 0 })

	// From here BA's book is slow, and BA's errors are kept. The world
	// writes its books again each night, as a filled world does: the end
	// of the day takes each record of the day.
	slow := &slowWrites{Store: ba.Gateway.Store, locator: "PAX001", delay: 2 * time.Second}
	ba.Gateway.Store = slow
	logged := &errorLines{}
	ba.Gateway.Log = slog.New(logged)
	s.fill = 0.5

	key := dcs.Key{Flight: "LH0902", Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	fl, _ := lh.DCS.Flight(key)
	for _, p := range fl.Passengers {
		if _, err := lh.DCS.Board(ctx, key, p.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err := lh.Close(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	if got := lh.Gateway.TicketControlAwaited()["BA"]; got != 1 {
		t.Fatalf("after the door LH awaits %d answers of BA, want 1", got)
	}
	if s.wrapDay(ctx) {
		t.Fatal("the world stopped at midnight")
	}
	// The books of the day have gone when BA's book has no record of it.
	within(t, "the end of the day did not take BA's record", func() bool {
		_, err := ba.Store.GetPNR(ctx, "PAX001")
		return err != nil
	})
	within(t, "BA's write of the flown coupon did not end", func() bool {
		slow.mu.Lock()
		defer slow.mu.Unlock()
		return slow.tried == 1
	})
	slow.mu.Lock()
	wrote := append([]pnr.CouponStatus(nil), slow.wrote...)
	slow.mu.Unlock()
	if len(wrote) != 1 || wrote[0] != pnr.CouponFlown {
		t.Errorf("BA wrote the coupon as %v before its book went, want 1 write of F", wrote)
	}
	logged.mu.Lock()
	defer logged.mu.Unlock()
	if len(logged.lines) != 0 {
		t.Errorf("BA's reservation system logged %d errors, want none:\n%s", len(logged.lines), strings.Join(logged.lines, "\n"))
	}
	if got := lh.Gateway.TicketControlAwaited(); len(got) != 0 {
		t.Errorf("after midnight LH awaits %v, want nothing", got)
	}
}

// advisedOn is a booking of 1 passenger on LH0902 in LH's book, with a
// ticket that another party issued and advised.
func advisedOn(ctx context.Context, t *testing.T, s *Sim, n int, by string) {
	t.Helper()
	lh, f := s.Tenants["LH"], s.Flights["LH"][0]
	for _, g := range s.Flights["LH"] {
		if g.Number == "0902" {
			f = g
		}
	}
	rec := ticketed(preDay(n, "OVER", 1, s.BookingDate, "typeb", f), "999", n)
	rec.Tickets[0].AdvisedBy, rec.Origin.Party = by, by
	if err := lh.Store.LoadPNRs(ctx, []*pnr.PNR{rec}, "fill"); err != nil {
		t.Fatal(err)
	}
}

// The end of a day waits for the nodes of this machine, and for no longer
// than its limit. LH's airport checks in 2 passengers of LH0902. The
// ticket of the first is of ZZ, which is no carrier of this world: LH's
// message to ZZ has no answer, and the end of the day does not wait for
// it. It reports nothing left, and LH forgets the message.
//
// The ticket of the second is BA's, and BA's link is cut: BA does not
// answer. The end of the day waits for its limit and reports 1 message
// with no answer. LH forgets that one too. A wait that is called off does
// not wait for its limit, and reports the 2 messages that LH has out then.
//
// A distribution system is a node of this machine: its count is forgotten
// with the carriers'.
func TestTheEndOfADayWaitsForTheNodesOfThisMachine(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
	defer cancel()
	s, by := bootRerouteWorld(ctx, t, time.Hour)
	ba, lh, day, f := s.Tenants["BA"], s.Tenants["LH"], s.BookingDate, by["LH0902"]
	advisedOn(ctx, t, s, 1, "ZZ")
	if _, err := lh.RebuildInventory(ctx); err != nil {
		t.Fatal(err)
	}
	if _, fl := atTheCounter(ctx, t, lh, f, day, 1); fl.Counts().Accepted != 1 {
		t.Fatalf("LH's check-in accepted %d of 1", fl.Counts().Accepted)
	}
	if got := lh.Gateway.TicketControlAwaited(); got["ZZ"] != 1 || len(got) != 1 {
		t.Fatalf("LH awaits %v, want 1 answer of ZZ", got)
	}
	if left := s.awaitCoupons(ctx, 5*time.Second); left != 0 {
		t.Errorf("the end of the day waited for %d messages to a party that is not here, want 0", left)
	}
	if got := lh.Gateway.TicketControlAwaited(); len(got) != 0 {
		t.Errorf("after the wait LH awaits %v, want nothing", got)
	}

	// BA is here and does not answer.
	ba.Sever()
	advisedOn(ctx, t, s, 2, "BA")
	if err := lh.SendADL(ctx, f, day); err != nil {
		t.Fatal(err)
	}
	key := dcs.Key{Flight: "LH0902", Date: strings.ToUpper(day.Format("02Jan")), Board: f.From}
	within(t, "LH's airport does not have the second passenger", func() bool {
		fl, err := lh.DCS.Flight(key)
		return err == nil && len(fl.Passengers) == 2 && fl.Passengers[1].Ticket != ""
	})
	acc, err := lh.DCS.Accept(ctx, key, dcs.AcceptRequest{Locator: "PAX002", Surname: "OVER"})
	if err != nil {
		t.Fatal(err)
	}
	lh.OnAccept(ctx, acc)
	if got := lh.Gateway.TicketControlAwaited(); got["BA"] != 1 {
		t.Fatalf("LH awaits %v, want 1 answer of BA", got)
	}
	// The limit is 300 ms. The test allows 20 seconds for a machine under
	// load, and the wait is called off after 40.
	short, stopShort := context.WithTimeout(ctx, 40*time.Second)
	began := time.Now()
	left := s.awaitCoupons(short, 300*time.Millisecond)
	stopShort()
	if d := time.Since(began); left != 1 || d < 300*time.Millisecond || d > 20*time.Second {
		t.Errorf("the end of the day reported %d messages with no answer after %s, want 1 after the limit of 300 ms", left, d)
	}
	if got := lh.Gateway.TicketControlAwaited(); len(got) != 0 {
		t.Errorf("after the limit LH awaits %v, want nothing", got)
	}

	// A wait that is called off ends at once: the limit is 10 minutes, and
	// the test allows 1 for a machine under load.
	rec, err := lh.Store.GetPNR(ctx, "PAX002")
	if err != nil {
		t.Fatal(err)
	}
	// LH tells BA 2 more changes of the coupon: 2 messages have no answer.
	for _, to := range []pnr.CouponStatus{pnr.CouponOpen, pnr.CouponCheckedIn} {
		if _, err := lh.Gateway.ChangeCoupons(ctx, "PAX002", key, []gateway.CouponChange{{Document: rec.Tickets[0].Number.String(), Status: to}},
			gateway.CouponOptions{By: "test", Peer: func(party string) *gateway.Peer {
				return &gateway.Peer{Name: "net", Carrier: party, Format: store.FormatEDIFACT}
			}}); err != nil {
			t.Fatal(err)
		}
	}
	// The distribution system issues a ticket for a flight of ZZ, and
	// tells ZZ over the network: it awaits ZZ's answer.
	g := s.GDSes[0]
	theirs := preDay(3, "AGENT", 1, day, "ota", by["BA0102"])
	theirs.Segments[0].Carrier, theirs.Segments[0].FlightNum, theirs.Status = "ZZ", "0001", pnr.StatusOpen
	if err := g.Store.LoadPNRs(ctx, []*pnr.PNR{theirs}, "fill"); err != nil {
		t.Fatal(err)
	}
	g.GW.AddPeer(&gateway.Peer{Name: "ZZ", Via: "net", Carrier: "ZZ", Format: store.FormatEDIFACT, TTYAddress: "XXXRMZZ"})
	if _, err := g.GW.IssueTickets(ctx, "PAX003", gateway.IssueOptions{AirlineCode: "999", IssuedBy: g.Designator}); err != nil {
		t.Fatal(err)
	}
	if lh.Gateway.TicketControlAwaited()["BA"] != 2 || g.GW.TicketControlAwaited()["ZZ"] != 1 {
		t.Fatalf("LH awaits %v and the system %v, want 2 answers of BA and 1 of ZZ", lh.Gateway.TicketControlAwaited(), g.GW.TicketControlAwaited())
	}
	off, stop := context.WithCancel(ctx)
	stop()
	began = time.Now()
	if left := s.awaitCoupons(off, 10*time.Minute); left != 2 || time.Since(began) > time.Minute {
		t.Errorf("a wait that was called off reported %d after %s, want 2 at once", left, time.Since(began))
	}
	if got := g.GW.TicketControlAwaited(); len(got) != 0 {
		t.Errorf("after the wait the distribution system awaits %v, want nothing", got)
	}
}
