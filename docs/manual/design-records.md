# An app's design

An agent that builds an app talks with a person first: what the
process is, who decides, what is kept where. What they agree is the
app's design. FadoDB keeps it beside the app, as documents of a class
the engine brings to every database, `DesignRecord`: the app's
**plan**, its **decisions**, each with its reason, and **notes** for
whoever comes next. The next agent, and the next person, read them
before they change the app (ADR-0114).

A record is a document like any other. It is created, read, changed
and moved with the calls every document has, and it has what every
document has: its history, its events in the log, comments, `query`
and the stream of changes. What the engine does besides is told below:
it refuses a link it cannot read, it sends a confirmed record to
review when a thing it is about changes, it says how many records an
app, a class or a table has, and it takes the records along when the
app is exported.

## The class

The engine defines it when it opens a database, in the app `System`,
and `get_class` reads it back with `defined.by` `fadodb`:

<!-- the class -->
```jsonc
{
  "name": "DesignRecord",
  "app": "System",
  "label": "Design record",
  "plural": "Design records",
  "description": "What was decided about an app, and why: its plan, a decision with its reason, or a note, about the app, a class, a table or one of their parts (ADR-0114). A designer or an agent proposes it, a person confirms it, and the agents that come next read it before they change the app. The engine brings this class and sends a confirmed record to review when a thing it is about changes.",
  "title": "heading",
  "variables": {
    "app":          {"type": "text", "required": true, "index": true, "label": "App",
                     "description": "The app the record belongs to."},
    "kind":         {"type": "text", "required": true, "values": ["plan", "decision", "note"], "label": "Kind",
                     "description": "plan: what the app is for and how it is built; decision: a choice and its reason; note: what the next one should know."},
    "heading":      {"type": "text", "required": true, "label": "Heading",
                     "description": "A few words."},
    "text":         {"type": "text", "label": "Text",
                     "description": "The record itself, in Markdown. Short: what is necessary and enough to build the app."},
    "reason":       {"type": "text", "label": "Reason",
                     "description": "Why it was decided so: for a decision."},
    "about":        {"type": "array<text>", "label": "About",
                     "description": "The things it is about, each as app:Name, class:Name, table:Name, or a part of one: class:Name/variables/v, /states/s, /transitions/t, /access, /rules; table:Name/columns/c, /access."},
    "source":       {"type": "text", "label": "Source",
                     "description": "Where it came from: a conversation by its id, a meeting, a file."},
    "confirmed_by": {"type": "text", "label": "Confirmed by",
                     "description": "The person who confirmed it last; written by the rule at confirm."},
    "changes":      {"type": "array<text>", "label": "What changed",
                     "description": "Written by the engine when it sends the record to review: each link whose thing changed, and the version that changed it."}
  },
  "states": {"initial": "proposed", "list": ["proposed", "confirmed", "to_review", "withdrawn"], "final": ["withdrawn"],
             "labels": {"proposed": "Proposed", "confirmed": "Confirmed", "to_review": "To review", "withdrawn": "Withdrawn"},
             "descriptions": {
               "proposed":  "Written down; nobody confirmed it yet.",
               "confirmed": "A person confirmed it: what is built is built from it, and the agents that come next are told it.",
               "to_review": "A thing it is about changed after it was confirmed: a person confirms it again or revises it.",
               "withdrawn": "It no longer holds. It is kept, and changes no more."}},
  "transitions": [
    {"name": "confirm",  "from": ["proposed", "to_review"], "to": "confirmed", "label": "Confirm",
     "description": "A person confirms the record as it stands."},
    {"name": "revise",   "from": ["confirmed", "to_review"], "to": "proposed", "label": "Revise",
     "description": "Taken back to be changed, and confirmed again."},
    {"name": "review",   "from": "confirmed", "to": "to_review", "label": "Changed since",
     "description": "Taken by the engine alone, in the commit that defines a new version of a thing the record is about."},
    {"name": "withdraw", "from": ["proposed", "confirmed", "to_review"], "to": "withdrawn", "label": "Withdraw",
     "description": "A person says it no longer holds."}
  ],
  "rules": [
    {"on": "transition", "name": "confirm", "do": [{"action": "set", "values": {"confirmed_by": "USER()"}}]}
  ],
  "access": {
    "read":   "INGROUP(\"designers\")",
    "create": "INGROUP(\"designers\")",
    "update": "INGROUP(\"designers\") AND STATE() = \"proposed\" AND (USERKIND() = \"person\" OR (CREATEDBY() = USER() AND ISBLANK(confirmed_by)))",
    "delete": "FALSE",
    "transition": {
      "confirm":  "INGROUP(\"designers\") AND USERKIND() = \"person\"",
      "revise":   "INGROUP(\"designers\") AND USERKIND() = \"person\"",
      "review":   "FALSE",
      "withdraw": "INGROUP(\"designers\") AND USERKIND() = \"person\""
    }
  },
  "rights": {
    "*": {"confirmed_by": {"write": "FALSE"}, "changes": {"write": "FALSE"}}
  }
}
```

