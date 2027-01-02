# ADR-0108: An app exported from one database and imported into another

- Status: Accepted (the owner, 2027-01-02: "yes, add the engine, planned after 1.0, accept all three", of the three records on an app that goes from one database to another, each as it reads, with the points it had put for him to strike). Of what this line counts as built below, five parts are not built, and are planned after 1.0 by the same word: named schemas, inlets and words in other languages in a package (items 3 and 17), the choice to include a thing of another app (item 6), `keep` (item 12), the clasp (item 15), and a large package read as it goes (item 20). A package carries the app, its classes, its tables and its actions, and a name another app holds becomes a numbered copy. By the same word a package is to say the engine that made it before 1.0, as item 2 says; today it says when and by whom. What follows is the line as it stood; step 1, an app without its documents, built on 2026-12-01 (items 1 to 3, 7 to 14, 16, 17 and 20, without data; item 11 as written: one commit, on the owner's "13. yes" of 2026-12-01); step 2, an app with its documents, built on 2026-12-02 (items 4, 5, 9 and 18, and with data items 7, 8, 10, 11 and 20; item 19 for the documents, one sealed event each; what building it decided is under "Step 2, as built"); amends ADR-0077 (an app goes from one database to another, with or without its documents), ADR-0055 (two commands, `preview_import` and `import_app`, and an address that exports an app join the table), ADR-0026 (an event of the kind `imported`); amended by ADR-0114 (a package always carries the app's design records, with or without its documents, and an import replaces a record of the same id), ADR-0120 (item 19 for the definitions: a version an import makes says the package it came in, in the log of definitions); and by ADR-0137 (a sandbox a server makes; an import from it is its step 3, not built); and by ADR-0142 (a package carries the line of the app and its free classes, and names the groups of that line)
- Date: 2026-12-01

## Context

An app is to go from one database to another. ADR-0077 made the app the
database's for that reason, and left the moving out. Three needs meet
here:

