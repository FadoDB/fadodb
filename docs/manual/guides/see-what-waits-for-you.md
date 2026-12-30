# See what waits for you

"What waits for me?" is the first question a person asks at work, and
the first one they ask an agent. One command answers it over every
class at once: the documents that are not finished and that the person
may change or move on, the longest waiting first. It reads the lines
each class already has, who may read, who may change, who may take
each transition, and adds no rule of its own.

## The two classes

An expense names the people of each state in its update rule: its
author while it is a draft, the approvers once it is submitted. A
transition that has no rule of its own asks the update rule. The
rights of `submitted` leave the approvers the note and nothing else.

```json
{
  "name": "Expense",
  "title": "what",
  "variables": {
    "what":   {"type": "text"},
    "amount": {"type": "decimal", "scale": 2},
    "note":   {"type": "text"}
  },
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved", "rejected"], "final": ["approved", "rejected"]},
  "transitions": [
    {"name": "submit",    "from": "draft",     "to": "submitted", "guard": "amount > 0"},
    {"name": "approve",   "from": "submitted", "to": "approved"},
    {"name": "send_back", "from": "submitted", "to": "draft"}
  ],
  "access": {
    "read":   "CREATEDBY() = USER() OR INGROUP(\"approvers\")",
    "create": "INGROUP(\"staff\")",
    "update": "(STATE() = \"draft\" AND CREATEDBY() = USER()) OR (STATE() = \"submitted\" AND INGROUP(\"approvers\"))",
    "delete": "FALSE"
  },
  "rights": {"submitted": {"*": {"write": "FALSE"}, "note": {"write": ["approvers"]}}}
}
```

A request says who may take each transition. Its owner may change it,
and the rights close every value once it is sent; the approver it
names decides.

```json
{
  "name": "Request",
  "title": "what",
  "variables": {
    "what":     {"type": "text"},
    "total":    {"type": "decimal", "scale": 2},
    "owner":    {"type": "text", "default": "USER()"},
    "approver": {"type": "text", "index": true}
  },
  "states": {"initial": "draft", "list": ["draft", "sent", "bought", "refused"], "final": ["bought", "refused"]},
  "transitions": [
    {"name": "send",    "from": "draft", "to": "sent", "guard": "total > 0"},
    {"name": "approve", "from": "sent",  "to": "bought"},
    {"name": "refuse",  "from": "sent",  "to": "refused"}
  ],
  "access": {
    "read":   "owner = USER() OR approver = USER()",
    "create": "INGROUP(\"staff\")",
    "update": "owner = USER()",
    "delete": "FALSE",
    "transition": {
      "send":    "owner = USER()",
      "approve": "approver = USER()",
      "refuse":  "approver = USER()"
    }
  },
  "rights": {"sent": {"*": {"write": "FALSE"}}}
}
```

## What happened

Jan and Ola are in `staff`, Ann and Bob in `approvers`. All times are
in UTC.

<!-- what happened -->
| When | Who | Does |
|---|---|---|
| Monday 7 December, 9:00 | Jan | files the expense E-1, a taxi for 40.00, and leaves it a draft |
| Monday, 10:00 | Jan | files E-2, a hotel for 300.00, and submits it |
| Monday, 11:00 | Ola | files E-3, a lunch for 25.00, and submits it |
| Monday, 12:00 | Jan | files the request R-1, a desk for 900.00, names Ann and sends it |
| Tuesday, 9:00 | Ola | files R-2, a lamp for 60.00, names Bob and sends it |

## The command and its answer

On Tuesday at 10:00 Ann asks what waits for her. The command is
`waiting`, and its object may be empty:

```jsonc
{}
```

<!-- what waits for Ann -->
```jsonc
{
  "waiting": {
    "for": "ann",
    "count": 3,
    "classes": [
      {
        "class": "Expense",
        "count": 2
      },
      {
        "class": "Request",
        "count": 1
      }
    ],
    "documents": [
      {
        "class": "Expense",
        "id": "E-2",
        "title": "hotel",
        "state": "submitted",
        "version": 2,
        "since": 1796637600,
        "created_by": "jan",
        "change": true,
        "transitions": [
          {
            "name": "approve",
            "to": "approved",
            "enabled": true
          },
          {
            "name": "send_back",
            "to": "draft",
            "enabled": true
          }
        ]
      },
      {
        "class": "Expense",
        "id": "E-3",
        "title": "lunch",
        "state": "submitted",
        "version": 2,
        "since": 1796641200,
        "created_by": "ola",
        "change": true,
        "transitions": [
          {
            "name": "approve",
            "to": "approved",
            "enabled": true
          },
          {
            "name": "send_back",
            "to": "draft",
            "enabled": true
          }
        ]
      },
      {
        "class": "Request",
        "id": "R-1",
        "title": "desk",
        "state": "sent",
        "version": 2,
        "since": 1796644800,
        "created_by": "jan",
        "change": false,
        "transitions": [
          {
            "name": "approve",
            "to": "bought",
            "enabled": true
          },
          {
            "name": "refuse",
            "to": "refused",
            "enabled": true
          }
        ]
      }
    ],
    "more": false
  }
}
```

In Go the same question is `db.Waiting(ctx, fado.WaitingAsk{}, fado.As(ann))`.

## What the answer says

<!-- what a member says -->
| Member | What it says |
|---|---|
| `for` | whose the answer is: the caller, or whoever the caller acts for |
| `count` | how many documents wait in the classes asked |
| `at_least` | true when the engine stopped counting before the end, so that there may be more; left out otherwise |
| `classes` | each class in which something waits, in the order the classes were defined, with its `class`, its `app` when it belongs to one, its `count` and its own `at_least`; and under `agent`, by the name of the state, what the class asks an agent to do in the states in which a document of the page waits ([Give a state to an agent](a-state-an-agent-works.md)) |
| `documents` | the page asked for, the longest waiting first |
| `more` | true when documents follow the last one of the page |

