#!/usr/bin/env bash
# The database of a release, for the test that opens the databases of
# every release (internal/store/released_test.go).
#
# A release keeps the promise that the next one opens its databases, and
# a test can hold that only to a database a released program wrote. This
# script makes one: it builds the program from its tag, has that program
# make a database and play one fixed story on it through its own
# commands, and then asks that same program what the database holds. Two
# things are written to internal/store/testdata/released:
#
#   TAG.fado.gz           the database, as the released program left it
#   TAG.answers.json.gz   what the released program answered about it:
#                         every document, its history and its events, the
#                         rows of the tables, the definitions, the users,
#                         the queue and the check of the log
#
# and with "postgres", from the first release that had it (v0.10.0):
#
#   TAG.postgres.sql.gz           the same story on Postgres, as pg_dump
#                                 writes the schema the database is
#   TAG.postgres.answers.json.gz  what the released program answered there
#
# Each is packed with gzip: a database is mostly empty pages.
#
# At each release, once its tag is on main:
#
#   scripts/released.sh vX.Y.Z
#   scripts/released.sh vX.Y.Z postgres
#
# and the new files are committed; the test finds them by their names.
# The files of an earlier release are never made again: they are what
# that release wrote, on the day it was the newest.
#
# A third form makes the small databases of the test beside that one
# (TestADatabaseKeepsANameALaterReleaseTook), each holding one thing
# under a name that a later release took for the engine:
#
#   scripts/released.sh vX.Y.Z names CASE...
#
# writes testdata/released/names/TAG.CASE.fado.gz, and beside it what
# the program answered about it, for each case the program takes; the
# cases are listed where they are made, below. When a record takes a
# name for the engine, the last release before it makes the database of
# a new case here. And a fourth makes the same on Postgres:
#
#   scripts/released.sh vX.Y.Z names-postgres CASE...
#
# writes names/TAG.CASE.postgres.sql.gz and its answers.
#
# The story is in internal/store/testdata/released/story, and below. A
# step a program does not have yet is left out for it, so a later release
# plays more of the story than an earlier one.
#
# It needs git, go, gzip and, for Postgres, a C compiler and Docker: the
# program that opens a database on Postgres links DuckDB, and the
# database is written to a Postgres the script starts in a container and
# removes again. RELEASED_PROGRAM names a program already built from the
# tag, to skip the build; RELEASED_POSTGRES the image of the Postgres,
# postgres:17 when left out.
set -euo pipefail
root="$(cd "$(dirname "$0")/.." && pwd)"
data="$root/internal/store/testdata/released"
story="$data/story"

tag="${1:-}"
on="${2:-file}"
if [ -z "$tag" ] || { [ "$on" != file ] && [ "$on" != postgres ] && [ "$on" != names ] && [ "$on" != names-postgres ]; }; then
  sed -n '2,56p' "$0" | sed 's/^# \{0,1\}//'
  exit 2
fi
commit="$(git -C "$root" rev-parse "$tag^{commit}")"
schema="$(git -C "$root" show "$tag:internal/store/store.go" | sed -n 's/^const engineSchema = \([0-9]*\).*/\1/p')"

