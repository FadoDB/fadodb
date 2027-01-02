# Write a class

Step 5 of [the guide](../SKILL.md): the engineer's work, once the plan
is confirmed. The syntax is in the manual; this part says what to read,
in which order to work, and what goes wrong most often. What each part
of a class can do today is in [`works-today`](works-today.md).

## Read first

| Read | For |
|---|---|
| [`docs/manual/class.md`](../../../docs/manual/class.md) | every block of a class and every word in it. Read it whole before you write a class |
| [`docs/manual/notions/`](../../../docs/manual/notions/) | the seven ideas, one chapter each, with a class and a story of named people: classes and documents, variables and formulas, states and transitions, rules and actions, who may, history and the log, time |
| [`docs/manual/formula-language.md`](../../../docs/manual/formula-language.md) | how a formula is written, what mixes with what, blanks, exact numbers, days, and what a failure means in each place |
| [`docs/manual/guides/`](../../../docs/manual/guides/) | one task a page, each with a class a test runs. Take the pattern from the guide |
| [`docs/manual/tables.md`](../../../docs/manual/tables.md) | reference data: the definition of a table, its rows, `LOOKUP`, the three actions of a rule that write a row, and who may. Read it before a class looks a value up or feeds a table |
| [`docs/manual/system-tables.md`](../../../docs/manual/system-tables.md) | the app System and its four tables: the apps, the classes, the users and the groups of the database, read as any table and written by nobody. Read it before a class names a person by their id or a page lists the apps |
| [`docs/manual/schemas-and-objects.md`](../../../docs/manual/schemas-and-objects.md) | a value with named fields: defining a schema, the nine the engine brings, and the table of what a class can and cannot do with an object today. Read it before you give a class an object |
| [`docs/manual/files.md`](../../../docs/manual/files.md) | a file on a document: the bytes are put first, the document then names their hash; who may open a file, and the guard `NOT ISBLANK(scan.hash)` |
| [`docs/manual/triggered-variables.md`](../../../docs/manual/triggered-variables.md) | a computed variable worked out only at chosen moments and kept in between: the rate of the day an invoice was checked, who made a move, a count of other documents. Read it before you write `"mode": "triggered"`: the guard of a move does not see what the move works out, and whoever may see a document may refresh it |
| [`docs/manual/live-variables.md`](../../../docs/manual/live-variables.md) | a computed variable worked out when it is read, for the reader, and kept nowhere: the days a document has waited, whether the reader wrote it. Read it before you write `"mode": "live"`: nothing that is kept or decided may read such a variable |
| [`docs/manual/lists.md`](../../../docs/manual/lists.md) | a list of other documents on a document, such as the invoices of an order: a live variable whose whole formula is a `QUERY`. Read it before you write one: the class with the list is defined after its source, the condition reads the listed document by bare names and this one by `THIS.name` and `REF()`, and the engine keeps an index on the pointer by itself |
| [`docs/manual/functions.md`](../../../docs/manual/functions.md) | every function, with the ones this engine does not have yet marked. Check a function here before you use it. The engine you talk to answers the same list, for its own version, with the command `list_functions` |
| [`docs/manual/refusals.md`](../../../docs/manual/refusals.md) | every code the engine answers with, and what it means |
| [`docs/manual/glossary.md`](../../../docs/manual/glossary.md) | the words, and which are the engine's and which are yours |

## The shape of a class

A class is one JSON document with these blocks. This one is small and
complete; the engine accepts it as it stands, with no note.