- **A sandbox.** The owner ruled on 2026-12-01 that a sandbox is a
  second database and that an app goes to production by import ("10.
  yes"); that production's documents are copied into a sandbox only by
  an administrator's choice ("11. yes"); and that Phase 11 builds the
  export and import first, then the making of a sandbox, then Studio's
  "Promote to production" ("12. yes"). This record is the first of the
  three.
- **The marketplace.** FadoDB as a service is the commercial way, and
  the free FadoDB is an install bundle. An app reaches a database
  bought with it, or from the marketplace, and installing it is
  importing it.
- **Demo data, and a client's data brought back.**

The case. Acme runs Expenses on its server, `acme`. Olga, an
administrator and a designer, built a new app, Travel requests, in
`acme-sandbox`: the class `TravelRequest`, the table `Destination`, and
the groups `travellers` and `travel_approvers`. A travel request, once
approved, makes an expense: its rule creates a document of the class
`Expense`, which belongs to the app Expenses. While Olga worked, Ann
changed `Expense` on `acme`: its version 5, of 2026-11-30, sends
expenses above 10,000 EUR to the director. The sandbox still holds the
version 4 it was made with.

### The owner's rulings of 2026-11-18

Written as he gave them; they are not proposed here, and stand.

1. "We need a possibility to export it from one server and import in
   another with or without data."
2. With data is the documents and the content of the explicit tables:
   "this is demo data or client restore. Users and secrets don't
   travel, but groups do." A group travels by its name and its
   description, without its members.
3. On import a document comes as it stands, its values and its state,
   and the import writes one line of its history: imported by Olga from
   this package. A complete restore is the database file itself.
4. "Yes, class has a home. I think we should have an option to include
   external classes or not. If user chooses to include them the export
   shows them in app included. In general we should try to force
   'single app' exports only. So, dear designer, if you create apps for
   export please include everything in one app."
5. A name the other database already has: "create a copy object with
   number suffix or something similar (rename references too). If
   possible and makes sense, Designer can clasp the imported object to
   the existing one." His word for it: clasp.
6. Who keeps an app's groups: "administrator adds for now".

The items of the decision below are what those rulings leave open. They
are proposed: each is the owner's to strike or to change.

## Decision

### The package

1. **A package is one file**, a zip archive named `<app>.fadoapp`:
   `package.json` with what it holds, and `files/<hash>` with the bytes
   of each file a document of it names, once for each hash. Go's own
   library reads and writes it; no dependency is added. A JSON file
   with the bytes in base64 was the other way: a third larger, and read
   whole before anything can be looked at.
2. **`package.json` says its format**, `"format": 1`, the app, the
   database and the moment it came from, the engine that made it, and
   whether it holds data. An engine refuses a format it does not know,
   with `bad_value`, and names the format it reads.
3. **Without data it holds the definitions**, each as `get_*` answers
   it, current version only, in an order in which each can be defined:
   - the app;
   - its schemas, tables and classes;
   - the action definitions and the inlets its rules and its classes
     name;
   - the words of each, in every language;
   - the groups its formulas name, `INGROUP("travel_approvers")`, by
     name and description.
4. **With data it holds, besides**, every document of its classes as it
   stands (values, lines and state), every row of its explicit tables,
   and the bytes of every file a document names.
5. **What never travels**: users, their keys, passkeys, sessions and
   grants; the members of a group; secrets; the operator's settings;
   the history of a document beyond its current version; comments
   (ADR-0098); substitutions; the log of reads; the outbox. Comments go
   because they name people, as the history does: a complete restore is
   the database file.
6. **A thing of another app is left out unless the exporter includes
   it.** Left out, the package names it as needed, with what the app
   reads of it (`Expense`: `total`, `state`), and the import refuses
   while the other database lacks it. Included, it stands in the
   package beside the app's own things, marked as included, as the
   owner asked.

### The commands

7. **The export is an address of its own**, since a package is no JSON:
   `GET /v1/export_app?app=Travel_requests&data=false&include=false`
   streams the package; in Go it is `ExportApp(ctx, w, app, options)`.
   On the machine, `fadodb app export acme.fado Travel_requests
   travel.fadoapp`.
8. **The import takes the package as a file is taken**:
   `POST /v1/blobs?name=travel.fadoapp` keeps its bytes under their
   hash, and two commands name them by their facts:
   - `preview_import {"package": {…facts…}}` answers what the import
     would do, and writes nothing;
   - `import_app {"package": {…}, "clasp": [...], "keep": [...],
     "data": true}` does it.

   On the machine, `fadodb app import acme.fado travel.fadoapp`, which
   shows the preview and asks before it imports.
9. **Who may**:

   | What | Who |
   |---|---|
   | export without data | a designer |
   | export with data | a content administrator, who gives a reason; the log of reads keeps it, as every read past a rule |
   | preview an import | a designer |
   | import without data | a designer |
   | import with data | an administrator who is a designer too: people's data comes in by an administrator's choice, as the sandbox's ruling 11 says of the other way |

### The import

10. **The preview says, thing by thing**, what the import would do:
    - new: a class, a table, a schema, an action, an inlet, a group;
    - unchanged: the same definition is there already;
    - a new version: of a thing of the same app, with what changes;
    - a numbered copy, of a thing whose name another app holds, with
      the references it renames;
    - a clasp that fits or does not.

    It also says what would be refused, each with its code and its
    place:
    - what ADR-0039 refuses, such as a state removed while a document
      stands in it;
    - a connection the server's settings do not list;
    - an inlet's user who is not there;
    - a thing of another app the package left out and the database
      lacks;
    - with data, a document whose id the class already holds.
11. **The import is all or nothing**, in one commit of the definitions,
    the documents and the rows. The bytes of the files are put first,
    under their hashes; bytes put by an import that then fails are kept,
    as any bytes no document names, and `check_blobs` sees them.
12. **A thing of the imported app that the database has is given a new
    version** with the package's definition (ADR-0039). This is how an
    app goes to production: no document is touched, and each live one
    adopts the new version at its next commit. The preview names the
    version it replaces, who defined it and when. Olga may `keep`
    a thing as the database has it, and it is then not imported.
13. **A thing of another app is never given a new version by an
    import.** In the case, the package includes `Expense`, version 4 of
    the sandbox. `acme` holds version 5, Ann's. The import does not
    undo Ann's change: `Expense` becomes a numbered copy, or Olga
    clasps it.
14. **A numbered copy**: a name the database holds for another app is
    given the first free suffix, `Expense_2`, and every reference the
    package makes to it is renamed with it: a formula's name of a class
    or a table, a `ref`'s class, a rule's `create`, an action's name.
    Words in texts are not renamed.
15. **A clasp** uses the database's thing in place of the package's,
    and renames nothing. It fits when the database's thing has
    everything the package's things read of it: each variable or
    column, of the same type, and each state and transition a rule or
    a guard names. The preview says whether it fits, and why not. A
    clasp is chosen in `import_app` under `clasp`; one that does not
    fit is refused. In the case, `TravelRequest` reads `total` and
    `state` of `Expense` and creates one with `what` and `total`; Ann's
    version 5 has all of them, so Olga clasps `Expense` and the
    import leaves it as it is. A clasp after the import, of a copy
    already made, is left for later: it would merge two things that
    each may hold documents.
16. **A group of the same name is the same group.** A group is a role
    named in rules: `finance` on the sandbox is `finance` on `acme`.
    The package's description is used only for a group that is new.
    An administrator adds its members, as the owner said.
17. **Action definitions and inlets travel; secrets never.** A
    definition that sends a request needs its connection in the
    server's settings, and the operator's hosts decide where it may go:
    the preview names a connection the settings lack, and the import
    is refused until the operator adds it. An inlet acts as a service
    user, who must be there.
18. **With data, a document comes as it stands**, under the current
    version of its class here:
    - it keeps its id;
    - it is created by the import, so `created_by` is Olga and
      `created_at` the moment of the import;
    - it enters its state then, and a timer of that state counts from
      then;
    - it fires no rule and queues no action: what its rules did happened
      where it came from.

    Its first and only event is of a new kind, `imported`, which names
    the package by its hash and keeps who created the document and when,
    where it came from. A row of a table is written as `import_rows`
    writes it: a row whose key is there is replaced.
19. **An import is events like any other**: one for each definition it
    makes or versions, one for each document, one for the rows of each
    table, all sealed as every event is (ADR-0103), with the package's
    hash. What the import brought is known from the log, and checked by
    `check_log`.

### Limits

20. **A package that comes over HTTP is at most the database's limit of
    a file** (32 MiB unless the database was opened with more), since it
    comes in as one. A larger one is imported on the machine, with
    `fadodb app import`, which reads the file as it goes. The export
    has no limit of its own: it streams.

### What else changes

21. **`docs/manual/apps.md`** gains a chapter on export and import when
    it is built; until then it says that it is planned here.
22. **The ROADMAP** puts a sandbox for development in Phase 11, after
    the face in the conversation, as planned: an app exported from one
    database and imported into another, a sandbox made from a server,
    and promotion to production.

## Consequences

- Olga tries Travel requests in `acme-sandbox` with Bob and Ann's test
  documents, and nothing of it reaches `acme`'s log. She exports the
  app without data, puts the package on `acme`, and reads the preview:
  `TravelRequest` and `Destination` new, `travellers` new,
  `travel_approvers` new, `Expense` included and held by Expenses at
  version 5, a clasp that fits. She clasps `Expense` and imports.
- The marketplace has its format: an app in a package, installed by an
  import.
- A package is plain to read: unzipped, it is JSON and files.
- Not decided here, and next in Phase 11 by the owner's ruling 12: how
  a sandbox is made from a server, proposed in ADR-0110, and Studio's
  "Promote to production", which is the import seen from Studio.

## Step 2, as built

Built on 2026-12-02. What building it decided where the items above are
silent, each the owner's to strike:

- **Where the event says where a document came from.** The event
  `imported` has no name; its `reason` says it in one line:
  `imported from the package 9f2c…; created by bob at
  2026-11-20T10:00:00Z`. The log keeps it sealed, and no column was
  added to it.
- **An import is an arrival.** The flow, the paths, the throughput, a
  document's life, the drill-down, the view of the stays and the
  analytical copy count an imported document as one that arrived in its
  state, as a created one. The views of a class an import brings
  documents into are made again in its transaction, so that they know
  the new kind.
- **An export with data holds the database's writes while it reads**, so
  that the package is the database at one moment. It writes the log of
  reads before it writes the package.
- **A document is exported under the version of its class that computed
  it**, as `get` answers it. Imported under the class as the import
  leaves it, a variable the class no longer has refuses the import.
- **The stored values come as they stand, the computed ones too.** The
  moment a triggered variable was computed does not travel, and a ref is
  not checked: the document it names comes in the same package, or is
  in another app.
- **The rows of a table queue no follow** (ADR-0091): the documents that
  follow it come as they stand.
- **A file's bytes must be the file their name says**; other bytes
  refuse the import.
- **A package with data imported without asking for the data brings the
  app alone**, and a package without data imported with it is refused.
- **On the machine, an export with data is a content administrator's**,
  and still needs the reason, which the log of reads keeps.
- **The documents and the rows travel in `package.json`**, which an
  engine reads up to 16 MiB; each file is at most the largest file of
  the database that takes it. An app whose data is larger waits for a
  package whose documents stand in entries of their own, read as they
  go: a later step.

