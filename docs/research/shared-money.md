# The money of a coupon and its shares: research notes

Compiled 2026-12-31 for the machines of shared money in `internal/laws`
(`share.go` and `fare.go`) and for the part of [../laws.md](../laws.md)
that describes them.

## How to read this file

Each statement has 1 of 6 marks.

| Mark | Meaning |
|---|---|
| **[V]** | Read on the named page in this session. The URL is given. |
| **[V-s]** | Read as an excerpt in the results of a search in this session. The page itself was not opened, or it refused the request. |
| **[E]** | Read in an earlier session and recorded in another note of this directory. It was not read again. The note is named. |
| **[R]** | Recalled and not checked. It is a lead, not a citation. |
| **NOT READ** | No free page that was opened states the rule. The line says what the model does in its place. |
| **MODEL** | What the simulator does. It is not a rule of the industry. |

Limits of this session:

- No PDF, no report file and no press release was opened. The texts of
  the IATA resolutions (722f, 735d, 780, 824, 850m), the Revenue
  Accounting Manual, the prorate manual and the orders of the
  Department of Transportation are PDF files or are sold. They are
  cited only through pages that describe them.
- These pages refused the request: the Brussels Airlines fares page
  (403), the Norwegian children's page (403), the Business Traveller
  article on the Alaska and American ventures (403), the revenue
  management page of the Hong Kong Polytechnic University (403), the
  AeroCRS page on nesting (403), the TAROM conditions of carriage (404)
  and the British Airways page on debit memos (a holding page). What
  the search results showed of them has the mark [V-s].

---

## 1. When the money of a ticket is revenue

| Statement | Mark and source |
|---|---|
| Account 2160, Air Traffic Liability: "Record here balances representing the value of unused transportation sold." | [V] 14 CFR part 241, section 6, account 2160, paragraph (a): <https://www.law.cornell.edu/cfr/text/14/6> |
| The account has the sales for "transportation to be provided by the air carrier" and for "transportation to be provided by another air carrier". | [V] same, paragraph (a) |
| Earned revenue "shall be consistently and periodically cleared by debit to this account" and "by credit to the appropriate profit and loss revenue account". | [V] same, paragraph (b) |
| A carrier that uses the yield method does not book income for unused or unpresented tickets in anticipation of the result of an inventory. | [V] same, paragraph (c), in the words of the reader's summary |
| "Revenue accounting practices shall conform to the provisions of account 2160, Air Traffic Liability." | [V] 14 CFR part 241, section 2-5 (a): <https://www.law.cornell.edu/cfr/text/14/2-5> |
| American Airlines: "Passenger revenue is recognized when transportation is provided. Ticket sales for transportation that has not yet been provided are initially deferred and recorded as air traffic liability". | [V-s] excerpt of the carrier's filing |
| Delta: "We record sales of passenger tickets to be flown by us or that we sell on behalf of other airlines in air traffic liability. Passenger revenue is recognized when we provide transportation or when ticket breakage occurs." | [V-s] excerpt of the carrier's filing |

What follows for the machine:

- A sale is a debt of the carrier that sold the ticket. No carrier has
  revenue from a coupon that is not flown.
- The debt of the seller has the coupons that another carrier will
  fly. The seller owes the passenger for them until they are flown.
- Revenue is written when the coupon is flown, or when the ticket is
  not used and its rules let the seller keep the fare (breakage). The
  breakage is revenue of the carrier that holds the debt, which is the
  carrier that sold the ticket.

## 2. The coupon and its status

An electronic ticket has 1 flight coupon for each leg. The coupon has a
status that the carrier that issued the ticket (the validating carrier)
and the carrier that flies the leg (the operating carrier) pass to each
other. The rulebook of the coordinator names IATA resolution 722f as the
source of the codes. The resolution was NOT READ. The table is from a
distribution system's help page.

