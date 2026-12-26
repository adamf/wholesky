package fill

// The contact of each booking of a filled day.
//
// An airline that cancels a flight tells its passengers at the contact
// that the record carries: an SSR CTCE for an e-mail address, an SSR CTCM
// for a mobile phone number, and an SSR CTCR for a passenger who refused
// to give one (jetway's pkg/pnr). Agents pass it to the airline under
// IATA Resolution 830d. How many bookings have a contact is in no source
// that was read, so the shares below are the world's numbers.
//
// The shares are by the channel of sale. The carrier's own site does not
// sell without an e-mail address. A travel management company books for an
// employer that wants its travellers reached. An online agency often keeps
// the customer to itself, and a travel agent with a distribution system's
// terminal was the last to adopt the fields.
//
// The contact is the booking's: it names no passenger, and each passenger
// of the booking is reached by it. The addresses are in the domains that
// RFC 2606 reserves for examples. The phone numbers are in the 2 ranges
// that are reserved for fiction: 555-0100 to 555-0199 in North America,
// and the mobile numbers 07700 900000 to 900999 in the United Kingdom.
// Nobody has them.

import (
	"fmt"
	"strings"

	"github.com/adamf/jetway/pkg/pnr"
)

// The kinds of contact that a booking has.
const (
	ContactBoth    = "both"
	ContactEmail   = "e-mail"
	ContactMobile  = "mobile"
	ContactRefused = "refused"
	ContactNone    = "none"
)

// contactShare is the bookings of a channel in 100 that have an e-mail
// address and a mobile number, an address alone, a number alone, and a
// refusal. The rest have no contact.
type contactShare struct{ both, email, mobile, refused int }

// ContactShares is the world's numbers, by the channel of sale as the
// record's origin has it. A channel that is not here is a travel agent's.
var ContactShares = map[string]contactShare{
	"direct": {70, 22, 5, 0},   // 3 with none
	"ndc":    {40, 25, 15, 5},  // 15
	"ota":    {35, 30, 10, 5},  // 20
	"tmc":    {55, 25, 10, 2},  // 8
	"agency": {25, 20, 20, 10}, // 25
}

// contactKind is the kind of contact of a booking of a channel whose own
// number, from 0 to 99, is u.
func contactKind(channel string, u int) string {
	s, ok := ContactShares[channel]
	if !ok {
		s = ContactShares["agency"]
	}
	switch {
	case u < s.both:
		return ContactBoth
	case u < s.both+s.email:
		return ContactEmail
	case u < s.both+s.email+s.mobile:
		return ContactMobile
	case u < s.both+s.email+s.mobile+s.refused:
		return ContactRefused
	}
	return ContactNone
}

// contactHash is a booking's own number for its contact. It is made from
// the locator and not drawn, so that the fill draws what it drew before
// the bookings had contacts.
func contactHash(locator string) uint64 {
	h := uint64(14695981039346656037)
	for i := 0; i < len(locator); i++ {
		h ^= uint64(locator[i])
		h *= 1099511628211
	}
	// The low bits of this hash of a short text are poor.
	h ^= h >> 33
	h *= 0xff51afd7ed558ccd
	h ^= h >> 33
	return h
}

// letters is the letters of a name in lower case.
func letters(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// contactsOf is the contact requests of a booking: the kind that its
// channel and its own number give, with the address and the number of the
// first passenger.
func contactsOf(rec *pnr.PNR) []pnr.SSR {
	if len(rec.Passengers) == 0 {
		return nil
	}
	lead := rec.Passengers[0]
	email, mobile, refused := ContactFor(rec.Origin.Channel, lead.Given, lead.Surname, contactHash(rec.RecordLocator))
	var out []pnr.SSR
	add := func(code, value string) {
		// A value that the element cannot carry leaves the booking with no
		// such contact. The values above are letters and digits.
		if s, err := pnr.ContactSSR(code, pnr.AnyCarrier, 0, value, ""); err == nil {
			out = append(out, s)
		}
	}
	if email != "" {
		add(pnr.SSRContactEmail, email)
	}
	if mobile != "" {
		add(pnr.SSRContactMobile, mobile)
	}
	if refused {
		add(pnr.SSRContactRefused, "")
	}
	return out
}

// ContactFor is the contact of a booking that a channel sells, by the
// booking's own number h: the address, the number, and whether the
// passenger refused to give one. Each is empty when the booking has none.
// given and surname are the first passenger's. The day's own sales have
// their contacts from it too (internal/sim).
func ContactFor(channel, given, surname string, h uint64) (email, mobile string, refused bool) {
	email = fmt.Sprintf("%s.%s%d@example.%s", letters(given), letters(surname), (h/100)%1000, []string{"com", "net", "org"}[(h/100000)%3])
	mobile = fmt.Sprintf("1%03d55501%02d", 201+(h/300000)%700, (h/210000000)%100)
	if (h/21000000000)%2 == 1 {
		mobile = fmt.Sprintf("447700900%03d", (h/42000000000)%1000)
	}
	switch contactKind(channel, int(h%100)) {
	case ContactBoth:
		return email, mobile, false
	case ContactEmail:
		return email, "", false
	case ContactMobile:
		return "", mobile, false
	case ContactRefused:
		return "", "", true
	}
	return "", "", false
}

// ContactNumber is a booking's own number for its contact, made from a
// text that names the booking.
func ContactNumber(text string) uint64 { return contactHash(text) }

// ContactOf is the kind of contact that a record carries, as contactKind
// names them.
func ContactOf(rec *pnr.PNR) string {
	c := rec.ContactFor(0)
	switch {
	case c.Email != "" && c.Mobile != "":
		return ContactBoth
	case c.Email != "":
		return ContactEmail
	case c.Mobile != "":
		return ContactMobile
	case c.Refused:
		return ContactRefused
	}
	return ContactNone
}
