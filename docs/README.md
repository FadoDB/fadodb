# The FadoDB manual

This is the manual of FadoDB, for the person who designs a process, the
developer who embeds the engine, and the agent that works with either.
It is being written chapter by chapter. Each chapter below carries a
mark: **written**, or **planned**. A planned chapter names where its
facts are today.

Every example in a written chapter is run by a test on each push, so a
chapter cannot show a class the engine refuses or an answer it does not
give.

## Start here

| Chapter | For | Mark |
|---|---|---|
| [What FadoDB is](manual/what-is-fadodb.md) | everybody: what it is for, what it is not, how it differs from a database and from a workflow tool | **written** |
| [How it works](manual/how-it-works.md) | everybody: a class, a document, a commit and the log, followed once from end to end | **written** |
| [Your first application](manual/first-application.md) | everybody: an invoice that one person approves and accounting books, from an empty file to a working process | **written** |
| [Glossary](manual/glossary.md) | everybody: every word, and whether it is FadoDB's or yours | **written** |

## The notions

One chapter each, in the order a designer meets them. Each explains
the idea with one class and a story of named people, and a test plays
the story and every table of the chapter against the engine. The
[glossary](manual/glossary.md) has one line for each word, and the
[class definition](manual/class.md) the syntax.

| Chapter | What it explains | Mark |
|---|---|---|
| [Classes and documents](manual/notions/classes-and-documents.md) | a kind of thing and one thing; what a document carries; ids; versions; deleting; the versions of a class | **written** |
| [Variables and formulas](manual/notions/variables-and-formulas.md) | inputs, defaults, computed values; exact numbers and plain ones; blanks; dates; what happens when a formula fails | **written** |
| [States and transitions](manual/notions/states-and-transitions.md) | the chart of a class; the two questions before every move; values given with a move; final states; what the log keeps | **written** |
| [Rules and actions](manual/notions/rules-and-actions.md) | what happens by itself; what a rule does inside a commit and what the engine runs after it; an action that is refused | **written** |
| [Who may](manual/notions/who-may.md) | the caller; the questions a class answers; who edits in which state; how a right is found; the four system groups; the content administrator | **written** |
| [History and the log](manual/notions/history-and-the-log.md) | versions and events and how they point at each other; what an event carries; sending a call twice; the business day; previews; reading the record, and who may | **written** |
| [Time](manual/notions/time.md) | how a class speaks of time; a transition with a time; who makes the move; a timer that was missed; looking at another day | **written** |

## Guides: how do I

Short pages, one task each. Each shows a class, a table of what it
does, and why; a test defines the class and plays the table against
the engine on each push.

| Guide | Mark |
|---|---|
| [Give each state its own editors](manual/guides/editors-per-state.md) | **written** |
| [Make a field read-only after approval](manual/guides/read-only-after-approval.md) | **written** |
| [Four eyes: the one who filed it may not approve it](manual/guides/four-eyes.md) | **written** |
| [A reminder every seven days, and a deadline](manual/guides/reminders-and-deadlines.md) | **written** |
| [Make a document in two ways, and name its save](manual/guides/make-and-save-by-name.md) | **written**; record 0131, on main, not yet in a release |
| [Let somebody act for a person](manual/guides/acting-for-somebody.md) | **written** |
| [Keep a step for the person](manual/guides/keep-a-step-for-the-person.md) | **written** |
| [Let an agent serve people outside the company](manual/guides/serve-outside-callers.md) | **written**; on main, not yet in a release. Its app is the sample `examples/apps/customer-service`. It says what such an agent may send and that it is shown nobody of the company (ADR-0151), also on main and not yet in a release. A pass for one call, a code sent to the customer and a record of what was told to whom are planned, after 1.0 |
| [Give a state to an agent](manual/guides/a-state-an-agent-works.md) | **written**; released with v0.11.0 |
| [Connect ChatGPT](manual/guides/connect-chatgpt.md) | **written**; its steps are taken in ChatGPT, so they were tried by hand, on 2026-12-12, and no test runs them |
| [Ask several people and go on when all have agreed](manual/guides/ask-several-people.md) | **written**; record 0116, proposed, released with v0.11.0 |
| [Do something outside when a document changes](manual/guides/act-outside.md) | **written** |
| [Run one process across other systems](manual/guides/run-a-process-across-systems.md) | **written**; its program, `examples/across`, plays the other systems itself |
| [Look a value up in a reference table](manual/guides/look-a-value-up.md) | **written** |
| [Move many documents at once](manual/guides/move-many-documents.md) | **written** |
| [Act only on the version you read](manual/guides/act-on-what-you-read.md) | **written** |
| [Say who may bring a value again](manual/guides/who-may-bring-a-value-again.md) | **written** |
| [Bring what a condition needs](manual/guides/bring-what-a-condition-needs.md) | **written** |
| [Keep the lines a decision stood on](manual/guides/keep-the-lines-a-decision-stood-on.md) | **written** |
| [See what waits for you](manual/guides/see-what-waits-for-you.md) | **written** |
| [See where documents wait](manual/guides/see-where-documents-wait.md) | **written** |
| [Where a value comes from](manual/guides/where-a-value-comes-from.md) | **written** |
| [Change a class that already has documents](manual/guides/change-a-class.md) | **written** |

