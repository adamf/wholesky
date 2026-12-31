package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/jetway/pkg/aftn"
	"github.com/adamf/jetway/pkg/tfm"
	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/world"
)

// The flow management of the United States in the running world. The day's
// plan has the command centre's initiatives (internal/dayplan/flow.go).
// This file has what the world says about them and what a carrier does:
//
//   - The command centre sends each initiative as an advisory, in the form
//     of the FAA's own advisories (jetway's pkg/tfm), over the aeronautical
//     fixed network to each carrier that has flights in it.
//   - A flight in a program has an expect departure clearance time (EDCT).
//     The carrier hears it 2 hours before the flight leaves its gate, as it
//     hears a slot of the Network Manager. No public page has the form of
//     the message that gives a carrier an EDCT, so the world files the time
//     with the carrier's operations and sends no message.
//   - The flow desk of a carrier exchanges the slots of 2 of its flights,
//     cancels a flight and names the flight that takes its slot, and
//     answers a route around an airspace. Each is a lever, and each is a
//     decision when a seat runs the department.

// centreAddress is the address of the command centre on the aeronautical
// fixed network. The address is the world's: no page was read for it.
const centreAddress = "KCFCZDZX"

// The events that tell the other machines of a world what a flow desk
// did.
const (
	evSubs  = "subs"
	evHeir  = "heir"
	evRoute = "route"
)

// issued is an advisory that the command centre sent.
type issued struct {
	Number int
	Text   string
	At     int
}

// flowDesk is the command centre's advisories of the day and the counts
// of what the carriers' flow desks did.
type flowDesk struct {
	mu      sync.Mutex
	seq     int
	advised map[string]*issued
	// subs is the substitutions of each carrier today, saved the
	// seat-minutes that they saved, and routed the flights that each
	// carrier routed around an airspace by its own choice.
	subs, saved, routed map[string]int
}

func (d *flowDesk) init() {
	if d.advised == nil {
		d.advised, d.subs, d.saved, d.routed = map[string]*issued{}, map[string]int{}, map[string]int{}, map[string]int{}
	}
}

// flowNewDay lets the advisories and the counts of the day go.
func (s *Sim) flowNewDay() {
	s.flow.mu.Lock()
	s.flow.seq, s.flow.advised, s.flow.subs, s.flow.saved, s.flow.routed = 0, nil, nil, nil, nil
	s.flow.mu.Unlock()
}

// flowEvents has this machine do what a flow desk did on another.
func (s *Sim) flowEvents() {
	if s.eventHandlers == nil {
		s.eventHandlers = map[string]func(context.Context, worldEvent){}
	}
	other := func(ev worldEvent) (f, g world.Flight, ok bool) {
		var b struct{ Number, From, Choice string }
		if json.Unmarshal(ev.Body, &b) != nil || !s.planned() {
			return f, g, false
		}
		f, ok = seatWorld{s}.findFlight(strings.ToUpper(ev.Carrier), ev.Carrier+ev.Number, ev.From)
		if !ok {
			return f, g, false
		}
		g, ok = seatWorld{s}.findFlight(strings.ToUpper(ev.Carrier), ev.Carrier+b.Number, b.From)
		return f, g, ok
	}
	s.eventHandlers[evSubs] = func(ctx context.Context, ev worldEvent) {
		if f, g, ok := other(ev); ok {
			if was, err := s.flightPlan(f).Substitute(s.Manifest, f, g, ev.Pos); err == nil {
				s.afterSubs(ctx, was, ev.Pos, f.Carrier)
			}
		}
	}
	s.eventHandlers[evHeir] = func(_ context.Context, ev worldEvent) {
		if f, g, ok := other(ev); ok {
			s.flightPlan(f).Heir(f, g, ev.Pos) //nolint:errcheck
		}
	}
	s.eventHandlers[evRoute] = func(_ context.Context, ev worldEvent) {
		var b struct{ Choice string }
		if json.Unmarshal(ev.Body, &b) != nil || !s.planned() {
			return
		}
		if f, ok := (seatWorld{s}).findFlight(strings.ToUpper(ev.Carrier), ev.Carrier+ev.Number, ev.From); ok {
			s.flightPlan(f).Answer(s.Manifest, f, b.Choice, ev.Pos) //nolint:errcheck
		}
	}
}

// Advise is the command centre sending an advisory to a carrier's
// operations, over the aeronautical fixed network.
func (a *ANSP) Advise(ctx context.Context, c world.Carrier, text, kind string) error {
	at := a.icao(c.Hub)
	if at == "" || c.ICAO == "" {
		return nil
	}
	now := time.Now().UTC()
	env := &aftn.Message{
		TransmissionID: fmt.Sprintf("DCC%03d", a.seq.Add(1)%1000),
		Priority:       aftn.PriorityRegularity, Addressees: []string{at + c.ICAO + "X"},
		FilingTime: now.Format("021504"), Originator: centreAddress, Text: text,
	}
	raw, err := env.Encode(aftn.EncodeOptions{CRLF: true})
	if err != nil {
		return err
	}
	a.advisories.Add(1)
	_, err = a.GW.Send(ctx, a.GW.Peer("net"), raw, "TFM/"+kind, "", "")
	return err
}

