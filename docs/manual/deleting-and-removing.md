# Deleting and removing

A document is deleted; a class, an app and a table are removed. One
sentence holds for all four: **what others depend on is not deleted,
and a refusal names what holds it**
([ADR-0133](../adr/0133-what-others-depend-on-is-not-deleted.md)).

**Status on 2026-12-22.** On main, not yet in a release.

Jan files the expense EX-104. Its receipt is the document D-1. The
journal entry JE-9 books the expense. D-7 is an invoice from the vendor
V-12. Olga is in the group `accounts`; Dan is a designer.

## Whether a class lets its documents go

One word on the class, `deleting`, says in which states its documents
may be deleted:

<!-- the word of a class -->
| `deleting` | A document that is not finished | A finished document |
|---|---|---|
| left out | is deleted | is deleted |
| `any` | is deleted | is deleted |
| `never` | is refused, `not_allowed` | is refused, `not_allowed` |
| `finished` | is refused, `not_allowed` | is deleted |
| `unfinished` | is deleted | is refused, `not_allowed` |

A finished document is one in a state listed in `final`.

- **The word holds for everybody.** A content administrator who gives a
  reason gets past the `delete` line and not past this word. For a
  class that is formal for the business, an invoice or a contract,
  write `never`.
- **The `delete` line of [`access`](class.md#access) still says who**
  may delete, where the word lets.
- Only a designer who defines another version of the class changes the
  word, and the log of definitions keeps who did.

## What becomes of a pointer

A `ref` says in one word, `on_delete`, what becomes of it when the
document it names is deleted:

<!-- the word of a pointer -->
| `on_delete` | The document it names is deleted |
|---|---|
| left out | is refused, `blocked` |
| `block` | is refused, `blocked` |
| `cascade` | is done, and this document is deleted too |
| `empty` | is done, and the pointer is emptied |

The app is Expenses:

<!-- an app -->
```json
{"name": "Expenses", "label": "Expenses", "description": "What people spend for the company, with the receipts."}
```

This is the receipt, whole. It goes with its expense, and holds its
vendor:

<!-- the receipt -->
```json
{
  "name": "Document",
  "app": "Expenses",
  "label": "Document",
  "description": "A receipt or an invoice, filed with an expense or from a vendor.",
  "deleting": "unfinished",
  "variables": {
    "number":  {"type": "text", "required": true, "label": "Number"},
    "expense": {"type": "ref", "class": "Expense", "on_delete": "cascade", "label": "Expense"},
    "vendor":  {"type": "ref", "class": "Vendor", "label": "Vendor"},
    "amount":  {"type": "money", "scale": 2, "label": "Amount"}
  },
  "states": {"initial": "draft", "list": ["draft", "booked"], "final": ["booked"],
             "labels": {"draft": "Draft", "booked": "Booked"}},
  "transitions": [
    {"name": "book", "from": "draft", "to": "booked", "label": "Book"}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"everyone\")",
    "update": "STATE() = \"draft\"",
    "delete": "INGROUP(\"accounts\")"
  }
}
```

- **In a list of pointers** the word is for each, and `empty` takes the
  one pointer out of the list. **In the lines of a document**, and in an
  object, it stands beside the type of the field:
  `"schema": {"what": "text", "for": {"type": "ref", "on_delete": "empty"}}`.
- **A required pointer cannot say `empty`.** A computed one says
  nothing and holds nothing: it is worked out, as a `LOOKUP` is.

## What a delete takes with it

A delete goes down the pointers that say `cascade`, from document to
document, in one commit:

<!-- a delete -->
| Case | Answer |
|---|---|
| Jan deletes EX-104, and D-1's `delete` line does not let him | is refused, `blocked`, naming D-1 |
| Olga deletes EX-104 while JE-9 names it | is refused, `blocked`, naming JE-9 |
| Olga deletes V-12 while D-7 names it | is refused, `blocked`, naming D-7 |
| Olga deletes EX-104 once JE-9 is gone | is done, and D-1 is deleted too |

- **Every document that goes asks its own `delete` line and its own
  class's word**, for whoever deletes. A pointer that is emptied
  changes its document, so it asks that document's `update` line, and a
  finished document, which never changes, holds the delete.
- **All of it, or nothing.** One refusal anywhere refuses the whole.
- Each document deleted has its own event, which names the first as its
  cause, and the actions its class runs on a delete run.
- `delete` answers under `gone` what went with the document and under
  `emptied` what lost a pointer. **`preview_delete` says both before
  anything goes**, under `goes` and `emptied`, and what refuses it under
  `errors`.

A refusal says what holds it, one by one:

```jsonc
{"code": "blocked", "message": "the document EX-104 of Expense is held by 1 other: JE-9 of JournalEntry names it in its pointer expense, which blocks the delete",
 "blockers": [{"kind": "document", "class": "JournalEntry", "id": "JE-9", "why": "names it in its pointer expense, which blocks the delete"}]}
```

The first 100 are named, and `more` counts the rest. A document the
caller may not read is counted under `unseen` and never named.

## Removing a class, an app or a table

It is a designer's work, as defining them is. The maker of a
[free class](free-classes.md#who-changes-and-removes-it) removes that
class too.

| Command | Takes away | Held by |
|---|---|---|
| `remove_class` | the class, its documents, its words, the screens made for it | a class that reads it or points at it, an action that makes or moves its documents, an inlet, a document that names one of its documents, a screen of something else that shows it |
| `remove_app` | the app, its classes and tables as here, its design records, its screens | anything outside the app that depends on what is in it |
| `remove_table` | the table, its rows and their history, its words | a class that reads it, an action that writes it, a screen that shows it |

<!-- a removal -->
| Case | Answer |
|---|---|
| Dan removes Vendor while Document points at it | is refused, `blocked`, naming Document |
| Dan removes a class with 40 documents whose `delete` line is Olga's | is done, and the 40 documents are gone |
| Dan removes a class that says `never` and holds a document | is refused, `blocked`, naming the class itself |
| Olga, who is no designer, removes a class | is refused, `forbidden` |
| Dan removes the app Expenses while JournalEntry of another app points into it | is refused, `blocked`, naming JournalEntry |
| Dan removes the app Expenses once JournalEntry is gone | is done, with its classes and its tables |

- **The `delete` lines are not asked**, since removing a class is
  design. The word `deleting` is.
- **The histories and the events of a removed class's documents stay**,
  as after any delete: the seal of the log covers them. A class defined
  again under the name takes the next version and starts empty. The ids
  of its old documents stay taken, and a variable whose values the
  histories hold keeps its type.
- **`preview_remove`** answers what would go, with how many documents
  and rows, and under `blocked` what holds it. It writes nothing.
- What the engine brings, the app System with its tables and the
  classes `Substitution` and `DesignRecord`, is never removed.
- Actions a removed class's documents had queued to other systems, and
  not yet sent, end as `dead`.

## A document that names a class

A variable of the type `definition` names an app, a class or a table:
`app:Expenses`, `class:Vendor`, `table:Rates`. What it names must be
there. It takes `on_delete` as a pointer does, for the removal of what
it names. A screen says so what it is for and what it shows, and a
removal finds it.

## What the engine does not see

- **A document found by a value**, `LOOKUP(Vendor, name, code = "ACME")`:
  the class that asks holds the removal of the class Vendor, but no
  single vendor. After the delete it finds nothing.
- **A row of a table** that names a document keeps the name.
- **What other systems keep**, an id in a mail or an export.
