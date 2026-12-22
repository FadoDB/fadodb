# ADR-0132: A table the rules write: one word under a table's `access`, `rules`, names the classes whose rules write its rows, whoever set them off

- Status: Proposed. Amends ADR-0044 (item 11: a rule's `table.*` action on a table that names the rule's class does not ask the table's `write` line), ADR-0051 (item 7: a table's `access` takes a third word, `rules`), ADR-0037 (the definition of a table)
- Date: 2026-12-22

## Context

On 2026-12-05 the owner said of a table that documents write to:

> Shared table will be used very often in all cases, where a document
> writes something to a table and this "something" doesn't need a
> workflow. It will be a very common structure.

What stands today, on main 0d38257:

- A rule writes a row with `table.insert`, `table.update` or
  `table.delete`, after its commit, as the person whose commit set it
  off, and the table's `write` line is asked of that person (ADR-0044,
  item 11; ADR-0051, item 7). `import_rows` and `delete_rows` ask the
  same line.
- A move the engine makes by itself, by a guard or by time, acts as
  the person whose change started it, so its rules write as that
  person too.
- The two lines of a table are about the table as a whole. They read
  no column, so a table cannot let a caller write some rows and not
  others.

So one line answers two questions that differ: whose step may set off
the rule that writes a row, and who may write rows by hand. Where
every employee's step writes a row, the line has to let every employee
through, and then every employee may write any row of the table by
hand.

The case. Acme keeps its expenses. An expense is split over cost
centres, and each part is a row of the table Parts: the expense, the
number of the part, the cost centre, the amount. Nobody types a part
into the table. A rule of the class Expense writes it, when the owner
of the expense takes the move `describe`. Ann is an employee. Olga is
in the group `accounting`.

Tried on main 0d38257, with a rule that writes one row on a
transition:

| The table's `write` | Step | What happens |
|---|---|---|
| `INGROUP("accounting")` | Ann takes the move | the move stands; the action is dead with `forbidden`, "ann may not write the rows of Parts"; no row |
| `INGROUP("accounting")` | Olga takes the move | the row is written |
| `INGROUP("accounting")` | Ann sends `import_rows` | refused, `forbidden` |
| `INGROUP("everyone")` | Ann takes the move | the row is written |
| `INGROUP("everyone")` | Ann sends `import_rows` with the key of the row of Olga's expense | taken: that row holds what Ann sent |

The last line is the trouble. The parts of everybody's expenses are
open to every employee's own hand. The history of the rows says who
did it (ADR-0099). It does not stop it.

Reading has no such trouble. A formula reads a table with the engine's
eyes (ADR-0046), and a document shows its own rows in a list it keeps,
to whoever may read the document, while the table's `read` line lets
few through.

A class already has what a table lacks. What a rule sets on its own
document inside the commit is the engine's write, and the rights of
the class are not asked (ADR-0043, item 4): that is how a class keeps
a value that only the process may set. This record gives a table the
same: rows that only the process writes.

The owner asked on 2026-12-22 for this record to be written as
proposed. Its decisions are put to him here. None of them is ruled.

## Decision

1. **A table may name the classes whose rules write it.** One word
   under `access`, a list of class names:

   ```json
   {
     "name": "Parts",
     "label": "Parts of an expense",
     "description": "How an expense is split over cost centres. The rules of Expense write it.",
     "columns": {
       "expense":     "ref",
       "part":        "int",
       "cost_centre": "text",
       "amount":      "money"
     },
     "key": ["expense", "part"],
     "access": {
       "read":  "INGROUP(\"accounting\")",
       "write": "FALSE",
       "rules": ["Expense"]
     }
   }
   ```

2. **A rule of a named class writes the table whoever set it off.**
   For a `table.insert`, a `table.update` or a `table.delete` that a
   commit of a document of a named class queued, the worker does not
   ask the table's `write` line. Who may take the step that sets the
   rule off is what the class says, in its lines for `create`,
   `update` and each transition. The class has decided, and the table
   trusts the class by naming it.

   With the table above, Ann takes `describe` and her part is written.
   Ann sends `import_rows` and is refused, `forbidden` at
   `/access/write`. So is Olga.

