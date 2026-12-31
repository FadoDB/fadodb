# ADR-0137: A server makes its own sandboxes, has one from its first day, and takes back what was built there

- Status: Accepted (the owner, 2026-12-29: "accept ADR-0137, build step 1"); step 1 of its five steps, items 1 to 12, built on 2026-12-29, and step 2, items 13 and 14, on 2026-12-30 (the owner: "yes, start step 2, the agent working inside a sandbox"); item 23, added on 2026-12-30 (the owner: "yes, the agent may play a test person, in a sandbox only") and built the same day; step 3, items 16 to 19, the engine's part, on 2026-12-31 (the owner, asked whether to start it: "39 yes"); nothing of steps 4 and 5 (see "Settled while building"). Amends ADR-0110 (a sandbox is also made by a running server, and holds everything defined), ADR-0108 (an import takes a sandbox in place of a file, and brings rows and pages; step 3), ADR-0130 (the agent runner works in a sandbox of its server; step 2) and ADR-0059 (the settings gain `sandboxes`)
- Date: 2026-12-29

## Context

Acme's server is `acme`. Dan is a designer there, Olga an
administrator, Bob files expenses and Ann approves them.

On Friday Dan asks the agent for a second approval above 5,000 and goes
home. The agent changes the app, plays forty expenses as people it made
up, and mends what fails. On Monday Dan looks, lets Bob and Ann try it,
and takes it to `acme`. Bob's real expenses never met a test expense,
and `acme`'s log never held one.

The owner's words:

- 2026-12-20: "Maybe in Fado we should do it more professional and
  everything 'development' happens in a sandbox by default?"
- 2026-12-29: "yes, the server makes its own sandbox."
- 2026-12-29: "actually everything should start in a sandbox. Should is
  be a 'default' sandbox?", and then "27. yes, these four lines".

What stands in the way today, tried on a copy of a test database:

| Today | What it means for Dan |
|---|---|
| `fadodb sandbox new` is typed on the machine, while the server is stopped | neither Dan nor the agent can make one |
| It leaves out what belongs to no app: on the copy 6 classes, 5 actions and 1 way in for messages | the class that keeps the pages is one of them, so the sandbox has no screens at all |
| Every table arrives empty | an expense must name a cost centre, and there is none |
| An import brings definitions, or everything with every document | a changed page or a new row of approval limits cannot come back alone |
| The agent runner knows one server | it cannot work in the sandbox and answer Dan at home |

Making the sandbox took a tenth of a second. Served, it answered within
about a second and took 31 MB of memory at rest.

## Decision

### The sandbox

1. **The server makes it while it runs, and serves it beside itself**,
   as a second program with a file of its own. When the agent breaks
   something there, `acme` keeps working. It stops and starts with its
   server, and always runs the same version.
2. **Every server with sandboxes has one from its first day**, named
   `sandbox`. It is emptied, never removed.
3. **The operator says how many**, in the server's settings. No command
   changes it. Without the setting a server makes none, as today.

   ```json
   {
     "sandboxes": {
       "most": 3,
       "folder": "/srv/fado/acme/sandboxes",
       "url": "https://{name}-acme.fado.example",
       "outbound": {"connections": {"bank": ["test.bank.example"]}}
     }
   }
   ```

   At the limit the server refuses: "3 of 3 sandboxes: remove one
   first". Whoever runs servers for others writes the number there.
4. **Each has a name of its own in its address**. A browser
   keeps one sign-in for a host name, whatever the port: on `acme`'s own
   name, signing in to the sandbox would sign Dan out of `acme`.
5. **It sleeps when nobody uses it for 30 minutes**, and the next call
   wakes it. Its timers wait while it sleeps.
6. **It is backed up with its server**: it holds work that
   is nowhere else yet.

### What it holds

7. **Everything defined on the server, as it stands at one moment**:
   apps, classes, tables, actions, ways in for messages, schemas and
   words, with an app or without one. For each thing it keeps which
   version of the server's it came from.
