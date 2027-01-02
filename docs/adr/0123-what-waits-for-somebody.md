# ADR-0123: What waits for somebody

- Status: Accepted (the owner, 2027-01-02: "yes, add the addresses with the mark, and accept all five", of the five built records on people, groups and signing in, each as it reads, with the points it had put for him to strike); built on 2026-12-12 (items 1 to 10). Item 1 gained
  `version` and `created_by` on 2026-12-29, and, under each class,
  `agent` on 2026-12-30 (ADR-0143)
- Date: 2026-12-12

## Context

Ann, at Acme, asks Claude: "What waits for my decision?" The database
holds 27 classes. Claude lists them, reads each one, works out from its
lines who may change a document and who may take each transition,
writes a condition for each class, and queries each: some fifty calls
before the first word of an answer, and a wait Ann notices. An agent
that reads the lines of a class wrongly answers wrongly, and nothing
tells it.

The owner, on 2026-12-12: "One question will repeat very often: 'What
waits my decision?' This is a query through all classes which shows
those instances where I am set as editor. If I am set as editor it
means document waits for me to do something with it. Of course we also
need to take into consideration single and parallel users states. But
I think, we should do something for Agents to get answer to this
question immediately. Agent should not analyse the whole Fado system,
discover processes and loose time."

And the limit he set the same day, when the command was put to him:
"we don't want to impose business logic onto the engine, so we don't
want to write a pre-configured query for every single 'business
questions'. These questions I gave you, are generic process questions
and I think, those are most common ones."

What exists:

- **The lines of a class say it already.** The read rule says who sees
  a document; the update rule, with the write rights of each state,
  who may change it (ADR-0049, ADR-0041); the rule of a transition, or
  the update rule where it has none, who may take it, and its guard
  whether it may be taken now (ADR-0040). A class that gives each
  state its own editors writes them into these lines, and so does one
  where somebody takes a document so that only they work on it.
- **For one document the engine answers it**: `transitions` lists the
  transitions leaving its state with whether the caller may take each
  now, and `preview` what a change would do.
- **For one class a caller can ask it**, when it knows the class:
  `count` and `query` with the update rule as the condition. The
  server's page for people does so, class by class, in the browser. A
  line that looks into a table is refused as a filter (ADR-0038), and
  such a class is left out there. The rule of a transition is not
  asked at all, so a request that waits to be approved by somebody who
  may not change it is not found.
- **`due`** lists what a commit would move by itself (ADR-0047), which
  is another question.

The second point matters more than it looks. A class written by the
guide closes a sent document with the rights and says on each
transition who may take it. Read on 2026-12-12 on the owner's test
server: `PurchaseRequest` has the update rule `STATE() = "draft"` and
lets a person approve. A submitted request has no editor, and waits for
a person all the same.

And an agent is not its person. Ann's Claude is a user of its own that
acts for Ann (ADR-0071, item 7): `USER()` is the agent. Where a class
says that only a person approves, nothing waits for the agent, ever;
what Ann asked is what waits for Ann.

## Decision

1. **One command answers it: `waiting`**, in Go `Waiting`. It reads; it
   takes `class`, `app`, `limit` and `offset`, all of which may be left
   out, and of the options `for` alone. It answers, under `waiting`:
   `for`, whose the answer is; `count`, how many documents wait;
   `at_least`, true when the engine stopped counting before the end;
   `classes`, each class in which something waits, in the order the
   classes were defined, with its `app`, its `count` and its own
   `at_least`; `documents`, the page asked for, the longest waiting
   first, by the moment each entered its state; and `more`, true when
   documents follow. Each document says its `class`, `id`, `title`,
   `link` (ADR-0111), `state`, `since`, the moment it entered that
   state, `change`, whether the person may change a value of it now,
   and `transitions`, those whose rule lets the person take them, each
   as the command `transitions` answers it: its `name`, the state it
   leads `to`, `enabled`, whether its guard holds as the document
   stands, and the `code` that says why where it does not.

   Since 2026-12-29 a document also says its `version`, which a command
   that changes or moves it names, and `created_by`, who made it. A page
   that shows the list with its buttons then asks nothing more: before,
   it read each document again to learn the two.

