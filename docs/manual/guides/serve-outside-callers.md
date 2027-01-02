# Let an agent serve people outside the company

A company lets people who are not its users be served by an agent:
customers who call about an order, suppliers who ask about an invoice.
The agent is one user of the database, and it talks to all of them.
What it may read for one of them, it must not read for another.

So the right is not the agent's. **The agent's own user may do only
what anybody may do, such as file a complaint. It reads a customer's
documents, and acts on them, only while it acts for that customer.**
The classes say where, with `ACTINGFOR()`.

The case: Jan Nowak, customer C-1042, calls about his order 4711. Eva,
customer C-2077, has an order too. Dan is in sales. Olga is a database
administrator. `desk` is the agent customers call.

## The classes

The app, with its two classes: an order, and a complaint.

<!-- an app -->
```json
{
  "name": "CustomerService",
  "label": "Customer service",
  "description": "The orders of customers and what they complain about, served by sales and by an agent customers call."
}
```

```json
{
  "name": "Order",
  "app": "CustomerService",
  "label": "Order",
  "plural": "Orders",
  "description": "What a customer ordered, where it goes and what it costs.",
  "title": "\"Order \" & number",
  "variables": {
    "number":   {"type": "text", "required": true, "index": true, "label": "Number",
                 "description": "The number of the order, as the customer knows it."},
    "customer": {"type": "text", "required": true, "index": true, "label": "Customer",
                 "description": "The id of the customer whose order it is, as the company keeps it."},
    "address":  {"type": "text", "required": true, "label": "Delivery address",
                 "description": "Where the order goes."},
    "total":    {"type": "money", "scale": 2, "required": true, "label": "Total",
                 "description": "What the customer pays."},
    "note":     {"type": "text", "label": "Note of sales",
                 "description": "What sales wrote down for themselves. Nobody outside sales reads it."}
  },
  "states": {
    "initial": "placed",
    "list": ["placed", "shipped", "cancelled"],
    "final": ["shipped", "cancelled"],
    "labels": {"placed": "Placed", "shipped": "Shipped", "cancelled": "Cancelled"},
    "descriptions": {
      "placed":    "The order is taken and not yet sent.",
      "shipped":   "The order is with the carrier.",
      "cancelled": "The order was cancelled before it was sent."
    }
  },
  "transitions": [
    {"name": "ship", "label": "Ship", "from": "placed", "to": "shipped",
     "description": "Sales hands the order to the carrier."},
    {"name": "cancel", "label": "Cancel", "from": "placed", "to": "cancelled",
     "description": "The customer, or sales, cancels an order that has not been sent."}
  ],
  "access": {
    "read":   "customer = ACTINGFOR() OR INGROUP(\"sales\")",
    "create": "INGROUP(\"sales\")",
    "update": "INGROUP(\"sales\")",
    "delete": "FALSE",
    "transition": {
      "ship":   "INGROUP(\"sales\")",
      "cancel": "customer = ACTINGFOR() OR INGROUP(\"sales\")"
    }
  },
  "rights": {
    "*": {"note": {"read": ["sales"]}}
  }
}
```

```json
{
  "name": "Complaint",
  "app": "CustomerService",
  "label": "Complaint",
  "plural": "Complaints",
  "description": "What a customer, or anybody, complains about, until sales has answered.",
  "title": "\"Complaint: \" & about",
  "variables": {
    "customer": {"type": "text", "default": "ACTINGFOR()", "index": true, "label": "Customer",
                 "description": "The id of the customer who complains: whoever the caller acts for. Blank when somebody unknown complains."},
    "about":    {"type": "text", "required": true, "label": "About",
                 "description": "What went wrong, in the words of whoever complains."},
    "contact":  {"type": "text", "label": "How to reach them",
                 "description": "A phone number or an address, as they gave it."},
    "answer":   {"type": "text", "label": "Answer",
                 "description": "What sales answered."},
    "handler":  {"type": "text", "label": "Handler",
                 "description": "Who of sales handles it. Nobody outside sales reads it."}
  },
  "states": {
    "initial": "filed",
    "list": ["filed", "answered"],
    "final": ["answered"],
    "labels": {"filed": "Filed", "answered": "Answered"},
    "descriptions": {
      "filed":    "The complaint waits for sales.",
      "answered": "Sales has answered."
    }
  },
  "transitions": [
    {"name": "answer", "label": "Answer", "from": "filed", "to": "answered",
     "guard": "NOT ISBLANK(answer)",
     "description": "Sales answers a complaint."}
  ],
  "access": {
    "read":   "(NOT ISBLANK(customer) AND customer = ACTINGFOR()) OR INGROUP(\"sales\")",
    "create": "INGROUP(\"everyone\")",
    "update": "INGROUP(\"sales\")",
    "delete": "FALSE",
    "transition": {"answer": "INGROUP(\"sales\")"}
  },
  "rights": {
    "*": {"customer": {"write": ["sales"]}, "answer": {"write": ["sales"]},
          "handler": {"read": ["sales"], "write": ["sales"]}}
  }
}
```

