# The calendar: a world whose date moves

This is a design on paper. No code is written for it.

Today a world sells and flies 1 date of the wire, again and again. At
each midnight the book of each carrier is emptied and written again for
the same date, with the same record locators. The decision is to give
that up: the date of the world moves on each day, a book holds the
dates ahead, and a midnight ends 1 date and loads nothing. jetway gets
no key of the simulator's day. This paper says what the change touches,
what it costs, and the order of the steps.

## The figures

What a turn of the day costs today, measured on 31 December 2026 in a
world of 6 carriers on a database (`docs/known-defects.md`):

| What | Figure |
| --- | --- |
| Records in the database before midnight, and after the purge | 240,376, then 257 |
| Records that the fill then wrote | 305,071 in 14 min 23 s (21,200 a minute) |
| Time that the clock was held | 16 min 35 s |
| The same book in memory, United alone | 288,155 records in 50.6 s (341,000 a minute) |
| The whole world, 13 times the flights, at the rate of the database | About 4.0 million records, 3 hours after each midnight |

What a book of N dates holds. A date that is k days ahead is not full:
it has the share of its bookings that are made k days before departure
or earlier. The figures are from the 2 booking curves of the model
(`internal/market/market.go`, `curveDays`), with 7 leisure travellers
to 3 business travellers, 305,071 records for a full date of the 6
carriers, 2.7 KB of heap and 2.2 KB of rows with indexes for a record
(`docs/full-throttle.md`):

| Dates in the book | Full dates that it equals | 6 carriers: records | Heap | Rows | Whole world: records | Heap |
| --- | --- | --- | --- | --- | --- | --- |
| 1 (today) | 1.0 | 0.31 million | 0.8 GB | 0.7 GB | 4.0 million | 11 GB |
| 2 | 2.0 | 0.61 million | 1.6 GB | 1.3 GB | 8.0 million | 21 GB |
| 3 | 3.0 | 0.91 million | 2.5 GB | 2.0 GB | 11.9 million | 32 GB |
| 7 | 6.7 | 2.06 million | 5.6 GB | 4.5 GB | 26.6 million | 72 GB |
| 14 | 12.5 | 3.81 million | 10.3 GB | 8.4 GB | 49.6 million | 134 GB |
| 30 | 21.5 | 6.55 million | 17.7 GB | 14.4 GB | 85.3 million | 230 GB |
| 63 | 28.3 | 8.63 million | 23.3 GB | 19.0 GB | 112 million | 303 GB |
| 153 (each booking of the curve) | 31.0 | 9.45 million | 25.5 GB | 20.8 GB | 123 million | 332 GB |

The heap with the slack of the collector is 4.8 KB for a record, which
is 1.8 times the heap column.

What a day then writes. In a steady state the bookings that are made in
1 day, for all the dates ahead, are the bookings of 1 full date: 305,071
records for the 6 carriers, which is 3.5 a second over a day, and 46 a
second for the whole world. They arrive while the clock runs. Nothing
must be written at midnight. The cost that stays is the first start of
a world: it writes the whole table row above at 1 time.

## What keys on the 1 date today

| Where | What it keys on | Consequence today |
| --- | --- | --- |
| `internal/sim/opday.go`, `dateOf`; `Sim.BookingDate` | The 1 date of the wire | Each day of each carrier has the same date |
| `internal/fill/fill.go`, `Options.Day` | The flown date: each leg of a fill departs on it | A fill writes 1 date. A return leg is on a date that the world does not fly |
| `internal/fill/fill.go`, `counterBase` | The locator counters start at 1<<29 at each fill | The bookings of a day have the locators of the day before |
| jetway `pkg/store/postgres.go`, `LoadPNRs` | It refuses a batch with a locator that the store holds | The book must be empty before a fill: `purgeTenants` |
| jetway `pkg/store/postgres.go`, `purge_at` | A record is in the partition of the date of its last flight, plus a grace. wholesky sets the grace to 1 second (`internal/sim/sim.go`) | The store already retires by date: `RetireBefore` drops a partition and reads no record |
| jetway `pkg/store/mem.go` | No partition. `PruneRecords` reads each record | A purge in memory costs the whole book |
| jetway `pkg/inventory`, `poolKey` | Carrier, flight, date, board, cabin | The count of today and of tomorrow are the same pool. `Reset` forgets each date. `LiftAll` exists for "a system that sells one date again and again" |
| jetway `pkg/dcs`, `Key` | Flight, date (DDMMM), board | Tomorrow's flight has the key of today's record: `Forget` at the landing, `ForgetNameLists`, and the fault of the name list that was refused from the second day |
| `internal/sim/noc.go`, `newDay`; `internal/host/ground.go`, `NewDay` | 13 maps by flight with no date (announced, cancelled, reinstated and others) | Each is emptied at the turn. "A cancellation ends with its day" is code, and 2 files of tests hold it |
| `internal/revenue/ledger.go`, `Key` | Carrier, number, board, with a filter on the wire date | The ledger is reset and counted again each day |
| `internal/settle`, `internal/interline` | The date of the world, and a read of the whole book | They read 1 date because the book has 1 |
| `internal/sim/export.go`, `state.go`, `daystate.go` | The day number of the economy and its calendar date | These already move. The bookings table of an export reads the wire date |
| `internal/world/ssim.go`; `dayplan` `Replay` | The recorded date | Its delays and its cancellations are applied again each day |
| `internal/sim/day_test.go`, `WHOLESKY_TEST_DAY` | The named day of a test world | A test world flies 1 named date. The sweep of 31 December 2026 flew each of the 366 |

