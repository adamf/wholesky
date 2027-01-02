#!/usr/bin/env sh
# The load test as a release gate: boot a world on real sockets at warp 240,
# fly it from the evening of 1 day through the midnight into the morning of
# the next, then ask it whether its laws held. Exit non-zero if a cabin
# holds more than it has, a law has a breach that no line below excuses, a
# shard did not answer, the world did not pass its midnight, or nothing
# flew or sold -- a quiet sky is a failure too.
#
#   scripts/gate.sh world.json [seconds]
#
# The hours that the gate flies are its own, and not those of the wall
# clock. A world starts at the minute that the wall clock gives: until 1
# January 2027 the gate flew 200 seconds from there, about 13 hours of the
# world, and a run saw a midnight or not by the minute at which it began.
# No gate looked at a second day, and each of 3 faults of that week came
# after the first turn. The gate now names the minute (skyd -start-minute):
# 20:00 of a Monday. At the pace of warp 240 the 200 seconds end at 09:20
# of the Tuesday, on which a flight of the days 13457 is off. A machine
# that is slower than the pace gets up to MORE seconds more, until the
# world is at 06:30 of its second day. A world that has not passed its
# midnight by then fails the gate.
#
# GATE_PORT is the port of the console (8080), and the mirror has the port
# 3 above it. GATE_DIR is where the binaries and the logs go (/tmp). A
# person who has a program on 8080 names another port. GATE_START is the
# minute at which the world starts (1200). The travellers of an evening
# buy few seats, because few flights of the day are left: a person who
# wants more bookings in the book at the midnight starts the world
# earlier and gives it more seconds, as GATE_START=720 with 400 seconds.
set -eu
WORLD=${1:-world.json}
SECS=${2:-200}
PORT=${GATE_PORT:-8080}
MPORT=$((PORT + 3))
DIR=${GATE_DIR:-/tmp}
START=${GATE_START:-1200}
UNTIL=390
MORE=220
# The laws that the gate excuses: on each line a law, a bar, and the title
# of its open entry in docs/known-defects.md. A law comes off the list when
# its entry is closed. The list gets shorter and not longer: a test holds
# each line against the entries, and holds the count of the lines
# (internal/laws/gate_test.go).
EXCUSED='
'
export EXCUSED
# The calendar of the world starts on the Monday of the week of its date,
# which is 30 days from today.
MONDAY=$(python3 -c 'import datetime as d; t = d.date.today() + d.timedelta(days=30); print(t - d.timedelta(days=t.weekday()))')
go build -o "$DIR/skyd" ./cmd/skyd
go build -o "$DIR/skycheck" ./cmd/skycheck
"$DIR/skyd" -world "$WORLD" -carriers 12 -switches 2 -warp 240 -demand 30 -console 127.0.0.1:$PORT -avs-interval 300s -allow-private-peers \
  -start-minute $START -economy-start "$MONDAY" > "$DIR/gate-skyd.log" 2>&1 &
PID=$!
trap 'kill $PID 2>/dev/null || true' EXIT
for i in $(seq 1 60); do
  if curl -sf -o /dev/null http://127.0.0.1:$PORT/stats/data.json; then break; fi
  sleep 2
done
# The world that answers on the port must be the world of this gate. On 1
# January 2027 a gate read the laws of another world, which had the port
# first: its own skyd had ended with "address already in use", and the
# answers came from the other program.
alive() {
  if ! kill -0 $PID 2>/dev/null || grep -q "address already in use" "$DIR/gate-skyd.log"; then
    echo "the gate's world does not have port $PORT ($1): another program has it, or the world ended. From its log:"
    grep -m 2 "address already in use" "$DIR/gate-skyd.log" || tail -3 "$DIR/gate-skyd.log"
    exit 1
  fi
}
alive "it did not start"
sleep "$SECS"
alive "it ended in the flight"
# The world is asked where it is: it must be past its midnight.
python3 - "http://127.0.0.1:$PORT" "$UNTIL" "$MORE" "$SECS" <<'PY'
import json, sys, time, urllib.request
base, until, more, flown = sys.argv[1], int(sys.argv[2]), int(sys.argv[3]), int(sys.argv[4])
def world():
    return json.load(urllib.request.urlopen(base + '/world.json', timeout=20))
