# ADR-0152: A name that begins fado_ is the engine's, and a view under one is read by a second name

- Status: Accepted (the owner, 2027-01-02: "mend it"); built on 2027-01-02. Carries out ADR-0150 (item 2: a definition a database holds is never refused when the database is opened; item 5: every release opens a database that v0.7.0 or a later release made). Amends ADR-0014 (a view of a class whose name begins `fado_` is made under a second name; a new class is not named so, nor `fado`), ADR-0037 (the view of a table, the same; a new table is not named so) and ADR-0038 (the read-only SQL endpoint reads such a view under its second name)
- Date: 2027-01-02

## Context

The engine keeps what it knows in tables of its own, beside the tables
of the classes. Each release adds some. Read on main at 2810d49: the
engine makes 59 tables, 18 of them under plain names it had from the
start (`events`, `outbox`, `classes`, `metadata` and the like) and 41
named `fado_` and a word. 28 of those were added since v0.7.0, the
first release whose databases are brought up.

A class is read in SQL through a view of its own name, and so is a
table. A view and a table cannot share a name. So a database that
held a class or a table under a name the engine later took for a table
could not be opened by the later engine:

```
create the engine tables: SQL logic error: views may not be indexed (1) [storage]
```

Where the engine's table has no index, nothing was said at all: the
table was never made, and the engine read and wrote the class's view
in its place. A class named `fado_images` did that to the pictures.

The test that opens the databases of every release found it on
2027-01-01, with a class `fado_usage` and a table `fado_told` that
v0.10.0 wrote. Two other kinds found that day, an action in the
namespace `notify` and a schema `Image`, were mended by leaving the
engine's own thing out of that database (ADR-0113, ADR-0118, "A
database that had the name"). A table of the engine's cannot be left
out.

The owner was asked on 2027-01-02, with two ways: mend it, or refuse
such a database in plain words as the one exception to ADR-0150. The
first, as it was put to him:

> Mend it. The database opens, and the company's class or table works
> in every command. Only SQL has to read it under a second name, since
> the engine's table holds the first. And from 1.0 on the engine keeps
> every name beginning with `fado_` for itself, so a later release can
> never collide again.

His answer: "mend it".

## Decision

1. **A name that begins `fado_` is the engine's**, whatever the case
   of its letters. A new class and a new table under such a name are
   refused with `reserved_name`: "a name that begins fado_ is the
   engine's". It takes the place of the five names that were listed by
   hand.

2. **Every table and every index the engine adds is named `fado_` and
   a word.** The 18 tables and 7 indexes it had before are a closed
   list, and a test fails when the engine makes one under any other
   name. So a table of a later release meets no class and no table
   that a database of 1.0 may hold.

3. **A database that holds a class or a table under such a name keeps
   it.** The definition is the database's, as it was. Every command
   answers for it as for any class or table: its documents, their
   versions and events, its rows, a lookup, a filter, a list, its
   history. The database defines its next version as it defines any.

4. **What SQL reads of it has a second name: its own, with `$` after
   it.** The class `fado_usage` is read as `fado_usage$`, its versions
   as `fado_usage_history$`, the lines of its list `counts` as
   `fado_usage_counts$`. It holds for every view whose name begins
   `fado_`: of a class, of a list of a class, of a table.
   - **The second name depends on the first alone.** It is the same at
     every opening and under every later engine.
   - **It meets no other name.** No name a definition gives holds `$`,
     and no name of the engine's does.
   - **It is given always**, and not only where the engine has a table
     of the first name today. A view moved once stays where it is,
     whatever a later release adds.

5. **A view is moved when the database is opened**, before the engine's
   own tables are made, in the transaction that opens it. It is made
   again as it was made, word for word, under the second name, so it
   shows what it showed. A database that holds no such view is not
   written to, and a view is moved once.

6. **The engine's own table is made, and works.** In a database whose
   class was named `fado_images`, the server measures a picture.

7. **The read-only SQL endpoint reads the second name and refuses the
   first.** The first is a table of the engine's, or nothing. A
   statement that is refused, or wrong, in a database that has second
   names is told them: `fado_usage is read as "fado_usage$"`. The
   manual's chapter on views says the rule.

8. **The copy of the analytical engine keeps each class under its own
   name**, as before. It holds none of the engine's tables of the
   store.

9. **The layout of a database does not change.** Its number stays 18:
   no table, no column, and nothing kept to remember a second name,
   since the first name says it.

## What was looked at beside `fado_`

Each beginning and each name the engine uses in SQL, and whether a
name of a class or a table can meet it. Tried on main with this
record built, in a file and on Postgres 17.

