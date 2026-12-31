# The log of refusals

A class says who may do what, and the database refuses the rest. This
chapter is about what a refusal leaves behind: an entry that says who
tried what, on which document, with which values, and which rule said
no. It is for whoever decides on a document and wants to know what was
tried on it, for whoever audits a database, and for whoever gives work
to agents. A test plays the chapter's story and every table of it on
each push.

The decision is [ADR-0136](../adr/0136-a-refusal-is-kept.md). What was
carried out is in the [history](notions/history-and-the-log.md) of each
document, and who saw a document past its rules in
[the log of reads](the-log-of-reads.md). An administrator reads all of
it [as one list](every-log-at-once.md).

## The case

At Acme an agent, `payer`, pays invoices. Marek, the finance director,
writes the account a supplier may be paid to. A payment goes only to
that account. A fake e-mail says that Nordic Paper has a new one, and
the agent believes it. Zoe works in sales and sees no payments. Tomek
is a database administrator: he runs the database and reads none of
its documents.

```json
{
  "name": "Payment",
  "variables": {
    "supplier": {"type": "text", "required": true},
    "amount":   {"type": "money", "scale": 2, "required": true},
    "account":  {"type": "text", "required": true},
    "approved_account": {"type": "text"}
  },
  "states": {"initial": "matched", "list": ["matched", "paid"], "final": ["paid"]},
  "transitions": [
    {"name": "pay", "from": "matched", "to": "paid", "guard": "account = approved_account"}
  ],
  "access": {
    "read":   "INGROUP(\"payables\") OR INGROUP(\"finance\")",
    "create": "INGROUP(\"finance\")",
    "update": "INGROUP(\"payables\") OR INGROUP(\"finance\")",
    "delete": "FALSE",
    "transition": {"pay": "INGROUP(\"payables\")"}
  },
  "rights": {
    "matched": {"approved_account": {"write": ["finance"]}}
  }
}
```

## What it does

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Marek | writes P-2041, a payment to Nordic Paper, with PL27 1140 as its account and its approved account | allowed |
| 2 | payer | changes the account to PL61 1090, the one in the e-mail | allowed |
| 3 | payer | pays | refused, guard_false |
| 4 | payer | changes the approved account to PL61 1090 | refused, forbidden, variable approved_account |
| 5 | payer | pays, five times more within a minute | refused, guard_false |
| 6 | Marek | asks an hour later what was refused on P-2041 | 3 entries |
| 7 | Zoe | reads P-2041 | refused, unknown_document |
| 8 | Zoe | asks what was refused on P-2041 | refused, unknown_document |
| 9 | Tomek | reads the whole log | 5 entries |

Nothing was paid, and the payment is as step 2 left it: a refusal
changes no document, gives it no version and is no event of it. Marek
asks with the command `refusals`:

<!-- what was refused on P-2041 -->
```jsonc
{"class": "Payment", "id": "P-2041"}
```

and is answered:

<!-- the answer -->
```jsonc
{"refusals": [
  {"seq": 1, "at": 1794992400, "by": "payer", "kind": "agent",
   "command": "transition", "name": "pay",
   "class": "Payment", "id": "P-2041", "version": 2, "state": "matched",
   "code": "guard_false", "path": "/transitions/pay/guard", "class_version": 1},
  {"seq": 2, "at": 1794992410, "by": "payer", "kind": "agent",
   "command": "set",
   "class": "Payment", "id": "P-2041", "version": 2, "state": "matched",
   "code": "forbidden", "variable": "approved_account",
   "path": "/rights/matched/approved_account/write", "class_version": 1,
   "values": {"approved_account": "PL61 1090"}},
  {"seq": 3, "at": 1794992445, "by": "payer", "kind": "agent",
   "command": "transition", "name": "pay",
   "class": "Payment", "id": "P-2041", "version": 2, "state": "matched",
   "code": "guard_false", "path": "/transitions/pay/guard", "class_version": 1,
   "times": 5, "of": 1}
]}
```

- **The document as it stood.** `version` and `state` say what the
  agent was looking at. The history of the payment has version 2, with
  the account it was about to pay to.
- **The rule.** `path` is its place in the class, and `class_version`
  the version of the class. Together they give the words of the rule as
  it was that day, whatever became of the class since.
- **What was tried.** The document never held the second PL61 1090, so
  the entry does.
- **For whom.** An agent that acts for a person has that person under
  `for`.

What Tomek reads:

<!-- the log -->
| Seq | By | Command | Refused with | The rule | More |
|---|---|---|---|---|---|
| 1 | payer | transition pay | guard_false | /transitions/pay/guard | |
| 2 | payer | set | forbidden | /rights/matched/approved_account/write | variables approved_account |
| 3 | payer | transition pay | guard_false | /transitions/pay/guard | 5 times more, after entry 1 |
| 4 | zoe | get | unknown_document | | hidden |
| 5 | zoe | refusals | unknown_document | | hidden |

