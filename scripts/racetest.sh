#!/usr/bin/env bash
# Every test of the core under the race detector: `make test`, and what CI
# runs on Linux and macOS.
#
# The tests of internal/store take longer than all the others together. In
# one piece they came to the 20 minutes a package may take on GitHub's
# machines, and in two halves they came to it again by the end of 2026:
# six runs on main ended with "test timed out after 20m0s" and no test
# failed. So they run as three parts at the same time: the first takes
# every third test by its name, the second the next of every three, and
# the third everything the two do not. So a new test is in one of them
# without anybody saying which. Each part has 30 minutes. Where a half took
# about 400 seconds, a part takes about 270; the rest is room for a slow
# machine.
set -euo pipefail
cd "$(dirname "$0")/.."

LIMIT="${RACE_TEST_LIMIT:-30m}"   # what go gives each package, and each part
STORE=./internal/store
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

race() { go test -race -count=1 -timeout "$LIMIT" "$@"; }

go list ./... | grep -v '/internal/store$' > "$out/others"
go test -race -list '^(Test|Fuzz|Example)' "$STORE" > "$out/list"
grep -E '^(Test|Fuzz|Example)' "$out/list" > "$out/names"
first="^($(awk 'NR % 3 == 1' "$out/names" | paste -sd '|' -))\$"
second="^($(awk 'NR % 3 == 2' "$out/names" | paste -sd '|' -))\$"
both="^($(awk 'NR % 3 != 0' "$out/names" | paste -sd '|' -))\$"

# The parts take a processor each, and the other packages what is left.
at_once=$(($(getconf _NPROCESSORS_ONLN) - 3))
[ "$at_once" -ge 1 ] || at_once=1

race -run "$first" "$STORE" > "$out/first" 2>&1 &
one=$!
race -run "$second" "$STORE" > "$out/second" 2>&1 &
two=$!
race -skip "$both" "$STORE" > "$out/third" 2>&1 &
three=$!

failed=0
# shellcheck disable=SC2046 # one word for each package
race -p "$at_once" $(cat "$out/others") || failed=1
wait "$one" || failed=1
echo "internal/store, the first part of its $(wc -l < "$out/names" | tr -d ' ') tests:"
cat "$out/first"
wait "$two" || failed=1
echo "internal/store, the second part:"
cat "$out/second"
wait "$three" || failed=1
echo "internal/store, the third part:"
cat "$out/third"
exit "$failed"
