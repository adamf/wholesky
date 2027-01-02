# Lock-ups

This is a search for the ways the simulator can stop, made on 18 December
2026. It says how the search was made, what it found, what was fixed and
what is open, and how to make the search again.

A lock-up here is a world that is up and does not go on: a page that
does not answer, a clock that runs while no flight leaves, or a clock
that is held and does not start.

## How the search was made

1. **A scan of the code for the order of locks.** `tools/lockscan` reads
   each function, follows its calls, and prints each pair of locks that
   are held together. It follows a call through an interface and a call
   through a function value, which is how one package gives another a
   hook. 2 locks that are taken in both orders can stop each other.
2. **A world under load.** `cmd/skystress` drives a running world
   through each page, each lever and the run controls at once: 10
   readers, 6 seats that answer decisions and pull levers, trials of
   revenue management strategies, projections, and an operator who
   starts and stops runs, changes the pace, closes an airport and adds
   weather. The world was `world.json` with 12 carriers and 35,272
   flights, filled to 0.8, at 360 times real time, so that a day is 4
   minutes. Each run was 9 minutes and went through midnight.
3. **The goroutines of the world when a call timed out.** The profiler
   (`skyd -pprof`) gives each goroutine with what it waits for and for
   how long. Each fault below, but the first, was read from such a list.
4. **A reading of each wait that has no lock.** Each channel, each wait
   group, each HTTP client, each loop with no count, and the refresh of
   each page.

## What was found and fixed

Each item has a test that fails without the fix.

- **2 locks in opposite orders.** The tariff asked the world for a
  carrier's fuel surcharge with the tariff's lock held, and the world's
  answer takes the economy's lock. The economy priced a carrier's book
  through the tariff with the economy's lock held. A sale and a book
  that opened at the same moment each waited for the other, and each
  sale and each scorecard after them waited too. The scan found it. The
  tariff now asks with its lock free, and a book is priced before the
  economy's lock is taken.
- **A store that read every record for each flight.** jetway's in-memory
  store found a flight's records by reading all of them, with its lock
  held: 45 ms in a store of 200,000 records. The world asks for each
  flight's records as the flight comes to its name list, 150 flights a
  minute here. The questions came faster than the answers. 4,000 callers
  waited for one carrier's store, the cancellations that were being
  announced waited among them, and the day's loop waited for those: no
  flight left, and a call to any page took a minute. The store now keeps
  the records of each flight (jetway v0.1.113). The lookup takes 3
  microseconds.
- **Records that left a store one queue at a time.** A record that left
  jetway's in-memory store read the whole queue to take its items with
  it. 20,000 records took 3 seconds to leave, with the lock held, and
  the time grew with the square of the number. A world's stores hold
  millions. It is 15 ms now (jetway v0.1.113).
- **A message log that was copied at each message.** The same store, at
  its bound on messages, copied the id of each message it kept when it
  took a new one, and sorted them all when 2 writers arrived out of
  order. Each carrier keeps 20,000 messages. 12,000 senders waited for
  one carrier's log, and the day's loop waited behind them for 4
  minutes at midnight. A message now costs the same at any bound (jetway
  v0.1.114).
- **A projection that copied the crews for each play.** An operations
  centre's projection plays the day some hundreds of times. Each play
  copied the carrier's crews from the world's, with the world's lock
  held: 81 copies for 2 policies over 40 trials. With 2 projections
  running, the lock was seldom free. A change to the day's plan waited
  for it with the plan's own lock held, and the day's loop and each page
  waited for the plan. A projection now takes 1 copy.
- **A clock that ran while the day turned.** At midnight the day's
  loop closes each carrier's day into its book and plans the next day.
  The close reads each carrier's crew costs, and the new day waits for
  each cancellation that is being announced. Both wait for locks that
  the day's work holds. Under the load of this search they took up to 3
  minutes, and the clock ran: once it stood at 17:47 of the new day when
  they were done. The loop does not go back more than 2 hours, so the
  flights of the hours before never left. The clock now waits through
  the turn of the day, as it waits for the books. A slow turn costs time
  on the wall and no flights.
- **A clock that ran before the day's loop began.** At the start, the
  clock was let go when the books were in. The ledger, the settlement
  and the billing of what was sold before the day came next, and the
  day's loop after them. On this world under load they took 10 minutes:
  the clock went past 2 midnights, and no flight left. The clock is now
  let go when the loop is about to turn.
