# ADR-0133: What others depend on is not deleted: a refusal names what holds it, and what goes with it goes in one commit

- Status: Accepted (the owner, 2026-12-22: "accept ADR-0133 and build it"); the engine built on 2026-12-22; amends ADR-0039 (item 1: a document in a terminal state may be deleted where its class says so), ADR-0049 (a delete asks the class's word on deleting beside its line, and goes down the pointers marked to go with it), ADR-0082 (item 2: a refusal names every table and class that holds it, a screen holds a table too, and a table goes with its app), ADR-0083 (a class and an app removed are lines of the log of definitions), ADR-0077 and ADR-0082 (removing an app and a class, which both left to a record of their own), ADR-0116 (its open point, deleting a document that others name), ADR-0055 (three commands join the table: `remove_class`, `remove_app`, `preview_remove`; `delete` and `preview_delete` answer what goes with the document)
- Date: 2026-12-22

## Context

The owner, 2026-12-22: "can you check the status of functionality of
'Deleting apps, classes, documents and tables.' - what can be done, who
can do it, under what conditions. I think we have to sort it out. I
have a feeling it's messy now."

It was. On engine main 0d38257:

- **An app and a class** cannot be removed at all, by anybody. ADR-0077
  and ADR-0082 each left it to "a record of its own", and none was
  written. A class made to try something stays for good, with its
  documents.
- **A document** is deleted with `delete`, as the class's `delete` line
  lets. A class without the line lets only a content administrator,
  with a reason. A document in a terminal state is refused to everybody
  (ADR-0039, item 1). Its history and its events stay. A document that
  points at it keeps pointing at nothing: ADR-0116 left that open.
- **A row of a table** is deleted with `delete_rows`, as the table's
  `write` line lets.
- **A table** is removed with `remove_table`, by a designer. It is
  refused while a class reads it or an action of a class writes it,
  and the refusal names the first such class only.

Then the owner: "I think we should establish some rules on this one.
Check dependencies and assure cascaded delete." And, of a guard on the
class for deleting its documents: "We need this guard for classes,
which are formal from business standpoint", an invoice, a contract.

The case is Expenses. Jan files Expense EX-104; its receipt is
Document D-1, which names EX-104. Journal Entry JE-9 books EX-104.
Document D-7 is an invoice from Vendor V-12. Olga, of the group
`accounts`, decides the documents. Dan, a designer, made the class
Scratch with 40 test documents, and the screens of Expenses: Vendor's
own screen, and the Expenses screen with a table of vendors on it.

## Decision

1. **What others depend on is not deleted, and a refusal names what
   holds it.** The owner's words: "An object, where other objects
   depend on it cannot be deleted. A delete attempt, should name
   blocking objects." It holds for the four: an app, a class, a
   document and a table. What is marked to go with the thing deleted
   holds nothing: it goes too (items 3, 6, 7).

2. **A class says whether its documents may be deleted**, in one word
   on the class, `deleting`, with four values:

   | `deleting` | Studio says | a document may be deleted |
   |---|---|---|
   | `any` | Any | in any state |
   | `never` | Never | in no state |
   | `finished` | Only finished | only in a state of `final` |
   | `unfinished` | Only unfinished | only in a state not in `final` |

   A class that leaves it out says `any`, the owner's default, for a
   new class and for every class defined before this record. The word
   holds for everybody: the `delete` line, a content administrator's
   reason and a substitution get past it in no case. The `delete` line
   still says who may, within what the word lets. `never` is the guard
   of a formal class. The only way past it is a designer defining a
   version of the class that says otherwise, and the log of definitions
   keeps who did and when.

   Item 1 of ADR-0039 changes for a delete only: a document in a
   terminal state may be deleted where the word lets. It is still never
   changed (item 4 below relies on that).

3. **A pointer says what becomes of it when the document it names is
   deleted**, in one word on a `ref`, `on_delete`:

   | `on_delete` | Studio says | when the document named is deleted |
   |---|---|---|
   | `block` | Blocks the delete | the delete is refused while this document names it |
   | `cascade` | Deleted with it | this document is deleted too |
   | `empty` | Emptied | the pointer is emptied, and this document stays |

   A pointer that leaves it out says `block`: nothing goes without
   somebody having chosen so. A list of pointers takes the word for
   each of its pointers, and `empty` takes the one pointer out of the
   list. A pointer inside the lines of a document takes it too.

4. **A delete goes down the chain, in one commit.** The documents a
   `cascade` pointer names as gone are deleted with the first, and
   those that point at them as their pointers say, and so on. Each
   document is deleted once, however many ways reach it. Every document
   the chain deletes asks, for the caller, its own `delete` line and
   its own class's `deleting` word, as a delete of it alone would. A
   pointer `empty` changes its document, so that document asks its
   `update` line, and a document in a terminal state, never changed,
   holds the delete. Any refusal anywhere refuses the whole: nothing is
   deleted and nothing emptied. Each document deleted has its own
   event, which names the first delete as its cause (ADR-0050), and
   each class's actions on a delete run for it, as for a delete alone.

   Jan deletes EX-104 while it is a draft. Its receipt D-1 says
   `"expense": {"type": "ref", "class": "Expense", "on_delete":
   "cascade"}`, so it goes too, if Jan may delete D-1. Document's
   `delete` line is Olga's group's, so the delete is refused and names
   D-1. Once JE-9 books EX-104, JE-9's pointer, which says nothing,
   holds it, and Olga's delete is refused and names JE-9.

5. **The refusal names the blockers**, with the code `blocked`, under
   `blockers`, each with what it is, its name or its class and id, and
   why it holds:

   ```json
   {"code": "blocked", "message": "the document EX-104 of Expense is held by 2 others",
    "blockers": [
      {"kind": "document", "class": "JournalEntry", "id": "JE-9", "why": "names it in its pointer expense, which blocks the delete"},
      {"kind": "document", "class": "Document", "id": "D-1", "why": "goes with it, and jan may not delete it: the delete line of Document is INGROUP(\"accounts\")"}
    ],
    "unseen": 0, "more": 0}
   ```

   A blocker the caller may not see is counted under `unseen`, never
   named: a document one may not see does not exist for them
   (ADR-0049, item 3). The first 100 blockers are named, and `more`
   says how many follow.

6. **`remove_class` takes a class away with its documents.** It is a
   designer's, as defining one is. Its documents go with it, each only
   where the class's `deleting` word lets: under `never` the removal is
   refused while the class holds any document, under `unfinished`
   while it holds a finished one, under `finished` while it holds one
   still moving. The `delete` line is not asked: removing a class is
   design, not the work of people on documents. These hold it, each
   named:

   - another class whose formula reads it, or that points at it;
   - an action of another class that makes or moves its documents;
   - an inlet whose messages become its documents;
   - a document of another class that points at one of its documents
     with `block`, or with `empty` in a terminal state;
   - a screen of something else that shows its documents (item 9).

   A screen made for the class goes with it (item 9), and so do its
   words in every language. The log of definitions has a line `class
   removed`, with who and when, as for a table (ADR-0083). As for every
   delete, the histories of its documents and their events stay: the
   seal of the log covers them (ADR-0103). A class defined again under
   its name takes the next version, and the ids of its old documents
   stay taken.

   Dan removes Scratch, whose word is `any`: its 40 documents go with
   it, though its `delete` line is Olga's. Had Scratch said `never`,
   the removal would be refused and say that it holds 40 documents.

7. **`remove_app` takes an app away with what is its own**: its
   classes, each as item 6, its tables, each with its rows as
   `remove_table` takes them, its design records (ADR-0114), whose
   `delete` line is not asked, and its screens. It is a designer's.
   What outside the app depends on any of them holds it, named. All of
   it goes in one transaction, or nothing does. The log of definitions
   has a line `app removed`. The app `System` and the classes and
   tables the engine brings are never removed.

8. **`remove_table` names every blocker**, not the first, and a screen
   that shows the table holds it too (item 9). The rest is ADR-0082's.

9. **A screen tells the engine what it is for and what it shows.** A
   variable may name an app, a class or a table, with the type
   `definition`, in the form a design record's link takes (ADR-0114):
   `app:Expenses`, `class:Vendor`, `table:Rates`. It takes `on_delete`
   as a pointer does, for a removal of what it names. Studio's class
   `Face` keeps its screens so:

   ```json
   "app":   {"type": "definition", "on_delete": "cascade", "label": "App"},
   "of":    {"type": "definition", "on_delete": "cascade", "label": "Class"},
   "shows": {"type": "array<definition>", "label": "Shows",
             "description": "The classes and tables whose documents and rows the page shows."}
   ```

   Vendor's own screen says `"of": "class:Vendor"` and goes with
   Vendor. The Expenses screen says `"shows": ["class:Vendor"]`, which
   leaves `on_delete` out and blocks: removing Vendor is refused and
   names that screen. So the engine knows the screens without reading
   a page, and an agent that removes Vendor through the door meets the
   same refusal as Dan in Studio.

10. **A preview says it all before anything goes.** `preview_delete`
    answers, besides what it answers today, the documents that would
    go with it, the pointers that would be emptied, and the blockers.
    `preview_remove`, with `class`, `app` or `table` and a name,
    answers what would go, counted by class and table, and the
    blockers. Both write nothing.

The whole of a class with both words, Document of Expenses:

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

A draft document may be deleted, by `accounts`; a booked one by nobody.
Deleting its expense deletes it; deleting its vendor is refused while
it names the vendor.

## Details settled while building

- **A delete the class's word does not let** is refused with
  `not_allowed` at `/deleting`, whatever the state. `terminal` is said
  of a change only.
- **`preview_delete` says what refuses the delete under `errors`**, the
  blockers with it, so that one place says whether it would go through;
  what would go and what would be emptied stand under `goes` and
  `emptied`. The delete itself answers `gone` and `emptied`. In Go,
  `DB.DeleteAll` answers them and `DB.Delete` stays as it was.
- **A computed pointer holds nothing** and takes no `on_delete`: it is
  worked out from values, as a `LOOKUP` finds a document.
- **A column of a table takes no `on_delete`.** A row may hold a `ref`,
  and keeps the name of a document that was deleted.
- **A chain takes at most 10,000 documents with it**, the most one
  command moves (ADR-0048); a removal has no such bound.
- **A guard or an access line that looks into a table** holds the
  table's removal, as a variable does. ADR-0082 had seen variables only.
- **The actions of a removed class on a delete do not run**, since the
  class that would run them is gone; those of a document of another
  class that goes along do. An action its documents had queued to
  another system and not sent ends `dead`; its schedules wait no more.
- **A class that never had a document leaves no storage** when it is
  removed, and is defined again with any types. One that had documents
  keeps its histories, so a variable the histories hold a value for
  comes back with the type it had, or under another name, as ADR-0039
  says of any class.
- **An app imported with its documents** is not asked whether a
  `definition` in them names something there.

## What the engine sees, and what it does not

It sees every dependency this record names: the classes and tables a
formula reads, the pointers, the actions, the inlets, and, by item 9,
the screens. It does not see:

- **A document found by a value**, `LOOKUP(Vendor, name, "Acme")`, not
  by a pointer. The class that reads Vendor holds Vendor's removal; it
  holds no single vendor's delete, and after the delete the lookup
  finds nothing.
- **The rows of a table that an action wrote for a document.** ADR-0117
  would name the document on the row; it is not built, and when it is,
  such a row keeps the name of a deleted document, as a history does.
- **What other systems keep**: an id in an outside system, an export,
  a link in an e-mail. No database can see those.

## The owner's words, and what is the writer's

The owner's, all of 2026-12-22, each an answer to a question put one
at a time:

- that what others depend on is not deleted, and that a refused delete
  names what blocks it (item 1);
- that a class has a guard on deleting its documents, for the classes
  formal for the business; that it has four choices, Never, Any, Only
  finished, Only unfinished; that "Only finished" means "all documents,
  which are in state marked as Final State"; and "keep Any as default",
  for the classes defined before too: "We don't have any existing
  production classes yet" (item 2);
- that a pointer may delete what names it, block, or be emptied, and
  "blocks the delete by default" (item 3);
- "every document asks its own delete line" (item 4);
- "its documents go with it", for a class (item 6);
- "they go with it", the classes, tables and design records of an app
  (item 7);
- "the screen goes with it", a screen made for a class or an app
  (item 9);
- that designers remove classes and apps, that the class's word still
  holds, and that the documents' `delete` line is not asked: "agreed"
  (items 6 and 7).

The writer's, each his to strike:

- the names `deleting`, its four values, `on_delete`, its three
  values, the type `definition`, the variable `shows` of `Face`, the
  code `blocked` and the members `blockers`, `unseen` and `more`;
- item 2: that the word holds for a content administrator too, with no
  reason that gets past it;
- item 4: that a pointer `empty` asks its document's `update` line, and
  that a terminal document's pointer that would be emptied holds the
  delete;
- item 5: that a blocker the caller may not see is counted, not named,
  and that 100 are named at most;
- item 6: that the histories and events of a removed class's documents
  stay, and their ids stay taken; that an inlet holds a class's removal
  rather than going with it; that design records about a removed class,
  not about its app, stay, their link naming a thing that is gone, as a
  design record's link may (ADR-0114);
- item 9: that a screen tells the engine what it shows through a
  variable of the type `definition`, and not by the engine reading the
  page;
- item 10: the command `preview_remove`.

## Consequences

- FadoDB Studio: the class's "Deleting documents", with the four
  choices; a pointer's "When the document it names is deleted", with
  the three; "Remove class…" and "Remove app…" on the tree, beside
  "Remove table…", each asking first and showing what would go; a
  refusal that lists its blockers, each one opening; a Delete button
  that shows what would go with the document before the second press;
  the class `Face` with `app`, `of` and `shows` as item 9 writes them.
  A record of Studio's own says how.
- An agent deletes and removes with the same commands a person's
  screen uses, and meets the same refusals.
- A test class, a test app and their documents can be taken away.
- The manual's chapters on documents, classes, apps and tables say who
  may delete and remove what, and when, and play it.

## Left out

- **Deleting by a condition**, every document of a class before 2026.
- **A bin**: bringing back a deleted document, class or app.
- **Deleting finished documents after a time**, for a rule of
  retention.
- **Removing a schema, an action and a group.** An action belongs to an
  app by ADR-0129, which is open.
- **The rights of a free table** (ADR-0112), which keeps its own
  `delete`.

## Performance

No hot path is touched: a commit that deletes nothing asks nothing new.
A delete asks, for each class that may point at the document's class,
one read of the index on that pointer: the index on a list of pointers
is there (ADR-0116, item 17), and so is the one on every `ref` of a class
(ADR-0075, item 2). A `ref` inside an object or the lines of a document
has none, and is looked for in its table. A removal reads
the definitions it may touch, which the engine holds in memory, and
counts the documents of the class in one read of each.