// AdvisoriesIssued is how many advisories this machine's command centre
// sent to carriers.
func (a *ANSP) AdvisoriesIssued() int64 { return a.advisories.Load() }

// condition is the impacting condition of an advisory for a kind of
// weather. The advisories that were read have SNOW-ICE, THUNDERSTORMS,
// LOW CEILINGS and WIND. For another kind, and for a system that says no
// kind, the detail is the world's word.
func condition(wx string, cause string) tfm.Condition {
	if strings.HasPrefix(cause, "C") {
		return tfm.Condition{Category: "VOLUME", Detail: "VOLUME"}
	}
	switch wx {
	case dayplan.KindSnow, dayplan.KindFreezingRain:
		return tfm.Condition{Category: "WEATHER", Detail: "SNOW-ICE"}
	case dayplan.KindThunderstorm:
		return tfm.Condition{Category: "WEATHER", Detail: "THUNDERSTORMS"}
	case dayplan.KindCloud:
		return tfm.Condition{Category: "WEATHER", Detail: "LOW CEILINGS"}
	case dayplan.KindWind:
		return tfm.Condition{Category: "WEATHER", Detail: "WIND"}
	case "":
		return tfm.Condition{Category: "WEATHER", Detail: "WEATHER"}
	}
	return tfm.Condition{Category: "WEATHER", Detail: strings.ToUpper(wx)}
}

// scopeOf is the scope of a program as an advisory has it, with the
// airports of Canada and the exempt airports.
func (s *Sim) scopeOf(sc *dayplan.Scope) (scope tfm.Scope, canadian, exempt []string) {
	if sc == nil {
		sc = &dayplan.Scope{}
	}
	for _, ap := range sc.Airports {
		if a, ok := s.airports[ap]; ok && a.ICAO != "" {
			canadian = append(canadian, a.ICAO)
		}
	}
	exempt = append(exempt, sc.Exempt...)
	switch {
	case sc.DistanceNM > 0:
		scope.DistanceNM = sc.DistanceNM
	case len(sc.Centres) > 0:
		scope.Name, scope.Facilities = "MANUAL", append([]string(nil), sc.Centres...)
	default:
		scope.Name, scope.Facilities = "ALL", append([]string(nil), dayplan.Centres...)
	}
	return scope, canadian, exempt
}