`Options.Calendar` already gives a world a date that moves for 3
things: the days of the week on which a flight flies, the travellers of
a day of the week and of a month, and the kind of day of revenue
management (`internal/sim/calendar.go`). The bookings, the messages,
the weather and the delays stay on the 1 date.

## The draws that read the date

These read the date for what the day draws:

| Draw | Where | Reads |
| --- | --- | --- |
| The weather systems of the day, and with them the regulations and the de-icing | `internal/dayplan/dayplan.go` (`dayKey` from `p.Day`) | The wire date |
| Each flight's own delay | `internal/sim/sim.go`, `delayFor` (carrier, number, date) | The wire date |
| The climate of the month: snow, visibility | `Options.Climate` of the plan | The wire date |
| The flights of the day of the week | `world.Flight.Days` | The calendar date |
| The travellers: the day of the week and the month | `internal/market`, `DayDemand` | The calendar date |
| The fuel price and the economy | `internal/sim/economy.go` | The day number |
| The defects of an aircraft, the rosters | `dayplan` `DayN`, `internal/workforce` | The day number |

So a world that runs for 30 days today has 30 days of the week and 1
day of weather: the same systems, the same de-icing and the same late
flights on each. With the date that moves, each draw reads the date of
the day.

The sweep of the 366 dates is the evidence that the dates differ. The
same 17 tests of the turn of the day failed on 41 of 358 dates when
they took the day as drawn. 1 test failed on 7 dates from December to
April: on the 3 that were read, the flight was de-iced for 10 minutes.
1 test failed on 25 dates, where the plan of a next day cancelled its
flight: on the 2 that were read, for a visual range of 300 m with a
defect of the automatic landing system. A month of world time then
shows what a day does not:

- A winter: the days with de-icing, and the cost of the holdover.
- A schedule by the day of the week, with the flights that are off.
- A holiday: the peak, the days before it, and the returns after it.
- A fuel price that moves under fares that were sold 30 days before.
- Revenue management with bookings that arrive by the days before
  departure, and not a history that the fill writes in 1 pass.

## The book of several dates

The horizon N is how many dates a world sells: today and N-1 dates
ahead. `Options.SellDays` has that name and does nothing today: the
field `sellDays` is never set, and `sellOffset` has no caller.

- Each date in the horizon has a book. A date that comes into the
  horizon is loaded 1 time: its cabins are in the state loading
  (`docs/laws-cabin.md`), the fill writes the bookings that are made by
  then, the count is made for that date, and the cabins open. This is
  the only use of the loading doors.
- Each day, each date in the horizon gets the bookings of that day: the
  share of its curve between k and k-1 days before departure. They are
  sales through the carrier's inventory, so the count decides each, and
  law L14 holds with no second path.
- A midnight ends a date. The flights of that date that have not landed
  go on. The date is retired when its last flight is in and the rule of
  the coupons (law L13) has let its records go.
- A return leg is a segment of a later date in the horizon. It is
  flown. A stay in the model is 1 to 14 days, so each return is in the
  book when N is 15 or more.

## Selling N days ahead: the fill, the locators, jetway

**The booking curve.** It is in `internal/market/market.go`: 17 points
from 63 days to 0, for leisure (8% at 63 days, 83% at 14, 94% at 7) and
for business (1%, 50%, 75%), and the first bookers from 63 to 153 days.
The frames of revenue management are the same days (`internal/rm`). The
curve is by days before departure, so it is right for each date. The
fill does not use it as a curve. It writes each booking of the date and
uses the lead time only to date the record (`CreatedAt`, `fill.go`). For
a date k days ahead the fill must write only the bookings with a lead
of k days or more. 1 thing is not right: a traveller who is not drawn
from the market has another lead, 7 days plus a draw, and no lead under
7 days.

**The locators.** 1 counter for each allocator that does not start
again: the counter is kept with the state of the world. The space of a
carrier is 1<<30 locators, and the fill has the top half: 537 million.
At 305,071 records a day for 6 carriers that is years.