What the lines say:

- **An order is read by sales, and by whoever acts for its customer**:
  `customer = ACTINGFOR()`. No line names the agent or a group of
  agents. The same line lets the customer's side cancel; shipping is
  for sales alone.
- **A complaint is filed by anybody**: `create` is open to `everyone`.
  That is what the agent's own user may do.
- **The customer of a complaint is never typed.** Its default is
  `ACTINGFOR()`, and the rights let only sales write it. So a caller
  cannot file a complaint in another customer's name.
- **Where the customer may be blank, the line says so.** A caller who
  acts for nobody has a blank `ACTINGFOR()`, and a blank equals a
  blank. Without `NOT ISBLANK(customer)`, everybody who acts for
  nobody would read the complaints of nobody. An order needs no such
  word: its customer is required.
- **What must stay unsaid is kept by the rights**: the note of sales
  is read by sales alone, whoever the caller acts for.
- **A variable that names a person of the company has a read right
  too**: `handler` is read by sales alone. The engine shows the agent
  nobody of the company where it knows that a member names a user. In
  a variable it cannot tell the id of a user from any other text, so
  the class says it.
- **The labels and descriptions are what the agent is answered with**,
  so they are written for the customer's ears.

## The agent's user

`desk` is an agent, marked `outside`: a user that talks to people
outside the company. It is in no group that reads anything of a
customer. A database administrator makes it with `create_user`:

<!-- the agent's user -->
```jsonc
{
  "id": "desk",
  "kind": "agent",
  "name": "The agent customers call",
  "groups": ["service_desk"],
  "outside": true
}
```

