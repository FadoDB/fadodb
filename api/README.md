# The description of the commands, the list of what 1.0 promises, and the published schemas

## `openapi.json`: the commands, for other languages

Every command of a database, as one OpenAPI 3.1 document: its address,
`POST /v1/<command>`, the members of its object with their types, the
members of its answer, and how a refusal looks. The three addresses of
the files are in it, and the health and the counts that `fadodb serve`
answers. A client in another language is generated from it with the
tool of that language.

- **It is written from the engine's own table of the commands**
  (ADR-0055, item 10) and is never edited by hand: `make docs` writes
  it, and a test fails when it is not what the engine has.
- **A test holds it to a door**: every address is answered, a member
  the document does not list is refused, and a command needs what the
  document says it needs.
- **Four fields are FadoDB's own.** `x-fado-mark` says whether a
  command reads, writes or destroys; `x-fado-call` names the Go call
  it is; `x-fado-stream` marks `subscribe`, whose answer is a reply
  that stays open ([the stream of changes](../docs/manual/the-stream-of-changes.md));
  `x-fado-outside` marks a command that a user who talks to people
  outside the company may send, and a command without it refuses such
  a user (ADR-0151).
- **Its version is 1**, the `v1` of the addresses.
- **An answer is described by the names of its members**, and not yet
  by their types: a generated client reads an answer as plain JSON.
  [The commands](../docs/manual/commands.md) says the same in words.

## `promise.txt`: what the engine has of each thing 1.0 promises

One line for each part of what a program, an agent or a report can lean
on (ADR-0150): every command with its members, its mark and the members
of its answer; the other addresses under `/v1`; every code of a refusal;
every function with its arguments and the type it answers; the kinds
and the members of an event; the published schemas below, value by
value; the engine's own columns of the views for SQL; the tools of the
door for agents and the commands it withholds; every exported name of
the Go packages `fado`, `fado/httpdoor`, `fado/notify` and
`fado/outbound` with its form; the declarations of `cabi/fadodb.h`; the
program's commands with their flags and the names a settings file may
hold; and every case of the suites under `conformance/`, by a digest.

```
command transition takes class: text, needed
command transition answers document
code stale_version
go fado func Open: func(string, fado.Options) (*fado.DB, error)
```

- **It is written from the engine's own tables** and never edited by
  hand: `make docs` writes it, and a test fails when it is not what the
  engine has. So a pull request that adds a member shows a line added
  here, and one that takes a member away shows a line gone.
- **It holds no words for people or for agents.** A description is
  made better without a line changing.
- **A command that a user who talks to people outside the company may
  send has a line that says so**, `command get is open to an outside
  user` (ADR-0151). Opening a command to such a user is a line more;
  closing one is a line gone.
- **The Go packages are read by the Go type checker**, from what the
  compiler wrote down of them, so the test that writes the list runs
  the `go` command.

## `kept/`: the lists the releases kept

A release that adds keeps a copy of `promise.txt` as `kept/<release>.txt`,
written once by `make keep VERSION=<release>` in the pull request that
makes the release, and never written again. A test holds the engine to
every kept list: **a line of a kept list that is gone or differs fails;
a line more is free.**

- **No list is kept yet.** The first is kept at v0.12.0, so that what
  changes between v0.12.0 and v1.0.0 shows. From v1.0.0 on the kept
  lists are the promise, and the test is one of the gates.
- **A deliberate difference is named**, in `kept/differences.json`, or
  the test fails. Each entry says which kept list, which line of it
  (or the beginning of several lines, ending in a star), the record
  that made the difference, and why:

  ```json
  [{"kept": "v0.12.0", "entry": "command clear_second_step*", "record": "ADR-0088",
    "why": "The six-digit second step went, and its command with it."}]
  ```

  Before 1.0 any record may make a difference. From 1.0 on only the
  three exceptions do: a fault mended, a hole closed, what is not ours
  (ADR-0150, item 7). An entry that names nothing fails too.
- **A part marked "may still change"** has a line that begins `marked`
  in the list (ADR-0150, item 10), and a kept list does not hold the
  engine to it. Nothing is marked today.

## Published schemas

JSON Schemas (draft 2020-12) of the shapes FadoDB hands to code outside
the engine. Each is a public contract from the release that ships it
(ADR-0026, ADR-0045): a change to one is a new decision record. They are
checked against what the engine does by `TestAPISchemas` in
`internal/store`.

| File | What it describes | Status |
|---|---|---|
| `action.schema.json` | An action definition: the JSON `DefineAction` takes, for an action a Go function implements and for one the engine sends as a request. | Shipped with v0.4.0. |
| `call.schema.json` | The call an action receives: the key, the attempt, the arguments and the event. It is also the body of a request whose definition gives none. | Shipped with v0.4.0. |
| `event.schema.json` | The event that fired the rule, with the document at that version. | Shipped with v0.4.0; what the actor was and for whom it acted since v0.5.0. |

A Go function registered in `Options.Actions` receives the call as a
`fado.ActionCall`, whose JSON encoding is `call.schema.json`.

## A developer's own service

A service in any language is an action when a definition points at it.
The engine sends it a POST whose body is the call, with these headers:

| Header | What it carries |
|---|---|
| `Idempotency-Key` | The key of the queued action, the same at every attempt. A request may arrive twice; the service makes twice once by this key. |
| `FadoDB-Event` | The id of the event that fired the rule. Absent in a trial. |
| `FadoDB-Attempt` | The count of the attempts, from 1. |
| `FadoDB-Signature` | `t=<seconds since the epoch>,v1=<signature>`, when the definition names a `sign` secret. |

The signature is the HMAC-SHA256, in lower-case hex, of the timestamp, a
dot and the body exactly as received, keyed with the secret the service
and the host program share. The service computes it, compares in
constant time and refuses a timestamp far from its own clock;
`fado.VerifySignature` does this in Go. It answers 2xx with a JSON
object when it took the call, 408, 429 or 5xx to be asked again, with
`Retry-After` if it knows when, and any other status to refuse for good.
