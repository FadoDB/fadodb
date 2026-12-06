# Choose the shape

Step 3 of [the guide](../SKILL.md), with the draft.

Before you draw a state, decide what shape each thing of the story
takes. The shape comes from how the business works, never from the
data: the same "order line" is a line in one business and a document
of its own in another. Ask the questions in this order, for each thing
the story names, and take the first yes. The two about parts come
before the decision: a part with states of its own is still a part of
something.

| Ask | If yes, it is | The case on its page |
|---|---|---|
| Is it born in another system, and only read here? | a table an import fills, never edited here: [Look before you build](look.md), step 4 | employees from the HR system, every night |
| Is it a part of another thing of the story, with a life of its own: its own states, its own decision, another person or team working it? | [a child: a document that points at its parent](../shapes/children.md) | an order's table made in Poznań and its sofa in Łódź, each factory moving its own line |
| Is it a part of another thing, with no life of its own, decided with the whole? | [lines: a `rows` variable of the document](../shapes/lines.md) | the taxi, the hotel and the dinner of one expense claim |
| Does it go through steps: somebody decides, it waits for a condition or a date, or the organisation wants to see how long each step takes and who took it? | [a process: a document with states](../shapes/a-decision.md) | Ann asks for a laptop; her manager Bob approves |
| Is it a trace a decision leaves, counted or looked up later, that nobody decides on again? | [a row a document writes to a table](../shapes/a-table-a-document-writes.md) | an approved purchase commits its amount against a cost centre |
| Do people only keep it up to date, with no steps to follow and none to measure? | [a list people keep: a table in an app](../shapes/a-list-people-keep.md) | the trade fairs of 2027 that sales keeps |

Read the page of the shape you chose before you write it. Each holds a
whole definition that the engine accepts as it stands, a story of
named people that a test plays, what makes the shape, and what of it
is not built yet.

Tell the person the shape you chose for each thing, in the draft, one
line each with the reason in their words ("the order lines are
documents of their own, because each factory moves its own"), and ask
on the draft where you are not sure. Then keep the choice and its reason as a decision of the app's
design ([An app's design](../../../docs/manual/design-records.md)), so
that the next agent reads why and does not ask again.

A shape changes when the business does. Watch for these:

- **A status people set by hand** stays a state when the organisation
  wants to see how long each step takes and who moved it, and is a
  column of a table when it is only a label nobody measures. Ask which.
- **A row that starts to need a yes** (a fair's budget approved before
  the stand is booked) becomes a decision that writes the row.
- **A line that one person approves and another refuses**, or that
  goes to its own team, becomes a child.
- **A child that nobody ever moves by itself** becomes a line.
- **A trace somebody must later undo or decide on again** becomes a
  child of the decision that wrote it.

When the story is unclear, ask which of these it is with a case from
the person's own business ("when one item of a claim is wrong, does the
manager refuse the claim, or only that item?"). Their answer chooses
between lines and children better than any rule.
