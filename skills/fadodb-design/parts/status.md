# How does it stand?

Step 5 of [the guide](../SKILL.md), the third gain: a person, or an
agent for them, asks "where is ORD-1, and who is it waiting for?" and
gets the right answer from the data. Build so that the answer is there,
and prove it.

## Build so that it can be answered

- **Who it waits for is a value.** Keep the decider as a variable, a
  pointer or the key of the person, read from where the organisation
  keeps it: `approver`, worked out with
  `LOOKUP(Employees, manager, login = THIS.requester)`. A rule that
  names a group (`INGROUP("finance")`) answers "finance"; a rule that
  names nobody answers nothing.
- **Each state says what it waits for**, in its label and description:
  `"filed": "Waiting for the approver"`, with the description naming
  who that is. A state called `step2` answers nobody.
- **A parent knows its parts.** An order with children keeps a list of
  them, a live variable whose formula is a `QUERY`, and a figure over
  it: `progress`, how many lines are made
  ([`shapes/children`](../shapes/children.md)).
- **Time waited is a live variable**, `DAYSIN(STATE())`, worked out
  when it is read.
- **The questions of the plan** ([`plan`](plan.md)), each in the
  person's words, are the test: for each, which call answers it.

## Answering it

| The question | The call |
|---|---|
| where is it | `get`: the document, its state, and the label of the state in the class (`get_class`) |
| who is it waiting for | `get`, the variable that names the decider; `get_class`, the line of `access.transition` for each move from the state; `transitions`, which of them the caller may take now |
| what happened to it, and when | `history`, `events` |
| what is waiting, and since when | `query` and `count` with a filter on the state; `flow`, how many wait in each state and since when the oldest |
| what is late | `due`; `query` on a date |
| where does this number come from | `lineage` |

To show a document to the person rather than describe it, a door at a
server offers `show_document`, which draws it inside the conversation.
To show how a whole process stands, `show_flow` with the class's name
draws its flow there, with the documents in each state that the person
may read.

## Proving it

After the played case ([`prove`](prove.md)), ask each status question
of the plan yourself and check the answer against what you know
happened: the state, the person it waits for, the days. A question the
data cannot answer is a fault of the design: mend the class, not the
answer.
