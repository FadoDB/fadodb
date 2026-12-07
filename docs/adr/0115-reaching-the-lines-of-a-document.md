# ADR-0115: Reaching the lines of a document: brackets, and QUERY over the lines of many documents

- Status: Proposed. Amends ADR-0013 (a `rows` value is reached by a position or a condition in brackets), ADR-0019 (the grammar takes brackets after a name), ADR-0016 and ADR-0020 (a `QUERY` may read the lines of a class's documents), ADR-0076 (in such a query the class's name is the pointer to the line's document)
- Date: 2026-12-05

## Context

A document may hold lines: a variable of the type `rows`, each line
with the columns its schema names (ADR-0013, ADR-0031). The owner had
never been asked about them. On 2026-12-05 he opened the subject and
answered that a document's own lines, a document with a parent, and a
table written by documents should all be possible. Of the first he
wrote:

> Inside a document - this is the least wanted form, but ok. The
> problem is: how we reach this with a class query, how we access this
> with a formula? It should be syntax similar to a query with document
> instance id or something similar to an array [].

What stands today, on main 8ca5c57:

- A formula reaches lines only through the functions over a list:
  `SUM(lines.price)`, `INDEX(lines.price, 2)`, `FIRST(FILTER(lines,
  what = "Toner").price)`, `COUNT`, `ANY`. There are no brackets. A
  bare `lines` is refused where a single value goes.
- A `QUERY` reads the documents of a class or the rows of a table. No
  query reads the lines of many documents at once. Analysts reach them
  only by SQL over the views.

The case. Jan's bill FV-17 from Globex holds three lines: Paper 3 x
20.00, Toner 1 x 300.00, Binders 5 x 8.00. Ann's bill FV-18 from
Initech holds Toner 2 x 290.00 and Paper 10 x 19.00. Olga, in
purchasing, wants every toner bought, on whichever bill.

The owner's answers of 2026-12-05: "2. yes" to brackets inside the
document's own formulas; "3. yes" to a `QUERY` over the lines of many
documents, each line with its document, after he had asked how Olga
sees the lines of one bill only.

## Decision

1. **A position in brackets.** `lines[2]` is the second line of the
   document's `lines`, counted from 1, in the order of the lines. A
   column of it is written with a dot: `lines[2].price` is 300.00 on
   FV-17. It means exactly `INDEX(lines.price, 2)`: a position that is
   no whole number, or that the list does not have, is the error
   `out_of_range`.

2. **A condition in brackets.** `lines[what = "Toner"]` is the first
   line, in the order of the lines, on which the condition holds:
   `lines[what = "Toner"].price` is 300.00. It means exactly
   `FIRST(FILTER(lines, what = "Toner").price)`: blank when no line
   meets it. Inside the brackets a bare name is a column of the line
   and `THIS.name` a variable of the document, as in `FILTER` today.

3. **What brackets hold decides which.** A formula whose type is a
   number is a position; one whose type is a boolean is a condition.
   Anything else is refused when the class is checked, with a hint.

4. **The column of every line stays as it is.** `lines.price` is the
   price of every line, for `SUM`, `AVERAGE` and the other functions
   over a list. A line taken with brackets and named with no column,
   `lines[2]`, is an object of the lines' schema and goes where such
   an object may go.

5. **Brackets on any list the document holds.** The same holds for an
   `array` (`tags[1]`) and, in a live variable, for a list that is a
   `QUERY` (ADR-0081).

6. **Three evaluators, one behaviour.** Brackets are written into the
   grammar, and the compiler turns them into the functions of items 1
   and 2, so the Go VM, the SQL generator and the browser VM agree by
   construction. Conformance cases under `conformance/` prove it,
   with the edges: position 0, a position past the end, a decimal
   position, a condition no line meets, a condition two lines meet,
   a blank column.

7. **A query over the lines of many documents.** The source of a
   `QUERY` may be a class's `rows` variable, written `Bill.lines`:

   ```
   QUERY(Bill.lines, {Bill.number, Bill.supplier, what, qty, price}, what = "Toner", {-price})
   ```

   Each line of each bill is one row of the answer. In the columns,
   the condition and the sort:

   | Written | Is |
   |---|---|
   | `what`, `qty`, `price` | a column of the line |
   | `Bill.number`, `Bill.supplier` | a variable of the bill the line is in |
   | `Bill` | the pointer to that bill, as a `ref` (ADR-0076) |

   Olga's answer:

   | Bill.number | Bill.supplier | what | qty | price |
   |---|---|---|---|---|
   | FV-17 | Globex | Toner | 1 | 300.00 |
   | FV-18 | Initech | Toner | 2 | 290.00 |

8. **One document's lines from elsewhere.** The condition names the
   document as any other value: `Bill.number = "FV-17"`, or by its id,
   `Bill = REF("Bill", "FV-17")`. On the bill itself no query is
   needed: its own `lines` are there.

9. **Each row says where it comes from.** A row of such an answer
   carries the `id` of its document and its `line`, the position of
   the line in the document, whether the formula lists them or not. A
   page opens the document by that id, as it does for a row of a
   `QUERY` over a class (ADR-0076).

10. **Who may read it.** A line is read with its document: a reader
    gets the lines of the documents the class's `read` lets through,
    and only when the rights let them read the `rows` variable and
    each document variable the query names. A variable the reader may
    not read is refused, as in a `QUERY` over a class.

11. **Everything else a `QUERY` does holds.** A live variable's
    formula, a triggered one's, a total among the columns (ADR-0090),
    a reader's own condition (ADR-0105), a page of the answer.

12. **Speed is measured before it is promised.** The stores keep a
    document's lines inside it and already unpack them, with
    `json_each` on SQLite and `jsonb_array_elements` on Postgres, for
    the functions over a list. No index reaches inside the lines. The
    query is measured over many bills, by the rules of
    `docs/perf/`, before the manual says anything about its speed.

## Open, for the owner to strike

- Item 3: a condition and a position told apart by type. The other way
  is two spellings, `lines[2]` and `lines[? what = "Toner"]`.
- Item 4: a whole line, `lines[2]`, usable as an object. The other way
  is to refuse it and always ask for a column.
- Item 9: the column `line`, the position, in every row. The other way
  is to leave it out unless the formula names it.

## Consequences

- The owner's "least wanted" form is reachable from both sides: from
  the document's own formulas by brackets, and from anywhere by a
  query, without a document of its own for each line.
- Brackets add no meaning the engine does not have: they are a
  shorter spelling of `INDEX` and `FIRST(FILTER(…))`, which keeps the
  three evaluators in step.
- A query over lines may read many documents. With no index inside
  the lines, a large class pays for it, which item 12 measures.
- ADR-0116 (relations with a role) does not use these words: there a
  document names another by a pointer variable, and a class's name is
  the pointer to a document only for the lines of this record.
- Nothing here is built.