2. **A document waits for a person when** it is in a state that is not
   final, the person may read it, and one of two holds:
   - they may **change** it: the update rule lets them, and the write
     rights of the state leave them a variable somebody types whose
     cell is open, names a group of theirs, or holds a formula that is
     TRUE of the document;
   - they may **move** it: a transition with a name that is not
     automatic leaves its state, and the rule of the transition lets
     them, or the update rule where it has none (ADR-0049, item 2).

   That is the owner's "where I am set as editor", widened by the
   transitions a person may take without being an editor. He agreed to
   the widening on 2026-12-12 ("Yes, let's go"), put to him as "I may
   change it or take one of its steps now".

   **The guard of a transition does not decide it**, which is narrower
   than "now" in what was put to him, and the writer's change, found
   while building. A guard is a condition on what the document holds,
   and it is often the person's to meet with the move itself: the
   expense of the operator's skill is rejected with a note, its guard
   is `NOT ISBLANK(note)`, and the approver gives the note with the
   transition. Until they act the guard does not hold. A rule that
   counted the guard would leave out exactly the documents that wait
   for a decision. So a document waits for whoever the rule of a
   transition names, and each transition says under `enabled` whether
   it can be taken as the document stands. A transition that waits for
   something else, three approvals that have not come, is listed the
   same way, not enabled: the document is the person's, and not yet
   theirs to move.

3. **The engine adds no rule to the lines of the class.** It has no
   notion of an approver, a task or a deadline. A class in which
   somebody takes a document writes that into its update rule, and the
   answer follows; several approvers who each have a document of their
   own each find theirs; a class that keeps several approvers in one
   document says in its lines when a person's part is done, or the
   document goes on waiting for them. What a designer wants a document
   to wait for, the class says.

4. **It answers for whoever the call is made for.** A call that names
   nobody is answered for its caller. A caller that acts for somebody,
   an agent a person connected or a substitute, is answered what waits
   for that one: the rules are asked as that person, with the kind and
   the groups the database keeps of them, and `ACTINGFOR()` blank. The
   caller is shown, and counts, only the documents it may read itself.
   A substitution for some classes (ADR-0053) answers for those; one
   class named and not covered is refused, as every call for somebody
   is. A database that keeps no users knows the groups of nobody but
   the caller: there a call for somebody is refused with
   `not_supported`, and the program that names its callers asks as
   that person.

5. **Nobody is answered past a rule.** A content administrator is
   asked the rules as anybody: what they could act on past a rule,
   with a reason, does not wait for them. The command takes no
   `reason`.

6. **Which classes.** Every class that has states, in the order they
   were defined, but those of the engine's own app, `System`, and the
   classes the engine brings: they keep the server and are no process
   of anybody's. `class` names one class and `app` the classes of one
   app, `System` and its classes too. A class without states stores no
   documents; named, it is refused with `stateless`.

7. **How it is asked.** For each state of a class that is not final,
   the conditions of item 2 are put together for the person. A
   condition that a statement can say is translated as the read rule
   of a filter is (ADR-0049, item 5), with no read right narrowing
   what it compares, since the engine asks and not the caller. An
   `INGROUP` of a group named in the formula is answered first, and so
   is `STATE()` compared with a text, since the documents asked are of
   one state: a state in which nothing can wait for the person is not
   read at all. The store then counts the documents of each state in
   one statement and hands the first of them.

   A condition a statement cannot say is asked of each document by the
   Go VM, as `transitions` asks it: a rule that looks into a table or
   another class, calls a function of a state, or works a figure out
   of the lines of a document. So is every document found for a caller
   that asks for somebody else, which is read as the caller. The engine looks at no more than 1,000 documents of one
   state this way, the longest waiting first: past that the count is a
   lower bound, and `at_least` says so.

   The documents of the page are always asked by the VM, which lists
   the transitions of each with what their guards say, a value that is
   brought before a guard brought as a move would bring it (ADR-0078,
   item 4); and one that moved since the statement found it is left
   out.

8. **A document an older version of the class made** is asked by the
   lines the class has now over the values it holds, as `transitions`
   asks it.

9. **The door says to ask it first.** The sign of the door for agents
   (ADR-0064) names `waiting` second, after the guide and before the
   tools that read the classes: "Asked what waits for somebody, call it
   first; do not read the classes to find out."

10. **This is not a family that grows by itself.** A command of the
    engine answers a question that holds for every process, whatever
    the business. A question of one business, unpaid invoices or late
    deliveries, is a `QUERY` in a class and a page of an app. The owner
    named three such questions on 2026-12-12: what waits for me, the
    way one document went, and how the processes stand. This record is
    the first; each of the other two is a record of its own.

