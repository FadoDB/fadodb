# ADR-0142: Free classes: people make classes in an app, and such a class shows nobody more than they may read

- Status: Accepted (the owner, 2026-12-30: "accept ADR-0142 and build it"). Built the same day (see "Built"). Amends ADR-0051 (a person the app lets through defines a free class without being a designer, and changes and removes the one they made), ADR-0077 (the app gains `classes`), ADR-0018 (the class format gains `free`), ADR-0046 (in a free class a formula reads other documents and tables in a live variable only), ADR-0055 (`list_classes` takes `free`; `get_class` answers `free` and `maker`) and ADR-0108 (an exported app carries `classes` and `free`). It follows ADR-0112 (free tables), which is Proposed
- Date: 2026-12-30

## Context

On 2026-12-30 the owner asked: "Maybe we should introduce a change to
the engine and create a new right to create a class, a citizen class?
Maybe it should be somehow limited to classes created by an Agent on
users behalf? Of course it should be safe, user should not be able to
see more than it is allowed just by creating a class that reports some
instances or tables."

What it is for. A person asks an agent a question that nobody designed
a page for. The answer should stay: a page of questions the person
opens again tomorrow, and may share. A page of questions is a class
with live variables. Today only a designer defines a class.

Why only a designer. ADR-0051 says it plainly: "A formula reads every
document (ADR-0046, item 2), so whoever may define a class, or preview
a draft of one, can read any document through it." For the same reason
a designer sees no document (ADR-0052): who may rewrite the rules is
kept apart from who may see what the rules protect. A person who makes
a class of their own does see documents. So the class they make must
be unable to read past them.

The engine already reads in two ways:

| | A kept value | A live value |
|---|---|---|
| Written as | a computed or a triggered variable, a default, a guard, a line of `access`, a value an action sets | a variable with `"mode": "live"` |
| It reads other documents and tables | with the engine's eyes, past every rule of who may | for whoever reads it, each time it is read |
| Who sees what it read | whoever may see the document | that reader alone, and only what they may read |

Tried on 2026-12-30, on engine 3c0395b. The class `Pay`: everybody
reads the document, the group `accounting` alone reads `salary`; three
documents, of 5,000, 12,000 and 20,000. The ledger lines of a class
`Posting`: `accounting` alone reads them. A class `Peek` held each
question twice, live and triggered. Bob is in `purchasing`, Ewa in
`accounting`. Bob made the document of `Peek`.

| The question | Live, asked by Bob | Live, asked by Ewa | Triggered, then read by Bob |
|---|---|---|---|
| `LOOKUP(Posting, SUM(amount), side = "debit")` | blank | 2,106.72 PLN | 2,106.72 PLN |
| `LOOKUP(Pay, SUM(salary), salary > 0)` | blank | 37,000 | 37,000 |
| `LOOKUP(Pay, COUNT(id), salary > 10000)` | blank | 2 | 2 |
| `LOOKUP(Pay, MAX(salary), who <> "")` | blank | 20,000 | not tried |
| `QUERY(Pay, {who}, salary > 10000)` | refused, `forbidden`: "bob may read salary in no state" | Marta, Adam | not tried |
| `QUERY(Pay, {who}, who <> "", {salary})` | refused, `forbidden`, the same words | Piotr, Marta, Adam | not tried |
| a plain list of `Pay`, with the reader's own `"order": ["-salary"]` | refused, `forbidden`, the same words | Adam, Marta, Piotr | not tried |

Asked live, Bob got nothing he may not read, also by a condition, by a
sort and by the largest value. Triggered, the same formulas gave him
the ledger and the salaries. So a class held to live reading is safe
whoever wrote it.

ADR-0112 opens tables to people in the same way: the app says who may
make one, the table says `"free": true`, its maker and the designers
change and remove it, and "an agent working for Ann does all the same,
with Ann's groups and nothing more". This record follows it wherever a
class and a table are alike, and says where they are not.

The case. The app **Finance**. Ann is in the group `controlling`, Bob
in `purchasing`, Ewa in `accounting`, and Dan is a designer. The ledger
lines, `Posting`, are read by `accounting` and `controlling`. `Pay` is
as above.

| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | an agent working for Ann | defines the free class `ServicesByMonth` in Finance | allowed: Finance lets `controlling` define; the maker is Ann |
| 2 | the same agent | makes its document for the company `acme` | allowed |
| 3 | Ann | reads `by_month` | the months, added up from the ledger lines she may read |
| 4 | Ann | defines the next version, which everybody may read | allowed: she is the maker |
| 5 | Bob | reads `by_month` on Ann's document | no rows: he may read no ledger line |
| 6 | Ewa | reads it | the months, from the lines she may read |
| 7 | Ann | defines a free class with a triggered variable that adds up `salary` of `Pay` | refused, `not_allowed`, at the formula |
| 8 | Ann | defines it with the same question live, and reads it | defined; the answer is blank: she may read `salary` in no state |
| 9 | Ann | asks it for who is paid over 10,000 | refused, `forbidden`: "ann may read salary in no state" |
| 10 | Ann | defines a free class with an action on a move, in the block `rules` | refused, `not_allowed` at `/rules` |
| 11 | Bob | defines a free class in Finance | refused, `forbidden` at `/classes/define` |
| 12 | Bob | defines the next version of Ann's class | refused, `forbidden` at `/system/designers`; the hint names Ann |
| 13 | Dan | defines its next version without `free` | allowed: it is a designer's class of Finance from then on |

## Decision

1. **The app says who may make a free class**, in a block `classes` of
   its definition. A designer sets it with `define_app`, as today:

   ```json
   {
     "name": "Finance",
     "label": "Finance",
     "description": "The ledger, what is owed and what is paid.",
     "classes": {
       "define": ["controlling"]
     }
   }
   ```

   | Word | Who it lets through |
   |---|---|
   | `define` | who may make a free class in the app |

   It is a list of groups, or a formula over the caller and the clock,
   the two forms ADR-0112 gives the lines of `tables`: one that reads
   a column, a table or a document is refused, `bad_formula`. **The
   engine has no rule of its own about agents** ("each app decides").
   Whoever the line lets through makes a free class, by hand or
   through an agent that works for them. A line may ask what the
   caller is: `"define": "INGROUP(\"controlling\") AND USERKIND() =
   \"agent\""` keeps the making for agents in that app. The word left out lets nobody through, and an app without
   `classes` has no free classes. The block stands beside `tables` of
   ADR-0112 and says nothing about a designer's class.

2. **A free class says `"free": true` and names its app.** One without
   an app is refused, `missing` at `/app`, and one in the app `System`
   is refused, `not_allowed` at `/app`. Ann's class, as the engine
   keeps it. Her agent wrote it:

   ```json
   {
     "name": "ServicesByMonth",
     "app": "Finance",
     "free": true,
     "label": "Outside services by month",
     "description": "What outside services cost one company, month by month. Ann asked her agent for it on 30 December 2026.",
     "title": "\"Outside services of \" & entity",
     "variables": {
       "owner":    {"type": "text", "default": "IF(ACTINGFOR() <> \"\", ACTINGFOR(), USER())", "index": true, "label": "Whose it is",
                    "description": "The person the page was made for: whoever made it, or the person an agent made it for."},
       "entity":   {"type": "text", "required": true, "label": "Company",
                    "description": "The company whose ledger is read, typed by whoever makes the page."},
       "account":  {"type": "text", "default": "\"403\"", "label": "Account",
                    "description": "The account of outside services, typed by whoever makes the page."},
       "by_month": {"mode": "live", "label": "By month",
                    "description": "The posted debits on the account, added up for each month.",
                    "formula": "QUERY(Posting, {period, SUM(amount)}, state = \"posted\" AND entity = THIS.entity AND account = THIS.account AND side = \"debit\", {period})"},
       "total":    {"mode": "live", "label": "In all",
                    "description": "The posted debits on the account, added up.",
                    "formula": "LOOKUP(Posting, SUM(amount), state = \"posted\" AND entity = THIS.entity AND account = THIS.account AND side = \"debit\")"}
     },
     "states": {"initial": "kept", "list": ["kept"], "descriptions": {"kept": "The page stands."}},
     "access": {
       "read":   "owner = USER() OR owner = ACTINGFOR()",
       "create": "INGROUP(\"controlling\")",
       "update": "owner = USER() OR owner = ACTINGFOR()",
       "delete": "owner = USER() OR owner = ACTINGFOR()"
     }
   }
   ```

   `entity` and `account` are typed by a person. `by_month` and
   `total` are live: each is worked out for whoever reads it, when
   they read it, and kept nowhere. `owner` is Ann, also when her agent
   made the document: its default takes the person an agent acts for.
   The lines let the owner through, and whoever acts for her.

