package sim

// The operations centres in the running world. Each carrier's desk sees
// the day's signals -- weather forecast and in force over its stations,
// the Network Manager's regulations on its flights, its crews and
// reserves, what has already gone wrong -- and, three hours before a
// weather system reaches its stations, projects what the system will cost
// under each policy it could adopt and asks the seat that runs the desk.
// The default is the cheapest projection, so a desk on autopilot does
// what its own tools recommend. Anyone can add an event to the day --
// weather, a ground stop, a closure, a sick-out, an aircraft gone
// technical -- and every desk it touches sees it as it would a forecast.
// With -live-weather the day takes the real terminal forecasts of the
// world's busiest airports as they are issued.

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/adamf/wholesky/internal/airline"
	"github.com/adamf/wholesky/internal/dayplan"
	"github.com/adamf/wholesky/internal/fuel"
	"github.com/adamf/wholesky/internal/laws"
	"github.com/adamf/wholesky/internal/noc"
	"github.com/adamf/wholesky/internal/tariff"
	"github.com/adamf/wholesky/internal/workforce"
	"github.com/adamf/wholesky/internal/world"
)

// nocLead is how far ahead of a weather system a desk decides.
const nocLead = 180

// nocEvent is one event added to the day.
type nocEvent struct {
	Kind    string `json:"kind"`
	Airport string `json:"airport,omitempty"`
	Carrier string `json:"carrier,omitempty"`
	// Start is minutes into the day; In, when Start is not given, is
	// minutes from now.
	Start    int     `json:"start,omitempty"`
	In       int     `json:"in,omitempty"`
	Duration int     `json:"duration,omitempty"`
	Factor   float64 `json:"factor,omitempty"`
	RadiusKM float64 `json:"radius_km,omitempty"`
	Rate     float64 `json:"rate,omitempty"`
	// Wx is the kind of a weather event: snow and freezing rain put
	// de-icing in force, and another word or none does not
	// (dayplan.Freezing).
	Wx     string `json:"wx,omitempty"`
	Flight string `json:"flight,omitempty"`
	Board  string `json:"board,omitempty"`
	Source string `json:"source,omitempty"`
	Result string `json:"result,omitempty"`
	// The fields of an initiative of the command centre of the United
	// States: the kinds gdp, afp, reroute and mit, and the scope of a
	// groundstop. Called is the called rate in flights an hour, and Factor
	// the fraction of the normal rate when no rate is called. Lat and Lon
	// are the centre of the airspace of an afp or a reroute, which Airport
	// gives when they are 0, and RadiusKM its radius. Miles is the miles
	// of a miles-in-trail restriction. DistanceNM, Centres, Airports and
	// Exempt are the scope: the departures within a distance or of some
	// centres, the airports of Canada that are taken too, and the airports
	// that are not taken. From is the airports and centres whose
	// departures a reroute or a miles-in-trail restriction takes. Name is
	// the name of an afp or a reroute.
	Called     int      `json:"called,omitempty"`
	Lat        float64  `json:"lat,omitempty"`
	Lon        float64  `json:"lon,omitempty"`
	Miles      int      `json:"miles,omitempty"`
	DistanceNM int      `json:"distance_nm,omitempty"`
	Centres    []string `json:"centres,omitempty"`
	Airports   []string `json:"airports,omitempty"`
	Exempt     []string `json:"exempt,omitempty"`
	From       []string `json:"from,omitempty"`
	Name       string   `json:"name,omitempty"`
}

// eventCode is the airport, the carrier or the flight of an event.
var eventCode = regexp.MustCompile(`^[A-Z0-9]{2,8}$`)

// placeCode is the code of an airport or a centre: 2 to 5 letters and
// digits.
var placeCode = regexp.MustCompile(`^[A-Z0-9]{2,5}$`)

// scope is the scope that an event gives.
func (ev nocEvent) scope() dayplan.Scope {
	up := func(list []string) []string {
		var out []string
		for _, x := range list {
			if x = strings.ToUpper(strings.TrimSpace(x)); x != "" {
				out = append(out, x)
			}
		}
		return out
	}
	return dayplan.Scope{DistanceNM: max(ev.DistanceNM, 0), Centres: up(ev.Centres), Airports: up(ev.Airports), Exempt: up(ev.Exempt)}
}

// flowOf is the initiative of the command centre that an event asks for.
func (s *Sim) flowOf(ev nocEvent) (dayplan.Flow, error) {
	fl := dayplan.Flow{Kind: ev.Kind, Name: strings.ToUpper(strings.TrimSpace(ev.Name)), Airport: ev.Airport, Start: ev.Start, End: ev.Start + ev.Duration,
		Rate: max(ev.Called, 0), Factor: ev.Factor, Scope: ev.scope(), Miles: ev.Miles, Wx: strings.ToLower(strings.TrimSpace(ev.Wx))}
	for _, x := range ev.From {
		if x = strings.ToUpper(strings.TrimSpace(x)); x != "" {
			// An advisory writes each as an airport or a centre.
			if !placeCode.MatchString(x) {
				return fl, fmt.Errorf("from names airports and centres, such as ORD and ZNY: %q is neither", x)
			}
			fl.From = append(fl.From, x)
		}
	}
	if fl.Rate == 0 && (fl.Factor <= 0 || fl.Factor >= 1) {
		fl.Factor = 0.5
	}
	a, known := s.airports[ev.Airport]
	switch ev.Kind {
	case dayplan.KindGDP, dayplan.KindMIT:
		if !known {
			return fl, fmt.Errorf("no airport %q in this world", ev.Airport)
		}
		if a.Country != "United States" {
			return fl, fmt.Errorf("%s is not in the United States: the command centre issues no %s for it", ev.Airport, ev.Kind)
		}
		if ev.Kind == dayplan.KindMIT && fl.Miles <= 0 {
			fl.Miles = 20
		}
	case dayplan.KindAFP, dayplan.KindReroute:
		fl.Airport = ""
		fl.Area = dayplan.Area{Lat: ev.Lat, Lon: ev.Lon, RadiusKM: ev.RadiusKM}
		if ev.Lat == 0 && ev.Lon == 0 {
			if !known {
				return fl, fmt.Errorf("an %s needs the centre of its airspace: lat and lon, or an airport", ev.Kind)
			}
			fl.Area.Lat, fl.Area.Lon = a.Lat, a.Lon
		}
		if fl.Area.RadiusKM <= 0 {
			fl.Area.RadiusKM = 150
		}
		fl.Area.RadiusKM = math.Min(fl.Area.RadiusKM, 1000)
	}
	return fl, nil
}

// projection is a desk's last look ahead.
type projection struct {
	At       float64               `json:"at"`
	Clock    string                `json:"clock"`
	Scenario noc.Scenario          `json:"scenario"`
	Describe string                `json:"describe"`
	Results  []noc.Result          `json:"results"`
	Swings   []noc.Swing           `json:"swings,omitempty"`
	Stress   map[string]noc.Impact `json:"stress,omitempty"`
	Best     string                `json:"best"`
	Note     string                `json:"note,omitempty"`
}

type nocDesk struct {
	autopilot bool
	trials    int
	live      bool
	mu        sync.Mutex
	asked     map[string]bool
	last      map[string]*projection
	events    []nocEvent
	// sem bounds the projections running at once: a projection is
	// hundreds of plays of a carrier's day.
	sem     chan struct{}
	tafAt   time.Time
	tafErr  string
	tafSeen map[string]bool
}

func newNOCDesk(opts Options) *nocDesk {
	trials := opts.NOCTrials
	if trials <= 0 {
		trials = 120
	}
	return &nocDesk{autopilot: opts.NOCAutopilot, trials: trials, live: opts.LiveWeather,
		asked: map[string]bool{}, last: map[string]*projection{}, sem: make(chan struct{}, 2), tafSeen: map[string]bool{}}
}

