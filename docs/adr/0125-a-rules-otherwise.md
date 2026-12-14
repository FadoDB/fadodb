# ADR-0125: A rule's otherwise

- Status: Accepted (the owner, 2026-12-14: "Yes, go on", to the
  question whether to build it as this record says); built on
  2026-12-14
- Date: 2026-12-14

## Context

A rule of a class says: when this happens, and this condition holds,
do these actions (ADR-0009, ADR-0043). It has no word for what happens
when the condition does not hold.

The owner, on 2026-12-13, of the actions on the entry of a state, on
its exit and on a transition: there is no way to give "conditional
paths in action sequence". FadoDB Studio now shows a rule's condition
as a diamond with its actions under it (Studio's record 0028). Its
other side says "otherwise nothing", and offers no place for an
action, because the engine has none. On 2026-12-14 he said: "go on
with the No side of a diamond".

What exists:

- **`if` on a rule.** The rule runs when it has no `if` or its `if` is
  TRUE. A condition that errors is FALSE (ADR-0019) and the rule does
  not run (ADR-0043, item 2).
- **A value that depends on a condition** is written today with `IF`
  inside one action: `{"action": "set", "values": {"approver":
  "IF(amount > 5000, \"board\", \"manager\")"}}`. That chooses between
  two values. It cannot choose between two actions: tell the board, or
  else make a document of another class.
- **Two paths between states** are two transitions, each with a name
  and a guard. That is the way to say a path of the process, and it
  stays so. This record is about what happens by itself at one place.
- **Two rules with opposite conditions**, `"if": "C"` and `"if":
  "NOT(C)"`, are not a rule and its otherwise. The engine asks the
  rules of one place one after the other, and each sees what the
  actions of the rules before it set (ADR-0043, item 3). Tried on
  engine main 30f3b1b on 2026-12-14, on a server made for the trial:

  ```json
  {"on": "transition", "name": "file", "if": "filed < 3",
   "do": [{"action": "set", "values": {"filed": "filed + 1"}}]},
  {"on": "transition", "name": "file", "if": "NOT(filed < 3)",
   "do": [{"action": "set", "values": {"stopped": "TRUE"}}]}
  ```

  Jan files his expense a third time. `filed` is 2, so the first rule
  runs and makes it 3. The second rule is asked next, reads 3, and
  runs too: the expense is counted and stopped in the same move. Both
  sides happened.

  And where the condition errors, neither happens: with `"if": "10 /
  ratio > 1"` and its `NOT(...)`, and no `ratio`, both rules answered
  `div_by_zero` in the preview and neither ran.

So what is missing is small and exact: actions that run when a rule's
condition does not hold, decided by the one asking of that condition.

## Decision

1. **One word, `otherwise`, on a rule that has an `if`.** It is a
   list of actions, written as `do` is.

   ```json
   {
     "name": "Expense",
     "description": "What an employee paid for the company, approved and paid back.",
     "variables": {
       "what":     {"type": "text", "required": true, "description": "What was paid for."},
       "amount":   {"type": "number", "required": true, "description": "How much, in zloty."},
       "approver": {"type": "text", "description": "Who decides: the rule writes it when the expense is filed."},
       "filed":    {"type": "int", "default": "0", "description": "How many times it was filed."},
       "stopped":  {"type": "bool", "default": "FALSE", "description": "Filed too often: the office looks at it."}
     },
     "states": {"initial": "draft", "list": ["draft", "filed", "approved"], "final": ["approved"]},
     "transitions": [
       {"name": "file",    "from": "draft", "to": "filed"},
       {"name": "back",    "from": "filed", "to": "draft"},
       {"name": "approve", "from": "filed", "to": "approved"}
     ],
     "rules": [
       {"on": "transition", "name": "file", "if": "amount > 5000",
        "do":        [{"action": "set", "values": {"approver": "\"board\""}},
                      {"action": "emit", "event": "over_the_limit"}],
        "otherwise": [{"action": "set", "values": {"approver": "\"manager\""}}]},
       {"on": "transition", "name": "file", "if": "filed < 3",
        "do":        [{"action": "set", "values": {"filed": "filed + 1"}}],
        "otherwise": [{"action": "set", "values": {"stopped": "TRUE"}}]}
     ],
     "access": {
       "read":   "INGROUP(\"everyone\")",
       "create": "INGROUP(\"everyone\")",
       "update": "CREATEDBY() = USER()",
       "delete": "FALSE",
       "transition": {
         "file":    "CREATEDBY() = USER()",
         "back":    "INGROUP(\"expense_approvers\")",
         "approve": "INGROUP(\"expense_approvers\")"
       }
     }
   }
   ```

   Both rules hang on the transition `file`, which Jan takes when he
   files his expense. `amount > 5000` and `filed < 3` are conditions:
   comparisons that are TRUE or FALSE for the expense being filed.
   `"board"`, `"manager"`, `filed + 1` and `TRUE` are the values the
   `set` actions write into the expense.

   - Jan files a chair for 300. `amount > 5000` is FALSE: `otherwise`
     runs, and `approver` is "manager". Today, without the word,
     nothing is written and `approver` stays empty.
   - Jan files a server for 7 200. It is TRUE: `do` runs, `approver`
     is "board", and the event `over_the_limit` is written.
   - Ann sends an expense back, and Jan files it a third time. `filed`
     is 2: `filed < 3` is TRUE, `do` runs, `filed` becomes 3, and
     `otherwise` does not run. Filed a fourth time, `filed` is 3: the
     condition is FALSE, `otherwise` runs, and `stopped` is TRUE.

2. **The condition is asked once, and exactly one side runs.** The
   engine works the condition out before either list. TRUE: the
   actions of `do` run, in order. Anything else: the actions of
   `otherwise` run, in order. What the side that runs changes cannot
   make the other side run, since the condition is not asked again.

3. **A condition that errors is FALSE, here as everywhere** (ADR-0019):
   `otherwise` runs. A commit keeps no trace of the error, as today; a
   preview says its code beside the rule (item 7). A designer who wants
   an error to fall on the other side says so in the formula:
   `IFERROR(10 / ratio > 1, TRUE)`.

4. **Everything else of a rule stays as it is.** Its place in the
   order (ADR-0043, item 2), what its formulas see (item 3), that a
   rule's actions raise no further rule in the commit (item 5), that an
   action which fails refuses the command (item 6), what is queued for
   after the commit (item 7), and an action's `into` (ADR-0045, item
   8). The same holds of an action under `otherwise` as of one under
   `do`.

