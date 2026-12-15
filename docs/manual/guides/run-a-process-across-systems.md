# Run one process across other systems

Acme sells desks. An order is Acme's, but most of its steps are done
by systems that are not: the ERP knows how much credit the customer
has left, the factory makes the desks, the carrier collects them and
the bank takes the payment. One of them answers at once, one after
nine days, and one gives no answer at all the first two times.

The order is one document, and the process is kept nowhere else. A
rule sends a request when the order is created or enters a state. The
answer is written into the order. A message from outside moves the
order on. Between two of these nothing runs. An agent files the order
and confirms it, as far as the class lets an agent go alone.

A program plays the whole story: `examples/across`, run with
`go run ./examples/across`. It plays the four systems itself, under a
clock of its own, so nothing goes over a network; everything the
engine does is the engine's. A test runs it on each push and compares
what it prints, and every definition below, with this page.

## The story

<!-- the story -->
| When | What happens | The order is |
|---|---|---|
| 2 December, 09:00 | agent-7, an agent in the group `sales`, files the order a customer sent: 4 oak desks for Borg, 4,800.00 EUR. FadoDB asks the ERP for Borg's credit, and the ERP answers at once: 12,000.00 EUR is free | `placed` |
| 2 December, 09:00 | agent-7 confirms it. FadoDB sends the order to the factory, which answers with the number of its job | `confirmed` |
| 11 December, 14:20 | the factory writes that the job is ready. FadoDB asks the carrier to collect the desks. The carrier gives no answer at 14:20 and at 14:21, and answers at 14:23 | `made` |
| 12 December, 08:05 | the carrier writes that it has collected them | `shipped` |
| 26 December, 08:05 | fourteen days in `shipped` and no payment: the order is reminded, by its own time | `shipped` |
| 2 January, 10:31 | the bank writes that the money has come | `paid` |

## The class

<!-- definitions/order.json -->
```jsonc
{
  "name": "Order",
  "title": "customer & \": \" & qty & \" \" & item",
  "variables": {
    "customer":    {"type": "text", "required": true},
    "item":        {"type": "text", "required": true},
    "qty":         {"type": "int", "required": true},
    "total":       {"type": "money", "scale": 2, "required": true},
    "credit_free": {"type": "money", "scale": 2},
    "job":         {"type": "text"},
    "tracking":    {"type": "text"},
    "reminders":   {"type": "int", "default": "0"},
    "paid_on":     {"type": "date"},
    "bank_ref":    {"type": "text"}
  },
  "states": {
    "initial": "placed",
    "list": ["placed", "confirmed", "made", "shipped", "paid"],
    "final": ["paid"]
  },
  "transitions": [
    {"name": "confirm", "from": "placed",    "to": "confirmed", "guard": "credit_free >= total"},
    {"name": "finish",  "from": "confirmed", "to": "made"},
    {"name": "ship",    "from": "made",      "to": "shipped",   "guard": "NOT ISBLANK(tracking)"},
    {"name": "remind",  "from": "shipped",   "to": "shipped",   "after": "14d"},
    {"name": "pay",     "from": "shipped",   "to": "paid"}
  ],
  "rules": [
    {"on": "create",
     "do": [{"action": "erp.credit", "args": {"customer": "customer"}, "into": {"credit_free": "free"}}]},
    {"on": "enter", "state": "confirmed",
     "do": [{"action": "factory.order", "args": {"order": "ID()", "item": "item", "qty": "NUMBER(qty)"}, "into": {"job": "job"}}]},
    {"on": "enter", "state": "made",
     "do": [{"action": "carrier.book", "args": {"order": "ID()"}, "into": {"tracking": "tracking"}}]},
    {"on": "transition", "name": "remind",
     "do": [{"action": "set", "values": {"reminders": "reminders + 1"}}]}
  ],
  "access": {
    "read":   "INGROUP(\"sales\") OR INGROUP(\"factory\") OR INGROUP(\"carrier\") OR INGROUP(\"bank\")",
    "create": "INGROUP(\"sales\")",
    "update": "FALSE",
    "delete": "FALSE",
    "transition": {
      "confirm": "INGROUP(\"sales\") AND (USERKIND() = \"person\" OR total <= MONEY(5000, \"EUR\"))",
      "finish":  "INGROUP(\"factory\")",
      "ship":    "INGROUP(\"carrier\")",
      "remind":  "FALSE",
      "pay":     "INGROUP(\"bank\")"
    }
  }
}
```

