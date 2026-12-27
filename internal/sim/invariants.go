package sim

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"

	"github.com/adamf/wholesky/internal/host"
)

// Oversold is a cabin holding more confirmed seats than it may: more
// than its seats, and more than the bookings its carrier authorised when
// the carrier overbooks it.
type Oversold struct {
	Carrier, Flight, Date, Board, Compartment string
	Seats, Sold                               int
	Authorized                                int `json:",omitempty"`
}

// Invariants is what a running world reports about the laws it must obey,
// so a deployment can be checked from outside while it flies. Cabins and
// Sold are the population the check ran over; Oversold is empty when the
// law holds. The in-process suite in invariants_test.go covers the laws
// that need the wire stopped (message conservation, interline
// convergence); this is the one that can be asked of a live sky.
type Invariants struct {
	Shards   int        `json:"shards"`
	Cabins   int        `json:"cabins"`
	Sold     int        `json:"sold"`
	Oversold []Oversold `json:"oversold"`
	// Downgauged counts cabins holding more than the aircraft that took the
	// flight today has: an aircraft substitution, not an oversell, and the
	// agents' queue knows.
	Downgauged int `json:"downgauged,omitempty"`
	// Overbooked counts cabins holding more bookings than seats and no
	// more than their carrier authorised: overbooking, which the carrier
	// meant, and the airport resolves.
	Overbooked int `json:"overbooked,omitempty"`
	// NotCancelled counts the cabins of Overbooked that hold more than
	// their limit at departure, and no more than a time frame of their
	// booking window was authorised. The carrier let that frame hold the
	// bookings that it expected to be cancelled, and they were not.
	NotCancelled int `json:"not_cancelled,omitempty"`
}

// OK is whether every law held.
func (v Invariants) OK() bool { return len(v.Oversold) == 0 }

// Merge folds another shard's report into this one.
func (v *Invariants) Merge(o Invariants) {
	v.Shards += o.Shards
	v.Cabins += o.Cabins
	v.Sold += o.Sold
	v.Downgauged += o.Downgauged
	v.Overbooked += o.Overbooked
	v.NotCancelled += o.NotCancelled
	v.Oversold = append(v.Oversold, o.Oversold...)
}

// What a cabin that holds more bookings than seats is.
const (
	oversold     = iota // more than the carrier authorised at any time
	overbooked          // no more than its limit at departure
	notCancelled        // over that limit, and no more than a time frame was authorised
)

// overTheSeats says what a cabin with sold bookings over its seats is.
// authorized is its limit at departure. most is the most that a time
// frame of its booking window was authorised, or 0 where the carrier
// keeps none: a carrier that counts the bookings that will be cancelled
// lets an earlier frame hold more than the limit at departure, and when
// those bookings are not cancelled the cabin ends over that limit. A
// cabin at its limit, or at that most, is as the carrier meant.
func overTheSeats(sold, authorized, most int) int {
	switch {
	case sold <= authorized:
		return overbooked
	case sold <= most:
		return notCancelled
	}
	return oversold
}

// checkInventories reads every tenant's inventory. It is the live half of
// TestInvariantNoOversell: the same law, asked of the seats the carriers
// are actually holding rather than a booted fixture.
func checkInventories(tenants map[string]*host.Tenant) Invariants {
	v := Invariants{Shards: 1, Oversold: []Oversold{}}
	codes := make([]string, 0, len(tenants))
	for code := range tenants {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		t := tenants[code]
		if t == nil || t.Inventory == nil {
			continue
		}
		for _, p := range t.Inventory.Snapshot() {
			v.Cabins++
			v.Sold += p.Sold
			if p.Sold > p.Seats {
				if t.Downgauged(strings.TrimPrefix(p.Flight, code), p.Board) {
					v.Downgauged++
					continue
				}
				switch overTheSeats(p.Sold, p.Authorized, t.MostAuthorized(strings.TrimPrefix(p.Flight, code), p.Board, p.Compartment, p.Seats)) {
				case overbooked:
					v.Overbooked++
					continue
				case notCancelled:
					v.Overbooked++
					v.NotCancelled++
					continue
				}
				v.Oversold = append(v.Oversold, Oversold{Carrier: code, Flight: p.Flight, Date: p.Date, Board: p.Board,
					Compartment: p.Compartment, Seats: p.Seats, Sold: p.Sold, Authorized: p.Authorized})
			}
		}
	}
	return v
}

// Invariants reports on this process's carriers.
func (s *Sim) Invariants() Invariants { return checkInventories(s.Tenants) }

func (s *Sim) serveInvariants(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(s.Invariants()) //nolint:errcheck
}

// federatedInvariants asks every live shard and adds the core's own
// carriers, if it has any. A shard that does not answer is a failed check,
// not a silent pass: the gate must not go green because a machine was
// down.
func (c *Core) federatedInvariants(w http.ResponseWriter, r *http.Request) {
	client := &http.Client{Timeout: 10 * 1e9}
	v := c.Sim.Invariants()
	var unreachable []string
	for _, p := range c.livePeers() {
		resp, err := client.Get(p.URL + "/shard/invariants.json")
		if err != nil {
			unreachable = append(unreachable, p.Name)
			continue
		}
		var o Invariants
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&o)
		resp.Body.Close()
		if err != nil {
			unreachable = append(unreachable, p.Name)
			continue
		}
		v.Merge(o)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(struct { //nolint:errcheck
		Invariants
		Unreachable []string `json:"unreachable,omitempty"`
	}{v, unreachable})
}
