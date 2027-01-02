# Known defects

This list is from a review of the simulator's logic on 22 November 2026.
5 Claude sessions each read 1 area of the code and traced what happens
when a day does not go to plan. The review looked for places where the
world keeps, counts or charges for something that did not happen.

The first part lists what was fixed. The second part lists what is open.
An open item is marked **reported**: a reviewing session traced it in the
code, and nobody has reproduced it yet. Each fixed item was read in the
code a second time before the fix, and has a test that fails without it.
The repository's owner found the faults in 6 of the fixed items on
reading the work: 3 in the first fixes of this review, and 3 in the
overbooking and the extras.

A second pass on 18 December 2026 looked at how the world is used: its
pages, its tools for models, and a large world on one machine. The
items of that pass are at the end of the fixed list. The owner reported
4 of them: the globe with nothing moving, the carrier's board, the tool
that could not name a market, and the fill of one carrier at a time.

A third pass on 18 and 19 December 2026 was a search for lock-ups: the
ways a world that is up can stop. [lock-ups.md](lock-ups.md) says how it
was made, what it found and fixed, and what it left open. The owner asked
for it.

A fourth pass on 20 December 2026 was a day flown with a person and 2
models in seats, to make a page of screens and stories. It found 12
items. The owner asked for the page, and then for each item to be
fixed. They are at the end of the fixed list, with 5 more that the
fixes found on the way.

A fifth pass on 23 December 2026 was the day after a cancellation, and
the revenue management desk. The owner reported 5 faults: a cancelled
flight whose later legs flew, a flight that got a crew and flew with no
aircraft, standby crews that changed other crews, a sick call at midday
that changed flights already flown, and passengers who bought before
the day and were not moved. The owner also asked for tail swaps, ferry
flights, positioned crews, rerouting, a trial of an analyst's own plan,
and forecasts of whole trips. The work was done in 3 parts at one time
and then put together. All of it is at the end of the fixed list, with
the faults that the fixes found: in the plan, in the booking window, in
jetway, and in 2 tests.

A sixth pass on 23 December 2026 was the restart of a world. The owner
asked for it. Its item is the last of the fixed list, and what a restart
still does not give back is under "Open: the day and its clock".

A seventh pass on 24 December 2026 was the pages and the tools of a
model. The owner asked that both show all that the earlier passes added.
Each page was read against the routes of the world, and then used in a
browser on a world of 5 carriers. Its items are at the end of the fixed
list, with the count of a day's revenue by the flight.

An eighth pass on 25 December 2026 was the compiled schedule. The owner
asked that the compiler know the night rules of the airports, the
aircraft that an airline keeps out of its lines, and the days of the
week and the months. Its items are at the end of the fixed list, with a
fault of the compiler that the work found.

A ninth pass on 26 December 2026 was the flight that is off. A world
with the calendar was flown through a midnight, and each loop over the
schedule was read: 23 places took a flight that is off as a flight of
the day. The owner asked for each to be fixed, and for 1 way that makes
the next loop right. The parts that the first reading left out were
then read whole. The items are at the end of the fixed list, and what
is still open is under "Open: the day and its clock".

A tenth pass on 31 December 2026 was the laws of a day of flying. The
owner sent 3 lists of faults of recovery, and asked for state machines
and invariants for each class of thing. [laws.md](laws.md) has them. A
test gives a small world sequences of commands and holds each state
against the laws. The items that are fixed are at the end of the fixed
list, and what the test still finds is under "Open: cancellations and
recovery".

The counts of flights are from the 2 bundled worlds: `world.json` has
103,688 flights and `thanksgiving.json` has 22,889.

## Fixed

- **A carrier that flew a passenger whom another carrier had moved had
  no money for the seat.** After a cancellation or a long delay the
  first carrier pays the carrier that flies: the cost "seats on other
  carriers". No scorecard had that amount as revenue, so the money left
  the world. Found on 31 December 2026. The carrier that flies now has
  the bill as revenue (`carried_for_others`), from the lines of the
  machine of a coupon's money. The test: BA cancels a flight and LH
  takes 5 passengers with $750.00 of fares. BA keeps the charge of
  $67.50 and LH has $682.50. Before, the 2 carriers together had $67.50
  of the $750.00.
- **Children could count at adult fares.** The owner named it on 31
  December 2026. The advance sales counted each seat of a party at the
  adult's fare. The record of the same party was then priced with the
  children of its own draw, a child at 75 % and an infant on a lap at
  10 %. The window of the revenue desk and each trial were at adult
  fares, and the ledger and the scorecard at the record's. The kinds of
  a party are now drawn before the sale, and each count of the revenue
  asks `laws.FareOf`. The record that revenue management learns from
  keeps each seat at the fare of its class: it is the value of a seat,
  and not revenue. The fare of a
  kind is by the kind of market: inside the United States a child pays
  the adult's fare and an infant on a lap nothing
  ([business.md](business.md#the-children-and-the-infants-of-a-party)).

- **A partner of a joint venture that cancelled a flight kept its full
  part of the pool.** The pool counted the seats and the fares of each
  flight of the day on the venture's routes, also of a flight that was
  cancelled. The owner named it on 31 December 2026. The pool is now a
  machine of the laws ([laws-money.md](laws-money.md)), and a flight
  that is cancelled adds no seat and no fare. The test: United flies 2
  flights and earns $300,000, Lufthansa flies 1 and earns $120,000 and
  cancels 1 with $130,000 of fares. United flew 2 parts in 3 of the
  seats, its part of the pool of $420,000 is $280,000, and it pays
  $20,000. Before, the pool was $550,000 in 2 equal parts, and United
  paid $25,000.
- **A seat that a carrier sold under its own number on another
  carrier's flight was on no flight in the ledger.** The ledger named
  the leg by the carrier that flies and the number that was sold:
  UA8840 on Lufthansa's LH400 was "LH8840", which no flight has. The
  scorecard of Lufthansa, the load of LH400 and the pool of the venture
  did not have the fare. The owner named it on 31 December 2026. The
  ledger now asks for the flight that flies (`Ledger.Flight`) and names
  the leg by its carrier and its number. 1 line is not changed, because
  the file is another stream's: the ledger that counts the books again
  record by record (`internal/sim/sim.go`, `rebuildLedger`) does not
  have the new function yet.

- **A load was the bookings at midnight in the flag and the passengers
  who flew in a report.** `skyd -fill` said "the load factor the day's
  flights already carry at 00:00". The fill's own test holds the load of
  the passengers who come and have a seat, and each table of
  business.md held the flown load of the world against the load of a
  report. 1 booking in 12 is of a passenger who does not come. Found on
  31 December 2026. The flag, the fill, the README and business.md now
  say 1 thing: the load of a fill is the load that flies
  ([business.md](business.md#travellers)). The measure of a day of money
  says the seats booked and the seats flown apart, and the kilometres of
  the passengers who boarded.
- **A flight between 2 regions flew 0.73 of its seats where the fill was
  told 0.85.** The fill draws a pool of travellers for each seat of its
  load. The number is measured on the flights inside the United States.
  On a market between 2 regions fewer travellers will pay a fare as it
  is filed: the lowest classes of a network carrier are for a round
  trip, and fewer travellers are on business. So the same pool filled
  fewer seats there. The table T-100 has the flights between the United
  States and another country as full as the flights within it. Found on
  31 December 2026 in the owner's report of the loss of Air Canada.
  Fixed on that day: the pool of a flight has the factor of its kind of
  market, which is 1 inside a region and about 1.2 for a network carrier
  between 2 regions (`internal/sim/pool.go`). The first table has the
  operating margin of a day with no calendar and the share of the seats
  that fly full, on 26 January 2026 at $1.97 a gallon, before the fix,
  at 4 loads of the fill.

  | Carrier | 0.85 | 0.90 | 0.93 | 0.96 |
  | --- | --- | --- | --- | --- |
  | Air Canada | -1.0 % at 0.754 | 3.4 % at 0.785 | 4.7 % at 0.797 | 6.6 % at 0.806 |
  | United | 1.7 % at 0.790 | 5.4 % at 0.819 | 6.8 % at 0.833 | 8.4 % at 0.843 |
  | British Airways | -13.4 % at 0.790 | -9.1 % at 0.821 | -8.2 % at 0.828 | -5.6 % at 0.839 |
  | Lufthansa | -16.5 % at 0.765 | -11.9 % at 0.787 | -9.5 % at 0.805 | -9.0 % at 0.815 |
  | KLM | -11.2 % at 0.752 | -6.7 % at 0.777 | -5.8 % at 0.792 | -3.2 % at 0.811 |
  | Emirates | 15.8 % at 0.751 | 17.5 % at 0.782 | 19.6 % at 0.801 | 21.1 % at 0.812 |
  | Qantas | 8.0 % at 0.799 | 10.1 % at 0.826 | 12.6 % at 0.842 | 13.2 % at 0.852 |
  | WestJet | 20.2 % at 0.838 | 23.7 % at 0.875 | 24.7 % at 0.886 | 25.9 % at 0.896 |

  The same on 26 January 2027, at $3.33.

  | Carrier | 0.85 | 0.90 | 0.93 | 0.96 |
  | --- | --- | --- | --- | --- |
  | Air Canada | -9.7 % at 0.692 | -4.3 % at 0.729 | -2.0 % at 0.746 | -0.3 % at 0.765 |
  | United | -5.1 % at 0.745 | -0.3 % at 0.780 | 1.7 % at 0.795 | 3.5 % at 0.811 |
  | British Airways | -18.5 % at 0.738 | -13.6 % at 0.780 | -10.7 % at 0.796 | -10.3 % at 0.803 |
  | Lufthansa | -22.0 % at 0.722 | -16.9 % at 0.754 | -14.3 % at 0.770 | -11.6 % at 0.783 |
  | KLM | -17.6 % at 0.701 | -13.1 % at 0.739 | -9.5 % at 0.758 | -8.5 % at 0.771 |
  | Emirates | 4.7 % at 0.684 | 9.0 % at 0.724 | 11.3 % at 0.748 | 12.2 % at 0.758 |
  | Qantas | 1.0 % at 0.751 | 6.0 % at 0.787 | 8.3 % at 0.805 | 10.1 % at 0.821 |
  | WestJet | 15.5 % at 0.804 | 18.7 % at 0.837 | 21.0 % at 0.857 | 22.4 % at 0.873 |

  The second table has the fill at 0.85, before and after the fix.

  | Carrier | $1.97, before | After | $3.33, before | After |
  | --- | --- | --- | --- | --- |
  | Air Canada | -1.0 % at 0.754 | 7.7 % at 0.805 | -9.7 % at 0.692 | 1.2 % at 0.753 |
  | United | 1.7 % at 0.790 | 7.1 % at 0.820 | -5.1 % at 0.745 | 2.3 % at 0.787 |
  | British Airways | -13.4 % at 0.790 | -4.7 % at 0.825 | -18.5 % at 0.738 | -9.7 % at 0.778 |
  | Lufthansa | -16.5 % at 0.765 | -6.4 % at 0.798 | -22.0 % at 0.722 | -10.7 % at 0.757 |
  | KLM | -11.2 % at 0.752 | -0.8 % at 0.806 | -17.6 % at 0.701 | -5.3 % at 0.769 |
  | Emirates | 15.8 % at 0.751 | 22.6 % at 0.824 | 4.7 % at 0.684 | 15.3 % at 0.773 |
  | Qantas | 8.0 % at 0.799 | 11.5 % at 0.819 | 1.0 % at 0.751 | 7.6 % at 0.778 |
  | WestJet | 20.2 % at 0.838 | 20.1 % at 0.836 | 15.5 % at 0.804 | 15.4 % at 0.802 |

  On the day at $1.97 Air Canada's flights between 2 regions are 0.906
  booked where they were 0.793, and its other flights 0.890 where they were
  0.894. It books 0.898 of its seats and flies 0.805.
- **The desk's read of a large carrier's book in a database took most of
  its limit, and the read of 1 flight tested each booking of the
  carrier.** The owner's item of 31 December 2026: the solver leaves out
  passengers on big airlines, and the lookup times out. Measured with the
  books of 6 carriers in PostgreSQL, on a machine with other work. The
  desk's read of United's day, 245,428 bookings, took 32 seconds, and 95
  seconds when the machine had no free memory. Its limit is 2 minutes.
  The database sorted 335 MB of whole bookings on disk and sent 405 MB.
  A read of 1 flight took 7 seconds where the
  flight number has 2 spellings, because the planner of the database
  took the bookings in the order of an index and tested each one. The
  reads of 5,110 flights had 20 seconds each and no limit together, so a
  desk that fell back to them worked for hours. Fixed on 31 December
  2026. The desk reads the flights of each booking (`store.HoldingsReader`
  of jetway v0.1.141), 76 MB with no sort, in 10 seconds. A read of 1
  flight takes 2 ms. The reads of all the flights have 5 minutes
  together, and the flights that are left are counted as not read. The
  desk carries out no plan whose book is not whole, as before
  ([noc.md](noc.md#what-the-solver-has)).
- **A carrier told a time of a flight 1 time in a day.** The owner
  reported it on 31 December 2026: when a delay grows, distribution and
  the passengers keep the first time, no refund is given, and the retime
  reports success. `Tenant.Retime` kept a note of the first telling and
  sent nothing after it. A flight that was told 50 minutes and then had 4
  hours kept 10:50 in each distribution system and with each passenger,
  and no passenger was asked whether the money back was wanted. Fixed on
  31 December 2026. 1 function, `Tenant.TellTime`, tells the departure
  control, distribution, the partner that sells the flight and each
  booking, and each of them hears each time that the time moves
  (docs/laws.md, "What a party knows of a flight's time"). The carrier's
  reservation system hears each minute of the world, and tells the parties
  of a flight whose time in the plan is another one than they hold. A
  passenger who holds the flight answers again when the delay grows, and a
  passenger who has not answered has no refund when the delay falls under
  the limit.
- **A retime made a delay longer and never shorter.** The owner reported
  it on 31 December 2026. The lever took the larger of the delay that the
  flight had and the minutes asked, told distribution the minutes asked,
  and answered "retimed" in each case. Fixed on 31 December 2026:
  `Plan.Retime` gives the flight the time asked, later or sooner, as a
  trial with the plan's lock held. A time that the flight cannot fly is
  refused with what holds the flight and the soonest time: the present,
  the schedule, the record of a recorded day, the slot, the aircraft or
  the crew. The answer has the time that the plan then has, and the same
  time again is refused as no move. A retime of 24 hours or more is
  refused: the stream of the tools found that the lever took 100,000
  minutes. A flight of a day leaves 1,439 minutes after its schedule at
  the most, which is the world's number.
- **The cancel lever said "already cancelled" for a flight that the plan
  expected to cancel.** The owner reported it on 31 December 2026. The
  lever read the plan's fate. A flight with no aircraft or no crew, whose
  cancellation nobody had heard, could not be cancelled by the seat until
  the world announced it 2 hours before the departure. Fixed on 31
  December 2026: the lever asks the state of the flight. Such a flight is
  uncovered, it is cancelled when the seat says so, and the world hears at
  once. "Cancelled" is the refusal of a flight that the world has heard is
  cancelled.
- **A flight that was put back, sold more seats and was cancelled again
  had more passengers moved and left than passengers.** The owner reported
  it on 31 December 2026. The list of a cancelled flight kept the count of
  its first pass. In the book of the tests the list had 10 moved and 5
  left for 12 passengers. Fixed on 31 December 2026: the list counts each
  booking that the flight had at a time when it was cancelled 1 time, and
  `on_flight`, `moved`, `left` and `refunded` add up to `seats` at each
  moment. /invariants.json has the check as the law C1.
- **The substitute lever answered "substituted: now a" with no type.** The
  owner reported it on 31 December 2026. `Tenant.Substitute` gives no type
  and no error when departure control does not have the flight, when the
  flight is closed, and when the carrier has no smaller type. The lever
  wrote the empty type into its answer. Fixed on 31 December 2026: the
  lever refuses with the reason. A flight that goes technical on a carrier
  with no smaller type has the refusal on the carrier's tape.
- **A wait of a few minutes for connecting passengers made a flight hours
  late.** The owner reported it on 31 December 2026. The wait wrote the
  whole delay of the flight as the flight's own delay. That delay had the
  hold for a night rule, the de-icing, the tower's hold and the minutes of
  a remote stand in it, and the plan added those again when it worked the
  line. A wait of 5 minutes for a flight that a night rule held for 180
  minutes made it leave 365 minutes late. Fixed on 31 December 2026:
  `Plan.Wait` puts the minutes of the wait on the time that the flight
  has, and counts what the airports add 1 time. A wait that would make a
  leg later by more than its minutes, or would cancel a leg, is not made.

- **A traveller who comes back with no Saturday night was shown no fare
  of a round trip.** A network carrier files its 4 lowest classes on a
  market between 2 regions as fares of a round trip with a Saturday
  night. The advance sales showed them to a traveller who comes back and
  whose stay has that night, and to no other. A leisure traveller in 4
  of those who come back has no such night. The lowest fare for that
  traveller was class K, at 1.25 times the lowest regular fare. The
  choice model that the travellers are from has a restriction as a cost
  to the traveller, and the shop of the day sold the stay with a
  Saturday night at that cost already. The item was open since 30
  December 2026. Fixed on 31 December 2026: the advance sales show the
  fare of a round trip to each traveller who comes back, with the cost
  of the night for a traveller whose stay has none
  ([business.md](business.md#travellers)). The table has the operating
  margin of a day with no calendar and the share of the seats that are
  full, on 26 January 2026 at $1.97 a gallon and on 26 January 2027 at
  $3.33. Both columns of "before" have the fixes of 30 December 2026.

  | Carrier | $1.97, before | After | $3.33, before | After |
  | --- | --- | --- | --- | --- |
  | Air Canada | -3.6 % at 0.722 | -1.0 % at 0.754 | -12.1 % at 0.678 | -9.7 % at 0.692 |
  | United | -0.2 % at 0.776 | 1.7 % at 0.790 | -6.3 % at 0.733 | -5.1 % at 0.745 |
  | British Airways | -16.1 % at 0.774 | -13.4 % at 0.790 | -19.3 % at 0.729 | -18.5 % at 0.738 |
  | Lufthansa | -19.1 % at 0.749 | -16.5 % at 0.765 | -25.4 % at 0.709 | -22.0 % at 0.722 |
  | KLM | -13.9 % at 0.728 | -11.2 % at 0.752 | -19.3 % at 0.694 | -17.6 % at 0.701 |
  | Emirates | 12.3 % at 0.713 | 15.8 % at 0.751 | 3.5 % at 0.665 | 4.7 % at 0.684 |
  | Qantas | 6.7 % at 0.787 | 8.0 % at 0.799 | -0.6 % at 0.743 | 1.0 % at 0.751 |
  | WestJet | 20.2 % at 0.838 | 20.2 % at 0.838 | 15.5 % at 0.804 | 15.5 % at 0.804 |

  On the day at $1.97 the main cabin of Air Canada's flights between 2
  regions is 0.848 booked where it was 0.778, and its other flights have
  0.905. Of 100 travellers who look at such a flight, 27 bought nothing
  with no limit in the way, where 33 did. On Saturday 30 January 2027,
  with the calendar, Air Canada has -40.1 % at 0.600 by the UTC clock
  where it had -44.4 % at 0.586, and -46.7 % at 0.624 by the local clock
  where it had -50.8 % at 0.614.
- **A market of 2 carriers in 2 operating days had the fuel steps of 2
  days.** The fuel part of a market was the mean of what its carriers
  carry at the rule of the autopilot, each on its own operating day. A
  traveller compares the carriers of a market at 1 moment. Reported by
  the stream of the operating day on 31 December 2026, and fixed on that
  day: the part of a market is of the UTC day of the world for each of
  its carriers. A carrier's own fares keep the part of its own day. In
  a world by the UTC clock nothing changes.
- **A network carrier lost revenue when it carried the fuel.** The
  owner reported the loss of Air Canada on 30 December 2026. A traveller
  will pay up to a sum that is measured from the lowest regular fare of
  the market. That fare was the fare of the months of the fares, and
  each fare had the fuel part over it. So the curve of the choice among
  the fares of 1 market was also the answer of the travellers to a
  price that each carrier raises. The day of 26 January 2027, at $3.33
  a gallon, was flown with the part and with no part. With the part Air
  Canada carried 14.0 % fewer passengers for 7.1 % less revenue, and
  Emirates 21.3 % fewer for 11.8 % less. The study of InterVISTAS for
  IATA has an elasticity of -0.8 for a price that each route of a
  country moves. Fixed on 30 December 2026. The fare from which a
  traveller's money is measured has the fuel part of the market, and
  the count of the travellers of a market follows the part with that
  elasticity ([business.md](business.md#the-fuel-part-of-a-fare)). The
  table has the operating margin of that day and the share of the seats
  that are full. The day has no calendar and is sold to 0.85 after the
  booking windows of 9 days.

  | Carrier | No fuel part, before | The fuel part, before | The fuel part, after |
  | --- | --- | --- | --- |
  | Air Canada | -19.1 % at 0.722 | -28.3 % at 0.621 | -12.1 % at 0.678 |
  | United | -14.4 % at 0.776 | -20.2 % at 0.688 | -6.3 % at 0.733 |
  | British Airways | -31.2 % at 0.774 | -40.6 % at 0.678 | -19.3 % at 0.729 |
  | Lufthansa | -33.7 % at 0.749 | -43.9 % at 0.664 | -25.4 % at 0.709 |
  | KLM | -31.0 % at 0.728 | -45.9 % at 0.609 | -19.3 % at 0.694 |
  | Emirates | -6.4 % at 0.713 | -19.7 % at 0.561 | 3.5 % at 0.665 |
  | Qantas | -6.0 % at 0.787 | -12.1 % at 0.707 | -0.6 % at 0.743 |
  | WestJet | 10.4 % at 0.838 | 16.4 % at 0.849 | 15.5 % at 0.804 |

  With the part Air Canada now carries 6.1 % fewer passengers than
  with no part before, for 6.3 % more revenue. "Open: money" has what
  is still wrong: a carrier of the world flies each seat at each price
  of fuel.
- **A January day had the travellers of the count for the seats of the
  mean day.** The travellers of a date were the count of the checkpoints
  of the United States for its month and its day of the week. An airline
  flies fewer seats in a month with fewer travellers, and the schedule of
  the world is the same in each month. The table T-100 of July 2025 to
  June 2026 has 0.898 of the seats of the mean day in January and 1.077
  in July. So a January day of the world had 0.854 of the travellers for
  each seat where the airlines of the table had 0.951, and a July day
  1.105 where they had 1.026. Found on 30 December 2026 in the loss of a
  world that starts in January. Fixed on that day: each factor of a
  month is over the seats of the month
  ([business.md](business.md#the-calendar)). The table has Saturday 30
  January 2027 with the calendar, sold to 0.85 after the booking windows
  of 21 days, at $3.56 a gallon. It has this fix and the fix above
  together. In the world by the local clock Lufthansa, Emirates, Qantas
  and AirAsia fly Sunday 31 January: their day begins on that date at
  their hubs.

  | Carrier | UTC clock, before | After | Local clock, before | After |
  | --- | --- | --- | --- | --- |
  | Air Canada | -93.2 % at 0.479 | -44.4 % at 0.586 | -107.9 % at 0.511 | -50.8 % at 0.614 |
  | United | -80.8 % at 0.532 | -37.9 % at 0.630 | -70.0 % at 0.593 | -38.8 % at 0.669 |
  | British Airways | -109.1 % at 0.508 | -47.2 % at 0.632 | -151.7 % at 0.501 | -75.3 % at 0.610 |
  | Lufthansa | -118.1 % at 0.498 | -60.0 % at 0.599 | -116.5 % at 0.603 | -67.3 % at 0.689 |
  | Emirates | -76.9 % at 0.435 | -19.6 % at 0.590 | -99.3 % at 0.445 | -37.8 % at 0.556 |
  | Qantas | -70.4 % at 0.532 | -29.9 % at 0.626 | -50.0 % at 0.645 | -16.6 % at 0.733 |
  | Southwest | -11.5 % at 0.670 | -3.4 % at 0.701 | -15.0 % at 0.691 | -6.4 % at 0.724 |
  | Frontier | -18.8 % at 0.717 | -11.3 % at 0.753 | -39.3 % at 0.749 | -30.1 % at 0.787 |
  | Wizz Air | -72.7 % at 0.709 | -62.9 % at 0.737 | -86.4 % at 0.723 | -77.5 % at 0.750 |
  | AirAsia | -28.1 % at 0.630 | -21.3 % at 0.642 | -5.5 % at 0.753 | 1.3 % at 0.776 |

  A live world of 6 carriers had the same day before the 2 fixes: Air
  Canada -96.2 % at 0.483 and United -80.5 % at 0.543 by the UTC
  clock.
  A whole week and a day of July were not flown after the fixes.
- **The measure of a day of money flew a schedule by the local clock as
  one by the UTC clock.** The measure makes a world of some carriers of
  a world file (`internal/sim/money_measure_test.go`). It kept no clock,
  no operator and no spare of the file. It filled each carrier on the
  date of the UTC day, and flew each on that date of the wire. Found on
  30 December 2026. The measure keeps the 3 now. In a world by the local
  clock it flies, for each carrier, the operating day that begins in the
  UTC day, with the date at the carrier's hub. Each row has the
  kilometres of its passengers and of its seats. On Saturday 30 January
  2027 the measure and a live world agree: Air Canada has -93.2 % at
  0.479 in the measure and -96.2 % at 0.483 in the world, by the UTC
  clock, and -107.9 % at 0.511 and -109.9 % at 0.532 by the local
  clock.
- **No flight left for 38 seconds each hour on the whole sky.** The
  owner reported it on 30 December 2026: flights stop for 30 seconds
  every hour. Each hour the day's loop started 1 goroutine for each
  carrier, 518 on the compiled sky, for the desks of the checks and of
  the aircraft out of place. A desk that tries a swap works the lines
  that the swap joins. The plan found those lines from a pass over each
  swapped leg of each carrier, 13,000 legs after the first hour, and it
  made about 10 passes for each try with its lock held. The day's loop
  reads the plan for each flight and waited for the lock. On the
  compiled sky the pass of the first hour took 38.4 seconds and the
  loop stood for them. Fixed on 30 December 2026: the plan keeps the
  joined lines as the swaps change, a desk reads the lines of its own
  carrier, and 1 pass of the hour works the carriers in order. The pass
  of the first hour takes 2.5 seconds, and the loop's turn beside it
  0.8 seconds ([noc.md](noc.md#the-checks)). The first hour of a day
  still has that turn: the desks give 13,000 legs another aircraft in
  it.
- **The desk that solves the day left passengers out on a large
  carrier.** The owner reported it on 30 December 2026. The desk read
  the bookings flight by flight under 1 limit of 1 minute for all the
  flights of the carrier. A read that failed was passed over with no
  word, so a slow store gave the passengers of the flights that the
  minute reached. The desk also took a booking as of today from the time
  of its departure and not from its date on the wire. The solver of
  jetway had no count of a party with no flight in its problem. Fixed on
  30 December 2026: the desk reads the day in 1 read, counts what it
  could not read, holds the parties of each flight to the seats that the
  book has sold on it, and carries out no plan whose book is not whole.
  The plan has the counts as `book`, `not_in_day`, `passengers` and
  `kept` ([noc.md](noc.md#what-the-solver-has)).
- **A read of a booking that failed took the answer of a party away.**
  A party of a cancelled flight that was not told answers at the
  airport, and a party of a long delay answers the delay. The desk read
  the booking and took a failed read for a party that held its flight no
  more: the party had no refund and no other flight, with no word. Found
  on 30 December 2026 in a search for reads that fail in silence. The
  desk now reads 3 times. A booking that the store still does not give
  stays on the list of the flight as a party to answer, and the log has
  it.

- **The advance sales sold no fare of a round trip.** A network carrier
  files its 4 lowest classes on a market between 2 regions as fares of a
  round trip with a Saturday night. The advance sales showed those fares
  to no traveller. The lowest fare of such a market was class K, at 1.25
  times the lowest regular fare. On a day of January 2027, at $3.33 a
  gallon, Air Canada was 0.532 full and lost 42.9 % of its revenue. The
  owner reported it. On 26 January 2026, at $1.97 a gallon, its flights
  between 2 regions were 0.540 full and its other flights 0.821. Found
  on 30 December 2026. A traveller who comes back with a Saturday night
  away now buys such a fare for 1 direction
  ([business.md](business.md#travellers)), and the record has the fare
  that the traveller paid. The table has the operating margin of a day
  and the share of the seats that are full at the door. Each day is a
  day of the world file with no calendar, sold to 0.85 after the booking
  windows of 9 days. The 2 dates differ in the price of fuel alone.

  | Carrier | 26 January 2026, before | After | 14 July 2025, before | After |
  | --- | --- | --- | --- | --- |
  | Air Canada | -8.5 % at 0.651 | -2.5 % at 0.722 | -9.8 % at 0.651 | -3.7 % at 0.722 |
  | WestJet | 19.9 % at 0.837 | 20.3 % at 0.838 | 19.1 % at 0.837 | 19.5 % at 0.838 |
  | British Airways | -17.8 % at 0.723 | -13.5 % at 0.778 | -19.3 % at 0.723 | -14.9 % at 0.778 |
  | KLM | -23.0 % at 0.644 | -13.2 % at 0.728 | -24.8 % at 0.644 | -14.8 % at 0.728 |
  | Emirates | 6.9 % at 0.612 | 13.0 % at 0.714 | 5.2 % at 0.612 | 11.4 % at 0.714 |
  | Qatar Airways | 3.9 % at 0.631 | 11.7 % at 0.732 | 2.3 % at 0.631 | 10.3 % at 0.732 |
  | Singapore Airlines | -16.9 % at 0.643 | -8.4 % at 0.723 | -18.9 % at 0.643 | -10.3 % at 0.723 |
  | Cathay Pacific | 3.4 % at 0.734 | 6.7 % at 0.774 | 1.7 % at 0.734 | 5.1 % at 0.774 |
  | Japan Airlines | -4.2 % at 0.745 | -0.8 % at 0.781 | -5.8 % at 0.745 | -2.3 % at 0.781 |
  | Qantas | 1.3 % at 0.746 | 7.0 % at 0.783 | -0.1 % at 0.746 | 5.7 % at 0.783 |

  WestJet is a hybrid carrier and files no fare of a round trip. Its day
  moves with the next item. On 26 January 2026 after the fix, United has
  -0.1 % at 0.776, American 1.5 % at 0.760, Delta 3.3 % at 0.798 and
  Southwest 25.2 % at 0.811. Their day before the fix was not flown.
  "Open: money" has what is still wrong.
- **The pricing sold full fare to a traveller who chose a low fare over
  a connection.** The advance sales show a trip over 2 legs the fares of
  its market. Where those fares have no routing over the connection, the
  pricing sells the class with a fare for each leg. A class can be a
  fare of a round trip on 1 leg, or need more days of advance purchase
  there. The pricing then refused the class and sold full fare on each
  leg. On a day of January 2027 Air Canada had 201 such records. Their
  travellers chose fares of $76,875, and the ledger counted $887,290.
  Found on 30 December 2026. Such a trip now has the advance purchase
  of the fares of its legs, and is a round trip's where 1 of them is. A
  class with no fare on a leg is not shown. Air Canada has 4 such
  records left on that day, for $16,842. Their connection waits longer
  than the fare of the market permits.
- **A class that is sold as a round trip had no fare at the revenue
  desk.** The desk's page, an analyst's price of a seat, the price of a
  seat in front at the airport and the forecast of the day read 1 list
  of fares by class. A class that is sold as a round trip was not in it,
  so a booking in the class had the value 0. Found on 30 December 2026.
  The list has the fare of 1 direction for such a class now.
- **A world that joined ran its own page at this world's address.**
  `POST /federation/world` needs no key. A world that joins names the
  address of its server, and this world passes the requests of a seat
  for that world's carrier on to it: `/carrier/XX/state`, `inbox`,
  `open`, `tape`, `events`, `recording.json` and each change. This world
  sent the answer on with the type that the other world gave it. An
  answer that was a page with a script ran in the browser of each person
  who followed a link to the route, with the storage of this world's
  site. The script could read each seat token and the operator's key.
  The world also followed a redirect of the other world's answer, so the
  other world could send the request to an address of this world's own
  network and get the body. A request for a tape went to the other world
  with each header of the browser's request. Found on 30 December 2026
  by a review of the fix below, which had made it no better. An answer
  of a joined world now goes out under this world's own headers. JSON,
  lines of JSON, a file of data and plain text go on, each as the type
  that this world names, and a tape as a stream. Each other type gets
  502. No header of the other world's answer goes on, and no redirect is
  followed. The other world gets the seat's token of its own carrier
  with a change, and no other header. The world connects to no private
  address for a joined world, and it checks the address when it
  connects. A machine of this deployment is not a joined world: it
  registers with the link secret, and its pages go on with their own
  policy.
- **The public replay page ran a script from a recording of another
  site.** `docs/replay/index.html` took the address of a recording from
  `?src=` and gave it to the browser as it was. The page wrote the
  figures of the scorecard into its markup with no escape, and its
  escape function did not escape the apostrophe. A person who sent a
  link to the page, with a recording on a site of their own, had a
  script in the page of each reader. The script could read the browser
  storage of the site that serves the page. Found on 30 December 2026.
  `?src=` now takes a path of the page's own site and no other address.
  Each value goes into the page through the shared escape function. The
  page has a policy that runs its 1 script by the hash of the script.
- **The pages of a world wrote values of the data into their markup with
  no escape.** The lobby wrote the code of a carrier. The page of an
  airline wrote the fields of a flight and of a decision. The revenue
  desk wrote markets, classes and cabins. The page of the sky wrote the
  flight and the registration of an aircraft, the service request codes
  of a departure and the code of a closed airport, and its escape
  function escaped no quote. The page of the systems wrote the code and
  the name of a system and the names of its queues. The page of the
  traffic wrote the names of the queues. The replay pages wrote the
  figures of a scorecard. A holder's name, a note and a reason were
  escaped already. On 30 December 2026 most of these values came from
  the world file and from the world's own counts. The lobby's did not.
  A world that joined gives the rows of its own lobby, and this world
  showed each row with the code that the row had. A code that was markup
  with a script ran in the lobby of each visitor, with no click. A
  booking takes any text as a service request code, which the page of
  the sky shows for a departure. A script in a page of the world reads
  the seat tokens and the operator's key, which the browser keeps for
  the world's site. A row of a joined world's lobby is now kept only for
  a carrier that the world named when it joined, and its texts have a
  length and no control character. Each value now goes into a page
  through 1 escape function, `esc` of `ui.SafeJS`, which each page has.
  A test of each package with a page reads the page's script and fails
  where the page writes HTML from a value that is not escaped
  ([run-a-carrier.md](run-a-carrier.md#access-control)).
- **The pages had script in attributes of their markup, with codes of
  the data inside it.** The lobby, the page of an airline, the page of
  the sky and the page of the systems built `onclick` attributes with
  the code of a carrier, a flight or an airport between quotes. A code
  with a quote in it was script. Found on 30 December 2026. Each such
  element now has its values in data attributes, and 1 listener of the
  page does the work. No page has script in an attribute.
- **The policy of a page let a script from data run.** The pages of the
  airlines had a Content-Security-Policy that allowed each script in the
  page and each script in an attribute. The front door, the runs, the
  sky, the systems, the traffic and the consoles had no policy. Found on
  30 December 2026. Each page now has a policy with a nonce that is new
  for each answer. The browser runs the script elements that have the
  nonce, and no other script. Each answer that is not a page has a
  policy that runs nothing and gives the document no origin,
  `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer`.
  That is true of an answer that this world makes, and of an answer
  that it passes on from a joined world. A page that a region makes and
  the core passes on has the region's policy for a page.
- **A world joined with any text as the designator of a carrier.** `POST
  /federation/world` needs no key. A hello with a carrier whose
  designator was markup was taken, and the name was in this world's
  routes and its list of worlds. Found on 30 December 2026. The
  designator of a carrier and of a distribution system is now 2 or 3
  capital letters and digits, and a hello with another is refused.
- **The name of a holder had no limit.** A seat was taken with a name of
  any length and with control characters. The name of a model, the
  holder of a role and the name of a run were cut at 80 bytes, which
  can cut a character in 2. Found on 30 December 2026. A name is now 80
  characters at the most. A note is 2,000 and the reason of a lever is
  200. A tab or a line end becomes 1 space, and each other control
  character is taken out, with the characters that change the direction
  of text. This is a second wall. The pages are safe with any text in
  the data.

- **No fare followed the price of fuel.** The fares are of April 2025
  to March 2026, and the price of fuel is that of the world's day. A
  world of seed 1 that starts on 26 January 2027 pays $3.47 a gallon
  over 60 days, and carriers paid $2.12 in the months of the fares. No
  price of a carrier moved with that, but for a surcharge on long
  international flights. Found on 27 December 2026. Each price of a
  carrier now has a fuel part, and the lever `fuelfares` sets the share
  that it carries
  ([business.md](business.md#the-fuel-part-of-a-fare)). The fares
  follow the fuel now. The margins do not: see "Open: money".
- **A traveller of the advance sales did not see a carrier's
  surcharge.** A network carrier had a surcharge on its international
  flights of 1,500 km or more. The record of a booking had it, and the
  traveller had chosen by the fare alone. At $3.47 a gallon it was $247
  on a flight of 8,000 km: revenue that no traveller had held against
  what the traveller will pay. Found on 27 December 2026. The surcharge
  is gone. The fuel part of the flight is in its fares, where the
  traveller sees it: $141 on that flight with a Boeing 777-300ER of 304
  seats, and $121 with the 360 seats of before the cabins.
- **The day's books closed on the next day.** The simulator sees
  midnight on the first tick after it. The close then scored each
  carrier at 00:01, when no flight of the day had flown. Each day went
  into the book with all its revenue and almost none of its cost. The
  close now scores the day at its end.
- **A flight that landed after midnight never landed.** 5,182 flights in
  `world.json` and 3,235 in `thanksgiving.json` land after midnight.
  Their departure control records stayed closed, so from the second day
  their name lists were refused and they had no check-in and no door
  count. A flight that its delay pushed past midnight never left. The
  day's loop now keeps each flight between its departure and its
  arrival, and carries it through midnight with the fate it had.
- **The last minutes of a day and its first minute were dropped.** A
  tick that crossed midnight lost the events before it, and an event at
  00:00 could never run.
- **A clock that stepped back was taken for midnight.** A region whose
  clock a peer had set back closed its day in the afternoon and began
  another.
- **A cancellation decided inside 2 hours was never announced.** The
  only announcement was at the tick 2 hours before departure. A crew
  that timed out later, or a world that started later, left the flight
  with its flight plan, its checked-in passengers and its slots. Every
  cancelled flight that has not left is now announced.
- **A closed airport cancelled flights that had flown.** The closure
  cancelled every flight of the day that touched the airport. It did not
  change the day's plan, so the flights after the reopening departed
  although their cancellations had gone out, and no slot was released.
  A closure now cancels what has not left, through the plan.
- **A cancelled flight stayed on sale.** The carrier confirmed seats on
  it until its counter would have closed, and travellers were offered
  it. A cancellation now closes every class, and the flight is for sale
  again the next day.
- **A cancellation did not end with its day.** A cancellation ended at
  the hour the flight would have landed, taken as a minute of the day.
  For a flight due in after midnight, that minute came before the
  cancellation and never after it. At a closed airport it was passed
  over. The flight stayed cancelled and closed for sale all the next
  day, with no check-in. A cancellation and its stop-sell now end at
  midnight. An announcement that is on its way at midnight goes out
  first, and one that starts after midnight reads the new day's plan.
- **A landing reopened a cancelled flight.** A flight that lands in the
  morning left the day before. Its landing took today's cancellation of
  the same number with it, and today's flight went back on sale. A
  landing now releases only the departure that landed.
- **A closure's cancellations stood on later days, or on none.** A world
  with no crew model kept the plan of the day before. A flight that a
  closure or a seat cancelled stayed cancelled each day after. An
  airport still closed at midnight left the new day's flights neither
  flown nor cancelled. The plan is now worked out again each day, and a
  closed airport cancels each day's flights. A flight that comes due at
  a closed airport before its cancellation has gone out is cancelled at
  that minute.
- **Reprotection offered flights that could not be boarded.** The
  alternatives for a stranded passenger included flights that the day
  had cancelled, flights at a closed airport and flights that had left.
- **A departure's state outlived the departure.** The world flies the
  same date each day, so each flight has the same key each day. A flight
  retimed once was never retimed again. A smaller aircraft stayed on a
  flight for good. The cancel mark and the door count were by flight
  number, so 1 leg of a number cancelled its other legs.
- **A short connection was never checked in.** A connecting party with
  under 56 minutes in hand was due at the counter after its last wave.
  It closed as a no-show and went into the record of who came. A party
  off a cancelled inbound flight still arrived. A party that an early
  wave judged to miss the flight, and that then made it, was counted as
  missed and as boarded.
- **An infant on a lap took a seat.** jetway's departure control seated
  each name of a party. A full cabin then had no seat for its last
  passenger, who was denied boarding on a flight that was not oversold.
  About 3 % of filled records have an infant. Fixed in jetway v0.1.108.
- **An overbooked cabin was full when its seats were sold.** The
  programme that prices the last seat of each leg counted seats, and not
  the bookings the cabin may hold. A cabin with room for more bookings
  had none in the programme, which priced it at the dearest fare on the
  leg. A connecting passenger had to pay more than that fare for a seat
  that the carrier wanted to sell. The programme now counts the bookings
  the cabin may hold.
- **An infant on a lap was a volunteer, a denied boarding and a
  customer.** The carrier asked each accepted passenger to give up a
  seat, so 1 infant in 25 at an oversold flight took the offer and was
  paid. An infant whose adult was turned away was counted and paid as a
  denied boarding. An infant bought seats, cabin bags and drinks. An
  infant is now asked nothing, is paid nothing and buys nothing. It
  comes off with its adult, and it is not in the counts of seats or of
  passengers carried. Fixed in jetway v0.1.109 and here.
- **A class sold only as a round trip paid no compensation.** The fare
  for a denied boarding was looked up among the one-way fares. A class
  with none gave $0. A volunteer in it was offered nothing, and a
  passenger turned away was owed a meal. The fare is now that of 1
  direction of the round trip.
- **Ticket stock codes did not name the carrier.** The seats sold before
  the day were ticketed on codes from 1 sum and the day's sales on codes
  from another, and 2 carriers could share a code. Settlement and
  interline billing find a ticket's carrier by its code. Each carrier
  now has its own code, and both kinds of sale use it.
- **A booking made on the day was dropped before its flight left.** Such
  a booking has a date and no time on its segment. Retention took its
  departure as 00:00 and removed it from the carrier's book at 03:00, so
  the passenger was on no name list. Retention now takes the time from
  the schedule.
- **A filled world flew nothing while its books were written.** A world
  started with `-fill` writes each flight's bookings before the day
  runs. The clock ran meanwhile, and the day's loop waited for the
  books. On 5 large carriers the writing took over 15 minutes, which is
  7 hours of the day at 30 times real time. No aircraft left in those
  hours, and the scorecards counted the flights as flown with nobody on
  them. The clock now stops while the books are written, at the start
  and at each midnight, and the pages say so. A pace that is set during
  the hold takes effect at its end.
- **A large carrier kept the bookings of its last flights only.** Each
  carrier's store had the bound on records that every node has, 20,000
  unless set. A carrier of 2,000 flights writes 15 times that. The store
  dropped the earliest flights' bookings as the latest were written.
  jetway's store also sorted every record's id at each write past the
  bound, which took 41 % of the processor. A filled carrier's bound is
  now at least what its fill writes. Fixed here and in jetway v0.1.111.
  The fill of the 5 carriers now takes 11 seconds.
- **The carriers were filled one after another.** Each carrier's fill
  is its own, and only the locators of the distribution systems were
  shared. Each carrier now takes those from its own part of each
  system's space, and the carriers are filled side by side. The records
  are the same for any number of workers.
- **The carrier's board made up its boarded counts.** A flight with no
  count from its door showed 8 in 10 of its seats as boarded, also a
  flight of that evening. The board also showed a retime or a slot only
  once the airport had the flight, 3 hours before departure. To read
  those notes it copied every flight in the station with its
  passengers, once for each flight of the carrier. The board now reads
  the carrier's own notes, and a flight with no count shows none.
- **A low class stayed on sale after the class above it had closed.**
  A class was counted against its own limit alone. The passenger of the
  dearer fare then bought the cheaper one. Fixed in jetway v0.1.110.
- **A model could not name a market.** The tool for the levers left out
  the 2 ends of a market, so a model could not move the fares of one
  market or order a new service. The tool now has each field that a
  lever has, and a test holds the tools to the world's own lists of
  levers, departments and routes.
- **The globe opened on Europe.** A world of the United States was a
  few marks at the edge of the globe. The globe now opens on the part
  of the world that has the airports.
- **A test of an oversold flight failed on 2 dates in 3.** Who comes for
  a flight is drawn from the date. The test had a flight on which more
  passengers come than it has seats, with a volunteer and a passenger
  turned away, and that is true on 1 date in 3. A world can now name its
  day (`-day`), and the test does.
- **A seat could not see or steer its revenue management.** It could
  close 1 class on 1 flight. The limits, the forecast, the overbooking
  and the price of the next seat were not shown. A seat now has a desk
  with all of them, holds on a class and on a cabin, a strategy for a
  flight, a market or the carrier, and a trial of a strategy before it
  is set.
- **The day's forecaster expected the whole booking window again.** A
  flight's forecast on the day took the demand of all 16 time frames as
  still to come, though 15 of them were sold when the day was filled.
  A flight 2 hours from its departure with 33 seats left was forecast
  270 more passengers, and held its low classes shut all day. The day
  is now the window's last time frame.
- **The price of the next seat was of a class that was not on sale.**
  It counted a class by its own limit alone. Fixed in jetway v0.1.112.
- **A session of play had no start and no end.** A world flies its day
  for as long as it is up. Nothing marked where a session began, set its
  pace, planned its weather or kept its result. A run does. It can rank
  each seat against its own airline's days on autopilot, because the
  lobby's score counts where an airline started.
- **Earlier the same day.** The name list carried waitlisted passengers.
  A booked passenger at a full cabin was refused and reported as a
  no-show. An aircraft change gave 2 passengers 1 seat. The scorecard
  forgot a flight's passenger count when the flight landed.
- **A recorded day said that it took an event that it ignored.** The
  plan of a recorded day takes no weather, no ground stop and no
  closure: its delays are the record's. The world answered "0 flights
  changed across 0 carriers" and put the event on the forecast of each
  operations centre. In the run of 20 December 2026 a model projected a
  ground stop at ATL that a run had planned, was told that to thin the
  schedule was the cheapest plan, and cancelled 12 flights ahead of a
  stop that never came. The world first refused such an event and said
  why. The plan of a recorded day now takes it: see the item *A recorded
  day took no added weather* below.
- **The figures of a carrier's scorecard ran into each other.** At the
  width of a laptop, a profit of 8 figures was wider than its cell. The
  cells are wider.
- **A recorded day took no added weather.** The world first refused the
  event. The plan of a recorded day now takes weather, a ground stop
  and a closure. It holds the recorded flights that are still on the
  ground, and the record is the least that a flight is late.
  [noc.md](noc.md) has the 4 rules. A change to a recorded day by an
  aircraft gone technical or by a seat's retime follows the same rules:
  before, it made each leg's arrival as late as its departure, and
  added a delay to a leg that the record had turned in less than 30
  minutes.
- **A ground stop let a late flight leave into it.** A flight that was
  due before the stop and late by the day's own delays left for the
  stopped airport while the stop was in force. On a day that is running,
  a stop now holds a flight by the time that the day gives it.
- **A seat that was released before a run ended was not in the run.**
  The standings of a run were of the seats held at its end. In the run,
  2 models released their seats 30 minutes before midnight, as their
  brief told them to. The run was kept with 1 seat, and its standings
  gave the 2 carriers to the autopilot with 0 decisions. A run now
  keeps each seat that is released in it. A carrier's standing has the
  seat that held it for the longest part of the run, with the hour of
  its release.
- **A manual department asked about each event.** A person who set 3
  departments of UA to manual was sent 181 decisions in 10 hours of the
  day, 1 for each delay, crew and bag. 180 passed their deadline.
  Operations control now asks from 90 minutes of delay, flow management
  from a slot of 30 minutes and ground from 10 bags. A smaller event
  goes to the autopilot and is counted. The seat sets each size on the
  page or with `ask_from`. The bar of each page shows the number of
  open decisions, and the page's title has it. A tone is there for
  whoever turns it on.
- **On a recorded day each recorded delay was a regulation with no
  rate.** The operations centre of UA listed about 80 regulations at "0
  of 0 an hour", most with 1 flight. The record does not name a
  regulation. The plan now calls 5 or more flights held together a
  regulation, and a carrier's page lists those with 3 or more of its
  flights: 13 lines for UA, and 2 for the rest. A recorded regulation
  reads "from the record" where its rate was. 2 causes at 1 airport in
  1 part of the day had 1 name, and the page listed 1 of them.
- **A model's tools did not agree with each other.** `inbox` answered
  with `items` and `wait` with `decisions`. `flights` did not find
  DL367: the number is DL0367. `world` had 2 fields named `day`, the
  world's and the run's. Money is in cents, and a model's notes gave a
  loss of 755,171 cents as "755k". The 2 tools now answer with
  `decisions`, a flight is found with its zeros or without them, the 2
  days are `world_day` and `run_day`, and each answer with money in it
  says "US cents. 755171 is $7,551.71."
- **`scripts/seat-model.sh` did not start from a Claude Code
  session.** Claude Code does not start inside another session, and the
  script does not go round that. It now says so, and says how the
  session can seat a model as a subagent: `skyagent -http` serves the
  seat's tools as plain HTTP for a model that has a shell.
- **The console showed a baggage message or a movement message as
  unknown.** jetway's console decoded each Type B message as a
  reservations message. A BSM or an MVT that the systems had applied
  read "AIRIMP unknown", with a warning for each line. The console now
  uses the codec of the message's family (jetway v0.1.115).
- **The console's booking form listed flights that are not in the
  world.** It had jetway's sample schedule: BA0175 LHR to JFK and 9
  others. A node with no sample carriers now lists the flights that it
  holds availability for, and takes a flight that is typed.
- **The switch of a healthy world showed links that were down.** A
  world of 5 carriers and 3 distribution systems read "16 links, 11 up,
  5 down". The switch kept the links of a second region's datalink
  provider, control centre and border agency, and of the 2 distribution
  systems that the world did not start. A world on one machine has no
  second region. Its switch now has the links that something dials: 11
  of 11 up.
- **A day's margin was 43 to 48 %.** The carriers' revenue for a
  seat-mile was near what the airlines report, and their cost was two
  thirds of it. The world priced what it flies and nothing else: no
  staff but crews and handlers, and no overheads. A line of the
  scorecard now carries them, at a rate from Form 41 for 2019 by kind of
  carrier and by haul. [business.md](business.md) has the table and the
  rule. The same day now ends at 22 to 24 % for the 3 network carriers
  and 36 % for Southwest. It is the busiest day of the year, and the
  fares are of a later year than the costs.
- **A pace of 180 times real time or more lost messages and bags.** The
  links refused what they could not carry, and the door of a flight
  closed before the report of its hold was home. The desks now wait for
  their own messages, and the world slows its pace when those messages
  are late. [lock-ups.md](lock-ups.md) has the 6 trials. At a pace of
  360 times set by the operator, the evening bank of the recorded day
  flew at 60 to 130 times with no message refused and no bag lost.
- **Each missing bag file went to the dead letter queue.** jetway's
  gateway has the codec for a bag office's files and did not use it. A
  carrier's log had an error for each bag that was left behind: 11,900
  in 1 evening. The gateway now files them (jetway v0.1.117).
- **A ticket list with a long name was refused.** jetway folds a long
  name item onto 2 lines, and its parser for the ticket list and the
  final sales message did not read the fold. Its paginator could also
  end a part between the 2 lines. Both are fixed (jetway v0.1.117 and
  v0.1.118).
- **An event's answer counted carriers that the world does not fly.**
  The recorded schedule has every carrier of the day, and a world flies
  some of them. Weather at ORD answered "114 flights changed across 9
  carriers" in a world of 5. The answer now counts the world's own.
- **A test of cancellations counted too soon.** It counted an
  announcement when the announcement began. On the test runner, 2 of 209
  cancelled flights were not yet closed for sale at the count. The test
  now waits for the count to hold.
- **Only the bookings that a distribution system held were moved off a
  cancelled flight.** The day's fill writes its bookings to the carrier's
  own book, and nothing moved those: on a filled day a cancelled flight
  kept nearly all its passengers and its sold count. The owner asked for
  this on 23 December 2026. The carrier's own reservation system now
  moves them when the airport hears of the cancellation, with jetway's
  `irops.Reaccommodate`. A test cancels the 6 fullest flights of a
  carrier in the compiled world of 4, at 85 % full. Of the 1,175
  passengers in the carrier's book, 517 went to another flight of the
  pair the same day, 237 over a connection the same day, 419 to the
  next day, and 2 were left. Each cancelled flight counts as sold the
  passengers who are left on it and no more.
  [run-a-carrier.md](run-a-carrier.md) has the order and the policy.
- **A passenger who was to connect was moved 1 leg at a time.** The
  cancelled leg went to the next flight of its pair, and the leg onward
  stayed, also when the passenger could no longer reach it. A passenger
  is now moved for the rest of the trip, over a connection when no
  flight of the pair has room, and the leg onward that the new way does
  not use is cancelled. The distribution systems' engines use the same
  ways.
- **A flight tomorrow took every passenger.** Tomorrow's bookings are
  written at midnight, so every flight tomorrow was empty to a passenger
  who was moved today. A flight tomorrow now has the seats that the same
  flight had empty at midnight today.
- **A passenger whom a distribution system moved stayed counted on the
  cancelled flight at the airline.** The system asked the carrier for
  the new leg with its own locator and not the carrier's. The carrier
  opened a second record for the leg. The cancellation of the old leg
  named the second record, the carrier logged an unknown segment, and
  the seat on the cancelled flight stayed sold. With that fixed, a
  carrier that speaks EDIFACT answered the request for the new leg with
  NO for the old one, and the system read the held seat as refused. Both
  are fixed in jetway (the version of the merge), each with a test in
  both dialects.
- **A world of some of a schedule's carriers asked the others for
  seats.** A recorded schedule has the flights of every carrier of the
  day, and a world flies some of them. A distribution system of a world
  of 2 carriers logged that it had no link to UA or to YV. The ways for
  a passenger now have the flights of the world's own carriers only.

- **A cancelled flight's later legs flew.** The plan passed a late
  aircraft's delay down its legs, and after a cancelled leg it started
  again from nothing: the next leg left on time from an airport where
  the aircraft was not. A cancelled flight's aircraft now stays where it
  is. A leg that it cannot reach is cancelled for `no aircraft`, and so
  is each leg after it until the aircraft's legs come back to where it
  is. The record of a recorded day is trusted: only a cancellation that
  is added to the day leaves an aircraft behind. [noc.md](noc.md) has
  the rules.
- **A flight had a crew and no aircraft, and flew.** It is the item
  above, seen from the crew's side. A crew now stays with its leg that
  did not fly, too. A leg whose crew is at another airport needs a whole
  crew of reserves at its station.
- **Standby crews changed other crews.** When standby crews came in, the
  plan gave back every crew of each line that it worked again and asked
  the roster for crews afresh. The roster gives each position to the
  next member in turn, so the second asking named other people, for the
  duties that had flown too. A duty now keeps the crew that the roster
  named for it. The reserves that the plan called for legs still to
  come go back on call, and are called again where they are needed.
- **A sick call at midday changed flights that had flown.** A sick-out
  added to a day drew every crew member again, the ones in the air too,
  and the plan then staffed each line again from its first leg. A flight
  that had landed could become cancelled. Only a member who has not
  reported can now call in sick, and the plan works only the legs whose
  time of departure is still to come. A cancellation that the world has
  heard stays, and a flight that has left keeps its fate.
- **A reserve crew's 90 minutes delayed 1 leg.** The plan worked the
  aircraft down its legs first and the crews after. The legs after a
  callout kept their times, and could leave before their aircraft
  landed. The plan now works a line in 1 pass, and a leg waits for an
  aircraft that a reserve brought in late.
- **A seat's late answer brought a cancelled flight back.** A seat
  answers a crew decision in real time. At a fast pace the cancellation
  had been announced before the answer came, and the answer still gave
  the flight a standby crew: with its passengers moved and its flight
  plan withdrawn. A cancellation that the world has heard is now final.
- **A line that was worked again changed with nothing changed.** A
  flight that leaves late makes up some minutes in the air. The plan
  lost those minutes when it worked a line again, and the legs after it
  left later. On the compiled sky, working every line again changed
  4,945 flights of 103,688. A test now works every line of a compiled
  world again at 5 times of the day, and nothing changes.
- **The operations centre thinned a schedule and stranded it.** It
  cancelled an arrival into the weather and the same aircraft's next
  departure out. The aircraft stayed at the airport where the arrival
  began, and every later leg of its day needed it somewhere else. It
  now cancels round trips that leave each aircraft where its next leg
  begins.
- **Nothing could move an aircraft or a crew.** The world had no tail
  swap, no ferry flight and no way to get a reserve to a station that is
  no crew base. A seat now has the levers `swap`, `ferry` and
  `position`, a list of where each aircraft is, and a decision when legs
  have no aircraft.
- **A traveller who was not sold a trip over 2 flights bought the first
  flight alone.** A fifth of a flight's travellers go on over a second
  flight. One whom the carrier turned away, or who would not pay the
  through fare, then bought half the trip. Such a traveller now tries
  up to 3 other onward flights and then does not travel. Found on 23
  December 2026, when the network programme was measured: turning a
  connecting traveller away cost the carrier only the second leg.
- **A flight drew more travellers when fewer came to it from other
  flights.** The pool of a flight was sized by the seats that
  connecting passengers had not yet taken. A carrier that sold fewer
  connections was given other travellers in their place, and the 2 arms
  of a trial did not meet the same travellers. That showed 2.8 % more
  fares for the network programme, and the true figure at that point
  was a loss. The pool is now sized by the travellers who ask to
  connect, sold or not.
- **A trip that few travellers look at was forecast at several times
  its demand.** A time frame in which nobody looked at a trip was read
  as not observed, and a departure in which nobody looked was not
  counted. The records of trips over 2 flights forecast 2.4 times what
  they booked. Both are now counted as no demand (jetway's `Complete`).
- **The model's tool for a trial dropped an empty plan.** `{}` is the
  plan that sets nothing, and a trial against it was run against the
  plan in force. A test of the tool found it before any model did.

- **A list that the world had was not served.** The world's server asks
  the lobby's cache, and the cache asks the world. The cache had no
  method for the list of aircraft, and none for the list of a cancelled
  flight's passengers: each answered 404 in a running world, and 200 in
  the tests, which asked the world itself. A live world found both. A
  test now holds the cache to every method that the world answers.
- **The test of an oversold flight failed 1 run in some tens.** A
  booking is confirmed at the distribution system on free sale before
  the carrier has counted it. The test sent a name list, or closed a
  door, as soon as the distribution system had the bookings. On a busy
  machine the carrier's count was short at that moment. The test now
  waits for the carrier's own book at each of its 3 steps.
- **A test of a filled day read a count while passengers moved.** It
  cancelled 6 flights at once and read each flight's bookings as it
  went. A pass that was still running moved 3 passengers onto a flight
  after its count was read. The test now ends each pass before it
  reads the next count.

- **2 joined worlds did not learn each other's flights.** A world that
  joins another reads the other's schedule once. When that fetch
  failed, the world knew the other's carriers and none of their
  flights, and nothing asked again. The test runner found it on the
  day the tests of the booking windows became 3 times as long and ran
  beside the simulator's. A world now asks 3 times, and an answer that
  is not a schedule is an error. The simulator's tests have the test
  runner to themselves.

- **A carrier that nobody ran cancelled every leg that its aircraft
  could not reach.** The levers to swap, ferry and position were for a
  seat, and the autopilot had none of them. The operations desk now
  recovers a line by itself: it tries each way that a seat has and
  keeps the one that leaves the fewest flights cancelled. On the
  compiled sky it gives 118 of 216 such legs an aircraft, and the day's
  cancellations fall from 642 to 463.
- **In a world with no roster, a reserve kept its 90 minutes for
  ever.** The plan called a reserve at the hub for a crew that would
  time out. When the day changed and the crew no longer timed out, the
  plan kept the reserve and its 90 minutes. A reserve is now the plan's
  to take back, unless a seat called it by hand.
- **A cancelled flight kept its fares.** The scorecard refunded a flat
  25 % of the fares of every cancelled flight, whatever became of its
  passengers. A carrier now has the list of what became of the
  passengers in its own book, and the scorecard charges by that list. A
  passenger who is left with no seat has the fare back in full. A
  passenger on the carrier's own flight costs no refund. The flat 25 %
  stays for a booking that a distribution system holds, and for a
  carrier that has no list. The fares of the day were still counted from
  00:00: the last item of this list is the fix.
- **Reprotection onto another carrier moved no money.** A carrier that
  put its passengers on another carrier's flight paid nothing for the
  seats. The scorecard now has the line `seats on other carriers`. It
  is the passengers' share of the cancelled leg's fares, less the
  service charge between the 2 carriers, which is the world's rule for
  a coupon that another carrier flies. The carrier that cancelled the
  flight is charged. The carrier that flies the passengers is not paid
  yet: see "Open: money".
- **The board counted the passengers whom the carrier had moved.** The
  board's count for a flight is the larger of the inventory's count and
  the ledger's. The inventory gives up the seat of a passenger who is
  moved off a cancelled flight, and the ledger keeps the count that was
  sold. The board showed a cancelled flight with every passenger still
  on it. For a flight whose cancellation is announced, the board now has
  the inventory's count alone. The scorecard owed the passengers of a
  cancelled flight by the larger count. Where the ledger had fewer
  passengers than the flight held, the scorecard lost each passenger
  who was moved. Its count is now no lower than the passengers that
  the carrier's list has for the flight.
- **A passenger whom the carrier moved kept the old ticket.** The
  carrier's own system did not reissue the ticket of a passenger that
  it moved, and the ticket's coupon named the cancelled flight. A
  distribution system reissued the tickets of the passengers that it
  moved. The carrier's own system now does the same. It marks the open
  coupons of the old ticket exchanged, and it issues each passenger a
  ticket for the flights now held. The world counts the reissue with
  those of the distribution systems. A seat that another carrier gives
  is then a coupon in the interline billing. The agency that sold the
  booking is still told nothing: see "Open: passengers and bags".
- **Every aircraft began each day where the schedule has it.** An
  aircraft that a cancellation left at Los Angeles flew from Chicago the
  next morning. The plan now begins each day with the aircraft where the
  day before left them. A line is flown from the airport where its
  aircraft is, and the legs before that airport have no aircraft. The
  rules that this needed are in [noc.md](noc.md), "A new day". A crew
  reports where the night left its aircraft. The desk sends an aircraft
  home in the day, and has the night for the rest.
- **A world that was flown for 2 weeks lost more flights to crew each
  day.** The roster sized a pool by its duties. The line holders of
  long duties then had up to 180 block hours in 28 days, where the limit
  is 100. The world flew 8 days on the past that the roster began with.
  Its crew cancellations were then 294 at the start of the eighth day
  and 1,002 at the start of the fourteenth, of 103,688 flights. A pool
  of pilots is now also sized by its block hours, at 70 hours a line
  holder in 28 days. The crew cancellations of 14 days are between 279
  and 368 at the start of each day.
- **The crew desk cancelled a flight that a positioned reserve could
  fly.** A carrier that nobody ran cancelled each flight whose crew
  called in sick away from a crew base. Its desk now positions a reserve
  when the flight then leaves no more than 3 hours late. On the first
  day of the compiled sky it positions 61 crews.
- **A ferry needed a crew at the aircraft.** An aircraft with no crew
  did not move, and an aircraft whose captain was sick did not either.
  Reserve pilots now fly such a ferry: at a crew base after a callout,
  from a crew base on one of the carrier's flights, or in the morning
  for an aircraft that stood for the night. A long ferry has relief
  pilots.
- **A synthetic world's day began at the hour at which it was
  started.** The day of a compiled world is 30 days from now, and it
  kept the time of day of the process. The plan counts each flight's
  minutes from the day, and a crew's limits follow the hour of its
  report. A world that was started at 15:00 held a 06:00 duty to the
  limits of a 21:00 one, and no 2 runs cancelled the same flights. The
  day now begins at 00:00.
- **A recount of the ledger lost a few bookings of the fill.** After a
  restart on a database the ledger counts the books record by record.
  It took a record that was made in the 2 minutes around its own start
  for a sale in the making, and left the carrier's copy out when a
  distribution system had sold it. The fill gives its bookings times of
  creation on the days before the flight, and a few fall in those 2
  minutes. On 24 December 2026 a count lost 3 tickets of 103,000 at
  01:05 UTC and 1 at 01:17. The count now leaves the carrier's copy out
  only when the distribution system has the sale priced in its own
  book. The defect showed when the day of a synthetic world began at
  midnight: before that, no booking of the fill had the time of day of
  the count.
- **The desk's recovery counted flights and not passengers.** A swap
  that flew a flight of 250 passengers and left one of 40 was no better
  to the desk than the day as it was, and the desk did not make it. The
  desk now keeps the way that leaves the fewest passengers on cancelled
  flights, then the fewest flights, then the least delay for the
  passengers, then the fewest minutes of ferry flight.
- **A regional carrier was an airline of its own.** The recorded day
  has 7,157 flights that a major carrier sold and a regional carrier
  flew. The world ran each regional carrier with its own fares, revenue
  management and operations centre. The major carrier sold a share of
  the seats as codeshares. A world of 5 carriers had SkyWest as an
  airline. United had none of the 951 flights that 4 other regional
  carriers flew for it. `-regionals mainline` now puts each such
  aircraft under the carrier that sells its flights. The regional
  carrier supplies the aircraft, the crews from its own roster, and the
  callsign. The scorecard charges the seller the fuel, the airports and
  the airspace, and a fee: the regional carrier's crews, maintenance
  and aircraft with an operating margin of 10 %. The reports of
  [SkyWest for 2023](https://www.sec.gov/Archives/edgar/data/793733/000155837024001237/skyw-20231231x10k.htm)
  and of Republic for
  [2012](https://www.sec.gov/Archives/edgar/data/0001159154/000115915413000018/rjet12311210k.htm)
  and
  [2015](https://www.sec.gov/Archives/edgar/data/0001159154/000115915416000178/rjet12311510k.htm)
  say which costs the major carrier pays. The margin is that of
  ExpressJet's agreement with Continental, from its
  [report for 2003](https://www.sec.gov/Archives/edgar/data/0001144331/000114433104000017/xjt10k123103.pdf).
  The option is off unless it is set.
- **A restart forgot the day.** The saved state had the calendar, the
  fares and the plans of the revenue desks. A world that started again
  built the day's plan from the schedule. Each cancellation, swap, ferry
  and positioned crew of the day was gone. Each aircraft was where the
  schedule has it, the crews' records began again at day 0, and the
  cancellations that were announced were forgotten. The world now keeps
  the day in 2 files beside the state file. The first has the plan, the
  crews of the day, and what the world has announced and asked. The
  second has each crew member's record of the last 28 days. A world that
  starts again continues its day at the minute that its clock has. When
  the clock has passed midnight, the crews' records take the saved day,
  and the new day begins with each aircraft where that day left it. A
  world that starts on a changed schedule keeps the records and the
  places of the aircraft. On the whole sky with the cabins the first file is
  7.5 MB and the second 60.1 MB. The rules and the figures are in
  [noc.md](noc.md), "A world that stops and starts again".
- **The pages did not show what the day now does.** No page listed the
  aircraft, and the departures board had no aircraft, type or regional
  operator. The fuel, the fleet, the cash, the orders, a turnaround, the
  projection of a new service and a crew member's record had routes and
  no page. The count of reissued tickets was shown nowhere. The revenue
  desk did not show the bookings that were cancelled before the day, or
  the travellers who were turned away and took another departure. The
  form of the plan lever put the plan in capital letters: the world
  refused a plan with `true` or `false` in it, and each other plan had
  its name changed. The operations centre now lists each aircraft, and
  the airline's page has the rest. A test gives the
  script of each page to `node --check`.
- **A model's view of the day left out the cancellations.** The
  `carrier_state` tool shows 40 of the flights that the day has touched.
  It kept the last 40 by time. On a day with 369 delays of 15 minutes or
  more at United, the day's 4 cancellations were not in the list. It
  also counted each flight with a legal crew as touched, and it left out
  no flight that had landed. The list now has the cancellations first,
  then the crews that timed out, then slots and retimes, then the delays
  that leave soonest. The `economy` tool gave dollars with no unit,
  where each other tool gives cents. It now says its unit.
- **Network planning in a seat's hands was never asked.** The
  department's text promised a question when a rival entered a route
  from the hub. The autopilot stopped for a seat that took the
  department, and the world asked nothing. The seat is now asked once
  for each of a rival's services, with the number of flights that the
  autopilot would order.
- **The question about a wait said that it closed later than it did.**
  The question closes 48 minutes before the departure. Its deadline was
  the seat's window: 45 seconds, where the question closes after 27 at
  60 times real time. A question now carries the time that its asker gives. No text
  said the size of the question. It is the flight's delay and the
  longest wait on offer: a seat that asked from 90 minutes of delay did
  not get it.
- **A stopped world wrote its state again.** A change to the state is
  written half a second later, and a stop did not wait for that write. A
  world that started again from the same file could have its state
  written over by the world that had stopped. The files of the day made
  the fault visible: 2 tests failed when the directory of a test got a
  file while the test removed it. A stop now writes the state that waits
  and then writes no more. Another test reads the state back on a world
  that runs, which put the day back a second time and started a second
  keeper of the day's files. The race detector found it. A world now
  puts its day back once.
- **A day's revenue was counted before its flights flew.** The scorecard
  had the fares of every booking for the day from 00:00, and the costs
  of the flights flown so far. Early in the day nearly all the revenue
  read as profit: at 01:00 on the recorded day United had a margin of
  90 %. A fare is now revenue when its flight leaves, as an airline
  counts it: United's
  [annual report for 2022](https://www.sec.gov/Archives/edgar/data/100517/000010051723000048/ual-20221231.htm)
  says that passenger revenue is recognised when the transportation is
  provided, and that the cost of selling a ticket is held and counted as
  distribution expense at the time of travel. The scorecard does the
  same with the costs of selling, with what the carrier kept on its
  partners' coupons, and with a joint venture's pool: each is counted in
  the share of the day's fares that is revenue so far. The fares sold
  for the flights that are still to leave are shown apart. The fares of
  a cancelled flight are counted when it is cancelled, with the refunds
  that are their cost. A day's totals at its end are as they were.
- **An aircraft had no maintenance life.** Each aircraft flew its line
  each day, and no rule sent it to a place where mechanics are. Each
  aircraft now flies 4 days between 2 routine checks, and has its check
  when it stands 6 hours at a maintenance station of its carrier. An
  aircraft over its limit does not fly. The desk swaps an aircraft that
  is due with one whose day ends at a station, and a seat that has taken
  maintenance control is asked. See [the checks](noc.md#the-checks).
- **Each flight had the same taxi time.** A flight was 15 minutes from
  its gate to its calculated take-off time at each airport, and no
  departure waited for a runway. An airport now has its published taxi
  times, and its departures take the runway in turn: see "The airports"
  in [noc.md](noc.md). A flight that waits longer than its schedule has
  lands later, and the tower holds a departure at its gate when the
  queue is longer than 60 minutes.
- **Each arrival had a gate at once.** A carrier had no count of gates
  at an airport, and a late departure held no gate that an arrival
  needed. A carrier now has a count of gates from its schedule, and an
  arrival waits for one: see "The gates" in [noc.md](noc.md).
- **No aircraft was de-iced.** Snow cut the rate of a runway and nothing
  else. A departure in snow or freezing rain is now de-iced at a pad
  with a rate, and is de-iced again after its holdover time: see
  "De-icing" in [noc.md](noc.md).
- **The world's own weather brought no snow.** The world had no
  temperature, and a day had de-icing only when somebody added snow to
  it. An airport now has the mean temperature of each month, from
  GHCN-M of NOAA, and a weather system that the world draws brings snow
  to the airports under it that are cold enough on the day. 474 of the
  2,949 airports have no station within 150 km and no snow from a drawn
  system. See "De-icing" in [noc.md](noc.md).
- **A de-icing cost no money.** It cost minutes only. The scorecard now
  has the line `de-icing`: $2,500, $5,000 or $10,000 for each de-icing,
  by the seats of the aircraft. The operations centre's projection
  counts it.
- **A gate had no size.** A wide-body aircraft took any gate of its
  carrier. A carrier's gates are now counted for 2 sizes, and a
  wide-body aircraft takes a wide-body gate only.
- **A remote stand cost no minutes, and nobody was asked.** An arrival
  that the desk sent to a remote stand after 60 minutes was 60 minutes
  late. A bus now takes 15 minutes from the stand to the terminal. A
  seat that runs operations is asked about each arrival that would wait
  more than 15 minutes. It can have the arrival go to a remote stand at
  once, or have a tug take an aircraft off a gate for it.
- **A carrier had no choice in the snow.** The tower de-iced a departure
  again when its holdover time passed in the queue for the runway. A
  carrier can now hold its departures at the gate before a de-icing,
  with the lever `deice`.
- **No airport was closed at night.** A flight that was hours late left
  Santa Ana or landed at Frankfurt at any time. 15 airports now have
  their published night rule, and the operations desk holds or cancels
  a flight that the day pushes into the hours: see "Night rules" in
  [noc.md](noc.md).
- **A crew followed its aircraft.** Each duty was consecutive legs of 1
  aircraft, and a late crew made only its own aircraft late. An airline
  plans its crews apart from its aircraft, and a crew that changes
  aircraft takes a delay from one aircraft to another. 2 crews now
  change aircraft with each other at a station where both aircraft are
  on the ground together. The leg that a crew goes to waits for it,
  takes a reserve, or has no crew. On the compiled sky the crew changes
  aircraft in 27.5 per cent of the connections of the duties. See "Crews
  that change aircraft" in [noc.md](noc.md), with the figures of 14 days
  before and with the change.
- **A flight could be cancelled at its airport and fly in the plan.**
  The world announced a cancellation with its messages first, and told
  the plan last. In that time the work of a desk could give the flight
  its aircraft or its crew back, and the plan then flew a flight that
  distribution and the airport had as cancelled. It was seen 1 time, in a
  run of the tests on a machine under load. The world now tells the plan
  before the first message, and the plan keeps a cancellation that the
  world announces.
- **The desk's recovery did not see the other line of a crew.** The
  desk counted the flights cancelled on the lines that it worked. With
  crews that change aircraft, a swap that got those lines back could
  take the crew from a leg of another line, and the desk did not count
  that leg. On a world of the recorded day on 24 December 2026 it
  called a swap a recovery with 1 flight cancelled where 6 were, and
  the swap left 4 flights of another aircraft with no crew or no
  aircraft. The desk now counts each leg of another line that a way
  changes, before and after.
- **The roster cut its own duties.** The roster was sized from a cut of
  each aircraft's day that it made itself, by the plan's rule. It is now
  sized from the duties that the plan cuts (`dayplan.Duties`).
- **The desk did not move a crew in the day.** A leg whose crew did not
  come from the other aircraft, or was more than 90 minutes late, had a
  reserve, a wait or a cancellation. The crew that had come in on the
  leg's aircraft sat at the station, because its own next aircraft was
  absent or late. The desk now has each of the 2 crews keep its
  aircraft, where the crew at the station can fly the leg within its
  limits. See "The crew that keeps its aircraft" in [noc.md](noc.md),
  with the figures of 14 days.
- **The airports worked a flight once.** The airports work the flights
  in the order of time, and a change passed only to later flights. A
  crew that keeps its aircraft gives a leg an earlier time than the
  flight that changed it. When a new wait at a runway does that, the
  airports begin again from the day as it stands.

- **A flight that landed at another airport let its passengers go
  there.** The world sent the diversion message and had the aircraft at
  that airport. The passengers were taken as at their own airport at the
  flight's time, and the scorecard had no cost. The list of aircraft had
  the aircraft at the flight's own airport, so the desk did not send it
  home. The passengers now go on by road or on a flight, with a cost for
  each on the scorecard: see "The passengers of a flight that lands at
  another airport" in [noc.md](noc.md). The list has the aircraft where
  it landed.
- **A cancelled flight could not be put back.** No lever reinstated a
  flight. On 24 December 2026 a seat cancelled a flight of 288
  passengers whose aircraft was serviceable. The desk found no aircraft
  for the 3 later legs of the line, and then flew the aircraft empty
  over the same 2 airports at the time of the cancelled flight. The
  `reinstate` lever now puts a flight back, and undoes each thing that
  the cancellation did: see
  [a cancelled flight that is put back](run-a-carrier.md#a-cancelled-flight-that-is-put-back).

- **No door lifted a coupon.** Each coupon of a ticket was open from
  the sale to the end of the day. A refund or an exchange takes an open
  coupon. On 24 December 2026 a refund of a cancelled leg also paid back
  a leg that the passenger had flown, and the reissue of a moved
  passenger's ticket gave the new ticket an open coupon for the flown
  leg. The carrier's departure control now changes the coupons at
  check-in, at the gate and at the door, and the 2 faults are fixed in
  jetway. See
  [the coupons at the airport](run-a-carrier.md#the-coupons-at-the-airport).
- **Interline billing billed every ticketed coupon**, flown or not. It
  now bills a coupon that the ticket has as flown. The carrier that
  flies the passenger tells the carrier that issued the ticket.
- **The airport had no ticket for a passenger of another carrier's
  ticket.** The name list left out each ticket that another carrier had
  advised over a teletype link. A passenger whom another carrier had
  moved to the flight was on the list with no ticket number. The list
  also gave each ticket as coupon 1, and gave a passenger whose ticket
  was reissued 2 numbers.
- **A carrier's message about a coupon was a sale.** The world counts a
  booking of a carrier's own book the first time that the carrier's
  system reports it. The fill counts its bookings with no report. The
  first report of such a booking was then a message of another carrier
  about a coupon, and the world counted the fare a second time. No such
  message was sent before 24 December 2026.
- **A world could send from a network node before the node had its
  link.** The boot waited until the switch had a link from the datalink
  provider, the air navigation services and the border agency. The
  switch has such a link when it has the node's hello, and the node has
  it a moment later. On 25 December 2026, on a machine with a load of
  150, the command centre sent an advisory in that moment and its own
  link refused it. The boot now waits for each node's own side too.
- **A carrier could send before its own link to the switch was up.**
  The same moment is there for a carrier's tenant, and the boot did not
  wait for the tenant's side. On 26 December 2026, on a machine with a
  load of 50, a carrier moved the passengers of a cancelled flight in
  that moment, and its link refused the message. Each tenant now says
  when its own side is up, on the plain link and on the airline
  transport, and the boot waits for each tenant that dials. A carrier
  that runs on its holder's own node is not waited for.
- **The simulator's tests under the race detector needed more memory
  than the test machine has.** 1 process ran them all. On 25 December
  2026 the machine stopped after 16 minutes with no failed test. On a
  laptop the process held 22.1 GB at the most, and 19.7 GB on the
  commit before the brands, the groups and the programmes. The tests
  now run in 3 parts, each in a process of its own on a machine of its
  own (`scripts/sim-shard.sh`), and a part held 9 to 10 GB. 2 tests
  that shopped 1,300 and 1,780 travellers on a live world took 155 and
  240 seconds under the race detector. They now shop 620 and 338, with
  the same checks.
- **The part 0 of the simulator's tests was stopped again for memory,
  and each landing dealt the tests to the parts again.** On 31 December
  2026 the test machine stopped the part 0 of 3 after 14 minutes with no
  failed test. On a laptop that part held 12.5 GB after 63 of its 146
  tests. A test was in the part of its place in the sorted list of the
  names, so 1 new test moved each test after it to another part, and the
  8 commits of that day put 3 tests that keep 3 to 5 GB each into 1
  part. A test is now in the part that the sum of its name gives, and
  stays there when another test is added. Each part prints the most
  memory that it held. The tests run in 12 parts: the heaviest part of 6
  held 15.7 GB, and the heaviest of 12 held 8.8 GB. Not fixed, and the
  cause: a world that a test stops stays in the memory of the process.
  The host gives each carrier's inventory to the process's registry of
  metrics, the registry keeps a function of the inventory and has no
  way to let it go, and the inventory holds its carrier and the world.
  10 small worlds that were booted and stopped were all still held.
  So a part holds the sum of its worlds, and 4 tests that held 4.6 GB
  in a process of their own were part of 11.8 GB in a part. The fix is
  in jetway's registry and is not in this version.
- **A test waited 5 seconds of the wall clock for a name list.**
  `listed` in the tests of a cancelled day sends the name list of a
  flight and waits for departure control to open the flight. On a
  machine with other work, under the race detector, the list took
  longer: on 31 December 2026
  `TestACancelledEarlyFlightDoesNotStopTheNextOne` failed 2 runs of 3.
  The wait is now 60 seconds and ends when the flight opens. The same
  5 seconds are in the world for a flight that is put back
  (`listWait`): that one is open.
- **The report of the invariants of a world that does not staff each of
  its carriers ended with no answer.** The report works the laws of a
  flight, an aircraft and a crew member for each carrier, and asks the
  workforce for the crews of the duties. The workforce keeps no roster
  for a carrier that the machine does not staff, and the new read of
  the crews did not pass such a carrier: the request ended with a
  closed connection. `skyd -carriers 12` on a world of 20 carriers is
  such a world, and it is the world of the release gate of the CI,
  which failed on 1 January 2027 on the commit that brought the laws
  into the report. The read passes a carrier with no roster
  (`TestTheCrewsOfTheDutiesPassACarrierThatIsNotStaffed`). The checks
  before a landing did not fly the world of the gate: they do now.
- **A world read its table of carriers while its boot wrote it.** The
  boot started 2 loops that read the world's tables on a timer, the
  lobby refresher each 10 seconds and the score sampler each 30, before
  it had put the carriers into the table. A boot that took longer than
  a timer had a loop read the table while the boot wrote it, and a
  world of 432 carriers boots for minutes. Go stops a program that it
  sees do that. The race detector found it on 1 January 2027 in a test
  whose boot took more than 30 seconds on a machine with other work.
  Each boot now starts the 2 loops when its tables are in place
  (`startReaders`). `TestTheReadersStartWhenTheTablesAreInPlace` holds
  it with timers of 1 millisecond.
- **The result of the tests turned with the calendar.** A world of a
  test that names no day flies the day 30 days after today, and much of
  a day is drawn from its date. On 1 January 2027 each run flew 31
  January, and `TestAFlightDelayedPastMidnightLeaves` and
  `TestAFlightLandsAfterMidnight` failed on each commit. The test's
  helper set the sum of a flight's delay and not the flight's own delay.
  On that date the day's draws made the plan work the flight's line in
  the hour that the test flew, and the plan worked the delay out again:
  120 minutes became 3. The helper now sets the flight's own delay. A
  sweep of the dates from 1 January to 14 February found 7 dates on
  which 1 of 6 tests of a day's turn fails
  (`TestACancellationEndsWithItsDay`,
  `TestAnAirportClosedOverMidnightCancelsTheNextDay`,
  `TestAClosuresCancellationsEndWithTheDay`,
  `TestTheDayHasALastWordOnItsCancellations` and the 2 above on 2 more
  dates). Those are open, and the other 321 dates are not swept. The
  tests of the CI now fly 1 named day, 15 July, so that a red run is a
  fault of its commit.
- **The schedule did not know the night rules.** The compiler planned
  flights into the hours in which an airport is closed, and up to the
  first minute of a ban. It now plans no take-off and no landing in the
  hours of a rule, or in the 60 minutes before a ban begins. A new
  service that a carrier orders is planned by the same rules.
  [noc.md](noc.md#the-schedule-and-the-night-rules) has the rules and
  the counts. The recorded day is not changed.
- **A flight back could leave after the day ended.** Since 18 November
  2026 the compiler plans a route out and back. The flight back left a
  turnaround after the flight out landed, also when that minute was
  after the day: 4,450 flights of a sky compiled on 25 December 2026
  had a departure at minute 1,440 or later. The day's loop works the
  minutes 0 to 1,440. It gave such a flight no name list, no check-in
  and no door, and flew it the next morning. The flight back now leaves
  at that minute of the day. Read in the code, and not shown on a
  running world.
- **Each flight flew each day, and each day had the same travellers.**
  A flight now has its days of the week. A world with a calendar flies a
  flight on its days, and the travellers of a date follow its day of the
  week and its month. A carrier keeps a record of a flight for the busy
  days and one for the quiet days. [business.md](business.md#the-calendar)
  has the factors and their sources.
- **Each aircraft of a fleet was in a line each day.** A compiled
  schedule now keeps spares and the aircraft of a heavy check out of the
  lines. The operations desk gives a spare to a flight whose aircraft
  goes technical. See [noc.md](noc.md#the-aircraft-out-of-the-lines).
- **A passenger who did not come kept the rest of the trip.** A no-show
  left each coupon open, and the passenger held the seats of the later
  flights of the booking. The carrier now cancels those flights and
  sells the seats again, as a carrier's tariff says, and the unused
  coupons are suspended or refunded by the fare's own rule. The `noshow`
  lever keeps the later flights where a carrier wants that. Fixed in
  jetway v0.1.129. See
  [a passenger who does not come](run-a-carrier.md#a-passenger-who-does-not-come).
- **A no-show on the first flight boarded the second.** The counter of
  each flight had its own draw of who comes. A party that stayed away
  from the first flight of its booking was at the counter of the second
  in 9 cases of 10. The counter of a later flight now reads the draw of
  the earlier flights of the booking.
- **A fare that can be refunded was kept from a no-show.** The carrier
  kept the fare of each passenger who did not come. A fare whose brand
  or class has a refund is now paid back, on the scorecard's line
  `refunds`.
- **The second of 2 passengers with 1 name in a booking had no ticket
  at the airport.** The name list gives each ticket with the name of its
  passenger, and departure control gave each ticket of a name to the
  first passenger of that name. The coupon of the second stayed open
  when the passenger flew. On 4 carriers of the compiled world that was
  447 of 190,583 passengers on board. The first line of a name is now
  the first passenger's and the second line the second's. Fixed in
  jetway v0.1.129.
- **A party that was checked in for its new flight and asked for the
  money back had no refund on its ticket.** The refund found a coupon
  that was checked in and left it. The scorecard counted the refund, and
  the passenger stayed on the airport's list and could fly. A carrier
  that writes its coupons at the door refunded the ticket, and the
  passenger stayed accepted too. The carrier now takes the party off the
  flight first, and the refund takes the open coupon. A party that has
  flown the new flight was counted as refunded, and now has no refund.
- **A codeshare sale of the day was not billed.** A distribution system
  tickets the booking at the marketing carrier, and the operating
  carrier was not advised of the ticket. It changed no coupon, and the
  billing had none that was flown. The marketing carrier now passes the
  ticket on to the operating carrier, and the word of the coupon goes
  back to the marketing carrier and on to the system. Of 40 such
  bookings on 2 carriers of the recorded day the billing had 0, and has
  the 30 that were flown. Fixed in jetway v0.1.129.
- **A coupon message came when the day's books were going.** The
  carrier that flies a coupon of another carrier's document tells that
  carrier at the door. A carrier that was recording such a message when
  the end of the day took its records could not record it. Its gateway
  logged "could not record a coupon status change", and the document
  kept the status before. The end of a day now waits until each such
  message of a node of the machine has its answer, for 30 seconds at the
  most, and then takes the books. See
  [the coupons at the airport](run-a-carrier.md#the-coupons-at-the-airport).
- **The coupons with a database were not measured.** A world with its
  books in Postgres writes its coupons at the door, and nobody had
  measured the other choice. A day of 1 carrier was flown with each
  choice on 25 December 2026. A write of a booking was a transaction of 4
  statements and 1 more for each event, and is 1 statement (jetway
  v0.1.129). The door stays the default: a write at each step added 79 %
  to the time of the ground timetable, and a write at the door 23 %. See
  [the coupons with the books in a database](run-a-carrier.md#the-coupons-with-the-books-in-a-database).

- **A carrier that speaks EDIFACT moved a booking that a distribution
  system holds.** The carrier's own system leaves a booking that came
  over a link to the distribution system, and read the record's channel
  for that. A record of an EDIFACT link has the system as its party and
  no channel. The carrier and the system both moved the passenger. On 26
  December 2026 the measure of the notices found it on Alaska Airlines
  and on Aegean Airlines: 1 cancelled flight of 209 seats had 208
  accounted for. The carrier now reads the party too.

- **A flight that was off was announced as a cancellation at midnight.**
  A flight that the schedule does not have on a day has the fate of a
  cancelled flight in the plan, so that nothing flies it. At the end of
  each day the loop announces each flight that the plan holds cancelled
  and that nobody was told of, and it announced each such flight. On 26
  December 2026, on a world of 4 countries, Lufthansa's tape had 24
  incidents "cancelled: not flown on a Tuesday" at 00:12, each with an
  ASM CNL to the distribution systems, a cancellation at departure
  control and a cancelled flight plan. The last call now has the
  flights of today, and the plan says that it holds no cancellation of
  a flight that is off, whoever asks. A test flies a world of 1,501
  flights, 220 of them off, through a midnight by the day's own loop.
- **A flight that was off was a flight of the day in 22 more places.**
  The schedule has the flights of each day of the week, and 59 places
  of the world read it. Each had to pass over a flight that was off,
  and these did not.
  - The airport took such a flight as the flight that a connecting
    party came in on, and counted the party as a missed connection with
    its compensation. It checked a passenger through to such a flight,
    and rushed the bags that a flight left behind on one. A flight that
    landed after midnight and is off on the day of its landing was a
    cancelled arrival: the plan of that day has it as off.
  - The next flight over a pair, which sets what a denied boarding or a
    missed connection costs, could be such a flight.
  - A joint venture shared its pool by seats that had such flights in
    them. The operations centre's model thinned them first, costed each
    as a cancelled flight in each play, and gave them the technical
    faults.
  - The revenue desk's lists, markets, trials and trips, the groups
    that ask for tomorrow, the distribution systems' list of other
    flights for tomorrow, the weather's count of arrivals, the
    turnaround view, the lobby and the front door had such flights.
  - The plan of a carrier's costs, the cash that its book opens with and
    the flights a day in a market had each flight of the week as a
    flight of each day.
  - The carrier's own system had the classes of such a flight open, and
    said so to the distribution systems. A request for a seat now gets
    `UN`, and the broadcast says that each class is closed.
  - The levers of revenue management, of the aircraft and the crews, of
    the passengers and of the slots were tried before the refusal. Each
    lever now refuses such a flight with its days.
  - A traveller could want a trip that only such flights make, and the
    way home of a round trip could be such a flight.

  The world's code now asks for the flights of today or for the
  timetable by name, and a carrier's systems get the calendar from the
  world and ask in the same way. A test in each of the 2 packages holds
  that only 1 file reads the schedule. See
  [noc.md](noc.md#the-days-of-the-week).
- **The steps of the evening before were of today's flight.** A flight
  that leaves before 0300 has its name list, its counter and its slot
  on the evening before. The loop decided by today's day of the week. A
  flight that flies today and is off tomorrow had a name list and an
  open check-in for a flight that does not fly, and nothing closed the
  airport's record. A flight that is off today and flies tomorrow had
  no name list and no counter. The steps before midnight are now of
  tomorrow's flight. A world that starts in the first hours of a day
  has in the air the flights that the schedule had the day before.
- **The plan counted the days by itself.** The plan took the date of
  the world's day at the start and moved it on at each midnight. A
  world that started again after a midnight that was not in its books
  flew 1 day of the week ahead of the date of its exports and its fares
  from then on, and the next start of that kind made it 2. A day that
  was saved with the calendar went back on a world with none, which
  then flew by the calendar with the option not set. The world now
  gives the plan the date of its day number at each midnight and at
  each start. A saved day continues in a world whose day has the same
  date, and the day is built from the schedule when it does not.
- **An aircraft that rested out of place was at home the next
  morning.** A day works the lines that have a leg on it. An aircraft
  whose line had no leg was not in the day's list of where each
  aircraft is left, and began the next day where its line begins. It
  now begins there where the day before began with it. The plan also
  worked a ferry for a leg that is off: it left after the aircraft's
  last leg, and the day left the aircraft at the other airport.
- **A world kept the books of another day of the week.** The books are
  of the date of the wire, which each day has. A world that found full
  books at its start kept them. With the calendar they are of 1 day of
  the week. The world now keeps them when it continues a saved day, and
  writes them again when it does not.
- **The changes of many classes did not reach the distribution
  systems.** A carrier tells the classes whose availability changed in
  messages of 96 classes. A Type B message holds 60 lines of 63
  characters. When 96 flights had a change each, the message had 192
  lines. When the whole ladder of a flight moved at once, the line of
  its 10 classes had 69 characters. Each such message was refused when
  it was made, and the carrier tried the same message again at each
  turn: the log said "availability changes partly undelivered" and no
  more. The work on the flight that is off found it, on a live world of
  20 carriers on 26 December 2026: at the midnight after a Tuesday, each
  class of each flight that had been off was open again, and easyJet's
  changes were refused at each turn for the rest of the run. A message
  now has 24 flights at the most and 8 classes of a flight, and the log
  says why a message was not sent. jetway's `avs.Build` puts the classes
  of a flight on 1 line of any length: that is not changed.
- **A closure from the globe did not use the dispatch release.** The
  globe's control for an airport (`/eye`, "close it") turned each
  aircraft that was in the air to the nearest airport of the world at
  once. That airport was any airport, with or without a flight of the
  schedule and of any size. The flight's departure control record was
  let go at its time, and nothing was said of its passengers. A closure
  that is added to the day (`/noc/inject`, kind `closure`) had each such
  flight hold on the fuel of its release, and then fly to the alternate
  of its release. The 2 ways gave 2 airports and 2 times for 1 closure.
  The globe's closure is now a closure with no end in the day's plan. A
  flight in the air to the airport holds on the fuel of its release. Its
  carrier sends the diversion message at the minute at which it leaves
  its hold for the alternate of its release, and the globe turns the
  aircraft when the message reaches it. The flight lands there, and its
  passengers are carried on as for each other diversion. When a person
  opens the airport, a flight that still holds lands at it, and the
  carrier's tape says so. The airport is no alternate of another flight
  while it is closed, on that day and on each day after it until a
  person opens it. A flight that holds, and whose alternate a person
  closes, goes to another airport. The test goes through the route that
  the globe calls. See "A destination that takes no landing" in
  [noc.md](noc.md#dispatch). Found on 26 December 2026, fixed on 27
  December 2026.
- **No test went from a release to the bags that a flight leaves.** A
  flight over a weight limit leaves cargo and then bags. The station
  leaves the last bag tags of the flight out of the report of the hold
  (`ReportBags`, in `internal/host/ground.go`). The count of the bags
  had tests, and the line that takes the tags out had none. A test now
  goes from the release of a flight that is 71 kg over its take-off
  weight, through check-in, the gate, the report of the hold and the
  door. The hold has each bag but the last 4, and the 4 bags go on the
  carrier's next flight to the same airport. The test found 1 fault. The
  message of a bag without its passenger goes to 2 desks of the
  carrier, and the station that expects the bag counted it 2 times. It
  now counts a bag 1 time, by its tag. The loadsheet has the fuel of the
  release and no cargo that was left.
- **The loadsheet weighed the bags that a flight left behind.** A flight
  over a weight limit leaves checked bags, and the hold does not report
  them. The loadsheet had them all the same: jetway's `pkg/dcs` weighed
  each checked bag of a passenger on board, also a bag that its own
  reconciliation listed as not loaded. The fault was the same for each
  bag that misses its flight. jetway v0.1.133 has
  `CloseOptions.HoldReported`. With it the caller says that the report
  of the hold is complete, and a bag of a passenger on board with no
  report is marked short-shipped and is not weighed. The carrier's
  system says so at the door when the sortation system has made its
  report and departure control has each tag of it
  (`holdReported` in `internal/host/ground.go`). When the report was
  lost on its way, the loadsheet weighs each checked bag: a report that
  is not complete must not make the aircraft lighter on paper. The test
  of the 4 bags now holds the loadsheet at the bags of the hold. A
  second test has the same flight with 110 seats sold: it leaves 1,471
  kg of bags, which is each bag of its passengers, and its loadsheet
  has no bag. Found and fixed on 27 December 2026.
- **The base fares had the taxes of the report's fare in them.** The
  Consumer Airfare Report is made from the Origin and Destination
  Survey, whose fare is the price of a ticket with its taxes. The tariff
  filed its base fares on the report's line and collected the taxes on
  top. A traveller paid 1.143 of the line, and 1.254 of it on a trip
  under 500 miles. The base fares are now the line less the taxes of a
  nonstop trip, and the calibration test holds the price with the taxes
  against the line in each of 5 bands of distance
  ([business.md](business.md#the-taxes-in-the-reports-fare), 27 December
  2026). With the lower fares the filled day of the test world is
  another day, and 2 tests of `internal/sim` read it wrong. Both are
  changed. The test of the revenue desk wanted the highest class at the
  cabin's hold. Its flight now has 168 bookings in 162 seats, so its
  hold on a class is 168 and its hold on the cabin 158. A class above a
  held class shows no less than it, and the cabin's limit stops each
  sale: the test now wants the larger of the 2, and no class open. The
  test of the 6 cancelled flights cancelled the 6 fullest flights. The
  fifth is now the flight back of the third, and the plan cancels it
  when the third leaves its aircraft where it is. The test now passes
  over a flight that the plan has cancelled.
- **The rate for staff and overheads was of 2019.** The fares are of
  2025 and 2026, and the table of Form 41 that sets the rate was of
  2019. The table stops at 2020. Its figures are now brought to 2025 by
  the carriers' own cost for a seat-mile without fuel: 1.262 times for a
  network carrier and 1.293 for a hybrid carrier.
- **A day paid 2 times for its events.** Form 41 has the work on
  defects, de-icing, delays and what the law owes a passenger in its
  total. The world charges each as a line of its own, and the rate for
  staff and overheads did not have them taken out. The rate now takes
  out what they cost each kind of carrier in a measured week of January
  2026: 0.36 cents for an equivalent seat-mile of a network carrier,
  0.42 of a hybrid carrier and 0.52 of an ultra-low-cost carrier
  ([business.md](business.md#staff-and-overheads-that-the-world-does-not-model)).
  The first figures were of 1 measured day, 0.42 and 0.33, and an
  ultra-low-cost carrier had none: it paid 2 times. With its figure
  Spirit has 5.2 points more margin in that week and Frontier 5.1. The
  version of the models is 4, so a saved rate is worked out again.
- **5 measures flew a world of seed 1 with the fuel of seed 0.** The
  measures of the brands, the groups, the programme, the cabins and the
  dispatch desk fly some of the carriers of a world file. The world
  that they built had no seed, and the price of fuel after 17 November
  2026 is drawn from the seed. On 26 January 2027 the reference price
  is $4.02 a gallon with seed 0 and $3.33 with seed 1. Found on 27
  December 2026 in the measure of a week of money, which had the same
  fault. The 5 measures now build their world as that measure does, with
  the seed, and a test holds it. Their days were not flown again, and
  each table says so.
- **A carrier's rate for staff and overheads was set 1 time for each
  world.** A world whose state file had a rate kept it, also when the
  models that the rate was worked out against had changed. A rate now
  has the version of the models. A state file whose rates are of another
  version gives none back, and each rate is worked out again from the
  plan of that start. A rate does not move inside a run.
- **Each carrier of the world had the cost table of the United
  States.** The fares of a region are a share of the fare line: 0.60 in
  Europe. The rate for staff and overheads brought each carrier's cost
  without fuel to the table of the carriers of the United States, whole.
  On a closed day of a European world each carrier lost 50 to 120 % of
  its revenue. A carrier now has a share of the table for its region and
  its kind, from the reports of Lufthansa Group, Air France-KLM, Copa,
  LATAM and Azul for 2025, of easyJet for the year to 30 September 2025
  and of Ryanair for the year to 31 March 2026
  ([business.md](business.md#carriers-outside-the-united-states)). The
  version of the models was then 3, so a saved rate was worked out
  again. The
  bridge of a carrier has the published figures of airlines of its
  region, and says that no figure was read where none was. In the
  measure of 4 carriers of Europe with the cabins and no fuel part,
  easyJet goes from -27.0 % to -4.9 % and Transavia France from -51.1 %
  to -25.6 %.
- **The margin of a peak day was held against an airline's year.** The
  docs gave the margins of the recorded day, which is the Wednesday
  before Thanksgiving, beside an airline's margin for a year. The docs
  now say that the day is a peak day, and the `finance` tool has a
  bridge of each line to the airlines' reports
  ([business.md](business.md#the-bridge-to-an-airline)). A week of
  January is measured ([business.md](business.md#a-week-of-money)): the
  best day of a week has 8 to 11 points more margin than the week.
- **An aircraft that stood a day lost its defects.** With the days of
  the week, 1,050 aircraft of the compiled sky have no leg on a Tuesday
  and a Saturday. The plan kept no state for such an aircraft. Its open
  defects were gone on the next morning: no station did the work, and
  the work had no cost. The defects that the night before closed were in
  no list on that day, and their cost was in no scorecard. Found on 27
  December 2026, when the 14 days were flown with the calendar and the
  defects together. An aircraft with no leg now has a stand of its own
  (`internal/dayplan/stand.go`). A station where it stands does the
  work, and at an airport that is no station the defects stay open. See
  "Defects and the minimum equipment list" in [noc.md](noc.md).
- **An aircraft that a swap left with no leg lost the defects of its
  day.** A swap can give each leg of an aircraft to another aircraft
  that has no leg for it. The plan made the state of an aircraft when a
  leg named it, and such an aircraft had none. The list of its defects
  stayed as it was before the swap. Its night began with the defects of
  the morning. A defect that the day found was gone on the next day. A
  defect that the day closed was closed again in the night, and its
  cost was counted 2 times. Found on 27 December 2026: 4 days with the
  calendar and the defects lost 1 defect of 15,587 in this way. A pass
  of the plan now has each aircraft of the lines that it works.
- **The fuel for the next leg followed the line, and not the
  aircraft.** The dispatch desk took the next leg of a flight from the
  line of the schedule. After a swap of the plan another aircraft flies
  the later legs of a line. A flight then carried fuel for a leg that
  its aircraft did not fly, and that leg had the fuel in the tanks of
  another aircraft. Found on 27 December 2026. The desk now takes the
  next leg that the aircraft of the flight flies. See "The baseline of
  14 days" in [noc.md](noc.md).
- **A name list with a long family at the end of a part was not
  sent.** A part of a name list took the first item that it looked at,
  however long. A family with ticket and frequent flyer numbers at the
  end of a part made a part of more than 60 lines, and the network
  refused the message: "the message must be split". The flight had no
  check-in and no door count. It was 1 flight of 12,365 on the
  recorded day of the money measure, American 2337 from Columbus with
  62 lines, and 1 flight of 1,532 on a day of 4 carriers. An item that
  does not fit a part now begins the next part (jetway v0.1.135). The
  recorded day was not flown again after the change.
- **A strategy for 1 cabin was not on the desk.** A carrier that set a
  strategy for the business cabin of a flight had it in its plan, and
  the airports and the booking windows followed it. The desk's list of
  strategies had it as "as the record sets", with the scope's name as
  "flight 167 from LHR@C", and the flight's page did not have it. The
  time frames of a cabin on that page were worked out with the flight's
  strategy and not the cabin's. The list, the flight's row and the
  flight's page now have the strategy of each cabin. Found on a live
  world of 6 carriers on 27 December 2026.
- **The lever said that overbooking began at once.** A strategy's
  protection and its lowest class reach the classes on sale at once.
  The bookings that a cabin may hold are set when its booking window
  is sold, so the overbooking and the overflow of a strategy begin at
  the next midnight. The answer of the `strategy` lever said "the
  day's selling follows it now" for each. It now says which part
  begins when. On the live world a main cabin of 234 seats kept its
  limit of 255 on the day that its carrier set no overbooking, and
  had 234 on the next day.
- **A world with a calendar lost its carriers' records when it started
  again.** A carrier keeps 2 records of each cabin and each trip, for
  a busy day and for a quiet day. The file of the records was written
  through the kind of day in force. With a kind in force no cabin's
  record was written, the head of the file still had their count, and
  the trips of 1 kind followed: a world that read the file took the
  trips for cabins. On the live world of 27 December 2026 a world
  that started again read 8,300 records and no cabin had learned: no
  cabin was overbooked, and 16 seats in front were sold before the day
  where 1,755 were. The world did not learn again, because it had
  records. The fault was there since the calendar. The file now has
  each record of each kind, and a file of the old form is not read:
  the world then learns again.
- **No tool named the flights whose passengers flew in another cabin.**
  The desk had the day's counts of the passengers moved up and down
  for want of a seat. A flight's row now has `cabin_moves`: how many,
  from which cabin to which, and whether the cabin had no seat or
  another aircraft has the flight.
- **The crews of an Airbus A321 with 230 seats were wide-body crews.**
  The roster took an aircraft of 230 seats or more for a wide-body. With
  the cabins an ultra-low-cost carrier has 230 seats on its A321, where
  each A321 had 220. The crews of 4,603 flights a day of 7 carriers were
  wide-body crews, and each of those carriers had 2 fleets of crews for
  1 family of aircraft. Found on 27 December 2026, when the 14 days were
  flown on the world with the cabins. The aircraft type now says the
  fleet of a crew, in the place where it says the size of a gate
  (`dayplan.GateSizeOf`). The ground staff of a delay has no type: its
  team is that of a wide-body from 250 seats.
- **The fuel for the next leg put a flight over its tanks by 1 to 4
  kg.** The dispatch desk loads fuel for the next leg in the room that
  the limits leave. It took each kilogram as the kilogram, the fuel that
  carries it and the contingency of that fuel. The contingency is weight
  at the landing too, and the desk left out the fuel that carries it. On
  a leg of 4 hours or more under the European scheme the release then
  had the flight over its tanks or its take-off weight. Found on 27
  December 2026: with the lighter cabins the tanks are the limit of an
  A321 that carries fuel for its next leg, and 14 flights of an A321 a
  day were over their tanks only by this fault. Before the cabins 4
  flights a day were. See "What a carrier sets" in [noc.md](noc.md).
- **With the books in a database, most bookings of a new day were
  missing after midnight.** The owner reported it on 30 December 2026.
  The end of a day retired the records of the flown date only. A record
  with a segment on a later date of the wire stayed: a passenger of a
  cancelled flight whom the carrier moved to the flight of the day
  after, and a return on another day. The world flies 1 date of the wire
  again and again, so such a record never came to its day. The new day's
  fill writes its bookings under the locators of the day before. It met
  the record of a passenger who was moved, the store refused the batch
  of 2,000 records with `store: duplicate`, and the carrier's fill ended
  there. The log had `filling the day failed`. On a world of 4 carriers
  and 1,501 flights the books had 44,285 seats after the first midnight,
  where the same fill writes 144,383 in memory: 740 flights had no
  booking. A world that started on a database with such records had the
  same fault on its first day. A book in memory gave up each record at
  midnight, and a book in a database did not. Each carrier's book now
  gives up each record at the end of a day and at the start of a world
  that writes its books again, in memory and in a database. A
  distribution system's book in a database goes whole too. The day's
  partitions are dropped first, and the store then reads only the
  records of other days (`PruneRecords` of jetway v0.1.136). The test
  runs on a database when `WHOLESKY_TEST_DSN` names one. The CI of this
  repository gives it none, and that half of the test is skipped there.
- **On a database server that keeps another time zone than UTC, each
  booking went to the default partition.** Found on 30 December 2026
  with a PostgreSQL server in Los Angeles. jetway made the partition of
  a day from bounds with no zone, and the server read them in its own:
  the partition of 29 January began at 08:00 UTC, and a record of 29
  January 00:00 UTC did not fit it. The log had `partition could not be
  created`, and the end of a day deleted the day's records row by row.
  jetway v0.1.136 makes a partition a day of UTC. A database in UTC had
  no fault.
- **2 swaps moved an aircraft with no leg.** The owner reported it on
  31 December 2026. An aircraft flew leg 1 of its line, a swap gave leg 2
  to another aircraft, and a second swap gave leg 3 back. The plan took
  the gap between leg 1 and leg 3 for a positioning flight that the
  schedule does not have, and had the aircraft at the origin of leg 3.
  The same happened when the desk's own recovery swapped 2 aircraft
  after a cancellation: of 300 sequences of commands on a world of 20
  flights, 26 had an aircraft at 2 airports after a cancellation. The
  plan now takes a gap of the schedule for a positioning only when the
  aircraft flew the leg before the gap (`internal/dayplan`, `workLeg` and
  the list of the aircraft).
- **A late flight that got another aircraft left in the past.** The
  owner reported it on 31 December 2026. A flight waited for a late
  aircraft, and a swap gave it an aircraft at the station. The plan had
  it leave at its own time, which was before the minute of the swap, and
  the world flew it with that time. A flight that has not left now leaves
  in the present minute at the earliest, and the minutes to
  the present are of its late aircraft.
- **A refused command said that a flight in the air can take off.** A
  refusal listed each move that the table of the flight has for its
  state. For a flight that had left, the answer of a retime ended with
  "It can: return to the gate, take off", and no command asks those. For
  an aircraft it ended with "It can: become unfit, take a leg". A reader
  takes each word after "It can" for the name of a command. Each move of
  a table now has the command by which a party asks it (`Move.By`), or
  none, and a refusal lists the commands: "It can: swap, ferry." A
  flight that has left has an empty list: "Nothing can be asked of it."
- **The reason of a leg with no crew became that of its aircraft with no
  news.** The plan expects to cancel a leg that it cannot crew, and works
  the leg again until the world hears. When a later leg of the aircraft
  had left, the pass asked for the aircraft first, and the reason of the
  leg changed from its crew to "no aircraft". The count of the legs that
  the crews cost the day went down by 1 each time. A leg that the plan
  could not crew now keeps that reason when its aircraft has gone on
  (`internal/dayplan`, `workLeg`). The reason of a leg with no aircraft
  still follows its aircraft: it says where the aircraft is.
- **The desk's tape had the state of an aircraft and what can be asked of
  it.** The ferry lever answers with the refusal of the aircraft's
  machine. The desk of the checks and the desk of the night wrote the
  whole refusal on the tape: "the ferry does not fly: aircraft N2 is on
  the ground, fit and cannot take a leg: no crew is with N2 at DEN. It
  can: become unfit, take a leg." The tape now has the need, "the ferry
  does not fly: no crew is with N2 at DEN", and the whole refusal is the
  answer of a command.
- **After a swap a flight left while its crew was in the air.** The
  owner reported it on 31 December 2026. The crews stay with their legs
  in a swap. The plan had a leg wait for its aircraft, and knew a change
  of aircraft only where the schedule had one. A leg whose crew comes off
  another aircraft now waits for the arrival and 40 minutes more, as for
  a change that the schedule has, and the desk's rule for a late crew
  holds: a reserve when the crew is more than 90 minutes late and one
  answers, and a cancellation when it is more than 180. A swap can now
  cost some minutes of delay. The desk of the checks kept no swap that
  cost delay, and with the new wait it let an aircraft come to its limit:
  on the fifth day of the test of that desk 2 flights were cancelled. The
  plan now keeps a swap that costs delay and cancels no flight on the
  last day of an aircraft, and waits for a day with no cost while the
  aircraft can wait (`RouteToCheck`).
- **A flight was put back with an aircraft and a crew that had left.**
  The owner reported it on 31 December 2026. A seat cancelled leg 2 of a
  line, leg 4 left with the aircraft and the crew, and the seat then put
  leg 2 back with a delay. The plan worked the legs in the order of the
  schedule and had the aircraft for leg 2 where leg 1 left it. 1 aircraft
  and 1 crew flew 2 legs at 1 time. The plan now refuses a leg whose
  aircraft or whose crew has gone on with a later leg. The reinstatement
  gives the refusal of the flight's machine, with "no aircraft: N1 left
  BOS at 1515 on UA4".
- **A defect delayed a flight that had left.** Found on 31 December 2026
  by the walk of the laws. The event `aog` of `/noc/inject` gave a flight
  150 minutes of delay, also a flight that was in the air or had landed:
  the flight left 2 times. The event is now refused for a flight that is
  not scheduled, with the refusal of the flight's machine.
- **A leg that the plan cancelled itself was taken for a leg that had
  left.** The owner reported 2 faces of it on 31 December 2026: the
  autopilot's trial swaps cancelled other late flights, and a flight was
  cancelled with "no aircraft: x is at y" when x had left y. A leg that
  the plan cancels for its aircraft goes back to its own delay. When that
  time had passed, the pass and the swap took the leg for one that had
  left. The pass kept its old reason, and a swap that was tried and taken
  back did not move the leg back. A cancelled leg has now not left,
  whatever its time (`away`, in `internal/dayplan`): the plan works it
  again until the world hears the cancellation, and its reason is of the
  day as it is.
- **A swap by the lever left legs with no aircraft.** The stream of the
  tools found it on 31 December 2026: `swap` by 2 flights answered done
  and 6 legs then had no aircraft. The lever now makes no swap that
  leaves a leg with no aircraft that had one. The answer is the refusal
  of the flight's machine, with the legs (`SwapCovered`).
- **A ferry to an airport that the world does not have was flown.** The
  stream of the tools found it on 31 December 2026: the aircraft was then
  at ZZZ. A ferry ends at an airport of the world.
- **A ferry by tail and destination did not serve its next leg.** The
  owner reported it on 31 December 2026. A ferry that named no flight was
  worked at the minute for which it was asked. A leg of its aircraft that
  left the destination before that minute stayed cancelled, with the
  aircraft on its way. Such a ferry is now for the first leg of its
  aircraft that has no aircraft at the destination, and the leg waits for
  it.
- **A ferry with reserve pilots left later each time the plan was made
  again.** The owner reported it on 31 December 2026. Each pass counted
  the 90 minutes of the callout from its own present. The minute of the
  callout now stands (`Ferry.CalledAt`).
- **Which of 2 ferries had the last reserve pilots was by chance.** The
  owner reported it on 31 December 2026. The pass worked the ferries
  that wait for a crew in the order of a Go map. The ferry that was asked
  for first now has the pilots first.
- **A ferry that had left was worked at the minute for which it was
  asked.** Found on 31 December 2026 by the walk of the laws. A ferry
  that left at 1229 was worked before a leg of its aircraft that left at
  1009: the plan had the aircraft back where that leg took it, and the
  leg that the ferry was for had no aircraft. A ferry that has left is
  now worked at the minute at which it left. A ferry for a flight that
  has left does not fly, and the lever refuses it.
- **A pilot who called in sick hours ahead made the flight 90 minutes
  late.** The owner reported it on 31 December 2026. The plan called the
  reserve at the time of the leg. A sick call that comes while the day
  runs now has its minute, and the callout counts from it: a call 90
  minutes or more before the leg costs nothing.
- **A leg was cancelled for crew while a ferry of its own aircraft had
  the reserve pilots.** Found on 31 December 2026 by the walk of the
  laws. The ferry kept the pilots that an earlier pass gave it, and then
  flew with the crew of the cancelled leg. The pilots of a ferry that has
  not left now go back on call before the legs of its line are worked.
- **A crew that came off a ferry was at another aircraft in no time,**
  and the pilots who ride a flight to a ferry were gone when the plan was
  made again after their report. Found on 31 December 2026 by the walk of
  the laws. A crew that comes off a ferry needs the 40 minutes of a
  connection to another aircraft, and pilots who were named before their
  report stay named.
- **Standby crews came with no end.** The stream of the tools found it on
  31 December 2026: `standby` 2 times brought 2 times the crews. A
  standby crew is members on a day off, and a base has only so many: the
  lever brings the crews that those members make, and then answers with
  the refusal of the crew member's machine.
- **A sick crew was a "duty limit",** and the position lever said that
  the leg's own crew could fly a leg that the plan had cancelled before
  it asked for a crew. Found on 31 December 2026. The 2 reasons say what
  is so.

- **The fares lever with 1 end of a market moved the fares of each
  market.** Fixed on 31 December 2026. The owner reported it. The lever
  read a market only when it had `from` and `to`. With 1 of the 2 it
  set the carrier's multiplier for each market and said "done". A
  multiplier under 0 restored each filing, 1,000 was taken as 10, and a
  market that the carrier does not fly had a multiplier filed that no
  fare read. The lever now refuses each of these, and the test has the
  fares of 3 markets before and after each call.
- **A lever read the fields that it knew and dropped the others.** Fixed
  on 31 December 2026. `fares` with a flight moved each market.
  `strategy` with `board` and no `flight` set the strategy of each
  flight. `authorize` with no `count` held the class at 0 bookings. A
  lever with a flight and no boarding point took the first leg of that
  number. A kind that is no lever was answered with "no departure from
  today". The seats' server now holds each lever to the table of the
  levers before the world has it (`internal/airline/check.go`). The
  tools sent no field whose value was 0, so a count of 0 and a count
  that was not given were 1 call: they now send each field as the model
  gave it.
- **A second answer to a decision stood.** Fixed on 31 December 2026. A
  holder who answered second, with another option, had "decided", and
  so had the first: the first answer was dropped. A decision now takes 1
  answer.
- **A seat did not hear what the world did with the choice of a
  decision.** Fixed on 31 December 2026 for a decision that the world
  asks with `AskThen`: the answer has the outcome, and the tape has it.
  The decisions of the simulator move to it lever by lever.
- **A request that was refused set a department to manual.** Fixed on 31
  December 2026. `manual` true with a size that the department does not
  take was refused after the department was manual. A size with `manual`
  false was dropped.
- **The lobby kept a seat that was released.** Fixed on 31 December
  2026. Each request wrote the seats into the rows that the world gives
  to each request, and sorted those rows in place. A seat that was
  released stayed in the lobby until the world made its rows again, and
  2 requests at 1 time wrote the same rows.
- **A read of a carrier that is not in the world answered an airline
  with nothing in it.** Fixed on 31 December 2026 for the state, the
  inbox and the tape: the status is 404. A carrier of `U2/../A5` in a
  tool read the state of A5, and an employee number of `../state` read
  the carrier's state as a crew member: the tools now refuse both.
- **A second `take_seat` in 1 session of the tools lost the first
  seat.** Fixed on 31 December 2026. The session kept the new token, and
  the first seat stayed held with no token to release it. A session now
  holds 1 seat or 1 role.
- **Levers and events took a number out of its range.** Fixed on 31
  December 2026. `standby` took a count of 0 as 1 and of 50 as 10. A
  hedge of -5 days ran 180. A surcharge of -5 took the surcharge off, an
  override of 100,000 was set to 1,000, and `webonly` with a count of 7
  and a channel was on for each channel. Weather with a factor of 5 had
  0.5, and an event that lasts -10 minutes lasted 180. Each is refused.
- **A carrier sold while its book was written, against a count of 0.**
  Fixed on 31 December 2026. The fill wrote the bookings of a day, and
  the inventory was counted from the book after it. Each request of
  those minutes was decided against a count that did not have the book,
  and the bookings of the fill came on top: on the first day a cabin of
  64 seats with 68 authorised had 73 sold. The groups of the first day
  asked before the count and were answered against a count of 0. A
  carrier now answers each request as unable while its book is written,
  at the start of the world, at midnight and at the start of its own
  day, and a partner that sells 1 of its flights refuses too. The count
  is made with the doors of the carrier held, so no request is decided
  between the read of the book and the last seat that is counted
  (`host.Tenant.BeginLoad`, `RebuildInventory`). The owner named the
  oversold first day and the seat that a count can lose.
- **A flight that 2 carriers sell had 2 counts.** Fixed on 31 December
  2026. The carrier that sold a partner's flight under its own number
  had the whole cabin of the flight in its own inventory, and the
  carrier that flies had the cabin again. Each sold to its own limit,
  and `/invariants.json` read both: in the world of Thanksgiving, with
  7,157 flights that 2 carriers sell, the report read 52,998 cabins
  with 2,392,268 seats, and the 20 seats that Delta sold on DL4869 were
  counted a second time in the 39 of Endeavor's 9E4869. A leg that the
  partner refused stayed confirmed in the seller's book. The seller now
  has no count for such a leg. It asks the carrier that flies, whose
  inventory decides, and it cancels the leg when that carrier does not
  confirm. The availability that it sends for its own number is the
  room of the partner's count. Law L14 in `/invariants.json` names a second count, a cabin
  sold over the most that it was authorised to hold, and a confirmed
  seat of the book that the count does not have
  ([laws-cabin.md](laws-cabin.md)). The owner named it.
- **Revenue management changed the cabins of a cancelled flight.**
  Fixed on 31 December 2026. The levers `class`, `authorize`, `capacity`
  and `lift` each answered "done" for a flight that was cancelled. Each
  is now a move of the cabin (`internal/laws/cabin.go`), and a cabin
  whose flight is cancelled or has left refuses it, with the state of
  the flight in the reason. A class that a seat had closed was open
  after its flight was cancelled and put back: the carrier now
  remembers the status, and the flight that is put back has its cabins
  as they were.
- **A class took a hold of 100,000 bookings.** Fixed on 31 December
  2026. `authorize` held a class of a cabin of 180 seats at any count.
  A class now holds no more than its cabin can be authorised to hold,
  which is the seats and a fifth of them, as the lever `capacity` had
  it. The fifth is the model's figure.
- **The lever of a class did not read the answer of the inventory.**
  Fixed on 31 December 2026. The lever `class` had a rule of its own
  for the words of a status. It now gives each word to the inventory of
  jetway, which refuses a word that is no reply code and no holding
  code, and the lever answers with that refusal. A status that confirms,
  such as KK, opens the class to the capacity of its cabin and not past
  it.
- **A world that was stopped stayed in the memory of its process.** The
  host published the gauges of each carrier's inventory in the metrics
  registry of the process, and the registry of jetway had no way to take
  a hook out. A hook holds the inventory, the inventory holds the tenant
  through its capacity, and the tenant holds the world. Each switch of a
  world left 2 more hooks, with its message log. A process that booted
  and stopped 10 worlds held 10 worlds. The tests of `internal/sim` boot
  about 400 worlds in 1 process: on 31 December 2026 the part of them
  that CI runs under the race detector held 12.5 GB after 63 tests, and
  the runner stopped it. Fixed on 31 December 2026 with jetway v0.1.144:
  `Registry.OnCollect` returns the function that takes a hook out, a
  node takes its hooks out when it closes, and a tenant takes its hook
  out when its context ends (`host.Tenant.Stop`).
  `TestAWorldThatIsStoppedIsLetGo` boots and stops a world 5 times and
  holds the process to none of the 5, by weak pointers.
- **7 tests of the turn of the day failed on some dates of the year.**
  Fixed on 31 December 2026. The tests of
  `internal/sim/midnight_test.go` and `cancel_day_test.go` took each
  day as it was drawn for its date. On a date with snow a flight was
  de-iced and left 10 minutes after the minute at which the test
  looked. On other dates the plan of a next day cancelled the test's
  flight for the weather of that day and a defect of its aircraft, or
  gave it another delay. A sweep of the dates of the year with the
  tests of 31 December 2026 had a failure on 41 of 358 dates, 25 of
  them in 1 test. With the fix each of the 366 dates has none. Each was a fault of a test, and none
  was a fault of the world. The tests now ask for a still world
  (`Options.Still`): no weather, no defect of an aircraft and no work
  of the airports, on the first day and on each next day, and they say
  each delay and each cancellation themselves. A world that a person
  runs does not set the option, and `skyd` has no flag for it. 1 more
  test chose its 3 flights in the order of a map and failed on 2 runs
  of 358: it now chooses the same 3 each time.
- **A calm plan drew weather on its next day.** Fixed on 31 December
  2026. A plan that was built with no weather (`Options.Calm` of
  `internal/dayplan`) did not keep that: the next day that it built,
  in the plan itself or as a plan of its own, drew its weather. A calm
  plan of 2 days now draws no weather on the second.
- **Tests of the turn by the local clock failed on some dates.** Fixed
  on 31 December 2026. `TestAFlightInTheAirWhenADayBegins` timed 2
  flights to the minute and took the day as drawn: it failed on 29 of
  the first 81 dates of the year, where a flight left late. That test
  and `TestAFlightJustAfterADayStartHasTheBookOfItsDay` counted a
  passenger who came to the airport with no booking, and looked for
  that passenger in the book: they now leave such a passenger out. The
  worlds of the files of
  the local clock are now still (`Options.Still`), and a still world
  has no delay of a flight's own: the plan keeps `Options.OnTime` as it
  keeps `Options.Calm`. The test of the defects of a carrier in the day
  before keeps its drawn day, because it needs the defects. With the
  fix, 20 of the 21 tests of those files hold on each of the 366 dates.
- **The economy of a world started on a date that no carrier of it
  had.** Fixed on 1 January 2027. The economy started on the date of
  the wire. A world whose only carrier begins its day 19 hours after
  00:00 UTC is in the date after, so its economy was 1 day old on the
  carrier's first day. On 13 January that carrier paid 3.7584 a gallon
  with its hedges where the same carrier at 00:00 UTC paid 3.7972, the
  fuel part of its fares was 10 dollars and not 11, and its flights had
  more travellers: the fill sold 104 seats and not 103. The cost of its
  hedges differed for the same cause, and the test excused it. The
  economy now starts on the earliest date that
  a carrier of the world has (`firstDate`), and the day of the economy
  of a carrier's operating day is counted from that date (`fuelDay`).
  The test has no excuse for the hedges. The upgrade that the gate of
  that world sold more had another cause, which is fixed too: the
  minute at which a booking is made, in an item below.
- **A page showed the result or the error of a command, and no more.**
  Fixed on 31 December 2026. The airline's page and the page of revenue
  management now show each move of a command that was done, the value
  before and after, and for a refusal of a machine the state of the
  thing and what can be asked of it. The answer to a decision showed
  nothing when the world took it: the page now shows it.
- **A lever of a class could answer "done" with no move.** Fixed on 31
  December 2026. A lever that names its class in the table of the levers
  and whose code told no move answers with `no move` and a note. A test
  holds each such lever to a move or a refusal on a world that runs.
- **Small faults of the tools.** Fixed on 31 December 2026. The same
  note 2 times was 2 lines of the tape: it is 1 line within 2 minutes. A
  projection dropped an event of a kind that is none. A surcharge had no
  most: it is 100,000 cents. `fuelfares` with a count and a status took
  the status and dropped the count. A lever for another carrier was
  answered with "seat is not held by this token": the tools now say
  which carrier the session holds. The brief of a seat says the form of
  a refusal.
- **A flight that was put back kept, in distribution, the time that it
  had when it was cancelled.** A distribution system's segment keeps its
  times through a cancellation. A flight that was told 13:30, cancelled
  and put back at its schedule flew at 12:00 in the plan and at 13:30 in
  each distribution system, until the carrier's next pass of a minute.
  Fixed on 31 December 2026: a cancellation and a reinstatement are
  tellings of the machine of docs/laws.md, and the reinstatement tells the
  time of now to each party that held a time.
- **The reaccommodate lever said that the passengers were tried again,
  whatever the pass then did.** The stream of the tools found it on 31
  December 2026. The lever put a pass on the desk's list and answered at
  once. Fixed on that day: with a flight, the lever waits for the pass, for
  10 seconds at the most. Its answer has each booking that went from left
  to moved as a move. A pass that moved nobody is the refusal of the
  machine of the passenger, with the passengers who are still left, and so
  is a pass over a flight that is not cancelled. A pass that is still at
  work after 10 seconds is an error that says so.
- **The reinstate lever answered in words of its own.** A flight that is
  scheduled has no move reinstate, and the lever said "is not cancelled".
  With 100,000 minutes it refused for a crew's duty. Fixed on 31 December
  2026: the lever asks the machine of the flight first, and the bound of a
  day, 1,439 minutes, is asked before the plan.
- **The carrier told each minute by which the plan moved a time.** The
  pass of 31 December 2026 that tells the parties of a flight a time that
  the plan moved sent 1 schedule message for each move. It now tells a
  change of status: 30 minutes or more from the time that the parties
  hold, which is the delay that 14 CFR 259.8 has as a change in the
  status of a flight. A command of a seat tells its time to the minute.
- **The position lever refused a flight that a reserve crew could fly.**
  The owner reported it on 31 December 2026. When the base of a duty had
  no legal member for 1 position, the plan cancelled each leg of the duty
  before it asked for a crew, and the roster replaced members of a crew
  only: a duty with no crew had none to replace. The answer was "the plan
  asks no positioned crew for the leg". A leg with a positioned crew now
  asks for it. The reserve of the base that the seat names takes each
  position that the duty's own base cannot fill, and free members of the
  own base take the others (`internal/dayplan`, `work` and `workLeg`;
  `internal/workforce`, `wholeCrew`).
- **A positioned crew went without a word.** The owner reported it on 31
  December 2026. When the flight that a positioned crew was to ride was
  cancelled, or the roster no longer gave the crew, the leg was cancelled
  for its crew again and nothing said what became of the positioned crew.
  The reason of the leg now says it: "and the reserve crew from ORD does
  not come", with the cause. The part that was still open, a positioned
  crew that has reported for its ride, was fixed on 1 January 2027: see
  "A positioned crew that was in the air lost its leg" in this list.
- **A ferry left legs with no aircraft and answered done.** The stream
  "tools" found it on 31 December 2026. The swap lever refused a swap that
  left a leg with no aircraft, and the ferry lever did not. A ferry can
  take an aircraft to a leg that then does not fly for its crew: the
  aircraft stays there, and its later legs have none. A ferry is now held
  to the rule of a swap (`dayplan.AddFerryCovered`), and the refusal is
  that of the aircraft's machine with the legs.
- **7 levers answered done and told no move.** The levers reinstate,
  swap, ferry, standby, position, reserves and ready are moves of a
  flight, an aircraft, a crew member or a slot. Each now names its class
  and tells the moves that it made. A swap that gives no flight another
  aircraft, and a ready message that improves no slot, are refusals.
- **On the recorded day an aircraft began its day where it would be 20
  hours later.** **reported.** The owner saw aircraft go from 1 city to
  another with no flight, on the day of 26 November 2025. The record is
  of a date by the clock of each airport: its flights leave from 0500
  UTC of the date to 1000 UTC of the next day. `CompileReplay` put each
  flight in the UTC day of the date, so a flight of the evening of the
  United States had a minute before the flights of its aircraft's
  morning. `world.LineLaws` (`internal/world/laws.go`) holds a manifest
  to laws L1 to L3 of `internal/laws`: it gives `laws.Lines` the legs of
  the manifest, and a law that is broken is a `laws.Violation`. An
  aircraft is in 1 place, it has its minimum turn between 2 legs, and no
  leg is shorter than its distance at 1,000 km/h, or 700 for a
  turboprop. In that day 3,557 of the 22,889 legs left an airport
  at which their aircraft was not and 374 left before the turn, on 3,547
  of 5,313 aircraft. Fixed on 31 December 2026 for a recorded day that
  is compiled in operating days, `worldc -bts ... -clock local`. Each
  carrier has a `day_start`: the first minute of the UTC day at which
  the fewest of its aircraft are between their first departure and
  their last landing. A flight's minute is from there on. The record has
  the tail that flew a flight and the time of its schedule, and a
  carrier that gives a flight another aircraft flies it late. So the
  legs of a tail are in the order of the recorded times, and the laws
  are held against those times for 2 recorded legs: the aircraft keeps
  its name, the flight keeps the minute of its schedule, and it leaves
  late by its recorded delay. 56 legs are before, by the schedule, a
  leg that their aircraft flew first. 2 diverted legs ended at the
  airport of the diversion, where their aircraft's next leg leaves
  (`ended_at`). After that 129 legs are no leg of the same aircraft. 126
  leave an airport at which the aircraft is not, and 3 left before the
  leg before them landed, by the recorded times. The record has no
  flight to another country, no ferry and no charter. For 95 of the 126
  the aircraft has the time to fly there: the block time of the
  distance and a turn at each end. `worldc -ferries` gives the day a
  ferry for each, a leg with no seats that is marked (`ferry`), and the
  aircraft keeps its name. The 34 other legs have an aircraft with a
  name of its own, as `N806DN-2`: the record has 1 tail number on 2
  aircraft there, or a fault. They are N2243U, N238AK, N247AK, N283AK,
  N326DU, N37513, N389HA, N395FR, N427AN, N433AN, N462AS, N468AN,
  N479AS, N487AS, N518AS, N536AS, N552AS, N553NW, N585AS, N613FR,
  N614AS, N64809, N67846, N697NK, N77537, N8009T, N806DN 2 times,
  N813AN, N844UA, N847DN, N889DN, N956AK and N990NK. Without
  `-ferries` each of the 129 has an aircraft with a name of its own,
  and the day has 5,442 aircraft for its 5,313 tail numbers. With them
  it has 5,347 aircraft and 22,984 flights. No aircraft breaks a law in
  both. The simulator of 31 December 2026 sells each flight of a
  manifest and does not know a ferry: compile with `-ferries` for a
  simulator that does. A recorded day by the UTC clock, which is the
  default and which the demo of Thanksgiving flies, is as before, to the
  byte. The simulator did not fly the recorded day in operating days in
  a test of this change.
- **A turn of the schedule was under the minimum turn of its type.**
  `ScheduledTurn` gave a Boeing 747-400 with 344 seats 71 minutes on a
  short leg, and the minimum turn of the type is 75. 39 legs of the
  schedule by the local clock, on 27 aircraft, left before their
  aircraft could. Fixed on 31 December 2026: the turn of a schedule is
  the minimum turn at the least. The schedule by the UTC clock had no
  such leg and compiles to the same bytes.
- **Each network carrier of the world by the local clock had American's
  layouts, and the Airbus A380 had 1 cabin.** `internal/cabins` had 1
  layout of a type for each kind of carrier. Each network carrier had
  American's Boeing 777-300ER, with 304 seats and 60 of them in first
  and business, and 171 of Emirates' 303 flights are on that type. 6
  types that the schedule by the local clock flies had no layout: the
  Airbus A380, A350-1000, A330-900 and A220-100, and the Boeing 787-10
  and 747-8. Emirates' 68 flights of an A380 and British Airways' 14
  sold no seat in front. Fixed on 31 December 2026. The table of the
  layouts is `internal/refdata/data/cabin-layouts.csv`: 266 rows of 33
  carriers from their fleet tables in Wikipedia, each with its page, and
  the 117 rows of the 3 kinds. A carrier has its own row, then the row
  of the carrier of its kind and its region with the most aircraft of
  the type, then the row of its kind
  ([business.md](business.md#the-layouts)). Emirates' 777-300ER has 324
  seats and its A380 has 468 in 4 cabins. The seats of the schedule move
  by -0.51 %, from 16,038,421 to 15,956,822, and 46,637 of the 105,073
  flights have other seats. The departure control and the inventory have
  the same cabins (`fleetOf` in `internal/host/ground.go`). A wide-body
  is each type with the body `W` of the reference table: a business seat
  of an Airbus A330 had the room of a narrow-body's. The layouts of a
  world are in its manifest: `layouts` says that its aircraft have the
  layout of their carrier, and each flight and each spare then has its
  `cabins`. The compiler writes them for the schedule by the local
  clock. A manifest with none written, which each world by the UTC
  clock is, has the layouts of before and compiles to the same bytes. 2
  worlds of 1 process have their own cabins at the inventory, the
  departure control, the fill and the load sheet.
- **The flight out of a long rotation had a minute with no aircraft in
  it.** A rotation with a flight of more than 3,500 km had a minute of
  its own draw, of the minutes that the windows of a long flight prefer,
  and its flight back waited up to 8 hours for a window. A Boeing
  777-300ER of Emirates stood 7.0 hours at the other airport of its mean
  long rotation from Dubai, where its turn is 2 hours. When the aircraft
  is not back, with its turn, 1,440 minutes after it left, the rotation
  takes 2 aircraft. Emirates had 192 aircraft in lines that flew 10.1
  block hours on the mean day, and British Airways 235 at 9.9. Fixed on
  31 December 2026: of the minutes at which the flight out can leave,
  the draw is among those from which the rotation comes back in a day
  (`inDay` in `internal/world/local.go`). The windows that the schedule
  prefers are first, and then the hours of the airports' days. Emirates
  has 170 aircraft at 11.5 hours, British Airways 222 at 10.4 and
  Lufthansa 312 at 8.8, where it had 332 at 8.3. The world has 28,353
  aircraft in lines where it had 28,863, and its 4,579 wide-bodies fly
  10.64 block hours a day where 4,925 flew 10.05. The 1,054 aircraft
  with no line were no fault: they are the spares and the aircraft in a
  heavy check ([noc.md](noc.md#the-aircraft-out-of-the-lines)), and the
  world has 1,040 now. The part that stays open is under
  [the schedule by the local clock](#open-the-schedule-by-the-local-clock).
- **A flight that did not fly each day was off on Tuesday and
  Saturday.** In the schedule by the local clock, a pair of the record
  of the United States with a rest of 5/14 to 6/7 of a flight a day had
  1 rotation on 5 days of the week, and each such rotation had the days
  `13457`. Frontier had 0.52 of its mean day on a Tuesday and on a
  Saturday and 1.19 on a Wednesday, and United 0.82 on a Tuesday and on
  a Saturday. Fixed on 31 December 2026. `data/us-weekdays.csv` has the
  flights of each day of the week as a part of the mean day, for 10
  carriers and for all carriers, from the on-time record of 1 to 22
  November 2025 (`scripts/weekdays_bts.py`). Such a rotation flies on 3
  to 6 days: 7 times the rest of its pair, rounded. A carrier's
  rotations take the days that its shares need the most
  ([noc.md](noc.md#the-schedule-by-the-local-clock)). United has 0.965
  of its mean day on a Tuesday, 0.991 on a Wednesday and 0.925 on a
  Saturday, and the record has 0.963, 0.991 and 0.921. Frontier has
  0.611, 0.605 and 0.831, and the record has 0.447, 0.451 and 0.885. A
  carrier outside the record has the shares of all carriers: 0.935,
  0.945 and 0.900. The mean day of the world has 99,740 flights where it
  had 100,627. The figures of the whole month of November are 0.976,
  0.984 and 0.935 for all carriers and 0.633, 0.629 and 0.907 for
  Frontier. The table leaves out the 8 dates of the week of
  Thanksgiving: the Tuesday and the Wednesday before the holiday had
  22,842 and 22,905 flights, where another Tuesday of that month had
  19,500 to 19,900.
- **62 carriers outside the United States flew the routes of 2014.**
  The owner named it on 30 December 2026: the route map is a decade old.
  The schedule by the local clock now reads the flights that were flown
  from 29 June to 27 September 2026 for each carrier that 1 file of
  ADS-B tracks covers ([noc.md](noc.md#the-flights-that-were-flown)).
  Lufthansa had 839 flights a day and 206 departures from
  Frankfurt, and has 1,153 and 298, where the tables have
  306. Emirates had 12 departures from Dubai from 14:00 to
  16:00 and none from 01:00 to 05:00, and has 31 and 42,
  where the tables have 28 and 47. British Airways had
  26 flights of the Boeing 767 and 40 of the 737-800, and
  has none. 25,225 flights of the day are from the tables. The
  schedule by the UTC clock is not changed.
- **A line of an aircraft was the same on each day of the week.**
  **reported.** The owner's list has "Aircraft are picked by distance,
  which isn't correct", and the fleets of the low-cost carriers were the
  largest fault of it that was left: Ryanair had 1,114 aircraft in lines
  for the flights that 647 aircraft flew. A rotation that flies on 3
  days of 7 held its place in a line on each day, and 60 in 100 of
  Ryanair's flights are in such rotations. A rotation that flies each
  day left at its minute of the tables, with 1 more aircraft when none
  of the base was free within 30 minutes, and its flight back left at
  its own minute of the tables: an aircraft of Ryanair flew 3.2 legs a
  day, and the file has 5.9. Fixed on 1 January 2027
  (`internal/world/week.go`, [noc.md](noc.md#the-flights-that-were-flown)).
  An aircraft has a line for each day of the week, the days of the
  rotations of a base are level, and a base of a low-cost carrier fills
  the day of its aircraft. Ryanair has 694 aircraft in lines, easyJet
  347 where it had 489 and the tables have 366, and Wizz Air 254 where
  it had 324 and the tables have 226. The world has 27,112 aircraft in
  lines where it had 28,193. A test holds the 3 carriers to 15 in 100 of
  the aircraft of the tables.
- **A part of a world lost the facts of the whole.** A part of a
  manifest was made field by field, and it had the facts that its writer
  named on the day of the writing. The measure of the money lost the
  clock until 30 December 2026 and the layouts until 31 December. The
  plan of a play of the operations centre (`internal/noc/model.go`) had
  the UTC days of a world by the local clock. The schedule file in the
  start pack of a carrier that joins a world with the layouts by carrier
  had 1 cabin for an aircraft whose cabins are not those of its kind:
  Y324 for Emirates' Boeing 777-300ER, where the world has F6C38W24Y256.
  Fixed on 1 January 2027: a part is made with `Manifest.Part`, which
  keeps each fact that is not a list, a schedule file has the cabins
  that a flight names, and `TestNoManifestIsMadeFieldByFieldFromAnother`
  reads the source and fails on a manifest that is made field by field
  outside a test, or in a test with a fact of another manifest. The copy
  of the measure of the money (`onlyCarriers`) is in the list of that
  test: it has the seed and the clock and not the layouts.
- **The night room closed the evening bank of Frankfurt.** The schedule
  left 60 minutes before each ban, by the 2 clocks of the year. The
  tables have 55 departures a day of Lufthansa from 21:00 to 23:00 by the
  clock of Frankfurt, and the schedule had none, with 77 from 20:00 to
  21:00. The rule of Frankfurt has no planned flight from 2300 to 0500
  and lets a flight be planned to 2300. Fixed on 1 January 2027 for the
  schedule by the local clock: the room is 0 at Frankfurt, Hamburg,
  Duesseldorf and Zurich, whose rules were read for the hour before the
  ban. Lufthansa has 58 departures from 21:00 to 22:00 by the winter
  clock and 19 from 20:00 to 21:00.
- **British Airways had 40 seats of business on an Airbus A319, and
  Lufthansa none on a short flight.** The layouts table had each
  carrier's page, and the page of British Airways has the cabin in front
  with its divider far back. That cabin has the seats of the main cabin
  with the middle seat kept free. Fixed on 1 January 2027: the table
  marks the 12 rows with a divider, an aircraft has the seats of its
  page for the divider at the front (143 on the A319), and a flight
  begins its sale with 2 rows in front on an A319, 3 on an A320 and 5 on
  an A321neo. The 617 flights of the narrow-bodies of British Airways
  have 7,820 seats of business in 106,720, where they had 27,800 in
  96,730.
- **A world whose aircraft have a line for each day of the week was flown
  with each flight on each day.** The compiler of the schedule by the
  local clock gives an aircraft of a low-cost carrier 1 rotation for each
  day of the week, and the manifest says so (`lines` is `week`). The
  simulator did not read it. A test, or a measure of the money with no
  calendar, then flew the legs of 7 days on 1: 589 aircraft of that world
  left an airport at which they were not, or flew 2 legs at 1 time
  (Ryanair, Wizz Air, easyJet and United first). Fixed on 1 January
  2027: such a world is flown with the calendar, whatever the option
  says (`TestAWorldOfWeekLinesIsFlownWithTheCalendar`). `skyd` has the
  calendar on, so a world that a person started was right.
- **A swap of 2 aircraft with no leg still to leave was an error in
  plain words.** The stream "tools" found it on 1 January 2027. When each
  leg of the 2 aircraft had left, the answer had the status 400 and the
  plan's own words, "N1 and N2 have no legs still to fly", with no state
  and no command. It is now the refusal of the aircraft's machine: "N1
  and N2 have no leg that has not left: a swap of the 2 changes nothing",
  with the commands swap and ferry (`internal/sim`, `swapTailsFor`).
- **The reaccommodate lever told its moves, and nothing held it to
  them.** Its line in the list of the levers had no class. The lever now
  names the class coupon, the passenger of a disrupted leg. With a flight
  its answer is done with 1 move for each booking that went from left to
  moved, or the refusal of that machine. An answer with a flight and no
  move says "no move". The 2 levers with 1 name are still open, below.
- **A page of a seat had its own words for a refusal.** For a thing
  with no command the page said "it can: nothing more", and the sentence
  of the machine says "Nothing can be asked of it." The page now has the
  machine's words for the 2 cases: "It can: swap, ferry." and "Nothing can
  be asked of it." (`internal/airline`, `answerJS`).
- **The page of the operations centre showed a broken law as a count.**
  The tile of a law has the count of its breaches. The words of the law
  and of the first breach were in the view, and the page did not show
  them. Under the tiles the page now has 1 line for each broken law: "law
  N1 is broken: 2 breaches. The world held 1 flight against it. The law:
  … The first breach: BA0102 from XAA: departure control has the
  departure at 1300 …". The tool `noc` has the same words under `laws`.
- **The tests of the tools on a booted world ran at the minute of the
  wall clock.** A booted world has the minute of the wall clock, and no
  other package could set it. The test of the levers that name a class
  takes flights that leave after noon: with the clock at 2300 each lever
  was refused and the test failed. The stream "tools" found it on 1
  January 2027, before the test was on the main branch. A world now has
  `HoldClock`, and the tests of `cmd/skyagent` hold 0600.
- **The report of a recorded day counted the crews and the slots as
  broken.** The world of Thanksgiving, a recorded day, had 1,765
  breaches of L4, 215 of L5 and 1,471 of L7 in `/invariants.json` with no
  minute flown. A recorded day has the times of the record, and the plan
  makes no decision for a crew or a slot on it. The report now has those
  things as not held, with the cause, and not as checked or broken
  ([laws.md](laws.md)).
- **A leg that made up minutes on the ground broke L3.** The world of
  the CI's gate had 73 legs of 4,752 that were 1 to 3 minutes under the
  least block of the law. The block of a schedule has a reference wait
  for the runway in it, and a leg that waits less makes up delay. The
  least of the law took off the minutes made up in the air and not
  those made up on the ground. It takes off both now.
- **1 minute of a wait after the take-off broke the limit of a pilot's
  flying.** The same world had "541 minutes of flying: the limit is 540"
  for 2 pilots. The desk holds the limit at its decision on a leg, at
  the gate, and the law summed each leg as it was flown, with the waits
  of the last leg. The law holds the flying at the decision now, as 14
  CFR 117.11 has it.
- **A runway kept the rate of the weather when the weather had gone.**
  The owner reported it on 31 December 2026. The interval between 2
  take-offs was that of the minute at which a flight asked for the
  runway. A flight that asked in bad weather and took the runway after it
  took the interval of the weather, and so did each flight behind it: 24
  departures at half the rate took off 6 minutes apart for 88 minutes
  after the weather had gone. The interval is now that of the minute at
  which the flight takes the runway (`internal/dayplan/surface.go`).
- **The ferry of the night had pilots whom no leg carried.** 2 live
  worlds showed it on 1 January 2027 after their first midnight, as 4
  and then 6 breaches of L4: "captain A5-CA-00256 is at LYS (the duty
  began there), and A59071 leaves LRH at 0600". An aircraft had stood
  the night at a station that is no crew base, and the plan had pilots
  of the crew base at it from 0600, "sent when the day before ended"
  (`internal/dayplan/lines.go`, `ownCrew`). The pilots of such a ferry
  now ride a flight of the carrier from a crew base to the aircraft, as
  the pilots of each other ferry from such a station do, and the ferry
  leaves 30 minutes after that flight is in. With no such flight the
  ferry does not fly, the aircraft stays, and the lever and the desk
  say why in the words of the crew member's machine (`laws.Sending`).
  The desk tries the first 3 flights that fly: it had the first 3 of the
  schedule, and found no ride when those were cancelled.
- **A crew reported where the night left its aircraft, at an airport
  that was not its base.** Found on 1 January 2027 with the fault above:
  with the ferry gone, the gate's world had 4 breaches of L4 at a leg of
  the schedule, "captain A5-CA-00220 is at ORY (the duty began there),
  and A5238 LRH-ORY leaves LRH at 0944". The plan had the crew of a duty
  report at each airport where the night had left the aircraft of the
  duty. No leg had brought the crew there. The crew now reports there
  only when that airport is its own crew base. At another airport the
  leg has an aircraft and no crew: it is cancelled for crew, with the
  refusal of the crew member's machine, unless a reserve crew is
  positioned for it (`internal/dayplan/lines.go`, `reportAtAircraft`).
  The picture of the laws has a member whose first leg leaves the
  member's own base at that base (`internal/sim/laws.go`). This costs
  flights on the day after an aircraft is left out of place: the figures
  of the 14 days in [noc.md](noc.md) are from before it.
- **A positioned crew that was in the air lost its leg.** The rest of
  the owner's report of 31 December 2026, "a positioned reserve crew can
  vanish without a word". Each time the plan was made again it took the
  callout of a positioned crew back and asked the roster again at the
  turn of the leg. A leg that the pass worked first could have the
  members, and the leg lost a crew that had reported for its ride or was
  in the air to it. A positioned crew that has reported, 1 hour before
  the flight that it rides, now stands: the roster keeps its callout,
  the leg waits for it, and no other leg of the pass has its members. A
  crew that has not reported is at its base and can be taken. A crew
  whose ride is cancelled, or that cannot fly the leg at its new time,
  does not come, and its members are on call again
  (`internal/dayplan/lines.go`, `riding` in `work`, and `relieve`).

- **A world that joined took a name or an address of this world.** A
  join needs no key. The code of a hello is the name of the trunk on the
  switch, and the world did not compare it with its own names. A hello
  with the designator of a carrier, with a token of the stranger's
  choice, gave that name that token and cut the carrier's link. The
  stranger then dialled the switch as the carrier. A hello also took
  the address of a distribution system, of a carrier or of the switch,
  the ICAO designator of a carrier, and a carrier of another joined
  world. Fixed on 31 December 2026: the world refuses a hello with a
  name or an address that a party of this world has
  ([security.md](security.md#findings-and-fixes-of-31-december-2026)).
  The test sends 12 such hellos, sees each refused with 409, and sees
  that each address has its owner and each link is up.
- **The API of the world's own switch answered a stranger.** The world's
  address is the address of its switch, which is a jetway node. Its
  booking form, its order endpoint, its export and the route that sends
  a stored message again were open at the root of the address and under
  `/switch/`. Fixed on 31 December 2026: a stranger reads, and a change
  needs the operator's key.
- **The link token of a carrier was a constant, and a carrier that was
  given back was dark.** The token of a claim was the token of the
  carrier's name, which the world's own system has. `GET
  /carrier/XX/pack` gave it to each request, and so did a claim of a
  free seat. The switch lost the token at the unclaim and refused the
  world's own system from then on. Fixed on 31 December 2026: a claim
  has a token of its own in the state file, the pack needs the seat's
  token or the operator's key, and a carrier that is given back has the
  token of the world's own system again. A node of a claim that was made
  before this version reads its pack again.
- **The tools gave the seat's token to a joined world.** `skyagent` sent
  the token with each request, for any carrier. Fixed on 31 December
  2026: the token goes only with a request about the seat's own carrier.
- **A visitor named its own address for the limit of 1 act.** The world
  read `Fly-Client-IP` and `X-Forwarded-For` from each request. Fixed on
  31 December 2026: it counts the address of the connection, and reads
  the headers only from a proxy that connects from a private address. A
  world behind a proxy that connects from a public address counts each
  visitor as that proxy.
- **A web page could call the tools of a seat over HTTP.** Fixed on 31
  December 2026: `skyagent -http` refuses a request with `Origin`, a
  request that the browser marks as from another site, and a request
  whose `Host` is a name.
- **A projection and an event of a visitor had bounds missing.** A count
  of 1e18 aircraft on the ground made a loop of 1e18 turns in each play
  of `POST /carrier/XX/noc/project`, and a policy that was named 5,000
  times was played 5,000 times. The flight and the carrier of `POST
  /noc/inject` went to the tape of each carrier as the request gave
  them. Fixed on 31 December 2026: an event has no more aircraft on the
  ground than flights in its window, each policy is played 1 time, a
  code of an event is 2 to 8 letters and digits, and its name and its
  weather are 1 line of 40 characters.
- **A cell of an exported CSV file could be a formula, and a record of
  the audit had texts of any length.** Fixed on 31 December 2026: a text
  that begins with `=`, `+`, `-` or `@` has an apostrophe before it in
  the CSV, and the result and the refusal of a record are 1 line of 600
  characters.
- **A second hello took the trunk of a joined world.** A world that
  starts again says hello with a new token, and the world gave the trunk
  to each hello with a known code. The code of a joined world is public.
  Fixed on 31 December 2026: a hello with the code of a joined world and
  another token is refused while that world's trunk is up.
- **The seat of a carrier that the world is started without got its
  link token.** The token of such a carrier is the token of its name for
  the life of the link secret, and a person who held the seat 1 time
  kept it. Fixed on 31 December 2026: the start pack of such a carrier
  needs the operator's key.
- **The check of a lever repeated a name of the request at any
  length.** The error of a field that the lever does not have went to
  the answer, to the audit and to the tape with the whole name, and a
  body is 8 MB. Fixed on 31 December 2026: it repeats 40 characters.
- **The profiles of `skyd -pprof` gave the link secret.**
  `/debug/pprof/cmdline` gave each argument of the process, and the
  secret is an argument when it is given as `-link-secret`. The address
  is a loopback address with no key, which each program of the machine
  reaches, and a web page whose name was pointed at it. Fixed on 31
  December 2026: the profiles do not serve the command line, they refuse
  a request that a page made, and `skyd` warns of a secret on the
  command line.
- **A weight of the recovery policy could be `NaN`.** The lever took
  `passengers=NaN`, and `GET /carrier/XX/recovery` then had no answer.
  Fixed on 31 December 2026.
- **A carrier's own node spoke for each carrier at the switch.** The
  holder of a seat claims its carrier and dials the switch with the
  pack's token. Down that link it sent a cancellation of another
  carrier's flight, an availability of it and a reply for its segment,
  and the switch passed each on to the distribution systems, which
  applied them. Fixed on 31 December 2026, with jetway v0.1.146: a link
  speaks for its own carriers, and the world says for each of its links
  which carriers those are (`internal/host/links.go`). The test sends 5
  such messages down the link of a claimed carrier: the switch refuses
  each, none reaches a distribution system, and an availability of the
  carrier's own flight goes through.
- **A booking was made at a UTC minute, so a world that was moved had
  other first bookers.** Fixed on 1 January 2027. The fill dates a
  booking at a minute of a day no later than the hour at which the
  flight leaves, and it read that hour on the UTC clock. A world whose
  carrier begins its day 9 hours after 00:00 UTC has its flight of
  19:00 at the minute 240, so each booking was made at another minute
  than in the same world at 00:00 UTC. The desk that moves the
  passengers of a cancelled flight takes the first booked first. On
  20 March it gave the last seat of the next day's flight to another
  passenger, who answered in another way, and the refunds of the day
  were 8,295.74 and not 8,416.80. The gate sold 1 upgrade more on 15
  July for the same cause. The fill now has the clock of the flight's
  airport (`Options.Clock` of `internal/fill`, beside `Hour`). With it
  `TestAShiftedCarrierFliesTheSameDays` has no excuse for the upgrade,
  and 30 of the 37 dates on which it failed hold.
- **A world that named a day that it could not fly flew another day,
  or a day that was past.** Fixed on 1 January 2027. A message has a
  day and a month and no year, and the gateway reads it as a date from
  14 days back to 350 days ahead. A world that named a day of the last
  14 days flew a date that was past: with the named day 31 December on
  1 January, demand made no order, a carrier sold no seat and nothing
  was settled, and 4 tests failed. A world that named the 1 or 2 dates
  after the 350 days, as 18 December is on 1 January, flew the day 30
  days out and said nothing. The boot now refuses each (`dayNamed`).
  A test names its day through 1 function (`testDay`), which gives the
  day when a world can fly it today, and a second day on the other
  days: about 16 days of a year, and for 29 February 3 years in 4.
  `WHOLESKY_TEST_DAY` takes 2 days in the same way, and with 1 day the
  second is the day 6 months after it. A test that reads the source
  holds that no other test names a day itself.
- **2 tests counted a passenger with no booking on the list of a
  flight that was put back.** Fixed on 1 January 2027. On 3 January
  the airport has a passenger with no booking on BA0100, and
  `TestACancelledFlightIsPutBack` counted 7 passengers where the book
  has 6. The count of the test leaves such a passenger out.
- **The crew levers and the ready lever refused in plain words.** The
  stream "tools" found it on 1 January 2027. The answers had the status
  400 and 1 sentence, with no state and no command. Each is now the
  refusal of a machine, with the status 409. The flight's machine refuses
  a crew lever for a flight that is not uncovered ("flight U20283 from LGW
  is scheduled and cannot be covered. It can: retime, swap, substitute,
  wait N, cancel."), for a flight that is uncovered for another cause
  than its crew, for a call after the cancellation is announced, and the
  reserves lever at an airport that is no crew base. The crew member's
  machine refuses when no reserve can be called. The slot's machine
  refuses a ready message for a flight that holds no slot ("the slot of
  U20338 from LGW is open and cannot be improved") and for a flight in a
  program of the command centre of the United States.
- **The position lever named a limit of the duty that no member was
  over.** After a sick-out of 1 member in 2 at the carrier with the most
  flights of the small world, 134 flights away from a base had no crew.
  The lever positioned a crew for 7. It refused 107 with "no reserve at
  LGW can fly the rest of the duty". In each case that was looked at no
  reserve was over a limit: of 13 reserve first officers of LGW, 8 were
  sick, 3 were called out and 2 had a day off. The roster now says that:
  "no reserve first officer of LGW is free for the duty: of 13, 8 sick, 3
  called out, 2 on a day off", and a reserve whom a limit of the duty
  does not admit is counted with the limit (`internal/workforce`,
  `noRelief`). The lever refused the other 20 with "no flight of U2 goes
  from a crew base to BRS in time", where the carrier flies no leg from
  its base to that airport at any time. The words now say which of 2
  things is so: "U2 flies no leg from a crew base (LGW) to BRS, and a
  reserve crew rides a flight of the carrier", or that each leg from a
  base to the airport is cancelled or leaves before the time at which a
  reserve can report, with the count of the legs and that time.
- **The sentence of a refusal began with 2 names of its thing.** "slot
  the slot of LH0511 from OUT", "crew member a reserve crew of LGW" and
  "coupon the passengers of BA0100 from XAA is moved". A subject that
  begins with an article now has no class word before it, in the
  sentence and on a page (`laws.Named`), and the passengers of a flight
  are 1 thing: "the group of passengers of BA0100 from XAA is moved and
  cannot move". The event of that machine is now "be moved": the
  sentence ends "cannot be moved".
- **The tile of a law on the operations centre read as a count of
  flights.** "law N1: breaches in 2 flights" with the figure 2 was 2
  breaches of 1 flight, with 2 flights held against the law. The tile
  now says "law N1: breaches (2 flights held against it)".
- **4 things of the tools were not on a page, or of a page not in the
  tools.** An audit of 1 January 2027 found them. What a child and an
  infant pay was in no tool and on no page: the tool `rm_flight` has it
  under `kinds`, and the page of revenue management has 1 line for a
  departure. The layout of an aircraft was in the tools `flights` and
  `aircraft` and on no list of a page: the flights of the airline's page
  and the fleet of the operations centre show it. The text of
  `carrier_state` did not say what `carried_for_others` is. The table of
  the agreements made the page of the operations centre 815 pixels wide
  in a window of 800: it has its own scroll.
- **The first day of a world by the local clock had not the fares that
  the carriers kept.** The start of such a world writes its books with 1
  fill for the carriers of each operating day. A fill tells the ledger
  the fares that a carrier kept of bookings that were cancelled before
  the day, and the money of the awards: no record holds them. Then the
  start made the ledger again from the books, because only the fill of
  each carrier of a world said that the books were counted. The kept
  fares and the awards of the first day were lost, and each later day had
  them: in a world of 2 carriers the kept fares were 3 in 100 of the
  money of the day. The recount also read each book again with the clock
  held: 3.2 seconds for the 294,000 records of 6 carriers with books in
  memory. With a book of 245,000 records in a database it was an
  aggregate of 3 to 6 seconds and a read of 15 seconds. Fixed on 1
  January 2027: the fills of the start say that the books are counted
  (`Sim.fillAtStart`), as the fill of each carrier does.
  `TestTheStartOfAWorldByTheLocalClockCountsEachBookOnce` holds the
  start to 1 book read where it read 3, and the ledger of the start to
  the ledger of the books with the kept fares.
- **A world that was stopped flew on.** `Sim.Stop` returned at once. A
  day loop that flew with a context of its caller went on in the stopped
  world until that context ended: 10 seconds after Stop its 3 goroutines
  were there. Stop closed the switches and the databases while the loop
  and the desks could be at work on the books. Fixed on 1 January 2027:
  Stop ends the day's loop, and it waits for the loop and for the desks at
  work before it closes the switches and the databases, 2 seconds at the
  most, and a line of the log says what did not end. A world that flew
  stopped in 37 ms with no goroutine of its loop. The other goroutines of
  a world end with its context, within 50 ms of Stop on a machine with no
  other work, and Stop does not wait for them.
  `TestStopEndsTheDaysLoopAndWaitsForIt`,
  `TestStopWaitsForADeskAtWorkAndForItsLimitAtTheMost` and
  `TestTheWaitOfStopIsForTheDaysLoop` hold it.
- **A passenger who missed a connection off a late flight was owed 2
  times.** The scorecard charged the line passenger rights for each
  passenger of a flight that landed 2 hours late or more, and then for
  each passenger who missed a connection off that flight. The law counts 1
  delay for a passenger, at the final destination of the booking: the
  Court of Justice in Folkerts (C-11/11) for Regulation 261, the Canadian
  Transportation Agency's page for Canada, and 14 CFR 260.2 for the United
  States. The sum of a late flight now leaves out the passengers who
  missed a connection off it, and so does the sum of a flight that lands
  at another airport (`owedHere` in `internal/sim/airline.go`;
  `docs/laws.md`, C4). On 30 January 2027, the day of the measure, the 8
  carriers had 638 passengers in the 2 sums. The line was 3.083 million
  dollars with them and is 3.060 million without: 23.5 thousand dollars,
  of which 14.0 were Air Canada's, 5.9 British Airways', 1.5 WestJet's,
  1.2 United's and 0.8 Lufthansa's. Still open: a passenger who misses a
  connection off a cancelled flight, and a passenger who makes the next
  flight. The list of the money has the 2 entries.
- **2 handlers of the world's address that were built at 1 time wrote the
  same 2 fields.** The world gives jetway a function that puts its routes
  on a handler, and jetway runs it for each handler that is built from
  the switch's API. That function also set the guards of the eye and of
  the fleet board. A world that serves its console builds 1 handler, and
  a test with a server of its own builds a second: on a loaded machine
  the race detector stopped a test of the tools (1 January 2027). No
  guard was lost: each write was of the same value. Fixed on 1 January
  2027: the guards are set 1 time, before the switch is built
  (`TestAHandlerOfTheWorldIsBuiltByTwoAtATime`, which fails on the old
  code under the race detector).
- **After a midnight, a cabin had bookings and no seat, in a world with
  the calendar and no fill.** Fixed on 1 January 2027. 2 live worlds of
  12 carriers showed it after their first midnight: /invariants.json
  had 7 cabins and 5 cabins as "2 sold of 0", each of a flight with the
  days 13457, on a date 8 or 12 days after the date that the world
  flies. The world flies 1 date of the wire again and again, and the
  calendar says which day each date is: at a turn each date is the day
  after. No count read a date from a wrong base: the inventory, the
  doors and the report have the day of a date from 1 function
  (`weekdayOn`). The book was the fault. A world that writes its books
  again gives up each record at a turn. A world with no fill kept each
  record for 1 day after its day: the way home that a traveller bought
  for a Monday was a place on a Tuesday after the turn, on which the
  flight is off. The date that the world flies had the same fault: the
  travellers of a Monday were on the flight of the Tuesday, and on a
  flight that is off on a Tuesday the cabin had their seats and no seat
  of its own. The book of a day now goes whole at its end in a world
  with the calendar too (`booksGo`), at the turn of the UTC day and at
  the turn of a carrier's own day, which took no book at all in a world
  with no fill. See "The book at the end of a day" in
  [laws-cabin.md](laws-cabin.md).
- **Law L14 had 1 key for the cabins of 2 dates of a flight.** Fixed on
  1 January 2027. The inventory has a count for each date of a flight.
  The law named a cabin by its flight, its airport and its compartment.
  A flight with seats sold on 2 dates, as the flight out of 1 traveller
  and the flight home of another, was 1 cabin with the count of 1 of
  the dates, and the order of a map said which. The books of the date
  that the world flies were held against it: a live world had "the
  books hold 2 seats of the cabin and the count has 1" for a cabin that
  was sold to its books. The key has the date now, the books of a date
  are held against the count of that date, and a breach of a cabin of
  another date names the date.
- **At a turn of the UTC day, a cabin had the bookings of the day
  before and the seats of the new day, for the time of the purge.**
  Fixed on 1 January 2027. The turn moved the day first and took the
  book after it, beside the loop; the turn of a carrier's own day took
  the book first. The purge waits 20 milliseconds after each carrier,
  and the counts were made again after it. For that time a flight that
  is off on the new day had the seats that were sold on the day before
  and no seat: a test that reads /invariants.json beside the turn had
  "2 sold of 0" on each run. The 2 kinds of turn now have 1 order
  (`wrapDay`, `rollCarriers`): the day is closed into the books, the
  coupon messages of the last doors get their answers, the doors
  close, the book goes and the counts are made again, and then the
  world is in the new day. A world that ends its day for a schedule
  change keeps its books, as before.
- **The release gate never flew past a midnight.** Fixed on 1 January
  2027. `scripts/gate.sh` flew 200 seconds at warp 240 from the minute
  that the wall clock gave, about 13 hours of the world: a run saw a
  midnight or not by the minute at which it began, and it asked for the
  oversold cabins only. 3 faults of 1 week came after the first turn
  and passed each gate: a cabin of a later date with bookings and no
  seat, the pilots of a night ferry, and a crew at an aircraft that the
  night left. The gate now names its hours: `skyd -start-minute 1200`
  starts the world at 20:00, on the Monday of the week of its date. At
  the pace the 200 seconds end at 09:20 of the Tuesday, on which a
  flight of the days 13457 is off. A slower machine gets 220 seconds
  more, until 06:30 of the second day, and a world that has not passed
  its midnight by then fails the gate. The gate then asks
  /invariants.json for each law: a breach fails it, but for the laws
  of the list in the script, each with its open entry in this file. A
  test holds each line of the list against the entries, and the count
  of the lines (`internal/laws/gate_test.go`).
- **For some minutes, the count of a flight had seats that no booking
  held: a booking that a distribution system divided.** Fixed on 1
  January 2027, in jetway. 2 live worlds of 12 carriers had 1 flight
  short in law L13 at 21 of 45 readings, the same flights at the same
  minutes: "AF0013 from CDG: the inventory has 3 seats sold and the
  books have 1". Each such flight was a leg of a booking that the
  demand divided a moment after it was confirmed: 12 parties in 100
  divide ("somebody's plans changed"). The system advises a carrier
  with an EDIFACT link of the division. The carrier had no path for
  the advisory and took it as a request: its 1 record for the party
  got the seats of the half that moved, 1 seat, and the count kept the
  3 that it had sold. The count was right and the book was wrong,
  until the flight left. A carrier with a teletype link is not told of
  a division and keeps 1 record with each seat, so it had no breach.
  The carrier's gateway now divides its own record in the same way
  (`pkg/gateway/divide.go` of jetway, after v0.1.146): 2 records with
  2 seats and 1 seat, and no word to the inventory.
  `TestADividedBookingKeepsItsSeatsInTheBook` has the steps by hand.
  The release gate does not excuse L13 any more. Not done: the system
  is not told the locator of the carrier's new record.
- **The divider of a short-haul aircraft of Europe did not move.** The
  move was a move of the cabin's machine that was not built. The lever
  `divider` now puts the divider of 1 flight behind another row, for the
  day: the 2 cabins change their seats in 1 step, the bookings stay, and
  the airport takes the type of the aircraft with its divider at that
  row ([laws-cabin.md](laws-cabin.md#the-divider)). The tool `rm_flight`
  and the page of revenue management have the row and the most.
- **The laws of a carrier's day were in the operator's report alone.**
  The operations centre had C1 and N1. The laws of the picture, L1 to
  L7, with `not_held` and its cause, were in `/invariants.json`, which
  no tool of a seat read and no page showed. The view of the operations
  centre now has the 9 laws of the carrier's things, its page has a
  table of them, and the tool `laws` gives them, or each law of the
  world with `world` true. A law has its first 3 breaches in words.
- **A reserves call that was refused left a standby crew.** The lever
  brought a standby crew in at the base, at the premium of the
  agreement, and then asked the plan if the flight flew. When it did not,
  the answer was a refusal, the crew stayed on call for the day, and the
  plan gave its members to a later flight of the same aircraft: UA108
  then had a crew and no aircraft. A call that is refused now changes
  nothing: the crew is taken off call, the plan works the line again
  with no member of it, and the crew goes home with no pay
  (`internal/workforce`, `Withdraw` and `SendHome`).
- **The event of a disrupted passenger was "move".** A refusal read "is
  moved and cannot move". The event is "be moved", as the events of a
  slot and of a flight are in the passive. The table, the diagram and
  the plates were made again.
- **3 things of the audit had no tool and no page.** The time that each
  party holds of a flight was in a view only as the first breach of law
  N1: the tool `times_held` and a form of the operations centre now give
  the list for 1 flight, also when no law is broken. The line of 1
  aircraft by the day of the week was in no view: the tool `aircraft`
  with `tail`, and a form of the operations centre, give it. The figures
  of the cabin's machine were not in `rm_flight`: each cabin now has its
  state, the most that it was authorised to hold, and the seats in the
  books, and the page of revenue management shows them.
- **A passenger who had the minimum connecting time and missed the
  flight was owed compensation.** The scorecard took the cause of the
  flight before, and a flight with no delay has the carrier's cause. The
  Commission's guidelines on Regulation 261 give no compensation to a
  passenger who misses a connection because of a delay at a security
  check, or who is not at the gate at the boarding time (C/2024/5687,
  section 4.4.8). The counter now keeps why a party missed: the minutes by
  which the arrival was late, and the room of the connection over the
  minimum connecting time (`host.Missed`). A passenger whose arrival was
  late by no more than the room is owed for no disruption of a flight
  (`rights.NoDisruption`): the next flight, the care of Regulation 261,
  and no compensation. The desk that holds a departure counts a passenger
  whom its wait leaves by the same rule. On 30 January 2027, 517 of the
  5,112 missed connections of the 8 carriers had the time: 279 with the
  arrival on time and 238 with an arrival that was late by no more than
  the room. The line passenger rights was 3.060 million dollars and is
  2.884 million: 175.8 thousand dollars.
- **A flight that waited for a late aircraft had the carrier's cause.**
  The cause of a delay was read from the flight's own slot. A flight
  that is late because a slot held its aircraft 2 legs before has no slot
  of its own, and the law read the carrier's cause. Canada's rules take a
  delay that an earlier one outside the carrier's control causes as
  outside its control too (sections 10(2) and 11(2)), and the Court of
  Justice lets a carrier rely on an extraordinary circumstance of a
  previous flight of the same aircraft (C-74/19). The minutes that a leg
  waits for its aircraft now have the causes of the leg before, in the
  same shares, and under Canada's rules the minutes of a late crew too
  (`internal/sim/cause.go`). The size is small: on 30 January 2027 the
  cause of 7 of the 5,112 missed connections of the 8 carriers changed,
  from weather to the carrier's, and the line passenger rights went from
  2,884.0 to 2,887.4 thousand dollars. The delays of that day are not of
  slots: the entry on the delay that the world draws has the figures.
- **The delay that the world draws for a flight had no cause, and the law
  read it as the carrier's.** `delayFor` draws the delay of each flight
  from its number and the date, and the plan kept the minutes as the
  flight's own. On 30 January 2027, 52,331 of the 67,400 minutes of delay
  of the 8 carriers of the measure were drawn, and 97 in 100 delayed
  passengers had the carrier's cause. The day now draws a cause with the
  delay (`drawCause`), and the plan keeps the drawn minutes and their
  cause with the flight (`dayplan.Flight`: `Drawn`, `DrawnCause`). The
  shares are of the minutes of the on-time record of the United States
  for November 2025 that are not of a late aircraft: the carrier 49.1 in
  100, the air system 43.1, weather 7.5 and security 0.2 (data/bts,
  630,188 flights). The minutes of a flight's own beyond the drawn ones
  are the carrier's: a wait for passengers, a new time. The law, the
  export and the operations centre's model read the cause. On that day 51
  in 100 delayed passengers now have a cause of the carrier, where the
  analysis with Canada's regulations took up to 34 in 100, and 48 in 100
  missed connections. The line passenger rights of the 8 carriers was
  2,887.4 thousand dollars and is 1,976.9. For each passenger carried it
  is 2.84 United States dollars: Air Canada 6.63 where it was 8.25,
  WestJet 3.20 where it was 5.84, and Canada's analysis has about 2.0.
- **A movement message gave each delay of a drawn day the code 93.** The
  message of a departure said that each delay was the late arrival of the
  aircraft. The plan has the minutes of a delay by cause, and the message
  now gives each part with its code and its minutes: the 2 parts of the
  most minutes in the element DL, and the others in EDL
  (`internal/host/delaycodes.go`). `docs/laws.md` names the 15 codes that
  the world sends, with the words of the page for each. A party that reads
  the message has the cause that the law has: the weather for the codes 71
  to 77, the air system for 81 to 89, and for 93 and 95 the cause of the
  message of the flight that brought the aircraft or the crew.
- **A passenger who missed a connection off a cancelled flight was in 2
  sums.** The counter of a departure drew the arrival that a party
  connects off. When the draw gave a cancelled arrival, the party was
  counted as a missed connection and was owed by the wait for the next
  flight, and the sum of the cancelled flight had each passenger of that
  flight too. The counter now counts a party as missed off a cancelled
  flight only when the flight is of the party's own booking, and the sum
  of the missed connections has nothing for such a party: the sum of the
  cancelled flight has it, by the flight's list. A party that the draw
  gives a cancelled arrival which is not of its booking does not connect,
  and comes for the departure. On 30 January 2027 with the 8 carriers of
  the measure, the 452 passengers of the draw and their 111.4 thousand
  dollars are gone: the line passenger rights was 1,976.9 thousand dollars
  and is 1,865.5. 437 passengers now come for their flight. 357
  passengers, whose own booking has a cancelled flight, are now counted as
  missed and do not board, where they boarded before: the missed
  connections went from 5,112 to 5,017, and the passengers carried from
  695,966 to 696,060. The sums of the 28 cancelled flights have 461.8
  thousand dollars for 4,726 passengers.
- **A passenger who made a connection off a late flight was owed in full
  for the late flight, and the desk counted the passenger at nothing.**
  The sum of a late flight had each passenger that the flight carried,
  less those who missed a connection. A passenger who made the next
  flight is at the final destination with that flight, and the law counts
  the delay there. The desk that holds a departure counted a passenger
  whom its wait brings as owed nothing, so the desk and the scorecard had
  2 answers. The counter now keeps the parties that made a connection
  (`host.Tenant.Made`), and 1 function says what the flight that came late
  owes such a passenger: the care of its own delay, and no compensation
  (`owedMade`). The sum of the late flight and the desk both ask it. On 30
  January 2027 with the 8 carriers of the measure, 372 passengers made a
  connection off a flight 2 hours late: the sums of the late flights had
  11.9 thousand dollars for them and now have 9.6, the meals. The line
  passenger rights went from 1,865.5 to 1,863.2 thousand dollars, and the
  desk held the same departures.
- **Each flight that a night rule moved took the same last minute
  before the ban.** The schedule by the local clock moves a flight of
  the tables that a night rule closes to the nearest open minute. 37
  flights left the gates of Frankfurt at 20:45 UTC and 29 those of
  Munich, and no runway takes 37 aircraft in 1 minute. Fixed on 1
  January 2027: the flights that a rule moves take the steps of 5
  minutes before the ban in turn, 4 movements of the runway at a step
  (`nightStep`, `internal/world/flown.go`). The busiest 5 minutes of the
  day at Frankfurt have 16 departures where they had 37, and those of
  Munich 11 where they had 29. The fix is of the schedule. It does not
  take away the flights that the ban of Frankfurt cancels on a flown
  day: a Monday of 8 carriers had 9 before it and 7 after it, and 5 of
  the 7 were 71 to 232 minutes late at the gate for other causes.
- **An aircraft began the day where it did not end the last one.**
  **reported.** The owner's sentence is that people and aircraft cannot
  warp. A line of the schedule is the legs of 1 tail on 1 day, and 55,120
  of the 184,152 lines of the week by the local clock ended at another
  airport than the next line of their tail began: 1,658 of Lufthansa's
  2,290. A flown world of 8 carriers had no breach of L1, because the
  law was of 1 day. Fixed in the compiler on 1 January 2027
  (`internal/world/follow.go`): an aircraft flies a chain of lines. A
  line whose tail's next line begins where it ends keeps its aircraft.
  The others are joined at each airport first in, first out, after the
  turn of the schedule, and a line with no aircraft has one by an empty
  leg. The manifest names the line that follows a line, and the 3,843
  empty legs of the week. The compiler's laws hold each chain: no line
  of the week breaks L1, L2 or L3, by day or by night. No flight has
  another minute. The schedule has 27,322 aircraft for its 27,116 tails.
- **The world said that its day's loop stood, and not what it waited
  for.** Fixed on 1 January 2027. A flown world of 8 carriers stood for
  31 and 33 seconds "between 2 turns" in its second day, and 1 carrier
  lost its link to the switch in the same minute. The warning had the
  count of the goroutines, 347 and 1,480, and no more: the profile of
  `skyd -pprof` must be asked for at that minute, and nobody was there.
  With `skyd -stall-dir DIR` the world writes what each goroutine does
  to a new file of the directory when the loop has not turned for 30
  seconds, 1 file for each time that the loop stands, and the warning
  names the file (`watchOnce`, `writeStall` in
  `internal/sim/behind.go`). Only the user of the process can read the
  file. The cause of that stall is not found yet: see "A carrier's side
  of its link did not read for 30 seconds" in the open list of the day.
- **A flown world ended with "concurrent map writes" in a roster.**
  Fixed on 1 January 2027. A projection of the operations centre
  staffs a copy of a carrier's roster beside the world, and the centre
  plays several projections together. A copy is the struct of the
  roster with its own of each map that a copy writes. The map of why a
  relief was refused (`whyNot`), which came with v0.1.28, was not given
  to the copy: each projection wrote the map of the world's roster. A
  world of 8 carriers by the local clock ended 48 minutes after its
  start, at minute 564 of its second day, when 2 projections wrote it
  in the same moment. No test met it, because a roster has the map only
  after its first refusal. A copy now begins with no refusal of its
  own. `TestACopyOfARosterSharesNoMapThatACopyWrites` holds each map,
  slice and pointer of a roster against its copy, so a field that is
  added to the roster and not to the copy fails a test, and
  `TestARefusalOfACopyIsNotARefusalOfTheRoster` staffs 8 copies
  together under the race detector.
- **The compiler gave each aircraft type the block time of the distance
  at 820 km an hour.** The law of a leg's least time and dispatch use
  the speed of the type. An ATR 72 flies 510 km an hour: its leg of 496
  km from London Luton to Belfast had 66 minutes in the schedule, and
  the least that the type can fly is 78. 11,301 of the 103,688 legs of
  the default world were under the least block of their type. The block
  time of a leg is now the figure of its type in a table of the minutes
  ramp to ramp that were flown (`scripts/block_table.py`,
  `internal/refdata/data/block-times.csv`), and it is never under the
  least block (`world.ScheduledBlock`). The leg from Luton has 90
  minutes. On the mean leg of the default world the Airbus A320 has 6.7
  minutes more, the A321 6.3 more and the ATR 72 12.9 more. The Boeing
  787-9 has 15.1 fewer and the 777-300ER 35.5 fewer. The default world
  has 32,115 aircraft in lines, where it had 31,552, and no leg under
  the least block.
- **The scheduled block of a leg was the mean of the minutes that were
  flown, and each leg flew it to the minute.** The table of the block
  times has the mean ramp minutes of a type over a distance. A schedule
  has more minutes: in the on-time record of November 2025 the scheduled
  minutes are 5.2 over the mean flown minutes, and 75 flights in 100 are
  flown in their scheduled minutes. The plan flew each leg in its block,
  less 0 to 8 minutes for a leg that left late. A late aircraft got back
  only the 2 to 5 minutes of a turn. On a flown Tuesday of 8 carriers,
  Ryanair had 78 legs in 100 on time on the first leg of a line and 31
  on the seventh. Fixed on 1 January 2027. The scheduled block is the
  flown figure and the allowance of its distance, 4 to 8 minutes
  (`world.ScheduledBlockFor`,
  `internal/refdata/data/block-allowance.csv`). The simulator draws the
  minutes that a leg flies around the flown figure
  (`world.FlownBlock`), and a leg can land before its time. With the
  draw of the gate at the sizes of the first leg of the record, Ryanair
  has 84 legs in 100 on time on the first leg of a line of a flown
  Tuesday and 48 on the seventh. The default
  world has 32,580 aircraft in lines, where it had 32,115
  ([noc.md](noc.md), "The allowance of a schedule" and "The flown block
  of a leg").
- **The draw of a delay had the late aircraft in it, and the plan added
  the late aircraft again.** `delayFor` had 38 flights in 100 late by 1
  minute or more and 19 by 15 or more. Those are near the delay at the
  gate of each leg in the on-time record of the United States for
  November 2025, 34.0 and 19.7, which has the late aircraft in it. The
  first leg of an aircraft's day waits for no aircraft: the record has
  21.2 first legs in 100 late by 1 minute or more, 10.9 by 15 or more, 5.8
  by 45 or more and 2.2 by 120 or more, and the draw now has 21, 11, 6 and
  2. On 30 January 2027 the flights of the 8 carriers of the measure came
  in less than 15 minutes late 83.8 times in 100, where they did 77.4
  times and the record has 79.6; they left 15 minutes late or more 16.7
  times in 100, where they did 25.0 times and the record has 19.7. The
  draw had 1 flight in 100 late by 2 hours or more and now has 2, as the
  record's first legs have, and the law owes most for those: the line
  passenger rights of that day is 3,116.2 thousand dollars, where the
  draw of before gave 1,976.9 with the same causes. It is 4.48 United
  States dollars for each passenger carried: Air Canada 5.69, WestJet
  8.06. The scorecard pays each passenger whom the law owes, and no page
  that was read has the share of passengers who claim.
- **The estimate of the arrival in a departure message was the
  scheduled arrival and the delay of the departure.** The leg lands at
  its scheduled arrival and its arrival delay, which has the flown block
  of the leg in it since 1 January 2027: the estimate was later than the
  landing for 3 legs in 4, by 7 minutes at the middle. Fixed on 1
  January 2027: the estimate is the arrival that the day has for the
  flight when it leaves (`estimate`, `internal/host/host.go`). A leg
  that leaves on time and flies 7 minutes less than its block has an
  estimate 7 minutes before its scheduled arrival.

- **The desk's solver planned a ferry for an aircraft that no crew could
  come to.** Fixed on 1 January 2027, in jetway and in the world. The
  solver of jetway (`pkg/recovery`) had a ferry leave after a notice of
  45 minutes from any airport, and it had no pilots for a ferry in its
  problem. The plan of the day refused such a ferry with the words of
  the crew member's machine, so the day that the desk got was not the
  day that the plan said. In the test of the desk
  (`TestTheDeskThatSolvesTheDayThroughTheWorldsServer`) an aircraft of
  UA begins the day at Denver, which is no crew base. The plan said
  503,000 cents with 1 ferry at 0545. The desk carried it out, the ferry
  did not fly, 2 flights were cancelled, and the day cost 2,400,000
  cents. An aircraft of the problem now says when it can leave as a
  ferry from where it stands: a minute (`Aircraft.FerryFrom`), the
  flight of the problem that its pilots ride (`Aircraft.FerryRide`), or
  the word that no pilots come. The plan of the day fills that from its
  own rule for the pilots of a ferry (`ownPilots` in
  `internal/dayplan/lines.go`, which the plan itself asks before the
  roster names the pilots): a crew that a leg which did not fly left
  with the aircraft, reserves at a crew base 90 minutes after a callout,
  or pilots who ride a flight of the carrier from a crew base and are
  there 30 minutes after it lands. The desk that carries a plan out now
  asks for a ferry as the desk that mends a line does, with the ride
  (`askFerry`). In the test the plan now says 2,800,000 cents with no
  ferry, the desk asks for none, and the day as flown costs 2,400,000:
  the plan less 100,000 of legs with another aircraft and 300,000 of an
  aircraft out of place, which the count of the day as flown does not
  have. `TestTheDeskThatSolvesHoldsAFerryToItsPilots` has a ferry after
  a ride, out at 1030 in the plan and in the day, and a ferry at a crew
  base, out at 0630 in both. A ride is a flight and not a minute,
  because a plan can give the ride to the aircraft that waits for the
  pilots: with a minute alone and the passengers at 2 the plan of that
  test said 3,548,000 cents with a ferry that waited for its own ride.
  Not done: the 3 entries at the end of
  [the desk that solves the day and the crews](#open-the-desk-that-solves-the-day-and-the-crews).

- **The plan of the day cancelled a flight that the solver held for its
  own aircraft.** Fixed on 1 January 2027, in jetway and in the world.
  Found on the same day, in the test of the desk with the passengers at
  2 in the policy. The solver's plan had N2 fly the 2 flights of N1,
  come back to Chicago at 1200, and fly its own UA21 at 1230, 270
  minutes late: 3,943,000 cents, 57,000 less than with UA21 cancelled.
  The solver flies a flight that it holds at the place of its hold among
  the flights. The pass of the plan of the day worked each leg at the
  place of its scheduled time (`at := f.DepMin` in
  `internal/dayplan/lines.go`). It worked UA21 when N2 was at Boston and
  cancelled it for its aircraft: 2 flights cancelled where the plan said
  1, and a day of 3,600,000 cents. No move was refused, so the desk did
  not see it. A plan of the solver now says the minute to which it holds
  a flight (`FlightPlan.Held` of `pkg/recovery`). The desk keeps it
  (`Flight.HeldTo`), the pass works the leg at that place (`heldTo` and
  `workedAt`), and the fleet follows the aircraft in the same order. The
  crew of a later leg of the held leg's duty is where the held leg
  begins, as in the solver. The next problem of the solver has the hold
  (`Flight.Held`), so its day with no move is the plan's day. In the
  test the day as flown now has UA21 270 minutes late and 1 flight
  cancelled, and costs 3,243,000 cents: the plan less 100,000 of legs
  with another aircraft and 600,000 of 2 aircraft out of place.
  `TestAHeldFlightIsWorkedAtThePlaceOfItsHold` has the steps by hand.
  Not done: a later leg of the duty that a reserve crew takes while the
  held leg waits. The run of the duty then begins at that leg, and no
  test has the held leg after it. A hold of a seat (`retime`) keeps the
  place of the scheduled time.

- **The desk's solver did not take an aircraft from an earlier flight of
  its own.** Fixed on 1 January 2027, in jetway and in the world. Found
  on the same day, in the test of the desk. N1 is at Denver and its 2
  flights from Chicago, with 140 passengers, have no aircraft. The
  solver's plan cost 2,800,000 cents: N2 flew the 2 flights, and the 2
  flights of N2 with 40 passengers were cancelled. A plan by hand costs
  1,300,000 cents: N3 flies the 2 flights in place of UA31, which leaves
  Chicago 1 hour earlier with no passenger. That is 600,000 for UA31
  cancelled, 100,000 for 2 legs with another aircraft, and 600,000 for
  N1 and N3 out of place at night. The search of `pkg/recovery` gave a
  flight in trouble only an aircraft that is at the station when the
  flight leaves (`there`). It now also tries up to 2 aircraft that leave
  the station before the flight (`leaving`), each only when the flights
  that it gives up cost less to lose than the flight: the cost of a
  cancelled flight and of each passenger with no seat. The solver's plan
  of the test is now the 1,300,000. The desk that carries a plan out now
  gives a leg that the plan does not fly the aircraft of the plan too:
  UA31 has N1, which is at Denver, and is cancelled for its aircraft.
  Before, UA31 kept N3, flew at 0600, and took N3 away from the flight
  that the plan gave it. The day as flown costs 600,000 cents with the
  morning at 0, where the plan says 700,000 with 100,000 of legs with
  another aircraft. Not done: the measure is narrow. It counts each
  passenger of a flight that is given up as a passenger with no seat,
  and some of them have a seat on the flight that the aircraft takes, so
  the search does not try some changes that cost less.

- **A crew was wherever its duty began.** Fixed on 1 January 2027. The
  owner's words of 31 December 2026: "planes needing crews, crews not
  being able to relocate instantly". The roster took the members of a
  crew base in their turn for each duty, and did not ask where the day
  before had left them: a member had no place. In the gate's world 1,753
  of 2,211 duties began away from the base of their members, and in
  1,748 of those no member had ended the day before at that station. A
  carrier had its hub and 2 more bases at most, so easyJet had 1 base
  and lines at 30 airports. A member now has a place, which
  `Roster.land` writes when the day ends, and a duty takes the members
  who are at its station (`internal/workforce/night.go`,
  [laws.md](laws.md)). The bases are the hub and each station where 2
  or more lines begin their day and 2 or more end it. The cost,
  measured on 1 January 2027 on a calm day with no airport limit, by a
  plan and a roster with no minute flown: the gate's world cancelled 9,
  7 and 7 legs for crew on days 1, 2 and 3 before, and 3, 8 and 22
  after; its first 12 carriers had 30,324 members before and 30,949
  after. The open entries at the end of this file have what the 8 and
  the 22 are.
- **A ferry left with a pilot who was sick.** Fixed on 1 January 2027.
  2 live worlds had a breach of L5 at 1 minute: "LS9047 has first
  officer LS-FO-00312, who is sick". The roster names the reserve pilots
  of a ferry 1 time, at the callout. A sick-out in the day asks each
  member who has not reported, and a pilot of a ferry whose report was
  still to come could call (`internal/workforce/workforce.go`,
  `SickCalls`). The plan finds such a call for the duty of a line when
  it checks the duty at its report, and it checks no duty of a ferry.
  The world worked again only the line of an aircraft with a flight to
  come (`internal/sim/noc.go`, the event "sickout"), and an aircraft
  whose only leg to come was the ferry kept the pilot. The roster now
  takes the pilot off the ferry at the call, and the next reserve of the
  base who is on call and can fly it has the position
  (`sickCall`). With no such reserve the position is open, the world
  works the line of the ferry's aircraft again, and the ferry does not
  fly. The world's part has no test of its own.

- **A member rode a flight that left before the member was in.** Fixed
  on 1 January 2027. The roster decides a ride when its day begins, at
  the times of the schedule, and nothing held a ride of 2 flights
  against the day as it was flown. A release gate had 8 members of
  TUIfly on a ride from Duesseldorf to Munich by Palma: the first
  flight landed 24 minutes late, 7 minutes before the second left, and
  the picture of the laws had the 8 on both. L4 had 8 breaches. A
  member now goes as far as the flights of a ride carry the member
  (`internal/workforce/night.go`, `Carried`): a flight that does not
  fly carries nobody, and a flight that leaves less than 30 minutes
  after the flight before it landed leaves without the member. The
  roster puts the member at the last airport that a flight reached,
  with a record to that flight, and the picture has the same flights as
  tasks (`internal/sim/laws.go`). Until then a ride with 1 flight that
  did not fly moved nobody, also when the first flight had flown. The
  picture's part has no test of its own.
- **The plan did not look again at the ride of a member whom it had
  sent.** Fixed on 1 January 2027. The plan names the flight that a crew
  rides to a leg when it works the line of the leg. The flight is on
  another line, and a later pass can make it late or cancel it. On a
  calm day of the gate's world 2 members were on a leg that left 6
  hours before their ride did, and 13 of the first 54 breaches of L4 of
  the default world were of this kind. 2 causes. The
  plan sent a member on a later leg of the leg's own aircraft, which
  leaves when the leg has flown: U2764 from Fuerteventura waited 600
  minutes for a captain on U2761. And no line was worked again when the
  flight of a ride had another time. The plan now sends nobody on a
  flight that the aircraft of the leg flies after the leg, and refuses
  a seat that names one (`internal/dayplan/lines.go`, `send`,
  `flownAfter`). A leg is worked again when the flight of its ride does
  not land at the minute that the leg was worked with, or no longer
  flies (`rideAgain`). A crew that the plan sent, and that has not
  reported, is chosen again when its flight no longer brings it within
  180 minutes of the leg. A flight that a pass has put back and not yet
  worked has the minute of the pass before (`landsAt`): that part has
  no test.
- **The picture of the laws had the crews of a duty in the order of the
  departures as flown.** Fixed on 1 January 2027. The roster has the
  crews of a duty as stages, 1 for each callout, in the order of the
  schedule. A leg that a swap gave to another aircraft can leave before
  an earlier leg of its duty, with a reserve crew. The picture then had
  the reserve crew on the earlier leg: 18 breaches of L4 on a calm day
  of the default world, each a fault of the picture
  (`internal/sim/laws.go`, `inDutyOrder`).
- **A pilot who stayed on a duty after a callout was held against the
  report of the members who came.** Fixed on 1 January 2027. After a
  callout the plan describes a duty to the roster from the leg of the
  callout, with the report of the members who came. A pilot who stayed
  had reported before, and had flown the legs before. 2 cases on a calm
  day of the default world: a pilot who reported at 2316 flew to 1224
  behind a flight attendant who was sent, 803 minutes with a limit of
  720; and a first officer who was legal at the gate flew a fifth leg
  behind a reserve captain who came 90 minutes later, 911 minutes with
  a limit of 870. The roster now holds a pilot who stays against the
  pilot's own report with the legs before the callout, in each check
  after it and when the callout is made (`internal/workforce/workforce.go`,
  `Check`, `relieve`, `wholeCrew`, `own`). A pilot who cannot fly the
  rest of the duty comes off with the others. A roster that starts again
  from a saved day does not have the legs before a callout.
- **In a world by the local clock the roster closed a carrier's day with
  the plan of the new day.** Fixed on 1 January 2027. The world took a
  carrier out of the day that ended, and then had its roster close that
  day (`internal/sim/roll.go`). The roster asks the world how each duty
  was flown, and the world answered from the plan of the carrier's day
  at that moment: the new day, with no leg cancelled. A crew whose last
  leg operations had cancelled was at the end of that leg. The world now
  names the plan of the day that ends while the rosters turn
  (`internal/sim/laws.go`, `turnRosters`). No world by the local clock
  was flown with it: the test is of that function.
- **The report of the world had the words of 3 breaches of a law.** Fixed
  on 1 January 2027. `/invariants.json` has the first 20 breaches of
  each law with their words (`firsts`), and the view of a carrier's
  operations centre the first 3 (`internal/sim/invariants_laws.go`).
  A gate with 13 breaches of L4 had the cause of 3 in its report.
- **The world said that its day's loop stood, and not what it waited
  for.** Fixed on 1 January 2027. A flown world of 8 carriers stood for
  31 and 33 seconds "between 2 turns" in its second day, and 1 carrier
  lost its link to the switch in the same minute. The warning had the
  count of the goroutines, 347 and 1,480, and no more: the profile of
  `skyd -pprof` must be asked for at that minute, and nobody was there.
  With `skyd -stall-dir DIR` the world writes what each goroutine does
  to a new file of the directory when the loop has not turned for 30
  seconds, 1 file for each time that the loop stands, and the warning
  names the file (`watchOnce`, `writeStall` in
  `internal/sim/behind.go`). Only the user of the process can read the
  file. The cause of that stall is not found yet: see "A carrier's side
  of its link did not read for 30 seconds" in the open list of the day.
- **A flight between 2 regions earned less than the reports.** A market
  between 2 regions had the line of the fare report of the United
  States at its length, and that report has no such market. On the
  world by the local clock, in a week at $2.06 a gallon, a passenger of
  the world's United brought 14.22 cents for a mile on the Atlantic
  with the fares, the extras and the award travel together. United,
  Delta and American report 16.73 to 19.11. Found and fixed on 1
  January 2027. Such a market now has a factor of its 2 regions
  (`tariff.BetweenFare`). With it the fares, the extras and the award
  travel of a passenger of a region together, less the miles earned,
  are the passenger revenue that carriers report for the region:
  United's 10-K has the fees of a trip and the award travel in its
  passenger revenue. The figures are of the forms 10-K of the 3
  carriers with the table T-100, and of Lufthansa Group's traffic
  regions for the markets of Europe. After the rule the world's United
  has 17.90 cents on the Atlantic, 15.42 on the Pacific and 18.26 to
  Latin America. A pair of regions with no report keeps the line
  ([business.md](business.md#carriers-outside-the-united-states), "The
  long flights against the reports"). "Open: money" has what is left.
- **The rate for staff and overheads took the cost table at a haul by
  seats.** The table of the Airline Data Project is at a stage of 1,152
  miles, and a stage there is the miles that the aircraft fly over
  their departures: its glossary says so, and the base is a row of its
  table "Average Stage Length Flown of Total Operating Fleet". The rate
  took the table at the seat-miles of a carrier's own flights over
  their seats. A carrier whose large aircraft fly its long flights has
  a longer haul by seats, and the table gave it a cost that was too
  low. The world's United had 1,667 miles where its stage by departures
  is 1,479, and 11.79 cents where the table has 12.52. Air Canada had
  2,162 miles against 1,565, and 10.35 cents against 12.17. Found and
  fixed on 1 January 2027. A carrier that has the table itself, or an
  estimate of a share of it, now has the table at its stage by
  departures. A carrier whose share is from a report keeps its haul by
  seats, because the haul of the report is a sector length or a
  passenger's trip (`stage` in `internal/sim/overheads.go`). The
  version of the models is 6, and a saved rate is worked out again
  ([business.md](business.md#staff-and-overheads-that-the-world-does-not-model),
  "The haul"). "Open: money" has what is left.
- **A member stayed on a duty at a callout while the member was at
  another airport.** A duty began at a station that is no crew base
  with a position open, and its first leg did not fly. At a crew base
  the plan then asked for a crew for the next leg of the duty. The
  roster gave the open position to a reserve and kept each member of
  the duty, and nobody asked where they were (`wholeCrew`). A release
  gate of 1 January 2027 had "flight attendant AF-FA-00521 is at NUE
  (the day before ended there), and AF29 CDG-CLY leaves CDG at 0321+1"
  for 2 members. Found and fixed on 1 January 2027. The plan says with
  each callout where a leg that did not fly left the crew
  (`dayplan.DutyRef.CrewAt`). The roster keeps a member only when the
  member is at the station of the leg, and the others come off the duty
  where they are (`crewPlace`). A crew that reserves relieve while it is
  at another airport stays there too: until that day the roster had its
  members where the reserves took the duty over.
- **A leg with a reserve for a part of its crew left before the members
  who stayed were at the aircraft.** When a crew comes off another
  aircraft late and a member of it cannot fly, a reserve takes that
  place. The plan took the wait for the crew off the leg, because a
  callout is 90 minutes and a crew that is later is not waited for.
  Since 31 December 2026 a call with a known minute has a shorter
  callout. The same gate had "TO188 STN-LPA leaves at 1703, 37 minutes
  after flight attendant TO-FA-01252 came in on TO187 LPA-STN at 1626:
  the connection is 40 minutes" for 5 members. Found and fixed on 1
  January 2027: the leg leaves at the later of the callout and the
  minute at which the members who stay are at the aircraft
  (`relieve` in `internal/dayplan/lines.go`).
- **A ferry left before the flight that its pilots rode had landed.**
  The pilots of a ferry can ride a flight to the aircraft. The plan read
  the arrival of that flight when it worked the ferry, and not again
  when the flight became late afterwards. On a calm day of the default
  world, by a plan and a roster with no loop, the law of a crew
  member's place had "DL9455 leaves at 1706, and captain DL-CA-03196 is
  on DL2095 NRT-BKK until 1806". Found and fixed on 1 January 2027: the
  look again at a positioned crew also holds for the ride of a ferry's
  pilots, and the line of the ferry's aircraft is worked again
  (`rideAgain`). A ferry on a line with no leg of the schedule is not
  looked at again.

## Open: the day and its clock

- **The tables of 14 days that were made before 25 December 2026 are of
  an older compile.** The owner's `world.json` was compiled on 1
  September 2026 with the default arguments. The compiler changed on 18
  November 2026: it plans a route out and back, with a turnaround by the
  type of aircraft. The same arguments then gave the same 103,688
  flights at other times, on 30,807 aircraft where the file had 39,940.
  Each table of 14 days in [noc.md](noc.md) that was made before 25
  December 2026 is of that file. The file was compiled again on 26
  December 2026: it has 31,561 aircraft in its lines and 1,210 out of
  them, and the tables since then are of it. The baseline of 14 days is
  of a later compile, with the cabins, on 27 December 2026: 31,552
  aircraft in its lines and 1,209 out of them.
- **The compiler's day is 0600 to 2200 UTC at each airport.** A
  departure at Los Angeles is drawn from 2200 to 1400 of its own clock.
  With the night rules, Santa Ana is open to a take-off for 6 of those
  16 hours and Sydney for 7. The schedule by the local clock does not
  have the fault, and the simulator does not fly it yet
  ([the schedule by the local clock](#open-the-schedule-by-the-local-clock)).
- **The desk gives a spare only to a flight whose aircraft goes
  technical.** It takes no spare for an aircraft that is out of place,
  or for one that is over the limit of its routine check. A swap in the
  plan is between 2 aircraft that each have a line, and a spare has
  none. The `swap` lever does not take a spare. The desk takes no spare
  for a leg that a limit of a deferred defect stops, and a spare has no
  defect: the plan draws none for an aircraft out of the lines.
- **A heavy check is a count of days.** The plan knows which aircraft of
  a fleet are in a heavy check, for how many days, and when each comes
  back. The check has no tasks, no hangar and no cost of its own. The
  names stay with the lines, so the aircraft of the lines are never in a
  heavy check under their own names. 21 days each 2 years, and 1 spare
  for each 40 lines, are the world's numbers inside public figures.
- **The days of a service that flies do not change.** A seat names the
  days of a service when it orders the service. No lever changes the
  days of a flight that is in the schedule.
- **The schedule file does not have the days of a flight.** `worldc
  -ssim` and the start pack of a carrier write each flight as a flight
  of the 1 date of the file, and a schedule that is read from a file has
  each flight on each day.
- **The travellers of a day are those of the United States in 2025.**
  The factors of the days of the week and of the months are from 1
  count of 1 country, for each market of the world. The factors of
  business travel are the world's numbers. The day's own travellers have
  the mix of the date and the count of each day.
- **A trial of the revenue desk sells each of its days as a day like
  today.** Each day of a trial has the flights of today and the
  travellers of today. The days that an arm learns from are not of the
  days of the week that follow.
- **The crews' duties of a day are cut from the legs of that day.** The
  roster has the crews of the lines of the week. Where a line has a
  rotation that is off in its middle, the day's duties are cut at other
  places than the roster's, and a duty can begin at an airport where the
  roster has no crew: the flight is cancelled for crew. In a test world
  of 16 aircraft, each with a rotation that is off on a Tuesday between
  2 that fly, 8 flights of the Tuesday were cancelled so. The compiler
  keeps the rotations of some days on aircraft of their own, so a
  compiled world has no such line, and the 14 days show no more
  cancellations for crew on a Tuesday or a Saturday. A schedule that is
  made by hand can have one.
- **An aircraft that rests out of place is not ferried on its day of
  rest.** The plan works a ferry with the legs of an aircraft's line,
  and an aircraft with no leg on a day has no line: the `ferry` lever
  refuses it, and the desk's list of the aircraft that the day leaves
  out of place does not have it. It stays where it is, and the desk of
  the next day ferries it or its first leg has no aircraft.
- **The fare rules of a stay are of the date of the wire.** A fare that
  wants a Saturday night reads the dates of the booking, and the world
  sells 1 date of the wire on each day. The way home of a round trip is
  a flight of the day of the return by the calendar.
- **A joined world has its own calendar.** This world does not know the
  day of a world that has joined it. Its travellers are offered each
  flight of the other world's week, and a traveller of the other world
  who asks for a seat on a flight of this world that is off today is
  refused by the carrier's system.
- **A run and a recording do not say their days of the week.** The
  standings of a run are the mean of its days, which are different days
  of the week, and a comparison with the days before a run can be of
  other days. A recording has the minute of the day and no date.
- **A carrier's gates are counted from the lines of the day.** On a
  Tuesday and a Saturday a carrier has fewer lines, and can have a gate
  fewer than on the other days.
- **The calendar is for a world on 1 machine.** A machine's plan has
  the date of the machine's own day number, and takes it at each of its
  own midnights. A region whose economy is given another start than the
  core's flies another day of the week. A machine that only sells has
  no midnight: its plan stays on the day of the week of its start, and
  its travellers are offered the flights of that day. `skyd` says so in
  its log when `-calendar` is set with a role. Not tried on 2 machines.
- **A night rule can put a flight out of the airports' order.** The
  airports work the flights in the order of time. Where the desk cancels
  a flight for a night rule, another flight can then have an earlier
  time: a swap gave 1 aircraft both flights, and the aircraft is now
  free. The airports work that flight next, after flights that left
  later, and its wait at the runway is of a later minute than its own.
  On a day of the compiled sky, 1 such pair of flights was seen. This
  was so before a crew could change aircraft.
- **The pads of an airport in the snow of a drawn system.** Since 26
  December 2026 a weather system that the world draws brings snow to the
  airports under it that are cold enough on the day, on 105 days of
  2027. The pads of an airport take half of the normal rate of its
  runway, and at a hub the queue for them grows for the hours of the
  snow. On 22 January 2027 a departure that is de-iced keeps its gate 60
  minutes for it as a mean, and the longest keeps it 304. With the
  rosters and the desks, a day of that date has 14 to 19 more cancelled
  flights and about 840 more minutes of waits for gates. 5 days of it
  were flown, and 14 days of a date with snow were not. The times of a
  de-icing, the rate of the pads, the holdover time and the spread of a
  day's temperature are the world's numbers. No measurement of an
  airport was read to hold the rate of the pads against. See "De-icing"
  and "What the airports cost a day" in [noc.md](noc.md).
- **A carrier's gates are 1 group.** A gate has 1 of 2 sizes and no
  terminal, and 2 carriers share none. The count of the gates of each
  size is from the schedule, with a margin that is the world's number.
  The aircraft of a first departure and of a last arrival take no gate.
  A seat chooses a remote stand or a tow for an arrival only when it is
  asked, before the arrival asks for a gate. The autopilot tows no
  aircraft for an arrival. See "The gates" in [noc.md](noc.md).
- **The policy to hold a departure before its de-icing changes no day
  of drawn weather.** A departure is de-iced a second time only when the
  queue for the runway is longer than the holdover time. The pads are
  slower than the runway under each system that the world draws, so
  that queue does not form. The lever `deice` changes a day only when
  somebody adds weather that leaves the runway less than half of its
  rate.
- **The bags of a flight that lands at another airport are not
  worked.** The passengers are carried on to their own airport. The bag
  office there does not work the flight, so a bag that the flight left
  behind has no file.
- **The flight that carries diverted passengers on is not in the plan.**
  It has no aircraft and no crew, and the scorecard has $300 for each
  passenger. The desk's ferry brings the aircraft apart from it.
- **The desk's recovery of a line does not wait for an airport to
  open.** It flies no ferry that would land while a night rule closes
  the airport, and the leg stays cancelled. The `ferry` lever and the
  desk's ferry for the morning leave later and land when the airport
  opens.
- **A recorded diversion has no passengers carried on.** Neither has a
  flight that goes to another airport because an event closed its own.
- **A night rule that is a count or a quota is not in the plan.** London
  Heathrow, Amsterdam and Paris Charles de Gaulle are open all night in
  the world.
- **A program of the command centre is issued 1 time.** The command
  centre does not extend a ground delay program, revise its rate or
  cancel it before its end. Weather that is added 2 times at 1 airport
  gives 2 programs, and a flight in both has the longer wait. The
  advisory has the waits of the time of issue: the exchanges of the
  carriers and compression change them, and no advisory follows.
- **An airspace flow program takes second place.** A flight that a
  ground delay program or a ground stop holds takes its slot at the
  airspace first, at the time that its wait gives. A flight that only
  the airspace flow program holds takes a slot that is left, and can
  wait long: in 1 test of the plan a flight waits 50 minutes where it
  waited 10 with no program at its airport. A ground delay program that
  is issued after the airspace flow program does not take a flight out
  of it.
- **A reroute and an airspace flow program about 1 airspace both take a
  flight.** The flight waits for its slot at the airspace, and flies
  around the airspace too. Its row at the flow desk has 1 choice of a
  route, that of the first of the 2.
- **The centre of an airport is that of the nearest airport of a table
  of 44.** The world has no map of the centres. An airport near a
  boundary can be in the wrong centre, and a scope of centres then takes
  or leaves its departures in error. See "Flow management in the United
  States" in [noc.md](noc.md).
- **A program takes no flight within Alaska or within Hawaii.** The
  scope of a program is the contiguous United States and the airports
  that the program names.
- **The flow desk's row can name an exchange that the plan refuses.**
  The row has the exchange that saves the most seat-minutes. The plan
  works the 2 lines again only when the exchange is asked for, and
  refuses it when it cancels a flight or calls a reserve crew.
- **An exchange of slots can cancel a flight at another airport.** The
  plan tries an exchange with the lines of the 2 flights, and not with
  the airports. The 2 flights then leave at other times, the queues for
  the pads, the runways and the gates move, and a crew at its limit can
  be too late. The plan cannot take a trial with the airports back: they
  do not come back to the state that they had. The figures are under
  "What flow management costs a day" in [noc.md](noc.md). The desk on
  autopilot makes no exchange for that reason.
- **A wait on the ground in place of a reroute is not checked.** A seat
  that answers `ground` holds the flight to the end of the reroute. The
  plan does not refuse the answer when the wait takes a crew out of its
  duty time, as it refuses an exchange.
- **A carrier hears the time of a flight in a program with no message.**
  The world files the expect departure clearance time with the carrier's
  operations. The FAA's data exchange with the carriers is in documents
  that are files, and was not read.

- **A restart does not give back all of the day.** The carriers'
  departure control is in memory: the passengers who were accepted and
  the bags that were loaded are gone. The bookings of a world with no
  database are in memory too, and the fill writes the day's books again.
  A world that stops with no warning has the day of its last write, which
  is at most 6 seconds old on `world.json`. The list of the events that
  were added to the day is not kept. The programs of the command centre
  and their slots are kept with the plan. The advisories are not: a
  world that starts again sends the advisory of each program again, with
  a new number, and counts the exchanges of the flow desks from 0.
- **Memory with the coupons.** A world with its books in memory writes each
  coupon at check-in, at the gate and at the door, and keeps each write as
  an event. The recorded day with 5 carriers took about 16 to 17 GB with
  them, and about 14 to 15 GB without. An event of a coupon then took 333
  bytes. jetway v0.1.129 keeps it in 196 bytes, measured on a day of 4
  carriers: see
  [what the coupons cost](run-a-carrier.md#what-the-coupons-cost). The
  recorded day was not run again. `-coupons "the door"` writes 1 time,
  and is the default for a world with its books in a database.
- **Memory with the brands, the groups and the programmes.** The same
  world took about 19 GB on 25 December 2026, with the coupons at each
  step. Where the 2 GB more go is not measured.
- **The groups of a day ask at 1 minute.** At midnight each group that
  wants space on the flights of the next day asks, and each request has
  the same deadline. United had 58 requests at 1 midnight of the
  recorded day. A seat that holds pricing answers as many as it can
  before the deadline, and the others take the desk's own answer.
- **Departures before 03:00.** Their ground timetable starts the evening
  before. Midnight then purges the book and writes the new day's, in the
  middle of their check-in. 3,623 flights in `thanksgiving.json` leave
  before 03:00. Seen on 20 December 2026: at 30 times real time, the 579
  flights that left between 01:24 and 02:14 of a second day left 473
  bags behind. A day that starts with the world has none: the first
  evening of the same world lost no bag in 3,317 flights. With the
  cabins, passengers of business and of premium economy on those
  flights find no seat in their cabin and fly in a cabin behind, and
  the carrier owes each a part of the fare. Seen on 27 December 2026
  on a live world of 6 carriers and 2,116 flights that started at
  16:13 of its first day. On the second day 19 flights that left
  between 01:09 and 02:57 moved 132 passengers down for want of a
  seat, and no later flight had moved any at 04:28. Some of the 19
  boarded more passengers than they had booked: 150 where 102 were
  booked. The cost line `downgrades` had 915 to 32,728 dollars for a
  carrier at that time. A world of the same file that started at 05:40
  moved 1 passenger down on its first day and none on its second day
  at 04:14. Why the hour of the start matters is not found. The
  `flights` tool has `cabin_moves` for each such flight.
- **A sale in the first seconds of a new day is lost at the carrier.**
  The clock is held while the day turns, and the travellers go on
  buying. The books are purged after the coupon messages of the last
  doors are answered, which is 30 s at the most. A booking that a
  carrier confirmed in that time goes with the old day's books, in
  memory and in a database. A distribution system that keeps its book
  in memory still has its record of it. Seen on 30 December 2026 on a
  live world of 6 carriers with 120 bookings a minute: 1 booking at
  each of 2 midnights.
- **A distribution system's book in memory keeps the sales of the day
  before.** **reported.** Its book is bounded and is not purged at
  midnight. A record that it holds then is of a booking that the
  carrier no longer has. The ledger is counted again after midnight
  from the fill and from the systems' books, so a sale of the day
  before with a segment on the flown date is counted in the new day.
  On 30 December 2026 the settlements after 3 midnights of live worlds
  of 6 carriers had 15, 59 and 88 tickets of the systems that no
  carrier's book had. A book in a database has no such record: it goes
  whole at midnight, and the settlements after its midnights had none.
- **Without a fill, a booking for a later date stays in a database.**
  **reported.** A world with no `-fill` retires the records of the flown
  date at midnight and no other. A booking with a segment on a later
  date of the wire is never retired, because the world does not come to
  that date. In memory such a record leaves 1 day late, when it was
  last changed before the start of the day that ended.
- **A midnight that passes while the process is down is half a
  midnight.** The crews' records take the day, and the new day begins
  with the aircraft where they are. The day's books are not closed into
  the carriers' accounts, and the calendar of the economy does not move.
  A world that was down for 2 midnights or more begins 1 new day. In a
  world with a calendar the plan's day of the week moves on by 1 day,
  and the day number of the economy does not: the 2 agree again at the
  next start. The
  selling date of a synthetic world is the day of the start plus 30
  days: a world that starts again on another date has its saved day
  under the new date.
- **On a world of several machines the day runs while its books are
  written.** A machine that follows a core's clock does not stop it. At
  midnight the new day's bookings are written while the day runs, and
  until that is done the inventory holds the sold counts of the day
  before under the limits of the new day. On a world of 1 machine the
  clock now stops for the writing. Traced once, on 1 machine, before
  that change: the invariants check reported 1 cabin as sold 1 past its
  limit.
- **The sortation system, the name list cache and the datalink match by
  flight number.** On a number with several legs, 1 leg's landing
  removes the other leg's bag tags, and an aircraft report can land on
  the wrong leg. 3,723 flight numbers in `thanksgiving.json` fly more
  than 1 leg. `world.json` has none. Reported by 3 reviewers.
- **With `-regionals mainline`, an aircraft that flies for 2 carriers
  does not move.** An aircraft goes to the carrier that sells its
  flights only when that carrier sells all of them and one other
  carrier flies all of them. Each regional aircraft of
  `thanksgiving.json` is so. A schedule from an SSIM file has tails that
  the simulator chains, and a chain can have flights for 2 carriers.
  Those flights stay with the regional carrier. The schedule file that
  the world writes does not say who flies a regional flight.
- **A world with no fill and no calendar keeps the travellers of a day
  in its book on the day after.** Found on 1 January 2027, by a test:
  3 seats that were sold on a flight are in its book and in its count
  after 1 midnight, and go at the second. The world flies the same
  date again, so they are bookings of the flight of the new day. No
  cabin loses its seats there, and law L14 has no breach. A world with
  the calendar gives its books up at a turn; this one does not, so a
  test that turns a day with no fill reads what it did before.
- **A world with the calendar and no fill that starts again on a
  database keeps the records of the run before.** Not measured. The
  start of a world takes the books only when the world writes them
  again.
- **A turn of a carrier's day holds the clock of the world while the
  book of the new day is written.** On 1 January 2027 a world of 6
  carriers by the local clock ran for 300 seconds at a pace of 480, with
  its books in memory, a fill of 0.85 and 2 workers of the fill. 3 days
  turned, and the clock was held for 16.7, 13.0 and 8.7 seconds. 87 in
  100 of a turn was the fill of the new day (`fillDayOf`), 5 in 100 the
  first steps of the early flights, 5 in 100 the wait for the lock of
  the turn, and 3 in 100 the close of the day. At that pace 1 second is
  8 minutes of the day: the 3 holds are the time in which the world
  flies 134, 104 and 70 minutes. A clock for the carrier that turns, with
  the other carriers not held, would leave that carrier as many minutes
  behind them, and a passenger who connects between 2 carriers would
  meet 2 times of day. The start of the world holds the clock 80 to 97
  seconds for the same work. The cure is step 5 of `docs/the-calendar.md`,
  the book of 2 dates: the book of the new day is written while the
  clock runs, and the turn loads nothing.
- **A world that is stopped does not wait for each of its goroutines.**
  `Sim.Stop` ends the day's loop, and it waits for the loop and for the
  desks at work, 2 seconds at the most. A small world has about 80
  goroutines more: the links of the tenants, the readers of the lobby
  and of the scores, the taps of the bus, and those of the jetway nodes.
  They end when the context of the world ends, and Stop does not wait
  for them. On a machine with no other work each of a world that only
  booted was gone 50 ms after Stop. Of a world that flew, 5 were there
  when Stop returned, 2 after 2 seconds and 0 after 10. A process that
  stops a world and then reads its files or its memory at once can meet
  a goroutine that still runs. To wait for each, each of the 88 `go`
  statements of `internal/sim` and `internal/host` must start its
  goroutine through 1 function of the world.
- **A carrier's side of its link did not read for 30 seconds.** Found
  on 1 January 2027 in a flown world of 8 carriers by the local clock,
  at minute 1010 of its second day. The day's loop had not turned for
  31 seconds and then for 33, "between 2 turns", and the goroutines
  went from 347 to 1,480. The world told 11 late flights of United
  their new times. 52 seconds later the switch closed United's link:
  1 write to United did not end in 30 seconds. United's side found the
  close 83 seconds later, at its own next write, so its reader was not
  in a read. The 15 other links stayed up. The cause is not found. By
  reading, no 2 locks are taken in 2 orders on that path. 1 wait is
  there with no lock: the handler of a carrier's link sends its answers
  through the outbox of the same link, and a send waits up to 5 seconds
  for room, so a full outbox costs the reader up to 5 seconds for each
  message that needs an answer. The telling of a new time also holds 1
  lock of the tenant for all the messages of 1 flight
  (`internal/host/retime.go`). A world that is started with
  `skyd -stall-dir` writes what each goroutine does at the next such
  stall. What came after the link was up again is a fault of the
  gateway and is told in jetway: the backlog of the peer waited out its
  backoff, and 373 messages were given up.
- **The delay of a leg at its gate has the late aircraft of the record
  in it.** `delayFor` draws 62 legs in 100 with no delay, 20 with 1 to
  15 minutes, 12 with 16 to 45, 5 with 46 to 120 and 1 with more. Each
  leg of the on-time record of November 2025 has 66.0, 14.9, 9.3, 6.7
  and 3.0, with its late aircraft. The plan then adds the late aircraft
  of the world. The first leg of a tail on a day of the record has no
  late aircraft: it has 79.1, 10.6, 4.8, 3.4 and 2.1. The record has 86
  to 93 legs in 100 on time on the first leg of a line, and the flown
  world has 78 to 86. The draw of the flown block has 2 legs in 100 that
  land 15 minutes late or more after a departure on time, and the record
  has 5.4: the ends of the record are the waits that the plan makes.
- **The estimate of the arrival in a departure message is the scheduled
  arrival and the delay of the departure.** The leg lands at its
  scheduled arrival and its arrival delay, which has the flown block of
  the leg in it since 1 January 2027. The estimate is later than the
  landing for 3 legs in 4, by 7 minutes at the middle. Until that day it
  was 0 to 8 minutes later, for a leg that left late. The ground system
  needs the arrival delay of the leg for a better estimate
  (`internal/host/host.go`). It is not changed.
- **A leg that lands before its time meets 3 rules that were made for a
  leg on time.** The figures are of the plan of 1 Tuesday of 8 carriers,
  12,679 legs, built with and without the draw of the flown block. A
  landing before the end of a rule of the night is closed, and the plan
  holds the leg at its gate of departure: 20 legs, for 151 minutes in
  all, where it held none (`internal/dayplan/surface.go`). A leg with a
  slot lands before the slot by the minutes that it flies under its
  block: 51 of the 77 legs with a slot, by 10 minutes in the mean, where
  25 did by 5 (`unqueued`, `internal/dayplan/record.go`). The minutes of
  the slots are the same, 1,223: the plan gives a slot by the schedule.
  The count of the gates of an airport is from the schedule, and a leg
  that is early waits for its gate: 19 legs for 144 minutes, where 6
  waited for 25. None of the 3 is changed.
- **The turn of a base has no minutes for a leg that flies over its
  block.** 1 leg in 5 flies more than its block, by 18 minutes at the
  most. The turn of a schedule is 2 to 5 minutes over the least turn,
  and the next leg of the aircraft then leaves late. In the plan of the
  same Tuesday 1,658 legs wait for their aircraft with the draw of the
  flown block, where 1,411 did, and the minutes of those waits are the
  same. With a least turn 10 minutes shorter 1,036 legs wait, and 69
  legs in 100 of Ryanair land on time on the sixth leg of a line, where
  60 do. The record has 7 to 14 minutes between the scheduled turn of a
  low-cost carrier and its least flown turn: see "The turn of a schedule
  is under the least turn of the record".
- **The flown block of a leg has no ends.** The draw has 2 legs in 100
  that land 15 minutes late or more after a departure on time, and the
  record has 5.4. The ends of the record are the waits that the plan
  makes: the slot, the hold, the queue for the runway and the de-icing.
  No measure says that those waits are as many minutes as the ends.
- **3 lines for a leg that lands before its time have no test.** An
  aircraft on the ground for a defect keeps the draw of a leg with no
  line (`internal/sim/noc.go`). The text of a late connection says 0
  minutes for an aircraft that is early
  (`internal/sim/connections.go`). The play of the desk has the draw of
  the day of the world (`noc.Model.Flown`), and no test reads it.

## Open: the schedule by the local clock

- **A world that is moved from 00:00 UTC differs on some runs in late
  August.** Found on 1 January 2027 by a sweep of the dates with
  `TestAShiftedCarrierFliesTheSameDays`. On 23 to 29 August the test
  fails on some runs and passes on others, with the same program. On
  the second day, 2 passengers miss a connection in 1 world and none
  in the other, or flight 0014 leaves 4 minutes late in 1 world and on
  time in the other. It is not a draw of the date: the same date gives
  the 2 results. The lead, by reading: the desk that holds a flight
  for connecting passengers works beside the loop, and the 2 do not
  have 1 order on those days. Not read further.

- **A passenger with no booking is on board with no record.** Found on
  31 December 2026. A passenger who comes to the airport with no
  booking is in departure control with no locator, and no book has a
  record of that passenger. Law L13 reads the books and does not see
  such a passenger.

Found on 30 December 2026. The owner reported 4 faults of the schedule:
it runs only on UTC, it has no connecting banks at the hubs, it picks an
aircraft by the distance, and its route map is of 2014. The compiler has
a schedule without them, `worldc -clock local`
([noc.md](noc.md#the-schedule-by-the-local-clock)). None of the 4 is in
the fixed list, because the world still flies the schedule of before.

- **The simulator does not fly the schedule by the local clock.** The
  simulator closes each carrier's day at 0000 UTC. The new schedule has
  a day for each carrier that begins at the carrier's `day_start`, and a
  departure after the UTC midnight has a minute over 1,440. The option
  is `utc` by default, and the default compiles the manifest of before,
  byte for byte. No day of the new schedule was flown: its figures are
  of the compiled manifest.
- **Each carrier turns its own day, and its book has 1 day.** Built on
  30 December 2026. In a world by the local clock the UTC day of the
  world turns at 0000 UTC, and each carrier's operating day turns at the
  carrier's `day_start` (`internal/sim/roll.go`). The world then has 2
  plans for some hours: the plan of the UTC day, and the plan of the day
  before for each carrier that is still in it. At its `day_start` a
  carrier's scorecard and its book of record close, its crews and its
  aircraft begin the next day from where the day left them, and its
  bookings are purged and written again. A carrier has the date at its
  hub as its date of the wire, and pays the fuel price of that date. The
  settlement and the billing between carriers, the network plans and
  the fuel fares stay with the UTC day. A flight of 2 carriers is
  compared by its UTC moment in the shop. A closure, a weather event
  and a flow program go to each of the 2 plans. With `day_start` 0 for
  each carrier and no `clock` in the manifest the world runs as before.
- **Open: a carrier's book is written when its day begins.** The contract
  of the operating day has 2 days in a carrier's book for some hours.
  That is not built, because the world flies 1 date of the wire again
  and again: 2 days of 1 flight need 2 dates. So the story of a flight
  is in its own operating day. A flight that leaves in the first 180
  minutes of a carrier's day has no step on the evening before: the
  airport has its name list, and the passengers who came to the counter
  before the day began, when the day begins and the book is written
  (`openEarly` in `internal/sim/roll.go`). 8,811 of the 105,073 flights
  of the world by the local clock leave in those 180 minutes. A flight
  of the day before that is in the air when the day begins lands at its
  own time, and the bookings of its passengers go with the day that
  ended. From then the loop reads the plan of the new day for it: it
  keeps its own delay, and it has the diversion of the next day's
  flight of its number when that flight has one. What such a flight
  loses was counted on 31 December 2026 in a live world of 6 carriers,
  over 6 day starts: 301 flights were in the air, with 17,774
  passengers and 7,157 bags on board, and 12,774 bookings went with the
  days that ended. Each of the 443 flights that landed after its
  carrier's day had turned landed at its own time, and its passengers
  are in the scorecard of the day in which it left: the door had
  counted them. The bag office worked at each of the 443 landings and
  had no bag to trace. 45 of the 23,319 seats of those bookings had a
  later flight in the booking: the fill writes no connection across the
  end of a carrier's day, so almost no connection is lost. 42 of the
  443 had the next day's flight of their number cancelled in the plan
  of the new day when they landed, and none had a diversion there. 7
  flights were late on the ground with their doors open, with 526
  passengers: the door counts those in the new day. These figures are
  too low for United and Air Canada. In that run the books of those 2
  carriers had lost the bookings of the flights that leave after 0000
  UTC (the entry "A carrier lost the bookings of its flights after 0000
  UTC"), and those are most of their flights that are in the air when
  their day begins: a flight of United in the air had 18 passengers on
  board, and a flight of British Airways had 124. The count was made
  again on the same day with the correction, in a world of the same 6
  carriers that flew 1.08 days with 2 processors. 303 flights were in
  the air at the 6 day starts, with 40,021 passengers and 15,959 bags
  on board: a flight of United had 138 passengers. 19,660 bookings with
  36,391 seats went with the days that ended, and 102 of those seats
  had a later flight in the booking, 101 of them of United. No bag was
  short at a day start. 355 flights landed after their carrier's day
  had turned, each at its own time: 30 had the next day's flight of
  their number cancelled in the plan of the new day, and none had a
  diversion there. 7 flights were late on the ground with their doors
  open, with 1,050 passengers. That world began 298 minutes before the
  day start of Qantas, so 20 of its 21 flights in the air had left
  before the world began and had no record. A sale that a carrier
  confirms in the seconds in which its book is purged is lost, and a
  cancellation of such a sale has no record at the carrier: 1 such
  message went to the dead letter queue in 1 live run of 6 carriers.
- **The seats of a type that the departure control did not have.** Until
  30 December 2026 the departure control opened a flight of a type that
  its fleet does not have with the default type, an Airbus A320 of 150
  seats at a network carrier, and the inventory sold the seats of the
  schedule. A live world of 6 carriers by the local clock denied
  boarding to 5,630 passengers of Emirates in 15 hours of 1 day, 1,860
  of Lufthansa, 1,185 of British Airways and 614 of Qantas: each on a
  flight of an A380, a 747-8, an A350-1000 or a 787-10. A world by the
  UTC clock of before had only types of the fleet. The departure control
  of a carrier now has a type for each type of its timetable, with 1
  main cabin of the seats of the schedule (`groundFleet` in
  `internal/host/ground.go`).
- **A carrier in the day before was read by the UTC day.** Until 30
  December 2026 each answer to a seat about its carrier was at the
  minute of the UTC day. After 0000 UTC a carrier that was 12 hours
  into its day had no flight flown and each flight "scheduled" in its
  exports, its pages and its tools. Each such answer is now at the
  carrier's own position, and `carrier_state` has `operating_day` with
  the position, the day number, the date, the `day_start` and the
  clock. The inventory of each carrier also had the day of the week of
  the UTC day: from 0000 UTC to its `day_start` a carrier had no seat on
  a flight that the next day of the week does not have, and
  `/invariants.json` showed each cabin of such a flight as sold over its
  seats. A carrier's systems now have the calendar of the carrier's own
  day, and the book of the day that ends goes before the carrier is in
  the new day. A test holds that only the lobby reads the clock of the
  whole world for a seat.
- **An amendment list for a flight with no name list.** A carrier kept
  what the name list of yesterday's flight said, under the same key as
  today's flight. A passenger who was moved to a flight hours before its
  name list had an amendment list sent, which the airport refused when
  its record of yesterday's flight was closed (`dcs: flight closed`). A
  carrier of a world by the local clock now lets the lists go when its
  day begins. A world by the UTC clock keeps them, because there the
  list of a flight of the first hours goes on the evening before: 11 of
  23 such refusals in a live run of the UTC world were of this kind. The
  12 others, and each one that stays in a world by the local clock, are
  an amendment for a flight whose door closed in the hour before.
- **The first day of a world began where the day before left its
  aircraft.** A world by the local clock has 2 plans from its start: the
  plan of the UTC day and the plan of the day before. The plan of the
  first day was made as the next day of the plan of the day before, and
  each aircraft began where that plan left it. That plan has its own
  cancelled flights, and no desk had worked on the aircraft that they
  left out of place. A world of 6 carriers cancelled 18 of the 306
  flights of the first 3 hours of United's first day for want of an
  aircraft, and 147 of the 4,804 flights after them; on its second day
  it cancelled none of the 282 flights of the first 3 hours. From 30
  December 2026 the first day of a world is built from the schedule, as
  in a world by the UTC clock, and a carrier that is in the day before
  at the start begins its first day in the same way: each aircraft is
  where its first flight leaves. The plan then cancels none of the 306
  and 12 of the 4,804.
- **Open: what the operating day does not yet reach.** A world by the
  local clock that starts again continues its saved day in the UTC day
  in which it stopped and in the UTC day after it. In the day after,
  no scorecard of a carrier's day that ended while the world was down
  is closed, and each book is written again. A world that starts 2 UTC
  midnights or more after it stopped builds the days of its carriers
  from the schedule. A world by the local clock runs on 1
  machine: `skyd` refuses `-role core`, `gds` and `region` for its
  manifest, because a region does not hold the clock of its core while
  a carrier's day turns and no test has flown such a turn. It joins no
  other world (`-peer-world`), because the carriers of a joined world
  are read by the UTC day. `-ssim` is refused with it, because the
  flights of a schedule file have the minutes of the UTC day.
  `-sell-days` over 1 does nothing in each world: no code reads it. The
  book of a distribution system is not purged when a carrier's day
  begins. Live selling uses the date of the world for each carrier, and
  a carrier whose hub is 1 date ahead sells that date. The advisories
  of the flow desk are of the plan of the UTC day. A roster of an
  operator that flies for 2 carriers has the day of the first of them.
  The times of the exports and of the pages are by the UTC clock. The
  hour that a traveller wants, the hours of the growth desk's new
  services and the night of a passenger's hotel are by the UTC minute.
  The replay world has no `day_start`.
- **A party that was off a flight flew it in 1 run of 2.** A party that
  did not board its first flight loses its second flight when the door
  of the first closes: the carrier takes it off the book and amends the
  name list. The amendment goes to the airport as a message, and the
  departure control does not take an accepted passenger off for it. The
  steps of 2 flights that are due in 1 turn of the day's loop work side
  by side, so the counter of the second flight accepted the party
  before the amendment in 1 run of a world and not in the next, and the
  party then flew with no booking. 1 world of 20 flights had 71, 74 or
  75 passengers on 1 flight in 6 runs. From 30 December 2026 the
  counter knows at once that a party is off the flight, in each order
  (`takenOff` in `internal/host/host.go`).
- **A carrier lost the bookings of its flights after 0000 UTC.** Each
  book forgets a record when its last flight left more than 3 hours
  ago. That pass runs each 10 minutes by the wall clock, and it took the
  date and the UTC time of a segment as an instant. A segment of a
  carrier's operating day has the 1 date of that day. For a carrier
  whose day begins after 0000 UTC of its date, a flight that leaves
  after the next 0000 UTC has a time that is early on that date: the
  pass read it as a flight of 24 hours before and took its record. A
  live world of 6 carriers showed it on 31 December 2026. The pass ran 2
  times and took 124,913 and 77,715 records. 716 of the 2,577 flights
  that leave at minute 1,440 of a carrier's day or later closed their
  doors with no name on the list, and 1,260 of them had a list that was
  not whole: 715 of the 716 were of United and Air Canada, and 1 was of
  British Airways. None of the 4,032 flights before minute 1,440 had a
  list that was not whole. Lufthansa, Qantas and Emirates lost none:
  their date is the UTC date after the one in which their day begins,
  and the instant of such a flight is then right. The defect came with
  the operating day of a carrier. No test met it: a test has no 10
  minutes of the wall clock. From 31 December 2026 the pass of a world
  by the local clock reads each segment by the operating day of the
  carrier that flies it (`keepByDay` in `internal/sim/retention.go`). A
  world by the UTC clock has the pass of before. A live world of the
  same 6 carriers with the correction flew 1.08 days: the pass ran 3
  times, and none of its 6,195 flights closed with no name.
- **A flight that was more than 3 hours late lost its bookings.** A
  book in memory forgets a record 3 hours after its last flight left, so
  that a day of 200 carriers does not fill the machine. In a world by
  the UTC clock the pass read the time that the booking has, which is
  the time of the schedule. A flight with a delay of 4 hours lost its
  bookings 1 hour before it left. When operations then cancelled it,
  the book had nobody to give another flight to. A flight that was
  cancelled lost its bookings 3 hours after its time of the schedule in
  each clock, also while its passengers waited for another flight. The
  rule is now the rule of the coupons: a record goes when each of its
  coupons is at an end, which is flown, exchanged, refunded or void. A
  leg is flown when its flight has left, by what happened and with the
  delay that the flight has (`flightHasLeft` and `couponAtEnd` in
  `internal/sim/retention.go`), and the record stays 3 hours after
  that. A place on a flight that is cancelled is a coupon that is not
  at an end: its record stays. The law of the bookings (L13) is in
  `/invariants.json` as `l13_bookings`: for each flight that has not
  left, the books have no fewer seats than the inventory has sold. The
  law reads the store's count of seats by flight, 1 read for a carrier.
- **Open: a book in a database is written 16 times slower than a book in
  memory, and the world waits for it after each midnight.** This is the
  owner's "most bookings are missing after midnight in the database".
  No booking is lost. At 0000 UTC a world by the UTC clock gives up the
  book of the day that ended and writes the bookings that the flights
  of the new day already hold. The clock is held until they are
  written. A live world of 6 carriers with its books in PostgreSQL was
  measured on 31 December 2026, with 3 processors and 2 writers of the
  fill. At midnight the database went from 240,376 records to 257, and
  the fill then wrote 305,071 records in 14 minutes 23 seconds: 21,200
  records a minute. For those minutes the database had a part of the
  day's bookings. The clock was held for 16 minutes 35 seconds, and
  after the fill the database had each record of it. A book in memory
  took 50.6 seconds for 288,155 records of United on the same day:
  341,000 a minute. The whole world has 13 times the flights of those 6
  carriers: at that rate its books take 3 hours after each midnight.
  The start of the same world held the clock for 36 minutes 52
  seconds: 10 minutes 26 seconds for the first prices of revenue
  management, 12 minutes 34 seconds for 240,261 records, and the rest
  for the count of the ledger from the records. The time is in the
  database's indexes. 20,000 of those records were copied into a table
  with no index in 1.2 seconds, into a table with the 4 plain indexes
  of the records table in 6.4 seconds, and into a table with those and
  the index of the whole record (`jsonb_path_ops`) in 15.8 seconds,
  while the fill ran on the same server. 2 other reads of each record
  of a carrier slow the same world: the network prices of a carrier
  read its whole book each time (`ListPNRs` with a limit of 1,000,000
  in `internal/host/network.go`), and the ledger is counted from each
  record after each fill. Not done: the cure is the store's
  (`pkg/store` of jetway: a load of a day with the indexes made after
  it) and the turn's (the book of the next day written before the day
  turns, which needs 2 operating days in a book).
- **Open: a message for a booking of the last seconds of a day has no
  record after midnight.** In the same live world 2 messages went to
  the dead letter queue when the book of the day went: "gateway: record
  decision: store: not found". Each was the answer to a booking that a
  traveller made as the day turned.
- **Open: the close of a day takes each record.** When a carrier's day
  ends, its book gives up each record, and the book of the new day is
  written. A record with a coupon that is not at an end goes with the
  others: the passenger of a flight that is cancelled and has no other
  flight yet, and the passenger of a flight that is late on the ground
  when the day turns. The rule of the coupons says that such a record
  stays. The book has 1 date of the wire for each day, so a record of
  the day before would be on the list of the flight of today: this
  waits for a book with 2 operating days.
- **A step of a flight did not wait for the name list.** A wave of the
  counter takes the parties that are in the record of the flight at that
  moment. The list and its amendments come to the record as messages,
  and no step waited for them but the first steps of a flight at a day
  start, with a limit of 30 seconds of the wall clock. A party whose
  name came after the last wave was not accepted, and the door then had
  each name and nobody on board: the day did not count the flight. A
  process that has too little of the machine showed it. With the race
  detector, 1 processor and background priority the test of a shifted
  carrier failed 3 of 9 runs on 31 December 2026: 2 flights of the
  first hours of a day closed with 103 and 43 names, as many as were
  sold, and 0 on board. No line of a wave shows those 2 flights: 10
  more runs, with 1 line at each wave of the counter and at the gate,
  did not have such a flight. The test of a flight across 0000 UTC failed 1
  time at a load of 58: 105 passengers were on board where the same
  flight in the other world had 115, and the count of the door was not
  of the whole list. From 31 December 2026 each step that reads the
  list waits until the airport has taken each message of the list and
  of its amendments that the carrier sent (`AwaitList` and
  `ListArrived` in `internal/host/host.go`): each wave of the counter,
  the close of the counter, the gate and the door. The carrier counts
  the messages that go and the airport those that it takes. The record
  of the flight does not answer the question: an amendment that deletes
  a party and an amendment that adds it again can be on their way while
  the record has the party as before, and a wave then met a name that
  the first of the 2 had deleted. The limit is 30 seconds of the time
  in which the world's clock runs. When the list does not come, 1 line
  with the flight says so, the step runs with the record as it is, and
  the later steps of that flight wait no more. The count is by the
  number of the flight, the date of the wire and the boarding point. A
  message of the day before that comes after a new list went is counted
  for the new list. A live world did not show the defect on 31
  December 2026. 2 worlds of 6 carriers flew 1.07 days at the same
  time, each with 2 processors at a pace of 480, 1 without the wait
  and 1 with it: none of the 6,021 and none of the 6,195 flights closed
  with nobody on board or with a list that was not whole, in each hour
  of a carrier's day, and no list was late for the limit.
- **A bag message that was late in a test cost the flight its bags.**
  The report of the hold waits for the bag messages of check-in, and
  the door waits for the report. The limit was 3 seconds of the wall
  clock. A test stops the clock at each step, so those 3 seconds were
  of the machine and not of the day. With the race detector, 1
  processor and background priority 5 of 10 runs of the test of a
  shifted carrier failed on 31 December 2026, and each of the 5 on the
  bags only: 1 world of the 3 had a cost line for bags and a count of
  bags that were not with their flight, and no door was without its
  list. The limit of a desk that waits for a message of its own now
  counts the time in which the world's clock runs (`waitFor` in
  `internal/host/wire.go`). While the clock stands a desk waits for 1
  minute at most. A world that runs has the limits of before. A live
  world holds its clock too, when a carrier's day begins and when the
  messages are late. Of the 2 live worlds of the entry before this one,
  the world without the change had 901 bags that were not with their
  flight at 6,638 landings, and 43 of them were of the flights of
  United that were in the air at its day start. The world with the
  change had 154 at 6,756 landings and none at that day start. The 2
  worlds are 1 run each: the cause of the difference is not proven.
- **Open: the steps of 1 flight that wait for a list have no order
  when the list comes.** The loop starts the steps of a turn for each
  flight, and it does not wait for the steps of the turn before. While
  a list is late for more than 1 turn, the steps of 2 turns wait. When
  the list comes they run in the order in which the machine takes them:
  the close of the counter can come before the last wave. Before 31
  December 2026 such a flight had nobody on board, so the day is not
  worse for it. The cure is that a step of a flight starts when the
  step before it of that flight is done.
- **Open: the passengers' day of a shifted carrier.** The test of a
  carrier whose day is moved by 9 and by 19 hours has each figure the
  same on 24 January, 15 July and 1 October, but for 3 figures of the
  passengers' day. Each has a cause with a name, and the test says each
  one that it meets and fails on each other difference.
  - A connection across 0000 UTC is not a connection for the
    reaccommodation. Each segment of a booking of a carrier's day has
    the 1 date of that day and the UTC time of its flight, so a flight
    that leaves after 0000 UTC has an earlier time than the flight
    before it, and jetway's reaccommodation puts the segments of a
    booking in the order of their dates and times (`trip` in
    `pkg/irops`). On 1 October the world that is moved by 9 hours has a
    cancelled flight into the hub that leaves before 0000 UTC, and its
    connecting passengers stay on 3 flights of the evening: 100, 99 and
    51 seats where the world at 0000 UTC has 95, 91 and 40. The cure is
    in wholesky: a flight that leaves after 0000 UTC of its carrier's
    day has the next date in the book, as its own date of the wire.
    That is what 2 operating days in a book need too. Jetway needs no
    change then. The smaller cure needs 1 change of jetway: the engine
    takes the order of 2 segments from its host.
  - The cost of the hedges is another in the world that is moved by 19
    hours: 72,205 cents where the 2 other worlds have 71,298 on 15
    July. That world flies the date of the wire before, and a hedge is
    bought on the UTC day and not on the carrier's day.
  - The gate of the world that is moved by 19 hours sells 1 upgrade
    more on some days. The seats that a cabin sells as upgrades are its
    free seats less what its forecast still expects, and the forecast
    has the day of revenue management, which turns at 0000 UTC. That
    this is the cause is not proven.
- **Open: the ground steps of 2 flights in 1 turn have no order.** The
  loop of the day turns each 2 seconds: 2 minutes of the day at the
  pace of 60, and 16 at the pace of 480. The ground steps of the
  flights that are due in 1 turn work side by side. A wave of the
  counter of 1 flight reads the delay of the flight that brings a
  connecting party, and a step of that flight can change the delay in
  the same turn. With turns of 30 minutes 1 party missed its connection
  in 1 run of 4 on 1 October and made it in the others. The test of a
  shifted carrier has turns of 10 minutes, and 6 runs of 6 are the same
  there. A world at a high pace can still give 2 days from 1 seed.
  The departure control lets the record of a flight go 10 minutes
  earlier after its landing when the flight lands after 0000 UTC.
- **Open: changes of the operating day that no test holds.** In the
  plan: the ferry from a crew base that is asked for before the day
  begins has its callout from minute 0, the ferry of a solved plan that
  is carried out with no clock leaves from minute 0, and the legs of an
  aircraft that stands are found by the UTC date. In the loop: the
  settlement after the books of 0000 UTC, and the slot of a flight of
  the first 120 minutes of a day, which is asked for when the day
  begins. The settlement of the UTC day reads each carrier's book at
  0000 UTC: a carrier whose day began in that UTC day has no record
  then of the tickets that its agents sold before its day began.
- **The departure control has 39 of the 45 types.** The 6 others are
  the A220-100, the A380, the A350-1000, the A330-900, the 787-10 and
  the 747-8, with 710 flights a day together. A flight of such a type
  has 1 main cabin of the flight's seats there. Its load sheet is that
  of the type of the fleet with the nearest seats, with the weights and
  the limits of the holds in the ratio of the seats, and the arms in
  the ratio of the rows. The crew of the load message is 2 and 4 for each
  type that is not 1 of the 7 of before. The weights of the 32 new rows
  are scaled from a type of the fleet, but for the take-off weight and,
  for 15 of them, the dry operating weight
  ([noc.md](noc.md#the-schedule-by-the-local-clock)).
- **The schedule has 1 season.** A minute of the manifest is right by
  the clocks of 15 January 2027. In the northern summer a flight from an
  airport with summer time leaves 1 hour later by its local clock, and a
  bank of a hub in Europe is then 1 hour from a bank of a hub in the
  United States that it met in the winter. The schedule has no summer
  routes and no winter routes: a pair of the T-100 table that is flown
  for 3 months is in the schedule each day when its year has 5/14 of a
  flight a day, and is not in it when its year has less.
- **Outside the United States the routes of 62 carriers are of
  2026, and the routes of the others are of 2014.** The T-100 table has
  each flight that touches the United States. For the 62 carriers
  of the tables of the flown flights, a pair between 2 other airports is
  a pair that the carrier flew in the summer of 2026
  ([noc.md](noc.md#the-flights-that-were-flown)). For each other carrier
  it keeps the route of the 2014 file, less the carriers that the status
  table takes out. A carrier that began after 2014 outside the United
  States and that the tables do not cover is in the world only with its
  flights to the United States: VivaAerobus has 50 flights a day.
- **For a carrier that the tables do not cover, the flights a day
  outside the United States are a rule.** A route of the 2014 file has 1
  to 4 rotations a day by the count of the carrier's routes at its 2
  airports. Turkish Airlines has 269 departures a day at Istanbul in
  the schedule, in the banks of the compiler. Lufthansa is 1 of the
  62 carriers of the tables: it had 212 arrivals a day at
  Frankfurt and has 321. It had 3,937 pairs to connect for 100
  arrivals there, where American has 10,064 at Dallas/Fort Worth, and
  those pairs are not counted again.
- **The status table does not settle 104 carriers.** They are rows 301
  to 518 of the world's carriers by size, with 3.2 in 100 of the
  flights, and they stay in the world. 93 of the 290 flying rows rest
  only on a list that is out of date. The name of a carrier in the
  manifest is the name of the 2014 file, which for some codes is an
  older holder of the code: G3 is Gol and has the name City Connexion
  Airlines. A code that another airline took after 2014 is 1 carrier
  when the table does not say that the older holder ceased: E9 has the
  2014 routes of Compagnie Africaine d'Aviation and the flights to the
  United States of Evelop Airlines, under the name of the second.
- **The table of the operators of the T-100 table has 2 rows.**
  `data/operators.csv` has Jazz and Air Canada rouge. On a pair of the
  T-100 table, an operator of another country that flies for 1 carrier
  and that the table does not have sells its own flights. The 62
  carriers of the tables of the flown flights have a table of their own
  for their other pairs, `data/adsb-operators.csv`, with 441
  callsign operators. A flight of those tables has the carrier that
  sells it and no operator.
- **A hub's departures are in waves that the record does not have.**
  Chicago O'Hare has 169 departures from 0800 to 0900 in the schedule
  and 97 in the on-time record of 26 November 2025. The sum of the
  differences by hour at the 10 airports of the record with the most
  departures is 3,316 departures. It was 4,170 before the morning was
  shaped to the record.
- **A recorded day has no mark of its clock.** A manifest of the
  schedule by the local clock has `clock` with the value `local`. A
  manifest that `CompileReplay` makes from the on-time record has none:
  its minutes are UTC minutes from 0 to 1,439 and each carrier's day
  begins at 0000 UTC, which is the evening in the United States. For
  the simulator to fly it as operating days it needs the mark, a
  `day_start` for each carrier from 0000 to 0600 at its hub, and each
  flight's minute from that start to 1,440 after it.
- **A network carrier's aircraft fly 8.4 hours a day.** American's fly
  9.9, and flew 9.9 to 11.1 in 2016 to 2019. An aircraft waits 1.0 to
  1.3 hours a day at the other airport for a bank, and its night is 10.5
  hours: no flight of 3,500 km or less leaves after 2230. Outside the
  United States a hub with 4 banks has them 285 minutes apart.
- **27 in 100 of the lines end the day where they do not begin it.**
  7,769 of 28,353 lines, and 8,719 of 28,863 before 31 December 2026.
  The count of aircraft at each airport holds from 1 day to the next,
  and the simulator has a line begin where its first leg leaves. The
  schedule of the UTC clock has 13,627 of 31,552.
- **The seats are those of the layout, and the record has other seats
  for some fleets.** A flight has the seats of its carrier's layout. The
  record of the United States has the mean seats of a departure for a
  carrier and a type, and a type with no layout has those. The 32,354
  flights whose carrier and type are in the record have 0.48 % fewer
  seats than the record: 4,832,473 and 4,856,013. Before the layouts by
  carrier they had 0.06 % more. A page with 2 or more configurations
  gives 1 row, and the record has the mean of them: Emirates' Boeing
  777-300ER has 324 seats in the world and 353 in the record. JetBlue's
  Airbus A320 has 162 in both, where it had 180 in the world.
- **327 departures a day of the table are not in the world.** 317 are at
  airports that the airport file of 2014 does not have, most of them in
  Alaska. The table's own codes of 3 characters are of 11 small
  carriers with no designator: 115 departures a day.
- **An SSIM file of the schedule has each flight on the date of its
  operating day.** `worldc -ssim` writes UTC times, and a flight with a
  minute over 1,440 leaves on the next UTC date.
- **The aircraft of the schedule of the UTC clock are free at minute
  0.** `assignTails` gives an aircraft its first leg of the day also
  when its last leg of the day before is in the air: 1,308 of 31,552
  lines. The schedule by the local clock has the check. The default
  schedule must stay as it is until the simulator flies the other.
- **A long-haul aircraft flies 11 hours a day.** Emirates' 170 aircraft
  fly 11.5 block hours on the mean day, and the 4,579 wide-bodies of the
  world 10.64. The wide-body fleets of American, Delta and United flew
  12.6 to 13.7 block hours a day in 2019 (the MIT Airline Data Project,
  from Form 41, "Average Daily Block Hour Utilization of Total Widebody
  Fleet", read on 31 December 2026). 3 causes are left. First, a long
  flight does not leave from 0000 to 0600 and does not land from 0100 to
  0500 by the clocks of its airports, and it waits up to 8 hours for a
  window that the schedule prefers. Those hours are the world's own. A
  777-300ER of Emirates stands 4.1 hours at the other airport of its
  mean long rotation, and 1 page has 2 to 3 hours for the turn of a
  long-haul wide-body (aerocorner.com, "Airline aircraft turnaround",
  read on that day). Second, a hub outside the United States has 4 to 6
  banks, hours apart, and a flight to a hub lands in a wave. Third, an
  aircraft of the simulator flies the same line each day. The schedule
  needs 28,137 aircraft when an aircraft can fly another line each day,
  and it has 28,353 lines: Emirates needs 165 and has 170. The count of
  the need is the aircraft in the air or in a turn at 1 minute of the
  day, and the most that each airport must have on the ground beside
  them. For the simulator to fly it, a line needs the line that its
  aircraft flies on the next day.
- **The carriers outside the United States that the tables do not cover
  have the flights of the 2014 file, and its count of aircraft.** The lines of the carriers of the
  record are near the fleets of their pages in Wikipedia: United has
  1,543 aircraft in lines and 1,629 on its pages, American 1,736 and
  1,607, Delta 1,389 and 1,344, Southwest 772 and 819, and Frontier 153
  and 174.
  Outside the record and the tables of the flown flights, the compiler
  gives a route of the 2014 file its flights a day by the count of the
  carrier's routes at its 2 airports. Condor has 293 aircraft in
  lines and 55 on its page, Qatar Airways 145 and 256, and Turkish
  Airlines 277 and 388. The types of those carriers are those of
  2014. Each page was read on 31 December 2026. It is the fault that the
  owner reported as a route map of 2014. It is fixed for the 62
  carriers of the tables, where Ryanair had 7,880 flights a day and
  1,518 aircraft. It is open for the 331 carriers with a
  flight of the 2014 file.
- **The autopilot does not move the divider of a short-haul aircraft of
  Europe.** A flight of a network carrier of Europe begins its sale with
  the divider behind the rows that the business seats of its kind's
  layout fill: 8 seats of business on each flight of an Airbus A319
  ([business.md](business.md#cabins)). A seat moves it with the lever
  `divider`, and the desk of revenue management does not: the rule would
  weigh the demand of the 2 cabins against their fares. KLM's page has
  20 seats of business for its Boeing 737, and the world has those as a
  cabin of its own. An Embraer and an Airbus A220 of these carriers have
  1 cabin.
- **Frontier's Tuesday has 0.61 of its mean day, and the record has
  0.447.** The rotations of Frontier that fly each day are 0.61 of its
  mean day. The compiler takes no day from a rotation of a pair with 1
  flight a day or more in the record of 12 months.
- **48,918 flights of the day are of the 2014 file.** They are
  48.0 in 100 of the 101,818 flights, and were 73.7 in
  100. 331 carriers have 1 or more. The file of flown flights
  does not cover their carriers: few receivers of its source are in
  China, India, Turkey, Brazil, Mexico, Russia and most of Africa
  ([noc.md](noc.md#the-flights-that-were-flown)). The 10 largest are
  China Southern with 3,542 flights, China Eastern with 2,872, Air China with 1,840, Hainan with 1,405, Shenzhen with 1,145, Xiamen with 1,078, Azul with 967, Sichuan with 944, Tianjin, under GS, with 864 and Gol with 850. Turkish Airlines, Qatar Airways and Singapore Airlines are
  among the others, and their hubs have the banks of the compiler.
- **The rule of coverage has carriers at its edge.** The rule is in
  whole parts of 100. Qantas has 94.99 in 100 of its pairs of flights
  that join, Israir 94.88 and Arkia 94.65, and they are covered.
  Solaseed Air has both airports by the track for 49.56 in 100 of its
  flights and is covered. SunExpress has 49.19 and is not.
- **The aircraft of each carrier with bases fly a full day.** The
  compiler fills the day of the aircraft of a base in the same way for
  each low-cost carrier ([noc.md](noc.md#the-flights-that-were-flown)).
  The aircraft of Ryanair flew 5.9 legs a day in the file and fly 5.0 in
  the schedule: it has 694 aircraft in lines, and the tables have 647.
  Wizz Air has 254 and 226, and Eurowings 120 and 121. The aircraft of
  WestJet flew 3.2 legs a day and fly 4.0: it has 114 aircraft in lines,
  and the tables have 160. Transavia France has 66 and 101. The tables
  have the flights and the aircraft of each carrier, and the compiler
  does not read the legs that an aircraft of a carrier flew in a day.
- **A flight of the evening at an airport with a ban is closed by the
  other clock of the year.** The schedule has a flight at 1 minute of
  the UTC day on each date. The ban of Frankfurt begins at 2300 by its
  clock, which is 2100 UTC on a summer date and 2200 UTC on a winter
  date, and the schedule is closed from 2100 UTC. By the winter clock no
  flight leaves Frankfurt after 2200, and the tables have 34 take-offs
  of Lufthansa from 2200 to 2244 by the summer clock. A schedule for
  each season is the fix, and the world has 1 schedule.
- **The room of 11 airports with a ban is 60 minutes, and their rules
  were not read for it.** Munich, Berlin, Stuttgart, Geneva, Sydney,
  Toronto City, Tokyo Narita, Santa Ana, San Diego, Long Beach and Aspen
  keep the room of the schedule by the UTC clock. The growth desk of the
  simulator fits a new service of a world by the local clock with 60
  minutes at each airport (`internal/sim/growth.go`, `world.NewNights`).
- **The lines of a hub and of a base of the 2014 file are planned for 1
  day.** A rotation of them that does not fly each day has its minutes
  as if it flew each day. Its days are those of the record, which are
  the same days for most rotations of a carrier, so few places of a line
  are free: Frontier has 153 aircraft in lines before and after.
- **The hours of the tables are the hours that were flown.** A flight
  that left late in the summer of 2026 is late in the tables. A flight
  out leaves up to 30 minutes after its minute of the tables, and a
  flight back up to 60. A rotation that does not fly each day has the
  hour at which an aircraft of its base is free.
- **The tables have 1 season.** A pair that was flown in the summer of
  2026 is in the schedule on each date of the year.
- **A flight of the tables has no operator.** The aircraft of Air
  Nostrum fly as aircraft of Iberia, and those of Jazz and Air Canada
  Rouge as aircraft of Air Canada on the pairs of the tables. The
  carrier keeps the ICAO designator of the 2014 file.
- **The days of a rotation of the tables are a count.** The file has the
  date of each flight. The compiler gives a rotation its count of days,
  and the days of the week are by the shares of the carriers of the
  United States.
- **The test of the script of the tables needs `duckdb`.** It is skipped
  on a machine without the command, and CI has none.
- **A world with lines by the day of the week is not flown with each
  flight on 1 day.** The simulator flies each flight of the schedule on
  a day when it has no calendar (`sim.Options.Calendar`), as each test
  does, and the measure of the money of an ordinary day. The aircraft of
  the schedule by the local clock have a line for each day of the week
  (`Manifest.Lines`), and 589 of them break L1 or L2 on such a day:
  Ryanair's, easyJet's and Wizz Air's first. `skyd` has the calendar by
  default, and no aircraft breaks a law there, where 343 legs did before
  1 January 2027. The simulator does not read `Manifest.Lines`: a boot
  of such a world with no calendar is to turn it on, or to be refused.
- **The simulator has an aircraft on the line of its tail.** The
  manifest of a schedule by the local clock names the line that an
  aircraft flies after a line (`Manifest.Follows`, `Manifest.Positions`),
  and the compiler's laws hold each night of the week. The simulator
  does not read them yet: it has an aircraft begin its day where the
  first leg of its tail leaves, and its law L1 is of 1 day.
- **549 aircraft a night fly an empty leg.** The schedule by the local
  clock has 3,843 empty legs in the week, for the lines that end at an
  airport where fewer lines of their carrier, type and operator begin
  than end. Most are of carriers with the routes of the 2014 file, which
  has some routes in 1 direction: Saudia 34 a night, Wideroe 23,
  Ethiopian 22 and Condor 19. Ryanair has 3 a night, Lufthansa 4 and
  United none. The mean empty leg is 1,552 km, and 859 of the week are
  over 2,000 km. No carrier plans such a leg: the fault is in the routes.
- **A chain of lines has no maintenance in it.** An aircraft goes on
  with the line that it reaches first, and the longest chain takes 156
  weeks. A carrier's planner puts each aircraft through a station each
  few days, and the chains do not.
- **The block times of the table are times that were flown.** A
  timetable has some minutes more than the mean time that was flown, and
  the table has none of them. 33 types have the line of the T-100 table
  of the United States, with the taxi times of its airports: 26 to 31
  minutes for a narrow-body. 6 types have the minutes in the air of the
  flown flights of the summer of 2026 and the minutes on the ground of
  their body (31.0 for a regional jet and 35.2 for a wide-body from the
  T-100 table, and 16 for a turboprop from EUROCONTROL): the
  ATR 72, the Dash 8-400, the Dash 8-300, the Embraer 195, the Airbus
  A350-1000 and the A380. 6 types have the figures of another type: the
  Boeing 747-400 and the 747-8 those of the A350-1000, the Twin Otter
  and the Saab 340 those of the Beechcraft 1900, and the Dash 8-100 and
  the ATR 42 those of the Dash 8-300. The line of the Dash 8-300 is from
  legs of 200 to 500 km and has 862 km an hour: from about 600 km its
  block is the least block.
- **A block time of a type is the same in both directions.** The world
  has no wind. In the T-100 table a Boeing 777-300ER flew a pair of
  11,228 km in 754 minutes ramp to ramp in 1 direction, and the line of
  the type has 817.
- **2,343 legs of the schedule by the local clock are under the least
  block of their type.** They were 6,048. Each has the block time of its
  own record, a pair of the T-100 table or of the flown flights, and the
  compiler keeps that time. The least block has no wind, 1.05 of the
  great circle and 16 minutes on the ground. 27 to 42 in 100 of the
  departures of the wide-bodies of the T-100 table have fewer minutes
  than it, and 6 to 13 in 100 of those of the Airbus A321, the A321neo
  and the Boeing 737 MAX 8. The least block of a Dash 8-400 is at the
  510 km an hour of a turboprop, and 137 of its legs are under it.
- **The turn of a schedule is under the least turn of the record.**
  `ScheduledTurn` gives a narrow-body 25 minutes at an ultra-low-cost
  carrier and 30 at a low-cost carrier. The on-time record of November
  2025 has the turns of a tail on a day at 1 airport. The 3
  ultra-low-cost carriers of the record schedule 45 minutes at the point
  5 in 100 of their 26,124 turns, and 55 at the middle. Their flown
  turns have 36 minutes at the point 1 and 43 at the point 5. Southwest
  schedules 35 and 40 minutes, and its flown turns have 30 and 36. The
  network carriers schedule 30 and 59, and their flown turns have 25
  and 31. A turn whose aircraft came in 15 minutes late or more gave
  back 9 minutes at a network carrier, 3 at an ultra-low-cost carrier
  and none at Southwest, at the middle. The record is of the United
  States, and no page was read for the turn of a carrier of another
  region. The turn is not changed: a longer turn also moves the banks
  of a hub carrier.
- **The allowance of a schedule is by the distance only.** The table is
  from the on-time record of the United States, and each carrier of the
  world has it. The record has 4.8 minutes for the network carriers, 6.9
  for the 2 low-cost carriers and 4.0 for the 3 ultra-low-cost
  carriers, and the hour of the departure moves it by about 1 minute.
  The spread of the flown minutes is by the distance only too: each leg
  has its own draw, and no day and no airport moves the legs together.
- **A longer block takes some rotations of the tables over the wait of
  30 minutes.** A rotation of the flown tables keeps its minute of the
  tables when its aircraft is back 30 minutes after that minute or
  sooner (`flownWait`). With 5 minutes more in a block, some are not:
  the flight back leaves on the next day, or with another aircraft. The
  world by the local clock has 28,157 aircraft in lines where it had
  27,521, and Ryanair has 711 where it had 693. The tables have 647
  aircraft of Ryanair.
- **2 tests of the schedule by the local clock were changed for the
  longer blocks, and their owner has not read the change.**
  `TestACoveredCarrierFliesTheFlightsOfTheTables` has 2 other inputs:
  the second flight from AAA leaves the runway at 15:55 and the first
  from CCC at 08:05, where they were 16:00 and 08:00. Check that the
  test still has a flight back exactly 30 minutes after a minute of the
  tables (`flownWait`), for the A320 and for the 737-800. With the old
  inputs and a block of 61 minutes the second flight back leaves on the
  next day, and the 4 flights have 3 aircraft: check that this is the
  rule that the compiler wants for the tables of the flown flights. In
  `TestALongRotationOfAHubComesBackInADay` the words for the clock 8
  hours behind say "free after 12:45: it is late" and no minute. Work
  the minute of the landing in the wave of 11:45 again for a block of
  455 minutes, and the minutes 23:25, 07:00 and 08:30 of the other
  clock.
- **In a world by the UTC clock the night of a crew of America or of
  Asia is the cut of the day.** Found on 1 January 2027. The day of
  such a world is cut at 0000 UTC, which is the evening of a carrier of
  America. A duty ends at 23:xx and the next duty of the aircraft begins
  at 00:xx at the same station, so the crew that lands never has the
  600 minutes for it. Counted on the schedule of the default world, day
  8, with a ride on the carrier's own direct flight only: members with a
  night and no duty were 1,492 of the 8,240 on duty at AA, 2,341 of
  7,838 at DL, 1,196 of 6,557 at UA and 2,134 of 9,327 at US, and 226 of
  21,275 at FR. With the roster, on day 2 of a calm day, the first 12
  carriers of that world lose 591 legs for crew where they lost 106: AA
  66, DL 81, UA 87 and US 109 of them. These counts are of the cut and
  not of the carriers' real lines. The repair is the world by the local
  clock (`worldc -clock local`), which was not measured with the roster.
  In such a world a ride is on the flights of the roster's own carrier
  only: the minutes of 2 carriers are not of 1 day.

## Open: cancellations and recovery

- **What the walk of the laws finds and nobody has fixed.** Nothing, on
  31 December 2026, in 300 sequences of 12 commands on each of 3 dates.
  The test `TestTheWorldObeysTheLaws` flies sequences of commands on a
  small world and holds each state against the laws of
  [laws.md](laws.md). It fails for each law that a command breaks. Its
  list of open laws (`lawsOpen`) is empty. The walk has a world of 1
  carrier and 20 flights, and does not exchange slots in most states: it
  is no proof for a large world.
- **A reserve who was positioned is at the base in the roster.** The
  owner reported on 31 December 2026 that a positioned reserve crew can
  vanish without a word. The roster has no place for a member. A reserve
  who rode a flight to a station is on call at the base again when the
  plan no longer gives the reserve the leg. Nobody is told why a
  positioning that was made is no longer used.
- **A duty that the roster gave no crew gets no positioned crew.** The
  plan cancels the legs of such a duty before it asks for a reserve, and
  the roster relieves only a duty that it staffed. The position lever
  says so now. This can be the cause of "position refuses flights that a
  reserve crew could fly". Found on 31 December 2026.
- **A ferry of another line keeps the last reserve pilots.** A leg has
  the reserve pilots before a ferry of its own line. A ferry of another
  line that an earlier pass staffed keeps its pilots when a leg then
  needs them. Found on 31 December 2026.
- **A standby member stands for a member on a day off, and the model
  does not say which.** The roster can assign the same member on the day
  off as well. Found on 31 December 2026.
- **A leg that is put back behind its crew gets no reserve.** The plan
  cancels such a leg for crew. A reserve at the station could fly it, and
  the plan does not ask: the pass of a line has 1 crew for a duty in the
  order of the schedule. Found on 31 December 2026.
- **The minutes of a leg that left in the present minute are
  all of the late aircraft.** A leg whose time has passed, and that a
  swap gives an aircraft at the station, has the minutes to the present
  as late aircraft. The plan does not keep the cause that the leg had
  before. Found on 31 December 2026.
- **Levers that the tools' second probe of 31 December 2026 found.**
  The first probe found a ferry to an airport that the world does not
  have, a retime of 100,000 minutes, a retime that changed nothing and
  said "retimed", a substitution with no type, and a swap that left 6
  legs with no aircraft. The machines of the flight and of the aircraft
  refuse each of these since the joined tree of 31 December 2026. The
  second probe, on that tree, found these. `ferry` with a tail and an
  airport flew the aircraft and left 3 later legs with no aircraft: the
  answer said so, and had no move. The swap lever refuses such a move,
  and the ferry lever does not. `reinstate` on a flight that is not
  cancelled has a refusal of its own words and not the machine's, and
  `reinstate` with 100,000 minutes is refused for a crew duty of 1,670
  hours and not for the day. `class`, `authorize`, `capacity` and `lift`
  on a cancelled flight answer "done". The moves that tell a time to
  departure control and to distribution have the class flight, and their
  states are those of a notice. The answer of a cancel has `was` with
  the flight as scheduled, where its move has it as uncovered.
- **A booking that is made after a carrier told a time holds the
  schedule's time.** The carrier tells the bookings that hold the flight
  when the time moves. A passenger who buys a seat on a flight whose delay
  was announced is told when the time moves again, and not before. The
  check N1 does not hold such a booking.
- **A flight that goes technical on a carrier with no smaller type flies
  with its aircraft.** The desk's choice for such a flight is a smaller
  aircraft. When the carrier has none, nothing is substituted. Since 31
  December 2026 the carrier's tape has the refusal. The flight is not
  cancelled and is not delayed.
- **3 numbers of Canada's rules are the model's.** `internal/rights` has
  the regime of Canada since 31 December 2026, with the amounts of the
  Canadian Transportation Agency's page. The page does not have the delay
  from which a passenger may take the money back, the delay from which a
  meal is owed, or which flights the rules cover. The model takes 3 hours,
  2 hours, and each flight to, from or within Canada with each flight of a
  Canadian carrier. Each carrier is a large one. The rule that sends a
  passenger to another carrier after 9 hours is not built.
- **The checks of the laws C1 and N1 do not fail /invariants.json.** The
  report has the count of the breaches and the first one. `OK` reads the
  inventory alone, and `skycheck` does not fail on a breach of a law.
- **The choice for a flight that goes technical does not go through the
  answer of its decision.** The decision for a flight that goes technical is asked with
  `Ask`: a seat that chose a substitution that was not made reads the
  refusal on the tape, and not in the answer to the decision.

- **A flight of the day before that is in the air to a closed airport
  at midnight is let go.** **reported.** A person closes an airport
  from the globe and does not open it. The plan of the new day has the
  airport closed from its first minute. It has no fate for a flight of
  the day before: such a flight that still holds, or is on its way to
  its alternate, is let go at its time. Nothing lands, and nothing is
  said of its passengers. A flight for which the schedule has no other
  airport is let go in the same way on each day. Found on 27 December
  2026.
- **A flight that leaves before a known closure begins lands in it.**
  **reported.** A closure with a start and an end is added to the day
  (`/noc/inject`, kind `closure`). A flight that leaves after that
  minute and before the closure begins, and lands in the closure, lands
  as planned. Only a flight that is in the air when the times of its
  airport change holds and goes to its alternate. A flight that has left
  its hold for its alternate lands there, also when a person closes that
  airport after it left. See "What the dispatch desk does not do" in
  [noc.md](noc.md#dispatch).
- **A cancelled flight keeps the minutes that the airports gave it.**
  The plan works the queue for the runway, the de-icing and the gates
  for the flights that fly. A flight that is cancelled after that keeps
  its minutes of a wait for the runway, of a de-icing and of work at the
  gate. On a day of the baseline of 14 days 7 to 25 cancelled flights
  have the minutes of a wait for the runway, and 28 at the most on a
  day with snow. 5 at the most have those of a de-icing. No count of
  the operations centre and no cost has them.
  The line of the delay that a seat reads for the flight names them.
  Found on 27 December 2026, when the 14 days were flown with each
  mechanism.
- **An aircraft that goes technical has no defect.** 1 flight in 150 has
  its aircraft go technical after check-in opens, and a spare or a
  smaller aircraft takes the flight. That draw is older than the
  deferred defects. The aircraft has no defect in the list for it, no
  station does work on it, and it flies its next leg.
- **The defects of the aircraft are held against no measurement.** 1
  aircraft in 8 finds a defect that can be deferred on a day. That rate,
  the share of each item, the category of each item, the minutes of work
  and the costs are the world's own numbers. No public rate of defects
  for a fleet was read, and each master list of an aircraft type is a
  file that was not opened. See "Defects and the minimum equipment list"
  in [noc.md](noc.md).
- **A desk decides about a defect before the defect is found.** The plan
  has the defects of the day when the day begins, as it has the delays. A
  desk decides about a leg 150 minutes before the leg leaves. A leg that
  a limit of a defect stops is therefore swapped, held or cancelled
  before the minute at which its aircraft finds the defect, when that
  minute is in the last 150 minutes before the leg. The list of defects
  for a seat has the defect only from that minute.
- **Each aircraft type has 1 equipment list.** The limit of 1 air
  conditioning pack is that of a Boeing 737, and the world has it for
  each type. A leg of more than 180 minutes then has no aircraft, and
  22,788 of the 103,688 flights of the compiled sky are that long. An
  airline flies some of them at a low flight level with more fuel. The
  dispatch release does not have the defects of the aircraft: a shorter
  leg with 1 pack inoperative has the fuel of its normal flight level.
- **An aircraft whose stands at a station are short keeps its defect to
  the end of the interval.** The desk takes an aircraft to a station for
  a defect only when its night is at no station. An aircraft whose nights
  are at a station, and too short for the work, has no swap to a longer
  night. Its defect goes over the interval, and it then stands until the
  work is done. In 14 days of the compiled sky 7 defects were over their
  interval. An airline holds the aircraft for the work on the last day.
  The check also has the hours of a stand before a defect on its last
  day, when the aircraft must have the check in the next 2 nights.
- **A ferry does not have the limits of a defect.** An aircraft with 1
  pack inoperative flies empty to a station at any distance. An aircraft
  that waits at a station for a part that was ordered has that part in
  the second night, and not on the day after the order.
- **The low bits of the plan's hash change only with the low bits of its
  words.** Reported. The draw of the defects took the hash of the name of
  the aircraft and the day in 8: no aircraft that found a defect on 1 day
  found one on the next. The draws of the defects now mix the bits
  (`draw`, in `internal/dayplan/defects.go`). The other draws of the plan
  that take the hash in a small number were not checked: the days since
  the check with which an aircraft begins the first day is one.
- **The crews that change aircraft are held against no measurement.**
  The plan lets 2 crews change aircraft by 1 rule, and the crew changes
  aircraft in 27.5 per cent of the connections of the compiled sky. No
  public figure for that share at an airline was found, and the papers
  that count it could not be read. The least time for a change, 40
  minutes, is from 1 agreement of pilots. The most changes in a duty, 1,
  and the longest wait for a late crew, 180 minutes, are the world's
  numbers. See "Crews that change aircraft" in [noc.md](noc.md).
- **The pilots and the cabin crew change aircraft together.** At an
  airline they have separate pairings, and a late cabin crew holds a
  flight whose pilots are there.
- **The desk moves only the 2 crews of a change.** Where a crew does not
  come or is more than 90 minutes late, each of the 2 crews keeps its
  aircraft. The desk does not give the leg to a third crew that is at
  the station with a later leg, which an airline also does. A crew whose
  own legs did not leave the station does not keep its aircraft either:
  its last leg did not fly, and the plan takes it as a crew that did not
  come in on the aircraft.
- **A member's page lists the legs of the duty as scheduled.** A crew
  that kept its aircraft did not fly the legs that the list has on the
  other aircraft. The limits on the page and the member's record are
  from the legs that the crew flew.
- **The record of a duty does not have the last leg's own wait for a
  runway or a gate.** The plan describes a duty to the roster at the
  gate, without the leg's own wait, and the wait of a leg is in the duty
  when the crew's next leg is checked. The last leg of a duty has no next
  leg. A captain's record then has a release and a block time that are
  short by that wait: 2 minutes in a test of a world that stops and
  starts again, on 15 July. Seen on 26 December 2026, when the compiled
  schedule had other times.
- **The roster keeps 1 record of a duty for all its members.** A reserve
  and the member that it relieved both have the duty as the plan last
  described it to the roster, and neither has only the legs that it
  flew. This was so before a crew could change aircraft. It is seen more
  now, because a reserve also takes the leg of a crew that is late.
- **A flight that is put back has the passengers that the day's draw
  brings.** The world draws who comes for a flight from each party's
  name. A passenger of a cancelled flight who was not moved comes for
  the flight when it is put back, as for any flight. No passenger went
  home.
- **A regulation that began while a flight was cancelled does not hold
  the flight when it is put back.** The flight asks again only in the
  regulations that held it before.
- **A distribution system keeps the task of a cancellation after the
  flight is put back.** The task of the reinstatement is on its queue
  beside it. Its engine moves no passenger off the flight.
- **A world that stops and starts again does not keep a
  reinstatement.** The plan has the flight. The flight's new ground
  timetable and the costs of the passengers who were moved are in
  memory.
- **The agents' overtime for a cancelled flight goes when the flight is
  put back.** The agents rebooked the passengers who were moved.

- **With `-regionals mainline`, a sick-out and the standby lever are of
  one carrier's own roster.** A sick-out takes the crews of the carrier
  that is named, and the standby lever of a seat brings in crews of its
  own carrier only. The crews of a regional carrier that flies for it
  are not in either.
- **With `-regionals mainline`, the seller files the flight plan.** Its
  operations desk files the plan under the regional carrier's callsign
  and has the towers' messages. In an airline the regional carrier's own
  dispatchers file the plan, and the major carrier decides which
  flights are late or cancelled.
- **The ground timetable follows the schedule and not the delay.** A
  flight 2 hours late closes its door at its scheduled time. A cancel
  after that leaves it closed with its passengers boarded. Reported by 2
  reviewers.
- **The operations desk prices a cancellation differently from the
  scorecard.** Its model has no term for the fuel and charges that a
  cancelled flight saves, and it plays the whole day from 00:00.
  Reported.
- **A flight that is late for its own reasons keeps the slot of its
  scheduled time.** Reported, and arguable.
- **A carrier on its own node.** A flight that the plan cancels still
  departs, and keeps its slot. Reported.
- **A duty that is wholly cancelled is paid as flown.** Reported.
- **The maintenance stations are more than an airline has.** The rule
  makes a station of each airport where 2 aircraft of a carrier end the
  day, and of the airport where a line with no swap partner has its
  longest stand. The compiled sky has 6,534 stations for 518 carriers.
  The schedule gives each aircraft the same line each day, and with
  fewer stations more lines need a swap on each second day.
- **Some aircraft come to their limit with no swap.** On the compiled sky between
  0 and 16 flights a day are cancelled with an aircraft over its limit.
  The aircraft that was to give its night had none to give on that day,
  or the day's own cancellations kept the 2 aircraft apart. The desk
  then sends the aircraft empty to a station, and the legs of that day
  are for the desk's recovery.
- **The night flight between the end of a line and its beginning takes
  no time.** An aircraft that is in place has its check at either
  airport, with the whole night on the ground.
- **After a swap the names stay with the lines.** The days since the
  check go with the aircraft, and its age and its lease stay with the
  name.
- **A check costs nothing of its own.** The scorecard has maintenance as
  a rate for each block hour. A contractor's check, a ferry to a station
  apart from its flight, and a swap have no price.
- **A seat that takes maintenance control is asked about each aircraft
  that is due.** A carrier of the compiled sky with 48 lines that need a
  swap is asked about 16 to 24 aircraft a day. The seat has no way to
  let the desk do some of them and to keep the others. A seat that does
  not take the department is asked nothing, and the desk does all.
- **86 lines are not held to the hours of a check.** The schedule gives
  their aircraft no stand of 6 hours, and no swap takes them to a
  station.
- **Deferred defects are not modelled.** See
  [the checks](noc.md#the-checks).

- **The lever reaccommodate is 2 levers with 1 name.** With a flight it
  moves passengers, and with no flight it sets the carrier's policy. Its
  line in the list of the levers names the class coupon, and the server
  holds that its answer has a move when the call has a flight. That rule
  is for this 1 lever (`internal/airline`, `classWith`), and no machine
  has it. The cure: the policy is a value of a lever of its own.
- **A positioned crew rides only a leg of its own carrier from a crew
  base, with no change.** A carrier with 1 base positions no crew at an
  airport that the base has no leg to: after the sick-out of the entry
  above, 20 of 134 flights. A real carrier also sends a crew on another
  carrier, over 2 legs, or by road. The model has none of the 3.
- **A test of another package cannot make the day of a small world by
  hand.** The tests of the swap, the ferry and the reaccommodate lever
  with hand-worked answers are at the seat's route, in package `sim`:
  they give each flight its aircraft, cancel a leg in the plan and stop a
  pass of a cancelled flight, and a test of `cmd/skyagent` can do none of
  those. The tool gives the answer of the route whole, and a test holds
  that. The ready lever and the crew levers have tests through the tool
  too, on a booted world.
- **The pilots of a ferry ride only a flight of the carrier.** An
  aircraft at a station that is no crew base is ferried by pilots of a
  crew base who ride a flight of the carrier from that base to the
  station on the day. A real carrier also sends a crew by road, or on a
  flight of another carrier. With no flight of its own the ferry does
  not fly, and the aircraft stays until a flight goes there. The same
  limit holds for a positioned crew. Found on 1 January 2027.
- **A duty that begins away from a crew base has a crew that no leg
  brought there.** The roster gives each duty to members of the crew
  base for the station where the duty begins, in their turn, and does
  not ask where the day before left a member. The picture of the laws
  has each member at the first station of the duty, so L4 says nothing
  of it. On the gate's world of 12 carriers, as planned for 2 days with
  no loop on 1 January 2027: of the 2,211 duties of day 2, 458 begin at
  the crew base of their members and 1,753 begin away from it. In 5 of
  the 1,753 each member ended day 1 at that station, and in 1,748 a
  member or more did not. 1,004 members begin a duty of day 2 at their
  base after day 1 left them at another airport. A crew that the day
  before left with its aircraft at a station is not the crew of that
  aircraft on the next day. Not changed: the answer is a roster that
  pairs the duties of 2 days, and it changes the crews of each day.
- **A ferry and a positioned crew keep their time when their ride is
  late.** The time of a ferry whose pilots ride a flight, and of a leg
  that waits for a positioned crew, is worked out when the line of the
  ferry or of the leg is worked. A later delay or cancellation of the
  ride is in another line, and that line does not have the first line
  worked again. Not measured: read in the code on 1 January 2027.

## Open: passengers and bags

- **Reads that fail with no count.** A search of `internal/host` and
  `internal/sim` on 30 December 2026 found these, and they are not
  fixed. Each writes at most 1 line in the log, and no page or tool has
  a count.
  - The pass of a cancelled flight (`reaccommodate`), the notices
    (`ownOnFlight`), the answers to a delay (`answerDelay`) and a
    flight that is put back (`Reinstate`) read the bookings of 1 flight
    with a limit of 5,000 and do not look for a full read. A flight of
    the schedule has fewer seats than that. On a failed read the pass
    moves nobody, the notices tell nobody, the delay gives no right,
    and the flight that is put back counts 0 passengers.
  - A pass of a cancelled flight has 10 minutes, and the day's end
    stops it. The bookings that it did not reach are in no list.
  - A moved passenger's ticket is not reissued when the read of the
    booking fails (`OnRebooked`), and a no-show is not worked
    (`noShows`).
  - A refund that a party asks for is refused when the read of the
    booking or the offload at the airport fails (`takeOff`).
  - An amendment to a name list sends nothing when the list of the
    flight did not go out (`SendADL`).
  - A booking of a distribution system on a cancelled or retimed flight
    does not come to the agency's desk when its read fails
    (`agencyQueued`).
  - A world that starts again takes a failed count of the seats sold
    for a day that is not filled, and writes the books again
    (`dayFilled`).

- **Connections are drawn for each leg and not read from the record.**
  The airport draws 14 in 100 of a flight's passengers as connecting,
  off a flight that it picks. Reported. A party that stays away from the
  first flight of its booking no longer boards the second: see the fixed
  list.
- **Volunteers and denials go by passenger and not by party.** Reported.
- **Rush bags can go on a cancelled flight.** The bag office's files
  outlive the day's counts. Reported.
- **The agency that sold a booking is not told when the carrier moves
  it.** The carrier's own system moves the passenger and reissues the
  ticket. It sends no message to the agency that sold the booking
  before the day. Traced. A booking that an agency makes on the day is
  the distribution system's to hold, and its agency is told: see
  [run-a-carrier.md](run-a-carrier.md#the-bookings-that-a-distribution-system-holds).
- **The agencies' record of a day is on 1 machine.** The bookings that
  the agencies tell their customers of are on the machine that runs the
  distribution system, in memory. A carrier on another machine reads
  none, and a world that stops and starts again has none. In the code,
  and not in a test on 2 machines.
- **A seat that a distribution system finds on another carrier is not
  charged.** The scorecard has the line `seats on other carriers` for the
  passengers of the carrier's own book. A booking held elsewhere that
  goes to another carrier costs the carrier nothing. Traced in the
  code.
- **A party is moved whole or stays.** A party of 4 does not take the 3
  seats of the next flight. No system divides a booking. Traced.
- **The marketing carrier's copy of a codeshare booking is not moved.**
  The operator moves the passenger in its own book, and the copy under
  the marketing carrier's number stays on the cancelled flight. Traced
  in the code, and not in a test.
- **The airport's own draw of who connects does not read the move.** A
  passenger who is moved off a flight onward is off its name list. The
  airport still draws 14 in 100 of a flight's passengers as connecting,
  and those do not come when the flight they are drawn from is
  cancelled. See the first item of this section.

## Open: selling

- **The agent is not told when a seller cancels a leg that its partner
  refused.** Found on 31 December 2026. A carrier that sells a
  partner's flight confirms the request and asks the partner. When the
  partner refuses, the seller cancels the leg in its own book. jetway
  has no message from a carrier to the agent for a seat that the
  carrier takes back, so the agent's copy keeps the segment as
  confirmed. When the 2 carriers are on 1 machine the seller reads the
  partner's room first, and the fault needs 2 requests for the last
  seats at the same moment. A seller on another machine has no such
  read. The seller looks for the partner's answer for 16 seconds: an
  answer that comes later is not read.

- **The fill does not ask the count for a booking that it writes.**
  The fill has targets of its own for each cabin. It writes the records
  while no request is confirmed, and the count is then made from the
  book. A fill that writes more than a cabin is authorised to hold is
  seen by law L14 and is not refused.

- **3 fields of the levers of revenue management take a value that is
  no value.** Found on 31 December 2026 by the guard of the levers
  (`TestNoLeverSaysDoneForAnArgumentThatIsNoValue` in `cmd/skyagent`,
  which lists them as open). `strategy`, `brand` and `upgrades` drop a
  status that is not `clear` and set the value. Each answers "done".
- **`authorize` takes a count of 100,000 bookings for a cabin of 180
  seats.** Found on 31 December 2026 by the tools' probe. The guard of
  the levers (`TestNoLeverSaysDoneForAnArgumentThatIsNoValue` in
  `cmd/skyagent`) found 5 fields of the levers of revenue management that
  took a value that is no value: a class that the ladder does not have,
  a status that is no status, and a status that is not `clear` for
  `strategy`, `brand` and `upgrades`. Those 5 are refused since the
  joined tree of 31 December 2026, and the guard has no open lever.

- **A carrier's travellers are its own in the booking window.** Each
  flight draws its own travellers. One that the carrier turns away does
  not go to a rival. The day's own travellers compare every carrier.
  This is the largest difference from an airline's market, and
  [revenue-management.md](revenue-management.md) lists the others.
- **A world of some of a schedule's carriers sells the others'
  flights.** The day's travellers compare every carrier of the schedule
  in a market. In a world that flies 2 of them, a traveller who chooses
  another carrier's flight is asked for at a carrier that has no link.
  The sale fails with a warning: 52 in half a day of the recorded world
  with 2 carriers. Seen on 23 December 2026.
- **On the day, a class that its record would close is on sale.** The
  window's last time frame closes a class whose passengers would have
  paid more. The day's own selling opens every class with room. The
  rules of the low fares stop most of those sales.
- **The board's booked count has the infants on laps in it.** It takes
  the larger of the inventory's count and the sales ledger's, and the
  ledger counts each passenger. About 2 in 100. Traced in a test.
- **An infant booked on the day is not known to the airport.** A
  booking request can mark a passenger as an infant, and the mark does
  not reach the carrier. The airport then gives the infant a seat. An
  agent's own service request for the infant names no passenger, and
  the airport takes each name of the party for an infant. The day's own
  sales book no infants, so only a booking made by hand meets this.
  Traced with a test.
- **A codeshare seat is confirmed before the operator answers.** The
  marketing carrier sells from its own count, and the operator's refusal
  is never read. Reported.
- **A waitlist never clears.** A cancelled seat goes to the next request
  and not to the waitlist. A waitlisted sale is counted as sold.
  Reported.
- **Sales use scheduled times.** A connection onto a retimed flight is
  still sold. Reported.
- **A connecting booking's record may be priced over what the traveller
  was shown.** In the booking window a traveller over 2 flights is
  shown the carrier's through fare between the 2 airports. The record
  is priced by the fare rules. Where the through fare's routing does
  not allow the trip, the record has the 2 local fares, which are
  more. Seen on 23 December 2026 in 1 carrier's 400 flights: 2,627 of
  4,637 such records are priced over the fare shown, and 278 under
  it.
- **A new service can take another service's flight numbers** at a later
  restart, and with them its booking record. Reported.
- **The pricing desks forget their open fights at a restart.** Reported.
- **A cut that is taken back is read as a fare increase.** A carrier
  cuts a fare, no rival answers, and the carrier goes back. The desks
  record the going back as the lead of an increase. The carrier's next
  cut in that market is read as that increase withdrawn, and no rival
  answers it. Traced in a test that failed 1 run in 10.
- **The brands do not move each carrier alike.** A carrier of a kind
  that sells by brand meets fewer travellers, and that number was set
  on the US world as a whole. On a day of 4 carriers of the compiled
  world British Airways earned $5.4 million more with the brands and
  Jetstar $1.0 million less. [business.md](business.md) has the day.
  Measured on 25 December 2026.
- **A world that is started with no brands and is given a ladder later
  meets too many travellers.** The number of travellers is that of a
  carrier with no brands. In the code, and not measured.
- **The default answer to a group can lose money.** The desk counts the
  passengers that a group displaces from the last day that was sold. On
  the day that is flown a flight can sell more, and the group then
  keeps off passengers who pay more. On the measured day 2 carriers of
  4 had less revenue with the groups. Measured on 25 December 2026.
- **The seats that came back too late are counted at the most.** The
  scorecard has the fewer of the seats that a group gave back late and
  the seats that the flight had empty. A late seat that a traveller
  bought is counted when another seat of the flight left empty.
- **A member's party is split by an upgrade.** The member is moved in
  front, and the others of the booking keep their seats. A passenger
  who buys a seat in front at check-in moves alone in the same way.
- **The offer of a seat in front has 1 price and reaches each
  passenger.** A passenger sees the offer 1 time before the day, at 1
  price, and no carrier lowers its price as the day comes near. A
  passenger with no e-mail address and no mobile number in the record
  has the offer before the day all the same, where such a passenger of
  a real carrier sees it first at check-in. So the seats sold at
  check-in are those of the passengers who booked after the day of the
  offer. On a day of 4 carriers and 1,532 flights the carriers sold 347
  seats at check-in and gave 1,219 to members
  ([business.md](business.md#what-the-cabins-carry)), which is 1 for
  3.5. The pages of American give about 1 seat sold on the day for 13
  given.
- **Overbooking adds passengers and no fares in a trial of the
  calibrated world.** A trial of 2 days of 1 carrier with no overbooking
  boards 22,885 passengers where the carrier boards 23,513 with it. The
  main cabins book 701 fewer, and their fares are 0.4 % higher. Before
  the calibration of 27 December 2026 the fares were lower with no
  overbooking, and a test held that. The bookings that overbooking adds
  are in the low classes. Whether the raised limits keep those classes
  open for travellers who then pay less was not looked at. The test
  holds that the fares move by under 1 %.
- **Fare adjustment earns less than the unconstrained reading with a
  cabin in front.** In the test of the 3 readings of a record, fare
  adjustment ends 0.8 to 0.9 % under the unconstrained reading after 38
  days, on each of 3 seeds, in the main cabin and in all cabins. Before
  the cabins it ended 0.9 % over it. Fare adjustment is the default
  forecaster. The cause is not found. 1 cause was tried for 1 hour and
  is not it: a traveller who looks at the main cabin and buys in front
  on the same flight is a look with no sale in the main cabin's record.
  With that look out of the record the result did not move (1.28 % under
  to 1.23 % under, seed 3). Not tried: the fare of the discount class in
  front against the 2 highest classes of the main cabin, and a
  forecaster that reads the 2 cabins together, which is not built. The
  test holds what is true now: fare adjustment ends within 1 % of the
  unconstrained reading and is still rising. Measured on 27 December
  2026 ([business.md](business.md#three-ways-to-read-a-record)).
- **The pick of a cabin on the day reads the filed fares.** A traveller
  of the day picks a cabin by the lowest fare that the seller files in
  each cabin, and then shops in it. A traveller of the booking window
  compares each fare on sale in each cabin. A cabin whose low classes
  are closed can be picked, and the traveller then finds a dearer fare.
- **An upgrade before the day is of 1 flight.** A passenger with a trip
  over 2 flights, and a passenger who books after the day of the offer,
  have no offer before the day. The second has the offer at check-in.
- **A seat sold at check-in is priced by a new draw.** The airport does
  not have the traveller of a booking. It draws what room is worth to a
  passenger from the passenger's record, among the travellers who did
  not take the offer before the day.
- **Each carrier's partners pay as 2 US carriers' partners do.** The
  partners' cash is 85 cents for each dollar of the members' own
  travel, set from the reports of Delta and American. A low-cost
  carrier, and a carrier with no card agreement, have the same rule. On
  a day of 4 carriers of the compiled world the cash was $10.8 million,
  and $5.4 million of it was revenue of the day. Measured on 25
  December 2026.
- **A member whom the programme brings is a copy of another member.**
  The member books on the same day before departure and pays the same
  at the most. The chance of 2 times the value of the miles is the
  world's own, and no report was read for it.
- **A member's reward does little in the booking windows.** A member
  holds the fare less the value of its miles against the most that the
  member pays. The limits of the flights bound the bookings. A measure
  had the reward alone, and the award seats closed. On its first 2
  days the members still remembered award seats, and the fares were
  0.03 % and 0.12 % over the fares with no programme. The members
  booked did not fall as the memory fell. The members that the
  programme brings move the fares. Measured on 25 December 2026.
- **The deferred revenue of a programme has no balance.** A day defers
  $6.1 million for the miles earned and the partners' miles, and its
  award seats bring $3.0 million back. The world keeps no liability
  from one day to the next. Measured on 25 December 2026.

## Open: money

- **The books of shared money do not follow the machine yet.** Found on
  31 December 2026 against the rules of
  [research/shared-money.md](research/shared-money.md), section 11.
  Each is a move that the table of [laws-money.md](laws-money.md) has
  and that a ledger writes in another way:
  - The ledger writes the part of the carrier that is to fly, and the
    charge that the seller keeps, when the ticket is sold. The rule
    writes them when the coupon is flown.
  - A passenger of a cancelled flight who is left with no flight has
    the fare back on the scorecard, and no coupon is refunded.
  - A passenger who did not come and whose booking another system holds
    has no refund in any book.
  - The ledger counts an infant on a lap as a seat of the leg.
  - The carrier's fees of a ticket are divided between the segments
    with integer division, and the remainder is in no account.
  - The fare engine of jetway has 1 table of the fares of children
    for each market. The world has the rule of a market by 2 detours:
    a child inside the United States is priced as an adult, and the
    engine is not asked for an infant on a lap there. A rule with
    another share cannot be priced until the engine reads the discount
    from the rule of the fare.
  - A carrier that flies a moved passenger has its revenue at the
    moment at which the first carrier's scorecard has the cost, which
    is the cancellation. The rule earns it when the new flight leaves.
    A carrier that another machine runs has no line for it.
- **The travellers of a day and the records of its bookings have 1
  stream of draws.** The record of a booking takes draws for the names,
  the kinds and the requests of its passengers from the stream that
  then draws the travellers of the next flights. A change of what a
  record draws is another sample of travellers for the day, and each
  figure of a measure then moves. The fares of a party's kinds were
  made right with no change of the record's draws for this reason: the
  record is changed after its draws. Found on 31 December 2026. A
  stream of the records' own is 1 change of each measured figure, and
  it is not made.
- **The inventory sells a class with a forced answer past the cabin.**
  Jetway's inventory gives a forced answer to each request and counts
  the seats with no look at the cabin's level
  (`pkg/inventory/inventory.go`, `Decide`). A program or a lever that
  sets the forced answer KK sells past the cabin. The owner named it on
  31 December 2026: "class with a status of open can oversell the
  class". The rule is in [laws-money.md](laws-money.md), under the
  cabin.
- **A trial of a strategy for 1 cabin shows an empty scope.** The
  revenue desk's trial reads the scope of a cabin (`@Y`) as a market.
  The answer has no words for the 2 strategies and no flights in the
  scope. Found on 31 December 2026 (`internal/sim/revdesk.go`,
  `RMWhatIf` and `sellArm`).

- **A flight has the load of the fill, and not the load of its own
  record.** The table T-100 has the passengers and the seats of each
  carrier on each segment to, from and in the United States. The world
  gives each flight the load of the fill, with a band for the hour and
  a draw. The table has the 12 months of July 2025 to June 2026 against
  what the world flew on 26 January 2026, with the fill at 0.85 and the
  pool of 31 December 2026. A market of the world has 2 to 8 flights,
  so 1 day is a small sample.

  | Carrier and market | The record | The world |
  | --- | --- | --- |
  | Air Canada, Vancouver to Los Angeles | 0.895 | 0.751 |
  | Air Canada, Toronto to New York LaGuardia | 0.805 | 0.832 |
  | United, Newark to London | 0.783 | 0.874 |
  | United, San Francisco to Newark | 0.899 | 0.886 |
  | United, Chicago to Denver | 0.853 | 0.843 |
  | British Airways, London to New York | 0.856 | 0.886 |
  | Lufthansa, Frankfurt to New York | 0.831 | 0.630 |
  | Emirates, Dubai to New York | 0.749 | 0.808 |
  | Qantas, Sydney to Los Angeles | 0.766 | 0.798 |
  | WestJet, Calgary to Las Vegas | 0.844 | 0.892 |

  The load of a flight from the record is not built. It needs 4 parts.
  `scripts/t100_table.py` keeps the passengers of a segment beside its
  seats in `data/t100-segments.csv`. The compiler of the schedule by the
  local clock writes the load of the 12 months on each flight whose
  carrier and segment are in the record, as a field of the manifest
  (`internal/world`). A carrier that is not in the record has the load
  of its own report, from a table with a source for each row. The fill
  draws the pool of such a flight for that load in place of `-fill`,
  which stays the load of a flight with no figure. The month stays in
  the travellers of the date, so the load is of the 12 months and not
  of 1 month.
- **The measure of a day of money flies 3 % fewer passengers than a
  world that runs.** On Saturday 30 January 2027 the measure and a live
  world of 6 carriers hold the same bookings: 487,175 seats booked on
  698,650. The measure flies 435,188 of them, which is 0.893, and the
  live world 447,546, which is 0.919. In the measure 8.1 % are
  passengers who do not come, and 2.6 % more do not fly. The measure
  moves no clock and nobody acts in it: a passenger whose first flight
  is late misses the second, and the rest of the trip of a passenger
  who does not come is cancelled. In a world that runs the desks hold a
  flight and book such a passenger again. That reading is not proved:
  the measure now writes the scorecard's count of each. Found on 31
  December 2026. The sales of the day are not the cause: at warp 480 a
  world sells about 90 travellers in a day.
- **No carrier files a sale fare for a flight behind its curve.** A
  revenue desk of an airline opens lower classes and files a sale fare
  when a flight is behind its bookings. The desks of the world set the
  limits of the classes that are filed, and the pricing desk moves a
  whole market against a rival. On 26 January 2026, of 100 travellers
  who look at a long flight of Air Canada, 29 buy nothing with each
  class on sale. Not built, and no figure of a sale was read.
- **A long flight of a network carrier is three quarters booked, and
  its front cabins two fifths.** After the fix of 31 December 2026, on
  26 January 2026 at $1.97 a gallon, Air Canada's flights between 2
  regions have 0.793 of their seats booked and its other flights 0.894.
  The fill draws the pool of a flight for 0.85 of its seats, and 100
  travellers of the pool of a long flight book 71 seats where those of
  a short flight book 85. By cabin the long flights have 0.396 of
  business, 0.283 of first, 0.872 of premium economy and 0.848 of the main
  cabin booked. Business and first are 12 % of the seats of those
  flights. A booked passenger in 12 does not come (8.0 %, from the
  report of the Government Accountability Office in
  `internal/tariff`), so Air Canada books 0.840 of its seats and flies
  0.754. It reports 85.0 % for 2024. The table T-100 of July 2025 to June
  2026 has the flights between the United States and another country
  0.816 full by seats, and the flights within the United States 0.793:
  a long flight of an airline is as full as a short one. 3 causes are
  open. First, no leisure traveller buys a seat in business: the most
  that a traveller pays is of the fares of the main cabin. Second, the
  employer of 35 in 100 business travellers pays for business on a long
  flight, within the most that the traveller pays. An award is a seat of
  the main cabin, no company has a fare of the business cabin, and 1
  booking in 5 of that cabin is an upgrade that the carrier sold. A survey of 168 travel managers of November 2025 has
  business class "permitted at least sometimes in 64% of for-profit
  companies, most often for flights of 5 to 6 hours or more"
  (hospitalitynet.org, read on 30 December 2026). Third, 30 % of the
  leisure travellers of each market do not come back, and are shown no
  fare of a round trip. That share is the world's own. Since 31
  December 2026 the pool of a flight between 2 regions is larger by the
  travellers who will not pay a fare there
  ([business.md](business.md#travellers)), and the figures of this item
  are of before that. With it Air Canada's long flights have 0.906 of
  their seats booked: 0.970 of the main cabin, 0.925 of premium economy,
  0.458 of business and 0.379 of first. The main cabin carries what the
  front cabins do not. Business is 11.5 to 13.6 % of the seats of the
  long flights of the 6 network carriers of the measure and has 16 to
  20 % of their fares, at $1,260 to $2,180 for a passenger who paid for
  it. At 0.75 booked and the same fare the cabin would bring 7 to 13 %
  more revenue to each carrier, less what those passengers pay in the
  cabins behind. No figure of the load of a business cabin was read.
- **In the world by the local clock a network carrier has American's
  seats, and its aircraft fly fewer hours.** Measured on 30 December
  2026 on Saturday 30 January 2027, before the fixes of that day.
  Emirates costs 9.04 US cents for a seat-kilometre there and 6.99 in
  the world by the UTC clock. Fuel is 0.84 of the 2.05 cents, the
  aircraft 0.44, maintenance 0.27, and denied boarding and the
  passengers' rights 0.52. The schedule by the local clock has the
  types of today's fleets: 171 of Emirates' 303 flights are on the
  Boeing 777-300ER. Each network carrier has the layout of American
  Airlines for a type (`internal/cabins`): 304 seats on that aircraft,
  of them 60 in first and business. So Emirates burns 0.0310 kg of fuel
  for a seat-kilometre there, and 0.0244 in the other world, where the
  compiler gave it the Boeing 787-9. The layouts of other carriers were
  not read. The Airbus A380 has no layout, and a type with no layout has
  1 cabin: Emirates' 68 flights on it and British Airways' 14 sell no
  seat in front. Emirates has 192 aircraft in lines there that fly 10.1 block
  hours on the mean day, and 137 that fly 13.5 hours in the other world.
  British Airways has 235 at 9.9 hours and 170 at 11.5. The fix is in
  the compiler and its tables (`internal/cabins`, `internal/world`): a
  layout for each carrier and type from the carrier's fleet table, and
  lines that turn a long flight back on the same day. Both were made on
  31 December 2026 ([fixed](#fixed)), and the figures of this entry are
  of before them.
  The denied boarding of that world was a fault of the departure
  control, which the stream of the operating day fixed on 31 December
  2026. With that fix and the fixes of the money, Emirates has -22.8 %
  at 0.720 on its day of that measure, where it had -99.3 % at 0.445,
  and Lufthansa -47.9 % at 0.743, where it had -116.5 % at 0.603.
- **A flight that does not fly each day is off on Tuesday and Saturday.**
  The compiler gives such a flight the days `13457`. The on-time record
  of the Bureau of Transportation Statistics for November 2025 has, by
  the carrier that sells a flight, the flights of each day of the week
  over the mean day. All carriers have 0.975 on Tuesday, 0.983 on
  Wednesday and 0.935 on Saturday. United has 0.990, 1.013 and 0.953.
  Frontier has 0.629, 0.625 and 0.901: it takes its flights out on
  Tuesday and Wednesday. In the world by the local clock United has
  0.855 of the seat-kilometres of its mean day on Tuesday and on
  Saturday, and Frontier 0.508. November 2025 has a holiday on a
  Thursday and the flight cuts of a government shutdown. The fix is in
  the compiler (`internal/world`): the days of each flight from the
  record. It was made on 31 December 2026 for the schedule by the local
  clock ([fixed](#fixed)): United has 0.965 of its flights of the mean
  day on a Tuesday and 0.925 on a Saturday there.
- **A trip over 2 legs in a market that the carrier flies nonstop is
  counted at the fares of its 2 legs.** The traveller is shown the fare
  of the market and chooses by it. That fare has no routing over the
  connection, so the pricing sells a fare for each leg, and the ledger
  counts those. On a day of January 2027 such records of Air Canada
  have $1,684,000 where their travellers chose $676,000. That is 5 % of
  its fares, and WestJet has 7 %. On the calibration day of the test
  world of the United States the records of such trips have 2.06 times
  what their travellers chose, and all the records together 6.7 % more.
  `TestFillSellsTheReportsFares` holds the fare level with that in. A
  fix moves the level by that much, and the tariff's `mixRatio` with
  it. Measured on 30 December 2026 and not fixed.
- **The advance sales connect a traveller over any point.** A trip that
  goes on takes 1 of the next 4 departures from where its first flight
  lands, in any direction. The fare is of the direct distance of the
  market. On a day of January 2027, 48 % of Air Canada's trips over 2
  legs fly more than 2 times the direct distance. Emirates has 50 % and
  WestJet 45 %. A trip of Emirates that flies more than 4 times the
  direct distance pays 3.1 cents for a seat-mile flown, and a trip on 1
  of its flights between 2 regions pays 14.7 cents.
- **British Airways, KLM and Singapore Airlines lose a tenth of their
  revenue on a measured day.** After the fix of 30 December 2026 they
  have -13.5 %, -13.2 % and -8.4 % on 26 January 2026, with 0.72 to 0.78
  of their seats full. The next 3 items have the costs of a carrier of
  Europe and of Asia. Air Canada has -2.5 %, and reports 4.1 % for 2025.
  Emirates has 13.0 %, and reports a profit of 15.0 % of its revenue.
  The reported figures of Air Canada and Emirates in this list are from
  the summary of a web search on 30 December 2026. The pages of the 2
  carriers were not opened.
- **A carrier of Europe still loses money on a measured day.** With
  the cabins and the fuel part of a fare, Lufthansa has -26 %, Air
  France -16 % and Transavia France -16 % on a day of January 2027, and
  easyJet has 1 %
  ([business.md](business.md#carriers-outside-the-united-states)). With
  no fuel part Lufthansa has -28 %, Air France -16 %, Transavia France
  -26 % and easyJet -5 %. The fuel of that day is 7 to 14 points. A
  network carrier flies its flights of Europe alone, with no long
  flights to pay for them. Transavia France earns a fifth less than
  Transavia reports. What the law owes a passenger is 4 times what
  Lufthansa reports for flight irregularities, in a measure where nobody
  recovers a cancelled flight.
- **A network carrier of Europe pays for the cabin of a carrier of the
  United States.** It has American's narrow-body: 150 seats on an A320,
  with 12 in front. An airline of Europe has economy seats with the
  middle seat free in front. With the cabins Lufthansa has 13 % fewer
  seats on the same flights, and its cost for a seat-mile is 4.5 %
  higher: 25.91 cents where it was 24.80.
- **The cost table of 4 regions is an estimate.** A carrier of Asia,
  the Middle East, Africa or Oceania has the share of its region's
  fares: 0.55, 0.75, 0.90 and 0.80. So has an ultra-low-cost carrier of
  Latin America. No report with a cost without fuel was read for them.
  The events of a day are from carriers of the United States, and the
  measured day of Europe costs 1.4 to 4.8 times as much in events.
- **The aircraft line is 52 to 71 % over the reports.** It is so for
  carriers of the United States and for easyJet. The world rents each
  leased aircraft at the rate of a new lease. Before the cabins the line
  was a third to a half over: an aircraft of a network carrier has 16 %
  fewer seats with them.
- **The margin of a year is an estimate.** A week of July 2025 and a
  week of January 2026 are measured, with 4 of the 12 carriers of the
  test world of the United States
  ([business.md](business.md#a-week-of-money)). The year is the 12
  months between the 2 weeks, by each month's count of travellers:
  6.1 % for United, with the cabins. The other 8 carriers and the other
  months are not flown.
- **A carrier of the world flies each seat at each price of fuel.** On
  26 January 2027, at $3.33 a gallon, Air Canada had -12.1 % of margin
  with the fuel part and -19.1 % with no part, after the fix of 30
  December 2026 for the travellers. United had -6.3 % and -14.4 %. With
  the fix of 31 December for the fare of a round trip they have -9.7 %
  and -5.1 % with the part. The
  same day at $1.97 a gallon had -2.5 % for Air Canada, and the
  carriers report 4.1 % and 8.0 % for 2025. The fuel of that day costs
  Air Canada 17 % of its revenue more than at $1.97. The part brings
  6.3 % more revenue from 6.1 % fewer passengers. A carrier of the
  world takes no flight out, so it pays for the fuel of each seat. In
  the third quarter of 2022 United flew a tenth less capacity than in
  2019, and its flights were 87.1 % full
  ([business.md](business.md#the-fuel-part-of-a-fare)).
- **A Saturday of January loses a quarter of the revenue of a network
  carrier.** On Saturday 30 January 2027, at $3.56 a gallon, Air Canada
  has -25.0 % of margin at 0.658 of its seats, United -25.2 % at 0.684,
  British Airways -33.9 % at 0.680 and Lufthansa -41.0 % at 0.645, by
  the UTC clock. That is after the fixes of 30 and 31 December 2026,
  with the pool of a flight between 2 regions. The same carriers have
  1.2 %, 2.3 %, -9.7 % and -10.7 % on the day with no calendar at $3.33.
  Before that pool they had -40.1 %, -35.9 %, -45.5 % and -56.8 % on the
  Saturday. The Saturday by the local clock was not flown with the
  pool. A
  Saturday has 0.40 of the travellers on business of an ordinary day,
  and that figure is the world's own. The schedule by the UTC clock has
  0.99 of Air Canada's seat-kilometres of the mean day on a Saturday,
  0.97 of United's and 0.92 of Southwest's. The aircraft, the crews and
  the staff are costs of a day. No carrier of the world takes flights
  out of a quiet day.
- **The seats of a Saturday are the compiler's, and the travellers on
  business of a Saturday are the world's own.** The count of the
  checkpoints has 0.916 of the travellers of the mean day on a Saturday.
  The on-time record of November 2025 has 0.935 of the flights of the
  mean day on a Saturday for all carriers, 0.953 for United and 0.919
  for Southwest. So a Saturday of an airline is 0.98 as full as its
  mean day. The world by the UTC clock has 0.967 of United's
  seat-kilometres on a Saturday and the world by the local clock 0.855:
  0.95 and 1.07 as full. The fall of the margin on a Saturday is from
  the fares: 0.40 of the travellers on business. The fuel, the
  airports, the navigation, the handling and the maintenance follow a
  flight, and they are 54 % of Air Canada's cost on 26 January 2027. A
  carrier that took 6.5 % of its flights out of a Saturday would save
  3.5 % of its cost, which is 4 points of margin. The seats of a month
  are in the travellers since 30 December 2026, so a month has the load
  of the airlines and no saving is left there. No mechanic for the
  schedule of a quiet day is built.
- **The world carries no cargo, and a carrier pays the costs of a
  company that carries it.** The rate for staff and overheads brings a
  carrier's cost to the cost of its kind in the reports, which is the
  cost of the whole company. The reports of United, Delta and American
  have 0.38 cents of cargo revenue for a seat-mile in 18.54 cents of
  revenue: 2.0 %. The 24 largest carriers of Canada had 7.7 % of their
  operating revenue from cargo in the fourth quarter of 2024, with the
  cargo airlines among them (Statistics Canada, The Daily, 28 May 2025).
  Emirates SkyCargo "generated 19 per cent of The Emirates Group's total
  revenues" in the year to March 2009 (its article in Wikipedia). No
  report of a carrier of Asia was read. So a network carrier of North
  America is 2 to 8 points of margin short, and a carrier of the Gulf
  more. A cargo line is not built. The smallest line has 4 parts. A
  flight earns for the belly of its type that the bags of its passengers
  leave free, by the kilometre, at a yield of its region. The costs are
  in the cost table of the region already, but for the fuel of the
  weight. A lever of the pricing department sets the share of the belly
  that the carrier sells. The scorecard, the export of a day and the
  `finance` tool have the line, and the atlas has it on the plate of
  the money.
- **A low-cost carrier outside North America costs more than it
  earns.** It was first measured on 30 December 2026. On Saturday 30
  January 2027 Wizz Air has -62.9 % of margin at 0.737 of its seats, and
  AirAsia -21.3 % at 0.642. Wizz Air reports 91.2 % of its seats full
  and a profit in its year to March 2025 (its article in Wikipedia). The
  world's Wizz Air earns 5.11 US cents for a passenger-kilometre and
  costs 7.01 for a seat-kilometre, of which fuel is 36 %, maintenance
  14 % and the aircraft 16 %. Its rate for staff and overheads is
  0: the lines that the world models are over the whole cost of the
  table for its kind and region. The maintenance rate is of the fleets
  of the world, and Wizz Air's fleet is new. Southwest has -3.4 % at
  0.701 on that Saturday, and Frontier -11.3 % at 0.753.
- **The count of the fuel part has 1 elasticity, and the shop of the
  day has none.** The travellers of a market fall with its fuel part
  with an elasticity of -0.8. The study has a multiplier for each region,
  from 0.6 over the Pacific to 1.4 in Europe, and -0.6 for a price that
  a group of countries moves. The world uses 1 figure. The price is the
  mean fare of the fare line, and a passenger in a front cabin pays
  more than that. The count is in the advance sales. The shop of the
  day has the same count of travellers at each price of fuel.
- **A leisure traveller who stays 10 days can have no Saturday
  night.** A leisure traveller stays 3 to 14 days, and 3 in 4 have a
  Saturday night away, whatever the stay (`internal/market`). By the
  calendar a stay of 7 days or more has one, and 88 % of the stays of
  3 to 14 days have one. A fare of a round trip of a network carrier
  needs that night. Found on 30 December 2026 and not changed: both figures are the
  world's own.
- **Frontier flies half of its schedule on a Saturday by the local
  clock, and pays for the whole day.** The world by the local clock has
  289 of Frontier's 658 flights on a Tuesday and on a Saturday: 0.51 of
  the seat-kilometres of its mean day. United has 0.86 and Southwest
  0.85. On Saturday 30 January 2027, before the fixes of that day,
  Frontier had -39.3 % of margin at 0.749 of its seats, and its crews
  were 22 % of its cost. The crews and the aircraft are costs of a
  day. The days of each flight are from the compiler of the schedule,
  and they were not checked against a table of flights by day. Since 31
  December 2026 they are from such a table ([fixed](#fixed)): Frontier
  has 0.61 of its flights of the mean day on a Tuesday and on a
  Wednesday, and 0.83 on a Saturday.
- **The fares follow the fuel, and the margins do not.** Each fare has
  a fuel part since 27 December 2026
  ([business.md](business.md#a-week-of-money-with-the-fuel-part)). In a
  week of January 2027 at $3.32 to $3.56 a gallon, with the cabins,
  Spirit has 11.3 of its 15.6 points of margin again, Frontier 9.6 of
  15.0, Southwest 4.7 of 9.8 and United 0.1 of 11.5. What is left has 3
  parts, and cause 5 of
  [the bridge](business.md#the-bridge-to-an-airline) has the same 3. A
  traveller of a network carrier buys a lower class or does not fly:
  United loses 5.6 % of its passengers, and its revenue does not rise.
  A leisure traveller of the world pays up to a multiple of the lowest
  fare of the fare line, whatever fuel costs, and a network carrier
  files over that fare. A passenger of Southwest pays about half of the
  part: its fares for a passenger rise by $9 where the part is $18. And
  the part is worked out for 0.82 of the seats full, where the week has
  0.67 to 0.74 of them full: no carrier takes seats out when fuel costs
  more. The figures of this item are of before 30 December 2026. The
  second part is fixed: the travellers of a market follow its fuel
  part.
- **The step, the load and the floor of the fuel part are the world's
  own.** The step of 15 cents is Japan Airlines' ¥1,000 a barrel at 1
  rate of exchange. A difference of less than 1 step moves no fare. On
  Monday 26 January 2026 a carrier pays 14.8 cents less than in the
  months of the fares, so that week has no fuel part by 0.2 cents. The
  fuel of a passenger is the fuel of a seat over 0.82. A part under 0
  takes no more than half of the lowest fare of a market.
- **A carrier has the new fare on each seat at once.** A world sells
  the booking windows of a day in 1 pass, at the fares of the day.
  United had sold 23 % of a quarter before the rise of 2026, and its
  revenue followed the fuel over 3 quarters.
- **The hedges of a world begin at the price of its first day.** A
  carrier that hedges begins with a swap at the price that the market
  expects on day 0. In a world that starts when fuel is dear, that is
  not the price of the year before. A carrier of Europe pays $3.17 to
  $3.28 a gallon on 26 January 2027, where the market has $3.47. Ryanair
  had 80 % of its fuel at $67 a barrel in 2026, and its fares fell.
- **A fare over a connection has the fuel of the market's length.** It
  has the amount of a flight between its 2 ends and the amount of a
  second take-off. The 2 flights are longer than that.
- **A projection has a third of the fuel part.** The value of a
  passenger in the projection of a new service, and in the cost of a
  cancellation, is the full fare over 3.6 times the travellers' mix. The
  fuel part is in the full fare 1 time.
- **The cost table of an ultra-low-cost carrier is an estimate.** No
  report of such a carrier of the United States was read for 2025, and
  the bridge has no published figure for it. Its factor from 2019 is
  the mean of 4 carriers of other kinds.
- **The events of a day are of 1 week.** The rate for staff and
  overheads takes out what the events cost in the week of 26 January to
  1 February 2026, for 1 network carrier, 1 hybrid carrier and 2
  ultra-low-cost carriers. A week of January has more de-icing than a
  week of July. Nobody recovers a cancelled flight in the measure.
- **3 measures still fly a world of seed 1 with the fuel of seed 0.**
  The measures of the notices, the coupons and the export build a world
  of some carriers with no seed
  (`internal/sim/notices_measure_test.go`,
  `internal/sim/coupons_measure_test.go`,
  `internal/sim/export_measure_test.go`). The dollar figures of fuel in
  their days are at the price of seed 0. Traced in the code on 27
  December 2026.
- **A hybrid carrier earns 29 % more for a seat-mile than Southwest
  reports.** The fare of a trip is on the report's line. A passenger of
  the world flies about 1 flight, and a Southwest passenger's trip is
  1,040 miles over flights of 780 miles.
- **The maintenance line is 2 times the reports' line for a network
  carrier, and 2.8 times for Southwest.** The reports
  have materials and outside repairs, and the world's rate has the
  wages too, scaled from a figure for the fleets of the world. The part
  that is a fault is not known. The rate for staff and overheads takes
  up the difference, so the total is the published one. Before the
  cabins the line was 70 % over for a network carrier: the rate is for a
  block hour, and the aircraft has 16 % fewer seats.
- **The selling line of a network carrier is 13 to 20 % under the
  reports.** The fee of a sale through a distribution system is of
  2019.
- **The aircraft line has interest.** An operating margin is before
  interest, and the scorecard's margin is after the interest on the
  aircraft that a carrier owns.
- **A low-cost carrier pays 65 % of an airport's charge.** That share
  is an estimate. Southwest's report has 1.21 cents for a seat-mile, and
  the world's Southwest pays 0.99.
- **The shortest trips pay 8 % over the report's line.** Trips of 1,000
  to 1,499 miles pay 5 % under it. The calibration holds each band
  within a tenth.
- **Dollar figures of older measured days are of the old fare level.**
  The days of the brands, the groups, the programme and the calendar in
  business.md, and the day of the notices in run-a-carrier.md, were not
  measured again after 27 December 2026. The measures of the brands,
  the groups and the programme also have no line for staff and
  overheads: they do not set the rate. The days of the brands, the
  groups, the programme, the cabins and the dispatch desk also had the
  fuel of a world of seed 0, where the world file has seed 1.
- **A carrier that takes another carrier's passengers is not paid.**
  The carrier that cancels a flight is charged for the seats that
  another carrier gives its passengers. The scorecard of the carrier
  that flies them has no revenue for those seats. Traced in the code.
- **The sales ledger is not a day's on a split world.** A distribution
  machine never resets its ledger, and a region reads the running total.
  A round trip sold yesterday is counted again today. Reported by 2
  reviewers.
- **An agency's own fee is counted as the carrier's revenue.** Reported.
- **A reissue adds the fare to the settlement's gross again.** Reported.
- **Settlement is worked out again from books that retention is
  emptying.** Reported.
- **The fee for regional flying has no rate card.** An agreement pays a
  rate for each departure, each block hour and each aircraft, with
  incentives for completed flights and flights on time. The world's fee
  is the regional carrier's costs for the day, as the world's models
  have them, divided by 0.9. It has no incentive, and none of the
  regional carrier's overheads. A regional carrier that is also a
  carrier of the world has no line for the fees that it earns. The
  operations desk's projection counts the regional crews at their cost,
  with no margin. A booking on a regional flight does not name the
  carrier that flies it.

- **A measure of the money that names no flown day compares 2 days.** The
  measure of a day (`TestWhatAWeekOfMoneyIsOnAWorld`) names the date of the
  economy with `WHOLESKY_DATE`. The day that the plan flies is another
  thing: with no named day it is 30 days out from the wall clock
  (`world.SellingDate`), and each flight's own delay is drawn from that
  date. A run before 00:00 UTC on 1 January 2027 flew 30 January, and a
  run after it flew 31 January. The line passenger rights of 8 carriers
  differed by 2.38 million dollars between the 2. About 1.18 million were
  the day: on 31 January British Airways has 9 flights that land 3 hours
  late where it has 1 on 30 January, Lufthansa 6 where it has none, and
  KLM 3 cancellations where it has none. The rest is the regime of
  Canada, which `internal/rights` has since 31 December 2026: WestJet and
  Air Canada paid nothing for a delay before it. The cure: a run names its
  day with `WHOLESKY_TEST_DAY`, as the CI does. A run of 1 January 2027
  that named 30 January counted the regime of Canada apart: 1.21 million
  dollars of the line on that day, of which 0.83 million were for missed
  connections and 0.38 million for late and cancelled flights. With no
  regime of Canada the line of that run was 1.86 million, and the run
  before had 1.85 million.
- **A passenger who makes a connection off a late flight is owed by the
  late flight's delay.** The law counts the delay at the final
  destination, which is the next flight's. On 30 January 2027 the 8
  carriers had 372 such passengers. The sums of the late flights had 15.1
  thousand dollars for them, of which 2.3 thousand were compensation and
  the rest meals. The desk that holds a departure for its connections
  counts a passenger whom it saves as owed nothing, and the scorecard then
  has that passenger in the sum of the late flight. The cure: the counter
  keeps the passengers who made the flight as it keeps those who missed
  it, and the sum of the late flight owes them the care only.
- **The cause of a missed connection is the carrier's when the flight
  before it was not late.** A passenger with a connection of the minimum
  time misses the next flight 12 times in 100 with both flights on time
  (`airport.Misconnect`). The scorecard takes the cause of the first
  flight, and a flight with no delay has the carrier's cause. On 30
  January 2027 the 8 carriers had 5,112 missed connections, which were
  1.96 of the 3.06 million dollars of the line passenger rights. 4,022 of
  them were off a flight that was less than 2 hours late, for 1.61
  million. Not measured: how many of those flights were on time. The
  European Union's page gives no compensation to a passenger who misses
  the flight because of a delay at a security check, or who is not at the
  gate in time. The cure: a missed connection off a flight that was on
  time is owed no compensation.

- **No carrier answers the price of fuel.** At $3.33 a gallon the fuel
  part of a fare is 7 steps, fewer travellers come, and the 8 carriers
  of the measure fly 0.752 to 0.801 of their seats with the fill at
  0.85. The carriers report 0.82 to 0.87. No carrier flies fewer seats,
  and no carrier sells another fare, for the price of fuel or for a
  quiet month. 7 points of load are 9 % of a carrier's revenue. At
  $1.97 the same day gave British Airways -4.7 %, Lufthansa -6.4 % and
  KLM -0.8 %, where they have -8.9, -10.7 and -4.6 % at $3.33. Found
  on 30 December 2026, with the figures of 1 January 2027
  ([business.md](business.md#carriers-outside-the-united-states)). Not
  built: a capacity answer and a fare answer are each a mechanic.
- **A flight between 2 regions earns less than the reports.** A market
  between 2 regions has the line of the fare report of the United
  States at its length. That report has no such market. Lufthansa's
  flights to the Americas report 16.5 US cents for a passenger-mile and
  771 dollars for a passenger on 4,665 miles, and the world's Lufthansa
  has 13.2 cents and 533 dollars on 4,106 miles. Emirates reports 16.1
  cents (a search excerpt) where the world's has 13.7. Found on 1
  January 2027. The cure is a line for such markets from the long
  yields of the reports, held against them in a measure as the factor
  of Europe was. No factor was set: a carrier's yield over the line is
  not the factor, because a network carrier earns more than the mean
  fare of a market.
- **The cost of a carrier of the Middle East, Oceania, Asia or Africa
  is an estimate.** Its share of the cost table is the fare factor of
  a market inside its region. Emirates has 96 % of its seat-miles
  between 2 regions and Qantas 61 %, where the fare factor is 1. So
  Emirates earns 15.3 % and Qantas 7.6 % on the owner's day by an
  estimate. No report of the 2 was read on a page. The scorecard says
  that the share is an estimate (`cost_share_from`). Found on 1 January
  2027.
- **A leg's part of a through fare is by its distance.** The fill gives
  each flight of a trip its part of the fare by kilometres. The
  carriers divide a fare by prorate factors, which give a short leg
  more. The sums of a carrier are right. The fares of 1 flight, and
  the fares of the short flights of a hub carrier, are low beside a
  report by traffic region. Found on 1 January 2027.
- **The curve of a missed connection has no source.**
  `airport.Misconnect` (internal/airport/airport.go) is a logistic curve:
  a passenger needs 10 minutes less than the minimum connecting time, and
  the scale is 5 minutes. Its comment says that no published curve was
  found. On 30 January 2027 the 8 carriers of the measure had 91,360
  connecting passengers, and 5,112 missed the flight: 5.6 in 100. 279 of
  the 49,679 whose arrival was on time missed, 969 of the 28,815 whose
  arrival was less than 30 minutes late, 2,799 of the 11,436 with 30 to
  120 minutes, 613 of the 978 with more, and each of the 452 whose arrival
  was cancelled. No page of an airport, a carrier or a regulator that was
  read has the share of connecting passengers who miss. A page of
  statistics has Heathrow's figure for bags: 98.8 in 100 transfer bags
  made the connection in 2025 (airadvisor.com). A summary of a study of
  2007 has the itineraries of more than 10 in 100 passengers disrupted
  for a transfer at Newark, O'Hare, LaGuardia, Kennedy, Dulles or
  Philadelphia (library.hbs.edu, "Improving fairness in flight delays").
  The curve stays until a page has a figure for it. With a scale of
  2.757 minutes, which is a standard deviation of 5, the same draw gives
  4,566 missed and 41 with the arrival on time.
- **The operations centre's model of a plan does not look back for the
  cause of a delay.** `internal/noc/model.go` reads the minutes of a
  flight's own delay and of its slot with the cause that the day drew
  (`dayplan.Flight.OwnBy`), as the law does. It does not look back to the
  leg that brought the aircraft (`internal/sim/cause.go`), and no test
  holds its reading of a drawn cause. The cure: 1 reading, in a package
  that both can ask.
- **Some minutes of a delay have no cause in the law's reading.** The
  hold of a night rule, a remote stand, the tower's hold, a de-icing and
  the wait for the runway are not weighed when the cause of a delay is
  asked. Regulation 261 takes the minutes of an extraordinary circumstance
  off the delay and asks for 3 hours of the rest (the Commission's
  guidelines, section 3.3.3): the model asks for the cause of the most
  minutes. Canada's rule for an earlier delay needs that the carrier took
  all reasonable measures: the model does not ask.

- **The causes of a drawn delay are those of the United States in each
  region, and a recorded day has none.** The shares of `drawCause` are of
  the on-time record of the United States for November 2025. No page with
  the shares of another region was read: a page of statistics has 46 in
  100 minutes of delay in Europe as reactionary in 2024, and no split of
  the rest. A flight of a recorded day has the record's own minutes by
  cause, and the law reads its delay as the carrier's.
- **A flight keeps its drawn delay from a day to the next, and the draw
  has no delay of more than 4 hours.** `delayFor` moves a flight by 1
  place in 100 from a day to the next: a flight that is 2 hours late
  today was more than 45 minutes late on each of the 4 days before. The
  cause of the draw does not have this fault (`drawCause`). The draw's
  tail ends at 4 hours, and a late flight is 43.4 minutes late where the
  first leg of the record is 48.5.
- **The draw and the plan both make minutes of the air system and of
  weather, and the draw has the minutes that a flight loses after the
  gate.** The plan makes slots, the wait for the runway and the
  de-icing, and the draw has 43.1 in 100 of its minutes for the air
  system and 7.5 for weather. In the record the flights that left less
  than 15 minutes late and came in 15 late have 84.7 in 100 of their
  minutes for the air system, and they are 8.4 in 100 of the minutes of
  the record. The cure, when the plan draws the flown time of a leg: the
  draw at the gate takes the shares of the flights that left 15 minutes
  late or more, which are 54.5 for the carrier, 36.7 for the air system,
  8.6 for weather and 0.2 for security, and the minutes after the gate
  are the air system's.

- **The scorecard pays each passenger whom the law owes.** A passenger
  is paid the compensation when the passenger claims it. No free page
  that was read has the share of owed passengers who claim. A search
  result has 38 in 100 for the compensation of Regulation 261 in 2018,
  from the study for the European Commission, and a later estimate of 45
  to 50: the documents are not pages and were not read. Nothing was found
  for Canada's rules. The cure, when a page is read: a share of the
  compensation that is paid, by regime, as a named rule with its source.
  The care is given at the airport and has no such share.
## Open: a world on several machines

- **A region does not put the core's closure in its plan.**
  **reported.** A person closes an airport on the globe of the core. A
  region hears of it at its next look at the core, and cancels its
  flights at the airport that have not left. Its plan does not have the
  closure: a flight of the region that is in the air to the airport
  does not hold and does not go to its alternate. It is let go at its
  time, as each such flight was before 27 December 2026, and the region
  can name the airport as an alternate. The follower of the core has no
  test of a closure. Found on 27 December 2026.
- **A region with no state file of its own keeps no day.** It keeps its
  seats at the core, as 1 JSON document of at most 8 MB. The day does
  not go that way. Such a region builds its day from the schedule when
  it starts again. The cancellations that the rest of the world made
  while it was down do not reach it. Its plan begins again at day 0 of
  the world: its aircraft have the defects of the first day, and not
  those that they had.
- **Nothing on the core runs a day.** Fares are never filed and the
  calendar never moves. Reported.
- **A hedge and a shock to the price of fuel are known to 1 machine.**
  The fuel part of a carrier's prices is worked out from the world's
  date, the shocks to the market and the carrier's hedges
  ([business.md](business.md#the-fuel-part-of-a-fare)). The date and
  the share that a lever sets go to each machine. A hedge that a seat
  takes stays on the machine of its carrier, and a shock on the machine
  that had the event. Another machine then quotes that carrier with
  other steps. A record keeps the price of the machine that priced it.
  The shock was so before 27 December 2026, for the surcharge of long
  flights. Read in the code, and not in a test on 2 machines.
- **A failed poll adds a peer's whole total again**, and the invariants
  check passes when a machine is down. Reported.
- **Regions that share 1 database retire each other's day.**
  **reported.** The end of a day drops the partitions of the flown date,
  and a partition holds that date for each carrier of the database. The
  new day has the same date. A region that turns its day later than
  another drops the bookings that the other has written for the new
  day. Read in the code on 30 December 2026, and not in a test on 2
  machines.
- **A distribution system on a machine of its own never purges its
  book.** **reported.** The machine that flies the day purges the books.
  A machine of the role `gds` flies no day. Its book in a database
  keeps each record, and its book in memory is bounded. Read in the
  code on 30 December 2026.
- **With `-regionals mainline`, each machine keeps a part of a regional
  carrier's roster.** A machine that runs a carrier keeps the part of
  the regional roster that flies for it. A reserve of one part does not
  fly for a carrier on another machine. Each machine must be started
  with the same `-regionals` and `-carriers`. In the code, and not in a
  test on 2 machines.


## Open: the desk that solves the day and the crews

Found on 26 December 2026, with the desk that solves the day. The solver's
day has each crew on its legs, no reserve and no limit of a duty. The
plan of the day calls reserves, positions crews and holds a duty to its
limits. On a large carrier the 2 days do not agree with no move. They
were more than 5 flights and a fifth apart on each of the 3 days of the
compiled sky that were measured for that carrier, and on a recorded day
the solver had 1,119 of 2,330 flights as lost. A
plan that the desk carried out cancelled 2 to 19 flights more than the
desks as they were ([noc.md](noc.md#the-days-that-break)).

The desk now carries a plan out when the 2 days agree within 5 flights or
a fifth, and mends line by line when they do not. That keeps the fault
out of the day, and it keeps most plans of a large carrier out too. The
desk of a carrier also does not solve the day by itself until the
carrier sets `auto=on` in its policy for recovery: a seat or a model
asks for a plan, or pulls the lever `solve`. The repair is the reserves
and the crew desk in the solver's problem. With them, and with the 14
days of the compiled sky flown with the desk, the default can be
`auto=on`.

An ordinary day has lines in trouble too. On 27 December 2026 a live
world of 12 carriers of Europe was read on its day of 27 January 2027 at
04:00, with no event: each carrier had 9 to 69 lines in trouble, which
are lines with a leg that the plan of the day had more than 60 minutes
late. The desk of a carrier with `auto=on` solves the day from 3 lines,
so it solves each day of that world and not only a day that broke. The
count of an ordinary day must come out of that number before the default
changes.

**After a leg that it flew, an aircraft has pilots for a ferry in the
solver's day and none in the plan of the day.** Found on 1 January
2027. The field of an aircraft that says when it can leave as a ferry
is of the aircraft where it stands at the present. After the aircraft
has flown a flight of the problem, the solver has pilots for a ferry of
it at each airport, after the turn and 45 minutes. The plan of the day
has no crew with an aircraft after a leg that flew (`flew` in
`internal/dayplan/lines.go`): the crew goes on with its duty. A ferry
of such an aircraft has reserves at a crew base, or pilots who ride a
flight, or it is refused. So a plan of the solver with a ferry after a
flown leg, as the ferry to the airport where an aircraft must end the
day, can still have that ferry refused for its pilots. The rule that is
not built: the crew that flew the aircraft there flies the ferry when
its duty has no later leg and its limits allow it. The measure of the
desk (`TestWhatTheDeskThatSolvesTheDayDoesOnAWorld`) now logs the
ferries that the day refused for their pilots, and of them those of an
aircraft that had flown a leg. On 24 January 2027 it found none of that
kind: the desk carried 1 plan out in the 4 days of the measure, on the
day as the world draws it for WN. That plan had 4 ferries refused for
their pilots before the repair and 1 after it, each of an aircraft that
had flown no leg. The 1 that is left is not traced: the measure now
logs the words of each such refusal.

The roster is also not asked for the minute of the field. Reserves who
are in their rest make a ferry at a crew base leave later than 90
minutes after the callout, and a base with no reserve pilots of the
type refuses it. That is part of the reserves in the solver's problem,
above.
The repair has 2 parts. In jetway an aircraft of the problem has the
first minute at which it can leave as a ferry from where it stands, or
the word that it cannot, and the solver holds a ferry to it. In the
world the plan of the day gives that minute from its own rule for the
pilots of a ferry: a crew that is with the aircraft, reserves at a crew
base after their callout, or the flight that a crew can ride to the
aircraft. The desk that carries a plan out asks for the ride too.
The night of a crew, built on 1 January 2027 (`internal/workforce/night.go`),
leaves these open:

- **A sick call at a station that is no base can lose the duty.** A
  member who is away and calls in sick the evening before is not in the
  join of the day, and the position is open. The station has no reserve.
  The plan sends a member of a crew base on a flight of the carrier
  (`internal/dayplan/lines.go`, `send`), and the leg waits 180 minutes
  at most. A duty of the early morning has no such flight, and does not
  fly. On a calm day of the gate's world, with no minute flown, 2 legs
  of day 2 and 6 of day 3 were lost for this, and 4, 75 and 57 on days
  1, 2 and 3 in the first 12 carriers of the default world. The look 1 day on cannot know
  the call: it is drawn when the day turns. A repair to decide: a duty
  that lacks only flight attendants, and has 1 or more, flies with their
  seats blocked, as it does today for a call at the report.
- **A member over a limit at a station that is no base.** The look 1
  day on holds each member against the duty of the next day, with the
  duty of today as it is scheduled, and sends a ride in for a position
  that nobody fills. The join of the next day can give a member another
  duty than the look did, when a member who was in the look is sick. On
  the same calm day 1 leg of day 2 and 5 of day 3 were lost for a limit
  in the gate's world. In the default world they were 86 and 44, most
  of them at the carriers of America: see the entry on the UTC clock in
  "Open: the schedule by the local clock".
- **A leg that loses its crew leaves its aircraft behind.** Each leg
  that was cancelled for another cause on those days was a leg with no
  aircraft, on a line that had lost a leg for crew: 4 and 27 in the
  gate's world, 535 and 244 in the default world.
- **A ride in for a whole crew is the day before only.** The plan sends
  the members who are missing for a duty that has members at its
  station. A duty with nobody at its station has a ride in the day
  before, or a crew that a seat positions. On the same calm day, which
  has no seat, 1 leg of day 2 and 4 of day 3 had nobody in the gate's
  world, and 7 and 17 in the default world.
- **The crew of a duty is at another airport than the duty's first.**
  The plan has such a crew report for the first leg of the duty that
  leaves the airport where it is, and a duty with no such leg does not
  fly. 3 legs of day 3 in the gate's world, and 1 of day 2 and 1 of day
  3 in the default world. The cause was not looked for.
- **A member who misses a ride is not put on another flight.** The join
  names the flights of a ride when the day begins. A member goes as far
  as those flights carry the member: when the second flight of a ride
  leaves without the member, the member is at the airport of the
  connection for the night, and the join of the next day sends the
  member home or gives the member a duty there. The roster does not
  look for a later flight in the day. A member who rode in for a duty
  and did not reach its station leaves a position open there. A ride
  takes no seat from the flight's cabin.
- **The line and the pairing.** A member away flies what the pairing
  has, whatever the line says, with no premium. On day 2 of the gate's
  world 1,427 of the 6,593 members that the join gave a duty were on a
  day that their line has as off, and 1,882 of 5,084 on day 3. The
  limits of the member's record still hold.
- **A seat that a carrier buys has no line in the scorecard.**
  `workforce.Costs` has the count and the fare (`SeatsBought`,
  `SeatFares`), and `Total` does not have them. The fare is the world's
  own: 5,000 cents a flight and 8 cents a kilometre. A member who rides
  is paid as the agreement pays a deadhead (`RidePay`, which is in
  `Pay`).
- **The record of a duty for pay has a leg that the world has not
  heard is cancelled.** The place of a member is from the duty as it
  was flown, which the plan gives the roster when the day ends
  (`dayplan.Plan.DutyEnds`). The pay and the limits of the member are
  still from the duty as the plan last described it to the roster.

- **The legs cancelled for crew are more than before the night of a
  crew.** On the calm day of the entries above, the gate's world had 9,
  7 and 7 legs cancelled for crew on days 1, 2 and 3 before, each at a
  crew base, and has 3, 8 and 22. The default world had 100, 106 and
  100, and has 32, 221 and 152. At a crew base the counts are lower: 3,
  4 and 4 in the gate's world and 28, 52 and 33 in the default world,
  because a crew base is now each station where 2 lines begin and end.
  The rest is the 4 kinds at a station that is no base, each with its
  entry above: a sick call, a limit, nobody at the station, and a crew
  at another airport.
- **A flight that goes 1 flight attendant short has no rule of a
  regulation.** When a flight attendant calls in sick at the report and
  another is on the duty, the duty flies 1 short "with seats blocked"
  (`internal/workforce/workforce.go`, `Check`). On the calm day above
  84, 58 and 62 legs a day of the gate's world flew so, and 536, 534 and
  441 of the default world. 14 CFR 121.391 counts the least number by
  the seats of the airplane and has no such case
  (law.cornell.edu/cfr/text/14/121.391, read on 1 January 2027). It is
  the model's rule until the owner decides.
