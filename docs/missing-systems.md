# The systems that are not here yet

wholesky runs the passenger side of a day of aviation. This covers
reservations at the carriers, sales at the distribution systems, and
departure control and sortation at the airports. The datalink and air
traffic services (ATS) networks run beside them. Seat inventory, schedule
changes and reaccommodation are also modelled. These are the core systems
of an airline's IT. The model
is now complete enough that the missing systems are visible. This
document lists the systems a full airline runs that the world does not
model. For each system it says what the system would add and what it
would exercise in jetway. The list is ordered by each system's share of
the day's traffic and by how much of that traffic jetway could carry
today.

## Large systems on the wire

**Fares and pricing (ATPCO, fare rules, taxes).** Done. Every booking is
priced before the sell against a fare filing derived from the schedule
(jetway `pkg/fare`). The engine divides a journey into fare components
and priceable units, applies each fare's rules, and returns the lowest
price with a fare calculation line (jetway v0.1.97). The filing has a
ladder of 17 classes per market, through fares over a carrier's own and
its partners' connections, and fares limited to a channel or a corporate
account. The Airline Tariff Publishing Company (ATPCO) filing itself is
licensed. The amounts are therefore synthetic. They are calibrated to
the US Department of Transportation's Consumer Airfare Report. A
carrier's fares follow what it pays for fuel: each fare has a fuel
part, the same in each cabin. The world files no fee of the carrier
(YQ) for it. See [business.md](business.md).