work="$(mktemp -d)"
server=""
container=""
cleanup() {
  [ -z "$server" ] || kill "$server" 2>/dev/null || true
  [ -z "$container" ] || docker rm -f "$container" >/dev/null 2>&1 || true
  [ ! -d "$work/src" ] || git -C "$root" worktree remove --force "$work/src" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

# The program, built from the tag: the one that opens a file, or for
# Postgres the one with the analytical engine, which alone opens an
# address.
program="${RELEASED_PROGRAM:-}"
if [ -z "$program" ]; then
  git -C "$root" worktree add --detach "$work/src" "$tag" >/dev/null
  program="$work/fadodb"
  if [ "$on" = postgres ] || [ "$on" = names-postgres ]; then
    (cd "$work/src/analytics" && CGO_ENABLED=1 go build -trimpath -o "$program" ./cmd/fadodb)
  elif [ -d "$work/src/cmd/fadodb-core" ]; then
    (cd "$work/src" && CGO_ENABLED=0 go build -trimpath -o "$program" ./cmd/fadodb-core)
  else
    (cd "$work/src" && CGO_ENABLED=0 go build -trimpath -o "$program" ./cmd/fadodb)
  fi
fi

# ask WHO COMMAND OBJECT [first]: a question, kept with its answer, or
# with the refusal when the program refuses it. "first" marks a question
# about a log that the other questions write to: whoever asks again asks
# those first.
ask() {
  local answer code=0
  "$program" exec "$2" "$3" --key-file "$keys/$1.key" > "$work/answer" 2> "$work/refusal" || code=$?
  if [ "$code" = 0 ]; then
    answer="\"answer\": $(tr -d '\n' < "$work/answer")"
  elif [ "$code" = 1 ]; then
    answer="\"refused\": \"$(tr -d '\n' < "$work/refusal" | sed -n 's/.*"code": *"\([^"]*\)".*/\1/p')\""
  else
    echo "released: no answer to \"$2\": $(cat "$work/refusal")" >&2
    exit 1
  fi
  printf '{"as": "%s", "command": "%s", "object": %s%s, %s}\n' "$1" "$2" "$(printf '%s' "$3" | tr -d '\n')" "${4:+, \"first\": true}" "$answer" >> "$asked"
}
# answers ON FILE: what was asked, with what the program's own check of
# the database said once nobody served it, packed into FILE.
answers() {
  "$program" check "$db" > "$work/check" 2>&1 || { echo "released: the check of $tag found a fault:" >&2; cat "$work/check" >&2; exit 1; }
  # What the check says, without where the database was that day.
  sed -i.bak "s|^.*: \\([0-9][0-9]* classes\\)|\\1|" "$work/check"
  {
    printf '{"release": "%s", "commit": "%s", "made": "%s", "on": "%s", "schema": %s, "at": %s,\n' "$tag" "$commit" "$(date -u +%Y-%m-%d)" "$1" "$schema" "$at"
    printf ' "check": "%s",\n' "$(sed 's/\\/\\\\/g; s/"/\\"/g' "$work/check" | sed -e ':a' -e 'N' -e '$!ba' -e 's/\n/\\n/g')"
    printf ' "asked": [\n'
    sed '$!s/$/,/' "$asked"
    printf ']}\n'
  } | gzip -9n > "$2"
}

# postgres_up starts the Postgres of this script in a container, with
# the reader of the sql command (a second user, who may only read), and
# says where the database is: db and serve_more.
serve_more=()
pg_schema="released"
postgres_up() {
  local image="${RELEASED_POSTGRES:-postgres:17}"
  container="$(docker run -d -e POSTGRES_USER=fadodb -e POSTGRES_PASSWORD=fadodb -e POSTGRES_DB=fadodb -p 127.0.0.1::5432 "$image")"
  for _ in $(seq 1 60); do
    docker exec "$container" pg_isready -U fadodb -d fadodb >/dev/null 2>&1 && break
    sleep 1
  done
  # The image starts Postgres twice, and is ready only the second time.
  sleep 2
  docker exec "$container" pg_isready -U fadodb -d fadodb >/dev/null
  port="$(docker port "$container" 5432/tcp | sed -n 's/.*:\([0-9]*\)$/\1/p' | head -1)"
  db="postgres://fadodb:fadodb@127.0.0.1:$port/fadodb?schema=$pg_schema"
  docker exec "$container" psql -q -U fadodb -d fadodb -c "CREATE ROLE released_reader LOGIN PASSWORD 'reader'" >/dev/null
  serve_more=(--sql-reader "postgres://released_reader:reader@127.0.0.1:$port/fadodb")
}

# The names a later release took: one small database for each case, with
# what the program answered about it.
if [ "$on" = names ] || [ "$on" = names-postgres ]; then
  shift 2
  mkdir -p "$data/names"
  [ "$on" = names ] || postgres_up
  plain='"states": {"initial": "open", "list": ["open", "done"], "final": ["done"]}, "transitions": [{"name": "finish", "from": "open", "to": "done"}], "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}'
  for name in "$@"; do
    case "$name" in action-notify | schema-image | class-designrecord | table-designrecord | class-systemapps | table-systemusers | class-systemdocuments | table-systemdocuments | app-system | state-start | guard-table | class-fado-usage | table-fado-told | class-fado-comments | table-fado-passkeys | class-fado-images | class-fado-usage-counts | class-fado) ;;
    *) echo "released: $name is no case; the cases are in the script" >&2; exit 2 ;;
    esac
    dir="$work/$name"
    mkdir -p "$dir"
    [ "$on" = names-postgres ] || db="$dir/names.fado"
    keys="$dir"
    asked="$dir/asked"
    : > "$asked"
    "$program" init "$db" >/dev/null 2>&1
    "$program" user add olga --kind person --name "Olga Nowak" --system administrators --system designers --system content-administrators --system analysts --db "$db" >/dev/null 2>&1
    "$program" key new olga --label names --db "$db" > "$dir/olga.key" 2>/dev/null
    # The actions of a case may call one host, and the rule that names
    # them gives the address of another: each call is refused before
    # anything is sent, and the log keeps that it failed.
    printf '{"outbound": {"hosts": ["hooks.acme.example"]}}\n' > "$dir/settings.json"
    (cd "$dir" && exec "$program" serve "$db" --listen 127.0.0.1:0 --settings "$dir/settings.json" ${serve_more[@]+"${serve_more[@]}"} > "$dir/serve.out" 2> "$dir/serve.err") &
    server=$!
    url=""
    for _ in $(seq 1 100); do
      url="$(sed -n 's/.* at \(http:\/\/127\.0\.0\.1:[0-9]*\)$/\1/p' "$dir/serve.err" "$dir/serve.out" | head -1)"
      [ -z "$url" ] || break
      sleep 0.1
    done
    [ -n "$url" ] || { echo "released: the server of $tag did not say where it listens" >&2; exit 1; }
    export FADODB_URL="$url"
    taken=""
    # say COMMAND OBJECT: a step; the program that refuses one has the
    # name taken already, and the case is not for it.
    say() {
      [ -n "$taken" ] || "$program" exec "$1" "$2" --key-file "$dir/olga.key" > "$dir/answer" 2> "$dir/refusal" || taken="$(tr -d '\n' < "$dir/refusal" | sed -n 's/.*"code": *"\([^"]*\)".*/\1/p')"
    }
    # about CLASS ID...: the questions about a class and its documents.
    about() {
      local class="$1" id
      shift
      ask olga get_class "{\"name\": \"$class\"}"
      ask olga query "{\"class\": \"$class\"}"
      for id in "$@"; do
        ask olga get     "{\"class\": \"$class\", \"id\": \"$id\"}"
        ask olga history "{\"class\": \"$class\", \"id\": \"$id\"}"
        ask olga events  "{\"class\": \"$class\", \"id\": \"$id\"}"
      done
    }
    case "$name" in
    # Two actions in the namespace notify, which ADR-0118 took for the
    # six actions that tell people (v0.11.0): one under a name of its
    # own, and one under the name of one of the six. A rule names both;
    # the first note is sent, so both were queued and refused at their
    # host, and the second waits to be sent.
    action-notify)
      say define_action '{"definition": {"name": "notify.send", "label": "Tell the team", "description": "Posts a line to the channel of the team.",
        "params": {"where": {"type": "text"}, "text": {"type": "text"}}, "returns": {"status": {"type": "number"}},
        "request": {"method": "POST", "url": "where", "body": {"text": "text"}}, "result": {"status": "STATUS"}}}'
      say define_action '{"definition": {"name": "notify.mail", "label": "Mail the desk", "description": "Hands a line to the mail program of the front desk.",
        "params": {"where": {"type": "text"}, "desk": {"type": "text"}, "line": {"type": "text"}}, "returns": {"status": {"type": "number"}},
        "request": {"method": "POST", "url": "where", "body": {"desk": "desk", "line": "line"}}, "result": {"status": "STATUS"}}}'
      say define_class '{"definition": {"name": "Note", "title": "what", "variables": {"what": {"type": "text", "required": true}, "told": {"type": "number"}},
        "states": {"initial": "open", "list": ["open", "sent", "closed"], "final": ["closed"]},
        "transitions": [{"name": "send", "from": "open", "to": "sent"}, {"name": "close", "from": "sent", "to": "closed"}],
        "rules": [{"on": "transition", "name": "send", "do": [
          {"action": "notify.send", "args": {"where": "\"https://elsewhere.acme.example/team\"", "text": "what"}, "into": {"told": "status"}},
          {"action": "notify.mail", "args": {"where": "\"https://elsewhere.acme.example/desk\"", "desk": "\"front\"", "line": "what"}}]}],
        "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}'
      say create '{"class": "Note", "id": "N-1", "values": {"what": "The ramp is free on Friday."}}'
      say transition '{"class": "Note", "id": "N-1", "transition": "send"}'
      say drain '{}'
      say create '{"class": "Note", "id": "N-2", "values": {"what": "The depot closes at four."}}'
      if [ -z "$taken" ]; then
        ask olga get_action '{"name": "notify.send"}'
        ask olga get_action '{"name": "notify.mail"}'
        ask olga definitions '{"what": "action", "name": "notify.send"}'
        ask olga definitions '{"what": "action", "name": "notify.mail"}'
        about Note N-1 N-2
        ask olga outbox '{}'
      fi ;;
    # A schema named Image, which ADR-0113 took for the schema of a
    # picture (v0.11.0): a class with an object of it, a list of them and
    # a formula that reads one, and a file beside them.
    schema-image)
      say define_schema '{"definition": {"name": "Image", "fields": {"url": "text", "caption": "text", "stars": "int"}, "presentation": {"title": "caption", "subtitle": "url"}}}'
      say define_class "{\"definition\": {\"name\": \"Card\", \"title\": \"front.caption\", \"variables\": {\"front\": {\"type\": \"object\", \"schema\": \"Image\"}, \"more\": {\"type\": \"rows\", \"schema\": \"Image\"}, \"scan\": {\"type\": \"object\", \"schema\": \"File\"}, \"best\": {\"formula\": \"front.stars >= 4\"}}, $plain}}"
      say create '{"class": "Card", "id": "C-1", "values": {"front": {"url": "https://acme.example/a.png", "caption": "The front", "stars": 5},
        "more": [{"url": "https://acme.example/b.png", "caption": "The back", "stars": 2}, {"url": "https://acme.example/c.png", "caption": "The side", "stars": 3}]}}'
      say set '{"class": "Card", "id": "C-1", "values": {"front": {"url": "https://acme.example/a2.png", "caption": "The front, again", "stars": 3}}}'
      say create '{"class": "Card", "id": "C-2", "values": {"front": {"url": "https://acme.example/d.png", "caption": "Another", "stars": 4}}}'
      if [ -z "$taken" ]; then
        "$program" file put "$story/paper.txt" --class Card --id C-2 --variable scan --key-file "$dir/olga.key" > "$dir/answer" 2> "$dir/refusal" \
          || { echo "released: $tag refused the file: $(cat "$dir/refusal")" >&2; exit 1; }
        ask olga get_schema '{"name": "Image"}'
        ask olga definitions '{"what": "schema", "name": "Image"}'
        about Card C-1 C-2
        ask olga query '{"class": "Card", "where": "front.stars >= 4"}'
      fi ;;
    # A class named DesignRecord, which ADR-0114 took for the class of
    # design records (v0.11.0).
    class-designrecord)
      say define_class "{\"definition\": {\"name\": \"DesignRecord\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "DesignRecord", "id": "D-1", "values": {"what": "A record of our own."}}'
      [ -n "$taken" ] || about DesignRecord D-1 ;;
    # A table named DesignRecord: the engine brings its class of that
    # name only to a database that holds neither a class nor a table of
    # the name (ADR-0114, item 16).
    table-designrecord)
      say define_table '{"definition": {"name": "DesignRecord", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "DesignRecord", "rows": [{"code": "a", "what": "A record of our own."}]}'
      if [ -z "$taken" ]; then
        ask olga get_table '{"name": "DesignRecord"}'
        ask olga table_rows '{"table": "DesignRecord"}'
      fi ;;
    # A class and a table named SystemDocuments, the system table that
    # ADR-0135 added (v0.11.0).
    class-systemdocuments)
      say define_class "{\"definition\": {\"name\": \"SystemDocuments\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "SystemDocuments", "id": "S-1", "values": {"what": "A paper of the system department."}}'
      [ -n "$taken" ] || about SystemDocuments S-1 ;;
    table-systemdocuments)
      say define_table '{"definition": {"name": "SystemDocuments", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "SystemDocuments", "rows": [{"code": "a", "what": "A paper of the system department."}]}'
      if [ -z "$taken" ]; then
        ask olga get_table '{"name": "SystemDocuments"}'
        ask olga table_rows '{"table": "SystemDocuments"}'
      fi ;;
    # A guard that looks in a table, which v0.7.0 took and every release
    # from v0.8.0 on refuses in a new definition: a rule of the engine
    # that came later, as a name does.
    guard-table)
      say define_table '{"definition": {"name": "Rates", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "Rates", "rows": [{"code": "a", "what": "known"}]}'
      say define_class '{"definition": {"name": "Deal", "variables": {"code": {"type": "text"}}, "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]}, "transitions": [{"name": "finish", "from": "open", "to": "done", "guard": "NOT ISBLANK(LOOKUP(Rates, what, code = THIS.code))"}], "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}}'
      say create '{"class": "Deal", "id": "D-1", "values": {"code": "a"}}'
      say transition '{"class": "Deal", "id": "D-1", "transition": "finish"}'
      say create '{"class": "Deal", "id": "D-2", "values": {"code": "a"}}'
      say create '{"class": "Deal", "id": "D-3", "values": {"code": "z"}}'
      if [ -z "$taken" ]; then
        about Deal D-1 D-2 D-3
        ask olga transitions '{"class": "Deal", "id": "D-2"}'
        ask olga transitions '{"class": "Deal", "id": "D-3"}'
      fi ;;
    # A class and a table with the name of a table of the engine's own
    # that a later release added: fado_usage and fado_told (v0.11.0).
    # The view of each has the name the engine's table is to have.
    class-fado-usage)
      say define_class "{\"definition\": {\"name\": \"fado_usage\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "fado_usage", "id": "U-1", "values": {"what": "How the depot uses its ramps."}}'
      [ -n "$taken" ] || about fado_usage U-1 ;;
    table-fado-told)
      say define_table '{"definition": {"name": "fado_told", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "fado_told", "rows": [{"code": "a", "what": "What the fado singer told."}]}'
      if [ -z "$taken" ]; then
        ask olga get_table '{"name": "fado_told"}'
        ask olga table_rows '{"table": "fado_told"}'
      fi ;;
    # The same from the first release whose databases are brought up:
    # fado_comments and fado_passkeys are the engine's since v0.8.0.
    class-fado-comments)
      say define_class "{\"definition\": {\"name\": \"fado_comments\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "fado_comments", "id": "C-1", "values": {"what": "What the audience said of the first song."}}'
      say create '{"class": "fado_comments", "id": "C-2", "values": {"what": "And of the second."}}'
      say set '{"class": "fado_comments", "id": "C-2", "values": {"what": "And of the second, at length."}}'
      say transition '{"class": "fado_comments", "id": "C-1", "transition": "finish"}'
      [ -n "$taken" ] || about fado_comments C-1 C-2 ;;
    table-fado-passkeys)
      say define_table '{"definition": {"name": "fado_passkeys", "columns": {"code": "text", "what": "text"}, "key": ["code"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "fado_passkeys", "rows": [{"code": "a", "what": "The key in which the fado is sung."}, {"code": "b", "what": "And the key it passes to."}]}'
      if [ -z "$taken" ]; then
        ask olga get_table '{"name": "fado_passkeys"}'
        ask olga table_rows '{"table": "fado_passkeys"}'
      fi ;;
    # A class named as the table where the engine keeps what it measured
    # of each picture (ADR-0113, v0.11.0).
    class-fado-images)
      say define_class "{\"definition\": {\"name\": \"fado_images\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "fado_images", "id": "I-1", "values": {"what": "The singer under the lamp."}}'
      [ -n "$taken" ] || about fado_images I-1 ;;
    # A class whose own view and the view of one of its lists each have
    # the name of a table the engine added: fado_usage and
    # fado_usage_counts (v0.11.0).
    class-fado-usage-counts)
      say define_class "{\"definition\": {\"name\": \"fado_usage\", \"variables\": {\"what\": {\"type\": \"text\"}, \"counts\": {\"type\": \"rows\", \"schema\": {\"ramp\": \"text\", \"times\": \"int\"}}}, $plain}}"
      say create '{"class": "fado_usage", "id": "U-1", "values": {"what": "How the depot uses its ramps.", "counts": [{"ramp": "north", "times": 4}, {"ramp": "south", "times": 9}]}}'
      say set '{"class": "fado_usage", "id": "U-1", "values": {"counts": [{"ramp": "north", "times": 5}, {"ramp": "south", "times": 9}, {"ramp": "east", "times": 1}]}}'
      say create '{"class": "fado_usage", "id": "U-2", "values": {"what": "And its gates."}}'
      say transition '{"class": "fado_usage", "id": "U-2", "transition": "finish"}'
      [ -n "$taken" ] || about fado_usage U-1 U-2 ;;
    # A class named Fado: its own view meets nothing, and the view of
    # its list usage has the name of the engine's table fado_usage.
    class-fado)
      say define_class "{\"definition\": {\"name\": \"Fado\", \"variables\": {\"what\": {\"type\": \"text\"}, \"usage\": {\"type\": \"rows\", \"schema\": {\"house\": \"text\", \"nights\": \"int\"}}}, $plain}}"
      say create '{"class": "Fado", "id": "F-1", "values": {"what": "Sung in Alfama.", "usage": [{"house": "the old one", "nights": 3}, {"house": "the new one", "nights": 2}]}}'
      say create '{"class": "Fado", "id": "F-2", "values": {"what": "Sung in Mouraria."}}'
      say transition '{"class": "Fado", "id": "F-2", "transition": "finish"}'
      [ -n "$taken" ] || about Fado F-1 F-2 ;;
    # A class and a table with the name of a system table, which
    # ADR-0092 took (v0.8.0).
    class-systemapps)
      say define_class "{\"definition\": {\"name\": \"SystemApps\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "SystemApps", "id": "S-1", "values": {"what": "An app of the system department."}}'
      [ -n "$taken" ] || about SystemApps S-1 ;;
    table-systemusers)
      say define_table '{"definition": {"name": "SystemUsers", "columns": {"login": "text", "desk": "text"}, "key": ["login"], "access": {"read": "TRUE", "write": "TRUE"}}}'
      say import_rows '{"table": "SystemUsers", "rows": [{"login": "ann", "desk": "4"}]}'
      if [ -z "$taken" ]; then
        ask olga get_table '{"name": "SystemUsers"}'
        ask olga table_rows '{"table": "SystemUsers"}'
      fi ;;
    # An app named System, which ADR-0092 took for the engine's own app
    # (v0.8.0); a database that had one keeps its words.
    app-system)
      say define_app '{"definition": {"name": "System", "label": "The system department"}}'
      say define_class "{\"definition\": {\"name\": \"Ticket\", \"app\": \"System\", \"variables\": {\"what\": {\"type\": \"text\"}}, $plain}}"
      say create '{"class": "Ticket", "id": "T-1", "values": {"what": "A new screen."}}'
      if [ -z "$taken" ]; then
        ask olga get_app '{"name": "System"}'
        about Ticket T-1
      fi ;;
    # A state named start and transitions named create and save, the
    # words ADR-0131 took for the making of a document and the save that
    # stays (after v0.11.0): with a line of who may take each, and the
    # rights of the state start.
    state-start)
      say define_class '{"definition": {"name": "Run", "variables": {"what": {"type": "text"}, "note": {"type": "text"}}, "states": {"initial": "start", "list": ["start", "open", "done"], "final": ["done"]}, "transitions": [{"name": "create", "from": "start", "to": "open"}, {"name": "save", "from": "open", "to": "open"}, {"name": "finish", "from": "open", "to": "done"}], "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"create": "TRUE", "save": "TRUE"}}, "rights": {"start": {"note": {"write": "FALSE"}}}}}'
      say create '{"class": "Run", "id": "R-1", "values": {"what": "first"}}'
      say transition '{"class": "Run", "id": "R-1", "transition": "create"}'
      say transition '{"class": "Run", "id": "R-1", "transition": "save", "values": {"what": "second"}}'
      say create '{"class": "Run", "id": "R-2", "values": {"what": "waits at start"}}'
      if [ -z "$taken" ]; then
        about Run R-1 R-2
        ask olga transitions '{"class": "Run", "id": "R-1"}'
        ask olga transitions '{"class": "Run", "id": "R-2"}'
      fi ;;
    esac
    if [ -z "$taken" ]; then
      ask olga list_classes '{}'
      ask olga list_schemas '{}'
      ask olga list_tables '{}'
      ask olga list_actions '{}'
      ask olga list_apps '{}'
    fi
    at="$(date -u +%s)"
    kill "$server"
    wait "$server" 2>/dev/null || true
    server=""
    if [ -n "$taken" ]; then
      echo "released: $tag has no case $name: the program refuses it with $taken"
      continue
    fi
    if [ "$on" = names-postgres ]; then
      answers postgres "$data/names/$tag.$name.postgres.answers.json.gz"
      docker exec "$container" pg_dump -U fadodb -d fadodb --schema="$pg_schema" --inserts --no-owner --no-privileges | gzip -9n > "$data/names/$tag.$name.postgres.sql.gz"
      # The next case begins with no schema, as this one did.
      docker exec "$container" psql -q -U fadodb -d fadodb -c "DROP SCHEMA $pg_schema CASCADE" >/dev/null
      echo "released: wrote $data/names/$tag.$name.postgres.sql.gz and its answers"
      continue
    fi
    if [ -s "$db-wal" ]; then
      echo "released: the server of $tag left a log beside the file: the file alone is not the database" >&2
      exit 1
    fi
    answers file "$data/names/$tag.$name.answers.json.gz"
    gzip -9n < "$db" > "$data/names/$tag.$name.fado.gz"
    echo "released: wrote $data/names/$tag.$name.fado.gz and its answers"
  done
  exit 0
