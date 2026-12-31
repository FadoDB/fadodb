# ADR-0139: Where the logs are kept and how they are written: SQLite in the core, Postgres in the full version

- Status: Accepted (the owner, 2026-12-29: "yes, accept ADR-0139 and build the second log writer"); items 4 to 6 built the same day, items 7, 11 and 12 on 2026-12-30 (see "Settled while building"). Item 9 is built by [ADR-0146](0146-how-long-a-log-is-kept.md), accepted on 2026-12-31, which amends items 7 and 9. Amends ADR-0035 (item 1: the logs stay in the store, now by measurement), ADR-0067 (item 6: which writer writes the entry), ADR-0104 (items 43 and 45: one more connection and one more lock), ADR-0136 (item 10: the same), ADR-0071 and ADR-0134 (how a refused sign-in and a use are written), ADR-0103 (the database refuses a change of an entry, besides showing it), ADR-0055 (one command more) and ADR-0042 (one form more in which a moment is given)
- Date: 2026-12-29

## Context

FadoDB keeps eleven logs. Each is a table of its own, in the same
database as the documents. Nobody ever decided that for the logs:
ADR-0035 chose SQLite for documents, by measurement, and the logs came
with it.

The owner asked on 2026-12-29:

- "Are you sure we use the correct technology for storing logs? The one
  that most suitable for it and has the least impact on engine?"
- "I think SQLite might be ok in core version of the engine but we need
  to consider the full version of the engine for enterprise loads."
- "Does Postgres has any special mode which we could use for storing
  logs? Is there any best practice?"

And on 2026-11-24: "What I don't want is what we have now a partial
approach like 'we log this, we cannot log that, etc...'"

### Two sorts of entry

| Sort | Logs | What it needs |
|---|---|---|
| **Of a change** | events, table changes, definitions, user changes, group changes, connection changes; a sign-in that was let through; a read past a rule made inside a change | To be saved with the change, in one save. Either both are there or neither is |
| **On its own** | reads, refusals, refused sign-ins, usage, messages from other systems | To be saved. No change belongs to it |

### What was measured

On main at f686f42, an Intel Core Ultra 9 275HX under WSL2, in throwaway
code, databases on disk, three rounds or more. "Steps" are transitions of
a document, made one after the other by one caller. Sixteen other callers
make entries of the second sort at the same time. The disk took between
1.4 and 4 ms to confirm a save, and changed during the day, so rows are
to be compared within a table and not between tables.

**What the entry of a step costs, by where it is kept, on SQLite:**

| Where | A step takes |
|---|---|
| in the database, as today | 58 to 65 µs |
| nowhere: no entry is written | 31 to 32 µs |
| in a plain text file | 33 to 36 µs |
| in a second SQLite file | 101 to 112 µs |

**On Postgres** the entry costs a step nothing that can be measured,
2.9 ms with it and without it. A step there is nearly all waiting for the
disk.

**Entries on their own, on SQLite as the core makes it** (`NORMAL`, a
save does not wait for the disk):

| Other entries a second | Steps a second |
|---|---|
| none | 15,852 / 16,112 / 16,304 |
| 1,000 | 16,449 / 16,001 / 14,523 |
| 5,000 | 13,254 / 13,416 / 13,962 |

**The same on Postgres as the full version makes it** (`FULL`, every save
waits for the disk):

| Other entries a second | Steps a second, today | With item 4 below |
|---|---|---|
| none | 690 / 705 / 733 | |
| 100 | 616 / 576 / 582 | 705 / 683 / 770 |
| 1,000 | **31 / 39 / 42** | **680 / 673 / 619** |

So the place is right on both, and the way the engine writes there is
wrong on Postgres. The engine has one writer. Each entry on its own takes
a turn of it and waits for the disk, and so do the documents. At 1,000
entries a second the documents nearly stop, and the log does not keep up
either: it kept 485 to 672 of the 1,000.

An SQLite database made `FULL` has the same fault: 686 / 224 / 255 steps a
second fell to 59 / 16 / 15.

## Decision

### Where

1. **The logs stay in the database that holds the documents: an SQLite
   file in the core, Postgres for enterprise loads.** The database decides
   it, not the program: `fadodb`, the full version, opens an SQLite file
   too, and treats it as `fadodb-core` does.
   - An entry of a change can't be anywhere else. A text file is cheaper,
     and leaves a change without its entry, or an entry without its
     change, when the program stops between the two. Two SQLite files are
     no better: in WAL mode a save over both can reach only one of them
     when the computer crashes, as SQLite's own documentation says.
   - An entry on its own could be elsewhere, and gains nothing there once
     item 4 is built.
   - A log system beside the database (a search engine, a message queue)
     is one more program to run, to guard and to back up, and it can't
     take part in a save. None was measured. DuckDB is no place for the
     record either (ADR-0035, item 2).