## The owner's words, and what is the writer's

The owner's: the question, that it goes through all classes, that it is
answered at once without the agent discovering the processes, that
states with one person at a time and with several in parallel count,
that the engine holds no business logic and no query for each business
question, and his yes to counting the transitions a person may take.

The writer's, each his to strike:

- item 1: the name `waiting`, the members of the answer and their
  names, the order by the moment a document entered its state, the
  limits of a page (50 unless said, 1,000 at the most);
- item 2: that the write rights count, so that a document its owner may
  no longer change does not wait for the owner; that the guard does not
  decide whether a document waits, and is told with each transition;
- item 4: that a caller acting for somebody is answered for that one,
  and asked the rules as that one; that it is shown only what it may
  read itself; the refusal where no users are kept;
- item 5: that a content administrator is asked as anybody;
- item 6: that the engine's own app is left out unless named;
- item 7: the 1,000 documents the engine looks at one by one, and
  `at_least`;
- item 9: the sentence on the sign and its place.

## Consequences

- The command set gains one command that reads. No change to the class
  format, the storage or the bytecode. The filter compiler gains a way
  to translate a condition that is a class's own for one principal and
  one state, built from the parts the read rule is translated with.
- An agent asked what waits makes one call. A page for people can ask
  the same command in place of two questions a class.
- The order is by the moment of entry into the state, which no index
  holds: where many documents of one state wait for one person, the
  store sorts them to hand the first. Measured below.
- A class whose lines look into a table is answered, where a filter
  refused it; bounded, and said so.
- What an agent may do itself is still what `transitions` and
  `preview` answer it. The answer of `waiting` asked by an agent is
  its person's.

## Left out

- **Who else it waits for**: "only you" apart from "you or any of five
  approvers". The lines say it; a page that draws a state's people
  reads them already.
- **How long is too long**: a document that waits longer than is usual
  in its state. That is the third of the owner's questions, how the
  processes stand, and a record of its own.
- **Telling people** what came to wait for them is ADR-0118.
- **A caller told how many documents it may not see.** An agent that
  acts for Ann and may not read a class is told nothing of what waits
  for her there.

## Performance

Measured on 2026-12-12 on the developer's machine, through the engine,
on a database in a file on disk, with the store alone and no copy for
the analytical engine. Nothing was measured of this before: the
command is new.

The database: 27 classes with states. One holds 1,000,000 expenses,
written as the server's page for designers writes a class, the update
rule naming the author of a draft and the approvers of what was
submitted: 100,000 are drafts, 50,000 are submitted and the rest are
finished. One holds 200,000 requests, written as the guide writes one,
with an index on the owner and on the approver; and 25 hold 100 each.

Three runs of the program, each asking five times after a first call;
the figures are the least and the most of the fifteen:

| Who asks | What waits | `waiting` | Class by class |
|---|---|---|---|
| an approver | 50,529 documents in 27 classes, the first 50 handed | 100 to 109 ms | 332 to 344 ms |
| an author | 126 documents in 2 classes, the first 50 handed | 107 to 114 ms | 343 to 354 ms |
| somebody nothing waits for | none | 54 to 62 ms | 336 to 350 ms |

"Class by class" is the control, on the same database in the same
hour: what a page asks today, for each class a `count` and a `query` of
15 with the update rule as the condition. It is two calls of the Go
API a class, with no network and no agent between them, and it
answers less: it asks no rule of a transition and no write right.

The first call of a program takes 118 to 134 ms, the statements being
prepared.

Where the time goes: the 100,000 drafts are read to find those of one
author, since no index says who made a document, and the 50,000
submitted expenses are put in order to hand the 50 that waited
longest. Both grow with the documents that are open in one state of
one class, not with the documents of the database: the 850,000
finished expenses cost nothing. The requests, whose owner and approver
have an index, are a small part of it: asked alone, that class answers
an approver for whom 404 requests wait in 4 to 5 ms, after a first
call of 16 to 17 ms, an owner of 23 in 0.2 to 0.6 ms, and somebody
nothing waits for in under 0.1 ms (three runs of five asks). On the
same database made a fiftieth as large, 20,000 expenses and 4,000
requests, the three answers take 2 to 4 ms, measured the same way.

A state is asked in one statement, the page, where the page is not
full: it then holds all that waits there. Past a full page a second
statement counts.

Not measured: a database on Postgres; a program that keeps the copy;
the looking one by one at its bound of 1,000 documents a state.
