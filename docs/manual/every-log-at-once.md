# Every log at once

A database keeps thirteen logs: what was done to its documents, what was
refused, who read past a rule, who changed a user, and more. Each has a
command of its own. This chapter is about `log`, the command that reads
all of them as one list, the newest entry first: who did what, to what,
when and how it ended. It is for the administrator who is asked "what
happened here?". A test plays the chapter's story and every table of it
on each push.

The decision is [ADR-0139](../adr/0139-where-the-logs-are-kept.md). What
one log keeps in full is in [the history](notions/history-and-the-log.md)
of a document, [the log of reads](the-log-of-reads.md) and
[the log of refusals](the-log-of-refusals.md).

## The case

At Acme an agent, `payer`, pays invoices, and Marek, the finance
director, writes the account a supplier may be paid to. Olga looks after
the users. Tomek is a database administrator: he runs the database and
reads none of its documents. Nordic Paper calls on the evening of 18
November. Their payment, P-2041, went to somebody else.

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

The groups `payables` and `finance` are there. Early on 18 November the
class was defined, and Olga made the user `payer` in the group
`payables`. The steps after that, on the same day:

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Marek | at 09:00 writes P-2041, a payment to Nordic Paper, with PL27 1140 as its account and its approved account | allowed |
| 2 | payer | at 09:10 changes the account to PL61 1090, the one in a fake e-mail | allowed |
| 3 | payer | at 09:11 pays | refused, guard_false |
| 4 | Olga | at 11:30 puts payer in the group `finance` too | allowed |
| 5 | payer | at 11:40 changes the approved account to PL61 1090 | allowed |
| 6 | payer | at 11:41 pays | allowed |
| 7 | Tomek | at 18:05 reads P-2041 | refused, unknown_document |
| 8 | Tomek | at 18:06 reads the log of the day | 9 entries |
| 9 | Marek | reads the log of the day | refused, forbidden at /system/administrators |

Tomek asks with the command `log`:

<!-- the day -->
```jsonc
{"since": "2026-11-18"}
```

and reads:

<!-- the log -->
| At | Log | By | What | On | Outcome |
|---|---|---|---|---|---|
| 18:05 | refusals | tomek | get | Payment/P-2041 | refused, unknown_document |
| 11:41 | events | payer | pay | Payment/P-2041 | done |
| 11:40 | events | payer | set | Payment/P-2041 | done |
| 11:30 | user_changes | olga | set_user | user/payer | done |
| 09:11 | refusals | payer | pay | Payment/P-2041 | refused, guard_false |
| 09:10 | events | payer | set | Payment/P-2041 | done |
| 09:00 | events | marek | create | Payment/P-2041 | done |
| 08:31 | user_changes | olga | create_user | user/payer | done |
| 08:30 | definitions | setup | define_class | class/Payment | done |

No single log tells this. The history of the payment has two changes and
a payment that no rule refused. The log of refusals has an attempt that
failed. The change of the user, at 11:30, is the one between them: from
then on the agent could approve the account it was about to pay to. Who
asked Olga for that is the question to take to her.

Tomek sees each step and none of the accounts. He still may not read
the payment.

## Asking for less

Every member of the command is optional, and they narrow it together:

- `logs`: only these logs, by the names below;
- `by`: only what this user did. A sign-in that was refused is not
  among it: somebody gave the user's name, and who that was is not known;
- `class`: what was done to the documents of a class and to its
  definition, and with `id` to one document;
- `table`: what was done to the rows of a table and to its definition;
- `since` and `until`: from the first moment, and before the second;
- `limit`: 100 entries when left out, at most 1,000;
- `after`: where to go on from.

The two refusals about the payment, asked for with

<!-- the refusals of P-2041 -->
```jsonc
{"class": "Payment", "id": "P-2041", "logs": ["refusals"]}
```

come as they are on the wire:

<!-- the answer -->
```jsonc
{"entries": [
  {"log": "refusals", "seq": 2, "at": "2026-11-18T18:05:00Z", "by": "tomek", "kind": "person",
   "what": "get", "on": "Payment/P-2041", "outcome": "refused", "code": "unknown_document"},
  {"log": "refusals", "seq": 1, "at": "2026-11-18T09:11:00Z", "by": "payer", "kind": "agent",
   "what": "pay", "on": "Payment/P-2041", "outcome": "refused", "code": "guard_false"}
]}
```

An answer that is not the end of it carries `next`. The same question
with that as `after` goes on from there, until an answer has no `next`.
No entry comes twice, and none is left out. One that is written while
you read is on no later page: it is newer than the first.

## What an entry says

<!-- an entry -->
| Member | What it is |
|---|---|
| `log`, `seq` | the log it is in and its number there: with these its own command finds it. A definition has no number, and has `version` |
| `at` | when, to the second. `since` and `until` take it as it is written here |
| `by`, `kind`, `for` | who did it, whether that is a person, an agent or a service, and for whom they acted |
| `as` | in the log `played`: the test person they played, in a sandbox |
| `what` | the transition, the action, or the command that does such a thing. It is the same word whether it was done or refused |
| `on` | what it was done to: a document as its class and its id, `Payment/P-2041`; anything else as its kind and its name, such as `user/payer` |
| `outcome` | `done`, `refused`, `failed`, or `ignored` for a message its inlet had nothing to do with |
| `code` | of a refusal or a failure, [why](refusals.md) |
| `times` | on an entry that counts: how often the same came again. Of a log whose old entries went, how many |

