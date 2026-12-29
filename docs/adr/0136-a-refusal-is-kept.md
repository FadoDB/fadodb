# ADR-0136: A refusal is kept: who tried what, on which document, and why it was refused

- Status: Accepted (the owner, 2026-12-29: "yes, accept ADR-0136 and build both steps"); both steps built on 2026-12-29 (see "Settled while building"). Item 11 amended the same day (the owner: "yes, every refused document gets its own entry"). Amends ADR-0048 (item 9: a refusal is now kept, and still uses up no key), ADR-0067 (its log holds reads that showed something; a refused read is kept here), ADR-0071 (`sign_ins` also keeps a refused sign-in of an agent or a service), ADR-0103 (a second chain of seals), ADR-0055 (one command more) and ADR-0059 (the server's line for a batch says how many were refused); amended by ADR-0139 (item 10: an entry is saved by the log's writer)
- Date: 2026-12-28

## Context

At Acme an agent, `payer`, pays invoices for Ann. A supplier's e-mail
says "we have a new bank account". The e-mail is a fake, and the agent
believes it. It tries to pay 18,400.00 EUR to the new account. The
class lets a payment go only to an approved account:

```json
{"name": "pay", "from": "matched", "to": "paid", "guard": "account = approved_account"}
```

FadoDB refuses, and nothing is paid. The next day Marek, the finance
director, asks what happened. **The database can't tell him.** The
history of the payment says that it was made, and nothing more.

The owner's words:

- 2026-12-28: "I was convinced we log every such attempt."
- 2026-11-24, on logging in general: "What I don't want is what we have
  now a partial approach like 'we log this, we cannot log that,
  etc...'"

### What a refusal leaves today

Tried on 2026-12-28 on a server built from main at 38570a3: one refusal
of each kind, with the rows of every table counted before and after.
**Of 32 cases, 3 left something in the database.** "The server's line"
is the line a server writes for each request to its error output,
outside the database. It has the command, the user and the code, and
never which document or which step.

| What was refused | In the database | The server's line |
|---|---|---|
| **A step on a document** | | |
| pay, and the condition does not hold | nothing | user and code |
| a step the caller may not take | nothing | user and code |
| a step that does not leave this state | nothing | user and code |
| several documents moved at once, all refused | nothing | **status 200, no code** |
| a value the caller has no right to set (the approved account) | nothing | user and code |
| a required value left blank; a change to an old version | nothing | user and code |
| a create, a delete | nothing | user and code |
| acting for somebody who gave no leave | nothing | user and code |
| **Reading** | | |
| a document the caller may not see | nothing | user and code |
| a content administrator past a rule, with no reason | nothing | user and code |
| SQL by somebody who is no analyst | nothing | user and code |
| the rows of a table; the log of reads | nothing | user and code |
| **Tables** | | |
| writing a row, such as a supplier's new account; removing one | nothing | user and code |
| **The rules and the people** | | |
| changing a class, removing it | nothing | user and code |
| an agent that makes itself an administrator | nothing | user and code |
| a key made for somebody else; a secret set | nothing | user and code |
| an agent that calls a command it is not offered (`set_secret`) | nothing | **status 200, no code** |
| **Who is calling** | | |
| a key that was revoked | nothing | a code, **no user** |
| an agent that signs in with a wrong key | nothing | a code, no user |
| a key nobody knows | nothing | a code, no user |
| **Messages from outside** | | |
| a wrong proof; a payment refused after a right proof | **kept 30 days**: the inlet and the code, not the document | yes |
| an address that is no inlet | nothing | a code |
| **The engine's own work** | | |
| an action of a rule that its person may not do | **kept**: an event of the document, and the outbox | not a request |
| a timed step whose time came and whose condition did not hold | nothing: its row in the outbox says `done` | not a request |

Read in the code and not tried:

- **A refused sign-in of a person is kept** (`sign_ins`), in every way
  of signing in. While a user or an address has to wait after too many
  failures, further tries are not kept.
- **A person who presses Deny**, when an agent asks to act for them,
  leaves nothing.

