# ADR-0151: What an outside user may send, and that it sees none of the company's people

- Status: Accepted (the owner, 2027-01-01: "agreed on all eight, build it", of the eight choices this record made beyond his own words); not built yet. Amends ADR-0127 (an outside user sends the commands of a list and no other, and no answer to it names another user), ADR-0055 (a command says in the table whether an outside user may send it), ADR-0057 (`list_users` and `get_user` are not for every user), ADR-0086 (item 5: the groups are not read by every user), ADR-0092 (item 5: `SystemUsers` and `SystemGroups` are not read by everybody), ADR-0098 and ADR-0121 (an outside user reads and writes no comment), ADR-0064 (the door offers an outside caller the tools it may use)
- Date: 2027-01-01

## Context

A user marked `outside` talks to people outside the company: a voice
or chat agent that customers call, a form on the company's site
(ADR-0127). That record made its refusals plain and took the lines of
a class out of what it reads. It said nothing of the company's people.

On 2027-01-01, asked who may read the list of users in 1.0, the owner
said:

> everybody but a user marked outside. Outside users cannot see our
> employees.

The list of users is one place where an employee shows. The others
were read on main at f024b33, in the table of the commands and in the
code. Nothing was tried on a server.

| Where | What an outside user is answered today |
|---|---|
| `list_users`, `get_user` | every user: the id, the name, the e-mail address, the groups. "Every user may ask" |
| `SystemUsers`, `SystemGroups`, through `table_rows` | the same, as rows. Their read line is `TRUE` (ADR-0092, item 5) |
| `list_groups`, `get_group` | every group, with what it is for and who made it |
| `get`, `query`, `waiting` | of each document: `created_by`, `updated_by`, `state_entered_by` |
| `history`, `version`, `events`, the stream of changes | of each version and each event: `actor_id`, and whom the actor acted for |
| `comments` | every comment on a document it may read, with who wrote it. It may write one, and reject a suggestion |
| `lineage` | how a value is made, which is the formula, and who brought a value. No line of its code treats an outside caller apart |
| `flow`, `throughput`, `paths` | how the company's work runs through a class, for the documents it may read |
| `row_history` | who changed a row of a table it may read |

Two places are closed already: `refusals` refuses an outside caller,
and `definitions` leaves out who made a version (ADR-0127).

Every command that is new is open to an outside user until somebody
thinks of closing it. With 1.0 that matters more than before: what an
outside user may do can be widened in any later release, and can never
be narrowed (ADR-0150).

## Decision

1. **An outside user sends the commands of a list, and no other.** A
   command says in the engine's table whether an outside user may send
   it. One that does not say so is refused to an outside user with
   `forbidden`, before anything is read, in plain words: "This is not
   open to a caller that talks to people outside the company." A new
   command is closed to outside users until a record opens it.

2. **The list.** An outside user works with documents, and reads what
   it needs for that:

   | What for | Commands |
   |---|---|
   | making and changing documents | `create`, `create_many`, `set`, `reset`, `refresh`, `transition`, `transition_many`, `delete` |
   | reading documents | `get`, `query`, `count`, `waiting`, `transitions`, `live`, `history`, `version`, `events`, `preview`, `preview_many`, `preview_delete` |
   | hearing of changes | `wait_for_changes`, `subscribe` |
   | what a class, a table and an app are, without their lines (ADR-0127, item 4) | `list_apps`, `get_app`, `list_classes`, `get_class`, `get_bundle`, `list_schemas`, `get_schema`, `list_tables`, `get_table`, `list_words`, `get_words`, `definitions` |
   | the rows of a table | `table_rows` |
   | itself | `whoami` |

   The files of a document go with them: putting a file and reading
   one, over HTTP and as the door's tools `put_file` and `get_file`.

   The rules of each class and each table decide as before what of
   this an outside user may do. The list only says what it may ask at
   all.

3. **Everything else is closed to it.** Among what was open until now:
   the users and the groups (`list_users`, `get_user`, `list_groups`,
   `get_group`); the comments (`comment`, `comments`, `resolve`,
   `accept`, `reject`); how the work runs (`flow`, `throughput`,
   `paths`, `due`); where a value comes from (`lineage`); the history
   of a row (`row_history`); its own keys, sessions and phones, which
   an administrator keeps for it; and the door's tools `show_document`,
   `show_flow` and `guide`.