**jetway.** 4 things, each of them a thing that a real system has:

- `LoadPNRs` into a book that is not empty works today. It refuses a
  duplicate locator and nothing else.
- Retirement by date is there in the database. The grace of 1 second
  retires a date at its midnight, which is the fault of the record that
  goes while its flight is in the air. The grace becomes the rule: a
  date is retired when its last flight is in.
- The memory store has no retirement by date. It needs an index by the
  date of the last flight, so that a flown date goes without a read of
  the book.
- The inventory needs a count of 1 date: a reset of the pools of a
  date, and the holds of a date. The store's `SoldSeats` takes a date
  already.

## What goes away, and what stays

Goes away:

- `purgeTenants` at each turn, and the fill of a whole day under the
  hold of the clock: 16 min 35 s for 6 carriers, 3 hours for the world.
- The locators of the day before.
- The loading doors at each midnight and at each start of a carrier's
  day. A date loads 1 time, days before it is flown.
- `Inventory.LiftAll`, the `Forget` of a departure control record for
  the key of tomorrow, and `ForgetNameLists`.
- The 13 maps that are emptied at a turn: they get the date in their
  key, and a cancellation is of its date with no code.
- The reset and the recount of the ledger each day.
- The open items "2 operating days in a book", "a passenger who is
  moved to tomorrow leaves the world's day" and "a member has no year".
- The rule that the book of a day goes whole at its end in a world with
  the calendar (`booksGo`). Today each date of the wire is the day
  after at a turn, and a place that stays is on a flight of another
  day of the week. From step 4 a date of the wire is 1 day for good.
  From step 6 a place on a later date is kept and flown.

Stays:

- The turn of the plan: the weather, the crews and the aircraft of the
  new day.
- The settlement and the billing of a day.
- Laws L13 and L14, and the doors of a date that loads.
- The booking date as a property of a traveller: it becomes the day on
  which the booking is made.

## The steps

Each lands green by itself. The first 2 are small.

1. The locator counter does not start again. The bookings of 2 fills
   have no locator in common. Nothing else changes.
2. The draws read the calendar date. In a world with `Options.Calendar`
   the weather, the climate and each flight's own delay are of the date
   of the day. A world with no calendar is as it is.
3. jetway: the count of 1 date in the inventory, and the retirement by
   date in the memory store.
4. The wire date moves, in a world with `Options.Calendar`. Each day
   has its own date. The book is still emptied and written at the turn,
   for the new date. This is the step with the most tests to change:
   each test that turns a day and looks for the same date.
5. The book of 2 dates. Tomorrow's book is written while the clock
   runs, and the turn loads nothing. The date that ends is retired by
   date. The hold of the clock for the fill is gone. The stream "perf"
   has the other work of a turn.
6. The horizon N, with `SellDays`. The fill writes each date at its
   place on the curve, each day sells for each date, and a return leg
   is flown.
7. The 1 date goes: a world with no calendar gets a calendar from its
   named day, and the code of the 1 date is taken out.

## The recorded day

A recorded day is 1 date by its nature: the flights, the delays and
the cancellations of that date. 3 options:

- A recorded world is a world of 1 day. It starts on its date and
  stops at the end of it. To see it again is to start it again.
- The recorded date is the first date of a calendar. The next days are
  drawn, with the schedule of the recorded day. The record is not
  applied again.
- A recorded period: each date of a month of the public data, flown in
  order. The data is there by month. It is N times the download and
  the compile.

My lean is the second. It is the smallest change, and it ends the
fault of the same cancellations on each day.

## The choices that are the owner's

| Choice | Options | Lean |
| --- | --- | --- |
| The horizon N of a world that a person runs | 2, 3, 15, 63 | 3 for a demo and for the tests; 15 for a world of some carriers with a database, so that each return is flown; the whole world stays at 2 until the store is measured at 8 million records |
| Records or counts for the far dates | Each date has its records; or the far dates have counts with no records | Records. A count with no booking breaks L14, and no airline has such a date |
| When a flown date is retired | At its midnight; when its last flight is in; after a fixed grace | When its last flight is in |
| The recorded day | The 3 options above | The second |
| A world with no calendar | It stays, for the tests; or step 7 takes it out | Take it out, last |

## What this paper did not measure

- The first start of a world with N dates. The table gives the size,
  not the time. At 21,200 records a minute the 3.81 million records of
  14 dates take 3 hours. That rate is from before the new lookup keys
  of the store.
- The size of a record of a round trip, which has 2 dates and is
  counted here 1 time for each.
- The share of leisure and of business by carrier. The table uses 7 to
  3 for each.
- The whole world on a database at 2 dates.
- The time to retire a flown date. In the database it is the drop of 1
  partition, with no read of a record, and the rows of the default
  partition 1 by 1. In memory it is a read of each record of the book
  until the store has the index of step 3.
