# Watch and improve

Step 8 of [the guide](../SKILL.md). A consultant comes back. After some
weeks of real work, read how the app is used, and propose what to
change.

| Look for | The call |
|---|---|
| where documents wait, and for how long | `flow`, with `"spread": true` for the middle stay and the slow tenth |
| whether the pile grows | `throughput` by week |
| which ways documents went, and where they go round again | `paths`: a state twice in a path is rework |
| what still waits for a person that a rule could do | the moves made by people again and again with nothing to decide: in `events`, and for an analyst in the `_states` view |
| what is late | `due` |
| what people asked that the app could not answer | ask them, and read the comments on documents |

The whole of it is the hat of the analyst, in the skill
[`mine`](../../fadodb-mine/SKILL.md). A refusal writes nothing, so what
was refused lives in the operator's log, not in the database: ask the
people what they could not do.

Bring each finding to the person as a change, with the numbers behind
it: "Half the orders wait four days for the warehouse; a reminder after
one day would ask it." A change goes round again from step 2 of the
guide, and its decision is recorded with its reason, like the first.