```json
{
  "name": "Request",
  "label": "Request",
  "description": "A request for money that an employee files and a named approver decides.",
  "title": "subject",
  "variables": {
    "subject":  {"type": "text", "required": true, "label": "Subject", "list": true,
                 "description": "What the money is for, in the employee's words."},
    "amount":   {"type": "money", "scale": 2, "label": "Amount", "list": true, "format": "#,##0.00",
                 "description": "How much is asked for, before tax."},
    "approver": {"type": "text", "required": true, "label": "Approver",
                 "description": "The id of the person who decides the request."},
    "with_tax": {"formula": "ROUND(amount * 1.23, 2)", "label": "With tax", "format": "#,##0.00",
                 "description": "The amount with 23% VAT, to the cent."}
  },
  "sections": {
    "money":    {"label": "Money", "description": "What is asked for, with and without tax.",
                 "variables": ["subject", "amount", "with_tax"]},
    "decision": {"label": "Decision", "description": "Who decides the request.",
                 "variables": ["approver"]}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"],
             "labels": {"draft": "Draft", "filed": "Waiting for approval", "approved": "Approved"},
             "descriptions": {
               "draft":    "The employee writes the request.",
               "filed":    "Waiting for the approver's decision.",
               "approved": "Approved; the request changes no more."}},
  "transitions": [
    {"name": "file",    "from": "draft", "to": "filed", "guard": "amount > 0", "label": "File",
     "description": "The employee sends the request to the approver."},
    {"name": "approve", "from": "filed", "to": "approved", "label": "Approve",
     "description": "The approver accepts the request."}
  ],
  "access": {
    "read":   "CREATEDBY() = USER() OR approver = USER()",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER()",
    "delete": "FALSE",
    "transition": {"file": "CREATEDBY() = USER()", "approve": "approver = USER() AND CREATEDBY() <> USER()"}
  },
  "rights": {
    "filed": {"*": {"write": "FALSE"}}
  }
}
```

## The order of the work

1. **The plan is confirmed first**: what the organisation keeps
   ([`look`](look.md)), the draft and its questions ([`ask`](ask.md)),
   the shape of each thing ([`shapes`](shapes.md)) and the plan
   ([`plan`](plan.md)).
2. **Define the app first**, with `define_app`, when the process does
   not belong in one that is there; then each table and class with
   `"app"`. Tables come before the classes that read them, and a class
   pointed at before the class that points at it.
3. **Name the pattern of each decision's flow.** Every process in the
   catalogue is one of six patterns or two together: the approval
   chain, the lifecycle register, the ledger and the period, matching
   and reconciliation, the case with a clock, the schedule of
   obligations. The states and the guards follow from the pattern.
4. **List the fields and type each one.** Money is exact, with a scale
   and a currency; a date is a calendar day; a value from a fixed list is
   an enum; a repeated line with no life of its own is a `rows` variable
   with a schema, and one with a life of its own is a child (step 3). Mark what
   is required and write defaults as formulas. **Give each a `label` and
   a `description`.** The label is what a person reads in place of the
   name; the description is what an agent reads before it fills the
   field and a person reads as help. Write it as a programmer writes a
   comment: what the field holds and where it comes from. Mark `"list":
   true` on the fields The List should offer as columns, in the order
   you want them, and give a number or a date a person reads a `format`
   in Excel's patterns, `#,##0.00` or `d mmm yyyy`.
   **Group the fields in sections**, the outline of the document a page
   draws and an agent reads: `"sections": {"amounts": {"label":
   "Amounts", "description": "What the invoice asks us to pay.",
   "variables": ["net", "vat", "total"]}}`. A field is in one section at
   most, and one in none belongs to the document as a whole; a section
   may hold sections, four deep, and its name is not a field's. A
   section has no condition: a part shown only when something holds
   reads a computed variable, `has_delivery`, which every page and every
   agent reads alike. Where the screen puts a section is the page's.
5. **Write the formulas you would write in the spreadsheet.** The engine
   computes; the agent never does arithmetic. Division by zero is an
   error unless the formula says what to do with `IFERROR`.
6. **Draw the states, then the transitions, then the guards.** Give
   every transition a name, and each state and transition a label and a
   description: the states' under `labels` and `descriptions` in the
   states block, by name. A guard says what must hold for the
   document (`total > 0`); who may take the transition goes under
   `access.transition` in step 8. A terminal state freezes the
   document.
   **How a document is made and how it is saved are moves too**
   (ADR-0131, on main, not yet in a release). A class with an
   `initial` state has `create` and `save` without writing them, and
   most classes need no more. Write a making, a transition whose
   `from` holds `start`, when a document begins in more than one
   state, or its beginning has its own people, condition or actions:
   `{"name": "file", "from": ["start", "draft"], "to": "filed"}`; the
   create then names it, `"transition": "file"`. Write a move that
   stays, a transition with no `to`, when a save has a name, a
   condition or actions of its own: `{"name": "save", "from":
   "draft"}`; `set` takes one named `save`, and `"update": "FALSE"`
   closes the plain save where only the moves you write may store
   anything. Never hang a call to another system on a create or a save
   that has no name: hang it on a move a person sees on the flow, or
   on the state that move enters. A making is not automatic and has no
   timer; a document that is made by itself is made by an action of
   another document, on a move of that one.
