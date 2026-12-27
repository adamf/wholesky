# Show it to an airline

This is an 18-minute walk through a world for people who work at an
airline. It says what to start, what to open and in what order, and
what to answer when they ask what is real.

## Before they arrive

```sh
go run ./cmd/skyd -world thanksgiving.json -carriers 5 -gds 3 \
    -fill 0.85 -warp 30 -day 11-26 -link-secret demo -console 127.0.0.1:8090
```

This is the US domestic day of 26 November 2025, as the Bureau of
Transportation Statistics recorded it, for its 5 largest carriers:
14,733 flights and 1.9 million passengers. It took about 19 GB of
memory on 25 December 2026, with the brands, the groups and the frequent
flyer programmes
([known-defects.md](known-defects.md#open-the-day-and-its-clock)).

In that world SkyWest is an airline of its own, and United has only the
2,330 flights that it flies itself. Add `-regionals mainline` to the
command to give United its regional flights. United then also has the
1,929 flights that SkyWest, Republic, GoJet, CommuteAir and Mesa fly for
it. The 5 carriers are American, Southwest, Delta, United and Frontier,
with 19,716 flights. Nobody has measured the memory or the time that
this larger world needs. The figures in the walk below are of the world
without the option.

The world writes each flight's bookings before it flies anything. That
takes about 2 minutes and a quarter, the clock waits, and each page
says so. Open
`http://127.0.0.1:8090/` when the log says that the clock runs again.

Show the world at 30 times real time. A faster pace is safe: when the
airlines' own messages come late, the world slows to the pace that it
can carry, and the line under the bar says so. On this machine a pace
of 360 times is flown at 60 to 130 times in the busy hours.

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
   overbook to 0 and press *try it*. In 13 seconds the desk has sold 7
   days of booking windows twice and shows that United loses 1.5 % of
   its fares and flies 2.8 points fewer of its seats full. Then try a
   market: click one in the table, set protect to 1.3, and try again.
5. **Operations**, 3 minutes. On the *Airline* tab, set the network
   operations centre to manual. Open the *Operations centre* tab. The
   regulations are the record's: the 2 largest, at Chicago, hold 141 of
   United's flights. Add weather at ORD that starts in 200 minutes. The world
   says how many flights it moved, and the new regulation is on the
   page with its rate. This is the recorded day with a storm that it
   did not have. Press *project the forecast*: the centre plays the day
   200 times under each recovery policy and gives the cost of each,
   with the 1 day in 20. Go back to the *Airline* tab. In less than a
   minute the decision comes to you with those costs. The bar at the
   top of each page shows an open decision. Set operations control to
   manual too: it sends you each delay of 90 minutes or more, and you
   set that size on the page.
6. **A cancellation**, 3 minutes. On the *Airline* tab, cancel a flight
   that leaves in some hours and whose aircraft has more legs after it.
   The answer names the aircraft, the airport where it stays, and the
   later legs that now have no aircraft. The *Operations centre* tab
   lists the aircraft as out of place. The *Airline* tab has a new
   section: where the passengers of the cancelled flight went, on a
   later flight, over a connection or tomorrow, and how many are left.
   Then recover the line: ferry the aircraft, or swap it with one of
   its type that is at the station. A swap gives the legs an aircraft
   and not a crew: when the crew is at the other airport too, position
   a reserve crew from a crew base. Each lever answers with what now
   flies and how late.
7. **People and models**, 2 minutes. Open *Runs*. Type the key `demo`. Start a run of 1 day, scored by margin.
   A run that is scored against autopilot needs a whole day on
   autopilot before it. In a terminal, seat a model in another
   carrier:

   ```sh
   scripts/seat-model.sh -world http://127.0.0.1:8090 -focus ops DL
   ```

   The standings show a person and a model, each against its own
   airline's autopilot. *The run* tab of DL plays what the model
   decided, with its notes. A seat that is released before the run ends
   stays in the standings, with the hour of its release.

   Claude Code does not start inside another Claude Code session. From
   such a session the script says how to seat a model as a subagent,
   with the tools over HTTP.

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
  0.837 of seats fly full, and 6.2 passengers in 10,000 are denied
  boarding. The airlines reported 4.4 for 2018 and 10 for 2012.

## What they will find wrong

Say these before they do. Each is in
[revenue-management.md](revenue-management.md) or in
[known-defects.md](known-defects.md).

- In the booking window an airline's travellers are its own. One that
  it turns away does not go to a rival.
- A booking is cancelled before the day by its fare's rules and its days
  alone. Nobody changes a booking to another flight, and a traveller who
  cancels does not book again.
- A flight flies on its days of the week, and the travellers of a day
  follow its day of the week and its month
  ([business.md](business.md#the-calendar)). The schedule has no season.
- A day's revenue is on the scorecard from 00:00, and its costs come as
  the flights fly. Read the profit when the day closes.
- A day's margin was 33 to 36 % for the 3 network carriers and 42 % for
  Southwest until 27 December 2026. The base fares then had the taxes
  of the report's fare in them, and the rate for staff and overheads was
  of 2019. A measure of the day at the new level, with the cabins of
  27 December 2026, the fuel of November 2025 and 0.78 to 0.81 of the
  seats full, has 9 to 12 % and 23 %
  ([business.md](business.md#the-bridge-to-an-airline)). The hosted
  day has fuller cabins and was not measured again. This day is the
  busiest of the year.
- An airline on autopilot recovers a line by a simple rule: the fewest
  passengers on cancelled flights, then the fewest flights cancelled,
  then the least delay. It works 1 line at a time. An airline's recovery
  tools solve the aircraft, the crews and the passengers of the whole
  day together.
- When an airline moves a passenger, the agency that sold the booking
  is told nothing.
