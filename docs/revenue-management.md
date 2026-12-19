# Revenue management

Each carrier in a world has a revenue management system. It forecasts
each flight from the flight's own booking record, sets a limit for each
booking class, and sets how many bookings to take over the seats. An
autopilot runs it. This page describes how a person or a model takes it
over: what the desk shows, what the levers do, and how to try a change
before you make it. It also says what the model is taken from, and where
it differs from the system of an airline.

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
windows that nobody flies, so that each flight has a record. It then
writes the day's 1.9 million passengers. Both take about 50 seconds, and
the clock waits for them.

1. **Open the desk.** `http://127.0.0.1:8090/rm/UA`. The top row is what
   the booking windows of today's 2,330 flights did: the bookings, the
   fares, the passengers who are expected not to come, and the denied
   boardings and empty seats that the limits are expected to give.
2. **Read a flight.** Type `ORD DEN` in the search box and click a
   flight. Each class has its fare, what a seat sold in it is worth,
   its limit, the optimiser's limit, its bookings, and how many more it
   may take. The chart is the cabin's bookings as they built up over 63
   days, against the average of the flight's record. The table under it
   has each time frame: what was booked in each class, and which
   classes were not on sale.
3. **Try a strategy.** In the strategy form set overbook to 0 and press
   *try it*. The desk sells the next 7 days' booking windows twice,
   with the strategy in force and without overbooking, and shows a
   day's average under each. On this world United loses 1.4 % of its
   fares and flies 2.3 points fewer of its seats full. A trial changes
   nothing and needs no seat.
4. **Try a narrower one.** Click a market in the markets table. The form
   takes its 2 airports. Set protect to 1.3, or the lowest class sold
   to Q, and try it. The result has the market's flights apart from the
   carrier's total.
5. **Take the seat and set it.** On the Airline tab type a name and take
   the seat. Back on the desk, *set it* is now live. The day's own
   selling follows the strategy at once. Each booking window follows it
   from the next midnight.
6. **Watch the next day.** At 30 times real time a day is 48 minutes. At
   midnight the clock stops, the new day's windows are sold under your
   strategy, and the top row has their result. The Airline tab has the
   scorecard, and `GET /carrier/UA/finance` has each closed day.
7. **Hold a limit by hand.** On a flight that has not left, type a
   number beside a class and press *hold*. The class and the classes
   below it may then hold that many bookings and no more. *Hold the
   cabin* sets the bookings the cabin may take: over its seats is
   overbooking by hand. A hold is for that departure and ends with the
   day.

A model does the same with tools. `rm` is the desk, `rm_flight` is a
departure, `rm_whatif` is a trial, and `act` has the levers. See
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
| next seat | The bid price: what a request must be worth to be sold. The network programme sets it for the legs it reaches. For the others it is the worth of the lowest class on sale. |
| the booked who come | The cabin's show-up rate from its record of who came, and how much it moves from one departure to the next. |
| time frame | One of the 16 parts of the booking window. They begin 63, 56, 49, 42, 35, 30, 24, 21, 17, 14, 10, 7, 5, 3, 1 and 0 days before departure. |

## The levers

Each is a kind of `POST /carrier/{XX}/act`, and a form on the desk or on
the Airline tab.

| Lever | Effect |
| --- | --- |
| `authorize` (`flight`, `board`, `class`, `count`) | Holds a class's limit on a departure at `count` bookings. The ladder stays nested around the hold: a class below may take no more, and a class above no less. |
| `capacity` (`flight`, `board`, `count`, `class` for the cabin) | Holds the bookings a cabin may take on a departure. No more than a fifth over its seats. |
| `class` (`flight`, `board`, `class`, `status`) | Closes a class on a departure, or gives it back. |
| `lift` (`flight`, `board`) | Takes every hold off a departure. |
| `strategy` (`protect`, `overbook`, `floor`, and a scope) | Leans on what each flight's record sets, until it is changed. `protect` multiplies the seats held back from each class for the higher fares still to come: 1 is the record's, 0 sells to whoever comes first, 1.5 holds back half as many again. `overbook` multiplies the bookings taken over the seats: 0 is none, 1 is what the record of who came sets. It also makes a carrier that does not overbook do so. `floor` is the lowest class sold. The scope is a flight (`flight`, `board`), a market in both directions (`from`, `to`), or every flight. The narrowest scope stands, field by field. `status: clear` takes a scope's strategy away. |
| `forecaster` (`policy`) | How the carrier reads its records: `fare adjusted`, `unconstrained` or `sales as demand`. |
| `fares` (`multiplier`, and a market) | Multiplies the fares that the carrier files. This is pricing, and the other carriers' desks answer it. |