fi

# Where the database is: a file, or a schema of a Postgres in a
# container of this script's own.
if [ "$on" = postgres ]; then
  postgres_up
  out="$data/$tag.postgres"
else
  db="$work/story.fado"
  out="$data/$tag"
fi

# has COMMAND: whether the program has the command.
"$program" exec help > "$work/commands" 2>&1 || true
has() { grep -q "^  $1 " "$work/commands"; }

# On the machine that holds the database: the database, its users and
# a key for each, before anybody serves it.
keys="$work/keys"
mkdir -p "$keys"
"$program" init "$db" >/dev/null 2>&1
user() { # user ID KIND NAME [--group G | --system G]...
  local id="$1" kind="$2" name="$3"
  shift 3
  "$program" user add "$id" --kind "$kind" --name "$name" "$@" --db "$db" >/dev/null 2>&1
  "$program" key new "$id" --label story --db "$db" > "$keys/$id.key" 2>/dev/null
}
user olga    person  "Olga Nowak"  --system administrators --system designers --system content-administrators --system analysts
user ann     person  "Ann Lee"     --group sales
user ben     person  "Ben Ortiz"   --group finance
user marta   person  "Marta Silva" --system analysts
user robot   agent   "Ann's assistant" --group sales
user bank-in service "The bank's notices" --group payments

