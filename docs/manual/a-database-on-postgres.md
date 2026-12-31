# A database on Postgres

This chapter is for the administrator who keeps a FadoDB database on a
Postgres server instead of in a file. It says how such a database is
made, served and checked, what Postgres has to offer for it, and what
differs from a database in a file. Everything else in this manual
holds for both.

A test plays the story of this chapter on each push, against a real
Postgres: the database is made, served, asked in SQL and checked, as
below. The tables of the chapter are not played, and say so where a
thing was not tried.

## What it is

A FadoDB database on Postgres is **one schema of a Postgres database**.
The engine keeps there what it keeps in a file: its own tables, a table
for each class and its history, the views, the log of events with its
seal. The schema refuses to change, to remove or to empty the entries of
its logs, whoever asks: `the log is only added to`
([checking](running-it.md#checking)).

Its address says where it is:

```
postgres://acme_app@db.acme.example:5432/acme?schema=orders
```

| Part | Here | What it is |
|---|---|---|
| the user | `acme_app` | the user of Postgres the engine works as |
| the host and its port | `db.acme.example:5432` | the Postgres server |
| the database | `acme` | the Postgres database |
| `schema` | `orders` | the schema the FadoDB database is; without it, `fadodb` |

Two FadoDB databases may live in one Postgres database, each in a
schema of its own.

**Which program.** `fadodb` opens a database on Postgres, and so does
`libfadodb`, the library of C with the analytical engine, for a
program of another language that holds a database in its own process
([in a program of another language](other-languages.md#the-library)).
`fadodb-core`, the small program, and `libfadodb-core`, the small
library, open files only, and answer `not_supported` to an address. A
program in Go imports `github.com/FadoDB/fadodb/postgres` beside
`fado`, and opens the address as it opens a path.

## What Postgres has to offer

- **Postgres 17 or later.** FadoDB is tested on 17, 18 and 19.
- **A user that may make a schema** in the database, or a schema that
  is empty and belongs to that user. In it the engine makes tables,
  functions and an ordering of names. It needs no extension and no
  superuser.
- **A database whose text is UTF-8**, which is what Postgres makes
  unless it is told otherwise. The engine orders text by its code
  points, whatever language the database was made for.

## The password

A password may stand in the address, as
`postgres://acme_app:s3cret@db.acme.example/acme`. FadoDB shows an
address without its password wherever it prints one. But a command's
own words can be read by the other users of the machine while it runs,
so a password is better kept out of them:

- **A password file**, as Postgres's own programs read it: `~/.pgpass`,
  or the file `PGPASSFILE` names, with a line for each user:

  ```
  db.acme.example:5432:acme:acme_app:s3cret
  db.acme.example:5432:acme:acme_reader:0ther-s3cret
  ```

- **The environment**: `PGPASSWORD`, for one user.

For a server on another machine, ask for an encrypted connection in the
address: `?sslmode=verify-full`.

## Making one, serving it, checking it

Olga is the administrator at Acme. The commands are those of
[Serving a database](serving-a-database.md), with the address where the
file was:

```
fadodb init 'postgres://acme_app@db.acme.example:5432/acme?schema=orders'
fadodb user add olga --kind person --system administrators --db 'postgres://acme_app@db.acme.example:5432/acme?schema=orders'
fadodb key new olga --label laptop --db 'postgres://acme_app@db.acme.example:5432/acme?schema=orders'
fadodb serve 'postgres://acme_app@db.acme.example:5432/acme?schema=orders'
```

- **`fadodb init` makes the schema and the database in it.** A schema
  that holds a database already is refused: a database is made where
  there is none.
- **Every other command refuses an address with no database**, and
  makes nothing there: `there is no database at postgres://acme_app@…`.
- **`fadodb check`** reads the whole database and its log, as it does a
  file: `fadodb check 'postgres://acme_app@db.acme.example:5432/acme?schema=orders'`.

## The read-only SQL command needs a second user

On a file, the engine looks at every statement of the `sql` command
before it runs, and refuses all but a `SELECT` over the views. Postgres
gives a program no such look. What it has is users, each with rights of
its own. So on Postgres the `sql` command reads as **a second user, the
reader**, who may read the views and nothing else.

Olga makes the reader once, in Postgres, with no right at all:

```sql
CREATE ROLE acme_reader LOGIN PASSWORD '0ther-s3cret';
```

and names it to the server:

```
fadodb serve 'postgres://acme_app@db.acme.example:5432/acme?schema=orders' \
  --sql-reader 'postgres://acme_reader@db.acme.example:5432/acme'
```

- **The engine gives the reader its rights**: to use the schema, and to
  read each view of a class or a table, as the view is made.
- **Postgres refuses the reader everything else**: the engine's own
  tables, every write. A statement that answers no rows, such as
  `BEGIN` or `SET`, is not run.
- **A reader that may do more than read is refused when the server
  starts**: a superuser, the engine's own user or a member of it, a
  user with a right on one of the engine's tables. So is an address of
  another server or database than the engine's.
- **Without a reader** the `sql` command answers `not_supported`, and
  everything else works.

Marta, an analyst, sees four differences from a database in a file:

| | In a file | On Postgres |
|---|---|---|
| A name written without quotes | found whatever the case of its letters | read in small letters: she writes `FROM "Invoice"`, which a file takes too. Asked for `Invoice`, the command says how the view is written |
| The functions she may call | SQLite's | Postgres's |
| A yes or no | 1 or 0 | `true` or `false` |
| A parameter | `?` | `?`, or `$1` |

## The copy for the analytical engine

`fadodb` keeps a copy of the documents for the questions that read
everything; see
[A server with the analytical engine](serving-a-database.md#a-server-with-the-analytical-engine).
The copy of a file stands beside the file. A database on Postgres is
no file, so the settings name a folder on the server's own machine:

```
{
  "analytics": {
    "memory": "2GB",
    "folder": "/var/lib/fadodb/copies"
  }
}
```

Without the folder the server keeps no copy, says so when it starts,
and answers every question by the store. The copy is never the truth
and needs no backup: the engine makes it again when it is lost.

## The logs in monthly parts

A log is kept for good, unless whoever runs the server gives it a time
([How long a log is kept](every-log-at-once.md#how-long-a-log-is-kept)).
On Postgres a log that has a time is a table in parts, one for each
month, and a month that is over goes as a whole table does. Postgres then
gives the disk back at once.

```jsonc
{"logs": {"keep_months": {"reads": 24, "refusals": 24}}}
```

With these settings `fado_reads` is the whole log, and
`fado_reads_202612` has what was written in December 2026. A database
administrator who looks into the schema sees both. A statement of SQL
names the whole.

- **The first time**, the table that is there becomes the part of that
  month, with every older entry in it. Nothing is copied: a log of a
  million entries took 0.4 seconds. Those older entries go together, when
  that month does.
- **The parts are made by the engine**, the next month's ahead of time.
  There is nothing to set up, and no program to run beside it.
- **A month goes when nobody is reading the log.** The engine waits a
  third of a second for whoever is, and otherwise tries again an hour
  later. A statement or a backup that reads a log for hours puts it off,
  and the server writes a line that says so.
- **Every month costs a little when the log is read.** The newest entries
  of the logs came in 0.6 ms with 13 months, in 2 ms with 37, and in 8 ms
  with 121, which is why a time is at most 120 months.
- **An older FadoDB can't write into a log in parts.** With it nobody
  would sign in, for one. Before the first time is given, make a copy of
  the database, if you may want to go back.
- **When the time is taken off**, the log stays in parts and nothing more
  goes.

## What differs from a database in a file

| | In a file | On Postgres |
|---|---|---|
| A commit that was answered | is there after the program crashes; the last ones may be lost when the power fails (`NORMAL`) | is on disk before it is answered (`FULL`), as Postgres itself confirms a commit. A program in Go may make the database the fast way, with `Synchronous: "NORMAL"` |
| Two programs that write | take turns: the file lets one write at a time | take turns: a write waits up to five seconds for another program's, and is then refused with `storage` |
| Changes of documents, and entries of what was read, refused or used | take turns, since a file has one writer | do not wait for each other: those entries are saved on a connection of their own, the third a quiet database holds |
| Old entries of a log that has a time | are removed a few at a time, and the file does not get smaller | go a month at once, and the disk is free |
| A program that holds it alone, as a server does | by a file beside the database | by a lock in Postgres, which goes with the server's connection however the server ends |
| The files documents hold | in the database, or in a directory beside it | in the database. A directory is not there yet: it is planned, and `--blobs dir` is refused |
| The copy for the analytical engine | beside the file | in the folder the settings name |
| What the server's counts say of its size | the size of the file and of its latest commits | nothing: `fadodb_database_bytes` is 0. Postgres has its own counts |
| A backup | a copy of the file; see [Running it](running-it.md) | Postgres's work, with Postgres's tools. This manual has not played one |
| How fast | [docs/perf](../perf/README.md) | a commit takes three trips to the server. With Postgres beside the program a transition took 2.2 ms, most of it the wait for the disk, and 0.28 ms in a database made the fast way, where a file took 0.06 ms: [the measurements of each store](../perf/v0.10.0.md) |

Not planned: reading from a second Postgres server that follows the
first.
