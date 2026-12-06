# A trace nobody decides on: a table a document writes

Part of [Choose the shape](../SKILL.md#choose-the-shape). A test plays
this page on every push.

## When

A decision leaves something behind that is counted, looked up or
reported on, and that nobody decides on again: money committed against
a budget, stock taken out, hours booked, a rate published. Then the
document's rule writes a **row of a table** at the moment of the
decision. The table is a table like any other; what makes it this
shape is that every row has a decision behind it.

If somebody must decide on the row itself later, it is not a trace: it
is a [child](children.md).

## The case

When Bob approves a purchase, its amount is committed against the cost
centre it is charged to. Finance reads, at any moment, how much each
cost centre has committed, and the next request shows it to its
manager before they decide. Nobody types a row of `Commitments`: each
is written by an approval, and names the request it came from.

```json
{
  "name": "Commitments",
  "label": "Commitments",
  "description": "Money committed against a cost centre, one row for each approved purchase. Born: by the approval of a purchase. Owner: finance. List: this table.",
  "columns": {
    "purchase":    {"type": "text", "label": "Purchase", "description": "The id of the purchase that wrote the row."},
    "cost_centre": {"type": "text", "label": "Cost centre"},
    "amount":      {"type": "money(2)", "label": "Amount"},
    "approved_by": {"type": "text", "label": "Approved by"}
  },
  "key": ["purchase"],
  "indexes": [["cost_centre"]],
  "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"managers\")"}
}
```

```json
{
  "name": "Purchase",
  "label": "Purchase",
  "description": "Something bought and charged to a cost centre, approved by a manager. Born: here. Owner: the employee who files it. List: this class; what was committed, in Commitments.",
  "title": "what",
  "variables": {
    "what":        {"type": "text", "required": true, "label": "What", "list": true},
    "cost_centre": {"type": "text", "required": true, "label": "Cost centre", "list": true},
    "amount":      {"type": "money", "scale": 2, "required": true, "label": "Amount", "list": true},
    "requester":   {"type": "text", "default": "USER()", "label": "Asked by"},
    "committed":   {"formula": "LOOKUP(Commitments, SUM(amount), cost_centre = THIS.cost_centre)",
                    "label": "Committed so far",
                    "description": "What the cost centre has committed before this purchase, for whoever decides."}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "file", "from": "draft", "to": "filed", "label": "File", "guard": "amount > 0"},
    {"name": "approve", "from": "filed", "to": "approved", "label": "Approve"}
  ],
  "rules": [
    {"on": "transition", "name": "approve",
     "do": [{"action": "table.insert", "table": "Commitments",
             "row": {"purchase": "ID()", "cost_centre": "cost_centre", "amount": "amount", "approved_by": "USER()"}}]}
  ],
  "access": {
    "read":   "requester = USER() OR INGROUP(\"managers\")",
    "create": "INGROUP(\"everyone\")",
    "update": "requester = USER()",
    "delete": "FALSE",
    "transition": {
      "file":    "requester = USER()",
      "approve": "INGROUP(\"managers\") AND requester <> USER()"
    }
  },
  "rights": {
    "filed":    {"*": {"write": "FALSE"}},
    "approved": {"*": {"write": "FALSE"}}
  }
}
```

## What it does

Ann is an employee; Bob is in `managers`.

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Ann | creates and files P-1, a laptop, 2,400.00 PLN to cost centre `IT` | done; `committed` is blank: nothing yet |
| 2 | Bob | approves P-1 | done; right after it the engine writes one row of `Commitments`: P-1, `IT`, 2,400.00 PLN, `bob` |
| 3 | Ann | writes a row of `Commitments` herself | refused, `forbidden`: only a decision writes it |
| 4 | Ann | creates and files P-2, a monitor, 900.00 PLN to `IT` | done; `committed` is 2,400.00 PLN |
| 5 | Bob | approves P-2 | done; right after it, the second row: `IT` has committed 3,300.00 PLN |

## What makes it this shape

- **The row is written because of the decision.** The rule is queued
  in the same commit as the approval and runs right after it, once, as
  the person who approved. So there is no row without an approval. If
  the table refuses the row, the approval stands, and the refusal is
  kept on the document, where an administrator finds it
  ([A rule that writes a table](../../../docs/manual/tables.md#a-rule-that-writes-a-table)).
- **The row names the document that wrote it**, here with `ID()` in
  the column `purchase`. Whoever reads a figure can follow it back to
  the decision.
- **People do not type the rows.** The `write` line lets through only
  `managers`, whose approvals write it, so Ann cannot add a row of her
  own.
- **A table is read in bulk**: `LOOKUP` with `SUM`, `table_rows`, SQL
  for an analyst. That is why the trace is a table and not a list of
  documents.

## Not built yet

Decided by the owner on 2026-12-05, not built: a table naming two
columns that the engine fills by itself with the class and the id of
the document that wrote the row, and the history of the rows naming
that document. Until then the rule writes the id itself, as `ID()`
above.

## When it becomes another shape

- When somebody must later decide on the row (a commitment released,
  a booking cancelled), the row is a document: a [child](children.md)
  of the decision, with its own states.
- When people type the rows and nobody decides on them, the table is
  [a list people keep](a-list-people-keep.md).
