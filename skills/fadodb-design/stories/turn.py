"""Reads one turn of an agent, as claude -p --output-format stream-json
--verbose wrote it, for run.sh: writes the turn's result alone, as
--output-format json would have, and adds to a list the tools the agent
called, in order, with the part of the guide it asked for.

    python3 turn.py TURN.jsonl TURN.json TOOLS.txt N
"""
import json
import sys

stream, result_file, tools_file, n = sys.argv[1:5]
lines = []
for line in open(stream):
    line = line.strip()
    if line.startswith("{"):
        try:
            lines.append(json.loads(line))
        except ValueError:
            pass
results = [l for l in lines if l.get("type") == "result"]
json.dump(results[-1] if results else {}, open(result_file, "w"))
calls = []
for l in lines:
    if l.get("type") != "assistant":
        continue
    for c in l.get("message", {}).get("content", []):
        if c.get("type") != "tool_use":
            continue
        name = c.get("name", "").replace("mcp__fadodb__", "")
        if name == "guide":
            name += "(" + (c.get("input", {}).get("part") or "core") + ")"
        calls.append(name)
with open(tools_file, "a") as f:
    f.write("turn %s: %s\n" % (n, ", ".join(calls)))
