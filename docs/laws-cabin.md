## The cabin

A cabin is the seats of 1 cabin of 1 flight on 1 day: the first cabin,
the business cabin, the main cabin. Each booking class sells from the
seats of its cabin. The carrier that flies the flight has the count of
the cabin: how many seats are sold, in which class, and how many the
carrier lets be sold. In the model the count is the inventory of the
carrier (`pkg/inventory` of jetway, 1 for each carrier).

The rule of the count is jetway's. Its inventory confirms no request
while the cabin is at its authorised capacity or over it, whatever the
status of the class (jetway v0.1.142). The simulator adds no second
rule. Where the inventory refuses, the simulator passes the refusal on.
The machine in code (`internal/laws/cabin.go`) says what the inventory
holds, and law L14 in `/invariants.json` reads the counts and the books
and names each cabin that breaks it.

### The figures of a cabin

| Figure | What it is |
| --- | --- |
| seats | The seats that the aircraft of the flight has in the cabin. |
| authorised capacity | The most seats that the carrier lets the cabin sell now: the seats, with the overbooking that revenue management allows. It can be under the seats. |
| most authorised | The highest authorised capacity that the cabin had in the day. A cabin sold to that capacity broke no law when the capacity came down after. |
| sold | The seats that the count has as sold now. |
| in the books | The seats of the cabin that confirmed segments of the carrier's book hold (HK, KK, KL, TK). A segment on the waitlist holds no seat. |
| second count | Seats that another inventory counts for the same cabin, under a partner's flight number. The law allows none. |

What a class can sell now is the smaller of 2 numbers: the authorised
capacity less the seats that are sold in the cabin, and the limit of the
class less the seats that are sold in the class and in each class under
it. The status that a partner or a distribution system sees for a class
is a view of that number. It is not a second rule. The stream "money"
has the rule of the limit of a class and of its status
([laws-money.md](laws-money.md)).

A seat reads the figures of 1 departure: the tool `rm_flight` and the
page of revenue management have, for each cabin, the seats, the
authorised capacity (`limit`), the bookings (`sold`), the state of the
machine (`state`), the most that the cabin was authorised to hold when
it sold (`most`), and the seats that the bookings of the carrier's book
hold (`in_books`).

### The machine

<!-- machine: cabin / the seats of a cabin -->

Class: cabin. Machine: the seats of a cabin. A new thing is loading.

