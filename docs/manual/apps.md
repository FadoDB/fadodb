# Apps

An app is a name for the classes and the tables that belong together:
the expenses of a company, its help desk. A person sees the app as one place of
work; a designer keeps its classes together; an agent that is asked to
build something for the help desk finds what is there already.

An app holds no document. Who may do what with a document is said by
its class, as before. The app says one thing of its own: who may make
a [free class](free-classes.md) in it.

## Defining an app

Dan is a designer at Acme. He makes the app for expenses:

<!-- an app -->
```json
{
  "name": "Expenses",
  "label": "Expenses",
  "description": "What employees paid for the company, approved and paid back."
}
```

| Member | What it says | Needed |
|---|---|---|
| `name` | the name of the app, as a class writes it: letters, digits and underscores | always |
| `label` | what people read in its place | no; the name, where it is left out |
| `description` | what the app is for, in a sentence | no |
| `icon`, `color` | how a face shows it, as in the header of a class; nothing to the engine | no |
| `classes` | who may make a free class in the app, under `define`: a list of groups, or a condition over the caller and the clock; see [Free classes](free-classes.md#the-app-says-who-may) | no; the app then has no free classes |

`define_app` takes the definition and answers it as it was stored,
with its version and who defined it. It is for a designer, as
`define_class` is. The same definition sent again changes nothing.
Another definition under the same name is the next version of the
app, and the database keeps the current one.

## A class says which app it belongs to

The class names its app in its own definition, with `app`:

```json
{
  "name": "Expense",
  "app": "Expenses",
  "label": "Expense",
  "plural": "Expenses",
  "description": "What an employee paid for the company and asks to be paid back.",
  "title": "what",
  "variables": {
    "what":  {"type": "text", "required": true, "description": "A few words a colleague would understand."},
    "total": {"type": "money", "scale": 2, "description": "What the employee is paid back."}
  },
  "states": {"initial": "draft", "list": ["draft", "paid"], "final": ["paid"],
             "descriptions": {"draft": "Being filled in.", "paid": "Paid back, and kept."}},
  "transitions": [
    {"name": "pay", "from": "draft", "to": "paid", "description": "Finance pays the employee back."}
  ],
  "access": {"read": "TRUE", "create": "TRUE", "update": "CREATEDBY() = USER()", "delete": "FALSE",
             "transition": {"pay": "INGROUP(\"finance\")"}}
}
```

- **The app is there first.** A class that names an app the database
  does not have is refused with the finding `unknown_app` at `/app`;
  `validate_class` reports the same and stores nothing.
- **A class belongs to one app, or to none.** A class without `app`
  works as every class did before there were apps.
- **A class moves to another app by its next version**, as it changes
  in any other way: Dan writes another name after `app` and defines
  the class again. No document is touched.
- **The app does not list its classes.** `list_classes` with `app`
  answers them.

## A table says which app it belongs to

A [table](tables.md) names its app the same way. Rates are kept for
the expenses, so Dan puts them into Expenses:

```json
{
  "name": "Rates",
  "app": "Expenses",
  "label": "Exchange rates",
  "description": "The rate of a currency in PLN on a day.",
  "columns": {"currency": "text", "day": "date", "rate": "decimal(4)"},
  "key": ["currency", "day"],
  "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"treasury\")"}
}
```

- **The app is there first**, as for a class: a table that names an
  app the database does not have is refused with `unknown_app` at
  `/app`.
- **A table belongs to one app, or to none.** A table without `app`
  works as every table did before.
- **A table moves to another app by its next version**, and that
  change is taken whatever the table holds and whoever reads it: it
  touches neither its columns nor its rows. Any other change of a table
  that has rows, or that a class reads, is refused as before
  ([changing a table](tables.md#changing-a-table)).
- **A class of one app reads a table of another**, as it reads one of
  none. The app says nothing about it.
- **`list_tables` with `app`** answers the tables of the app.

## Reading what there is

| Command | What it answers |
|---|---|
| `list_apps` | the names of the apps, in the order they were defined |
| `get_app` | one app as it was defined, with its version and who defined it |
| `list_classes` with `"app": "Expenses"` | the names of the classes that belong to the app; an empty list for an app that has none yet |
| `list_tables` with `"app": "Expenses"` | the names of the tables that belong to the app, in the same way |
| `get_class`, `get_bundle`, `get_table` | the class or the table with its `app`, as it was defined |
| `definitions` with `"what": "app"` | every version of an app, with who defined it and when, and the package a version came in when [an import made it](#which-versions-an-import-made) |

They are open to everybody, as reading any definition is. A name that
is no app is refused with `unknown_app`, and the hint names the apps
there are.

## The app System

Every database has the app `System`, the engine's own. It holds the
[system tables](system-tables.md), which say what the database holds:
its apps, its classes, its users and its groups. The engine defines it
when it opens a database that has none, so `list_apps` names it in
every database, first in a new one. A designer may give it other words
with `define_app`, as any app; a database where a designer made an
app `System` before keeps it with its words. No class of a designer's
needs to belong to it.

## An app from one database to another

**Status on 2026-12-02.** On main for Phase 11, not yet in a release:
the first two steps of [ADR-0108](../adr/0108-an-app-exported-and-imported.md),
which is proposed. An app goes from one database to another without its
documents, or with them. This is how an app goes from a sandbox to
production: a sandbox is a second database, and what was tried there is
imported.

Olga built Travel requests in `acme-sandbox`: the class `TravelRequest`,
whose daily allowance comes from the table `Destination`, and whose rule
makes an `Expense` of the app Expenses once a trip is approved. Its
formulas name the groups `travellers` and `travel_approvers`. Acme's
server, `acme`, has Expenses too, and Ann gave its `Expense` a version
of its own while Olga worked.

### Out of one database

```
fadodb app export Travel_requests travel.fadoapp --db acme-sandbox.fado
```

writes the package, one zip archive, `travel.fadoapp`. Its
`package.json` says its format, 1, the app, when it was made and by
whom, and holds:

- the app, its tables and its classes, each as `get_app`, `get_table`
  and `get_class` answer it, without the number of its version;
- the action definitions their rules name;
- the groups their formulas name, by name and description, never with
  their members;
- the classes and tables of other apps they name, by name only, under
  `needs`: `Expense`.

Users, keys, members, secrets and the server's settings never travel.
An app whose things name a schema of the database's own is not exported
yet, and the export says so.

### Into another

```
fadodb app import travel.fadoapp --db acme.fado
```

says what an import would do, thing by thing, and writes nothing:

<!-- an import, the preview -->
```
app Travel_requests: new
table Destination: new
class TravelRequest: new
class Expense: of another app, there
group travel_approvers: new
group travellers: new
```

With `--yes` it imports: all of it, or nothing when anything is
refused. Imported again, the same package changes nothing:

<!-- an import, again -->
```
app Travel_requests: unchanged
table Destination: unchanged
class TravelRequest: unchanged
class Expense: of another app, there
group travel_approvers: there
group travellers: there
```

| What the database has | What the import does |
|---|---|
| nothing of that name | makes it, as version 1: `new` |
| the same definition, in the same app, whatever its form: its members in another order, other spaces, another escape of a text | nothing: `unchanged` |
| another definition, in the same app | its next version, with the version it replaces and who defined it: `version`. No document is touched; a live one adopts the new version at its next commit ([Class versions](../adr/0039-class-versions-terminal-states-and-migrations.md)) |
| a thing of that name in another app, or in none | a numbered copy, `Destination_2`, and every reference of the package to it follows: a `LOOKUP` or a `QUERY` that names it, a rule's `class`, `table` or `action`. Words for people are not renamed |
| a class or table of another app the package needs | nothing, when it is there; refused, when it is not |
| a group the formulas name | nothing, when it is there; made, with its description and nobody in it, when it is not. An administrator adds its members |

An action definition that only classes of the app call gets a new
version the same way; one another app calls too becomes a numbered
copy, `agency.book_2`.

Imported again, the app finds the numbered copy the first import made:
`Destination_2` is the app's table, so the same package leaves it
unchanged, a changed one gives it a new version, and no
`Destination_3` is made. Into a database where the logistics team keeps
a table `Destination` of its own, the second import says:

<!-- an import, again, beside another app's table -->
```
app Travel_requests: unchanged
table Destination, as its numbered copy Destination_2: unchanged
class TravelRequest: unchanged
class Expense: of another app, there
group travel_approvers: there
group travellers: there
```

Where two copies are the app's, `Destination_2` and `Destination_3`,
the import takes the lowest number. An action's copy is the app's when
only the app's classes call it.

### Which versions an import made

**Status on 2026-12-07.** On main, not yet in a release:
[ADR-0120](../adr/0120-a-version-says-the-import-that-made-it.md),
which is proposed.

Every version an import makes says so. Who defined it is the caller who
imported, at the import, as for any definition; beside that,
`definitions` answers the package the version came in, under
`imported`. Olga imported the package on 5 December 2026 at 14:02 UTC,
and sends `definitions`

<!-- the versions of TravelRequest -->
```jsonc
{"what": "class", "name": "TravelRequest"}
```

and is answered:

<!-- which import made TravelRequest -->
```jsonc
{"versions": [{"what": "class", "name": "TravelRequest", "version": 1, "by": "olga", "kind": "person", "at": 1796479320,
               "imported": {"package": "9f2c…", "made": {"at": "2026-12-04T15:10:00Z", "by": "olga"}}}]}
```

- **`package`** is the hash of the package, whole: the one the event
  `imported` of a document names, and the one `POST /v1/blobs` answered
  when the package was put on the server. A version that came from
  [a sandbox](serving-a-database.md#bringing-it-to-the-server) says its
  name under `sandbox` in its place, and in a sandbox one that came from
  the server says the server's under `server`.
- **`made`** is what the package says of itself: when it was made, and
  by whom, an id of the database it came from. The engine does not
  check it. From a sandbox or a server it is when the version was
  defined there, and by whom.
- **`get_app`, `get_table`, `get_class` and `get_action`** answer the
  same `imported` for the version they read, beside `defined`.
- **A version somebody defined has no `imported`**, and neither has a
  thing the import left unchanged or found there: it wrote no version
  of them. A numbered copy has it, as the thing the import made.
- **Every caller reads it**, as who defined a version.
- **What was imported before this was built says nothing**: it reads
  as defined by the caller who imported.

### What refuses an import

The import checks every thing against the database before it writes
any, with the package's things laid over it, and holds the database's
definitions from that check to its last write, so that nothing comes
between. When anything is refused, nothing is written, and the preview
says why:

- what a new version may not do while documents stand, such as a state
  removed while a trip is in it
  ([ADR-0039](../adr/0039-class-versions-terminal-states-and-migrations.md));
- an action whose connection the program that opened the database does
  not allow, as `define_action` refuses it;
- a class or table of another app the package needs and the database
  lacks;
- a package of a format this engine does not read, or one with
  documents in it.

Then it writes everything in one transaction: the app, its tables,
its actions, its classes and its groups. A storage that fails at any of
its statements takes all of it back, and the database is as it was;
the import is refused with `storage`, and says that nothing was
written.

### Through a server

A package is a file, not JSON. A designer reads it at
`GET /v1/export_app?app=Travel_requests`, puts it on the other server
with `POST /v1/blobs?name=travel.fadoapp`, which answers its facts, and
names it by those facts in two commands:

```
fadodb exec preview_import '{"package": {"hash": "4c1f…", "name": "travel.fadoapp", "media_type": "application/zip", "size": 2211}}'
fadodb exec import_app '{"package": {"hash": "4c1f…", "name": "travel.fadoapp", "media_type": "application/zip", "size": 2211}}'
```

`preview_import` answers what the import would do, as the lines above
say it, under `import`; `import_app` does it, and answers what it did.
Both, and the export, are a designer's
([Who may](notions/who-may.md)); in Go they are `ExportApp`,
`PreviewImport` and `ImportApp`.

What was built in a sandbox of the server itself needs no file: the same
two commands take `from_sandbox` in place of `package`, and bring only
what was changed there ([Bringing it to the
server](serving-a-database.md#bringing-it-to-the-server)).

### With its documents

An app can go with its documents, the rows of its tables and the files
its documents name: demo data, or a client's data brought back. Acme's
auditors ask Olga for a copy of Expenses as it stands. She is a content
administrator, and says why:

<!-- an export with data -->
```
fadodb app export Expenses expenses.fadoapp --db acme.fado --data --reason "a copy for the auditors"
```

The package holds, besides the definitions, every document of the app's
classes as it stands, its id, its values and its state, with who created
it and when; every row of its tables; and the bytes of every file a
document names, once for each, under `files/` and their hash. Users,
keys, members, secrets, comments and the history of a document before
its current version never travel. The export reads every document past
every rule, so it is a content administrator's who gives a reason, and
the log of reads of `acme` keeps what it read, with the reason. It holds
the database's writes while it reads, so the package is the database at
one moment.

Olga, an administrator and a designer, imports it into `acme-copy`:

```
fadodb app import expenses.fadoapp --db acme-copy.fado --data
```

<!-- an import with data, the preview -->
```
app Expenses: new
table Rates: new
class Expense: new
documents Expense: 2
rows Rates: 2
files: 1
```

With `--yes` it imports, in the one commit of the definitions; the
files' bytes are kept first, under their hashes.

| What comes | How |
|---|---|
| a document | as it stands: its id, its values, computed ones too, and its state, under the class as the import leaves it |
| who made it, and when | the importer, at the import: `created_by` is Olga, and the document enters its state then |
| its history | one version, and one event of the kind `imported`, by Olga, whose `reason` names the package by its hash and who created the document and when: `imported from the package 9f2c…; created by bob at 2026-11-20T10:00:00Z` |
| its rules | none fires and no action is queued: what they did was done where it came from. A timer of its state counts from the import |
| a row of a table | as `import_rows` writes it: a row whose key is there is replaced |
| a file | its bytes, under its hash; the document opens it as before |

The flow of a class counts an imported document as one that arrived.
The same documents again are refused, and nothing is written: a
document comes in once and keeps its id.

<!-- an import with data, again -->
```
app Expenses: unchanged
table Rates: unchanged
class Expense: unchanged
documents Expense: 2, refused
  duplicate: 2 of the package's documents of Expense are in this database already, or were: EXP-1, EXP-2
rows Rates: 2
files: 1
```

Without `--data` the same package brings the app alone. Through a
server, the export is `GET /v1/export_app?app=Expenses&data=true&reason=…`,
and `preview_import` and `import_app` take `"data": true`; an import
with data is an administrator's who is a designer too
([Who may](notions/who-may.md)). In Go it is the option `WithData`.

Not yet, each a later step of ADR-0108: a clasp, which uses a thing the
database has in place of a numbered copy; schemas, inlets and words in a
package; a package larger than one put through a server takes, which is
imported on the machine; and Studio's "Promote to production".

## A sandbox of a database

**Status on 2026-12-01.** On main for Phase 11, not yet in a release:
[ADR-0110](../adr/0110-a-sandbox-made-from-a-database.md), which is
proposed. A sandbox is made without the documents of the database. This
section is of a sandbox made on the machine, by a command, while no
server holds the database. A server makes sandboxes of its own database
while it runs: [The sandboxes of a
server](serving-a-database.md#the-sandboxes-of-a-server).

A sandbox is a second database where a change to the apps is tried,
with test documents that nobody at the database itself sees, before the
change goes there by an import. Acme runs Expenses and Travel requests
in `acme.fado`. Olga makes a sandbox of it, on the machine that holds
it:

<!-- a sandbox, made -->
```
fadodb sandbox new acme-sandbox.fado --of acme.fado --admin olga
```

It prints Olga's key, alone, so that a script takes it, and beside it
what it made:

<!-- a sandbox, what it says -->
```
made the sandbox acme-sandbox.fado of acme, without its documents:
  app Expenses: class Expense
  app Travel_requests: table Destination, class TravelRequest
  the groups finance, travel_approvers, travellers, with nobody in them
olga is an administrator and a designer of it, and the key above is the key … of olga, shown this once
serve it on a port of its own:
  fadodb serve acme-sandbox.fado --listen 127.0.0.1:8081
```

<!-- what a sandbox holds -->
| What | In the sandbox |
|---|---|
| the apps, with their tables, their classes and the action definitions their rules call | each as the database has it now, as its version 1, carried by its package as `fadodb app export` writes it and `fadodb app import` reads it |
| the groups | every group, by name, label and description, with nobody in it |
| the text limit, the largest file and the time zone | the database's |
| the person named with `--admin` | a person, an administrator and a designer, with a key |
| the documents, the rows of the tables and their files | none |
| the users, their keys, the members of the groups, secrets and the server's settings | none |
| a class or a table of no app, an action no rule of an app calls, schemas, inlets and words | none yet: the command names each one it leaves out |

The apps come in an order in which each finds what it needs: Travel
requests after Expenses, since its rule makes an `Expense`. Two things
refuse a sandbox before anything is made: an app that needs a class or
a table of no app, and apps that need each other's. A file that is
there is never made a sandbox, and a sandbox is made of a database no
server holds: the command says so, and the server of `acme.fado` is
stopped for the moment it takes. Either may be the address of a
database on Postgres ([A database on Postgres](a-database-on-postgres.md));
the sandbox is then named after the schema.

**The sandbox knows it is one.** The database keeps what it is a sandbox
of from the moment it is made, and nothing changes that after.
`fadodb serve acme-sandbox.fado` says it as it starts, and `whoami`
answers it to every caller, Olga or an agent she connects:

<!-- a sandbox, whoami -->
```
{"user":{"id":"olga","kind":"person","groups":[],"system_groups":["administrators","designers"],"disabled":false},"sandbox":{"of":"acme"}}
```

Olga tries the change there, with Bob and Ann as test users she makes,
and exports the app when it is right: [Into another](#into-another)
brings it to `acme`.

**With its documents, by an administrator's choice.** A sandbox gets the
database's documents, the rows of its tables and their files only when
asked, and the one who asks says why; the log of reads of `acme.fado`
keeps it:

```
fadodb sandbox new acme-sandbox.fado --of acme.fado --admin olga --with-documents --reason "trying the new approval on last month's expenses"
```

Each app comes with its data as [With its documents](#with-its-documents)
says; without a reason the sandbox is refused, and nothing is made.

Not yet: sample documents, and Studio's "Promote to production".

## What an app does not do yet

- An app cannot be renamed. It is removed with what is its own by
  `remove_app`; see [Deleting and
  removing](deleting-and-removing.md#removing-a-class-an-app-or-a-table).
- An app has no groups, schemas or actions of its own: a class and a
  table name their app, nothing else does today.
- An app goes to another database with or without its documents
  ([An app from one database to another](#an-app-from-one-database-to-another));
  a clasp, and schemas, inlets and words in a package, are planned, in
  [ADR-0108](../adr/0108-an-app-exported-and-imported.md).
- An app has no words in other languages.