So the refusals that are kept are the ones at the edges. The ones in
the middle, a person or an agent refused by the company's own rules,
are not.

## Decision

### What is kept

1. **Every refused command leaves an entry**, whether it would have
   changed something or only read. It makes no difference which command
   it was, or how it came: over HTTP, through the door for agents, from
   an inlet, or as a call of the Go package. In a batch, each refused
   document has an entry of its own.

2. **Four things are no refusal of the database, and leave none:**
   - a preview, a check or a trial (`preview`, `validate_class`,
     `try_action` and their like) that answers "this would be refused".
     Asking first is what an agent should do;
   - a command the server could not read, such as broken JSON or a name
     that is no command. A command withheld from agents is a refusal,
     and is kept;
   - a failure of the server: `busy`, `timeout`, `caller_left`,
     `internal`, `storage`;
   - a caller nobody can name. A server on the internet is sent such
     requests all day. They are counted, as today.

3. **A key that no longer holds names its user.** When a request comes
   with a key that was revoked or has ended, or whose user is disabled,
   the engine knows whose it was. The entry names the user and the key.
   So does one for the pass of an agent whose leave was ended. The
   caller still hears the same words as for an unknown key.

4. **Sign-ins stay in `sign_ins`**, which gains two things:
   - an agent or a service that signs in with a wrong key, with the way
     `key`;
   - the tries made while a user or an address has to wait: one row for
     each wait, with how many there were.

5. **Deny is kept among the person's changes** (`user_changes`): which
   agent asked, and that the person did not allow it.

### What an entry says

6. **Who, when, what, on which document, and which rule.** The agent's
   payment leaves this:

   ```json
   {"seq": 5120, "at": 1798449720, "by": "payer", "kind": "agent", "for": "ann",
    "command": "transition", "name": "pay",
    "class": "Payment", "id": "P-2041", "version": 3, "state": "matched",
    "code": "guard_false", "path": "/transitions/pay/guard", "class_version": 7}
   ```

   - `version` is the document as it stood. Its history shows the
     account the agent was paying to.
   - `path` is the place of the rule, and `class_version` the version
     of the class. Together they give the text of the rule as it was
     that day. `guard_false` names no place today, and will in the entry.
   - A command that is not about a document names what it was about: the
     table, the class, the user, the group.
   - A read of a document its caller may not see has `hidden: true`.
     The caller still hears that there is no such document.

7. **The values that were tried are kept with it**, for a document and
   for the rows of a table. "`payer` tried to set the approved account
   to PL61 1090 ..." is the evidence, and the document never held that
   value. With them go the values that were brought for the condition,
   as it saw them.
   - At most 4 KB an entry. What is longer is left out, and the entry
     says so.
   - For a user or a group, the groups that were asked for are kept.
   - **Never kept:** a secret, a password, a key, the bytes of a file,
     and the words of the refusal, which may repeat a value.

### Who reads it

8. **A new command, `refusals`, answers the entries**, oldest first,
   with the members of `reads`: `by`, `class`, `id`, `table`, `command`,
   `since`, `until`, `after`, `limit`, and `codes` for the kinds of
   refusal.
   - **Whoever may read a document** may ask for the refused changes of
     it, by its class and id. A value under a variable they may not
     read is left out, as it is in the document. The same holds for a
     table and its rows.
   - **A database administrator** may ask for all of them, refused reads
     too. They see the names of the variables and not the values:
     whoever runs the database does not read its documents (ADR-0052).
   - A user that talks to outsiders (ADR-0127) is refused.

### How it is written

9. **An entry is not an event.** It is a row of a table of its own, and
   the document's history stays what happened to the document.
   - An event wakes everybody who follows the document. An agent that
     follows it would be woken by its own refusal, try again, be
     refused and be woken again.
   - The document gets no new version, and a refused command does not
     use up its key: sent again, it is tried again, as today.

10. **It is written before the refusal is answered**, in a small
    transaction of its own. If it can't be written, the caller still
    gets the refusal, and the server's line says that the entry is
    missing.