- **Three rules send a request**: on `create` to the ERP, on the entry
  of `confirmed` to the factory, on the entry of `made` to the
  carrier. `into` says which variable of the order takes the answer.
- **A guard reads the answer.** `confirm` asks for
  `credit_free >= total`: an order is not confirmed before the ERP has
  answered, nor when the credit is short. `ship` asks for a tracking
  number: the carrier cannot have collected what it was never asked to
  collect.
- **`remind` carries a time**, `"after": "14d"`: fourteen days after
  the order entered `shipped`. It leads back into `shipped`, so it
  comes again fourteen days later, until the order is paid.
- **`access.transition` says who takes each step.** `finish`, `ship`
  and `pay` are of the groups of the three systems: nobody at Acme, a
  person or an agent, can say that the desks are made. `confirm` is of
  the group `sales`: a person always, an agent up to 5,000.00 EUR.
  `remind` is `FALSE`: only its time takes it.
- **The order has the id the shop gave it**, `ORD-204`, which the
  agent gives when it files the order. Every system names the order
  by it.

## The ways out

Three actions, each a definition with a `request`. Nobody writes or
hosts a program for them.

<!-- definitions/erp.credit.json -->
```jsonc
{
  "name": "erp.credit",
  "label": "Ask the ERP how much credit a customer has left",
  "params": {
    "customer": {"type": "text", "required": true}
  },
  "returns": {"free": "money(2)"},
  "connection": {"name": "erp", "secrets": ["token"]},
  "request": {
    "method": "GET",
    "url": "\"https://erp.acme.example/v1/customers/\" & URLENCODE(customer) & \"/credit\"",
    "headers": {"Authorization": "\"Bearer \" & SECRET(\"token\")"}
  },
  "result": {"free": "MONEY(DECIMALVALUE(JSONVALUE(BODY, \"free\"), 2), JSONVALUE(BODY, \"currency\"))"}
}
```

<!-- definitions/factory.order.json -->
```jsonc
{
  "name": "factory.order",
  "label": "Send an order to the factory",
  "params": {
    "order": {"type": "text", "required": true},
    "item":  {"type": "text", "required": true},
    "qty":   {"type": "number", "required": true}
  },
  "returns": {"job": "text"},
  "connection": {"name": "factory", "secrets": ["key"]},
  "request": {
    "method": "POST",
    "url": "\"https://factory.example/v1/jobs\"",
    "headers": {"X-Api-Key": "SECRET(\"key\")"},
    "body": {"order": "order", "item": "item", "qty": "qty"}
  },
  "ok": "STATUS = 201",
  "result": {"job": "JSONVALUE(BODY, \"job\")"}
}
```

<!-- definitions/carrier.book.json -->
```jsonc
{
  "name": "carrier.book",
  "label": "Ask the carrier to collect an order",
  "params": {
    "order": {"type": "text", "required": true}
  },
  "returns": {"tracking": "text"},
  "connection": {"name": "carrier", "secrets": ["key"]},
  "request": {
    "method": "POST",
    "url": "\"https://api.carrier.example/v1/pickups\"",
    "headers": {"Authorization": "\"Key \" & SECRET(\"key\")"},
    "body": {"reference": "order"}
  },
  "result": {"tracking": "JSONVALUE(BODY, \"tracking\")"}
}
```

- **A definition holds no secret.** `SECRET("token")` is filled in
  when the request is sent, by the program that opened the database,
  and goes only to the hosts that program lists for the connection.
- **`result` reads the reply.** The ERP answers an amount and a
  currency, and `result` makes the money that `credit_free` takes.
  `ok` says which reply is a success: the factory's is 201.
- **The arguments are formulas over the order**, checked against the
  definition when the class is defined. `qty` is exact in the order
  and a number in the request, so the rule gives `NUMBER(qty)`.

## The ways in

Three inlets. Each says how a message proves who sent it and which
one command it becomes.

