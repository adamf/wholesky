package host

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/typeb"

	"github.com/adamf/wholesky/internal/world"
)

var (
	listFlight = world.Flight{Carrier: "BA", Number: "0600", From: "XBB", To: "XCC"}
	listDay    = time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
)

// listTenant is a tenant with an airport that has no flight yet.
func listTenant() *Tenant {
	st := dcs.NewStation("BA")
	st.Fleet = dcs.DefaultFleet()
	st.Equipment = func(dcs.Key) (dcs.Equipment, bool) { return dcs.Equipment{Type: "320", Dest: "XCC"}, true }
	return &Tenant{DCS: st, couponMode: CouponsNever, pnlSent: map[string]map[string]nameItem{}}
}

// went says that the carrier sent n messages of the name list of BA0600
// of 26 November.
func went(tn *Tenant, n int) { tn.listWent(listKey("BA0600", "26NOV", "XBB"), n) }

// comes gives the airport 1 message of the name list of BA0600: the list
// (PNL), or an amendment that adds (ADD) or deletes (DEL) the bookings
// named. Each booking is 1 passenger with the surname SMITH.
func comes(t *testing.T, tn *Tenant, how string, locators ...string) {
	t.Helper()
	var names []pnl.Name
	for _, loc := range locators {
		names = append(names, pnl.Name{Party: 1, Surname: "SMITH", Givens: []string{"ANNMR"}, Elements: []string{".L/" + loc}})
	}
	m := &pnl.Message{Kind: pnl.KindADL, Flight: "BA0600", Date: "26NOV", Board: "XBB", Part: 1, Final: true}
	g := pnl.Group{Dest: "XCC", Class: "Y", Count: len(locators)}
	switch how {
	case "PNL":
		m.Kind, g.Names = pnl.KindPNL, names
	case "ADD":
		g.Sections = []pnl.Section{{Change: pnl.ChangeADD, Names: names}}
	case "DEL":
		g.Sections = []pnl.Section{{Change: pnl.ChangeDEL, Names: names}}
	}
	m.Groups = []pnl.Group{g}
	if err := tn.NameList(context.Background(), m, typeb.Address{}); err != nil {
		t.Fatal(err)
	}
}

// The airport has the name list of a flight when it has taken each
// message of the list that the carrier sent.
//
// The carrier sends the list of BA0600 in 2 messages. With no message and
// with 1 message at the airport the list is not there, and with the 2 it
// is. Then the carrier takes LATE01 off the flight and puts it on again:
// 2 amendments go. The record of the flight has FIRST1 and LATE01 as
// before, and the list is not at the airport until the 2 amendments have
// come. A new day begins the count again.
func TestTheAirportHasAListWhenEachMessageOfItHasCome(t *testing.T) {
	tn := listTenant()
	f, day := listFlight, listDay
	if !tn.ListArrived(f, day) {
		t.Error("the carrier has sent no list, and the airport does not have it; want that there is nothing to wait for")
	}
	went(tn, 2)
	if tn.ListArrived(f, day) {
		t.Error("the airport has the list, and no message of the 2 has come")
	}
	comes(t, tn, "PNL", "FIRST1")
	if tn.ListArrived(f, day) {
		t.Error("the airport has the list, and 1 message of the 2 has come")
	}
	comes(t, tn, "ADD", "LATE01")
	if !tn.ListArrived(f, day) {
		t.Error("the airport does not have the list, and the 2 messages have come")
	}
	went(tn, 2)
	fl, err := tn.DCS.Flight(ba0600)
	if err != nil || fl.Counts().Listed != 2 {
		t.Fatalf("the record of BA0600 does not have FIRST1 and LATE01 listed (%v)", err)
	}
	if tn.ListArrived(f, day) {
		t.Error("the airport has the list, and the 2 amendments of LATE01 are on their way: the record has LATE01 as before")
	}
	comes(t, tn, "DEL", "LATE01")
	if tn.ListArrived(f, day) {
		t.Error("the airport has the list, and the amendment that adds LATE01 again has not come")
	}
	comes(t, tn, "ADD", "LATE01")
	if !tn.ListArrived(f, day) {
		t.Error("the airport does not have the list, and the 2 amendments have come")
	}
	went(tn, 1)
	tn.ForgetNameLists()
	if !tn.ListArrived(f, day) {
		t.Error("the airport does not have the list of a new day, and no message of the new day went")
	}
}

