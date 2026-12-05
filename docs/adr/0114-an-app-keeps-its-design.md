# ADR-0114: An app keeps its design: the plan, the decisions and the notes, as documents the engine brings

- Status: Proposed; nothing built. Amends ADR-0077 (an app has design records, and `get_app` says how many), ADR-0092 (the app `System` gains a class, the engine's), ADR-0108 (a package always carries the app's design records, with or without its documents), ADR-0055 (`get_app`, `get_class` and `get_table` answer one member more, `design`)
- Date: 2026-12-05

## Context

An agent that builds an app talks with a person first: what the
process is, who decides, what is kept where. What they agreed lives in
the conversation and nowhere else. The next agent, and the next
person, find the classes and the tables and not the reasons. On
1 December the owner's Claude built 22 classes on a test server, and
not one decision of it is written down anywhere: the door has no place
for one.

The owner asked for that place three times.

- 2026-11-21, in Studio's record 0002: "we need a new object in
  FadoDB: each app should have its design document or a set of
  documents: ADR's. Not long, not huuge, only what is necessary and
  enough to build the app. Confirmed with designer. Versioned.
  Hyperlinked to objects (variables, states, tables)." To a link that
  holds after a rename he answered "Yes, agreed!".
- 2026-12-02, opening the work on requirements capture: "Agents should
  create ADR's and notes and store them with Apps and Classes."
- 2026-12-03, asked whether the engine or Studio keeps them: "My
  thinking is that design notes should be an immanent part of app.
  Answer is yes."

What exists, and why none of it is the place:

| What | What it lacks |
|---|---|
| Studio's class `Note` (Studio record 0002, items 9 to 17): an agent proposes a note or a decision with its reason, a person keeps it, the agent reads the kept ones | It is Studio's, in no app: it does not travel with an exported app, an agent outside Studio does not know it, and the public skills cannot teach it |
| The description of a class or a table, with `Born: … Owner: … List: …` (ADR-0060) | Free text: nobody confirms it, it has no history of its own, and a plan does not fit in it |
| The organisation's rule-book, `Entity` (ADR-0060, item 2, accepted, not built) | It keeps the things of the whole organisation, not the reasons of one app |
| Comments on a document (ADR-0098) | They are on documents, not on definitions, and they never travel (ADR-0108, item 5) |
| The log of definitions | It says who defined which version and when, not why |

The engine has done this once already. `Substitution` (ADR-0053,
item 7) is a class the engine brings to every database: its documents
are created, read, moved and listed with the calls every document has,
and nothing was added to the command set for it. This record does the
same for an app's design.

The case. The app **Purchases**, its class `PurchaseRequest`. Dan is
a designer; his Claude acts for him with his groups (ADR-0071,
item 5). Olga is a designer too. Ann files requests and Bob approves
them.

1. Dan tells his Claude what he needs. Claude asks its questions, then
   writes the **plan** of Purchases: what it is for, the people, the
   things it keeps, the process. Then one **decision**: "Bob approves.
   Ann cannot approve her own request", with its reason, "four eyes on
   every purchase", about `class:PurchaseRequest/transitions/approve`.
2. Dan reads both and confirms them. His Claude cannot: only a person
   confirms.
3. Claude builds `PurchaseRequest` from the confirmed plan.
4. A month later Olga changes who may approve, in Studio, as version 3
   of `PurchaseRequest`. In the same commit the engine moves the
   decision to **To review**, and says why:
   `class:PurchaseRequest/transitions/approve: version 3`.
5. The next time Dan's Claude opens Purchases, it reads the records of
   the app first. It sees the one to review and asks Dan whether the
   decision still holds. Dan revises it, and confirms the new text.
6. Olga exports Purchases from the sandbox to production. The plan and
   the decision go with it, without its documents.

## Decision

### What it is

1. **An app's design is kept as documents of a class the engine
   brings, `DesignRecord`**, in every database, as `Substitution` is.
   It belongs to the app `System` (ADR-0092). The app a record is about
   is one of its values. The engine's definition is below, whole.

2. **One class, three kinds**, the value `kind`:

   | Kind | What it holds | In the case |
   |---|---|---|
   | `plan` | what the app is for, its people, the things it keeps, its processes, what it leaves out, what is still open | the plan of Purchases |
   | `decision` | a choice, and its `reason` | Bob approves; Ann cannot approve her own |
   | `note` | what the next one should know | "Bob is away in August; Olga approves then" |

   The engine does not count plans or name the parts of a plan: what a
   plan says, and that an app has one, are the design skill's to teach.

3. **Short, as the owner asked.** A record has a `heading`, a `text`
   in Markdown, and, for a decision, a `reason`. Its `source` says,
   when it is known, where it came from: a conversation, a meeting, a
   file.

