# ADR-0131: Making a document and saving one are named transitions

- Status: Accepted (the owner, 2026-12-31: "agreed on all six", of the six choices this record made beyond his rulings, and "yes, build it"). Built with this record, items 1 to 16 but for FadoDB Studio's part of item 16 (see "Built"). Amends ADR-0008 (a transition may leave the place a document is before it is made, and a transition may stay in its state), ADR-0018 (the class format gains the word `start` in `from` and a transition with no `to`; `initial` is needed only by a class that writes no making), ADR-0055 (`create` takes `transition`), ADR-0026 (the events `created` and `set` name the move), ADR-0028 (the rights of a variable gain a row for `start`), ADR-0047 (a move that stays begins no new stay) and ADR-0025 (a preview answers the makings that are open)
- Date: 2026-12-21

## Context

A document changes by named transitions, drawn on the flow of its
class, with two exceptions. Making a document is the command `create`:
it has no name, and the document starts in the one state the class
calls `initial` (ADR-0008: "one initial state"). Saving a document is
the command `set`: it has no name either. A face shows both as one
button, "Save", which is in no flow.

The case is a class tried by the owner on 2026-12-20, `WhitelistCheck`:
one check of a bank account on Poland's list of VAT payers. Its first
state was *Asked*, and its call to the Ministry hung on the creation.
So pressing "Save" on a new check asked the Ministry. The owner, on
reading its flow:

> I open it in people's view. I see a button "Save" but I don't see
> such transition in the class flow. What is it?

### What stands, tried on 2026-12-21 on main

| Thing | Today |
|---|---|
| Making a document | `create`: no name, no choice of the first state. The rules on entering the first state run |
| The screen before the first save | `preview` answers what a new document would be with the values typed, and stores nothing |
| Saving a document | `set`: no name. A class closes it with `"update": "FALSE"` |
| A named move into the same state | it exists and carries values, but it leaves the state and enters it again: the rules on leaving and on entering run, and the time in the state starts anew (the manual, "A move into the same state") |
| A transition with no `from`, or with no `to` | refused: "from is a state or a list of states", "a transition has a target state" |

So "Save" cannot be written as a transition today. A move from a state
into the same state is the nearest, and it is wrong for a save: saving
a check in *Asked* would ask the Ministry a second time, and saving a
draft would start "fourteen days in this state" again.

### The owner's rulings of 2026-12-21

Written as he gave them. They are not proposed here.

1. "The first 'Save' should be named on the flow diagram. This is a
   transition from initial efemeral screen to a materialised state."
2. "From the creation circle there can be several transitions to
   subsequent states"
3. "there can be a recursive transition to creation circle, this
   transition can fire actions without creating document yet. This is
   the 'stateless' app we talked about"
4. Of the sentence "a new document is made by its first Save": "yes,
   this 'save' can be done by different transitions".
5. "yes, Save on an existing document is a named transition too"
6. "yes, a save stays in its state": the actions on entering the state
   do not run again at a save, and the time in the state keeps
   counting.
7. Of a press of a move on the circle: "yes, keep one line of such a
   press": who pressed it, when, which move, and whether its action
   ran; none of the typed values and nothing of the answer.
8. "yes, a class of today keeps both": a class that writes no move of
   its own for making or saving keeps today's two.
9. "named making and the staying save before 1.0". The move on the
   circle of ruling 3 comes after 1.0.

He also asked: "is it possible to rename those moves? At least in the
UI? Can I place those buttons whereever I want?" Both are held to
below (items 5, 10 and 16).

On being asked for this record he said: "ok, let's see how it goes, I
have plenty of doubts". The items below are what his rulings left
open. On 2026-12-31 the six choices among them were put to him. He
asked how a document is made by another one, by itself and on the
clock, which item 6 now answers, and then agreed to all six: "agreed
on all six".

## Decision

### The circle

1. **The place a document is before it is made has a name in the
   class: `start`.** It is the circle a flow chart begins from. A
   transition writes it in `from`. It is no state: no document is ever
   in it, `STATE()` never answers it, and it is not written in the
   list of states.

   A class whose list of states holds a state named `start` keeps it,
   and in that class the word is that state, as before. Such a class
   gets a note when it is checked, and writes no making of its own
   until the state has another name.

