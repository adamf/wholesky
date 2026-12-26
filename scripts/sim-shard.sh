#!/bin/sh
# Run 1 part of the simulator's tests in a process of its own.
#
# Usage: scripts/sim-shard.sh PARTS PART [go test build flags, such as -race]
#
# The tests of internal/sim boot worlds, and under the race detector 1
# process that runs them all holds more memory than a small machine has.
# This script builds the test binary 1 time, lists its tests in the order
# of their names, and runs each test whose place in the list leaves the
# remainder PART when it is divided by PARTS. The parts together are the
# whole list, and each test is in 1 part.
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
names=$(awk -v n="$parts" -v k="$part" '(NR - 1) % n == k' "$bin.list" | paste -s -d '|' -)
rm -f "$bin.list"
if [ -z "$names" ]; then
  echo "part $part of $parts has no test" >&2
  exit 1
fi
echo "part $part of $parts: $(echo "$names" | tr '|' '\n' | wc -l | tr -d ' ') of $total tests"
"$bin" -test.run "^($names)\$" -test.count 1 -test.timeout 25m
