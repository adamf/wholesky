# wholesky

wholesky simulates one day of passenger aviation for the whole Earth on
[Jetway](https://github.com/adamf/jetway): every scheduled flight, every
booking, and every Type B and EDIFACT message that the flights and
bookings need, crossing TCP sockets.

I built it to find out what breaks when the systems are separate and talk
only by message. Every time the world got bigger, it found bugs in Jetway.
Each fix is in Jetway, and wholesky now pins Jetway v0.1.147.

**The hosted demos are not running at present.** The machines were
stopped in September 2026.
[A day in the seat](https://wholesky.io/replay/day.html) plays a recorded
run in the browser. [Running it](#running-it) starts a world of your own
with 3 commands.

With no filter, `worldc` compiles the whole sky: 518 carriers, 2,883
airports and 103,688 flights a day. This is about the number of flights
flown worldwide each day. In a world that you run, `/eye` shows the Eye,
the view of the whole sky.

The bar at the top shows the messages per second, the number of
aircraft airborne, and the simulation clock. The clock has speed controls.
You can pause the day or run it at 10 hours a minute. The "what is this?"
legend names every mark. Click an aircraft to see everything that the
carrier knows about it.

![The globe: 14,000 aircraft in the morning banks, a flight opened to show its passengers, and an airport closing](docs/the-globe.gif)

The flight panel shows a single departure as the carrier sees it. The
panel reads its data live from the systems that hold the flight. It does
not read from the map. The panel shows:

- The schedule. On a recorded day, it also shows what happened to the
  flight: the delay by attributed cause, the cancellation code, and the
  diversion.
- The clock of departure control, the parts and amendments of the name
  list, and the counts.
- The seat map by cabin, the special service requests and connections,
  and the alerts that a supervisor sees.
- The load and the loadsheet, after the door has closed.
- The callsign and the International Civil Aviation Organization (ICAO)
  type from the operations desk.
- Whether the desk sent the flight plan, and the replies from the towers.
- The manifest, name by name, with the seat, status and bags of each
  passenger.
- The bookings behind those names, under the locators that the selling
  channels gave them. Each booking is one click from the record.

The panel queries the carrier's book first, because a distribution
system's ledger is bounded and turns over in minutes at this volume. When
the carrier runs on another machine, the panel sends the query to that
machine.

![The flight panel: a single departure as the carrier's systems hold it, from the schedule to the loadsheet](docs/the-flight.jpg)

The globe has a second mode, **net**, which shows the logical graph of
which systems converse with which. The switch does not appear in
the graph, because it only relays messages. Every relayed message carries
the id of the inbound message that it forwards. The Eye uses this id to
resolve each relay to a conversation between a source and a destination.
The conversations are between carriers and the distribution systems, and
between carriers and their interline partners. Carriers broadcast
availability to their interline partners, as they do in the airline
industry.

The net mode has two layouts of the same graph. The **web** layout is
force-directed. The messages act as springs, and the springs pull regional
communities together. The layout receives no geography, but China appears
upper-left, the Americas upper-right and Europe below. The **ring** layout
draws the conversations as chords.

The conversations with the distribution systems are drawn faint, and the
conversations between carriers are drawn at full weight. Drag to pan. Scroll to zoom. Click a node to open its
console.

![The web layout of the world's interline conversations](docs/the-web.gif)

**Every node has a console.** The whole sky with three distribution
systems has 522 Jetway systems: the switch, the distribution systems and
518 carriers. Each system serves the full Jetway
console at `/node/{code}/` under its own identity. Open `/node/FR/` to see
Ryanair's reservation system, with its own message tape, records and
queues. The core proxies each console from the machine that runs the
system.

Anyone can read a console. Only the carrier's seat holder can book, cancel
and board from it, as the airline. [docs/security.md](docs/security.md)
lists what a stranger can and cannot do.

**Every run is recorded.** A seat's recording holds the
decisions sent to the seat, the answers, the actions, the notes and the
scorecard over time. The recording plays back at `/replay/<id>`. The
replay is live while the seat is held. An agent narrates its run with the
`note` tool. The replay then shows the agent's reasoning beside the tape.

**Claude ran Jet2 for a day.** Claude Code took the Jet2.com seat on a
western Europe world of 5,364 flights at warp 60. It used `skyagent` as
its Model Context Protocol (MCP) server. Claude held the seat from 06:55
to 22:49. In the morning wave, three weather cells imposed slots on the flights.
Claude received 159 decisions and answered every one before its deadline.

Claude accepted slots under 20 minutes and sent REA for the rest. It
announced every delay and rushed every bag. It held fares on 8 fare cuts
and matched three. It did not cancel a flight, and it wrote 87 notes that give
its reasons. The final scorecard was 393 of 394 flights flown, 0 cancelled,
on-time 79%, load factor 53%, and profit $3.3M on $13.0M revenue. Jet2
finished at the top of the lobby.

[A day in the seat](https://wholesky.io/replay/day.html) plays the agent's
terminal and the world's tape side by side on the same clock.
[The replay](https://wholesky.io/replay/?src=jet2-claude.json) plays the
world's side alone. [The terminal](https://wholesky.io/replay/terminal.html)
plays the agent's side alone.
[docs/run-a-carrier.md](docs/run-a-carrier.md#recording-an-agents-day)
gives the steps.

![Claude's day at Jet2 in 30 seconds: the agent's terminal on the left, the airline's scorecard and tape on the right, on the same clock](docs/the-day.gif)

![The replay of Claude's day at Jet2: the final scorecard, the score line, and the tape with the agent's notes in italics, to its closing note](docs/the-replay.jpg)

![Ryanair's console, one of 522](docs/the-tenant-console.jpg)

`/stats` is the instrument panel of the cluster. It shows 10 minutes of
time series at a resolution of 2 s: message rates by wire format and
traffic class, bookings, airborne count, queue depths, name list and
baggage traffic, and undeliverable messages per second. The undeliverable
count should be 0. The availability rebroadcast cycle is visible as a
periodic pattern in the charts.

![The instrument panel](docs/the-stats.jpg)

**The fleet** at `/fleet` lists every Jetway system in the world as a
live row: the switch, the distribution systems, and the 518 carrier
tenants. Each carrier row shows the carrier's hubs, dialects, transports,
link state and message counters. A share of the teletype carriers connect
over Mapping of Airline Traffic over Internet Protocol (MATIP). The core
merges the rows live from every machine in the deployment.

Click a carrier to see its records, queues and message log. Click a
message to see the bytes as they crossed the wire. Cut a carrier's
circuit, and the undeliverable count rises until you restore the circuit.

![The fleet: 522 nodes across 6 machines, then Ryanair during a departure bank, then the raw telex, then a circuit cut and restored](docs/the-fleet.gif)

The coastlines come from [Natural Earth](https://www.naturalearthdata.com)
at 1:110m. The data is public domain, vendored at 76 KB and embedded in
the binary. The traffic draws the cities. Drag to spin. Scroll to zoom.
Click an airport to see its single control: **close it**.

Every operating carrier then transmits an ASM cancellation for each
affected flight. Each distribution system ingests the cancellations
through the same schedule-change path as production traffic. A red halo
grows over the airport. Its size is the count of queue items, which are
bookings that a person must now handle. Closing Heathrow cancels about 680
flights in about 7 seconds of message traffic. Reopening Heathrow stops
the cascade before it completes.

An aircraft that is airborne toward an airport that you close does not
vanish. The closure is in the plan of the day. The flight holds at the
airport on the fuel of its dispatch release, and then flies to the
alternate of that release. Its carrier transmits a **DIV** message at the
minute at which the flight leaves its hold. The Eye turns the aircraft
when the message reaches it, and the diverted aircraft turn amber as
they turn away. A flight that still holds when you open the airport
lands there after all. An airport that you do not open is closed in the
plan of the next day too.
[docs/noc.md](docs/noc.md#a-destination-that-takes-no-landing) has the
rules.

Every aircraft on the map flies because an MVT message crossed the switch.
The Eye subscribes to the buses that the world publishes on. It knows only
what the network can see. The stats line counts messages, movements and
bookings as the seeded demand books through the switch in both wire
dialects. The console of the switch is at the root URL. Open any message
there to read it field by field.

The design is in the design note "The Whole Sky" (2026-08-31). In summary,
the sky is busy, but its message volume is small. The reservation fabric
of the airline industry peaks at a few thousand messages a second. With
availability at the industry's churn rate and 1 baggage message per bag
per scan, the total is tens of thousands of messages a second. The
topology matters more than the throughput, and the topology here mirrors
the airline industry's:

- **The switch** is a Jetway node in relay mode. It has the role that SITA
  has in the airline industry. Every other node holds one link to the switch
  and addresses every other node by teletype address.
- **Carriers** are tenants of a host process. In the airline industry,
  most carriers are tenants of a few hosted reservation systems. The
  efficient topology and the realistic topology are therefore the same.
- **The distribution systems** are Jetway gateways. Each has one switch link
  and a peer entry per carrier. A sell crosses two links and comes back
  confirmed. Capacity holds across channels, because the carrier's
  inventory is the single authority for every channel.
- **Agencies are not nodes.** A world has 16 named agencies: 6 online
  travel agencies (OTAs), 3 travel management companies (TMCs) and the
  travel agents of 7 regions. An agency books through its distribution
  system. 3 of the agencies also book over a direct connection to a
  carrier, as New Distribution Capability (NDC) orders.
  [docs/business.md](docs/business.md#sellers) describes the sellers.

[An atlas of the passenger airline system](https://wholesky.io/atlas.html)
draws the parties, the messages between them, the day of a flight and
its state machines as 16 plates. Its first plate has the whole system on
1 sheet. Plates 14 to 16 have the state machine of a flight, an
aircraft, a crew member and a coupon, each with 1 day of a test on its
rows and a command that the machine refused.
`scripts/atlas.py` draws each plate from the data in `docs/atlas/`.

[docs/laws.md](docs/laws.md) is the rulebook of the world: the state
machine of each class of thing (a flight, an aircraft, a crew member, a
slot, a coupon, a cabin, shared money), with a diagram and a table of
its moves. A command that a machine refuses answers with what the thing
is, what was asked, why not, and what can be asked. A test writes the
tables from `internal/laws`, and `scripts/atlas.py` draws each diagram
from them.

![The passenger airline system on 1 sheet: the systems of 10 parties as staves, and each message of 1 flight as a mark from its sender to its receiver](docs/atlas/whole-system.svg)

## Architecture

A single codebase runs in 2 shapes. **Single-box**, with `-role all`, is the
default and the test bed. It runs 1 OS process. Every Jetway instance is a
library assembly. The assemblies communicate over TCP on loopback.

**Multi-machine** spreads the same assemblies across machines, which dial
each other over a private network. The hosted demo ran this shape on 6
machines until September 2026, and `fly.toml` has its configuration. The
design goal is that the switch cannot tell the 2 shapes apart.

The multi-machine shape splits the world into the same parts as the
airline industry:

- **core** runs the switch and the instruments. The switch is a full
  `jetwayd` in relay mode. The instruments are the Eye, the fleet and the
  stats page. The core serves the only public HTTP. The Eye draws its
  globe from the switch bus alone, because every movement message crosses
  the switch, whatever its address.
- **gds1g / gds1s / gds1a** each run 1 distribution system and its share
  of the demand. On 1 September 2026 the 3 machines of the demo made
  3,510 bookings a minute. That is about the booking rate of the airline
  industry worldwide
  ([docs/full-throttle.md](docs/full-throttle.md#the-deployed-world-today)).
  The load is therefore at the distribution systems, where the bookings
  happen.
- **region0 / region1** run the 518 carriers, sharded by stable hash. Each
  region flies its slice of the flight day and runs the airports of its
  carriers. A carrier keeps its book of record in bounded memory, as the
  regions of the demo did with `-max-records 4000`. With `-tenant-dsn`
  the books are in Postgres, one node per carrier. The simulator purges
  the books when the simulated
  day ends: each carrier's book gives up each record then, in memory and
  in a database (jetway v0.1.136, `PruneRecords`). Every tenant is a
  reservation system *and* a departure control
  system. The two communicate over the network, as separate systems do in
  the airline industry. The messages in are PNL, ADL, BSM and BPM, and the
  messages out are PFS, PTM, PSM, ETL, LDM and CPM.

Federation is simple by design. Peers register with the core and send a
heartbeat every few seconds. The reply carries the link addresses of the
switch, the current warp and the set of closed airports. Liveness, time
control and chaos therefore all propagate with the heartbeat. The fleet
merges the rows of every peer. It proxies drill-downs and consoles to the
machine that owns the node.

```mermaid
flowchart LR
  subgraph core [core: public]
    SW[switch · relay]
    EYE[Eye · fleet · stats]
  end
  G1[gds1g + demand] <--> SW
  G2[gds1s + demand] <--> SW
  G3[gds1a + demand] <--> SW
  R0[region0 · ~260 carriers] <--> SW
  R1[region1 · ~258 carriers] <--> SW
  G1 & G2 & G3 & R0 & R1 -. register + heartbeat .-> EYE
```

In single-box mode, the switch is the only full `jetwayd`. It is the same
assembly that the standalone binary runs, with its console. The
distribution systems and every carrier are embedded gateways. Each has
its own identity, its own store, its own console and one socket. `-gds`
sets the number of distribution systems. With 0 the world runs all five,
and the demo ran three.

```mermaid
flowchart TB
  subgraph skyd [skyd -role all: the single-box shape]
    direction TB
    subgraph sw [the switch: a full jetwayd, Relay mode]
      SWG[gateway + store + 523 TCP listeners]
      UI[console at / · /eye · /fleet · /stats · /node/*]
    end
    subgraph gds [five distribution systems: embedded gateways]
      G[gateway + store + queues + avail cache, each]
    end
    subgraph host [carrier host: 518 tenants]
      T1[FR gateway + store + inventory + departure control]
      T2[BA gateway + store + inventory + departure control]
      TN[... 516 more]
    end
    OBS[Eye · Fleet · Stats\nbus taps only]
    DRV[demand · flight day · chaos]
  end
  V((viewer))

  G <-- "1 TCP link each: AIRIMP + PADIS" --> SWG
  T1 <-- "1 TCP link each" --> SWG
  T2 <---> SWG
  TN <---> SWG
  SWG -. bus events .-> OBS
  G -. bus events .-> OBS
  DRV --> G
  DRV --> T1
  V --> UI
```

The wire carries 1 session for each carrier and each distribution system,
with Type B and EDIFACT framing and bytes.
The switch relays by address line and UNB recipient. Each node keeps its
own state, and nodes communicate only by messages. In the multi-machine
shape, the processes are also isolated. A region can die and restart while the
rest of the sky continues to fly. To rejoin, the region registers and
dials in again.

In both shapes, the topology mirrors the airline industry. Most carriers
are tenants of a few hosted systems, and every node connects to one message
network.

## The recorded day

The synthetic world flies a schedule that the compiler generates from the
OpenFlights routes. The recorded world flies a day that happened.

`worldc -bts` reads one day of the on-time performance file of the Bureau of
Transportation Statistics (BTS). The file lists every US scheduled
passenger flight. For each flight, it gives the tail number, the scheduled
and reported times, and the cause of delay. It also says whether the
flight was cancelled and why, and whether it diverted and where. `worldc`
compiles a manifest whose flights are those flights.

```sh
go run ./cmd/worldc -bts data/bts/2025-11-26.csv -date 2025-11-26 -o thanksgiving.json
go run ./cmd/skyd -world thanksgiving.json -warp 1 -demand 800 -sell-days 1
```

The recorded day is the Wednesday before Thanksgiving 2025. It has 22,889
flights, 20 operating carriers, 351 airports, 5,313 airframes with their
recorded tail numbers, 64 cancellations and 44 diversions. Of the flights,
7,157 are sold under a major carrier's number and flown by a regional
carrier.

The simulator runs each regional carrier as an airline of its own unless
you start it with `-regionals mainline`. That option puts each aircraft
that a regional carrier flies for one carrier of the world under the
carrier that sells its flights. The flight then has that carrier's number,
inventory, fares, revenue management, operations centre and scorecard.
The regional carrier supplies the aircraft and the crews, and the flight
plan has the regional carrier's callsign. The scorecard charges the
carrier that sells the flight for the fuel, the airports and the airspace.
It also charges a fee, on the line `regional capacity purchase`: the
regional carrier's crews, maintenance and aircraft, with an operating
margin of 10 %.

The simulator counts the largest carriers after the flights move, and a
regional carrier with no flight left is not a carrier of the world. This
table gives the flights of the world that `-carriers 5` starts.

| Carrier | As the record has it | With `-regionals mainline` |
| --- | --- | --- |
| Southwest | 4,222 | 4,222 |
| Delta | 2,917 | 4,603 |
| American | 2,896 | 5,926 |
| SkyWest | 2,368 | not a carrier |
| United | 2,330 | 4,259 |
| Frontier | not among the 5 | 706 |
| All 5 | 14,733 | 19,716 |

United's 4,259 flights are its own 2,330 and the 1,929 that SkyWest,
Republic, GoJet, CommuteAir and Mesa fly for it.

At warp 1, the day takes one day. The delays are the recorded delays, and
the MVTs carry the causes from the record as reason codes. The carrier
announces a cancelled flight by ASM 2 hours before departure, after its
counter has opened. A diverted flight sends its DIV to the airport where
it landed.

The manifest labels what stays synthetic: the aircraft type, which is
inferred from carrier and stage length, the seat counts, and the
passengers, whom BTS does not count. `fly.thanksgiving.toml` has the
configuration that the hosted recorded day ran with, at warp 1.

![The recorded day: the Wednesday before Thanksgiving 2025, every US flight on its recorded tail number](docs/the-recorded-day.jpg)

The passengers were the weak part of the recorded day. Demand at 800
bookings a minute puts about two bookings on each of the 22,889 flights. The
name lists were therefore short, and most flights closed with a few names.
`-fill` simulates the weeks before the day. `internal/fill` reads the
schedule and writes the book of record of each carrier before the day
runs. It writes the books deterministically from a seed, directly into
Postgres with `COPY` (jetway's `Store.LoadPNRs`), and again after each
end-of-day purge.

Each flight is sold under the class limits that its own earlier
departures set. A world with no record of earlier departures sells 21
days of booking windows before its first day, and writes no booking.
`-rm-burn-in` sets the number of days, and 0 starts every flight on the
tariff's fixed limits. `-no-rm-memory` keeps the fixed limits for good.
With `-state`, the records are in a file beside the state file.

`-state` names the file where the world keeps what a restart must not
forget: the seats, the carriers that run on their own nodes, the joined
worlds, the calendar, the fares and the revenue desks' plans. The world
keeps the day that it is flying in 2 more files beside it. A world that
is stopped and started again continues that day: each flight has the
fate that it had, each aircraft is where it was, and the crews have
their records. [docs/noc.md](docs/noc.md) has the rules, under "A world
that stops and starts again".

The filled books contain parties weighted as in holiday travel, with
children and infants, and special service requests at their industry
rates. The itineraries connect on legs that connect in the schedule, and a
fifth of them continue onto a second leg of the same carrier. Each booking
has a booking class, a ticket per name, the carrier's own locator and the
selling channel's locator. The booking dates are spread over the months
before the day. The demand generator then adds the small number of late
bookings made on the day of travel.

A filled 737 sends a name list of 3 parts. The first family party folded
a Type B line, and jetway v0.1.33 and v0.1.35 exist because of this.
`-fill 0.85` is the load of a carrier's report: 85 % of the seats fly
with a passenger. With its 5 largest carriers the recorded
day is 14,733 flights and 1.9 million passengers
([docs/demo.md](docs/demo.md#before-they-arrive)).

One measure is from 1 September 2026. Southwest's day alone at 0.85 was
260,037 records and 528,956 passengers, written to Postgres in 24
seconds on a laptop. The whole day scales from that to about 1.4 million
records and 3.5 GB
([docs/full-throttle.md](docs/full-throttle.md#filling-the-recorded-day-with-bookings)).
The docs have no later measure of it.

A world that restarts on filled books keeps them. The ledger first reads
each leg's revenue from one query, and the scorecards have totals
immediately. It then counts the records in the background and puts back
each carrier's account: the fares without the taxes, the channels and
the cost of the sales.

The filler knows the cabins of each aircraft, from the same computation
that the inventory uses. It puts a party in a cabin that has room for it
on every leg. It does this because 9 per cent of a widebody's seats is not
the size of its business cabin.
[docs/full-throttle.md](docs/full-throttle.md) works out what full load
costs.

Every one of those records was sold at a fare. jetway's `pkg/fare` gives
the structure of a fare filing and the engine that prices an itinerary
against it: fare components, priceable units, rules by category, taxes
by kind, and a fare calculation line. It contains no fares of its own,
because ATPCO's fares are licensed. `internal/tariff` files a synthetic
tariff with 17 booking classes per market: 10 of the main cabin, 3 of
premium economy, 3 of business and 1 of first. The level of the fares
comes from the US Department of Transportation's Consumer Airfare
Report. Each fare has a fuel part, which follows what the carrier pays
for fuel. Every booking prices against this tariff as of its purchase
date.

The bar at the top of the globe shows what the aircraft in the air were
sold for and what has been bought since boot. The ledger behind the bar
is rebuilt from the books at every start.

Every cent is synthetic, and the level is calibrated. The report's fare
is the price of a ticket with its taxes. Since 27 December 2026 the base
fares are filed from the report's line less the taxes of a nonstop trip.
The taxes are collected on top. At 1,000 miles the line is $230.40
and the base fare $200.00
([docs/business.md](docs/business.md#the-taxes-in-the-reports-fare)).
A test fills a US world of 12 carriers and 12,237 flights. It holds the
price that the travellers paid with the taxes, summed over the world,
within 3 % of the report's line. It holds each of 5 bands of distance
within a tenth. The world was calibrated again with the cabins on 27
December 2026, and the result is 0.995, with 0.837 of the seats full.
On that calibration day 0.050 of the travellers pay full fare in the
main cabin, and 0.537 are on the deep discounts. The front cabin has
4.3 % of the seats and 8.9 % of the fares.
[docs/business.md](docs/business.md#calibration) has the table of the
test.

On 18 November 2026 the recorded day, filled to a load factor of 0.85,
came to $624M across 30,017 legs. The average fare was $197 a
passenger-leg. That measure is older than the brands, the groups and the
frequent flyer programmes, and it is of the fare level before 27
December 2026.

![The priced sky: the recorded day's evening banks, with what the aircraft in the air were sold for and what has been bought since boot](docs/the-priced-sky.jpg)

![A flight's bookings, priced: United 2408 Denver to Washington, 65 records under the selling channels' locators, each with its fare and fare basis](docs/the-fares.jpg)

The world also checks its invariants while it flies. Every shard reports
its inventories at `/shard/invariants.json`. The core federates the
reports at `/invariants.json`. `go run ./cmd/skycheck <url>` exits
non-zero when a cabin holds more passengers than it has seats, or when a
shard did not answer. This run is from September 2026, against the 6
machines of the demo:

```
$ go run ./cmd/skycheck <the demo's address>
6 shards, 8074 cabins, 126321 seats sold, 0 oversold
```

The first run of `skycheck` against the recorded day found 88 oversold
cabins. Of these, 83 were business cabins on Hawaii legs, with up to 54
passengers in 32 seats. The filler had drawn booking classes without
regard to the aircraft. The in-process suite
(`internal/sim/invariants_test.go`) checks the invariants that need a
quiet wire: message conservation and interline convergence.

## The business

A world has an economy. [docs/business.md](docs/business.md) describes
it and names the source of each number.

- **Fuel.** The price of jet fuel is the Energy Information
  Administration's recorded Gulf Coast price for each day from April
  1990. A fitted process continues it after the record ends. A carrier
  can hedge with a swap, a cap or a collar. A flight burns the fuel of
  its dispatch release. The fuel line of the scorecard is the fuel that
  each flight takes at its gate, at the price of that airport. A flight
  can carry the fuel of its aircraft's next leg from an airport where
  fuel is cheaper, and the `tanker` lever sets that. Each fare has a
  fuel part: what the fare carries of the change in the cost of fuel
  from the months of the fares. The `fuelfares` lever sets the share.
- **Aircraft and airports.** Each tail has an age, an owner, a rent and
  a maintenance rate. Each flight pays airport charges, navigation
  charges and ground handling. A turnaround takes the time of its
  slowest task.
- **Travellers.** A traveller compares every carrier's nonstop flights
  and connections in a market and takes the offer that costs least. The
  model and its constants are those of the MIT Passenger Origin
  Destination Simulator. A carrier that cuts its fares 20 % goes from 186
  sales to 218 in the test world.
- **Pricing desks.** Fares are filed 4 times a day. A carrier matches a
  cut by a carrier of its own kind, follows or refuses an increase, and
  answers an attack on its hub in the attacker's markets.
- **Channels and sellers.** A traveller books on the carrier's own site
  or with one of 16 named agencies. A sale on the carrier's site is made
  on the carrier's own node. An agency books through its distribution
  system, or over a direct connection to the carrier. Each sale costs
  booking fees, commission and card fees. Together they come to about 5%
  of a network carrier's fares. `/agencies.json` shows what each agency
  sold and earned.
- **Partners.** Star Alliance, oneworld and SkyTeam are in the world
  with their joint ventures. A coupon that a partner flies is billed by
  its fare component, less a service charge of 0% to 9%. A joint venture
  pools the revenue of its routes and shares it by the seats that each
  party flew. `/ventures.json` shows each pool.
- **Growth.** Each carrier has a book that keeps its cash across days.
  A carrier can ask what a new service would carry, earn and cost, and
  order it.
- **The bridge to an airline.** `GET /carrier/<code>/finance` and the
  `finance` tool have a carrier's revenue and cost for a seat-mile, line
  by line. Each line is beside the figure that the airlines of its
  region and its kind published for 2025, where a report was read.
  [Status](#status) has what a recorded day, a week and a day of Europe
  earn beside the carriers' reports.
- **Cabins.** An aircraft has up to 4 cabins: first, business, premium
  economy and the main cabin. A traveller chooses a cabin by the room of
  its seat, the hours of the flight and the price. Each cabin has its
  own classes, record of bookings, forecast, limits and price of the
  next seat. A carrier sells a seat in the next cabin in front for a
  price, before the day and at check-in. It gives the seats that are
  left to its members with standing. [Status](#status) has what is
  built, the figures beside the published ones, and what is open.
- **Brands, groups and loyalty.** A network carrier and a low-cost
  carrier sell the main cabin as 3 brands. Groups of 10 or more ask for
  seats at a price. Each carrier has a frequent flyer programme.
  [Status](#status) has the figures of each and what each leaves out.

## Building it

wholesky pins [Jetway](https://github.com/adamf/jetway) by tag. It builds
as any Go module does:

```sh
git clone https://github.com/adamf/wholesky
cd wholesky && go build ./...
```

`go test ./...` runs every test. The simulator's tests boot worlds, and
they need time and memory. CI runs the tests on each push
(`.github/workflows/ci.yml`). It runs `gofmt` and `go vet`. It runs the
tests of every package but the simulator under the race detector, and 5
tests of the market without it. It runs the simulator's tests under the
race detector in 12 parts (`scripts/sim-shard.sh`), on 1 named day. A second workflow,
`gate.yml`, flies a world of 20 carriers and checks its invariants.

To develop against an unreleased Jetway, add a `replace` directive that
points at a side-by-side checkout. Remove the directive before you push.

## Running it

```sh
go run ./cmd/worldc -countries "United Kingdom,France,Germany" -carriers 30 -o europe.json
go run ./cmd/skyd -world europe.json -carriers 12 -demand 8 -warp 240
```

With the clone above, these are the 3 commands. The world's pages are
then at `http://127.0.0.1:8090/`, which is the default of `-console`.

`worldc` compiles a deterministic manifest of airports, carriers and daily
flights from the vendored OpenFlights snapshot. The same seed gives the
same world. The compiler plans no flight into the hours of an airport's
night rule. It gives each flight its days of the week, and it keeps
spares and the aircraft of a heavy check out of the lines.

`worldc -clock local` compiles the schedule by the local clock of each
airport. A day has departures from 05:00, and a hub of a network
carrier has banks of arrivals and departures. The carriers and the
aircraft types are those of today, and the flights inside the United
States follow the T-100 record of the Bureau of Transportation
Statistics. Each carrier of such a world has an operating day that
begins in the night of its hub, and its books, its scorecard, its crews
and its aircraft turn their day at that minute and not at 00:00 UTC.
This schedule is not the default yet. With no `-clock`, each departure
is from 06:00 to 22:00 UTC, as before. A live world of 6 carriers has
flown 22 hours on the schedule by the local clock (31 December 2026):
no passenger was denied for want of the seats of a type, United flew
1,268 flights after 00:00 UTC with their bookings, and 10 of its 3,908
flights were cancelled. The whole world of 432 carriers has not flown a
day on it.
[docs/known-defects.md](docs/known-defects.md#open-the-day-and-its-clock)
has what is open.

`skyd` boots
the world: the switch, the tenants and the
distribution systems, over TCP on loopback. It then pushes bookings
through the fabric and runs the flight day at `-warp`, with an MVT for
every departure and arrival. The address given to `-console` serves the
world's pages. Its root is the front door: what the world is, the ways
into it, what each department's autopilot does, how to add people and
models, and a list of each page and each file of data. A bar at the top
of each page goes to the others. The console of the switch is Jetway's
own console, at `/switch/`. Open any message there to read it field by
field.

A world started with `-fill` writes each flight's bookings before the
day runs, and again at each midnight. The clock stops while they are
written, and the pages say so. The carriers are filled side by side
(`-fill-workers`). The recorded US day with 5 carriers is 14,733
flights and 1.9 million passengers, and the fill of its books takes 11
seconds on a laptop. A world with no record of earlier departures first
sells 21 days of booking windows. The start of that world then takes
about 2 minutes and a quarter ([docs/demo.md](docs/demo.md#before-they-arrive)),
and about 19 GB of memory on 25 December 2026
([docs/known-defects.md](docs/known-defects.md#open-the-day-and-its-clock)).
`-day MM-DD` names the day that the world flies.
Who comes for a flight and what breaks are drawn from the date, so a
world that names its day has the same draws each time.

**A flight flies only on its days of the week.** The travellers of a
day follow its day of the week and its month. A flight that is off on a
day is not sold, not flown and not counted, and it is not a
cancellation. `skyd -calendar=false` starts a world in which each flight
flies each day with the same travellers. The calendar is for a world on
1 machine, and a joined world has a calendar of its own.
[docs/known-defects.md](docs/known-defects.md#open-the-day-and-its-clock)
has the list of what is open, under "Open: the day and its clock".

To run a world for other people, use `deploy/k8s`, which lays out the
demo's shape on Kubernetes. The core, three distribution systems and two regions
run as StatefulSets. An Envoy edge terminates TLS and passes the switch
ports through as raw TCP. cert-manager provides the certificate. There is
a Google Kubernetes Engine (GKE) overlay and a laptop overlay. The layout
has not yet run on a cluster.

After you set your address and host name,
`kubectl apply -k deploy/k8s/overlays/gke` is the whole deployment. The
details are in [deploy/k8s/README.md](deploy/k8s/README.md).

## Running a carrier

Every carrier runs on autopilot. To take a carrier, open the lobby at
`/ops/` and then the carrier at `/ops/<code>`. You switch the autopilot
off department by department. Where the autopilot is off, the simulator
sends you a decision for each event. If you do not answer before the
deadline, the simulator applies the default.

### Departments, decisions and levers

A carrier has 11 departments. 9 of them send decisions to a seat that
sets them to manual. Sales and treasury have levers only. A lever is an
action that a seat takes at any moment, and the 42 levers are all kinds
of `POST /carrier/<code>/act`.

| Department | The simulator asks the seat | Levers |
| --- | --- | --- |
| `ops`, operations control | Announce a delay, or hold it. Take the spare, substitute a smaller aircraft, or cancel. Recover legs that have no aircraft: by the desk's rule, a cancellation, a ferry or a swap. Ferry an aircraft that ends the day out of place, or leave it. Under a night rule, hold the flight, cancel it, or land at the nearest open airport. Leave on time, or wait for passengers off a late inbound flight. For an arrival that no gate is free for: wait, take a remote stand, or tow an aircraft off a gate. For a plan of the desk that solves the day, when it cancels more flights than the carrier's policy takes: take the plan, mend line by line, or leave the day. | `cancel`, `reinstate`, `retime`, `substitute`, `swap`, `ferry`, `reaccommodate`, `tell`, `noshow`, `deice`, `extrafuel`, `tanker`, `recovery`, `solve` |
| `crew`, crew control | Cancel, or bring in a standby crew. Away from a crew base, cancel or position a reserve crew. | `reserves`, `standby`, `position` |
| `slots`, flow management | Take a slot, or send a ready message (REA). Take a time in a program of the United States, exchange slots, or route the flight out. Fly a required reroute, or wait on the ground. | `ready`, `subs`, `moveup`, `reroute` |
| `pricing`, pricing and revenue management | Answer a rival's fare move as the desk would, or hold the fares. Accept a group's quote, make a counter-offer, or refuse. | `fares`, `fuelfares`, `class`, `authorize`, `capacity`, `lift`, `strategy`, `plan`, `forecaster`, `brand`, `awards`, `upgrades`, `oversold` |
| `ground`, ground and baggage | Rush the bags that were left behind, or hold them for tomorrow. | none |
| `noc`, network operations centre | 3 hours before weather reaches the stations: absorb it, thin the schedule by 15 % or 30 %, or bring in standby crews. Each choice has its projected cost. | `noc` |
| `labour`, labour relations | Accept a union's proposal, counter it, or refuse it. | `respond` |
| `maintenance`, maintenance control | Swap an aircraft that is due its check, or leave it. Ferry an aircraft that is over its limit to a station, or leave it. Fix a defect now, or defer it. For a leg that the limit of a deferred defect stops: let the desk act, wait, fix the defect at the gate, or cancel. | `defects`, `fix`, and `swap` and `ferry` of operations control |
| `network`, network planning | Order flights in answer to a rival that entered a route from the hub, or do nothing. | `grow` |
| `sales`, sales and distribution | none | `channel` |
| `treasury`, fuel and treasury | none | `hedge` |

A lever that changes a flight goes out on the wire as the message that
the airline industry uses. `cancel` is an ASM CNL, `retime` an ASM TIM,
`substitute` an ASM EQT and `ready` an REA. A department with many small
events sends a seat only the events from a size. The sizes are 90
minutes of delay for operations control, 30 minutes for flow management
and 10 bags for ground. `ask_from` sets another size.
[docs/run-a-carrier.md](docs/run-a-carrier.md#departments-and-decisions)
has each autopilot rule, each decision and each lever with its fields.

The scorecard uses the same formula for every
carrier. It counts revenue, costs from public data on fuel, aircraft,
airports and selling, on-time performance and cancellations. The autopilot's score is therefore the
baseline.

The lobby answers at once from a cache that is rebuilt in the background.
It has a search box over code, name, hub, world and holder, and it pins
the carriers that you star. The seat holder also controls
its jetway console. `/node/BA/` is read-only for everyone else, and the
seat holder can book, cancel and board from it. Every run is recorded from
take to release and plays back at `/replay/<id>`. See below.

Every carrier has a revenue management desk at `/rm/<code>`. It shows
what the booking windows of the day's flights did, and each departure
class by class: the fare, the limit, the bookings, the forecast and the
price of the next seat. A seat can hold a limit on a departure, or set
a strategy for a flight, a market or the whole carrier: how many seats
to hold back for higher fares, how far to overbook, and the lowest
class to sell. A trial sells the next days' booking windows under the
strategy in force and under another, from the same travellers, and
shows the difference before the strategy is set.
[docs/revenue-management.md](docs/revenue-management.md) is an hour as
United's analyst, and says where the model differs from an airline's.
[docs/demo.md](docs/demo.md) is an 18-minute walk through a world for
people who work at an airline.

![United's revenue management desk: what the booking windows of the day's 2,330 flights did, and a trial of 7 days with no overbooking, which loses 1.5 % of the fares](docs/the-rm-desk.jpg)

Every carrier has a roster of named crew members and the labour
agreements that they work under. The roster staffs every duty by name
under 14 CFR 117 and 121.467, including the cumulative limits and the rest
rules, and tracks each pilot's hours from day to day. Every carrier also
has a network operations centre at `/noc/<code>`. It projects what forecast
weather will cost under each recovery policy, by Monte Carlo and Latin
hypercube sampling, and it can read the real terminal forecasts from
aviationweather.gov. `cmd/skynoc` runs the same projections offline
against a compiled world. [docs/noc.md](docs/noc.md) describes both.
The same page has the desk that solves the day. It shows the carrier's
policy and the last plan with its moves, and a form asks for a plan
([docs/noc.md](docs/noc.md#the-levers-the-route-and-the-tool)). The
solver is not one of the policies of the projection.

![United's operations centre at 10:59 with weather over four of its stations: the regulations on its flights, a projection of 300 plays under four policies with the cost histogram and the uncertainties that move it, and the crews nearest their limits](docs/the-noc.jpg)

### Tools for a model

Agents have the same controls. The JSON API is under `/carrier/<code>/…`.
`cmd/skyagent` serves that API as 47 tools, in 2 ways.

- **MCP over stdio.** Claude Code or Claude Desktop starts
  `skyagent -world URL` as its MCP server.
- **Plain HTTP.** `skyagent -http 127.0.0.1:8791 -world URL` serves the
  same tools to a model that has a shell and no MCP. `GET /tools` lists
  each tool with its arguments, and `POST /call/<tool>` takes the
  arguments as JSON. The seat token stays in the `skyagent` process. Any
  program that can reach the address controls the carrier, so use a
  loopback address.

| The tools are for | Tools |
| --- | --- |
| The world and the seat | `world`, `lobby`, `take_seat`, `release_seat`, `carrier_state`, `flights`, `tape`, `note` |
| A seat that is shared | `give_role`, `take_back_role`, `take_role` |
| Decisions and levers | `inbox`, `wait`, `set_department`, `decide`, `act` |
| Revenue management and fares | `rm`, `rm_flight`, `rm_trips`, `rm_whatif`, `fares` |
| Operations | `weather`, `noc`, `project`, `inject`, `flow`, `dispatch`, `recovery`, `aircraft`, `crew`, `crew_member`, `turnaround`, `reaccommodation`, `reaccommodate` |
| Money and the network | `economy`, `finance`, `growth`, `schedule` |
| Runs and records | `run`, `audit`, `export` |
| A node of your own | `pack`, `claim`, `unclaim`, `register_node` |

`wait` returns when a decision is open, so a model does not poll. `act`
has each lever. `economy` has the fuel part of the carrier's prices, and
`fares` has that of each carrier. `rm` has each cabin of the carrier's
flights and the offer of a seat in front. `flights` has the passengers
of a flight who flew in another cabin than the booked one
(`cabin_moves`). `note` puts the model's reasons on the tape and in the
replay. `scripts/seat-model.sh -world URL -focus rm UA` seats a model in
a carrier with 1 command, and `-focus` is `all`, `rm` or `ops`.
`skyagent brief` prints the seat's brief, `skyagent config` the
configuration that starts the tools, and `skyagent tools` their names.
[docs/run-a-carrier.md](docs/run-a-carrier.md#interfaces) has the API,
the tools and the script.

### Seats by role, the audit and the export

- **A seat shared by role.** The holder of a seat gives 1 department or
  more to another person or model as a role. A role has a token of its
  own, and the world refuses a holder in another holder's department
  with status 403. A department has 1 holder, so a seat has at most 11
  roles. A role cannot give a part of itself to a third holder, and the
  world does not check who a holder is.
  [docs/run-a-carrier.md](docs/run-a-carrier.md#a-seat-shared-by-role)
  describes the roles.
- **The audit of the seats.** Each change that a holder or the autopilot
  makes to a carrier is 1 record: who made it, when, and the value
  before and after. The records are 1 SHA-256 chain for the world.
  `GET /audit/check.json` with the operator's key checks the chain, and
  so does `skycheck -audit` on a copy of the file. A record takes 650
  bytes in memory and 587 bytes in the file. The chain has no key, and
  the file has no bound of its own.
  [docs/run-a-carrier.md](docs/run-a-carrier.md#the-audit) describes the
  records, and [docs/security.md](docs/security.md#the-audit-december-2026)
  says what the chain does not show.
- **The day as data.** The export has 6 sets for 1 carrier and 1 day,
  each as CSV and as JSON lines: `flights`, `scorecard`, `costs`,
  `bookings`, `decisions` and `audit`. `flights` has the 109 columns of
  the BTS on-time record, and the world leaves 60 of them empty. For
  United's 2,330 flights of the recorded day, 4 sets as CSV are 2.5 MB
  and take 0.1 s. The tables of the closed days are in memory only, and
  a world that starts again has none.
  [docs/run-a-carrier.md](docs/run-a-carrier.md#the-day-as-data) has the
  columns.

### Runs

A run marks a stretch of a world's days. It has a name, a length, a pace
and the time that a seat has to answer. It also has a way to score it,
and events that are planned for a day and an hour. The Runs page (`/runs`) starts
and stops a run with the operator's key. The scoring is `score`,
`profit`, `margin` or `against autopilot`. The last is the run's margin
less the margin of the airline's own days on autopilot before the run,
at most 7 of them. A year is a run of 365 days, and at 600 times real
time the days of a year are 15 hours.
[docs/run-a-carrier.md](docs/run-a-carrier.md#a-run) describes a run.

### A node of your own, and joined worlds

[docs/run-a-carrier.md](docs/run-a-carrier.md) gives the design and the
plan for a federated multiplayer sky. In that plan, you bring your own
jetway, and worlds are trunked to worlds.

The first step of that plan works. Claim a carrier that you hold with
`POST /carrier/BA/claim`. The world then severs its own tenant and gives
you the jetway configuration, the link token and the Standard Schedules
Information Manual (SSIM) schedule. Your own `jetwayd` uses these to dial
in as BA. With jetway's operations desk (`pkg/ops`, in the pack's
configuration), your node opens its flights from its own name lists and
files the MVTs that the globe draws.

Worlds also join worlds. `skyd -peer-world URL` trunks the switches of 2
worlds. Each world sells the flights of the other. A seat sold in 1
world lands in the carrier's book in the other world, over the trunk.

In September 2026 a second world, with each carrier renamed, was trunked
to the hosted demo. That demo had one limitation. Fly's shared IPv4
carried HTTP only, so the switch ports on 7000 and 7001 answered over
IPv6 or not at all. The trunk from the mirror world did not stay up.
A dedicated address, or the Kubernetes layout in `deploy/k8s`, gives the
switch ports the raw TCP that they need.

![Lufthansa's operations centre: the scorecard, one decision open, every department on manual, the levers](docs/the-ops-centre.jpg)

![The lobby: a leaderboard of 518 carriers and who holds each seat](docs/the-lobby.jpg)

### Multiplayer, in four shapes

1. **A group on one world.** Each person opens the world's `/ops/` page,
   takes a carrier, and plays. A carrier has one seat, and its holder can
   give departments to other people or models as roles. The leaderboard
   is shared.
2. **Your own world for a group.** Compile a world with `worldc`. Run
   `skyd -console :8080 -decision-window 90s`. Share the URL. `-warp` sets
   the speed of the day.
3. **Models in the seats.** `scripts/seat-model.sh -world URL UA` seats a
   model in a carrier with 1 command: it gives the Claude Code command
   the seat's brief and `cmd/skyagent` as its tools. A model that has a
   shell and no MCP uses `skyagent -http`. People and models
   share one table and can hand a seat between them. A run on the Runs
   page (`/runs`) sets the pace and the time to answer, plans weather
   and other events ahead, and ranks each seat, if you choose, against
   its own airline's days on autopilot.
4. **Bring your own jetway.** Claim a carrier. Run `jetwayd` with the
   pack. Register the URL of your node. The URL must be one that the
   internet reaches. The world then runs the timed ground events of your
   flights. To join whole worlds, run the second world with
   `-peer-world`, its own `-world-code` and its own `-world-city`.

Every shape is recorded. A seat's run plays back at `/replay/<id>` while
the seat is held and after. The world keeps 200 runs, and 20,000 lines
of each. For a world that stays up for other people,
`deploy/k8s` gives the demo's shape on Kubernetes with an Envoy edge. It
has not yet run on a cluster.
[docs/security.md](docs/security.md) lists what a stranger on the internet
can and cannot do to a world. The page at <https://wholesky.io#play> gives
the commands for each shape. [docs/run-a-carrier.md](docs/run-a-carrier.md)
gives the design.

## Status

Here is what works. A test holds each item, and CI runs the tests on each
push ([Building it](#building-it)).

- World compilation works at any scale from a continent to the planet,
  and it is deterministic by seed.
- The switch, tenant and distribution system topology runs over TCP
  sockets.
- Bookings settle in **both dialects**: ATA/IATA Reservations Interline
  Message Procedures (AIRIMP) over Type B, and Passenger and Airport Data
  Interchange Standards (PADIS) over EDIFACT. Bookings also settle over
  MATIP for the share of the teletype carriers that connect on that
  airline transport.
- The demand is a market. A traveller compares every carrier's nonstop
  flights and the connections that meet the minimum connecting time, and
  takes the offer that costs least. The model follows its bookings after
  the sell. It handles interline, parties, ticketing, cancellations and
  divides. A share of the demand arrives as NDC orders.
- Every carrier's pricing desk answers the other carriers' fare changes
  at 4 filings a day. Each filed fare reaches every machine of the world.
- The scorecard charges each flight its fuel, maintenance, airport and
  navigation charges, and each ticket its cost of sale. A carrier's book
  keeps its cash and its days across restarts.
- A carrier can order a new service, and a carrier answers a weak rival
  that enters a route from its hub with more flights of its own. A world
  on one machine takes the schedule change overnight: it ends the day,
  stops, and starts again with the new flights.
- Every departure runs the whole ground process:
  1. Reservations sends the name list at T−180.
  2. Departure control (Jetway's `pkg/dcs`) opens the flight.
  3. The counter fills in waves, with seat assignments, and sends the bag
     tags to the sortation system as BSMs.
  4. The ADL diff arrives at T−60.
  5. Check-in closes at T−45, and standbys clear.
  6. Boarding runs from T−30.
  7. The sortation system reports the hold as a BPM. Departure control
     reconciles the hold against the cabin before the door closes. An
     unaccompanied bag holds the door until sortation pulls the bag.
  8. The door closes at T−10. Departure control then sends the final
     sales back to reservations, with the no-shows written onto the
     bookings. It sends the transfer and service lists to the arrival
     station and the ticket list to revenue. It sends the load and
     container messages, with an AHM 560-method loadsheet. The passenger
     count in the MVT is therefore the count of passengers who boarded.
- A connecting passenger misses the flight when the inbound flight is late
  enough.
- Every carrier answers sells from the seats of its aircraft (jetway's
  `pkg/inventory`). The cabins come from the fleet layout and are pooled
  per leg. The inventory is rebuilt from the book of record at every start
  and purge. A nested class ladder controls the sells. An expected
  marginal seat revenue (EMSR-b) revenue management controller sets the
  ladder from a forecaster. The forecaster reads the booking curve on the
  world's clock, which is the seats sold so far plus the pickup still to
  come. With `-fill`, each carrier learns the forecast from its own
  flights. It keeps a record of each flight's booking window, divides the
  bookings by the time each class was on sale, and adjusts each fare for
  the travellers who would have paid more. About 1 booking in 10 does
  not come for the flight. Each carrier keeps a record of who came, and
  most carriers let the main cabin hold more bookings than seats.
  [docs/business.md](docs/business.md#revenue-management) has the method
  and the test that compares it with a forecast that reads its own
  sales. As a result:
  - A filled 737 confirms only the bookings that its limit leaves.
  - It closes its cheap classes while full fare is still open.
  - A booked passenger who comes to a full cabin waits for a seat. The
    agent asks for volunteers. A passenger who still has no seat at the
    door is denied boarding, is paid what the law gives, and is not
    reported as a no-show.
  - It waitlists the next party and refuses after that.
  - It turns away a connecting passenger whose through fare does not cover
    the seats taken from the local passengers of two flights (bid-price
    control).
  - The availability that the carrier broadcasts says how many seats
    remain.
- Every booking prices against a fare filing before it sells (jetway's
  `pkg/fare`). The filing is derived from the schedule. It has a ladder of
  classes per market with basis codes, advance-purchase and stay rules,
  change fees and refundability, through fares over connections, and
  fares for one channel or one corporate account. US taxes follow the 2026
  rates. A same-day sell therefore pays full fare, and a cheap class that
  the rules will not sell is refused with the rule named. The money is on
  the record and on the ticket coupons. The fares are synthetic and
  labelled, and their level is calibrated to public data.
- The world has 2 other networks beside the airline network:
  - Each machine runs a datalink service provider beside the airlines. An
    aircraft reports OUT and OFF over its datalink. The provider forwards
    the ARINC 620 report to the operations desk of the airline over
    Type B. The world derives the MVT that it runs on from this report.
  - Each machine runs an air navigation service provider beside the
    airlines. Operations files an ICAO flight plan with the towers at both
    ends over the Aeronautical Fixed Telecommunication Network (AFTN)
    1 hour before departure. The towers send their DEP and ARR back over
    the AFTN when the aircraft moves. They address the messages by the
    ICAO designator of the airline.
- The marketing carrier sells codeshares. Of the recorded day's flights,
  7,157 are sold under a major carrier's code and flown by a regional
  carrier. The marketing carrier answers for the seats from the cabin of
  the operating leg. It forwards each sale to the operator as an interline
  sell. It relays a cancellation under its own number. With
  `-regionals mainline` those flights are the major carrier's own, and it
  forwards nothing.
- The bar of the globe prices the sky. It shows what every ticket on an
  aircraft now in the air was sold for, and the total of the day's
  purchases.
- The irregular operations (irops) engines handle cancellations. When a
  flight is cancelled, by chaos, by a seat or by the record, the
  carrier's own reservation system moves the passengers in its own book,
  and each distribution system moves the bookings that it holds:
  - A passenger is moved for the rest of the trip: over the carrier's own
    flight, then 2 of its flights that connect, then tomorrow, then a
    partner (joint venture, codeshare, alliance), and then any other
    carrier when the carrier's policy allows it. A flight that the
    carrier markets under its own number is its own.
  - A seat on the carrier's own flight is decided by its own inventory. A
    seat on another carrier is requested over the link, and the engine
    waits until the carrier answers.
  - Every leg of the new way is held before the old legs are cancelled,
    with a sell and a cancel on the wire. A leg that is refused or
    waitlisted comes off the record.
  - Meanwhile, the airport offloads the passengers who had checked in and
    pulls their bags.
  - Passengers that no flight can carry stay on the queue for a person,
    and on the carrier's list of the passengers who are left.
    [docs/run-a-carrier.md](docs/run-a-carrier.md) has the order, the
    policy and the list.
- The connecting passengers of another airline are through-checked over
  interline through check-in (IATCI). Of all connections, one in four is
  interline. The onward seat is on the manifest.
- Each carrier sells extras from its own price list: checked bags, a bag
  in the cabin, seats, the internet, food, drinks, a pillow and a
  blanket. The lists differ as the real carriers' do. JetBlue gives the
  internet to every passenger, United gives it to a member and sells it
  to the rest, and Frontier has none and charges for water. The airport
  counts the sales when the door closes, for the passengers who flew.
  [docs/business.md](docs/business.md#extras) has the lists and the
  figures that they are held against.
- Every international door close tells the state who is on board
  (Advance Passenger Information System (APIS), to the public PAXLST
  guide). It also pushes the records with seats and bags (PNRGOV, to the
  public PADIS guide). A reservations-only push goes out when the name
  list goes out.
- A flight goes technical after check-in opens at a rate of 1 in 150.
  When a spare of the flight's type stands at the airport, the desk gives
  the flight the spare, and the flight keeps its cabin. With no spare, a
  smaller aircraft takes the flight. The cabin is re-seated, and the
  overflow passengers are denied boarding by name. The inventory shrinks,
  and distribution is told by ASM EQT. A seat that runs operations
  chooses between the spare, a smaller aircraft and a cancellation.
- A flight that runs 46 minutes or more late is announced 2 hours before
  departure as an ASM TIM. The sold segments move to the new times at TK
  on every distribution system.
- The day's schedule can be written as an SSIM chapter 7 file
  (`worldc -ssim`) and flown from one (`skyd -ssim`). A carrier's own
  schedule file is therefore a source.
- `skyd -switches 2` runs 2 message switches joined by a trunk. Every
  carrier is homed on one switch by hash. A booking on a carrier across the
  trunk sells and settles as traffic between the providers of the airline
  network does.
- A settlement plan gives every airline its Billing and Settlement Plan
  (BSP) Hand-Off Tape (HOT) file for the day that the agents sold
  (jetway's `pkg/bsp`, to IATA's public Data Interchange Specifications
  Handbook, DISH 23). It does this at boot and at every day wrap,
  reconciled against the carrier's own book. Teletype carriers now receive
  their ticket numbers as SSR TKNE, and the books therefore agree. The
  files are served at `/settlement.json` and `/settlement/<carrier>.hot`.
  The day's gross is on the money bar of the globe.
- Carriers bill each other for interline coupons. Every coupon that one
  carrier has flown on another carrier's ticket is prorated by mileage
  (jetway's `pkg/prorate`) and invoiced at `/billing.json`, less the
  interline service charge.
- A carrier's departure control changes the coupons of its passengers:
  checked in, lifted at the gate, and flown when the door closes. A flown
  coupon is not refunded or exchanged, and the carrier that issued a
  ticket is told what became of its coupon.
- A ticketed booking that cancels is refunded first. The settlement plan
  then reports the document again as a refund, with the amounts reversed.
- A bag that the hold never reported is rushed on the next flight over the
  sector. A BUM goes ahead of it to the arrival station.
- The ticket of a reprotected passenger is reissued over the new itinerary
  as an involuntary exchange. The settlement plan carries the reissue with
  the original issue behind it.
- The world runs tail rotations and a deterministic delay model.
- The simulation clock is adjustable.
- Chaos closes airports and cuts carrier circuits.
- An invariant suite checks message conservation, interline convergence,
  cancelled-flight-queues-everyone, and no oversell, including across
  selling channels. `go run ./cmd/skycheck <url>` also checks the
  no-oversell invariant on a running world. It federates the inventory of
  every shard and exits non-zero on a cabin over capacity or a shard that
  did not answer.
- A multi-machine test boots the core, a distribution system and a region
  in one process. It verifies that a booking crosses three machines and settles.

At warp 60, a day takes 24 minutes. The measures of the 6-machine demo
are of 1 September 2026. At warp 60 the departure banks peaked at 16,315
messages a second through the switch, with about 17,500 aircraft
airborne. The demo then ran at warp 6, which is a 4-hour day. At that
pace a person can watch a departure's ground process, and each flight
carries 10 times the bookings.
[docs/full-throttle.md](docs/full-throttle.md#the-deployed-world-today)
has the measures, and works out what it would take to fly the passenger
loads of the airline industry.

The following came after that list. Each item says what is not built, or
links the list of it.

- **Aircraft, checks and spares.** A cancelled flight leaves its aircraft
  where it is. The later legs of the line then have no aircraft until a
  seat or the desk ferries or swaps one. Each aircraft flies 4 days
  between 2 routine checks, and a check needs 6 hours on the ground at a
  maintenance station. The sky that is compiled with the cabins has
  31,552 aircraft in its lines and 1,209 out of them: 429 spares, and 780
  in a heavy check on a day. A heavy check is a count of days, with no
  work and no cost.
  [docs/noc.md](docs/noc.md#the-checks) lists the parts of maintenance
  that are not in the plan.
- **Deferred defects.** An aircraft finds defects in service: 1 aircraft
  in 8 on a day, which is the world's own number. A defect is deferred
  under a minimum equipment list (jetway `pkg/mel`). A maintenance
  station closes it inside its repair interval of 3, 10 or 120 days. The
  aircraft flies with the limit of the item, and a limit can stop a leg.
  The maintenance desk then swaps the aircraft, holds the flight, has the
  defect fixed at the gate, or cancels. The lever `defects` sets the
  policy, and the lever `fix` chooses for 1 defect. An aircraft with no
  leg on a day stands, and a station does the work in that stand. In
  the baseline of 14 days the aircraft find 3,762 to 4,030 defects a
  day. After the first day the work costs $21.2 million to $24.5 million
  a day. On 4 days that were flown with the defects and without them,
  the defects add 22 to 34 cancelled flights a day
  ([docs/noc.md](docs/noc.md#the-baseline-of-14-days)).
  The world has 1 list of 13 items, the same for each carrier and each
  aircraft type. A station has no mechanics and no store, and no carrier
  extends an interval
  ([docs/noc.md](docs/noc.md#defects-and-the-minimum-equipment-list)).
- **Aircraft out of place and the recovery desk.** An aircraft that is
  out of place begins the next day where it stopped, and the desk sends
  it home. In the baseline of 14 days a day ends with 323 to 469 flights
  cancelled, 384 as a mean. It ends with 64 to 93 aircraft out of place
  ([docs/noc.md](docs/noc.md#the-baseline-of-14-days)).
  This desk mends 1 line at a time, with the aircraft of its station.
  Each hour 1 pass works the carriers in order, beside the day's loop.
  On the whole sky the pass of the first hour takes 2.5 seconds. Before
  30 December 2026 it took 38 seconds, and no flight left in them
  ([docs/noc.md](docs/noc.md#the-checks)).
  [docs/noc.md](docs/noc.md#a-new-day) has the rules of a new day, and
  [the same document](docs/noc.md#recovery-by-hand) has the levers
  `swap`, `ferry` and `position`.
- **The desk that solves the day.** When a day breaks many lines of a
  carrier, the lines want the same aircraft and the same seats. The
  operations desk can then give the carrier's whole day to a solver,
  jetway's `pkg/recovery`, and carry its plan out. A plan has the
  aircraft of each leg, the flights that it cancels, the flights that
  wait and the ferries. The solver holds a ferry to its pilots: a crew
  with the aircraft, reserves at a crew base after 90 minutes, or
  pilots who ride a flight of the carrier. Its cost has the passengers
  of each flight and their trips. The tool `recovery` and
  `GET /carrier/<code>/recovery?plan=1` give a seat or a model a plan,
  and carry nothing out. The lever `solve` has the desk solve the day
  and carry the plan out, and the lever `recovery` sets the carrier's
  policy. A plan that cancels more flights than the policy takes is a
  decision of the operations seat. 5 days were measured. On each, a
  plan that the desk carried out cancelled 2 to 19 flights more than the
  desks that mend line by line. On each of those days 3 % to 35 % fewer
  passengers missed a connection. A carrier that sets nothing therefore
  has `auto=off`, and its desk solves the day only when a seat or a
  model asks. The desk carries a plan out only when the solver's day
  agrees with the plan of the day within 5 flights or a fifth. With that
  guard it carried out the plan of 1 of the same 5 days, and mended line
  by line on the other 4
  ([docs/noc.md](docs/noc.md#the-days-that-break)). The
  solver's day has no reserve and no crew desk, the desk moves no crew,
  and the policy is not in the state file
  ([docs/noc.md](docs/noc.md#what-the-desk-that-solves-the-day-does-not-do)).
  The solver has each passenger of the carrier's book. The desk reads
  the day in 1 read (jetway v0.1.137, `store.DayReader`), the plan has
  the counts of the book as `book`, `not_in_day`, `passengers` and
  `kept`, and the desk carries out no plan whose book is not whole.
  Before 30 December 2026 a slow store left passengers of a large
  carrier out with no word
  ([docs/noc.md](docs/noc.md#what-the-solver-has)). In a live world of
  that day the plan of United had 200,849 of its 200,849 records.
  A live check on 27 December 2026 had a world of 12 carriers of Europe.
  A plan came back in 3 to 5 seconds for a carrier of 175 to 340
  flights. The seat had set `cancels=0`. One plan cancelled 5 flights
  more than the day had, and came to the seat as a decision with 2
  costs. The day cost about $871,000
  with no move and about $614,000 under the plan. The seat took the
  plan, and the desk made 5 swaps, 5 cancellations, 12 holds and 3
  ferries. The day as the solver then counted it was at about $825,000,
  because 4 ferries had no crew.
- **Crews that change aircraft.** The plan cuts each duty for 1 aircraft.
  Two crews then change aircraft with each other at a station. Each must
  have 40 minutes or more, and the 2 aircraft must be of 1 type. In the sky as
  it is compiled now, the crew changes aircraft in 5,256 of 53,556
  connections. A flight waits for a late crew, and each crew keeps its
  aircraft when the other crew is more than 90 minutes late. Pairings
  across days and pairings that an optimiser builds are not done.
  [docs/noc.md](docs/noc.md#crews-that-change-aircraft) has the rule, and
  [its last section](docs/noc.md#what-is-not-done) has the list.
- **The airports.** 331 airports have published mean taxi times of their
  own, and 321 of those are from the BTS on-time record of November
  2025. A departure waits in a queue for the runway, and 15 airports have
  a night rule. A flight that a night rule stops is held or cancelled,
  or it lands at the nearest open airport. An airport has no terminal,
  and a night rule that is a count or a quota is not in the plan.
  [docs/noc.md](docs/noc.md#the-airports) describes the airports, and
  [the list](docs/noc.md#what-is-not-built-at-the-airports) says what
  they lack.
- **Gates of 2 sizes.** An arrival waits for a free gate of its carrier.
  A gate has 1 of 2 sizes, and a wide-body aircraft takes a wide-body
  gate only. The compiled schedule gives 39,078 gates to 13,361 pairs of
  a carrier and an airport, and 2,315 of them are wide-body gates. A
  seat that runs operations is asked about an arrival that would wait
  more than 15 minutes. The arrival waits, goes to a remote stand with a
  bus of 15 minutes, or a tug takes an aircraft off a gate. In the
  baseline of 14 days, 60 to 68 arrivals wait for a gate on a day of a
  full schedule. 35 to 40 wait on a Tuesday or a Saturday. Each is an
  arrival of a narrow-body aircraft
  ([docs/noc.md](docs/noc.md#the-baseline-of-14-days)). No gate of
  1 carrier goes to another, and the autopilot tows no aircraft for an
  arrival ([docs/noc.md](docs/noc.md#the-gates)).
- **De-icing by the climate.** Snow or freezing rain puts de-icing in
  force, and a departure is de-iced at a pad before it asks for the
  runway. A weather system that the world draws brings snow to an
  airport by its climate. 2,475 airports have the mean temperature of
  each month from NOAA's station record. The compiled sky has snow
  under a drawn system on 105 of the 365 days of 2027. A de-icing costs
  $2,500, $5,000 or $10,000 by the size of the aircraft, on the line
  `de-icing` of the scorecard. 5 days were flown for 22 January 2027
  with each mechanism of the plan. 1,214 to 1,348 departures a day are
  de-iced at 31 airports, for $6.21 million to $6.85 million a day
  ([docs/noc.md](docs/noc.md#5-days-with-snow)). With the `deice` lever
  a carrier holds a departure
  at its gate before a de-icing. The world has no frost on a clear
  morning and 1 kind of fluid, and the rate of the pads is held against
  no measurement ([docs/noc.md](docs/noc.md#de-icing)).
- **Flow management.** In Europe the Network Manager gives a slot to each
  flight that a regulation holds. A cancelled flight frees its slot, and the
  flights behind it move up
  ([docs/business.md](docs/business.md#slots-on-the-day)). A flight to an
  airport of the United States is managed by a command centre. It calls
  an arrival rate and issues ground delay programs, ground stops,
  airspace flow programs, required reroutes and miles-in-trail. Each is
  an advisory in the FAA's form (jetway `pkg/tfm`). On the compiled sky
  of 15 January 2027 it issues 9 ground delay programs in Florida, for
  856 flights and 67,167 minutes. A seat exchanges the slots of 2 of its
  flights, and the autopilot makes no exchange.
  [docs/noc.md](docs/noc.md#flow-management-in-the-united-states)
  describes it. The messages of the FAA's collaborative decision making
  programme are not built, and
  [the list](docs/noc.md#what-is-not-built) has the rest.
- **Flight planning and dispatch.** The dispatch desk gives each flight
  a release 60 minutes before its time (jetway `pkg/dispatch`). The
  release has the alternate and whether the rules require it, each part
  of the fuel, and the weights against the limits of the aircraft. A
  carrier of the United States plans its fuel under 14 CFR 121.639,
  121.645 or 121.641, and each other carrier under the European scheme,
  CAT.OP.MPA.181. The flight plan names the alternate and the endurance,
  and the loadsheet has the fuel of the release. The lever `extrafuel`
  sets the minutes of holding fuel that a carrier adds, and `tanker`
  sets whether a flight carries fuel for the next leg. A flight in the
  air to an airport that takes no landing holds on its fuel, and then
  flies to its alternate. The rule is the same for a closure that is
  added to the day and for weather under the limits. Since 27 December
  2026 it is the same for an airport that a person closes from the globe
  ([docs/noc.md](docs/noc.md#a-destination-that-takes-no-landing)). A
  flight that is over a weight limit leaves cargo and then bags. Its
  loadsheet does not weigh the bags that it leaves (jetway v0.1.133). In
  the baseline of 14 days, 54,402 to 54,524 flights of a full day have
  an alternate that the rules require. 10,878 to 10,923 flights carry
  fuel for the next leg, which saves $1.179 million to $1.183 million a
  day. 12 or 13 flights a day leave payload behind, and 25 to 27 are
  still over a limit. 21 to 23 of them need more fuel than their tanks
  hold, and 4 are over their take-off weight. All but 2 are flights of
  a Boeing 777-300ER on a route of more than 12,500 km
  ([docs/noc.md](docs/noc.md#the-baseline-of-14-days),
  [docs/noc.md](docs/noc.md#a-flight-over-a-limit)).
  The desk plans no route and has no wind, and it lands no flight for
  fuel. A flight that leaves before a known closure begins, and lands in
  it, lands as planned. [docs/noc.md](docs/noc.md#dispatch) describes
  the desk, and
  [the list](docs/noc.md#what-the-dispatch-desk-does-not-do) says what
  it does not do. In a live check on a running world in December 2026, a
  person closed Munich from the globe. 5 flights were in the air to it.
  Each held 10 to 13 minutes and had Augsburg as its alternate. 3 landed
  there, and 2 landed at Munich after all.
- **The baseline of 14 days.** Each mechanism of the plan had a table
  of 14 days that was flown without the mechanisms that came after it.
  On 27 December 2026 the sky that is compiled with the cabins was
  flown for 14 days with all of them. They are the rosters, the least
  turn of each aircraft type, the days of the week and the checks. They
  are also the defects, the snow of the climate, the gates of 2 sizes,
  the dispatch desk and the cabins. That sky has 103,688 flights and
  17,035,981 seats a day. The first day is
  Sunday 24 January 2027, and the desks are on autopilot. On a day of a
  full schedule 103,219 to 103,351 flights fly, and on a Tuesday or a
  Saturday 93,488 to 93,529. A day has 323 to 469 flights cancelled,
  384 as a mean. The crews cancel 207 a day as a mean, 175 have no
  aircraft, and a night rule cancels 1 to 4. The figures do not grow
  from the first week to the second. The run found 5 faults that each
  need 2 mechanisms, and each is fixed. An aircraft with no leg on a
  day lost its defects. An aircraft that a swap left with no leg lost
  the defects of its day. The fuel for the next leg followed the line,
  and not the aircraft. An Airbus A321 with 230 seats had wide-body
  crews. The fuel for the next leg put a flight over its tanks by 1 to
  4 kg. 5 things are not mended. A cancelled flight
  keeps the minutes that the airports gave it. A spare has no defect.
  An aircraft that goes technical after check-in opens has no defect in
  the list. The release does not have the defects of the aircraft. The
  ground staff of a delay have no aircraft type.
  [docs/noc.md](docs/noc.md#the-baseline-of-14-days) has each table, and
  [the same document](docs/noc.md#what-the-mechanisms-did-wrong-together)
  has the faults.
- **Revenue management with a plan and its trials.** Each flight keeps a
  record of its booking window over 16 time frames. Each carrier also
  keeps a record of each whole trip over 1 or 2 legs. A network programme
  prices each leg in the booking window from those records. It earns
  0.56 % more of a day's fares on an ordinary day. A seat puts a plan of
  its own rules in force with the `plan` lever, and tries it first. A
  trial of United's 2,330 flights over 7 days takes about 13 seconds. In
  the booking window a carrier's travellers are its own, and a trip has
  2 legs at most, each in 1 cabin. Each cabin has its own record, its
  own limits and its own network programme. With a cabin in front, the
  default forecaster earns less than the reading class by class. The
  item "Cabins" has the figures.
  [docs/revenue-management.md](docs/revenue-management.md#where-it-differs-from-an-airlines)
  lists each difference from an airline's system.
- **Cabins.** An aircraft has up to 4 cabins: first (`F`), business
  (`C`), premium economy (`W`) and the main cabin (`Y`). The layout is
  by the aircraft type and the kind of carrier (jetway `pkg/cabin`). A
  network carrier has 2 cabins on a narrow-body, 3 on a Boeing 787-9 and
  4 on a Boeing 777-300ER. An ultra-low-cost carrier has 1 cabin on each
  type. The ladder has 17 classes, and premium economy is a cabin with
  its own seats, and not a brand. A traveller chooses a cabin by the
  room of its seat, the hours of the flight and the price
  ([docs/business.md](docs/business.md#who-chooses-which-cabin)).
  - **Revenue management by cabin.** Each cabin has its own record of
    bookings, its own forecast, its own limits and its own price of the
    next seat. A carrier overbooks its main cabin. It overbooks a cabin
    in front only when its `strategy` for that cabin says so, by that
    cabin's own record of who came. With `overflow` a main cabin sells
    on the seats that the records expect empty in front, in the last 7
    days. No carrier does that by default.
  - **A seat in front for a price.** A carrier offers a seat in the next
    cabin in front 2 days before departure, and again when check-in
    closes. The price is half of the difference between the lowest
    fares of the 2 cabins, and that share is the world's own. The seats
    that are left go to the members with standing, on an aircraft with
    2 cabins. The `upgrades` lever sets the prices, the day, the seats
    that the carrier keeps, and whether the passenger who pays is before
    the member. The money is revenue of the extras, and is not in the
    fares ([docs/business.md](docs/business.md#upgrades)).
  - **An oversold cabin.** A passenger whose cabin has no seat sits in
    the nearest cabin in front that has one. The passenger sits in a
    cabin behind only when no cabin in front has a seat. A member is
    before another
    passenger, and a higher tier before a lower. A passenger who is
    moved up pays nothing. A passenger who is moved down is owed a part
    of the fare, under Article 10 of Regulation 261 or 14 CFR 250.6. The
    scorecard has it as the cost line `downgrades`. The `oversold` lever
    sets `up then down`, `up` or `stay`
    ([docs/business.md](docs/business.md#an-oversold-cabin)).
  - **The figures.** In the calibration world of 27 December 2026 the
    front cabin is 0.671 full of passengers who bought its fares. They
    pay 3.0 times what a passenger of the main cabin pays for the same
    leg. A day of 4 carriers and 1,532 flights was flown with no offer
    of a seat in front and with the default offer. With the offer, the
    carriers sell 3,817 seats in front before the day and 347 at
    check-in, for $715,518, and give 1,219 seats to members. 72 in 100
    seats of business then hold a passenger who paid for the seat, and 6
    hold a member. Delta's president gave 75 and 12 for its domestic
    first class
    ([docs/business.md](docs/business.md#what-the-cabins-carry)).
  - **What is open.** With a cabin in front, fare adjustment earns 0.8
    to 0.9 % less than the unconstrained reading after 38 days, on each
    of 3 seeds. It is the default forecaster, it earned 0.9 % more
    before the cabins, and the cause is not found. No forecast knows
    that a traveller whom 1 cabin turns away buys in another. The front
    cabin is 0.67 full of paying passengers where 0.75 is published. In
    a trial of 2 days of the calibrated world, a carrier's main cabins
    have fares 0.4 % higher with no overbooking. The offer of a seat
    in front has 1 price, and each passenger sees it 1 time before the
    day. First has 1 class. An upgrade by a bid, with miles or with a
    certificate is not built, and an upgrade is of 1 flight. A network
    carrier of Europe has no short-haul cabin with a curtain that moves.
    23 of the 30 aircraft types that the growth tool leases have no
    layout, and 1 cabin
    ([docs/known-defects.md](docs/known-defects.md#open-selling),
    [docs/business.md](docs/business.md#what-is-missing)).
- **Brands.** A network carrier and a low-cost carrier sell the main
  cabin as the brands `BASIC`, `MAIN` and `FLEX`. An ultra-low-cost
  carrier has no ladder. In a test of 4 carriers and 1,532 flights, the
  day's revenue is $83.28 million with no brands and $88.62 million with
  the default ladders. The dollar figures of that test are of the fare
  level before 27 December 2026. So are those of the tests of the groups
  and of the programmes. Each of those days also had the fuel of a world
  of seed 0, where the world file has seed 1. The default ladder has no
  brands in first,
  business or premium economy, and a sale by teletype carries none
  ([docs/business.md](docs/business.md#what-the-brands-leave-out)).
- **Groups.** A group of 10 or more asks a carrier for seats on a flight
  of the next day, at a price for each seat. The seat that holds pricing
  accepts, makes a counter-offer or refuses. In the same test 37 groups
  ask, and the profit of the day is $224,993 more with them. A group asks
  for 1 flight and pays no deposit
  ([docs/business.md](docs/business.md#what-the-groups-leave-out)).
- **Loyalty.** Each carrier has a frequent flyer programme. A member
  earns miles and books an award seat when the carrier has one open. On
  an aircraft with 2 cabins the airport gives the members with standing
  the seats in front that the carrier did not sell. The carrier's
  partners buy miles. In the test of the 4 carriers the profit of the day is
  $25.68 million with no programme and $30.23 million with programmes. A
  member has no balance of miles from one day to the next, and the world
  has no bank and no card
  ([docs/business.md](docs/business.md#what-the-programme-leaves-out)).
- **Coupons, and the passenger who does not come.** Departure control
  changes each coupon at check-in, at the gate and at the door, and
  `-coupons` sets how often it writes. Since jetway v0.1.129 a passenger
  who does not come loses the later flights of the booking, and the
  `noshow` lever sets that policy. On a measured day of 1,532 flights,
  20,077 passengers did not come, and the carriers cancelled 1,308 later
  flights for them. A booking that a distribution system holds is left
  as it is, and a party that came in part is not divided
  ([docs/run-a-carrier.md](docs/run-a-carrier.md#a-passenger-who-does-not-come)).
- **Notices to the passengers of a cancelled or delayed flight.** A
  carrier tells its passengers at the contact that each booking carries,
  as the `tell` lever sets. The world sends no e-mail and no text
  message, and a sink counts each notice. A party with a new flight
  accepts it, asks for another flight, or asks for the money back. A
  passenger of a long delay has the same choice. Under Regulation (EC)
  261/2004 that is a departure at least 5 hours late. On a measured day
  the carriers told 4,940 of the passengers of 24 cancelled flights.
  [docs/run-a-carrier.md](docs/run-a-carrier.md#the-passengers-are-told-and-they-answer)
  describes it, and the end of
  [its measured day](docs/run-a-carrier.md#a-measured-day) lists what is
  not done.
- **Agencies and Regulation 261.** A booking that an agency makes on the
  day through a distribution system is in that system's book. The system
  marks the segment `UN` or `TK` and puts the booking on the agency's
  queue. An online agency takes 10 minutes to tell its customer, a travel
  management company 30 and a travel agent 120. The compensation of
  Regulation 261 on the scorecard follows the flights that each party
  was offered. On the measured day the compensation and the care are
  $1,536,532, against $836,975 under the older rule of 3 hours late for
  each passenger. A notice 2
  weeks or 7 days before the departure is not built
  ([docs/run-a-carrier.md](docs/run-a-carrier.md#the-compensation-of-regulation-261)).
- **The schedule compiler.** The compiler plans no flight into the hours
  of an airport's night rule. For that, 2,991 of the 103,688 flights of
  the compiled sky have another time. It keeps the spares and the
  aircraft of a heavy check out of the lines. It gives each flight its
  days of the week, and 9,836 flights are off on Tuesday and Saturday.
  1,050 aircraft then have no leg. The baseline of 14 days, in this
  list, has what flies and what is cancelled on those days. The
  schedule has no seasons, and the
  compiler's day is 0600 to 2200 UTC at each airport.
  [docs/noc.md](docs/noc.md#the-schedule-and-the-night-rules) has the
  night rules, and
  [the same document](docs/noc.md#the-days-of-the-week) the days.
- **Seats by role, the audit, the export and runs.** A seat's holder
  gives departments to other holders as roles. Each change to a carrier
  is 1 record of a hash chain, and a carrier's day leaves the world as
  CSV or JSON lines. A run scores a stretch of days.
  [Running a carrier](#seats-by-role-the-audit-and-the-export) describes
  each, with what is not done.
- **Money over days.** At each midnight the simulator closes each
  carrier's scorecard into its book, and profit goes to cash. Opening
  cash is 18 % of a year's revenue. One cost line, staff and overheads,
  carries what the world does not model. Its table is of Form 41 for
  2019, brought to 2025 by the carriers' own reports. A carrier outside
  North America has a share of that table for its region and its kind.
  The rate takes out what the events of a day cost in a measured week.
  That is 0.36 cents for an equivalent seat-mile of a network carrier,
  0.42 of a hybrid carrier and 0.52 of an ultra-low-cost carrier
  ([docs/business.md](docs/business.md#staff-and-overheads-that-the-world-does-not-model)).
  A carrier does not drop a service or fail
  ([docs/business.md](docs/business.md#what-is-missing)).
- **The margin of the recorded day.** On 25 December 2026 the hosted
  recorded day ended with margins of 33 to 36 % for the 3 network
  carriers and 42 % for Southwest. The carriers' reports for 2025 have
  1.5 to 9.2 %. The work of 27 December 2026 found 5 causes and fixed
  3 of them. The base fares had the taxes of the report's fare in them,
  which is about 10 points of margin. The cost table was of 2019, which
  is 14 to 15 points. The rate for staff and overheads paid 2 times for
  the events of a day, which is about 2 points. For an ultra-low-cost
  carrier it is 5 points. The fuel is the fifth cause,
  and it is part fixed by the fuel part of a fare. The recorded day was then
  measured at its own date, 26 November 2025, with the recorded price
  of fuel of $2.05 a gallon. With the cabins, United has 9.3 %,
  American 10.8 %, Delta 11.9 % and Southwest 22.9 %, with 0.78 to 0.81
  of the seats full. The
  reports have 8.0 %, 2.7 %, 9.2 % and 1.5 % for the year, and the day
  is the busiest of a year. Before the cabins, the day of 26 January
  2027 with fuel at $4.02 had 0.7 %, 3.3 %, 4.0 % and 10.9 %
  ([docs/business.md](docs/business.md#the-recorded-day-step-by-step)).
  `GET /carrier/<code>/finance` and the `finance` tool have the bridge
  of a carrier. Each line is in cents for a seat-mile, beside the
  published figure for the airlines of its region and its kind. On the
  day of 26 November 2025 the cost of each of the 4 carriers is within
  6 % of its reports. 3 findings are open. The maintenance line of a
  network carrier is 2 times the reports' line. The aircraft line is
  53 to 71 % over. Southwest's revenue for a seat-mile is 29 % over its
  report
  ([docs/business.md](docs/business.md#the-lines-of-the-recorded-day)).
- **A week of money.** A recorded day is the busiest day of a year. A
  measure therefore flies a week, Monday to Sunday, with the flights of
  each day of the week and the travellers of each date. It has United,
  Southwest, Spirit and Frontier of the test world of the United
  States. 2 weeks are in the months of the fares, with the recorded
  price of fuel. Each figure is of 27 December 2026, with the cabins.
  The week of 14 July 2025 has fuel at $2.21 to $2.29 a
  gallon. United has a margin of 9.3 %, Southwest 24.5 %, Spirit
  22.9 % and Frontier 23.4 %. In the week of 26 January 2026, with fuel
  at $2.06 to $2.28, they have 1.1 %, 16.0 %, 5.2 % and 7.7 %. A world
  that starts now has the fuel of its own date. In the week of 25
  January 2027, with fuel at $3.32 to $3.56 and no fuel part in a fare,
  they have -10.4 %, 6.2 %, -10.4 % and -7.4 %. Before the cabins that
  week was also flown with the fuel of another seed, $3.93 to $4.08. It
  then had -11.2 %, 2.2 %, -21.7 % and -17.8 %. The fares are of April
  2025 to March 2026, and the next item has the week with the fuel part
  of a fare. A Saturday of January has 26
  to 35 points less margin than its week, and no carrier takes flights
  out of a quiet day. Southwest earns too much. Its report for 2025 has
  1.5 % for the year. The year is an estimate from the first 2 weeks. It
  is 6.1 % for United, where the report has 8.0 %, and 21.2 % for
  Southwest. The other 8 carriers of that world and the other months
  are not flown
  ([docs/business.md](docs/business.md#a-week-of-money)).
- **The fuel part of a fare.** Until 27 December 2026 no fare followed
  the price of fuel. A network carrier had a surcharge on long
  international flights, and that surcharge is gone. Each fare of a
  carrier now has a fuel part. A carrier compares what it pays for a
  gallon with the $2.12 of the months of the fares. What it pays is the
  mean over 60 days, less what its hedges pay it. The difference counts
  in whole steps of 15 cents. The fuel part of a flight is the steps,
  times 15 cents, times the gallons that the carrier burns for a
  passenger over the distance. The carrier's share multiplies that
  amount. Each class of the flight has the same
  amount. At 9 steps a flight of 1,000 miles of the world's United has
  $21. A carrier on autopilot carries all of the change. The lever
  `fuelfares` sets the share from 1 to 200 per cent, or carries none. A
  ticket that is sold keeps its price, and an award has no fuel part
  ([docs/business.md](docs/business.md#the-fuel-part-of-a-fare)).
  The week of 25 to 31 January 2027 was flown 2 times, with the lever
  at off and with the autopilot's rule. The
  carriers pay $3.47 to $3.49 a gallon over 60 days in that week. With
  the fuel part United has -10.3 % where it had -10.4 %, and Southwest
  has 10.9 % where it had 6.2 %. Spirit has 0.9 % where it had -10.4 %,
  and Frontier 2.2 % where it had -7.4 %. A network carrier earns
  nothing more from the fuel part. Its travellers buy lower
  classes or do not fly. United loses 5.6 % of its passengers, and its
  revenue is 0.1 % lower. The margins
  of January 2026 do not come back, and no carrier takes seats out when
  fuel costs more. A carrier has the new fare on each seat at once,
  where an airline has sold a part of its seats before a rise. The
  world files no fee YQ, and the amount is the same in each cabin
  ([docs/business.md](docs/business.md#a-week-of-money-with-the-fuel-part)).
- **Carriers outside the United States.** Until 27 December 2026 each
  carrier of the world had the cost table of the United States. The
  fares of Europe are 0.60 of the fare line. On a closed day of a
  European world each carrier lost 50 to 120 % of its revenue. A carrier
  now has a share of the table for its region and its kind. The shares
  of Europe are 0.97 for a network carrier, 0.76 for a hybrid carrier
  and 0.61 for an ultra-low-cost carrier. They are from the reports of
  Lufthansa Group, Air France-KLM, easyJet and Ryanair, each for its
  year of 2025 or of 2025 to 2026. The
  shares of Latin America are 0.47 and 0.57, from Copa, LATAM and Azul.
  The other shares are estimates, each the share of its region's fares.
  They are 0.55 for Asia, 0.75 for the Middle East, 0.90 for Africa and
  0.80 for Oceania. So is the 0.70 of an ultra-low-cost carrier of
  Latin America.
  A measure flew 4 carriers of a European world on 26 January 2027,
  with a reference price of fuel of $3.33 a gallon. Each figure is of
  27 December 2026, with the cabins. With no fuel part in a fare,
  Lufthansa has -27.9 %, Air France -15.7 %, easyJet -4.9 % and
  Transavia France -25.6 %. With the fuel part, which is the world as
  it starts, they have -26.0 %, -15.6 %, 1.3 % and -16.0 %. easyJet
  earns money with the fuel part, and each other carrier loses money.
  The next figures are of the day with the fuel part, in US cents for a
  seat-mile. The world's
  easyJet earns 14.42 and costs 14.23, where easyJet's report has 13.69
  and 13.03. The world's Lufthansa earns 20.45 and costs 25.91, on
  flights of 577 miles with no long flights. The 2 groups report 17.13
  and 16.62 on all their flights. 5 findings are open. 3 are the cabin
  of a network carrier of Europe, the aircraft line and what the law
  owes a passenger. 2 are the events of a day and the revenue of
  Transavia France. At the price that easyJet paid
  for fuel in its year, the fuel line is about a third less, which is an
  estimate
  ([docs/business.md](docs/business.md#carriers-outside-the-united-states)).
- **Security.** In September 2026 a pass with 6 auditors over both
  codebases covered everything that the internet can reach. The control
  plane between the world's machines is behind the world's secret, the
  switch ports need tokens, and the consoles are read-only for
  strangers. In December 2026 the threat model gained the seats by role,
  the audit's chain and the export's token. That work found 1 fault of
  high severity, which is fixed. It was a cross-site scripting (XSS)
  fault through an apostrophe in the name of a model. On 30 December
  2026 the owner reported XSS that lets a script take a token. Each page
  of both codebases was read for each place where data can become markup
  or script. That read found 1 critical fault, 2 of high severity and 2
  groups of medium severity, and each is fixed
  ([docs/security.md](docs/security.md#findings-and-fixes-of-30-december-2026)).
  An answer of a joined world goes out under this world's own headers.
  Each page puts a value of the data into its markup as text, and has a
  content security policy with a nonce. A test reads the script of each
  page for HTML that is built from a value with no escape (jetway
  v0.1.138, `pkg/pageguard`). A browser still keeps a seat's token in
  its storage, and that is 1 of the 9 decisions that
  [docs/security.md](docs/security.md#decisions-still-open) lists as
  open.
- **Recordings.** A flight recorder plays back every seat's run with the
  simulation clock on every line. Claude ran Jet2 for a recorded day, as
  described above.
- **Memory and the lobby.** Regions no longer run out of memory, because
  flown records leave the books 3 hours after departure and settlement
  files are built on request. The lobby answers in under 1 second from a
  cache.
- **Crews, agreements and the operations centre.** Every carrier has
  named crews, labour agreements and a network operations centre. The
  roster staffs each duty under Part 117's cumulative limits (jetway
  v0.1.96 `pkg/crew`). The scorecard prices crews by their agreements
  and passengers by the law that covers their flight. The operations
  centre projects the cost of forecast weather by Monte Carlo. See
  [docs/noc.md](docs/noc.md).

Each of those came from the world growing and Jetway breaking somewhere
new. Jetway is now at v0.1.147, and every fix carries a regression test
that failed before it.

The following are not yet done:

- Filling a recorded day to the passenger load that the day had.
- Weather systems that close an area outside the United States, with the
  regulations of the Network Manager that follow. In the United States
  an airspace flow program and a required reroute take flights around
  an area.
- A schedule with seasons. A flight has its days of the week, and the
  same schedule in each month.
- The weekday calendar on a world of several machines, and in a
  schedule file (SSIM).
- Crew regimes other than 14 CFR Parts 117 and 121, starting with EASA
  ORO.FTL.
- A route over airways and the wind in the fuel of a flight. The fuel
  rules of the states that are neither the United States nor of the
  European scheme.
- The reserves and the crew desk in the problem of the desk that solves
  the day. Until then a carrier's desk solves the day only when a seat
  or a model asks.
- Terminals at an airport, and a gate of 1 carrier for another.
- A forecaster that reads 2 cabins together, a discount class of first,
  and an upgrade by a bid or with miles.
- The work and the cost of a heavy check, the mechanics and the store
  of a station, and an equipment list for each aircraft type.
- Identity for seats: accounts, history across days, a season.
- A run of the Kubernetes layout on a cluster.

[docs/missing-systems.md](docs/missing-systems.md) lists the systems that
a full airline runs and this world does not.
[jetway's docs/production-gcp.md](https://github.com/adamf/jetway/blob/main/docs/production-gcp.md)
works out what it would take to run jetway in production on Google Cloud,
with production load and high availability.
[docs/known-defects.md](docs/known-defects.md) lists the faults that a
review of the logic found, those fixed and those still open.
[docs/lock-ups.md](docs/lock-ups.md) is a search for the ways a world
that is up can stop: what it found, and the 2 tools to make it again.

## Licence

The licence is MIT. The vendored OpenFlights data has a separate licence,
the Open Database License. See Data below.

## Data

`data/` vendors the [OpenFlights](https://openflights.org) database of
airports, airlines and routes, under the Open Database License. The
snapshot is allowed to be stale by design. The simulation needs a
plausible planet. It does not need this year's planet. A current OAG or
Cirium snapshot compiled with the same compiler produces today's world.

The other numbers of a world come from the sources below. Each document
names its sources where it uses them.

| Source | What the world takes from it | Described in |
| --- | --- | --- |
| US Bureau of Transportation Statistics (BTS), the on-time performance record | The recorded day of 26 November 2025, in `data/bts/`. The mean taxi times of 321 airports of the United States, from November 2025. The 109 columns of the `flights` export. The minutes that a schedule has over the mean flown minutes of a leg, and the spread of the flown minutes, by 6 bands of distance: `internal/refdata/data/block-allowance.csv`, made by `scripts/block_allowance.py` from the 612,628 flown flights of November 2025. | [The recorded day](#the-recorded-day), [docs/noc.md](docs/noc.md#taxi-times), [docs/noc.md](docs/noc.md#the-schedule-by-the-local-clock), [docs/run-a-carrier.md](docs/run-a-carrier.md#the-flights-as-the-on-time-record-has-them) |
| US Bureau of Transportation Statistics, the T-100 Segment record of July 2025 to June 2026 | For the schedule by the local clock: the routes, the aircraft types, the departures, the seats and the ramp minutes of the carriers that fly in, to or from the United States, and the regional operators that fly for them. For each schedule: the block time of 33 aircraft types over a distance, from the ramp minutes that were flown (`internal/refdata/data/block-times.csv`, made by `scripts/block_table.py`) | [docs/noc.md](docs/noc.md#the-schedule-by-the-local-clock) |
| `MrAirspace/aircraft-flight-schedules` at GitHub, the release of the third quarter of 2026. The publisher made each flight from the ADS-B tracks of ADSB.lol, with the aircraft types of adsbdb.com and the routes by callsign of Virtual Radar Server. Open Database License 1.0 | For the schedule by the local clock: the routes, the aircraft types, the count of flights, the hours of the day and the fleet of 62 carriers outside the United States. The 5 tables `data/adsb-*.csv` are made from the file and are in this repository under the same licence. The file is not in the repository | [docs/noc.md](docs/noc.md#the-flights-that-were-flown) |
| US Department of Transportation, the Consumer Airfare Report | The level of the fares by distance, from the 1,000 largest city pairs of the United States, and the passengers a day of a market | [docs/business.md](docs/business.md#fares) |
| US Energy Information Administration | The Gulf Coast spot price of jet fuel for each trading day from April 1990 | [docs/business.md](docs/business.md#fuel) |
| US Transportation Security Administration | The count of passengers at its checkpoints for each day of 2025, for the travellers of each day of the week and each month | [docs/business.md](docs/business.md#the-calendar) |
| EUROCONTROL | The taxi times of 10 airports of Europe, and the means for the airports that have none of their own. The fuel that a flight burns, from the emissions calculator. The formula of the en-route charge. The slot messages of the ATFCM Users Manual. | [docs/noc.md](docs/noc.md#taxi-times), [docs/business.md](docs/business.md#fuel), [docs/business.md](docs/business.md#airports), [docs/missing-systems.md](docs/missing-systems.md#operations-systems-mostly-off-the-wire) |
| Jacobs, Review of Airport Charges 2024 | The charges for a landing and a take-off at 50 airports | [docs/business.md](docs/business.md#airports) |
| US Form 41 for 2019, from the MIT Airline Data Project | The table behind the rate for staff and overheads, and the block hours of an aircraft in a day | [docs/business.md](docs/business.md#staff-and-overheads-that-the-world-does-not-model), [docs/business.md](docs/business.md#growth) |
| The reports of United, Delta, American and Southwest for the fourth quarter of 2019 and of 2025 | The cost for a seat-mile without fuel that brings the table of 2019 to 2025, and the published figure beside each line of a carrier's bridge | [docs/business.md](docs/business.md#staff-and-overheads-that-the-world-does-not-model), [docs/business.md](docs/business.md#the-lines-of-the-recorded-day) |
| The reports of Lufthansa Group, Air France-KLM, easyJet, Ryanair, Copa, LATAM and Azul, each for its year of 2025 or of 2025 to 2026 | The share of the cost table for a carrier of Europe and of Latin America, and the published figure beside each line of the bridge of a carrier of Europe | [docs/business.md](docs/business.md#carriers-outside-the-united-states) |
| US Government Accountability Office, report GAO-20-191 | The targets for the bookings that do not come and for the passengers who are denied boarding | [docs/business.md](docs/business.md#calibration) |
| The Passenger Origin Destination Simulator, from Peter Belobaba's lectures for MIT course 16.75J | The constants of a traveller's choice, and the 16 time frames of a booking window | [docs/business.md](docs/business.md#travellers), [docs/revenue-management.md](docs/revenue-management.md#what-the-model-is-taken-from) |
| The airports' own documents | The night rules of 15 airports | [docs/noc.md](docs/noc.md#night-rules) |
| US National Oceanic and Atmospheric Administration, GHCN-M version 4 | The mean temperature of each month from 1991 to 2020 at the station nearest to each of 2,475 airports, for the snow of a drawn weather system | [docs/noc.md](docs/noc.md#de-icing) |
| The airport planning documents of Airbus, Boeing and Embraer | The task rates of a turnaround | [docs/business.md](docs/business.md#the-turnaround) |
| Wikipedia's pages for the aircraft types | The cruise speed of the Airbus A320, the A321 and the ATR 72, and the fuel that the tanks of 5 types hold, for a dispatch release | [docs/noc.md](docs/noc.md#the-figures-of-an-aircraft) |
| The fleet tables of the carriers' articles in Wikipedia | The seats of each cabin by aircraft type, for a network carrier, a low-cost carrier and an ultra-low-cost carrier | [docs/business.md](docs/business.md#the-layouts) |
| Regulation (EC) No 261/2004, Article 10, and 14 CFR 250.6 | What a carrier owes a passenger who is moved to a cabin behind the booked one | [docs/business.md](docs/business.md#an-oversold-cabin) |
| What United, Delta, Japan Airlines and Ryanair said of fuel and fares in 2026, and a notice of the US Department of Transportation of 2012 as a page quotes it | The form of the fuel part of a fare: the baseline, the step, the fuel of a passenger and the delay | [docs/business.md](docs/business.md#the-fuel-part-of-a-fare) |
| aviationweather.gov | The terminal forecasts that a projection and `skyd -live-weather` read | [docs/noc.md](docs/noc.md#real-forecasts) |
| [Natural Earth](https://www.naturalearthdata.com) | The coastlines of the globe at 1:110m, in the public domain | [internal/eye](internal/eye) |

[internal/refdata/SOURCES.md](internal/refdata/SOURCES.md) lists each
data file with its publisher and the date on which it was read.
[docs/business.md](docs/business.md) and [docs/noc.md](docs/noc.md) name
the papers, the court records and the company reports behind the other
constants, and say which numbers are estimates.
