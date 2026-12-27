package sim

import (
	"math/rand"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/avail"
	"github.com/adamf/jetway/pkg/fare"
	"github.com/adamf/jetway/pkg/pnr"

	"github.com/adamf/wholesky/internal/airport"
	"github.com/adamf/wholesky/internal/brand"
	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/distribution"
	"github.com/adamf/wholesky/internal/equipment"
	"github.com/adamf/wholesky/internal/extras"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/loyalty"
	"github.com/adamf/wholesky/internal/market"
	"github.com/adamf/wholesky/internal/partners"
	"github.com/adamf/wholesky/internal/pricing"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/world"
)

// The commercial side of the world: who is partners with whom, how each
// carrier sells, and the travellers who shop. A traveller wants to go
// from one place to another; the world lays out the ways to do it --
// every carrier's nonstops, and the connections that make their minimum
// connecting time -- prices each at the lowest fare that can be sold in
// the traveller's channel, and the traveller takes the one that costs
// them least in all (internal/market). So a carrier that cuts a fare
// takes travellers from the carriers that did not, and one that closes
// a class sends its travellers down the road.

type commerce struct {
	partners *partners.Book
	// pair is this world's flights by market, FROM/TO.
	pair map[string][]world.Flight
	// home is the carrier with the most departures at each airport: the
	// one whose programme the people who live there belong to.
	home map[string]string

	// agencies is the world's sellers that are not carriers, and agency
	// the same by their numbers. open is what carriers' own systems said
	// they would sell, kept for a moment.
	agencies []distribution.Agency
	agency   map[string]distribution.Agency
	openMu   sync.Mutex
	open     map[string]openClasses

	// pool is what each carrier received from its joint ventures, and
	// pools each venture's, as last worked out.
	poolMu sync.Mutex
	pool   map[string]int64
	pools  []ventureView
	poolAt time.Time

	// desk is the carriers' pricing desks, and seats the seats each
	// carrier flies in each market, by "A/B" with A before B.
	desk   *pricing.Desk
	deskMu sync.Mutex
	seats  map[string]map[string]int

	mu     sync.RWMutex
	policy map[string]distribution.Policy
	// noSurcharge are the carriers that have taken their fuel surcharge
	// off.
	noSurcharge map[string]bool
}

func (s *Sim) initCommerce(m *world.Manifest) {
	c := &commerce{pair: map[string][]world.Flight{}, home: map[string]string{}, policy: map[string]distribution.Policy{}, noSurcharge: map[string]bool{}}
	var codes []string
	for _, cr := range m.Carriers {
		codes = append(codes, cr.Designator)
	}
	var shares [][2]string
	seen := map[string]bool{}
	deps := map[string]map[string]int{}
	for _, f := range m.Flights {
		c.pair[f.From+"/"+f.To] = append(c.pair[f.From+"/"+f.To], f)
		if deps[f.From] == nil {
			deps[f.From] = map[string]int{}
		}
		deps[f.From][f.Carrier]++
		if f.Marketing != "" && f.Marketing != f.Carrier && !seen[f.Marketing+"/"+f.Carrier] {
			seen[f.Marketing+"/"+f.Carrier] = true
			shares = append(shares, [2]string{f.Marketing, f.Carrier})
		}
	}
	for ap, by := range deps {
		best := ""
		for code, n := range by {
			if n > by[best] || (n == by[best] && code < best) {
				best = code
			}
		}
		c.home[ap] = best
	}
	c.partners = partners.New(codes, shares)
	c.open = map[string]openClasses{}
	c.initSellers()
	s.commerce = c
	if s.tariff != nil {
		s.tariff.Partners = c.partners.Of
		s.tariff.WebOnly = func(carrier string) bool { return s.policyOf(carrier).WebOnly }
		s.tariff.Surcharge = s.fuelSurcharge
	}
	s.initPricing(m)
	if s.Ledger != nil {
		s.Ledger.Wire = strings.ToUpper(s.BookingDate.Format("02Jan"))
		s.Ledger.Charge = c.charge
		s.Ledger.Sale = s.costOfSale
	}
}

// charge is what the carrier that ticketed a coupon keeps of its value
// when another carrier flew it, in hundredths of a percent, by what the
// two are to each other.
func (c *commerce) charge(ticketed, flown string) int {
	switch c.partners.Between(ticketed, flown) {
	case partners.Venture:
		return 0
	case partners.Codeshare:
		return partners.CodeshareCharge
	case partners.Alliance:
		return partners.AllianceCharge
	}
	return partners.InterlineCharge
}