4. **No answer to an outside user names another user.** In the answers
   of the commands of item 2 the members that say who did something
   are left out: `created_by`, `updated_by` and `state_entered_by` of
   a document, and `actor_id` and whom the actor acted for, of a
   version, an event and an entry of the stream. Two are named as
   before: the caller itself, and whoever it acts for, so that an
   agent still reads what it did for a customer. What the actor was,
   a person, an agent or a service, stays.

5. **The system tables of people are closed to it.** `SystemUsers` and
   `SystemGroups` are read by everybody but an outside user, which is
   refused with `forbidden`: by `table_rows`, and by a live variable
   that reads one of them for such a reader. `SystemApps` and
   `SystemClasses` stay open to it.

6. **What a class keeps in its own variables is the class's to show.**
   A variable that holds an employee, such as the handler of a
   complaint, is read by whoever the class lets read it. A class that
   serves outsiders gives such a variable a read right an outsider
   does not pass. The guide for outside callers says so.

7. **The door offers an outside caller only the tools it may use.** An
   agent is not shown a tool that would refuse it.

8. **A test asks every command as an outside user.** It makes a
   database with people whose ids, names and e-mail addresses are
   found nowhere else, sends every command of the table as an outside
   user, and fails when a closed command answers, or when an answer of
   an open one holds one of those ids, names or addresses. A command
   added later is asked by the same test without being named in it.

## The choices in it

The owner's: that an outside user does not read the list of users,
and the rule "Outside users cannot see our employees". These eight
were the writer's, and each could have gone the other way. The owner
agreed to all eight on 2027-01-01: "agreed on all eight, build it".

1. **Closed unless a command says otherwise** (item 1). The other way:
   only the places found today are closed, and each new command is
   open to outside users until somebody closes it.
2. **The list of item 2**, each line of it. It is what the sample of
   an agent that serves customers uses, and what reading a document
   and its past needs.
3. **The comments are closed** (item 3). A note a handler writes on a
   complaint is not for the customer. The other way: a class says who
   may comment.
4. **How the work runs is closed** (item 3): `flow`, `throughput`,
   `paths`. They name nobody. They show how fast and along which paths
   the company works.
5. **Who did it is left out, and what the actor was stays** (item 4).
   The other way: the events and the past of a document are closed to
   an outside user whole.
6. **The caller and whoever it acts for are still named** (item 4).
7. **A class's own variables are the class's** (item 6). The other
   way: the engine hides from an outside user every value that holds
   the id of a user, which it cannot tell from any other text.
8. **The door shows only the open tools** (item 7).

## Consequences

- An agent that answers customers cannot be made to read out who
  works at the company, who handled a case or what was noted on it.
- An outside user can do less than on the day before this record is
  built. A program that sent one of the closed commands as an outside
  user is refused.
- A command opened to outside users later only adds. One closed later
  would break the promise of 1.0, so the list starts short.
- Every new command needs one decision more: whether an outside user
  may send it. Left out, it is closed.
- A filter may still ask by who made a document, `created_by = "..."`.
  It answers documents the caller may read, and no name. Known, and
  not closed by this record.

## What this record leaves out

- **A pass for one call**, by which the call and not the agent
  carries the right to a customer's data: after 1.0.
- **A customer who signs in as a person.** An outside user is an agent
  or a service today. What a person marked `outside` needs of its own
  passkeys and sessions is decided when there is one.

## Alternatives

- **Close the list of users and nothing else.** It is what was asked
  first. The employees would still show in every document's past, in
  the groups and in the comments.
- **A function `OUTSIDE()` for the rules of a class and a table**, so
  that each class and table closes itself. The lists of users and
  groups, the comments and the engine's own members belong to no
  class. And it leaves the choice to each designer, where the owner's
  rule is for every database.

## Performance

One test of a word on each command an outside user sends, and members
left out of an answer: no allocation more. A caller that is not
outside is answered as before. The benchmarks of the commands say so
before and after.
