package fill

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/tariff"
)

// The shares by channel, each boundary worked by hand. Of 100 bookings on
// the carrier's own site, the numbers 0 to 69 have an address and a
// number, 70 to 91 an address, 92 to 96 a number, and 97 to 99 have no
// contact: nobody refuses. Of 100 from a travel agent, 0 to 24 have both,
// 25 to 44 an address, 45 to 64 a number, 65 to 74 refused, and 75 to 99
// have none. A channel that the table does not have is a travel agent's.
func TestTheSharesOfContactsByChannel(t *testing.T) {
	for _, c := range []struct {
		channel string
		u       int
		want    string
	}{
		{"direct", 0, ContactBoth}, {"direct", 69, ContactBoth}, {"direct", 70, ContactEmail}, {"direct", 91, ContactEmail},
		{"direct", 92, ContactMobile}, {"direct", 96, ContactMobile}, {"direct", 97, ContactNone}, {"direct", 99, ContactNone},
		{"agency", 24, ContactBoth}, {"agency", 25, ContactEmail}, {"agency", 44, ContactEmail}, {"agency", 45, ContactMobile},
		{"agency", 64, ContactMobile}, {"agency", 65, ContactRefused}, {"agency", 74, ContactRefused}, {"agency", 75, ContactNone},
		{"gds", 24, ContactBoth}, {"gds", 74, ContactRefused}, {"gds", 75, ContactNone},
		{"ota", 34, ContactBoth}, {"ota", 35, ContactEmail}, {"ota", 75, ContactRefused}, {"ota", 80, ContactNone},
		{"tmc", 54, ContactBoth}, {"tmc", 90, ContactRefused}, {"tmc", 92, ContactNone},
		{"ndc", 39, ContactBoth}, {"ndc", 84, ContactRefused}, {"ndc", 85, ContactNone},
	} {
		if got := contactKind(c.channel, c.u); got != c.want {
			t.Errorf("the booking %d of 100 of the channel %s has %q, want %q", c.u, c.channel, got, c.want)
		}
	}
	for channel, s := range ContactShares {
		if sum := s.both + s.email + s.mobile + s.refused; sum > 100 {
			t.Errorf("the shares of %s add up to %d", channel, sum)
		}
	}
}

// The bookings of a filled day have their contacts: of the kind that the
// channel and the booking's own number give, as requests that jetway reads
// back, with the address in a domain that is reserved for examples and
// the number in a range that is reserved for fiction. The same booking has
// the same contact each time.
func TestTheBookingsOfAFilledDayHaveContacts(t *testing.T) {
	ctx := context.Background()
	m := smallDay()
	day := time.Date(2025, 11, 26, 0, 0, 0, 0, time.UTC)
	var all []*pnr.PNR
	sink := func(ctx context.Context, carrier string, recs []*pnr.PNR) error {
		all = append(all, recs...)
		return nil
	}
	if _, err := Day(ctx, m, Options{LoadFactor: 0.85, Seed: 7, Day: day, Tariff: tariff.FromManifest(m)}, sink); err != nil {
		t.Fatal(err)
	}
	if len(all) < 200 {
		t.Fatalf("the day has %d bookings", len(all))
	}
	kinds := map[string]int{}
	for _, rec := range all {
		h := contactHash(rec.RecordLocator)
		want := contactKind(rec.Origin.Channel, int(h%100))
		got := ContactOf(rec)
		kinds[got]++
		if got != want {
			t.Fatalf("%s, sold by %s, has the contact %q, want %q: %+v", rec.RecordLocator, rec.Origin.Channel, got, want, rec.SSRs)
		}
		c := rec.ContactFor(len(rec.Passengers))
		if c.Reachable() && !c.Shared {
			t.Errorf("%s: the contact names a passenger, want the booking's: %+v", rec.RecordLocator, c)
		}
		if c.Email != "" {
			lead := rec.Passengers[0]
			domain := c.Email[strings.Index(c.Email, "@")+1:]
			if domain != "example.com" && domain != "example.net" && domain != "example.org" {
				t.Errorf("%s has the address %q, which is in no domain for examples", rec.RecordLocator, c.Email)
			}
			if !strings.HasPrefix(c.Email, strings.ToLower(lead.Given)+"."+strings.ToLower(lead.Surname)) {
				t.Errorf("%s has the address %q for %s", rec.RecordLocator, c.Email, lead.Display())
			}
		}
		if n := c.Mobile; n != "" {
			north := len(n) == 11 && n[0] == '1' && n[4:9] == "55501"
			kingdom := len(n) == 12 && strings.HasPrefix(n, "447700900")
			if !north && !kingdom {
				t.Errorf("%s has the number %q, which is in no range for fiction", rec.RecordLocator, n)
			}
			if north {
				kinds["a number of North America"]++
			} else {
				kinds["a number of the United Kingdom"]++
			}
		}
		if strings.HasSuffix(c.Email, ".com") || strings.HasSuffix(c.Email, ".net") || strings.HasSuffix(c.Email, ".org") {
			kinds[c.Email[len(c.Email)-4:]]++
		}
		for _, s := range rec.SSRs {
			if pnr.IsContactSSR(s.Code) && (s.Carrier != pnr.AnyCarrier || s.PaxRef != 0 || s.Status != "HK" || s.Sensitive != (s.Code != pnr.SSRContactRefused)) {
				t.Errorf("%s has the request %+v", rec.RecordLocator, s)
			}
		}
		if again := contactsOf(rec); len(again) != len(rec.SSRs)-nonContact(rec) {
			t.Errorf("%s has other contacts a second time: %+v", rec.RecordLocator, again)
		}
	}
	for _, k := range []string{ContactBoth, ContactEmail, ContactMobile, ContactRefused, ContactNone,
		"a number of North America", "a number of the United Kingdom", ".com", ".net", ".org"} {
		if kinds[k] == 0 {
			t.Errorf("no booking of %d has the contact %q: %v", len(all), k, kinds)
		}
	}
	t.Logf("%d bookings: %v", len(all), kinds)
}

func nonContact(rec *pnr.PNR) int {
	n := 0
	for _, s := range rec.SSRs {
		if !pnr.IsContactSSR(s.Code) {
			n++
		}
	}
	return n
}

// The address is made from the letters of the first passenger's name. A
// booking with no passenger has no contact.
func TestTheAddressIsTheFirstPassengers(t *testing.T) {
	rec := &pnr.PNR{RecordLocator: "AAAAAA", Origin: pnr.Origin{Channel: "direct"},
		Passengers: []pnr.Passenger{{Ref: 1, Surname: "O'NEIL-SMITH", Given: "MARY ANN"}, {Ref: 2, Surname: "OTHER", Given: "X"}}}
	// Find a locator of the 70 in 100 that have both.
	for i := 0; contactKind("direct", int(contactHash(rec.RecordLocator)%100)) != ContactBoth; i++ {
		rec.RecordLocator = "AAAAA" + string(rune('A'+i))
	}
	rec.SSRs = contactsOf(rec)
	c := rec.ContactFor(2)
	if !strings.HasPrefix(c.Email, "maryann.oneilsmith") || !strings.Contains(c.Email, "@example.") || c.Mobile == "" || !c.Shared {
		t.Errorf("the contact of the booking is %+v", c)
	}
	if got := contactsOf(&pnr.PNR{RecordLocator: "AAAAAA"}); got != nil {
		t.Errorf("a booking with no passenger has the contact %+v", got)
	}
}