![The state machine of the seats of a cabin, as a diagram. Each of its 4 states is a row: loading; on sale; closed; cancelled. Each of its 17 moves is a mark from the row of the state before to the row of the state after. A new thing is loading.](laws/the-seats-of-a-cabin.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| loading | open | on sale | None | the count has the seats of each booking of the flight that the books hold | a real inventory is not counted again from its bookings while it sells: not read. The model writes the book of a day at its start, and no request is confirmed until the count has the book |
| on sale | sell | on sale | None | the seats that are sold, with the seats of the request, are not over the authorised capacity of the cabin. the class is open: by its ladder, or by an analyst's forced status that confirms. A forced status opens the class to the capacity of its cabin and not past it. the request is for the flight that flies: a partner's number is a door to that flight's count, and has no count of its own | inventory control counts the seats that are available in each fare class and opens and closes a class for sale, and overbooking is sold on purpose, to a level (en.wikipedia.org/wiki/Airline_reservations_system, en.wikipedia.org/wiki/Overselling). Seats are protected for the higher fares (en.wikipedia.org/wiki/Expected_marginal_seat_revenue). A partner that sells the flight under its own number asks the inventory of the carrier that flies, by message, for each sale: a free flow (en.wikipedia.org/wiki/Codeshare_agreement) |
| on sale | give back | on sale | None | the cabin has the seats sold that come back | the seat of a passenger who has another flight or the money back is for sale again: not read. The model: the count falls by the seats of the coupon |
| on sale | authorize | on sale | capacity | the new capacity is not under 0. the count is not over the seats of the cabin and a fifth of them | inventory control has an interface to the yield management system in real time (en.wikipedia.org/wiki/Airline_reservations_system). A level under the seats that are sold refuses each later request and takes no seat from a passenger. overbooking is sold to set off the passengers who do not come (en.wikipedia.org/wiki/Overselling). How far over its seats a carrier sells is its policy: not read. The fifth is the model's figure |
| on sale | hold a class | on sale | authorize | the class is on the ladder of the flight. the count is 0 or more. the count is not over the seats of the cabin and a fifth of them | overbooking is sold to set off the passengers who do not come (en.wikipedia.org/wiki/Overselling). How far over its seats a carrier sells is its policy: not read. The fifth is the model's figure |
| on sale | force a class | on sale | class | the class is on the ladder of the flight. the status is a reply code or a holding code, or none: the inventory refuses another word. a status that confirms opens the class to the authorised capacity of its cabin and not past it | inventory control opens and closes a class for sale (en.wikipedia.org/wiki/Airline_reservations_system). The inventory of jetway holds the rule of a forced status |
| on sale | move the divider | on sale | divider | the aircraft has a movable divider, and the row is one that its layout allows and not the row of now. the seats that are sold in front of the divider are not over the seats of the rows in front: 4 of a row of 6. the seats that are sold behind the divider are not over the seats behind it, and a hold of a cabin is not over the most that the cabin then has | European carriers have "a curtain to separate business from economy class, based on demand" (en.wikipedia.org/wiki/Business_class), and "the middle seat of the standard Airbus configured cabin is left free" (en.wikipedia.org/wiki/British_Airways). How late a carrier moves it, and what it tells the airport: not read. The model: the 2 cabins change in 1 step, and the bookings stay |
| on sale | lift the holds | on sale | lift | none: each hold and each forced status of the flight goes, and the optimiser has the cabins again | inventory control has an interface to the yield management system in real time (en.wikipedia.org/wiki/Airline_reservations_system). A level under the seats that are sold refuses each later request and takes no seat from a passenger |
| on sale | change the aircraft | on sale | None | the flight has an aircraft of another layout (the machine of the flight) | what an inventory does when the aircraft changes: not read. The model: the seats are those of the new aircraft, the bookings stay, and the airport denies boarding or moves passengers |
| on sale | load again | loading | None | the day of the carrier ended, or the world started again: the book is written again | a real inventory is not counted again from its bookings while it sells: not read. The model writes the book of a day at its start, and no request is confirmed until the count has the book |
| on sale | close | closed | None | the flight is out (the machine of the flight) | a flight that has left or is cancelled is not sold: not read |
| on sale | cancel | cancelled | None | the flight is cancelled (the machine of the flight) | a flight that has left or is cancelled is not sold: not read |
| cancelled | give back | cancelled | None | the cabin has the seats sold that come back | the seat of a passenger who has another flight or the money back is for sale again: not read. The model: the count falls by the seats of the coupon |
| cancelled | reinstate | on sale | None | the flight is reinstated (the machine of the flight) | a flight that has left or is cancelled is not sold: not read |
| cancelled | load again | loading | None | the day of the carrier ended | a real inventory is not counted again from its bookings while it sells: not read. The model writes the book of a day at its start, and no request is confirmed until the count has the book |
| closed | give back | closed | None | a passenger who was not on board has the money back or another flight | the seat of a passenger who has another flight or the money back is for sale again: not read. The model: the count falls by the seats of the coupon |
| closed | load again | loading | None | the day of the carrier ended | a real inventory is not counted again from its bookings while it sells: not read. The model writes the book of a day at its start, and no request is confirmed until the count has the book |

<!-- end of the machine -->

`laws.CabinCount` is 1 cabin with its figures and its state. Its
function `Sell` gives the move, or the refusal of the machine with the
figures in its reason: the seats, the authorised capacity, the seats
that are sold and the seats that were asked for. Its function `Breaks`
gives the breaches of law L14.

### A cabin over its seats

An airline sells over its seats on purpose. The law is on the move, not
on the state: no sale is confirmed over the authorised capacity. Revenue
management can then put the capacity under the count, and a smaller
aircraft can put the seats under the count. The cabin is then oversold
and is shown as oversold, and no desk has broken a law. The report of
the invariants holds a cabin against the highest capacity that it had,
and does not hold a cabin whose aircraft changed.

A sale that a member of staff forces over the capacity is a real move of
its own: a passenger who must ride. That move has a name and a count of
its own in a real inventory. jetway has no such move, and the simulator
adds none: the lever `class` with a status that confirms opens the class
to the capacity of its cabin and not past it.

### The moves of revenue management

A seat of revenue management asks 4 moves of the cabins of a flight,
each by 1 lever. Each answers with the move, or with the refusal of the
machine.

| Lever | Move | What it sets |
| --- | --- | --- |
| `capacity` | authorize | The authorised capacity of a cabin. The optimiser makes the same move. |
| `authorize` | hold a class | The most bookings that a class and the classes under it hold. |
| `class` | force a class | The status that a class gives each request, or none: the class is back on its ladder. |
| `lift` | lift the holds | Nothing is held and no status is forced: the optimiser has the cabins again. |

The cabins of a flight take these moves while they are on sale. A
flight that is cancelled, a flight that has left and a carrier whose
book is being written refuse each of them, with the state of the flight
in the reason. So a flight that is put back has its cabins as they were
when it was cancelled. A class that the seat closed is closed again: the
carrier remembers the status that the seat forced, because a
cancellation closes each class of the flight.

The most that a cabin, or a class of it, is authorised to hold is the
seats of the cabin and a fifth of them: 216 for a cabin of 180 seats. A
carrier sells over its seats on purpose, and how far over is its policy.
The fifth is the model's figure (`laws.CabinMost`), and no source was
read for it.

### The divider

A short-haul aircraft of a network carrier of Europe has 1 kind of seat
in each row. Business is the rows in front of a divider, with the middle
seat of each side left free: 4 seats of a row of 6 are sold. "European
carriers generally offer a business class consisting of similar seating
to economy class", with "a curtain to separate business from economy
class, based on demand" (en.wikipedia.org/wiki/Business_class). "The
middle seat of the standard Airbus configured cabin is left free"
(en.wikipedia.org/wiki/British_Airways). How late a carrier moves the
divider, and what it tells the airport, was not read: those parts are
the model's.

The lever `divider` (flight, board, row) is the move "move the divider"
of the machine. British Airways' Airbus A319 has 143 seats with no row
in front. The sale starts with the divider behind row 2: 8 seats of
business and 143 - 12 = 131 of the main cabin. Behind row 4 the cabins
have 16 and 119 seats. The layout allows 0 to 10 rows.

- The 2 cabins change in 1 step, under the doors: no request is decided
  between the 2 changes. The bookings stay, so the count of each cabin
  after the move is the count before it.
- The machine refuses an aircraft with no divider, a row outside the
  layout, and the row of now. It refuses a row that leaves a cabin with
  more seats sold than it has: with 8 seats of business sold, 1 row has
  4 seats at the most.
- The move is for the day of the flight. An aircraft that is substituted
  has the cabins of its own type.
- The airport has the same cabins. The departure control has 1 layout
  for each type, so each place of a divider is a type of its fleet, as
  "319/4", and a flight takes the type of its divider.
- The optimiser sets the limits of the 2 cabins again from their new
  seats, where no hold stands.

The autopilot does not move the divider. A flight keeps the row that its
sale started with until a seat moves it.

### Invariants of a cabin (L14)

- 1 count. A cabin has 1 count, at the carrier that flies the flight.
  A partner that sells the flight under its own number has no count of
  the cabin. A count of seats under the partner's number is a breach.
- The count allowed each sale. The seats that are sold are not over the
  highest capacity that the cabin was authorised to hold. A cabin whose
  aircraft changed is not held against this.
- The count is the books. The confirmed seats of the cabin in the book
  of the carrier that flies are not over the count. The check reads the
  count before the books and after them, so a seat that was sold or
  given back in that time is no breach. The other side, a seat of the
  count with no booking, is law L13.

A cabin whose book is being written, whose flight has left, or whose
flight is cancelled is not held against its book. The pass that forgets
flown records takes the bookings of a flight that has left.

A cabin is of 1 date of the wire. The inventory has a count for each
date of a flight, and the law holds the books of a date against the
count of that date. A breach of a cabin of another date than the one
that the carrier flies names the date: "A59 of 08FEB from AJA, cabin
Y". The flight of a later date has not left and is not cancelled: the
plan of the day is about the date that the carrier flies.

### The book at the end of a day

The world flies 1 date of the wire again and again. With the calendar,
each date of the wire is the day after at a turn: the cabin of a date
is the cabin of another day of the week, with the seats of that day. A
place that stayed in the book would be a place on a flight of another
day, and on a day on which the flight is off the cabin would have
bookings and no seat.

So the book of a day goes whole at its end, and the count with it, in
a world that writes its books again and in a world with the calendar
(`booksGo` in `internal/sim/opday.go`). The turn of the UTC day and the
turn of a carrier's own day ask that 1 function, and they have 1
order: the day is closed into the books, the doors close, the book goes
and the counts are made again, and then the world is in the new day.
No reading has a cabin with the bookings of 1 day and the seats of the
next. A world with no fill and no calendar keeps a record for 1 day
more: no cabin loses its seats there. Step 4 of [the calendar](the-calendar.md) takes the rule away:
a date of the wire is then 1 day for good.

### 1 count for a flight that 2 carriers sell

The sale of a partner's flight is a free flow: the carrier that sells
has no seats of its own and asks the carrier that flies for each seat.

1. The carrier that sells gets a request for its own flight number. Its
   inventory is not asked. When the inventory of the carrier that flies
   is on the same machine, the seller reads the room of the class there
   and refuses a request that is over it. That read is a view and holds
   no seat.
2. The seller confirms the request and asks the carrier that flies for
   the seat, by message, as before.
3. The inventory of the carrier that flies decides. Its count has the
   seat, and its book has a record of its own.
4. When that carrier does not confirm, the seller cancels the leg that
   it sold: the passenger has no seat on the flight.

The count of the seller is made from its book without the legs that a
partner flies. A seat of such a leg is given back in the inventory of
the carrier that flies, when that carrier is told.

The availability that the seller sends for its own number is the room
of the partner's count, class by class, when that count is in view.
With no view the seller shows what its own inventory says, which is the
whole cabin.

### The books and the count of a day

The book of a carrier's day is written at the start of the world, at
midnight UTC, or at the start of the carrier's own day in a world by the
local clock. The count is then made again from the book. The cabins of
the carrier are `loading` for that time: each request is answered as
unable (UC), and a partner that sells a flight of the carrier refuses
too. The cabins are on sale when the count has the book.

The count is made with the doors of the carrier held: no request is
decided between the read of the book and the last seat that is counted.
A count that is made while the carrier sells reads the book until 2
reads agree, because a record is written a moment after its decision.

### What each move of a cabin does to things of other classes

| Move of a cabin | The coupon | The flight | The share |
| --- | --- | --- | --- |
| open | None | None | None |
| sell | A coupon of the leg is made, open | None | The money of the sale begins as a debt to the passenger |
| give back | The coupon is exchanged, refunded or void | None | The money goes back or goes with the passenger |
| authorize | None | None | None |
| change the aircraft | A passenger over the new seats is moved or denied at the airport: the coupon goes to irregular operations | The flight has another aircraft (its own machine made the move) | A passenger who is denied gets compensation |
| load again | None: a count changes no coupon | None | None |
| close | No new coupon | The flight is out | None |
| cancel | Each coupon of the flight goes to irregular operations | The flight is cancelled | By the coupon's machine |
| reinstate | The coupons that are left are open again | The flight is scheduled again | None |

The moves of other machines that move a cabin: the flight's substitution
(change the aircraft), the flight's out (close), the flight's cancel and
reinstate, the coupon's exchange, refund and void (give back), and the
coupon's reaccommodation onto this flight (sell).

### The doors of the model, and what each does with the count

| Door | Where | Asks the count |
| --- | --- | --- |
| A booking through the carrier's own channel or a distribution system | `inventory.Decide` of jetway, from the carrier's gateway (`host.codeshareResponder`) | Yes. Not while the book is written: the answer is UC |
| A partner under its own flight number | `host.codeshareResponder`, then a message to the carrier that flies | Yes: the count of the carrier that flies, and no count of its own |
| A group | `internal/sim/groups.go`, by the same request as a booking | Yes. The groups of the first day ask after the count has the books |
| The lever `class` | `internal/sim/airline.go`, `host.ForceClass`, `inventory.SetOverride` | The inventory holds a class that is forced open to the capacity of its cabin, and refuses a word that is no status. The lever gives that refusal |
| The levers `capacity`, `authorize` and `lift` | `internal/sim/revdesk.go`, `host.HoldCabin`, `HoldClass`, `LiftHolds` | They set what the count allows, and sell nothing. None is over the seats and a fifth of them |
| The fill of a day's bookings | `internal/fill`, then `host.RebuildInventory` | No. The fill has targets of its own for each cabin and writes the records. No request is confirmed while it writes, and the count is then made from the book |
| A passenger who is given another flight | `internal/host/reaccom.go` (the stream "irops") | Not read for this part |
| An upgrade, a go-show at the airport | `internal/host` | Not read for this part |

### What is not done

- The party that made a booking is not told when the seller cancels a
  leg that the partner refused. jetway has no message from a carrier to
  an agent for a seat that the carrier takes back, so the agent's copy
  keeps the segment as confirmed. With the view of the partner's count
  this needs 2 requests for the last seats at the same moment.
- A seller with no view of the partner's count confirms each request and
  cancels the leg when the partner refuses, and it shows the whole cabin
  as its availability. A seller on another machine has no view.
- Law L14 does not see a seat in a seller's book that the partner has
  not answered. The seller looks for the answer for 16 seconds.
- A block of seats that a partner buys is not in the model. The paper of
  31 December 2026 had it as a figure of the cabin.
- The fill does not ask the count for each booking that it writes.

### Sources

Read on 31 December 2026:
[Airline reservations system](https://en.wikipedia.org/wiki/Airline_reservations_system)
(the inventory of a flight is its seats by class; inventory control
opens and closes a class; overbooking is common; the yield management
system sets the levels in real time; a partner can have access to the
last seat in real time),
[Expected marginal seat revenue](https://en.wikipedia.org/wiki/Expected_marginal_seat_revenue)
(seats are protected for the higher fares by Littlewood's rule, class
by class),
[Overselling](https://en.wikipedia.org/wiki/Overselling) (overbooking
is sold to set off the passengers who do not come, and the airport asks
for volunteers and then denies boarding), and
[Codeshare agreement](https://en.wikipedia.org/wiki/Codeshare_agreement)
(block space: the marketing carrier buys a fixed number of seats, which
are kept away from the inventory of the carrier that flies, and decides
the classes itself; free flow: the 2 systems send messages in real time,
no seat is locked to a carrier; capped free flow: a free flow with a
most for each marketing carrier. That part of the page has no source of
its own).

Not read: the codes of the availability status messages and the count
of 0 to 9; a hard block and a soft block by those names; what a real
inventory does when an aircraft changes; the rule by which a seat that
is given back is for sale again.
