# Versions

A company builds on FadoDB: programs that send it commands, reports
that read its views, agents that work through its door, and the
databases themselves, which hold years of documents. This chapter says
what a new release may change under all of that, and what it may not.
It is for whoever decides when to move to a new release, and for
whoever writes a program that has to go on working after the move.

The decision is
[ADR-0150](../adr/0150-what-1-0-promises-and-how-a-change-is-made-after-it.md).
A test plays the refusals of this chapter and holds its numbers to the
engine's own.

> **The promise begins at v1.0.0, and 1.0 is not released yet.** Every
> release so far is a pre-release: its version begins with 0, and any
> of them may change anything, with a decision record. What holds
> today is under [Today, before 1.0](#today-before-10). The rest of the
> chapter is what holds from v1.0.0 on.

## Today, before 1.0

- **A release may change anything, and says so.** Each change is in
  the [changelog](../../CHANGELOG.md), and a change to what a program
  leans on has a decision record under [docs/adr](../adr/README.md).
- **A database is carried forward already.** A database that v0.7.0 or
  a later release made is brought up by every later release, when it
  opens it: see [A database goes forward](#a-database-goes-forward).
- **The addresses are `/v1`, and stay so.** A command, a member of it
  and a member of its answer are not removed or renamed without a
  record.
- **The list of what the engine has is written down**, in
  [api/promise.txt](../../api/promise.txt), on every change. No release
  has kept a copy of it yet; the first is kept at v0.12.0, so that what
  changes between v0.12.0 and v1.0.0 shows: see
  [The kept lists](#the-kept-lists).

## The rule

From v1.0.0 on, in every release whose first number is 1, each thing
of the list below may gain, and loses nothing. Nothing of it is taken
away, renamed or given another meaning.

So a company moves from any 1.x to any later 1.x, and what it built
goes on working.

## What 1.0 promises

<!-- what 1.0 promises -->
| Thing | What is promised | Where it is written down |
|---|---|---|
| A definition: of a class, a table, a schema, an app, words, an action, an inlet | A definition that v1.0.0 takes, every 1.x takes, and it means the same. A definition a database holds is never refused when the database is opened. A name a definition of 1.0 may use is not reserved later. A limit the engine sets may rise and does not fall | [The class](class.md), [Tables](tables.md), [Apps](apps.md) and their neighbours; the [suites](../../conformance/README.md) |
| The formula language and its functions | Every case of the suites answers what it answers. A function keeps its name, its arguments and the type it answers. Functions are added | [The functions](functions.md); the suites |
| A command | Its name, its members and what each means, whether it reads, writes or destroys, its address `POST /v1/<command>`, and the members of its answer. Commands are added, and members that a caller may leave out | [The commands](commands.md); [api/openapi.json](../../api/openapi.json) |
| A refusal | Its code and what the code means, and the place it names. Codes are added | [The refusals](refusals.md) |
| An event | Its kinds and its members, and the call an action receives with its headers and its signature. Kinds and members are added | [api](../../api/README.md) |
| The stream of changes | How it is asked, what it says and where it goes on after a break | [The stream of changes](the-stream-of-changes.md) |
| The views for SQL | The name of each view of a class and of a table, its columns, and how a value looks in SQL. Columns are added | [Views and SQL](views-and-sql.md) |
| The database | That a later release opens it and loses nothing. Not the tables the engine keeps in it | [below](#a-database-goes-forward) |
| The bytecode and the bundle | The format stays 4 through 1.x. A page names the browser VM by that number, `fadodb-vm@4` | [The bundle](the-bundle.md) |
| An app's package | A package a release of 1.x made, every later 1.x takes. An earlier release may refuse one a later release made, and says why | [Apps](apps.md#an-app-from-one-database-to-another) |
| The door for agents | Every command but the five the door withholds is a tool of the same name with the same members. The tools that are no command keep their names and members | [The door for agents](the-door-for-agents.md) |
| The Go packages `fado`, `fado/httpdoor`, `fado/notify`, `fado/outbound` | Every exported name keeps its form and its meaning | their Go documentation |
| The library of C | The functions of `fadodb.h`, what each takes and answers, and who frees what | [In a program of another language](other-languages.md) |
| The program | The names of its commands and their flags, and the names a settings file may hold | [Commands from a terminal](commands-from-a-terminal.md), [Serving a database](serving-a-database.md) |
| The packages for other languages | The calls the manual names for `fadodb` on PyPI and `fadodb-vm` on npm | [In a program of another language](other-languages.md), [The bundle](the-bundle.md) |

## What a program does, so that growth breaks nothing

A release adds. A program that minds four things is not broken by
what is added.

- **It takes an answer that has members it does not know.** A command
  may answer one member more tomorrow.
- **It treats a code, a kind of event or a type it does not know as
  the general case.** A code it has not seen is still a refusal.
- **It does not lean on the order** of the members of an object, nor
  on the order of rows where it asked for none.
- **It does not read the words of a message or of a hint as data.**
  The code is promised. The words are for a person, and are made
  better.

The engine, for its part, refuses what it does not know: a member a
newer program sends to an earlier server is told with `bad_json`, and
is never half done.

## What is not promised

- **The engine's own tables**, the files it keeps beside a database,
  and the copy the analytical engine keeps. Read through the commands
  and [the views](views-and-sql.md).
- **Words for people**: a message, a hint, what the program prints in
  a terminal for a person to read.
- **Words for agents**: the door's instructions, its guide and the
  descriptions of its tools, and the skills.
- **How the server's own pages look.**
- **Go packages outside the four**: everything under `internal/`, and
  `bench`, `examples`, `skills` and `web`.
- **Speed.** The budgets are checked on every change and published
  with every release ([docs/perf](../perf/README.md)). They are no
  promise about a company's own machine.
- **What nothing written names.** Where the suites, the pages of this
  manual and the published schemas are silent, a later release may do
  otherwise.
- **What is marked as planned**, here or in a decision record.

## A database goes forward

Every release opens a database that v0.7.0 or a later release made, in
a file or, since v0.10.0, on Postgres. It brings the database to its
own layout when it opens it, in the one transaction that opens it.
Nothing is lost: every document, every version, every event and every
seal is as it was, and [the check of the log](running-it.md#checking)
passes. It is built so today, and from v1.0.0 on it is a promise.

A release takes a name for the engine from then on, and a database made
before it may hold a thing of its own under that name: a schema `Image`,
an action in the namespace `notify`, a class `DesignRecord`, a table
with the name of a system table. Such a database keeps its own, and the
engine's own of that name is left out of that database
([Schemas](schemas-and-objects.md#the-schemas-the-engine-brings),
[Telling people](telling-people.md)).

One thing of the engine's cannot be left out: a table of its own. A
database may hold a class or a table under the name of a table that a
later release added, such as `fado_usage`. It opens, and the class or
the table is there and works as it did. Only SQL reads it under a
second name, `fado_usage$`, because the engine's table has the first
([Views and SQL](views-and-sql.md#a-name-that-begins-fado_)). From
then on no new class and no new table is named `fado_` and a word: that
beginning is the engine's, and every table the engine adds has it.

The layout has a number, which the engine's messages call the schema.
Today it is 18, and a database is brought up from 13 on, the layout of
v0.7.0.

<!-- the numbers of the layout -->
| | Number |
|---|---|
| The layout this engine writes | 18 |
| The earliest layout it brings up, the one of v0.7.0 | 13 |

**There is no way back.** Once a later release has opened a database,
an earlier one refuses it:

```
the database was created by a newer engine (schema 19, this one reads 18) [not_supported]
```

So make a backup before a newer release opens a database, and keep
with it the release that made it:
[A backup, and putting it back](running-it.md#a-backup-and-putting-it-back).

A file of a release before v0.7.0 is refused too. No release brings it
forward:

```
the database was created by an earlier pre-release engine (schema 12, this one reads 18) [not_supported]; a database is brought to this schema from schema 13 on, the one of v0.7.0; an earlier file is recreated
```

From v1.0.0 on, two things more:

- **A release that only mends never changes the layout.** So 1.0.1 can
  always be put back to 1.0.0.
- **A release that adds may change it**, and then says so at the top of
  its entry in the changelog.

## The numbers

<!-- the numbers -->
| What | Today | Through 1.x |
|---|---|---|
| A release | 0.MINOR.PATCH, a pre-release | 1.MINOR.PATCH: a release that raises the middle number adds; one that raises the last number mends and adds nothing |
| The addresses | `/v1` | stay `/v1` |
| The bytecode's format | 4 | stays 4, and `fadodb-vm` stays 4.y |
| The package's format | 1 | rises whenever a package gains a member; every 1.x takes every format from 1 up to its own, and refuses a later one by its number |
| The layout of a database | 18 | the engine's own: it rises with a release that adds |

## Three exceptions

Each is told in the changelog, under a heading of its own.

- **A fault.** Where the engine does other than what is written down
  for it, the engine is mended, even when a program has come to lean
  on the fault.
- **A hole.** A change that closes a hole in security may break the
  rule. The release that carries it says what changed, and for whom.
- **What is not ours.** A system, a version of Postgres or a version of
  the agents' protocol that its own maker no longer keeps may be
  dropped in a release that adds, said one such release ahead.

## Taking something away

It happens in 2.0 and nowhere else.

- What is to go is marked first, in a release of 1.x at least six
  months before 2.0: on its page of this manual and in the changelog.
- Only the newest release of 1.x is mended. Moving up inside 1.x is
  safe by the rule, so that is how a mend is got.
- After 2.0 the last 1.x is mended for holes in security for twelve
  months.

## A part marked "may still change"

1.0 may carry a part that is built and not yet promised: a command, a
member, a function. Such a part is named in the decision record, under
"Marked", and the list of what the engine has says `marked` before it.
It may change in a release that adds, and it loses its mark by a
record.

Nothing is marked today.

## The kept lists

The promise is held by a test, not by care alone.

- **[api/promise.txt](../../api/promise.txt) is what the engine has**
  of each thing above, one line for each part. It is written from the
  engine's own tables. A change that adds a member shows a line added
  there; one that takes a member away shows a line gone.
- **A release that adds keeps a copy**, under `api/kept`, by its name.
  A kept list is written once.
- **Every later engine is held to every kept list.** A line of a kept
  list that is gone or differs fails the checks of the change that
  made it so. A line more is free.
- **A difference that is meant is named**, with the decision record
  that made it, in `api/kept/differences.json`. From 1.0 on that is one
  of the three exceptions, and nothing else.

To read what a release added, lay its kept list beside the one before:

```
diff api/kept/v1.0.0.txt api/kept/v1.1.0.txt
```

[The api folder's own page](../../api/README.md) says what a line looks
like.

## Not here yet

- **The promise itself.** It begins at v1.0.0.
- **A kept list.** The first is kept at v0.12.0.
- **The mark on the page of a part.** Nothing is marked; when a part
  is, [The commands](commands.md) and `api/openapi.json` will say so
  beside it.
- **A way back** for a database a later release has opened, other than
  the backup.
- **A way to bring a file of a release before v0.7.0 forward.**
