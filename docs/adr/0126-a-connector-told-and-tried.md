# ADR-0126: A connector, told and tried

- Status: Accepted (the owner, 2026-12-17: "accept ADR-0126"), after
  he ruled its three open questions the same day: "keep the file, 30
  days, one Test button" (see "Ruled by the owner"). Built on
  2026-12-17, on his "build ADR-0126" (see "Built").
- Date: 2026-12-16

## Context

A connector joins a server to another system: the inlets that take its
messages and the declared actions that send it requests, each naming
the connection they belong to (ADR-0045, ADR-0065). Studio shows them
under Server → Connectors, each on five words: View, Configure,
Preview, Test, Activity (Studio's record 0031). The owner kept the
whole board on 2026-12-16: "keep all, build it". The board marked
what the engine does not yet give:

- **Whether a secret is there.** An inlet's proof and an action's
  request read a secret of their connection. A server reads it again
  for every message (ADR-0059, item 5). Nothing tells an administrator
  that it is missing until a message is refused. The server says so
  only in its own log, when it starts.
- **Setting a secret.** Only the operator can, as a file on the
  server or a variable of its environment. A client's administrator
  who replaces a key at MailerSend must ask the operator.
- **What came in.** A message leaves a line in the server's log and a
  count since the server started (the manual, "A way in for messages",
  "What the server writes and counts"). A list of the messages an
  inlet refused is "Not here yet". So are messages by day.
- **A test through the real way.** `try_inlet` answers what an inlet
  would do with a message and does nothing. Nothing sends a real one
  through the address, the proof and the rules, to show that the whole
  way works.

What holds already, and stays:

- The engine stores no secret: none in a definition, an argument, an
  outbox row, an event, a preview, an error or a log (ADR-0045,
  item 6).
- A sign-in's secret never travels in a command (ADR-0071), and no
  answer holds one.
- The line of a message never holds its body, a header or a secret.

## Decision

1. **`list_inlets` and `list_actions` say, for each secret a part
   reads, whether the server can read it now:**
   `"secrets": [{"name": "signing_key", "there": true}]`. Never its
   value, its length or where it was found. Studio's status *Waiting
   for its secret* comes from it.

2. **`set_secret` sets one secret of a connection, for an
   administrator:**

   ```json
   {"connection": "mailersend", "secret": "signing_secret", "value": "…"}
   ```

   - Under `fadodb serve`, it writes `<secrets-dir>/<connection>/<secret>`,
     readable by the server's own user alone, and replaces the old one
     whole. A server without `--secrets-dir` refuses it with
     `not_supported`, as does a host program that gives no way to set
     one (`Options.SetSecret`).
   - The answer is `{}`. A secret is never answered back, by this
     command or any other.
   - It is kept as a change, with who and when and no value, among the
     connection's changes. The connection named must be one that a
     definition of the database names.
   - A secret in the environment is the operator's: `set_secret`
     refuses to shadow it, with `conflict`.

3. **A server keeps the messages of its inlets.** One row each: when,
   the inlet, the status, the code of a refusal, the document it made
   or changed, and how long it took. Never the body, a header or a
   secret. Rows older than 30 days go (`inbound.keep_days`).
   `inlet_messages` reads them, for an administrator:

   ```json
   {"inlet": "mailersend.crm", "since": "2026-12-01", "status": "refused", "limit": 50}
   ```

   It answers the rows, newest first, and the counts by day. Studio's
   Activity draws messages by day and the list of refused ones from it.

4. **`test_inlet` sends a real message through the real way, for an
   administrator.** The server signs the message with the inlet's own
   secret, as its proof says, and sends it to its own public address
   (the settings' `url`). The message passes everything a sender's
   message passes: the address, the proof, `when`, the key, the user,
   the rules.

   ```json
   {"inlet": "website.lead", "message": {"body": {"id": "test-1", "email": "test@example.com", "form": "contact"}}}
   ```

   - The answer gives each step with its time: sent, taken (the
     status), the document made.
   - The document is real and stays. Its class's own transitions file
     it away.

5. **A connector whose sender is a mail service is tested with an
   email, by the same `test_inlet`** (one Test, the owner's ruling).
   Where the inlet's connection is a mail service, `test_inlet` sends
   one email through the server's own mail (the settings'
   `notify.mail`) to an address the inlet takes, in place of a signed
   message: `test_inlet {"inlet": "mailersend.crm", "to": "test@novi.in.fadodb.com"}`.
   It sends only to an address under a domain the server's settings
   list for its inlets (`inbound.mail_domains`), so that it is never a
   way to send mail anywhere. The steps are those of item 4, with the
   mail service's time between sent and taken. There is no second
   command.

6. **Setting up a route at a mail service when a connector is
   installed is not the engine's.** The console or FadoConnect makes
   the route (MailerSend's API) and calls `set_secret` with the route's
   secret. The engine gives the command and nothing more.

## Consequences

- An administrator sees and fixes a connector without the operator,
  except where the operator keeps the secret in the environment.
- The database grows by one row a message. A busy inlet of 10,000
  messages a day keeps 300,000 rows at 30 days, about 30 MB.
- `test_inlet` needs the server to reach its own public address. A
  server behind a door that will not let it in answers with the step
  that failed.

## Ruled by the owner

On 2026-12-17, after the three questions were told to him in plain
words, the owner answered: "keep the file, 30 days, one Test button".

1. **Where a secret is kept: the file.** `set_secret` writes the file
   in the secrets folder that the operator's tools also write (item 2).
   The database keeps no secret; secrets encrypted in the database stay
   with the 2.0 work on encryption at rest.
2. **How long the messages are kept: 30 days** (item 3,
   `inbound.keep_days`).
3. **Testing: one command.** `test_inlet` sends an email where the
   inlet's connection is a mail service, and a signed message
   otherwise (items 4 and 5). There is no `send_test_mail`.

He accepted the record the same day: "accept ADR-0126".

## Built

On 2026-12-17, on the owner's "build ADR-0126", in four steps: items 1,
2, 3, and 4 with 5. What was settled while building is mine, for the
owner to strike:

1. **`secrets_there`, beside `secrets`.** Item 1 wrote the secrets of an
   action as objects. An action's `secrets` was a list of names, which
   Studio's Connectors reads, so the names stay and `secrets_there`
   comes beside them, on inlets and actions alike.
2. **`set_secret` asks an administrator who keeps users.** A database
   without users has no administrator, and refuses it.
3. **The connection's changes are kept and not yet read.** Who set which
   secret and when is in the table `fado_connection_changes`; no command
   lists it yet.
4. **The messages are written together**, once a second or at 256, so
   that a message waits for no write of its own. Up to 4,096 wait; past
   that, and when a write fails, they are counted as lost and not kept.
   A server that stops writes those that wait.
5. **A mail service is told by the address.** Nothing marks a connection
   as a mail service, so `test_inlet` sends an email when it is given
   `to`, and a signed message otherwise. It waits 25 seconds for the
   email to come back, and says `waited` with `no_message` when it does
   not.
6. **The server sends its own test message past the outbound rules**,
   which keep its own addresses out, with a client of its own, to the
   settings' `url`.
7. **New options**: `SetSecret`, `InletKeepDays`, `SendToSelf`,
   `SendTestMail` and `InletMailDomains`; new settings:
   `inbound.keep_days` and `inbound.mail_domains`; new code: `conflict`.

Not built: a command that lists a connection's changes; Studio's Test,
Activity by day and *Waiting for its secret*, which read these commands.

