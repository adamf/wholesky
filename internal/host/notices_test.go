package host

import (
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The answers of 100 parties that are told of a new flight, by each
// party's own number, with each boundary worked by hand.
//
// Told of a flight today, with no word before it: below 0.08 the party
// asks for the money back, below 0.08 + 0.12 = 0.20 it asks for another
// flight, and from there it accepts. Told of a flight tomorrow: 0.25, and
// 0.25 + 0.12 = 0.37. A party that was told of the cancellation before it
// had a flight asks for the money back in 6 more of 100: 0.14 and 0.26
// today, 0.31 and 0.43 tomorrow.
func TestTheAnswersOfThePartiesThatAreTold(t *testing.T) {
	for _, c := range []struct {
		u                     float64
		tomorrow, cancelFirst bool
		want                  string
	}{
		{0.0795, false, false, AnswerRefund}, {0.0805, false, false, AnswerAnother},
		{0.1995, false, false, AnswerAnother}, {0.2005, false, false, AnswerAccepted}, {0.9995, false, false, AnswerAccepted},
		{0.2495, true, false, AnswerRefund}, {0.2505, true, false, AnswerAnother},
		{0.3695, true, false, AnswerAnother}, {0.3705, true, false, AnswerAccepted},
		{0.1395, false, true, AnswerRefund}, {0.1405, false, true, AnswerAnother},
		{0.2595, false, true, AnswerAnother}, {0.2605, false, true, AnswerAccepted},
		{0.3095, true, true, AnswerRefund}, {0.3105, true, true, AnswerAnother},
		{0.4295, true, true, AnswerAnother}, {0.4305, true, true, AnswerAccepted},
	} {
		if got := answerFor(c.u, c.tomorrow, c.cancelFirst); got != c.want {
			t.Errorf("the party %.4f, tomorrow %v, told of the cancellation first %v: %q, want %q", c.u, c.tomorrow, c.cancelFirst, got, c.want)
		}
	}
	// A party's number is its own: the same each time, and between 0 and 1.
	for _, loc := range []string{"PAX001", "PAX002", "ABCDEF"} {
		u := AnswerDraw(loc)
		if u != AnswerDraw(loc) || u <= 0 || u >= 1 {
			t.Errorf("the number of %s is %v", loc, u)
		}
		if got, want := answerOf(loc, false, false), answerFor(u, false, false); got != want {
			t.Errorf("%s answers %q, and its number %v gives %q", loc, got, u, want)
		}
	}
	if AnswerDraw("PAX001") == AnswerDraw("PAX002") && AnswerDraw("PAX002") == AnswerDraw("PAX003") {
		t.Error("3 bookings have 1 number")
	}
}

// When a party is at the counter, by its number: 46 minutes before the
// departure at the least, and 170 at the most.
func TestWhenAPartyIsAtTheCounter(t *testing.T) {
	for h, want := range map[int]int{0: 46, 99: 46, 100: 47, 12400: 170, 12499: 170, 12500: 46, 5000: 96} {
		if got := counterAt(h); got != want {
			t.Errorf("the party %d is at the counter %d minutes before, want %d", h, got, want)
		}
	}
}

// A party that is told before it leaves for the airport stays at home.
// The flight leaves at 10:00, and the party leaves home 45 minutes before
// it is at the counter. A party that is at the counter 96 minutes before
// the departure leaves home at 10:00 less 141 minutes: 07:39. Told at
// 07:39 it stays at home, and told at 07:40 it is on its way.
//
// A party that connects off another flight is on its way whenever it is
// told. A party that was not coming is at home whenever it is told.
func TestAPartyThatIsToldBeforeItLeavesStaysAtHome(t *testing.T) {
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "BA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	in := world.Flight{Carrier: "BA", Number: "0050", From: "XCC", To: "XAA", DepMin: 400, ArrMin: 500}
	tn := &Tenant{Carrier: world.Carrier{Designator: "BA"}}
	// The parties of this test, found by the counter's own draw: 1 that
	// comes from home, and 1 that does not come. Y is a class of which few
	// stay away.
	comer, absent := "", ""
	for i := 0; i < 5000 && (comer == "" || absent == ""); i++ {
		loc := "LOC" + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)) + string(rune('A'+(i/676)%26))
		h, _, comes, _ := tn.drawn(party{key: loc + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day)
		switch {
		case !comes && absent == "":
			absent = loc
		case comes && comer == "" && h%100 >= 14:
			comer = loc
		}
	}
	if comer == "" || absent == "" {
		t.Fatalf("no party that comes (%q) or none that stays away (%q): the share that stays away in Y is %v", comer, absent, tariff.NoShow("Y"))
	}
	h, _, _, _ := tn.drawn(party{key: comer + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day)
	leaves := 600 - counterAt(h) - 45
	if !tn.stayedHome(comer, "SMITH", "Y", f, day, leaves) {
		t.Errorf("a party that leaves home at minute %d and is told at that minute is on its way", leaves)
	}
	if tn.stayedHome(comer, "SMITH", "Y", f, day, leaves+1) {
		t.Errorf("a party that leaves home at minute %d and is told a minute later stays at home", leaves)
	}
	if !tn.stayedHome(comer, "SMITH", "Y", f, day, 0) {
		t.Error("a party that is told at midnight is on its way")
	}
	if !tn.stayedHome(absent, "SMITH", "Y", f, day, 599) {
		t.Error("a party that was not coming is on its way to the airport")
	}
	// With an arrival to connect off, 14 parties in 100 connect: 1 of them
	// is on its way, whenever it is told.
	tn.flights = []world.Flight{f, in}
	connecting := ""
	for i := 0; i < 5000 && connecting == ""; i++ {
		loc := "CON" + string(rune('A'+i%26)) + string(rune('A'+(i/26)%26)) + string(rune('A'+(i/676)%26))
		if _, _, comes, connects := tn.drawn(party{key: loc + "/SMITH", lead: &dcs.Passenger{Class: "Y"}}, f, day); comes && connects {
			connecting = loc
		}
	}
	if connecting == "" {
		t.Fatal("no party connects off the arrival")
	}
	if tn.stayedHome(connecting, "SMITH", "Y", f, day, 0) {
		t.Error("a party that connects off another flight stays at home")
	}
}
