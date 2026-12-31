# Serving a database

A program of your own reaches a database by opening it. Everybody
else reaches it through a server: `fadodb serve` holds one database
and answers many callers over HTTP, each of whom proves who it is with
a key. This chapter is the reference for the server and for the three
commands that come before it. A test plays what stands here on each
push.

What the server does not do yet is listed at the end.

## From nothing to a server

Four commands, on the machine that will hold the database.

```
fadodb init acme.fado
fadodb user add olga --kind person --system administrators --db acme.fado
fadodb key new olga --label laptop --db acme.fado
fadodb serve acme.fado
```

| Command | What it does |
|---|---|
| `fadodb init acme.fado` | makes an empty database, closed to every user of the machine but the one who made it. A database is made by this command and by no other: the server refuses a file that is not there |
| `fadodb user add olga …` | makes the first user, Olga, a person among the administrators |
| `fadodb key new olga …` | makes a key for Olga and prints it, once. The database keeps a hash of the key and cannot show it again; a key that is lost is replaced |
| `fadodb serve acme.fado` | serves the database, on this machine only, at `127.0.0.1:8080` |

The second and the third need no key. Whoever holds the database on
their own machine already holds everything in it, and the database
records what they change as made on the machine, by no user. They are
how the first administrator comes to be, and the way back in when
every administrator has lost their key.