- **A search for a flight number with no end.** An order that came due
  for a carrier with each of its 9,999 flight numbers in use looked for
  a free one for ever, in the world that was starting with the order in
  its schedule.
- **A hold that a stopped clock did not take.** The clock waits while
  the day's books are written. A world that was started with its clock
  stopped took no hold, and a pace that was set while the books were
  written started the clock on books that were part written. A pace that
  was set in the moment a hold began did the same. The hold is now taken
  whatever the pace, and the pace is set under the hold's lock.
- **A command that waited for ever.** `jetwayctl` had no limit on how
  long it waited for a node. It now gives up after `JETWAY_TIMEOUT`, 30
  seconds when it is not set.

## The world now says when its day has stopped

In each lock-up of the day's loop, each page that did not need the lock
went on answering, the clock ran, and nothing said that no flight was
leaving. The loop now writes down when it last turned and what it turned
to (`internal/sim/behind.go`).

- `/world.json` has `behind_seconds` and `behind_at` when the loop has
  not turned for 10 seconds with the clock running.
- Each page shows it in the line under the bar: the seconds, and what the
  loop is at.
- The log has a warning at 30 seconds, with the number of goroutines,
  and a line when the loop turns again.

A model reads the same through the `world` tool.

## What the load showed, run by run

Each run is the same 9 minutes of load on the same world. A call that
is not answered in 60 seconds counts as timed out.

| The world's code | Calls made | Timed out | `/world.json` not answered in 10 s | The day's loop at midnight |
|---|---|---|---|---|
| before the search | 7,967 | 79 | 26 | stood behind a store's lock, with the clock running |
| with jetway v0.1.113 | 17,595 | 16 | 0 | stood 283 s, with the clock running |
| with jetway v0.1.114 | 15,046 | 15 | 0 | stood 176 s, with the clock running |
| with 1 copy of the crews for a projection | 17,135 | 8 | 0 | stood 88 s, with the clock running |
| with the clock held through the turn | 14,787 | 13 | 0 | stood 158 s, with the clock held |

In the last 2 rows each call that timed out is a projection or a trial
of a strategy: see below. No other call went without an answer. The
runs differ in more than the code: a world starts at the time of day on
the wall, so each run flew a different part of the day.

In the last run the loop also stood once for 33 seconds in the middle of
the day, with the clock running: see below.

## The pace gives way to the messages

The search left one item open that a later day closed: at 360 times real
time this world sent more than its links carried. The carriers of a
large world then send some thousands of messages a second. A link whose
queue is full refuses the next message, and the message goes to the dead
letter queue. In the search's last run 36 links were closed and 33,929
messages went to the dead letter queue. On 20 December 2026 the 5
carriers of `thanksgiving.json` did the same at 180 and 360 times: the
log had 697,416 warnings of a link that was not read and 25,979 lines of
dead letters, and a carrier's scorecard had 24,619 bags mishandled. At
30 times real time the world had none of them.

6 trials on that day found 2 causes and the rule for each.

- **A flight's own messages were late.** A carrier's check-in desk, its
  sortation system and its departure control send each other the bag
  messages and the report of the hold. The timetable puts the report 2
  minutes before the door closes. At 360 times real time the 2 steps
  are in 1 turn of the day's loop, and the door closed before the
  report came back: 45,390 bags of 4,063 flights were left behind, with
  no link full. The sortation system now waits for the bag messages,
  and the door waits for the report, each for 3 seconds of real time at
  most.
- **The pace was more than the world could carry.** The world now
  measures 4 times a second how late the carriers' own messages are. It
  also reads the depth of its fullest link from jetway, and the count
  of refused messages. When the messages are 1 minute of the day late,
  or a link fills, the world halves its pace. After each second on time
  it takes back a fortieth of the pace that the operator set. At 30
  times real time it does not go slower, and it holds the clock. The
  line under the bar of each page gives the pace and the pace that the
  operator set.

| Trial at 360 times real time | Messages refused | Bags mishandled |
| --- | --- | --- |
| Before | 25,979 dead letters | 24,619 at 1 carrier |
| The clock held at a link a quarter full | 37,187 | 47,156 at 1 carrier |
| Held at a depth in proportion to the pace | 0 | 45,390 in 4,063 flights |
| The desks wait for their messages | 0 | 7,725 in 5,346 flights |
| Held when the messages are late | 0 | 4,508 in 9,400 flights |
| The pace halved, and a quarter taken back each second | 0 | 1,924 in 7,534 flights |
| The pace halved, and a fortieth taken back each second | 0 | 0 in 3,317 flights |

