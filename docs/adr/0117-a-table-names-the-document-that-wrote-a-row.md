# ADR-0117: A table names the document that wrote a row: two columns the engine fills, and the row's history

- Status: Proposed. Amends ADR-0037 (a table may name two columns for the writing document), ADR-0044 (a rule's `table.insert` and `table.update` are given those columns by the engine), ADR-0099 (the history of a table's rows names the document whose rule wrote the row)
- Date: 2026-12-05

## Context

On 2026-12-05 the owner said of a table that documents write to:

> Shared table will be used very often in all cases, where a document
> writes something to a table and this "something" doesn't need a
> workflow. It will be a very common structure. Designer needs to add
> two columns class and id of instance, which wrote the row. Our audit
> should also contain that info.

and, when the phrase came back to him as a kind of its own:

> there is no such thing as a "shared table", Shared table is just a
> table like any other explicit table in the system.

So this record makes no new kind of table. It adds one line any table
may carry, and one fact every row's history keeps.

What stands today, on main 8ca5c57: a rule writes a row with
`table.insert`, `table.update` or `table.delete`, after its commit, as
the person whose commit set it off (ADR-0044, ADR-0051). The history
of the row says when, who, of what kind and for whom, and the event,
`action_run` (ADR-0099). It does not say which document's rule wrote
it. A designer who wants that writes `"source": "ID()"` into the row
by hand, in every rule, and a rule may forget it or write another
value.

The case. A company makes furniture to order (ADR-0116). When a factory
finishes a line, the line writes one row into the table Produced: what
was made, where and when. A row needs no workflow. Marta in Bydgoszcz
finishes the Wardrobe of order SO-501, the line SO-501-B-1, on
2026-12-08.

The owner's answer of 2026-12-05 to the question put with the case:
"1. yes".

## Decision

1. **A table may name its writer's columns.** One line in the
   table's definition:

   ```json
   {
     "name": "Produced",
     "label": "Produced furniture",
     "columns": {
       "factory":   "text",
       "item":      "text",
       "day":       "date",
       "doc_class": "text",
       "doc_id":    "text"
     },
     "key": ["doc_class", "doc_id"],
     "written_by": {"class": "doc_class", "id": "doc_id"},
     "access": {
       "read":  "INGROUP(\"sales\") OR INGROUP(factory)",
       "write": "INGROUP(\"Poznań\") OR INGROUP(\"Bydgoszcz\")"
     }
   }
   ```

   Both columns are `text` and are the table's own: read, sorted,
   filtered and indexed as any other.

2. **The engine fills them.** On every `table.insert` and
   `table.update` from a rule, the engine sets the two columns to the
   class and the id of the document whose rule runs. The rule names
   only the other columns:

   ```json
   {"on": "transition", "name": "finish",
    "do": [{"action": "table.insert", "table": "Produced",
            "row": {"factory": "factory", "item": "item", "day": "TODAY()"}}]}
   ```

   Produced then holds:

   | factory | item | day | doc_class | doc_id |
   |---|---|---|---|---|
   | Bydgoszcz | Wardrobe | 2026-12-08 | OrderLine | SO-501-B-1 |

3. **A rule may not set them.** A rule whose `row` or `set` names one
   of the two columns is refused when its class is checked, with a
   hint. So no rule can forget them or write another document's.

4. **Key columns.** When the two columns are in the table's key, a
   rule's `table.insert` need not give them: the engine does. A
   `table.update` or `table.delete` from a rule finds the row by the
   rest of the key and the writing document.

5. **A person gives them.** A row brought by `import`, `replace` or a
   person's own write gives both columns itself, under the table's
   `write` line. The engine does not fill them for a person: a row a
   person brings names no document unless the person says one.

6. **The history names the document, on every table.** Every change a
   rule makes to a row, on any table, with `written_by` or without,
   keeps the document in the row's history beside `at`, `by`,
   `by_kind`, `for` and `event`:

   ```json
   "since": {"at": 1796724000, "by": "marta", "by_kind": "person", "event": "action_run",
             "document": {"class": "OrderLine", "id": "SO-501-B-1"}}
   ```

   A change made by a person has no `document`. That is the audit the
   owner asked for: every row a document wrote leads back to it, even
   on a table that keeps no columns for it.

7. **The definition is checked.** It is refused, with a hint, when a
   column `written_by` names is not in `columns`, is not `text`, or
   both names are the same column.

## Open, for the owner to strike

- Item 5: a person's rows give the two columns themselves. The other
  way: the engine refuses a person's row on a table with `written_by`,
  so that only documents write it.
- Item 3: a rule that names one of the two columns refused. The other
  way: allowed, and the engine's value wins.

## Consequences

- A designer adds two columns and one line, and every row a document
  writes says which document, with nothing to remember in each rule.
- Two plain columns are filtered and joined as any other: "everything
  SO-501-B-1 wrote" is `QUERY(Produced, {factory, item, day}, doc_id =
  "SO-501-B-1")`, and an analyst's SQL reads them as columns.
- The `ref` column type, which holds `"OrderLine:SO-501-B-1"` as one
  value, stays for a pointer a designer chooses; it is not used here,
  because the owner asked for two columns.
- Every row's history grows by one field when a rule wrote it.
- Nothing here is built.
