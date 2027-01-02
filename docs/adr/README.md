# Architecture decision records

One file per decision. A record is never edited after acceptance; a change is
a new record that amends or supersedes the old one, and the old one's status
line says so. Copy `0000-template.md` to start.

| ADR | Title | Status |
|---|---|---|
| [0001](0001-license-and-name.md) | License and name | Accepted, license superseded by 0061 |
| [0002](0002-pure-go-core-and-dependency-budget.md) | Pure-Go core and dependency budget | Accepted, amended by 0017, 0072, 0140 |
| [0003](0003-bytecode-as-interchange-format.md) | Bytecode as the interchange format | Accepted, amended by 0029, 0037, 0046, 0070 |
| [0004](0004-number-semantics.md) | Number semantics: float64 with Excel rules | Accepted, amended by 0019, 0022, 0024 |
| [0005](0005-blank-semantics.md) | Blank and null semantics | Accepted |
| [0006](0006-event-log-as-source-of-truth.md) | Event log as the source of truth | Accepted, amended by 0014, 0026, 0044 |
| [0007](0007-one-table-per-class.md) | One table per document class | Accepted, amended by 0014 |
| [0008](0008-statechart-semantics.md) | Statechart semantics, SCXML subset | Accepted, amended by 0039, 0040, 0047, 0068, 0131 |
| [0009](0009-action-execution-model.md) | Action execution model: synchronous versus outbox | Accepted, amended by 0027, 0044, 0045 |
| [0010](0010-security-rules-as-predicates.md) | Security rules compiled to SQL predicates | Accepted, amended by 0027, 0028, 0041, 0046, 0049, 0052 |
| [0011](0011-one-json-command-set.md) | One JSON command set over HTTP, WebSocket and C ABI | Accepted, amended by 0025, 0026, 0027, 0033, 0045, 0046 |
| [0012](0012-performance-gates.md) | Performance budgets and gates | Accepted, amended by 0030, 0072, 0140 |
| [0013](0013-document-variables-and-types.md) | Document variables and the type system | Accepted, amended by 0019, 0022, 0023, 0031, 0034, 0047, 0068, 0075 |
| [0014](0014-document-tables.md) | Document tables: current, history, child tables and views | Accepted, amended by 0026, 0031, 0039, 0040, 0043, 0047, 0075, 0152 |
| [0015](0015-commits-and-recalculation.md) | Commits, recalculation modes, defaults, reset and refresh | Accepted, amended by 0020, 0025, 0040, 0043, 0076, 0078 |
| [0016](0016-explicit-tables-and-query-functions.md) | Explicit tables, storage bindings, LOOKUP and QUERY | Accepted, amended by 0020, 0036, 0037, 0046, 0068, 0076, 0079 |
| [0017](0017-duckdb-as-the-analytical-engine.md) | DuckDB as the analytical engine, full and lite builds | Accepted, amended by 0035, 0072, 0089, 0140 |
| [0018](0018-class-metadata-layouts-and-wire-format.md) | JSON for definitions and interchange: class metadata, layouts and the wire format | Accepted, amended by 0022, 0023, 0028, 0031, 0032, 0033, 0034, 0039, 0043, 0047, 0068, 0069, 0070, 0077, 0142, 0143, 0131 |
| [0019](0019-formula-language-semantics.md) | Formula language semantics: grammar, types, coercion, comparison, dates, text, composites and errors | Accepted, amended by 0021, 0022, 0023, 0024, 0031, 0043, 0047, 0050, 0076 |
| [0020](0020-query-function-execution.md) | LOOKUP and QUERY execution: one engine call per invocation | Accepted, amended by 0036, 0037, 0046, 0076, 0089 |
| [0021](0021-size-limits.md) | Size limits: one text limit per database, enforced before building | Accepted, amended by 0033 |
| [0022](0022-exact-decimal-int-and-money.md) | Exact numbers: decimal, int and money | Accepted |
| [0023](0023-calendar-day-datetime-and-enum-values.md) | A date is a calendar day, a datetime an instant, an enum a text with a value set | Accepted |
| [0024](0024-division-by-zero-is-an-error-and-iferror.md) | Division by zero is an error, and IFERROR catches one | Accepted |
| [0025](0025-evaluate-without-committing.md) | Evaluate a class or a document without committing | Accepted, amended by 0042, 0043, 0048, 0049, 0131 |
| [0026](0026-idempotency-keys-business-dates-and-the-transition-event.md) | Idempotency keys on commands, a business date on events, and the transition event | Accepted, amended by 0040, 0044, 0045, 0047, 0048, 0049, 0050, 0078, 0108, 0131, 0148 |
| [0027](0027-principal-from-the-embedder-and-registered-executors.md) | The principal comes from the embedder; action executors are registered | Accepted, amended by 0044, 0045, 0049, 0050, 0051, 0052, 0053 |
| [0028](0028-field-level-rights-per-state.md) | Field-level rights per state | Accepted, amended by 0041, 0069, 0070, 0076, 0078, 0131 |
| [0029](0029-browser-vm-as-one-plain-javascript-file.md) | The browser VM ships as one plain JavaScript file | Accepted |
| [0030](0030-benchmark-gate-measures-the-minimum-over-placements.md) | The benchmark gate measures the minimum over code placements | Accepted, amended 2026-11-28 |
| [0031](0031-named-schemas-and-object-values.md) | Named schemas and object values | Accepted, amended by 0068 |
| [0032](0032-predefined-vocabulary-and-object-presentation.md) | A predefined vocabulary of objects, and how an object is presented | Accepted, amended by 0069 |
| [0033](0033-attachments-as-file-values-behind-a-blob-store.md) | Attachments are File values; the bytes live behind a blob store | Accepted, amended by 0049, 0052, 0055, 0067, 0107 |
| [0034](0034-range-constraints-on-numeric-variables.md) | Range constraints on numeric variables | Accepted, amended by 0069 |
| [0035](0035-sqlite-is-the-transactional-store.md) | SQLite is the transactional store, by measurement | Accepted, amended by 0139 |
| [0036](0036-in-memory-index-for-lookups-in-commits.md) | An in-memory index serves LOOKUP inside commits, by measurement | Accepted |
| [0037](0037-explicit-tables-and-the-compiled-lookup.md) | Explicit tables bound to SQLite and the compiled LOOKUP | Accepted, amended by 0046, 0051, 0080, 0082, 0084, 0099, 0132, 0152 |
| [0038](0038-the-filter-and-the-read-only-sql-endpoint.md) | The filter and the read-only SQL endpoint | Accepted, amended by 0049, 0051, 0067, 0075, 0076, 0135, 0152 |
| [0039](0039-class-versions-terminal-states-and-migrations.md) | Class versions, terminal states and migrations | Accepted, amended by 0040, 0043, 0051 |
| [0040](0040-transitions-as-commits.md) | Transitions as commits: the command, eventless chains and state visits | Accepted, amended by 0043, 0047, 0048, 0078, 0135 |
| [0041](0041-field-rights-and-transition-rules-in-the-go-api.md) | Field rights and transition rules in the Go API | Accepted, amended by 0049, 0052, 0078 |
| [0042](0042-a-moment-the-caller-chooses.md) | A moment the caller chooses, for previews and reads | Accepted, amended by 0139 |
| [0043](0043-rules-inside-the-commit.md) | Rules inside the commit: triggers, synchronous actions and triggered variables | Accepted, amended by 0044, 0078 |
| [0044](0044-the-outbox.md) | The outbox: what a commit queues, the worker and the engine's own actions | Accepted, amended by 0047, 0049, 0050, 0051, 0132, 0148 |
| [0045](0045-actions-are-an-extension-point.md) | Actions are an extension point: definitions, declared HTTP actions, registered Go actions, connections and results | Accepted, amended by 0051, 0085, 0107, 0147 |
| [0046](0046-formulas-that-read-other-documents.md) | Formulas that read other documents: a class as the source of LOOKUP, with COUNT, SUM, MIN and MAX | Accepted, amended by 0051, 0075, 0076, 0078, 0081, 0142 |
| [0047](0047-time.md) | Time: a document's life in formulas, what is due, and timed transitions | Accepted, amended by 0052, 0131 |
| [0048](0048-moving-many-documents-in-one-command.md) | Moving many documents in one command: `TransitionMany`, the refused reported and the rest moved | Accepted, amended by 0078, 0136 |
| [0049](0049-who-may-see-create-change-and-delete-a-document.md) | Who may see, create, change and delete a document | Accepted, amended by 0052 |
| [0050](0050-person-agent-or-service-and-for-whom.md) | Person, agent or service, and for whom it acts | Accepted, amended by 0053 |
| [0051](0051-who-may-define-operate-and-query.md) | Who may define, operate and query, and the rules of a table | Accepted, amended by 0052, 0067, 0083, 0132, 0142 |
| [0052](0052-system-groups-and-the-content-administrator.md) | System groups: who runs the database, who designs, who reads everything and who may act on any document | Accepted, amended by 0057, 0059, 0067, 0083, 0120 |
| [0053](0053-acting-for-somebody.md) | Acting for somebody: a recorded substitution for people and assistants | Accepted, amended by 0071 |
| [0054](0054-the-screen-on-a-layout-component.md) | The screen on a layout component: `mobile` and `desktop` | Withdrawn by 0069 |
| [0055](0055-the-command-set-on-the-wire.md) | The command set on the wire: every command, its JSON, and one address each | Accepted, amended by 0057, 0058, 0059, 0063, 0065, 0067, 0070, 0074, 0077, 0076, 0078, 0079, 0082, 0083, 0086, 0088, 0064, 0099, 0105, 0106, 0108, 0120, 0136, 0135, 0139, 0142, 0131, 0150, 0151 |
| [0056](0056-one-database-for-each-customer.md) | One database for each customer, and a server that serves one database | Accepted |
| [0057](0057-users-groups-and-keys.md) | Who is calling: users, groups and keys, kept in the database | Accepted, amended by 0071, 0086, 0088, 0106, 0151 |
| [0058](0058-the-stream-of-changes.md) | The stream of changes: the log read forward, over plain HTTP | Accepted, amended by 0067, 0064 |
| [0059](0059-fadodb-serve.md) | `fadodb serve`: one database, what it is told when it starts, and what it refuses | Accepted, amended by 0065, 0071, 0088, 0136, 0137 |
| [0060](0060-the-organisations-rule-book.md) | The organisation's rule-book: the things it keeps and the look of its faces | Accepted |
| [0061](0061-apache-license.md) | License: Apache 2.0 | Accepted |
| [0062](0062-commands-from-a-terminal.md) | Commands from a terminal: `fadodb exec` | Accepted |
| [0063](0063-the-flow-of-a-class.md) | The flow of a class in one call | Accepted, amended by 0099 |
| [0064](0064-the-door-for-agents.md) | The door for agents: `fadodb mcp`, each command a tool | Accepted, amended by 0071, 0109, 0119, 0151 |
| [0065](0065-a-way-in-for-messages-from-outside.md) | A way in for messages from outside: an inlet, a definition the server runs | Accepted, amended by 0085 |
| [0066](0066-what-the-servers-budget-is-measured-beside.md) | What the server's budget is measured beside: the Go API called by a request | Accepted |
| [0067](0067-the-log-of-reads.md) | The log of reads: what a content administrator sees past a rule, and every SQL statement | Accepted, amended by 0099, 0136, 0139, 0146 |
| [0068](0068-what-a-class-says-to-people.md) | What a class says to people: labels, The List, formats, descriptions and other languages | Accepted, amended by 0069, 0077, 0083 |
| [0069](0069-the-screen-is-the-faces-and-a-class-has-sections.md) | The screen is the face's, and a class has sections | Accepted |
| [0070](0070-the-bundle.md) | The bundle: a class, its words and its compiled formulas in one call | Accepted, amended by 0076, 0151 |
| [0071](0071-signing-in.md) | Signing in: passwords, company sign-on, sessions and passes for agents | Accepted, amended by 0073, 0088, 0106, 0122, 0136, 0139, 0146 |
| [0072](0072-the-size-budget-of-the-core-program.md) | The size budget of the core program: 20 MB | Accepted, amended by 0140 |
| [0073](0073-the-server-hands-out-the-pages-of-a-face.md) | The server hands out the pages of a face from a folder, and has none of its own | Accepted, amended by 0135 |
| [0074](0074-the-engine-hands-out-its-list-of-functions.md) | The engine hands out its list of functions | Accepted |
| [0075](0075-the-engine-makes-its-own-indexes.md) | The engine makes its own indexes, and says which question it cannot serve | Accepted, amended by 0105 |
| [0076](0076-a-value-worked-out-when-it-is-read.md) | A value worked out when it is read: the mode `live`, the list of other documents, and what a `ref` compares with | Accepted, amended by 0078, 0105, 0135 |
| [0077](0077-the-app.md) | The app, a name for the classes that belong together | Accepted, amended by 0079, 0108, 0142 |
| [0078](0078-a-decision-stands-on-what-the-document-holds.md) | A decision stands on what the document holds: the version a command saw, who may bring a value again, and what a condition saw | Accepted, amended by 0099 |
| [0079](0079-a-table-belongs-to-an-app.md) | A table belongs to an app | Accepted |
| [0080](0080-a-column-added-to-a-table-in-use.md) | A column added to a table in use | Accepted, amended by 0084 |
| [0081](0081-functions-over-a-list.md) | Functions over a list, each with its SQL from the start | Accepted |
| [0082](0082-removing-rows-and-removing-a-table.md) | Removing rows and removing a table | Accepted, amended by 0083 |
| [0083](0083-who-removed-a-table-and-when.md) | Who removed a table or words, and when | Accepted |
| [0084](0084-changing-a-table-that-holds-rows.md) | Changing a table that holds rows | Accepted |
| [0085](0085-lists-in-and-out.md) | Lists in and out: the lines of a message, the lines of a request | Accepted |
| [0086](0086-a-group-is-a-record-of-its-own.md) | A group is a record of its own | Accepted, amended by 0151 |
| [0087](0087-a-database-made-with-a-starter.md) | A database made with a starter | Withdrawn by the owner |
| [0088](0088-people-sign-in-with-a-passkey.md) | People sign in with a passkey, invited by a link | Accepted |
| [0089](0089-the-copy-beside-the-documents.md) | The copy beside the documents: how the analytical engine is fed and asked | Accepted |
| [0090](0090-totals-by-group-in-a-query.md) | A total among the columns of a QUERY: one line for each group | Accepted, amended by 0081, 0105 |
| [0091](0091-a-kept-value-that-follows-its-table.md) | A kept value that follows its table | Accepted |
| [0092](0092-the-app-system-and-its-tables.md) | The app System and its tables: what the database holds, read as any table | Accepted, amended by 0135, 0151 |
| [0093](0093-a-kept-value-that-follows-the-clock.md) | A kept value that follows the clock, and the time zone of a database | Accepted |
| [0094](0094-the-rows-of-a-table-stay-in-the-store.md) | The rows of a table stay in the store, and the copy holds them too | Accepted, amended by 0099 |
| [0095](0095-how-the-stays-of-a-state-spread.md) | How the stays of a state spread: the middle stay and the slow tenth | Accepted |
| [0096](0096-made-and-finished-in-each-period.md) | How many documents were made and finished in each period | Accepted, amended by 0099 |
| [0097](0097-the-paths-documents-took.md) | The paths documents took | Accepted, amended by 0099 |
| [0098](0098-comments-on-a-document.md) | Comments on a document | Accepted, amended by 0121, 0151 |
| [0099](0099-where-a-value-comes-from.md) | Where a value comes from, and the documents behind a number | Accepted |
| [0101](0101-the-library-of-c.md) | FadoDB in a program of any language: the library of C | Accepted |
| [0102](0102-the-programs-own-actions-and-the-library-with-duckdb.md) | The program's own actions through the library, and the library with DuckDB | Accepted |
| [0103](0103-the-seal-of-the-log.md) | The seal of the log: what happened, nobody alters unseen | Accepted, amended by 0136, 0139, 0146, 0148, 0150 |
| [0104](0104-the-postgres-store.md) | The Postgres store: one store, and Postgres under it | Accepted, amended by 0139 |
| [0105](0105-a-readers-condition-on-a-list.md) | A reader's own condition on a list: the command `live` takes a `where` | Accepted |
| [0106](0106-whoami-says-what-the-caller-acts-with.md) | whoami says what the caller acts with: the groups of an agent a person connected | Accepted |
| [0107](0107-an-action-sends-a-file.md) | An action sends a file the document holds: a parameter of the type file, its bytes as base64 in the body | Accepted |
| [0108](0108-an-app-exported-and-imported.md) | An app exported from one database and imported into another, with or without its documents | Accepted, amended by 0120, 0137, 0142 |
| [0109](0109-a-document-shown-in-the-conversation.md) | A document shown in the conversation: the door offers one page, and the tool show_document | Proposed, amended by 0119 |
| [0110](0110-a-sandbox-made-from-a-database.md) | A sandbox made from a database: its apps by their packages, its groups, no document, and the database knows it is a sandbox | Accepted, amended by 0137 |
| [0111](0111-a-document-carries-its-link.md) | A document carries its link: where it opens, from the server's url and its folder of pages | Proposed |
| [0112](0112-free-tables.md) | Free tables: people make tables in an app, and the app says who may | Proposed |
| [0113](0113-pictures.md) | Pictures: the schema `Image`, measured and made small by the server | Accepted |
| [0114](0114-an-app-keeps-its-design.md) | An app keeps its design: the plan, the decisions and the notes, as documents the engine brings | Accepted |
| [0115](0115-reaching-the-lines-of-a-document.md) | Reaching the lines of a document: brackets, and QUERY over the lines of many documents | Proposed |
| [0116](0116-relations-with-a-role.md) | Relations with a role: a document names another document by class and id in a pointer variable, and the document named reads, moves and is moved by those that name it | Proposed |
| [0117](0117-a-table-names-the-document-that-wrote-a-row.md) | A table names the document that wrote a row: two columns the engine fills, and the row's history | Proposed |
| [0118](0118-telling-people-what-waits-for-them.md) | Telling people what waits for them: six actions of the server, to people and groups by name, and to their deputies | Proposed |
| [0119](0119-a-flow-shown-in-the-conversation.md) | A flow shown in the conversation: the tool show_flow draws a class, stored or a draft, on the door's one page | Proposed |
| [0120](0120-a-version-says-the-import-that-made-it.md) | A version says the import that made it: the package it came in, beside who defined it and when | Accepted |
| [0121](0121-comments-on-words-and-suggestions.md) | Comments on words, threads and suggestions: a comment on chosen words, replies and resolve, and a suggestion accepted or rejected in one commit | Accepted, amended by 0151 |
| [0122](0122-an-agent-signs-in-as-itself.md) | An agent signs in as itself: its id and a key, at the token address, as OAuth's client credentials | Accepted |
| [0123](0123-what-waits-for-somebody.md) | What waits for somebody: one command over every class, from the lines each class has, answered for the caller or for whoever the caller acts for | Accepted |
| [0124](0124-in-person.md) | In person: one word on the class, a state and a transition keeps a step for the person the lines name, and refuses whoever acts for them | Accepted |
| [0125](0125-a-rules-otherwise.md) | A rule's otherwise: one word on a rule that has a condition, a list of actions that run when the condition does not hold, decided by the one asking of it | Accepted |
| [0126](0126-a-connector-told-and-tried.md) | A connector, told and tried: whether a secret is there, `set_secret` for an administrator, the messages of an inlet kept for 30 days, and a real test message through the real way | Accepted |
| [0127](0127-plain-refusals-for-those-who-talk-to-outsiders.md) | Plain refusals for those who talk to outsiders: one word on a user, `outside`; its refusals keep their code and lose the line, in the class's words; it reads classes without their lines | Accepted, amended by 0151 |
| [0128](0128-a-pointers-choices.md) | A pointer's choices: one word on a `ref`, `choices`, names a live list of its class; the engine refuses a pick outside it, and a page offers its rows | Accepted |
| [0129](0129-an-action-belongs-to-an-app.md) | An action belongs to an app: an action says its app, as a class and a table do; a package holds the app's actions, called or not, and names one of another app as needed | Withdrawn by the owner |
| [0130](0130-the-agent-runner.md) | The agent runner: a class asks a model in a rule, a text asks for a command in a block of the kind `do`, and the program `fadodb agent` runs it through the door, for the person and never as more, by itself only in a sandbox | Accepted, amended by 0137, 0143 |
| [0131](0131-making-and-saving-are-named-transitions.md) | Making a document and saving one are named transitions: a transition may leave `start`, the place a document is before it is made, and a transition with no `to` stays in its state; a class of today keeps both under the names `create` and `save` | Accepted |
| [0132](0132-a-tables-rule-tells-an-action-from-a-hand.md) | A table's rule tells an action from a hand: one function in a table's `write` rule, `ACTIONOF`, is TRUE when an action of the named class asks | Accepted |
| [0133](0133-what-others-depend-on-is-not-deleted.md) | What others depend on is not deleted: a class says whether its documents may be deleted, a pointer says whether it blocks, goes with or is emptied, a refusal names its blockers, and a class and an app are removed with what is their own | Accepted |
| [0134](0134-whose-secret-and-what-it-used.md) | Whose secret a request goes with, and what it used: a connection the operator lends its secrets for has the organisation's own beside them, `set_connection` chooses and a request never falls back; the settings say what to count in a reply, every reply is counted whichever action asked, and `usage` adds it up | Accepted, amended by 0139, 0141, 0146, 0147 |
| [0135](0135-a-list-over-every-class.md) | A list over every class, `SystemDocuments`, for `QUERY`, `LOOKUP`, `query` and `count`; a class that is read and keeps nothing answers its live lists from the `values` it is given; titles and a count beside a list; what the server sends is compressed, and every answer tells how long it took | Accepted; items 1 to 6, the list over every class, and 7 to 9, `live` on `values`, are built |
| [0136](0136-a-refusal-is-kept.md) | A refusal is kept: every refused command leaves a sealed entry with who tried what, for whom, on which document, with which values and which rule refused it; `refusals` answers them, to whoever may read the document | Accepted, amended by 0139, 0146 |
| [0137](0137-a-server-makes-its-own-sandboxes.md) | A server makes its own sandboxes, has one from its first day, and takes back what was built there: everything defined goes in, with the pages of the apps and the rows of the tables that say so; each has an address of its own and sleeps when nobody uses it; a step may be played there as a test person | Accepted; steps 1 and 2 of 5 built, and item 23 |
| [0138](0138-what-a-use-costs-and-where-it-stops.md) | What a use costs, and the limit it stops at: the operator gives rates in the settings and the engine knows none, the cost is one more number kept with each reply, a person sets a limit a month on a connection, and at it the actions wait until it is raised or the month ends | Accepted, amended by 0141, 0147 |
| [0139](0139-where-the-logs-are-kept.md) | Where the logs are kept and how they are written: in the database of the documents, SQLite in the core and Postgres in the full version; the entries that belong to no change are saved together by a writer of their own; the database refuses to change or remove an entry; one command, `log`, reads every log | Accepted, amended by 0146 |
| [0140](0140-the-size-budget-of-the-core-program-25-mb.md) | The size budget of the core program: 25 MB | Accepted |
| [0141](0141-one-limit-for-several-connections.md) | One limit for several connections: one word in the settings, `with`, counts a connection with another, at the same rates, and the two share the limit a person sets over either | Accepted |
| [0142](0142-free-classes.md) | Free classes: people make classes in an app, and such a class shows nobody more than they may read: the app says who may under `classes.define`, a class says `free`, it reads other documents and tables in a live variable only and has no rules, and its maker and the designers change and remove it | Accepted |
| [0143](0143-a-state-an-agent-works.md) | A state an agent works: a state says in words what an agent is asked to do there, with `agent` under `states`; the lines say who, as for a person, and the engine does nothing with the word but keep it and answer it; `waiting` answers the instruction; the agent runner makes its own piece of work for a document in such a state, and one entry of its settings serves them all | Accepted |
| [0146](0146-how-long-a-log-is-kept.md) | How long a log is kept, and its monthly parts: for good, unless whoever runs the database gives the reads, the refusals, the sign-ins or what was used a time in months; a log goes by whole months and what went is written down; on Postgres such a log is kept in a part for each month, and on SQLite its old entries are removed a little at a time | Accepted |
| [0147](0147-which-app-a-use-is-for-and-the-news-of-a-limit.md) | Which app a use is for, the most a limit may be, and the news of a limit: a rule's step names the app with `app`, the operator says `most` and `included` in the settings, each administrator is told once that a limit is near and once that it is reached, and `remove_secret` takes the organisation's own secret away | Accepted |
| [0148](0148-the-reason-of-a-failed-action-is-kept-with-its-event.md) | The reason of a failed action is kept with its event: `action_failed` carries the code and the message in two new columns of `events`, for good and under the seal; whoever reads the document's events reads them, an outside caller the code alone; the schema becomes 18 | Accepted |
| [0149](0149-the-engine-keeps-the-generic-ways-in-and-out.md) | The engine keeps the generic ways in and out; what knows a system lives outside it: a connector to a named system is a package of definitions or a driver beside the engine; a token that runs out, answers in pages and a vendor's "try later" stay out of the engine for 1.0; telling people stays as it is | Accepted |
| [0150](0150-what-1-0-promises-and-how-a-change-is-made-after-it.md) | What 1.0 promises, and how a change is made after it: one rule for a list of fifteen things, each may gain and loses nothing through 1.x; what is outside the promise; a database goes forward from v0.7.0 on; three exceptions; taking away only in 2.0; a kept list and a test that hold the engine to it; a part may be marked "may still change" | Accepted |
| [0151](0151-what-an-outside-user-may-send-and-that-it-sees-none-of-the-companys-people.md) | What an outside user may send, and that it sees none of the company's people: an outside user sends the commands of a short list and no other, a new command is closed to it until a record opens it; no answer to it names another user; the lists of users and groups, the comments and how the work runs are closed to it; a test asks every command as an outside user | Accepted |
| [0152](0152-a-name-that-begins-fado-is-the-engines.md) | A name that begins fado_ is the engine's, and a view under one is read by a second name: a new class or table so named is refused, every table the engine adds is named so, and a database that holds a class or a table under such a name keeps it, with what SQL reads of it under its name and `$` | Accepted |
