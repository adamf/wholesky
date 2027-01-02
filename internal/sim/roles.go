package sim

// The world across machines.
//
// One box runs out of honesty before it runs out of sockets: real
// reservations volume is thousands of bookings a minute, and a single
// machine answering all of it is a benchmark, not a network. So the world
// splits along its real seams. A core machine runs the switch and the
// instruments -- the network and the room you watch it from. Each
// distribution system runs on its own machine with its share of demand,
// because bookings happen at the GDS. And the carrier tenants shard across
// region machines, each flying its slice of the day and telling its own
// ground story. Every link between them is the same jetway TCP that
// loopback used, dialled across the private network; the switch cannot tell
// the difference, which is the point.
//
// Federation is deliberately dumb: peers register with the core over HTTP
// and heartbeat every few seconds; the response carries the switch's link
// addresses, the current warp and the closed-airport set, so time control
// and chaos propagate on the same beat that liveness does. The core's fleet
// page merges every peer's rows and proxies drill-downs to whichever
// machine owns the node. Nothing here elects anything: the core is the
// core, and a peer that stops calling home simply goes dark on the board.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	neturl "net/url"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/adamf/jetway/pkg/api"
	"github.com/adamf/jetway/pkg/gateway"
	"github.com/adamf/jetway/pkg/queue"
	jstore "github.com/adamf/jetway/pkg/store"
	"github.com/adamf/wholesky/internal/eye"
	"github.com/adamf/wholesky/internal/fleet"
	"github.com/adamf/wholesky/internal/host"
	"github.com/adamf/wholesky/internal/interline"
	"github.com/adamf/wholesky/internal/revenue"
	"github.com/adamf/wholesky/internal/settle"
	"github.com/adamf/wholesky/internal/world"
)

// ShardOf assigns a carrier to one of n region shards, stably: every
// machine computes the same split from the manifest alone.
func ShardOf(designator string, n int) int {
	if n <= 1 {
		return 0
	}
	h := 0
	for _, r := range designator {
		h = h*31 + int(r)
	}
	if h < 0 {
		h = -h
	}
	return h % n
}

// registration is what a peer tells the core, and heartbeats thereafter.
type registration struct {
	Role string `json:"role"` // "gds" or "region"
	Name string `json:"name"` // "1G", "region0"
	// URL is where the core reaches this peer's HTTP: fleet rows, summaries,
	// drill-downs.
	URL string `json:"url"`
}

// welcome is the core's reply: everything a peer needs to join and to stay
// in step.
type welcome struct {
	// SwitchAddr is the shared subscriber listener, ready to dial.
	SwitchAddr string `json:"switch_addr"`
	// SwitchAddrs names the listener each carrier dials when the fabric
	// runs more than one switch: a carrier is homed on one of them.
	SwitchAddrs map[string]string `json:"switch_addrs,omitempty"`
	// PublicSwitch is the address list nodes on the internet dial, one per
	// switch, for the start packs the regions hand out.
	PublicSwitch string `json:"public_switch,omitempty"`
	// MATIPAddrs maps each MATIP carrier to its own listener.
	MATIPAddrs map[string]string `json:"matip_addrs"`
	Warp       int               `json:"warp"`
	// Pos is the core's clock, in sim minutes into the day, at the moment
	// of the reply. Peers set theirs to it: one world, one clock.
	Pos    float64  `json:"pos"`
	Closed []string `json:"closed"`
	// Day is the core's calendar: the world's day number. One world, one
	// date, so every machine prices fuel the same.
	Day int64 `json:"day"`
	// Fares is every fare filed so far, so a machine that joins late
	// quotes what the rest of the world quotes.
	Fares *savedFares `json:"fares,omitempty"`
}

// shardSummary is the compact state a peer serves at /shard/summary.json for
// the core's instruments.
type shardSummary struct {
	Bookings int64            `json:"bookings"`
	Revenue  int64            `json:"revenue"` // minor units
	Queues   map[string]int   `json:"queues"`
	Halos    map[string]int64 `json:"halos"`
}

// Core is a running core machine: the switch, the instruments, and the
// federation registry.
type Core struct {
	Sim *Sim // switch, Eye, fleet, stats; no tenants, no GDSes

	advertise    string
	mu           sync.Mutex
	peers        map[string]registration
	seen         map[string]time.Time
	nodeOwner    map[string]string // node code -> peer URL, from the last merge
	latestQueues map[string]int
	lastBookings int64
	lastRevenue  int64
	aloft        atomic.Int64
}

// pollAloft asks every distribution and region machine what the legs now
// airborne were sold for, and keeps the sum for the globe's bar.
func (c *Core) pollAloft(ctx context.Context) {
	client := &http.Client{Timeout: 4 * time.Second}
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		keys := c.Sim.Eye.AirborneKeys()
		if len(keys) == 0 {
			c.aloft.Store(0)
			continue
		}
		body, err := json.Marshal(keys)
		if err != nil {
			continue
		}
		var total int64
		for _, p := range c.livePeers() {
			if p.Role != "gds" && p.Role != "region" {
				continue
			}
			resp, err := c.Sim.fedPost(client, p.URL+"/shard/aloft", body)
			if err != nil {
				continue
			}
			var out struct {
				Cents int64 `json:"cents"`
			}
			err = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&out)
			resp.Body.Close()
			if err == nil {
				total += out.Cents
			}
		}
		c.aloft.Store(total)
	}
}