4. **Its states are `proposed`, `confirmed`, `to_review` and
   `withdrawn`:**

   | State | Meaning | Moved by |
   |---|---|---|
   | `proposed` | written down; nobody confirmed it yet | `create`, or `revise` |
   | `confirmed` | a person confirmed it: what is built is built from it | `confirm`, by a person |
   | `to_review` | a thing it is about changed after it was confirmed | the engine itself, item 11 |
   | `withdrawn` | it no longer holds; it is kept, and changes no more | `withdraw`, by a person |

5. **Versioned as every document is.** A confirmed record is not
   changed: `revise` takes it back to `proposed`, it is changed there,
   and it is confirmed again. Its history keeps each version, who wrote
   it and who confirmed it, so "versioned" is the history every
   document has, with nothing added.

### Who may

6. **Designers read, write and confirm records; only a person
   confirms or withdraws.**

   | What | Who | The line |
   |---|---|---|
   | read | a designer, an agent with a designer's groups among them | `INGROUP("designers")` |
   | propose (`create`), change while proposed | the same | `INGROUP("designers")`, and `STATE() = "proposed"` to change |
   | `revise` | the same | `INGROUP("designers")` |
   | `confirm`, `withdraw` | a designer who is a person | `INGROUP("designers") AND USERKIND() = "person"` |
   | delete | nobody | `FALSE` |

   An agent proposes, and a person decides: an agent never confirms a
   record, its own or another's (ADR-0060, item 4). `confirmed_by` is
   written by the class's own rule at `confirm`, never by hand.

### What a record is about

7. **A record names the things it is about**, in `about`, a list. A
   link is written as Studio's notes write it, by name:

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

   A link outside these forms is refused, `bad_value`, with the forms
   in the message. A link to a thing the database does not have is
   taken: a plan is written before the thing is built.

8. **A link may name a thing of another app.** A decision of Purchases
   may be about the table `Employees` of the app People.

9. **A link follows the renames the engine knows.** The class format
   knows no rename (ADR-0039: a rename is a removal and an addition),
   so a variable given a new name leaves its link naming the old one;
   item 11 then sends the record to review, and the link is written
   again when the record is revised. The renames the engine does know
   carry the links with them, in the same commit:
   - a numbered copy at an import (ADR-0108, item 14): `Expense`
     becomes `Expense_2`, and so does every link of the package's
     records that names it;
   - a column renamed with its values, in a free table (ADR-0112,
     Proposed, not built), when it is built.

10. **`get_app`, `get_class` and `get_table` say that records are
    there**, so that an agent that looks at an app finds them: a member
    `design` with how many records are about it in each state,
    `{"proposed": 0, "confirmed": 2, "to_review": 1}`. `get_app`
    counts every record of the app; `get_class` and `get_table` count
    those that link to the thing or to one of its parts. The member is
    answered only to a caller who may read the records, and left out
    otherwise. The word `notes` in `get_class` stays what it is, the
    findings of a check that refuse nothing.

### When the app changes and its record does not

11. **A new version of a thing sends its confirmed records to
    review**, in the commit that defines the version. Whatever defines
    it, `define_class`, `define_table`, `define_app` or an import, the
    engine compares, for each confirmed record that links to the thing,
    what the link names in the version replaced and in the new one:

    | The link | Changed when |
    |---|---|
    | the app | a class or a table joins the app or leaves it |
    | a class or a table, whole | any new version of it |
    | a variable | its entry in `variables`, or a line of `rights` that names it |
    | a state | whether it is there, whether it is final, its words, or its lines of `rights` |
    | a transition | its entry in `transitions`, its line in `access.transition`, or a rule on it |
    | `access`, `rules` | the block |
    | a column | its entry in `columns` |

    When it differs, the engine takes the transition `review` as
    itself (`fadodb`, a service) and writes into `changes` what
    changed, one line for each link:
    `class:PurchaseRequest/transitions/approve: version 3`. The event
    of the move names the definition's version. Nobody else takes
    `review`. A proposed record is not looked at: it is being worked
    on, and is confirmed against what stands then.

12. **A record to review is confirmed again or revised.** `confirm`
    from `to_review` says it still holds as written; `revise` takes it
    back to `proposed` to be changed. Either way the engine empties
    `changes`.

### The app's records travel with it

13. **A package always carries the app's records**, with or without
    its documents (amends ADR-0108, items 3 and 5): every record of the
    app, in every state, as it stands, under `design` in
    `package.json`. They are the app's own, not its data: "an immanent
    part of app". No engine that is released reads a package yet
    (export and import came after v0.10.0), so `"format": 1` stays.

