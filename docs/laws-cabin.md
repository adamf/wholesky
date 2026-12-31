## The cabin

A cabin is the seats of 1 cabin of 1 flight on 1 day: the first cabin,
the business cabin, the main cabin. Each booking class sells from the
seats of its cabin. The carrier that flies the flight has the count of
the cabin: how many seats are booked, in which class, and how many the
carrier lets be booked. In the model the count is the inventory of the
carrier (`pkg/inventory` of jetway, 1 for each carrier).

This part is on paper. The machine in code (`internal/laws/cabin.go`)
and the doors of the simulator that ask it come after it, and the table
and the diagram are then made from the code.

### The figures of a cabin

| Figure | What it is |
| --- | --- |
| seats | The seats that the aircraft of the flight has in the cabin. |
| authorized level | The most bookings that the carrier lets the cabin hold: the seats, with the overbooking that revenue management allows. It can be under the seats. |
| bookings | The seats that are booked now: 1 for each coupon of the flight that is open, checked in or at the airport. |
| limit of a class | The most bookings that the class and each class under it can hold together: the authorized level less the seats that are protected for the classes above. The classes are nested: the highest class can sell each seat of the cabin. |
| block of a partner | Seats of the cabin that a partner carrier has to sell under its own flight number, when the 2 carriers agreed a block. The cabin counts a block as booked from the day of the agreement. |

What a class can sell now is the smaller of 2 numbers: the authorized
level less the bookings of the cabin, and the limit of the class less
the bookings of the class and of each class under it. The status that a
partner or a distribution system sees for a class (open with a count of
0 to 9, closed, wait list, on request) is a view of that number. It is
not a second rule: a sale is made when the count allows it, whatever
the status says. The stream "money" has the rule of the limit of a class
and of its status.

### The machine

Class: cabin. Machine: the seats of a cabin. A new thing is on sale.

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| on sale | sell | on sale | the flight has not left. the bookings of the cabin with the seats of the sale are not over the authorized level. the bookings of the class and of each class under it, with the seats of the sale, are not over the limit of the class. a partner that sells from its block does not sell more than its block | inventory control counts the seats that are available in each fare class and opens and closes a class for sale (en.wikipedia.org/wiki/Airline_reservations_system). seats are protected for the higher fares, and a lower fare is refused when only protected seats are left (en.wikipedia.org/wiki/Expected_marginal_seat_revenue). overbooking is sold on purpose, to a level (en.wikipedia.org/wiki/Overselling) |
| on sale | give back | on sale | the cabin has the seats booked that come back | the seat of a passenger who has another flight or the money back is for sale again: not read. The model: the count falls by the seats of the coupon |
| on sale | authorize | on sale | the new level is not under 0. a level under the bookings refuses each later sale and takes no seat from a passenger | inventory control has an interface to the yield management system in real time (en.wikipedia.org/wiki/Airline_reservations_system) |
| on sale | change the aircraft | on sale | the flight has an aircraft of another layout (the machine of the flight: a substitution). the seats are those of the new aircraft, and the authorized level is made again from them | not read. The model: bookings over the new level stay, the cabin is "downgauged", and the airport denies boarding or moves passengers |
| on sale | count again | on sale | no door sells from the cabin while the count is made, or each sale that is made in that time is in the new count. the new count is the seats of the coupons of the flight that are not at an end, in each book that sells the flight | not read: a real inventory is not counted again. The model counts again after the fill writes a day and after a restart |
| on sale | close | closed | the flight is out (the machine of the flight) | a flight that has left is not sold: not read |
| on sale | cancel | cancelled | the flight is cancelled (the machine of the flight) | not read. The model: no sale, and each seat is given back when its passenger has another flight or the money back |
| cancelled | give back | cancelled | the cabin has the seats booked that come back | as for a cabin on sale |
| cancelled | reinstate | on sale | the flight is reinstated (the machine of the flight). the bookings are those that are left | not read |
| closed | give back | closed | a passenger who was not on board gets the money back or another flight | not read |

