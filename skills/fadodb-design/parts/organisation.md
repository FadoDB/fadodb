# Get to know the organisation

Step 0 of [the guide](../SKILL.md): once for each client, and kept up
after. The second app should know more than the first; an agent that
asks again what the last one was told wastes the person's time.

## What to learn

| What | Ask | Why it matters later |
|---|---|---|
| the teams, and who decides what | which teams there are, who heads each, who approves what and up to which amount, who stands in for whom | every rule that names a group, every decider, four eyes and substitutes |
| the people | where the list of employees is kept, and who keeps it | every party that is a person is a pointer into that one list |
| the systems | which systems the organisation has (accounting, HR, the shop, the warehouse, e-mail, chat), and which of them is the source of truth for each thing: customers, suppliers, products, employees, cost centres, prices | a thing born in another system is read here, never kept twice; where nothing is the source of truth, FadoDB can become it |
| the processes | which processes run today, on paper, in spreadsheets, in e-mail; which hurt most | where to start, and what the first app should prove |
| the rules of the country and the trade | what the law says about records, personal data, signatures, how long things are kept | rights per state, what may never be removed |
| the brand | the name, the logo, the colours, the tone people are spoken to in | every screen and every message ([`screens`](screens.md)) |

Ask little at a time, and only what the first process needs; the rest
comes with the next one. Read before you ask: `list_groups` answers
each group with its label and what it is for; `list_apps`,
`list_tables` and `list_classes` with the descriptions say what is
kept and where each thing is born ([`look`](look.md)).

## Where it is kept

The organisation has no record of its own in the engine yet: a
rule-book of the things it keeps and the look of its faces, kept as
documents, is proposed
([ADR-0060](../../../docs/adr/0060-the-organisations-rule-book.md)).
Until it is decided, keep what you learn where the next agent reads it:

| What | Where |
|---|---|
| a team | the group's `label` and what it is for, which an administrator writes with `create_group` or `set_group` |
| where a thing is born, who owns it, where its list is | the `description` of the table or class that keeps it: `Born: ... Owner: ... List: ...` |
| a system that is the source of truth for something nothing here keeps yet | a note among the design records of the first app that needs it ([`plan`](plan.md)) |
| the brand | the server's look, which whoever builds the server's faces keeps; the class's `icon` and `color` follow it |

What you could not put anywhere, say to the person, so that it is not
lost with the conversation.