<!-- definitions/factory.ready.json -->
```jsonc
{
  "name": "factory.ready",
  "label": "The factory says that an order is made",
  "as": "factory-in",
  "connection": {"name": "factory", "secrets": ["inbound_key"]},
  "proof": {"form": "shown", "header": "X-Api-Key", "secret": "inbound_key"},
  "when": "JSONVALUE(BODY, \"event\") = \"job.ready\"",
  "key": "JSONVALUE(BODY, \"job\")",
  "command": "transition",
  "object": {
    "class": "Order",
    "id": "JSONVALUE(BODY, \"order\")",
    "transition": "finish"
  }
}
```

<!-- definitions/carrier.collected.json -->
```jsonc
{
  "name": "carrier.collected",
  "label": "The carrier says that it has collected an order",
  "as": "carrier-in",
  "connection": {"name": "carrier", "secrets": ["inbound_key"]},
  "proof": {"form": "shown", "header": "Authorization", "secret": "inbound_key", "prefix": "Key "},
  "when": "JSONVALUE(BODY, \"status\") = \"collected\"",
  "key": "JSONVALUE(BODY, \"tracking\") & \":collected\"",
  "command": "transition",
  "object": {
    "class": "Order",
    "id": "JSONVALUE(BODY, \"reference\")",
    "transition": "ship"
  }
}
```

<!-- definitions/bank.paid.json -->
```jsonc
{
  "name": "bank.paid",
  "label": "The bank says that an order was paid",
  "as": "bank-in",
  "connection": {"name": "bank", "secrets": ["signing_key"]},
  "proof": {"form": "timestamp.body", "header": "Bank-Signature", "secret": "signing_key"},
  "when": "JSONVALUE(BODY, \"type\") = \"payment.received\"",
  "key": "JSONVALUE(BODY, \"id\")",
  "command": "transition",
  "object": {
    "class": "Order",
    "id": "JSONVALUE(BODY, \"payment.reference\")",
    "transition": "pay",
    "values": {
      "paid_on": "DATEVALUE(JSONVALUE(BODY, \"payment.booked\"))",
      "bank_ref": "JSONVALUE(BODY, \"id\")"
    }
  }
}
```

- **A message acts as a user of its own**: `factory-in`, `carrier-in`
  and `bank-in` are users of the kind `service`, each in one group,
  and the class gives that group one transition.
- **A message proves its sender.** The factory and the carrier show a
  key they share with Acme. The bank signs the body and the moment it
  sends it.
- **`key` says what makes two messages the same message.** The bank
  sends its message twice below, and the order changes once.
- **`when` says which messages the inlet acts on.** A message of
  another kind changes nothing.

## What it prints

`out` is a request the engine sends and `in` what comes back, or a
message that comes in by itself.

<!-- output of examples/across -->
```text
 2 Dec 09:00  agent-7 files the order ORD-204: 4 oak desks for Borg, 4,800.00 EUR
              out  GET erp.acme.example/v1/customers/Borg/credit
              in   200 {"free": "12000.00", "currency": "EUR"}
              the order is placed, credit_free 12000.00 EUR
 2 Dec 09:00  agent-7 confirms it
              out  POST factory.example/v1/jobs {"item":"oak desk","order":"ORD-204","qty":4}
              in   201 {"job": "J-5512"}
              the order is confirmed, job J-5512
              the program closes the database
11 Dec 14:20  the program opens the database again, nine days later
11 Dec 14:20  the factory writes to the inlet factory.ready, and is taken as factory-in
              in   {"event": "job.ready", "job": "J-5512", "order": "ORD-204"}
              out  POST api.carrier.example/v1/pickups {"reference":"ORD-204"}
              no answer
11 Dec 14:21  out  POST api.carrier.example/v1/pickups {"reference":"ORD-204"}, with the key of the first attempt
              no answer
11 Dec 14:23  out  POST api.carrier.example/v1/pickups {"reference":"ORD-204"}, with the key of the first attempt
              in   200 {"tracking": "TRK-7731"}
              the order is made, tracking TRK-7731
12 Dec 08:05  the carrier writes to the inlet carrier.collected, and is taken as carrier-in
              in   {"status": "collected", "tracking": "TRK-7731", "reference": "ORD-204"}
              the order is shipped
26 Dec 08:05  fourteen days in shipped: the order's own time moves it
              the order is shipped, reminders 1
 2 Jan 10:31  the bank writes to the inlet bank.paid, and is taken as bank-in
              in   {"id": "ntc_8841", "type": "payment.received", "payment": {"reference": "ORD-204", "booked": "2027-01-02"}}
              the order is paid, paid_on 2027-01-02
              the bank sends the message again: the order is at version 9, as it was at 9

the log of the order:
   2 Dec 09:00  created                   agent-7, agent
   2 Dec 09:00  action_run erp.credit     agent-7, agent
   2 Dec 09:00  set                       agent-7, agent
   2 Dec 09:00  transition confirm        agent-7, agent
   2 Dec 09:00  action_run factory.order  agent-7, agent
   2 Dec 09:00  set                       agent-7, agent
  11 Dec 14:20  transition finish         factory-in, service
  11 Dec 14:23  action_run carrier.book   factory-in, service
  11 Dec 14:23  set                       factory-in, service
  12 Dec 08:05  transition ship           carrier-in, service
  26 Dec 08:05  transition remind         carrier-in, service, by its time
   2 Jan 10:31  transition pay            bank-in, service

the limit of an agent:
  agent-7 confirms ORD-205, 9,600.00 EUR: forbidden at /access/transition/confirm
  ann confirms it: allowed
  agent-7 says it is made: forbidden at /access/transition/finish
```