| The engine's | Can a name of a database meet it | What the engine does |
|---|---|---|
| `fado_` and a word: its tables and indexes since the rule | a class or a table named so; a list of a class named `fado` | new: refused with `reserved_name`. Held from before: kept, and read in SQL by the second name |
| its 18 old tables: `events`, `event_docs`, `classes`, `class_versions`, `schemas`, `outbox`, `blobs`, `tables_registry`, `schema_version`, `metadata`, `actions`, `action_versions`, `inlets`, `inlet_versions`, `words`, `words_versions`, `apps`, `definitions` | a class or a table of that name; a list whose view has it, as `docs` of a class `Event` | refused when defined: `reserved_name` by the model's list, or `duplicate` by the store's look at the names ("the name Event_docs is taken by another table or view"). All 18 are older than v0.7.0, so no database that is brought up holds one |
| its 7 old indexes: `events_class_doc`, `outbox_due` and the like | a class or a table of that name | refused when defined, with `duplicate` |
| `doc_`: the tables of a class and their indexes | a class or a table may not begin so. A list of a class named `Doc` has a view that begins so | a view that meets a table is refused when the second of the two is defined, with `duplicate` |
| `tbl_`: the rows of a table and their indexes | a table may not begin so; a class may. A list of a class named `Tbl` has a view that begins so | the same |
| the views of a class: its name, and with `_history`, `_events`, `_actions`, `_states`, a list's name, and that with `_history` | a class or a table named as one of them, as `Invoice_history` beside `Invoice` | refused when the second of the two is defined, with `duplicate` |
| on Postgres, the names Postgres gives by itself to the key and the counter of a table: `events_pkey`, `events_rowid_seq` | a class or a table of exactly that name | Postgres refuses it, and the engine answers `storage` with Postgres's words. Not mended here. Those of a `fado_` table begin `fado_` |

So nothing beside `fado_` is taken from a designer, and nothing
beside `fado_` keeps a database from opening: the other meetings are
between two things that are there at the same moment, and the second
is refused when it is defined.

## Settled while building, each the owner's to strike

1. **`$`, after the name.** The other ways: a word before it
   (`own_fado_usage`) or after it (`fado_usage_own`), each of which a
   class could be named.
2. **Always, for the whole beginning** (item 4). The other way: only a
   view that meets a table of this engine moves. Then a later release
   that adds a table moves one more view, and a report that read it
   stops on that day.
3. **A new class named `fado` is refused too**, with the same code.
   Each of its views but the first would begin `fado_`: `Fado_history`,
   `Fado_events`. A class the database holds under that name is kept,
   and those views have second names. A table named `fado` has one
   view, under its own name, and is taken. The name can be given back
   in any later release.
4. **The refusal of a statement says the second names** (item 7),
   where a database has any. The other ways: a member of `get_class`,
   or a line of the check of a database. Both would be new members of
   an answer.
5. **A view under the beginning that the engine did not write stops
   the opening**, with `storage` and the name of the view. The engine
   does not remove what it did not make.
6. **`doc_` and `tbl_` stay as they are.** A class may still be named
   `Doc`, and its lists' views begin `doc_`. Nothing new is refused.
7. **The copy keeps its names** (item 8). A class a database holds
   under the name of one of the copy's own two tables,
   `fado_copy_marks` or `fado_copy_gone`, is not looked at here.

## Consequences

- A database of v0.7.0 to v0.11.0 that holds a class or a table named
  as a table the engine added opens, and loses nothing.
- In such a database a report that read `fado_usage` reads
  `fado_usage$` from the first opening on. It is told so by the
  refusal. This is the one thing that changes for it.
- A database that holds a class or a table under a `fado_` name the
  engine does not use gets second names too, once, now.
- Nobody names a class or a table `fado_…` from here on, nor a class
  `fado`.
- The engine may add a table in any release without asking what the
  databases hold.
- The engine's own statements read a class by the name its view has
  and not by the name of the class. A statement written for the store
  says so.

## What this record leaves out

- **The names Postgres gives by itself** (the last row of the table
  above): a new class under one is refused with `storage`, not with a
  code of its own.
- **A class or a table under the name of a table of the copy's own.**
- **The next version of a class a database holds under the name of a
  system table** (ADR-0092, item 7): the database keeps the class, and
  a new version of it is refused. Seen while building, not changed.

## Alternatives

- **Refuse such a database in plain words**, as the one exception to
  ADR-0150. It is a small build. A class that holds documents has no
  way to another name under the release that made it.
- **The engine's table takes another name in that database.** Every
  statement of the engine over its own tables would ask which name
  holds there.
- **Only the view that meets a table steps aside, and the name is
  kept in the database.** It needs something kept, and the second name
  would then depend on the release that opened the database first.

## Performance

Opening a database asks one statement more: which views stand under
the beginning. On Postgres it is asked only when the engine's own
tables are made or made anew. Nothing on the path of a commit or of a
read changes: the name a class is read under is worked out once, when
the class is loaded. The benchmarks of a commit and of a read allocate
what they did.