2. **Each log keeps its own table.** One table for all of them would mix
   entries that must be saved with a change and entries that must not hold
   one up, and logs that nobody may lose with logs that may be let go.
   Written beside the eleven, it would make a step 18% slower (55.7 to
   65.9 µs).

### How they are written

3. **An entry of a change is written as today**, by the writer of the
   documents, in the transaction of the change.

4. **The entries on their own get a writer of their own, the log's
   writer.** It serves all five logs.
   - Whoever comes first saves, and takes along every entry that waits at
     that moment, up to 1,000. While that save waits for the disk, the
     next ones gather. Nobody waits for a clock.
   - **The rule "no trace, no answer" stays** (ADR-0067, item 6): a read
     is answered once its entry is saved. A refusal is answered after its
     entry too. If the save fails, everybody in it is told what they are
     told today.
   - **On Postgres** it writes through a connection of its own, made for
     the first entry. A quiet database that has had one then holds three
     connections, where it holds two.
   - **On SQLite** a file has one writer, so the log's writer takes its
     turn there with the documents, and gathering is all that is gained.
     On a `NORMAL` database that is nothing: 15,500 / 15,625 / 15,270
     steps a second at 1,000 entries. On a `FULL` one it is 414 / 123 / 93
     where it was 59 / 16 / 15.

5. **Each log still has one order.** The seal needs that (ADR-0103), and
   so does whoever reads on from where they stopped. On Postgres the log's
   writer holds a lock of its own while it saves, on a table that holds
   nothing, `fado_log_writer`, as the documents' writer does on
   `fado_writer`. A change that writes into one of the five logs, such as
   a sign-in that is let through, takes that lock too, after its own. The
   log's writer never takes the documents' lock, so the two can't wait for
   each other.

6. **The waiting for the disk is not turned off for any log.** Postgres
   can do that for a single save, and has tables that are not saved at all
   (`UNLOGGED`) and are emptied after a crash. Neither is evidence.
   Messages are the exception they are today: they are written within a
   second, and a crash can lose the last ones (ADR-0126).

### Only added to

7. **The database itself refuses to change or remove an entry.** Today
   only the engine's code keeps to that. SQLite has no append-only mode
   and Postgres has none, but both can refuse with a trigger:

   ```
   UPDATE events SET actor_id = 'olga'
   Error: the log is only added to
   ```

   - It costs a step nothing that can be measured, and no allocation.
     Measured on SQLite; on Postgres it was tried and refused all three,
     changing, removing and emptying, and its cost was not measured
     until it was built (Step 2, below).
   - It stops a mistake: a fault in the engine, or an administrator with a
     database tool who means another table. It doesn't stop somebody who
     holds the database and wants to cheat, since they can take the
     trigger away. The seal shows that, and stays needed.
   - Three exceptions, each because the engine itself writes there: the
     column `seal` of an event, which the writer may write again
     (ADR-0103, item 8); messages, which are let go after 30 days; and
     `definitions`, where the line of a version may be written again.

8. **No second Postgres user for the logs, for now.** A user who may only
   add is common practice, and Postgres did refuse such a user a change, a
   removal and an emptying of the table. But the engine makes tables
   whenever a class is defined, so its own user owns them, and an owner can
   always give itself the right back. It would take a second owner, whom
   the operator makes, and who alone lets old entries go. That can be
   added without changing anything here.

### Growth, on Postgres

(Built by [ADR-0146](0146-how-long-a-log-is-kept.md), for four of the five
logs: the messages of the inlets keep their 30 days.)

9. **Monthly parts come with the time each log is kept, and not before.**
   Postgres can keep one table as a part for each month. Letting a month
   go then took 7 ms and gave the disk back at once. With `DELETE` it took
   197 ms, and the table stayed as large. Until a log has a time after
   which entries go, parts gain nothing, and somebody has to make next
   month's.
   - Nothing is lost by waiting: a table of 3 million entries was taken in
     as one part in 1 second.
   - Each part then needs the guard of item 7 on itself: with the guard on
     the whole table alone, Postgres still let one part be emptied.
   - Only the five logs on their own. Events in parts are a harder matter,
     since Postgres wants the month in every unique key and an event's id
     is unique by itself.