8. **The pages come too**. A class may say that its documents
   belong to the design of an app, and which variable names the app:

   ```json
   {"name": "Face", "design_of": "app"}
   ```

   Such documents go into a sandbox, and come back with an import, as an
   app's design records do (ADR-0114).
9. **Each table says whether its rows go into a sandbox:**

   ```json
   {"name": "CostCentres", "app": "Expenses", "sandbox_rows": true}
   ```

   The designer decides, and the agent proposes. A table that says
   nothing arrives empty, and the sandbox names it, so that the agent
   fills it with made-up rows. Who may read a table does not tell:
   everybody may read `Employees`, which holds people, and only a few
   `ApprovalLimits`, which holds none.
10. **Nothing else comes**: no other document, no user, key, secret or
    comment, and no history.

### Who works in it

11. **Designers and administrators of the server are both in its
    sandboxes**, for as long as they are that on the server. They open one with a
    press and do not sign in again.
12. **Designers and administrators make a sandbox. Only an
    administrator removes one**, and is told first how many documents go
    with it.
13. **The agent stays at home and works there.** A command says where it
    is meant for:

    ```json
    {"class": "Expense", "values": {"what": "Train"}, "sandbox": "sandbox"}
    ```

    The server hands it on, in the name of whoever sent it, and the
    sandbox logs it as `dan~agent`. By itself the agent writes only in a
    sandbox, as today. The conversation, the key of the model and the
    count of its tokens stay on the server.
14. **An agent of Dan's own reaches it the same way**, over
    the connection Dan allowed: Claude, ChatGPT or another.
15. **People who accept the work are let in by name.** They come with
    the groups they have that day, by one invitation, and sign in at the
    sandbox, which says "Sandbox of acme". Its messages go only to the
    people in it.

23. **The agent may play a test person, in a sandbox only.** A class
    where nobody approves what they filed themselves takes two people to
    try. So a command that names a sandbox may also name whom it is
    played as there, a person made in that sandbox:

    ```json
    {"class": "Expense", "id": "E-1", "transition": "approve", "sandbox": "sandbox", "as": "test-ann"}
    ```

    The step is Test Ann's, with her groups. The sandbox's log says that
    she took it, and also that Dan's agent played her. Nobody who is a
    user of the server is ever played, and nobody at all outside a
    sandbox. Dan may do the same without an agent. (Added on 2026-12-30.)

### Back to the server

16. **Import takes a sandbox in place of a file.** It shows first what
    would change on the server, line by line: classes, tables, actions,
    pages, and the rows changed there in the tables of item 9. For
    example:

    ```
    class Expense       version 8, in place of 7 by olga
    page Expense form   changed
    ApprovalLimits      1 new row
    ```

    Dan ticks what goes. It goes in one commit, or not at all.
17. **Import gives Dan no right he lacks**. A row he may not
    write on the server is refused in the list, with the reason.
18. **What changed on both sides is said and never mixed**.
    The line shows both versions and is not ticked. Dan chooses one.
19. **When the server has something newer, the sandbox says so**, and one
    press brings it in, rows included, by the same list in the other
    direction.

### Test systems and starting again

20. **An action takes its address from its connection**, as it takes its
    key. In a sandbox its administrator sets the test address and the
    test key; until then nothing is sent. The address is shown, the key
    never. The operator's setting names the test hosts, and no other can
    be reached.
21. **"Empty the sandbox" removes every document whole**, with its
    history, its files and what waited to be sent. Apps, people, groups
    and connections stay, and so do the pages and the rows: they are the
    work. No other server has the command. The agent empties
    by itself only a sandbox nobody was invited into.
22. **A sandbox's log is no evidence.** It starts again at each emptying,
    and its first line says who emptied it and when.

## The order it is built in

Each step is shown running before the next one starts.

