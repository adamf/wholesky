package host

import (
	"context"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/dcs"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// dividedCabins is the cabins of each leg whose divider a seat moved, for
// the day. The inventory asks it before the schedule (capacity), and the
// departure control asks it for the type of a flight that it opens.
type dividedCabins struct {
	mu   sync.Mutex
	by   map[string]map[string]int
	rows map[string]int
}

func (d *dividedCabins) get(cr, flightNum, board string) (map[string]int, int, bool) {
	if d == nil {
		return nil, 0, false
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	k := overrideKey(cr, flightNum, board)
	comps, ok := d.by[k]
	return maps.Clone(comps), d.rows[k], ok
}

func (d *dividedCabins) set(cr, flightNum, board string, comps map[string]int, rows int) {
	d.mu.Lock()
	k := overrideKey(cr, flightNum, board)
	d.by[k], d.rows[k] = maps.Clone(comps), rows
	d.mu.Unlock()
}

func (d *dividedCabins) clear(cr, flightNum, board string) {
	if d == nil {
		return
	}
	d.mu.Lock()
	k := overrideKey(cr, flightNum, board)
	delete(d.by, k)
	delete(d.rows, k)
	d.mu.Unlock()
}

// dividerType names the aircraft type of the departure control that has
// the cabins of a type with its divider behind some rows: "319/8". The
// departure control has 1 layout for each type, so each place of a
// divider is a type of its fleet (groundFleet). typeOf gives the type of
// the schedule again.
func dividerType(code string, rows int) string { return fmt.Sprintf("%s/%d", code, rows) }

func typeOf(code string) string {
	if i := strings.IndexByte(code, '/'); i >= 0 {
		return code[:i]
	}
	return code
}

// DividerView is the movable divider of 1 departure as a seat reads it.
type DividerView struct {
	// Row is the rows in front of the divider now, and Most the most that
	// the layout of the aircraft allows: a row from 0 to Most can be
	// asked.
	Row  int `json:"row"`
	Most int `json:"most"`
	// Front and Behind are the 2 cabins that it parts. SoldOfARow seats of
	// a row of RowSeats are sold in front of it.
	Front      string `json:"front"`
	Behind     string `json:"behind"`
	SoldOfARow int    `json:"sold_of_a_row"`
	RowSeats   int    `json:"row_seats"`
	// Seats is the seats of each of the 2 cabins now, and Sold what each
	// has sold.
	Seats map[string]int `json:"seats"`
	Sold  map[string]int `json:"sold"`
	// held is the bookings that a hold lets each cabin take.
	held map[string]int
}

// CabinsToday is the cabins of a leg whose divider was moved today, and
// false for a leg that has the cabins of its schedule.
func (t *Tenant) CabinsToday(f world.Flight) (map[string]int, bool) {
	comps, _, ok := t.divided.get(f.Carrier, f.Number, f.From)
	return comps, ok
}

// dividing reads the divider of a departure and the layout that it is of.
// ok is false for an aircraft with no movable divider, for an aircraft
// that was substituted, and for a flight whose 2 cabins are not those of a
// place of the divider. The caller holds the doors, or reads only.
func (t *Tenant) dividing(f world.Flight, day time.Time) (v DividerView, l cabins.Layout, ok bool) {
	if t.Inventory == nil || f.Cabins == "" || (t.overrides != nil && t.overrides.get(f.Carrier, f.Number, f.From) != "") {
		return v, l, false
	}
	l, found := cabins.At(f.Carrier, f.Equipment)
	if !found || l.Divider == nil || l.Divider.Sold <= 0 || l.Divider.Row <= 0 {
		return v, l, false
	}
	now, open := t.Inventory.Departure(f.Carrier, f.Number, strings.ToUpper(day.Format("02Jan")), f.From)
	if !open {
		return v, l, false
	}
	d := l.Divider
	v = DividerView{Most: d.Most, Front: cabins.Business, Behind: cabins.Main, SoldOfARow: d.Sold, RowSeats: d.Row, Seats: map[string]int{}, Sold: map[string]int{}, held: map[string]int{}}
	if v.Most <= 0 {
		v.Most = d.Seats / d.Row
	}
	for _, c := range now {
		if c.Compartment == v.Front || c.Compartment == v.Behind {
			v.Seats[c.Compartment], v.Sold[c.Compartment] = c.Seats, c.Sold
			if c.LimitHeld {
				v.held[c.Compartment] = c.Limit
			}
		}
	}
	v.Row = v.Seats[v.Front] / d.Sold
	at, fits := l.Divide(v.Row)
	if !fits || at.Seats[v.Front] != v.Seats[v.Front] || at.Seats[v.Behind] != v.Seats[v.Behind] {
		return v, l, false
	}
	return v, l, true
}

// Divider is the movable divider of a departure, and false for a flight
// that has none.
func (t *Tenant) Divider(f world.Flight, day time.Time) (DividerView, bool) {
	t.doors.RLock()
	defer t.doors.RUnlock()
	v, _, ok := t.dividing(f, day)
	return v, ok
}

// MoveDivider puts the divider of a departure behind another row. The
// cabin in front and the cabin behind change their seats in 1 step, under
// the doors: no request is decided between the 2. The bookings stay, so
// the count of each cabin after the move is the count before it. The
// machine of the cabin refuses a row outside the layout, the row of now,
// and a row that leaves a cabin with more seats sold than it has
// (laws.Dividing). The move is for the day of the flight.
//
// The airport then has the same cabins: the departure control takes the
// type of the aircraft with its divider at that row, and seats again each
// passenger whom it has accepted.
func (t *Tenant) MoveDivider(ctx context.Context, f world.Flight, day time.Time, rows int) (was, is DividerView, err error) {
	t.doors.Lock()
	was, l, ok := t.dividing(f, day)
	check := laws.Dividing{Flight: f.Carrier + f.Number, Board: f.From, Movable: ok, Rows: rows, Now: was.Row, Most: was.Most,
		PerRow: was.SoldOfARow, Across: was.RowSeats, Front: cabins.Business, Behind: cabins.Main,
		SoldFront: was.Sold[cabins.Business], SoldBehind: was.Sold[cabins.Main], HeldFront: was.held[cabins.Business], HeldBehind: was.held[cabins.Main]}
	next, fits := l.Divide(rows)
	if ok && fits {
		check.SeatsBehind = next.Seats[cabins.Main]
	}
	if err := check.Check(); err != nil {
		t.doors.Unlock()
		return was, was, err
	}
	wire := strings.ToUpper(day.Format("02Jan"))
	comps := map[string]int{}
	now, _ := t.Inventory.Departure(f.Carrier, f.Number, wire, f.From)
	for _, c := range now {
		comps[c.Compartment] = c.Seats
	}
	delete(comps, cabins.Business)
	delete(comps, cabins.Main)
	for _, c := range []string{cabins.Business, cabins.Main} {
		if n := next.Seats[c]; n > 0 {
			comps[c] = n
		}
	}
	t.divided.set(f.Carrier, f.Number, f.From, comps, rows)
	is, _, _ = t.dividing(f, day)
	t.doors.Unlock()
	// The airport, when it has the flight: a flight that it opens later
	// asks for its type (Station.Equipment).
	key := flightKey(f, day)
	if fl, err := t.DCS.Flight(key); err == nil && fl.State != dcs.StateClosed {
		if _, err := t.DCS.ChangeEquipment(ctx, key, dcs.Equipment{Type: dividerType(f.Equipment, rows), Dest: f.To}); err != nil {
			t.log.Warn("the airport did not take the divider", "flight", key.Flight, "board", key.Board, "err", err)
		}
	}
	t.Touch(f.Number, f.From)
	return was, is, nil
}