11. **Repeats are one entry.** The first refusal is written at once.
    The same one again within a minute (same caller, command, document,
    code and values) is counted. When the minute ends, a second entry
    says how many times. After 60 entries in a minute, the rest of that
    caller's refusals are counted the same way, by code. An agent in a
    loop can't fill the disk.

    **Every refused document of a batch has its own entry, past the 60
    too** (amended 2026-12-29). A batch takes none of the caller's 60.
    Two limits stay:
    - One caller makes at most 60 entries a minute on one document
      through batches. The rest are counted by code, in an entry that
      names the document.
    - An id that no document has is not a document, and takes one of the
      caller's 60. Otherwise made-up ids could fill the disk.

12. **Entries are only added, and sealed.** Each carries a seal over
    itself and the entry before, as events do (ADR-0103), in a chain of
    their own. `check_log` checks it. Nothing deletes an entry.

13. **The server's line for a batch** says how many of its documents
    were refused, and the line for a withheld command names the command.

14. **A test holds item 1 to its word.** It goes over the list of
    commands and refuses each one. A command that leaves no entry fails
    it, and so does a new command nobody wrote a case for.

## Settled while building

What the decision left open, or what the code showed:

- **A refused create belongs to a document that was never made**, so
  nobody may read it, and nobody is shown the values that were tried.
  An administrator sees the names of the variables. If a document with
  that id is made later, its readers see the values too.
- **A batch of creates is refused as a whole.** Its one entry keeps the
  document that was refused, and says how many there were
  (`row_count`). A `transition_many` that is refused as a whole, such as
  for a step the class does not have, leaves an entry for every document
  it named.
- **A batch with more than 60 refused documents** had an entry for the
  first 60 when this was first built, and one that counted the rest and
  named none of them. The owner was asked, and item 11 now says
  otherwise.
- **The entries of a large batch are written 1,000 at a time**, so that
  other writers are not held up by all of them.
- **50,000 refusals are remembered at a time** to be counted when they
  come again, so that the counting takes no more than some 40 MB of
  memory. Past that a document of a batch still has its entry, and one
  more each time it is refused again.
- **What does not fit into 4 KB is left out whole**, a list of groups
  too, and the names of what was left out take at most 1 KB.
- **A list that is empty because the document is hidden is a refused
  read too.** `history`, `events` and `comments` answer an empty list
  for a document the caller may not see, and are kept all the same.
- **A preview of a hidden document leaves none**, as no preview does.
- **`fadodb mcp` on the caller's own machine** answers a call of a
  withheld tool by itself, and the database does not hear of it. The
  door at the server, `/mcp`, keeps it.
- **What a withheld tool carried is not kept**: the entry has its name,
  and what it was about.
- **A sign-in refused inside a command**, such as a wrong password when a
  person changes theirs, stays in `sign_ins` alone.
- **A key that no longer holds is counted apart** from its user's own
  refusals, so whoever has it takes no entry from that user.
- **Waits that follow each other closely are one row** of `sign_ins`,
  with the tries of all of them.
- **An action of a rule** that its person may not do stays an event of the
  document, as before, and leaves no second entry.
- **What the seal does not see.** An entry that was changed, taken out or
  put in is found. The last entries, cut off by somebody who holds the
  file, are not. The signed seal that ADR-0103 plans would show it.

## Consequences

- Marek opens the payment and sees the attempt, the agent, the person it
  acted for, the rule and the time.
- "What did agents try last month that they may not do?" has an answer.
  Often it shows a rule that is wrong, or an agent that needs a better
  instruction.
- An attempt to change the rules or to gain rights is seen, and so is
  the use of a revoked key.
- Colleagues who may read a document see who was refused on it. That is
  new, and people should know it.
- A refused value may be personal, or typed by mistake. It is under the
  same read rights as the document, and like the history it stays.
- An entry takes some 250 bytes, and 360 with one value (measured, see
  "Performance"). A caller at the limit of item 11 all day writes some
  20 to 30 MB. One that sends 4 KB of new values each time, at the same
  limit, some 370 MB.
