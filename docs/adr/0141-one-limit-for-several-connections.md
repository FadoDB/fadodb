# ADR-0141: One limit for several connections

- Status: Accepted (the owner, 2026-12-30: "yes, accept ADR-0141 and
  build it in the engine"), after they asked for it the same day: "yes,
  write the ADR for one shared limit". Built on 2026-12-30 (see
  "Built"). Amends ADR-0138 (a limit belongs to one connection, or to
  those counted together) and ADR-0134 (`outbound.usage` says for each
  connection what to count, or which one it is counted with).
- Date: 2026-12-30

## Context

An administrator sets how much a month may use over a connection, and at
the limit nothing more is sent (ADR-0138). A limit belongs to one
connection. One limit for several was left open there.

At Acme two agents ask the same model. One helps the designers, over the
connection `model`. The other answers everybody, over `chat`. The
operator has two connections because not every server is to have the
second agent, and because it has a key of its own. The bill is one.

Olga wants to say "no more than 500 this month". She sets 500 on both
connections, and the two may use 1,000. If she sets 250 on each, one
agent stops while the other still has half of its share.

## Decision

### In the settings

1. **One word says that a connection is counted with another**, `with`:

   ```json
   {
     "outbound": {
       "connections": {
         "model": ["model.example"],
         "chat": ["model.example"]
       },
       "usage": {
         "model": {
           "what": "model",
           "counts": {"read": "usage.input_tokens", "written": "usage.output_tokens"}
         },
         "chat": {"with": "model"}
       }
     }
   }
   ```

   What goes over `chat` is counted as what goes over `model`, at the
   same rates where there are rates, and the two share one limit. Any
   number of connections may be counted with one. In Go it is
   `UsageOf.With`.

2. **`with` stands alone.** What to count, what it costs and the
   operator's first limit are written once, at `model`. A new rate is
   then written in one place and can't be forgotten in the other.

3. **A mistake is found at the start.** The server doesn't start when
   something else stands beside `with`, or when `with` names a
   connection that is not counted, the connection itself, or one that
   has a `with` of its own.

4. **The operator says it, in the settings.** They make the connections
   and know which of them come to one bill. How much a month may use
   stays with the administrator.

### The limit

5. **The limit holds for all of them together.** As before there is one
   for each set of secrets. What went over any of the connections with
   the server's secrets counts toward `server`, and what went with the
   organisation's own toward `own`.

6. **It may be set over any of them.** `set_connection` with `chat` sets
   the same limit as with `model`, and `null` takes it away for both. A
   page that sets a limit on each connection in turn works as it did.
   The change is kept as one of `model`.

7. **At the limit nothing is sent over any of them.** The actions wait
   and go on by themselves as ADR-0138 says.

8. **`list_connections` gives the shared limit with each of them**, with
   what all of them used, and says which one it is counted with:

   ```json
   {
     "name": "chat",
     "with": "model",
     "limits": {"server": {"amount": 500, "of": ["read", "written"], "used": 312, "reached": false}}
   }
   ```

   A page sees from `with` that this is one limit and not two. How many
   actions wait is still said for each connection.

9. **`usage` stays as it is.** Every reply keeps the connection it came
   over, so an administrator sees what each of them used.

### What was there before

10. **The month so far counts.** What `chat` used since the first of the
    month is in the sum from the first start with `with`, as far as it
    was counted under the same names.

11. **The lowest limit holds until a person sets one for all.** If
    people had set 500 for `model` and 50 for `chat`, the two may use 50
    together. Nobody gets more than somebody allowed. The first limit a
    person sets, or takes away, then replaces them all.

12. **Without `with` again, each is on its own.** A limit that was set
    for all stays with `model`, and `chat` has none until somebody sets
    one. If nobody set one for all, each has its old one back.

## Other ways

- **One connection for both agents.** This works today and is the right
  answer where one connection is enough. It is not where one of them may
  be left out or has a key of its own, since both belong to a connection.
- **The administrator names the connections**, in `set_connection`. They
  would have to know why there are two, and which others there are.
- **A group with a name and a limit of its own.** That is one more thing
  to name, to list and to set. `with` needs nothing new in
  `set_connection`.
- **A page adds the two up and sets each limit anew.** It would stop
  nothing while no page is open.

## Consequences

- One agent can use up what the other needs. Whoever wants a share for
  each leaves `with` out and sets two limits.
- The limit is passed by as little as before: a served database has four
  actions under way at most, whichever connections they go over.
- No table and no column is added.
- An engine from before this refuses settings that have `with`. The
  engine is replaced first, and the settings are changed after it.
- A page that tells people that each connection has a limit of its own
  has to read `with` first.

## Performance

Before a request the engine adds up from memory what each of the
connections used. ADR-0138 measured 0.06 millionths of a second for one.
The build measures it for two and for ten. A connection without `with`
costs what it does now.

## Not decided here

- A limit for all of them and a lower one for one of them, at once.
- A limit for one person, app or agent.

## Done when

Tests show, on SQLite and on Postgres:

- two connections stop together at the limit, and both go on when it is
  raised over either of them;
- what goes with the organisation's own secrets over one of them doesn't
  count toward the limit of the server's;
- each mistake of item 3 keeps the server from starting and names its
  place in the settings;
- the lowest of two older limits holds, and the first one set after it
  replaces both, also after a restart;
- what was used before `with` was there is in the sum.

The manual's part on limits and the skill for operators say how to share
one.

## Built

On 2026-12-30, all of the above. What was settled while building:

- An older limit that was set in what is counted no more stops all of
  the connections until a person sets one. ADR-0138 (item 11) says so of
  one connection, and nobody can say whether a million tokens are more
  than 500 points.
- The operator's first limit is among the older ones: when it is the
  lowest, it holds. Once a person sets a limit for all, that one takes
  its place, and when they take it away the operator's holds again.
- A limit for the organisation's own secrets may be set over any of
  them, also over one the operator doesn't lend, as long as one of them
  is lent.
- The change that is kept names the connections it was for, so that it
  replaces their older limits after a restart too. A limit that is set
  again as it is, over another of them, is no change.
- `with` finds its connection without regard to case, as every name is
  found.
- The message of `limit_reached` names all the connections that share
  the limit, and no number.
- When it starts, the server says which connections share a limit.
- Measured in the program: the look at the limit before a request takes
  57 billionths of a second for a connection counted alone, 76 for two
  counted together and 245 for ten, and allocates nothing.