// policyOf is how a carrier sells: its own policy when someone has set
// one, its kind's otherwise.
func (s *Sim) policyOf(carrier string) distribution.Policy {
	carrier = strings.ToUpper(carrier)
	if s.commerce != nil {
		s.commerce.mu.RLock()
		p, ok := s.commerce.policy[carrier]
		s.commerce.mu.RUnlock()
		if ok {
			return p
		}
	}
	return distribution.Default(equipment.ModelOf(carrier))
}

// setPolicy changes how a carrier sells.
func (s *Sim) setPolicy(carrier string, change func(*distribution.Policy)) distribution.Policy {
	carrier = strings.ToUpper(carrier)
	p := s.policyOf(carrier)
	// A copy of the maps: the default's are shared.
	cp := p
	cp.Sells, cp.Surcharge, cp.Override = map[string]bool{}, map[string]int64{}, map[string]int{}
	for k, v := range p.Sells {
		cp.Sells[k] = v
	}
	for k, v := range p.Surcharge {
		cp.Surcharge[k] = v
	}
	for k, v := range p.Override {
		cp.Override[k] = v
	}
	change(&cp)
	s.commerce.mu.Lock()
	s.commerce.policy[carrier] = cp
	s.commerce.mu.Unlock()
	// What the carrier shows the distribution systems depends on the
	// policy: they are told again, of every flight.
	if t := s.Tenants[carrier]; t != nil && cp.DirectFirst != p.DirectFirst {
		t.TouchAll()
	}
	return cp
}

// fuelSurcharge is a network carrier's own fee on a long international
// flight, in cents, by the formula the Japanese carriers publish and
// most others follow in effect: nothing while fuel is under a baseline,
// and a step for each ten dollars a barrel over it, on the two-month
// average price. The baseline here is two dollars a gallon (84 dollars a
// barrel); a step is 40 dollars on a long-haul sector and 17 on a
// medium-haul one. Carriers within the United States and low-cost
// carriers raise fares instead.
func (s *Sim) fuelSurcharge(carrier string, km int, international bool) int64 {
	if s.econ == nil || !international || km < 1500 || equipment.ModelOf(carrier) != equipment.Network {
		return 0
	}
	s.commerce.mu.RLock()
	off := s.commerce.noSurcharge[carrier]
	s.commerce.mu.RUnlock()
	if off {
		return 0
	}
	over := s.econ.fuelIndex(int(s.econ.day.Load())) - 2.00
	if over <= 0 {
		return 0
	}
	steps := over / 0.238
	per := 1700.0
	if km >= 3500 {
		per = 4000
	}
	return int64(steps*per/100) * 100
}

// regionOfChannel names the channel a record was sold through, as the
// distribution costs know them.
func saleChannel(r *pnr.PNR) string {
	switch c := strings.ToLower(r.Origin.Channel); c {
	case market.Direct, market.OTA, market.TMC, market.Agency:
		return c
	case "ndc":
		return market.Direct
	}
	return market.Agency
}

// costOfSale is what a ticket's sale cost the carrier that ticketed it,
// and which agency sold it.
func (s *Sim) costOfSale(r *pnr.PNR, ticketing string, segments int, fareCents, paid int64) revenue.Cost {
	sale := distribution.Sale{Channel: market.Agency, Segments: segments, Fare: fareCents, Paid: paid}
	var ag distribution.Agency
	sold := false
	if r != nil {
		sale.Channel = saleChannel(r)
		ag, sold = s.commerce.agency[r.Origin.Agent]
		if strings.EqualFold(r.Origin.Channel, distribution.NDC) && sold {
			// An agency connected to the carrier directly.
			sale.Channel, sale.Kind = distribution.NDC, ag.Kind
		}
	}
	if s.econ != nil {
		// With no record, the sale is one in the carrier's home market
		// through an agency: what a ticket costs to sell at the most.
		sale.Region = s.econ.region[s.carriers[ticketing].Hub]
		if r != nil {
			for _, sg := range r.Segments {
				if sg.Type == pnr.SegmentAir {
					sale.Region = s.econ.region[sg.Board]
					break
				}
			}
		}
		sale.Home = sale.Region == s.econ.region[s.carriers[ticketing].Hub]
	}
	c := s.policyOf(ticketing).CostOf(sale)
	out := revenue.Cost{System: c.System, Commission: c.Commission, Payment: c.Payment, Own: c.Own}
	if sold && sale.Channel != market.Direct {
		out.Agent, out.Incentive, out.Fee, out.Connected = ag.Code, c.Incentive, ag.Fee, sale.Channel == distribution.NDC
	}
	return out
}

