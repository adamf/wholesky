package fill

import (
	"fmt"
	"math/rand"
	"strings"
	"time"

	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/world"
)

// Group is a group that a carrier holds seats for on 1 flight of the day
// (internal/groups). The group booked Asked days before departure, at
// Fare cents for each seat, and holds Size seats of the main cabin with
// no names. Due days before departure it gives the names of its
// passengers and gives Early seats back. LateAt days before departure it
// gives Late seats back, and pays for them. The others fly.
//
// A group's seats are in the cabin's limits from the first day of the
// booking window, and a seat that comes back is on sale again from the
// day that it comes back. A group is not in the flight's record of
// demand: the carrier's forecast is of the travellers who book alone.
type Group struct {
	ID, Name     string
	Flight, From string
	Size         int
	Fare         int64
	Asked, Due   int
	Early, Late  int
	LateAt       int
}

// GroupSales is what the groups of a flight, of a carrier or of a day
// did.
type GroupSales struct {
	// Groups is the groups that held seats, and Seats the seats that they
	// held when they were accepted.
	Groups int `json:"groups"`
	Seats  int `json:"seats"`
	// Early is the seats given back before the names were due, and Late
	// those given back after. TooLate is the late seats that left empty:
	// no traveller bought them in the days that were left.
	Early   int `json:"given_back_early"`
	Late    int `json:"given_back_late"`
	TooLate int `json:"too_late"`
	// Passengers is the group passengers booked at departure. Fares is
	// what the groups paid in cents: the fares of those passengers, and
	// the fares of the seats given back late.
	Passengers int   `json:"passengers"`
	Fares      int64 `json:"fares"`
}

func (g *GroupSales) add(o GroupSales) {
	g.Groups, g.Seats = g.Groups+o.Groups, g.Seats+o.Seats
	g.Early, g.Late, g.TooLate = g.Early+o.Early, g.Late+o.Late, g.TooLate+o.TooLate
	g.Passengers, g.Fares = g.Passengers+o.Passengers, g.Fares+o.Fares
}

// GroupBasis is the fare basis code of a group's fare in a class: the
// class and GRP. The code is the world's own.
func GroupBasis(class string) string { return class + "GRP" }

// groupClass is the class that a group's seats are counted in: the
// highest class of the cabin whose fare on the leg is no more than the
// group's fare, or the lowest class with a fare when the group pays less
// than each.
func groupClass(c *cabinRM, fare int64) string {
	if c == nil {
		return "Y"
	}
	lowest := ""
	for k, class := range c.classes {
		if c.ap[k] < 0 || c.fare[k] <= 0 {
			continue
		}
		if c.fare[k] <= float64(fare) {
			return class
		}
		lowest = class
	}
	if lowest == "" {
		return c.classes[len(c.classes)-1]
	}
	return lowest
}

// groupRecord is the record of a group at departure: the passengers who
// fly, each with a name, the group's name and size, the service requests
// GRPS and GRPF, and a ticket for each passenger at the group's fare. The
// passengers have surnames of their own: a group is not a family.
func groupRecord(rng *rand.Rand, carrier, acct string, f world.Flight, g Group, seats int, class string, opts Options, own *allocator, ticketSeq *uint64) *pnr.PNR {
	day := opts.Day
	booked := day.AddDate(0, 0, -g.Asked).Add(time.Duration(rng.Intn(10*60)+8*60) * time.Minute)
	named := day.AddDate(0, 0, -g.Due).Add(time.Duration(rng.Intn(10*60)+8*60) * time.Minute)
	basis := GroupBasis(class)
	rec := &pnr.PNR{
		RecordLocator: own.take(),
		Status:        pnr.StatusTicketed,
		CreatedAt:     booked,
		UpdatedAt:     named,
		ReceivedFrom:  "GROUPS",
		Group:         &pnr.Group{Name: g.Name, Size: seats},
		Origin:        pnr.Origin{Party: carrier, Agent: "groups", Channel: "direct"},
		Contacts:      []pnr.Contact{{Type: "phone", Text: fmt.Sprintf("%s %03d-%03d-%04d-M", homeCity(f), 200+rng.Intn(800), rng.Intn(1000), rng.Intn(10000))}},
	}
	for i := 0; i < seats; i++ {
		p := pnr.Passenger{Ref: i + 1, Surname: surnames[rng.Intn(len(surnames))], Type: pnr.PaxAdult}
		if rng.Intn(2) == 0 {
			p.Given, p.Title = givenM[rng.Intn(len(givenM))], "MR"
		} else {
			p.Given, p.Title = givenF[rng.Intn(len(givenF))], "MS"
		}
		rec.Passengers = append(rec.Passengers, p)
	}
	dep := day.Add(time.Duration(f.DepMin) * time.Minute)
	arr := day.Add(time.Duration(f.ArrMin) * time.Minute)
	rec.Segments = []pnr.Segment{{
		Ref: 1, Type: pnr.SegmentAir, Carrier: f.Carrier, FlightNum: f.Number, Class: class, FareBasis: basis,
		Depart: day, WireDate: strings.ToUpper(day.Format("02Jan")),
		DepartTime: dep.Format("1504"), ArriveTime: arr.Format("1504"),
		Board: f.From, Off: f.To, Status: "HK", Seats: seats,
	}}
	rec.SSRs = []pnr.SSR{
		{Code: pnr.SSRGroup, Carrier: carrier, Status: "HK", Count: seats, Text: g.Name},
		{Code: pnr.SSRGroupFare, Carrier: carrier, Status: "HK", Count: seats, Text: basis},
	}
	pr := &pnr.Pricing{Currency: "USD", Base: g.Fare * int64(seats), Total: g.Fare * int64(seats), PricedAt: booked}
	amount := fmt.Sprintf("%d.%02d", g.Fare/100, g.Fare%100)
	for _, p := range rec.Passengers {
		pr.Passengers = append(pr.Passengers, pnr.PassengerPricing{Ref: p.Ref, Type: "ADT", Base: g.Fare, Total: g.Fare,
			Bases: []string{basis}, Segments: []int64{g.Fare}})
		*ticketSeq++
		rec.Tickets = append(rec.Tickets, pnr.Ticket{Number: pnr.TicketNumber{AirlineCode: acct, Serial: fmt.Sprintf("%010d", *ticketSeq)},
			PaxRef: p.Ref, IssuedAt: named, IssuedBy: carrier,
			Coupons: []pnr.Coupon{{Number: 1, SegmentRef: 1, Status: pnr.CouponOpen, Amount: amount, Currency: "USD"}}})
	}
	rec.Pricing = pr
	rec.SSRs = append(rec.SSRs, contactsOf(rec)...)
	return rec
}
