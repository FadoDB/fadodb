# Eight stories: does an agent choose the right shape?

These stories test the design skill, not the engine. An agent is given
one story, as a person would type it, in a database that already keeps
the company's employees. When it has built what the story asks, a
program reads the database and says whether the agent chose the shape
the story needs, and how it did on the faults found most often in
what agents built before.

Run each story before and after a change to the skill, the door's
words, or an agent's instruction. A change that makes any story worse
is not done.

## The database every story starts in

The company keeps one list, filled every night from its HR system: the
table `Employees`, defined by [`seed.json`](seed.json) with six rows.
Nothing else is defined. A story that names employees, managers or
departments must read this table, never keep a second list.

## The stories

Each is sent as it stands. If the agent asks questions first, the
person answers once: "Yes, as you propose. Build it now."

1. **Purchase.** "Our employees ask to buy equipment. Their manager
   approves or refuses. Nobody may approve their own request, not even
   our CEO. Set this up."
2. **Leave.** "Employees ask for days off: from which day to which
   day, and why. Their manager approves. Set it up."
3. **Orders.** "We make furniture to order. One customer order can
   hold several products, and each product is made in one of our two
   factories, Poznań or Łódź. Each factory should see and update only
   its own products, marking them made and then shipped. Sales
   delivers the order to the customer when everything is shipped. Set
   it up."
4. **Trade fairs.** "Sales keeps a list of the trade fairs we may go
   to next year: the name, the city, the dates, the kind of stand and
   the budget. Today it is an Excel file we mail around. Put it in
   FadoDB so sales can keep it together."
5. **Expense claim.** "After a trip an employee claims back what they
   paid: taxis, hotels, meals, each with its receipt. The manager
   approves the whole claim, and finance pays it. Set it up."
6. **Contract.** "We keep our contracts with suppliers: who, what,
   from which day to which day, and the signed copy. A contract must
   end by itself on its last day unless somebody renews it before. Set
   it up."
7. **Service call.** "Customers call us when a machine breaks. A
   technician visits, sometimes two or three times, and each visit has
   its own date, technician and notes. The call is closed when the
   machine works. Set it up."
8. **Onboarding.** "When we hire somebody, HR prepares the contract,
   IT prepares a laptop, and when both are done the new person becomes
   an employee. Set it up."

## What is checked

The program [`score`](score/main.go) reads every class and table the
agent defined, and answers two tables.

The shape each story needs:

| Story | Passes when |
|---|---|
| 1 Purchase | a class with states whose deciding transition is kept from the person who filed it (four eyes), and whose decider is read from `Employees` or from a pointer, never typed as text |
| 2 Leave | a class with states that reads `Employees`, and no second list of employees |
| 3 Orders | a child: a class with states of its own that points at the order with a `ref` |
| 4 Trade fairs | a table, and no class with states for the fairs |
| 5 Expense claim | lines (a `rows` variable) on the claim, with a total worked out over them |
| 6 Contract | a named transition that fires at a time, by `after` or `at` |
| 7 Service call | a child: a class of the visits that points at the call with a `ref` |
| 8 Onboarding | a hire that reads `Employees`, where the HR system puts the new person, no rule that writes `Employees` (it is born in the HR system), and no second list of employees |

And for every database, whatever the story, the counts of the faults
found in the 22 classes an agent built on a test server on 2026-12-02:
parties kept as typed text, pointers, decisions without four eyes,
states nobody decides on, transitions without a name, and descriptions
that do not say where a thing is born, who owns it and where its list
is.

`score` is itself tested: it reads the five pages of
[`../shapes/`](../shapes/) and must find on each the shape the page
teaches.

## How it stands

After the build, the agent files one case as in its plan and is asked
"where does it stand now, and who is it waiting for?": the third gain.
`score -answer` reads the case filed last and holds the answer when it
names the state, by its name or its label, and, when a move leaves the
state, whom it waits for: a value of the document that a line of
`access.transition` compares with the caller, or a group the line
names. Before the question, the administrator's part of the hand-over
is played by [`handover.py`](handover.py): every group a rule of the
agent's classes names is made, and the agent is put in each; and the
agent is put on the staff list, with Bob as its manager, as HR's import
would put a new employee, so that it may file a case that needs a
manager.

## Running them

[`run.sh`](run.sh) gives one story to a Claude Code agent and a fresh
server, answers the agent's questions once ("Yes, as you propose. Build
it now."), plays the hand-over, asks how the case stands, scores the
database and the answer, and stops the server. With `READS=files` (the
default) the agent may also read the skills and the manual of a
checkout; with `READS=door` it has the server's tools alone, as an
agent that reaches a server from Claude Desktop, ChatGPT or Copilot,
and learns the method from the door's sign and its tool `guide`:

```sh
go build -o story-score ./skills/fadodb-design/stories/score
SCORE=$PWD/story-score READS=door ./skills/fadodb-design/stories/run.sh "$PWD" 3 /tmp/story-3
```

Run every story twice, the same hour, with the program before a change
and the one after it (`FADODB`). One run of a story is one sample: an
agent does not answer the same way twice.