10. **The ordinary index stays, and not the small one Postgres has for
    data in order of time (BRIN).** That one is 80 kB where an ordinary
    index is 64 to 90 MB, and it finds one day as fast. But it can't give
    the newest entries in order: the newest 100 took 118 ms with it, and
    0.3 ms with the ordinary one. The newest entries are what a log is
    asked for most.

### How they are read

11. **One command, `log`, reads all eleven**, the same on both stores.
    Every entry has one shape:

    ```json
    {"entries": [
      {"log": "user_changes", "seq": 88, "at": "2026-12-24T14:09:03Z", "by": "olga", "kind": "person",
       "what": "set_user", "on": "user/jan", "outcome": "done"},
      {"log": "refusals", "seq": 412, "at": "2026-12-24T14:05:40Z", "by": "payer", "kind": "agent", "for": "ann",
       "what": "pay", "on": "Payment/P-2041", "outcome": "refused", "code": "guard_false"},
      {"log": "events", "seq": 90211, "at": "2026-12-24T14:02:11Z", "by": "jan", "kind": "person",
       "what": "approve", "on": "Payment/P-2041", "outcome": "done"}],
     "next": "..."}
    ```

    - Its members, each optional: `logs` (all when left out), `by`,
      `class`, `id`, `table`, `since`, `until`, `limit` (100 when left
      out, at most 1,000) and `after`, which takes the `next` of the
      answer before.
    - Newest first. Most logs keep the second and not less, so entries of
      two logs in one second stand in the order of the logs' names.
    - It is for administrators. Everybody else reads what they read today,
      with the commands of today, and none of those changes.
    - **An administrator sees a step on a document they may not read**: that
      Jan approved payment P-2041, who, when and which step. Ruled by the
      owner on 2026-12-29: "yes, administrators may see who, when and which
      step". It is what they see of a refused step already (ADR-0136,
      item 8).
    - It shows who did what, to what, when, and how it ended. **Never a
      value.** The entry of a secret says who set it, which no command
      shows today, and never the secret.
    - **A test holds it to be whole**: a log that `log` does not read
      fails the build. So nothing is written that nobody can see.
12. **It reads the eleven tables and puts them in order; nothing is
    written twice.** With a million entries on SQLite the newest 100 took
    0.4 ms, one day of 11,000 entries 2.8 ms, and the slowest question,
    what somebody did who did nothing, 56 ms. On Postgres reading was not
    measured, and has to be before this is built. (It was: Step 3, below.)

## Not in this record

- **How long each log is kept**, and sending a copy to a log system the
  client already has. Item 9 waits for the first.
- **The seal of the other nine logs**: step 2 of ADR-0103.
- **How many steps a second one database can make.** One step to a save,
  each waiting for the disk, made about 350 to 730 a second on this
  computer, with no other entry written at all; documents moved in batches
  make 15,000 (v0.10.0). For enterprise loads this is a larger limit than
  any log, and it needs a record of its own.
- **What is in no log today**: a server that starts or stops, a change of
  its settings.
- **The screens.**

## Consequences

- The core stays as it is: no new dependency, no second file, one file to
  back up. Its speed does not change.
- The full version on Postgres holds one connection more for each
  database, and has a second lock to reason about.
- A database gets the triggers of item 7 when an engine with them opens
  it. The entries that are there are not touched.
- Whoever removes entries by hand today, with a database tool, is refused.
- An engine that is older should open such a database as before. That was
  not tried, and the build has to. (It did: Step 2, below.)

## Performance

What the build has to hold, on this computer, each beside a run of main
in the same hour:

- A step is no slower on either store, and allocates nothing more
  (ADR-0012).
- On Postgres made `FULL`, with 1,000 other entries a second, steps keep
  at least 80% of their speed with none. Measured in throwaway code: 84%
  to 99%. A benchmark for it goes into the repository.
- A read that leaves an entry is no slower than today when nobody else
  writes one.

## Whose decisions these are

The questions in the Context are the owner's, and so are two rulings of
2026-12-29: what an administrator sees in `log` of a document they may
not read (item 11), and the record as a whole. Every item was the
writer's proposal.

## The order of building

1. Items 4 to 6, the log's writer: the fault that holds documents up.
   **Built.**
2. Item 7, the refusal to change an entry. **Built.**
3. Items 11 and 12, `log`, once the reading is measured on Postgres.
   **Built.**
4. Item 9, monthly parts, with the record on how long each log is kept.

## Settled while building

### Step 1, the log's writer

What the items above leave open. The code is
`internal/store/logwriter.go`.

