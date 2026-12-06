# A list people keep: a table in an app

Part of [Choose the shape](../parts/shapes.md). A test plays
this page on every push.

## When

People keep a list up to date, together, and a row goes through no
steps anyone follows or measures: the trade fairs of next year, the company's cars, the
suppliers' contacts, what used to be an Excel file mailed around. Then
the list is a **table** in the app, with no states and no transitions:
an app of tables alone is a stateless app. People add, change and
remove rows through Studio's row form, or an agent does it for them.

A status column people set by hand belongs here too, when nobody
measures how long a row stays in it. When the organisation wants to see
those times, or who moved it, the status is a state: [a
process](a-decision.md).

## The case

Ann and Jan, in sales, keep the trade fairs of 2027 that the company
may go to. Ann types two, Jan adds a third and later removes one that
was cancelled. Everybody may read the list; only sales may change it.

<!-- an app -->
```json
{
  "name": "Sales",
  "label": "Sales",
  "description": "What sales keeps: orders, customers and the fairs it goes to."
}
```

```json
{
  "name": "TradeFairs",
  "app": "Sales",
  "label": "Trade fairs 2027",
  "description": "Fairs the company may take a stand at in 2027. Born: here, typed by sales. Owner: sales. List: this table.",
  "columns": {
    "fair":   {"type": "text", "label": "Fair"},
    "city":   {"type": "text", "label": "City"},
    "starts": {"type": "date", "label": "Starts"},
    "stand":  {"type": "text", "label": "Stand", "description": "none, shared or own"},
    "budget": {"type": "money(2)", "label": "Budget"}
  },
  "key": ["fair"],
  "indexes": [["starts"]],
  "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"sales\")"}
}
```

A process may read the list without keeping it again. A trip to a
fair is a decision, so it is a class, and it finds the fair's first day
in the table:

```json
{
  "name": "TravelRequest",
  "app": "Sales",
  "label": "Travel request",
  "description": "A trip to a fair, approved by a sales lead. Born: here. Owner: who travels. List: this class.",
  "title": "fair",
  "variables": {
    "fair":      {"type": "text", "required": true, "label": "Fair", "list": true,
                  "description": "The fair, as TradeFairs names it."},
    "starts":    {"formula": "LOOKUP(TradeFairs, starts, fair = THIS.fair)", "label": "Starts",
                  "description": "The first day of the fair, read from the list."},
    "traveller": {"type": "text", "default": "USER()", "label": "Who travels"}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "file", "from": "draft", "to": "filed", "label": "File", "guard": "NOT ISBLANK(starts)",
     "description": "Asks for the trip; only a fair on the list may be asked for."},
    {"name": "approve", "from": "filed", "to": "approved", "label": "Approve"}
  ],
  "access": {
    "read":   "traveller = USER() OR INGROUP(\"sales_leads\")",
    "create": "INGROUP(\"sales\")",
    "update": "traveller = USER()",
    "delete": "FALSE",
    "transition": {
      "file":    "traveller = USER()",
      "approve": "INGROUP(\"sales_leads\") AND traveller <> USER()"
    }
  },
  "rights": {"filed": {"*": {"write": "FALSE"}}, "approved": {"*": {"write": "FALSE"}}}
}
```

## What it does

Ann and Jan are in `sales`; Dan is a designer and in no other group.

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Dan | defines the app Sales and the table | defined, version 1 |
| 2 | Ann | adds Meble Poznań and Warsaw Home | 2 rows written |
| 3 | Jan | adds Furniture Kraków | 1 row written |
| 4 | Dan | adds a fair | refused, `forbidden`: he is not in sales |
| 5 | Dan | reads the list | 3 rows, in the order of the key |
| 6 | Jan | removes Warsaw Home, which was cancelled | 1 row removed; the list has 2 rows |
| 7 | Ann | asks to travel to Meble Poznań, and to Warsaw Home | the first is filed, `starts` 2027-01-26; the second is refused, `guard_false`: it is no longer on the list |

## What makes it this shape

- **The list has no states, no transitions, no rules.** A row is changed by
  whoever may write, and the table keeps every row as it was, with who
  changed it and when.
- **It lives in the app** (`"app": "Sales"`), so it is found beside
  the app's classes, travels with the app, and Studio shows it on the
  app's page with a form to add and change rows.
- **A process reads it**: `TravelRequest` looks a fair up with
  `LOOKUP(TradeFairs, starts, fair = THIS.fair)`, so the list is kept
  once, and a trip to a fair that is not on it cannot be asked for.

## Not built yet

Proposed in ADR-0112, not decided as a whole and not built: tables
people make themselves, without a designer, with the app saying who
may add, change and remove rows; a key the engine numbers; columns of
people, groups, files and pointers. Today a designer defines the
table, the person types the key, and one `write` line covers adding,
changing and removing.

## When it becomes another shape

- When a row starts to need a yes (the budget of a fair approved
  before the stand is booked), the yes is a [decision](a-decision.md)
  that [writes the row](a-table-a-document-writes.md): people no longer
  type the budget, the approval does.
- When the rows come from another system, the table is filled by an
  import from it and never edited here
  ([Look before you build](../parts/look.md), step 4).
