# The system tables

Every database has the app `System`, the engine's own, and four tables
in it that say what the database holds: its apps, its classes, its
users and its groups. Beside them stands [the list of the documents of
every class](#the-documents-of-every-class). A formula, a page and an agent read them as they
read any [table](tables.md). Nobody writes them: the engine keeps
their rows itself, and they are what the database holds at the moment
they are read.

They are for what needs to know what the server has: a start page that
shows the apps as tiles, an expense that names its approver as a
person, an agent that looks for the people of a group before it asks
one of them.

## What there is

<!-- the tables -->
| Table | Label | One row for each | Its key |
|---|---|---|---|
| `SystemApps` | Apps | app | `name` |
| `SystemClasses` | Classes | class | `name` |
| `SystemUsers` | Users | user | `id` |
| `SystemGroups` | Groups | group | `name` |

`list_tables` lists them after the database's own tables, with
`SystemDocuments` as the last, and `list_tables` with `"app": "System"`
lists these alone. `get_table`
reads the definition of one back; the engine defined it, and
`defined.by` says `fadodb`. Of `SystemDocuments` it answers the columns,
and `predefined`: it is part of the engine, and no version of it is
kept.

## The columns

<!-- the columns -->
| Table | Column | Type | What it holds |
|---|---|---|---|
| `SystemApps` | `name` | text | the name of the app |
| `SystemApps` | `label` | text | its label |
| `SystemApps` | `description` | text | its description |
| `SystemApps` | `icon` | text | its icon, a face's to draw |
| `SystemApps` | `color` | text | its colour, a face's to draw |
| `SystemApps` | `version` | int | the version of its definition |
| `SystemApps` | `created_at` | datetime | when it was first defined |
| `SystemApps` | `updated_at` | datetime | when its last version was defined |
| `SystemClasses` | `name` | text | the name of the class |
| `SystemClasses` | `app` | text | the app it belongs to; blank for none |
| `SystemClasses` | `label` | text | its label |
| `SystemClasses` | `description` | text | its description |
| `SystemClasses` | `version` | int | the version of its definition |
| `SystemClasses` | `created_at` | datetime | when it was first defined |
| `SystemClasses` | `updated_at` | datetime | when its last version was defined |
| `SystemUsers` | `id` | text | the id of the user, which `USER()` answers |
| `SystemUsers` | `kind` | text | `person`, `agent` or `service` |
| `SystemUsers` | `name` | text | how a screen shows the user |
| `SystemUsers` | `email` | text | a person's company e-mail; blank for none |
| `SystemUsers` | `groups` | json | the user's groups, a list of names |
| `SystemUsers` | `system_groups` | json | the system groups the user is in |
| `SystemUsers` | `disabled` | bool | `TRUE` for a user who may no longer call |
| `SystemUsers` | `created_at` | datetime | when the user was made |
| `SystemUsers` | `updated_at` | datetime | when the user was last changed |
| `SystemGroups` | `name` | text | the name `INGROUP` names |
| `SystemGroups` | `label` | text | its label |
| `SystemGroups` | `description` | text | what it is for |
| `SystemGroups` | `members` | int | how many users are in it, disabled ones too |
| `SystemGroups` | `created_at` | datetime | when its record was made |
| `SystemGroups` | `updated_at` | datetime | when it was last changed |

The rows are the ones the commands answer: `list_apps` and `get_app`,
`list_classes` and `get_class`, `list_users`, `list_groups`. A user
who is disabled is a row of `SystemUsers`, as `list_users` lists them.
A group is a row of `SystemGroups` once it has its record (see
[Naming the caller](naming-the-caller.md)); the system groups are
not.

## Reading them

At Acme, Olga administers the server, Dan designs the classes, Ann
files expenses and Marek approves them. Marek is in the group
`approvers`. Dan wants each expense to say who approves it by name,
not by an id, and the start page to show the apps.

<!-- the expense -->
```json
{
  "name": "Expense",
  "label": "Expense",
  "variables": {
    "amount":        {"type": "money(2)", "required": true, "label": "Amount"},
    "approver":      {"type": "text", "required": true, "label": "Approver",
                      "description": "The id of the user who approves the expense."},
    "approver_name": {"type": "text", "mode": "live", "label": "Approver's name",
                      "formula": "LOOKUP(SystemUsers, name, id = THIS.approver)"},
    "approvers":     {"type": "int", "mode": "live", "label": "Approvers in the company",
                      "formula": "LOOKUP(SystemGroups, members, name = \"approvers\")"}
  },
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "submit", "from": "draft", "to": "submitted"},
    {"name": "approve", "from": "submitted", "to": "approved", "guard": "USER() = approver"}
  ],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}
}
```

<!-- the start page -->
```json
{
  "name": "Start",
  "label": "Start page",
  "variables": {
    "apps": {"mode": "live", "label": "Apps",
             "formula": "QUERY(SystemApps, {name, label, icon}, name <> \"System\", {label})"}
  },
  "states": {"initial": "shown", "list": ["shown"]},
  "access": {"read": "TRUE", "create": "TRUE", "update": "FALSE", "delete": "FALSE"}
}
```

What happens:

<!-- what happens -->
| Step | Who | What | What the database answers |
|---|---|---|---|
| 1 | Olga | makes Ann (`clerks`) and Marek Nowak (`approvers`) | two rows of `SystemUsers`; `SystemGroups` has `approvers` with 1 member and `clerks` with 1 |
| 2 | Ann | files an expense of 120.00 PLN with `approver` `marek` | `approver_name` is `Marek Nowak`, `approvers` is 1 |
| 3 | Olga | changes Marek's name to Marek Nowak-Lis | the next reading of the expense says `Marek Nowak-Lis` |
| 4 | Olga | puts Ann into `approvers` as well | `approvers` is 2 |
| 5 | Dan | defines the apps Expenses and Helpdesk | the start page lists Expenses and Helpdesk, by their labels, without System |

- **A value is read when the formula is worked out.** The two
  variables of the expense are `live`, so they are worked out each
  time the document is read: step 3 shows the new name at once. A
  variable worked out in a commit keeps what the table said at that
  commit, as a value from any table does; the next commit of the
  document reads the table again.
- **No row is kept from before.** A small table of the database's own
  is kept in memory for the formulas that read it (see
  [how fast a lookup is](tables.md#how-fast-a-lookup-is)); a system
  table never is, so a formula never reads a user who is gone or a
  name that was changed.
- **Everybody of the company may read them**, as `list_users` and
  `list_groups` answer everybody of the company: the read rule of each
  is `TRUE`.
- **A user that talks to people outside the company reads neither
  `SystemUsers` nor `SystemGroups`**
  ([ADR-0151](../adr/0151-what-an-outside-user-may-send-and-that-it-sees-none-of-the-companys-people.md)).
  To a user marked `outside` their rows are refused with `forbidden`,
  as `list_users` and `list_groups` are, and so is a live variable
  that reads one of them for such a reader. A value a commit worked
  out from them and the document keeps is the class's own, to show or
  to hide with a read right. The other system tables name nobody, and
  stay open to it.

## The documents of every class

`SystemDocuments` is the documents of every class at once. A start page
that shows what somebody started, or how much is not finished, asks one
list and not one for each class, and stays right when a class is added.

It stands among the system tables, and is no table: what it holds
depends on who reads it. **Each reader gets the documents the read rule
of each class lets them read**, as in a [list over one
class](lists.md). It holds the classes that have states, without the
engine's own and those of the app `System`.

<!-- the columns of SystemDocuments -->
| Column | Type | What it holds |
|---|---|---|
| `class` | text | the class of the document |
| `app` | text | the app its class belongs to; blank for none |
| `id` | text | its id |
| `title` | text | its title |
| `state` | text | the state it is in |
| `finished` | bool | `TRUE` when that state is a final one of its class |
| `version` | number | its version |
| `created_at` | datetime | when it was made |
| `created_by` | text | the id of the user who made it |
| `updated_at` | datetime | when it was last changed |
| `updated_by` | text | who changed it last |
| `state_entered_at` | datetime | when it came to its state |
| `state_entered_by` | text | who brought it there |

A condition reads them by these names or by their functions, as
`CREATEDBY()` and `STATE()`. The variables of a class are not among
them: a list of expenses with their amounts is a list over Expense.

At Acme a second class, a leave, is read by whoever asked for it and by
the approvers:

<!-- the leave -->
```json
{
  "name": "Leave",
  "label": "Leave",
  "title": "days",
  "variables": {
    "days": {"type": "text", "required": true, "label": "Days"}
  },
  "states": {"initial": "asked", "list": ["asked", "granted", "refused"], "final": ["granted", "refused"]},
  "transitions": [
    {"name": "grant", "from": "asked", "to": "granted"},
    {"name": "refuse", "from": "asked", "to": "refused"}
  ],
  "access": {"read": "CREATEDBY() = USER() OR INGROUP(\"approvers\")", "create": "TRUE", "update": "FALSE", "delete": "FALSE",
             "transition": {"grant": "INGROUP(\"approvers\")", "refuse": "INGROUP(\"approvers\")"}}
}
```

And Dan makes a page with two lists over every class. The page itself
keeps nothing, so its class has [no
states](live-variables.md#a-class-that-keeps-nothing):

<!-- the desk -->
```json
{
  "name": "Desk",
  "label": "Desk",
  "variables": {
    "started": {"mode": "live", "label": "Started by me",
                "formula": "QUERY(SystemDocuments, {title, class, state, created_at}, CREATEDBY() = USER(), {-created_at})"},
    "open":    {"mode": "live", "label": "Not finished",
                "formula": "QUERY(SystemDocuments, {class, COUNT(id)}, NOT finished)"}
  },
  "access": {"read": "TRUE", "create": "FALSE", "update": "FALSE", "delete": "FALSE"}
}
```

What happens:

<!-- what the desk shows -->
| Step | Who | What | What the desk shows |
|---|---|---|---|
| 1 | Ann | asks for a leave of `3 to 7 August` | `started` for Ann: her leave, then her expense |
| 2 | Marek | opens the desk | `started`: nothing; `open`: 1 Expense, 1 Leave |
| 3 | Piotr | opens the desk; he is in no group | `open`: 1 Expense. Ann's leave is not his to read, so it is not counted either |
| 4 | Marek | grants the leave | `open` for Marek: 1 Expense |

The commands `query` and `count` take the name where they take a
class, for a caller who has no class to ask through, such as an agent.
Ann asks what she started and is not finished:

<!-- the question -->
```jsonc
{"class": "SystemDocuments", "where": "NOT finished AND CREATEDBY() = USER()", "order": ["-created_at"], "limit": 20}
```

Each document in the answer says its class, and `app` and `finished`
are its values.

- **It stands in a live variable alone.** A variable that is kept, a
  guard, a rule and an access rule that name it are refused when the
  class is defined: what they decide may not depend on who looks.
- **It is quick.** It is one question to the store, and each class
  answers from its own indexes. The newest 50 of 150,000 documents in
  100 classes take about 6 ms, and a condition no index serves, which
  looks at all of them, about 35 ms.
- **A question no index serves is stopped** after the time the
  database allows, with `too_wide`, as one over a class is; a list its
  designer wrote is not.
- **A content administrator who gives a reason** reads past the rules,
  and the log of reads keeps what was seen so, class by class.

## What is refused

<!-- what is refused -->
| What | Refused with |
|---|---|
| `import_rows` or `delete_rows` on a system table, a content administrator's too | `read_only` |
| `remove_table` of a system table | `read_only` |
| a rule whose `table.insert`, `table.update` or `table.delete` names a system table | `not_allowed`, when the class is defined |
| a triggered variable that lists `table:SystemUsers`, or any system table | `not_supported`, when the class is defined |
| a table or a class named `SystemApps`, `SystemClasses`, `SystemUsers`, `SystemGroups` or `SystemDocuments` | `reserved_name` |
| `SystemDocuments` in a variable that is kept, a guard, a rule or an access rule | `not_allowed`, when the class is defined |
| `table_rows`, `import_rows`, `delete_rows` or `remove_table` on `SystemDocuments` | `not_supported` |

To change what a system table says, change what it shows: `define_app`,
`define_class`, `create_user`, `set_user`, `create_group`,
`set_group`. The app `System` is defined as any app is: a designer may
give it other words with `define_app`; its name and its tables stay
the engine's.

A database made before the engine had system tables gets them the
first time it is opened. One where a designer made an app `System`
keeps it with its words. One whose own table or class took the name of
a system table keeps it, and that system table is left out of it. So it
is with `SystemDocuments`.

## Not here yet

- A value kept by a triggered variable that follows a system table,
  `table:SystemUsers`: refused for now.
- The lineage of a value worked out of `SystemDocuments`.
- Tables of the other things a database holds: schemas, tables,
  actions, inlets.
- Whether an app is `hidden`, shown to designers only.
