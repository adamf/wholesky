package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/inventory"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// doorTenant is BA with an inventory of 1 flight of its own, BA0600 from
// XBB with 10 seats, and 1 leg that it sells as BA5200 and LH flies as
// LH0960 from XAA.
func doorTenant() (*Tenant, *codeshareResponder) {
	inv := inventory.New("BA", func(carrier, flight, date, board string) (map[string]int, bool) {
		if carrier == "BA" && (flight == "0600" || flight == "5200") {
			return map[string]int{"Y": 10}, true
		}
		return nil, false
	})
	lh := world.Flight{Carrier: "LH", Number: "0960", From: "XAA", To: "XBB", Seats: 10, Marketing: "BA", MarketingNumber: "5200"}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}, Inventory: inv, touched: map[string]bool{}, marketed: marketedBy([]world.Flight{lh})}
	return tn, &codeshareResponder{inv: inv, t: tn}
}

// ask asks the carrier for seats on 1 of its numbers, and gives the
// answer.
func ask(t *testing.T, r *codeshareResponder, number, board string, seats int) string {
	t.Helper()
	p := &pnr.PNR{Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: number, WireDate: "26NOV", Board: board, Off: "XCC", Class: "Y", Status: "HN", Seats: seats}}}
	out, err := r.Decide(context.Background(), p, nil)
	if err != nil {
		t.Fatal(err)
	}
	return out[p.Segments[0].Key()]
}

// soldOn is the seats that the carrier's own count has on a number. The
// count names a flight without the zeros at the start of its number.
func soldOn(tn *Tenant, flight string) int {
	n := 0
	for _, p := range tn.Inventory.Snapshot() {
		if p.Flight == flight[:2]+strings.TrimLeft(flight[2:], "0") {
			n += p.Sold
		}
	}
	return n
}

