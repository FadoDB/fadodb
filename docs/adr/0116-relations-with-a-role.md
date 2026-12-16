# ADR-0116: Relations with a role: a document names another document by class and id in a pointer variable, and the document named reads, moves and is moved by those that name it

- Status: Proposed. Amends ADR-0076 (a `ref` may name no class or a list of classes, and a list of pointers may name them), ADR-0008 and ADR-0040 (every transition has a name, and one the engine takes by itself is marked `automatic`), ADR-0043 (a guard may look into another class; the action `transition` takes `where` in place of one id), ADR-0044 (the queue moves the documents such an action finds, and checks the automatic transitions of a document that others name), ADR-0050 (an event made for a document names the move that caused it), ADR-0014 (an index on a list of pointers)
- Date: 2026-12-05; rewritten 2026-12-07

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
some children are in a state.

On 2026-12-05 he opened it again:

> Document on its own - yes, we need structural way for a document to
> name its parent class and instance. - It will be used very often,
> that document children can have their own workflows - we have a very
> good example with [a client's] order line, where each order line can be
> processed by another factory. We should have actions like "spawn a
> child", "move/transition a child/all children"

and: "every child is a document just like every other document, with
one difference, it holds a reference to a parent."

This record, as first written that day, had the child's class name
its parent class, `"parent": "Order"`. On 2026-12-07 the owner read
that line and threw it out:

> This is wrong. Class has no parent, This is NOT a object programming
> inheritance. It is a relation with a role. Instances of the same
> class can be spawned by many different classes. And let me tell you
> more, an instance can be related to many other instances of
> different classes. Instance needs to name a document providing a
> class and ID and relationship role.

The record is rewritten on that word. Nothing had been built from it.

What stands today, on main 2bebdf3; each refusal was tried with
`fadodb class check`:

- A pointer variable, `"type": "ref"`, holds a class and an id as one
  value, `Expense:EX-104`. Its definition must name one class; without
  `"class"` it is refused.
- `"type": "array<ref>"` is taken when it names no class, and refused
  with `"class"`: "only a ref has a class".
- A rule's `create` makes a document of another class and may hand it
  a pointer to its maker, `"values": {"invoice": "REF()"}`; with
  `each`, one for each element of a list.
- The document named lists those that name it, one class at a time:
  `QUERY(ExpenseDocument, {…}, parent = REF())`.
- A guard reads only its own document: one that looks into another
  class is refused, "a guard reads its document and nothing outside
  it". A rule's `transition` moves one named document.
- The hand-made way for "all children move the parent" is a count kept
  on the parent by `LOOKUP` and refreshed by each child; its trial of
  2026-11-23 found a condition that passed the check and counted zero.

The case. A company is sent invoices for what it buys. Ann files
expense EX-104, the print of catalogues by vendor V-12, with two
papers: the invoice and a specification. Olga in accounting reads the
papers. The vendor's contract is a paper of the vendor. When the
expense is approved, journal entry JE-9 is written for it, and payment
P-3 pays it.

| Document | names: class | id | in the role |
|---|---|---|---|
| Document D-1, the invoice | Expense | EX-104 | `parent` |
| Document D-2, the specification | Expense | EX-104 | `parent` |
| Document D-7, the contract | Vendor | V-12 | `parent` |
| Journal entry JE-9 | Expense | EX-104 | `parent` |
| Journal entry JE-9 | Payment | P-3 | `paid_by` |
| Expense EX-104 | Vendor | V-12 | `vendor` |

D-1 and D-7 are documents of one class, made by documents of two
classes. JE-9 is one document that names two, of two classes.

The owner's answers. On 2026-12-05, questions 5 to 12, 14 and 15, each
put with a case: all "yes"; question 4 of that day, the class naming
its parent, is the line he threw out. On 2026-12-07, questions 1 to 7
of that day: the picture above, "yes"; "2. A. I like the idea of
pointer variable."; "3. yes"; "yes, many."; "5. B."; "6, yes,";
"7. yes".

## Decision

1. **A class has no parent.** A relation belongs to a document. The
   document names another document by three things: its class, its id,
   and the role it plays.

2. **A role is a pointer variable of the class, and its name is the
   role.** The class says which roles its documents have; each
   document says which document plays the role, by class and id.

   ```json
   "parent": {"type": "ref", "class": ["Expense", "Vendor"], "required": true, "label": "Belongs to"}
   ```

   ```json
   {"id": "D-1", "values": {"parent": "Expense:EX-104", "file_name": "FV-88.pdf", "kind": "invoice"}}
   {"id": "D-7", "values": {"parent": "Vendor:V-12", "file_name": "contract.pdf", "kind": "contract"}}
   ```

   A document cannot hold a role its class does not have. Everything a
   variable has, a role has: a label, `required`, the `rights` that say
   who may set it in which state, and its changes in the history.

3. **A role says which classes it accepts.** `"class"` left out: a
   document of any class may play the role. A list: one of those. One
   name: as today. A pointer to a document of a class the role does not
   accept is refused when it is set.

   ```json
   "parent":  {"type": "ref"}
   "parent":  {"type": "ref", "class": ["Expense", "Vendor"]}
   "paid_by": {"type": "ref", "class": "Payment"}
   ```

4. **A role may hold many documents.** A list of pointers, with
   `"class"` as in item 3. Each pointer in the list is checked as a
   single pointer is: the document is there, and whoever sets the
   pointer may read it (ADR-0076).

   ```json
   "pays": {"type": "array<ref>", "class": "Expense", "label": "Pays"}
   ```

   ```json
   {"id": "P-3", "values": {"pays": ["Expense:EX-104", "Expense:EX-105"]}}
   ```

   A list says which documents, and nothing more about each: an amount
   for each belongs in lines or in a document of its own.

5. **`create` makes the related document; there is no other action for
   it.** The maker is given to a role among the values, by `REF()`,
   the pointer to the document whose rule runs. What the owner called
   "spawn a child" is such a `create`.

   ```json
   {"on": "transition", "name": "send",
    "do": [{"action": "create", "class": "ExpenseDocument", "each": "papers", "as": "p",
            "values": {"parent": "REF()", "file_name": "p.file_name"}}]}
   ```

   The same lines in the class Vendor make documents whose `parent` is
   a vendor. A role that is `required` keeps a document from being
   made without the document it names, by a rule and by the command
   alike.

6. **The document named says the class and the role.** It reaches
   those that name it with the words a query has today: the class as
   the source, and the role compared with `REF()`. In three places:

   a list, which stands today,

   ```json
   "documents": {"label": "Documents", "mode": "live",
                 "formula": "QUERY(ExpenseDocument, {file_name, kind, state}, parent = REF(), {file_name})"}
   ```

   a guard,

   ```json
   {"name": "describe", "from": "received", "to": "to_describe",
    "guard": "LOOKUP(ExpenseDocument, COUNT(id), parent = REF() AND kind = \"invoice\" AND state = \"read\") = 1"}
   ```

   and one move for all of them, or for some: the action `transition`
   takes `"where"` in place of `"id"`,

   ```json
   {"on": "transition", "name": "withdraw",
    "do": [{"action": "transition", "class": "ExpenseDocument",
            "where": "parent = REF() AND state = \"new\"", "name": "withdraw"}]}
   ```

   There is no word for "children", and none for "all that name this
   document, whatever their class".

7. **A guard that looks into another class reads inside the commit.**
   The engine reads the documents inside the commit of the move, and
   keeps what it read in the event, so that what the guard saw can be
   read afterwards. A designer who wants all of them moved or none
   writes such a guard on the transition.

8. **The documents an action finds move after the commit, each by
   itself.** The commit queues the action (ADR-0044); the worker moves
   each document in a commit of its own, as the person whose change
   set the rule off. A document in a state the transition does not
   leave stays where it is, and that is no refusal. One that is
   refused, by a guard or by its access, stays, and the refusal is
   reported: to that person, and in an event in the history of the
   document whose rule ran: "D-2 not withdrawn: the guard of
   `withdraw` failed". That document's own move stands.

9. **Every transition has a name, and the engine's own are marked.**
   The owner's word of 2026-11-13: "We should not have transitions
   without a name, because we always need to be able to identify the
   transition." A transition the engine takes by itself when its guard
   holds says so:

   ```json
   {"name": "papers_complete", "from": "received", "to": "to_describe", "automatic": true,
    "guard": "LOOKUP(ExpenseDocument, COUNT(id), parent = REF()) > 0 AND LOOKUP(ExpenseDocument, COUNT(id), parent = REF() AND state <> \"read\") = 0"}
   ```

   Its line under `access.transition` is `FALSE`. A class defined with
   a transition without a name is refused, with a hint; classes stored
   before are named by the engine when they are defined again
   (item 19).

10. **Documents move the document they name.** The engine reads from
    the guard of an automatic transition which class and which role it
    looks at. After every commit that creates, moves or deletes a
    document of that class, or changes that role of it (item 13), the
    queue checks the automatic transitions of the document named,
    once. When two documents finish at the same moment, the first
    check moves it and the second finds nothing to take.

11. **A document has its own access.** Its class's `access` and
    `rights` decide who reads and changes it, as for any document.
    Whoever reads a Document need not be let into the Expense it
    names.

12. **A value read from the document named follows it.** A formula of
    a document that reads a variable of the document it names is
    worked out again after each commit that changes that document,
    through the queue. A document in a final state takes no value and
    keeps what it had (ADR-0039). A value copied in `create`'s
    `values` is the document's own and stays. How such a formula is
    written is open, below.

13. **A role may change.** It is a variable: `rights` say who may
    write it and in which state, and a rule's `set` may give it
    another document. A class that lets nobody but a rule change it
    writes `"write": "FALSE"` for it. The document keeps its state and
    its other values. The documents named before and after both check
    their automatic transitions (item 10).

14. **History.** A move made for a document by item 8 is an event in
    that document's history, naming the move that caused it:
    `withdraw`, caused by EX-104's `withdraw`, by Ann. The history of
    the document whose rule ran has one event for the outcome: which
    documents moved and which were refused. An automatic move names
    the move that set it off. A change of a role is an event in the
    document's history and in the history of both documents named.

15. **Levels.** A document that is named may itself name another, to
    any depth. A guard and a `"where"` reach the documents that name
    this one; moves pass along one step at a time through item 10.

16. **Nothing is inherited.** Every class has its own states and
    transitions. A document takes none from the document it names.
    Following is an action (item 6). A designer who wants the same
    states in two classes writes them in both; the classes are
    independent after that.

17. **The store.** A pointer has an index today, so the documents that
    name a document in a role are one indexed read for each class. A
    list of pointers gets an index of its own, so that the same holds
    for a role of many (ADR-0014).

18. **The checks of a class.** It is refused, each with a hint, when:
    a role names a class that is not defined; a `"where"` or a guard
    compares with `REF()` a role that cannot hold a document of this
    class; a `"where"` names a variable the other class does not have;
    a `create` gives `REF()` to a role that does not accept this
    class.

19. **Classes stored before.** A transition without a name in a class
    stored before this record is named by the engine when the class is
    defined again, from its states: `filed_to_checked`. The name is
    shown in the answer to `define`, so that the designer can change
    it.

## Open, for the owner to strike

- **Reading a value through a role.** Today a formula reads another
  document by `LOOKUP`. Proposed: where a role names one class, the
  formula may go through it, `parent.vendor`; where it names several
  or none, the formula says the class in a `LOOKUP`. The other way:
  `LOOKUP` only.
- **Deleting a document that others name.** Proposed: refused while a
  document names it in a `required` role, `is_named`; a role that is
  not required is emptied. The other ways: the documents that name it
  are deleted with it; they stay, pointing at nothing.
- **Automatic moves that set each other off.** A document may name one
  that names it. Proposed: the automatic moves that follow from one
  commit are counted, and past a fixed number the chain stops and is
  reported as a dead action. The other way: refused when the classes
  are checked, wherever two automatic guards look at each other.
- **`each` over a formula.** `each` takes the name of a list variable
  of the class today. Proposed: `each` takes a formula whose value is
  a list. The other way: the designer keeps the list in a variable
  first.
- Item 19: names given by the engine to the transitions of stored
  classes. The other way: such a class is refused until the designer
  names them.

## Consequences

- The owner's cases of 2026-11-23 are each one line of a class, said
  by role: a document moves those that name it (item 6), they move it
  (items 9 and 10), it cannot move until they are in a state (items 6
  and 7), and each has its own states and transitions (items 11 and
  16).
- There is one way for a document to name a document, the pointer
  variable, and one action that makes a document, `create`. The class
  format gains no word for a parent, for children or for spawning.
- Documents of one class may be made by documents of many classes, and
  one document may name many, in as many roles as its class has.
- A role that names no class cannot be checked against one class when
  the class is defined: a comparison of such a pointer is checked when
  it is made. Where a role names its classes, `type_mismatch` holds as
  today.
- The hand-made count on the parent, and its traps, are no longer
  needed. The Purchase and Approval sample is rewritten with a role:
  each approval names its purchase in the role `purchase`, and the
  purchase moves by two automatic transitions that count them.
- A document's move never waits for the document it names, and that
  document's move never locks those that name it: two hundred of them
  worked at once do not queue behind one document. The price is a
  moment in which one has not yet followed the other; the history
  shows the cause of each step.
- A guard reads other documents inside a commit for the first time.
  Its cost with 200 documents is measured, by the rules of
  `docs/perf/`, before it is promised.
- Every transition is named: in the history, on the flow (ADR-0063),
  and where actions hang.
- Built so far, on the owner's "Let's implement" of 2026-12-08:
  items 2 to 4 (a role takes one class, a list of them or any, and may
  hold many documents), the last check of item 18 (a `create` that
  gives `REF()` to a role that does not take the class), and the third
  place of item 6 with item 8 (the action `transition` with `"where"`,
  and the check of a `"where"` against the role it compares), and the
  second place of item 6 with item 7 (a guard that looks into another
  class, on a transition with a name, and its check of item 18). What
  such a guard saw is not kept in the event, as item 7 says: on the
  owner's answer "B." of 2026-12-08 it is worked out again from the
  history of the documents it read, as lineage works out a kept value
  (ADR-0099), when `lineage` is asked with `"guard": true`; nothing is
  written for it. The guard of a transition without a name still reads
  its document alone. Items 9 (the mark `automatic` on a transition
  with a name), 10 and 13 are built: a commit of a document that a
  role names to an automatic guard queues a check of the document
  named, before and after, which the worker makes in a commit of its
  own. Different from the text above: the check follows every commit
  of such a document, a change of any of its values too, since the
  guard may read them (`kind = "invoice"`); a check that passes the
  bound of a chain of actions is written dead with `too_deep`, as the
  first of the open ways says. A document in a final state is not
  checked: those that name it may go on changing after it has ended,
  as the reviews still open do when the first no withdraws them, and
  their checks are no failure in its history. Item 9's refusal of a transition
  without a name, and item 19, are built too. Different from item 19's
  text: the engine names the transitions without a name of a class
  only while the stored class still has one, so that a class that has
  none left refuses a new one as a new class does; and each one it
  names is marked automatic, since the engine took it by itself. Of item
  14, each move names the move that caused it; the document whose rule
  ran has one outcome event for each document, `action_run` or
  `action_failed` with its code, and not one event for all. The rest
  is not built yet. Two differences from the text above, for the owner
  to strike: a role that names a class the database does not have is
  taken as a pointer of one class is today, not refused, since a
  class is often defined before the class it names, which lists it;
  and a role given other classes is accepted while documents hold it,
  the documents keeping what they hold (ADR-0039). Item 17 is built: the engine
  keeps an index on the pointers of every list of them, and a
  condition over the documents of a class asks such a list through it,
  in a list, a guard and a `"where"`, and lineage replays such a guard
  over the documents as they were. Different from the text above, for
  the owner to strike: a role of many is asked by `CONTAINS(pays,
  REF())`, the function a formula has for whether a list holds a value,
  where a role of one is compared with `=`, so that a pointer and a
  list of them are not one comparison; an automatic transition that
  asks one is checked for each document the list holds before and
  after a commit. The manual's
  guide "Ask several people and go on when all have agreed" shows
  roles, automatic transitions and `"where"` together, played by a
  test.
