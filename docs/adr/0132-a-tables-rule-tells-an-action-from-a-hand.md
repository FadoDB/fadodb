# ADR-0132: A table's rule tells an action from a hand: one function in a table's `write` rule, `ACTIONOF`, is TRUE when an action of the named class asks

- Status: Accepted (the owner, 2026-12-22: "OK, accepted. It will allow us to steer, which class can write the table. Good."); not built. Amends ADR-0051 (item 7: what a table's `write` rule may ask), ADR-0044 (item 11: what an action is refused for on a table), ADR-0037 (the definition of a table)
- Date: 2026-12-22

## Context

**The words of this record** are the owner's, of 2026-12-22:

> Rules are rules. It's like law. [...] Rule will assure system, user,
> agent can do an action or not. Actions can add row, delete row, etc.

So here:

- A **rule** says who may and what must hold: the lines of `access`
  and `rights` of a class, the guard of a move, the two lines `read`
  and `write` of a table.
- An **action** does something: it sets a value, makes or moves a
  document, adds, changes or deletes a row of a table, calls another
  system.

The file of a class keeps the sequences of actions that a move, a
state or a change sets off in a block named `rules`. This record
changes nothing there, and calls them actions.

**What stands today,** on main 0d38257. An action passes two checks:

| | 1. Its execution condition | 2. The rule of the thing it touches |
|---|---|---|
| Written by | the designer of the class, beside the action, as `if` | the designer of that thing: the other class, or the table |
| It asks | does this hold for the document | may this person do this here |
| When it says no | the action is not done | the action is refused, `forbidden` |

The second check is asked about the person whose move set the action
off: an action works with that person's rights (ADR-0044, item 11).
For a table the second check is the table's rule `write` (ADR-0051,
item 7). A person's own hand, `import_rows` and `delete_rows`, asks
the same rule. The rules of a table are about the table as a whole and
read no column.

So for a table one rule answers alike in two cases: a person adds a
row by hand, and an action adds a row on that person's move. The rule
cannot tell the two apart. Where every employee's move adds a row, the
rule has to let every employee through, and then every employee may
write any row of the table by hand. The execution condition does not
help: it can stop the action, and it cannot close the table to a hand.

**The case.** Acme keeps its expenses. An expense is split over cost
centres, and each part is a row of the table Parts: the expense, the
number of the part, the cost centre, the amount. Nobody types a part
into the table. An action on the move `describe` of the class Expense
adds it, when the owner of the expense takes that move. Ann is an
employee. Olga is in the group `accounting`.

Tried on main 0d38257, with one action that adds one row on a move:

| The table's `write` | Step | What happens |
|---|---|---|
| `INGROUP("accounting")` | Ann takes the move | the move stands; the action is refused, `forbidden`, "ann may not write the rows of Parts"; no row |
| `INGROUP("accounting")` | Olga takes the move | the row is added |
| `INGROUP("accounting")` | Ann sends `import_rows` | refused, `forbidden` |
| `INGROUP("everyone")` | Ann takes the move | the row is added |
| `INGROUP("everyone")` | Ann sends `import_rows` with the key of the row of Olga's expense | taken: that row holds what Ann sent |

The last line is the trouble. The parts of everybody's expenses are
open to every employee's own hand. The history of the rows says who
did it (ADR-0099). It does not stop it.

Reading has no such trouble. A formula reads a table with the engine's
eyes (ADR-0046), and a document shows its own rows in a list it keeps,
to whoever may read the document, while the table's `read` rule lets
few through.

A class already has, for its own values, what a table lacks. What an
action sets on its own document inside the commit is the engine's
write, and the rights of the class are not asked (ADR-0043, item 4):
that is how a class keeps a value that only the process may set.

The owner asked on 2026-12-22 for this record to be written as
proposed, and the same day for it to be written in these words. He
accepted it that day; what is his in it and what is the writer's is
said below.

## Decision

1. **A table's `write` rule may ask whether an action is asking.** One
   function, for this rule alone:

   | Formula | Is TRUE when |
   |---|---|
   | `ACTIONOF("Expense")` | the row is added, changed or deleted by an action of a document of the class Expense |

   It is FALSE for a person's own `import_rows` and `delete_rows`, and
   for an action of any other class. The class is written as a text,
   in the formula.

   ```json
   {
     "name": "Parts",
     "label": "Parts of an expense",
     "description": "How an expense is split over cost centres. An action of Expense adds each row.",
     "columns": {
       "expense":     "ref",
       "part":        "int",
       "cost_centre": "text",
       "amount":      "money"
     },
     "key": ["expense", "part"],
     "access": {
       "read":  "INGROUP(\"accounting\")",
       "write": "ACTIONOF(\"Expense\")"
     }
   }
   ```

