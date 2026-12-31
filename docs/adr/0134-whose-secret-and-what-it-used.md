# ADR-0134: Whose secret a request goes with, and what it used

- Status: Accepted (the owner, 2026-12-22: "accept ADR-0134, and merge
  #394 when green"), after he asked for the building the same day:
  "yes, start building it, begin with the engine". Built on 2026-12-22
  (see "Built").
  Amended by ADR-0139 (a use is saved by the log's writer), ADR-0141
  (a connection may be counted with another) and ADR-0147 (a rule says
  which app a use is for, and an own secret can be taken away).
- Date: 2026-12-22

## Context

An action may ask a model, or any service that is paid for by use
(ADR-0045, ADR-0130). Its request carries a secret of its connection,
and whoever holds that secret pays.

Often two parties stand behind one server. The operator runs it, and
an organisation uses it. The operator may give the server a key of its
own for a model, so that the organisation starts at once. The
organisation may later prefer its own key, on its own account.
Two things are missing for that:

- **A connection has one set of secrets.** `set_secret` (ADR-0126)
  writes over the file the operator put there. An administrator who
  sets the organisation's key destroys the operator's, and nobody can
  go back. If the operator gives the key in the environment, the
  administrator is refused altogether.
- **Nothing says what was used.** The reply of a model says how many
  tokens it took. An action can return that number and a class can keep
  it, but only class by class, and only where somebody thought of it.
  No one can answer "how much did we use this month, who, and in which
  app?".

What holds already, and stays: the engine stores no secret (ADR-0045,
item 6), no answer holds one, and `set_secret` is no tool of an agent
(ADR-0126).

## Decision

1. **The operator says which connections it lends its secrets for.**
   The settings gain `outbound.lent`, a list of connections:

   ```json
   {"outbound": {"connections": {"claude": ["api.anthropic.com"]}, "lent": ["claude"]}}
   ```

   A lent connection has two sets of secrets, kept apart: the server's,
   which the operator gives as before, and the organisation's own. The
   own ones are in `<secrets-dir>/.own/<connection>/<secret>`. No
   connection can be named `.own`. A server with a lent connection and
   no `--secrets-dir` does not start.

2. **`set_secret` on a lent connection writes the organisation's own
   secret.** It never touches the operator's, and a secret in the
   environment is no obstacle, since nothing is shadowed. On any other
   connection it does what it did.

3. **`set_connection` says which of the two is used, for an
   administrator:**

   ```json
   {"connection": "claude", "secrets": "own"}
   ```

   - `secrets` is `own` or `server`. A lent connection starts with
     `server`.
   - `own` is refused with `secret_unavailable` while a secret that the
     definitions read over the connection is not among the own ones.
   - An administrator may change it at any time. The next request goes
     with the secrets chosen. Nothing restarts.
   - Each change is kept with who and when, among the connection's
     changes.
   - A connection that is not lent is refused with `not_allowed`: it
     has one set of secrets.

4. **A request never falls back to the other set.** When the own secret
   is chosen and is missing, or the service refuses it, the action
   fails and says so. The organisation chose who pays, and a failure
   does not change that. This holds after the operator takes a
   connection off `outbound.lent` too: what was chosen stays chosen.

5. **`list_connections` lists the connections, for an administrator:**
   each with whether it is lent, which secrets it uses, who chose them
   and when, whether each secret is there (as ADR-0126, item 1, says
   it), the same for the own ones, and what is counted on it.

6. **The operator says what to count on a connection.** The settings
   gain `outbound.usage`. It gives, by connection, paths into the body
   of a reply:

   ```json
   {
     "outbound": {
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

   `what` leads to the name of what was used, such as the model.
   `counts` names each number and where it is. The paths are those of
   `JSONVALUE`. The names are the operator's: the engine knows of no
   model and no token.

7. **Every reply on such a connection is counted**, whichever action
   sent the request, in whichever class, whichever secrets it went
   with, and in a trial (`try_action`) too. One row a reply:

   - when, and the day in the database's time zone;
   - the connection, and `own` or `server`;
   - what was used, and the counts;
   - the action, the document, its class and the app of the class at
     that moment;
   - who the action ran as, and for whom they acted.

   Only a reply with a status of 2xx is counted. A request that is sent
   again is counted again, because it is paid for again. A reply whose
   answer the action then refuses (`ok`) is counted too. A reply that
   holds none of the numbers is kept as a call without counts, so that
   it is seen. The rows are kept; none is ever deleted by the engine.

8. **`usage` answers the counts, for an administrator:**

   ```json
   {"since": "2026-12-01", "until": "2027-01-01", "by": ["what", "user"]}
   ```

   `since` is the first day and `until` the day the period ends before,
   both in the database's time zone. `by` is any of `day`, `what`,
   `user`, `app`, `class`, `document`, `action`, `connection` and
   `secrets`. It answers one row for each combination, with the number
   of calls and the sum of each count. `user` is the person: the one an
   agent acted for, when it acted for somebody. A question with more
   than 10,000 rows for an answer is refused with `out_of_range`.

## Why the operator says what to count, and not the action

An action's definition could say it, next to `ok` and `result`. It was
the first draft of this record. But a designer defines actions, and an
agent may. A second action over the same connection, without those
lines, would then use a lent key and be counted nowhere, and whoever
wrote it would not know. What is counted has to hold for the
connection, whoever writes the next action. It also leaves the format
of an action alone: an action defined years ago is counted from the
first request after the setting is there.

## Consequences

- A definition does not change, and neither does what an action
  returns.
- Which secrets a connection uses is kept in memory, as the users are,
  so a request and a message of an inlet cost what they did. It is why
  a program that serves a database holds it alone (ADR-0059, item 7).
- A counted reply is one small transaction more. It is written straight
  after the reply, before anything else is done with it. A server that
  is killed between the two has one call it did not count.
- The database grows by about 400 bytes a reply with four counts. At
  1,000 replies a day that is about 150 MB a year. Measured on 365,000
  replies on SQLite: a question about a month was answered in less than
  0.2 seconds, and one about the whole year in 0.6 to 1.6 seconds.
- What a service bills outside its replies is not counted. An example
  is a batch that is asked for in one request and answered later. It
  shows as a call without counts.
- The own secrets are files, so a backup of the database does not hold
  them. A database restored beside an empty directory fails the actions
  that used the own secret until an administrator sets it again. It
  does not turn to the operator's.
- A tool that copies the directory of secrets whole must leave `.own`
  alone, as it must leave what `set_secret` wrote.
- The counts name people. They are for administrators only.
- `list_connections`, `set_connection` and `usage` are tools of an
  agent, as the other commands of an administrator are. An agent acts
  with the rights of the person it acts for, so only an administrator's
  agent may use them. `set_secret` stays no tool of an agent.

## Not decided here

- A limit on what may be used, and what happens at it.
- What a use costs. The counts are what a price would be applied to.
- Taking the own secret away again. Until then an administrator
  replaces it, or goes back to `server`.
- Lending and counting through the library of C (ADR-0101). It gives a
  connection one set of secrets, as before.

## Built

On 2026-12-22, all of the above, in the change that proposes this
record. What was settled while building:

- `usage` counts for the person whose change set the clock when the
  clock takes a step: that is who the step runs as.
- An inlet's proof is made with the secrets its connection uses, as a
  request is.
- The name of what was used is kept up to 200 characters, and a
  connection counts at most 20 numbers.
- A number that is missing, is no number or is below zero is left out
  of the counts. The reply is still a call.
- When a row cannot be written, the count is lost and the action goes
  on. Asking the service again would use as much again.
