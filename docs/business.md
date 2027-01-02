# The business model

This document describes the money side of a wholesky world: what a flight
costs, what a ticket sells for, who buys it, who is paid for it, and how
a carrier competes and grows. It names the source of each number.

The model has three kinds of number. A measured number is read from a
public data set that the repository holds. A published number is a
constant from a paper, a court record or a company report. An estimate
is a value that no public source gives. The text says which kind each
number is. [internal/refdata/SOURCES.md](../internal/refdata/SOURCES.md)
lists every data file with its publisher and the date it was read.
[research/](research/README.md) holds the research notes behind the
numbers.

The mechanisms that a production system needs are in jetway: the fare
engine, minimum connecting times, proration and inventory control. The
synthetic fares, travellers and carrier behaviour are in wholesky.

## Fuel

`internal/fuel` holds the price of jet fuel for each day of the world.

- The reference price is the US Gulf Coast spot price of jet fuel. The
  Energy Information Administration (EIA) publishes it for each trading
  day from April 1990. The repository holds the series.
- A world that starts inside the record uses the recorded prices. Start
  a world on 2 January 2008 with `skyd -economy-start 2008-01-02`. Fuel
  goes from $2.75 a gallon to $4.04 by July, to $4.81 in September, and
  to $1.26 by late December.
- After the record ends, a fitted process continues the price. The
  logarithm of the price reverts to $2.27 a gallon at a rate of 0.81 a
  year. Volatility is 36 % a year, with about 4 jumps a year of 13.5 %.
  A test fits these values again from the series.
- A station pays the reference averaged over 60 days, plus a regional
  differential, plus an into-plane charge. In March 2026 the spot price
  rose 63 % and the price that US carriers paid rose 33 %. The
  differentials outside the United States are estimates from 3 weeks of
  IATA's price monitor.
