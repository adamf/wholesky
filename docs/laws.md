# The laws of a day of flying

This page is the rulebook of the world. A class of thing has a machine:
the states that a thing of the class can be in, and each move between 2
states with what the move needs. A class has invariants: what is true of
each thing of the class in each state. A rule is the rule of the airline
industry where a free page has it, and the page is named beside it. A
rule that no free page gave is marked "not read", with what the model
does in its place.

The owner asked for this on 31 December 2026, after 3 lists of faults.
Most of the faults were a change that no airline can make: an aircraft at
2 airports, a flight that left before the minute of the decision, a crew
on 2 flights. Each command and each desk changed the fields of a flight
by its own rule. From this page on, the code asks the machine.

## How the page and the code agree

The machines are in `internal/laws`, 1 file for each class. The table
and the diagram of each machine on this page are made from the code. The
test `TestTheDocsHaveEachMachineAndEachLaw` fails when a machine of the
code is not on this page, or when a table here is not the table of the
code. A stream that adds a machine puts 2 lines where its part goes, the
mark of the machine and the end mark, and runs
`LAWS_DOCS=write go test ./internal/laws -run TheDocs` 1 time. The test
reads this page, [laws-money.md](laws-money.md) and
[laws-cabin.md](laws-cabin.md): a machine has its 2 marks in 1 of the 3.

