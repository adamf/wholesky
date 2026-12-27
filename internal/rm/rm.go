// Package rm is what each carrier's revenue management remembers of its
// own flights, and the class limits it sets from that.
//
// A flight leaves once in each of the world's days. For each departure
// the carrier keeps, by time frame of the booking window, which class
// was the lowest on sale, for how long, and what was sold meanwhile. The
// record and the forecast taken from it are jetway's
// (inventory.History). This package keeps one record for each flight's
// cabin, says which time frame a booking falls in, and writes the
// records to a file so a restart does not forget them.
//
// It also keeps, for each cabin, who came: of the bookings a departure
// held, how many passengers showed up (inventory.Shows). From that and
// from what a denied boarding and an empty seat cost, the carrier sets
// how many bookings the cabin may hold: its authorised capacity, at or
// over its seats.
//
// It keeps the same record for each whole trip of a carrier's main
// cabin, over 1 leg or over 2 (trips.go), and runs the network programme
// that prices each leg from those records. An analyst's own numbers for
// a flight, a market or every flight are a plan's rules (rules.go).
//
// The carrier sees what an airline sees: its own bookings and its own
// controls. It does not see the travellers who looked and did not buy.
// The time a class was on sale within a frame is counted in the
// travellers who looked, because the booking window has no clock finer
// than a day. Only the shares are kept, never the counts.
package rm

import (
	"bufio"
	"compress/gzip"
	"encoding/gob"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/adamf/jetway/pkg/inventory"
)

// frameFrom is the fewest days before departure in each time frame of
// the booking window, earliest frame first. The frames are the 16 of the
// Passenger Origin Destination Simulator (63, 56, 49, 42, 35, 31, 28, 24,
// 21, 17, 14, 10, 7, 5, 3 and 1 days out), with two boundaries moved to
// 30 and 24 so that every advance purchase day of the tariff (30, 21,
// 14, 7 and 3) begins a frame. A class is then on sale for a whole frame
// or for none of it. The first frame is everything booked 63 days out or
// earlier, and the last is the day of departure.
var frameFrom = []int{63, 56, 49, 42, 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1, 0}

// Frames is how many time frames the booking window has.
const Frames = 16

// FrameOf is the time frame a booking made lead days before departure
// falls in.
func FrameOf(lead int) int {
	for i, from := range frameFrom {
		if lead >= from {
			return i
		}
	}
	return len(frameFrom) - 1
}

// FrameFrom is the fewest days before departure in a frame of the booking
// window.
func FrameFrom(frame int) int {
	if frame < 0 || frame >= len(frameFrom) {
		return 0
	}
	return frameFrom[frame]
}

// Warm is how many departures a flight flies on the tariff's fixed limits
// before its own record sets them. A week of departures. An estimate.
const Warm = 7

// Spread is the variance of a flight's demand over its mean: a Poisson
// stream's and a half, because parties travel together and days differ.
// It is the square of the 1.25 the fixed forecast used.
const Spread = 1.5625

// Over is the most a cabin is overbooked, as a share of its seats. A
// record that says more is not believed that far.
const Over = 0.20

// DeniedCost is what a carrier counts a denied boarding to cost it when
// it sets a cabin's limit, in units of what an empty seat costs it, which
// is the cabin's average fare. It is 2, because the carrier offers a
// volunteer twice the fare, and that is also what the law's first tier
// gives a passenger turned away (14 CFR 250.5). See docs/business.md.
const DeniedCost = 2.0

// Overbooks reports whether a carrier overbooks. Most do. JetBlue has
// always said it does not, and Southwest stopped in May 2017. The
// Government Accountability Office found 2 such airlines among the 7
// whose documents it read (GAO-20-191).
func Overbooks(carrier string) bool {
	switch strings.ToUpper(carrier) {
	case "B6", "WN":
		return false
	}
	return true
}

// Cabin is one flight's cabin: its record, and a lock, because the day's
// selling asks while the next day's is being written.
type Cabin struct {
	mu sync.Mutex
	h  *inventory.History
	// shows is who came, and limit the bookings the cabin was authorised
	// when its booking window was last sold, for a cabin of limitSeats
	// seats. Zero is no limit set.
	shows      inventory.Shows
	limit      int
	limitSeats int
	// most is the most bookings that a time frame of the booking window
	// last sold was authorised: the limit at departure, or more in a
	// frame from which bookings are still cancelled (Profile). Zero is
	// the limit.
	most int
	// last is the last departure's bookings by time frame and class.
	last [][]int
	// gone is the cabin's record of the bookings that were cancelled
	// before departure.
	gone cancels
}