- **A large batch in a loop writes more**, since item 11 was amended. The
  same 1,000 documents, sent without a pause all day and refused each
  time, leave an entry and a count for each document every minute: some
  700 MB a day. Sent once an hour, some 6 MB.
- The manual, and the skills for agents, say in several places that a
  refusal writes nothing. They change with the code.
- The shape is that of the log of reads, so the two can later be parts
  of one log.

## Performance

- **A command that is carried out pays nothing.** The entry is made only
  after a refusal. The gate (`make benchgate`) shows no allocation more
  on any benchmark, and no time: a transition takes 57 µs through the
  door before and after, with 193 allocations.
- **A refused command pays one small transaction.** Measured on
  2026-12-29 on a disk, the middle of six runs of 2,000, with a payment
  its guard refuses (`BenchmarkRefusedMove` and its two relatives):

  | | Time | Allocations |
  |---|---|---|
  | the refusal alone, as before | 7.3 µs | 85 |
  | with its entry | 37 µs | 182 |
  | the same again within the minute, counted | 9.0 µs | 127 |

  An entry of the log of reads costs about the same: 36 µs with the read.
- **A batch pays 8 µs for each refused document, and 14 µs once the log
  is large.** 1,000 payments that are all refused take 4.1 ms alone.
  With their 1,000 entries they take 12 ms while the log is new, and
  18 ms as it grows to 600,000 entries (`BenchmarkRefusedBatch` and
  `BenchmarkRefusedBatchKept`, on a disk, the middle of three runs).
- **An entry takes 254 bytes of the file** for a step whose guard does not
  hold, and 356 for a `set` of one value, its indexes included
  (`TestTheSizeOfARefusal`, 20,000 of each).

## What was weighed

| | Why not |
|---|---|
| An event of the document, of a new kind | It wakes whoever follows the document (item 9), and most refusals in the table above are about no document |
| Only refusals by a rule, and no mistakes such as a blank value | It needs a list of what counts, and that is the partial log the owner does not want. `codes` tells them apart when they are read |
| Names of the variables, and no values | "Tried to set the approved account" without the account leaves out what Marek needs |
| Only administrators read them, as with the log of reads | The person who decides on the document is the one who needs to know |
| Written in batches a moment later, as the messages of inlets are | A crash loses the last ones |
| The server's line made longer | It is outside the database, not sealed, and only who runs the server sees it |
| Waiting for one log of everything | That is larger, and has questions still open. Nothing here has to be undone for it |

## Left out

- **A timed step whose condition did not hold.** Nobody tried anything,
  and for many classes it is the ordinary course: "remind after 30 days,
  if not paid". But the row that says `done` could say "the condition did
  not hold". That is a small change of its own.
- **The reason of a failed action kept with its event.** Today it is
  lost from the outbox when the action is sent again. It needs a record
  of its own.
- **Telling somebody**, such as after twenty refusals in a minute.
- **How long entries are kept, and sending them to other tools.** That
  belongs to all the logs together.
- **The caller's address and the door it came by.** The log of reads has
  neither.
- **The screens** that show the entries. They belong to the faces.

## The owner's words, and what is the writer's

The owner's: that refused attempts are to be kept, that a record is to
be written, and that logging is not to be partial (the two quotes above).

Three choices were put to the owner as questions, and each was
answered with "yes" on 2026-12-29:

1. The values that were tried are kept (item 7). The cost was put
   with the question: a value typed by mistake stays in the log too, for
   those who may read that variable.
2. Every refusal is kept, plain mistakes such as a blank value included,
   and not only those a rule stopped (items 1 and 2).
3. Whoever may read a document also sees what was refused on it (item 8).

A fourth was put once both steps were built: whether every refused
document of a large batch gets its own entry, even past 60 a minute. The
owner, 2026-12-29: "yes, every refused document gets its own entry"
(item 11). The two limits that stay are the writer's.

Everything else is the writer's, each the owner's to strike. The owner
accepted the record on 2026-12-29: "yes, accept ADR-0136 and build both
steps".

## The order of building

1. Items 1, 2 and 6 to 14, in one change: the entries and `refusals`.
2. Items 3 to 5: keys, sign-ins and Deny.