| Step | What can be seen after it |
|---|---|
| 1. The server makes, serves, lists and removes sandboxes; the default one; everything defined goes in, with pages and ticked rows (items 1 to 12) | Dan opens the sandbox and finds his apps there, with their screens |
| 2. The agent works in it (items 13, 14) | the agent builds and tries by itself, and answers in Dan's own conversation |
| 3. Import and bringing in what is newer (items 16 to 19) | the second approval arrives on the server |
| 4. Emptying, and people who accept (items 15, 21, 22) | Bob and Ann try it |
| 5. Test addresses (item 20) | a payment goes to the bank's test system |

## The ways not taken

- **A full second server with its own conversation.** Less new code. Dan
  would have two conversations and allow the agent twice, and the key of
  the model would lie in a second place.
- **The sandbox inside the server's own program.** No second program to
  start. One heavy question of the agent would then slow down or stop
  everybody's work.
- **No sandbox until somebody asks.** It saves a little memory. People
  would go on building on the server, since that is what they find.
- **All rows copied.** Nothing to tick. Real names and bank accounts
  would lie where the agent works alone and test people sign in.

- **The agent acts for a test person, as for Dan** (ADR-0053). It exists.
  The one who acts stays the agent then, with the agent's own groups, so
  the class still refuses the agent what it filed itself.
- **A test person with a key of their own.** An administrator would hand
  the agent a second connection for each of them, and the log would not
  say who sits behind it.

## Not decided here

- A server whose database is on Postgres: whether its sandbox is a file
  or a schema.
- Real documents in a sandbox. The command on the machine has it, for an
  administrator with a reason (ADR-0110); a button for it is not
  proposed.
- What a client's plan includes, and how many sandboxes.

## Consequences

- A designer may still change a class on the server itself. The sandbox
  then says that it is behind (item 19).
- The class and the table each gain one member, `design_of` and
  `sandbox_rows`. A database of today opens as before.
- A sandbox shares its machine with the server. It cannot stop the
  server's program, but it can take memory and disk from it.
- Every table of an app that exists today must be looked at once, to say
  whether its rows go along. The agent proposes the ticks and a designer
  confirms them.

## Settled while building

Step 1, on 2026-12-29.

1. **A sandbox runs as the program of its server, started again.** The
   server tells it over its standard input which file it serves, who the
   people of the server are and whom to let in. Nothing on the network
   can tell it that. It ends when its standard input does, so it does
   not outlive its server.
2. **It gets no secret of the server**, not even in its environment, and
   until step 5 it sends nothing outside: the action ends at once with
   `outbound_off`, whatever hosts the server may call. It takes no
   message from outside, sends no mail and reaches no phone.
3. **The settings do not take `sandboxes.outbound` until step 5**, so
   that nobody relies on what is not there.
4. **A definition is taken as the server keeps it.** Whether a program
   can carry an action out is asked when the action runs, not when the
   sandbox is made: otherwise one action of a program's own function
   would stop every sandbox.
5. **Documents and rows come as an import with data brings them**
   (ADR-0108): each document has one event, `imported`, whose reason
   says "imported from acme" and who created it. No rule fires.
6. **The people of the server come at the first opening**, each an
   administrator and a designer of the sandbox, with the groups they had
   that day. From then on their groups there are the sandbox's to
   change. One who is no longer a designer or an administrator of the
   server is disabled in the sandbox within seconds, which ends what
   they have open there. A person made in the sandbox itself is left
   alone.
7. **An opening is an address that works once, within a minute**, for
   the browser of the person who asked. An agent is refused one: whoever
   opens it is signed in as that person.
8. **A sandbox somebody follows is in use.** A page that listens to its
   stream of changes keeps it awake.
9. **The address.** `sandboxes.url` is needed when people reach the
   server from other machines, and the server says so when it starts. A
   server reached from its own machine alone has them at
   `http://NAME.localhost` and its port.
10. **The server touches no file it did not make.** A folder that stands
    where a sandbox would go refuses the making. A sandbox is made in a
    folder beside its place, which becomes its place when it is whole.
11. **`design_of` names a stored variable of the type `text` or
    `definition`.** A change of `sandbox_rows` alone is a new version of
    the table and moves no row.