// advisoryOf is the advisory of an initiative, and its text. A
// miles-in-trail restriction has no advisory: its text is the row that
// the command centre's page of restrictions has for one.
func (s *Sim) advisoryOf(pr dayplan.Program, number int) (string, error) {
	day := s.utcDate()
	at := func(min int) tfm.Time { return tfm.TimeOf(day.Add(time.Duration(min) * time.Minute)) }
	issuedAt := max(pr.Issued, 0)
	centre := s.utcPlan().CentreOf(s.Manifest, pr.Airport)
	facility := pr.Airport
	if centre != "" {
		facility += "/" + centre
	}
	avg := 0
	if pr.Flights > 0 {
		avg = pr.DelayMin / pr.Flights
	}
	a := &tfm.Advisory{Number: number, Facility: facility, Date: day.Format("01/02/2006"),
		Effective: tfm.Period{From: at(issuedAt), To: at(pr.End)},
		Signature: day.Add(time.Duration(issuedAt) * time.Minute).Format("06/01/02 15:04")}
	// The centres of the departures that the initiative takes.
	centres := map[string]bool{}
	dests := map[string]bool{}
	for _, row := range pr.Mine {
		if row.Exempt {
			continue
		}
		if c := s.utcPlan().CentreOf(s.Manifest, row.Flight.From); c != "" {
			centres[c] = true
		}
		if ap, ok := s.airports[row.Flight.To]; ok && ap.ICAO != "" {
			dests[ap.ICAO] = true
		}
	}
	list := func(set map[string]bool) []string {
		out := make([]string, 0, len(set))
		for k := range set {
			out = append(out, k)
		}
		sort.Strings(out)
		return out
	}
	switch pr.Kind {
	case dayplan.KindGDP, dayplan.KindAFP:
		// The advisory names the airports of Canada of the scope, and has
		// the word NONE when the scope has none.
		scope, canadian, exempt := s.scopeOf(pr.Scope)
		p := &tfm.Program{Element: pr.Airport, ElementType: "APT", ADLTime: hhmm(issuedAt), Mode: "UDP",
			EstimatedFor: tfm.Period{From: at(pr.Start), To: at(pr.End - 1)}, Cumulative: tfm.Period{From: at(pr.Start), To: at(pr.End - 1)},
			Rates: pr.Rates, FlightsIncluded: "ALL CONTIGUOUS US DEP", Scope: scope, Exempt: exempt, Canadian: canadian, CanadianNone: true,
			DelayTable: centre, MaxDelay: pr.MaxDelay, AvgDelay: avg, Condition: condition(pr.Wx, pr.CauseText)}
		a.Kind, a.Program = tfm.KindGDP, p
		if pr.Kind == dayplan.KindAFP {
			a.Kind, a.Facility = tfm.KindAFP, pr.Name
			p.Element, p.ElementType, p.DelayTable = pr.Name, "FCA", ""
			p.FlightsIncluded = "ALL FLIGHTS IN " + pr.Name + " DYNAMIC FLIGHT LIST"
			if pr.Area != nil {
				p.Comments = fmt.Sprintf("WITHIN %.0f NM OF %s", pr.Area.RadiusKM/1.852, latLon(pr.Area.Lat, pr.Area.Lon))
			}
		}
	case dayplan.KindGS:
		a.Kind = tfm.KindGS
		a.Stop = &tfm.Stop{Element: pr.Airport, ElementType: "APT", ADLTime: hhmm(issuedAt), Period: tfm.Period{From: at(pr.Start), To: at(pr.End)},
			Scope: tfm.Scope{Name: "Manual", Facilities: list(centres)}, New: tfm.Delays{Total: pr.DelayMin, Max: pr.MaxDelay, Avg: avg},
			Extension: "LOW", Condition: condition(pr.Wx, pr.CauseText)}
	case dayplan.KindReroute:
		a.Kind, a.Facility = tfm.KindRoute, "DCC"
		r := &tfm.Route{Category: "ROUTE", Action: "RQD", Name: pr.Name, Reason: "WEATHER", Origins: list(centres), Destinations: list(dests),
			Facilities: list(centres), FlightStatus: "ALL_FLIGHTS", ValidBy: "ETD", Valid: tfm.Period{From: at(pr.Start), To: at(pr.End)}, Extension: "NONE"}
		if len(pr.From) > 0 {
			r.Origins = append([]string(nil), pr.From...)
		}
		if pr.Area != nil {
			r.ConstrainedArea = fmt.Sprintf("WITHIN %.0f NM OF %s", pr.Area.RadiusKM/1.852, latLon(pr.Area.Lat, pr.Area.Lon))
		}
		// The world has no fixes. The route of each flight is its own path
		// around the airspace, which an advisory calls a user preferred
		// trajectory.
		r.Remarks = "EACH FLIGHT FLIES ITS OWN PATH AROUND THE CONSTRAINED AREA."
		for _, c := range r.Origins {
			r.Routes = append(r.Routes, tfm.RouteLine{Origins: []string{c}, Destinations: r.Destinations, Route: "UPT"})
		}
		a.Route = r
	case dayplan.KindMIT:
		m := &tfm.MilesInTrail{Airports: []string{pr.Airport}, Miles: pr.Miles, From: hhmm(pr.Start), To: hhmm(pr.End), Requesting: centre, Providing: strings.Join(list(centres), "+")}
		return m.String(), nil
	default:
		return "", fmt.Errorf("no advisory for an initiative of the kind %q", pr.Kind)
	}
	return tfm.Build(a)
}

// latLon is a place as a flight plan writes one: 3500N09000W.
func latLon(lat, lon float64) string {
	ns, ew := "N", "E"
	if lat < 0 {
		ns, lat = "S", -lat
	}
	if lon < 0 {
		ew, lon = "W", -lon
	}
	return fmt.Sprintf("%02d%02d%s%03d%02d%s", int(lat), int((lat-float64(int(lat)))*60+0.5)%60, ns, int(lon), int((lon-float64(int(lon)))*60+0.5)%60, ew)
}

// advise sends the advisory of each initiative that the command centre
// has not yet sent one for: to each carrier of this machine that has
// flights in it, and on that carrier's tape.
func (s *Sim) advise(ctx context.Context, pos int) {
	if !s.planned() {
		return
	}
	_, regs, _ := s.utcPlan().Picture()
	fresh := false
	s.flow.mu.Lock()
	s.flow.init()
	for _, r := range regs {
		if r.Kind != "" && s.flow.advised[r.Name] == nil {
			fresh = true
		}
	}
	s.flow.mu.Unlock()
	if !fresh {
		return
	}
	for _, pr := range s.utcPlan().Programs("", pos) {
		s.flow.mu.Lock()
		if s.flow.advised[pr.Name] != nil {
			s.flow.mu.Unlock()
			continue
		}
		s.flow.seq++
		number := s.flow.seq
		text, err := s.advisoryOf(pr, number)
		if err != nil {
			text = pr.Name
			s.log.Debug("advisory not written", "initiative", pr.Name, "err", err)
		}
		s.flow.advised[pr.Name] = &issued{Number: number, Text: text, At: pos}
		s.flow.mu.Unlock()
		// The flights that the initiative holds or routes. A flight that it
		// does not hold, and a flight that had left, have no wait.
		mine := map[string][2]int{}
		for _, row := range pr.Mine {
			if row.Wait+row.Route == 0 {
				continue
			}
			n := mine[row.Flight.Carrier]
			n[0]++
			n[1] += row.Wait + row.Route
			mine[row.Flight.Carrier] = n
		}
		for code, n := range mine {
			if _, ours := s.Tenants[code]; !ours {
				continue
			}
			if s.ANSP != nil && pr.Kind != dayplan.KindMIT && err == nil {
				if err := s.ANSP.Advise(ctx, s.carriers[code], text, strings.ToUpper(pr.Kind)); err != nil {
					s.log.Debug("advisory not sent", "initiative", pr.Name, "carrier", code, "err", err)
				}
			}
			if s.Airline != nil {
				s.Airline.Emit(code, "incident", fmt.Sprintf("%s: %d of your flights, %d minutes", programLine(pr.Regulation, number), n[0], n[1]),
					map[string]any{"program": pr.Name, "kind": pr.Kind, "advisory": number})
			}
		}
		// A carrier hears the time of a flight 2 hours before the flight
		// leaves its gate. A flight that is nearer to its gate than that
		// when the initiative is issued hears at once.
		for _, row := range pr.Mine {
			f := row.Flight
			if _, ours := s.Tenants[f.Carrier]; !ours || f.DepMin-slotBefore > pos {
				continue
			}
			// The question outlives the request that added the event.
			switch fate := s.fateOf(f); {
			case fate.Cancelled:
			case fate.Program != "" && fate.Regulation == pr.Name:
				go s.askEDCT(context.WithoutCancel(ctx), f, fate)
			case row.Route > 0:
				// The desk is asked about a required reroute, and not about
				// a route out of an airspace flow program that it chose.
				go s.askRoute(context.WithoutCancel(ctx), f)
			}
		}
	}
}

