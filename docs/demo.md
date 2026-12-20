# Show it to an airline

This is a 15-minute walk through a world for people who work at an
airline. It says what to start, what to open and in what order, and
what to answer when they ask what is real.

## Before they arrive

```sh
go run ./cmd/skyd -world thanksgiving.json -carriers 5 -gds 3 \
    -fill 0.85 -warp 30 -day 11-26 -link-secret demo -console 127.0.0.1:8090
```

This is the US domestic day of 26 November 2025, as the Bureau of
Transportation Statistics recorded it, for its 5 largest carriers:
14,733 flights and 1.9 million passengers. It needs about 12 GB of
memory.

The world writes each flight's bookings before it flies anything. That
takes about 50 seconds, the clock waits, and each page says so. Open
`http://127.0.0.1:8090/` when the log says that the clock runs again.

A recorded day takes no added weather: its delays are the record's. For
the step on operations, start a second world beside the first. Its
schedule is not a record. It needs about 20 GB of memory.

```sh
go run ./cmd/skyd -world world.json -carriers 6 -gds 2 \
    -fill 0.8 -warp 30 -link-secret demo -console 127.0.0.1:8091
```

Keep each world at 30 times real time or slower while its aircraft are
in the air. At 180 times and more a world of this size sends more
messages than its links carry, and the scorecards are wrong after it.

## The walk

1. **The front door**, 1 minute. The root page says what the world is.
   Read the row of figures: the clock, the pace, the aircraft in the
   air. Say that each airline here has the systems of an airline, and
   that an autopilot runs each one until somebody takes it.
2. **The sky**, 2 minutes. Open *Sky*. Each aircraft departs and lands
   when its carrier's movement message crosses the switch. Click an
   aircraft to see the bookings on it. Open *Switch* and click a message
   to read it field by field: this is the Type B or EDIFACT that an
   airline's systems send.
3. **An airline**, 2 minutes. Open *Airlines* and click UA. The page
   has the scorecard and, for each department, what the autopilot does
   and what it asks a person who takes it over. Type a name and take
   the seat.
4. **Revenue management**, 5 minutes. Open the *Revenue management* tab.
   The top row is what the booking windows of the day's 2,330 flights
   did. Search `ORD DEN` and click a flight: each class has its fare,
   its limit, its bookings and what the forecaster still expects, and
   the chart has the bookings as they built up over 63 days. Set
   overbook to 0 and press *try it*. In 10 seconds the desk has sold 7
   days of booking windows twice and shows that United loses 1.4 % of
   its fares. Then try a market: click one in the table, set protect to
   1.3, and try again.
5. **Operations**, 3 minutes. This step is in the second world, at
   `http://127.0.0.1:8091/ops/DL`. Take the seat and set the network
   operations centre to manual. Open the *Operations centre* tab. Add
   weather at ATL that starts in 200 minutes. The world says how many
   flights it moved, and the regulation is on the page with its rate.
   Press *project the forecast*: the centre plays the day 200 times
   under each recovery policy and gives the cost of each, with the 1
   day in 20. Go back to the *Airline* tab. In less than a minute the
   decision comes to you with those costs, 3 hours before the weather.
   On the recorded day, set United's operations control to manual in
   place of this: the record's own delays come to you, 1 decision each.
6. **People and models**, 2 minutes. Go back to the first world. Open
   *Runs*. Type the key `demo`. Start a run of 1 day, scored by margin.
   A run that is scored against autopilot needs a whole day on
   autopilot before it. In a terminal, seat a model in another
   carrier:

   ```sh
   scripts/seat-model.sh -world http://127.0.0.1:8090 -focus ops DL
   ```

   The standings show a person and a model, each against its own
   airline's autopilot. *The run* tab of DL plays what the model
   decided, with its notes.

## When they ask what is real

- **Real**: the message formats and the systems that speak them, which
  are [jetway](https://github.com/adamf/jetway)'s and can be run by
  themselves. The schedule, the tails and the delays of this world are
  the recorded day's. The methods of revenue management are the
  textbook's: EMSRb, the marginal revenue transformation, bid prices
  from a linear programme, and overbooking by cost. Crews fly under 14
  CFR 117. Passengers are owed what 14 CFR 250 and Regulation 261 give.
- **Modelled**: the travellers and the fares. A traveller has a
  willingness to pay, a day of booking and rules that they will not
  accept, with the published parameters of the Passenger Origin
  Destination Simulator. The tariff is synthetic. It is held to the
  average fare by market length of the Consumer Airfare Report. Costs
  are from public figures.
- **Measured against the record**: over a US world of 12 carriers,
  0.824 of seats fly full, and 4.1 passengers in 10,000 are denied
  boarding against the 4.4 that the airlines reported for 2018.

## What they will find wrong

Say these before they do. Each is in
[revenue-management.md](revenue-management.md) or in
[known-defects.md](known-defects.md).

- In the booking window an airline's travellers are its own. One that
  it turns away does not go to a rival.
- Nobody cancels a booking. Some passengers do not come, and that is
  all.
- Each day flies the same schedule. There is no day of the week and no
  season.
- A day's revenue is on the scorecard from 00:00, and its costs come as
  the flights fly. Read the profit at the end of the day.
- A recorded day takes no added weather, ground stop or closure.
- A day's margin is 43 to 48 %. Read it against another carrier's.
- A cancelled flight does not stop the aircraft's later flights.
- The seats sold before the day are moved to another flight only when a
  distribution system holds the booking.