`POST /carrier/{XX}/rm/whatif` is the trial. It takes a strategy and a
scope as the `strategy` lever does, and `days`, from 1 to 30.

## What a trial is

A trial sells the booking windows of the next days from the same seeds
twice. In a trial each flight's travellers are drawn from the flight's
own seed, with what each does about a connection and whether each comes.
Both strategies then meet the same travellers, so the difference is of
the strategies and not of the luck of a day. In a test, 9 flights in 10
outside a market do the same thing in both trials when the strategy
changes that market alone.

The result is a day's average under each strategy, the change in a
day's fares, and the standard error of that change over the days. The
desk calls a change clear when it is more than 2 standard errors from
nothing. It also gives the change after denied boardings, each counted
at 2 average fares, which is how the carrier counts one when it sets a
limit.

A trial of United's 2,330 flights over 7 days takes about 10 seconds.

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
- **The limits.** EMSRb, at the start of each time frame, on the demand
  still to come that is worth more than the class.
- **Overbooking.** The limit with the least expected cost of denied
  boardings and empty seats together, from the cabin's record of who
  came. A denied boarding is counted at 2 average fares.
- **Connections.** On the day a linear programme over each connecting
  point prices the legs, and a connecting passenger must pay the sum of
  the legs' prices.
- **Channels.** A sale is worth its fare less what the channel costs,
  and is nested by that worth.

A flight sells under the tariff's fixed limits until its record holds 7
departures. [business.md](business.md) has each rule and its source.

## What the model is taken from

| Part | Source |
| --- | --- |
| The 16 time frames and the form of a traveller's willingness to pay | The Passenger Origin Destination Simulator, as Belobaba's MIT course 16.75J describes it |
| The limits | Belobaba's EMSRb |
| Reading the record by the lowest class on sale | Fiig, Isler, Hopperstad and Belobaba, 2010, and the spiral-down of Cooper, Homem-de-Mello and Kleywegt, 2006 |
| Overbooking | The cost-based model of 16.75J lecture 19 |
| Who does not come | About 1 booking in 10, from GAO-20-191. The split between fares that can be refunded and the others is an estimate |
| The fares | A synthetic tariff shaped on public fare ladders, held to the Consumer Airfare Report's average fare by market length |

Measured over a US world of 12 carriers, 0.824 of seats fly full, and
4.1 passengers in 10,000 are denied boarding against the 4.4 that
airlines reported for 2018. No constant was fitted to the second figure.
[research/rm-fares.md](research/rm-fares.md) has what was read and what
was not found.

## Where it differs from an airline's

These are the parts that an analyst from an airline would find wrong.

- **A carrier's travellers are its own.** In the booking window each
  flight draws its own travellers, more of them when the carrier is
  priced under its rivals. A traveller that the carrier turns away does
  not go to a rival, and a rival's closed class sends nobody here. The
  day's own travellers do compare every carrier. A trial therefore
  tells you what a strategy does to your flights with the rivals as
  they are, and not what the rivals lose or gain.
- **Nobody cancels.** A booking in the window stays until the day. Some
  passengers do not come, and that is all. An airline's overbooking
  counts cancellations too.
- **No groups, and no day of the week.** Each day flies the same
  schedule, and its travellers are a new draw of the same market.
- **Forecasts are by leg and class.** They are not by origin and
  destination. Connections are priced on the day and not in the window.
- **A trial does not teach the forecaster.** It adds nothing to the
  records, so a strategy that changes what the forecaster would learn
  shows its first effect only. Run the world for some days to see the
  rest.
- **On the day, every class with room is on sale.** The window's last
  frame closes a class when its passengers would have paid more. The
  day's own selling does not. The rules of the fares stop most of those
  sales, because a low fare cannot be bought on the day.
- **Only the main cabin is overbooked**, and a denied boarding has 1
  cost for every flight.