// BootCore stands up the switch and the room you watch it from.
func BootCore(ctx context.Context, m *world.Manifest, opts Options, advertise string) (*Core, error) {
	if err := severalMachines(m, "core"); err != nil {
		return nil, err
	}
	if opts.LinkBind == "" {
		opts.LinkBind = "::"
	}
	opts.NoGDS = true // the distribution systems live on machines of their own
	// The core runs no carrier and staffs no crew; the regions do.
	opts.crewFor = func(string) bool { return false }
	s, err := bootBase(ctx, m, opts, true)
	if err != nil {
		return nil, err
	}
	c := &Core{Sim: s, advertise: advertise,
		peers: map[string]registration{}, seen: map[string]time.Time{},
		nodeOwner: map[string]string{}}

	// The core flies its globe from its own switch: every movement crosses
	// it, whoever it was addressed to.
	go s.tapBus(ctx, s.Switch.Bus, func(ev gateway.Event) {
		if ev.Type != gateway.EvMovement {
			return
		}
		if p, ok := ev.Data.(map[string]any); ok {
			s.Movements.Add(1)
			s.Stats.OnMovement()
			s.Eye.OnMovement(p)
		}
	})

	// Hubs for the logical web: the distribution systems this deployment
	// actually runs. Listing slots that never register drew phantom green
	// hubs with no conversations.
	for _, addr := range distributionAddresses(gdsCityOf(opts), opts.GDSList) {
		for _, slot := range gdsSlots {
			if c.Sim.gdsAddr(slot) == addr {
				s.Eye.Hubs = append(s.Eye.Hubs, slot.Designator)
			}
		}
	}
	s.Eye.FlightPNRs = c.federatedFlightRecords
	s.Eye.FlightDCS = c.federatedFlightDCS
	// The prices live on the machines that sold or filled the records; the
	// core asks them for the legs in the air a few times a minute.
	s.Eye.Aloft = func([]string) int64 { return c.aloft.Load() }
	go c.pollAloft(ctx)

	fed := http.NewServeMux()
	c.Routes(fed)
	s.SetFederationHandler(fed)
	s.fedMu.Lock()
	s.invHandler = c.federatedInvariants
	s.fedMu.Unlock()

	s.Stats.Airborne = s.Eye.Airborne
	s.Stats.LinksUp = s.linksUp
	go s.Stats.Run(ctx.Done())

	s.ConsoleProxy = func(w http.ResponseWriter, r *http.Request, code string) bool {
		owner := c.ownerOf(code)
		if owner == "" {
			// Nobody has loaded the board yet, so the ownership map is
			// cold; warm it rather than 404 a working console.
			s.Fleet.WarmRemotes()
			owner = c.ownerOf(code)
		}
		if owner == "" {
			return false
		}
		return proxyPass(w, r, owner)
	}

	if s.airlineSrv != nil {
		// The core's lobby is every peer's carriers; a seat's requests go
		// to the machine that runs the carrier.
		fed := &federatedCarriers{seatWorld: seatWorld{s}, peers: func() []string {
			c.mu.Lock()
			defer c.mu.Unlock()
			var urls []string
			for _, p := range c.peers {
				urls = append(urls, p.URL)
			}
			sort.Strings(urls)
			return urls
		}}
		s.lobby = &lobbyCache{inner: fed}
		s.airlineSrv.SetWorld(s.lobby)
		go s.lobby.run(ctx, 10*time.Second)
	}
	s.Fleet.Remotes = c.remoteFleets
	s.Fleet.Owner = c.ownerOf
	s.Fleet.OnOwners = c.SetOwners
	s.Stats.SetQueueDepths(c.federatedQueues)
	go c.pollSummaries(ctx)
	go c.pollRevenue(ctx)
	// A world joined at the core reaches the machines that sell and fly:
	// every peer hears the hello and takes the other world's flights.
	s.onWorldJoined = func(h worldHello) {
		body, _ := json.Marshal(h)
		client := &http.Client{Timeout: 20 * time.Second}
		for _, p := range c.livePeers() {
			if resp, err := s.fedPost(client, p.URL+"/shard/world", body); err == nil {
				resp.Body.Close()
			} else {
				s.log.Warn("peer did not take the joined world", "peer", p.Name, "err", err)
			}
		}
	}
	// What one machine does to the day reaches every machine's copy of it.
	s.onEvent = func(ev worldEvent) {
		body, _ := json.Marshal(ev)
		client := &http.Client{Timeout: 20 * time.Second}
		for _, p := range c.livePeers() {
			if resp, err := s.fedPost(client, p.URL+"/shard/event", body); err == nil {
				resp.Body.Close()
			} else {
				s.log.Warn("peer did not take the event", "peer", p.Name, "kind", ev.Kind, "err", err)
			}
		}
	}
	// An event added to the day at the core reaches every machine's plan.
	s.onInject = func(ev nocEvent) {
		body, _ := json.Marshal(ev)
		client := &http.Client{Timeout: 20 * time.Second}
		for _, p := range c.livePeers() {
			if resp, err := s.fedPost(client, p.URL+"/shard/noc/inject", body); err == nil {
				resp.Body.Close()
			} else {
				s.log.Warn("peer did not take the event", "peer", p.Name, "err", err)
			}
		}
	}
	if opts.LiveWeather {
		go s.liveWeather(ctx)
	}
	go c.pollSettlement(ctx)
	s.restoreState(ctx)
	s.startReaders(ctx)
	return c, nil
}

