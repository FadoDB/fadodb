# ADR-0149: The engine keeps the generic ways in and out; what knows a system lives outside it

- Status: Accepted (the owner, 2027-01-01: "agreed on all three", of the three choices this record made beyond his own words). It builds nothing: it says where a connector to a named system lives, names the ways in and out the engine holds, and keeps three forms of a request out of the engine for 1.0
- Date: 2027-01-01

## Context

A process reaches other systems: it asks them, they tell it, rows and
files go both ways. Each system a company has talks in its own way.
The question of this record is how much of that the engine itself
knows.

The plan for 1.0 had a step, "three or four more connectors", to be
built before the promise of how actions and inlets are defined. While
that step was chosen, the owner said, on 2027-01-01:

> I think, all "technology specific" connectors should be kept off the
> engine and developed within FadoConnect. What we can deliver here are
> some connector which are trully generic, like http call, webhook,...
> Let's keep engine clean.

FadoConnect is the second program he named on 2026-11-23: the engine
keeps HTTP and JSON, and one program beside it speaks every other
language and acts on the engine only through its doors, as a service
user. No record has said so until this one.

### What stands, read on main at 8d6e935

| Thing | Today |
|---|---|
| Code for a named system | none in the engine. The two connectors made so far, to Poland's list of VAT payers and to its central bank's rates, are packages of definitions kept outside this repository |
| A way out | an action with a `request`: a call over HTTP with JSON, once, through the outbox, tried again when no answer came, `429` honoured, the answer written back with `into` (ADR-0045). `webhook.send`, signed. A signed call to a service of the company's own. A Go function given to `Open` |
| A way in | every command over HTTP with a key, and the door for agents. An inlet: a system's own JSON at an address, its proof checked in one of three forms, made into one command, once however often it comes (ADR-0065). Mail coming in. Rows with `import_rows`. A list in a message, in a request and in an answer (ADR-0085). Files |
| Around them | a connection with its secrets and the hosts a server lets it call; `set_secret`, which puts a new secret in the place of the old one (ADR-0126); the stream of changes |
| What a plain request lacks | read from the pages of 22 systems on 2026-12-19: a token that runs out and is fetched again, answers that come in pages, and "try later" said otherwise than by `429` |
| The one part that names technologies | telling people: mail, SMS, Slack, Teams, Google Chat and the push services of phones |

## Decision

1. **The engine holds the generic ways in and out, and nothing that
   knows a system.** The test: what knows a vendor, or a technology
   beyond a request over HTTP that carries JSON, is not in the engine.
   Signing in by steps, signing or encrypting what is sent, SOAP, XML,
   the files of banks, queues that must be asked: none of them is the
   engine's.

2. **A connector to a named system is one of two things, both outside
   the engine.**
   - **A package of definitions**, where the generic ways are enough:
     actions that call the system, inlets that take its messages, and
     the tables and classes they fill. It holds no code and no secret.
   - **A driver**, where they are not: a program beside the engine,
     FadoConnect. It acts on the engine only through its doors, as a
     user of the kind `service`: under the rules of every class and
     table, and in the log under its own name.

3. **Three forms stay out of the engine for 1.0**, though no vendor
   owns them:
   - **a token that runs out**: a driver fetches the new one and puts
     it in the place of the old with `set_secret`; the engine's request
     goes on using the secret of its connection;
   - **answers that come in pages**: a driver asks page by page and
     brings the rows with `import_rows`, or the documents with
     `create_many`;
   - **"try later" said in a system's own way**: the engine honours
     `429` with `Retry-After`; anything else is the driver's.

   Whether one of them moves into the engine is decided after 1.0,
   from connectors that exist. Adding one then breaks nothing that 1.0
   promises.

4. **Telling people stays as it is** (the owner: "I would leave as it
   is"). It is the one part of the engine that names technologies. The
   rule of item 1 holds for what is added from now on.

5. **What a driver needs from the engine is there.** Read in the manual
   at 8d6e935, not run:

   | A driver needs to | It uses |
   |---|---|
   | be somebody, with rights of its own | a user of the kind `service`, with a key |
   | bring a message in, once however often it is sent | an inlet, or a command with a `key` |
   | bring documents in, one or many | `create`, `create_many`, `set`, `transition` |
   | bring rows in, or take them away | `import_rows`, `delete_rows` |
   | bring a file in, or fetch one | the files of a document |
   | be asked to do something when a document moves | an action with a `request` to the driver's own address, signed |
   | hear what changed without being asked | the stream of changes, `wait_for_changes`, `waiting` |
   | read what it may read | `get`, `query`, `table_rows` |
   | keep a token fresh | `set_secret` |
   | act for a person | `for`, while a substitution says so |

   A door found missing when the first driver is written is a fault of
   the engine's generic ways, and is mended in the engine.

6. **Known, and not served by the generic ways today.** Each only
   adds, and none is before 1.0:
   - **finding a document by a value in a message.** An inlet is given
     the id of the document; a sender that knows only its own number is
     served through a driver, which looks the document up with `query`;
   - **a file in a message**: an inlet reads JSON and forms;
   - **a request signed in a vendor's own way**: a driver's.

## The choices in it

The line is the owner's, and so are items 3 and 4: "yes, keep all
three out of the engine for 1.0", and of telling people "I would leave
as it is". These three were the writer's, and each could have gone the
other way. The owner agreed to all three on 2027-01-01: "agreed on all
three".

1. **The test of item 1**: a vendor, or a technology beyond a request
   over HTTP that carries JSON. The other way is a list of what is
   allowed in, kept by hand.
2. **The rule holds from now on** (item 4); what the engine has is not
   taken out. The other way: move telling people out as well, which
   takes away something that works.
3. **Finding a document by a value stays out of 1.0** (item 6). It is
   a gap of a generic way, the inlet, so by the line it could be built
   in the engine now. It only adds, and a driver serves the case
   meanwhile.

## Consequences

- 1.0 promises the ways of item 5 and the definitions of actions and
  inlets as they are. No connector to a named system, and none of the
  three forms, is part of that promise.
- The step "three or four more connectors" leaves the road to 1.0. The
  connectors are built outside the engine, in their own time.
- A company whose system gives a token that runs out needs a driver
  running beside the engine, with the free engine too.
- A connector made of definitions alone reaches the systems that take
  a fixed key. For the others, what an agent can build without code
  waits for what the driver offers as settings.
- The engine's generic ways are tried by every connector built outside
  it. What such a connector cannot do through the doors is found there,
  and is the engine's to mend.

## What this record leaves out

- **What FadoConnect is made of**, its drivers, and which connector
  comes first: not the engine's.
- **Integration hubs**, which the owner deferred on 2026-12-19.
- **The contracts record**, which says what 1.0 promises of each way
  named here.

## Alternatives

- **The engine learns each form as a named setting** (a token fetched
  with an id and a secret, pages, a vendor's "try later"). This was the
  writer's advice on 2026-12-19, and the owner's word for the token
  that day. It makes a package of definitions reach more systems with
  no second program. It puts more into the engine and into what 1.0
  promises, before one real connector has needed it.
- **Everything in the engine**, each protocol a library the core takes
  in. The engine would not stay small, nor pure Go.

## Performance

Nothing changes: the record builds nothing.