## How it works

- **Nothing runs while the order waits.** Between 2 and 11 December
  the order is a row in the database and nothing more: no program
  holds it and no timer counts for it. The program closes the database
  on 2 December and opens it on 11 December, and the order goes on
  from where it stood.
- **A request that gets no answer is asked again**, every time with
  the same `Idempotency-Key`, so the carrier can make of three
  requests one pickup. The waits here are one minute and two, because
  the program asks for that; left alone the engine waits one second,
  then two, then four, up to ten attempts, and then keeps the action,
  dead, for a database administrator. See
  [The outbox and the worker](../the-outbox-and-the-worker.md).
- **The answer is a change of the order like any other.** It has its
  version and its line in the log, and the guards are looked at again
  after it.
- **A time is taken as the one whose change started the wait.** The
  carrier's message put the order into `shipped`, so the log shows
  `remind` under `carrier-in`, marked as made by a timer.
- **The log says who did each step and what they were**: an agent
  filed and confirmed, three services moved the order on. The log is
  sealed, and `fadodb check` finds a change made to it afterwards.
- **The limit of the agent is a line of the class.** The second order
  is of 9,600.00 EUR. The agent is refused with the place of the line
  that refused it, and Ann, a person of the same group, confirms.
  Changing the limit is changing that line.

## In service

The program stands in for what a server does. Under `fadodb serve`:

| In the program | In service |
|---|---|
| the type `outside` answers the requests | the server sends them, only to the hosts its settings list under `outbound.connections` for `erp`, `factory` and `carrier` |
| the map `secrets` | a file for each secret in the server's directory of secrets, read again for every request |
| `Receive` | the factory, the carrier and the bank send their messages to `/v1/in/factory.ready`, `/v1/in/carrier.collected` and `/v1/in/bank.paid` |
| the clock and `Drain` | the hour of the day and the server's worker |
| the program says who is calling | every caller proves itself, the agent with a key of its own |

[Serving a database](../serving-a-database.md) says how,
[A way in for messages](../a-way-in-for-messages.md) plays the bank's
message against a server, and [Actions](../../actions.md) lists every
part of a definition.

## Variations

| To | Do |
|---|---|
| send the lines of an order in one request | give the action a parameter of the type `rows`; see [A list in a request](../../actions.md#a-list-in-a-request) |
| go another way when a system refuses | let `into` take `ERROR`, and give the class a transition that reads it; see [Using an action in a rule](../../actions.md#using-an-action-in-a-rule-and-keeping-its-answer) |
| tell the customer when the order is reminded | give the rule on `remind` an action that writes to them; see [Do something outside when a document changes](act-outside.md) |
| give up after a time | a second timed transition, with `at`; see [A reminder every seven days, and a deadline](reminders-and-deadlines.md) |
| keep a step for one person, whoever stands in for them | see [Keep a step for the person](keep-a-step-for-the-person.md) |

See also: [Rules and actions](../notions/rules-and-actions.md),
[Time](../notions/time.md) and
[Naming the caller](../naming-the-caller.md).
