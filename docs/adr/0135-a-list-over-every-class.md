# ADR-0135: A list over every class, and a class that is read and keeps nothing

- Status: Accepted (the owner, 2026-12-29: "yes, record accepted"); items 1 to 6, the list over every class, and 7 to 9, a class that is read and keeps nothing, are built, and the rest is not; amends ADR-0040 (item 5: a class without states is read with `live` too), ADR-0076 (items 7 and 9: `live` takes `values`, and `QUERY` a source that is every class), ADR-0092 (item 7: one more name is the engine's), ADR-0038 (`query` and `count` over every class), ADR-0073 (files that are kept for good, and sent compressed) and ADR-0055 (every answer tells how long it took)
- Date: 2026-12-29

## Context

At Acme, Ann opens the first page of the company. It shows what waits
for her, what she started, her expenses of the month and how much is
not finished in each app. Marek approves, and Dan designs the classes
and the page.

The page can only ask class by class. "What I started" is one `query`
for each class of the company, and "not finished" one `flow` for each.
The number of requests grows with the classes. With 100 classes, "not
finished" takes seconds (Performance).

The owner, 2026-12-23, on the first page of an application: a designer
"decides to build a dedicated class, no workflow, just to create a face
for application home screen. Why class? Because he will still need
variables to manage the screen."

What the engine has:

- **`waiting`** answers what waits for somebody in every class at once
  (ADR-0123). Nothing else is answered over every class.
- **A class without states** stores no document and works its values
  out from what it is given (ADR-0040, item 5). `preview` answers its
  values, but not its live lists: `live` asks for the id of a stored
  document, and there is none.

## Decision

### A list over every class

1. **`SystemDocuments` is the documents of every class**, a source of
   `QUERY` and of `LOOKUP`. Its columns are what every document has:

   | Column | Type | What it is |
   |---|---|---|
   | `class`, `app` | text | the class, and the app the class belongs to |
   | `id`, `title`, `state` | text | as on the document |
   | `finished` | bool | the state is a final one |
   | `version` | number | the version of the document |
   | `created_at`, `updated_at`, `state_entered_at` | datetime | when it was made, last changed, and brought to its state |
   | `created_by`, `updated_by`, `state_entered_by` | text | by whom, the id of a user |

   A list over one class gains the last three as columns too, so that a
   column has one name everywhere. Totals by group (ADR-0090) work over
   both.

2. **Each reader gets the documents the read rule of each class gives
   them**, as in a list over one class. The classes are those `waiting`
   answers for (ADR-0123, item 6): every class with states, but for the
   engine's own and those of the app `System`. The title is shown to
   whoever may read the document, as in every answer.

3. **Where it may stand.** In a live variable. A triggered variable, a
   guard or a rule that names it is refused with `not_allowed` when the
   class is defined: what it lists depends on who reads. And as the
   `class` of the commands `query` and `count`, for a caller who has no
   class to ask through, such as an agent:

   ```json
   {"class": "SystemDocuments", "where": "NOT finished AND CREATEDBY() = USER()", "order": ["-created_at"], "limit": 20}
   ```

   Each document in the answer says its class, as today.

4. **It is one statement to the store**, made of one part for each
   class: its read rule, the condition, the order and the page. A class
   that the condition rules out, by its name or its app, is not read at
   all. Past 500 classes, the most SQLite joins in one statement, it is
   two statements, put in order together. The rule of ADR-0075, item 6,
   for a question no index serves holds here too: `query` and `count`
   are stopped after the time the database allows, and so is a list
   read with a `where` of the reader's own.

5. **The name is the engine's.** A new class or table called
   `SystemDocuments` is refused with `reserved_name`. A database that
   has one keeps it, and this source is then left out of that database.
   `list_tables` names it and `get_table` answers its columns, so that a
   designer and an agent find it where they look for sources.
   `table_rows` refuses it with `not_supported`: it is no table, since
   its rows differ from reader to reader.

6. **It is not a command for each number a business wants.** "Started
   by me", "not finished" and "finished this week" are formulas in a
   class, which a designer reads and changes. The owner drew this line
   for ADR-0123.

### A class that is read and keeps nothing

7. **`live` takes `values` in place of `id`, for a class without
   states.** The values are what a caller would give a document. Those
   left out have their defaults, computed variables are worked out, and
   the live variable is worked out on that:

   ```json
   {"class": "Desk", "variable": "expenses", "values": {"month": "2026-12-01", "project": "P7"}, "limit": 50}
   ```

   On a class with states `values` is refused with `not_allowed`, and on
   one without `id` is.

8. **What is asked of the caller.** The read rule of the class, over
   the values given, with `CREATEDBY()` the caller, and the read right
   of the live variable. A value is checked as `create` checks it: its
   type, its `values`, its range, and that a pointer names a document
   the caller may read. The create rule is not asked, and neither is
   `required`, since nothing is made. `ID()` and `REF()` are blank.

9. **Nothing is written**: no document, no event, no id is taken. The
   read runs beside the writer and waits for no commit. A list is read
   with the reader's eyes, as every live value is (ADR-0076, item 2),
   so nobody sees by it what a `query` would not show them.

### What a list says beside its rows

10. **`"titles": true` answers the titles of the documents that the
    answer points at**, for `get`, `query` and `live`, by pointer:

    ```json
    {"titles": {"Vendor:V-12": "Globex", "Project:P7": "New warehouse"}}
    ```

    One the caller may not read, or that is gone, is left out. It is one
    statement for each class pointed at. Today a page asks for them in a
    second round.

11. **`"count": true` answers how many rows there are in all**, for
    `query` and for a `live` list: `count`, and `at_least` when the
    engine stopped at 10,000.

### Less to carry

12. **The server compresses what it sends**, with gzip, to a caller who
    says it takes it: answers over 1,400 bytes, and the files of pages.
    Not the files of documents, which mostly are compressed already, not
    a stream of changes, and not an answer that holds a secret shown
    once. It is the standard library's, so no dependency is added.

13. **A file of pages whose name carries its own version is kept by the
    browser for good**: one with 16 hexadecimal digits or more between
    two dots, as `people.5a1c09e2b7d4f613.js`. Every other file is asked
    about at each visit, as today.

### How long an answer took

14. **Every answer to a command says how long the server worked on it**,
    in the header that browsers know for this:

    ```
    Server-Timing: engine;dur=1.9
    ```

    The time is in milliseconds. A page can then say which part of a
    wait was the server's and which was the way.

## The case

Dan defines two classes. The page is drawn from the second, which has no
states: `month` and `project` are what a person picks, and the rest is
worked out from them.

```json
{
  "name": "Expense",
  "app": "Expenses",
  "label": "Expense",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true, "label": "Number"},
    "spent_on": {"type": "date", "required": true, "label": "Spent on"},
    "amount":   {"type": "money(2)", "required": true, "label": "Amount"},
    "project":  {"type": "text", "label": "Project"}
  },
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "submit", "from": "draft", "to": "submitted", "label": "Ask for approval"},
    {"name": "approve", "from": "submitted", "to": "approved", "label": "Approve"}
  ],
  "access": {
    "read": "CREATEDBY() = USER() OR INGROUP(\"approvers\")",
    "create": "TRUE",
    "update": "STATE() = \"draft\" AND CREATEDBY() = USER()",
    "delete": "FALSE",
    "transition": {"submit": "CREATEDBY() = USER()", "approve": "INGROUP(\"approvers\")"}
  }
}
```

```json
{
  "name": "Desk",
  "label": "Desk",
  "description": "What a person picks on the first page, and the lists worked out from it. It has no states, so nothing of it is kept.",
  "variables": {
    "month":    {"type": "date", "label": "Month", "default": "DATE(YEAR(TODAY()), MONTH(TODAY()), 1)"},
    "project":  {"type": "text", "label": "Project"},
    "expenses": {"label": "Expenses of the month", "mode": "live",
                 "formula": "QUERY(Expense, {number, spent_on, amount, project, state}, spent_on >= THIS.month AND spent_on < ADDMONTHS(THIS.month, 1) AND (ISBLANK(THIS.project) OR project = THIS.project), {-spent_on})"},
    "started":  {"label": "Started by me", "mode": "live",
                 "formula": "QUERY(SystemDocuments, {title, class, state, created_at}, CREATEDBY() = USER(), {-created_at})"},
    "open":     {"label": "Not finished", "mode": "live",
                 "formula": "QUERY(SystemDocuments, {app, COUNT(id)}, NOT finished)"}
  },
  "access": {"read": "TRUE", "create": "FALSE", "update": "FALSE", "delete": "FALSE"}
}
```

Ann opens the page, and it sends four requests together: `waiting` and
the three lists. She picks November, and the page asks for `expenses`
alone, since no other list reads `month`. Marek opens the same page and
gets his own lists: `expenses` shows him everybody's, because the read
rule of Expense lets approvers read them. When somebody adds a class next
year, `started` and `open` hold its documents too, and nobody changes the
page.

## Performance

Measured on 2026-12-29 on the developer's machine, through a server on
the same machine, with no network. The database: 100 classes of
requests, 149,500 documents, 100,000 of them in one class.

**A list over every class.** Class by class as a page asks today, on the
engine as it is, all requests sent together, against one statement
written by hand with a simple read rule in each part. The least, the
middle and the most of nine runs:

| What is asked | Class by class | One statement |
|---|---|---|
| the newest 50 that somebody started | 100 requests: 37, 40 and 2,665 ms | 17, 18 and 20 ms |
| the same, for somebody who started nothing | not measured | 41, 42 and 49 ms |
| not finished, by app | 100 requests: 1.5, 4.6 and 6.1 s | 11, 12 and 14 ms |

The server lets eight reads work at once, and one that waited a tenth of
a second goes ahead beside them. That holds for quick reads. Where many
are not quick, or the connections must be opened first, the waiting ones
go ahead, open connections of their own, and slow each other. Sent eight
at a time, the 100 requests of the last row take 0.6 s in place of 1.5
to 6.1 s. One statement needs one connection.

**Compressed.** The 21 definitions of a real app, 99 KB, come to 30 KB in
0.7 ms (measured on 2026-12-23).

**The budgets this record adds**, each with a benchmark in the gate when
it is built:

- the newest 50 documents over 100 classes and 150,000 documents: under
  50 ms;
- a live list on a class without states takes no longer than the same
  list on a stored document;
- no budget of a commit changes: nothing here is in a commit.

Not measured: a database on Postgres.

## How it is proved

- For each class of the conformance suites, a list over `SystemDocuments`
  holds exactly the documents that `query` gives the same reader: a
  person, an agent acting for somebody, a content administrator and a
  caller from outside.
- The case above is played by a test, as every chapter of the manual is,
  on SQLite and on Postgres.

## Consequences

- No new command. `live` gains one member, and the commands that read
  documents two. No change to the storage or the bytecode; the class
  format gains one name that a formula may use.
- Classes can be added to a database and no page grows slower by another
  request.
- A class that lists `SystemDocuments` depends on no class by name, so it
  holds none in place when one is removed (ADR-0133).
- An agent asks "what did I start" of every class in one call.

## What the building showed

Items 1 to 6 were built on 2026-12-29. Where the building differs from
what stands above, or adds to it:

- **One statement past 500 classes too** (item 4). SQLite joins at most
  500 parts in one statement, and takes parts of parts, so nothing is
  put in order twice. A test asks over 520 classes.
- **A row of a list says its class beside its id**, whatever columns the
  list names: an id is one document's in its class alone. A row of
  totals says neither, as in a list over one class.
- **`REF()` in a condition over every class is refused** with
  `bad_formula`: a pointer names one class. `ID()`, `STATE()` and the
  functions that say who and when read the row, as in every list.
- **The lineage of a value worked out of `SystemDocuments`** (ADR-0099)
  is refused with `not_allowed` for now.
- **Every table command refuses it** with `not_supported`, not
  `table_rows` alone.
- **The case was played with a state on Desk**, a final one, until a
  class without states could be read.

Measured on the developer's machine in the engine's own benchmarks, on
100 classes with 150,000 documents made over two years, 60,000 of them in
one class, each class with a read rule. The middle of the runs, without
a server between:

| What is asked | Time |
|---|---|
| the newest 50 | 6 ms |
| the newest 50 that somebody started, of the 500 they did | 24 ms |
| the same, for somebody who started nothing | 34 ms |
| not finished, by app | 18 ms |

The first is in the gate, `BenchmarkEveryNewest`; its budget is 50 ms.
A program that keeps the copy in DuckDB answers this list from the store,
and a test holds its answers to those of a program without the copy.

Items 7 to 9 were built on 2026-12-30. Where they add to what stands
above:

- **Only what is read is worked out**: the defaults and the computed
  variables that the live variable and the rules over it read. One that
  fails is refused where a list reads it, and stands in no other list's
  way.
- **A lookup in a default is made with the eyes of the reader**, as the
  live variable's own is, since no commit makes it. A reader the `read`
  line of a table does not let through is refused.
- **An `id` on a class without states is refused** with `not_allowed`, as
  `values` on a class with states is.
- **The `choices` of a pointer** (ADR-0128) are not asked: they are a
  list of the class, and what a page offers to pick from.
- **A file named in a value is not looked for.**

`BenchmarkLiveListOnValues` is in the gate. The hundred invoices of one
order take 0.57 ms on a class without states, given the order as a value,
and 0.55 ms on the order itself: the same within what two runs differ by.

## What was weighed

| | Why not |
|---|---|
| Several reads in one request, a command `read_many` | It was the first part of this record. The owner had asked for it, "maybe even 1 question for whole page", and struck it on 2026-12-29 when it was measured: from a browser to a test server over the internet, one small request takes 35 ms, 8 sent together 37 ms and 42 together 41 ms. ADR-0055 goes on leaving it out |
| A view over all documents, as the system tables are | A view shows every reader the same rows |
| A command for each common list | The owner's line in ADR-0123: no ready query for each business question |
| A stored document for each person, with what they picked | Every pick would be a commit with its history |
| A new command for a class without states | `live` asks the same thing already, and only lacks the values |

## Left out

- **`SystemDocuments` in a triggered variable, in the copy in DuckDB and
  in the views for analysts.**
- **An index on who made a document.** Without one, somebody who started
  little has every document looked at: 42 ms above.
- **A faster `flow`.** It takes 0.42 s on the class of 100,000.
- **Requests over plain HTTP**, where a browser sends six at a time: a
  page with many blocks then waits longer. A server for people is served
  over HTTPS.

## The owner's words, and what is the writer's

The owner's: a class without a workflow whose variables manage a screen;
that performance comes first; and that these four parts stay and
`read_many` goes. He accepted what the engine is to gain with the record
of the page on 2026-12-23.

The writer's, each open to his strike and accepted with the record:
every name and every shape above; the limits of 10,000 counted and 1,400
bytes; that `query` and `count` take `SystemDocuments` too (item 3);
that the create rule and `required` are not asked (item 8); item 13; and
item 14. The time was told in the part he struck. It is kept here in a
smaller form, because a page is to say how much of a wait was the
server's.
