# Run a carrier

wholesky runs 518 carriers on autopilot. This page describes how a person or
an agent takes a carrier. It also describes where that leads: many people
running many carriers, players running their own jetway nodes, and worlds
joined to other worlds.

The hosted demo is not running at present. Start a world of your own, as
[a local world](#a-local-world) shows. Its lobby is at `/ops/`, and the
operations centre of a carrier is at `/ops/<code>`. The same functions
are available as Model Context Protocol (MCP) tools:
`go run ./cmd/skyagent -world http://localhost:8080`.

## The idea

Every carrier in the world has the systems of an airline:

- a reservations host that answers the distribution systems over Type B and
  EDIFACT
- a seat inventory under revenue management
- a departure control system (DCS) at every airport that the carrier serves
- an operations desk that files flight plans and reads the messages from the
  towers
- a bag office
- a settlement position when the sim day ends

The autopilot runs those systems. The autopilot is a set of rules in
`internal/host` and `internal/sim`. At every point where an airline has a
person deciding, the rules decide what the carrier does.

A **seat** is a person or an agent who takes those decisions instead of the
autopilot. Taking a seat changes nothing by itself. Every **department** stays
on autopilot until the seat sets it to manual. When a department is manual,
the simulator stops deciding and sends a **decision** to the seat. The
decision appears in the inbox of the seat with the situation, the options,
the cost of each option, a default and a deadline. The simulator applies the
answer and sends the resulting messages to the other systems.

If the seat does not answer before the deadline, the simulator applies the
default. A slow player therefore gets the results of the autopilot. **Levers**
are actions that a seat can take at any moment, without a decision from the
simulator. The **scorecard** uses the same formula for every carrier, with or
without a seat. A seat competes against the autopilot, which runs every other
carrier.

That is the whole design. The world does not stop for a seat. The autopilot
is competent. Every choice that a seat makes becomes a message that another
system must handle.

## Departments and decisions

| Department | Autopilot rule | Decision sent to the seat |
| --- | --- | --- |
| **ops** (operations control) | When a flight runs 46 minutes late or more, the autopilot announces the delay 2 hours before departure. The announcement is an ad hoc schedule message (ASM) of type TIM. When an aircraft goes technical after check-in, the autopilot gives the flight a spare of its type that stands at the airport, and substitutes a smaller type when no spare stands there. 75 minutes before a departure, the autopilot makes it wait up to 20 minutes for passengers off a late inbound flight, when the wait costs no more than their missed connections. When the day pushes a flight into the hours of an airport's night rule, the autopilot holds it until the airport opens, if that is no more than 3 hours away, and cancels it if it is more ([noc.md](noc.md), "Night rules"). | *Announce the delay, or hold it.* An announced delay moves the sold segments to TK. With a held delay, the passengers learn of it at the airport. *Take the spare, substitute a smaller aircraft, or cancel.* The spare is a choice when one of the flight's type stands at the airport, and the flight then keeps its cabin ([noc.md](noc.md#the-aircraft-out-of-the-lines)). *These legs have no aircraft: let the desk recover the line, cancel them, ferry the aircraft, or swap it.* A cancelled flight leaves its aircraft where it is. The autopilot takes the desk's recovery: the way that leaves the fewest passengers on cancelled flights, of a ferry, a swap, and a swap with a ferry, each with reserve crews positioned where a leg has none. *This aircraft ends the day where its line does not begin: ferry it there, or leave it.* The aircraft begins the next day where this day leaves it. The autopilot ferries it. *A night rule closes an airport to this flight: hold it until the airport opens, cancel it, or fly it to the nearest airport that is open.* The third choice is there when it is the landing that the rule stops. The passengers then go on to their own airport by road or on a flight, and the scorecard has the cost ([noc.md](noc.md), "The passengers of a flight that lands at another airport"). The default is what the autopilot does, and the question closes when the flight would be ready to leave. *This arrival would wait more than 15 minutes for a gate: wait, go to a remote stand at once, or have a tug take an aircraft off a gate.* The autopilot has the arrival wait, and sends it to a remote stand when it has waited 60 minutes. A bus from a remote stand takes 15 minutes to the terminal. The tug frees a gate for the arrival, and the next leg of the aircraft that it takes leaves from a remote stand 15 minutes later. The seat is asked 60 minutes or less before the arrival asks for a gate, and the question closes at that minute ([noc.md](noc.md#the-gates)). *Passengers off a late inbound flight miss this departure: leave at its time, or wait for them.* Each choice has its cost. The size of this question is the flight's delay and the longest wait on offer: 20 minutes at the most for a flight on time, and often less. Set `ask_from` to 1 to get each one. The seat is then also asked about each delay of 46 minutes or more. The question closes 48 minutes before the departure, and its `deadline` is that time. See [the wait for connecting passengers](#the-wait-for-connecting-passengers). |
| **crew** | The roster staffs every duty by name (see [noc.md](noc.md)). A crew that times out under 14 CFR 117, a pilot pushed over a cumulative limit, or a pilot who calls in sick at report needs a reserve on call at a crew base. Without one, the flight is cancelled (code A). A crew can change aircraft 1 time in its duty, at a station where 2 aircraft of 1 type are on the ground together. The flight that the crew goes to waits for it when its flight in is late. When that crew is more than 90 minutes late, or its flight in is cancelled, the autopilot first has each of the 2 crews keep the aircraft that it came in on, where the crew at the station can fly the flight within its limits. Where it cannot, the autopilot takes a reserve where one answers, it cancels a flight whose crew is more than 180 minutes late, and a flight whose crew does not come has no crew ([noc.md](noc.md), "Crews that change aircraft"). | *Cancel, or bring in a standby crew.* A standby crew adds 90 minutes and is paid half again. The simulator sends this decision at T-150, before the cancellation would be announced. Away from a crew base, the choice is to cancel, or to position a reserve crew on a flight from a crew base when one gets there in time. The autopilot positions the reserve when the flight then leaves no more than 3 hours late. |
| **slots** (flow management) | The autopilot accepts the slot allocation message (SAM) from the Network Manager. A flight to the United States is in the programs of a command centre: see [noc.md](noc.md#flow-management-in-the-united-states). There the autopilot takes the time of each flight and makes no exchange. It routes a flight out of an airspace flow program when the route lands the flight sooner than the wait. It flies a required reroute unless the wait on the ground is shorter. | *Take the slot, or send a ready message (REA)* to take an earlier one at short notice. The Network Manager answers with a slot revision message (SRM) only when a flight ahead in the regulation has been cancelled and its slot is free. *This flight has an expect departure clearance time (EDCT) in a program: take it, exchange slots with another of your flights, or route the flight out.* *A required reroute takes this flight: fly the route, or wait on the ground.* |
| **pricing** | Each carrier has a pricing desk. Fares are filed 4 times a day, at 10:00, 13:00, 16:00 and 20:00. At each filing the desk answers the fare changes that other carriers made. It matches a cut by a carrier of its own kind, follows or refuses an increase, and restores its fares when a cut is withdrawn. [business.md](business.md) gives the rules. | When another carrier moves a fare in one of your markets: *do what the desk would do, or hold your fares.* The decision names the carrier, its share of the seats, and the desk's move. The default is the desk's move. Travellers compare every carrier in a market. When a group of 10 or more asks for seats on a flight of tomorrow: *accept* its quote, make a *counter*-offer, or *refuse*. The decision has the group's size and quote, and what the seats earn without the group. The default accepts a quote that earns that much. `GET /carrier/{XX}/rm` lists the requests under `groups`, and the scorecard has the day's groups under `sales.groups`. The world asks when it is started with `-groups`, which is the default of `skyd`. |
| **ground** (baggage) | The autopilot rushes short-shipped bags on the next flight over the sector. | *Rush the bags, or hold them for tomorrow.* If the bags are held, the carrier pays the claims. |
| **noc** (network operations centre) | The autopilot flies the schedule into forecast weather. With `skyd -noc-autopilot`, it projects the weather and takes the cheapest policy. | Three hours before a weather system reaches the carrier's stations: *absorb, thin 15%, thin 30%, or bring in standby crews*, each with its projected expected cost and 95th percentile. The default is the cheapest. |
| **labour** (labour relations) | At 06:00 the autopilot counters a union's open proposal at half the ask. | *Accept, counter or refuse.* Accepting raises the scale. Refusing breaks off the talks, stops day-off assignments and more than doubles sick calls. |
| **maintenance** (maintenance control) | An aircraft flies 4 days between 2 routine checks, and has its check when it stands 6 hours at a maintenance station of the carrier. The autopilot swaps an aircraft that is due with an aircraft of its type whose day ends at a station. It ferries an aircraft that is over its limit, which does not fly, to the nearest station. | *This aircraft must have its check: swap it with another, or leave it.* The question names the swap that takes it to a station for the night. *This aircraft is over its limit: ferry it to a station, or leave it.* The seat is asked once for each aircraft that is due, which is 16 to 24 questions a day for a carrier with 48 lines that need a swap. A seat that takes operations control and not this department is not asked: the autopilot plans the swaps. See [the checks](noc.md#the-checks). An aircraft also finds defects in service. The autopilot defers a defect under the equipment list, and fixes it at the gate when its limit stops a later leg of the aircraft on the day. For a leg that a limit stops, it swaps the aircraft, holds the flight for the weather, or has the defect fixed at the gate. When none of these helps, the flight is cancelled, and an aircraft that then has no leg to fly on the day goes empty to the nearest station that has the part. It does not leave that station before the work is done. *A defect was found at a station that can fix it: fix it at the gate, or defer it.* *A limit of a defect stops this leg: the desk's rule, hold the flight, fix the defect, or cancel.* See [defects and the minimum equipment list](noc.md#defects-and-the-minimum-equipment-list). |
| **network** (network planning) | When a weak rival begins a service on a route from the hub, the autopilot orders half as many flights again on that route. It does this only when the flights earn their cost without the aircraft rent. | *A rival entered a route from your hub: order flights in answer, or do nothing.* The world asks once for each of a rival's services, at the end of the day on which it began. The question gives the number of flights that the autopilot would order. The default is to do nothing. The `grow` lever orders a service at any time. The autopilot no longer answers entrants for this carrier. |

## Levers

| Lever | Effect |
| --- | --- |
| `cancel` a departure | The carrier sends ASM CNL to every distribution system, and to the marketing carrier for a codeshare. It tells the DCS at the airport and withdraws the flight plan with CNL to the towers. Irregular operations (IROPS) reprotects the bookings. The flight plan holds the flight cancelled, and the flight never departs. The aircraft stays where it is, and the answer names the later legs that have no aircraft. |
| `reinstate` (`flight`, `board`; `minutes`) | The carrier puts back a flight that the day cancelled. With `minutes` the flight leaves that much later than its schedule. The flight must leave 45 minutes from now or later. The plan works the leg again, and the flight flies only when its aircraft and a crew are there. The carrier sends ASM RIN to every distribution system, and the airport opens the flight again. The passengers who were moved stay on their new flights. See [a cancelled flight that is put back](#a-cancelled-flight-that-is-put-back). |
| `swap` (`flight` and `board`, or `tail`; `with`; `with_board`) | 2 aircraft of 1 type take each other's legs that have not left. The crews stay with their legs. A leg whose crew comes off the other aircraft waits for that crew and 40 minutes more, and a leg that has not left does not leave before the minute of the swap ([laws.md](laws.md)). The lever makes no swap that leaves a leg with no aircraft that had one: it answers with those legs. A swap is also how an aircraft that is due its check gets to a maintenance station for the night: swap it when the 2 aircraft are at 1 airport. [noc.md](noc.md) describes this lever and the 2 below. |
| `ferry` (`flight` and `board`, or `tail` and `to`; `minutes`) | An aircraft flies empty to where a leg needs it, with the crew that is with it, or with reserve pilots when no crew is with it or its crew cannot fly. The reserve pilots are on call at the crew base where the aircraft is, or they ride a flight of the carrier from a crew base to it: with no such flight the ferry does not fly. The leg waits for it. With `tail` and `to` it is how an aircraft gets to where its line begins the next day, and how an aircraft that is over its limit gets to a maintenance station. A ferry with a tail and `to` is for the first leg of that aircraft that has no aircraft at `to`, and that leg waits for it. A ferry ends at an airport of the world, and a ferry for a flight that has left is refused. A ferry is held to the rule of a swap: it is not made when a leg that had an aircraft would have none, and the answer is then the refusal of the aircraft with those legs. |
| `position` (`flight`, `board`, `from`) | A reserve crew from a crew base rides a flight to the station of a flight that is cancelled for crew. When the base of a duty has no legal member for a position, the reserve of the base that you name takes that position, and members of the duty's own base who are free take the others. When the crew does not come, the reason of the flight says so. |
| `retime` to N minutes after the schedule | The flight has that time, later or sooner than it had, and 0 is its schedule. A time that the flight cannot fly is refused with what holds it and the soonest time: the present, its aircraft, its crew or its slot. Each party hears the time, each time that it moves: the carrier sends ASM TIM, the systems that sold the flight move their segments to the new times at TK, the airport has it, and the passengers of the carrier's own book are told. A passenger of a delay that is then long enough for the money back answers again (docs/laws.md). |
| `substitute` the aircraft | The carrier rebuilds the cabin to a smaller type and re-seats or denies passengers. It sends ASM EQT to the distribution systems. The lever is refused when departure control does not have the flight yet, and when the carrier has no smaller type. |
| `class` closed or reopened on a flight | The carrier overrides the inventory. It sends availability status (AVS) messages as the availability changes. |
| `authorize`, `capacity`, `lift` | The carrier holds a class's limit or a cabin's limit on a departure, over what its revenue management sets, or takes the holds off. [revenue-management.md](revenue-management.md) describes these and the 2 below. |
| `divider` (`flight`, `board`, `row`) | The carrier puts the movable divider of a short-haul aircraft behind another row, for the day of the flight. The rows in front are business, with 4 seats sold of a row of 6, and the rows behind are the main cabin. The 2 cabins change their seats in 1 step, and the bookings stay. The tool `rm_flight` and the page of revenue management have the row of now and the most that the layout allows. The answer is done with 2 moves, 1 of each cabin, or the refusal of the cabin's machine: an aircraft with no divider, a row outside the layout, or a cabin with more seats sold than it would have. [laws-cabin.md](laws-cabin.md#the-divider) has the rule. |
| `strategy` (`protect`, `overbook`, `floor`, `overflow`, for a flight, a market or every flight, and `class` for 1 cabin) | The carrier leans on its revenue management until the strategy is changed: the seats held back for higher fares, the bookings taken over the seats, and the lowest class sold. |
| `plan` (`plan`, or `status` `clear`) | The carrier puts a whole revenue management plan of its own in force, in place of the plan before it. A plan is a JSON object with a name and a list of rules. Each rule has a scope (a flight, a market, or every flight), a part of the booking window, and what it sets: a floor, limits by class, a demand multiplier, or a bid price. `clear` goes back to the plan that the strategies make. Try a plan with `rm/whatif` first. [revenue-management.md](revenue-management.md) describes the rules. |
| `forecaster` (`policy`) | The carrier chooses how it reads its flights' booking records. |
| `awards` (`count`, or `status` `closed`, or `status` `clear`) | The carrier sets the share of the main cabin of each flight that a member of its frequent flyer programme can book with miles. Each booking window follows it from the next midnight. The members remember the award seats that they find. With fewer, the programme brings fewer members and the partners buy fewer miles on the days after. The world has programmes when it is started with `-loyalty`, which is the default of `skyd`. [business.md](business.md) describes the programme. |
| `upgrades` (`price`, `before`, `check_in`, `keep`, `first`, or `status` `clear`) | The carrier sets its offer of a seat in the next cabin in front to a passenger of the cabin behind: the price before the day and the price at check-in, each as a share of the difference between the lowest fares of the 2 cabins, the days before departure of the offer, the seats of each cabin that it keeps, and who has a free seat first at the airport. The money is revenue of the extras, under `UPG`. See [business.md](business.md#upgrades). |
| `oversold` (`status`) | The carrier says what its airports do with a passenger whose cabin has no seat: `up then down`, `up` or `stay`. A passenger who is moved down is owed a part of the fare, which is the cost line `downgrades`. See [business.md](business.md#an-oversold-cabin). |
| `brand` (`unit`, `step`, `class` for the cabin, or `status` `clear`) | The carrier sets the step of 1 brand of the ladder that it sells a cabin as. The fares of each class in that brand change in the pricing of every distribution system on every machine. [business.md](business.md) describes the brands. |
| `fares` multiplier, optionally a market (`from`, `to`) | From now on, the multiplier scales every fare that the carrier files, in the pricing of every distribution system on every machine. With a market, it scales only the fares of that market, in both directions. The market is one that the carrier flies, and it has its 2 ends: `from` with no `to` is refused. The multiplier is 0, which restores the filing, or from 0.1 to 10. The multiplier of a market stands over the multiplier of the carrier. The other carriers' desks see the change at the next filing. |
| `fuelfares` (`count`, or `status` `off`, or `status` `clear`) | The carrier sets the share of the change in the cost of fuel that its prices carry. The count is the per cent, from 1 to 200, and 100 is the autopilot's rule. `off` carries none of it, and `clear` goes back to the rule. The world compares what the carrier pays for a gallon over 60 days, with its hedges, with the $2.12 of the months that the fares are of, in whole steps of 15 cents. Each fare of a flight has the amount, the same for each class. A ticket that is sold keeps its price. The answer says the policy as it is now. [business.md](business.md#the-fuel-part-of-a-fare) has the rule and its sources. |
| `hedge` (`policy`, `count`, `minutes`) | The carrier fixes the price of a share of its fuel. The policy is `swap`, `cap` or `collar`. The count is the per cent of the fuel, and the minutes are the days that the hedge runs. |
| `channel` (`choice`, `unit`, `count`) | The carrier changes how it sells. The choice is the lever: `leave` or `join` a channel, `surcharge` it by `count` cents, pay it an `override` of `count` hundredths of a percent, `webonly`, `directfirst`, `fullcontent` or `connect` with `count` 1 or 0. The unit is the channel: `ota`, `tmc` or `agency`. [business.md](business.md) describes each lever. |
| `grow` (`from`, `to`, `policy`, `count`; `days`) | The carrier orders a new service: `count` daily round trips on the aircraft type that `policy` names. With `days` the service flies on those days of the week only, as the digits 1 for Monday to 7 for Sunday: `13457` is each day but Tuesday and Saturday. No flight of the service is planned in the hours of an airport's night rule, and an order that the rules leave no room for is refused with the count of round trips that fit. `GET /carrier/<code>/schedule` has the carrier's flights by the day of the week. The lessors' deposits and the price of any slots leave the carrier's cash at once. A world on one machine starts again at the end of the day on which the service comes due, and flies it from then. A world on several machines flies it from its next start. |
| `ready` | The carrier sends REA to the Network Manager. When a slot ahead of the flight is free, the Network Manager answers with an SRM that has an earlier calculated take-off time (CTOT), or with an SLC when no wait is left. |
| `subs` (`flight`, `board`, `with`, `with_board`) | 2 of the carrier's flights exchange their slots in 1 ground delay program or airspace flow program of the command centre of the United States. `GET /carrier/<code>/flow` has the flights and their times. |
| `moveup` (`flight`, `board`, `with`, `with_board`) | The carrier cancels a flight that is in a program, and the flight that `with` names takes its slot. |
| `reroute` (`flight`, `board`, `choice`) | The carrier answers a route around an airspace: `around` flies it, and `ground` waits at the gate. |
| `reserves` | If the cancellation has not been announced and the flight leaves a crew base, a standby crew comes in. The cancellation for crew becomes a 90-minute delay. |
| `standby` at a base (`board`, `count`) | Standby crews come in at a crew base for the rest of the day. The roster staffs every pending crew cancellation again. A standby crew is 1 captain, 1 first officer and 2 flight attendants on a day off: the base brings in the crews that its members on a day off make, the answer says how many came, and a call when none is left is refused ([laws.md](laws.md)). |
| `noc` (`policy`) | The operations centre acts on its forecast now: thins the schedule ahead of the weather, or brings in standby crews. |
| `recovery` (`policy`) | The carrier says what it wants of a recovery plan, as name=value parts. `passengers=`, `cost=` and `morning=` are the weights, from 0 to 10, of what the passengers have, of what the day's flying costs and of what the day leaves for the next one. `cancels=` is the most flights that a plan may cancel over those that the day has cancelled with no question to the seat. `auto=on` has the desk solve the day by itself from 3 lines in trouble. A carrier that sets nothing has `auto=off`. [noc.md](noc.md#a-desk-that-solves-the-day) has the desk. |
| `solve` | The desk gives the rest of the carrier's day to the solver now and carries the plan out: the aircraft of each leg, the flights that are cancelled, the flights that wait and the ferries. A plan that cancels more flights than the policy takes comes to the operations seat as a decision: take the plan, mend line by line, or leave the day. The tool `recovery` shows a plan and carries nothing out. The desk carries out no plan that was made from a part of the carrier's book: the plan's `book` says how much it had, and the desk mends line by line. |
| `respond` (`unit`, `choice`) | The carrier answers a union's open proposal: accept, counter or refuse. |
| `reaccommodate` (`policy`, optionally `flight` and `board`) | The carrier says how far it goes to carry the passengers of a cancelled flight: `own`, `partners` or `any`. With a flight, the passengers still on that cancelled flight are tried again under the policy. With no flight, the policy stands for the cancellations to come. See the section below. |
| `extrafuel` (`minutes`) | The carrier sets the minutes of holding fuel that each of its flights carries over what its rules require, from 0 to 120. A flight with more fuel holds longer at a destination that takes no landing before it goes to its alternate, and burns more fuel to carry it. `GET /carrier/<code>/dispatch?extra=20` gives the fuel cost of the day under a value before the seat sets it. See [dispatch](noc.md#dispatch). |
| `tanker` (`policy`) | The carrier says whether a flight carries the fuel of its aircraft's next leg from an airport where fuel is cheaper: `on`, which is the default, or `off`. `GET /carrier/<code>/dispatch?tanker=off` gives the fuel cost of the day under each. |
| `deice` (`policy`) | The carrier sets its policy for a departure that would take off more than 45 minutes after its de-icing. `again` is the tower's rule: the departure is de-iced when it is ready, and again when its holdover time passes in the queue for the runway. `hold` keeps the departure at its gate until its de-icing can end 45 minutes before the take-off time that the tower plans for it. Each de-icing costs $2,500, $5,000 or $10,000 by the seats of the aircraft. The policy stands for each day until it is set again. See [noc.md](noc.md#de-icing). |
| `defects` (`policy`, `choice`) | The carrier says what it does with a defect that an aircraft finds in service. `policy` is for a defect that is found at a maintenance station which has the part: `limits` fixes it at the gate when its limit stops a later leg of the aircraft on the day, `fix` fixes each, and `defer` defers each. `choice` is the order in which a station closes the open defects: `due`, `limits` or `short`. The policy stands from now, and for the days to come. [noc.md](noc.md#defects-and-the-minimum-equipment-list) describes the defects. |
| `fix` (`tail`, `unit`; `choice`) | The carrier chooses for 1 open defect of an aircraft. `unit` is the id of the defect or the number of its item. With `fix` the aircraft does not leave its next stand at a station that has the part before the work is done, and with `defer` the defect is closed in a stand that has the hours. |
| `tell` (`policy`) | The carrier says whether and when it tells its passengers of a cancellation: `at once`, `with the flight` or `nobody`. The policy stands for the cancellations to come. Under `nobody` no notice goes out for a delay. See [the passengers are told, and they answer](#the-passengers-are-told-and-they-answer). |
| `noshow` (`policy`) | The carrier says what it does with the later flights of a booking whose passengers do not come for a flight: `cancel the rest` or `keep the rest`. The answer says what the policy is now. The policy stands for the flights that are still to leave. See [a passenger who does not come](#a-passenger-who-does-not-come). |

## The answer of a command

A seat gives the world 2 kinds of command: a lever (`act`) and the answer
to a decision (`decide`). The world changes a thing as a move of the
machine of its class: a flight, an aircraft, a crew member, a coupon, a
cabin, a slot or a share. Each answer has 1 form on the world's routes
and in the tools.

A lever that the world carried out answers with the status 200:

```
{"ok": "done", "result": "flight UA0117 from ORD: cancel, from scheduled to cancelled: no crew",
 "moves": [{"class": "flight", "subject": "UA0117 from ORD", "was": "scheduled",
            "on": "cancel", "is": "cancelled", "what": "no crew"}],
 "was": "UA117 scheduled, leaves 0700", "is": "UA117 cancelled"}
```

- `result` is what the world did, in words.
- `moves` has each move that a thing made for the lever: the thing
  (`class`, `subject`), its state before (`was`), the event (`on`), its
  state after (`is`) and the facts of the move (`what`). A lever that
  sets a value and moves no thing of a class, such as a fare or a policy,
  has no `moves`. A lever that its code has not moved to a machine has
  none yet.
- `was` and `is` beside `result` are the value that the lever sets,
  before and after it, where the world says that value and the lever
  changed it. The audit has the same 2 values.

A lever that a machine refuses answers with the status 409:

```
{"error": "flight UA0117 from ORD is cancelled and cannot cancel. It can: reinstate.",
 "refusal": {"class": "flight", "subject": "UA0117 from ORD", "is": "cancelled",
             "asked": "cancel", "why": "", "can": ["reinstate"]}}
```

- `error` is the sentence of the refusal. Each refusal of the world has
  it, and the pages show it.
- `refusal` is there only when a machine refused the move. `is` is the
  state of the thing and `asked` the event that was asked. `why` is the
  condition that did not hold, with its figures. It is left out when a
  thing in that state has no such move. `can` is the events that can be
  asked of the thing in its state, and an empty list says that nothing
  more can be asked.
- A machine that refuses a move changes nothing.

| Status | Meaning |
| --- | --- |
| 200 | The world carried the command out. |
| 400 | The arguments of the call are wrong. `error` says what was wrong and what is allowed. |
| 403 | The token does not hold the seat, or another holder has the department. |
| 409 | The thing cannot make the move in its state. `refusal` has the fields. |

An answer that has `error` and `moves` is of a command that made those
moves and then stopped.

The answer to a decision is `{"ok": "decided", "id", "option"}`. A
decision takes 1 answer. The same option a second time changes nothing
and is no error. Another option for a decision that has its answer is
refused with the status 400. The world carries the choice out after it
took the answer, and for a choice that is a move of a machine the answer
waits 10 s for the outcome:

- The world carried the choice out: the answer has `result` and `moves`.
- The world could not carry it out: the status is 409, and the answer has
  `error`, `refusal` when a machine refused, and `decided` with the id
  and the option. The decision is closed.
- The outcome is not known after 10 s, or the decision is one whose code
  does not say its outcome: the answer has a `note`, and the tape has
  the outcome.

The tape has each such outcome. A line of the kind `refused` has the
answer of the refusal as its data, and a line of the kind `action` has
the moves. The `wait` tool gives the 2 with `refusal`, `decided` and
`moves`.

A lever that names the class of thing that it moves answers "done" with
1 move or more. When its code told no move, the answer has `"ok": "no
move"` in place of "done" and a `note`: the world did not say what it
changed. On 31 December 2026 the levers `cancel`, `retime` and
`substitute` name the class flight.

The pages show the same answer. The airline's page shows it under each
lever and over the decisions, and the page of revenue management beside
each control: the result, 1 line for each move (the thing, the event,
the state before and the state after), the value before and after, and
for a refusal the sentence, the state of the thing and what can be
asked of it. The part of the page for the passengers shows a refusal, and
a lever that was done when a thing made a move for it.

In the tools of `skyagent` a refused call is an error result with 1
object: `error`, and `refusal`, `decided` and `moves` as above. The tools
over HTTP (`skyagent -http`) give that object with the status 409 when it
has `refusal` or `decided`, and 400 for each other refusal.

## A call that is wrong

A lever names what it acts on with its fields. The world checks each
lever against the table of the levers before it acts, and refuses with
the status 400 and 1 sentence that says what was wrong and what the
lever takes:

- The kind is a lever of the table. A kind that is none is refused with
  the list of the levers.
- Each field that the call has is a field of that lever. `fares` with a
  `flight` is refused: it does not move the fares of each market.
- Each number that the lever needs is there. A number that is 0 is
  there. `authorize` with no `count` is refused: it does not hold the
  class at 0 bookings. A text that a lever needs and that is not there is
  refused by the world, which for a policy says what the policy is now.
- The 2 fields that name 1 thing come together: `flight` with `board`,
  `from` with `to`, and for a ferry `tail` with `to`. `fares` with `from`
  and no `to` is refused: half of a market is not each market. `strategy`
  with `board` and no `flight` is refused: it is not each flight.
- A number is in its range. The multiplier of `fares` is 0 or from 0.1
  to 10. `standby` brings in 1 to 10 crews. A hedge runs 1 to 730 days.
- A market of `fares` is one that the carrier flies.

A read of a carrier that the world does not have is refused with the
status 404. The tools refuse a carrier that is no code of 2 or 3 letters
and digits, half of a pair, a count under 0 and a word that is not one of
an argument's words, and they refuse an argument that a tool does not
have. A session of the tools holds 1 seat or 1 role.

A request to set a department is checked whole before a part of it is
done. `ask_from` with `manual` false is refused.

A tool that changes a carrier acts for the carrier of the session's seat
or role. A call that names another carrier is refused with the carrier
that the session holds, and a session that holds nothing is told to take
a seat. The same note of the same holder within 2 minutes is 1 line of
the tape, and the second answer is `noted already`. A surcharge is
100,000 cents at the most, which is the world's own number. `fuelfares`
takes a count or a status, and not the 2. A projection refuses an event
of a kind that is none.

2 tests hold the next tool and the next lever to this. `skyagent`'s
`TestEachArgumentOfEachToolIsRead` reads each tool's schema: a call with
an argument that the schema does not have is refused, and each argument
of the schema changes what the world is asked or what the tool answers.
`TestNoLeverSaysDoneForAnArgumentThatIsNoValue` sends each field of each
lever with a value that is no value to a world that runs, and the world
refuses each one. The test has the list of the fields that the world
still takes: 5 fields of the levers of revenue management on 31 December
2026. The 2 tests do not find a number that is a number and is out of
the range of the thing, such as a delay of 100,000 minutes.

## The wait for connecting passengers

When an inbound flight lands late, the passengers who connect off it miss
their next flight unless that flight waits. Operations control decides
for each departure, 75 minutes before its scheduled time. The carrier
knows the delay of each inbound flight by then. A wait must be in the
day's plan before the counter's last wave, 46 minutes before the
departure. The counter gives the seats of absent passengers away when it
closes.

The carrier reads the parties that miss the departure as the day stands,
and the least wait that brings each. The world's curve has 88 passengers
in 100 make a connection that is as long as the station's minimum
connecting time. 50 in 100 make one that is 10 minutes shorter, and 12 in
100 make one that is 20 minutes shorter. Each party has its own place on
the curve, and the counter and operations control read the same one.

The autopilot takes the choice that costs least, from no wait to a wait
of 20 minutes. It counts in the scorecard's own figures:

- A wait costs $50 for each minute of delay past 15, on the departure and
  on each later leg of its aircraft that the wait reaches. A later leg
  leaves later by the minutes that its time on the ground cannot take up.
  The ground staff's overtime is added where the world keeps rosters, and
  what the law owes the passengers of a flight that lands 2 hours late.
- A passenger who is left costs what the law owes for a missed
  connection, by the wait for the carrier's next flight over the pair. On
  the last flight of the day that wait is a night, and a hotel is owed.

At equal cost the autopilot takes the wait that brings more passengers,
and then the shorter wait. A wait that keeps the departure within 15
minutes costs nothing on the scorecard, so the autopilot makes it for
each passenger that it brings.

In this example 9 passengers miss a departure in the United States. 6 of
them need a wait of 7 minutes, 2 need 19 minutes, and no wait brings the
last. The departure is on time, and its aircraft has 10 minutes more on
the ground than it needs. A passenger who is left is owed a meal of $15
after 3 hours, and a hotel of $150 for a night.

| The carrier's next flight | No wait | 7 minutes | 19 minutes | The autopilot |
| --- | --- | --- | --- | --- |
| 4 hours later | $135 | $45 | $215 | waits 7 minutes |
| tomorrow | $1,485 | $495 | $365 | waits 19 minutes |
| 2 hours later | $0 | $0 | $200 | waits 7 minutes |

A seat that runs operations control gets the decision when the flight's
delay with the longest wait on offer is `ask_from` minutes or more.
Operations control starts at 90 minutes, so a seat that wants these
decisions sets a smaller size. The choices are to leave, the wait that
is first by the autopilot's rule, and the wait that brings the most
passengers. The default is the autopilot's choice. The decision closes 2
minutes before the counter's last wave, and the simulator then applies
the default.

A wait is a delay of the flight's own. The day's plan has the new time,
and it works the aircraft's later legs again. The passengers learn of a
wait at the gate. The carrier sends ASM TIM, as for any delay, when the
flight is then 46 minutes late or more. The ground events of the flight that are still to come move
by the wait: the counter's waves and its close, boarding, the bag report
and the door. The counter's last wave accepts the passengers that the
flight waits for, and the carrier's count of missed connections does not
have them. `GET /carrier/{XX}/noc` counts the day's departures that
waited, the minutes, and the passengers who made their flights.

The numbers of this section are the world's: the decision at 75 minutes,
the longest wait of 20 minutes, and the scorecard's $50 and 15 minutes.

These are not done. The `retime` lever does not move a flight's ground
events. A flight that is late for another reason has its ground events
at their scheduled times, and a wait moves them by the wait alone. A
flight whose delay was announced has a schedule message for the wait:
since 31 December 2026 each party that was told a time hears each time
after it. A
departure in the first 75 minutes of the day does not wait, and neither
does a flight that holds a slot or a flight of a carrier on its own
node. The rule does not count the connections that the departure's own
passengers then miss at its destination.

## The passengers of a cancelled flight

When the airport hears that a flight is cancelled, the carrier's own
reservation system moves the passengers in its own book. Nearly every
passenger of a filled day is in that book, because the day's fill writes
its bookings there. A distribution system moves the bookings that it
holds a copy of, in the same way. The cancelled flight gives up the seat
of each passenger who is moved. The board of `GET /carrier/{XX}/state`
then has the passengers who are still on the cancelled flight, and not
the count that was sold.

The passengers are moved in this order: the first cabin, then business,
then the main cabin, the higher fare first in a cabin, and then the first
booked. A passenger is asked for in the class that they hold, and then in
the highest class of the cabin that they paid for. A party is moved whole
or stays.

A passenger is moved for the rest of the trip. The first way with room
for the party is taken:

1. the carrier's own flight to the destination, today
2. 2 of its own flights that connect, today
3. its own flight tomorrow, and then 2 that connect tomorrow
4. a partner's flight today, and then tomorrow: joint venture, then
   codeshare, then alliance
5. another carrier's flight today, and then tomorrow

A flight that the carrier sells under its own code is its own. A flight
today must leave no earlier than the flight that the passenger held, and
its check-in must be open. A connection is one that the day still makes:
the second flight leaves, with its delay, no sooner than the station's
minimum connecting time after the first lands, with its delay, and no
later than 6 hours after. A passenger who was to connect off the
cancelled flight loses the flight onward when the new way does not use
it, and that seat goes back on sale. A flight tomorrow has the seats that
the same flight had empty at midnight today. The world flies the same
date again, so a passenger who is moved to tomorrow leaves the world's
day.

The policy says how far down the list the carrier goes. `own` stops after
3. `partners` stops after 4 and is the default. `any` uses the whole
list. A seat on another carrier is asked for over the link to that
carrier, and is that carrier's to sell.

`GET /carrier/{XX}/reaccom` is the carrier's policy and its cancelled
flights of the day. Each flight has the bookings and the seats of the
carrier's own book, the seats moved by the kind of way (`own flight`,
`own connection`, `partner`, `other airline`, each also with `tomorrow`),
the seats still on the cancelled flight (`left`), and the seats of the
bookings that a distribution system holds (`elsewhere`). With `flight`
and `board` it is 1 flight with each booking: the flights that the party
now holds, or why it has none, and the other carrier that flies the
party (`carrier`). The airline's page has the same list under
the departures, with a button for each policy. The tools are
`reaccommodation` and `reaccommodate`. Each pass puts a line on the tape.

The scorecard charges the fares of a cancelled flight by this list. The
fares are split by seats. Each seat has the leg's fares divided by the
seats that the flight had: the carrier's own and those held elsewhere.

- A passenger who is left has the fare back in full, on the line
  `refunds`.
- A passenger on the carrier's own flight keeps the ticket, and the
  carrier keeps the fare. That flight is today's, a connection's or
  tomorrow's.
- A passenger on a partner or on another carrier costs the carrier what
  it pays that carrier, on the line `seats on other carriers`. The
  amount is the passenger's share of the cancelled leg's fares, less the
  service charge between the 2 carriers. The charge is 0 in a joint
  venture, 7 % for a codeshare partner, 6 % in an alliance and 9 % for
  any other carrier.
- A quarter of the share of the bookings held elsewhere is refunded
  while their passengers have not answered. A passenger who has the
  money back through the agency, or for whom the distribution system
  found no flight, has the fare back in full. A passenger who keeps a
  flight has none back. See
  [the bookings that a distribution system holds](#the-bookings-that-a-distribution-system-holds).

The amount for a seat on another carrier is the world's simplification.
It is the world's rule for any coupon that another carrier flies.
Airlines settle such a seat by their agreement, and the amount can be
the other carrier's own fare. A carrier that has no list is charged a
quarter of the fares of the whole flight. That is a carrier on its own
node, and a flight whose first pass has not read the book.

What the law owes the passengers of a cancelled flight is counted for
every passenger that the flight had when it was cancelled. A passenger
whom the carrier has moved since is still owed. The compensation of
Regulation 261 follows the flights that each party was offered: see
[the compensation of Regulation 261](#the-compensation-of-regulation-261).

The carrier's own system reissues the tickets of a booking that it
moves, as a distribution system does for the bookings that it moves.
Each open coupon of the old ticket is marked exchanged. Each passenger
has a new ticket in exchange for the old one, with a coupon for each
flight now held. The list marks the booking `reissued`. A seat on
another carrier is then a coupon that the other carrier flies on the
first carrier's ticket, and the interline billing of `/billing.json` has
it.

These are not done. The carrier's own system sends no message to the
agency that sold the booking. It does not divide a party to fit the
seats. The marketing carrier's copy of a codeshare booking is not moved.
The carrier that flies another carrier's passenger has no revenue for
the seat on its own scorecard.

### A flight that a recovery plan cancels

The desk that solves the day cancels a flight with the reason
`cancelled by the recovery plan`
([noc.md](noc.md#a-desk-that-solves-the-day)). It does so when a seat
pulls the lever `solve`, or by itself for a carrier whose policy for
recovery has `auto=on`. The cancellation is
announced at once, and the reservation system moves the passengers as
after any cancellation.

The solver chose the flight with the carrier's own book: each booking
with the flights of its trip today. Its plan counts the passengers of the
cancelled flights that the carrier's other flights of today can carry
(`moved`) and those that they cannot (`no_seat`). The reservation system
does not read the plan. It moves each booking by the carrier's policy, on
the carrier's flights and on the flights of others, so its count can be
other than the plan's. The 2 counts have not been held against each other
on a world with bookings.

## The passengers are told, and they answer

A carrier tells its passengers of a change to their flight, at the
contact that each booking carries. The record has the contact as 3
special service requests: CTCE for an e-mail address, CTCM for a mobile
phone number, and CTCR for a passenger who refused to give one. Agents
pass the contact to an airline in this form under IATA Resolution 830d.
jetway's `pkg/notify` makes 1 notice for each contact of a booking, and
the notice names the passengers whom it is for. A booking of 4 with 1
address has 1 notice. A contact with a number has a text message when
the flight leaves on that day or the next. A contact with an address
alone, or with a later flight, has an e-mail. The world sends nothing.
jetway hands each notice to a sink, and the world's sink counts it.

The carrier tells its passengers of 4 events:

- a cancellation
- the flights that a passenger is moved to
- a cancelled flight that is put back, for a passenger who is still on
  it and was told of the cancellation
- the new times of a delay that the carrier announces with an ASM TIM

The `tell` lever sets the policy for cancellations. The desk of a
carrier on autopilot tells its passengers at once.

| Policy | When a passenger hears of a cancellation |
| --- | --- |
| `at once` | When the airport hears, and again when the reaccommodation has a flight for the passenger. |
| `with the flight` | When the reaccommodation has a flight for the passenger, or has found none. |
| `nobody` | At the airport. No notice goes out for a cancellation, for a delay or for a flight that is put back. |

### The contacts of the bookings

The day's fill gives each booking a contact by the channel that sold
it. The contact names no passenger, so each passenger of the booking is
reached by it. No source was read for these shares. They are the
world's numbers, per 100 bookings.

| Channel | Address and number | Address | Number | Refused | None |
| --- | --- | --- | --- | --- | --- |
| the carrier's own site (`direct`) | 70 | 22 | 5 | 0 | 3 |
| an agency on the carrier's own system (`ndc`) | 40 | 25 | 15 | 5 | 15 |
| an online agency (`ota`) | 35 | 30 | 10 | 5 | 20 |
| a travel management company (`tmc`) | 55 | 25 | 10 | 2 | 8 |
| a travel agent (`agency`) | 25 | 20 | 20 | 10 | 25 |

The addresses are in the domains that RFC 2606 reserves for examples.
The numbers are in the ranges that are reserved for fiction: 555-0100
to 555-0199 in North America, and 07700 900000 to 900999 in the United
Kingdom. A booking that the demand makes during the day has a contact
at the same shares, by the channel that sells it. An order has none.

### What a passenger does

This part is made up. Each number is the world's.

A party with new flights answers. Its own number decides, so a party
answers the same way each time. The shares are the same for a party
that was told and for a party that was not. The right to the money does
not come from the notice.

| Of 100 parties with a new flight | Money back | Another flight | Accept |
| --- | --- | --- | --- |
| today | 8 | 12 | 80 |
| tomorrow | 25 | 12 | 63 |

A party that asks for another flight is tried again. jetway's
reaccommodation takes the next way with room under the carrier's
policy, holds it whole, and gives up the seats that the party declined.
With no other way the party keeps the flight that it was given. A party
that asks for the money back gives up its new seats, and they go back
on sale.

What the notice changes is when a party answers and where it is.

- A party that is told answers when it is told.
- A party that was not reached finds out at the airport, and answers
  there. It has no contact, it refused to give one, or the carrier tells
  nobody. The counter draws when each party is there, from 170 to 46
  minutes before the departure. Until that minute the party holds its
  new seats, and the carrier does not know that 8 in 100 will give them
  up. `to_answer` counts those passengers. A party that is at the
  airport when it has its new flight answers at once.
- A party that is told before it leaves home waits at home. It leaves
  for the airport 45 minutes before the minute of the counter's draw. It
  does not come to the counter of the cancelled flight, and the carrier
  owes it no meal. A party that connects off another flight, or whose
  booking has a flight before the cancelled one, is on its way and
  comes.

The plan announces a cancellation 2 hours before the departure. That
word reaches at home the parties that would be at the counter 75
minutes before the departure or later.

A flight that is put back keeps the parties that were moved on their new
flights. A party that had not answered then is not asked.

### The right to the money

A passenger whose flight is cancelled may have the fare back in place
of another flight.

- In the United States, 14 CFR 260.6(a) owes a refund when the
  passenger declines the rebooking. The text was read at
  law.cornell.edu/cfr/text/14/260.6.
- Under Regulation (EC) 261/2004, Article 5(1)(a) gives the passenger
  of a cancelled flight the choice of Article 8. Article 8(1)(a) is the
  reimbursement of the ticket. The United Kingdom's copy says the same.
  The text was read at legislation.gov.uk/eur/2004/261.
- Where neither rule is in force, the world takes the carrier's own
  conditions to give the same choice. No rule was read for it.

So each party with a new flight may ask, whatever the country of the
flight, and whether the carrier told it or not.

The refund is of the cancelled leg. The carrier refunds the coupons of
the flights that the party was moved to in its place, with jetway's
refund of named segments. The coupon of a leg that the party keeps for
later is open, and the refund names its segments to leave that coupon
alone. The coupon of a leg that the party flew before is flown, and no
refund takes it: see
[the coupons at the airport](#the-coupons-at-the-airport). The
settlement reports a refund of the coupons that were refunded, at their
part of the fare.

A party can be checked in for its new flight when it asks. It answers at
the minute at which it is at the counter of the cancelled flight, and
the counter of the new flight can accept it before that minute. The
carrier then takes the party off the new flight first. Departure control
frees the seats, the bags come off, and the coupons are open again. Then
the refund takes them. Until 25 December 2026 the refund came first: it
found a coupon that was checked in and left it, and the passenger stayed
on the airport's list.

A party that has flown the new flight has no refund, and neither has a
party whose coupon another carrier's airport has. Its answer on the list
is `refund: none, the passenger is on the flight`, and the scorecard
counts no refund for it.

### A long delay

A passenger of a long delay may have the fare back. The law that covers
the flight gives the length.

| Law | The delay that gives the money back |
| --- | --- |
| Regulation (EC) 261/2004, Article 6(1)(iii), and the United Kingdom's copy | A departure at least 5 hours late. The passenger is offered the reimbursement of Article 8(1)(a). |
| 14 CFR 260.2 and 260.6, in the United States | An arrival 3 hours or more late on a domestic itinerary, or 6 hours or more on an international one. The fare is owed to a passenger who declines the flight. |
| Neither | A departure at least 5 hours late. This is the world's own number, and no rule was read for it. |

The regulation was read at
eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:32004R0261. The
rule of the United States was read at law.cornell.edu/cfr/text/14/260.2
and law.cornell.edu/cfr/text/14/260.6. The pages of ecfr.gov and of
transportation.gov did not open for the reading tool.

A party of such a flight answers when the carrier announces the delay
with an ASM TIM. What it answers is made up, and each number is the
world's. The shares are those of a party with a new flight after a
cancellation, because a delay of that length is a new time.

| Of 100 parties of a long delay | Money back | Another flight | Accept |
| --- | --- | --- | --- |
| the flight now leaves today | 8 | 12 | 80 |
| the flight now leaves on the next day | 25 | 12 | 63 |

A party has its own number for a delay. It is another number than the
party has for a cancellation.

- A party that asks for the money back has the coupon of the delayed
  leg refunded, with jetway's refund of named segments. Its seat on the
  flight goes back on sale.
- A party that asks for another flight is moved by jetway's
  reaccommodation, under the carrier's `reaccommodate` policy. The new
  way is of today and lands before the delayed flight now lands. With
  no such way the party keeps its flight. No regulation gives another
  flight for a delay: the offer is the carrier's own, as the rule of the
  United States takes it to be.
- A party whose booking has a flight onward that the delay makes it miss
  is not asked. The airport's draw of who misses a connection has such a
  passenger on the carrier's next flight, so a passenger answers 1 time.
- A party answers 1 delay in a day.

The notice does not make the right. A party that is told answers when it
is told. A party that was not reached answers at the airport, at the
minute of the counter's draw, or at once when that minute has passed. The
shares are the same, so a carrier that tells nobody has the same refunds
and has them later.

In this example a flight at 10:00 in the United States has 20 passengers
who paid $150 each. 19 are in the carrier's own book, in 8 bookings, and
a distribution system holds 1. At 06:00 the carrier announces a delay of
200 minutes. 6 bookings of 15 passengers have a contact. A booking of 2
has a flight onward that it now misses. A booking of 2 with a contact and
a booking of 3 with none ask for the money back.

| Policy | Notices of new times | Money back at 06:00 | Seats sold on the flight at 06:00 | Money back at the end | Refunds |
| --- | --- | --- | --- | --- | --- |
| `at once` | 6 | 2 | 13 | 5 | $750 |
| `nobody` | 0 | 0 | 20 | 5 | $750 |

Under `at once` 5 passengers also have another flight at 06:00. The
refunds are the fares that the flight had when the delay was announced,
by seats: $3,000 × 5 / 20. A seat that is sold again adds its fare to the
revenue.

`GET /carrier/{XX}/reaccom` has the day's long delays under `delays`:
`flights`, `passengers`, `connecting`, `told`, `answers` by kind,
`to_answer`, `refunded` with `refund_asked` in cents, `moved` with
`by_kind`, and each flight under `list`. With `flight` and `board` of a
flight that is delayed and not cancelled, the answer is that flight with
each booking: `told`, `told_at`, `answer`, `answers_at`, `refunded`,
`connects`, and the flights that a party now holds. The airline's page
has the delays under the cancelled flights, and the operations centre
has the day's line. The scorecard has the fares on the line `refunds`,
and what the carrier pays another carrier on `seats on other carriers`.

### The bookings that a distribution system holds

A booking that an agency makes on the day through a distribution system
is in that system's book, and the carrier has a copy. The agency is the
passenger's contact, and the practice is on public pages of Travelport's
help and of Delta's site for agencies.

| Step | Page |
| --- | --- |
| The flight that does not operate shows `UN` in the booking, and the flight on which the customer is re-accommodated shows `TK`. The system puts the booking on a queue of the agency. The agent must accept, modify or cancel. | support.travelport.com, "Flight disruption - NDC schedule changes" |
| `TK` is "Schedule Change. Advise passenger of new scheduled times", and `UN` is "Unable - no flight". | support.travelport.com, "PNR Status Codes" |
| The agent advises the customer and then changes the code: `TK` to `HK`. One entry also removes the segments with `UN`. | support.travelport.com, "Work booking files in queue" |
| The acceptance changes the status code of a segment or cancels a segment that is not needed. | support.travelport.com, "Accepting Schedule Changes" |
| An airline sends its agencies a message for each booking that a schedule change affects. | pro.delta.com, "Schedule Change and Ticket Revalidation General Overview" |
| The contact in the booking gives the customer "timely and relevant information from the airline", and SSR CTCR is for a customer who refuses to give one. | pro.delta.com, "Compliance With IATA Standard of SSRCTCE/M/R Fields for Customer Contact Data" |

jetway has the status codes, the queue and the acceptance
(`Gateway.ScheduleStatus`, `irops.Engine.Advise` and
`Gateway.AcceptSchedule`). The distribution system marks the segment of a
cancelled flight `UN`. Its engine finds other flights under the carrier's
`reaccommodate` policy, and those are `TK` until the agency accepts them.
New times make the segment `TK`.

The agency is the world's, and each number is the world's own. An agency
works its queue some minutes after the task comes, and tells its
customer. A booking has its own number, which puts it from half of its
kind's minutes to half as many again.

| Kind of agency | Minutes to tell its customer | Range |
| --- | --- | --- |
| an online agency (`ota`) | 10 | 5 to 15 |
| a travel management company (`tmc`) | 30 | 15 to 45 |
| a travel agent (`agency`) | 120 | 60 to 180 |

The customer answers through the agency, at the shares of a passenger of
the carrier's own book: for a new flight after a cancellation, and for a
long delay. The agency accepts the new flights, asks the system's engine
for another flight, or refunds the ticket and gives the seats back. New
times that give no right to the money are accepted. A passenger who is at
the airport before the agency's minute finds out there, and answers
there. The change is made in the distribution system's booking in each
case.

The carrier tells such a passenger itself where its copy of the booking
has an SSR CTCE or an SSR CTCM, under the `tell` policy. It counts a
passenger with an SSR CTCR as not reached. A booking with none of the 3
is the agency's alone. Under `at once` the carrier's word of a
cancellation goes out when the airport hears. Under `with the flight` it
goes out when the distribution system has a flight for the booking. The
carrier's word can come first, and the answer still goes through the
agency, which holds the booking.

`GET /carrier/{XX}/reaccom` has these passengers under `distribution`:
`bookings`, `passengers`, `told`, `by` (the passengers by who told them
first: `carrier`, `agency`, or `airport`), `to_tell`, `after_min` (the
mean minutes from the task on the agency's queue to the first word),
`answers`, `refunded`, `left`, `kinds` with the same for each kind of
agency, `minutes` with the world's minutes, and `list` with each booking.
The airline's page lists the bookings under the long delays, and the
operations centre has the day's line.

### The compensation of Regulation 261

Regulation (EC) 261/2004 owes the passenger of a cancelled flight a
compensation by the distance: EUR 250 to 1,500 km, EUR 400 to 3,500 km
and within the Community, and EUR 600 beyond (Article 7(1)). The text was
read at eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:32004R0261.
A cancellation of the world is of the day itself, so each passenger is
told less than 7 days before the departure, and point (iii) of Article
5(1)(c) is the rule. The scorecard reads the flights that each party of
the carrier's own book was offered.

| The party | Compensation |
| --- | --- |
| is left with no flight | all |
| has new flights that leave no more than 1 hour before the old departure and land less than 2 hours after the old arrival | none (Article 5(1)(c)(iii)) |
| lands no more than 2 hours late to 1,500 km, 3 hours to 3,500 km and within the Community, or 4 hours beyond | half (Article 7(2)) |
| lands later, or leaves more than 1 hour early and lands later than that | all |

The times are those of the schedules. The end of the trip is the arrival
of the cancelled flight, or of the last flight onward that the party gave
up for the new way. A party that reaches the end of its trip on a flight
that it held before is not late. A party that then asks for another
flight, or for the money back, keeps the times of the flights that it was
offered. Each booking of the list has `late` and `early` in minutes.

`internal/rights` had the 2 tests of the arrival before 25 December 2026,
and the scorecard gave it 3 hours for each passenger. The test of the
early departure is new. The world's reaccommodation gives no flight today
that leaves before the cancelled one, so the arrival decides.

In this example a flight of 500 km in Germany at 10:00 has 14
passengers, and the carrier cancels it for a cause of its own. EUR 250 is
$270.

| Party | New flights | Minutes late | Compensation |
| --- | --- | --- | --- |
| 2 passengers | the next flight | 120 | half: $270 |
| 2 passengers, who then ask for the money back | over the hub | 100 | none |
| 1 passenger, who then asks for another flight | the next flight | 120 | half: $135 |
| 3 passengers | over the hub, later | 500 | all: $810 |
| 4 passengers | none | | all: $1,080 |
| 1 passenger | over the hub | 100 | none |
| 1 passenger held by a distribution system | not known: 180 | 180 | all: $270 |

The compensation is $2,565. With each passenger 3 hours late it was
$3,780.

### The money

The scorecard counts each fare once. The ledger has a fare on the leg
that it was sold for, and a party that asks for the money back does not
take the fare out of the ledger.

- A party that asks for the money back has its share of the cancelled
  flight's fares on the line `refunds`, as a party that is left has.
- The carrier pays no other carrier for a seat that the party gave up.
- The agents at the airport rebook the passengers who come to the
  counter: 4 minutes of overtime for each. A passenger who waits at
  home is not among them. The line is `ground staff`, where the world
  keeps rosters.
- A passenger who waits at home is owed no meal and no hotel. That is
  the world's own rule, in `internal/rights`, and no regulation has it.
  The compensation is as for any passenger. The line is `passenger
  rights`.
- A flight that is put back keeps the refunds that its passengers asked
  for.

In this example a flight at 10:00 in the United States has 14
passengers who paid $150 each. 13 are in the carrier's own book and a
distribution system holds 1. 9 of the 13 have a contact, in 4 bookings.
The carrier cancels the flight at 06:00. 9 passengers have new flights
and 4 have none. A booking of 2 with a contact and a booking of 3 with
none ask for the money back. A meal is $15. The table is of the day
when each party has been to the airport.

| Policy | Notices | Told at home | Money back | Refunds | Meals owed | Agents rebook |
| --- | --- | --- | --- | --- | --- | --- |
| `at once` | 8 | 9 | 5 | $1,387.50 | 5 | 5 |
| `with the flight` | 5 | 9 | 5 | $1,387.50 | 5 | 5 |
| `nobody` | 0 | 0 | 5 | $1,387.50 | 14 | 14 |

At 06:00 the carrier that tells its passengers knows of the 2 who ask
for the money back, and their 2 seats are on sale again. It learns of
the other 3 at the airport, because that booking has no contact. The
carrier that tells nobody learns of all 5 at the airport.

### A measured day

`TestWhatTheNoticesDoToADayOnAWorld` flies 4 carriers of the compiled
world 3 times, once for each policy: Alaska Airlines (AS), Aegean
Airlines (A3), British Airways (BA) and Jetstar Airways (JQ). Each
flight is 85 % full. Each carrier cancels the 6 fullest of its flights
that leave after 08:00, each 2 hours before it leaves. The 24 flights
have 5,599 passengers in the carriers' own books. Run it with
`WHOLESKY_WORLD=world.json go test ./internal/sim -run TestWhatTheNoticesDoToADayOnAWorld -v`.

The dollar figures of this section are of the fare level before 27
December 2026, and were not measured again. The base fares were then
about 17 % higher on a trip of 500 miles and 12 % higher at 2,500 miles
([business.md](business.md#the-taxes-in-the-reports-fare)). The counts
of passengers do not change with the level.

| | `nobody` | `at once` | `with the flight` |
| --- | --- | --- | --- |
| Passengers told | 0 | 4,940 | 4,940 |
| Told before they left home | 0 | 1,524 | 1,524 |
| Passengers not reached: no contact | | 510 | 510 |
| Passengers not reached: refused | | 160 | 160 |
| Notices by text message | 0 | 3,508 | 2,210 |
| Notices by e-mail | 0 | 1,282 | 816 |
| Bookings that accepted the new flight | 1,365 | 1,365 | 1,365 |
| Bookings that asked for another flight, and have one | 142 | 145 | 145 |
| Bookings that asked for another flight, and none had room | 93 | 90 | 90 |
| Bookings that asked for the money back | 405 | 406 | 406 |
| Passengers moved | 2,477 | 2,476 | 2,476 |
| Passengers left with no flight | 2,455 | 2,455 | 2,455 |
| Passengers with the money back because they asked | 667 | 668 | 668 |
| Fares that they asked back | $387,445 | $388,433 | $388,433 |
| Refunds on the scorecards | $2,047,567 | $2,048,555 | $2,048,555 |
| Seats on other carriers | $54,913 | $52,417 | $52,417 |
| Agents' overtime at the airport | $13,061 | $10,466 | $10,466 |
| Compensation and care | $832,035 | $813,045 | $813,045 |
| Seat-hours held before the carrier knew of a refund | 260 | 38 | 38 |
| The day's profit of the 4 carriers | $7,768,757 | more by $22,344 | more by $22,344 |

The table is of 24 December 2026, when the measure had the
cancellations alone and no booking of an agency. The passengers who were
not reached are counted by name, and an infant on a lap is one of them.
The other counts of passengers are seats.

The same passengers ask for the money back under each policy. The 1
booking of difference is a party that had another flight when the seats
came back sooner. A carrier that tells its passengers saves the agents'
time and the meals of the passengers who wait at home, and it has the
seats of the passengers who give them up sooner: 0.3 % of the day's
profit here. The clock of the measurement stands while a pass runs, so
the 2 policies reach the same passengers at the same minute. On a
running world a pass takes time, and `with the flight` reaches fewer
passengers at home.

Since 26 December 2026 the measure also has long delays and agencies'
bookings. Each carrier announces a delay of 6 hours of the next 6 of its
fullest flights, each 125 minutes before it leaves. An online agency, a
travel management company and a travel agent each book 1 passenger on
each of the 48 flights through the distribution system. The day of the
measure is 25 January 2027. `WHOLESKY_MEASURE=cancellations` or `delays`
flies 1 part alone.

Each figure below is from the compiled world of 1 September 2026, which
was `world.json` until 26 December 2026 and is `world-2026-09-01.json`
now. The 2 rules of the compensation are read in 1 run, and so are the 3
policies. The `world.json` of 26 December 2026 has 10,239 of the 103,688
flights at other times or on other aircraft, and a run on it gives other
figures.

The delays alone, on the 24 flights:

| | `nobody` | `at once` |
| --- | --- | --- |
| Passengers in the carriers' own books | 5,107 | 5,107 |
| Passengers who miss a flight onward, and are not asked | 379 | 379 |
| Passengers told of the new times | 0 | 4,436 |
| Bookings that accepted | 2,249 | 2,249 |
| Bookings that asked for the money back | 252 | 252 |
| Bookings that asked for another flight, and have one | 41 | 43 |
| Bookings that asked for another flight, and none lands sooner | 297 | 295 |
| Passengers with the money back | 404 | 404 |
| Fares that they asked back | $259,387 | $259,360 |
| Passengers with another flight | 63 | 66 |
| Seats that came back on the delayed flights | 467 | 470 |
| The day's profit of the 4 carriers | $8,798,743 | less by $44 |

The same bookings ask for the money back under each policy, and the
profit differs by $44 on 1 carrier. `with the flight` is as `at once`
for a delay.

The bookings that the distribution system holds, on the 48 flights of
the whole day:

| | `nobody` | `at once` |
| --- | --- | --- |
| Bookings, each of 1 passenger | 147 | 146 |
| Told first by the carrier | 0 | 74 |
| Told first by the agency | 41 | 5 |
| Not told before the airport | 106 | 67 |
| Mean minutes from the task to the first word | 14.3 | 3.6 |
| For an online agency | 6.0 | 0.8 |
| For a travel management company | 13.3 | 0.6 |
| For a travel agent | 23.5 | 9.6 |
| Accepted | 109 | 108 |
| Asked for another flight | 11 | 10 |
| Asked for the money back | 17 | 17 |

A flight of the measure is cancelled 2 hours before it leaves, so most
passengers are at the airport before a travel agent works its queue. The
number of bookings differs by 1 because a booking that is moved to a
flight that is cancelled later is counted 2 times.

The compensation and the care for the 24 cancelled flights, with the
cancellations alone and `nobody` told:

| Rule | Owed |
| --- | --- |
| Each passenger lands 3 hours late, as before 25 December 2026 | $836,975 |
| By the flights that each party was offered | $1,536,532 |

2,966 of the 5,615 passengers of the carriers' own books have no flight,
because each flight is 85 % full. A passenger with no flight has all of
the compensation, where the rule of 3 hours gave half on a flight over
1,500 km.

The profit of the day, against `nobody`:

| Part of the day | `nobody` | `at once` | `with the flight` |
| --- | --- | --- | --- |
| The cancellations alone | $9,706,616 | more by $19,024 | more by $19,024 |
| The delays alone | $8,798,743 | less by $44 | less by $44 |
| Both | $7,270,986 | more by $12,465 | more by $12,163 |

With both, Aegean Airlines has $3,612 less under `at once`. A party of a
long delay that asks for another flight can go to a flight that the
measure cancels later. A party that is told asks sooner, before that
flight is cancelled, and is then a passenger of a cancelled flight. Each
part alone costs no carrier more than the $44.

`GET /carrier/{XX}/reaccom` has the day's notices under `notices`: the
policy, `sent` by channel, `by_kind`, the `passengers` whom the notices
were for, `not_reached` by the reason, and `answers` by kind. It has
`told`, `home`, `to_answer`, `refunded` and `refund_asked` for the day,
and each flight has its own. With `flight` and `board`, each booking has
`told`, `told_at`, `home`, `answer`, `answers_at` and `refunded`. The
airline's page has the same under the departures, and the operations
centre has the day's line.

A party that the counter has accepted before it answers is taken off
the flight first, as a party of a cancelled flight is: departure control
frees the seats, the coupons are open again, and then the refund takes
them. A party that cannot give the flight back has no refund, and its
answer on the list is `refund: none, the passenger is on the flight`.

These are not done.

- A party answers a delay 1 time, when the carrier announces it. A delay
  that the seat holds back, a delay under 46 minutes and a delay that
  grows after the announcement have no answer.
- A refund for a delay is of the delayed leg. The party keeps the other
  legs of its booking.
- A party that waits at home for a delayed flight is not counted, and
  the care that is owed for a delay does not change.
- Points (i) and (ii) of Article 5(1)(c) are for a passenger who is told
  2 weeks or 7 days before the departure. No cancellation of the world
  is that early, and they are not built.
- The compensation reads the schedule of the new flights, and not the
  delay that the day gives them. It reads the distance of the cancelled
  flight, where Article 7(1) reads the last destination.
- A passenger of a booking that a distribution system holds is taken to
  land 3 hours late.
- The care does not follow the new flight. Article 5(1)(b) gives a hotel
  to a passenger whose new flight leaves on the next day, and the
  scorecard has none for it.
- A refund that a party asks for is of the cancelled leg. The party
  keeps the other legs of its booking, and their coupons.
- A party that is not coming to the airport answers as the others do,
  at the minute of the counter's draw.
- A booking of the day's fill that an agency sold is in the carrier's
  book alone. The carrier moves it and tells its passenger, and no agency
  is told.
- A booking through a distribution system that no agency of the world
  made has nobody to tell its customer. Its new flights are confirmed at
  once.
- A passenger whom the carrier told first still answers when the agency
  works its queue. Under `with the flight` the carrier tells a passenger
  of a booking held elsewhere nothing when the system finds no flight.
- The agency sends the carrier no message when it accepts. An airline
  can ask for one of its own, and none was built.
- On a world of several machines the agencies' bookings are on the
  machine that runs the distribution system. A carrier on another machine
  reads none under `distribution`.
- A party that connects is not told on its way.
- An order that the demand makes during the day has no contact.
- A world that stops and starts again does not have the day's notices,
  the parties that are still to answer, or the bookings that the
  agencies are still to tell.

## A cancelled flight that is put back

The `reinstate` lever puts back a flight that the day cancelled. A seat
cancelled it, or the operations desk did, or the plan did: for an
aircraft at another airport, for a crew, or for a night rule. The
operations desk does not use the lever by itself. The lever undoes each
thing that the cancellation did.

- **The plan.** The plan works the leg again, with the minutes as a
  delay of the flight's own. The flight flies only when its aircraft and
  a crew are there and no night rule stops it. When the plan cancels the
  flight again, the answer has the plan's reason, and the world announces
  nothing. A later leg of the aircraft flies again when the world has
  not announced its cancellation. A leg of another aircraft whose crew
  comes off the flight has its crew again.
- **The slot.** In each regulation that held the flight, the flight
  takes the first free slot at or after its own time. The flights that
  moved up when it was cancelled keep their slots, so the flight can wait
  longer than it did.
- **Distribution.** The carrier sends an ad hoc schedule message with
  the action RIN to each distribution system. The marketing carrier of a
  codeshare sends one under its own number. The carrier's classes are
  for sale again. A delay of 46 minutes or more also has its ASM TIM.
- **The airport.** The airport lets the closed departure go and opens
  the flight from a new name list. The flight's ground timetable is
  counted from its new time: the counter, the flight plan, the gate and
  the door. The steps whose time has passed run at once. The slot
  message goes at once when the scheduled time is less than 2 hours
  away.
- **The passengers.** A passenger whom the carrier or a distribution
  system moved stays on the new flight. A passenger who is still on the
  flight flies on it, and the task to move that passenger comes off the
  carrier's queue. The answer of the lever has the 2 counts, and the
  board has the passengers who are still on the flight.

The lever refuses a flight that would leave less than 45 minutes after
the present, and says how many minutes are enough. The counter of a
flight closes 45 minutes before the departure, so a later flight has no
counter. The lever also refuses a flight that the record of a recorded
day cancelled, a flight at a closed airport, and a flight that is not
cancelled.

A flight that is put back alone can take its aircraft from the legs
after it. The aircraft of a cancelled flight stays where it is, and the
legs that leave that airport later fly with it. When the flight is put
back, the aircraft goes with it. The answer of the lever names the legs
that then have no aircraft, and the operations desk is asked about them.

The scorecard counts each fare once. The ledger has a fare on the leg
that it was sold for, also when the passenger was moved. The fares of a
flight that is put back are again the fares of a flight that is still to
leave, and they are revenue when it leaves. Nobody has a fare back. The
carrier still pays the other carriers that fly the passengers who were
moved to them. The law still owes the passengers who were moved for the
cancellation.

In this example a flight has 13 passengers who paid $150 each, and the
law owes a meal of $15 to each passenger of a cancelled flight. The
carrier moves 7 passengers to its own flights, 5 have no seat, and a
distribution system holds the booking of 1.

| | Cancelled | Put back, before it leaves | After it leaves |
| --- | --- | --- | --- |
| Revenue | $1,950 | $0 | $1,950 |
| Refunds | $787.50 | $0 | $0 |
| Owed for the cancellation | $195 to 13 passengers | $105 to 7 passengers | $105 to 7 passengers |
| Passengers on the board | 6 | 6 | 6 |

These are not done. The passengers who are still on the flight come to
the airport as the world draws them for any flight: no passenger went
home when the flight was cancelled. A regulation that began while the
flight was cancelled does not hold it. The distribution systems keep the
task of the cancellation on their queues, and their engines move no
passenger off the flight. The overtime of the agents who rebooked the
passengers is not on the scorecard after the flight is put back. The
count of the passengers who were moved, and what the law owes them, has
the carrier's own book and not the bookings that a distribution system
moved. A world
that stops and starts again has the flight in its plan, and does not
have the flight's new ground timetable or the costs of the passengers
who were moved. The 45 minutes is the world's number.

## The coupons at the airport

A ticket has 1 coupon for each flight, and each coupon has a status.
The carrier's departure control changes the status as the passenger
goes through the airport. Until 24 December 2026 each coupon stayed open
from the sale to the end of the day. A refund or an exchange takes an
open coupon, so a refund of a cancelled leg also paid back a leg that
the passenger had flown.

The statuses and the rule for their order are jetway's
(`gateway.ChangeCoupons`). The steps are the world's ground timetable.

| Step | The carrier's own ticket | Another carrier's ticket, at the carrier that issued it |
| --- | --- | --- |
| The sale | `O` open | `O` |
| Check-in accepts the passenger, from 150 to 46 minutes before | `C` checked in | `A` airport control |
| The passenger is through the gate, from 30 to 14 minutes before | `L` lifted | `A` |
| The door closes, 10 minutes before, and the flight leaves | `F` flown | `F` |
| The passenger does not come | `O` until the flight leaves. Then `S` suspended, or `R` refunded for a fare that has a refund | `O` |
| An agent takes the passenger off | `O` | `O` |
| The passenger does not come to the gate, gives up the seat, or has no seat on a smaller aircraft | `O` at the door | `O` at the door |
| The flight is cancelled after check-in | `O` | `O` |
| The flight is put back | `O`, and check-in begins again | `O` |

jetway's [protocols.md](https://github.com/adamf/jetway/blob/main/docs/protocols.md)
gives the page that each status was read on. Travelport's and Delta's
pages for agents give the meanings, and that a checked-in coupon goes
back to open. 3 steps are the industry's common practice as this project
knows it, and no public page was read for them. The carrier that issued
a ticket hears `A` and not `C`. The door sets `F`. A cancelled flight
gives each coupon back.

A flown coupon is final. A late message does not open it again, and a
refund or an exchange that names no segment leaves it. The reissue of a
moved passenger's ticket gives the new ticket a coupon for each flight
that the passenger has no standing coupon for, so a flown leg stays on
the old ticket.

A ticket of another carrier is on the carrier's record as that carrier
advised it. The carrier that flies the passenger tells the carrier that
issued the ticket with a ticket control message: `A` at check-in, and
`F` or `O` at the door. A booking that a distribution system ticketed
on the day goes the same way, and the system is told. The interline
billing of `/billing.json` bills a coupon when the ticket has it as `F`,
and not before. It billed each ticketed coupon that another carrier was
to fly, flown or not.

A codeshare booking that a distribution system sells on the day has 2
records. The marketing carrier holds the booking that the passenger
made, under its own flight number. It asks the operating carrier for the
seat, and that carrier has a record of its own. The system issues the
ticket and advises the marketing carrier. Since jetway v0.1.129 the
marketing carrier passes the ticket on to the operating carrier. The
operating carrier's airport then has the ticket number, and changes the
coupon. Its word goes to the marketing carrier, and from there to the
system. Until 25 December 2026 the ticket stopped at the marketing
carrier: the operating carrier changed no coupon, and the billing had
none that was flown.

The measure of the coupons can sell such bookings. On 25 December 2026
it flew Alaska Airlines (AS) and Horizon Air (QX) of the recorded day,
1,010 flights, and sold 40 codeshare bookings on the day through the
distribution system. QX flies each of the 40 under an AS number.

| | Before | After |
| --- | --- | --- |
| Bookings whose ticket the operating carrier had | 0 of 40 | 40 of 40 |
| Coupons of the 40 in the interline billing | 0 | 30 |

A coupon is billed when it is flown, and the other 10 were not flown. The
billing of that day had 4,770 coupons in all, with the codeshare
bookings of the day's fill.

That a marketing carrier tells the operating carrier the ticket number
is common practice as this project knows it. No public page with the
rule could be opened: jetway's
[protocols.md](https://github.com/adamf/jetway/blob/main/docs/protocols.md)
says what was read.

The message of a day's last door can be on its way when the day ends.
A world that writes its books again each night takes the day's records
at midnight. A carrier that was recording the word of a coupon at that
moment could not record it. The end of a day now waits first: each node
counts its ticket control requests that have no response, and the books
go when each request to a node of the machine is answered. The wait is
30 seconds at the most, by the wall clock, and a log line says how many
requests had no answer then. The other way was to keep the records that
a message needs. The end of a day cannot know which records those are,
and the sender does know which requests are out. A request to a carrier
on another machine is not waited for.

A seat reads the statuses in 2 places. The manifest of a flight on the
globe has `cpn` and the letter for each passenger. The list of a
cancelled flight's bookings has the tickets of each booking: each ticket
as the flights of its coupons with the status of each, as in
`5 x BA0100 E, 4 x new LH0902 F, new LH0902 O`. A ticket that was
issued in exchange for another begins with `new`. `E` is a coupon that
was exchanged for a new ticket, and `R` one that was refunded. `S` is a
coupon that is suspended: the passenger did not come, and the carrier
keeps the fare.

### What the coupons cost

`TestWhatTheCouponsCostADayOnAWorld` runs the ground timetable of 4
carriers of the compiled world 3 times: Alaska Airlines (AS), Aegean
Airlines (A3), British Airways (BA) and Jetstar Airways (JQ). Each
flight is 85 % full. The 1,532 flights have 212,197 passengers on the
airports' lists, and 191,790 on board. The books are in memory, and the
clock stands still. Run it with
`WHOLESKY_WORLD=world.json go test ./internal/sim -run TestWhatTheCouponsCostADayOnAWorld -v`.
The figures are of 25 December 2026.

| | `never` | `the door` | `each step` |
| --- | --- | --- | --- |
| Bookings read and written | 0 | 116,211 | 395,860 |
| Coupons changed | 0 | 191,774 | 576,728 |
| Events in the books at the end | 146,829 | 263,040 | 542,689 |
| Memory that the timetable adds | 769 MB | 790 MB | 843 MB |
| The same before jetway v0.1.129 | 776 MB | 810 MB | 902 MB |

`never` is the world before 24 December 2026. The day's books are 421 MB
before the timetable.

A write is a read of the booking and a write of it with 1 event: 4.4 µs
in jetway's benchmark, with the books in memory. On 24 December 2026
the timetable took 23 s to 27 s with each choice, in 4 runs. The time
changed by less than 2 runs of 1 choice differ. On 25 December the
machine had other work, and 1 run took 77 s, 76 s and 92 s.

The cost is memory. Each write leaves 1 event, which stays until the
booking leaves the book. `WHOLESKY_HEAP` names a file, and the test
then writes a profile of the heap before each timetable and after it.
The profiles of `never` and of `each step` differ in the events and in
nothing else: a write puts the booking in the place of the booking that
was there.

Until jetway v0.1.129 the profile had 342 bytes for an event of a
coupon. 210 bytes were its place in the list of the booking's events.
The list had room for more events than it held, because `append` grows a
list to 2 times its length. 97 bytes were the text of the event's
detail, and 36 bytes the 26 characters of its id. The memory store of
jetway now keeps an event in 96 bytes and the text of its detail. The id
is 16 bytes. The store does not keep the key of the booking and the
sequence number with each event, because the list gives both. A payload
and the id of a message are kept for an event that has one. The list of
a booking has room for its events and for no more. A reader of the
events has each field as before.

The timetable adds 74 MB with a write at each step, where it added 126
MB. That is 196 bytes for each write, where it was 333. The door adds 21
MB, where it added 33 MB. For each passenger on board that is 116 bytes
at the door, and 405 bytes at each step. A day of 2 million passengers
has 0.23 GB or 0.8 GB of those events, if no booking leaves the books
before the day ends. It had 0.37 GB or 1.4 GB. The figure moves by some
MB from run to run. Before jetway v0.1.129 the timetable of `never`
added 776 MB in 1 run and 773 MB in the next. The recorded day with 5
carriers was not run again.

The `-coupons` flag of `skyd` sets the choice for a world: `each step`,
`the door` or `never`. With no flag, a world whose books are in memory
writes at each step. A world whose books are in a database
(`-tenant-dsn`) writes at the door. Each step has 3.4 times the writes
of the door.
[The coupons with the books in a database](#the-coupons-with-the-books-in-a-database)
has the measure.

A world that writes at the door has 1 write for each booking of a
flight, from `O` to `F`. Its records do not show that a passenger is
checked in or on board. A refund or an exchange in the 140 minutes
between check-in and the door takes the coupon of a passenger who is at
the airport. The carrier that issued another carrier's ticket hears `F`
with no `A` before it.

16 of the passengers on board have no ticket number on the airport's
list, and no coupon changes for them. They are go-shows, who have no
booking. Until 25 December 2026 the second of 2 passengers with 1 name
in a booking had no ticket number either: that was 447 passengers of
this day.

These are not done.

- A passenger who waits for a seat and has it when check-in closes is
  not marked `C`. The coupon goes from `O` to `L` at the gate.
- A passenger who gives up the seat, or whom a smaller aircraft has no
  seat for, has a coupon that reads `C` until the door closes.
- A flight that the world did not have under departure control changes
  no coupon: a world that starts after the flight's check-in, and a
  carrier on its own node.
- The carrier that issued a ticket and is not in the world is told, and
  no carrier answers.

### The statements of a world with its books in a database

The world adds `default_query_exec_mode=cache_describe` to the DSN of the
carriers' database (`-tenant-dsn`) and of the distribution systems'
database (`-gds-dsn`). A managed database is usually behind a pooler in
transaction mode, and such a pooler cannot keep a prepared statement from
1 transaction to the next. With that setting the database plans each
lookup at each call.

A database with no such pooler needs no plan at each call. Name
`default_query_exec_mode=cache_statement` in the DSN: the world leaves a
setting that the DSN has. The database then plans a lookup 1 time for
each connection. On 438,213 bookings in 18 partitions, 100 lookups of
the bookings of a flight took 0.54 seconds with prepared statements and
0.61 seconds without them, and the gain grows with the count of the
days that the database holds (jetway `docs/scaling.md`, "A lookup is
planned 1 time when its statement is prepared").

### The coupons with the books in a database

The same test flies a day with the carriers' books in Postgres.
`WHOLESKY_TENANT_DSN` names the database, as `-tenant-dsn` does for
`skyd`. `WHOLESKY_CARRIERS` names the carriers, and `WHOLESKY_MODES` the
choices to fly. On 25 December 2026 the test flew the day of Alaska
Airlines: 411 flights, 29,150 bookings, 52,409 passengers on the lists
and 47,338 on board. The database was Postgres 14 on the same machine,
and the machine had other work.

| | `never` | `the door` | `each step` |
| --- | --- | --- | --- |
| Bookings that the coupons write | 0 | 29,395 | 99,425 |
| Statements of the run, before jetway v0.1.129 | 72,817 | 249,103 | 669,283 |
| Statements of the run | 46,030 | 104,820 | 244,881 |
| Time of the timetable, before jetway v0.1.129 | 39.8 s | 49.9 s | 79.8 s |
| Time of the timetable | 38.9 s | 47.9 s | 69.8 s |
| Time of the timetable with the books in memory | 36.0 s | 35.4 s | 39.3 s |

The statements are those of the whole run, as `pg_stat_statements`
counts them: the fill, the timetable, and the reads of the test at the
end. A write of a coupon was 6 statements. 1 read the booking. The other
5 were a transaction: its start, the booking, the last sequence number,
the event, and its end. jetway v0.1.129 writes a booking and its events
in 1 statement, and a write of a coupon is 2 statements. The 99,425
writes at each step were 596,466 statements, and are 198,851.

A statement is a round trip to the database. On 1 machine the read of a
booking takes 0.1 ms with its round trip, and the gain in time is small.
The writes at each step added 40 s to the timetable, and add 31 s. The
time that stays is the work of the database. It writes the whole booking
again for each change, with its index. That takes 0.5 ms for each
write. A database
on a network adds its round trip to each statement. That was not
measured.

`the door` stays the default for a world with its books in a database.
A write at each step added 79 % to the time of this timetable, and a
write at the door 23 %. The recorded day with 5 carriers has 1.9 million
passengers, 36 times those of this day, and 1 database for all its
carriers. A world of some carriers
with its database on the same machine can take `-coupons "each step"`.
Its records then show that a passenger is checked in or on board.

`skyd -tenant-dsn` with no `-coupons` flag was run on the same day for
150 seconds. The database had 11,514 events of coupons, each from `O` to
`F`, and the log had no error.

These are not done.

- The door reads and writes the bookings of a flight 1 at a time. 1 read
  of the flight's bookings and 1 write of them all would be 2 statements
  for a flight.
- A database on a network was not measured, and no Postgres but version
  14 was.

## A passenger who does not come

A passenger who does not check in, or who does not come to the gate, is
a no-show when the flight leaves. Until 25 December 2026 the booking
stayed as it was. Each coupon was open, and the passenger kept the seats
of the later flights of the booking. The airport of each flight also
made its own draw of who comes. A party that stayed away from its first
flight could board the second.

The carrier's reservation system now does what a carrier's tariff says,
with jetway's `Gateway.NoShow`. It works when the door of the flight has
closed.

| What | The rule | Source |
| --- | --- | --- |
| The later flights of the booking | The carrier cancels them when no passenger of the booking came. The seats on its own flights go back to sale. A carrier that flies a later flight is sent the cancellation, and gives its seat back | The tariff rule that the Canadian Transportation Agency quotes in its Decision No. 136-C-A-2021: "If a passenger fails to occupy space which has been reserved for him/her, the carrier will cancel all other reservations held by such passenger for continuing or return space." |
| The coupons that the passenger did not use | `S` suspended: the coupon of the flight that left, and the coupon of each cancelled flight. The carrier keeps the fare | Delta's page for agents on its no-show policy: the unused coupons get the status SUSP, and such a coupon has no further value |
| A fare that has a refund | The passenger has the fare back. The coupons are `R` refunded, and the fares are on the scorecard's line `refunds` | The same decision: the Agency found that the carrier owed the refund of the unused part under the refund rule of its own tariff. Delta's page says that Delta keeps the value of a refundable ticket too, for tickets issued from 8 October 2025. The rule is the carrier's, and this world takes the first |

Both pages were read on 25 December 2026, through a tool that gives a
summary of a page. jetway's
[protocols.md](https://github.com/adamf/jetway/blob/main/docs/protocols.md)
has their addresses.

These are the world's own:

- Who does not come is the draw of the counter and the draw of the
  gate, as before. No new draw is made. The counter has 17 in 100 stay
  away on a fare that has a refund and 8.5 in 100 on another fare, and
  the gate has 1 in 300.
- A party that does not come for a flight of its booking is not at the
  airport of a later flight of the day. The counter of the later flight
  reads the draw of the earlier one.
- A fare has a refund when its brand says so, and else when its class
  is filed so. Each passenger whose fare has a refund asks for it.
- A passenger who misses a connection off the carrier's own late flight
  is no no-show. The scorecard counts that passenger under
  `misconnected`.
- The process works for a flight whose airport had the whole list and
  whose counter opened. A world that starts after the check-in of a
  flight closes it with nobody on board, and those passengers are not
  no-shows.

The `noshow` lever sets the carrier's policy. `cancel the rest` is the
default. With `keep the rest` the carrier changes the coupon of the
flight that left and nothing more: the later flights and their coupons
stand. In this world a party that stays away from a flight does not
come for the later flights of the day, so the seats that the carrier
keeps leave empty.

A seat reads the day's figures in 2 places. The scorecard has them
under `no_shows`, and `GET /carrier/{XX}/reaccom` has them under
`no_shows` with the policy and the 2 choices. The carrier's page has a
line for them with a button for each policy.

| Figure | What it counts |
| --- | --- |
| `passengers`, `bookings` | The passengers who did not come, in the bookings of the carrier's own book, and those bookings |
| `cancelled` | The later flights of those bookings that the carrier cancelled |
| `seats` | The seats on the carrier's own later flights that went back to sale |
| `told` | The messages to other carriers that fly a later flight |
| `kept` | The fares of the unused coupons that the carrier keeps, in cents |
| `refunded` | The fares that the carrier paid back, in cents. They are in the cost line `refunds` |
| `elsewhere` | The passengers who did not come and whose booking another system holds |

A fare that the carrier keeps stays in the revenue of the flight that
it was sold for. The revenue does not change when the carrier cancels a
later flight for a no-show.

`TestWhatTheCouponsCostADayOnAWorld` counts the no-shows of a day. It
fills the flights of 4 carriers of the compiled world to 85 % and runs
their ground timetable, as
[what the coupons cost](#what-the-coupons-cost) describes. The 2 columns
are 2 runs on 25 December 2026, with the same bookings.

| | Before | After |
| --- | --- | --- |
| Flights | 1,532 | 1,532 |
| Passengers on the airports' lists | 214,337 | 212,197 |
| Passengers on board | 193,745 | 191,790 |
| Passengers who did not come, in the carriers' own books | not counted | 20,077, in 12,796 bookings |
| Later flights cancelled for them | 0 | 1,308 |
| Seats back to sale | 0 | 2,099 |
| Fares kept | all | 4,165,721 dollars |
| Fares paid back | 0 | 2,132,889 dollars |

The day has 1,955 fewer passengers on board: those who stayed away from
an earlier flight of their booking and boarded a later one. The measure
has no travellers who buy on the day, so it does not sell the 2,099 seats
again. The fares paid back are new: before, a carrier kept the fare of
each no-show.

These are not done.

- A booking whose party came in part is not divided. The coupon of the
  passenger who did not come is suspended or refunded, and the later
  flights stand for the whole party.
- A booking that a distribution system holds is left as it is, and so is
  the operating carrier's copy of a codeshare booking. The gateway has no
  message that tells the holder of a booking that a carrier cancelled a
  segment. Those passengers are counted in `elsewhere`.
- A passenger who checks in for a later flight, and then does not come
  to the gate of the first, stays on the later flight: the airport keeps
  a passenger whom it has accepted. The gate keeps 1 passenger in 300
  away, and the case needs 2 flights that leave less than 160 minutes
  apart.
- No function opens a suspended coupon again.

## The scorecard

The simulator computes the scorecard per carrier, over the whole day, on
demand:

- **Revenue**: the fares and the carrier's own fees on the legs that the
  carrier flies, from the revenue ledger. A fare is revenue when its
  flight leaves, as an airline counts it. The fares sold for the flights
  that are still to leave are shown apart as `unflown`. The fares of a
  cancelled flight are counted when it is cancelled, with the refunds
  that are their cost. The fares of a flight that is put back are
  revenue when it leaves. Taxes are counted apart and are
  not revenue. A coupon that the carrier flies on another carrier's ticket
  counts less the service charge. A cancelled booking leaves the ledger.
- **Costs**: fuel, maintenance, airport charges, navigation, ground
  handling, aircraft rent and ownership, and the result of the fuel hedges.
  The maintenance line has the work on each defect that a station closed:
  the labour, the part, and the sending of a part. The fuel line is the
  fuel that each flight takes at its gate, by its dispatch release. The
  line `de-icing` has each de-icing of a departure.
  Then distribution and card fees for each ticket sold. Then delay minutes
  past 15, the crews under their agreements (pay, premiums, per diem,
  hotels, reserves, grievances), ground staff overtime, what passengers are
  owed under the law that covers their flight, refunds, seats on other
  carriers, mishandled bags, ferry flights, and the way on of the
  passengers of a flight that landed at another airport. The refunds
  also have the fares of the passengers who did not come and whose fare
  has a refund. A carrier that buys
  regional capacity has a line for what it pays the regional operators.
  The refunds are the fares that the
  passengers of a cancelled flight have back. The seats on other carriers
  are what the carrier pays the carriers that fly those passengers. The
  section above gives both. [business.md](business.md) gives the source of each
  rate, and [noc.md](noc.md) describes the crew and passenger costs.
- **Sales**: tickets by channel, what the carrier kept on coupons that
  partners flew, what it paid partners, and the taxes it collected. The
  costs of selling, what was kept, and a joint venture's pool are counted
  in the share of the day's fares that is revenue so far.
- **No-shows**: the passengers who did not come for a flight that left,
  the later flights that the carrier cancelled for them, the seats that
  went back to sale, and the fares kept and paid back. See
  [a passenger who does not come](#a-passenger-who-does-not-come).
- **Punctuality**: departures within 15 minutes (D15) as a fraction of flights
  flown, completion, and delay minutes.
- **Score** = 50 × on-time fraction + 50 × completion + 50 × revenue
  position − 2 × cancellations. Completion is the share of the day's
  flights that are not cancelled. The revenue position is the carrier's
  revenue for each seat flown against the world's, from −1 to 1. A
  carrier with fewer than 20 flights flown has a part of the first 3
  terms. The lobby ranks all carriers by score, including the carriers
  on autopilot.

The score is of 1 day and starts again at midnight. It does not count
cost or profit, which are on the scorecard beside it. It does count
where the airline started: a carrier with long routes and high fares
has a better revenue position than a regional carrier from its first
minute, with nobody in its seat. To compare 2 seats on different
airlines, compare each with its own airline's days on autopilot, which
`GET /carrier/{XX}/finance` lists.

## Interfaces

**People**: the root of the world's address is its front door. It says
what the world is and lists each page and each file of data. A bar at
the top of each page goes to the sky, the airlines, the systems, the
message traffic and the switch's console (`/switch/`). `/ops/` is the
lobby. It shows the standings and lets you take a carrier. `/ops/<code>`
is the airline's own page, with tabs for its revenue management desk
(`/rm/<code>`), its operations centre, its reservations and airport
systems, its run and its audit. The page shows who holds
the seat, the scorecard and the inbox with its option buttons. It shows
each department with what the autopilot does there, what the day asks
when you run it, and a form for each of its levers with the call that
the form sends. It also has the departures board and a live tape. The
departures board shows the state of each flight. This includes its
aircraft and type, the regional operator that flies it, the
parts of its delay, its slot, its crew legality, and whether it was
retimed, substituted or rushed. It also shows the flight's taxi times
on the day (`taxi_out` and `taxi_in`), the minutes that it waits for
the runway beyond its schedule's wait (`runway_wait`), and the minutes
that the tower holds it at its gate for that queue (`gate_hold`). A
flight that waits after its landing for a gate has those minutes
(`gate_wait`), and the size of the gate that its aircraft has (`gate`,
`narrow` or `wide`). A flight that goes to a remote stand has
`remote_stand`, the minutes of the bus to the terminal (`bus`), and the
seat's choice when a seat made one (`gate_choice`). A departure whose
aircraft a tug took off its gate has the minutes that it leaves later
(`stand`) and the time of the tow (`tow_at`). A flight that is
de-iced has the minutes that it keeps its gate for it (`deice`), the
minutes of those for which the carrier's policy held it (`deice_hold`),
and the cost of its de-icings in cents (`deice_cost`). A flight that
flow management holds has those
minutes (`slot_min`) and the name of the regulation or the program
(`regulation`). A flight in a program of the command centre of the
United States has the kind of the program (`program`), its expect
departure clearance time (`edct`) and its controlled time (`cta`). A
flight that flies a route around an airspace has the minutes that the
route adds (`route_min`) and the name of the reroute or the program
(`route_for`). Each flight that flies has its dispatch release in 1
line (`release`): its alternate and whether the rules require it, the
minutes of its route, its fuel at the gate and its take-off weight
against the limit. The same are fields: `alternate`,
`alternate_required`, `fuel_kg`, `takeoff_kg` and `max_takeoff_kg`. A
flight that leaves cargo or bags behind has their weight (`left_kg`),
and a flight that holds in the air for a destination that takes no
landing has the minutes (`air_hold`). A
flight that an airport's night rule stops has the minutes that the
desk holds it (`night_hold`), the airport (`night_at`), and the airport
where it lands in place of its own (`divert`), with what becomes of
its passengers and what it costs (`diversion`). The crew line of a
flight names its crew's duty by the aircraft of the duty's first leg.
For the first flight that a crew flies after a change of aircraft, the
line names the flight that the crew comes off and when that flight is
in. `crew_wait` is the minutes that the flight waits at its gate for
that crew. Where that crew does not come or is more than 90 minutes
late, the crew that came in on the flight's aircraft keeps it. The line
then says that the crew stayed with the aircraft, and names the flight
that the other crew was to come off. `crew_kept` has the cause:
`absent`, `late`, or `other` when the cause is at the other aircraft.
Under the board, a section named The
business reads the fuel and the fleet, the cash and the orders, a
turnaround, the projection of a new service and a crew member's record,
and takes a note for the run's record. The operations centre
(`/noc/<code>`) lists each aircraft with where it is and its next legs,
the aircraft that are out of place, the ferries with their crews, and
the aircraft that the day leaves where their lines do not begin. It
lists the checks that are due with the swap that the desk found, and
each aircraft's days since its check and where it has its next one. It
has the passengers of the day's cancelled flights: how many were told
and how, how many were not reached, and what they answered. The
revenue management desk shows the seats that were cancelled before the
day, the fares kept of them, the travellers whom the limits turned away
and those of them who took another of the carrier's departures. When a
flight is cancelled, the airline's page lists where its passengers went
and for how many bookings the tickets were reissued. Each booking of
the list has its tickets with the status of each coupon. It lists the
notices by channel, the passengers who were not reached and why, the
answers, the passengers who are still to answer at the airport, and the
fares that passengers asked back, with a button for each policy of the
`tell` lever. A line above that list has the passengers who did not come
for a flight, the seats that went back to sale and the fares kept, with
a button for each policy of the `noshow` lever. The tab for the reservations and
airport systems opens the console of the carrier's jetway node, with
its messages, records and queues.

**Agents**: agents use the same HTTP API, with JSON requests and responses.

```
GET  /world.json                         the clock, the pace and the pace that was asked, a hold on the clock, the seats held
GET  /carriers.json                      the lobby
POST /carrier/{XX}/take                  {"holder", "kind": "person" | "model", "model"} → {"seat", "token"}
POST /carrier/{XX}/release               X-Seat-Token
POST /carrier/{XX}/roles                 {"holder", "kind", "model", "departments"} → {"role", "token"}: the seat's holder gives departments to another holder   X-Seat-Token
POST /carrier/{XX}/roles/back            {"role", "departments"}: the seat's holder takes them back   X-Seat-Token
GET  /carrier/{XX}/state                 scorecard, flights, inbox, departments, and who holds the seat and each role of it
GET  /carrier/{XX}/inbox                 the open decisions. With ?mine=1 and a token: those of the departments that the token holds
POST /carrier/{XX}/decide                {"id", "option"}          X-Seat-Token
POST /carrier/{XX}/departments           {"department", "manual", "ask_from"}  X-Seat-Token
GET  /carrier/{XX}/open                  how many decisions are open, whether the token holds the seat or a role of it, and which departments it holds
POST /carrier/{XX}/act                   {"kind", ...}             X-Seat-Token
GET  /carrier/{XX}/events                server-sent events: decisions, actions, incidents
GET  /carrier/{XX}/tape                  the recent events
GET  /carrier/{XX}/audit?department=&holder=&kind=&act=&from=&to=&limit=   each change that a holder or the autopilot made: who, when, the value before and after, the result or the refusal
GET  /audit.json?carrier=&...            the same for each carrier that the machine runs
GET  /audit/check.json                   the check of the audit's chain       X-Skyd-Secret
GET  /carrier/{XX}/export                the sets of the day as data, and the days that the world has          X-Seat-Token
GET  /carrier/{XX}/export/{set}.{csv|jsonl}?day=   the flights as the on-time record has them, the scorecard, its cost lines, the bookings, the decisions or the audit   X-Seat-Token
POST /carrier/{XX}/note                  {"text"}: a note for the run's record            X-Seat-Token
GET  /dayplan.json                       the weather and the regulations
GET  /carrier/{XX}/crew                  the roster, the agreements, the pilots nearest a limit
GET  /carrier/{XX}/crew/{id}             one crew member's record
GET  /carrier/{XX}/aircraft              each aircraft and where it is (fleet), the aircraft with legs that they cannot reach (out_of_place, stranded), the ferries, the aircraft that the day leaves where their lines do not begin (morning), each aircraft's check (days_since_check, days_left, checked, check_tonight, overdue), the checks that are due (checks), the maintenance stations (stations), and the defects that the aircraft found in service (defects: each open defect with the day by which it is closed and the legs of today that its limit stops, the defects that the day closed with their cost, the policy and the equipment list)
GET  /carrier/{XX}/flow                  the flow desk: the carrier's flights in each program of the command centre of the United States, with their times, the exchange that the desk's rule finds for each, and the choice of a route
GET  /carrier/{XX}/economy               fuel prices, hedges, the fuel part of the carrier's prices, the fleet, the lessors' offers
GET  /carrier/{XX}/turn?flight=&board=   the turnaround before a departure, task by task
GET  /carrier/{XX}/finance               cash, each closed day, the trend, the orders
GET  /carrier/{XX}/growth?from=&to=&type=&daily=   what a new service would do
GET  /carrier/{XX}/schedule              the carrier's schedule by the day of the week
GET  /carrier/{XX}/rm?find=&limit=       the revenue management desk: the booking windows, the strategies, the departures
GET  /carrier/{XX}/rm/flight?flight=&board=   one departure, class by class and time frame by time frame
POST /carrier/{XX}/rm/whatif             {"protect", "overbook", "floor", a scope, "days"}: a strategy tried, no seat needed. Or {"clear": true, a scope, "days"}: the scope tried with no strategy of its own. Or {"plan", "against", "days"}: a whole plan tried. "learn": the days that each arm learns from first
GET  /carrier/{XX}/rm/trips?flight=&board=    the whole trips of a flight's passengers: the leg alone, and each trip over 2 legs. Or ?from=&to= for a market
GET  /economy.json                       the world's date and the price of fuel
GET  /fares.json                         the fare multipliers in force, the desks' open moves, and the fuel part of each carrier's prices
GET  /billing.json                       what the carriers bill each other
GET  /agencies.json                      the agencies, what each sold and what it earned
GET  /carrier/{XX}/noc                   the operations centre's signals and last projection
POST /carrier/{XX}/noc/project           {"trials", "method", "policies", "sensitivity", "scenario" | "taf" | "events"}
POST /noc/inject                         {"kind", "airport", "in", "duration", "factor", "carrier", "rate", "flight"}
GET  /carrier/{XX}/reaccom?flight=&board=   the cancelled flights and where their passengers went, or 1 flight with each booking. reissued counts the bookings whose tickets were reissued. notices is what the carrier told its passengers, whom it did not reach, and what they answered. no_shows is the passengers who did not come for a flight, the later flights cancelled for them, the seats that went back to sale, and the fares kept and paid back
GET  /carrier/{XX}/dispatch?flight=&board=&extra=&tanker=   the dispatch desk: the policy for fuel, the releases of the day in numbers, the release of 1 flight in full, and with extra (minutes) or tanker (on or off) the fuel cost of the day under that policy
GET  /carrier/{XX}/recording.json        the run of the seat so far, as a recording
```

**MCP**: `cmd/skyagent` wraps that API as MCP tools over stdio. The tools are
`world`, `lobby`, `take_seat`, `carrier_state`, `flights`, `inbox`, `wait`,
`set_department`, `decide`, `act`, `note`, `tape`, `weather`, `fares`,
`rm`, `rm_flight`, `rm_trips`, `rm_whatif`, `run`, `crew`, `crew_member`,
`economy`, `turnaround`, `finance`, `schedule`, `growth`, `noc`, `aircraft`,
`flow`, `project`, `inject`, `reaccommodation`, `reaccommodate`, `dispatch`, `pack`,
`claim`, `unclaim`, `register_node`, `give_role`, `take_back_role`,
`take_role`, `audit`, `export`, `recovery`, `laws`, `times_held` and
`release_seat`. These are 47 tools.
`laws` is each law that the world holds the things of the carrier
against, with its counts and the first 3 breaches in words.
`times_held` is the time of 1 flight as each party holds it: departure
control, distribution, and each booking that a notice of a time reached.
`aircraft` with `tail` is the line of that 1 aircraft for each day of
the week.
`schedule` is the carrier's schedule by the day of the week.
`economy` has the fuel part of the carrier's prices as `fuel.fares`.
`share` is the share of the change in the cost of fuel that the prices
carry, `default` says that no lever set it, and `policy` says it in
words. `index` is the mean price of jet fuel over 60 days, `paid` is
that mean less what the carrier's hedges pay for each gallon, and
`fare_months` is the level of the months of the fares: each is in US
dollars a gallon. `step` is 15 cents, and `steps` is the whole steps
from `fare_months` to `paid`. `parts` gives, for a flight of 250 to
5,000 miles, the `gallons` for a passenger and the `cents` in each fare
of the flight. `market_cents` is the amount of a carrier with no hedge
at a share of 1 for that flight. The fuel part of a market is the mean
of what its carriers carry at a share of 1, each with its hedges, by
their seats. A traveller measures what to pay from the lowest regular
fare with that part. A carrier whose amount is over the part of its
market has a dearer fare than the market's. `fares` has the same under
`fuel` for each carrier, with `cents_at_1000_miles`, and
`market_cents_at_1000_miles` for a carrier with no hedge.
`wait` returns when a decision is open, so a model
does not poll. `flights` finds any of the carrier's departures, and
`cabin_moves` on a flight that has left says the passengers who flew
in another cabin than the booked one for want of a seat. The
descriptions of `act` and `set_department` are made from the world's
own lists of levers and departments. A test fails when a route of the
world has no tool and no reason to have none. Claude Code or Claude
Desktop can then run a carrier with no code:

```json
{ "mcpServers": { "wholesky": { "command": "skyagent", "args": ["-world", "http://localhost:8080"] } } }
```

To seat a model with 1 command, from a copy of the repository:

```sh
scripts/seat-model.sh -world http://localhost:8080 -focus rm -model opus UA
```

The script builds `skyagent`, and starts the Claude Code command with
the seat's brief and with `skyagent` as its tools. `skyagent brief`
prints the brief: who the model is, which departments to set to manual,
the loop to run and when to stop. `-focus` is `all`, `rm` or `ops`.
`skyagent config` prints the configuration that starts the tools, and
`skyagent tools` their names. Another agent runtime takes the same 3.
The seat says that a model holds it, and which. To seat several models,
start the script once for each carrier. To hand a seat that you hold to
a model, the airline's page gives the command with the seat's token.

Some agent runtimes give a model a shell and no MCP. A subagent of a
Claude Code session is one: Claude Code does not start inside another
Claude Code session, and the script says so and stops. For such a
model, `skyagent -http` serves the same tools as plain HTTP:

```sh
go run ./cmd/skyagent -http 127.0.0.1:8791 -world http://localhost:8080 -model-name sonnet &
go run ./cmd/skyagent brief -carrier DL -focus ops -http http://127.0.0.1:8791
```

`GET /tools` lists each tool with its arguments. `POST /call/<tool>`
takes the arguments as JSON and answers the tool's text. The second
command prints the brief for a model that calls the tools with `curl`.
The seat token stays in the `skyagent` process. Any program that can
reach the address controls the carrier, so use a loopback address.

A department with many small events has a measure: minutes of delay for
operations control, minutes of slot delay for flow management, bags for
ground and baggage. When a seat sets such a department to manual, the
simulator sends it the events from a size: 90 minutes, 30 minutes and
10 bags. A smaller event goes to the autopilot, and the seat counts it.
`ask_from` sets another size, and 0 sends each event. Each page of the
world shows the number of open decisions for a seat that the browser
holds, in the bar and in the page's title.

The tools use one vocabulary. `inbox` and `wait` give the open
decisions as `decisions`. `flights` finds DL0367 as DL367. `world`
gives the world's day as `world_day` and the run's as `run_day`. Each
answer with an amount of money has a `money_unit` line: the amounts are
US cents.

A person and an agent have the same capabilities. The seat can move between
a person and an agent during the day. Whoever holds the seat token holds the
seat.

On a world of several machines, as the 6-machine demo was, the core runs
no carriers. The core lobby merges the
lobbies of every region. The core forwards a seat's requests to the
machine that runs the carrier. On a single machine, everything is local.

## A seat shared by role

One holder takes a carrier's seat and holds each of its departments. The
holder can give 1 department or more to another person or model. That
part of the seat is a role. A role has a token of its own. The world
says the token once, to the seat's holder, who passes it on.

```
POST /carrier/UA/roles       {"holder": "Riley", "kind": "model", "model": "opus", "departments": ["pricing", "sales"]}
                             → {"role": {"id": "r1", "holder": "Riley", "departments": ["pricing", "sales"]}, "token": "..."}
POST /carrier/UA/roles/back  {"role": "r1", "departments": ["sales"]}
POST /carrier/UA/release     with the role's token: the role's holder gives the role back
```

The first 2 requests need the seat's own token. Each department has 1
holder: the role that it was given to, or else the seat's holder. A
holder acts only in its departments:

- it sets them to manual, and sets the size that they ask from
- it answers their decisions
- it uses their levers

The list of levers in `GET /carrier/{XX}/state` names the department of
each lever. The world refuses a holder in another holder's department
with status 403, and the answer names who holds the department. The
seat's holder does not act in a department that it gave. It takes the
department back first. Each holder reads everything of the carrier, as
anyone does, and each can write a note.

`GET /carrier/{XX}/state` has the roles under `seat.roles`, and the
holder of each department that was given under `seat.holds`. The seat's
holder has each department that is not in `seat.holds`. `GET
/carrier/{XX}/open` with a token says which role the token is and which
departments it holds. `GET /carrier/{XX}/inbox?mine=1` with a token has
the decisions of those departments only. The airline's page shows the
holder of each department. The seat's holder gives a role and takes it
back on that page, and the holder of a role enters its token there. The
tools are `give_role`, `take_back_role` and `take_role`.

The acts on the whole carrier stay with the seat's holder. They are the
release of the seat, `claim`, `unclaim`, `node`, and the work at the
console of the carrier's node. A role ends when the seat's holder takes
each of its departments back, when its own holder gives it back, or when
the seat is released. Its token then holds nothing.

A role takes a department as it is. A department that is manual stays
manual, and its open decisions go to the new holder. The scorecard is
the carrier's, and a run's standings name the seat's holder. Each role
counts the decisions that its holder answered and those that took the
default.

To put 2 models on 1 carrier, take the seat on the airline's page and
give `pricing` to a role. The page prints the command that starts a
model with the role's token:

```sh
SKYAGENT_CARRIER=UA SKYAGENT_TOKEN=<the role's token> scripts/seat-model.sh -world http://localhost:8080 -focus rm -keep UA
```

Then press *hand it to a model* for the other departments, or run them
yourself. A model that holds the seat gives a role with `give_role`, and
a model that was given a token calls `take_role`.

These are not done. A role cannot give a part of itself to a third
holder. A department has 1 holder, and 2 holders cannot share one. The
world does not check who a holder is: a role's name and kind are what
the seat's holder said.

## The audit

The tape keeps the last 200 events of a carrier. The audit answers
another question: who changed this, when, and from what to what. Each
change that a holder or the autopilot makes to a carrier is 1 record.

| `act` | The change | `what` | `before` and `after` |
| --- | --- | --- | --- |
| `lever` | A holder or the autopilot used a lever. | the lever's kind | the value of the policy that the lever sets |
| `decision` | A holder answered a decision. | the decision's title | none. `result` is the option in words |
| `default` | A decision took its default: at its deadline, at the release of the seat, or when the world stopped. | the decision's title | none. `detail.asked` is the holder whom the world had asked |
| `department` | A department was set to manual or to autopilot, or the size that it asks from was set. | `manual`, `autopilot` or `ask from` | the mode, or the size |
| `role` | A role was given, taken back or given back. | `give`, `take back` or `give back` | the departments of the role |
| `seat` | The seat was taken or released, the carrier was claimed for a node, or a node was named. | `take`, `release`, `claim`, `unclaim` or `node` | who runs the carrier, or the node's address |

Each record has its number in the world's chain (`seq`), the world's day
(`day`, from 0 as `/world.json` counts), the minute of that day
(`minute`) and the wall clock in UTC (`at`). It says who made the
change: `holder`, `kind` (`person`, `model` or `autopilot`), `model`,
and `role`, which is `seat` for the seat's holder and the id of a role
for another holder. It has the `department`, and `detail`: the lever as
it was sent, or the decision with its options. It has the `result` that
the world answered, or `refused` with the reason.

A lever that sets a policy has the value before and after: the fares'
multiplier, the strategy of the scope, the plan in a line, the ladder of
brands, the award seats, the forecaster, the 2 policies for the
passengers of a cancelled flight, the policy for the later flights of a
passenger who does not come, the channels and the share of the fuel that
is hedged. A lever on a flight has the flight's state, as in
`UA117 ORD-DEN scheduled, leaves 1043` and `UA117 ORD-DEN cancelled`. A
lever that the world refuses is a record with the refusal. So is a
lever, a mode or an answer that a holder tried in another holder's
department. A request with a token that holds nothing leaves no record.

The autopilot's records are of 2 kinds. The first is each decision of a
held seat that took its default. The second is each lever of the
autopilot that sets a carrier's policy for the days to come: a fare
that a pricing desk files, a service that a carrier orders in answer to
a rival, the policy that an operations centre takes for forecast
weather in a world started with `-noc-autopilot`, and the counter-offer
to a union at 06:00. The autopilot's choices for each flight are not in
the audit: the announcement of a delay, a slot, a wait for passengers,
the recovery of a line. The tape has those. The operator's acts are not
in it either: the pace, a run, and an event added to the day.

```
GET /carrier/{XX}/audit?department=&holder=&kind=&act=&from=&to=&limit=   the records of 1 carrier
GET /audit.json?carrier=&...                                              the records of each carrier that the machine runs
GET /audit/check.json                                                     the check of the chain   X-Skyd-Secret
```

`from` and `to` are a day of the world, as `3`, a day and a time of it,
as `3:0615`, or a wall clock time, as `2026-12-25T10:00:00Z`. Both are
counted, and a day with no time in `to` is the whole day. The answer has
the last `limit` records that match, oldest first, 200 when not given
and 1,000 at the most, and `matched` counts them all. The pages are
`/audit/<code>`, among the airline's tabs, and `/audit` for each
carrier. The tool is `audit`. It counts the world's days from 1, as the
`world` tool does.

The records are 1 chain for the world. Each has the hash of the record
before it (`prev`) and its own (`hash`), which is the SHA-256 of the
record's JSON. A record that is changed, taken out, put in or moved
breaks the chain at that place. The check says the line of the file at
which the chain breaks, the number of the record there, and how many
records before it hold:

```sh
curl -s -H "X-Skyd-Secret: $KEY" localhost:8080/audit/check.json
go run ./cmd/skycheck -audit state.json.audit
```

The chain has no key. A person who can write the file can make a whole
new chain. Each answer of the audit's route has the number and the hash
of the last record under `head`: a reader who keeps that hash can see
later that the records up to it are the same.

A world with a state file (`-state`) keeps each record in a file beside
it, with `.audit` after its name, 1 JSON object on a line. A world that
starts again goes on with the chain. The file is never made shorter. A
world that was given no state file keeps the audit until it stops. The routes answer
from memory: the records of the day that the world flies and of the
closed days before it that `-keep-days` names, 2 when not given, and
200,000 records at the most.

Measured on 30,000 records of the 3 common kinds, a record takes 650
bytes in memory and 587 bytes in the file, and 8 microseconds to write.
The bound of 200,000 records is 130 MB. How many records a day has
depends on the holders and on the desks. A seat that uses 100 levers and
answers 200 decisions in a day writes 300 records, which is 195 kB. In
a world of 4 carriers and 1,501 flights, 1 filing in which the pricing
desks raised their fares wrote 170 records, and a day on which no fare
moved wrote 2 or 3: the counter-offers to the unions. Nobody has counted
the records of a day of the whole sky.

These are not done. A world on several machines has an audit on each
machine, of the carriers that the machine runs, and the audit of a
region is in memory only. `/carrier/{XX}/audit` is forwarded to the
machine that runs the carrier, and `/audit.json` answers for the machine
that is asked. The file has no bound of its own.

## The day as data

A carrier's day leaves the world in forms that other tools read. The
export has 6 sets, each as CSV and as JSON lines, for 1 carrier and 1
day:

```
GET /carrier/{XX}/export                          the sets, the forms and the days that the world has
GET /carrier/{XX}/export/{set}.{csv|jsonl}?day=   1 set of 1 day
```

| Set | Rows |
| --- | --- |
| `flights` | Each flight of the day, in the 109 columns of the on-time record of the US Bureau of Transportation Statistics. |
| `scorecard` | 1 row: the scorecard's counts, and its money in cents. `fares_cents` is the fares of the flights that left or were cancelled, and `other_revenue_cents` the rest of the revenue. |
| `costs` | 1 row for each cost line of the scorecard, in cents. They sum to `cost_cents`. |
| `bookings` | For each flight 1 row `by` `flight`, with its passengers, its seats and its fares in cents. Then 1 row for each class with its passengers, and 1 row for each brand with its passengers and the leg's part of their fares. |
| `decisions` | Each decision that a holder answered or that took its default: department, title, options, default, the option chosen, by whom and when. |
| `audit` | Each record of [the audit](#the-audit) of the carrier and the day, with the 2 hashes. |

Both requests need the token of the carrier's seat or of a role of it,
in `X-Seat-Token`. The operator's key, in `X-Skyd-Secret`, has the
export of each carrier. The airline's page has a button for each set
and form under *The day as data*: it sends the token in a header and
saves the file. The tool is `export`. It gives a model the address, the
columns, the count of rows and the first rows, and writes the whole
file under a name that the model gives, in the directory that
`skyagent -export-dir` names. A model with a shell reads the file from
the tools' own address: `skyagent -http` serves
`/export/<carrier>/<set>.<csv|jsonl>`. In a file the column `day`
counts from 0, and the tools count the world's days from 1.

`day` is a day of the world, from 0 as `/world.json` counts. With no
`day` the export is of the day that the world flies, as it stands at
that minute: a flight that has not left has no time of the day. A day that
has closed stays exportable. When a day closes, the world makes each
carrier's tables with the day's last scorecard, before it builds the
plan of the next day, and keeps them as compressed JSON lines. It keeps
the closed days that `-keep-days` names, 2 when not given, and none
with a number below 0. The decisions and the audit of a closed day come
from the audit's records, which the world keeps for the same days. A
day that the world has let go of answers 404. The tables of the closed
days are in memory only: a world that stops and starts again has none,
also a world that starts again overnight to fly a new service.

Measured on the recorded US day of 26 November, with United alone and
its 2,330 flights filled to 85 per cent
(`TestWhatAnExportTakesOnAWorld`):

| Set | Rows | CSV | JSON lines | Kept for a closed day |
| --- | --- | --- | --- | --- |
| `flights` | 2,330 | 564 kB | 5.2 MB | 358 kB |
| `bookings` | 32,380 | 1.9 MB | 6.7 MB | 338 kB |
| `scorecard` | 1 | 653 bytes | 738 bytes | 456 bytes |
| `costs` | 15 | 585 bytes | 1.2 kB | 332 bytes |

The 4 sets as CSV are 2.5 MB, and the world makes and writes them in
0.1 s: 2 runs took 0.08 s and 0.13 s. As JSON lines they are 11.9 MB. The closed day of United takes
0.7 MB of memory, which is 300 bytes for a flight, and the world makes
it in 0.3 s at midnight, while the clock is held. The world makes the
carriers' tables side by side. By those figures the 2 closed days of
that world's 5 carriers, 14,733 flights, take 9 MB. Nobody has measured
a larger world. The audit's records are counted apart: see
[the audit](#the-audit).

For a day in progress `score` is the carrier's own score, as its page
has it. For a closed day it is the score against the world, as the
carrier's book keeps it. The class rows of `bookings` are the
passengers who hold a seat in the carrier's own inventory, and the
brand rows are what the flight's booking window sold. The world keeps
the fares of a leg and not of a class, so a class row has no fares.

### The flights as the on-time record has them

The names and the order of the 109 columns are those of "Reporting
Carrier On-Time Performance (1987-present)". They were read on
transtats.bts.gov/Fields.asp?gnoyr_VQ=FGJ, which also says what each
column is, and in the first line of the record's file for November
2025. The world's file has no comma after the last column.

A flight that the schedule does not have on the day of the week has no
row in `flights` and no row in `bookings`: it is not a flight of the day,
and the scorecard does not count it. A cancelled flight has a row.

| Columns | What the world gives |
| --- | --- |
| `Year`, `Quarter`, `Month`, `DayofMonth`, `DayOfWeek`, `FlightDate` | The date of the scheduled departure at the origin, in the origin's time. The world's day is a day of UTC, so a flight that leaves Los Angeles at 02:00 UTC has the date before. Monday is 1. |
| `Reporting_Airline`, `IATA_CODE_Reporting_Airline` | The carrier's code. A flight that a regional carrier flies for the carrier has the carrier's own code and number. |
| `Tail_Number` | The aircraft that flies the flight, after any swap. |
| `Flight_Number_Reporting_Airline` | The number with no zeros before it. |
| `Origin`, `Dest`, `OriginCityName`, `DestCityName` | The airports' codes, and each city's name with no state. |
| `CRSDepTime`, `CRSArrTime`, `DepTime`, `ArrTime` | The scheduled time at the gate and the time on the day, in the local time of the airport, as HHMM. |
| `DepDelay`, `DepDelayMinutes`, `DepDel15`, `DepartureDelayGroups` and the 4 of the arrival | The delay in minutes. No flight of the world leaves before its time, so a delay is 0 or more. |
| `DepTimeBlk`, `ArrTimeBlk` | The hour of the scheduled time, as `2000-2059`. |
| `TaxiOut`, `WheelsOff`, `WheelsOn`, `TaxiIn` | The world's taxi times of the day. The wheels are off that long after the gate, and on that long before it. |
| `Cancelled`, `CancellationCode` | 1 and the code for a cancelled flight: A the carrier, B weather, C the National Aviation System. |
| `Diverted`, `DivAirportLandings`, `Div1Airport`, `DivDistance` | For a flight that lands at another airport: 1, 1, that airport, and the miles from it to the flight's own. Such a flight has no arrival columns, as in the record. |
| `CRSElapsedTime`, `ActualElapsedTime`, `AirTime` | Minutes from gate to gate by the schedule and on the day, and the minutes between the 2 taxi times. |
| `Flights`, `Distance`, `DistanceGroup` | 1, the great circle in miles, and its interval of 250 miles, from 1. |
| `CarrierDelay`, `WeatherDelay`, `NASDelay`, `SecurityDelay`, `LateAircraftDelay` | The causes of a flight that is at its gate 15 minutes late or more. They sum to `ArrDelay`. |

A flight that has not left has only the scheduled columns. A flight in
the air has no arrival columns. The world leaves 60 columns empty in
each row, because it does not have the fact:

- the 15 identifiers and names that the US Department of Transportation
  gives a carrier, an airport, a city market and a state:
  `DOT_ID_Reporting_Airline`, and for the origin and the destination
  `AirportID`, `AirportSeqID`, `CityMarketID`, `State`, `StateFips`,
  `StateName` and `Wac`
- the 3 columns of a return to the gate: `FirstDepTime`,
  `TotalAddGTime` and `LongestAddGTime`
- what a diverted flight did after it landed: `DivReachedDest`,
  `DivActualElapsedTime`, `DivArrDelay`, the 7 other columns of
  `Div1`, and the 32 columns of `Div2` to `Div5`

These rules are the record's. 14 CFR 234.4 was read at
law.cornell.edu/cfr/text/14/234.4.

- Paragraph (h) has the codes of a cancellation: A for the air carrier,
  B for extreme weather, C for the National Aviation System and D for
  security. The world has no cancellation for security.
- Paragraph (i) has the 5 causes of a delay. The air carrier's are
  circumstances within its control. The National Aviation System's are
  weather that is not extreme, airport operations, heavy traffic volume
  and air traffic control. A late arriving aircraft is the late
  aircraft of the flight before.
- Paragraph (j) has a carrier code a delay only when the arrival delay
  is 15 minutes or more.

These rules are the world's own. No page was read for them.

- The causes of a flight are the parts of its delay in the day's plan,
  made to sum to the arrival delay in proportion. The carrier's cause
  is the flight's own delay and its wait for a crew. The National
  Aviation System's is a slot or a program of flow management, the
  queue for the runway, de-icing, a night rule, the wait for a gate and
  a route around an airspace. The late aircraft's is the part that the
  inbound aircraft brought. A delay with no part named is the
  carrier's.
- The world's weather delays a flight through a regulation, a runway's
  rate or de-icing. So `WeatherDelay` is 0 for each flight that the
  world delays itself, and `SecurityDelay` is 0.
- A flight of a recorded day that the world flew with the record's own
  delays has the record's own 5 causes.
- Paragraph (j) also has a carrier report a cause only from 5 minutes.
  The world gives each cause, also one of 1 minute.
- `DepartureDelayGroups` and `ArrivalDelayGroups` are the delay divided
  by 15 and rounded down, from -2 to 12. The page says that the
  intervals are of 15 minutes, from under -15 to over 180.
- A time block is the hour of the scheduled time. The page says that
  the blocks are hourly. The record can have another block for the
  hours before 06:00.
- `DistanceGroup` has no last interval. The page says that the
  intervals are of 250 miles.
- `DayOfWeek` counts from Monday. The page does not say which day is 1.
  The date and the day of the week in the first row of the record's
  file agree with Monday as 1.

## Sources of difficulty

- The world does not wait for a decision. Decisions have wall-clock deadlines.
  The default deadline is 45 seconds, set by `-decision-window` on `skyd`. At
  warp 6, 45 seconds is 4.5 minutes of the day.
- The autopilot is competent. It announces delays, substitutes aircraft,
  rushes bags and takes its slots. Its scorecard is the baseline. A seat that
  only answers the decisions it receives can at best match the autopilot.
- Every action has a cost. Holding a delay announcement saves nothing and
  strands connections. Cancelling clears a crew problem, but the carrier pays
  for every passenger. Reserves are cheap on a full flight and expensive on
  an empty one. A fare multiplier moves demand that the seat cannot see
  directly.
- The weather is the same for every carrier, and the Network Manager treats
  every carrier the same. A regulation over your hub gives slots to every
  arrival on a first-come, first-served basis.
- A program of the command centre of the United States gives a carrier its
  slots by its schedule, and the carrier chooses which of its flights uses
  each. The autopilot makes no exchange. A seat can count the passengers
  that are booked and their connections, and exchange 2 slots. The world
  refuses an exchange for which the plan would cancel a flight or call a
  reserve crew.
- Every lever sends a message that another system consumes. An announced
  retime becomes a TK on every sold segment in 3 distribution systems. Each
  distribution system then queues a task that an agent must work.

## A run

A world flies its day again and again. A run marks a stretch of those
days: it has a name, a length, a pace, the time a seat has to answer,
a way to score it, and events planned for a day and an hour. The Runs
page (`/runs`) starts one, holds the clock, stops it, and lists the runs
before it with their standings. Starting and stopping a run, the pace
and a planned event need the operator's key, which is the world's link
secret. A world that was given none writes its key in its log.

```
GET  /runs.json      the run in progress with its standings, and the runs before it
GET  /run/{id}       one run
POST /run/start      {"name", "days", "warp", "decision_window_seconds", "scoring", "events"}   X-Skyd-Secret
POST /run/stop                                                                                  X-Skyd-Secret
POST /run/event      {"day", "at", "kind", "airport" | "carrier" | "flight", "duration", "factor", "rate"}   X-Skyd-Secret
```

**The schedule** of a run is the world's own: the day of its manifest,
flown once for each day of the run. The calendar moves. The price of
fuel follows the record, the crews carry their hours from day to day,
orders come due, and each airline's revenue management learns from each
day. Each day's travellers are a new draw of the same market. There is
no season. A flight flies on its days of the week, and a run does not
say which days of the week it had
([known-defects.md](known-defects.md#open-the-day-and-its-clock)).
`-day MM-DD` names the day, so that a
world has the same draws each time it starts.

**A year** is a run of 365 days. At 600 times real time a day is 2.4
minutes, so the days of a year are 15 hours. Each day's bookings are
written before it with the clock stopped, and that time is on top: about
10 seconds a day for a world of 6 carriers. To see
what a revenue management strategy does over 30 days in seconds, use
the trial of the [revenue management desk](revenue-management.md).

**An event** is weather at an airport, a ground stop, a closure, a
sick-out at a carrier or an aircraft gone technical. It is planned for
a day of the run and an hour. Each day's events are added to the day at
its start, so each operations centre sees them as a forecast.

**The scoring** is 1 of 4:

- `score`: the lobby's score, the mean of the run's days. It counts
  where an airline started.
- `profit`: the profit of the run's days. A large airline makes more.
- `margin`: that profit over the revenue.
- `against autopilot`: the run's margin less the margin of the
  airline's own days on autopilot before the run, at most 7 of them. It
  takes out where the airline started, so 2 seats on airlines of
  different size compare. The world must fly a day on autopilot before
  the run for an airline to have a baseline.

Profit and margin are of whole days. Until a day of the run has closed,
the standings have the day's score so far. The standings list the seats
first and then the airlines on autopilot, which are the bar. When a run
ends, the world takes up the pace and the time to answer that it had,
and the run is kept with its standings.

## A multiplayer world

**Many seats, one world** works today. Any number of people or agents take
any number of carriers on the same world. The leaderboard compares them with
each other and with the autopilot.

**Bring your own jetway** is the next step. It keeps jetway usable outside
the simulation. A carrier in the world is a jetway node with the schedule
and addresses of the world. The switch does not depend on where that node
runs. The two switches identify a link by its hello and route by teletype
address. The `link_dial` egress (v0.1.69) is a node that holds a circuit
open to a switch anywhere on the internet. The steps are:

1. `skyd -external BA` boots the world without the tenant of BA. The
   addresses of BA stay in the routing table of the switch. The distribution
   systems sell into them as before.
2. `GET /carrier/BA/pack` gives the operator the start pack of BA, with
   the operator's key in `X-Skyd-Secret`. The operator gives the pack to
   the person who runs BA. For a carrier that a seat claimed, the answer
   to the claim is the pack, and the seat's token reads it again. The pack
   contains the jetway configuration, the schedule of BA as a Standard
   Schedules Information Manual (SSIM) file (`worldc -ssim`), and the tariff
   for its markets. The configuration contains the identity and the teletype
   and Aeronautical Fixed Telecommunication Network (AFTN) addresses. It also
   contains the address of the switch, a link token, and the distribution
   systems as peers.
3. The player runs `jetwayd` with that configuration on their own machine.
   Their node dials the switch. The booking traffic of the world arrives on
   their socket, and their inventory answers it. Their DCS sends the
   passenger name list (PNL). The sortation and towers of the world answer
   them. The scorecard reads their side from the settlement and from the
   messages that the switch saw. A Billing and Settlement Plan (BSP) and a
   network see only those sources.
4. In hard mode, the systems of the player drive the ground handling of the
   world for an external carrier. If the player misses a PNL, the airport
   never opens the flight. The messages must be correct.

**Worlds joined to worlds** works. It makes 1 network from 2 `skyd`
instances, each with its own carriers, distribution systems, switch and day.
The command for the second instance names the address of the first:

```sh
skyd -world eu.json  -world-name europe  -console :8080 -public-url http://eu.example:8080 -link-port 7000
skyd -world am.json  -world-name americas -world-code 1Z -world-city MIA -console :8081 -public-url http://am.example:8081 -link-port 7100 -peer-world http://eu.example:8080
```

The handshake (`POST /federation/world`) carries what each side needs. It
carries the designator and address of the switch, a token for the trunk,
and the address that the globe watches. It also carries the carriers and
distribution systems of the side, and the location of its manifest. Each
side adds the switch of the other side as a trunk. One side accepts the
trunk and the other side dials it. jetway v0.1.90 dials a link that was
added while it runs.

Each side then routes the carriers and distribution systems of the other
side down the trunk, and fetches the manifest of the other side. Its own
distribution systems then sell the flights of the other side, and it prices
those markets. It also instructs its carriers to copy their movements to the
globe of the other side. The traffic over the trunk is Type B and EDIFACT,
the same as within a single world.

The worlds must differ in 3 things, because the network uses them as
addresses. These are the designators of the carriers, the codes of the
switches (`-world-code`), and the cities of the distribution systems
(`-world-city`). The world refuses a join where the designators overlap. A
test with 2 compiled worlds in 1 process covers this path. The trunk comes up
in both directions. A seat that the distribution system of each world sells
on a carrier of the other world lands in the book of that carrier.

The hosted demo and its mirror world are not running at present. In
September 2026 the mirror world was a second world that trunked to the
demo at boot. It had the same data as the demo, with
every carrier renamed by `worldc -mirror Q`. The renamed designators collide
with no other carrier. Its carriers appeared in the demo lobby under *mirror*.
The distribution systems of the demo sold its flights over the trunk, and
its aircraft flew on the demo globe. The release gate boots a small mirror
beside the small world and waits for the join.

In that design, each region is a continent, and different people operate
the regions. Anyone who connects a node takes part.

Steps 1 to 3 work, and they worked on the hosted demo in September 2026.
There are 2 ways to start:

- **Claim a running carrier.** Take the seat, then send
  `POST /carrier/BA/claim` with the seat token. The world severs the tenant
  of BA from the switch. Every switch then demands the link token of the
  claim on the hello. The token is new for each claim, and it holds until
  the carrier is given back. jetway v0.1.87 sets the token at runtime and cuts the old link. The
  response is the start pack. It contains the jetway configuration as YAML for
  `jetwayd -config`, the token and the switch address. It also contains the
  schedule of BA as an SSIM file, and the notes. `POST /carrier/BA/unclaim`
  returns the carrier to the world.
- **Boot without the carrier.** `skyd -external BA` never boots the tenant
  of BA.

A world whose switches listen on the internet takes a node from any
place. The switches of the hosted demo did, on ports 7000 and 7001, until
the demo was stopped. The pack names the
switch that homes your carrier. The token of a claim is in the state file
(`-state`), and survives a restart with it. The token of a carrier that
the world starts without is made from the link secret, and survives a
restart of a world that is given its secret (`SKYD_LINK_SECRET`). The token check in jetway v0.1.86 refuses a
node that names a carrier without its token, before any message.

Your node is a carrier as well as a gateway. The `ops:` block of the pack
(jetway v0.1.88, `pkg/ops`) gives it an operations desk. The desk reads the
schedule from the SSIM file beside the configuration. The DCS at your
stations opens flights from your own name lists. The datalink provider of
the world sends out-off-on-in (OOOI) reports from the aircraft. The desk
converts them into the movement messages (MVT) that the globe draws. It
files the messages from the towers and the Network Manager against the
callsign.

The world runs the network side of your day: the slot 2 hours before
departure, the datalink reports, and the towers. You run the carrier side
from the console or the API of the node. This side includes sending the
PNL, checking in, closing the door, and announcing your own cancellations.

`internal/sim/byo_test.go` tests the whole path end to end. A jetway node
built only from the YAML of the pack dials the switch of the small world and
comes up as the carrier. A seat that the distribution system of the world
sells on one of its flights lands in the book of the node. When the datalink
of the world reports the departure, the MVT of the node reaches the
distribution system.

The book of a claimed carrier is on your node. Its scorecard therefore reads
the sales of the distribution systems on its legs: money and passengers,
from their ledgers, federated by the core.

The carriers of joined worlds appear on the leaderboards of each other,
labelled with their world. The world that runs a carrier answers the
a seat's requests for it. A join made at a federated core reaches its
peers. The machines of the distribution systems take the carriers and
flights of the other world to sell. The tenants of the regions copy their
movements to the globe of the other world.

If you prefer to watch rather than work the counter, tell the world where
your node answers. Send `POST /carrier/BA/node {"url": "http://your-node:8080"}`
with the seat token. The URL must be reachable from the internet. The world
does not fetch from its own network at the request of a stranger. It
refuses loopback addresses, private ranges and the `.internal` names of
Fly. A world started with `-allow-private-peers`, as in a test on 1
machine, allows them.

The world then keeps the ground handling hours of your carrier, as it does for
its own tenants. It requests the name list from the desk of your node 3 hours
before each departure (`POST /api/ops/flight/BA0117/26NOV/LHR/pnl`, jetway
v0.1.93). It requests the rest 45 minutes before departure (`.../run`). The
rest is every passenger accepted with a bag, the counter closed and the cabin
boarded. It ends with the door closed with the load, and the closure messages
sent. Send `{"url": ""}` to clear the URL. You then run the hours again.

None of this is a new protocol. jetway does the same work as before, over
the internet.

## Bring your own jetway

The hosted demo is not running at present. Run this against a world that
the internet reaches, with the seat token from `/ops/`:

```sh
curl -s -X POST -H "X-Seat-Token: $TOKEN" http://your-world:8080/carrier/BA/claim | jq -r .config_yaml > ba.yaml
go run github.com/adamf/jetway/cmd/jetwayd@latest -config ba.yaml     # or `skyagent`'s claim tool
```

For a local run, add `-allow-private-peers`, because your node is on
loopback:

```sh
go run ./cmd/skyd -world /tmp/world.json -external BA -link-secret dev -allow-private-peers -console :8080 &
curl -s -H "X-Skyd-Secret: dev" localhost:8080/carrier/BA/pack | jq -r .config_yaml > ba.yaml
cd ../jetway && go run ./cmd/jetwayd -config ../wholesky/ba.yaml
```

Your node dials the switch of the world as BA. The sells of the distribution
systems for the flights of BA land on your socket, and your inventory
answers them.

## A local world

```sh
go run ./cmd/worldc -countries "United Kingdom,France" -carriers 6 -o /tmp/world.json
go run ./cmd/skyd -world /tmp/world.json -warp 12 -console :8080
open http://localhost:8080/ops/
# or, as an agent:
go run ./cmd/skyagent -world http://localhost:8080
```

Take a carrier, set ops and crew to manual, and watch the inbox when the
afternoon banks meet the weather.

## Recordings

The simulator records every run from take to release. The recording
contains each decision that the simulator sent, and each answer of the seat
with its time. It also contains each lever that the seat used, the changes
to the scorecard, and the notes of the seat. Every line carries the
simulation clock.

While a seat is held, `/replay/BA` plays the run so far. When the seat is
released, the world keeps the run, and `/replay/<id>` plays it permanently.
The lobby links the last run of each seat, and `/recordings.json` lists all
runs.

The seat writes its notes with `POST /carrier/BA/note {"text": "..."}`
and the seat token. `skyagent` exposes this as the `note` tool and instructs
the agent to narrate. A replay of the day of an agent therefore shows the
reasoning of the agent beside the tape. `skyagent -record run.jsonl` also
keeps every call and answer locally. A replay page also accepts `?src=`, and
a recording copied to a static site plays there without the world.

## Recording an agent's day

The commands below made the run on the site (wholesky.io/replay). Use the
same commands for any run:

```sh
go run ./cmd/worldc -countries "United Kingdom,Ireland,Spain,Portugal,France" -carriers 8 -o west.json
go run ./cmd/skyd -world west.json -carriers 0 -warp 60 -fill 0.8 -demand 300 \
    -link-secret demo -allow-private-peers -state ./state.json -console 127.0.0.1:8095
# the books take a few minutes to fill; hold the clock meanwhile, then let it go
curl -X POST -H "X-Skyd-Secret: demo" -d '{"warp":0}'  localhost:8095/eye/time
curl -X POST -H "X-Skyd-Secret: demo" -d '{"warp":60}' localhost:8095/eye/time
# the agent: Claude Code in print mode with skyagent as its MCP server
claude -p "$(cat prompt.md)" --mcp-config mcp.json --strict-mcp-config \
    --allowedTools mcp__wholesky__lobby,mcp__wholesky__take_seat,mcp__wholesky__inbox,mcp__wholesky__decide,mcp__wholesky__note,... \
    --output-format stream-json --verbose --max-turns 320
```

`mcp.json` points `skyagent -world http://127.0.0.1:8095 -record run.jsonl`
at the world. The prompt instructs the agent to take a carrier and set every
department to manual. It also instructs the agent to answer the inbox until
the clock passes 23:00, narrate with `note`, and release the seat. After the
release, the run is on the disk of the core, and `/replay/<id>` plays it.
`curl /recording/<id>.json` returns the file that the copy on the site was
made from.

`asciinema rec --headless` around the `claude` command records the side of
the agent. `docs/replay/terminal.html` plays that recording.
`docs/replay/day.html` plays the terminal and the replay together.

The world ran at 1 simulation hour per minute from the second that the
terminal recording began. Each second of the terminal is therefore 1 minute
of the day. `?t=SECONDS` renders 1 still frame. Headless Chrome rendered
these stills frame by frame to make the video.

## Access control

Anyone can read the lobby, the operations centre, the sky and the console
of every carrier. Every change needs a credential. A change to a carrier
needs its seat token. The control plane between machines and the controls
of the operator need the link secret. The controls of the operator are the
clock and the cutting of a circuit. A link on 7000/7001 needs a token that
is configured on the switch.

The consoles of the carriers at `/node/XX/` are read-only for everyone
except the seat holder. When you take a carrier, you can book, cancel and
board from its console, as the airline. The threat model, the audit that
shaped it and the decisions still open are in [security.md](security.md).

### Where a browser keeps a token

A browser keeps the seat token of a carrier in its storage for the
world's site, under `seat:XX`. It keeps the operator's key under `opkey`
when a person types it on the page of the runs, the sky, the systems or
the audit. It keeps the name that a person gave under `holder`. No token
is in an address. A page sends a token in the header `X-Seat-Token` or
`X-Skyd-Secret`. A script that runs in a page of the world's site can
read this storage. The pages and the headers below stop a script from
the data. Give a seat token to a model with `SKYAGENT_TOKEN`, and not in
a link.

### The headers of each answer

Each page of a world has a `Content-Security-Policy` with a nonce. The
nonce is new for each answer, and each script and style element of the
page has it. The browser runs those script elements and no other script.
It runs no script in an attribute and no `javascript:` address. It loads
nothing from another site, and no site frames the page. The policy
allows a style attribute, because the pages set many and a style
attribute runs no script.

Each answer that is not a page has the policy `default-src 'none'` with
`sandbox`. A browser that opens such an answer as a document loads
nothing for it, and the document has no origin and no storage. A page
that asks for the answer with `fetch` gets it as before. Each answer has
`X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.

The answer of a joined world for 1 of its carriers goes out under these
same headers. The world sends it as JSON, as lines of JSON, as a file of
data, as plain text or as a tape. It answers 502 for each other type and
for a redirect.

An operator who puts a proxy or a cache before a world must know 3
things.

- Keep the headers of an answer with its body. A page from a cache with
  the policy of another answer runs no script.
- Do not add a script element to a page. It has not the nonce, and the
  browser does not run it.
- Do not put a policy of your own over the world's. A policy with
  `unsafe-inline` takes the wall away.

A page of your own on the world's site puts each value of the data into
its markup through `esc` of `ui.SafeJS`. Give the page the test that the
world's pages have: `uitest.Guard` in `internal/ui/uitest`. The guard
reads the script. It follows the plus signs, `map` and `join`, the
page's own functions and the variables that hold HTML. It does not know
that a field of the data holds a number, and a number passes through
`esc` too. It does not see a value that comes through a second name for
a list, or an escape function that is wrong.