3. **`write` goes on deciding everything else.** `import_rows` and
   `delete_rows` ask it of every caller. A rule of a class the table
   does not name asks it of its person, as today. With
   `"write": "FALSE"` nobody writes the table by hand. With
   `"write": "INGROUP(\"accounting\")"` Olga may still correct a row
   by hand, and the history of the row says so.

4. **The action still runs as the person** (ADR-0044, item 11). The
   history of the row says who, of what kind and for whom, and the
   event `action_run`, as today; and which document, once ADR-0117 is
   built. Only the asking of `write` changes. A rule's `create`,
   `transition` and `refresh` are not touched: a rule still does to a
   document only what its person may do.

5. **A content administrator** writes the table past its lines with a
   reason, as any table (ADR-0052, ADR-0067). A row can still be
   repaired by hand, on record.

6. **What is checked when the table is defined.**

   | `rules` | Answer |
   |---|---|
   | is not a list of names | refused, `bad_json` |
   | is an empty list | refused, `missing`, with the hint to leave the word out |
   | holds a name that is no identifier | refused, `bad_name` |
   | holds a name twice, in any case of letters | refused, `duplicate` |
   | holds the name of a class the database does not have | taken, with the note `unknown_class` |

   A table is often defined before the class that writes it, so a
   name with no class is a note and no refusal. A class is found in
   any case of letters, as everywhere (ADR-0013).

7. **Changing the word is a version of the table**, taken whatever
   rows the table holds and whoever reads it, as a change of either
   line is.

8. **An import follows.** A package that brings the table and gives a
   class a numbered copy's name writes that name in `rules` too, as
   its other references to the class follow (ADR-0108).

9. **A table without the word is as it was.** Nothing changes for any
   table a database holds.

## Open, for the owner to strike

- **Item 1, the names of classes.** The other way: `"rules": true`,
  the rules of any class. It is shorter, and a class nobody meant to
  trust could then write the table.
- **Item 3, a person may still write by hand where `write` says so.**
  The other way: a table with `rules` refuses every person's write,
  and its `write` line is refused when the table is defined.
- **Item 6, a name with no class is a note.** The other way: it is
  refused, and such a table is defined after its class.
- **The word,** `rules`.

## Not chosen

- **Opening `write` to everybody whose step writes a row.** It is the
  only way today, and the trouble of the case.
- **The rows inside the document,** a `rows` variable (ADR-0115). The
  document's own rights guard them today. A sum over the rows of many
  documents waits for that record to be built. And a row that belongs
  to two documents, a line of a bank statement matched with an
  expense, fits inside neither.
- **A document for each row.** Guarded today. It makes many small
  documents that have no workflow, which the owner's words above keep
  for a table.
- **A `write` line that tells a rule from a hand,** by a function such
  as `RULE()`. A designer would have to remember the condition in
  every such table, and one that is left out opens the table. A list
  of classes says the same once, where the table is defined.

## Consequences

- A designer closes a table to every hand and still lets a process
  write it. The parts of an expense, the lines of a journal entry, the
  hours of a timesheet and the lines of an order are such tables.
- The sentence "a rule never does what the person who set it off may
  not do" gets one exception, and a table asks for it by name. For
  `create`, `transition` and `refresh` the sentence stands.
- Whoever names a class in `rules` trusts every rule of that class, in
  every version of it to come. A designer may define any class
  (ADR-0051, item 8), so the list stops no designer. It says what the
  table's owner meant, and it keeps a class of another app from
  writing the table by accident.
- The manual changes with the build: the chapter on tables (the
  definition, who may, a rule that writes a table, what is checked),
  the notion of rules and actions, and `skills/`.
- Nothing here is built.

## Performance

No hot path changes. The worker asks one condition less for such an
action. No budget is touched.