A user marked `outside` holds no system group, and is answered in the
class's words: see [Refusals](../refusals.md). It sends the commands
for working with documents and no other, and it is shown nobody of the
company: see [What the agent is shown](#what-the-agent-is-shown).

## Acting for a customer

`desk` says for whom it acts on the call, with `for`. Jan says "order
4711", and the agent asks for it with `query`, for Jan:

<!-- the agent asks for the order -->
```jsonc
{"class": "Order", "where": "number = \"4711\"", "for": "C-1042"}
```

The engine lets a call with `for` through only while a
[substitution](acting-for-somebody.md) says so. Olga records one, with
`create`, once the company has checked that the caller is Jan:

<!-- the substitution -->
```jsonc
{
  "class": "Substitution",
  "values": {
    "by": "desk",
    "for": "C-1042",
    "until": "2026-12-01 09:15:00",
    "classes": ["Order", "Complaint"],
    "reason": "The caller gave the code sent to the phone number on record."
  }
}
```

It is 09:00 on 1 December, so the substitution holds for fifteen
minutes, for two classes, for one customer.

## What it does

Dan has made the two orders: 4711 for C-1042, with a note of sales,
and 4712 for C-2077.

| Who | Does | Answer |
|---|---|---|
| `desk` | asks for order 4711, for nobody | allowed: no order |
| `desk`, for C-1042 | asks for order 4711 | refused, `forbidden`: no substitution |
| Olga | records the substitution | allowed; it is `active` |
| `desk`, for C-1042 | asks for order 4711 | allowed: Jan's order, without the note of sales |
| `desk`, for C-1042 | lists the orders | allowed: Jan's order alone |
| `desk`, for C-1042 | reads Eva's order by its id | refused, `unknown_document` |
| `desk`, for C-2077 | reads Eva's order | refused, `forbidden`: no substitution |
| `desk`, for C-1042 | ships Jan's order | refused, `forbidden`: `Ship is not open to this caller while the Order is Placed. Sales hands the order to the carrier.` |
| `desk`, for C-1042 | changes the address | refused, `forbidden`: `This Order cannot be changed by this caller.` |
| `desk`, for C-1042 | files a complaint | allowed; its customer is C-1042 |
| `desk`, for C-1042 | files a complaint and names C-2077 as its customer | refused, `forbidden`, variable `customer`: `Customer cannot be changed by this caller while the Complaint is Filed.` |
| `desk`, for C-1042 | cancels Jan's order | allowed |
| Dan | takes Jan's complaint: he is its handler | allowed |
| `desk`, for C-1042 | reads Jan's complaint | allowed: without its handler, and without who changed it |
| `desk`, for C-1042 | reads what happened to Jan's complaint | allowed: it made it, for C-1042; then a person changed it |
| `desk` | lists the users | refused, `forbidden`: `This is not open to a caller that talks to people outside the company.` |
| `desk`, for C-1042 | reads the comments on Jan's complaint | refused, `forbidden`, in the same words |
| `desk` | files a complaint of somebody unknown | allowed; it has no customer |
| `desk` | reads that complaint | refused, `unknown_document` |
| `desk`, for C-1042, at 09:16 | asks for order 4711 | refused, `forbidden`: the substitution ended |
| Dan | lists the orders and the complaints | allowed: both orders, with the note, and both complaints |

The log of Jan's order says, to Dan: created by Dan; cancelled by
`desk`, an agent, for C-1042. The log of the complaint says: created
by `desk`, for C-1042; changed by Dan. The substitution is a document
too: Olga made it, with her reason, and it is never changed or deleted.

## What the agent is shown

An `outside` user is shown nobody of the company.

- **It sends the commands for working with documents, and no other.**
  It makes, changes, moves and reads documents, hears of their
  changes, reads what a class, a table and an app are, reads the rows
  of a table and asks `whoami`. [The commands](../commands.md) says of
  each command whether an outside user may send it. Every other
  command refuses it in one sentence, whatever it sent: the users and
  the groups, the comments, the flow of a class, where a value comes
  from.
- **Who did it is left out of what it is answered.** A document does
  not say who made it, changed it or moved it, and an event does not
  say who did it. What they were, a person, an agent or a service,
  stays. The agent itself and the customer it acts for are named as
  ever: the agent reads what it did for Jan.
- **It is told of no comment.** A comment is the company's own note on
  a document.
- **`SystemUsers` and `SystemGroups` are closed to it**, as the lists
  of users and groups are. A live variable that reads one of them is
  refused for such a reader.
- **A variable is the class's to show.** `handler` above has a read
  right for that reason.

## How it works

- **`USER()` stays the agent, and `ACTINGFOR()` is the customer.** The
  agent keeps its own groups and gains none of the customer's.
- **The customer need not be a user of the database.** The id after
  `for` is any text, the one the company keeps for its customer. The
  engine asks one thing of it: that a substitution names it.
- **The substitution ties the agent to one customer, for a time, for
  named classes.** `by` is the agent, `for` the customer, `until` the
  end, and `classes` what it holds for. Only a database administrator
  gives one for somebody else, with a reason, and never to themselves.
  An `outside` user holds no system group, so the agent cannot give
  itself one.
- **What the caller may not read is not there for it.** A document the
  lines do not let the caller read is answered `unknown_document`, and
  a list leaves it out: the agent cannot tell that Eva has an order.
- **A refusal is said in the class's words.** An `outside` user gets
  the label of the transition and its description, and never the line:
  the agent can say it aloud. Such a user is answered the code and the
  message, as in the table above, without the hint and the place; a
  program that calls in Go is told the place too, `/principal/for` for
  a call no substitution lets through.
- **The agent's prompt is advice; the class is the guarantee.**
  Whatever the caller talks the agent into asking, the engine answers
  by the lines.

## What is not there yet

The engine checks the substitution. It does not check the caller.

| Thing | Mark |
|---|---|
| Who the caller is | the company's own, today: its program or a person checks the caller, and a database administrator records the substitution after it |
| A pass for one call | **planned**, after 1.0. Today, while the substitution holds, the agent may act for that customer in another call too. Keep `until` short |
| A code sent to the customer by e-mail or SMS, checked by the engine | **planned**, after 1.0 |
| A record of what was told to whom | **planned**, after 1.0. The [log of reads](../the-log-of-reads.md) keeps a read past a rule and every SQL statement, not an agent's ordinary read |

The sample is in the repository, as the files `DefineApp` and
`DefineClasses` take:
[`examples/apps/customer-service`](../../../examples/apps/customer-service/).

See also: [Let somebody act for a person](acting-for-somebody.md),
[Keep a step for the person](keep-a-step-for-the-person.md),
[Who may](../notions/who-may.md).
