# ADR-0104: The Postgres store: one store, and Postgres under it

- Status: Accepted (the owner, 2027-01-02: "yes, the engine's answer is promised, accept all four", of the four records on the seal of the log, Postgres and the library of C, each as it reads, with the points it had put for him to strike and the unbuilt parts named as planned); built in Phase 10 and released with v0.10.0, but for the files kept in a directory, which are planned. By the same word the answer of the Go engine is the promised one where an evaluator differs: the differences of Postgres and of the analytical copy that the page of the suites lists may be closed in a release of 1.x, and the manual is to name them meanwhile; amends ADR-0035 (item 4) and, for Postgres, ADR-0038 (item 5, how the read-only SQL endpoint is guarded); amended by ADR-0139 (items 43 and 45: the log's writer has a connection and a lock of its own)
- Date: 2026-11-28

## Context

Phase 10 is the Postgres store. On 2026-11-28 the owner opened it and
set its order: "log first, then the Postgres store". The seal of the log
is on main (ADR-0103). This record is the plan of the store, and its
first step is built with it: formulas on Postgres.

ADR-0035, item 4, said the store is written "with the dialect of
ADR-0019 and the `Target`-shaped seam the benchmark used, so that
Postgres (Phase 10) is a second implementation and not a rewrite". Read
on main at 615563e:

- **The seam is there for formulas.** `formula.Dialect` spells the SQL
  of a formula for one engine, and SQLite and DuckDB each have one.
- **It is not there for the store.** `internal/store` is 36,084 lines
  in 78 files, without its tests. 45 of the files speak SQL, in about
  490 statements, and every statement is written for SQLite. `Target`
  lives in `bench/` only.

Most of the 490 statements Postgres reads as they are. What differs,
counted:

| What SQLite does | Where | On Postgres |
|---|---|---|
| A parameter is written `?` | every statement | `$1`, `$2` |
| A column takes any kind of value | 44 engine tables and the tables of every class | every column has one type |
| Every row has a number, and the log is read in its order | 43 places | a counter column of the engine's own |
| A name is compared without regard to case (`NOCASE`) | 19 places | an index on the name in small letters |
| `INSERT OR REPLACE`, `INSERT OR IGNORE` | 8 places | `ON CONFLICT` |
| Its own functions over JSON | 16 places | Postgres's own |
| A trigger keeps the history of a table's rows | 6 | the same trigger in PL/pgSQL |
| Its settings and the copier of its log | 10 places | not needed |
| The engine's functions are Go code SQLite calls | 31 functions | SQL functions, as for DuckDB |
| The read-only SQL endpoint is guarded by SQLite's authorizer | 1 place | a Postgres role that may read the views and nothing else |
| A database is one file | opening it, holding it alone, the files beside it | a schema of a Postgres database |

Measured on 2026-11-28 with the benchmark of ADR-0035, the write step
of a commit alone, 100,000 commits over 20,000 documents, on an Intel
Core Ultra 9 275HX: Postgres 17.11 in a container on the same machine,
reached over TCP, where the smallest prepared statement takes 43 µs
there and back; SQLite on the disk in the same hour, with its
checkpoints in the background, as the store runs it.

| | SQLite | Postgres, a trip for each statement | Postgres, a commit in one trip |
|---|---|---|---|
| Commits a second, one transaction each | 8,067 | 1,522 | 6,110 |
| p50 of a commit | 0.078 ms | 0.648 ms | 0.153 ms |
| p99 of a commit | 0.256 ms | 1.17 ms | 0.364 ms |
| Commits a second, 1,000 to a transaction | 35,236 | 1,786 | not measured |
| Commits a second, each on disk before it is confirmed | 381 | 482 | 528 |

The fast rows are `synchronous=NORMAL` on SQLite and
`synchronous_commit=off` on Postgres; the last row is `FULL` and `on`.
On Postgres the cost of a commit is the trips to the server, about
twelve for the twelve rows a commit writes, and a transaction of a
thousand commits does not take it away. Sent together and answered
together, the same statements take a quarter of the time.

## Decision

### His to rule

1. **On Postgres a commit is on disk before it is confirmed, unless
   the operator says otherwise.** It is Postgres's own default, and
   what Postgres is chosen for. The fast way is an option, as `FULL` is
   on SQLite. The other way is fast by default, as on SQLite: a server
   that stops suddenly then loses up to a second of commits. Ruled
   by the owner on 2026-11-28: yes.

Item 3 of ADR-0103, one writer for each database on Postgres, is his
and open too. The store below is built on it.

### Mine, for him to strike or change

2. **One store.** `internal/store` is the store on Postgres too; it is
   not written a second time. What differs is asked of a small part,
   the database under the store: the type of a column, the number of a
   row, insert-or-replace, a name without case, JSON, a trigger, how a
   write begins and how a commit is sent. SQLite answers as it does
   today, to the letter, and the benchmark gate holds it to today's
   allocations and time. In work: "The database under the store"
   below.
3. **The spelling of a parameter is changed in one place.** The module
   `postgres/` reaches Postgres through a driver of its own over pgx.
   It turns `?` and `@name` into `$1`, `$2` in the order they first
   stand, binds a name used twice once, and leaves out a named value
   the statement does not use. A statement's text is the same for both
   stores wherever the SQL is. Built here.
4. **Formulas on Postgres are the third dialect of the SQL generator**
   (ADR-0003, ADR-0019), `formula.Postgres`. Built here; the next
   section says how.
5. **Postgres 17 or later.** It is the first that maps letters to
   capitals the same on every machine without a library of the system
   (`pg_c_utf8`). The module is tested on 17, 18 and 19 on GitHub.
6. **A FadoDB database is one schema of a Postgres database.** The
   address names the database and the schema. One customer is one
   schema or one database, as the operator likes (ADR-0056). Planned.
7. **A commit goes to Postgres in one trip**, by the measurement above.
   Built: the writes of a commit and its `COMMIT` travel together
   (item 46).
8. **Every test of the store runs on both stores**, on GitHub too, and
   so do the suites of `conformance/`. Built for the store's tests
   (item 29); the list of those not passing on Postgres yet is what is
   left of it.
9. **The driver is pgx, in the module `postgres/`** (ADR-0002). The
   core module stays the standard library and SQLite, and no program
   links pgx yet.

### Formulas on Postgres

10. **The types.** A number is `float8`, and so are the days of a
    date and the seconds of a datetime, as in DuckDB. A bool is
    `boolean`. An exact value is its `bigint` mantissa; exact
    arithmetic runs in `numeric`, which no operation on 64-bit
    operands overflows, and the result is brought back to `bigint`,
    NULL where it does not fit.
11. **No statement fails where the VM gives an error code.** Postgres
    fails a statement where SQLite and DuckDB give an infinity, a NULL
    or a NaN: a float that leaves its range in either direction, a
    division by zero, a root or a logarithm of what has none, a text
    that is no number, no date or no JSON. Every such operation is
    written through a function that cannot fail. Its value is an
    infinity, a NaN or NULL, and the error column carries the code, as
    in the other dialects. `+`, `-`, `*` and `/` of numbers are
    `fado_add`, `fado_mul` and `fado_div`: the operator itself where
    the operands are far from the ends of the range, and an exact
    answer by scaling with a power of two where they are not.
12. **The functions are SQL functions of one expression** wherever
    that can be, which the planner writes into the statement that
    calls them. They are named as the other dialects name theirs,
    `fado_<name>` and `fado_<name>_err`, and `Setup` gives the
    statements that make them in the schema of the database. Two are
    PL/pgSQL, because they must catch what Postgres raises: the one
    that replaces by a pattern, and the one that reads JSON.
13. **A guard beside a risky reading is not enough.** The planner
    reads a constant as it plans, before any guard is asked, and from
    Postgres 18 on it plans a function's statement with its arguments
    as constants. Postgres 17 passed every test with JSON read behind
    a guard; 18 and 19 failed the statement. So JSON is read by a
    function that catches the failure. The tests on 18 and 19 are what
    found it.
14. **Text is ordered by its code points**, as the VM orders it,
    whatever the database was created with: a comparison and a sort
    say `COLLATE "C"`, and a table's text columns are declared so, so
    that an index serves them. The case of a letter is changed by
    `pg_c_utf8`, Unicode's simple rule, which Go follows. The suite
    runs on a database created with `en_US.utf8` too.
15. **`TEXT` of a number** is C's `%.15g`, as everywhere: Postgres's
    own printing with `extra_float_digits` at 0, set on the function.
16. **A parameter is written `@name`**, and where the statement gives
    it no type, with its type. The groups of the user are bound as an
    array of text, the states of a document's life as `jsonb`.
17. **Six optional interfaces in the generator.** A dialect implements
    one where its engine needs what the others do not: the spelling
    of arithmetic on numbers, the ordering of text, the type of a
    parameter, the type of a blank beside a value in `IF` and
    `IFERROR`, the value of the one row of `FIRST`, `LAST` and `INDEX`
    (Postgres has no `MIN` of a boolean), and what a table declares
    for a column. SQLite and DuckDB implement none.
18. **Known differences from the VM**, listed in
    `conformance/README.md`. The first three are each held by a test
    that fails when the difference goes away; the last two are let by
    where the tests compare with Go:
    - `REGEXREPLACE` runs Postgres's patterns, not RE2. The longest
      alternative wins (`a|ab` on "ab" takes "ab"); `(?P<n>…)`, `\pL`
      and `\x{41}` are refused; back references and look-ahead are
      taken; `.` matches a new line.
    - `PROPER` treats as a letter what Unicode calls alphabetic, which
      is more than Go's letters: "Ⅳa" stays "Ⅳa", and is "ⅣA" in the
      VM.
    - `JSONVALUE` refuses JSON that writes the character of number
      zero, which no text of Postgres holds, and a number with an
      exponent past what `numeric` holds.
    - A product or a quotient that lies within one part in 2^53 above
      the half of the smallest number is zero, and the smallest number
      in the VM.
    - `LN`, `LOG` and `^` of a number smaller than 2.2e-308: Go's
      logarithm is wrong there (`math.Log(5e-324)` gives -709.09 for
      -744.44), and Postgres is right.
19. **A fault of the VM, found on the way.** `ROUND` of an exact
    value that drops 19 digits, as a value of 18 places rounded to
    tens: 6.3 gave 0 in the VM, in the browser VM and on SQLite, and
    10 on Postgres and on DuckDB. 10 is right. It was on main since
    exact numbers were built. Corrected in the pull request after this
    step, with its cases in `conformance/formula/decimal.json`.

What holds it: the 1,691 evaluation cases of `conformance/formula`, on
Postgres 17, 18 and 19 on GitHub; 2,000 generated formulas on each, and
campaigns of 100,000 by hand; 126,046 pairs of numbers through `+`,
`-`, `*` and `/` against Go, bit for bit; 22,209 through the power and
the exponent; 38,950 formulas over hostile texts and numbers. In none
did a statement fail.

### The database under the store

Built with the third step. Of the store's own 490 tests, 466 pass on
Postgres, none is left that does not, 14 are of what only SQLite has,
and 10 run only when asked for. The store on Postgres is not finished
all the same, and a Postgres address is refused outside those tests
(item 30).

20. **`backend` in `internal/store` says which database is under a
    store**, read from the address: `postgres://` or `postgresql://`
    is Postgres, anything else the path of an SQLite file. Every
    difference between the two is one of its methods, and a test
    holds SQLite to what the store always wrote.
21. **What the schema holds is listed by the engine**, in
    `fado_objects`. Every statement of the store that makes or removes
    a table, an index, a view or a trigger goes through one function,
    which on Postgres writes the list too, in the same transaction.
    SQLite keeps such a list itself, and the store asks it whether a
    thing is as it should be by comparing statements; Postgres gives a
    statement back in other words than it was given.
22. **The tables the store reads in the order their rows were written
    have a counter column, `rowid`**, on Postgres, where SQLite numbers
    the rows of every table: the log, the definitions, the current and
    the history table of a class, the history of a table. With one
    writer its order is the order of commits. The seal leaves it out,
    as SQLite's number of a row is no value of the row.
23. **A name is compared without regard to case** by a collation of
    the schema, `fado_nocase` (ICU, `und-u-ks-level2`). It folds every
    letter, where SQLite's `NOCASE` folds a to z only: two names that
    differ in the case of a letter outside a to z are one name on
    Postgres and two on SQLite.
24. **Every other text column of the store is `TEXT COLLATE "C"`**, so
    that documents sort by their ids on Postgres as on SQLite,
    whatever the database was created with. The columns of a class
    have the types of the dialect (item 10): a bool is `boolean`, a
    date `float8` days. The engine's own tables keep whole numbers as
    `bigint`.
25. **Values are fitted at the driver.** The store hands a whole
    number for a truth, for a count and for a moment alike. The driver
    hands it to Postgres as a value that says what it is as each type,
    and Postgres takes the one of the column; a truth comes back as 1
    or 0. So one reading and one writing of a row serve both
    databases, and the seal is of the same bytes on both.
26. **Three words of the store's statements are spelled by the
    driver**, with the parameters: `user`, a column of the engine's
    tables, is put in quotes, since bare it is to Postgres the role
    that is signed in; `IS` and `IS NOT` between two values are `IS
    NOT DISTINCT FROM` and `IS DISTINCT FROM`; `NOCASE` is the
    collation of item 23. `?3` and `:name` are parameters too.
27. **The address** is `postgres://user:password@host:port/database`
    with `?schema=name`; without one the schema is `fadodb`. The
    schema is made when it is not there, as SQLite makes a file. The
    driver alone keeps the password: the store keeps and shows the
    address without it.
28. **The engine's functions are made in the schema once**, in one
    trip, and again only when the engine's differ: a mark of them is
    kept in `metadata`.
29. **The store's tests on Postgres are held to a list**,
    `postgres/storetests/not-yet.txt`. The store's test program is
    built from the module `postgres/`, with one file laid over the
    store's package so that it links the driver; the core's `go.mod`
    never sees it. GitHub runs every test of the store on Postgres 17,
    18 and 19 and fails a pull request when a test that is not listed
    fails, and when a listed one passes. The list only gets shorter.
    It is empty since 2026-11-29: every test of the store passes on
    Postgres, or is of what only SQLite has.
30. **A Postgres address is refused** outside the store's tests, with
    `not_supported`, until the store on Postgres is finished. The list
    of item 29 being empty was the first condition, and the one writer
    among several programs (item 45) the second: without it two
    programs that write to one database write over each other. Both
    are met, and the refusal is gone since `fadodb` opens a database
    on Postgres and the manual says how (item 47). What is refused now
    is an address given to a program that links no Postgres driver.
31. **Not there on Postgres yet**: files kept in a directory, which the
    operator will name.

32. **A database on Postgres is held alone by a lock of Postgres**
    (ADR-0059, item 7), where one on SQLite is held by a lock on a
    file beside it: an advisory lock whose number is made from the
    schema's name, on the connection the store writes through. A
    program that holds the database alone names itself on that
    connection, and whoever is refused is told the name. Postgres
    drops the lock with the connection, however the program ends. It
    costs a database no connection of its own.

### The read-only SQL endpoint on Postgres

His, ruled by the owner on 2026-11-29: yes.

33. **On Postgres the endpoint reads as a second user of Postgres, the
    reader, whom the operator makes and names to the engine in a
    second address.** SQLite shows the program that embeds it every
    table and function a statement touches before it runs, and the
    endpoint is guarded that way (ADR-0038, item 5). Postgres has no
    such look. What it has is users, each with rights of its own. The
    reader may read the views of the classes and of the tables and
    nothing else, so Postgres itself refuses the engine's own tables,
    whatever a statement says. The engine switching its own connection
    to a weaker user for the one statement is no guard: a `SELECT` can
    call `set_config('role', ...)` and switch back (tried on Postgres
    19). The other way was the engine making the user itself: its own
    user would need the right to make users, and the engine would keep
    the reader's password.

Mine, for him to strike or change:

34. **The engine gives the reader its rights**: the use of the schema,
    and the reading of each view as the view is made, in the
    transaction that makes it. When a database is opened, the views
    that lack the right get it; a database whose reader has them is
    not written to. A right is given and never taken back: a reader
    that is no longer named keeps its rights until the operator drops
    the user.
35. **A reader that may do more than read is refused**, when the
    database is opened and at every connection it makes after: a
    superuser; the user the engine's tables belong to, or a member of
    it (it could turn into that user inside a statement); one that may
    make things in the schema (the engine's statements would call a
    function of its making); one with a right on a table or a counter
    of the schema, or a right to write through a view. The guard is
    what Postgres lets the reader do, so the engine asks Postgres what
    that is. The endpoint holds no connection while it is quiet, so
    the next statement after a quarter of a minute is looked at again.
36. **The reader's address is of the same server and database as the
    engine's.** Another one is refused when the database is opened: an
    analyst would read some other database and nobody would see it.
    Reading from a copy of the database that follows it is not built
    and not planned.
37. **One statement that answers rows, in a transaction that reads
    only and is rolled back.** A statement is described before it is
    run. One that answers no rows is refused and not run: `BEGIN`,
    `COMMIT`, `SET`, `DO`, `PREPARE`, `LOCK` and `COPY` among them.
    Two statements in one text Postgres does not describe. What a
    statement sets for the session, the role, the search path, the
    kind of its transaction, goes with the rollback. A lock it took
    for the session is let go after it.
38. **A caller's statement is Postgres's SQL**, and the manual will say
    what differs from SQLite. A name without quotes is read in small
    letters, so the view of a class is written `"Invoice"`; the
    endpoint says so when it is asked for `Invoice`. The functions are
    Postgres's. A truth is `true` or `false`, where SQLite answers 1
    or 0. A total of whole numbers, which Postgres counts in a number
    of any length, is answered as a whole number, as SQLite's is, and
    not as the text the driver makes of it. A parameter is `?`, as on
    SQLite, or Postgres's `$1`. A
    caller can read, in Postgres's own catalogue, the names of the
    tables and how a view is written, and no row of a table.
39. **The refusals have the engine's codes.** What Postgres refuses
    for want of a right or because the transaction reads only, and
    what the reader's connection does not run, is `not_allowed`. A
    statement that is wrong is `bad_value`, with Postgres's words. A
    connection that broke is `storage`. A reader that got a right too
    many while the database was open closes the endpoint with
    `not_supported` until the right is taken back. With no reader
    named the endpoint answers `not_supported` and says how it is set
    up; everything else works. A statement that answers more than
    10,000 rows is stopped in Postgres, and so is one whose time is
    up; their rows are not read to the end.
40. **Three limits.**
    - A view that leaves rows out is no wall in Postgres: an error
      message can show a value of a row the view leaves out. Every
      event and every action belongs to a class, whose own view shows
      it, and the endpoint is for those who read every document
      (ADR-0049, item 12). So it shows nothing its caller may not
      read.
    - Any user of a Postgres database can take any advisory lock, the
      one of item 32 among them. A caller of the endpoint can hold it
      for as long as its statement runs, and a program that opens the
      database in that time is refused. The lock of the one writer
      among several programs (item 31) will therefore be one the
      reader has no right to take, on a table of the engine's.
    - The reader is named with `Options.SQLReader`, by a program that
      embeds the engine. `fadodb serve` gets its option when it opens
      a database on Postgres (item 30).

### The driver, as the store's own tests left it

41. **A statement is described each time it is sent.** pgx keeps,
    unless it is told otherwise, the kinds of a statement's parameters
    and of its columns under the statement's text, for every
    connection. The engine gives a table another shape while it runs.
    The same `INSERT` then went out with the kinds of the columns that
    were, and a text was refused where a whole number had been; a
    question answered "cached plan must not change result type". So
    nothing is kept under a statement's text. The statements the engine
    sends over and over it prepares itself, and closes when the class
    or the table they read is defined again; they are sent in one trip
    as before.
42. **A caller that left does not cost the store its connection.** The
    store writes through one connection for as long as it is open. A
    statement on a context that had ended was answered by pgx as one to
    try on another connection, and `database/sql` closed the connection
    it was sent on: after one such caller every write failed until the
    program was started again. The driver answers the context's own
    error before such a statement is sent. A `ROLLBACK` is sent all the
    same, so that a caller that left leaves no transaction open. A
    statement that is running when its caller leaves is stopped in
    Postgres itself, by Postgres's own request to cancel, and its
    connection stays; only one that does not stop within five seconds
    has its connection closed.
43. **One reader is kept ready on Postgres**, as the checkpointer keeps
    one on SQLite: a quiet database holds two connections on the
    server, that one and the writer's, and the first read after a quiet
    spell opens none.
44. **The tests that ask which index serves a statement ask both
    databases.** They read the lines of SQLite's `EXPLAIN QUERY PLAN`.
    One helper gives those lines on SQLite and the same words made
    from Postgres's own plan: a search through an index, a reading of
    every row, a sort. Postgres chooses by what a way costs, and the
    table of a test has a handful of rows, which Postgres would rather
    read whole whatever index there is. So it is asked with reading
    every row made dear, and where a test holds that nothing is
    sorted, with sorting made dear too. What a test holds on Postgres
    is that an index can serve the statement, which decides it at the
    size where it matters; on SQLite, as before, that it does. Where
    two indexes serve, the one on a date and the one on a state,
    Postgres takes the one that leaves fewer rows by what it knows of
    them, and the test holds that it reads through an index.

### One writer

45. **One program writes at a time** (ADR-0103, item 3). SQLite lets
    one program write to a file at a time, and the store counts on it:
    it reads a document and then writes it, with nobody writing
    between the two. Postgres lets any number write at once. So a
    write on Postgres begins by taking a lock that two transactions
    cannot have at once, on a table of the engine's own that holds
    nothing, `fado_writer`. It travels with the `BEGIN`, in the same
    trip, and goes with the transaction however that ends. A write
    that waits longer than five seconds for another program's is
    refused, as SQLite refuses one that waited that long for the file.
    The reader of the SQL endpoint has no right on the table and
    cannot take the lock (item 40). A preview, which writes and takes
    everything back, waits its turn too.

### A commit in one trip

46. **The writes of a commit travel together** (item 7, built). The
    store never reads what a write of a commit answers: it asks
    neither how many rows a write changed nor whether it met a row
    that was there. So the connection the store writes through keeps
    the writes of a transaction as they are given and sends them in
    one trip: before a statement that has to see them, a read, and
    with the `COMMIT`, which travels with them. A commit is three
    trips where it was about ten: its beginning with the writer's
    lock, the reading of the document, and the writes with their
    `COMMIT`.
    - Measured on 2026-11-29 with the store's own benchmark of a
      transition, Postgres 19 on the same machine, commits not waited
      for on disk: 0.35 ms a commit where it was 0.62 ms, about 2,850
      a second against 1,600. SQLite the same hour: 0.07 ms. The
      figures of each store with every commit on disk are published
      with the measurements of this phase.
    - What a kept write would have been refused for is told by the
      statement it is sent with or before, most often the `COMMIT`.
      The store takes any refusal in a transaction the same way: it
      takes the transaction back.
    - Outside a transaction nothing is kept: a write is its own
      commit, and its caller is told only what is done.
    - No more than 512 statements are kept. A transaction that writes
      more, a table of a million rows brought in, sends them as it
      goes, 512 a trip: what is kept is a copy of the caller's values,
      and is not to grow with the transaction.
    - A `COMMIT` that Postgres answers with `ROLLBACK` is an error.
      Postgres answers so, without an error, when the transaction had
      failed before.
    - The driver prepares a statement under a name of its own, and
      sends the kept ones by their names, so that the trip needs no
      describing first.
    - An event is written without asking Postgres for the number of
      its row. On SQLite that number tells the writer it has not lost
      count. The numbers Postgres gives have gaps wherever a
      transaction was taken back and say nothing of the count; the
      writer counts on from its own last event there.

### The programs

47. **`fadodb` opens a database on Postgres, and `fadodb-core` does
    not.** The owner's word of 2026-11-25 was that the full program is
    FadoDB and the small one is the core; the Postgres store goes the
    same way. `fadodb-core` stays the standard library and SQLite, and
    answers an address with `not_supported` and the name of the
    program that takes it. A program in Go imports the module
    `postgres/`. Of the libraries of C, the full one links the driver
    and the small one does not (item 52).
    - **A database is made by `fadodb init` and by nothing else**, on
      Postgres too (ADR-0059, item 1). The other commands ask whether
      a database is at the address before they open it, and asking
      makes nothing, the schema neither.
    - **An address is shown without its password**, by every command.
      A password is better kept out of a command's words: the driver
      reads Postgres's own password file and `PGPASSWORD`.
    - **The copy for the analytical engine is kept in a folder the
      settings name**, `analytics.folder`, since nothing stands beside
      a database on Postgres. Without it the server keeps no copy and
      answers every question by the store.
    - **A new database on Postgres is `FULL`** (item 1): a commit is
      on disk before it is confirmed. One made `NORMAL` by a program
      in Go has its commits confirmed before they are on disk. A
      database that is `FULL` is told nothing by the engine, and has
      what Postgres is set to.
    - **Files kept in a directory are refused** for a database on
      Postgres until the operator can name the directory (item 31).

### Notes on `pg_duckdb`

The plan of the phase asks for notes on `pg_duckdb`: could the
questions that read everything be answered inside Postgres, with no
copy beside it? What follows was read on 2026-11-29 in the project's
own pages and in DuckDB's. Nothing of it was run.

48. **The copy stays, on Postgres as on SQLite** (ADR-0089). The store
    feeds a DuckDB file that the program holds, and the questions that
    read everything are answered from it. Nothing of that depends on
    which database is under the store, and it asks nothing of the
    Postgres server.
    - **What `pg_duckdb` is.** An extension of Postgres, kept in the
      DuckDB organisation on GitHub, that runs a query in DuckDB's
      engine inside Postgres: over the tables Postgres holds, with the
      setting `duckdb.force_execution`, and over Parquet and other
      files. Its documents name MotherDuck as the place to keep a
      table in columns, and advise temporary tables for most others.
    - **What it asks of the server.** Its guide to building it names
      it in `shared_preload_libraries` and starts the server again.
      Unless a role is named (`duckdb.postgres_role`), only superusers
      may use DuckDB through it. FadoDB asks a Postgres server for no
      extension and no superuser, so it runs wherever Postgres 17
      does.
    - **How ready it says it is.** The notes of release 1.0.0 say "now
      ready for production". Those of 1.2.0 call that release
      experimental and not ready for production use, for serious
      issues its users had reported and that were not resolved. Those
      of the latest, 1.2.2 of 2026-11-23, say neither.
    - **What it would buy was not measured.** Its pages promise speed
      for totals, windows and joins over the tables Postgres holds.
      The copy answers those from columns in a file of the program's
      own, was measured in [v0.8.0](../perf/v0.8.0.md), and is fed by
      the same code on both stores.
    - **What is worth knowing beside it.** DuckDB has an extension of
      its own, `postgres`, that attaches a Postgres database to a
      DuckDB process, `ATTACH … (TYPE postgres, READ_ONLY)`, and reads
      it at `REPEATABLE READ` unless told otherwise. The engine does
      not use it: the store feeds the copy. It would be a way to fill
      a copy from the beginning faster than document by document,
      should that ever be the slow part. Not tried.

    Sources: the README, `docs/compilation.md`, `docs/settings.md`,
    `docs/gotchas_and_syntax.md` and the release notes of
    `github.com/duckdb/pg_duckdb`, and
    `duckdb.org/docs/2.0/core_extensions/postgres/overview`.

### Fewer trips at opening and in a batch

Asked for by the owner on 2026-11-29, when the first measurements
showed three rows of the engine's budgets missed on Postgres: the
opening of a database, creates in batches and moves in batches. In all
three the time was trips to the server, not Postgres's work.

49. **A database that is made is not made again when it is opened,
    and a statement is prepared when it is first run.** Opening made
    239 trips for a small database.
    - 115 of them ran the engine's own "make this table if it is not
      there", which costs SQLite nothing and on Postgres is a trip
      each and a write to the list of what the schema holds. A mark of
      those statements is kept in `metadata`; a schema that has this
      engine's mark is not made again, and one of an engine that made
      one table fewer is.
    - 84 prepared the statements of the engine and of the classes,
      one trip each, before the first command could be taken. The
      driver now takes a statement without a trip and prepares it in
      Postgres when it is first run. A statement that is wrong is
      refused then, not when it is taken.
    Opening the same database makes 39 trips.
50. **A batch reads its documents in one question, and what the
    connection keeps travels with the read that follows it.** A batch
    made two trips for every document: one to read it, and one before
    that to send the writes of the document before, since what is kept
    goes before any read (item 46).
    - **What is kept travels in the trip of the read**, before it,
      where the read is a prepared statement whose columns are truths,
      whole numbers, numbers, texts or bytes: the driver hands those
      rows on itself. A read that answers another kind is asked in a
      trip of its own, as before.
    - **A batch reads ahead.** On Postgres a batch of moves asks for
      the rows of all its documents in one question before the first,
      and a batch of creates for the documents its pointers point at.
      Each command takes its row from what was read. A row read ahead
      is used once, and is dropped the moment the transaction writes
      its document, so a document written by an earlier command of the
      batch is read again. Nobody else writes meanwhile: the batch
      holds the writer's lock (item 45). A pointer inside a list or an
      object is read when its create comes to it. Nothing is read
      ahead on SQLite, where a read costs next to nothing.
    A batch of 1,000 creates makes 22 trips where it made 2,001, and
    one of 1,000 moves 20.

### A range through its index

Found on 2026-11-29 by the measurements of the phase. Among 1,000,000
documents, ten by a range of an indexed variable took 31 ms on
Postgres, where one by its value took 0.08 ms, and where SQLite
answers the range in 0.03 ms.

51. **A range of an indexed variable is asked with both its ends on
    the bare column.** Beside its exact condition a question carries
    each of its comparisons on the bare column, which an index answers
    (ADR-0041). An empty value reads as "" or as 0, so where an empty
    value satisfies a comparison, `number < "T-5"`, the comparison
    lets the empty rows through beside it: `(number < ? OR number IS
    NULL)`.
    - A range is two comparisons: `number >= ? AND (number < ? OR
      number IS NULL)`. SQLite reads both ends through the index.
      Postgres read neither: asked for the first ten in the order of
      their ids, it walked the documents in that order and dropped
      those outside the range, half a million of them.
    - A comparison that no empty value satisfies, the lower end here,
      leaves no empty row. Another comparison of the same variable is
      then asked alone: `number >= ? AND number < ?`, a range of the
      index on both databases. The answer is the same, since the exact
      condition is asked beside it as before.
    - A range an empty value is inside, `priority >= -1 AND priority <
      2`, keeps the empty rows at both its ends, as before. How
      Postgres reads that one among many documents was not measured.

    Measured among 1,000,000 documents, three runs each, in the
    engine's own `BenchmarkFilter`: on Postgres 19 the ten documents
    take 0.146 to 0.149 ms where they took 30.8 to 33.1 ms; on SQLite
    29.1 to 29.6 µs where they took 30.5 to 32.4 µs.

### The full library

His, ruled by the owner on 2026-11-30: Postgres is in everything full
and in nothing core, and there is no program of its own for it. Asked
whether the full library of C should open Postgres as the full program
does: "yes it should".

52. **`libfadodb` opens a database on Postgres, and `libfadodb-core`
    does not.** `libfadodb`, the library with DuckDB, links the driver
    as `fadodb` does, and takes an address where it takes a path.
    `libfadodb-core` stays the standard library and SQLite, and answers
    an address with `not_supported` and the names of the program and
    of the library that take it. Item 47 had neither library link the
    driver; that was mine, and it is struck. The Python package in the
    program's own process is this library, so `fadodb.open` takes an
    address too.

    Mine within it, for him to strike or change:
    - **`fado_open` makes the database when none is at the address**,
      as it makes a file that is not there. Only the program keeps
      making to `fadodb init` (item 47).
    - **Two options more, named as `fadodb serve` names them**:
      `sql_reader`, the address of the user the read-only SQL command
      reads as (item 33), and `analytics.folder`, where the copy is
      kept (item 47). `sql_reader` is refused for a file, which needs
      no such user. A folder that is not there is refused before
      anything is made. Without a folder the database keeps no copy,
      and its questions are answered by the store.
    - **It is tried in Go, not from C, on GitHub**: the library's code
      built with the analytical engine makes a database on Postgres
      17, writes and reads it, keeps its copy and asks it in SQL as
      the reader. From Python it was tried by hand, once, on Postgres
      19: no test plays that.

    `libfadodb` for Linux on Intel is 22,995,384 bytes where it was
    18,028,056, about 5 MB more; `libfadodb-core` is 17,175,416 where
    it was 17,171,320.

## Consequences

- **A feature of the store is built once**, and tested on both stores
  the day it is built. The cost is the discipline of the seam: a
  statement that only SQLite reads fails a test on Postgres.
- **Phase 10 is larger than the three weeks the plan gave it.** The
  steps after this one: the seam in the store; a database that opens
  on Postgres, with classes, documents, commits, history, the seal and
  one writer; the rest of the store; the programs; the measurements of
  each store.
- **Postgres is slower than SQLite for a commit and always will be**:
  SQLite is in the program, and Postgres is a trip away. In one trip
  it is twice SQLite's time, inside every budget of ADR-0012. That was
  the forecast. Measured with the store, Postgres beside the program
  and a commit not waited for on disk, a transition is three trips and
  0.28 ms where SQLite takes 0.06 ms: four and a half times, inside
  the budgets (see Performance).
- **Nothing changes for SQLite**, for the programs, or for a database
  that exists.

## Performance

No path the store runs for SQLite changes. The hooks this step adds to
the SQL generator are asked when a formula is translated, never when
it runs.

Measured for this step:

| | Before | After |
|---|---|---|
| The SQL generated for SQLite and for DuckDB, all 1,691 cases, 3,382 statements | | the same, byte for byte |
| Allocations to generate SQLite's SQL for all the cases | 35,517 | 35,517 |
| `fadodb-core` | 18,227,362 bytes | 18,235,554 bytes |

With the third step, the database under the store, `fadodb-core` is
18,292,898 bytes, 57 KB more than before it. The dialect for Postgres
is handed to the engine by the module `postgres/` as a program imports
it (`formula.HandPostgres`), so a program that links no Postgres driver
links nothing of what Postgres is told: with the dialect reached from
the store itself the program was 246 KB larger.

The speed of formulas on Postgres is not measured in this step. A
deeply nested expression may not be written into the statement by the
planner, and then runs as calls of SQL functions. It is measured with
the store, where a filter and a rule run for real, and published for
each store.

### Measured with the store

Published on 2026-11-29 in [docs/perf/v0.10.0.md](../perf/v0.10.0.md):
the store on its two databases, SQLite in the program and Postgres 19
beside it on one machine, three rounds each.

| The middle round of three | Budget | SQLite | Postgres 19 |
|---|---|---|---|
| A transition's commit, p99, not waited for on disk | under 2 ms | 0.24 ms | 0.62 ms |
| Transitions a second, the same | at least 2,000 | 12,500 | 3,416 |
| Documents made a second, 1,000 a call, the same | at least 10,000 | 22,050 | 11,195 |
| Documents moved a second, 1,000 a call, the same | at least 15,000 | 26,305 | 15,120 |
| A transition with every commit on disk, at the median | | 4.2 ms | 2.2 ms |
| One document by an indexed value among 1,000,000 | under 10 ms | 0.014 ms | 0.078 ms |
| Opening a database of fifty classes | under 50 ms | 35 ms | 38 ms |

- **A database on Postgres is made `FULL`** (item 47), and so measured
  neither database holds the two budgets of a single commit on the
  disk they were measured on: 431 transitions a second on Postgres and
  213 on SQLite. The budgets were set, and always measured, with a
  commit not waited for on disk.
- **Moves in batches stand at their budget on Postgres**, one round of
  three under it, and with every commit on disk two of three.
- **Every figure is of a Postgres beside the program.** One on another
  machine was not measured.
- What else the measuring found, and what it did not measure, is on
  the page.
