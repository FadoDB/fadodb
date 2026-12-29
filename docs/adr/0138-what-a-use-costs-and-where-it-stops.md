# ADR-0138: What a use costs, and the limit it stops at

- Status: Proposed. Nothing of it is built.
- Date: 2026-12-29

## Context

The database counts what the requests over a connection used, such as
the tokens of a model (ADR-0134). That record left two things open: what
a use costs, and a limit with what happens at it.

At Acme the agents ask a model all day. Olga, an administrator, can read
in the evening that they used three million tokens. She can't say "this
much a month and no more", and tokens don't tell her what it comes to,
since one model costs more than another. An agent that goes round in
circles is stopped by nobody.

The owner's words:

- 2026-12-22: "yes, agents rest until an administrator raises the
  limit."
- 2026-12-29: "engine does the stopping", and the prices stand "only in
  private settings". The source of the engine is open: it calculates and
  it stops, and it knows nobody's prices.

## Decision

### What a use costs

1. **The operator gives the rates in the settings**, beside what is
   counted. The figures here are invented:

   ```json
   {
     "outbound": {
       "connections": {"model": ["model.example"]},
       "usage": {
         "model": {
           "what": "model",
           "counts": {"read": "usage.input_tokens", "written": "usage.output_tokens"},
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

   - `name` is what the operator calls the cost.
   - `each` gives a rate for every number counted, for `per` of them.
     A reply of `small` that read 2,000 and wrote 500 costs
     2 × 7 + 0.5 × 11 = 19.5 points.
   - `what` is the name the reply gives, letter for letter. `*` is any
     name that has no rate of its own.
   - `over` is a rate for a large request: it holds for the whole reply
     when the counts of `size` add up to more than that.
   - `from` is the first day a rate holds, in the database's time zone.
     The rates of a name with a later `from` replace all its earlier
     ones, so a change can be written down before its day.

2. **A missing rate is found at the start.** The server doesn't start when
   `*` is missing, when a rate leaves out a number that is counted, or
   when a day or a size has no rate. What is free says 0.

3. **The cost is one more number of the reply.** It is worked out when
   the reply is counted, with the rate of that day, and kept beside the
   other numbers under its name. `usage` adds it up as it adds up the
   others, by person, app, day and the rest. A new rate never changes
   what was kept. It is kept unrounded.

4. **Only what went with the server's secrets has a cost.** The rates
   are the operator's. What went with the organisation's own secrets is
   billed by the service itself, at a price the operator doesn't know.

5. **The engine holds no price, and tells none.** It comes with no rate
   and no default. No command answers the rates. A mistake in them is
   reported by its place in the settings, without the figure.

### The limit

6. **An administrator sets a limit for a month**, with
   `set_connection`:

   ```json
   {"connection": "model", "limits": {"server": 500, "own": 2000000}}
   ```

   - There is one for each set of secrets, since they are measured
     differently: with the server's secrets in the cost, and with the
     own ones in the counts added up. Where the settings give no cost,
     both are in the counts.
   - `outbound.usage.NAME.total` lists the counts that are added up;
     all of them when it is left out.
   - A set that is left out stays as it was. `null` takes its limit
     away. `secrets` may now be left out too.
   - A month is a calendar month in the database's time zone.
   - Each change is kept with who and when, among the connection's
     changes.
   - A connection whose replies are not counted takes no limit.

7. **Only a person sets a limit.** An agent is refused, also one that
   acts for an administrator. What stops an agent is not the agent's to
   move.

8. **The operator may give the first limit**,
   `outbound.usage.NAME.limit`, for the server's secrets. It holds until
   an administrator sets another, and again when that one is taken away.
   Without it a new server has no limit until somebody thinks of one.

9. **At the limit nothing is sent, and the work waits.** Before each
   request the engine compares what this month used with the limit. Once
   the limit is reached:

   - the action stays in the outbox, `pending`, with the code
     `limit_reached`. It uses up none of its attempts;
   - it holds for every action on the connection, whoever wrote it and
     whenever, since the limit belongs to the connection;
   - `try_action`, where a person waits for the answer, is refused with
     `limit_reached`;
   - the rest of the database works as before: people go on, and so do
     the actions on other connections.

10. **The work goes on by itself** when a person raises the limit or
    takes it away, when the other secrets are chosen, or when the next
    month begins. Nobody sends anything again by hand.

11. **A limit remembers what it was set in.** When the settings change
    so that this is no longer counted, the requests wait as at the
    limit until a person sets a new one. 500 points never turn into 500
    tokens.

12. **`list_connections` tells an administrator**, for each limit: how
    much, in what, how much this month used, who set it and when, and
    how many actions wait. The message of `limit_reached` has no
    numbers, since other people read it.

## Why the work waits instead of failing

An action that fails is dead, and an administrator sends each one again
by hand. With invoices that a model reads, a limit reached on a Friday
would leave hundreds of dead actions on Monday, with documents standing
between two states. Waiting is what the outbox does already when a
service doesn't answer. Here it knows what it waits for.

## Consequences

- **A limit is passed by a little.** What a request uses is known from
  its reply. The requests under way when the limit is reached are
  finished, counted and used. A served database has four actions under
  way at most, beside what people try by hand.
- An answer may come weeks after its question. A document that has
  moved on by then treats it as any late answer.
- The actions of one document run in order, so later actions of a
  document wait behind one that rests.
- The settings of a server with rates are to be readable by its owner
  only. The manual will say so.
- What this month used is kept in memory and read from the rows when
  the server starts, so a request waits for no query. To be measured
  when it is built.
- No table and no column is added. The cost is a row of
  `fado_usage_counts`, and a limit is a change of its connection.
- Replies counted before the rates were there have no cost.
- An action asked again in a loop is stopped at the limit, and not
  sooner.

## Not decided here

- A ceiling the operator sets, above which no administrator can go.
- One limit for several connections, or a limit for one person, app or
  agent.
- A limit for anything but a calendar month.
- Telling an administrator that a limit is near or reached. Until then
  it shows in `list_connections`, and on the actions that wait.
- Costs and limits through the library of C (ADR-0101), which counts
  nothing yet.
