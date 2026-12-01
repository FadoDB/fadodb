# Actions that reach other systems

A document acts on the world through the actions of its rules. Beside the
engine's own actions, which change documents and tables, a rule can call
an action that somebody defined. This page says how to define one for any
system that speaks HTTP, how to use it in a rule, and how to keep its
answer. The design is in
[ADR-0045](adr/0045-actions-are-an-extension-point.md).

**Status on 2026-11-28.** Everything on this page shipped with v0.4.0,
but for what `fadodb serve` decides and
[checking an action from the command line](#checking-an-action-from-the-command-line),
which shipped with v0.6.0, and for
[a list in a request](#a-list-in-a-request),
[a list in an answer](#a-list-in-an-answer) and
[a rule that sends its lines itself](#a-rule-that-sends-its-lines-itself),
which shipped with Phase 8
([ADR-0085](adr/0085-lists-in-and-out.md)), and for
[asking a model](#asking-a-model), which is on main for Phase 11 and
not yet in a release. FadoDB carries no ready-made definitions for
particular services but the two that ask a model: by the owner's ruling
they come with real needs, and until then an integration is a
definition you write, which takes about twenty lines. A format for publishing several definitions together
is planned.

## Three ways to add an action

| You have | You write | Code |
|---|---|---|
| An API that speaks HTTP and takes a token | A definition with a `request` | None |
| A service of your own, in any language | A definition that points at it, and an endpoint that takes the signed call | Your service |
| A Go program that embeds FadoDB | A definition, and a Go function given to `Open` | A Go function |

A definition is JSON, stored in the database with `DefineAction`. It
holds no code and no secret.

## An action for a REST API

Suppose an API creates a ticket at `POST https://api.example.com/v1/tickets`,
takes a bearer token, and answers `{"id": "T-17", "status": "open"}`.

```json
{
  "name": "tickets.create",
  "label": "Open a ticket",
  "params": {
    "subject":  {"type": "text", "required": true},
    "priority": {"type": "text", "description": "low, normal or high"}
  },
  "returns": {"ticket": "text"},
  "connection": {"name": "tickets", "secrets": ["token"]},
  "request": {
    "method": "POST",
    "url": "\"https://api.example.com/v1/tickets\"",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"},
    "body": {"subject": "subject", "priority": "IF(ISBLANK(priority), \"normal\", priority)"}
  },
  "ok": "STATUS = 201 OR STATUS = 200",
  "result": {"ticket": "JSONVALUE(BODY, \"id\")"}
}
```

- **`name`** is a namespace and a verb. **`params`** are what a rule gives
  the action and **`returns`** what it answers, each with a scalar type.
  A parameter may also be a list, of the type `rows`; see
  [A list in a request](#a-list-in-a-request).
- **`request`** is what the engine sends. `url`, every header and every
  string of `body` is a formula over the parameters. Only pure functions
  are allowed there, so every attempt sends the same request.
- **`SECRET("token")`** is filled in when the request is sent, from the
  host program. A secret is never stored: not in the definition, the
  queued action, an event, a preview or an error message.
- **`ok`** is a condition over the reply: `STATUS`, a number, and `BODY`,
  the reply as JSON. Without it any 2xx reply is a success.
- **`result`** gives the returned values, each a formula over `STATUS`
  and `BODY`. `JSONVALUE` reads one value at a dotted path as text;
  `VALUE`, `DECIMALVALUE` and `DATEVALUE` convert it.

Other shapes of request use the same parts.

A `GET` says everything in its address, and `URLENCODE` makes a value
safe for it. Here the key travels in the address:

```json
{
  "name": "rates.get",
  "params": {"pair": {"type": "text", "required": true}},
  "returns": {"rate": "decimal(4)"},
  "connection": {"name": "rates", "secrets": ["key"]},
  "request": {
    "method": "GET",
    "url": "\"https://rates.example.com/v1/rate?pair=\" & URLENCODE(pair) & \"&key=\" & URLENCODE(SECRET(\"key\"))"
  },
  "result": {"rate": "DECIMALVALUE(JSONVALUE(BODY, \"rate\"), 4)"}
}
```

A receiver that does not read JSON gets a body that is one text, with
the `Content-Type` it expects:

```json
{
  "name": "sms.send",
  "params": {"to": {"type": "text", "required": true}, "text": {"type": "text", "required": true}},
  "connection": {"name": "sms", "secrets": ["key"]},
  "request": {
    "url": "\"https://sms.example.com/v1/messages\"",
    "headers": {"Authorization": "\"Key \" & SECRET(\"key\")", "Content-Type": "\"application/x-www-form-urlencoded\""},
    "body": "\"to=\" & URLENCODE(to) & \"&text=\" & URLENCODE(text)"
  }
}
```

For HTTP Basic authentication the host program supplies the encoded pair
as one secret, and the header is `"\"Basic \" & SECRET(\"basic\")"`.

### What the engine does with the reply

| The receiver | The action | Code on the queued action |
|---|---|---|
| answers 2xx, and `ok` is TRUE or absent | ran | |
| answers 2xx, and `ok` is not TRUE | is refused: dead at once | `not_ok` |
| answers 408, 429 or 5xx | is asked again, no sooner than `Retry-After` asks | `try_later` |
| answers anything else | is refused: dead at once | `refused` |
| does not answer | is asked again | `no_reply` |

An action that is asked again waits one second, then two, then four, up
to ten attempts, and is dead after the last. A dead action stays in the
outbox with what the receiver said, and `RetryAction` tries it again.
The engine adds `Idempotency-Key` to every request, the same at every
attempt, so a receiver can make twice once.

## What the host program decides

A definition is data, and an agent may have written it. Whether a
process reaches the network, where, and with which secrets is decided by
the program that opens the database.

```go
out, err := outbound.Allow(outbound.Options{
    Hosts: []string{"hooks.partner.example"},
    Connections: map[string][]string{
        "tickets": {"api.example.com"},
        "rates":   {"rates.example.com"},
    },
})
db, err := fado.Open(path, fado.Options{
    Outbound: out,
    Secrets: func(ctx context.Context, connection, name string) (string, error) {
        return vault.Get(ctx, connection, name)
    },
})
```

Under `fadodb serve` the same is decided by the operator, in the
server's settings: the two lists are `outbound.hosts` and
`outbound.connections` of the file given with `--settings`, and a
secret is a file in the directory given with `--secrets-dir` or a
variable of the environment
([Serving a database](manual/serving-a-database.md#what-its-actions-may-call)).

- **Nothing is sent** by a database opened without `Outbound`. A
  definition with a `request` cannot be defined there, and an action that
  needs one waits and then dies with `outbound_off`.
- **A secret goes only to its service.** A request of a definition that
  names a connection goes to the hosts of that connection and to no
  other. A request without a connection reads no secret and goes to
  `Hosts`.
- **Only https**, on port 443, unless an entry says `http://` or names a
  port. No redirect is followed. A host that only a suffix entry admits,
  such as `.example.com`, is refused when it resolves to an address
  inside the network; a host inside is listed by its own name.
- **`Secrets` is asked at every attempt**, so a token that is renewed is
  served like one that is fixed.

## Using an action in a rule, and keeping its answer

A rule names the action and gives each parameter a formula over the
document. `into` says which variables take the answer.

```json
{
  "name": "Complaint",
  "variables": {
    "subject":      {"type": "text", "required": true},
    "urgent":       {"type": "bool"},
    "ticket":       {"type": "text"},
    "ticket_error": {"type": "text"}
  },
  "states": {"initial": "received", "list": ["received", "filing", "filed", "stuck"]},
  "access": {"read": "INGROUP(\"everyone\")", "create": "INGROUP(\"everyone\")", "update": "CREATEDBY() = USER()", "delete": "FALSE"},
  "transitions": [
    {"name": "file", "from": "received", "to": "filing"},
    {"from": "filing", "to": "filed", "guard": "NOT ISBLANK(ticket)"},
    {"from": "filing", "to": "stuck", "guard": "NOT ISBLANK(ticket_error)"}
  ],
  "rules": [
    {"on": "enter", "state": "filing",
     "do": [{"action": "tickets.create",
             "args": {"subject": "subject", "priority": "IF(urgent, \"high\", \"normal\")"},
             "into": {"ticket": "ticket", "ticket_error": "ERROR"}}]}
  ]
}
```

- The arguments are checked against the definition when the class is
  defined: a misspelt parameter or a formula of the wrong type is refused
  then, not when the first complaint is filed.
- The commit that enters `filing` queues the action. The outbox sends it
  afterwards.
- When the action has ended, done or dead, the engine writes the `into`
  values to the document as a set of its own. `into` reads the returned
  values, `OK`, whether the action ran, and `ERROR`, the code it failed
  with.
- After that set the document's own conditions are looked at, as after
  any change: here it moves to `filed` when a ticket came back and to
  `stuck` when the action failed. The process goes on from the answer.

The write is the engine's, so the rights that keep people from setting
`ticket` do not stand in its way. A document that is in a terminal state
or deleted when the answer arrives keeps what it has; the action's
outcome stands and the queued action says why the result was not stored,
under `into_code`. A rule that could never store its result, one on
`delete` or on the entry of a terminal state, is refused when the class
is defined.

The engine's own actions return something too: a `create` the `id` of
the document it made, a `transition` the `state` and the `version` it
left the other document in.

## A list in a request

An order goes to the accounting system with its lines. A parameter of
the type `rows` takes them, and the body of the request repeats a part
once for each line.

<!-- a list: the action -->
```json
{
  "name": "bc.sales_order",
  "label": "Create a sales order in Business Central",
  "params": {
    "customer": {"type": "text", "required": true},
    "lines":    {"type": "rows", "schema": {"sku": "text", "qty": "int", "price": "money(2)"}, "required": true}
  },
  "returns": {"bc_id": "text"},
  "connection": {"name": "bc", "secrets": ["token"]},
  "request": {
    "method": "POST",
    "url": "\"https://bc.example.com/api/v2.0/salesOrders\"",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"},
    "body": {
      "customerNumber": "customer",
      "salesOrderLines": {
        "each": "lines",
        "as": "line",
        "item": {
          "lineType": "\"Item\"",
          "lineObjectNumber": "line.sku",
          "quantity": "VALUE(TEXT(line.qty))",
          "unitPrice": "VALUE(TEXT(AMOUNT(line.price)))"
        }
      }
    }
  },
  "ok": "STATUS = 201",
  "result": {"bc_id": "JSONVALUE(BODY, \"id\")"}
}
```

The class gives the parameter the name of its `rows` variable:

<!-- a list: the class -->
```json
{
  "name": "Order",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true},
    "lines":    {"type": "rows", "schema": {"sku": "text", "qty": "int", "price": "money(2)"}},
    "bc_id":    {"type": "text"},
    "bc_error": {"type": "text"}
  },
  "states": {"initial": "received", "list": ["received", "booking"]},
  "access": {"read": "INGROUP(\"orders\")", "create": "INGROUP(\"orders\")", "update": "INGROUP(\"orders\")", "delete": "FALSE"},
  "transitions": [{"name": "book", "from": "received", "to": "booking"}],
  "rules": [
    {"on": "enter", "state": "booking",
     "do": [{"action": "bc.sales_order",
             "args": {"customer": "\"WEB-PL\"", "lines": "lines"},
             "into": {"bc_id": "bc_id", "bc_error": "ERROR"}}]}
  ]
}
```

When Olga books order 1001, which has a sofa and four chairs, the
engine sends:

<!-- a list: the body -->
```jsonc
{"customerNumber": "WEB-PL",
 "salesOrderLines": [
  {"lineType": "Item", "lineObjectNumber": "SOFA-3", "quantity": 1, "unitPrice": 2400},
  {"lineType": "Item", "lineObjectNumber": "CHAIR-1", "quantity": 4, "unitPrice": 300}
 ]}
```

<!-- a list: the parts of a repeat -->
| Part | What it says |
|---|---|
| `each` | the `rows` parameter the repeat goes over |
| `as` | the name of one row. Inside `item` a column is read as `line.sku` |
| `item` | what one row becomes: an object, a list, a formula or a value, written as any part of a body is. It may itself hold a repeat |

- **A `rows` parameter says its columns** under `schema`, each of a
  scalar type, as a `rows` variable of a class does.
- **A rule gives it the name of a `rows` variable** of its class. The
  variable has every column the parameter has, of the same type, or
  the class is refused with `type_mismatch` at the argument. Columns
  the parameter does not name are not sent.
- **The repeat becomes a list**, one element for each row, in the
  order of the rows. No rows give an empty list.
- **The lines are read when the commit queues the action**, and kept
  with it, like every argument. A line changed afterwards changes
  nothing of what is sent, at the first attempt or the tenth.
- **An exact value is its text in JSON**, `"2400.00"`, as everywhere;
  `VALUE(TEXT(...))` makes a number of it, as the example does.
- **`preview_action` shows the whole body**, every line, with the
  secrets masked.

## A list in an answer

The warehouse changes a line of the sales order in Business Central,
and the order in FadoDB has to follow. An action may return a list of
rows, read out of the reply, and a rule writes it into a `rows`
variable of its document, whole.

<!-- a list back: the action -->
```json
{
  "name": "bc.sales_order_lines",
  "label": "Read the lines of a sales order in Business Central",
  "params": {"bc_id": {"type": "text", "required": true}},
  "returns": {"lines": {"type": "rows", "schema": {"sku": "text", "qty": "int"}}},
  "connection": {"name": "bc", "secrets": ["token"]},
  "request": {
    "method": "GET",
    "url": "\"https://bc.example.com/api/v2.0/salesOrders(\" & bc_id & \")/salesOrderLines\"",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"}
  },
  "result": {
    "lines": {
      "each": "value",
      "as": "l",
      "row": {
        "sku": "JSONVALUE(l, \"lineObjectNumber\")",
        "qty": "DECIMAL(VALUE(JSONVALUE(l, \"quantity\")), 0)"
      }
    }
  }
}
```

The class names the returned list under `into`:

<!-- a list back: the class -->
```json
{
  "name": "BookedOrder",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true},
    "bc_id":    {"type": "text"},
    "lines":    {"type": "rows", "schema": {"sku": "text", "qty": "int"}},
    "bc_error": {"type": "text"}
  },
  "states": {"initial": "booked", "list": ["booked", "checking"]},
  "access": {"read": "INGROUP(\"orders\")", "create": "INGROUP(\"orders\")", "update": "INGROUP(\"orders\")", "delete": "FALSE"},
  "transitions": [{"name": "check", "from": "booked", "to": "checking"},
                  {"name": "checked", "from": "checking", "to": "booked"}],
  "rules": [
    {"on": "enter", "state": "checking",
     "do": [{"action": "bc.sales_order_lines",
             "args": {"bc_id": "bc_id"},
             "into": {"lines": "lines", "bc_error": "ERROR"}}]}
  ]
}
```

Olga booked order 1001 with a sofa and four chairs; the warehouse had
three chairs. When she moves the order along `check`, Business Central
answers:

<!-- a list back: the reply -->
```jsonc
{"value": [
  {"lineObjectNumber": "SOFA-3", "quantity": 1},
  {"lineObjectNumber": "CHAIR-1", "quantity": 3}
]}
```

and the order has a sofa and three chairs.

<!-- a list back: the parts of a repeat -->
| Part | What it says |
|---|---|
| `each` | where the list is in `BODY`: a path, written as `JSONVALUE` takes one |
| `as` | the name of one element, a `json` value inside `row` |
| `row` | a formula for each column of the returned list, typed against the column when the action is defined. It reads the element, and `STATUS` and `BODY` too |

- **A returned list says its columns** under `schema`, as a `rows`
  parameter does.
- **`into` gives a `rows` variable the name of the returned list.** The
  variable has every column the list has, of the same type, or the
  class is refused with `type_mismatch`. A column of the variable the
  list lacks is blank in every line.
- **The lines are written whole**: the lines the order had are
  replaced.
- **An answer without the list, or with an empty one, leaves the order
  without lines.** Ask with `ok` for what an answer must hold when
  that would be wrong.
- **A pull that did not come through leaves the lines as they are.**
  When the receiver refuses, or the answer does not read, `ERROR` says
  so and the lines of the order stay. An answer does not read when the
  path leads to something that is no list, when a formula fails on one
  element, or when it holds more than 10,000 rows; the code is
  `bad_result`, and the words name the element.
- **One request, one answer.** A list spread over several pages of
  answers is not read.
- **A Go function returns a list** as a list of objects, each column by
  its name.

## Asking a model

A rule asks a model a question and keeps its answer as it asks any other
system: the model is reached through an action definition, and the
company's key is a secret of its connection, kept by the host program
and never in the database. The outbox asks the model after the commit,
never inside it, so what the engine computes is always the same.

**Status on 2026-12-01.** The two definitions and the class below are
checked on every push against a stand-in that answers as each service
does (`TestExampleActions` in `fado/outbound`). They have not yet been
tried against Anthropic's or OpenAI's own service.

### Claude

[`examples/actions/claude.json`](../examples/actions/claude.json) asks
Claude through Anthropic's Messages API:

<!-- asking a model: claude.ask -->
```json
{
  "name": "claude.ask",
  "label": "Ask Claude",
  "description": "Asks Claude one question through Anthropic's Messages API and answers the text of the reply. The key is the secret \"key\" of the connection \"claude\", which the host program supplies and whose host it lists, api.anthropic.com. The answer comes back in parts, in their order; a computed variable makes one text of them with JOIN(answer.text, \"\"). A part that is not text, such as the model's thinking, has no text, and JOIN leaves it out.",
  "params": {
    "question": {"type": "text", "required": true, "description": "What to ask, in words, with everything the model needs to know from the document."},
    "model": {"type": "text", "description": "The model; claude-opus-5-5 when left out."},
    "effort": {"type": "text", "description": "How much work the model puts in: low, medium, high, xhigh or max. Low when left out, which answers a short question soonest."}
  },
  "returns": {
    "answer": {"type": "rows", "schema": {"text": "text"}, "description": "The parts of the reply, in their order."},
    "stop": {"type": "text", "description": "Why the model stopped: end_turn when it finished, max_tokens when it ran out of room, refusal when it declined."}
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
      "max_tokens": 4096,
      "output_config": {"effort": "IF(ISBLANK(effort), \"low\", effort)"},
      "fallbacks": "\"default\"",
      "messages": [{"role": "\"user\"", "content": "question"}]
    }
  },
  "result": {
    "answer": {"each": "content", "as": "part", "row": {"text": "JSONVALUE(part, \"text\")"}},
    "stop": "JSONVALUE(BODY, \"stop_reason\")"
  }
}
```

- **The key** is the secret `key` of the connection `claude`, and the
  host program lists `api.anthropic.com` for that connection. Under
  `fadodb serve` the settings say `"outbound": {"connections":
  {"claude": ["api.anthropic.com"]}}`, and the key is the file
  `claude/key` of `--secrets-dir`, or `FADODB_SECRET_CLAUDE__KEY`.
- **The model** is `claude-opus-5-5` unless the rule names another, and
  it works at the effort `low`, which answers a short question soonest.
- **`fallbacks`**, with its `anthropic-beta` header: when Claude
  declines a question, Anthropic may answer it with another of its
  models in its place.
- **The answer comes back in parts.** Before its text Claude may send a
  part that holds its thinking, which has no text; the class makes one
  text of the parts with `JOIN`, which leaves out what is blank.

### A model in OpenAI's form

[`examples/actions/openai.json`](../examples/actions/openai.json) asks
a model in the form of OpenAI's Chat Completions, which OpenAI speaks
and so do most model servers a company runs itself:

<!-- asking a model: openai.ask -->
```json
{
  "name": "openai.ask",
  "label": "Ask a model in OpenAI's form",
  "description": "Asks a model one question in the form of OpenAI's Chat Completions, which OpenAI speaks and so do most model servers a company runs itself, and answers the text of the reply. The address and the key are the secrets \"url\" and \"key\" of the connection \"openai\", which the host program supplies and whose host it lists: https://api.openai.com/v1/chat/completions and api.openai.com, or the address of the company's own server. A server that asks for no key still needs the secret; any text serves. The answer comes back in parts, as claude.ask's does, so a class can name either; JOIN(answer.text, \"\") makes one text of them.",
  "params": {
    "question": {"type": "text", "required": true, "description": "What to ask, in words, with everything the model needs to know from the document."},
    "model": {"type": "text", "required": true, "description": "The model, by the name its server knows it."}
  },
  "returns": {
    "answer": {"type": "rows", "schema": {"text": "text"}, "description": "The parts of the reply, in their order."},
    "stop": {"type": "text", "description": "Why the model stopped: stop when it finished, length when it ran out of room."}
  },
  "connection": {"name": "openai", "secrets": ["url", "key"]},
  "request": {
    "method": "POST",
    "url": "SECRET(\"url\")",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"key\")"},
    "body": {
      "model": "model",
      "messages": [{"role": "\"user\"", "content": "question"}]
    }
  },
  "result": {
    "answer": {"each": "choices", "as": "choice", "row": {"text": "JSONVALUE(choice, \"message.content\")"}},
    "stop": "JSONVALUE(BODY, \"choices.0.finish_reason\")"
  }
}
```

- **The address and the key** are the secrets `url` and `key` of the
  connection `openai`: `https://api.openai.com/v1/chat/completions`
  with `api.openai.com` listed for the connection, or the company's own
  server, such as `http://models.acme.internal:11434/v1/chat/completions`
  with `http://models.acme.internal:11434` listed. A server that asks
  for no key still needs the secret; any text serves.
- **The model** is named by the rule, as its server knows it.
- **The answer comes back in the same parts** as Claude's, so a class
  can name either action and keep the rest.

### An invoice that asks

Bob in sales files an invoice from Globex for 1,230.00 PLN. The class
asks Claude whether anything in it looks wrong; the answer moves it to
`checked`, and Ann in finance approves it. When the model could not be
asked, or gave no words, the invoice is `unchecked`, and Ann decides it
all the same.

<!-- asking a model: the class -->
```json
{
  "name": "Invoice",
  "title": "number",
  "variables": {
    "number":      {"type": "text", "required": true},
    "supplier":    {"type": "text", "required": true},
    "total":       {"type": "money", "scale": 2, "required": true},
    "check_parts": {"type": "rows", "schema": {"text": "text"}},
    "check":       {"formula": "JOIN(check_parts.text, \"\")"},
    "check_stop":  {"type": "text"},
    "check_error": {"type": "text"}
  },
  "states": {"initial": "filed", "list": ["filed", "checked", "unchecked", "approved"], "final": ["approved"]},
  "access": {"read": "INGROUP(\"sales\") OR INGROUP(\"finance\")", "create": "INGROUP(\"sales\")", "update": "INGROUP(\"finance\")", "delete": "FALSE"},
  "transitions": [
    {"from": "filed", "to": "checked", "guard": "NOT ISBLANK(check)"},
    {"from": "filed", "to": "unchecked", "guard": "NOT ISBLANK(check_error) OR (ISBLANK(check) AND NOT ISBLANK(check_stop))"},
    {"name": "approve", "from": "checked", "to": "approved"},
    {"name": "approve_unchecked", "from": "unchecked", "to": "approved"}
  ],
  "rules": [
    {"on": "create",
     "do": [{"action": "claude.ask",
             "args": {"question": "\"Bob in sales filed an invoice from \" & supplier & \" for \" & TEXT(total) & \". In one line: does anything in it look wrong?\""},
             "into": {"check_parts": "answer", "check_stop": "stop", "check_error": "ERROR"}}]}
  ]
}
```

- **The question is a formula over the document.** Claude is sent
  "Bob in sales filed an invoice from Globex for 1230.00 PLN. In one
  line: does anything in it look wrong?"
- **`check` is computed** from the parts the answer came in.
- **The answer moves the invoice.** After the outbox has written it,
  the document's own conditions are looked at, as after any change.
  A rule on `values_change` of `check` may do the next thing with it.
- **To ask a model in OpenAI's form**, the rule names `openai.ask` and
  gives it a `"model"`; nothing else changes.
- **A model may take its time.** A request waits ten seconds for its
  answer unless the host program says longer: `Timeout` of
  `outbound.Options` in Go, `outbound.request_seconds` in the settings
  of `fadodb serve`, at most ten minutes. A short question at the
  effort `low` is answered in seconds; give a longer one a minute.
  While it waits, the request holds one of the outbox's workers, of
  which there are four unless the program says otherwise. A trial
  with `try_action` at a server is a command like any other, held to
  the server's `limits.command_seconds`, 30 unless its settings say
  otherwise.

## Try it before a document depends on it

| Call | What it does |
|---|---|
| `ValidateAction` | Says what `DefineAction` would refuse, and stores nothing |
| `Actions` | Lists every action a rule may name, with its parameters and whether this process can run it |
| `PreviewAction` | Shows the request for given values, with every secret masked, and sends nothing |
| `TryAction` | Sends the request once, outside any document, and answers the result or the failure |

## Checking an action from the command line

A definition that stands in a file is checked with the tool before it
reaches a database. The file here, `tickets.json`, holds the definition
of `tickets.create` above.

The tool answers what `fadodb serve` would answer, so it is told what
the server will be told: the settings, with the hosts an action may
call. These let the connection `tickets` reach the API:

<!-- the settings of the check -->
```jsonc
{"outbound": {"connections": {"tickets": ["api.example.com"]}}}
```

<!-- the check of an action -->
```
fadodb action check tickets.json --settings settings.json
```

<!-- what the check says -->
```text
tickets.json: the engine takes it
```

Told no settings, the tool checks as a server told nothing, which
calls no host:

<!-- what the check says without settings -->
```text
tickets.json: 1 finding refuses it
  not_supported at /request: this process sends no requests, so it cannot take a definition that has one
    fix: the host program allows outbound calls when it opens the database, with Options.Outbound; fadodb serve does when its settings list the hosts it may call
    here: give the settings the server will run with, --settings FILE
```

- **`--db FILE`** names the database the action is meant for; left
  out, the check is against an empty one. **`--json`** prints the
  findings as the command `validate_action` answers them.
- **It ends with 0** when the engine would take the definition, **with
  1** when a finding refuses it, and **with 2** when the file or the
  settings could not be read.
- **The tool runs no Go function**, as `fadodb serve` runs none. A
  definition with no request is refused here with `not_registered`,
  as it is there, and is taken by a program of your own that has the
  function.
- **No secret is read.** The check does not need the token, and does
  not say whether the server will find it.

A class is checked the same way, with `fadodb class check`:
[The class definition](manual/class.md#from-the-command-line).

## A webhook

[`examples/actions/webhook.json`](../examples/actions/webhook.json) is a
definition that sends the event to one receiver. It has no `body`, so the
request carries the call itself: the arguments, and the event that fired
the rule with the document at that version. The address and the signing
key are secrets of its connection, so the same definition serves any
receiver. [`api/README.md`](../api/README.md) has the receiver's side:
the headers, the signature and what to answer.

A service that takes one webhook and passes it on to other applications
is a receiver like any other: its address is the connection's `url`
secret. FadoDB has not been tried against any particular one.

## A request written in the rule

`http.call` needs no definition. The rule gives the address, the method,
the headers and the body; it returns `status` and `body`. It has no
connection, so it reads no secret and goes only to `Hosts`.

```json
{"action": "http.call",
 "args": {"url": "\"https://hooks.partner.example/complaints\"",
          "body": {"subject": "subject"}},
 "into": {"ticket_error": "ERROR"}}
```

### A rule that sends its lines itself

A repeat may also stand in the JSON a rule gives a `json` parameter,
such as the `body` of `http.call`. There `each` names a `rows` variable
of the rule's class, and the formulas of `item` read the document and
one line. No action is defined:

<!-- a list: the rule -->
```json
{
  "name": "FactoryOrder",
  "title": "number",
  "variables": {
    "number":  {"type": "text", "required": true},
    "factory": {"type": "text"},
    "lines":   {"type": "rows", "schema": {"sku": "text", "qty": "int"}}
  },
  "states": {"initial": "received", "list": ["received", "sent"]},
  "access": {"read": "INGROUP(\"orders\")", "create": "INGROUP(\"orders\")", "update": "INGROUP(\"orders\")", "delete": "FALSE"},
  "transitions": [{"name": "send", "from": "received", "to": "sent"}],
  "rules": [
    {"on": "enter", "state": "sent",
     "do": [{"action": "http.call",
             "args": {"url": "\"https://hooks.partner.example/factory\"",
                      "body": {"order": "number",
                               "factory": "factory",
                               "items": {"each": "lines", "as": "line",
                                         "item": {"sku": "line.sku", "pieces": "VALUE(TEXT(line.qty))"}}}}}]}
  ]
}
```

When Olga sends order F-1 to the factory in Kalisz, with four chairs
and two tables, the engine sends:

<!-- a list: the body of the rule -->
```jsonc
{"order": "F-1",
 "factory": "Kalisz",
 "items": [
  {"sku": "CHAIR-1", "pieces": 4},
  {"sku": "TABLE-2", "pieces": 2}
 ]}
```

- **`each` names a `rows` variable the document holds.** A list that is
  worked out when it is read is not one.
- **The lines are read when the commit queues the action**, as for a
  `rows` parameter.
- **One repeat does not stand in another here.** An action whose
  request holds the repeats can nest them.

## A Go function

A program that embeds FadoDB can implement a definition in Go. The
definition has no `request`, and the function is given to `Open` under
the action's name.

```go
db, err := fado.Open(path, fado.Options{
    Actions: map[string]fado.ActionFunc{
        "books.post": func(ctx context.Context, call *fado.ActionCall) (fado.Values, error) {
            entry, err := books.Post(ctx, call.Key, call.Args, call.Event.Document)
            return fado.Values{"entry": entry}, err
        },
    },
})
```

An error is asked again later; an error wrapped with `fado.Permanent` is
a refusal. The call may arrive twice after a crash, each time with the
same `call.Key`.