// While the book of a carrier's day is written, no request is confirmed.
//
// BA0600 has 10 seats. The book of the day is being written: a request
// for 1 seat is answered as unable, and the count has no seat. The fill
// then writes 8 seats, the count has them, and the doors open: 2 seats
// are confirmed, which makes 10 of 10, and the next seat is not.
//
// Until 31 December 2026 the request of the first line was confirmed
// against a count of 0, and the 8 seats of the fill came on top.
func TestNoRequestIsConfirmedWhileTheBookIsWritten(t *testing.T) {
	tn, r := doorTenant()
	tn.BeginLoad()
	if got := ask(t, r, "0600", "XBB", 1); got != "UC" {
		t.Errorf("a request while the book is written answered %q; want UC", got)
	}
	if n := soldOn(tn, "BA0600"); n != 0 || !tn.Loading() {
		t.Errorf("while the book is written the count has %d seats, and the carrier loads: %v; want 0 and true", n, tn.Loading())
	}
	tn.Inventory.Seed(pnr.Segment{Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0600", WireDate: "26NOV", Board: "XBB", Class: "Y", Status: "HK", Seats: 8})
	tn.EndLoad()
	if got := ask(t, r, "0600", "XBB", 2); got != "KK" {
		t.Errorf("2 seats with 8 of 10 sold answered %q; want KK", got)
	}
	if got := ask(t, r, "0600", "XBB", 1); got == "KK" {
		t.Error("seat 11 of 10 was confirmed")
	}
	if n := soldOn(tn, "BA0600"); n != 10 {
		t.Errorf("the count has %d seats; want 10", n)
	}
}

// The number under which a carrier sells a partner's flight is a door to
// the count of the flight that flies, and has no count of its own.
//
// BA sells LH0960 as BA5200. With no view of LH's count, BA confirms a
// request and counts nothing: LH is asked for the seat by message, and
// its inventory decides. With LH's count in view, BA confirms 4 seats
// when LH shows room for 4 and refuses 5. BA's own inventory has no seat
// on BA5200 after each of them. A flight of BA's own is counted as
// before.
//
// Until 31 December 2026 BA's inventory had the whole cabin of LH0960
// under the number BA5200, and LH had it again: 1 cabin had 2 counts.
func TestANumberOfAPartnersFlightIsADoorToItsCount(t *testing.T) {
	tn, r := doorTenant()
	if got := ask(t, r, "5200", "XAA", 3); got != "KK" {
		t.Errorf("3 seats on BA5200, with no view of LH's count, answered %q; want KK", got)
	}
	var asked []string
	tn.SetPartnerRoom(func(op world.Flight, wire, class string) (int, bool) {
		asked = append(asked, op.Carrier+op.Number+"/"+wire+"/"+class)
		return 4, true
	})
	if got := ask(t, r, "5200", "XAA", 4); got != "KK" {
		t.Errorf("4 seats on BA5200 with room for 4 at LH answered %q; want KK", got)
	}
	if got := ask(t, r, "5200", "XAA", 5); got != "UC" {
		t.Errorf("5 seats on BA5200 with room for 4 at LH answered %q; want UC", got)
	}
	if len(asked) != 2 || asked[0] != "LH0960/26NOV/Y" {
		t.Errorf("BA asked for the room of %v; want LH0960 of 26NOV in Y, 2 times", asked)
	}
	if n := soldOn(tn, "BA5200"); n != 0 || len(tn.Inventory.Snapshot()) != 0 {
		t.Errorf("BA's own count has %d seats on BA5200, in %d cabins; want none: the count is LH's", n, len(tn.Inventory.Snapshot()))
	}
	if got := ask(t, r, "0600", "XBB", 10); got != "KK" || soldOn(tn, "BA0600") != 10 {
		t.Errorf("10 seats on BA0600 answered %q, and the count has %d; want KK and 10", got, soldOn(tn, "BA0600"))
	}
}

// readsStore is a book whose count of seats is read some times: each
// read gives the next of its answers, and the last again after that.
type readsStore struct {
	store.Store
	reads [][]store.SoldSeats
	n     int
}

func (s *readsStore) SoldSeats(ctx context.Context, carrier, wireDate string) ([]store.SoldSeats, error) {
	r := s.reads[min(s.n, len(s.reads)-1)]
	s.n++
	return r, nil
}

// The count of a carrier is made again with its doors held, from a book
// that stands.
//
// The book has 8 seats on BA0600 and 5 on BA5200, which LH flies. A
// request that was decided a moment before is on its way to the book: the
// first read has 8 seats, and the second and the third have 9. The count
// is made from the third read: 9 seats on BA0600, and none on BA5200,
// whose seats are counted at LH. While a request is being decided the
// count waits, and while the count is made a request waits. While the
// book is written no request is decided, and the count is made from 1
// read.
func TestTheCountIsMadeAgainWithTheDoorsHeld(t *testing.T) {
	gap := recountGap
	recountGap = time.Millisecond
	defer func() { recountGap = gap }()
	row := func(number, board string, seats int) store.SoldSeats {
		return store.SoldSeats{Carrier: "BA", FlightNum: number, WireDate: "26NOV", Board: board, Class: "Y", Status: "HK", Seats: seats}
	}
	first := []store.SoldSeats{row("0600", "XBB", 8), row("5200", "XAA", 5)}
	later := []store.SoldSeats{row("0600", "XBB", 9), row("5200", "XAA", 5)}
	tn, r := doorTenant()
	book := &readsStore{reads: [][]store.SoldSeats{first, later, later}}
	tn.Store = book
	seats, err := tn.RebuildInventory(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if seats != 9 || soldOn(tn, "BA0600") != 9 || soldOn(tn, "BA5200") != 0 || book.n != 3 {
		t.Errorf("the count has %d seats, %d on BA0600 and %d on BA5200, after %d reads; want 9, 9 and 0 after 3 reads", seats, soldOn(tn, "BA0600"), soldOn(tn, "BA5200"), book.n)
	}
	// A request holds the doors: the count waits for it.
	tn.doors.RLock()
	done := make(chan struct{})
	go func() {
		tn.RebuildInventory(context.Background()) //nolint:errcheck
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("the count was made while a request was being decided")
	case <-time.After(200 * time.Millisecond):
	}
	tn.doors.RUnlock()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the count was not made when the request was decided")
	}
	// A count holds the doors: a request waits for it, and is then
	// decided against the count. 9 of 10 are sold: 1 seat is confirmed.
	tn.doors.Lock()
	answered := make(chan string, 1)
	go func() {
		p := &pnr.PNR{Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "BA", FlightNum: "0600", WireDate: "26NOV", Board: "XBB", Off: "XCC", Class: "Y", Status: "HN", Seats: 1}}}
		out, _ := r.Decide(context.Background(), p, nil)
		answered <- out[p.Segments[0].Key()]
	}()
	select {
	case got := <-answered:
		t.Fatalf("a request was answered %q while the count was made", got)
	case <-time.After(200 * time.Millisecond):
	}
	tn.doors.Unlock()
	select {
	case got := <-answered:
		if got != "KK" {
			t.Errorf("seat 10 of 10, asked while the count was made, was answered %q; want KK", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the request was not decided when the count was made")
	}
	// The book is written: 1 read.
	book.reads, book.n = [][]store.SoldSeats{first, later}, 0
	tn.BeginLoad()
	if _, err := tn.RebuildInventory(context.Background()); err != nil || book.n != 1 || soldOn(tn, "BA0600") != 8 {
		t.Errorf("while the book is written the count took %d reads and has %d seats on BA0600 (%v); want 1 read and 8", book.n, soldOn(tn, "BA0600"), err)
	}
	tn.EndLoad()
	if got := ask(t, r, "0600", "XBB", 2); got != "KK" {
		t.Errorf("2 seats with 8 of 10 sold answered %q; want KK", got)
	}
}

// A carrier shows the seats of a leg that a partner flies as the
// partner's count has them.
//
// UA has UA1 from ORD, and sells NK0200 from DEN as UA5200. UA's own
// inventory has no seat sold on UA5200 and would show the whole cabin. NK
// has 4 seats left in Y and in each class of the ladder under it, none in
// M, and NK's count of F and of J is not in view. The broadcast of the 4
// classes on 26 November shows UA5200 with 4 seats in Y, open, and with 0
// in M, closed. F and J stay as UA's inventory has them. The other
// classes of the ladder are told with 4 seats each. No class of UA1 is
// asked of NK.
//
// Until 31 December 2026 the seller's own count was what it showed for a
// partner's flight.
func TestASellerShowsTheRoomOfThePartnersCount(t *testing.T) {
	own := world.Flight{Carrier: "UA", Number: "0001", From: "ORD", To: "DEN", DepMin: 600, Equipment: "320", Seats: 180}
	sold := world.Flight{Carrier: "NK", Number: "0200", From: "DEN", To: "BOS", DepMin: 800, Equipment: "320", Seats: 180, Marketing: "UA", MarketingNumber: "5200"}
	sells := []world.Flight{own, sold}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, flights: []world.Flight{own}, marketed: marketedBy([]world.Flight{sold}), touched: map[string]bool{}, touchedAll: true,
		Inventory: inventory.New("UA", capacityFor("UA", sells, 0))}
	asked := map[string]bool{}
	tn.SetPartnerRoom(func(op world.Flight, wire, class string) (int, bool) {
		asked[op.Carrier+op.Number] = true
		switch {
		case wire != "26NOV" || class == "F" || class == "J":
			return 0, false
		case class == "M":
			return 0, true
		}
		return 4, true
	})
	got := map[string]avail.Entry{}
	for _, e := range tn.availabilityOf(tn.flightDates(wireDay), wireDay, time.Now()) {
		if e.Key.Date == "2026-11-26" {
			got[e.Key.FlightNum+e.Key.Class] = e
		}
	}
	if y, m := got["5200Y"], got["5200M"]; y.Status != avail.Open || y.Seats != 4 || !y.SeatsKnown || m.Status != avail.Closed || m.Seats != 0 || !m.SeatsKnown {
		t.Errorf("UA5200 is shown with Y %s %d and M %s %d; want Y open with 4 seats and M closed with 0", y.Status, y.Seats, m.Status, m.Seats)
	}
	if j, y1 := got["5200J"], got["0001Y"]; j.Status != avail.Open || j.Seats <= 4 || y1.Status != avail.Open || y1.Seats <= 4 {
		t.Errorf("J of UA5200 is shown %s with %d seats and Y of UA1 %s with %d; want each as UA's inventory has it, open with the cabin", j.Status, j.Seats, y1.Status, y1.Seats)
	}
	ladder := 0
	for _, e := range tn.ladderOfTheDay(wireDay) {
		if e.Key.FlightNum != "5200" {
			continue
		}
		ladder++
		if e.Status != avail.Open || e.Seats != 4 {
			t.Errorf("class %s of UA5200 is told %s with %d seats; want open with 4", e.Key.Class, e.Status, e.Seats)
		}
	}
	if ladder == 0 {
		t.Error("no class of the ladder of UA5200 was told")
	}
	if !asked["NK0200"] || len(asked) != 1 {
		t.Errorf("the flights that were asked of the partner: %v; want NK0200 alone", asked)
	}
}
