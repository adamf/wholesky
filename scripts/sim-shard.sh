#!/bin/sh
# Run 1 part of the simulator's tests in a process of its own.
#
# Usage: scripts/sim-shard.sh PARTS PART [go test build flags, such as -race]
#
# The tests of internal/sim boot worlds, and under the race detector 1
# process that runs them all holds more memory than a small machine has.
# This script builds the test binary 1 time, lists its tests, and runs
# each test whose name is of the part PART of PARTS. The parts together
# are the whole list, and each test is in 1 part.
#
# A test is in the part that the sum of its name gives, and not in the
# part of its place in the list. With the place, 1 new test moved each
# test after it to another part, so each landing dealt the heavy tests
# again: on 31 December 2026 the part 0 of 3 held 12.5 GB after 63 of its
# 146 tests, and the runner of the CI (16 GB) stopped it with no test
# failed. With the name, a test stays in its part when another is added.
#
# The script prints the most memory that the part held, where the machine
# has a `time` that says it: a part near the memory of the runner is a
# finding before it is a failure.
set -eu
parts=$1
part=$2
shift 2
root=$(cd "$(dirname "$0")/.." && pwd)
bin=$(mktemp -t sim-shard.XXXXXX)
trap 'rm -f "$bin"' EXIT
cd "$root"
go test -c -o "$bin" "$@" ./internal/sim
cd internal/sim
"$bin" -test.list '.*' | grep -E '^(Test|Example|Fuzz)' | sort > "$bin.list"
total=$(wc -l < "$bin.list" | tr -d ' ')
names=$(awk -v n="$parts" -v k="$part" '
  BEGIN { for (i = 32; i < 127; i++) ord[sprintf("%c", i)] = i }
  { h = 0
    for (i = 1; i <= length($0); i++) h = (h * 31 + ord[substr($0, i, 1)]) % 1000003
    if (h % n == k) print }' "$bin.list" | paste -s -d '|' -)
rm -f "$bin.list"
if [ -z "$names" ]; then
  echo "part $part of $parts has no test" >&2
  exit 1
fi
echo "part $part of $parts: $(echo "$names" | tr '|' '\n' | wc -l | tr -d ' ') of $total tests"
timer=""
if /usr/bin/time -v true > /dev/null 2>&1; then
  timer="/usr/bin/time -v"
elif /usr/bin/time -l true > /dev/null 2>&1; then
  timer="/usr/bin/time -l"
fi
$timer "$bin" -test.run "^($names)\$" -test.count 1 -test.timeout 25m
