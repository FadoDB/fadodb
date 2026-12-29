#!/usr/bin/env bash
# Every test of the core under the race detector: `make test`, and what CI
# runs on Linux and macOS.
#
# The tests of internal/store take longer than all the others together. In
# one piece they came to the 20 minutes a package may take on GitHub's
# machines, so they run as two halves at the same time: the first takes
# every other test by its name, the second everything the first does not.
# So a new test is in one of them without anybody saying which.
set -euo pipefail
cd "$(dirname "$0")/.."

LIMIT="${RACE_TEST_LIMIT:-20m}"   # what go gives each package, and each half
STORE=./internal/store
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT

race() { go test -race -count=1 -timeout "$LIMIT" "$@"; }

go list ./... | grep -v '/internal/store$' > "$out/others"
go test -race -list '^(Test|Fuzz|Example)' "$STORE" > "$out/list"
grep -E '^(Test|Fuzz|Example)' "$out/list" > "$out/names"
first="^($(awk 'NR % 2' "$out/names" | paste -sd '|' -))\$"

# The halves take a processor each, and the other packages what is left.
at_once=$(($(getconf _NPROCESSORS_ONLN) - 2))
[ "$at_once" -ge 1 ] || at_once=1

race -run "$first" "$STORE" > "$out/first" 2>&1 &
one=$!
race -skip "$first" "$STORE" > "$out/second" 2>&1 &
two=$!

failed=0
# shellcheck disable=SC2046 # one word for each package
race -p "$at_once" $(cat "$out/others") || failed=1
wait "$one" || failed=1
echo "internal/store, the first half of its $(wc -l < "$out/names" | tr -d ' ') tests:"
cat "$out/first"
wait "$two" || failed=1
echo "internal/store, the second half:"
cat "$out/second"
exit "$failed"
