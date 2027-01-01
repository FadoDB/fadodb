# ADR-0150: What 1.0 promises, and how a change is made after it

- Status: Accepted (the owner, 2027-01-01: "yes it's ok on all 9", of the nine choices this record made). It is a rule for every release from v1.0.0 on, and it builds one thing, built on 2027-01-01: the kept list of item 9 and the test that holds the engine to it (no list is kept yet; the first is kept at v0.12.0); carries out the promise that ADR-0003, ADR-0011 and ADR-0029 name for 1.0; amends ADR-0055 (item 12: what it says of `/v1` holds for the whole list of item 2) and ADR-0103 (its line "Before 1.0 no file has to be carried over, so this is a courtesy, not a promise", under Consequences: from v1.0.0 a database of v0.7.0 on is carried over as a promise, item 5)
- Date: 2027-01-01

## Context

Every release so far is a pre-release: with a record, any of them may
change anything. Several records say that this ends at 1.0, each for
its own part:

- the bytecode "is a public contract from release 0.4 onward, with its
  own version number and a compatibility promise after 1.0" (ADR-0003);
- the command set "is versioned (`/v1`) and gets a compatibility
  promise at 1.0" (ADR-0011), and "`/v1` may grow and may not change"
  (ADR-0055, item 12);
- the event and the call an action receives are public contracts "from
  the release that ships them" (ADR-0026, ADR-0045);
- the browser VM gets "the same compatibility promise as the bytecode
  at 1.0" (ADR-0029).

No record says what the promise is for the whole, what is outside it,
or how anything is changed once it holds.

The plan for 1.0 names four contracts: the class format, the bytecode,
the database's layout and the command set. On 2026-12-19 the owner
added five: the codes of refusals, the shape of an event, an app's
package, the definitions of actions and inlets, and the tools an agent
sees at the door.

### What stands, read on main at f024b33

| Thing | Where it is written down | What holds it to the engine today |
|---|---|---|
| A definition: of a class, a table, a schema, an app, words, an action, an inlet | the manual's chapters; `api/action.schema.json` for an action | the suites `binding`, `statechart`, `rules`, `access` and `syntax`; the manual's examples, played by tests |
| The formula language and its 117 functions | the suite `formula`; the page of functions, written from the catalog | every case on the Go VM, the three dialects of SQL and the browser VM |
| The commands | the page of commands and `api/openapi.json`, both written from the engine's table | a test fails when either is not what the engine has; another holds the OpenAPI to a door |
| The codes of refusals | the page of refusals, written from the engine's constants | the same test |
| An event, and the call an action receives | `api/event.schema.json`, `api/call.schema.json` | `TestAPISchemas` |
| The stream of changes | its chapter (ADR-0058) | its tests |
| The views for SQL | its chapter (ADR-0038) | its tests |
| The database's layout | nowhere for a reader: the number 18 is the engine's own. A database from layout 13 on, the one of v0.7.0, is brought up when it is opened | three tests, each on a new database rolled back by hand. None opens a file a released program wrote |
| The bytecode, format 4, and the bundle | ADR-0003, ADR-0070; the browser VM is `fadodb-vm` 4.1.1 on npm | the suite, run on the browser VM |
| An app's package, format 1 | the chapter on apps (ADR-0108, still Proposed) | its tests |
| The door for agents | its chapter (ADR-0064): every command but five is a tool, and five tools are no command | its tests |
| The Go packages `fado`, `fado/httpdoor`, `fado/notify`, `fado/outbound` | their Go documentation; the chapter "The calls" is planned | the compiler, and nothing that remembers a release |
| The library of C, ten functions in `fadodb.h` | its chapter (ADR-0101, ADR-0102, both still Proposed) | its tests |
| The program: its commands in a terminal, and the settings it reads | two chapters (ADR-0059) | the manual's examples, played by tests |

Two things are missing beside the promise itself. Nothing remembers
what a release had, so a member taken away by mistake is found only
when somebody's program stops. And 40 records are still Proposed, of
which about 30 are built and decide parts of the list above.

## Decision