// nocModel is a carrier's day ready for projection: the world's schedule,
// own delays and crews, what each leg sold, and the day's cancellations
// that are not the crews' (the plays work those out again). A recorded
// day is played as a synthetic one whose own delays are drawn from the
// record, because a record's delays would not move for any weather.
func (s *Sim) nocModel(code string) (*noc.Model, error) {
	m := s.Manifest
	md := &noc.Model{World: m, Carrier: code, Day: s.dateOf(code), Calendar: s.calendarDayOf(code), Own: s.drawOf(), DrawCause: drawCause, Flown: flownOf(m), Base: map[string]string{}, Now: max(s.minuteOf(code), 0),
		DeIceHold: s.dayPlan(code).DeIceHold(code)}
	if s.Workforce != nil && s.Workforce.Roster(code) != nil {
		md.Roster = s.Workforce
	}
	if m.Replay != nil {
		cp := *m
		cp.Replay = nil
		cp.Flights = make([]world.Flight, len(m.Flights))
		for i, f := range m.Flights {
			if f.Actual != nil {
				md.History = append(md.History, f.Actual.DepDelay)
			}
			f.Actual = nil
			cp.Flights[i] = f
		}
		md.World, md.Own = &cp, nil
	}
	w := seatWorld{s}
	booked := map[string]int{}
	revenue := map[string]int64{}
	for _, f := range s.flying(code) {
		b, _ := w.booked(f)
		booked[dayplan.Key(f)] = b
		revenue[dayplan.Key(f)] = s.legRevenue(f)
		// The plays work out again the cancellations that the plan makes:
		// for crew, and for an aircraft that is at another airport.
		if fate := s.fateOf(f); fate.Cancelled && !fate.ForCrew() && !fate.NoAircraft() && !strings.HasPrefix(fate.Reason, "cancelled as recorded") {
			md.Base[dayplan.Key(f)] = fate.Reason
		}
	}
	md.Booked = func(f world.Flight) int {
		if b, ok := booked[dayplan.Key(f)]; ok && b > 0 {
			return b
		}
		return f.Seats * 82 / 100
	}
	md.Revenue = func(f world.Flight) int64 { return revenue[dayplan.Key(f)] }
	// Where a leg has sold nothing yet, the average fare is taken as six
	// tenths of the full one: most seats sell below Y.
	md.Fare = func(f world.Flight) int64 { return tariff.AverageFare(s.tariff, f.Carrier, f.From, f.To) }
	return md, md.Prepare()
}

// centreOf is the airport at a cell's centre.
func (s *Sim) centreOf(c dayplan.Cell) string {
	best, bestKM := "", math.MaxFloat64
	for _, code := range c.Airports {
		a := s.airports[code]
		if d := kmBetween(c.Lat, c.Lon, a.Lat, a.Lon); d < bestKM {
			best, bestKM = code, d
		}
	}
	return best
}

func kmBetween(lat1, lon1, lat2, lon2 float64) float64 {
	const r = 6371.0
	p := math.Pi / 180
	dLat, dLon := (lat2-lat1)*p, (lon2-lon1)*p
	a := math.Sin(dLat/2)*math.Sin(dLat/2) + math.Cos(lat1*p)*math.Cos(lat2*p)*math.Sin(dLon/2)*math.Sin(dLon/2)
	return 2 * r * math.Asin(math.Min(1, math.Sqrt(a)))
}

// arrivalsUnder counts a carrier's arrivals into a cell's airports in its
// window.
func (s *Sim) arrivalsUnder(code string, c dayplan.Cell) int {
	under := map[string]bool{}
	for _, a := range c.Airports {
		under[a] = true
	}
	n := 0
	for _, f := range s.flying(code) {
		if under[f.To] && f.ArrMin >= c.Start && f.ArrMin < c.End {
			n++
		}
	}
	return n
}

// forecast is the desk's picture of the day ahead as a scenario: every
// weather system over the carrier's stations that has not begun, with the
// uncertainty a forecast has -- onset to within a quarter of the lead
// time, duration to within three tenths, the rate to within a tenth --
// and what has begun or passed as fixed. The plan's cells are the truth;
// the desk sees them as a forecaster would.
func (s *Sim) forecast(code string, pos float64, md *noc.Model) noc.Scenario {
	cells, _, _ := s.dayPlan(code).Picture()
	sc := noc.Scenario{Name: "forecast"}
	md.Fixed, md.FixedStops = nil, nil
	for _, c := range cells {
		if s.arrivalsUnder(code, c) == 0 {
			continue
		}
		if float64(c.Start) <= pos {
			md.Fixed = append(md.Fixed, c)
			continue
		}
		lead := float64(c.Start) - pos
		d := float64(c.End - c.Start)
		sc.Events = append(sc.Events, noc.Event{Kind: noc.KindWeather, Name: c.Name, Airport: s.centreOf(c), RadiusKM: c.RadiusKM,
			Onset: noc.Normal(float64(c.Start), 15+lead/4), Duration: noc.Tri(0.7*d, d, 1.3*d),
			Factor: noc.Tri(math.Max(0.05, c.Factor-0.1), c.Factor, math.Min(1, c.Factor+0.1)), Wx: c.Kind, Snow: c.Snow})
	}
	s.noc.mu.Lock()
	events := append([]nocEvent(nil), s.noc.events...)
	s.noc.mu.Unlock()
	for _, ev := range events {
		if ev.Kind != "groundstop" && ev.Kind != "closure" {
			continue
		}
		stop := dayplan.GroundStop{Airport: ev.Airport, Start: ev.Start, End: ev.Start + ev.Duration, Departures: ev.Kind == "closure"}
		if float64(ev.Start) <= pos {
			md.FixedStops = append(md.FixedStops, stop)
			continue
		}
		kind := noc.KindGroundStop
		if ev.Kind == "closure" {
			kind = noc.KindClosure
		}
		sc.Events = append(sc.Events, noc.Event{Kind: kind, Airport: ev.Airport, Onset: noc.Fixed(float64(ev.Start)),
			Duration: noc.Tri(0.7*float64(ev.Duration), float64(ev.Duration), 1.5*float64(ev.Duration))})
	}
	return sc
}

func seedOf(parts ...string) uint64 {
	h := fnv.New64a()
	for _, p := range parts {
		h.Write([]byte(p)) //nolint:errcheck
		h.Write([]byte{0}) //nolint:errcheck
	}
	return h.Sum64()
}