- **The connection is made for the first entry**, not when the database
  is opened: a database that logs nothing on its own costs its server
  nothing more. A connection that is lost is made again for the next save.
- **Nobody pays for the entry of another.** A text Postgres does not take
  fails the whole save. When a save fails and the database itself stands,
  each caller's entries are saved by themselves, and only the caller whose
  entry can't be written is told so.
- **A save that Postgres does not answer is given up after 30 seconds**,
  and everybody in it is told. Without an end, one server that hangs would
  hold every caller of the five logs.
- **A caller who leaves does not take the entry away.** Once given, an
  entry is saved whether or not its caller still waits.
- **A preview, a change that changes nothing, a listing of the
  transitions and a live value give the documents' writer back before
  their entry is saved.** They kept it while they wrote the entry. They
  are still answered only afterwards.
- **An export that is read past a rule** still writes its entry inside its
  own turn on SQLite, where the turn is the same one.
- **Programs of two versions on one Postgres database.** One that is older
  than this record keeps its refusals under the documents' lock and not
  under the log's. Two refusals saved in the same moment could then take
  the same number. The primary key refuses the second, so that one entry
  is not kept and no seal is broken. Servers of one database are to be
  moved together.

### Measured again, as it was built

The benchmarks are in `internal/store/logwriter_bench_test.go`. Main at
f686f42 and the branch ran in turn within the same minutes, three rounds,
on the computer of the Context, whose disk other programs used too.
Steps a second, one caller, each step waiting for the one before; the
other entries are refusals, made by up to 16 callers at once:

| | Alone | Beside 100 a second | Beside 1,000 a second | Entries kept of the 1,000 |
|---|---|---|---|---|
| Postgres, main | 453 / 396 / 409 | 316 / 274 / 322 | **22 / 22 / 22** | 348 to 357 |
| Postgres, step 1 | 410 / 386 / 410 | 473 / 390 / 419 | **383 / 349 / 400** | 997 to 1,000 |
| SQLite made `FULL`, main | 681 / 649 / 697 | 430 / 475 / 494 | 37 / 46 / 43 | 588 to 724 |
| SQLite made `FULL`, step 1 | 716 / 624 / 690 | 665 / 602 / 457 | 367 / 339 / 327 | 986 to 995 |

- **On Postgres steps keep 90% to 98% of their speed** beside 1,000
  entries a second, where 80% was asked. In six pairs run while the disk
  was busier it was 72% to 98%, and 84% in the middle.
- **On an SQLite file made `FULL` they keep about half**, since a file has
  one writer.
- **One entry with nobody beside it**, on SQLite: a read past a rule took
  26 µs where it took 32, an SQL statement 30 where it took 35, a refusal
  35 as before, with 2 allocations more in 182.
- **On Postgres one entry takes as long as it did, and allocates more**:
  a read past a rule 2.3 to 3.2 ms where it took 2.4 to 3.8, with 184
  allocations for 157; a refusal 3.8 to 4.8 ms where it took 3.6 to 4.5,
  with 255 for 226. That is the price of giving up a save after a time.
- **A step by itself allocates what it did**, on both stores.

### Step 2, the guard

What item 7 leaves open. The code is `internal/store/logguard.go`.

- **It holds for the tables of all eleven logs**, fourteen of them: three
  logs keep a part of an entry in a second table. A test asks of every
  table of the engine whether it is a log, so a new log can't be
  forgotten. (Since 2026-12-30 there is a twelfth, `played`, of what is
  played in a sandbox: ADR-0137, item 23.)
- **The order of the log is guarded too.** Where a table keeps it in the
  number of the row, a change of that number is refused.
- **Of a definition only when it was made and by whom may be written
  again.** What was defined, its name and its version stay.
- **Messages may be removed, and not changed.** The database does not ask
  how old a message is: the engine does.
- **On Postgres a statement is refused before it looks for entries**, so
  also when it would find none. Asking for each row would read the event
  once more each time its seal is written again.
- **A guard that somebody took off is there again at the next opening**,
  and so is one that was switched off on Postgres. An opening that finds it
  whole writes nothing.
- **What it does not catch.** Removing the whole table, and on SQLite
  `INSERT OR REPLACE` with the number of an entry that is there: SQLite
  tells no trigger of the row it takes out. The check of the log names an
  event or a refusal that was replaced so, since they carry seals, and
  names every version whose event is gone when the table of the events
  is. That another log was removed whole, the refusals too, nothing
  shows.
- **Older engines open such a database as before.** Main before this step
  and the branch opened one database in turn, five times on Postgres and
  four on SQLite, and moved a document each time. The engine of v0.10.0 did
  the same on an SQLite file that was given the triggers by hand. The
  check of the log found no fault.

