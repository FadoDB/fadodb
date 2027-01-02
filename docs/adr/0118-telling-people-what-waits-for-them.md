# ADR-0118: Telling people what waits for them: six actions of the server, to people and groups by name, and to their deputies

- Status: Proposed; a database that already had an action in the namespace `notify` keeps it, by the owner's word of 2027-01-01 ("mend both"), built that day (see "A database that had the name"); built in part on 2026-12-06 and 2026-12-07: the six definitions, whom they tell, what comes back, a person's addresses, phones and channels, and Send to the phone and Send mail carried out by `fadodb serve` (items 1 to 5, 7 to 11 and 13; of item 6 all but the search by e-mail; of item 12 the phone and the mail). Not built: SMS, Slack, Teams and Google Chat. Amends ADR-0045 (six actions the engine defines in every database, of the kind "registered", and a parameter that names people and groups; item 7: the server calls the push services without being told a host), ADR-0057 (a person's record holds the addresses of four more channels, and which channels the person turned off), ADR-0053 (what is sent to a person goes to whoever acts for them), ADR-0055 (five commands of a person's own phones and channels), ADR-0059 (item 6: the server runs the functions of the six itself, and no other Go function), ADR-0073 (the header of a page gains `manifest-src 'self'`, so that a phone adds the people's page to its home screen)
- Date: 2026-12-06

## Context

On 2026-12-06 the owner named three things FadoDB still lacks. The
second:

> What is business process system worth if we don't notify people:
> "There is a document waiting for your approval"? Not much. We have
> to find a way to notify people on their phones. We also need ability
> to escalate or re-route approvals if people are not available.

He gave the shape himself:

> What would you say if we had an "Action" a designer can assign to be
> executed on state entry. - Send mail - Send SMS - Send Slack - Send
> Teams - Send Google Message - Send Mobile Push. Designer assign this
> action only to states which require notification. And designer
> doesn't have to assign it to every transition. It's assigned only
> once at state door.

and, to twelve questions put one at a time, answered:

| # | Question | His answer |
|---|---|---|
| 1 | Where a person's addresses live | "add all those missing ids to user record (Slack, Teams, Mobile, etc.) They are optional depending on Clients setup" |
| 2 | "Google Message" | Google Chat |
| 3 | Two editors on one document | Concurrent, first wins; no lock when a document is opened; "Single vs Concurrent should be state property" |
| 4 | Whom an action sends to | "To whom it sends is action parameter. Designer adds action and need to tell user, users, group or groups." The designer's tool fills in the state's editors, and the designer may change them. |
| 5 | Push to a phone | The people's page installed on the phone, through the phone's own push service |
| 6 | When nobody acts | No property of a state: the designer draws a timed transition, into a new state `Escalated`, never back into the same state |
| 7 | A person away | While a deputy acts for Ann, what is sent to Ann goes to the deputy too |
| 8 | Mail | Through a paid sending service; a client's own mail server is offered only on some plans |
| 9 | Slack, Teams, Google Chat | FadoDB's own app in each, a direct message to the person |
| 10 | SMS | Offered only on some plans, sent through the hosting's account |
| 11 | What a message says | "Message, subject, body are all action parameters and can be defined as const or variable and calculated based on document content." |
| 12 | A person's own channels | A person may turn a channel off for themselves; at least one stays on |

What stands today, on main 1e0948d:

- A rule on entering a state, `"on": "enter"`, runs actions
  (ADR-0043); the actions of a commit wait in the outbox and are tried
  again (ADR-0044). An action is declared, registered or the engine's
  (ADR-0045), and the server carries out the program's own (ADR-0102).
- A timed transition, `after` and `at` (ADR-0047), takes a document
  on by itself.
- A substitution says who acts for whom, from when, until when, on
  which classes (ADR-0053).
- A user has an id, a kind, a name, groups and an e-mail (ADR-0057,
  ADR-0071, item 15).
- A command that names the version it read is refused with
  `stale_version` when the document has moved on (ADR-0055). The first
  change wins; the people's page sends the version on every change
  since Studio 6a32a79 of 2026-12-06.
- Every document has its link (ADR-0111).

What is missing: an action that sends to a person, without the
designer knowing the person's address; the addresses themselves; a
deputy's share of what is sent; a phone the server can reach.

The case. Carol files an expense of 120.00 for a train ticket. Ann,
Bob and Jan approve expenses: the group `approvers`. Ann is on leave
from 8 to 19 December, and Bob acts for her. Olga is the head of
finance. Jan turned off mail for himself.

## Decision

1. **Six actions the server brings.** Each sends one message to the
   people it names:

   | Action | Label | Where it goes |
   |---|---|---|
   | `notify.mail` | Send mail | the person's e-mail |
   | `notify.sms` | Send SMS | the person's mobile number |
   | `notify.slack` | Send Slack | a direct message from FadoDB's app in the client's Slack |
   | `notify.teams` | Send Teams | a direct message from FadoDB's app in the client's Teams |
   | `notify.chat` | Send Google Chat | a direct message from FadoDB's app in the client's Google Chat |
   | `notify.push` | Send to the phone | each phone the person added (item 8) |

   The engine brings their definitions to every database, as it brings
   `http.call`, so that a class which names one is the same class in a
   sandbox, on a server and in a program of somebody's own: no
   `define_action` is needed, and the namespace `notify` is the
   engine's. What carries one out is a function of the host program,
   registered as ADR-0045 says: `fadodb serve` gives its own, the
   package `fado/notify`, and a program that embeds the engine gives
   that package's or its own, as for any action of the program
   (ADR-0102). The catalogue lists the six, and `available` says which
   of them this process carries out. The names are in a namespace of
   their own, so that an embedder's own `mail.send` stays its own.

2. **The designer hangs them on a state's door.** A rule on entering
   the state, once for the state, whatever transition led in:

   ```json
   {"on": "enter", "state": "waiting",
    "do": [{"action": "notify.push",
            "args": {"groups": ["\"approvers\""],
                     "title": "\"Expense of \" & owner",
                     "message": "owner & \" asks you to approve \" & TEXT(amount)"}}]}
   ```

   Nothing new is needed for this: `"on": "enter"` exists. A move into
   the same state counts as entering it, so a designer who wants no
   second message draws no such move (item 13).

3. **Whom it is sent to is a parameter.** Every one of the six takes
   `users` and `groups`, both `json`: a list whose every element is a
   formula over the document (ADR-0045, item 1), that answers one id or
   group name, or a list of them.

   - `"users": ["\"olga\""]`, one person by id;
   - `"users": ["approver"]`, the person a variable of the document
     names, such as the editor a state was given on the way in;
   - `"groups": ["\"approvers\"", "\"finance\""]`, every member of
     each group.

   At least one of the two is required, and at least one element in
   it. The formulas are worked out at the commit, as every argument
   is. Who is in a group, who acts for whom, and each person's
   addresses are looked up when the message is sent, so that a person
   who joined the group in the meantime gets it and one who left does
   not. A person is sent one message however many elements name them.
   A disabled user is sent nothing.

4. **What it says is parameters too**, each a formula over the
   document, a constant being a formula like any other:

   | Action | Parameters |
   |---|---|
   | `notify.mail` | `subject`, `body` |
   | `notify.sms` | `message` |
   | `notify.slack`, `notify.teams`, `notify.chat` | `message` |
   | `notify.push` | `title`, `message` |

   `subject`, `title` and `message` are required. `body` may be left
   out: the mail is then the subject and the link.

5. **Every message carries the document's link** (ADR-0111), worked
   out by the server, so that a tap or a click opens the document. The
   designer does not write it. In a mail it is a line under the body;
   in a push it is where the tap leads; in Slack, Teams and Google Chat
   a button, Open; in an SMS the last line.

6. **A person's record holds the addresses.** Besides the e-mail it
   has (ADR-0071), each optional:

   ```json
   {"id": "ann", "kind": "person", "name": "Ann Nowak",
    "groups": ["approvers"], "email": "ann@acme.example",
    "mobile": "+48601200300", "slack": "U04ANN2QX", "teams": "",
    "google_chat": ""}
   ```

   - `mobile` is a number with its country, as `+48…`.
   - `slack`, `teams` and `google_chat` are the person's ids in the
     client's workspace. When one is empty the server asks that
     service for the person by their e-mail, which each of the three
     allows to an app installed in the workspace, and keeps what it
     answers. A client that uses the same e-mails in its workspace
     fills nothing in.
   - An administrator sets them with `create_user` and `set_user`, as
     the rest of a user (ADR-0057). `get_user` and `list_users` answer
     them to the person and to a database administrator, and to nobody
     else. This is stricter than the e-mail, which every user reads
     today (ADR-0092, item 3). `SystemUsers` does not hold them: every
     user reads a system table, so a formula would read a mobile
     number.

7. **Whoever acts for a person gets what is sent to them.** While a
   substitution lets Bob act for Ann (ADR-0053) on the class of the
   document, by the clock when the message is sent, a message to Ann
   is sent to Bob as well, on the same channel, and it says so: "for
   Ann Nowak". Ann gets hers too. A substitution that holds for other
   classes only passes nothing. Nobody passes on what was passed to
   them: Bob's own deputy is not sent Ann's message (ADR-0050, item
   8). Bob, named himself as well, gets one message, which says "also
   for Ann Nowak".

8. **The server keeps a person's phones.** A phone is the people's
   page added to the phone's home screen, with notifications allowed:
   the phone gives the page a push subscription, and the page hands it
   to the server. `notify.push` sends to each of a person's phones
   through the push service that phone names (Apple's, Google's,
   Mozilla's), by the Web Push standard: the message encrypted for
   that phone, and signed with the server's own key. The key is made
   the first time it is needed and kept in the database, beside the
   phones it is good for: a phone takes messages only from the key it
   was added under, so the two are backed up, moved and lost together.
   A phone's address is one of the four push services and no other
   host, so that nobody has the server call an address they made up.

   Five commands, each a person's on their own record, joining the
   command set under the rules of ADR-0055:

   | Command | What it does |
   |---|---|
   | `push_key` | answers the public half of the key, which the phone's browser is given; `not_supported` on a server that sends nothing to phones |
   | `add_phone` | keeps a phone: its subscription and a label, "Ann's iPhone" |
   | `remove_phone` | forgets one, by its id |
   | `list_phones` | the person's phones: id, label, when added, when last reached |
   | `set_channels` | which of the six the person turned off (item 9) |

   An administrator lists and removes a person's phones too. A phone
   whose push service answers that it is gone is forgotten by the
   server, and the person's next sign-in on it offers it again.

9. **A person may turn a channel off for themselves**, and at least
   one stays on. The record holds the list the person turned off:
   `"quiet": ["mail"]`. `set_channels` refuses a list that leaves the
   person no channel the server can reach them on, `bad_value`, with
   the hint "keep one way to reach you". What the designer hangs on a
   door is what every person gets unless they turned it off.

   A message on a channel a person turned off goes to them on the
   first channel they keep on, in this order: phone, Teams, Slack,
   Google Chat, mail, SMS; and only when the same rule sends them
   nothing on that channel already. Jan turned mail off: the rule
   above sends him a push and no mail.

10. **A person without an address for a channel is skipped and
    named.** The others are sent their message. The action answers,
    as its `returns`, `sent`, a number, how many people were reached,
    and `missed`, a text, the people reached on no channel, each with
    why: "jan: no phone; piotr: no address". The reasons are no
    address, no phone, and the channel not set up on the server. A rule
    may keep them with `into` (ADR-0045, item 8), and a designer may
    hang a timed transition on that. The outbox row shows who was
    missed and why.

11. **Each send is the outbox's.** One action of a rule is one row
    of the outbox (ADR-0044), with its key, retried when a service
    does not answer. On a retry nobody already reached is sent the
    message again: the row keeps, for each person, whether they were
    reached. A refusal by the service for one person is that person's
    miss, not the row's.

12. **The server's settings say how each channel goes out.** They are
    the server's, not the class's, so a class says only "Send mail":

    - **mail**: a sending service, by its key (MailerSend first), or
      the client's own mail server by SMTP. Which plan of a hosting
      offers which is the hosting's matter, not the engine's. As
      built: `"notify": {"mail": {"from": "FadoDB at Acme
      <fado@acme.example>", "service": "mailersend"}}`, or `"smtp":
      "smtp.acme.example:587"` with `"user"` in place of `service`.
      The key and the password are the server's secrets `mail/key` and
      `mail/password`, never in the settings.
    - **slack**, **teams**, **chat**: the installation of FadoDB's
      app in the client's workspace, made by the client's
      administrator once; its tokens are secrets of a connection
      (ADR-0045, item 6). A self-hosted server may use an app the
      client registered under its own name, with the same settings.
    - **sms**: a provider and its key. The outbox keeps how many
      messages, and how many parts of each, were sent, so that a
      hosting can bill them.
    - **push**: nothing to set up. Told nothing, the server calls the
      four push services, and no other host; `"notify": {"push":
      false}` turns it off, and the pages then offer no phone.

    A channel not set up is no fault of the class: the engine lets its
    action run, reach nobody and return `missed: "everybody: Send SMS
    is not set up on this server"` (item 10), and the server's start
    says which channels are set up. Each service's host joins the
    hosts the server may call (ADR-0045, item 7) when its channel is
    set up.

13. **Escalation is a timed transition, drawn by the designer.** No
    property of a state says "if nobody acts". The designer draws a
    timed transition (ADR-0047) into a state of its own, `escalated`,
    whose door sends to whoever handles escalations. A move back into
    the same state would enter it again and send the same message
    again to the same people, which is why it is not the way.

14. **Who edits at once is the designer's tool's**, not a word of
    the engine: two editors working on one document is "first wins"
    through the version (ADR-0055), and "one at a time" is a variable
    of the document holding who took it, read by the class's own
    access lines. Studio records how it writes that.

The class of the case, whole:

```json
{
  "name": "Expense",
  "app": "Expenses",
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
                      "message": "owner & \" asks you to approve \" & TEXT(amount) & \": \" & what"}},
            {"action": "notify.mail",
             "args": {"groups": ["\"approvers\""],
                      "subject": "\"Expense of \" & owner & \" waits for your approval\"",
                      "body": "\"Amount: \" & TEXT(amount) & \". What for: \" & what"},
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

1. On 9 December Carol files her expense. It enters `waiting`.
2. The server sends a push and a mail to each approver. Ann has an
   iPhone and an e-mail: she gets both. Bob acts for Ann on every
   class until 19 December, and is an approver himself: he gets one
   push and one mail, each saying "also for Ann Nowak". Jan turned
   mail off: he gets the push
   only, and no second push in place of the mail, since the rule sends
   him one already.
3. Bob taps the push. The expense opens on his people's page. He does
   nothing that day.
4. On 11 December, two days after Carol filed, nobody has approved.
   The engine takes `escalate`. Olga's phone shows "Escalated: expense
   of carol". She taps it and approves.

## A database that had the name

Item 1 takes the namespace `notify` for the engine. A database that a
release before this record wrote, v0.7.0 to v0.10.0, may hold actions
of its own there: the namespace was free then, and `notify.send` or
`notify.mail` is what a designer calls an action that tells somebody.

The build of this record (#351) did not think of them: such a database
was not opened at all ("the stored action notify.send does not
compile"), and the released v0.11.0 has that fault. On 2027-01-01 a
test that opens the databases of every release
(`TestADatabaseKeepsANameALaterReleaseTook`) found it, the owner was
asked, and ruled: "mend both" (this one, and the schema of ADR-0113).
It was built that day. What holds, by ADR-0150, item 2 ("a definition a
database holds is never refused when the database is opened"), in the
way ADR-0092, item 7 has it for a system table:

- **The database keeps its actions.** Each loads as it was defined, a
  rule that names it runs it, and the catalogue lists it among the
  defined ones, with its version.
- **Where one has the name of one of the six, the database's own
  stands**, and the engine's of that name is left out of that database,
  and of no other: a rule that names `notify.mail` there gets the
  database's action, with its parameters. The other five are the
  engine's, as everywhere.
- **The database defines the next version** of an action it holds
  there, as of any action of its own.
- **Everywhere else the namespace stays the engine's.** A name in it
  that the database does not hold is refused with `reserved_name`, in
  that database too.
- **Which action is one of the six is said by its definition**, and no
  longer read from its name: whom it tells, what it answers where the
  channel is not set up, and that it has no version are the engine's
  six alone.
- **A function the host program gives under a name of the namespace**
  is taken, so that a program that carried out a database's own
  `notify.send` still does.

## Open, for the owner to strike

Each of these is mine, written so that it can be refused.

- Item 1: the names `notify.mail`, `notify.sms`, `notify.slack`,
  `notify.teams`, `notify.chat`, `notify.push`. The other way:
  `mail.send`, `sms.send` and so on, the names an embedder may already
  use for its own.
- Item 3: groups looked up when the message is sent, not at the
  commit.
- Item 5: the link is always there and the designer cannot leave it
  out.
- Item 6: the server asks Slack, Teams and Google Chat for a person by
  their e-mail when the id is empty. The other way: an empty id means
  that channel does not reach the person.
- Item 6: only an administrator sets a person's addresses. The other
  way: a person sets their own mobile number, proved by a code sent to
  it.
- Item 7: Ann still gets her own message while Bob acts for her.
- Item 9: a message on a channel turned off goes to the first channel
  kept on, in the order given. The other way: it is not sent at all,
  and the person relies on what else the designer hung.
- Item 10: one person's missing address is that person's miss, and the
  action as a whole succeeds.
- Item 12: MailerSend as the first sending service.
- Item 12, as built on 2026-12-07: a mail is plain text, with no
  second part in HTML. The other way: a laid-out mail with a button,
  whose look is then somebody's to design.
- Item 12: mail goes to a mail server of the client's own only over
  an encrypted connection, and to no server whose certificate the
  machine does not trust; the one exception is a mail server on the
  machine itself. The other way: a setting that lets mail go in the
  open inside a client's network.
- Item 12: the key of the sending service and the password of the
  mail server are found under the one name `mail`, as a connection's
  secrets are, so no connection and no sign-on may be named `mail`.
- Item 10: a channel that cannot send for anybody (a key that is not
  taken, a sender the service does not know) fails the action, which
  waits and is tried again, and holds the later actions of the same
  document behind it, as any failed action does. The other way:
  everybody is named as missed and the action succeeds, so nothing
  waits and nobody is told later.
- Item 7: whoever made the move is told like any other person a rule
  names. The other way: the one who acted is left out.
- Item 12: the server sends to the phones without being told
  anything, and so calls four hosts no setting named. The other way:
  off until the settings say `"notify": {"push": true}`, as every
  other call out is off until a host is listed.
- Item 8: the key of the pushes is kept in the database. The other
  way: with the server's secrets, in its directory or its environment,
  which an operator then makes and keeps for each server.
- Item 6: a mobile number and the three ids are read by the person
  and an administrator only, and `SystemUsers` does not hold them.
- Items 5 and 8, as built on 2026-12-07: a server that was not told
  its address (no `url`) sends a phone the document's address within
  its pages, and the phone makes it whole from the page it was added
  on, so a tap opens the document. Before, such a message carried no
  address and the tap opened the first page. Answers and mails of
  such a server still have no link (ADR-0111, item 6, stands). The
  other way: a phone's message opens the document only on a server
  that was told its address.

## Consequences

- A designer adds a message to a state with one rule, and never types
  an address: a person's change of phone, of Slack workspace or of
  deputy changes nothing in a class.
- What is sent lies in the outbox and its history, for each person,
  like any other action: who was reached, on what, and who was missed.
- The server reaches outside services it did not reach before: the
  push services, a mail service, Slack, Microsoft and Google, and an
  SMS provider, each only once set up.
- Web Push needs ECDH on P-256, HKDF, AES-GCM and ES256 signatures,
  all in Go's standard library: no new dependency (`docs/dependencies.md`
  unchanged). The mail, Slack, Teams, Google Chat and SMS services are
  called over HTTPS with the client the server has, and SMTP with the
  standard library's.
- A person's record holds more that is personal: a mobile number and
  workspace ids. The person and an administrator read them (item 6),
  and a change of one is listed in the record of changes to users.
- Apple sends web push only to a page added to the home screen, on iOS
  16.4 and later; the page says so on an iPhone (Studio's record).
- Built on 2026-12-06: the six definitions in every database; whom
  one tells, with deputies; `sent` and `missed`; nobody told twice
  when an action is tried again; a person's addresses, phones and
  channels; Send to the phone by `fadodb serve`. A stand-in for the
  push services plays the case in the tests of `fado/notify`, and the
  encryption is held to the example the standard prints (RFC 8291,
  Appendix A). No real phone has been sent a message yet: that waits
  for the people's page to add one (Studio's record 0024).
- Built on 2026-12-07: Send mail, through MailerSend with the key of
  an account, or through a mail server of the client's own by SMTP;
  the settings `notify.mail` say who the mails are from and which way
  they go. The tests play MailerSend's documented replies and a mail
  server that encrypts and signs in. On 2026-12-07 a real browser was
  sent a message through Google's push service, on a copy of a test
  database. No mail has gone through MailerSend's own servers yet:
  that needs an account's key.
- Built on 2026-12-07, after the owner asked whether a press on a
  message opens the document (his test server has no `url`, so its
  messages carried no address): a message to a phone carries the
  document's address within the pages when the server has no `url`
  (`Links.Within`, `DocumentWithin`).
- Not built: Send SMS, Send Slack, Send Teams and Send Google Chat;
  finding a person in a workspace by their e-mail; the count of SMS
  for a bill.