// programLine is an initiative in 1 line.
func programLine(r dayplan.Regulation, number int) string {
	head := fmt.Sprintf("ADVZY %03d ", number)
	if number == 0 {
		head = ""
	}
	switch r.Kind {
	case dayplan.KindGDP:
		return fmt.Sprintf("%sground delay program %s at %s, %s to %s, %s an hour of %d", head, r.Name, r.Airport, hhmm(r.Start), hhmm(r.End), rates(r.Rates), r.NormalRate)
	case dayplan.KindGS:
		return fmt.Sprintf("%sground stop %s for %s, %s to %s", head, r.Name, r.Airport, hhmm(r.Start), hhmm(r.End))
	case dayplan.KindAFP:
		return fmt.Sprintf("%sairspace flow program %s, entries %s to %s, %s an hour of %d", head, r.Name, hhmm(r.Start), hhmm(r.End), rates(r.Rates), r.NormalRate)
	case dayplan.KindReroute:
		return fmt.Sprintf("%srequired reroute %s, departures %s to %s", head, r.Name, hhmm(r.Start), hhmm(r.End))
	case dayplan.KindMIT:
		return fmt.Sprintf("miles-in-trail %s: %d miles to %s, %s to %s", r.Name, r.Miles, r.Airport, hhmm(r.Start), hhmm(r.End))
	}
	return r.Name
}

func rates(r []int) string {
	parts := make([]string, len(r))
	for i, v := range r {
		parts[i] = fmt.Sprint(v)
	}
	return strings.Join(parts, "/")
}

// edctLine is what a carrier's operations file for a flight in a program.
func edctLine(fate dayplan.Flight) string {
	line := fmt.Sprintf("EDCT %s (+%d) · %s %s", hhmm(fate.CTOT), fate.ATFM, strings.ToUpper(fate.Program), fate.Regulation)
	if fate.CTA > 0 {
		line += " · CTA " + hhmm(fate.CTA)
	}
	return line
}

// control files a flight's time in a program with its carrier's
// operations, when this machine runs the carrier: the EDCT, or nothing
// when no program holds the flight any more.
func (s *Sim) control(f world.Flight, fate dayplan.Flight) {
	t, ours := s.Tenants[f.Carrier]
	if !ours {
		return
	}
	line := ""
	if fate.Program != "" && fate.CTOT > 0 && !fate.Cancelled {
		line = edctLine(fate)
	}
	t.Control(f, s.dateOf(f.Carrier), line)
}

// flightNo is a flight by its carrier and number: UA601.
func flightNo(f world.Flight) string { return f.Carrier + strings.TrimLeft(f.Number, "0") }

// seatsOf is what a minute of a flight's wait costs in the flow desk's
// rule: the seats of the flight.
func seatsOf(f world.Flight) int { return max(f.Seats, 1) }

