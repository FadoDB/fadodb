# ADR-0151: What an outside user may send, and that it sees none of the company's people

- Status: Accepted (the owner, 2027-01-01: "agreed on all eight, build it", of the eight choices this record made beyond his own words). Built with this record on 2027-01-01 (see "Built"), with one command fewer on the list of item 2 than it names: `get_bundle`. Amends ADR-0127 (an outside user sends the commands of a list and no other, and no answer to it names another user), ADR-0055 (a command says in the table whether an outside user may send it), ADR-0057 (`list_users` and `get_user` are not for every user), ADR-0086 (item 5: the groups are not read by every user), ADR-0092 (item 5: `SystemUsers` and `SystemGroups` are not read by everybody), ADR-0098 and ADR-0121 (an outside user reads and writes no comment), ADR-0064 (the door offers an outside caller the tools it may use), ADR-0070 (the bundle of a class is not read by an outside user)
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

## Built

On 2027-01-01, in one pull request with this record: items 1 to 8.

The test of item 8 was written first, and run against the engine as it
was. It showed that the places of the table under "Context" answered an
outside user as the table says, and six more that were not read
before: `get_app`, `get_schema`, `get_words` and `list_words` said who
defined a thing; the bundle of a class held its rights with the names
of the groups; and a user's own changes named the administrator who
made it.

- **The mark and the gate.** A command has the member `Outside` in the
  engine's table, set from one list, `outsideSends`. The command layer
  refuses every other command to an outside caller before it reads the
  object: such a caller is told the same of a command it sent well and
  of one it sent badly. The refusal is kept in the log of refusals, as
  every other is. The page of commands says of each command whether an
  outside user may send it, and the OpenAPI document carries the field
  `x-fado-outside`. The list of what 1.0 promises (ADR-0150) has a
  line for each command that is open to an outside user: a command
  opened to such a user later is a line more, and one closed to it is
  a line gone, which a kept list does not let pass.
- **The store.** A Go program that calls with a principal whose
  `Outside` is set is refused by the store itself: `Users`, `GetUser`
  of anybody but itself, `Groups`, `GetGroup`, `Keys`, `UserChanges`,
  `Comment`, `CommentWith`, `Comments`, `Resolve`, `Reject`, `Accept`,
  `Lineage`, `GuardLineage`, `Flow`, `Throughput`, `Paths`, `Due`, the
  three calls that open the documents behind a number, `RowHistory`,
  and the rows of `SystemUsers` and `SystemGroups`. Everything else
  that is closed is closed at the command layer alone.
- **The members left out**, in the store, so at every door:
  `created_by`, `updated_by` and `state_entered_by` wherever a document
  is answered; `actor_id` of a version; `actor_id`, `actor_for` and
  `played_by` of an event, in `events`, in `wait_for_changes` and in
  the stream; `created_by` in `waiting`. Each is kept where it is the
  caller's own id or the id the caller acts for in that call.
- **The system tables.** `SystemUsers` and `SystemGroups` refuse an
  outside reader in the one place that asks a table's read line, so
  `table_rows` and a live value that reads one of them are refused
  alike. `SystemApps`, `SystemClasses` and the list over every class
  name nobody, and stay open; a document of that list is answered
  without who made it, as any document.
- **The door for agents.** The server keeps a second door, with the
  tools an outside caller may use, and answers such a caller through
  it. `fadodb mcp` asks the server once, when it starts, whose key it
  was given, and offers the same. A closed command called all the same
  is sent on, so that the database refuses it in its own words and
  keeps the refusal. The guide, `show_document` and `show_flow` are no
  tools of that door.
- **Tests.** Every command of the table, asked as an outside user
  through the command layer, with people whose ids, names, addresses,
  group and note are found nowhere else; the same over HTTP at a real
  server, with the stream, the door at `/mcp` and `fadodb mcp`; and
  the store's calls, with a caller inside the company answered as
  before. An open command without an object to ask it with fails the
  test.

What the record did not say, and how it is built. Each is the writer's
reading, the owner's to change:

1. **`get_bundle` is closed, though item 2 lists it.** The bundle is
   the class's lines compiled: its rights with the names of the
   groups, its guards and its formulas, which ADR-0127 keeps from an
   outside user. What is left of it without them is what `get_class`
   answers. `GET /v1/bundle` is closed with it. A bundle made for such
   a reader can be opened later, which only adds.
2. **`get_app`, `get_schema`, `get_words` and `list_words` do not say
   who defined a thing**, as `get_class`, `get_table` and `definitions`
   did not since ADR-0127. An app is answered without who may make a
   free class in it, which is a line with the names of groups.
3. **An event of the kind `commented` is not told** to an outside
   user, in `events`, in `wait_for_changes` and in the stream: the
   comments are closed to it, and the event would say that one was
   written.
4. **An event also leaves out `override` and `reason`**: the rules a
   content administrator got past, and the reason they gave, are the
   company's own words. And it leaves out `command_key` where the
   event is not the caller's own: the key of a command is its
   sender's.
5. **A user's own keys and changes are refused in the store too**
   (`Keys`, `UserChanges`): each names the administrator who made
   them. Its passkeys, phones, sessions and grants are closed at the
   command layer.
6. **The three addresses that were never for such a user answer as
   before**: the counts of the server, the package of an app and a
   blob by its hash ask for a system group, which an outside user
   cannot hold. Putting a file and reading one through its document
   stay open to it.
7. **A message that comes in through an inlet** becomes `create`,
   `set` or `transition`, all three open, as the inlet's own user.
8. **What the door says of itself is left as it is**: the words are
   made from the tools the door offers, and are not promised.
9. **The calls that take no caller answer a Go program as before**:
   `Definition`, `ListWords` and `Bundle`. The command layer leaves
   the lines and the names out of them, as ADR-0127 built it.

Measured on 2027-01-01, on the machine the record was built on, main
at f024b33 against this build, a thousand rounds each, three times: no
benchmark of a command allocates more. `Create` 53 allocations and
5,155 bytes, `Set` 126 and 7,903, `Transition` 128 and 7,827,
`Transitions` 65 and 3,448, `ExecTransition` 138, `GetParallel` 82,
`QueryLook` 1,769, `EveryNewest` 2,101, before and after;
`DoorTransition` 191, and 192 in one round of three, as it does on
main. The short gate against main passes, with no row of bytes or of
allocations changed.

Not built, and told:

- **The library of C cannot say that its caller talks to outsiders.**
  Its caller has `id`, `kind`, `groups`, `system_groups` and `today`
  (ADR-0101). A program in another language that serves outsiders in
  its own process cannot mark them, since ADR-0127.
- **A filter may ask by who made a document**, as "Consequences" says.