// cancels is a cabin's record of cancellations over its past
// departures, by time frame. For each frame it holds the bookings that
// the cabin held when the frame began, how many of those were cancelled
// before departure, and the bookings that were cancelled in the frame.
// The record is weighed down at each departure, as the record of who
// came is.
type cancels struct {
	n                 int
	weight            float64
	held, lost, taken [Frames]float64
}

// Memory is every flight's record.
type Memory struct {
	// Method is how the records are read. The zero value is fare
	// adjustment.
	Method inventory.Method
	// Departures is how many departures a forecast remembers. Zero is 26.
	Departures float64

	mu     sync.RWMutex
	cabins map[string]*Cabin
	// trips is the record of each whole trip (trips.go), by TripKey.
	trips map[string]*Cabin
	// methods is how a carrier reads its records, where it is not Method.
	methods map[string]inventory.Method
	day     int64
	dated   bool
	// kind is the kind of day in force: see kind.go.
	kind string
}

// Day is the last day of the world whose booking windows the records
// hold; ok is false when no day has been named.
func (m *Memory) Day() (day int64, ok bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.day, m.dated
}

// SetDay names the day whose booking windows the records now hold.
func (m *Memory) SetDay(day int64) {
	m.mu.Lock()
	m.day, m.dated = day, true
	m.mu.Unlock()
}

// New makes an empty memory.
func New() *Memory { return &Memory{cabins: map[string]*Cabin{}, trips: map[string]*Cabin{}} }

// Key names a flight's cabin: the carrier, the flight number, where it
// boards and the compartment.
func Key(carrier, number, board, compartment string) string {
	return carrier + "/" + strings.TrimLeft(number, "0") + "/" + board + "/" + compartment
}

// Cabin is the record of a flight's cabin, made empty if there is none.
// classes are the cabin's booking classes, highest fare first; a record
// kept for other classes is started again.
func (m *Memory) Cabin(key string, classes []string) *Cabin {
	m.mu.RLock()
	key = m.keyed(key)
	c := m.cabins[key]
	m.mu.RUnlock()
	if c != nil && same(c.h.Classes, classes) {
		return c
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	old := m.cabins[key]
	if old != nil && same(old.h.Classes, classes) {
		return old
	}
	c = &Cabin{h: inventory.NewHistory(classes, Frames)}
	if old != nil {
		// The classes changed and the booking record starts again. Who
		// came does not depend on the classes, and is kept.
		old.mu.Lock()
		c.shows, c.limit, c.limitSeats, c.most, c.gone = old.shows, old.limit, old.limitSeats, old.most, old.gone
		old.mu.Unlock()
	}
	c.shows.Memory = m.Departures
	m.dress(c.h, key)
	m.cabins[key] = c
	return c
}

// Peek is the record of a flight's cabin, or nil.
func (m *Memory) Peek(key string) *Cabin {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cabins[m.keyed(key)]
}

// Len is how many cabins have a record.
func (m *Memory) Len() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.cabins)
}

// dress sets how a record is read. Each flight forgets a strategy it no
// longer uses after its own number of departures, so the carrier's
// flights do not all try their closed classes again on one day.
func (m *Memory) dress(h *inventory.History, key string) {
	h.Method, h.Memory, h.Spread, h.Complete = m.Method, m.Departures, Spread, true
	if method, set := m.methods[carrierOf(key)]; set {
		h.Method = method
	}
	salt := fnv.New64a()
	salt.Write([]byte(key))
	h.Salt = salt.Sum64()
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Departures is how many departures the cabin's record holds.
func (c *Cabin) Departures() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.Departures()
}

// Learned reports whether the cabin's own record sets its limits yet.
func (c *Cabin) Learned() bool { return c.Departures() >= Warm }

// Classes are the cabin's booking classes, highest fare first.
func (c *Cabin) Classes() []string { return c.h.Classes }

// Show adds a departure to the record of who came: the confirmed
// bookings the cabin held when the flight closed, and how many of them
// did not fly because the passenger did not come.
func (c *Cabin) Show(booked, noShows int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shows.Record(booked, noShows)
}

// Shown is how many departures the cabin's record of who came holds.
func (c *Cabin) Shown() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.shows.Departures()
}

