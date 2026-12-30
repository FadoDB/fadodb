# Free classes

Defining a class is a designer's work, for a reason. A formula that is
kept reads other documents and tables with the engine's eyes, past
every rule of who may. So whoever may define a class can read any
document through it, and a designer sees no document
([Who may](notions/who-may.md#the-people-who-run-the-database)).

A **free class** is a class that a person makes in an app without
being a designer. The app says who may. The class is held to the one
way of reading that is safe whoever wrote it: it asks for its reader,
keeps nothing it asked, and does not act.

It is for a page of questions nobody designed: what outside services
cost by month, which orders of mine wait. A person asks an agent, the
agent writes the class for them, and the answer stays.

This chapter is the reference for free classes. A test defines what
stands here and plays it on each push.

## The app says who may

Dan is a designer at Acme. He lets the group `controlling` make free
classes in the app for finance:

<!-- an app -->
```json
{
  "name": "Finance",
  "label": "Finance",
  "description": "The ledger, what is owed and what is paid.",
  "classes": {
    "define": ["controlling"]
  }
}
```

| Word | Who it lets through |
|---|---|
| `classes.define` | who may make a free class in the app |

It is a list of groups, or a condition over the caller and the clock,
written as text:

```jsonc
"classes": {"define": "INGROUP(\"controlling\") AND USERKIND() = \"agent\""}
```

That line keeps the making for agents that work for people of
`controlling`. A condition reads no column, no table and no document:
one that does is refused with `bad_formula`. A line left out lets
nobody through, and an app without `classes` has no free classes. The
line says nothing about a designer's class.

## The classes

The ledger lines are a designer's class. Accounting and controlling
read them.

```json
{
  "name": "Posting",
  "app": "Finance",
  "label": "Ledger line",
  "description": "One line of the ledger: an amount on one side of an account, in a month.",
  "title": "account & \" \" & period",
  "variables": {
    "entity":  {"type": "text", "required": true, "label": "Company", "description": "The company whose books the line is in."},
    "account": {"type": "text", "required": true, "label": "Account", "description": "The account the line is on."},
    "side":    {"type": "text", "values": ["debit", "credit"], "label": "Side", "description": "The side of the account."},
    "period":  {"type": "text", "label": "Month", "description": "The month the line belongs to, as 2026-12."},
    "amount":  {"type": "money", "scale": 2, "label": "Amount", "description": "The amount of the line."}
  },
  "states": {"initial": "posted", "list": ["posted"], "descriptions": {"posted": "The line is in the books."}},
  "access": {
    "read":   "INGROUP(\"accounting\") OR INGROUP(\"controlling\")",
    "create": "INGROUP(\"accounting\")",
    "update": "FALSE",
    "delete": "FALSE"
  }
}
```

What people are paid is a designer's class too. Everybody reads a
document of it. Accounting alone reads the salary. The bonus is
everybody's to read while the document is open, and accounting's once
it is closed.

```json
{
  "name": "Pay",
  "app": "Finance",
  "label": "Pay",
  "description": "What one person is paid.",
  "title": "who",
  "variables": {
    "who":    {"type": "text", "required": true, "label": "Who", "description": "The person."},
    "dept":   {"type": "text", "label": "Department", "description": "The department the person works in."},
    "salary": {"type": "number", "label": "Salary", "description": "What the person is paid in a month."},
    "bonus":  {"type": "number", "label": "Bonus", "description": "The bonus of the year."}
  },
  "states": {"initial": "open", "list": ["open", "closed"], "descriptions": {"open": "The year runs.", "closed": "The year is closed."}},
  "transitions": [{"name": "close", "from": "open", "to": "closed", "label": "Close", "description": "Accounting closes the year."}],
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"accounting\")",
    "update": "INGROUP(\"accounting\")",
    "delete": "FALSE"
  },
  "rights": {
    "*":    {"salary": {"read": ["accounting"]}, "bonus": {"read": ["accounting"]}},
    "open": {"salary": {"read": ["accounting"]}, "bonus": {"read": "INGROUP(\"everyone\")"}}
  }
}
```

Ann is in `controlling`. She asks her agent what outside services cost
Acme, month by month. Nobody designed such a page, so the agent writes
a free class for her:

```json
{
  "name": "ServicesByMonth",
  "app": "Finance",
  "free": true,
  "label": "Outside services by month",
  "description": "What outside services cost one company, month by month. Ann asked her agent for it.",
  "title": "\"Outside services of \" & entity",
  "variables": {
    "owner":    {"type": "text", "default": "IF(ACTINGFOR() <> \"\", ACTINGFOR(), USER())", "index": true, "label": "Whose it is",
                 "description": "The person the page was made for: whoever made it, or the person an agent made it for."},
    "entity":   {"type": "text", "required": true, "label": "Company",
                 "description": "The company whose ledger is read, typed by whoever makes the page."},
    "account":  {"type": "text", "default": "\"403\"", "label": "Account",
                 "description": "The account of outside services, typed by whoever makes the page."},
    "by_month": {"mode": "live", "label": "By month",
                 "description": "The debits on the account, added up for each month.",
                 "formula": "QUERY(Posting, {period, SUM(amount)}, entity = THIS.entity AND account = THIS.account AND side = \"debit\", {period})"},
    "total":    {"mode": "live", "label": "In all",
                 "description": "The debits on the account, added up.",
                 "formula": "LOOKUP(Posting, SUM(amount), entity = THIS.entity AND account = THIS.account AND side = \"debit\")"}
  },
  "states": {"initial": "kept", "list": ["kept"], "descriptions": {"kept": "The page stands."}},
  "access": {
    "read":   "owner = USER() OR owner = ACTINGFOR()",
    "create": "INGROUP(\"controlling\")",
    "update": "owner = USER() OR owner = ACTINGFOR()",
    "delete": "owner = USER() OR owner = ACTINGFOR()"
  }
}
```

| Word | Meaning |
|---|---|
| `free` | `true`: the class is a free class |
| `app` | the app it is made in, which says who may. A free class always names one |

- **`entity` and `account` are typed** by whoever makes a document of
  the page.
- **`by_month` and `total` are live**: each is worked out for whoever
  reads it, when they read it, and kept nowhere
  ([Live variables](live-variables.md)).
- **`owner` is Ann**, also when her agent made the document: its
  default takes the person an agent acts for. The lines let the owner
  through, and whoever acts for her.
- **The class says who may read, make, change and delete its
  documents**, with its own `access` and `rights`, as every class does.

## The story

The ledger of Acme has three debits on account 403: 100.00 PLN in
November 2026, and 250.00 PLN and 50.00 PLN in December. Bob is in
`purchasing` and Ewa in `accounting`. Carl is in `controlling`, as Ann
is.

<!-- the story -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | an agent that works for Ann | defines `ServicesByMonth` | allowed |
| 2 | the same agent | makes its document for `acme` | allowed |
| 3 | Ann | reads `total` | 400.00 PLN |
| 4 | Bob | reads `total` | `unknown_document` |
| 5 | Ann | defines the next version, which everybody may read | allowed |
| 6 | Bob | reads `total` | blank |
| 7 | Ewa | reads `total` | 400.00 PLN |
| 8 | Bob | defines a free class in Finance | `forbidden` at `/classes/define` |
| 9 | Carl | defines the next version of Ann's class | `forbidden` at `/system/designers` |
| 10 | Ann | defines a class that is not free | `forbidden` at `/system/designers` |
| 11 | Ann | defines a free class under the name `Posting` | `duplicate` at `/name` |
| 12 | Dan | defines the next version of Ann's class without `free` | allowed |
| 13 | Ann | defines the next version of that class | `duplicate` at `/name` |

- **Step 1: the maker is Ann.** The maker of a free class is whoever
  defined its first version, or the person an agent acted for when it
  did.
- **Step 6: Bob reads the page and sees nothing.** He may read no
  ledger line, so the total of the lines he may read is blank. It does
  not matter who opens a free class's page: each reader gets their own
  figures, or nothing.
- **Step 9: only its maker and the designers change a free class.**
  Carl may make free classes in Finance, and this one is not his. The
  hint of the refusal names Ann.
- **Step 12: a designer takes it.** By its next version without `free`
  it is a designer's class of Finance. That is how a page one person
  made becomes part of the app for everybody. From then on it may hold
  what any class holds, and only designers change it. A designer may
  make it free again the same way, and it is then its maker's again.

## What a free class may hold

A lookup or a list stands in a live variable, and nowhere else:

| Place | A lookup or a list, in a designer's class | In a free class |
|---|---|---|
| a live variable | yes, for the reader | yes, for the reader |
| a computed variable, a default | yes | no |
| a triggered variable, a list that is kept | yes | no |
| the guard of a transition with a name | yes, of the documents that name this one | no |
| `create`, `update`, `delete` and the line of a transition under `access`; a right to write | yes | no |
| a rule | yes | a free class has no rules |

Everything else a class may say, a free class may say: inputs of every
type with their `required`, `default`, `values`, `min`, `max` and
`choices`, computed and triggered variables over the document, the
caller and the clock, a `title`, `sections`, `states`, `transitions`
with their guards and their timers, `access`, `rights`, `deleting`,
`in_person`, and what the class says to people. A free class may also
have no states: it then keeps no document, and is asked on values
given with the call
([A class that keeps nothing](live-variables.md#a-class-that-keeps-nothing)).

Each of these is refused when the class is defined, with the place,
whoever defines it:

<!-- what a free class may not hold -->
| Written in a free class | Refused with | At |
|---|---|---|
| no `app` | `missing` | `/app` |
| the app `System` | `not_allowed` | `/app` |
| `rules` | `not_allowed` | `/rules` |
| `design_of` | `not_allowed` | `/design_of` |
| a computed variable that looks in a table | `not_allowed` | `/variables/kept_rate/formula` |
| a triggered variable that looks at a class | `not_allowed` | `/variables/kept_total/formula` |
| a list that is kept | `not_allowed` | `/variables/kept_lines/formula` |
| a default that looks in a table | `not_allowed` | `/variables/first_rate/default` |
| the trigger `table:Rates` | `not_allowed` | `/variables/kept_rate/on/1` |
| a pointer that says nothing of deleting | `not_allowed` | `/variables/about/on_delete` |
| a pointer that says `block` | `not_allowed` | `/variables/about/on_delete` |
| a pointer in the lines that says nothing of deleting | `not_allowed` | `/variables/notes/schema` |
| a guard that looks at other documents | `not_allowed` | `/transitions/0/guard` |
| an update line that looks in a table | `not_allowed` | `/access/update` |
| the line of a transition that looks in a table | `not_allowed` | `/access/transition/check` |
| a right to write that looks in a table | `not_allowed` | `/rights/kept/limit/write` |

- **No rules.** A free class does not act: no value set by itself, no
  document made or moved, no row written, no other system called,
  nobody told. Who took a step, and when, is kept without a rule, by a
  triggered variable such as `{"formula": "USER()", "mode":
  "triggered", "on": ["transition:check"]}`.
- **A pointer of a free class does not hold what it names.** It says
  `"on_delete": "empty"` or `"cascade"`
  ([Deleting and removing](deleting-and-removing.md#what-becomes-of-a-pointer)),
  so a page somebody made for themselves does not keep a document from
  being deleted.
- **`validate_class` answers the same findings**, to anybody, and
  stores nothing.

## A question is answered for its reader

What makes a free class safe is what a live variable does in every
class: it is asked for whoever reads it. To see it, Ann writes a page
that asks what she may not read:

```json
{
  "name": "Peek",
  "app": "Finance",
  "free": true,
  "label": "A look",
  "description": "A page written to see what its reader may not read.",
  "title": "name",
  "variables": {
    "name":          {"type": "text", "label": "Name", "description": "What the page is called."},
    "debits":        {"mode": "live", "label": "Debits", "description": "The debits of the ledger, added up.",
                      "formula": "LOOKUP(Posting, SUM(amount), side = \"debit\")"},
    "lines":         {"mode": "live", "label": "Lines", "description": "How many ledger lines there are.",
                      "formula": "LOOKUP(Posting, COUNT(id), side <> \"\")"},
    "salaries":      {"mode": "live", "label": "Salaries", "description": "The salaries, added up.",
                      "formula": "LOOKUP(Pay, SUM(salary), who <> \"\")"},
    "over":          {"mode": "live", "label": "Paid over 10,000", "description": "How many are paid over 10,000.",
                      "formula": "LOOKUP(Pay, COUNT(id), salary > 10000)"},
    "top":           {"mode": "live", "label": "The highest salary", "description": "The highest salary.",
                      "formula": "LOOKUP(Pay, MAX(salary), who <> \"\")"},
    "who_over":      {"mode": "live", "label": "Who is paid over 10,000", "description": "The people paid over 10,000.",
                      "formula": "QUERY(Pay, {who}, salary > 10000)"},
    "by_pay":        {"mode": "live", "label": "Everybody, by pay", "description": "Everybody, the best paid last.",
                      "formula": "QUERY(Pay, {who}, who <> \"\", {salary})"},
    "by_dept":       {"mode": "live", "label": "Salaries by department", "description": "The salaries, added up for each department.",
                      "formula": "QUERY(Pay, {dept, SUM(salary)}, who <> \"\", {dept})"},
    "everybody":     {"mode": "live", "label": "Everybody", "description": "Everybody who is paid.",
                      "formula": "QUERY(Pay, {who}, who <> \"\", {who})"},
    "heads":         {"mode": "live", "label": "People by department", "description": "How many people each department has.",
                      "formula": "QUERY(Pay, {dept, COUNT(id)}, who <> \"\", {dept})"},
    "bonuses":       {"mode": "live", "label": "Bonuses", "description": "The bonuses, added up.",
                      "formula": "LOOKUP(Pay, SUM(bonus), who <> \"\")"},
    "big_bonus":     {"mode": "live", "label": "A bonus over 150", "description": "The people with a bonus over 150.",
                      "formula": "QUERY(Pay, {who}, bonus > 150, {who})"},
    "rate":          {"mode": "live", "label": "The rate of the euro", "description": "The rate of the euro, from the table of rates.",
                      "formula": "LOOKUP(Rates, rate, code = \"EUR\")"}
  },
  "states": {"initial": "kept", "list": ["kept"], "descriptions": {"kept": "The page stands."}},
  "access": {
    "read":   "INGROUP(\"everyone\")",
    "create": "INGROUP(\"controlling\")",
    "update": "FALSE",
    "delete": "FALSE"
  }
}
```

When Ann defines it, the engine notes eleven of its questions with
`reads_all`: each reads every document of its class when it is asked,
because its condition names no value of the page to find them by. A
note refuses nothing.

The table of rates is accounting's to read:

```json
{
  "name": "Rates",
  "app": "Finance",
  "columns": {"code": "text", "rate": "number"},
  "key": ["code"],
  "access": {"read": "INGROUP(\"accounting\")", "write": "INGROUP(\"accounting\")"}
}
```

Three people are paid: Piotr 5,000 with a bonus of 100, Marta 12,000
with a bonus of 200, both in department A, and Adam 20,000 with a
bonus of 400, in department B. Adam's document is closed. The rate of
the euro is 4.3.

Ann reads the ledger lines, and no salary. Bob reads neither. Ewa
reads both.

<!-- the readers -->
| The question | Asked by Ann | Asked by Bob | Asked by Ewa |
|---|---|---|---|
| `debits` | 400.00 PLN | blank | 400.00 PLN |
| `lines` | 3 | 0 | 3 |
| `salaries` | blank | blank | 37000 |
| `over` | blank | blank | 2 |
| `top` | blank | blank | 20000 |
| `who_over` | `forbidden` | `forbidden` | Marta, Adam |
| `by_pay` | `forbidden` | `forbidden` | Piotr, Marta, Adam |
| `by_dept` | `forbidden` | `forbidden` | A 17000, B 20000 |
| `everybody` | Adam, Marta, Piotr | Adam, Marta, Piotr | Adam, Marta, Piotr |
| `heads` | A 2, B 1 | A 2, B 1 | A 2, B 1 |
| `bonuses` | 300 | 300 | 700 |
| `big_bonus` | Marta | Marta | Adam, Marta |
| `rate` | `forbidden` | `forbidden` | 4.3 |

- **A class the reader may not read: nothing of it.** Bob's debits are
  blank, and he counts no line.
- **A value the reader may read in no state is blank in a lookup**,
  whether it is added up, compared or the largest is asked for.
- **In a list, a condition, a sort or a total over such a value is
  refused**, with `forbidden`, and the refusal names the value.
- **What the reader may read is answered**: the people, and how many
  each department has.
- **A value the reader may read in some states counts only in the
  documents where they may read it.** Adam's document is closed, so
  his bonus is not Ann's to read.
- **A table is read when its `read` line lets the reader through.**
- **Where a figure comes from is answered the same way**: `lineage`
  names the parts the reader may read, and no other.

The same questions, kept, would be answered with the engine's eyes.
That is why a free class may not keep them.

## Who changes and removes it

Its maker, while the app's line still lets them make free classes, and
the designers.

<!-- who changes it -->
| Who | Does | Answer |
|---|---|---|
| Carl | brings its documents to the current version, with `migrate` | `forbidden` at `/system/designers` |
| Ann | brings its documents to the current version | allowed |
| Bob | defines its words in Polish | `forbidden` at `/system/designers` |
| Ann | defines its words in Polish | allowed |
| Ann | brings the documents of `Posting` to the current version | `forbidden` at `/system/designers` |
| Carl | removes it | `forbidden` at `/system/designers` |
| Ann | removes `Posting` | `forbidden` at `/system/designers` |
| Ann | removes it | allowed |

- **Removing follows the rules of every removal**
  ([Deleting and removing](deleting-and-removing.md#removing-a-class-an-app-or-a-table)):
  `preview_remove` says first what would go and what holds it.
- **A class made again under the name is its new maker's.**
- **A designer who takes `classes` away from the app** stops new free
  classes there, and stops their makers from changing or removing
  theirs. The classes and their documents stay, under their own
  `access`.

## Reading what there is

| Command | What it answers |
|---|---|
| `get_class` | the class as it was defined, with `"free": true` in its definition, and under `maker` who made it |
| `list_classes` with `"free": true` | the free classes, of one app or of every app |
| `list_classes` with `"free": false` | the designers' classes |
| `definitions` | every version, with who defined it, what they were and for whom they acted |

The definition of a free class is open to every caller, as every
definition is. Bob can read what Ann's page asks, and never what it
answers her.

## A free class and the rest

- **To every other class it is an ordinary class.** A designer's class
  may read its documents and point at them.
- **It is a reader of what its live variables read.** So a table or a
  class is not removed, and a column or a variable it names is not
  changed, while it reads them. The refusal names the free class, and a
  designer changes or removes it first.
- **An app exported with its free classes** carries the line and the
  classes ([Apps](apps.md#an-app-from-one-database-to-another)). On the
  other database the maker is whoever imported it, because users never
  travel.
- **A caller who talks to people outside the company** makes no class,
  whatever group it is in.

## What is refused

<!-- what is refused -->
| The caller | Code | At |
|---|---|---|
| is no designer, and the app's line does not let them make a free class | `forbidden` | `/classes/define` |
| is no designer, and defines a class that does not say `free` | `forbidden` | `/system/designers` |
| is neither the maker of a free class nor a designer, and changes, migrates or removes it | `forbidden` | `/system/designers` |
| is no designer, and defines a free class under the name of a designer's class or of a table | `duplicate` | `/name` |
| writes in a free class what it may not hold | the code of the finding | the place |

## What a free class does not do yet

- **It does not act.** A free class whose moves set values, make
  documents or ask a model is not built.
- **Nothing bounds a heavy question.** A person can write a total over
  a whole class. The engine notes a question no index serves, as it
  does for every class, and refuses none.
- **`preview_draft`** stays a designer's.