| Status | Meaning on the page | Exchange / refund / void allowed |
|---|---|---|
| OPEN | "The ET flight coupon is eligible for all status updates." | yes / yes / yes |
| ARPT | "The operating carrier has secured the ET coupon prior to the scheduled departure." | yes / yes / yes |
| UNVL | "the validating carrier has determined that the coupon is no longer available for use as ticketed." "The coupon may only be exchanged." | yes / no / no |
| CKIN | "The passenger has made his presence known to the operating carrier." | no / no / no |
| LFTD | "The passenger has boarded the aircraft." | no / no / no |
| SUSP | "The validating carrier has restricted the use of the ET flight coupon." | no / no / no |
| IREG | "The operating carrier's control is being extended beyond the normal 48 hour period" | no / no / no |
| EXCH | "The value of the ET coupon has been used as payment for a new transaction." | no / no / no |
| FLWN/USED | "The journey associated with the ET flight coupon has been completed." | no / no / no |
| RFND | "The unused value of the ET flight coupon has been returned / remitted to the passenger." | no / no / no |
| VOID | "Cancellation of the entire electronic sale." "Void is only applicable when all coupons have a status of O (open for use)." | no / no / no |
| CLSD | "The validating carrier has determined that the coupon is not available for use." | no / no / no |

[V] Travelport, "Electronic ticket": <https://support.travelport.com/webhelp/formats/Content/DocProd/Eticket.htm>

The same page says that a void is possible on the day of issue in a
billing and settlement plan, and until 23:59 of the next business day
at the agency's local time for a ticket that settles through ARC. [V]

What follows for the machine:

- The money of a coupon moves only from 2 statuses: OPEN and ARPT. A
  coupon that is checked in or lifted is given back to OPEN first.
- EXCH says where the value went: it is the payment of a new
  transaction. The value is not revenue and is not given back.
- RFND says that the unused value went back to the passenger.
- The carrier that flies has the coupon in its control before
  departure (ARPT). The carrier that issued the ticket decides on
  UNVL, SUSP and CLSD.

## 3. A fare over 2 carriers: proration, the service charge, the clearing house

| Statement | Mark and source |
|---|---|
| IATA names 2 agreements: "Multilateral Prorate Agreement-Passenger" and "Multilateral Prorate Agreement-Cargo". Airlines that interline rely on them "to assist in the determination of each airline's revenue". "The prorate manuals derive from these agreements." | [V] <https://www.iata.org/en/services/finance/prorate-manuals/> |
| The page does not state the method. The method below is from the earlier note. | [V] same |
| Each fare component is divided between the sectors that it covers by each sector's prorate factor. The factors are by distance with a taper and a weight by area (straight rate proration). A carrier can file a proviso for a sector: a fixed amount, a per cent of its local fare, or a minimum. | [E], [R] in [alliances.md](alliances.md), section 1(a) |
| 2 carriers can replace the multilateral agreement for defined traffic with a special prorate agreement. | [E] [alliances.md](alliances.md), from IATA's "Future of Interline" |
| The interline service charge is a per cent that the carrier that issued the ticket keeps of the amount that it owes the carrier that flew. 9 % is the multilateral default, 5 % or 7 % is usual in special agreements, and 0 % inside a joint venture. | [E] [alliances.md](alliances.md): from a vendor's glossary, and not from an IATA text |
| The IATA Clearing House "manages over $60 billion in annual billings" and has "over 560 participants, including 330 airlines, and 230 suppliers". It gives "online filing of weekly claims", settlement by "predefined calendars", the right to "Set off rights against other funds or credits anywhere in the IATA process", and "added protection in cases of defaults, bankruptcies, or cessation of operations". | [V] <https://www.iata.org/en/services/finance/clearinghouse/> |
| The carrier that flew the coupon bills the carrier that issued the ticket. | [E], [R] [alliances.md](alliances.md) |

A correction to the rulebook of the coordinator: the clearing house
files claims each week. The page does not say "each month". How often
the money moves is by the calendars of the clearing house, which the
page does not give.

NOT READ: the prorate factors themselves, the text of the multilateral
agreement, and the rate of the service charge in an IATA text. MODEL:
a coupon's part of a through fare is by the distance of its sector
with no taper (`jetway/pkg/prorate`), and the charge between 2 carriers
is a table by the tie between them (`internal/partners`).

