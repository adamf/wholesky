package workforce

import (
	"time"

	"github.com/adamf/jetway/pkg/crew"
)

// Costs is what a carrier's people have cost so far in the day, in cents.
type Costs struct {
	// Pay is the crews' credit at their rates; Premium the extensions and
	// day-off assignments on top; PerDiem and Hotels the time away.
	Pay     int64 `json:"pay"`
	Premium int64 `json:"premium"`
	PerDiem int64 `json:"per_diem"`
	Hotels  int64 `json:"hotels"`
	// Reserves is the guarantee of the reserves on call who were not
	// called, and of the standby brought in.
	Reserves int64 `json:"reserves"`
	// Protected is the pay of crews whose duty was cancelled: pay
	// protection, part of Pay, shown apart because it buys no flying.
	Protected  int64 `json:"protected"`
	Grievances int64 `json:"grievances"`
	Total      int64 `json:"total"`
	Duties     int   `json:"duties"`
	// Rides is the members of the carrier's own roster who ride as
	// passengers today: home at the end of a pairing, or to the station of
	// a duty of the next day (night.go). SeatsBought is the seats of those
	// rides on another carrier, and SeatFares what the carrier pays for
	// them, in cents. SeatFares is a figure of its own: it is not in Total,
	// and no line of the scorecard has it yet.
	Rides       int   `json:"rides,omitempty"`
	SeatsBought int   `json:"seats_bought,omitempty"`
	SeatFares   int64 `json:"seat_fares,omitempty"`
	// RidePay is what the members who ride are paid for the ride. It is
	// in Pay too. The per diem and the hotel of a ride are in PerDiem and
	// in Hotels.
	RidePay int64 `json:"ride_pay,omitempty"`
}

// hotelNight is a crew room for a night, in dollars, before the
// country's level.
const hotelNight = 130

// layoverRest is the rest a crew takes at an outstation before the next
// day's duty: the time away a night out adds.
const layoverRest = 12 * time.Hour

// price works out a duty's cost if anything about it changed.
func (r *Roster) price(ds *dutyState) {
	if !ds.dirty {
		return
	}
	ds.dirty = false
	ds.pay, ds.premium, ds.perDiem, ds.hotel = 0, 0, 0, 0
	_, length := dutySpan(ds.actual)
	if length == 0 {
		_, length = dutySpan(ds.sched.Duty)
	}
	// A member is away for the night when the duty ends at another airport
	// than the member's own base: the layover is in the time away, and the
	// carrier pays a hotel. Until 1 January 2027 the duty was away when it
	// ended at no base of the carrier, and a member of Chicago who ended
	// the day at the base of Denver had no hotel.
	away := length
	endsAway := func(m *Member) bool { return ds.sched.To != "" && ds.sched.To != m.Base }
	lvl := countryLevel(r.Country)
	purser := true
	var flown crew.Duty
	if len(ds.actual.Legs) > 0 {
		flown = ds.actual
	} else {
		flown = crew.Duty{Report: ds.sched.Duty.Report, Release: ds.sched.Duty.Release}
	}
	bill := func(i int32, a crew.Assignment) {
		m := &r.Members[i]
		senior := m.Group == Captain
		if m.Group == FlightAttendant {
			senior, purser = purser, false
		}
		rules := r.Contracts[m.Group.unit()].Rules(m.Fleet, senior, m.Years)
		a.Junior = m.junior
		if a.Away == away && endsAway(m) {
			a.Away += layoverRest
		}
		st := rules.Pay(a)
		ds.pay += st.Pay
		ds.premium += st.Premium
		ds.perDiem += st.PerDiem
		if a.Away > length {
			ds.hotel += int64(hotelNight * lvl * 100)
		}
	}
	called := map[int32]bool{}
	for _, i := range ds.called {
		called[i] = true
	}
	for _, i := range ds.crew {
		if called[i] {
			// A reserve called out is paid for what it flew, from its call.
			bill(i, crew.Assignment{Scheduled: flown, Flown: flown, Away: away})
			continue
		}
		bill(i, crew.Assignment{Scheduled: ds.sched.Duty, Flown: flown, Away: away})
	}
	for _, i := range ds.off {
		if r.Members[i].sick {
			continue // sick leave is the member's own bank, not the day's cost
		}
		// Timed out part way: protected to the schedule.
		bill(i, crew.Assignment{Scheduled: ds.sched.Duty, Flown: crew.Duty{Report: ds.sched.Duty.Report, Release: ds.sched.Duty.Release}, Away: length - 1})
	}
}

// Costs is what the carrier's people have cost by the day's position, in
// minutes: a duty counts once its first leg is due off, a cancelled one
// once the cancellation would be announced, and the reserves' guarantee
// accrues through the day.
//
// A carrier that flies for other carriers is charged here for the duties
// on its own flights, and for its own share of its reserves and its
// grievances. The carriers that it flies for are charged the rest
// (Purchased).
func (w *Workforce) Costs(carrier string, pos float64) (Costs, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	r := w.roster(carrier)
	if r == nil {
		return Costs{}, false
	}
	return w.costs(r, carrier, pos), true
}