# The server. The one action of the story that calls out may call one
# host, and the address its connection holds is another: the engine
# refuses the call before anything is sent, so the action is dead at
# once, the log keeps that it failed, and nothing leaves the machine.
mkdir -p "$work/secrets/webhook"
printf 'https://elsewhere.acme.example/in' > "$work/secrets/webhook/url"
printf 'the-signing-key-of-the-story' > "$work/secrets/webhook/signing_key"
mkdir -p "$work/secrets/bank"
printf 'the-key-the-bank-signs-with' > "$work/secrets/bank/signing_key"
printf '{"outbound": {"connections": {"webhook": ["hooks.acme.example"]}}, "inbound": {}}\n' > "$work/settings.json"
(cd "$work" && exec "$program" serve "$db" --listen 127.0.0.1:0 --settings "$work/settings.json" --secrets-dir "$work/secrets" ${serve_more[@]+"${serve_more[@]}"} > "$work/serve.out" 2> "$work/serve.err") &
server=$!
url=""
for _ in $(seq 1 100); do
  url="$(sed -n 's/.* at \(http:\/\/127\.0\.0\.1:[0-9]*\)$/\1/p' "$work/serve.err" "$work/serve.out" | head -1)"
  [ -z "$url" ] || break
  kill -0 "$server" 2>/dev/null || { cat "$work/serve.err" >&2; exit 1; }
  sleep 0.1
