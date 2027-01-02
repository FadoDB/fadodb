# ADR-0127: Plain refusals for those who talk to outsiders

- Status: Accepted (the owner, 2026-12-18: "accept ADR-0127 and merge 382 when green"); built on 2026-12-18 (the owner: "build ADR-0127"); amended by ADR-0151 (an outside user sends the commands of a list and no other, and no answer to it names another user)
- Date: 2026-12-18

## Context

On 2026-12-18 a voice agent of ElevenLabs was connected to a test
server through the door for agents (ADR-0064) as a user of its own,
`elevenlabs`, in the group `service_desk`. It took a customer's
complaint through four steps. Asked to close it, it tried `resolve`,
which only `managers` may take, and the engine refused:

```json
{"error": {"code": "forbidden",
           "message": "elevenlabs may not take resolve from escalated",
           "hint": "the rule of resolve: INGROUP(\"managers\")",
           "path": "/access/transition/resolve"}}
```

The agent passed this on to the customer, and at one point explained
what `INGROUP()` does. The owner, the same day: "At some point, Agent
started explaining Fado's INGROUP() function - that is ok for designer
or internal, but not ok for external clients." He placed plain
refusals for outsiders before 1.0, because the words of a refusal are
part of the command set that 1.0 promises to keep.

What exists:

- **A refusal names its fix.** Every refusal has a stable `code`, the
  `variable` it is about, a `message`, and, when the engine knows the
  fix, a `hint` and a `path` (ADR-0055, item 1). For `forbidden` and
  `guard_false` the hint is the text of the line or the guard:
  `the rule of resolve: INGROUP("managers")`, `the write right of
  total, from the cell ...: ...`, `the guard: total <= 10000`. An agent
  inside the company learns from it, and so does a designer.
- **The message names the caller and the class's names:** "elevenlabs
  may not take resolve from escalated".
- **A class has words for people** (ADR-0068): a label for the class,
  each variable, state and transition, and a description of each, in
  other languages too (`define_words`).
- **Reading a definition is open to every caller** (ADR-0051, item 4):
  "An agent has to read a class to work with its documents, and a
  class holds no secret." So an agent that talks to customers can read
  every line of every class, and repeat it.
- **A user** has an id, a kind, a name, groups, system groups, its
  channels and whether it is disabled (ADR-0057, ADR-0118). `whoami`
  answers them (ADR-0106).

A prompt that tells the agent "never read out rules" is advice, and a
caller can talk a model round. The engine has to hand such an agent
nothing it should not repeat.

## Decision

1. **One word on a user: `outside`.** `true` says that the user talks
   to people outside the company: a voice or chat agent that customers
   call, a form on the company's site. It is `false` when left out. A
   database administrator sets it with `create_user` and `set_user`,
   as every other member of a user. An outside user may hold no system
   group: a designer, an administrator, a content administrator and an
   analyst work with the rules. `create_user` or `set_user` that would
   make such a user is refused with `bad_value`.

2. **A refusal to an outside user keeps its code and its variable, and
   loses the lines.** For `forbidden` and `guard_false`, the `hint` and
   the `path` are left out, because they carry the text of a line or
   a guard. `brought` stays (ADR-0078, item 4): it holds values the
   caller may read. Every other refusal is answered as today. Its hint
   names a command or a part of the class, not a rule, and an agent
   corrects itself by it: on 2026-12-18 the same agent made two
   documents with variables the class does not have, was refused
   `unknown_variable`, and got the third right.

3. **Its message is said in the class's words.** Labels take the place
   of names, and the caller's id is left out. Where the transition has
   a description, the description follows:

   | Refusal | Message to an outside user |
   |---|---|
   | `forbidden`, a transition | Resolve is not open to this caller while the Complaint is Escalated. The senior handler closes it. |
   | `forbidden`, a variable | Resolution cannot be changed by this caller while the Complaint is Escalated. |
   | `forbidden`, making a document | A Complaint cannot be made by this caller. |
   | `guard_false` | Resolve cannot be taken now: its condition does not hold. The senior handler closes it. |

   A thing without a label is named by its name (ADR-0068). The same
   words stand wherever such a message appears: in a refusal, and in
   the transitions that `transitions`, `preview` and `waiting` answer.