14. **An import brings them after the definitions**, in the same
    commit (ADR-0108, item 11):
    - a record comes as it stands, with its id and its state, and its
      one event is `imported`, as a document with data comes (ADR-0108,
      item 18);
    - a record whose id the database holds is given the package's
      version, as a definition of the app is (ADR-0108, item 12), not
      refused as a document with data would be;
    - a record the database holds and the package lacks is kept;
    - `confirmed_by` stays as it was written where the record came
      from, an id of that database;
    - the preview names each record: new, unchanged, or a new version.

    Who may is who may import the app: a designer. A sandbox made from
    a database (ADR-0110) is made from packages, so its apps bring
    their records with no step of their own.

15. **Item 11 runs at an import too**, for the records the database
    holds. The package's own records come after its definitions, so a
    record that was kept in step in the sandbox arrives as it stands
    there.

### Its name

16. **The name `DesignRecord` is the engine's.** A definition that
    takes it is refused, `reserved_name`, as the names of the system
    tables are (ADR-0092, item 7). A database that already holds a
    class or a table of the name keeps it, and has no records of its
    own: its `get_app` leaves `design` out.

### The class

17. **The engine defines it, as it defines `Substitution`**, at the
    opening of a database, recorded once in `definitions` as defined by
    `fadodb`:

```json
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
    "update": "INGROUP(\"designers\") AND STATE() = \"proposed\"",
    "delete": "FALSE",
    "transition": {
      "confirm":  "INGROUP(\"designers\") AND USERKIND() = \"person\"",
      "revise":   "INGROUP(\"designers\")",
      "review":   "FALSE",
      "withdraw": "INGROUP(\"designers\") AND USERKIND() = \"person\""
    }
  },
  "rights": {
    "*": {"confirmed_by": {"write": "FALSE"}, "changes": {"write": "FALSE"}}
  }
}
```

`review` says `FALSE` for every caller; the engine takes it as
itself, past the line, as it takes the timed moves of a substitution.

## The owner's words, and what is mine

His, in Studio's record 0002: items 1 to 7 there, which this record
carries out. A record per app (1); short (2, here item 3); confirmed by
the designer (3, here item 6); versioned (4, here item 5); linked to
its things, and the link holds after a rename (5, here items 7 to 9);
travelling with the app (6, here items 13 to 15); FadoDB says when a
thing changed and its record did not (7, here item 11). And of
2026-12-03: kept by the engine, as part of the app.

Mine, each for the owner to strike or change:

- the name `DesignRecord`, and the class in the app `System`;
- one class with three kinds, and the word `kind`;
- the four states and the word `to_review`, and that `revise` takes a
  confirmed record back to `proposed`, in place of a new record that
  replaces it;
- only designers read records; only a person confirms or withdraws;
- the forms of a link, and that a link to a thing not built is taken;
- what counts as a change of each kind of link (item 11), and that the
  app's words do not;
- `design` in `get_app`, `get_class` and `get_table`;
- every record travels, withdrawn ones too, and an import replaces a
  record of the same id.

## Open, for the owner

- **A link that holds after a rename** (his "Yes, agreed!" of
  2026-11-21) holds here only for the renames the engine knows
  (item 9). A variable, a state or a class renamed by a designer is a
  removal and an addition in the class format, so its records go to
  review and are written again. A rename the format knows, with the
  values kept, is a record of its own.

## What this record leaves out

- **How agents learn the process and the records**: the design skill
  rewritten, and a tool of the door that hands it out. That is the
  third question of the work on requirements capture, and a record of
  its own.
- **Studio's screens**: the records under an app's Design and their
  editor (Studio's record 0002, item 8), and Studio's `Note`
  documents moved onto this class. Both are Studio's.
- **Links to schemas, actions and inlets.**
- **The organisation's things** (`Entity`, ADR-0060, item 2): those
  are the whole organisation's, and stay apart from one app's records.

## Consequences

- An agent that comes to an app finds what was agreed about it, and
  why, before it changes anything; a person reads the same.
- A definition changed without its record is seen, by a person and by
  an agent, as a record to review, with what changed.
- An app taken from a sandbox to production, or from one company to
  another, brings its reasons with it.
- Records are documents, so all that documents have holds for them
  with nothing new: history, events sealed in the log (ADR-0103),
  comments (ADR-0098), `query`, the stream of changes, the people's
  page.
- The engine brings a second class, and the name `DesignRecord` is no
  longer free.
- A designer, an agent among them, now writes reasons down, and that
  costs a few minutes at each decision.

## Performance

No hot path is touched: a commit of a document reads nothing of the
records. A commit that defines a version reads the links of the
confirmed records, of every app, since a link may name a thing of
another app (item 8). Definitions are rare beside documents, and no
index of links is kept. This is not measured: it is measured with the
build, against a database of 1,000 records, and the figure goes in
the pull request that builds it.