// connectTime is the least time a passenger needs between two flights at
// a station: the station's minimum connecting time for the pair's
// status, ten minutes less for a carrier connecting to itself at its own
// hub, which is what hub carriers file for their online connections.
func (s *Sim) connectTime(in, out world.Flight) int {
	h := in.To
	intl := func(f world.Flight) bool { return s.airports[f.From].Country != s.airports[f.To].Country }
	deps := 0
	if s.econ != nil {
		deps = s.econ.deps[h]
	}
	m, _ := airport.MCT(h, deps, airport.Status(intl(in), intl(out)))
	if in.Carrier == out.Carrier && s.carriers[in.Carrier].Hub == h {
		m = max(20, m-10)
	}
	return m
}

// checkinCloses is the minutes before departure a flight stops selling.
const checkinCloses = 45

// path is one way to fly a market: one flight, or two that connect.
type path []world.Flight

// pathsFor lays out the ways to fly from o to d today: the nonstops of
// every carrier, and the connections over any point that make the
// minimum connecting time and do not wait more than five hours. A sample
// of each when there are many, as a shopping display shows a page and
// not the timetable.
func (s *Sim) pathsFor(rng *rand.Rand, o, d string) []path {
	var nonstop, connect []path
	from := s.onwardFrom(o)
	if len(from) == 0 {
		return nil
	}
	// A flight that has left, or whose check-in has closed, is not for
	// sale: a traveller buys for the part of the day still to come.
	gone := int(s.clock.Pos(time.Now())) + checkinCloses
	start := rng.Intn(len(from))
	scanned := 0
	for i := 0; i < len(from) && scanned < 600; i++ {
		f1 := from[(start+i)%len(from)]
		scanned++
		if s.isClosed(f1.From, f1.To) || f1.DepMin < gone || s.notFlying(f1) {
			continue
		}
		if f1.To == d {
			if len(nonstop) < 14 {
				nonstop = append(nonstop, path{f1})
			}
			continue
		}
		if len(connect) >= 40 {
			continue
		}
		onward := s.commerce.pair[f1.To+"/"+d]
		if len(onward) == 0 {
			continue
		}
		var best *world.Flight
		bestWait := 0
		for k := range onward {
			f2 := &onward[k]
			wait := f2.DepMin - f1.ArrMin
			if wait < s.connectTime(f1, *f2) || wait > 300 || s.notFlying(*f2) {
				continue
			}
			// The same carrier's flight before anyone else's, then the
			// shortest wait.
			own := f2.Carrier == f1.Carrier
			if best == nil || (own && best.Carrier != f1.Carrier) || (own == (best.Carrier == f1.Carrier) && wait < bestWait) {
				best, bestWait = f2, wait
			}
		}
		if best != nil && !s.isClosed(best.From, best.To) {
			connect = append(connect, path{f1, *best})
		}
	}
	// Of the connections, the carrier's own and its partners' first, then
	// the shortest: eight of them.
	rank := func(p path) int {
		if p[0].Carrier == p[1].Carrier {
			return 0
		}
		return s.commerce.partners.Rank(p[0].Carrier, p[1].Carrier)
	}
	sort.SliceStable(connect, func(i, j int) bool {
		if ri, rj := rank(connect[i]), rank(connect[j]); ri != rj {
			return ri < rj
		}
		return connect[i][1].ArrMin-connect[i][0].DepMin < connect[j][1].ArrMin-connect[j][0].DepMin
	})
	if len(connect) > 8 {
		connect = connect[:8]
	}
	return append(nonstop, connect...)
}

// returnOf finds the way home for a path: the same carriers the other
// way round, connecting where the way out connected. nil when a carrier
// does not fly back.
func (s *Sim) returnOf(p path) path { return s.returnOn(p, time.Time{}) }

