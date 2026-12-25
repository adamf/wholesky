package host

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/adamf/jetway/pkg/pnl"
	"github.com/adamf/jetway/pkg/pnr"
	"github.com/adamf/jetway/pkg/store"

	"github.com/adamf/wholesky/internal/world"
)

// A group on the name list. The flight has 2 groups and a family.
//
// The group CHOIR 300 has the record GRPBBB: 2 passengers named ALTO and
// 1 named BASS, 3 seats. The group SKI TOUR 101 has the record GRPAAA:
// 1 passenger named ALPIN, 1 named BERG and 1 more named ALPIN, 3 seats,
// with a wheelchair request for BERG and a ticket for each passenger.
//
// The list has the passengers of each surname of a group as 1 item. The
// record GRPAAA is the first by its locator, so its items have the
// identification A3, and those of GRPBBB have B3. Each item has the
// record locator and the group's name with a slash for the space. The
// group's own request GRPS is on its first item. BERG's item has the
// wheelchair and BERG's ticket. The 2 ALPIN are 1 item of 2, and each
// ticket on it names its passenger. The family is 1 item with no
// identification.
func TestAGroupOnTheNameList(t *testing.T) {
	ctx := context.Background()
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	f := world.Flight{Carrier: "UA", Number: "0100", From: "XAA", To: "XBB", DepMin: 600, ArrMin: 700}
	tn := &Tenant{Carrier: world.Carrier{Designator: "UA"}, Store: store.NewMem()}
	rec := func(locator, group string, surnames ...string) *pnr.PNR {
		r := &pnr.PNR{RecordLocator: locator, Status: pnr.StatusTicketed, CreatedAt: day, UpdatedAt: day,
			Segments: []pnr.Segment{{Ref: 1, Type: pnr.SegmentAir, Carrier: "UA", FlightNum: "0100", Class: "Q", Depart: day, WireDate: "26NOV", Board: "XAA", Off: "XBB", Status: "HK", Seats: len(surnames)}}}
		if group != "" {
			r.Group = &pnr.Group{Name: group, Size: len(surnames)}
			r.SSRs = append(r.SSRs, pnr.SSR{Code: pnr.SSRGroup, Carrier: "UA", Status: "HK", Count: len(surnames), Text: group})
		}
		for i, s := range surnames {
			r.Passengers = append(r.Passengers, pnr.Passenger{Ref: i + 1, Surname: s, Given: string(rune('A' + i)), Title: "MR"})
			r.Tickets = append(r.Tickets, pnr.Ticket{Number: pnr.TicketNumber{AirlineCode: "016", Serial: "000000000" + string(rune('1'+i))}, PaxRef: i + 1,
				Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 1, Status: pnr.CouponOpen}}})
		}
		return r
	}
	ski := rec("GRPAAA", "SKI TOUR 101", "ALPIN", "BERG", "ALPIN")
	ski.SSRs = append(ski.SSRs, pnr.SSR{Code: "WCHR", Carrier: "UA", Status: "HK", Count: 1, PaxRef: 2})
	if err := tn.Store.LoadPNRs(ctx, []*pnr.PNR{rec("GRPBBB", "CHOIR 300", "ALTO", "ALTO", "BASS"), ski, rec("FAM001", "", "HOME", "HOME")}, "fill"); err != nil {
		t.Fatal(err)
	}
	items, _, err := tn.nameItems(ctx, f, day)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 5 {
		t.Fatalf("%d items, want 5: 2 of each group and 1 of the family", len(items))
	}
	for key, want := range map[string]struct {
		party  int
		group  string
		seats  int
		givens string
		has    []string
		hasNot []string
	}{
		"GRPAAA/ALPIN": {2, "A", 3, "AMR/CMR", []string{".L/GRPAAA", ".C/SKI/TOUR/101", ".R/GRPS HK3", ".R/TKNE HK1 016-0000000001C1 ALPIN/AMR", ".R/TKNE HK1 016-0000000003C1 ALPIN/CMR"}, []string{"WCHR", "0000000002"}},
		"GRPAAA/BERG":  {1, "A", 3, "BMR", []string{".L/GRPAAA", ".C/SKI/TOUR/101", ".R/WCHR HK1", ".R/TKNE HK1 016-0000000002C1"}, []string{"GRPS", "BERG/BMR", "0000000001"}},
		"GRPBBB/ALTO":  {2, "B", 3, "AMR/BMR", []string{".L/GRPBBB", ".C/CHOIR/300", ".R/GRPS HK3"}, nil},
		"GRPBBB/BASS":  {1, "B", 3, "CMR", []string{".L/GRPBBB", ".C/CHOIR/300"}, []string{"GRPS"}},
		"FAM001/HOME":  {2, "", 0, "AMR/BMR", []string{".L/FAM001"}, []string{".C/"}},
	} {
		it, ok := items[key]
		if !ok {
			t.Errorf("no item %s", key)
			continue
		}
		n := it.name
		if n.Party != want.party || n.Group != want.group || n.GroupSeats != want.seats || strings.Join(n.Givens, "/") != want.givens || it.class != "Q" {
			t.Errorf("%s: party %d, group %q of %d seats, givens %v, class %s; want %+v", key, n.Party, n.Group, n.GroupSeats, n.Givens, it.class, want)
		}
		els := strings.Join(n.Elements, " | ")
		for _, h := range want.has {
			if !strings.Contains(els, h) {
				t.Errorf("%s has %q, and not %q", key, els, h)
			}
		}
		for _, h := range want.hasNot {
			if strings.Contains(els, h) {
				t.Errorf("%s has %q, with %q", key, els, h)
			}
		}
	}
	// The item goes on the wire with its identification, and is read back.
	line := strings.Join(pnl.NameLines(items["GRPAAA/BERG"].name), " ")
	if !strings.HasPrefix(line, "1BERG/BMR-A3 .L/GRPAAA .C/SKI/TOUR/101") {
		t.Errorf("the item on the wire is %q", line)
	}
	if got, want := groupLetters(0)+groupLetters(25)+groupLetters(26)+groupLetters(27)+groupLetters(26+26*26-1), "AZAAABZZ"; got != want {
		t.Errorf("the identifications of the groups 1, 26, 27, 28 and 702 are %s, want %s", got, want)
	}
}