## 4. A codeshare

| Statement | Mark and source |
|---|---|
| Free sale: "the marketing carrier earns a commission or retains the fare it sells and remits a portion to the operating carrier." The operating carrier can cap the seats that the marketing carrier sells. | [V] DWU Consulting, "Airline codeshare and joint venture economics": <https://dwuconsulting.com/dwu-ai/airline-codeshare-joint-venture-economics> |
| Hard block: the marketing carrier "pays for the block regardless of whether seats are sold." A symmetric exchange of seats needs no payment. | [V] same |
| Soft block: the marketing carrier may "return unsold seats to the operating carrier before a pre-agreed deadline." | [V] same |
| "the carrier operating the flight determines seat availability for the marketing partner." | [V] same |
| "Most of the ticket revenue goes to the operating carrier." "often a small amount goes to the airline that sold the flight." | [V] One Mile at a Time, "Airline interline, codeshare, alliance, and joint venture: what are they", 10 November 2026: <https://onemileatatime.com/guides/airline-alliance-codeshare-joint-venture/> |
| The operating carrier bills the coupon to the marketing carrier through interline billing at the value of the codeshare's special prorate agreement, less the commission. | [E] [alliances.md](alliances.md), section 1(b) |
| No public source gives a usual commission. | [E] [alliances.md](alliances.md); the 2 pages above give none [V] |
| A flight has on average 2.4 marketing flight numbers for each operating flight of an IATA member (2017). | [E] [alliances.md](alliances.md), from IATA's "Future of Interline" |

