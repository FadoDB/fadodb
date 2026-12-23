# ADR-0129: An action belongs to an app

- Status: Withdrawn by the owner on 2026-12-22 ("I think actions should be system-wide not application specific"); it was Proposed and never accepted, and nothing of it was built. An action stays as it is: its name is the database's, a class of any app may use it, and it names no app. The record is kept for what writing it found (see "Withdrawn")
- Date: 2026-12-21

## Withdrawn

In a talk about this record on 2026-12-22 the owner wrote: "I think
actions should be system-wide not application specific." That is
against its first item, an action names its app, and the other items
rest on that one. Asked whether the record should be marked as
withdrawn, he answered: "Yes, mark ADR-0129 as Withdrawn in pull
request #389."

What he said in its place, the same day, of a connector:

- "administrator installs a connector"
- "some actions are provided with the system as core"
- "some actions can be installed"
- "a connector can be an action, a formula, a table, an class or an
  app, or any of those in conjunction", where the formula is a
  function a formula calls ("Yes, I meant a function.").

No record says that yet, and this one does not. Of the parts he
names, a function that a database adds is the one the engine does not
have.

What stays true of this record:

- **The Context.** What the engine did with the first two connectors
  was tried, and stands: the export of an app takes the actions its
  classes use and no other, an import takes every action a package
  holds, and the export of a second app carries a copy of an action
  the first one holds too.
- **What it leaves out**, with the import on the machine of an action
  that sends a request, which is refused there and taken through a
  server.

What no longer holds:

- **Every item of the Decision.** None was accepted and none is
  built.
- **The owner's three rulings of 2026-12-21**, quoted under "What is
  proposed, and the three choices in it". They were his answers to
  the choices of this record. With the record withdrawn they decide
  nothing. They are kept as his words of that day.

## Context

An app is a name for the things that belong together (ADR-0077). A
class says which app it belongs to, and so does a table (ADR-0079).
An action does not. ADR-0077 left out "the tables, schemas, actions
and inlets that belong to it"; ADR-0079 gave the table its app and
left out "schemas, actions and inlets of an app". The manual says it
as it stands: "An app has no groups, schemas or actions of its own: a
class and a table name their app, nothing else does today."

Where the engine needs to know whose an action is, it works it out
from the rules that call it.

- **The export** of an app takes "the action definitions their rules
  name" (ADR-0108, item 3): the actions a rule of a class of the app
  calls.