7. **Write the rights per state.** Which fields are read-only once
   approved, which group may write a discount, who the editors are in
   each state. The table is state, then variable, then `write` or
   `read`; `*` stands for every state or every variable; a cell is a
   formula or a list of groups. "In review only reviewers edit" is
   `"rights": {"review": {"*": {"write": ["reviewers"]}}}`. The line of
   the document's state is asked before the line of `*`, and within a
   state the most specific name wins. **A section stands where a
   variable stands**: `"review": {"amounts": {"write": ["finance"]}}`
   gives every field of the amounts, and of the sections inside it, to
   finance in review, and `"vat": {"write": "FALSE"}` beside it still
   closes one of them. The order is the variable's own line, its
   section's, each section around that one, then `*`. A refusal's hint
   names the line that decided, `review / amounts`: mend that line.
   **What a guard needs from outside the document is brought first**
   (ADR-0078). A guard reads the document, the caller, the clock, the
   state and the life of the document; `LOOKUP` and `QUERY` in a guard
   are refused with `not_allowed`. Give the lookup a triggered variable
   that lists `"before:<transition>"`: it is worked out when somebody
   asks for the transition, before the guard is asked, and kept in the
   version the move makes, so the log holds the number the condition
   decided on. `"on": ["enter:review"]` keeps the number of the day
   the document was filed; `"on": ["enter:review", "before:approve"]`
   takes the number of the moment of approval. A refusal says what
   was brought, under `brought`. An automatic transition has nobody
   asking, so nothing is brought before its guard: bring its number at
   the entry of the state, or by a refresh.
   **A decision over other documents keeps the lines it stood on**
   (ADR-0078). "Close the order when every invoice is paid" reads the
   invoices; make them a list the order keeps, a triggered variable
   whose whole formula is a `QUERY`, with `"type": "rows"` and a
   `schema` of the QUERY's columns:
   `"settled": {"type": "rows", "schema": {"number": "text", "state": "text"}, "formula": "QUERY(Invoice, {number, state}, order = REF())", "mode": "triggered", "on": ["before:close"]}`,
   and the guard `COUNT(settled) > 0 AND ALL(settled, state = "paid")`.
   The version the closing makes holds those lines. A list to browse
   is `"mode": "live"` instead: asked at every read, kept nowhere.
   **For a triggered variable `write` says who may bring its value
   again** with `refresh` (ADR-0078): a value a decision stands on,
   such as a limit brought from a table, gets
   `"*": {"limit": {"write": "FALSE"}}, "review": {"limit": {"write": ["managers"]}}`,
   so that nobody without a part in the document changes the number
   somebody is deciding on. With no line, whoever may read the
   document may refresh it.
   Rights narrow what `access` allows and never widen it.