The stream of the cabin read the forms under other names: block space,
free flow and capped free flow ([E], Wikipedia, "Codeshare agreement",
in that stream's part of the laws). The code uses those 3 names. "Hard
block" and "soft block" are the words of the page above.

The page of DWU Consulting says that a program wrote it from public
dockets and court opinions, and that its research "is not exhaustive".
It is a secondary source.

NOT READ: a rule that says in which carrier's count of passengers and
of load a codeshare passenger stands. [R]: the traffic reports of the
United States (form 41, schedule T-100) are by the carrier that
operates the flight. MODEL: a seat that is sold under a marketing
number is a seat of the flight that flies, in each count.

## 5. A joint venture with immunity

| Statement | Mark and source |
|---|---|
| A metal-neutral joint venture "pools revenue or profit on the routes it covers." | [V] DWU Consulting, same page as section 4 |
| "the partners to the joint venture share revenue regardless of which airline flies the passenger." | [V] same; the page gives it as the description of a court of appeals |
| The revenue or the profit is shared "according to a formula". The page does not give the formula. Its example is a division of the whole fare of an itinerary in 2 equal parts. | [V] same |
| Partners want "the preservation of standalone value" in the formula. | [V] same |
| "JV partners create a common revenue pool for flights within the venture's scope." When one partner's flights earn more in a period, "the difference is equalized according to a pre-negotiated formula." | [V] Navan, glossary, "Airline joint venture": <https://navan.com/resources/glossary/airline-joint-venture> |
| "Exactly how the revenue sharing works depends on the specific arrangement." "there's no consistency as to how revenue is split as part of these arrangements." | [V] One Mile at a Time, same page as section 4 |
| The pooled revenue is "pooled and shared", so that each partner is "indifferent as to which carrier transports a given passenger". | [E] [alliances.md](alliances.md), from Brueckner and Singer, 2019 |
| The European Commission describes the Atlantic ventures of oneworld and of Star as revenue sharing, and the venture of Air France-KLM, Alitalia and Delta as profit sharing. | [E] [alliances.md](alliances.md) |
| The service charge between 2 partners of a venture is 0 %. | [E] [alliances.md](alliances.md), secondary |
| "generally, the airlines split revenue according to how many seats each airline puts into the covered market"; "the exact details of these joint business agreements are trade secrets". | [V-s] a post in a travellers' forum. It is weak evidence. |

NOT READ: the formula of any joint venture. No page that was opened
says whether a pool is divided by the capacity that each partner flew,
by the capacity that each partner planned, or by fixed parts with a
payment at the end of a period. NOT READ: what a cancelled flight does
to a partner's part.

MODEL: the pool of a venture is the revenue of the coupons that were
flown on its routes on the day, by each partner. A partner's part is
its part of the seats that it flew a kilometre on those routes on the
day. A flight that was cancelled flew no seat. This is an estimate, and
[../laws.md](../laws.md) says so beside the move. The name "capacity
flown" is the model's, and it is not the name of a rule of an
agreement.

## 6. A passenger whom the carrier moves to another carrier

| Statement | Mark and source |
|---|---|
| The carrier that caused the disruption gives the money back (resolution 737) or gives onward carriage at no charge: on its own aircraft, on the first receiving carrier, or on another service. | [E] [alliances.md](alliances.md), "Irregular operations and involuntary reroute", from IATA's guidance of June 2020 |
| Only the validating carrier can release control of a coupon. The reissue has "INVOL" in the endorsement, and carries the fare, the taxes and the fare basis of the first coupon that was affected. | [E] same |
| The new carrier bills under chapter A2 of the Revenue Accounting Manual. The proration runs 2 times: first the ticket as it was sold, to find what the first carrier had for the coupon, and then that value over the new coupons. | [E] same |
| A carrier does not take back an agency's commission when the refund is "for an involuntary reroute on an alternate carrier." | [V] Delta, "Commission recall policy": <https://pro.delta.com/content/agency/au/en/policy-library/distribution-and-revenue-recovery/commission-recall-policy.html> |

NOT READ this session: resolution 735d and chapter A2. The statements
are those of the earlier note.

What follows for the machine: the coupon of the first carrier is not
flown by it, so the first carrier does not earn it. The carrier that
flies the new coupon bills the carrier that moved the passenger, and
that bill is revenue of the carrier that flew.

## 7. A refund

| Statement | Mark and source |
|---|---|
| "Refunds will only be made if we or our Authorised Agent issued the Ticket and authorised your refund." | [V] Virgin Atlantic, conditions of carriage, article 10.4(c): <https://www.virginatlantic.com/policies/conditions-of-carriage/article-10> |
| "If your Ticket is refundable and you have not used any of it, you can ask for a refund of the fare," | [V] same, article 10.1(b) |
| A refundable ticket that is used in part: the refund is the difference between what was paid and the fare of the part that was used. | [V] same, article 10.1(c), in the words of the reader's summary |
| A ticket that cannot be refunded: "we will refund the unused portion if you are entitled to a refund under Regulation 261/2004" | [V] same, article 10.2(c) |
| "Voluntary refunds will be made only by the carrier which originally issued the ticket or by its agent if so authorized." "Involuntary refunds will be made only by the carrier which originally issued the ticket." | [V-s] TAROM, conditions of carriage, article 11 |
| Only a coupon with the status OPEN or ARPT can be refunded. | [V] Travelport, section 2 |
| "when a travel agency ticket is refunded, the related commission amount is recalled." The carrier "will require that the part of the commission associated with the refunded fare be recalled via the debit memo process." | [V] Delta, "Commission recall policy", URL in section 6 |
| The carrier does not take the commission back when the refund is "due to events resulting in passenger inconvenience", or for a flight that was cancelled for maintenance. | [V] same |
| Air Canada takes the commission back on voluntary and on involuntary refunds, and on an exchange when the first ticket's commission was higher. | [V-s] Air Canada, refund services guide for agents |

What follows for the machine:

- The refund is a move of the carrier that issued the ticket, and of
  no other carrier. A carrier that was to fly a coupon of another
  carrier's ticket pays no refund.
- The refund is of the coupons that were not flown.
- The agency's commission on the part that is refunded goes back to
  the carrier, with the exceptions that the carrier's policy has.

### 7.1 A passenger who did not come

| Statement | Mark and source |
|---|---|
| Air Canada: a passenger who does not come and did not tell the airline or the agency forfeits the value of the ticket. The taxes, fees and charges that cannot be refunded stay so, and those that can be refunded stay refundable. | [V-s] the carrier's page for agencies, "Customer no shows" |
| Qantas: different fare rules apply to a passenger who did not come, by destination and by fare type. They can be a fee for a change or a refund, or a fare that cannot be refunded after the flight left. | [V-s] the carrier's page for agencies, "No show information" (the page timed out when it was opened) |
| A usual fee is 100 to 200 dollars, by airline and fare class. | [V-s] a travel site's glossary |
| "Passenger revenue is recognized when we provide transportation or when ticket breakage occurs." | [V-s] Delta, section 1 |
| The penalties of a fare are category 16 of its rules. | [E] [rm-fares.md](rm-fares.md), the table of categories |

What follows for the machine: the coupon of a passenger who did not
come is not flown, and no carrier earned it by flying. Its money is
still the debt of the carrier that issued the ticket. The fare's own
rule then decides 1 of 3 ends: the carrier that issued the ticket keeps
the fare (breakage), or it gives the fare back less the fee of the
rule, or the value pays for a new ticket less the fee. The carrier that
was to fly the coupon has no part of a fare that is kept. NOT READ: a
rule that gives the carrier that was to fly a part of the fare of a
passenger who did not come.

## 8. An agency and its settlement

| Statement | Mark and source |
|---|---|
| The billing and settlement plans have a standard schedule of remittance. A note of IATA of January 2026 has rules for a frequency of 2 times a month ("remittances must be credited to the IATA Clearing Bank account no later than close of business on the last day of the calendar month"), and for schedules of each week and of 4 times a month. 42 markets remit each 2 weeks. | [V-s] IATA, note on the changes to the remittance rules |
| IATA resolution 850m is the issue and the processing of agency debit memos in the plan. | [V-s] a carrier's policy page and an excerpt of the resolution |
| British Airways: to correct a refund, a debit memo is raised only within 9 months of the remittance date on which the document was settled. | [V-s] the carrier's page for agencies |
| Delta: a debit memo that is not paid has a late fee of 75 dollars, and can end the agency's appointment. A dispute goes through BSPlink or the memo manager of ARC. | [V-s] the carrier's page for agencies |
| A void: on the day of issue in a plan, and until 23:59 of the next business day for ARC. | [V] Travelport, section 2 |

NOT READ: the texts of resolutions 824 and 850m, and the handbook of
ARC.

## 9. The fare of a child and of an infant

| Statement | Mark and source |
|---|---|
| Category 19 of the fare rules is the discount for children. Categories 19 to 22 are discounts, as fixed amounts or as calculations. | [E] [rm-fares.md](rm-fares.md), the table of categories |
| "those under two years old don't have to purchase a seat to fly if they will fly as a lap infant." The free ticket ends "the day they turn 2." | [V] The Points Guy, "5 ways to save money on airline tickets for kids", 9 February 2024: <https://thepointsguy.com/airline/discount-child-airfare> |
| On an international flight "you must pay the taxes and fees for your lap infant plus, in some cases, 10% of the fare." JetBlue, Southwest and Alaska "don't charge a percentage of the adult fare for lap infants flying internationally — just taxes." | [V] same |
| "Many of these fares are listed as '75% of the adult fare,' so a 25% discount." The page names Hawaiian and Air Canada on some international flights, and Air France, Emirates, LATAM and Qatar Airways on some routes and fares. Singapore Airlines gives "a 25% discount in economy class for kids but not for premium economy or business class." | [V] same |
| Child discounts "are not always well published". | [V] same |
| Norwegian: on domestic flights an infant on a lap travels free of charge when under 2 years on the date of the return flight. On international flights the infant pays 10 % of the adult's fare with the airport taxes. A child ticket is 75 % of the adult's fare with the airport taxes. | [V-s] the carrier's page |
| Brussels Airlines: a discount of 25 % for a child of 2 to 11 years in a seat, and of 90 % for an infant on a lap. | [V-s] the carrier's page |
| The discount differs by itinerary and by airline. | [V-s] 2 newspaper articles of 2005 and 2015 |

NOT READ: a page that says in so many words that a child pays the
adult's fare inside the United States. The page above names child
discounts only on international flights, which agrees with the
rulebook.

What follows for the model's tariff:

- The fare of a kind of passenger is a fact of the fare's own rule. It
  is not 1 number for the whole world.
- 75 % for a child and 10 % for an infant on a lap are the usual
  figures of the international fares of a network carrier.
- Inside the United States an infant on a lap pays nothing, and the
  page names no discount for a child.
- A carrier can give the discount in 1 cabin and not in another.
- A carrier of the low-cost kind can charge an infant only the taxes.

## 10. What a class may sell, and its status

This section is for the stream that has the machine of a cabin. It is
the source of the rule that [../laws.md](../laws.md) gives as text.

| Statement | Mark and source |
|---|---|
| In a nested system the classes are in the order of their fares. The booking limit of a class covers the class and each class below it, so the limits fall down the order. "Every fare class has access to all of the inventory available to lower fare classes." | [V-s] lecture slides on revenue management |
| "a booking limit for class j is simply the capacity minus the protection level for classes j − 1 and higher." | [V-s] the Hong Kong Polytechnic University, virtual laboratory, revenue management |
| A worked example: with an authorised capacity of 80, protection of 8 for Y and of 23 for Y and B, the limits are Y 80, B 72, M 57. | [E] [rm-fares.md](rm-fares.md), from Belobaba's lecture 18 |
| A reservation system counts the free seats of a class from the class's figure less the bookings of the other classes of the nest: 15 less 2 less 1 is 12. | [V-s] AeroCRS, "Waterfall nesting" |
| An availability status message tells other systems whether a class of a flight can be sold: open, closed, on request, waitlist. A numeric message gives a count of 0 to 9. | [E] [rm-fares.md](rm-fares.md); [V-s] a Sabre glossary and a Travelport developer's note (A available, C closed, R restricted, L limited) |
| "the carrier operating the flight determines seat availability for the marketing partner." | [V] DWU Consulting, section 4 |

What follows: the number that decides a sale is the count of the
cabin's authorised level and of the nest. The status that other
systems see is made from that number. A status that is set by hand
changes whether the class is offered. It does not change the number.

NOT READ: a page of an inventory system that says what a status that an
analyst forces does to a sale past the authorised level.

## 11. Where the model does another thing than the rule

Each row is a finding. The places are of the tree of 31 December 2026.

| Rule | What the model does | Place |
|---|---|---|
| A coupon is revenue when it is flown, of the carrier that flew it (section 1). | The ledger writes the part of the carrier that flies, the charge that the seller keeps and the cost of the sale when the ticket is sold. The scorecard then counts a leg's total when the flight leaves, with each passenger who did not come in it. | `internal/revenue/ledger.go`, `record`; `internal/sim/airline.go`, `scoreAt` |
| The charge that the seller keeps is earned when the partner flies the coupon (sections 1 and 3). | The scorecard counts the seller's charges by the part of the seller's own flights that have left. | `internal/sim/airline.go`, `part(acct.Kept)` |
| A flight has 1 identity, and the operating carrier has the coupon (section 4). | A coupon that is sold under a marketing number goes to a leg with the operating carrier's code and the marketing number. No flight has that name. The operating carrier's scorecard, its load and the pool of its joint venture do not see the coupon. | `internal/revenue/ledger.go`, `record` and `key`; `internal/sim/sim.go`, `marketedIndex` |
| A partner's part of a pool is by what it flew (section 5, the model's estimate). | The pool counts the seats and the fares of each flight of the day, also of a flight that was cancelled. | `internal/sim/ventures.go`, `pooled` |
| The carrier that flies a passenger whom another carrier moved bills that carrier, and earns the coupon (section 6). | The first carrier has the cost "seats on other carriers". No carrier has that money as revenue. The fares of the cancelled flight are revenue of that flight at the moment of the cancellation. | `internal/sim/airline.go`, `scoreAt`; `internal/sim/reaccom.go`, `faresByList` |
| A refund is a move of a coupon (sections 2 and 7). | A passenger of a cancelled flight for whom no pass found a flight ("left") has the fare back in full on the scorecard, as a share of the leg's fares by seats. No coupon is refunded, so the refund has no coupon and can be written again. The stream "irops" found it. | `internal/sim/reaccom.go`, `faresByList` |
| The carrier that issued the ticket makes the refund (section 7). | A carrier refunds a passenger who did not come when it holds the booking, with the coupons of the later flights. This agrees with the rule. A passenger who did not come and whose booking another system or the marketing carrier holds is counted as "elsewhere". No carrier writes a refund for that fare, and the fare stays in the total of the leg. | `internal/host/noshow.go`; `internal/sim/airline.go`, `scoreAt` |
| A child and an infant have the fare of the fare's rule (section 9). | The advance sales count each seat of a party at the adult's fare. The record of the same party is then priced with a child at 75 % and an infant on a lap at 10 %. The 2 figures of 1 sale differ. | `internal/fill/fill.go`, the sale of a party and `price` |
| The discount is by market and by cabin (section 9). | The tariff has 1 table for each fare of the world: adult 1, child 0.75, infant 0.10. A child inside the United States pays 75 %, and an infant on a lap there pays 10 %. | `jetway/pkg/fare/fare.go`, `Discount` |
| An infant on a lap has no seat. | The ledger counts each passenger of a record as a seat of the leg, the infant also. | `internal/revenue/ledger.go`, `record`, `e.seats` |
| The parts of a sum add up to the sum. | The carrier's fees of a ticket are divided by the count of the segments with integer division, and the remainder is in no account. | `internal/revenue/ledger.go`, `record`, `feesPerSeg` |
| The count decides a sale, and a status does not (section 10). | The class lever gives each word that a seat sends to the inventory as a forced answer. The inventory then gives that answer to each request and counts the seats without a look at the cabin's level. A word that is not a status is given as the answer and no seat is counted. | `internal/sim/airline.go`, the lever `class`; `jetway/pkg/inventory/inventory.go`, `Decide` and `Availability` |
| A commission goes back with a refund (section 7). | The ledger takes the commission and the cost of the payment back, and keeps the booking fee and the agency's incentive. This agrees with the rule. The fee that the agency charged the traveller goes back also, which no page that was read says. | `internal/revenue/ledger.go`, `Reverse` |
| The bill between 2 carriers is of flown coupons (section 3). | The billing plan bills flown coupons since 24 December 2026. The ledger's `Paid` and `Kept` are of each coupon sold. The 2 books differ by the coupons that were not flown. | `internal/interline/interline.go`, `Run`; `internal/revenue/ledger.go` |