12. **A database on Postgres makes no sandboxes**: the server refuses to
    start with `sandboxes` in its settings. `fadodb sandbox new` makes
    one of it, as before.

Step 2, on 2026-12-30.

13. **`sandbox` is a member of every command but `subscribe`**, on a
    server that makes sandboxes. The server takes it out and hands on the
    rest, with the time the caller gave it. The answer is the sandbox's
    own. The door for agents shows the member in each tool, and says on
    its sign that work is built and tried there first.
14. **In `preview_remove` the member had a meaning already.** Alone it
    names the sandbox whose removal is asked about; beside `class`, `app`
    or `table` it names the sandbox that thing is in. Step 3 names the
    sandbox an import is taken from with another member, since `sandbox`
    in `import_app` is where the import is carried out.
15. **Who is handed on**: a designer or an administrator of the server,
    and the agent such a person connected, which acts there as
    `dan~claude.ai` for Dan. A service, and an agent with a key of its
    own, is refused with `forbidden`: item 11 lets in people. What the
    caller may do is decided in the sandbox, by the groups the person has
    there.
16. **The sandbox takes the server's word for who sends.** The server
    gives each run of a sandbox a secret made for it, over its standard
    input, and sends it with every command it hands on. Nobody else can
    say at a sandbox who they are without a key, a session or a pass.
17. **An agent becomes a user of the sandbox at its first command**, with
    no key and no document that says it acts for Dan: the server vouches
    for the two while the sandbox runs. When the grant ends on the
    server, nothing more of that agent is handed on.
18. **Where a refusal is kept.** One the sandbox gave is in the
    sandbox's log of refusals, and one the server gave, because the
    caller is in no sandbox or there is none of that name, in the
    server's. The server's keeps the command and the name of the sandbox
    and not what was in the command.
19. **When no answer comes from the sandbox** the server answers
    `storage` and says that nobody knows whether the command was carried
    out. The same `key` sent again makes no second commit.
20. **A command that leaves the member out is carried out on the
    server.** Nothing remembers the sandbox of the command before, so one
    command always says all there is to know about it.
21. **The runner (ADR-0130) runs a command that writes when it names a
    sandbox**, though its server is none, and tells a model that left the
    name out how to give it. It makes no sandbox by itself:
    `make_sandbox` writes on the server.
22. **`show_document` and `show_flow` take no `sandbox`.** Their page has
    buttons, which send their commands to the server.

Item 23, on 2026-12-30.

23. **`as` is taken only beside `sandbox`**, and is no member of any
    command otherwise: who calls is still never in the command. The
    server refuses the id of any user it has itself, whether they are in
    its sandboxes or not, and hands the name on with the command. The
    sandbox takes it from its server alone, and at its own door refuses
    it as any server does. It refuses whoever came to it from the server,
    whoever is disabled, and an agent or a service. Each refusal is
    `forbidden` at `/as`, or `unknown_user` for a person who is not
    there.
24. **Who played whom has a log of its own**, `played`, the twelfth that
    `log` reads (ADR-0139). An entry holds who played, for whom, as whom,
    which command and what it was about. It is written before the command
    is carried out, so that a read and a refusal have one too, and a
    command whose entry cannot be written is not carried out. How the
    command ended is in the log it wrote itself, or in the log of
    refusals, as the test person's.
25. **An event says it too.** Each event that a played command wrote is
    tied to the entry in the same commit, and `events`, `subscribe` and
    `wait_for_changes` answer `played_by` on it; the views of `SQL` do
    not. The column `actor_for`
    could not hold it: the engine reads that column back as whom the
    actor acted for, when it works out how a value came about. What a
    queued action does later names the event it came from, and no player.
26. **The person is a user like any other**, made with `create_user` in
    the sandbox. A class sees no difference: `USER()`, `INGROUP` and
    `CREATEDBY()` answer the test person's, and `ACTINGFOR()` nobody.
27. **On a database that is no sandbox the two tables stay empty.** An
    event written there costs one comparison more.

Step 3, items 16 to 19, on 2026-12-31.