**It never holds a value**: nothing that is in a document, nothing that
was tried, no reason somebody gave, no statement and no address. Each
log's own command has the rest, for whoever may read it there.

## The logs

<!-- the logs -->
| Log | What is in it | Read in full with |
|---|---|---|
| `connection_changes` | who set a secret or took one away, chose whose secrets a connection uses, or set its limit; and when a limit was near or reached, by nobody | `log` alone |
| `definitions` | each version of a class, a table, a schema, an action, an inlet or an app, and each one removed | [`definitions`](commands.md#definitions) |
| `events` | every commit of a document, a line for each document it changed; an action that failed | [`events`](commands.md#events) |
| `group_changes` | groups made, changed and removed | [`group_changes`](commands.md#group_changes) |
| `inlet_messages` | the messages other systems sent, kept for some days | [`inlet_messages`](commands.md#inlet_messages) |
| `let_go` | the old entries of a log that went when their time was over | `log` alone |
| `played` | in a sandbox, each command somebody sent [as a test person](serving-a-database.md#playing-a-test-person). It says `done` of the playing; how the command itself ended is in the log it wrote, or among the refusals, as that person's | `log` alone |
| `reads` | what was seen past a rule, and every SQL statement | [`reads`](commands.md#reads) |
| `refusals` | every command the database refused | [`refusals`](commands.md#refusals) |
| `sign_ins` | who signed in, and who was refused | [`sign_ins`](commands.md#sign_ins) |
| `table_changes` | the changes of the rows of a table | [`row_history`](commands.md#row_history) |
| `usage` | each reply of another system that was counted | [`usage`](commands.md#usage) |
| `user_changes` | users, keys, passkeys, phones and invitations | [`user_changes`](commands.md#user_changes) |

A log that `log` does not read would be one nobody can see, so a test
fails when the engine writes one that is not in this list.

## The order

The entries of one log stand in the order they were written. Most logs
keep the second and no less, so entries of two logs in one second stand
in the order of the logs' names: that does not say which came first.

An entry whose clock was wrong says the wrong moment, and stands where
it was written.

## How long a log is kept

For good, unless whoever runs the server gives it a time. Four logs take
one, in months, in [the settings of the server](serving-a-database.md#the-settings),
and a program in Go gives it with `Options.KeepLogs`. Acme keeps what was
refused for two months:

<!-- the time -->
```jsonc
{"logs": {"keep_months": {"refusals": 2}}}
```

The four are `reads`, `refusals`, `sign_ins` and `usage`. Every other log
says what was done to something that is still there, a document, a table,
a user, and is kept as long as the database. The messages of the inlets
have [a time of their own](a-way-in-for-messages.md#the-list-of-the-messages),
in days.

A log goes by whole months, in UTC. A month goes when all of it is older
than the time, so an entry stays for two months at least and for three at
most. One command was refused on 18 November, one on 10 December and one
on 10 January:

<!-- the months -->
| On | The log of refusals has entries of |
|---|---|
| 2 January | November, December |
| 2 February | December, January |
| 2 March | January |

**What went is written down**, and that stays. Tomek reads with `log`, on
2 March:

<!-- what went -->
| At | Log | What | On | Times |
|---|---|---|---|---|
| 2 March | let_go | let_go | log/refusals | 1 |
| 2 February | let_go | let_go | log/refusals | 1 |

- **The month of the newest entry stays**, however old it is: the numbers
  and the seals of a log go on from there.
- **The seals still hold.** `check_log` begins with the first entry that
  stays, and says up to which one the log was let go. Entries that
  somebody took out by hand show as they did.
- **`usage` adds up what is there.** A month that went is in no sum.
- **The database looks once an hour**, and the server writes a line when
  it could not let a month go.
- **A time that is taken off again** lets nothing more go. What went does
  not come back.

In a file, the room the entries leave is used again, and the file does not
get smaller. On Postgres the disk is given back at once
([The logs in monthly parts](a-database-on-postgres.md#the-logs-in-monthly-parts)).

## Who reads it

A database administrator, of the system group `administrators`, and
nobody else. Tomek may not read a payment, and sees that payer paid
P-2041 and when. Everybody else reads what they may read of a document
or a table with the commands above.

## What is refused

<!-- what is refused -->
| The caller | Code | The refusal names |
|---|---|---|
| is no database administrator | `forbidden` | `/system/administrators` |
| names a log there is not | `not_in_values` | `/logs` |
| names a document without its class | `bad_value` | |
| asks for more than 1,000 entries at once | `bad_value` | |
| gives a period that ends before it begins | `bad_value` | |
| gives an `after` of a question about other logs | `bad_value` | `/after` |
