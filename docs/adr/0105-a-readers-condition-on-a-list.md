# ADR-0105: A reader's own condition on a list

- Status: Accepted (the owner, 2027-01-01: "yes", to accepting the five built records on formulas, lists and kept values, each as it reads, with the points it had put for him to strike); built on 2026-11-30 (#312); amends ADR-0076 (item 7: the command `live` takes one more member, `where`), ADR-0075 (item 6: a list read with a condition of its reader's own is a free question as far as that condition goes), ADR-0090 (a list of totals counts the documents the condition leaves), ADR-0055 (the command `live` gains a member)
- Date: 2026-11-29

## Context

A list is a live variable whose formula is a `QUERY` (ADR-0076). The
formula says which documents the list has, and that is the same for
every reader: the invoices of this order. The reader chooses the page
of them: `order`, `limit`, `offset` and `fields`. A list is read a
page at a time, 1,000 rows when nothing is said and 10,000 at the
most.

What a reader cannot say today is "of these, only the ones that ...".
Three cases, each met in a client that shows lists:

- A person chooses a row in one list, a ticket, and a second list
  beside it should show the tickets of the same priority.
- A person types into a search box above the twenty thousand invoices
  of an order.
- An agent wants the drafts among the invoices of an order, and
  nothing else.

There are two ways to get there today, and both fall short.

| The way | What is wrong with it |
|---|---|
| read a page of the list and leave rows out in the client | the client holds one page, so every row beyond it is missed, and "no such invoice" may be false. To be right it reads the list to its end, 10,000 rows a call |
| ask `query` on the source, with the condition of the list written again by the caller | the caller has to know the formula of the list and keep the copy in step by hand; a condition that reads its document, `THIS.customer` or `REF()`, has to be made again from values read first; and the answer is documents, not the list: other columns, no headings, no totals, no table as the source |

The engine already does the work. A list is one question to the
source, the one `query` answers, with the list's condition in it
(ADR-0076, item 9). What is missing is one more condition in that
question.

The owner was shown two ways to add it on 2026-11-29: a member `where`
of the command `live`, as `query` has, or a parameter in the formula of
the list. He answered yes to the first. The second is set out below,
under "The way not taken". The items of the decision are proposed:
each is his to strike or to change.

The case, in the words of the manual's chapter on lists. Acme's
invoices point at their order; Jan and Piotr are in sales and each
reads the invoices he wrote; Ewa is in finance and reads every
invoice, and its margin, which sales may not see. The order holds the
list:

```json
{
  "name": "Order",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true, "label": "Number"},
    "customer": {"type": "text", "label": "Customer"},
    "owner":    {"type": "text", "default": "USER()"},
    "invoices": {"label": "Invoices", "mode": "live",
                 "formula": "QUERY(Invoice, {number, net, state, margin}, order = REF(), {number})"}
  },
  "states": {"initial": "open", "list": ["open", "closed"], "final": ["closed"]},
  "transitions": [{"name": "close", "from": "open", "to": "closed"}],
  "access": {
    "read": "INGROUP(\"sales\") OR INGROUP(\"finance\")",
    "create": "INGROUP(\"sales\")",
    "update": "owner = USER()",
    "delete": "FALSE",
    "transition": {"close": "owner = USER()"}
  }
}
```

Order ORD-17 has three invoices: FV-1 of 250.00 and FV-2 of 1000.00,
which Jan wrote, and FV-3 of 70.00, which Piotr wrote. FV-4 is of
another order.

## Decision

1. **The command `live` takes one more member, `where`**: a text, a
   formula, for a variable that is a list. In Go it is the field
   `Where` of `LiveRead`. Left out, or blank, the list is read as
   before. Ewa asks for the invoices of ORD-17 over 100, the largest
   first:

   ```jsonc
   {"class": "Order", "id": "ORD-17", "variable": "invoices", "where": "net > 100", "order": ["-net"], "limit": 50}
   ```

   ```jsonc
   {
     "columns": [
       {"name": "number", "type": "text", "label": "Number"},
       {"name": "net", "type": "money(2)", "label": "Net amount"},
       {"name": "state", "type": "text"},
       {"name": "margin", "type": "money(2)", "label": "Margin"}
     ],
     "rows": [
       {"id": "FV-2", "number": "FV-2", "net": "1000.00 PLN", "state": "draft", "margin": "10.00 PLN"},
       {"id": "FV-1", "number": "FV-1", "net": "250.00 PLN", "state": "draft", "margin": "10.00 PLN"}
     ],
     "more": false
   }
   ```

2. **Both conditions hold.** The list answers the rows that meet its
   own condition and the reader's. So a reader's condition narrows a
   list and never widens it: whatever Ewa writes, she gets no invoice
   of another order, and Piotr gets no invoice the read rule keeps
   from him. Why: the condition of the list is the designer's, and is
   what the list is; a reader who wants other documents asks `query`.

3. **It is one question.** The two conditions, the read rule, the
   read rights, the order, the limit and the offset are one statement
   to the store (ADR-0020). No row is read to be left out afterwards.
   So `limit`, `offset` and `more` are of the rows the condition
   leaves, and fifty out of twenty thousand are found where the
   invoices lie.

4. **It is written and bound as the `where` of `query` is, on the
   listed class** (ADR-0038). The same grammar. The same names: every
   stored variable of the listed class, whether the list shows it or
   not, its system columns, `STATE()` and `ID()`, the caller and the
   clock. The same refusals, with the same codes and the same place:
   the member `where` and the offset in the formula.

   Why not the columns of the list alone: a reader may already ask
   `query` on the listed class with any `where`, and a list shows a
   reader nothing that `query` would not, since both are compiled for
   the same caller by the same code. So holding the condition to the
   columns would close nothing, and would stop "the invoices Piotr
   wrote" on a list that does not show the owner.

5. **The read rights hold as in `query`** (ADR-0041). A variable the
   condition names counts only in the rows whose state lets the reader
   read it, so the engine never compares a value the reader may not
   see. One the reader may read in no state refuses the condition with
   `forbidden`: Jan may not ask by the margin. A content administrator
   passes with a reason, and the log of reads keeps it as it does
   today (ADR-0067).

6. **It reads nothing of the document the list belongs to.** In the
   formula of a list, `THIS.customer` is a variable of the order and
   `REF()` the pointer to it. Those are the class's to write: they
   were checked when the class was defined. In a reader's condition
   `THIS.name` is refused with `bad_formula`, and `REF()` with nothing
   in it is the listed document itself, as in a `query`. Why: a reader
   who could write `THIS.name` could learn, by narrowing, a variable of
   the order that its rights keep from them.

7. **A list of totals counts the documents the condition leaves**
   (ADR-0090). The condition is asked of each document before the
   documents are grouped: `by_owner` read with `"where": "net > 100"`
   has each person's invoices over 100. It names variables of the
   listed class, never a total.

8. **A list over a table takes a condition over the columns of the
   table** (ADR-0076, item 9). The read line of the table is asked of
   the reader first, as today; a table has no rule for each row and no
   right for each column, so the condition is held to nothing more.

9. **A variable that is one value takes none.** A figure such as
   `count`, read with a `where`, is refused with `not_allowed`, as it
   is with an `order`, a `limit`, an `offset` or `fields`.

10. **A list read with a reader's condition is a question somebody
    wrote, as far as that condition goes** (amends ADR-0075, item 6).
    ADR-0075 says a list of a document is a declared question and is
    never stopped, since the engine checked its index when the class
    was defined. A reader's condition was not there to be checked. So:

    | The list is read | An index serves the two conditions together | It is |
    |---|---|---|
    | as its formula writes it | whether or not | never stopped, as today |
    | with a `where` | yes: the pointer of the list, or a variable the reader compares | never stopped |
    | with a `where` | no | stopped after the time the database allows a free question, five seconds, and refused with `too_wide`, with the variable an index is needed on |

    A list of totals is not stopped, with a `where` or without: it
    reads what its own condition takes, and the reader's leaves it
    fewer documents to count, never more to read. A list over a table
    is not stopped either, for no question to a table is today. Read
    with a condition that no index of the table fits, it reads the
    table through to fill its page; the program that keeps the copy
    finds such a page of a large table there (ADR-0094, item 6).

11. **The declared comparison leads** (ADR-0075, item 10). A list that
    compares a pointer or a variable with its own document is asked
    through that index, whatever the reader's condition compares; the
    reader's condition is asked of the documents found there. A list
    that compares nothing with its document leaves the choice between
    its index and the reader's to the looks of that item.

12. **Both programs answer it, and the same.** The copy in the
    analytical engine (ADR-0089, item 6) is asked with both
    conditions, for a page, for totals and for the rows of a table;
    so is the store on Postgres (ADR-0104).

13. **Nothing of it is kept, and no format changes.** The class
    format, the bytecode and the layout of a database are as they
    were. The condition is the reader's text, bound each time it is
    asked against the listed class as it then is: no definition can
    break it, and it holds no definition in place.

## The way not taken: a parameter in the formula of the list

The designer would give the list a place for a value that the reader
hands over when reading it, and the command would carry the values
and no formula:

```
QUERY(Invoice, {number, net, state}, order = REF() AND state = <the reader's "state">)
```

What it would give:

- The designer says what a list can be narrowed by, and how. A reader
  cannot ask what nobody foresaw.
- Every such question is declared, so the engine could check its
  index when the class is defined, note the one no index serves
  (ADR-0075, item 5), and never need to stop one.
- Only values cross the wire. No formula of a reader's is parsed.

What it costs:

- A new word in the class format and in the formula language, a new
  shape of the command `live`, and rules for a value the reader leaves
  out: each "narrow by this, if given" is two conditions in the
  formula.
- Every list is written anew for each thing a person may narrow by. A
  search box over any column cannot be declared at all.
- A client that shows any list, and an agent, cannot narrow a list
  whose designer did not prepare it. They go back to reading pages.

The two do not shut each other out. A parameter can still be added
for the questions a designer wants declared and checked; `where` is
what `query` already is, on one more command.

## What is not built

- **A condition on a total itself**: "the people with more than two
  invoices". The reader's condition is of the documents. A function
  written in it runs over the one document, as in a `query`: there
  `SUM(net)` is the net amount of that invoice.
- **A bound on a wide question to a table.** A list over a table,
  read with a condition no index of the table fits, runs for as long
  as it takes, as a list over a table whose own condition fits none
  does today.
- **A reader's condition on a list that is kept** (ADR-0078). A kept
  list is a value of its document, read whole with the document.
- **A limit on how deep a condition nests.** Found while this was
  built, and not mended here: a `where` of about five hundred to a
  thousand nested terms, by its shape, is refused by SQLite itself and
  answers `storage`, where a refusal in words belongs. It is so on
  `query` and `count` today, and `live` inherits it. Where the limit
  is held, in the parser, which is the three evaluators', or in the
  filter, and what the number is, is a budget and a record of its own.

## Consequences

- A client that shows a list narrows it in the engine, for the
  reader, in one call. Reading pages to leave rows out is no longer
  needed, and no longer the only way.
- An agent asks a list for the rows it wants and reads no others.
- The server parses one more text a caller writes. It is the parser
  and the binder `query` uses, with the same refusals.
- A list read with a `where` can be refused with `too_wide`, which a
  list could not be before. A list read without one cannot.

## Performance

No hot path of a commit is touched. A list read without `where` goes
through the code it went through, with one more look at a text that
is empty, and a compiled question is no larger than it was.

The full bench gate of 2026-11-29, five placements and five rounds,
this change beside main, on the benchmarks that read a list or ask a
question. Time is the best placement's median; the gate passed, and no
benchmark of its set moved in allocations or in bytes.

| Benchmark | main | with this change | allocations, both |
|---|---|---|---|
| `BenchmarkLiveList`: the hundred invoices of one order, among 10,000 | 298.1 µs | 292.6 µs | 4,308 |
| `BenchmarkLiveFigure`: the sum of a column of that list | 57.88 µs | 57.28 µs | 288 |
| `BenchmarkQueryLook`: a `query` two indexes fit, with the looks into both | 143.0 µs | 140.0 µs | 1,806 |
| `BenchmarkDraftsOfOneOrder`: the drafts of one order, a `query`, in a class with every index | 140.6 µs | 138.9 µs | 678 |

None of the four differences in time is one the gate can tell from
chance. A list read with a `where` has no benchmark of its own yet:
it is the statement of the list with one more condition in it, and
what that costs is the reader's condition's to say.
