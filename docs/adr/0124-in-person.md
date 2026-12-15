# ADR-0124: In person

- Status: Accepted (the owner, 2026-12-13: "accept ADR-0124 and build it"); built on 2026-12-13
- Date: 2026-12-13

## Context

Ann approves the expenses of her team. She goes on leave, and Bob acts
for her under a substitution (ADR-0053). Ann has also connected Claude,
which acts for her as `ann~claude.ai` with her groups (ADR-0071). Some
steps of a company may be taken by whoever stands in for Ann. Others
may not: a signature, an approval above a limit, a decision the law or
the company gives to one named person. However valid the substitution,
that person must take the step themselves.

The owner, on 2026-12-13: "I think we do need a mechanism to prevent
substitutes to take actions, even if a substitute is defined some
corporate actions require this specific person to take the action.
And I think this should be a switch on a class, state and transition."

And the rule he set the same day for everything else: who may take a
step is given by a constant or by a variable, which names an agent, a
person or a group, and "if agent is added to a group it means Agent
can take it." An agent that acts as itself is no substitute: whether
it may act is a matter of names and groups, and stays so.

What exists:

- **`ACTINGFOR()`** names whoever the caller acts for, and is blank
  when the caller acts for itself (ADR-0050, ADR-0053). `USER()` is the
  one who acts.
- **A line that names Ann refuses Bob** unless the class says
  otherwise: `approver = USER()` lets only Ann through, and
  `approver = USER() OR approver = ACTINGFOR()` lets her substitutes
  through too (ADR-0053, item 4).
- **A line that names a group lets Ann's agent through**, since the
  agent acts with her groups. Bob has his own groups (ADR-0053, item
  5).
- **`USERKIND() = "person"`** keeps a step for people, and refuses
  every agent, Ann's included.
- ADR-0053, item 9, left this to the lines: "A substitution for some
  states or transitions only ... A class writes that with
  `ACTINGFOR()` and `USERKIND()`." A designer who wants a step taken in
  person writes `AND ISBLANK(ACTINGFOR())` into its line, and into each
  state's part of the update rule. Nothing in the class says it in one
  place, a tool cannot show it as one setting, and an agent reading the
  class has to find it inside formulas.

## Decision

1. **One word, `in_person`, at three levels of a class.**

   ```json
   {
     "name": "Expense",
     "in_person": false,
     "variables": {
       "item":     {"type": "text", "required": true},
       "amount":   {"type": "money", "scale": 2, "required": true},
       "approver": {"type": "text", "required": true}
     },
     "states": {
       "initial": "draft",
       "list": ["draft", "submitted", "approved", "paid"],
       "final": ["paid"],
       "in_person": {"submitted": true}
     },
     "transitions": [
       {"name": "submit",  "from": "draft",     "to": "submitted"},
       {"name": "approve", "from": "submitted", "to": "approved", "in_person": true},
       {"name": "pay",     "from": "approved",  "to": "paid"}
     ],
     "access": {
       "read":   "INGROUP(\"everyone\")",
       "create": "INGROUP(\"everyone\")",
       "update": "CREATEDBY() = USER() OR approver = USER() OR approver = ACTINGFOR()",
       "transition": {
         "submit":  "CREATEDBY() = USER() OR CREATEDBY() = ACTINGFOR()",
         "approve": "approver = USER() OR approver = ACTINGFOR()",
         "pay":     "INGROUP(\"finance\")"
       }
     }
   }
   ```

   - On the class, `true` or `false`; `false` when left out.
   - On the states, an object from a state's name to `true` or `false`.
     A state left out takes the class's.
   - On a transition, `true` or `false`. Left out, it takes the state it
     leaves, and that the class's.

2. **The nearest level says.** A transition's own word wins over its
   state's, and a state's over the class's. A class that is in person
   throughout may let one transition be taken by a substitute
   (`"in_person": false` on it), and the reverse.

3. **What it refuses: a call that acts for somebody.** A command whose
   caller acts for somebody (`ACTINGFOR()` not blank) is refused where
   the word is `true`:

   - a transition whose word is `true`;
   - a change of a document, `set`, `reset`, `refresh` and `delete`, in
     a state whose word is `true`;
   - a `create`, when the class's word is `true`.

   Bob acting for Ann and Ann's own agent are both refused. Ann herself,
   and any caller that acts for nobody, are asked the lines as before:
   the word takes nothing away from them and gives nothing.