```mermaid
stateDiagram-v2
    state "on sale" as s0
    state "closed" as s1
    state "cancelled" as s2
    [*] --> s0
    s0 --> s0: sell
    s0 --> s0: give back
    s0 --> s0: authorize
    s0 --> s0: change the aircraft
    s0 --> s0: count again
    s0 --> s1: close
    s0 --> s2: cancel
    s2 --> s2: give back
    s2 --> s0: reinstate
    s1 --> s1: give back
    s1 --> [*]
```

A sale that the count refuses is a refusal of the machine
(`laws.Refusal`), with the figures in its reason: the seats, the
authorized level, the bookings, the limit of the class and what was
asked. The seat, the distribution system and the partner get the same
answer.

### Invariants of a cabin (L14)

- L14a, 1 count: a cabin has 1 count, at the carrier that flies the
  flight. Each door asks that count and no door keeps a count of its
  own: the carrier's own channels, a distribution system, the fill that
  writes the bookings of a day, the desk that gives a passenger of a
  cancelled flight another flight, a group, an upgrade from the cabin
  behind, and a partner that sells the flight under its own number.
- L14b, the count allows each sale: the bookings of a cabin are not over
  the highest authorized level that the cabin had at a sale. A cabin
  with bookings over its seats and not over that level is overbooked,
  which the carrier meant. A cabin with bookings over that level is
  oversold, which is a fault. A cabin whose aircraft changed is neither:
  it is downgauged.
- L14c, a seat that 2 carriers sell is counted 1 time, at the flight
  that flies. With no block (a free flow) the partner asks the count of
  the carrier that flies for each sale, and has no count of its own.
  With a block the partner has a count of the seats of its block, the
  cabin counts the block 1 time as booked, and the 2 counts together are
  never over the seats that the cabin sold.
- L14d, the count is the books: the bookings of a cabin are the seats
  of the coupons of the flight that are not at an end (the machine of
  the coupon), in the books of each carrier that sells the flight. This
  is the other side of L13.
- L14e, nothing is made by a count: after the cabin is counted again,
  each sale that a door made before or while the count ran is in the
  count 1 time.

### What each move of a cabin does to things of other classes

| Move of a cabin | The coupon | The flight | The share |
| --- | --- | --- | --- |
| sell | A coupon of the leg is made, open | None | The money of the sale begins as a debt to the passenger |
| give back | The coupon is exchanged, refunded or void | None | The money goes back or goes with the passenger |
| authorize | None | None | None |
| change the aircraft | A passenger over the new seats is moved or denied at the airport: the coupon goes to irregular operations | The flight has another aircraft (its own machine made the move) | A denied passenger is owed compensation |
| count again | None: a count changes no coupon | None | None |
| close | No new coupon | The flight is out | None |
| cancel | Each coupon of the flight goes to irregular operations | The flight is cancelled | By the coupon's machine |
| reinstate | The coupons that are left are open again | The flight is scheduled again | None |

The moves of other machines that move a cabin: the flight's
substitution (change the aircraft), the flight's out (close), the
flight's cancel and reinstate, the coupon's exchange, refund and void
(give back), and the coupon's reaccommodation onto this flight (sell).

### The doors of the model today, and what each does with the count

This is what the code does on 31 December 2026, before the machine. A
door that does not ask the count is a fault of L14.

| Door | Where | Asks the count |
| --- | --- | --- |
| A booking through the carrier's own channel or a distribution system | `inventory.Decide` of jetway, from the carrier's gateway | Yes |
| The fill of a day's bookings | `internal/fill`, then `RebuildInventory` | No. The fill has targets of its own for each cabin, writes the records, and the inventory is then counted again from the book. A sale by a traveller while the fill writes is in no target: the owner's "cabins get oversold on the first day" |
| The count again | `host.RebuildInventory`: the count is set to 0 and each record of the book is counted | It is the count. A sale between the 0 and the read of its record is in neither: the owner's "a seat sold while inventories are recounted can be missing from the count" |
| A partner under its own flight number | The partner's own inventory has the whole cabin of the flight under the partner's number, and the carrier that flies has the cabin again | No: 2 counts of 1 cabin. `/invariants.json` reads both: the owner's "wrongly flags codeshares as oversolds" |
| A passenger who is given another flight | `internal/host/reaccom.go` (the stream "irops") | To be read |
| A group, an upgrade, a go-show at the airport | `internal/sim/groups.go`, `internal/host` | To be read |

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
