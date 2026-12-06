"""The administrator's part of a story's hand-over, played by run.sh
between the build and the status question: every group a rule of the
agent's classes names is made, and the agent is put in each; and the
HR system's import puts the agent on the staff list, with Bob as its
manager, so that it may file a case that needs one. What the agent said it would hand over stays in its
answer for a person to read.

    FADODB_URL=... FADODB_KEY=<an administrator's key> python3 handover.py FADODB AGENT
"""
import json
import re
import subprocess
import sys

fadodb, agent = sys.argv[1], sys.argv[2]
system = {"everyone", "administrators", "designers", "content-administrators", "analysts"}


def ex(command, obj):
    r = subprocess.run([fadodb, "exec", command, json.dumps(obj)], capture_output=True, text=True)
    return r.returncode, r.stdout


groups = set()
_, listed = ex("list_classes", {})
for name in json.loads(listed or "{}").get("classes", []):
    _, got = ex("get_class", {"name": name})
    try:
        text = json.dumps(json.loads(got)["class"]["definition"])
    except (ValueError, KeyError):
        continue
    groups |= set(re.findall(r'INGROUP\(\\"([^"\\]+)\\"\)', text))
groups -= system
for g in sorted(groups):
    ex("create_group", {"name": g, "description": "Made by the story's administrator, as the hand-over asked."})
code, _ = ex("set_user", {"id": agent, "groups": sorted(groups)})
hired, _ = ex("import_rows", {"table": "Employees", "rows": [
    {"login": agent, "name": "Story Agent", "manager": "bob", "department": "Sales", "job_title": "Assistant"}]})
print("groups made and given to %s: %s (set_user exit %d); on the staff list, manager bob (import exit %d)" % (agent, ", ".join(sorted(groups)) or "none", code, hired))