// project runs a projection under the desk's bound on concurrent work.
func (s *Sim) project(ctx context.Context, code string, md *noc.Model, sc noc.Scenario, pols []noc.Policy, o noc.Options, sensitivity bool) (*projection, error) {
	select {
	case s.noc.sem <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	defer func() { <-s.noc.sem }()
	pos := seatWorld{s}.at(code)
	pr := &projection{At: pos, Clock: hhmm(int(pos)), Scenario: sc, Describe: sc.Describe()}
	if len(sc.Events) == 0 {
		pr.Note = "nothing forecast over the carrier's stations for the rest of the day"
	}
	rs, err := md.Compare(sc, pols, o)
	if err != nil {
		return nil, err
	}
	pr.Results = rs
	best := 0
	for i, r := range rs {
		if r.Cost.Mean < rs[best].Cost.Mean {
			best = i
		}
	}
	pr.Best = rs[best].Policy
	if sensitivity && len(sc.Events) > 0 {
		pr.Swings, _ = md.Sensitivity(sc, pols[0])
		pr.Stress = map[string]noc.Impact{}
		for name, q := range map[string]float64{"expected": 0.5, "bad": 0.9, "severe": 0.99} {
			im, _ := md.Stress(sc, pols[0], q)
			pr.Stress[name] = im
		}
	}
	s.noc.mu.Lock()
	s.noc.last[code] = pr
	s.noc.mu.Unlock()
	return pr, nil
}

// nocTick runs the desks' clock: once a weather system is three hours or
// less from a carrier's stations and has not begun, the desk projects and
// decides, once. A system added at short notice is decided on the next
// tick.
func (s *Sim) nocTick(ctx context.Context, cur int) {
	if s.Airline == nil || !s.planned() {
		return
	}
	cells, _, _ := s.utcPlan().Picture()
	for _, c := range cells {
		if c.Start <= cur || c.Start-nocLead > cur {
			continue
		}
		for code := range s.Tenants {
			if s.External(code) {
				continue
			}
			if !s.Airline.Manual(code, "noc") && !s.noc.autopilot {
				continue
			}
			if s.arrivalsUnder(code, c) < 3 {
				continue
			}
			key := fmt.Sprintf("%s/%s/%d", code, c.Name, c.Start)
			s.noc.mu.Lock()
			done := s.noc.asked[key]
			s.noc.asked[key] = true
			s.noc.mu.Unlock()
			if done {
				continue
			}
			go s.nocDecide(ctx, code, c)
		}
	}
}

// nocDecide projects the policies against the forecast and asks the desk.
func (s *Sim) nocDecide(ctx context.Context, code string, c dayplan.Cell) {
	md, err := s.nocModel(code)
	if err != nil {
		return
	}
	pos := seatWorld{s}.at(code)
	sc := s.forecast(code, pos, md)
	// The decision is about this system: each policy acts on it alone, and
	// the day's other weather plays as forecast.
	pols := noc.Policies()
	for i := range pols {
		pols[i].Target = c.Name
	}
	pr, err := s.project(ctx, code, md, sc, pols, noc.Options{Trials: s.noc.trials, Seed: seedOf(code, c.Name, fmt.Sprint(c.Start)), Method: "lhs"}, false)
	if err != nil {
		return
	}
	n := s.arrivalsUnder(code, c)
	var lines []string
	opts := make([]airline.Option, 0, len(pr.Results))
	for _, r := range pr.Results {
		line := fmt.Sprintf("%s: expected cost %s, 1 day in 20 worse than %s", r.Policy, money(r.Cost.Mean), money(r.Cost.P95))
		if r.Cancels > 0 {
			line += fmt.Sprintf(", %d flights cancelled ahead", r.Cancels)
		}
		lines = append(lines, line)
		opts = append(opts, airline.Option{Key: r.Policy, Label: fmt.Sprintf("%s (%s)", r.Policy, money(r.Cost.Mean)), Cost: int64(r.Cost.Mean)})
	}
	if s.Airline != nil {
		s.Airline.Emit(code, "incident", fmt.Sprintf("forecast: weather %s over %s from %s to %s at ×%.2f; %d of your arrivals in it", c.Name, strings.Join(c.Airports, " "), hhmm(c.Start), hhmm(c.End), c.Factor, n), nil)
	}
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: "noc",
		Title: fmt.Sprintf("Weather %s reaches %s at %s: %d of your arrivals", c.Name, s.centreOf(c), hhmm(c.Start), n),
		Detail: fmt.Sprintf("%d plays of the day (Latin hypercube) under the forecast's uncertainty. Costs are the disruption over a calm day: revenue lost, compensation and care owed, crews, ground staff, delay and de-icing.\n%s\nThe desk recommends %s.",
			s.noc.trials, strings.Join(lines, "\n"), pr.Best),
		Options: opts, Default: pr.Best})
	pol, ok := noc.PolicyByName(choice)
	if !ok {
		return
	}
	pol.Target = c.Name
	byHand := s.Airline.Manual(code, "noc")
	res := s.applyPolicy(ctx, code, md, sc, pol)
	if !byHand {
		// No seat was asked: the operations centre of a world that was
		// started with -noc-autopilot took the policy.
		s.auditAutopilot(code, "noc", "noc", map[string]any{"policy": choice, "weather": c.Name}, "", "", res)
	}
	s.Airline.Emit(code, "action", "operations centre: "+res, nil)
}

// applyPolicy turns a policy into acts on the live day: the thinned
// flights cancelled now, with every message a cancellation sends, and the
// standby crews brought in, after which every tail with a crew
// cancellation still to come is staffed again.
func (s *Sim) applyPolicy(ctx context.Context, code string, md *noc.Model, sc noc.Scenario, pol noc.Policy) string {
	d := pol.Decide(md, sc)
	pos := seatWorld{s}.at(code)
	t := s.Tenants[code]
	cancelled := 0
	for _, f := range s.flying(code) {
		reason, ok := d.Cancel[dayplan.Key(f)]
		if !ok || t == nil {
			continue
		}
		fate := s.fateOf(f)
		if fate.Cancelled || pos >= float64(f.DepMin+fate.DepDelay) {
			continue
		}
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) { pf.Cancelled, pf.Reason, pf.Code = true, reason, "B" })
		s.announceCancellation(ctx, t, f, s.dateOf(code), reason)
		s.replan(f)
		cancelled++
	}
	brought := 0
	if s.Workforce != nil {
		for base, n := range d.Standby {
			brought += s.Workforce.AddStandby(code, base, n)
		}
		if brought > 0 {
			s.restaffPending(code, pos)
		}
	}
	switch {
	case cancelled > 0:
		return fmt.Sprintf("%s: %d flights cancelled ahead of the weather", pol.Name, cancelled)
	case brought > 0:
		return fmt.Sprintf("%s: %d standby crews brought in", pol.Name, brought)
	}
	return pol.Name + ": the schedule stands"
}

// restaffPending works again every tail of the carrier with a crew
// cancellation not yet announced: a reserve that has come in may save it.
func (s *Sim) restaffPending(code string, pos float64) {
	seen := map[string]bool{}
	for _, f := range s.flying(code) {
		fate := s.fateOf(f)
		if !fate.Cancelled || !strings.HasPrefix(fate.Reason, "crew") || pos >= float64(f.DepMin-cancelledBefore) || seen[f.Tail] {
			continue
		}
		seen[f.Tail] = true
		s.replan(f)
	}
}

// inject adds an event to the day here and, on a core, at every peer.
func (s *Sim) inject(ctx context.Context, ev nocEvent) (string, error) {
	res, err := s.applyInject(ctx, ev)
	if err != nil {
		return "", err
	}
	if s.onInject != nil {
		go s.onInject(ev)
	}
	return res, nil
}