4. **It narrows, never widens.** The word is asked besides the lines
   of the class, never in their place. A step the lines refuse stays
   refused.

5. **The refusal.** `forbidden`, at `/principal/for`, with the place in
   the class that says it (`/transitions/1/in_person`,
   `/states/in_person/submitted` or `/in_person`) and the hint: "Approve
   is taken in person: Ann takes it herself." A preview answers the
   same.

6. **It is asked when the command is given.** What a commit queues
   runs as the caller the commit had (ADR-0053, item 2), and a
   transition the engine makes by itself, automatic or timed, acts for
   nobody. Neither is asked again.

7. **The answers that list steps say it.** `transitions` gives each
   transition the caller may not take for this reason `"enabled":
   false` with `"code": "forbidden"`, and beside them `"in_person":
   true`. `waiting` (ADR-0123), asked by
   Ann's agent, still lists what waits for Ann, and marks a step that
   is hers alone, so that the agent tells her it waits for her
   herself.

8. **A host that answers for "for" itself** (ADR-0053, item 8) is
   asked the same: the word reads the `For` it is told.

9. **Validated when the class is defined.** A state that is not among
   the states is refused with `unknown_state` at its place; a value
   that is not `true` or `false` with `bad_value`. Nothing is asked of a
   class that holds documents already: the word only refuses what comes
   after it.

## Details settled while building

- **A word that is not `true` or `false`** is refused as every other
  word of the class whose JSON type is wrong: `bad_json`, not
  `bad_value` as item 9 wrote. A state the states do not list is
  `unknown_state` at `/states/in_person/<state>`, as item 9 says.
- **The refusal** reads, for Bob acting for Ann: "bob, acting for ann,
  may not take approve: approve is taken in person", with the hint
  "ann takes it themselves; the class says so at
  /states/in_person/submitted". A create and a change say "is created
  in person" and "is changed in person".
- **A preview of a change** lists the refusal among its errors and goes
  on, as it does a rule; a preview of a transition is refused, as the
  rule of a transition is.
- **A content administrator who acts for somebody is refused too.**
  The word is not a rule a content administrator gets past with a
  reason: it is about who acts, not what they may see.
- **`refresh`** asks the word as a change does, though it asks no rule.
- **`waiting`** marks a document with `"in_person": true` when a
  change of it is kept in person, and each listed transition the same,
  only for a caller that acts for somebody; asked by the person, it
  marks nothing.

## The owner's words, and what is the writer's

The owner's: that a mechanism keeps a step for the person it names
even where a substitute is defined, and that it is a switch on the
class, the state and the transition; and that an agent acting as itself
is a matter of names and groups.

The writer's, each his to strike:

- item 1: the name `in_person`; an object for the states, not a list,
  so that a state may say `false` where the class says `true`;
- item 2: that the nearest level wins, and not "any level that says
  true";
- item 3: that a state's word covers the changes of a document in it
  and not the transitions leaving it, which take their state's word
  through item 1; that the class's word covers `create`; that a
  person's own agent counts as a substitute;
- item 5: the code `forbidden`, the place and the words of the hint;
- item 7: the member `in_person` in the answer of `transitions`, and
  the mark in `waiting`.

## Consequences

- The class format gains one optional word at three places; a class
  without it means what it meant. The command set, the storage and the
  bytecode are unchanged.
- The check is one look at the class for a call that acts for
  somebody, done where the lines are asked; a call that acts for nobody
  is not asked it.
- `ISBLANK(ACTINGFOR())` in a line still works, and says the same
  thing for that line.
- A designer's tool can show the word as one switch in the properties
  of the class, of each state and of each transition.

## Left out

- **Agents acting as themselves.** `mail-reader` acts for nobody; a
  step it may not take leaves it out of the names and groups that may.
- **Comments and reads.** A substitute still reads and comments where
  the lines let it; in person is about steps and changes.
- **A substitute that may do part of a step**, such as approving up to
  an amount. The lines say that, with `ACTINGFOR()` and a guard.
- **Telling Bob** that a step waits for Ann herself. ADR-0118 tells
  people what waits for them.

## Performance

Not measured. The check is asked only of a call that acts for
somebody: one comparison of an empty text for every other call, and
for such a call one look at a map the class holds already parsed. It
allocates nothing on the path of a call that is let through.
