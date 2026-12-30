# Give a state to an agent

Dan files an invoice. The accounts payable agent chooses its cost
centre, and finance approves it. Nobody of finance looks at an invoice
before the agent has had it, and an invoice the agent cannot code goes
to a person.

A state an agent works is a state as any other. Three things make it
the agent's: the lines say who works there, the transitions say how it
ends, and one word says what the agent is asked to do.

## The class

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

For the state `coding`:

- **Who.** `rights` lets `ap-agent` alone write there, and only the
  cost centre and the note. `access.transition` lets `ap-agent` alone
  take `coded` and `cannot_code`.
- **What.** `agent`, under `states`, says by the state's name what an
  agent is asked to do there: an `instruction`, in words.
- **How it ends.** `coded`, once the cost centre is written.
  `cannot_code`, once the agent said why. `take_over`, by a person of
  finance. `took_too_long`, by time; its line is `FALSE` because
  nobody takes it by hand.

## What it does

`ap-agent` is a user of the kind agent. Ann is in the group `finance`.
Dan files three invoices from Paper Mill, FV-1, FV-2 and FV-3.

| Who | Does | Answer |
|---|---|---|
| Dan | files FV-1 | allowed |
| Dan | takes `coded` | refused, `forbidden` at `/access/transition/coded` |
| Dan | writes the cost centre | refused, `forbidden`, variable `cost_centre` |
| `ap-agent` | takes `coded`, with no cost centre written | refused, `guard_false` |
| `ap-agent` | writes the total | refused, `forbidden`, variable `total` |
| `ap-agent` | writes the cost centre | allowed |
| `ap-agent` | takes `coded` | allowed |
| Ann | approves FV-1 | allowed |
| Dan | files FV-2 | allowed |
| Ann | takes FV-2 over | allowed |
| `ap-agent` | takes `cannot_code` on FV-2 | refused, `wrong_state` |
| Dan | files FV-3, and 30 minutes pass | FV-3 is in `to_code_by_hand` |

The log of FV-1 names `ap-agent`, an agent, for the cost centre and
for `coded`. The move of FV-3 is in the log with the origin `timer`,
as the move of Dan, whose filing began the wait.

## What the agent is told

While FV-1 waits in `coding`, [`waiting`](see-what-waits-for-you.md),
asked by `ap-agent`, answers the invoice, what the agent may do with
it, and under the class what the class asks it to do there:

<!-- what waits for the agent -->
```jsonc
{
  "for": "ap-agent",
  "count": 1,
  "classes": [
    {"class": "Invoice", "count": 1,
     "agent": {"coding": {"instruction": "Choose the cost centre of this invoice from what was bought and from the supplier, and write it into cost_centre. Then take the transition coded. If you cannot tell, write why into note and take cannot_code."}}}
  ],
  "documents": [
    {"class": "Invoice", "id": "FV-1", "title": "FV-1", "state": "coding", "version": 2,
     "since": 1798624800, "created_by": "dan", "change": true,
     "transitions": [
       {"name": "coded", "to": "coded", "enabled": false, "code": "guard_false"},
       {"name": "cannot_code", "to": "to_code_by_hand", "enabled": false, "code": "guard_false"}
     ]}
  ],
  "more": false
}
```

Ann, asked the same moment, is answered the same invoice, that she
may not change it, her one transition, `take_over`, and the same
instruction: it is the class's word, and no secret of it.

## How it works

- **One word, on the state.** `agent` stands under `states`, beside
  `labels`, `descriptions` and `in_person`: from a state's name to an
  object with `instruction`. The instruction is words and no formula;
  it is the same for every document in that state, and the agent reads
  the document itself.
- **The word names nobody.** Who works the state is said by the lines,
  as for a person: a name, or a group the agent is in. A group that
  holds a person and an agent gives a state either may work.
- **The engine keeps the word and answers it, and does no more.**
  Nothing is refused, let through, run or moved because of it. Every
  answer of the table above is the lines', the rights' and the guards':
  the same class without the word answers the same.
- **The state is the agent's bounds.** What it may write there is in
  `rights`, and how it may leave in `access.transition` and the
  guards. A guard holds the agent to its work as it holds a person:
  `coded` is refused until the cost centre is written.
- **The way back is the class's to write.** Here a person takes the
  invoice over, the agent hands it on with `cannot_code`, and the time
  moves it. Nothing asks a class for any of them.
- **Any agent is told.** An agent with a loop of its own, such as the
  one a person connected, reads the instruction with what waits for
  it. The engine's own agent program makes a piece of work for each
  document that waits in such a state: see
  [Work about a document](../the-agent-runner.md#work-about-a-document).
- **Checked when the class is defined.** A name that is no state is
  refused with `unknown_state`, and an instruction that is blank or
  left out with `bad_value`. The check says nothing of the process.

See also: [See what waits for you](see-what-waits-for-you.md),
[Keep a step for the person](keep-a-step-for-the-person.md),
[The agent runner](../the-agent-runner.md).