done
[ -n "$url" ] || { echo "released: the server of $tag did not say where it listens" >&2; cat "$work/serve.err" >&2; exit 1; }
export FADODB_URL="$url"

# say WHO COMMAND OBJECT: a step of the story. A step the program
# refuses ends the script: the story is what was done, not what was tried.
say() {
  if ! "$program" exec "$2" "$3" --key-file "$keys/$1.key" > "$work/answer" 2> "$work/refusal"; then
    echo "released: $tag refused the step \"$2\" of $1: $(cat "$work/refusal")" >&2
    echo "  $3" >&2
    exit 1
  fi
}
# def WHO COMMAND FILE: a step that defines what a file of the story holds.
def() {
  if ! "$program" exec "$2" --from "definition=$story/$3" --key-file "$keys/$1.key" > "$work/answer" 2> "$work/refusal"; then
    echo "released: $tag refused to $2 $3: $(cat "$work/refusal")" >&2
    exit 1
  fi
}
# member NAME: the last text member of that name in the last answer.
member() { tr -d '\n' < "$work/answer" | sed -n "s/.*\"$1\": *\"\([^\"]*\)\".*/\1/p"; }

# --- The story -----------------------------------------------------------

# pause lets a second pass, so that the moments of the story differ.
pause() { sleep 1.1; }

