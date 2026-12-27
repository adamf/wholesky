package host

import (
	"context"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/baggage"
	"github.com/adamf/jetway/pkg/dcs"
)

// A desk waits for what it was sent. At 360 times real time the hold's
// report and the door's close fell in one turn of the day's loop: the
// door closed before the report was home, and 45,390 bags of 4,063
// flights were counted as left behind, with no link full. The counts
// here are of 1 departure's 3 bags.
func TestADeskWaitsForWhatItWasSent(t *testing.T) {
	before := wireWait
	wireWait = 600 * time.Millisecond
	defer func() { wireWait = before }()
	ctx := context.Background()
	tn := &Tenant{}
	key := dcs.Key{Flight: "WN2443", Date: "26NOV", Board: "DEN"}
	k := wireKey(key.Flight, key.Date, key.Board)
	bsm := func(change string, tags int) *baggage.Message {
		return &baggage.Message{Kind: baggage.KindBSM, Change: change, Version: "1LDEN",
			Outbound: &baggage.FlightLeg{Flight: "WN2443", Date: "26NOV", City: "DAL"}, Tags: []baggage.Tag{{Number: "0526000001", Count: tags}}}
	}
	if got, ok := wireOf(bsm("", 1)); !ok || got != k {
		t.Fatalf("a bag message for WN2443 of 26NOV at DEN is of departure %q", got)
	}
	// The same number's other leg, from DAL, is another departure.
	other := bsm("", 1)
	other.Version = "1LDAL"
	if got, _ := wireOf(other); got == k {
		t.Fatal("the leg from DAL has the counts of the leg from DEN")
	}

	// A message that arrives for a departure that no desk has sent for
	// opens no counts.
	tn.bagMessageHome(bsm("", 2))
	if len(tn.wires) != 0 {
		t.Fatalf("a message with nobody waiting opened counts: %+v", tn.wires)
	}
	if lag := tn.WireLag(time.Now()); lag != 0 {
		t.Errorf("with nothing sent the carrier's messages are %s late", lag)
	}

	// Check-in tells the sortation system of 3 bags. 2 are home.
	sent := time.Now()
	tn.onWire(k, true, func(w *wire) { w.announced += 3 })
	tn.bagMessageHome(bsm("", 2))
	// The third is 400 ms late at 400 ms after it was sent, and it is
	// taken for lost after 10 seconds.
	if lag := tn.WireLag(sent.Add(400 * time.Millisecond)); lag < 399*time.Millisecond || lag > 401*time.Millisecond {
		t.Errorf("400 ms after 1 of 3 messages was not home the lag is %s", lag)
	}
	if lag := tn.WireLag(sent.Add(11 * time.Second)); lag != 0 {
		t.Errorf("a message that is 11 seconds on its way is counted as %s late, and it is lost", lag)
	}
	start := time.Now()
	if tn.awaitWire(ctx, key, holdMayReport) || time.Since(start) < wireWait {
		t.Errorf("the hold was reported with 2 of 3 bag messages home, after %s", time.Since(start))
	}
	// The third arrives while the sortation system waits.
	go func() {
		time.Sleep(20 * time.Millisecond)
		tn.bagMessageHome(bsm("", 1))
	}()
	start = time.Now()
	if !tn.awaitWire(ctx, key, holdMayReport) || time.Since(start) > 400*time.Millisecond {
		t.Errorf("with the third message home after 20 ms the hold was not reported, or late: %s", time.Since(start))
	}
	if lag := tn.WireLag(time.Now().Add(time.Second)); lag != 0 {
		t.Errorf("with each message home the lag is %s", lag)
	}
	// A bag that check-in pulls is 1 fewer on both sides.
	tn.onWire(k, true, func(w *wire) { w.announced-- })
	if tn.awaitWire(ctx, key, func(w wire) bool { return w.heard < w.announced }) {
		t.Error("a pulled bag left the sortation system with fewer than check-in")
	}
	tn.bagMessageHome(bsm("DEL", 1))
	if w := *tn.wires[k]; w.announced != 2 || w.heard != 2 {
		t.Errorf("after 3 bags and 1 pulled: announced %d, heard %d, want 2 and 2", w.announced, w.heard)
	}

	// The door. With bags announced it waits for the report to be made
	// and to come home.
	for _, c := range []struct {
		what string
		w    wire
		want bool
	}{
		{"no bag announced", wire{}, true},
		{"2 bags and no report yet", wire{announced: 2, heard: 2}, false},
		{"the report sent and not home", wire{announced: 2, heard: 2, made: true, reported: 2}, false},
		{"half the report home", wire{announced: 2, heard: 2, made: true, reported: 2, applied: 1}, false},
		{"the report home", wire{announced: 2, heard: 2, made: true, reported: 2, applied: 2}, true},
		{"a report of no bags", wire{announced: 2, heard: 0, made: true}, true},
	} {
		if got := doorMayClose(c.w); got != c.want {
			t.Errorf("%s: the door may close is %v, want %v", c.what, got, c.want)
		}
	}
	bpm := &baggage.Message{Kind: baggage.KindBPM, Version: "1LDEN",
		Outbound: &baggage.FlightLeg{Flight: "WN2443", Date: "26NOV", City: "DAL"}, Tags: []baggage.Tag{{Number: "0526000001", Count: 1}, {Number: "0526000002", Count: 1}}}
	tn.onWire(k, true, func(w *wire) { w.reported, w.made = 2, true })
	go func() {
		time.Sleep(20 * time.Millisecond)
		tn.bagMessageHome(bpm)
	}()
	start = time.Now()
	if !tn.awaitWire(ctx, key, doorMayClose) || time.Since(start) > 400*time.Millisecond {
		t.Errorf("with the report home after 20 ms the door did not close, or late: %s", time.Since(start))
	}
	// A report that is lost costs the flight the wait and no more.
	tn.onWire(k, true, func(w *wire) { w.reported = 5 })
	start = time.Now()
	if tn.awaitWire(ctx, key, doorMayClose) || time.Since(start) > 2*wireWait {
		t.Errorf("a lost report held the door for %s, want %s", time.Since(start), wireWait)
	}
}

// The report of the hold is complete when the sortation system has made
// it and departure control has each tag of it. A report with no bag in it
// is complete when it is made. A departure of which the desks have sent
// each other nothing has no report.
func TestTheReportOfTheHoldIsCompleteWhenItIsHome(t *testing.T) {
	key := func(flight string) dcs.Key { return dcs.Key{Flight: flight, Date: "27DEC", Board: "XAA"} }
	tn := &Tenant{wires: map[string]*wire{
		wireKey("BA0001", "27DEC", "XAA"): {announced: 5, heard: 5},
		wireKey("BA0002", "27DEC", "XAA"): {announced: 5, heard: 5, reported: 5, applied: 4, made: true},
		wireKey("BA0003", "27DEC", "XAA"): {announced: 5, heard: 5, reported: 5, applied: 5, made: true},
		wireKey("BA0004", "27DEC", "XAA"): {announced: 5, heard: 5, made: true},
	}}
	for flight, want := range map[string]bool{
		"BA0001": false, // the hold has not reported
		"BA0002": false, // 1 tag of the report is not home
		"BA0003": true,
		"BA0004": true,  // the hold loaded no bag
		"BA0005": false, // no bag was announced
	} {
		if got := tn.holdReported(key(flight)); got != want {
			t.Errorf("the report of the hold of %s is complete: %v, want %v", flight, got, want)
		}
	}
}