5. **`do` keeps its rule: at least one action.** `otherwise` is an
   addition beside it, never in its place. A rule that acts only when a
   condition does not hold says the opposite condition, `NOT(...)`, as
   today, so that one thing is said in one way.

6. **An action's place says its side.** The second action of the
   first rule's `do` is `/rules/0/do/1`, as today; the first of its
   `otherwise` is `/rules/0/otherwise/0`. A refusal, a preview, the
   outbox and the log name an action so.

7. **A preview says which side ran.** For each rule whose place was
   reached it says, as today, `ran`: whether the condition held and
   `do` ran. For a rule with `otherwise` whose condition did not hold
   it says `"otherwise": true`, and the actions it lists are that
   side's, with their arguments worked out. Where the condition
   errored, `code` names the error, as today.

   ```json
   {"commit": 0, "path": "/rules/0", "ran": false, "otherwise": true,
    "actions": [{"action": "set", "args": {"values": {"approver": "manager"}}}]}
   ```

8. **Checked when the class is defined.**
   - `otherwise` on a rule with no `if`: `missing` at `/rules/N/if`,
     "a rule with otherwise has a condition".
   - `otherwise` with no action: `missing` at `/rules/N/otherwise`,
     "otherwise has at least one action; leave it out for none".
   - Each action under it is checked as one under `do` is, the rule of
     a frozen document among them (ADR-0043, item 8).

9. **The conformance suite** gains `conformance/rules/otherwise.json`:
   a condition that holds, one that does not, one that errors; a `do`
   that changes what the condition reads; and an action queued under
   `otherwise`, run by the outbox and writing its answer back. The
   refusals of item 8 are tested with the other refusals of a rule's
   definition, since the suite's script defines no class that is
   refused.

## Not chosen

- **Two rules with opposite conditions**, written by a tool for the
  designer. It is what a class can say today, and it is not the same
  thing: both can run, and on an error neither does (see Context). A
  tool that drew it as one diamond would draw something the engine
  does not do.
- **A condition inside the list of actions**, so that a condition
  could hold another condition. It would make a class's actions a
  small programming language, with no end to how deep it goes. A list
  of actions is what happens by itself at one place; where a process
  branches further, the branches are states and transitions, each with
  a name, which people see and the history records. A second condition
  on the same side is said today with `AND(...)`.
- **`else`.** It is a programmer's word. `otherwise` reads as a
  sentence with `if` and `do`, and it is the word Studio's diamond
  already says.
- **On an error, neither side, or a refused command.** A third
  outcome that no picture of a diamond shows, and a second meaning for
  a condition that errors, which is FALSE everywhere else in a class: a
  guard, a line of the access rules, a rule.

## Consequences

- The class format gains one word. An engine before this record
  refuses a class that holds it, as an unknown word, so a class with
  `otherwise` needs every server it travels to on an engine that has
  it.
- A class that does not use the word runs as before. On the path of a
  commit a rule gains one test of whether it has an `otherwise`; the
  condition is still asked once. The benchmarks of the transition say
  whether that is free (ADR-0012).
- Studio's diamond gets its other side: a place for actions under
  "otherwise", and a trial that says which side would run on a
  document. That is Studio's record 0028 to amend, on this.
- An agent that designs a class writes "if ... do ... otherwise ..."
  as one rule and reads it back as one. The manual's chapter on a
  class, the design skill and its list of what works today gain the
  word in the pull request that builds it.
- A diamond inside a diamond stays unbuilt, by the second point under
  "Not chosen".