// askEDCT tells a carrier the time of a flight in a program, 2 hours
// before the flight leaves its gate, and asks its flow desk what to do.
// The desk's own rule is the default. It routes the flight out of an
// airspace flow program when the route lands the flight sooner than the
// wait. Else it takes the time.
//
// The exchange of the flight's slot with the slot of another flight of
// the carrier is on offer, and is not the default. The rule that finds it
// counts seats. On a measured day the exchanges of that rule saved
// minutes of waiting and cost cancelled flights: each exchange moves the
// queues of the airports, and a crew at its limit is then too late. The
// figures are in docs/noc.md. A seat that reads its crews and its
// connections can choose better than the rule.
func (s *Sim) askEDCT(ctx context.Context, f world.Flight, fate dayplan.Flight) {
	s.control(f, fate)
	if s.Airline == nil {
		return
	}
	pos := s.minuteOf(f.Carrier)
	name := flightName(f)
	s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s has an EDCT: %s (+%d) in the %s %s", name, hhmm(fate.CTOT), fate.ATFM, kindName(fate.Program), fate.Regulation), nil)
	opts := []airline.Option{{Key: "accept", Label: "take the time"}}
	byDefault := "accept"
	detail := fmt.Sprintf("%s %s, cause %s. The flight leaves its gate %d minutes late.", kindName(fate.Program), fate.Regulation, fate.Cause, fate.ATFM)
	best, found := s.flightPlan(f).BestSub(s.Manifest, f, seatsOf, pos)
	other := best.Up
	if dayplan.Key(other) == dayplan.Key(f) {
		other = best.Down
	}
	if offer, ok := s.flightPlan(f).Offer(s.Manifest, f, pos); ok && offer.Kind == dayplan.KindAFP && offer.CanAround && offer.Now == dayplan.RouteGround {
		opts = append(opts, airline.Option{Key: "around", Label: fmt.Sprintf("route out of %s: %d minutes more in the air, and no wait", offer.Program, offer.Around)})
		detail += fmt.Sprintf(" A route around the airspace adds %d minutes of flying, and the flight then has no wait.", offer.Around)
		if offer.Around < fate.ATFM {
			byDefault = "around"
		}
	}
	if found {
		opts = append(opts, airline.Option{Key: "subs", Label: fmt.Sprintf("exchange slots with %s (%d seats): %s then waits %d and %s %d", flightNo(other), other.Seats,
			flightNo(best.Up), best.UpNow, flightNo(best.Down), best.DownNow)})
		detail += fmt.Sprintf(" An exchange of slots with %s saves %d seat-minutes of waiting: %s has %d seats and waits %d in place of %d, and %s has %d seats and waits %d in place of %d.",
			flightNo(other), best.Gain, flightNo(best.Up), best.Up.Seats, best.UpNow, best.UpWas, flightNo(best.Down), best.Down.Seats, best.DownNow, best.DownWas)
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "slots", Flight: f.Carrier + f.Number, Board: f.From,
		Title:   fmt.Sprintf("%s has an EDCT: %s (+%d)", name, hhmm(fate.CTOT), fate.ATFM),
		Detail:  detail,
		Options: opts, Default: byDefault, Size: fate.ATFM})
	var res string
	var err error
	switch choice {
	case "subs":
		res, err = s.substitute(ctx, f, other)
	case "around":
		res, err = s.answerRoute(ctx, f, dayplan.RouteAround)
	default:
		return
	}
	if err != nil {
		res = "not done: " + err.Error()
	}
	s.Airline.Emit(f.Carrier, "action", "flow desk: "+res, map[string]any{"flight": f.Carrier + f.Number, "board": f.From})
}

// askRoute asks a carrier's flow desk about a flight that a required
// reroute takes, 2 hours before the flight leaves its gate: fly the
// route, or wait on the ground until the reroute ends. The desk's own
// rule is the answer that lands the flight sooner, and the route when
// the 2 are equal.
func (s *Sim) askRoute(ctx context.Context, f world.Flight) {
	if s.Airline == nil || !s.planned() {
		return
	}
	pos := s.minuteOf(f.Carrier)
	offer, ok := s.flightPlan(f).Offer(s.Manifest, f, pos)
	if !ok || offer.Kind != dayplan.KindReroute {
		return
	}
	name := flightName(f)
	s.Airline.Emit(f.Carrier, "incident", fmt.Sprintf("%s is in the required reroute %s: %d minutes more in the air", name, offer.Program, offer.Around), nil)
	byDefault := dayplan.RouteAround
	if offer.Ground < offer.Around {
		byDefault = dayplan.RouteGround
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: f.Carrier, Department: "slots", Flight: f.Carrier + f.Number, Board: f.From,
		Title:  fmt.Sprintf("%s has a required reroute: %d minutes more in the air", name, offer.Around),
		Detail: fmt.Sprintf("Reroute %s. The route around the airspace adds %d minutes of flying. An operator can refuse the route and wait on the ground until the reroute ends: the flight then leaves its gate %d minutes late.", offer.Program, offer.Around, offer.Ground),
		Options: []airline.Option{{Key: dayplan.RouteAround, Label: fmt.Sprintf("fly the route (+%d minutes in the air)", offer.Around)},
			{Key: dayplan.RouteGround, Label: fmt.Sprintf("wait on the ground (+%d minutes at the gate)", offer.Ground)}},
		Default: byDefault, Size: offer.Around})
	if choice == offer.Now {
		return
	}
	res, err := s.answerRoute(ctx, f, choice)
	if err != nil {
		res = "not done: " + err.Error()
	}
	s.Airline.Emit(f.Carrier, "action", "flow desk: "+res, map[string]any{"flight": f.Carrier + f.Number, "board": f.From})
}

