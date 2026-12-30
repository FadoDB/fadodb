# The agent runner

A person's own agent, such as Claude, works with FadoDB in a loop: it
reads through [the door for agents](the-door-for-agents.md), acts,
looks at what came back and goes on. A model that a class asks in a
rule has no such loop: one request, one answer, and nobody carries out
what the answer asks for. `fadodb agent` is the program that does. It
runs beside a server, hears of a document whose answer waits, runs the
commands the answer asks for, writes what each answered into the
document, and moves it on so that the rule asks the model again.

This chapter is for the developer who runs a server and the designer
who writes a class an agent works: the class, the settings, how a
person allows the runner, what it writes back, and where it stops. A
test plays the chapter against a server, with a stand-in for the model.

The runner is a caller as any other. It reaches the server only
through the door for agents. It holds no key of a model and calls no
model: the server asks the model, through an action
([Asking a model](../actions.md#asking-a-model)).

## The story

Acme runs FadoDB at `fado.acme.example`. Olga keeps the database. Dan
has no agent of his own. He asks for a piece of work, an **errand**,
and closes his laptop. The work goes on without him, and the result
and the agent's next question wait in the errand.

## The action

The action asks a model with every turn of the work, not with one
text: `turns` is a list that goes out in the request
([a list in a request](../actions.md#a-list-in-a-request)). It answers
the reply, and the tokens the request and the reply took.

<!-- the action -->
```jsonc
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

## The class

The class is the loop. Its states are the four places an errand can
stand: the person may ask (`open`), the model is asked (`asking`), the
answer waits for the runner (`answered`), the runner works
(`working`).

<!-- the class -->
```jsonc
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

- **`came` is taken by the engine**, when the answer or the failure is
  in. It leads to `answered`, where the runner finds the errand.
- **`claim`, `go_on` and `rest` are the runner's.** The class gives
  them to whoever acts for the person who made the errand:
  `CREATEDBY() = ACTINGFOR()`. Nobody else takes them.
- **`nobody` and `abandoned` are timers.** An errand no runner took
  comes back to `open` after two minutes, and one whose runner did not
  come back after fifteen.
- **The budget is the guard of `go_on`.** The action returns the
  tokens, the rule on `came` adds them up, and `go_on` is refused once
  `spent` reaches `budget`.

The instruction here is the shortest that shows the loop. A real one
names the commands the door offers and says how the work is to be
done; it is the class's author's to write.

## The settings

The runner is told what it works in a file:

<!-- the settings -->
```jsonc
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
      "rest": "rest"
    }
  ]
}
```

<!-- the members of the settings -->
| Member | What it says | When it is not given |
|---|---|---|
| `server` | the server it works at | it is needed |
| `client` | the id an administrator added it under | needed for work for the creator |
| `listen` | its own address, where a person allows it | needed for work for the creator |
| `work` | one entry for each state of a class it works | it is needed |
| `class`, `state` | where documents wait for it | they are needed |
| `reads` | the text variable that holds the model's words | it is needed |
| `turns` | the `rows` variable it writes to, with the columns `who` and `words` | it is needed |
| `claim` | the transition that takes a document | it is needed |
| `on` | the transition it takes when it ran commands | it is needed |
| `rest` | the transition it takes when the words asked for none | it is needed |
| `for` | `creator`: it acts for the person who made the document. `nobody`: it acts as itself | `creator` |
| `writes` | `sandbox`: by itself it writes only in a sandbox. `anywhere`: the operator lets it write on this server | `sandbox` |
| `most_steps` | the most times it moves one document on for one question | 50 |
| `commands` | the commands it runs, when it is to run fewer than the door offers | every command the door offers the caller |

It is started with the file, and runs until it is stopped:

```sh
fadodb agent --settings agent.json
```

## A person allows it

For a person the runner acts as that person's agent, and never as
more. Olga adds it once, as a client of the door for agents
([connecting a client](signing-in.md#connecting-a-client)):

<!-- olga adds the runner -->
```sh
fadodb exec add_client '{"id": "agent", "name": "The agent", "redirect_uris": ["http://127.0.0.1:8090/agent/callback"], "address": "/mcp"}'
```

Dan allows it once. His browser opens the runner's own address,
`/agent/allow`. The runner sends it on to the server's page, which
asks Dan in the server's own words what the agent may do. Dan allows
it, and the server sends his browser back to the runner, at
`/agent/callback`, with a code. The runner is given a pass for it and
keeps the pass in its directory of passes, closed to every other user
of the machine.

From then on the runner works Dan's errands as `dan~agent`, with Dan's
groups as they are at each request. Every command it runs is in the
log as the agent's, for Dan. Dan ends it on his account page, or with
the command `end_grant`; the runner then forgets his pass and does
nothing more for him.

- **The two pages are all the runner answers.** `/agent/allow` takes
  one thing, `back`: an address of the server to send the person to
  afterwards. An address of anybody else is not followed.
- **A runner behind a proxy** is told the address people reach it at,
  with `--callback`. It is one of the addresses the runner was added
  with.
- **Without a pass the runner does nothing for a person.** A page that
  lets a person ask reads the person's grants first (`list_grants`),
  and sends them to the runner's address when there is none.

## Dan asks

Dan makes an errand with his words as the first turn, and asks:

<!-- dan asks -->
```sh
fadodb exec create '{"class": "Errand", "id": "E-1", "values": {"asked": "How many errands have I asked for?", "turns": [{"who": "person", "words": "How many errands have I asked for?"}]}}'
fadodb exec transition '{"class": "Errand", "id": "E-1", "transition": "ask"}'
```

The rule sends the turns to the model. The model answers that it will
count, and asks for the command in a block of the kind `do`:

<!-- the model asks for a command -->
````text
I will count them.

```do
{"command": "count", "args": {"class": "Errand"}}
```
````

The errand enters `answered`. The runner claims it, runs `count`
through the door as `dan~agent`, adds two rows to the turns, and takes
`go_on`. The rule asks the model again, now with the result in front
of it, and the model answers in words:

<!-- the model answers -->
```text
One: this one.
```

That answer holds no block, so the runner adds it to the turns and
takes `rest`. The errand is `open` again, and its turns are the whole
work:

<!-- the turns -->
```jsonc
[
  {"who": "person", "words": "How many errands have I asked for?"},
  {"who": "agent", "words": "I will count them.\n\n```do\n{\"command\": \"count\", \"args\": {\"class\": \"Errand\"}}\n```"},
  {"who": "results", "words": "[{\"command\":\"count\",\"ok\":true,\"answer\":{\"count\":1}}]"},
  {"who": "agent", "words": "One: this one."}
]
```

## A block

A block of the kind `do` holds one JSON object: `command`, the name of
a command, and `args`, its object, as [the commands](commands.md) take
them.

- **Several blocks run in the order they stand.**
- **After a command is refused, the blocks after it are not run.** A
  later command mostly stands on an earlier one.
- **A refusal is a result, not a failure.** The model reads the code,
  the place and the hint the database gave, and mends its command.
- **A block inside a block of another kind is an example**, and is not
  run. Neither is a block the answer did not close: an answer cut
  short runs no half command.
- **A command is run once.** One that takes a key is sent with a key
  made of the document, its version and the block's place. One that
  writes and takes no key is not sent again when its answer did not
  arrive.

A row of results is a JSON list, one object for each block: `command`,
`ok`, and `answer` or `error`. The runner refuses some blocks itself,
with a code of its own:

<!-- the runner's own codes -->
| Code | When |
|---|---|
| `bad_block` | the block holds no JSON object with `command` and `args` |
| `not_offered` | the door offers the caller no such command, or the settings leave it out |
| `not_a_sandbox` | the command writes, and the server is not a sandbox |
| `not_run` | a command before it was refused |
| `no_answer` | the answer did not arrive, so whether the command ran is unknown |
| `no_more_steps` | the class's budget or the runner's ceiling is reached |

An answer too long for a row is cut: its result says `"cut": true`,
and `length`, how many signs it had.

## Where it writes

By itself the runner writes only in a sandbox
([a sandbox](apps.md#a-sandbox-of-a-database)). Where `whoami` says the server is a
sandbox, it runs every command the door offers the caller. On any
other server it runs the commands the door marks as reading, and
answers one that writes without running it:

<!-- not a sandbox -->
```jsonc
[{"command":"create","ok":false,"error":{"code":"not_a_sandbox","message":"not run: create writes, and this server is not a sandbox. By itself the agent writes only in a sandbox; here the person does it, or an operator allows it in the runner's settings"}}]
```

On a server that makes sandboxes of its own
([The sandboxes of a server](serving-a-database.md#the-sandboxes-of-a-server))
the model names one in the command, and the runner runs it: the server
carries it out there. The document the person asked in, its turns and
the key of the model stay where they are.

<!-- the model works in a sandbox -->
````
I make one in the sandbox.

```do
{"command": "create", "args": {"class": "Errand", "id": "E-2", "values": {"asked": "made by the agent"}, "sandbox": "trial"}}
```
````

By itself the runner makes no sandbox: `make_sandbox` writes on the
server, and a person sends it.

An operator who wants the agent to write on a server says so for that
piece of work, with `"writes": "anywhere"`. In either case the server
refuses what the person may not do.

## Where it stops

- **At the budget.** When the guard of `go_on` does not hold, the
  runner takes `rest` instead. The commands of that answer ran, and
  the results say that the work rests there.
- **At its own ceiling.** After `most_steps` rows of results for one
  question, it runs no more for that question.
- **When the person moves the document.** A class that lets the person
  stop gives them a transition out of the states the work passes
  through. The runner's next transition is then refused, and it lets
  the document go.
- **When it dies.** A document it had claimed comes back by the
  class's timer. The runner does not take it up again by itself: the
  person asks again, and the turns show what was asked for last.

## Work nobody asks for

With `"for": "nobody"` the runner acts as itself: a user of the kind
agent, with a key, in the groups an administrator gave it
([setting an agent up](the-door-for-agents.md)). It is given the key
as `fadodb exec` is, in `FADODB_KEY` or with `--key-file`. That is for
a class whose documents no person asks about: an invoice that arrived,
an approval that waits.

## What it writes of its own

One line of JSON for each claim and each command, to standard output:
when, for whom, the document, the step, whether it was taken and how
long. Never an argument or an answer.

```jsonc
{"time":"2026-12-21T09:30:00.120Z","for":"dan","document":"Errand/E-1","step":"claim","ok":true,"ms":4}
{"time":"2026-12-21T09:30:00.131Z","for":"dan","document":"Errand/E-1","step":"command","command":"count","ok":true,"ms":3}
{"time":"2026-12-21T09:30:00.139Z","for":"dan","document":"Errand/E-1","step":"go_on","ok":true,"ms":5}
```

## Not here yet

- A page looked at as a picture.
- A provider's own form for tools: the block of the kind `do` works
  with any model that answers in words.
- A conversation longer than a model takes at once.
- Long work at a fair cost in room. `turns` is written whole at each
  step, and the history keeps the whole document as each commit left
  it, so the room an errand takes grows with the square of its
  length. Measured with a stand-in for the model: 25 steps that each
  read a class of about 4.5 KB took 8 MB of the database, 50 took 32
  MB, and 100 took 125 MB. The time a step adds is small, under 30
  milliseconds. That is why the runner moves a document on 50 times
  for one question when its settings say nothing; raise `most_steps`
  for a piece of work only knowing what it costs.
