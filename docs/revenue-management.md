# Revenue management

Each carrier in a world has a revenue management system. It forecasts
each flight from the flight's own booking record, sets a limit for each
booking class, and sets how many bookings to take over the seats. It
keeps a record of each whole trip, and a network programme prices each
leg from those records. An autopilot runs it. This page describes how a
person or a model takes it over: what the desk shows, what the levers
do, how to give it a plan of your own, and how to try a change before
you make it. It also says what the model is taken from, and where it
differs from the system of an airline.

![United's desk, with a trial of 7 days with no overbooking](the-rm-desk.jpg)

## An hour as United's analyst

Start a world that sells booking windows. `-fill` is the load that the
flights have at 00:00, and `-day` names the day, so that the same
travellers come each time you start it.

```sh
go run ./cmd/skyd -world thanksgiving.json -carriers 5 -gds 3 \
    -fill 0.85 -warp 30 -day 11-26 -console 127.0.0.1:8090
```

This is the recorded US day of 26 November 2025 with its 5 largest
carriers: 14,733 flights. The world first sells 21 days of booking
windows that nobody flies, so that each flight and each trip has a
record. It then writes the day's passengers. The clock waits for both:
about 2 minutes and a quarter on the machine that measured it.

1. **Open the desk.** `http://127.0.0.1:8090/rm/UA`. The top row is what
   the booking windows of today's flights did: the bookings, the fares,
   the passengers who are expected not to come, and the denied
   boardings and empty seats that the limits are expected to give.
2. **Read a flight.** Type `ORD DEN` in the search box and click a
   flight. Each class has its fare, what a seat sold in it is worth,
   its limit, the optimiser's limit, its bookings, and how many more it
   may take. The chart is the cabin's bookings as they built up over 63
   days, against the average of the flight's record. The table under it
   has each time frame: what was booked in each class, and which
   classes were not on sale.
3. **Read who is on it.** Under the cabins, *Who is on the flight* has
   the flight's passengers by whole trip: the trip over the leg alone,
   each trip that goes on over a second flight, and each that came in
   on one. Each trip has what a departure books by the record, what
   this departure's window sold, the forecast, and what a passenger
   pays for the whole trip. The line above the table is the price of a
   seat on the leg in each time frame, from the network programme.
4. **Try a strategy.** In the strategy form set overbook to 0 and press
   *try it*. The desk sells the next 7 days' booking windows twice, to
   the same travellers, with the plan in force and without overbooking.
   It shows a day's average under each. A trial changes nothing and
   needs no seat.
5. **Try a narrower one.** Click a market in the markets table. The form
   takes its 2 airports, and the market's trips come up under the
   table. Set protect to 1.3, or the lowest class sold to Q, and try
   it. The result has the market's flights apart from the carrier's
   total. A closed class changes what the forecaster learns. Choose *7
   days learned* beside the trial's days and try it again: each arm
   then first sells 7 days under its own plan and learns from them.
6. **Try a plan of your own.** Under *A plan of your own*, press *an
   example* and then *try the plan*. The result has each scope that the
   plan names apart. Write `{"network": false}` in the box under it to
   try your plan against each leg sold by its own classes.
7. **Take the seat and set it.** On the Airline tab type a name and take
   the seat. Back on the desk, *set it* and *set the plan* are now
   live. The day's own selling follows the protection and the lowest
   class at once. The bookings that a cabin may hold are set when its
   booking window is sold: the overbooking, and the main cabin seats
   sold on the empty seats in front, begin at the next midnight. The
   lever's answer says which.
8. **Watch the next day.** At 30 times real time a day is 48 minutes. At
   midnight the clock stops, the new day's windows are sold under your
   plan, and the top row has their result. The Airline tab has the
   scorecard, and `GET /carrier/UA/finance` has each closed day.
9. **Hold a limit by hand.** On a flight that has not left, type a
   number beside a class and press *hold*. The class and the classes
   below it may then hold that many bookings and no more. *Hold the
   cabin* sets the bookings the cabin may take: over its seats is
   overbooking by hand. A hold is for that departure and ends with the
   day.

A model does the same with tools. `rm` is the desk, `rm_flight` is a
departure, `rm_trips` is the whole trips of a flight or of a market,
`rm_whatif` is a trial, and `act` has the levers. See
[run-a-carrier.md](run-a-carrier.md) for how to give a model the tools.

## What the desk shows

| On the desk | What it is |
| --- | --- |
| limit of a class | Its authorisation: the bookings the class and every class below it may hold. The classes nest. A class may take the least of what it and each class above it has left. |
| optimiser | The limit before a hold. |
| may take | The bookings the class may still take now. |
| worth | What a seat sold in the class is worth to the carrier: its marginal revenue, from the record. A class that mostly takes passengers who would have paid more is worth less than its fare. |
| to come | The bookings that the forecaster still expects in the class today. |
| limit of a cabin | Its authorised capacity: the bookings it may hold, at or over its seats. |
| next seat | The bid price: what a request must be worth to be sold. It is the analyst's where a rule of the plan sets one. If not, the network programme sets it for the legs it reaches. For the others it is the worth of the lowest class on sale. |
| the booked who come | The cabin's show-up rate from its record of who came, and how much it moves from one departure to the next. |
| time frame | One of the 16 parts of the booking window. They begin 63, 56, 49, 42, 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1 and 0 days before departure. |
| trip | A whole trip of the carrier's passengers: over 1 leg, or over 2 legs through the airport where the first lands. |
| record of a trip | The passengers that a departure booked on the trip, as the record weighs its departures. |
| forecast of a trip | The demand of the whole booking window with every class on sale that is worth having on sale. It is more than the record where a class was closed. |
| worth of a trip | What a passenger of the forecast pays for the whole trip. *To this leg* is that amount less the price of a seat on the trip's other leg. |
| price of a seat by frame | What the network programme priced the leg at in each time frame when the day was filled. |
| loyalty | The carrier's frequent flyer programme, in a world with programmes. `award_seats` is the per cent of each main cabin that is open to awards. `found` is the share of their award wishes that the members remember as met, from 0 to 1. `today` has the members booked by tier, the miles earned and what they are in the accounts, the seats booked with awards and what their miles are in the accounts, the members who wanted an award and those who found no award seat, the members whom the programme brought, the fare value of the members' own travel, the partners' cash with its part that is revenue of the day and its part that is a liability, and the upgrades. `words` says what the programme earns and costs. [business.md](business.md) describes the programme. |
| groups | The groups of 10 or more that asked for seats, in a world where groups ask. `today` has the day's totals. `requests` has today's groups and `tomorrow` the groups that ask for tomorrow's flights. Each has its size, its quote for each seat, what the desk knows of the flight, the passengers that the group displaces, the least that it must pay (`min_fare`), what a counter-offer asks (`counter_price`), the default answer and the answer. A request of tomorrow with no answer is an open decision. [business.md](business.md) describes the groups. |
| brands | The ladder of brands that the carrier sells each cabin as. Each brand has its step, its classes, what its price includes, the seats that today's booking windows sold in it, their fares, and its share of the seats sold in a brand. [business.md](business.md) describes the brands. |
| cabins | The cabins of an aircraft, from the front: `F` first, `C` business, `W` premium economy and `Y` the main cabin. Each has its own seats, limit, classes, record and price of the next seat. `window.cabins` has what today's booking windows did in each: the seats, the limit, the passengers booked, their fares, the passengers whom the airport seats in front (`up`) or behind (`down`) or denies because the cabin has no seat, and the seats sold in the cabin before the day to passengers of the cabin behind (`upgrades`, `upgrade_cents`). [business.md](business.md#cabins) describes the cabins. |
| upgrades | The carrier's offer of a seat in the next cabin in front. `offer` has `price` and `check_in`, which are shares of the difference between the lowest fares of the 2 cabins, `days` before departure, `keep` and `first`. `default` says that the seat set none. `today` has the seats sold and what they paid, the seats given to members, and the passengers moved up and down for want of a seat, on the flights that have left. [business.md](business.md#upgrades) describes the offer. |
| strategy of a cabin | A flight's page has the flight's own strategy at the top (`strategy`, `words`), and each cabin has the strategy under which it is sold (`strategy` and `words` of the cabin): the flight's as it stands for the cabin, with each strategy for that cabin over it. `sources` has each scope that reaches the flight, the widest first, and then each scope for 1 cabin. The desk's list of strategies names a scope for 1 cabin with the cabin, as "flight 167 from LHR, business". The row of a flight has the flight's strategy and then each cabin that has one of its own. |
| oversold | What the airports do with a passenger whose cabin has no seat: `up then down`, `up` or `stay`. [business.md](business.md#an-oversold-cabin) describes it. |

## The levers

Each is a kind of `POST /carrier/{XX}/act`, and a form on the desk or on
the Airline tab.

| Lever | Effect |
| --- | --- |
| `authorize` (`flight`, `board`, `class`, `count`) | Holds a class's limit on a departure at `count` bookings. The ladder stays nested around the hold: a class below may take no more, and a class above no less. |
| `capacity` (`flight`, `board`, `count`, `class` for the cabin) | Holds the bookings a cabin may take on a departure. No more than a fifth over its seats. |
| `class` (`flight`, `board`, `class`, `status`) | Closes a class on a departure, or gives it back. |
| `lift` (`flight`, `board`) | Takes every hold off a departure. |
| `strategy` (`protect`, `overbook`, `floor`, `overflow`, a scope, and `class` for 1 cabin) | Leans on what each flight's record sets, until it is changed. `protect` multiplies the seats held back from each class for the higher fares still to come: 1 is the record's, 0 sells to whoever comes first, 1.5 holds back half as many again. `overbook` multiplies the bookings taken over the seats: 0 is none, 1 is what the record of who came sets. It also makes a carrier that does not overbook do so. `floor` is the lowest class sold. The scope is a flight (`flight`, `board`), a market in both directions (`from`, `to`), or every flight. The narrowest scope stands, field by field. `class` names 1 cabin (F, C, W or Y), and a strategy for a cabin stands over each strategy with no cabin. `overbook` with no cabin is of the main cabin. With `class` C, W or F it overbooks that cabin by its own record of who came. `overflow` is the share, from 0 to 1, of the seats that the records expect empty in the cabins in front that the main cabin may sell over its own limit in the last 7 days. `status: clear` takes a scope's strategy away. |
| `plan` (`plan`, or `status: clear`) | Puts a whole plan in force, in place of the plan before it. See the next section. |
| `awards` (`count`, or `status: closed`, or `status: clear`) | Sets the share of each main cabin that a member can book with miles. `count` is the per cent, from 1 to 30. `status: closed` opens no award seat. `status: clear` puts the default of 8 back. The answer says how many seats in 100 are open now, and what the members remember. Fewer award seats sell more fares on the first day. On the days after, the members remember fewer award seats: the programme brings fewer members, and the partners buy fewer miles. |
| `brand` (`unit`, `step`, `class` for the cabin, or `status: clear`) | Sets the step of 1 brand of the ladder. `unit` is the brand's code. `step` is the brand's price over the fare of the class as filed, as a share of the market's lowest regular fare: -0.2 is a fifth of that fare under. The cabin is the main cabin when `class` is not given. `status: clear` puts the default ladder of the carrier's kind back. The answer has the whole ladder as it is now. |
| `upgrades` (`price`, `before`, `check_in`, `keep`, `first`, or `status: clear`) | Sets the offer of a seat in the next cabin in front. `price` is the price before the day and `check_in` the price when check-in closes, each as a share of the difference between the lowest fares of the 2 cabins, from 0 to 1.5. 0 makes no offer. `before` is the days before departure of the offer, from 0 to 30. `keep` is the seats of each cabin that the offer leaves. `first` is who has a free seat first at the airport: `paid` or `standing`. A field that is not given stays as it is. A cabin sells at check-in the seats that it has free over the bookings that its forecast still expects today and over `keep`. `status: clear` puts the default back: 0.5 at 2 days, 0.5 at check-in, paid first. The answer has the offer as it is now. |
| `oversold` (`status`) | Sets what the airports do with a passenger whose cabin has no seat: `up then down` (the default), `up` (no passenger is moved down) or `stay` (no passenger is moved). `clear` puts the default back. The answer has the policy as it is now. |
| `forecaster` (`policy`) | How the carrier reads its records: `fare adjusted`, `unconstrained` or `sales as demand`. |
| `fares` (`multiplier`, and a market) | Multiplies the fares that the carrier files. This is pricing, and the other carriers' desks answer it. |

`POST /carrier/{XX}/rm/whatif` is the trial. It takes a strategy and a
scope as the `strategy` lever does, or a `plan`, and `days`, from 1 to
30. `learn` is the days that each arm learns from first, from 0 to 30.
With `brand` and `step` it tries the ladder in force with that brand at
another step, on every flight. `cabin` is the brand's cabin. With `protect`, `overbook` or `floor` and no brand, `cabin` is the 1 cabin that the strategy is for, and `overflow` tries a main cabin that sells on the empty seats in front. A `plan` has `cabins` (the strategies for 1 cabin, by a scope, an at sign and the cabin, as `@C`, `DEN-ORD@W` or `117/ORD@Y`), `upgrades` (an offer) and `oversold` (a policy), so a trial with `plan` and `against` compares 2 policies for the cabins in front. Each arm has `cabins`, with the figures of a day for each cabin. Each arm
of a trial has the seats and the fares that it sold in each brand.
`GET /carrier/{XX}/rm/trips` gives the whole trips of a flight
(`flight`, `board`) or of a market (`from`, `to`).

## A plan of your own

A strategy leans on the optimiser. A plan can also hold rules, each with
numbers of your own, as a forecast or an optimiser of your own gives
them. A plan is 1 JSON object:

```json
{
  "name": "more for the late fares at Denver",
  "all": {"overbook": 0.8},
  "forecaster": "fare adjusted",
  "network": true,
  "rules": [
    {"from": "ORD", "to": "DEN", "days_to": 8, "floor": "Q"},
    {"from": "ORD", "to": "DEN", "days_from": 7,
     "demand": {"Y": 1.3, "B": 1.3}},
    {"flight": "UA0117", "board": "ORD",
     "limits": {"M": 60, "Q": 25, "V": 0}, "cabin_limit": 172},
    {"flight": "UA0117", "board": "ORD", "days_from": 3,
     "bid_price": 21000}
  ]
}
```

| Field | What it is |
| --- | --- |
| `name` | Your name for the plan. |
| `all`, `markets`, `flights` | Strategies, as the `strategy` lever sets them: for every flight, by market (`DEN-ORD`) and by flight (`117/ORD`). |
| `forecaster` | As the `forecaster` lever. |
| `network` | `false` has each leg sold by its own classes, with no network programme. |
| `rules` | The rules, 50,000 at most. |
| `awards` | The per cent of each main cabin that is open to the awards of the frequent flyer programme, from 0 to 30. Without `awards` it is the default of 8. A trial of a plan with other award seats shows what the members do over the days of the trial, so measure 5 days or more. |
| `brands` | The ladder of brands, by cabin (`Y`, `C`, `F`). Each brand has a `code`, a `step`, and optionally `name`, `classes`, `refund` (`yes` or `no`), `changes` (`free` or `none`), `no_seat`, `bags` (0 to 3 in the price), `priority` and `miles`. A cabin has 5 brands at most, in the order of their steps, and 1 of them has step 0 on each class. `{}` sells each class at its fare as filed. Without `brands` the ladder is the default of the carrier's kind. |

Each rule has a scope, a part of the booking window, and what it sets.

| In a rule | What it is |
| --- | --- |
| `flight`, `board` | The rule is for 1 flight. |
| `from`, `to` | The rule is for a market, in both directions. With no scope the rule is for every flight. |
| `days_from`, `days_to` | The rule is in force from `days_from` days before departure to `days_to` days before, both counted. It is in force in each time frame that begins in those days. Without them it is in force for the whole window. |
| `limits` | By class, the bookings that the class and every class below it may hold on a departure. A class below may then hold no more, and a class above no fewer. Where a limit decides, the optimiser does not. |
| `cabin_limit` | The bookings the main cabin may take: over its seats is overbooking, and under them holds seats back. No more than a fifth over the seats. |
| `floor` | The lowest class sold. |
| `bid_price` | The least a seat on the leg is sold for, in cents. A trip over 2 legs must pay the 2 prices together. On a leg with such a price, a class whose fare is under it is not sold. |
| `demand` | Multiplies the forecast, by class, or every class under `*`. The optimiser then holds back more or less for the higher fares, and the network programme prices the legs from the changed forecast. A trip over 2 legs takes the mean of its 2 legs' multipliers. |

Of 2 rules that set the same thing for a flight, the rule of the
narrower scope stands: a flight's over a market's, and a market's over
the carrier's. Of 2 rules of one scope the later in the list stands. A
rule changes only what it sets.

A plan that is set stands in place of the plan before it. What it does
not name is as each flight's record sets, with the network programme.
The day's own selling follows the rules that are in force on the day of
departure, and each booking window follows the plan from the next
midnight. A hold on a departure stands over the plan. The plan is in the
world's state file, and a seat's run has the lever with its plan on its
tape.

The trial takes a plan in place of a strategy:

```sh
curl -X POST localhost:8090/carrier/UA/rm/whatif -d '{"days": 7,
  "plan": {"rules": [{"from": "ORD", "to": "DEN", "floor": "Q"}]},
  "against": {"network": false}}'
```

`plan` is tried in place of the plan in force, and is not laid over it.
`against` is a second plan to try it against. Without `against` the
first arm is the plan in force. `{}` is the plan that sets nothing.
`"learn": 7` has each arm learn from 7 days first.

## What a trial is

A trial sells the booking windows of the next days from the same seeds
twice. In a trial each flight's travellers are drawn from the flight's
own seed, with what each does about a connection, about another
departure when the one wanted is not sold, and whether each comes.
How many travellers a flight draws does not depend on what the carrier
sells. Both arms then meet the same travellers, so the difference is of
the plans and not of the luck of a day.

The result is a day's average under each arm, the change in a day's
fares, and the standard error of that change over the days. The desk
calls a change clear when it is more than 2 standard errors from
nothing. It also gives the change after denied boardings, each counted
at 2 average fares, which is how the carrier counts one when it sets a
limit. Each scope that a plan names has its own flights apart, with the
change in their fares, for up to 24 scopes.

A trial of United's 2,330 flights over 7 days takes about 13 seconds
on the recorded day with its 5 largest carriers. It took about 10
before the carriers kept a record of whole trips.

The network programme prices United's 2,330 legs from 7,400 trips in
0.3 seconds, and the 4,222 legs of the largest carrier from 14,800
trips in 0.8 seconds. Its time follows the legs that are short of
seats: 1,000 of United's and 3,800 of the other's. With jetway 0.1.120
the same 2 took 1.1 and 6.6 seconds. `WHOLESKY_WORLD=$PWD/thanksgiving.json
WHOLESKY_CARRIER=UA go test ./internal/fill -run
TestTheNetworkProgrammesTime -v` measures it.

### The days that an arm learns from

With no `learn`, both arms sell from the carrier's records as they
stand. A plan that changes what the forecaster would learn then shows
its first effect only: a class that is closed, a limit that is raised,
another forecaster.

With `learn`, each arm first sells that many days under its own plan.
It learns from them in its own copy of the carrier's records: each
flight's booking record, who came, its cancellations, and each whole
trip. The network
programme prices each of those days from the copy. The days that are
measured come after them. Both arms meet the same travellers on each
day, the learning days too. The carrier's own records do not change.

The answer has `learn`, the days that each arm learned from,
`most_learn`, the most that a trial of the carrier may ask for when it
measures that many days, and `took`, how long the trial took.

Each day of a trial sells every booking window of the carrier again
under each arm, so a trial that learns has a bound. An arm learns from
30 days at most. It sells 70,000 flights' booking windows at most, the
days that it learns from and the days that are measured together. The
desk refuses a trial that asks for more, and the refusal says how many
learning days fit. A trial with no `learn` has no such bound.

| Flights of the carrier | Days measured | Most days to learn from |
| --- | --- | --- |
| 1,166 or fewer | 30 | 30 |
| 2,330 | 7 | 23 |
| 2,330 | 14 | 16 |
| 4,222 | 7 | 9 |
| 4,222 | 14 | 2 |

In a world that flies its day, a learning day takes 0.9 ms for a
flight and a measured day 0.8 ms, so 70,000 flights' windows are about
a minute. The server gives a trial 90 seconds.

A record weighs each new departure at 2 parts in 27. After 9 learning
days half of a record's weight is from those days. After 16 days it is
71 %, after 23 days 83 %, and after 30 days 90 %.

The table is of a US world of 2 carriers, for the carrier of 2,194
flights. The plan reads the records as sales as demand, which is the
forecaster that spirals down. Each trial measured 7 days.

| Days that each arm learns from | Change in a day's fares | Standard error | Time of the trial |
| --- | --- | --- | --- |
| 0 | -3.49 % | 0.03 | 14 s |
| 7 | -5.06 % | 0.05 | 27 s |
| 18 | -6.99 % | 0.05 | 47 s |

With no learning the trial shows half of what the plan loses after 18
days.

## What the optimiser does

- **The record.** For each departure the carrier keeps, by time frame,
  which class was the lowest on sale, for what share of the travellers
  who looked, and what was sold. It does not see the travellers who
  looked and did not buy.
- **The forecast.** Bookings are divided by the time a class was on
  sale, which corrects for a class that was closed. The record is read
  by which class was the lowest on sale and not class by class, which
  corrects for the passenger who buys a lower fare because it is open.
  This is the marginal revenue transformation.
- **With the cabins this reading does not earn more than the reading
  class by class.** `fare adjusted` is the default forecaster. In the
  test of the 3 readings on 1 carrier, after the calibration of 27
  December 2026, it earns 0.8 to 0.9 % less than `unconstrained` after
  38 days, on each of 3 seeds: 32.18, 32.26 and 32.29 million a day in
  all cabins against 32.45, 32.51 and 32.57. In the main cabin alone it
  is 25.49, 25.55 and 25.53 against 25.71, 25.75 and 25.78. Before the
  cabins it earned 0.9 % more. It is still rising faster when the test
  ends. Both readings earn 7 to 8 % more than `sales as demand`, which
  spirals down. The cause is not found: see the list of open faults
  ([known-defects.md](known-defects.md)) and
  [business.md](business.md#three-ways-to-read-a-record).
- **The limits.** EMSRb, at the start of each time frame, on the demand
  still to come that is worth more than the class.
- **Overbooking.** The limit at departure is the one with the least
  expected cost of denied boardings and empty seats together, from the
  cabin's record of who came. A denied boarding is counted at 2 average
  fares.
- **Cancellations.** The record is of the bookings that a departure
  holds when it leaves, by the time frame in which each was made. A
  booking that is cancelled before the day is a look with no sale. The
  forecast of the bookings still to come is therefore net of
  cancellations. Each main cabin also keeps a record of cancellations:
  by time frame, the bookings that it held when the frame began, how
  many of those were cancelled later, and the bookings cancelled in the
  frame.
- **The limit before the day.** A carrier that overbooks counts the
  bookings that will be cancelled. In a time frame the cabin may hold
  its limit at departure over the share of its bookings that stays, by
  its record of cancellations. No limit is more than a fifth over the
  seats. This is the overbooking profile of an airline.
- **The record of whole trips.** The carrier keeps the same record for
  each whole trip of each cabin: the trip over 1 leg, and each trip
  over 2 legs that it has sold. A trip is of 1 cabin, and a cabin in
  front has its trips' records beside those of the main cabin. The record is by the lowest class on
  sale for the whole trip, and its revenue is the fare of the whole
  trip. It is read as a flight's record is. A departure in which nobody
  looked at a trip is in the record as a departure with no demand.
- **The network programme in the booking window.** Before a day's
  windows are sold, the programme prices each leg at each of the 16
  time frames. It takes each trip's demand still to come by class and
  what that demand pays, from the trips' records. It takes each leg's
  room: the bookings the cabin may take, less what the leg's own record
  expects to hold by the frame. It gives the room to the trips so as to
  earn the most. The price of a leg is what 1 more seat on it would
  earn.
- **A trip over 2 legs.** With the programme, a trip over 2 legs is sold
  by what it is worth and not by its class on each leg. What a sale
  brings is its fare, or less where the trip's own record says that
  travellers who would have paid more buy the class. That amount must
  be worth the 2 legs' prices together. To each leg the trip is worth
  that amount less the other leg's price. The leg holds back the seats
  that EMSRb protects for the demand that is worth more than that, and
  sells the trip while more seats are left. A trip over 1 leg is sold
  by its class, as before. Without the programme a trip over 2 legs is
  sold when its class is on sale on both legs.
- **Connections on the day.** A linear programme over each connecting
  point prices the legs of the next 4 hours, and a connecting passenger
  must pay the sum of the legs' prices.
- **Channels.** A sale is worth its fare less what the channel costs,
  and is nested by that worth.

A flight sells under the tariff's fixed limits until its record holds 7
departures, and a trip is in the programme when its record holds 7.
[business.md](business.md) has each rule and its source.

### What a traveller does when a flight is not sold

A flight's limits turn a traveller away when a fare that the traveller
would pay is not on sale, because the class is closed or the cabin is
full. The flight's record keeps the look and has no sale. Airlines call
these travellers spill. The share of them to whom the carrier sells
another departure is the recapture rate.

- **Where the traveller looks.** At the carrier's other departures over
  the same 2 airports on the day, the nearest in time first, before or
  after the departure wanted. The traveller takes the first that sells
  a fare the traveller accepts. That flight's record has the booking in
  the class sold.
- **How far the traveller moves.** Of the travellers turned away, 55 %
  take a departure at the hour they wanted. That share halves for each
  4 hours of difference for a leisure traveller, and for each 2 hours
  for a business traveller. A leisure traveller 8 hours away and a
  business traveller 4 hours away are at 14 %.
- **A trip over 2 legs.** The traveller looks at another first flight
  over the same 2 airports, with a flight that connects from it to the
  same airport.
- **The others.** A traveller who finds no such departure does not
  travel. A traveller whom no fare suits at any limit does not look.

Practitioners report recapture rates of 15 % to 55 %. No source that
was read gives the rate by the hours between the 2 departures, so the 2
half-lives are this world's.

### Bookings that are cancelled

A booking in the window is cancelled before the day with a probability
that the fare's rules and the days set.

| The fare | Classes | Probability on a day | The fare of a cancelled booking |
| --- | --- | --- | --- |
| Can be refunded | F, J, C, W, Y | 1.7 % | The carrier gives it back |
| Has a change fee | D, E, T, B, M, H, Q, K, L, V, S | 0.075 % | The carrier keeps it |
| Cannot be changed | N | 0.0375 % | The carrier keeps it |

The probability is of each day on which the booking is held. It is
twice that on the day of the booking and on the day after, and twice
that from 7 days before departure. A full fare that is booked 10 days
out is cancelled 30 times in 100. A fare with a change fee that is
booked 30 days out is cancelled 3 times in 100, and a fare that cannot
be changed, booked 45 days out, 2 times in 100.

- **The seat.** The seat is on sale again on the day of the
  cancellation, and a later traveller of the flight can buy it.
- **The money.** A fare that the carrier keeps is revenue of the leg,
  with no passenger. A fare that it gives back is not revenue. The
  carrier keeps the whole fare, and takes no fee from a refund.
- **The books.** No record is written for a booking that was cancelled
  in the window. The day's fill tells the ledger the fares that each
  leg kept, and the scorecard has them in the carrier's revenue.
- **The traveller.** A traveller who cancels does not book again.

Studies of tickets give the direction of each number and not its size.
The probability is higher for a ticket that was bought a short time ago
and when the departure is near (Iliescu, Garrow and Parker, 2008). An
exchange fee lowers it (Chiew, Daziano and Garrow, 2017). One airline's
tickets were cancelled at 4.6 % to 14.4 % across its flights, and the
tickets with no refund least (Scott, a working paper). These studies
were read in their abstracts. A figure of 30 % to 35 % of the bookings
of the 1990s was found in a search result, and its source was not read.
This project takes it as the figure for a booking that costs nothing to
cancel.

### What the network programme earns

One network carrier's 942 flights of a US world were sold for 30 days
twice from the same seeds: with each leg sold by its own classes, and
with the programme. Each world learned under its own control. The 14
days after were sold to the same travellers under each.

| Demand | Seats flown full, legs alone | Change in a day's fares with the programme | Standard error |
| --- | --- | --- | --- |
| an ordinary day | 0.79 | +0.56 % | 0.02 |
| 1.25 times | 0.85 | +0.78 % | 0.04 |
| 1.5 times | 0.87 | +1.25 % | 0.04 |

On the ordinary day the programme flies 1.2 points more of the seats
full, with 6 % more parties on trips over 2 legs: it sells the trips
that are worth more than the seats they take, where a closed class on 1
leg stopped them. The gain grows with the load. These figures are with
travellers recaptured and bookings cancelled. Before those 2 mechanics
the 3 rows were +0.34 %, +0.82 % and +0.92 %. `go test ./internal/fill
-run TestTheNetworkProgrammeEarnsMore -v` measures the first row, and
`WHOLESKY_DEMAND=1.25` the others.

Belobaba's lecture has a chart of what the same method earns over leg
control in the Passenger Origin Destination Simulator. Read by eye, it
is about 0.3 % at a load factor of 0.70, 0.8 % at 0.78, 1.4 % at 0.83
and 1.9 % at 0.87. The figures here are under that chart at the same
load.

3 things were measured on the way, and each one changed the figure:

- A trip that few travellers look at was forecast at 2.4 times its
  bookings, because a time frame in which nobody looked was read as not
  observed. The programme then priced most legs as full, and refused 3
  parties in 10 on trips over 2 legs. It lost 1.8 % of the fares.
- A flight drew more travellers of its own when fewer came to it from
  other flights. A carrier that turned connecting travellers away was
  then given other travellers in their place. That showed a gain of
  2.8 % that was not there.
- A leg's record that held each connecting sale at its whole fare less
  the other leg's price earned less than one that holds it at the leg's
  share of the fare by distance: 0.5 % against 1.0 % at 1.25 times the
  demand. The leg's record holds the share by distance.

## What the model is taken from

| Part | Source |
| --- | --- |
| The 16 time frames and the form of a traveller's willingness to pay | The Passenger Origin Destination Simulator, as Belobaba's MIT course 16.75J describes it |
| The limits | Belobaba's EMSRb |
| Reading the record by the lowest class on sale | Fiig, Isler, Hopperstad and Belobaba, 2010, and the spiral-down of Cooper, Homem-de-Mello and Kleywegt, 2006 |
| Overbooking | The cost-based model of 16.75J lecture 19 |
| Who does not come | About 1 booking in 10, from GAO-20-191. The split between fares that can be refunded and the others is an estimate |
| Who cancels | A probability for each day that a booking is held, as in the model of Iliescu, Garrow and Parker (Transportation Research Part B 42, 2008). Its numbers are this project's estimates, set by the fare's rules |
| The limit before the day | The overbooking profile: the limit at departure over the share of bookings that stays. Petraru's MIT thesis of 2016 measures cancellation forecasts and overbooking in the Passenger Origin Destination Simulator. It was read in its abstract |
| Recapture | The range of 15 % to 55 % that practitioners report (Ja and others, 2001, as later papers on recapture cite them). The Passenger Origin Destination Simulator adds a replanning cost to a path that is not at the time the traveller wants (Carrier, MIT thesis, 2003). The fall by the hour is this project's estimate |
| The fares | A synthetic tariff shaped on public fare ladders, held to the Consumer Airfare Report's average fare by market length |
| A trip over 2 legs sold by its worth to each leg | Displacement-adjusted virtual nesting, from Belobaba's lecture on origin-destination control (16.75J lecture 20, 2006): the network value on a leg is the fare less the displacement cost of the other legs, and the data and the forecasts are by trip. jetway's tests hold its functions against that lecture's virtual class mapping and its bid price example. The value classes here are continuous: a leg protects for a request of any worth |
| The trip's fare read as its marginal revenue | Fiig, Isler, Hopperstad and Belobaba, 2010 |
| The network programme | The deterministic linear programme whose shadow prices are the legs' bid prices, as jetway's `inventory.NetworkBidPrices` states it. jetway names Talluri and van Ryzin's textbook for it, which is sold and was not read. Their paper of 1998 was read in its abstract: bid-price control is not optimal in general, and is close to it when capacities and volumes are large |
| How the programme is solved for a whole schedule | jetway's `inventory.DualPrices`: a descent on the programme's dual. It is jetway's own method. Its tests hold it within 1 part in 2,000 of a simplex on networks small enough for both |
| A departure in which nobody looked at a trip | This project's reading. A record that counts time in the shoppers who looked has no time for a frame in which none looked |

Measured over a US world of 12 carriers, with the network programme,
0.837 of seats fly full, and 7.2 passengers in 10,000 are denied
boarding. Airlines reported 4.4 for 2018 and 10 for 2012. No constant
was fitted to that figure. It was 4.7 before a traveller whom a flight
turned away could take another departure. The limits turn 180,000
travellers away on that day, and 25 % of them take another departure.
These are the figures of the calibration of 27 December 2026.
Of the seats booked, 6.4 % are cancelled before the day.
[research/rm-fares.md](research/rm-fares.md) has what was read and what
was not found.

## Where it differs from an airline's

These are the parts that an analyst from an airline would find wrong.

- **A carrier's travellers are its own.** In the booking window each
  flight draws its own travellers, more of them when the carrier is
  priced under its rivals. A traveller whom a flight's limits turn away
  looks at the carrier's other departures over the same 2 airports on
  the day. A traveller who takes none of them does not travel. That
  traveller does not go to a rival, and a rival's closed class sends
  nobody here. The day's own travellers do compare every carrier. A
  trial therefore tells you what a plan does to your flights with the
  rivals as they are, and not what the rivals lose or gain.
- **A recaptured traveller is in 2 records.** The flight that turned
  the traveller away has the look and no sale. The flight that sold the
  seat has the booking as its own. The forecaster does not know that
  the 2 are 1 traveller, so the carrier's forecasts count that demand
  twice. An airline's forecaster does the same unless it models
  recapture.
- **Each flight's booking window is sold whole.** The windows are sold
  flight after flight, in the order of departure. A traveller whom a
  later departure turns away books an earlier one after that flight's
  own travellers have come. The booking is in the time frame of the
  traveller's own day, and the flight takes it only when its last limit
  has room. An airline's flights take their bookings in the order of
  the days.
- **A traveller who connects is drawn for the first flight.** A fifth
  of a flight's travellers go on over a second flight of the carrier
  where one connects. What such a traveller will pay is measured in the
  fares of the first flight's market and not of the market from end to
  end. The travellers who connect are therefore those who will pay
  most, which is not how an airline's connecting traffic is. A
  traveller whom the carrier does not sell the whole trip tries up to 3
  other onward flights. The traveller then looks for another first
  flight over the same 2 airports, with a flight that connects from it
  to the same airport.
- **A trip has 2 legs at most**, both on the carrier's own flights, and
  each in 1 cabin on both legs. A trip that sits in 2 cabins is sold by
  the classes of each leg.
- **The programme prices the window before it is sold.** It reads what
  each leg's record expects to be booked by each time frame, and not
  what the departure has booked. An airline runs its network optimiser
  again at each data collection point with the bookings in hand. A
  flight that books under its record keeps the prices of one that books
  as usual.
- **A trip that few travellers take has a thin record.** A trip over 2
  flights books about 6 passengers at a departure. Its forecast by
  class and time frame is from few bookings. An airline pools such
  trips before it forecasts them.
- **A connecting record may be priced over what it was shown.** A
  traveller is shown the carrier's through fare for the 2 airports. The
  record is priced by the fare rules, and where the through fare's
  routing does not allow the trip, the record has the 2 local fares.
- **A cancellation is by the fare and the days alone.** The
  probability is the same for every carrier, market and traveller, and
  its numbers are this world's. A traveller who cancels does not book
  again, and no booking is changed to another flight. An airline counts
  the changes with the cancellations.
- **A fare that cannot be refunded is kept whole.** A US carrier must
  give back any fare that is cancelled within 24 hours of a booking
  made 7 days or more before departure (14 CFR 259.5). The carriers
  here keep it. What a cancelled booking cost to sell is not counted.
- **The limit before the day is from the mean.** A cabin's limit in a
  time frame is its limit at departure over the share of its bookings
  that stays. It does not count how much that share moves from one
  departure to the next, as the limit at departure does for the
  passengers who come.
- **A cancelled booking of the window is in no book of record.** The
  ledger is told the fares that the carrier kept. A ledger that is
  built again from the books, as after a restart in the middle of a
  day, does not have them.
- **A trial's days are days like today.** A flight has its days of the
  week, and a carrier keeps a record of the busy days and a record of
  the quiet days ([business.md](business.md#the-calendar)). A trial
  sells each of its days as a day of the kind of today, with today's
  flights. With `skyd -calendar=false` each day flies the same schedule,
  and its travellers are a new draw of the same market.
- **A trial teaches the forecaster for 30 days at most.** With `learn`
  each arm sells up to 30 days under its own plan and learns from
  them, and a large carrier fewer: 9 days for 4,222 flights when 7
  days are measured, which is half of a record's weight. An airline
  judges a forecaster over months of departures. With no `learn` a trial adds nothing to the
  records, and a plan that changes what the forecaster would learn
  shows its first effect only. Run the world for more days to see the
  rest.
- **On the day, every class with room is on sale.** The window's last
  frame closes a class when its passengers would have paid more. The
  day's own selling does not. The rules of the fares stop most of those
  sales, because a low fare cannot be bought on the day.
- **A denied boarding has 1 cost for every flight** when the carrier
  sets a limit.
- **A cabin can end over its limit at departure.** A carrier that
  overbooks counts the bookings that will be cancelled, so a time frame
  before the last may hold more bookings than the limit at departure.
  When those bookings are not cancelled, the cabin ends over that limit:
  by 1 booking on 9 of 374 cabins of a test world of 26 December 2026.
  The carrier meant it, and the limit at departure stops each new sale.
  The invariant that `skycheck` reads counts such a cabin as overbooked,
  and has the count as `not_cancelled`. Until 26 December 2026 it
  counted the cabin as oversold: the records kept the limit at departure
  alone, and now keep the most that a time frame was authorised.
- **Each cabin has its own network programme.** The cabins of an
  aircraft share no seat, so the programme of a cabin reads the trips of
  that cabin and each leg's room in that cabin. A seat sold in front
  displaces nothing in the main cabin, and does nothing to the main
  cabin's price of a seat. The trips of a cabin in front are few, so
  its records are thin and its legs seldom have a price. On the day
  that is flown, the programme of the day also has each cabin apart: a
  trip is in the programme of the cabin that its class sells from on
  both aircraft, and a trip that sits in 2 cabins is in none.
- **A traveller who is turned away in 1 cabin buys in another.** The
  record of the cabin that turned the traveller away has the look and
  no sale, and the record of the other cabin has the sale. No forecast
  knows that the 2 are 1 traveller.
- **A trial sells the offer of an upgrade before the day and does not
  fly the day.** It has no seat sold at check-in and no seat given to a
  member. The money of the upgrades is not in an arm's fares or in
  `net`.
- **The offer of an upgrade reads the record of the cabin in front
  alone.** It does not count what the seat that the passenger leaves
  will sell for in the cabin behind.
