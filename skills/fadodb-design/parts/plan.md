# Confirm the plan, part by part

Step 4 of [the guide](../SKILL.md). The draft of step 3, mended by the
answers, becomes the plan. The person confirms it one part at a time,
so that a "no" to the screens does not reopen the flow.

## The five parts

| Part | What it says | The gain it serves |
|---|---|---|
| **The things, and where each comes from** | each thing with its shape ([`shapes`](shapes.md)); for each, `Born`, `Owner`, `List`; the pointers between them; what is personal and who reads it | one place |
| **The flow, and who decides** | each process: its states in words, each step with who takes it, the limits, whether the one who filed may also decide and how many approve, what locks once decided, what is refused and why, the deadlines | one place, and the record of who did what |
| **What happens by itself** | what follows each decision without a person: the next person asked, a row written, a child made, a reminder, an escalation, another system told, a message from another system taken in ([`automation`](automation.md)) | by itself |
| **What people will ask** | the status questions, in the person's words, with the answer each gets ("where is ORD-1 and who is it waiting for?"), the lists people work from, the figures on a home page ([`status`](status.md)) | ask how it stands |
| **The screens** | who sees what, the form of each thing, the lists, the home page, in the organisation's brand ([`screens`](screens.md)) | all three, seen |

Add what is left out, and what is still open, each in a line. A plan is
short: a page a person reads in five minutes.

## The records

What is agreed is kept with the app, as its design records
([An app's design](../../../docs/manual/design-records.md)): documents
of the engine's class `DesignRecord`, made with `create` like any
document.

- **The plan** is one record of the kind `plan`, its `text` the plan in
  Markdown, its `about` the app.
- **Each choice is a `decision`**, made when the choice is made, not
  collected at the end: its `heading` the choice, its `reason` why, in
  the person's words, its `about` the things it shapes
  (`class:Order/transitions/approve`, `table:Suppliers`).
- **What the next one should know is a `note`.**

You propose a record; only a person confirms it, never an agent. Once
it is written, you do not change its words yourself: you suggest the
change, a `comment` on the words with `variable`, `words` and
`replace_with`, and the person accepts it (`accept`) or rejects it
where they read the record (ADR-0121, proposed). When a
thing a confirmed record is about changes, the engine sends the record
to review, and the person confirms it again or revises it. `get_app`,
`get_class` and `get_table` answer how many records each has under
`design`: read them in step 2 before you change anything.

## Confirming

Show one part, ask "does this hold?", and take the answer as it comes:
a yes, a correction, or "I don't know, ask Ewa". Suggest what changed
in the plan, as a suggestion on its words, and go to the next part;
the person accepts your suggestions before they confirm. When every part holds, the
person confirms the plan record, and you build from it.

For "The flow, and who decides", show the flow before you ask. Where
the door offers `show_flow` and the person's program shows pages, give
it the definition you propose: the person sees the states, the steps
and who takes each as a chart, in the conversation, and nothing is
stored. Show it again after each change, so that the yes is to a
process the person has seen. Where there is no page, say the flow in
words: the states in order, and each step with who takes it.