- **Three kinds, one class.** A `plan` says what the app is for, its
  people, the things it keeps, its processes and what it leaves out.
  A `decision` is a choice, with its `reason`. A `note` is what the
  next one should know.
- **Designers read and propose; a person changes, confirms and
  decides.** A designer, and an agent with a designer's groups among
  its own, creates a record, and changes the words of a record it
  wrote itself while nobody has ever confirmed it (`CREATEDBY() =
  USER()` and `confirmed_by` blank). Every other change of the words,
  and revise, confirm and withdraw, are a person's: an agent proposes,
  a person decides. An agent that would change the words of any other
  record suggests the change, as a comment on the words, and a person
  accepts it or rejects it ([Comments](comments.md#suggestions),
  ADR-0121). Nobody deletes a record.
- **A confirmed record is not changed.** `revise` takes it back to
  proposed; it is changed there, and confirmed again. Its history
  keeps every version, who wrote it and who confirmed it.
- **`review` is the engine's.** Its line says `FALSE` to every caller;
  the engine takes it as itself, `fadodb`, a service, as it takes the
  timed moves of a substitution.
- **The name is the engine's.** A class or a table under the name
  `DesignRecord` is refused, `reserved_name`. A database that held one
  of its own before this engine keeps it, and has no records.

## What a record is about

`about` is a list of links, each naming the thing by its name:

<!-- the links -->
| A link | Names |
|---|---|
| `app:Purchases` | the app |
| `class:PurchaseRequest` | a class, whole |
| `class:PurchaseRequest/variables/amount` | a variable |
| `class:PurchaseRequest/states/submitted` | a state |
| `class:PurchaseRequest/transitions/approve` | a transition |
| `class:PurchaseRequest/access` | who may see, create, change and delete |
| `class:PurchaseRequest/rules` | the rules |
| `table:Employees` | a table, whole |
| `table:Employees/columns/manager` | a column |
| `table:Employees/access` | who may read and write it |

A link to a thing the database does not have is taken: a plan is
written before the thing is built. A link may name a thing of another
app. Any other link is refused, and the message lists the forms:

<!-- links refused -->
| A link | The answer |
|---|---|
| `class:PurchaseRequest/fields/amount` | `bad_value`, variable `about` |
| `class:PurchaseRequest/variables` | `bad_value`, variable `about` |
| `table:Employees/rules` | `bad_value`, variable `about` |
| `schema:Address` | `bad_value`, variable `about` |
| `Purchases` | `bad_value`, variable `about` |

Nobody renames a class, a table or a variable, so a link keeps its
name. A variable taken out of a class and another put in are two
variables: the record that named the first goes to review, and its
link is written again when it is revised.

## A story

The app **Purchases**, its class `PurchaseRequest`. Dan is a designer;
his Claude acts with his groups, as an agent. Olga is a designer too.
Ann files requests and is no designer.

<!-- what it does -->
| Step | Who | Does | The answer |
|---|---|---|---|
| 1 | Dan's Claude | creates the plan of Purchases, about `app:Purchases` | proposed |
| 2 | Dan's Claude | creates the decision "Bob approves", with its reason, about `class:PurchaseRequest/transitions/approve` | proposed |
| 3 | Dan's Claude | confirms the decision | refused, forbidden at /access/transition/confirm |
| 4 | Dan | confirms the decision | confirmed, by dan |
| 5 | Dan | confirms the plan | confirmed, by dan |
| 6 | Dan | changes the text of the confirmed decision | refused, forbidden at /access/update |
| 7 | Dan's Claude | defines `PurchaseRequest`, version 1, in the app Purchases | the plan: to_review, app:Purchases: class PurchaseRequest joined, version 1 |
| 8 | Dan | confirms the plan again | confirmed, and nothing under changes |
| 9 | Olga | defines version 2, which gives Olga `approve` too | the decision: to_review, class:PurchaseRequest/transitions/approve: version 2 |
| 10 | Ann | reads the decision | refused, unknown_document |
| 11 | Dan | revises the decision | proposed, and nothing under changes |
| 12 | Dan's Claude | changes its text | refused, forbidden at /access/update |
| 13 | Dan's Claude | suggests "Bob approves it, or Olga when Bob is away" for "Bob approves it" | a suggestion |
| 14 | Dan | accepts the suggestion | allowed, version 5 |
| 15 | Dan | confirms it | confirmed, by dan |
| 16 | Dan | deletes it | refused, forbidden at /access/delete |
| 17 | Dan's Claude | asks `get_app` of Purchases | design: proposed 0, confirmed 2, to_review 0 |

The record of step 2, as `get` answers it after step 4:

<!-- the decision -->
```json
{
  "class": "DesignRecord",
  "values": {
    "app": "Purchases",
    "kind": "decision",
    "heading": "Bob approves",
    "text": "Ann files a request and Bob approves it. Ann cannot approve her own request.",
    "reason": "four eyes on every purchase",
    "about": ["class:PurchaseRequest/transitions/approve"],
    "source": "a conversation with Dan",
    "confirmed_by": "dan",
    "changes": []
  }
}
```

## When the app changes and its record does not

In the commit that defines a new version of a class or a table, by
`define_class`, `define_table` or an import, the engine compares, for
each confirmed record that links to the thing, what the link names in
the version replaced and in the new one. When it differs, the engine
moves the record to `to_review` and writes into `changes` one line for
each link: the link, and the version, as
`class:PurchaseRequest/transitions/approve: version 2`. The event of
the move is the engine's, and its reason names the versions defined.

<!-- what sends it to review -->
| The link | Goes to review when the new version changes |
|---|---|
| the app | which classes and tables are in it: one joins the app, or leaves it |
| a class or a table, whole | anything |
| a variable | its entry in `variables`, or a line of `rights` that names it |
| a state | whether it is there, whether it is final, its words, or its lines of `rights` |
| a transition | its entry in `transitions`, its line in `access.transition`, or a rule on it |
| `access`, `rules` | the block |
| a column | its entry in `columns` |

A proposed record is not looked at: it is being worked on, and is
confirmed against what stands then. A thing new to the database
changes no link but its app's, which it joins: there was no version
of it to compare with. A version of the app itself, its words, sends
nothing to review.

A record to review is confirmed again, which says it still holds as
written, or revised, to be changed. Either way the engine empties
`changes`.

## How many there are

`get_app`, `get_class` and `get_table` answer a member more, `design`:
how many records are about the thing in each state that holds,
`{"proposed": 0, "confirmed": 2, "to_review": 1}`. For an app it
counts every record of the app; for a class or a table those that link
to it or to one of its parts. It is answered only to a caller who may
read the records, and left out otherwise. In Go,
`db.DesignCounts(ctx, fado.DefinitionClass, "PurchaseRequest", as)`
answers the same.

## The records travel with the app

A package of an app ([Apps](apps.md)) carries every record of the app,
in every state, as it stands, under `design` in `package.json`: with
the app's documents or without them, since the records are the app's
own and not its data. An import brings them after the definitions, in
the same commit:

- a record comes with its id and its state, and its one event is
  `imported`;
- a record whose id the database holds gets the package's version,
  and one that is the same is left unchanged;
- a record the database holds and the package lacks is kept;
- `confirmed_by` stays as it was written where the record came from;
- the preview names each record, `design` and its id, new, unchanged
  or version;
- a link to a class or a table the import makes a numbered copy of,
  `Expense_2`, or finds the copy of an earlier import, is written with
  the copy's name.

The definitions of the package send the database's own records to
review first; the package's records come after them, as they stand.

## Not here yet

- **Teaching an agent the process**: when to write a plan, what goes
  in it, and a tool of the door that hands it out. That is a record of
  its own.
- **Links to schemas, actions and inlets.**
