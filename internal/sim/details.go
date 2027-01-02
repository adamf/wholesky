package sim

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/adamf/wholesky/internal/cabins"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/world"
)

// timesView is the time of 1 flight as each party holds it
// (host.TimesKnown): the 3 kinds of party of the carrier, and each booking
// that a notice of a time reached and that still holds the flight. Leaves
// and Lands are the times of the day's plan now. Agrees says that a party
// holds those times, or that it knows of the cancellation of a flight
// that is cancelled: law N1 is that each party agrees. A flight of which
// the carrier told no time today has no party in the list, and each
// party holds the schedule.
type timesView struct {
	Flight    string      `json:"flight"`
	From      string      `json:"from"`
	To        string      `json:"to"`
	STD       string      `json:"std"`
	STA       string      `json:"sta"`
	Leaves    string      `json:"leaves"`
	Lands     string      `json:"lands"`
	Cancelled bool        `json:"cancelled,omitempty"`
	Told      bool        `json:"told"`
	Parties   []partyTime `json:"parties"`
	Note      string      `json:"note,omitempty"`
}

type partyTime struct {
	Party  string `json:"party"`
	Holds  string `json:"holds"`
	Dep    string `json:"dep,omitempty"`
	Arr    string `json:"arr,omitempty"`
	Agrees bool   `json:"agrees"`
}

// TimesHeld implements airline.Details.
func (w seatWorld) TimesHeld(carrier, flight, board string) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	t := s.Tenants[code]
	if t == nil || s.External(code) {
		return nil, false
	}
	f, ok := w.findFlight(code, flight, board)
	if !ok {
		return nil, false
	}
	fate := s.fateOf(f)
	dep, arr := f.DepMin+fate.DepDelay, f.ArrMin+fate.ArrDelay
	v := timesView{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), STA: hhmm(f.ArrMin), Leaves: hhmm(dep), Lands: hhmm(arr),
		Cancelled: fate.Cancelled, Parties: []partyTime{}}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	parties, told := t.TimesKnown(ctx, f, s.dateOf(code))
	v.Told = told || len(parties) > 0
	for _, k := range parties {
		p := partyTime{Party: k.Party, Holds: string(k.Is)}
		if k.Is == laws.KnowsCancelled {
			p.Agrees = fate.Cancelled
		} else {
			p.Dep, p.Arr = hhmm(k.Dep), hhmm(k.Arr)
			p.Agrees = !fate.Cancelled && k.Dep == dep && k.Arr == arr
		}
		v.Parties = append(v.Parties, p)
	}
	if len(v.Parties) == 0 {
		v.Note = "the carrier told no time of the flight today: each party holds the schedule"
	}
	return v, true
}

// lineView is the line of 1 aircraft for each day of the week: the legs
// that the schedule gives it on a Monday, on a Tuesday and so on. ByWeek
// says that the schedule has a line for each day of the week
// (world.LinesByWeek). In a schedule that has 1 line for each day, the 7
// days have the same legs. Today is the day of the week that the world
// flies.
type lineView struct {
	Tail   string    `json:"tail"`
	Type   string    `json:"type,omitempty"`
	Cabins string    `json:"cabins,omitempty"`
	ByWeek bool      `json:"by_week"`
	Today  string    `json:"today"`
	Week   []lineDay `json:"week"`
}

type lineDay struct {
	Day   string    `json:"day"`
	Digit int       `json:"digit"`
	Today bool      `json:"today,omitempty"`
	Legs  []lineLeg `json:"legs"`
}

type lineLeg struct {
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	STD    string `json:"std"`
	STA    string `json:"sta"`
}

// LineOf implements airline.Details.
func (w seatWorld) LineOf(carrier, tail string) (any, bool) {
	s := w.s
	code := strings.ToUpper(carrier)
	tail = strings.ToUpper(strings.TrimSpace(tail))
	if _, ok := s.Tenants[code]; !ok || tail == "" {
		return nil, false
	}
	// The line of an aircraft has each flight of its week, so it reads
	// the timetable and not the flights of today.
	var legs []world.Flight
	for _, f := range s.timetable(code) {
		if strings.ToUpper(regOf(f)) == tail {
			legs = append(legs, f)
		}
	}
	if len(legs) == 0 {
		return nil, false
	}
	sort.Slice(legs, func(i, j int) bool {
		if legs[i].DepMin != legs[j].DepMin {
			return legs[i].DepMin < legs[j].DepMin
		}
		return legs[i].Number < legs[j].Number
	})
	// Monday is the day 1 of a schedule, and Sunday the day 7.
	names := []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
	today := (int(s.dateOf(code).Weekday()) + 6) % 7
	v := lineView{Tail: tail, Type: legs[0].Equipment, Cabins: cabins.Version(s.cabinsOf(legs[0])), ByWeek: s.Manifest.Lines == world.LinesByWeek, Today: names[today]}
	for d, name := range names {
		day := lineDay{Day: name, Digit: d + 1, Today: d == today, Legs: []lineLeg{}}
		for _, f := range legs {
			if f.Days == "" || strings.ContainsRune(f.Days, rune('1'+d)) {
				day.Legs = append(day.Legs, lineLeg{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), STA: hhmm(f.ArrMin)})
			}
		}
		v.Week = append(v.Week, day)
	}
	return v, true
}