// pollSettlement gathers what each shard's plan settled and installs the
// merged view on the core: the sums add, and each airline's row knows
// the machine that holds its file.
func (c *Core) pollSettlement(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	client := &http.Client{Timeout: 5 * time.Second}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		c.refreshSettlement(client)
	}
}

// refreshSettlement asks every shard for its settlement view and installs
// the merge; it reports how many shards answered.
func (c *Core) refreshSettlement(client *http.Client) int {
	views := map[string]settle.View{}
	var day time.Time
	for _, p := range c.livePeers() {
		if p.Role != "region" && p.Role != "gds" {
			continue
		}
		resp, err := client.Get(p.URL + "/settlement.json")
		if err != nil {
			continue
		}
		var v settle.View
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&v)
		resp.Body.Close()
		if err != nil || v.Summary == nil {
			continue
		}
		if day.IsZero() {
			day = v.Day
		}
		views[p.URL] = v
	}
	if len(views) > 0 {
		c.Sim.SetSettlement(settle.Merge(day, views))
	}
	// And the interline invoices, the same way.
	bills := map[string]interline.View{}
	for _, p := range c.livePeers() {
		if p.Role != "region" && p.Role != "gds" {
			continue
		}
		resp, err := client.Get(p.URL + "/billing.json")
		if err != nil {
			continue
		}
		var v interline.View
		err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&v)
		resp.Body.Close()
		if err != nil || v.Summary == nil {
			continue
		}
		bills[p.URL] = v
	}
	if len(bills) > 0 {
		c.Sim.SetBilling(interline.Merge(day, bills))
	}
	return len(views)
}

// Routes mounts the federation surface onto the core's console mux.
func (c *Core) Routes(mux *http.ServeMux) {
	// Only this world's machines call these, over the private network,
	// and every call presents the world's secret: a stranger's would name
	// a URL for the core to dial, set another carrier's token, or read a
	// region's saved seats with their tokens.
	mux.HandleFunc("POST /federation/register", c.Sim.requireSecret(c.register))
	mux.HandleFunc("POST /federation/token", c.Sim.requireSecret(c.token))
	mux.HandleFunc("POST /federation/event", c.Sim.requireSecret(c.Sim.serveEvent))
	mux.HandleFunc("/federation/state/{peer}", c.Sim.requireSecret(c.Sim.servePeerState))
	mux.HandleFunc("PUT /federation/recording/{id}", c.Sim.requireSecret(c.Sim.servePutRecording))
}

