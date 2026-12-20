# ADR-0128: A pointer's choices

- Status: Accepted (the owner, 2026-12-20: "accept ADR-0128"); built
  on 2026-12-20 (#387, and FadoDB Studio's people's page beside it)
- Date: 2026-12-20

## Context

A `ref` variable points at a document of the class it names
(ADR-0076, ADR-0116). The engine checks a pointer when it is set: the
document must be there and the caller must be able to read it
(ADR-0076, item 11). Any document of the class that passes that check
may be chosen.

A page that sets a pointer offers a choice. FadoDB Studio's people's
page draws a `ref` as a search box with a list under it. The list holds
every document of the class the person may read, up to 200, narrowed
only by the words they type. Nothing in a class can say "only these".

- **`values`** makes a text variable take one of a fixed list
  (ADR-0023). The list is written in the class, the same for every
  document. It cannot follow the document's other values.
- **A guard** can refuse a transition when the pointer is wrong. It
  refuses only that one move, after the wrong choice was offered, saved
  and taken. A guard is also not a check of the value: the same pointer
  set with `set` is kept.
- **A live list** (ADR-0076, a live variable whose formula is a
  `QUERY`) already says which documents of another class belong to
  this document, for its reader, with the values of this document in
  its condition (`THIS.name`). It is read with the command `live`.

On 2026-12-20 the owner worked a reservation of a piece that no
factory could take ("no room"). Production planning picks a factory's
week for it by hand. He asked first for the week to be picked, not
typed: "I don't want to type by hand, I want to pick from dropdown."
The pointer to the week was then a dropdown of every factory's weeks.
Then he asked: "filter the list to factories that make the colour".

I put it to him as question 51: the engine and Studio, so that the
class says the choices, the engine refuses a pick outside them, and
an agent gets the same list as a person; or Studio alone, a setting on
the field of a face. He answered **"51. yes, the engine and Studio
way"**.

## Decision

1. **One word, `choices`, on a `ref` variable.** It names a live list
   of the same class. The documents of that list are the documents the
   pointer may point at.

   ```json
   {
     "name": "Piece",
     "label": "Piece",
     "description": "One piece of furniture to make: its colour says which factories can make it.",
     "title": "number",
     "variables": {
       "number": {"type": "text", "required": true, "label": "Number",
                  "description": "The piece's number."},
       "colour": {"type": "text", "required": true, "label": "Colour",
                  "description": "Its colour: which factories can make it."},
       "factory_a": {"label": "Factory A", "formula": "LOOKUP(Colours, factory, colour = THIS.colour)",
                     "description": "The first factory that makes its colour."},
       "factory_b": {"label": "Factory B", "formula": "LOOKUP(Colours, factory, colour = THIS.colour AND factory <> THIS.factory_a)",
                     "description": "The second, when there is one."},
       "weeks": {"label": "Weeks it can take", "mode": "live",
                 "formula": "QUERY(WorkOrder, {title, factory, week, state}, factory = THIS.factory_a OR factory = THIS.factory_b, {week, factory})",
                 "description": "The weeks of the factories that make its colour."},
       "work_order": {"type": "ref", "class": "WorkOrder", "choices": "weeks", "label": "Week",
                      "description": "The factory's week planning picks for it, from the weeks it can take."}
     },
     "states": {"initial": "waiting", "list": ["waiting", "planned"], "final": ["planned"],
                "labels": {"waiting": "Waiting", "planned": "Planned"}},
     "transitions": [
       {"name": "plan", "from": "waiting", "to": "planned", "label": "Plan",
        "guard": "NOT(ISBLANK(work_order))"}
     ],
     "access": {
       "read": "TRUE",
       "create": "INGROUP(\"planning\")",
       "update": "STATE() = \"waiting\" AND INGROUP(\"planning\")",
       "delete": "FALSE",
       "transition": {"plan": "INGROUP(\"planning\")"}
     }
   }
   ```

   `Colours` is a table of which factory makes which colour, and
   `WorkOrder` a class with one document per factory and week, with
   the variables `factory` and `week`. A piece in Dusty Pink, which F2
   and F4 make, has `factory_a` F2 and `factory_b` F4. Its `weeks` are
   the weeks of F2 and F4. Its `work_order` may point at one of them,
   and at no week of F1.

2. **What `choices` may name.** A live variable of the same class whose
   formula is a `QUERY` of documents (not of a table, and not a list
   of totals, ADR-0090), whose source is the one class the `ref` names.
   The word stands only on an input `ref`: not on a computed one, whose
   value nobody picks, and not on an `array<ref>` or a column of rows,
   for now. A class that breaks any of this is refused when it is
   defined, at `/variables/<name>/choices`, with what it should name.

3. **The engine holds it.** A commit that sets the pointer to another
   document than it held asks whether that document is a row of the
   list. It asks as the caller, once the document has the values the
   commit gives and the ones worked out from them, and, for a
   transition, the values brought before it (ADR-0078, item 4): just
   before the guard. So `THIS.factory_a` reads the factory of the new
   colour when the colour changes in the same commit. A document that
   is not a row is refused with `not_in_values` at the variable, the
   code a text outside its `values` gets, with a hint that names the
   list. A preview records the refusal and goes on, as for every value
   it checks.
   - It holds where a caller sets a pointer: `create`, `set` and the
     values of a transition. A rule's `set` is the class's own and is
     not asked, as a pointer it sets is not checked today.
   - Blank is always allowed: a pick taken back.
   - A pointer the document already holds is not asked again when other
     values change, even when the list no longer has it, as a pointer
     is not checked again for being readable (ADR-0076, item 11).
   - The engine's own writes are asked only whether the document is
     there, as today.
   - The question is the list's own, with `ID()` equal to the chosen
     id on top. So the read rule of the source and the caller's rights
     decide as they decide for the list read with `live`.

4. **The choices are read as the list is read.** A page or an agent
   reads them with the command `live`, by the document's id and the
   name of the list, and offers its rows. `get_class` shows `choices`
   on the variable. Nothing is added to the command set. A list that
   names `title` and `state` gives a page what to show for each row;
   one that does not gives the id. The list is read over the document
   as it is saved: a value typed on a page and not yet saved does not
   change the rows offered, and the engine asks the list over the new
   values when the change is saved (item 3).

5. **A document not yet created has no list to read.** `live` reads a
   list over a stored document, so the people's page offers the
   choices from the first save on. The engine holds the create all the
   same (item 3). Reading a list over values not yet saved is not
   decided here.

6. **A class defined anew** may add, change or remove `choices`.
   Documents keep the pointers they hold (item 3).

What it is not:

- It hides no document. Whoever may read a week of F1 still reads it;
  only this pointer may not point at it.
- It is not a second way to write a list. The condition is written
  once, in the live list, and the page, the agent and the engine read
  that one.

## Consequences

- The people's page offers the rows of the list where the variable
  names `choices`, read with `live`, and every document of the class
  where it does not, as today. That is FadoDB Studio's part, built
  beside this record.
- An agent reads `choices` in `get_class` and asks `live` for the
  rows, so it is offered what a person is offered, and is refused the
  same way when it picks outside them.
- A commit that changes such a pointer asks one more question: the
  list's, narrowed to one id, by the primary key. A commit that leaves
  the pointer as it was asks nothing more.
- The manual says the word in the table of a variable's words
  (`class.md`) and in a section of its own in the chapter on lists,
  played by its test. The skills move their marks.

## Alternatives

- **A condition written on the `ref` itself,** `"choices": "factory =
  THIS.factory_a OR factory = THIS.factory_b"`. It is a list written a
  second way, with no columns for a page to show and no command to
  read it. The live list has both.
- **Studio alone,** a "choose from" setting on the field of a face. It
  is cheaper, but the rule lives in one page: an agent and any other
  page still see every week, and the engine keeps a pick outside them.
- **A guard on the move.** It refuses the move after the wrong week
  was offered and saved, and it does not hold `set`.
