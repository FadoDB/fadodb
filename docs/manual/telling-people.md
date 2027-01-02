# Telling people

A process is worth little when nobody knows a document waits for
them. In FadoDB a designer hangs a message on a state's door: a rule
on entering the state, once for the state, whatever move led in. The
rule names an action, the people or groups to tell, and what to say.
The engine finds each person, whoever acts for them at this moment,
and where they are reached.

There are six such actions. The engine brings their definitions to
every database, so a class that names one is the same class in a
sandbox, on a server and in a program of your own:

| Action | Label | Where it goes | Carried out by `fadodb serve` |
|---|---|---|---|
| `notify.push` | Send to the phone | every phone the person added | **yes** |
| `notify.mail` | Send mail | the person's e-mail | **yes**, once [its settings say how](#mail) |
| `notify.sms` | Send SMS | the person's mobile number | not yet |
| `notify.slack` | Send Slack | a direct message in the company's Slack | not yet |
| `notify.teams` | Send Teams | a direct message in the company's Teams | not yet |
| `notify.chat` | Send Google Chat | a direct message in the company's Google Chat | not yet |

An action whose channel is not set up on a server is no fault of the
class: it runs, reaches nobody and says so (see
[what comes back](#what-comes-back)). `Actions` lists the six, and
`available` says which of them this server carries out.

The namespace `notify` is the engine's: an action of your own is not
defined in it, and `define_action` refuses one with `reserved_name`.
One kind of database has actions of its own there all the same:

- **A database made before v0.11.0 keeps the actions it defined in the
  namespace**, such as a `notify.send` of its own. They are there when
  it is opened, a rule that names one runs it, and the next version of
  one is defined as of any action. A name of the namespace the
  database does not hold is refused there too.
- **Where such an action has the name of one of the six**, say a
  `notify.mail` of the database's own, it stands in that database and
  the engine's of that name is left out of it: `Actions` lists the
  database's, with its version, and a rule that names it gets that
  one. The other five are the engine's, as in every database.

This chapter is the reference for telling people. The test of the
manual defines its class on each push, and the test of the package
`fado/notify` plays the case with a stand-in for the push services.

## The case

Carol files an expense. Ann, Bob and Jan approve expenses: the group
`approvers`. Olga takes what nobody approved in two days.

<!-- the class -->
```json
{
  "name": "Expense",
  "title": "\"Expense of \" & owner",
  "variables": {
    "owner":  {"type": "text", "default": "USER()"},
    "amount": {"type": "money", "scale": 2, "required": true},
    "what":   {"type": "text", "required": true},
    "missed": {"type": "text"}
  },
  "states": {"initial": "draft",
             "list": ["draft", "waiting", "escalated", "approved", "rejected"],
             "final": ["approved", "rejected"]},
  "transitions": [
    {"name": "file",              "from": "draft",     "to": "waiting",   "label": "File"},
    {"name": "approve",           "from": "waiting",   "to": "approved",  "label": "Approve"},
    {"name": "reject",            "from": "waiting",   "to": "rejected",  "label": "Reject"},
    {"name": "escalate",          "from": "waiting",   "to": "escalated", "after": "2d"},
    {"name": "approve_escalated", "from": "escalated", "to": "approved",  "label": "Approve"},
    {"name": "reject_escalated",  "from": "escalated", "to": "rejected",  "label": "Reject"}
  ],
  "rules": [
    {"on": "enter", "state": "waiting",
     "do": [{"action": "notify.push",
             "args": {"groups": ["\"approvers\""],
                      "title": "\"Expense of \" & owner",
                      "message": "owner & \" asks you to approve \" & TEXT(amount) & \": \" & what"},
             "into": {"missed": "missed"}}]},
    {"on": "enter", "state": "escalated",
     "do": [{"action": "notify.push",
             "args": {"users": ["\"olga\""],
                      "title": "\"Escalated: expense of \" & owner",
                      "message": "\"Nobody approved it in two days: \" & TEXT(amount)"}}]}
  ],
  "access": {
    "read":   "owner = USER() OR INGROUP(\"approvers\") OR USER() = \"olga\"",
    "create": "INGROUP(\"everyone\")",
    "update": "owner = USER() AND STATE() = \"draft\"",
    "delete": "FALSE",
    "transition": {"file": "owner = USER()",
                   "approve": "INGROUP(\"approvers\")",
                   "reject": "INGROUP(\"approvers\")",
                   "escalate": "FALSE",
                   "approve_escalated": "USER() = \"olga\"",
                   "reject_escalated": "USER() = \"olga\""}
  }
}
```

1. Carol files 120.00 for a train ticket. The expense enters
   `waiting`, and the phones of Ann, Bob and Jan show "Expense of
   carol".
2. Ann is on leave, and Bob acts for her. He is an approver himself,
   so he gets one message, which ends "Also for Ann Nowak."
3. Nobody approves in two days. The engine takes `escalate`, and
   Olga's phone shows "Escalated: expense of carol". She taps it, the
   expense opens, and she approves.

## Whom it tells

Every one of the six takes `users` and `groups`. Each is a list, and
each element a formula over the document:

```json
"args": {"users": ["\"olga\""],
```

```json
"args": {"groups": ["\"approvers\""],
```

| Written | Tells |
|---|---|
| `"users": ["\"olga\""]` | the person with the id `olga` |
| `"users": ["owner"]` | the person a variable of the document names |
| `"groups": ["\"approvers\"", "\"finance\""]` | every member of each group |

- At least one of the two is given; a rule that names nobody is
  refused when the class is defined, with `missing`.
- The formulas are worked out in the commit, as every argument is. Who
  is in a group, who acts for whom and where each person is reached
  are looked up when the message is sent: a person who joined the
  group in the meantime is told, and one who left is not.
- A person is told once, however many elements name them.
- A disabled user is told nothing. An agent and a service are told
  nothing either, and are named among the missed: they follow the
  [stream of changes](the-stream-of-changes.md).

**Whoever acts for a person is told too.** While a
[substitution](naming-the-caller.md) lets Bob act for Ann on the class
of the document, at the moment the message is sent, what is sent to
Ann is sent to Bob as well, and it ends "For Ann Nowak." Ann gets
hers. When Bob is named himself, he gets one message, which ends "Also
for Ann Nowak." Nobody passes on what was passed to them: Bob's own
deputy is not sent Ann's message.

## What it says

| Action | Parameters |
|---|---|
| `notify.push` | `title`, `message` |
| `notify.mail` | `subject`, `body` |
| `notify.sms`, `notify.slack`, `notify.teams`, `notify.chat` | `message` |

Each is a formula over the document; a constant is a formula like any
other, `"\"Escalated\""`. `title`, `subject` and `message` are
required.

The message carries the document's link, which the server works out
from its address and its folder of pages (see
[where a document opens](serving-a-database.md)). The designer does
not write it. On a phone it is where a tap leads; in a mail it is the
last line.

A server that was not told its address, the setting `url`, gives no
link. Its message to a phone still opens the document: the server
sends the document's address within its pages, as
`people.html#/Expenses/Expense/01M8…`, and the phone makes it whole
from the page it was added on. A mail has no such place to stand, and
goes out without a link.

A mail is plain text: the subject, on one line whatever the values
hold, then the body, then for whom the person is told when they act
for somebody, then the link. A mail whose `body` is left out is its
subject and the link:

```
Subject: Expense of carol

carol asks you to approve 120.00: a train ticket

Also for Ann Nowak.

https://fado.acme.example/people.html#/Expenses/Expense/01JE…
```

## What comes back

Every one of the six returns two values, which a rule may keep with
`into`:

| Returned | Type | What it is |
|---|---|---|
| `sent` | number | how many people were reached |
| `missed` | text | the people reached on no channel, each with why; blank when everybody was reached |

After Carol filed, with Piotr an approver who has no phone:

```
missed: "piotr: no phone"
```

The reasons:

| Reason | When |
|---|---|
| `no phone`, `no address` | the person has nothing the channel reaches |
| `no such user` | the rule named an id the database does not know |
| `not a person` | the id is an agent's or a service's |
| `the mail server refused the address: 550 …`, `MailerSend sends nothing to this address: hard_bounced` | the service that carries the mail refuses it for this person |
| `turned push off, and is reached no other way` | see [a person's channels](#a-persons-channels) |
| `everybody: Send SMS is not set up on this server` | the server does not carry the channel out |

One person's missing address is that person's miss. The others are
told, and the action ran.

A channel that cannot send for anybody is another matter: a key the
mail service does not take, a password the mail server refuses, a
sender it does not know. Then nobody is named as missed. The action
fails with what the service said, waits in
[the outbox](the-outbox-and-the-worker.md) and is tried again, as an
action whose secret is not there waits.

## Tried again

An action is a row of [the outbox](the-outbox-and-the-worker.md). When
a push service gives no answer for one person, the action is tried
again later, as any action is. Nobody reached at an earlier attempt is
sent the message again: the database keeps, for each action, whom it
reached and on what.

## Where a person is reached

A person's record holds, beside the e-mail, four more addresses, each
optional. A database administrator gives them with `create_user` and
`set_user`:

```jsonc
{"id": "ann", "kind": "person", "name": "Ann Nowak", "groups": ["approvers"],
 "email": "ann@acme.example", "mobile": "+48601200300", "slack": "U04ANN2QX"}
```

| Member | What it is |
|---|---|
| `mobile` | a mobile number with its country, `+48601200300` |
| `slack`, `teams`, `google_chat` | the person's id in the company's workspace; left out, the person is found there by their e-mail |

They are personal. `get_user` and `list_users` answer them to the
person and to a database administrator, and to nobody else; the
system table `SystemUsers` does not hold them, so no formula reads
them. An agent and a service have none.

## A person's phones

A phone is the people's page on the phone, with messages allowed. The
page asks the phone's browser for a subscription and hands it to the
server. Four commands, each a person's own:

| Command | What it does |
|---|---|
| `push_key` | answers the public key the browser is given, so that the phone takes messages from this server alone |
| `add_phone` | keeps the phone: the subscription as the browser writes it, and a label |
| `list_phones` | the person's phones: id, label, push service, when added, when a message last went out |
| `remove_phone` | forgets one |

```jsonc
// add_phone
{"subscription": {"endpoint": "https://fcm.googleapis.com/fcm/send/dX3…",
                  "keys": {"p256dh": "BCVxsr7N…", "auth": "BTBZMqHH…"}},
 "label": "Ann's iPhone"}
```

- The address of a phone is one of a push service: Google's,
  Mozilla's, Apple's or Microsoft's. Any other is refused, so a
  message is never sent to a host somebody made up.
- The same phone added again is the same phone. A phone another
  person added before is the caller's from then on: one browser holds
  one subscription.
- A person keeps at most ten phones. A database administrator lists
  and removes anybody's, for a lost phone.
- A phone whose push service answers that it is gone is forgotten by
  the server, and the person is named among the missed with `no
  phone`.
- A message is encrypted for the one phone it goes to, by the Web Push
  standard: the push service carries it and cannot read it.

`push_key` answers `not_supported` on a server that sends nothing to
phones, so a page offers a phone only where one can be reached.

## A person's channels

A person may turn a channel off for themselves, with `set_channels`,
the whole list each time:

```jsonc
{"quiet": ["mail"]}
```

- What a designer hung on a door is what every person gets unless
  they turned it off.
- A message on a channel a person turned off goes to them on the
  first channel they keep on and can be reached on, in this order:
  `push`, `teams`, `slack`, `chat`, `mail`, `sms`. When the same rule
  already tells them there, they get one message, not two.
- One way to reach a person always stays: a list that would leave
  none of the channels the server carries out and the person has an
  address for is refused with `bad_value`, and the hint says which to
  keep.

## The server

`fadodb serve` carries out Send to the phone without being told
anything. It calls the push services of the phones people added, and
no other host. Its settings turn it off:

```jsonc
{"notify": {"push": false}}
```

The key the pushes are signed with is made the first time it is
needed and kept in the database, beside the phones it is good for: a
phone takes messages only from the key it was added under, so a
backup put back, or a database moved to another machine, still
reaches its phones.

Apple sends a message only to a page the person added to the home
screen of an iPhone or an iPad, from iOS 16.4.

### Mail

The server sends no mail until its settings say who the mails are
from and which way they go out. There are two ways, and a server takes
one.

**Through a sending service.** MailerSend is the one the server
knows. The address the mails are from is of a domain the MailerSend
account has verified:

<!-- mail through the service -->
```jsonc
{"notify": {"mail": {"from": "FadoDB at Acme <fado@acme.example>",
                     "service": "mailersend"}}}
```

The account's key is a secret of the server, kept as a connection's
is and never in the settings: the file `mail/key` of the directory
given with `--secrets-dir`, or the variable `FADODB_SECRET_MAIL__KEY`.
`api.mailersend.com` is then one more host the server calls.

**Through a mail server of your own**, by SMTP:

<!-- mail through a mail server -->
```jsonc
{"notify": {"mail": {"from": "FadoDB at Acme <fado@acme.example>",
                     "smtp": "smtp.acme.example:587",
                     "user": "fado"}}}
```

- With `user`, the server signs in, by PLAIN or LOGIN. The password is
  the secret `mail/password`, or `FADODB_SECRET_MAIL__PASSWORD`.
  Without `user` it does not sign in, as a relay inside a network
  expects.
- The connection is encrypted. On port 465 it is from its first byte;
  on any other port the server starts encryption with STARTTLS before
  it says anything else, and a mail server that does not offer it is
  not used. The mail server's certificate must be one the machine
  trusts. The one exception is a mail server on the machine itself,
  such as `127.0.0.1:25`, which is spoken to as it is.

Either way:

- A secret is read at each mail, so a new key is taken without a
  restart. While it is not there the server says so when it starts,
  and the mails wait in the outbox.
- No connection and no sign-on of the settings may be named `mail`:
  one name finds one secret.
- A mail goes to one person, with their name. Nobody reads who else
  was told.
- A value of a document never becomes a line of the mail's head: a
  line break in a subject or a name is a space.

## Escalation

There is no setting for "if nobody acts". A designer draws a timed
transition, as `escalate` above, into a state of its own, whose door
tells whoever handles what was left. A move back into the same state
would enter it again and tell the same people the same thing.

## A program of your own

A Go program that opens a database itself gives `Open` the functions
of the package `fado/notify`, as `fadodb serve` does, or functions of
its own under the same six names (see
[a Go function](../actions.md#a-go-function)). A database opened with
none lets the six run, reach nobody and say so.

For mail the program gives the package `notify.MailerSend`,
`notify.SMTP`, or a `Mailer` of its own, which is one function: it
sends one mail to one person, and its error says whether to ask
again, whether the mail is refused for this person alone, or whether
no mail can go out at all.
