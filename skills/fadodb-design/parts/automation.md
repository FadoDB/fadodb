# What happens by itself

Step 5 of [the guide](../SKILL.md), the second gain: what follows a
decision is done by the engine, not by a person who remembers. For
each step of the flow ask "and then what?", and build the answer.

| What should follow | How the engine does it | Read |
|---|---|---|
| the next step, once a condition holds | a named transition marked `"automatic": true`, whose guard says when; nobody takes it by name. Its guard may look at the documents that name this one, `LOOKUP(OrderLine, COUNT(id), order = REF()) > 0 AND LOOKUP(OrderLine, COUNT(id), order = REF() AND state <> "shipped") = 0`, and the engine asks it after each of their commits; a role of many is asked by `CONTAINS(orders, REF())`. Say that there are some: "none left unshipped" alone holds for an order with no lines, before they are made, and moves it at once. Every transition has a name: one without is refused | [`class`](class.md), [`shapes/children`](../shapes/children.md) |
| a reminder, a deadline, an escalation | a transition with `"after": "3d"` or `"at": "ADDDAYS(due, 1)"`; a reminder is a named transition back into its own state | [`works-today`](works-today.md), the rows on timers |
| a value worked out again when its table changes, or every night | a triggered variable that lists `table:<Name>` or `schedule:daily at 03:00` | [`works-today`](works-today.md) |
| a value set, or another document refreshed, by a decision | a rule on the transition: `set`, `reset`, `refresh` | [`class`](class.md), step 8 |
| a child document made, another moved | a rule's `create` (with `each`, one per line) and `transition` of another document, run after the commit, exactly once, as the person who caused it | [`shapes/children`](../shapes/children.md) |
| a row written to a table | a rule's `table.insert`, `table.update`, `table.delete` | [`shapes/a-table-a-document-writes`](../shapes/a-table-a-document-writes.md) |
| another system told, or asked | an action with a `request`, defined with `define_action`, its secret read with `SECRET("name")`; the operator allows its connection | [`docs/actions.md`](../../../docs/actions.md) |
| a message from another system taken in | an inlet, `define_inlet`, an administrator's | [`docs/manual/a-way-in-for-messages.md`](../../../docs/manual/a-way-in-for-messages.md) |
| a model asked: a scan read, a text classified | the actions `claude.ask`, `claude.read`, `openai.ask` | [`docs/actions.md`](../../../docs/actions.md) |

What runs beyond the document's own commit (a child made, a row
written, a request sent) runs through the outbox after the commit, so
it is there a moment later, not in the same instant. An action that
fails writes its error into the document when the rule gives `into`:
guard a transition on it, so that a failure is a state somebody sees
and not a document that waits for ever.

**Not built yet**, so never promise it: notices of the engine's own to
a person (a message, a phone): a notice today is an action to a
service the organisation already has, such as its chat or its e-mail,
through a connection the operator allows.

**Built from record 0116** (proposed, on main, not yet in a release):
a document that moves by itself as soon as the documents that name it
are in a state, by a named transition marked `"automatic": true` whose
guard looks at them; and one action that moves all the documents that
name this one, `transition` with `"where"`
([`shapes/children`](../shapes/children.md); the guide
`docs/manual/guides/ask-several-people.md`).

## Proving it

A preview of a transition lists the rules it would fire and the values
it would set, and writes nothing. Play the case in a sandbox and read
the result: the row in the table, the child made, the action in the
outbox (`outbox`), the timer's document in `due` at a later moment
(`"at"`). Say in the hand-over which follow-ups you proved and how
([`prove`](prove.md)).