1. **One rule for the whole list.** From v1.0.0 on, in every release
   whose first number is 1, each thing item 2 lists may gain, and loses
   nothing: nothing of it is taken away, renamed or given another
   meaning. ADR-0055 says this of `/v1`; this record says it of the
   whole list.

2. **The list: what 1.0 promises.**

   | Thing | What is promised |
   |---|---|
   | A definition: of a class, a table, a schema, an app, words, an action, an inlet | A definition v1.0.0 takes, every 1.x takes, and it means the same: the same values worked out, the same moves allowed and refused, the same actions started. A definition a database holds is never refused when the database is opened. A name a definition of 1.0 may give to a variable, a state, a transition, a column or a group is not reserved later. A limit the engine sets may rise and does not fall |
   | The formula language and its functions | Every case of the suites answers what it answers. A function keeps its name, its arguments and the type it answers. Functions are added |
   | A command | Its name, its members and what each means, whether it reads, writes or destroys, its address `POST /v1/<command>`, and the members of its answer. The other addresses under `/v1`: the files, the bundle, an inlet, the health and the counts. Commands are added, and members that a caller may leave out |
   | A refusal | Its code and what the code means, and the place it names. A case written in a suite keeps its code. Codes are added |
   | An event | Its kinds and its members, as a command answers them, as the stream says them and as an action receives them; the call an action receives, its headers and its signature. Kinds and members are added |
   | The stream of changes | How it is asked, what it says and where it goes on after a break |
   | The views for SQL | The name of each view of a class and of a table, its columns, and how a value looks in SQL. Columns are added |
   | The database | See item 5. What is promised is that a later program opens it and loses nothing, not the tables the engine keeps in it |
   | The bytecode and the bundle | The format stays 4 through 1.x. A page names the VM by that number (`fadodb-vm@4`), and a VM reads the bundle of every server that is not newer than itself |
   | An app's package | A package an engine of 1.x made, every later 1.x takes. A package goes forward and not back: an earlier engine may refuse one a later engine made, and says why |
   | The door for agents | Every command but the five the door withholds is a tool of the same name with the same members. The five are `subscribe`, `create_key`, `create_invitation`, `open_sandbox` and `set_secret`. The five tools that are no command keep their names and members: `guide`, `put_file`, `get_file`, `show_document`, `show_flow` |
   | The Go packages `fado`, `fado/httpdoor`, `fado/notify`, `fado/outbound` | Every exported name keeps its form and its meaning, as Go asks of a module at version 1 |
   | The library of C | The functions of `fadodb.h`, what each takes and answers, and who frees what |
   | The program | The names of its commands and their flags, and the members of the settings it reads |
   | The packages for other languages | The calls that the manual names for `fadodb` on PyPI and `fadodb-vm` on npm |

3. **What a program that leans on FadoDB does, so that growth breaks
   nothing.**
   - It takes an answer that has members it does not know.
   - It treats a code, a kind of event or a type it does not know as
     the general case: a code it has not seen is still a refusal.
   - It does not lean on the order of the members of an object, nor on
     the order of rows where it asked for none.
   - It does not read the words of a message or of a hint as data.

   The engine, for its part, refuses what it does not know (ADR-0055,
   item 5): a new member sent to an earlier server is told, not half
   done.

4. **Not promised.**
   - **The engine's own tables**, the files it keeps beside a
     database, and the copy the analytical engine keeps. A program
     reads through the commands and the views.
   - **Words for people**: a message, a hint, what the program prints
     in a terminal for a person to read. The code is promised, and the
     words are made better.
   - **Words for agents**: the door's instructions, its guide, the
     descriptions of its tools, and `skills/`.
   - **How the server's own pages look.** That they are there is part
     of the program; their look is not.
   - **Go packages outside the four**: everything under `internal/`,
     and `bench`, `examples`, `skills` and `web`.
   - **Speed.** The budgets stay gates of every pull request and are
     published with every release (ADR-0012). A budget changes only by
     a record. It is not a promise about a company's own machine.
   - **What no specification names.** Where the suites, the written
     pages and the published schemas are silent, the engine may do
     otherwise in a later release.
   - **What a record still Proposed decides**, and what the documents
     mark as planned.