end = time.time() + more
w = world()
while not (w['day'] >= 1 and w['pos'] >= until) and time.time() < end:
    time.sleep(2)
    w = world()
waited = more - max(end - time.time(), 0)
print('the world is at %02d:%02d of day %d, %d seconds after the start of the flight' % (w['pos'] // 60, w['pos'] % 60, w['day'] + 1, flown + waited))
if w['day'] < 1:
    sys.exit('the world did not pass its midnight in %d seconds: the gate says nothing about a second day' % (flown + more))
if w['pos'] < until:
    print('the world is slower than its pace: the gate did not wait for %02d:%02d' % (until // 60, until % 60))
PY
"$DIR/skycheck" http://127.0.0.1:$PORT
# Each law holds, or a line above excuses it.
curl -sf -m 60 http://127.0.0.1:$PORT/invariants.json > "$DIR/gate-invariants.json"
python3 - "$DIR/gate-invariants.json" <<'PY'
import json, os, sys
d = json.load(open(sys.argv[1]))
excused = dict(l.split('|', 1) for l in os.environ['EXCUSED'].strip().splitlines())
laws = [(l['law'], l['checked'], l['breaches'], (l.get('first') or {}).get('subject', '') + ': ' + (l.get('first') or {}).get('text', '')) for l in d.get('laws', [])]
b = d.get('l13_bookings') or {}
laws.append(('L13', b.get('flights', 0), b.get('short', 0), b.get('first', '')))
bad = []
for law, checked, breaches, first in laws:
    if breaches and law in excused:
        print('%s: %d breaches in %d, excused by the open entry "%s". The first: %s' % (law, breaches, checked, excused[law], first))
    elif breaches:
        bad.append('%s: %d breaches in %d. The first: %s' % (law, breaches, checked, first))
    elif law in excused:
        print('%s holds in this run (%d checked), and a line of the gate excuses it: take the line out when its entry is closed' % (law, checked))
print('laws', ' '.join('%s=%d' % (law, breaches) for law, _, breaches, _ in laws), 'oversold', len(d.get('oversold') or []))
assert not d.get('oversold'), 'a cabin is sold over its seats'
assert laws and all(checked for law, checked, _, _ in laws if law in ('L1', 'L14')), 'the laws checked nothing'
if bad:
    sys.exit('a law has a breach that the gate does not excuse:\n' + '\n'.join(bad))
PY
# Worlds join worlds: a mirror of the same world -- every carrier renamed --
# boots beside it, told where it is, and the first world's lobby lists the
# mirror's carriers under the mirror's name.
go build -o "$DIR/worldc" ./cmd/worldc
"$DIR/worldc" -data data -countries "Portugal,Ireland" -carriers 4 -mirror Q -o "$DIR/gate-mirror.json" > /dev/null
"$DIR/skyd" -world "$DIR/gate-mirror.json" -carriers 4 -warp 240 -demand 5 -console 127.0.0.1:$MPORT -avs-interval 300s \
  -world-name mirror -world-code 1M -world-city AMS -public-url http://127.0.0.1:$MPORT -peer-world http://127.0.0.1:$PORT -allow-private-peers > "$DIR/gate-mirror.log" 2>&1 &
MPID=$!
trap 'kill $PID $MPID 2>/dev/null || true' EXIT
JOINED=0
for i in $(seq 1 45); do
  if curl -sf http://127.0.0.1:$PORT/carriers.json | grep -q '"world":"mirror"'; then JOINED=1; break; fi
  sleep 2
done
if [ "$JOINED" != 1 ]; then echo 'the mirror world never joined'; tail -20 "$DIR/gate-mirror.log"; exit 1; fi
echo 'mirror world joined'
curl -sf http://127.0.0.1:$PORT/stats/data.json > "$DIR/gate-stats.json"
python3 - "$DIR/gate-stats.json" <<'PY'
import json, sys
d=json.load(open(sys.argv[1]))
t=d['totals']
print('movements', t['movements'], 'bookings', t['bookings'], 'undeliverable', t['undeliverable'], 'links', d['links'])
assert t['movements'] > 0, 'nothing flew'
assert t['bookings'] > 0, 'nothing sold'
assert t['undeliverable'] <= t['bookings'] // 10, 'more than a tenth of bookings undeliverable'
PY
grep -c 'level=ERROR' "$DIR/gate-skyd.log" || true
