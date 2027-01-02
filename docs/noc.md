# Crews, agreements and the operations centre

Every carrier in the world has a roster of named crew members and the
labour agreements they work under. Every carrier also has a network
operations centre (NOC). The NOC watches the day's signals and projects
what a disruption will cost before it arrives. This document describes
the roster, the agreements, the operations centre and the projection
tools. It also says which parts follow a public text and which parts are
the world's own numbers.

## The roster

The compiler gives each carrier a schedule. `internal/workforce` sizes a
roster from it. The day plan cuts each tail's day into duties, and lets
2 crews change aircraft with each other at a station (see [Crews that
change aircraft](#crews-that-change-aircraft)). The roster counts the
captains, first officers and flight attendants that those duties need,
by crew base and by fleet. A carrier's crew bases are
its hub and up to 2 other stations, each with a tenth of its departures.
A duty that starts away from a base is flown by a crew from the hub on a
layover.

A fleet is regional, narrow-body or wide-body. The aircraft type says
which a crew flies, as it says the size of a gate: a wide-body type has
wide-body crews, and so has each long-haul duty. An aircraft of fewer
than 100 seats has regional crews. A type that the reference table does
not have is a wide-body from 250 seats. Until 27 December 2026 an
aircraft of 230 seats or more had wide-body crews. An ultra-low-cost
carrier fits 230 seats to the Airbus A321
([business.md](business.md#cabins)), and the crews of 4,603 flights a
day were wide-body crews. The cabin crew of a duty follows the seats: 1
flight attendant for each 50 seats, or part of 50.

Each pool holds a fifth more members than the day needs, and the
agreement's share of reserves. A pool of pilots is also no smaller than
its flying needs: the block hours that it flies in 28 days, divided by
70. That is what a line holder flies in 28 days when the pool's flying
is spread over its line holders. The limit is 100 hours in 672
consecutive hours and 1,000 in 365 days (14 CFR 117.23(b)). Every line
is 4 days on and 3 days off.
The members of a pool start the cycle on different days, spread evenly,
so each day of the week has the same share of the pool at work. Every
member has an employee number, a seniority, years of service and a
record of the last 28 days. The record holds each day's report, release
and block time. The block time of the 336 days before the record is
carried as one number. At boot the record is drawn from the member's
line, and some members have flown hard enough to be near a limit.

The whole sky has about 746,000 crew members with the cabins. The cabin
crew of a flight follows its seats, and the world file of 26 December
2026 had about 812,000 with the seats of before. On 23 December 2026
the rosters of an older file, with about 913,000 members, took about
500 MB and 5 s to staff. `skyd -no-crew` turns the rosters off. The plan
then flies every duty with any crew and calls reserves at every hub, as
it did before rosters.

### Staffing a duty

The roster staffs each duty by name, in a fixed order of tails, so every
machine names the same crews. A duty needs 2 pilots. A long-haul duty of
8 hours or more needs 3, and one of more than 12 hours needs 4. The cabin
needs the flight attendants that 14 CFR 121.391(a) requires for the
seats: one for 10 to 50 seats, two for 51 to 100, and one more for each
50 seats or part of 50 above 100.

For each position the roster tries the line first, in turn, so that the
flying spreads. A member is a candidate only when jetway's `pkg/crew`
admits the member to the duty:

- Pilots are checked against 14 CFR Part 117: Tables A and B for the
  duty itself, 10 hours of rest before report (§117.25(e)), 30 hours free
  in the 168 hours before it (§117.25(b)), and the cumulative limits of
  §117.23. These limits are 100 hours of flight time in any 672
  consecutive hours, 1,000 hours in any 365 consecutive calendar days, 60
  flight duty period (FDP) hours in any 168 hours and 190 FDP hours in
  any 672 hours.
- Flight attendants are checked against 14 CFR 121.467(b): 14 hours of
  scheduled duty, or 16, 18 or 20 with more flight attendants than the
  minimum, 10 hours of rest after a duty of 14 hours or less and 12 after
  a longer one, and 24 hours free in any 7 calendar days.

When the line has nobody legal, a reserve on call covers the open time
before the day starts. When the reserves have nobody legal, the roster
assigns a line member on a day off, if the agreement allows it. That
member is paid the agreement's premium, and the union may file a
grievance. When nobody at all is legal, the plan cancels the duty's
legs for crew (code A).

The text of Part 117 and Part 121 is the eCFR's of 15 October 2026. The
jetway tests check each limit value by value. A mutation test checks
every rule.

### As the day runs

The plan checks every duty again with the day's delays. With a roster,
the check uses the named crew's own records. A duty can now go illegal in
three ways:

- The duty runs past Table B, even with the 2-hour extension.
- A delay pushes a pilot over a cumulative limit. §117.23 has no
  extension.
- A crew member calls in sick at report.

A pilot who cannot fly needs a reserve. The reserve must be on call at
the station, the station must be a crew base, and the reserve must be
legal for the rest of the duty. The flight then leaves 90 minutes later,
and the legs after it wait for the aircraft as they do after any late
leg. Away from a base, no reserve is at the station. The flight is
cancelled for crew, unless a seat positions a reserve there (see
[Recovery by hand](#recovery-by-hand)). A flight attendant who calls in
sick at report does not stop the flight while another flight attendant is
aboard. The flight goes one short with seats blocked.

Most sick calls come the evening before and keep the member off the
roster. One sick call in 12 comes at report. The share of members who
call in sick depends on the agreement's standing (see below).

Under 14 CFR 121.467(b)(14), a flight attendant is not over the limit
when flights scheduled to end within it run late for reasons beyond the
carrier's control. The roster therefore checks cabin crews on the
schedule, and delays do not time them out.

Part 117's Table C, the augmented crew's limits by rest facility, is not
transcribed in jetway. A long-haul duty is therefore checked against the
cumulative limits and the rest rules only.

### Where the aircraft and the crews are

The plan works each aircraft's legs in the order of departure, and keeps
where the aircraft is and where each crew is.

- **A cancelled flight's aircraft stays where it is.** The aircraft's
  next leg leaves from another airport, in most cases. That leg has no
  aircraft, and the plan cancels it with the reason `no aircraft: N123
  is at ORD`. So is each leg after it, until the aircraft's legs come
  back to where it is. On the compiled sky of 103,688 flights, the day's
  crew cancellations are about 310, and they leave about 370 more legs
  with no aircraft.
- **A crew stays with its leg that did not fly.** The crew of a
  cancelled leg is at the airport where that leg began. When its next
  leg begins at another airport, that leg needs a reserve at its
  station, and the reserve takes every position: the pilots' and the
  cabin's.
- **What has left has left.** When something changes in the day, the
  plan works again only the legs whose time of departure is still to
  come. A flight that has left keeps its fate and its crew, and so does
  a cancellation that the world has heard. A duty that has begun keeps
  the crew that the roster named. A duty that has not begun keeps its
  crew too: the roster names a crew for a duty once.
- **A day that is worked again with nothing changed is the same day.**
  A test works every line of a compiled world again at 5 times of the
  day, and no flight changes.
- **The record of a recorded day is trusted.** Where the record cancels
  a leg and flies the aircraft's next one, the airline got the aircraft
  there. Where a tail's legs in the record do not join, which is 1 pair
  of legs in 5 on the day of 26 November 2025, the plan takes the gap
  for a positioning flight that the record does not have. Only a
  cancellation that somebody adds to the day leaves an aircraft behind.

A cancellation that the plan makes is not final until the world hears
it, 2 hours before the flight was to leave. Until then the plan works it
out again each time the day changes, and a seat can get the flight back.

### Crews that change aircraft

An airline plans its aircraft and its crews apart, and a crew does not
stay with 1 aircraft for its whole duty. Until 24 December 2026 each duty
of the plan was consecutive legs of 1 aircraft. A late crew then made
only its own aircraft late. The plan now cuts each duty for 1 aircraft as
before, and then lets 2 crews change aircraft with each other at a
station.

**The rule.** Crew X comes in on aircraft A, and A stands. Crew Y comes
in later on aircraft B, and B leaves before A does. The 2 crews then
change aircraft. X, which came in first, leaves first on B. Y leaves on
A. The plan makes the change when all of these are true.

- Each crew has 40 minutes or more from its arrival to the departure
  that it takes.
- The 2 aircraft are of 1 type. One carrier sells the flights of both,
  and one carrier flies both.
- Each of the 2 duties that result is within Table B and Table A of 14
  CFR Part 117 at the scheduled times, without the 2-hour extension.
- Neither duty is a long-haul duty, and neither has changed aircraft
  before. A duty changes aircraft 1 time.

The plan asks the crews in the order that they come in, and offers each
the departure that leaves first. The 2 crews keep the legs that they
flew before the station. From the station, each has the legs that the
other was to fly. The count of the duties does not change, and neither
does the station where each duty begins. The roster is sized from these
duties (`dayplan.Duties`).

The rule needs no limit on the time that a crew sits on the ground. X
sits for less time than before. Y sits from its arrival to the departure
of A. That is less than X sat before the change, because Y came in after
X.

A duty keeps the name that the cut gave it, which has the aircraft of
its first leg. `UA/N14228/1` is the first duty that begins on N14228,
and its crew can fly its later legs on another aircraft.

**The numbers.**

| Number | Value | Source |
| --- | --- | --- |
| Least time for a crew to change aircraft (`CrewConnect`) | 40 minutes | An agreement of the pilots of Virgin Blue has 30 minutes between 2 sectors when a pairing is built, and 40 minutes where the aircraft changes (<https://www.lawinsider.com/clause/turnarounds/_7>). It is an Australian agreement, and the one such number that was read from a public page. |
| Most time for a crew to change aircraft | No limit | The rule makes no crew sit longer than a crew sat before. No public limit was found. |
| Changes of aircraft in a duty (`MaxChanges`) | 1 | The world's number. |
| Limits of a duty | Table A and Table B of 14 CFR Part 117 | <https://www.law.cornell.edu/cfr/text/14/appendix-Table_B_to_part_117> |
| Longest wait for a late crew before a reserve | 90 minutes | The callout of a reserve (`ReserveCall`), which is the world's number. 14 CFR 117.21 has the rules for reserves and no callout time (<https://www.law.cornell.edu/cfr/text/14/117.21>). |
| Longest wait for a late crew (`MaxCrewWait`) | 180 minutes | The world's number. It is the longest that the desk holds a flight for a night rule, and the longest that a slot holds one. No public figure was found. |
| Lateness of a crew from which each crew keeps its aircraft | More than 90 minutes | The world's number. It is the callout of a reserve (`ReserveCall`): a shorter wait is a delay that the crew takes from one aircraft to the other. No source was looked for. |

On the compiled sky of 103,688 flights the schedule cuts 55,924 duties
with 47,764 connections. A connection is 2 consecutive legs of 1 duty.
The crew changes aircraft in 13,140 of them, which is 27.5 per cent.

No public figure was found for that share at an airline. The papers on
the subject that the search found could not be opened, or give no share
in the part that is free to read. One thesis reports a pairing model
that has 32 per cent fewer connections with a change of aircraft, for a
major airline of the United States
(<https://dspace.mit.edu/handle/1721.1/36168>, the abstract). The 27.5
per cent is therefore what the rule gives on this schedule, and it is
held against no measurement.

**The day.** With a crew that changes aircraft, the day of one aircraft
depends on the day of another.

- **A leg waits for its crew.** The crew is at the other aircraft 40
  minutes after its flight lands. A leg whose crew is later than its
  departure waits at its gate, and the flight's delay has those minutes
  as a late crew from another aircraft.
- **The crew that is at the station keeps its aircraft.** When the crew
  that was to take a leg does not come, or is more than 90 minutes late
  for it, the desk first has each of the 2 crews keep the aircraft that
  it came in on. See "The crew that keeps its aircraft" below. The 2
  answers that follow are for a leg whose own crew cannot do that.
- **The desk counts from the landing.** The desk decides how late a
  crew is from the minute at which its flight lands, without that
  flight's wait for a gate. The leg waits for the crew with that wait.
  See "The gates".
- **The desk takes a reserve for a crew that is very late.** A reserve
  needs 90 minutes from the callout. The desk waits for a crew that is
  no more than 90 minutes late. For a crew that is later it takes a
  reserve, where one answers, and the leg leaves 90 minutes late. The
  reserve takes every position, because nobody of the crew is at the
  station. With no reserve the leg waits for its own crew, and no longer
  than 180 minutes. The desk cancels a leg whose crew is later than
  that, with the reason `crew: the crew is 181 minutes late off UA11`.
  The crew desk is then asked about the leg, as about any leg with no
  crew.
- **A leg whose crew did not come has no crew.** The flight that the
  crew was on is cancelled, or the day strands the crew at another
  airport, or the flight lands at another airport for a night rule. The
  leg then has the answers of any leg with no crew: a reserve at a crew
  base, a crew that a seat or the desk positions, or a cancellation with
  the reason `crew: the crew is at BOS`.
- **A late leg of one aircraft can take the crew past a limit on the
  other.** The plan checks the duty with the legs that the crew flew on
  the first aircraft at the times of the day. A reserve that takes the
  leg does not wait for the late crew.

A swap gives 2 aircraft each other's legs, and the crews stay with their
legs. When a swap gives the 2 legs of a change to 1 aircraft, the crew is
on that aircraft and needs no 40 minutes.

**The crew that keeps its aircraft.** 2 crews change aircraft with each
other, so each change has 2 legs: the next leg of each aircraft. At
first a leg whose crew did not come had a reserve, a wait or a
cancellation, and the crew that had come in on the leg's aircraft sat at
the station. Its own next aircraft was absent too, or as late as the
other crew. An airline's desk gives that crew its aircraft back. The
desk now does that first, before a reserve.

The desk takes the change back when one leg of the 2 wants it and the
other leg is free.

- A leg wants it when the crew that was to take the leg is absent, or
  more than 90 minutes late for it, and the crew that came in on the
  leg's aircraft can fly the leg. A crew is absent when it is at another
  airport, because its flight did not fly or landed there, or when the
  roster has no crew for its duty.
- A crew can fly the leg when it is at the station at the leg's time,
  and when its duty with the leg passes the check that the next leg of
  any crew has: the roster's check for the named crew, with the 2-hour
  extension. A crew that a swap takes from its aircraft needs 40 minutes
  to the other.
- A leg is free when the crew that came in on its aircraft can fly it,
  or when it does not fly for a cause that is not its crew: its aircraft
  is at another airport or is due its check, or somebody cancelled it.
  In a world with no roster, a leg for which a seat called a reserve by
  hand is free too.

A wait of 90 minutes or less stays a wait. It is the delay that a crew
takes from one aircraft to another, and it stays in the world. The 90
minutes are the callout of a reserve, which is the world's number.

Both crews keep their aircraft or neither does. From the station, the
legs of each aircraft are of the duty that the cut gave them, under its
name. A reserve that such a leg needs later is a reserve of that duty,
and each member's record has the legs that the member flew. The flight
has the cause (`crew_kept`): `absent`, `late`, or `other` when the cause
is at the other leg.

A duty that the roster has no crew for is a crew that does not come.
The legs of the other aircraft that were its legs fly with the crew that
kept that aircraft. The legs of its own aircraft are then its legs
again, and they have no crew: the plan cancels each one for crew, with
the roster's reason, when its aircraft is there, and with no aircraft
when it is not.

A cause at one leg is not sufficient. If each crew kept its aircraft
whenever either leg had a cause, a leg whose own crew cannot fly it
would lose the other crew, which can, and 1 leg would fly where 2 flew
before. The other leg must therefore be free.

A leg that has left keeps the crew that it left with, and the other leg
follows it, whatever the 2 legs say after that.

On the first day of the compiled sky as the plan builds it, with the
rosters, 287 legs fly with a crew that kept its aircraft. At 72 of them
the crew that was to come is absent, at 108 it is more than 90 minutes
late, and at 107 the cause is at the other leg. Before the desk did
this, that day had 384 legs cancelled for crew and 453 with no aircraft,
and 62 legs that waited more than 90 minutes for a crew. It now has 322,
395 and 3. A leg that still waits more than 90 minutes has no crew at
the station that can fly it, and no reserve.

**The record.** On a recorded day a crew needs no more time than the
record has between the 2 legs. Where the record has the second leg leave
before the first lands, the airline had another crew for it, and the
plan has the leg leave as the record does. A delay that somebody adds to
the first leg then passes whole to the second. A cancellation that
somebody adds leaves the crew behind, as on any other day, and the crew
that is at the station then keeps its aircraft. The limits are not
enforced on a recorded day, and neither is the check of that crew. The
recorded day of 26 November 2025 as the plan builds it, with nothing
added, is as it was: no leg waits for a crew, no crew keeps an aircraft,
and the record's 64 cancellations stand, with the rosters and without
them.

On the recorded day of 26 November 2025, with 5 carriers, the rosters
and the desks, each carrier has 302 to 384 legs whose crew comes off
another aircraft. Of those of 1 carrier, no more than 6 wait for the
crew, and they wait 16 minutes in all.

**One answer that stands.** The plan works a line alone, and a crew that
changes aircraft joins 2 lines. The line that the crew comes off writes
the crew as it leaves it: when it is at the station, which members fly,
when they reported and what they have flown. The plan works the line of
the other aircraft again when that changes, in the order of the legs
that the crews go to.

Each line also writes what its own leg of a change says: whether it
wants its own crew, and whether it is free. A line works that out from
its own state and from the crew that was to come, and not from what the
other line says. Each line then decides from what both legs say. A line
does not write what it decided, so nothing that one line concludes from
the other comes back to it. The hold of a night rule is not in what a
leg says, because the hold follows from the leg's time, and the time
from the decision. The plan works the 2 lines together when what a line
says has changed, and when a line took back a callout of the other.

Lines that the plan worked together stay together until it has an
answer. A reserve goes to the leg that asks first, and a line that is
not worked has its callout taken back. The answer of some lines can
therefore be another when they are worked with a line more. Worked in 2
groups by turns, each group would take back the answer of the other.

The airports work each flight once, in the order of time. A leg whose
crew keeps its aircraft leaves at its own time, 90 minutes or more
before the late crew would be there. The flight that the late crew is on
can take the runway after that, and land some minutes sooner or later
than it was to. The crew is then no longer too late, or is too late
where it was not, and the leg has another time than the time at which
the airports worked it. The airports then begin again from the day as it
stands. They do so 8 times at the most, and `SurfacePasses` counts it.

The airports begin again only for a new wait at a runway, because a
wait stays when they begin again. What the desk does for a night rule
does not stay: each pass works it out again from a day with none of it.
A pass that began again for such an answer would come to the same event
with the same answer. Where the desk cancels a flight for a night rule
and another flight then has an earlier time, the airports work that
flight next, as they did before a crew could keep its aircraft.

`TestWhatTheCrewsThatChangeAircraftDoToADayOnAWorld` works the airports
of the whole sky again, then each of its 39,940 lines, then the
airports, with and without the rosters. No flight changes, and no leg
has another crew. The test also fails when the 2 legs of a change do not
agree, when the plan gave up on a line (`FollowDrops`) and when the
airports gave up. On the first day with the rosters the airports begin
again 1 time, and neither gives up.

The pilots and the cabin crew of a duty change aircraft together. At an
airline they have separate pairings.

**What the changes cost a day.** The figures are of 14 days of the
compiled sky with the rosters, the checks, the airports and the desks on
autopilot (24 December 2026). The first column is before the crews
changed aircraft. The second is with the crews that change aircraft,
when a leg whose crew did not come had a reserve, a wait or a
cancellation. The third is with the crew at the station that keeps its
aircraft. Each figure is of 1 day, and the figure in parentheses is the
mean of the 14 days.

| | Crews follow their aircraft | Crews change aircraft | The crew at the station keeps its aircraft |
| --- | --- | --- | --- |
| Cancelled for crew when the day begins | 285 to 378 (329) | 337 to 422 (392) | 290 to 368 (325) |
| Flights cancelled when the day ends | 350 to 499 (419) | 361 to 521 (438) | 384 to 479 (424) |
| Of them for crew | 193 to 289 (233) | 196 to 300 (249) | 203 to 277 (233) |
| Of them with no aircraft | 114 to 170 (143) | 107 to 175 (144) | 115 to 167 (147) |
| Of them for another cause | 40 to 47 | 42 to 47 | 40 to 47 |
| Aircraft out of place when the day ends | 81 to 112 (95) | 85 to 119 (107) | 87 to 117 (98) |
| Legs that wait for a crew from another aircraft | None | 944 to 964 | 878 to 891 |
| Of them more than 90 minutes | None | 70 to 83 | 1 to 3 |
| Legs that fly with a crew that kept its aircraft | None | None | 259 to 287 (270) |

With the change alone, about 60 more legs were cancelled for crew when a
day began than before. They were the legs whose crew did not come from
another aircraft. The flight that the crew was on was cancelled for its
own crew or its aircraft, and a cancellation left a second aircraft with
no crew. The desks got most of them back with a reserve or a positioned
crew. When the day ended, 15 more flights were cancelled for crew than
before, as a mean, and 11 more aircraft were out of place. A leg that is
cancelled for crew leaves its aircraft where it is.

The crew that keeps its aircraft takes those legs back. A day begins
with 325 legs cancelled for crew, as a mean, where 329 were before the
crews changed aircraft. When the day ends, 233 flights are cancelled for
crew, where 233 were, and 424 flights are cancelled in all, where 419
were. 98 aircraft are out of place, where 95 were, and 107 with the
change alone. Those differences of 5 flights and of 3 aircraft are less
than the difference from one day to the next. The figures do not grow
from day to day. The mean of the first 7 days is 424 flights cancelled,
and that of the last 7 is 425.

The third column also has 2 later changes of the day. An aircraft whose
flight lands at another airport is at that airport, and its next legs
have no aircraft. The desk's recovery counts a leg of another line that
loses its crew, and no longer makes a swap that leaves more passengers
with no flight that way. The same 14 days before the first change had
418 flights cancelled when the day ends, as a mean, and 139 of them with
no aircraft. Before the second they had 421 and 142, and 9 legs a day
were cancelled with the crew at another airport, where 4 are now.

The delay that a crew takes from one aircraft to another stays. On each
of the 14 days, 878 to 891 legs wait for a crew from another aircraft,
23,734 to 24,254 minutes in all. 501 to 510 wait more than 15 minutes
and 1 to 3 more than 90. 259 to 287 legs fly with a crew that kept its
aircraft. At 10 to 27 of them the crew that was to come is absent, at
123 to 133 it is more than 90 minutes late, and at 122 to 133 the cause
is at the other leg. 11 to 26 legs more have such a crew and do not fly.
Reserves fly 17 to 32 of the 13,140 first legs after a change, where
they flew 62 to 85. When the day ends, 2 to 10 legs are cancelled with
the crew at another airport, and 0 to 2 with a crew more than 180
minutes late.

On each day the airports worked again when the day ends change no
flight, and the plan gave up on no line. In the 14 days the airports
began again 43 times for a wait at a runway, and did not give up.

### A new day

The world flies the same date again and again. At each day wrap the
roster files the day just flown into every member's record and moves the
lines on by one day. It draws the sick calls again. The plan then works
the day out again from the schedule and staffs it afresh. Hours flown
yesterday therefore count against today's limits, and a long day can
leave a pilot unable to fly an early duty the next morning. Seats'
cancellations, injected weather, standby crews, swaps, ferries and
positioned crews belong to the day on which they happened.

The aircraft carry over. The schedule is of 1 day, and a line can end at
one airport and begin at another. The plan takes it that the airline
flies the aircraft between the 2 in the night, as it takes the gaps of a
recorded day. An aircraft that ends the day where its last leg was to
land is therefore in place for the morning. An aircraft that does not is
where it stopped, and it begins the new day there. The days since each
aircraft's check carry over too: see [the checks](#the-checks).

- **The line is flown from where the aircraft is.** The legs of the
  line before that airport have no aircraft on the new day. The aircraft
  flies the line from the leg that leaves that airport, and ends the day
  in place.
- **The crew reports where the aircraft is, at its own base.** The
  airline knows in the night where its aircraft are. A crew whose duty
  comes to the airport where its aircraft stood, and whose crew base
  that airport is, reports there, an hour before the leg that leaves it,
  and not where the duty was to begin. At an airport that is not its
  base the crew is not there: no leg brought it. The leg from that
  airport has an aircraft and no crew, and is cancelled for crew unless
  a reserve crew is positioned for it. A cancellation in the day is not
  known in the night, and its crew is where its duty began.
- **The desk sends an aircraft home in the day.** An aircraft that has
  no more legs to fly, and that the day leaves where its line does not
  begin, is ferried to where the line begins. The desk does this each
  hour, and when it has been asked about the first leg that the aircraft
  cannot reach. A seat that holds operations is asked once for each
  aircraft: ferry it, or leave it. The crew of the cancelled leg is with
  the aircraft in the day, and the reserves are on call.
- **The desk has the night.** When the day turns, the desk of a carrier
  that nobody runs recovers each line whose aircraft is out of place, in
  the order of the first departures. It has more time than a desk that
  is asked 150 minutes before a leg.
- **Aircraft that a swap joined are given to the lines by where they
  are.** A line has its aircraft for the morning when any of them is
  where the line ends. An aircraft that is left over is given first to a
  line that leaves the airport where it is.

The world needs all of these to fly more than a few days. On the
compiled sky the first day begins with 675 flights cancelled and ends
with 307, after the desks' recoveries. With the aircraft carried over
and none of the rules above, the fourteenth day ended with 1,346. With
the rules, 14 days end with between 286 and 399 flights cancelled, and
with between 61 and 84 aircraft out of place. The desks send between 20
and 43 aircraft home each day. These figures are with the checks of the
next section. Without the checks the 14 days end with between 270 and
385 flights cancelled.

The day is the same day at every airport: 0000 to 2400 UTC. The night of
this section is the turn of that day, and it is not the local night.

### The days of the week

A flight has the days of the week on which it flies, as the digits 1 for
Monday to 7 for Sunday (`world.Flight.Days`). A flight with no days
flies each day. Until 25 December 2026 each flight flew each day.

- **The calendar.** A world sells and flies 1 date of the wire. Its day
  number still has a calendar date, from the date on which the world's
  economy starts. With `skyd -calendar`, which is the default, the plan
  has that date. The world gives the plan the date of its day number at
  each midnight and at each start (`dayplan.Plan.RebuildOn`), so the 2
  do not part. The weather and each flight's own delay stay of the date
  of the wire.
- **A flight that is off.** On a day that its days do not have, a flight
  is off. It is not a flight of the day, and it is not a cancellation.
  It is in no line. It has no crew, no slot and no ground timetable. The
  world's travellers are not offered it, and the day's fill sells none
  of its seats. The carrier's own system has no cabins for it on that
  date: a request for a seat gets `UN`, and the availability that the
  carrier broadcasts says that each of its classes is closed. The board
  has it with the status `off`. The scorecard, the plan's counts, the
  operations centre, the revenue desk and the lobby do not have it. No
  cancellation of it is announced, and a lever that names it is refused
  with its days.
- **The flights of today, and the timetable.** The schedule has the
  flights of each day of the week. The world's code does not read it:
  it asks for the flights of today (`Sim.flying`) or for the timetable
  of the week (`Sim.timetable`) by name, and a test holds that. A
  carrier's own systems get the calendar from the world
  (`host.Options.DayOfWeek`) and ask in the same 2 ways. Until 26
  December 2026 each of 59 places read the schedule, and 23 of them
  took a flight that was off as a flight of the day.
- **The evening before.** A flight that leaves in the first hours of a
  day has its name list and its counter on the evening before. Those
  steps are of the flight of the next day: they run when the schedule
  has the flight on the next day. A passenger connects off an arrival of
  its day, and an arrival after midnight left the day before.
- **A figure of no 1 day.** The plan of a carrier's costs, the revenue
  of a year that its book opens with, and the flights a day of a
  carrier in a market are of the average day of the week. A flight on 5
  days of 7 is 5 sevenths of a flight a day.
- **A passenger who is moved to the next day** is moved only to a flight
  that the schedule has on the next day.
- **The lines of a day.** The lines, the duties, the crews that change
  aircraft and the maintenance stations of a day are of the legs that
  fly on that day.
- **Which flights.** The compiler takes 1 in 5 of the rotations that are
  a route's second or later of the day off Tuesday and Saturday
  (`internal/world/days.go`). In the compiled sky that is 9,836 of
  103,688 flights. A Tuesday has 0.905 of the flights of a Friday. The
  airlines of the world planned 0.900 on the Tuesday and 0.904 on the
  Saturday of the week of 30 January 2023, by Cirium's counts as Simple
  Flying gives them
  (<https://simpleflying.com/friday-busiest-day-of-the-week-to-fly/>).
  The same week had 0.930 on the Wednesday, and the schedule has each
  flight on a Wednesday. Which rotations are taken off is the world's
  draw.
- **The aircraft of such a rotation.** The flight back has the aircraft
  of the flight out, and the aircraft has no flight between the 2. On a
  day on which the rotation does not fly, the aircraft stays where it
  is, and its next leg begins there. The sky has 1 aircraft more for
  this. 1,050 aircraft fly only such rotations, and stand on Tuesday and
  Saturday.
- **An aircraft that stood a day** begins the next day with 0 days since
  its routine check. The plan takes it that the airline did the check on
  the day on which the aircraft had no leg.
- **A rotation whose flight back leaves on the next day flies each
  day.** So does a route that is flown one way. Its 2 flights would have
  other days.

A carrier's schedule by the day of the week is at
`GET /carrier/<code>/schedule`. A seat names the days of a service that
it orders (`grow`, `days`).

### The 14 days of the calendar

Quote [the baseline of 14 days](#the-baseline-of-14-days) and not this
table, which was flown without the defects, the snow of the climate, the
gates of 2 sizes and the dispatch desk.

14 days flown with the calendar on 26 December 2026, when each place
that took a flight that is off as a flight of the day was fixed. The sky
is compiled with the taxi times of the on-time record, and has 31,561
aircraft in its lines. The first day is 24 January 2027, a Sunday. Each
figure is of the end of a day.

| Day | Flights that fly | Aircraft with a line | Cancelled | Of them for crew | With no aircraft | For a night rule | Aircraft out of place |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Sunday | 103,688 | 31,561 | 321 | 189 | 129 | 3 | 64 |
| Monday | 103,688 | 31,561 | 303 | 173 | 126 | 4 | 52 |
| Tuesday | 93,852 | 30,511 | 282 | 164 | 115 | 3 | 59 |
| Wednesday | 103,688 | 31,561 | 349 | 205 | 140 | 4 | 64 |
| Thursday | 103,688 | 31,561 | 395 | 247 | 146 | 2 | 61 |
| Friday | 103,688 | 31,561 | 398 | 234 | 160 | 4 | 72 |
| Saturday | 93,852 | 30,511 | 325 | 198 | 124 | 3 | 77 |
| Sunday | 103,688 | 31,561 | 283 | 177 | 104 | 2 | 72 |
| Monday | 103,688 | 31,561 | 365 | 197 | 164 | 4 | 77 |
| Tuesday | 93,852 | 30,511 | 285 | 164 | 119 | 2 | 62 |
| Wednesday | 103,688 | 31,561 | 298 | 170 | 126 | 2 | 54 |
| Thursday | 103,688 | 31,561 | 408 | 253 | 152 | 3 | 74 |
| Friday | 103,688 | 31,561 | 408 | 234 | 171 | 3 | 71 |
| Saturday | 93,852 | 30,511 | 273 | 173 | 97 | 3 | 73 |

On a Tuesday and a Saturday 9,836 flights are off and 1,050 aircraft
have no line. The first week has 339 flights cancelled a day as a mean,
and the second 331. A day has 0.27 to 0.39 per cent of its flights
cancelled, on a quiet day as on a busy one. 30 to 44 departures are held
at the gate for a runway on a Tuesday and a Saturday, and 108 to 130 on
the other days.

The same sky was flown for 7 days on 25 December, before the fixes. 6 of
the 7 days have the same figures. The Wednesday has 349 flights cancelled
where it had 350, and 64 aircraft out of place where it had 65: an
aircraft that rested the Tuesday at another airport than its line's
first is still there on the Wednesday. The fixes are in the world and in
the carriers' systems, which these 14 days do not fly: the days are of
the plan and the desks.

On each of the 14 days the airports worked again when the day ends
change no flight. The plan gave up on no line, and the airports began
again 28 times and did not give up. The weather and each flight's own
delay are those of 24 January on each day: the calendar moves the
flights of the schedule, and not the date of the plan's draws.

### The aircraft out of the lines

An airline does not fly each of its aircraft each day. Until 25 December
2026 each aircraft of the compiled sky was in a line each day. The
compiler now gives each fleet aircraft that have no line
(`internal/world/spares.go`). A fleet is the aircraft of 1 type of 1
carrier.

| Number | Value | Source |
| --- | --- | --- |
| Spares | 1 for each 40 lines of a fleet | The world's number, between 2 public figures. US Airways had 13 spares against 340 lines of flying on its mainline in 2012 ([Cranky Flier](https://crankyflier.com/2012/02/28/how-many-extra-airplanes-does-an-airline-need-ask-cranky/)). Republic Airways had 5 spares beside 306 aircraft at the end of 2025 ([its annual report](https://www.sec.gov/Archives/edgar/data/810332/000162828026014403/republicairwaysholdingsinc.htm)). |
| Where a spare stands | The carrier's hub | An agreement of ExpressJet with Continental of 2008 has 1 spare aircraft at each hub airport at the least ([the agreement](https://www.sec.gov/Archives/edgar/data/1144331/000114433108000092/xjt10q063008e101.htm)). The hub is a maintenance station in the plan. |
| A heavy check | 21 days, each 730 days | The world's numbers, inside 3 public figures. JetBlue: 1 to 4 weeks, once each 15 months ([annual report of 2012](https://www.sec.gov/Archives/edgar/data/1158463/000115846313000010/a201210-k.htm)). Spirit: 1 to 4 weeks, about each 36 months ([2023](https://www.sec.gov/Archives/edgar/data/1498710/000149871024000117/save-20231231.htm)). Mesa: 1 to 4 weeks, about each 28 months ([2023](https://www.sec.gov/Archives/edgar/data/810332/000095017024007799/mesa-20230930.htm)). |
| Aircraft of a fleet in a heavy check on a day | Its lines x 21 / 730, to the nearest aircraft | From the 2 numbers above. No public figure for this share was read. |

The sky that is compiled with the cabins has 31,552 aircraft in its
lines and 1,209 out of them, in 385 fleets of 194 carriers. 429 are
spares and 780 are in a heavy check on a day. The sky of 26 December
2026 had 31,561 in its lines and 1,210 out of them, with 781 in a heavy
check. A fleet of fewer than 18 lines has no aircraft out of its lines.

- **The heavy check of a day.** The aircraft out of the lines of a fleet
  take the checks in turn. When a check ends, the next aircraft of the
  list goes in. `dayplan.Standings` says which aircraft are in a check
  on a day of the world, for how many days more, and on which day each
  comes back.
- **The names stay with the lines.** An aircraft that comes out of its
  check takes the line of the aircraft that goes in, and the plan has
  the aircraft of the lines under the names of the lines, as after a
  swap. The aircraft out of the lines are therefore the same names on
  each day.
- **A spare for an aircraft that goes technical.** 1 flight in 150 has
  its aircraft go technical after check-in opens. When a spare of the
  flight's type stands at the airport that the flight leaves, the desk
  gives the flight the spare. The flight keeps its cabin, and nobody is
  denied boarding. A seat that runs operations is asked: the spare, a
  smaller aircraft, or cancel. A spare has 1 flight in a day.
- **The rent.** The carrier pays the rent of each aircraft out of its
  lines, as of each other aircraft of its fleet.

`GET /carrier/<code>/aircraft` lists them (`spares`), each with its
state: `spare`, `heavy check` or `in use`.

The desk takes no spare for an aircraft that is out of place, or for one
that is over the limit of its routine check. The `swap` lever and the
desk's recovery of a line work with 2 aircraft that each have a line.

### The checks

Each aircraft has a routine check. The plan counts the days that the
aircraft has flown since its last one.

- **An aircraft flies 4 days between 2 checks.** Gopalan and Talluri
  give the rule of the large carriers of the United States in
  [The Aircraft Maintenance Routing Problem](https://ideas.repec.org/a/inm/oropre/v46y1998i2p260-271.html)
  (Operations Research 46(2), 1998). Each aircraft spends a night at a
  maintenance station at least each 3 or 4 days. Talluri's
  [The Four-Day Aircraft Maintenance Routing Problem](https://ideas.repec.org/a/inm/ortrsc/v32y1998i1p43-53.html)
  (Transportation Science 32(1), 1998) has the limit as 4 days of
  flying, and the plan takes 4.
- **A check needs 6 hours on the ground at a maintenance station.** The
  stand is the night, or the time between 2 legs. The weekly check of an
  Airbus A320 takes about 11 man-hours
  ([A320 family maintenance analysis & budget](https://aircraft-commerce.com/wp-content/uploads/aircraft-commerce-docs/Aircraft%20guides/A320%20FAMILY/ISSUE%2044-A320%20MTCE.pdf),
  Aircraft Commerce 44, 2006). Two mechanics do it in 5.5 hours, and the
  plan asks for 6 hours for each type.
- **An aircraft over its limit does not fly.** Each leg that it was to
  fly has no aircraft, with the reason `no aircraft: N123 is due its
  check`. The levers and the desk's rule apply to that leg as to each
  leg with no aircraft. The aircraft flies again when it has stood 6
  hours at a station.
- **An aircraft over its limit flies empty only to a station.** A
  special flight permit under
  [14 CFR 21.197](https://www.law.cornell.edu/cfr/text/14/21.197) is for
  a flight to a base where maintenance is done. A ferry to another
  airport does not fly.
- **The check holds a ferry.** An aircraft at a station does not leave
  empty before its check is done. This rule is for an aircraft that must
  have its check in the night to come, and for one that is over its
  limit.
- **A recorded day holds no aircraft.** The record is trusted, as it is
  for the crews.

The world has no list of maintenance stations. The plan derives the
stations of each carrier from the schedule, with 3 rules.

1. The hub of the carrier is a station.
2. An airport where 2 or more aircraft of the carrier end the day is a
   station.
3. The airport where a line with no partner has its longest stand is a
   station. The plan takes it that the carrier buys the check there from
   a contractor.

Rule 3 needs these terms. A line gives a check when its aircraft stands
6 hours at a station each day. A line that gives none needs a partner. A
partner is a line of the same type that gives a check each night. The
aircraft of the 2 lines stand at 1 airport together, each with the time
of a turn before the other's next leg. A line with a check is the
partner of 2 lines at the most, in the order of the tails. A line with no partner, and with no stand of
6 hours, is not held to the hours: its aircraft has its check in the
time that the line has. No airline flies such a line with 1 aircraft.

The schedule is of 1 day, and a line can end at one airport and begin at
another. The plan takes it that the airline flies the aircraft between
the 2 in the night. An aircraft that is in place therefore has its night
at both airports, and its check at the one that is a station. The plan
does not count the time of that night flight. An aircraft that is out of
place has its night where it is.

These are the figures of the compiled sky.

| Measure | Count |
| --- | --- |
| Aircraft, each with 1 line | 39,940 |
| Airports where a carrier has an aircraft for the night, counted for each carrier | 12,453 |
| Stations by rules 1 and 2 | 5,749 |
| Stations by rule 3 | 785 |
| Lines with a check each night | 37,606 |
| Lines with a check only between 2 legs | 177 |
| Lines that need a swap for each check | 2,071 |
| Lines not held to the hours | 86 |

With rules 1 and 2 alone, 3,076 lines give no check. A swap takes 2,071
of them to a station. The other 1,005 lines never reach a station
without rule 3, and each of their aircraft is over its limit 1 day in
5.

**A swap takes an aircraft to its check.** The aircraft that is due
takes the remaining legs of an aircraft of its type whose day ends at a
station. It takes them from a minute at which the 2 stand at 1 airport,
and that aircraft takes its legs. The plan tries each such swap on the
day as it stands, as the desk's recovery does. It keeps a swap on 3
conditions.

- The night then gives the aircraft its check.
- The other aircraft can fly on the next day.
- No more flights are cancelled or late than before.

The plan tries first the aircraft that can fly 2 days more. An aircraft
that can itself fly the next day takes no night from an aircraft that
the swap leaves 1 day from its limit. The other would then be due, and
would take the night back when the desk next looked. The plan looks at
the other aircraft as the swap leaves it: the day can have a check for
it that the swap takes. An aircraft on its last day takes the night of
any aircraft that can fly the next day.

**The names stay with the lines.** After a swap each aircraft flies the
line that it ended, under the name that the schedule gives that line.
Its days since the check go with it. A seat that swaps N123 to a station
therefore finds the days of N123 under the other name on the next day.

**The desk looks each hour, and when the day begins.** It looks at each
aircraft that must have its check in the next 2 nights. It passes over
an aircraft that the day as planned gives a check. It takes the aircraft
that are nearest their limit first.

**One pass of the hour is at work at a time.** When the hour of the clock
changes, the day's loop starts 1 pass over the carriers, in the order of
their codes. The pass works beside the loop. A pass that is at work when
the next hour comes goes over the carriers 1 more time when it ends. The
plan keeps the lines that the swaps join as the swaps change
(`internal/dayplan/joins.go`), and a desk reads the lines of its own
carrier.

Before 30 December 2026 the loop started 1 goroutine for each carrier
each hour, and the plan found the lines that a swap joined from a pass
over each swapped leg of each carrier. The measure is the compiled sky
on 24 January 2027 with the calendar: 103,688 flights in the schedule,
515 carriers with flights, and 13,007 legs that the desks of the checks
give to another aircraft in the first hour. The world had 4 processors.

| | before | now |
| --- | --- | --- |
| The pass of the first hour | 38.4 s | 2.5 s |
| The longest pass of the hours 2 to 23 | 11.9 s | 0.5 s |
| The 23 passes of the day | 121.0 s | 6.5 s |
| A turn of the loop beside the pass of the first hour | 38.4 s | 0.8 s |
| The longest such turn of the hours 2 to 23 | 11.9 s | 0.3 s |
| A turn of the loop with no pass | 0.03 s | 0.03 s |

The turn of the table reads the plan for each flight as the loop does,
and no flight leaves until it ends. The figures are of 1 run and they
are the world's own. The legs with another aircraft, the strays and the
ferries of each of the 23 hours are the same before and now.

- The desk of a carrier that nobody runs plans the swap that the plan
  finds. The swap is in the plan from then, also when the 2 aircraft
  meet 10 hours later.
- A seat that has taken maintenance control is asked once for each
  aircraft. The default is the swap. The seat that answers `leave` swaps
  by hand, or the aircraft comes to its limit. The questions are of
  their own department: a seat that takes operations control alone is
  not asked, and the desk plans the swaps for it.
- When no swap is found on the last day, the desk waits until the
  aircraft has flown its last leg. It then sends the aircraft empty to
  the nearest station, and leaves it there for the night.
- The desk sends an aircraft that is over its limit empty to the nearest
  station. The crew of its first leg that did not fly is with it. A seat
  is asked, with the ferry as the default.

The world stays flyable with the checks. These are 14 days of the
compiled sky with the desks on autopilot, flown with the checks and
without them. Each figure is of the end of the day.

| Day | Cancelled, no checks | Cancelled, with the checks | Out of place, no checks | Out of place, with the checks | Cancelled with an aircraft over its limit | Swaps for a check | Ferries to a check |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 305 | 307 | 77 | 77 | 0 | 999 | 1 |
| 2 | 316 | 332 | 69 | 70 | 14 | 432 | 10 |
| 3 | 327 | 334 | 69 | 74 | 4 | 1,579 | 3 |
| 4 | 317 | 334 | 67 | 70 | 13 | 382 | 11 |
| 5 | 376 | 390 | 72 | 74 | 13 | 1,378 | 6 |
| 6 | 341 | 352 | 78 | 78 | 8 | 406 | 6 |
| 7 | 338 | 338 | 78 | 76 | 5 | 1,386 | 0 |
| 8 | 270 | 286 | 61 | 63 | 16 | 280 | 13 |
| 9 | 321 | 325 | 68 | 71 | 6 | 1,289 | 3 |
| 10 | 281 | 291 | 59 | 61 | 16 | 286 | 7 |
| 11 | 301 | 305 | 65 | 62 | 3 | 1,164 | 0 |
| 12 | 385 | 399 | 83 | 78 | 12 | 296 | 10 |
| 13 | 373 | 383 | 75 | 84 | 10 | 1,061 | 0 |
| 14 | 341 | 357 | 79 | 82 | 11 | 271 | 7 |

The checks add between 0 and 17 cancelled flights on a day, of 103,688
flights. The swaps come in 2 sizes because the first day begins with
each aircraft at a number of days that its name gives, and the desk
swaps an aircraft a day before its last day.

These parts of maintenance are not in the plan.

- The work of a heavy check. A compiled schedule keeps some aircraft of
  each fleet out of its lines, and on each day some of those are in a
  heavy check: see
  [the aircraft out of the lines](#the-aircraft-out-of-the-lines). The
  plan knows which aircraft are out, for how many days, and when each
  comes back. It has no tasks, no hangar and no cost for the check.
- A spare for an aircraft that is out of place or over its limit. The
  desk gives a spare to a flight whose aircraft goes technical. A swap
  is between 2 aircraft that each have a line, and a spare has none.
- A defect that cannot be deferred as a fact of the aircraft. An
  aircraft goes technical only as an event that somebody adds, or as 1
  flight in 150 after check-in opens. A defect that can be deferred is
  in [defects and the minimum equipment list](#defects-and-the-minimum-equipment-list).
- The daily check. The A320's planning document has routine tasks at 36
  hours. The plan takes it that the crew or a mechanic does them where
  the aircraft is.
- Limits in flight hours or cycles. The limit is in days for each type.
- The mechanics and the hangars of a station. A station checks each
  aircraft that stands there.
- The cost of a check, and what a contractor charges. The scorecard has
  maintenance as a rate for each block hour, as before.

### Defects and the minimum equipment list

An aircraft in service finds defects: a pump that does not run, a light
that does not come on. An airline does not stop an aircraft for each of
them. Its minimum equipment list (MEL) names the items that can be
inoperative, for how long, and with which limits. A defect of such an item
is deferred. The aircraft flies with the limit of the item, and a
maintenance station closes the defect before the repair interval of the
item ends. Until 26 December 2026 the world deferred no defect.

The deferral is jetway's (`pkg/mel`): the item, its repair category, the
time at which its interval ends, and the check of a limit against a leg.
The plan has what the world makes up (`internal/dayplan/defects.go`): which
aircraft finds which defect, the list of items, the work, the parts, and
what a leg needs of its aircraft.

A defect that cannot be deferred is not in this section. 1 flight in 150
has its aircraft go technical after check-in opens, as before, and a spare
or a smaller aircraft takes the flight.

These are the rules that were read, each on the page that is named.

- **The repair categories.** Policy Letter 25 of the FAA's master minimum
  equipment list has 4 categories. Category B is 3 consecutive calendar
  days, category C is 10 and category D is 120. The day on which the
  defect was recorded is not counted: a defect that is recorded at 10 a.m.
  on 26 January has a 3-day interval that ends at midnight the 29th.
  Category A has the interval that the remarks of the item give. The page
  [code7700.com/mel.htm](https://code7700.com/mel.htm) has paragraph 24 of
  revision 20 of the letter, of 17 December 2012.
- **After the interval.** An operator flies an aircraft after the interval
  only when the defect is rectified or the interval is extended:
  ORO.MLR.105(e)(3) of Regulation (EU) No 965/2012, as the United Kingdom
  keeps it
  ([legislation.gov.uk](https://www.legislation.gov.uk/eur/2012/965/annex/III/division/subpart+mlr)).
  Paragraph (f) has 1 extension of the same length for categories B, C and
  D. jetway has the extension. No carrier of the world extends an
  interval.
- **The record.** The records that name the inoperable equipment must be
  available to the pilot
  ([14 CFR 121.628](https://www.law.cornell.edu/cfr/text/14/121.628)).
- **A flight to a station.** A special flight permit is for a flight to a
  base where repairs are done
  ([14 CFR 21.197](https://www.law.cornell.edu/cfr/text/14/21.197)). An
  aircraft whose defect is over its interval flies empty to a station and
  to no other airport, as an aircraft that is over the limit of its check.
- **60 minutes from an airport.** An aeroplane with 2 engines needs an
  approval for a route with a point more than 60 minutes from an adequate
  airport, at its speed with 1 engine inoperative
  ([14 CFR 121.161](https://www.law.cornell.edu/cfr/text/14/121.161)).
- **Category I.** A Category I approach has a decision height of 200 feet
  or more and a runway visual range of 550 m or more: Annex I of
  Regulation (EU) No 965/2012 as it stood on 31 January 2020
  ([legislation.gov.uk](https://www.legislation.gov.uk/eur/2012/965/annex/I/2020-01-31)).

These were not read. Each master list of an aircraft type is a file, and
no file was opened: the category of each item below is the world's own.
The pages of EASA for CS-MMEL refused the tools. No public page gave a
rate of defects for a fleet, a rate of labour, or the hours of work that
close a deferred defect.

| Number | Value | Source |
| --- | --- | --- |
| Aircraft that find a defect which can be deferred | 1 in 8 on a day | The world's own. The only count that was read is of 1 Airbus A310 in 2006: 50 defects in 2 months, of which 29 were fixed before the next flight, and the others were deferred under the list ([S7 Airlines Flight 778](https://en.wikipedia.org/wiki/S7_Airlines_Flight_778)). |
| The part of a defect | The hub has each part. 1 other station in 2 has it. | The world's own |
| A part that a station orders | The carrier sends it to where the aircraft is: it is at each station for a stand that begins 1 day later | Pratt & Whitney Canada took orders until midnight for delivery the next day in 2010 ([AIN](https://www.ainonline.com/aviation-news/business-aviation/2010-10-20/pwc-cuts-aog-parts-shipments-24-hours)). The rule is the world's own. |
| The work on a defect | 30 to 240 minutes by item, 2 mechanics, 90 dollars for 1 hour of 1 mechanic | The world's own |
| Sending a part | 1,500 dollars | The world's own |
| The longest wait at the gate for work that the desk chooses | 120 minutes | The world's own |
| The longest delay with which the desk keeps a flight that a limit stops | 180 minutes | The world's own |
| Fog | A weather system that cuts the arrival rate of an airport to 0.60 or less. The runway visual range is 300 m. | The world's own. The weather of the world has no visibility. |
| The speed with 1 engine inoperative | 741 km in an hour, which is 400 knots | The world's own |
| A leg that needs a flight level above 250 | A leg of more than 180 minutes | The world's own |
| Defects that an aircraft has before the first day | The draw of the 3 days before, in 1 aircraft of 4, of 16 and of 64 | The world's own. The 14 days have fewer on a morning: the defect of the day before in 1 aircraft of 6 that found one, and that of 2 days before in 1 of 88. |

The world has 1 equipment list, for each carrier and each aircraft type.
An item number is a chapter of the ATA numbering and a section of the
world's own.

| Item | Category | In 1,000 defects | Work | Part | Limit |
| --- | --- | --- | --- | --- | --- |
| 21-52 air conditioning pack | C | 40 | 180 minutes | 25,000 dollars | No flight above flight level 250 |
| 22-11 automatic landing system | C | 40 | 120 minutes | 15,000 dollars | No landing with a runway visual range under 550 m |
| 28-22 fuel pump of the centre tank | C | 30 | 150 minutes | 8,000 dollars | No flight of more than 300 minutes |
| 49-11 auxiliary power unit | C | 50 | 240 minutes | 30,000 dollars | No route more than 60 minutes from an airport |
| 78-31 thrust reverser | C | 30 | 180 minutes | 20,000 dollars | No landing in snow or freezing rain |
| 30-41 windshield heat | B | 60 | 150 minutes | 9,000 dollars | None |
| 34-41 weather radar display | B | 60 | 90 minutes | 6,000 dollars | None |
| 23-31 passenger address handset | C | 110 | 45 minutes | None | None |
| 25-21 passenger seat | C | 180 | 60 minutes | None | None |
| 33-41 exterior light | C | 130 | 45 minutes | 400 dollars | None |
| 38-31 lavatory | C | 110 | 90 minutes | None | None |
| 25-31 galley oven | D | 90 | 60 minutes | 3,000 dollars | None |
| 33-21 reading light | D | 70 | 30 minutes | None | None |

The 5 limits are the world's own. Each is from what a public page says of
the item, and the world's day can meet each.

| Limit | What was read | What the world's day has against it |
| --- | --- | --- |
| 1 air conditioning pack | A Boeing 737 leaves with 1 pack inoperative when its highest altitude is flight level 250 ([b737.org.uk](http://www.b737.org.uk/airconditioning.htm)) | A leg of more than 180 minutes needs a flight level above 250 for its fuel. Of the 103,688 flights of the compiled sky, 22,788 are that long. |
| No automatic landing | A Category II or III operation needs the airborne equipment for it installed and operating ([14 CFR 91.189](https://www.law.cornell.edu/cfr/text/14/91.189)). The world takes it that the aircraft lands in Category I and no lower. | Fog at the destination when the flight lands. The world draws 2 to 4 weather systems a day. On 24 January 2027 it draws 2, 1 of them is fog, and 219 flights land in it. |
| 1 fuel pump of the centre tank | A Boeing 757 leaves with 1 such pump inoperative when the fuel in the main tanks takes it to an airport after the other pump fails ([NASA Callback 501](https://asrs.arc.nasa.gov/publications/callback/cb_501.html)) | A flight of more than 300 minutes: 5,908 flights of the compiled sky |
| No auxiliary power unit | An extended operation beyond 180 minutes needs the unit ([14 CFR 121, Appendix P](https://www.law.cornell.edu/cfr/text/14/appendix-P_to_part_121)). The world takes it for each extended operation. | A route with a point more than 60 minutes from each airport of the schedule: 2,579 flights of the compiled sky. The route is the great circle, and the plan looks at a point each 50 km. |
| 1 thrust reverser | Aircraft leave with 1 reverser inoperative under the list, and Brazil closed 1 airport to them when its runways are wet ([The Aviation Herald](https://avherald.com/h?article=3f7431e7)) | Snow or freezing rain at the destination: weather that somebody adds with that kind, or the snow that a drawn system brings to an airport by its climate ([de-icing](#de-icing)). Until 26 December 2026 a drawn system had no snow. The 14 days of this section were flown for a date with no snow, and no leg of them was stopped for this limit. |

The plan works a defect by these rules.

- **An aircraft finds a defect.** The draw is from the name of the
  aircraft and the day of the world. It gives the item and a minute of
  the day. An aircraft that flies at that minute finds the defect when it
  lands.
- **The plan has the defects of the day when the day begins,** as it has
  the delays. The list for a seat has a defect from the minute at which it
  is found. A desk decides about a leg 150 minutes before the leg leaves,
  with the day as the plan has it: it can decide for a defect before the
  defect is found.
- **A stand at a maintenance station does the work.** The hours of a
  stand do 1 thing at a time, and a piece of work that does not end in the
  stand is not begun. The order is this. First the defects that hold the
  aircraft: one that is over its interval, and one that a seat chose to
  fix. Then the routine check, when the aircraft must have it in the next
  2 nights. Then the other defects, in the carrier's order. The check of
  an aircraft that can wait for it has the hours that are left, when they
  are 6.
- **The work on a defect that the day found begins when it is found.**
- **The night is 1 stand.** When the day ends, the plan works the night
  of an aircraft with an open defect to the first leg of its line on the
  next day.
- **An aircraft with no leg on a day stands.** With
  [the days of the week](#the-days-of-the-week), an aircraft can have no
  leg on a day. It stands where the day began with it, and its stand goes
  on from the night before to its first leg of a later day. A station
  does the work in that stand as in a night, with the part that is there
  for a stand of that day. The work of a day does not begin before the
  first minute of the day. At an airport that is no station the defects
  stay open, and their intervals go on. The aircraft is in the list of
  the carrier's defects on the day, and the lever `fix` chooses for 1 of
  its defects. The plan takes it that the aircraft had its check in the
  stand, as before. Until 27 December 2026 an aircraft that stood a day
  began the next day with no defect: no station did the work, and the
  work had no cost.
- **A part costs a day.** The first station that does not have the part
  orders it, 1 time for a defect, and the carrier sends the part to where
  the aircraft is. The aircraft flies with the defect open. A stand at a
  station that begins 1 day later or more has the part, and a station that
  has the part in its store has it before.
- **An aircraft over the interval of a defect does not fly.** Each leg
  that it was to fly has no aircraft, with the reason `no aircraft: N123
  is over the repair interval of a defect`. It flies empty only to a
  station. A leg that leaves after the midnight of the last day does not
  fly either.
- **A limit stops a leg.** The plan checks each leg against the limits of
  the open defects of its aircraft, with the times that the leg has. A leg
  that a limit is against has no aircraft, with the reason `no aircraft:
  N123 cannot fly this leg with a defect`.
- **A recorded day finds no defect.** The record is trusted, as it is for
  the checks.

A carrier chooses 3 things, and a seat that has taken maintenance control
is asked.

- **Fix now, or defer.** A defect that is found at a station which has
  the part can be fixed at the gate: the aircraft does not leave before the
  work is done, and its leg waits. The lever `defects` sets the policy.
  With `limits`, the carrier fixes a defect whose limit stops a later leg
  of the aircraft on the day, and defers each other. With `fix` it fixes
  each, and with `defer` it defers each. The desk has a flight wait 120
  minutes at the most. A carrier that sets none has `limits`. A seat is
  asked about each such defect when it is found, with the policy's choice
  as the default. The lever `fix` chooses for 1 open defect, and has no
  longest wait: a leg or a ferry of the aircraft waits for the work.
- **The order of the work.** The lever `defects` sets it too: `due` closes
  first the defect whose interval ends first, `limits` a defect that has a
  limit, and `short` the defect with the least work. A carrier that sets
  none has `due`.
- **A leg that a limit stops.** The desk swaps the aircraft with one of
  its type at the station, when the swap leaves no more passengers on
  cancelled flights. With no swap it holds the flight until the weather at
  the destination has ended, or has the defect fixed at the gate, when the
  flight then leaves 180 minutes late or less. It takes the shorter of the
  2. When none of these helps, the flight stays cancelled. For an
  aircraft that then has no leg to fly today, the desk chooses the work on
  the defect, and sends the aircraft empty to the nearest station of the
  carrier that has the part. The aircraft does not leave that station
  before the work is done: a ferry that takes it back to its line waits
  for the work. An aircraft that stays at an airport which is no station
  keeps its defect, and the limit stops the same leg on the next day. A
  seat is asked: the desk's rule, the wait,
  the work at the gate, or cancel. The levers `swap`, `retime`, `fix` and
  `ferry` do the same by hand.

The desk takes an aircraft to a station for a defect, as it does for a
check. Each hour it looks for the aircraft whose defect must be closed in
the next 2 nights and whose night is at no station. It swaps such an
aircraft with one whose day ends at a station, and on the last day it
sends the aircraft empty to the nearest station. It sends an aircraft that
is over an interval there at once.

The work is on the maintenance line of the scorecard when it is done: the
labour, the part, and the sending of a part to a station that did not have
it. The work on an aircraft that another carrier flies is in what the
carrier pays that carrier. A flight that waits at its gate has the cost of
its delay.

`GET /carrier/<code>/aircraft` has the defects (`defects`): each open
defect with its item, its category, the day of the world by which it is
closed (`due_day`), the days left, its limit, its work, where its part is,
the station where the night to come closes it, and the legs of today that
its limit stops (`stops`). It has the defects that the day closed with
their cost, the policy, and the equipment list. The page of the operations
centre has the same table.

Quote [the baseline of 14 days](#the-baseline-of-14-days) and not the
table below, which was flown without the calendar, the snow of the
climate, the gates of 2 sizes and the dispatch desk.

**The 14 days.** 14 days of the compiled sky with the rosters, the
checks, the airports and the desks on autopilot, flown for 24 January 2027
with no calendar, before the defects and with them (26 December 2026).
Each figure is of 1 day. A leg that a limit stops is counted when the desk
decides about it.

| Day | Cancelled, before | Cancelled, with the defects | Out of place, before | Out of place, with the defects | Defects found | Defects closed | Open when the day ends | Open after the night | Aircraft over an interval | Legs that a limit stops | Of them with another aircraft | Of them fixed at the gate | Of them cancelled |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| 1 | 321 | 343 | 64 | 70 | 3,997 | 3,096 | 2,195 | 714 | 0 | 39 | 21 | 3 | 14 |
| 2 | 303 | 327 | 52 | 61 | 3,905 | 3,873 | 2,227 | 696 | 0 | 45 | 27 | 4 | 14 |
| 3 | 309 | 332 | 65 | 69 | 3,921 | 3,915 | 2,233 | 710 | 0 | 32 | 11 | 4 | 17 |
| 4 | 344 | 367 | 64 | 71 | 3,932 | 3,964 | 2,201 | 708 | 0 | 50 | 31 | 2 | 17 |
| 5 | 416 | 448 | 71 | 73 | 3,935 | 3,830 | 2,306 | 738 | 1 | 40 | 19 | 2 | 19 |
| 6 | 353 | 387 | 71 | 82 | 3,972 | 4,055 | 2,222 | 708 | 0 | 45 | 25 | 1 | 19 |
| 7 | 382 | 405 | 77 | 87 | 3,996 | 3,952 | 2,266 | 705 | 0 | 36 | 19 | 2 | 15 |
| 8 | 318 | 355 | 71 | 88 | 3,938 | 3,965 | 2,239 | 715 | 0 | 52 | 28 | 4 | 20 |
| 9 | 347 | 369 | 67 | 83 | 3,990 | 3,921 | 2,308 | 726 | 1 | 44 | 21 | 3 | 20 |
| 10 | 316 | 325 | 75 | 74 | 3,906 | 3,961 | 2,253 | 683 | 2 | 38 | 17 | 7 | 14 |
| 11 | 366 | 383 | 72 | 74 | 4,031 | 4,009 | 2,275 | 693 | 0 | 48 | 32 | 2 | 14 |
| 12 | 437 | 449 | 83 | 90 | 3,962 | 4,001 | 2,235 | 688 | 0 | 35 | 14 | 1 | 19 |
| 13 | 454 | 439 | 92 | 96 | 3,984 | 3,971 | 2,248 | 668 | 0 | 38 | 19 | 1 | 18 |
| 14 | 324 | 356 | 67 | 68 | 3,929 | 3,951 | 2,226 | 699 | 2 | 36 | 21 | 4 | 11 |

The figures do not grow from day to day. The mean of the first 7 days is
2,236 open defects when the day ends, and that of the last 7 is 2,255.
The night closes 1,481 to 1,582 of them. Of the 668 to 738 that are open
on the next morning, 639 as a mean are of the day before, 45 of 2 days
before, and 20 are older. Each defect that is found is deferred, but for
those that are fixed at the gate: 7 to 17 legs a day wait at their gate
for that work, 621 to 1,574 minutes in all.

The defects add 21 cancelled flights on a day as a mean, of 103,688, and
7 aircraft out of place. In the 14 days the desk decided about 578 legs
that a limit stops: 413 for 1 pack, 100 for the auxiliary power unit, 61
for the fuel pump and 4 for the automatic landing system. It gave 305
another aircraft, held 2 for the weather, had the defect of 40 fixed at
the gate, and cancelled 231. It sent about 130 aircraft empty to a station
for the work. 7 defects were over their interval at the end of a day, 6 of
category B and 1 of category C, and 9 flights in the 14 days were
cancelled for an interval.

The work costs 21.7 million to 24.3 million dollars a day on the whole
sky. The first day has no work of a night before, and costs 11.7 million.

On each of the 14 days the airports worked again when the day ends change
no flight, and the plan gave up on no line. A day of the probe takes 171
to 762 s to compute with the defects, 404 s as a mean, and 322 to 1,178 s
before them, 709 s as a mean. The machine had other work in the 2 runs,
and more in the run before: the 2 times are not held against each other.
The 14 days with the defects took 145 minutes of processor time.

2 flights of these days before the last one were stopped, because their
figures grew. In the first, a station that did not have a part ordered it
again at each stand, and the order of the station before was lost: 15
aircraft were over an interval on the second day and 22 on the third. The
carrier now sends the part to where the aircraft is. In the second, an
aircraft whose line begins at an airport that is no station had its first
leg cancelled on each day for the limit of its defect: the desk decided
about 40 legs that a limit stops on the first day and 73 on the ninth. The
desk now sends such an aircraft to a station.

These parts are not built.

- An item of category A. jetway has its intervals in flights, flight
  hours and flight days, and the world's list has no such item.
- The extension of an interval.
- A list for each aircraft type and each carrier.
- The maintenance procedure and the operational procedure of an item as
  work: the plan has no minutes for them.
- The mechanics, the hangars and the store of a station. A station works
  each aircraft that stands there, and the store is a draw.
- More fuel for a flight at a low flight level.
- A defect of an aircraft out of the lines, and a spare for a leg that a
  limit stops.
- A defect that somebody adds to the day.
- The defects in a projection of the operations centre. A projection
  plays the day from the schedule, and finds no defect.

### A world that stops and starts again

A world that is stopped and started again continues its day. With
`-state`, the world keeps the day in 2 files beside the state file, and
reads them when it starts. Each flight then has the fate that it had,
each aircraft is where it was, and each duty has the crew that it had.

The clock of a world is the machine's time of day multiplied by the
pace, so a world that starts later is later in its day. The day's loop
starts at the minute that the clock has. A world that starts in the
middle of a day for the first time does the same.

A flight whose time of departure passed while the world was down is
taken as flown at its time. A cancellation that the world announced
before the stop stays announced. When the clock has passed midnight
while the world was down, the saved day has ended. The world then begins
a new day as it does at midnight.

Until 23 December 2026 a world that started again built the day from the
schedule. Each cancellation, swap, ferry and positioned crew of the day
was gone, each aircraft was where the schedule has it, and the crews'
records began again from the past that the roster draws.

The 2 files have different sizes and change at different times.

| File | Contents | Written | Size on the whole sky |
| --- | --- | --- | --- |
| `state.json.day` | The plan, the crews of the day, and what the world has told others | Each 2 seconds at the least, at midnight, and when the world stops | 7.5 MB |
| `state.json.crew` | Each crew member's record of the last 28 days | At midnight, and with the first write after a start | 60.1 MB |

The day file has 3 parts.

- **The plan.** It has each flight's fate, the cancellations that the
  world has heard and the flights that reported ready. It has the
  weather and the regulations with their slot lists. It has the swapped
  legs, the ferries and the positioned crews. It has each crew that
  changes aircraft, as the line of its first aircraft left it. It has
  where each aircraft began the day and where the day leaves it. It has the days since each
  aircraft's check, and the aircraft that each line has for the morning.
  It has the open defects of each aircraft, the day of the world, each
  carrier's policy for its defects and what a seat chose for a defect.
- **The crews of the day.** It has each duty with its crew and its
  callouts, the sick calls and the standby members. It has the next
  member in turn of each pool, and the agreements.
- **What the world has told others.** It has the cancellations that were
  announced and the questions that the desks asked, with the aircraft
  whose check a seat was asked about. It has the
  departures that wait for connecting passengers, and the airports that
  are closed.

Each time in the file is a minute of the day. A world that starts again
under another date has the same day.

The whole sky has 103,688 flights and 746,003 crew members of 515
rosters, with the cabins. The sizes are of 27 December 2026. The times
are of 23 December 2026, on an older world file with 913,411 crew
members: the day file was 6.3 MB then and the file of records 73.4 MB.
The figures are from an Apple M2 Max.

| Step | Time | Size |
| --- | --- | --- |
| The world reads the day from the plan and the rosters | 0.12 s | |
| The day as gob | 0.09 s | 19.6 MB |
| The day as JSON | 0.26 s | 115.1 MB |
| The day file, compressed | 0.08 s to write, 0.17 s to read | 7.5 MB |
| The file of records, compressed | 0.83 s to write, 0.83 s to read | 60.1 MB |
| The file of records, not compressed | 0.09 s to write, 0.02 s to read | 149.5 MB |
| The world puts the day and the records back | 0.22 s | |

The state file is 1 JSON document that the world writes after each
small change. The day is not in it, because the day as JSON is 115.1 MB.
The 2 files are gob, compressed with DEFLATE at its fastest level.

The world writes the day file each 2 seconds at the least, and waits 20
times as long as its last write took. On the whole sky a write takes
0.3 s with the reading of the day, and the day file is at most 6 seconds
old. The world does not ask whether the day has changed. A flight
leaves in each turn of a world that flies, and the day has changed.

A crew member's record is 200 bytes and changes only at midnight, so the
records have a file of their own. The world writes it at midnight, while
the clock is held. It holds a copy of the records while it writes them,
which is 183 MB on the whole sky.

These rules apply when a world starts from the files.

- **The flights of the time that the world was down.** The plan has
  each as a flight that has left. Its aircraft and its crew are where it
  took them. It lands when its time of arrival is still to come. The
  world sends no message for its departure, and announces no
  cancellation whose flight was due in that time.
- **What the carriers' systems hear.** A carrier's own system starts
  with the world and has forgotten the day. The world tells it again of
  each cancellation that was announced before the stop. The flight is
  closed for sale, and the passengers still on it are queued to be
  moved. Distribution, the flight plan and the slots are not told
  again.
- **Questions.** A question that a seat had open when the world stopped
  is asked again. A question that was answered is not.
- **A midnight while the world was down.** The clock is then before the
  minute that was saved, or a day of the world's time has passed. A
  world that starts at another pace has another clock, and can be in
  this case. The crews' records take the saved day as the plan had it.
  The plan of the new day is built from the schedule, with each aircraft
  where the saved day left it, and the books are written again. The
  world does this once, however many midnights passed.
- **A changed schedule.** A world that starts with other flights builds
  its day from that schedule. Each crew member's record goes to the
  member in the same place of the same pool, and each aircraft begins
  where the saved day has it.
- **A stop in the middle of a midnight.** The records are written before
  the day file. When the records are of the day after the day file's,
  the saved day is in the records, and the world begins the new day.

A world writes the day once more when it stops: when its owner stops it,
or at the moment a signal ends it. A question that a seat has open takes
its default when a signal ends the world. The day file can have what
that default did. A world that stops with no warning has the day of its
last write.

A world on several machines keeps the day on each machine that has a
state file of its own. A region with no such file keeps what a restart
must not forget at the core, as 1 JSON document of at most 8 MB inside
the core's state file. The day does not go that way: the day of the
whole sky is 115.1 MB as JSON. Such a region builds its day from the
schedule when it starts again, as before. The core then tells it the
clock, the calendar day, the fares and the closed airports.

## The agreements

Each carrier has three agreements: pilots, flight attendants and ground
staff. Each agreement has a pay scale, credit rules, a reserve share, a
sick rate, a grievance cost, a signing date and an amendable date. The
numbers are synthetic. They are drawn from the carrier's code and scaled
by the carrier's country. The scale is shaped like a published North
American agreement. A captain on a narrowbody at the top of the scale
earns about 330 dollars an hour at a US carrier, a first officer about two
thirds of that, and a flight attendant about 60 dollars.

The credit rules are jetway's `crew.PayRules`. A duty is credited the
greatest of these four amounts:

- the block time, scheduled or flown, whichever is greater (pay
  protection),
- a duty rig of 1 hour for every 2 hours on duty,
- a trip rig of 1 hour for every 3.5 hours away from base,
- a minimum day.

That rule is the one that section 11.D of the American Airlines flight
attendants' On-Duty Contract Guide (APFA, April 2016) states. A jetway
test uses the guide's numbers. Credit beyond the schedule's is paid at
time and a half. A duty on a day off is paid double. Per diem is paid by
the hour away from base, and a crew that ends its day away from a base
sleeps in a hotel. A reserve on call who is not called is paid the
reserve guarantee.

### Standing

An agreement is in force, amendable, in negotiation or at an impasse.
About two thirds start in force. The standing changes the sick rate. Talks
raise it by two fifths, and an impasse raises it 2.6 times. The standing
also changes how often the union grieves a day-off assignment, from 3 in
10 in force to 9 in 10 at an impasse. At an impasse, the union allows no
day-off assignments.

An agreement that is not in force has an open proposal: a raise that the
union asks for. At 06:00 each day the labour relations department answers
it:

- Accept: the scale rises by the ask at once, and the agreement is in
  force for 4 years.
- Counter at half the ask: the union takes it about half the time. If the
  union does not take it, the talks go on and the union asks for less.
- Refuse: the talks break down. The union allows no day-off assignments,
  and sick calls more than double from the next day.

The autopilot counters. A seat that runs labour relations by hand gets a
decision.

## Costs on the scorecard

The scorecard prices the day's people from the roster:

- **crew**: the crews' credit at their rates, the per diem and the hotels.
  A cancelled duty is still paid, because of pay protection.
- **crew premiums**: extensions and day-off assignments.
- **reserves**: the guarantee of the reserves on call who were not called,
  and of the standby crews brought in at half again.
- **labour**: the grievances, at the agreement's cost.
- **ground staff**: overtime for the turn team kept on past a delay of 15
  minutes, and for the agents who rebook a cancelled flight's passengers.

The scorecard prices each de-icing of a departure: the fluid and the
service, by the seats of the aircraft.

- **de-icing**: $2,500, $5,000 or $10,000 for each de-icing of a flight
  that has left its gate. An aircraft that is de-iced again costs that
  again. See [de-icing](#de-icing) for the figures that were read.

The scorecard also prices what passengers are owed under the law that
covers their flight (`internal/rights`):

- Regulation (EC) 261/2004 and the United Kingdom's retained copy pay EUR
  250, 400 or 600 (GBP 220, 350 or 520) by distance. They pay for a
  cancellation announced on the day, and for an arrival 3 hours or more
  late. They do not pay when weather or air traffic control caused the
  disruption, which are extraordinary circumstances under Article 5(3).
  They halve the amount when the alternative arrives within 2, 3 or 4
  hours. They owe meals after 2, 3 or 4 hours whatever the cause, and a
  hotel when the wait runs overnight.
- United States law pays no compensation. 14 CFR 260 owes a refund when a
  passenger does not take the alternative after a cancellation or a delay
  of 3 hours domestic or 6 hours international. The large US carriers'
  published customer service commitments give meals and hotels when the
  carrier caused the disruption.

The amounts and thresholds are the regulations'. The text of 261/2004 is
the adopted text on legislation.gov.uk. The cost of a meal, a hotel, the
exchange rates and the share of passengers who take a refund are the
world's numbers.

## The operations centre

Each carrier's operations centre is at `/noc/<code>`. Its JSON is at
`/carrier/<code>/noc`. It has the laws that the world holds the
carrier's things against, 1 row for each in the table "The laws of your
day": C1, N1 and L1 to L7, each with the things that were held, the
breaches, and the first 3 breaches in words ([laws.md](laws.md)). Under
the table a form gives the time that each party holds for 1 flight
(`/carrier/<code>/times`). In the part of the aircraft a form gives the
line of 1 aircraft for each day of the week (`/carrier/<code>/line`). It
shows these signals:

- the weather systems forecast or in force over the carrier's stations,
  with the carrier's arrivals in each,
- the Network Manager's regulations on the carrier's flights, and the
  initiatives of the command centre of the United States, each with its
  kind, its rate and its scope (see [Flow management in the United
  States](#flow-management-in-the-united-states)),
- the day so far: late, cancelled, cancelled for crew, slotted, reserves
  called, crews on the extension, the crews that change aircraft, the
  legs that wait for such a crew and their minutes, the legs whose crew
  kept its aircraft, departures that waited for connecting passengers,
- the crews: who is flying, on call, called out or sick, the pilots with
  the least time left under a cumulative limit after today's duty, and the
  agreements,
- the events added to the day.

![United's operations centre at 10:59 on a six-carrier US world, with weather over Newark, Denver, Orlando and Chicago. A projection of 300 plays puts the expected cost of absorbing the weather at $419,000. Thinning would cost more on this day. The pilots nearest a limit have minutes left under 100 hours in 672.](the-noc.jpg)

Three hours before a weather system reaches the carrier's stations, the
operations centre projects what the system will cost under each of its 4
policies:

- **absorb**: fly the schedule and take the delays.
- **thin 15%** and **thin 30%**: cancel that share of the carrier's
  arrivals into the weather that are still on the ground, in its window,
  now. An arrival is cancelled as a round trip that leaves its aircraft
  where the aircraft's next leg begins: with the leg out of the airport
  before it, when that leg has not left, or with the leg straight back
  after it. The round trips go first, and among them the cheapest. An
  arrival that is no part of a round trip goes with the aircraft's next
  departure out, and the plan cancels the legs after it that have no
  aircraft. The flights that still operate get the slots, and the
  cancellations are announced with every message a cancellation sends.
- **standby crews**: bring in 2 standby crews at each crew base under the
  weather. A standby crew is a set of volunteers on a day off, paid half
  again to sit reserve.

The operations centre then sends a decision to the seat that runs it,
with each policy's expected cost and its 95th percentile. The default is
the cheapest policy. The autopilot of a carrier that nobody runs takes no
part, unless the world runs with `skyd -noc-autopilot`. In that case
every carrier's operations centre projects and acts. That costs CPU in
proportion to the number of carriers that the weather touches.

The plan holds the true weather. The operations centre sees a forecast
of it. The onset is known to within a quarter of the lead time, the
duration to within three tenths, and the rate to within a tenth.

## Projections

A projection plays one carrier's day many times through the same plan and
roster as the world (`internal/noc`). Each play draws a value for every
uncertainty in the scenario. It then builds the day with that weather,
those ground stops, that sick rate and those aircraft gone technical. It
staffs the day with a copy of the carrier's roster and prices it. The
price of a play is the sum of these amounts:

- the revenue lost: refunds, and passengers with nothing to rebook onto,
- the compensation and care owed,
- the crews and the ground staff,
- a delay cost of 50 dollars a minute past 15 minutes for fuel, aircraft
  time and goodwill (the world's number),
- the de-icings of the carrier's departures, each at the cost of its
  aircraft's size (`deice_cost`, with the count `deiced`).

A play has the carrier's policy for de-icing. The forecast of a system
that the world drew has the airports of the system's snow, so a play of
it has the de-icing at those airports.

Passengers of a cancelled flight go onto the carrier's next flight over
the same pair with seats free, the same day if possible, or the next
day. At the carrier's hubs, a share of the passengers on a late arrival
connect onward. None of them miss the connection at 30 minutes late, and
all of them miss it at 150 minutes late. A missed connection is
compensated on the delay at the final destination, as the Court of
Justice ruled in Folkerts (C-11/11). A hub here is any station that takes
1 in 12 of the carrier's arrivals.

The cost of the disruption is each play's price less the price of a calm
day. The projection reports the mean, the standard error, the 95 per cent
interval of the mean, the 5th, 10th, 50th, 90th and 95th percentiles, a
histogram, and the same statistics for every count: cancellations, delay
minutes, missed connections, crew cost and revenue lost.

The tools use these methods:

- **Monte Carlo** (`"method": "mc"`) draws every uncertainty
  independently for each play.
- **Latin hypercube sampling** (`"lhs"`, the default) divides each
  uncertainty's range into as many strata as there are plays, and draws
  each stratum once. With few plays, the error of the mean is smaller than
  with plain Monte Carlo for the same cost.
- **Common random numbers.** Every policy is played on the same draws. The
  difference between two policies is computed play by play, and its
  interval excludes the noise of the weather. A policy that saves 18,000
  dollars plus or minus 1,500 is better than absorbing the weather. The
  interval of its mean cost alone would not show that.
- **Sensitivity.** Each uncertainty is set alone to its 10th and 90th
  percentiles, with the others at their medians. The swings are sorted by
  size. This is a tornado diagram, and it shows which uncertainty the
  answer depends on most.
- **Stress cases.** Every uncertainty is set to the same quantile in its
  adverse direction: the event happens, runs long and cuts deep. P50 is
  the expected case, P90 the bad day and P99 the severe day.
- **Historical bootstrap.** When the world is a recorded day, or
  `skynoc -history` names one, each play draws every flight's own delay
  from the recorded day's delays. The background day then has the shape of
  a real one, and the disruption is measured against it.

An event has a probability. A PROB30 group in a forecast happens in 3
plays in 10.

### Scenarios

A scenario is a list of events in JSON. Each uncertain number is a
distribution:

```json
{"name": "storm over the hub", "events": [
  {"kind": "weather", "airport": "ORD", "probability": 0.7,
   "onset":    {"kind": "triangular", "a": 780, "b": 840, "c": 900},
   "duration": {"kind": "triangular", "a": 180, "b": 240, "c": 360},
   "factor":   {"kind": "triangular", "a": 0.35, "b": 0.45, "c": 0.6}},
  {"kind": "sickout", "onset": {"kind": "fixed", "a": 0}, "duration": {"kind": "fixed", "a": 1440},
   "rate": {"kind": "uniform", "a": 0.04, "b": 0.1}}]}
```

The event kinds are `weather` (the airport's arrival rate falls to
`factor` of normal), `groundstop` (departures to the airport are held),
`closure` (the airport is closed both ways), `sickout` (a share of the
carrier's crews call in sick) and `aog` (a number of the carrier's
aircraft go technical in the window). Times are minutes from the day's
midnight UTC. The distributions are `fixed`, `uniform`, `triangular`,
`normal` and `lognormal`.

### Real forecasts

A projection can take its scenario from the terminal aerodrome forecasts
(TAFs) that aviationweather.gov publishes. The service is the National
Weather Service's, is free, and covers stations worldwide. Each forecast
group that takes an airport's rate below 95 per cent becomes a weather
event:

- The group's flight category comes from the National Weather Service's
  definitions: LIFR below a 500-foot ceiling or 1 mile, IFR below 1,000
  feet or 3 miles, MVFR to 3,000 feet and 5 miles.
- The rate that a category leaves is the world's mapping: VFR 1, MVFR
  0.9, IFR 0.75, LIFR 0.6. Thunderstorms leave half, snow 0.6, freezing
  rain 0.45. Gusts of 35 knots take another fifth. Airports publish their
  own arrival rates by runway configuration, and this mapping does not
  use them.
- A PROB30 or PROB40 group happens with that probability.
- A TEMPO group lasts between a sixth and a half of its period, starting
  anywhere in it. The National Weather Service's TAF training (lesson
  4.4) says that each occurrence lasts an hour or less, and that together
  they cover less than half the period.
- A base or FM group holds for its period, and its onset is known to
  within half an hour.

`skyd -live-weather` reads the forecasts of the world's 40 busiest
airports every half hour. It adds the weather that they forecast, when
more likely than not, to the day as each forecast is issued. This is
meaningful at `-warp 1`, when the world's clock is the real one.

## Recovery by hand

A seat has 3 levers for a leg that has no aircraft or no crew. Each is a
kind of `POST /carrier/<code>/act`, and the Airline tab has a form for
each. `GET /carrier/<code>/aircraft` lists every aircraft: its type,
where it is, its next legs, the legs that it cannot reach, and whether
it has no more legs today.

| Lever | What it does |
| --- | --- |
| `swap` (`flight` and `board`, or `tail`; `with`, a tail or a flight; `with_board`) | The 2 aircraft take each other's legs that have not left. The crews stay with their legs. A leg whose crew comes off the other aircraft waits for that crew and 40 minutes more, and a leg that has not left does not leave before the minute of the swap ([laws.md](laws.md)). The lever makes no swap that leaves a leg with no aircraft that had one: it answers with those legs. The aircraft must be of 1 type: the crews are qualified on it, and the cabin that was sold is the cabin that flies. |
| `ferry` (`flight` and `board`, or `tail` and `to`; `minutes`) | The aircraft flies empty to where the leg begins, or to the airport `to`. It leaves 45 minutes from now, or in `minutes` when that is more, and takes the shortest block time that the schedule has over the pair. The leg waits for it. A ferry with a tail and `to` is for the first leg of that aircraft that has no aircraft at `to`, and that leg waits for it. A ferry ends at an airport of the world, and a ferry for a flight that has left is refused. Reserve pilots are called 1 time, and the ferry that was asked for first has the last of them. A ferry is held to the rule of a swap: it is not made when a leg that had an aircraft would have none, and the answer is then the refusal of the aircraft with those legs. |
| `position` (`flight`, `board`, `from`) | A reserve crew from a crew base rides one of the carrier's flights to the station of a flight that is cancelled for crew. The reserve must be able to report an hour before that flight, and the first flight to land is taken. The flight leaves 30 minutes after the crew lands, or at its own time when that is later. When the base of a duty has no legal member for a position, the reserve of the base that you name takes that position, and members of the duty's own base who are free take the others. When the crew does not come, the reason of the flight says so. |

A fourth lever, `reinstate` (`flight`, `board`; `minutes`), puts back a
flight that the day cancelled. The plan works the leg again, and the
flight flies only when its aircraft and a crew are there and no night
rule stops it. The flight leaves 45 minutes from the present or later.
It takes the first free slot in each regulation that held it.
[run-a-carrier.md](run-a-carrier.md#a-cancelled-flight-that-is-put-back)
gives what the lever undoes and what becomes of the passengers.

A flight that somebody cancelled is free for the 2 crews of a change,
and the crew that was to take it can keep its own aircraft (see "The
crew that keeps its aircraft"). When the flight is put back, the crew
that came in on its aircraft flies it. Where that crew cannot, the crews
change as scheduled again, and the other leg can then wait for a late
crew. When the plan cancels the flight again, it works the day again
with the flight as it was, and the 2 crews are as they were.

A swap does not ask where the 2 aircraft are. An aircraft that is not
where its new leg begins does not fly that leg, and the answer of the
lever says so. A swap alone can make the day worse. The common recovery
is a swap and a ferry together: an aircraft that is at the station takes
the stranded legs now, and the aircraft that was left behind is ferried
in to fly that aircraft's later legs.

The crew that is with an aircraft flies its ferry: the crew of the leg
that did not fly. That crew is at the aircraft from the time its leg was
to leave, so a ferry leaves no earlier than that. The ferry is a leg of
the crew's duty and counts against its limits. When the crew cannot fly
it within the limits, a reserve at the station takes the duty over from
the ferry, 90 minutes later.

A ferry has pilots of its own when no crew is with the aircraft, or
when its crew cannot fly and the station has no reserve. A sick call at
report is the common case: the leg is cancelled, and the aircraft stays
with a crew that is 1 member short.

- At a crew base, reserve pilots are at the aircraft 90 minutes after
  the call. The ferry waits up to 8 hours for pilots who have had their
  rest.
- Away from a crew base, reserve pilots from a crew base ride one of the
  carrier's flights to the station. They must be able to report an hour
  before that flight, and the ferry leaves 30 minutes after it lands.
  The lever and the desk try the first 3 flights to land that fly.
- An aircraft that stood for the night away from a crew base has no
  pilots with it. A crew is at an aircraft because a leg brought it
  there, or because the aircraft is at the crew's base. The pilots ride
  a flight as above, and with no such flight the ferry does not fly: the
  answer is the refusal of the crew member's machine ([laws.md](laws.md),
  `laws.Sending`). Until 1 January 2027 the plan had pilots at such an
  aircraft from 0600, with no leg that carried them.

The pilots are 2. A ferry of 8 hours or more has relief pilots, as a
long-haul leg has. No cabin crew flies an empty aircraft. A ferry leaves
on the day on which it is asked for: the plan is of 1 day, and it
refuses a ferry that cannot leave before midnight. When no pilots can be
found, the ferry does not fly, and the lever says why.

A positioned reserve is on duty from the report for the flight that it
rides, as 14 CFR 117.3 counts a deadhead before a flight segment. It
does not count the ride as flight time. From that report the crew is on
its way: the plan made again keeps it for its leg, and no other leg has
its members. Before the report the crew is at its base, and a leg that
leaves earlier and asks first can have it. A crew whose ride is then
cancelled does not come, and is on call again.

A ferry sends a movement message when it leaves and when it lands, with
nobody on board. The scorecard has a line for ferry flights: the fuel,
the maintenance, the airports and the airspace of a flight with nobody
on it, from the minute it leaves.

When a cancellation leaves legs with no aircraft, the answer of the
`cancel` lever names them, and the operations seat gets a decision: let
the desk recover the line, cancel the legs, ferry the aircraft, or swap
with an aircraft of the type that is at the station, the ones with no
more legs today first. While the decision is open, the cancellations
are not announced.

The default is the desk's own recovery, and it is what a carrier does
that nobody runs. The desk tries the ways that a seat has: a ferry, a
swap with each of up to 4 aircraft at the station, and that swap with a
ferry for the aircraft that was left behind. After each, it positions a
reserve crew for a leg that has an aircraft and no crew. It tries each
way on the day as it stands, reads the day, and undoes it. It keeps the
way that leaves the fewest passengers on cancelled flights. Of 2 ways
that leave as many, it keeps the one with the fewer flights cancelled,
then the fewer minutes of delay that the passengers have, then the fewer
minutes of ferry flight, and then the fewer steps. It does nothing when
no way is better than the day as it is. It flies no ferry to or from a
closed airport. A swap that flies a flight of 250 passengers and leaves
one of 40 is therefore made, and the swap the other way is not.

The desk reads the lines that it works: those of the leg, of its
aircraft and of each aircraft that it can swap with. It also reads each
leg of another line that a way changes. 2 crews that change aircraft
with each other join their 2 lines, and a swap that gets one line back
can take the crew from a leg of the other. Such a leg is in the count
before and in the count after, so a way that flies 1 flight and leaves 2
others with no crew is not made.
On the compiled sky of 103,688 flights, the first day's crew
cancellations leave 369 legs with no aircraft. The desk is asked 185
times and gives the leg an aircraft 123 times: 37 times with a swap
alone, 22 times with a swap and positioned crews, 26 times with a swap
and a ferry, and 38 times with a ferry. That desk counts each flight as
1 passenger: the compiled sky is measured with no bookings.

The crew decision, 150 minutes before a flight that is cancelled for
crew, has a third choice away from a crew base: position a reserve, with
the flight that it rides and the time the flight then leaves. The desk
of a carrier that nobody runs positions the reserve when the flight then
leaves no more than 3 hours late, and cancels the flight when it would
leave later. On that first day the crew desk is asked 305 times and
positions 61 crews. With the 2 desks, and 40 aircraft sent home for the
morning, the day's cancellations fall from 675 to 305.

The numbers of this section are the world's: 45 minutes of notice for a
ferry, 30 minutes on the ground before one, 30 minutes from the arrival
of a positioned crew to its departure, 8 hours of waiting for rested
pilots, 3 flights tried as the ride of a ferry's pilots, and 3 hours as the
longest delay for which the crew desk positions a reserve.

## A desk that solves the day

The desk of [Recovery by hand](#recovery-by-hand) mends 1 line with the
aircraft of its station. When a day breaks many lines of a carrier, the
lines want the same aircraft and the same seats. The operations desk can
then give the whole day of the carrier to a solver and carry its plan out
(`internal/sim/solve.go`, `internal/dayplan/solve.go`). The solver is
jetway's `pkg/recovery`, which needs no world: jetway's
`docs/protocols.md` has its method, its tests and the pages that were
read.

**The desk does not do this by itself unless the carrier says so.** A
carrier that sets nothing has the policy `auto=off`: its desk mends line
by line as before, and it solves the day when a seat pulls the lever
`solve`. A seat or a model can ask for a plan at any time, and nothing
is carried out. On the 5 days that were measured, a plan that the desk
carried out cancelled more flights than the desks that mend line by
line, and fewer passengers missed a connection
([the days that break](#the-days-that-break)). The solver's day has no
reserve and no crew desk, and until it has, the choice is the
carrier's.

A line is in trouble when a leg of it that is still to come has no
aircraft or no crew, or leaves more than 60 minutes late. Each half hour
the desk counts the lines in trouble of each carrier.

- With 1 or 2 lines in trouble the desk mends each line as before. No 2
  lines then want 1 aircraft, and the line desk tries each way on the day
  itself and reads the result.
- With 3 lines or more the desk of a carrier whose policy has `auto=on`
  solves the day. It makes 1 plan in an hour, and another when more
  lines are in trouble than the last plan left. A carrier whose policy
  has `auto=off`, which is each carrier that sets nothing, has no plan
  until a seat pulls the lever `solve`.

The numbers 3, 60 minutes and 1 hour are the world's. An ordinary winter
day of a world of 12 carriers of Europe had 9 to 69 lines in trouble for
each carrier with no event, so a desk with `auto=on` solves each day of
that world: [known-defects.md](known-defects.md) has the entry.

### What the solver has

The desk gives the solver the day of the carrier from the present
(`Plan.Problem`).

- **The flights** that have not landed and that have no final
  cancellation. The earliest time of a flight is the delay that the day
  gives it without its aircraft and its crew: its own, its slot, the queue
  for the runway, the de-icing and the night rule.
- **The aircraft**, where the plan of the day has them. An aircraft must
  end the day where its line ends. An aircraft with a check that is due
  in the night to come must end the day at the station of the check, at 4
  times the cost. An aircraft may not fly a leg that a limit of a defect
  stops.
- **The pilots of a ferry.** An aircraft on the ground says when it can
  leave as a ferry from where it stands, by the rule of the plan of the
  day for the pilots of a ferry. A crew that a leg which did not fly
  left with the aircraft flies it, from the minute at which that leg
  was to leave. At a crew base, reserves are with the aircraft 90
  minutes after a callout at the present. At another station the pilots
  ride the first flight of the carrier from a crew base that flies and
  whose report has not passed. The aircraft then names that flight, and
  the solver has the ferry leave 30 minutes after the flight lands in
  its own plan. With none of the 3, the aircraft flies no ferry from
  there. An aircraft in the air says nothing, and after an aircraft has
  flown a flight of the plan the solver has pilots for a ferry at each
  airport after 45 minutes.
- **The crews**, as the duties of the plan. A crew keeps its legs, and is
  where its duty has brought it. A leg that the plan has cancelled for
  its crew has no crew.
- **The airports** that take no landing, closed for that time.
- **The passengers**, as the parties of the carrier's own book: each
  booking with the flights of its trip that the carrier flies today, its
  passengers, and its share of what its flights sold. A booking of 2
  flights is a party that connects. A carrier whose book is on another
  machine has parties of 4 passengers by the count of each flight, and
  none that connects.

**The plan says how much of the book it has.** The desk reads the
flights of each booking of the day in 1 read of the carrier's store
(`store.HoldingsReader` of jetway), and puts the parties in the order of
the ids of their bookings. From a store that has no such read it reads
the bookings of the day (`store.DayReader`). Where the store has neither
read, or the read fails, the desk reads flight by flight. Each flight has
20 seconds of its own, and the flights have 5 minutes together. A flight
that the limits leave is counted in `unread`, and the desk asks the store
for no more flights. The desk then counts the seats that the book has
sold on each flight of today against the passengers of the parties on it. The plan has the
answer as `book`: `read`, `flights`, `unread`, `limited`, `sold`,
`in_parties`, `short`, `missing`, `whole` and `error`. A book is whole
when no flight is unread, no read of a flight is full, and the parties
of each flight have the seats that the book has sold on it.

The desk carries out no plan whose book is not whole. It mends line by
line, and the reason has the counts. A plan from a part of the passengers
moves the others with no count. `not_in_day` is the passengers of
bookings with no flight that has not landed. `count.passengers` is the
sum of `count.kept`, `count.moved` and `count.no_seat`, also when the
limit of time stops the search.

The read was measured on 31 December 2026 with the books of 6 carriers
in PostgreSQL: 438,213 bookings. United has 245,428 of them on 5,110
flights, with 491,801 passengers and 564,057 seats. Each figure is the
middle of 3 runs in turn, on a machine with other work and free memory.

| Read of United's book | Before | After |
| --- | --- | --- |
| the desk's read of the day, with the count of the seats sold | 32.5 s | 10.2 s |
| what the database sends for the day | 405 MB, sorted | 76 MB, not sorted |
| the bookings of 1 flight, a number below 1000 | 7,224 ms | 1.5 ms |
| the bookings of 100 flights | 35.9 s | 0.37 s |

Before, the desk read whole bookings in the order of their ids. The
database sorted 335 MB on disk before it sent the first booking. The
read took 32.5 seconds, and 95.1 seconds on the same machine when it had
no free memory: the limit of the read is 2 minutes. A read of 1 flight
took 7 seconds for a flight whose number has 2 spellings, because the
query tested each booking of the carrier (jetway v0.1.141,
`CHANGELOG.md`). The reads of 100 flights took 35.9 seconds. At that rate
the reads of 5,110 flights take 30 minutes, and they had no limit
together.

Before 30 December 2026 the desk had 1 minute for the reads of all the
flights of a carrier, and it went on with no word when a read failed. A
test has a carrier of 40 flights whose store fails after 25 reads: the
desk had 87 of 133 parties and 214 of 308 seats, and it carried a plan
out. It took a booking as of today from the time of its departure and
not from its date on the wire, which the store's reads go by, and it
lost a party of 4 on the whole book.

The solver has the moves of a desk: a flight that waits for passengers
who connect (20 minutes at the most, the bound of [the wait for
connecting passengers](#waits-for-connecting-passengers)), a cancelled
flight, a leg that another aircraft of the type flies, and a ferry. It
carries each party that loses a flight or misses a connection on the
earliest flights of the carrier that have seats.

### What a plan costs

Each cost of the solver is a line of the scorecard or the world's own
number (`recoveryCosts`). The weights of the carrier's policy multiply 3
groups of them.

| What | Cost | From | Group |
| --- | --- | --- | --- |
| A minute of a flight's delay past 15 minutes | $50 | the scorecard's line `delays` | cost |
| A cancelled flight, with no passenger counted | $6,000 | the world's own: 2 hours of delay | cost |
| A leg that another aircraft flies | $500 | the world's own. The scorecard has no line for it | cost |
| A minute of a ferry | the carrier's cost of a block minute | the scorecard's line `ferry flights` | cost |
| A passenger who lands 2 hours late, and 3 hours late | the mean of what the carrier's flights owe at those delays | the scorecard's line `passenger rights` | passengers |
| A passenger who misses a connection | the mean of what the carrier's flights owe at 3 hours | the scorecard's line `passenger rights` | passengers |
| A passenger with no seat today | $300 and half the fare | the estimate of a decision for a passenger of a cancelled flight, for the lines `refunds` and `other carriers` | passengers |
| A passenger who is moved to another flight of the carrier | $5 | the world's own | passengers |
| A minute by which a passenger lands late | $0.10 | the world's own. The scorecard has no line for it | passengers |
| An aircraft that ends the day where it must not | a ferry of 2 hours | the world's own | morning |

The solver has no cost for these lines of the scorecard:

- `reserves` and `crew premiums`. The solver calls no reserve and extends
  no duty. The plan of the day does that when it works the lines again.
- `denied boarding`. The solver puts no more parties on a flight than the
  flight has seats.
- `ground staff`, and the hotel and the meal of a passenger who waits.
- The fuel, the airport and the airspace that a cancelled flight does not
  use. A cancelled flight costs the carrier less to fly, and the solver
  does not count that.

### What the desk does with a plan

The desk carries the plan out with the levers that the plan of the day
has (`Plan.CarryOut`): the aircraft of each leg, each flight that the plan
cancels, each flight that it holds, and each ferry. The plan of the day
then works the lines again with its own rules: the crews, the reserves,
the slots, the queues and the gates. The day after it is the plan of the
day's own, and it can be other than the solver's. The desk counts the day
again with the solver's numbers and keeps the 2 counts (`done.then`).

- A leg has another aircraft of its own type only. The solver can give a
  leg to an aircraft of another type, with the passengers that a smaller
  cabin leaves, and the desk tells it that no type stands in for another:
  the world's swap is of 1 type.
- A flight that the plan cancels is announced at once, and the carrier's
  reservation system moves its passengers as after any cancellation
  ([run-a-carrier.md](run-a-carrier.md#the-passengers-of-a-cancelled-flight)).
- A ferry flies under the rules of the lever `ferry`: its crew, its 45
  minutes of notice and its 30 minutes on the ground. The desk asks for
  it as the desk that mends a line does: when no crew is with the
  aircraft and none is on call where it is, pilots from a crew base
  ride a flight to it, and the desk tries the first 3 such flights that
  fly. The step then says `with a crew from` and the crew base. A ferry
  that the day refuses is in the count `refused`.
- A leg that the plan does not fly, because the plan gave it to an
  aircraft at another airport, has that aircraft in the plan of the day
  too, and the plan of the day cancels it for its aircraft. The step
  says that the aircraft has the leg and that the plan does not fly it.
- A flight that the plan holds is worked at the place of its hold among
  the legs of the day, as the solver flew it: its aircraft can fly other
  legs first. The crew of a later leg of its duty is where the held leg
  begins. The hold stands while the flight's own delay reaches it.
- A flight that has left, and a flight whose cancellation was announced,
  are not changed.

A plan that does not cost less than the day with no move is not carried
out. A plan is also not carried out when the solver does not have the
day as the plan of the day has it: the flights that do not fly in the
solver's day with no move are more than 5 flights, and more than a fifth,
from the flights that the plan of the day has cancelled for an aircraft
or a crew. The desk then mends line by line and says the 2 counts. A plan that cancels more flights than the carrier's policy takes is
a decision of the operations seat, with 3 answers: `take` the plan,
with the cost of the day under it, mend line by line (`lines`), or
`leave` the day, with the cost of the day with no move. The default is
`lines`, and the desk of a carrier that nobody runs takes it.

### The levers, the route and the tool

| What | How |
| --- | --- |
| What the carrier wants of a plan | the lever `recovery` (`policy`): `passengers=`, `cost=` and `morning=` are the weights of the 3 groups, from 0 to 10, and `cancels=` is the most flights that a plan may cancel over those that the day has cancelled with no question to the seat. `auto=on` has the desk solve by itself from 3 lines in trouble, and with `auto=off` it solves on the lever `solve` alone. The carrier that sets nothing has `passengers=1 cost=1 morning=1 cancels=5 auto=off`. The answer says the policy as it is |
| Solve now | the lever `solve`: the desk solves the day at once and carries the plan out, or asks |
| A plan with nothing carried out | `GET /carrier/<code>/recovery?plan=1`, and with an event added: `event=closure` or `event=rate`, with `airport`, `in`, `duration` and `rate`. `seconds` is the solver's limit, 60 at the most |
| The desk | `GET /carrier/<code>/recovery`: `policy`, `trouble`, `solve_at`, `late_min`, and `last`, the last plan that the desk made, with `choice` and `done` |
| For a model | the tool `recovery` of `cmd/skyagent`, and `act` with `kind` `recovery` or `solve` |
| For a person | the operations centre's page, "A desk that solves the day": the policy, the last plan with its moves, and a form that asks for a plan |

A plan has `cost` and `before` in cents, `bound`, the `lines` of the cost,
`count` and `before_count`, `solve_ms`, `stopped`, and each of its
`moves` with `kind`, `flight`, `aircraft`, `was`, `cost`, `saves`, `why`,
`passengers` and `connecting`. A plan that cancels a flight of local
passengers in place of a flight whose passengers connect shows the 2
counts on each move.

### The days that break

`TestWhatTheDeskThatSolvesTheDayDoesOnAWorld`
(`internal/sim/solve_measure_test.go`) flies 1 day of a world file for 1
carrier, 2 times: with the desks as they were, and with the desk that
solves the day beside them. The carrier is the one with the most flights
at the airport of the event, and the other carriers have no desk. The
days are staffed from the rosters and worked each half hour, as the
world works them. The world file has no bookings, so the passengers are a
fill of the measure: 85 of 100 seats of each flight in parties of 4, of
which 14 in 100 connect off an arrival of the carrier, at $50 and $0.12 a
kilometre for a flight. The solver had 20 seconds for a plan. Each
figure is of 26 December 2026, on a machine that other work had at a
load of 40 to 90. The count of the passengers is the solver's count of
the day as the plan of the day flew it (`AsFlown`). The plan of the day
has no count of the crews that end the day out of place, and none is
measured.

**The plan carried out.** These days are of the code before the desk held
the solver's day against the plan of the day (see below): the desk
carried each plan out. Each cell is the desks as they were, and then the
day with the plan.

| The day | Flights cancelled | Passengers with no seat today | Who miss a connection | Minutes of delay of the passengers | Aircraft out of place tonight |
| --- | --- | --- | --- | --- | --- |
| Dallas/Fort Worth closed from 1400 to 1700, known at 1300 (US, 3,019 flights, 24 January 2027) | 71, 73 | 21,332, 19,812 | 4,896, 3,184 | 12,734,084, 12,148,116 | 31, 31 |
| 10 aircraft begin the day where their first leg lands (US, 24 January 2027) | 22, 31 | 12,292, 12,996 | 4,092, 2,892 | 8,999,732, 9,277,628 | 6, 9 |
| A winter system over Chicago O'Hare from 1400 to 2000 at 0.4 (US, 15 January 2027) | 42, 49 | 18,280, 17,180 | 6,060, 4,656 | 17,842,240, 17,274,408 | 15, 18 |
| The day as drawn, with the ground delay programs in Florida (WN, 3,330 flights, 15 January 2027) | 19, 22 | 6,020, 5,012 | 7,580, 6,640 | 15,172,996, 15,052,024 | 7, 7 |
| The same winter system on the recorded day of 26 November 2025 (UA, 2,330 flights) | 4, 23 | 4,004, 6,548 | 2,576, 2,500 | 8,656,264, 9,492,012 | 4, 11 |

| The day | `delays` | `passenger rights` | `ferry flights` | `reserves` | `crew premiums` | The solver's sum of the day as flown | Plans, and the solver's time |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Dallas/Fort Worth closed | $2,783,600, $2,548,350 | $1,275,639, $971,889 | $82,050, $49,675 | $693,008, $689,133 | $79,558, $76,645 | $18,598,163, $17,246,347 | 2, 40.0 s |
| 10 aircraft out of place | $1,744,050, $1,873,950 | $485,559, $601,569 | $54,075, $61,900 | $721,489, $693,862 | $67,705, $73,084 | $12,068,639, $12,306,499 | 1, 20.0 s |
| The winter system | $4,548,050, $4,320,750 | $1,485,972, $1,244,112 | $21,975, $41,950 | $625,755, $676,232 | $110,947, $109,982 | $20,270,068, $18,955,375 | 2, 40.0 s |
| The day as drawn | $3,250,900, $3,131,900 | $451,440, $483,180 | $5,800, $10,575 | $639,862, $638,521 | $86,797, $88,367 | $8,239,749, $7,573,408 | 1, 20.0 s |
| The recorded day | $2,278,650, $2,422,800 | $943,110, $1,029,810 | $0, $80,600 | $635,011, $554,975 | $62,152, $64,230 | $5,971,270, $7,346,174 | 1, 20.2 s |

Each plan stopped at the 20 seconds of its limit. The dollar figures move
with the level of the fares and of the costs. The scorecard of these days
has no line `refunds`, `other carriers` or `denied boarding`: the world
file has no bookings.

- **Where the plan is better.** On each of the 5 days fewer passengers
  miss a connection, by 3% to 35%. On 3 of the 5 days fewer passengers
  have no seat today and the line `delays` is lower, and on 2 of those
  the line `passenger rights` is lower too.
- **Where the plan is worse.** On each day more flights are cancelled
  than with the desks as they were: 2, 9, 7, 3 and 19 more. On the
  morning with 10 aircraft out of place the plan is worse on each count
  but the missed connections. On the recorded day it is worse on each
  count but 1.
- **Why.** The solver has no reserve and no crew desk. It takes a leg
  that the roster has cancelled for its crew as lost, and the crew desk
  gives many such legs a reserve 150 minutes before they leave. The plan
  of the day works the crews of each line that the plan changed again,
  and refused 3 to 56 moves of a plan. The solver holds a flight up to
  20 minutes for passengers who connect, up to 208 flights in a plan,
  which lowers the missed connections and adds delay. On the recorded day
  the aircraft follow the record and not their lines: the solver had
  1,119 of 2,330 flights as cancelled with no move, and its plan was of a
  day that did not exist.

**The plan's count against the day after it.** The desk counts the day
again when the plan is carried out, with the solver's count.

| The day | Cancelled: the plan, the day then | No seat today: the plan, the day then | Miss a connection: the plan, the day then |
| --- | --- | --- | --- |
| Dallas/Fort Worth closed, the plan of 0000 | 50, 57 | 10,808, 11,816 | 2,144, 2,356 |
| 10 aircraft out of place | 57, 84 | 11,664, 15,524 | 2,304, 2,476 |
| The winter system, the plan of 0000 | 74, 87 | 15,172, 17,416 | 4,560, 4,660 |
| The day as drawn | 28, 33 | 4,992, 5,712 | 6,772, 6,516 |
| The recorded day | 926, 62 | 137,188, 9,300 | 904, 2,384 |

The carrier's reservation system is not in this measure. The difference
between the plan's count of the passengers and what the reservation
system then does was not measured: that needs a world with bookings.

**The solver's sum against the scorecard.** The 2 are not 1 number. Of
the $18,598,163 of the first day, $6,399,600 are passengers with no seat
and $6,543,092 their fares, where the scorecard of a world with no
bookings has no line. The solver has $2,915,600 for the delay of the
flights where the scorecard has $2,783,600, and the cause of that
difference was not found. It has $861,003 for the passengers
who land hours late or miss a connection where the scorecard has
$1,275,639 for `passenger rights`: the solver has the mean of the
carrier's flights, and the law is of each flight.

**The desk with the guard.** The measure has `auto=on`. The desk carries
a plan out when the solver has the day as the plan of the day has it: the flights that do not fly in
the solver's day with no move are within 5 flights, or a fifth, of the
flights that the plan of the day has cancelled for an aircraft or a
crew. On the same 5 days the desk then carried out the plan of 1 day,
the day as drawn. On the other 4 it did not trust the plan and mended
line by line at once.

| The day | The desk | Flights cancelled | No seat today | Miss a connection | Minutes of delay of the passengers | Aircraft out of place | `delays` | `passenger rights` |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Dallas/Fort Worth closed | lines | 71, 66 | 21,332, 20,656 | 4,896, 4,976 | 12,734,084, 12,619,608 | 31, 33 | $2,783,600, $2,782,100 | $1,275,639, $1,186,974 |
| 10 aircraft out of place | lines | 22, 18 | 12,292, 12,044 | 4,092, 4,204 | 8,999,732, 9,202,008 | 6, 4 | $1,744,050, $1,821,450 | $485,559, $556,299 |
| The winter system | lines | 42, 38 | 18,280, 17,920 | 6,060, 6,172 | 17,842,240, 18,078,604 | 15, 11 | $4,548,050, $4,634,200 | $1,485,972, $1,497,627 |
| The day as drawn | take: 131 legs with another aircraft, 3 cancelled, 305 held, 3 ferries, 10 refused | 19, 23 | 6,020, 4,760 | 7,580, 5,752 | 15,172,996, 15,040,188 | 7, 9 | $3,250,900, $3,119,100 | $451,440, $456,015 |
| The recorded day | lines | 4, 3 | 4,004, 3,984 | 2,576, 2,580 | 8,656,264, 8,674,784 | 4, 3 | $2,278,650, $2,294,250 | $943,110, $968,355 |

On the 4 days the line desk works each line when the day begins, where
the desks as they were work a line 150 minutes before its leg. That
cancels 1 to 5 flights fewer, and on 3 of the 4 days the line `delays`
is $15,600 to $86,150 higher. The limit of 5 flights keeps the solver's plan from most days
of this carrier: the solver's day and the plan of the day do not agree
on the crews.

**The 14 days of the compiled sky were not flown** with the desk. Each
of them needs 2 to 8 minutes with no desk that solves, and a plan of 20
seconds for each large carrier each hour is more time than this work
had.

**The time.** A plan of the carrier of 3,019 flights, 877 aircraft and
481,388 passengers stops at its limit of 20 seconds, with 243 to 525
moves that it chose. Jetway's `docs/protocols.md` has the time for 300, 2,000 and 5,000
flights.

### The projection

The projection of the operations centre plays a day 300 times for each
policy. The solver is not one of its policies. A plan of the solver for a
carrier of 3,000 flights takes the 20 seconds of its limit, so 300 plays
are 100 minutes for 1 policy, where the 4 policies of today take about 10
seconds together. The tool `recovery` with an event answers the question
for 1 event that is certain.

### What the desk that solves the day does not do

- A desk that solves the days of 2 carriers together, or a carrier with
  the carrier that flies for it.
- A crew that the plan moves. The solver of jetway gives a leg to another
  crew, calls a reserve and positions a crew. The desk has no lever for
  the first, and it leaves the reserves to the plan of the day. The
  solver's day has no limit of a duty.
- A swap between 2 types in the world, with the cabin sold on one and
  flown on the other. The solver has it.
- The pilots of a ferry after a leg that the aircraft flew, and the
  roster's answer for the pilots of a ferry. The solver holds a ferry to
  its pilots only for an aircraft where it stands at the present, and it
  does not ask the roster whether reserves are in their rest
  ([known-defects.md](known-defects.md#open-the-desk-that-solves-the-day-and-the-crews)).
- A spare aircraft in the plan. The desk gives a spare by its own rule,
  as before.
- A plan that is tried on the day and undone when the day is then worse.
  The line desk does that for its 1 line.
- A plan for the passengers that the desk does have, when the book is
  not whole. The desk carries no such plan out.
- A measure of the reads in the database of the whole world. The reads
  are measured for United in a database with the books of 6 carriers.
  The whole world has 13 times the seats in 1 database.
- The passengers who connect, for a carrier whose counter draws the
  connection (`internal/host`) and whose booking has 1 flight. The solver
  has the parties whose booking has 2 flights.
- The solver in the projection, and a plan under the forecast's
  uncertainty.
- A flag of `skyd` for the desk. The lever `recovery` with `auto=on` is
  the switch, for 1 carrier.
- The policy in the state file. A world that stops and starts again has
  `auto=off` for each carrier.
- The reserves and the crew desk in the solver's day. They are why the
  solver's day and the plan of the day do not agree, and why the desk
  does not trust most plans of a large carrier.
- The night rules as windows of an airport. A flight has the minutes
  that the night rule holds it today, in its earliest time.
- A ferry of the plan files no flight plan and has no release, as each
  ferry of the world.

## Waits for connecting passengers

75 minutes before a departure, the operations desk reads the passengers
who miss it because their inbound flight is late. It makes the departure
wait, for up to 20 minutes, when the wait costs no more than the missed
connections. The operations seat gets the decision when it asks for
events of that size.
[run-a-carrier.md](run-a-carrier.md#the-wait-for-connecting-passengers)
gives the rule, the costs and the decision.

The operations centre's day has 3 counts for the waits: the departures
that waited (`waited`), the minutes that they waited (`wait_min`), and
the passengers who made their flights because of it
(`connections_saved`). The page shows them with the day's other counts,
and the carrier's tape has a line for each wait. The counts start again
at midnight.

In a trial, a world of 4 carriers and 1,501 flights flew from 05:00 to
23:00 twice, with the day's bookings written: with the waits and with
none. 177 departures waited, for 1,421 minutes in all. The missed
connections fell from 1,193 to 810, and 26 fewer departures left within
15 minutes of their time. The desks counted 438 passengers that the
waits brought, so 55 other passengers missed a connection that they made
on the day with no waits. A flight that waits lands later, and the rule
does not count the connections off it.

## Adding events

`POST /noc/inject` adds an event to the running day:

```sh
curl -X POST localhost:8080/noc/inject -d '{"kind":"weather","airport":"LHR","in":200,"duration":240,"factor":0.45}'
curl -X POST localhost:8080/noc/inject -d '{"kind":"sickout","carrier":"BA","rate":0.12}'
curl -X POST localhost:8080/noc/inject -d '{"kind":"groundstop","airport":"JFK","in":60,"duration":90}'
```

The plan slots the arrivals that are still on the ground, holds the
stopped departures, and works again every tail that it touches: late
aircraft, crews and reserves. At an airport of the United States the
command centre answers the weather: see [Flow management in the United
States](#flow-management-in-the-united-states), which also has the
events `gdp`, `afp`, `reroute` and `mit`.

A recorded day takes an event too, and the record is the least that a
flight is late. The plan uses 4 rules for it:

- A flight that a new regulation holds lands at the later of its
  recorded time and its slot. It leaves that much later than the record.
  A flight that a ground stop holds leaves at the later of its recorded
  time and its release, and lands that much later.
- A flight whose record is later than its new slot does not change. It
  keeps the cause that the record gives it.
- A leg waits for its aircraft. Where the record has a turn shorter than
  the plan's least turn, the plan uses the record's turn. A tail that
  nothing changed stays as recorded.
- The plan's crews are its own, and the record does not name crews. A
  duty that is over the limits at the record's own times was flown, and
  the plan reports it. A duty that the record kept and the event breaks
  gets a reserve or is cancelled, as on any other day.

A ground stop on a day that is running holds a flight by the time that
the day gives it, and not by its scheduled time.

The record gives each flight its minutes of airspace delay and of
weather delay, and it does not name a regulation. The plan calls 5 or
more flights that were held into one airport, in one part of the day,
for one cause, a regulation. A flight that the record held alone keeps
its minutes and its cause. On the day of 26 November 2025 the record has
94 such regulations, and Chicago's largest has 235 flights. The
operations centre gives a recorded regulation no rate. It lists the
regulations that hold 3 or more of the carrier's flights, and gives the
others in 1 line. Every carrier that the event touches gets an
incident on its tape. Every operations centre sees the event as a
forecast. On a multi-machine world, the core passes the event to every
machine. Anyone may add an event, as anyone may close an airport. Each
visitor may add one event per half-minute. The world's operator, with the
link secret, has no limit.

## The airports

The plan works each aircraft's line alone, and an airport is shared. The
plan therefore works the airports in a pass of their own, after the
lines, in the order of time across the whole day
(`internal/dayplan/surface.go`). When the pass changes a flight, it
works the line of that flight again and goes on. A change at one minute
changes only what comes after that minute, so the pass sees each event
once and the day agrees with itself at the end.

The pass runs when the day is built, when weather or a ground stop is
added, and in each turn of the world's loop when the day has changed. It
has the taxi times, the de-icing, the queue for the runway, the night
rules and the gates.

### Taxi times

Each airport has a mean taxi time from the gate to the take-off and a
mean taxi time from the landing to the gate. Before 23 December 2026
each flight was 15 minutes from its gate to its calculated take-off
time, and its movement messages had it off the ground 12 minutes after
it left the gate and on the ground 8 minutes before it came to the
gate.

- 331 airports have published means of their own
  (`internal/airport/taxi.go` and `taxi_bts.go`).
- 321 are in the United States, from the on-time record of the Bureau
  of Transportation Statistics for November 2025, the month of the
  recorded day. The record has each flight's own taxi times. An
  airport's time out is the mean over the flights that left it, and its
  time in is the mean over the flights that came to it. An airport is
  in the table when it had 30 flights or more each way in the month.
  `scripts/taxi_bts.py` makes the table from the record, which is not
  in this repository. New York LaGuardia has 29 minutes out and 9 in,
  Chicago O'Hare has 28 and 20, and St. Louis has 13 and 6. Before 25
  December 2026 33 airports of the United States had means that 4
  publications tabulate, and each other one had the means of its size.
- 10 are in Europe, from EUROCONTROL's taxi times of the summer of
  2013, the last season that it published as a document.
- Each other airport has EUROCONTROL's means of 2022 for the airports of
  its size: 14 minutes out and 7 in for an airport of more than 150,000
  movements a year, and 11 out and 5 in for a smaller one ([Standard
  Inputs for Economic Analyses, table
  38.1](https://ansperformance.eu/economics/cba/standard-inputs/latest/chapters/taxiing_times.html)).

The calculated take-off time of a regulated flight is its time off the
gate and the airport's taxi time, and the slot message has that taxi
time. The Network Manager holds a taxi time for each runway of each
aerodrome in the same way.

### The queue for the runway

A departure leaves its gate, taxies, and asks for the runway. The runway
gives 1 take-off each 60/rate minutes, to the departures in the order
that they ask. A departure that finds the runway taken waits, and the
wait is part of its taxi time.

- **The rate.** The runway's normal rate is the busiest scheduled hour
  of departures at the airport, as an airport's arrival rate is its
  busiest hour of arrivals. It is no less than 20 an hour. A runway that
  only departures use gives about 40 an hour when the queue for it is
  never empty: 42 at New York JFK, 39.7 at Newark, 42.4 at Boston and
  46 at Philadelphia ([Simaiakis and Balakrishnan, Transportation
  Research Record
  2184](https://www.mit.edu/~hamsa/pubs/SimaiakisBalakrishnanTRR.pdf)).
  20 is half of that, for 1 runway that the arrivals use too, and the
  half is the world's number.
- **Weather.** A weather system over the airport cuts the rate of the
  runway to the system's fraction for the system's hours, as it cuts the
  arrivals. That the departures lose the same fraction as the arrivals
  is the world's rule.
- **What the schedule has.** The block time of a flight has the
  airport's usual taxi time in it, with the usual queue: an airline
  plans a block time from the times that the flight took before. The
  plan works the queue 2 times. The first time is the reference day:
  each departure at its scheduled time, with the runway at its normal
  rate. The second time is the day as it stands. Only the wait beyond
  the reference wait is a delay. The flight takes off that much later
  and lands that much later, and its time off the gate does not change.
- **A shorter wait.** A flight that waits less than its reference wait
  makes up that many minutes of its delay. It does not land before the
  time that it had.
- **The gate hold.** A departure that would wait more than 60 minutes
  in the queue keeps its place and waits the rest of the time at its
  gate. This is departure metering: a tower does not let a queue grow
  without limit, and an aircraft may not stay on the tarmac with its
  passengers for 3 hours ([14 CFR
  259.4](https://www.ecfr.gov/current/title-14/chapter-II/subchapter-A/part-259/section-259.4)).
  60 minutes is the world's number. A wait of the schedule's own that is
  longer than that stands.
- **The taxi time of a flight.** The published mean is the mean of the
  airport's day, with its waits. The time from the gate to the runway
  with no wait is the mean less the mean wait of the reference day, and
  no less than half the mean. A flight's taxi time on the day is that
  time and its wait. A departure at the busiest hour therefore has a
  longer taxi time than one at night, and the movement message of a
  flight has the aircraft off the ground after its own taxi time.
- **What has left has left.** A flight that has left its gate keeps its
  wait, and the runway is taken for it.
- **The hold comes last.** The tower's hold is on the leg's delay with
  its late aircraft and its crew: the leg asks for the runway when it is
  ready.
- **The crew is checked at the gate.** The crew of a leg is checked
  without the leg's own hold and wait for the runway, and they are in
  the duty when the crew's next leg is checked. A check with them has no
  answer that stands: a reserve's callout moves the leg to a time with
  another wait. The plan first had the wait in the check, and 74 flights
  of the whole sky changed each time the airports were worked. The same
  is true of the leg's de-icing, and of its wait for a gate where it
  lands.

On a recorded day the reference day is the record: each departure at
its recorded time. The record's delays have the real waits of that day
in them, and the plan adds none. A flight waits longer than its record
only when something is added to the day: weather over its airport, or
flights that a ground stop or a late aircraft pushes into its hour.
On the recorded day with nothing added, each flight is as recorded to
the minute.

The on-time record of the Bureau of Transportation Statistics has each
flight's own taxi times (the columns `TaxiOut`, `TaxiIn`, `WheelsOff`
and `WheelsOn`). The file of 26 November 2025 in this repository does
not have those columns, and `cmd/worldc` does not read them. The
airports' mean taxi times are from that record.

### The gates

An aircraft that lands needs a gate. Until 24 December 2026 each arrival
had a gate at once. The plan now has the gates of each carrier at each
airport as 1 group (`internal/dayplan/gates.go`). An arrival takes a
gate of its carrier that is free, and waits on the taxiway when none is.
A regional carrier that flies for a carrier uses that carrier's gates.

- **The size.** A gate has 1 of 2 sizes. A wide-body gate takes any
  aircraft. A narrow-body gate takes an aircraft with 1 aisle, and does
  not take an aircraft with 2. A wide-body aircraft therefore takes a
  wide-body gate only. A smaller aircraft takes a narrow-body gate when
  one is free, and a wide-body gate when none is. Until 26 December 2026
  a gate had no size.
- **The 2 sizes.** They are the code letters C and E of the aerodrome
  reference code of the International Civil Aviation Organization
  (ICAO). C is a wingspan of 24 m to less than 36 m, with the Boeing
  737-700 and the Airbus A320 as its aeroplanes. E is 52 m to less than
  65 m, with the Boeing 777 and the Boeing 787
  (<https://skybrary.aero/articles/icao-aerodrome-reference-code>). The
  world's fleets have 7 types. The 787-9 and the 777-300ER take a
  wide-body gate. The A320, the A321, the 737-800, the Embraer 175 and
  the ATR 72 take a narrow-body gate: the reference table has each with
  1 aisle, and no page was read for the letter of the last 2.
- **The count.** A carrier's gates of a size at an airport are the most
  aircraft of that size that its schedule has at a gate there at 1 time,
  and 1 gate more for each 10 of those, or part of 10. A carrier with 1
  aircraft of a size at a time has 2 gates of that size, one with 11 has
  13, and one with 25 has 28. The schedule says how many gates the
  carrier needs, as the busiest hour says what the runway gives. A
  carrier with 1 narrow-body aircraft and 1 wide-body aircraft at a gate
  at 1 time has 2 gates of each size. Before a gate had a size, it had 3
  gates.
- **The margin.** The gates beyond the schedule's own are the gates that
  an airline keeps for a day that does not go as planned. The margin is
  the world's number, and no public count of gates was read. With no
  margin, an arrival waits each time the departure before it at a small
  station is late. "What the airports cost a day" has the waits with 5
  margins.
- **Who holds a gate.** An aircraft holds a gate from its arrival at the
  gate to the departure of the next leg of its line. It holds one only
  when that leg leaves the same airport no more than 180 minutes after
  the arrival, by the schedule. An aircraft that stands longer goes to a
  remote stand and holds no gate. So does the aircraft of the last
  arrival of a line, and of the first departure. 180 minutes is the
  world's number.
- **The tug.** On the day no aircraft holds a gate for more than 180
  minutes. When its next leg is later than that, or is cancelled, a tug
  takes the aircraft off the gate.
- **The wait.** An arrival that finds no gate free waits, behind the
  arrivals that asked before it. A gate that an aircraft leaves goes to
  the first of them that can take it: a narrow-body gate passes a
  wide-body aircraft that waits. The flight has the minutes as
  `gate_wait`, and they are part of its arrival delay. The passengers
  and the crew come off that much later. The next leg of the aircraft
  can leave that much later, a crew that changes aircraft is at its next
  aircraft that much later, and a connection has that much less time.
- **The remote stand.** The operations desk does not let an arrival wait
  longer than 60 minutes. It then sends the aircraft to a remote stand,
  where it holds no gate (`remote_stand`). The desk does not know the
  wait before, so the arrival waits the 60 minutes first. A gate that a
  departure frees at that minute is taken. 60 minutes is the world's
  number, and the same as the longest wait in the queue for a runway.
- **The bus.** A bus takes the passengers, the bags and the crew of a
  flight at a remote stand to the terminal in 15 minutes (`bus`). The
  minutes are part of the arrival delay, and the flight's time at its
  gate is the time at which its passengers are at the terminal. The next
  leg of the aircraft can leave that much later. 15 minutes is the
  world's number: no figure was read on a public page. Until 26
  December 2026 a remote stand had no minutes of its own, and an arrival
  that went to one after 60 minutes was 60 minutes late. It is now 75
  minutes late.
- **The seat's choice.** The desk tells a carrier of each arrival that
  would wait more than 15 minutes for a gate, or that would go to a
  remote stand. It does so 60 minutes or less before the arrival asks
  for a gate. A seat that runs operations is asked, with 3 choices.
  `wait` is the desk's rule, and the default. `remote` has the arrival
  go to a remote stand at the minute at which it asks, when no gate is
  free then: it does not wait, and has the 15 minutes of the bus. `tow`
  is the third. The question closes when the flight asks for a gate, at
  the end of its taxi. An arrival that finds a gate free takes it,
  whatever the choice. 15 minutes, the least wait of a question, is the
  minutes of the bus: a remote stand is the quicker way only for a
  longer wait. Both 15 and 60 are the world's numbers.
- **The tow.** With `tow` a tug takes an aircraft of the carrier off a
  gate that the arrival can take, to a remote stand. The question names
  the aircraft: of those at such a gate when the arrival asks, the one
  that leaves its gate the latest as the plan stands. The tug has it off
  15 minutes after the order, and no sooner than the arrival asks for
  the gate. A seat that answers 15 minutes or more before then has the
  gate free at that minute. The next leg of the aircraft leaves from the
  stand, and its passengers go to it by bus: it leaves 15 minutes later
  than it would (`stand`, with the time of the tow as `tow_at`). An
  aircraft whose next leg does not fly can be towed too, and no flight
  is later for it. The 15 minutes of the tug are the world's number: no
  figure was read.
- **Why the seat names the aircraft.** The tow is a fact of the plan with
  its minute, as a retime is, and the pass frees the gate at that minute
  each time that it is worked (`Plan.Tow`). The pass does not choose an
  aircraft. At the minute of an arrival it does not know when each
  aircraft at a gate leaves: the time of a departure that it has not
  worked can change later in the same pass. A choice in the pass by those
  times had no answer that stands.
- **What has landed has landed.** A flight that has asked for a gate
  keeps its wait, and takes its gate at the minute that it had.
- **The taxi time in.** A flight is the airport's taxi time and its own
  wait from its landing to its gate, and the 15 minutes of the bus when
  it is at a remote stand. The movement message has the aircraft on the
  ground that long before it is at its gate. The plan
  can give a flight its wait after the flight left, and the world lands
  the flight at the minute that the plan then has.

The published mean taxi time of an airport from the landing to the gate
has the usual waits for a gate in it. The plan adds a wait only when no
gate is free. A schedule that is flown on time has none.

**The record.** On a recorded day the count of a carrier's gates of each
size is from the larger of 2 figures: the most aircraft of that size that
the schedule has at a gate at 1 time, and the most that the record has.
The airline had a gate for each aircraft of the record. The record's
times at the gate have the waits of that day in them, and the plan adds
none. The recorded day with
nothing added has no wait for a gate, and an arrival waits only when
somebody changes the day. An aircraft that the record has leave before
it comes in holds no gate: the airline flew that leg with another
aircraft. Neither does a leg that the record cancels.

**One answer that stands.** The pass works each event in the order of
time. It does not know how long an arrival waits until a gate is free. A
departure that waits for the aircraft of such an arrival has no time
until then, and neither has a departure whose crew comes off it. The
pass does not work that departure while the arrival waits. It works the
departure when the arrival has its gate, at the time that the departure
then has.

The desk decides about a late crew from the minute at which the crew's
flight lands, without that flight's wait for a gate and without the bus
of a remote stand. The leg waits for the crew with both. A decision with the wait had no answer that
stands where the aircraft of the leg held the gate that the crew's
flight waited for. The leg that waited held the gate longer, the crew
was more than 90 minutes late, and the desk had the leg leave with the
crew at the station. The leg that left freed the gate, the crew was then
less than 90 minutes late, and the desk had the leg wait. On the day of
26 November with the weather as drawn, the airports worked again changed
106 flights of the whole sky each time, and gave up. The decisions are
whether each crew keeps its aircraft, whether a reserve is called, and
whether the leg is cancelled.

`TestWhatTheCrewsThatChangeAircraftDoToADayOnAWorld` and
`TestWhatTheGatesAndTheDeIcingCostADayOnAWorld` work the airports of the
whole sky a second time. No flight changes, on 4 days with other
weather, and the airports do not give up.

**What the desk does not do.** The desk holds no departure for a gate,
and it gives no arrival the gate of another carrier. On autopilot it
tows no aircraft off a gate for an arrival before the aircraft has stood
180 minutes: see [what is not built](#what-is-not-built-at-the-airports). After a swap the plan counts the gates by
the legs of the schedule's lines: an aircraft that comes in after the
leg that it was to fly has left holds a gate until the tug takes it off.

### De-icing

In freezing weather with precipitation an aircraft is de-iced before it
leaves. Until 24 December 2026 the world had no de-icing. The plan now
has it as a queue for the pads of an airport, before the queue for the
runway (`internal/dayplan/deice.go`).

**When it is in force.** A weather system had a place, its hours and the
share of the rate that it leaves. It had no kind and no temperature. A
system can now say its kind (`kind`).

- Snow and freezing rain put de-icing in force at each airport under the
  system, for the hours of the system.
- A system of another kind does not: rain, a thunderstorm or fog.
- A system that somebody adds to the day with no kind does not.
- A system that the world draws says no kind. It brings snow to the
  airports under it that are cold enough on the day, and de-icing is in
  force at those airports.

A seat, a model or the operator adds an event with its kind (`wx`). A
real forecast says its weather, so an event from a forecast has its
kind: snow, freezing rain, a thunderstorm, rain, or cloud. An event of a
scenario can say its kind too.

**The climate.** Until 26 December 2026 the world had no temperature, and
a drawn system brought no snow. A day had de-icing only when somebody
added winter weather to it. The world now has the mean temperature of
each month at each airport (`internal/airport/climate.go`). The figures
are of the Global Historical Climatology Network of the National Oceanic
and Atmospheric Administration (NOAA): the adjusted monthly mean
temperatures of version 4, over the years 1991 to 2020.
`scripts/climate_ghcn.py` makes the table from the record, which is not
in this repository
(<https://www.ncei.noaa.gov/pub/data/ghcn/v4/ghcnm.tavg.latest.qcf.tar.gz>).

- An airport has, for each month, the mean at the nearest station that
  has 20 of the 30 years or more for that month.
- The table has an airport only when each of those stations is no more
  than 150 km away. The limit is the world's number. 2,475 of the 2,949
  airports of `world.json` and `thanksgiving.json` are in the table, and
  1,721 of them have each station within 25 km.
- The other 474 airports have no temperature, and a drawn system brings
  no snow to them. 434 of them have a coldest month above 3.0 degrees
  Celsius at the nearest station beyond the limit. The other 40 have 3.0
  degrees or less there, and the compiled sky has 234 departures a day
  from those 40.
- The temperature is that of the station. The world has no elevation for
  an airport, and does not correct for a difference in height.

Chicago O'Hare has -3.5 degrees Celsius in January and 24.2 in July, from
a station 3 km away. London Heathrow has 5.7 in January, and Singapore
has 27.2 in December.

**The snow of a drawn system.** The rule is the world's own. A system has
air of 1 temperature: the difference of the day from the mean of the
month, the same at each airport under the system (`air`). The difference
is a number from -8.0 to +8.0 degrees in steps of a tenth, each as
probable as the next. The plan draws it from the date and the name of the
system, and it is the same each time that it is asked. The system brings
snow to an airport when the airport's mean of the month and the
difference are 1.0 degrees or less (`snow`).

- 1.0 degrees Celsius is the air temperature at which rain and snow fall
  in equal frequency, as a mean of the Northern Hemisphere. 95 per cent
  of the stations of that study are between -0.4 and 2.4 degrees
  (Jennings, Winchell, Livneh and Molotch, Nature Communications, 2018,
  <https://pmc.ncbi.nlm.nih.gov/articles/PMC5861046>).
- 8.0 degrees is the world's number. No page was read for how far the
  temperature of a day is from the mean of its month.
- Under a system in January, Chicago O'Hare has snow when the system is
  no more than 4.5 degrees warmer than the mean: 126 of the 161 values.
  New York JFK, at 0.6 degrees, has snow in 85 of them, and London
  Heathrow, at 5.7, in 34. Atlanta, at 7.4, has snow in 17.
- Of the 365 days of 2027, the compiled sky has snow under a drawn system
  on 105: 29 days of January, 15 of February, 16 of March, 8 of April, 3
  of October, 11 of November and 23 of December.
- A ground delay program for a drawn system at an airport of the United
  States says SNOW-ICE in its advisory when the system brings snow to
  that airport.

The world has snow under a weather system only. It has no frost on a
clear night, and no de-icing for it.

**The recorded day.** A recorded day has no drawn system. The delays of
its record have the de-icing of that day in them, and the plan adds
none. The day of 26 November 2025 with nothing added is the same day as
before the world had a climate: see
[what the airports cost a day](#what-the-airports-cost-a-day).

**The pads.** A departure that is ready asks for a pad. The pads take 1
aircraft each 60/rate minutes, in the order that the departures ask, as
the runway does. The de-icing itself then takes a time for the size of
the aircraft. The departure then asks for the runway.

| Number | Value | Source |
| --- | --- | --- |
| De-icing of an aircraft of fewer than 100 seats | 10 minutes | The world's number. |
| De-icing of an aircraft of 100 to 249 seats | 15 minutes | The world's number. |
| De-icing of an aircraft of 250 seats or more | 25 minutes | The world's number. |
| Rate of the pads of an airport | Half of the normal rate of its runway | The world's number. A runway gives 20 an hour or more, so the pads take 10 or more. |
| Holdover time | 45 minutes | The world's number. One encyclopaedia has 9 to 160 minutes for a fluid of type IV, and 1 to 22 minutes for a fluid of type I in the tables of the Federal Aviation Administration (FAA) (<https://en.wikipedia.org/wiki/Aircraft_deicing_fluid>). |
| Most de-icings of 1 departure | 3 | The world's number. |
| Charge for 1 US gallon of diluted fluid on the aircraft | $10 | The middle of $8 to $12, which a de-icing service charges (the same page). |
| Fluid for an aircraft of 100 to 249 seats | 500 gallons | The least of the 500 to 1,000 gallons of a large commercial aircraft (the same page). |
| Fluid for an aircraft of 250 seats or more | 1,000 gallons | The most of the same range. |
| Fluid for an aircraft of fewer than 100 seats | 250 gallons | The world's number: no figure was read. |

The 3 times of a de-icing are the world's numbers. One magazine has 5 to
10 minutes from start to finish for the de-icing itself, by the size of
the aircraft
(<https://www.afar.com/magazine/how-does-airplane-de-icing-work>). One
page of a university gives times and says that it invented them
(<https://www.polyu.edu.hk/aae/AAEVirtualLab/modules/terminal-operations/de-icing.html>).
The FAA and Transport Canada publish holdover times as tables in files,
and no file was opened.

**The cost.** A de-icing costs money: the fluid and the service
(`DeIceCost`, in `internal/dayplan/deice.go`). It costs $2,500 for an
aircraft of fewer than 100 seats, $5,000 for one of 100 to 249 seats, and
$10,000 for a larger one. An aircraft that is de-iced again costs that
again. The scorecard has the line `de-icing`, and a flight's de-icings
are charged when the flight has left its gate. The same magazine has
"over $13,000" for a large aircraft and $1,300 for a small jet. No
figure of an airline or of an airport was read: those that a search found
are in files.

2 public figures of 1 airport were read, and neither gives the world's
rate. The operator of Toronto Pearson says that its 6 pads de-ice up to
500 aircraft in a day, and that it set departures at 36 an hour in the
storm of 23 December 2022
(<https://www.newswire.ca/news-releases/toronto-pearson-provides-operational-update-as-winter-storm-impacts-holiday-travel-872827708.html>).
Its pads take 12 aircraft of the size of a Boeing 737 at 1 time
(<https://esemag.com/archives/central-de-icing-facility-at-torontos-airport-largest-facility-of-its-kind-in-the-world/>).
In the compiled sky Toronto has 288 departures a day, its runway gives
24 an hour, and its pads take 12.

**Where the minutes are.** The world has 1 rule for an airport that
de-ices at the gate and for one that de-ices on a pad away from it: the
aircraft keeps its gate until the de-icing is done. The wait for a pad
and the de-icing are a delay of the departure (`deice`), and the flight
lands that much later. The gate is not free for an arrival in that time,
so snow at an airport also makes arrivals wait for gates. At an airport
with pads away from the gates, an airline's record has those minutes in
the taxi time.

**The holdover time.** The fluid protects the aircraft for a time. The
tower says the wait for the runway when the aircraft asks. When the
aircraft would take off more than 45 minutes after its de-icing, it
waits those 45 minutes, gives its place in the queue back, and goes to
the pads again. The flight has the count of its de-icings (`deiced`),
and its minutes of de-icing run from the time that it was ready to the
time that it is off the pads for the last time. An aircraft is de-iced
no more than 3 times, and then takes off after the wait that it has.
The limit is there so that no fault in a rule can keep the pass from its
end.

The pads take half of the runway's normal rate. Under snow that leaves
the runway more than half of its rate, the pads are slower than the
runway. The aircraft that come off the pads then find a short queue, and
few are de-iced again. Snow that leaves the runway less than the pads
take makes a queue behind the pads, and aircraft go back.

**What a carrier can do.** The tower's rule is the default: a departure
is de-iced when it is ready, and again when its holdover time passes in
the queue. A carrier can hold its departures at the gate in place of
that, with the lever `deice` (`policy` `hold`, and `again` for the
tower's rule).

- The tower has a planned take-off time for each departure that asks for
  a pad. It is the first time that the runway is free after the
  departure's wait for a pad, its de-icing and its taxi, behind the
  departures that asked for a pad before it.
- When that time is more than 45 minutes after the de-icing, a departure
  of a carrier that holds does not go to the pads. It keeps its gate
  until the minute at which a de-icing with no wait for a pad ends 45
  minutes before the planned time, and then goes to the pads.
- The minutes of the hold are part of the flight's minutes of de-icing,
  and the board has them (`deice_hold`). A departure is held 1 time
  before each de-icing.
- The planned time is not a place in the queue for the runway. A
  departure of a carrier with the tower's rule can ask for the runway
  first, and the departure that was held is then de-iced again.
- When the snow ends while a departure is held, the departure leaves
  with no de-icing.

In this example 6 departures of 180 seats are ready at 1000, and the snow
leaves the runway 1 take-off each 30 minutes.

| | The tower's rule | The carrier holds |
| --- | --- | --- |
| De-icings of the 6 | 10 | 6 |
| Cost of the de-icing | $50,000 | $30,000 |
| Minutes late at the gate, all 6 | 420 | 360 |
| Minutes late at the other airport, all 6 | 495 | 495 |

The 6 take off at the same 6 times under both rules, in another order.
The policy changes a day only when the queue for a runway is longer than
the holdover time. The pads take half of the runway's normal rate, so
that is when a system leaves the runway less than half of its rate. Each
system that the world draws leaves 50 to 75 per cent. The lever
therefore changes a day with weather that somebody adds. On the days of
the compiled sky that were measured, no departure is de-iced a second
time. The policy stands for each day until it is set again, and a state
file keeps it.

**What is ready is ready.** A flight that was ready before the present
keeps the de-icing that it has, and the pad is taken for it. Snow that
comes in the day de-ices the flights that are ready after it comes. A
departure that was held takes its pad at the minute at which its hold
ended. A departure that was de-iced 2 times takes 1 pad only when the
airports are worked again: that part of the day is not exact.

**The crew and the night.** The crew of a leg is checked without the
leg's de-icing, as it is checked without the wait for the runway. A
night rule has the minute at which the aircraft takes off, after its
de-icing, and the minute at which it lands, before its wait for a gate.

### Night rules

15 airports have a published rule that closes them to an airline's
flights at night (`internal/airport/curfew.go`). Each rule is from the
airport's own document, which the file names, and each was read on 23
December 2026. The hours are of the airport's own clock.

| Airport | No take-off | No landing | For a flight that is late |
| --- | --- | --- | --- |
| Santa Ana (SNA) | 2200 to 0700, to 0800 on Sunday | 2300 to 0700, to 0800 on Sunday | 30 minutes more |
| San Diego (SAN) | 2330 to 0630 | no rule | none |
| Long Beach (LGB) | 2200 to 0700 | 2200 to 0700 | to 2300 |
| Aspen (ASE) | 2230 to 0700 | 2300 to 0700 | none |
| Frankfurt (FRA) | 2300 to 0500 | 2300 to 0500 | a landing to 2400 |
| Zurich (ZRH) | 2300 to 0600 | 2300 to 0600 | to 2330 |
| Munich (MUC) | 0000 to 0500 | 0000 to 0500 | none |
| Duesseldorf (DUS) | 2200 to 0600 | 2300 to 0600 | a landing to 2330 |
| Hamburg (HAM) | 2300 to 0600 | 2300 to 0600 | to 2400 |
| Berlin (BER) | 2330 to 0530 | 2330 to 0530 | a landing to 2400 |
| Stuttgart (STR) | 2300 to 0600 | 2330 to 0600 | a landing to 2400 |
| Geneva (GVA) | 0000 to 0600 | 0000 to 0600 | to 0030 |
| Sydney (SYD) | 2300 to 0600 | 2300 to 0600 | none |
| Toronto City (YTZ) | 2300 to 0645 | 2300 to 0645 | none |
| Tokyo Narita (NRT) | 0000 to 0600 | 0000 to 0600 | to 0030 |

The table has bans only. A rule that is a count of movements or a limit
of noise is not in it. London Heathrow has a quota of night movements
and no ban. Amsterdam has a count of movements a year. Paris Charles de
Gaulle has night slots and limits of noise. Washington National has a
limit of noise for each type of aircraft from 2200 to 0659, and its
operator says that it is not a curfew. Paris Orly has a ban, and its
text could not be read. Munich's counts for the hours before and after
its ban are not in the table.

The surface pass has the rule, at the minute that a flight would take
off or land.

- **A flight that the schedule has in the hours has the airport's
  leave.** The record of a recorded day has the flights that flew, and a
  schedule from a file can have a flight in the hours. The rule stops
  only a flight that the day pushes into the hours. A schedule from the
  compiler has no flight in the hours: see
  [the schedule and the night rules](#the-schedule-and-the-night-rules).
- **The desk holds or cancels.** The operations desk holds the flight at
  its gate until the airport opens, when that is no more than 180
  minutes away. It cancels the flight when it is more. A night is longer
  than that from its start, so a flight that misses the evening is
  cancelled, and a flight that is hours late and comes near the morning
  is held. 180 minutes is the world's number. The hold is a delay of
  the flight: the legs of its aircraft after it wait, and its crew can
  pass a limit.
- **A flight that cannot land is held where it leaves.** The desk
  decides before the flight leaves its gate.
- **A flight in the air goes to the nearest airport that is open.** The
  plan has the aircraft there. The next leg of its line has no aircraft,
  and the desk recovers the line as it does after a cancellation. The
  world sends a diversion message, and the airline carries the
  passengers on to their own airport: see "The passengers of a flight
  that lands at another airport".
- **The desk's work is worked out again.** Each time the airports are
  worked, the pass takes back each hold and each cancellation that it
  made, and decides again from the day as it stands. A cancellation that
  the world has announced stands.

A seat that runs operations is asked once for each flight: hold it,
cancel it, or, when it is the landing that the rule stops, fly at the
flight's time and land at the nearest airport that is open. The
default is the desk's own choice. The question closes when the flight
would be ready to leave, and the cancellation is not announced while
the question is open. Each carrier's tape has a line for each flight
that a rule stops.

### The schedule and the night rules

Until 25 December 2026 the compiler drew each departure with no
knowledge of the rules. It now plans no flight into the hours of a rule
(`internal/world/night.go`).

- **The 2 minutes of a flight.** The plan has a take-off at the minute
  at which the flight leaves its gate and the airport's taxi time out.
  It has a landing at the minute at which the flight is at its gate less
  the taxi time in. The compiler has the same 2 minutes.
- **The room.** The compiler plans no take-off and no landing in the 60
  minutes before a ban begins. A flight that is 60 minutes late still
  takes off, or lands, before the ban. 60 minutes is the world's number.
  It is the longest leave that a rule of the table gives a late flight,
  at Frankfurt, Hamburg and Long Beach. No airline's own figure was read.
  The operator of Zurich said in 2010 that no flight was planned after
  2245, 15 minutes before its hours
  (<https://newsroom.flughafen-zuerich.ch/en/zurich-airport-news-flash-no-12--extension-of-night-time-curfew-at-zurich-airport/>).
- **The clock.** The schedule has each flight at a minute of the UTC
  day, and the world flies it on any date. An airport's clock has 2
  offsets from UTC in a year. A minute of the schedule is closed when it
  is in the hours or the room under either offset. The rule of Santa Ana
  ends 1 hour later on a Sunday, and the schedule takes that hour on
  each day.
- **A rotation that a rule is in the way of.** The compiler draws
  another time for it: a minute from 0600 to 2200 UTC at which its
  flight out and its flight back are both open. Where no minute has
  both, the aircraft waits at the other airport, and the flight back
  leaves at the first minute that is open to it.
- **A new service.** The flights of a service that a carrier orders are
  planned by the same rules. The aircraft waits for the first minute
  that is open, and a round trip is in the schedule only when its flight
  back leaves before the day ends. An order that the rules leave no room
  for is refused, and the answer has the count of round trips that fit.

The compiled sky has the same 103,688 flights, and 2,991 of them have
another time. These are the take-offs and the landings at the 13
airports of the table that the sky serves, on 24 January 2027.

| | In the hours | In the 60 minutes before |
| --- | --- | --- |
| Take-offs of 3,457, before | 491 | 171 |
| Landings of 3,449, before | 859 | 166 |
| Take-offs and landings, now | None | None |

`TestTheCompiledSkyPlansNoFlightIntoANightRule` asks each airport's own
rule on 4 dates: 24 January, 28 March, 15 July and 7 November 2027. The
second and the fourth are the Sundays on which Europe and the United
States change their clocks.

**The 14 days.** 14 days of the compiled sky with the rosters, the
checks and the desks on autopilot, flown for 24 January 2027 (26
December 2026). The first column is the sky that the compiler made
before it knew the rules, with the plan as it was then. The second is
the sky that it makes now, with the taxi times that each airport of the
United States has from the on-time record. Each flight flies each day in
both columns: the days of the week are in the table of
[the week](#the-14-days-of-the-calendar). Each figure is of 1 day, and
the figure in parentheses is the mean of the 14 days.

| | Before | With the night rules |
| --- | --- | --- |
| Aircraft in the lines | 30,807 | 31,561 |
| Flights cancelled when the day ends | 483 to 666 (552) | 303 to 454 (356) |
| Of them for crew | 177 to 276 (216) | 172 to 263 (205) |
| Of them with no aircraft | 152 to 241 (193) | 126 to 191 (147) |
| Of them for a night rule | 136 to 158 (144) | 2 to 6 (4) |
| Flights that land at another airport for a night rule | None | 0 to 2 |
| Cancelled for crew when the day begins | 249 to 365 (305) | 266 to 371 (314) |
| Aircraft out of place when the day ends | 101 to 144 (125) | 52 to 92 (71) |
| Departures held at the gate for a runway | 183 to 212 | 106 to 130 |
| Mean delay out, in minutes | 17.5 | 17.1 |
| Connections where the crew changes aircraft | 7,074 of 56,625 | 5,256 of 53,556 |

The 2 to 6 flights a day that a night rule still cancels are flights
that the day makes more than 60 minutes late. The figures do not grow:
the mean of the first 7 days is 347 flights cancelled and that of the
last 7 is 366. On each of the 14 days the airports worked again when the
day ends change no flight. The plan gave up on no line, and the airports
did not give up.

The second column has more than the night rules. Its sky also has each
flight back in the day, which gives a rotation of more than 24 hours 2
aircraft, and the flights of some rotations keep 1 aircraft
([the days of the week](#the-days-of-the-week)). Those are 754 aircraft
more, and other lines for the crews.

Each table of 14 days before this one is of `world.json` as it was
compiled on 1 September 2026, with 39,940 aircraft. The compiler changed
on 18 November 2026, and the first column here is of a sky that was
compiled on 25 December 2026 with the same arguments. On the file of 1
September, 24 January has 104 flights a day cancelled for a night rule.

The compiler draws each departure from 0600 to 2200 UTC at each airport,
whatever the airport's clock. Santa Ana is then open to a take-off for 6
of those 16 hours, and Sydney for 7. A carrier's day at such an airport
is shorter than an airline's. The schedule of the next section draws
each departure by the airport's own clock. It is behind an option, and
the simulator does not fly it yet.

### The schedule by the local clock

The owner of the repository read the schedule on 30 December 2026 and
reported 4 faults: it runs only on UTC, it has no connecting banks at
the hubs, it picks an aircraft by the distance, and its route map is of
2014. `worldc -clock local` compiles a schedule without them
(`internal/world/local.go`, `tables.go` and `record.go`).

**The simulator does not fly this schedule yet.** The simulator closes
each carrier's day at 0000 UTC, and this schedule has a day for each
carrier that begins at another minute. The option is therefore `utc` by
default, and a world that is compiled with the default is the world of
before, byte for byte: `TestTheDefaultClockCompilesTheSameWorld` has the
sums of 4 manifests of the compiler at commit 277a94b. Each figure of
this section is of a compiled manifest, and no day of it was flown.

**The day of a carrier.** The world has 1 clock, in UTC. Each carrier
has an operating day of 24 hours that begins at its own quiet minute,
`day_start` in the manifest: the minute, from 0000 to 0600 by the clock
of the carrier's hub, at which the fewest of its aircraft are in the
air or in the turn after a landing. Where 2 minutes are equal it is the
one nearest to 0400 by that clock. The date of an operating day is the
date at the hub at the minute that the day begins, and the 6 hours
keep that date the one of the day's flights. American's day begins at
0854 UTC, which is 0254 at Dallas/Fort Worth, and All Nippon's at 1754 UTC,
which is 0254 at Tokyo. Until the 6 hours, the quiet minute of 35 of the
432 carriers was in the evening before: Emirates' day began at 2304 at
Dubai, with 44 aircraft in the air, and begins at 0024, with 49. 1,971
flights of the world land after the end of their carrier's day, and
1,864 did before. The manifest has `clock` with the value `local`, and
a manifest of the default clock has no such field.
A flight's `dep_min` is minutes after 0000 UTC of the UTC day in which
the operating day begins, from `day_start` to 1,440 minutes after it. A
departure after the UTC midnight has a minute over 1,440, and the
minute modulo 1,440 is the UTC time of day. The days of the week of a
flight are those of its carrier's operating day. No public page was
found that says at which hour an airline's day of operations begins:
0400 is the world's number.

**The season.** A minute of the manifest is a UTC minute, and the world
flies it on each date. The compiler reads each airport's clock on 15
January 2027. In the northern summer a flight from an airport with
summer time leaves 1 hour later by its local clock. A night rule holds
in each season, as [above](#the-schedule-and-the-night-rules): the
compiler plans no flight into the hours of a rule under any offset of
the year.

**The hours of a flight.** A flight of 3,500 km or less leaves from
0500 to 2230 by the clock of its origin, and does not land from 0030 to
0500 by the clock of its destination. The compiler puts a flight before
0600 only where the on-time record has one: in the first wave of a
base, and from another airport to the first banks of a hub. A flight of more than 3,500 km
leaves from 0600 to midnight and does not land from 0100 to 0500. The
compiler prefers 2 windows for it: a departure from 1700 with a landing
from 0500 to noon, and a departure before 1300 with a landing after
noon. An aircraft waits up to 8 hours for a window. When the next
window is later, the flight leaves in any hour of the 2 airports' days.
Each of those numbers is the world's own. What the pages say:
Heathrow has no scheduled departure from 2245 to 0600 and no scheduled
arrival from 2255 to 0450
(<https://www.heathrow.com/company/local-community/noise/operations/night-flights>).
Flights from North America to Europe are "overnight eastbound" and
"daytime back", and that lets 1 aircraft fly a round trip each day, 14
or more hours in 24
(<https://www.smartertravel.com/avoiding-long-haul-red-eyes-at-least-some-of-the-time/>).
Those flights land at the large airports of Europe from 5 am to 11 am
(<https://en.wikipedia.org/wiki/Red-eye_flight>).

**The banks.** A hub of a network carrier has banks: a wave of
arrivals, and a wave of departures that begins 45 minutes after the
wave of arrivals ends. A hub has 1 bank for each 25 departures of its
carrier in a day, 4 at the least and 10 at the most. The first wave of
arrivals begins at 0700 by the hub's clock, the last wave of departures
ends at 2230, and the banks are at equal steps between. A wave of the
dawn at 0700 has only departures, and a wave of the night at 2300 has
only arrivals. A wave is as wide in minutes as half of its flights,
from 15 to 40. Each flight from a hub leaves in a wave of departures,
and each flight to it lands in a wave of arrivals.

**The aircraft of a hub.** The compiler plans the rotations of a hub by
type and operator, with the aircraft that are there
(`hubLines`). The last rotation of the day of a route with 2 or more is
a night rotation: its flight out leaves in a wave of departures from
1830, the aircraft stands the night at the other airport, and its
flight back lands in a wave of arrivals before 0900. A hub with 9 or 10
banks has 3 such waves in the evening and 2 in the morning, and which
one a rotation has is its own draw. Each other rotation takes the
aircraft that is free first at the hub, in the order of the rotations'
parts of the day: out in the first wave of departures after the
aircraft is free, and back in the first wave of arrivals that the turn
at the other airport lets it reach. The aircraft waits at the other
airport for that wave. A rotation that no aircraft at the hub can fly
and be back in the day has 1 more aircraft, which stood the night at
the hub. In the on-time record of 26 November 2025, 407 aircraft of
American, Delta and United begin the day at Dallas/Fort Worth,
Charlotte, Atlanta, Chicago O'Hare, Denver or Houston, and 1,916 begin
it at another airport. The first departure of the 407, by half hour
from 0500, in 100: 2.0, 0.2, 4.4, 0.5, 24.1, 10.1, 13.5, 5.9, 2.7 and
7.4, and 29.2 from 1000. An aircraft that stood the night at the hub is
free from its half hour of that table, and the 29.2 are in equal parts
to 1300, which is the world's own. At those 6 hubs the record has 1.6
and 1.9 in 100 of the day's arrivals in the 2 half hours from 0600, and
2.6, 2.7, 3.8 and 5.0 in the 4 from 0700: the first wave of arrivals of
the schedule begins at 0700. The hours 1830 and 0900 are the world's
own.
American had 9 banks at Dallas/Fort Worth for more than 10 years, with
"nearly 80" departures in the large bank of the morning, and goes to 13
in 2026
(<https://crankyflier.com/2026/01/05/american-prioritizes-operational-improvement-with-dfw-hub-changes/>).
Banks give short connections, and aircraft wait at the other airports
for the next bank (<https://en.wikipedia.org/wiki/Airline_hub>).
American's minimum time to connect between 2 flights inside the United
States is 40 minutes at most of its hubs
(<https://onemileatatime.com/insights/american-airlines-minimum-connection-time/>).
The 45 minutes, the 25 departures, the 4 and the 10 are the world's
numbers: no page was found with the minutes between the 2 waves of a
bank.

**The hubs.** An airport is a hub of a network carrier when the carrier
has 12 departures a day there and it is the carrier's `hub`, or when
the carrier has 20 departures a day there and they are 5 in 100 of its
departures. A carrier can have 2 or more. `hub` in the manifest stays
the airport with the most of the carrier's routes. A low-cost or
ultra-low-cost carrier has no hub with banks, and neither has a network
carrier with fewer than 12 departures a day at its `hub`.

**The lines of a base.** A rotation that touches no hub is flown from
its busier airport. The aircraft of that base leave it in a first wave
and fly rotation after rotation, each after the turn of its type, until
no rotation can be back by 0030. Ryanair's turn is 25 minutes
(<https://careers.ryanair.com/operations/>), and the schedule gives 25
to 30 to a low-cost carrier's narrow-body, as before. The first wave is
from the on-time record of 26 November 2025: the first departure of
each of the 1,388 aircraft of Southwest, Frontier, Spirit, Allegiant
and JetBlue, by its scheduled local time. By half hour from 0500, in
100: 12.5, 11.1, 22.1, 13.5, 13.5, 7.3, 6.1, 2.7, 1.1 and 0.9. 0.8 left
before 0500 and 8.5 from 1000, and they are not in the wave. The
aircraft of a base take the minutes of the wave in those shares.

**The aircraft.** `assignTails` gave each aircraft its day free at
minute 0, also when its last leg of the day before was in the air: in
the world of the UTC clock 1,308 of 31,552 lines have a last leg that
lands after the line's own first departure of the next day. In the
schedule by the local clock an aircraft takes a leg only when it then
has the turn of its type before its own first leg of the next day. The
flight back of a rotation has the aircraft of its flight out. An
aircraft flies the flights of 1 operator for 1 selling carrier, and the
aircraft out of the lines are by that fleet: SkyWest's 515 aircraft are
222 for United, 138 for Delta, 103 for American and 52 for Alaska, and
each of those carriers has its own day. 8,719 of the 28,863 lines end
the day at another airport than the one where they begin it (13,627 of
31,552 before). The fault of `assignTails` is still in the schedule of
the default clock, which must stay as it is until the simulator flies
the other.

**The connections.** `world.Connections` counts, for a carrier at an
airport, the pairs of 1 flight that lands and 1 flight that leaves from
45 to 180 minutes later to another airport than the one that the first
came from. The table has that count for 100 arrivals, beside the
on-time record of 26 November 2025 (`data/bts/2025-11-26.csv`, by the
scheduled local times and the carrier that sold the flight).

| Carrier and hub | Record of 26 November 2025 | Local clock | UTC clock |
| --- | --- | --- | --- |
| American, Dallas/Fort Worth | 10,090 (795 arrivals) | 10,056 (850) | 1,860 (230) |
| American, Charlotte | 8,470 (632) | 8,899 (639) | 2,102 (229) |
| Delta, Atlanta | 10,184 (768) | 9,555 (875) | 2,580 (318) |
| United, Chicago O'Hare | 7,916 (541) | 8,075 (594) | 1,092 (136) |
| United, Denver | 8,081 (493) | 8,217 (538) | 1,009 (120) |

**The carriers that no longer fly.** `data/carrier-status.csv` says what
became of each of the 518 carriers of the world since 2014, each row
with the page that says so: 290 flying, 101 ceased, 22 merged, 104
unchecked and 1 unknown. A carrier that ceased is not in the world: the
101 had 8,808 flights a day, of which Air Berlin 1,621, Spirit 560 and
Flybe 499. The routes of a carrier that merged go to its successor, and
a pair that the successor has is not doubled: US Airways' 3,019 flights
a day and American's 2,466 were 3,533 as 1 carrier, before the record
below. A carrier whose successor has the same code, or no code in the
table, stays with the successor's name. A carrier whose successor is
not in the world stays with the successor's code and name. The table
does not settle the 104 unchecked rows, which are rows 301 to 518 and
3.2 in 100 of the flights, and 93 of the flying rows rest only on a
list that is out of date. The name of a carrier in the manifest is the
name of the 2014 file, which for some codes is the name of an older
holder of the code.

**The type of a route.** `data/route-equipment.csv` gives a type of the
world to each of the 168 equipment codes of column 8 of the route file,
which all but 18 of its 67,663 rows have. Rule T, 54,222 uses of a
code: the code is a type of the world. Rule F, 28,525: the code is a
family or a version, and the type is the member of the family that the
world has, and for a family with several the one with the most rows.
Rule R, 10,375: the world has no such type, in most cases because it no
longer flies, and the type is one of today of about its seats. Rule X,
109: a freighter or a helicopter, and the route has the type of its
distance. Each choice of rule R is the world's own: no page was read
for the seats of a type that the world does not have. A row with 2 or
more types gives them to the route's rotations of the day in turn, from
a type that is the route's own draw. `equipmentFor` gives a type by the
distance only to a route with no type in the data.

**The block time of a leg.** A leg with no record of its own has the
block time of its aircraft type over the distance, by both clocks
(`world.ScheduledBlockFor`). `internal/refdata/data/block-times.csv` has a
line for each of the 45 types: minutes on the ground and kilometres an
hour over the great circle. `scripts/block_table.py` makes it. 33 types
have the line of least squares of the minutes ramp to ramp of the T-100
table, July 2025 to June 2026, over 69,419 segments: an Airbus A320 has
42.5 minutes and 808 km an hour, and a Boeing 777-300ER 56.9 and 886. 6
types that the carriers of the United States do not fly have the line
of the minutes in the air of the flown flights of the summer of 2026,
and the minutes on the ground of their body. For a regional jet and a
wide-body those are the ramp minutes less the air minutes of the T-100
table, 31.0 and 35.2. For a turboprop they are the 16 minutes of
EUROCONTROL for a small airport, because the T-100 table has only
turboprops of 9 and 19 seats. 6 types have the figures of the nearest
type of their body, and the table names it. A block time is never under
the least block of the type (`equipment.ScheduledBlockBy`). Until 1
January 2027 each type had the distance at 820 km an hour and 30 or 40
minutes. The figure of the table is the flown figure of a leg. For a
type of the T-100 table it is a mean: that table has the sum of the
ramp minutes of a segment, and no middle value. The scheduled block of
a leg is the flown figure and the allowance of a schedule.

**The allowance of a schedule.** A carrier schedules a leg for more
minutes than the leg takes on the mean day.
`internal/refdata/data/block-allowance.csv` has the allowance by the
distance of the leg, and `scripts/block_allowance.py` makes it. The
source is the on-time record of the Bureau of Transportation Statistics
for November 2025: 612,628 flown flights of the carriers of the United
States that report. The allowance of a band is the mean of the scheduled
minutes less the flown minutes of its flights. The schedule has it in
whole minutes (`world.BlockAllowance`).

| Distance, km | Flights | Allowance, minutes | In the schedule | Flights in 100 that were flown in their scheduled minutes |
| --- | ---: | ---: | ---: | ---: |
| 0 to 499 | 115,225 | 4.1 | 4 | 74.4 |
| 500 to 999 | 177,864 | 4.8 | 5 | 75.5 |
| 1,000 to 1,499 | 124,901 | 5.4 | 5 | 75.4 |
| 1,500 to 2,499 | 127,853 | 5.4 | 5 | 73.8 |
| 2,500 to 3,999 | 54,953 | 7.3 | 7 | 74.6 |
| 4,000 and more | 11,832 | 8.4 | 8 | 72.3 |

The allowance is minutes, and no share of the flight. Over the 8,049
pairs of 1 carrier with 20 flights or more, the scheduled minutes are
6.7 and 1.007 times the middle flown minutes of the pair. That is 10.2
in 100 of a leg of less than 500 km and 2.7 in 100 of a leg of 4,000 km
or more. The page en.wikipedia.org/wiki/Schedule_padding says "about
110% of the expected flight time", which the record has only for the
shortest legs. A schedule is at the point 75 in 100 of the flown minutes
at each distance. The abstract of Hao and Hansen, "Block time
reliability and scheduled block time setting"
(ideas.repec.org/a/eee/transb/v69y2014icp98-111.html), says that poor
on-time performance leads to a longer scheduled block in the next year.
No page with a figure for the carriers of another region was opened:
for them the allowance is the model, from the record of the United
States.

The table has 1 column for each kind of carrier. The record has 4.8
minutes for the network carriers (443,890 flights), 6.9 for the 2
low-cost carriers (130,994) and 4.0 for the 3 ultra-low-cost carriers
(37,744). Those figures are measured and not used. Southwest is 85 in
100 of the flights of its kind and has 7.4 minutes, and JetBlue has
3.9: that is the choice of a carrier, and no rule of a kind. The hour of
the departure moves the allowance by about 1 minute, and is not built.

The on-time file names no aircraft type, and the world has no register
of aircraft. The T-100 types of the carrier and segment of each flight
of a tail give a type to 1,520 of the 6,094 tails, with 8 votes in 10
or more. On those tails the table of the block times is 0.3 minutes
under the mean flown minutes and 3 minutes over the middle flown
minutes, and 59 flights in 100 are flown in its figure.

**The flown block of a leg.** The simulator draws the minutes that a
leg flies around its flown figure, which is its scheduled block less
the allowance (`world.FlownBlock`, `internal/sim/flownblock.go`). The
draw is by the flight and the date. Its spread is that of the record
for the distance of the leg: the flown minutes of a flight less the
mean flown minutes of its carrier and pair, from the point 5 to the
point 95 in 100. For a leg of 1,000 to 1,499 km that is 17 minutes
under the flown figure to 23 over, and 2 under at the middle. A leg
does not fly less than the least block of its type.

The ends of the record are not drawn. The plan makes them itself: the
slot, the hold, the queue for the runway, the de-icing and the
diversion. The plan takes the delay of a leg at its gate from the draw
of the delay (`delayFor`), and the minutes of its block from this draw
(`dayplan.Options.Flown`, `Flight.BlockOver`). It does not read the
arrival figure of the draw of the delay. A wait for the runway that is
shorter than the reference wait makes up no minutes of such a leg: the
draw has the waits of an ordinary day in it. About 3 legs in 4 fly their
block or less. Such a leg lands before its time when it leaves on time,
and no leg leaves before its time. A late aircraft gets minutes back on
each leg of its line.

A manifest says what its blocks are (`Manifest.Blocks`). The simulator
draws the flown block only for a manifest whose blocks have the
allowance. Each leg of a manifest that was compiled before 1 January
2027 is flown in its block, as before. A recorded flight keeps its
record, and an empty leg of a recorded day has the flown figure with no
allowance.

By a compile, the mean leg of the default world has 5.2 minutes more:
the Airbus A320 5.0, the A321 5.6, the ATR 72 4.0, and the Boeing 787-9
and the 777-300ER 8.0. The default world has 32,580 aircraft in lines
where it had 32,115, and 277,283 block hours where it had 268,365. The
world by the local clock has 28,157 aircraft where it had 27,521.
Ryanair has 711 where it had 693, and the tables of the flown flights
have 647.

A world of 8 carriers by the local clock was flown from Monday 25
January 2027 to 07:30 UTC of the Wednesday, with the draw of the delay
at the gate at the sizes of the first leg of the record. 78 legs in 100
of the Tuesday were flown in their block, and the middle leg was 7
minutes under it. No leg of the 3 days flew less than the least block of
its type. The table has the legs of the Tuesday that landed less than 15
minutes late, by the place of the leg in the line of its aircraft.

| Carrier | Leg 1 | Leg 2 | Leg 3 | Leg 4 | Leg 5 | Leg 6 | Each leg |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| United | 86 | 82 | 82 | 82 | 80 | 84 | 83.4 |
| Air Canada | 86 | 80 | 82 | 83 | | | 82.9 |
| British Airways | 87 | 78 | 78 | 69 | 74 | | 80.0 |
| Lufthansa | 78 | 70 | 69 | 50 | 45 | 38 | 64.4 |
| easyJet | 83 | 80 | 71 | 68 | 64 | 60 | 72.2 |
| WestJet | 87 | 79 | 63 | 57 | | | 70.9 |
| Ryanair | 84 | 78 | 70 | 68 | 56 | 52 | 69.4 |
| Emirates | 85 | 86 | | | | | 86.6 |

United and Air Canada are on the line of the record for a network
carrier. Ryanair falls 32 points over 6 legs, where the ultra-low-cost
carriers of the record fall 24, and easyJet falls 23 from a first leg 8
points under the record's. Lufthansa has de-icing for 17 in 100 of its
minutes of delay. A late aircraft is 40.2 in 100 of the minutes of delay
of the 8 carriers, and the record has 39.3. Ryanair had 78, 65, 63, 52,
42 and 37 with no allowance and the first draw of the gate, on a flown
Tuesday of another tree.

In the plan of that Tuesday, built with and without the draw of the
flown block, the draw moves each place of Ryanair by 3 points or less.
1 leg in 5 flies more than its block, and the turn of a base has 2 to 5
minutes for it: see "The turn of a base" in
[known-defects.md](known-defects.md).

The record has the share of legs on time by the place of a leg in the
line of its tail on a day. A leg is on time when it lands less than 15
minutes late.

| Carriers of the record | Leg 1 | Leg 2 | Leg 3 | Leg 4 | Leg 5 | Leg 6 | Leg 7 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| Network, each day | 86 | 81 | 78 | 77 | 74 | 76 | 72 |
| Low-cost, each day | 91 | 84 | 78 | 72 | 69 | 68 | 66 |
| Ultra-low-cost, each day | 87 | 79 | 75 | 71 | 68 | 63 | |
| Network, Tuesdays | 88 | 85 | 82 | 81 | 78 | 80 | 76 |
| Low-cost, Tuesdays | 93 | 88 | 83 | 80 | 79 | 80 | 75 |
| Ultra-low-cost, Tuesdays | 88 | 82 | 80 | 76 | 72 | | |

**The United States.** For each flight that touches the United States
the compiler reads the T-100 Segment (All Carriers) table of the Bureau
of Transportation Statistics, July 2025 to June 2026, in place of the
2014 file (`data/t100-segments.csv`, made by `scripts/t100_table.py`).

- A route of the 2014 file that touches the United States is not flown,
  and a pair of the table is. A pair between 2 airports outside the
  United States is not in the table and keeps its 2014 route.
- The flights a day are the departures of the 12 months, the mean of
  the 2 directions, divided by 365. The whole part is that many
  rotations each day. A rest of 6/7 or more is 1 more each day, and a
  rest of 5/14 or more is 1 more that does not fly on a Tuesday or a
  Saturday. A pair with less than 5/14 of a flight a day is not in the
  schedule.
- The rotations of a pair have the types of the table in the shares of
  its departures.
- The seats of a flight are those of the cabin layout of its type and
  kind of carrier, and not those of the table. A type with no layout
  has the mean seats of a departure of that type of the carrier that
  flew it.
- The block time is the minutes ramp to ramp of a direction divided by
  its departures, and the allowance of a schedule for the distance. The
  record has flown minutes and no schedule. The block is taken when it
  is from 0.6 to 1.8 of the block time that the schedule gives the main
  type of the pair over the distance.
- The table has the carrier that flew a flight. The on-time record of
  November 2025 has the carrier that sold it too
  (`data/us-selling-carriers.csv`, made by `scripts/selling_bts.py`). A
  regional carrier's departures of a pair go to its selling carriers in
  the shares of that record. A pair that the record does not have takes
  the shares of the other direction, then the selling carrier with the
  most of the operator's flights at the 2 airports, then the operator's
  largest. The flight is the selling carrier's, in its banks, with the
  regional carrier as `operator`. 12 operators fly 7,793 flights a day.
  The record has no flight across a border. `data/operators.csv` has
  the operators that fly each of their flights for 1 carrier, each row
  with the page that says so: Jazz (158 flights a day) and Air Canada
  rouge (48) fly for Air Canada. A carrier that neither table has as an
  operator sells its own flights.
- The code 699 of the table. The code list of the table names it
  "A321Neoxlr", and the script has it as the A321-200. The table was
  set beside the fleet tables of the carriers' articles in Wikipedia on
  30 December 2026. United, Hawaiian and Alaska have the A321neo only,
  and they report under 721 only: 200.0, 189.0 and 188.9 seats for a
  departure, where the fleet tables have 200 for United and 189 for
  Hawaiian. A carrier with both types reports under both codes, and
  the seats are those of its 2 types. American has 186.2 seats under
  699 and 195.1 under 721: its A321-200 has 190 seats, and 102 on 15
  aircraft, and its A321neo 196. Delta has 189.5 and 193.8, against 191
  and 194. Frontier has 230.0 and 234.9, against 230 and 240. Spirit
  has 222.0 and 229.0, against 229 for both. JetBlue has 178.1 and
  170.9: its A321-200 has 159 or 200 seats and its A321neo 138, 160 or
  200. Under 698 American, Delta, United and Allegiant have 128.1,
  132.0, 126.0 and 156.0 seats, and their A319 has 128, 132, 126 and
  156. Under 694 American, Delta, United and JetBlue have 150.0, 157.0,
  150.0 and 161.3, and their A320 has 150, 157, 150 and 162. The
  mapping stays.
- The status table goes before the record. Spirit ceased on 2 May 2026
  and is not in the world, and Hawaiian's flights are Alaska's.
- A carrier that began after 2014 comes into the world with the code
  and the name of the table: Breeze (MX) with 162 flights a day, Avelo
  Airlines (XP) with 46. The name is the `CARRIER_NAME` of the table
  without the company words, and the name after "dba" where it has 2.
  The table's own codes of 3 characters, for 11 small carriers with no
  designator and 115 departures a day, are not in the world. 317
  departures a day are at airports that the airport file of 2014 does
  not have, and are not in the world.

**A rotation that comes back in a day.** The flight out of a rotation
with a minute of its own draw, which is each long rotation, has a
minute from which the rotation comes back in a day when there is one:
the aircraft has landed and had its turn 1,440 minutes after it left, so
1 aircraft flies the rotation each day (`inDay`). The draw is first
among such minutes in the windows that the schedule prefers, then among
such minutes in the hours of the airports' days, and then among the
minutes of before. A base with 2 long rotations of 528 and 447 minutes
and a turn of 90 has 2 aircraft in each of 40 worlds of a test. Before
31 December 2026 it had 3 in 6 of them: a flight out at 0600 leaves
before the aircraft of the day before is free at 0633.

**The days of the week.** `data/us-weekdays.csv` has the flights of
each day of the week as a part of the mean day, for the 10 carriers of
the on-time record with 1,000 flights or more and for all carriers
(`scripts/weekdays_bts.py`). It is of the 22 dates from 1 November 2025,
before the week of Thanksgiving. A pair of the record with a rest of
5/14 to 6/7 of a flight a day has 1 rotation that does not fly each day.
That rotation flies on 7 times the rest, rounded, which is 3 to 6 days.
Of the rotations of the 2014 file that are a route's second or later of
the day, 1 in 5 flies on 5 days. A carrier's rotations take their days
in the order of their draws. A day of the week needs the carrier's
rotations of the mean day times its share in the table. A rotation
takes the days that need the most, and each day that it takes needs 1
less. A carrier outside the
table has the shares of all carriers. A data directory without the
table gives each such rotation the week less Tuesday and Saturday, as
before 31 December 2026.

| Carrier | Tuesday | Wednesday | Saturday | The record: Tuesday | Wednesday | Saturday |
| --- | --- | --- | --- | --- | --- | --- |
| All carriers of the world | 0.964 | 0.970 | 0.934 | 0.935 | 0.945 | 0.900 |
| United | 0.965 | 0.991 | 0.925 | 0.963 | 0.991 | 0.921 |
| American | 0.945 | 0.946 | 0.934 | 0.944 | 0.946 | 0.932 |
| Delta | 0.999 | 1.007 | 0.868 | 1.001 | 1.007 | 0.855 |
| Southwest | 0.952 | 0.952 | 0.895 | 0.947 | 0.947 | 0.889 |
| Frontier | 0.611 | 0.605 | 0.831 | 0.447 | 0.451 | 0.885 |
| Ryanair, with the shares of all carriers | 0.956 | 0.964 | 0.922 | 0.935 | 0.945 | 0.900 |

**The figures.** Each is of the whole world with seed 1, compiled on 30
December 2026. A full day is a day on which each flight flies. The 3
changes of 31 December 2026 moved these figures of the local clock, and
the other tables of this section were not made again. The mean of a
week is 99,740 flights. The world has 28,353 aircraft in the lines and
1,040 out of them, and 15,956,822 seats on a full day where it had
16,038,421. By the count of each aircraft in a line of its carrier's
flights, a network carrier's aircraft flies 8.15 block hours on the
mean day where it flew 8.06, a low-cost carrier's 10.39 where it flew
10.44, and an ultra-low-cost carrier's 10.78 where it flew 10.95. The
4,579 wide-bodies fly 10.64 where 4,925 flew 10.05.

| | UTC clock | Local clock |
| --- | --- | --- |
| Flights on a full day, and the mean of a week | 103,688 and 100,878 | 105,073 and 100,627 |
| Carriers, and operators beside them | 518 | 432 and 12 |
| Airports | 2,883 | 2,896 |
| Aircraft in the lines, and out of them | 31,552 and 1,209 | 28,863 and 1,054 |
| Types | 5 | 45 |
| Flights from an airport of Asia | 34,456 | 32,810 |
| Europe | 35,130 | 30,726 |
| North America | 19,011 | 28,236 |
| Latin America | 7,094 | 5,947 |
| Africa | 4,550 | 4,071 |
| Oceania | 2,465 | 2,364 |
| Flights inside the United States (the table: 22,862) | 13,663 | 23,145 |
| Flights to and from it (the table: 4,427) | 4,919 | 4,750 |
| Block hours of an aircraft a day: network carriers | 7.92 | 8.43 |
| Low-cost carriers | 8.49 | 10.86 |
| Ultra-low-cost carriers | 9.47 | 11.62 |

The carriers of the United States flew 10.7 block hours a day for each
aircraft in 2019, and their wide-bodies 13.0: Southwest 10.5, JetBlue
11.9 and Spirit 12.2 (the MIT Airline Data Project, from Form 41,
<https://web.mit.edu/airlinedata/www/2020%2012%20Month%20Documents/Aircraft%20and%20Related/Total%20Fleet/Average%20Daily%20Block%20Hour%20Utilization%20of%20Total%20Operating%20Fleet.htm>).
American flew 9.9 to 11.1 hours in 2016 to 2019, Delta 10.2 to 10.4
and United 10.3 to 10.8, with 1 year at 12.4. The Boeing 777-300ER flies 11.2 hours a day in the schedule
and 16.5 in the schedule of the UTC clock, which has no hours for a
long flight.

The day of an aircraft that a carrier flies itself, in hours, by what
it does. A turn is counted as 55 minutes, 75 for an aircraft of 200
seats or more, and 100 after or before a leg of 4,500 km or more. The
wait is the time on the ground over that. The night is from the last
landing of a day to the first departure of the next.

| Carrier | Block | Turn | Wait at a hub | Wait at another airport | Night | Legs |
| --- | --- | --- | --- | --- | --- | --- |
| American | 9.90 | 1.94 | 0.41 | 1.26 | 10.48 | 3.1 |
| Delta | 9.77 | 1.96 | 0.43 | 1.26 | 10.58 | 3.1 |
| United | 9.89 | 1.56 | 0.63 | 0.99 | 10.93 | 2.7 |
| Lufthansa | 8.60 | 1.43 | 0.89 | 0.88 | 12.19 | 2.5 |
| Southwest | 11.26 | 2.64 | 0.05 | 0.26 | 9.79 | 5.3 |

Until the hubs were planned with their aircraft, a rotation of a hub
had a wave of departures by its part of the day, whatever aircraft was
at the hub then. American's aircraft flew 8.98 hours, Delta's 9.04,
United's 8.91 and Lufthansa's 8.40, and the night of American's
aircraft was 11.47 hours. What is left is the wait at the other airport
for a bank, 1.0 to 1.3 hours a day, and the night: no flight of 3,500 km
or less leaves after 2230 or lands after 0030. Lufthansa's routes are
of the 2014 file, with 1 to 4 flights a day by a rule, and its aircraft
fly 2.5 legs a day.

Departures by the hour of the airport's own clock, from 0000 to 2300,
at 3 airports. The record is the on-time record of 26 November 2025.

| Airport | Schedule | Departures in each hour |
| --- | --- | --- |
| Denver | Record | 4 0 0 0 0 16 29 59 43 69 50 86 34 83 34 50 41 77 40 68 76 24 24 13 |
| | Local clock | 0 0 0 0 0 47 56 68 104 74 44 68 48 50 59 47 44 68 37 66 65 7 27 0 |
| | UTC clock | 17 29 19 31 28 35 29 28 38 36 46 28 22 15 25 7 4 4 1 1 2 0 1 30 |
| Frankfurt | Local clock | 0 0 0 0 0 2 18 53 71 7 48 15 82 10 32 7 24 32 13 11 51 0 0 0 |
| | UTC clock | 0 0 0 0 0 0 3 43 45 48 46 48 34 37 33 28 33 24 36 31 27 0 0 0 |
| Beijing | Local clock | 0 0 0 0 0 31 60 50 69 52 42 90 45 52 32 60 38 39 93 9 38 10 18 2 |
| | UTC clock | 40 51 50 48 55 67 10 13 12 12 7 2 5 1 37 47 45 42 67 43 50 43 55 51 |

**The morning.** The record of 26 November 2025 has these shares in 100
of a day's departures in the hours from 0500, 0600, 0700, 0800 and
0900. American, Delta and United at the 6 hubs above: 0.2, 0.5, 6.6,
6.7 and 7.4. Southwest at its 10 largest airports: 3.9, 4.3, 7.9, 6.8
and 6.6. Chicago O'Hare 0.7, 2.9, 6.7, 8.9, 6.2. Atlanta 0.3, 2.0, 4.2,
7.8, 9.3. Denver 1.7, 3.2, 6.4, 4.7, 7.5. Dallas/Fort Worth 1.2, 2.1,
6.7, 10.1, 3.2. Charlotte 0.7, 1.4, 8.0, 2.8, 9.0. Phoenix 1.9, 3.6,
4.4, 8.6, 5.9. Los Angeles 2.5, 4.6, 6.0, 8.6, 8.8. Las Vegas 2.9, 7.2,
9.4, 5.9, 6.5. Houston 2.0, 2.7, 9.4, 2.0, 8.0. LaGuardia 0.4, 6.5,
6.1, 7.7, 7.1. The first wave of a base and the aircraft of a hub are
shaped to the record, as above. Until then each aircraft of a base
left from 0600 to 0800 and a hub had a wave of the dawn at 0600: Denver
had 137 departures from 0600 to 0700, and it has 56 where the record
has 29. The table has the sum over the 24 hours of the difference
between the departures of the schedule and of the record, at the 10
airports of the record with the most departures.

| Airport | Before | Now |
| --- | --- | --- |
| Chicago O'Hare | 580 | 486 |
| Atlanta | 516 | 436 |
| Denver | 419 | 297 |
| Dallas/Fort Worth | 523 | 369 |
| Charlotte | 458 | 460 |
| Phoenix | 361 | 303 |
| Los Angeles | 341 | 247 |
| Las Vegas | 226 | 174 |
| Houston | 497 | 345 |
| LaGuardia | 249 | 199 |

**The departure control.** The fleet of the departure control
(`fleetData` in `internal/host/ground.go`) has 39 of the 45 types: the
7 of before, the 15 that came with the schedule, and the 17 others
that the schedule has on more than 200 flights a day. The take-off
weight of a new row is the one of the reference table. The dry
operating weight is the empty weight of the type's article in Wikipedia
for 15 of the 32 rows: the Beechcraft 1900D, the Twin Otter, the Saab
340B, the Dash 8-100, -300 and -400, the CRJ200 and CRJ700, the ERJ
145, the Embraer 170, 190 and 195, the 717, the 737-700 and the
737-900ER. Each other figure is the world's own, by 1 rule: the weights
and the limits of the holds are those of a type of the fleet (the ATR
72, the Embraer 175, the A320, the A321, the 737-800 or the 787-9) in
the ratio of the take-off weights, and the arms are in the ratio of the
rows of the cabins. The 32 types have a cabin layout for each kind of
carrier ([business.md](business.md#the-layouts)).

[known-defects.md](known-defects.md#open-the-schedule-by-the-local-clock)
has what the schedule does not have.

### The flights that were flown

Outside the United States the route file is of June 2014. For the
carriers that 1 file of flown flights covers, the schedule by the local
clock reads 5 tables in its place (`data/adsb-*.csv`, made by
`scripts/adsb_table.py`). The code is `internal/world/flown.go`.

**The source.** The file is `2026_Q3_detailed_github.parquet` of the
release "aircraft_flight_schedules_2026_quarter3" of the repository
`MrAirspace/aircraft-flight-schedules` at GitHub. Each row is 1 flight,
which the publisher made from the ADS-B tracks of ADSB.lol. The detailed
aircraft types are from adsbdb.com, and the routes by callsign are the
standing data of Virtual Radar Server. The licence is the Open Database
License 1.0. The file has 1,026,954,012 bytes, and its SHA-256 sum
begins with `d7cf25ff`. It is not in this repository, and no row of it
is. The tables are in it under the same licence.

**The window.** The file has 16,018,874 rows from 29 June to 2 October
2026. The tables are of 13 whole weeks, from Monday 29 June to Sunday 27
September, with 15,175,255 rows. Each day of the week is in the window
13 times.

**Short days.** On 1 August the file has 1 row in 8 from 16:00 UTC, and
the day has 0.65 of the rows of the middle Saturday. 9 August has 0.74
of the middle Sunday. A day with less than 0.8 of the rows of the middle
day of its day of the week is a short day. Its flights are in no table.
The departures of a pair on the 12 other days of that day of the week
count 13/12 times. The nearest days that are not short are 13 August
with 0.83 and 4 July with 0.86.

**The airports of a flight.** A row has the airports near each end of
its track, and a route that the publisher looks up by the callsign. The
route is standing data and no part of the track. Of the rows with 1
airport on the ground at each end and a route of 1 leg, the route names
another origin for 13.3 in 100. That is 67 in 100 for Southwest, whose
callsigns fly several legs, and 0.7 to 2.1 in 100 for British Airways,
KLM, Lufthansa and Ryanair. An end of a track above 10,000 ft with 1
airport in its list is near another airport for more than half of the
rows. The rule of the script:

- An end is near when its level is the ground or under 3,000 ft.
- A near end has its 1 airport. With 2 or more it has the one that the
  route names, and then the one with the most near ends of the operator.
- An end that is not near has the airport of the route, when the other
  end is on that route.
- A row with no near end has the airports of a route of 1 leg.

Of the 9,528,720 rows with a callsign operator on the days that are not
short, the track has both airports for 5,116,630, and the route differs
for 637,908 of them. The track has 1 airport and the route the other for
2,369,745. The route has both for 1,081,716. 960,629 rows have no pair,
and 431,344 have 1 airport at both ends.

**Flights in 2 parts.** The publisher says that a long time with no
signal can make 2 rows of 1 flight, and that the linking has used the
callsign since the second quarter of 2025. A row of the same aircraft,
callsign and pair that begins less than 12 hours after the row before it
is a part of the same flight: 35,261 rows, 0.4 in 100. That leaves
8,101,486 flights, and 3 that begin within 10 minutes of the flight
before of the same aircraft.

**The carriers.** `data/adsb-operators.csv` has the carrier of the world
that sells the flights of each callsign operator: 441 operators.
54 are by hand, each with the page that says so, and the others
are from 1 row of `airlines.dat`. easyJet is EZY, EJU and EZS. Ryanair is
RYR, RUK and RYS. Wizz Air is WZZ, WMT and WUK. Lufthansa is DLH and
LHX. Lufthansa CityLine, HOP, Malta Air and Lauda Europe have no rows
under a callsign of their own. A carrier of the United States keeps the
T-100 table for each part, and the tables do not have it. A freighter, a
type that the world does not have and an airport that the airport file
does not have are not counted: 35,198, 73,509 and 195,251 flights.
4,477,790 flights of 324 carriers are left.

**The rule of coverage.** The file has the flights that a receiver
heard. A carrier is covered when 3 things hold:

1. It has 5 flights a day or more.
2. The track has both airports for half of its flights or more.
3. In 95 of 100 pairs of flights that 1 aircraft flies one after the
   other, the second leaves from the airport where the first landed.

Each of the 3 figures is compared as a whole number, as the rule says
it: 94.5 in 100 is 95 in 100, 49.5 is 50, and 4.5 flights a day are 5.

`data/adsb-carriers.csv` has the figures of each carrier. 62
carriers are covered, with 2,133,818 flights, 23,975 a day:
Ryanair, easyJet, Wizz Air, Lufthansa, Air Canada, British Airways, Air France, Qantas, Scandinavian Airlines System, Vueling Airlines, All Nippon Airways, KLM Royal Dutch Airlines, Eurowings, Norwegian Air Shuttle, Jet2.com, Iberia, Emirates, WestJet, Air New Zealand, Virgin Australia, Transavia France, Austrian Airlines, Jetstar Airways, LOT Polish Airlines, ITA Airways, Cathay Pacific, TAP Portugal, Finnair, VOLOTEA Airways, Aer Lingus, Brussels Airlines, Air Europa, Transavia Holland, EVA Air, Porter Airlines, China Airlines, Skymark Airlines, WestJet Encore, Air Baltic, El Al Israel Airlines, Icelandair, Hong Kong Express Airways, Iberia Express, Luxair, Philippine Airlines, Air Dolomiti, Discover Airlines, Croatia Airlines, Air Transat, Skynet Asia Airways, Virgin Atlantic Airways, Israir, KLM Cityhopper, AIRDO, Arkia Israel Airlines, Star Flyer, Tarom, Air Seoul, Bulgaria Air, Spring Airlines Japan, Cayman Airways, Airlines PNG. Of their flights, the track has both airports for
73.7 in 100, the route has 1 of the 2 for 25.3, and the route has
both for 1.0.

4 carriers are covered by the whole parts of 100. Qantas has 94.99 in
100 of its pairs, Israir 94.88 and Arkia 94.65. Solaseed Air, under its
2014 name Skynet Asia Airways, has both airports by the track for 49.56
in 100 of its flights. Volotea has 50.41 in 100 by the track and is
covered. SunExpress has 49.19 and is not.

The largest carriers that are not covered, each with its flights a day
in the file, the part in 100 with both airports by the track, and the
part in 100 of the pairs that join: IndiGo Airlines (1,335, 22 and 91), China Eastern Airlines (1,254, 1 and 85), China Southern Airlines (1,223, 1 and 84), Turkish Airlines (1,155, 25 and 91), Air China (936, 0 and 87), Gol Transportes Aéreos (730, 17 and 82), TAM Brazilian Airlines (697, 22 and 90), Pegasus Airlines (605, 13 and 91), Azul (510, 15 and 87), Air India Limited (464, 18 and 92), Qatar Airways (444, 37 and 90), Volaris (441, 6 and 92), Shenzhen Airlines (421, 2 and 84), Hainan Airlines (391, 1 and 83). The flights for an
aircraft and a day do not divide the carriers: Emirates has 1.75 and is
whole, and China Southern has 1.84 and is not.

**What the compiler takes for a covered carrier.**

- A route of the 2014 file is not flown. A pair of the tables with no
  airport in the United States is flown. A pair that touches the United
  States is flown when the T-100 table has it, with the flights a day,
  the types and the block time of that table.
- The flights a day, the types and the days of a pair of the tables are
  by the rules of a pair of the T-100 table, with 91 days.
- The block time is the middle value of the minutes in the air and the
  taxi times of the 2 airports, which are flown minutes, and the
  allowance of a schedule for the distance.
- The hours. `data/adsb-times.csv` has 1 minute of the UTC day for each
  flight of the mean day of a pair: the minute at which a flight left
  the runway. Rotation i of n has the minute at the place (i + 0.5) / n
  of the list. The flight leaves its gate the taxi time out before it,
  at the same minute of the local clock in the season of the schedule.
  The flight back has the first minute of the other direction that is
  not more than 30 minutes before the end of the turn of its aircraft.
  A pair of the T-100 table takes its hours in the same way.
- A night rule moves a flight to the nearest minute that it leaves
  open.
- The carrier has the name and the country of the table, and the mark
  `source` with the value `adsb-2026q3` in the manifest.

**The lines.** The tables have no line of an aircraft. A rotation of a
carrier with a hub that flies each day leaves at its minute, or up to 30
minutes after it when an aircraft of its base is free then. A rotation
that does not fly each day has 1 hour in the tables where its flights
left at 3 or 4 hours of the week. It takes a time in which an aircraft
of its base is free, the nearest to its minute.

**The week of an aircraft.** A planner makes the lines of the aircraft
for each day of the week, and an aircraft flies 1 rotation on Monday and
another on Tuesday at the same hour. The on-time record of the United
States has the tail number of each flight: from 1 to 22 November 2025
Frontier flew 632 pairs of airports with a direction in 1 week and 181
to 536 of them on a day, with 96 aircraft on a Tuesday and 150 on a
Sunday. The compiler has 4 rules for it (`internal/world/week.go`).

- The days of the week of a rotation are before its minutes. The
  rotations of a base of a carrier with bases, which is a low-cost
  carrier, have their days so that each day of the week has the same
  work at the base. The other rotations have the days of the record of
  their carrier, as before.
- A rotation of a base of the tables takes a time between 2 rotations of
  an aircraft on the days on which it flies. A rotation of 3 days and a
  rotation of the 4 other days have the same time of the same aircraft.
- A carrier with bases has no bank. Its aircraft come back when the turn
  at the other airport ends, and each of its rotations leaves when an
  aircraft of the base is free, at the time nearest to its minute of the
  tables. The base has 1 more aircraft only when no aircraft has the
  time in its day.
- An aircraft has a line for each day of the week. It takes a leg when
  it is at the airport and through its turn on each day of the leg, and
  each of its 7 lines is held to laws L1 to L3.

| Carrier | Aircraft in lines before | Aircraft in lines | Aircraft in the tables | Legs for an aircraft and a day | The same in the file |
| --- | --- | --- | --- | --- | --- |
| Ryanair | 1,114 | 694 | 647 | 5.0 | 5.9 |
| easyJet | 489 | 347 | 366 | 4.7 | 4.9 |
| Wizz Air | 324 | 254 | 226 | 4.2 | 5.2 |
| Vueling Airlines | 169 | 117 | 131 | 5.8 | 5.7 |
| Eurowings | 160 | 120 | 121 | 4.1 | 4.9 |
| Jetstar Airways | 136 | 97 | 97 | 4.2 | 4.1 |
| Norwegian Air Shuttle | 123 | 81 | 100 | 5.3 | 5.4 |
| Jet2.com | 138 | 108 | 143 | 3.6 | 3.9 |
| WestJet | 155 | 114 | 160 | 4.0 | 3.2 |
| Transavia France | 108 | 66 | 101 | 5.2 | 4.3 |

The 36 carriers with bases whose lines changed had 5,598 aircraft in
lines and have 4,595, and the tables have 4,649 of them. The world has
27,112 aircraft in lines where it had 28,193. Jet2.com and Norwegian
have fewer aircraft than the tables because the schedule has fewer of
their flights: a pair with less than 5/14 of a flight a day is not in
it. WestJet and Transavia France fly more legs a day in the schedule
than their aircraft flew, and Ryanair, Wizz Air and Eurowings fewer:
the rule fills the day of each carrier's aircraft in the same way.

**The night between 2 lines.** A line is the legs of 1 tail on 1 day of
the week, and an aircraft does not fly the same line each day: it flies
a chain of lines that closes after some weeks
(`internal/world/follow.go`). In the file of the flown flights 98 in 100
of the pairs of flights that an aircraft of Ryanair flew 1 after the
other join at 1 airport, and 97.5 in 100 of easyJet's. The compiler has
3 rules, for the lines of 1 carrier, 1 type and 1 operator.

- A line whose tail's next line begins where it ends keeps its aircraft.
- The other lines of an airport are joined first in, first out: the
  aircraft that came in first goes out first, after the turn of the
  schedule. The airport has the fewest aircraft on the ground with which
  each line has one. No flight has another minute.
- An airport at which more lines end than begin in the week has
  aircraft with no line. Each line with no aircraft has the one that
  waits the least for it, by an empty leg with no seat for sale.

The manifest names the line that follows a line (`follows`) and the
empty legs (`positions`). 55,120 of the 184,152 lines of the week follow
another tail, and the week has 3,843 empty legs: 549 a night. The
aircraft of a carrier are the weeks of its chains.

| Carrier | Tails | Aircraft | Aircraft in the tables | Empty legs a week |
| --- | --- | --- | --- | --- |
| Ryanair | 694 | 694 | 647 | 21 |
| easyJet | 346 | 346 | 366 | 7 |
| Wizz Air | 254 | 253 | 226 | 42 |
| Lufthansa | 340 | 336 | 364 | 28 |
| Air France | 274 | 264 | 282 | 21 |
| British Airways | 319 | 313 | 299 | 21 |
| Emirates | 254 | 241 | 264 | 21 |
| Air Canada | 395 | 396 | 333 | 14 |
| United | 1,531 | 1,510 | not in the tables | 0 |
| American | 1,730 | 1,715 | not in the tables | 70 |
| Saudia | 262 | 305 | not in the tables | 238 |
| World | 27,116 | 27,322 | | 3,843 |

**The room before a ban.** The schedule by the local clock plans a
flight to the minute at which a night ban begins at Frankfurt, Hamburg,
Duesseldorf and Zurich: the rule of each has the hours of a planned
flight and a leave for a flight that is late
(de.wikipedia.org/wiki/Nachtflugverbot, read on 31 December 2026). At
each other airport with a ban it leaves 60 minutes, as the schedule by
the UTC clock does at each airport. The tables have 34 take-offs of
Lufthansa at Frankfurt from 22:00 to 22:44 by the clock of the summer
and none from 22:45. Lufthansa had 77 departures there from 20:00 to
21:00 by the winter clock and none later. It has 19 and 58 from 21:00 to
22:00, and 336 aircraft in lines where it had 359. Frankfurt has 47
movements from 22:00 to 06:00, and its rule permits an average of 133.

A flight of the tables that a night rule closes moves to the nearest
open minute. The flights that a rule moves take the steps of 5 minutes
before the ban in turn, 4 movements of the runway at a step: 4 in 5
minutes are 48 in an hour, and the tables have 41 take-offs at Frankfurt
in the hour before its ban. Before this rule 37 flights left the gates
of Frankfurt at 20:45 UTC. With the rule Lufthansa has 340 aircraft in
lines, and the world 27,116. On a flown Monday of 8 carriers the ban of
Frankfurt cancelled 9 flights before the rule and 7 after it: the
flights that it cancels are late for other causes.

**The world of 31 December 2026, before and after.** The world has
438 carriers where it had 432, and 101,818 flights on the
day of the full schedule where it had 105,073. The mean day has
93,261 flights and had 99,740. 27,112 aircraft are in
lines, and 28,353 were. Of the flights of the day, 27,675 touch
the United States and are of the T-100 table, 25,225 are of the tables
of the flown flights, and 48,918 are of the 2014 file. Before,
77,398 were of the 2014 file. The compiler takes 28 to 44 seconds and
370 MB of memory for the world, on a machine that other work shares.

| Carrier | Flights a day in the tables | Flights of the mean day in the world | Aircraft in lines | Aircraft in the tables | Aircraft in lines before | Fleet on the carrier's page |
| --- | --- | --- | --- | --- | --- | --- |
| Ryanair | 3,718 | 3,278 | 694 | 647 | 1,518 | 651 |
| easyJet | 1,771 | 1,546 | 347 | 366 | 647 | 356 |
| Wizz Air | 1,110 | 973 | 254 | 226 | 251 | 118, and 127 at Wizz Air Malta |
| Lufthansa | 1,090 | 1,061 | 336 | 364 | 312 | 274 |
| Air France | 736 | 704 | 274 | 282 | 357 | no figure |
| KLM | 634 | 621 | 213 | 202 | 142 | 126 |
| British Airways | 840 | 815 | 319 | 299 | 222 | 254 |
| Iberia | 490 | 460 | 168 | 150 | 114 | 92 |
| Vueling Airlines | 685 | 659 | 117 | 131 | 163 | 136 |
| SAS | 726 | 667 | 194 | 172 | 259 | 139 |
| Emirates | 456 | 445 | 254 | 264 | 170 | 290, of which 24 are freighters |
| Air Canada | 1,027 | 960 | 395 | 333 | 270 | 210 |
| ANA | 673 | 668 | 231 | 210 | 214 | 259 |
| Cathay Pacific | 335 | 334 | 166 | 169 | 140 | 180 with its freighters |
| Air New Zealand | 412 | 407 | 126 | 113 | 62 | 115 |
| Virgin Australia | 404 | 394 | 124 | 157 | 38 | 109 |
| Jetstar Airways | 361 | 354 | 97 | 97 | 89 | 99 |
| Norwegian Air Shuttle | 507 | 413 | 81 | 100 | 287 | 94 |
| Jet2.com | 492 | 364 | 108 | 143 | 183 | 120 |
| Eurowings | 550 | 481 | 120 | 121 | 219 | 90 |
| TAP Portugal | 330 | 322 | 136 | 109 | 117 | 94 |
| ITA Airways | 342 | 325 | 110 | 93 | 217 | 110 |
| Qantas | 729 | 705 | 258 | 281 | 142 | 132, and 96 at QantasLink |

The flights of the mean day in the world are fewer than those of the
tables because a pair with less than 5/14 of a flight a day is not in
the schedule. Each page is the carrier's page in Wikipedia, read on 31
December 2026. The aircraft in the tables are those of each operator of
the carrier: Air Nostrum with Iberia, Jazz and Air Canada Rouge with Air
Canada, BA CityFlyer with British Airways, QantasLink with Qantas.

The departures of a hub's carrier by hour of the local day, as the sum
of the differences of the 24 hours between the tables and the world:

| Hub and carrier | Departures a day in the tables | In the world | Sum of the differences by hour | In the world before | Sum of the differences before |
| --- | --- | --- | --- | --- | --- |
| Frankfurt, Lufthansa | 306 | 298 | 175 | 206 | 261 |
| Dubai, Emirates | 208 | 210 | 44 | 126 | 219 |
| London Heathrow, British Airways | 318 | 310 | 79 | 163 | 204 |
| Amsterdam, KLM | 314 | 308 | 87 | 99 | 224 |
| Hong Kong, Cathay Pacific | 165 | 164 | 38 | 108 | 193 |
| Paris Charles de Gaulle, Air France | 346 | 334 | 62 | 208 | 220 |
| Sydney, Qantas | 142 | 141 | 38 | 50 | 117 |

Istanbul, Doha and Singapore are hubs of carriers that are not covered.

### The operating day of a carrier

A world whose manifest has `clock` with the value `local` flies each
carrier's operating day. The world has 1 clock, in UTC, and 2 kinds of
day.

**The UTC day of the world.** At 0000 UTC the day number of the world
moves on by 1, the plan of the new UTC day is made from the plan of the
day that ends, the carriers settle with each other and with the
agencies, and the fuel fares are set. The date of the pages of the
whole world is the UTC date.

**The operating day of a carrier.** A carrier's day begins at its
`day_start` and has 1,440 minutes. From 0000 UTC to its `day_start` a
carrier is in the day before the UTC day: it reads the plan of that
day, its roster is in that day, and its minute is the minute of the UTC
day and 1,440. So the world has 2 plans for some hours of each UTC day.
A thing that happens at a UTC moment goes into each of the 2: a
closure of an airport, the weather, a flow program. 2 flights of 2
carriers are at 1 moment when they have 1 minute of the UTC day, and
the shop and the connections compare them so.

**What happens when a carrier's day begins.** The clock of the world is
held. The scorecard of the day that ends is closed into the carrier's
book of record, with its rank against the last closed day of each other
carrier. The bookings of the day that ends are purged with their
inventory, and then the carrier is in the new day: its roster turns,
its aircraft begin where the day before left them, and the bookings of
the new day are written. A flight that leaves in the first 180 minutes
of the day has its name list, and the passengers who came to its
counter before the day began, at this moment: no step of a flight is on
the evening before. Then the clock goes on.

**The first day of a world** is built from the schedule, as the day
before it is: each aircraft is where its first flight leaves.

**What a seat sees.** Each answer to a seat about its carrier is at the
carrier's own position. `carrier_state` has `operating_day`: `pos` is
the minutes after 0000 UTC of the UTC day in which the operating day
began, `day` the number of the operating day, `date` its date, which is
the date at the carrier's hub when the day begins, `day_start` the
minute of the UTC day at which it begins, `clock` the clock of the
schedule, and `utc_pos` the position of the world. The minutes of the
carrier's flights are on the clock of `pos`. The times of the exports
and of the pages are UTC times of day.

**A world that stops and starts again** continues its day in the UTC
day in which it stopped and in the UTC day after it: it has the 2
plans, each carrier in its day and each roster in the day of its
carrier.

**What such a world does not do** is in
[known-defects.md](known-defects.md#open-the-schedule-by-the-local-clock):
it runs on 1 machine, joins no other world and takes no schedule file,
and its book has 1 day.


### The passengers of a flight that lands at another airport

A flight that lands at another airport has its passengers at the wrong
airport. The airline carries them on by 1 of 2 ways.

- **By road**, when the 2 airports are 150 km apart or nearer by the
  great circle. The coaches leave 60 minutes after the flight is at its
  gate, and make 50 km of the great circle in an hour.
- **On a flight**, when the airports are further apart. The airline
  flies the passengers on when their own airport opens. That flight
  leaves 30 minutes after the aircraft came in at the earliest, and
  takes the time of a ferry over the pair.

The scorecard has 2 costs for each passenger, from the minute at which
the flight is at its gate at the other airport.

- The line `diversions` has the way on. A seat in a coach costs $0.25
  for each kilometre of the great circle. A passenger who is flown on
  costs $300, the scorecard's estimate for a passenger who is moved to
  another flight.
- The line `passenger rights` has what the law owes a passenger who is
  that late at the airport of the ticket. It is counted in place of
  what the law owes for the flight's own delay. A passenger who waits
  for the airport to open waits a night, and a hotel is owed.

A passenger who was to connect at the airport is late for the connection
by the same minutes. The counter of the flight onward counts a missed
connection as it does behind any late flight.

In this example a flight from Denver to Santa Ana has 142 passengers and
is 55 minutes late. It would land at 2330, when Santa Ana is closed, and
it is at its gate at the other airport at 2335.

| | It lands at Ontario, 49 km away | It lands at Denver, 1,360 km away |
| --- | --- | --- |
| The way on | by road | on a flight, when Santa Ana opens at 0700 |
| The passengers are at Santa Ana | at 0134, 174 minutes late | at 0700, 500 minutes late |
| `diversions` | $1,739.50 | $42,600 |
| `passenger rights`, United States | $0 | $23,430 |

The coaches leave Ontario at 0035 and take 59 minutes. United States law
owes a meal for a wait of 3 hours, and 174 minutes are fewer. A night at
Denver is a hotel of $150 and a meal of $15 for each passenger.

The board has the flight's `diversion`: the airport, the way on, when
the passengers are at their own airport, where they are now, and the 2
costs. `GET /carrier/<code>/noc` lists the day's `diversions`, and the
page of the operations centre has them with the aircraft out of place.
The carrier's tape has a line when the flight is at its gate.

**The aircraft.** The aircraft is at the airport where it landed. The
list of aircraft has it there, the next leg of its line has no aircraft,
and the desk recovers the line. When the aircraft has no more legs, the
desk ferries it to where its line begins the next day, as it ferries any
aircraft out of place. The `ferry` lever and that ferry have an aircraft
land at an airport with a night rule when the airport opens. The desk's
own recovery of a line flies no ferry that would land sooner. Until 24
December 2026 the list of aircraft had a diverted aircraft at the
flight's own airport, and the desk did not send it home.

The numbers of this section are the world's: 150 km, 60 minutes, 50 km
an hour, and $0.25 for a passenger and a kilometre by road. No source
was read for the price of the road.

These are not done. The bag office at the passengers' own airport does
not work a diverted flight. The flight that carries the passengers on is
not in the plan: it has no aircraft and no crew, and its cost is the
$300 for each passenger. The desk's own recovery of a line does not wait
for an airport to open, and the leg stays cancelled. The record of a
recorded day can have a diversion, and an event can close an airport to
a flight in the air. Neither has its passengers carried on.

### What the airports cost a day

The whole sky of 103,688 flights, built 2 times with no rosters: with
the airports and with none
(`TestWhatTheAirportsCostADayOnAWorld`, 23 December 2026). The storm
leaves Beijing, the busiest airport, 45 per cent of its rate from 1400
to 1800.

| Day | Airports | Leave within 15 minutes | Land within 15 minutes | Mean delay in | Cancelled | Held at the gate for a runway |
| --- | --- | --- | --- | --- | --- | --- |
| No weather | none | 77.24% | 78.49% | 12.73 min | 87 | |
| No weather | with | 77.28% | 78.58% | 13.03 min | 165 | 0 |
| As drawn, 3 weather systems | none | 76.07% | 77.31% | 13.55 min | 98 | |
| As drawn, 3 weather systems | with | 75.97% | 76.67% | 14.48 min | 181 | 361 flights, 3,372 min |
| Storm over Beijing | none | 77.05% | 78.30% | 12.90 min | 87 | |
| Storm over Beijing | with | 76.82% | 78.08% | 13.68 min | 181 | 384 flights, 14,092 min |

**The runways.** On the day with no weather, 23,498 flights wait 62,742
minutes more than their schedule has, and the longest waits 20 minutes.
The flights that the day's own delays move into a busier minute wait
longer, and the flights that they move out of one make up delay: the
share of flights on time does not fall. In the storm 384 departures are
held at the gate, the longest for 115 minutes.

**The night rules.** They cancel 51 flights on the day with no weather:
12 at Duesseldorf, 8 at Frankfurt, 7 at Munich, 7 at Stuttgart, 5 at
Sydney, 4 at Geneva, 3 at Narita, 2 at Hamburg, 2 at San Diego and 1 at
Zurich. They hold 1 flight, for 4 minutes. The other 27 cancellations
that the airports add are the legs that those flights leave with no
aircraft, and crews that a late leg takes past a limit. The 51 are more
than an airline has: the compiled schedule plans departures up to the
first minute of a ban, and an airline's schedule leaves room before
one. The schedule is not changed here.

The compiled schedule does not know the night rules. Of its 3,457
departures a day from the 13 airports of the table that it serves, 380
are planned inside the hours of a ban on departures, and have the
airport's leave. 141 more are planned in the hour before a ban, and 34 of
those in its last 15 minutes: each is cancelled when the day makes it
late by more than the airport's grace.

**With the crews and the desks.** 14 days of the compiled sky with the
rosters, the checks and the desks on autopilot, flown with the airports
and with none (24 December 2026). Each figure is of the end of a day.

| | With no airports | With the airports |
| --- | --- | --- |
| Flights cancelled | 286 to 399 | 350 to 499 |
| Of them for a night rule | | 40 to 47 |
| Flights that land at another airport for a night rule | | 1 to 3 |
| Aircraft out of place | 61 to 84 | 81 to 112 |
| Departures held at the gate for a runway | | 262 to 271 |

The airports add 59 to 105 cancelled flights on a day, of 103,688. The
figures do not grow from day to day. About half of the added
cancellations are the night rules' own, and the others are the legs that
those flights leave with no aircraft or no crew.

**The 14 days with the gates.** The same 14 days of the compiled sky,
with the rosters, the checks and the desks on autopilot, before the plan
had gates and with them (24 December 2026). The first column is the last
column of the table in "Crews that change aircraft". Each figure is of 1
day, and the figure in parentheses is the mean of the 14 days.

| | Before the gates | With the gates |
| --- | --- | --- |
| Cancelled for crew when the day begins | 290 to 368 (325) | 291 to 362 (325) |
| Flights cancelled when the day ends | 384 to 479 (424) | 381 to 471 (427) |
| Of them for crew | 203 to 277 (233) | 206 to 270 (234) |
| Of them with no aircraft | 115 to 167 (147) | 115 to 175 (150) |
| Of them for another cause | 40 to 47 | 40 to 47 |
| Aircraft out of place when the day ends | 87 to 117 (98) | 87 to 121 (101) |
| Arrivals that wait for a gate | None | 160 to 180 (169) |
| Minutes that they wait | None | 1,667 to 2,668 (2,018) |
| Longest wait of the day, in minutes | None | 39 to 46 |
| Arrivals sent to a remote stand | None | None |
| Departures de-iced | None | None |
| Legs that wait for a crew from another aircraft | 878 to 891 | 879 to 892 |
| Legs that fly with a crew that kept its aircraft | 259 to 287 (270) | 258 to 291 (271) |

The figures do not grow from day to day. The mean of the first 7 days is
428 flights cancelled and 102 aircraft out of place, and that of the
last 7 is 427 and 100. 169 arrivals a day wait for a gate in the first 7
days, and 169 in the last 7. On each day the airports worked again when
the day ends change no flight, and the plan gave up on no line. In the
14 days the airports began again 84 times, where they began again 43
times before the gates, and did not give up. A day of the probe takes 53
to 105 s to compute.

**The date of the 14 days.** The plan draws a day's weather and each
flight's own delay from the date of the day, and the 14 days are flown
for the date 30 days after the day on which they are flown. Each table of
14 days in this document that was made on 24 December 2026 is of 23
January: 4 weather systems, and 40 to 47 flights a day cancelled for a
night rule. 2 tables of 14 days are held against each other only when
both are of 1 date.

The same 14 days were flown for 24 January, before the gates and with
them, on the same world. That date has 2 other weather systems, and 104
flights a day are cancelled for a night rule. Before the gates, 418 to
559 flights are cancelled when a day ends, 477 as a mean, and 83 to 120
aircraft are out of place, 95 as a mean. With the gates, 421 to 549 are
cancelled, 478 as a mean, and 78 to 118 aircraft are out of place, 96 as
a mean. 138 to 152 arrivals a day wait for a gate, about 1,870 minutes in
all as a mean, and 2 to 7 a day go to a remote stand. The plan gave up on
no line and the airports did not give up on either run.

The second column has more than the gates. Its world also has what came
after the first column was flown: the notices to passengers, the
cancellation that the plan holds, and the coupons that change at the
airport. The gates are therefore not the only difference between the 2
columns. The 14 days with the gates were flown before and after the last
2 of those changes, and each figure of the table was the same.

The 14 days have no de-icing: on 24 December 2026 the world drew no
snow. The figures of the de-icing are of 2 days that are built with snow
added. On the day of
the compiled sky with snow over Beijing from 1400 to 1800, 207 departures
are de-iced in 18,825 minutes, the longest in 273, and 191 arrivals wait
1,803 minutes for a gate. On the recorded day with snow over Chicago
O'Hare from 1400 to 1800, 264 departures are de-iced in 17,159 minutes,
the longest in 104, and 26 arrivals wait 284 minutes for a gate. Each
snow leaves 60 per cent of the rate.

**The recorded day.** The day of 26 November 2025 is the same day with
the airports and with none: 22,825 flights fly and 64 are cancelled,
81.01 per cent leave and 78.57 per cent land within 15 minutes, no
flight has a wait beyond its record, and no night rule stops a flight.

**The gates and the de-icing.** The whole sky again, built with no
rosters, with the airports and with none
(`TestWhatTheGatesAndTheDeIcingCostADayOnAWorld`, 24 December 2026). The
first row is the plan before it had gates. On that date the world's own
systems brought no snow. The snow over Beijing is added to the day: it
falls from 1400 to 1800 and leaves 60 per cent of the rate.

| Day | Land within 15 minutes | Mean delay in | Cancelled | Arrivals that wait for a gate | Departures de-iced |
| --- | --- | --- | --- | --- | --- |
| No weather, before the gates | 77.96% | 13.34 min | 160 | | |
| No weather | 77.94% | 13.35 min | 161 | 124, 816 min | 0 |
| As drawn on 26 November 2026, 4 systems | 76.04% | 14.80 min | 173 | 138, 920 min | 0 |
| Snow added over Beijing | 77.46% | 13.78 min | 164 | 191, 1,803 min | 207, 18,825 min |

On the day with no weather, 124 of 103,527 arrivals wait for a gate, the
longest for 60 minutes, and the desk sends 1 to a remote stand. In the
snow over Beijing 207 departures ask for the pads in the 4 hours, and
the pads take half of the runway's normal rate. The longest de-icing is
273 minutes. 191 arrivals of the day wait for a gate, where 124 wait on
the day with no weather: the aircraft that are de-iced keep their gates.
No departure is de-iced a second time. The runway keeps 60 per cent of
its rate, which is more than the pads take.

The schedule gives 21,357 gates to 6,211 pairs of a carrier and an
airport. 2,760 of the pairs have 2 gates, for 1 aircraft at a time. The
most are 32, and the hubs of the largest carriers have 25. The margin
decides how many arrivals wait. These are the waits of the day with no
weather with 5 margins:

| Margin | Gates | Arrivals that wait | Minutes | Sent to a remote stand |
| --- | --- | --- | --- | --- |
| None | 15,024 | 1,085 | 12,340 | 19 |
| 1 gate for each 10 aircraft, and none for fewer | 15,187 | 869 | 10,895 | 19 |
| 1 gate at each airport | 21,235 | 194 | 1,140 | 1 |
| 1 gate for each 10 aircraft, or part of 10 | 21,357 | 124 | 816 | 1 |
| 1 gate for each 5 aircraft, or part of 5 | 21,902 | 36 | 336 | 1 |

The plan has the fourth row. With no margin, 1 arrival in 100 waits. 1
gate more at each airport takes 891 of those 1,085 waits away, and 1
gate for each 10 aircraft takes 216: most of the waits are at stations
where the carrier has fewer than 10 aircraft at a time. No measurement
of an airline was read to hold these figures against.

**The recorded day and the gates.** The day of 26 November 2025 is as it
was before the plan had gates: 22,825 flights fly and 64 are cancelled,
81.01 per cent leave and 78.57 per cent land within 15 minutes, and the
mean delays are 15.15 minutes out and 16.81 in. No arrival waits for a
gate and no departure is de-iced. The record gives 5,350 gates to 1,533
pairs of a carrier and an airport. The airports worked again change no
flight.

When somebody adds snow over Chicago O'Hare from 1400 to 1800, with 60
per cent of the rate, the day changes. 264 departures are de-iced in
17,159 minutes, the longest in 104. 26 arrivals wait 284 minutes for a
gate, the longest for 24. 22,822 flights fly and 67 are cancelled, and
79.61 per cent leave and 77.65 per cent land within 15 minutes. The same
snow with no airports holds the arrivals only: 80.75 and 78.35 per cent.

**The time.** The gates and the de-icing make the airports slower to
work. These are 3 runs of each plan in turn on the whole sky, on an
Apple M2 Max that had other work (24 December 2026). Before the gates,
the airports worked again in the day take 0.07 to 0.10 s, and a day with
the airports is built in 1.8 to 2.0 s. With the gates and the de-icing
they take 0.19 to 0.23 s, and the day is built in 2.1 to 2.5 s. The pass
changes nothing when the day has not changed: on each of the 3 days, the
airports worked again at 1200 change no flight.

**The climate, the cost of de-icing and the sizes of the gates.** The
whole sky built with no rosters, before the world had a climate and a
size for a gate, and with them
(`TestWhatTheGatesAndTheDeIcingCostADayOnAWorld`, 26 December 2026, on
the `world.json` of that date). The snow over Beijing is added to the
day, as before.

| Day | Plan | Land within 15 minutes | Mean delay in | Cancelled | Arrivals that wait for a gate | Departures de-iced | Cost of the de-icing |
| --- | --- | --- | --- | --- | --- | --- | --- |
| No weather | before | 76.80% | 14.17 min | 192 | 64, 518 min | 0 | |
| No weather | now | 76.81% | 14.17 min | 192 | 54, 427 min | 0 | |
| As drawn on 26 November 2026, 4 systems | before | 74.62% | 15.57 min | 202 | 70, 540 min | 0 | |
| As drawn on 26 November 2026, 4 systems | now | 74.51% | 15.81 min | 202 | 66, 536 min | 374, 28,385 min | $1,997,500 |
| Snow added over Beijing | before | 76.35% | 14.49 min | 194 | 70, 577 min | 180, 10,852 min | not counted |
| Snow added over Beijing | now | 76.35% | 14.49 min | 194 | 59, 480 min | 180, 10,852 min | $930,000 |
| As drawn on 24 January 2027, 2 systems | before | 75.25% | 15.27 min | 160 | 69, 515 min | 0 | |
| As drawn on 24 January 2027, 2 systems | now | 75.25% | 15.27 min | 160 | 64, 498 min | 0 | |
| As drawn on 22 January 2027, 3 systems | before | 75.18% | 15.03 min | 252 | 67, 374 min | 0 | |
| As drawn on 22 January 2027, 3 systems | now | 73.72% | 16.39 min | 263 | 110, 1,074 min | 1,355, 81,213 min | $6,887,500 |

On each of the 5 days the airports worked again change no flight, and
do not give up. No departure is de-iced a second time.

- **26 November.** The system over Beijing is 0.3 degrees colder than
  the mean of the month, and brings snow to 3 of its 8 airports. The one
  over Paris is 6.0 degrees colder and brings snow to 2 of 10. The one
  over Moscow Domodedovo is 3.2 degrees colder and brings snow to its 3
  airports. The one over New York is 3.8 degrees warmer, and brings none
  to its 38. Of the 28,385 minutes of de-icing, 13,565 are at
  Domodedovo, 10,430 at Sheremetyevo, 3,465 at Charleroi, 839 at Vnukovo
  and 66 at Chifeng. The longest de-icing is 214 minutes.
- **24 January.** This is the date of the 14 days. The world draws a
  system over Chongqing that is 1.5 degrees warmer than the mean, and one
  over Duesseldorf that is 4.9 degrees warmer. Neither brings snow to an
  airport. 15 and 24 January are the 2 days of January 2027 with no snow
  under a drawn system.
- **22 January.** A system over Amsterdam is 3.6 degrees colder than the
  mean and brings snow to 36 of its 39 airports. One over Atlanta is 3.4
  degrees colder and brings snow to 4 of 21. The 5 airports with the most
  minutes of de-icing are Frankfurt with 15,753, Duesseldorf with 13,955,
  Hamburg with 12,096, Paris Charles de Gaulle with 9,999 and Amsterdam
  with 6,313. The longest de-icing is 304 minutes. 2 of the 110 arrivals
  that wait for a gate are of wide-body aircraft, and wait 29 minutes.

Quote [the baseline of 14 days](#the-baseline-of-14-days) and not the 2
tables below, which were flown without the calendar, the defects and the
dispatch desk.

**The 14 days with the climate and the sizes.** 14 days of the compiled
sky with the rosters, the checks and the desks on autopilot, each flown
for 24 January 2027, before the world had a climate and a size for a
gate, and with them (26 December 2026, on the `world.json` of that
date). Each figure is of 1 day, and the figure in parentheses is the mean
of the 14 days.

| | Before | Now |
| --- | --- | --- |
| Flights cancelled when the day ends | 303 to 454 (356) | 303 to 454 (356) |
| Aircraft out of place when the day ends | 52 to 92 (71) | 52 to 92 (71) |
| Arrivals of narrow-body aircraft that wait for a gate | 74 to 86 (78) | 72 to 84 (75) |
| Minutes that they wait | 526 to 665 (582) | 518 to 658 (571) |
| Longest wait of the day, in minutes | 45 to 53 | 45 to 53 |
| Arrivals of wide-body aircraft that wait for a gate | 2 to 3 (2) | None |
| Minutes that they wait | 4 to 10 (7) | None |
| Narrow-body aircraft at a wide-body gate | | 3 to 5 (4) |
| Arrivals sent to a remote stand | None | None |
| Departures de-iced | None | None |

Neither system of 24 January brings snow to an airport. On each of the
14 days no airport has snow, no departure is de-iced, and the de-icing
costs nothing. Each day has the same count of cancelled flights and of
aircraft out of place before and now. The sizes take the wait of 5
arrivals a day away, as a mean: a carrier with aircraft of both sizes at
an airport has a margin for each size.

The figures do not grow from day to day. The mean of the first 7 days is
347 flights cancelled and 66 aircraft out of place, and that of the last
7 is 366 and 75, before and now. The last day has 324 flights cancelled
and 67 aircraft out of place. 76 arrivals a day wait for a gate in the
first 7 days now, and 75 in the last 7. On each day the airports worked
again when the day ends change no flight. The plan gave up on no line.
The airports began again 39 times in the 14 days and did not give up,
before and now. A day took 225 to 1,323 s to compute before and 112 to
687 s now. The machine had other heavy work at both times, and the 2
times are not held against each other.

**5 days of a date with snow.** The date of the 14 days has no snow. 5
days were therefore flown for 22 January 2027 too, in the same way,
before and now (26 December 2026). Each of the 5 days has the snow of
that date at 40 airports. Each figure is of 1 day, and the figure in
parentheses is the mean of the 5 days.

| | Before | Now |
| --- | --- | --- |
| Flights cancelled when the day ends | 372 to 471 (417) | 391 to 489 (434) |
| Aircraft out of place when the day ends | 84 to 103 (96) | 92 to 107 (100) |
| Arrivals that wait for a gate | 53 to 67 (63) | 106 to 110 (107) |
| Minutes that they wait | 336 to 432 (397) | 1,216 to 1,262 (1,236) |
| Of them, arrivals of wide-body aircraft | 1 | 2 to 3 |
| Arrivals sent to a remote stand | None | 1 |
| Legs that wait for a crew from another aircraft | 471 to 477 | 507 to 512 |
| Departures de-iced | None | 1,338 to 1,346 (1,343) |
| Minutes of de-icing | None | 78,082 to 79,766 (79,028) |
| Cost of the de-icing | None | $6,797,500 to $6,842,500 |

The snow adds 14 to 19 cancelled flights on a day, and that count does
not grow: the 5 days have 14, 19, 19, 15 and 18 more than before. The
mean delay of a departure is 17.9 to 18.1 minutes, where it was 16.5 to
16.7. Departures are de-iced at 31 of the 40 airports. In the 5 days the
airports with the most minutes of de-icing are
Frankfurt with 79,280 for 767 departures, Duesseldorf with 69,087 for
877, Hamburg with 55,329 for 504, Paris Charles de Gaulle with 47,904
for 635 and Amsterdam with 30,574 for 486. No departure is de-iced a
second time, and no carrier holds one: the autopilot does not set the
policy. The plan gave up on no line. The airports began again 15 times
in the 5 days, where they began again 8 times before, and did not give
up. On each day the airports worked again when the day ends change no
flight. 14 days of a date with snow were not flown.

**The time with the climate and the sizes.** 3 runs of each plan in turn
on the whole sky, on the same machine with a heavy load (26 December
2026). The day with no weather is built in 5.0 to 5.5 s before and in 4.4
to 4.5 s now, and its airports worked again take 0.55 to 0.60 s before
and 0.50 to 0.54 s now. The day as drawn on 26 November now has de-icing
at 8 airports. It is built in 4.6 to 4.9 s before and in 5.9 to 6.1 s
now, and its airports worked again take 0.48 to 0.53 s before and 0.56
to 0.70 s now.

**The pads on a day of snow.** The pads of an airport take half of the
normal rate of its runway, and the snow of a drawn system lasts 3 to 6
hours. At a hub, the departures of those hours are more than the pads
take, and the queue for the pads grows until the snow ends. On 22
January a departure that is de-iced keeps its gate 60 minutes for it as
a mean, and the arrivals behind it wait for gates. The rate of the pads
is the world's number. Until 26 December 2026 it decided a day only when
somebody added snow. It now decides the delays of 105 days of 2027, and
no measurement of an airport was read to hold it against.

**The gates by size.** The schedule gives 39,078 gates to 13,361 pairs of
a carrier and an airport. Before a gate had a size it gave 38,598: a
carrier with aircraft of both sizes at an airport has a margin for each.
2,315 of the gates are wide-body gates, at 1,081 pairs. On the day with
no weather 54 arrivals wait 427 minutes for a gate, where 64 waited 518.
No arrival of a wide-body aircraft waits on that day.

**The recorded day, the climate and the sizes.** The day of 26 November
2025 is as it was: 22,825 flights fly and 64 are cancelled, 81.01 per
cent leave and 78.57 per cent land within 15 minutes, and the mean delays
are 15.15 minutes out and 16.81 in. No arrival waits for a gate, no
departure is de-iced, and the airports worked again change no flight.
The plan draws no system for a recorded day, and the record's delays have
the de-icing of that day. The record gives 5,361 gates to 1,533 pairs,
where it gave 5,350, and 63 of them are wide-body gates at 20 pairs.

With snow added over Chicago O'Hare from 1400 to 1800, the recorded day
is the day that it was with that snow before: 264 departures are de-iced
in 17,159 minutes, 27 arrivals wait 280 minutes for a gate, and 79.60 per
cent leave and 77.67 per cent land within 15 minutes. The de-icing now
has a cost, $992,500.

### What is not built at the airports

- **Terminals.** An airport of the world has a code, a name, a city, a
  country, a place and a clock (`world.Airport`). It has no terminal,
  and the data that the compiler reads has none. A carrier's gates at an
  airport are 1 group, and a connection has no walk from one terminal to
  another.
- **A tow that the autopilot chooses.** The autopilot's desk tows no
  aircraft for an arrival. A seat does, and names the aircraft: see
  [the gates](#the-gates). A tug that is ordered is not taken back, and
  the aircraft does not come back to a gate before its leg.
- **A lever for the tow and for the stand.** A seat chooses for an
  arrival when it is asked, 60 minutes or less before the arrival asks
  for a gate. No lever makes the choice sooner, or for an arrival that
  would wait 15 minutes or less.
- **A choice for an arrival that waits.** The seat answers before the
  arrival asks for a gate. An arrival that waits keeps its wait, and no
  seat sends it to a remote stand in the middle of its wait.
- **A gate of another carrier.** 2 carriers share no gate, and an
  airport has no gates of its own to give.
- **Frost.** De-icing is in force under a weather system only. A clear
  cold morning has none.
- **The kind of the fluid.** A carrier does not choose between a fluid of
  type I and one of type IV. The world has 1 holdover time and 1 price.
- **The height of an airport.** The temperature of an airport is that of
  its station, with no correction for a difference in height.

## Flow management in the United States

The Network Manager regulates an airport of Europe with slots. The
United States manages its traffic in another way. Until 25 December 2026
an airport of the United States had a regulation of the European kind,
and only a slot that was given back went the American way.

The plan now has a command centre, as the FAA has the Air Traffic Control
System Command Center (ATCSCC). A flight to an airport of the United
States is the command centre's. Each other flight is the Network
Manager's, as before. One flight is therefore held by one system. A
flight from Frankfurt to Chicago is outside the scope of a program at
Chicago. A flight from Chicago to Frankfurt has the regulation of
Frankfurt, and no initiative of the command centre takes it.

Each initiative is a regulation of the plan with a kind
(`internal/dayplan/flow.go`). A flight that an initiative holds has its
wait, its cause and its time as a flight with a slot has them. Canada
keeps the rule that it had: a regulation with the Network Manager's
slots, where a slot that is given back stays with its carrier.

### The called rate

The airport arrival rate is the number of arrivals that an airport
accepts in any 60 consecutive minutes under the conditions that it has
([FAA Order JO 7210.3, paragraph 10-7-3](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap10_section_7.html)).
The order has a rate for each runway configuration in each of 4 weather
conditions, from the speed at the runway threshold and the spacing on
final approach. The world has no runway configurations.

The command centre of the world calls the normal rate of the airport
multiplied by the fraction that the weather system leaves. The normal
rate is the busiest hour of the schedule, as before. The called rate is
a whole number, rounded down, as the order rounds a capacity down. That
formula is the world's rule. A person or a model that adds a program can
call another rate (`called`).

### The ground delay program

The command centre looks at the arrivals that are due in the weather.
When the arrivals of any 60 consecutive minutes are more than the called
rate, it issues a ground delay program
([paragraph 18-10](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap18_section_10.html)).
When they are not, it issues nothing, and no flight waits.

- **The slots.** The program has a slot each 60/rate minutes from the
  start of the weather. After the weather it has the normal rate. An
  advisory of the FAA has a rate for each hour in the same way: one that
  was read has `20/20/20/20/20/20/20/24/30/30/60/60`.
- **Ration by schedule.** The flights take the slots in the order of
  their scheduled arrivals. Each takes the first free slot at or after
  its own time. A teaching page of the Hong Kong Polytechnic University
  describes that rule and says that it is a teaching model
  (<https://www.polyu.edu.hk/aae/AAEVirtualLab/modules/ground-delay-programmes/ration-by-schedule.html>).
- **The end.** The program ends with the first flight after the weather
  that does not wait. The flights before it wait behind the flights that
  the weather held. That the program ends there is the world's rule.
- **The time of a flight.** A flight's expect departure clearance time
  (EDCT) is its slot less its time en route (paragraph 18-10-2). The plan
  has the EDCT as the time off the runway (`edct`), and the slot as the
  controlled time of arrival (`cta`). A flight is to leave no earlier
  than 5 minutes before its EDCT and no later than 5 minutes after it
  ([FAA Order JO 7110.65, paragraph 4-3-4](https://www.faa.gov/air_traffic/publications/atpubs/atc_html/chap4_section_3.html)).
  A flight of the world leaves at its minute, so the plan has no flight
  outside those 10 minutes.
- **The longest wait.** A flight waits 180 minutes at the most, as under
  a regulation. That limit is the world's number.

A hub that the weather leaves half of 6 arrivals an hour from 1400 to
1600 has 3 slots an hour to 1600 and 6 after it. 12 flights are due from
1400 to 1550, 1 each 10 minutes, and then 1 each 20 minutes.

| Due | 1400 | 1410 | 1420 | 1430 | 1440 | 1450 | 1500 | 1510 | 1550 | 1600 | 1620 | 1740 | 1800 |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Slot | 1400 | 1420 | 1440 | 1500 | 1520 | 1540 | 1600 | 1610 | 1650 | 1700 | 1710 | 1750 | 1800 |
| Wait, minutes | 0 | 10 | 20 | 30 | 40 | 50 | 60 | 60 | 60 | 60 | 50 | 10 | 0 |

17 flights wait 720 minutes, and the program runs from 1400 to 1750.
Under the older rule the 12 flights of the weather waited 0 to 110
minutes, 660 in all, and the flights after 1600 did not wait. The older
rule gave the weather's rate to the flights of the weather for as long
as they came, and gave the flights after them the airport at once.

### The scope

A program takes the departures of its scope. A flight from outside the
scope is not held, and gets no EDCT
(<https://nbaa.org/aircraft-operations/airspace/tfm/tools-used-for-traffic-flow-management/scope-of-traffic-management-initiatives-tmis/>).

- **All.** With no other word, a program takes all departures of the
  contiguous United States. 9 of the 12 ground delay programs that were
  read on the FAA's advisories database had that scope.
- **A distance.** A program takes the departures within a number of
  nautical miles of the airport (`distance_nm`). The plan measures the
  great circle.
- **Centres.** A program takes the departures of some air route traffic
  control centres (`centres`), such as `ZNY` and `ZDC`.
- **Airports of Canada.** A program takes the departures of the airports
  outside the contiguous United States that it names (`airports`).
- **Exempt airports.** A program does not take the departures of the
  airports that it leaves out (`exempt`).

A flight from outside the scope has its slot at its own time, and so has
a flight that has left. Those flights take their slots first, and the
flights of the scope take the slots that are left. That order is the
world's rule: no page that was read says it.

**The contiguous United States.** The world's airports have a country
and no state. The plan takes an airport of the United States to be in
the contiguous United States when it is north of 24 degrees, and between
125 and 66 degrees west. Alaska and the islands of the Pacific are west
of that, and Puerto Rico is south of it. A program at an airport of
Alaska or Hawaii therefore takes the departures of the contiguous United
States and of the airports that it names, and no flight within Alaska or
Hawaii.

**The centre of an airport.** The world has no map of the 20 centres.
The FAA publishes their boundaries as data files, and no file was
opened. The plan has a table of 44 airports whose centre a page names
(`internal/dayplan/centres.go`). The headers of advisories name 18 of
them (`MSP/ZMP`). Route advisories name 12, as the airports that they
leave out of a centre. The titles of advisories name 5. The other 9 are
the airports of the cities that 9 centres are named for
(<https://en.wikipedia.org/wiki/List_of_U.S._Air_Route_Traffic_Control_Centers>).
An airport that is not in the table is in the centre of the nearest
airport of the table. An airport near a boundary can therefore have the
wrong centre. The tiers of an advisory (`1stTier`, `2ndTier`) are not
built: the FAA's map of the tiers was not read.

### The ground stop

A ground stop holds the departures of its scope until it ends
([paragraph 18-13](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap18_section_13.html)).
The order says that a stop comes with little or no warning, and that it
overrides each other initiative.

- **When.** The command centre issues a stop when the weather begins
  less than 60 minutes after it is known. With more warning it issues the
  ground delay program alone. 60 minutes is the world's number.
- **How long.** The stop begins at once and lasts 75 minutes, or to the
  end of the weather when that is sooner. The 6 ground stops that were
  read ran for 69 to 90 minutes, 79 as a mean.
- **The scope.** The stop takes the departures that would land before it
  ends: those within 7 nautical miles for each of its minutes, 525 for a
  stop of 75 minutes. 7 miles are 1 minute of flight en route in the
  order (paragraph 18-8-7). That a stop has this scope is the world's
  rule.
- **After the stop.** The flights that the stop held leave from its end,
  1 for each slot of the normal rate. When the weather lasts longer than
  the stop, the command centre issues the ground delay program with it.
  A flight in both has the longer wait.

A stop that somebody adds at an airport of the United States (`kind
groundstop`) holds all departures of the contiguous United States, or
the scope that the event gives. A stop at another airport holds each
departure to it, as before.

### Substitution and compression

A slot belongs to the carrier of the flight that was given it.

- **Substitution.** A carrier exchanges the slots of 2 of its flights in
  1 program. The order permits users to exchange and substitute
  controlled times of arrival (paragraph 18-10-12). The flight that takes
  the earlier slot must be able to use it. It cannot be at the airport
  before its own time, and it needs 30 minutes of notice before its new
  time off the gate. The 30 minutes are the world's number.
- **A cancelled flight.** A carrier that cancels a flight keeps the slot.
  It names the flight that takes it (`moveup`). With no name, compression
  gives the slot to the carrier's next flight that can use it.
- **Compression.** A slot that its owner cannot use goes to the next
  flight of another carrier that can use it, and the owner gets the slot
  that flight leaves. The plan had compression before this work
  (`internal/dayplan/slots.go`).
- **An exchange that harms a flight.** The plan works the lines of the 2
  aircraft again with the new times. The flight that takes the later
  slot leaves later, and its crew can go out of its duty time. When the
  plan then cancels a flight that it did not cancel before, or has a
  reserve crew fly a flight, the exchange is taken back. The answer
  names the flight and the reason. A carrier that wants the slot at that
  price cancels a flight itself and names the flight that takes its
  slot. The airports are not worked for this trial: see "What flow
  management costs a day" below.

A slot is the 60/rate minutes from its time. A flight that is due in the
middle of a slot uses it at its own time, and waits no minute.

### The airspace flow program

An airspace flow program gives each flight that enters a flow
constrained area a slot at its entry, as a ground delay program does at
an airport
([paragraph 18-11](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap18_section_11.html)).

- **The airspace.** The airspace of the world is a circle: a centre and
  a radius in kilometres. It has no floor and no ceiling, which a flow
  constrained area of the FAA has.
- **The path.** The path of a flight is a straight line on a flat map
  about the centre of the circle. A flight enters the airspace where
  that line enters the circle, after that fraction of its block time.
  That geometry is the world's.
- **The rate.** The normal rate is the busiest hour of the entries that
  the schedule has. The called rate is that rate multiplied by the
  fraction that the weather leaves, or the rate that the event calls.
  The program has the normal rate after its last hour, and ends as a
  ground delay program ends.
- **Which flights.** The program takes the flights from the contiguous
  United States to the contiguous United States that enter the airspace.
  A flight that a ground delay program or a ground stop holds is not
  held again. It has a slot at the time at which it then enters. A page
  of the National Business Aviation Association says that a ground stop
  is before both programs and that the EDCT of a ground delay program
  overrides the EDCT of an airspace flow program
  (<https://nbaa.org/aircraft-operations/airspace/tfm/tools-used-for-traffic-flow-management/airspace-flow-program-afp/>).
  A ground delay program that is issued after the airspace flow program
  does not take the flight out of it: the flight then has the longer
  wait.
- **The route out.** A carrier can route a flight out of the program
  (paragraph 18-11). The flight flies around the circle, gives its slot
  back and has no wait. Compression then moves the carrier's next flight
  up.

### The required reroute

A required route takes flights around an airspace
([paragraph 18-20](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap18_section_20.html)).
The plan takes each flight from the contiguous United States to the
contiguous United States that is to leave in the time of the reroute and
whose path enters the circle. A reroute can be for the departures of
some airports or centres (`from`).

- **The route.** The route of a flight is the shortest path around the
  circle: the tangent from each end and the arc between the 2 tangent
  points. The flight flies its block time multiplied by the fraction
  that the path is longer, rounded up, and 1 minute at the least. It
  lands that much later (`route_min`).
- **A flight that begins or ends in the airspace** is not taken. No path
  goes around.
- **The refusal.** An operator has the right to refuse a route and can
  take a ground delay in its place (paragraph 18-20-2). The flight then
  waits at its gate until the reroute ends.

A path of 4 degrees of latitude through a circle of 1 degree about its
middle enters the circle after a quarter of its length. The path around
is 2 tangents of 1.732 degrees and an arc of 60 degrees, 1.047 degrees
long. That is 4.511 degrees, 12.78 per cent more than 4. A flight of 60
minutes flies 8 minutes more.

### Miles-in-trail

Miles-in-trail are the miles between 2 aircraft of 1 flow
([paragraph 18-7-4](https://www.faa.gov/air_traffic/publications/atpubs/foa_html/chap18_section_7.html)).
The order takes 7 miles as 1 minute of flight en route (paragraph
18-8-7). The flights of the flow to an airport therefore have slots
miles/7 minutes apart, in the order of their scheduled arrivals, and a
flight that waits for its slot waits at its gate. 20 miles are a slot
each 2.86 minutes.

The flow is the flights to the airport that are due in the time of the
restriction, from the scope or from the airports and centres that the
event names. A flight that a ground delay program holds can also wait
for miles-in-trail: the order says so in its section on ground delay
programs (18-10). The plan
gives it the longer wait of the 2, and does not add them. A
miles-in-trail slot that is given back goes to the next flight of the
flow, of any carrier.

### The advisories

The FAA's command centre publishes each initiative as an advisory in
text (<https://www.fly.faa.gov/adv/advAdvisoryForm>). jetway's `pkg/tfm`
reads and writes those texts, from 14 advisories of 23 December 2026 and
9 July 2026. The world's command centre writes each initiative with that
package and sends it over the aeronautical fixed network to each carrier
that has flights in it. A carrier's node hears it, and the flow desk
lists what the node heard (`heard`).

- **What the world writes as the FAA does.** The header, the element,
  the times, the program rate for each hour, the scope, the airports of
  Canada, the longest and the mean wait, and the impacting condition.
- **What is the world's own.** The delay assignment mode is `UDP`, as in
  each program that was read, and the world has no flights that file
  late. A ground stop names the centres of the departures that it holds,
  under the word `Manual`. The detail of the impacting condition is the
  world's word for a system that says rain or no kind. A reroute has
  `UPT` for its routes, with the airspace in its constrained area: the
  world has no fixes. The address `KCFCZDZX` of the command centre is the
  world's, and no page was read for it.
- **Miles-in-trail** has no advisory. The world writes the restriction as
  a row of the FAA's page of current restrictions has it: `SFO INYOE
  20MIT 0010-0700 ZOA:ZLC` (<https://www.fly.faa.gov/restrictions/>).
- **The EDCT of a flight** goes to its carrier with no message. The FAA
  gives carriers their times in the data exchange of its collaborative
  decision making programme. The documents of that exchange are files,
  and no public page has the form of its messages. The world files the
  time with the carrier's operations 2 hours before the flight leaves
  its gate, when a flight of Europe hears of its slot. A flight that is
  nearer to its gate than that when the program is issued hears at
  once.

### The flow desk

The department `slots` is a carrier's flow desk. `GET /carrier/<code>/flow`
has the carrier's flights in each initiative, and the page of the
operations centre shows them. Each flight has its time off the gate as
scheduled, its EDCT, its controlled time, its wait, the minutes that a
route adds, its seats and its bookings.

| Lever | What it does |
| --- | --- |
| `subs` (`flight`, `board`, `with`, `with_board`) | The 2 flights exchange their slots in the ground delay program or the airspace flow program that holds both. The lever says why it refuses an exchange: the flight that would take the earlier slot is there too late or has too little notice, or the plan would cancel a flight or call a reserve crew for the exchange. |
| `moveup` (`flight`, `board`, `with`, `with_board`) | The carrier cancels `flight`, as the `cancel` lever does, and `with` takes its slot. `with` must have a later slot in the same program and be able to use the earlier one. |
| `reroute` (`flight`, `board`, `choice`) | `around` flies the route around the airspace. `ground` waits at the gate: for a slot of an airspace flow program, or until a required reroute ends. |

A seat that runs the department is asked 2 times.

- **A time in a program.** 2 hours before a flight leaves its gate, the
  seat hears its EDCT. It takes the time, exchanges the slot with the
  slot of the flight that the desk's rule finds, or routes the flight
  out of an airspace flow program.
- **A required reroute.** 2 hours before a flight leaves its gate, the
  seat chooses the route or the wait on the ground, with the minutes of
  each.

A flight that is less than 2 hours from its gate when the initiative is
issued is asked about at once.

A question has the size of its minutes, and a seat is asked from 30
minutes unless it sets another size.

**What the desk does on autopilot.** The default of each question is the
desk's own rule, and the tape of the carrier has a line for each thing
that the desk does.

- It routes a flight out of an airspace flow program when the route adds
  fewer minutes than the flight waits for its slot. The flight then
  lands sooner.
- Else it takes the time of the flight, and makes no exchange.
- It flies a required reroute, unless the wait on the ground to the end
  of the reroute is shorter than the minutes that the route adds.

**The exchange that the rule finds.** For each flight the desk has a rule
that finds an exchange: the slot of the flight for the slot of another
flight of the carrier, where that saves the most seat-minutes of
waiting. A seat-minute is 1 minute of wait for 1 seat of the aircraft.
The exchange is in the question to a seat and in each row of the flow
desk, and it is not the default.

The rule reads the seats of the 2 flights. It does not read the
passengers that are booked, their connections or the night rules. An
exchange moves delay from one aircraft to another, and the legs that the
second aircraft flies after it are later too. The 2 flights then leave
at other times, and that moves the queues at the airports. On a
measured day the exchanges of the rule saved minutes of waiting and
cost cancelled flights: the figures are below. That is why the desk on
autopilot makes none. A seat or a model that reads its crews and its
connections can choose the exchanges that are worth it.

In the example of the ground delay program above, a carrier has 4
flights: A with 60 seats is due at 1430, B with 180 at 1440, C with 120
at 1450 and D with 250 at 1530. Their slots are at 1500, 1520, 1540 and
1630, and they wait 30, 40, 50 and 60 minutes: 30,000 seat-minutes. For
D the rule finds the exchange with C. D then waits 10 minutes in the
slot at 1540 and C waits 100 in the slot at 1630, which saves 6,500
seat-minutes. D cannot use the slot of A at 1500, which ends at 1520.
A seat that takes the exchange has it with the `subs` lever, or with
its answer to the question about D.

### Adding an initiative

Anyone can add an initiative to the day, as anyone can add weather
(`POST /noc/inject`, and the `inject` tool of `cmd/skyagent`).

```sh
curl -X POST localhost:8080/noc/inject -d '{"kind":"gdp","airport":"ORD","in":90,"duration":240,"called":40,"distance_nm":1200}'
curl -X POST localhost:8080/noc/inject -d '{"kind":"afp","name":"FCAJX7","lat":33.5,"lon":-78,"radius_km":250,"in":120,"duration":300,"factor":0.5}'
curl -X POST localhost:8080/noc/inject -d '{"kind":"reroute","lat":33.5,"lon":-78,"radius_km":250,"in":60,"duration":300,"from":["ZNY"]}'
curl -X POST localhost:8080/noc/inject -d '{"kind":"mit","airport":"SFO","miles":20,"in":30,"duration":240,"from":["ZLC"]}'
```

`from` names airports and centres by their codes. The command centre
issues nothing when the demand is not over the rate, or when no flight
is taken, and the answer says so. A recorded day takes
each of these events. The record is then the least that a flight is
late, as it is for weather that somebody adds.

### What flow management costs a day

`TestWhatFlowManagementCostsADayOnAWorld` (`internal/sim/flow_measure_test.go`)
measures 1 day of a world file, staffed from the rosters. It builds the
day, adds the event, and counts. A flight is held when flow management
makes it wait: a regulation of the Network Manager, an initiative of the
command centre, or the airspace's own delay in the record of a recorded
day. The figures "before" are of the commit before this work, on the
same day and by the same counts.

The desks in the figures are the flow desks of all carriers. On
autopilot a desk routes flights and makes no exchange. A desk "with each
exchange" also makes each exchange of slots that its rule finds, 2 hours
before each flight, as a seat that takes each. The measure works the
airports each 30 minutes of the day, as the world does.

**The compiled sky on 15 January 2027.** The day has 103,688 flights.
The world draws 4 weather systems on it, and 1 of them is over 9
airports of Florida from 1237.

| Day | Fly | Cancelled | Leave within 15 minutes | Land within 15 minutes | Flights held | Minutes held |
| --- | --- | --- | --- | --- | --- | --- |
| No weather, before and after | 102,935 | 753 | 76.51% | 77.82% | 0 | 0 |
| The day as drawn, before | 102,881 | 807 | 74.82% | 75.58% | 2,059 | 85,225 |
| The day as drawn, after | 102,884 | 804 | 74.64% | 75.42% | 2,289 | 102,223 |
| With each exchange (421) | 102,881 | 807 | 74.86% | 75.61% | 2,247 | 88,160 |
| A winter system over O'Hare, before | 102,852 | 836 | 74.54% | 75.30% | 2,250 | 109,568 |
| A winter system over O'Hare, after | 102,845 | 843 | 74.32% | 75.10% | 2,538 | 136,287 |
| With each exchange (594) | 102,844 | 844 | 74.58% | 75.32% | 2,489 | 107,708 |
| The same system with 30 minutes of warning, before | 102,854 | 834 | 74.60% | 75.34% | 2,178 | 103,457 |
| The same system with 30 minutes of warning, after | 102,846 | 842 | 74.35% | 75.12% | 2,499 | 133,313 |
| With each exchange (464) | 102,846 | 842 | 74.55% | 75.27% | 2,463 | 109,074 |
| A line of storms, as an airspace flow program | 102,880 | 808 | 74.45% | 75.22% | 2,683 | 141,428 |
| With the desks on autopilot (170 flights routed out) | 102,884 | 804 | 74.62% | 75.38% | 2,426 | 104,309 |
| With each exchange (455) | 102,880 | 808 | 74.83% | 75.57% | 2,391 | 90,251 |
| The same line, as a required reroute | 102,884 | 804 | 74.64% | 75.40% | 2,289 | 102,223 |

The winter system is over Chicago O'Hare from 1400 to 2000 and leaves
0.4 of its 47 arrivals an hour: the command centre calls 18. The line of
storms is a circle of 250 km off the coast of the Carolinas, on the
paths from New York to Florida, from 1600 to 2100, with half of the 98
entries an hour. The older code had no initiative for an airspace: its
day with the line of storms is the day as drawn.

- **The day as drawn.** The command centre issues 9 ground delay
  programs in Florida, for 856 flights and 67,167 minutes. The day has
  230 flights and 16,998 minutes more held than with the older code. A
  program has the flights after the weather wait behind the flights that
  the weather held, and the older regulation gave them the airport at
  once.
- **A program at O'Hare costs 34,064 minutes and 39 cancelled flights.**
  The program holds 268 flights for 36,830 minutes, 180 at the most, and
  runs to 0140: for 5 hours and 40 minutes after the weather the
  arrivals wait behind the flights that the weather held. The day has
  843 cancelled flights where the day as drawn has 804. The older
  regulation held 201 flights for 25,909 minutes, and cancelled 29
  flights.
- **With 30 minutes of warning** the command centre stops the 9
  departures of the next 75 minutes that are within 525 nautical miles,
  and the program then holds 226 flights for 33,456 minutes.
- **An airspace flow program costs 39,205 minutes and 4 cancelled
  flights** as it is issued: 408 flights wait 40,838 minutes for a slot
  at the airspace. The desks on autopilot route 170 of them around the
  airspace, where the route is shorter than the wait. Those flights fly
  702 minutes more, the flights behind them move up, and the day then
  has 2,086 minutes more of waiting than the day as drawn, and no
  cancelled flight more.
- **A required reroute costs 1,684 minutes of flying** for 350 flights,
  4.8 minutes each, and no cancelled flight. The desks hold 2 flights on
  the ground in place of the route.
- **The exchanges of the rule get back 14,063 to 28,579 minutes of
  waiting on a day.** The plan made 421 to 594 exchanges and refused 10
  to 19. The seat-minutes of waiting fell by 3.3 to 6.2 million, and the
  minutes of delay at the gate of arrival by 15,925 to 27,390. The days
  then had 0 to 3 cancelled flights more.

**The recorded day, 26 November 2025.** The day has 22,889 flights, and
its record has 64 cancelled flights.

| Day | Fly | Cancelled | Leave within 15 minutes | Land within 15 minutes | Flights held | Minutes held |
| --- | --- | --- | --- | --- | --- | --- |
| No event, before and after | 22,825 | 64 | 81.01% | 78.57% | 2,260 | 107,070 |
| A winter system over O'Hare, before | 22,798 | 91 | 78.54% | 76.97% | 2,447 | 135,427 |
| A winter system over O'Hare, after | 22,798 | 91 | 78.46% | 76.91% | 2,477 | 130,336 |
| With each exchange (196) | 22,795 | 94 | 78.67% | 77.03% | 2,449 | 126,905 |
| The same system with 30 minutes of warning, before | 22,797 | 92 | 78.89% | 77.27% | 2,357 | 131,108 |
| The same system with 30 minutes of warning, after | 22,796 | 93 | 78.78% | 77.18% | 2,390 | 128,676 |
| With each exchange (195) | 22,780 | 109 | 79.08% | 77.30% | 2,362 | 123,372 |
| A line of storms, as an airspace flow program | 22,825 | 64 | 77.29% | 75.03% | 3,049 | 178,604 |
| With the desks on autopilot (214 flights routed out) | 22,824 | 65 | 80.92% | 78.42% | 2,539 | 107,892 |
| The same line, as a required reroute | 22,824 | 65 | 81.02% | 78.50% | 2,259 | 107,015 |

- **With no event the recorded day is as it was**: 22,825 flights fly,
  and 81.01 per cent leave and 78.57 per cent land within 15 minutes.
  The command centre issues nothing on a recorded day until somebody
  adds an event.
- **A program at O'Hare** has 40 of the 101 arrivals an hour. It holds
  641 flights for 43,971 minutes, 129 at the most, to 2359. The older
  regulation held 390 flights for 40,827 minutes. Both days cancel 27
  flights more than the record.
- **An airspace flow program** holds 912 flights for 77,304 minutes. The
  desks on autopilot route 214 flights out, which fly 950 minutes more,
  and the day is then 822 minutes of waiting from the record, with 1
  cancelled flight more.
- **A required reroute** has 384 flights fly 1,891 minutes more, and
  costs 1 cancelled flight.
- **The exchanges of the rule cost flights on this day.** With the
  weather known when the day begins, 196 exchanges got back 3,431
  minutes of waiting and cost 3 cancelled flights. With 30 minutes of
  warning, 195 exchanges got back 5,304 minutes and cost 16 cancelled
  flights. The plan refused 29 and 23 exchanges for the crews of the 2
  flights. The flights that were cancelled were of other lines: the 2
  flights of an exchange leave at other times, the queues for the pads,
  the runways and the gates move, and a crew at its limit at another
  airport is then too late. A recorded day holds a crew to its limits
  when a change makes its duty later than the record has it, and the
  record of this day has many crews near their limits.

The rule cannot tell the 2 kinds of day apart: it counts seats. The
desk on autopilot therefore makes no exchange, and the exchange is a
seat's to make.

**The 14 days.** The probe of the earlier work flies 14 days of the
compiled sky on 1 date, with the crew desks and the aircraft desks of
all carriers. It was flown on 25 December 2026 (UTC) for 24 January
2027, with the code before this work and with the new code, each alone.
On that date the world draws its weather over Chongqing and over the
airports from Amsterdam to Frankfurt, and none over the United States.
The 22 regulations of each day are the Network Manager's, and the
command centre issues nothing.

| The 14 days | Before | After |
| --- | --- | --- |
| Cancelled flights at the end of a day | 421 to 549, mean 478.1 | 421 to 549, mean 478.1 |
| Flights held | 1,138 to 1,146 | 1,138 to 1,146 |
| Minutes held | 40,881 to 41,218, mean 41,044 | 40,881 to 41,218, mean 41,044 |
| Land within 15 minutes | 76.63% to 76.72% | 76.63% to 76.72% |
| The plan gave up on a line | 0 times | 0 times |
| A second pass of the airports at the end of a day | changed 0 flights | changed 0 flights |

Each of the 14 days has the same counts with the new code as before.
The days are stationary: the first 7 have 476.7 cancelled flights as a
mean and the last 7 have 479.6. The flow desks have no flight to be
asked about on these days. A day with programs is the day of 15 January
above.

A second pair of probes asked the flow desks each 30 minutes and worked
the airports after them, as the world does. Those 14 days have 421 to
554 cancelled flights, 474.5 as a mean: the airports are worked at
other minutes, and nothing else is different. They are the same with
the desks on autopilot and with desks that make each exchange.

### What is not built

- The messages by which a carrier substitutes its flights, and the data
  exchange that gives a carrier its EDCT. Their forms are in files of
  the FAA's collaborative decision making programme.
- The tiers of a scope, and a map of the centres.
- Rates by runway configuration, and the 4 weather conditions of the
  order. A weather system has 1 fraction.
- A flow constrained area of another form than a circle, or with a
  floor and a ceiling, and the routes of a reroute as fixes and airways.
- Flights that file late (pop-ups), the reserve slots that the unified
  delay program keeps for them, and the delay assignment table.
- Slot credit substitution and adaptive compression, which
  [research/slots-airports.md](research/slots-airports.md) describes
  from earlier reading. A slot that is given back is filled at once, by
  the compression of that file.
- A proposed program, a revision of a program, and a cancellation of a
  program before its end. The package `pkg/tfm` reads and writes those
  advisories, and the world issues none.
- A collaborative trajectory options program.
- A ground stop that is extended, and a release of 1 flight from a stop.
- An initiative for a flight that leaves the United States. Such a
  flight has the regulation of its destination, and crosses each
  airspace of the United States with no wait.
- A projection of the operations centre with an airspace flow program, a
  reroute or miles-in-trail. `cmd/skynoc` has no flag for them.
- A program that takes a flight within Alaska or within Hawaii.
- A rule for the desk on autopilot that makes exchanges and costs no
  flight. The rule that there is counts seats, and looks at 1 flight
  when that flight hears its time.
- A trial of an exchange with the airports worked. The plan cannot take
  such a trial back: the airports do not come back to the state that
  they had.
- More fuel for a route. The scorecard counts the minutes of a route as
  minutes of delay.

## Dispatch

Each flight has a dispatch release before it leaves. The dispatch desk
gives the release 60 minutes before the flight's time, when operations
file the flight plan. The release has 4 parts.

- The minutes of the route in the air. A route around an airspace adds
  its minutes (see "The required reroute").
- The alternate, and whether the rules require one with the day's weather
  at the destination.
- Each part of the fuel: taxi, trip, contingency, alternate, final
  reserve, the carrier's extra fuel, and fuel for the next leg.
- The weights of the flight against the limits of the aircraft.

`internal/sim/dispatch.go` is the desk. `internal/dispatch` has the
world's figures of each aircraft type. jetway's `pkg/dispatch` has the
arithmetic, and it has no aircraft data. The flight plan that operations
file names the alternate in field 16 and the endurance in item 19. The
loadsheet has the fuel of the release.

### The rules for the fuel

| Rules | The flights | What a flight carries |
| --- | --- | --- |
| 14 CFR 121.639 | A carrier of the United States, between 2 airports of the 48 contiguous states | The fuel to the destination, then to the most distant alternate where one is required, then for 45 minutes at normal cruising fuel consumption |
| 14 CFR 121.645(b) | The other flights of a carrier of the United States, with a jet | The fuel to the destination, then for 10 % of the time of that flight, then to the alternate if one is required, then for 30 minutes at holding speed at 1,500 ft |
| 14 CFR 121.641 | The same flights with a turboprop | The fuel to the destination, then to the alternate, then for 30 minutes and 15 % of the time to those 2 airports, or for 90 minutes when that is less |
| CAT.OP.MPA.181 | Each other carrier | Taxi fuel, trip fuel, contingency fuel, alternate fuel, and a final reserve of 30 minutes at holding speed at 1,500 ft. The contingency is 5 % of the trip fuel, or 5 minutes at holding speed when that is more. A flight with no alternate carries 15 minutes at holding speed in its place |

The text of 14 CFR was read at `law.cornell.edu/cfr/text/14/` on 26
December 2026, with section 110.2 for which flights are domestic and
which are flag operations. The European scheme is points
CAT.OP.MPA.181(c) and AMC1 CAT.OP.MPA.181 of Regulation (EU) No 965/2012.
They were read on the copy of that regulation in the regulatory library
of the Civil Aviation Authority of the United Kingdom
(`regulatorylibrary.caa.co.uk/965-2012/`). The page of the regulation at
eur-lex.europa.eu came back empty, and EASA's page of its rules gave a
list of contents and no text.

The world's own choices are these. A carrier of the United States is a
carrier that the world file has with that country, or whose hub is an
airport of that country: the compiled world has Alaska Airlines with
the country ALASKA. A carrier that is not of the United States plans
under the European scheme: the rules of the other states were not
read. Section 121.645 gives no burn for the 10 % of the time,
and the world uses the cruise burn. The variations of the European
scheme, such as a contingency of 3 % with an en-route alternate, are not
built.

### When the rules require an alternate

| Rules | No alternate is required when |
| --- | --- |
| 14 CFR 121.619, for 121.639 | For 1 hour before and 1 hour after the time of arrival, the ceiling is at least 2,000 ft and the visibility at least 3 miles |
| 14 CFR 121.621, for 121.645 and 121.641 | The flight is not more than 6 hours. For the same 2 hours, the ceiling is at least 1,500 ft above the lowest approach minimum, or 2,000 ft when that is more. The visibility is at least 3 miles, or 2 miles more than the lowest minimum when that is more |
| CAT.OP.MPA.180(b), for CAT.OP.MPA.181 | The flight is not more than 6 hours, the destination has 2 separate runways, and for the same 2 hours the ceiling is at least 2,000 ft and the visibility at least 5 km |

The European rule was read as point CAT.OP.MPA.180(b) on the library's
page of the regulation as it stood before 30 October 2025. Section
121.619 also asks for a second alternate in marginal weather. It does
not say what marginal is, and the world has 1 alternate for each flight.

A flight carries the fuel to its alternate when the rules require one.
A release names an alternate in both cases. Under the European rule
most flights require one, because few airports of the world have 250
departures a day (see the next part).

### The weather that the rules read

The world has no ceiling and no visibility. A weather system has a
factor, which is the share of an airport's arrival rate that it leaves.
The world reads a ceiling and a visibility from that factor, and each
number of this reading is the world's own
(`internal/dayplan/alternate.go`).

| The weather | Ceiling | Visibility |
| --- | --- | --- |
| No weather system | none | 9,999 m |
| A system with the factor f | 2,000 ft x f | 8,000 m x f |
| An airport that is closed | 0 ft | 0 m |

A system of the world's own day has a factor of 0.50 to 0.75. Its
ceiling is 1,000 to 1,500 ft, which is under the 2,000 ft of each rule:
a flight that lands under a system has a required alternate. A system
with a factor under 0.10 has a ceiling under 200 ft or a visibility
under 800 m. The world takes 200 ft as the limit of a landing, and the
airports under such a system take no landing while it lasts.

The world has no runway data. An airport with 250 departures a day or
more has 2 separate runways for the European rule. Each airport has an
approach with a minimum of 200 ft and 800 m for section 121.621.

### The alternate

The alternate of a flight is the nearest airport to its destination, by
the great circle, that passes each of these at the minute of the
landing.

- The schedule has departures from it.
- It is suitable for the type. The schedule has a flight there of an
  aircraft of the same body or of a larger one: a turboprop, a regional
  jet, a narrow-body or a wide-body.
- No night rule closes it to a landing.
- It is not closed, and its weather is not under the limits.
- No weather system is over it. 14 CFR 121.625 asks for weather at an
  alternate at or above minima that are in a carrier's operations
  specifications. The world has no such minima.

### The figures of an aircraft

The burn is from the table that the scorecard has used since the world
had an economy ([business.md](business.md#fuel)). The world reads the
table in this way.

| Figure | Where it is from |
| --- | --- |
| The cruise burn for 1 hour | The table's burn for 1 km, times the speed of the type |
| The speed: 829 km/h for the Airbus A320 and A321, 510 km/h for the ATR 72 | The specification tables of Wikipedia's pages for the types |
| The speed: 903 km/h for the Boeing 787-9, 892 km/h for the 777-300ER | The world's own. Those pages give no cruise speed |
| The taxi burn for 1 minute | 40 % of the fuel of the table's landing and take-off cycle, over its 26 minutes of taxi. The 40 % is the world's own |
| The burn of a hold | 85 % of the cruise burn. The world's own |
| The fuel that the tanks hold: 5,000 kg, 21,846 kg, 24,119 kg, 101,522 kg and 145,538 kg | The same pages, for the ATR 72, the A320 (27,200 litres), the A321 (30,030 litres), the 787-9 and the 777-300ER |
| The weights of the aircraft and their limits | The fleet data of load control, which is jetway's representative data for 5 types |
| A passenger: 84 kg, and 16 kg of checked bags | The 84 kg is load control's standard weight. The 16 kg is the world's own |
| The wind | None. The time of a route is its distance at the speed of the type |

A flight with 26 minutes of taxi and no fuel to carry burns what the
scorecard gave it before 26 December 2026.

### The fuel to carry fuel

A heavier aircraft burns more. The world's rule is that the cruise burn
is in proportion to the weight. 1 kg more at the landing costs, for
each hour of the flight, the cruise burn of 1 hour divided by the
maximum landing weight. That is 3.3 % for the ATR 72, 3.5 % for the
A320, 3.8 % for the A321, 2.7 % for the 787-9 and 3.3 % for the
777-300ER. The rule and its numbers are the world's own: no page that
was opened gives a number for it.

The world takes the table's burn as the burn of a flight that lands
with its contingency and its final reserve. The fuel to an alternate,
the carrier's extra fuel and the fuel for the next leg are more weight,
and each kilogram costs fuel at that rate.

### What a carrier sets

A carrier sets 2 things, each with a lever of operations control.

| Lever | What it sets | Default |
| --- | --- | --- |
| `extrafuel` (`minutes`) | The minutes of holding fuel that each flight carries over its rules, from 0 to 120 | 0 |
| `tanker` (`policy` `on` or `off`) | Whether a flight carries the fuel of the next leg of its aircraft | `on` |

With `tanker` on, a flight carries the fuel that the next leg of its
aircraft burns when that saves money. After a swap of the plan, that leg
is a leg of another line. Until 27 December 2026 the desk took the next
leg of the line. The fuel must be cheaper where the
flight leaves by more than the fuel that carries it. The desk loads it
in the room that the weight limits and the tanks leave, less 3 kg for
the rounding of the parts. Each kilogram for the next leg is more than 1
kg at the take-off: the fuel that carries it, the contingency of that
fuel, and the fuel that carries the contingency. Until 27 December 2026
the desk left the last part out. On a leg of 4 hours or more under the
European scheme it loaded 1 to 4 kg too many, and the release had the
flight over its tanks or its take-off weight by that much. A flight can
hold on that fuel too. The fuel prices
differ by region and by the size of the station
([business.md](business.md#fuel)).

`GET /carrier/<code>/dispatch?extra=20` and
`GET /carrier/<code>/dispatch?tanker=off` give the money of a policy
before the seat sets it. The answer has the fuel at the gates and the
fuel cost of all the day's flights under the policy in force and under
the policy that is tried, and the difference. A trial sets nothing. A
release that the desk has given does not change when the policy does.

The desk lists 200 releases at most. The flights that held in the air
are first. The flights that leave payload or are over a limit are
second. The other flights follow: those with an alternate that the rules
require, or with fuel for the next leg. Each group is in the order of
the flights' times.

### The scorecard's fuel line

The fuel line of a flight is the fuel that the flight takes at its gate,
at the price of that airport. That is the fuel that it burns, less the
fuel that the leg before carried for it, and the fuel that it carries
for the next leg. A flight burns its taxi out and in, its trip with the
minutes of its route and the fuel to carry fuel, a hold in the air, and
the flight to its alternate.

### A flight over a limit

A flight whose weight is over a limit with the fuel of its rules gives
up weight in this order.

1. The carrier's extra fuel.
2. Its cargo and its mail.
3. Checked bags. The hold does not load them, and they follow on the
   carrier's next flight as any bag that was not loaded does.

The release has the bags that are left as a weight. The desk takes the
bags of a passenger as 16 kg, and the station takes a bag as 20 kg: the
station leaves 1 bag for each 20 kg, or part of 20 kg, of that weight.
The bags that it leaves are the last tags of the flight in the order of
the tag numbers. The sortation system reports the hold without them. At
the door they are bags of passengers on board that the hold did not
report: the carrier sends the message of a bag without its passenger
(BUM) for each, with the next flight of the carrier to the same airport,
and the station there expects each bag 1 time. The loadsheet has the
fuel of the release, and its cargo is less by the cargo that is left.
It weighs the bags that the hold reported, and not the bags that are
left: the carrier's system tells departure control at the door that the
report of the hold is complete (`CloseOptions.HoldReported` of jetway's
`pkg/dcs`). When the report was lost on its way, the loadsheet weighs
each checked bag.

The desk leaves no passenger behind, and it lands no flight for fuel. A
flight that is still over a limit, or that needs more fuel than its
tanks hold, flies with the fuel of its plan. Its release says which
limit it is over, and the carrier's tape has the release.

On the 14 days of [the baseline](#the-baseline-of-14-days), with
passengers in 85 of 100 seats, 12 or 13 flights a day leave payload
behind: 58 to 63 tonnes of cargo and 37.4 to 37.6 tonnes of bags. 25 to
27 flights a day are still over a limit. 21 to 23 of them need more fuel
than their tanks hold, and 4 are over their take-off weight with no
cargo and no bag on board. 2 of them are flights of an Airbus A321 to an
island whose alternate is far: Nadi to Kiritimati, with Kona at 1,979
km, and Santiago to Easter Island, with Mangareva at 2,599 km. Each
other is a flight of a Boeing 777-300ER on a route of more than 12,500
km. The world's burn for the type, with the 5 % or the 10 % of the rules
and the fuel to an alternate, is more than the 145,538 kg of its tanks
on those routes. Before the cabins the same days had 39 to 42 flights
over a limit. On the first of those days 4 of the 42 were over their
tanks only by the fault of the fit of the fuel for the next leg (see
"What a carrier sets"), and 2 of the others were the 2 flights of an
A321. Before the cabins the compiled schedule had 7 such flights with
no fuel to an alternate, on routes of more than 13,400 km. That count
was not made again.

### A destination that takes no landing

An airport takes no landing in 3 cases.

| The case | How it starts | Its end |
| --- | --- | --- |
| A closure that is added to the day | The event `closure` of `POST /noc/inject` | The end of the event |
| Weather under the limits | A `weather` event with a factor under 0.10 | The end of the event |
| A person closes the airport | The globe's control for an airport, `POST /eye/chaos` | None, until a person opens the airport with the same control |

A flight in the air to such an airport does the same thing in each
case. It holds there on the fuel of its release: the fuel that it has
over its final reserve and the fuel to its alternate. When the airport
takes landings again within that time, the flight lands then. When it
does not, the flight holds for all of that time and flies to the
alternate of its release. A flight whose alternate takes no landing
either goes to the nearest airport that passes the rules of an
alternate. The flight lands later by the minutes of the hold and of the
flight to the alternate, and it burns the fuel of both. A flight that
the desk did not release has no fuel for a hold and no alternate: it
goes at once to the nearest such airport.

The carrier sends the diversion message (DIV) of the flight at the
minute at which the flight leaves its hold. The message names the
alternate and the time of the landing there, and the globe turns the
aircraft when the message reaches it. Until that minute the plan works
the landing out again each time that the times of the airport change.
When a person opens the airport, a flight that still holds, or that has
not come to the airport, lands there. The carrier's tape says so. A
flight that has left its hold lands at its alternate. A flight that
holds, and whose alternate a person closes, goes to another airport.

From there the flight is as a flight that a night rule sends to another
airport (see "The passengers of a flight that lands at another
airport"). Its aircraft and its crew are where it landed. Its passengers
go on by road or are flown on when their own airport takes landings
again, and the scorecard has the 2 costs. An airport that a person
closed has no time at which it opens. The world's own rule is that such
an airport opens at the midnight after the landing: the passengers who
are flown on are at their airport then, until a person opens it. The
operations centre counts the flight with the flights that a night rule
stops (`night`).

No seat is asked. The crew holds for as long as its fuel lets it. A
carrier changes that time with the `extrafuel` lever.

Until 27 December 2026 the globe's control turned each aircraft in the
air to the nearest airport of the world at once, with no hold. That
airport was not the alternate of the release, and the passengers had no
way on.

### The 14 days with the dispatch desk

Quote [the baseline of 14 days](#the-baseline-of-14-days) and not this
table, which was flown without the calendar and without the defects.

The probe of the earlier work flew 14 days of the compiled sky before
and after the dispatch desk, on 24 January 2027 with no calendar
(`world.json` of 26 December 2026). The probe has no bookings: each
flight has passengers in 85 of 100 of its seats. The fuel prices are
those of the first day.

| A day of the 14 | Before | After |
| --- | --- | --- |
| Flights that fly | 103,234 to 103,385 | 103,234 to 103,385 |
| Fuel by the distance of each flight | 775,489 to 777,648 t | 775,489 to 777,648 t |
| Fuel that the flights burn by their releases | none | 777,441 to 779,650 t |
| Of it, the fuel to carry fuel | none | 9,477 to 9,500 t |
| Fuel at the gates | none | 1,030,796 to 1,033,470 t |
| The fuel line of all the scorecards | $932.5 M to $935.1 M | $932.1 M to $934.8 M |
| Flights with an alternate that the rules require | none | 54,422 to 54,535 |
| Flights with fuel for the next leg | none | 10,818 to 10,861 |
| That fuel, and what it saves | none | 26,325 to 26,415 t, $1.164 M to $1.168 M |
| Flights that leave payload behind | none | 22 to 23 |
| Flights still over a limit | none | 39 to 42 |
| Flights that hold in the air, or go to an alternate | 0 | 0 |
| Flights cancelled at the end of the day | 303 to 454 | 303 to 454 |
| The time of a day | 269 to 1,285 s | 102 to 485 s |

On each day the flights burn 0.25 % more than their distances gave
them. The fuel to carry fuel is 1.2 % of the burn, and the taxi times
of the day are shorter than the 26 minutes of the table's cycle. The
fuel line is 0.03 % lower: the fuel for the next legs saves 0.12 % of
it. 53 % of the flights have an alternate that the rules require, and
most of them are flights under the European rule to an airport with 1
runway. The releases of a day of 103,000 flights take 0.6 to 0.9 s, and
3.4 s on the first day, which also finds the alternates of each
airport. The 2 runs were on a machine with other work, so the time of a
day is no measure of the desk.

The days are stationary before and after. The plan gave up on no line,
and a second pass of the airports at the end of each day changed no
flight. Each of the 14 days has the same count of flights and the same
fuel by distance in the 2 runs, to the tonne: the dispatch desk changes
no fate on a day with no closure.

The world's own days have no closure and no weather under the limits,
so no flight of the 14 days holds or goes to an alternate. A closure
was added to a plan of the same sky at 1330: Palma de Mallorca, from
1400 to 1600, with 83 flights in the air and due there in that time.

| The carriers' extra fuel | Hold and land at Palma | Go to an alternate | The fuel of the holds and the ways |
| --- | --- | --- | --- |
| 0 minutes | 0 | 83, which land 836 minutes later in all | 100 t |
| 20 minutes | 4, which hold 17 minutes in all | 79, 1,417 minutes | 119 t |
| 45 minutes | 17, 320 minutes | 66, 2,830 minutes | 168 t |

Each of the flights that goes to an alternate goes to Menorca, which
is the nearest airport. The world gives an alternate no count of the
aircraft that it can take.

A measured day of 4 carriers of the compiled world was sold and flown
1 time under the default policy
(`TestWhatTheDispatchDeskDoesToADayOnAWorld`, with `WHOLESKY_WORLD`).
The 2 other policies are the desk's own trials over the flights of that
day.

| A day of AS, A3, BA and JQ, 1,532 flights | Figure |
| --- | --- |
| The fuel line by the distance of each flight, as before | $26,864,623 |
| The fuel line of the releases | $27,177,798 |
| Fuel at the gates, and burned | 24,378 t, 18,727 t |
| Of the burn, the fuel to carry fuel | 380 t |
| Flights with an alternate that the rules require | 1,135. Alaska Airlines has 14 of 411, and each flight of the 3 others has one |
| Flights with fuel for the next leg | 274, with 639 t, which save $30,612 |
| The fuel line with `tanker` off | $27,208,315 |
| The fuel line with `extrafuel` at 20 minutes | $27,400,404, with 1,184 t more at the gates |
| Flights that leave payload behind | 17, with 7 t of cargo and 14 t of bags |
| Flights still over a limit | 4 |

The fuel line is 1.2 % over the line by distance on this day. The 3
carriers that plan under the European scheme carry fuel to an alternate
on each flight, and 2 of them fly long routes. The day was sold and
flown in 1 minute 56 seconds.

The day had the fuel of a world of seed 0, where the world file has
seed 1. Until 27 December 2026 the measure did not keep the seed of its
world, and the price of fuel after 17 November 2026 is drawn from the
seed ([business.md](business.md#what-the-brands-do-to-a-day)). The
measure keeps the seed now. The day was not flown again, so each dollar
figure of the table is at the dearer fuel.

### What the dispatch desk does not do

- It plans no route. The route of the flight plan is a speed, a level
  and DCT, as before.
- It has no wind and no weight of each passenger: the burn of a flight
  does not change with its payload. The burn follows the seats that the
  aircraft has, full or empty: a type with fewer seats than the
  reference table has burns less, by a tenth of the difference.
- It lands no flight for fuel, and it leaves no passenger behind.
- A flight that leaves after a closure is added to the day and before
  the closure begins, and lands in it, lands as planned. Only a flight
  that is in the air when the times of its airport change holds or goes
  to its alternate. A closure from the globe cancels each flight that
  has not left, so it has no such flight.
- A flight in the air does not go to its alternate for weather that is
  above the limits of a landing.
- An alternate takes each flight that goes to it. It has no count of
  the aircraft that it can take, and no wait for a gate.
- A flight that has left its hold for its alternate lands there, also
  when a person closes that airport after the flight left its hold.
- The plan of a day has no fate for a flight of the day before. An
  airport that a person closed and did not open is closed in the plan of
  the new day from its first minute, and it is the alternate of no
  flight. A flight of the day before that is in the air to it at
  midnight is let go at its time: nothing lands, and nothing is said of
  its passengers.
- A flight to an airport that a person closed, for which the schedule
  has no other airport, is let go at its time in the same way.
- The policy and the releases are not in the state file. A world that
  stops and starts again has the default policy.
- The release reads the weather that the plan has at the time of the
  release. The plan has each weather system of the day from the start
  of the day, so the forecast is never wrong.

## The baseline of 14 days

Each mechanism of this document has a table of 14 days, and each of
those tables was flown without the mechanisms that came after it. This
section has 14 days with all of them. It is the table to quote.

The tables of this section are of the world with the cabins, flown on 27
December 2026. An aircraft has the cabins of its type and of its
carrier's kind ([business.md](business.md#cabins)), and the sky is
compiled with them: 103,688 flights, 17,035,981 seats on a day of a
full schedule and 31,552 aircraft in the lines. The first day is 24 January 2027, a Sunday. The
desks are on autopilot. The probe has no bookings: each flight has
passengers in 85 of 100 of its seats, and the fuel prices are those of
the first day. Each dollar figure is of the costs as they were on 27
December 2026.

The plan of these days has what `skyd` gives its plan when it starts
with no flag (`Boot`, in `internal/sim/sim.go`).

| Mechanism | What turns it on | In the 4 older tables |
| --- | --- | --- |
| The rosters and the crews that change aircraft | `Options.Staff`. `skyd -no-crew` flies with no roster. | On in each |
| The least turn of each aircraft type | `Options.MinTurn`. `skyd` gives the turn of the type. A plan with none turns each aircraft in 30 minutes. | Off in each: 30 minutes |
| The days of the week | `Options.Calendar`, the date of the first day. `skyd -calendar=false` flies each flight on each day. | On in the table of the calendar |
| The checks, the spares and the heavy checks | No option | On in each |
| The deferred defects | On when `Options.NoDefects` is not set | On in the table of the defects |
| The snow of the climate | On when `Options.Climate` is not set: the mean temperatures of the airports | On in the table of the airports |
| The gates of 2 sizes | No option | On in the tables of the airports and of the dispatch desk |
| The dispatch desk | No option. The world gives each flight a release, and the release gives the plan the alternate and the fuel to hold. | On in the table of the dispatch desk |
| The cabins | No option. The compiler gives each flight the seats of its carrier's layout, and a world that starts fits them to an older file. | Off in each: 1 cabin of the seats of the type |

### What the seats of the cabins move

The seats of 62,974 of the 103,688 flights changed with the cabins, and
the sky has 17,035,981 seats on a day of a full schedule where it had
18,674,510. The tables of this section were flown first on the world
before the cabins, on the same day. The seats reach more than the
weights, and each count of those tables moved.

- **The schedule.** The compiler gives a rotation its time on the
  ground, and an aircraft its next leg, from the turn of the seats that
  the aircraft boards (`ScheduledTurn`, in `internal/world/compile.go`).
  The sky that is compiled with the cabins has the same flights on the
  same routes with the same types. 842 of them leave at another minute,
  and 10,134 have another aircraft. The lines have 31,552 aircraft where
  they had 31,561, and 1,209 aircraft are out of the lines where 1,210
  were: 429 spares in each, and 780 in a heavy check where 781 were.
- **The least turn.** The plan turns an aircraft in the least time of
  its type with its seats (`equipment.MinimumTurn`). The least turn of
  59,695 flights changed. An Airbus A320 with 150 seats turns in 36
  minutes where it turned in 40 with 180, and an A321 with 190 seats in
  41 where it turned in 45 with 220. A Boeing 777-300ER with 304 seats
  turns in 60 minutes where it turned in 64, and one with 420 seats in
  69. The A321 of an ultra-low-cost carrier has 230 seats, and turns in
  26 minutes where it turned in 25.
- **The cabin crew.** The minimum is 1 flight attendant for each 50
  seats, or part of 50. It changed for 55,092 flights: an A320 with 150
  seats has 3 where it had 4.
- **The fleet of the crews.** The roster took an aircraft of 230 seats
  or more for a wide-body, and the A321 with 230 seats had wide-body
  crews on 4,603 flights a day. That was a fault, and it is mended: see
  [the roster](#the-roster). The tables below have narrow-body crews on
  each A321.
- **The weights.** A cabin with fewer seats is lighter by a tenth of the
  difference, and the probe has passengers in 85 of 100 of the seats.
  The fuel, the payload that a flight leaves and the flights over a
  limit follow.

The size of a gate, and the time and the fluid of a de-icing, do not
change: no type goes over 100 or 250 seats, or under them.

The 14 days before the cabins and with them, each as a range of the
days, with the mean of a count in parentheses:

| A day of the 14 | Before the cabins | With the cabins |
| --- | --- | --- |
| Aircraft in the lines | 31,561 | 31,552 |
| Flights that fly on a day of a full schedule | 103,213 to 103,352 | 103,219 to 103,351 |
| Flights cancelled | 291 to 475 (388) | 323 to 469 (384) |
| Of them for crew | 153 to 260 (210) | 164 to 262 (207) |
| Of them with no aircraft | 136 to 219 (175) | 151 to 211 (175) |
| Aircraft out of place | 64 to 93 (79) | 64 to 93 (79) |
| Legs that wait for a late aircraft | 9,147 to 11,379 | 8,567 to 10,676 |
| Mean delay of a departure, in minutes | 16.1 to 17.3 | 15.7 to 16.9 |
| Defects found | 3,753 to 4,031 | 3,762 to 4,030 |
| Legs that a limit stops, in the 14 days | 571 | 605 |
| Arrivals that wait for a gate | 40 to 69 (57) | 35 to 68 (56) |
| Fuel burned on a day of a full schedule | 776,121 to 779,124 t | 769,639 to 771,908 t |
| Flights with fuel for the next leg, on such a day | 10,814 to 10,856 | 10,878 to 10,923 |
| Flights that leave payload | 22 or 23 | 12 or 13 |
| Flights over a limit | 39 to 42 | 25 to 27 |
| The fuel line on a day of a full schedule | $930.5 M to $934.2 M | $922.8 M to $925.5 M |

On the first day before the cabins, 4 of the 42 flights over a limit
were over their tanks only by a fault of the dispatch desk, which is
mended: see [what the mechanisms did wrong
together](#what-the-mechanisms-did-wrong-together).

2 runs of 2 days show which part does what.

The tree with the cabins flies the world file of 26 December, with the
seats that it had, as the tree before it did: each line of the probe's 2
days is the same. With the cabins fitted to that file, the schedule is
the same and the seats are not. That is what `skyd` does with a file
from before the layouts. The turns are shorter: 10,648 and 10,713 legs
wait for a late aircraft where 11,315 and 11,379 did, and the mean delay
of a departure is 16.7 and 16.9 minutes where it was 16.9 and 17.2. 345
and 329 flights are cancelled where 348 and 336 were, and 72 and 62
aircraft are out of place where 73 and 64 were. On the sky that is
compiled with the cabins, 10,624 and 10,676 legs wait for a late
aircraft, 351 and 337 flights are cancelled, and 76 and 66 aircraft are
out of place: the schedule makes that difference.

### The 14 days

Each figure is of 1 day, when the day ends.

| Day | Flights of the day | Flights that fly | Cancelled | For crew | With no aircraft | Of them for a limit of a defect | For a night rule | Aircraft out of place |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Sunday | 103,688 | 103,337 | 351 | 197 | 151 | 17 | 3 | 76 |
| Monday | 103,688 | 103,351 | 337 | 173 | 160 | 18 | 4 | 66 |
| Tuesday | 93,852 | 93,512 | 340 | 174 | 165 | 17 | 1 | 70 |
| Wednesday | 103,688 | 103,280 | 408 | 220 | 186 | 19 | 2 | 64 |
| Thursday | 103,688 | 103,229 | 459 | 262 | 196 | 27 | 1 | 77 |
| Friday | 103,688 | 103,236 | 452 | 243 | 206 | 18 | 3 | 80 |
| Saturday | 93,852 | 93,488 | 364 | 206 | 157 | 19 | 1 | 83 |
| Sunday | 103,688 | 103,348 | 340 | 181 | 158 | 20 | 1 | 85 |
| Monday | 103,688 | 103,310 | 378 | 193 | 183 | 16 | 2 | 84 |
| Tuesday | 93,852 | 93,529 | 323 | 164 | 158 | 18 | 1 | 77 |
| Wednesday | 103,688 | 103,319 | 369 | 188 | 179 | 21 | 2 | 76 |
| Thursday | 103,688 | 103,243 | 445 | 259 | 184 | 19 | 2 | 88 |
| Friday | 103,688 | 103,219 | 469 | 256 | 211 | 26 | 2 | 93 |
| Saturday | 93,852 | 93,516 | 336 | 179 | 155 | 14 | 2 | 82 |

The 10 days of a full schedule have 103,219 to 103,351 flights that fly,
and the Tuesdays and the Saturdays have 93,488 to 93,529. A day has 323
to 469 flights cancelled, 384 as a mean: 401 on a day of a full schedule
and 341 on a Tuesday or a Saturday. The crews cancel 207 a day as a
mean, and 175 have no aircraft. Of those, 14 to 27 a day are legs that a
limit of a defect stops. 9 in the 14 days are legs of an aircraft that
is over the interval of a defect. A night rule cancels 1 to 4 a day.

The table counts a leg that is cancelled for a limit when the day ends:
269 in the 14 days. The table of the defects below counts what the desk
decided 150 minutes before each leg, and the desk left 247 cancelled.
230 legs are in both counts. 37 legs flew at the time of the desk, and a
later change of the day cancelled them for a limit. 2 legs that the desk
gave another aircraft or work at the gate are cancelled for a limit
again. 17 legs that the desk left cancelled have another reason when the
day ends: 13 have no aircraft for another cause, and 4 are cancelled for
their crew. The 9 legs of an aircraft over an interval are in neither
count.

| Day | Defects found | Closed | Open when the day ends | Open after the night | Aircraft that stand with a defect | Legs that a limit stops | With another aircraft | Held, or fixed at the gate | Cancelled | Cost of the work |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Sunday | 3,996 | 3,091 | 2,198 | 726 | 0 | 41 | 24 | 4 | 13 | $11.7 M |
| Monday | 3,904 | 3,878 | 2,224 | 688 | 0 | 37 | 20 | 3 | 14 | $22.1 M |
| Tuesday | 3,762 | 3,819 | 2,167 | 659 | 79 | 34 | 12 | 4 | 18 | $22.7 M |
| Wednesday | 3,930 | 3,932 | 2,165 | 693 | 0 | 53 | 30 | 2 | 21 | $22.4 M |
| Thursday | 3,932 | 3,800 | 2,297 | 747 | 0 | 47 | 19 | 1 | 27 | $22.4 M |
| Friday | 3,974 | 4,047 | 2,224 | 702 | 0 | 48 | 30 | 1 | 17 | $23.0 M |
| Saturday | 3,857 | 3,893 | 2,188 | 656 | 66 | 47 | 27 | 1 | 19 | $24.5 M |
| Sunday | 3,938 | 3,907 | 2,219 | 725 | 0 | 49 | 29 | 4 | 16 | $22.0 M |
| Monday | 3,990 | 3,914 | 2,295 | 721 | 0 | 43 | 22 | 5 | 16 | $22.4 M |
| Tuesday | 3,781 | 3,890 | 2,186 | 641 | 95 | 39 | 16 | 6 | 17 | $22.1 M |
| Wednesday | 4,030 | 4,017 | 2,199 | 652 | 0 | 47 | 30 | 0 | 17 | $22.9 M |
| Thursday | 3,961 | 3,936 | 2,224 | 689 | 0 | 39 | 18 | 3 | 18 | $21.2 M |
| Friday | 3,984 | 3,966 | 2,242 | 670 | 0 | 44 | 22 | 0 | 22 | $22.3 M |
| Saturday | 3,799 | 3,871 | 2,170 | 669 | 80 | 37 | 22 | 3 | 12 | $22.8 M |

The aircraft find 3,762 to 4,030 defects a day. 2,165 to 2,297 are open
when a day ends. The night closes 1,472 to 1,574 of them, and 641 to 747
are open on the next morning. In the 14 days the desk decided about 605
legs that a limit stops: 428 for 1 pack, 112 for the auxiliary power
unit, 61 for the fuel pump and 4 for the automatic landing system. It
gave 321 another aircraft, held 2 for the weather, had the defect of 35
fixed at the gate, and cancelled 247. An aircraft was over an interval
at the end of a day 6 times. After the first day the work costs $21.2 M
to $24.5 M a day, $22.5 M as a mean. The first day has no work of a
night before, and costs $11.7 M.

On a Tuesday and a Saturday 1,050 aircraft have no leg. 66 to 95 of them
have a defect. 13 or 14 of those defects are open, and the stands of the
day close each of them but 1. The others were closed in the night
before, for $264,940 to $622,805.

| Day | Arrivals that wait for a gate | Minutes that they wait | Departures de-iced | Releases | Fuel burned | Flights with a required alternate | Flights with fuel for the next leg | Flights over a limit | The fuel line |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Sunday | 64 | 510 | 0 | 103,337 | 771,908 t | 54,503 | 10,912 | 27 | $925.5 M |
| Monday | 60 | 511 | 0 | 103,351 | 771,200 t | 54,518 | 10,923 | 27 | $924.6 M |
| Tuesday | 38 | 272 | 0 | 93,512 | 725,174 t | 49,721 | 9,838 | 27 | $869.3 M |
| Wednesday | 68 | 554 | 0 | 103,280 | 770,946 t | 54,480 | 10,906 | 26 | $924.3 M |
| Thursday | 63 | 493 | 0 | 103,229 | 770,071 t | 54,402 | 10,878 | 25 | $923.3 M |
| Friday | 67 | 543 | 0 | 103,236 | 770,219 t | 54,414 | 10,902 | 27 | $923.5 M |
| Saturday | 40 | 272 | 0 | 93,488 | 725,736 t | 49,670 | 9,837 | 26 | $869.9 M |
| Sunday | 67 | 508 | 0 | 103,348 | 770,847 t | 54,524 | 10,922 | 27 | $924.3 M |
| Monday | 63 | 497 | 0 | 103,310 | 771,118 t | 54,497 | 10,902 | 26 | $924.6 M |
| Tuesday | 35 | 248 | 0 | 93,529 | 724,532 t | 49,715 | 9,845 | 25 | $868.5 M |
| Wednesday | 61 | 488 | 0 | 103,319 | 770,926 t | 54,494 | 10,904 | 27 | $924.3 M |
| Thursday | 63 | 511 | 0 | 103,243 | 770,185 t | 54,441 | 10,900 | 27 | $923.4 M |
| Friday | 61 | 488 | 0 | 103,219 | 769,639 t | 54,421 | 10,896 | 26 | $922.8 M |
| Saturday | 37 | 263 | 0 | 93,516 | 725,395 t | 49,705 | 9,842 | 27 | $869.6 M |

On a day of a full schedule 60 to 68 arrivals wait for a gate, 488 to
554 minutes in all, and the longest waits 45 minutes. On a Tuesday or a
Saturday 35 to 40 wait, 248 to 272 minutes, and the longest waits 20.
Each is an arrival of a narrow-body aircraft. 2 to 4 narrow-body
aircraft a day have a wide-body gate, and no arrival goes to a remote
stand. No system of 24 January brings snow to an airport, and no
departure is de-iced.

Each flight that flies has a release. The flights of a full day burn
769,639 to 771,908 t, which is 0.25 % more than their distances give.
Those of a Tuesday or a Saturday burn 724,532 to 725,736 t. On a full
day 9,323 to 9,365 t of the burn carry fuel, and 54,402 to 54,524
flights have an alternate that the rules require. 10,878 to 10,923
flights carry fuel for the next leg, 26,717 to 26,812 t, which saves
$1.179 M to $1.183 M. 12 or 13 flights a day leave payload behind. 25 to
27 are still over a limit: 21 to 23 for the tanks and 4 for a weight.
The days have no closure and no weather under the limits, and no flight
holds in the air or goes to an alternate. The fuel line of all the
scorecards is $922.8 M to $925.5 M on a full day, and $868.5 M to $869.9
M on a Tuesday or a Saturday.

The figures do not grow from the first week to the second. The first 7
days have 387 flights cancelled a day as a mean, and the last 7 have
380. The 2 weeks have 2,209 and 2,219 open defects when a day ends, and
57 and 55 arrivals that wait for a gate. The burn of the 2 weeks differs
by 0.05 %. The first week has 74 aircraft out of place a day and the
second has 84. The first day begins with none and the sixth has 80. The
9 days from the sixth have 76 to 93, and the last has 82.

On each of the 14 days the airports worked again when the day ends
change no flight. The plan gave up on no line. The airports began again
34 times in the 14 days and did not give up. No defect that is open when
a day ends is missing on the next day, and no defect is closed 2 times.
A day took 143 to 1,625 s to compute, 374 s as a mean. The machine had
other heavy work, and the time is no measure of the plan.

### 5 days with snow

The date of the 14 days has no snow. 5 days were flown for 22 January
2027 in the same way, with each mechanism: a Friday to a Tuesday, each
with the snow of that date at 40 airports.

| Day | Flights that fly | Cancelled | Aircraft out of place | Departures de-iced | Minutes of de-icing | Cost of the de-icing | Arrivals that wait for a gate | Minutes that they wait | Legs that a limit stops | Fuel burned |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| Friday | 103,259 | 429 | 112 | 1,348 | 80,342 | $6,845,000 | 102 | 970 | 42 | 771,405 t |
| Saturday | 93,481 | 371 | 88 | 1,219 | 59,816 | $6,235,000 | 81 | 922 | 35 | 724,665 t |
| Sunday | 103,246 | 442 | 114 | 1,345 | 79,465 | $6,825,000 | 109 | 1,071 | 37 | 770,340 t |
| Monday | 103,227 | 461 | 115 | 1,343 | 79,561 | $6,825,000 | 106 | 1,093 | 50 | 770,452 t |
| Tuesday | 93,429 | 423 | 95 | 1,214 | 59,339 | $6,212,500 | 80 | 855 | 50 | 724,155 t |

1,343 to 1,348 departures are de-iced on a day of a full schedule, and
1,214 and 1,219 on the Tuesday and the Saturday, at 31 airports. The
de-icing costs $6.21 M to $6.85 M a day. No departure is de-iced a
second time, and no carrier holds one: the autopilot does not set the
policy. 80 to 109 arrivals wait for a gate, 855 to 1,093 minutes in all,
and the longest waits 58 to 60 minutes. 4 arrivals in the 5 days go to a
remote stand. The mean delay of a departure is 17.6 to 18.0 minutes on a
full day, where the 14 days have 16.6 to 16.9.

In the 5 days the airports with the most minutes of de-icing are
Frankfurt with 75,711 for 748 departures, Duesseldorf with 59,999 for
834, Hamburg with 51,961 for 501, Paris Charles de Gaulle with 40,612
for 599 and Amsterdam with 30,211 for 485. The desk decided about 214
legs that a limit stops, and 8 of them for 1 thrust reverser: the snow
of a drawn system stops a leg of an aircraft with that defect.

The plan gave up on no line. The airports began again 23 times in the 5
days and did not give up. On each day the airports worked again when the
day ends change no flight, no defect is missing on the next day, and
none is closed 2 times. A day took 140 to 590 s to compute. 14 days of a
date with snow were not flown.

### What each mechanism adds

The same days were flown again with 1 mechanism off at a time, on the
world with the cabins. The runs are shorter than 14 days: 4 days for the
calendar and for the defects, 3 days for the climate and for the turn,
and 2 for the dispatch desk. A day with the same options has the same
counts each time that it is flown, and each difference is of the
mechanism.

| | Days | Flights that fly | Cancelled | Aircraft out of place | Arrivals that wait for a gate | Fuel burned |
| --- | --- | --- | --- | --- | --- | --- |
| The baseline | Sunday to Wednesday | 103,337, 103,351, 93,512, 103,280 | 351, 337, 340, 408 | 76, 66, 70, 64 | 64, 60, 38, 68 | 771,908 t, 771,200 t, 725,174 t, 770,946 t |
| With no calendar | The same 4 | 103,337, 103,351, 103,345, 103,308 | 351, 337, 343, 380 | 76, 66, 76, 68 | 64, 60, 63, 63 | 771,908 t, 771,200 t, 770,950 t, 771,017 t |
| With no defects | The same 4 | 103,361, 103,373, 93,540, 103,314 | 327, 315, 312, 374 | 68, 57, 63, 53 | 64, 61, 38, 67 | 772,503 t, 771,997 t, 725,861 t, 771,554 t |
| With a turn of 30 minutes for each aircraft | Sunday to Tuesday | 103,340, 103,370, 93,526 | 348, 318, 326 | 74, 60, 67 | 76, 74, 51 | 771,922 t, 771,693 t, 725,545 t |
| The days with snow | Friday to Sunday | 103,259, 93,481, 103,246 | 429, 371, 442 | 112, 88, 114 | 102, 81, 109 | 771,405 t, 724,665 t, 770,340 t |
| With no climate | The same 3 | 103,277, 93,485, 103,277 | 411, 367, 411 | 108, 87, 107 | 69, 53, 67 | 771,615 t, 724,720 t, 770,733 t |

- **The calendar.** The Sunday and the Monday are the same days with it
  and without it: no flight is off before the first Tuesday. On the
  Tuesday 9,836 flights are off and 1,050 aircraft have no leg. 9,833
  fewer flights fly, and they burn 45,776 t less, which is 5.9 %. The
  fuel line is $55.1 M lower. 3 fewer flights are cancelled, 25 fewer
  arrivals wait for a gate, and 37 departures are held at the gate for a
  runway where 108 were. The aircraft find 159 fewer defects, because an
  aircraft that stands finds none. The day after has 28 more flights
  cancelled and 4 fewer aircraft out of place than it has with no
  calendar.
- **The defects.** 22 to 34 more flights are cancelled on a day, 27 as a
  mean. They are flights with no aircraft, and 17 to 19 of them are legs
  that a limit stops. 7 to 11 more aircraft are out of place, and the
  desk sends 20 to 31 more aircraft empty. The work costs $22.1 M to
  $22.7 M a day after the first day. The arrivals that wait for a gate
  differ by 1 at the most, and the mean delay of a departure by 0.11
  minutes.
- **The snow of the climate.** On 24 January no drawn system brings
  snow, and the 14 days have no de-icing. On 22 January the climate
  brings snow to 40 airports. 1,219 to 1,348 departures are de-iced, for
  $6.24 M to $6.85 M a day. 28 to 42 more arrivals wait for a gate, and
  they wait 590 to 711 minutes more: a departure that is de-iced keeps
  its gate. The mean delay of a departure is 1.1 to 1.4 minutes longer.
  18, 4 and 31 more flights are cancelled on the Friday, the Saturday
  and the Sunday. In the 3 days the desk decides about 5 legs that the
  limit of 1 thrust reverser stops, and about none with no climate.
- **The gates of 2 sizes.** The plan has no option that turns them off,
  and no run was flown without them. The table of the airports has their
  difference: about 5 fewer arrivals a day wait for a gate.
- **The dispatch desk.** The Sunday and the Monday with no releases have
  each count of the baseline, but for the counts of the releases: the
  desk changes no fate on a day with no closure. It adds the fuel of
  each flight. The flights of a day burn 0.22 to 0.25 % more than their
  distances give, and 1.2 % of the burn carries fuel. 53 % of the
  flights have an alternate that the rules require. The fuel line is
  0.04 to 0.07 % lower than the line by distance, and the fuel for the
  next legs saves 0.13 % of it. The releases of a day take 1 to 2 s, and
  3 s on the first day.
- **The least turn of each type.** This is no mechanism of its own, and
  the 4 older tables do not have it: each of them turns each aircraft in
  30 minutes. With the turn of the type 3, 19 and 14 more flights are
  cancelled on the 3 days, and 2 to 6 more aircraft are out of place. 12
  to 14 fewer arrivals wait for a gate. On the world before the cabins
  the same run had the first 2 days of the table of the defects, to the
  flight: 343 and 327 flights cancelled, and 70 and 61 aircraft out of
  place.

### What the mechanisms did wrong together

Each mechanism had its tests and its 14 days. 5 faults were in no test and
in no table, because each needs 2 mechanisms. Each is mended, and each has
a test that failed before.

- **An aircraft with no leg on a day lost its defects.** The calendar
  and the defects. On a Tuesday and a Saturday 1,050 aircraft have no
  leg. The plan kept no state for them, and the next day began with each
  of them clean. On the first Tuesday of the baseline 79 such aircraft
  have a defect. The stands close the 14 defects that are open, and the
  list has the 65 that the night before closed, for $510,175. See "An
  aircraft with no leg on a day stands" under
  [the defects](#defects-and-the-minimum-equipment-list).
- **An aircraft that a swap left with no leg lost the defects of its
  day.** The swaps and the defects. A swap can give each leg of an
  aircraft to another aircraft that has no leg for it. The plan had no
  state for an aircraft that no leg named. A defect that it found on the
  day was gone on the next day, and a defect that the day closed was
  closed again in the night. 4 days that were flown before the fix lost
  1 defect of 15,587. The 14 days lose none, and close none 2 times.
- **The fuel for the next leg followed the line.** The swaps and the
  dispatch desk. A flight carries fuel for the next leg of its aircraft
  when that saves money. The desk took the next leg of the line. On a
  day of the baseline 650 to 1,737 flights are before a leg of their
  line that another aircraft flies. The desk now follows the aircraft.
- **An Airbus A321 with 230 seats had wide-body crews.** The cabins and
  the rosters. The roster took an aircraft of 230 seats or more for a
  wide-body, and with the cabins the A321 of an ultra-low-cost carrier
  has 230 seats. The crews of 4,603 flights a day of 7 carriers were
  wide-body crews. The aircraft type now says the fleet of a crew. On
  the world before the cabins the fix changes no flight: no narrow-body
  type had 230 seats, and no wide-body type had fewer.
- **The fuel for the next leg put a flight over its tanks.** The cabins
  and the dispatch desk. The desk took each kilogram for the next leg as
  the kilogram, the fuel that carries it and the contingency of that
  fuel. The contingency is weight at the landing too, and the desk left
  out the fuel that carries it. On a leg of 4 hours or more under the
  European scheme it loaded 1 to 4 kg too many, and the release had the
  flight over a limit by that much. With the lighter cabins the tanks
  are the limit of an A321 that carries fuel for its next leg: on the
  first day 14 flights of an A321 were over their tanks only by this
  fault. Before the cabins 4 of the 42 flights over a limit were. See
  "What a carrier sets" under [dispatch](#dispatch).

These were looked for and are as they must be.

- A flight that is off has no delay, no slot, no wait for a runway or a
  gate, no de-icing, no work at the gate, no release and no alternate,
  on each of the 14 days and of the 5 days with snow.
- A defect with a limit sees the snow of a drawn system. In the 5 days
  with snow the desk decided about 8 legs that the limit of 1 thrust
  reverser stops.
- A release is given when a flight leaves, and the plan changes no leg
  that has left. A swap after that changes the aircraft of a later leg,
  and the fuel is with the aircraft.

These are not mended.

- A cancelled flight keeps the minutes that the airports gave it before
  it was cancelled. On a day of the 14, 7 to 25 cancelled flights have
  the minutes of a wait for the runway, and 2 at the most have the
  minutes of work at the gate. On a day with snow 5 at the most have the
  minutes of a de-icing. No count of the operations centre and no cost
  has them. The line of the delay that a seat reads for such a flight
  names them.
- A spare has no defect, and the desk takes no spare for a leg that a
  limit of a defect stops.
- The 1 flight in 150 whose aircraft goes technical after check-in opens
  has no defect in the list, and its aircraft flies its next leg.
- The release does not have the defects of the aircraft. A leg of 180
  minutes or less with 1 air conditioning pack inoperative has the fuel
  of its normal flight level.
- The ground staff of a delay have no aircraft type. Their team is that
  of a wide-body from 250 seats.

## The API and the tools

| Path | What it answers |
| --- | --- |
| `GET /carrier/<code>/crew` | the roster: headcount by base, fleet and position, the agreements, the costs so far, the pilots nearest a limit |
| `GET /carrier/<code>/crew/<id>` | one member: the last 28 days, the time left under each limit, and the legs of today's duty, each with its aircraft (`legs`) |
| `GET /carrier/<code>/flights` | each departure. `crew` has the duty and, for the first flight after a change of aircraft, the flight that the crew comes off. `crew_wait` is the minutes that the flight waits for that crew. `crew_kept` says the crew that came in on the flight's aircraft kept it, and why: `absent`, `late` or `other`. `gate_wait` is the minutes that the flight waits for a gate where it lands, and `gate` the size of the gate that its aircraft has there, `narrow` or `wide`. `remote_stand` says it goes to a remote stand, `bus` is the minutes of the bus from there to the terminal, and `gate_choice` what a seat chose for it, `wait` or `remote`. `stand` is the minutes later that a departure leaves because a tug took its aircraft off its gate, and `tow_at` the time of that tow. `deice` is the minutes that it keeps its gate for de-icing, and `deiced` the times that it is de-iced. `deice_hold` is the minutes of `deice` for which the carrier's policy held it at the gate, and `deice_cost` the cost of its de-icings in cents. `slot_min` is the minutes that flow management holds the flight, `regulation` the name of the regulation or the program, and `program` the kind of a program of the command centre (`gdp`, `gs`, `afp`, `mit` or `reroute`), with `edct` and `cta`. `route_min` is the minutes that a route around an airspace adds, for the reroute or the program `route_for` |
| `GET /carrier/<code>/noc` | the operations centre's signals (in `day`: `crew_changes`, the legs whose crew comes off another aircraft, `late_crew` and `late_crew_min`, the legs that wait for such a crew and their minutes, `crew_kept`, the legs whose crew kept its aircraft, `gate_waits`, `gate_wait_min` and `remote_stands`, the arrivals that wait for a gate, `gate_waits_wide` and `gate_wait_min_wide`, the wide-body aircraft among them, `deiced` and `deice_min`, the departures that are de-iced, `deicings`, the times that they are de-iced, `deice_cost`, the cost in cents, and `deice_held`, the departures that the carrier's policy held) and its last projection, with the aircraft that are out of place, the day's ferries, the checks that are due and the maintenance stations, the airports where the carrier's departures wait longer for a runway than their schedule has, the airports where its arrivals wait for a gate (`gates`, with `narrow_gates`, `wide_gates`, `wide_flights` and `wide_minutes`), and the airports where its departures are de-iced (`deicing`, with `held` and `cost` in cents). `deice_policy` is the carrier's policy for de-icing, `hold` or `again`. Each weather system has its `kind` and the airports where it puts de-icing in force. A system that the world drew has `drawn` and `air`, the degrees Celsius of its difference from the mean of the month |
| `GET /carrier/<code>/flow` | the flow desk: each initiative of the command centre that has flights of the carrier, with `kind`, `rates` (the called rate of each hour, in flights an hour), `normal_rate`, `scope`, `miles`, the counts of all carriers (`flights`, `delay_min`, `max_delay_min`) and of the carrier (`mine`, `mine_min`), and the `advisory` with its `text`. Each row is 1 flight: `std`, `edct`, `cta`, `wait_min`, `route_min`, `seats`, `booked`, `exempt`, `left`, `cancelled`, `binding`, the exchange that the desk's rule finds (`subs`: `with`, `with_board`, `wait_min`, `with_wait_min`, `saves_seat_min`) and the choice of a route (`route`: `around_min`, `ground_min`, `can_around`, `now`). `subs`, `saved_seat_min` and `routed_out` count what the desk did, and `heard` is the advisories that the carrier's node heard |
| `GET /carrier/<code>/aircraft` | every aircraft: where it is, its next legs, the legs that it cannot reach, the days since its check and where it has the next one; the checks that are due, the maintenance stations, the limit in days and the hours of a check. `spares` has the aircraft out of the lines, each with its `state` (`spare`, `heavy check` or `in use`), the `days_left` of a heavy check and the day of the world on which it comes back (`back_on_day`). `spares_free` and `heavy_checks` count them |
| `GET /carrier/<code>/schedule` | the carrier's schedule by the day of the week: the flights and the seats of each day (`week`), the flights that do not fly each day with their days (`services`), the calendar date of the day and the flights that are off on it, and the travellers of the day against an ordinary day (`demand`) |
| `GET /carrier/<code>/dispatch` | the dispatch desk: `policy` (`extra_min`, `tanker`), `day` (the releases that the desk has given, in numbers: the flights, those with a required alternate, the fuel at the gates in kg, the fuel cost in cents, the fuel for the next legs and its saving, the payload left behind, and the flights that held or went to an alternate) and `releases`. With `flight` and `board` it has that flight's release in full. With `extra` (minutes) or `tanker` (`on` or `off`) it has `trial`: the day under the policy in force and under that policy |
| `GET /carrier/<code>/recovery` | the desk that solves the day: `policy` (`passengers`, `cost`, `morning`, `cancels`), `trouble`, `solve_at`, `late_min`, and `last`, the last plan that the desk made, with `choice` and `done`. With `plan=1` it has `plan`, a plan of the solver for the day as it is, and with `event` (`closure` or `rate`), `airport`, `in`, `duration` and `rate` a plan for the day with that event added. Nothing is carried out. A plan has `cost`, `before` and `bound` in cents, `lines`, `count`, `before_count`, `moves`, `solve_ms`, `stopped`, `not_in_day` (the passengers of bookings with no flight that has not landed), and `book` (how much of the carrier's book the plan was made from: `read`, `flights`, `unread`, `limited`, `sold`, `in_parties`, `short`, `missing`, `whole` and `error`). `count` and `before_count` have also `passengers` and `kept` |
| `POST /carrier/<code>/noc/project` | a projection: `trials`, `method`, `policies`, `sensitivity`, and a `scenario`, real forecasts (`taf`) or `events` added to the forecast |
| `POST /noc/inject` | an event added to the day. A weather event can say its kind (`wx`): `snow` or `freezing rain` puts de-icing in force. The kinds `gdp`, `afp`, `reroute` and `mit` are initiatives of the command centre, with `called`, `lat`, `lon`, `radius_km`, `miles`, `distance_nm`, `centres`, `airports`, `exempt`, `from` and `name`. A `groundstop` at an airport of the United States takes the fields of a scope |
| `GET /noc/<code>` | the operations centre's page |

The levers gain `standby` (`board`, `count`), `noc` (`policy`),
`respond` (`unit`, `choice`), `swap`, `ferry`, `position`,
`reinstate`, `subs`, `moveup`, `reroute`, `deice` (`policy`),
`extrafuel` (`minutes`), `tanker` (`policy`), `recovery` (`policy`) and
`solve`. The
departments gain `noc` and `labour`. `cmd/skyagent` has the tools `crew`,
`crew_member`, `noc`, `aircraft`, `flow`, `dispatch`, `recovery`,
`project` and `inject`.

`cmd/skynoc` runs a projection offline against a compiled world, without
a running sky:

```sh
go run ./cmd/skynoc -world world.json -carrier UA -wx ORD:1400:240:0.45 -sensitivity
go run ./cmd/skynoc -world world.json -carrier UA -taf -trials 1000
go run ./cmd/skynoc -world world.json -carrier DL -sickout 0.08 -groundstop ATL:1600:90
go run ./cmd/skynoc -world world.json -carrier UA -wx ORD:1400:240:0.45 -history thanksgiving.json
```

A weather flag is `AIRPORT:HHMM:MINUTES:RATE[:PROBABILITY]`. Without
`-certain`, each flag gets a forecast's uncertainty: 45 minutes either
side for the onset, three tenths of the duration, and a tenth of the rate.
On the whole sky's UA, 200 plays of 4 policies take about 10 s on a
laptop.

## What is not done

- Pairings across days. A duty away from a base is a layover crew from
  the hub, and the roster does not build the trip that brought it there.
- Pairings that an optimiser builds. The plan cuts each duty for 1
  aircraft and then lets 2 crews change aircraft by 1 rule (see "Crews
  that change aircraft"). A duty changes aircraft 1 time, the pilots and
  the cabin crew change together, and no measurement of an airline holds
  the share of the changes.
- A crew that the desk moves in the day, other than the 2 crews of a
  change. The desk has each of those 2 keep its aircraft (see "The crew
  that keeps its aircraft"). It does not give a late crew's leg to a
  third crew that is at the station with a later leg.
- A crew whose legs did not leave the station does not keep its
  aircraft. Its last leg did not fly, and the plan takes it as a crew
  that did not come in on the aircraft.
- A crew that is left without its leg does not take another crew's
  legs. It flies a ferry, or the later legs of its own duty that begin
  where it is.
- A positioned crew rides only the carrier's own flights, and it does
  not take a seat from a passenger.
- How the pilots who are sent in the night get to the aircraft. The
  roster has them there at 0600, and the scorecard has no cost for it.
- Aircraft that no swap joined do not take each other's lines in the
  night, where an airline assigns its aircraft to the next day's lines
  each night.
- All of a restart. A world that starts again has its day: see "A world
  that stops and starts again". It does not have the carriers' departure
  control, which is in memory, or the bookings of a world with no
  database. A midnight that passes while the world is down does not
  close the day's books or move the calendar, and 2 such midnights count
  as 1. A region with no state file of its own keeps no day.
- A crew in the plan of the desk that solves the day, a swap between 2
  types that it carries out, and its plan under a forecast: see [what
  that desk does not do](#what-the-desk-that-solves-the-day-does-not-do). The line desk still
  counts the passengers of a flight and not their fares or their
  connections.
- A ferry files no flight plan, takes no slot and is not on the globe.
  It takes no gate and is not de-iced.
- Gates by terminal, or of 1 flight. A carrier's gates at an airport
  are 1 group of each of 2 sizes ([the gates](#the-gates)). 2 carriers
  share no gate, and the first departure and the last arrival of an
  aircraft take none.
- A departure that the desk holds so that a gate is free. A seat chooses
  for an arrival that waits, and the desk holds no departure for it.
- Frost, and snow at the 474 airports that have no temperature. A system
  that the world draws brings snow to each other airport by its climate
  ([de-icing](#de-icing)).
- A type of fluid for a de-icing. `cmd/skynoc` has no flag for the kind
  of weather.
- A swap between 2 types, with the cabin sold on one and flown on the
  other.
- Monthly guarantees, line value and overtime above it.
- Crew regimes other than Part 117 and Part 121, starting with EASA
  ORO.FTL.
- Ground staff by name. Stations have staffing costs, not rosters.
- Maintenance crews, dispatchers and the operations centre's own staff.
- Arrival rates by runway configuration for the real forecasts.