5. **A database goes forward.** Every release of 1.x opens a database
   written by any release from v0.7.0 on, in a file or, from v0.10.0
   on, on Postgres. It brings the database to its own layout when it
   opens it, in one transaction, and loses nothing: every document,
   every version, every event and every seal is as it was, and the
   check of the log passes.
   - **There is no way back.** An earlier program refuses a database a
     later one has brought up. Whoever may want to go back keeps a
     copy, as today.
   - **A release that only mends never changes the layout.** So 1.0.1
     can always be put back to 1.0.0. The layout changes with a release
     that adds, 1.1 or 1.2, and that release says so at the top of its
     entry in the changelog.

6. **The numbers.**
   - **A release is 1.MINOR.PATCH.** A release that raises the middle
     number adds. One that raises the last number mends and adds
     nothing.
   - **`/v1`** stays through 1.x.
   - **The bytecode's format** stays 4 through 1.x, and `fadodb-vm`
     stays 4.y.
   - **The package's format** is 1. It rises whenever a package gains
     a member, since an engine refuses a member it does not know.
     Every 1.x takes every format from 1 up to its own, and refuses a
     later one by its number.
   - **The layout's number** is the engine's own and rises as item 5
     says.

7. **Three exceptions, each told in the changelog under a heading of
   its own.**
   - **A fault.** Where the engine does other than its specification
     says, the engine is mended, even when a program has come to lean
     on the fault. Where the specification itself is wrong, a record
     says so first.
   - **A hole.** A change needed to close a hole in security may break
     the rule. The release that carries it says what changed and for
     whom.
   - **What is not ours.** A system, a version of Postgres or a version
     of the agents' protocol that its own maker no longer keeps may be
     dropped in a release that adds, said one such release ahead.

8. **Taking away happens in 2.0 and nowhere else.**
   - What is to go is marked first, in a release of 1.x at least six
     months before 2.0: on its page of the manual and in the changelog,
     and the check of a definition notes it where a definition uses it.
   - Only the newest release of 1.x is mended. Moving up inside 1.x is
     safe by this record, so that is how a mend is got.
   - After 2.0 the last 1.x is mended for holes in security for twelve
     months.
   - What 2.0 is, is a record of its own.

9. **How the promise is held: the kept list.** The repository keeps, as
   files written from the engine's own tables, what the engine has of
   each thing in item 2:
   - every command with its members, its mark and the members of its
     answer;
   - every code of a refusal;
   - every function with its arguments and the type it answers;
   - every kind of event with its members, and the published schemas;
   - the columns of the views;
   - every exported name of the four Go packages with its form;
   - `fadodb.h`;
   - the program's commands with their flags, and the members of its
     settings.

   A test fails when something on the kept list is gone or differs.
   An addition is written onto the list in the pull request that makes
   it, so a reviewer reads there what the promise gained. Two more
   things are kept the same way:
   - **the suites**: a case is added freely; a case changed or taken
     out fails, until a record is named beside it;
   - **the databases of the releases**: the test that opens a database
     of every release from v0.7.0 on gains the database of each new
     release.

   The list is built in Phase 12 and first written from v0.12.0, so
   that whatever changes between v0.12.0 and v1.0.0 shows. From
   v1.0.0 on it is the promise, and the test is one of the gates.

10. **A part may be marked "may still change".** 1.0 may carry a part
    that is built and not yet promised: a command, a member, a member
    of a definition, a function.
    - Every such part is named in this record, under "Marked", by the
      time v1.0.0 is tagged. What is not named there is promised.
    - The page of commands and the OpenAPI document say the mark beside
      the part, and the kept list keeps it.
    - A marked part may change in a release that adds, told in the
      changelog. It loses its mark by a record, and never gets it back.
    - Which parts are marked is decided when the Proposed records are
      read, one group at a time. The list should be short.

11. **A Proposed record promises nothing.** When v1.0.0 is tagged, no
    record that decides something the release has is Proposed: each is
    Accepted, amended or Withdrawn. A record of what is not built may
    stay Proposed: it is a plan, and 1.0 promises nothing of it.