// returnOn is returnOf on a date of the wire: the way home is over
// flights that the schedule has on the day of the return. The zero time
// is any day.
func (s *Sim) returnOn(p path, home time.Time) path {
	var back path
	prevArr := -1
	for i := len(p) - 1; i >= 0; i-- {
		leg := p[i]
		var pick *world.Flight
		cands := s.commerce.pair[leg.To+"/"+leg.From]
		for k := range cands {
			f := &cands[k]
			if f.Carrier != leg.Carrier {
				continue
			}
			if !home.IsZero() && !s.fliesOn(*f, home) {
				continue
			}
			if prevArr >= 0 && (f.DepMin < prevArr+45 || f.DepMin > prevArr+300) {
				continue
			}
			if pick == nil || f.DepMin < pick.DepMin {
				pick = f
			}
		}
		if pick == nil {
			return nil
		}
		back = append(back, *pick)
		prevArr = pick.ArrMin
	}
	return back
}

// sold is how a flight is sold: under its marketing carrier's code nine
// times in ten when it has one, as codeshares are.
func sold(rng *rand.Rand, f world.Flight) (carrier, number string) {
	if f.Marketing != "" && f.Marketing != f.Carrier && f.MarketingNumber != "" && rng.Intn(10) < 9 {
		return f.Marketing, f.MarketingNumber
	}
	return f.Carrier, f.Number
}

// shopped is one offer with what it takes to book it.
type shopped struct {
	offer   market.Offer
	quote   *fare.Quote
	out     path
	back    path
	stay    int
	codes   [][2]string // carrier and number each segment is sold under
	channel string
	// agency is who sells it, when the carrier does not: the traveller's
	// agency, in the traveller's own channel.
	agency distribution.Agency
	// seat says the traveller asks for a seat chosen in advance with the
	// booking, where the carrier sells by brand.
	seat bool
}

// needOf is a traveller's own number for what the traveller needs of a
// brand. It is made from what the traveller is, and takes no draw.
func needOf(t market.Traveller) uint64 {
	return uint64(t.Most)*0x9e3779b97f4a7c15 ^ uint64(t.Preferred)<<32 ^ uint64(t.NonRefundableCost)<<8 ^ uint64(t.Lead)
}

// ownCode reports whether every segment of the offer is sold under one
// carrier's code, which is what that carrier's own system can sell.
func (sh shopped) ownCode(carrier string) bool {
	for _, c := range sh.codes {
		if c[0] != carrier {
			return false
		}
	}
	return true
}

