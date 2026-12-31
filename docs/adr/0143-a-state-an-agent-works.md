# ADR-0143: A state an agent works

- Status: Accepted (the owner, 2026-12-30: "accept ADR-0143 and build it"). Built the same day (see "Built"). Amends ADR-0018 (the class format gains the word `agent` under `states`), ADR-0123 (`waiting` answers what a class asks an agent to do in a state) and ADR-0130 (an entry of the agent runner's settings gains `about`, and the runner makes its own piece of work for a document in such a state)
- Date: 2026-12-30

## Context

The owner, on 2026-12-30:

> Fado being an Agent infrastructure, why don't we have dedicated
> Agent states in our document flow? A document enters a state where
> AI Agent or multiple Agents do something and after they are finished
> they release the document to next state.

Asked whether that is an ordinary state which the class marks, or a
new kind of state with behaviour of its own:

> an ordinary state marked as worked by an agent

And his rule of 2026-12-13 for who may take a step (ADR-0124): a name
or a group says it, and "if agent is added to a group it means Agent
can take it."

What exists, and this record adds nothing to:

- **An agent is a user**, of the kind agent, with groups and a key of
  its own (ADR-0050, ADR-0071, ADR-0122). `USERKIND()` tells it from a
  person in a line.
- **The lines of a class say who works a state**: `rights` says who
  writes which variable in each state, and `access.transition` who
  takes each transition (ADR-0010, ADR-0028).
- **`waiting` answers what waits for a caller**, a person or an agent,
  in every class at once, with the transitions its lines let the
  caller take (ADR-0123).
- **A transition takes itself after a time** (`after`), and a guard
  says what must hold before one is taken.
- **The agent runner**, `fadodb agent`, runs the commands a model asks
  for and moves a document on, for a class that holds the loop: four
  states and seven transitions in the manual's `Errand`. Its settings
  name each class and state it works (ADR-0130).
- **ADR-0130 weighed this word and put it off**: "A word in the class
  format, 'an agent works this state'. It would say in the class what
  the settings say. ... Not taken now; nothing here stands in its
  way."

### What stands, tried on 2026-12-30 on main

With the classes of "An example, whole" below, without the word this
record proposes, on a server that is no sandbox. The model was a
stand-in that answers as Anthropic's Messages API does; no model was
asked. Dan files an invoice; `ap-agent` is a user of the kind agent;
Ann is in the group `finance`.

| Thing | Today |
|---|---|
| The invoice enters `coding`; `waiting`, asked as `ap-agent` | the invoice, that the agent may change it, and `coded` and `cannot_code`, each with whether its guard holds |
| `waiting`, asked as Ann | the same invoice, that she may not change it, and `take_over` |
| Dan takes `coded`, or writes the cost centre | `forbidden` |
| The agent takes `coded` with no cost centre written | `guard_false` |
| The agent writes the total, or takes `approve` | `forbidden`; `wrong_state` |
| The agent writes the cost centre and takes `coded`, with its key | the invoice is `coded`, entered by `ap-agent`; each event names the agent and its kind |
| The agent does not release | after the time of `took_too_long` the invoice is in `to_code_by_hand`; the event has the origin `timer` and the actor of the change that began the wait |
| Ann takes `take_over` while the agent has the invoice | the invoice is hers; the agent's next transition is refused, `wrong_state` |
| An action on entering `coding` makes an errand that names the invoice, and the runner works the errand as `ap-agent` | the runner runs the model's `set` and `transition`, and the invoice is `coded`. It stood in one state throughout |
| The same action gives the errand its first turn | refused: "every value of a create is a formula, written as text", and no formula makes a row. The first request reached the model with no turns |
| The agent itself asks `waiting`, makes the errand with a first turn and a key, and the runner works it | the first request holds the turn; the invoice is `coded`; the same `create` sent again with the same key makes no second errand |
| A class with `agent` under `states` | refused: `unknown field "agent"` |

So a state an agent works exists today, with its bounds, its release
and its way back. Three things are missing.

- **The class does not say what the agent is asked to do there.** The
  lines say who may; nothing says what for. An agent that comes by
  itself is told by whoever set it up, outside the class.
- **A class cannot hand a document to the runner with its task.** An
  action can make the piece of work, and cannot write its first turn.
- **Each class repeats the handing over, and the runner is told of
  each state in a file on its machine**, which a designer does not
  reach and a flow chart cannot draw.

## Decision

### The class

1. **A state says what an agent is asked to do there.** Under
   `states`, the word `agent`: an object from a state's name to an
   object with `instruction`.

   ```json
   "states": {
     "initial": "draft",
     "list": ["draft", "coding", "to_code_by_hand", "coded", "approved"],
     "final": ["approved"],
     "agent": {
       "coding": {"instruction": "Choose the cost centre of this invoice from what was bought and from the supplier, and write it into cost_centre. Then take the transition coded. If you cannot tell, write why into note and take cannot_code."}
     }
   }
   ```

   A state that has an instruction is a state an agent works. A state
   left out is as it is today.

2. **The instruction is words.** A text, not a formula: it is the same
   for every document of the class in that state, and the agent reads
   the document itself. It is not blank, and it is held to the text
   limit of the database (ADR-0021).

3. **The word names nobody.** Who works the state is said by the lines
   of the class, as for a person: a name, or a group the agent is in.
   A group that holds a person and an agent gives a state either may
   work. Nothing refuses a state with an instruction whose lines name
   people alone.

4. **The engine keeps the word and answers it, and does no more.** No
   command is refused or let through because of it, no action runs
   because of it, and no transition is taken. A document in such a
   state is changed and moved under the same lines, rights and guards
   as in any other state.

5. **Checked when the class is defined.**

   - A name that is not among the states: `unknown_state`, at
     `/states/agent/<state>`.
   - An instruction that is blank or left out: `bad_value`, at
     `/states/agent/<state>/instruction`.
   - A member other than `instruction`, or a value of the wrong JSON
     type: refused as any unknown word of a class is.

   The check says nothing of the process. It does not ask for a
   transition the agent may take, a way back to a person or a time
   limit: those are the designer's. Nothing is asked of the documents
   a class holds already.

### The answers

6. **With the class.** The word is part of the definition, answered
   and carried wherever a definition is: `get_class`, `definitions`,
   the bundle of an app, a sandbox.

7. **With what waits.** `waiting` gives each class of its answer,
   under `classes`, the member `agent`: the entries of the class's
   `agent` for the states in which a document of the page waits. A
   class that has none for those states has no such member.

   ```json
   {"waiting": {
     "for": "ap-agent",
     "count": 1,
     "classes": [
       {"class": "Invoice", "count": 1,
        "agent": {"coding": {"instruction": "Choose the cost centre of this invoice ..."}}}
     ],
     "documents": [
       {"class": "Invoice", "id": "FV-1", "title": "FV-1", "state": "coding", "version": 2,
        "since": 1798629486, "created_by": "dan", "change": true,
        "transitions": [
          {"name": "coded", "to": "coded", "enabled": false, "code": "guard_false"},
          {"name": "cannot_code", "to": "to_code_by_hand", "enabled": false, "code": "guard_false"}
        ]}
     ],
     "more": false}}
   ```

   So one answer tells an agent which documents wait for it, what it
   may do with each, and what the class asks it to do. It is answered
   to a person the same: the instruction is no secret of the class.

### The agent runner

8. **A piece of work may be about a document.** An entry of `work` in
   the runner's settings gains `about`: the name of a pointer variable
   of the entry's class. It is taken only with `"for": "nobody"`, and
   the settings are refused otherwise.

9. **With `about`, the runner makes its own work.** It asks what waits
   for the user it runs as (`waiting`), and hears of changes as it
   does today. For each document that waits in a state with an
   instruction it makes a document of the entry's class, with
   `create`:

   - the pointer names the document;
   - the turns hold one row: who `instruction`, and as words the
     instruction, then the class and the id of the document;
   - the key is made of the document's class, its id and the moment it
     entered the state, which `waiting` answers as `since`. So one
     stay of a document in a state is one piece of work, also when two
     runners ask, or one that was started again.

   The class of the work begins in the state in which the model is
   asked, so making one asks the model, and the runner works it from
   there as ADR-0130 says. The class is the designer's, as there.

10. **The agent releases the document by a command.** The model asks
    for `transition` in a block, as for any command, and the lines and
    the guard of the document's class judge it. The settings name no
    transition of the document.

11. **The work ends when the document has left the state.** After the
    commands of an answer the runner reads the document. When it is no
    longer in the state the work was made for, the runner writes the
    results, with a row that says where the document is, and takes
    `rest`; the model is not asked again. A person who takes the
    document over, and the time that moves it, end the work the same
    way.

12. **Where it writes is said once.** ADR-0130, item 9, stands: by
    itself the runner writes only in a sandbox, and an entry's
    `"writes": "anywhere"` lets it write on a server. One entry with
    `about` serves every state that has an instruction, of every
    class, so an operator says it once.

13. **Nothing else of ADR-0130 changes.** An entry without `about` is
    worked as before, and so is work for the creator. The budget and
    the ceiling are those of the work's class and of the entry.

### An example, whole

The invoice. `coding` is the state the agent works.

```json
{
  "name": "Invoice",
  "label": "Invoice",
  "plural": "Invoices",
  "title": "number",
  "description": "An invoice from a supplier: filed by whoever received it, given its cost centre by the accounts payable agent, approved by finance.",
  "variables": {
    "number":      {"type": "text", "required": true, "label": "Number", "description": "The supplier's number of the invoice, as printed on it."},
    "supplier":    {"type": "text", "required": true, "label": "Supplier", "description": "The company that sent the invoice."},
    "what":        {"type": "text", "required": true, "label": "What was bought", "description": "What the invoice is for, in the words of whoever files it."},
    "total":       {"type": "money", "scale": 2, "required": true, "label": "Total", "description": "The amount to pay, with its currency."},
    "cost_centre": {"type": "text", "label": "Cost centre", "description": "The cost centre the invoice is charged to. The agent writes it; finance writes it when the agent could not."},
    "note":        {"type": "text", "label": "Note", "description": "Why the agent could not choose a cost centre, in its words."}
  },
  "states": {
    "initial": "draft",
    "list": ["draft", "coding", "to_code_by_hand", "coded", "approved"],
    "final": ["approved"],
    "labels": {"draft": "Draft", "coding": "Coding", "to_code_by_hand": "To code by hand", "coded": "Coded", "approved": "Approved"},
    "descriptions": {
      "draft":           "Whoever received the invoice writes it down.",
      "coding":          "The accounts payable agent chooses the cost centre.",
      "to_code_by_hand": "The agent could not choose, or took too long: finance chooses the cost centre.",
      "coded":           "The cost centre is chosen; finance approves the invoice.",
      "approved":        "Finance approved the invoice. It changes no more."
    },
    "agent": {
      "coding": {"instruction": "Choose the cost centre of this invoice from what was bought and from the supplier, and write it into cost_centre. Then take the transition coded. If you cannot tell, write why into note and take cannot_code."}
    }
  },
  "transitions": [
    {"name": "file", "label": "File", "from": "draft", "to": "coding",
     "description": "Whoever wrote the invoice down hands it on to be coded."},
    {"name": "coded", "label": "Coded", "from": "coding", "to": "coded", "guard": "NOT ISBLANK(cost_centre)",
     "description": "The agent chose the cost centre and releases the invoice."},
    {"name": "cannot_code", "label": "Cannot code", "from": "coding", "to": "to_code_by_hand", "guard": "NOT ISBLANK(note)",
     "description": "The agent could not choose; it wrote why into the note and hands the invoice to finance."},
    {"name": "took_too_long", "label": "Took too long", "from": "coding", "to": "to_code_by_hand", "after": "30m",
     "description": "The agent did not release the invoice in time; it goes to finance."},
    {"name": "take_over", "label": "Take over", "from": "coding", "to": "to_code_by_hand",
     "description": "Finance takes the invoice from the agent."},
    {"name": "coded_by_hand", "label": "Coded by hand", "from": "to_code_by_hand", "to": "coded", "guard": "NOT ISBLANK(cost_centre)",
     "description": "Finance chose the cost centre."},
    {"name": "approve", "label": "Approve", "from": "coded", "to": "approved",
     "description": "Finance approves the invoice."}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER() OR USER() = \"ap-agent\" OR INGROUP(\"finance\")",
    "delete": "FALSE",
    "transition": {
      "file":          "CREATEDBY() = USER()",
      "coded":         "USER() = \"ap-agent\"",
      "cannot_code":   "USER() = \"ap-agent\"",
      "took_too_long": "FALSE",
      "take_over":     "INGROUP(\"finance\")",
      "coded_by_hand": "INGROUP(\"finance\")",
      "approve":       "INGROUP(\"finance\")"
    }
  },
  "rights": {
    "*":               {"*": {"write": "FALSE"}},
    "draft":           {"*": {"write": "CREATEDBY() = USER()"}},
    "coding":          {"cost_centre": {"write": "USER() = \"ap-agent\""}, "note": {"write": "USER() = \"ap-agent\""}},
    "to_code_by_hand": {"cost_centre": {"write": ["finance"]}}
  }
}
```

- **Who**: in `coding` only `ap-agent` writes, and only the cost
  centre and the note; only `ap-agent` takes `coded` and
  `cannot_code`.
- **What**: the instruction.
- **How it ends**: `coded`, once the cost centre is written;
  `cannot_code`, once the agent said why; `take_over`, by a person of
  finance; `took_too_long`, by time.

The class of the work: the manual's `Errand` with six changes. It
names the document it is about and has no `asked`; its title and its
description say so; it begins in `asking`; only an agent makes one;
whoever made it works it; and finance reads it.

```json
{
  "name": "Errand",
  "label": "Errand",
  "plural": "Errands",
  "title": "TEXT(about)",
  "description": "A piece of work an agent does on a document: what it was asked, every turn of the work, and what it took.",
  "variables": {
    "about":       {"type": "ref", "required": true, "label": "About", "description": "The document the agent works."},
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
    "initial": "asking",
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
    "read":   "CREATEDBY() = USER() OR INGROUP(\"finance\")",
    "create": "USERKIND() = \"agent\"",
    "update": "CREATEDBY() = USER()",
    "delete": "FALSE",
    "transition": {
      "ask":       "CREATEDBY() = USER()",
      "claim":     "CREATEDBY() = USER()",
      "go_on":     "CREATEDBY() = USER()",
      "rest":      "CREATEDBY() = USER()",
      "nobody":    "FALSE",
      "abandoned": "FALSE"
    }
  }
}
```

The settings of the runner, started with the key of `ap-agent`:

```json
{
  "server": "https://fado.acme.example",
  "work": [
    {
      "class": "Errand",
      "state": "answered",
      "reads": "reply",
      "turns": "turns",
      "claim": "claim",
      "on": "go_on",
      "rest": "rest",
      "for": "nobody",
      "about": "about",
      "writes": "anywhere"
    }
  ]
}
```

The case:

1. Dan writes invoice FV-1 from Paper Mill, "Printer paper, 20 boxes",
   840.00 PLN, and takes `file`. The invoice is in `coding`.
2. The runner, as `ap-agent`, is answered FV-1 by `waiting`, with the
   instruction of `coding`. It makes an errand about `Invoice:FV-1`
   whose first turn is the instruction. Making it asks the model.
3. The model asks for two commands: `set` the cost centre to "410
   Office", and `transition` `coded`. The runner runs them as
   `ap-agent`. The invoice is `coded`, entered by `ap-agent`, and
   waits for Ann. The runner finds the invoice gone from `coding`,
   writes the results and lets the errand rest.
4. Had the model not known, it would write why into the note and take
   `cannot_code`. Had it done nothing for 30 minutes, the invoice
   would move by itself. Either way finance has it in
   `to_code_by_hand`.
5. Ann may take the invoice from the agent at any moment, with
   `take_over`.

## Details settled while building

- **The limit of an instruction** is the one a label and a description
  are held to, 65,536 code points, the text limit of a new database:
  the class is checked before a database and its own limit are at
  hand. Past it the instruction is
  refused with `bad_value`, at `/states/agent/<state>/instruction`. An
  entry that is `null` is an instruction left out.
- **A change of the word is a change of behaviour**, as a change of a
  description is: it asks nothing of the documents a class holds, and
  it makes a new version of the class.
- **`waiting` gives the member to whoever asks**, a person as an
  agent, and to a caller that asks for somebody. A page gives the
  instruction of the states on it and of no other.
- **The first turn says the state too**: the instruction, an empty
  line, and "The document is Invoice FV-1, in the state coding." The
  runner reads the state back from that line when it asks whether the
  document has left it (item 11).
- **The key of a piece of work has the state in it**: the document's
  class, its id, the state and the moment it entered it. A document
  that goes from one state with an instruction to another within one
  second has a piece of work for each.
- **One entry of the settings takes `about`.** A second is refused when
  the settings are read, as `about` is with work for the creator.
  Which state takes which of several is not decided.
- **What the runner hears** (item 9). With `about` it asks to hear of
  every document made and every state entered, in every class it may
  read. When a document of another class entered a state, it asks
  `waiting` for that class. When it hears nothing for a whole wait, 50
  seconds unless it is told otherwise, it asks `waiting` for every
  class: that finds a state that was given its instruction meanwhile.
  It reads 10 pages of 1,000 documents at the most in one look.
- **A piece of work the database refuses to make** is one line of the
  runner's output, the step `make` with the code of the refusal. It is
  tried again at the next look at every class, not before.
- **The runner makes no work about a document of the class of the
  work.**
- **The row that ends the work** has the code `left_the_state`, and
  says where the document is. A document the runner may read no more
  has left its state too. The runner's own output has a line for the
  step `rest`, and none for `go_on`.
- **A piece of work the runner did not begin**, whose first turn is
  not its own, is never ended by where a document is.
- **Making the work is the runner's own step**, as claiming one is,
  and is not held to `writes`. What the model asks for is, as before.
- **The sign of the door for agents is unchanged.** It does not yet
  tell an agent to look for the instruction under the class; the
  answer of `waiting` holds it, and the skill for operating says where.

## Built

On 2026-12-30, in one pull request with this record.

- **The class.** `agent` under `states`, kept with the definition and
  checked when a class is defined (`internal/model`). Tests: what is
  kept and answered, each refusal of item 5, that the word adds no
  finding to a class of any process, and that a change of the word is a
  change of behaviour alone.
- **`waiting`.** The member `agent` under each class of the answer
  (`internal/store`), and its words in the generated chapter of the
  commands and in the description of the commands for other languages.
  Tests: an agent and a person asked alike, one entry for a state
  however many documents wait in it, a page that gives the states on
  it alone, a class with no such state, a database opened again, a
  class given the word while it holds documents, and a play of ten
  steps answered the same by the class with the word and without it.
- **The runner.** `about` in an entry of the settings, the work it
  makes, what it hears, and where the work ends (`internal/agent`).
  Tests against a server with a stand-in for the model: the section of
  the manual played whole; one stay one piece of work, also for a
  runner started anew; a person who takes the document over; a server
  that is no sandbox without `"writes": "anywhere"`; a state given its
  instruction while a document waits in it, and a piece of work the
  database refused and then took; a runner whose wait lasts 40 seconds
  making the work at once for a document that enters such a state, and
  for one made in it.
- **The manual.** A guide, "Give a state to an agent", whose class and
  table a test plays; the section "Work about a document" of the
  chapter on the agent runner; the word in the chapter on the class
  and in the guide on what waits. The skills for designing and for
  operating say what works.
- **Faults planted** in each part, one at a time, were caught by the
  tests, but for two: a refused piece of work asked about again at
  once, which costs a request and changes no answer, and a `return`
  that changes nothing.

Not built, as "Not decided here" says, and nothing of a face.

## The owner's words, and what is the writer's

The owner's: that a document enters a state in which an agent, or
several, do something and then release it to the next state; that this
is an ordinary state, marked as worked by an agent, and no new kind of
state; and that an agent in a group may take what the group may.

The writer's, each his to strike:

- item 1: the name `agent`, its place under `states`, and an object
  for each state, so that more may be said there later without a new
  word;
- item 2: that the instruction is words and no formula;
- item 3: that the word names nobody, and that a state with an
  instruction whose lines name only people is not refused;
- item 4: that the engine does nothing with the word but keep it and
  answer it;
- item 5: the codes and the places, and that the check says nothing of
  the process;
- item 7: that `waiting` answers the instruction, and under each class
  and not with each document;
- items 8 and 9: the member `about`, that the runner makes the work
  and no action of the class does, what the first turn holds, and the
  key;
- item 11: that the work ends when the document has left the state,
  without the model being asked again;
- item 12: that one entry's `writes` covers every such state;
- the example: its classes, its names and its lines.

## Consequences

- The class format gains one optional word; a class without it means
  what it meant. The storage and the bytecode are unchanged. The
  answer of `waiting` gains one member, and an entry of the runner's
  settings one.
- An agent with a loop of its own, such as the one a person connected,
  is told by the class what to do with a document that waits for it,
  in the answer that tells it the document waits.
- A class an agent works needs one state for it, and neither an action
  nor a variable for the loop. The loop is in the class of the work.
- One entry of the runner's settings serves every state that has an
  instruction. A designer adds such a state without the operator.
- The work of an agent on a document is a document: its turns, the
  tokens it took and the limit it stopped at. Who reads it is the read
  line of its class.
- A designer's tool can show the word as one setting of a state, and
  draw such a state apart on a flow chart.
- The way back to a person stays the designer's to write. A document
  in a state no agent comes to waits there, as it would for a person
  who does not come.

## Not decided here

- **Several agents on one document at the same time.** One after
  another is several states. At once, each would work a piece of work
  of its own and the document would move when all are done, as several
  people are asked today; how a class says it is not decided, and it
  was not tried.
- **A class of the work that comes with the engine**, so that no
  designer writes it.
- **A limit of tokens said for a state.** The work's own budget holds.
- **An instruction that reads the document**, or that differs by a
  condition.
- **Such a state worked for the person who made the document**, with
  `"for": "creator"`.
- **Several classes of work on one server**, and which state takes
  which.
- **What a face shows**: the word in the properties of a state, the
  state on a flow chart, the work on the page of the document.

## To be tried before it is claimed

Items 9 to 11 are built, and tried with a stand-in for the model (see
"Built"). Still to be tried:

- **A model.** Every trial here had a stand-in.
- **Many documents entering such a state at once**, and an answer of
  `waiting` longer than one page.
- **A document that enters the state a second time**: a second piece
  of work, with a key of its own.
- **A runner stopped between making a piece of work and working it.**
  The work's own timer brings it back to rest, and nobody asks the
  model again for that stay.

## Alternatives

- **A new kind of state**, which the engine treats differently: it
  starts the agent, keeps people out while the agent works, and moves
  the document when the agent is done. Not taken, on the owner's word.
  A step is a person's today and an agent's later, and a step that a
  person and an agent share must stay possible.
- **An action on entering the state hands the document over.** It
  works today, and was tried. It cannot write the first turn, every
  class repeats it, an agent with a loop of its own needs none, and
  the class still does not say that an agent works there.
- **The mark is read from the lines**: a state is an agent's when its
  lines name only agents. A group's members are not in the class, so
  the class alone could not say it, and the lines hold no instruction.
- **The description of the state is the instruction.** A description
  tells people and agents what a document waits for, and a face shows
  it as help. An instruction tells an agent what to do. A state has
  use for both.
- **The word names the agent.** It would say who a second time, beside
  the lines, and the two could differ.
- **The runner's settings go on naming each class and state.** What an
  agent is asked to do stays out of the class, where its designer does
  not see it.

## Performance

Not measured. Nothing is added to the path of a commit. Defining a
class checks one more map. `waiting` looks once at each class of its
answer and adds the words of the instructions it gives.