func kindName(kind string) string {
	switch kind {
	case dayplan.KindGDP:
		return "ground delay program"
	case dayplan.KindGS:
		return "ground stop"
	case dayplan.KindAFP:
		return "airspace flow program"
	case dayplan.KindMIT:
		return "miles-in-trail restriction"
	case dayplan.KindReroute:
		return "reroute"
	}
	return "regulation"
}

// substitute exchanges the slots of 2 flights of a carrier, and says what
// each then has.
func (s *Sim) substitute(ctx context.Context, f, g world.Flight) (string, error) {
	if !s.planned() {
		return "", fmt.Errorf("this world has no plan of the day")
	}
	pos := s.minuteOf(f.Carrier)
	was, err := s.flightPlan(f).Substitute(s.Manifest, f, g, pos)
	if err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]string{"Number": g.Number, "From": g.From})
	s.publish(worldEvent{Kind: evSubs, Carrier: f.Carrier, Number: f.Number, From: f.From, Pos: pos, Body: body})
	return s.afterSubs(ctx, was, pos, f.Carrier), nil
}

// afterSubs files the new times of the flights of a substitution, counts
// it for the carrier, and says it in 1 line.
func (s *Sim) afterSubs(ctx context.Context, was []dayplan.Change, pos int, carrier string) string {
	var parts []string
	saved := 0
	for _, c := range was {
		now := s.fateOf(c.Flight)
		saved += seatsOf(c.Flight) * (c.Was.ATFM - now.ATFM)
		s.control(c.Flight, now)
		parts = append(parts, fmt.Sprintf("%s waits %d (was %d), %d seats", flightNo(c.Flight), now.ATFM, c.Was.ATFM, c.Flight.Seats))
	}
	s.flow.mu.Lock()
	s.flow.init()
	s.flow.subs[carrier]++
	s.flow.saved[carrier] += saved
	s.flow.mu.Unlock()
	return fmt.Sprintf("slots exchanged: %s; %d seat-minutes of waiting saved", strings.Join(parts, ", "), saved)
}

// answerRoute gives the plan a carrier's answer to a route around an
// airspace for a flight, and says what the flight then has.
func (s *Sim) answerRoute(ctx context.Context, f world.Flight, choice string) (string, error) {
	if !s.planned() {
		return "", fmt.Errorf("this world has no plan of the day")
	}
	pos := s.minuteOf(f.Carrier)
	if _, err := s.flightPlan(f).Answer(s.Manifest, f, choice, pos); err != nil {
		return "", err
	}
	body, _ := json.Marshal(map[string]string{"Choice": choice})
	s.publish(worldEvent{Kind: evRoute, Carrier: f.Carrier, Number: f.Number, From: f.From, Pos: pos, Body: body})
	now := s.fateOf(f)
	s.control(f, now)
	if choice == dayplan.RouteAround {
		s.flow.mu.Lock()
		s.flow.init()
		s.flow.routed[f.Carrier]++
		s.flow.mu.Unlock()
		return fmt.Sprintf("%s flies the route around %s: %d minutes more in the air, off the gate at %s and in at %s", flightNo(f), now.RouteName, now.Route, hhmm(f.DepMin+now.DepDelay), hhmm(f.ArrMin+now.ArrDelay)), nil
	}
	return fmt.Sprintf("%s waits on the ground for %s: off the gate at %s (+%d) and in at %s", flightNo(f), now.Regulation, hhmm(f.DepMin+now.DepDelay), now.DepDelay, hhmm(f.ArrMin+now.ArrDelay)), nil
}

// actFlow is the levers of the flow desk.
func (w seatWorld) actFlow(ctx context.Context, code string, a airline.Action) (result string, done bool, err error) {
	s := w.s
	switch a.Kind {
	case "subs", "moveup", "reroute":
	default:
		return "", false, nil
	}
	if !s.planned() {
		return "", true, fmt.Errorf("this world has no plan of the day")
	}
	f, err := w.flightToday(code, a.Flight, a.Board)
	if err != nil {
		return "", true, err
	}
	if a.Kind == "reroute" {
		choice := strings.ToLower(strings.TrimSpace(a.Choice))
		res, err := s.answerRoute(ctx, f, choice)
		return res, true, err
	}
	g, err := w.flightToday(code, a.With, a.WithBoard)
	if err != nil {
		return "", true, fmt.Errorf("%w: with names the other flight, and with_board its airport", err)
	}
	if a.Kind == "subs" {
		res, err := s.substitute(ctx, f, g)
		return res, true, err
	}
	// Cancel the flight, and give its slot to the other.
	pos := s.minuteOf(code)
	before := s.fateOf(g)
	if err := s.flightPlan(f).Heir(f, g, pos); err != nil {
		return "", true, err
	}
	body, _ := json.Marshal(map[string]string{"Number": g.Number, "From": g.From})
	s.publish(worldEvent{Kind: evHeir, Carrier: f.Carrier, Number: f.Number, From: f.From, Pos: pos, Body: body})
	reason := a.Reason
	if reason == "" {
		reason = "cancelled by the flow desk: its slot goes to " + flightNo(g)
	}
	res, err := w.Act(ctx, code, airline.Action{Kind: "cancel", Flight: a.Flight, Board: a.Board, Reason: reason})
	if err != nil {
		return "", true, err
	}
	now := s.fateOf(g)
	s.flow.mu.Lock()
	s.flow.init()
	s.flow.subs[code]++
	s.flow.saved[code] += seatsOf(g) * (before.ATFM - now.ATFM)
	s.flow.mu.Unlock()
	return fmt.Sprintf("%s. %s has its slot: it waits %d minutes (was %d), EDCT %s", res, flightNo(g), now.ATFM, before.ATFM, hhmm(now.CTOT)), true, nil
}

