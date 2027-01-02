// Command skyd boots a world.
//
// It reads a compiled manifest and stands the topology up the way the real
// one is shaped: a message switch in the middle (a Jetway node in relay
// mode), carrier reservation systems as tenants each dialling one circuit,
// and a GDS reaching every carrier through its single switch link -- AIRIMP
// over Type B and PADIS over EDIFACT, routed either way. All of it over real
// TCP on loopback.
//
//	worldc -countries "United Kingdom,France" -o europe.json
//	skyd -world europe.json -carriers 12 -demand 60 -warp 240
//
// The flight day runs against the wall clock multiplied by -warp; -demand
// books continuously at roughly that many bookings per minute. The switch's
// console is Jetway's own, where every message can be opened field by field.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/adamf/wholesky/internal/sim"
	"github.com/adamf/wholesky/internal/ui"
	"github.com/adamf/wholesky/internal/world"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "skyd:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		worldPath  = flag.String("world", "world.json", "compiled manifest to boot")
		switches   = flag.Int("switches", 1, "message switches in the fabric, 1 or 2; two are joined by a trunk and carriers are homed on one by hash")
		ssimPath   = flag.String("ssim", "", "take the day's schedule from this SSIM chapter 7 file instead of the manifest's flights")
		carriers   = flag.Int("carriers", 12, "how many carriers to run, largest first; 0 for all")
		coupons    = flag.String("coupons", "", "when each carrier's departure control changes the coupons of its passengers' tickets: \"each step\" (check-in, the gate and the door), \"the door\" (1 write for each booking of a flight, from open to flown), or \"never\"; empty is each step for books in memory and the door with -tenant-dsn")
		regionals  = flag.String("regionals", "", "which carrier has the flights a regional carrier flies for another: mainline puts each under the carrier that sells it, with the regional's aircraft, crews and callsign, and counts the largest carriers after that; empty leaves the regional an airline of its own")
		calendar   = flag.Bool("calendar", true, "the days of the week and the months count: a flight flies on its days, and the travellers of a day follow its day of the week and its month; false flies each flight each day with the same travellers. A world on several machines has no 1 calendar: see docs/known-defects.md")
		warp       = flag.Int("warp", 60, "sim minutes per real minute for the flight day")
		demand     = flag.Int("demand", 30, "bookings per minute; 0 disables demand")
		seed       = flag.Int64("seed", 1, "demand seed")
		console    = flag.String("console", "127.0.0.1:8090", "switch console address")
		maxMsgs    = flag.Int("max-messages", 20000, "message-log cap per node; 0 is unbounded")
		maxRecs    = flag.Int("max-records", 20000, "record cap per node; 0 is unbounded")
		tMaxMsgs   = flag.Int("tenant-max-messages", 0, "message cap per carrier tenant; 0 inherits -max-messages")
		tMaxRecs   = flag.Int("tenant-max-records", 0, "record cap per carrier tenant; 0 inherits -max-records")
		avsEvery   = flag.Duration("avs-interval", 0, "availability rebroadcast interval; 0 uses the default")
		external   = flag.String("external", "", "carriers this world does not run itself, comma-separated: someone's own jetway node dials in as each, with the token from /carrier/XX/pack")
		pubSwitch  = flag.String("public-switch", "", "the switch address external nodes dial, when not the listener's own (host:port)")
		worldName  = flag.String("world-name", "", "this world's name to the worlds it joins")
		worldCode  = flag.String("world-code", "", "this world's first switch designator, e.g. 1Z; 1X unless set, and joined worlds must differ")
		worldCity  = flag.String("world-city", "", "the city in this world's distribution systems' addresses, e.g. MAD; the slots' own unless set, and joined worlds must differ")
		publicURL  = flag.String("public-url", "", "where other worlds reach this one's HTTP, for the manifest and the handshake")
		peerWorld  = flag.String("peer-world", "", "worlds to join at boot, by URL, comma-separated")
		wantMoves  = flag.Bool("want-peer-movements", false, "ask joined worlds to copy their carriers' movements to this world's globe; a big world's stream is heavy")
		privPeers  = flag.Bool("allow-private-peers", false, "let peer worlds and players' nodes live on private or loopback addresses (a test or a gate on one machine); off, a URL a stranger gives is fetched only if the internet could reach it")
		stateFile  = flag.String("state", os.Getenv("SKYD_STATE"), "file where seats, claims, nodes and joined worlds survive a restart, with the day that the world is flying in 2 files beside it and the audit in a third; empty keeps them in memory")
		keepDays   = flag.Int("keep-days", 0, "how many closed days the world keeps in memory for the export and for the reader of the audit, with the day that it flies; 0 is 2, and a number below 0 keeps no closed day")
		linkPort   = flag.Int("link-port", 0, "port the first switch's subscriber listener binds (the second's is one higher); 0 picks a free port")
		linkSecret = flag.String("link-secret", os.Getenv("SKYD_LINK_SECRET"), "keys external carriers' link tokens; random per boot when empty")
		decision   = flag.Duration("decision-window", 0, "how long a seat running a carrier has to answer a decision before the autopilot's default; 0 is 45s")
		noCrew     = flag.Bool("no-crew", false, "fly with any crew and reserves at every hub: no rosters, agreements or labour (saves memory on the whole sky)")
		nocAuto    = flag.Bool("noc-autopilot", false, "every carrier's operations centre projects forecast weather and acts on the cheapest policy, not only those run by a seat")
		nocTrials  = flag.Int("noc-trials", 120, "plays of the day in each live projection")
		dayFlag    = flag.String("day", "", "the day and month the world sells and flies, MM-DD, taken as the next such date; who comes for a flight and what breaks are drawn from the date, so a named day is the same each time; empty is the recorded day of a replay, or 30 days from now")
		econStart  = flag.String("economy-start", "", "the calendar date of the world's first day, YYYY-MM-DD: jet fuel costs what it cost on that date while the record lasts (from 1990-04-02), so 2008-01-02 lives the 2008 spike; empty starts on the day the world sells")
		startAt    = flag.Int("start-minute", -1, "the minute of the world's day at which its clock starts, 0 to 1439: 1200 starts the world at 20:00 UTC of its day, whatever the hour of the wall clock; the default is the minute that the wall clock gives, on which each process and each restart of a world agree")
		liveWx     = flag.Bool("live-weather", false, "add the real terminal forecasts of the busiest airports (aviationweather.gov) to the day; meaningful at -warp 1")
		gdsCount   = flag.Int("gds", 0, "how many distribution systems to run; 0 runs all five")
		statsSnap  = flag.String("stats-snapshot", "", "persist the stats rings here across restarts; empty disables")
		pprofAddr  = flag.String("pprof", "", "serve net/http/pprof here (e.g. 127.0.0.1:6060); empty disables")
		stallDir   = flag.String("stall-dir", "", "a directory where the world writes what each goroutine does when the day's loop has not turned for 30 seconds; empty writes none")
		verbose    = flag.Bool("v", false, "debug logging")

		role      = flag.String("role", "all", "all | core | gds | region: which slice of the world this machine runs")
		coreURL   = flag.String("core-url", "", "gds/region: the core machine's HTTP base, e.g. http://core.process.app.internal:8080")
		selfURL   = flag.String("self-url", "", "gds/region: this machine's HTTP base as the core can reach it")
		advertise = flag.String("advertise", "", "core: the hostname peers dial for switch links")
		gdsDesig  = flag.String("gds-designator", "", "gds: which distribution system this machine runs, e.g. 1G")
		shard     = flag.Int("shard", 0, "region: this machine's shard index")
		shards    = flag.Int("shards", 1, "region: how many region shards exist")
		linkBind  = flag.String("link-bind", "", "core: host the switch listeners bind; empty binds loopback")
		gdsList   = flag.String("gds-list", "", "region: comma-separated designators of the GDSes this deployment runs; empty means all five")
		memLimit  = flag.String("memlimit", "", "soft memory limit for the Go runtime, e.g. 3200MiB; empty leaves GOMEMLIMIT alone")
		brands    = flag.Bool("brands", true, "each carrier sells its main cabin as its default ladder of brands (basic, main, flex); false sells each class at its fare as filed, until a seat sets a ladder")
		loyaltyOn = flag.Bool("loyalty", true, "each carrier runs its frequent flyer programme: members earn miles and book awards, and the airport ranks and upgrades them; it needs -fill")
		groupsOn  = flag.Bool("groups", true, "groups of 10 or more ask each carrier for space on the next day's flights, and the seat that holds pricing answers each; it needs -fill")
		fillLF    = flag.Float64("fill", 0, "the load that the day's flights fly, as a carrier's report has it: the share of the seats with a passenger who comes. The advance sales write the bookings for that load into the carriers' books before the day runs and after each purge, and about 1 booking in 12 is of a passenger who does not come; 0 fills nothing (use with -tenant-dsn on a big world)")
		fillWork  = flag.Int("fill-workers", 0, "with -fill: how many carriers' books are written at one time; 0 is one for each processor, 1 writes them one after another and needs the least memory")
		refill    = flag.Bool("refill", false, "purge and refill the day at boot even if the books already hold it (to change -fill on a running world)")
		burnIn    = flag.Int("rm-burn-in", 21, "with -fill: days of booking windows a world with no revenue management record sells, writing nothing, before its first day, so the carriers start with limits learned from their own flights; 0 starts them on the tariff's fixed limits")
		noRM      = flag.Bool("no-rm-memory", false, "with -fill: carriers keep no record of their flights and sell every day under the tariff's fixed class limits")
		sellDays  = flag.Int("sell-days", 1, "how many dates demand books for, from the day before the flown one; 1 sells only the day the world flies")
		gdsDSN    = flag.String("gds-dsn", "", "all/gds: Postgres DSN backing every distribution system's records (one database, one node per system; $ENV names a variable)")
		tenantDSN = flag.String("tenant-dsn", "", "all/region: Postgres DSN backing every carrier tenant's records (one database, one node per carrier, purged each sim day); $NAME reads the environment")
	)
	flag.Parse()
	if *pprofAddr != "" {
		// Profiles are the operator's, over ssh: the listener refuses any
		// address the network could reach, and carries nothing else.
		if host, _, err := net.SplitHostPort(*pprofAddr); err != nil || host == "" || (host != "localhost" && (net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback())) {
			slog.Error("-pprof must bind a loopback address", "addr", *pprofAddr)
			os.Exit(2)
		}
		go func() {
			srv := &http.Server{Addr: *pprofAddr, Handler: profiles(), ReadHeaderTimeout: 10 * time.Second}
			if err := srv.ListenAndServe(); err != nil {
				slog.Error("pprof listener ended", "err", err)
			}
		}()
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	if given(flag.CommandLine, "link-secret") {
		// An argument of a process is in the list of processes, which each
		// user of the machine reads.
		log.Warn("the link secret is on the command line, where each user of this machine can read it: give it in SKYD_LINK_SECRET")
	}

	b, err := os.ReadFile(*worldPath)
	if err != nil {
		return err
	}
	var m world.Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return fmt.Errorf("manifest %s: %w", *worldPath, err)
	}
	if *liveWx {
		// Live weather asks for stations by ICAO code; a world compiled
		// before airports carried them gets them from the data.
		if n, err := world.FillICAO(&m, "data"); err == nil && n > 0 {
			log.Info("ICAO codes filled from data/airports.dat", "airports", n)
		}
	}
	if *ssimPath != "" && m.Clock == world.ClockLocal {
		return fmt.Errorf("-ssim: the manifest %s is by the local clock, and the flights of a schedule file have the minutes of the UTC day; use a manifest by the UTC clock with -ssim", *worldPath)
	}
	if *ssimPath != "" {
		// The schedule as the industry files it, in place of the compiler's:
		// airports and carriers still come from the manifest, the flights
		// from the file.
		sf, err := os.Open(*ssimPath)
		if err != nil {
			return err
		}
		flights, err := world.LoadSSIM(sf, &m)
		sf.Close()
		if err != nil {
			return fmt.Errorf("schedule %s: %w", *ssimPath, err)
		}
		m.Flights = flights
		log.Info("schedule from SSIM", "file", *ssimPath, "flights", len(flights))
	}
	sort.Slice(m.Carriers, func(i, j int) bool { return m.Carriers[i].Routes > m.Carriers[j].Routes })

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *memLimit != "" {
		if n, err := parseByteSize(*memLimit); err == nil {
			debug.SetMemoryLimit(n)
		} else {
			return fmt.Errorf("bad -memlimit: %w", err)
		}
	}
	var startMinute *float64
	if *startAt >= 0 {
		at := float64(*startAt)
		startMinute = &at
	}
	opts := sim.Options{
		StartMinute: startMinute,
		StallDir:    *stallDir,
		Carriers:    *carriers, Console: *console, Warp: *warp, Log: log, Switches: *switches, DecisionWindow: *decision, NoCrew: *noCrew, Calendar: *calendar, NOCAutopilot: *nocAuto, NOCTrials: *nocTrials, LiveWeather: *liveWx, EconomyStart: parseDay(*econStart), Day: parseMonthDay(*dayFlag), External: splitList(*external), PublicSwitch: *pubSwitch, LinkPort: *linkPort, WorldName: *worldName, WorldCode: *worldCode, WorldCity: *worldCity, PublicURL: *publicURL, PeerWorlds: splitList(*peerWorld), WantPeerMovements: *wantMoves, AllowPrivatePeers: *privPeers, StateFile: *stateFile, KeepDays: *keepDays, LinkSecret: *linkSecret,
		MaxMessages: *maxMsgs, MaxRecords: *maxRecs, AVSInterval: *avsEvery,
		TenantMaxMessages: *tMaxMsgs, TenantMaxRecords: *tMaxRecs,
		GDSCount:        *gdsCount,
		StatsSnapshot:   *statsSnap,
		LinkBind:        *linkBind,
		TenantDSN:       *tenantDSN,
		GDSDSN:          *gdsDSN,
		SellDays:        *sellDays,
		Fill:            *fillLF,
		NoBrands:        !*brands,
		Groups:          *groupsOn,
		Loyalty:         *loyaltyOn,
		FillWorkers:     *fillWork,
		FillSeed:        *seed,
		Refill:          *refill,
		BurnIn:          *burnIn,
		NoRevenueMemory: *noRM,
		Regionals:       *regionals,
		Coupons:         *coupons,
	}
	if *gdsList != "" {
		for _, d := range strings.Split(*gdsList, ",") {
			if d = strings.TrimSpace(strings.ToUpper(d)); d != "" {
				opts.GDSList = append(opts.GDSList, d)
			}
		}
	}
	self := *selfURL
	if self == "" {
		if id := os.Getenv("FLY_MACHINE_ID"); id != "" && os.Getenv("FLY_APP_NAME") != "" {
			self = "http://" + id + ".vm." + os.Getenv("FLY_APP_NAME") + ".internal:8080"
		}
	}

	if *calendar && *role != "all" {
		// Each machine counts its own days, and a machine that flies no
		// day does not count at all (docs/known-defects.md).
		log.Warn("the calendar is for a world on 1 machine: this machine has the days of the week of its own start", "role", *role)
	}
	switch *role {
	case "all":
		// One machine runs the whole world, and the world takes its own
		// schedule changes: when a service a carrier ordered comes due, it
		// ends the day, stops, and starts again with the service flying.
		return sim.Run(ctx, &m, opts, func(ctx context.Context, s *sim.Sim) {
			total := 0
			for _, fs := range s.Flights {
				total += len(fs)
			}
			log.Info("fabric up", "links", len(s.Switch.LivePeers()),
				"flights_in_the_schedule", total,
				"console", "http://"+*console, "eye", "http://"+*console+"/eye")
			go s.FlyDay(ctx)
			go s.Demand(ctx, *demand, *seed)
			go watch(ctx, log, s.RunStats) //nolint:errcheck
		})

	case "core":
		c, err := sim.BootCore(ctx, &m, opts, *advertise)
		if err != nil {
			return err
		}
		defer c.Sim.Stop()
		log.Info("core up", "console", "http://"+*console,
			"advertise", *advertise)
		return watch(ctx, log, c.Sim.RunStats)

	case "gds":
		if *gdsDesig == "" || *coreURL == "" {
			return fmt.Errorf("-role gds needs -gds-designator and -core-url")
		}
		g, err := sim.BootGDS(ctx, &m, opts, *coreURL, self, *gdsDesig)
		if err != nil {
			return err
		}
		defer g.Sim.Stop()
		go g.Sim.Demand(ctx, *demand, *seed)
		log.Info("gds up", "designator", *gdsDesig, "core", *coreURL, "self", self)
		return serveAndWatch(ctx, log, *console, g.Mux, func() []any {
			return []any{"booked", g.Sim.DemBooked.Load(), "pos", g.Sim.Pos(), "warp", g.Sim.Warp()}
		})

	case "region":
		if *coreURL == "" {
			return fmt.Errorf("-role region needs -core-url")
		}
		r, err := sim.BootRegion(ctx, &m, opts, *coreURL, self, *shard, *shards)
		if err != nil {
			return err
		}
		defer r.Sim.Stop()
		go r.Sim.FlyDay(ctx)
		log.Info("region up", "shard", *shard, "core", *coreURL, "self", self)
		return serveAndWatch(ctx, log, *console, r.Mux, func() []any {
			return append([]any{"tenants", len(r.Sim.Tenants)}, r.Sim.RunStats()...)
		})
	}
	return fmt.Errorf("unknown role %q", *role)
}