// applyInject adds an event to this machine's day.
func (s *Sim) applyInject(ctx context.Context, ev nocEvent) (string, error) {
	// An event is at a UTC moment, for each carrier at the airport.
	pos := s.utcPos(time.Now())
	ev.Airport = strings.ToUpper(ev.Airport)
	ev.Carrier = strings.ToUpper(ev.Carrier)
	// A time under 0 is no time. Until 31 December 2026 the world took a
	// start under 0 as now and a length under 0 as 180 minutes, and said
	// that the event was added.
	if ev.In < 0 || ev.Duration < 0 {
		return "", fmt.Errorf("an event starts in 0 minutes or more and lasts 0 minutes or more: in is %d and duration is %d. With no duration it lasts 180 minutes", ev.In, ev.Duration)
	}
	// Anyone adds an event, and its texts go to the tape of each carrier
	// that it touches, where a model reads them. A code is a code, and a
	// name is a short text with no line break.
	ev.Flight = strings.ToUpper(strings.TrimSpace(ev.Flight))
	for what, code := range map[string]string{"airport": ev.Airport, "carrier": ev.Carrier, "flight": ev.Flight} {
		if code != "" && !eventCode.MatchString(code) {
			return "", fmt.Errorf("the %s of an event is a code of 2 to 8 letters and digits", what)
		}
	}
	ev.Name, ev.Wx = airline.FreeText(ev.Name, 40), airline.FreeText(ev.Wx, 40)
	if ev.Start == 0 {
		ev.Start = int(pos) + ev.In
	}
	if ev.Duration == 0 {
		ev.Duration = 180
	}
	if ev.Duration > dayMinutes {
		return "", fmt.Errorf("an event lasts a day at most")
	}
	var changed []world.Flight
	switch ev.Kind {
	case "weather", "groundstop", "closure":
		a, ok := s.airports[ev.Airport]
		if !ok {
			return "", fmt.Errorf("no airport %q in this world", ev.Airport)
		}
		if ev.Kind == "weather" {
			// The factor is the share of the arrival rate that the weather
			// keeps. A factor that is not one was taken as 0.5.
			if ev.Factor < 0 || ev.Factor >= 1 {
				return "", fmt.Errorf("the factor of weather is the share of the arrival rate that it keeps, over 0 and under 1: %g is not. With no factor it is 0.5", ev.Factor)
			}
			if ev.Factor == 0 {
				ev.Factor = 0.5
			}
			c := dayplan.Cell{Name: fmt.Sprintf("%sX%02d", ev.Airport, ev.Start/60), Lat: a.Lat, Lon: a.Lon, RadiusKM: math.Min(ev.RadiusKM, 600),
				Start: ev.Start, End: ev.Start + ev.Duration, Factor: ev.Factor, Kind: strings.ToLower(strings.TrimSpace(ev.Wx))}
			if ev.RadiusKM <= 0 {
				c.Airports = []string{ev.Airport}
			}
			changed = s.inEachPlan(func(p livePlan) []world.Flight {
				at := c
				at.Start, at.End = c.Start+p.shift, c.End+p.shift
				return p.Inject(s.Manifest, []dayplan.Cell{at}, nil, int(pos)+p.shift)
			})
		} else {
			stop := dayplan.GroundStop{Airport: ev.Airport, Start: ev.Start, End: ev.Start + ev.Duration, Departures: ev.Kind == "closure", Wx: strings.ToLower(strings.TrimSpace(ev.Wx))}
			if sc := ev.scope(); sc.DistanceNM > 0 || len(sc.Centres)+len(sc.Airports)+len(sc.Exempt) > 0 {
				stop.Scope = &sc
			}
			changed = s.inEachPlan(func(p livePlan) []world.Flight {
				at := stop
				at.Start, at.End = stop.Start+p.shift, stop.End+p.shift
				return p.Inject(s.Manifest, nil, []dayplan.GroundStop{at}, int(pos)+p.shift)
			})
		}
	case dayplan.KindGDP, dayplan.KindAFP, dayplan.KindReroute, dayplan.KindMIT:
		fl, err := s.flowOf(ev)
		if err != nil {
			return "", err
		}
		before := s.regulationNames()
		changed = s.inEachPlan(func(p livePlan) []world.Flight {
			at := fl
			at.Start, at.End = fl.Start+p.shift, fl.End+p.shift
			return p.Flows(s.Manifest, []dayplan.Flow{at}, int(pos)+p.shift)
		})
		after := s.regulationNames()
		if len(after) > len(before) {
			// The name that the plan gave the initiative.
			ev.Name = after[len(after)-1]
		}
		if len(after) == len(before) {
			// The command centre issued nothing: the demand is not over the
			// rate, or no flight is taken.
			ev.Result = fmt.Sprintf("%s %s from %s for %dm: the command centre issues nothing, because the demand is not over the rate or no flight is taken", ev.Kind, ev.Airport+ev.Name, hhmm(ev.Start), ev.Duration)
			s.noc.mu.Lock()
			s.noc.events = append(s.noc.events, ev)
			s.noc.mu.Unlock()
			return ev.Result, nil
		}
	case "sickout":
		if s.Workforce == nil || s.Workforce.Roster(ev.Carrier) == nil {
			if _, ok := s.carriers[ev.Carrier]; ok {
				return "the carrier's crews are on another machine", nil
			}
			return "", fmt.Errorf("no carrier %q", ev.Carrier)
		}
		if ev.Rate <= 0 || ev.Rate > 0.5 {
			ev.Rate = 0.12
		}
		// Only the members who have not reported can call in sick, and
		// only the legs still to come are worked again.
		day, _ := s.Workforce.Day()
		s.Workforce.SickCalls(ev.Carrier, ev.Rate, fmt.Sprint("inject", len(s.noc.events)), day.Add(time.Duration(pos)*time.Minute))
		seen := map[string]bool{}
		for _, f := range s.flying(ev.Carrier) {
			fate := s.fateOf(f)
			if seen[f.Tail] || pos >= float64(f.DepMin+fate.DepDelay) {
				continue
			}
			seen[f.Tail] = true
			changed = append(changed, s.dayPlan(f.Carrier).Replan(s.Manifest, f.Carrier, f.Tail, int(pos))...)
		}
		// An aircraft whose only leg to come is a ferry has no flight in
		// that list. Its line is worked again too: the plan asks the
		// roster for the ferry's pilots again, and a ferry that lost a
		// pilot to the calls and has no other does not fly.
		for _, fe := range s.dayPlan(ev.Carrier).Ferries(ev.Carrier) {
			if seen[fe.Aircraft] || !fe.Flew() || fe.Gone(int(pos)) {
				continue
			}
			seen[fe.Aircraft] = true
			changed = append(changed, s.dayPlan(ev.Carrier).Replan(s.Manifest, ev.Carrier, fe.Aircraft, int(pos))...)
		}
	case "aog":
		code := ev.Carrier
		if code == "" && len(ev.Flight) >= 2 {
			code = strings.ToUpper(ev.Flight[:2])
		}
		// An aircraft goes technical before a flight of today.
		f, err := seatWorld{s}.flightToday(code, ev.Flight, ev.Board)
		if err != nil {
			return "", err
		}
		// The delay of a defect is a retime, and only a flight that is
		// scheduled has that move (laws.FlightDay). Until 31 December 2026
		// the event gave a flight that had left a new time 150 minutes
		// later: the flight left 2 times, and its aircraft and its crew
		// were on 2 legs.
		if is := s.flightState(f, int(pos)); is != laws.FlightScheduled {
			return "", laws.FlightDay.Refuse(flightSubject(f), is, laws.FlightRetime, "")
		}
		s.flightPlan(f).Update(f, func(pf *dayplan.Flight) {
			pf.Own += 150
			pf.DepDelay = max(pf.DepDelay, pf.Own)
			pf.ArrDelay = max(pf.ArrDelay, pf.Own+pf.BlockOver)
		})
		changed = append([]world.Flight{f}, s.dayPlan(f.Carrier).Replan(s.Manifest, f.Carrier, f.Tail, int(pos))...)
	case "fuel":
		// A shock to the price of fuel: Factor is the size of the step (0.4
		// is about half as much again), Duration its half-life in days.
		if s.econ == nil {
			return "", fmt.Errorf("this world keeps no economy")
		}
		if ev.Factor == 0 || ev.Factor > 1.5 || ev.Factor < -1.5 {
			ev.Factor = 0.4
		}
		half := float64(ev.Duration)
		if half <= 0 || half == 180 {
			half = 120
		}
		day := int(s.utcDay())
		before := s.econ.fuel.Reference(day)
		s.econ.fuel.AddShock(fuel.Shock{Day: day, Step: ev.Factor, HalfLife: half, Name: ev.Source})
		s.econ.mu.Lock()
		s.econ.index = map[int]float64{}
		s.econ.mu.Unlock()
		s.saveState()
		res := fmt.Sprintf("fuel shock: spot from $%.2f to $%.2f a gallon, fading by half every %.0f days", before, s.econ.fuel.Reference(day), half)
		ev.Result = res
		s.noc.mu.Lock()
		s.noc.events = append(s.noc.events, ev)
		s.noc.mu.Unlock()
		if s.Airline != nil {
			for code := range s.Tenants {
				s.Airline.Emit(code, "incident", res, nil)
			}
		}
		return res, nil
	default:
		return "", fmt.Errorf("an event is weather, groundstop, closure, gdp, afp, reroute, mit, sickout, aog or fuel")
	}
	// The command centre sends the advisory of each new initiative at
	// once.
	s.advise(ctx, int(pos))
	// The day's plan has every flight of the schedule, and the world may
	// fly some of its carriers: the answer counts the flights of the
	// carriers that this world flies.
	s.flightsMu.RLock()
	flown := make(map[string]bool, len(s.timetables()))
	for code := range s.timetables() {
		flown[code] = true
	}
	s.flightsMu.RUnlock()
	byCarrier := map[string][2]int{}
	n := 0
	for _, f := range changed {
		if !flown[f.Carrier] {
			continue
		}
		n++
		fate := s.fateOf(f)
		n := byCarrier[f.Carrier]
		if fate.Cancelled {
			n[1]++
		} else {
			n[0]++
		}
		byCarrier[f.Carrier] = n
	}
	label := ev.Airport + ev.Carrier + ev.Flight
	if ev.Kind == dayplan.KindAFP || ev.Kind == dayplan.KindReroute {
		label = ev.Name
	}
	what := fmt.Sprintf("%s %s from %s for %dm", ev.Kind, label, hhmm(ev.Start), ev.Duration)
	if s.Airline != nil {
		for code, n := range byCarrier {
			if _, ok := s.Tenants[code]; ok {
				s.Airline.Emit(code, "incident", fmt.Sprintf("%s: %d of your flights now later, %d cancelled", what, n[0], n[1]), nil)
			}
		}
	}
	ev.Result = fmt.Sprintf("%s: %d flights changed across %d carriers", what, n, len(byCarrier))
	s.noc.mu.Lock()
	s.noc.events = append(s.noc.events, ev)
	if len(s.noc.events) > 200 {
		s.noc.events = s.noc.events[len(s.noc.events)-200:]
	}
	s.noc.mu.Unlock()
	return ev.Result, nil
}

// regulationNames is the names of the day's regulations and initiatives,
// in the order in which they were issued.
func (s *Sim) regulationNames() []string {
	_, regs, _ := s.utcPlan().Picture()
	var out []string
	for _, r := range regs {
		out = append(out, r.Name)
	}
	return out
}