8. **Write the rules.** They run. Read `Actions` first: a rule names an
   engine action or one the catalogue lists, and gives a defined action
   its arguments under `args`, a formula for each parameter. To reach
   an API that has no action yet, write a definition with a `request`,
   check it with `ValidateAction`, look at what it would send with
   `PreviewAction`, and run it once with `TryAction` before a document
   depends on it. Never write a token into a definition or a class: a
   request reads it with `SECRET("name")`, and the host program
   supplies it. To go on from the answer, give the action an `into`
   and guard the next transition on the variable it fills; guard
   another on the error variable, so that a failure is a state and not
   a document that waits for ever.
   Where one thing happens when a condition holds and another when it
   does not, write one rule with `if`, `do` and `otherwise`:
   `{"on": "transition", "name": "file", "if": "amount > 5000", "do":
   [...], "otherwise": [...]}`. The engine asks the condition once and
   runs one of the two lists. Do not write a second rule with the
   opposite condition for this: it is asked after the first rule has
   changed the document, so both can run. A choice between two values
   is still an `IF(...)` inside one `set`, and a choice between two
   paths of the process is two transitions, each with a name.
   **Write the access rules**, all four: who sees a document, who
   creates one, who changes it and who deletes it. They are enforced.
   A transition that only some may take gets a rule of its own under
   `access.transition`; one without is open to whoever may `update`.
   What a rule does to another document is done as the person who set
   it off, so that person needs the other class's rules to let them.
   **A table has two rules too**: `"access": {"read": "TRUE", "write":
   "INGROUP(\"treasury\")"}`, each about the table as a whole. A rule's
   `table.update` is refused when whoever set the rule off may not
   write the table. Whether you may define at all is the host
   program's to say: defining is for the system group `designers`,
   which it gives a caller in `Principal.System`. Without it expect
   `forbidden`, naming the group. One kind of class needs no designer:
   a free class, which says `"free": true` and names an app whose
   `classes.define` lets you, or the person you work for, through. It
   looks at other documents and tables in live variables only, has no
   rules, and each of its pointers says `"on_delete": "empty"` or
   `"cascade"`. It is the way to keep a page of questions for a person
   who is no designer: `docs/manual/free-classes.md`. Every version you define is recorded
   with your id, what you are and for whom you act, and
   `Definitions(ctx, "class", name)` lists them for every caller. A class may speak of a system group
   as of any group, and `INGROUP("everyone")` is true for every caller
   that has an id.
   **Say what agents may do.** A caller is a person, an agent or a
   service, and may act for somebody: `USERKIND()` and `ACTINGFOR()`
   say so. Keep a decision for a person with `USERKIND() = "person"`,
   never with `<> "agent"`, which a caller of unknown kind would pass.
   Let an assistant in with `owner = USER() OR owner = ACTINGFOR()`.
   `USER()` is always the one who acts, the assistant and not the
   person it works for.
   **Say where a substitute is accepted.** The engine checks every
   "for" against a substitution before a formula runs (ADR-0053), so
   `ACTINGFOR()` is safe to write. When the client wants a step taken
   by the approver or their substitute, and never by the one who filed
   the document, the line is
   `(approver = USER() OR approver = ACTINGFOR()) AND CREATEDBY() <> USER()`.
   Compare `ACTINGFOR()` only with a value that is never blank:
   `ACTINGFOR()` is blank for a caller who acts for nobody, and a blank
   equals a blank, so `manager = ACTINGFOR()` lets every caller through
   while `manager` is still empty. Write
   `NOT ISBLANK(manager) AND (manager = USER() OR manager = ACTINGFOR())`.
   A step that stays personal names `USER()` alone. A group does not
   pass to a substitute: `INGROUP("managers")` waits for a manager.
   But an agent a person connected acts with that person's groups.
   When the client says a step is the person's alone, whoever stands
   in for them, write `"in_person": true` on the transition, on a state
   by name (`"states": {..., "in_person": {"submitted": true}}`), or on
   the class: there a substitute and the person's own agent are refused,
   whatever the lines say, and the nearest word wins, so a transition
   may say `false` in a state that says `true` (ADR-0124).
   **Say what an agent that talks to outsiders may read.** When people
   who are no users are served by an agent, customers who call or
   suppliers who ask about an invoice, give the agent's own user no
   line of its own. It does what `everyone` may, such as file a
   complaint, and it reads a customer's documents, and acts on them,
   only while it acts for that customer. The customer is an id the
   company keeps, in a variable that is required, and the lines
   compare it with `ACTINGFOR()`:

   ```jsonc
   "access": {
     "read":   "customer = ACTINGFOR() OR INGROUP(\"sales\")",
     "create": "INGROUP(\"sales\")",
     "update": "INGROUP(\"sales\")",
     "delete": "FALSE",
     "transition": {
       "ship":   "INGROUP(\"sales\")",
       "cancel": "customer = ACTINGFOR() OR INGROUP(\"sales\")"
     }
   }
   ```

   Name no agent and no group of agents in the lines. Mark the agent's
   user `outside`, so that it is answered in the labels and the
   descriptions of the class: write them for the customer's ears. Keep
   what must stay unsaid with `rights`. The engine names nobody of the
   company to such an agent, not who made or changed a document
   (ADR-0151, on main, not yet in a release); a variable that holds a
   person of the company, such as a handler, it cannot tell from any
   other text, so give that variable a read right for the company's
   own group. Where the customer may be
   blank, as in a complaint anybody files, add `NOT ISBLANK(customer)`.
   Ask the client who checks that the caller is the customer, and how:
   the engine checks the substitution, not the caller. A database
   administrator records the `Substitution` after that check, `by` the
   agent, `for` the customer's id, with a short `until` and the
   `classes`. `docs/manual/guides/serve-outside-callers.md` has the
   whole app, and `examples/apps/customer-service` its files.
   When the client says an agent does a step, give the agent the state
   as you would give it to a person, by its name or a group in the
   lines, and say what it is asked to do there, in words:
   `"states": {..., "agent": {"coding": {"instruction": "Choose the
   cost centre, write it into cost_centre and take coded. If you cannot
   tell, write why into note and take cannot_code."}}}` (ADR-0143).
   The word names nobody and the engine refuses nothing because of it:
   write the agent's bounds in `rights` and `access.transition`, a
   guard for what must be written before it releases, and ask the
   client for the way back to a person, by a transition a person takes
   and by time (`after`). `docs/manual/guides/a-state-an-agent-works.md`
   has a whole class.
   The class `Substitution` is the engine's; a class of yours may read
   it, and may not take its name (`reserved_name`). Nor is a new class
   or a new table named with `fado_` at its beginning, or a class
   `fado`: in SQL those names are the engine's (`reserved_name`).
