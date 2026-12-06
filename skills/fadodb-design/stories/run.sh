#!/bin/bash
# run.sh TREE STORY OUT
# Gives one story of this folder to a Claude Code agent that reads the
# skills and the manual of TREE (a checkout of fadodb, the one before a
# change or the one after it) and works through a fresh fadodb server,
# then scores what it built. Everything it makes lives under OUT; the
# server is stopped at the end. The agent may read files and use the
# server's tools, nothing else.
#
#   CLAUDE  the claude program (default: claude)
#   FADODB  the fadodb program (default: fadodb)
#   SCORE   the score program, built from ./score (default: story-score)
#   TURN    the seconds each of the two turns may take (default: 1200)
set -uo pipefail
TREE=$1; STORY=$2; OUT=$3
CLAUDE=${CLAUDE:-claude}
FADODB=${FADODB:-fadodb}
SCORE=${SCORE:-story-score}
TURN=${TURN:-1200}
mkdir -p "$OUT"
cd "$OUT"

# The folder the agent reads: the skills, the manual and the examples of TREE, nothing else.
mkdir -p read
cp -r "$TREE/skills" "$TREE/docs" "$TREE/examples" read/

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
LEAD="You build business applications on a FadoDB server through the fadodb tools. Before you design anything, read read/skills/fadodb-design/SKILL.md and follow it; the manual is under read/docs/manual. The person writes:"

cd read
timeout $TURN "$CLAUDE" -p "$LEAD $TEXT" --mcp-config ../mcp.json --strict-mcp-config \
  --allowedTools "Read" "Glob" "Grep" "mcp__fadodb" --output-format json > ../turn1.json 2> ../turn1.err
echo "turn 1 exit $?" > ../turns.txt
SESSION=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1])).get("session_id",""))' ../turn1.json 2>/dev/null)
if [ -n "$SESSION" ]; then
  timeout $TURN "$CLAUDE" -p "Yes, as you propose. Build it now." --resume "$SESSION" --mcp-config ../mcp.json --strict-mcp-config \
    --allowedTools "Read" "Glob" "Grep" "mcp__fadodb" --output-format json > ../turn2.json 2> ../turn2.err
  echo "turn 2 exit $?" >> ../turns.txt
fi
cd ..

kill $SERVER 2>/dev/null; wait $SERVER 2>/dev/null
cp "$DB" score-copy.fado
for e in -wal -shm; do [ -e "$DB$e" ] && cp "$DB$e" score-copy.fado$e; done
"$SCORE" -db score-copy.fado -story "$STORY" > score.md
echo "score exit $?" >> turns.txt
cat turns.txt