Measured on 2026-12-30, main at a87f5ba and the branch in turn, on the
computer of the Context. The median, with the least and the most; the
first row is from the comparison of every hot path, which found no
difference:

| | Main | With the guard |
|---|---|---|
| A step, SQLite as the core makes it (`BenchmarkTransition`) | 52.5 µs | 52.4 µs |
| A step, SQLite made `FULL` | 4.13 ms (3.48 to 4.43) | 4.11 ms (3.55 to 4.36) |
| A step, Postgres | 2.69 ms (2.47 to 3.01) | 2.70 ms (2.45 to 2.93) |
| A seal written again, SQLite | 0.78 µs (0.76 to 0.79) | 0.77 µs (0.77 to 0.78) |
| A seal written again, Postgres | 24.2 µs (24.1 to 24.6) | 24.3 µs (24.2 to 25.2) |
| An opening, SQLite | 3.85 ms (3.82 to 4.01) | 4.01 ms (3.96 to 4.07) |
| An opening, Postgres | 79.5 ms (77.4 to 81.9) | 80.9 ms (80.0 to 82.5) |

The allocations of a step and of a seal are the same on both. A new
SQLite file is 8 KB larger, 672 KB where it was 664.

### Step 3, the command

What items 11 and 12 leave open. The code is `internal/store/onelog.go`.

- **`what` is one word for one thing.** It is the transition, the action,
  or the command that does such a thing. A user that was made is
  `create_user`, and so is the refusal to somebody who tried to make one,
  though the logs write them in different words. What no command does,
  such as a passkey that was added, keeps the word of its log.
- **`on` names a document as `Class/id`**, and everything else as its kind
  and its name: `user/jan`, `table/Rate`, `class/Note`, `group/night`,
  `connection/model`, `secret/model/key`, `inlet/bank.paid`, `file/` with
  the hash.
- **Two members more.** `version`, of a definition, which has no number
  in its log. `times`, of an entry that counts how often the same came
  again.
- **A sign-in that was refused has no `by`.** Somebody gave the name of
  the user, and who it was is not known. The user is under `on`, and `by`
  finds only the sign-ins that were let through.
- **`class` finds the definitions of the class too, and `table` those of
  the table.** What a request used and a message of an inlet are found by
  the document they were for.
- **One answer is of one moment**: one statement reads all the logs. An
  entry written while somebody reads on is on no later page. An `after`
  that belongs to a question about other logs is refused.
- **An entry with a wrong clock stands where it was written.** By its own
  moment, one entry of 1970 would hold back every older entry of its log
  until the other logs have ended. To see that, 20 entries more than an
  answer holds are read of each log.
- **A moment is also taken as `log` answers it**, `2026-12-24T14:09:03Z`,
  by every command that takes one. The commands took
  `2026-12-24 14:09:03` alone, so that the moment of an entry could not be
  given back as `since`.
- **No index was added.** Writing an entry costs what it did.

Measured on 2026-12-30 on the computer of the Context, with
`BenchmarkLog`: a million events over a hundred days, and 100,000 entries
in each of the five logs that are written on their own. Milliseconds, the
middle of three runs on each store:

| The question | SQLite | Postgres |
|---|---|---|
| the newest 100 | 1.7 | 2.7 |
| the newest 1,000 | 10.4 | 9.5 |
| the next 100, with `after` | 1.7 | 2.8 |
| the last day | 1.1 | 3.3 |
| the newest 100 refusals | 0.1 | 0.9 |
| a class most documents are of | 0.9 | 1.6 |
| what somebody did, one of 200 | 5.6 | 7.2 |
| one document, 20 entries, from the first day | 50 | 54 |
| one day, 50 days back | 51 | 56 |
| the first day, 100 days back | 91 | 132 |
| a class one event in 10,000 is of | 73 | 7.2 |
| a class that has nothing | 72 | 6.4 |
| what somebody did who did nothing | 79 | 88 |
| a period that begins after the last entry | 95 | 45 |

- **The slow ones read a whole log to its end**, since they look for
  something that is not there or is far back: about 0.1 s for a million
  events, and longer as the log grows. They hold up nobody who writes.
- **An index would make them fast, and would be paid for by every step.**
  Item 2 measured what one more table costs a step. It is not worth it for
  a question asked now and then.
- **Postgres has to know the size of its tables**, which it finds out by
  itself about a minute after many rows came. In a database just filled,
  the question for a class took 434 ms.
