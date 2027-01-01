# ADR-0148: The reason of a failed action is kept with its event

- Status: Accepted (the owner, 2027-01-01: "agreed on all six, build it", of the six choices this record made). Built with this record (see "Built"). Amends ADR-0044 (the code of an `action_failed` event is kept in the event, and no longer read from the row of the outbox), ADR-0026 (an event gains `code` and `message`) and ADR-0103 (the seal of such an event covers both)
- Date: 2026-12-31

## Context

An action that fails for good leaves the event `action_failed` in the
log of its document. Why it failed is not in that event. ADR-0044
chose so on 2026-11-10: "the `events` table gains no column". The code
and the message stand in the row of the outbox, and the event answers
its code by looking that row up.

The row is working state. When the action is sent again, the row is
pending once more; when it then runs, or fails for another reason, the
row says that. The event of the first failure stays in the log, and
answers no code.

The case is the manual's own, in the chapter on the outbox. Ola sends
an order. Its action `books.post` asks the books for an entry, and the
books answer that the period is closed: the action is dead. Adam
opens the period and sends the action again; it runs. The log of the
order:

```text
created
transition send
action_run mail.send
action_failed books.post
action_run books.post
set
```

A month later an auditor reads that log. `action_failed books.post`
stands there with no reason, and nothing in the database says "the
period is closed" any more.

### What stands, read on main at 826da16

| Thing | Today |
|---|---|
| The event `action_failed` | written once, when the row dies: after the last attempt that got no answer, or at once on a refusal. Its `name` is the action, its cause the event that queued the action |
| The reason | `error_code` and `error_message` of the row of the outbox, the last failure only |
| What `events` answers | `code`, read from the row that names the event in `outcome_event`. The message is not answered |
| Who reads the message | whoever may operate the outbox, with the command `outbox`; and whoever reads the view `<Class>_actions` |
| After `retry_action` | the row is pending, and the event of the first failure answers no code. The manual says so in a box, and a test holds it |
| The seal of the log (ADR-0103) | covers the event's own row. The row of the outbox is not sealed |
| A message of a call to another system | has every secret taken out before it is kept |

So the one thing a log is for, saying afterwards what happened and
why, is missing for a failure, and the seal never covered it.

## Decision

1. **The event `action_failed` carries its reason**: the code and the
   message the action failed with, in two new columns of `events`,
   `code` and `message`. They are written with the event, in the
   worker's transaction, by the statement that writes it. Every other
   event leaves both empty.

2. **The event answers its own reason, for good.** `events`, the view
   `<Class>_events` and the stream of changes answer `code` from the
   event, and `message` beside it. Sending the action again changes
   nothing in an event already written: the first failure keeps its
   reason, and a second failure is a second event with its own.

   The log of the order above, read after Adam sent the action again.
   The fourth event is the failure, with its reason; today it has
   neither of its last two members:

   ```json
   {"events": [
     {"event_id": "01MB7Q0A…", "class": "Order", "doc_id": "O-117", "kind": "created", "actor_id": "ola",
      "after_version": 1, "business_date": "2026-11-12", "ts": 1794992400},
     {"event_id": "01MB7Q0B…", "class": "Order", "doc_id": "O-117", "kind": "transition", "name": "send",
      "from_state": "draft", "to_state": "sent", "actor_id": "ola",
      "before_version": 1, "after_version": 2, "business_date": "2026-11-12", "ts": 1794992400},
     {"event_id": "01MB7Q5C…", "class": "Order", "doc_id": "O-117", "kind": "action_run", "name": "mail.send",
      "actor_id": "ola", "cause_event_id": "01MB7Q0B…", "business_date": "2026-11-12", "ts": 1794992580},
     {"event_id": "01MB7Q5D…", "class": "Order", "doc_id": "O-117", "kind": "action_failed", "name": "books.post",
      "actor_id": "ola", "cause_event_id": "01MB7Q0B…", "business_date": "2026-11-12", "ts": 1794992580,
      "code": "action_error", "message": "the period is closed"},
     {"event_id": "01MB7Q5M…", "class": "Order", "doc_id": "O-117", "kind": "action_run", "name": "books.post",
      "actor_id": "ola", "cause_event_id": "01MB7Q0B…", "business_date": "2026-11-12", "ts": 1794992590},
     {"event_id": "01MB7Q5N…", "class": "Order", "doc_id": "O-117", "kind": "set", "actor_id": "ola",
      "before_version": 2, "after_version": 3, "cause_event_id": "01MB7Q0B…", "business_date": "2026-11-12", "ts": 1794992590}
   ]}
   ```

3. **Who reads it.** Whoever may read the events of the document reads
   the code, as today, and the message with it. An outside caller
   (ADR-0127) is answered the code alone: a message may name another
   system and what it said.

4. **The seal covers the reason.** Both are columns of the event's own
   row, which the seal covers by the names of its columns (ADR-0103,
   item 6). An event written before has neither, and its seal is as it
   was: an empty column is left out of a seal.

5. **The row of the outbox keeps what it has.** `error_code` and
   `error_message` stay the last failure, for whoever operates the
   outbox, and are replaced by the next attempt as today. The row is
   working state; the event is the record.

