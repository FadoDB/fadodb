# FadoDB

[![ci](https://github.com/FadoDB/fadodb/actions/workflows/ci.yml/badge.svg)](https://github.com/FadoDB/fadodb/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/FadoDB/fadodb.svg)](https://pkg.go.dev/github.com/FadoDB/fadodb/fado)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-blue.svg)](LICENSE)

An embeddable **active document database**, written in Go, Apache 2.0 licensed.
Website: [fadodb.org](https://fadodb.org). The manual starts at
[docs/README.md](docs/README.md): [what FadoDB is](docs/manual/what-is-fadodb.md),
[how it works](docs/manual/how-it-works.md) and
[your first application](docs/manual/first-application.md).

> **Status:** v0.11.0 (31 December 2026) is the last release: Phases 0
> to 11, with a database kept in a file or on Postgres, and the AI
> layer: a rule asks a model, an agent runs a process through the door
> with every rule held, and a document is shown in the conversation.
> Phase 12, the hardening for 1.0, is in progress on `main`. What works
> today is in the
> [manual](docs/README.md), chapter by chapter. What each phase built is
> in [ROADMAP.md](ROADMAP.md), and the measurements are in
> [docs/perf/](docs/perf/). Two things are open: one budget of Phase 5
> (a read rule that reads the row in an indexed filter), and files kept
> in a directory for a database on Postgres, which is planned.

## What it is

A document class declares typed variables, Excel-like formulas, a
statechart, and rules that fire actions when the state changes. FadoDB keeps
an append-only event log and a typed history row for every version,
evaluates formulas on the server and in the browser from one compiled
bytecode, exposes every document class as a queryable SQL view, and
enforces user and group access rules that are themselves formulas.
Analytics are SQL over the views and the event log; how documents
move through a process, the flow, the throughput and the paths, is a
command each, which the program `fadodb` answers from a copy in DuckDB.

A class is one JSON document. This one defines, stores, computes and
moves through its states today, and its access rules, its rights and
its transition rules are enforced: finance, sales and the customer see
an invoice, and nobody deletes one. Its rule runs: paying an invoice
queues a receipt in the outbox, and the outbox creates it. The `Receipt`
class the rule names is
[examples/classes/receipt.json](examples/classes/receipt.json) and is
defined first. Formulas over `lines` arrive with composites:

```json
{
  "name": "Invoice",
  "title": "\"Invoice for \" & customer",
  "variables": {
    "customer": {"type": "text", "required": true},
    "due":      {"type": "date", "default": "ADDDAYS(TODAY(), 30)"},
    "discount": {"type": "decimal", "scale": 2, "default": "0", "min": 0, "max": "0.50"},
    "net":      {"type": "money", "scale": 2},
    "lines":    {"type": "rows", "schema": {"sku": "text", "qty": "int", "price": "money"}},
    "total":    {"formula": "ROUND(net * (1 - discount), 2)"}
  },
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved", "paid"], "final": ["paid"]},
  "transitions": [
    {"name": "submit",  "from": "draft",     "to": "submitted", "guard": "total > 0"},
    {"name": "approve", "from": "submitted", "to": "approved",  "guard": "INGROUP(\"finance\")"},
    {"name": "pay",     "from": "approved",  "to": "paid"}
  ],
  "rules": [
    {"on": "enter", "state": "paid",
     "do": [{"action": "create", "class": "Receipt", "values": {"invoice": "REF()", "amount": "total"}}]}
  ],
  "access": {
    "read":   "INGROUP(\"finance\") OR INGROUP(\"sales\") OR customer = USER()",
    "create": "INGROUP(\"sales\")",
    "update": "INGROUP(\"sales\") AND STATE() = \"draft\"",
    "delete": "FALSE",
    "transition": {"approve": "INGROUP(\"finance\")", "pay": "INGROUP(\"finance\")"}
  },
  "rights": {"*": {"discount": {"write": ["sales"]}}, "approved": {"discount": {"read": ["finance"]}}}
}
```

## The ways in

A program, a person and an agent reach the same commands, under the
same rules of the class, and the log says who did what.

- **A Go program** holds the database in its own process through the
  package `fado`. Every call is also a command, a name and one JSON
  object answered by one JSON object
  ([the commands](docs/manual/commands.md)).
- **A server**: `fadodb serve` answers the commands over HTTP, keeps
  its own users, groups and keys, and signs people in
  ([serving a database](docs/manual/serving-a-database.md),
  [signing in](docs/manual/signing-in.md)).
- **An agent** finds each command as a tool, in the Model Context
  Protocol, at the server's `/mcp` or through `fadodb mcp`
  ([the door for agents](docs/manual/the-door-for-agents.md)).
- **A model a class asks in a rule** has its commands run by
  `fadodb agent`, beside the server, so that the work goes on with
  nobody at its side
  ([the agent runner](docs/manual/the-agent-runner.md); released with v0.11.0).
- **A program in another language**: Python, in the same process or
  over HTTP, and any language through the library of C
  ([clients/py](clients/py/README.md), [cabi/](cabi/README.md),
  [in a program of another language](docs/manual/other-languages.md)).
- **A page in a browser** runs the same compiled formulas with the
  browser VM, `fadodb-vm` on npm ([the browser VM](web/vm/README.md)).
- **Another system**: an inlet turns its message into one command, and
  an action sends an HTTP request out
  ([a way in for messages](docs/manual/a-way-in-for-messages.md),
  [do something outside](docs/manual/guides/act-outside.md)).

A database is a file, or one schema of a Postgres database
([a database on Postgres](docs/manual/a-database-on-postgres.md)), and
the server runs in a container
([in a container](docs/manual/in-a-container.md)).

## Try the document store

```go
db, err := fado.Open("app.fado", fado.Options{})

// The program's own setup code names itself: it may define and run SQL.
setup := fado.As(fado.Principal{ID: "setup", Kind: fado.ActorService,
	System: []string{fado.GroupDesigners, fado.GroupAnalysts}})
_, err = db.DefineClass(ctx, invoiceJSON, setup)

alice := fado.Principal{ID: "alice", Groups: []string{"sales"}}
doc, err := db.Create(ctx, "Invoice", fado.Values{"customer": "ACME", "net": "100.00 PLN"},
	fado.As(alice), fado.Key("order-42"))                    // the key makes a retry the same commit
doc, err = db.Set(ctx, "Invoice", doc.ID, fado.Values{"discount": "0.10"}, fado.As(alice))
fmt.Println(doc.Version, doc.Values["total"])             // 2 90.00 PLN
doc, err = db.Transition(ctx, "Invoice", doc.ID, "submit", nil, fado.As(alice))
fmt.Println(doc.Version, doc.State)                       // 3 submitted; approve needs finance

open, err := db.Query(ctx, fado.Filter{Class: "Invoice", Where: "state = \"draft\" AND total > 50.00", Order: []string{"-due"}},
	fado.As(alice))                                          // the invoices alice may see
rows, err := db.SQL(ctx, `SELECT count(*), sum(total) FROM Invoice`, nil, setup) // every row: for analysts
history, err := db.History(ctx, "Invoice", doc.ID, fado.As(alice)) // every version, who committed it, when
preview, err := db.Preview(ctx, "Invoice", doc.ID, fado.Values{"discount": "0.50"}, "", fado.As(alice))
```

Every change is a commit: the assignments, the recalculation of the
formulas that depend on them, a typed history row and an event, in one
transaction. A transition is a commit too, its guard evaluated over the
recalculated document, and every eventless transition that follows is a
commit of its own in the same transaction; `Transitions` says which
moves are open. The principal decides what a call may set and sees: a
value a right refuses, or a transition its rule refuses, comes back as
`forbidden`, and a variable the principal may not read in the document's
state is absent from what they get back. The four rules of a class say
who may see, create, change and delete a document: a document its
caller may not see is answered as if it did not exist, by a read, a
command, a filter and a count alike, and a caller who sees it and may
not change it gets `forbidden` with the rule. A rule a class leaves out
lets nobody through but a content administrator (ADR-0052): a class
writes all four, and `ValidateClass` notes each one it leaves out
without refusing the class. Defining, operating the outbox
and running SQL, which reads every row, are each for a system group:
`designers`, `administrators` and `analysts`. A fourth,
`content-administrators`, sees every document and acts on it past the
rules of its class, never past a guard. Such an act is an override: the
command carries a reason, `fado.Reason("the approver left")`, or is
refused with `reason_required`, and its event records the rules lifted
and the reason. The host program gives a caller
its system groups beside its other groups, in `Principal.System`;
nobody is in one unless it says so, and a call without a principal
does none of this work. `INGROUP("everyone")` is true for every caller
that has an id (ADR-0051, ADR-0052). A table may say who
reads and who writes its rows. A
principal may say whether it is a person, an agent or a service, and
for whom it acts: every event records it, and `USERKIND()` and
`ACTINGFOR()` let a class keep a step for a person (ADR-0050). Acting
for somebody is checked: Ann lets Bob, or her assistant, act for her
by creating a `Substitution`, a document of a class the engine brings
to every database, with a `from`, an `until` and the classes it is
for; a call that names a "for" no substitution covers is refused with
`forbidden`; `USER()` stays the one who acts, so Bob does not approve
his own expense as Ann; and a host program that keeps its own
substitutions opens the database with `HostAnswersFor` (ADR-0053). The
rules of a class run inside the commit: a `set` or a
`reset` changes the document before it is written, an `emit` appends a
custom event, an action that fails refuses the command with its place in
the definition, and a preview lists the rules a command would run. A
variable with `"mode": "triggered"` is computed when one of its triggers
happens, the entry or the exit of a state, a transition or a `refresh`,
and kept in between; the document says under `computed` at which version
and when. `Refresh` recomputes such variables on request and lets the
document move if a guard now holds, and `Reset` puts inputs back to
their defaults. An action on something else, such as the `create`
above, is written to the outbox in the commit's transaction and run
afterwards by a worker, exactly once and as the person whose command
caused it; a refusal leaves a dead action with its code, `Outbox` lists
them and `RetryAction` tries one again. Beside `create`, which with
`each` makes one document for each element of a list, a rule can take a
`transition` of another document, `refresh` it so that it moves by its
own guards, and insert, update or delete a row of a table. Other
actions are the host program's: `DefineAction` stores a definition with
a name such as `books.post`, typed parameters and what it returns; the
program gives `Open` a Go function under that name; and a rule calls it
with `"args"`, a formula for each parameter, checked when the class is
defined. The outbox calls the function after the commit with the
arguments and the event that fired the rule, the document included, at
least once and each time with the same key; an error is tried again and
`fado.Permanent` marks a refusal. A definition may instead carry a
`request`: a method, an address, headers and a body, each a formula over
the parameters, with `ok` and `result` to read the reply. The engine
sends it, so an API with a token needs no code: the token is
`SECRET("token")` in the definition and comes from the host program at
the moment of sending, never from the database. A database sends
nothing until its host program opens it with `outbound.Allow` and the
hosts that may be called, and a connection's secret goes only to that
connection's hosts. A request without a body of its own carries the
call, signed, which is what a developer's own service receives, and
`http.call` sends a one-off request written in the rule. An action may
carry `into`, which writes what it returned, or the code it failed
with, to variables of the document when it has ended; the eventless
transitions follow, so the document moves on by its own guards.
`Actions` lists what a rule may name, `PreviewAction` shows what would
be sent and `TryAction` runs one outside any document.
[docs/actions.md](docs/actions.md) is the guide to writing one. A preview, a listing or a read
may be asked at a moment the caller chooses, `fado.At(t)`, and a preview
reports the moment it ran under; a commit runs at the database's clock.
A refusal is a `fado.Error` with a stable code and the variable it
names; a definition's problems come back at once as `Diagnostics`, each
with a code and the place. Files are attached as `File` values behind a
blob store, reference data lives in explicit tables that formulas read
with `LOOKUP`, and a class can be redefined as a new version that
touches no existing document. `fadodb check FILE` verifies the files of
a database, that their bytes are unchanged and that none is missing,
and the seal of every event of its log. The full walk-through is `fado/example_test.go`, and
`fado/readme_test.go` runs the class and the calls above.

## Which program

FadoDB is two programs from the same code. Every command, flag and
setting is the same in both, and so is every answer.

| | `fadodb` | `fadodb-core` |
|---|---|---|
| What it is | FadoDB with the analytical engine, DuckDB | the same program in pure Go, without the engine |
| A question that reads a whole class: a sum, a count, a sorted page, totals by group, the flowchart | milliseconds, at any size | grows with the class; see below |
| Reading a document, a commit, a list or a count an index narrows | the same | the same |
| A database on Postgres, by its address | yes | no: files only |
| Needs from the system | its C and C++ libraries | nothing |
| Size | 102 MB | 22 MB |

Up to what size `fadodb-core` is enough, measured through the engine,
on disk, on invoices that were each made, filed and paid:

| The question, in `fadodb-core` | 10,000 documents | 100,000 | 1,000,000 | 3,400,000 |
|---|---|---|---|---|
| a sum in a live `LOOKUP` | 1 ms | 13 ms | 132 ms | 460 ms |
| a count by a variable with no index | 0.4 ms | 7 ms | 69 ms | 240 ms |
| a page of a list sorted by an amount | 4 ms | 13 ms | 93 ms | 318 ms |
| totals by group | 2 ms | 19 ms | 194 ms | 675 ms |
| the flowchart of the class | 37 ms | 0.4 s | 4.8 s | 18 s |

In `fadodb` each of these takes 2 to 25 ms over 3,400,000 invoices,
the flowchart the most ([docs/perf/v0.8.0.md](docs/perf/v0.8.0.md)).

- **Up to about 100,000 documents in the largest class, `fadodb-core`
  is enough.**
- **Between 100,000 and a million it works and slows down**, the
  flowchart first.
- **Beyond a million, take `fadodb`.**
- **Below about 10,000 documents `fadodb` gives nothing**: both answer
  in a few milliseconds.

`fadodb` keeps a copy of the documents in a second file beside the
database, about a tenth of its size, and feeds it itself.

## Install

A release has archives of both programs, with one `checksums.txt`, on the
[releases page](https://github.com/FadoDB/fadodb/releases):

| Program | Archives | For |
|---|---|---|
| `fadodb` | `fadodb_<version>_<system>` | Linux on amd64 and arm64, macOS on amd64 and arm64, Windows on amd64 |
| `fadodb-core` | `fadodb-core_<version>_<system>` | the same, and Windows on arm64 |

Unpack the one for your system and put the program on your path.

- **This holds from v0.8.0 on.** The releases up to v0.7.0
  have one program, named `fadodb`: it is the one without the engine,
  which is `fadodb-core` now.
- **`fadodb` for Linux needs Debian 12, Ubuntu 22.04 or a Linux as
  new.** On an older one, on the Red Hat 9 family and on Alpine, take
  `fadodb-core`, which needs nothing from the system.
- **With Go 1.26 or newer `fadodb-core` is built instead**, from
  v0.8.0 on with
  `go install github.com/FadoDB/fadodb/cmd/fadodb-core@latest`.
  `fadodb` is not installed that way: it is built in a clone of the
  repository, with `make full` and a C compiler.

- **For containers there is an image of each**, from v0.8.0 on:
  `ghcr.io/fadodb/fadodb:<version>` holds `fadodb`, and
  `ghcr.io/fadodb/fadodb:<version>-core` holds `fadodb-core`
  ([in a container](docs/manual/in-a-container.md)). The image of
  `fadodb` carries the libraries it needs, so it runs on any Linux
  that runs containers.

Every release before 1.0 is a pre-release. `fadodb version` prints the
version, the commit and the build date, and says "with the analytical
engine"; `fadodb-core version` begins with its own name.

## Try the formula engine

```
$ fadodb formula eval -var qty:int=3 -var price:money='9.99 PLN' 'ROUND(qty * price * (1 - 10%), 2)'
26.97 PLN
$ fadodb formula eval -var a:decimal=0.10 -var b:decimal=0.20 'a + b = 0.30'
TRUE
$ fadodb formula eval -var name:text=invoice 'UPPER(LEFT(name, 3)) & "-" & TEXT(42)'
"INV-42"
$ fadodb formula eval -sql duckdb -var due:date 'DAYS(due, TODAY())'
value  (CAST("due" AS DOUBLE) - floor(CAST($now AS DOUBLE) / CAST(86400 AS DOUBLE)))
error  NULL
params now
```

Numbers come in two families: `number` is a float64 with a spreadsheet's
arithmetic, and `decimal`, `int` and `money` are exact, an int64 mantissa
at a declared scale, with rounding written in the formula and overflow an
error. A `date` is a calendar day and a `datetime` an instant. The same
formula gives the same result on the VM, on SQLite and on DuckDB: the
conformance suite under `conformance/` is the specification, and the
property tests generate formulas to check that the three agree. The
semantics are in [ADR-0019](docs/adr/0019-formula-language-semantics.md),
[ADR-0022](docs/adr/0022-exact-decimal-int-and-money.md),
[ADR-0023](docs/adr/0023-calendar-day-datetime-and-enum-values.md) and
[ADR-0024](docs/adr/0024-division-by-zero-is-an-error-and-iferror.md), the
size limits in [ADR-0021](docs/adr/0021-size-limits.md), and the numbers
in [docs/perf/](docs/perf/).

## Design principles

- **Fast by construction.** Every feature has a performance budget, and CI
  fails on benchmark regressions.
- **Small.** Pure Go core on the standard library plus `modernc.org/sqlite`
  and one package of `golang.org/x/image`. No cgo in the core. DuckDB analytics and Postgres are separate modules.
- **Deterministic.** Same class, same values, same user: same result on the
  server, in SQL, and in the browser.
- **Records, not cells.** A redefinition of a class never changes a stored
  document; a document in a terminal state never changes at all.
- **Protocol first.** One JSON command set over HTTP, a C ABI and the Go
  API, so any frontend or language can attach.
- **Honest status.** Docs describe what works today.

The reasoning is in [docs/architecture.md](docs/architecture.md) and the
[architecture decision records](docs/adr/).

## Build

Go 1.26 or newer.

```
make tools    # staticcheck, govulncheck, benchstat
make build    # bin/fadodb-core, in pure Go
make full     # bin/fadodb: the same program with the analytical engine, DuckDB (needs a C compiler)
make gates    # what CI runs
```

## Layout

```
cmd/fadodb-core/   the program fadodb-core, in pure Go: a main that runs internal/cli
analytics/         the module with DuckDB; analytics/cmd/fadodb is the program fadodb, the same with the analytical engine
internal/cli/      command-line tool and server: init, user add, key new, serve; exec, file put, file get; class check, action check, formula eval, check
internal/agent/    the agent runner, `fadodb agent`: runs the commands a document asks for, through the door for agents (ADR-0130)
fado/              public Go API
internal/formula/  lexer, parser, binder, bytecode, VM, SQL generator
internal/model/    document classes, schemas, tables, rules, validation, the diff between class versions
internal/store/    SQLite store: documents, history, events, rules in the commit, the outbox, tables, lookups, filters, blobs, class versions
internal/query/    the filter compiler, with the read rule of a class as a predicate, and the SQL endpoint's authorizer
internal/state/    statechart engine (Phase 3)
fado/outbound/     what a host program imports to let a database send the HTTP requests of actions
fado/httpdoor/     what a host program imports to let a database answer the command set over HTTP
api/               JSON schemas of an action definition, of the call an action receives and of the delivered event
internal/server/   the HTTP door: a request to a command, its limits and its statuses, the files, the stream and the messages from outside
analytics/         the DuckDB module: the analytical engine's copy of the documents and its feed (ADR-0089), conformance and store benchmarks
bench/             end-to-end performance scenarios behind the budgets
docs/              architecture, ADRs, dependency budget, benchmarks
scripts/           the gates CI runs
```

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Design review and conformance cases
are the most useful contributions at this stage.

## License

Apache License 2.0, see [LICENSE](LICENSE). Releases up to v0.5.0 were
published under the MIT license, and those copies stay under it.
