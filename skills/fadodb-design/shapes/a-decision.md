# A decision: a document with states

Part of [Choose the shape](../parts/shapes.md). A test plays
this page on every push.

## When

The thing goes through steps: somebody decides (yes or no, how much,
who does it), it waits for a condition or a date, or the organisation
wants to see how long each step takes and who took it. Then the thing
is a class, with a state for each place it waits in and a named
transition for each step, whether a person, the clock or a condition
takes it.

When people only keep a list, with no steps to follow and none to
measure, it is [a list people keep](a-list-people-keep.md).

## The case

Ann asks to buy a laptop for 2,400.00 PLN. Her manager, Bob, approves
or refuses. This company wants nobody to approve their own request,
not even a manager. Once filed, the request changes no more: what Bob
decided on is what Ann wrote.

The people are kept in a table HR fills, `People`. The request does
not keep its own list of managers: it reads Ann's manager from the
table, so a new manager is right in every request filed after the
change.

```json
{
  "name": "People",
  "label": "People",
  "description": "Everybody who works here. Born: in the HR system. Owner: HR. List: this table, filled every night by an import.",
  "columns": {
    "login":   {"type": "text", "label": "Login"},
    "name":    {"type": "text", "label": "Name"},
    "manager": {"type": "text", "label": "Manager", "description": "The login of their manager."}
  },
  "key": ["login"],
  "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"hr\")"}
}
```

```json
{
  "name": "PurchaseRequest",
  "label": "Purchase request",
  "description": "Something an employee asks to buy, decided by their manager. Born: here. Owner: the employee who files it. List: this class.",
  "title": "what",
  "variables": {
    "what":      {"type": "text", "required": true, "label": "What", "list": true,
                  "description": "What is to be bought, in the employee's words."},
    "amount":    {"type": "money", "scale": 2, "required": true, "label": "Amount", "list": true,
                  "description": "The price, before tax."},
    "requester": {"type": "text", "default": "USER()", "label": "Asked by",
                  "description": "The login of who asks; taken from who creates the request."},
    "approver":  {"formula": "LOOKUP(People, manager, login = THIS.requester)", "label": "Decided by",
                  "description": "The requester's manager, read from People."}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved", "refused"], "final": ["approved", "refused"],
             "labels": {"draft": "Draft", "filed": "Waiting for the manager", "approved": "Approved", "refused": "Refused"},
             "descriptions": {
               "draft":    "The employee writes the request.",
               "filed":    "Waiting for the manager's decision; nothing in it changes.",
               "approved": "The manager said yes.",
               "refused":  "The manager said no."}},
  "transitions": [
    {"name": "file", "from": "draft", "to": "filed", "label": "File",
     "guard": "amount > 0 AND NOT ISBLANK(approver)",
     "description": "The employee sends the request to their manager."},
    {"name": "approve", "from": "filed", "to": "approved", "label": "Approve",
     "description": "The manager says yes."},
    {"name": "refuse", "from": "filed", "to": "refused", "label": "Refuse",
     "description": "The manager says no."}
  ],
  "access": {
    "read":   "requester = USER() OR approver = USER()",
    "create": "INGROUP(\"everyone\")",
    "update": "requester = USER()",
    "delete": "FALSE",
    "transition": {
      "file":    "requester = USER()",
      "approve": "approver = USER() AND requester <> USER()",
      "refuse":  "approver = USER() AND requester <> USER()"
    }
  },
  "rights": {
    "filed":    {"*": {"write": "FALSE"}},
    "approved": {"*": {"write": "FALSE"}},
    "refused":  {"*": {"write": "FALSE"}}
  }
}
```

## What it does

HR's import says Ann's manager is Bob, and Bob's is Cecilia. Cecilia
runs the company, and the HR system names her as her own manager, as
many do for the top of the tree.

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Ann | creates PR-1, a laptop for 2,400.00 PLN | made; `approver` is `bob` |
| 2 | Ann | files PR-1 | done: `filed` |
| 3 | Ann | approves PR-1 herself | refused, `forbidden`: only the approver takes `approve` |
| 4 | Ann | changes the amount to 3,000.00 PLN | refused, `forbidden`: a filed request changes no more |
| 5 | Cecilia | approves PR-1 | refused, `unknown_document`: she is not Ann's manager, so she does not even see it |
| 6 | Bob | approves PR-1 | done: `approved` |
| 7 | Bob | creates PR-2, a monitor, for himself, and files it | done; `approver` is `cecilia`, so Bob cannot approve his own |
| 8 | Cecilia | creates and files PR-3, a car, and approves it | filed; `approver` is `cecilia` herself, and her approval is refused, `forbidden`: nobody approves their own |

## What makes it this shape

- **Each decision is a named transition**, with a label a person reads
  on the button: `approve` and `refuse`, never one `decide` with a
  value. The history then says "Bob approved", not "Bob changed
  decision".
- **Who decides is `access.transition`; what must hold is the
  `guard`.** "Only the manager" is access, "the amount is above zero"
  is a guard.
- **Who may take a step is the client's rule, written in `access`.**
  This company wants nobody to approve their own request, so the line
  says `requester <> USER()` beside who decides; without it Cecilia
  approves her own car, because the data says she is her own manager.
  Another client may let the same person take two steps, or want three
  people to approve: write what they say. Several approvers at once
  are each a document of their own, as
  [`approval.json`](../../../examples/classes/approval.json) with
  [`purchase.json`](../../../examples/classes/purchase.json).
- **The party is a pointer, never a name typed again.** `approver` is
  read from `People`; a class that kept "manager: Bob" as text would
  keep a second list of managers that drifts.
- **What was decided on is frozen** by `rights` in the states after the
  decision is asked for.

## When it becomes another shape

- If each item of the request needs its own decision (one laptop
  approved, the second refused), the items are
  [children](children.md).
- If the request only lists what is bought, with no decision per item,
  the items are [lines](lines.md).
- If, once approved, the money must be counted against a budget, the
  approval [writes a row to a table](a-table-a-document-writes.md).