# The groups the users brought are given their words, one is made and
# removed, a user is made through the server, and a key is revoked.
say olga set_group    '{"name": "sales", "label": "Sales", "description": "Who writes the invoices."}'
say olga set_group    '{"name": "finance", "label": "Finance", "description": "Who approves the invoices and records the payments."}'
say olga set_group    '{"name": "finance", "label": "Finance and treasury"}'
say olga create_group '{"name": "interns", "label": "Interns"}'
say olga remove_group '{"name": "interns"}'
say olga create_user  '{"id": "carl", "kind": "person", "name": "Carl Berg", "email": "carl@acme.example", "groups": ["sales"]}'
say olga set_user     '{"id": "carl", "name": "Carl Berg-Olsen", "groups": ["sales", "finance"]}'
say olga create_key   '{"user": "carl", "label": "old laptop", "expires": "2030-12-31"}'
say olga revoke_key   "{\"key\": \"$(member id)\"}"
say olga create_key   '{"user": "carl", "label": "new laptop"}'
if has create_password_link; then
  say olga create_password_link '{"user": "carl"}'
fi

pause
# The definitions: an app, a schema, two tables with rows, an action
# that calls out, the classes, words in Polish and a way in for the bank.
def olga define_app    billing.app.json
def olga define_schema depot.schema.json
def olga define_table  rates.table.json
def olga define_table  posted.table.json
say ben  import_rows   '{"table": "Rates", "rows": [
  {"currency": "EUR", "day": "2026-11-12", "rate": "4.2500", "source": "NBP"},
  {"currency": "EUR", "day": "2026-11-13", "rate": "4.2700", "source": "NBP"},
  {"currency": "USD", "day": "2026-11-13", "rate": "3.9000", "source": "NBP"},
  {"currency": "GBP", "day": "2026-11-13", "rate": "4.9100", "source": "typed"}]}'
say ben  import_rows   '{"table": "Rates", "rows": [{"currency": "EUR", "day": "2026-11-13", "rate": "4.2711", "source": "NBP, corrected"}]}'
say ben  delete_rows   '{"table": "Rates", "keys": [{"currency": "GBP", "day": "2026-11-13"}]}'
def olga define_action tell.action.json
def olga define_class  receipt.json
def olga define_class  invoice.1.json
# The purchase moves by itself when its guard holds. A release up to
# v0.10.0 writes such a transition without a name; from v0.11.0 on every
# transition has one, and says "automatic". The story is told in the
# words the program takes.
purchase="purchase.json"
"$program" class check "$story/$purchase" "$story/approval.json" >/dev/null 2>&1 || purchase="purchase.named.json"
"$program" exec define_classes "{\"definitions\": [$(cat "$story/$purchase"), $(cat "$story/approval.json")]}" --key-file "$keys/olga.key" > "$work/answer" 2> "$work/refusal" \
  || { echo "released: $tag refused the classes Purchase and Approval: $(cat "$work/refusal")" >&2; exit 1; }
def olga define_class  request.json
def olga define_words  invoice.pl.words.json
def olga define_inlet  bank.paid.inlet.json

# Ann's assistant acts for her while a substitution says so.
say ann create '{"class": "Substitution", "id": "SUB-1", "values": {"by": "robot", "classes": ["Invoice"]}}'

pause
# An invoice from its draft to its payment. The submit is sent twice
# with one key and makes one commit. The approval writes a row of the
# table Posted and queues the action that calls out, which fails; the
# payment creates the receipt through the outbox.
say ann create '{"class": "Invoice", "id": "INV-001", "key": "story-create-inv-001", "business_date": "2026-11-13", "values": {
  "customer": "acme", "issued": "2026-11-13", "net": "1200.00 EUR", "discount": "0.10", "urgent": true,
  "lines": [{"sku": "TILE-30", "qty": 40, "price": "20.00 EUR"}, {"sku": "GROUT-5", "qty": 8, "price": "37.50 EUR"}, {"sku": "TROWEL", "qty": 2, "price": "50.00 EUR"}],
  "ship_from": {"code": "GDY", "city": "Gdynia", "capacity": 1200},
  "tags": ["tiles", "first order"]}}'
say ann set '{"class": "Invoice", "id": "INV-001", "values": {"note": "Zażółć gęślą jaźń: the customer pays by transfer, \"at once\".", "net": "1250.00 EUR"}}'
say ann transition '{"class": "Invoice", "id": "INV-001", "transition": "submit", "key": "story-submit-inv-001"}'
say ann transition '{"class": "Invoice", "id": "INV-001", "transition": "submit", "key": "story-submit-inv-001"}'
say ben transition '{"class": "Invoice", "id": "INV-001", "transition": "approve", "business_date": "2026-11-14"}'
say olga drain '{}'
say ben transition '{"class": "Invoice", "id": "INV-001", "transition": "pay", "values": {}}'
say olga drain '{}'
say ben transition '{"class": "Receipt", "id": "R-INV-001", "transition": "send"}'

pause
# A draft that holds a file, is changed, has a value put back to its
# default and its currency changed, which a rule answers with a note.
say ann create '{"class": "Invoice", "id": "INV-002", "values": {"customer": "bolt", "currency": "USD", "issued": "2026-11-13", "net": "80.10 USD",
  "lines": [{"sku": "BOLT-M8", "qty": 1000, "price": "0.08 USD"}]}}'
"$program" file put "$story/paper.txt" --class Invoice --id INV-002 --variable paper --key-file "$keys/ann.key" > "$work/answer" 2> "$work/refusal" \
  || { echo "released: $tag refused the file: $(cat "$work/refusal")" >&2; exit 1; }