// Purchased is what the crews of other carriers have cost on the flights
// that they fly for a carrier, by the day's position: their duties on
// those flights at their own agreements, and the share of their reserves
// and grievances that goes with those flights. It is false for a carrier
// that no other carrier flies for, and where this machine staffs none of
// them.
func (w *Workforce) Purchased(carrier string, pos float64) (Costs, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	var sum Costs
	found := false
	for _, op := range w.operators[carrier] {
		r := w.roster(op)
		if r == nil {
			continue
		}
		found = true
		c := w.costs(r, carrier, pos)
		sum.Pay += c.Pay
		sum.Premium += c.Premium
		sum.PerDiem += c.PerDiem
		sum.Hotels += c.Hotels
		sum.Reserves += c.Reserves
		sum.Protected += c.Protected
		sum.Grievances += c.Grievances
		sum.Total += c.Total
		sum.Duties += c.Duties
	}
	return sum, found
}

// costs is what a roster has cost on the lines of one carrier that sells
// its flights, which can be the roster's own carrier. The caller holds
// w.mu.
func (w *Workforce) costs(r *Roster, seller string, pos float64) Costs {
	var c Costs
	if r.night != nil && seller == r.Carrier {
		n := r.night.counts
		c.Rides, c.SeatsBought, c.SeatFares = n.RidesHome+n.RidesIn, n.SeatsBought, n.SeatFares
		// A member who rides is on duty, and is paid as the agreement pays
		// a deadhead: each flight of the ride is credited at the
		// agreement's share of its block (crew.PayRules.DeadheadShare,
		// which is 1 in each agreement of the model), and the duty earns
		// the minimum day. The member has the per diem for the time away,
		// and a member who rides in sleeps out: the layover is in that
		// time, and the carrier pays a hotel. The rule is the model's: 14
		// CFR 117.3 has deadhead transportation as duty, and it says
		// nothing of pay.
		lvl := countryLevel(r.Country)
		for i, rd := range r.night.rides {
			if len(rd.Legs) == 0 || pos < float64(rd.Legs[0].DepMin) {
				continue
			}
			m := &r.Members[i]
			rules := r.Contracts[m.Group.unit()].Rules(m.Fleet, m.Group == Captain, m.Years)
			a := crew.Assignment{Scheduled: crew.Duty{Report: rd.report}, Flown: crew.Duty{Report: rd.report}, Away: rd.release.Sub(rd.report)}
			for _, f := range rd.Legs {
				a.Deadhead = append(a.Deadhead, crew.Leg{Flight: f.Carrier + f.Number,
					Depart: w.day.Add(time.Duration(f.DepMin) * time.Minute), Arrive: w.day.Add(time.Duration(f.ArrMin) * time.Minute)})
			}
			if !rd.Home {
				a.Away += layoverRest
				c.Hotels += int64(hotelNight * lvl * 100)
			}
			st := rules.Pay(a)
			c.Pay += st.Pay
			c.RidePay += st.Pay
			c.PerDiem += st.PerDiem
		}
	}
	for _, ds := range r.duties {
		if len(ds.sched.Duty.Legs) == 0 || ds.sched.Carrier != seller {
			continue
		}
		first := ds.sched.Duty.Legs[0].Depart.Sub(w.day).Minutes()
		cancelled := len(ds.actual.Legs) == 0
		if cancelled && pos < first-120 || !cancelled && pos < first {
			continue
		}
		r.price(ds)
		c.Duties++
		c.Pay += ds.pay
		c.Premium += ds.premium
		c.PerDiem += ds.perDiem
		c.Hotels += ds.hotel
		if cancelled {
			c.Protected += ds.pay
		}
	}
	// The share of the seller's operating day that has passed.
	frac := min(1, max(0, (pos-float64(w.od.Begins(seller)))/1440))
	for i := range r.Members {
		m := &r.Members[i]
		if !m.Reserve || m.called || m.sick || !(m.line.On(r.dayN) || m.Standby) {
			continue
		}
		rules := r.Contracts[m.Group.unit()].Rules(m.Fleet, m.Group == Captain, m.Years)
		day := rules.ReserveDay()
		if m.Standby {
			day = day * 3 / 2
		}
		c.Reserves += int64(float64(day) * frac)
	}
	c.Grievances = int64(r.Grievances) * r.Contracts[Pilots].GrievanceCost
	if share := r.share(seller); share != 1 {
		c.Reserves = int64(float64(c.Reserves) * share)
		c.Grievances = int64(float64(c.Grievances) * share)
	}
	c.Total = c.Pay + c.Premium + c.PerDiem + c.Hotels + c.Reserves + c.Grievances
	return c
}

// GroundCost is what a departure's disruption costs the station's staff
// under the ground agreement: the turn team kept on past the schedule
// for a delay beyond fifteen minutes, and the agents who rebook a
// cancelled flight's passengers, four minutes each, both at overtime.
func (w *Workforce) GroundCost(carrier string, seats, delayMin int, cancelled bool, booked int) int64 {
	w.mu.Lock()
	r := w.roster(carrier)
	var c *Contract
	if r != nil {
		c = r.Contracts[Ground]
	}
	country := ""
	if cr, ok := w.carriers[carrier]; ok {
		country = cr.Country
	}
	w.mu.Unlock()
	if c == nil {
		c = NewContract(carrier, country, Ground, w.day)
	}
	// The team is by the seats alone: this function has no aircraft type,
	// and an aircraft of 250 seats or more has the team of a wide-body.
	fl := FleetOf("", seats, false)
	rate := float64(c.Rate(fl, true, 8)) * c.Pay.ExtensionPremium
	team := map[Fleet]float64{Regional: 4, Narrowbody: 7, Widebody: 14}[fl]
	var cost float64
	if cancelled {
		cost += float64(booked) * 4 / 60 * rate
	} else if delayMin > 15 {
		cost += team * float64(delayMin-15) / 60 * rate
	}
	return int64(cost)
}
