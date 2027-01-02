package workforce

import (
	"github.com/adamf/jetway/pkg/crew"

	"github.com/adamf/wholesky/internal/dayplan"
)

// The rosters of 1 day.
//
// In a world by the local clock 2 plans are alive for some hours: the plan
// of the UTC day, and the plan of the day before, which a carrier reads
// until its own day begins. A roster has 1 day, the day of its carrier.
// So each plan has the workforce through a DayStaff: the rosters of the
// carriers that are in the plan's day, and for another carrier the answer
// of a world with no roster for it, as the plan has for a carrier that
// another machine staffs. The plan of a day then does not staff a duty
// from a roster that is still in the day before, and the plan of the day
// before does not change a roster that has left it.

// DayStaff is the workforce as the plan of 1 day has it.
type DayStaff struct {
	w, none *Workforce
	in      func(carrier string) bool
}

// ForDay gives the workforce to the plan of 1 day. in says a carrier is in
// that day now.
func (w *Workforce) ForDay(in func(carrier string) bool) *DayStaff {
	return &DayStaff{w: w, none: New(w.m, w.day, func(string) bool { return false }), in: in}
}

// of is the workforce that answers for a carrier: the world's, or the one
// with no roster.
func (d *DayStaff) of(carrier string) *Workforce {
	if d.in(d.w.seller(carrier)) {
		return d.w
	}
	return d.none
}

// seller is the carrier whose day decides for a roster's carrier.
func (w *Workforce) seller(carrier string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.dayCarrier(carrier)
}

func (d *DayStaff) Assign(r dayplan.DutyRef) (bool, string)   { return d.of(r.Carrier).Assign(r) }
func (d *DayStaff) Check(r dayplan.DutyRef) crew.Verdict      { return d.of(r.Carrier).Check(r) }
func (d *DayStaff) Reserve(r dayplan.DutyRef, at string) bool { return d.of(r.Carrier).Reserve(r, at) }
func (d *DayStaff) Rewind(r dayplan.DutyRef, keep int)        { d.of(r.Carrier).Rewind(r, keep) }
func (d *DayStaff) Position(r dayplan.DutyRef, base string) bool {
	return d.of(r.Carrier).Position(r, base)
}
func (d *DayStaff) WhyNoRelief(r dayplan.DutyRef) string { return d.of(r.Carrier).WhyNoRelief(r) }
func (d *DayStaff) Base(carrier, tail, station string) bool {
	return d.of(carrier).Base(carrier, tail, station)
}
func (d *DayStaff) BaseFor(carrier, tail, station string) string {
	return d.of(carrier).BaseFor(carrier, tail, station)
}
func (d *DayStaff) Ferry(r dayplan.DutyRef, base string) bool { return d.of(r.Carrier).Ferry(r, base) }
func (d *DayStaff) Unassign(r dayplan.DutyRef)                { d.of(r.Carrier).Unassign(r) }
func (d *DayStaff) Could(r dayplan.DutyRef) crew.Verdict      { return d.of(r.Carrier).Could(r) }
func (d *DayStaff) Flown(r dayplan.DutyRef)                   { d.of(r.Carrier).Flown(r) }

// CrewAt is where the crew of a duty was when the day began (Workforce.CrewAt).
func (d *DayStaff) CrewAt(r dayplan.DutyRef) string { return d.of(r.Carrier).CrewAt(r) }

// Staffed is the plan's word that it has staffed its day: the rosters of
// the carriers that are in that day look 1 day on (Workforce.Staffed).
func (d *DayStaff) Staffed() { d.w.StaffedFor(d.in) }

// PartOpen says a duty has members who can fly it and a position with
// none (Workforce.PartOpen).
func (d *DayStaff) PartOpen(r dayplan.DutyRef) bool { return d.of(r.Carrier).PartOpen(r) }