3. **A free class asks. It keeps nothing it asked, and it does not
   act.** `LOOKUP` and `QUERY` stand in a live variable and nowhere
   else, whatever they read: a table, another class, or the class
   itself.

   | Place | A lookup or a list, in a designer's class | In a free class |
   |---|---|---|
   | a live variable | yes, for the reader | yes, for the reader |
   | a computed variable, a default | yes | no, `not_allowed` |
   | a triggered variable, a list that is kept | yes | no, `not_allowed` |
   | the guard of a transition with a name | yes, of the documents that name this one | no, `not_allowed` |
   | `create`, `update`, `delete` and the line of a transition under `access`; a right to write | yes | no, `not_allowed` |
   | an action of the block `rules` | yes | a free class has no block `rules` |

   And beside the lookups:

   | In a free class | Is |
   |---|---|
   | `rules` | refused, `not_allowed` at `/rules`: no `set` by itself, no `create`, no `transition` of another document, no row written, no call to another system, nobody told |
   | the trigger `table:<name>` | refused, `not_allowed`: nothing kept follows a table |
   | a pointer that holds what it names: `on_delete` left out, or `block` | refused, `not_allowed`; the hint says `empty` or `cascade`. A person's page does not stop a document from being deleted |
   | `design_of` | refused, `not_allowed`: what is part of an app's design is a designer's to say |
   | everything else a class may say | as in any class: inputs of every type, `required`, `default`, `values`, `min`, `max`, `choices`, computed and triggered variables over the document, the caller and the clock, `title`, `sections`, `states`, `transitions` with their guards, `after`, `at` and `automatic`, `access`, `rights`, `deleting`, `in_person`, and what the class says to people. A free class may have no states: it then keeps no document, and is asked on values given with the call (ADR-0135, items 7 to 9) |

   Each refusal is made when the class is defined, names the place,
   and says that the class is free. `validate_class` answers the same
   findings and stores nothing.

4. **A live variable of a free class is answered for its reader, as in
   every class.** This is what the engine does today (ADR-0046,
   ADR-0105). From this record on it is a promise, kept by a suite of
   its own:

   - a list and a lookup of a class see the documents its read rule
     gives the reader, and no other;
   - in a lookup, a value the reader may read in no state is blank:
     added up, compared in the condition, or asked for as the largest,
     the lookup answers blank;
   - in a list, a column the reader may not read is left out, and a
     condition, a sort or a total that names such a value is refused,
     `forbidden`, naming the value;
   - a value the reader may read in some states counts, and meets a
     condition, only in the documents where they may read it;
   - a table is read when its `read` line lets the reader through, and
     is refused, `forbidden`, otherwise;
   - a total counts and adds up what the reader may read;
   - `lineage` names the parts of a figure its reader may read, and no
     other.

   The suite defines a free class written to see past each of these,
   and plays it as three readers: one who may read the class asked
   and not the value, one who may read neither, and one who may read
   both. It holds a class without states to the same.

5. **Whoever the app's `define` lets through defines a free class**,
   with `define_class` or `define_classes`, without being a designer.
   A class without `free` still needs the system group `designers`,
   and refuses anybody else with `forbidden` at `/system/designers`,
   as today. A caller the line does not let through is refused,
   `forbidden` at `/classes/define`. **The maker** is the one who
   defined the first version, or the person an agent acted for when
   it made the class. `get_class` answers the maker's id under
   `maker`. Every version says who defined it, what kind of caller
   they were and for whom they acted, as every version does
   (ADR-0051, item 5). A name a class or a table has already is
   refused, `duplicate` at `/name`, unless it is a free class the
   caller may change by item 6, or the caller is a designer: then the
   definition is the class's next version, as today. A free class
   names any schema that is defined. Defining a schema stays a
   designer's work.

