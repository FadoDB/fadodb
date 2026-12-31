# ADR-0130: The agent runner

- Status: Accepted (the owner, 2026-12-21: "accept ADR-0130"). Built
  the same day, on his "build ADR-0130" (see "Built"). Amended by
  ADR-0137 (an agent works in a sandbox of its server, item 9 here; its
  step 2, built on 2026-12-30) and by ADR-0143 (an entry of the settings
  takes `about`, and the runner makes its own piece of work for a
  document that waits in a state with an instruction).
- Date: 2026-12-21

## Context

A person who has an agent of their own, such as Claude, works with
FadoDB in a loop. The agent reads through the door for agents, acts,
looks at what came back and goes on, many steps for one sentence of
the person. It acts for that person, as `ann~claude.ai`, with her
groups and never more (ADR-0071, the manual's "Signing in").

Two kinds of work have no such loop.

- **A person with no agent of their own.** FadoDB Studio keeps each
  conversation with its agent as a document. A question is a
  transition, and its rule asks a model through an action (the guide
  "Asking a model"): one request for one question. When the answer
  asks for a step, Studio's page does it, so the work stops when the
  page closes.
- **Work nobody asks for.** A class can ask a model in a rule when an
  invoice arrives or an approval waits. Nothing carries out what the
  model then asks for.

On 2026-12-20 the owner asked how the agent in Studio could work as
his own agent does in his editor: "I defined the problem, Agent
analyses, asks me questions, builds something, tests, asks me another
question." Put to him one at a time, he answered:

- "1. yes, the agent keeps working": the person asks and leaves, and
  the result and the agent's next question wait for them.
- "2. yes, these three lines": in a sandbox the agent does by itself
  everything the person may do there, each step written as the
  agent's, for the person; on a server that is no sandbox it does
  nothing by itself; an administrator may allow it on a server too.
- A budget for each piece of work, at which the agent stops and asks.
- "14. yes, the loop first", and "15. yes, with the engine, public and
  general": the program is the engine's, and works any class.

What the engine has, and this record adds nothing to:

- **The door for agents** offers the commands as tools, each marked as
  reading or writing, to a caller who proves who they are.
- **An agent acts for a person** when an administrator has added it as
  a client (`add_client`) and the person has allowed it once on the
  server's page. It acts with the person's groups as they are at each
  request, until the person ends it (`end_grant`). `USER()` is the
  agent and `ACTINGFOR()` is the person, on every event.
- **An agent acts as itself** with a key, as a user of its own
  (ADR-0071, ADR-0122).
- **A transition carries values** and the version its sender read, in
  one commit; a stale version is refused (ADR-0078).
- **A program hears of changes** without asking again and again
  (`wait_for_changes`).
- **A transition takes itself after a time** (`after`).
- **An action carries a list** in its request and reads one from the
  reply (ADR-0085), and a rule keeps the reply with `into`.
- **`whoami` says when a server is a sandbox** (ADR-0110).

## Decision

1. **The loop is the class's own.** A class whose documents an agent
   works asks the model in a rule, as today, and gives the answer a
   state to wait in. From there a program runs what the answer asks
   for and moves the document on, and the rule asks the model again.
   The class format gains no word.

2. **A text asks for a command in a block of the kind `do`.** The
   block holds one JSON object: the command and its object, as the
   commands of the manual take them.

   ````
   ```do
   {"command": "validate_class", "args": {"definition": {"name": "Invoice"}}}
   ```
   ````

   - Several blocks run in the order they stand.
   - After a command is refused, the blocks after it are not run. A
     later command mostly stands on an earlier one.
   - A block that holds no such object is answered as a refusal, and
     nothing of it is run.

3. **`fadodb agent` is the program that runs them.** It runs beside a
   server and reaches it only through the door for agents, `/mcp`, as
   any agent's program does. It holds no key of a model and calls no
   model. It is no part of the engine's core.

4. **Its settings say what it works.** One entry for each state of a
   class:

   ```json
   {
     "server": "https://fado.acme.example",
     "client": "agent",
     "listen": "127.0.0.1:8090",
     "work": [
       {
         "class": "Errand",
         "state": "answered",
         "reads": "reply",
         "turns": "turns",
         "claim": "claim",
         "on": "go_on",
         "rest": "rest",
         "for": "creator",
         "writes": "sandbox",
         "most_steps": 50
       }
     ]
   }
   ```

   | Member | What it says |
   |---|---|
   | `server` | the server it works at |
   | `client` | the id the administrator added it under |
   | `listen` | its own address, for item 6 alone |
   | `class`, `state` | where documents wait for it |
   | `reads` | the text variable that holds the model's words |
   | `turns` | the `rows` variable it writes to: `who` and `words` |
   | `claim` | the transition that takes a document |
   | `on` | the transition it takes when it ran commands |
   | `rest` | the transition it takes when the words asked for none |
   | `for` | `creator`: it acts for the person who made the document. `nobody`: it acts as itself, with a key |
   | `writes` | `sandbox` or `anywhere`; see item 9. `sandbox` when left out |
   | `most_steps` | the most times it moves one document on for one question; 50 when left out (200 as accepted; lowered by the owner, see "Measured") |
   | `commands` | the commands it runs, when it is to run fewer than the door offers |

5. **It claims a document before it runs anything.** It hears of a
   document that entered the state, and takes the `claim` transition
   with the version it read. A second runner is refused and leaves the
   document alone. The class's own timer returns a document whose
   runner did not come back.

6. **For a person, it acts as that person's agent, and never as
   more.** With `"for": "creator"` it works a document only with a
   pass the person gave it.
   - An administrator adds it once, with `add_client`, for the address
     `/mcp`.
   - The person allows it once, on the server's own page, which says
     what it may do and how to end it. The runner's address has two
     pages for this and no other: one sends the person's browser to
     the server's page, one takes the code the server sends back.
   - It keeps each person's pass in a directory of its own, closed to
     every other user of the machine.
   - It hears of changes as that person's agent, so it hears only of
     what the person may read.
   - Without a pass it does nothing for that person. A page that lets
     a person ask reads the person's grants first (`list_grants`) and
     sends them to the runner's address.

   With `"for": "nobody"` it acts as itself: a user of the kind agent
   with a key, in the groups an administrator gave it. That is for
   work nobody asked for.

7. **It writes back what happened, in the commit that moves the
   document on.** It adds two rows to `turns`:
   - `who` is `agent`, and `words` are the model's words;
   - `who` is `results`, and `words` are a JSON list, one object for
     each block in its order: the command, `ok`, and the answer or the
     refusal as the server gave it, with its code, its place and its
     hint.

   A refusal is a result for the model to read and mend, not a failure
   of the runner. An answer too long for the database's text limit is
   cut, and its object says so and how long it was. When the words
   held no block, it adds the first row alone and takes `rest`.

8. **It runs a command once.** A command that takes a key (the
   manual's list) is sent with one made of the document, its version
   and the block's place, so sent again it makes no second commit. A
   command that writes and takes no key is not sent again when its
   answer did not arrive: its result says the answer is unknown. A
   document that came back by the timer is not taken up again by the
   runner; the person asks again.

9. **By itself it writes only in a sandbox.** With `"writes":
   "sandbox"` it runs every command where `whoami` says the server is
   a sandbox. On any other server it runs the commands the door marks
   as reading, and answers a command that writes with a result that
   says it was not run and why. An operator who wants the agent to
   write on a server says `"writes": "anywhere"` for that work. The
   server refuses what the person may not do in either case.

10. **The class holds the budget.** The action returns the tokens a
    request took, the class adds them up, and the guard of the
    transition that asks the model again stops at the budget. The
    runner then cannot move the document on and takes `rest`, with a
    result that says so. `most_steps` is the runner's own ceiling,
    for a class that sets no budget.

11. **A person stops it by moving the document.** A class that lets
    the person stop gives them a transition out of the states the
    work passes through. The runner's next transition is then
    refused, and it lets the document go.

12. **Its own log holds no content.** One line for each claim and
    each command: when, the document, the command, whether it was
    taken, how long. Never an argument or an answer, as the server's
    own lines hold none.

13. **It is tested as the outbox is.** A test stops the runner at
    every step, and no document is lost or worked twice.

### An example, whole

The action asks a model with every turn. The engine takes it as it
stands (`fadodb action check`, main ad07553):

```json
{
  "name": "claude.converse",
  "label": "Ask Claude with the whole conversation",
  "description": "Asks Claude through Anthropic's Messages API with an instruction and every turn of a conversation, and answers the text of the reply and the tokens the request took.",
  "params": {
    "instruction": {"type": "text", "required": true, "description": "What the model is told about its work, before the conversation."},
    "turns": {"type": "rows", "schema": {"who": "text", "words": "text"}, "required": true, "description": "The conversation so far, in its order: who spoke, agent for the model and anything else for the other side, and the words."},
    "model": {"type": "text", "description": "The model; claude-opus-5-5 when left out."},
    "effort": {"type": "text", "description": "How much work the model puts in: low, medium, high, xhigh or max. Medium when left out."}
  },
  "returns": {
    "answer": {"type": "rows", "schema": {"text": "text"}, "description": "The parts of the reply, in their order."},
    "stop": {"type": "text", "description": "Why the model stopped: end_turn when it finished, max_tokens when it ran out of room, refusal when it declined."},
    "tokens_in": {"type": "int", "description": "The tokens of the request."},
    "tokens_out": {"type": "int", "description": "The tokens of the reply."}
  },
  "connection": {"name": "claude", "secrets": ["key"]},
  "request": {
    "method": "POST",
    "url": "\"https://api.anthropic.com/v1/messages\"",
    "headers": {
      "x-api-key": "SECRET(\"key\")",
      "anthropic-version": "\"2026-10-21\"",
      "anthropic-beta": "\"server-side-fallback-2026-07-01\""
    },
    "body": {
      "model": "IF(ISBLANK(model), \"claude-opus-5-5\", model)",
      "max_tokens": 16000,
      "output_config": {"effort": "IF(ISBLANK(effort), \"medium\", effort)"},
      "fallbacks": "\"default\"",
      "system": "instruction",
      "messages": {
        "each": "turns",
        "as": "turn",
        "item": {"role": "IF(turn.who = \"agent\", \"assistant\", \"user\")", "content": "turn.words"}
      }
    }
  },
  "result": {
    "answer": {"each": "content", "as": "part", "row": {"text": "JSONVALUE(part, \"text\")"}},
    "stop": "JSONVALUE(BODY, \"stop_reason\")",
    "tokens_in": "DECIMAL(VALUE(JSONVALUE(BODY, \"usage.input_tokens\")), 0)",
    "tokens_out": "DECIMAL(VALUE(JSONVALUE(BODY, \"usage.output_tokens\")), 0)"
  }
}
```

The class is the loop. The engine takes it with that action defined
(`validate_class`, the same main): no finding.

```json
{
  "name": "Errand",
  "label": "Errand",
  "plural": "Errands",
  "title": "asked",
  "description": "A piece of work a person asks an agent for: what was asked, every turn of the work, and what it took.",
  "variables": {
    "asked":       {"type": "text", "required": true, "label": "Asked", "description": "What the person asked for, in their words."},
    "instruction": {"type": "text", "label": "Instruction", "default": "\"You work for a person through the commands of a FadoDB server. To run one, write a block of the kind do. When you are done, answer the person in words.\"", "description": "What the model is told about its work before the turns."},
    "turns":       {"type": "rows", "schema": {"who": "text", "words": "text"}, "label": "Turns", "description": "The work so far, in its order: who spoke (person, agent or results) and the words."},
    "answer":      {"type": "rows", "schema": {"text": "text"}, "label": "Answer in parts", "description": "The model's last answer, in the parts it came in."},
    "reply":       {"formula": "JOIN(answer.text, \"\")", "label": "Reply", "description": "The last answer's words, its parts joined."},
    "stop":        {"type": "text", "label": "Why the model stopped", "description": "end_turn when the model finished, max_tokens when it ran out of room, refusal when it declined."},
    "failed":      {"type": "text", "label": "Why it could not be asked", "description": "The words of the failure when the model could not be asked."},
    "tokens_in":   {"type": "int", "label": "Tokens of the last request", "description": "The tokens of the last request to the model."},
    "tokens_out":  {"type": "int", "label": "Tokens of the last reply", "description": "The tokens of the model's last reply."},
    "spent":       {"type": "int", "default": "0", "label": "Tokens spent", "description": "The tokens every request and reply of this errand took together."},
    "budget":      {"type": "int", "default": "2000000", "label": "Tokens it may spend", "description": "The tokens this errand may take; at it, the work stops and waits for the person."}
  },
  "states": {
    "initial": "open",
    "list": ["open", "asking", "answered", "working"],
    "labels": {"open": "Open", "asking": "Asking the model", "answered": "Answered", "working": "Working"},
    "descriptions": {
      "open": "The person may ask.",
      "asking": "The model is being asked.",
      "answered": "The model answered; the errand waits for the program that runs what the answer asks for.",
      "working": "The program runs the commands the answer asked for."
    }
  },
  "transitions": [
    {"name": "ask", "from": "open", "to": "asking", "label": "Ask", "description": "The person asks; the rule sends the turns to the model."},
    {"name": "came", "from": "asking", "to": "answered", "label": "The answer came", "automatic": true, "guard": "NOT ISBLANK(reply) OR NOT ISBLANK(failed) OR NOT ISBLANK(stop)", "description": "The answer, or why the model could not be asked, is in."},
    {"name": "claim", "from": "answered", "to": "working", "label": "Claim", "description": "The program takes the errand, so that no second one does."},
    {"name": "go_on", "from": "working", "to": "asking", "label": "Go on", "guard": "spent < budget", "description": "The program wrote what the commands answered; the model is asked again."},
    {"name": "rest", "from": "working", "to": "open", "label": "Rest", "description": "The answer asked for no command: the work rests until the person asks again."},
    {"name": "nobody", "from": "answered", "to": "open", "label": "Nobody took it", "after": "2m", "description": "No program took the errand in two minutes."},
    {"name": "abandoned", "from": "working", "to": "open", "label": "Abandoned", "after": "15m", "description": "The program that took the errand did not come back in fifteen minutes."}
  ],
  "rules": [
    {"on": "enter", "state": "asking", "do": [
      {"action": "reset", "variables": ["answer", "stop", "failed"]},
      {"action": "claude.converse",
       "args": {"instruction": "instruction", "turns": "turns"},
       "into": {"answer": "answer", "stop": "stop", "tokens_in": "tokens_in", "tokens_out": "tokens_out", "failed": "ERROR"}}
    ]},
    {"on": "transition", "name": "came", "do": [
      {"action": "set", "values": {"spent": "spent + tokens_in + tokens_out"}}
    ]}
  ],
  "access": {
    "read":   "CREATEDBY() = USER() OR CREATEDBY() = ACTINGFOR()",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER()",
    "delete": "FALSE",
    "transition": {
      "ask":       "CREATEDBY() = USER()",
      "claim":     "CREATEDBY() = ACTINGFOR()",
      "go_on":     "CREATEDBY() = ACTINGFOR()",
      "rest":      "CREATEDBY() = ACTINGFOR()",
      "nobody":    "FALSE",
      "abandoned": "FALSE"
    }
  }
}
```

The instruction here is the shortest that shows the loop. A real one
names the commands the door offers and says how the work is to be
done; it is the class's author's to write.

Dan makes an errand, "add a second approval above 5,000 to Expense",
writes his words as the first row of `turns`, takes `ask`, and closes
his laptop. The rule asks the model. Its answer holds a block that
reads the class. The errand enters `answered`, the runner claims it as
`dan~agent`, reads the class through the door, writes the two rows and
takes `go_on`. The rule asks the model again, now with the class in
front of it. So it goes until an answer holds no block, or `spent`
reaches `budget`.

## Not decided here

- **A sandbox made at an agent's ask.** ADR-0110 makes one by a
  command on the machine, and lists the rest as not decided.
- **A page looked at as a picture.** The model reads a picture
  already; nothing takes one for it.
- **A provider's own form for tools.** The engine cannot write it
  today: a request has no place for a JSON text as it stands, and
  `JSONVALUE` reads no object out of a reply. The block of item 2
  needs neither, and works with any model that answers in words.
- **What a server counts of its model use across classes**, and who
  chooses the model.
- **A conversation longer than a model takes at once.**
- **The commands narrowed to the one document** an agent works.
- **Whether `fadodb serve` starts the runner itself.**

## To be tried before it is claimed

- **A long piece of work.** `turns` is assigned whole at each step.
  What 200 steps cost in the size of a document's history, and how
  long one step takes beside the model's own time, is measured before
  a number is written anywhere.
- **Many people at once.** The runner hears of changes once for each
  person who allowed it.

## Built

On 2026-12-21, on the owner's "build ADR-0130": the program
`fadodb agent` (`internal/agent`, and its line in `internal/cli`), and
the manual's chapter "The agent runner", which holds this record's
action and class word for word.

What holds it:

- **The chapter is played against a server**, with a stand-in for the
  model (`TestTheChapterOnTheAgentRunner`): an administrator adds the
  runner, a person allows it on the server's own page, asks, and the
  errand comes to rest with the turns the chapter shows.
- **It writes by itself in a sandbox and not elsewhere**
  (`TestTheRunnerWritesOnlyInASandbox`): on a served sandbox, on a
  server that is none, and with `"writes": "anywhere"`.
- **It rests at the budget** (`TestTheRunnerRestsAtTheBudget`), and at
  its own ceiling of steps (`TestTheRunnerRestsAtItsCeiling`).
- **It is stopped at every step** (`TestTheRunnerStoppedAtEveryStep`):
  after it heard, after it claimed, after it ran. No errand is lost,
  and no command is run twice by the runner itself.
- **It forgets a pass its person ended**
  (`TestTheRunnerForgetsAPassItsPersonEnded`), and **works as itself**
  with a key (`TestTheRunnerWorksAsItself`).

What the building added to the decision, each small:

- **Two flags of the program**, beside the settings: `--passes`, the
  directory of item 6, and `--callback`, the address people reach a
  runner at when it stands behind a proxy.
- **`/agent/allow` takes `back`**, an address of the server to send
  the person to afterwards. An address of anybody else is not
  followed.
- **When it starts, the runner works what waited before**, and then
  what it hears of.
- **A document a person's agent makes is the agent's**: its
  `created_by` is `dan~agent`, and the log says for whom. That is the
  engine's, not this record's; a class that wants such a document to
  be the person's own says so, as the guide "Let somebody act for a
  person" does with `ACTINGFOR()`.

### Measured: a long piece of work

The first thing under "To be tried before it is claimed" was tried the
same day, and it does not hold for long work. One errand was run for
a number of steps with a stand-in for the model, the database on a
disk, three runs of each, which agreed to the byte
(`TestALongPieceOfWorkMeasured`, which runs only when it is asked).
Nobody had measured this before.

| Steps | What each step reads | Words in the turns at the end | The database's file |
|---|---|---|---|
| 1 | a count | 170 bytes | 0.7 MB, which is the database with the class and nothing else |
| 50 | a count | 6.6 KB | 2.4 MB |
| 100 | a count | 13 KB | 6.9 MB |
| 200 | a count | 26 KB | 24.3 MB |
| 25 | the class, about 4.5 KB | 112 KB | 8.9 MB |
| 50 | the class | 224 KB | 32.4 MB |
| 100 | the class | 448 KB | 125.1 MB |

- **The size grows with the square of the length.** Twice the steps
  take nearly four times the room. The history keeps the whole
  document as each commit left it, a step is five or six commits, and
  `turns` is written whole at each (item 7).
- **The time does not matter.** Beside the model's own time a step
  took 5 to 8 milliseconds with a count, and 13 to 28 with the class
  read at each step.

So the runner as built is right for work of a few tens of steps, and
too costly in room for work of hundreds with answers of a real size.
On these figures the owner lowered the ceiling of item 4 from 200
steps to 50, until the room is mended ("16. yes, 50", 2026-12-21). A
piece of work that needs more says so in its settings.
What mends it is not decided here: the turns kept where a new one
costs only itself, or a history that keeps of a list what was added.
Either changes a contract of the engine, and needs a record of its
own.

Not measured: many people at once.

## Consequences

- A person's work with an agent goes on when the page is closed, and
  every step of it is in the log: who asked, what the model said,
  which commands ran for whom, and what each answered.
- The same program serves work nobody asks for, with other settings.
- The engine's core is not changed, and no command, no word of the
  class format and no table of the store is added. The program
  `fadodb` gains one subcommand.
- A provider stays one action definition. The runner knows none.
- A class that wants the loop needs the states and the transitions of
  the example. A page that shows such a document shows its turns.
- The agent can do for a person only what that person may do, and by
  itself it writes only in a sandbox unless the operator says so.

## Alternatives

- **The runner asks the model itself.** It would hold a model's key
  and a provider's form beside the engine, and the requests would be
  on no document. Not taken: the action already keeps the key on the
  server and the answer in the log.
- **The loop stays in the page.** Nothing new beside the server. It
  stops when the page closes, which is what the owner asked to end.
- **A provider runs the loop** against the door from its own cloud.
  Less to build. It serves one provider, the server must be reachable
  from the internet, and the steps are kept outside the log.
- **A word in the class format**, "an agent works this state". It
  would say in the class what the settings say. It changes a contract
  for something a program beside the server can be told. Not taken
  now; nothing here stands in its way.
- **The runner always acts as itself, for the person by a
  substitution.** Simpler to start. A group does not pass over with a
  substitution, so the agent would act with its own groups, and a
  person could get from it what they may not do themselves.