And of each document:

<!-- what a document says -->
| Member | What it says |
|---|---|
| `class`, `id`, `title`, `state` | the document as it is now |
| `version` | its version, which a command that changes or moves it names, so that nobody decides on what is no longer there |
| `link` | the address it opens at for people, where the program that serves the database said where documents open |
| `since` | the moment it entered the state it is in, in seconds since 1970 |
| `created_by` | who made it |
| `change` | true when the person may change a value of it now |
| `in_person` | asked by somebody who acts for the person: true when a change of the document in its state is the person's alone ([Keep a step for the person](keep-a-step-for-the-person.md)), so that the one asking tells them rather than changes it. Each of its transitions says the same of itself, as `transitions` does |
| `transitions` | the transitions whose rule lets the person take them, in the order of the class, each as [`transitions`](../commands.md#transitions) answers it: its `name`, the state it leads `to`, `enabled`, whether its guard holds as the document stands, and where it does not, the `code` that says why |

`E-2` has waited longest, since Monday at 10:00, so it comes first. Ann
may change the note of the two expenses and approve them or send them
back. She may not change `R-1`, whose values the rights close, and she
may approve or refuse it. Every transition here is `enabled`: none has
a guard that does not hold.

## Who is told what

The same command, asked by each of the four on Tuesday at 10:00:

<!-- who is told what -->
| Who asks | The documents, the longest waiting first | Why |
|---|---|---|
| Ann | `E-2`, `E-3`, `R-1` | she is an approver, and `R-1` names her |
| Bob | `E-2`, `E-3`, `R-2` | he is an approver, and `R-2` names him |
| Jan | `E-1` | his draft is his to finish; `E-2` and `R-1` are with the approvers now |
| Ola | none | her expense and her request are both with somebody else |

## What "waits" means

A document waits for a person when all of this holds:

1. it is in a state that is not final;
2. the person may read it, by the read rule of its class;
3. the person may change it or move it:
   - **change**: the update rule lets them, and the write rights of the
     state leave them at least one value to set. `R-1` does not wait for
     Jan, its owner: the update rule names him and the rights of `sent`
     close every value;
   - **move**: a named transition leaves the state and its rule lets
     them, or the update rule where it has none.

The guard of a transition does not decide whether a document waits. A
guard is a condition on what the document holds, and it is often the
person's to meet: an amount to type, a note to give with a rejection.
An expense Jan files with no amount waits for him, and its `submit`
says `"enabled": false` with the code `guard_false` until he types
one. A request that may be approved only once three others agreed
waits for its approver from the day it was sent, with `approve` not
enabled yet.

That is what [`transitions`](../commands.md#transitions) answers for
one document and what a [`set`](../commands.md#set) would be let
through for, asked of every document at once. The engine has no notion
of an approver, a deadline or a task beyond it: a class that wants a
document to wait for somebody says so in these lines, and
[Give each state its own editors](editors-per-state.md) shows how.

Three things are left out. A class without states stores no documents.
A transition the engine takes by itself waits for nobody. And the
classes of the engine's own app, `System`, keep the server and are no
process: they are answered only when the call names the app or one of
its classes.

## Asked for somebody else

A caller that acts for somebody is answered what waits for that one.
The member `for` says whose the answer is.

- **An agent a person connected**, Ann's Claude, is a user of its own
  that acts for Ann ([Let somebody act for a person](acting-for-somebody.md)).
  Asked what waits, it answers what waits for Ann: the rules are asked
  as Ann, a person with her groups. A transition whose rule asks for a
  person is therefore listed, though the agent itself would be refused
  it; `transitions` says what the agent may take.
- **A substitute**, Bob acting for Ann with `"for": "ann"`, is answered
  what waits for Ann too.

Either is shown only the documents it may read itself, and counts no
other. A substitution for some classes answers for those classes.

A database opened by a program that says itself who is calling keeps
no users, and does not know the groups of anybody but the caller:
there a call for somebody else is refused with `not_supported`, and
the program asks as that person.

## A page, a class, an app

`limit` says how many documents to answer, 50 when left out and 1,000
at the most, and `offset` how many to skip; `more` says that documents
follow. `class` asks one class and `app` the classes of one app:

```jsonc
{"class": "Request", "limit": 10}
```

Where every rule of a class is a condition over the document itself,
the store counts what waits in one statement for each state, however
many documents there are. A rule that looks into a table or another
class is asked of each document, for at most a thousand documents of a
state: past that the count is a lower bound, and `at_least` says so.
The same holds for a caller that asks for somebody else.

## What goes wrong most often

1. **Reading every class to find out.** An agent that lists the
   classes, reads each and queries each makes two calls a class. This
   is one call.
2. **Expecting a document nobody is named on.** A document whose state
   lets nobody change it and whose transitions name nobody waits for
   no one, and no answer lists it. [`flow`](see-where-documents-wait.md)
   shows it standing in its state.
3. **Expecting `due`.** [`due`](../commands.md#due) lists what a commit
   would move by itself, a timer that has come. What waits for a
   person is here.
4. **Reading a transition as open.** A transition listed is one the
   person's rule lets them take; `enabled` says whether its guard holds
   now. Read it before you say that something can be approved.
5. **Taking the agent's answer for the agent's own.** Asked by an agent
   a person connected, the answer is the person's. What the agent may
   do itself is what `transitions` and `preview` answer it.