- **The import** gives an action a new version when only classes of
  the app call it, and makes a numbered copy when a class of another
  app calls it too (the manual, "An app from one database to
  another").
- **A sandbox** leaves out "an action no rule of an app calls", and
  names each one it leaves out.

That is right for an app that calls its own actions. It is not enough
for a connector, an app whose purpose is its actions.

The case is the first two connectors, written as packages on
2026-12-20, both definitions alone.

- **Whitelist**, Poland's list of VAT payers: the class
  `WhitelistCheck`, whose rule calls the action `whitelist.check`, and
  the action `whitelist.search`, which looks a company up and which no
  class calls.
- **NBP**, the exchange rates of Narodowy Bank Polski: the actions
  `nbp.rates` and `nbp.rate`, and no class. A class of another app
  calls them: Acme's `Expense` asks `nbp.rate` for the rate of the day
  before an expense in euro.

What the engine did with them, on main at ad07553:

| Asked | Came out |
|---|---|
| the export of Whitelist | the app, the class, the group and `whitelist.check`. Not `whitelist.search` |
| the export of NBP | the app alone |
| the import of each package, with the missing actions added to it by hand | all of it. An import takes every action a package holds, called or not |
| the export of a second app, whose class calls `whitelist.check` too | that app, its class, and a copy of `whitelist.check` |

So a connector goes into a server by import and cannot come out of it
again by export. And when Dan exports Expenses, its package carries a
copy of `nbp.rate`, because a rule of `Expense` calls it. Two packages
then hold the same action, and which of them gives it its next version
is again worked out from who calls it.

The owner was asked on 2026-12-21: "shall an action say which app it
belongs to, as a class and a table do, so that an app's export takes
it with it?" His answer: "yes, write the record in Proposed". That is
his word to write this record. Every item below is proposed, and his
to strike or to change.

## Decision

1. **An action says which app it belongs to, in its own definition**,
   as a class does (ADR-0077, item 2) and a table does (ADR-0079,
   item 1):

   ```json
   {
     "name": "nbp.rate",
     "app": "NBP",
     "label": "NBP: the average rate of one currency",
     "description": "Reads from table A of Narodowy Bank Polski the average rate of one currency in zloty, for each working day from one day to another, at most 367 days. Given one day, it answers that day alone. Days without a table, weekends and holidays, have no line; when no day asked for has a table the service answers 404, and the action ends with the code refused. The service asks for no key. The operator lists the host api.nbp.pl for the connection nbp.",
     "params": {
       "currency": {"type": "text", "required": true, "description": "The currency by its three letters, such as EUR."},
       "from": {"type": "date", "required": true, "description": "The first day asked for."},
       "to": {"type": "date", "description": "The last day asked for; the first day when left out."}
     },
     "returns": {
       "rates": {"type": "rows", "schema": {"day": "date", "table": "text", "mid": "decimal(8)"}, "description": "One line for each day that has a table, oldest first: the day, the table's number at NBP, and the average rate, the zloty for one unit."}
     },
     "connection": {"name": "nbp", "secrets": []},
     "request": {
       "method": "GET",
       "url": "\"https://api.nbp.pl/api/exchangerates/rates/A/\" & URLENCODE(UPPER(currency)) & \"/\" & TEXT(from) & \"/\" & TEXT(IF(ISBLANK(to), from, to)) & \"/?format=json\""
     },
     "result": {
       "rates": {"each": "rates", "as": "r", "row": {
         "day": "DATEVALUE(JSONVALUE(r, \"effectiveDate\"))",
         "table": "JSONVALUE(r, \"no\")",
         "mid": "DECIMALVALUE(JSONVALUE(r, \"mid\"), 8)"}}
     }
   }
   ```

   `get_action` answers it as it was defined, `app` with the rest.

2. **The app is there first.** An action that names an app the
   database does not have is refused with the finding `unknown_app` at
   `/app`, with the hint to define the app or to leave `app` out.
   `validate_action` and `fadodb action check --db` report the same.

3. **An action belongs to one app, or to none.** An action without
   `app` is what every action was until now. The engine's own actions
   and the functions a host program registers have no definition a
   designer writes, and belong to none.

4. **An action moves to another app by its next version.** The rules
   that call it are not touched, and neither is a call that waits in
   the queue: both name the action, and its name does not change.

5. **`list_actions` takes `app`**, as `list_classes` and `list_tables`
   do: the declared actions of one app, in the order they were defined;
   an empty list for an app that has none; without `app`, every action
   as before. Each entry says its `app` when it has one. A name that
   is no app is refused with `unknown_app`, 404 over HTTP. In Go:
   `DB.ActionsOf`.

6. **Names stay the database's** (ADR-0077, item 7). An action is
   `nbp.rate` in every rule, whichever app it belongs to; a rule of a
   class of one app calls an action of another, as it calls one of
   none. **An app decides nothing** (ADR-0077, item 9): who may define
   an action, who may try one and what a rule's call may do stay as
   they are.

7. **A package holds the app's actions.** In place of "the action
   definitions its rules name" (ADR-0108, item 3):

   | An action | In the package of the app |
   |---|---|
   | that names the app | it is there, whether a rule calls it or not |
   | of no app, that a rule of a class of the app calls | it is there, as today |
   | of another app, that a rule of a class of the app calls | it is left out, and the package names it as needed, `{"kind": "action", "name": "nbp.rate"}`, as it names a class or a table of another app (ADR-0108, item 6) |

   In the case, the package of NBP holds `nbp.rates` and `nbp.rate`,
   and the package of Whitelist holds `whitelist.search` beside
   `whitelist.check`. The package of Expenses holds no copy of
   `nbp.rate`: it says that it needs it, and an import into a database
   that lacks the action is refused with that name.

8. **An import knows whose an action is** (ADR-0108, items 12 to 14,
   said of an action):

   | What the database has under the action's name | What the import does |
   |---|---|
   | nothing | defines it, as its version 1 |
   | the same definition | nothing |
   | an action of the same app | gives it a new version |
   | an action of another app | makes a numbered copy, `nbp.rate_2`, and the package's rules that call it follow |
   | an action of no app | as today: a new version when no class outside the app calls it, which gives it its app as well; a numbered copy when one does |

   An action of no app that a package holds is treated as today.

9. **A sandbox carries an app's actions by their own word** (ADR-0110).
   An action that names an app comes with the app, called or not. An
   action that names no app and that no rule of an app calls is still
   left out, and named.

10. **The manual and the skills follow when it is built**: the
    chapters on apps and on actions, the marks in `skills/`, and the
    design guide's "Look before you build", so that an agent puts an
    action into the app it belongs to.

## What is proposed, and the three choices in it

Every item is proposed. Three of them hold a choice that could go the
other way. The owner ruled all three on 2026-12-21, each as it is
written here. He did not accept the record, and on 2026-12-22 he
withdrew it (see "Withdrawn").

1. **An action with no app stays allowed** (item 3). The other way:
   every defined action names an app, and a database made before this
   record is repaired before it opens. ADR-0077 let a class be of no
   app for the same reason.
   **Ruled by the owner on 2026-12-21: "yes, an action may belong to no
   app".**
2. **An action of another app is left out of a package and named as
   needed** (item 7). The other way: the package carries a copy, as it
   does today. Left out, an app says which connector it needs, and one
   package alone gives the action its next version.
   **Ruled by the owner on 2026-12-21: "yes, the package names what it
   needs".**
3. **An import gives an action of no app to the package's app when
   nobody else calls it** (item 8). The other way: always a numbered
   copy. With the copy, a server that defined `nbp.rate` by hand and
   then installs the connector holds `nbp.rate` and `nbp.rate_2`.
   **Ruled by the owner on 2026-12-21.** Asked whether (a) the import
   takes over an action of no app when no class of another app calls
   it, or (b) it always makes a copy, his words were: "Answer a)".

## Consequences

- A connector comes out of the server it was built on, whole, by the
  export every app has. The test of a connector's package can export
  it back and compare, as the test of an app's package does.
- An app says which connector it needs, and the import says so before
  it writes anything.
- A face can list an app's actions beside its classes and its tables.
  A list of connectors by connection, as FadoDB Studio draws it, is
  not changed: an action still names its connection.
- An app may hold actions and no class, as NBP does. Nothing new is
  needed for it: an app is a name.
- The action definition has one more word, and `list_actions` one more
  member. The storage schema is unchanged: the app is in the
  definition the database keeps.
- A database in which an action names an app is not opened by an
  engine before this record: that engine does not know the word, and
  refuses the stored definition. ADR-0079 says the same of a table.
- Working out whose an action is from its callers stays, for an action
  of no app alone.

## What this record leaves out

- **Inlets.** An inlet names the one class it makes, sets or moves, so
  its app may be read from that class, or it may say its app as an
  action does here. Inlets in a package are a later step of ADR-0108
  and are not built. The choice belongs with that step.
- **Schemas** of an app, which ADR-0077 and ADR-0079 left out too.
- **The hosts a connection calls.** A package names a connection; the
  hosts are the operator's, in the server's settings, and never
  travel. An import names a connection the settings lack. It cannot
  say which hosts to list for it: today they are written in the
  action's description.
- **An import on the machine of an action that sends a request.**
  `fadodb app import` and `fadodb sandbox new` open the database with
  no settings, so they refuse a package that holds such an action with
  "this process sends no requests"; through a server the same package
  is taken. Tried on 2026-12-21, on main at ad07553. A change of its
  own.
- **Removing an action**, and an app's own groups.

## Alternatives

- **The one who exports names the extra actions**, with a word of the
  export. The action still has no home. A sandbox and a face cannot
  know whose it is, and the next export forgets it.
- **The connection is the home**: a package of everything that names
  one connection. That is a second kind of package beside the app's,
  and an action that names no connection has no home in it.
- **Packages completed by hand**, as the first two were. The import
  takes them; nothing exports them again.

## Performance

No hot path is touched. Whether an action's app is there is asked
once, when the action is defined. `list_actions` with `app` walks the
actions once, and an export walks them once more. A rule's call of an
action does not read `app`.
