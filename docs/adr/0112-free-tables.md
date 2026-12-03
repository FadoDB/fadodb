# ADR-0112: Free tables: people make tables in an app, and the app says who may

- Status: Proposed; nothing built. Amends ADR-0077 (the app gains `tables`, and decides who may do what with its free tables), ADR-0079 (a free table names its app, always), ADR-0051 (a free table asks the app's rights in place of its own two lines, and a person the app lets through defines one without being a designer), ADR-0016 and ADR-0037 (a column may be `autonumber`, a list, a file, a person, a group or a pointer to a row, and may say `required` and `values`), ADR-0084 (a column renamed with its values; a column made required, or given its values, in a table that holds rows), ADR-0099 (a free table always keeps the history of its rows), ADR-0055 (`import_rows` answers the numbers it gave, `table_rows` answers who made and changed a row, `list_tables` takes `free`)
- Date: 2026-12-03

## Context

On 2026-12-01 the owner asked for a "free table mode": tables that
people make and fill themselves, and that the app opens to them. "It
will be FadoDB's internal Airtable." His reason: "for people to create
quick lists in those tables rather than in excel and share them with
others. Apps can use those tables." He asked for Airtable's kinds of
columns: file, image, url, user, users, user group. And he ruled three
points the same day:

- "1. yes": in free mode the app's groups decide. A free table has no
  access lines of its own.
- "2. yes": the person who made a table may share it with chosen
  people and groups, which only narrows who sees it.
- "3. yes": only the person who made a table, and designers, change its
  columns and remove it.

Today only a designer defines a table (ADR-0051). One `write` line
covers adding, changing and removing a row. The app decides nothing
(ADR-0077). A column holds one simple value. A person types the key of
every row, and the key never changes.

The stateless app is already built in Studio (its record 0018). A
person opens a row of a table in a form, in a drawer or a dialog, and
adds, changes and removes rows on the people's page. That needs no
change to the engine. This record is the engine's part: people make
the tables.

The case. The app **Sales**. Ann and Jan are in the group `sales`, Olga
is in `sales_leads`, and Dan is in neither.

1. Ann keeps her trade fairs for 2027 in an Excel file that she mails
   around. Instead she presses **New table** on Sales's home page, and
   makes "Trade fairs 2027" with the columns Fair, City, Starts, Stand
   (none, shared or own), Who goes (people), Budget and Files. She
   types six fairs, and never types a number for a row.
2. Jan sees the table at once and adds a seventh fair. He adds a
   column, Hotel, which the engine takes although the table holds rows.
3. Olga removes a fair that was cancelled. Ann cannot remove a row,
   because removing is Olga's group's.
4. Dan reads the table, because `everyone` reads, and changes nothing.
5. Later a designer makes the class `TravelRequest` read the table with
   `LOOKUP(TradeFairs, …)`. From then on the engine protects what the
   class uses: Ann cannot remove Starts, and the table cannot be
   removed while the class reads it. She can still add columns.
6. An agent working for Ann does all the same, with Ann's groups and
   nothing more.

## Decision

1. **The app says who may do what with its free tables**, in a block
   `tables` of its definition. A designer sets it with `define_app`,
   as today:

   ```json
   {
     "name": "Sales",
     "label": "Sales",
     "description": "Customers, offers and trade fairs.",
     "tables": {
       "define": ["sales"],
       "read":   ["everyone"],
       "create": ["sales"],
       "update": ["sales"],
       "delete": ["sales_leads"]
     }
   }
   ```

   | Word | Who it lets through |
   |---|---|
   | `define` | who may make a free table in the app |
   | `read` | who sees the rows of its free tables |
   | `create` | who adds a row |
   | `update` | who changes a row |
   | `delete` | who removes a row |

   Each is a list of groups, or a formula, the two forms a right of a
   class takes. A formula is a condition over the caller and the
   clock, as a line of a table's `access` is: one that reads a column,
   a table or a document is refused, `bad_formula`. A word left out
   lets nobody through, as in a class, and an app without `tables` has
   no free tables. The block is about free tables only. A designer's
   table keeps its own lines, in the same app.

2. **A free table says `"free": true`, names its app, and has no
   `access`.** The app's rights decide for it. A free table with
   `access` is refused, `not_allowed` at `/access`. A free table
   without an app is refused, `missing` at `/app`, and one in the app
   `System` is refused, `not_allowed` at `/app`. A designer may make a
   free table a designer's table by its next version, without `free`
   and with `access`, and back again. The rows and their history stay,
   as when a table changes its app.

   Ann's table, as the engine keeps it. Studio writes it for her:

   ```json
   {
     "name": "TradeFairs",
     "app": "Sales",
     "label": "Trade fairs 2027",
     "free": true,
     "columns": {
       "id":     {"type": "autonumber", "label": "No."},
       "fair":   {"type": "text", "label": "Fair", "required": true},
       "city":   {"type": "text", "label": "City"},
       "starts": {"type": "date", "label": "Starts"},
       "stand":  {"type": "text", "label": "Stand", "values": ["none", "shared", "own"]},
       "who":    {"type": "array<user>", "label": "Who goes"},
       "budget": {"type": "money", "label": "Budget"},
       "files":  {"type": "rows", "schema": "File", "label": "Offer and floor plan"}
     },
     "key": ["id"]
   }
   ```

3. **Whoever the app's `define` lets through may make a free table**,
   with `define_table`, without being a designer. A table with `access`
   still needs the system group `designers`, and refuses anybody else
   with `forbidden` at `/system/designers`, as today. **The maker** is
   the one who defined the first version, or the person an agent acted
   for when it made the table. `get_table` answers the maker's id under
   `maker`. A name a table or a class has already is refused,
   `duplicate` at `/name`, unless it is a free table the caller may
   change by item 4, or the caller is a designer: then the definition
   is the table's next version, as today.

4. **The maker and designers change a free table's columns, and remove
   it** ("3. yes"). The maker may do so while the app's `define` still
   lets them through. Anybody else is refused, `forbidden` at
   `/system/designers`, and the hint names the maker. Every rule of
   changing and removing a table still holds (ADR-0080, ADR-0084): a
   class that reads or writes the table protects what it uses.

5. **Adding, changing and removing a row are told apart** on a free
   table.
   - `import_rows` asks `create` for a row whose key the table does not
     have, and `update` for a row whose key it has. A row brought again
     as it was is no change, and asks nothing. With `replace`, every
     row it removes asks `delete`.
   - `delete_rows` asks `delete`.
   - A rule's `table.insert`, `table.update` and `table.delete` ask
     `create`, `update` and `delete`, as the person whose commit queued
     the action.
   - Reading the rows and their history asks `read`. A formula asks no
     line, as today.

   A refusal names the line and the first row it stops, as
   `forbidden` at `/tables/delete` for `TradeFairs[3]`. An import
   stays all or nothing. Since a line reads only the caller and the
   clock, it is asked once for a call, not once for a row. A content
   administrator passes the lines with a reason, as for every table.
   A designer's table keeps its one `write` line.

6. **`autonumber`: a key the engine numbers itself** (Airtable's word).
   It is a whole number, and the column is the table's whole key.
   Anywhere else it is refused, `not_allowed` at the column. A row sent
   without its number gets the next one: one more than the largest the
   table ever held, so that a number is never given twice, even after
   its row was removed. `import_rows` answers the numbers it gave under
   `numbered`, in the order of the rows that had none. A row sent with
   its number is added or replaces a row, as any key does, so that an
   app imported with its rows keeps its numbers (ADR-0108). **A free
   table's key is always one autonumber column.** A free table that
   gives no key and no column `id` gets
   `"id": {"type": "autonumber", "label": "No."}` and `"key": ["id"]`,
   and the answer shows them. A free table with any other key is
   refused, `not_allowed` at `/key`. A designer's table may use
   `autonumber` too.

7. **`required` and `values` on a column**, the class's two words, as
   the class means them. A row without a value for a required column
   is refused, `required`, at the row and the column. A text that is
   not among the `values` is refused, `bad_value`, and in an
   `array<text>` each item is checked. They hold for a person and an
   agent alike, in every import and every rule. A version that makes a
   column required while a row has no value in it, or gives `values`
   that leave out a value a row has, is refused, `bad_value`, naming the
   column and the first row. The history of the rows keeps the past as
   it was.

8. **Who made a row and who last changed it, and when**, answered
   beside each row when asked (Airtable's Created by, Created time,
   Last modified by and Last modified time). `table_rows` with
   `"who": true` answers each row with `made` and `changed`, each the
   `at`, `by`, `by_kind` and `for` that `row_history` gives. It is read
   from the history of the rows, so nothing new is stored. **A free
   table always keeps the history of its rows:** `"history": false` on
   a free table is refused, `not_allowed` at `/history`. A designer's
   table that keeps no history answers `changed` alone.

9. **New column types.** The class's words wherever the class has
   them:

   | Type | Holds | Written in a row as |
   |---|---|---|
   | `{"type": "object", "schema": "File"}` | one file, by its facts, as on a class | `{"hash": "d694…", "name": "plan.pdf", "media_type": "application/pdf", "size": 24}` |
   | `{"type": "rows", "schema": "File"}` | several files | a list of their facts |
   | `array<text>`, `array<number>` and so on | a list of values of one simple type; with `values`, a multiple choice | `["own", "shared"]` |
   | `user` | one person: the id of a user the database keeps | `"ann"` |
   | `array<user>` | several people | `["ann", "jan"]` |
   | `group` | a group the database keeps | `"sales"` |
   | `{"type": "ref", "table": "Customers"}` | a pointer to a row of another table, whose key is one column | `"Customers:17"` |

   - **A file is checked as on a class:** facts the engine keeps no
     bytes of are refused, `unknown_blob`. Whoever may read the rows
     opens the bytes. A picture is a file. Studio shows it as a
     picture.
   - **A person and a group are checked when they are set:** a user
     the database does not keep, or one who is disabled, is refused,
     `unknown_user`, and a group it does not keep is refused,
     `unknown_group`. A database whose program names its callers itself
     and keeps no users takes any id, as `USER()` does. A formula reads
     a person as a text, which compares with `USER()`, and people as a
     list of texts.
   - **A pointer to a row is checked when it is set:** the row must be
     there and the caller must be able to read that table. Otherwise
     it is refused, `unknown_row`. A row that rows of another table
     point at is not removed: the removal is refused, `not_allowed`,
     naming the table that points at it and how many rows do.
   - None of these types may stand in a key. Each is kept as a class
     keeps it, and SQL reads a list or a file as JSON.

   The manual's "a column cannot hold a list, rows or an object" holds
   still for every other list, rows and object.

10. **Renaming a column with its values.** A column of the next version
    says what it was called, with `was`:

    ```json
    "town": {"type": "text", "label": "City", "was": "city"}
    ```

    Its values and their history are carried over. A class whose
    formula names the old name refuses the version, `not_allowed`,
    naming the class, as a removed column does. The same definition
    sent again changes nothing: a `was` that names a column the table
    no longer has, where the column already has its new name, is
    passed over. A `was` that names neither is refused,
    `unknown_variable`. A column of the key keeps its name, as the key
    does (`not_supported`). The maker or a designer renames a free
    table's column. A designer renames a designer's table's columns.

11. **Sharing one table** ("2. yes"). A free table may say
    `"shared"`: a list of groups, or a formula over the caller and the
    clock, the forms of item 1:

    ```json
    "shared": "USER() = \"jan\" OR USER() = \"olga\""
    ```

    It only narrows: a caller reads, adds, changes or removes a row
    when the app's line and `shared` both let them through. The maker
    always passes `shared`, and the app's lines still hold for the
    maker too. A table with no `shared` is the whole app's. The maker or
    a designer sets it by the table's next version, which is taken
    whatever rows the table holds, as a change of its app is.

12. **The free tables a caller may read.** `list_tables` with
    `"free": true` answers the free tables whose rows the caller may
    read, by the app's `read` and the table's `shared`: those of the
    app it names, or of every app. This is what Studio's home pages
    show as the tables of an app. Without `free`, `list_tables` answers
    as today.

## Later

- After 1.0, the owner's word: calculated columns, star tables for
  analytics, trees of master data, and a visual star creator.
- A variable of a class that points at a row of a table. Item 9 gives
  a pointer to a row to a column only.
- Rights for single rows or single columns.
- Functions that read who made a row and when in a formula.
- A barcode scanned into a column, and a button in a row.
- Splitting a designer's table's `write` line into three. Nobody has
  asked for it.

## Consequences

- People make tables in an app without a designer, and an agent does
  it for them with their groups. A designer says once for each app who
  may. A designer who takes `tables` away from an app shuts its free
  tables. Their rows stay, and a content administrator reads them with
  a reason.
- A free table is an ordinary table to a class: `LOOKUP` and `QUERY`
  read it, a rule writes it, and the engine protects what a class uses.
- Studio's part is its own record: the New table button a designer
  places, the tables of an app on a home page, the page of a free
  table, and the column kinds for the new types.
- An app exported with its free tables (ADR-0108) carries `tables`,
  `free` and `shared`. On the other database the maker is the person
  who imports it, because users never travel.
- The definition of a shared table is open to every caller, as every
  definition is. Dan can learn that a table "Trade fairs 2027" is
  there, and what its columns are, but not its rows.
- `import_rows` asks up to three lines in place of one, each once for
  the call. No hot path changes.