// A step of a flight waits for the list of the flight. The limit of the
// wait counts the time in which the world's clock runs.
//
// The carrier sent 2 messages of the list of BA0600, and 1 has come.
//
//   - The clock runs, and the limit is 80 milliseconds: the wait ends after
//     80 milliseconds or more with no list. The next wait for the same
//     flight ends at once, with a limit of 1 hour: the steps of a flight
//     wait 1 time for a list that is lost.
//   - The clock stands, and the limit is 20 milliseconds: after 300
//     milliseconds the wait goes on. The second message comes, and the
//     wait ends with the list.
//   - The clock stands, and 1 more message went that does not come: the
//     wait ends after the 100 milliseconds that a desk waits while the
//     clock stands.
func TestAStepWaitsForItsListWhileTheClockStands(t *testing.T) {
	list, stood := ListWait, stoodWait
	defer func() { ListWait, stoodWait = list, stood }()
	ctx := context.Background()
	tn := listTenant()
	f, day := listFlight, listDay
	went(tn, 2)
	comes(t, tn, "PNL", "FIRST1")
	done := make(chan bool, 1)
	wait := func() { done <- tn.AwaitList(ctx, f, day) }

	ListWait = 80 * time.Millisecond
	start := time.Now()
	go wait()
	select {
	case got := <-done:
		if d := time.Since(start); got || d < 80*time.Millisecond {
			t.Errorf("the wait ended after %s, with the list: %v; want 80 milliseconds or more and no list", d, got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait for a list that does not come did not end while the clock ran")
	}
	ListWait = time.Hour
	go wait()
	select {
	case got := <-done:
		if got {
			t.Error("the second wait ended with the list, and 1 message of the 2 has come")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the second wait for the list of the same flight did not end at once")
	}

	tn.ForgetNameLists()
	went(tn, 1)
	tn.clockRuns = func() bool { return false }
	ListWait, stoodWait = 20*time.Millisecond, time.Hour
	go wait()
	select {
	case got := <-done:
		t.Fatalf("the wait ended (with the list: %v) while the clock stood and a message was on its way", got)
	case <-time.After(300 * time.Millisecond):
	}
	comes(t, tn, "ADD", "LATE01")
	select {
	case got := <-done:
		if !got {
			t.Error("the wait ended with no list after the message came")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait did not end when the message came")
	}

	went(tn, 1)
	stoodWait = 100 * time.Millisecond
	start = time.Now()
	go wait()
	select {
	case got := <-done:
		if d := time.Since(start); got || d < 100*time.Millisecond {
			t.Errorf("the wait ended after %s, with the list: %v; want 100 milliseconds or more and no list", d, got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait for a message that does not come did not end while the clock stood")
	}
}

// The carrier counts each message of a name list that it sends.
//
// BA0600 has the booking FIRST1. A message of the day before did not
// come, and the link refuses the list: nothing is on its way. The list
// goes: it is not at the airport until the airport has taken each message
// that the link has. LATE01 books, and the amendment goes: the list is
// not at the airport until that message has come. The link refuses the
// amendment for NEVER1: nothing is on its way.
func TestTheCarrierCountsEachMessageOfAListThatItSends(t *testing.T) {
	ctx := context.Background()
	tn, sent := couponTenant(t)
	tn.Carrier.TTYAddress, tn.watch = "XAARMBA", "XAAWWBA"
	tn.DCS, tn.pnlSent = listTenant().DCS, map[string]map[string]nameItem{}
	f := listFlight
	have := func() int {
		sent.mu.Lock()
		defer sent.mu.Unlock()
		n := 0
		for _, raws := range sent.by {
			n += len(raws)
		}
		return n
	}
	booked(t, tn, "FIRST1", 1, "ANN")
	// A message of the day before did not come, and the link refuses the
	// list of today: the count begins again with the list, and a message
	// that did not go is not on its way.
	went(tn, 1)
	link := tn.Gateway.Sender
	down := gateway.SenderFunc(func(context.Context, string, []byte) error { return errors.New("the link is down") })
	tn.Gateway.Sender = down
	if err := tn.SendPNL(ctx, f, couponDay); err == nil || !tn.ListArrived(f, couponDay) {
		t.Fatalf("the link refused the list (%v), and the airport has the list: %v; want an error, and nothing to wait for", err, tn.ListArrived(f, couponDay))
	}
	tn.Gateway.Sender = link
	if err := tn.SendPNL(ctx, f, couponDay); err != nil {
		t.Fatal(err)
	}
	parts := have()
	if parts == 0 || tn.ListArrived(f, couponDay) {
		t.Fatalf("the list went in %d messages, and the airport has it: %v; want 1 message or more, and a list that is not at the airport", parts, tn.ListArrived(f, couponDay))
	}
	for i := 0; i < parts; i++ {
		if tn.ListArrived(f, couponDay) {
			t.Errorf("the airport has the list, and %d of its %d messages have come", i, parts)
		}
		comes(t, tn, "PNL", "FIRST1")
	}
	if !tn.ListArrived(f, couponDay) {
		t.Error("the airport does not have the list, and each message of it has come")
	}
	booked(t, tn, "LATE01", 2, "BOB")
	if err := tn.SendADL(ctx, f, couponDay); err != nil {
		t.Fatal(err)
	}
	if have() != parts+1 || tn.ListArrived(f, couponDay) {
		t.Fatalf("the amendment went in %d messages, and the airport has the list: %v; want 1 message, and a list that is not at the airport", have()-parts, tn.ListArrived(f, couponDay))
	}
	comes(t, tn, "ADD", "LATE01")
	if !tn.ListArrived(f, couponDay) {
		t.Error("the airport does not have the list, and the amendment has come")
	}
	// The link refuses the amendment for NEVER1: it is not on its way.
	booked(t, tn, "NEVER1", 3, "CAT")
	tn.Gateway.Sender = down
	if err := tn.SendADL(ctx, f, couponDay); err == nil || !tn.ListArrived(f, couponDay) {
		t.Errorf("the link refused the amendment (%v), and the airport has the list: %v; want an error, and nothing to wait for", err, tn.ListArrived(f, couponDay))
	}
}

// A desk waits for its bag messages while the clock stands. The limit is
// 30 milliseconds. Check-in told the hold of 3 bags, and the hold has
// heard of none: after 300 milliseconds the report waits still. The 3
// messages come, and the report goes.
func TestADeskWaitsForItsBagsWhileTheClockStands(t *testing.T) {
	before := wireWait
	wireWait = 30 * time.Millisecond
	defer func() { wireWait = before }()
	tn := &Tenant{clockRuns: func() bool { return false }}
	key := dcs.Key{Flight: "WN2443", Date: "26NOV", Board: "DEN"}
	k := wireKey(key.Flight, key.Date, key.Board)
	tn.onWire(k, true, func(w *wire) { w.announced += 3 })
	done := make(chan bool, 1)
	go func() { done <- tn.awaitWire(context.Background(), key, holdMayReport) }()
	select {
	case got := <-done:
		t.Fatalf("the report went (with each bag: %v) while the clock stood and no bag message had come", got)
	case <-time.After(300 * time.Millisecond):
	}
	tn.onWire(k, false, func(w *wire) { w.heard += 3 })
	select {
	case got := <-done:
		if !got {
			t.Error("the report went without the 3 bags after their messages came")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the report did not go when the bag messages came")
	}
}
