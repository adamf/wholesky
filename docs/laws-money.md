# The share: the part of the stream "money" of the laws

This file is the part of [laws.md](laws.md) under "The share", on paper
and before the code. It has the money of a coupon, the pool of a joint
venture, the fare of a kind of passenger, and the rule of a class's
status as text for the stream that has the cabin. The sources are in
[research/shared-money.md](research/shared-money.md), and a section of
that note is named as "research 3". The tables here are written by
hand. When `share.go` and `fare.go` are in `internal/laws`, the tables
and the diagrams between the marks are made from the code.

## The share

A share is a sum of money that 2 or more parties have a part of. The
sum of the world is the money of 1 coupon: what 1 passenger paid for 1
leg. Each other sum is made of it: the bill between 2 carriers is of
coupons, the pool of a joint venture is of coupons, and the commission
of an agency is of coupons. So the class has 1 machine for the money of
a coupon and 1 for a pool, and 1 table that says which party has which
line after each move.

The parties of a coupon:

| Party | What it is |
| --- | --- |
| the passenger | pays the fare, the carrier's fees and the taxes |
| the carrier that issued the ticket | holds the money as a debt to the passenger until the coupon is flown; makes each refund |
| the carrier that flew | the carrier whose aircraft and crew flew the leg, whatever number the leg was sold under |
| the agency | sold the ticket; has a commission from the carrier, an incentive from the distribution system and a fee from the traveller |
| the distribution system | has a booking fee from the carrier that issued the ticket |
| the governments and the airports | have the taxes, which the carrier that issued the ticket holds for them |
| a partner of a joint venture | has a part of the pool of the venture's routes |

A codeshare has 3 forms, by the names of the page that the stream of
the cabin read: free flow, capped free flow and block space
(`laws.CodeshareForm`). The world sells free flow: the carrier that
flies has each seat, and the money of a coupon is by the charge r. A
block is not built. The carrier that sells then pays for a fixed number
of seats, sold or not, and the lines of its coupons are another table.

### The money of a coupon

<!-- machine: share / the money of a coupon -->

Class: share. Machine: the money of a coupon. A new thing is priced.