// flowFlight is one flight of a carrier in an initiative, as the flow
// desk sees it.
type flowFlight struct {
	Flight string `json:"flight"`
	From   string `json:"from"`
	To     string `json:"to"`
	STD    string `json:"std"`
	// EDCT is the expect departure clearance time: the time off the
	// runway. CTA is the controlled time at the airport or at the entry of
	// the airspace. WaitMin is the minutes that the initiative holds the
	// flight at its gate, and RouteMin the minutes of flying that a route
	// around the airspace adds.
	EDCT     string `json:"edct,omitempty"`
	CTA      string `json:"cta,omitempty"`
	WaitMin  int    `json:"wait_min"`
	RouteMin int    `json:"route_min,omitempty"`
	Seats    int    `json:"seats"`
	Booked   int    `json:"booked"`
	// Exempt says the initiative does not hold the flight, Left that it
	// has left, and Cancelled that it does not fly.
	Exempt    bool `json:"exempt,omitempty"`
	Left      bool `json:"left,omitempty"`
	Cancelled bool `json:"cancelled,omitempty"`
	// Binding says this initiative is the one that holds the flight: a
	// flight in 2 initiatives has the longer wait.
	Binding bool `json:"binding,omitempty"`
	// Subs is the exchange of slots that the desk's rule finds for the
	// flight, and Route the choice between the route and the ground.
	Subs  *flowSub   `json:"subs,omitempty"`
	Route *flowRoute `json:"route,omitempty"`
}

// flowSub is an exchange of slots that would save seat-minutes.
type flowSub struct {
	With      string `json:"with"`
	WithBoard string `json:"with_board"`
	// WaitMin is the wait of the flight after the exchange, WithWaitMin
	// that of the other flight, and SavesSeatMin the seat-minutes of
	// waiting that the exchange saves.
	WaitMin      int `json:"wait_min"`
	WithWaitMin  int `json:"with_wait_min"`
	SavesSeatMin int `json:"saves_seat_min"`
}

// flowRoute is the choice of a flight between a route around an airspace
// and a wait on the ground.
type flowRoute struct {
	AroundMin int    `json:"around_min"`
	GroundMin int    `json:"ground_min"`
	CanAround bool   `json:"can_around"`
	Now       string `json:"now"`
}

// flowProgram is one initiative of the command centre with a carrier's
// flights in it.
type flowProgram struct {
	Name string `json:"name"`
	// Kind is gdp, gs, afp, mit or reroute.
	Kind    string `json:"kind"`
	Airport string `json:"airport,omitempty"`
	From    string `json:"from"`
	To      string `json:"to"`
	// Rates is the called rate of each hour, in flights an hour, and
	// NormalRate the rate with no weather.
	Rates      []int  `json:"rates,omitempty"`
	NormalRate int    `json:"normal_rate,omitempty"`
	Scope      string `json:"scope,omitempty"`
	Miles      int    `json:"miles,omitempty"`
	Cause      string `json:"cause"`
	Wx         string `json:"wx,omitempty"`
	// Flights, DelayMin and MaxDelayMin are of all the carriers. Mine and
	// MineMin are the carrier's own flights that wait or fly longer, and
	// their minutes.
	Flights     int `json:"flights"`
	DelayMin    int `json:"delay_min"`
	MaxDelayMin int `json:"max_delay_min"`
	Mine        int `json:"mine"`
	MineMin     int `json:"mine_min"`
	// Advisory is the number of the command centre's advisory, and Text
	// its text.
	Advisory int          `json:"advisory,omitempty"`
	Text     string       `json:"text,omitempty"`
	Rows     []flowFlight `json:"rows"`
}

// flowView is a carrier's flow desk.
type flowView struct {
	Carrier  string        `json:"carrier"`
	Pos      int           `json:"pos"`
	Programs []flowProgram `json:"programs"`
	// Subs is the substitutions that the carrier made today, SavedSeatMin
	// the seat-minutes of waiting that they saved, and RoutedOut the
	// flights that it routed around an airspace.
	Subs         int `json:"subs"`
	SavedSeatMin int `json:"saved_seat_min"`
	RoutedOut    int `json:"routed_out"`
	// Heard is the advisories that the carrier's own node heard over the
	// network.
	Heard []string `json:"heard,omitempty"`
}

