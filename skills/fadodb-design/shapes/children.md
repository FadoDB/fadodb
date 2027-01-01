# Parts with a life of their own: children

Part of [Choose the shape](../parts/shapes.md). A test plays
this page on every push.

## When

The thing is made of parts, and each part has a life of its own: it
waits in states of its own, somebody decides on it apart from the
others, or another person or team works it. The lines of an order that
different factories make; the visits of a service call; each expert's
review of a grant. Then each part is a **child**: a document of its
own class, with a pointer to the document it belongs to, the
**parent**.

A child is a document like any other, with one difference: it holds a
reference to its parent. It has its own states, its own transitions
and its own `access`.

Parts that nobody decides on one by one are [lines](lines.md), kept
inside the document.

## The case

Kasia, in sales, takes order ORD-1: a table and a sofa. The table is
made in the Poznań factory and the sofa in the Łódź one; each factory
sees and moves only its own lines. The order may be delivered only
when every line has been shipped, and it keeps the lines as they were
when it was delivered.

The child comes first, because the parent's list names it:

```json
{
  "name": "OrderLine",
  "label": "Order line",
  "description": "One product of an order, made and shipped by one factory. Born: here, by sales, with its order. Owner: the factory that makes it. List: this class; each order lists its own.",
  "title": "product",
  "variables": {
    "order":   {"type": "ref", "class": "Order", "required": true, "index": true, "label": "Order",
                "description": "The order this line belongs to: its parent."},
    "product": {"type": "text", "required": true, "label": "Product", "list": true},
    "factory": {"type": "text", "required": true, "label": "Factory", "list": true,
                "description": "The group of the factory that makes it, as factory_poznan."}
  },
  "states": {"initial": "queued", "list": ["queued", "made", "shipped"], "final": ["shipped"],
             "labels": {"queued": "Waiting to be made", "made": "Made", "shipped": "Shipped"}},
  "transitions": [
    {"name": "make", "from": "queued", "to": "made", "label": "Made",
     "description": "The factory has made the product."},
    {"name": "ship", "from": "made", "to": "shipped", "label": "Shipped",
     "description": "The factory has sent the product on."}
  ],
  "access": {
    "read":   "INGROUP(\"sales\") OR INGROUP(factory)",
    "create": "INGROUP(\"sales\")",
    "update": "INGROUP(\"sales\")",
    "delete": "FALSE",
    "transition": {"make": "INGROUP(factory)", "ship": "INGROUP(factory)"}
  },
  "rights": {
    "made":    {"*": {"write": "FALSE"}},
    "shipped": {"*": {"write": "FALSE"}}
  }
}
```

```json
{
  "name": "Order",
  "label": "Order",
  "description": "What a customer bought, delivered once every line is shipped. Born: here, by sales. Owner: sales. List: this class.",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true, "label": "Number", "list": true},
    "progress": {"label": "Lines now", "mode": "live",
                 "formula": "QUERY(OrderLine, {product, factory, state}, order = REF(), {product})",
                 "description": "The lines as they stand, for whoever reads the order."},
    "shipped":  {"type": "rows", "label": "Lines at delivery",
                 "schema": {"product": "text", "factory": "text", "state": "text"},
                 "formula": "QUERY(OrderLine, {product, factory, state}, order = REF(), {product})",
                 "mode": "triggered", "on": ["before:deliver", "refresh"],
                 "description": "The lines as they were when the order was delivered."}
  },
  "states": {"initial": "open", "list": ["open", "delivered"], "final": ["delivered"],
             "labels": {"open": "Open", "delivered": "Delivered"}},
  "transitions": [
    {"name": "deliver", "from": "open", "to": "delivered", "label": "Deliver",
     "guard": "COUNT(shipped) > 0 AND ALL(shipped, state = \"shipped\")",
     "description": "Sales hands the whole order to the customer."}
  ],
  "access": {
    "read":   "INGROUP(\"sales\")",
    "create": "INGROUP(\"sales\")",
    "update": "INGROUP(\"sales\")",
    "delete": "FALSE",
    "transition": {"deliver": "INGROUP(\"sales\")"}
  }
}
```

## What it does