// token is a region asking the core's switches to demand (or stop
// demanding) a carrier's link token: the region claimed the carrier for
// someone's own node, and the switches are here.
func (c *Core) token(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Carrier string `json:"carrier"`
		Token   string `json:"token"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil || req.Carrier == "" {
		http.Error(w, "a token request names a carrier", http.StatusBadRequest)
		return
	}
	code := strings.ToUpper(req.Carrier)
	// A request with no token gives the carrier back to the world: the
	// switches ask for the token of the region's own tenant again.
	for _, sw := range c.Sim.Switches {
		sw.SetPeerToken(code, c.Sim.switchToken(code, req.Token))
	}
	c.Sim.externalMu.Lock()
	if req.Token == "" {
		delete(c.Sim.external, code)
		delete(c.Sim.claimToken, code)
	} else {
		c.Sim.external[code] = true
		c.Sim.claimToken[code] = req.Token
	}
	c.Sim.externalMu.Unlock()
	w.WriteHeader(http.StatusNoContent)
}

func (c *Core) register(w http.ResponseWriter, r *http.Request) {
	var reg registration
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&reg); err != nil {
		http.Error(w, "malformed registration", http.StatusBadRequest)
		return
	}
	if reg.Name == "" || reg.URL == "" {
		http.Error(w, "a peer needs a name and a url", http.StatusBadRequest)
		return
	}
	c.mu.Lock()
	c.peers[reg.Name] = reg
	c.seen[reg.Name] = time.Now()
	c.mu.Unlock()

	c.Sim.closedMu.Lock()
	closed := make([]string, 0, len(c.Sim.closed))
	for a := range c.Sim.closed {
		closed = append(closed, a)
	}
	c.Sim.closedMu.Unlock()
	sort.Strings(closed)

	wl := welcome{
		SwitchAddr:   rehost(c.Sim.Switch.Addr("link-net"), c.advertise),
		PublicSwitch: c.Sim.publicSwitch,
		MATIPAddrs:   map[string]string{},
		Warp:         c.Sim.clock.Warp(),
		Pos:          c.Sim.utcPos(time.Now()),
		Closed:       closed,
	}
	if c.Sim.econ != nil {
		wl.Day = c.Sim.utcDay()
	}
	wl.Fares = c.Sim.faresNow()
	if len(c.Sim.Switches) > 1 {
		wl.SwitchAddrs = map[string]string{}
	}
	for _, cr := range c.Sim.Manifest.Carriers {
		if cr.Transport == "matip" {
			wl.MATIPAddrs[cr.Designator] = rehost(c.Sim.switchAddrFor(cr), c.advertise)
		} else if wl.SwitchAddrs != nil {
			wl.SwitchAddrs[cr.Designator] = rehost(c.Sim.switchAddrFor(cr), c.advertise)
		}
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(wl) //nolint:errcheck
}

// rehost swaps a listener's bound host ("::" or loopback) for the address
// peers can actually dial.
func rehost(addr, advertise string) string {
	if advertise == "" {
		return addr
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return addr
	}
	return net.JoinHostPort(advertise, port)
}

// livePeers returns the peers heard from recently.
func (c *Core) livePeers() []registration {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []registration
	for name, reg := range c.peers {
		if time.Since(c.seen[name]) < 30*time.Second {
			out = append(out, reg)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func (c *Core) remoteFleets() []fleet.Remote {
	var out []fleet.Remote
	for _, p := range c.livePeers() {
		out = append(out, fleet.Remote{Name: p.Name, URL: p.URL})
	}
	return out
}

// ownerOf answers which peer's machine holds a node, for drill-down proxying.
func (c *Core) ownerOf(code string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nodeOwner[code]
}

// SetOwners records the code->peer map the fleet merge discovered.
func (c *Core) SetOwners(m map[string]string) {
	c.mu.Lock()
	c.nodeOwner = m
	c.mu.Unlock()
}

// pollRevenue federates what every leg was sold for: the distribution
// systems' ledgers, summed, handed to every region so the carriers'
// scorecards there read the sale rather than their own unpriced copy.
func (c *Core) pollRevenue(ctx context.Context) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	client := &http.Client{Timeout: 8 * time.Second}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		total := LegFeed{Revenue: map[string]int64{}, Seats: map[string]int{}, Accounts: map[string]revenue.Account{}, Agents: map[string]revenue.Agent{}}
		var regions []registration
		for _, p := range c.livePeers() {
			switch p.Role {
			case "gds":
				resp, err := client.Get(p.URL + "/shard/revenue.json")
				if err != nil {
					continue
				}
				var f LegFeed
				json.NewDecoder(resp.Body).Decode(&f) //nolint:errcheck
				resp.Body.Close()
				for k, v := range f.Revenue {
					total.Revenue[k] += v
				}
				for k, v := range f.Seats {
					total.Seats[k] += v
				}
				for c, a := range f.Accounts {
					sum := total.Accounts[c]
					sum.Merge(a)
					total.Accounts[c] = sum
				}
				for code, a := range f.Agents {
					sum := total.Agents[code]
					sum.Merge(a)
					total.Agents[code] = sum
				}
			case "region":
				regions = append(regions, p)
			}
		}
		if len(total.Revenue) == 0 && len(total.Seats) == 0 {
			continue
		}
		c.Sim.SetRevenueFeed(total)
		body, _ := json.Marshal(total)
		for _, p := range regions {
			resp, err := c.Sim.fedPost(client, p.URL+"/shard/revenue", body)
			if err != nil {
				continue
			}
			resp.Body.Close()
		}
	}
}

// pollSummaries keeps the core's instruments fed with the state that lives
// on other machines: booking totals, queue depths, halo counts.
func (c *Core) pollSummaries(ctx context.Context) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	client := &http.Client{Timeout: 2 * time.Second}
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		var bookings, revenue int64
		queues := map[string]int{}
		halos := map[string]int64{}
		for _, p := range c.livePeers() {
			resp, err := client.Get(p.URL + "/shard/summary.json")
			if err != nil {
				continue
			}
			var sum shardSummary
			err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&sum)
			resp.Body.Close()
			if err != nil {
				continue
			}
			bookings += sum.Bookings
			revenue += sum.Revenue
			for k, v := range sum.Queues {
				queues[k] += v
			}
			for k, v := range sum.Halos {
				halos[k] += v
			}
		}
		c.Sim.Eye.SetBookings(bookings)
		c.Sim.Eye.SetHaloCounts(halos)
		c.mu.Lock()
		delta := bookings - c.lastBookings
		c.lastBookings = bookings
		rdelta := revenue - c.lastRevenue
		c.lastRevenue = revenue
		c.latestQueues = queues
		c.mu.Unlock()
		c.Sim.Stats.AddBookings(delta)
		c.Sim.Stats.AddRevenue(rdelta)
	}
}

func (c *Core) federatedQueues() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := map[string]int{}
	for k, v := range c.latestQueues {
		out[k] = v
	}
	return out
}

// proxyPass forwards one request to a peer machine, path and query intact.
// It is for a machine of this deployment only: a region or a distribution
// system that registered with the link secret. The answer's type and a
// page's policy are passed on, and the request's headers go to the peer.
// A request to a joined world goes through proxyWorld.
func proxyPass(w http.ResponseWriter, r *http.Request, base string) bool {
	url := base + r.URL.Path
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	if strings.HasSuffix(r.URL.Path, "/events") || strings.Contains(r.Header.Get("Accept"), "text/event-stream") {
		// An event stream stays open: a reverse proxy that flushes as it
		// goes, for as long as the client does.
		target, err := neturl.Parse(base)
		if err != nil {
			return false
		}
		rp := httputil.NewSingleHostReverseProxy(target)
		rp.FlushInterval = -1
		rp.ServeHTTP(w, r)
		return true
	}
	client := &http.Client{Timeout: 30 * time.Second}
	var body io.Reader
	if r.Method == http.MethodPost {
		b, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(r.Context(), r.Method, url, body)
	if err != nil {
		return false
	}
	for _, h := range []string{"Content-Type", "X-Seat-Token", "Accept"} {
		if v := r.Header.Get(h); v != "" {
			req.Header.Set(h, v)
		}
	}
	var resp *http.Response
	resp, err = client.Do(req)
	if err != nil {
		http.Error(w, "the machine holding this node did not answer: "+err.Error(),
			http.StatusBadGateway)
		return true
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	// A page has the nonce of its own answer in its policy and on its
	// script elements. The policy goes with the page, or the browser runs
	// none of the page's scripts. The peer is a machine of this
	// deployment: the policy of a stranger's answer is never passed on.
	for _, h := range []string{"Content-Security-Policy", "X-Content-Type-Options", "Referrer-Policy"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	io.Copy(w, io.LimitReader(resp.Body, 16<<20)) //nolint:errcheck
	return true
}

// federatedFlightRecords fans the globe's drill-through out to the machines
// that hold bookings -- the carrier's own on its region, and the
// distribution systems' -- and merges what they hold, one row per locator.
func (c *Core) federatedFlightRecords(flight, board string) []eye.FlightRecord {
	client := &http.Client{Timeout: 2 * time.Second}
	var out []eye.FlightRecord
	seen := map[string]int{}
	for _, p := range c.livePeers() {
		if p.Role != "gds" && p.Role != "region" {
			continue
		}
		resp, err := client.Get(p.URL + "/shard/flight/" + flight + "?from=" + url.QueryEscape(board))
		if err != nil {
			continue
		}
		var recs []eye.FlightRecord
		err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&recs)
		resp.Body.Close()
		if err != nil {
			continue
		}
		for _, r := range recs {
			if j, dup := seen[r.Locator]; dup {
				// The same booking from two machines: keep whichever knows
				// what happened to it.
				if out[j].Queue == "" && r.Queue != "" {
					out[j] = r
				}
				continue
			}
			seen[r.Locator] = len(out)
			out = append(out, r)
		}
		if len(out) >= 200 {
			break
		}
	}
	return out
}

// federatedFlightDCS asks the machine that runs a flight's carrier what its
// departure control says about the flight. The ownership map the fleet
// board discovers is what says which machine that is.
func (c *Core) federatedFlightDCS(flight, board string) any {
	if len(flight) < 3 {
		return nil
	}
	owner := c.ownerOf(flight[:2])
	if owner == "" {
		return nil
	}
	c.mu.Lock()
	reg, ok := c.peers[owner]
	c.mu.Unlock()
	if !ok || reg.URL == "" {
		return nil
	}
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(reg.URL + "/shard/dcs/" + flight + "?from=" + url.QueryEscape(board))
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	var out any
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil {
		return nil
	}
	return out
}

// federate registers with the core and heartbeats forever, applying the
// warp and closed-airport state each beat carries. One mechanism is the
// whole control plane: liveness, time control and chaos propagate on the
// same pulse.
func federate(ctx context.Context, s *Sim, coreURL string, reg registration,
	onWelcome func(welcome), log *slog.Logger) (welcome, error) {

	client := &http.Client{Timeout: 4 * time.Second}
	call := func() (welcome, error) {
		body, _ := json.Marshal(reg)
		resp, err := s.fedPost(client, coreURL+"/federation/register", body)
		if err != nil {
			return welcome{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			return welcome{}, fmt.Errorf("core refused registration: %s: %s", resp.Status, b)
		}
		var wl welcome
		if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&wl); err != nil {
			return welcome{}, err
		}
		return wl, nil
	}

	// The first registration must succeed before anything dials a link;
	// the core may still be booting, so patience.
	var first welcome
	deadline := time.Now().Add(2 * time.Minute)
	for {
		wl, err := call()
		if err == nil {
			first = wl
			break
		}
		if time.Now().After(deadline) {
			return welcome{}, fmt.Errorf("the core never answered: %w", err)
		}
		log.Info("waiting for the core", "core", coreURL, "err", err)
		select {
		case <-ctx.Done():
			return welcome{}, ctx.Err()
		case <-time.After(3 * time.Second):
		}
	}
	apply := func(wl welcome) {
		// Follow the core's clock: its rate always, and its position when
		// this machine has drifted more than a sim-minute from it. Small
		// differences are the beat's own latency and re-anchoring on them
		// would make the day jitter.
		now := time.Now()
		drift := math.Abs(s.utcPos(now) - wl.Pos)
		if drift > 12*60 {
			drift = dayMinutes - drift // across midnight
		}
		if s.clock.Warp() != wl.Warp || drift > 1 {
			s.clock.Sync(now, wl.Pos, wl.Warp)
		}
		if s.econ != nil && wl.Day > s.utcDay() {
			s.setUTCDay(wl.Day)
		}
		s.loadFares(wl.Fares)
		nowClosed := map[string]bool{}
		for _, a := range wl.Closed {
			nowClosed[a] = true
		}
		s.closedMu.Lock()
		var opened, shut []string
		for a := range s.closed {
			if !nowClosed[a] {
				opened = append(opened, a)
			}
		}
		for a := range nowClosed {
			if !s.closed[a] {
				shut = append(shut, a)
			}
		}
		s.closed = nowClosed
		s.closedMu.Unlock()
		for _, a := range shut {
			log.Info("following core chaos: airport closed", "airport", a)
			go s.cancelFlightsTouching(a)
		}
		for _, a := range opened {
			log.Info("following core chaos: airport reopened", "airport", a)
		}
		if onWelcome != nil {
			onWelcome(wl)
		}
	}
	apply(first)

	go func() {
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if wl, err := call(); err == nil {
					apply(wl)
				}
			}
		}
	}()
	return first, nil
}

// shardRoutes serves the compact state the core's instruments poll, plus the
// full local fleet endpoints the core proxies drill-downs to.
func shardRoutes(mux *http.ServeMux, s *Sim, bookings, revenue func() int64) {
	bk := func() int64 {
		if bookings == nil {
			return 0
		}
		return bookings()
	}
	rev := func() int64 {
		if revenue == nil {
			return 0
		}
		return revenue()
	}
	s.Fleet.Routes(mux)
	mux.HandleFunc("/node/", s.serveNodeConsole)
	// The plan runs where the books are; the core merges what each shard
	// settled and proxies for the files.
	mux.HandleFunc("GET /settlement.json", s.serveSettlement)
	mux.HandleFunc("GET /dayplan.json", s.serveDayPlan)
	mux.HandleFunc("GET /carrier/{carrier}/pack", s.servePack)
	mux.HandleFunc("POST /carrier/{carrier}/claim", s.serveClaim)
	mux.HandleFunc("POST /carrier/{carrier}/unclaim", s.serveClaim)
	mux.HandleFunc("POST /carrier/{carrier}/node", s.serveNode)
	mux.HandleFunc("/shard/revenue.json", s.serveRevenue)
	mux.HandleFunc("/shard/revenue", s.serveRevenue)
	mux.HandleFunc("POST /shard/world", s.requireSecret(s.serveShardWorld))
	mux.HandleFunc("POST /shard/event", s.requireSecret(s.serveEvent))
	mux.HandleFunc("GET /worlds.json", s.serveWorlds)
	s.airlineSrv.Routes(mux)
	mux.HandleFunc("GET /settlement/", s.serveHOT)
	mux.HandleFunc("GET /billing.json", s.serveBilling)
	mux.HandleFunc("GET /billing/", s.serveInvoice)
	mux.HandleFunc("GET /ret/", s.serveRET)
	mux.HandleFunc("GET /shard/summary.json", func(w http.ResponseWriter, r *http.Request) {
		sum := shardSummary{Queues: map[string]int{}, Halos: map[string]int64{}}
		sum.Bookings = bk()
		sum.Revenue = rev()
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		for _, g := range s.GDSes {
			// Counts are one grouped query; only the schedule-change queue
			// is read item by item, for the airports its reasons name.
			counts, err := g.Store.QueueCounts(ctx)
			if err != nil {
				continue
			}
			for q, n := range counts {
				sum.Queues[q] += n
			}
			items, err := g.Store.ListQueue(ctx, jstore.QueueFilter{Queue: string(jstore.QueueScheduleChange)})
			if err != nil {
				continue
			}
			for _, it := range items {
				// Only cancellations light an airport; an equipment or time
				// change queues bookings too, and nothing has closed.
				if it.Code != "schedule_cnl" {
					continue
				}
				if apt := airportOfReason(it.Reason); apt != "" {
					sum.Halos[apt]++
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sum) //nolint:errcheck
	})
	mux.HandleFunc("GET /shard/flight/{flight}", func(w http.ResponseWriter, r *http.Request) {
		recs := s.flightRecords(strings.ToUpper(r.PathValue("flight")), strings.ToUpper(r.URL.Query().Get("from")))
		if recs == nil {
			recs = []eye.FlightRecord{}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(recs) //nolint:errcheck
	})
	mux.HandleFunc("POST /shard/aloft", func(w http.ResponseWriter, r *http.Request) {
		if !s.secretOK(r) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		var keys []string
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&keys); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]int64{"cents": s.Ledger.Sum(keys)}) //nolint:errcheck
	})
	mux.HandleFunc("GET /shard/dcs/{flight}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(s.flightDCS(strings.ToUpper(r.PathValue("flight")), strings.ToUpper(r.URL.Query().Get("from")))) //nolint:errcheck
	})
	mux.HandleFunc("GET /shard/invariants.json", s.serveInvariants)
	mux.HandleFunc("POST /shard/noc/inject", s.requireSecret(s.serveShardInject))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("ok")) //nolint:errcheck
	})
}

// airportOfReason digs the board point out of a schedule-change reason line,
// e.g. "BA0117 Y 16DEC LHR-JFK ...": the fourth field's first half.
func airportOfReason(reason string) string {
	f := strings.Fields(reason)
	if len(f) < 4 {
		return ""
	}
	if i := strings.IndexByte(f[3], '-'); i == 3 {
		return f[3][:3]
	}
	return ""
}

// distributionAddresses maps GDS designators to their teletype addresses.
// An empty list means every slot -- the single-box default -- but a
// deployment running three channels must not have its tenants broadcasting
// availability at two that do not exist: every such message is an
// undeliverable the switch retries forever.
func distributionAddresses(city string, list []string) []string {
	if len(list) == 0 {
		for _, slot := range gdsSlots {
			list = append(list, slot.Designator)
		}
	}
	var out []string
	for _, d := range list {
		for _, slot := range gdsSlots {
			if slot.Designator == d {
				out = append(out, gdsAddressIn(city, slot))
			}
		}
	}
	return out
}

// GDSMachine is one distribution system on a machine of its own.
type GDSMachine struct {
	Sim  *Sim
	Node *GDSNode
	Mux  *http.ServeMux
}

// BootGDS stands up one distribution system that dials the core's switch,
// runs its share of demand, and serves its console and shard state.
func BootGDS(ctx context.Context, m *world.Manifest, opts Options,
	coreURL, selfURL, designator string) (*GDSMachine, error) {

	if err := severalMachines(m, "gds"); err != nil {
		return nil, err
	}
	opts.NoGDS = true // bootBase builds none; this machine builds its own one
	opts.crewFor = func(string) bool { return false }
	s, err := bootBase(ctx, m, opts, false)
	if err != nil {
		return nil, err
	}
	var slot *struct{ Designator, City, Name string }
	for i := range gdsSlots {
		if gdsSlots[i].Designator == designator {
			slot = &gdsSlots[i]
		}
	}
	if slot == nil {
		return nil, fmt.Errorf("no GDS slot %q", designator)
	}

	wl, err := federate(ctx, s, coreURL,
		registration{Role: "gds", Name: designator, URL: selfURL}, nil, s.log)
	if err != nil {
		s.Stop()
		return nil, err
	}
	s.externalMu.Lock()
	s.coreURL = coreURL
	s.externalMu.Unlock()

	g := &GDSNode{Designator: slot.Designator, Address: s.gdsAddr(*slot), Name: slot.Name}
	s.GDSes = []*GDSNode{g}
	s.Eye.Hubs = []string{designator}
	gdsStore, err := s.gdsStores(ctx, opts.GDSDSN, opts.MaxMessages)
	if err != nil {
		return nil, err
	}
	if err := s.buildGDSNode(ctx, m, g, wl.SwitchAddr, gdsStore, false, s.log); err != nil {
		s.Stop()
		return nil, err
	}
	s.GDS, s.GDSStore = g.GW, g.Store
	s.Fleet.Add(ctx, g.Designator, g.Name, fleet.KindGDS, "", "", "", 0, g.Store, nil)
	s.irops = append(s.irops, s.startIROPS(ctx, g, opts.IROPSInterval, s.log.With("node", strings.ToLower(g.Designator))))
	sweeper := &queue.Sweeper{
		Records: g.Store, Queues: g.GW.Queues,
		Log: s.log.With("node", strings.ToLower(g.Designator)), Cancel: g.GW,
	}
	go sweeper.Run(ctx, 30*time.Second)
	s.mountConsole(g.Designator, &api.Server{
		Gateway: g.GW, Store: g.Store, Bus: g.Bus,
		Log: s.log.With("console", g.Designator), Console: true,
	})

	mux := http.NewServeMux()
	// The summary's booking count is the same number the single-box panel
	// shows: record events at this distribution system, fed off its own bus
	// -- demand, console bookings and NDC alike.
	shardRoutes(mux, s, s.Stats.BookingsTotal, s.Stats.RevenueTotal)
	s.StartSettling(opts.SettleEvery)
	s.startReaders(ctx)
	return &GDSMachine{Sim: s, Node: g, Mux: mux}, nil
}

// RegionMachine is one shard of the carrier world.
type RegionMachine struct {
	Sim *Sim
	Mux *http.ServeMux
}

// BootRegion stands up this shard's tenants, dialling the core's switch, and
// flies their slice of the day.
func BootRegion(ctx context.Context, m *world.Manifest, opts Options,
	coreURL, selfURL string, shard, shards int) (*RegionMachine, error) {

	if err := severalMachines(m, "region"); err != nil {
		return nil, err
	}
	opts.NoGDS = true
	// A region staffs the carriers it flies.
	opts.crewFor = func(code string) bool { return ShardOf(code, shards) == shard }
	s, err := bootBase(ctx, m, opts, false)
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("region%d", shard)
	wl, err := federate(ctx, s, coreURL,
		registration{Role: "region", Name: name, URL: selfURL}, nil, s.log)
	if err != nil {
		s.Stop()
		return nil, err
	}
	s.externalMu.Lock()
	s.coreURL = coreURL
	s.externalMu.Unlock()

	capacity := opts.Capacity
	if capacity <= 0 {
		capacity = 100000
	}
	partners := partnerAddresses(m.Carriers, s.timetables())
	flightsByFrom := indexByFrom(s.timetables())
	distribution := distributionAddresses(gdsCityOf(opts), opts.GDSList)
	tenantMsgs := opts.TenantMaxMessages
	if tenantMsgs == 0 {
		tenantMsgs = opts.MaxMessages
	}
	tenantStore, err := s.tenantStores(ctx, opts, tenantMsgs)
	if err != nil {
		s.Stop()
		return nil, err
	}
	if err := s.startNetworks(ctx, shard%networkShards, wl.SwitchAddr, s.log); err != nil {
		s.Stop()
		return nil, err
	}
	s.Fleet.Add(ctx, s.DSP.Name, "datalink provider", fleet.KindNetwork, "typeb", "", "", 0, s.DSP.Store, s.DSP.Bus)
	s.Fleet.Add(ctx, s.ANSP.Name, "air navigation services", fleet.KindNetwork, "aftn", "", "", 0, s.ANSP.Store, s.ANSP.Bus)
	mine := 0
	for _, c := range m.Carriers {
		if s.external[c.Designator] {
			continue
		}
		if ShardOf(c.Designator, shards) != shard {
			continue
		}
		mine++
		tenantBus := gateway.NewBus(64)
		s.tapTenantRevenue(ctx, c.Designator, tenantBus)
		switchAddr := wl.SwitchAddr
		if a, ok := wl.SwitchAddrs[c.Designator]; ok {
			switchAddr = a
		}
		s.rememberSwitch(c.Designator, switchAddr, wl.PublicSwitch, coreURL)
		if c.Transport == "matip" {
			addr, ok := wl.MATIPAddrs[c.Designator]
			if !ok {
				s.Stop()
				return nil, fmt.Errorf("the core offers no MATIP listener for %s", c.Designator)
			}
			switchAddr = addr
		}
		tenantMaxMsgs, tenantMaxRecs := opts.TenantMaxMessages, opts.TenantMaxRecords
		if tenantMaxMsgs == 0 {
			tenantMaxMsgs = opts.MaxMessages
		}
		if tenantMaxRecs == 0 {
			tenantMaxRecs = opts.MaxRecords
		}
		t, err := host.Start(ctx, c, s.timetable(c.Designator), host.Options{
			Coupons:               couponsFor(opts),
			SwitchAddr:            switchAddr,
			LinkToken:             linkToken(linkSecretOf(opts), c.Designator),
			DayPos:                func() float64 { return s.posOf(c.Designator, time.Now()) },
			ClockRuns:             func() bool { return s.clock == nil || s.clock.Warp() > 0 },
			PartnerRoom:           s.partnerRoom,
			Tariff:                s.tariff,
			Miles:                 s.tariff.Miles,
			ChannelCost:           s.channelCost,
			WatchAddress:          s.watcher(),
			DistributionAddresses: distribution,
			PartnerAddresses:      partners[c.Designator],
			Interline:             interlineFor(c.Designator, partners, m.Carriers, flightsByFrom),
			Border:                govPeer(shard % networkShards),
			CountryOf:             s.countryOf,
			Brands:                s.ladderFor,
			Loyalty:               s.loyal.Load(),
			Capacity:              capacity,
			BookingDate:           s.dateOf(c.Designator),
			MaxMessages:           tenantMaxMsgs,
			MaxRecords:            tenantMaxRecs,
			AVSInterval:           opts.AVSInterval,
			InboundDelay:          s.inboundDelay,
			InboundCancelled:      s.inboundCancelled,
			DayOfWeek:             func(date time.Time) (time.Weekday, bool) { return s.weekdayOf(c.Designator, date) },
			Connect:               s.connectTime,
			DepartureDelay:        s.departureDelay,
			DelayCodes:            s.delayCodes,
			Learned:               s.learned,
			Authorized:            s.authorized,
			MostAuthorized:        s.mostAuthorized,
			Shown:                 s.shown,
			RushDecision:          s.askRush,
			ICAO:                  s.icaoOf,
			Operators:             s.operators,
			Store:                 tenantStore(c.Designator),
			Bus:                   tenantBus,
			Log:                   s.log,
		})
		if err != nil {
			s.Stop()
			return nil, fmt.Errorf("start carrier %s: %w", c.Designator, err)
		}
		t.SetDay(s.dateOf(c.Designator))
		s.wireReaccommodation(t)
		s.Tenants[c.Designator] = t
		s.Fleet.Add(ctx, c.Designator, c.Name, fleet.KindCarrier,
			c.Format, c.Transport, c.Hub, len(s.timetable(c.Designator)), t.Store, tenantBus)
		s.mountConsole(c.Designator, tenantConsole(t, tenantBus, s.log.With("console", c.Designator)))
	}
	// The board's link dots and sever buttons for this shard's rows come
	// from the tenants themselves: a region has no switch to count sessions,
	// but it knows which circuits it has deliberately cut.
	s.Fleet.LivePeers = func() []string {
		var up []string
		for code, t := range s.Tenants {
			if !t.Severed() {
				up = append(up, code)
			}
		}
		return up
	}
	s.Fleet.LinkControl = s.LinkControl
	s.log.Info("region up", "shard", shard, "of", shards, "carriers", mine)

	mux := http.NewServeMux()
	shardRoutes(mux, s, nil, nil)
	s.StartSettling(opts.SettleEvery)
	if s.state == nil {
		// No volume of its own: the region keeps what a restart must not
		// forget at the core, under its name.
		s.state = &stateKeeper{coreURL: coreURL, name: fmt.Sprintf("region%d", shard)}
	} else {
		s.state.coreURL, s.state.name = coreURL, fmt.Sprintf("region%d", shard)
	}
	s.restoreState(ctx)
	s.startReaders(ctx)
	return &RegionMachine{Sim: s, Mux: mux}, nil
}