From here on Olga keeps the users through the server, with her key:
`create_user`, `create_key` and the other commands of
[Users, groups and keys](commands.md#users-groups-and-keys).

## Calling it

A caller sends a command to the address that ends in its name, with
its key:

```
POST http://127.0.0.1:8080/v1/whoami
Authorization: Bearer fado_7GQ2M4XK0P_3ZD9…
Content-Type: application/json

{}
```

```jsonc
{"user": {"id": "olga", "kind": "person", "name": "Olga Nowak",
          "groups": [], "system_groups": ["administrators"], "disabled": false}}
```

[The commands](commands.md) lists every command, how a command is sent
[over HTTP](commands.md#over-http), and the addresses of
[the files](commands.md#files-over-http). A request without a key the
database knows is refused with `unauthenticated`, and nothing of it is
read.

One command is answered with a reply that stays open: `subscribe`, the
[stream of changes](the-stream-of-changes.md). A caller that waits for
something to happen, such as an agent that works the invoices that
enter review, asks once and is told of every event it may read of, as
each is written.

## Where it listens

| Flag | What it says | When it is not given |
|---|---|---|
| `--listen ADDR` | where the server listens, such as `127.0.0.1:8080` or `:8443` | `127.0.0.1:8080`, which only this machine reaches |
| `--tls-cert FILE`, `--tls-key FILE` | the certificate the server shows, and its key | the server sends in the clear |
| `--plain-http` | the server may listen beyond this machine without a certificate, because something in front of it encrypts: a proxy, or the network of a container | it may not |
| `--settings FILE` | [the settings](#the-settings): what the actions of the database may call, and how much the server takes on | the actions call no host, and the limits are the usual ones |
| `--secrets-dir DIR` | the directory that holds [the secrets](#the-secrets) of the connections | a secret is read from the environment |
| `--pages DIR` | the folder of a face, whose files the server hands out at its own address: [the pages of a face](#the-pages-of-a-face); a `conversation.html` in it is the page the door for agents shows a document on, inside an agent's conversation ([A document shown in the conversation](the-door-for-agents.md#a-document-shown-in-the-conversation)); a `links.json` says where a document opens ([Where a document opens](#where-a-document-opens)) | the server hands out no page but those where people sign in |
| `--sql-reader ADDR` | for [a database on Postgres](a-database-on-postgres.md#the-read-only-sql-command-needs-a-second-user): the address of the second user of Postgres that the `sql` command reads as | on Postgres the `sql` command answers `not_supported`; a file needs none |

- **A key never travels in the clear by accident.** A key goes with
  every request. So the server refuses to start when it would listen
  beyond this machine without a certificate, unless `--plain-http`
  says that it may. Leaving a flag out never puts a key on the
  network.
- **Told nothing, it is safe**: this machine only.

## The settings

What does not fit a flag is in one JSON file that the operator writes,
the person who runs the machine. The server is given it with
`--settings`:

```
fadodb serve acme.fado --settings settings.json --secrets-dir /run/secrets/fadodb
```

<!-- the settings -->
```jsonc
{
  "outbound": {
    "hosts": ["hooks.acme.example"],
    "connections": {
      "slack": ["slack.com"],
      "books": ["books.acme.internal:8443"]
    }
  },
  "limits": {
    "request_bytes": 16777216,
    "command_seconds": 30,
    "commands": 64,
    "streams": 256
  }
}
```

<!-- the members of the settings -->
| Member | What it says | When it is not given |
|---|---|---|
| `outbound.hosts` | the hosts a request without a connection may go to | none |
| `outbound.connections` | the connections a definition may name, each with the hosts its requests, and so its secrets, may go to | none |
| `outbound.request_seconds` | how long one request of an action may wait for its answer, in seconds, at most 600; it may have a fraction. A model asked a question often needs a minute ([Asking a model](../actions.md#asking-a-model)) | 10 |
| `outbound.lent` | the connections [the server's secrets are lent for](#a-connection-whose-secrets-you-lend), each one of `outbound.connections`; it needs `--secrets-dir` | none |
| `outbound.usage.NAME.with` | the connection that NAME is counted with, at the same rates and up to the same limit ([One limit for several connections](#one-limit-for-several-connections)). Nothing else stands beside it | NAME is counted on its own |
| `outbound.usage.NAME.what` | on the connection NAME, the path in a reply to the name of what was used, such as the model ([What the requests used](#what-the-requests-used)) | what was used has no name |
| `outbound.usage.NAME.counts` | on the connection NAME, the path in a reply to each number to count, by the name it is counted under; from 1 to 20 | the replies on NAME are not counted |
| `outbound.usage.NAME.total` | the counts that [a limit in counts](#a-limit-for-the-month) adds up | all the counts |
| `outbound.usage.NAME.cost` | what a reply on NAME costs when it came for the server's secrets: `name`, `per`, `size` and `rates` ([What a reply costs](#what-a-reply-costs)) | the replies on NAME have no cost |
| `outbound.usage.NAME.limit` | how much a month may use on NAME with the server's secrets, in the cost, or in the counts without one, until an administrator sets another limit ([A limit for the month](#a-limit-for-the-month)) | none until an administrator sets one |
| `outbound.usage.NAME.most` | the highest limit anybody may set for your secrets on NAME, which holds where none is set ([What you allow and what is included](#what-you-allow-and-what-is-included)) | an administrator sets any limit |
| `outbound.usage.NAME.included` | how much of a month on NAME you include, told to administrators; nothing stops at it | nothing is said of it |
| `limits.request_bytes` | the largest request, in bytes | 16777216, which is 16 MiB |
| `limits.command_seconds` | how long one command may run, in seconds; it may have a fraction | 30 |
| `limits.commands` | how many commands run at once | 64 |
| `limits.streams` | how many [streams of changes](the-stream-of-changes.md) are open at once | 256 |
| `inbound` | the server takes [messages from outside](a-way-in-for-messages.md), at the inlets of its database | it takes none |
| `inbound.message_bytes` | the largest message from outside, in bytes | 1048576, which is 1 MiB |
| `inbound.messages` | how many messages from outside are worked at once | 16 |
| `inbound.mail_domains` | the domains the server takes mail at for its inlets: a test email goes only to them ([Testing an inlet](a-way-in-for-messages.md#testing-an-inlet)) | none |
| `inbound.keep_days` | how many days the database keeps the list of the messages its inlets were sent ([The list of the messages](a-way-in-for-messages.md#the-list-of-the-messages)) | 30 |
| `logs.keep_months.LOG` | how many months the log LOG is kept, from 1 to 120: `reads`, `refusals`, `sign_ins` or `usage` ([How long a log is kept](every-log-at-once.md#how-long-a-log-is-kept)) | the log is kept for good |
| `url` | the address people reach the server at, from which its pages and their sessions are named ([Signing in](signing-in.md)) | people sign in on this machine only |
| `proxies` | the addresses of the proxies in front of the server, each an address or a range such as `10.0.0.0/8`: from them, a sign-in's address is read in `X-Forwarded-For` ([Signing in](signing-in.md#the-settings)) | none: the caller is the address of the connection |
| `sessions.idle_hours` | how long a session holds unused, in hours, at most 8 | 8 |
| `sessions.days` | how long a session holds at most, in days, at most 30 | 30 |
| `grants.idle_days` | how long a client a person allowed holds with no pass renewed, in days, at most 30 ([Signing in](signing-in.md#connecting-a-client)) | 30 |
| `signon.NAME.issuer` | a company's sign-on: the address of the company's directory, of OpenID Connect ([Signing in](signing-in.md#a-companys-sign-on)) | no company sign-on |
| `signon.NAME.client_id` | the id the provider gave the server | none |
| `signon.NAME.label` | the words of its button | Sign in with NAME |
| `signon.NAME.company_emails` | the provider's e-mails are the company's own | false |
| `analytics.memory` | the most memory the analytical engine may take, as text such as `"4GB"` or `"512MB"`; only [a server built with the engine](#a-server-with-the-analytical-engine) takes it | 2GB |
| `analytics.threads` | how many threads the analytical engine uses | one for each core |
| `analytics.folder` | for a database on Postgres: the folder its copy is kept in, since nothing stands beside such a database | none: a database on Postgres then has no copy, and every question is answered by the store |
| `timezone` | the time zone of the database, by which the schedules of its classes go, as `"Europe/Warsaw"`; the database keeps it ([Following the clock](triggered-variables.md#following-the-clock)) | the database keeps the one it has, UTC when it was never given one |
| `notify.push` | `false` turns Send to the phone off: the server sends nothing to the push services, and its pages offer no phone ([Telling people](telling-people.md#the-server)) | the server sends to the phones people add |
| `notify.push_services` | the push services a phone may name, each written as a host of `outbound.hosts` is, in place of the usual four | Google's, Mozilla's, Apple's and Microsoft's |
| `notify.mail.from` | who the mails of Send mail are from: an address, or a name and the address in angle brackets, `"FadoDB at Acme <fado@acme.example>"` ([Telling people](telling-people.md#mail)) | the server sends no mail |
| `notify.mail.service` | the sending service the mails go through, `"mailersend"`; its key is the server's secret `key` of `mail` | none: give this or `notify.mail.smtp` |
| `notify.mail.smtp` | a mail server of your own the mails go through, with its port, `"smtp.acme.example:587"` | none |
| `sandboxes.most` | how many [sandboxes](#the-sandboxes-of-a-server) the server may make of its database, the first among them, from 1 to 100 | the server makes none |
| `sandboxes.url` | the address of each sandbox, with `{name}` once in the name of its host, `"https://{name}-acme.fado.example"`; needed when people reach the server from other machines | at `http://NAME.localhost` and the server's port, on this machine alone |
| `sandboxes.folder` | the folder their files are kept in | beside the database: `acme-sandboxes` for `acme.fado` |
| `notify.mail.user` | who the server signs in to that mail server as; the password is the server's secret `password` of `mail` | it does not sign in |

- **The settings are the operator's.** Where the server listens, what
  it may call and how much it takes on are decided by whoever runs the
  machine. None of it is kept in the database and no command changes
  it: Olga, an administrator of the database, cannot widen what the
  owner of the machine allowed.
- **A mistake is found when the server starts.** A member the file
  should not have, a member written twice, a limit that is no number
  above zero, a host that is none: the server names the file and what
  is wrong in it, and does not start.
- **The file is read once.** A change to it takes a restart. A secret
  does not.
- **A secret is never in the settings.**

## What its actions may call

Told nothing, the actions of a served database call no host. An action
that sends a request cannot be defined. One that came with the
database is not sent: it is tried again later, and after the last
attempt it is dead, with `outbound_off`.

The settings list the hosts. An entry is one of:

| Entry | What it allows |
|---|---|
| `slack.com` | that host, over https, on port 443 |
| `.slack.com` | every host under `slack.com`, and not `slack.com` itself |
| `books.acme.internal:8443` | that host on that port |
| `http://localhost:8080` | that host over http, not https |

- **A connection's secrets go only to that connection's hosts.** A
  definition that names the connection `books` sends its request, and
  the secrets of `books`, to the hosts listed for `books` and to no
  other. A request without a connection reads no secret and goes only
  to `outbound.hosts`.
- **A host inside the network is listed by its own name.** A host that
  only an entry such as `.slack.com` admits is refused when its name
  leads to an address inside the network.
- **A redirect is not followed**: it is the reply. A call has ten
  seconds, and its reply one megabyte.
- **What the settings do not list is refused when it is defined**, so
  an agent learns it at once: `unknown_connection` for a connection the
  settings do not have, `not_allowed` for an address outside the lists,
  and `not_supported` on a server whose settings list no host at all.

### An action that calls the books

Acme keeps its books in a service of its own, at
`books.acme.internal:8443`. When an order is sent, the database should
post an entry there and keep the number the books answer.

The operator lists the host of the books for a connection called
`books`:

<!-- the settings of the case -->
```jsonc
{
  "outbound": {
    "connections": {
      "books": ["books.acme.internal:8443"]
    }
  }
}
```

and puts the token of the books into the directory of secrets, as the
file `books/token`. Then Olga, with her key, defines the action. This
is the `definition` she sends with the command `define_action`:

<!-- the action -->
```jsonc
{
  "name": "books.post",
  "label": "Post an entry to the books",
  "params": {
    "amount": {"type": "number", "required": true}
  },
  "returns": {
    "entry": "text"
  },
  "connection": {"name": "books", "secrets": ["token"]},
  "request": {
    "method": "POST",
    "url": "\"https://books.acme.internal:8443/entries\"",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"},
    "body": {"amount": "amount"}
  },
  "result": {"entry": "JSONVALUE(BODY, \"entry\")"}
}
```

The definition names the connection and the secret, and never the
token itself. The class asks for the action in a rule:

<!-- the class -->
```jsonc
{
  "name": "Order",
  "variables": {
    "amount": {"type": "number", "required": true},
    "entry":  {"type": "text"}
  },
  "states": {"initial": "new", "list": ["new", "sent"]},
  "transitions": [
    {"name": "send", "from": "new", "to": "sent"}
  ],
  "rules": [
    {"on": "transition", "name": "send", "do": [
      {"action": "books.post", "args": {"amount": "amount"}, "into": {"entry": "entry"}}
    ]}
  ],
  "access": {
    "read":   "INGROUP(\"sales\")",
    "create": "INGROUP(\"sales\")",
    "update": "INGROUP(\"sales\")",
    "delete": "FALSE"
  }
}
```

The agent `sales-agent`, of the group `sales`, makes the order `o-1`,
of 250, and sends it. The commit queues the action,
the server sends `{"amount":250}` to the books with the header
`Authorization: Bearer` and the token, the books answer
`{"entry": "E-1"}`, and the server writes `E-1` into the order's
`entry`. [The outbox and the worker](the-outbox-and-the-worker.md) says
what happens when the books give no answer;
[docs/actions.md](../actions.md) says how a definition is written for
any service.

## The secrets

A secret, such as the token of the books, is never in the settings, in
a definition or on the command line. The server finds the secret
`token` of the connection `books` in one of two places:

<!-- where a secret is -->
| Place | Where |
|---|---|
| a file | `books/token` in the directory given with `--secrets-dir` |
| the environment | the variable `FADODB_SECRET_BOOKS__TOKEN` |

- **The file is looked for first**, then the environment.
- **A secret is read again for every request.** The operator replaces
  the file, and the next request carries the new token. The server is
  not restarted.
- **The names are those of the definition**, in small letters for the
  directory and the file, in capitals for the variable. The connection
  and the secret are joined by two underscores, which no name holds,
  so the variable of one connection is never the variable of another.
- **A file is read without the end of its last line**, and holds at
  most 64 KiB.
- **A secret that is in neither place is no answer.** The action is
  tried again later, like one whose service gives no answer, with the
  code `secret_unavailable` and words that name the file and the
  variable. After the last attempt it is dead, and an administrator
  sends it again once the secret is there.
- **A secret is in no line the server writes**, and in no answer: a
  preview of a request shows a mask where a secret goes.
- **Whether a secret is there** is in `list_inlets` and `list_actions`:
  `"secrets_there": [{"name": "token", "there": true}]` for each secret
  a part reads, asked again at every list, never with its value
  (ADR-0126).

### An administrator sets a secret

A server started with `--secrets-dir` lets a database administrator set
a secret with `set_secret`, so that a client who replaces a key at the
other system needs no operator:

```jsonc
{"connection": "books", "secret": "token", "value": "…"}
```

- **It writes the file** `books/token` in the directory, whole and in
  place of the old one, readable by the server's own user alone. The
  next request reads it.
- **The answer is `{}`.** No command answers a secret back.
- **The database keeps who set which secret and when**, never the
  value.
- **The connection is one an inlet or an action names**: another is
  refused with `unknown_connection`.
- **A secret the environment gives is the operator's**, and is refused
  with `conflict`: the file would shadow it, since the file is read
  first.
- **A directory the server cannot write**, such as one a container
  mounts read-only, refuses it with `storage`; the operator sets the
  secret there.
- **It is no tool of an agent.** The secret would stay in the agent's
  conversation; an agent reads whether a secret is there.
- A server without `--secrets-dir` refuses it with `not_supported`.

### A connection whose secrets you lend

You may run a server for an organisation and give it a key of your own,
for a model for example, so that its people start at once. Later the
organisation may want its own key, on its own account. Name the
connection under `outbound.lent`:

<!-- a connection lent -->
```jsonc
{
  "outbound": {
    "connections": {"claude": ["api.anthropic.com"]},
    "lent": ["claude"]
  }
}
```

The connection now has two sets of secrets, kept apart:

| Whose | Who sets it | Where |
|---|---|---|
| the server's | you, as any secret | `claude/key` in the directory of secrets, or the environment |
| the organisation's own | its administrator, with `set_secret` | `.own/claude/key` in the directory of secrets |

An administrator sets the own secret, then chooses it:

```jsonc
// set_secret
{"connection": "claude", "secret": "key", "value": "…"}
// set_connection
{"connection": "claude", "secrets": "own"}
```

- **The next request goes with the secrets chosen.** The server is not
  restarted. `{"secrets": "server"}` goes back to yours, at any time.
- **Yours is never written over.** On a lent connection `set_secret`
  sets the own secret, also when the environment gives yours.
- **The own secret is chosen once it is there.** Until then
  `set_connection` is refused with `secret_unavailable`.
- **A request never turns from one to the other by itself.** When the
  own secret is missing, or the service refuses it, the action fails
  and says so. Your key does not pay for it. This holds when you take
  the connection off `outbound.lent` too.
- **`list_connections` tells an administrator** which secrets each
  connection goes with, who chose them and when, and whether they are
  there. The database keeps every change.
- **An own secret is taken away** with `remove_secret`,
  `{"connection": "claude", "secret": "key"}`. While requests go with it
  this is refused with `conflict`: choose yours first. It never takes
  yours.
- **The own secrets are files.** A copy of the database does not hold
  them. If you copy the directory of secrets to the server whole, leave
  `.own` as it is.

## What the requests used

A service such as a model says in its reply what the answer used. Say
where, under `outbound.usage`, and the database counts it:

<!-- what is counted -->
```jsonc
{
  "outbound": {
    "connections": {"claude": ["api.anthropic.com"]},
    "usage": {
      "claude": {
        "what": "model",
        "counts": {
          "tokens_in": "usage.input_tokens",
          "tokens_out": "usage.output_tokens"
        }
      }
    }
  }
}
```

`what` and each of `counts` is a path into the body of the reply, as
`JSONVALUE` reads one. The names are yours. An administrator asks with
the command `usage`:

```jsonc
{"since": "2026-12-01", "until": "2027-01-01", "by": ["what", "user"]}
```

<!-- what usage answers -->
```jsonc
{"usage": [
  {"by": {"user": "ann", "what": "claude-opus-5-5"}, "calls": 12, "counts": {"tokens_in": 48210, "tokens_out": 6120}},
  {"by": {"user": "bob", "what": "claude-opus-5-5"}, "calls": 3, "counts": {"tokens_in": 9100, "tokens_out": 1045}}
]}
```

- **`by`** is any of `day`, `what`, `user`, `app`, `class`, `document`,
  `action`, `connection` and `secrets`, which is `own` or `server`.
  Without it there is one row for everything.
- **`since` is the first day** and `until` the day the period ends
  before, both in the time zone of the database.
- **Every reply is counted**, whichever action asked, in whichever
  class, and a trial with `try_action` too. An action needs nothing in
  its definition, so one that somebody adds tomorrow is counted.
- **`user` is the person.** What an agent asked for somebody is that
  person's. A step the clock takes is of whoever's change set the clock.
- **`app` is the app of the class whose rule asked**, or the one the
  rule's step names ([For which app](../actions.md#for-which-app)).
- **A reply with a status of 2xx is counted, and no other.** A request
  that is sent again is counted again, since it is used again. A reply
  whose answer the action refuses (`ok`) is counted.
- **A reply without the numbers is a call without counts.** You see it
  in `calls`. A batch, which is asked for in one request and answered
  later, is counted this way.
- **A server that is killed** between a reply and the row for it has
  one call it did not count.
- **The rows are kept.** The engine deletes none.

## What a reply costs

When you lend your secrets for a service that is paid for by use, say
what its replies cost. The engine knows no price: the rates are yours,
and stand in the settings alone. The figures here are invented.

<!-- what a reply costs -->
```jsonc
{
  "outbound": {
    "connections": {"model": ["model.example"]},
    "usage": {
      "model": {
        "what": "model",
        "counts": {
          "read": "usage.input_tokens",
          "written": "usage.output_tokens"
        },
        "cost": {
          "name": "points",
          "per": 1000,
          "size": ["read"],
          "rates": [
            {"what": "small", "each": {"read": 7, "written": 11}},
            {"what": "small", "over": 50000, "each": {"read": 13, "written": 17}},
            {"what": "small", "from": "2027-03-01", "each": {"read": 6, "written": 9}},
            {"what": "*", "each": {"read": 70, "written": 110}}
          ]
        }
      }
    }
  }
}
```

A reply of `small` that read 2,000 and wrote 500 costs 2 × 7 + 0.5 × 11,
which is 19.5 points. `usage` answers the cost among the counts, under
the name you gave it:

<!-- what usage answers with a cost -->
```jsonc
{"calls": 1, "counts": {"points": 19.5, "read": 2000, "written": 500}}
```

| Member | What it says |
|---|---|
| `name` | what the cost is called |
| `per` | how many of a number a rate is for; 1 when it is left out |
| `size` | the counts that add up to the size of a request, for `over` |
| `rates` | the rates, in any order |
| `what` | the name the reply gives, letter for letter; `*` is any name without a rate of its own |
| `each` | the rate of every count |
| `over` | the rate is for a request larger than this, and holds for the whole reply |
| `from` | the first day it holds, in the time zone of the database |

- **A new price is written down before its day.** The rates of a name
  with a later `from` replace all its earlier ones, those with `over`
  too.
- **A forgotten rate is found when the server starts.** It does not
  start when `*` is missing, or a rate leaves out a count. What is free
  has the rate 0.
- **The cost is worked out once**, when the reply is counted, and kept
  with it. Other rates change nothing that was kept.
- **Only what went with your secrets has a cost.** What went with the
  organisation's own is billed to them by the service.
- **Nobody is told the rates.** No command answers them, and a mistake
  in them is reported by its place, without the figure. Let the file of
  the settings be read by the server's own user alone:
  `chmod 600 settings.json`.

## A limit for the month

An administrator says how much a calendar month may use over a
connection that is counted, for each set of secrets:

```jsonc
// set_connection
{"connection": "model", "limits": {"server": 500, "own": 2000000}}
```

With your secrets the limit is in the cost, when you say what a reply
costs. With the organisation's own it is in the counts added up, those
of `total`. `null` takes a limit away.

- **At the limit nothing more is sent.** It holds for every action on
  the connection, whoever wrote it. The rest of the database works as
  before.
- **The work waits.** An action stays `pending` in the outbox, with the
  code `limit_reached`, and uses up none of its attempts. The later
  actions of its document wait behind it. `try_action` is refused.
- **It goes on by itself** when the limit is raised or taken away, when
  the other secrets are chosen, and when the next month begins.
- **Only a person sets a limit.** An agent is refused, also one that
  acts for an administrator.
- **A limit is passed by a little.** What a request uses is known from
  its reply, so the requests under way are finished and counted: four
  at most from the outbox.
- **You may give the first limit** for your secrets, with
  `outbound.usage.NAME.limit`. It holds until an administrator sets
  another.
- **`list_connections` tells an administrator** how much each limit is,
  in what, how much this month used, who set it, and how many actions
  wait.
- **A limit remembers what it was set in.** When you rename the cost,
  take it away or count other things, the requests wait until a person
  sets the limit again.

### The news of a limit

Each administrator is told when four fifths of a limit are used, and
once more when it is reached:

> model has used 83% of the limit of this month
>
> At the limit nothing more is sent over it until an administrator
> raises the limit or the next month begins.

- **It goes over the first channel the person keeps on** and can be
  reached on: a phone, a chat or mail, as the server is
  [set up to tell people](telling-people.md).
- **Once for each limit in a month.** A server that starts again
  doesn't say it twice. A limit that was raised is told of again.
- **It gives a percentage and no amount.** A message is read on a locked
  phone.
- **An agent isn't told**, nor is an administrator who is disabled.
- **The log keeps it**, under `connection_changes`, as `limit_near` and
  `limit_reached`, done by nobody.

### What you allow and what is included

You pay for what goes with your secrets. Two more numbers say what you
agreed with the organisation:

<!-- the most and what is included -->
```jsonc
{
  "outbound": {
    "connections": {"model": ["model.example"]},
    "usage": {
      "model": {
        "counts": {"read": "usage.input_tokens"},
        "limit": 500,
        "most": 900,
        "included": 300
      }
    }
  }
}
```

- **`most` is the highest limit anybody may set.** `set_connection` with
  more is refused with `out_of_range`. Where nobody set a limit, or an
  administrator took it away, `most` is the limit.
- **Lowering `most` holds from the next start**, also under a limit that
  was set before.
- **`included` stops nothing.** `list_connections` gives both numbers to
  an administrator, so that a page can show how much is left.
- **Both are for your secrets alone**, in the cost, or in the counts
  without one. The organisation pays for its own.

## One limit for several connections

Two connections may ask the same service and come to one bill: one for
the agent that helps the designers, say, and one for the agent that
answers everybody. Say in the settings that one is counted `with` the
other:

<!-- one limit for two connections -->
```jsonc
{
  "outbound": {
    "connections": {
      "model": ["model.example"],
      "chat": ["model.example"]
    },
    "usage": {
      "model": {
        "what": "model",
        "counts": {
          "read": "usage.input_tokens",
          "written": "usage.output_tokens"
        }
      },
      "chat": {"with": "model"}
    }
  }
}
```

What goes over `chat` is counted as what goes over `model`, at the same
rates when `model` has a `cost`, and the two share one limit. Any number
of connections may be counted with one.

- **`with` stands alone.** What is counted, what it costs and your first
  limit are written once, at `model`. The server doesn't start when
  something stands beside `with`, or when `with` names a connection that
  is not counted, the connection itself, or one that has a `with` too.
- **The limit is set over any of them.** `set_connection` with `chat`
  sets the same limit as with `model`, and `null` takes it away for
  both. At the limit nothing goes over either, and both go on when it is
  raised.
- **There is still one for each set of secrets.** What goes over `chat`
  with the organisation's own secrets counts toward `own`, and what goes
  over `model` with yours toward `server`.
- **`list_connections` gives the shared limit with each of them**, with
  what all of them used. `chat` has `"with": "model"` there, which says
  that the two limits are one. `usage` by `connection` still tells what
  went over each.
- **What the month used before counts too.** Where the connections had
  limits of their own, the lowest holds for all of them, until a person
  sets one or takes it away.
- **Without `with` again, each is on its own.** A limit that was set for
  all of them stays with `model`.

One agent can then use up what the other needs. When each is to have a
share of its own, leave `with` out and set two limits.

## Actions that need a Go function

An action is the engine's own, a request the server sends, or a Go
function of a program. `fadodb serve` is a finished program and runs
no Go function of yours. The six actions that
[tell people](telling-people.md) are the engine's by their definitions,
and the server carries out the ones it is set up for itself.

- **A definition with no request is refused when it is defined**, with
  `not_registered`: it is the contract of a Go function, and the server
  has none. The refusal says the two ways out: give the definition a
  request, or serve the database from a program of your own.
- **A database that such a program kept** may hold actions of its Go
  functions. The server says which they are when it starts. They do
  not run on it: each is tried again later with `not_registered`, and
  is dead after the last attempt.

### A server of your own

A company that needs its own Go function writes a small program: the
door, in front of a database it opens with the function. It is
`examples/server`, and it is what `fadodb serve` does with one thing
added.

<!-- the program -->
```go
// Command server is the program of the manual's chapter "Serving a
// database" (docs/manual/serving-a-database.md), section "A server of
// your own": what fadodb serve does, with one thing added, an action
// that a Go function of the company runs. fadodb serve runs no Go
// function; a program like this one does.
//
//	fadodb init acme.fado
//	fadodb user add olga --kind person --system administrators --system designers --db acme.fado
//	fadodb key new olga --label laptop --db acme.fado
//	go run ./examples/server acme.fado
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"time"

	"github.com/FadoDB/fadodb/fado"
	"github.com/FadoDB/fadodb/fado/httpdoor"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: server FILE, the database that fadodb init made")
		os.Exit(2)
	}
	// On this machine only: a key travels with every request, and this
	// program has no certificate.
	ln, err := net.Listen("tcp", "127.0.0.1:8080")
	if err == nil {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
		defer stop()
		err = serve(ctx, os.Args[1], ln, os.Stdout)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// serve answers the callers of the database at the path, each by the
// key of a user of the database, until ctx ends.
func serve(ctx context.Context, path string, ln net.Listener, w io.Writer) error {
	db, err := fado.Open(path, fado.Options{
		// The database keeps its users and their keys, and this program
		// holds it alone, as a server must.
		Users: true,
		Alone: "the server of Acme",
		// The one thing added: the Go function behind the action
		// mail.send. A definition of that name, with no request, is
		// taken here and refused by fadodb serve.
		Actions: map[string]fado.ActionFunc{
			"mail.send": func(ctx context.Context, call *fado.ActionCall) (fado.Values, error) {
				fmt.Fprintf(w, "a mail goes to %v\n", call.Args["to"])
				return nil, nil
			},
		},
	})
	if err != nil {
		return err
	}
	defer db.Close()

	// The door: every command of the database over HTTP, for whoever
	// sends a key.
	door, err := httpdoor.New(db, httpdoor.Options{Who: httpdoor.Keys(db)})
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: door, ReadHeaderTimeout: 10 * time.Second}
	// A stream of changes stays open until its caller closes it, so the
	// door ends the streams when the server is told to stop, each with
	// a last entry that says so.
	srv.RegisterOnShutdown(door.EndStreams)
	ended := make(chan error, 1)
	go func() { ended <- srv.Serve(ln) }()
	select {
	case err := <-ended:
		return err
	case <-ctx.Done():
	}
	// Told to stop: the streams are ended and the commands that run end
	// first, then the database is closed.
	within, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(within); err != nil && !errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	return nil
}
```

The command `define_action` with the definition
`{"name": "mail.send", "params": {"to": "text"}}` is taken by this
program and refused by `fadodb serve`.
[The commands over HTTP](commands.md#over-http) says what the door
answers; [Opening a database](opening-a-database.md) lists what a
program may say when it opens one.

## The pages of a face

The server has no pages of a face of its own. What people see is a
face: a program of its own, which sends the commands as every other
caller does. A face made of plain files, as
[FadoDB Workshop](https://github.com/FadoDB/fadodb-workshop) is,
needs no server of its own. Olga starts the server with the folder:

<!-- the server with a face -->
```
fadodb serve acme.fado --pages ./workshop
```

and Ann opens the server's address and is in Workshop. Where she signs
in is still the server's own page ([signing in](signing-in.md)), and
the page she comes back to sends its commands with her session.

- **The files answer at the root** of the server's address,
  `index.html` first, and the same for a folder inside the folder.
- **The server's own addresses always come first**: `/v1/`, `/auth/`,
  `/mcp` and `/.well-known/`. A file of the folder under one of those
  names is never handed out, and the server says so when it starts.
- **The folder is only read**, with `GET` and `HEAD`.
- **A changed file is seen at the next load.** The browser asks each
  time whether its copy is still the file.
- **Only these kinds of file are handed out**, by the ending of the
  name:

<!-- the kinds of file -->
| A name that ends in | is sent as | It is |
|---|---|---|
| `.html` | `text/html; charset=utf-8` | a page |
| `.css` | `text/css; charset=utf-8` | a style sheet |
| `.js` | `text/javascript; charset=utf-8` | a script |
| `.mjs` | `text/javascript; charset=utf-8` | a script |
| `.json` | `application/json; charset=utf-8` | data |
| `.txt` | `text/plain; charset=utf-8` | a text, such as a licence |
| `.svg` | `image/svg+xml` | a drawing |
| `.png` | `image/png` | a picture |
| `.jpg` | `image/jpeg` | a picture |
| `.jpeg` | `image/jpeg` | a picture |
| `.gif` | `image/gif` | a picture |
| `.webp` | `image/webp` | a picture |
| `.ico` | `image/x-icon` | the icon of a tab |
| `.woff2` | `font/woff2` | a font |

  Nothing else in the folder is there for a browser: a file of another
  kind, a file or a folder whose name begins with a dot, and whatever a
  link in the folder points to outside it.

**The folder is yours to answer for**, as the program and its settings
are. A script of such a page runs at the server's own address, so it
sends commands with the session of whoever is signed in, and can do
what that person may do. The rules of the classes still hold: it can
do nothing that person may not. Put there only what you would run.

Every file is sent with one header, which is not yours to change:

<!-- the header of a page -->
```
Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; font-src 'self'; connect-src 'self'; manifest-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'
```

A page loads script, style, pictures, fonts and its manifest from the
server alone, calls the server alone, and is shown inside no other
page. The manifest is what lets a phone add a page to its home screen,
and take the messages the server [sends to it](telling-people.md#a-persons-phones). No script is
written in a page: each is a file of the folder. A face that needs
something from another site, a map or a font, answers at an address of
its own, which the server [does not answer yet](#not-here-yet).

A file that people attach to a document is not a page, wherever it
came from: the server hands it out so that a browser runs nothing in
it ([files](files.md)).

### Where a document opens

The server has no page of a document of its own, so it does not know
where one opens. The face says it, in a file of its folder of pages,
`links.json`, and the server's address is the setting `url`. With both,
every answer that holds a document gives its link: an agent hands it to
the person it works for, and the person opens the document in the face.

Acme serves Studio at `https://amber-ballad-27.fadodb.app`. Studio's
folder holds:

<!-- links.json -->
```jsonc
{"document": "people.html#/{app}/{class}/{id}",
 "document_of_no_app": "people.html#/{class}/{id}"}
```

Ann asks her Claude for a link to order ORD-24001. Claude reads it with
`get`, and the document it is answered holds its link:

<!-- a document with its link -->
```jsonc
{"document": {"class": "Order", "id": "ORD-24001", "title": "ORD-24001",
              "link": "https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD-24001",
              "state": "open"}}
```

<!-- what links.json says -->
| Member | What it says | When it is left out |
|---|---|---|
| `document` | where a document opens, within the server: `{app}`, `{class}` and `{id}` stand for the app its class belongs to, its class and its id. It names `{id}` | the file is refused |
| `document_of_no_app` | where a document of a class that belongs to no app opens; it names no `{app}` | such a document has no link when `document` names `{app}`, and opens where `document` says when it does not |

- **What is filled in is escaped as a part of a path is**, so that an
  id stays one part: the order `ORD/24003` opens at
  `…/people.html#/Sales/Order/ORD%2F24003`.
- **The answers that hold a document give its link**: `create`, `get`,
  `set`, `reset`, `refresh`, `transition`, `create_many`,
  `transition_many`, `query`, `history`, `version`, and the documents
  behind a number of `flow`, `throughput` and `paths`; so does
  `show_document` at the door, in the text the agent reads too
  ([The door for agents](the-door-for-agents.md#a-document-shown-in-the-conversation)).
  A preview gives none: it writes nothing, and a document it shows may
  not be there.
- **Without the setting `url`, or without the file, no answer gives a
  link**, and nothing else changes. The server says at its start which
  it is.
- **A message to a phone opens the document without `url` too.** With
  the file alone, the server sends a phone the address within its
  pages, `people.html#/Sales/Order/ORD-24001`, and the phone makes it
  whole from the page it was added on
  ([Telling people](telling-people.md)). A mail then has no link.
- **The file is read when the server starts.** A file that does not
  read, a member it does not know, a hole other than the three, an
  address that names no `{id}`, or a whole address in place of one
  within the server, stops the server, which says why.
- **The link is made after the command**, outside its transaction, for
  each document the answer holds.

In Go, the program gives the addresses, whole, in the option `Links` of
`Open`, and asks a class's with `DocumentLink`. A program that hands out
pages gives the same addresses within them too, `Links.Within` and
`Links.WithinNoApp`, which a message to a phone carries when the whole
address is not given; `DocumentWithin` answers a class's.

## The sandboxes of a server

On main, not yet in a release
([ADR-0137](../adr/0137-a-server-makes-its-own-sandboxes.md), its first
three steps).

A sandbox is a second database, on the same server at an address of its
own, where a change is tried and reaches nobody. Acme's server is told
that it may have two:

<!-- the settings of sandboxes -->
```jsonc
{"sandboxes": {"most": 2}}
```

It says so when it starts, and makes the first one itself, named
`sandbox`:

<!-- what it says of the sandboxes -->
```
fadodb serve: it makes sandboxes of its database, at most 2, each at http://NAME.localhost:8080, in the folder acme-sandboxes
fadodb serve: it made the sandbox sandbox of acme, at http://sandbox.localhost:8080
```

Dan, a designer, makes another to try a second approval in:

<!-- a sandbox is made -->
```
fadodb exec make_sandbox '{"name": "second-approval"}'
```

```jsonc
{"sandbox":{"name":"second-approval","url":"http://second-approval.localhost:8080","made_at":1798534800,"made_by":"dan","size":1257472,"asleep":true,"empty_tables":["Vendors"]}}
```

<!-- what a sandbox of a server holds -->
| What | In the sandbox |
|---|---|
| everything defined: apps, classes, tables, actions, inlets, schemas and words, of an app or of none | as the server has it at that moment |
| the documents of a class that says [`design_of`](class.md#the-blocks), such as the screens of an app, and the [design records](design-records.md) | each as it stands, with its files |
| the rows of a table that says [`sandbox_rows`](tables.md#the-definition) | all of them |
| the groups | by name, label and description, with nobody in them |
| the rows of any other table | none; `empty_tables` names each that has rows on the server |
| every other document, users, keys, secrets, comments and histories | none |

**Who works there.** The designers and the administrators of the server
are both in each of its sandboxes, for as long as they are that on the
server. A person opens one with `open_sandbox`, which answers an address
for their own browser: it opens the sandbox once, within a minute, and
nobody signs in again. The browser goes on to the first page of the
sandbox, or to the one a program adds to the address, as
`&next=/reports.html`. An agent is refused that address, since whoever
opens it is signed in as the person. In a sandbox they make the test
people they need, with `create_user`.

### Working there from the server

A command sent to the server can say where it is carried out, in one
member, `sandbox`. Dan files a test expense in `second-approval`:

<!-- a command for a sandbox -->
```
fadodb exec create '{"class": "Expense", "id": "t1", "values": {"what": "Train"}, "sandbox": "second-approval"}'
```

The server hands the command on, and answers what the sandbox answered.
Dan may do there what Dan's groups in the sandbox let them do. The
server has no expense `t1`, and its log has no entry of one:

<!-- the server has none -->
```
fadodb exec get '{"class": "Expense", "id": "t1"}'
```

```jsonc
{"error":{"code":"unknown_document","message":"no document t1 of class Expense"}}
```

This is how an agent works in a sandbox. It stays connected where the
person connected it, acts for that person, and says the sandbox in each
command. The sandbox logs it as `dan~claude.ai`, for Dan, as the server
would.

- **Who may**: the designers and the administrators of the server, and
  the agent such a person connected. A service, or an agent with a key
  of its own, is in no sandbox of the server.
- **Which commands**: every one but `subscribe`. `wait_for_changes`
  waits for changes in the sandbox. In `preview_remove` the member alone
  names the sandbox whose removal is asked about, and beside `class`,
  `app` or `table` the sandbox that thing is in.
- **A refusal** of the sandbox is answered as the sandbox gave it, and
  is in the sandbox's log of refusals. In
  [the server's own lines](#what-it-writes), `to_sandbox` says where a command
  went.
- **When no answer comes** from the sandbox, the server says so, and
  nobody knows whether the command was carried out. Sent again with the
  same `key`, it makes no second commit.
- **A command that leaves the member out is carried out on the
  server.** Nothing remembers the sandbox of the command before.

`show_document` and `show_flow`, which show a page in the conversation,
show the server's own documents and classes alone.

### Playing a test person

Many classes ask for two people: nobody approves the expense they filed.
To try one, Dan makes a person in the sandbox, with the groups the
second step asks for:

<!-- a test person -->
```
fadodb exec create_user '{"id": "test-ann", "kind": "person", "groups": ["finance"], "sandbox": "second-approval"}'
```

and takes that step as them, with `as` beside `sandbox`:

<!-- a step played as them -->
```
fadodb exec transition '{"class": "Expense", "id": "t1", "transition": "pay", "sandbox": "second-approval", "as": "test-ann"}'
```

The step is Test Ann's, with her groups. The class sees nobody else, and
what it refuses her is refused. The log says who played her as well:

<!-- the event of a played step -->
```jsonc
{"kind": "transition", "name": "pay", "actor_id": "test-ann", "actor_kind": "person", "played_by": "dan"}
```

- **Only in a sandbox.** Without `sandbox` the member is refused.
- **Only a person made in that sandbox.** A user of the server is never
  played, nor one who came to the sandbox from the server, one who is
  disabled there, an agent or a service.
- **Every command played so is in a log of its own**, a read and a
  refusal too. [`log`](every-log-at-once.md) shows it under `played`, in
  the sandbox: who played whom, with which command, on what. In
  [the server's own lines](#what-it-writes) it is `played_as`.

The agent a person connected does it the same way, and is then named as
the one who played.

### Bringing it to the server

In `second-approval` Dan gave Expense a state `approved` and put what
each team may spend into a new table, Limits. Dan asks the server what
would change on it, and nothing is written:

<!-- what an import from a sandbox would do -->
```
fadodb exec preview_import '{"from_sandbox": "second-approval"}'
```

<!-- the list of an import from a sandbox -->
```jsonc
{"import": {"from": "second-approval", "things": [
  {"kind": "table", "name": "Limits", "app": "Expenses", "status": "new", "version": 1,
   "brings": {"version": 1, "by": "dan", "at": 1798621200},
   "taken": true, "take": "table:Limits#8c1f0d3a92be"},
  {"kind": "class", "name": "Expense", "app": "Expenses", "status": "version", "version": 2,
   "brings": {"version": 2, "by": "dan", "at": 1798621200},
   "replaces": {"version": 1, "at": 1798534800},
   "taken": true, "take": "class:Expense#02b7e4c61d58"},
  {"kind": "group", "name": "finance", "status": "new", "version": 1,
   "brings": {"by": "dan", "at": 1798621200},
   "taken": true, "take": "group:finance#12f1beeb9412"},
  {"kind": "rows", "name": "Limits", "app": "Expenses", "status": "new", "rows": {"there": 2, "new": 2},
   "brings": {"by": "dan", "at": 1798621200},
   "taken": true, "take": "rows:Limits#e95a7710bc34"}],
 "groups": [], "refused": false}}
```

A line is a definition, a group, a document of a class that says
`design_of`, a [design record](design-records.md), or the rows of one
table that says `sandbox_rows`. Only what was changed in the sandbox
since the two last held the same has a line. The group finance has one
because Test Ann was put in it there; it comes with nobody in it. The
test expenses, the test people and the rows of any other table stay in
the sandbox.

| In a line | What it says |
|---|---|
| `status` | `new`; `version`, the next one of what is here; `changed`, rows of a table that is here; `refused`; `removed`, gone in the sandbox and still here: an import removes nothing |
| `brings`, `replaces` | the version in the sandbox and the one here, by whom and when |
| `both` | it was changed on the server too, since the sandbox got it |
| `rows` | of a table, how many rows it has `there`, where the import takes from, and `here`, before the import; how many are `new`, `changed`, changed on `both` sides and `removed`; `keys` names the first ten of those changed on both |
| `refusals` | why the line is refused, each with a code and a message |
| `taken`, `take` | whether the import takes the line, and what names it |

`import_app` takes every line whose `taken` is true, in one commit or not
at all:

<!-- an import from a sandbox -->
```
fadodb exec import_app '{"from_sandbox": "second-approval"}'
```

To say which lines go, Dan sends them in `take`, as the list gave them:
`"take": ["table:Limits#8c1f0d3a92be"]`. One that changed on either side
since Dan read the list is refused with `stale_version`, so nothing goes
that Dan has not seen. Typed by hand, `"table:Limits"` takes the line as
it is now.

- **What both sides changed is never mixed.** The line says `both` and is
  not taken unless `take` names it. Then the sandbox's stands on the
  server, and the server's own version stays in its history. Of a table
  this is asked row by row: the line is `both` when one row was changed
  on both sides.
- **It gives nobody a right.** Whoever imports is a designer. A page
  needs the right to create or change it on the server, and a state it
  enters there a transition the caller may take: when no transition
  leads to it, the page is refused. Rows need the table's
  `write` rule. An inlet is an administrator's. What the caller may not
  do is refused in its line, and the rest goes. A line named in `take`
  that is refused refuses the import.
- **A line and what it needs go together.** Expense reads the table
  Limits, so taken alone it is refused, and with the table it goes.
- **Each version says where it came from**, under
  [`imported`](apps.md#which-versions-an-import-made): the sandbox, and
  who made it there and when. A new page gets one event, `imported`. A
  page that was on the server gets the event of any change, or the
  transition into the state it enters; the event's reason says where it
  came from.
- **No rule fires.** What follows a table is worked out again, as after
  `import_rows`.

**The other way.** While Dan works, Olga changes the server. In the
sandbox the same two commands take `"from_server": true`, and their list
is of what is newer on the server:

<!-- what is newer on the server -->
```
fadodb exec preview_import '{"from_server": true, "sandbox": "second-approval"}'
```

Everything above holds there too, with the two sides changed over.

### How they are kept

**What a sandbox does not do.** It sends nothing outside: an action that
would call another system ends at once, with `outbound_off`, whatever
hosts the server may call. It takes no message from outside, sends no
mail and reaches no phone. It has none of the server's secrets. An inlet
is changed on the server, since a program that takes no message from
outside defines none.

**How it runs.** Each sandbox is a program of its own, which the server
starts when somebody opens it and ends when nobody used it for 30
minutes; its timers wait meanwhile. So nothing a sandbox does holds the
server up. It stops with the server. Its lines in the server's log begin
with its name.

**How many.** The operator says it, and no command changes it. At the
limit `make_sandbox` is refused:

<!-- at the limit of sandboxes -->
```
2 of 2 sandboxes: remove one first
```

`list_sandboxes` answers them, with their size and the limit. An
administrator removes one with `remove_sandbox`, and
`preview_remove` with `{"sandbox": "second-approval"}` says first how
many documents go with it. The one named `sandbox` is never removed.

**Behind an address of your own.** With
`"url": "https://{name}-acme.fado.example"` the sandbox
`second-approval` is at `https://second-approval-acme.fado.example`.
Three things are yours to arrange: that the names under
`fado.example` lead to this server, that the certificate covers them, and
that a proxy in front passes the name on in `Host`. Each has a name of
its own because a browser keeps one sign-in for a name.

**Back it up with its server.** Its files are in the folder of the
sandboxes, and hold work that is nowhere else yet.

Not yet: a command of a file, such as `put_file`, meant for a sandbox;
emptying it; people invited into it to accept the work; and test
addresses for its actions. A database on Postgres makes none: `fadodb
sandbox new` makes one of it, and an app goes from that one to the server
as a file ([An app from one database to
another](apps.md#an-app-from-one-database-to-another)).

## A server with the analytical engine

FadoDB is two programs from the same code (ADR-0017, ADR-0089).

- **`fadodb` has the analytical engine, DuckDB.** A database it serves
  keeps a copy of its documents beside its own file, and the questions
  that read a whole class are answered from the copy, in milliseconds.
- **`fadodb-core` is the same program in pure Go, without the
  engine.** It answers every question by the store.

Every command, flag and setting is the same in both, and so is every
answer. `fadodb version` ends with "with the analytical engine";
`fadodb-core version` begins with its own name. This manual writes
`fadodb` for both.

Up to what size `fadodb-core` is enough, measured through the engine,
on disk, on invoices that were each made, filed and paid:

| The question, in `fadodb-core` | 10,000 documents | 100,000 | 1,000,000 | 3,400,000 |
|---|---|---|---|---|
| a sum in a live `LOOKUP` | 1 ms | 13 ms | 132 ms | 460 ms |
| a count by a variable with no index | 0.4 ms | 7 ms | 69 ms | 240 ms |
| a page of a list sorted by an amount | 4 ms | 13 ms | 93 ms | 318 ms |
| totals by group, one line for each customer | 2 ms | 19 ms | 194 ms | 675 ms |
| the flowchart of the class | 37 ms | 0.4 s | 4.8 s | 18 s |
| a list or a count an index narrows to a few documents | 1 ms | 1 ms | 1 ms | 1 ms |

In `fadodb`, among 3,400,000 invoices, those of these questions that
[Phase 8's measurements](../perf/v0.8.0.md#counts-totals-and-figures)
asked took 2.1 to 24.6 ms: a sum in a live `LOOKUP` 7.0 to 7.2 ms, a
count over an amount, which has no index, 2.1 to 2.4 ms, totals by
customer 12.1 to 12.3 ms, and the flowchart 13.3 to 24.6 ms.

- **Up to about 100,000 documents in the largest class, `fadodb-core`
  is enough**: everything a class asks is answered in under 30 ms, and
  the flowchart in under half a second.
- **Between 100,000 and a million it works and slows down.** A sum, a
  sorted page or totals take a tenth to a third of a second at a
  million, and the flowchart five seconds.
- **Beyond a million, take `fadodb`.**
- **Below about 10,000 documents `fadodb` gives nothing**: both answer
  in a few milliseconds.
- **The same in both at any size**: reading a document, a commit, and
  a list or a count that an index narrows.

Both are in a release, from v0.8.0 on; the
[README](../../README.md#install) says for which systems. From the
repository they are built with:

```
make build       # bin/fadodb-core, in pure Go
make full        # bin/fadodb, with the engine: needs a C compiler
bin/fadodb serve acme.fado
```

- **`fadodb` needs the C and C++ libraries of its system.** The one of
  a release for Linux runs on Debian 12, Ubuntu 22.04 and what is as
  new; one built with `make full` runs where it was built.
  `fadodb-core` needs nothing from the system and runs on any Linux.
- **The copy is the file `acme.fado.duckdb`**, beside the database,
  about a tenth of its size. The server feeds it itself and makes it
  again when it is lost; it needs no backup.
  [Opening a database](opening-a-database.md#an-analytical-engine)
  says what it holds, what is answered from it and how fresh it is.
- **What is answered from the copy**: the flow of a class, the
  command [`flow`](commands.md#flow), which a flowchart is drawn from;
  how many were made and finished in each period,
  [`throughput`](commands.md#throughput); the paths the documents
  took, [`paths`](commands.md#paths); the documents behind a number of
  these three; a count, and the total of a live `LOOKUP` or of a figure
  over a list, that no index narrows; a page of a list the store does
  not find in a moment; and a list of totals by group. Everything
  inside a commit is the store's, and so are
  [`lineage`](commands.md#lineage) and
  [`row_history`](commands.md#row_history).
- **It takes at most 2 GB of memory** for the engine, unless the
  settings say otherwise with `analytics.memory`.
- **When it starts it says** that it keeps a copy of the documents, or
  that it keeps none and why; without the copy it answers by the
  store.

The image for containers holds `fadodb`, and a second one
`fadodb-core` ([In a container](in-a-container.md#the-image)). Both are
in a release from v0.8.0 on; the releases up to v0.7.0 have one
program and one image, without the engine, under the name `fadodb`.

## What it says when it starts

To standard error, before the first request:

<!-- what it says when it starts -->
```
fadodb serve: serving acme.fado at http://127.0.0.1:8080
fadodb serve: it sends to the phones people add, through the push services of their makers; mail, SMS, Slack, Teams and Google Chat are not set up
fadodb serve: people sign in at http://127.0.0.1:8080/auth/signin
fadodb serve: agents connect at http://127.0.0.1:8080/mcp
fadodb serve: its actions may call over the connection books, books.acme.internal:8443
```

With `--pages`, it says where the pages answer:

<!-- what it says of the pages -->
```
fadodb serve: it hands out the pages of ./workshop at http://127.0.0.1:8080/
```

and a line for everything the database needs that this server does not
have as it was started: an action of a Go function, an action whose
connection the settings do not have, a secret that is in neither
place, a database that has no user yet. It also says where people
[sign in](signing-in.md), or that nobody signs in on a page because
the server listens beyond this machine and its settings have no
`url`.

## One program holds the database

While it serves, the server holds its database alone. It keeps in
memory what it has read of the database, its classes and its users,
so a second program that wrote to the same file would change it behind
the server's back.

- A second `fadodb serve`, `fadodb user add`, `fadodb key new` and
  `fadodb check` on a served database are refused, with `in_use`, and
  told which program holds it and since when.
- The hold ends when the server stops, and by itself when the server
  dies.
- A served database is reached through its server, with a key.

[Opening a database](opening-a-database.md#one-program-holds-a-database)
says how a program of your own holds a database alone.

## What it writes

To standard error, one line for each request but those for its
health, as JSON:

<!-- a line of the log -->
```jsonc
{"time":"2026-11-14T09:30:00.000Z","command":"transition","user":"ap-agent","status":409,"code":"guard_false","ms":0.412}
```

| Member | What it is |
|---|---|
| `time` | when the request came, in UTC |
| `command` | the name the request was sent to: a command, `blobs`, `file` or `blob` for a file, `metrics` for the counts, or `in/` and the name of an inlet for [a message from outside](a-way-in-for-messages.md); for a request to [the door for agents](the-door-for-agents.md#at-the-server-itself), the command of the tool it called, or `mcp` when it called none |
| `door` | `mcp` for a request to the door for agents; left out otherwise |
| `user` | the id of who sent it, empty when the server could not tell; for a message from outside, the user its inlet acts as |
| `to_sandbox` | the sandbox the command was [carried out in](#working-there-from-the-server); left out for a command of the server's own |
| `played_as` | the test person it was [played as](#playing-a-test-person) there; left out when the caller played nobody |
| `status` | the status of the reply; 499 when the caller left before the command ended |
| `code` | the code of the refusal; left out when the command ran. A tool that [the door for agents](the-door-for-agents.md#what-is-no-tool) does not offer has its name under `command` and the code `not_allowed` here |
| `refused` | how many documents of a `transition_many` were refused, when some were: the command itself ran, with the status 200 |
| `ms` | how long it took, in milliseconds |
| `ignored` | true for a message from outside that its inlet does not act on; left out otherwise |
| `entry_missing` | why the entry of a refusal could not be written into [the log of refusals](the-log-of-refusals.md); left out otherwise |
| `error` | for a command that failed in the engine, with the code `internal`: what failed. The caller is not told. For a message from outside that was refused, the words of the refusal, which its sender is not given |

A line never holds the body of a request, a value of a document or a
key. Which document was refused, and with which values, is in the
database, in [the log of refusals](the-log-of-refusals.md).

A command whose caller left before it ended is stopped, as one that
ran out of time is. Olga's assistant stops waiting for a slow
statement after a third of a second; nobody is there to read a reply,
and the line says what happened, with a status and a code of its own:

<!-- a caller that left -->
```jsonc
{"time":"2026-11-16T12:38:11.246Z","command":"sql","user":"olga","status":499,"code":"caller_left","ms":302.850}
```

- **499 is no status of HTTP.** It is what proxies write in their logs
  for a request its caller closed, so the tools that read such logs
  know it.
- **It is counted under that status** in [the counts](#its-counts),
  and not as a failure: whoever watches for the status 500 is not
  woken by an agent that stopped waiting.
- **What it leaves behind is what `timeout` leaves**: a command that
  is one commit wrote nothing; `migrate` and `drain`, which commit as
  they go, keep what they had done.
- **A command that ended, though its caller had left, ran**, and its
  line says 200. A command refused after its caller left has the line
  of its refusal.

## Its health

<!-- the health -->
```
GET /v1/health
```

```jsonc
{"ok":true,"version":"dev"}
```

Anybody may ask; it needs no key and says nothing of what the database
holds. `ok` is true when the server answers and can read its database,
and the status is then 200; otherwise it is 503. A request for the
health has no line in the log and is not counted.

The tool asks too, of the server it is told with `--url` or
`FADODB_URL`, and sends no key:

<!-- the tool asks -->
```sh
fadodb health
```

It prints the answer, and ends with 0 when `ok` is true, with 1 when
the server answers that it cannot read its database, and with 3 when no
answer came. A script that has started a server waits for it this way,
and it is how Docker watches a server
[in a container](in-a-container.md#its-health).

## Its counts

<!-- the counts are read -->
```
GET /v1/metrics
Authorization: Bearer fado_7GQ2M4XK0P_3ZD9…
```

A database administrator reads what the server has counted since it
started, in the text form Prometheus reads. Anybody else is refused:
`unauthenticated` without a key, `forbidden` with the key of a user who
is no administrator.

<!-- the counts -->
| Count | Kind | What it says |
|---|---|---|
| `fadodb_build_info` | gauge | The version of the server; always 1. |
| `fadodb_start_time_seconds` | gauge | When the server started, in seconds since 1970. |
| `fadodb_requests_total` | counter | Requests answered, by the command they were sent to and the status of the reply. A name that is no command is counted as other. |
| `fadodb_command_seconds` | summary | The time the requests of a command took, added up, and how many they were. |
| `fadodb_request_seconds` | histogram | How long requests took, all commands together. |
| `fadodb_streams` | gauge | The streams of changes that are open, and the calls that wait for changes. |
| `fadodb_actions` | gauge | The queued actions of the database that are not done: due and not yet run, waiting for their moment, and dead. |
| `fadodb_actions_oldest_due_seconds` | gauge | How long the action that has been due longest has been due; 0 when none is due. |
| `fadodb_database_bytes` | gauge | The size of the database file. |
| `fadodb_log_bytes` | gauge | The size of the file of latest commits beside the database, which is folded into it. |

A part of the page, after three transitions of which one was refused,
with eight actions in the queue:

<!-- a part of the counts -->
```
fadodb_requests_total{command="transition",status="200"} 2
fadodb_requests_total{command="transition",status="409"} 1
fadodb_command_seconds_sum{command="transition"} 0.00013
fadodb_command_seconds_count{command="transition"} 3
fadodb_actions{state="due"} 2
fadodb_actions{state="waiting"} 5
fadodb_actions{state="dead"} 1
fadodb_actions_oldest_due_seconds 60
```

- **Every request is counted when it was answered**: a command, a
  file, and a request for the counts themselves, under `metrics`. A
  tool called at `/mcp` is counted with its command, and any other
  request to the door for agents under `mcp`.
- **A stream of changes is one request**, counted under `subscribe`
  when it ended. Its time is the time until it was open, and not how
  long it stayed open. How many are open now is `fadodb_streams`.
- **A name that is no command is counted as `other`.** A caller cannot
  make the page grow by sending names.
- **Only what happened has a line.** A command nobody sent is not on
  the page.
- **The counts start with the server.** They are kept in memory and
  begin at zero each time it starts.
- **The queue.** `due` are the actions that should have run and have
  not: a number that stays high says the server does not keep up, or
  that something its actions need gives no answer. `waiting` are the
  timers whose moment has not come and the actions that are tried
  again later. `dead` are the actions that were refused or ran out of
  attempts: an administrator lists them with `outbox` and sends one
  again with `retry_action`.
- **No user, no document and no value is in the counts.**
- **Asking for the counts is a request like any other**: it has its
  line in the log, with who asked.

Prometheus sends the key of a user who is an administrator, which it
reads from a file:

```yaml
scrape_configs:
  - job_name: fadodb
    metrics_path: /v1/metrics
    authorization:
      credentials_file: /etc/prometheus/fadodb.key
    static_configs:
      - targets: ["127.0.0.1:8080"]
```

## Stopping

Told to stop, by an interrupt, the server takes no new request, ends
its streams of changes, each with a last entry that says the server
stops, lets the commands that are running end, for up to ten seconds,
closes the database and gives it back. What a commit had queued and
has not run stays in the database and runs when it is served again. A
caller of a stream opens it again when the server answers, with the
last event it handled, and has missed nothing.

## What it takes on

A request of at most 16 MiB, a command that runs at most 30 seconds,
64 commands at once and 256 streams of changes open at once, unless
[the settings](#the-settings) say otherwise;
[the commands over HTTP](commands.md#over-http) says what a caller is
answered beyond them.

Commands that read take turns, eight at a time, so that a page that
asks forty things at once is answered from the connections the store
keeps ready. A read waits for its turn for a tenth of a second at the
most and then begins beside the others: a slow question holds back no
quick one for longer than that.

## Not here yet

- **A face at an address of its own.** A page that another server
  hands out cannot send commands here yet: the server answers the
  pages of its own address only.
- **Changing the settings without a restart.**
- **Limits for each user**, such as commands a minute. The limits are
  for the whole database.
- **Several databases behind one program.** `fadodb serve` serves
  one; a program that serves several makes one door for each
  ([the commands over HTTP](commands.md#over-http)).