Kasia is in `sales`, Piotr in `factory_poznan`, Marta in
`factory_lodz`.

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Kasia | creates ORD-1, then its lines L-1, a table for `factory_poznan`, and L-2, a sofa for `factory_lodz` | made, three documents |
| 2 | Piotr | reads L-2 | refused, `unknown_document`: it is Łódź's |
| 3 | Piotr | makes L-2 | refused, `unknown_document` |
| 4 | Piotr | makes and ships L-1 | done: `shipped` |
| 5 | Kasia | marks the sofa made, and delivers ORD-1 | both refused: `forbidden`, only Łódź marks its line made; `guard_false`, the sofa is still waiting |
| 6 | Marta | makes and ships L-2 | done: `shipped` |
| 7 | Kasia | delivers ORD-1 | done: `delivered`; `shipped` keeps both lines, each `shipped` |

## What makes it this shape

- **Each part is a document**, so it has its own states, its own
  buttons, its own history ("Piotr shipped the table") and its own
  readers: Piotr never sees the sofa, and Kasia, who sees every line,
  cannot say the sofa is made.
- **The child points at its parent** with a `ref`, `index` on, and the
  parent lists its children with a `QUERY` on that pointer. Nothing is
  copied from the parent into the child.
- **The parent's decision reads its children** through a kept list
  (`"mode": "triggered"`, on `before:deliver`): the guard sees the
  lines as they are at that moment, and the order keeps them as they
  were when it was delivered.

## A role of several classes, or of many documents

Built from record 0116 (items 3 and 4; the record is still proposed):

- a pointer may name a list of classes, `"class": ["Order", "Visit"]`,
  so that documents of one class may belong to documents of several,
  or name none, `{"type": "ref"}`, for a document of any class. A
  pointer to a class the role does not take is refused with
  `bad_value` when it is set, by a person, an agent or a rule;
  `order:ORD-1` is kept as `Order:ORD-1`;
- one role may hold many documents, `"type": "array<ref>", "class":
  "Order"`, each pointer checked as a single one is. The document
  named finds those that hold it by `CONTAINS(orders, REF())` where a
  role of one says `order = REF()`: in a list, a guard and a
  `"where"`, each through an index the engine keeps on every list of
  pointers (item 17);
- a role may name a class the database does not have yet, as a
  single pointer may: the class it names is often defined next.

The parent finds its children as above, by the class and the role:
`QUERY(OrderLine, {...}, order = REF())`.

One move for all the children, or for some: the action `transition`
takes `"where"` in place of one id, `{"action": "transition", "class":
"OrderLine", "where": "order = REF() AND state = \"waiting\"", "name":
"cancel"}`. The children in a state `cancel` leaves move after the
parent's commit, each in a commit of its own, as the person who moved
the parent; one its guard or access refuses stays, and the parent's
history has `action_failed` with the code and what the refusal said.
Each child's move names the parent's move as its cause.

The parent's guard may look at its children directly, on a transition
with a name: `{"name": "deliver", "from": "open", "to": "delivered",
"guard": "LOOKUP(OrderLine, COUNT(id), order = REF() AND state <>
\"shipped\") = 0"}`. It reads them inside the commit of the move.
Nothing is written for what it saw; `lineage` with `"guard": true`
works it out again from their history. The kept list above is still
the way when the order should hold the lines as they were.

Children move the parent by a named transition marked `"automatic":
true`, whose guard looks at them: `{"name": "all_shipped", "from":
"open", "to": "delivered", "automatic": true, "guard": "LOOKUP(OrderLine,
COUNT(id), order = REF()) > 0 AND LOOKUP(OrderLine, COUNT(id), order =
REF() AND state <> \"shipped\") = 0"}`: the order has lines, and none
is left unshipped. Without the first half an order with no lines would
be delivered the moment it is made. Nobody takes it by name. After every commit of a line, one made, changed,
moved or deleted, the engine checks the order it names, and the order
it named before when `order` changed; the order moves in a commit of
its own, naming the line's commit as its cause.

A class never names a parent class: the pointer variable is the whole
relation, and its name says what the other document is to this one.

## When it becomes another shape

- If no part is ever decided on or moved by itself, the children are
  [lines](lines.md): fewer documents, one history.
- If a part only leaves a trace (what was spent, what was used) and
  nobody works it, it is a [row a document writes](a-table-a-document-writes.md).