## Reference

| Chapter | What it lists | Mark |
|---|---|---|
| [The class definition](manual/class.md) | every block of a class and every word in it; checking a class in a file with `fadodb class check` before it reaches a database | **written**; a test holds the check to the tool. Its section on makings and moves that stay (record 0131) is on main, not yet in a release |
| [The formula language](manual/formula-language.md) | how a formula is written, the operators, what mixes with what, blanks, text, plain and exact numbers, days and moments, objects, what a failure means | **written**; every example is worked out by the engine on each push |
| [The functions](manual/functions.md) | every function with its arguments and what it answers | **written**, generated from the engine's own catalogue |
| The calls | every call of the Go package: what it takes, what it answers, what it may refuse with | planned; today the documentation of the `fado` package |
| [The commands](manual/commands.md) | every call as a command: the JSON it takes and the JSON it answers | **written**, generated from the engine's own table. A command is run by the Go call `Exec`, or sent over HTTP, with a key to a database that `fadodb serve` serves, or to a program that mounts the door, `fado/httpdoor`; from a terminal, `fadodb exec` sends it. One command, `subscribe`, is answered with a stream. The same list for a program in another language is [api/openapi.json](../api/openapi.json) |
| [The refusals](manual/refusals.md) | every code and what it means | **written**, generated from the engine's own constants; the fix for each comes with the guides |
| [Tables](manual/tables.md) | reference data: the definition and the types of a column, rows and imports, the history of the rows, a formula that reads a table, a rule that writes one, who may, changing a table | **written**; a test plays the chapter's story and every table of it against the engine |
| [System tables](manual/system-tables.md) | the app System and its four tables, the apps, the classes, the users and the groups of the database: their columns, reading them in a formula and a list, what is refused | **written**; a test plays the chapter's tables, its story and what it refuses against the engine |
| [Deleting and removing](manual/deleting-and-removing.md) | whether a class lets its documents be deleted, what becomes of a pointer, what a delete takes with it, removing a class, an app and a table, and what holds each | **written**; a test plays every table of the chapter against the engine |
| [Apps](manual/apps.md) | a name for the classes and tables that belong together: defining an app, a class and a table that say which app they belong to, reading what there is, what an app does not do yet | **written**; a test defines the chapter's app, its class and its table against the engine |
| [Schemas and objects](manual/schemas-and-objects.md) | a value with named fields: defining a schema, the ten schemas the engine brings, an object in a class, what a class can and cannot do with an object today, how an object is stored | **written**; a test plays the chapter's story and every table of it against the engine |
| [An app's design](manual/design-records.md) | an app's plan, decisions and notes, documents of the engine's class DesignRecord: the class, what a record may be about, who confirms, what sends a record to review, how many an app has, and how the records travel with the app | **written**; a test plays the chapter's class, its links, its story and what sends a record to review against the engine |
| [Comments](manual/comments.md) | comments on a document: words the engine keeps beside it with who and when, read under the document's rules, never a version of it; a comment sent twice with a key, a comment on the version its writer read, what is refused | **written**; a test plays the chapter's story and every table of it against the engine |
| [Files](manual/files.md) | attaching a file to a document: the facts and the bytes, opening a file under the rules of the document, who may, where the bytes are kept, how large a file may be, checking the files | **written**; a test plays the chapter's story and every table of it against the engine |
| [Triggered variables](manual/triggered-variables.md) | a computed variable worked out only at chosen moments: the triggers, an invoice that takes its rate when it is checked, the moment a value carries, what happens when working it out fails, refreshing and who may, an estimate whose rate follows the table of rates until it is sent, a bill whose days late are worked out every night at three with the words of a schedule, what such a formula may read | **written**; a test plays the chapter's stories and every table of it against the engine |
| [Live variables](manual/live-variables.md) | a computed variable worked out when it is read, for the reader, and kept nowhere: the days an invoice has waited, whether the reader wrote it, a `LOOKUP` in a table or among the documents of a class, the command that reads one, who may, what such a variable may not say and what may not read it, when the class changes | **written**; a test plays the chapter's story and every table of it against the engine |
| [Lists of other documents](manual/lists.md) | a live variable whose formula is a `QUERY`: the invoices of an order, the four parts of a `QUERY`, what its condition reads, who gets which rows, the page of a list, a condition of the reader's own (`where`), a table as the source, a list that is kept, a large class and the question no index serves (`too_wide`), figures over a list (`COUNT`, `SUM`, `MIN`, `MAX`, `AVERAGE`, `MEDIAN`, `COUNTUNIQUE`, with a condition, `ANY`, `ALL`), the same figures over the lines and tags a document holds (`SUM(lines.qty * lines.price)`), one value out of a list (`FIRST`, `LAST`, `INDEX`, `JOIN`, `CONTAINS`), a list narrowed, ordered and cut inside a function (`FILTER`, `SORT`, `TOP`, `UNIQUE`), totals by group, what is refused, what is not built yet | **written**; a test plays the chapter's story, its command and every table of it against the engine |
| [Free classes](manual/free-classes.md) | a class a person makes in an app without being a designer: the line of the app that says who may (`classes.define`), the word `free`, the maker, what such a class may hold and what it may not (a lookup or a list in a live variable only, no rules, no pointer that holds), that its questions are answered for their reader (a class and a table the reader may not read, a value hidden in every state and in some, totals and sorts), who changes and removes it, what is refused, what is not built yet | **written**; a test plays the chapter's story and every table of it against the engine |
| [Actions](actions.md) | defining an action, calling another system, secrets | **written** |
| [Views and SQL](manual/views-and-sql.md) | the views of a class and their columns, how a value looks in SQL, seven questions with their statements and answers, what a statement may do, who may run one | **written**; a test runs every statement of the chapter and compares the answer |
| [Reading a database with DuckDB](manual/reading-with-duckdb.md) | an analyst's own program over the file of a database: opening it from DuckDB, what is in it, how DuckDB reads a value, five questions with their answers, Python and R, what to mind while a server has the database open, and that whoever has the file reads all of it | **written**; a test runs every statement of the chapter with DuckDB and compares the answer, on GitHub and on a machine that has DuckDB's extension for SQLite; the two programs for Python and R are not run |

## Embedding and running it

For the developer whose program holds the engine.

| Chapter | What it covers | Mark |
|---|---|---|
| [Opening a database](manual/opening-a-database.md) | a whole small program; what opening does; what is on disk; every option, and whether it belongs to the database or to the program; an analytical engine, the copy of the documents in DuckDB beside the database and what it answers; closing; what is refused | **written**; a test runs the program and plays every table of the chapter |
| [In a program of another language](manual/other-languages.md) | the library of C, for a program in any language that holds a database in its own process: one story told five times, in C, Python, Go, Node and C#; the library for each system and where a release has it; its five functions; the caller beside the command; files; what every program minds: one library in a process, any thread, a database as a number, waiting for a change, a failure that is no refusal | **written**; a test runs the five programs and compares what each prints with the chapter, and holds each program shown to its file; on GitHub, every language on Linux, and those a machine has on macOS and Windows |
| [Naming the caller](manual/naming-the-caller.md) | a whole small program with four callers; every part of a caller, what the engine uses it for and what it checks; a call with no caller; why the program is the only door; the system groups; the business day; the options of a call | **written**; a test runs the program and plays every table of the chapter |
| [Serving a database](manual/serving-a-database.md) | from nothing to a server in four commands: `fadodb init`, `fadodb user add`, `fadodb key new`, `fadodb serve`; where it listens and why a key never travels in the clear by accident; the one program that holds a database; the settings, a file of the operator's; the hosts its actions may call, with a worked case; where the secrets are; actions that need a Go function, and the server of your own that runs them; a server with the analytical engine, `fadodb`, beside `fadodb-core`, and up to what size `fadodb-core` is enough; the line it writes for each request; its health; its counts for whoever watches it; the sandboxes it makes of its own database; stopping | **written**; tests make a database, serve it, call it with a key, let it call a service with a secret and read its counts |
| [In a container](manual/in-a-container.md) | the two images, of `fadodb` with the analytical engine and of `fadodb-core`, which holds the tool and nothing else; from nothing to a server in five commands of Docker; the image as a caller and as the door for agents; a compose file that keeps a served database running; reaching it from other machines; the settings and the secrets; a folder of the machine in place of a volume; the one container that holds a database; stopping; the health check | **written**; a test plays the commands of the chapter against the image, on GitHub with every push. The image is pulled from `ghcr.io/fadodb/fadodb` under the version of a release |
| [Signing in](manual/signing-in.md) | people at `fadodb serve`: the first passkey through an invitation the machine makes; an invitation, and signing in with a passkey; a person's passkeys, and who removes them; a database that had passwords, which a person with no passkey leaves by an invitation; the account page; how long a session holds; a command sent from a page of the server with its session; who may make an invitation, list and remove passkeys, list and end sessions and read the log of sign-ins; a company's sign-on, Microsoft, Google or another provider of OpenID Connect, and how a first sign-on finds the person an administrator added; connecting a client by OAuth: Claude, known by its document, as an agent acting for the person, and a face an administrator adds; an agent that signs in as itself with its id and a key; the settings `url`, `sessions`, `grants` and `signon`; what is refused | **written**; tests play the chapter against a server, a provider and a client's document they run, and a device that makes and uses passkeys in a browser's place: the invitation, the passkey and its refusals, a person's passkeys, a database that had passwords, a session's command, a company sign-on, a client allowed, renewed and ended, an agent that signs in as itself, and every refusal of the tables. On main, not yet in a release: passwords and the second step are gone (ADR-0088, item 11, step 4). Planned: the server's own look on these pages (step 5) |
| [Telling people](manual/telling-people.md) | a message hung on a state's door: the six actions, `notify.push`, `notify.mail`, `notify.sms`, `notify.slack`, `notify.teams` and `notify.chat`; whom one tells, people and groups by name, and whoever acts for them; what it says, and the link it carries; what comes back, who was reached and who was missed; a person's addresses, phones and channels, and who reads them; the server and its settings; escalation as a timed transition | **written**; the test of the manual defines its class with every push, and the test of the package `fado/notify` plays the case against a stand-in for the push services, never against the services themselves. `fadodb serve` carries out Send to the phone; the other five channels are named and carried out by nothing yet |
| [A way in for messages](manual/a-way-in-for-messages.md) | an inlet, for a system that speaks only its own language: a definition that says how a message proves who sent it and which one command it becomes; what its formulas read of a message; the three forms of a proof; from the operator's setting to the bank's notice, step by step; why a message sent twice is one commit; what a sender is answered, and what it is never told; the lines and the counts of the server; who may check, try, define and remove an inlet; what a server takes on | **written**; a test plays every step against a server: the check from the command line, the signed notice, each answer of the table, the lines and the counts |
| [Commands from a terminal](manual/commands-from-a-terminal.md) | `fadodb exec` and `fadodb file`, for a person, a script and an agent with a shell: a command sent to a server with the key of a user; how the tool is told the server and the key, and why the key is never an argument; a class defined from the file it was checked in; a command, its answer and a refusal; the object from a file or from standard input; an export as an Excel file, written in no locale, and as CSV for a program; the stream, an event to a line; a file put on a document and read back; the help of every command; how the tool ends | **written**; a test types every line of the chapter against a server, compares what the tool prints and opens the Excel file it writes |
| [The door for agents](manual/the-door-for-agents.md) | `fadodb mcp`, for an agent's program that speaks the Model Context Protocol: each command as a tool, sent to a server with the key of a user; setting an agent up with a user and a key of its own; the same door at the server itself, at `/mcp`, with a pass a person gives or a key, and what it refuses; a tool as the door lists it, and the marks that say whether it reads, writes or removes; what an agent reads, a refusal and no answer; keeping tools from an agent; waiting for a change, with `wait_for_changes`; files from a folder, with `put_file` and `get_file`; a document, and the flow of a class, shown in the conversation, with `show_document` and `show_flow`; the three commands that are no tool; the door tried by hand; the revisions of the protocol it speaks | **written**; a test makes every call of the chapter through the door against a server and compares what the agent reads, plays every refusal of the door at the server, has an agent wait while an invoice is submitted, and puts a scan from one folder and writes it into another, refusing every way out of a folder |
| [The agent runner](manual/the-agent-runner.md) | `fadodb agent`, the program that runs the commands a document asks for: a class that asks a model in a rule and is its own loop; the settings; how an administrator adds the runner and a person allows it; a block of the kind `do` and the results written back; by itself it writes only in a sandbox; where it stops: the budget, the ceiling, the person, the timer | **written**; a test plays the chapter against a server, with a stand-in for the model |
| [The stream of changes](manual/the-stream-of-changes.md) | being told of every event one may read of, without asking again and again: a whole small program with an agent that waits for invoices; what a stream is asked for and what an event says; who hears of what; the stream over HTTP, `POST /v1/subscribe`; coming back after a break without losing an event; how a stream ends; what is refused; what a server takes on; what it costs | **written**; a test runs the program, and another plays every table and every reply of the chapter against a server |
| [The bundle](manual/the-bundle.md) | for the developer of a page: a class in the person's words and its formulas compiled, in one call; asking for it, and the browser's cache; what it answers; whose words; the formulas and what each is given; what a page greys out, and why the server still decides; what only the server works out; what it never carries; what is refused | **written**; a test plays every table of the chapter against the engine, and the browser VM works out every answer of two stories from the bundle alone, each the server's |
| [The outbox and the worker](manual/the-outbox-and-the-worker.md) | a whole small program with an action that gets no answer and one that is refused; a row of the queue; how the worker runs it; what happens when an action fails; a dead action and sending it again; running the queue by hand; who may | **written**; a test runs the program and plays every table of the chapter |
| [The log of reads](manual/the-log-of-reads.md) | what a content administrator sees past a rule and every SQL statement: the reason asked, an entry for each call, what is and is not recorded, no trace and no answer, the command `reads` and who may send it, what a face asks of its person, what is refused | **written**; a test plays the chapter's story and every table of it against the engine |
| [The log of refusals](manual/the-log-of-refusals.md) | what a refused command leaves: an agent that believes a fake e-mail and tries to pay the wrong account; the entry, with the document as it stood, the rule and the values tried; who reads it; what leaves an entry and what does not; what an entry never holds; the same refusal again and again; the seal; what is refused | **written**; a test plays the chapter's story and every table of it against the engine |
| [Every log at once](manual/every-log-at-once.md) | the command `log`, for a database administrator: who did what, to what, when and how it ended, out of all twelve logs in one list; a payment that went to the wrong account, and what each log tells of it; asking for less and reading on; what an entry says, and that it never holds a value; which log holds what; the order; who reads it; what is refused | **written**; a test plays the chapter's story and every table of it against the engine |
| [Running it](manual/running-it.md) | a backup and putting it back, with what is gone and what runs twice; what a copy is, and a copy of a database that does not stop; what a program that died leaves; what `fadodb check` finds and does not find; how large the file gets; how fast the engine is, from [docs/perf](perf/README.md) | **written**; a test plays the chapter's story and every table of it against the engine, the tool and the performance pages |
| [A database on Postgres](manual/a-database-on-postgres.md) | a database as one schema of a Postgres database: its address; which program opens it; what Postgres has to offer; the password, kept out of a command's words; making, serving and checking one; the second user the read-only SQL command reads as, and what an analyst sees differently; the folder of the copy for the analytical engine; what differs from a database in a file | **written**; a test plays the story against a real Postgres: the database is made, served, asked in SQL and checked. The tables are not played |
| [Versions](manual/versions.md) | what a release may change and what it may not (ADR-0150): what holds today, before 1.0; the rule from v1.0.0 on and the fifteen things it covers; what a program does so that growth breaks nothing; what is not promised; how a database goes forward, and that there is no way back; the numbers; the three exceptions; how something is taken away; a part marked "may still change"; the kept lists | **written**; the promise begins at v1.0.0, which is not released, and no release has kept a list yet. A test plays the two refusals of a database the engine does not bring up and holds the chapter's numbers to the engine's |

## For agents

An agent works from the five skills under [`skills/`](../skills/README.md),
one for each role it can take: designing a class, working on
documents, trying what would happen, finding out how a process runs,
and keeping its own work as documents. All five are written. What
people see of a server is not the engine's, and its skill belongs to
the tool that builds faces (ADR-0060). A skill
shows one piece of work with the engine's own answers and says what
goes wrong most often; for the syntax it points here.

## About the project

| Page | What it is |
|---|---|
| [Architecture](architecture.md) | how the engine is built |
| [Decision records](adr/README.md) | why each thing is as it is, one decision at a time |
| [Performance](perf/README.md) | the budgets and the measurements of each release |
| [Roadmap](../ROADMAP.md), [changelog](../CHANGELOG.md) | what is done, what is next, what each release changed |