// serveInject is POST /noc/inject: anyone may add an event to the day, as
// anyone may close an airport, one act per visitor per half-minute; the
// world's own operator, presenting its secret, is not limited.
func (s *Sim) serveInject(w http.ResponseWriter, r *http.Request) {
	if !s.secretOK(r) && s.chaosLimiter != nil && !s.chaosLimiter.allow(clientIP(r)) {
		http.Error(w, "one event per visitor per half-minute", http.StatusTooManyRequests)
		return
	}
	var ev nocEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&ev); err != nil {
		http.Error(w, "malformed event", http.StatusBadRequest)
		return
	}
	ev.Source = "visitor"
	if s.secretOK(r) {
		ev.Source = "operator"
	}
	res, err := s.inject(r.Context(), ev)
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		// A refusal of a machine goes out whole, with the status 409, as
		// the answer of a lever does (airline.RefusalBodyOf).
		body, status := airline.RefusalBodyOf(err, http.StatusBadRequest)
		w.WriteHeader(status)
		json.NewEncoder(w).Encode(body) //nolint:errcheck
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"ok": res}) //nolint:errcheck
}

// serveShardInject is POST /shard/noc/inject: the core handing a peer an
// event added at the core.
func (s *Sim) serveShardInject(w http.ResponseWriter, r *http.Request) {
	var ev nocEvent
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&ev); err != nil {
		http.Error(w, "malformed event", http.StatusBadRequest)
		return
	}
	if _, err := s.applyInject(r.Context(), ev); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// liveWeather reads the real forecasts of the world's busiest airports
// every half hour and adds the weather they forecast, likelier than not,
// to the day as it is issued.
func (s *Sim) liveWeather(ctx context.Context) {
	arrivals := map[string]int{}
	for _, f := range s.everyFlight() {
		arrivals[f.To]++
	}
	type ap struct {
		iata, icao string
		n          int
	}
	var list []ap
	for code, n := range arrivals {
		if a := s.airports[code]; a.ICAO != "" {
			list = append(list, ap{code, a.ICAO, n})
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].n > list[j].n })
	if len(list) > 40 {
		list = list[:40]
	}
	icao := make([]string, len(list))
	byICAO := map[string]string{}
	for i, a := range list {
		icao[i] = a.icao
		byICAO[a.icao] = a.iata
	}
	read := func() {
		tafs, err := noc.FetchTAFs(ctx, nil, icao)
		s.noc.mu.Lock()
		s.noc.tafAt = time.Now()
		s.noc.tafErr = ""
		if err != nil {
			s.noc.tafErr = err.Error()
		}
		s.noc.mu.Unlock()
		if err != nil {
			s.log.Warn("live weather unavailable", "err", err)
			return
		}
		sc := noc.FromTAFs(tafs, time.Now().UTC(), func(c string) string { return byICAO[c] })
		pos := s.utcPos(time.Now())
		for _, e := range sc.Events {
			if e.Probability > 0 && e.Probability < 0.5 {
				continue
			}
			start := int(e.Onset.Quantile(0.5))
			key := fmt.Sprintf("%s/%d", e.Name, start)
			s.noc.mu.Lock()
			seen := s.noc.tafSeen[key]
			s.noc.tafSeen[key] = true
			s.noc.mu.Unlock()
			if seen || float64(start) <= pos || start >= dayMinutes {
				continue
			}
			ev := nocEvent{Kind: "weather", Airport: e.Airport, Start: start, Duration: int(e.Duration.Quantile(0.5)), Factor: e.Factor.Quantile(0.5), Source: "taf " + e.Name}
			if res, err := s.inject(ctx, ev); err == nil {
				s.log.Info("live weather added", "event", res)
			}
		}
	}
	read()
	tick := time.NewTicker(30 * time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
			read()
		}
	}
}

// labourTick is the unions' morning: at 06:00 every open proposal is
// answered, by the seat that runs labour relations or by the autopilot,
// which counters.
func (s *Sim) labourTick(ctx context.Context, prev, cur int) {
	if s.Workforce == nil || !(prev < 6*60 && cur >= 6*60) {
		return
	}
	for code := range s.Tenants {
		if s.External(code) {
			continue
		}
		for _, u := range []workforce.Unit{workforce.Pilots, workforce.FlightAttendants, workforce.Ground} {
			c, ok := s.Workforce.Contract(code, u)
			if !ok || c.Proposal == 0 {
				continue
			}
			if s.Airline == nil || !s.Airline.Manual(code, "labour") {
				if res, err := s.Workforce.Respond(code, u, "counter"); err == nil && s.Airline != nil {
					s.auditAutopilot(code, "labour", "respond", map[string]any{"unit": string(u), "choice": "counter"}, "", "", res)
					s.Airline.Emit(code, "action", "labour relations: "+res, nil)
				}
				continue
			}
			go s.askLabour(ctx, code, c)
		}
	}
}

func (s *Sim) askLabour(ctx context.Context, code string, c *workforce.Contract) {
	u, ask, union := c.Unit, c.Proposal, c.Union
	choice := s.Airline.Ask(ctx, airline.Decision{Carrier: code, Department: "labour",
		Title: fmt.Sprintf("The %s asks %.1f%% for the %s", union, ask*100, u),
		Detail: fmt.Sprintf("The agreement is %s, amendable since %s. Accept: the scale rises %.1f%% at once and the agreement is in force for four years. Counter at half: the union takes it about half the time and the talks go on. Refuse: the talks break down, the union allows no day-off assignments, and sick calls more than double from tomorrow.",
			c.Status, c.Amendable.Format("2 Jan 2006"), ask*100),
		Options: []airline.Option{{Key: "counter", Label: fmt.Sprintf("counter at %.1f%%", ask*50)}, {Key: "accept", Label: fmt.Sprintf("accept %.1f%%", ask*100)}, {Key: "refuse", Label: "refuse"}},
		Default: "counter"})
	if res, err := s.Workforce.Respond(code, u, choice); err == nil {
		s.Airline.Emit(code, "action", "labour relations: "+res, nil)
	}
}

// money is cents as dollars for a person.
func money(cents float64) string {
	d := cents / 100
	sign := ""
	if d < 0 {
		sign, d = "-", -d
	}
	switch {
	case d >= 1e6:
		return fmt.Sprintf("%s$%.2fM", sign, d/1e6)
	case d >= 1e4:
		return fmt.Sprintf("%s$%.0fk", sign, d/1e3)
	}
	return fmt.Sprintf("%s$%.0f", sign, d)
}

// nocView is a desk's picture for the page and the agents.
type nocView struct {
	Carrier     string          `json:"carrier"`
	Hub         string          `json:"hub"`
	Pos         float64         `json:"pos"`
	Clock       string          `json:"clock"`
	Manual      bool            `json:"manual"`
	Weather     []weatherSignal `json:"weather"`
	Regulations []regSignal     `json:"regulations"`
	// Airports is the airports where the carrier's departures wait longer
	// for the runway than their schedule has, the most minutes first.
	Airports []airportSignal `json:"airports"`
	// Gates is the airports where the carrier's arrivals wait for a gate,
	// and DeIcing the airports where its departures are de-iced, each with
	// the most minutes first.
	Gates   []gateSignal  `json:"gates"`
	DeIcing []deiceSignal `json:"deicing"`
	// DeIcePolicy is the carrier's policy for its de-icing, in the words of
	// the deice lever: hold or again.
	DeIcePolicy string    `json:"deice_policy"`
	Day         daySignal `json:"day"`
	// Laws is the laws of the passengers and of the times that the world
	// holds the carrier's day against (invariants_laws.go): C1 and N1, each
	// with the flights that were held, the count of the breaches and the
	// first breach.
	Laws []LawCheck          `json:"laws"`
	Crew *workforce.Overview `json:"crew,omitempty"`
	// OutOfPlace are the aircraft with legs that they cannot reach, and
	// Ferries the day's positioning flights.
	OutOfPlace []tailSignal    `json:"out_of_place"`
	Ferries    []dayplan.Ferry `json:"ferries"`
	// Morning are the aircraft that the day leaves where their lines do
	// not begin.
	Morning []dayplan.Stray `json:"morning"`
	// Diversions are the flights that land at another airport than their
	// own, with where their passengers are and what it costs.
	Diversions []airline.Diversion `json:"diversions"`
	// Dispatch is the dispatch desk: the carrier's policy for the fuel of
	// its flights, and the releases that the desk has given in numbers
	// (dispatch.go).
	Dispatch *dispatchSignal `json:"dispatch,omitempty"`
	// Checks are the aircraft that must have a check in the next 2 nights
	// and that the day as planned gives none, and Stations the carrier's
	// maintenance stations.
	Checks      []checkSignal `json:"checks"`
	Stations    []string      `json:"stations"`
	Events      []nocEvent    `json:"events"`
	Projection  *projection   `json:"projection,omitempty"`
	LiveWeather string        `json:"live_weather,omitempty"`
}