// shop prices every path for a traveller and returns the offers. g is the
// distribution system the traveller's agency reads availability from, and
// ag the agency, when the traveller has one.
func (s *Sim) shop(rng *rand.Rand, g *GDSNode, t market.Traveller, ag distribution.Agency, paths []path) []shopped {
	day := s.BookingDate
	at := func(d time.Time, min int) time.Time { return d.Add(time.Duration(min) * time.Minute) }
	// What the traveller's agency adds to a ticket. A travel management
	// company's fee goes to the traveller's employer and is not a price
	// the traveller compares.
	var agencyFee int64
	if ag.Kind != market.TMC {
		agencyFee = ag.Fee
	}
	var out []shopped
	for _, p := range paths {
		codes := make([][2]string, 0, len(p)*2)
		for _, f := range p {
			c, n := sold(rng, f)
			codes = append(codes, [2]string{c, n})
		}
		seller := codes[0][0]
		pol := s.policyOf(seller)
		// The traveller chooses a cabin for the path, among the cabins
		// that the aircraft of each flight has.
		want := t
		want.Cabin = s.cabinFor(t, seller, p)
		var back path
		if t.RoundTrip {
			back = s.returnOf(p)
		}
		// The stays to price: the one wanted, and for a traveller home
		// before the weekend the one that holds a Saturday night, which
		// some fares want and which they can have at a cost.
		stays := []int{t.Stay}
		if back != nil && !t.SaturdayNight {
			stays[0] = min(t.Stay, daysToSunday(day)-1)
			if stays[0] < 0 {
				stays[0] = 0
			}
			stays = append(stays, daysToSunday(day))
		} else if back != nil {
			stays[0] = max(t.Stay, daysToSunday(day))
		}
		channels := []string{t.Channel}
		if !pol.Offered(t.Channel) {
			// Not sold where the traveller shops: they find it on the
			// carrier's own site two times in three.
			if rng.Intn(3) == 0 {
				continue
			}
			channels = []string{market.Direct}
		} else if t.Channel != market.Direct && (pol.WebOnly || pol.DirectFirst || pol.Surcharge[t.Channel] > 0 || agencyFee > 0) {
			// The carrier's own site may be the better buy, and a
			// traveller who is paying for the difference looks.
			channels = append(channels, market.Direct)
		}
		// What the carrier's own system will sell, where it tells the
		// distribution systems less than it knows.
		var own []map[string]bool
		if tn := s.ownNode(seller); tn != nil && pol.DirectFirst {
			for i, f := range p {
				if codes[i][0] == seller {
					own = append(own, s.trueOpen(tn, codes[i][0], codes[i][1], f))
				} else {
					own = append(own, nil)
				}
			}
		}
		// The seller's brands for the traveller's cabin: the traveller is
		// shown the lowest fare of each, and chooses 1. A seller with no
		// ladder shows its lowest fare.
		brands := []*brand.Brand{nil}
		if list := s.ladderFor(seller)[brand.Cabin(cabinClassOf(want.Cabin))]; len(list) > 0 {
			brands = brands[:0]
			for k := range list {
				brands = append(brands, &list[k])
			}
		}
		menu := extras.For(seller)
		wantsSeat := menu.WantsSeat(needOf(t))
		for si, stay := range stays {
			// The way home is over the flights of the day of the return.
			// A stay that ends on a day with no way home is not priced.
			back := back
			if back != nil {
				if back = s.returnOn(p, day.AddDate(0, 0, stay)); back == nil {
					continue
				}
			}
			for _, ch := range channels {
				for _, br := range brands {
					req := fare.Request{Purchased: at(day, p[0].DepMin).AddDate(0, 0, -t.Lead), Sale: fare.Sale{Channel: ch, Account: t.Account},
						Distance: s.tariff.Miles}
					for i := 0; i < t.Party; i++ {
						req.Passengers = append(req.Passengers, fare.Adult)
					}
					code := ""
					if br != nil {
						code = br.Code
					}
					for i, f := range p {
						req.Segments = append(req.Segments, fare.Segment{Carrier: codes[i][0], FlightNum: codes[i][1], Origin: f.From, Destination: f.To,
							Depart: at(day, f.DepMin), Arrive: at(day, f.ArrMin), Miles: int(float64(f.KM) / 1.609), Brand: code})
					}
					all := codes
					if back != nil {
						home := day.AddDate(0, 0, stay)
						all = append([][2]string{}, codes...)
						for _, f := range back {
							c, n := f.Carrier, f.Number
							// Home under the code they went out on.
							for i, o := range p {
								if o.Carrier == f.Carrier && codes[i][0] != o.Carrier && f.Marketing == codes[i][0] && f.MarketingNumber != "" {
									c, n = f.Marketing, f.MarketingNumber
								}
							}
							all = append(all, [2]string{c, n})
							req.Segments = append(req.Segments, fare.Segment{Carrier: c, FlightNum: n, Origin: f.From, Destination: f.To,
								Depart: at(home, f.DepMin), Arrive: at(home, f.ArrMin), Miles: int(float64(f.KM) / 1.609), Brand: code})
						}
					}
					nOut := len(p)
					direct := ch == market.Direct
					req.Open = func(seg int, class string) bool {
						if !want.Sells(class) {
							return false
						}
						if seg >= nOut {
							return true // the way home is weeks off
						}
						if direct && seg < len(own) && own[seg] != nil {
							if open, known := own[seg][class]; known {
								return open
							}
						}
						f := p[seg]
						k := avail.NewKey(codes[seg][0], codes[seg][1], day, f.From, f.To, class)
						return g == nil || g.GW.Avail == nil || g.GW.Avail.Status(k) != avail.Closed
					}
					q, err := fare.Price(s.tariff, req)
					if err != nil {
						continue
					}
					dirs := int64(1)
					if back != nil {
						dirs = 2
					}
					// What the traveller is charged for one direction: the fare
					// and the carrier's own fees, and in an agency's channel
					// the agency's. The taxes are the same whoever flies, and
					// what a traveller will pay is measured in fares.
					price := (q.Base.Amount+q.CarrierFees.Amount)/int64(t.Party)/dirs + pol.Surcharge[ch]
					sh := shopped{quote: q, out: p, back: back, stay: stay, codes: all, channel: ch}
					if !direct {
						price += agencyFee / dirs
						sh.agency = ag
					}
					o := market.Offer{Carriers: []string{seller}, Connections: len(p) - 1, Depart: p[0].DepMin, Price: price, Channel: ch,
						Refundable: true, SaturdayNight: si == 1, Bonus: pol.Favour(ch, price)}
					for _, c := range q.Components {
						if !c.Fare.Rule.Refundable {
							o.Refundable = false
						}
						if c.Fare.Rule.ChangeFee.Amount > 0 || c.Fare.Rule.NoChanges {
							o.ChangeFee = true
						}
					}
					for _, f := range p[1:] {
						o.Carriers = append(o.Carriers, f.Carrier)
					}
					if t.Loyal != "" && seller != t.Loyal {
						o.Partner = s.commerce.partners.Between(t.Loyal, seller) != partners.None
					}
					if t.Number != "" && (seller == t.Loyal || o.Partner) {
						// What the miles of the fare are worth to a member of
						// the seller's programme: more for a higher tier,
						// nothing on a brand that earns none, and less when
						// the programme's members found few award seats. A
						// partner's flight is worth a half.
						earns := 1.0
						if br != nil {
							earns = br.Earns()
						}
						o.Reward = loyalty.Worth(q.Base.Amount/int64(t.Party)/dirs, loyalty.TierOf(t.Number), earns, s.foundOf(t.Loyal))
						if o.Partner {
							o.Reward /= 2
						}
					}
					if br != nil {
						// What the brand costs the traveller beside its price: no
						// change at all, and a seat for the traveller who wants
						// one, on each flight out.
						o.NoChanges = br.Changes == brand.ChangesNone
						if br.NoSeat && wantsSeat {
							for _, f := range p {
								o.Fees += menu.SeatPrice(extras.Passenger{Class: "Y", Cabin: "Y", KM: f.KM, Minutes: f.ArrMin - f.DepMin, International: s.airports[f.From].Country != s.airports[f.To].Country})
							}
						}
						sh.seat = wantsSeat
					}
					sh.offer = o
					out = append(out, sh)
				}
			}
		}
	}
	return out
}

