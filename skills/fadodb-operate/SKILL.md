---
name: fadodb-operate
description: Run a FadoDB process on behalf of a person or a system. Create documents, set values, move transitions, read, filter and query, always as a principal, with an idempotency key on every commit and a preview before it. Use this skill whenever an agent has to act on records that live in FadoDB, such as submit, approve, pay, close, reopen, update, retry or resume a document, find out what a document allows next, or explain why a transition or a change was refused. Use it even when the request names the business object, the invoice, the permit, the leave request, and never says FadoDB.
metadata:
  hat: operator
  status: written
---

# Operate a FadoDB process

**Status: written, 2026-11-14.** This page says how to work on the
documents of a class that exists: what to read in the manual, one
piece of work command by command with the engine's own answers, and
what goes wrong most often. A test on each push defines the class this
page shows, sends its commands and compares the answers with the ones
below.

## Read first

| Read | For |
|---|---|
| [`docs/manual/commands.md`](../../docs/manual/commands.md) | every command: the JSON it takes and the JSON it answers. Check a command here before you send it |
| [`docs/manual/notions/who-may.md`](../../docs/manual/notions/who-may.md) | what a class asks about its caller, and what a caller who may not see is told |
| [`docs/manual/notions/states-and-transitions.md`](../../docs/manual/notions/states-and-transitions.md) | the two questions before every move, and values given with a move |
| [`docs/manual/notions/history-and-the-log.md`](../../docs/manual/notions/history-and-the-log.md) | versions and events, the key of a command sent twice, previews |
| [`docs/manual/notions/time.md`](../../docs/manual/notions/time.md) | what moves by itself, and reading as of another day |
| [`docs/manual/refusals.md`](../../docs/manual/refusals.md) | every code the engine answers with, and what it means |
| [`docs/manual/naming-the-caller.md`](../../docs/manual/naming-the-caller.md) | what the program that runs you tells the engine about you. You never say who you are |
| [`docs/manual/the-outbox-and-the-worker.md`](../../docs/manual/the-outbox-and-the-worker.md) | for an operator who is an administrator: the queue of actions, and a dead one |
| [`docs/manual/the-log-of-reads.md`](../../docs/manual/the-log-of-reads.md) | for an operator who is an administrator: who saw what past a rule, and why |
| [`docs/manual/the-log-of-refusals.md`](../../docs/manual/the-log-of-refusals.md) | what was tried on a document and refused, by whom and by which rule; what a refusal of yours leaves |
| [`docs/manual/every-log-at-once.md`](../../docs/manual/every-log-at-once.md) | for an operator who is an administrator: `log`, every log in one list, when somebody asks what happened |

## A piece of work, command by command

The class. An employee files an expense, and the approver it names
approves it, up to 5000.00, or rejects it with a note.

```json
{
  "name": "Expense",
  "title": "\"Expense of \" & employee",
  "variables": {
    "employee": {"type": "text", "default": "USER()"},
    "approver": {"type": "text", "required": true},
    "what":     {"type": "text", "required": true},
    "amount":   {"type": "money", "scale": 2, "required": true},
    "note":     {"type": "text"}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved", "rejected"], "final": ["approved", "rejected"]},
  "transitions": [
    {"name": "file",    "from": "draft", "to": "filed",    "guard": "AMOUNT(amount) > 0"},
    {"name": "approve", "from": "filed", "to": "approved", "guard": "AMOUNT(amount) <= 5000"},
    {"name": "reject",  "from": "filed", "to": "rejected", "guard": "NOT ISBLANK(note)"}
  ],
  "access": {
    "read":   "employee = USER() OR approver = USER()",
    "create": "INGROUP(\"everyone\")",
    "update": "employee = USER() AND STATE() = \"draft\"",
    "delete": "FALSE",
    "transition": {
      "file":    "employee = USER()",
      "approve": "approver = USER()",
      "reject":  "approver = USER()"
    }
  },
  "rights": {
    "filed": {
      "*":    {"write": "FALSE"},
      "note": {"write": "approver = USER()"}
    }
  }
}
```

The situation. Ola filed three expenses: `E-1`, a taxi for 120.00 PLN,
and `E-2`, a conference for 8000.00 PLN, both with the approver
`claims-agent`; and `E-3`, a lunch, with the approver `marek`. The
program that runs you tells the engine that you are `claims-agent`,
an agent. It is 10:00 on 16 November 2026.

**1. Ask what waits for you.** One command, over every class, and no
loop: you do not read the classes to find out. It answers the
documents you may change or move, the longest waiting first, each with
its transitions as step 2 answers them.

<!-- command: waiting -->
```jsonc
{}
```

<!-- answer -->
```jsonc
{
  "waiting": {
    "for": "claims-agent",
    "count": 2,
    "classes": [{"class": "Expense", "count": 2}],
    "documents": [
      {
        "class": "Expense", "id": "E-1", "title": "Expense of ola", "state": "filed", "version": 2,
        "since": 1794819600, "created_by": "ola", "change": false,
        "transitions": [
          {"name": "approve", "to": "approved", "enabled": true},
          {"name": "reject", "to": "rejected", "enabled": false, "code": "guard_false"}
        ]
      },
      {
        "class": "Expense", "id": "E-2", "title": "Expense of ola", "state": "filed", "version": 2,
        "since": 1794819600, "created_by": "ola", "change": false,
        "transitions": [
          {"name": "approve", "to": "approved", "enabled": false, "code": "guard_false"},
          {"name": "reject", "to": "rejected", "enabled": false, "code": "guard_false"}
        ]
      }
    ],
    "more": false
  }
}
```

The two expenses that name you wait for you; Marek's does not. A
guard hides no document: `E-2` is yours to decide though neither
transition is `enabled` as it stands, and step 4 shows why. When a
person connected you, the answer is that person's: `for` says whose.

**2. Ask what a document allows.** `enabled` says whether you may take
the transition now, as the document stands, and `code` why not.

<!-- command: transitions -->
```jsonc
{"class": "Expense", "id": "E-2"}
```

<!-- answer -->
```jsonc
{
  "transitions": [
    {"name": "approve", "to": "approved", "enabled": false, "code": "guard_false"},
    {"name": "reject", "to": "rejected", "enabled": false, "code": "guard_false"}
  ]
}
```

**3. Look before you move.** A preview runs the whole command and
writes nothing. One that would be refused answers the refusal, with
the guard in the hint: 8000.00 is above 5000.

<!-- command: preview -->
```jsonc
{"class": "Expense", "id": "E-2", "transition": "approve"}
```