// ShowRate is the cabin's show-up rate: its mean, and its deviation from
// one departure to the next. The deviation is never under that of a cabin
// of seats independent passengers, sqrt(p*(1-p)/seats), which is the
// least a real cabin has. ok is false until the record holds Warm
// departures.
func (c *Cabin) ShowRate(seats int) (mean, deviation float64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.shows.Departures() < Warm {
		return 0, 0, false
	}
	mean, deviation, ok = c.shows.Rate()
	if !ok || seats <= 0 {
		return mean, deviation, ok
	}
	if least := math.Sqrt(mean * (1 - mean) / float64(seats)); deviation < least {
		deviation = least
	}
	return mean, deviation, true
}

// Cancelled adds a departure to the record of cancellations. For each
// time frame, held is the bookings that the cabin held when the frame
// began, lost is how many of those were cancelled before departure, and
// taken is the bookings that were cancelled in the frame.
func (c *Cabin) Cancelled(held, lost, taken [Frames]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	memory := c.shows.Memory
	if memory <= 0 {
		memory = 26
	}
	keep := 1 - 2/(memory+1)
	g := &c.gone
	g.weight = g.weight*keep + 1
	g.n++
	for f := 0; f < Frames; f++ {
		g.held[f] = g.held[f]*keep + float64(max(held[f], 0))
		g.lost[f] = g.lost[f]*keep + float64(min(max(lost[f], 0), max(held[f], 0)))
		g.taken[f] = g.taken[f]*keep + float64(max(taken[f], 0))
	}
}

// Cancellations is the cabin's record of cancellations: for each time
// frame, the bookings that are cancelled in it at a departure, as the
// record weighs its departures.
func (c *Cabin) Cancellations() []float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]float64, Frames)
	if c.gone.weight > 0 {
		for f := range out {
			out[f] = c.gone.taken[f] / c.gone.weight
		}
	}
	return out
}

// Staying is the share of the bookings that the cabin holds when a time
// frame begins that it still holds at departure, from its record of
// cancellations. A frame at whose start the record holds no booking has
// 1. ok is false until the record holds Warm departures.
func (c *Cabin) Staying(frame int) (share float64, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.staying(frame), c.gone.n >= Warm
}

func (c *Cabin) staying(frame int) float64 {
	if frame < 0 || frame >= Frames || c.gone.held[frame] <= 0 {
		return 1
	}
	return 1 - c.gone.lost[frame]/c.gone.held[frame]
}

// Profile is the bookings that a cabin of seats may hold in each time
// frame, given the bookings that it may hold at departure. Some of the
// bookings that the cabin holds in a frame are cancelled before
// departure. The cabin may therefore hold more of them in the frame:
// the limit at departure over the share that stays. It is the
// overbooking profile of an airline. A limit is rounded down, and no
// limit is more than Over above the seats. Until the record of
// cancellations holds Warm departures, each frame has the limit at
// departure.
//
// at says which frame limit is the limit of: Frames for the limit at
// departure, or a frame for a limit that was set for that frame.
func (c *Cabin) Profile(seats, limit, at int) (out [Frames]int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	most := max(limit, seats+int(float64(seats)*Over))
	base := c.staying(at)
	for f := range out {
		out[f] = limit
		if c.gone.n < Warm || f == at {
			continue
		}
		stay := c.staying(f)
		if stay <= 0 {
			out[f] = most
			continue
		}
		out[f] = min(max(int(float64(limit)*base/stay+1e-9), limit), most)
	}
	return out
}

// Authorize sets how many bookings the cabin may hold for the booking
// window now to be sold, and returns it. The limit is the one with the
// least expected cost of denied boardings and empty seats together
// (inventory.CostBased), given what one of each costs the carrier and
// the cabin's own show-up rate. A cabin with no record of who came, or
// with a cost of nothing for an empty seat, is authorised its seats.
// slack is seats the carrier counts on elsewhere for passengers this
// cabin cannot seat: the seats it expects empty in the cabin in front.
func (c *Cabin) Authorize(seats, slack int, deniedCost, spoiledCost float64) int {
	limit := seats
	if mean, deviation, ok := c.ShowRate(seats); ok && deniedCost > 0 && spoiledCost > 0 {
		limit = inventory.CostBased(seats+max(slack, 0), mean, deviation, deniedCost, spoiledCost) - max(slack, 0)
		limit = min(max(limit, seats), seats+int(float64(seats)*Over))
	}
	c.mu.Lock()
	c.limit, c.limitSeats = limit, seats
	c.mu.Unlock()
	return limit
}