Each count of flights is of the flights that the trial flew. In the
last trial the operator set 360 times and the world flew the evening
bank, with 2,000 aircraft in the air, at 60 to 130 times. The bags that
it lost after those flights were in the hours on each side of midnight,
and a control at 30 times real time lost them too: see the item on
departures before 03:00 in [known-defects.md](known-defects.md).

The trials also found 3 faults in jetway, which are fixed there. Its
gateway sent each missing bag file to the dead letter queue, 11,900 in
1 evening. Its parser refused a ticket list that its own builder had
folded. Its paginator ended a part between a name and its fold.

## What is open

- **A projection or a trial takes more than a minute on a large
  carrier under load.** A projection of an operations centre plays a
  carrier's day 120 times for each policy, and a trial of a strategy
  sells 2 days of booking windows 2 times. On a carrier of 5,000 flights
  with the load above, each takes longer than the 60 seconds the test
  waits. On the 5 carriers of `thanksgiving.json` with nothing else
  running, a 7-day trial takes 10 seconds. Neither stops the world. A
  model that calls one and gets no answer in its 100 seconds will call
  again, and each call is more work for the world.
- **A carrier's page is slow on a large world under load.** The state of
  a carrier, which its page asks for every 5 seconds, took 6 seconds on
  average and 29 at most here. It prices the carrier's crews and reads
  each of its flights for the scorecard on each call, and it waits for
  the crews' lock while a cancellation staffs the day again.
- **The turn of the day waits for the crews' lock.** The close of the
  day reads each carrier's crew costs. A change to the day's plan staffs
  its flights again with that lock held, and checks each candidate
  against the duty limits. Under this load the turn took up to 100
  seconds. The clock now waits for it, so no flight is lost, and the
  line under the bar says what the loop is at.
- **Each flight's ground steps run on a goroutine of their own, with no
  bound.** When a store was slow they grew to 12,000. With the stores
  fixed they stay in the hundreds, and nothing limits them.
- **Some lookups still read every record.** A lookup by document number
  or by a partner's locator in jetway's in-memory store, and the
  settlement, the billing and the network solver, which each take a copy
  of up to a million records. They run once for a message or once for a
  period, and not once for a flight.
- **A world on several machines waits for a machine that is down.** The
  lobby asks each other machine for its carriers with its own lock
  held, for up to 15 seconds each. The pages are slow while a machine
  is down, and they do not stop.
- **A world with no fill does not hold its clock at the start.** Its
  ledger, settlement and billing have little to do, and the clock runs
  through them.

## How to search again

```sh
# 1. The order of locks. A cycle under A2 is a place to read.
cd tools/lockscan && go build -o /tmp/lockscan . && cd ../..
/tmp/lockscan -dir . > /tmp/locks.txt

# 2. A world under load, through midnight.
go run ./cmd/skyd -world world.json -carriers 12 -gds 2 -fill 0.8 -warp 360 \
    -link-secret demo -pprof 127.0.0.1:6060 -console 127.0.0.1:8090 &
go run ./cmd/skystress -world http://127.0.0.1:8090 -secret demo -dur 9m

# 3. When a call times out, or /world.json has behind_seconds:
curl -s '127.0.0.1:6060/debug/pprof/goroutine?debug=2' > /tmp/goroutines.txt
```

A world can also keep that list by itself. With `skyd -stall-dir DIR` the
world writes what each goroutine does to a new file of the directory when
the day's loop has not turned for 30 seconds, 1 file for each time that
the loop stands, and the warning in the log names the file. The file has
the form of the profile above, and only the user of the process can read
it. A flown world of 2 days is started with it, so that a loop that
stands in the second day explains itself: nobody is at the keyboard with
`curl` at that minute.

In the list of goroutines, look for the one in `(*Sim).FlyDay`: it is
the day's loop. What it waits for is the lock-up. Then find the
goroutine that holds that lock: it is the one inside the same type's
methods that is not itself waiting for the lock.

The 12-carrier world needs about 40 GB of memory under this load.
`skystress` takes seats, cancels flights and closes airports. Use it on
a world that is there to be tested.