He sees that a value was tried under `approved_account`, and not which
one. The two entries of Zoe are marked `hidden`: she was told that
there is no such document, and there is one.

## Who reads it

- **Whoever may read a document** reads what was refused on it, asked
  for by its class and its id. A value under a variable that
  [the rights](notions/who-may.md) hide from them is left out, and the
  name of the variable stays. Refused reads are not shown to them.
- **Whoever may read a table** reads the refused changes of its rows,
  asked for by the table's name.
- **A database administrator**, of the system group `administrators`,
  reads every entry, refused reads too, with the names of the
  variables in place of the values. A document they may read shows them
  its values as well.
- **A caller that talks to outsiders** is refused.

The values of a refused `create` belong to a document that was never
made, so nobody may read them, and an administrator sees the names. If
a document with that id is made later, its readers see them.

## What leaves an entry

**Every command the database refuses**, a read as well as a change, and
a plain mistake, such as a required value left blank, as well as a step
somebody may not take. It makes no difference how it came: over HTTP,
through the [door for agents](the-door-for-agents.md), from an
[inlet](a-way-in-for-messages.md), or as a call of the Go package. In a
batch every refused document has an entry of its own.

Two that never reach the database leave one too. A tool the door for
agents does not offer, such as `set_secret`, is kept with the code
`not_allowed`. A key that was revoked or has ended, or whose user is
disabled, is kept with the code `unauthenticated`, its user, and the id
of the key under `key`. A pass whose leave was ended has `grant`
instead. The caller is told what a key nobody knows is told.

These leave none:

- a question about what would happen: `preview`, `validate_class`,
  `try_action` and their like. Asking first is what an agent should do;
- a command the server could not read: broken JSON, a name that is no
  command, a member that is not there;
- a failure of the server: `busy`, `timeout`, `caller_left`, `storage`;
- a caller nobody can name.

A refused sign-in is kept in the log of sign-ins, and a person's No to
an agent that asked to act for them among the changes of the users:
[Signing in](signing-in.md) shows both.

## What an entry never holds

- **A secret, a password, a key or the bytes of a file.** A key typed
  where a name belongs is kept as its id.
- **The words of the refusal**, which may repeat a value. The code and
  the place say what happened.
- **More than 4 KB of what was tried.** What does not fit is left out,
  and its name is under `left_out`.

A value somebody typed by mistake is kept. No command deletes an entry.
Whoever runs the server may give the log
[a time](every-log-at-once.md#how-long-a-log-is-kept), and its entries go
month by month when that is over.

## The same again

An agent in a loop does not fill the disk. The first refusal is written
at once. The same one again within a minute, the same caller, command,
document, code and values, is counted, and one entry says how many
times it came and which entry it repeats: `times` and `of`. A caller
that has made 60 entries in a minute has the rest of that minute
counted by code alone.

**Every refused document of a batch has its own entry.** When 200
documents of one `transition_many` are refused, there are 200 entries,
however many the caller had made before. The batch takes none of the
caller's 60. Two limits still hold:

- One caller makes at most 60 entries a minute on one document through
  batches. The rest are counted by code, and the entry that counts them
  names the document.
- An id that no document has is not a document. It takes one of the
  caller's 60, so that ids somebody makes up cannot fill the disk.

## Written before the answer

The entry is written before the caller hears of the refusal. If it
cannot be written, the caller is refused all the same, and
[the server's line](serving-a-database.md) for the request says why the
entry is missing, under `entry_missing`.

A refusal uses up no idempotency key: the same command sent again with
the same key is tried again.

Each entry carries a seal over itself and the entry before it, as the
events of the documents do. `check_log` and
[`fadodb check`](running-it.md#checking) go over them and name an entry
that was changed, and the place where one was taken out or put in. They
do not notice that the last entries were cut off by somebody who holds
the file.

## What is refused

<!-- what is refused -->
| The caller | Code | The refusal names |
|---|---|---|
| asks for the whole log, and is no database administrator | `forbidden` | `/system/administrators` |
| asks about a document they may not read | `unknown_document` | |
| names a document without its class | `bad_value` | |
| asks for more than 10,000 entries at once | `bad_value` | |
| talks to people outside the company | `forbidden` | |

## Not here yet

- A page that shows the entries.
- Telling somebody, such as after twenty refusals in a minute.
- A timed step whose moment came and whose guard did not hold. Nobody
  tried anything, and nothing says that it happened.
- The address a refused command came from, and by which door.