say ann set   '{"class": "Invoice", "id": "INV-002", "values": {"discount": "0.25", "tags": ["bolts"]}}'
say ann reset '{"class": "Invoice", "id": "INV-002", "variables": ["discount"]}'
say ann set   '{"class": "Invoice", "id": "INV-002", "values": {"currency": "EUR"}}'

# A draft that is deleted: its history and its events stay.
say ann create '{"class": "Invoice", "id": "INV-003", "values": {"customer": "cord", "net": "15.00 EUR"}}'
say ann set    '{"class": "Invoice", "id": "INV-003", "values": {"note": "A mistake."}}'
say ann delete '{"class": "Invoice", "id": "INV-003"}'

pause
# Three moved together: the one whose guard does not hold stays. A content administrator then changes one past the
# rule, with a reason, and reads it past the rule. Finance writes its
# receipt by hand and then pays it: the rule's own receipt is refused as
# a second one, so that action is dead and the log keeps that it failed.
# The invoice is final before the class changes.
say ann create '{"class": "Invoice", "id": "INV-004", "values": {"customer": "dune", "issued": "2026-11-12", "net": "500.00 EUR"}}'
say ann create '{"class": "Invoice", "id": "INV-005", "values": {"customer": "elm", "issued": "2026-11-13", "net": "75.50 EUR", "discount": "0.50"}}'
say ann create '{"class": "Invoice", "id": "INV-006", "values": {"customer": "fern", "net": "0.00 EUR"}}'
say ann  transition_many '{"class": "Invoice", "transition": "submit", "ids": ["INV-004", "INV-005", "INV-006"]}'
say olga set '{"class": "Invoice", "id": "INV-004", "values": {"note": "The customer asked for another address."}, "reason": "The customer called finance after the invoice was submitted."}'
say olga get '{"class": "Invoice", "id": "INV-004", "reason": "To see that the change is there."}'
say ben  create '{"class": "Receipt", "id": "R-INV-004", "values": {"invoice": "INV-004", "amount": "500.00 EUR"}}'
say ben  transition '{"class": "Invoice", "id": "INV-004", "transition": "approve"}'
say ben  transition '{"class": "Invoice", "id": "INV-004", "transition": "pay"}'
say olga drain '{}'
say ann  transition '{"class": "Invoice", "id": "INV-005", "transition": "withdraw"}'

# The assistant writes one for Ann, and one waits to be approved.
say robot create '{"class": "Invoice", "id": "INV-007", "for": "ann", "values": {"customer": "gale", "issued": "2026-11-13", "net": "310.00 EUR"}}'
say ann create   '{"class": "Invoice", "id": "INV-008", "values": {"customer": "hart", "issued": "2026-11-12", "net": "990.00 EUR", "discount": "0.05"}}'
say ann transition '{"class": "Invoice", "id": "INV-008", "transition": "submit"}'

pause
# The class changes twice. The documents alive at the second version are
# brought to it; nobody migrates after the third, so the database holds
# documents that three versions of the class computed.
def olga define_class invoice.2.json
say olga migrate '{"class": "Invoice"}'
say ann set '{"class": "Invoice", "id": "INV-007", "values": {"fee": "12.00 EUR"}}'
def olga define_class invoice.3.json
say ann create '{"class": "Invoice", "id": "INV-009", "values": {"customer": "iris", "issued": "2026-11-13", "net": "42.00 EUR", "fee": "3.00 EUR", "order_no": "PO-77"}}'

pause
# Two purchases that need two approvals: one gets them, one is refused.
say ann create     '{"class": "Purchase", "id": "P-001", "values": {"number": "2026/001", "amount": "4000.00 PLN", "approvers": ["ann", "ben"]}}'
say ann transition '{"class": "Purchase", "id": "P-001", "transition": "submit"}'
say olga drain '{}'
say ann transition '{"class": "Approval", "id": "P-001-ann", "transition": "grant", "values": {}}'
say ben transition '{"class": "Approval", "id": "P-001-ben", "transition": "grant"}'
say olga drain '{}'
say ben create     '{"class": "Purchase", "id": "P-002", "values": {"number": "2026/002", "amount": "125000.00 PLN", "approvers": ["ann", "carl"], "needed": 1}}'
say ben transition '{"class": "Purchase", "id": "P-002", "transition": "submit"}'
say olga drain '{}'
say ann transition '{"class": "Approval", "id": "P-002-ann", "transition": "refuse"}'
say olga drain '{}'

# A request that waits: its reminder and its deadline are still to come.
say ben create '{"class": "Request", "id": "Q-001", "values": {"subject": "Which depot do you collect from?", "deadline": "2031-03-31", "asked_at": "2026-11-13 09:30:00"}}'
say ben create '{"class": "Request", "id": "Q-002", "values": {"subject": "Do you need a pallet jack?", "deadline": "2031-06-30"}}'
say ann transition '{"class": "Request", "id": "Q-002", "transition": "answer"}'
# Two made in one commit, with ids the engine gives them.
say ann create_many '{"class": "Request", "documents": [
  {"values": {"subject": "When do you open on Saturdays?", "deadline": "2031-01-31"}},
  {"values": {"subject": "Is the ramp free on Friday?", "deadline": "2031-02-28", "reminders": 2}}]}'

# What a later release has more.
if has comment; then
  say ben comment '{"class": "Invoice", "id": "INV-008", "text": "I will approve it on Monday."}'
  say ann comment '{"class": "Invoice", "id": "INV-002", "text": "Waiting for the order on paper."}'
  thread="$(member comment_id)"
  if has resolve; then
    say ben comment "{\"class\": \"Invoice\", \"id\": \"INV-002\", \"text\": \"It came by post today.\", \"reply_to\": \"$thread\"}"
    say ann resolve "{\"class\": \"Invoice\", \"id\": \"INV-002\", \"thread\": \"$thread\", \"text\": \"Thank you.\"}"
  fi
fi
if has create_invitation; then
  say olga create_invitation '{"user": "carl"}'
fi

pause
# --- What the program answers about the database ---------------------------

asked="$work/asked"
: > "$asked"
at="$(date -u +%s)"