// Optimal is the limit Authorize would set, and sets nothing: what the
// record of who came gives, before an analyst leans on it.
func (c *Cabin) Optimal(seats, slack int, deniedCost, spoiledCost float64) int {
	limit := seats
	if mean, deviation, ok := c.ShowRate(seats); ok && deniedCost > 0 && spoiledCost > 0 {
		limit = inventory.CostBased(seats+max(slack, 0), mean, deviation, deniedCost, spoiledCost) - max(slack, 0)
		limit = min(max(limit, seats), seats+int(float64(seats)*Over))
	}
	return limit
}

// SetLimit sets how many bookings a cabin of seats may hold for the
// booking window now to be sold: Authorize's answer with an analyst's
// strategy applied.
func (c *Cabin) SetLimit(seats, limit int) {
	c.mu.Lock()
	c.limit, c.limitSeats, c.most = max(limit, seats), seats, 0
	c.mu.Unlock()
}

// SetMost sets the most bookings that a time frame of the booking window
// now to be sold may hold. It is for the limit that SetLimit set: a
// carrier that counts the bookings that will be cancelled lets an
// earlier frame hold more than the limit at departure.
func (c *Cabin) SetMost(most int) {
	c.mu.Lock()
	c.most = most
	c.mu.Unlock()
}

// Most is the most bookings that a cabin of seats was authorised in a
// time frame when its booking window was last sold. It is the limit
// where no frame had more. A cabin may hold as many at departure and be
// as its carrier meant: the bookings of an earlier frame that the record
// expected to be cancelled were not.
func (c *Cabin) Most(seats int) int {
	limit := c.Limit(seats)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limitSeats != seats {
		return limit
	}
	return max(limit, c.most)
}

// Curve is the cabin's record of bookings: for each time frame, the
// seats booked in each class at a departure.
func (c *Cabin) Curve() [][]float64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.Curve()
}

// Booked is the bookings that the cabin's record has at a departure, as
// the record weighs its departures: the sum of its curve over the time
// frames and the classes.
func (c *Cabin) Booked() float64 {
	total := 0.0
	for _, frame := range c.Curve() {
		for _, n := range frame {
			total += n
		}
	}
	return total
}

// Sold keeps the bookings of the cabin's last departure by time frame
// and class, and Last gives them back. They are not in the saved record.
func (c *Cabin) Sold(book [Frames][]int) {
	last := make([][]int, Frames)
	for f := range last {
		last[f] = append([]int(nil), book[f]...)
	}
	c.mu.Lock()
	c.last = last
	c.mu.Unlock()
}

// Last is the bookings of the cabin's last departure by time frame and
// class, or nil when this run has sold none.
func (c *Cabin) Last() [][]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.last
}

// Limit is the bookings a cabin of seats seats was authorised when its
// booking window was last sold. A cabin with no limit set, or one set
// for another number of seats, has its seats: a smaller aircraft on the
// day is not sold past its own.
func (c *Cabin) Limit(seats int) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.limit <= 0 || c.limitSeats != seats {
		return seats
	}
	return c.limit
}

// Begin starts the record of a departure, or of a part of one.
func (c *Cabin) Begin() *inventory.Log {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.Begin()
}

// Record adds a departure's booking window to the record.
func (c *Cabin) Record(l *inventory.Log) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.h.Record(l)
}

// Controls is how to sell each class from a time frame on, highest class
// first: what a sale is worth, the seats to hold back from it, and
// whether to sell it at all. share is the part of the frame still to
// come.
func (c *Cabin) Controls(frame int, share float64, fare func(class string) float64) []inventory.Control {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.Controls(frame, share, fare)
}

// ControlsUnder is Controls with an analyst's influence on the
// forecast: another reading of the record, or a class's demand
// multiplied.
func (c *Cabin) ControlsUnder(in inventory.Influence, frame int, share float64, fare func(class string) float64) []inventory.Control {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.ControlsUnder(in, frame, share, fare)
}

// ToCome is the demand still to come from a time frame on, by class.
func (c *Cabin) ToCome(frame int, share float64, fare func(class string) float64) []inventory.ClassDemand {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.ToCome(frame, share, fare)
}

// ToComeUnder is ToCome with an analyst's influence on the forecast.
func (c *Cabin) ToComeUnder(in inventory.Influence, frame int, share float64, fare func(class string) float64) []inventory.ClassDemand {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.ToComeUnder(in, frame, share, fare)
}

// ProtectionUnder is the demand still to come from a time frame on, in order
// of what it is worth: how many seats to hold back from a request of
// any value.
func (c *Cabin) ProtectionUnder(in inventory.Influence, frame int, share float64, fare func(class string) float64) *inventory.Protection {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.ProtectionUnder(in, frame, share, fare)
}

