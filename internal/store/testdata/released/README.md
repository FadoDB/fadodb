# The databases of the releases

Each database here was written by a released program, built from its
tag, and is opened by the tests of this package
(`released_test.go`): `TestTheDatabasesOfEveryRelease` and
`TestADatabaseKeepsANameALaterReleaseTook`. They are data, and never
made again: a file says what its release wrote on the day it was made.
A database is kept packed with gzip, and a test unpacks it into a
folder of its own; the file here is never opened.

## One story, by each release

| Files | What |
|---|---|
| `TAG.fado.gz` | the database in a file, as the program `fadodb-core` of the release left it (`fadodb`, for v0.7.0) |
| `TAG.answers.json.gz` | what that program answered about it: the questions, each with who asked, and the answer or the code of the refusal; the layout the release wrote, its commit, the day, and what `check` said |
| `TAG.postgres.sql.gz` | the same story on Postgres 17, by the program `fadodb` of the release, as `pg_dump --inserts` writes the schema the database is |
| `TAG.postgres.answers.json.gz` | what that program answered there |
| `story/` | the definitions the story defines |

| Release | Commit | Layout | In a file | On Postgres |
|---|---|---|---|---|
| v0.7.0 | `f8770dd` | 13 | yes | |
| v0.8.0 | `a375a38` | 16 | yes | |
| v0.9.0 | `7f935c7` | 16 | yes | |
| v0.10.0 | `acf894a` | 17 | yes | yes |
| v0.11.0 | `baf10cb` | 17 | yes | yes |

All were made on 2027-01-01, with:

```
scripts/released.sh TAG
scripts/released.sh TAG postgres
```

The story is in the script, step by step. In short: six users and their
keys, a seventh made and changed through the server, a key revoked, a
group made and removed; an app, a schema, two tables with rows written,
replaced and removed, an action that calls out, five classes, words in
Polish and a way in for messages; an invoice from its draft to its
payment, with a command sent twice under one key, a row a rule writes,
an action that fails and a receipt made through the queue; a draft with
a file; a document deleted; documents moved together; a change and a
read by a content administrator past a rule, with a reason; a document
written by an agent for a person, under a substitution; a class
defined three times, with documents that each version computed;
purchases that move by themselves when enough people approved; and
requests whose timers wait. A release plays the steps it has, so a
later one plays more: comments from v0.8.0, a sealed log from v0.10.0,
a resolved thread and the log of refusals in v0.11.0.

A database holds 21 documents, 56 versions of them, 70 to 74 events and
26 queued actions, and its program answered 155 to 167 questions.

## A name a later release took

`names/TAG.CASE.fado.gz` is a small database that holds one thing under
a name that a later release took for the engine, written by a release
that still took the definition, and `names/TAG.CASE.answers.json.gz`
what that release answered about it:

```
scripts/released.sh v0.10.0 names action-notify schema-image class-designrecord table-designrecord class-systemdocuments table-systemdocuments state-start class-fado-usage table-fado-told
scripts/released.sh v0.7.0 names class-systemapps table-systemusers app-system guard-table
scripts/released.sh v0.7.0 names class-fado-comments table-fado-passkeys
scripts/released.sh v0.10.0 names class-fado-images class-fado-usage-counts class-fado
scripts/released.sh v0.10.0 names-postgres class-fado-usage-counts table-fado-told class-fado
```

The last form writes a case on Postgres 17, as
`names/TAG.CASE.postgres.sql.gz` with its answers; the test opens
those where the store's tests run on Postgres. The first two lines
were run on 2027-01-01 and the last three on 2027-01-02.

| Case | What the database holds | Taken by |
|---|---|---|
| `action-notify` | two actions in the namespace `notify`, one under the name of one of the engine's six, and a rule that names both | ADR-0118, v0.11.0 |
| `schema-image` | a schema named `Image`, and a class with an object and a list of it | ADR-0113, v0.11.0 |
| `class-designrecord`, `table-designrecord` | a class, and a table, named `DesignRecord` | ADR-0114, v0.11.0 |
| `class-systemdocuments`, `table-systemdocuments` | a class, and a table, named `SystemDocuments` | ADR-0135, v0.11.0 |
| `class-systemapps`, `table-systemusers` | a class and a table with the name of a system table | ADR-0092, v0.8.0 |
| `app-system` | an app named `System` | ADR-0092, v0.8.0 |
| `state-start` | a state `start`, transitions `create` and `save`, who may take each, and the rights of the state `start` | ADR-0131, after v0.11.0 |
| `guard-table` | no name: a guard that looks in a table, which v0.7.0 took and later releases refuse in a new definition | v0.8.0 |
| `class-fado-usage`, `table-fado-told` | a class and a table with the name of a table of the engine's own | v0.11.0 |
| `class-fado-comments`, `table-fado-passkeys` | the same, by the first release whose databases are brought up | v0.8.0 |
| `class-fado-images` | a class with the name of the table where the engine keeps what it measured of each picture | ADR-0113, v0.11.0 |
| `class-fado-usage-counts` | a class `fado_usage` with a list `counts`: its own view and the view of the list each have the name of a table of the engine's | v0.11.0 |
| `class-fado` | a class named `Fado` with a list `usage`: the view of the list has the name of the engine's table `fado_usage` | v0.11.0 |

Every one is opened and held to what it held. In the last seven the
engine's table cannot be left out, so what SQL reads of the class or
the table has a second name, its own with `$` after it (ADR-0152).

## At a release

Once the tag is on main, make its database in a file and on Postgres
with the two commands above, add its name and its layout to
`releasedOn` and `releasedLayout` in `released_test.go`, and commit the
four files. When a record takes a name for the engine, add a case to
the script and to the test, and make its database with the last
release before the record.

To read what a release answered:

```
gunzip -c v0.7.0.answers.json.gz | less
```