4. **An outside user reads a class without its lines.** `get_class`
   answers an outside user with what it needs to work
   with documents: the class's name, label and description; each
   variable's name, type, label, description, whether it is required
   and its list of values; each state with its label and description;
   and each transition with its name, label, description, from and to.
   It leaves out `access`, every guard, `rules`, the formulas of
   computed variables and the design records, and `definitions` answers
   an outside user the same for each version. `get_table` answers a
   table's columns without its rules. `get_action`,
   `list_actions`, `get_inlet` and `list_inlets` refuse an outside user
   with `forbidden`. This amends ADR-0051, item 4, for outside users
   alone. A class still holds no secret from the company.

5. **`whoami` says it.** The user carries `outside: true`, and the
   answer says in words what that means: "answers people outside the
   company: refusals in the class's words, classes without their
   lines". So an agent knows to speak plainly too.

6. **Nobody else hears anything new.** A user that is not outside gets
   every refusal and every definition as today. The server's log keeps
   the code of every refusal, as today. Whoever must know why an
   outside user was refused is a designer, who reads the line in the
   class.

The worked case, whole. The class:

```json
{
  "name": "Complaint",
  "label": "Complaint",
  "description": "A customer's complaint, from its arrival to its close.",
  "variables": {
    "customer":   {"type": "text", "label": "Customer", "required": true},
    "subject":    {"type": "text", "label": "Subject", "required": true},
    "resolution": {"type": "text", "label": "Resolution"}
  },
  "states": {
    "initial": "received",
    "list": ["received", "escalated", "closed"],
    "final": ["closed"],
    "labels": {"received": "Received", "escalated": "Escalated", "closed": "Closed"}
  },
  "transitions": [
    {"name": "escalate", "from": "received", "to": "escalated", "label": "Escalate",
     "description": "Hands it to a senior handler."},
    {"name": "resolve", "from": "escalated", "to": "closed", "label": "Resolve",
     "description": "The senior handler closes it."}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"everyone\")",
    "update": "INGROUP(\"service_desk\") AND STATE() = \"received\"",
    "transition": {
      "escalate": "INGROUP(\"service_desk\")",
      "resolve":  "INGROUP(\"managers\")"
    }
  }
}
```

The users: `desk-agent`, in `service_desk`, and `phone-agent`, in
`service_desk` with `outside: true`. Each sends the same command for
an escalated complaint:

```json
{"command": "transition", "class": "Complaint", "id": "C-7", "transition": "resolve"}
```

`desk-agent` is answered as today:

```json
{"error": {"code": "forbidden",
           "message": "desk-agent may not take resolve from escalated",
           "hint": "the rule of resolve: INGROUP(\"managers\")",
           "path": "/access/transition/resolve"}}
```

`phone-agent` is answered:

```json
{"error": {"code": "forbidden",
           "message": "Resolve is not open to this caller while the Complaint is Escalated. The senior handler closes it."}}
```

## The owner's words, and what is the writer's

The owner's: that an agent talking to external clients must not hand
them Fado's internals such as `INGROUP()`, which is fine for designers
and internal users; that this comes before 1.0; and, for later, that
the call and not the agent carries the right to a customer's data,
with Fado verifying and the channel starting the check.

The writer's, each his to strike:

- item 1: the word `outside`, on the user and not on a key; that an
  outside user holds no system group;
- item 2: which refusals lose their hint (`forbidden`, `guard_false`)
  and that every other hint stays;
- item 3: the words, the caller's id left out, the description added;
- item 4: that an outside user reads classes and tables without their
  lines and is refused actions and inlets, which amends ADR-0051;
- item 5: the member in `whoami` and its words.

## Ruled by the owner

On 2026-12-18 the owner accepted the record whole: no item was struck.

## Details settled while building

- **The word is kept in a table of its own**, `fado_user_outside`, one
  row for each user that talks to outsiders, beside the users' tables
  and made when a database is opened. Consequences said one column on
  the users table; a table of its own changes no table there is, so a
  database made before opens as it is, as the addresses of ADR-0118
  are kept.