6. **The maker and the designers change a free class, and remove
   it.** The maker defines its next version, moves its documents to
   that version with `migrate`, defines its words in another language
   and removes it with `remove_class`, while the app's `define` still
   lets them through. Anybody else is refused, `forbidden` at
   `/system/designers`, and the hint names the maker. Every rule of
   changing and removing a class still holds (ADR-0039, ADR-0133).

7. **The class says who may read, make, change and delete its
   documents** ("the class says it itself"), with its own `access`
   and `rights`, as every class does. Here a free class is not like a
   free table. A table has two
   lines for the whole table, so ADR-0112 lets the app decide for its
   free tables. A class already says who may, document by document
   and state by state, and those lines read only the document and the
   caller (item 3). A line left out lets nobody through, as in every
   class. So Ann keeps a page to herself with the lines of the
   example, which name its owner, and opens it to others by its next
   version, as in step 4.

8. **A designer makes a free class a designer's class by its next
   version**, without `free`, and back again. The documents and their
   history stay. From that version on it may hold what any class
   holds. This is how a page that one person made becomes part of an
   app for everybody: a designer takes it, as in step 13.

9. **To every other class a free class is an ordinary class.** A
   designer's class may read its documents, point at them, and make
   or move them by an action, which runs as the person whose commit
   queued it. A free class is noted as a reader of what its live
   variables read. So a table or a class is not removed, and a column
   or a variable it names is not changed, while it reads them
   (ADR-0133, ADR-0084). The refusal names the free class, and a
   designer changes or removes the free class first, by item 6. A
   content administrator passes its lines with a reason, as for every
   class.

10. **`list_classes` takes `free`.** With `"free": true` it answers
    the free classes, of the app it names or of every app. With
    `"free": false` it answers the designers'. Left out, it answers as
    today. `get_class` answers `free` and `maker`.

11. **An app exported with its free classes carries `classes` and
    `free`** (ADR-0108). On the other database the maker is the person
    who imports it, because users never travel.

## Details settled while building

- **The maker is read from the log of definitions**: whoever defined
  the first version a class has had since a class of its name was last
  removed, or the person they acted for. Nothing new is stored, and a
  class made again under a name is its new maker's. A free class
  defined before the log was kept has no maker, and only a designer
  changes it.
- **A caller who is no designer is refused before the class is
  compiled**: for a class that does not say `free`, for one that is
  not theirs, and for an app whose line does not let them through. So
  a finding tells such a caller nothing of a class that is not theirs.
  What a free class may not hold is a finding, with its place, as for
  a designer.
- **A designer who defines a free class is held to item 3 too**, and
  is its maker when they define its first version.
- **A caller who is no designer is refused the app `System` by its
  line**, `forbidden` at `/classes/define`: that app has none. The
  refusal of item 2, `not_allowed` at `/app`, is a designer's.
- **A free class under the name of a designer's class**, or of a
  table, is refused a caller who is no designer with `duplicate` at
  `/name`.
- **A call that names nobody defines nothing**, also in an app whose
  line says `TRUE`. Neither does a caller who talks to people outside
  the company (ADR-0127), whatever group it is in.
- **The line of an app is asked when a free class is defined, changed,
  migrated or removed**, with the caller's groups of that moment. A
  designer who takes `classes` away from an app stops its makers at
  once; the refusal is `forbidden` at `/classes/define`.
- **In `define_classes` the path of a refusal about one definition**,
  its app's line or its name, starts with the position of that
  definition, as the path of a finding does. A refusal that names the
  system group is about the caller: it names the group alone, as
  before.
- **A change of `free` alone is a change of behaviour**, and makes a
  version.
- **A package of an app names the groups of the app's line** among the
  groups the other database is to have (ADR-0108).
- **`preview_remove` is the maker's as `remove_class` is.**
- **A stored definition is taken as written**: a database opens with
  whatever a free class holds, as with every class (item 3 is asked
  when a class is defined).
- **The questions of a free class are noted as those of any class**: a
  question no index serves gets the note `reads_all`, and is defined.
- **An older engine does not open a database whose app says
  `classes`.** Tried with the engine of 2026-12-29: it stops with "the
  stored app Finance cannot be read: unknown field classes". The
  schema of the storage is unchanged; it is the stored definition the
  older engine refuses, as it refuses any word it does not know. So a
  server that has given an app the line does not go back to an older
  engine.

## Built

