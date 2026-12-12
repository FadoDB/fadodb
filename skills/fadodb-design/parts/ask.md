# Draft at once, ask on the draft

Step 3 of [the guide](../SKILL.md).

A thing a person names has a life in their business that their words
do not say. "Create an Employees table" says nothing of where the
employees come from, who corrects them, or what happens when one
leaves. So you ask; but people answer better about a draft than about
a question. Show a first plan at once, in the person's words, and ask
three to five questions on it, each with what you will do if they say
nothing, so that a person in a hurry answers "yes, as you say".

The draft is short: what it is for; the things, each with its shape and
where it comes from ([`shapes`](shapes.md)); for a process, its states
in words and who decides each step. It is words, and a picture where
the person's program shows one; nothing is defined yet. Rounds of
questions go over the draft, never before it. Skip the questions only
when the person tells you to build now; then say in one line what you
assumed.

## What to ask

Ask about how such a thing works in businesses like theirs, and in
their country. Choose the three to five that matter most for this
draft.

| Ask | Because |
|---|---|
| where the rows come from: typed by people here, imported from a file, or sent by another system's API | it decides whether the thing is a class people work, or a table an import fills and nobody edits here ([`look`](look.md), step 4) |
| who adds and corrects them, and whether they want a screen for it | a list nobody can correct goes stale; a screen for it is a face ([`screens`](screens.md)) |
| whether one may be removed once documents name it, and what must stay | a row a document names is part of what was decided on it. Mostly a row is ended, with the day it ended, and not removed; the law says how long records stay |
| which key never changes | an e-mail changes: a person takes a new surname, a company a new domain. The key is an id the organisation gives, such as a personnel number, and the e-mail is a column |
| what is personal, and who may read it | a list of people holds personal data, which the law guards (in the EU, the GDPR): say who reads which column, with `rights` |

For a process, ask also:

| Ask | Because |
|---|---|
| who files it, who decides each step, and whether the one who filed may also decide | the decider is a pointer read from where the organisation keeps it (a manager from the list of employees); who may take a step is the client's rule, written in `access` as they say ([a decision](../shapes/a-decision.md)) |
| the limits, such as an amount above which a second person approves, and what each is counted over: one document, or a total for a supplier, a person or a month | a limit on one document is a guard, or a second step. A limit on a total is a guard too, over a figure that adds up the other documents and is brought `before:` the transition, so that three purchases of 4,000 do not pass a limit of 10,000: `"approved_before": {"type": "decimal", "scale": 2, "formula": "LOOKUP(Purchase, SUM(amount), supplier = THIS.supplier AND state = \"approved\")", "mode": "triggered", "on": ["before:approve"]}` and the guard `amount + approved_before <= 10000` ([Before a transition](../../../docs/manual/triggered-variables.md#before-a-transition)) |
| what is refused, and why | a refusal is a state of its own, with who may take it |
| the deadlines: a time to decide, a day after which it lapses, a reminder | a deadline is a timer the engine keeps ([`automation`](automation.md)) |
| what should follow by itself, and whom it tells | the second gain: what the engine does after a decision ([`automation`](automation.md)) |
| what people will want to ask about it | the third gain: the status questions ([`status`](status.md)) |

## A draft, asked on

The person asks: "Create an Employees table." You list what the
database has, find no list of people, and answer:

> An Employees table, one row a person, kept by HR. Columns: personnel
> number (the key), name, e-mail, department, manager (a pointer to
> another employee), the day they joined and the day they left.
> Everybody reads names and departments; HR alone the rest.
>
> 1. Where do employees come from: typed here by HR, imported from
>    payroll, or sent by its API? If you say nothing: imported from
>    payroll every night, and never edited here.
> 2. Who keeps the list, and do you want a screen to add and correct an
>    employee? If you say nothing: HR keeps it, through the import alone.
> 3. When somebody leaves, may their row go? Leave requests and expenses
>    name them, so if you say nothing: the row stays, with the day they
>    left.
> 4. What identifies an employee for good? An e-mail changes, as when
>    somebody takes a new surname, so if you say nothing: the personnel
>    number payroll gives, and the e-mail a column.
> 5. Who may read the home address and the date of birth? If you say
>    nothing: HR alone.

Then mend the draft from the answers, and write where each thing comes
from into its `description`, as `Born: ... Owner: ... List: ...`
([`look`](look.md), step 5). The draft becomes the plan of step 4
([`plan`](plan.md)).
