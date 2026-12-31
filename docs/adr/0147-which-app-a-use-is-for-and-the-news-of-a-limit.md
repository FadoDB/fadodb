# ADR-0147: Which app a use is for, the most a limit may be, and the news of a limit

- Status: Accepted (the owner, 2026-12-31: "yes, accept ADR-0147 and
  merge it when green"), who asked for the work the day before ("So, 7
  things to finish? Let's go."). Built on 2026-12-30 (see "Built").
  Amends ADR-0134 (the app a reply is counted for, and an own secret can
  be taken away), ADR-0138 (an administrator is told of a limit, and the
  operator says the most it may be) and ADR-0045 (a rule's step may name
  an app).
- Date: 2026-12-30

## Context

The engine counts what the requests over a connection use, says for
which app, and stops at a limit a person sets (ADR-0134, ADR-0138,
ADR-0141). In use, five things were missing.

- **The app.** A reply is counted for the app of the class whose rule
  asked. At Acme people ask an agent, and each question is a document
  of the class Conversation, which belongs to no app. So `usage` by app
  says "no app" for nearly everything, whether the question was about
  the expenses or about the stock.
- **The news.** At the limit the actions wait. Olga, the administrator,
  hears of it from people who ask why nobody answers.
- **The most.** The operator pays for what goes with the server's
  secrets, and may give a first limit. Any administrator can set a
  higher one the same minute.
- **What is included.** The operator lets Acme use an amount a month as
  part of what they agreed. Nothing tells Olga how much of it is left.
- **The own secret.** An administrator can set the organisation's own
  secret and replace it, and can't take it away.

## Decision

### The app a use is for

1. **A step that calls an action may say for which app**, with `app`, a
   formula that gives the name of one:

   ```json
   {
     "action": "model.ask",
     "args": {"question": "question"},
     "app": "about_app",
     "into": {"answer": "answer"}
   }
   ```

   It is worked out in the commit, with the arguments, and kept with the
   action in the outbox. What the action uses is counted for that app.

   - **A name the database has no app for**, or none, changes nothing:
     the reply is counted for the app of the class, as before. The work
     is not stopped for the sake of a count.
   - **It is for an action that goes over a connection.** Beside another
     it is refused when the class is defined, `not_allowed` at `app`,
     since nothing would be counted.

2. **It says what is counted and nothing else.** It gives no right and
   checks none, and the service that is asked is not told. `outbox` and
   a preview show it as `app`.

### What the operator says

3. **Two more words in the settings**, beside `limit`:

   ```json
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

   Both are measured as `limit` is, hold for what goes with the server's
   secrets, and are said once for connections counted together. In Go
   they are `UsageOf.Most` and `UsageOf.Included`.

4. **`most` is the highest limit anybody may set.**
   - `set_connection` with more is refused, `out_of_range` at
     `/limits/server`, and the hint says where the number is.
   - Where nobody set a limit, or somebody took it away, `most` is the
     limit.
   - When the operator lowers it under a limit that was set, the lower
     one holds from the start of the server.
   - The organisation's own secrets have no `most`. It pays for them.
   - A server whose `limit` is above its `most` doesn't start.

5. **`included` is told and stops nothing.** `list_connections` answers
   `most` and `included` to an administrator, so that a page can show
   how much of a month is left. What happens above it is between the
   operator and the organisation, and the engine knows nothing of it.

### The news of a limit

6. **Each administrator is told twice a month at most for one limit**:
   when four fifths of it are used, and when it is reached. The message
   goes over the first channel the person keeps on and can be reached on
   (ADR-0118).

   - It names the connections and says how much of the limit is used,
     in percent. It gives no amount, since a message is read on a locked
     phone.
   - A limit that is raised is told of again when it comes near.
   - It is for persons who are administrators and not disabled. An agent
     is not told.
   - A database nobody is told by (no channel is set up) works as before.
     A page reads the same from `list_connections`.

7. **That it was told is kept**, as a change of the connection made by
   nobody, `limit_near` or `limit_reached`. So a server that starts
   again doesn't say it twice, and the log tells when it was. It is kept
   before anybody is told: a server that stops in between has told
   nobody, and the page still shows it.

   In Go it is `Options.LimitNews`, a function that is given the news,
   and `notify.Notifier.Limit`, one that sends it.

### Taking an own secret away

8. **`remove_secret` takes the organisation's own secret away**:

   ```json
   {"connection": "model", "secret": "key"}
   ```

   It is a database administrator's, as `set_secret` is. The database
   keeps who did it and when, `secret_removed`, and never kept the value,
   so nobody gets it back from here: the door for agents marks the
   command as one that removes, and an agent's program asks the person
   first.

9. **Not while requests go with it.** They would fail from the next one
   on. `remove_secret` is refused with `conflict` until an administrator
   chooses the server's secrets with `set_connection`. That is two steps
   on purpose: the second says who pays from now on.

10. **It never takes the operator's.** On a connection the operator
    doesn't lend it is refused, `not_allowed`. When there is no own
    secret it answers `secret_unavailable`. In Go it is
    `Options.RemoveOwnSecret`; a program that gives none refuses the
    command, `not_supported`.

## Other ways

- **The class of a conversation says its app.** One class serves the
  whole organisation, so there is no one app to say.
- **A class of conversations in each app.** The same class many times,
  and a conversation that begins in one app and goes on in another
  would have to move.
- **An `app` in the arguments.** Each definition of an action would need
  a parameter that it doesn't send, and the engine would have to know
  its name.
- **The administrators are told by a class and its rules.** A limit is
  no document. Every database would need the class before anybody could
  be told.
- **A message for each action that waits.** That is one for each
  question people ask.
- **`remove_secret` chooses the server's secrets by itself.** Then
  somebody who only wants an old key gone changes who pays.
- **The operator takes the key away on the machine.** This works today.
  The organisation then depends on somebody else to withdraw a key of
  its own.

## Consequences

- A count by app says what the rule says. Whoever may write the class
  can name any app of the database, as they can set any variable.
- The class format has one more word. A database of an engine from
  before this refuses a class with `app` beside an action, as every word
  it doesn't know. The same holds for `most` and `included` in the
  settings: the engine is replaced first.
- No table and no column is added.
- A message about a limit is one more thing an administrator is sent.
  They turn a channel off as for every message.

## Performance

`app` is one more formula in a commit that queues an action with it, and
nothing in any other. After a counted reply the engine compares what the
month used with the limit, from memory. The write that keeps the news is
made twice a month for a limit.

## Not decided here

- A part other than four fifths, or one an administrator chooses.
- News of `included`.
- A limit for one app.

## Done when

Tests show, on SQLite and on Postgres:

- a use is counted for the app the rule names, for the class's own when
  the name is blank or unknown, and the arguments that are sent don't
  hold it;
- `app` beside an action without a connection is refused at its place;
- no limit goes above `most`, which holds where none is set and after a
  restart, and nothing stops at `included`;
- each administrator is told once that a limit is near and once that it
  is reached, not again after a restart, and again after it was raised;
- an own secret is taken away, never one in use and never the
  operator's, and the log says who did it.

The manual, the schema of the commands and the skills say how each is
used.

## Built

On 2026-12-30, all of the above. What was settled while
building:

- The app is kept beside the arguments of a waiting action, under a name
  no parameter can have. `outbox` answers it as `app`, apart from `args`.
- `limit_near` and `limit_reached` are told of the connection the limit
  is kept with, when several are counted together, and the message names
  them all.
- A limit of 0 is told of by nobody: nothing was ever let through.
- An administrator whose channel refuses the message is tried on the
  next one they keep on. A service that is down is asked four times
  more, a minute apart.
- `remove_secret` is a tool of the door for agents, as `set_connection`
  is, and `set_secret` stays none: it carries a secret, and this one
  carries only its name.