### Making a document

2. **A transition whose `from` holds `start` is a making.** Taking it
   makes the document in the state it names with `to`. A class may
   write several, into different states, and one name may leave the
   circle and a state alike.

   The whole of `WhitelistCheck` written so:

   ```json
   {
     "name": "WhitelistCheck",
     "app": "Whitelist",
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

3. **`create` takes `transition`, the name of the making:**

   ```json
   {"class": "WhitelistCheck", "transition": "ask",
    "values": {"nip": "525-000-81-98", "account": "59 1010 1528 0000 1323 9110 0000", "day": "2026-12-21"}}
   ```

   Left out, it is the making named `create` (item 5). A class that
   has none refuses a `create` without a name, with `required`, and
   names its makings in the hint. A name that is no making of the
   class is refused with `unknown_transition`.

4. **What a making asks and does**, in one commit:

   - who may take it: its line under `access.transition`, asked over
     the new document with its defaults and the values given; a making
     with no line of its own asks `access.create`;
   - which values may be given: the row `start` of `rights` (item 7);
   - `required`, as today;
   - its guard, over the document as it would be;
   - then the document is made in the state of `to`. The rules of the
     move run, then the rules `on: create` (item 14), then the rules on
     entering the state, and automatic transitions are looked at, as
     after any transition.

   A refusal at any of them stores nothing.

5. **A class that writes no making has one, named `create`** (ruling
   8): from `start` to its `initial`, with the line `access.create`,
   as today. Its flow draws it. A class that writes its own makings
   may leave `initial` out; one that has `initial` has `create` beside
   its own. A class with states and neither is refused with `missing`.

   A class gives `create` another caption by writing it:
   `{"name": "create", "label": "Add", "from": "start", "to": "draft"}`.
   Another name is another making.

6. **A making is taken by a caller.** It carries no `automatic`,
   `after` or `at`: nothing is there yet for the engine to move.

   A document is still made by itself, and on the clock, by another
   document. The words stand on a transition of the document that
   exists, which may be automatic or timed as before, and an action on
   that move, or on the state it enters, makes the new document by a
   making it names (item 12). The new document is made as the person
   whose move set the first one off, and that person is asked the line
   of the making. A payment so makes its check when it is large, and
   three days after it is planned:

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

7. **`rights` gains the row `start`**: who may give which value at a
   making, read as the row of a state is. A class with no row for
   `start` is asked the row of the state the document is made in, as
   today.

### Saving a document

8. **A transition with no `to` stays** (ruling 6). It stores the
   values given with it, and the document stays in its state: the
   rules on leaving and on entering do not run, the time in the state
   keeps counting, and a timer of the state is not started again. It
   is a commit like any other: a new version, the rules of the move,
   the rules on a value that changed, and then the automatic
   transitions.

9. **A staying move is taken with the command `transition`**, by its
   name, as every transition is, with the values typed. Its line under
   `access.transition` says who may; with none it asks `update`, as
   every transition does. `rights` says which values it may carry.

10. **A class has the staying move `save` in every state** (ruling 8):
    it is the command `set`, asked `access.update` and `rights`, as
    today. A class closes it with `"update": "FALSE"`, and then only
    the staying moves it writes store anything. A class that writes a
    move named `save` has it in the states that move names, with its
    caption, its guard and its actions, and `set` takes that move.

11. **A staying move is taken by a caller.** It carries no
    `automatic`, `after` or `at`. A reminder stays what ADR-0047 made
    it: a move that leaves the state and enters it again.

### Wherever a document is made or saved

12. **Every way in names the move.** A rule's `create` and an inlet's
    `create` take `transition`; left out, they take `create`, and are
    refused when they are defined if the class has none. An import of
    documents makes no move, as today (ADR-0108, item 18).

13. **The history says the move.** The event `created` carries the
    name of the making, and the event `set` the name of the staying
    move, as the event `transition` carries its name. The functions of
    a document's life and the analytics of stays count a making as the
    entry it is, and a staying move as no entry.

14. **A rule `on: create` runs whenever a document is made**, by
    whichever making, after the rules of that move. What belongs to
    one making is written on that move.

15. **A preview answers the makings.** `preview` of a class with no
    document answers, under `makings`, each making of the class with
    whether the caller may take it and whether its guard holds for the
    values given. A face draws its buttons from it. With `transition`
    it answers what that making would do, and stores nothing.

16. **The manual, the guide for agents and the skills follow when it
    is built**, and FadoDB Studio in a record of its own: its chart
    draws the makings on the circle and the staying moves on their
    states, and the page people work on shows the buttons of the
    class's moves, placed by the designer, in place of a Save of its
    own.

### After 1.0

17. **The move on the circle is not built with this record** (ruling
    9). It is written as a transition from `start` with no `to`: it
    runs its actions with the values typed, answers what they gave,
    stores no document, and leaves one line (rulings 3 and 7). Until
    it is built, a class that writes one is refused with
    `not_supported`, so that the form means nothing else meanwhile.

## The choices in it

The nine rulings are the owner's. These six were the writer's, and
each could have gone the other way. The owner agreed to all six on
2026-12-31: "agreed on all six".

1. **The spelling** (items 1 and 8): `start` for the circle, and no
   `to` for a move that stays. `start` is the name of a state in none
   of the classes of the manual, the examples and the two packaged
   apps; `new` is, in ten files. The other way for a staying move is a
   word of its own, such as `"stays": true`.
2. **When a class has the moves of today** (items 5 and 10): `create`
   exactly when it has `initial`, and `save` exactly while
   `access.update` lets the caller. The other way: a class that writes
   any move of a kind loses the default of that kind.
3. **A row `start` in `rights`** (item 7). The other way: the row of
   the state the document is made in, as today. Then a value that may
   be typed at a making may also be carried by every transition that
   leaves that state.
4. **`on: create` runs for every making** (item 14). The other way: it
   runs for the making named `create` alone.
5. **A making and a staying move are never automatic or timed** (items
   6 and 11). The words are never written on a making itself; a move
   of one document may make another document automatically or on the
   clock (item 6).
6. **A way in that names no move takes `create`** (item 12). The other
   way: it takes the first making the class writes.

## Consequences

- The flow of a class shows every way a document is made and every way
  it is changed. No button is without a name.
- A document may be made straight into more than one state, each way
  with its own condition, its own people and its own actions.
- A call to another system hangs on a move a person can see, or on
  the state the move enters, never on a save that has no name.
- A class of today reads and works as it does. Its flow gains two
  moves it always had.
- The class format has one more word, `start`, and one more form, a
  transition with no `to`; `create` has one more member. A database in
  which a class uses either is not opened by an engine before this
  record.
- It gives up "one initial state". A face must ask which makings are
  open before it draws the first screen.
- 1.0 promises the class format, so these forms are in the promise.

## What this record leaves out

- **The move on the circle**, and the line the server keeps of it:
  after 1.0 (item 17).
- **FadoDB Studio's chart and its page for people**: a record of
  Studio's own.
- **A class without states.** It keeps its one making, `create`, and
  writes no other: a making needs a state to make the document in.
- **Deleting a document.** It stays the command `delete` with its line
  `access.delete`. It is a button without a name on a flow too;
  whether it becomes a named move is not decided here.
- **Several documents made by one press**, and a making that makes a
  document of another class.

## Alternatives

- **Draw the two nameless moves in Studio and change nothing in the
  engine.** The chart would show them. A class still could not make a
  document in two ways, name its save or hang an action on it, and an
  agent would read nothing of it.
- **A first state `new` that every document is made in, empty.** The
  moves out of it are ordinary transitions. But an empty document is
  stored before anything is typed, `required` cannot hold at the
  making, and every abandoned screen leaves a document behind. The
  owner's ruling 1 says the first screen is not stored.
- **A save as today's move into the same state.** Tried: it leaves the
  state and enters it again, so the actions on entering run at every
  save.

## Performance

Making and saving are hot paths (ADR-0012). The moves `create` and
`save` compile to what `create` and `set` do today, so a class of
today adds nothing to either. A making or a staying move a class
writes adds the lookup of one name and at most one guard to its
commit, as a transition has today. `make benchgate` on the benchmarks
of a create, a set and a transition before the build is merged, with
allocations and bytes held as they are.

Measured on 2026-12-31, on the class the transition benchmarks use,
2,000 rounds each, before the build and after it, in memory:

| Benchmark | Before | After |
|---|---|---|
| `BenchmarkCreate` (new with the build) | 53 allocations, 5,154 bytes | 53 allocations, 5,154 bytes |
| `BenchmarkSet` (new with the build) | 127 allocations, 7,908 bytes | 127 allocations, 7,908 bytes |
| `BenchmarkTransition` | 129 allocations, 7,830 bytes | 129 allocations, 7,830 bytes |
| `BenchmarkTransitions`, the listing | 65 allocations, 3,448 bytes | 65 allocations, 3,448 bytes |

The options of a call and the result of a commit are made for every
command. Neither is larger: the making a create names stands behind
the pointer the versions of a batch had, and the makings of a preview
are written through the command.

## Built

On 2026-12-31, in one pull request with this record: items 1 to 16,
but for FadoDB Studio's part of item 16, which is a record of
Studio's own. Item 17 is refused with `not_supported`.

- **The class format** (`internal/model`). `start` in `from`, a
  transition with no `to`, `initial` left out by a class that writes a
  making, the row `start` of `rights`, and `transition` on a create of
  an action and of an inlet. The bundle a page reads carries the row
  `start` beside the rows of the states. Tests: the class of this
  record, whole; a class of today, which has both moves without
  writing them; every refusal; a class with a state named `start`; an
  action and an inlet held to a making their class has.
- **The commit** (`internal/store`). A create by a making, a move that
  stays, and `set` as the class's own `save`. Tests: the class of this
  record through its life, with a stand-in for its call; a database
  closed and opened, and the class defined again under its documents;
  the order of the actions of a making; the stay of a move that stays,
  its timer and its life; a payment that makes its check by itself and
  on the clock; the flow, and each of its numbers opened.
- **The commands** (`internal/command`). `create` and `create_many`
  take `transition`; `preview` and `preview_draft` with no id take it
  as the making and answer `makings`; the log of refusals keeps the
  making a refused create named.
- **The manual.** The section "Makings and moves that stay" of the
  chapter on the class, and a guide, "Make a document in two ways, and
  name its save", whose classes and tables a test plays. The skills
  for designing say the two forms.

What the record did not say, and how it is built. Each is the
writer's reading, the owner's to change:

1. **The two moves a class has without writing them leave no name on
   their events**, as before: an event `created` or `set` with no name
   is `create` or `save`. A move the class writes puts its name there.
   So the events of every class of today, and those a database already
   holds, read one way.
2. **`set` takes the class's own `save` when it gives values.** A set
   of nothing, and the preview of one, is the look it was, in any
   state.
3. **`create` and `set` are how the two default moves are taken.** The
   command `transition` takes the moves a class writes; `save` named
   to it in a class that writes none is `unknown_transition`.
4. **A document's `transitions` lists the moves the class writes**, a
   move that stays with no `to`. The default `save` is not listed
   there: the listing is asked before every screen is drawn, and is
   what it was for a class of today. The flow lists both defaults,
   after the class's own transitions: `create` from `start`, and
   `save` for every state that is not final, unless the class closes
   it with `"update": "FALSE"`.
5. **In the flow a making counts the documents it made, and a move
   that stays counts none**: it moves no document. A document that an
   import brought counts along `create`, since the copy keeps an
   import as a creation.
6. **At a making the rights are asked before the line**, as a create
   asked them before the create rule.
7. **A class that writes `create` and names `initial` leads the one to
   the other**, or is refused with `not_allowed`.
8. **A move that stays leaves no terminal state**: a document there
   takes no values (ADR-0039).
9. **A preview of a class that has no `create`, with no making
   named**, answers the document in no state, and the makings.
10. **A class whose every making has a line of its own is not told
    that it leaves the create rule out.**
11. **The note for a state named `start` has the code
    `reserved_name`**, so that no code is new.
12. **A class cannot be defined again without a making that an action
    of another class names**: a redefinition may not break a rule of
    another class (ADR-0044). The two are changed in one call, or the
    action first.

Not built, and told: what a guard of a making saw is not worked out
again by `lineage`; an import from a sandbox asks the create rule for
a new document of a class that has no `create`, as before.