type weatherSignal struct {
	Name     string   `json:"name"`
	Airports []string `json:"airports"`
	Start    string   `json:"start"`
	End      string   `json:"end"`
	Factor   float64  `json:"factor"`
	State    string   `json:"state"`
	Arrivals int      `json:"arrivals"`
	// Kind is the kind of weather that the system says, and DeIcing the
	// airports under it where it puts de-icing in force. Drawn says the
	// world drew the system. Air is then the difference of the temperature
	// of the day under it from the mean of the month, in degrees Celsius:
	// the system brings snow to the airports where the day is 1.0 degrees
	// or less.
	Kind    string   `json:"kind,omitempty"`
	DeIcing []string `json:"deicing,omitempty"`
	Drawn   bool     `json:"drawn,omitempty"`
	Air     float64  `json:"air,omitempty"`
}

type regSignal struct {
	Name     string `json:"name"`
	Airport  string `json:"airport"`
	Window   string `json:"window"`
	Rate     string `json:"rate"`
	Cause    string `json:"cause"`
	Flights  int    `json:"flights"`
	DelayMin int    `json:"delay_min"`
	// Kind is the kind of an initiative of the command centre of the
	// United States: gdp, gs, afp, mit or reroute. It is empty for a
	// regulation of the Network Manager. Scope is the departures that it
	// takes.
	Kind  string `json:"kind,omitempty"`
	Scope string `json:"scope,omitempty"`
}

type daySignal struct {
	Flights   int `json:"flights"`
	Flown     int `json:"flown"`
	Cancelled int `json:"cancelled"`
	Late      int `json:"late"`
	Slotted   int `json:"slotted"`
	Reserves  int `json:"reserves"`
	CrewCxl   int `json:"crew_cancelled"`
	Extended  int `json:"extended"`
	// NoAircraft is the legs whose aircraft is at another airport.
	NoAircraft int `json:"no_aircraft"`
	// LateCrew is the legs that wait at the gate for a crew that comes
	// off a late flight of another aircraft, and LateCrewMin the minutes.
	// CrewChanges is the legs whose crew comes off another aircraft, and
	// CrewKept the legs whose crew was to and did not: the 2 crews of the
	// change each kept its own aircraft, and the leg flies.
	LateCrew    int `json:"late_crew"`
	LateCrewMin int `json:"late_crew_min"`
	CrewChanges int `json:"crew_changes"`
	CrewKept    int `json:"crew_kept"`
	// Waited is the departures that waited for connecting passengers,
	// WaitMin the minutes that they waited, and Connected the passengers
	// who made their flights because of it.
	Waited    int `json:"waited"`
	WaitMin   int `json:"wait_min"`
	Connected int `json:"connections_saved"`
	// Queued is the departures that wait for a runway longer than their
	// schedule has, in the queue or at the gate, and QueueMin the minutes.
	Queued   int `json:"queued"`
	QueueMin int `json:"queue_min"`
	// Night is the flights that an airport's night rule holds, cancels or
	// diverts.
	Night int `json:"night"`
	// GateWaits is the arrivals that wait for a gate, GateWaitMin the
	// minutes, and RemoteStands the ones that the desk sent to a remote
	// stand. DeIced is the departures that are de-iced, and DeIceMin the
	// minutes that they keep their gates for it.
	GateWaits    int `json:"gate_waits"`
	GateWaitMin  int `json:"gate_wait_min"`
	RemoteStands int `json:"remote_stands"`
	DeIced       int `json:"deiced"`
	DeIceMin     int `json:"deice_min"`
	// WideWaits is the arrivals of wide-body aircraft among GateWaits, and
	// WideWaitMin their minutes. DeIcings is the times that the departures
	// are de-iced, DeIceCost what those cost in cents, and DeIceHeld the
	// departures that the carrier's policy held at the gate.
	WideWaits   int   `json:"gate_waits_wide"`
	WideWaitMin int   `json:"gate_wait_min_wide"`
	DeIcings    int   `json:"deicings"`
	DeIceCost   int64 `json:"deice_cost"`
	DeIceHeld   int   `json:"deice_held"`
}

// gateSignal is one airport where the carrier's arrivals wait for a gate.
type gateSignal struct {
	Airport string `json:"airport"`
	// Gates is the count of the carrier's gates at the airport. Flights is
	// its arrivals that wait, Minutes their minutes, Longest the longest
	// wait, and Remote the ones that the desk sent to a remote stand.
	Gates   int `json:"gates"`
	Flights int `json:"flights"`
	Minutes int `json:"minutes"`
	Longest int `json:"longest"`
	Remote  int `json:"remote"`
	// Narrow and Wide are the count of the carrier's gates of each size:
	// a wide-body aircraft takes a wide-body gate only. WideFlights is the
	// arrivals of wide-body aircraft among Flights, and WideMinutes their
	// minutes.
	Narrow      int `json:"narrow_gates"`
	Wide        int `json:"wide_gates"`
	WideFlights int `json:"wide_flights"`
	WideMinutes int `json:"wide_minutes"`
}

// deiceSignal is one airport where the carrier's departures are de-iced.
type deiceSignal struct {
	Airport string `json:"airport"`
	// Rate is the rate of the airport's pads in aircraft an hour, and
	// InForce says de-icing is in force there at the present. Flights is
	// the carrier's departures that are de-iced, Minutes the minutes that
	// they keep their gates for it, and Again the ones that are de-iced
	// more than 1 time.
	Rate    float64 `json:"rate"`
	InForce bool    `json:"in_force"`
	Flights int     `json:"flights"`
	Minutes int     `json:"minutes"`
	Again   int     `json:"again"`
	// Cost is what the de-icings of those departures cost, in cents, and
	// Held the departures that the carrier's policy held at the gate.
	Cost int64 `json:"cost"`
	Held int   `json:"held"`
}

// airportSignal is one airport where the carrier's departures wait for
// the runway longer than their schedule has.
type airportSignal struct {
	Airport string `json:"airport"`
	// Rate is the runway's normal rate in departures an hour, and Now the
	// rate that the weather leaves at the present.
	Rate float64 `json:"rate"`
	Now  float64 `json:"rate_now"`
	// TaxiOut and TaxiIn are the airport's mean taxi times, in minutes.
	TaxiOut int `json:"taxi_out"`
	TaxiIn  int `json:"taxi_in"`
	// Flights is the carrier's departures that wait, Minutes their
	// minutes beyond the schedule's, and Held the ones that the tower
	// holds at the gate.
	Flights int `json:"flights"`
	Minutes int `json:"minutes"`
	Held    int `json:"held"`
}

// rateText is a regulation's rate in words. A regulation read from a
// record has no rate: the record gives its flights and their minutes. A
// ground stop lets nothing leave, then releases at the airport's rate.
func rateText(r dayplan.Regulation) string {
	switch {
	case r.Recorded:
		return "from the record"
	case r.Kind == dayplan.KindMIT:
		return fmt.Sprintf("%d miles in trail", r.Miles)
	case r.Kind == dayplan.KindReroute:
		return "a route around the airspace"
	case len(r.Rates) > 0:
		return fmt.Sprintf("%s of %d an hour", rates(r.Rates), r.NormalRate)
	case r.Rate == 0:
		return fmt.Sprintf("none, then %d an hour", r.NormalRate)
	}
	return fmt.Sprintf("%d of %d an hour", r.Rate, r.NormalRate)
}

// fewFlights is the number of a carrier's flights under which a recorded
// regulation is not a line of its own on the carrier's page.
const fewFlights = 3

