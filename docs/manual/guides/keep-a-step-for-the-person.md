# Keep a step for the person

Ann approves the expenses of her team. When she is on leave, Bob acts
for her, and her assistant, an agent, acts for her all year. Most of
her work either of them may do. The approval may not: the company
gives it to Ann alone, whoever stands in for her.

## The class

```json
{
  "name": "Expense",
  "title": "item",
  "variables": {
    "item":     {"type": "text", "required": true},
    "amount":   {"type": "money", "scale": 2, "required": true},
    "approver": {"type": "text", "required": true}
  },
  "states": {
    "initial": "draft",
    "list": ["draft", "submitted", "approved", "paid"],
    "final": ["paid"],
    "in_person": {"submitted": true}
  },
  "transitions": [
    {"name": "submit",    "from": "draft",     "to": "submitted"},
    {"name": "approve",   "from": "submitted", "to": "approved"},
    {"name": "send_back", "from": "submitted", "to": "draft", "in_person": false},
    {"name": "pay",       "from": "approved",  "to": "paid"}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER() OR approver = USER() OR approver = ACTINGFOR()",
    "delete": "FALSE",
    "transition": {
      "submit":    "CREATEDBY() = USER()",
      "approve":   "approver = USER() OR approver = ACTINGFOR()",
      "send_back": "approver = USER() OR approver = ACTINGFOR()",
      "pay":       "INGROUP(\"finance\")"
    }
  }
}
```

The lines let whoever acts for the approver approve, change and send
back. The word `in_person` on the state `submitted` keeps what happens
there for the approver herself: a change of the expense, and the
transitions that leave it, unless a transition says otherwise.
`send_back` does.

## What it does

Jan files an expense of 300.00 PLN, which Ann approves. Ann has let
Bob act for her, and her assistant `agent-7` too.

| Who | Does | Answer |
|---|---|---|
| Jan | submits the expense | allowed |
| Bob, for Ann | approves it | refused, `forbidden` at `/principal/for`: approve is taken in person |
| `agent-7`, for Ann | approves it | refused, `forbidden` at `/principal/for` |
| Bob, for Ann | changes the amount | refused, `forbidden` at `/principal/for` |
| Bob, for Ann | sends it back | allowed |
| Jan | submits it again | allowed |
| Ann | approves it | allowed |
| Tess, in `finance` | pays it | allowed |

The log of the approval names Ann alone.

## How it works

- **One word, at three places.** `in_person` is `true` or `false`: on
  the class, on the states by name, and on a transition. The nearest
  one says: a transition's own word, then the word of the state it
  leaves, then the class's. A state with no word takes the class's, and
  a class with none says `false`.
- **What it keeps.** Where it is `true`, a caller that acts for
  somebody is refused: Bob for Ann, and an agent for Ann alike. On a
  transition it keeps the transition; on a state, every change of a
  document in it, `set`, `reset`, `refresh` and `delete`, and the
  transitions leaving it; on the class, a `create` too.
- **It only narrows.** It is asked beside the lines, never in their
  place. Ann herself, and anybody who acts for nobody, are asked the
  lines as before. An agent that acts as itself is no substitute: the
  lines decide for it, by its name and its groups.
- **The refusal says where.** Its hint names the person who takes the
  step and the place in the class that keeps it, such as
  `/states/in_person/submitted`.
- **The lists say it.** `transitions`, asked by Bob for Ann, gives
  `approve` with `"enabled": false`, the code `forbidden` and
  `"in_person": true`. [What waits](see-what-waits-for-you.md) for Ann,
  asked by her assistant, marks the steps that are hers alone with
  `"in_person": true`, so that the assistant tells her rather than
  takes them.
- **What the engine does by itself is not asked.** An action a commit
  queued runs as that commit's caller, and was decided when the command
  was given; an automatic or a timed transition acts for nobody.

See also: [Let somebody act for a person](acting-for-somebody.md).
