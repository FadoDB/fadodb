# ADR-0119: A flow shown in the conversation

- Status: Proposed; the door's part built on 2026-12-07 (items 1 to 5 and 7 to 9); amends ADR-0109 (item 4: a second tool shows on the page; items 1 and 2: the one page draws a document or the flow of a class) and ADR-0064 (one more tool of the door that is no command)
- Date: 2026-12-07

## Context

Dan, at Acme, tells Claude how purchases are approved: an employee
files a request, and their manager approves or refuses it. Claude
drafts the class. The guide's fourth step has Dan confirm the plan part
by part, and one part is "The flow, and who decides"
([the guide's part `plan`](../../skills/fadodb-design/parts/plan.md)).
Today Claude can put that part only in words: the states in a list,
each step in a sentence. Dan says yes to a process he has not seen.

The same holds once the class is stored. Ann asks "how do purchase
requests stand?". The command `flow` answers the documents in each
state and the moves along each transition (ADR-0063), and Claude turns
the numbers into a paragraph.

The owner, on 2026-12-07: "Process inside the conversation is something
I already had planned in my head, so yes, let's go with it." And the
same day "1. yes" to the first cut that was put to him: a draft or a
stored class shown as its flow chart, with the lanes of who is
responsible and a document that plays along the flow, as the server's
page for designers draws them, and nothing changeable in the picture.

What exists:

- **A page inside the conversation** (ADR-0109): the door at a server
  that has `conversation.html` in its folder of pages offers that file
  as `ui://fadodb/document`, and one tool, `show_document`, whose
  answer the page draws. The page receives the tool's whole answer.
- **The class**: `get_class` answers a class the database holds, with
  its states, its transitions and who may take each.
- **The numbers**: `flow` answers, for the documents the caller may
  read, how many stand in each state now and how many moved along each
  transition.
- **The check of a draft**: `validate_class` answers what `define_class`
  would refuse, each finding with its place in the definition, and
  stores nothing.

So everything a chart of a flow is drawn from is already answered by a
command. What is missing is a tool that hands it to the page.

Read on 2026-12-07 against the standard's text of 2026-01-26 (MCP
Apps): a page is tied to a tool by the tool's own
`_meta.ui.resourceUri`, and the standard calls the page a template,
apart from the data a tool hands it. Nothing in the text keeps two
tools from naming one page, and nothing says that they may. No program
was tried with two.

## Decision

1. **One tool more shows a flow: `show_flow`.** It stands beside
   `show_document` and is built the same way: a tool of the door and no
   command (ADR-0064, items 31 to 38), offered only where the door has
   a page, listed after `show_document`, marked as a tool that reads. A
   door told to offer only the tools that read offers it, and
   `--tools` may name it.
2. **It shows on the same page.** Its entry in `tools/list` names
   `ui://fadodb/document`, as `show_document`'s does, and the page
   draws a document or a flow by what it is handed (item 5). The page's
   entry in `resources/list` says both; its address and its name stay.
   The reason: the next use of the chart is one document's place on it
   ("where is PR-1?", left out below), and that wants the document and
   the chart on one page. The other way is a second page of the door,
   `ui://fadodb/flow`, from a second file of the folder: each page is
   smaller, and the cost is a second file to build and keep in step, a
   second thing for an agent's program to read and keep, and a door
   that offers pages by a list where today it offers one.
3. **It takes the name of a class, or a definition; one of the two.**
   `{"class": "PurchaseRequest"}` shows the class the database holds.
   `{"definition": {...}}` shows a class that is not stored, given as
   `define_class` takes it. Neither, both, a member it does not take, a
   member given twice and a member of the wrong JSON type are each
   refused by the door with `bad_json`, the place and a hint, as a
   command's object is (ADR-0055, item 5), and nothing is sent to the
   database.
4. **Its text is what the agent reads today.** For a name, what
   `get_class` answers; for a definition, what `validate_class`
   answers. A refusal of either is the tool's answer, marked as an
   error, and the page is handed nothing. So an agent's program that
   shows no page loses nothing, and the model reads the same JSON it
   reads from the two commands.
5. **The page is handed the class, and with it the numbers or the
   findings**, in `structuredContent`:
   - `class`: for a name, the class as `get_class` answers it (the
     member `class`, as `show_document` hands it); for a definition,
     `{"definition": ...}` with the definition as it was given;
   - `flow`: for a name, the flow as the command `flow` answers it (the
     member `flow`), for the documents the caller may read. It is left
     out when `flow` answers none: a class with no states has no flow,
     and the page says so of the class it is handed;
   - `findings`: for a definition, the list `validate_class` answers
     under `diagnostics`; an empty list when nothing is wrong;
   - `server`: the address people reach the server at, when its
     settings say one, as in ADR-0109.

   There is never a `document`: that is how the page tells a flow from
   a document.
6. **Nothing is changed from the picture.** The chart has no way to add
   a state, to draw a transition or to save. A change is asked for in
   words; the agent changes the definition and shows it again. A draft
   becomes a class only by `define_class`, as today.
7. **It reads as its caller, and stores nothing.** `get_class`, `flow`
   and `validate_class` are sent as whoever the call proves to be, so a
   class or a count the caller may not read is not shown. A definition
   that is shown is checked and forgotten: the database keeps no
   drafts.
8. **A server whose page is older than this shows that it cannot draw
   a flow, and the text still answers.** The door cannot tell what its
   page draws, so it offers `show_flow` wherever it has a page. A page
   made before this record is handed no document and says that it has
   none to show; the model has the text of item 4 all the same.
9. **The door says so of itself.** The sign gains one sentence after
   `show_document`'s; what stands before it does not move. The guide's
   part `plan` tells an agent to show the flow before it asks whether
   "The flow, and who decides" holds, and again after each change.

## The owner's words, and what is the writer's

His: that a process is shown inside the conversation (2026-12-07, the
words above); and, by his "1. yes" the same day, what the first cut
shows: a draft or a stored class as its flow chart, with the lanes and
the play of the page for designers, and nothing changeable (item 6).

The writer's, each put to the owner to strike or change:

- item 1: the name `show_flow`;
- item 2: one page for both, and not a second page;
- item 3: what it takes, and that a class and a definition together are
  refused;
- item 4: the text is the answer of `get_class` or of `validate_class`,
  and no text of its own;
- item 5: the four members and their names, `findings` among them, and
  that the numbers are left out of a class with no states where the
  tool could have refused;
- item 7: the numbers are the caller's own, as `flow` counts them;
- item 8: the door offers the tool without knowing whether its page
  draws flows;
- item 9: the sentence on the sign and the line in the guide.

## Left out

- **One document's place on the chart**: "where is PR-1?" answered with
  its state lit and the way it came. It needs the document's history on
  the page.
- **Before and after**: a draft against the class the database holds,
  with what is new, what is gone and what changed marked on the chart.
- **A whole app as one picture**: its classes and its tables, and how
  they point at each other.
- **A page for programs that show none** (Claude Code, phones): they
  get the text.

## Consequences

- The engine: one tool of the door, `show_flow`, the page's entry in
  `resources/list`, a sentence on the sign and a line of the guide. No
  change to the command set, the class format, the storage or the
  bytecode.
- The page: `conversation.html` draws the flow of a class when it is
  handed a class and no document. That is the page's work (Studio's),
  as a face is.
- Until a server's page draws flows, `show_flow` answers its text and
  the page says that it has nothing to show (item 8).
- Proven first with the owner's Claude, as ADR-0109 was, after a
  server's engine and page are moved on his word. That try is also the
  first try of two tools on one page.