Built on 2026-12-30, all eleven items.

- `internal/model`: `classes.define` of an app, `free` of a class, and
  what a free class may hold (`free.go`).
- `internal/store`: who may define, change, migrate and remove a free
  class and define its words; the maker; the list of the free classes
  (`free.go`).
- `internal/command`: `list_classes` takes `free`, and `get_class`
  answers `maker`.
- The suite of item 4, `internal/store/free_wall_test.go`: seventeen
  questions of a free class, each asked by three readers; the reader's
  own condition and order; the lineage of a figure; a class without
  states; and the same questions kept in a designer's class, which
  answer with the engine's eyes.
- The manual has a chapter, `docs/manual/free-classes.md`, and a test
  plays its story and every table of it.

Not built, as the record says: a free class that acts, a bound on a
heavy question, and `preview_draft` for a caller who is no designer.

One thing seen while building, and left as it is: `lineage` of a
lookup whose value is blank for its reader says the value 0, where
`live` says blank. It names no part the reader may not read.

## What is proposed, and the choices in it

The idea is the owner's, and so is its condition: nobody sees more
than they may by making a class. He accepted the record as it stands
on 2026-12-30. Two rulings in it are his own words of that day:

- Asked whether a free class says itself who may read it, or the app
  decides as it does for a free table: "the class says it itself"
  (item 7).
- Asked whether the engine keeps free classes for agents, or each app
  says who may make one: "each app decides" (item 1). An agent does
  what its person asks, so "an agent wrote it" protects nothing. What
  protects is what the class may hold, and that is checked for every
  caller.

These were the writer's, each with the way it could have gone. None
was struck.

1. **The word `free`** (item 2), the word of ADR-0112. The owner's
   first word was "citizen class".
2. **No actions at all**: no block `rules` (item 3). The other way:
   actions that touch only their own document.
3. **States, transitions and guards stay** (item 3). The other way: a
   free class has one state and no move.
4. **A pointer of a free class never holds what it names** (item 3).
   The other way: it holds, as any pointer does.
5. **A free class stops a removal as any reader does** (item 9). The
   other way: it never stops one, and its question is refused
   afterwards, naming what is gone.
6. **`design_of` is refused** (item 3).
7. **The maker may `migrate` and define words** (item 6). The other
   way: both stay with designers.
8. **The maker only while `define` lets them through** (item 6), as
   in ADR-0112.
9. **A designer turns a free class into a designer's class and back**
   (item 8), as in ADR-0112.
10. **Nothing bounds a heavy question yet.** See Performance.

## Later

- A free class that acts: actions, and what it keeps read as its
  maker. Not decided here.
- `preview_draft` of a free definition by whoever `define` lets
  through.
- Free schemas.
- A bound on what one question may cost.

## Consequences

- People make pages of questions, and small classes of their own, in
  an app without a designer. An agent does it for them with their
  groups and nothing more. A designer says once for each app who may.
- For the first time somebody who sees documents may define. Item 3
  is what stands between them and the rest: one place let through by
  mistake is a leak. The suite of item 4 tries to see past it on every
  push, and the check belongs in the security review.
- It does not matter who reads a free class's page. Each reader gets
  their own figures, or nothing. Two readers of one page may be
  answered two numbers, as with every live variable.
- The definition of a free class is open to every caller, as every
  definition is. Bob can read what Ann's page asks, and never what it
  answers her.
- A free class is a reader, so it can stand in the way of a designer
  who removes a table or changes a column. The refusal names it, and
  the designer may change or remove it.
- Classes and tables share one set of names. A free class takes a
  name that a designer may want later.
- A designer who takes `classes` away from an app stops new free
  classes there and stops their makers from changing them. The classes
  and their documents stay as they are, under their own `access`.
- ADR-0112, when it is built, finds the line of the app, the maker
  and the listing here, and adds its own to them.

## Performance

No hot path changes. The check of item 3 is made when a class is
defined. The line `define` reads the caller and the clock, and is
asked once for a definition.

A free class brings no new kind of question, but it lets more people
write one. Today the engine notes, when a class is defined, a question
that no index serves. A person can write a total over a whole class.
What such a question costs on a large class was not measured, and
nothing bounds it: a free class is noted where a designer's class is,
and refused no more. Nothing is promised here.