func scopeText(sc *dayplan.Scope) string {
	if sc == nil {
		return ""
	}
	var parts []string
	switch {
	case sc.DistanceNM > 0:
		parts = append(parts, fmt.Sprintf("departures within %d NM", sc.DistanceNM))
	case len(sc.Centres) > 0:
		parts = append(parts, "departures of "+strings.Join(sc.Centres, " "))
	default:
		parts = append(parts, "all departures of the contiguous United States")
	}
	if len(sc.Airports) > 0 {
		parts = append(parts, "and of "+strings.Join(sc.Airports, " "))
	}
	if len(sc.Exempt) > 0 {
		parts = append(parts, "but for "+strings.Join(sc.Exempt, " "))
	}
	return strings.Join(parts, " ")
}

// Flow implements airline.FlowDesk: the carrier's flights in each
// initiative of the command centre.
func (w seatWorld) Flow(code string) (any, bool) {
	s := w.s
	code = strings.ToUpper(code)
	t, ok := s.Tenants[code]
	if !ok || !s.planned() {
		return nil, false
	}
	pos, _ := w.Clock()
	now := int(pos)
	v := flowView{Carrier: code, Pos: now, Programs: []flowProgram{}}
	s.flow.mu.Lock()
	s.flow.init()
	v.Subs, v.SavedSeatMin, v.RoutedOut = s.flow.subs[code], s.flow.saved[code], s.flow.routed[code]
	adv := map[string]issued{}
	for k, a := range s.flow.advised {
		adv[k] = *a
	}
	s.flow.mu.Unlock()
	for _, pr := range s.dayPlan(code).Programs(code, now) {
		p := flowProgram{Name: pr.Name, Kind: pr.Kind, Airport: pr.Airport, From: hhmm(pr.Start), To: hhmm(pr.End), Rates: pr.Rates, NormalRate: pr.NormalRate,
			Scope: scopeText(pr.Scope), Miles: pr.Miles, Cause: pr.CauseText, Wx: pr.Wx, Flights: pr.Flights, DelayMin: pr.DelayMin, MaxDelayMin: pr.MaxDelay,
			Advisory: adv[pr.Name].Number, Text: adv[pr.Name].Text, Rows: []flowFlight{}}
		for _, row := range pr.Mine {
			f := row.Flight
			fate := s.fateOf(f)
			booked, seats := w.booked(f)
			r := flowFlight{Flight: f.Carrier + f.Number, From: f.From, To: f.To, STD: hhmm(f.DepMin), WaitMin: row.Wait, RouteMin: row.Route, Seats: max(seats, f.Seats), Booked: booked,
				Exempt: row.Exempt, Left: row.Left, Cancelled: fate.Cancelled}
			if row.Wait > 0 {
				r.Binding = fate.Regulation == pr.Name
				out, _ := s.dayPlan(code).TaxiTimes(f.From)
				r.EDCT = hhmm(f.DepMin + row.Wait + out)
				if pr.Kind != dayplan.KindGS && pr.Kind != dayplan.KindReroute {
					r.CTA = hhmm(row.Slot)
				}
			}
			// The carrier's flights that wait or fly a route, with those that
			// have left. A flight that is cancelled does neither.
			if row.Wait+row.Route > 0 && !fate.Cancelled {
				p.Mine++
				p.MineMin += row.Wait + row.Route
			}
			// What the carrier can still do about the flight. The rule finds
			// no exchange for a flight that has left or is cancelled.
			if pr.Kind == dayplan.KindGDP || pr.Kind == dayplan.KindAFP {
				if best, ok := s.flightPlan(f).BestSub(s.Manifest, f, seatsOf, now); ok {
					other, mine, theirs := best.Up, best.DownNow, best.UpNow
					if dayplan.Key(other) == dayplan.Key(f) {
						other, mine, theirs = best.Down, best.UpNow, best.DownNow
					}
					r.Subs = &flowSub{With: other.Carrier + other.Number, WithBoard: other.From, WaitMin: mine, WithWaitMin: theirs, SavesSeatMin: best.Gain}
				}
			}
			if (pr.Kind == dayplan.KindAFP || pr.Kind == dayplan.KindReroute) && !row.Left && !fate.Cancelled {
				if o, ok := s.flightPlan(f).Offer(s.Manifest, f, now); ok {
					r.Route = &flowRoute{AroundMin: o.Around, GroundMin: o.Ground, CanAround: o.CanAround, Now: o.Now}
				}
			}
			p.Rows = append(p.Rows, r)
		}
		v.Programs = append(v.Programs, p)
	}
	for _, n := range t.Advisories() {
		v.Heard = append(v.Heard, n.Title)
	}
	return v, true
}

var _ airline.FlowDesk = seatWorld{}

// flowTold is the world telling a carrier the time of a flight in a
// program when the day changes it: a substitution of another carrier's
// compression, or a slot that was given back.
func (s *Sim) flowTold(f world.Flight, now dayplan.Flight, pos int) {
	if f.DepMin-slotBefore <= pos {
		s.control(f, now)
	}
}
