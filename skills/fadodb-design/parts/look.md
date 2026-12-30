# Look before you build

Step 2 of [the guide](../SKILL.md).

A process names things: an employee, a department, a customer, a cost
centre. Each of them is born somewhere and kept by somebody, and the
organisation needs one list of each. A class that keeps its own list of
employees beside the one the organisation already has makes two lists
that drift apart, and from then on every report is wrong in one of
them. So before you draw a state, find out what the organisation
keeps, and never keep a thing twice.

An agent that comes through `fadodb mcp` reads the short of this on
the door itself, and again on each tool that defines an app, a class,
a table or a schema
([the door for agents](../../../docs/manual/the-door-for-agents.md#what-the-door-says-of-itself)).
This part is the whole of it.

1. **List what the database has**: `list_apps`, `list_classes`,
   `list_tables` and `list_schemas`. They answer names only. An app is
   a name for the classes and tables that belong together;
   `list_classes` and `list_tables` with `"app"` answer those of one.
2. **Read every one that may be a thing the story names**:
   `get_app`, `get_class`, `get_table` and `get_schema` answer the definition,
   with its `label` and its `description`. Match by meaning, not by
   name: the story says "employee", and the table may be called
   `People`. A rule names groups: on a server, `list_groups` answers
   each group with its `label` and its `description`, what it is for
   (ADR-0086). Read them before a rule names a group with `INGROUP`,
   and ask before you name one that is not there.
3. **Ask the person, once for each thing, naming what you found.**
   Never choose in silence. Never make a second list because the first
   is awkward to use: when it lacks a column you need, ask its owner
   for the column.
4. **For a thing nothing here holds, ask three questions**: where is
   it born, who keeps it, and how do you get the list? Then:

   | The answer | What you do |
   |---|---|
   | in a class or a table of this database | read it with `LOOKUP` |
   | in another system | a table filled by an import from that system and never edited here, its `description` naming the system. Rows read where they live, the binding `external`, are not built and not to be (ADR-0094, proposed): a program outside brings them in with `import_rows`. Whether such a copy stays the way is question 1 of ADR-0060 |
   | nowhere: a spreadsheet, somebody's memory | propose a class that keeps it, with its owner's approval as its process, and define it only on the person's yes. A face for it is built by whoever builds the server's faces, and handed out by `fadodb serve` from a folder; without one, its owner works it through the commands |

5. **Write the answer down where the next agent looks**: in the
   `description` of the class or the table, as `Born: ... Owner: ...
   List: ...`. The next agent reads it in step 2 and asks nobody
   again.

The same holds for how a class looks: its `icon` and `color` belong to
the organisation, so ask before you choose them. A rule-book of the
organisation, the things it keeps and the look of its faces, kept as
documents in FadoDB, is proposed in
[ADR-0060](../../../docs/adr/0060-the-organisations-rule-book.md); until
it is decided, the descriptions are the rule-book.

## A story, looked at

The story, as a person told it: "A training request. First it asks
whether the training is for one employee or for a whole department.
The head of that department approves it, HR books it, and a cost
centre pays for it."

The database already serves a leave process. The program that runs
you tells the engine that you are `builder-agent`, an agent, and a
designer.

<!-- command: list_classes -->
```jsonc
{}
```

<!-- answer -->
```jsonc
{"classes": ["Substitution", "DesignRecord", "Leave"]}
```

`Substitution` and `DesignRecord` are the engine's own; a document of
`DesignRecord` is a plan, a decision or a note of an app (see [An
app's design](../../../docs/manual/design-records.md)). `Leave` is a
process, not a list of anything the story names. The tables:

<!-- command: list_tables -->
```jsonc
{}
```

<!-- answer -->
```jsonc
{"tables": ["People", "Departments", "SystemApps", "SystemClasses", "SystemUsers", "SystemGroups", "SystemDocuments"]}
```

The first four `System` names are the engine's own tables, in every
database: the apps, the classes, the users who sign in and the groups,
read as any table and written by nobody. `SystemDocuments` is no table:
it lists the documents of every class, for each reader the ones they may
read. A user who signs in is not an employee:
`SystemUsers` says who may call, not who works here. Nothing is called
"employee". Read the first two: the label and the description
say what a table holds, where it is born and who owns it.

<!-- command: get_table -->
```jsonc
{"name": "People"}
```

<!-- answer -->
```jsonc
{
  "table": {
    "name": "People",
    "version": 1,
    "defined": {"by": "setup", "kind": "service", "at": 1794819600},
    "design": {"proposed": 0, "confirmed": 0, "to_review": 0},
    "definition": {
      "name": "People",
      "label": "Employees",
      "description": "Everyone employed here, one row a person. Born: the HR system; the import copies it here every night at 02:00, and nobody edits it here. Owner: Anna Wolska, HR. List: this table.",
      "columns": {"login": "text", "name": "text", "department": "text"},
      "key": ["login"],
      "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"hr\")"}
    }
  }
}
```

<!-- command: get_table -->
```jsonc
{"name": "Departments"}
```

<!-- answer -->
```jsonc
{
  "table": {
    "name": "Departments",
    "version": 1,
    "defined": {"by": "setup", "kind": "service", "at": 1794819600},
    "design": {"proposed": 0, "confirmed": 0, "to_review": 0},
    "definition": {
      "name": "Departments",
      "label": "Departments",
      "description": "The departments and the head of each. Born: here; finance writes the rows. Owner: Ewa Mazur, finance. List: this table.",
      "columns": {"code": "text", "name": "text", "head": "text"},
      "key": ["code"],
      "access": {"read": "INGROUP(\"everyone\")", "write": "INGROUP(\"finance\")"}
    }
  }
}
```

What you ask, and what you are told:

<!-- what was asked -->
| The story says | You ask | The answer |
|---|---|---|
| an employee | The table People, labelled Employees, is copied every night from the HR system. Shall the request take its employees from it? | Yes. |
| a department and its head | The table Departments, kept by finance, names the head of each. Shall the request take the department and its head from it? | Yes. |
| a cost centre | Nothing here holds cost centres. Where is one born, who keeps them, and how do I get the list? | Ewa Mazur, finance: "In my spreadsheet." |

So you propose a class that keeps cost centres: anybody may propose
one, somebody from finance other than whoever proposed it approves
it, and finance closes it. Ewa says yes. Its description says where a
cost centre is born from now on.

```json
{
  "name": "CostCentre",
  "label": "Cost centre",
  "description": "Born: here, since 15 November 2026; before, in a spreadsheet of finance. Owner: finance. List: the documents in the state active.",
  "title": "name",
  "variables": {
    "name":  {"type": "text", "required": true},
    "owner": {"type": "text", "required": true}
  },
  "states": {"initial": "proposed", "list": ["proposed", "active", "closed"], "final": ["closed"]},
  "transitions": [
    {"name": "approve", "from": "proposed", "to": "active"},
    {"name": "close",   "from": "active",   "to": "closed"}
  ],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER() AND STATE() = \"proposed\"",
    "delete": "FALSE",
    "transition": {
      "approve": "INGROUP(\"finance\") AND CREATEDBY() <> USER()",
      "close":   "INGROUP(\"finance\")"
    }
  }
}
```

The request reads each thing from where it is kept: the employee's
department from `People`, the head from `Departments`, and brings,
when somebody asks for `ask`, how many active cost centres have its
number. The guard of `ask` reads that count: a guard reads its
document and never looks outside it.

```json
{
  "name": "TrainingRequest",
  "label": "Training request",
  "description": "A training for one employee or a whole department. The head of the department approves it, HR books it, a cost centre pays. Born: here. Owner: HR. List: this class.",
  "title": "training",
  "variables": {
    "training":    {"type": "text", "required": true},
    "for_whom":    {"type": "text", "values": ["employee", "department"], "required": true},
    "employee":    {"type": "text", "default": "USER()"},
    "chosen":      {"type": "text"},
    "department":  {"formula": "IF(for_whom = \"employee\", LOOKUP(People, department, login = THIS.employee), chosen)"},
    "head":        {"formula": "LOOKUP(Departments, head, code = THIS.department)"},
    "cost_centre": {"type": "text", "required": true},
    "centre_active": {"type": "number", "mode": "triggered", "on": ["before:ask"],
                    "formula": "LOOKUP(CostCentre, COUNT(id), id = THIS.cost_centre AND state = \"active\")"},
    "cost":        {"type": "money", "scale": 2, "required": true}
  },
  "states": {"initial": "draft", "list": ["draft", "asked", "approved", "booked", "refused"], "final": ["booked", "refused"]},
  "transitions": [
    {"name": "ask",     "from": "draft",    "to": "asked",
     "guard": "NOT ISBLANK(head) AND centre_active = 1"},
    {"name": "approve", "from": "asked",    "to": "approved"},
    {"name": "refuse",  "from": "asked",    "to": "refused"},
    {"name": "book",    "from": "approved", "to": "booked"}
  ],
  "access": {
    "read":   "CREATEDBY() = USER() OR head = USER() OR INGROUP(\"hr\")",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER() AND STATE() = \"draft\"",
    "delete": "FALSE",
    "transition": {
      "ask":     "CREATEDBY() = USER()",
      "approve": "head = USER() AND CREATEDBY() <> USER()",
      "refuse":  "head = USER()",
      "book":    "INGROUP(\"hr\")"
    }
  },
  "rights": {
    "asked":    {"*": {"write": "FALSE"}},
    "approved": {"*": {"write": "FALSE"}}
  }
}
```

How it went, as a test plays it: Ola asked for a negotiation course
for herself, paid by `CC-410`, and was refused with `guard_false`,
since nobody had approved that cost centre yet. Marek proposed it, Ewa
approved it, and Ola asked again. The request found her department,
Sales, in `People` and its head, Marek, in `Departments`. Marek
approved and Anna from HR booked it. No list of employees,
departments or cost centres was made twice.