9. **Validate.** Write the class to a file and ask the tool:
   `fadodb class check invoice.json`. It ends with 0 when the engine
   would take the class and with 1 when a finding refuses it; `--json`
   prints the findings as one object, `{"diagnostics": [...]}`. Classes
   that name each other go in one call, `fadodb class check
   receipt.json invoice.json`, and `--db FILE` checks against the
   database the class is meant for, writing nothing. Loop: check, mend
   the place the finding names, check again, until it ends with 0 and
   no `no_description` note is left. A `reads_all` note says that a
   `LOOKUP` or a list of the class reads every document of the class it
   looks in: begin its condition with a comparison of a variable for
   equality with a value of this document, and the engine keeps the
   index; or leave it when that class stays small or the question is a
   total over all of it. A `builds_index` note is no fault to mend: it
   says that taking the definition makes an index over a large class,
   so tell the person and let them choose the hour. The
   same check is the command `validate_class` on a server, and
   `ValidateClass` and `ValidateClasses` on the Go API, whose findings
   for several classes start with the position of the definition,
   `/1/variables/total`. Each diagnostic carries a stable code, a JSON
   pointer to the element, an offset inside the formula, a message and
   often a hint. Fix the place it names; do not guess around it. An
   action in a file is checked the same way, with `fadodb action check
   tickets.json --settings settings.json`.
10. **Preview the draft against live data** with `PreviewDraft` before
   defining it: it runs the draft through the commit pipeline over an
   existing document or as a create and writes nothing.
11. **Define.** A redefinition is a new version that touches no document
   (ADR-0039). On a server, from the file that was checked:
   `fadodb exec define_class --from definition=invoice.json`, with the
   key of a designer in `FADODB_KEY`
   ([commands from a terminal](../../../docs/manual/commands-from-a-terminal.md)).
12. **Give the words of each language the people use**, once the class
   is defined: `define_words` with `{"class": "Invoice", "language":
   "pl", "label": "Faktura", "variables": {"net": {"label": "Kwota
   netto"}}, "sections": {...}, "states": {...}, "transitions": {...}}`,
   each thing by its path (a column as `lines.qty`). Never translate a
   name. The words make no new version of the class. After a class
   version that drops a variable, `list_words` notes its words as
   `unused_words`: define the words again without it.

An agent that writes the whole class in one pass and reads the
diagnostics once gets a class that compiles. An agent that follows the
shape gets a class a person can read in two minutes, with the states a
process owner recognises. Both matter: the second is why the class is a
document and not code.

## What goes wrong most often

Each of these costs a round with the engine, or passes and surprises a
person later.