## Sources opened in this session

- 14 CFR part 241, section 6 (account 2160) and section 2-5, Legal Information Institute: <https://www.law.cornell.edu/cfr/text/14/6>, <https://www.law.cornell.edu/cfr/text/14/2-5>
- Travelport, "Electronic ticket": <https://support.travelport.com/webhelp/formats/Content/DocProd/Eticket.htm>
- Travelport, "Air availability source": <https://support.travelport.com/webhelp/uapi/Content/Air/Shared_Air_Topics/Air_Availability_Source.htm>
- IATA, Clearing House: <https://www.iata.org/en/services/finance/clearinghouse/>
- IATA, prorate manuals: <https://www.iata.org/en/services/finance/prorate-manuals/>
- DWU Consulting, "Airline codeshare and joint venture economics": <https://dwuconsulting.com/dwu-ai/airline-codeshare-joint-venture-economics>
- Navan, glossary, "Airline joint venture": <https://navan.com/resources/glossary/airline-joint-venture>
- One Mile at a Time, guide to interline, codeshare, alliance and joint venture: <https://onemileatatime.com/guides/airline-alliance-codeshare-joint-venture/>
- Virgin Atlantic, conditions of carriage, article 10: <https://www.virginatlantic.com/policies/conditions-of-carriage/article-10>
- Delta, "Commission recall policy": <https://pro.delta.com/content/agency/au/en/policy-library/distribution-and-revenue-recovery/commission-recall-policy.html>
- The Points Guy, "5 ways to save money on airline tickets for kids": <https://thepointsguy.com/airline/discount-child-airfare>