// regulationRows is the list of regulations on a carrier's flights. mine
// has, for each regulation's name, the carrier's flights in it and their
// minutes, and under the empty name the flights that the record holds in
// no regulation. A regulation that was added to the day has a line of its
// own, and so has a recorded one with fewFlights of the carrier's flights
// or more, the longest delay first. The other recorded ones are 1 line,
// and the flights held on their own are another: a list of 80 lines of 1
// flight each said nothing.
func regulationRows(regs []dayplan.Regulation, mine map[string][2]int) []regSignal {
	var rows []regSignal
	var few, fewRegs [2]int
	for _, r := range regs {
		n, ok := mine[r.Name]
		if !ok {
			continue
		}
		if r.Recorded && n[0] < fewFlights {
			few[0], few[1] = few[0]+n[0], few[1]+n[1]
			fewRegs[0]++
			continue
		}
		rows = append(rows, regSignal{Name: r.Name, Airport: r.Airport, Window: hhmm(r.Start) + "-" + hhmm(r.End),
			Rate: rateText(r), Cause: r.CauseText, Flights: n[0], DelayMin: n[1], Kind: r.Kind, Scope: scopeText(r.Scope)})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].DelayMin > rows[j].DelayMin })
	if few[0] > 0 {
		rows = append(rows, regSignal{Name: fmt.Sprintf("%d more of the record's", fewRegs[0]), Window: "the day", Rate: "from the record",
			Cause: fmt.Sprintf("airspace or weather, with 1 or %d of your flights in each", fewFlights-1), Flights: few[0], DelayMin: few[1]})
	}
	if n := mine[""]; n[0] > 0 {
		rows = append(rows, regSignal{Name: "held on their own", Window: "the day", Rate: "from the record",
			Cause: "airspace or weather, in no regulation", Flights: n[0], DelayMin: n[1]})
	}
	return rows
}

// NOC implements airline.Operations.
func (w seatWorld) NOC(code string) (any, bool) {
	s := w.s
	c, ok := s.carriers[code]
	if !ok || !s.planned() {
		return nil, false
	}
	if _, runs := s.Tenants[code]; !runs {
		return nil, false
	}
	pos := w.at(code)
	v := nocView{Carrier: code, Hub: c.Hub, Pos: pos, Clock: hhmm(int(pos)), Manual: s.Airline != nil && s.Airline.Manual(code, "noc"), DeIcePolicy: s.deicePolicy(code)}
	cells, regs, _ := s.dayPlan(code).Picture()
	for _, cell := range cells {
		n := s.arrivalsUnder(code, cell)
		if n == 0 {
			continue
		}
		state := "forecast"
		switch {
		case pos >= float64(cell.End):
			state = "passed"
		case pos >= float64(cell.Start):
			state = "in force"
		}
		sig := weatherSignal{Name: cell.Name, Airports: cell.Airports, Start: hhmm(cell.Start), End: hhmm(cell.End), Factor: cell.Factor, State: state, Arrivals: n, Kind: cell.Kind,
			Drawn: cell.Drawn, Air: cell.Air}
		for _, ap := range cell.Airports {
			if on, _ := s.dayPlan(code).DeIcing(ap, cell.Start); on {
				sig.DeIcing = append(sig.DeIcing, ap)
			}
		}
		v.Weather = append(v.Weather, sig)
	}
	mine := map[string][2]int{}
	waits := map[string]*airportSignal{}
	gates, pads := map[string]*gateSignal{}, map[string]*deiceSignal{}
	for _, f := range s.flying(code) {
		fate := s.fateOf(f)
		v.Day.Flights++
		status := w.flightStatus(f, fate, pos)
		switch status {
		case "cancelled":
			v.Day.Cancelled++
			if strings.HasPrefix(fate.Reason, "crew") {
				v.Day.CrewCxl++
			}
		case "departed", "landed":
			v.Day.Flown++
		}
		if fate.DepDelay > 15 && !fate.Cancelled {
			v.Day.Late++
		}
		if fate.Reserve {
			v.Day.Reserves++
		}
		if fate.Extended {
			v.Day.Extended++
		}
		if fate.LateCrew > 0 && !fate.Cancelled {
			v.Day.LateCrew++
			v.Day.LateCrewMin += fate.LateCrew
		}
		switch {
		case s.crewFrom(f) == "":
		case fate.Kept == "":
			v.Day.CrewChanges++
		case !fate.Cancelled:
			v.Day.CrewKept++
		}
		// A flight is slotted when the airspace or the weather holds it. On
		// a recorded day the record holds some flights on their own, in no
		// regulation: they are counted, and listed in 1 line.
		if fate.Curfew > 0 || fate.Divert != "" || fate.ForCurfew() {
			v.Day.Night++
		}
		if !fate.Cancelled && (fate.Queue > 0 || fate.Hold > 0) {
			v.Day.Queued++
			v.Day.QueueMin += max(fate.Queue, 0) + fate.Hold
			a := waits[f.From]
			if a == nil {
				a = &airportSignal{Airport: f.From}
				a.Rate, a.Now = s.dayPlan(code).RunwayRate(f.From, int(pos))
				a.TaxiOut, a.TaxiIn = s.dayPlan(code).TaxiTimes(f.From)
				waits[f.From] = a
			}
			a.Flights++
			a.Minutes += max(fate.Queue, 0) + fate.Hold
			if fate.Hold > 0 {
				a.Held++
			}
		}
		if !fate.Cancelled && fate.GateWait > 0 {
			v.Day.GateWaits++
			v.Day.GateWaitMin += fate.GateWait
			a := gates[f.To]
			if a == nil {
				a = &gateSignal{Airport: f.To}
				a.Narrow, a.Wide = s.dayPlan(code).GatesBySize(code, f.To)
				a.Gates = a.Narrow + a.Wide
				gates[f.To] = a
			}
			a.Flights++
			a.Minutes += fate.GateWait
			if dayplan.GateSizeOf(f.Equipment, f.Seats) == dayplan.GateWide {
				v.Day.WideWaits++
				v.Day.WideWaitMin += fate.GateWait
				a.WideFlights++
				a.WideMinutes += fate.GateWait
			}
			a.Longest = max(a.Longest, fate.GateWait)
			if fate.Remote {
				v.Day.RemoteStands++
				a.Remote++
			}
		}
		if !fate.Cancelled && fate.DeIce > 0 {
			v.Day.DeIced++
			v.Day.DeIceMin += fate.DeIce
			a := pads[f.From]
			if a == nil {
				a = &deiceSignal{Airport: f.From}
				a.InForce, a.Rate = s.dayPlan(code).DeIcing(f.From, int(pos))
				pads[f.From] = a
			}
			a.Flights++
			a.Minutes += fate.DeIce
			if fate.DeIced > 1 {
				a.Again++
			}
			cost := deIceCost(f, fate)
			v.Day.DeIcings += fate.DeIced
			v.Day.DeIceCost += cost
			a.Cost += cost
			if fate.DeIceHold > 0 {
				v.Day.DeIceHeld++
				a.Held++
			}
		}
		if fate.ATFM > 0 && !fate.Cancelled {
			v.Day.Slotted++
			n := mine[fate.Regulation]
			n[0]++
			n[1] += fate.ATFM
			mine[fate.Regulation] = n
		}
	}
	v.Regulations = regulationRows(regs, mine)
	// The airports where the carrier's departures wait the longest for
	// the runway: the 8 with the most minutes.
	v.Airports = []airportSignal{}
	for _, a := range waits {
		v.Airports = append(v.Airports, *a)
	}
	sort.Slice(v.Airports, func(i, j int) bool {
		if v.Airports[i].Minutes != v.Airports[j].Minutes {
			return v.Airports[i].Minutes > v.Airports[j].Minutes
		}
		return v.Airports[i].Airport < v.Airports[j].Airport
	})
	if len(v.Airports) > 8 {
		v.Airports = v.Airports[:8]
	}
	// The 8 airports with the most minutes of wait for a gate, and the 8
	// with the most minutes of de-icing.
	v.Gates, v.DeIcing = []gateSignal{}, []deiceSignal{}
	for _, a := range gates {
		v.Gates = append(v.Gates, *a)
	}
	sort.Slice(v.Gates, func(i, j int) bool {
		if v.Gates[i].Minutes != v.Gates[j].Minutes {
			return v.Gates[i].Minutes > v.Gates[j].Minutes
		}
		return v.Gates[i].Airport < v.Gates[j].Airport
	})
	v.Gates = v.Gates[:min(8, len(v.Gates))]
	for _, a := range pads {
		v.DeIcing = append(v.DeIcing, *a)
	}
	sort.Slice(v.DeIcing, func(i, j int) bool {
		if v.DeIcing[i].Minutes != v.DeIcing[j].Minutes {
			return v.DeIcing[i].Minutes > v.DeIcing[j].Minutes
		}
		return v.DeIcing[i].Airport < v.DeIcing[j].Airport
	})
	v.DeIcing = v.DeIcing[:min(8, len(v.DeIcing))]
	v.Day.Waited, v.Day.WaitMin, v.Day.Connected = s.waitsToday(code)
	_, v.OutOfPlace, v.Day.NoAircraft, v.Checks = s.tailSignals(code, int(pos))
	v.Stations = s.dayPlan(code).Stations(s.Manifest, code)
	if v.Morning = s.dayPlan(code).Strays(s.Manifest, code); v.Morning == nil {
		v.Morning = []dayplan.Stray{}
	}
	if v.OutOfPlace == nil {
		v.OutOfPlace = []tailSignal{}
	}
	v.Diversions = w.diversions(code, pos)
	v.Dispatch = w.dispatchSignalOf(code)
	if v.Ferries = s.dayPlan(code).Ferries(code); v.Ferries == nil {
		v.Ferries = []dayplan.Ferry{}
	}
	if s.Workforce != nil {
		if o, ok := s.Workforce.Overview(code, pos); ok {
			v.Crew = &o
		}
	}
	s.noc.mu.Lock()
	v.Events = append([]nocEvent(nil), s.noc.events...)
	v.Projection = s.noc.last[code]
	if s.noc.live {
		v.LiveWeather = "real terminal forecasts from aviationweather.gov"
		if !s.noc.tafAt.IsZero() {
			v.LiveWeather += ", last read " + s.noc.tafAt.UTC().Format("15:04Z")
		}
		if s.noc.tafErr != "" {
			v.LiveWeather += " (" + s.noc.tafErr + ")"
		}
	}
	s.noc.mu.Unlock()
	// The laws of the carrier's things: C1 and N1, and then the laws of
	// the picture of its day, L1 to L7 (the aircraft, the legs and the
	// crews). Until 1 January 2027 the view had C1 and N1 alone, and the
	// other laws were in the operator's report only.
	v.Laws = brief(append(s.disruptionChecks([]string{code}, s.Tenants), s.pictureChecks([]string{code}, s.Tenants)...))
	return v, true
}