6. **An event written before this record is not changed.** It is
   answered as today: its code from the row of the outbox, while that
   row still names it. Nothing is copied into it: the log is only added
   to, the database refuses a change of an entry (ADR-0139), and a
   reason written into a sealed event would break its seal.

7. **The layout.** The engine's schema becomes 18: `events` gains the
   two columns, and the view `<Class>_events` of every class is made
   again with them. A Postgres schema gains them the same way. An
   engine from before no longer opens a database that this one has
   opened, as with every step of the schema: whoever may go back keeps
   a copy.

8. **The manual and the test follow**: the box "The code of a failure
   is read from the row" goes, the chapter shows the log above, and
   the test that held the old behaviour holds the new one.

## The choices in it

The need is the owner's, placed before 1.0 on 2026-12-19. These six
were the writer's, and each could have gone the other way. The owner
agreed to all six on 2027-01-01: "agreed on all six, build it".

1. **Two columns of the event** (item 1). The other way: a table of
   its own beside the events, one row for each failure. The event's own
   row is what the seal already covers, and what every reader of a log
   already reads.
2. **The code and the message, and nothing else** (item 1): not the
   number of attempts, and not what the other system sent back in
   full.
3. **Every reader of the document's events reads the message, an
   outside caller the code alone** (item 3). The other way: the message
   only for whoever may operate the outbox, as today. Then a person
   who reads the history of their own order is told that posting
   failed, and not why.
4. **Events from before are left as they are** (item 6). The other
   way: copy the reason into them when the database is opened. That
   changes entries of a log and breaks their seals.
5. **The row of the outbox keeps its two columns** (item 5). The other
   way: take them out, and read the last failure from the event. Then
   an attempt that will be tried again has nowhere to say why it
   failed.
6. **One event when the action dies, as today.** An attempt that got
   no answer and is tried again leaves no event. The other way: an
   event for every attempt, which fills a log with the noise of a slow
   network.

## Consequences

- A log says why an action failed, for good, and the seal holds it.
- The answer of `events` gains one member, `message`, on an
  `action_failed` event. `code` stands where it stood.
- The reason of a failure is read by more people than today: by
  everybody who reads the document's events, where the message was
  the operators' alone.
- The schema changes once more before 1.0. The layout is one of the
  things 1.0 promises, so this belongs before it.
- Every event written costs two more columns, empty but for a failure.

## What this record leaves out

- **Who sent a dead action again, and when.** `retry_action` writes no
  event today, and this record adds none.
- **Why what an action answered could not be written back into the
  document** (`into_code`, `into_message` of the row). It stays in the
  row, which is not sealed.
- **The attempts in between.** The row keeps the last one only.
- **The log of refusals** (ADR-0136), which keeps the refusals of
  commands, each with its code and message, already.

## Alternatives

- **Leave it, and say so in the manual**, as today. The box says a
  program that needs the reason for good "writes it down itself". That
  is the engine asking each program to keep the engine's evidence.
- **Seal the rows of the outbox.** A row changes with every attempt;
  a seal is for what is written once.

## Performance

Writing an event is on the hot path of every commit (ADR-0012). The
statement that writes an event gains two columns, empty in every
commit a caller makes; an empty column adds nothing to the seal's
bytes. `make benchgate` on the benchmarks of a create, a set, a
transition and the outbox before the build is merged, with
allocations and bytes held as they are.

## Built

On 2027-01-01, in one pull request with this record: items 1 to 8.

- **The layout.** `events` has the columns `code` and `message`; the
  engine's schema is 18, on SQLite and on Postgres. A database of
  schema 13 to 17 is brought to it when it is opened, and the views of
  the events are made again once, with every column.
- **The write.** The event of a failure is written with its reason by
  a statement of its own. The statement that writes every other event
  is the one it was: with two columns more it cost each commit 128
  bytes, in the arguments the driver copies.
- **The reads.** `events`, the view `<Class>_events`, the stream of
  changes and the copy for analytics carry both; the one log (`log`)
  says the code of a failure, which it could not before.
- **Tests.** The manual's case, with a second failure and the run; an
  outside caller; the seal, and a reason changed behind the engine's
  back; a database of schema 17 with a dead action from before,
  opened, on both stores.

What the record did not say, and how it is built. Each is the
writer's reading, the owner's to change:

1. **An action that is too deep in a chain** is dead from the moment
   it is queued (ADR-0044, item 6). Its event keeps its reason too:
   `too_deep`, and the message the row has.
2. **The one log** answers the code of a failed action from the event.
   It answers no message: an entry of the one log has none.
3. **The copy for analytics** gains the two columns; an event copied
   before has neither, as in the database.
4. **On Postgres the guard of the logs is made after the schema is
   brought up**, as it was on SQLite. Its trigger on the events names
   the columns, which are there only from that moment. A database of
   the engine before would otherwise not have opened.
5. **An event from before answers no message.** Its row of the outbox
   has one while it is dead; item 6 says such an event is answered as
   today, and today the message is not answered.

Not built, and told: an event when an action is sent again; the
reason why what an action answered could not be written back.
