# What a document is made of: lines

Part of [Choose the shape](../SKILL.md#choose-the-shape). A test plays
this page on every push.

## When

The thing is made of parts, and no part has a life of its own: nobody
decides on one part apart from the others, no part waits in a state,
no part belongs to another person. The items of an expense claim, the
lines of an invoice, the people on a booking. Then the parts are
**lines**: a variable of type `rows` on the document, each line with
the columns its `schema` names.

A part that is decided on, moved or owned by itself is a
[child](children.md), a document of its own.

## The case

Ewa claims three expenses of one trip: a taxi, a hotel and a dinner.
Her manager, Bob, approves the claim as a whole. The claim cannot be
filed with no items, or with an item of no amount, and its total is
worked out, never typed.

```json
{
  "name": "ExpenseClaim",
  "label": "Expense claim",
  "description": "The costs of one trip an employee paid and asks back, decided as a whole by their manager. Born: here. Owner: the employee who files it. List: this class.",
  "title": "trip",
  "variables": {
    "trip":     {"type": "text", "required": true, "label": "Trip", "list": true,
                 "description": "Where and why, in the employee's words."},
    "items":    {"type": "rows", "label": "Items",
                 "schema": {"day": "date", "what": "text", "amount": "money(2)"},
                 "description": "Each cost: the day, what it was, how much."},
    "count":    {"formula": "COUNT(items)", "label": "Items"},
    "total":    {"formula": "SUM(items.amount)", "label": "Total", "list": true,
                 "description": "The sum of the items, worked out."},
    "claimant": {"type": "text", "default": "USER()", "label": "Claimed by"},
    "approver": {"type": "text", "required": true, "label": "Decided by",
                 "description": "The login of the manager who decides."}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"],
             "labels": {"draft": "Draft", "filed": "Waiting for the manager", "approved": "Approved"}},
  "transitions": [
    {"name": "file", "from": "draft", "to": "filed", "label": "File",
     "guard": "COUNT(items) > 0 AND ALL(items, amount > 0)",
     "description": "The employee sends the claim with its items."},
    {"name": "approve", "from": "filed", "to": "approved", "label": "Approve",
     "description": "The manager approves the whole claim."}
  ],
  "access": {
    "read":   "claimant = USER() OR approver = USER()",
    "create": "INGROUP(\"everyone\")",
    "update": "claimant = USER()",
    "delete": "FALSE",
    "transition": {
      "file":    "claimant = USER()",
      "approve": "approver = USER() AND claimant <> USER()"
    }
  },
  "rights": {
    "filed":    {"*": {"write": "FALSE"}},
    "approved": {"*": {"write": "FALSE"}}
  }
}
```

## What it does

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Ewa | creates EC-1, "Kraków, the fair", for Bob, with no items | made |
| 2 | Ewa | files EC-1 | refused, `guard_false`: no items |
| 3 | Ewa | sets the items: a taxi 85.00 PLN, the hotel 420.00 PLN, a dinner of no amount | done; `total` is 505.00 PLN |
| 4 | Ewa | files EC-1 | refused, `guard_false`: an item has no amount |
| 5 | Ewa | sets the dinner to 140.00 PLN and files EC-1 | done: `filed`; `total` is 645.00 PLN |
| 6 | Bob | approves EC-1 | done: `approved` |

## What makes it this shape

- **The lines change with the document and are decided with it.**
  Ewa writes them in the same change as any value; the history keeps
  every version of the whole list.
- **What is worked out of them is a formula**: `COUNT(items)`,
  `SUM(items.amount)`, `ALL(items, amount > 0)`. Never a total typed by
  a person.
- **The guard reads the lines**, so a claim with nothing in it, or a
  line of no amount, cannot go to the manager.

## Not built yet

Decided by the owner on 2026-12-05, not built: one line reached by its
place in a formula, as `items[2].amount`; and a `QUERY` that reads the
lines of many documents, each with its document, as every taxi of the
month. Until then a report over the lines of many claims is not
possible inside the engine: if one is needed from the start, ask
whether the lines are really [children](children.md).

## When it becomes another shape

- When one line must be approved or refused apart from the rest, or
  goes to another person, the lines become [children](children.md).
- When only the claim's total must be added up across many claims, as
  what a cost centre spent this month, the approval
  [writes a row to a table](a-table-a-document-writes.md): one row for
  the claim, not one for each line.
