# ADR-0116: Documents with a parent: a child holds a reference to its parent, is spawned and moved by it, and moves it

- Status: Proposed. Amends ADR-0008 and ADR-0040 (every transition has a name, and one the engine takes by itself is marked `automatic`), ADR-0043 (the action `spawn`; `transition` of a document's children; `set` of the reference; a guard reads the document's children), ADR-0044 (the queue moves children, checks a parent, and works out again a child's values that read its parent), ADR-0050 (an event made for a document names the move that caused it), ADR-0014 (the store keeps the reference and an index on it)
- Date: 2026-12-05

## Context

On 2026-11-23, asked how a booking gets lines that are documents of
their own, the owner said:

> We have to do it completely different. One of the worst and most
> difficult things in my previous system was to synchronise master
> document states and children documents states. I think we need to
> treat in FadoDB parent-child document relation as a first class
> concept, design it first and implement second.

He named the cases he saw: children with states and transitions of
their own; moving the parent moves the children in a state; moving
all children moves the parent; the parent cannot move unless all or
some children are in a state. He deferred the subject.

On 2026-12-05 he opened it again:

> Document on its own - yes, we need structural way for a document to
> name its parent class and instance. - It will be used very often,
> that document children can have their own workflows - we have a very
> good example with [a client's] order line, where each order line can be
> processed by another factory. We should have actions like "spawn a
> child", "move/transition a child/all children"

and, answering question 12:

> every child is a document just like every other document, with one
> difference, it holds a reference to a parent.

What stands today, on main 8ca5c57: a designer adds a `ref` variable
by hand, `order`, and the engine does not know it names a parent. A
rule's `create` makes a document of another class, with `each` one
for each element of a list; a rule's `transition` moves one named
document. A guard reads only its own document. The hand-made way for
"all children move the parent" is a count kept on the parent by
`LOOKUP` and refreshed by each child; its trial of 2026-11-23 found a
condition that passed the check and counted zero, and a refresh that
had to cut "Order:" off the pointer's text.

The case. A company makes furniture to order. Ewa Kowalska orders a
Sideboard, a Wardrobe and a Shelf: order SO-501. Olga in sales confirms
it. The Sideboard is made in Poznań, where Piotr works; the Wardrobe
and the Shelf in Bydgoszcz, where Marta works. The order has one
factory order for each factory, and each factory order its lines.

```
SO-501 (Order, Ewa Kowalska)
├── FO-501-P (FactoryOrder, Poznań)
│   └── Sideboard (OrderLine)
└── FO-501-B (FactoryOrder, Bydgoszcz)
    ├── Wardrobe (OrderLine)
    └── Shelf (OrderLine)
```

The owner's answers of 2026-12-05, each to one question put with the
case: questions 4 to 12, 14 and 15, all "yes".

## Decision

1. **A class names its parent class.** One word, beside `name`:

   ```json
   "parent": "Order"
   ```

   Every document of the class holds a reference to one document of
   that class. Otherwise a child is a document like any other: its
   own variables, states, transitions, rules, access and history.

2. **The parent's class name is the reference.** In a child's
   formulas `Order` is the pointer to its parent, a `ref`, and
   `Order.customer` a variable of it, as in a query over lines
   (ADR-0115). On a parent, its own children are a query:

   ```
   QUERY(OrderLine, {item, state}, FactoryOrder = REF(), {item})
   ```

   Across levels the names chain: `FactoryOrder.Order = REF()` lists
   every line of an order from the order.

3. **`spawn` makes a child.** A rule's action, written as `create`
   is, with `class`, `values`, `id`, `each` and `as`; it sets the new
   document's reference to the document whose rule runs. It is
   refused when the class checked names another class as its parent.
   A child is never made without its parent: a `create` of a class
   with a parent is refused, by a rule and by the command alike,
   unless it names the parent in `values`.

   ```json
   {"on": "transition", "name": "confirm",
    "do": [{"action": "spawn", "class": "FactoryOrder", "each": "factories", "as": "f",
            "values": {"factory": "f"}}]}
   ```

4. **`transition` moves children.** The action takes `"children"`
   with the child class in place of `"class"` and `"id"`, and a
   `"where"` to move some of them:

   ```json
   {"action": "transition", "children": "OrderLine", "name": "cancel"}
   {"action": "transition", "children": "OrderLine", "where": "item = \"Shelf\"", "name": "start"}
   ```

   A child in a state the transition does not leave stays where it
   is, and that is no refusal.

5. **Children move after the parent's commit, each by itself.** The
   commit queues the action (ADR-0044); the worker moves each child
   in a commit of its own, as the person whose change set the rule
   off. A child that is refused, by a guard or by its access, stays,
   and the refusal is reported: to that person, and in an event in the
   parent's history: "Sideboard not cancelled: the guard of `cancel`
   failed". The parent's move stands.

6. **A guard reads its children.** In a guard, a child class's name
   is this document's children of that class, for `ALL`, `ANY` and
   `COUNTIF`:

   ```json
   {"name": "ship", "from": "ready", "to": "shipped",
    "guard": "ALL(FactoryOrder, state = \"made\" OR state = \"cancelled\")"}
   ```

   The engine reads them inside the commit of the parent's move, and
   keeps what it read in the event, so that what the guard saw can be
   read afterwards. A designer who wants all children moved or none
   writes such a guard on the parent's transition.

7. **Every transition has a name, and the engine's own are marked.**
   The owner's word of 2026-11-13: "We should not have transitions
   without a name, because we always need to be able to identify the
   transition." A transition the engine takes by itself when its guard
   holds says so:

   ```json
   {"name": "ready", "from": "confirmed", "to": "ready", "automatic": true,
    "guard": "ALL(FactoryOrder, state = \"made\" OR state = \"cancelled\")"}
   ```

   Its line under `access.transition` is `FALSE`. A class defined with
   a transition without a name is refused, with a hint; classes stored
   before are named by the engine when they are defined again
   (item 16).

8. **Children move their parent.** After every commit that spawns,
   moves or deletes a child, or changes its reference (item 11), the
   queue checks the parent's automatic transitions, once. When two
   children finish at the same moment, the first check moves the
   parent and the second finds nothing to take.

9. **A child has its own access.** Its class's `access` and `rights`
   decide who reads and changes it, as for any document. A factory
   sees its own lines, and reads the customer's name from a value of
   the line without being let into the order.

10. **A value read from the parent follows it.** A child's formula
    that reads its parent, `"customer": {"formula": "Order.customer"}`,
    is worked out again after each commit that changes the parent,
    through the queue. A child in a final state takes no value and
    keeps what it had (ADR-0039). A value copied in `spawn`'s
    `values` is the child's own and stays.

11. **The reference may change, by a rule.** A rule's `set` may give
    the reference another document of the parent's class:

    ```json
    {"on": "values_change", "variables": ["new_order"], "if": "NOT ISBLANK(new_order)",
     "do": [{"action": "set", "values": {"FactoryOrder": "REF(\"FactoryOrder\", new_order)", "new_order": "\"\""}}]}
    ```

    The child keeps its state and its values. Both parents check their
    automatic transitions (item 8). No command sets the reference
    directly.

12. **History.** A move made for a child is an event in the child's
    history, naming the move that caused it: `cancel`, caused by
    SO-501's `cancel`, by Olga. The parent's history has one event for
    the outcome: which children moved and which were refused. An
    automatic move names the child's move that set it off. A change of
    the reference is an event in the child's history and in both
    parents'.

13. **Levels.** A class with a parent may itself be named as a
    parent, to any depth. `ALL`, `ANY`, `COUNTIF` and `"children"`
    reach one level down; moves pass up one level at a time through
    item 8.

14. **The store.** The reference is a column of the class's current
    table and its history, with an index, so that a parent's children
    are one indexed read. The stores add it when a class with a parent
    is defined (ADR-0014).

15. **The checks of a class.** It is refused, each with a hint, when:
    the parent class is not defined; a variable is called by the
    parent's class name; `spawn` names a class whose parent is another
    class; `"children"` names a class that is not a child of this one;
    a guard names a child class that is not a child of this one.

16. **Classes stored before.** A transition without a name in a class
    stored before this record is named by the engine when the class is
    defined again, from its states: `filed_to_checked`. The name is
    shown in the answer to `define`, so that the designer can change
    it.

## Open, for the owner to strike

- **A spawned child's id.** `spawn` takes `id` as `create` does;
  without one, the engine's own id. The other way: the parent's id and
  a position, `SO-501-1`, by default.
- **Deleting a parent that has children.** Proposed: refused while it
  has children, `has_children`. The other ways: the children are
  deleted with it; the children stay without a parent.
- **A class that is its own parent**, a task with sub-tasks. Proposed:
  allowed, and a change of reference that would make a document its
  own ancestor is refused, `cycle`. The other way: refused when the
  class is checked.
- **`each` over a formula.** `each` takes the name of a list variable
  of the class today. The case needs one factory order per factory,
  `UNIQUE(items.factory)`, and each factory order's lines,
  `FILTER(Order.items, factory = THIS.factory)`. Proposed: `each`
  takes a formula whose value is a list. The other way: the designer
  keeps the list in a variable first.
- Item 3: a `create` of a child class refused unless it names its
  parent. The other way: allowed, and the reference blank until a
  rule sets it.
- Item 16: names given by the engine to the transitions of stored
  classes. The other way: such a class is refused until the designer
  names them.

## Consequences

- The owner's cases of 2026-11-23 are each one line of a class: the
  parent moves its children (item 4), the children move the parent
  (items 7 and 8), the parent cannot move until its children are in a
  state (item 6), children have their own states and transitions
  (item 1).
- The hand-made count on the parent, and its traps, are no longer
  needed. The Purchase and Approval sample is rewritten with a parent
  when this is built.
- A child's move never waits for its parent, and a parent's move
  never locks its children: an order of 200 lines worked at once does
  not queue behind one document. The price is a moment in which a
  parent has not yet followed its children, or children their
  parent; the history shows the cause of each step.
- A guard reads other documents inside a commit for the first time.
  Its cost with 200 children is measured, by the rules of `docs/perf/`,
  before it is promised.
- Every transition is named: in the history, on the flow (ADR-0063),
  and where actions hang.
- Nothing here is built.