**Ticketing and settlement (BSP/ARC, interline billing).** The Billing
and Settlement Plan (BSP) side is done, in jetway v0.1.72 `pkg/bsp` and
wholesky `internal/settle`. It is specified against IATA's public DISH 23
handbook. A settlement plan runs at boot and at every day wrap over what
the distribution systems ticketed. It gives each airline its HOT file and
reconciles the file against the carrier's own book. The HOT file has
headers, a transaction per document with amounts, commission, coupons,
passenger and payment, and office and file totals. Amounts are over-punch
signed. Teletype carriers receive their ticket numbers as SSR TKNE
(v0.1.73), and the books then agree. The files are served at
`/settlement/<carrier>.hot`. The globe's money bar shows the day's gross.
On a world of several machines each region and distribution system settles the
books it holds, and the core merges the views. Where the agent's book is
on another machine, the carrier's copy is the report, and the plan counts
it as unverified. The numbers carry a caveat. The carriers' in-memory
books are bounded by `-max-records`. On the recorded day, a large
carrier's older records are therefore evicted before the plan runs. Those
records show as documents that the agent reported and that the carrier
does not hold. The cause is eviction and not a wire fault. Interline
billing is done as far as the method goes, in jetway v0.1.77
`pkg/prorate` and wholesky `internal/interline`. The plan bills every
coupon that one carrier has flown on another carrier's document,
codeshare or not. A coupon is flown when the flight leaves with the
passenger on board: see
[the coupons at the airport](run-a-carrier.md#the-coupons-at-the-airport).
The recorded day has 7,000 codeshare coupons before it flies. A
codeshare booking that is sold on the day is billed too (jetway
v0.1.129): the marketing carrier passes the ticket on to the operating
carrier. A coupon
is worth its part of its own fare component, which the pricing divides
by miles. A record without that detail is prorated whole by miles. The
operating carrier invoices the ticketing carrier the coupon's share less
a service charge. The charge is 9 per cent between carriers with only an
interline agreement, 6 per cent inside an alliance, 7 per cent on a
codeshare and nothing inside a joint venture.
There is 1 invoice per pair of carriers. The invoices are served at
`/billing.json` and `/billing/<biller>-<billed>.json`, and merged across
machines like the settlement. This is not IATA's IS-XML, because the
passenger record structures are behind the SIS participation guide.
Refunds are done (jetway v0.1.78). When the traveller cancels a ticketed
booking, the booking is refunded first. Open coupons go back, and used
coupons stay used. The plan reports the document again as a refund with
every amount reversed, dated when the money went back. The commission
therefore comes back with the refund. Exchanges are done (jetway
v0.1.80). When the IROPS engine reprotects a passenger, the ticket is
reissued over the new itinerary, and the old document's open coupons are
marked exchanged. The plan reports the new document with the original
issue behind it (BKS46) and the old document's value as its form of
payment (BKP84 EX). The plan also writes the RET file that the agents
would send it (jetway v0.1.82, chapter 5 of the same handbook). The file
is served with `GET /ret/<gds>.txt` on any machine that holds a
distribution system's book. The plan here still reads the books directly
and not the file. Agency memos are done (jetway v0.1.83). A
carrier's own copy of a record can price the passenger differently from
what the agent reported. The carrier then debits the shortfall with an
ADM or credits the excess with an ACM. Each memo names the document it
corrects in BKS45, as the handbook lays it out. The statement counts the
memos and their net. The memos carry a caveat. The world's agents and carriers
price from the same tariff, so memos are rare by construction. A machine
that holds only one side raises no memos. A passenger who does not come
for a flight loses the later flights of the booking (jetway v0.1.129).
The carrier's system cancels them, gives the seats back to sale, and
suspends or refunds the unused coupons by the fare's own rule: see
[a passenger who does not come](run-a-carrier.md#a-passenger-who-does-not-come).
These parts are not done: net
reporting and card data, the Prorate Manual's provisos, and rejections
and billing memos between the carriers. The provisos are minima, factors
and special agreements.

**Revenue management.** Revenue management is done as far as the method
goes (jetway v0.1.67). `pkg/inventory` sells under nested class
authorisations. An EMSR-b controller sets the authorisations from a
demand forecast by class, and re-optimises them on every question. EMSR-b
is Belobaba's heuristic, the textbook method. Every carrier in the world
now runs it with the tariff's forecast. The forecast uses the class mix
the demand draws from, with total demand a tenth above the cabin. The
deep discounts therefore close while full fare sells to the last seat.
The forecaster now reads the booking curve with additive pickup. The
forecast for a class is what the class has sold plus the share of its
baseline demand still to come. The time to departure is measured on the
world's clock. A
flight selling behind its curve reopens its discounts during the day. A
flight ahead of its curve protects harder. Network control is on too
(jetway v0.1.81). The ladders give each leg a bid price, which is the
fare of the cheapest class still open, or the displacement cost. A
connecting itinerary on a single carrier is accepted only when its
through fare covers the sum of the legs' bid prices. This is the additive
leg bid-price heuristic. The network linear programme is on top of the
heuristic (jetway v0.1.83-84). Every 30 seconds each carrier solves the
deterministic programme over each point its book connects through. The
programme assigns seats to itineraries by fare within the legs departing
in the next 4 hours, within each product's demand still to come. The
demand to come is the forecaster's by class for the local passengers, and
the booking curve's for the connecting paths sold. The duals of the leg
capacities replace the ladders' displacement costs as bid prices. A leg
the programme did not reach falls back to its ladder. The solver is a
plain dense simplex. A connecting point is therefore bounded at 120 legs,
and the most-booked paths are kept. Each carrier now learns the forecast
from its own flights (jetway v0.1.105). `inventory.History` holds a
flight's booking record by time frame and by the lowest class on sale.
It divides the bookings by the time on sale, and it applies the marginal
revenue transformation of Fiig and others (2010) before EMSR-b. A test
shows that a forecast which reads its own sales as demand spirals down,
and that this one does not. That record is by flight leg. Each carrier
also keeps a record of each whole trip over 1 or 2 legs, and a network
programme prices each leg in the booking window from those records
([revenue-management.md](revenue-management.md#what-the-optimiser-does)).
Each carrier now overbooks its main cabins
(jetway v0.1.106). It keeps a record of who came for each flight, and it
sets each cabin's limit by the cost-based model of Belobaba's lecture.
Departure control makes a booked passenger at a full cabin wait for a
seat, asks for volunteers, and denies boarding to the rest. It does not
report those passengers as no-shows. A booking is cancelled before the
day by its fare's rules, and each main cabin keeps a record of its
cancellations
([revenue-management.md](revenue-management.md#bookings-that-are-cancelled)).
A no-show forecast by passenger is still missing. Each carrier sells
extras from its own price list (jetway v0.1.107, `pkg/ancillary`): bags,
seats, the internet, food and drinks, counted at the door for the
passengers who flew. No document is issued for a sale, and the fee is
not in the price that a traveller compares. A carrier that holds its
last seats for its own channels values a request by the channel that
asked (`inventory.Controller.Value`). A sale on the carrier's own site
is made on the carrier's own node (jetway v0.1.100).

**Interline through check-in (IATCI).** IATCI is done (jetway v0.1.61-63,
`pkg/iatci`). Of the connections, 1 in 4 crosses carriers. The first
carrier's departure control asks the second carrier's departure control
over the switch with a DCQCKI. The second carrier seats the passenger on
its own flight and answers with a DCRCKA. The seat travels with the
connection. The structures are the PADIS release 01.1 layouts as publicly
mirrored. The members-only implementation guide was not consulted.

**Schedules distribution (SSIM, ASM/SSM in full).** Schedules distribution
is partly done. An aircraft going technical is modelled (jetway v0.1.65).
Of the flights, 1 in 150 is substituted after check-in opens. Departure
control rebuilds the cabin, then re-seats passengers or denies boarding.
The inventory shrinks to the new aircraft. The distribution systems
receive the ASM EQT and queue the bookings. Time changes are done too
(jetway v0.1.66). A flight running 46 minutes or more late is announced
about 2 hours out as an ASM TIM. The distribution systems move the sold
segments to the new times at TK and queue the advice. The panel shows
STD → ETD. The SSIM file is now a source too (jetway v0.1.68). `pkg/ssim`
writes chapter 7 records to the layout that 2 open-source parsers share.
`worldc -ssim` writes the compiled day as 1 carrier file after another,
with codeshares as DEI 050/010 segment data. `skyd -ssim` takes the day's
flights from such a file in place of the manifest's flights. A carrier's
own schedule file can therefore fly. The compiler still supplies
rotations, delays and the recorded day, because no schedule file carries
them.

The compiler has a second schedule, `worldc -clock local`: each
departure by the clock of its airport, banks at the hubs of the network
carriers, the carriers that no longer fly taken out, the type of each
route from the route file, and the United States from 12 months of the
T-100 record. The simulator does not fly it yet, and the default is the
schedule of before ([noc.md](noc.md#the-schedule-by-the-local-clock)).
The schedule has 1 season, and outside the United States its routes are
of 2014.

**Baggage reconciliation and tracing (BRS, WorldTracer).** Reconciliation
is done (jetway v0.1.59). At the door, every bag the hold reported loaded
is matched to a boarded passenger. Unaccompanied bags hold the door until
sortation is told to pull them. Short-shipped bags are named for the
rush. The panel shows the count. The rush is done too. A short-shipped
bag follows on the carrier's next flight over the sector. Sortation is
told to load it. The arrival station's bag office is told to expect a bag
without its passenger, with a BUM (jetway v0.1.79). The panel says which
flight the bag rode. Tracing files are done as a profile (jetway
v0.1.83). When the passengers' flight lands without their bags, the
arrival station's tracing desk opens an AHL per bag. When the rush flight
lands, the bags come off alone. The desk raises an OHD for each bag and
matches it to the open file on the tag. The desk then sends the FWD that
delivers the bag, and closes the file. The panel shows the sequence per
departure. The
bag office's counters run on the carrier. WorldTracer is SITA's system,
and its formats belong to the vendor. The element codes here are the ones
that handler training material reproduces, and unknown elements are kept
verbatim. This is therefore the world's profile of a tracing file and not
the vendor's format. Nothing here loses a bag beyond the next flight.

**Border and government (APIS, PNRGOV, Secure Flight, timatic).** APIS is
done (jetway v0.1.64, `pkg/paxlst`). It is specified against the public
WCO/IATA/ICAO guide and tested on the guide's worked examples. Every
international door close sends the border control agency the flight-close
passenger list. The agency counts travellers by arrival. PNRGOV is done
(jetway v0.1.66, `pkg/padis`). It is specified against the free IATA
PADIS PNRGOV guide and tested on the guide's worked example. Every
international flight pushes its records to the state once when the name
list goes out. It pushes them again at the door with each traveller's
seat, sequence and bags. Secure Flight-style vetting before a boarding pass and timatic
are not done.

## Operations systems mostly off the wire

**Crew.** Crew is done as far as legality, rosters, pay and labour go
(jetway v0.1.85 and v0.1.96 `pkg/crew`, wholesky `internal/dayplan` and
`internal/workforce`). 14 CFR Part 117's Tables A and B, the 2-hour
extension, the cumulative limits of §117.23 and the rest of §117.25 are
transcribed and tested value by value. So are the flight attendant rules
of §121.467 and §121.391. Every tail's rotation is cut into duties as
scheduled, and 2 crews change aircraft with each other where both
aircraft are on the ground together. A leg waits for a crew that comes
off a late flight of another aircraft. Where that crew does not come or
is more than 90 minutes late, each of the 2 crews keeps its aircraft. Every carrier has a roster of named captains, first officers
and flight attendants by crew base and fleet. The roster staffs each
duty with members who are legal for it against their own records of the
last 28 days. Each duty is checked again with the day's delays. A pilot
who times out, goes over a cumulative limit or calls in sick at report
is replaced by a reserve on call at a crew base, with 90 minutes more
delay. Away from a crew base, or with no reserve left, the flight is
cancelled for crew, code A. Each day's flying goes into the records for
the next day. Labour agreements price every duty, and their standing
moves sick calls and grievances. On the recorded day the duties are
reported, and no new flight is cancelled. [noc.md](noc.md) describes all
of it. These parts are not done: pairings that an optimiser builds,
separate pairings for pilots and cabin crew, pairings across days,
deadheads,
monthly guarantees, Part 117's Table C for augmented crews, and any regime
other than Parts 117 and 121. The rules are a value, and EASA ORO.FTL
would be another table.

**Network operations.** Done as a desk and a set of tools (wholesky
`internal/noc`, `cmd/skynoc`). Every carrier's operations centre sees the
weather forecast over its stations, its regulations, its crews and the
day so far. Three hours before weather arrives, it projects the cost of
each recovery policy by Monte Carlo or Latin hypercube sampling, with
common random numbers between policies, and sends the seat a decision.
The policies are absorb, thin the schedule ahead of the weather, and bring
in standby crews. Projections also run a tornado of sensitivities, stress
cases, and a bootstrap of own delays from a recorded day. A projection can
read the real terminal forecasts from aviationweather.gov. Anyone can add
weather, ground stops, closures, sick-outs and aircraft gone technical to
the running day. A seat or the desk recovers a line with a swap of 2
aircraft of 1 type, a ferry, or a positioned crew
([noc.md](noc.md#recovery-by-hand)). The line desk recovers 1 line at a
time. A solver, jetway's `pkg/recovery`, plans the carrier's whole day:
the aircraft of each leg, the cancelled flights, the flights that wait
and the ferries, with the passengers of each flight and their trips in
the cost ([noc.md](noc.md#a-desk-that-solves-the-day)). A seat or a
model asks it for a plan, or has the desk carry one out. The desk of a
carrier solves the day by itself, from 3 lines in trouble, when the
carrier's policy says so, and no carrier's policy says so until it is
set: on the measured days a plan that the desk carried out cancelled
more flights than the line desk.
The plan of that desk moves no crew. The solver gives a leg to another
crew, calls a reserve and positions a crew, and the world's desk has no
lever for the first.

**Maintenance and aircraft rotation.** Tails are rotated through the
schedule. One flight in 150 goes technical after check-in opens. A spare
of its type takes the flight when one stands at the airport. With no
spare a smaller aircraft takes it: the cabin is re-seated, the overflow
is denied boarding by name, and distribution receives an equipment change
ASM (see Schedules). Each aircraft has a routine check: it flies 4 days between 2
checks, has its check when it stands 6 hours at a maintenance station of
its carrier, and does not fly over its limit. The operations desk swaps
an aircraft that is due with one whose day ends at a station (see
[noc.md](noc.md#the-checks)). A compiled schedule keeps spares and the
aircraft of a heavy check out of its lines, and the desk gives a spare to
a flight whose aircraft goes technical. An aircraft finds defects in
service (jetway `pkg/mel`, wholesky `internal/dayplan`). A defect that
the equipment list lets it fly with is deferred with its repair category.
The aircraft flies with the limit of the item, a maintenance station
closes the defect in a stand that has the hours and the part, and an
aircraft whose defect is over its interval does not fly (see
[noc.md](noc.md#defects-and-the-minimum-equipment-list)). What is missing
is the rest of a maintenance programme: the work and the cost of a heavy
check, the mechanics and the store of a station, a list for each aircraft
type, and a defect that cannot be deferred as a fact of the aircraft.

**Flight planning and dispatch.** Partly done (jetway `pkg/dispatch` and
`pkg/ats`, wholesky `internal/dispatch`, `internal/dayplan` and
`internal/sim`). Each flight has a dispatch release 60 minutes before
its time: the minutes of its route, its alternate, each part of its
fuel under 14 CFR Part 121 or the European fuel scheme, and its weights
against the limits of the aircraft. The flight plan names the alternate
and the endurance, the loadsheet has the fuel of the release, and the
scorecard's fuel line follows it. A carrier sets its extra fuel and
whether it carries fuel for the next leg. A flight whose destination
closes while it is in the air holds on its fuel and then flies to its
alternate. [noc.md](noc.md#dispatch) describes it, with each page that
was read and each number that is the world's own. These parts are not
done: a route over airways, the wind, the weight of each passenger in
the burn, a landing for fuel, and the rules of the states that are
neither the United States nor of the European scheme.

**Weather and air traffic flow.** Weather and air traffic flow are done
in the European form (jetway v0.1.85 `pkg/atfm`, wholesky
`internal/dayplan`) and in the form of the United States (jetway
`pkg/tfm`). A flight to an airport of the United States is managed by a
command centre: a called arrival rate, a ground delay program with a
scope, a ground stop, an airspace flow program, a required reroute and
miles-in-trail. Each is an advisory in the FAA's own form, and a
carrier's flow desk substitutes its flights between its slots.
[noc.md](noc.md#flow-management-in-the-united-states) describes it. The
rest of this paragraph is the European form. The synthetic day draws 2 to 4 weather systems from
the date. Each system is a few hundred kilometres across and sits over a
busy airport for 3 to 6 hours. It cuts arrival rates to between a half
and three quarters. The Network Manager regulates every airport under a
weather system. Arrivals in the window are held to the reduced rate,
first come first served. Each held flight gets a slot 2 hours before
off-block. The slot is a SAM with the calculated take-off time, the
regulation's name and the cause, WA 84 for weather at destination. The
SAM is in ADEXP to EUROCONTROL's public ATFCM Users Manual and tested
against the manual's own examples. The carrier's operations centre
receives the slot through jetway's Ground seam, and the panel shows the
CTOT. A late aircraft's delay passes to its next leg after the turn, as
late aircraft, code 93. The day's delays therefore chain. On the recorded
day, the record's NAS and weather minutes become the slots that explain
them. The globe shows the weather cells in force. Each regulation keeps
its slot list. A cancelled flight gives its slot back when the
cancellation is announced, and the flights behind it move up. In Europe
the list is rationed again, first planned first served. Under a ground
delay program in the United States and Canada the slot stays with its
carrier, and compression moves another carrier's flight up only when
the owner cannot use it. A flight that sends REA takes a free slot at 5
minutes' notice instead of 30. These parts are not done: the FAA's CDM
messages, whose forms are in files and on no public page, and en-route
regulations of the Network Manager. A required reroute takes flights
around an area in the United States. Elsewhere, weather that closes an
area outright instead of slowing it is not done. SMM and SIP are parsed and
built, but no component sends them yet.

**Airport systems.** These are common-use check-in (CUPPS), gate
management, FIDS, stand allocation and de-icing. The day's plan has a
part of them ([noc.md](noc.md#the-airports)). An airport has taxi times,
a queue for its runway, a count of each carrier's gates in 2 sizes, a
remote stand with a bus, and a night rule where it publishes one. It has
de-icing by the climate, with a cost. CUPPS, FIDS and stand allocation
are not done. Stand allocation matters for connections,
because a bag makes or misses its connection depending on the stand
distance. CUPPS is how a departure control system (DCS) is driven at a
shared airport.

**Terminals.** An airport of the world has no terminal. The record of an
airport has a code, a name, a city, a country, a place and a clock, and
the data that the compiler reads has no terminal for an airport or for a
carrier. Nothing is built for terminals: a carrier's gates at an airport
are 1 group, and a connection has no walk from one terminal to another.
The plan gives no gate of 1 carrier to another, the autopilot tows no
aircraft off a gate for an arrival, and the world has no de-icing for
frost ([noc.md](noc.md#what-is-not-built-at-the-airports)).

**Ground handling and catering.** Ground handlers receive the load
messages the DCS already sends. A turnaround is built from its tasks,
and takes the time of its slowest task
([business.md](business.md#the-turnaround)). The scorecard charges each
flight for ground handling. The handlers themselves and the catering
that follows the passenger counts are not modelled.

**Cargo.** A passenger aircraft's belly earns cargo revenue. Air waybills,
Cargo-IMP and Cargo-XML messages, ULD control and the customs manifest
form a second messaging network the size of the passenger network. jetway
would parse Cargo-IMP as it parses Type B. Nothing has been started.

## Other distribution channels

**NDC and ONE Order.** A slice of demand arrives as NDC orders today.
Distribution is moving to a full NDC seller with offers and orders. It is
also moving to an order management system that replaces the passenger
name record (PNR) and the ticket. The 2 models must be reconciled during
the long transition.

**Branded fares.** Done (jetway `pkg/fare`, `pkg/pnr`, `pkg/gateway`,
`pkg/ndc`, wholesky `internal/brand`). A network carrier and a low-cost
carrier sell the main cabin as 3 brands. A traveller chooses 1, the
record and the NDC order carry it, and the airport sells extras by it.
The `brand` lever sets a step of the ladder. ATPCO's record layouts for
branded fares were not read and are not built. A teletype sell carries
no brand.

**Cabins.** Partly done (jetway `pkg/cabin`, `pkg/dcs`,
`pkg/inventory`, wholesky `internal/cabins`). An aircraft has up to 4
cabins, with premium economy as a cabin. A traveller chooses a cabin by
the room of its seat, the hours of the flight and the price. Each cabin
has its own classes, record, forecast and limits. A carrier overbooks a
cabin by its own record, sells main cabin seats on the empty seats in
front, sells a seat in the next cabin before the day and at check-in,
and gives seats to its members. A passenger whose cabin has no seat
moves up before down, and a passenger who is moved down is owed a part
of the fare. The levers `strategy`, `upgrades` and `oversold` set each
choice. Each cabin has its own records of whole trips and its own
network programme, in the booking window and on the day. The world is
calibrated with the cabins. A discount class of first, an offer of a
seat in front with a price that falls as the day comes near, an upgrade
by a bid or with miles, a document for an upgrade and a forecaster that
reads 2 cabins together are not built
([business.md](business.md#cabins)).

**Groups.** Done (jetway `pkg/pnr`, `pkg/gateway`, `pkg/pnl`, `pkg/dcs`,
`pkg/padis`, wholesky `internal/groups`). A group of 10 or more asks a
carrier for seats on a flight at a price for each seat. The seat that
holds pricing accepts, makes a counter-offer or refuses. An accepted
group holds its seats, gives its names 30 days before departure, and
gives some seats back. A group on another carrier's flight is not
built: the AIRIMP element for a group's name was not read.

**Loyalty.** Partly done (jetway `pkg/pnr`, `pkg/airimp`, `pkg/pnl`,
`pkg/dcs`, wholesky `internal/loyalty`). A member's number travels in
the record, in a reservation message and on the name list. A member
earns miles by fare, tier and brand, and books an award when the carrier
has an award seat open. The airport upgrades the members with standing
on an aircraft with 2 cabins,
and ranks members first on an oversold flight and after a cancellation.
A member counts the miles of a fare in the choice, the programme brings
members to the carrier, and the carrier's partners buy miles. The
members remember the award seats that they found, and each of the 3
falls when they found fewer. A member has no balance of miles from one
day to the next. The world has no bank and no card: the partners' cash
is 1 rule for each carrier. The tier does not travel on the wire,
because its form was not read.

**Direct channels.** These are the carrier's own website and app, and
the customer identity that ties bookings across records.

**Payments and fraud.** Nothing is paid for. Card authorisation at
booking, fraud screening, refunds and chargebacks are the systems that
decide whether a booking is genuine.

**Disruption communication.** Partly done (jetway `pkg/notify`, wholesky
`internal/host`). Each booking of the day's fill has a contact for
operations, as the special service requests CTCE, CTCM and CTCR. A carrier
tells the passengers of a cancelled flight, and tells each of the flights
that the passenger is moved to. It also tells them of a flight that is
put back, and of the new times of a delay that it announces. A seat sets
whether and when with the `tell` lever. A passenger with a new flight
accepts it, asks for another, or asks for the money back. A passenger who
was told answers at once, and one who was not told answers at the
airport. A passenger who was told before leaving home waits there. A
passenger of a long delay answers too: the length is that of Regulation
(EC) 261/2004 or of 14 CFR 260 by the flight.
[run-a-carrier.md](run-a-carrier.md#the-passengers-are-told-and-they-answer)
describes it. The world sends no e-mail and no text message. jetway hands
each notice to a sink, and the world's sink counts it. These parts are not
done: vouchers, and a refund of more than the leg. A booking that an
agency makes on the day is the distribution system's to hold. The system
marks the segment, puts the booking on the agency's queue, and the agency
tells its customer and accepts or asks for another flight (jetway
`Gateway.AcceptSchedule`). The compensation of Regulation (EC) 261/2004
on the scorecard follows the flights that each passenger is offered. A
notice 2 weeks or 7 days before the departure is not built: each
cancellation of the world is of the day itself.

## The network

**Type B over IP in the forms the carriers receive.** SITA and ARINC
deliver Type B over MQ, over IBM MQ queues, and as email gateways. Over
HTTPS they deliver it as Type B over IP with acknowledgements. They also
deliver it over MATIP, which the world already speaks. A production
jetway needs the MQ and HTTPS deliveries.

**2 switches.** The second switch is done (jetway v0.1.69, wholesky
`-switches 2`). jetway's node gained the `link_dial` egress, which is a
dialled, bidirectional link that 1 switch holds open to another. `via`
routing sends the other switch's subscribers down that link. The world
runs 2 switches joined by that trunk. Every carrier is homed on 1 switch
by hash. The distribution systems, networks and border agencies are on
the first switch. A booking on a carrier across the trunk sells and
settles. A message for 1 local and 1 remote subscriber reaches each once,
and the trunk never carries it back to its origin. This is still a single
provider's view. Carriers hold a circuit to 1 switch and not to both. The
provider routing tables are configuration and not messages.

## The game and joined worlds

Running a carrier (docs/run-a-carrier.md) still lacks these items, in the
order they should be done:

1. ~~Persistence.~~ Done. Seats, claims, nodes and joined worlds survive a
   restart. The core keeps a state file, and the regions keep their state
   at the core. A machine with a state file also keeps the day that it is
   flying, in 2 files beside it (docs/noc.md, "A world that stops and
   starts again").
2. ~~Consequences that cascade.~~ Done. A seat's cancellation, retime or
   reserve callout recomputes the tail's day, including late aircraft and
   crews. Every other change lands on the tape.
3. ~~Joined worlds in operation.~~ Done. In September 2026 a mirror
   world was trunked to the hosted demo. The hosted demo is not running
   at present. The gate joins a mirror to the small world.
4. **More decisions.** Partly done. Every carrier has a pricing desk
   that answers the other carriers' fare changes 4 times a day. A seat
   that prices by hand receives the desk's move as a decision. The tape
   carries fare moves, weather, slots, crew timeouts and aircraft going
   technical. The operations centre decides how to meet forecast
   weather, with the projected cost of each choice. Labour relations
   answer the unions. Events that anyone adds to the day compound with
   the plan's own. A carrier can order a new service, and a carrier
   answers a weak entrant with more flights. A world on one machine
   takes the change overnight: it stops when the day closes and
   starts again with the new flights. A world on several machines takes
   it at its next start. A flight has its days of the week, and the
   travellers of a day follow its day of the week and its month
   ([business.md](business.md#the-calendar)). `skyd -calendar=false`
   sets that off. The schedule is the same in each month.
5. **Identity.** Anyone can take any free carrier. The token is the only
   protection. There are no accounts and no season. Each carrier has a
   book that keeps its cash and its days, and the book belongs to the
   carrier and not to the person in the seat. A seat's holder can give
   departments to another holder as a role, and the audit keeps who
   changed what ([run-a-carrier.md](run-a-carrier.md#the-audit)). The
   world does not check who a holder is.
6. **The scorecard's shape.** Fuel, aircraft, maintenance, airports,
   navigation, handling and selling now come from public data. See
   [business.md](business.md). Crew cost without a roster and the delay
   cost for each minute are chosen constants. The composite score is
   arbitrary. An external carrier's board lacks its own bags and denied
   boardings.
7. **The external node's autopilot** accepts every passenger with 1 bag
   and closes the flight. It has no connections, no no-shows, no ADL and
   no IROPS on the player's side. The ops page does not show the weather
   that affects your carrier. The MCP server has no event push.
8. **Federation as a single protocol.** Register, token, world, revenue
   and distribution are separate ad hoc endpoints without a version. They
   are now behind a single secret (docs/security.md).
9. ~~Recording and replay.~~ Done. Every seat's run is recorded from take
   to release, with the simulated clock on every line. The recording plays
   back at `/replay/<id>`. An agent narrates its own run with the `note`
   tool. The first recorded day is on the site.
10. ~~A security pass.~~ Done for everything that needed no decision. The
    pass left 7 decisions, which are in docs/security.md. The decisions
    are TLS on the trunks, invite-only joins, a public console that can
    book, and anonymous weather. They also include signed Type B origin,
    a relay hop count, and where seats live. The audit of December 2026
    added an eighth, the size of the audit's file, so 8 are open.
11. **A world that stays up.** `deploy/k8s` is the demo's shape on
    Kubernetes, with an Envoy edge that gives the switch ports raw TCP. It
    has not yet run on a cluster. Fly's shared IPv4 carried HTTP only, and
    for that reason the mirror world's trunk to the hosted demo did not
    stay up there.

The recorded run found these bugs, which are not yet fixed:

- The fill writes about 11 flights a second. A 5,364-flight world takes
  8 minutes, and the clock must be held for that time.
- The lobby ranks a carrier's score against the world, and the ops centre
  shows the raw score. The same carrier therefore reads 139.6 in the lobby
  and 89.6 in the ops centre.
- A world booted mid-day shows the flights that have already departed with
  the demand's bookings alone. Their load factor therefore reads near zero
  until the filled flights fly.

## The fleet of a carrier

Found on 31 December 2026, with the layouts by carrier
([business.md](business.md#the-layouts)).

- **A carrier cannot change a layout.** A layout is a decision of a
  carrier. It has no lever, no tool of `skyagent` and no page: the table
  of `internal/cabins` gives it. The lever needs the cost and the days
  of a refit, and the seats of the flights that are sold already. The
  divider of a short-haul cabin of Europe moves for 1 flight, with the
  lever `divider`.
- **An aircraft flies the same line each day.** A planner gives an
  aircraft another line each day, and the schedule by the local clock
  then needs 216 aircraft fewer than its 28,353 lines. A line of the
  manifest needs the line that its aircraft flies on the next day, and
  the plan of a day needs to read it.
- **The flights of a carrier outside the United States are from a file
  of 2014.** The record of the United States gives each pair its flights
  a day and its types. No free record of that kind was found for the
  other countries.

## Order of work

Fares, revenue management, IATCI and APIS are done. So are the
travellers who shop, the pricing desks, the cost of a sale, and the
carrier's book across days. [business.md](business.md) lists what the
business model still lacks. The next items, in order, are:

1. Weather systems that close regions outside the United States, with
   the Network Manager's regulations that follow.
2. A schedule with seasons. The travellers of a day in August differ
   from those of a day in February, and the flights do not.
3. Filling a recorded day to its measured passenger load, which needs the
   books on a database (`-tenant-dsn`) and a faster fill.
4. Crew regimes other than 14 CFR Parts 117 and 121, starting with EASA
   ORO.FTL.
5. Identity for seats: accounts, history across days, a season.

Cargo is a second project with the same shape as the first.