# The statements of an analyst and a read past a rule write to the log
# of reads, so they are asked before the log is.
for view in Invoice Invoice_history Invoice_events Invoice_lines Receipt Purchase Approval Request Rates Posted; do
  ask marta sql "{\"statement\": \"SELECT * FROM \\\"$view\\\" ORDER BY 1, 2\"}"
done
ask olga get '{"class": "Invoice", "id": "INV-001", "reason": "The yearly review of paid invoices."}'

# Every document: as it stands, every version it had, every event.
documents() { # documents WHO CLASS ID...
  local who="$1" class="$2" id
  shift 2
  ask "$who" query "{\"class\": \"$class\"}"
  ask "$who" count "{\"class\": \"$class\"}"
  for id in "$@"; do
    ask "$who" get     "{\"class\": \"$class\", \"id\": \"$id\"}"
    ask "$who" history "{\"class\": \"$class\", \"id\": \"$id\"}"
    ask "$who" events  "{\"class\": \"$class\", \"id\": \"$id\"}"
  done
}
documents ben Invoice INV-001 INV-002 INV-003 INV-004 INV-005 INV-006 INV-007 INV-008 INV-009
documents ben Receipt R-INV-001 R-INV-004
documents ann Purchase P-001 P-002
documents ann Approval P-001-ann P-001-ben P-002-ann P-002-carl
documents ben Request Q-001 Q-002
documents ann Substitution SUB-1
# What the rules of the class let each caller see and do.
ask ann   get         '{"class": "Invoice", "id": "INV-001"}'
ask marta get         '{"class": "Invoice", "id": "INV-001"}'
ask ann   query       '{"class": "Invoice", "where": "total > 100 AND STATE() <> \"paid\"", "order": ["-total"], "fields": ["customer", "total"]}'
ask ben   transitions '{"class": "Invoice", "id": "INV-008"}'
ask ann   transitions '{"class": "Invoice", "id": "INV-008"}'
ask ben   version     '{"class": "Invoice", "id": "INV-001", "version": 2}'
ask robot get         '{"class": "Invoice", "id": "INV-007", "for": "ann"}'
ask robot get         '{"class": "Purchase", "id": "P-001", "for": "ann"}'
if has comments; then
  ask ben comments '{"class": "Invoice", "id": "INV-008"}'
  ask ann comments '{"class": "Invoice", "id": "INV-002"}'
fi

# What waits, where a value comes from, and how the documents moved.
ask ben due '{"class": "Request"}'
if has waiting; then
  ask ben waiting '{}'
  ask ann waiting '{}'
fi
if has lineage; then
  ask ben lineage '{"class": "Invoice", "id": "INV-001", "variable": "total"}'
  ask ben lineage '{"class": "Invoice", "id": "INV-001", "variable": "rate"}'
fi
if has throughput; then
  ask ben throughput '{"class": "Invoice"}'
fi
if has paths; then
  ask ben paths '{"class": "Invoice"}'
fi

# The tables and the queue.
ask ann  table_rows '{"table": "Rates"}'
ask ann  table_rows '{"table": "Posted"}'
if has row_history; then
  ask ben row_history '{"table": "Rates", "key": {"currency": "EUR", "day": "2026-11-13"}}'
fi
ask olga outbox '{}'
ask olga check_blobs '{}'

# The definitions, and every version of each.
ask olga list_apps '{}'
ask olga list_classes '{}'
ask olga list_schemas '{}'
ask olga list_tables '{}'
ask olga list_actions '{}'
ask olga list_inlets '{}'
ask olga list_words '{}'
ask olga get_app '{"name": "Billing"}'
ask olga get_schema '{"name": "Depot"}'
ask olga get_action '{"name": "customer.tell"}'
ask olga get_inlet '{"name": "bank.paid"}'
ask olga get_words '{"class": "Invoice", "language": "pl"}'
for class in Invoice Receipt Purchase Approval Request; do
  ask olga get_class "{\"name\": \"$class\"}"
  ask olga definitions "{\"what\": \"class\", \"name\": \"$class\"}"
done
for table in Rates Posted; do
  ask olga get_table "{\"name\": \"$table\"}"
  ask olga definitions "{\"what\": \"table\", \"name\": \"$table\"}"
done
ask olga definitions '{"what": "app", "name": "Billing"}'
ask olga definitions '{"what": "schema", "name": "Depot"}'
ask olga definitions '{"what": "action", "name": "customer.tell"}'
ask olga definitions '{"what": "inlet", "name": "bank.paid"}'
ask olga definitions '{"what": "words", "name": "class/Invoice/pl"}'

# The users, the groups and the keys.
ask olga list_users '{}'
ask olga list_groups '{}'
for id in olga ann ben marta robot bank-in carl; do
  ask olga get_user "{\"id\": \"$id\"}"
  ask olga list_keys "{\"user\": \"$id\"}"
  ask olga user_changes "{\"id\": \"$id\"}"
done
for name in sales finance interns; do
  ask olga group_changes "{\"name\": \"$name\"}"
done

# The logs, last; whoever asks again asks them first.
ask olga reads '{}' first
if has refusals; then
  ask olga refusals '{}' first
fi
if has log; then
  ask olga log '{"limit": 1000}' first
fi
ask olga sign_ins '{}' first
if has check_log; then
  ask olga check_log '{}' first
fi

# The server has done its part: it is stopped, and the program checks
# the database as an operator would, with nobody serving it.
kill "$server"
wait "$server" 2>/dev/null || true
server=""
if [ "$on" = file ] && [ -s "$db-wal" ]; then
  echo "released: the server of $tag left a log beside the file: the file alone is not the database" >&2
  exit 1
fi
answers "$on" "$out.answers.json.gz"

if [ "$on" = postgres ]; then
  docker exec "$container" pg_dump -U fadodb -d fadodb --schema="$pg_schema" --inserts --no-owner --no-privileges | gzip -9n > "$out.sql.gz"
  echo "released: wrote $out.sql.gz and $out.answers.json.gz"
else
  gzip -9n < "$db" > "$out.fado.gz"
  echo "released: wrote $out.fado.gz and $out.answers.json.gz"
fi