// cabinFor is the cabin that a traveller shops in for a path: the cabin
// whose lowest fare less its worth to the traveller is least
// (market.Traveller.Pick). A cabin is a choice when the aircraft of each
// flight of the path has it. The fares are the seller's as filed for the
// 2 airports of the path, at the traveller's days before departure. The
// advance sales compare each fare on sale in each cabin (internal/fill).
// A seller of the day shows 1 cabin at a time, so the traveller of the
// day picks the cabin first.
func (s *Sim) cabinFor(t market.Traveller, seller string, p path) string {
	have := map[string]bool{}
	for i, f := range p {
		on := host.Cabins(f, s.capacity)
		for _, c := range cabins.Order() {
			_, ok := on[c]
			have[c] = ok && (i == 0 || have[c])
		}
	}
	lowest := map[string]int64{}
	for _, x := range tariff.Filed(s.tariff, seller, p[0].From, p[len(p)-1].To) {
		c := cabins.Of(x.Class)
		if !have[c] || x.Rule.AdvancePurchaseDays > t.Lead || len(x.Rule.Sale.Accounts) > 0 {
			continue
		}
		if a := x.OneWay.Amount; a > 0 && (lowest[c] == 0 || a < lowest[c]) {
			lowest[c] = a
		}
	}
	var offers []market.CabinOffer
	for _, c := range cabins.Order() {
		if lowest[c] == 0 {
			continue
		}
		o := market.CabinOffer{Cabin: c, Price: lowest[c]}
		for _, f := range p {
			minutes := f.BlockMin
			if minutes <= 0 {
				minutes = f.ArrMin - f.DepMin
			}
			o.Worth += t.Worth(c, minutes, cabins.Room(f.Equipment, c))
		}
		offers = append(offers, o)
	}
	return t.Pick(offers)
}

// cabinClassOf is a booking class of a traveller's cabin: "" is the main
// cabin.
func cabinClassOf(cabin string) string {
	if cabin == "" {
		return "Y"
	}
	return cabin
}

// daysToSunday is the days from a date to the Sunday after it: the
// shortest stay that holds a Saturday night.
func daysToSunday(d time.Time) int {
	n := (7 - int(d.Weekday())) % 7
	if n == 0 {
		n = 7
	}
	return n
}

// notFlying reports whether the day has cancelled a flight and said so. A
// traveller is not offered it, alone or in a connection.
func (s *Sim) notFlying(f world.Flight) bool {
	if _, announced := s.announced.Load(dayplan.Key(f)); announced {
		return true
	}
	// A flight that the schedule does not have on this day of the week is
	// not offered.
	return s.fate.Of(f).Off
}