<!-- answer -->
```jsonc
{
  "error": {
    "code": "guard_false",
    "message": "the guard of approve is not TRUE for the document in filed",
    "hint": "the guard: AMOUNT(amount) <= 5000"
  }
}
```

**4. Move, with the values the move needs and a key.** `reject` was
blocked in step 2 only because the note was blank. Values given with a
transition are written first, and the guard is asked then. The key
names this one command.

<!-- command: transition -->
```jsonc
{
  "class": "Expense",
  "id": "E-2",
  "transition": "reject",
  "values": {"note": "above the limit of 5000.00 PLN"},
  "key": "reject-E-2"
}
```

<!-- answer -->
```jsonc
{
  "document": {
    "class": "Expense",
    "id": "E-2",
    "title": "Expense of ola",
    "state": "rejected",
    "version": 3,
    "class_version": 1,
    "created_at": 1794819600,
    "updated_at": 1794823200,
    "state_entered_at": 1794823200,
    "created_by": "ola",
    "updated_by": "claims-agent",
    "state_entered_by": "claims-agent",
    "state_entered_from": "filed",
    "values": {
      "amount": "8000.00 PLN",
      "approver": "claims-agent",
      "employee": "ola",
      "note": "above the limit of 5000.00 PLN",
      "what": "conference in Lisbon"
    }
  }
}
```

**5. Not sure the answer arrived? Send the same command again.** With
the same key the engine answers as it did the first time, word for
word, and writes nothing: the expense is still at version 3.

**6. Read a refusal as an answer.** `E-3` names another approver, so
it is not yours to see. The engine says what it says of an id that was
never used.

<!-- command: get -->
```jsonc
{"class": "Expense", "id": "E-3"}
```

<!-- answer -->
```jsonc
{
  "error": {
    "code": "unknown_document",
    "message": "no document E-3 of class Expense"
  }
}
```

**7. Asked what happened? Read the log.** Each event says who did it,
what they were, and the key the command carried.

<!-- command: events -->
```jsonc
{"class": "Expense", "id": "E-2"}
```

<!-- answer -->
```jsonc
{
  "events": [
    {
      "event_id": "01M7HSBBM0EMY6AY0QD2WXM4MB",
      "class": "Expense",
      "doc_id": "E-2",
      "kind": "created",
      "to_state": "draft",
      "actor_id": "ola",
      "actor_kind": "person",
      "after_version": 1,
      "business_date": "2026-11-16",
      "ts": 1794819600,
      "origin": "command"
    },
    {
      "event_id": "01M7HSBBM0EMY6AY0QD2WXM4ME",
      "class": "Expense",
      "doc_id": "E-2",
      "kind": "transition",
      "name": "file",
      "from_state": "draft",
      "to_state": "filed",
      "actor_id": "ola",
      "actor_kind": "person",
      "before_version": 1,
      "after_version": 2,
      "business_date": "2026-11-16",
      "ts": 1794819600,
      "origin": "command"
    },
    {
      "event_id": "01M7HWS7803G93DXF5JAY1EYM1",
      "class": "Expense",
      "doc_id": "E-2",
      "kind": "transition",
      "name": "reject",
      "from_state": "filed",
      "to_state": "rejected",
      "actor_id": "claims-agent",
      "actor_kind": "agent",
      "before_version": 2,
      "after_version": 3,
      "command_key": "reject-E-2",
      "business_date": "2026-11-16",
      "ts": 1794823200,
      "origin": "command"
    }
  ]
}
```

An `event_id` is made by the engine and differs at every run.

## What goes wrong most often

1. **Sending a refusal again.** `guard_false`, `forbidden`,
   `wrong_state` and `terminal` are answers. The same command gets the
   same answer until the document or the caller changes. Report the
   code and the hint; send again only a command that got no answer at
   all.
2. **A change with no key.** When the answer is lost you cannot tell
   whether the change was made, and a second send makes it twice. Give
   every command that changes something a `key` of its own.
3. **One key for two commands.** A key names one command. A different
   command under a key that was used is refused with `key_reused`.
   **And a change with no version.** You read version 2, somebody
   corrects the amount, and your approval lands on version 3, on
   numbers you never saw. Send `version` with every change to a
   document you read first. `stale_version` is an answer: read again,
   decide again.
4. **Reading `enabled: false` as final.** `transitions` asks the
   guard of the document as it stands. A guard may hold once the
   command brings its values, as `reject` does above: preview with the
   values.
5. **Taking `unknown_document` for "there is no such document".** A
   document you may not see is answered the same way. Say "not found,
   or not mine to see".
6. **A loop over `get`.** `query` and `count` answer in one command,
   and leave out what you may not see. In a filter `USER()` is you.
7. **Changing a finished document.** A document in a final state
   keeps its values: a `set` is refused with `terminal`.
8. **Believing a batch.** `transition_many` answers for each id, with
   the document or its refusal. No error does not mean all moved.
9. **Saying who you are in the command.** The caller comes from the
   program that sends the command, never from the command. The one
   thing a command says is `for`, whom you act for, and that passes
   only while a substitution says so.
10. **Guessing a member.** A member the command does not take is
    refused with `bad_json`, and the hint lists the members it takes.
11. **Waiting for a date to move a document.** A transition with a
    time moves by itself. A guard that reads the clock does not: the
    document stays until a command touches it. `due` lists such
    documents and `refresh` touches one.

## The hat

The operator acts on documents of a class that already exists, on behalf
of the person or the system it serves. It asks what is allowed, previews,
commits with a key, and reads a refusal as an answer rather than an
obstacle. The guards hold whoever is asking, the agent included.

## What works today

