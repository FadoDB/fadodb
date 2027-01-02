# ADR-0120: A version says the import that made it

- Status: Accepted (the owner, 2027-01-02: "yes, add the engine, planned after 1.0, accept all three", of the three records on an app that goes from one database to another, each as it reads, with the points it had put for him to strike); built on 2026-12-07; amends ADR-0108 (item 19, for the definitions: the log of definitions says which versions an import made, and from which package), ADR-0055 (the answers of `definitions`, `get_app`, `get_class`, `get_table` and `get_action` gain `imported`), ADR-0052 (item 7: the record of who defined a version also says the import that made it)
- Date: 2026-12-07

## Context

ADR-0108, item 19, says that what an import brought is known from the
log, each line with the package's hash. It was built for the documents:
an imported document has one event, `imported`, whose reason names the
package. For a definition it was not built. An import defines each
thing as any caller does, so the log of definitions (ADR-0052, item 7)
says who defined the version, the caller who imported, and when, and
nothing says that it came in a package. A class Olga imported reads as
a class Olga wrote.

The owner, 2026-12-07, asked where one sees who created, changed or
imported an app, a class, a table; asked whether the engine should
record that a version was imported, he answered "1. yes".

The case is ADR-0108's. Olga built Travel requests in `acme-sandbox`
and exported it on 2026-12-04 at 15:10 UTC. On 2026-12-05 at 14:02 UTC
she imports the package into `acme`: the app, the table `Destination`
and the class `TravelRequest` are new there.

An event cannot hold it: an event is of a document, and a definition
has its line in the log of definitions. So item 19, for a definition,
is that line.

Each item below is proposed, and the owner's to strike or to change.

## Decision

1. **A version an import makes says so in the log of definitions.**
   Its line says who defined it and when, as before: the caller who
   imported, at the import. Beside it the engine keeps the package:
   its hash, as the event `imported` of a document names it, and when
   and by whom the package says it was made, the `made` of its
   `package.json`. It is written in the import's one commit
   (ADR-0108, item 11), so a version is never without it, nor it
   without a version.

   It is kept for every definition the import writes: the app, each
   table, each action and each class, whether new, a new version or a
   numbered copy. A thing the import leaves unchanged or finds there
   gets nothing, since no version was written.

2. **`definitions` answers it on that version, under `imported`**,
   and `get_app`, `get_class`, `get_table` and `get_action` answer it
   for the version they read, beside `defined`:

   ```json
   {"what": "class", "name": "TravelRequest", "version": 1, "by": "olga", "kind": "person", "at": 1796479320,
    "imported": {"package": "9f2c…", "made": {"at": "2026-12-04T15:10:00Z", "by": "olga"}}}
   ```

   A version somebody defined has no `imported`. `made` is what the
   package says of itself, and the engine does not check it: its `by`
   is an id of the database the package came from, as the `created by`
   in the reason of an imported document is. In Go,
   `Definition.Imported` and `StoredDefinition.Imported`.

3. **Whoever reads who defined a version reads this too**: every
   caller (ADR-0051, item 4). The caller who imported is shown to
   every caller already, as the one who defined the version. The other
   way is the removal's (ADR-0083, item 4): only administrators,
   designers and an agent working for an administrator. It would cost
   a page for people the word "imported".

4. **It is kept in a table of the engine's own, `fado_imported`**, one
   line for each such version, under the three parts that name a line
   of the log: what it is, its name and its version. The engine schema
   stays 17 and every database opens as it is: the table is made when
   a database is opened, as the tables of ADR-0118 were. What was
   imported before this record has no line there, and reads as it did:
   defined by the caller who imported. A new database is 8 KB larger
   for the table: 572 KB where it was 564.

   Two other ways were weighed. A column on `definitions` raises the
   engine schema to 18, and no engine before this one would open a
   database again. A line of its own in the log, `class imported`, as
   a removal is kept (ADR-0083, item 1), has no place for the hash.

5. **It is not sealed yet.** The log of definitions is not sealed
   (ADR-0103, "Not in this step"), so `check_log` checks the events of
   the imported documents and not these lines. They are sealed when
   the log of definitions is.

6. **What this record leaves as it is.** The rows an import writes are
   in the history of their table already, as `import_rows` writes
   them, with who and when; they do not name the package. No list of
   the imports themselves is kept: an import is known by the versions
   and the documents it made. A package carries no schemas, inlets or
   words yet; when it does, their versions say it the same way.

## Consequences

- A page can say "imported by Olga on 5 Dec, from a package made on
  4 Dec" where it could only say "changed by Olga".
- An app installed from the marketplace says, thing by thing, which
  package it came in.
- An agent asked who changed a class tells an import from a person's
  own change.