- A flight burns the fuel of its dispatch release
  ([noc.md](noc.md#dispatch)). The burn of an aircraft type is from
  EUROCONTROL's emissions calculator, over a route 5 % longer than the
  great circle. The release adds the taxi of the day, the minutes of a
  route around an airspace, a hold in the air, and the fuel that the
  flight burns to carry fuel.
- The scorecard's fuel line is the fuel that each flight takes at its
  gate, at the price of that airport. A flight can carry the fuel of its
  aircraft's next leg from an airport where fuel is cheaper. The
  `tanker` lever sets that, and the `extrafuel` lever sets the minutes
  of holding fuel that each flight carries over its rules.

A carrier can hedge with a swap, a cap or a collar. The simulator prices
a cap with the Black-76 formula. Carriers that hedge in the airline
industry start with a hedge in place. The scorecard shows the result of
the hedges as a cost line.

A carrier's prices follow what it pays for fuel: see
[the fuel part of a fare](#the-fuel-part-of-a-fare). Until 27 December
2026 the only such price was a surcharge of a network carrier on its
international flights of 1,500 km or more: $17 or $40 a flight for each
$10 a barrel over $2.00 a gallon. On a flight of 8,000 km at $3.47 a
gallon that was $247. The fuel part of that flight is $141 on a Boeing
777-300ER with the 304 seats of a network carrier, which is the fuel of
1 passenger. With the 360 seats of before the cabins it was $121. It is
in each fare of the flight, and a traveller of the advance sales sees
it.

## Aircraft

`internal/equipment` holds what each aircraft costs.

| Item | Source | Kind |
| --- | --- | --- |
| Value and monthly rent by type, new and at 10 years | Appraisers' figures in the trade press, 2015 to 2026 | Published, with estimates marked by row |
| Maintenance per block hour | IATA's maintenance cost commentary for 2024, scaled by type | Estimate |
| Share of the fleet that is leased | About half of the world fleet. Low-cost carriers 60 % or more, large US carriers 20 to 35 % | Published |
| Security deposit | 1 to 3 months of rent. The model uses 2 | Published |
| Maintenance reserves | 44 % of rent at 300 flight hours a month, from one lessor's filing | Published, one example |

Each tail has an age, an owner and a rent. The simulator derives them
from the tail number, and every machine therefore agrees. The scorecard
charges rent or ownership cost for each hour of the day, and maintenance
for each block hour flown.

## Staff and overheads that the world does not model

The scorecard prices what the world flies: fuel, crews, maintenance,
airports, airspace, the handler at the gate, the aircraft and the cost
of each sale. An airline also pays the people who are not crews or
handlers, and for catering, insurance, computers and offices. The world
has no model of them. One line of the scorecard, *staff and overheads*,
carries them.

| Item | Source | Kind |
| --- | --- | --- |
| A carrier's cost other than fuel for an equivalent seat-mile in 2019: 11.24 cents for a network carrier, 8.03 for a hybrid carrier, 5.34 for an ultra-low-cost carrier | Form 41 for 2019, from the table "System Total Expense per Equivalent Seat Mile (CESM ex fuel and Transport Related)" of the MIT Airline Data Project | Published |
| The haul of an equivalent seat-mile: 1,152 miles. A cost for a seat-mile at another haul is the figure times the square root of 1,152 over the haul | The same table | Published |
| The same cost in 2025 over 2019: 1.262 for a network carrier, 1.293 for a hybrid carrier | The carriers' reports of the fourth quarter of 2019 and of 2025 | Published |
| The same for an ultra-low-cost carrier: 1.270, the mean of the 4 carriers | No report of such a carrier was read | Estimate |
| What the events of a day cost for an equivalent seat-mile: 0.36 cents for a network carrier, 0.42 for a hybrid carrier and 0.52 for an ultra-low-cost carrier | The week of 26 January to 1 February 2026 in the measure, with the cabins: see [a week of money](#a-week-of-money) | The world's own, from 1 week of 4 carriers |
| A carrier outside North America has a share of the table: 0.97, 0.76 and 0.61 for a network, a hybrid and an ultra-low-cost carrier of Europe, and 0.47 and 0.57 for a network and a hybrid carrier of Latin America | The reports of carriers of the region, each for its year of 2025 or of 2025 to 2026: see [carriers outside the United States](#carriers-outside-the-united-states) | Published |
| The share of each other region and kind: the share of the region's fares (Asia 0.55, the Middle East 0.75, Latin America 0.70, Africa 0.90, Oceania 0.80) | No report of such a carrier had its cost without fuel on a page that was read | Estimate |
| A carrier whose aircraft have fewer than 100 seats on average is regional and has no such line | The table has no regional carriers | Estimate |

**The year.** The Airline Data Project says "The last update of the ADP
was in December 2021 for calendar year 2020 data"
(web.mit.edu/airlinedata/www/default.html). Its tables stop at 2020, and
2020 is the year of the pandemic. The fares are of 2025 and 2026. The
figures of 2019 are brought to 2025 by each carrier's own cost for a
seat-mile without fuel, from its reports of the fourth quarter on
sec.gov and on Southwest's investor pages.

| Carrier | 2019 | 2025 | 2025 over 2019 | Measure in the report |
| --- | --- | --- | --- | --- |
| United | 10.21 cents | 12.64 cents | 1.238 | CASM without fuel, profit sharing, special charges and third-party business expenses |
| Delta | 10.52 cents | 13.86 cents | 1.317 | CASM-Ex: without fuel, the refinery's third-party sales and profit sharing |
| American | 11.46 cents | 14.12 cents | 1.232 | CASM without net special items and fuel |
| Southwest | 9.62 cents | 12.44 cents | 1.293 | CASM without fuel and oil expense |

The factor of a network carrier is the mean of the first 3, weighted by
their seat-miles of 2025. The factor of a hybrid carrier is Southwest's.
The table for 2025 is then 14.18 cents for a network carrier, 10.38 for
a hybrid carrier and 6.78 for an ultra-low-cost carrier. The carriers'
measures have the flights of their regional carriers in them and the
table of 2019 has not. The factor takes only the change of each measure
between the 2 years.

**The rate.** The simulator sets the rate once for each carrier, from
the plan of its first day. The rate is the table's figure at the
carrier's haul, less what the events of a day cost at that haul, less
the cost of the world's own models for a seat-mile of that plan. The
day pays the rate for each seat-mile scheduled, by the hour, flown or
not. The rate does not change when a seat lowers another cost.

**The events of a day.** A defect, a de-icing, a delay and what the law
owes a passenger come with the day, and the plan has no price for them.
Form 41 has their cost in its total, and the scorecard charges each as
a line of its own. Until 27 December 2026 the rate did not have them
taken out, so a day paid for them 2 times. The rate now takes out what
they cost in a measured week: 0.36 cents for an equivalent seat-mile of
a network carrier, 0.42 of a hybrid carrier and 0.52 of an
ultra-low-cost carrier.

The week is 26 January to 1 February 2026 in the measure of
[a week of money](#a-week-of-money), with the cabins, flown on 27
December 2026. It is in the months of the fares, as the table is, and
it has each day of the week. The first figures were 0.42 and 0.33, from
the recorded day alone: 1 day, the busiest of a year, with no
ultra-low-cost carrier in it. An ultra-low-cost carrier then paid for
its events 2 times.

The working is the same for each kind. Take the events line of
[the bridge](#the-bridge-to-an-airline) and the work on defects of each
carrier and day, in cents. Bring each to the table's haul: times the
square root of the carrier's haul over 1,152. Add the 7 days and the
carriers of the kind, and divide by the seat-miles that they scheduled
on their own flights. United gives 0.358 for a network carrier and
Southwest 0.421 for a hybrid carrier. Spirit has 0.508 and Frontier
0.556, which is 0.523 for the 2 as an ultra-low-cost carrier.

| Cents for a scheduled seat-mile, at the carrier's own haul | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- |
| Delays | 0.186 | 0.323 | 0.347 | 0.368 |
| What the law owes a passenger | 0.053 | 0.086 | 0.098 | 0.120 |
| Work on defects | 0.068 | 0.049 | 0.055 | 0.065 |
| Ground staff kept on for a late or cancelled flight | 0.018 | 0.027 | 0.027 | 0.031 |
| De-icing | 0.015 | 0.004 | 0.016 | 0.032 |
| Denied boarding | under 0.001 | 0 | 0.004 | 0.005 |
| For an equivalent seat-mile | 0.358 | 0.421 | 0.508 | 0.556 |

The figures are of 1 week of 4 carriers. A week of January has more
de-icing than a week of July, and in the measure nobody recovers a
cancelled flight. In that week the new figures give Spirit 5.2 points
of margin and Frontier 5.1. They give Southwest 0.6 points, and they
take 0.4 from United.

**The region.** The table is of the carriers of the United States.
Until 27 December 2026 each carrier of the world had it whole, and the
fares of each other region are a share of those of the United States. A
carrier of Europe then earned 0.60 of the fare line and was charged the
costs of a carrier of the United States. A carrier now has the share of
its region and its kind, where the region is that of its hub.

**The version.** A rate is of the models that it was worked out
against. The version is 4 since the events of a day are of a week and
of each kind of carrier, so a saved rate of version 3 is worked out
again. The models have a version number in `internal/sim/overheads.go`,
and the state file keeps it with the rates. A world that starts from a
state file whose rates are of another version, or of no version, works
each rate out again from the plan of that start. Inside a run a rate
does not move. The `finance` tool shows what a carrier's rate was worked
out from, as `staff_and_overheads` in the bridge.

## The year of each cost line

The fares are of the 4 quarters from April 2025 to March 2026. Each cost
line has the year of its own source. The table gives each, and whether a
page with a newer figure was read on 27 December 2026.

| Line | What sets it | Year | A newer figure |
| --- | --- | --- | --- |
| Fuel | The Gulf Coast spot price of each trading day to 17 November 2026, then the fitted process. A station pays the average of 60 days, a differential and a charge into the aircraft | The day of the world | None is needed. United paid $2.44 a gallon in 2025, Delta $2.30, American $2.39 and Southwest $2.41 |
| Crews | The rates of pay, the per diem and the hotels in `internal/workforce` | The world's own rates, with no year | None was read. The Airline Data Project has the cost of a cockpit for a block hour in 2019: $1,367 at a network carrier |
| Maintenance | A rate for each block hour by type, scaled from IATA's commentary for 2024 ($1,522 a flight hour across the fleet). The work on a defect is charged beside it | 2024 | None was read |
| Aircraft rent and value | Appraisers' figures in the trade press, by row | 2015 to 2026 | None was read |
| Airport charges | The Jacobs review of airport charges at 50 airports, and a level by region elsewhere | 2024 | None was read |
| Airspace | EUROCONTROL's formula and a unit rate | The rate has no year in the code | None was read |
| Handling | An estimate by the size of the aircraft and the kind of carrier | An estimate, with no year | No handler publishes a tariff |
| De-icing | $2,500, $5,000 or $10,000 for each de-icing, by the seats of the aircraft | See [noc.md](noc.md#de-icing) | None was read |
| A sale through a distribution system | $2.30 a segment with a full-content agreement, from the record of United States v. Sabre | 2019 | None was read. A fee of 2019 is low for 2025 |
| Card and payment | 2 % of the amount paid | 2025 | The figure is the newest |
| What the law owes a passenger | The amounts of the regulations in force | 2026 | The figure is the newest |
| Staff and overheads | Form 41 for 2019, brought to 2025 by the carriers' reports | 2025 | See the section above |

The lines of 2019 and the lines with no year are the weak ones. The
rate for staff and overheads takes up what they leave: it is the
published total for a seat-mile less the lines above, so a line that is
low leaves a higher rate, and the total stays at the published figure.
The split between the lines is then not an airline's, and
[the bridge](#the-bridge-to-an-airline) shows where.

## The bridge to an airline

The figures of this section are of before 30 December 2026, when the advance sales began to sell the fares of a round trip, the travellers of a market began to follow its fuel part, and the travellers of a month began to be for the seats of the month (known-defects.md, "Fixed").

On 25 December 2026 the recorded day ended with operating margins of
33 to 42 %: United 33.4 %, American 34.9 %, Delta 35.9 % and Southwest
42.2 %. The carriers' reports for 2025 have 8.0 %, 2.7 %, 9.2 % and
1.5 %. The work of 27 December 2026 found 4 causes by reading and 1
more by measuring, and this section has each with its size. Each
measure of this section was flown again on 27 December 2026 with
[the cabins](#cabins), and each figure is of those runs where the text
does not say that it is of before the cabins.

1. **The fare level had the taxes in it.** See
   [the taxes in the report's fare](#the-taxes-in-the-reports-fare). It
   is about 10 points of margin on the recorded day. That figure is
   worked out from the fares: the day was not flown at the old level.
2. **The costs were of 2019.** See
   [staff and overheads](#staff-and-overheads-that-the-world-does-not-model).
   It is 14 to 15 points.
3. **The rate for staff and overheads did not follow the models.** The
   same section has the events of a day and the version. A day paid for
   its events 2 times, which took about 2 points from its margin. An
   ultra-low-cost carrier paid 2 times until the events of a week were
   measured, which took 5 points from its margin.
4. **The day was a peak day.** In [a week](#a-week-of-money) of January
   the best day has 8 to 11 points more margin than the week, and a
   Saturday has 26 to 35 points less. A week of July has 8 to 18
   points more than a week of January.
5. **The fuel is of the world's day, and the fares were not.** The
   fares are of April 2025 to March 2026, when the Gulf Coast spot price
   had a mean of $2.23 a gallon. After the end of the record, on 17
   November 2026, the world draws the price from its seed. A world of
   seed 0 has $4.02 on 26 January 2027, and a world of seed 1 has $3.33.
   With no fuel part in a fare, the same week of January has 10 to 16
   points less margin at $3.32 to $3.56 than at $2.06 to $2.28. Before
   the cabins it had 13 to 21 points less at $4.00. This cause is part
   fixed. Since 27 December 2026 each fare has a
   [fuel part](#the-fuel-part-of-a-fare). In
   [the week with the fuel part](#a-week-of-money-with-the-fuel-part),
   Spirit has 11.3 of its 15.6 points again, Frontier 9.6 of 15.0,
   Southwest 4.7 of 9.8 and United 0.1 of 11.5. What is left has 3
   parts, and "Open: money" in [known-defects.md](known-defects.md) has
   the same 3. A traveller of a network carrier buys a lower class or
   does not fly: United loses 5.6 % of its passengers, and its revenue
   does not rise. A passenger of Southwest pays about half of the part:
   its fares for a passenger rise by $9 where the part is $18. And the
   part is worked out for 0.82 of the seats full, where the week has
   0.67 to 0.74 of them full: no carrier takes seats out when fuel
   costs more.

### The measure

`TestWhatAWeekOfMoneyIsOnAWorld` boots a world, sells the booking
windows of the days before that nobody flies, sells and writes the day,
and gives each flight its ground timetable from the name list to the
door. The plan of the day stays as the world drew it, with its delays,
its defects and its cancellations. No seat acts, nobody recovers a
cancelled flight, and no traveller books on the day. The scorecards are
read when each flight of the day has landed.

The recorded day in this measure is `thanksgiving.json` with American,
Delta, United and Southwest, 12,365 flights, sold to 0.85 as the hosted
day is, after the booking windows of 9 days. The flights of the regional
carriers have codes of their own in that file, and they are not in the
measure. The measure does not keep the record of the day's movements.

The day was flown 3 times on 27 December 2026. The first 2 runs were
before the cabins. The first had the default day of a world with no
record, 26 January 2027, on which a world of seed 0 has fuel at $4.02 a
gallon. The second had the date of the recorded day, 26 November 2025,
which is in the months of the fares and has the recorded price of
$2.05. The third run has the same date, with [the cabins](#cabins) and
with the events of a week out of each rate
([staff and overheads](#staff-and-overheads-that-the-world-does-not-model)).
It is the day to hold against the reports. On that date a carrier pays
$2.20 a gallon over 60 days, which is less than 1 step over the $2.12
of the months of the fares, so no fare has a
[fuel part](#the-fuel-part-of-a-fare). Its cabins are 0.78 to 0.81 full
at the door, where the hosted day had 0.87 with the travellers of the
day. The hosted recorded day has the day of its record, 26 November
2027 for a world that starts now, and $2.46.

With the cabins the 3 network carriers have 16.0 % fewer seats on the
same 8,143 flights: 1,249,900 where they had 1,487,220, which is 153
seats for a flight where it was 183. Southwest has 726,075 seats on its
4,222 flights, where it had 721,926. The run took 17 minutes.

In the second run 1 flight of the 12,365 had no name list: the list of
American 2337 from Columbus had 62 lines, and a message has 60 at the
most. That fault is fixed since then
([known-defects.md](known-defects.md#fixed)). The first run was on a
loaded machine, and fewer passengers reached its doors: its cabins
were 0.74 to 0.79 full.

### The recorded day, step by step

| Step | United | American | Delta | Southwest |
| --- | --- | --- | --- | --- |
| The hosted day of 25 December 2026, at a load of 0.87 | 33.4 % | 34.9 % | 35.9 % | 42.2 % |
| Before the cabins: the measure on 26 November 2025, with the base fares less the taxes | 23.3 % | 25.4 % | 26.1 % | 33.4 % |
| Before the cabins: and with the costs of 2025 | 8.1 % | 10.3 % | 11.1 % | 19.5 % |
| Before the cabins: and with the events of 1 day out of the rate | 10.2 % | 12.4 % | 13.2 % | 21.4 % |
| And with the cabins | 9.6 % | 11.1 % | 12.2 % | 22.4 % |
| And with the events of a week out of the rate | 9.3 % | 10.8 % | 11.9 % | 22.9 % |
| Before the cabins: the day of 26 January 2027, with fuel at $4.02 | 0.7 % | 3.3 % | 4.0 % | 10.9 % |
| The carrier's report for 2025 | 8.0 % | 2.7 % | 9.2 % | 1.5 % |

The rows 2, 3, 4 and 7 are of before the cabins, and a reader needs
them for the steps alone. No row is the measure at the old fare level:
that day was not flown, so the first row is the only figure from before
the change, and it is of another measure and a higher load. Row 4 is
the flown day of 26 November 2025 before the cabins, and the rows 2 and
3 are worked out from its scorecards and the basis of each rate: they
differ in the rate for staff and overheads alone. Row 7 is the first
run, which was flown with the rate of row 3, with the events taken out
of its rate by the same working.

Row 6 is the flown day with the cabins, of 27 December 2026. Row 5 is
worked out from it: its rate has the events of the first measured day,
0.42 and 0.33 cents. Worked out the same way, the day with the cabins
has 22.4 %, 24.0 %, 25.0 % and 34.3 % with the table of 2019, and
7.5 %, 9.0 %, 10.1 % and 20.4 % with the table of 2025 and no events
out of the rate. So the 2 steps keep their sizes with the cabins: 14 to
15 points for the costs of 2025, and about 2 points for the events.

The cabins take 0.6 to 1.3 points from a network carrier and give
Southwest 1.0 point: [the lines](#the-lines-of-the-recorded-day) say
where.

A network carrier's busiest day of the year, with the fares and the
fuel of the same months and the costs of 2025, ends at 9 to 12 %. The
reports have 3 to 9 % for the year.

### The lines of the recorded day

The `finance` tool gives a carrier this table as `bridge`: each line in
cents for a seat-mile, beside the figure of the airlines of its region
and its kind, with the year. The published figures are the carriers'
reports of the fourth quarter of 2025, each line over the carrier's
seat-miles: United, Delta and American as 1 sum for a network carrier,
and Southwest for a hybrid carrier. No report of an ultra-low-cost
carrier of the United States was read. A line that is more than a fifth
off is a finding. The table is of the day of 26 November 2025 with the
cabins, flown on 27 December 2026.

| Line, in cents for a seat-mile | United | American | Delta | Published for 2025 | Southwest | Published for 2025 |
| --- | --- | --- | --- | --- | --- | --- |
| Fares and extras, less refunds and miles earned | 17.81 | 18.77 | 19.21 | 16.69 | 18.47 | 14.18 |
| Partners and other | 1.50 | 1.64 | 1.63 | 1.47 | 1.63 | 1.31 |
| Cargo | 0 | 0 | 0 | 0.38 | 0 | 0.09 |
| Revenue | 19.30 | 20.41 | 20.84 | 18.54 | 20.10 | 15.59 |
| Fuel | 2.96 | 2.99 | 3.01 | 3.44 | 2.81 | 2.91 |
| Maintenance | 2.05 | 2.08 | 2.06 | 1.03 | 1.91 | 0.68 |
| Aircraft | 1.71 | 1.64 | 1.57 | 1.00 | 1.33 | 0.87 |
| Airports and airspace | 1.25 | 1.25 | 1.35 | 1.17 | 0.99 | 1.21 |
| Selling | 0.57 | 0.60 | 0.62 | 0.71 | 0.55 | none |
| Crews | 1.87 | 1.78 | 1.71 | none | 2.05 | none |
| Ground handling | 1.05 | 1.15 | 1.20 | none | 0.79 | none |
| Events of the day | 0.58 | 0.48 | 0.30 | none | 0.36 | none |
| Staff and overheads | 5.42 | 6.16 | 6.45 | none | 4.52 | none |
| Each line with no published figure | 8.92 | 9.58 | 9.66 | 8.74 | 8.27 | 9.68 |
| Cost | 17.45 | 18.14 | 18.27 | 17.24 | 15.31 | 15.35 |
| Cost without fuel, beside the table at the carrier's haul | 14.49 beside 14.17 | 15.15 beside 14.99 | 15.26 beside 15.27 | | 12.50 beside 12.57 | |
| Seats full at the door | 0.804 | 0.782 | 0.812 | 0.832 | 0.788 | 0.774 |

**What the cabins did to each line.** The flights are the same, and an
aircraft of a network carrier has 16 % fewer seats. The table gives
United before the cabins and with them. American and Delta moved as
United did. Southwest has 1 cabin, and each line of its cost moved by
less than 0.02 cents, but for staff and overheads: that line is 0.06
cents lower with the events of a week.

| Line of United | Before the cabins | With the cabins | Why |
| --- | --- | --- | --- |
| Fares and extras | 17.62 | 17.81 | The revenue for a passenger is 1.4 % higher |
| Partners and other | 1.42 | 1.50 | 10 % less money over 15 % fewer seat-miles |
| Fuel | 2.56 | 2.96 | The same money over fewer seat-miles: 16 % more |
| Maintenance | 1.75 | 2.05 | The same, 17 % more |
| Aircraft | 1.46 | 1.71 | The same, 17 % more |
| Ground handling | 0.89 | 1.05 | The same, 18 % more: the handler is paid for a flight |
| Crews | 1.72 | 1.87 | 7 % less money: the cabin crew follow the seats |
| Airports and airspace | 1.22 | 1.25 | 12 % less money: an airport charges for each passenger |
| Selling | 0.57 | 0.57 | It goes with the passengers |
| Events of the day | 0.51 | 0.58 | 3 % less money. A downgrade is a new part |
| Staff and overheads | 6.34 | 5.42 | The rate is the table less the lines above, and they rose |
| Cost without fuel | 14.46 | 14.49 | The rate keeps it at the table |
| Cost | 17.01 | 17.45 | The fuel |
| Revenue | 19.04 | 19.30 | |
| Margin | 10.2 % | 9.3 % | 0.6 points are the cabins and 0.3 the events of a week |

The findings, each a line that is more than a fifth off:

- **Maintenance is 2 times the reports' line for the network carriers,
  and 181 % over for Southwest.** The reports' line is materials and
  outside repairs, and the wages of an airline's own mechanics are in
  its salaries. The world's rate is all of the cost, scaled from IATA's
  figure for the fleets of the world, which have wide-bodies. No page
  gave the wages of the mechanics, so the part that is a fault is not
  known. Before the cabins the line was 70 % over for the network
  carriers: the rate is for a block hour, and the seats are fewer. The
  work on defects is 0.05 to 0.07 cents of the line. Open.
- **Aircraft are 57 to 71 % over, and 53 % over for Southwest.** The
  world's line has the interest on the aircraft that a carrier owns. An
  airline's operating expenses leave interest out: United paid $1,373
  million of it in 2025, which is 0.42 cents for a seat-mile. The
  scorecard's margin is therefore after a part of the interest, and an
  operating margin is before it. The world also rents each leased
  aircraft at the rate of a new lease. Before the cabins the line was 33
  to 54 % over. Open.
- **Southwest's revenue is 29 % over its report.** Its fares and extras
  are 30 % over and its partners 24 % over. Its travellers pay 0.96 of
  the report's line in the calibration, and Southwest's own fare of
  2025, $190.41 for 1,040 miles, is 0.96 of the line with its taxes. So
  the fare of a trip is right. The seat-mile earns more because a
  passenger of the world flies about 1 flight: the haul of a Southwest
  passenger is 1,040 miles and its flights are 780 miles. The recorded
  day is also a peak day. Open.
- **United's selling is 20 % under.** It is 0.57 cents beside 0.71,
  with a booking fee of 2019. American is 16 % under and Delta 13 %.
- **Cargo and the regional carriers** are lines of the reports that the
  measure has none of.

**Fuel is no longer a finding.** Before the cabins the fuel of the
network carriers was 24 to 26 % under the reports. It is 12 to 14 %
under with the cabins. The price is that of the fare year, so this is
the fuel that an aircraft burns. The world's United burns about 1.25
gallons for 100 seat-miles, where it burned about 1.1 before the
cabins. United's report has 1.41, with the flights of its regional
carriers and its long flights. The world's Southwest is 4 % under
Southwest's report, which has 1 type of aircraft and 1.20 gallons.

The other lines that are within a fifth: the fares and extras of the
network carriers are 7 to 15 % over the reports, on a peak day of
domestic flights. American's domestic passenger revenue for a seat-mile
was 17.57 cents in 2025. The partners of the programme are 1.50 to 1.64
cents beside 1.47: they are 8 % of revenue here, and the other revenue
of the 3 reports is 7.9 % of theirs without Delta's refinery. Airports
and airspace are 7 to 16 % over the reports for the network carriers,
and 18 % under for Southwest: a low-cost carrier pays 65 % of the
published charge in the world, which is an estimate. The cost of each
carrier is within 6 % of its reports, and its cost without fuel within
3 % of the table.

### A week of money

The figures of this section are of before 30 December 2026, when the advance sales began to sell the fares of a round trip, the travellers of a market began to follow its fuel part, and the travellers of a month began to be for the seats of the month (known-defects.md, "Fixed").

A recorded day is the busiest day of a year. A week has quiet days, so
the measure flies a week, Monday to Sunday, and each day has the flights
of its day of the week and the travellers of its date
([the calendar](#the-calendar)). The world is the test world of the
United States with 4 of its 12 carriers: United for the network
carriers, Southwest for the hybrid carriers, and Spirit and Frontier for
the ultra-low-cost carriers. A carrier's booking windows are sold to its
own travellers, so its week is the same with the other 8 carriers and
without them. Each day is sold to 0.82 after the booking windows of 21
days, and is flown in a process of its own.

Each table of this section is of 27 December 2026, with the cabins: the
layouts of [cabins](#cabins) and the calibration with them. A day took
5 to 10 minutes. Each rate for staff and overheads has the events of a
week out of it
([staff and overheads](#staff-and-overheads-that-the-world-does-not-model)).
The week of January 2026 gave those figures, so its 7 days were flown
with the first figures: 0.42 and 0.33 cents, and none for an
ultra-low-cost carrier. Its line of staff and overheads is worked out
again with the new figures, from the basis of each rate that the
`finance` tool shows. So is the Monday of the week of January 2027. The
Monday of the week of January 2026 was then flown again with the new
figures, and each figure of its 4 rows is the worked figure, to the
cent.

The week was flown at 3 dates of the world. 2 are in the months of the
fares, with the recorded price of fuel: a week of July 2025 and a week
of January 2026, which are the months with the most and the fewest
travellers. The third is 25 to 31 January 2027, the week of the default
day of a world that starts now, with the price that the test world
draws from its seed, which is seed 1. In the tables of this section no
fare of that week has a [fuel part](#the-fuel-part-of-a-fare): each
carrier has the lever `fuelfares` at off, so that the 2 weeks of January
differ in the fuel alone.
[The week with the fuel part](#a-week-of-money-with-the-fuel-part) has
the same week at the autopilot's rule. Each cell is the operating margin
of the day and the share of the seats that are full at the door. The
travellers of a date are a share of those of an ordinary day.

| Day | Travellers | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- | --- |
| Monday 14 July 2025 | 1.143 | $2.21 | 17.4 % at 0.853 | 30.1 % at 0.820 | 29.8 % at 0.899 | 30.0 % at 0.909 |
| Tuesday | 0.935 | $2.23 | 2.2 % at 0.754 | 16.8 % at 0.766 | 7.0 % at 0.801 | 8.7 % at 0.803 |
| Wednesday | 0.987 | $2.22 | 6.8 % at 0.772 | 21.9 % at 0.784 | 13.8 % at 0.836 | 14.8 % at 0.837 |
| Thursday | 1.154 | $2.29 | 17.1 % at 0.856 | 30.4 % at 0.823 | 30.8 % at 0.901 | 30.9 % at 0.911 |
| Friday | 1.190 | $2.28 | 15.2 % at 0.858 | 29.0 % at 0.829 | 30.5 % at 0.916 | 29.9 % at 0.923 |
| Saturday | 1.062 | $2.28 | -9.0 % at 0.790 | 11.7 % at 0.805 | 8.3 % at 0.894 | 9.5 % at 0.904 |
| Sunday 20 July 2025 | 1.266 | $2.28 | 7.7 % at 0.846 | 25.5 % at 0.828 | 29.4 % at 0.931 | 29.7 % at 0.931 |
| The week | | | 9.3 % at 0.820 | 24.5 % at 0.809 | 22.9 % at 0.883 | 23.4 % at 0.889 |

| Day | Travellers | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- | --- |
| Monday 26 January 2026 | 0.911 | $2.06 | 12.1 % at 0.763 | 24.4 % at 0.759 | 15.0 % at 0.778 | 16.5 % at 0.778 |
| Tuesday | 0.754 | $2.14 | -4.7 % at 0.645 | 8.8 % at 0.663 | -8.5 % at 0.655 | -5.4 % at 0.661 |
| Wednesday | 0.789 | $2.19 | -0.1 % at 0.663 | 14.6 % at 0.681 | -0.7 % at 0.683 | 1.6 % at 0.693 |
| Thursday | 0.918 | $2.25 | 12.5 % at 0.768 | 24.5 % at 0.765 | 14.9 % at 0.783 | 17.1 % at 0.787 |
| Friday | 0.922 | $2.28 | 7.7 % at 0.758 | 21.2 % at 0.761 | 12.1 % at 0.792 | 15.3 % at 0.796 |
| Saturday | 0.763 | $2.28 | -34.2 % at 0.614 | -9.9 % at 0.654 | -22.2 % at 0.696 | -20.1 % at 0.695 |
| Sunday 1 February 2026 | 0.973 | $2.28 | -1.1 % at 0.762 | 16.4 % at 0.775 | 11.6 % at 0.846 | 13.4 % at 0.857 |
| The week | | | 1.1 % at 0.713 | 16.0 % at 0.725 | 5.2 % at 0.749 | 7.7 % at 0.755 |

| Day | Travellers | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- | --- |
| Monday 25 January 2027 | 0.911 | $3.32 | 2.3 % at 0.763 | 16.0 % at 0.759 | 1.6 % at 0.778 | 3.7 % at 0.778 |
| Tuesday | 0.754 | $3.33 | -16.0 % at 0.645 | -1.0 % at 0.663 | -25.0 % at 0.655 | -21.1 % at 0.661 |
| Wednesday | 0.789 | $3.35 | -11.1 % at 0.663 | 5.1 % at 0.681 | -16.6 % at 0.683 | -13.6 % at 0.693 |
| Thursday | 0.918 | $3.38 | 2.9 % at 0.768 | 16.3 % at 0.765 | 1.7 % at 0.783 | 4.4 % at 0.787 |
| Friday | 0.922 | $3.56 | -2.5 % at 0.758 | 12.5 % at 0.761 | -1.6 % at 0.792 | 2.3 % at 0.796 |
| Saturday | 0.763 | $3.56 | -49.1 % at 0.614 | -22.0 % at 0.654 | -41.6 % at 0.696 | -38.8 % at 0.695 |
| Sunday 31 January 2027 | 0.923 | $3.56 | -16.8 % at 0.736 | 3.2 % at 0.748 | -7.2 % at 0.811 | -5.4 % at 0.813 |
| The week | | | -10.4 % at 0.709 | 6.2 % at 0.721 | -10.4 % at 0.744 | -7.4 % at 0.748 |

The table of the weeks has each margin with the share of the seats that
are full.

| Week | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- |
| 14 to 20 July 2025 | $2.21 to $2.29 | 9.3 % at 0.820 | 24.5 % at 0.809 | 22.9 % at 0.883 | 23.4 % at 0.889 |
| 26 January to 1 February 2026 | $2.06 to $2.28 | 1.1 % at 0.713 | 16.0 % at 0.725 | 5.2 % at 0.749 | 7.7 % at 0.755 |
| 25 to 31 January 2027, with no fuel part | $3.32 to $3.56 | -10.4 % at 0.709 | 6.2 % at 0.721 | -10.4 % at 0.744 | -7.4 % at 0.748 |
| 25 to 31 January 2027, with the fuel part | $3.32 to $3.56 | -10.3 % at 0.669 | 10.9 % at 0.723 | 0.9 % at 0.738 | 2.2 % at 0.740 |
| A year, as an estimate from the first 2 weeks | | 6.1 % | 21.2 % | 16.4 % | 17.6 % |
| The carrier's report for 2025 | | 8.0 % | 1.5 % | none read | none read |

What the weeks show:

- **A week is not a busy day.** In the week of January 2026 the best
  day of each carrier has 8 to 11 points more margin than its week. A
  Saturday has 26 to 35 points less: it has 0.76 of the travellers, at
  the fares of leisure travellers, and 9 flights in 10 of a busy day.
- **The months.** The week of July has 8 points more margin than the
  week of January for United and Southwest, and 16 to 18 points more for
  Frontier and Spirit. The seats are 0.81 to 0.89 full in July and 0.71
  to 0.76 in January.
- **The fuel.** From Monday to Saturday the 2 weeks of January have the
  same passengers and the same revenue, to the cent: each day has the
  travellers of its day of the week, and no fare of these tables has a
  fuel part. The Sundays differ: 1 February 2026 has 0.973 of the
  travellers of an ordinary day, and 31 January 2027 has 0.923. With
  fuel at $3.32 to $3.56 in place of $2.06 to $2.28, the margin of the
  week is 10 to 12 points lower for Southwest and United, and 15 to 16
  points lower for Frontier and Spirit, whose fuel is a larger part of a
  lower revenue. Over the 6 days with the same travellers it is 9 to 11
  and 14 to 15 points lower.
- **A network carrier in the months of the fares earns a little less
  than an airline earns.** United has 1.1 % in a week of January and
  9.3 % in a week of July, and the estimate of its year is 6.1 %.
  United's report for 2025 has 8.0 % at a load of 0.822.
- **A hybrid carrier earns too much.** Southwest has 16.0 % and 24.5 %
  in the 2 weeks, and its report for 2025 has 1.5 % for the year. Its
  revenue for a seat-mile is the finding of the recorded day too.
- **An ultra-low-cost carrier earns money in January now.** Spirit has
  5.2 % and Frontier 7.7 %. With the events of 1 day out of the rate,
  and none for their kind, they had 0.0 % and 2.6 %.
- **A world that starts now loses money in January.** With the fuel of
  its own date United has -10.4 % in the week of January 2027 with no
  fuel part, and -10.3 % with it. With the fuel part Southwest has
  10.9 %, Spirit 0.9 % and Frontier 2.2 %.

**What the cabins did to a week.** Before the cabins, with the
events of 1 day out of the rate, the week of January 2026 had 2.3 %,
15.2 %, -0.5 % and 2.2 %, at 0.718, 0.741, 0.771 and 0.775 of the seats
full. With the cabins and the same events it has 1.5 %, 15.4 %, 0.0 %
and 2.6 %: the cabins and their calibration move no carrier's week by 1
point, and 0.005 to 0.022 fewer of the seats are full. The events of a
week then give Spirit 5.2 points and Frontier 5.1, give Southwest 0.6
and take 0.4 from United. Before the cabins the week of July 2025 had
9.9 %, 23.1 %, 17.4 % and 18.1 %, and the week of January 2027 with no
fuel part -7.9 %, 5.4 %, -16.5 % and -12.8 %. The estimate of the year
was 6.9 %, 20.0 %, 10.8 % and 12.2 %. Before the cabins the week of
January 2027 was also flown with the fuel of a world of seed 0, $3.93
to $4.08 a gallon: it had -11.2 %, 2.2 %, -21.7 % and -17.8 %. That
week was not flown again.

**A year, as an estimate.** January has 0.854 of the travellers of a
mean month and July 1.105, and each other month is between them
([the calendar](#the-calendar)). The estimate gives each month the
revenue and the cost of a week between the 2 measured weeks, by the
month's count of travellers, and adds the 12 months by their days. It
is an estimate: 2 weeks are measured, the travellers of a month differ
in more than their count, and the schedule of the world has no season.

### Carriers outside the United States

The figures of this section are of before 30 December 2026, when the advance sales began to sell the fares of a round trip, the travellers of a market began to follow its fuel part, and the travellers of a month began to be for the seats of the month (known-defects.md, "Fixed").

On 27 December 2026 a closed day of a European world had each carrier
at a loss of 50 to 120 % of its revenue. The fares of Europe are 0.60 of
the fare line, and the rate for staff and overheads brought each
carrier's cost to the table of the United States. The table now has a
share for the region and the kind of a carrier, and the bridge holds a
carrier against the reports of airlines of its region.

**What the carriers publish.** Each figure is from a carrier's report,
read on 27 December 2026. The reports of Lufthansa Group, Air
France-KLM, Copa, LATAM and Azul are for the calendar year 2025.
easyJet's year ends on 30 September 2025 and Ryanair's on 31 March
2026. A cost is brought to US cents for a seat-mile
at 1.13 dollars for a euro and 1.3188 for a pound, which are the means
of 2025 of the European Central Bank. It is brought to the table's haul
of 1,152 miles as the table does it: times the square root of the
carrier's haul over 1,152. The haul is the sector length where the
report has one, and a passenger's mean trip where it has not.

| Carrier | Kind | Haul, miles | Cost without fuel for a seat-mile | At the table's haul | Share of the table |
| --- | --- | --- | --- | --- | --- |
| Lufthansa Group, passenger airlines | Network | 1,297, a passenger's trip | 12.77 cents | 13.55 | 0.955 |
| Air France-KLM | Network | 1,773, a passenger's trip | 11.27 cents | 13.98 | 0.986 |
| easyJet | Hybrid | 803 | 9.47 cents | 7.90 | 0.76 |
| Ryanair | Ultra-low-cost | 790 | 5.00 cents | 4.14 | 0.61 |
| Copa | Network | 1,242 | 5.8 cents | 6.02 | 0.42 |
| LATAM | Network | 1,025, a passenger's trip | 7.89 cents | 7.44 | 0.52 |
| Azul | Hybrid | 800 | 7.08 cents | 5.90 | 0.57 |

- **Lufthansa Group.** Its passenger airlines spent 30,688 million euros
  in 2025, of it 6,922 million on fuel, over 338,552 million
  seat-kilometres (report.lufthansagroup.com, "Passenger Airlines
  business segment"). Its own measure is 6.7 cents without fuel and
  emissions trading.
- **Air France-KLM.** Its unit cost is 8.10 euro cents for a
  seat-kilometre, and its fuel 6,406 million euros over 336,521 million
  seat-kilometres (the release of 19 February 2026, as stocktitan.net
  reproduces it).
- **easyJet.** Its airline's headline cost without fuel is 4.46 pence
  for a seat-kilometre in the year to 30 September 2025, at a sector of
  1,293 km (the results announcement, as proactiveinvestors.com
  reproduces it). The measure has its finance charges.
- **Ryanair.** Its Form 20-F for the year to 31 March 2026 has 13,170.1
  million euros of expenses, of it 5,418.6 million of fuel, 208.4
  million passengers, a load factor of 94 % and a sector of 790 miles
  (sec.gov). It gives no seat-kilometres: they are worked out as
  281,900 million.
- **Copa, LATAM and Azul.** Their reports for 2025 have the cost
  without fuel as 5.8 US cents for a seat-mile, 4.9 US cents for a
  seat-kilometre and 24.60 centavos for a seat-kilometre at 5.59 reais
  for a dollar (sec.gov, and stocktitan.net for LATAM).
- **No figure.** Volaris has 5.58 US cents for a seat-mile and no
  sector length. No report of a carrier of Asia, the Middle East, Africa
  or Oceania had its cost without fuel on a page that was read: the
  reports of Qantas, Cathay Pacific, IndiGo, Emirates and Kenya Airways
  are files. Wizz Air, IAG and Jet2 were read in summaries only.

The share of a network carrier of Europe is the mean of the 2 groups,
0.97, and that of Latin America the mean of Copa and LATAM, 0.47. A
share with no report is the share of the region's fares, which is an
estimate and the world's own.

A carrier whose own report was read has its own share, since 1 January
2027: the network airlines of Lufthansa Group (Lufthansa, Swiss,
Austrian and Brussels Airlines) have 0.955, and Air France and KLM
have 0.986. Each other network carrier of Europe has the mean, 0.97.
The scorecard of a carrier has the share and where it is from
(`cost_share`, `cost_share_from`): the carrier's own report, the
reports of the carriers of its region, or an estimate. A margin whose
share is an estimate is an estimate.

What is read and what is an estimate, for a network carrier:

| Region | Cost share of the table | Where it is from | Fare factor of a market inside the region | What it is |
| --- | --- | --- | --- | --- |
| North America | 1 | the table is of the carriers of the United States | 1 | the line of the fare report of the United States |
| Europe | 0.955, 0.986, and 0.97 for each other | the reports of Lufthansa Group and Air France-KLM | 0.60 | an estimate, held against the reports of easyJet and Lufthansa Group in a measure |
| Latin America | 0.47 | the reports of Copa and LATAM | 0.70 | an estimate |
| Middle East | 0.75 | an estimate: the fare factor | 0.75 | an estimate |
| Oceania | 0.80 | an estimate: the fare factor | 0.80 | an estimate |
| Asia | 0.55 | an estimate: the fare factor | 0.55 | an estimate |
| Africa | 0.90 | an estimate: the fare factor | 0.90 | an estimate |

A market between 2 regions has the line of the United States at its
length, with the factor 1. No report gave that line: the fare report of
the United States has no such market.

**A day of 4 carriers of Europe.** The measure flew Lufthansa, Air
France, easyJet and Transavia France of a European world, sold to 0.85,
on the world's default day of 26 January 2027. The world has seed 1,
and its reference price of fuel is $3.33 a gallon. Each figure is of 27
December 2026, with the cabins.

The world was compiled again for these runs, with the cabins, from the
United Kingdom, France, Germany and Spain. It has 25 carriers and 5,628
flights, and the 4 carriers have 2,157 of them. The file of before the
cabins had 20 carriers and 5,545 flights: the compiler now gives 5
small carriers more, with 83 flights. The flights of the 4 carriers are
the same. An Airbus A320 of a network carrier has 150 seats where it
had 180, and an A321 has 190 where it had 220. Lufthansa has 30,700
seats where it had 35,380, and Air France 32,000 where it had 37,280:
13 and 14 % fewer. easyJet and Transavia France have 1 cabin and the
seats of before. The world has 893,160 seats where it had 958,040.

The day was flown 2 times: with no
[fuel part](#the-fuel-part-of-a-fare) in a fare, and with the fuel part
at the autopilot's rule, which is the world as it starts. The first
column of margins is worked out from the run with no fuel part, with
the table of the United States in each rate.

| Carrier | Kind | Flights | Haul, miles | Seats full, with the fuel part | Margin with the table of the United States | Margin with the share of Europe | And with the fuel part |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Lufthansa | Network | 250 | 577 | 0.792 | -30.8 % | -27.9 % | -26.0 % |
| Air France | Network | 256 | 413 | 0.806 | -18.5 % | -15.7 % | -15.6 % |
| easyJet | Hybrid | 1,256 | 746 | 0.853 | -27.0 % | -4.9 % | 1.3 % |
| Transavia France | Hybrid | 395 | 1,295 | 0.860 | -51.1 % | -25.6 % | -16.0 % |

The 2 network carriers move little with the share: it is 0.97. easyJet
earns money with the fuel part, and each other carrier loses money. The
lines of the bridge say where, in US cents for a seat-mile, on the day
with the fuel part.

| Line | Lufthansa | Air France | The 2 groups, 2025 | easyJet | Transavia France | easyJet, 2025 |
| --- | --- | --- | --- | --- | --- | --- |
| Revenue | 20.45 | 25.06 | 17.13 | 14.42 | 9.63 | 13.69 |
| Fuel | 5.04 | 5.55 | 3.59 | 3.98 | 3.71 | 3.57 |
| Airports, airspace and ground handling | 7.76 | 8.09 | 2.60 | 3.65 | 2.10 | 4.24 |
| Aircraft | 3.09 | 3.29 | 1.33 | 1.75 | 1.42 | 1.15 |
| Maintenance | 2.33 | 2.55 | 1.55 | 1.77 | 1.53 | 0.72 |
| Crews | 1.48 | 2.24 | none | 1.26 | 1.17 | 1.89 |
| Events of the day | 2.43 | 1.52 | none | 1.07 | 0.55 | none |
| Staff and overheads | 3.09 | 4.93 | none | 0.29 | 0.46 | none |
| Cost | 25.91 | 29.08 | 16.62 | 14.23 | 11.23 | 13.03 |

What the lines say:

- **The fares of Europe hold for easyJet.** With no fuel part its
  revenue is 13.52 cents, 1 % under easyJet's report, at 0.851 of its
  seats full where easyJet has 0.898. With the fuel part it is 5 %
  over: easyJet paid about $2.30 a gallon in the year of its report.
  The factor of 0.60 was not changed.
- **A network carrier earns more than Lufthansa's flights of Europe.**
  The world's Lufthansa has 12.6 euro cents for a passenger-kilometre
  with no fuel part, and 13.1 with it. Lufthansa's traffic region of
  Europe has 11.89, which is 9.68 cents for a seat-kilometre at 0.814
  of its seats full. The world's fares are 6 % over with no fuel part,
  and the factor was not changed on 1 carrier.
- **A network of Europe alone loses money, in the world and by the
  reports.** The world's Lufthansa flies 577 miles and has no long
  flights in this test world. The 2 groups are of 1,297 and 1,773 miles,
  so their published lines for a seat-mile are far under those of a
  short network. Lufthansa Group's whole cost is 9.06 euro cents for a
  seat-kilometre, and its flights of Europe earn 9.68 at less than half
  the haul. No report gives the cost of the flights of Europe alone.
- **The cabins cost a network carrier of Europe.** An aircraft of
  Lufthansa has 13 % fewer seats and the costs of before. Its fuel is
  5.04 cents for a seat-mile where it was 4.36, its aircraft 3.09 where
  they were 2.63, and its cost 25.91 where it was 24.80. A network
  carrier in Europe has American's narrow-body here: 12 seats in front
  on an A320. An airline of Europe has economy seats with the middle
  seat free in front, and moves the curtain by the demand
  ([cabins](#cabins)). Open.
- **The airports are true for easyJet and high for Lufthansa.** The
  world's easyJet pays 14 % less than easyJet's report for airports,
  airspace and handling. The world's Lufthansa pays 50 euros for a
  passenger: 31 of airport charges, 7 of airspace and 12 of handling.
  Lufthansa Group reports 38 euros of fees and charges for a passenger
  on all its flights. The charges of Frankfurt are from the review of
  airport charges, and no fault was found in them.
- **Transavia France earns a fifth too little.** Its revenue is 9.63
  cents at 1,295 miles, and 8.90 with no fuel part. Transavia's report
  has 6.64 euro cents for a seat-kilometre, which is 12.07 US cents, at
  1,099 miles. The fare line of the United States falls faster with
  distance than the fares of 2 European reports do. Open.
- **The aircraft line is high for each carrier.** It is 52 % over
  easyJet's depreciation for easyJet, as it is 53 to 71 % over for the
  carriers of the United States. The world rents at the rate of a new
  lease and charges interest on the aircraft that a carrier owns. Open:
  no page gave a rate to set.
- **What the law owes is 4 times what Lufthansa reports.** The world's
  Lufthansa pays 1.09 cents for a seat-mile under Regulation 261, which
  is 8 dollars for a passenger. Lufthansa Group reports 229 million
  euros for flight irregularities in 2025, which is 1.70 euros for a
  passenger. In the measure nobody recovers a cancelled flight, and each
  passenger who is owed is paid. Open: a run with the autopilot must
  measure it before a rate is changed.
- **The events of a day cost more in Europe.** The rate takes out the
  events of a week of carriers of the United States. The events of this
  day cost Lufthansa 4.8 times that figure at its haul, Air France 2.5
  times, easyJet 2.1 times and Transavia France 1.4 times. Open.
- **The fuel is of January 2027.** A station of Europe pays $3.68 a
  gallon. easyJet paid 761 dollars for a tonne in its year, which is
  about $2.30 a gallon. At that price the fuel line is about a third
  less. With no fuel part in a fare, that is 10 points of margin for
  easyJet, 7 to 8 for Lufthansa and Air France, and 14 for Transavia
  France. That is an estimate.

No fault of a model was fixed in this step. The table by region was
the fault, and it is fixed. Each other line is true by a published
figure, or is an estimate that no page gave a better figure for.

**The owner's day, 8 carriers of a world of each region.** On 1 January
2027 the day of 26 January 2027 was held line by line for British
Airways, Lufthansa and KLM, which lose 5 to 11 % there, beside Emirates,
Qantas and United, which earn. The figures are US cents for a
seat-mile, at $3.33 a gallon and a fill of 0.85.

| Line | British Airways | Lufthansa | KLM | Emirates | Qantas | United |
| --- | --- | --- | --- | --- | --- | --- |
| Mean haul, miles | 2,702 | 1,999 | 3,556 | 3,346 | 2,300 | 1,989 |
| Seats full | 0.779 | 0.757 | 0.769 | 0.772 | 0.778 | 0.786 |
| Revenue | 13.51 | 14.64 | 13.37 | 13.97 | 14.37 | 16.92 |
| Fuel, less hedges | 5.14 | 5.25 | 5.50 | 4.97 | 4.93 | 5.05 |
| Cost without fuel | 9.57 | 10.96 | 8.49 | 6.87 | 8.35 | 11.38 |
| Of it, staff and overheads | 1.41 | 2.58 | 1.14 | 0.00 | 0.33 | 3.84 |
| Cost | 14.71 | 16.20 | 13.98 | 11.84 | 13.27 | 16.43 |
| Margin | -8.9 % | -10.7 % | -4.6 % | 15.3 % | 7.6 % | 2.9 % |

What the lines say:

- **Emirates and Qantas earn by an estimate.** Their cost without fuel
  is 0.75 and 0.80 of the table, which is the fare factor of a market
  inside their region. 96 % of Emirates' seat-miles and 61 % of Qantas'
  are on markets between 2 regions, where the fare factor is 1. KLM has
  1.62 cents more cost without fuel than Emirates at the same haul.
  With the share of Europe, Emirates has 6.7 % and Qantas -4.2 %. The
  2 shares were not changed: no report of the 2 carriers was read on a
  page, and 1 estimate in the place of another is no gain.
- **A long flight earns less than the reports.** Lufthansa's flights
  to the Americas report 8,673 million euros on 95,447 million revenue
  seat-kilometres and 12,715 thousand passengers: 16.5 US cents for a
  passenger-mile and 771 dollars for a passenger, on a trip of 4,665
  miles. The world's Lufthansa has 13.2 cents and 533 dollars on long
  flights of 4,106 miles. A market between 2 regions has the line of
  the fare report of the United States, which has no such market. Open.
- **The seats are less full than a report's.** Lufthansa Group reports
  0.832, and the 3 carriers fly 0.757 to 0.779. 7 points are 9 % of
  the revenue. At $1.97 a gallon the same day gave British Airways
  -4.7 %, Lufthansa -6.4 % and KLM -0.8 %. No carrier of the world
  answers the price of fuel with fewer seats or other fares. Open.
- **The fuel is of the owner's day.** It is 5.14 to 5.50 cents where
  Lufthansa Group's report has 3.72 (6,922 million euros on 338,552
  million seat-kilometres). The fuel part of the fares brings 1.53 to
  1.62 cents of it back.
- **The flights inside Europe of a network carrier lose money, in the
  world and by the reports.** Lufthansa Group's whole cost is 9.06 euro
  cents for a seat-kilometre on a trip of 1,297 miles, and its flights
  of Europe earn 9.68 on a trip of 622 miles. The long flights pay for
  them. The figures of the fill for 1 flight do not show this: a leg
  has its part of a through fare by its distance, and a report gives a
  short leg more.

What the carriers report, each for 2025 or its year to 2025:

| Carrier | Margin | Seats full | Where it was read |
| --- | --- | --- | --- |
| Lufthansa Group, passenger airlines | 3.6 % | 0.832 | the group's annual report, on its pages |
| Emirates | 14.9 % | 0.789 | a search excerpt; the costs were not read |
| British Airways | 15.2 % | not read | a search excerpt of its group's results |
| Air France-KLM | 6.1 % | 0.872 | a search excerpt of the group's results |
| Qantas Group | 11.1 % | 0.847 | a search excerpt of the group's report |
| Air Canada | 4.1 % | not read | a search excerpt of its results |
| United | 8.0 % | 0.822 | its results as filed |
| WestJet | not read | not read | it publishes no report |

The model has 1 cost share and 1 fare factor for a region and a kind.
Nothing in it makes British Airways another carrier than Lufthansa,
and British Airways reports 15 % where Lufthansa's airlines report 4 %.

The same 8 carriers with the carriers' own shares, flown on 30 January
with the economy of 26 January 2027 and of 26 January 2026. The first
has fuel at $3.33 a gallon and 9 steps of the fuel part. The second has
$2.06, of which the carriers pay $1.97, and no step.

| Carrier | Margin at $3.33 | Seats full | Margin at $2.06 | Seats full | Its report |
| --- | --- | --- | --- | --- | --- |
| Air Canada | -0.6 % | 0.753 | 5.8 % | 0.805 | 4.1 % |
| United | 2.8 % | 0.787 | 7.8 % | 0.821 | 8.0 % |
| British Airways | -9.9 % | 0.778 | -4.8 % | 0.825 | 15.2 % |
| Lufthansa | -9.7 % | 0.757 | -5.1 % | 0.798 | 3.6 % |
| KLM | -6.3 % | 0.769 | -1.8 % | 0.806 | 6.1 %, its group |
| Emirates | 15.2 % | 0.773 | 22.5 % | 0.824 | 14.9 % |
| Qantas | 7.6 % | 0.779 | 11.5 % | 0.818 | 11.1 % |
| WestJet | 13.0 % | 0.802 | 17.5 % | 0.837 | not read |

At the price of fuel of the reports' year the carriers of North America
and Qantas are within 2 points of their reports. The 3 network carriers
of Europe are 8 to 20 points under theirs, and Emirates is 8 over. The
own share moved Lufthansa from -10.8 to -9.7 % and KLM from -5.3 to
-6.3 % at $3.33; no other figure of the day moved.

Air Canada, the owner's example: between the 2 prices its fuel is 2.01
cents more for a seat-mile (3.01 and 5.02) and its revenue 1.03 more
(14.12 and 15.15), with 5 points fewer seats full. That is the whole of
5.8 % against -0.6 %.

### A week of money with the fuel part

The figures of this section are of before 30 December 2026, when the advance sales began to sell the fares of a round trip, the travellers of a market began to follow its fuel part, and the travellers of a month began to be for the seats of the month (known-defects.md, "Fixed").

On 27 December 2026 each fare got a
[fuel part](#the-fuel-part-of-a-fare). The measure of
[a week of money](#a-week-of-money) flew the week of 25 to 31 January
2027 2 times with the world's own seed, which is seed 1. In the first
week each carrier has the lever `fuelfares` at off. In the second each
has the autopilot's rule. The 4 carriers pay $3.47 to $3.49 a gallon
over 60 days in that week, against $2.12 in the months of the fares:
9 steps, which is $1.35. A cell is the operating margin of the day, the
share of the seats that are full at the door, and the fares of the day
for each passenger who flew. Each table of the 2 weeks is of 27
December 2026, with the cabins.

A run of this measure has no noise. With the lever at off, each day
from Monday to Saturday has the passengers and the revenue of the same
day of the week of January 2026, to the cent. The 2 days have the same
travellers, and the price of fuel moves no fare when the lever is at
off.

With no fuel part:

| Day | Travellers | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- | --- |
| Monday 25 January 2027 | 0.911 | $3.32 | 2.3 % at 0.763, $268 | 16.0 % at 0.759, $187 | 1.6 % at 0.778, $139 | 3.7 % at 0.778, $137 |
| Tuesday | 0.754 | $3.33 | -16.0 % at 0.645, $271 | -1.0 % at 0.663, $182 | -25.0 % at 0.655, $132 | -21.1 % at 0.661, $129 |
| Wednesday | 0.789 | $3.35 | -11.1 % at 0.663, $270 | 5.1 % at 0.681, $183 | -16.6 % at 0.683, $132 | -13.6 % at 0.693, $129 |
| Thursday | 0.918 | $3.38 | 2.9 % at 0.768, $268 | 16.3 % at 0.765, $186 | 1.7 % at 0.783, $139 | 4.4 % at 0.787, $136 |
| Friday | 0.922 | $3.56 | -2.5 % at 0.758, $257 | 12.5 % at 0.761, $179 | -1.6 % at 0.792, $133 | 2.3 % at 0.796, $132 |
| Saturday | 0.763 | $3.56 | -49.1 % at 0.614, $223 | -22.0 % at 0.654, $153 | -41.6 % at 0.696, $111 | -38.8 % at 0.695, $108 |
| Sunday 31 January 2027 | 0.923 | $3.56 | -16.8 % at 0.736, $232 | 3.2 % at 0.748, $164 | -7.2 % at 0.811, $122 | -5.4 % at 0.813, $119 |

With the fuel part, at the autopilot's rule:

| Day | Travellers | Fuel, a gallon | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- | --- | --- |
| Monday 25 January 2027 | 0.911 | $3.32 | 3.2 % at 0.724, $284 | 20.0 % at 0.765, $195 | 10.3 % at 0.770, $155 | 11.5 % at 0.770, $152 |
| Tuesday | 0.754 | $3.33 | -15.5 % at 0.611, $287 | 4.1 % at 0.664, $192 | -10.8 % at 0.657, $149 | -8.9 % at 0.654, $146 |
| Wednesday | 0.789 | $3.35 | -10.3 % at 0.630, $285 | 9.6 % at 0.683, $191 | -4.5 % at 0.681, $149 | -2.6 % at 0.686, $144 |
| Thursday | 0.918 | $3.38 | 3.0 % at 0.728, $283 | 20.2 % at 0.771, $194 | 10.7 % at 0.772, $156 | 11.6 % at 0.778, $150 |
| Friday | 0.922 | $3.56 | -2.3 % at 0.719, $271 | 17.1 % at 0.767, $188 | 8.7 % at 0.785, $150 | 10.2 % at 0.791, $145 |
| Saturday | 0.763 | $3.56 | -51.7 % at 0.570, $236 | -15.1 % at 0.648, $165 | -24.8 % at 0.686, $128 | -23.7 % at 0.685, $123 |
| Sunday 31 January 2027 | 0.923 | $3.56 | -18.0 % at 0.690, $245 | 8.3 % at 0.747, $174 | 4.3 % at 0.806, $138 | 4.5 % at 0.801, $134 |

The week:

| | United | Southwest | Spirit | Frontier |
| --- | --- | --- | --- | --- |
| Margin with no fuel part | -10.4 % | 6.2 % | -10.4 % | -7.4 % |
| Margin with the fuel part | -10.3 % | 10.9 % | 0.9 % | 2.2 % |
| Margin of the week of January 2026 | 1.1 % | 16.0 % | 5.2 % | 7.7 % |
| Seats full, without and with | 0.709 and 0.669 | 0.721 and 0.723 | 0.744 and 0.738 | 0.748 and 0.740 |
| Passengers | -5.6 % | +0.3 % | -0.8 % | -1.1 % |
| Fares for a passenger, without and with | $256 and $271 | $177 and $186 | $130 and $147 | $128 and $142 |
| The fuel part for a passenger, an estimate | $28.61 | $17.88 | $19.68 | $18.61 |
| The fuel part as a share of the revenue, an estimate | 8.9 % | 8.0 % | 12.3 % | 11.9 % |
| Revenue | -0.1 % | +5.2 % | +11.7 % | +10.3 % |
| Fuel of the week, in millions | $63.1 | $143.3 | $25.6 | $11.9 |
| Fuel of the week of January 2026, in millions | $37.8 | $85.2 | $15.3 | $7.1 |
| Revenue more, as a share of the fuel cost more | -0.6 % | 55.5 % | 78.2 % | 71.6 % |

The fuel part for a passenger is an estimate: the passengers booked on
each flight that flew, times the fuel part of a nonstop fare of the
flight's length. A passenger on a connection has a little less, and a
passenger with an award has none.

What the tables show:

- **An ultra-low-cost carrier gets most of the fuel back, and a hybrid
  carrier half.** Spirit's revenue rises by 78 % of what its fuel cost
  more than in January 2026, Frontier's by 72 % and Southwest's by 56 %.
  Delta "recovered about 60 per cent of the fuel cost increase in the
  second quarter" of 2026, and United "recaptured 72% of additional fuel
  costs through revenue gains in the third quarter" (Reuters, 10 July
  2026 on globalnews.ca, and 22 October 2026 on virginiabusiness.com).
  The lowest fares of an ultra-low-cost carrier are under what each
  leisure traveller will pay, so nearly each of its travellers pays the
  part: Spirit's fares for a passenger rise by $17 where the part is
  $20, and Frontier's by $15 where it is $19. Southwest's rise by $9
  where the part is $18, and it keeps its passengers.
- **A network carrier gets nothing back.** United's fares for a
  passenger rise by $15, where the part is about $29. It loses 5.6 % of
  its passengers, and its revenue is 0.1 % lower. Its fares were at
  what its travellers pay: a leisure traveller of the world pays the
  lowest fare of the market and no more than 1.2 times it for half of
  them ([travellers](#travellers)), and a network carrier files at 1.06
  of the market. A traveller who cannot pay a class with the part buys
  a lower class, or does not fly. The calibration says the same of a
  carrier that raises its fares alone: at 1.25 times its fares a network
  carrier has 23.5 % fewer passengers and 6 % less revenue.
- **The cabins made United's part larger.** An aircraft of a network
  carrier has fewer seats with the cabins, so a passenger has more of
  its fuel: the part is $28.61 for a passenger, where it was $25.04
  before the cabins. Before the cabins United lost 4.4 % of its
  passengers and its revenue rose by 0.6 %.
- **The margins of January 2026 do not come back.** Spirit has 11.3 of
  its 15.6 points again, Frontier 9.6 of 15.0, Southwest 4.7 of 9.8 and
  United 0.1 of 11.5. The part is worked out for 0.82 of the seats
  full, and the week has 0.67 to 0.74 of them full: the fuel of the
  empty seats is in no fare. An airline flies fewer seats when fuel
  costs more, and its fares rise with the seats that it takes out. No
  carrier of the world takes a flight out for the price of fuel.
- **The quiet days gain most, but not for United.** On the Tuesday
  Spirit goes from -25.0 % to -10.8 %, and on the Saturday from -41.6 %
  to -24.8 %. On a quiet day the low classes are open, and each
  traveller of a low-cost carrier pays the part. United's Saturday goes
  from -49.1 % to -51.7 %: it loses 7.2 % of the passengers of that
  day.

**A day of 4 carriers of Europe.** The measure flew the day of
[carriers outside the United States](#carriers-outside-the-united-states),
26 January 2027 with seed 1, with the lever at off and with the
autopilot's rule. The table is of 27 December 2026, with the cabins and
the world that was compiled with them. A carrier of Europe begins with
a hedge, so it pays less than the market's $3.47 a gallon, and has 7
steps.

| Carrier | Pays for a gallon | Steps | Margin with no fuel part | Margin with it | Seats full, without and with | Fares for a passenger, without and with | The fuel part for a passenger, an estimate | Revenue |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Lufthansa | $3.28 | 7 | -27.9 % | -26.0 % | 0.822 and 0.792 | $118 and $124 | $11.71 | +1.1 % |
| Air France | $3.28 | 7 | -15.7 % | -15.6 % | 0.833 and 0.806 | $102 and $105 | $9.35 | 0.0 % |
| easyJet | $3.17 | 7 | -4.9 % | 1.3 % | 0.851 and 0.853 | $97 and $103 | $12.45 | +6.3 % |
| Transavia France | $3.17 | 7 | -25.6 % | -16.0 % | 0.856 and 0.860 | $111 and $120 | $19.72 | +8.0 % |

- **The 2 low-cost carriers gain 6 and 10 points. Lufthansa gains 2,
  and Air France none.** It is the week of the United States again: the
  travellers of a low-cost carrier pay the part, and the travellers of
  a network carrier buy lower classes or do not fly. Lufthansa and Air
  France each have 0.03 less of their seats full with the part.
- **Before the cabins the day had -25.9 %, -14.6 %, -6.3 % and -27.1 %
  with no fuel part, and -23.6 %, -12.9 %, -0.2 % and -16.8 % with it.**
  With the cabins and the events of a week out of each rate, the 2
  network carriers have 1 to 3 points less and the 2 low-cost carriers
  1 to 2 points more.
- **The first measure of this day had a surcharge.** Until 27 December
  2026 a network carrier had $105 on each international flight of 1,500
  km or more, which no traveller of the advance sales saw. It was 7.8 %
  of Lufthansa's revenue on that day, and Lufthansa had -16.1 % with it.
  The surcharge is gone. The tables of this section and of that section
  are of runs with no surcharge.

**The week of 26 January to 1 February 2026.** In that week the 4
carriers pay $1.97 to $1.99 a gallon over 60 days. That is 13 to 15
cents under the $2.12 of the months of the fares, which is less than 1
step, and no fare has a fuel part. With the cabins, each of the 7 days
was flown at the autopilot's rule: each carrier has 0 steps, and the
fuel part of each day is $0. On the Monday the difference is 14.8
cents. With a step under that, the Monday has 1 step down, and a fare
of 1,000 miles is $2 lower.

**What a share does, on the calibration day.** The test of
[calibration](#calibration) was run 4 times in a copy of the code, with
a fuel part on each fare of each of its 12 carriers. The 4 runs are of
before the cabins. The part was the same for each carrier: 2.35 gallons
for a passenger for a flight and 0.0068 for a kilometre, which was the
world's mean. 9 steps is the autopilot's rule in January 2027 at seed 1,
so the 4 columns are a share of 0, 50, 100 and 200 %. The copy is not in
the repository.

| Steps of 15 cents | 0 | 4.5 | 9 | 18 |
| --- | --- | --- | --- | --- |
| Seats full at the door | 0.837 | 0.830 | 0.825 | 0.801 |
| Network carriers, passengers | 956,904 | -1.6 % | -2.8 % | -8.1 % |
| Network carriers, paid for a passenger with the taxes | $253 | $257 | $260 | $270 |
| Network carriers, paid in all | $242.3 million | -0.3 % | -0.2 % | -2.0 % |
| Low-cost carriers, passengers | 558,787 | +0.7 % | +1.2 % | +0.3 % |
| Low-cost carriers, paid in all | $119.9 million | +2.3 % | +4.5 % | +6.6 % |
| Ultra-low-cost carriers, passengers | 286,157 | -1.1 % | -1.6 % | -2.5 % |
| Ultra-low-cost carriers, paid in all | $49.0 million | +2.4 % | +4.5 % | +9.4 % |
| Each carrier, paid in all | $411.2 million | +0.8 % | +1.7 % | +1.9 % |

A network carrier earns no more at any share, and less at 200 %. A
low-cost carrier and an ultra-low-cost carrier earn more at each step.
The day is a busy day with 0.82 of the seats sold, where a carrier's
limits close its low classes: a quiet day of the week above gains more.

### What the bridge leaves out

- **Interest and tax.** An operating margin is before both. United's
  income before tax was 7.3 % of its revenue in 2025, beside an
  operating margin of 8.0 %.
- **Cargo.** The world carries none. It is 2 % of the revenue of the 3
  network carriers.
- **Long international flights.** The recorded day has the flights of
  the United States. The reports are of all the flights of each
  carrier.
- **The regional carriers.** The recorded day's file has their flights
  under their own codes. In a compiled world a carrier pays for them on
  the line `regional capacity purchase`.

## Airports

`internal/airport` holds what an airport costs and what it constrains.

- **Charges.** The Jacobs review of airport charges for 2024 prices a
  landing and a take-off at 50 airports. An airport outside the review
  takes the level of its region, which is an estimate. A low-cost
  carrier pays 65 % of the published charge and an ultra-low-cost
  carrier 40 %. These 2 shares are estimates.
- **Navigation.** The en-route charge uses EUROCONTROL's formula: the
  distance times the square root of the weight over 50 tonnes, times a
  unit rate.
- **Slots.** A coordinated airport has a slot value by tier. The tiers
  follow recorded trades: Heathrow pairs at $60 million to $75 million,
  Washington National at $5 million to $6 million, LaGuardia at
  $2 million to $4 million, and Newark at $1.2 million.
- **Minimum connecting time.** A station takes its published standard
  where the reference table has it. Other stations take a default by
  size. jetway's `pkg/mct` reads the industry's file format when an
  operator supplies the licensed file. A connection is sold only when
  it meets the time. On the day, a passenger whose inbound flight is
  late misses the connection with a chance that rises as the delay
  uses up the time in hand. The curve is an estimate, shaped to the
  3 connecting passengers in 100 that a 2007 study found. The carrier
  owes the passenger for the wait until its next flight over the same
  pair. Under Regulation 261 that is the delay at the final destination:
  250 to 600 euros after 3 hours, with a meal, and a hotel when the next
  flight is on the next day. Under United States law it is the meal and
  the hotel.

### Slots on the day

When a regulation limits arrivals, each flight gets a slot. The rules
differ by region.

- In Europe the simulator follows EUROCONTROL's slot allocation. A
  cancelled flight frees its slot, and the flights behind it move up in
  the order of their planned times. A flight that reports ready (REA)
  can take an earlier slot with 5 minutes of notice.
- In the United States and Canada the simulator follows the Federal
  Aviation Administration's ground delay program. The carrier that
  cancels keeps the slot for its own flights first. Other carriers'
  flights then move up.

Before this work a cancelled flight kept its slot for the whole day.

## The turnaround

`internal/equipment` builds a turnaround from its tasks. Passengers
leave, the cabin is cleaned, and passengers board. Bags come off and go
on. Fuel goes in. The slowest of the 3 paths sets the minimum time.

The task rates come from the terminal servicing charts in the
manufacturers' airport planning documents. Boeing's chart gives a
737-800 with 162 passengers through one door 37.5 minutes with full
service. Airbus's chart gives an A320 with 180 passengers, 2 stairs and
no fuel 22 minutes, and Ryanair schedules 25. A 777-300ER on a long
flight needs about 62 minutes at the minimum, and the schedule gives it
90 or more.

The schedule gives each aircraft the time for its type and its carrier's
model. A late inbound aircraft delays the next departure only when the
delay is longer than the slack in the turnaround.
`GET /carrier/XX/turn?flight=&board=` shows each task with its start and
end.

## Cabins

An aircraft has up to 4 cabins: first (`F`), business (`C`), premium
economy (`W`) and the main cabin (`Y`). `internal/cabins` holds the
layouts, by aircraft type and by carrier or kind of carrier. The table
is `internal/refdata/data/cabin-layouts.csv`. The seat map of
departure control, the inventory, the loadsheet, the seats of a flight in
the schedule, the fleet and the growth tool read the seats from that 1
place. jetway's `pkg/cabin` has the codes, their order and the table of
booking classes by cabin. Its `docs/protocols.md` describes them under
"Cabins". Until 26 December 2026 an aircraft had 2 cabins at most.

### The layouts

A carrier's aircraft of a type have the first of these 4 that the table
has.

1. The carrier's own row. 33 carriers have 266 rows, each read on 31
   December 2026 in the fleet table of the carrier's article in
   Wikipedia. The table has the page of each row.
2. The row of the carrier of its kind and its region that has the most
   aircraft of the type. Iberia has Air France's Boeing 777-300ER,
   because Air France has 43 of them, Aeroflot 22, and British Airways
   and KLM 16 each.
3. The row of its kind, in the table below.
4. For a type with no row of its kind, the row of the carrier of its
   kind with the most aircraft of the type. The Airbus A380 of a network
   carrier with no A380 in its region has Emirates' 14, 76, 56 and 322
   seats.

A manifest says which layouts its aircraft have. With `layouts` as
`carrier`, which the compiler writes for the schedule by the local
clock, each flight has its configuration in `cabins`, as `F6C38W24Y256`,
and each system reads the cabins of the flight from there. A manifest
with no `layouts` has the row of the kind for each carrier, as the
schedule by the UTC clock has.

**The cabin in front of a short-haul aircraft of Europe.** A network
carrier of Europe has no business seat on its short flights. The cabin
in front has the seats of the main cabin: "European carriers generally
offer a business class consisting of similar seating to economy class",
with "a curtain to separate business from economy class, based on
demand" ([Business class](https://en.wikipedia.org/wiki/Business_class),
read on 31 December 2026). At British Airways "The middle seat of the
standard Airbus configured cabin is left free"
([British Airways](https://en.wikipedia.org/wiki/British_Airways)). So 4
seats of a row of 6 are sold in front of a divider that moves by the
row. The fleet page of British Airways has 40 seats of business and 83
of economy for the Airbus A319, which is the divider behind row 10: the
aircraft has 83 + 60 = 143 seats. Lufthansa's page has "var." for the 2
cabins.

The layouts table marks 12 rows with such a divider: the Airbus
narrow-bodies of British Airways, Lufthansa and Air France. A flight
begins its sale with the divider behind the rows that the business
seats of its kind's layout fill: 2 rows on an A319, which is 8 seats of
business and 131 of economy. Through the rule of the region, a network
carrier of Europe with no row has the divider too. 3,618 flights of the
schedule by the local clock have such an aircraft. Until 1 January 2027
British Airways had 40 seats of business on each flight of an A319 and
Lufthansa had none on any short flight.

Until 31 December 2026 each carrier had the row of its kind. Each
network carrier then had American's Boeing 777-300ER with 304 seats.
Emirates' has 324 on the first line of its page (F6 C38 W24 Y256),
British Airways' 256 (F8 C76 W40 Y132), United's 350 (C60 W24 Y266) and
Qatar Airways' 354 (C42 Y312). The Airbus A380, the A350-1000, the
A330-900, the A220-100, the Boeing 787-10 and the 747-8 had no row, and
each had 1 cabin.

`internal/refdata/SOURCES.md` says how a row was read. 3 rules decide
most rows. A type with 2 or more configurations has the one of the most
aircraft where the page has the counts, and the first of the page where
not. Seats with more room for the legs are seats of the main cabin. A
cabin with no count on the page has no seats: Lufthansa's page has
"var." for the cabins of its Airbus A320, so that aircraft has 1 cabin
of 168 seats.

These parts are not built or not checked.

- A carrier cannot change a layout. A layout is a decision of a carrier,
  and it has no lever, no tool and no page. A seat moves the divider of
  a short-haul aircraft of Europe for 1 flight, with the lever `divider`
  ([laws-cabin.md](laws-cabin.md#the-divider)). The autopilot does not
  move it: a flight keeps the row that its sale started with.
- The short-haul cabin of a network carrier of Europe has a divider that
  moves. British Airways' page has 48 seats of business and 108 of
  economy on an Airbus A320, which is the cabin with the divider far
  back. The world has those 48 on each flight.
- The first configuration of a page is not the one of the most aircraft
  on each page. Emirates' 6 configurations of the 777-300ER have 324 to
  421 seats.
- A low-cost or an ultra-low-cost carrier has no row for the 6 types
  that had none, and such an aircraft has 1 cabin of the seats of the
  schedule.

The table of the kinds:

| Type | Network carrier | Low-cost carrier | Ultra-low-cost carrier |
| --- | --- | --- | --- |
| ATR 72 | Y70 | Y70 | Y70 |
| Embraer 175 | C12 Y64 (American Eagle) | Y76 | Y76 |
| Airbus A320 | C12 Y138 (American) | Y180 (easyJet) | Y180 (Frontier) |
| Boeing 737-800 | C16 Y156 (American) | Y175 (Southwest) | Y189 (Ryanair) |
| Airbus A321 | C20 Y170 (American) | Y220 | Y230 (Frontier) |
| Boeing 787-9 | C30 W21 Y234 (American) | C35 Y340 (Scoot) | Y290 |
| Boeing 777-300ER | F8 C52 W28 Y216 (American) | C40 Y380 | Y360 |
| Cessna 208B Grand Caravan | Y9 | Y9 | Y9 |
| Beechcraft 1900D | Y19 | Y19 | Y19 |
| DHC-6 Twin Otter | Y19 | Y19 | Y19 |
| Saab 340B | Y34 | Y34 | Y34 |
| Dash 8-100 | Y37 | Y37 | Y37 |
| ATR 42-500 | Y48 | Y48 | Y48 |
| Dash 8-300 | Y50 | Y50 | Y50 |
| CRJ200 | Y50 | Y50 | Y50 |
| Embraer ERJ 145 | Y50 | Y50 | Y50 |
| CRJ700 | C11 Y59 | Y70 | Y70 |
| Embraer 170 | C6 Y60 (the type's article) | Y72 | Y72 |
| Embraer 195 | C12 Y88 (the type's article) | Y122 | Y124 |
| Boeing 717-200 | C13 Y93 | Y117 | Y117 |
| Boeing 737-900ER | C17 Y161 | Y180 | Y215 |
| Boeing 737 MAX 9 | C16 Y177 (the type's article) | Y193 | Y220 |
| Airbus A319 | C8 Y120 (American) | Y156 (easyJet) | Y156 (Allegiant) |
| Boeing 737-700 | C12 Y114 (United) | Y137 (Southwest) | Y137 |
| Embraer 190 | C20 Y80 (KLM Cityhopper) | Y100 | Y100 |
| Boeing 737 MAX 8 | C16 Y150 (United) | Y175 (Southwest) | Y197 (Ryanair) |
| CRJ900 | C12 Y64 (American Eagle) | Y76 | Y76 |
| Dash 8-400 | W10 Y68 (WestJet Encore) | Y78 | Y78 |
| Airbus A330-300 | C34 W21 Y227 (Delta) | Y290 | Y290 |
| Boeing 757-200 | C20 Y179 (Delta) | Y190 | Y190 |
| Airbus A321neo | C20 Y176 (American) | Y200 (JetBlue) | Y240 (Frontier) |
| Boeing 767-300ER | C26 W18 Y172 (Delta) | Y240 | Y240 |
| Airbus A330-200 | C34 W21 Y168 (Delta) | Y260 | Y260 |
| Boeing 787-8 | C20 W28 Y186 (American) | Y240 | Y240 |
| Boeing 777-200ER | C37 W24 Y212 (American) | Y300 | Y300 |
| Airbus A220-300 | C12 Y118 (Delta) | Y140 (JetBlue) | Y140 |
| Airbus A320neo | C12 Y138 | Y186 (easyJet) | Y186 (Frontier) |
| Airbus A350-900 | C40 W40 Y195 (Delta) | Y315 | Y315 |
| Boeing 747-400 | C67 W32 Y272 (Lufthansa) | Y400 | Y400 |

- A layout with a carrier's name was read on 26 December 2026 in the
  fleet table of that carrier's article in Wikipedia. The fleet pages of
  American, United and British Airways refused the reader. Delta's own
  pages were read: its A320 has 157 seats, its 737-800 has 160 and its
  A321 has 191.
- A layout with no name is the world's own. Air New Zealand's ATR 72-600
  has 68 seats in 1 cabin.
- A network carrier has American's layouts, because 1 carrier's table
  gives each type of the world with 2, 3 and 4 cabins. American's seats
  with more room for the legs are seats of its main cabin: 18 of the 138
  on an A320.
- The front cabin of a narrow-body has the code `C`. The carriers of the
  United States call it first class.
- An ultra-low-cost carrier has 1 cabin on each type. A regional aircraft
  has 1 cabin or 2.
- The 15 types from the Cessna to the 737 MAX 9 came on 30 December 2026
  with the schedule by the local clock
  ([noc.md](noc.md#the-schedule-by-the-local-clock)), and no world that
  the simulator flies has them yet. A type of 50 seats or fewer has 1
  cabin. The seats of the Embraer 170 and 195 and of the 737 MAX 9 in 2
  classes, and the 106 seats of the 717 in 2 classes and its 117 in 1,
  were read on that day in the type's article in Wikipedia. The 717's
  106 are divided as the Embraer 195's. A network carrier's CRJ700 has
  the business share of its Embraer 175, and its 737-900ER the seats of
  its 737-800 for 180 seats in place of 174. The 215, the 220 and the
  124 of an ultra-low-cost carrier are the most seats that the articles
  give. Each other count is the seats of the reference table, and each
  of those is the world's own.
- The 17 types from the A319 to the 747-400 are the types with no
  layout that the schedule by the local clock has on more than 200
  flights a day. A layout with a carrier's name was read on 30 December
  2026 in the fleet table of that carrier's article in Wikipedia, and
  the Dash 8-400 in the article of WestJet Encore. Where a carrier has
  2 layouts of a type, the layout is the one with the most aircraft. A
  network carrier's A320neo has the cabin of its A320. A layout with no
  name at a low-cost or an ultra-low-cost carrier is 1 cabin of the
  seats of the reference table. Each of those is the world's own. The
  departure control has a row for each of the 32 types of this part of
  the table ([noc.md](noc.md#the-schedule-by-the-local-clock)).
- A type that the table does not have has 1 cabin of its seats.
- A wide-body is a type with the body `W` in the reference table. A
  seat of business on a wide-body has the room of 4 seats of the main
  cabin, and a seat of first of 5. Until 31 December 2026 only the
  Boeing 787-9 and 777-300ER were wide-bodies: a business seat of an
  Airbus A330 had the room of 1.5. The main cabin has 10 seats in a row
  on the 777-300ER, the 747 and the A380, 8 on an A330, 7 on a Boeing
  767 and 9 on each other wide-body. The rows of the 4 groups are the
  world's own.

A cabin is premium economy when its seat is its own. ch-aviation counts a
cabin as premium economy when it has at least 2 seats fewer in a row than
the main cabin (support.ch-aviation.com, "What is the difference between
Economy Plus/Comfort and Premium Economy cabins"). Delta's agency page
calls Delta Premium Select "a superior economy cabin" with "up to 38
inches of pitch, up to 19 inches of width". The layouts follow that: 7
seats in a row of premium economy on a 787-9 where the main cabin has 9.

IdeaWorksCompany counted the seats of the wide-bodies of 50 airlines in
the middle of 2023, as the New Zealand Herald quotes it (25 January 2024):
82.6 % in economy, 12.2 % in business, 4.6 % in premium economy and
0.6 % in first. The network carrier's 787-9 here has 82.1 %, 10.5 % and
7.4 %. Its 777-300ER has 71.1 %, 17.1 %, 9.2 % and 2.6 %.

The short flights of a network carrier in Europe have another product:
economy seats with the middle seat free, and a curtain that the carrier
moves by the demand (Wikipedia, "Business class", and its article on
British Airways). That cabin is not built. A network carrier in Europe
has American's narrow-body.

### A world that was compiled before the layouts

The schedule compiler gives each flight the seats of its carrier's
layout. A world file that was compiled before 26 December 2026 has the
seats of a type with 1 cabin: 180 on each A320. When a world starts,
each flight and each spare aircraft takes the seats of its layout, so
an old file and a new one sell the same cabins. Compile a world again
to have the seats in the file: its turnaround times were worked out for
the seats that it had.

In the compiled sky of 26 December 2026, 62,974 of the 103,688 flights
of the week change, and the seats of a day of a full schedule go from
18,674,510 to 17,035,981, which is 8.8 % fewer.

| Kind of carrier | Type | Flights of the week | Seats before | Seats now |
| --- | --- | --- | --- | --- |
| Network | A320 | 33,531 | 180 | 150 |
| Network | A321 | 19,930 | 220 | 190 |
| Network | 787-9 | 3,279 | 290 | 285 |
| Network | 777-300ER | 1,434 | 360 | 304 |
| Low-cost | 787-9 | 166 | 290 | 375 |
| Low-cost | 777-300ER | 31 | 360 | 420 |
| Ultra-low-cost | A321 | 4,603 | 220 | 230 |

The seats that were sold before were those of the seat map, and not the
180 of the schedule: a network carrier's A320 had 12 seats in front and
162 behind, and its A321 had 20 and 190. So a network carrier's A320
sells 150 seats where it sold 174, and its A321 sells 190 where it sold
210. The crews, the gates and the de-icing of a flight read the seats of
the schedule, so they now read 150 where they read 180.

### A smaller aircraft and a spare

A spare is of the type of the flight that it takes, and has the cabins
that were sold. A smaller aircraft that takes a flight has from three
fifths to 19 in 20 of the seats, by the carrier's own layouts. A network
carrier's 777-300ER gives way to its 787-9, which has no first. Its
787-9 gives way to its A321, which has no premium economy. Its A321 gives
way to its 737-800, its 737-800 to its A320, and its Embraer 175 to its
ATR 72. Its A320 has no smaller aircraft.

A passenger of a cabin that the smaller aircraft has not sits in the
nearest cabin behind it. A passenger whose cabin is full on the smaller
aircraft is tried in each cabin in front, the nearest first, and then in
each cabin behind. Each record keeps the booked cabin and the cause. A
passenger who sits behind the booked cabin is owed a part of the fare:
see [an oversold cabin](#an-oversold-cabin).

## Fares

jetway's `pkg/fare` prices an itinerary as Carl de Marcken describes in
"Computational Complexity of Air Travel Planning". A journey divides
into fare components. Components group into priceable units: one way,
round trip, open jaw and circle trip. Each fare has rules, and some
rules apply to the whole unit. The engine searches the divisions and
returns the lowest price with a fare calculation line. The tests use the
paper's own examples.

`internal/tariff` files the synthetic fares.

- **Level.** The Department of Transportation's Consumer Airfare Report
  gives the average fare in each of the 1,000 largest US city pairs. A
  straight line fits 4 quarters of it: $153.00 plus 7.74 cents a mile.
  The report's fare is the price of the ticket with its taxes: see
  [the taxes in the report's fare](#the-taxes-in-the-reports-fare). A
  carrier files base fares, and the taxes are collected on top. The base
  fares are filed from the line less the taxes of a nonstop trip: the
  line less $15.40, over 1.075. At 1,000 miles the line is $230.40 and
  the base fare $200.00. Other regions scale the line without the taxes
  by an estimate.
- **Ladder.** Each market has 17 booking classes: 14, and the 3 of
  premium economy. Full fare is 3.6 times the lowest regular fare,
  inside the range of 3.3 to 4.1 in Peter Belobaba's lectures. The
  cheaper classes need 3 to 30 days of advance purchase and carry change
  fees. [Fares by cabin](#fares-by-cabin) has the classes of each
  cabin.
- **Carriers.** A network carrier files at 1.06 of the market level and
  a low-cost carrier at 0.80. An ultra-low-cost carrier files at 0.50.
  Its travellers then pay 0.77 of the market's average fare, because it
  sells its dearer classes on its fuller flights.
- **Through fares.** A carrier files a through fare over its own
  connection or a partner's at 92 % of the 2 local fares.
- **Fences.** On long international markets, the 4 cheapest classes of a
  network carrier need a round trip with a Saturday night. One class
  sells only in the carrier's own channels. Corporate accounts get 15 %
  off 2 classes. A long international market is a market between 2
  countries in 2 regions of the world.
- **Taxes.** US taxes follow the 2026 rates: 7.5 % of the base fare,
  $5.30 for each flight segment, $5.60 of security fee for a trip in 1
  direction and $4.50 of facility charge at each airport of departure.
  A nonstop trip pays 7.5 % and $15.40, and a trip over 2 flights 7.5 %
  and $25.20. The UK Air Passenger Duty applies to departures from the
  United Kingdom. The world collects no tax in other countries.

### The taxes in the report's fare

The base fares were on the report's line until 27 December 2026, and the
taxes were collected on top. A traveller then paid 1.143 of the line,
and 1.254 of it on a trip under 500 miles. The carriers kept 0.871 of
what the travellers paid. On United's recorded day of 25 December 2026
the taxes were 13.7 % of the fares.

These pages were read on 27 December 2026.

- The page of the report says "US Carrier submitted Origin and
  Destination traffic data (DB1C) is extrapolated to create this
  report" (transportation.gov, "Domestic Airfare Consumer Report").
- The page of the report's Table 1 says "Average fares are average
  prices paid by all fare paying passengers. They therefore cover first
  class fares paid to carriers offering such service but do not cover
  free tickets" (data.transportation.gov, dataset 4f3n-jbg2). It does
  not name the taxes.
- The Bureau of Transportation Statistics says of its fares from the
  same survey: "Fares are based on the total ticket value which consists
  of the price charged by the airlines plus any additional taxes and
  fees levied by an outside entity at the time of purchase", and they
  "do not include other fees, such as baggage fees"
  (transtats.bts.gov/AverageFare).

The report's own sentence on taxes is in its quarterly file, which is a
PDF and was not opened. A search result gives it as "These averages
include first-class tickets, taxes, and airport fees". That the report's
fare has the taxes in it therefore rests on the 2 pages above: the
report is made from the survey, and the survey's fare is the price of
the ticket with the taxes.

The fix holds the price with the taxes against the line. The base fare
is what is left, so 1 function gives the base line, and each fare of the
ladder, each traveller's limit, each brand's step and each group's quote
are shares of it as before. The other way was a lower level for the
same line (a smaller `mixRatio`). That way takes the same share from
each trip, and the taxes are a larger share of a short trip: 13.2 % of
the price at 1,000 miles and 11.1 % at 2,500.

- **A trip over 2 flights** pays $9.80 more tax than a nonstop trip, and
  its through fare is filed from the same base line at 0.92. The report
  has 1 fare for a market whatever the route.
- **The other regions** scale the base line by their estimates, so their
  fares fell with those of the United States: 14 % at 500 miles and 11 %
  at 2,500. The estimates were made for fares of no stated kind. The
  world collects no tax in most of those countries. The costs of a
  carrier follow its region too: see
  [carriers outside the United States](#carriers-outside-the-united-states).
- **The passengers a day of a market** are the report's count. A count
  has no tax in it, and it did not move.

### Fares by cabin

Each cabin has its own classes on the ladder and its own level. The
ladder has 17 classes.

| Cabin | Classes | Lowest fare over the market's lowest regular fare | Rules |
| --- | --- | --- | --- |
| First | F | 9.0 | Refund |
| Business | J C D | 4.0 to 6.0. Inside 1 region D is 2.6 | J and C: refund. D: 7 days inside 1 region and 21 days between 2 regions, a change fee |
| Premium economy | W E T | 1.75 to 6.3 | W: refund. E: 7 days, a change fee. T: 21 days, a change fee |
| Main cabin | Y B M H Q K L V S N | 0.8 to 3.6 | As before |

- **Premium economy** is filed at 1.75 times the fare of the main cabin
  with the same terms: W over Y, E over H and T over V. A consultant
  whom the New Zealand Herald quotes (25 January 2024) says that premium
  economy fares are "1.5 to twice the price of regular Economy" and
  "typically half the price or less" of business. 1.75 is the middle of
  that range. The letters are those of British Airways, which sells its
  premium economy cabin in W, E and T (thepointsguy.com, "BA fare classes
  explained"). Delta uses P, A and G, and United O, A and R. jetway's
  table of classes can be a carrier's own. The world has 1 table.
- **The rules of premium economy.** Delta's page for Delta Premium
  Select has a fare that can be changed and gives no refund, and a fare
  with a refund. The days of the lowest class, 21, are on Air Canada's
  own page for a sale of business and premium economy fares in 2026: "A
  minimum 21-day advance purchase is required"
  (aircanada.com/en-us/premium-cabins-offer). The terms of a sale of
  British Airways give its premium economy 14, 21 or 28 days by route
  (a forum post of 22 January 2019 that quotes them, vielfliegertreff.de).
  The 7 days of class E are those of the main cabin's class with the
  same terms, and are the world's own.
- **The advance purchase of the lowest fare in front.** Class D, the
  lowest class of business, needs 7 days on a market inside 1 region and
  21 days on a market between 2 regions. The pages that were read give
  these days. Inside the United States, America West filed "two
  nonrefundable first-class fares", "one with a seven-day advance
  purchase requirement and the other with no advance purchase
  requirement" (insideflyer.com, 29 March 2004), and a page on United's
  fare basis codes says of the days in a code that "the most frequent
  ones are 7, 14, and 21 days" (frequentlyflying.boardingarea.com, 4 May
  2011). No page with the rule text of a first class fare of today's
  carriers inside the United States was opened. For long flights, Air
  Canada's page has 21 days, the sale terms of British Airways have 14,
  21, 28 or 90 days for business by route, a fare of American and
  British Airways from Amsterdam had "Reservations 28 days in advance"
  (turningleftforless.com, 21 March 2019), and fares from Prague had "2
  week advance" (the same site, 20 September 2017). The 2 numbers are
  inside what the pages give, and the choice of 7 and of 21 among them
  is the world's own. Until 27 December 2026 class D had 3 days on each
  market. A traveller who booked in the last week then found the seat in
  front under full fare in the main cabin, and full fare fell under its
  share of the travellers. First has 1 class, with a refund: a discount
  class of first is not built.
- **The front cabin inside 1 region.** Class D, the discount class of
  the front cabin, is filed at 0.65 of its level on a market inside 1
  region. The seat there is a wider seat, and on a long flight it is a
  bed. A sample of fares of November 2026 has first class at "about 2.1
  times the main cabin fare on the same flight": 2.2 times under 700
  miles, 2.0 from 700 to 1,500 miles and 3.0 over 1,500 miles
  (withautopilot.com/blog/how-much-is-a-first-class-ticket). At 0.65
  class D is 2.6 times the lowest regular fare, which is 2.1 times what
  a traveller in the main cabin pays on average. Class D has no refund
  and a change fee. Delta's pages give its usual first class fare as one
  with no refund. 2 more pages have the price of first class inside the
  United States against the main cabin. A page of kayak.com of 15
  September 2025 has $846 for first and $316 for economy, from its
  searches of March 2024 to August 2025: 2.7 times. A page of
  upgradedpoints.com (7 August 2023; the cheapest one-way fares of 12
  routes in June 2023) has $419.62 against $135.07 on Delta and $370.43
  against $134.58 on American, which are 3.1 and 2.8 times, and 2.0
  times from Los Angeles to San Francisco and 4.5 from New York to Los
  Angeles. In the world of the calibration a passenger in front pays
  3.0 times what a passenger in the main cabin pays for the same leg.
  The level of the classes in front was not changed.
- **A fare with a refund in front is over full fare in the main cabin.**
  Classes J and C keep their level inside a region: 6.0 and 5.0 times
  the lowest regular fare, where full fare Y is 3.6. For 1 day of the
  build each class of the front cabin was at 0.57 of its level there,
  and class C, with a refund, was under full fare Y. A traveller who
  wanted a refund then bought class C: on a test carrier class Y fell
  from 32 to 12 in 1,000 seats sold, and class C rose from 33 to 98.
  The spiral-down test failed on that, and not on the calibration.
- **The front cabin between 2 regions** has the levels that it had. They
  are estimates. A search result of an IATA chart of 26 July 2024 says
  that premium fares are about 5 times economy fares on average. The
  chart was not opened.
- **Brands in the front cabins.** The default ladder has no brands in
  first, business or premium economy. The classes of each of those
  cabins carry the terms. Delta has filed brands in each cabin since 8
  July 2026 (pro.delta.com, "New Fare Basis Code Structure"). A plan can
  file a ladder for cabin `F`, `C` or `W`.

Premium economy is a cabin and not a brand of the main cabin. A brand
shares the seats of its class with the other brands of the class. Premium
economy has its own seats, and the seat has more room. It has its own
classes, its own limit, its own record of bookings and its own forecast.
It can be oversold when the main cabin is not, and a passenger can be
moved into it or out of it. The 3 brands divide the fares of the main
cabin by what the price includes. A traveller chooses a cabin and, in
the main cabin, a brand.

### The fuel part of a fare

The figures of this section are of before 30 December 2026, when the advance sales began to sell the fares of a round trip, the travellers of a market began to follow its fuel part, and the travellers of a month began to be for the seats of the month (known-defects.md, "Fixed").

The fares are of April 2025 to March 2026, and the price of fuel is that
of the world's day. Until 27 December 2026 no fare followed the fuel. A
network carrier had a surcharge on long international flights, and the
advance sales did not show it to a traveller. Each fare of a carrier now
has a fuel part: what the fare carries of the change in the cost of fuel
from the months of the fares. `internal/sim/fuelfare.go` works it out,
and the tariff asks for it. The surcharge is gone.

**What the pages say.** Each page was read on 27 December 2026.

- **How much, and after how long.** United said on its call of 22 April
  2026: "we expect to recapture 40% to 50% of the increased fuel cost in
  the second quarter, 70% to 80% in the third quarter" and "85% to 100%
  by the fourth quarter." The delay is the seats that were sold before
  the rise: "we sold 23% of our Q2 and 8% of our Q3 capacity at lower
  price points". The prices of new sales moved faster: "within a matter
  of 7 or 8 weeks, we went from yields being up 2% to 3% to yields being
  up 18% to 20%", and "to recover 100% of fuel costs, yields need to
  increase by about 15% to 20%" (fool.com, the transcript of the call).
  Delta said on 8 April 2026: "While historically, fuel recapture has
  lagged 60 to 90 days, we are seeing a quicker response" (fool.com).
  Delta then "recovered about 60 per cent of the fuel cost increase in
  the second quarter", and United "recaptured 72% of additional fuel
  costs through revenue gains in the third quarter" (Reuters, 10 July
  2026 on globalnews.ca, and 22 October 2026 on virginiabusiness.com).
- **A cost of each carrier, and a cost of 1 carrier.** Koopmans and
  Lieshout say of markets with few carriers: "firmspecific cost changes
  will be passed through by a rate of less than half" and "sector-wide
  cost changes are passed through by a rate of more than half" (Journal
  of Air Transport Management 53, 2016, the abstract on
  ideas.repec.org). Ryanair had 80 % of its fuel hedged at $67 a barrel
  in the quarter to June 2026, and "fares fell 6%" while the price of
  fuel rose (corporate.ryanair.com, 20 July 2026).
- **In the fare, within the United States.** "Major U.S. carriers,
  however, don't charge a separate fuel surcharge" (the Associated
  Press, 14 March 2026, on fortune.com). They raise their fares, and
  the rise follows the distance. In March 2012 "Southwest added $2 each
  way for flights up to 500 miles", "$3 each way for flights between 501
  and 1,000 miles" and "$5 each way to fly more than 1,000 miles", and 6
  carriers matched it (heraldnet.com, 26 March 2012).
- **Apart from the fare, on international tickets.** Japan Airlines
  files a surcharge "per passenger per one-way flight segment", by the
  date on which the ticket is issued. The level for January and February
  2027 is from the mean price of Singapore kerosene in October and
  November 2026: $161.68 a barrel, ¥25,616 at ¥158.44 for a dollar. The
  level moved "from the current Zone S, based on a price of ¥24,000, to
  Zone T, based on ¥25,000": 1 step is ¥1,000 a barrel. The amount is by
  the region of the flight, from ¥7,400 to Korea to ¥65,000 to North
  America and Europe (travelvoice.jp, 21 December 2026). IndiGo's fuel
  charge of October 2023 was by the distance of the sector: 300 rupees
  up to 500 km, 400, 550, 650 and 800 for the bands to 3,500 km, and
  1,000 over that (businesstoday.in, 5 October 2023).
- **What a surcharge may be.** The Department of Transportation said in
  2012 that a charge with the name of a fuel surcharge must "reflect a
  reasonable estimate of the per-passenger fuel costs incurred by the
  carrier above some baseline", "calculated based on such factors as the
  length of the trip, varying costs of fuel," "and number of flight
  segments involved" (the notice as crankyflier.com quotes it, 19 March
  2012). The notice is a PDF and was not opened.
- **Who files the fee, and who has it on an award.** The fee has the
  code YQ or YR. "The S1 record is filed and owned by the marketing
  carrier", and "The S2 record is filed and owned by the validating or
  plating carrier" (support.travelport.com, "YQ-YR"). No page that was
  read says how carriers divide the fee on an interline ticket. On an
  award, United's programme lets a member "book awards without
  wallet-damaging carrier-imposed surcharges", and British Airways
  "passes along substantial carrier-imposed surcharges on British
  Airways flights" (awardwallet.com, 18 July 2026).

A paper of 2025 with a rate for each kind of carrier, the rules of
Brazil, Hong Kong, the Philippines, Korea and China, and the amounts of
the carriers of Europe were seen in search results or on pages that were
not read a second time. The world uses none of them.

**The rule.** The pages give the form of the rule. The step, the load
and the floor are the world's own where the text says so.

1. **The price.** A carrier compares what it pays for a gallon today
   with $2.12, the level of the months of the fares. What it pays is the
   mean price over the 60 days to today, less what its hedges pay it for
   each gallon that it burns. $2.12 is the mean of that 60-day mean over
   April 2025 to March 2026. The mean of the spot price in those months
   is $2.23, with the rise of March 2026 in it, and a carrier paid that
   rise in April and May.
2. **The steps.** The difference counts in whole steps of 15 cents a
   gallon, toward 0. 15 cents is Japan Airlines' step of ¥1,000 a barrel
   at ¥158.44 for a dollar. A difference of less than 1 step moves no
   fare, up or down.
3. **The amount.** The fuel part of 1 flight is the steps, times 15
   cents, times the gallons that the carrier burns for a passenger over
   the flight's distance, times the carrier's share, in whole dollars.
   The gallons are those of the carrier's own fleet: a fixed part for
   each take-off and a part for each kilometre, for a seat, over 0.82,
   which is the load of the months of the fares. This is the
   Department's definition: the fuel cost of a passenger above a
   baseline, by the length of the trip and the number of flights.
4. **The form.** Each fare of a flight has the amount, the same for
   each class, within a country and between 2 countries. A fare over a
   connection has the amount of a flight of the market's length and the
   amount of a second take-off. When fuel costs less than in the months
   of the fares the amount is under 0, and it takes no more than half of
   the lowest fare of the market. The world files no fee YQ. A traveller
   pays the same sum in the 2 forms, and each system that reads a fare
   has the part: see below.
5. **The share.** A carrier on autopilot carries all of the change.
   United's new sales did: their prices rose in 7 or 8 weeks by the 15
   to 20 % that recover the whole rise. The delay is that of the 60-day
   mean. Half of a rise of the spot price is in the
   mean after 30 days and all of it after 60, which is Delta's 60 to 90
   days and United's 7 or 8 weeks.

| A flight of | 250 miles | 500 | 1,000 | 1,500 | 2,500 |
| --- | --- | --- | --- | --- | --- |
| Gallons for a passenger of the world's United | 5.9 | 9.0 | 15.4 | 21.7 | 34.3 |
| The fuel part at 9 steps, which is $1.35 a gallon | $8 | $12 | $21 | $29 | $46 |
| The same for the world's Southwest | $7 | $10 | $18 | $25 | $40 |
| The same for the world's Spirit | $7 | $10 | $17 | $24 | $39 |

The table is of the fleets with the cabins, worked out on 27 December
2026. A network carrier has fewer seats in an aircraft with the cabins,
so each passenger has more of its fuel: before the cabins United's row
was 5.2, 8.0, 13.6, 19.2 and 30.4 gallons, and $7, $11, $18, $26 and
$41. 9 steps is a world of seed 1 on 26 January 2027: the carriers of
the United States pay $3.47 a gallon over 60 days. Southwest's 3 bands of
2012 were in the ratio 1 to 1.5 to 2.5, and IndiGo's 6 bands 1 to 3.3.
The world's amounts follow the fuel that is burned, which rises faster
with the distance than those 2 tables.

**Each system that prices a ticket.** A fare is worked out in 1 place,
the tariff of `internal/tariff`, when it files the fares of a market
(`fares`). The fuel part comes into each fare there, from 1 function of
the world, `fuelPart`.

| System | How its price has the fuel part |
| --- | --- |
| The shop of the day | The fare engine prices each offer from the tariff. A traveller compares the fare with what the traveller will pay, which is measured from the lowest regular fare with the fuel part of the market. |
| The advance sales | A traveller is shown the filed fares, which have the part. What the traveller will pay is measured as in the shop of the day, and the count of the travellers of a market follows the part. |
| The distribution systems and a carrier's own system | jetway's gateway prices a new record from the same tariff, or keeps the quote that the shop made from it. |
| The brands | A brand's step is a share of the lowest regular fare as filed, with its fuel part. A basic fare at a step of -0.20 has 0.8 of the part. |
| The groups | A group offers a share of the lowest regular fare without the fuel part, and its record has the offer with no tax and no fee. The carrier holds the offer against fares that have the part, so it takes fewer groups when fuel costs more. |
| An award | An award has no fare, no tax and no fee. The carrier collects no fuel part on it, as United collects no surcharge. |
| An interline ticket | The fare is divided by the miles of each flight, and the carrier that flies a flight has its part of the fare, with the fuel part in it. |
| Revenue management | The value of a class is its filed fare, with the part. |
| A denied boarding | The compensation is counted from the filed fare of the class, with the part. |

**The travellers.** A traveller will pay up to a sum that is measured
from the lowest regular fare of the market. Half of the leisure
travellers will pay 1.2 times that fare. That curve is the choice among
the fares of 1 market as they are filed. Until 30 December 2026 the
world also used it for a price that each carrier raises. The lowest
regular fare was that of the months of the fares, and each fare had the
fuel part over it. The day of 26 January 2027, at $3.33 a gallon, was
flown with the part and with no part. With the part Air Canada carried
14.0 % fewer passengers, for 8.0 % more revenue a passenger and 7.1 %
less revenue. Emirates carried 21.3 % fewer for 11.8 % less revenue, and
United 11.3 % fewer for 5.0 % less. That is an elasticity near -2. A
network carrier of that world lost revenue when it carried the fuel.

The study that InterVISTAS made for the International Air Transport
Association in 2007 has the elasticity of the count of travellers by
how wide a change of price is: -1.4 for the fares of 1 route, -0.8 for
each route of a country and -0.6 for a group of countries
([research/rm-fares.md](research/rm-fares.md), section 4.8, and
dwuconsulting.com, "The Traffic Forecast Is the Credit", read on 30
December 2026). In the third quarter of 2022 United's revenue for a
seat-mile "was up more than 25% from 2019", with a load factor "a point
higher at 87.1%", on a tenth less capacity (airwaysmag.com, 19 October
2022). A search result gives its fuel at $3.81 a gallon in that
quarter. That page was not opened.

The world now has 2 parts (`internal/sim/fuelfare.go`).

1. **The fare of the market.** The fare from which a traveller's money
   is measured has the fuel part of the market in it. That part is what
   the carriers of the market carry at the rule of the autopilot, each
   with its hedges and its own fleet, as a mean by their seats. No lever
   of a carrier moves it. A carrier that carries more than that part is
   over the market, and its travellers answer as they answer any dear
   fare. A market that no carrier flies nonstop has the part of the home
   carrier of its origin. The part of a market is of the UTC day of the
   world for each of its carriers: a traveller compares them at 1
   moment. A carrier's own fares have the part of its own operating
   day.
2. **The count.** The travellers of a market are fewer by the price.
   The price is the mean fare of the market, which is the lowest regular
   fare times 1.21. The count is the price with the part over the price
   without it, to the power of -0.8. A lowest regular fare of $165 with
   a part of $25 has 0.91 of its travellers.

The world uses -0.8 and not -0.6. A carrier's hedges and its lever make
the change uneven, and -0.8 loses more travellers. The study has a
multiplier for each region, from 0.6 over the Pacific to 1.4 in Europe.
The world uses none. The count is in the advance sales. The shop of the
day has the same count of travellers at each price of fuel.

**A ticket that is sold.** A record is priced 1 time, when it is booked.
The coupons, a reissue and a refund read the price of the record. A
ticket that was sold before a change of the steps keeps its price. A
test books 2 tickets at 12 steps, moves the world to 13 steps, reissues
them, and reads the same amounts.

**When the steps change.** The steps are worked out from the world's
date, the shocks to the market and the carrier's hedges, and no message
tells a machine of them. Each machine of a world has the date. A hedge
that a seat takes and a shock stay on 1 machine:
[known-defects.md](known-defects.md) has that. The date moves at
midnight. A price that is worked out after midnight has the new part,
and the tape of a carrier with a seat says that its steps changed. A carrier's records of its booking windows keep bookings by
class and by time, and each sale as a share of the full fare of its own
day. A record with days of 2 levels has no dollars of the old level in
it. The limits of a flight are worked out from the record at the fares
in force.

**Outside the United States.** The fares of another region are a share
of the fare line, and the fuel part is not: a gallon costs what it costs
in each region. At the same steps and the same distance the part is a
larger share of a fare of Europe than of a fare of the United States.
The rule uses the price of the Gulf Coast.
It leaves out the differential of a region, which is 10 to 24 cents in
Europe, and the charge of a station.

**The carrier's choice.** The lever `fuelfares` of the pricing
department sets the share: `count` is the per cent from 1 to 200,
`status off` carries nothing, and `status clear` is the autopilot's rule
again. The answer says the policy as it is. The `economy` tool has the
share, what the carrier pays, the level of the months of the fares, the
steps and the amount at 6 lengths of flight. The `fares` tool has the
part of each carrier. The pricing part of a carrier's page says it in 1
line. The audit keeps the lever. A hedge changes what a carrier pays, so
the `hedge` lever moves its prices too. In a market that 2 carriers fly,
a carrier whose part is under the mean part of the market's seats has a
larger pool of travellers in the advance sales, and the shop of the day
sends travellers to the lower price. A test holds both on the small
world.

**What is not built.**

- **The seats that a carrier takes out.** United flew a tenth less
  capacity in the third quarter of 2022 than in 2019, and its flights
  were fuller. The research has a cut of 4 to 11 % of the capacity
  within 2 quarters of a rise of 50 % or more
  ([research/fuel.md](research/fuel.md)). No carrier of the world takes
  a flight out when fuel costs more. So a carrier of the world has the
  whole cost of the fuel of each seat, and fewer travellers for it.
- **The seats that were sold before a rise.** A world sells the booking
  windows of a flown day in 1 pass, at the fares of the day on which it
  sells them. So a carrier of the world has the new price on each seat
  at once, where United had sold 23 % of a quarter at the old price.
- **A rival that does not follow.** A desk of the autopilot does not
  take its fuel part back when a rival carries less. The pricing desks
  are also no longer told that fuel rose. Until 27 December 2026 a desk
  tried an increase 3 times as often after a rise of 5 % in a month,
  and the rise would now go into the fares 2 times.
- **The fee YQ.** An airline files the amount apart from the fare on an
  international ticket, and some programmes collect that fee on an
  award. The world has the amount in the fare, and an award has none.
  A first build had the fee on the international flights of a network
  carrier. The advance sales then valued a trip at its fare with no
  fee, beside local trips whose fares had the part. On the day of
  Europe, before the cabins, Lufthansa's revenue was 1.1 % lower with
  that fee than with no fuel part, and 1.6 % higher with the part in
  the fare. With the cabins it is 1.1 % higher with the part.
- **A larger amount in a front cabin.** The amount is the same for each
  class. A seat in a front cabin takes more of the aircraft.
- **The projections.** The value of a passenger in a projection of a
  new service or of a cancellation has about a third of the fuel part.

### Calibration

A test fills a US world of 12 carriers and 12,237 flights and compares
the result with the report. The test first sells 30 days of booking
windows, so that each flight's class limits come from its own record.
The report is of airlines that know their flights. Those airlines
overbook, and about 1 of their bookings in 10 does not come. The
carriers in the test do the same.

| Measure | Target | Result |
| --- | --- | --- |
| Load factor, of passengers carried | 0.82, held from 0.80 to 0.84 | 0.837 |
| Price paid with the taxes, as a share of the report's line | 1.00, held from 0.97 to 1.03 | 0.995 |
| Ultra-low-cost carriers, as a share of their markets | 0.749 in the report | 0.76 |
| Bookings that do not come | about 0.10 | 0.091 |
| Passengers denied boarding in each 10,000 carried | 4.4 in 2018, 10 in 2012 | 5.8 |
| Travellers turned away by a limit who take another departure | 0.15 to 0.55 | 0.27 |
| Seats booked that are cancelled before the day | 0.046 to 0.144 at 1 airline | 0.059 |
| Travellers at full fare in the main cabin | 0.05 to 0.12, the world's own | 0.050 |
| Travellers on the deep discounts | 0.45 to 0.65, the world's own | 0.537 |
| Travellers who chose a fare that the engine refused | 0 | 0 |

| Trips | Price paid with the taxes, as a share of the line | Share of what the travellers paid |
| --- | --- | --- |
| Under 500 miles | 1.081 | 0.176 |
| 500 to 999 miles | 0.997 | 0.373 |
| 1,000 to 1,499 miles | 0.946 | 0.239 |
| 1,500 to 2,499 miles | 0.978 | 0.175 |
| 2,500 miles or more | 1.009 | 0.037 |

| Cabin | Seats | Booked at departure, of its seats | Share of the fares | Fare for a passenger and leg | The same, over the main cabin |
| --- | --- | --- | --- | --- | --- |
| Business, which is first class inside the United States | 89,016 | 0.671 | 0.089 | $471.92 | 3.02 |
| Premium economy | 2,520 | 0.488 | 0.002 | $608.95 | 3.90 |
| Main cabin | 1,966,554 | 0.933 | 0.908 | $156.29 | 1.00 |

The results are of 27 December 2026, with the cabins. The carriers keep
0.862 of what the travellers pay. A network carrier is paid 1.088 of
the line, a low-cost carrier 0.972 and an ultra-low-cost carrier 0.764.
The test holds each band of distance within a tenth of the line. The
world's own mix puts the shortest trips 8 % over the line and the trips
of 1,000 to 1,499 miles 5 % under it.

The cabins moved the world, and it was calibrated again. A traveller
chooses a cabin, where a fixed share of the travellers flew in front
before, and a network carrier's aircraft has the seats of its layout,
which are 8.8 % fewer seats in the compiled sky. 4 constants moved and 1
rule.

| Constant | Before | Now |
| --- | --- | --- |
| The mean worth of 1 hour of room, `comfortMean` | $35 | $180 |
| The mean fare over the lowest regular fare, `mixRatio` | 1.258 | 1.21 |
| Travellers who consider a flight for each passenger in a seat, `pool` | 100 for 66.2 | 100 for 68.4 |
| The same on a carrier that sells by brand, `BrandedPool` | 100 for 71 | 100 for 73.3 |
| The advance purchase of class D | 3 days | 7 days inside 1 region, 21 between 2 |

- **The seats in front do not bring the level back alone.** With the
  constants of 26 December the world paid 0.949 of the line. A front
  cabin 2 times as full raised that by less than 1 point: 3 parts in 4
  of what the front gained, the main cabin lost. The fares are filed 4 %
  higher (`mixRatio`), and the pools are 3 % smaller for the smaller
  aircraft.
- **The front cabin is 0.67 full of passengers who bought its fares.**
  Delta's president gave 75 points paid in 100 seats for its domestic
  first class in 2024 (see [what the cabins carry](#what-the-cabins-carry)).
  The world is not at that figure. With a higher worth of room the
  front fills more, and fewer travellers pay full fare in the main
  cabin: the share at full fare is at its lower bound of 0.05. The load
  is near its upper bound of 0.84, and a larger pool of travellers
  raises both. The 2 bounds were not moved.
- **The 2 bounds on the classes are the world's own.** The share of the
  travellers at full fare counts class Y of the main cabin. It was
  measured on the world of 18 November 2026, at about 1 traveller in 9,
  and the bound was put around that figure. No published figure is
  behind it. A traveller in a class of the front cabin with a refund is
  not in it.
- With 14 days for class D on each market the front cabin was 0.41 full
  and its passengers paid 3.25 times the main cabin's fare. With 3 days,
  as before, it was 0.64 full at the same worth of room, and the share
  at full fare was 0.049, under its bound.

The results before the cabins were of the same day, with the base fares
filed from the line less the taxes: 0.837 full at 1.002 of the line,
with the shortest trips 9 % over the line. No constant of the
calibration moved for the taxes: the travellers choose among base
fares, and each base fare is the same share of the market's reference
fare as before.

The [fuel part of a fare](#the-fuel-part-of-a-fare) does not move these
results. The test files its fares with no world, and a fare has no fuel
part there, as it has none at the price of the months of the fares. The
test was run on the code before the fuel part and on the code with it,
on 27 December 2026. The 2 outputs are the same in each of their 47
lines.

On the day of the change and before it, the test flew 0.836 full with
the base fares at 0.996 of the line. The results before that were of 24
December 2026, with each network carrier and each low-cost carrier
selling its main cabin as 3 brands: 0.836 full with the base fares at
1.008 of the line. The section
"Brands" describes them. The brands moved the world, and it was
calibrated again. A basic brand on the classes K and L sells to
travellers who found the cheap classes closed and did not buy. With
the brands and the old pool of travellers the world flew 0.851 full at
1.038 of the report's line, and the test failed on its 2 limits. The 2
limits were not moved. On a carrier of a kind that sells by brand, 100
travellers who consider a flight now put 71 passengers in seats. On an
ultra-low-cost carrier they put 66, as before. Without brands the world
flew 0.837 full at 1.015 of the line.

The results before were of 23 December 2026, with each carrier's network
programme pricing its legs in the booking window, with travellers
recaptured and with bookings cancelled. Those 2 mechanics moved the
world, and it was calibrated again. 100 travellers who consider a
flight now put 66 passengers in seats, where they put 67. The fares are
filed 6 % higher, because the bookings at full fare are cancelled most
and the passengers who fly pay less of the ladder. Before the 2
mechanics the world flew 0.835 full at 1.020 of the report's line, and
denied boarding to 4.7 passengers in 10,000.

The targets for the no-shows and the denied boardings are from the
Government Accountability Office's report on denied boarding
(GAO-20-191, 2019). The denied boardings, the recaptured travellers and
the cancelled seats are checks and not fits. No constant was moved to
meet them. The carriers keep the fares of cancelled bookings that
cannot be refunded, which is 2.5 % of their fares.

The test fails when a change to the ladder, the class limits or the
traveller model moves these results. The test output says which constant
to move. On the tariff's fixed class limits, with no cabin sold past its
seats, the same world books 0.75 of its seats and flies 0.68 full.

## Travellers

`internal/market` holds the passenger choice model of the Passenger
Origin Destination Simulator (PODS). Boeing built PODS, and the
Massachusetts Institute of Technology has used it since 1994 to compare
revenue management systems. The constants are the published ones.

- A traveller is on business or on leisure. In a short market 30 % are
  on business, which is an estimate.
- Each traveller has a maximum price. Half of the leisure travellers
  pay 1.2 times the lowest fare. Half of the business travellers pay
  7.5 times the lowest fare.
- Each traveller puts a cost on each restriction. For a business
  traveller a Saturday night costs 2.25 times the lowest fare. A fare
  with no refund costs 0.75 times, and so does a change fee. For a
  leisure traveller the 3 costs are 1.75, 0.25 and 0.25.
- A connection, each hour away from the wanted departure, and a booking
  outside the traveller's own channel also have costs. These 3 costs are
  estimates.
- A traveller in a carrier's loyalty programme values that carrier at
  15 % of the lowest fare, and an alliance partner at half of that.
  Both values are estimates.
- Leisure travellers book early. Half of the business travellers book
  in the last 14 days.

A traveller removes the offers above the maximum price and takes the
offer with the lowest total cost.

The live demand uses this model. A traveller wants a trip between 2
airports. The simulator lists each carrier's nonstop flights and each
connection that meets the minimum connecting time. The fare engine
prices each offer at the lowest fare that the rules, the channel and the
open classes allow, as of the traveller's own booking date. The booking
carries that quote. In the test world a carrier that cuts its fares 20 %
goes from 186 sales to 218. A carrier that raises them 25 % goes to 139.

The advance sales use the same model. For each flight the simulator
draws a pool of travellers and sells to them in the order of their
booking dates.

A booking of the advance sales is 1 direction of a trip. Of the leisure
travellers 70 % come back, and 75 % have a Saturday night away. Of the
business travellers 80 % come back, and 20 % have a Saturday night away.
A traveller who comes back can buy a fare of a round trip for this
direction, at the fare of 1 direction. The record has the fare basis of
the round trip and 1 fare component. The other direction is a booking of
its own day. A traveller who does not come back is shown the fares of 1
direction alone. Until 30 December 2026 the advance sales showed a fare
of a round trip to no traveller.

A traveller who comes back, and whose stay has no Saturday night, can
stay one. The night has a cost to the traveller: 1.75 times the lowest
fare for a leisure traveller and 2.25 times for a business traveller, as
above. The advance sales show the fare of a round trip with that cost,
as the shop of the day does. So the traveller buys a fare with no such
rule where the traveller will pay it, and the fare of the round trip
where not. The choice model has a restriction as a cost: a traveller
removes the offers over the maximum price alone
([research/rm-fares.md](research/rm-fares.md), section 4.7). Of the
leisure travellers 52.5 % have the fare of a round trip with no cost of
the night, and 17.5 % with it. Of the business travellers 16 % have it
with no cost and 64 % with it. Until 31 December 2026 the advance sales
showed the fare to the first group alone. The share of the travellers
who come back is the world's own, for each market. A search result gives
39 to 44 % of the itineraries within the United States as one direction
alone, which is a quarter of the bookings of 1 direction. No page with
the share on a long market was opened.

**The load of the advance sales.** `skyd -fill 0.85` is a load that
flies, as a carrier's report has it: the share of the seats with a
passenger who comes and has a seat. The advance sales draw a pool of
travellers for each seat of that load. Of 100 travellers of a pool on a
flight inside the United States, 73 fly (`fill.BrandedPool`, held by
`TestFillSellsTheReportsFares`). Some find each fare too dear, a limit
turns some away, some cancel, and 1 booking in 12 is of a passenger who
does not come. So a flight that flies 0.85 of its seats holds bookings
for about 0.93 of them at departure, and a carrier that overbooks sells
past its seats for that. Until 31 December 2026 the flag and the fill
said that the load was the bookings at midnight, and the tables of this
document held the flown load of the world against the load of a report
with no word on it. A load in this document is the flown load, unless
the text says booked.

**The pool of a flight between 2 regions.** On a market between 2
regions fewer of 100 travellers will pay a fare as it is filed. A
network carrier files its lowest classes there for a round trip, and a
traveller who does not come back cannot buy them. The market has 2
travellers in 10 on business, where a short market has 3. With the pool
of a flight inside the United States such a flight flew 0.73 of its
seats where the fill was told 0.85. The table T-100 of July 2025 to June
2026 has the flights between the United States and another country
0.816 full by seats, and the flights within the United States 0.793. So
the pool of a flight has a factor (`internal/sim/pool.go`): the share of
the travellers who will pay 1 of its fares with the rules and the
travellers of a market inside 1 region, over the share on the market as
it is. Each share is counted on 4,000 travellers, with each class on
sale. The fares are those of a multiplier of 1 with the fuel part of
the market: a carrier that moves its prices does not move its pool, and
its travellers answer the price itself. A flight inside 1 region has a
factor of 1. In a test world United has 1.21 between New York and
London, and Southwest 1.01. The factor is not a lever, and no tool has
it.

The sales of the day differ. A booking of the day has the flights of
the return, and the fare engine prices the 2 directions together. A
traveller who comes back with no Saturday night away is also offered
the stay with one, at the cost of that restriction. The advance sales
do not make that offer.

### The children and the infants of a party

A party is drawn with its kinds before it buys. 28 parties in 100 of 2
or more have 1 to 3 children of 2 to 11 years, each in a seat, and 1
adult at the least. 3 parties in 100 have an infant under 2 years on an
adult's lap, who takes no seat. The shares are the model's.

Each passenger pays the fare of its kind, and the rule is by the kind of
market ([research/shared-money.md](research/shared-money.md), section 9):

| Trip | Child in a seat | Infant on a lap |
| --- | --- | --- |
| each airport in the United States | the adult's fare | nothing |
| each other trip | 75 % of the adult's fare | 10 % of the adult's fare |

The 75 % and the 10 % were read on pages of carriers and of a travel
site. The adult's fare for a child inside the United States is recalled:
no page that was read says it in so many words. A real tariff files the
discount with the rule of each fare, and the fare engine of jetway has 1
table for each market. So the world prices a child inside the United
States as an adult, and does not ask the engine for an infant on a lap
there.

1 sale has 1 sum. The advance sales count for a party the fares of its
kinds, and so do the kept fare of a booking that is cancelled and the
fares by brand, by cabin and by leg. The record of the booking is
priced with the same kinds.

The record that revenue management learns from is not a count of the
revenue. It has each seat at the fare of its class, as before. A class
is open or closed for each passenger, so the value of a seat that it
protects is the fare that an adult pays. With the fares of the kinds in
that record, a class in which a family had booked had a value under its
own fare, and an analyst's price of a seat at the fare of class B
closed class Y.
The record draws its own passengers first, as it did before, and is
then made to agree with the kinds of the sale: a child that the party
does not have is an adult, and a child that the record does not have is
made of an adult. The record's own draws stay because the records and
the travellers of a day have 1 stream of draws: with a draw less, each
later flight has other travellers.
Until 31 December 2026 the sale counted each seat at the adult's fare,
and the record had the children of its own draw: the window of the
revenue desk and each trial were higher than the ledger. The shop of
the day sells to adults only.

### Who chooses which cabin

A traveller chooses a cabin. Until 26 December 2026 a fixed share of the
travellers flew in front, and they bought no fare of the main cabin.

- **The worth of room.** Each traveller puts a worth on 1 hour in a seat
  with the room of 1 more main cabin seat. The worth is drawn around a
  mean of $180. That mean is the world's own, and the calibration sets
  it: it is the mean at which the front cabin of the test world is
  fullest with each measure of the calibration inside its bound. It was
  $35 before the calibration with the cabins.
- **The room of a seat** is in main cabin seats: 1.5 for the front seat
  of a narrow-body, and 1.5 for premium economy, 4 for business and 5
  for first on a wide-body. These are the cabin class factors by which
  IATA's Recommended Practice 1726 divides the carbon dioxide of a
  flight between its passengers. They were read in a search result, and
  the document was not opened. Pages that were opened agree with 2 of
  them. Delta's page gives a first class seat of its 737-800 as 20.9
  inches wide at 38 to 39 inches of pitch, and a main cabin seat as 17.3
  inches at 31: that is 1.5 times the room. A page of
  australianfrequentflyer.com.au says that premium economy has "roughly
  40-50% more space than an Economy seat".
- **The worth of a cabin** on a flight is the hours of the flight,
  multiplied by the room that its seat adds, multiplied by the
  traveller's worth of an hour. For the mean traveller a front seat on a
  flight of 150 minutes is worth $225. On a flight of 8 hours premium
  economy is worth $720, business $4,320 and first $5,760. Half of the
  travellers put less than $125 on the hour, and 1 in 10 more than
  $414.
- **The choice.** A traveller is shown each fare on sale in each cabin
  that the aircraft of each flight of the trip has. An offer costs the
  traveller its price and the costs of its rules, less the worth of its
  cabin. The traveller takes the offer with the lowest cost.
- **Who pays.** The most that a traveller pays is held against the price
  alone. A traveller on leisure with the lowest regular fare as the most
  buys no seat in business, whatever the worth of the room. Premium
  economy therefore sells to the traveller who puts a worth on room and
  cannot pay for business. Of 100 travellers on business, 35 have an
  employer that pays for business on a flight of 6 hours or more, and 25
  an employer that pays for premium economy. A cabin that the employer
  pays for is worth 10 times as much to the traveller, and the most that
  the employer pays still holds. The 3 numbers are the world's own. No
  survey of travel policies was read.
- **The day's own travellers** are shown 1 cabin at a time by a seller.
  Such a traveller picks the cabin first, by the lowest fare that the
  seller files in each cabin, and shops in that cabin.

### The calendar

A world sells and flies 1 date of the wire, again and again. Its days
still have a calendar. The world's day number counts from 0, and day 0
has the date on which the world's economy starts. With `skyd -calendar`,
which is the default, that date has a day of the week and a month that
count. With `-calendar=false` each day has the same travellers, and each
flight flies each day. Until 25 December 2026 each day had the same
travellers.

The Transportation Security Administration of the United States
publishes the count of passengers at its checkpoints for each day
(<https://www.tsa.gov/travel/passenger-volumes/2025>). The table of 2025
has 365 days and 906,735,976 passengers. These are the means of each day
of the week and of each month, over the mean of all days.

| Day | All travellers | On business | On leisure |
| --- | --- | --- | --- |
| Monday | 1.056 | 1.30 | 0.96 |
| Tuesday | 0.871 | 1.15 | 0.77 |
| Wednesday | 0.914 | 1.15 | 0.82 |
| Thursday | 1.065 | 1.30 | 0.98 |
| Friday | 1.079 | 1.10 | 1.07 |
| Saturday | 0.916 | 0.40 | 1.11 |
| Sunday | 1.102 | 0.60 | 1.29 |

| Month | All travellers | On business | On leisure |
| --- | --- | --- | --- |
| January | 0.854 | 0.95 | 0.82 |
| February | 0.900 | 1.00 | 0.86 |
| March | 1.003 | 1.05 | 0.99 |
| April | 0.996 | 1.05 | 0.98 |
| May | 1.031 | 1.08 | 1.01 |
| June | 1.097 | 1.02 | 1.13 |
| July | 1.105 | 0.85 | 1.20 |
| August | 1.043 | 0.85 | 1.12 |
| September | 0.967 | 1.08 | 0.92 |
| October | 1.027 | 1.12 | 0.99 |
| November | 0.963 | 1.05 | 0.93 |
| December | 1.005 | 0.90 | 1.04 |

- **All travellers** is the count. The rows of the table were read
  through a tool that reads a page for a model. Their count for each
  month was checked, and 33 dates were read a second time. Each of the
  365 rows was not checked by hand.
- **On business** is the world's number. No public figure for the share
  of business travel by the day of the week or by the month was read.
  The quarters of the column follow the trips on business of the
  residents of Canada in 2023, by all means of transport
  (<https://www150.statcan.gc.ca/n1/daily-quotidien/230825/t001c-eng.htm>).
- **On leisure** is what the count leaves, with 27.5 % of travellers on
  business. Airlines for America has 25 to 30 %
  (<https://www.airlines.org/dataset/air-travelers-in-america-annual-survey>).

**The seats of a month.** The count of a month is not the travellers
for each seat of the world. An airline flies fewer seats in a month with
fewer travellers, and the schedule of the world is the same in each
month. The table T-100 Segment (All Carriers) of the Bureau of
Transportation Statistics has the seats and the passengers of each month
(<https://www.transtats.bts.gov/DL_SelectFields.aspx?gnoyr_VQ=FMG>).
`scripts/t100_months.py` works the months out from its 12 files of July
2025 to June 2026. Scheduled passenger service to, from and in the
United States has 3,777,161 seats and 3,013,268 passengers on the mean
day.

| Month | Seats on the mean day | Over the mean day of the 12 months | Passengers, the same | Travellers for each seat of the world |
| --- | --- | --- | --- | --- |
| January 2026 | 3,392,103 | 0.898 | 0.853 | 0.951 |
| February 2026 | 3,554,250 | 0.941 | 0.912 | 0.956 |
| March 2026 | 3,790,219 | 1.003 | 1.009 | 1.000 |
| April 2026 | 3,878,112 | 1.027 | 1.001 | 0.970 |
| May 2026 | 3,835,222 | 1.015 | 1.023 | 1.016 |
| June 2026 | 3,970,460 | 1.051 | 1.093 | 1.044 |
| July 2025 | 4,067,988 | 1.077 | 1.127 | 1.026 |
| August 2025 | 3,908,161 | 1.035 | 1.064 | 1.008 |
| September 2025 | 3,690,275 | 0.977 | 0.968 | 0.990 |
| October 2025 | 3,806,710 | 1.008 | 1.018 | 1.019 |
| November 2025 | 3,667,570 | 0.971 | 0.935 | 0.992 |
| December 2025 | 3,746,444 | 0.992 | 0.987 | 1.013 |

The passengers of the table are within 0.03 of the count of the
checkpoints in each month. The last column is the count of the
checkpoints over the seats: 0.854 over 0.898 for January. The world
divides the factor of each kind of traveller by the seats of the month.
Until 30 December 2026 it did not. A January day then had 0.854 of the
travellers for each seat that the world flies on the mean day, where
the airlines of the table had 0.951. No table of the seats of each day
of the week was read. The schedule of the world has its own days of the
week, so the factor of a day of the week stays the count's.

The factor of a date is the factor of its day of the week multiplied by
the factor of its month, over the seats of the month
(`internal/market/day.go`). A market with 30 % of its travellers on
business has 0.85 of its travellers on a Tuesday in January, and 43 % of
them are on business. On a Sunday in July it has 1.15 of its travellers,
and 12 % are on business. The seats sold before the day are sold to the
travellers of the date. The day's own travellers have the mix of the
date and the count of each day.

November 2025 has the flight cuts of a government shutdown, so its count
is probably low. The count is of 1 country and 1 year.

**A week.** The 12 largest carriers of the compiled sky sell the booking
windows of 21 days, and then of the week from Monday 1 March 2027
(`TestWhatAWeekOfTheCalendarCarriesOnAWorld`, 26 December 2026). Each
day has the flights of its day of the week and the travellers of its
date. The figures are the seats that are sold before each day.

| Day | Flights | Seats | Passengers | Share of the seats | Fares |
| --- | --- | --- | --- | --- | --- |
| Monday | 35,272 | 6,622,520 | 6,039,342 | 0.912 | $969 million |
| Tuesday | 31,222 | 5,885,520 | 4,721,763 | 0.802 | $758 million |
| Wednesday | 35,272 | 6,622,520 | 5,464,344 | 0.825 | $861 million |
| Thursday | 35,272 | 6,622,520 | 6,063,431 | 0.916 | $977 million |
| Friday | 35,272 | 6,622,520 | 6,035,850 | 0.911 | $947 million |
| Saturday | 31,222 | 5,885,520 | 4,675,438 | 0.794 | $651 million |
| Sunday | 35,272 | 6,622,520 | 5,895,558 | 0.890 | $861 million |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher. The table is
of before the seats of a month. March has 1.003 of the seats of the mean
day, so its week has 0.3 % fewer travellers now.

A Tuesday has 0.78 of the passengers of a Monday, and a Saturday 0.77.
At the checkpoints a Tuesday has 0.82 of a Monday, and a Saturday 0.87.
A Saturday has the fares of leisure travellers: $139 a passenger, where
a Monday has $160. On the 4 busy days the cabins are 0.89 to 0.92 full,
so a Sunday does not carry more than a Monday.

## Brands

A carrier sells a cabin as a ladder of brands. A brand is the fare of a
booking class with a step in the price and a list of what the price
includes. A traveller chooses 1 brand. `internal/brand` holds the
ladders. jetway carries the brand of a fare, of a booked segment and of
an NDC order. Its `docs/protocols.md` describes that under "Branded
fares".

### What the public pages say

- ATPCO says that an airline makes a branded fare when it bundles its
  fares "with options and features". The attributes are "such as
  refundability and miles accrual" and "a pre-reserved seat, baggage,
  and meal" (info.atpco.net/what-is-branded-fare).
- An airline files what a brand includes as optional services of the
  type "Z - BRANDED FARES" (the help pages of ATPCO's FareManager, "Create
  and Update Services"). ATPCO's record layouts are not on a page that
  was read, and nothing here follows them.
- Travelport says that "each brand exists as a tier in relation to other
  brands within an airline program" (its uAPI help, "Branded Fares").
  Its pricing interface gives each attribute of a brand as included,
  chargeable or not offered.
- An NDC message names the brand of a fare component with a price class
  (IATA's page "Price Classes", and Iberia's NDC pages for the 17.2
  messages).
- Delta's agency page "New Fare Basis Code Structure" says that the
  second from the last character of a fare basis code identifies the
  branded product.
- Delta, JetBlue and Southwest list what each of their brands includes
  on their own fare pages. The default ladder follows those lists.

### The ladder

A brand's fare is the fare of the class as filed plus the brand's step.
The step is a share of the market's lowest regular fare, which is the
fare of class V. The amount is rounded to a dollar. A brand of step 0
is the fare as filed, and each ladder has 1 such brand. A trip over 2
legs with a through fare has the step 1 time, from the through market.
The brands of a cabin share the seats of each class. Revenue management
opens and closes classes, and a brand is on sale when its class is.

A network carrier and a low-cost carrier have a default ladder of 3
brands in the main cabin. An ultra-low-cost carrier has no ladder: its
price list already charges for each service.

| Brand | Step | Classes | Refund | Changes | Seat | Bags in the price | Boarding first | Miles |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| `BASIC` | -0.15 | K L V S N | No | None | Not in the price | None | No | 0 |
| `MAIN` | 0 | Each class | As the class | As the class | Yes | As the price list | No | 1 |
| `FLEX` | +2.00 | B M H Q K L V S N | Yes | Free | Yes | 1 | Yes | 1.4 |

The contents follow Delta's page for its main cabin. Main Basic has no
change, no seat selection and no miles. Main Classic earns 5 miles for
each dollar and Main Extra earns 7, which is 1.4 times as many. Main
Extra is refunded to the original form of payment.

The 2 steps, the classes of each brand and the 1 bag of Flex are the
world's own numbers. The steps were set with the calibration: Basic at
-0.15 sells 15 % of the seats that are sold in a brand. A page of
liveandletsfly.com gives basic economy as 12 % of United's domestic
passengers in 2023, and a page of thriftytraveler.com gives 16 % later.
A page of ajc.com from 2015 says that about 65 % of the shoppers who see
Delta's basic fare buy a dearer one. In the calibration world the mean
seat sells for $135 in Basic, $158 in Main and $335 in Flex, on 27
December 2026 with the base fares less the taxes. Before that the 3
were $155, $181 and $385. Pages of
aerocorner.com put a basic fare $35 under the main cabin for each
direction at American, and $42 at United. Flex sells 1.1 % of the
seats. No report of that share was found.

The fare basis code of a brand that is not the fare as filed is the
filed code and the first 2 letters of the brand's code: `KA14` is
`KA14BA` in Basic. That form is the world's own. A ladder has 5 brands
at most in a cabin, and a step is from -0.5 to 4.0.

### Who chooses which brand

A traveller is shown each class on sale as each brand that is filed on
it, and takes the offer with the lowest total cost. The costs are those
of the traveller model, with 3 additions.

- A fare with no refund and a fare with a change fee cost what the
  model says. A brand changes the terms of the class: Flex has a refund
  and no change fee on each class.
- A brand with no change at all costs the traveller the cost of a
  change fee a second time. That is the world's own rule.
- A traveller who wants to choose a seat adds the carrier's price of a
  seat to a brand that has none. 45 % of the travellers want one, which
  is the share of passengers who pay for a seat on the carrier's price
  list.

The bags and the miles are not in the choice. A traveller with a bag
does not count the bag fee against Basic. The live demand shows a
traveller the seller's lowest fare in each brand in the same way.

### What a brand gives

- **Before the day.** A booking is cancelled, and its passenger stays
  away, by the terms of the brand. A Flex fare is given back when it is
  cancelled. The carrier keeps a Basic fare.
- **At the airport.** `internal/extras` sells by the brand. A passenger
  in Flex pays for no first bag and is not sold boarding first. A
  passenger in Basic pays for a seat only when the booking asked for
  one. The request is the special service request `RQST` on the record
  and on the name list. Travelport's list of codes gives `RQST` as
  "seat in request". The coupon of the ticket has the brand's allowance,
  `0PC` or `1PC`.
- **After a cancellation.** A passenger whom the carrier moves keeps
  the brand on a flight that the carrier sells, and has no brand on
  another carrier's flight. A flight that is put back with the
  `reinstate` lever opens from a new name list, and the airport reads
  each booking's brand from it again. The brand takes nothing from a
  passenger of a cancelled flight: the law gives the money back on each
  fare, and another flight has no fee.
- **On the scorecard.** `sales.brands` has the passengers and the fares
  of each brand on the carrier's flights of the day.

### What the brands do to a day

A test sells and flies 1 day of 4 carriers of the compiled world 2 times
from the same seed: Alaska, Aegean, British Airways and Jetstar, with
1,532 flights. The day is 25 December 2026. The first time no carrier
has brands. The second time each carrier has the default ladder. The
test is `TestWhatTheBrandsDoToADayOnAWorld`.

| Measure | No brands | Default ladders |
| --- | --- | --- |
| Seats booked in the booking windows | 253,403 | 262,555 |
| Passengers on board | 234,113 | 242,475 |
| Revenue | $83.28 million | $88.62 million |
| Extras | $4.39 million | $4.44 million |
| Seats chosen in advance, a part of the extras | $363,044 | $296,002 |
| Profit of the day | $19.19 million | $24.09 million |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The day also had the fuel of a world of seed 0, where the world file has
seed 1. Until 27 December 2026 the measure did not keep the seed of its
world, and the price of fuel after 17 November 2026 is drawn from the
seed. On 26 January 2027 the reference price is $4.02 a gallon with
seed 0 and $3.33 with seed 1. The measure keeps the seed now. The day
was not flown again, so each profit of this section is of the dearer
fuel.

| Brand | Seats | Share of the seats in a brand | Fares | A seat |
| --- | --- | --- | --- | --- |
| `BASIC` | 43,368 | 0.173 | $9.43 million | $217.54 |
| `MAIN` | 204,588 | 0.816 | $39.74 million | $194.24 |
| `FLEX` | 2,611 | 0.010 | $0.93 million | $355.60 |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The 4 carriers do not gain alike. British Airways flies 0.666 full with
no brands and 0.746 with them, and its revenue goes from $37.05 million
to $42.47 million. Basic sells its long flights where the cheap classes
were closed, so a seat in Basic pays more than a seat in Main across
the 4 carriers. Jetstar flies 0.905 full with no brands and 0.867 with
them, and its revenue goes from $14.79 million to $13.76 million. It
meets fewer travellers, as each carrier of a kind that sells by brand
does, and it sells 2.4 % of its seats in Basic. The pool of travellers
was calibrated on the US world as a whole. It is not neutral for each
carrier.

### What the brands leave out

- **The front cabins.** The default ladder has no brands in business or
  first. A plan can file some.
- **A change for a fee.** No traveller changes a booking, so free
  changes have a value in the choice and no cost to the carrier.
- **Bags in the choice.** A traveller does not compare the bag fees of
  the brands.
- **A sale by teletype.** A booking that a distribution system sends to
  a carrier in a teletype message has no brand on the carrier's record.
  An NDC order has it, and so has a booking on the carrier's own node.
- **ATPCO's records.** The brands are not filed in ATPCO's record
  layouts, which were not read.

## Groups

A group is 10 or more passengers who travel together and pay 1 price
for each seat. A group asks for space months before the flight. The
carrier holds seats with no names, and the group names its passengers
later and gives some seats back. `internal/groups` holds the requests
and the answer. jetway carries the group record, its names and the seats
that come back. Its `docs/protocols.md` describes that under "Groups".

### What the public pages say

- Travelport's help says "Ten or more passengers traveling together
  constitutes a group". Delta's and JetBlue's group pages have the same
  10.
- JetBlue's page says "All customer names are due 30 days prior to
  departure". Frontier's page has 21 days.
- Delta's page says that until the last day to reduce, "100% of the
  seats may be cancelled without a cancellation fee". After that day a
  group pays a fee for each seat under a share of its contract.
- Frontier's page says "Groups that reduce to fewer than 10 passengers
  must cancel", and that each passenger of a group pays the same fare.
- A thesis of 1991 at the Massachusetts Institute of Technology gives
  "a model for determining the minimum per passenger fare an airline
  should charge an ad hoc group request", from the passengers that the
  group displaces (Svrcek, dspace.mit.edu/handle/1721.1/68097). A page
  of altexsoft.com says that a group desk accepts, rejects or makes a
  counter-offer.
- A patent application gives the share of a group that flies as its
  materialization rate, with 50 % and 90 % as examples
  (patents.google.com/patent/US20140136247A1).

### Who asks

A carrier has 1 request for each 40 flights of its day whose main cabin
can hold a group, and 1 more with the probability of the flights that
are left over. A group asks for 10 to 40 seats, and for a quarter of
the main cabin at the most. It offers from 0.85 to 1.35 of the market's
lowest regular fare for each seat. It will pay up to a quarter more
than its offer, and each group has its own limit. Each of these numbers
is the world's own.

A group asks on the day before its flight. The request stands for a
booking that was made 70 to 299 days before, which no day of the world
reaches. The fill of the next day holds the group's seats from before
its first traveller.

### The answer

The seat that holds pricing is asked each request as a decision:
`accept`, `counter` or `refuse`. The desk works out what the seats earn
without the group.

1. The desk expects 0.8 of the seats to fly. That share is the world's
   own.
2. The flight had some seats of its main cabin empty at departure on
   the last day that was sold. The expected seats over those are the
   passengers that the group displaces.
3. The displaced passengers would pay the flight's mean fare. That sum,
   divided by the seats that are expected to fly, is the least that the
   group must pay for each seat. It is rounded up to a dollar.

A flight with 150 seats that held 140 bookings at a mean fare of $200
has 10 seats empty. A group of 20 is expected to fly 16, and displaces
6 passengers. It must pay 6 times $200 over 16 seats, which is $75 a
seat.

The default accepts a quote that is the least or more. It makes a
counter-offer when the least is no more than a quarter over the quote.
If not, it refuses. A counter-offer asks the least, or the quote and a
tenth of it when that is more. The group takes a counter-offer that is
within its limit, and goes when it is not. The quarter and the tenth
are the world's own.

### The seats that come back

- A group gives its names 30 days before departure, as JetBlue's page
  has it. Until then it gives seats back at no cost, as Delta's page
  has it. A group gives back up to 0.3 of its seats before that day.
- After that day it gives back up to 0.1 of its seats, 1 to 14 days
  before departure, and pays the fare for each. Delta's fee for a seat
  under a share of the contract is not built in that form.
- A group that would have fewer than 10 passengers left gives each
  seat back when its names are due, as Frontier's page has it.

The shares and the days are the world's own. A seat that comes back is
on sale again from the day that it comes back. The scorecard has the
seats that came back late on a flight that then left with seats empty
as `too_late`: the fewer of the seats that came back late and the seats
that were empty.

A group's record has the passengers who fly, each by name, at the fare
that was agreed. The name list has each surname of the group as 1 item
with the group's identification and its name. The group's bookings are
not in the flight's record of demand, so the forecast is of the
travellers who book alone.

### What the groups do to a day

A test sells and flies 1 day of 4 carriers of the compiled world 2 times
from the same seed: Alaska, Aegean, British Airways and Jetstar, with
1,532 flights. The day is 25 December 2026. Each carrier has the default
ladder of brands both times. The first time no group asks. The second
time 37 groups ask, and each has its default answer. The test is
`TestWhatTheGroupsDoToADayOnAWorld`.

| Measure | No groups | Groups |
| --- | --- | --- |
| Seats booked in the booking windows | 262,555 | 263,130 |
| Passengers on board | 242,475 | 242,567 |
| Revenue | $88.62 million | $88.84 million |
| Profit of the day | $24.09 million | $24.32 million |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The day also had the fuel of a world of seed 0, as
[the day of the brands](#what-the-brands-do-to-a-day) had. It was not
flown again, so each profit of this section is of the dearer fuel.

| Groups | Number |
| --- | --- |
| Asked | 37 |
| Accepted at the quote | 28 |
| Given a counter-offer | 8, of which 5 did not take it |
| Refused | 1 |
| Held seats | 31 groups, 694 seats |
| Seats given back before the names were due | 123 |
| Seats given back after | 35 |
| Seats that came back too late to sell | 16 |
| Passengers booked at departure | 536 |
| What the groups paid | $129,299, which is $226.44 for each seat that was paid for |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The profit of the day is $224,993 more with the groups. The 4 carriers
do not gain alike. The revenue of British Airways is $329,179 more and
that of Aegean $82,381 more. The revenue of Alaska is $112,037 less and
that of Jetstar $77,632 less. The
desk works out what a group displaces from the last day that was sold.
On the day that is flown some of those flights sell more seats, and
the group keeps off passengers who would pay more than it does.

### What the groups leave out

- **A group over 2 flights.** A group asks for 1 flight. It has no
  connection and no return.
- **A forecast of who comes.** The carrier expects 0.8 of each group.
  It does not learn the share from its groups, and it does not overbook
  against a group's seats.
- **A deposit and a contract.** A group pays nothing before its names
  are due.
- **A brand.** A group's fare has no brand. Its passengers pay for
  extras as the price list has them for the class.
- **The front cabins.** A group sits in the main cabin.
- **A trial.** A trial of the revenue management desk sells to the
  travellers who book alone, and holds no group.
- **A restart.** A world that starts again asks the open requests
  again, and a seat's answers before the restart are not kept.

## Loyalty

Each carrier has a frequent flyer programme. A member earns miles on a
fare, spends them on an award seat, and has a tier. The programme costs
the carrier the miles that it gives. It earns in 3 ways: it brings
members to the carrier's flights, the carrier's partners buy miles, and
an award seat is revenue when it flies. `internal/loyalty` holds the
rules. jetway reads, keeps and passes on a member's number. Its
`docs/protocols.md` describes that under "Frequent flyer numbers".

### What the public pages say

- A member's number travels in a record as the service request `FQTV`.
  `FQTR` is the request for a redemption, and a name list carries the
  number as `.R/FQTV AI 43211` (Travelport's list of codes, and a public
  reproduction of the data element directory for passenger messages).
- Delta's page gives a member 5 miles for each dollar, a Silver member
  7, Gold 8 and Platinum 9. It says "Delta Main Basic tickets do not
  earn miles."
- Delta's page for 2027 gives Silver at $5,000 a year, Gold at $10,000,
  Platinum at $15,000 and Diamond at $28,000.
- Delta's page says "Awards are subject to capacity controls", and
  gives a mile "a value of up to $50 per 5,000 miles".
- Delta's annual report for 2007 has "deferred revenue equal to $0.0083
  for each mile". Its report for 2025 says "We defer revenue for the
  miles when earned", and that an award is revenue "as the miles are
  redeemed and transportation is provided".
- Delta's report for 2025 has 12 % of its revenue miles from award
  travel. United's and American's reports have 9 %.
- Delta's page says that its upgrades clear from 120 hours before
  departure for its 2 highest tiers, from 72 hours for Gold and from 24
  hours for Silver, that the "Medallion Tier is the most important
  factor", and that its basic fare is not eligible.
- 14 CFR 250.3(b) lists "A passenger's frequent-flyer status" among the
  factors that a carrier's boarding priority rules may use.
- A magazine page of 2007 gave members with standing as 5 in 100 at
  American and 15 in 100 at United (insideflyer.com).
- Delta's report for 2025 has "total cash sales from marketing
  agreements related to our loyalty program" of $8.0 billion, beside
  $51.8 billion of passenger revenue. Of that cash, $3.4 billion was
  revenue of the year, as "loyalty program" in other revenue, "as miles
  are delivered".
- American's report for 2025 has "Cash payments from co-branded credit
  card and other partners" of $6.2 billion, beside $49.6 billion of
  passenger revenue, and $3.5 billion of "Loyalty revenue - marketing
  services". It says "We recognize the marketing component in other
  revenue in the period of the mileage credit sale", and that the part
  for transportation "is initially deferred".
- United's report for 2024 has $2.9 billion of such revenue in other
  operating revenue, beside $51.8 billion of passenger revenue. The cash
  that its bank paid was not on the pages that were read.

### Members and tiers

Of 100 travellers on leisure 25 are members of the carrier's programme,
and of 100 on business 65. Those are the shares of the traveller model,
which are estimates. A member's number is the carrier's code and 9
digits.

The world flies 1 day again, so a member has no year of flights. Each
member has a year's spend with the carrier, which the member's number
gives: $1,200 times e to the power of a standard normal draw. The tier
is from that spend, at Delta's 3 lower amounts: Silver at $5,000, Gold
at $10,000 and Platinum at $15,000. About 8 members in 100 have
standing. The median, the spread and the lack of a fourth tier are the
world's own.

### The miles

A member earns the dollars of the member's own fare, times the miles of
the tier, times the multiplier of the fare's brand. Basic has the
multiplier 0, Main 1 and Flex 1.4. A Silver member on a fare of $228
earns 228 times 7, which is 1,596 miles. Delta's page gives the rate of
a tier and the rate of a brand apart. The product of the 2 is the
world's own. The others of a member's party earn nothing.

An award seat costs 100 miles for each dollar of the market's lowest
regular fare, which is 1 cent a mile. A mile is 0.83 cents in the
carrier's accounts.

- The miles that members earn on a day are the cost line `miles
  earned`, at 0.83 cents each, for the legs that have flown. An airline
  defers that revenue until the miles are spent. The world has no
  balance for a programme from one day to the next, so the day pays.
- The miles that members spend are revenue of the legs that the awards
  fly, at 0.83 cents each. The ledger has it as `awards`.

### What the miles are worth to a member

A mile is worth 1 cent to a member who can spend it, which is the value
on Delta's page. A mile that buys no seat is worth nothing. So the miles
of a fare are worth 1 cent each, times `found`. `found` is the share of
the members' award wishes that were met in the days before, from 0 to 1.

The member has that part of the fare back. A member holds the fare less
that amount against the most that the member pays, and against the
other fares on offer.

- A member with no standing earns 5 miles for a dollar. With `found` at
  0.75 the miles are worth 3.75 % of the fare. Platinum earns 9 miles,
  and they are worth 6.75 %.
- A brand that earns no miles gives a member nothing back. So a member
  takes Main where another traveller takes Basic, when Main costs the
  member less than Basic after the miles.
- When the members found no award seat, the miles are worth nothing.

The rates and the cent are from Delta's pages. That a mile's value
falls with the award seats that the members found is the world's own.

### What the members remember

The world flies 1 day again and again. A member's answer to closed
award seats needs the days before. So each carrier has 1 number,
`found`, for what its members remember.

- A world starts with 0.75.
- After each day that is sold, the number moves 1 part in 3 of the way
  to the share of that day's award wishes that were met.
- A day on which no member wanted an award leaves the number.
- The state file keeps the number with its day. A day that is sold
  again after a restart moves nothing.

A carrier that closes its award seats has 2 parts in 3 of its members'
memory after 1 day, and 1 part in 5 after 4 days. The 0.75 and the 3
are the world's own.

### The members that a programme brings

A carrier's booking windows are sold to the carrier's own travellers,
and no rival is in the choice. So the members who fly a carrier for its
programme are more travellers. Beside each member who shops a flight, 1
more member of the same tier shops it, with a chance. The chance is 2
times the part of a fare that the miles are worth.

- With `found` at 0.75 the chance is 7.5 in 100 for a member with no
  standing, and 13.5 in 100 for Platinum.
- With `found` at 0 the programme brings nobody.
- A member whom the programme brought buys no fare of a brand that
  earns no miles.

The scorecard counts those members who booked as `members_pulled`. The
2 is the world's own.

The live demand has the carriers side by side. A member has a number
there, and each offer of the member's own carrier has what its miles
are worth as a reward. An offer of a partner has a half of it. The
booking of such a member does not carry the number. In a world with no
programme the traveller model's estimate stands, which is 15 % of the
lowest fare for each member.

### Miles sold to partners

An airline sells miles to a bank, and the customers of the bank's card
earn them. The bank pays cash. A part of the cash is revenue at once.
The other part is deferred until the miles are spent on a seat.

The world has no bank and no card. A carrier's partners pay 85 cents
for each dollar of the members' own travel, times `found`. The members'
own travel is the fare of each member's own seat, with the market's
lowest regular fare for an award seat.

- A half of the cash is revenue of the day, and the scorecard's revenue
  has it. Delta's report has 42 % and American's 57 %.
- The other half is a liability. It is not revenue and not a cost of
  the day. The world keeps no balance of it.
- `sales.loyalty` has the 3 figures as `partner_cash`,
  `partner_revenue` and `partner_deferred`.

The 85 cents are the world's own. With the default award seats the cash
is about 12 % of the revenue of a carrier's flights on the 4 carriers of
the compiled world that the measure flies. On the recorded day it is
about 15 % of the day's revenue for each of United, American, Delta and
Southwest (14.7 to 15.3 %, on 25 December 2026). Delta's report has
15.5 % of its passenger revenue, and American's has 12.5 %. The figures
of the recorded day are of the fare level before 27 December 2026, when
the base fares were about 15 % higher.

### Award seats

Of 100 members 30 want to pay for a trip with miles. That share is the
world's own, and with the members above it is about 1 traveller in 10.
A carrier opens a share of the main cabin of each flight to awards: 8
in 100 seats by default. The `awards` lever sets it, from 0 to 30. The
default and the limit are the world's own.

A member who wants an award has one when the flight has an award seat
for each passenger of the party. The seats are in the cabin's limits,
and they are not in the flight's record of demand. A member who finds
no award seat shops for a fare as any traveller does. An award is of 1
flight.

### At the airport and after a cancellation

- **The name list.** A member's record has the number on the member and
  a request `FQTV`, or `FQTR` for an award. The name list carries it,
  and the airport reads the tier from the number.
- **Upgrades.** When check-in closes, 45 minutes before departure, the
  members with standing in the main cabin are moved into the free seats
  of the cabin in front, on an aircraft with 2 cabins. The highest tier
  goes first, and then the member who checked in first. A member in a
  brand that earns no miles is not moved. Delta's windows of 120, 72 and
  24 hours are not built: each tier is moved at the 1 time. The carrier
  sells the free seats first: see [upgrades](#upgrades).
- **An oversold flight.** A member who waits for a seat with a claim to
  one is seated before a passenger who is no member, and a higher tier
  before a lower. Before, the passenger who had waited longest was
  first.
- **A cancelled flight.** The bookings are moved cabin by cabin from
  the front. In a cabin a member's booking is now before another, and a
  higher tier before a lower. Then the higher fare is first, as before.

### What the programme does to a day

A test sells 4 carriers of the compiled world 3 times from the same
seed: Alaska, Aegean, British Airways and Jetstar, with 1,532 flights.
Each carrier has the default ladder of brands and its groups each time.
The test is `TestWhatTheProgrammesDoToADayOnAWorld`, and it ran on 25
December 2026.

- The first world has no programme.
- In the second each carrier has a programme, with 8 in 100 seats open
  to awards.
- The third is the second until its first 9 days are sold. Then each
  carrier closes its award seats.

Each world sells the booking windows of 9 days that nobody flies, and
then of 9 more. Then it sells and flies 1 day. Each of those days has
the same travellers in each world, but for the members that a programme
brings.

| The day that is flown | No programme | Programmes | Award seats closed for 9 days |
| --- | --- | --- | --- |
| Seats booked in the booking windows | 263,615 | 269,797 | 262,903 |
| Passengers on board | 243,333 | 248,828 | 242,689 |
| Revenue | $90.28 million | $95.61 million | $89.98 million |
| Profit of the day | $25.68 million | $30.23 million | $24.67 million |
| Members booked |  | 57,393 | 52,603 |
| Of them, brought by the programme |  | 3,533 | 83 |
| What the members remember |  | 0.665 to 0.737 | 0.012 to 0.013 |
| Miles earned, in the accounts |  | $689,210 | $707,297 |
| Seats booked with awards |  | 19,097 | 0 |
| Award seats, in the accounts |  | $3,025,132 | $0 |
| Members who wanted an award |  | 17,535 | 16,427 |
| Of them, found no award seat |  | 5,413 | 16,427 |
| The members' own travel |  | $18.66 million | $17.46 million |
| The partners' cash |  | $10.84 million | $0.26 million |
| Of it, revenue of the day |  | $5.42 million | $0.13 million |
| Upgrades |  | 2,591 | 2,161 |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The day also had the fuel of a world of seed 0, as
[the day of the brands](#what-the-brands-do-to-a-day) had. It was not
flown again, so each profit of this section is of the dearer fuel.

With the programmes the profit of the day is $4.56 million more than
with none. Each of the 4 carriers has more. The partners' cash is 0.120
of the revenue of the flights. Of the 57,393 members, 52,807 have no
standing, 3,578 are Silver, 678 Gold and 330 Platinum.

With the award seats closed for 9 days the profit is $1.01 million less
than with no programme. The carriers still pay for the miles that the
members earn, and the members remember no award seat.

The 9 days before the day that is flown show the members' answer. The
table has each day's fares, with the revenue of the award seats and of
the partners' miles, less the miles earned in the accounts. It gives
that sum over the same day's sum in the world with no programme.

| Day after the award seats close | Programmes: members booked | Programmes: over no programme | Closed: what the members remember | Closed: members booked | Closed: brought by the programme | Closed: over no programme |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | 57,485 | $5.06 million | 0.689 | 55,262 | 3,429 | $5.55 million |
| 2 | 56,998 | $5.49 million | 0.459 | 53,798 | 2,280 | $3.56 million |
| 3 | 57,078 | $5.58 million | 0.306 | 53,532 | 1,489 | $2.24 million |
| 4 | 57,075 | $5.22 million | 0.204 | 53,170 | 1,049 | $0.96 million |
| 5 | 56,812 | $5.19 million | 0.136 | 52,639 | 643 | $0.14 million |
| 6 | 57,494 | $5.62 million | 0.091 | 52,923 | 412 | $0.10 million |
| 7 | 57,513 | $5.78 million | 0.060 | 52,656 | 293 | -$0.16 million |
| 8 | 57,677 | $5.38 million | 0.040 | 52,565 | 227 | -$0.44 million |
| 9 | 57,594 | $5.76 million | 0.027 | 52,351 | 136 | -$0.26 million |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

On the first day the closed award seats bring $0.50 million more than
the open ones. Each member who wanted an award buys a fare or does not
travel, and the members still remember the award seats. On the ninth day
they bring $6.02 million less. The members booked fall from 55,262 to
52,351.

### What the programme leaves out

- **A balance.** A member has no account. A member who wants an award
  has the miles for it, and the miles of a day are not carried to the
  next.
- **A bank and a card.** The partners' cash is 1 rule for each carrier,
  from the figures of 2 US carriers. A carrier with no such agreement,
  and the terms of an agreement, are not built.
- **The liability.** The world keeps no balance of the deferred revenue.
  A day defers more than its award seats bring back.
- **Partners.** A member earns and spends on the carrier's own flights.
  In the live demand a member counts the miles in the choice, and the
  booking has no number and earns no miles.
- **The value of an upgrade.** A member counts the miles of a fare, and
  not the chance of a seat in front.
- **An award over 2 flights, and an award in front.** An award is of 1
  flight in the main cabin.
- **The tier on the wire.** The tier is worked out from the number by
  the carrier that owns the programme. Its form in a message was not
  read.
- **A companion.** A member who is moved in front leaves the party in
  the main cabin.

## Revenue management

Each carrier's inventory nests its booking classes. An EMSR-b controller
sets the class limits from a forecast of demand by class. For a
connecting request the controller compares the fare with the bid prices
of the legs. A leg's room is the bookings its cabin may still take,
which is more than the seats left where the carrier overbooks.

Each carrier also keeps a record of each whole trip of each cabin:
over 1 leg, or over 2. In the booking window a network programme prices
each leg from those records at each of the 16 time frames, and a trip
over 2 legs is sold by what it is worth to each leg: its fare less the
other leg's price. Each cabin has its own programme, over the trips of
that cabin, because the cabins of an aircraft share no seat. [revenue-management.md](revenue-management.md) has
the method, its sources and what it earns: 0.6 % of a day's fares at
the load of an ordinary day, and 1.2 % on a busy one.

### The forecast

Each carrier learns its forecast from its own flights. A flight leaves
once in each day of the world. For each departure the carrier keeps a
record of the flight's booking window. `internal/rm` holds the records,
and jetway's `inventory.History` reads them.

In a world with a calendar a carrier keeps 2 records of a flight: one of
the busy days (Monday, Thursday, Friday and Sunday) and one of the quiet
days (Tuesday, Wednesday and Saturday). A quiet day is a day of the week
on which the count of travellers is under the mean day. A forecast reads
the record of the kind of the day that is sold, so the last departure
that a record has is the last day of that kind. Until 25 December 2026
it was the day before, whatever its travellers. The memory of a record
is in departures of its kind: 13.5 busy days are about 24 days of the
calendar.

- **Time frames.** The booking window has 16 time frames. They are the
  frames of PODS, with 2 boundaries moved so that each advance purchase
  day of the tariff begins a frame.
- **Strategies.** A strategy is the lowest class on sale. For each frame
  and each strategy, the record holds how long the strategy was in force
  and what all the classes sold in that time.
- **Unconstraining.** A closed class takes no bookings. The record
  divides the bookings by the share of the frame in which they were
  possible. This is the maximum-likelihood rate of a Poisson stream that
  was observed for part of the time.
- **Fare adjustment.** A traveller who would pay a higher fare buys the
  lower fare when it is on sale. The record gives the demand and the
  revenue of each strategy. The marginal revenue transformation of Fiig,
  Isler, Hopperstad and Belobaba (2010) turns these into independent
  demands at adjusted fares, which EMSR-b can take. A class that takes
  more revenue from the classes above it than it adds has an adjusted
  fare below zero. That class stays closed.
- **Limits.** At the start of each frame, EMSR-b holds back seats from
  each class for the demand still to come that is worth more.
- **Memory.** A new departure has the weight of 1 departure in 13.5. The
  carrier forgets a strategy that it has not used for about 3 weeks, and
  then tries the class again at its fare.

The carrier sees its own bookings and its own limits. It does not see
the travellers who looked and did not buy. The booking window has no
clock finer than a day. The share of a frame is therefore counted in
travellers who looked, and only the share is kept.

jetway's tests hold the transformation and EMSR-b against tables 1 and 2
of the paper by Fiig and others.

### Three ways to read a record

A test sells the 942 flights of 1 network carrier for 38 days at a
peak, so that the cabins fill. At the peak 175 travellers consider a
flight for each 100 seats that it is meant to fill. On an ordinary day
151 do. No cabin is sold past its seats in this test, so that the 3
readings differ in the forecast alone. For the first 7 days the carrier
uses the tariff's fixed limits and earns $35.4 million a day. The
carrier then reads its record in 1 of 3 ways.

| Reading | Days 9 to 13 | Last 5 days | Change |
| --- | --- | --- | --- |
| Sales read as demand | $37.6 million | $36.3 million | −3.3 % |
| Unconstrained, class by class | $40.0 million | $40.5 million | +1.3 % |
| Fare adjusted | $39.7 million | $40.9 million | +3.0 % |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

- **Sales read as demand.** The forecast for the dear classes falls,
  the carrier holds fewer seats for them, and the cheap classes take the
  seats. Full fare goes from 2.1 % of the seats sold to 1.5 %. Revenue
  is still falling on the last day. This is the spiral-down effect that
  Cooper, Homem-de-Mello and Kleywegt described in 2006.
- **Unconstrained.** The fall stops. Buy-down continues. Classes K and L
  have the same rules, and K costs more. K goes from 16.8 % of the seats
  sold to 1.9 %, because K sells only while L is closed.
- **Fare adjusted.** Revenue holds and is 17 % above the fixed limits.

**With a cabin in front.** Since 26 December 2026 a traveller chooses a
cabin, and the same test measures the main cabin and the cabins in front
apart. The carrier's aircraft have fewer seats than they had, so the
amounts are lower than in the table above. The figures are of 26 December
2026, from the seed of the test.

| Reading | Main cabin, days 9 to 13 | Main cabin, last 5 days | Change | Cabins in front, days 9 to 13 | Cabins in front, last 5 days |
| --- | --- | --- | --- | --- | --- |
| Sales read as demand | $27.2 million | $25.8 million | −5.1 % | $4.15 million | $5.73 million |
| Unconstrained, class by class | $29.5 million | $29.9 million | +1.4 % | $2.16 million | $2.59 million |
| Fare adjusted | $29.0 million | $29.7 million | +2.4 % | $2.15 million | $2.39 million |

On the fixed limits the main cabin earns $25.7 million a day and the
cabins in front $1.73 million.

- **The main cabin still spirals down.** Read as demand, its fares fall
  5.1 % and end 0.7 % over the fixed limits. Full fare goes from 22 to
  15 in 1,000 seats sold.
- **The cabin in front takes the travellers.** The main cabin fills with
  its cheapest class, and a traveller whom it turns away buys class D
  of the front cabin, which is 2.6 times the lowest regular fare. The
  fares of the cabins in front rise 38 %, and the carrier's fares in all
  go from $31.4 million to $31.6 million. A carrier that looks at its
  total does not see the spiral.
- **Fare adjustment does not end over the unconstrained reading.** It
  ends 0.6 % under it in the main cabin, and 1.2 % under it in all. On
  the tree of 24 December it ended 0.9 % over it, from the same seed.
  Fare adjustment closes a class to move its travellers up the ladder.
  A part of them now buys class D in front, which is filed under class
  B and under full fare. Class Y is 35 in 1,000 seats sold where it was
  41, and class B is 2 where it was 8. The record of the main cabin has
  those travellers as looks with no sale: no forecast knows that a
  traveller who left 1 cabin bought in another. Fare adjustment is still
  rising when the test ends: 0.6 % in its last 15 days, where the
  unconstrained reading gains 0.05 %.
- **With 1 cabin on each aircraft** the same travellers give the result
  of the papers: sales read as demand lose 3.2 %, the unconstrained
  reading gains 1.4 %, and fare adjustment gains 3.2 % and ends 0.25 %
  over the unconstrained reading.

**After the calibration with the cabins.** On 27 December 2026 the
world was calibrated with the cabins ([calibration](#calibration)): the
mean worth of an hour of room went from $35 to $180, and the front
cabin is 2 times as full from the first day. The 3 readings were
measured again on 3 seeds. The figures are millions a day in the last 5
days of the 38, and the change from the days 9 to 13.

| Seed | Main cabin, fixed limits | Main cabin, sales read as demand | Main cabin, unconstrained | Main cabin, fare adjusted | Cabins in front: sales, unconstrained, fare adjusted | All cabins: sales, unconstrained, fare adjusted |
| --- | --- | --- | --- | --- | --- | --- |
| 3 | 20.89 | 22.80 (−2.7 %) | 25.71 (+1.5 %) | 25.49 (+2.8 %) | 7.16, 6.74, 6.69 | 29.96, 32.45, 32.18 |
| 11 | 20.88 | 22.79 (−2.8 %) | 25.75 (+1.6 %) | 25.55 (+3.2 %) | 7.18, 6.77, 6.71 | 29.97, 32.51, 32.26 |
| 29 | 20.90 | 22.83 (−2.8 %) | 25.78 (+1.4 %) | 25.53 (+2.7 %) | 7.20, 6.79, 6.75 | 30.03, 32.57, 32.29 |

- **The main cabin spirals down more slowly.** Read as demand, its fares
  fall 2.7 to 2.8 % in 30 days, and full fare goes from 14 to 11 in
  1,000 seats sold. They end 11 % under the unconstrained reading. They
  end 9 % over the fixed limits, which earn the least of the 4 in this
  world.
- **The cabins in front do not gain a quarter now.** They are near their
  seats from the first day. Under sales read as demand they earn 4 to 7
  % more than under the 2 other readings on each day, because the main
  cabin turns more travellers away. In all cabins the carrier earns 7 to
  8 % less than under each of the 2 other readings.
- **Fare adjustment earns less than the unconstrained reading.** On each
  of the 3 seeds it ends 0.8 to 0.9 % under it, in the main cabin and in
  all cabins. It is still rising faster: 2.7 to 3.2 % against 1.4 to 1.6
  %. Fare adjustment is the default forecaster. The cause is not found
  ([known defects](known-defects.md)). 1 cause was tried and is not it.
  A traveller who looks at the main cabin and buys in front on the same
  flight is a look with no sale in the main cabin's record. With that
  look taken out of the record, fare adjustment ended 1.23 % under the
  unconstrained reading in all cabins where it ended 1.28 % under it
  (seed 3, the constants of 26 December): such travellers are 1 to 3 in
  100.
- The test holds these statements now. It held others until the
  calibration: a fall of 3 % or more, an end within 4 % of the fixed
  limits, a loss of a quarter of full fare, and a gain of a quarter in
  the cabins in front.

The test first failed for another cause. For 1 day of the build the
fares of the front cabin with a refund were under full fare in the main
cabin: see [fares by cabin](#fares-by-cabin). The travellers of full
fare then bought in front, the classes that spiral held half of their
passengers, and sales read as demand lost 1.5 %.

jetway has the same comparison on example 5 of the spiral-down paper.
The manager's model protects 70 seats of 100, and the best level is 95,
as in the paper. From 70, sales read as demand end at 7 seats protected.
Fare adjustment ends at 94.

At the demand of an ordinary day the fall is slower. Sales read as
demand lose 1.9 % in the same 30 days. Fare adjustment then earns 10 %
more than sales read as demand.

### Overbooking

About 1 booking in 10 does not come for the flight. A carrier that sells
each cabin to its seat count flies those seats empty on its full
flights. Most carriers therefore let the main cabin hold more bookings
than seats.

An empty seat at departure is 1 of 3 things, and the carrier's records
keep them apart.

- **Unsold.** Nobody booked the seat. The booking record has it as time
  on sale with no sale.
- **No-show.** A passenger booked the seat and did not come. Departure
  control has the name on its list and never accepted the passenger.
- **Spoiled.** A no-show's seat in a cabin that had reached its limit.
  The limit turned a booking away, so the seat cost the carrier a fare.

A passenger who came and found no seat is none of the 3. That passenger
is a denied boarding.

- **Who stays away.** A traveller on a fare that can be refunded stays
  away from 17 % of bookings. A traveller on a fare that cannot be
  refunded stays away from 8.5 %. The split is an estimate. The average
  is 9.5 % of bookings. The Government Accountability Office gives about
  10 % for US airlines, down from 12 % to 15 % (GAO-20-191).
- **Who cancels.** A booking in the window is cancelled before the day
  with a probability for each day that it is held: 1.7 % for a fare
  that can be refunded, 0.075 % for a fare with a change fee and
  0.0375 % for a fare that cannot be changed. The probability is twice that on
  the day of the booking and the day after, and twice that from 7 days
  before departure. The numbers are estimates.
  [revenue-management.md](revenue-management.md) has what was read. The
  seat is on sale again on the day of the cancellation. The carrier
  gives back a fare that can be refunded and keeps one that cannot.
- **The record.** When a flight's door closes, departure control counts
  each cabin: the bookings, the no-shows, the passengers who flew and
  the passengers who were denied boarding. The carrier keeps the count
  for each flight, with the same memory as the booking record. The
  record takes a count only when the airport had the whole name list
  and its counter opened. A world that starts in the middle of a day
  closes some flights without either.
- **The limit.** The carrier sets the limit of each main cabin from the
  flight's own show-up rate and from how much that rate varies. The
  limit is the one with the least expected cost of denied boardings and
  spoiled seats together. This is the cost-based model of Peter
  Belobaba's lecture on overbooking (MIT OpenCourseWare 16.75J, lecture
  19). A spoiled seat costs the cabin's average fare. A denied boarding
  costs twice that, which is the carrier's offer to a volunteer. No
  limit is more than 20 % over the seats.
- **The limit before the day.** Each main cabin keeps a record of
  cancellations by time frame. In a time frame the cabin may hold its
  limit at departure over the share of its bookings that stays. A cabin
  that may hold 107 bookings at departure, and that keeps 0.9 of the
  bookings it holds 3 weeks out, may hold 118 then.
- **Who overbooks.** JetBlue and Southwest say that they do not
  overbook, and their cabins sell to the seat count. A carrier overbooks
  its main cabin, and a cabin in front only when its strategy for that
  cabin says so: see [an oversold cabin](#an-oversold-cabin). A flight
  overbooks only after 7 departures are on its record.
- **At the airport.** jetway's departure control resolves an oversold
  cabin in 4 steps. A booked passenger who comes to a full cabin waits
  for a seat. When check-in closes, the passengers who wait take the
  seats of the no-shows, in the nearest cabin in front when their own
  is full.
  The agent then asks for volunteers, and 1 seated passenger in 25
  agrees, which is an estimate. That gives about 11 volunteers for each
  passenger turned away. US airlines reported 9 to 1 in 2012 and 33 to 1
  in 2018. At the door, a passenger who still has no seat is denied
  boarding. The final sales message reports that passenger as denied
  boarding and not as a no-show.
- **An infant on a lap** holds no seat. It is not asked to give one up,
  it is not a denied boarding, and it is in none of the counts of the
  cabin. It comes off with its adult.
- **The cost.** A volunteer gets twice the fare, to a limit of $1,075.
  That offer is an estimate. The fare is that of 1 direction. For a
  class that is sold only as a round trip, it is the half that was being
  flown. A passenger turned away at a US airport
  gets what 14 CFR 250.5 gives. On a domestic flight that is nothing
  when the next flight arrives within 1 hour of the plan. It is twice
  the fare within 2 hours, to a limit of $1,075, and 4 times the fare
  after that, to a limit of $2,150. Under Regulation 261 the passenger
  gets the compensation of Article 7. US law owes nothing when a smaller
  aircraft took the flight. The scorecard has the total as the cost
  "denied boarding".

A test sells the 942 flights of 1 network carrier for 38 busy days, in 3
ways. A busy day has a quarter more travellers than an ordinary day.

| Carrier | Limits over seats | Seats flown full | Seats spoiled | Denied in 10,000 | Fares a day |
| --- | --- | --- | --- | --- | --- |
| No overbooking | 0 | 0.788 | 1.42 % | 0 | $42.6 million |
| A denied boarding counted at 2 fares | 7.1 % | 0.849 | 0.45 % | 3.9 | $44.0 million |
| A denied boarding counted at 20 fares | 3.4 % | 0.824 | 1.22 % | 0.12 | $43.4 million |

The dollar figures of this table are of the fare level before 27
December 2026, when the base fares were about 15 % higher.

The carrier that overbooks carries 7.7 % more passengers in the same
seats and earns 3.2 % more. Its compensation is under 0.1 % of its
fares. A network carrier denies fewer boardings than the industry does,
because the airport seats an oversold main cabin in the empty seats in
front. These figures are of the world before the cabins. On the world
that is calibrated with the cabins, a trial of 2 days of 1 carrier with
no overbooking boards fewer passengers and moves the fares by under
1 %: [known-defects.md](known-defects.md#open-selling) has it as open.

jetway's tests hold the 3 overbooking models against the worked figures
of the lecture.

### An oversold cabin

Each cabin has its own record of bookings, its own forecast, its own
limits and its own price of the next seat. Each cabin also has its own
record of who came, and its own limit over its seats.

- **Which cabin is overbooked.** A carrier that overbooks does so in the
  main cabin. A page of viewfromthewing.com of 24 September 2024 says:
  "Airlines overbook coach, but rarely overbook business and first
  class." A cabin in front is overbooked when the carrier's strategy for
  that cabin says so: `strategy` with `overbook` and `class` C, W or F.
  The limit is then from that cabin's own record of who came.
- **Main cabin seats sold on the empty seats in front.** An airline
  accepts "additional bookings in economy fare classes when some premium
  cabin seats are expected to remain empty", and the paper that says so
  finds gains of up to 1.1 % of revenue and says that this "should only
  be implemented in the final stages of the booking process"
  (Escovar-Alvarez and Belobaba, Journal of Revenue and Pricing
  Management 21, 2022, read in its abstract). It is a choice of the
  carrier here: `strategy` with `overflow`, from 0 to 1. The main cabin
  may then hold that share of the seats that the records expect empty in
  the cabins in front, over its own limit, in the last 7 days before
  departure. The 7 days are the world's own. No carrier does it by
  default.
- **At the airport.** A passenger with a booking whose cabin has no seat
  waits for one. When check-in closes, the passenger sits in the nearest
  cabin in front that has a free seat. A passenger sits in a cabin
  behind only when no cabin in front has a seat. A passenger with no
  seat in any cabin is asked to volunteer or is denied boarding, as
  before. A carrier can change this with the `oversold` lever: `up`
  moves no passenger down, and `stay` moves no passenger.
- **Who is first.** The passengers who wait are served in the order that
  the airport had: a member of the carrier's programme before another
  passenger, a higher tier before a lower, and then the passenger who
  has waited longest. 14 CFR 250.3(b) lists the factors that a carrier
  may use: the time of check-in, a seat assignment, the fare paid, the
  frequent flyer status, and a disability or an unaccompanied minor.
  Delta's contract of carriage, Rule 20(C), accommodates the passengers
  of first and business, its members with standing and its corporate
  travellers before the others. A page of onemileatatime.com of 29
  November 2025 says that "operational upgrades are prioritized by elite
  status and/or the fare type booked". The fare paid is not in the order
  here.
- **A passenger who is moved up** pays nothing more. Article 10(1) of
  Regulation 261 says that the carrier "may not request any
  supplementary payment".
- **A passenger who is moved down** is owed a part of the fare, and the
  scorecard has it as the cost "downgrades". Under Article 10(2) of
  Regulation 261 the carrier gives back 30 % of the price of the ticket
  for a flight of 1,500 kilometres or less, 50 % for a flight inside the
  Community of more than 1,500 kilometres and for each other flight from
  1,500 to 3,500 kilometres, and 75 % for each other flight. The price
  is that of the flight on which the passenger was moved (Court of
  Justice, case C-255/15). Under 14 CFR 250.6(c) a passenger who is
  seated in another section of the aircraft is owed no denied boarding
  compensation, "except that a passenger seated in a section for which a
  lower fare is charged shall be entitled to an appropriate refund".
  Delta's Rule 20 gives "a refund of the difference in fare", and the
  refund here is the fare paid less the lowest fare of the cabin that
  seated the passenger. The same holds where neither rule does, which is
  the world's own rule.

The Regulation was read on legislation.gov.uk, which has the text that
the Union adopted. The rule of the United States was read on
law.cornell.edu.

### Upgrades

A carrier sells a passenger a seat in the next cabin in front, and gives
the seats that are left to its members with standing.

- **The offer before the day.** On a day that the carrier chooses, 2
  days before departure by default, each cabin offers the seats that it
  has over its bookings, the bookings that its own record still expects,
  and the seats that the carrier keeps. A cabin with fewer than 7
  departures on record offers none. The cabins are served from the
  front, and the passengers in the order of their bookings. Lufthansa
  answers a bid "about 48 hours before departure", and Qantas invites
  its passengers 7 days before departure. Both were read in search
  results.
- **The price** is a share of the difference between the lowest fares of
  the 2 cabins on the flight: 0.5 by default, before the day and at
  check-in. The share is the world's own. No page with the price of an
  upgrade as a share of the fares, or with the share of passengers who
  take an offer, was found. 2 pages report single prices: American
  sells an upgrade "for as little as $40" (viewfromthewing.com, 22
  November 2024), and a reader of that site saw offers for 1 flight
  fall from $1,420 to $40 before boarding.
- **Who takes it.** A passenger takes the seat when the room that it
  adds is worth its price, and the fare and the price together are no
  more than the passenger will pay. A passenger in a brand that earns no
  miles has no offer. Delta's agency page says of its basic fares: "No
  complimentary or paid upgrades."
- **What it does.** The passenger's booking moves to the cabin in front,
  in that cabin's lowest class, and the seat in the cabin behind is on
  sale again. The fare of the booking is the fare that was bought.
- **At check-in.** When check-in closes, and after the passengers who
  wait for a seat are seated, each cabin sells seats to the accepted
  passengers of the cabin behind for the price at check-in. It sells
  the seats that it has free, less the bookings that its own forecast
  still expects in the time that is left and the seats that the carrier
  keeps. The forecast expects the share of the day's bookings that is
  still to come at the clock's time, so at the close of check-in it
  expects few: 45 bookings on 60 flights of a test world, where it
  expected 306 at 05:00. TAP's
  page sells a fixed-price upgrade "from the opening of Check-in until
  two hours before the flight's departure".
- **How many seats are sold at check-in.** A passenger who had the offer
  before the day did not take it at its price. At 1 price that passenger
  does not take it at check-in. The seats sold at check-in are then
  those of the passengers who booked after the day of the offer, which
  is few seats. On a day of 4 carriers and 1,532 flights the carriers
  sold 347 seats at check-in and gave 1,219 to members; on a world of 1
  carrier and 60 flights they sold 13 and gave 52. That is 1 seat sold
  for 3.5 given on the first world and for 4 on the second, where the
  pages of American have 1 for 13. The offer does not have 2 things
  that a carrier's offer has. A passenger sees the offer 1
  time before the day, at 1 price: no carrier here lowers its price as
  the day comes near. A passenger with no e-mail address and no mobile
  number in the record has the offer before the day all the same: such
  a passenger of a real carrier sees it first at check-in. That is the
  size that the pages give. Of American's
  upgrades in 2019, 75 in 100 were complimentary or with its 500-mile
  certificates, 13 were with miles, 6.1 with systemwide certificates,
  and 5.6 were paid for on the day of departure (onemileatatime.com, 15
  November 2019, from a post of a named observer and not from the
  carrier). Delta's president said in November 2024 that its domestic
  first class flies 92 % full, with "right around 75" paid and "12
  points going to upgrades" (viewfromthewing.com, 22 November 2024).
  With a lower price at check-in the seats in front fill with
  passengers who pay, before a member has one: at 0.3 a test world sold
  148 seats at check-in on a day on which 4 members were moved.
- **Members with standing** are moved from the main cabin into the next
  cabin in front on an aircraft with 2 cabins. A wide-body gives no seat
  for standing. Delta's page says: "Complimentary Upgrades are not
  permitted to Delta Premium Select or Delta One" for flights outside
  the 50 states. Until 26 December 2026 the members moved into business
  and first on each aircraft.
- **Who is first.** The passenger who pays is before the member, by
  default. Delta's page puts "Cabin Purchased (Original and Paid
  Upgrades)" second in its order, over each other way to break a tie,
  and says that upgrade certificates "have a higher priority than
  Medallion Complimentary Upgrades". A page of onemileatatime.com says
  of American that "confirmed upgrades with cash or miles would also
  clear first". The `upgrades` lever puts the member first with `first`
  `standing`.
- **Where the money is.** The price of an upgrade is revenue of the
  extras, under the code `UPG`, and is not in the fares. The fares are
  held against the Consumer Airfare Report, whose fare is the value of
  the ticket when it was bought. IdeaWorksCompany defines ancillary
  revenue as "revenue beyond the sale of tickets that is generated by
  direct sales to passengers". United's annual report for 2024 records
  "bag fees and seat upgrades" to passenger revenue at the time of the
  travel, beside its fares.

### What the cabins carry

The world was calibrated with the cabins on 27 December 2026
([calibration](#calibration)). The US world of 12 carriers flies 0.837
full at 0.995 of the report's line. Its front cabin is 0.671 full of
passengers who bought its fares, and they pay 3.0 times what a passenger
of the main cabin pays for the same leg. That cabin has 4.3 % of the
seats and 8.9 % of the fares. Of the travellers, 2.5 % bought class D,
0.6 % class C and under 0.1 % class J. That world has few wide-bodies:
premium economy has 2,520 seats and is 0.488 full.

A day of 4 carriers of the compiled sky (Alaska, Aegean, British Airways
and Jetstar; 1,532 flights; 27 December 2026) was sold and flown 2 times
from 1 seed: with no offer of a seat in front, and with the default
offer. Each carrier has its programme.

| Cabin | Seats | Booked, no offer | Booked, default offer | Of the passengers | Of the fares | Fare for a passenger, no offer |
| --- | --- | --- | --- | --- | --- | --- |
| First | 400 | 0.177 | 0.282 | under 0.1 % | 0.5 % | $3,716 |
| Business | 20,232 | 0.581 | 0.704 | 4.9 % | 16.8 % | $686 |
| Premium economy | 4,067 | 0.669 | 0.960 | 1.1 % | 4.9 % | $872 |
| Main cabin | 249,016 | 0.902 | 0.890 | 93.9 % | 77.7 % | $167 |

| Measure | No offer | Default offer |
| --- | --- | --- |
| Revenue of the day | $74.75 million | $75.57 million |
| Profit of the day | $12.74 million | $13.57 million |
| Seats in front sold before the day | 0 | 3,817 |
| Seats in front sold at check-in | 0 | 347 |
| Money of the upgrades | $0 | $715,518 |
| Seats given to members with standing | 1,436 | 1,219 |
| Passengers moved up for want of a seat | 90 | 22 |
| Passengers denied boarding | 81 | 57 |

The day of this table had the fuel of a world of seed 0, as
[the day of the brands](#what-the-brands-do-to-a-day) had. It was not
flown again, so the profit of the day is of the dearer fuel.

- **First and business have 4.9 % of the passengers** with no offer and
  5.9 % with it. IATA has 5.5 % for first and business on international
  routes in 2025. 3 of the 4 carriers fly short routes.
- **The offer.** The price share of the offer stays at 0.5 of the fare
  difference. With it, 72 in 100 seats of business hold a passenger who
  paid for the seat, as a fare or as an upgrade, 6 hold a member with
  standing and 22 are empty. Delta's president gave 75, 12 and 8 for its
  domestic first class. Of 5,383 upgrades, 71 % were bought before the
  day, 6 % at check-in and 23 % given. Premium economy fills: 1,275 of
  its 4,067 seats are bought as upgrades before the day. No page with
  that share was found.
- **Seats sold at check-in: 347 on 1,532 flights**, where 1,219 seats
  were given. A world of 1 carrier and 60 flights sold 13 and gave 52.
  Before the calibration, with the worth of room at a fifth, that world
  sold none and gave 78.

The figures to hold the cabins against, each from a page that was read:

| Measure | Published | Page |
| --- | --- | --- |
| First class seats sold for money, US domestic | 88 % in 2024, 74 % a year before, 14 % in 2011 | onemileatatime.com/delta-upgrade-statistics, from Delta's investor day |
| The same, as Delta's president gave it | 75 points paid and 12 points of upgrades in a load of 92 | viewfromthewing.com, 22 November 2024 |
| Upgrades paid for on the day of departure, of all upgrades | 5.6 in 100 at American in 2019 | onemileatatime.com, 15 November 2019 |
| First class fare over the main cabin fare, same flight | 2.1, and 2.0 to 3.0 by distance | withautopilot.com, a sample of November 2026 |
| First and business, of international passengers | 5.5 % in 2025, 6 % in 2024 | IATA's press releases of 16 July 2026 and 4 August 2025 |
| First and business, of international revenue | about 30 % before 2020, 27.2 % in the first quarter of 2017 | centreforaviation.com citing IATA, and travelweek.ca |
| Premium seats, of the seats flown | 12 % at United in 2025 | United's release of 20 January 2026 |

Delta's "premium products" were 42.7 % of its passenger revenue in 2025
(its annual report). They have its seats with more room for the legs,
which are seats of the main cabin here, so the figure is not held.

### The start

A flight has no record at first. It sells its first 7 departures under
the tariff's fixed class limits, and those departures begin the record.
A new service therefore fills slowly in its first week.

A world with no records sells 21 days of booking windows before its
first day and writes no booking. The `-rm-burn-in` flag sets the number
of days. The records are in a file beside the state file, so a world
that starts again keeps what its flights have taught it.

### The day the world flies

Demand on the day is a small share of real demand, so a flight's record
has no day of its own to learn from. The day's controller reads the
booking curve on the world's clock, as if the flight's booking window
were sold again during the day. Its baseline is the flight's own record:
the demand of each class over the booking window, at the adjusted fares.
A flight with no record uses a fixed mix that every flight shares. The
day's selling holds each main cabin to the limit that the carrier set
when the day was filled.

On the calibration day of 24 December 2026, 1 traveller in 16 paid full
fare. More than half flew in the 4 cheapest classes. About 1 in 45 flew
in the front cabin. [Cabins](#cabins) has the layouts,
[fares by cabin](#fares-by-cabin) the fares of each cabin, and
[who chooses which cabin](#who-chooses-which-cabin) the travellers'
choice, as they are since 26 December 2026.

jetway's `inventory.Controller.Value` lets a carrier value a request net
of the cost of the channel that asked. A carrier that holds its last
seats for its own channels uses it. See the next section.

Travellers buy only the flights that have not left. A flight stops
selling 45 minutes before departure. The carrier's availability messages
name 4 classes of each flight every 30 seconds, and each other class of
the day's flights when its status changes.

Two faults in the seat control came out of this work. Both are fixed in
jetway. A class that had sold past a limit which the controller then
lowered was counted as having no limit, and it sold to the last seat of
the cabin (v0.1.101). A carrier's node could not sell its own flight
(v0.1.100).

## Extras

A fare buys the seat. A carrier also sells checked bags, a bag in the
cabin, a seat chosen in advance, a seat with more legroom, boarding
first, the internet, food, drinks, and a pillow and a blanket.
`internal/extras` holds each carrier's price list and the share of its
passengers who buy each item. jetway's `pkg/ancillary` reads a price
list: the rules for a service are tried in order, and the first rule
that matches the passenger decides.

### What the real carriers earn

- Airlines took about $148 billion in extras in 2024, which was 14.9 %
  of their revenue (IdeaWorksCompany and CarTrawler). That figure
  includes the miles that they sell to banks.
- US carriers took $7.3 billion in baggage fees and $1.0 billion in
  change fees in 2024, against $185.3 billion in fares (Bureau of
  Transportation Statistics).
- American, Delta, United, Frontier and Spirit took $12.4 billion in
  seat fees from 2018 to 2023. In 2023 United took $1.3 billion in seat
  fees and $1.2 billion in bag fees. At American in 2018, 45 % of
  checked bags paid a fee (Senate Permanent Subcommittee on
  Investigations, 2024).
- Spirit took $53.01 of fare and $68.57 of other revenue from each
  passenger on each flight in 2023. Frontier took 62 % of its revenue
  from extras in 2024.

### The price lists

| Carrier | First bag | Internet | On the cart | Charged for besides |
| --- | --- | --- | --- | --- |
| American, United | $50, or $45 in advance | Free to a member, $10 to others | Snack box $10, spirit $11 | Seat on a fare sold with none, legroom, priority |
| Delta, Alaska | $45 | Free to a member, $10 to others | Snack box $10, spirit $11 | The same |
| JetBlue | $39, or $49 at the airport | Free to everybody | Snack box $10, drink $10, blanket $10 | Seat on a fare sold with none, legroom |
| Southwest | $45 | Free to a member, $8 to others | Drink $7, no food | Seat on a fare sold with none, legroom |
| Frontier and other US ultra-low-cost | $64 in advance, $79 at the airport | None | Snack $9, drink $11, water $4.50 | Cabin bag $59, every seat $22, priority |
| Ultra-low-cost elsewhere | $32 in advance, $50 at the airport | None | Snack $8, drink $7, water $3.50 | Cabin bag $18, every seat $10 |

The bag prices are those in force in spring 2026, as consumer groups
listed them. The cart prices are from Delta's and JetBlue's own menus.
The ultra-low-cost bag price lies between Frontier's average of $59 and
Spirit's of $71.80 in the Senate report. The seat prices, the blanket
and the lists for carriers outside the United States are estimates. A long international flight carries the first bag in the
fare. The front cabins carry 2 bags and the drinks.

United's internet is free to a member of its loyalty scheme, which is
free to join. A passenger who is not a member pays. JetBlue asks for no
account.

### Who buys

- **Bags.** Half of a network carrier's parties check 1 or 2 bags, and 4
  in 10 of an ultra-low-cost carrier's. For 52 % of a network carrier's
  passengers the bags are free by standing or by the carrier's card.
- **Seats.** 45 % of the passengers on a fare sold with no seat pay for
  one. On a carrier that sells by brand, that fare is the brand with no
  seat, and the passengers who pay are those whose booking asked for a
  seat. 8.5 % of the main cabin pays for more legroom.
- **On board.** 8 % buy food and 10 % a drink. A quarter of the
  passengers who are charged for the internet buy it.
- **Ultra-low-cost.** Half pay for a bag in the cabin and 55 % for a
  seat.

Each share is an estimate. A test holds the result against the reports.

| Measure | Report | Simulator |
| --- | --- | --- |
| Network carriers, bag fees as a share of fares | 3.9 % (BTS, all US carriers) | 4.3 % |
| Network carriers, checked bags that pay | 45 % (American, 2018) | 46 % |
| Network carriers, seat fees over bag fees | 0.65 to 1.1 | 0.79 |
| Network carriers, extras as a share of fares | no report | 8.7 % |
| US ultra-low-cost, extras for each passenger | $68.57 (Spirit), about $70 (Frontier) | $66.92 |
| JetBlue, internet revenue | none | none |

The results are of 27 December 2026, with the brands and with the base
fares less the taxes. The prices of the extras did not move, so they
are a larger share of the lower fares: on 24 December 2026 the bag fees
were 3.7 % of the fares and the extras 7.6 %. Without the brands the
seat fees of the network carriers were 0.93 of their bag fees. A
passenger in 1 of the 2 lowest classes paid for a seat then. With the
brands a passenger in Basic whose booking asked for a seat pays.

### When the money is counted

The airport counts the extras when a flight's door closes, for the
passengers who flew. A cancelled flight therefore sells nothing. A
passenger who did not come or who was denied boarding buys nothing,
which is what 14 CFR 260.4 requires for a service that was not provided.
A party pays for its bags once, where its journey begins. An infant on a
lap buys nothing.

The scorecard has the total as `ancillary` and the parts by service. For
most carriers the extras are revenue on top of the fares, because the
fare report leaves fees out.

An ultra-low-cost carrier is different. Its ticket price here is about
three quarters of a market's average fare, and Spirit's fare and extras
together were about that share. The ticket price therefore stands for
all that the passenger spends, and the extras are a part of it. They are
39 % of it here. Spirit and Frontier report 56 % and 62 %, because their
passengers spend less in all than the simulator's do.

## Channels and what a sale costs

`internal/distribution` holds the sellers and the cost of a sale in each
channel. A traveller books in one of 4 channels: the carrier's own site,
an online travel agency (OTA), a travel management company (TMC) or a
travel agent.

### Sellers

A world has 16 agencies: 6 OTAs, 3 TMCs and the travel agents of each
of 7 regions. The agencies are invented, and their names belong to no
company. Each agency has a number in the form of an IATA agency number
and books through one distribution system. `GET /agencies.json` shows
each agency with what it sold and what it earned.

A booking takes one of 3 paths.

- **The carrier's own site.** The booking is made on the carrier's own
  node. The seat comes from the carrier's inventory at once, and no
  message leaves the node. No distribution system is paid. jetway
  v0.1.100 added this path: before it, a carrier's node could not sell
  its own flight.
- **An agency through its distribution system.** The system sends the
  sell to the carrier. The record carries the agency's number. The
  carrier pays the booking fee, and the system passes half of the fee to
  the agency as an incentive.
- **An agency over a direct connection.** 3 of the agencies have a
  direct connection (NDC) to the carriers that offer one. Half of their
  sales on those carriers go to the carrier's own node, with the
  agency's number on the order. The share is Lufthansa Group's figure
  for the middle of 2026, used for every carrier, and is an estimate.

A carrier's own node sells the itineraries that are under its own code.
An itinerary with another carrier's flight goes through a distribution
system.

An agency earns from 3 sources: the incentive from its distribution
system, the commission or override from the carrier, and its own fee
from the traveller. The large OTAs charge the traveller nothing, a
regional OTA charges $5, and a travel agent charges $25. A TMC charges
the traveller's employer $15 for each transaction. A US commission on
travel distribution heard in 2002 that travellers paid agents' fees up
to $25. The other fees are estimates.

### Costs

| Cost | Value | Source |
| --- | --- | --- |
| Booking fee for each segment, North America, with a full-content agreement | $2.30 | The weighted average of American, Delta and United at Sabre in June 2019, from United States v. Sabre |
| The same without the agreement | $3.40 | US Airways' contract of 2011, from US Airways v. Sabre |
| Booking fee for each segment elsewhere | $4.00 at home, $6.00 abroad | Estimates from Amadeus's revenue of 5.90 euros a booking in 2023 |
| Card and payment cost | 2 % of the amount paid | IATA's figure for 2025 is 1.97 % |
| A sale on the carrier's own site | $1.50 | Estimate |
| An agency's sale over a direct connection | 15 % of the booking fee, and $2.00 to the agency | Farelogix charged about a tenth of Sabre's fee, and American paid agencies $2.00 from 2017. Both are in the record of United States v. Sabre |
| Incentive that a distribution system pays the agency | 50 % of the booking fee | Sabre's cost of revenue was $2.93 to $3.11 a booking in 2022 to 2024. Amadeus's was 51 % of its air distribution revenue in 2023 |
| Agency commission | None in North America, Europe and Oceania. 3 % elsewhere | Published range of 1 to 5 % |
| Override paid by a network carrier | 2 % to a TMC, 1 % to an OTA | Estimates |

The OTA does not keep a share of the fare in most markets. The
distribution system collects the booking fee from the carrier and passes
about half to the agency. In the test world, distribution costs a
network carrier 2.7 % of its fares and card fees cost 2.0 %. The 2.7 %
is of the fare level before 27 December 2026, when the base fares were
about 15 % higher. A booking fee is a sum for each segment, so it is a
larger share of the lower fares.

A carrier has a channel policy. The action `channel` changes it.

- **Leave a channel.** An ultra-low-cost carrier sells only on its own
  site. Of the travellers who shop elsewhere, 2 in 3 find the site and
  1 in 3 are lost. The split is an estimate.
- **Surcharge a channel.** Lufthansa added 16 euros to agency tickets in
  2015. Its direct share rose from 30 % to 45 % in 3 years.
- **Keep the lowest fares for the carrier's own channels.** American
  tried this in 2023 and reversed it in 2024.
- **Pay an override.** A carrier that pays more appears higher on the
  agent's display.
- **Offer a direct connection.** Network and low-cost carriers do by
  default.
- **Hold the last seats for the carrier's own channels.** The carrier
  values a request from a distribution system at the fare less the
  booking fee. It sells a class through a distribution system only
  while the class below it is open, and it tells the distribution
  systems that status. Its own site sells the class to the limit. A
  full-content agreement forbids this, and a carrier that turns it on
  gives the agreement up. Low-cost carriers do this by default.

In the filled US test world 53 % of tickets are direct, 23 % come from
OTAs, 16 % from TMCs and 8 % from agents. US carriers report direct
shares of 55 to 65 %.

## Alliances, codeshares and who gets what

`internal/partners` holds the 3 alliances from their member lists, and
the joint ventures from the US and European immunity decisions. Two
carriers have one of 4 ties.

| Tie | Service charge on a coupon that the partner flies | Source |
| --- | --- | --- |
| Interline only | 9 % | The default of the multilateral agreement |
| Alliance | 6 % | Inside the usual range of 5 to 7 % for a special prorate agreement |
| Codeshare | 7 % commission | Estimate |
| Joint venture | 0 % | The partners pool the revenue of the routes |

A passenger whom a carrier moves to another carrier's flight, after a
cancellation or a long delay, travels on the first carrier's ticket. The
carrier that flies bills the first carrier the passenger's share of the
fares, less the charge of the table above, and that bill is its
revenue: the scorecard has it as `carried_for_others`. The first carrier
has the same amount as the cost "seats on other carriers", and keeps the
charge. The lines are those of a coupon that 1 carrier issued and
another flew ([laws-money.md](laws-money.md)). Until 31 December 2026
the first carrier had the cost and no carrier had the revenue.

When one carrier flies a coupon on another carrier's ticket, the money
divides in 2 steps.

1. The fare engine divides each through fare between its segments by
   their miles. This is straight-rate proration. A segment with a fare
   of its own keeps that fare.
2. The carrier that flew the coupon bills the ticketing carrier for the
   coupon's share, when the ticket has the coupon as flown. The
   ticketing carrier keeps the service charge.

An example from the tests: United tickets Chicago to Athens on a through
fare of $880 and flies the first leg. Lufthansa flies the second leg.
The legs are 7,000 km and 1,800 km, and the fare divides into $700 and
$180. Lufthansa and United are in a joint venture, and Lufthansa
therefore bills the full $180. A carrier with only an interline
agreement bills $163.80 for the same coupon.

`/billing.json` shows each invoice with its tie. The scorecard shows
what a carrier kept from partners and what it paid them.

A joint venture also pools what its routes earn. The world has 7
ventures, and each has a scope. For example, United, Air Canada and the
Lufthansa group cover the flights between North America and Europe.

1. Each party puts the revenue of its own flights on those routes into
   the pool.
2. Each party takes out a share of the pool. The share is the party's
   part of the seat-kilometres that the parties flew on the routes. A
   flight that was cancelled flew no seat: its seats and its fares are
   not in the pool, and a venture of which 1 party flies has no pool
   that day.
3. A party that earned more than its share pays the difference. A party
   that earned less receives it.

A party therefore gains nothing when it takes a passenger from a
partner. This is the purpose of a pool
([Brueckner and Singer, 2019](research/alliances.md)).

The division by the seats that were flown is the model's estimate. No
free page gives the formula of a venture
([research/shared-money.md](research/shared-money.md), section 5). The
rule is 1 function with a name, the venture's agreement
(`laws.Agreement`), and `/ventures.json` shows the name for each
venture. The pool is a machine of the laws
([laws-money.md](laws-money.md)): the code asks it, and it refuses a
division with fewer than 2 parties that flew.

An example from the tests: United and Lufthansa both fly between Chicago
and Frankfurt with the same aircraft. United earns $600,000 on 3 flights
and Lufthansa earns $200,000 on 2 flights. United has 60 % of the seats
and 75 % of the revenue. Its share of the $800,000 pool is $480,000, and
it pays Lufthansa $120,000.

The scorecard shows the amount as `joint_venture`, and `/ventures.json`
shows each pool. The real formulas are not public, and the capacity
share is an estimate. The European Commission describes SkyTeam's
Atlantic venture as a share of profit. The model shares revenue in all
7 ventures.

An alliance changes 3 other things. Partners file through fares over
each other's flights. A traveller values a partner of the traveller's
own programme. A cancelled passenger moves first to the carrier's own
flights, then to a joint venture partner, then to a codeshare partner,
then to the alliance, then to any carrier.

## Fare competition

`internal/pricing` holds a pricing desk for each carrier. Fares are
filed 4 times a day. At each filing every desk sees the changes that
other carriers made since the last filing.

| Rule | Value | Source |
| --- | --- | --- |
| A carrier matches a cut by a carrier of its own kind and does not undercut | 95 % of the time | The record of United States v. Airline Tariff Publishing Co. The rate is an estimate |
| A network carrier ignores a low-cost carrier | Under 10 % of the seats | Spirit v. Northwest: one daily flight got no response for 6 months |
| A network carrier matches a low-cost carrier in full | 25 % of the seats or more | Estimate |
| A low-cost carrier moves only when a rival's fare goes under its own | | Estimate |
| A carrier follows an increase | Network 85 %, low-cost 45 %, ultra-low-cost 10 % | Estimates set to make about half of all increases hold, as FareCompare counted for 2007 to 2015 |
| An increase comes back down | When a carrier with 10 % of the seats has not followed after 8 filings | Published practice. The threshold is an estimate |
| A network carrier attacked at its hub also cuts in the attacker's hub markets | Up to 3 markets | The Justice Department's complaint describes more than 50 such exchanges |
| The answers are withdrawn | When the first cut is withdrawn | Published practice |

A carrier that a person prices by hand does not move. The desk sends its
move to the seat as a decision, with the desk's move as the default.
Each filed fare goes to every machine of the world as an event, and the
state file keeps it.

Before this work a carrier on autopilot never changed a fare, and a
competitor's cut was a number that the simulator invented.

The advance sales also respond. A carrier with fares above its rivals'
gets fewer travellers in its pool, with an elasticity of 0.8. The
studies that InterVISTAS collected for IATA in 2007 put the elasticity
of a route near 1.4 and that of a national market near 0.8. The value
used is an estimate inside that range.

A carrier's level in that count is its multiplier, and what its
[fuel part](#the-fuel-part-of-a-fare) is over or under the mean fuel
part of the market's seats, as a share of its lowest regular fare. A
rise that each carrier of a market makes moves no traveller to another
carrier. A level is a twentieth at the least.

The desks are not told how the price of fuel moved. Until 27 December
2026 a desk tried an increase of 3 % in place of 2 %, 3 times as often,
when the mean price had risen 5 % in 30 days, and the other desks
followed more. The fuel part carries the fuel now. `internal/pricing`
still takes the figure, and the world gives it none.

## Growth

`internal/growth` holds a carrier's money across days and what a new
service would do.

**The book.** When a day ends, the simulator closes each carrier's
scorecard into its book. Profit goes to cash. The book reports margin,
load factor, revenue and cost for each seat-kilometre, yield, and the
days of cash left. Opening cash is 18 % of a year's revenue at the
filed schedule. The 4 largest US carriers ended 2019 with 13 to 23 %.
`GET /carrier/XX/finance` shows the book.

**The projection.** `GET /carrier/XX/growth?from=&to=&type=&daily=`
projects a service of daily round trips on one aircraft type.

| Step | Value | Source |
| --- | --- | --- |
| Market size | Passengers a day in the Consumer Airfare Report, where the report has the airport pair | Measured |
| Market size elsewhere | Seats flown at a load factor of 0.82, with 3 in 4 local | Estimate |
| Share of the market | Flights to the power 1.2, and fare level to the power of minus 0.8 | Wei and Hansen (2005). Button and Drexler (2005) found a weaker curve |
| A low-cost entrant enlarges the market | 28 % | Beckenstein and Campbell (2017), 109 markets |
| Network carriers cut fares at entry | 21 % for a low-cost carrier, 15 % for an ultra-low-cost carrier | Goolsbee and Syverson (2008). Brueckner, Lee and Singer (2013) |
| A new route fills | From 72 % of its mature load, over 180 days | Spirit's Detroit to Philadelphia flight in 1996 |
| Aircraft needed | 10.8 block hours a day for a network carrier, 11.2 low-cost, 11.9 ultra-low-cost, 13.0 wide-body | Form 41 for 2019 |
| Costs | The scorecard's own figures for fuel, maintenance, airports, navigation, handling, crew, rent and selling | As above |
| Cash to start | 2 months of rent for each aircraft, and the price of slots at a coordinated airport | As above |

The projection returns the load factor at maturity, the break-even load
factor, the first 180 days, the days to pay back the start, and notes on
each assumption.

**The days and the night rules.** An order can name the days of the week
on which the service flies (`days`, as the digits 1 for Monday to 7 for
Sunday). No flight of a new service is planned in the hours of an
airport's night rule, or in the 60 minutes before a ban begins. The
aircraft waits for the first minute that is open. A round trip is in the
schedule only when its flight back leaves before the day ends. The
projection says how many round trips the day has room for (`fits`), and
an order for more than the rules leave room for is refused before the
cash leaves.

**The order.** The action `grow` places the order. The cash to start
leaves the book at once. The service comes due in 42 days, or in 90
days at a station that the carrier does not serve. A schedule change in
the airline industry takes 2 to 10 weeks.

**The schedule change.** A schedule changes overnight. A world on one
machine ends the day on which an order comes due, stops, and starts
again with the service in its schedule. The new world reads the state
file, which holds the calendar, the books, the fares and the policies.
The clock follows the wall clock, and the new world is at the same
minute of the day. A world on several machines does not do this. It
needs one world file for all of its machines. Write that file with
`worldc -in world.json -grow state.json -o next.json`.

**The answer to an entrant.** At the end of each day, a carrier looks
for a rival that has begun a service on a route from the carrier's hub.
The carrier answers a weak rival with flights.

| Step | Value | Source |
| --- | --- | --- |
| A weak rival | Fewer than 10 aircraft, or cash for less than 12 months of its losses | [Rule 6 of the competition note](research/competition.md) |
| Flights added | Half as many again as the carrier flies on the route | American added 35 to 80 % against Vanguard and Western Pacific in 1995 and 1996 |
| Limit | 2 round trips for each of the rival's | Qantas against Virgin Australia, 2011 to 2014 |
| Condition | The added flights earn at least their cost without the aircraft rent | The court in *United States v. AMR* found no liability inside this line |
| Time | The order comes due in 42 days | The record is 1 to 3 months |
| A rival that is not weak | No flights added. The pricing desk answers on price | American against Southwest. Goolsbee and Syverson (2008) |

A carrier answers each new service once, and an answer is not itself
answered. The order records the rival's order that it answers. A seat
that takes the `network` department decides for itself.

## What is missing

- **Sell-up that was never tried.** A carrier's record knows a strategy
  only after the carrier has used it. A carrier that never closed a
  class early does not know who would pay more. The first 7 departures
  on the fixed limits try some strategies. No carrier runs an
  experiment.
- **A network programme that knows the bookings in hand.** The
  programme prices a day's booking windows before they are sold, from
  what each leg's record expects to hold at each time frame. It does
  not read what a departure has booked. A trip has 2 legs at most, and
  a trip that few travellers take is forecast from few bookings.
- **A booking that is changed.** A booking in the window is cancelled
  or held. No traveller changes to another flight, and a traveller who
  cancels does not book again. The probability of a cancellation is the
  same for every carrier and market.
- **The 24 hours after a booking.** A US carrier must give back a fare
  that is cancelled within 24 hours of a booking made 7 days or more
  before departure. The carriers here keep a fare that cannot be
  refunded.
- **A no-show forecast by passenger.** A carrier has 1 show-up rate for
  each cabin of each flight. It does not forecast by fare, by connection
  or by passenger.
- **The passenger after a denied boarding.** The carrier pays the
  passenger. The simulator does not put the passenger on the later
  flight.
- **A carrier that sells on the empty seats in front by default.** The
  `overflow` of a strategy lets a main cabin sell on the seats that the
  records expect empty in front. No carrier has one until its seat sets
  it.
- **Seasons and days of the week on a recorded day.** A recorded day is
  1 date, and its schedule and its travellers are of that date. A
  compiled world has a calendar: see
  [the calendar](#the-calendar).
- **A season in the schedule.** A flight has its days of the week, and
  the same schedule in each month. No carrier adds flights for the
  summer.
- **A count of travellers for each country.** The factors of a day are
  from the checkpoints of the United States in 2025, for each market of
  the world. The south of the world has its summer in the same months.
- **Direct sales on several machines.** A sale on the carrier's own
  site is made on the carrier's node only when the machine that takes
  the traveller also runs the carrier. On other machines it goes through
  a distribution system, and the carrier sees it as an agency sale.
- **Agencies as players.** An agency has an account and no decisions. It
  does not set its fee, choose a distribution system or bargain with a
  carrier.
- **The cabins.** See [cabins](#cabins) for what is built. These parts
  are not built. A discount class of first: first has 1 class, with a
  refund. An offer of a seat in front with a price that falls as the
  day comes near, and an offer that a passenger with no e-mail address
  and no mobile number sees first at check-in. A forecaster that reads
  2 cabins together. A network carrier's short-haul cabin in Europe,
  with a curtain that moves. A layout for each of the 23 types that have none. An upgrade
  by a bid, with miles or with a certificate, and an upgrade of a trip
  over 2 flights. The fare paid in the order of the passengers who wait
  for a seat. The 40 % of the fare that American's contract gives back
  for a downgrade. A document for an upgrade or for a downgrade. The
  cabins' worth to a traveller in other money: the mean of $180 an hour
  is the same in each part of the world.
- **Joint ventures as one seller.** The parties of a joint venture pool
  revenue. Their pricing desks still compete with each other, and no
  venture shares profit.
- **A rolling calendar.** The world flies one date, and flies it again
  each day. At the end of a day the books are emptied and written again.
  A traveller's booking date is a property of the traveller, and a
  return flight is on a later date that the world never flies. A
  calendar that rolls needs a book for each future date, filled to its
  place on the booking curve. The next date's book must then become the
  day's book. On the recorded day, each date is 1.4 million records.
- **After a missed connection.** The scorecard counts a passenger who
  misses a connection and charges what the law gives. Nobody rebooks
  the passenger, and the seat on the next flight stays free.
- **Extras in the price a traveller compares.** A traveller chooses on
  the fare. The fees that the traveller will pay are not in the
  comparison.
- **An ultra-low-cost carrier's base fare.** The simulator has 1 price
  for an ultra-low-cost ticket, and it stands for the fare and the
  extras. The real carriers file a base fare near $50 and sell the rest
  item by item. The carrier's price level also needs a fit to its own
  reports and not to the fare report.
- **The documents.** jetway issues an electronic miscellaneous document
  for a service. The simulator counts each sale and issues no document.
- **Extras that are not counted.** Change fees, holidays, hotels, cars
  and insurance. The miles that a carrier's partners buy are counted, by
  1 rule for each carrier and with no bank and no card: see
  [miles sold to partners](#miles-sold-to-partners). Miles are the
  largest part of a US carrier's other revenue: Delta took $6.8 billion
  from its card in 2023.
- **Refunds of extras.** A bag fee is not refunded when the bag arrives
  more than 12 hours late, as 14 CFR 260.5 requires.
- **Exits.** A carrier does not drop a service, leave a market or fail.
  An incumbent therefore never takes its added flights out again, and
  fares do not return after a fight.
- **Schedule change on several machines.** Only a world on one machine
  starts again on its own when an order comes due.
