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
`LAWS_DOCS=write go test ./internal/laws -run TheDocs` 1 time.

A move that the table does not have, or whose needs do not hold, gives a
refusal (`laws.Refusal`). A refusal says what the thing is, what was
asked, the need that did not hold with its figures, and what can be
asked. The refusal is the answer of the command.

| Class | File | Stream | Part of this page |
| --- | --- | --- | --- |
| flight | `flight.go` | laws | [The flight](#the-flight) |
| aircraft | `aircraft.go` | laws | [The aircraft](#the-aircraft) |
| crew member | `crew.go` | laws | [The crew member](#the-crew-member) |
| slot | `slot.go` | laws | [The slot](#the-slot) |
| coupon | `coupon.go`, `notice.go` | irops | [The coupon](#the-coupon) |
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

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| scheduled | retime | scheduled | the time is after the present (L6). the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the model: the estimate of a flight is data of the state scheduled |
| scheduled | take another aircraft | scheduled | the other aircraft is of the type of the flight. an aircraft is at the airport, fit to fly and turned (the aircraft's machine) | the carrier's own rule: not read. The model has the lever of a seat (swap) |
| scheduled | substitute | scheduled | the other aircraft is at the airport, fit to fly and turned. the crew can fly the other type: the model's crews are qualified for 1 of 3 fleets (regional, narrow-body, wide-body). the cabin crew is enough for the seats of the other type (14 CFR 121.391(a)). the other type can fly the distance of the leg. each passenger has a seat, or is moved or denied by the rules (the cabin's machine and the coupon's). departure control has the flight open (stream irops) | the carrier's own rule: not read. The model has the lever of a seat (substitute). A pilot flies the types of the pilot's rating (14 CFR 61.31(a), not read) |
| scheduled | wait for connections | scheduled | the wait is 20 minutes at the most. the counter's last wave has not passed. the flight holds no slot. each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). each leg after it leaves no later than those minutes less its buffers (L7) | the model: the desk of the connections (stream irops) |
| scheduled | lose its aircraft or its crew | uncovered | no aircraft or no crew can be there | the model: the plan finds that the aircraft or the crew cannot be there |
| uncovered | get an aircraft and a crew | scheduled | the world has heard no cancellation. an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is after the present (L6) | the model: a swap, a ferry, a reserve or a positioned crew |
| scheduled | cancel | cancelled | None | the carrier's own rule: not read. The model has the lever of a seat (cancel) |
| uncovered | cancel | cancelled | None | the carrier's own rule: not read. The model has the lever of a seat (cancel), and the desk 2 hours before the time of the flight |
| cancelled | reinstate | scheduled | the time is the notice or more after the present. the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the carrier's own rule: not read. The model has the lever of a seat (reinstate) |
| scheduled | leave the gate | out | the time is after the present (L6). the time is not before the time of the schedule (L7). an aircraft is at the airport, fit to fly and turned (the aircraft's machine). each crew member that the type needs is at the aircraft, not sick and inside the limits (the crew member's machine). the time is not before the slot, when a programme has the flight (the slot's machine) | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| out | return to the gate | scheduled | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read. The model does not make this move |
| out | take off | off | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| off | land | on | the leg is no shorter than its distance at the speed of its type (L3) | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |
| off | land at another airport | diverted | the destination takes no landing, or a night rule closes it | the model: a diversion ends the leg, and an air return is a diversion to the origin |
| on | arrive at the gate | in | None | the OOOI times of ACARS: out, off, on, in (en.wikipedia.org/wiki/OOOI). The movement message of IATA's Airport Handling Manual 780: not read |

```mermaid
stateDiagram-v2
    state "scheduled" as s0
    state "uncovered" as s1
    state "cancelled" as s2
    state "out" as s3
    state "off" as s4
    state "on" as s5
    state "diverted" as s6
    state "in" as s7
    [*] --> s0
    s0 --> s0: retime
    s0 --> s0: take another aircraft
    s0 --> s0: substitute
    s0 --> s0: wait for connections
    s0 --> s1: lose its aircraft or its crew
    s1 --> s0: get an aircraft and a crew
    s0 --> s2: cancel
    s1 --> s2: cancel
    s2 --> s0: reinstate
    s0 --> s3: leave the gate
    s3 --> s0: return to the gate
    s3 --> s4: take off
    s4 --> s5: land
    s4 --> s6: land at another airport
    s5 --> s7: arrive at the gate
    s6 --> [*]
    s7 --> [*]
```

<!-- end of the machine -->

The state uncovered is the model's. The plan has found that the aircraft
or the crew of the flight cannot be there, and the world has not heard a
cancellation. A flight in that state can be saved or cancelled: "already
cancelled" is true only of a flight in the state cancelled.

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
| get an aircraft and a crew | An aircraft takes the leg: by a swap, or after a ferry that is a leg of its own | A reserve is called out, or rides a leg to the station | None | None |
| take another aircraft | The 2 aircraft exchange their legs that are still to come | The crews stay with their legs. A member whose next leg is on the other aircraft needs the connection (L4) | None | None: the type is the same, and the cabin is the cabin that was sold |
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

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| on the ground, fit | take a leg | on a leg | the aircraft is at the origin of the leg (L1). it is on no other leg (L2). it has been on the ground for the turn of the leg (L2). the leg has a flight crew (L5) | nothing moves an aircraft but a leg: the owner's rule of 31 December 2026. The turn is the model's: the minimum of the type, and no more than the schedule gives |
| on a leg | end the leg | on the ground, fit | the leg is no shorter than its distance at the speed of its type (L3) | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on the ground, fit | become unfit | on the ground, not fit | None | the model: a check that is due, or a defect that the minimum equipment list does not let fly. The list of a type: not read |
| on the ground, not fit | become fit | on the ground, fit | the check or the work is done | the model: the hours of a check and of the work on a defect are the world's |
| on the ground, not fit | fly to a place of repair | on a leg | the leg is a ferry with no passengers. the ferry lands at a station where the work can be done. the aircraft is at the origin of the ferry (L1). the ferry has a flight crew (L5) | 14 CFR 21.197(a)(1): a special flight permit for a flight to a base where repairs, alterations or maintenance are to be performed (law.cornell.edu/cfr/text/14/21.197) |

```mermaid
stateDiagram-v2
    state "on the ground, fit" as s0
    state "on a leg" as s1
    state "on the ground, not fit" as s2
    [*] --> s0
    s0 --> s1: take a leg
    s1 --> s0: end the leg
    s0 --> s2: become unfit
    s2 --> s0: become fit
    s2 --> s1: fly to a place of repair
```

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

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| at rest | report | on duty | 10 hours of rest before the duty, and 30 hours free in the 168 before. the member has a duty of the day | 14 CFR 117.25(b) and (e) (law.cornell.edu/cfr/text/14/117.25). The report is 1 hour before the first leg: the model |
| at rest | go on call | on reserve | 10 hours of rest before the duty, and 30 hours free in the 168 before. the member holds a reserve line, or is brought in for the day | 14 CFR 117.21 (law.cornell.edu/cfr/text/14/117.21). The model has 1 kind of reserve |
| on reserve | be called out | on duty | the member is on call at a crew base. the callout time has passed before the member is at an aircraft. the rest of the duty is inside the limits from the report of the callout | 14 CFR 117.21(c). The callout of 90 minutes is the model's: the notice of a short-call reserve is the carrier's contract, not read |
| on duty | fly a leg | on a leg as crew | the member is at the origin of the leg, by a leg or by the start of the duty (L4). the member is off the leg before, with the connection when the aircraft is another (L4). the duty to the end of the leg is inside the flight duty period and the flight time (L5). the member is not sick | 14 CFR 117.11 and Table A, 117.13 and Table B, 117.19(a)(1) (law.cornell.edu/cfr/text/14/part-117) |
| on duty | ride a leg | on a leg as a passenger | the member is at the origin of the leg, by a leg or by the start of the duty (L4). the leg flies. the member reports 1 hour before it | the model: a positioning is a seat on a leg that flies. Duty and not flight time (14 CFR 117.3, deadhead transportation: not read) |
| on a leg as crew | end the leg | on duty | None | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on a leg as a passenger | end the leg | on duty | None | the OOOI time in (en.wikipedia.org/wiki/OOOI) |
| on duty | be released | at rest | 15 minutes after the last arrival | the model: the release of 15 minutes is the world's |
| on reserve | be released | at rest | None | the model: a reserve that is not called is released when the day ends |
| at rest | call in sick | sick | None | the model: a member who has not reported can call in sick |
| on reserve | call in sick | sick | None | the model: a reserve who calls in sick is off the list of reserves |
| on duty | call in sick | sick | the member has flown no leg of the duty | the model: a call at the report. A member who is flying is not asked |
| sick | be fit again | at rest | None | the model: the next day |

```mermaid
stateDiagram-v2
    state "at rest" as s0
    state "on duty" as s1
    state "on reserve" as s2
    state "on a leg as crew" as s3
    state "on a leg as a passenger" as s4
    state "sick" as s5
    [*] --> s0
    s0 --> s1: report
    s0 --> s2: go on call
    s2 --> s1: be called out
    s1 --> s3: fly a leg
    s1 --> s4: ride a leg
    s3 --> s1: end the leg
    s4 --> s1: end the leg
    s1 --> s0: be released
    s2 --> s0: be released
    s0 --> s5: call in sick
    s2 --> s5: call in sick
    s1 --> s5: call in sick
    s5 --> s0: be fit again
```

<!-- end of the machine -->

Invariants of a crew member:

- L4: a member is in 1 place and does 1 thing at a time. The legs of a
  member are a chain, and a member comes to another airport only on a
  leg that flies.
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

`laws.Boarding.Check` is the function of the move that flies a leg. Its
refusal is the reason of a flight that has no crew.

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

| From | Event | To | Needs | Source |
| --- | --- | --- | --- | --- |
| open | be assigned | held | the flight can be at the airport at the time: the time is not before its time of the schedule there (L7). no other flight holds the time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program). Compression moves a flight up into a slot that nobody uses |
| held | be exchanged | held | the 2 flights are of 1 carrier. each of the 2 has a slot of the programme. the flight can be at the airport at the time: the time is not before its time of the schedule there (L7). the 2 times after the exchange are the 2 times before it (L9) | the substitution of a carrier's own flights in a ground delay program: the FAA's pages were not read (faa.gov answered 403). The model: internal/dayplan, flow.go |
| held | be given back | open | the flight is cancelled, or has a later time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program) |
| held | be used | used | the flight leaves at the controlled time | a ground delay program assigns arrival slots, and each flight has an EDCT and leaves within 5 minutes of it (en.wikipedia.org/wiki/Ground_delay_program, nbaa.org on the ground delay program) |
| open | end with the programme | ended | None | the end of a programme: not read. The model: the times end, and the rate is the airport's own |
| held | end with the programme | ended | None | the end of a programme: not read. The model: the times end, and the rate is the airport's own |

```mermaid
stateDiagram-v2
    state "open" as s0
    state "held" as s1
    state "used" as s2
    state "ended" as s3
    [*] --> s0
    s0 --> s1: be assigned
    s1 --> s1: be exchanged
    s1 --> s0: be given back
    s1 --> s2: be used
    s0 --> s3: end with the programme
    s1 --> s3: end with the programme
    s2 --> [*]
    s3 --> [*]
```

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

The stream "irops" writes this part: the right of a passenger to 1 leg,
and who was told which time.

## The cabin

The stream "day" writes this part: the count of a cabin and of its
classes (L14).

## The share

The stream "money" writes this part: the money of a coupon, the shares
of 2 or more carriers, and the fare of a kind of passenger.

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

## Sources that were not read

- IATA's Airport Handling Manual 780, the movement message.
- 14 CFR 117.23, the hours of 28 days and of a year.
- The European limits of a crew: ORO.FTL.205 and ORO.FTL.235.
- The FAA's pages on the substitution and the compression of a ground
  delay program, and on its end.
- Eurocontrol's pages on the calculated take-off time.
- The minimum equipment list of a type.