// ByFrame is the forecast frame by frame: by time frame and class, the
// demand that opening the class adds and what a unit of it is worth.
func (c *Cabin) ByFrame(in inventory.Influence, fare func(class string) float64) (demand, value [][]float64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.h.ByFrame(in, fare)
}

// Save writes every record to a file, whole, beside its old copy until
// the new one is complete. A record is written by its place in the maps,
// which has its kind of day (kind.go): the file has the records of each
// kind, whatever kind is in force.
func (m *Memory) Save(path string) error {
	m.mu.RLock()
	cabins := make(map[string]*Cabin, len(m.cabins))
	keys := make([]string, 0, len(m.cabins))
	for k, c := range m.cabins {
		keys = append(keys, k)
		cabins[k] = c
	}
	whole := make(map[string]*Cabin, len(m.trips))
	trips := make([]string, 0, len(m.trips))
	for k, c := range m.trips {
		trips = append(trips, k)
		whole[k] = c
	}
	m.mu.RUnlock()
	sort.Strings(keys)
	sort.Strings(trips)
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) //nolint:errcheck
	bw := bufio.NewWriter(tmp)
	zw := gzip.NewWriter(bw)
	enc := gob.NewEncoder(zw)
	day, dated := m.Day()
	if err := enc.Encode(header{Cabins: len(keys), Day: day, Dated: dated, Trips: len(trips)}); err != nil {
		return err
	}
	for _, k := range keys {
		c := cabins[k]
		c.mu.Lock()
		b, err := c.h.MarshalBinary()
		sh, _ := c.shows.MarshalBinary()
		limit, limitSeats, most := c.limit, c.limitSeats, c.most
		var gone *savedCancels
		if g := c.gone; g.n > 0 {
			gone = &savedCancels{N: g.n, Weight: g.weight, Held: g.held, Lost: g.lost, Taken: g.taken}
		}
		c.mu.Unlock()
		if err != nil {
			return err
		}
		if err := enc.Encode(saved{Key: k, Record: b, Shows: sh, Limit: limit, LimitSeats: limitSeats, Most: most, Cancels: gone}); err != nil {
			return err
		}
	}
	for _, k := range trips {
		c := whole[k]
		c.mu.Lock()
		b, err := c.h.MarshalBinary()
		c.mu.Unlock()
		if err != nil {
			return err
		}
		if err := enc.Encode(saved{Key: k, Record: b}); err != nil {
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := bw.Flush(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

type header struct {
	Cabins int
	Day    int64
	Dated  bool
	// Trips is how many whole-trip records follow the cabins. A file
	// written before they were kept has none.
	Trips int
}

type saved struct {
	Key    string
	Record []byte
	// Shows is the record of who came, and Limit the authorised capacity
	// in force for a cabin of LimitSeats seats. A file written before
	// they were kept has none of them.
	Shows      []byte
	Limit      int
	LimitSeats int
	// Most is the most that a time frame was authorised, where that is
	// over Limit. A file written before it was kept has none.
	Most int `json:",omitempty"`
	// Cancels is the record of cancellations. A file written before it
	// was kept has none.
	Cancels *savedCancels
}

// savedCancels is a cabin's record of cancellations as a file holds it.
type savedCancels struct {
	N                 int
	Weight            float64
	Held, Lost, Taken [Frames]float64
}

// Load reads the records Save wrote. A file that is not there is an
// empty memory.
func (m *Memory) Load(path string) error {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck
	zr, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return err
	}
	dec := gob.NewDecoder(zr)
	var head header
	if err := dec.Decode(&head); err != nil {
		return err
	}
	cabins := map[string]*Cabin{}
	for i := 0; i < head.Cabins; i++ {
		var s saved
		if err := dec.Decode(&s); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		// Until 27 December 2026 a file that was written with a kind of
		// day in force had the count of the cabins in its head, no
		// cabin's record, and then the trips. Such a file is not read:
		// its trips are not cabins.
		if i := strings.IndexAny(s.Key, "|/"); i >= 0 && s.Key[i] == '|' {
			return fmt.Errorf("rm: %s: a trip's record among the cabins: the file was written without the cabins' records", s.Key)
		}
		h := &inventory.History{}
		if err := h.UnmarshalBinary(s.Record); err != nil {
			return fmt.Errorf("rm: %s: %w", s.Key, err)
		}
		if h.Frames != Frames {
			continue // a record cut into other frames is not this world's
		}
		m.dress(h, s.Key)
		c := &Cabin{h: h, limit: s.Limit, limitSeats: s.LimitSeats, most: s.Most}
		c.shows.Memory = m.Departures
		if len(s.Shows) > 0 {
			if err := c.shows.UnmarshalBinary(s.Shows); err != nil {
				return fmt.Errorf("rm: %s: %w", s.Key, err)
			}
		}
		if g := s.Cancels; g != nil {
			c.gone = cancels{n: g.N, weight: g.Weight, held: g.Held, lost: g.Lost, taken: g.Taken}
		}
		cabins[s.Key] = c
	}
	trips := map[string]*Cabin{}
	for i := 0; i < head.Trips; i++ {
		var s saved
		if err := dec.Decode(&s); err == io.EOF {
			break
		} else if err != nil {
			return err
		}
		h := &inventory.History{}
		if err := h.UnmarshalBinary(s.Record); err != nil {
			return fmt.Errorf("rm: %s: %w", s.Key, err)
		}
		if h.Frames != Frames {
			continue
		}
		m.dress(h, s.Key)
		trips[s.Key] = &Cabin{h: h}
	}
	m.mu.Lock()
	m.cabins, m.trips, m.day, m.dated = cabins, trips, head.Day, head.Dated
	m.mu.Unlock()
	return nil
}

// CopyOf is a memory that holds a copy of one carrier's records: each
// flight's cabin with who came, its cancellations and its limit, and
// each whole trip. It
// reads them as m does. What is added to the copy is not added to m, so
// a trial sells days that a carrier learns from into a copy, and the
// carrier's own records stay as they are.
func (m *Memory) CopyOf(carrier string) (*Memory, error) {
	carrier = strings.ToUpper(carrier)
	out := New()
	out.Method, out.Departures = m.Method, m.Departures
	m.mu.RLock()
	defer m.mu.RUnlock()
	out.day, out.dated, out.kind = m.day, m.dated, m.kind
	if method, set := m.methods[carrier]; set {
		out.methods = map[string]inventory.Method{carrier: method}
	}
	for key, c := range m.cabins {
		if !strings.HasPrefix(key, carrier+"/") {
			continue
		}
		twin, err := c.twin()
		if err != nil {
			return nil, fmt.Errorf("rm: %s: %w", key, err)
		}
		out.dress(twin.h, key)
		out.cabins[key] = twin
	}
	for key, c := range m.trips {
		if !strings.HasPrefix(key, carrier+"|") {
			continue
		}
		twin, err := c.twin()
		if err != nil {
			return nil, fmt.Errorf("rm: %s: %w", key, err)
		}
		out.dress(twin.h, key)
		out.trips[key] = twin
	}
	return out, nil
}

// twin is a copy of the cabin that shares nothing with it. The record is
// copied through the form that a file holds, which is every number of
// it.
func (c *Cabin) twin() (*Cabin, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	b, err := c.h.MarshalBinary()
	if err != nil {
		return nil, err
	}
	h := &inventory.History{}
	if err := h.UnmarshalBinary(b); err != nil {
		return nil, err
	}
	out := &Cabin{h: h, shows: c.shows, limit: c.limit, limitSeats: c.limitSeats, most: c.most, gone: c.gone}
	if c.last != nil {
		out.last = make([][]int, len(c.last))
		for f := range c.last {
			out.last[f] = append([]int(nil), c.last[f]...)
		}
	}
	return out, nil
}

// SetMethod changes how one carrier reads its flights' records, from now
// on. The records themselves are kept: each holds what any method needs.
func (m *Memory) SetMethod(carrier string, method inventory.Method) {
	carrier = strings.ToUpper(carrier)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.methods == nil {
		m.methods = map[string]inventory.Method{}
	}
	m.methods[carrier] = method
	for key, c := range m.cabins {
		if strings.HasPrefix(key, carrier+"/") {
			c.mu.Lock()
			c.h.SetMethod(method)
			c.mu.Unlock()
		}
	}
	for key, c := range m.trips {
		if strings.HasPrefix(key, carrier+"|") {
			c.mu.Lock()
			c.h.SetMethod(method)
			c.mu.Unlock()
		}
	}
}

// MethodOf is how a carrier reads its records.
func (m *Memory) MethodOf(carrier string) inventory.Method {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if method, ok := m.methods[strings.ToUpper(carrier)]; ok {
		return method
	}
	return m.Method
}