// Crew implements airline.Operations.
func (w seatWorld) Crew(code string) (any, bool) {
	if w.s.Workforce == nil {
		return nil, false
	}
	pos := w.at(code)
	return w.s.Workforce.Overview(code, pos)
}

// CrewMember implements airline.Operations.
func (w seatWorld) CrewMember(code, id string) (any, bool) {
	if w.s.Workforce == nil {
		return nil, false
	}
	return w.s.Workforce.Member(code, id)
}

// projectRequest is what a seat or an agent asks a desk to project.
type projectRequest struct {
	Trials      int           `json:"trials"`
	Method      string        `json:"method"`
	Policies    []string      `json:"policies"`
	Sensitivity bool          `json:"sensitivity"`
	Scenario    *noc.Scenario `json:"scenario"`
	// TAF names stations whose real forecasts make the scenario.
	TAF []string `json:"taf"`
	// Events are added to the forecast, in the scenario's form.
	Events []noc.Event `json:"events"`
	Seed   uint64      `json:"seed"`
}

// Project implements airline.Operations.
func (w seatWorld) Project(ctx context.Context, code string, raw json.RawMessage) (any, error) {
	s := w.s
	if _, runs := s.Tenants[code]; !runs {
		return nil, fmt.Errorf("this machine does not run %s", code)
	}
	var req projectRequest
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, fmt.Errorf("malformed projection request: %w", err)
		}
	}
	md, err := s.nocModel(code)
	if err != nil {
		return nil, err
	}
	pos := w.at(code)
	sc := s.forecast(code, pos, md)
	switch {
	case req.Scenario != nil:
		sc = *req.Scenario
	case len(req.TAF) > 0:
		if len(req.TAF) > 20 {
			return nil, fmt.Errorf("twenty stations at most")
		}
		byICAO := map[string]string{}
		for _, a := range s.Manifest.Airports {
			if a.ICAO != "" {
				byICAO[a.ICAO] = a.IATA
			}
		}
		tafs, err := noc.FetchTAFs(ctx, nil, req.TAF)
		if err != nil {
			return nil, err
		}
		sc = noc.FromTAFs(tafs, time.Now().UTC(), func(c string) string { return byICAO[strings.ToUpper(c)] })
	}
	// Until 31 December 2026 an event of a kind that is none was dropped,
	// and the projection was of the forecast alone with no word of it.
	sc.Events = append(sc.Events, req.Events...)
	for _, e := range sc.Events {
		switch e.Kind {
		case noc.KindWeather, noc.KindGroundStop, noc.KindClosure, noc.KindSickout, noc.KindAOG:
		default:
			return nil, fmt.Errorf("an event of a projection is %s, %s, %s, %s or %s: %q is none", noc.KindWeather, noc.KindGroundStop, noc.KindClosure, noc.KindSickout, noc.KindAOG, e.Kind)
		}
	}
	if len(sc.Events) > 40 {
		return nil, fmt.Errorf("forty events at most")
	}
	pols := noc.Policies()
	if len(req.Policies) > 0 {
		// Each policy is played 1 time. A request named a policy as many
		// times as its body had room for, and each was played.
		pols = nil
		named := map[string]bool{}
		for _, name := range req.Policies {
			if p, ok := noc.PolicyByName(name); ok && !named[p.Name] {
				named[p.Name] = true
				pols = append(pols, p)
			}
		}
		if len(pols) == 0 {
			return nil, fmt.Errorf("no such policy; choose from absorb, thin 15%%, thin 30%%, standby crews")
		}
	}
	o := noc.Options{Trials: req.Trials, Method: req.Method, Seed: req.Seed}
	if o.Trials <= 0 {
		o.Trials = s.noc.trials
	}
	o.Trials = min(o.Trials, 2000)
	if o.Seed == 0 {
		o.Seed = seedOf(code, fmt.Sprint(int(pos)))
	}
	return s.project(ctx, code, md, sc, pols, o, req.Sensitivity)
}

var _ airline.Operations = seatWorld{}

// newDay turns the world over to a new day of the same schedule: every
// crew's record takes the day flown, the day is worked out again from the
// schedule with crews staffed afresh, the cancellations are the new day's
// to announce, and the desks decide again.
func (s *Sim) newDay() {
	s.desk.reset()
	if s.econ != nil {
		s.turnUTCDay()
		s.saveState()
		s.tapeFuelFares()
	}
	s.turn.Lock()
	if s.planned() {
		// The plan is worked out again with or without a crew model. A
		// world with none kept yesterday's plan, so a flight that a
		// closed airport or a seat had cancelled stayed cancelled on
		// every later day.
		if s.Workforce != nil {
			s.Workforce.NextDay()
		}
		s.planNewDay()
		if s.Workforce != nil {
			_, _, sum := s.utcPlan().Picture()
			s.log.Info("new day staffed", "duties", sum.Duties, "reserves", sum.Reserves, "crew cancellations", sum.TimedOut)
		}
	}
	// The ground's counts are a day's: the bag office's files and the
	// missed connections were closed into the books with the day. So are
	// the cancellations: each carrier lets yesterday's go.
	for _, t := range s.Tenants {
		t.NewDay()
	}
	s.flowNewDay()
	s.announced.Clear()
	s.askedAircraft.Clear()
	s.askedTomorrow.Clear()
	s.saidStays.Clear()
	s.askedCheck.Clear()
	s.spareUsed.Clear()
	s.saidCheck.Clear()
	s.routedAt.Clear()
	s.checkPlans.Clear()
	s.waits.Clear()
	s.nightTold.Clear()
	s.gateTold.Clear()
	s.reinstated.Clear()
	s.turn.Unlock()
	s.recoverOvernight()
	// The desks plan the day's swaps for the checks when the day begins:
	// a swap is found while the 2 aircraft still have their legs to fly.
	ctx := s.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	codes := make([]string, 0, len(s.timetables()))
	for code := range s.timetables() {
		codes = append(codes, code)
	}
	sort.Strings(codes)
	for _, code := range codes {
		s.routeToChecks(ctx, code)
	}
	s.stillClosed(0)
	s.noc.mu.Lock()
	s.noc.asked = map[string]bool{}
	s.noc.events = nil
	s.noc.mu.Unlock()
	// A run ends at the midnight after its last day, and else the new
	// day's planned events are added to it.
	s.runTurned()
	// The new day and the crews' records go to their files.
	s.dayTurned()
}
