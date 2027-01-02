package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/store"
	"github.com/adamf/jetway/pkg/transport"
)

// A carrier on a node of its holder speaks for that carrier at the
// switch, and for no other. The holder of a seat claims its carrier and
// dials the switch with the pack's token. Down that link it sends the
// words of another carrier: a cancellation of the other's flight, an
// availability of it, and a reply for its segment, each alone and each
// after a word of its own carrier. The switch refuses each message whole
// and passes none of them on. An availability of the holder's own
// carrier goes through.
//
// The links of a world and what each speaks for are in
// internal/host/links.go. A switch of jetway v0.1.144 passed each of
// these messages on, and the distribution systems applied them.
func TestACarriersOwnNodeSpeaksForItsOwnCarrierAtTheSwitch(t *testing.T) {
	s := bootWorld(t, Options{LinkSecret: "k"})
	ctx := context.Background()
	var ours, theirs string
	for _, c := range s.Manifest.Carriers {
		switch {
		case c.Transport == "matip":
		case ours == "":
			ours = c.Designator
		case theirs == "":
			theirs = c.Designator
		}
	}
	if ours == "" || theirs == "" {
		t.Fatal("the world has no 2 carriers on the plain link")
	}
	if !liveOnSwitch(s, ours, true, 30*time.Second) {
		t.Fatalf("%s is not on the switch at the start", ours)
	}
	pack, err := s.Claim(ours)
	if err != nil {
		t.Fatal(err)
	}
	if !liveOnSwitch(s, ours, false, 10*time.Second) {
		t.Fatal("the world's system is still on the switch after the claim")
	}
	conn, err := net.DialTimeout("tcp", pack.Switch, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	framer := transport.DefaultFramer()
	hello, _ := json.Marshal(transport.Hello{Peer: ours, Role: "carrier", Format: "typeb", Token: pack.Token})
	if err := framer.WriteFrame(conn, hello); err != nil {
		t.Fatal(err)
	}
	if !liveOnSwitch(s, ours, true, 10*time.Second) {
		t.Fatal("the holder's node did not come up on the switch")
	}
	gds := s.GDSes[0]
	of, tf := s.timetable(ours)[0], s.timetable(theirs)[0]
	day := strings.ToUpper(s.dateOf(ours).Format("02Jan"))
	seg := func(carrier, number, from, to string) string {
		return fmt.Sprintf("%s%sY%s%s%sKK1", carrier, number, day, from, to)
	}
	avs := func(carrier, number, from, to string) string {
		return fmt.Sprintf("%s%s/%s/%s%s\nY/O9", carrier, number, day, from, to)
	}
	theirAVS, ourAVS := avs(tf.Carrier, tf.Number, tf.From, tf.To), avs(of.Carrier, of.Number, of.From, of.To)
	n := 0
	send := func(text string) {
		n++
		raw := fmt.Sprintf("QU %s\n.%s 31%04d\n%s\n", gds.Address, s.carriers[ours].TTYAddress, n, text)
		if err := framer.WriteFrame(conn, []byte(raw)); err != nil {
			t.Fatal(err)
		}
	}
	words := map[string]string{
		"a cancellation of the other carrier's flight":        fmt.Sprintf("ASM\nUTC\nCNL\n%s%s/%s\n%s %s", tf.Carrier, tf.Number, day, tf.From, tf.To),
		"an availability of the other carrier's flight":       "AVS\n" + theirAVS,
		"a reply for the other carrier's segment":             seg(tf.Carrier, tf.Number, tf.From, tf.To) + "\n1ROE/RICHARD\nRL " + gds.Designator + "/ABC123",
		"an availability of its own flight, then the other's": "AVS\n" + ourAVS + "\n" + theirAVS,
		"a reply for its own segment, then the other's":       seg(of.Carrier, of.Number, of.From, of.To) + "\n" + seg(tf.Carrier, tf.Number, tf.From, tf.To) + "\n1ROE/RICHARD\nRL " + gds.Designator + "/ABC124",
	}
	for _, text := range words {
		send(text)
	}
	// The switch's log has each of the 5 from the holder's link, refused
	// with the link and the carrier, within 20 s.
	refused := func() int {
		msgs, err := s.Switch.Store.ListMessages(ctx, store.MessageFilter{Peer: ours, Limit: 200})
		if err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, m := range msgs {
			if m.Direction == store.Inbound && strings.Contains(m.Error, "the link "+ours+" does not speak for the carrier "+theirs) {
				count++
			}
		}
		return count
	}
	deadline := time.Now().Add(20 * time.Second)
	for refused() < len(words) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if got := refused(); got != len(words) {
		t.Fatalf("the switch refused %d of the %d messages that speak for %s on the link of %s", got, len(words), theirs, ours)
	}
	// An availability of the holder's own carrier goes on to the system.
	mark := fmt.Sprintf("%s%s/%s/%s%s\nY/C", of.Carrier, of.Number, day, of.From, of.To)
	send("AVS\n" + mark)
	reached := func(needle string) bool {
		msgs, err := gds.Store.ListMessages(ctx, store.MessageFilter{Limit: 2000})
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range msgs {
			if m.Direction == store.Inbound && strings.Contains(string(m.Raw), needle) {
				return true
			}
		}
		return false
	}
	deadline = time.Now().Add(20 * time.Second)
	for !reached(mark) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Millisecond)
	}
	if !reached(mark) {
		t.Errorf("the availability of %s's own flight did not reach %s", ours, gds.Designator)
	}
	// None of the 5 reached the system: the own word came after them on
	// the same link, and it is there.
	for what, needle := range map[string]string{
		"the cancellation": fmt.Sprintf("CNL\n%s%s/%s", tf.Carrier, tf.Number, day),
		"the availability": theirAVS,
		"the reply":        seg(tf.Carrier, tf.Number, tf.From, tf.To),
	} {
		if reached(needle) {
			t.Errorf("%s of %s that %s sent reached %s", what, theirs, ours, gds.Designator)
		}
	}
}