28. **The two commands of an import take the sandbox**: `preview_import`
    and `import_app` with `from_sandbox` in place of `package`, and in a
    sandbox with `from_server`. No new command, and one list for both
    ways.
29. **What was changed is worked out from three things**: what one side
    holds, what the other holds, and what both held when they last held
    the same, which the sandbox remembers by a hash of each definition,
    page and row. A thing both hold the same has no line, whoever changed
    it first. A sandbox made before this keeps versions and no hashes, and
    goes by those; which side changed a row nobody can then say, so one
    that differs counts as changed on both.
30. **A row is one thing.** The line is of the table, with how many rows
    are new, changed, and changed on both sides. One row changed on both
    makes the line one that is not taken by itself.
31. **An import removes nothing.** What is gone on the other side has a
    line that says `removed` and cannot be taken. To remove it here is
    `remove_class` and its kind, with what they ask first.
32. **A line is taken as it was seen.** The list names each line with a
    stamp of what both sides held. When either changed since, the import
    is refused with `stale_version`, so nothing goes that nobody has seen.
33. **A refused line refuses only what is asked for.** Taken by itself an
    import leaves refused lines out, and with them what needs them. A
    line the caller names that is refused refuses the import, and nothing
    is written.
34. **What Dan may do is asked line by line** (item 17). A page: the
    class's rule for making or changing it, on the page as it stands here,
    and for a state it enters a transition the caller may take; a state no
    transition leads to is refused, so an import takes back no step that
    was made here. Rows: the table's rule for writing. An inlet: an administrator. Design records
    are a designer's, as in an import of a package. The list itself tells
    no title and no key of a row the caller may not read here.
35. **A changed page is its next version here.** Who made it and when
    stays. A new page has one event, `imported`, which counts it as one
    that arrived. A page that was here has the event of any change, a
    `set`, or the transition into the state it enters, so the flow, the
    throughput and the stays do not count it as made again. The reason of
    each says the sandbox, and who wrote the page there and when. The same
    holds for a design record a package gives another version (ADR-0114,
    item 14). A page that was deleted here does not come again under its
    id. A design record the engine sent to review by itself is no change.
36. **Each version says the sandbox, or the server, it came from**, under
    `imported` (ADR-0120), by a member of its own beside `package`, and
    keeps it after the sandbox is removed.
37. **The two programs ask each other over the pipe the server started the
    sandbox with**, and a file goes through a folder in the sandbox's own.
    Neither waits for the other while its own commits wait. Files are
    brought first, only those of the lines that go, and kept under their
    hashes, as those of a package are. An import whose sandbox does not
    hear of it is made all the same.
38. **An inlet is changed on the server.** A sandbox takes no message from
    outside, and a program that takes none defines no inlet. One that is
    newer on the server comes into the sandbox as it is.

What a designer meets until the later steps are built: the sandbox is not
emptied (step 4), and its actions reach no test system (step 5).

## Performance

Measured once on 2026-12-29, on a developer's machine, on a copy of a
demonstration database of 5.9 MB: 6 apps, 17 classes, 8 screens.

| What | Measured |
|---|---|
| making a sandbox, from the command to its answer | 47 ms |
| its file | 1.7 MB |
| the first request to one that sleeps | 55 ms |
| the memory of one that is awake, at rest | 35 MB |

On 2026-12-31, on the same machine, the list of an import on a database
of 154 classes, 201 pages and 10,000 rows of tables that say
`sandbox_rows`, both sides awake: 76 to 89 ms, of which the server's
commits wait for about 25 ms while it reads what it holds, and again
while it works the lines out. Twelve such lists at once of some 3,000
rows, six each way between two programs: about 100 ms for all.

A server without `sandboxes` in its settings does nothing it did not do
before; one with them compares the name in `Host` once for each request.
The core program grows by 385,024 bytes, from 20,746,402 to 21,131,426,
more than its budget of 20 MB had left, so ADR-0140 makes the budget 25
MB. About two fifths of the added code is the standard library's, for
the reverse proxy and for starting a program, and the rest is this
decision's own.
