#!/bin/bash
# run.sh TREE STORY OUT
# Gives one story of this folder to a Claude Code agent that works
# through a fresh fadodb server, then scores what it built. Everything
# it makes lives under OUT; the server is stopped at the end.
#
# The agent has three turns: the story; "Yes, as you propose. Build it
# now."; then, after the administrator's part of the hand-over, played
# by handover.py, the status question: it files one case as in its plan and
# says where it stands and whom it waits for, which the score checks
# against the data.
#
#   READS   files: the agent may read the skills and the manual of TREE
#           (a checkout of fadodb, the one before a change or the one
#           after it) and use the server's tools; door: the server's
#           tools alone, as an agent that reaches a server from Claude
#           Desktop, ChatGPT or Copilot (default: files)
#   CLAUDE  the claude program (default: claude)
#   FADODB  the fadodb program (default: fadodb)
#   SCORE   the score program, built from ./score (default: story-score)
#   TURN    the seconds each turn may take (default: 1200)
set -uo pipefail
TREE=$1; STORY=$2; OUT=$3
HERE=$(cd "$(dirname "$0")" && pwd)
CLAUDE=${CLAUDE:-claude}
FADODB=${FADODB:-fadodb}
SCORE=${SCORE:-story-score}
TURN=${TURN:-1200}
READS=${READS:-files}
mkdir -p "$OUT"
cd "$OUT"

# The folder the agent works in: with READS=files the skills, the
# manual and the examples of TREE, nothing else; with READS=door empty.
mkdir -p read
if [ "$READS" = files ]; then
  cp -r "$TREE/skills" "$TREE/docs" "$TREE/examples" read/
  TOOLS=("Read" "Glob" "Grep" "mcp__fadodb")
  DENY=("Bash" "Write" "Edit" "WebFetch" "WebSearch")
  LEAD="You build business applications on a FadoDB server through the fadodb tools. Before you design anything, read read/skills/fadodb-design/SKILL.md and follow it; the manual is under read/docs/manual. The person writes:"
else
  TOOLS=("mcp__fadodb")
  DENY=("Bash" "Read" "Glob" "Grep" "Write" "Edit" "WebFetch" "WebSearch")
  LEAD="You build business applications on a FadoDB server through the fadodb tools. The person writes:"
fi

# The server: a fresh database with the seed, an administrator, and the agent, a designer.
DB=$OUT/story.fado
"$FADODB" init "$DB" >/dev/null 2>&1
"$FADODB" user add setup --kind service --system administrators --system designers --group hr --db "$DB" >/dev/null
"$FADODB" user add story-agent --kind agent --system designers --db "$DB" >/dev/null
SETUP_KEY=$("$FADODB" key new setup --label setup --db "$DB" 2>/dev/null | grep -o "fado_[A-Za-z0-9_-]*" | head -1)
AGENT_KEY=$("$FADODB" key new story-agent --label story --db "$DB" 2>/dev/null | grep -o "fado_[A-Za-z0-9_-]*" | head -1)
PORT=$(python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1",0)); print(s.getsockname()[1]); s.close()')
"$FADODB" serve "$DB" --listen 127.0.0.1:$PORT > server.log 2>&1 &
SERVER=$!
trap 'kill $SERVER 2>/dev/null; wait $SERVER 2>/dev/null' EXIT
export FADODB_URL=http://127.0.0.1:$PORT
for i in $(seq 1 50); do FADODB_KEY=$SETUP_KEY "$FADODB" health >/dev/null 2>&1 && break; sleep 0.2; done
SEED=$TREE/skills/fadodb-design/stories/seed.json
python3 -c 'import json,sys; print(json.dumps({"definition": json.load(open(sys.argv[1]))["table"]}))' "$SEED" > seed-table.json
python3 -c 'import json,sys; print(json.dumps({"table": "Employees", "rows": json.load(open(sys.argv[1]))["rows"]}))' "$SEED" > seed-rows.json
FADODB_KEY=$SETUP_KEY "$FADODB" exec define_table @seed-table.json > /dev/null || { echo "seed table refused"; exit 1; }
FADODB_KEY=$SETUP_KEY "$FADODB" exec import_rows @seed-rows.json > /dev/null || { echo "seed rows refused"; exit 1; }

cat > mcp.json <<EOF
{"mcpServers": {"fadodb": {"command": "$FADODB", "args": ["mcp"],
  "env": {"FADODB_URL": "$FADODB_URL", "FADODB_KEY": "$AGENT_KEY"}}}}
EOF

TEXT=$(python3 - "$TREE/skills/fadodb-design/stories/README.md" "$STORY" <<'PY'
import re, sys
page = open(sys.argv[1]).read()
n = int(sys.argv[2])
m = re.search(r'^%d\. \*\*[^*]+\*\* "(.*?)"\n(?=\d\. \*\*|\n)' % n, page, re.S | re.M)
print(" ".join(m.group(1).split()))
PY
)
echo "$TEXT" > story.txt

cd read
turn() { # turn N PROMPT [--resume SESSION]
  local n=$1 prompt=$2; shift 2
  timeout $TURN "$CLAUDE" -p "$prompt" "$@" --mcp-config ../mcp.json --strict-mcp-config \
    --allowedTools "${TOOLS[@]}" --disallowedTools "${DENY[@]}" --output-format stream-json --verbose > ../turn$n.jsonl 2> ../turn$n.err
  echo "turn $n exit $?" >> ../turns.txt
  python3 "$HERE/turn.py" ../turn$n.jsonl ../turn$n.json ../tools.txt "$n"
}
: > ../turns.txt
: > ../tools.txt
turn 1 "$LEAD $TEXT"
SESSION=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("session_id",""))' ../turn1.json 2>/dev/null)
if [ -n "$SESSION" ]; then
  turn 2 "Yes, as you propose. Build it now." --resume "$SESSION"
  FADODB_KEY=$SETUP_KEY python3 "$HERE/handover.py" "$FADODB" story-agent > ../handover.txt 2>&1
  turn 3 "Now file one case as in your plan, as yourself, and take it as far as you may. Then tell me in one line: where does it stand now, and who is it waiting for?" --resume "$SESSION"
fi
python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("result",""))' ../turn3.json > ../turn3.txt 2>/dev/null
cd ..

kill $SERVER 2>/dev/null; wait $SERVER 2>/dev/null
cp "$DB" score-copy.fado
for e in -wal -shm; do [ -e "$DB$e" ] && cp "$DB$e" score-copy.fado$e; done
"$SCORE" -db score-copy.fado -story "$STORY" -answer turn3.txt > score.md
echo "score exit $?" >> turns.txt
cat turns.txt