![The state machine of the money of a coupon, as a diagram. Each of its 7 states is a row: priced; held; earned; unflown; refunded; exchanged; kept. Each of its 8 moves is a mark from the row of the state before to the row of the state after. A new thing is priced. No move leaves: earned; refunded; exchanged; kept.](laws/the-money-of-a-coupon.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| priced | sell | held | None | the fare is the fare of the passenger's kind. the cabin's count gave the seat. 1 carrier issues the ticket. the leg is named by the carrier and the number that fly it | 14 CFR part 241, section 6, account 2160 (a): the value of unused transportation sold |
| held | earn | earned | None | the passenger was on board of a flight that left. the flight that flew is named | 14 CFR part 241, section 6, account 2160 (b); the carriers' statements of revenue |
| held | no show | unflown | None | the flight left. the coupon was not lifted | the agency pages of Air Canada and of Qantas on a passenger who did not come, read as search excerpts |
| held | refund | refunded | None | the coupon is open or under airport control. the carrier that issued the ticket makes the refund. the fare's rule gives the money back, or the law does | Travelport's table of coupon statuses; Virgin Atlantic, conditions of carriage, article 10.4 (c) |
| held | exchange | exchanged | reaccommodate | the coupon is open or under airport control. a new coupon takes the value | Travelport, EXCH: the value was used as payment for a new transaction |
| unflown | keep | kept | None | the fare's rule gives no money back after the flight left | Air Canada's page for agencies; Delta's words on breakage, read as search excerpts |
| unflown | refund | refunded | None | the fare's rule gives the money back after the flight left, less its fee. the carrier that issued the ticket makes the refund | Qantas's page for agencies, read as a search excerpt; Virgin Atlantic, article 10.4 (c) |
| unflown | exchange | exchanged | reaccommodate | the fare's rule lets the value pay for a new ticket, less its fee | Qantas's page for agencies, read as a search excerpt |

<!-- end of the machine -->

Earned, kept, refunded and exchanged are ends. The state held is the
debt that 14 CFR part 241 names the air traffic liability: the carrier
that issued the ticket has the money, and no carrier has revenue. The
state unflown is the model's name. The flight left without the
passenger, the money is still the debt, and the rule of the fare says
what it becomes.

A passenger whom a carrier moves to another flight for its own cause
has no state of its own here. The coupon of the first flight is
exchanged, with no fee and no difference of fare, and the new coupon is
held. When a flight of the new coupon leaves with the passenger, the
new coupon is earned by the carrier that flew it. That is the rule of
the involuntary reroute (research 6): the carrier that flies bills the
carrier that moved the passenger. The first carrier did not fly the
first coupon and earns nothing from it.

Not built: a void, and a ticket whose validity ends with no flight. The
world sells and flies in 1 day.

#### What each move does to things of other classes

| Move | The other machine | What happens there | Who calls whom |
| --- | --- | --- | --- |
| sell | the cabin (stream day) | the count of the cabin and of the class gives 1 seat, or no seat for an infant on a lap | the sale asks the cabin first, and then makes this move |
| sell | the coupon (stream irops) | a new coupon is open | the ticketing makes the 2 moves together |
| earn | the coupon | lifted to flown | the coupon's move fly calls `laws.MoneyMoves` with the event earn |
| earn | the flight (stream laws) | the flight is out | the flight's move to out makes the coupons fly |
| no show | the coupon | open to suspended, when the fare's rule keeps the money; open to refunded or exchanged when the rule gives it back | the code of a flight that is out calls `laws.NoShow` for each coupon that was not lifted. The answer says keep, refund or exchange, and the coupon's move follows the answer |
| refund | the coupon | open or airport control to refunded | the coupon's move refund calls `laws.MoneyMoves` with the event refund |
| refund | the cabin | the seat goes back when the flight has not left | the refund tells the cabin |
| exchange | the coupon | the first coupon is exchanged, and a new coupon is open | the coupon's move exchange calls `laws.MoneyMoves` with the event exchange, and then with the event sell for the new coupon |
| exchange | the cabin | the first flight's cabin has the seat back, and the new flight's cabin gives 1 | the exchange tells the 2 cabins |
| keep | none | | |

The name of the event for a passenger who did not come is `no show`
(`laws.MoneyNoShow`), and the function that reads the rule of the fare
is `laws.NoShow`. The type of the money of a coupon is `laws.Money`:
the name `Coupon` is the machine of the stream "irops".

#### The lines of each move

1 function, `laws.MoneyMoves`, gives the lines of a move: for each
party, the account and the amount. Each ledger of the world writes
those lines and no other. The letters: V is the value of the coupon,
which is its part of the fare of the passenger's kind. F is the fee of
the carrier that issued the ticket on this coupon. T is the taxes. r is
the charge that the 2 carriers have agreed for a coupon that one sells
and the other flies. p is the fee of the fare's rule for a refund or a
change. K is the agency's commission, S the booking fee of the
distribution system, N the part of S that the system gives the agency,
and P the cost of the payment.

| Move | The carrier that issued the ticket | The carrier that flew | The agency | Others |
| --- | --- | --- | --- | --- |
| sell | debt + V + F; taxes held + T; cost of sale + K + S + P | nothing | commission + K; incentive + N; its fee from the traveller | the passenger pays V + F + T; the system has S − N |
| earn, 1 carrier | debt − V − F; revenue + V + F | is the same carrier | nothing | |
| earn, another carrier flew | debt − V − F; revenue + rV + F; owes the carrier that flew V − rV | revenue + V − rV, and a bill of that amount | nothing | on a route of a joint venture of the 2 carriers r is 0, and V is in the pool |
| no show | nothing: the debt stays | nothing | nothing | |
| keep | debt − V − F; revenue + V + F | nothing | nothing | a tax that can be refunded stays owed |
| refund | debt − V − F; revenue + p; cost of sale − K for the part that is refunded | nothing | commission − K | the passenger has V + F − p and the taxes; the booking fee and the incentive stay |
| exchange | debt − V − F on this coupon; debt + V + F on the new coupon; revenue + p | nothing | nothing | the passenger pays the difference of the 2 fares |

The limits of the table, with what was read:

- r is 9 % by the multilateral default, 5 % or 7 % in a special
  agreement, and 0 % in a joint venture. A vendor's glossary gives the
  figures, and no IATA text was read (research 3). The model has a
  table by the tie between the 2 carriers (`internal/partners`).
- V of a coupon of a through fare is by the prorate factors of the
  multilateral agreement. The factors are not read. The model divides
  by distance.
- A refund or an exchange for the carrier's own cause has p of 0, and
  the commission stays with the agency. Delta's policy says so for an
  involuntary reroute on another carrier and for a flight that was
  cancelled for maintenance (research 7). The model takes that as the
  rule of each carrier.
- The cost of the payment at a refund is not read. The model takes it
  back. The agency's fee to the traveller at a refund is not read. The
  model gives it back.
- The value of the new coupon of a passenger whom a carrier moved is,
  by the Revenue Accounting Manual, from 2 prorations (research 6, not
  read in this session). The model gives the new coupon the value of
  the first coupon.

#### Invariants of the money of a coupon

- S1, the parts add up. In each state, the debt, the revenue of each
  carrier and what went back to the passenger add up to V + F. No
  money is made between 2 books, and none is lost.
- S2, revenue is earned by flying. A carrier has revenue from a coupon
  only when the money is earned or kept. Earned: the carrier that flew
  has V − rV, and the carrier that issued the ticket has rV + F. Kept:
  the carrier that issued the ticket has V + F. A fee p of a refund or
  of an exchange is the only revenue of the other ends.
- S3, a carrier that did not fly has no part. A carrier that was to fly
  the coupon and did not has 0 from it: its flight was cancelled, the
  passenger was moved, or the passenger did not come.
- S4, a flight has 1 name. The leg of each line is the flight that flew:
  the carrier and the number that fly. The same coupon sold under a
  marketing number gives the same lines on the same leg.
- S5, a move is made 1 time. The same event a second time is refused,
  and no line changes: a message that comes 2 times, a flight that is
  cancelled 2 times, a refund that is asked 2 times.
- S6, a bill is of an earned coupon. The bills of carrier B to carrier A
  are the sum of V − rV of the earned coupons that A issued and B flew.
  A coupon in another state is in no bill.
- S7, the agency. The commission that an agency has is the sum of K of
  the coupons that it sold, less K of each coupon that was refunded for
  the passenger's own cause.
- S8, the kind. V is the fare of the passenger's kind by the tariff, in
  each book that has the sale: the count of the advance sales, the
  ledger, the settlement and the report.

### The pool of a joint venture

<!-- machine: share / the pool of a joint venture -->

Class: share. Machine: the pool of a joint venture. A new thing is open.

![The state machine of the pool of a joint venture, as a diagram. Each of its 3 states is a row: open; divided; settled. Each of its 2 moves is a mark from the row of the state before to the row of the state after. A new thing is open. No move leaves: settled.](laws/the-pool-of-a-joint-venture.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| open | divide | divided | None | the period ended. 2 or more partners flew seats on the venture's routes. the parts are those of the venture's agreement | the pooling: Navan's glossary and DWU Consulting. The division by the capacity that was flown: the model. No page gives the formula of a venture |
| divided | settle | settled | None | the payments between the partners add up to 0 | Navan's glossary: the difference is equalized according to a pre-negotiated formula |

<!-- end of the machine -->

The period of the model is 1 day. A pool has the value V of each
earned coupon of a flight on the venture's routes, whoever of the
partners issued the ticket and whoever of them flew. The move divide
moves no thing of another class. It reads the state of each flight: a
flight that is out, off, on, in or diverted flew its seats, and a
flight that is scheduled, uncovered or cancelled flew none.

Invariants of a pool:

- P1: the parts of the partners add up to the pool, to the cent.
- P2: the payments add up to 0. A payment is a partner's part less
  what it earned itself on the routes.
- P3: a partner that flew no seat on the routes in the period has no
  part, and its own earned coupons are not in the pool. A flight that
  was cancelled adds no seat to its carrier's part.
- P4: a coupon is in a pool only when its money is earned. The coupon
  of a passenger whom a partner moved to another partner's flight is in
  the pool 1 time, as the new coupon, when that flight has left.

The rule of the division is 1 function with a name, the venture's
agreement (`laws.Agreement`). The world has 1 agreement, "by the
capacity that was flown" (`laws.ByCapacityFlown`), and each venture
has it (`internal/sim/ventures.go`, `agreementOf`). Another rule is
another agreement, and no other code changes.

What is not read: the formula of any venture, whether a venture counts
the capacity that was planned or that was flown, and what a venture
does with a flight that a partner cancels. The division by the seats
that were flown is the model's estimate, and it has no real name.

### The fare of a kind of passenger

A passenger is of 1 kind on the day of a leg: an adult, a child of 2 to
11 years in a seat, an infant under 2 years on a lap with no seat, or
an infant in a seat. The fare of a kind is a fact of the fare's own
rule, which is category 19 of the rules that the carriers file
(research 9). `fare.go` has 1 function, `laws.FareOf`, that gives the
fare of a kind from the adult's fare and the rule of the tariff. Each
place of the simulator that prices or counts a sale asks it.

A seat reads the rule of a departure: the tool `rm_flight` has it under
`kinds`, as shares of the adult's fare, and the page of revenue
management says it in 1 line for the departure.

| Kind | Seat | What was read (research 9) | The model's tariff today |
| --- | --- | --- | --- |
| adult | 1 | the fare as filed | 1 |
| child, 2 to 11 | 1 | "75% of the adult fare" on many international fares; a carrier can give it in 1 cabin and not in another; no discount was read for a flight inside the United States | 0.75 on each fare of the world |
| infant on a lap | 0 | 10 % of the adult's fare on many international fares, or only the taxes; nothing inside the United States | 0.10 on each fare of the world |
| infant in a seat | 1 | not read. The model gives the child's fare | not made |

`laws.KindRuleOf` has the table by the kind of market. International:
a child at 0.75 and an infant on a lap at 0.10, which was read. Inside
the United States: an infant on a lap at 0, which was read, and a child
at the adult's fare, which is recalled: no page that was read says it
in so many words. The advance sales ask it when they count a sale and
when they price its record (`internal/fill/fill.go`). The tariff of
jetway
(`fare.Discount`) still has 1 table: the world prices a child inside
the United States as an adult, and does not ask the engine for an
infant on a lap there.

Invariants of a fare:

- F1: the value V of a coupon is `laws.FareOf` of the passenger's kind,
  in each place that prices: the advance sales, the shop of the day,
  the exchange, the refund and the report.
- F2: 1 sale has 1 sum in each book. The fares that the advance sales
  count for a party are the fares of its record.
- F3: an infant on a lap takes no seat, and is a passenger and not a
  seat in each count.
- F4: a party has no more infants on laps than adults. The rule is
  recalled, and it was not read.

The kind of a passenger changes at a birthday: "the free ticket ends the
day they turn 2". The world has no birthdays, so the kind has no move in
the model. The core has no form for a class with a table and no moves.
This is a question to the coordinator in 1 line: whether `fare.go`
registers a machine of the kind with the 2 moves of age, which the
world does not make, or stays a table with its invariants.

## The cabin: what a class may sell, as text for the stream "day"

The stream "day" has the machine of a cabin. This is the rule of the
status of a class, with its source (research 10).

1. What a class may sell is a number. For a class c of a cabin it is the
   least of 2 figures, and not less than 0. The first is the cabin's
   authorised level less the bookings of the cabin. The second is, for c
   and for each class above c, the authorised level of that class less
   the bookings of that class and of each class below it. Source: the
   nested booking limits of revenue management, where "every fare class
   has access to all of the inventory available to lower fare classes".
2. The status of a class is a view of that number. Open with a count
   when the number is over 0. Closed when it is 0 and the cabin has
   seats. Waitlist when the cabin is full and the waitlist has room. The
   availability message that other systems read is made from it.
3. A sale of s seats is made only when s is not more than the number,
   whoever sells: the carrier's own channels, a distribution system, the
   advance sales, a partner under its own flight number. A status does
   not make a sale.
4. A desk can take a class off sale (closed), and can take its hand off
   again (open, which is "back to the ladder"). Closed refuses each
   sale. Open gives the class back to the number. No status adds to the
   number: a desk that wants a class to sell more gives it a higher
   authorised level, and the cabin's level still holds.
5. A word that is not a status is refused by the lever.

Where the code does another thing today:

- `internal/sim/airline.go`, the lever `class`: each word but C and
  CLOSED goes to the inventory as it is, and "open" becomes the forced
  answer OPEN. The stream "tools" has the change of the lever in its
  own patch: the lever takes C, closed or empty, and a class of the
  flight's ladder. This stream made no change there.
- `jetway/pkg/inventory/inventory.go`, `Decide`: a class with a forced
  answer gives that answer to each request and counts the seats with no
  look at the cabin's level. The answer KK sells past the level. An
  answer that is not a code of a holding is given back, and no seat is
  counted. `Availability` shows a forced class as open with no count.
  The change in jetway is the coordinator's, and the test and the lines
  come with the code of this stream.
- Not read: a page of an inventory system on a forced status.

The 2 streams meet at 1 function: the sale asks the cabin for s seats
of a class and has yes with the count, or the refusal with the 2
figures. The stream "money" then makes the move sell.

## Where the code writes a share today

Each place below writes a line of the money of a coupon by its own
rule. After the code of this round, each makes its move through
`laws.MoneyMoves`.

| Place | What it writes | The move that it is |
| --- | --- | --- |
| `internal/revenue/ledger.go`, `record` | the leg's total and seats; `Flown`, `Kept`, `Paid`, `Fees`, `Taxes` and the cost of the sale; the agency's lines | sell, and today also earn, at the moment of the sale |
| `internal/revenue/ledger.go`, `Reverse` | takes a record's lines out, and keeps the booking fee and the incentive | refund |
| `internal/revenue/ledger.go`, `Keep` | the fares of bookings that were cancelled before the day and are not refunded | keep |
| `internal/revenue/ledger.go`, `Award`, `Fill`, `Replace` | amounts with no record | sell with no coupon: these stay outside the machine and are named |
| `internal/sim/sim.go`, the 2 taps of the records and the load of the advance sales | call `Record`, `Load` and `Reverse` | sell and refund |
| `internal/sim/airline.go`, `scoreAt` | a leg's total as revenue when the flight leaves or is cancelled; the seller's charges by the part of its own flights that left; the refunds; "seats on other carriers"; the pool | earn, keep, refund, the bill, divide |
| `internal/sim/reaccom.go`, `cancelledFlight` and `faresByList` | the refunds and the payments to other carriers of a cancelled flight, by shares of seats | refund, and exchange with earn by another carrier |
| `internal/sim/agencies.go`, `elsewhereRefunds`; `internal/sim/delays.go`, `delayedFlight` | refunds of bookings that an agency holds, and of a long delay | refund |
| `internal/host/noshow.go` | the fare of a passenger who did not come: kept or refunded | no show, then keep or refund |
| `internal/sim/ventures.go`, `pooled`; `internal/partners`, `Pool` | the pool and each partner's part | divide |
| `internal/interline/interline.go`, `Run` | the bill of each flown coupon that another carrier issued | the bill of earn |
| `internal/settle` | the agency's transactions of the settlement plan | sell and refund, as the agency reports them |
| `internal/fill/fill.go`, the sale of a party | the fares, the kept fares and the refunds of the advance sales, by seats at the adult's fare | sell, keep, refund |

What asks the machine on 31 December 2026: the pool
(`internal/sim/ventures.go`), the name of the leg of a coupon that was
sold under a marketing number (`internal/revenue/ledger.go`, `Flight`),
the money of a passenger whom a carrier moved to another carrier
(`internal/sim/reaccom.go`, `billsOfMoved`, and `carried.go`: the bill
is the revenue of the carrier that flies), and the fares of a party's
kinds in the advance sales (`internal/fill/fill.go`, `partyFare`, and
`price`). Each other place of the table is left, and the list of the
open defects has them ([known-defects.md](known-defects.md), "Open:
money"). A passenger of a cancelled flight who is left with no flight
is 1 more write with no coupon: `internal/sim/reaccom.go`,
`faresByList`, gives the fare back on the scorecard and refunds no
coupon.

The walk of the stream "irops" is a test of the invariants S1 to S7: a
flight with 12 passengers is cancelled (7 moved, 5 left), comes back,
sells 3 seats, and is cancelled again (3 moved, 5 left). The flight had
15 passengers, 10 were moved and 5 were left, and each first coupon is
exchanged or refunded 1 time
(`TestAFlightThatIsCancelledBroughtBackAndCancelledAgain`).

## What stays from the work before the rulebook

The reading of the code stays: the faults in the table of research 11
are from it, with the place of each. The read of the revenue desk
(`internal/sim/revdesk.go`, whole) stays, and its list is in the
report. No code of round 6 was written before the rulebook, so nothing
is made again.