| Surface | Mark |
|---|---|
| the Go API: `Create`, `CreateMany`, `Set`, `Reset`, `Refresh`, `Transition`, `Transitions`, `Drain`, `Outbox`, `RetryAction`, `Get`, `Live`, `LivePage`, `Delete`, `Query`, `Count`, `SQL`, `History`, `Events`, `Preview` | shipped |
| a document made by a making, and saved by a move that stays (ADR-0131, accepted): a class may write several ways to make a document, each a transition whose `from` holds `start`. `create` takes `transition`, the name of the making, `{"class": "Request", "transition": "file", "values": {...}}`, and takes the making `create` when it names none; a class that has no `create` refuses such a create with `required` and names its makings in the hint. Before the first screen, `preview` with the class and no `id` answers the makings open to you under `makings`, each with the state it leads to. A transition listed with no `to` stays in its state: take it with `transition`, with the values, and the document is saved where it is. In a class that writes a move `save`, a `set` that gives values takes that move, and is refused with `wrong_state` in a state the move does not name. In Go the making is the option `Making` | on main, not yet in a release |
| many documents moved by one call: `TransitionMany` takes up to 10,000 ids of one class and one transition, moves each that can move in one transaction, and answers for every id with the document or the refusal and its code. No error does not mean that all moved: read the outcomes. Send 1,000 a call. `Key` makes the call safe to send again | shipped in v0.4.1 (ADR-0048) |
| the principal on every call, `As`; the idempotency key, `Key`; a moment for reads and previews, `At` | shipped |
| comments on a document (ADR-0098): `comment` writes words the engine keeps beside a document, with who wrote them, when and on which version; whoever may read the document may comment, in any state; it makes no version and runs nothing, and its event is `commented`. Give a `key`, so a retry writes it once, and the `version` you read. `comments` reads them, oldest first; `history` shows none, `events` shows each | shipped with Phase 8: `docs/manual/comments.md` (ADR-0098, proposed). Released with v0.11.0 (ADR-0121, proposed): comments on words, replies, `resolve`, and suggestions taken with `accept` or turned down with `reject`; what they are is kept in `fado_comment_marks` |
| a question that is too wide (ADR-0075, item 6): a `query` or a `count` whose `where` compares no variable that has an index reads the documents one by one; on a large class it is stopped after five seconds and refused with `too_wide`, and the hint names the variable an index is needed on | shipped with Phase 8. Do not send it again as it is. Begin the `where` with a comparison an index serves: a pointer, `order = REF("Order", "ORD-17")`, the state, the id, or a variable the class indexed; or tell the designer which variable the hint names |
| a list narrowed by its reader (ADR-0105, proposed): the command `live` takes `where` for a variable that is a list, written as the `where` of `query`: `{"class": "Order", "id": "ORD-17", "variable": "invoices", "where": "net > 100", "limit": 50}`. The list answers the rows that meet its own condition and yours, in one question, so `limit`, `offset` and `more` are of the rows that are left | shipped. Ask the list for the rows you want; do not read its pages to leave rows out, for a page is 1,000 rows and the list may be longer. The condition names variables of the listed class, shown by the list or not, and nothing of the document the list belongs to: `THIS.name` is refused. On a list of totals it is asked of the documents before they are grouped. A list that reads a whole class, narrowed by a variable no index serves, can be refused with `too_wide` as a `query` is |
| the two programs: `fadodb` has the analytical engine, DuckDB, and `fadodb-core` is the same program in pure Go without it; `version` says which one you have (`fadodb … with the analytical engine`, or `fadodb-core …`). Every command and answer is the same. A database that `fadodb` serves keeps a copy of its documents, and of the rows of its tables, in `<database>.duckdb` beside its own file, fed by the server and made again when lost. A table of more than 10,000 rows that changed is copied again by the server in the background, some seconds for millions of rows, and its questions are answered from the database meanwhile. `fadodb-core` is enough up to about 100,000 documents in the largest class; a sum, a count, a sorted page or totals over a million documents take it a tenth to a third of a second and the flowchart five seconds, where `fadodb` takes milliseconds. From the repository: `make build` gives `bin/fadodb-core`, `make full` gives `bin/fadodb` (cgo, a C compiler) | shipped with Phase 8 (ADR-0089, proposed): `flow` is answered from the copy, in 19 ms among ten million moves where the store takes 18 seconds, and so are a count and the total of a live `LOOKUP` or of a figure over a list that no index narrows, in milliseconds; so is a page of a list that the store does not find in five milliseconds; everything inside a commit is the store's; while the copy is being made or is a long load behind, the store answers and no question waits; the settings `analytics.memory` (2GB when not given) and `analytics.threads`; it says at its start whether it keeps the copy; `fadodb` is built and tried for Linux and macOS on amd64 and arm64 and for Windows on amd64, and a release attaches it beside `fadodb-core`, from v0.8.0 on; for containers there is an image of each from then on, `ghcr.io/fadodb/fadodb:<version>` with the engine and `:<version>-core` without, and a database the first serves keeps its copy in the volume beside the database |
| a database on Postgres (ADR-0104): `fadodb` makes, serves and checks a database that is one schema of a Postgres database, by its address, `postgres://user@host:5432/database?schema=name`, wherever a command takes a file; `fadodb-core` opens files only and answers `not_supported`, and of the libraries of C the full one, `libfadodb`, opens such a database and `libfadodb-core` does not. Every command and answer is the same. What an operator meets there: the `sql` command reads as a second user of Postgres, made by the operator and named with `--sql-reader`, and answers `not_supported` without one; a write waits up to five seconds for the write of another program and is then refused with `storage`, so send it again; files kept in a directory are refused; the copy for the analytical engine is kept only when the settings name a folder, `analytics.folder`. An address is printed without its password: keep the password in Postgres's password file | shipped with Phase 10: `docs/manual/a-database-on-postgres.md` (ADR-0104, proposed). Measured beside a database in a file in `docs/perf/v0.10.0.md`: a commit is three trips to the server, 2.2 ms for a transition with Postgres beside the program, most of it the wait for the disk |
| what a guard saw (ADR-0078, item 4): a refusal `guard_false` carries, under `brought`, the values that were brought for the guard when you asked for the transition, such as `{"limit": "5000.00"}`. The document you read may show an older value: report the brought one, and read the document again before you decide anything more. `transitions` and `preview` bring the same values and write nothing, so ask them what is open rather than working a guard out yourself | shipped with Phase 8 |
| who may refresh (ADR-0078, item 3): a `refresh` that names a variable whose `write` right does not let you bring it again is refused with `forbidden`, the variable and the line of the rights; a `refresh` that names none brings what you may bring and leaves the rest. It is an answer, like any `forbidden`: do not send it again | shipped with Phase 8 |
| the version a command saw (ADR-0078, item 2): `Saw`, the member `version`, on `set`, `reset`, `refresh`, `transition` and `delete` and on `preview` and `preview_delete`; `SawEach`, the member `versions`, on `transition_many` and `preview_many`, one for each id, `null` for none. A document at another version refuses the command with `stale_version`, status 409, and nothing is written; the event of a command that was taken keeps the version under `seen_version`. A command without it acts on the document as it is. `docs/manual/guides/act-on-what-you-read.md` | shipped with Phase 8 |
| who may operate: `Outbox`, `RetryAction`, `Drain`, `PreviewAction`, `TryAction` and `CheckBlobs` are for the system group `administrators`, which the host program gives a caller in `Principal.System`; anybody else, a call without a principal too, gets `forbidden` naming the group | shipped with Phase 5: pass `As` on these calls. A database administrator sees no document by being one |
| the seal of the log (ADR-0103): every event carries a seal of what it wrote, chained to the event before. `CheckLog`, the command `check_log`, for the system group `administrators`, and `fadodb check` for a file, name every event whose seal does not match what the file holds, every version or line no event wrote and every document whose current row is not its last version. It finds a change made to the file behind the engine's back. The database itself answers a change or a removal of an entry of any log with `the log is only added to`, on Postgres `TRUNCATE` too (ADR-0139): do not take those triggers off, and correct a document with a command. Whoever holds the file and works every seal out again is not found until the signed seals | shipped with v0.10.0; the signed seals and the engine's other tables (definitions, table rows, users, sign-ins, reads, the text of comments) planned |
| the log of reads (ADR-0067): `Reads`, the command `reads`, lists oldest first what content administrators saw past a rule, with the documents, the rules and the reason, and every SQL statement an analyst ran, with its arguments and how many rows; narrow it by `by`, `class` and `id`, `table`, `command`, `since`, `until`, `after`, `limit`. It is for the system group `administrators` only, so whoever reads past the rules is not whoever checks the log. An entry is written before the read answers, and no command deletes one | shipped with v0.7.0: `docs/manual/the-log-of-reads.md` |
| the log of refusals (ADR-0136): every command the database refuses is kept, with who sent it, for whom, the document as it stood, the values it tried and the place of the rule. `Refusals`, the command `refusals`, lists them oldest first; narrow it by `by`, `class` and `id`, `table`, `command`, `codes`, `since`, `until`, `after`, `limit`. You may ask for what was refused on a document you may read, by its class and id, and on the rows of a table you may read; the whole log is for the system group `administrators`, with the names of the variables and not the values. Your own refusals are in it for the people who decide on the document to see. A preview leaves none, so preview first; the same command sent again in a loop is counted, not written each time | released with v0.11.0 (ADR-0136, accepted): `docs/manual/the-log-of-refusals.md` |
| every log at once (ADR-0139): `Log`, the command `log`, reads the thirteen logs as one list, the newest entry first: the commits, the definitions, the changes of tables, users, groups and connections, the reads past a rule, the refusals, the sign-ins, what requests used, the messages of the inlets what was let go of a log and, in a sandbox, who played a test person. Each entry says who did what, to what, when and how it ended, and never a value. Narrow it by `logs`, `by`, `class` and `id`, `table`, `since`, `until`, `limit`; read on with `after`, the `next` of the answer before. It is for the system group `administrators`. Asked what happened, begin here with a period, then read one log in full with its own command | released with v0.11.0 (ADR-0139, accepted): `docs/manual/every-log-at-once.md` |
| how long a log is kept (ADR-0146, accepted): for good, unless the settings of the server give it a time in months, from 1 to 120: `"logs": {"keep_months": {"reads": 24, "refusals": 24, "sign_ins": 12, "usage": 36}}`. Those four logs take one, and no other. A log goes by whole months, the month of the newest entry stays, and what went is a line of the log `let_go`. On Postgres such a log is kept in a part for each month, and an older FadoDB can't write into it any more: make a copy of the database before the first time is given. Ask who answers for the records how long each log must be kept; never choose it yourself | released with v0.11.0 (ADR-0146, accepted): `docs/manual/every-log-at-once.md`, `docs/manual/a-database-on-postgres.md` |
| substitutions (ADR-0053): who may act for whom is a document of the class `Substitution`, in every database. The person gives one, `Create` with `by` and optionally `from`, `until`, `classes` and `reason`, and withdraws it with the transition `withdraw`. A database administrator gives one for somebody who cannot, with `for` and a `reason`, never to themselves, and may withdraw any. Nothing changes one: withdraw it and give another. It is `planned`, `active`, `ended` or `withdrawn`; the check reads its dates, so a worker that is behind delays nothing. `Query` on the class lists them: the person sees those for them, the holder those they hold, a database administrator all. A content administrator acts past no rule of this class | shipped with Phase 5 |
| `Due`, the documents of a class that a commit would move now, or at a moment with `At`; `since` says since when, for a document a timed transition would move | shipped with Phase 4 |
| a timed transition, `after` or `at`: it fires in the first commit that touches the document once its time has come, and `Transitions` shows the moment as `fires_at` | shipped with Phase 4 |
| the engine moving a document by itself when its timer comes: `Outbox` and `<Class>_actions` list each timer waiting as the action `timer` with its moment in `due_at`; one that died says why, and `RetryAction` asks again | shipped with Phase 4 |
| the engine bringing the values that follow a table (ADR-0091, proposed): a change of a table's rows queues one row of the outbox for each class with a variable that lists `table:<name>`; `Outbox` and `<Class>_actions` list it as the action `follow`, with `table:<Name>` as its rule and no document, pending while the worker brings the documents and done after. When some documents could not take the value, `into_code` and `into_message` say how many and why the first could not; a row that could not run is dead with its code, and `RetryAction` sends it again. The documents it brings each have an event of the kind `refresh` named `table:<Name>`, by whoever changed the table. If you read a document and the table changes before you act, send the version you read: the command is refused with `stale_version`, and you read again | shipped with Phase 8 |
| the schedules of the classes (ADR-0093, proposed): each schedule of a class has one row of the outbox that waits for its next moment; `Outbox` lists it as the action `follow`, with the schedule as its rule, `schedule:daily at 03:00`, its next moment in `due_at`, no document and no principal. The documents it brings each have an event of the kind `refresh` named after the schedule, with no actor. The times are those of the database's time zone: the member `timezone` of the server's settings, as `"Europe/Warsaw"`, kept by the database; UTC when it was never given. A server that was down at a moment runs that schedule once when it starts. A row that could not run is dead with its code, and `RetryAction` sends it again | shipped with Phase 8 |
| the JSON command set (ADR-0055): every call above as a name and one JSON object, answered by one JSON object, `{"document": …}` or `{"error": {"code": …}}`; a member the command does not take is refused with `bad_json` and its place. `docs/manual/commands.md` lists every command | shipped as the Go call `Exec`, which a host program gives an agent |
| the same commands over HTTP, each sent to its own address, `POST /v1/<command>`, with `Content-Type: application/json`; the status follows the code, and the code is what to act on | shipped as the Go package `fado/httpdoor`: a host program mounts the door and says who sends each request, or opens the database with its own users (ADR-0057), and a request then carries a key: `Authorization: Bearer fado_…`. With a key, `whoami` answers who the database takes the caller for; a caller that acts for somebody also reads, under `acts_with`, the groups and system groups it acts with and what that means (ADR-0106, released with v0.11.0): an agent a person connected, as `ann~claude.ai`, is in no group itself and acts with the person's, so read `acts_with`, not `user.groups`, before deciding what you may do. `fadodb serve` is the server that does this for a database: `docs/manual/serving-a-database.md`. On a server an action is the engine's own or a request to a host its operator listed; a definition with no request is refused with `not_registered`, and one to a host or a connection the operator did not list with `not_allowed` or `unknown_connection`: ask the operator, no command changes the settings. An administrator reads the counts of a server at `GET /v1/metrics`, the actions that are due, waiting or dead among them |
| the same commands from a shell: `fadodb exec COMMAND 'OBJECT'` sends one to a server with the key in `FADODB_KEY` and the server in `FADODB_URL`, and prints the answer; it ends with 0 when the command was carried out, 1 when the server refused it (the refusal is on standard error), 2 when the line could not be read and 3 when no answer came; `fadodb exec help COMMAND` lists the members of a command; `fadodb exec query '…' --xlsx --out FILE` writes an export a person opens in a spreadsheet, and `--csv` one a program reads; `fadodb file put FILE --class … --id … --variable …` puts a file on a document and `fadodb file get … --out FILE` reads one | shipped: `docs/manual/commands-from-a-terminal.md` |
| people signing in at `fadodb serve` (ADR-0071, ADR-0088): a person signs in on the server's own pages, `/auth/signin`, with a passkey, their fingerprint, their face or their device's PIN, added with an invitation an administrator makes with `create_invitation` (or `fadodb user invite` on the machine), which is no tool of the door; and the browser keeps a session. Nothing is typed: a person signs in with a passkey or the company's sign-on, and with nothing else. An agent never signs in this way and calls with a key. An administrator lists and withdraws invitations with `list_invitations` and `withdraw_invitation`, lists and removes a person's passkeys with `list_passkeys` and `remove_passkey`, lists and ends sessions with `list_sessions` and `end_session`, and reads `sign_ins`, where an agent's sign-in with a wrong key is kept too (ADR-0136) | shipped with v0.7.0: `docs/manual/signing-in.md`, signing in with a company's sign-on (Microsoft, Google, any provider of OpenID Connect), which finds a person by the `email` an administrator gave them with `create_user`; and passes for clients by OAuth: a person allows a client on the server's page, Claude is known by the document it publishes and acts as an agent of the person's own (`ann~claude.ai`) with the person's groups, and an administrator adds a face or an app with `add_client` and lists and ends grants with `list_grants` and `end_grant`. An agent or a service signs in as itself at the token address with its id and one of its keys, OAuth's client credentials, and its pass is the key (ADR-0122, proposed): built. The door for agents at the server, `/mcp`, takes such a pass: the row below. Behind a proxy, the setting `proxies` (ADR-0088, item 8) records a sign-in at the address the proxy read in `X-Forwarded-For`. Shipped with Phase 8: passkeys, invitations and the commands of both (ADR-0088, step 2), and the code a phone scans to add its passkey, which the invitation and account pages show (step 3). On main, not yet in a release (ADR-0088, item 11, step 4): passwords and the second step are gone, and with them `create_password_link`, `clear_second_step` and `fadodb user password`; a person who had a password and no passkey is invited, and a person who lost their phone is invited again. Planned (step 5): the server's own look on its pages |
| telling people (ADR-0118, proposed; released with v0.11.0): `fadodb serve` sends a rule's Send to the phone to the phones people added, through the push services of Google, Mozilla, Apple and Microsoft, the only hosts it calls without being told one; `"notify": {"push": false}` in the settings turns it off. A person's phones: `push_key`, `add_phone`, `list_phones`, `remove_phone` (an administrator removes anybody's, for a lost phone); a person's channels: `set_channels`; a person's addresses, `mobile`, `slack`, `teams`, `google_chat`, by `create_user` and `set_user`. Send mail goes out once the settings have `"notify": {"mail": {"from": "FadoDB at Acme <fado@acme.example>", "service": "mailersend"}}`, with the account's key as the secret `mail/key` (`FADODB_SECRET_MAIL__KEY`), or `"smtp": "smtp.acme.example:587"` and `"user"` in place of `service`, with the secret `mail/password`; a mail server other than one on the machine itself must offer encryption and a certificate the machine trusts | shipped for the phone and for mail. The key the pushes are signed with is kept in the database, so a backup put back still reaches its phones. A mail whose key or password is missing or refused waits in the outbox, and the server says so when it starts. SMS, Slack, Teams and Google Chat are not carried out yet: their actions run and reach nobody |
| a user that talks to people outside the company (ADR-0127): `create_user` or `set_user` with `"outside": true` for an agent customers call or a form on the company's site; such a user holds no system group. Its refusals of a class's lines keep their code and are said in the class's words, without the line, and it reads classes and tables without their lines and no action or inlet; everybody else is answered as before. On main, not yet in a release (ADR-0151): such a user sends only the commands `docs/manual/commands.md` marks as open to an outside user, and every other refuses it with `forbidden`; it is shown nobody of the company: not the users, the groups or the comments, nor who made or changed a document | released with v0.11.0: `docs/manual/refusals.md`, `docs/manual/naming-the-caller.md`. What it may read is still the class's read lines: a class that serves outsiders reads `customer_id = ACTINGFOR() OR INGROUP("sales")`, and a database administrator records a `Substitution` `by` the agent, `for` the customer's id, with a short `until` and the `classes`, once the company has checked who is calling: `docs/manual/guides/serve-outside-callers.md` plays it (on main, not yet in a release). Planned for after 1.0: the call carries the right, with a pass for a verified caller |
| groups, each a record of its own (ADR-0086): `create_group` makes one before anybody is in it, with a `label` and a `description` of what it is for; `set_group` changes those, never the name `INGROUP` names; `get_group` and `list_groups` answer each with how many users are in it; `remove_group` takes away one nobody is in; `group_changes` lists what was done to one, by whom. A group a user is put in with `create_user` or `set_user` gets its record by itself, and a database made before gets one for each group its users are in when it is opened | shipped with v0.7.0: `docs/manual/naming-the-caller.md` and the commands of `docs/manual/commands.md#users-groups-and-keys`. The groups are read as a table too, `SystemGroups`, with how many users are in each, and the users as `SystemUsers`, shipped with Phase 8 (ADR-0092, proposed): `docs/manual/system-tables.md` |
| the bundle of a class, `get_bundle`, and `GET /v1/bundle`: the class in a person's words with its formulas compiled, for a page that works a document out as the server does. An agent does not need it: read the class with `get_class` and ask `preview` | shipped with v0.7.0: `docs/manual/the-bundle.md` (ADR-0070) |
| what waits for you, over every class, in one command: `waiting` answers `count`, the `classes` in which something waits and a page of `documents`, the longest waiting first, each with `since`, `change` and its `transitions` with `enabled`; `class` and `app` narrow it, `limit` and `offset` page it. Asked by an agent a person connected, or with `for`, it answers what waits for that person, and `for` in the answer says whose it is | released with v0.11.0 (ADR-0123, proposed): `docs/manual/guides/see-what-waits-for-you.md`. A document waits where the update rule and the write rights let the person change it, or the rule of a transition lets them take it; a guard hides none. A rule that looks into a table is asked document by document, for at most 1,000 documents of a state, and `at_least` says when the count stopped there |
| where the documents of a class are and how they move, in one command: `flow`, with `since` and `until` for a period; it counts what the caller may read; with `documents`, the documents behind one of its numbers | shipped: `docs/manual/guides/see-where-documents-wait.md`; `documents` shipped with Phase 8 (ADR-0099) |
| why a value is what it is: `lineage` with `class`, `id` and `variable` answers how the value is made, when, and what it read, one level a call; ask again of the part that matters. Whoever may read the value may ask, and parts the caller may not read are counted, never shown | shipped with Phase 8 (ADR-0099): `docs/manual/guides/where-a-value-comes-from.md` |
| the same commands as tools, for an agent whose program speaks the Model Context Protocol: the program starts `fadodb mcp` with the server in `FADODB_URL` and the key in `FADODB_KEY`; a tool has the name of its command, takes its object as arguments and answers its answer as text; a refusal is the answer of the tool, marked as an error, with the code to act on; `no_answer` says that no answer came through and the command may have been carried out, so a command that writes carries a `key`; `subscribe`, `create_key` and `create_invitation` are no tool | shipped: `docs/manual/the-door-for-agents.md` (ADR-0064) |
| waiting for a change through the door: the tool `wait_for_changes` takes what `subscribe` takes (`classes`, `kinds`, `to_states`, `after`) and `seconds`, up to 60, and `limit`, and answers `events`, `after` and `more`. Begin with no `after`, then give back the `after` of each answer: nothing is missed and nothing told twice. With no event yet it waits for the first, up to `seconds`; with `seconds` 0, left out, it answers at once. `more: true` says ask again at once. An agent that acts for its person, as Claude does, hears what it may read for them. At the server a wait holds the place of a stream, and `busy` says the server holds as many as it takes | shipped with v0.7.0: `docs/manual/the-door-for-agents.md#waiting-for-a-change` (ADR-0064, items 22 to 30) |
| the same tools at the server itself, `/mcp`, for an agent that cannot start a program: Claude connects with the pass a person gives it and acts for that person with that person's groups; a program that sets a header sends `Authorization: Bearer` and a key. Both forms of the protocol, no session, one JSON answer to each POST; every tool is offered and the rights decide | shipped with v0.7.0: `docs/manual/the-door-for-agents.md#at-the-server-itself` (ADR-0064, items 11 to 21) |
| a model a class asks in a rule, with its commands run for it (ADR-0130): `fadodb agent --settings FILE` runs beside a server. It hears of a document whose answer waits in the state its settings name, claims it by a transition, runs the commands the answer asks for in blocks of the kind `do`, writes the model's words and what each command answered into the document's turns, and moves it on. For a person it acts as that person's agent, with a pass the person gives it once (an administrator adds it with `add_client`, for `/mcp`); with `"for": "nobody"` it acts as itself, with the key in `FADODB_KEY`. By itself it writes only in a sandbox, its server when that is one or the one a command names under `sandbox`, unless the settings say `"writes": "anywhere"`. Its log is one line of JSON for each claim and each command, never an argument or an answer | released with v0.11.0 (ADR-0130, accepted): `docs/manual/the-agent-runner.md` |
| a state an agent works (ADR-0143): a class says what an agent is asked to do in a state, `"agent": {"coding": {"instruction": "..."}}` under `states`, and `waiting` gives it under the class of its answer, by the state: `classes[0].agent.coding.instruction`. Asked what waits for you, read it there: it is what the class asks you to do with a document in that state, inside what the lines and the rights let you. With `"about": "about"` in one entry of its settings, for nobody, `fadodb agent` makes a piece of work of its own for each document that waits for it in such a state: a document of the entry's class that points at the document, with the instruction as its first turn; the agent releases the document by a `transition` it asks for, and the work ends when the document has left the state | released with v0.11.0 (ADR-0143, accepted): `docs/manual/guides/a-state-an-agent-works.md`, `docs/manual/the-agent-runner.md#work-about-a-document`. Not built: several agents on one document at once |
| a document shown in the conversation (ADR-0109, proposed): when the server's folder of pages holds `conversation.html`, the door at `/mcp` offers one page, `ui://fadodb/document`, and the tool `show_document`, which takes what `get` takes, answers what `get` answers as text, and gives the page the document, its class and the server's address under `structuredContent`; a program that shows pages (Claude on the web and Desktop, ChatGPT on the web, Copilot Chat) draws it in the conversation. Use `get` to read a document for yourself, and `show_document` to show one to the person. A press on the page is yours, as the agent; a step kept for people is taken on the server's own page | the door's part released with v0.11.0: `docs/manual/the-door-for-agents.md#a-document-shown-in-the-conversation`; the page is Studio's; `fadodb mcp` offers no page |
| a flow shown in the conversation (ADR-0119, proposed): where the door offers `show_document` it offers `show_flow` too, on the same page. `{"class": NAME}` shows a class the database holds: its text is what `get_class` answers, and the page is given the class and its flow, the documents in each state that you may read for your person and the moves along each transition. `{"definition": {...}}` shows a class that is not stored: its text is what `validate_class` answers, the page is given the definition and the findings, and nothing is stored. Give one of the two. Nothing is changed from the chart: change the definition and show it again | the door's part released with v0.11.0: `docs/manual/the-door-for-agents.md#a-flow-shown-in-the-conversation`; the chart is the page's, Studio's, and until a server's page draws flows the tool answers its text alone; `fadodb mcp` offers no page |
| a document's link (ADR-0111, proposed): when the server knows its address and where its face opens a document, every answer that holds a document gives `link`, the address a person opens it at, after `title`: `get`, `query`, `create`, `set`, `transition`, `history`, `show_document` and the others. When the person asks for a link, give that one; never make one up from the server's address. A document without `link` has none on this server: say so | released with v0.11.0: `docs/manual/serving-a-database.md#where-a-document-opens`; a formula `LINK()` for a rule's mail, and links in a list's rows and in the stream of changes, planned |
| where you are, a sandbox or not (ADR-0110, proposed): when `whoami` answers `"sandbox": {"of": "acme"}`, the database is a sandbox of acme, a second database made with acme's apps and groups and none of its documents. What you make or break there stays there; an app tried there goes to acme by an import that a designer previews. Its actions call only the hosts the sandbox's own server allows. Without `sandbox`, you are not in one: try a change in a sandbox, or with `preview`, before you make it | released with v0.11.0: `docs/manual/apps.md#a-sandbox-of-a-database`; made on the machine with `fadodb sandbox new`, without the database's documents, or with them by an administrator's choice (`--with-documents` and a reason); a document brought so has one event, `imported`, by whoever imported it, whose reason says who created it and when |
| the sandboxes a server makes of its own database: `list_sandboxes` answers how many it may have (`most`, 0 for a server that makes none) and each with its `url`, its size and `empty_tables`; `make_sandbox` with a `name` makes one, for a designer or an administrator; `preview_remove` with `sandbox` says which documents go with one, and `remove_sandbox` with `name` takes it away, an administrator's. The one named `sandbox` is there from the start and stays. In one, no action reaches another system: it ends with `outbound_off` | released with v0.11.0 (ADR-0137, accepted, its first two steps): `docs/manual/serving-a-database.md#the-sandboxes-of-a-server`. `open_sandbox` is no tool of an agent: the person opens it on the server's page. Emptying one is planned |
| bringing what was built in a server's sandbox to the server: `preview_import` with `{"from_sandbox": "sandbox"}` answers a line for each thing changed there since the two last held the same, a class, a table, an action, a group, a screen, a design record or the rows of a table with `sandbox_rows`: `status` is new, version, changed, refused with why, or removed, which changes nothing here; `both` says it was changed on the server too, and such a line goes only when it is named. `import_app` with the same member takes every line whose `taken` is true, or those you send in `take`, each as the list gave it, in one commit or not at all; `stale_version` means a line changed since you read it. Show the person the list before you send it. In a sandbox `{"from_server": true, "sandbox": "sandbox"}` brings what is newer on the server the same way. It is a designer's, and gives nobody a right they do not have | released with v0.11.0 (ADR-0137, accepted, its third step): `docs/manual/serving-a-database.md#bringing-it-to-the-server`. The rows of a table without `sandbox_rows`, and every other document, stay in the sandbox |
| working in a sandbox from where you are: every tool but `show_document` and `show_flow` takes `sandbox`, the name of one, and the command is carried out there, for the person you act for and by the groups they have there: `{"class": "Expense", "values": {"what": "Train"}, "sandbox": "sandbox"}`. Say it in every command of that work: one that leaves it out is carried out on the server. The person must be a designer or an administrator of the server; an agent with a key of its own is in no sandbox. With `as` beside `sandbox` the command is done as a test person made there, with their groups: `"sandbox": "sandbox", "as": "test-ann"`. A user of the server is never played, and the log says who played whom | released with v0.11.0 (ADR-0137, accepted, its second step and item 23): `docs/manual/serving-a-database.md#working-there-from-the-server`, `#playing-a-test-person`. `fadodb mcp`, started on your machine, does not show the two members yet |
| files through the door, from a folder: start the door with `fadodb mcp --files FOLDER`, and it offers `put_file` (`path`, and `name` and `media_type` if you like), which puts a file of the folder and answers `file`, its facts: give them to a variable of the schema File with `create` or `set`; a picture's put also answers `image`, its width, height and small copy, and a variable of the schema `Image` takes `{"file": <the facts>}` and is filled by the server (ADR-0113, proposed, released with v0.11.0); and `get_file` (`class`, `id`, `hash` as the document holds it, and `path`), which writes the file into the folder and answers `path` and `file`. A path is in the folder; `..`, a whole path elsewhere and a link out are refused with `bad_value` at `/path`. No file is written over: give another `path`. `--read-only` keeps `get_file`. The door at `/mcp` has neither: a person puts a file with `fadodb file put` | shipped with v0.7.0: `docs/manual/the-door-for-agents.md#files-from-a-folder` (ADR-0064, items 31 to 38) |
| a message from a system that speaks only its own language (a bank, a shop): an inlet, a definition an administrator stores with `define_inlet`, says how the message proves who sent it and which one command, `create`, `set` or `transition`, it becomes, carried out as a service user; `validate_inlet` checks one and `try_inlet` answers the command a message would become, doing nothing; `list_inlets` and `get_inlet` read them | shipped (ADR-0065): `docs/manual/a-way-in-for-messages.md`. The server takes the message at `POST /v1/in/<inlet>`, with no key, only when its operator's settings have `inbound`; otherwise `define_inlet` answers `not_supported`: ask the operator. `fadodb inlet check FILE --class FILE --message FILE` checks an inlet in a file and shows the command a sample message would become, with no server |
| a connector told and tried: whether each secret of an inlet or an action is there (`secrets_there` in `list_inlets` and `list_actions`), an administrator setting one (`set_secret`), the messages of the inlets kept 30 days (`inlet_messages`), and a real test through the real way (`test_inlet`) | released with v0.11.0 (ADR-0126, accepted): `docs/manual/a-way-in-for-messages.md` and `docs/manual/serving-a-database.md`. `set_secret` is no tool of an agent: a person sets a secret in Studio or at a terminal, and you read whether it is there. `test_inlet` makes a real document; it needs the settings' `url` (by message) or `notify.mail` and `inbound.mail_domains` (by email) |
| whose secret a connection goes with, and what its requests used: `list_connections` says which connections the operator lends its secrets for and which secrets each goes with, the server's or the organisation's own; `set_connection` with `{"connection": "claude", "secrets": "own"}` changes it from the next request; `usage` with `since`, `until` and `by` (`day`, `what`, `user`, `app`, `class`, `document`, `action`, `connection`, `secrets`) adds up what every reply used, such as the tokens of a model. All three are an administrator's. The choice says who pays: change it when a person asks you to, and never to get past a failure | released with v0.11.0 (ADR-0134, accepted): `docs/manual/serving-a-database.md#a-connection-whose-secrets-you-lend` and `#what-the-requests-used`. The operator says in the settings which connections are lent (`outbound.lent`) and what is counted (`outbound.usage`); with neither, no secret is lent and nothing is counted. The own secret is set by a person, with `set_secret` |
| an own secret taken away: `remove_secret` with `{"connection": "claude", "secret": "key"}`, an administrator's. It is refused with `conflict` while requests go with it. Choosing the server's first changes who pays, so do that only when the person says so | released with v0.11.0 (ADR-0147, accepted): `docs/manual/serving-a-database.md#a-connection-whose-secrets-you-lend` |
| how much a month may use over a connection: `list_connections` answers under `limits` each limit, what it adds up (`of`), how much of it is `used`, whether it is `reached`, and under `resting` how many actions wait because of it; `cost` is the name `usage` has for what the replies cost. At the limit an action waits in the outbox, `pending` with the code `limit_reached`, and goes on by itself when the limit is raised or the next month begins: do not send it again. You cannot set a limit, also when you act for an administrator: tell the person how much is used and what waits, and let them set it with `set_connection` and `limits` | released with v0.11.0 (ADR-0138, accepted): `docs/manual/serving-a-database.md#a-limit-for-the-month` and `#what-a-reply-costs`. The rates are the operator's, in the settings, and no command answers them |
| what the operator allows and includes: under a connection of `list_connections`, `most` is the highest limit a person may set for the server's secrets, and `included` how much of a month the operator includes. Nothing stops at `included`: say how much of it is left, `included` less `used`, and never that the work will stop there. Administrators are told by themselves when a limit is near and when it is reached | released with v0.11.0 (ADR-0147, accepted): `docs/manual/serving-a-database.md#what-you-allow-and-what-is-included` and `#the-news-of-a-limit` |
| one limit for several connections: a connection that `list_connections` gives `with`, such as `"with": "model"`, is counted together with that one, and the limit under both is the same limit. Read it once and do not add the two up; `used` is what all of them used, and `usage` by `connection` says how much went over each. `resting` is still of each connection. A person sets the limit over any of them, for all | released with v0.11.0 (ADR-0141, accepted): `docs/manual/serving-a-database.md#one-limit-for-several-connections`. The operator shares a limit in the settings, with `{"with": "model"}` in place of the counts under `outbound.usage`; no command does |
| a server in a container: the image is the tool, so `docker run … fadodb exec whoami` and `docker run -i … fadodb mcp` are a caller and the door for agents on a machine that has Docker and no `fadodb`; `fadodb health` asks a server whether it answers, with no key | shipped: `docs/manual/in-a-container.md`. The image is pulled as `ghcr.io/fadodb/fadodb:0.10.0`, under its version and no other name, or built from a checkout |

An agent reaches documents over HTTP, with a key, where a database is
served by `fadodb serve`: it sends each command as
`POST /v1/<command>` with `Authorization: Bearer <its key>`, and
starts with `whoami`. An agent with a shell sends the same commands
with `fadodb exec`, such as `fadodb exec whoami`, and reads the exit
code: 1 is a refusal to read and act on, 3 is no answer, after which
a command with a `key` is safely sent again. An agent whose program
speaks the Model Context Protocol finds the same commands as tools,
once the program starts `fadodb mcp`: the tool `whoami`, the tool
`transition`, each with the object of its command as arguments. A
refusal is then the answer of the tool, marked as an error; read its
`code`. `no_answer` is the door's own code for no answer, after which
a command with a `key` is safely sent again. Where a Go program embeds the engine, that
program passes the agent's commands to `Exec` as they are, or mounts
the HTTP door (`fado/httpdoor`). A command refused with `busy` did not run, and
one refused with `timeout` wrote nothing if it is one commit. Either
can be sent again, and with a `key` sending twice is safe.

## Procedure, in outline

1. **Know who you act for.** Every call carries a principal with an id
   and groups (`As`). The event log records it; a rule can keep a
   transition for a human.
2. **Ask what is allowed.** `Transitions` lists each transition from the
   current state with whether it is enabled and, when it is not, a stable
   code such as `guard_false`.
3. **Preview before you commit.** `Preview` with the values and the
   transition runs the whole pipeline and writes nothing: the computed
   values, the path through eventless transitions, the moment its
   formulas saw.
4. **Commit with a key, and with the version you read.**
   `Key("order-42")` makes a retry the same commit, so a loop that
   lost the answer can ask again. `Saw(doc.Version)`, the member
   `version`, says which version of the document you decided on: when
   the document has moved on since you read it, the command is refused
   with `stale_version` and nothing is written (ADR-0078). Read the
   document again and decide again; never send the new version without
   reading what changed. Give the commit its business date when the
   event has one (ADR-0026).
5. **Read the refusal.** A rejection names a stable code, an exact
   location and often a fix. A guard that is false is an answer, not a
   transient error; do not retry it, report it.
6. **Read sets with a filter or SQL, not a loop.** `Query` over a class
   and the read-only `SQL` endpoint answer in one call what a loop over
   `Get` answers in a thousand.
7. **Read history when asked what happened.** `History` is every version
   with who committed it and when; `Events` is the log.
8. **Choose the moment when it matters.** `At(t)` on a read or a preview
   makes `NOW()` and `TODAY()` that moment in every formula the call
   evaluates. A commit always runs at the database's clock.
9. **Move what is due.** A timed transition moves by itself: the
   engine touches the document when its time comes, and `Transitions`
   shows that moment as `fires_at`. A guard such as `TODAY() > due` is
   different: it comes to hold while nothing touches the document, and
   the document stays where it is until a commit touches it. `Due`
   lists those documents of a class, each with its state and the state
   it would move to. Touch each with `Refresh` and the commit moves it.
   One call lists at most 10,000, so ask again until the list is empty.
   With `At(t)` it answers what will be due at that moment. A document
   whose timer has come and that `Due` still lists, with `since`, is
   one the engine could not move: look for a dead `timer` row in
   `Outbox`.
10. **Move many with one call.** `TransitionMany` takes the ids of up to
    10,000 documents of one class and one transition, and moves each
    that can move, in one transaction, a commit each. A document that
    cannot move does not stop the others: it comes back with its
    refusal. So the call may return no error and still have moved
    nothing; read the outcome of every id. Send about 1,000 a call,
    since a batch holds the single writer for its length. Give the call
    a `Key`, and a call sent again moves no document twice.
    `PreviewMany` answers the same and writes nothing. The values are
    the same for every document; documents that need their own values
    take `Transition` each.

## Where the rest is

The reference this page once planned under `../reference/` is the
manual now: the chapters under "Read first" above. The decision
records behind them are listed in
[`../reference/README.md`](../reference/README.md).
