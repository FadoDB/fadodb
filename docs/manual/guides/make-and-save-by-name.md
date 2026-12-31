# Make a document in two ways, and name its save

Finance asks the Ministry of Finance whether a bank account is on its
list of VAT payers, before a payment goes out. A check is written and
kept as a draft, or asked at once. While it is a draft it is saved;
once it is asked nobody changes it. Every button has a name, and the
flow of the class shows each.

## The call

The call to the Ministry is an action of the program that holds the
database:

```json
{
  "name": "whitelist.check",
  "params": {"nip": "text", "account": "text", "day": "date"},
  "returns": {"answer": "text", "request_id": "text", "asked_at": "text"}
}
```

## The class

```json
{
  "name": "WhitelistCheck",
  "label": "Whitelist check",
  "plural": "Whitelist checks",
  "description": "One check of a bank account on the Polish Ministry of Finance's list of VAT payers, kept as the proof that it was made.",
  "title": "nip & \" · \" & TEXT(day)",
  "variables": {
    "nip":        {"type": "text", "required": true, "label": "NIP", "list": true,
                   "description": "The tax number, NIP, of the company to be paid."},
    "account":    {"type": "text", "required": true, "label": "Account", "list": true,
                   "description": "The bank account the payment goes to, 26 digits."},
    "day":        {"type": "date", "required": true, "label": "Day asked about", "list": true, "format": "d mmm yyyy",
                   "description": "The day the question is about: the day of the payment."},
    "answer":     {"type": "text", "label": "The Ministry's answer", "list": true,
                   "description": "TAK or NIE, as the Ministry gave it. Nobody types it."},
    "request_id": {"type": "text", "label": "Request id", "list": true,
                   "description": "The Ministry's own id of the request: the proof of the check."},
    "asked_at":   {"type": "text", "label": "Answered at",
                   "description": "When the Ministry answered, as it writes it."},
    "error":      {"type": "text", "label": "Why it failed",
                   "description": "The code the call ended with when no answer came."}
  },
  "states": {
    "list": ["draft", "asked", "on_the_list", "not_on_the_list", "failed"],
    "final": ["on_the_list", "not_on_the_list"],
    "labels": {"draft": "Draft", "asked": "Asked", "on_the_list": "On the list", "not_on_the_list": "Not on the list", "failed": "Failed"},
    "descriptions": {
      "draft":           "Finance writes the question, or corrects it. Nothing has been asked.",
      "asked":           "The Ministry is asked on the way in; the answer takes a few seconds.",
      "on_the_list":     "The Ministry answered TAK. The check changes no more.",
      "not_on_the_list": "The Ministry answered NIE. The check changes no more.",
      "failed":          "No answer came. Finance corrects the question, or asks again."
    }
  },
  "transitions": [
    {"name": "keep_draft", "label": "Keep as a draft", "from": "start", "to": "draft",
     "description": "Makes the check as a draft. Nothing is asked."},
    {"name": "ask", "label": "Ask the Ministry", "from": ["start", "draft"], "to": "asked",
     "description": "Makes the check, if it is new, and asks the Ministry."},
    {"name": "save", "label": "Save", "from": "draft",
     "description": "Stores what was typed. The check stays a draft."},
    {"name": "confirmed", "label": "Confirmed", "automatic": true, "from": "asked", "to": "on_the_list",
     "guard": "answer = \"TAK\"",
     "description": "Taken by the document itself when the Ministry answers TAK."},
    {"name": "denied", "label": "Denied", "automatic": true, "from": "asked", "to": "not_on_the_list",
     "guard": "answer = \"NIE\"",
     "description": "Taken by the document itself when the Ministry answers NIE."},
    {"name": "no_answer", "label": "No answer", "automatic": true, "from": "asked", "to": "failed",
     "guard": "NOT ISBLANK(error)",
     "description": "Taken by the document itself when the call failed."},
    {"name": "correct", "label": "Correct", "from": "failed", "to": "draft",
     "description": "Finance takes the check back to correct the question."},
    {"name": "ask_again", "label": "Ask again", "from": "failed", "to": "asked",
     "description": "Finance sends the same question once more."}
  ],
  "rules": [
    {"on": "enter", "state": "asked", "do": [
      {"action": "reset", "variables": ["answer", "request_id", "asked_at", "error"]},
      {"action": "whitelist.check", "args": {"nip": "nip", "account": "account", "day": "day"},
       "into": {"answer": "answer", "request_id": "request_id", "asked_at": "asked_at", "error": "ERROR"}}]}
  ],
  "access": {
    "read": "INGROUP(\"finance\")",
    "update": "FALSE",
    "delete": "INGROUP(\"finance\") AND STATE() = \"draft\"",
    "transition": {"keep_draft": "INGROUP(\"finance\")", "ask": "INGROUP(\"finance\")", "save": "INGROUP(\"finance\")",
                   "confirmed": "FALSE", "denied": "FALSE", "no_answer": "FALSE",
                   "correct": "INGROUP(\"finance\")", "ask_again": "INGROUP(\"finance\")"}
  },
  "rights": {
    "*":     {"*": {"write": "FALSE"}},
    "start": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}},
    "draft": {"nip": {"write": ["finance"]}, "account": {"write": ["finance"]}, "day": {"write": ["finance"]}}
  }
}
```

Three of its transitions are new kinds of move:

- `keep_draft` leaves `start`, the place a check is before it is made.
  It is a **making**: taking it makes the check, in `draft`.
- `ask` leaves `start` and `draft` alike. Taken with `create` it makes
  the check in `asked`; taken with `transition` it moves a draft there.
  Either way the check enters `asked`, and the action on that entry
  asks the Ministry.
- `save` has no `to`. It **stays**: it stores what was typed, and the
  check is a draft as before.

The class names no `initial` state, so it has no making `create`. Its
`"update": "FALSE"` closes the plain save too. What is left are the
three moves it writes, each open to finance by its own line.

## What it does

Ann is in finance, Bob in sales.

| Who | Sends | Answered | The check |
|---|---|---|---|
| Ann | `create` that names no making | `required at /transition`; the hint names `keep_draft` and `ask` | |
| Ann | `create` with `"transition": "correct"` | `unknown_transition` | |
| Bob | `create` with `"transition": "keep_draft"` | `forbidden, variable nip`: the row `start` of the rights is finance's | |
| Ann | `create` with `"transition": "keep_draft"` | allowed | `draft`, version 1; the Ministry is not asked |
| Ann | `transition` `save`, with another account | allowed | `draft`, version 2 |
| Ann | `set`, with another account | allowed: it takes `save` | `draft`, version 3 |
| Ann | `transition` `ask` | allowed | `asked`, version 4; the Ministry is asked |
| Ann | `set`, with another account | `wrong_state`: `save` leaves `draft` alone | |
| the worker | the Ministry answers TAK | | `on_the_list` |
| Ann | `create` with `"transition": "ask"`, an account the Ministry does not list | allowed | `asked`, version 1; then `not_on_the_list` |

The history of the first check says each move by its name:

<!-- the events of the first check -->
| Event | Name |
|---|---|
| `created` | `keep_draft` |
| `set` | `save` |
| `set` | `save` |
| `transition` | `ask` |
| `action_run` | `whitelist.check` |
| `set` | |
| `transition` | `confirmed` |

The `set` without a name is the engine's own: it writes the Ministry's
answer onto the check. It is no caller's save, and asks no line.

## What a screen is told

Before anything is stored, a page asks which makings are open, with
`preview` and no id:

```
{"class": "WhitelistCheck", "values": {"nip": "525-000-81-98", "account": "10", "day": "2026-12-21"}}
```

The answer has the document as it would be, in no state yet, and under
`makings` each making with the state it leads to and whether this
caller may take it with these values:

<!-- the makings of the preview -->
| For | `keep_draft` | `ask` |
|---|---|---|
| Ann | to `draft`, enabled | to `asked`, enabled |
| Bob | to `draft`, `forbidden` | to `asked`, `forbidden` |

With `"transition": "ask"` the preview answers what that making would
do: the check in `asked`, and the two actions of the entry among the
rules that would run. Nothing is stored and the Ministry is not asked.

## A payment that makes its check

A making is never automatic or timed itself. A check is still made by
itself, or on the clock, by another document: the words stand on the
moves of the payment, and the action on the state they lead to names
the making.

```json
{
  "name": "Payment",
  "variables": {
    "nip":     {"type": "text", "required": true},
    "account": {"type": "text", "required": true},
    "amount":  {"type": "money", "scale": 2, "required": true},
    "pay_day": {"type": "date", "required": true}
  },
  "states": {"initial": "planned", "list": ["planned", "checking", "paid"], "final": ["paid"]},
  "transitions": [
    {"name": "large", "label": "Large payment", "automatic": true, "from": "planned", "to": "checking",
     "guard": "amount >= 15000"},
    {"name": "due",   "label": "Due", "from": "planned", "to": "checking", "after": "3d"},
    {"name": "pay",   "label": "Pay", "from": "checking", "to": "paid"}
  ],
  "rules": [
    {"on": "enter", "state": "checking", "do": [
      {"action": "create", "class": "WhitelistCheck", "transition": "ask",
       "values": {"nip": "nip", "account": "account", "day": "pay_day"}}]}
  ],
  "access": {
    "read":   "INGROUP(\"finance\")",
    "create": "INGROUP(\"finance\")",
    "update": "INGROUP(\"finance\")",
    "delete": "FALSE",
    "transition": {"due": "FALSE"}
  }
}
```

| When | What happens | The check |
|---|---|---|
| Ann plans a payment of 20,000 | the guard of `large` holds, and the payment moves itself to `checking` | made by `ask`, as Ann, in `asked` |
| Ann plans a payment of 500 | it waits in `planned` | none yet |
| three days later | the clock takes `due`, as Ann | made by `ask`, as Ann, in `asked` |

An action that names no making takes `create`. `WhitelistCheck` has
none, so a class whose action left `"transition": "ask"` out would be
refused when it is defined, with `missing` at that action; and once
the payment names `ask`, the check cannot be defined again without it.

## Variations

- **Keep `create` beside your own makings**: name an `initial` state
  and write `access.create`. The class then has `create` into that
  state, open to whoever that line lets through, and the makings it
  writes.
- **Give `create` another caption**: write it,
  `{"name": "create", "label": "Add", "from": "start", "to": "draft"}`.
- **Save in more states**: list them in the `from` of `save`, or write
  a second move that stays under another name, with its own line and
  its own actions.

The words of the class format are in [The class](../class.md#makings-and-moves-that-stay).