12. **A change after 1.0.**

    | The change | What it needs |
    |---|---|
    | It adds to a thing of item 2 | a record, as today; the kept list in the same pull request; the changelog |
    | It mends a fault | the changelog; and the heading of item 7 when a program may have leaned on the fault |
    | It takes away, renames or changes a meaning | item 8: marked in 1.x, done in 2.0 |

## Built

The list and its test were built on 2027-01-01, with this record. What
building them decided:

1. **The list is one file, one line for each part**:
   `api/promise.txt`. `make docs` writes it from the engine's own
   tables, and the test that holds the other written pages holds it. A
   line is a key and, after a colon, its form:
   `command transition takes class: text, needed`. It holds no words
   for people or for agents, so a description is made better without a
   line changing.

2. **A kept list is a copy of that file**, `api/kept/<release>.txt`,
   written by `make keep VERSION=<release>` in the pull request that
   makes the release, so that the tag holds its own list. The command
   refuses a name that is no release, and a list that is kept already.
   No list is kept yet: the first is kept at v0.12.0.

3. **The engine is held to every kept list.** A line of one that is
   gone or differs fails; a line more does not. The test is proved on
   small lists made for it: an entry gone, a member gone, a type
   changed, a mark changed, a case changed, an addition.

4. **A difference that is meant is named** in
   `api/kept/differences.json`: the kept list, the line of it or the
   beginning of several lines ending in a star, the record, and why.
   A difference that names nothing fails, so the file holds what is so
   and no more.

5. **Where each part is read from.**

   | Part | Read from |
   |---|---|
   | The numbers: `/v1`, the bytecode's format, the package's format, the earliest layout brought up | the engine's constants. The layout's own number is not on the list: it rises |
   | A command: its mark, its members, the members of its answer | the table of the commands |
   | The other addresses under `/v1` | the description of the commands for other languages, which a test holds to a door |
   | The codes of refusals | the engine's constants, as the chapter of refusals reads them |
   | A function: its arguments, its kind, the type it answers | the catalogue. A function that is not built yet is a plan, and is not listed |
   | An event: its kinds and its members | the store's list of kinds, and the members of the value a command answers |
   | The published schemas | the three files, value by value, without their words |
   | The engine's own columns of the views | a database that holds two classes with nothing in common: what the views of both have is the engine's. The system tables, from their definitions |
   | The door: its tools, the members of the five that are no command, the commands it withholds, the versions of the protocol | the door itself, asked for its list as an agent's program asks, and its own account of what it withholds |
   | The Go packages | the Go type checker, over the source of the four packages and what the compiler wrote down of the ones they import. A type of the engine's own that an exported form names is listed under its own package, with its exported fields and methods |
   | The library of C | the declarations of `cabi/fadodb.h`, without its comments |
   | The program's commands and flags | the program itself: each command is asked for its help, and the flags it declared on the way are read |
   | The names a settings file may hold | the program's own lists of them |
   | The suites | each case by its name, or its formula, and a digest of all it says; and each part of what a file sets up for its cases |

6. **The program had no table of its flags.** They are read from the
   program as it runs. The commands are the ones its help names, and
   the ones a command's own help names, as `fadodb user invite`.

7. **Not on the list**, and held otherwise:
   - the members of a definition, which the suites and the manual's
     examples hold;
   - how a value of each type looks in SQL, which the test of the
     chapter on views holds;
   - the form of the stream of changes, which its tests hold;
   - the calls of the packages on PyPI and npm;
   - the settings of the agent runner.

8. **The mark of item 10** is a line `marked` and the part. Nothing is
   marked. A kept list does not hold the engine to a part it marked,
   and a part a kept list promised gets no mark later unless the
   difference is named. The mark beside a part on the page of commands
   and in the OpenAPI document is built when the first part is marked.

9. **The test runs the `go` command**, to ask where the compiler wrote
   down the packages the four import. No test of the core did before.

