#!/usr/bin/env bash
# The store's own tests on Postgres (ADR-0104, item 8).
#
# The tests of internal/store open their databases by a path. Here the
# store's test program is built from this module, which links the
# Postgres driver, with one file laid over the store's package
# (driver.go.txt): it sends every database a test opens to a schema of
# its own on the Postgres that FADODB_POSTGRES names. The core's go.mod
# never sees the driver.
#
# Every test is run in a run of its own, so that one that stops the
# program stops only itself, and the outcome is held to not-yet.txt, the
# tests that do not pass on Postgres yet. A test that fails and is not
# listed fails this script. So does a listed test that passes: the list
# only gets shorter.
#
#   storetests/run.sh            hold the tests to the list
#   storetests/run.sh update     write the list from what fails now
#   storetests/run.sh one NAME   run one test and show what it says
#
# STORETESTS_AT_ONCE is how many tests run at once (4), and
# STORETESTS_KEEP a directory to keep what each failing test said.
#
# The read-only SQL endpoint reads as a second user of Postgres (item
# 33). The tests make one, fadodb_test_reader, on a server whose user
# may make users, as GitHub's is. On another server
# FADODB_POSTGRES_READER names the address of a user that is there.
set -uo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
root="$(cd "$here/../.." && pwd)"
list="$here/not-yet.txt"
if [ -z "${FADODB_POSTGRES:-}" ] || [ "$FADODB_POSTGRES" = must ]; then
  echo "storetests: FADODB_POSTGRES names no Postgres (postgres://user:password@host:port/database)" >&2
  exit 2
fi
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
printf '{"Replace": {"%s/internal/store/zz_postgres_test.go": "%s/driver.go.txt"}}\n' "$root" "$here" > "$out/overlay.json"
(cd "$here/.." && go test -overlay "$out/overlay.json" -c -o "$out/store.test" github.com/MojoHand70/fadodb/internal/store) || exit 2
cd "$root/internal/store"
if [ "${1:-}" = one ]; then
  exec "$out/store.test" -test.run "^${2:?the name of a test}\$" -test.count=1 -test.v
fi
"$out/store.test" -test.list '^Test' | grep '^Test' | sort > "$out/names.txt"
run() {
  out="$1"; name="$2"
  if timeout 180 "$out/store.test" -test.run "^${name}\$" -test.count=1 -test.v -test.timeout 170s > "$out/$name.out" 2>&1; then
    # A test of what only SQLite has, its file, its log or its
    # settings, skips itself here (onSQLite).
    if grep -q "a test of SQLite's own" "$out/$name.out"; then
      echo "$name" >> "$out/sqlites.txt"
    elif grep -q "^--- SKIP: ${name} " "$out/$name.out"; then
      echo "$name" >> "$out/skipped.txt"
    else
      echo "$name" >> "$out/passed.txt"
    fi
  else
    echo "$name" >> "$out/failed.txt"
  fi
}
export -f run
touch "$out/passed.txt" "$out/failed.txt" "$out/skipped.txt" "$out/sqlites.txt"
xargs -P "${STORETESTS_AT_ONCE:-4}" -I{} bash -c 'run "$0" "$1"' "$out" {} < "$out/names.txt"
# A test that failed is run once more, alone: a machine short of ports
# or a server short of connections fails a test that has no fault, and
# the list is to hold what does not pass, not what was unlucky.
mv "$out/failed.txt" "$out/first.txt"; touch "$out/failed.txt"
while read -r name; do run "$out" "$name"; done < "$out/first.txt"
sort -o "$out/failed.txt" "$out/failed.txt"
# STORETESTS_KEEP names a directory to keep what each failing test said.
if [ -n "${STORETESTS_KEEP:-}" ]; then
  mkdir -p "$STORETESTS_KEEP"
  while read -r name; do cp "$out/$name.out" "$STORETESTS_KEEP/$name.out"; done < "$out/failed.txt"
fi
total=$(wc -l < "$out/names.txt"); failed=$(wc -l < "$out/failed.txt"); skipped=$(wc -l < "$out/skipped.txt"); sqlites=$(wc -l < "$out/sqlites.txt")
echo "storetests: of the store's $total tests, $((total - failed - skipped - sqlites)) pass on Postgres, $failed do not yet, $sqlites are of SQLite's own, and $skipped run only when asked for, as on SQLite"
if [ "${1:-}" = update ]; then
  {
    echo "# The tests of internal/store that do not pass on Postgres yet (ADR-0104)."
    echo "# Written by storetests/run.sh update; the list only gets shorter."
    cat "$out/failed.txt"
  } > "$list"
  echo "storetests: wrote $failed names to $list"
  exit 0
fi
grep -v '^#' "$list" | sort > "$out/listed.txt"
new=$(comm -23 "$out/failed.txt" "$out/listed.txt"); done_now=$(comm -13 "$out/failed.txt" "$out/listed.txt")
code=0
if [ -n "$new" ]; then
  echo "storetests: these fail on Postgres and are not in not-yet.txt:"; echo "$new" | sed 's/^/  /'
  first=$(echo "$new" | head -1); echo "--- what $first says:"; tail -40 "$out/$first.out"
  code=1
fi
if [ -n "$done_now" ]; then
  echo "storetests: these pass on Postgres now; take them out of not-yet.txt (storetests/run.sh update):"; echo "$done_now" | sed 's/^/  /'
  code=1
fi
exit $code