1. **A line of `access` left out lets nobody through.** Write all
   four, `read`, `create`, `update` and `delete`, and a line under
   `transition` for every transition that not everybody who may
   `update` should take.
2. **A guard is about the document; who may is `access`.** Put
   "the amount is above zero" in the `guard` of a transition and "only
   finance approves" under `access.transition`. The engine tells them
   apart in its refusals, `guard_false` and `forbidden`, and so does
   everybody who reads the class.
3. **Give every transition a name.** One that only time takes gets
   `FALSE` under `access.transition`.
4. **`rights` narrows `access` and never widens it.** A caller needs
   `update` to let them through and the right of each variable they
   set. The line of the document's state is asked before the line of
   `*`, and a named variable before `*`. So a variable closed under
   the state `*` is open again in a state that has its own line for
   `*`: name it in that state too.
5. **A list is no value of a formula.** `QUERY` stands only as the
   whole formula of a live variable, or of a triggered variable of
   type `rows`, which keeps the list with the document. `FILTER`,
   `SORT`, `TOP` and `UNIQUE` give a list, and stand only inside a
   function over a list:
   `SUM(FILTER(lines, delivered).price)`, never by themselves. `FIRST`,
   `LAST`, `INDEX`, `JOIN` and `CONTAINS` work over a list of the
   document and over nothing else.
   Several named editors on one document must be a group.
6. **A lookup that finds nothing is blank, and a blank counts as zero**
   in arithmetic. Guard the next step with `NOT ISBLANK(...)`.
7. **A looked-up value stays with the document** until a value the
   lookup reads changes. For a value that must follow its source, make
   it a triggered variable that lists `table:<name>`, or
   `schedule:<when>` to follow the clock, and the engine brings it by
   itself; or `"mode": "live"`, worked out at each read and kept
   nowhere. A refresh brings it at a moment of your own.
8. **A default is for new documents.** A variable added in a new
   version is blank on the documents that exist.
9. **Money is exact.** Declare `money` or `decimal` with a `scale`;
   never compute an amount yourself, write the formula.
10. **Never write a secret into a class or an action.** A request
    reads it with `SECRET("name")`, and the host program supplies it.
11. **A transition with its own line under `access.transition` is not
    asked `update`.** Whoever may take it may set, in the same call,
    every variable that `rights` does not keep from them. When a
    transition goes to somebody who may not edit the document, write
    in `rights` what they may set, or they can change any value while
    they approve.
12. **`required` holds for a simple value only.** On an object, a
    list or `rows` the engine accepts the word and does not enforce
    it. Guard the transition that needs the object with a test of one
    of its fields, such as `NOT ISBLANK(depot.code)`. A formula reads
    the fields of an object one at a time; it cannot test or compare
    the object as a whole.

## Worked examples

- The five pages under [`shapes/`](../shapes/), one for each shape of
  [`shapes`](shapes.md): a decision, children, lines,
  a row a decision writes, a list people keep. Each holds whole
  definitions and a story of named people that a test plays.
- [`examples/first/invoice.json`](../../../examples/first/invoice.json),
  the invoice of the manual's first application: two states with their
  own editors, a guard, and a program that walks it through,
  `go run ./examples/first`.
- [`examples/classes/invoice.json`](../../../examples/classes/invoice.json),
  the Invoice from the README: an approval chain with a `rows` variable,
  a rule and rights per state.
- The guides under [`docs/manual/guides/`](../../../docs/manual/guides/),
  one task each with a class that a test runs: editors per state, a
  field read-only after approval, four eyes, reminders and a deadline,
  acting for somebody. Take the pattern from the guide before writing
  your own.
- The six samples the front page of fadodb.org links to, planned.

## Where the rest is

The reference this page once planned is the manual now: the chapters
under "Read first" above. The formula language is
[`docs/manual/formula-language.md`](../../../docs/manual/formula-language.md),
and the statechart is the chapter on states and transitions under
[`docs/manual/notions/`](../../../docs/manual/notions/). The list of
every function and the list of every code are generated from the
engine. The decision records behind them are listed in
[`skills/reference/README.md`](../../reference/README.md), and the contents of
the whole manual in [`docs/README.md`](../../../docs/README.md).