The diagram of a machine is a file of `docs/laws/` with the name of the
machine. No hand draws it. The same command writes the tables to
`docs/atlas/machines.json`, and `python3 scripts/atlas.py` draws each
machine from that file, for this page and for the plates of
[the atlas](https://wholesky.io/atlas.html). The test
`TestTheDocsDataHasEachMachine` fails when that file is not the tables of
the code, and `python3 scripts/atlas.py --check` fails when a diagram is
not what the file gives.

In a diagram a row is a state, and a mark is a move: its dot is on the
row of the state before, and its point is on the row of the state after.
The dot at the left is the state of a new thing, and the heavy line is
the usual day of a thing. A ring under a row has the moves that leave a
thing in its state. A bar ends the row of a state that no move leaves.
`docs/atlas/machine-hints.json` has the order of the rows and the moves
of the usual day, which the tables do not have.

A move that the table does not have, or whose needs do not hold, gives a
refusal (`laws.Refusal`). A refusal says what the thing is, what was
asked, the need that did not hold with its figures, and what can be
asked. The refusal is the answer of the command.

Each table has the column "By the command": the command by which a party
asks the move (`Move.By`), such as the kind of a lever or the name of a
decision. "None" is a move that no party asks. What a refusal says can
be asked is the commands of the moves from the state, in the order of
the table, each 1 time. It is not the events: a reader takes each word
after "It can" for the name of a command.

| Class | File | Stream | Part of this page |
| --- | --- | --- | --- |
| flight | `flight.go` | laws | [The flight](#the-flight) |
| aircraft | `aircraft.go` | laws | [The aircraft](#the-aircraft) |
| crew member | `crew.go` | laws | [The crew member](#the-crew-member) |
| slot | `slot.go` | laws | [The slot](#the-slot) |
| coupon | `coupon.go` | irops | [The coupon](#the-coupon) |
| notice | `notice.go` | irops | [The coupon](#the-coupon) |
| cabin | `cabin.go` | day | [The cabin](#the-cabin) |
| share | `share.go`, `fare.go` | money | [The share](#the-share) |

## The laws

A law has a number, a name, 1 sentence and its limits. A limit is a
field of the picture that the checker reads, and the model that makes
the picture gives it from its own constants. L1 to L7 and L9 are
invariants of a class. L8, L10, L11 and L12 are laws of a change, and
hold for each class. L13 and L14 are of the books: the stream "day" has
their checks in `internal/sim/invariants.go`.

| Law | Name | Sentence | Limits | Class | The words of the owner that it came from |
| --- | --- | --- | --- | --- | --- |
| L1 | an aircraft is in 1 place | Each leg of an aircraft leaves from the airport at which the leg before it arrived, and the first from where the aircraft began the day. | Aircraft.Start. A ferry is a leg. A cancelled leg does not move the aircraft. | aircraft | "two swaps teleport an aircraft"; "an aircraft ferried by tail and dest doesn't fly its next leg"; "on thanksgiving, aircraft jump between cities"; "people and aircraft cannot magically warp to new places" |
| L2 | an aircraft does 1 thing at a time | No 2 legs of an aircraft are in the air together, and a leg leaves a turn or more after the leg before it arrived. | Leg.Turn, the least minutes on the ground before the leg. | aircraft | "two swaps teleport an aircraft"; "reinstate brings a flight back with a crew that is flying another one" (the aircraft was on that leg too) |
| L3 | a leg takes time | No leg is shorter than its distance at the speed of its type, with the time on the ground at each end. | Leg.MinBlock, the least minutes from the gate to the gate. | flight | "exchanging landing slots creates time" |
| L4 | a crew member is in 1 place and does 1 thing at a time | The legs of a member are a chain as those of an aircraft are, and a member comes to another airport only on a leg that flies. | Member.Start, Limits.CrewConnect and Limits.PositionConnect. | crew member | "after a swap a flight leaves while its crew is still in the air in the old aircraft"; "reinstate brings a flight back with a crew that is flying another one"; "a poisitioned reserve crew can vanish without a word" |
| L5 | a leg that leaves has its crew | A leg that leaves has each member that its type needs, each is qualified for the type and not sick, and each is inside the limits of the duty at the end of the leg. | Leg.Needs, Leg.Fleet, Member.Fleet, Member.Report, Member.Release, Member.FDP and Member.Block. | crew member | "moving an aircraft needs a crew"; "position refuses flights that a reserve crew could fly"; "A pilot calling in sick hours ahead casues a flight to leave 90 minutes late" |
| L6 | nothing leaves in the past | A leg that has not left has no departure before the present. | Picture.Now and Picture.Grace, the length of a turn of the loop that flies the departures. | flight | "a late flight that gets another aircraft leaves in the past" |
| L7 | a leg leaves when the last thing that it needs is there | A leg does not leave before its time of the schedule or before its slot, and each minute of its delay has a cause. | Leg.Earliest, Leg.Slot and Leg.Waits. | flight | "a late flight that loses its aircraft also loses it delay"; "after a bad weather ends, we keep taking planes off at the bad weather rate" |
| L8 | to plan again with no news changes nothing | A plan that is made again from its own result is that result. | None. | each class | "a ferry with reserve pilots leaves later at every replan, and may necer leave" |
| L9 | an exchange exchanges | 2 legs that exchange slots have the 2 times that they had before, and each can be at its new time. | Leg.SlotAt and Leg.SchedArr. | slot | "exchanging landing slots creates time" |
| L10 | a trial changes nothing | A question of what a change would do leaves the day as it was. | None. | each class | "autopilots trial swaps cancels other late flights" |
| L11 | a choice among equals has a rule | The same day and the same command give the same result in each run. | None. | each class | "which ferry gets the last reserve piltos is random" |
| L12 | an answer is true | A command that says done has changed the day as it was asked, and a command that says no gives the state as it is. | Leg.Final, which says the world has heard a cancellation. | each class | "flights describves crews wrongly"; "a flight can be cancelled with \"no aircraft, x is at y\" even tho x has left y"; the answers of cancel and retime (stream irops) |
| L13 | a booking stays | A booking is there until the flight has left, or the passenger has another flight or the money back. | Checked on the books, not on a picture. | coupon | "most bookings are missing after midnight in the database" (stream day) |
| L14 | a cabin is not oversold | A cabin does not sell more than it is allowed by any door, and a seat that 2 carriers sell is counted 1 time. | Checked on the books, not on a picture. | cabin | "cabins get oversold on the first day"; "invariants.json wrongly flags codeshares as oversolds" (stream day) |

M1 is the law of the machines for a test that makes many states: the
state of each flight after a command is reached from its state before
the command by moves of the table, and the time of a leg that has left
does not change (`laws.Walked`).

## The flight

A flight is 1 leg of 1 day, with passengers or as a ferry. An airline
records 4 times of each leg: out of the gate, off the ground, on the
ground and into the gate. The states are those 4, the state before them,
and the 3 ways in which a leg does not end at its gate.

<!-- machine: flight / the day of a flight -->

Class: flight. Machine: the day of a flight. A new thing is scheduled.

![The state machine of the day of a flight, as a diagram. Each of its 8 states is a row: scheduled; uncovered; cancelled; out; off; on; diverted; in. Each of its 16 moves is a mark from the row of the state before to the row of the state after. A new thing is scheduled. No move leaves: diverted; in.](laws/the-day-of-a-flight.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| scheduled | retime | scheduled | retime | the time is after the present (L6). the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the model: the estimate of a flight is data of the state scheduled |
| scheduled | take another aircraft | scheduled | swap | the other aircraft is of the type of the flight. an aircraft is at the airport, fit to fly and turned (the aircraft's machine) | the carrier's own rule: not read. The model has the lever of a seat (swap) |
| scheduled | substitute | scheduled | substitute | the other aircraft is at the airport, fit to fly and turned. the crew can fly the other type: the model's crews are qualified for 1 of 3 fleets (regional, narrow-body, wide-body). the cabin crew is enough for the seats of the other type (14 CFR 121.391(a)). the other type can fly the distance of the leg. each passenger has a seat, or is moved or denied by the rules (the cabin's machine and the coupon's). departure control has the flight open (stream irops) | the carrier's own rule: not read. The model has the lever of a seat (substitute). A pilot flies the types of the pilot's rating (14 CFR 61.31(a), not read) |
| scheduled | wait for connections | scheduled | wait N | the wait is 20 minutes at the most. the counter's last wave has not passed. the flight holds no slot. each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). each leg after it leaves no later than those minutes less its buffers (L7) | the model: the desk of the connections (stream irops) |
| scheduled | lose its aircraft or its crew | uncovered | None | no aircraft or no crew can be there | the model: the plan finds that the aircraft or the crew cannot be there |
| scheduled | be cancelled in the plan | uncovered | None | the plan holds the flight cancelled for another cause than its aircraft or its crew: the record of a recorded day, a desk, an airport that closed. the world has heard no cancellation | the model: the world is told of a cancellation 2 hours before the time of the flight, and the plan holds it before that |
| uncovered | be covered | scheduled | swap, ferry, position, reserves, retime, reinstate | the world has heard no cancellation. an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is after the present (L6) | the model: a swap, a ferry, a reserve or a positioned crew |
| scheduled | cancel | cancelled | cancel | None | the carrier's own rule: not read. The model has the lever of a seat (cancel) |
| uncovered | cancel | cancelled | cancel | None | the carrier's own rule: not read. The model has the lever of a seat (cancel), and the desk 2 hours before the time of the flight |
| cancelled | reinstate | scheduled | reinstate | the time is the notice or more after the present. the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the carrier's own rule: not read. The model has the lever of a seat (reinstate) |
| scheduled | leave the gate | out | None | the time is after the present (L6). the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| out | return to the gate | scheduled | None | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read. The model does not make this move |
| out | take off | off | None | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| off | land | on | None | the leg is no shorter than its distance at the speed of its type (L3) | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| off | land at another airport | diverted | None | the destination takes no landing, or a night rule closes it | the model: a diversion ends the leg, and an air return is a diversion to the origin |
| on | arrive at the gate | in | None | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |

<!-- end of the machine -->

The state of a flight has 1 reader, `Sim.flightState` in
`internal/sim/laws.go`. A flight is cancelled when the world has heard
its cancellation: the simulator announced it, the plan holds it as heard,
or the carrier's departure control has the flight cancelled. It is
uncovered when only the plan holds it cancelled. It is off from its time
of departure and in from its time of arrival, as the plan has them. The
model has 1 time for out and off, and 1 for on and in. A flight between
the 2 times is in the air for most of them, and a person says that it is
off: the reader says off. The states out and on are in the table, as the
4 times of a real flight are, and a flight of the model is in them for no
minute.

The present minute is not the past. A leg that has not left does not
leave before the minute of the decision, and can leave in it. The plan,
the retime of a seat and the checker have that 1 rule (L6).

A refusal lists the commands that a party can give for the flight in its
state: the column "By the command" of the table. A command is not an
event. The event "take another aircraft" has the command `swap`, and the
event "wait for connections" has `wait N`, the answer that a seat sends
to the decision of a wait, with its minutes. The refund of a coupon has
no command: the passenger asks it in the answer of a notice, or the desk
gives it under the carrier's policy, and a seat has no lever for it. A flight that
is uncovered gets an aircraft and a crew by 1 of 6 commands. A move with
no command is one that no party asks: a flight leaves the gate, takes
off and lands by itself. A flight that has left has an empty list:
nothing can be asked of it.

The state uncovered is the model's: the plan holds the flight cancelled,
and the world has not heard a cancellation. 2 moves go into it. The plan
has found that the aircraft or the crew of the flight cannot be there
("lose its aircraft or its crew"). Or the plan holds the flight
cancelled for another cause, and the flight has its aircraft and its
crew ("be cancelled in the plan"): the record of a recorded day, a desk,
or an airport that closed. The world is told 2 hours before the time of
the flight. A flight in that state can be saved or cancelled: "already
cancelled" is true only of a flight in the state cancelled.

1 command has 1 name for its move. A retime or a reinstatement of a
flight that is uncovered asks the move "be covered": the
refusal names that event, and the answer of a command that was done has
it too. The command is in the column "By the command".

A time in a refusal, and in the sentence of a broken invariant, is 4
digits of the carrier's clock, as `laws.Clock` writes it: 1515. That is a
rule of this frame for each class.

What each move of a flight does to things of other classes. A move of
a flight is not made until each of these is made. The faults of the
lists were mostly here: a cancelled flight whose crew stayed busy, a
slot that made time, a leg that left with an aircraft that had gone.

| Move of a flight | The aircraft | The crew member | The slot | The coupon and the cabin |
| --- | --- | --- | --- | --- |
| leave the gate | It takes the leg, and is on it until the leg ends | Each member of the crew flies the leg. A reserve who was positioned for it has ended the leg that the reserve rode | The slot that the flight holds is used | Stream irops: each coupon that was lifted is flown. Stream day: the cabin is no longer for sale |
| arrive at the gate | It ends the leg, and is at the airport of the arrival from that minute | Each member ends the leg and is on duty at that airport | None | Stream irops: none |
| land at another airport | It ends the leg at that airport. The next leg of its line has no aircraft | Each member ends the leg at that airport | None | Stream irops: the passengers go on from that airport |
| cancel | It takes no leg and stays where it is. Each later leg that it cannot reach loses its aircraft | Each member stays where the member is, and is free for a later leg of the duty that leaves from there | The slot is given back, and the flights behind it can move up | Stream irops: each coupon is moved, left or refunded. Stream day: the cabin is no longer for sale |
| reinstate | It takes the leg again, when it is at the origin and has not gone on with a later leg | The crew flies the leg again, when it is at the origin and has not gone on | The flight is assigned the first slot that is free at or after its time | Stream irops: the coupons that were not moved are open again. Stream day: the cabin is for sale again |
| lose its aircraft or its crew | None: it is where it is | None: each member is where the member is | None: the flight keeps its slot until the world hears a cancellation | None: the world has heard nothing |
| be covered | An aircraft takes the leg: by a swap, or after a ferry that is a leg of its own | A reserve is called out, or rides a leg to the station | None | None |
| take another aircraft | The 2 aircraft exchange their legs that are still to come. The lever of a seat makes no swap that leaves a leg with no aircraft that had one | The crews stay with their legs. A member whose next leg is on the other aircraft needs the connection (L4) | None | None: the type is the same, and the cabin is the cabin that was sold |
| substitute | An aircraft of another type takes the leg | The crew must be qualified for the fleet of the other type | None | Stream irops and stream day: the seats of the cabin change, and a passenger with no seat is moved or denied |
| retime, wait for connections | Each later leg of the aircraft leaves a turn or more after the new arrival (L2) | Each later leg of the crew leaves after the new arrival, and the duty is held against its limits (L4, L5) | A flight that cannot use its slot gives it back | Stream irops: each party that was told a time is told the new time |

Where the plan makes these today: the pass of the lines makes the joins
to the aircraft and the crew (`internal/dayplan`, `work` and `workLeg`),
and `Release` and `Reinstate` make the join to the slot. The joins to
the coupon and the cabin are in `internal/sim` and `internal/host`, and
are of the streams irops and day.

Invariants of a flight:

- L3: a leg takes time. The least block of a leg is its distance on the
  great circle at the speed of its type, and 16 minutes of taxi at the 2
  ends. The speeds are those of `internal/dispatch`, and the taxi times
  those of `internal/airport` for an airport of fewer than 206 departures
  a day. The model has no wind.
- L6: a leg that has not left has no departure before the present.
- L7: a leg does not leave before its time of the schedule or before its
  slot, and each minute of its delay has a cause.
- M1: the change of a flight between 2 moments is a chain of moves of
  the table.

`laws.Departure.Leaves` is the function of the move from scheduled to
out. It gives the minute at which the last thing that the leg needs is at
the gate, and the minutes that each need adds. The plan of the day asks
it for each leg (`internal/dayplan`, `workLeg`).

What the model does not do: a return to the gate, and an air return. The
model has 1 time for out and off and 1 for on and in. The taxi times
stand between them where a message needs the 2 (`internal/sim`, the
movement messages of a ferry).

Sources. The 4 times: [OOOI](https://en.wikipedia.org/wiki/OOOI), read on
31 December 2026. The movement message of IATA's Airport Handling Manual
780 is not read: the manual is not on a free page. The model sends the
message of jetway's `pkg/mvt`.

## The aircraft

An aircraft is on the ground at an airport, fit to fly or not, or it is
on a leg. Nothing moves an aircraft but a leg. A ferry is a leg with no
passengers: it needs a flight crew, a time and a turn as each leg does.

<!-- machine: aircraft / an aircraft -->

Class: aircraft. Machine: an aircraft. A new thing is on the ground, fit.

![The state machine of an aircraft, as a diagram. Each of its 3 states is a row: on the ground, fit; on a leg; on the ground, not fit. Each of its 5 moves is a mark from the row of the state before to the row of the state after. A new thing is on the ground, fit.](laws/an-aircraft.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| on the ground, fit | take a leg | on a leg | swap, ferry | the aircraft is at the origin of the leg (L1). it is on no other leg (L2). it has been on the ground for the turn of the leg (L2). the leg has a flight crew (L5) | nothing moves an aircraft but a leg: the owner's rule of 31 December 2026. The turn is the model's: the minimum of the type, and no more than the schedule gives |
| on a leg | end the leg | on the ground, fit | None | the leg is no shorter than its distance at the speed of its type (L3) | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on the ground, fit | become unfit | on the ground, not fit | None | None | the model: a check that is due, or a defect that the minimum equipment list does not let fly. The list of a type: not read |
| on the ground, not fit | become fit | on the ground, fit | None | the check or the work is done | the model: the hours of a check and of the work on a defect are the world's |
| on the ground, not fit | fly to a place of repair | on a leg | ferry | the leg is a ferry with no passengers. the ferry lands at a station where the work can be done. the aircraft is at the origin of the ferry (L1). the ferry has a flight crew (L5) | 14 CFR 21.197(a)(1): a special flight permit for a flight to a base where repairs, alterations or maintenance are to be performed (law.cornell.edu/cfr/text/14/21.197) |

<!-- end of the machine -->

Invariants of an aircraft:

- L1: an aircraft is in 1 place. Each of its legs leaves from the airport
  at which the leg before it arrived, and the first from where the
  aircraft began the day. A cancelled leg does not move it.
- L2: an aircraft does 1 thing at a time. No 2 of its legs are in the
  air together, and a leg leaves a turn or more after the leg before it
  arrived.

What each move of an aircraft does to things of other classes:

| Move of an aircraft | The flight | The crew member |
| --- | --- | --- |
| take a leg | The flight leaves the gate. A flight whose aircraft cannot take it is uncovered | The members of the leg fly it. No aircraft moves with no crew |
| end the leg | The flight arrives at the gate, or lands at another airport | The members end the leg where the aircraft is |
| become unfit | Each flight that it was to take is uncovered, until a swap or the work on the defect | None |
| become fit | A flight that waited for the work can leave | None |
| fly to a place of repair | The ferry is a flight of its own, with no passengers | The ferry needs 2 pilots: the crew that is with the aircraft, or reserves |

A ferry is a leg of its aircraft. It ends at an airport of the world.
A ferry that names no flight is for the first leg of its aircraft that
has no aircraft where the ferry lands, and that leg waits for it. A
ferry that has left is in the chain at the minute at which it left. Of 2
ferries that want the last reserve pilots of a base, the ferry that was
asked for first has them (L11).

`laws.Taking.Check` is the function of the move that takes a leg. Its
refusal is the reason of a flight that has no aircraft: "N1 is at BOS",
or "N1 left BOS at 1515 on UA4" for an aircraft that has gone on.

A recorded day has legs of 1 tail that do not join, and no positioning
flight between them. The plan trusts the record, and the checker passes
such a gap on a recorded day only. On each other day a gap is a
violation of L1. `laws.Lines` holds a schedule alone against L1, L2 and
L3, and passes no gap.

Sources. The permit for a flight to a place of repair:
[14 CFR 21.197](https://www.law.cornell.edu/cfr/text/14/21.197), read on
31 December 2026. The minimum equipment list of a type is not read: the
model has its own list of defects and limits (`internal/dayplan`,
`defects.go`). The turn is the model's: 30 minutes, or the turn of the
type for the carrier's way of working, and no more than the schedule
gives the leg.

## The crew member

A member is at rest, on reserve, on duty between legs, on a leg as crew,
on a leg as a passenger, or sick. A member is moved only by a leg that
flies: a positioning is a seat on a leg.

<!-- machine: crew member / a crew member -->

Class: crew member. Machine: a crew member. A new thing is at rest.

![The state machine of a crew member, as a diagram. Each of its 6 states is a row: at rest; on duty; on reserve; on a leg as crew; on a leg as a passenger; sick. Each of its 13 moves is a mark from the row of the state before to the row of the state after. A new thing is at rest.](laws/a-crew-member.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| at rest | report | on duty | None | 10 hours of rest before the duty, and 30 hours free in the 168 before. the member has a duty of the day | 14 CFR 117.25(b) and (e) (law.cornell.edu/cfr/text/14/117.25). The report is 1 hour before the first leg: the model |
| at rest | go on call | on reserve | standby | 10 hours of rest before the duty, and 30 hours free in the 168 before. the member holds a reserve line, or is brought in for the day | 14 CFR 117.21 (law.cornell.edu/cfr/text/14/117.21). The model has 1 kind of reserve |
| on reserve | be called out | on duty | reserves, position | the member is on call at a crew base. the callout time has passed before the member is at an aircraft. the rest of the duty is inside the limits from the report of the callout | 14 CFR 117.21(c). The callout of 90 minutes is the model's: the notice of a short-call reserve is the carrier's contract, not read |
| on duty | fly a leg | on a leg as crew | None | the member is at the origin of the leg, by a leg or by the start of the duty (L4). the member is off the leg before, with the connection when the aircraft is another (L4). the duty to the end of the leg is inside the flight duty period and the flight time (L5). the member is not sick | 14 CFR 117.11 and Table A, 117.13 and Table B, 117.19(a)(1) (law.cornell.edu/cfr/text/14/part-117) |
| on duty | ride a leg | on a leg as a passenger | None | the member is at the origin of the leg, by a leg or by the start of the duty (L4). the leg flies. the member reports 1 hour before it | the model: a positioning is a seat on a leg that flies. Duty and not flight time (14 CFR 117.3, deadhead transportation: not read) |
| on a leg as crew | end the leg | on duty | None | None | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on a leg as a passenger | end the leg | on duty | None | None | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on duty | be released | at rest | None | 15 minutes after the last arrival | the model: the release of 15 minutes is the world's |
| on reserve | be released | at rest | None | None | the model: a reserve that is not called is released when the day ends |
| at rest | call in sick | sick | None | None | the model: a member who has not reported can call in sick |
| on reserve | call in sick | sick | None | None | the model: a reserve who calls in sick is off the list of reserves |
| on duty | call in sick | sick | None | the member has flown no leg of the duty | the model: a call at the report. A member who is flying is not asked |
| sick | be fit again | at rest | None | None | the model: the next day |

<!-- end of the machine -->

Invariants of a crew member:

- L4: a member is in 1 place and does 1 thing at a time. The legs of a
  member are a chain, and a member comes to another airport only on a
  leg that flies. A thing begins a day where its day before ended: an
  aircraft where its last leg landed, and a crew member where the
  member's last duty or ride ended, or at the member's base when the
  member has had no duty. The first day of a world has no day before:
  each member begins where the member's first duty begins, and the
  report of the laws has L4 as not held on that day, with the cause.
- L5: a leg that leaves has each member that its type needs. No member
  of it is sick, and each is inside the limits of the duty at the end of
  the leg. A ferry needs 2 pilots and no cabin crew.

What each move of a crew member does to things of other classes:

| Move of a crew member | The flight | The aircraft |
| --- | --- | --- |
| report, be called out | A flight of the duty has its crew. A reserve who is called gives the flight the wait for the callout, and no more | None |
| fly a leg | The flight leaves the gate with each seat of its crew filled | The aircraft takes the leg |
| ride a leg | The flight that the member rides must fly. The flight that the member is positioned for waits for the arrival and the connection | None |
| end the leg | None | None |
| call in sick | Each flight of the member's duty needs another member for the seat, or is uncovered | A ferry that the member was to fly needs another pilot |
| be released | None | An aircraft that the crew was with has no crew for a ferry |

What the model has of a member. A member has a position (captain, first
officer or flight attendant), a fleet (regional, narrow-body or
wide-body) and a crew base. The roster gives a duty members of the fleet
of its aircraft and of the base of its first station. The model has no
rating of a type: a pilot of the narrow-body fleet flies each
narrow-body type. The picture has the 3 as `Member.Position`,
`Member.Fleet` and `Member.Base`. L5 holds each seat of a leg by
position, and each member of a leg by fleet.

The rule set of a carrier. The model holds each carrier to 14 CFR part
117 and 121.467. That is the rule of a carrier of the United States, and
it is wrong for each carrier of another country (`world.Carrier.Country`):
a carrier of the European Union has ORO.FTL, and each other state has
its own rule. The limits are data. A rule set is 1 value of jetway's
`crew.Rules`: the 2 tables as functions of the report, the extension,
the rest and the hours of the look-back. `crew.Part117` is the 1 set
that the model has. The plan and the roster name it in 9 places
(`internal/dayplan`: `cut`, `ref`, `ferryDuty` and `scheduled`;
`internal/workforce`: `scheduledDutiesOf`, `rulesFor` in 2 places, the
view of a member and the snapshot). A second set is a second value, and
1 function that gives the set of a carrier. That function is not built.
The picture has the limits of each member as figures (`Member.FDP`,
`Member.Block`), from the set that the roster used: the checker needs no
change for a second set.

A reserve is called 1 time. For a member who calls in sick while the
day runs, the callout counts from the minute of the call: the leg waits
for the minutes of the 90 that are left at its time, and for none when
the call came 90 minutes or more before. For each other cause the desk
calls the reserve at the gate, at the time of the leg. A standby crew is
members on a day off: a base brings in the crews that those members
make, and no more. A leg has the reserve pilots of a base before a ferry
of its own line.

`laws.Boarding.Check` is the function of the move that flies a leg. Its
refusal is the reason of a flight that has no crew.

`laws.Sending.Check` is the function of the moves that bring a crew to
an aircraft at another airport: the reserve pilots of a ferry. A member
is at an airport because a leg that flew brought the member there,
because the member's day before ended there, or because it is the
member's crew base. A crew that is sent rides a leg of the carrier that
flies from its base to the airport of the aircraft, and reports 1 hour
before that leg. With no such leg the crew is not at the aircraft, and
the refusal is the reason of a ferry that does not fly. A crew of a
duty reports where the night left its aircraft only when the crew is
there.

The roster has the place of each member (`internal/workforce/night.go`).
`Roster.land` writes it when the day ends, and nothing else writes it.
Its 1 input is where the day left the member as it was flown. The plan
gives the roster each duty as flown when the day ends
(`dayplan.Plan.DutyEnds`): the crew is where the last leg that flew
landed, and a leg that was cancelled did not fly, also when the world
had not heard of it. A crew with no leg that flew is where it began. A
duty that begins at a
station takes the members who are at that station, of its fleet and
positions, with 600 minutes from the release to the report (14 CFR
117.25(e), law.cornell.edu/cfr/text/14/117.25; for a carrier of Europe
it is the model: ORO.FTL.235 was not read on a page, and
eur-lex.europa.eu CELEX:32014R0083, legislation.gov.uk/eur/2014/83/annex/II
and skybrary.aero/articles/rest-period refused the request). The pool of
a crew base gives a duty members only at that base. A crew base is the
hub, and each station where 2 or more lines of the carrier begin their
day and 2 or more end it: the count is the model's.

The join of a day is made 1 time, when the roster's day begins. A member
away takes the duty that ends at the member's base, and the member who
was released first is asked first. A pairing has 4 days at most, which
is the model's number: on day 4 a member takes only a duty that ends at
the member's base. A trip is a "combination of flights starting at a crew
base and returning to that crew base", and "returning crew to their base
at the end of their trip" is deadheading
(en.wikipedia.org/wiki/Crew_scheduling). A member whom no duty takes
stays for a duty of the next day from the station, or rides home: on a
flight of the carrier, then on 2 flights of the carrier, then on the
flights of any carrier with 1 connection at most, where the carrier buys
the seat.

When the plan has staffed a day the roster looks 1 day on. Each member
whom the day leaves away is held against the duties of the next day:
the rest, the limits of the member's own record with the duty of today
in it, and the days of the pairing. A position of a duty at a station
that is no base, which nobody there will fill, has a ride in from a
base on the day before, with the rest, and the member who rode in has
that duty. With no such flight the duty has no crew, the refusal of
`laws.Sending.Check` is the reason, and the desk can position a crew in
the day.

A duty at a station that is no base which lacks a member is a duty with
a position open, and not a duty with no crew: a member there called in
sick, or is over a limit. The members who are there stay on the duty.
The plan sends the member who is missing from a crew base, on a flight
of the carrier that lands 30 minutes or more before the leg, and the
leg waits 180 minutes at most (`dayplan`, `send`). The limits of the
members who wait are held from their own report.

A ride is duty and no flight time, and it is a task of the member in
the picture. A member who rides goes as far as the flights of the ride
carry the member: a flight that does not fly carries nobody, and a
flight that leaves less than 30 minutes after the flight before it
landed leaves without the member, who is then at the airport of the
connection (`workforce`, `Carried`). The plan works a leg again when
the flight that its crew rides has another time or no longer flies, and
sends nobody on a flight that the aircraft of the leg flies after the
leg (`dayplan`, `rideAgain`, `flownAfter`). A member who rides is paid as the agreement pays a
deadhead: the model, because 14 CFR 117.3 says that deadhead
transportation is duty and says nothing of pay. The picture has each member at the roster's
place, with the words "the day before ended there".

The limits, and where the model is simpler:

| Limit | The rule | The page | The model |
| --- | --- | --- | --- |
| Flight time of 1 duty | 8 hours for a report from 0000 to 0459 and from 2000 to 2359, and 9 hours from 0500 to 1959 | Table A to part 117 | The same figures (jetway, `pkg/crew`) |
| Flight duty period | 9 to 14 hours, by the hour of the report and the count of the legs | Table B to part 117 | The same table. Each of its 10 rows was held against the page |
| Extension | 2 hours before take-off. After take-off, what is needed to land | 14 CFR 117.19(a)(1) and (b)(1) | 2 hours. The desk decides at the gate, and the waits after the gate are not held against the limit |
| Reserve | A short-call reserve is on call for 14 hours at most. The duty and the time on call are the limit of Table B and 4 hours, and 16 hours at most | 14 CFR 117.21(c) | 1 kind of reserve. The callout is 90 minutes, which is the world's number. The time on call has no limit |
| Rest | 10 hours before a duty with 8 hours for sleep, and 30 hours free in the 168 before | 14 CFR 117.25(b) and (e) | The same figures, held against the history of each member |
| Hours of 28 days and of a year | Not read: 14 CFR 117.23 | None | The limits of jetway's `pkg/crew` (100 flight hours in 672 hours, 1,000 in 365 days, 60 duty hours in 168, 190 in 672) |
| Cabin crew, duty | 14 hours as scheduled, and 16, 18 and 20 hours with 1, 2 and 3 more members. A day that runs late for a cause that the carrier does not control is not over the limit | 14 CFR 121.467(b)(1), (4), (5), (6) and (14) | The same steps of 14, 16 and 18 hours. The model has no duty of 20 hours |
| Cabin crew, rest | 10 hours after a duty of 14 hours or less, which is not reduced. 12 hours after a longer duty, or 10 when 14 hours of rest follow within 24 hours | 14 CFR 121.467(b)(2), (3), (7) and (8) | 10 hours and 12 hours (jetway, `crew.Part121Cabin`). The model does not offer the rest of 10 hours after a long duty |
| Cabin crew, count | 1 member for 10 to 50 seats, 2 for 51 to 100, and 1 more for each 50 seats or part of 50 above 100 | 14 CFR 121.391(a) | The same (jetway, `crew.MinFlightAttendants`) |
| Europe | Not read: ORO.FTL.205 and ORO.FTL.235 | None | The model holds each carrier to part 117 |

Sources, each read on 31 December 2026:
[the index of part 117](https://www.law.cornell.edu/cfr/text/14/part-117),
[Table A](https://www.law.cornell.edu/cfr/text/14/appendix-Table_A_to_part_117),
[Table B](https://www.law.cornell.edu/cfr/text/14/appendix-Table_B_to_part_117),
[117.19](https://www.law.cornell.edu/cfr/text/14/117.19),
[117.21](https://www.law.cornell.edu/cfr/text/14/117.21),
[117.25](https://www.law.cornell.edu/cfr/text/14/117.25),
[121.391](https://www.law.cornell.edu/cfr/text/14/121.391) and
[121.467](https://www.law.cornell.edu/cfr/text/14/121.467). The page of
the eCFR answered with a page for robots, and was not read.

## The slot

A programme of the flow gives each flight to an airport a time at the
airport, and from it a controlled time of departure. A slot is 1 of
those times.

<!-- machine: slot / a slot of a programme -->

Class: slot. Machine: a slot of a programme. A new thing is open.

![The state machine of a slot of a programme, as a diagram. Each of its 4 states is a row: open; held; used; ended. Each of its 7 moves is a mark from the row of the state before to the row of the state after. A new thing is open. No move leaves: used; ended.](laws/a-slot-of-a-programme.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| open | be assigned | held | None | the flight can be at the airport at the time: the time is not before its time of the schedule there (L7). no other flight holds the time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program). Compression moves a flight up into a slot that nobody uses |
| held | be exchanged | held | subs | the 2 flights are of 1 carrier. each of the 2 has a slot of the programme. the flight can be at the airport at the time: the time is not before its time of the schedule there (L7). the 2 times after the exchange are the 2 times before it (L9) | the substitution of a carrier's own flights in a ground delay program: the FAA's pages were not read (faa.gov answered 403). The model: internal/dayplan, flow.go |
| held | be improved | held | ready | the slot is of a regulation that takes the message, and not of a program of the command centre of the United States. an earlier time of the regulation is free. the flight can be at the airport at the time: the time is not before its time of the schedule there (L7) | the ready message (REA) of a flight that can leave before its slot, and the slot revision that answers it: Eurocontrol's manual for the users of the flow management was not read. The model: internal/dayplan, Plan.Ready |
| held | be given back | open | None | the flight is cancelled, or has a later time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program) |
| held | be used | used | None | the flight leaves at the controlled time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program) |
| open | end with the programme | ended | None | None | the end of a programme: not read. The model: the times end, and the rate is the airport's own |
| held | end with the programme | ended | None | None | the end of a programme: not read. The model: the times end, and the rate is the airport's own |

<!-- end of the machine -->

Invariants of a slot:

- L9: an exchange exchanges. 2 flights that exchange slots have the 2
  times that they had before, and each can be at its new time. No time is
  made.
- L7, for a limit: the rate of an airport in bad weather is a limit with
  a cause. When the programme ends, the rate is the airport's own again.
  The checker does not hold this yet: it is the item "after a bad weather
  ends" of the list.

What each move of a slot does to things of other classes:

| Move of a slot | The flight |
| --- | --- |
| be assigned | The flight does not leave before the controlled time that the slot gives (L7) |
| be exchanged | Each of the 2 flights has the time of the other, and each later leg of the 2 lines is held against the new arrival |
| be given back | The flight is cancelled, or leaves later than the slot. A flight behind it can be assigned the slot |
| be used | The flight leaves the gate |
| end with the programme | Each flight that held a slot has its own time again, and the delay of the slot goes (L7) |

`laws.Swap.Check` is the function of the exchange. The plan does not ask
it yet: the exchange of the plan is in `internal/dayplan`, `flow.go`.

Sources. A ground delay program assigns slots of arrival, and each
flight has an expect departure clearance time and leaves within 5
minutes of it:
[Ground delay program](https://en.wikipedia.org/wiki/Ground_delay_program)
and the page of the
[NBAA](https://nbaa.org/aircraft-operations/airspace/tfm/tools-used-for-traffic-flow-management/ground-delay-program-gdp/),
read on 31 December 2026. The model has no window of 5 minutes: a flight
leaves at its controlled time. Not read: the substitution of a carrier's
own flights, the end of a programme, and the window of a calculated
take-off time in Europe. The pages of the FAA answered 403.

## The laws of a change

L8, L10, L11 and L12 are held with 2 pictures of the day.

- L8: `laws.Same` holds the day after a command against the day after
  the plan was made again with no news.
- L10: `laws.Same` holds the day before a trial against the day after
  it.
- L11: `laws.Same` holds 2 runs of the same commands on 2 new worlds
  against each other.
- L12: `laws.Answered` holds the answer of a command against the day
  before and after it. The answers of cancel and of retime are of the
  stream "irops".

## The coupon

This part is of the stream "irops": the coupon of a passenger, and what
each party knows of a flight's time, which is a machine of the class
notice. The code is in `internal/laws/coupon.go` and
`internal/laws/notice.go`.

### The coupon of a leg

A coupon is the right of 1 passenger to 1 leg. An electronic ticket has 1
coupon for each leg, and each coupon has a status. The carriers pass the
status to each other. Jetway keeps the status (`pkg/pnr`), and jetway's
gateway and departure control change it. The simulator asks this machine
before it asks jetway for a refund, an exchange or an offload.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> open: the ticket is issued
    open --> airport_control: take control
    open --> checked_in: check in
    airport_control --> checked_in: check in
    airport_control --> open: give back
    checked_in --> lifted: board
    checked_in --> open: offload
    lifted --> open: offload
    lifted --> flown: fly
    open --> exchanged: exchange
    airport_control --> exchanged: exchange
    open --> refunded: refund
    airport_control --> refunded: refund
    open --> suspended: suspend
    flown --> [*]
    exchanged --> [*]
    refunded --> [*]
    suspended --> [*]
```

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| open (O) | take control | airport control (A) | another carrier flies the leg | Travelport, ARPT |
| open (O) | check in | checked in (C) | the passenger holds the leg, and the flight is not cancelled | Travelport, CKIN |
| airport control (A) | check in | checked in (C) | the passenger holds the leg, and the flight is not cancelled | Travelport, CKIN |
| airport control (A) | give back | open (O) | the carrier that flies the leg gives the coupon back | the model |
| checked in (C) | board | lifted (L) | the passenger is at the gate | Travelport, LFTD |
| checked in (C) | offload | open (O) | the door is open | the model |
| lifted (L) | offload | open (O) | the door is open | the model |
| lifted (L) | fly | flown (F) | the flight has left | Travelport, FLWN |
| open (O) | exchange | exchanged (E) | the passenger holds another leg in its place | Travelport: an OPEN or ARPT coupon can be exchanged |
| airport control (A) | exchange | exchanged (E) | the passenger holds another leg in its place | Travelport: an OPEN or ARPT coupon can be exchanged |
| open (O) | refund | refunded (R) | the passenger has the right to the money by the last delay, or the fare gives it | Travelport: an OPEN or ARPT coupon can be refunded |
| airport control (A) | refund | refunded (R) | the passenger has the right to the money by the last delay, or the fare gives it | Travelport: an OPEN or ARPT coupon can be refunded |
| open (O) | suspend | suspended (S) | the flight left, and the passenger did not come | the model |

The move to suspended is the model's. The page that was read says that the
status exists: the carrier that issued the ticket has restricted the use of
the coupon. It does not say that the coupon of a passenger who did not come
goes there. Jetway's gateway (`pkg/gateway/noshow.go`) gives that status to
the coupon of the flight that left, and to the coupon of each later flight
that the carrier cancels for the passenger. It gives the status refunded in
its place when the fare has a refund. Jetway's source names a page of Delta
for agents and a decision of the Canadian Transportation Agency for this,
and neither was read here. The money: the carrier keeps the fare of a
suspended coupon (`kept` under `no_shows` on the scorecard), and pays back
the fare of a refunded one on the cost line refunds. What part of a coupon
that is not flown each carrier has is the stream "money"'s.

Flown, exchanged, refunded and suspended are ends. A coupon that is checked
in or lifted is not refunded and not exchanged: the passenger is taken off
the flight first, and the coupon is open again. The simulator once asked for
the refund first. The refund then found a coupon that was checked in, and
the passenger kept the seat with a refund on the scorecard.

What each move of a coupon does to things of other classes:

| Event | The cabin | The money | The flight |
| --- | --- | --- | --- |
| check in, board | no change: the seat was counted at the sale | none | needs the flight scheduled and its departure control open |
| offload | departure control frees the seat on the aircraft. The booking keeps the leg, and the cabin's count stays | none | needs the door open |
| fly | none | the fare of the leg is revenue from this move, and not before | needs the flight out |
| exchange | the seat of the old leg goes back to sale, and a seat of the new leg is taken. A seat on another carrier is asked for over the link | the fare stays on the leg that it was sold for. When another carrier flies the new leg, the first carrier pays it the coupon's share less the service charge | needs the old flight cancelled or its delay long, and the new flight scheduled with its check-in open |
| refund | each seat that the passenger gives up goes back to sale | the fare of the leg is on the cost line refunds | needs the flight cancelled, or the right by the delay as it is now |
| suspend | the seat flew empty. Under the policy "cancel the rest", the seats of the later flights go back to sale | the carrier keeps the fare | needs the flight out |
| take control, give back | none | the carrier that flies the leg bills the first carrier when the coupon is flown | another carrier's flight |

The functions at these joins: jetway's `Gateway.Exchange`, `Gateway.Refund`
and `Gateway.Cancel` move the coupon and the seat together. The world is
told a refund before it is made (`ReaccomWorld.Refunded`), and the stream
"money" has what follows.

Sources that were read:

- Travelport, "Electronic ticket", the table of coupon statuses
  (support.travelport.com/webhelp/formats/Content/DocProd/Eticket.htm). It
  has OPEN, ARPT, CKIN, LFTD, FLWN, EXCH, RFND, SUSP, IREG, VOID, UNVL, CLSD
  and REMV. It says that only an OPEN or ARPT coupon allows an exchange, a
  refund and a void.

Not read: IATA Resolution 722f, which has the status indicators as letters.
The letters here are those of jetway's `pkg/pnr`. Not built: void (V),
irregular operations (I), unavailable (U), closed (Z) and the exchange
against a flight interruption manifest (G). The simulator makes none of
those moves. A passenger whom the carrier moves for its own cause has an
exchanged coupon and a new ticket.

### The passenger of a disrupted leg

A passenger whose flight is cancelled, or is delayed long enough for the
money back, is in 1 of 4 states. The state is a view of the booking and of
the coupon. It is the state that the carrier's list of the flight has for
the passenger's booking (`host.Moved`, `host.DelayedParty`).

| State | The booking | The coupon of the leg |
| --- | --- | --- |
| on the flight | holds the leg, and no pass has tried it | open |
| moved | holds other flights in its place | exchanged, and a new coupon that is open |
| left | holds the leg, and a pass found no flight | open |
| refunded | holds nothing in its place | refunded |

```mermaid
stateDiagram-v2
    direction LR
    [*] --> on_the_flight: the flight is cancelled, or its delay is long
    on_the_flight --> moved: move
    on_the_flight --> left: find no flight
    on_the_flight --> refunded: refund
    left --> moved: move
    left --> on_the_flight: put back
    moved --> refunded: refund
    refunded --> [*]
```

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| on the flight | move | moved | the flight is cancelled, or its delay gives the right; a way with room under the carrier's policy | Regulation (EC) 261/2004, Article 8(1)(b) |
| on the flight | find no flight | left | the flight is cancelled; a pass tried each way of the policy | the model |
| on the flight | refund | refunded | the delay as it is now gives the right to the money; the coupon is open | Regulation 261, Article 6(1)(iii); 14 CFR 260.2 |
| left | move | moved | a later pass finds a way | Regulation 261, Article 8(1)(b) |
| left | put back | on the flight | the flight is reinstated | the model |
| moved | refund | refunded | the passenger declines the new flights; no coupon of them is flown or at another carrier's airport | Regulation 261, Article 8(1)(a); 14 CFR 260.2, automatic refund |

A passenger who is moved and asks for another flight stays moved. A
passenger who is on a flight that is put back stays on the flight, and
flies.

A passenger who was moved holds the new flight when the cancelled flight is
put back. The exchange is an end of the old coupon: the old seat went back
to the cabin when the passenger was moved, and it is for sale when the
flight flies again. The carrier does not move the passenger back. A
passenger who then asks for another flight is given the next way with room
under the carrier's policy, and the flight that was put back is 1 of those
ways. No page that was read has a rule for this: it is the model's.

What each move of a passenger does to things of other classes:

| Event | The coupon | The cabin | The money | The flight |
| --- | --- | --- | --- | --- |
| move | the old coupon is exchanged, and a new ticket has an open coupon for each new leg | the old seat goes back, and a seat of each new leg is taken | when another carrier flies the passenger, the first carrier pays it the share of the cancelled leg less the service charge | needs the new flight scheduled, and its check-in open for 45 minutes more |
| find no flight | stays open | none | the scorecard counts the fare as paid back in full, and no coupon is refunded: the stream "money" has that join | needs the flight cancelled |
| refund | refunded | each seat that the passenger held in its place goes back to sale | the fare of the leg is on the cost line refunds | needs the flight cancelled, or the right by the delay as it is now |
| put back | stays open | the flight is for sale again | the refunds of the passengers who were left go | the event reinstate of the flight |

Invariants:

- **C1. The states add up.** At each moment, the passengers of a cancelled
  flight in the carrier's own book are the passengers on the flight, moved,
  left and refunded, and no count is below 0.
- **C2. A passenger is counted 1 time.** A flight that is cancelled, put
  back and cancelled again has each passenger that it had at either time 1
  time. A passenger who was moved the first time is not counted again. A
  passenger who bought a seat after the flight came back is counted.
- **C3. A right follows the last time.** A refund for a delay needs the
  right by the delay as it is now. When the delay grows, each passenger who
  holds the flight answers again. When the delay falls under the limit, a
  passenger who has not answered has no refund.
- **C4. A passenger is owed 1 time.** The law counts 1 delay for a
  passenger: the delay at the final destination of the booking. The line
  passenger rights has a passenger in 1 sum only. A passenger who missed a
  connection because a flight was late is in the sum of the missed
  connections, and is not in the sum of that flight.

What a passenger is owed, as the pages have it:

| Rule | Where | The model |
| --- | --- | --- |
| Care after a delay of 2, 3 or 4 hours of the departure, by distance. The money back when the delay is 5 hours or more. A hotel when the departure is on the next day | Regulation 261, Article 6(1) (legislation.gov.uk/eur/2004/261/article/6/adopted) | `internal/rights`: `careAfter`, and `RefundRight` from 300 minutes of the departure |
| No compensation for a cancellation that is told 2 weeks before. With less than 7 days, none when the new flight leaves no more than 1 hour early and lands less than 2 hours late | Regulation 261, Article 5(1)(c) (article/5/adopted) | `internal/rights`: the third case only, because the world cancels on the day |
| 250, 400 or 600 euros by distance, and half when the new flight lands no more than 2, 3 or 4 hours late | Regulation 261, Article 7(1) and 7(2) (article/7/adopted) | `internal/rights`: `compensation`, and the half |
| The choice of the money back in 7 days, another flight at the earliest opportunity, or another flight at a later date | Regulation 261, Article 8(1) (article/8/adopted) | the answers refund, accepted and another flight |
| A flight is significantly delayed when it arrives 3 hours or more late on a domestic itinerary, or 6 hours or more on an international one. An automatic refund is one that the carrier gives with no request, when the passenger rejected the alternative or had none | 14 CFR 260.2 (law.cornell.edu/cfr/text/14/260.2) | `internal/rights`: `RefundRight` from 180 or 360 minutes of the arrival |
| 400, 700 or 1,000 Canadian dollars at a large carrier for an arrival 3, 6 or 9 hours late, and 125, 250 or 500 at a small one, when the passenger was told 14 days or less before, for a cause within the carrier's control that is not required for safety. Another carrier's flight when the carrier cannot give its own within 9 hours of the first departure. The money back when the new flight does not meet the passenger's needs | Canadian Transportation Agency, "Flight delays and cancellations" (protection-passager-passenger.otc-cta.gc.ca) | `internal/rights`: the regime `Canada` since 31 December 2026, for a flight to, from or within Canada and for a flight of a Canadian carrier. The amounts are the page's. 3 numbers are the model's, because the page does not have them: the money back from a departure 3 hours late, a meal from 2 hours, and each carrier as a large one. The page does not say which flights the rules cover |

Not read: the compensation for an arrival 3 hours late under Regulation 261
is from the Court of Justice's judgment in Sturgeon, and the page of the
judgment was not read. Not read: IATA Resolution 735d, for a passenger whom
a carrier moves to another carrier. Not read: Canada's regulations
themselves, the agency's page on food, drink and a hotel, and what Canada
owes a passenger who is denied boarding. Not built: the other carrier's
flight after 9 hours under Canada's rules. The carrier's own policy of
reaccommodation decides how far a passenger goes.

A passenger with 1 booking of 2 flights, when the first flight lands late
and the passenger misses the second:

| Rule | Where | The model |
| --- | --- | --- |
| The final destination is the destination on the ticket, or the destination of the last flight when the flights connect directly. Compensation is owed to a passenger on directly connecting flights who is at the final destination 3 hours late or more. A delay at the departure is not a condition: the first flight of the judgment left about 2 hours and 30 minutes late, and the passenger was at the final destination 11 hours late | Regulation 261, Article 2(h), as the judgment quotes it, and the Court of Justice in Folkerts, C-11/11, paragraphs 33 to 35 and the ruling (eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62011CJ0011) | `owedMisconnect` in `internal/sim/airline.go`: the delay is the wait for the carrier's next flight over the pair of the missed flight, and the cause is the first flight's |
| The distance is from the first point of departure to the final destination by the great circle, and not the distance flown | The Court of Justice in Bossen, C-559/16, the ruling (eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62016CJ0559) | the tariff's distance between the first airport and the last, and the sum of the 2 flights where the tariff has none |
| The flights are of 1 reservation. Nothing is owed to a passenger who misses the flight because of a delay at a security check | The European Union's page "Air passenger rights" (europa.eu/youreurope/citizens/travel/passenger-rights/air/index_en.htm) | the counter gives a passenger who connects 1 arrival of the same carrier, and the world has no delay at a security check for that passenger |
| The compensation is by how late the passenger arrived at the final destination airport | Canadian Transportation Agency, "Flight delays and cancellations" (protection-passager-passenger.otc-cta.gc.ca) | `owedMisconnect`, with Canada's amounts for 3, 6 and 9 hours |
| A delay is significant by the arrival at the destination airport of the itinerary: 3 hours or more on a domestic itinerary, and 6 hours or more on an international one. An itinerary with more connection points is a significant change too. The right is to the money back, and the rule gives no compensation | 14 CFR 260.2 (law.cornell.edu/cfr/text/14/260.2) | no compensation. The meal after a wait of 3 hours is the model's, as for a delayed flight |

The line passenger rights has 2 sums for a flight that lands late. C4 says
which passengers each sum keeps:

| Sum | Passengers | Owed by |
| --- | --- | --- |
| The late flight's own (`owedHere`, `madeCost`) | the passengers that the flight carried, less those who missed a connection off it. Those who made their next flight are owed the care only | the flight's own delay. For a flight that lands at another airport, the time at which the passengers are at their own airport |
| The missed connections (`misconnectCost`) | each passenger who missed a flight because the flight before it was late | the delay at the final destination of the booking |

An example, which is the test
`TestAPassengerWhoMissesAConnectionIsOwedOnce`. A flight of 430 km under
Regulation 261 lands 3 hours late with 40 passengers. 17 of them miss the
next flight, and are at the final destination 400 minutes late. Each of the
23 is owed 250 euros and a meal: 28,500 cents. Each of the 17 is owed 400
euros and a meal, for a booking of more than 1,500 km in the Community:
44,700 cents. The line is 1,415,400 cents. Before 1 January 2027 the first
sum had each of the 40, and the line was 1,899,900. The same flight under
Canada's rules, with 14 who miss, is 26 at 30,700 and 14 at 52,600:
1,534,600 cents. Under the rule of the United States, with 5 who miss, each
of the 40 is owed 1 meal: 60,000 cents.

Why the passenger missed the flight decides what is owed. The counter
keeps it for each passenger whom it counts as a missed connection
(`host.Missed`): the minutes by which the first flight was late, and the
room of the connection, which is the minutes that it had over the minimum
connecting time with the minutes by which the next flight left late. A
first flight that is late by no more than the room left the passenger the
minimum connecting time, and its delay is not the cause.

| Why | Regulation 261 | Canada | United States | The model |
| --- | --- | --- | --- | --- |
| The first flight is on time | No compensation for a passenger who misses a connection because of a delay at a security check, or who is not at the gate at the boarding time (the Commission's guidelines, C/2024/5687, section 4.4.8, eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=OJ:C_202405687; the page "Air passenger rights"). No page that was read has the care | The agency's guide "Flight delays and cancellations" does not have this case (otc-cta.gc.ca/eng/publication/flight-delays-and-cancellations-a-guide) | 14 CFR 260.2 is for a delay or a change that the carrier made | The cause `rights.NoDisruption`: the next flight, the meal and the hotel under Regulation 261, and nothing under the other 2 rules |
| The first flight is late by no more than the room | No page that was read has this case | No page that was read has this case | No page that was read has this case | As for a first flight that is on time: the passenger had the minimum connecting time |
| The first flight is late by more than the room, for the carrier's cause | Compensation by the delay at the final destination, 3 hours or more, and care (Folkerts; the guidelines, section 4.4.8) | Compensation by the arrival "at the destination that is indicated on the original ticket" (SOR/2019-150, section 19(1)(a)(i), gazette.gc.ca/rp-pr/p2/2019/2019-05-29/html/sor-dors150-eng.html). Food and drink after a wait of 2 hours, and a hotel for a night (the agency's guide) | No compensation. The money back for a passenger who does not travel (14 CFR 260.2) | The cause of the first flight's delay. The meal under the rule of the United States is the model's |
| The same for weather, air traffic control or the airport | No compensation. The delay of an extraordinary circumstance is taken off the delay (the guidelines, section 3.3.3). Care is owed | No compensation, and no food or hotel: the assistance is not owed for a cause outside the carrier's control. A later disruption that an earlier one causes is outside its control too (sections 10(2) and 11(2), in Annex A of the agency's guide) | Nothing | A cause that the carrier did not control: the care of Regulation 261 only |

Not read: the pages of the Department of Transportation of the United
States on what a carrier gives for a delay that it controls (the server
gave 403). Not read: a page that says what a carrier owes, in care, to a
passenger who had the minimum connecting time.

The cause of a delay is the cause of the event that began it
(`internal/sim/cause.go`). A leg is late by minutes of its own, by the
minutes of a slot, by the minutes that it waits for its aircraft and by the
minutes that it waits for a crew off another aircraft. The minutes of a
late aircraft have the causes of the delay of the leg that the aircraft
flew before, in the same shares, back to the first leg of its day. The
cause that the law weighs is the cause of the most minutes: weather or air
traffic control when their minutes are no fewer than the carrier's.

| Rule | Where | The model |
| --- | --- | --- |
| A delay "that is directly attributable to an earlier delay or cancellation" outside the carrier's control is outside its control too, if the carrier took all reasonable measures to mitigate the earlier one. The same for a cause within its control that safety requires | Canada, SOR/2019-150, sections 10(2) and 11(2) (gazette.gc.ca/rp-pr/p2/2019/2019-05-29/html/sor-dors150-eng.html) | The minutes of a late aircraft and of a late crew have the causes of the leg that brought them. Not built: the condition of the reasonable measures |
| A carrier may rely on an extraordinary circumstance "which affected a previous flight which it operated using the same aircraft", with a direct causal link to the delay of the later flight. The judgment does not say that the flight is the one before: an aircraft flies several flights in 1 day | The Court of Justice in Transportes Aereos Portugueses, C-74/19, paragraphs 51 to 55 and the ruling, point 2 (eur-lex.europa.eu/legal-content/EN/TXT/HTML/?uri=CELEX:62019CJ0074) | The legs of the same aircraft, back to the first of its day. The minutes of a late crew stay the carrier's under Regulation 261 |
| The delay of an extraordinary circumstance is taken off the delay of the flight, and the 3 hours are of the rest | The Commission's guidelines, C/2024/5687, section 3.3.3 | Not built: the cause of the most minutes decides |
| A movement message gives the minutes of each delay code. Code 93 is "aircraft rotation, late arrival of aircraft from another flight or previous sector", and code 95 the wait for a crew from another flight | en.wikipedia.org/wiki/IATA_delay_codes. Not read: IATA's manual, AHM 730 and 780 | `dayplan.Flight`: `LateAircraft` and `LateCrew` |
| The on-time record of the United States has the minutes of a late aircraft as a column of their own, beside the carrier's, the weather's, the air system's and security's | The columns of the record, as `internal/world/replay.go` reads them. Not read: the page of the Bureau of Transportation Statistics that explains them (403) | The model gives those minutes their first cause |

The delay that the day draws for a flight has a cause (`drawCause` in
`internal/sim/sim.go`). The plan keeps the drawn minutes and their cause
with the flight (`dayplan.Flight`: `Drawn`, `DrawnCause` and `OwnBy`). The
cause is 1 of the 4 causes of the on-time record of the United States that
are not the late aircraft (14 CFR 234.4), in the shares of the record's
minutes for November 2025 (data/bts, 630,188 flights): the carrier 49.1 in
100, the air system 43.1, weather 7.5 and security 0.2. With the late
aircraft the record's minutes are 29.8, 26.2, 4.6 and 0.1, and 39.3 for the
late aircraft. The draw is of the flight and the date, so a day has the
same causes in each run. The minutes of a flight's own beyond the drawn
ones are the carrier's: a wait for passengers, a new time. The model: the
record of the United States, for each flight of the world. No page with the
shares of another region was read.

| | The record, each leg | The record, the first leg of an aircraft's day | The draw |
| --- | --- | --- | --- |
| Flights that leave late by 1 minute or more, in 100 | 34.0 | 21.2 | 21 |
| By 15 minutes or more | 19.7 | 10.9 | 11 |
| By 45 minutes or more | 9.9 | 5.8 | 6 |
| By 120 minutes or more | 3.1 | 2.2 | 2 |
| The minutes of a late flight | 46.0 | 48.5 | 43.4 |
| The minutes of each flight | 15.6 | 10.3 | 9.1 |

The record has each cause, and the late aircraft with them. The draw is
the part that no mechanism of the plan makes, so its sizes are those of the
first leg of an aircraft's day, which waits for no aircraft (153,673 first
legs in the record). The plan makes the late aircraft of the later legs,
the late crew, the slots, the runway's rate, the de-icing, the night rules
and the defects. Until 1 January 2027 the draw had 38, 19, 6 and 1 flights
in 100: the record's delay of each leg, with the late aircraft in it, and
the plan added the late aircraft a second time. The draw has no delay of
more than 4 hours, so a late flight is 43.4 minutes late where the record's
first leg is 48.5.

The causes of the record are of the delay at the arrival. Of the minutes
that are not of a late aircraft, the flights that left 15 minutes late or
more have 54.5 in 100 for the carrier, 36.7 for the air system, 8.6 for
weather and 0.2 for security. The flights that left less than 15 minutes
late and came in 15 late have 14.7, 84.7, 0.6 and 0.0: the minutes that a
flight loses after the gate are the air system's. They are 8.4 in 100 of
the minutes of the record. The draw has the shares of the 2 together,
because the plan has no draw of the flown time yet.

A party that reads the movement message of a departure has the cause that
the law has. The message gives the parts of the delay, each with its delay
code and its minutes: the 2 parts of the most minutes in the element DL,
and the others in EDL (`internal/host/delaycodes.go`; jetway's `pkg/mvt`
has both elements). The codes are IATA's, as the page
en.wikipedia.org/wiki/IATA_delay_codes has them. Not read: IATA's manual,
AHM 730 and 780.

| Code | The page's words | The part of the delay in the plan |
| --- | --- | --- |
| 99 MX | Miscellaneous, not elsewhere specified | The minutes that the day drew with the carrier's cause. The draw names no event |
| 81 AT | ATC restriction en-route or capacity | The minutes that the day drew for the air system, and a slot that is not for weather and not at the destination |
| 83 AE | ATC restriction at destination | A slot at the destination |
| 84 AW | ATC restriction due to weather at destination | A slot for weather |
| 71 WO | Departure station (weather) | The minutes that the day drew for weather |
| 85 AS | Mandatory security | The minutes that the day drew for security |
| 96 RO | Operations control | The minutes of the carrier's new time |
| 91 RL | Passenger or load connection, awaiting load or passengers from another flight | The minutes that the desk held the departure for its connections |
| 93 RA | Aircraft rotation, late arrival of aircraft from another flight or previous sector | `LateAircraft` |
| 95 RC | Crew rotation, awaiting crew from another flight | `LateCrew` |
| 41 TD | Aircraft defects | The wait for the work on a defect |
| 75 WI | De-icing of aircraft | `DeIce` |
| 87 AF | Airport facilities, parking stands | A remote stand |
| 88 AD | Restrictions at airport of destination | The hold for a night rule |
| 89 AM | Restrictions at airport of departure | The tower's hold at the gate |

A reader has the weather for the codes 71 to 77, the air system for 81 to
89, and the carrier for each other code but 93, 94 and 95. Those 3 do not
say what began the delay: the reader asks the message of the flight that
brought the aircraft or the crew, as the law looks back. A flight of a
recorded day sends the codes of its record. Until 1 January 2027 each delay
of a drawn day had the code 93.

An example, which is the test
`TestADelayHasTheCauseOfTheEventThatBeganIt`. A slot of air traffic control
holds the first leg of an aircraft for 90 minutes. The second leg and the
third wait 90 minutes for the aircraft. A passenger misses a connection off
the third leg. The cause is air traffic control: Regulation 261 owes the
meal, and Canada's rules and the rule of the United States owe nothing.
Before 1 January 2027 the cause was the carrier's, because the third leg
has no slot of its own: 400 euros and the meal, or 700 Canadian dollars
and the meal, for a passenger who is 400 minutes late at the final
destination.

A passenger whose first flight is cancelled is on the list of that flight,
and the sum of the cancelled flight has what the passenger is owed. The
counter of the next flight counts the passenger as a missed connection only
when the cancelled flight is a flight of the passenger's booking, and the
sum of the missed connections has nothing for a passenger with no flight. A
passenger whom the counter's draw gives a cancelled arrival that is not of
the booking was not on that flight: the passenger does not connect, and
comes for the departure.

A passenger who connects off a late flight and makes the next flight is at
the final destination with the next flight. The compensation is by the
delay there, and the sum of the next flight has the passenger for it. The
flight that came late owes the passenger the care of its own delay, and no
compensation (`owedMade` in `internal/sim/airline.go`). The counter keeps
the parties that made a connection as it keeps those that missed
(`host.Tenant.Made`). The desk that holds a departure counts a passenger
whom its wait brings by the same function, so the desk and the scorecard
have 1 answer. The counter draws the arrival that a passenger connects off:
that arrival is not a flight of the passenger's booking, but for a
cancelled arrival.

Not read: Article 2(h) of Regulation 261 on a page of the regulation: the
judgment quotes it. Not read: Canada's regulations themselves on a
passenger with connecting flights. No rule of the United States for a meal
or a hotel after a missed connection was found: 14 CFR 260.2 has none.

### What a party knows of a flight's time

A flight has 1 time of departure and 1 time of arrival at a moment. The
carrier tells 4 kinds of party a time: its departure control, each
distribution system that sells the flight, each partner that sells the
flight under its own code, and each booking of its own book that has a
contact. Each of them holds the schedule's time until it is told another.
The class of this machine is the flight: the thing is 1 flight as 1 party
knows it.

```mermaid
stateDiagram-v2
    direction LR
    [*] --> holds_the_schedule
    holds_the_schedule --> holds_a_new_time: tell a time
    holds_a_new_time --> holds_a_new_time: tell a time
    holds_the_schedule --> knows_it_is_cancelled: tell the cancellation
    holds_a_new_time --> knows_it_is_cancelled: tell the cancellation
    knows_it_is_cancelled --> holds_the_schedule: tell that it flies again
```

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| holds the schedule | tell a time | holds a new time | the time is another one than the schedule's; the flight has not left | the status TK of a segment: "Confirmed seg – Timings Changed" (Travelport, Galileo air status codes) |
| holds a new time | tell a time | holds a new time | the time is another one than the party holds; the flight has not left | the same |
| holds the schedule | tell the cancellation | knows it is cancelled | the world has heard the cancellation | the status UN, "Unable – Service not Provided"; Regulation 261, Article 5(4) |
| holds a new time | tell the cancellation | knows it is cancelled | the world has heard the cancellation | the same |
| knows it is cancelled | tell that it flies again | holds the schedule | the flight is reinstated | the model |

What each telling does to things of other classes:

| Event | The flight | The passenger and the coupon | The cabin and the money |
| --- | --- | --- | --- |
| tell a time | follows the event retime, or wait for connections, of the flight, or a move of its time that the plan made | each passenger who holds the flight has the rights of the new time (C3), and answers again when the delay grew | none by itself. A passenger who then takes the money or another flight moves a coupon |
| tell the cancellation | follows the event cancel of the flight | each passenger of the flight is a passenger of a disrupted leg | the flight is closed for sale |
| tell that it flies again | follows the event reinstate | each passenger who was left is on the flight again | the flight is for sale again |

1 function makes each telling of a time: `host.Tenant.TellTime`. The retime
lever, the ground timetable 125 minutes before a departure, a wait for
connecting passengers, a hold for a defect and a flight that is put back
call it. The carrier's reservation system hears each minute of the world,
and tells the parties of a flight whose time in the plan is another one
than they hold.

A cancellation and a reinstatement move each party's record since 31
December 2026. The messages go out from the world's own code
(`announceCancellation`, `announceReinstatement`), which tells the carrier's
airport last, and the record moves then (`toldCancelled`,
`toldFliesAgain`). A distribution system's segment keeps its times through
the statuses UN and TK. So a party that held another time than the
schedule's holds that time again when the flight is put back, and the
carrier tells it the time of now in the same step. While a flight is
cancelled, a telling of a time is refused.

A telling of the time that the party holds is refused: nothing is sent 2
times. That refusal is the answer "nothing changed" of a retime that asks
for the time that the flight has. A flight that is put back with a delay is
told to fly again, and is then told its time.

Invariants:

- **N1. 1 time.** After the carrier tells 1 party a time, each party of
  the 4 kinds holds that time. A command of a seat tells the time that it
  gave, to the minute. When the plan moves the time with no command, the
  carrier tells it when it is a change of status: 30 minutes or more from
  the time that the parties hold, later or sooner. 14 CFR 259.8(a) has a
  delay of 30 minutes or more as a change in the status of a flight, and
  has the carrier tell it within 30 minutes (law.cornell.edu/cfr/text/14/259.8).
  A party that holds a time 30 minutes or more from the time that the
  flight has in the day's plan, when another party was told, is a
  violation. A cancellation is a telling too: the departure control,
  distribution and the partner of a flight that the world has heard is
  cancelled know of it, and none of them has a flight that flies as
  cancelled. A booking with no contact, or one whose passenger refused to
  give a contact, cannot be told. It is counted as not reached, and it is
  no violation. A booking that is made after the last telling is not told
  until the time moves again: that is a known limit.
- **N2. The time moves both ways.** A time that is told can be later than
  the time before or sooner. A carrier that shortens a delay tells each
  party the sooner time.
- **N3. An answer has the time.** The answer of a command that changes the
  time of a flight has the time that each party now holds, and it is the
  time of the day's plan.

Sources that were read:

- Travelport, "Galileo air status codes"
  (support.travelport.com/webhelp/GWS/Content/XML_Select_Web_Service/Codes/galileo_air_status_codes.htm):
  HK is "Holds Confirmed", TK is "Confirmed seg – Timings Changed", UN is
  "Unable – Service not Provided", UC is "Unable – Segment Closed" and HX
  is "Cancelled – Inventory Adjusted".
- Regulation 261, Article 5(4): the carrier has the burden of proof of
  whether and when it told a passenger of a cancellation.

Not read: the Standard Schedules Information Manual of IATA, which has the
ad hoc schedule message with the action TIM, and the Airport Handling
Manual 780, which has the movement message. Jetway's `pkg/ssim` has the
message. No rule that was read says how soon a carrier tells a passenger a
new time. The model tells each party in the minute in which the time moves.

### What these machines need of the flight's machine

The commands of a seat that this part works on are events of the day of
a flight (`laws.FlightDay`, in `flight.go`). The function `askFlight` of
`internal/sim/laws.go` asks that machine, with the 1 reader of the state
of a flight, `Sim.flightState`. The table below is the needs of those
events in the words of this part.

A retime of a flight that is uncovered is the move "get an aircraft and a
crew". A new time is 1 way to cover a flight: the flight then has an
aircraft and a crew at that time, and the time is a fact of the move. The
table of the flight has 1 way from uncovered to scheduled, and no second
move with the name retime.

| State | Event | To | Needs |
| --- | --- | --- | --- |
| scheduled, uncovered | cancel | cancelled | the flight has not left. "Already cancelled" is the refusal of a flight that is cancelled, and of no other |
| scheduled, uncovered | retime | scheduled | the time asked is not before the schedule, the present, the record of a recorded day, the slot, the aircraft and the crew, and it is less than 24 hours after the schedule: a flight that leaves later is no flight of its day. The plan flies the flight at that time. The refusal has what holds the flight and the soonest time, or the latest time. A flight that the plan holds cancelled for a cause that the plan does not take back is not retimed |
| scheduled | wait for connections | scheduled | 20 minutes at the most, before the counter's last wave; the flight holds no slot. The wait makes no leg later by more than its minutes, and cancels none |
| scheduled | substitute | scheduled | departure control has the flight open; the carrier has a smaller type |
| cancelled | reinstate | scheduled | the record of the day did not cancel it; its aircraft and a crew are there; it leaves 45 minutes or more from the present |
| out, off, on, in, diverted | none of these | | a flight that has left is not cancelled, retimed or substituted |

The plan's side of the events retime and wait for connections is in
`internal/dayplan/retime.go`: `Plan.Retime` and `Plan.Wait`. Each is a trial
with the plan's lock held, and the plan is as it was after a refusal.

## The cabin

The part of the cabin is in [laws-cabin.md](laws-cabin.md), of the stream
"day": the count of a cabin and of its classes (L14).

## The share

The part of the share is in [laws-money.md](laws-money.md), of the stream
"money": the money of a coupon, the pool of a joint venture, and the fare
of a kind of passenger.

## The machines of the coupon and of the notice, as the code has them

The part of the coupon above has its tables in the words of its stream.
The tables and the diagrams here are written from the code, and the test
of this page holds them.

<!-- machine: coupon / the coupon of a leg -->

Class: coupon. Machine: the coupon of a leg. A new thing is open.

![The state machine of the coupon of a leg, as a diagram. Each of its 8 states is a row: open; airport control; checked in; lifted; flown; exchanged; refunded; suspended. Each of its 13 moves is a mark from the row of the state before to the row of the state after. A new thing is open. No move leaves: flown; exchanged; refunded; suspended.](laws/the-coupon-of-a-leg.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| open | take control | airport control | None | another carrier flies the leg | Travelport, Electronic ticket, the coupon statuses: ARPT |
| open | check in | checked in | None | the passenger holds the leg. the flight is not cancelled | Travelport, Electronic ticket, the coupon statuses: CKIN |
| airport control | check in | checked in | None | the passenger holds the leg. the flight is not cancelled | Travelport, Electronic ticket, the coupon statuses: CKIN |
| airport control | give back | open | None | the carrier that flies the leg gives the coupon back | the model |
| checked in | board | lifted | None | the passenger is at the gate | Travelport, Electronic ticket, the coupon statuses: LFTD |
| checked in | offload | open | None | the door is open | the model |
| lifted | offload | open | None | the door is open | the model |
| lifted | fly | flown | None | the flight has left | Travelport, Electronic ticket, the coupon statuses: FLWN |
| open | exchange | exchanged | reaccommodate | the passenger holds another leg in its place | Travelport, Electronic ticket, the coupon statuses: an OPEN or ARPT coupon can be exchanged |
| airport control | exchange | exchanged | reaccommodate | the passenger holds another leg in its place | Travelport, Electronic ticket, the coupon statuses: an OPEN or ARPT coupon can be exchanged |
| open | refund | refunded | None | the right to the money by the last delay, or by the fare | Travelport, Electronic ticket, the coupon statuses: an OPEN or ARPT coupon can be refunded |
| airport control | refund | refunded | None | the right to the money by the last delay, or by the fare | Travelport, Electronic ticket, the coupon statuses: an OPEN or ARPT coupon can be refunded |
| open | suspend | suspended | None | the flight left, and the passenger did not come | Travelport, Electronic ticket, the coupon statuses: SUSP |

<!-- end of the machine -->

<!-- machine: coupon / the passenger of a disrupted leg -->

Class: coupon. Machine: the passenger of a disrupted leg. A new thing is on the flight.

![The state machine of the passenger of a disrupted leg, as a diagram. Each of its 4 states is a row: on the flight; moved; left; refunded. Each of its 6 moves is a mark from the row of the state before to the row of the state after. A new thing is on the flight. No move leaves: refunded.](laws/the-passenger-of-a-disrupted-leg.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| on the flight | be moved | moved | reaccommodate | the flight is cancelled, or its delay gives the right. a way with room under the carrier's policy | Regulation (EC) 261/2004, Article 8(1)(b) |
| on the flight | find no flight | left | None | the flight is cancelled. a pass tried each way of the policy | the model |
| on the flight | refund | refunded | None | the delay as it is now gives the right to the money. the coupon is open | Regulation 261, Article 6(1)(iii); 14 CFR 260.2 |
| left | be moved | moved | reaccommodate | a later pass finds a way | Regulation 261, Article 8(1)(b) |
| left | put back | on the flight | reinstate | the flight is reinstated | the model |
| moved | refund | refunded | None | the passenger declines the new flights. no coupon of them is flown or at another carrier's airport | Regulation 261, Article 8(1)(a); 14 CFR 260.2, automatic refund |

<!-- end of the machine -->

<!-- machine: notice / what a party knows of a flight's time -->

Class: notice. Machine: what a party knows of a flight's time. A new thing is holds the schedule.

![The state machine of what a party knows of a flight's time, as a diagram. Each of its 3 states is a row: holds the schedule; holds a new time; knows it is cancelled. Each of its 6 moves is a mark from the row of the state before to the row of the state after. A new thing is holds the schedule.](laws/what-a-party-knows-of-a-flights-time.svg)

| From | Event | To | By the command | Needs | Source |
| --- | --- | --- | --- | --- | --- |
| holds the schedule | tell a time | holds a new time | retime | the time is another one than the schedule's. the flight has not left | the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes) |
| holds a new time | tell a time | holds a new time | retime | the time is another one than the party holds. the flight has not left | the segment status TK, Confirmed seg - Timings Changed (Travelport, Galileo air status codes) |
| holds the schedule | tell the cancellation | knows it is cancelled | cancel | the world has heard the cancellation | the segment status UN; Regulation (EC) 261/2004, Article 5(4) |
| holds a new time | tell the cancellation | knows it is cancelled | cancel | the world has heard the cancellation | the segment status UN; Regulation (EC) 261/2004, Article 5(4) |
| knows it is cancelled | tell that it flies again | holds the schedule | reinstate | the flight is reinstated. the party held the schedule's time | the model |
| knows it is cancelled | tell that it flies again at the time that it held | holds a new time | reinstate | the flight is reinstated. the party held another time than the schedule's | the model |

<!-- end of the machine -->

## The picture and the walk

`internal/sim/laws.go` makes the picture of a carrier's day from the
plan, the roster and the clock: each leg with its aircraft, its airports
and its times, and each crew member with the legs that the member works
or rides. `laws.Check` holds 1 picture against L1 to L7.

`TestTheWorldObeysTheLaws` is the walk. It boots a world of 1 carrier, 5
aircraft of 2 types, 20 flights and 2 crew bases, with a ground delay
program. It gives the world sequences of the commands that a seat and
the autopilot have, from a seed. After each command it holds the day
against the laws and the machines. It flies each sequence 2 times for
L11. A sequence that breaks a law is made shorter and printed with its
seed.

| Setting | Meaning | Default |
| --- | --- | --- |
| `LAWS_SEQS` | The count of the sequences | 8 |
| `LAWS_LEN` | The commands of each sequence | 12 |
| `LAWS_SEED` | The first seed | 1 |
| `LAWS_FOR` | A time, as `60s`: the walk goes on for that long | None |
| `LAWS_TABLE` | With `1`, the walk counts each violation and fails for none | None |
| `LAWS_SAY` | With `1`, the walk prints each command and its answer | None |

## The laws in the report of a running world

`/invariants.json` has a list `laws`. For each law it has the count of
the things that were held against it (`checked`), the count of those
that break it (`breaches`), the first of them (`first`) and the first 3
(`firsts`). L1 to L7 are held on the picture of each carrier at the
present.

A seat reads what N1 is held on for 1 flight: the tool `times_held` and
the page of the operations centre give the time that each party holds,
beside the times of the plan, also when no law is broken.

A seat reads the laws of its own carrier: C1, N1 and L1 to L7. The
operations centre has them (`/carrier/<code>/noc`, under `laws`), its
page has a table with 1 row for each law, and the tool `laws` gives the
same list. With `world` true the tool gives the list of
`/invariants.json`, for the operator.

A recorded day is not held to L4, L5 and L7. The record of the day has
the times of each leg and the aircraft that flew it. It does not say who
flew a leg or which slot the leg had. The crews of a recorded day are
the model's pairing of the schedule, and the slots are the model's. The
plan flies each leg at the minute of the record, and makes no decision
for a crew or for a slot on such a day. For those 3 laws the report has
the things of a recorded day as `not_held`, with the cause in
`why_not_held`. They are not in `checked` and not in `breaches`. L1, L2,
L3 and L6 are held on a recorded day: the record says which aircraft
flew each leg, and when.

The limits of a pilot are held at the desk's decision on a leg, before
the leg leaves (14 CFR 117.11(a)). The flying of a pilot at a leg is each
leg before it as it was flown, and the leg as the desk had it at the
gate. A wait that comes after the decision, for the runway, in the air
or for a gate, is in the flying when the next leg is decided. Such a
wait can take a pilot over the limit on the last leg, and 117.11(b) lets
it. Source: law.cornell.edu/cfr/text/14/117.11.

The time of a leg is 1 function, in `internal/equipment/block.go`. The
minutes in the air are the route, 1.05 of the great circle, at the speed
of the type, with no wind. The least block of a leg (L3) is those
minutes, as whole minutes and no less, and 16 minutes on the ground at
the 2 ends (`LeastBlock`). Dispatch reads the minutes in the air for the
fuel of the route. The block of a schedule is the least block and an
allowance of 14 minutes for a leg of less than 800 km and 24 for a
longer one (`ScheduledBlock`): it is never under the least. The
allowance is the model's. en.wikipedia.org/wiki/Schedule_padding says
that airlines schedule about 110 per cent of the expected flight time.

Not held yet: the compiler does not read the 1 function. It gives each
type a block at 820 km an hour over the great circle and 30 or 40
minutes (`internal/world/world.go`). A turboprop flies 510 km an hour,
and for most legs of the ATR 72 the block of the schedule is under the
least of the law. The picture takes the smaller of the 2 there, less the
minutes that a leg makes up in the air and on the ground, so L3 reports
none of them. With the 1 function in the compiler, each leg of each
world has another block: 3 minutes more for the A320 as a mean, 7 more
for the A321, 16 more for the ATR 72, 19 less for the 787 and 24 less
for the 777, and 496 more aircraft in the lines of the default world.

## Sources that were not read

- IATA's Airport Handling Manual 780, the movement message.
- 14 CFR 117.23, the hours of 28 days and of a year.
- The European limits of a crew: ORO.FTL.205 and ORO.FTL.235.
- The FAA's pages on the substitution and the compression of a ground
  delay program, and on its end.
- Eurocontrol's pages on the calculated take-off time.
- The minimum equipment list of a type.