- **Who carries it.** `Principal.Outside` comes from the user's record
  for a key, a pass, a session on the server's pages and an inlet. An
  agent a person connected acts with that person's word, as it acts
  with the person's groups (ADR-0071, item 5). A host program that says
  itself who is calling may set it too, and the engine words the
  refusals of the class's lines for it alike.
- **Where the words are made.** A refusal by the class's lines is made
  plain where it is made: the rule to make, change, delete or see a
  document, a transition's rule, a variable's write right, bringing a
  value again, a guard, and a transition the engine takes by itself
  ("Escalate is taken by the engine by itself, not by a caller.").
  Under every other `forbidden` and `guard_false` the command set takes
  the hint and the place away for an outside caller, which is item 2
  for every door. In the transitions that `transitions`, `preview` and
  `waiting` answer, a refused transition carries the plain message; one
  that is not refused carries none, as before.
- **What an outsider reads of a class.** A transition nobody takes by
  name, a timed one without a name and an automatic one, is left out
  with the rest of the engine's work. `definitions` answers each
  version's number and when it was made; who made it, the import and
  who removed it go.
- **A command holds 13 members**, one more, for `create_user`: 24 bytes
  more on each command, no allocation more.

## Ways not taken

- **Hints only for designers and administrators, for every user.** An
  agent inside the company learns its fix from the hint, which is what
  a refusal is for. One kind of caller needs plain words, not all.
- **A member each command sends, `plain: true`.** The model would
  choose it. An administrator decides once, on the user.
- **On the key.** Each key speaks for its user. An outside agent is a
  user of its own already, as `elevenlabs` was.
- **The prompt alone.** It is advice; the engine is the guarantee.

## Consequences

- **Storage:** one table more, `fado_user_outside`, empty in every
  database there is (see Details settled while building).
- **The command set:** `create_user` and `set_user` take `outside`;
  `whoami`, `get_user` and `list_users` answer it. A refusal's members
  are unchanged: `hint` and `path` were already left out when empty,
  so a client that branches on `code` and `variable` sees no change.
- **The class format and the bytecode are unchanged.**
- **Studio's users screen** shows and sets the word, in Studio's own
  pull request: not done with this build.
- **The manual's chapters** on refusals and on users say it, and the
  agent's skill tells an outside agent to use the message as it comes.

## Left out

- **The right carried by the call.** A request made for a verified
  outsider, with a pass the channel carries in the door's `_meta`, is
  for a later record, after 1.0. A request made with such a pass will
  be answered plainly too, whatever its user.
- **What an outside user may read.** That is the class's read lines.
  A class that serves outsiders reads `customer_id = ACTINGFOR() OR
  INGROUP("sales")`, which is a way of writing classes and needs no
  record.
- **A sentence of the class's own for a refusal**, a word such as
  `refused` on a transition. It comes if descriptions prove not
  enough.
- **The caller's language.** A class's words in other languages exist
  (`define_words`, ADR-0068); which language an outside caller hears
  them in is for a later record.
- **`flow`, `count` and the other reads** stay as the class's lines
  make them.

## Performance

The words are made only when an outside user is refused, which is not
a hot path, and a class read by an outside user is a copy of the
definition without its lines. The transition commit passes one more
argument to its guard and asks one word on a refusal.

Measured on 2026-12-18 with the full gate (`make benchgate`, five
placements, five rounds) against main: no allocation more, bytes and
time within the limits. Medians, main and this build:

| Benchmark | main | built | |
|---|---|---|---|
| `Transition` | 50.74 µs | 50.70 µs | -0.1% |
| `ExecTransition` | 52.52 µs | 52.54 µs | +0.0% |
| `DoorTransition` | 59.62 µs | 59.75 µs | +0.2% |
| `TransitionAccess` | 51.36 µs | 51.34 µs | -0.0% |
| `Transitions10` | 4.55 µs | 4.55 µs | +0.1% |
| `WriteCheck` | 246.9 ns | 245.1 ns | -0.7% |
| `WhoIsCalling` | 102.0 ns | 98.1 ns | -3.8% |