2. **The rule goes on deciding, about the person, in both cases.**
   Nothing is skipped. The engine asks `write` as it does today: of
   the person whose move set the action off, and of the person who
   writes by hand. The rule sees one more fact.

   | The table's `write` | An action adds a row on Ann's move | Ann, by hand | Olga, by hand |
   |---|---|---|---|
   | `INGROUP("accounting")`, as today | refused | refused | taken |
   | `INGROUP("everyone")`, as today | taken | taken | taken |
   | `ACTIONOF("Expense")` | taken | refused | refused |
   | `ACTIONOF("Expense") OR INGROUP("accounting")` | taken | refused | taken |
   | `ACTIONOF("Expense") AND INGROUP("sales")` | taken when Ann is in `sales` | refused | refused |

3. **The class's own rules stand before it.** Who may take the move is
   what the class says, in its lines for `create`, `update` and each
   transition. Whether the action is done is its execution condition.
   The table's rule comes after both and replaces neither.

4. **The action still works as the person** (ADR-0044, item 11). The
   history of the row says who, of what kind and for whom, and the
   event `action_run`, as today; and which document, once ADR-0117 is
   built. An action's `create`, `transition` and `refresh` are not
   touched: an action still does to a document only what its person
   may do.

5. **A content administrator** writes the table past its rules with a
   reason, as any table (ADR-0052, ADR-0067). A row can still be
   repaired by hand, on record.

6. **What is checked when the table is defined.**

   | The table | Answer |
   |---|---|
   | uses `ACTIONOF` in its `read` rule | refused, `not_allowed` |
   | gives `ACTIONOF` no name, or a name that is no identifier | refused, `bad_formula` |
   | names a class the database does not have | taken, with the note `unknown_class` |

   A table is often defined before the class whose action writes it,
   so a name with no class is a note and no refusal. A class is found
   in any case of letters, as everywhere (ADR-0013). In a line of a
   class the function is refused, `not_allowed`: it is for a table's
   `write` rule.

7. **Changing the rule is a version of the table**, as it is today.

8. **An import follows.** A package that brings the table and gives a
   class a numbered copy's name writes that name in the function too,
   as its other references to the class follow (ADR-0108).

9. **A table whose rule does not use the function is as it was.**
   Nothing changes for any table a database holds.

## The owner's words, and what is the writer's

The owner's: that a rule says who may and what must hold, and that
only an action does something; and, accepting the record, that it lets
a designer steer which class can write a table.

The writer's, each his to strike:

- **the form, a function in the rule.** The other way: a list beside
  the rule, `"actions": ["Expense"]` under `access`, for which `write`
  is not asked at all. It reads at a glance. It takes the decision out
  of the rule, and it cannot say "an action of Expense, on the move of
  somebody in sales";
- **item 1, that the class is named.** The other way: the function
  takes no name and is TRUE for an action of any class. A class nobody
  meant to trust could then write the table;
- **item 6, that a name with no class is a note,** and the codes of
  the refusals. The other way: it is refused, and such a table is
  defined after its class;
- **the name,** `ACTIONOF`;
- items 5, 7 and 8: the content administrator, the version and the
  import, each as any table has it today.

## Not chosen

- **Opening `write` to everybody whose move adds a row.** It is the
  only way today, and the trouble of the case.
- **The rows inside the document,** a `rows` variable (ADR-0115). The
  document's own rights guard them today. A sum over the rows of many
  documents waits for that record to be built. And a row that belongs
  to two documents, a line of a bank statement matched with an
  expense, fits inside neither.
- **A document for each row.** Guarded today. It makes many small
  documents that have no workflow, which the owner's words of
  2026-12-05 keep for a table: "a document writes something to a table
  and this 'something' doesn't need a workflow".

## Consequences

- A designer closes a table to every hand and still lets a process
  write it. The parts of an expense, the lines of a journal entry, the
  hours of a timesheet and the lines of an order are such tables.
- On such a table an action does what its person may not do by hand,
  and the table's own rule says so, by the name of the class. Without
  the function in a rule nothing changes. For `create`, `transition`
  and `refresh` the sentence of ADR-0044 stands as it is.
- Whoever names a class in the rule trusts every action of that class,
  in every version of it to come. A designer may define any class
  (ADR-0051, item 8), so the name stops no designer. It says what the
  table's owner meant, and it keeps a class of another app from
  writing the table by accident.
- The list of functions gains one, for one place.
- The manual changes with the build: the chapter on tables (who may,
  an action that writes a table, what is checked), the list of
  functions, and `skills/`.
- Nothing here is built.

## Performance

No hot path changes. The rule is asked once for each action and each
import, as today, with one more fact to read. No budget is touched.
