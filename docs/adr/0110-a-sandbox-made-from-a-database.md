# ADR-0110: A sandbox made from a database

- Status: Accepted (the owner, 2027-01-02: "yes, add the engine, planned after 1.0, accept all three", of the three records on an app that goes from one database to another, each as it reads, with the points it had put for him to strike); built on 2026-12-01 without the database's documents (items 1 to 9); with them, by an administrator's choice, on 2026-12-02: `--with-documents` and a reason, through an export and an import with data (ADR-0108, step 2); amends ADR-0108 (the second of the three steps its context names, a sandbox made from a server), ADR-0055 (`whoami` answers one member more) and ADR-0059 (one command more on the machine that holds a database); amended by ADR-0137 (a server makes sandboxes of its own database while it runs, with everything defined)
- Date: 2026-12-01

## Context

The owner ruled on 2026-12-01 that a sandbox is a second database and
that an app goes to production by import ("10. yes"); that production's
documents are copied into a sandbox only by an administrator's choice,
and that by default a sandbox gets the apps, the groups and sample
documents ("11. yes"); and that Phase 11 builds the export and import of
an app first (ADR-0108), then the making of a sandbox, then Studio's
"Promote to production" ("12. yes"). This record is the second.

The case. Acme runs Expenses and Travel requests in `acme.fado`. Olga,
an administrator and a designer, wants to change Travel requests with
Claude and try it with Bob and Ann as test users, and nothing of it may
reach Acme's log, which is sealed (ADR-0103) and keeps every document.

What exists: a database is made by `fadodb init` alone, on the machine
that holds it (ADR-0059, item 1); `fadodb app export` and `fadodb app
import` carry an app without its documents (ADR-0108, step 1); the
metadata of a database keeps what was fixed when it was made, its text
limit and its blob store among them, and refuses an opening that says
otherwise (ADR-0021, ADR-0033).

## Decision

1. **A sandbox is made on the machine**, by one command in the style of
   `fadodb init`:

   ```
   fadodb sandbox new acme-sandbox.fado --of acme.fado --admin olga
   ```

   It is made where there is no database, as `init` makes one; a second
   run onto the same file is refused, and leaves it as it is. Either path
   may be the address of a database on Postgres (ADR-0104).
2. **Every app comes by its package**, exported from the database and
   imported into the sandbox by the same calls `fadodb app export` and
   `fadodb app import` make, so that a sandbox holds what an import would
   bring and never another thing. The apps come in an order in which
   each finds what it needs. Each thing comes as its version 1; a thing
   that would come as a numbered copy or a new version stops the making.
3. **Every group comes by name, label and description, with nobody in
   it**, as a package carries one.
4. **The sandbox is made with the database's text limit, largest file
   and time zone**, and its longest question, so that what is refused or
   timed in one is refused or timed in the other.
5. **The person named with `--admin` is made**, a person among the
   administrators and the designers of the sandbox, and their key is
   printed once, alone on standard output, as `fadodb key new` prints
   one.
6. **Nothing is copied that the package does not carry**: no document,
   row of a table or file, no user, key, member, secret or setting, no
   comment and no history. What a package does not carry yet is named,
   one line each: a class or a table of no app, an action no rule of an
   app calls, a schema, an inlet, words.
7. **What refuses a sandbox refuses it before anything is made**: an app
   that needs a class or a table of no app; apps that need each other's
   classes or tables; an app the export refuses (a schema of the
   database's own, ADR-0108); a database a server holds (`in_use`). A
   failure after the sandbox was begun takes the file away again; on
   Postgres the command says that the schema is made in part, since it
   drops nothing there.
8. **The sandbox knows it is one, for good.** The making writes one line
   of the metadata, `sandbox_of`, with the name of the database, and no
   other opening writes it: an opening that names another, or names one
   for a database made as none, is refused with `bad_value`. In Go it is
   `Options.SandboxOf`, read at creation as `MaxText` is, and
   `DB.SandboxOf()`. `whoami` answers it to every caller, under
   `"sandbox": {"of": "acme"}`, and `fadodb serve` says it as it starts.
   A setting of the server was the other way, and is not taken: the
   settings are the operator's and live outside the database, so a
   sandbox copied to a laptop would forget it, a production served with
   the wrong file would claim to be a sandbox, and no command answers a
   setting to a caller. `whoami` is the call a face and an agent make
   first, to learn where they are.
9. **The name is the database's file name without its extension**,
   `acme` of `/srv/acme.fado`; on Postgres the schema the address names,
   or else its database. It is at most 200 bytes on one line.

## Not decided here

- Sample documents: what they are and where they come from.
- A sandbox made from a server's address while the server runs, by its
  `GET /v1/export_app` and a designer's key; a button in FadoConsole.
- Studio's "Sandbox of acme" and "Promote to production", the third
  step.

## Consequences

- Olga makes `acme-sandbox` in a second, serves it on a port of its own,
  makes Bob and Ann there and lets Claude work through its door. Nothing
  of it reaches `acme`'s log.
- Claude, connected to the sandbox, reads in `whoami` that it is in a
  sandbox of acme, and Studio can say "Sandbox of acme" from the same
  answer.
- A sandbox of a database whose things belong to no app is a partial
  one, and says which things it lacks; giving them an app makes it whole.
