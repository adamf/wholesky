#!/bin/sh
# Seat a model in a carrier of a wholesky world, through the Claude Code CLI.
#
#   scripts/seat-model.sh UA
#   scripts/seat-model.sh -world http://127.0.0.1:8090 -focus rm -model sonnet -until 23:00 DL
#
# The model takes the seat, sets the departments of its focus to manual,
# answers each decision before its deadline, writes down why, and releases
# the seat at the end. Its run plays back at /replay/<carrier> in the world.
# To seat several, start one for each carrier, each with & at its end.
#
# It needs the claude command (Claude Code) and Go. A run spends tokens
# on the account that claude is signed in to: -budget stops it at a sum.
set -eu

world=${SKYAGENT_WORLD:-http://127.0.0.1:8080}
focus=all
model=opus
until=
name=
budget=
keep=
while [ $# -gt 1 ]; do
  case "$1" in
    -world) world=$2; shift 2 ;;
    -focus) focus=$2; shift 2 ;;
    -model) model=$2; shift 2 ;;
    -until) until=$2; shift 2 ;;
    -name) name=$2; shift 2 ;;
    -budget) budget=$2; shift 2 ;;
    -keep) keep=-keep; shift ;;
    *) echo "seat-model.sh: no option $1" >&2; exit 2 ;;
  esac
done
if [ $# -ne 1 ]; then
  echo "usage: scripts/seat-model.sh [-world URL] [-focus all|rm|ops] [-model opus|sonnet|fable|...] [-until HH:MM] [-name NAME] [-budget DOLLARS] [-keep] CARRIER" >&2
  exit 2
fi
carrier=$1
[ -n "$name" ] || name="$model at $carrier"

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
(cd "$root" && go build -o "$work/skyagent" ./cmd/skyagent)
mkdir -p "$root/runs"
"$work/skyagent" config -world "$world" -model-name "$model" -record "$root/runs/$carrier-$model.jsonl" > "$work/mcp.json"
brief=$("$work/skyagent" brief -carrier "$carrier" -focus "$focus" -until "$until" -name "$name" $keep)
tools=$("$work/skyagent" tools)

echo "seating $name in $carrier at $world, focus $focus; its run: $world/replay/$carrier" >&2
if [ -n "$budget" ]; then
  exec claude -p "$brief" --model "$model" --mcp-config "$work/mcp.json" --strict-mcp-config --allowedTools "$tools" --max-budget-usd "$budget"
fi
exec claude -p "$brief" --model "$model" --mcp-config "$work/mcp.json" --strict-mcp-config --allowedTools "$tools"