// parseByteSize reads "3200MiB" style limits.
func parseByteSize(s string) (int64, error) {
	mult := int64(1)
	switch {
	case strings.HasSuffix(s, "GiB"):
		mult, s = 1<<30, strings.TrimSuffix(s, "GiB")
	case strings.HasSuffix(s, "MiB"):
		mult, s = 1<<20, strings.TrimSuffix(s, "MiB")
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, err
	}
	return n * mult, nil
}

// watch is the run loop: a heartbeat log until the context ends.
func watch(ctx context.Context, log *slog.Logger, snap func() []any) error {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			log.Info("stopped")
			return nil
		case <-tick.C:
			log.Info("sky", snap()...)
		}
	}
}

// serveAndWatch serves a machine-local mux and heartbeats.
func serveAndWatch(ctx context.Context, log *slog.Logger, addr string,
	mux *http.ServeMux, snap func() []any) error {
	// Headers, then the body, then the idle keep-alive each have a bound;
	// no WriteTimeout, because the event streams are meant to stay open.
	// Each answer of the machine has the headers of ui.Secure: no guess
	// of a type, and a policy that runs nothing from an answer that is
	// not a page.
	srv := &http.Server{Addr: addr, Handler: ui.Secure(mux), ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout: 60 * time.Second, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 64 << 10}
	go func() {
		<-ctx.Done()
		shctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(shctx) //nolint:errcheck
	}()
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Error("shard http stopped", "err", err)
		}
	}()
	return watch(ctx, log, snap)
}

// splitList is a comma-separated flag as a list, blanks dropped.
func splitList(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// parseMonthDay reads an MM-DD day; anything else is the zero time. The
// year is a leap year, so that 02-29 is a day.
func parseMonthDay(s string) time.Time {
	t, err := time.Parse("2006-01-02", "2000-"+strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}

// parseDay reads a YYYY-MM-DD date; anything else is the zero time.
func parseDay(s string) time.Time {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
	if err != nil {
		return time.Time{}
	}
	return t
}