10. **Tried on what v0.11.0 had.** The same generator wrote the list in
    a worktree of the tag v0.11.0; that list is not kept in the
    repository. Used as a kept list against this engine, the test
    named 45 lines and no other: the commands `create_password_link`
    and `clear_second_step` with their members and their places at the
    door, twelve calls of the Go package and three of its types with
    their fields, one field of a session, and the program's command
    `fadodb user password` with its flags. They are what went with
    passwords and the six-digit second step (ADR-0088, step 4). The
    engine has 16 lines that v0.11.0 had not, which is free.

The manual's chapter "Versions" is written from this record.

## Marked

Nothing yet. It is filled as the Proposed records are read (item 10).

## The choices in it

The four contracts are the plan's, and the five more are the owner's
of 2026-12-19. These nine were the writer's, and each could have gone
the other way. The owner agreed to all nine on 2027-01-01: "yes it's
ok on all 9".

1. **One rule for everything listed** (item 1). The other way is a
   rule for each thing, some looser than others.
2. **Seven things more than the nine** (item 2): the formula language
   and its functions, the stream of changes, the views for SQL, the Go
   packages, the library of C, the program with its settings, and the
   packages for Python and for the browser. Go asks it of a module at
   version 1 in any case. The others are what a company's own programs
   and reports lean on.
3. **What is left outside** (item 4), above all the engine's own
   tables, the words of a message, and speed. The other way for the
   tables: promise them too, and never be able to change how the
   engine keeps anything.
4. **The three exceptions** (item 7). The other way is none, and then
   a fault that somebody leans on stays for good.
5. **No way back, and a release that only mends never changes the
   layout** (item 5). The other way is a program that can bring a
   database down again, which would have to be written and tested for
   every step.
6. **The bytecode stays format 4 through 1.x** (item 6). The other
   way: the format may rise in a release that adds, and every page
   that names the VM by its format must then be changed.
7. **Six months' notice, the newest 1.x only, twelve months after
   2.0** (item 8). The three numbers are the writer's.
8. **The kept list and its test, first written from v0.12.0** (item
   9). The other way is the promise in words alone, held by care.
9. **The mark "may still change"** (item 10). The other way: all that
   is built at the tag is promised, and a young part is either taken
   as it is or taken out before 1.0.

## Consequences

- A company can move from any 1.x to any later 1.x without reading
  more than the changelog's two headings: what the layout did, and
  what changed under item 7.
- Every part built in the weeks before the tag is either promised for
  good or marked. That choice has to be made for each of the 40
  Proposed records before v1.0.0.
- A wrong name or a clumsy member that is in 1.0 stays through 1.x. A
  better one is added beside it, and the old one leaves in 2.0.
- The engine's own tables stay free to change. A report that reads
  them, and not the views, may stop at any release.
- A pull request that takes a member away by mistake fails its checks.
  One that adds shows the addition in the kept list.
- The bytecode cannot be laid out anew before 2.0. What a formula
  gains in 1.x has to fit format 4.

## What this record leaves out

- **Which of the Proposed records are accepted**, and which parts are
  marked: the reading of those records.
- **What 2.0 is**, and when.
- **The two budgets that do not hold today**: each is mended, or
  changed by a record of its own.
- **The manual's chapters "Versions" and "The calls"**, which are
  written from this record once it is accepted.

## Alternatives

- **Promise the four contracts and no more.** It is what the plan
  says. A company's Go program, its reports over the views and its
  scripts around the program would then be outside the promise, and
  those are what break first.
- **Promise everything a release does.** Nothing could be mended where
  somebody leaned on a fault, and the engine's own tables could never
  change.
- **A version number for each thing**, moved on its own: `/v2` for the
  commands while the classes stay. More exact, and more than a company
  should have to follow. The numbers that exist stay, and through 1.x
  they do not move.
- **No kept list.** The pages written from the engine's tables already
  show a change in a pull request's lines. They show it as one change
  among many, and nothing fails.

## Performance

Nothing changes in the engine. The test of the kept list belongs with
the tests of the written pages. It reads files and the engine's own
tables, opens one small database for the columns of the views, and
runs `go list` for the Go packages: under a second on the machine it
was built on, once the packages are compiled.
