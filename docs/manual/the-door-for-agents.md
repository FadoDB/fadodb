# The door for agents

`fadodb mcp` offers the commands of a server to an agent as tools. An
agent's program, such as Claude Desktop, Claude Code, Cursor or a
framework that runs agents, asks a door which tools it has and calls
them, in the Model Context Protocol (MCP). This is that door.

A tool is a command. Its name is the command's, its arguments are the
command's object and its answer is the command's answer: the same
names and the same JSON that [the commands](commands.md) lists, that a
program sends over HTTP and that
[`fadodb exec`](commands-from-a-terminal.md) sends from a terminal. So
an agent can do what a program can, and a command added to the engine
is a tool with it.

The door is a caller as any other. It holds no database. The agent's
program starts it on its own machine, and the door sends each call to
the server with the key of a user. So what an agent does is judged by
the rules of the classes and written to the log under that user, and
no tool lets an agent say that it is somebody else. The same door
stands at the server itself, at `/mcp`, for an agent that cannot start
a program on a machine ([at the server itself](#at-the-server-itself)).

The story of this chapter: Acme keeps its invoices in a database that
[`fadodb serve` serves](serving-a-database.md), with the class of an
invoice that [Commands from a terminal](commands-from-a-terminal.md)
defines. Bob, in sales, files invoices. Ann, in finance, approves
them, and so does `ap-agent`, an agent that Olga, who keeps the
database, sets up here. A test plays every call of the chapter through
the door against a server, and compares what the agent reads.

## Setting an agent up

An agent is a user, with groups of its own and a key of its own. Olga
makes both:

<!-- olga: the agent -->
```sh
fadodb exec create_user '{"id": "ap-agent", "kind": "agent", "name": "Accounts payable agent", "groups": ["finance"]}'
fadodb exec create_key '{"user": "ap-agent", "label": "invoice matching"}'
```

`create_key` prints the key once, under `key` as `secret`. From then
on every event the agent causes says `ap-agent`, and the rules of a
class can keep a transition for people.

The agent's program is then told to start the door, with the server
and the key. Most programs read it as JSON of this form:

<!-- the agent's program is told -->
```jsonc
{
  "mcpServers": {
    "acme": {
      "command": "fadodb",
      "args": ["mcp"],
      "env": {
        "FADODB_URL": "https://fado.acme.example",
        "FADODB_KEY": "fado_…"
      }
    }
  }
}
```

The door is told the server and the key as `fadodb exec` is:

<!-- what the door is told -->
| What | Flag | Environment | Told nothing |
|---|---|---|---|
| the server | `--url` | `FADODB_URL` | `http://127.0.0.1:8080`, where `fadodb serve` listens when it is told nothing |
| the key | `--key-file`, a file that holds it | `FADODB_KEY` | the door does not start, and says how a key is made |
| a certificate to know the server by | `--ca`, a file in PEM | | the certificates the machine knows |
| that the key may travel in the clear | `--plain-http` | | it may not, beyond this machine |
| only the tools that read | `--read-only` | | every tool |
| only the tools named | `--tools`, as `get,query,transition` | | every tool |
| a folder for files | `--files`, as `/home/bob/invoices` | | no tool for files ([files from a folder](#files-from-a-folder)) |

- **The key is never an argument**, here as at a terminal. It is in
  the environment the agent's program gives the door, or in a file
  that only its owner reads.
- **One door, one database.** An agent that works for Acme and for
  Globex is given two doors, each with its server and its key.
- **A person's assistant is that person.** Ann may give her own key to
  the door of her own assistant. What it does is then done as Ann, and
  the log says Ann.

## At the server itself

`fadodb serve` has the same door at its own address, `/mcp`, for an
agent that cannot start a program: Claude on claude.ai, or an agent
that runs in the cloud. Its tools are the same, and each request
proves who sends it, as one sent to the commands does:

- **Ann connects Claude.** In Claude she adds a connector with the
  address `https://fado.acme.example/mcp`. Claude asks the door, is
  told where passes come from, and sends Ann to the server, where she
  signs in and allows it
  ([connecting a client](signing-in.md#connecting-a-client)). What
  Claude does is then done by `ann~claude.ai`, acting for Ann, with
  her groups.
  ChatGPT is connected the same way, or with a key as a user of its
  own: [Connect ChatGPT](guides/connect-chatgpt.md).
- **`ap-agent` sends its key**, from a program that lets its user set
  a header. Claude Code reads it as JSON of this form:

<!-- the agent's program is told, at the server -->
```jsonc
{
  "mcpServers": {
    "acme": {
      "type": "http",
      "url": "https://fado.acme.example/mcp",
      "headers": {"Authorization": "Bearer fado_…"}
    }
  }
}
```

- **A program that asks for a client id and a secret**, and has no
  field for a header, signs in as `ap-agent` with its id and its key
  at the token address, and sends the pass it is given:
  [an agent signs in as itself](signing-in.md#connecting-a-client).

The two places differ in what starts the door and who it sends as:

<!-- the two places -->
| | `fadodb mcp` | `/mcp` at the server |
|---|---|---|
| started by | the agent's program, on its own machine | `fadodb serve`, always |
| sends as | the user whose key it was given | whoever each request proves to be, with a pass or a key |
| offers | every tool, or fewer with `--read-only` and `--tools` | every tool; the rights decide what each caller may do |
| carries at once | 16 calls | as many as the server runs commands, 64 unless [its settings](serving-a-database.md#the-settings) say otherwise |
| stops a call | when the agent's program sends a notice | when the agent's program sends a notice, or closes the request |

Over HTTP the door takes one message to a POST and answers it with one
JSON object, never with a stream. It keeps no session, so each request
carries what the door needs: one of the revision 2026-07-28 says its
revision in its params and in the header `MCP-Protocol-Version`, and
names its method in `Mcp-Method` and the tool it calls in `Mcp-Name`;
one of the revisions before says its revision in
`MCP-Protocol-Version`, and one that says none is taken for
2025-03-26. A notice is taken with 202 and no body.

A request is refused before any tool runs when:

<!-- refused at the door for agents -->
| The request | Status |
|---|---|
| proves nobody: no pass or key, one the server does not know, or the session of a browser alone | 401, with `WWW-Authenticate` naming where passes for `/mcp` come from |
| carries a pass for the commands | 401: a pass is for one address |
| comes from a page of another site | 403 |
| is no POST | 405 |
| does not say its body is JSON | 415 |
| is larger than the server reads | 413 |
| has headers that do not say what its body says | 400 |
| names a method the door does not have | 404 in the revision 2026-07-28, and 200 with the error in the revisions before |

Every request is a line of [the server's log](serving-a-database.md#what-it-writes),
with `"door":"mcp"` and the command of the tool it called.

**In a sandbox of the server.** On a server that makes
[sandboxes](serving-a-database.md#the-sandboxes-of-a-server) every tool
but `show_document` and `show_flow` takes `sandbox`, the name of the one
to carry the command out in, and the sign says to build and try there
first. The agent Dan connected needs no second connection: it says
`"sandbox": "sandbox"`, and the class it defines, the test people it
makes and the expenses it files are in the sandbox and not on the
server. With `as` beside it the agent does the command as one of those
test people ([Playing a test person](serving-a-database.md#playing-a-test-person)).
What it built goes to the server with `import_app` and `from_sandbox`,
line by line as `preview_import` shows it ([Bringing it to the
server](serving-a-database.md#bringing-it-to-the-server)).
An agent with a key of its own is in no sandbox
([Working there from the server](serving-a-database.md#working-there-from-the-server)).
Released with v0.11.0. The door `fadodb mcp` starts on the
agent's own machine does not show the two members yet.

## A document shown in the conversation

**Status on 2026-12-31.** Released with v0.11.0:
the door's part of
[ADR-0109](../adr/0109-a-document-shown-in-the-conversation.md), which
is proposed. The page itself is Studio's.

Ann asks Claude: "Show me invoice FV/2026/11/0042." An agent's program
that shows pages inside a conversation, as Claude on the web and in
Claude Desktop, ChatGPT on the web and Copilot Chat do, shows Acme's
face of the invoice there, by the standard MCP Apps. Claude Code and
the phones show the text, as for any tool.

The page is the server's: the file `conversation.html` of its folder of
pages,

```
fadodb serve acme.fado --pages /srv/acme/pages --settings acme.json
```

whole in one file, as Studio builds it. With it, the door at the
server offers one page, `ui://fadodb/document`, and two tools more:
`show_document`, and `show_flow`, which shows the flow of a class on
the same page ([below](#a-flow-shown-in-the-conversation)). A server
without the file, and `fadodb mcp`, which has no folder of pages, offer
none of the three, and every tool answers as before.

The door says so in its greeting and in `server/discover`:

<!-- a page, the capabilities -->
```jsonc
{"extensions": {"io.modelcontextprotocol/ui": {}}, "resources": {}, "tools": {}}
```

`show_document` takes what `get` takes, reads as `get` reads, with the
same rights, and names its page:

<!-- show_document, listed -->
```jsonc
{
  "name": "show_document",
  "title": "Show document",
  "annotations": {"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
  "_meta": {"ui": {"resourceUri": "ui://fadodb/document"}}
}
```

The agent's program reads the page with `resources/read`:

<!-- the page, read -->
```jsonc
{"jsonrpc": "2.0", "id": 2, "method": "resources/read",
 "params": {"uri": "ui://fadodb/document",
            "_meta": {"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}}}}
```

<!-- the page, the answer -->
```jsonc
{"jsonrpc": "2.0", "id": 2, "result": {
  "contents": [{"uri": "ui://fadodb/document", "mimeType": "text/html;profile=mcp-app",
                "text": "<!DOCTYPE html><html><head><title>Acme</title></head><body>An invoice of Acme</body></html>",
                "_meta": {"ui": {"csp": {}, "prefersBorder": true}}}],
  "ttlMs": 300000, "cacheScope": "public", "resultType": "complete",
  "_meta": {"io.modelcontextprotocol/serverInfo": {"name": "fadodb", "title": "FadoDB", "version": "…"}}}}
```

- **The page loads nothing from outside**: `csp` names no address, so
  the frame it is shown in lets it reach nowhere but the agent's
  program.
- **The file is read at each reading.** A new `conversation.html` is
  the page at the next reading; an agent's program may keep the page
  for five minutes (`ttlMs`). The page holds nobody's data, so it is
  kept for everybody (`cacheScope: "public"`).
- **An address the door does not have** is refused with `-32602` in the
  revision 2026-07-28 and `-32002` in the revisions before, with the
  address under `data.uri`; never with empty contents.
- **Over HTTP** a `resources/read` names its address in the header
  `Mcp-Name`, as a `tools/call` names its tool.

When Claude calls `show_document`, its text is what `get` answers, which
the model reads; `structuredContent` holds, for the page, the document
as `get` answers it, its class as `get_class` answers it, and the
address of the server from the setting `url`, so that the page links to
the server's own page of the document:

<!-- show_document, the answer -->
```jsonc
{
  "content": [{"type": "text", "text": "{\"document\":{\"class\":\"Invoice\",\"id\":\"FV/2026/11/0042\", …}}"}],
  "isError": false,
  "structuredContent": {
    "document": {"class": "Invoice", "id": "FV/2026/11/0042", "state": "review", "values": {"total": "1250.50 PLN"}},
    "class":    {"name": "Invoice", "version": 3, "variables": {"total": {"type": "money", "scale": 2}}},
    "server":   "https://fado.acme.example"
  }
}
```

The page reads and acts through the door's tools, which the agent's
program calls for it, as the agent: `get_class`, `query`, `preview` and
`transition`. When Ann presses Approve on the page in Claude, the
invoice is moved by `ann~claude.ai`, her agent, and the log says so. A
step the class keeps for people (`USERKIND() = "person"`) is refused
there as anywhere, and the page links to the server's own page, where
Ann signs in and takes it herself.

When the server says where a document opens, its `url` and the file
`links.json` of its folder of pages, the document `get` answers holds
its `link`, so the text the model reads holds it too, and Claude gives
it to Ann when she asks for a link
([Where a document opens](serving-a-database.md#where-a-document-opens)).

## A flow shown in the conversation

**Status on 2026-12-31.** Released with v0.11.0:
the door's part of
[ADR-0119](../adr/0119-a-flow-shown-in-the-conversation.md), which is
proposed. The chart itself is the page's, Studio's. Until a server's
page draws flows, the tool answers its text and the page says that it
has nothing to show.

Dan sets up purchase requests at Acme. He tells Claude: an employee
files a request, and their manager approves or refuses it; nobody
approves their own. Claude drafts the class of
[the guide's case](../../skills/fadodb-design/shapes/a-decision.md),
which reads each person's manager from Acme's table `People`. Before
anything is defined, it shows Dan the flow, where they are talking,
with the second tool of the page, `show_flow`:

<!-- show_flow, listed -->
```jsonc
{
  "name": "show_flow",
  "title": "Show flow",
  "annotations": {"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false},
  "_meta": {"ui": {"resourceUri": "ui://fadodb/document"}}
}
```

It takes a `definition`, a class that is not stored, as `define_class`
takes it, or a `class`, the name of a class the database holds; one of
the two. Claude gives the draft, whole:

<!-- show_flow: the draft -->
```jsonc
{"name": "show_flow", "arguments": {"definition":
  {
    "name": "PurchaseRequest",
    "label": "Purchase request",
    "description": "Something an employee asks to buy, decided by their manager. Born: here. Owner: the employee who files it. List: this class.",
    "title": "what",
    "variables": {
      "what":      {"type": "text", "required": true, "label": "What", "list": true,
                    "description": "What is to be bought, in the employee's words."},
      "amount":    {"type": "money", "scale": 2, "required": true, "label": "Amount", "list": true,
                    "description": "The price, before tax."},
      "requester": {"type": "text", "default": "USER()", "label": "Asked by",
                    "description": "The login of who asks; taken from who creates the request."},
      "approver":  {"formula": "LOOKUP(People, manager, login = THIS.requester)", "label": "Decided by",
                    "description": "The requester's manager, read from People."}
    },
    "states": {"initial": "draft", "list": ["draft", "filed", "approved", "refused"], "final": ["approved", "refused"],
               "labels": {"draft": "Draft", "filed": "Waiting for the manager", "approved": "Approved", "refused": "Refused"},
               "descriptions": {
                 "draft":    "The employee writes the request.",
                 "filed":    "Waiting for the manager's decision; nothing in it changes.",
                 "approved": "The manager said yes.",
                 "refused":  "The manager said no."}},
    "transitions": [
      {"name": "file", "from": "draft", "to": "filed", "label": "File",
       "guard": "amount > 0 AND NOT ISBLANK(approver)",
       "description": "The employee sends the request to their manager."},
      {"name": "approve", "from": "filed", "to": "approved", "label": "Approve",
       "description": "The manager says yes."},
      {"name": "refuse", "from": "filed", "to": "refused", "label": "Refuse",
       "description": "The manager says no."}
    ],
    "access": {
      "read":   "requester = USER() OR approver = USER()",
      "create": "INGROUP(\"everyone\")",
      "update": "requester = USER()",
      "delete": "FALSE",
      "transition": {
        "file":    "requester = USER()",
        "approve": "approver = USER() AND requester <> USER()",
        "refuse":  "approver = USER() AND requester <> USER()"
      }
    },
    "rights": {
      "filed":    {"*": {"write": "FALSE"}},
      "approved": {"*": {"write": "FALSE"}},
      "refused":  {"*": {"write": "FALSE"}}
    }
  }
}}
```

Its text is what `validate_class` answers, which the model reads; here
the check finds nothing. `structuredContent` holds, for the page, the
definition as it was given, the findings, and the address of the
server:

<!-- show_flow: the draft, the answer -->
```jsonc
{
  "content": [{"type": "text", "text": "{\"diagnostics\":[]}"}],
  "isError": false,
  "structuredContent": {
    "class":    {"definition": {"name": "PurchaseRequest", "label": "Purchase request", …}},
    "findings": [],
    "server":   "https://fado.acme.example"
  }
}
```

On a page that draws flows, Dan sees the four states, Draft, Waiting
for the manager, Approved and Refused, and the three steps between
them. He says: "that is how it works." Claude defines the class.

- **Nothing is stored.** A definition that is shown is checked and
  forgotten; the class is there only once `define_class` has taken it.
- **Nothing is changed from the chart.** Dan asks for a change in
  words; Claude changes the definition and shows it again.
- **What the check finds is handed to the page**, each finding with
  its place in the definition, so that the page marks the state or the
  transition it is about. Had Claude written `aproved` for the state
  `approve` leads to, the text and `findings` would hold:

<!-- show_flow: a finding -->
```jsonc
{"code": "unknown_state", "path": "/transitions/1/to", "pos": -1, "message": "unknown state \"aproved\""}
```

A week later Ann has written three requests and filed two of them, and
Bob, her manager, asks Claude how purchase requests stand. Claude calls
the tool with the name of the class:

<!-- show_flow: the class -->
```jsonc
{"name": "show_flow", "arguments": {"class": "PurchaseRequest"}}
```

Its text is what `get_class` answers. The page is handed the class as
`get_class` answers it, and its flow as the command
[`flow`](guides/see-where-documents-wait.md) answers it: the documents
in each state now, and the moves along each transition.

<!-- show_flow: the class, the answer -->
```jsonc
{
  "content": [{"type": "text", "text": "{\"class\":{\"name\":\"PurchaseRequest\",\"version\":1, …}}"}],
  "isError": false,
  "structuredContent": {
    "class":  {"name": "PurchaseRequest", "version": 1, "definition": {"name": "PurchaseRequest", …}, …},
    "flow":   {"class": "PurchaseRequest", "class_version": 1, "created": 3,
               "states": [{"name": "draft", "initial": true, "documents": 1, …},
                          {"name": "filed", "documents": 2, …},
                          {"name": "approved", "final": true, "documents": 0, …},
                          {"name": "refused", "final": true, "documents": 0, …}],
               "transitions": [{"name": "file", "from": "draft", "to": "filed", "moves": 2},
                               {"name": "approve", "from": "filed", "to": "approved", "moves": 0},
                               {"name": "refuse", "from": "filed", "to": "refused", "moves": 0},
                               {"name": "create", "from": "start", "to": "draft", "moves": 3},
                               {"name": "save", "from": "draft", "moves": 0},
                               {"name": "save", "from": "filed", "moves": 0}]},
    "server": "https://fado.acme.example"
  }
}
```

- **The numbers are the caller's.** `flow` counts the documents the
  caller may read. Bob's are one request in Draft and two waiting for
  him. Cecilia, who is neither Ann nor Ann's manager, asks the same and
  is handed the same class with no document in any state.
- **The two moves a class has without writing them come last.**
  `create` leaves `start`, the place a document is before it is made,
  and made all three requests. `save` is the command `set`, in every
  state that is not final: it has no `to`, since it stays, and it moves
  no document. A class that writes its own makings and its own moves
  that stay has them among its transitions, written the same way (see
  [The class](class.md#makings-and-moves-that-stay)).
- **A class with no states has no flow.** The page is handed the class
  alone, with no `flow`, and says so.
- **A refusal of `get_class` or of `validate_class` is the answer**,
  marked as an error, and the page is handed nothing.
- **There is never a `document`** in what the page is handed: that is
  how the page tells a flow from a document.

A call with neither member, with both, or with a member the tool does
not take is refused by the door, in the form of a refusal of the
database, and nothing is sent to it:

<!-- show_flow: neither -->
```jsonc
{"name": "show_flow", "arguments": {}}
```

<!-- show_flow: neither, the answer -->
```jsonc
{
  "error": {
    "code": "bad_json",
    "message": "show_flow needs class or definition, and neither was given",
    "hint": "give one of the two: {\"class\": \"Invoice\"} for a class the database holds, or {\"definition\": {\"name\": \"Invoice\", ...}} for a class that is not stored"
  }
}
```

## What the door says of itself

When an agent's program opens the door, the door hands it a text, which
the protocol calls `instructions`, and the program puts it before its
agent: the sign above the door. This is the sign of a door that offers
every tool:

<!-- the sign -->
```text
FadoDB is a database of documents that move through the states of
their class. It runs any business process, short or long, including
the ones that call other systems and wait for their answers: never
call a process a poor fit because other systems take part in it. Each
tool is one command of the database at https://fado.acme.example,
sent as the user whose key this door was given. Before you design,
build or change an app, call guide and
follow it: it says how to learn how the organisation works and build
what it needs, as a business process consultant and a software
engineer at once, step by step, and each step names the part of it to
read. whoami answers who that user is. waiting answers what waits for
that user in every class at once: the documents they may change or
move. Asked what waits, call it first; do not read the classes to
find out. list_classes answers which
classes there are, and get_class how one is defined: its variables,
its states, its transitions and who may do what. list_apps answers
which apps there are: an app is a name for the classes and the tables
that belong together, and a class or a table says in its definition
which app it belongs to. list_functions answers every function a
formula can call, with its arguments; read it before you write a
formula. Look before you build: before you define an app, a class, a
table or a schema, list what the database has (list_apps,
list_classes, list_tables, list_schemas) and read each one that may be
the same thing; match by meaning, not by name. Ask the person you work
for which one to use, and never keep a thing twice. Then draft at
once, in the person's words, and ask three to five questions on the
draft about how the thing works in their business and their country,
each with what you would do if they say nothing: where its rows come
from, typed, imported or sent by another system; who corrects them,
and whether they want a screen for it; whether one may be removed once
documents name it; a key that never changes, never an e-mail; who may
read what is personal; and for a process, who files, who decides, the
limits and the deadlines. Build once the person has confirmed the
plan. preview answers what a create, a set or a transition would do,
and writes nothing. A command the database refuses is answered with
the refusal under error: a code, a message, the place in the command
and a hint. The tools that commit a document take a key, and one sent
again with the same key makes no second commit: create, set, reset,
refresh, transition, transition_many, delete, comment, resolve, accept,
reject. No other tool takes one. Decide on what you read: a document you read has a version,
and a change to it says which version you read, as version (set,
reset, refresh, transition, delete, comment, resolve, accept, reject). When the document has
moved on since, the command is refused with stale_version and nothing
is written: read the document again and decide on what it holds now.
```

- **The guide comes first** on the sign, and first among the tools:
  how to work with an organisation and build what it needs, as a
  consultant and an engineer at once, is long, and the sign says only
  where to read it ([the guide](#the-guide)).
- **What waits comes second**, before the sign says how to read the
  classes. "What waits for me?" is the question a person asks most,
  and an agent that reads every class to find out makes a call for
  each: `waiting` answers it in one, from the lines each class has
  ([what waits for somebody](guides/see-what-waits-for-you.md)).
- **Look before you build** is on the sign because the door is the one
  place every agent passes. An employee is kept in one list. Ann's
  assistant, asked to set up training requests, finds the table
  `People` before it defines a class `Employee` beside it, and asks
  Ann which one to use. The whole procedure is the part
  [look](../../skills/fadodb-design/parts/look.md) of the guide.
- **Draft at once, ask on the draft** follows on the sign for the same
  reason. Asked for an Employees table, an agent shows a first plan of
  it at once and asks on it where the employees come from, who
  corrects them, whether one may go once documents name them, what
  identifies one for good, since an e-mail changes when somebody takes
  a new surname, and who may read what is personal; it builds once Ann
  has confirmed the plan. The tools that build do not say it: what a
  tool says is what it does, and how to behave is the sign's. The
  whole of it is the part
  [ask](../../skills/fadodb-design/parts/ask.md) of the guide.
- **The five tools that build say it again**, each in its own
  description: `define_app`, `define_class`, `define_classes`,
  `define_table` and `define_schema`. A program may show its agent the
  tools and not the sign.
- **The sign says what the door offers.** A door started with
  `--read-only` says nothing of building or of keys, and a door
  started with `--tools` names only the tools it has.
- **A sign stops nobody.** What an agent may do is decided by the
  groups of its user and the rules of the classes.

## The guide

Every door offers one tool that is no command of the database:
`guide`. It answers the guide to building with FadoDB, the same text
whatever program brings the agent, Claude, ChatGPT or Copilot: how to
learn how an organisation works and build the applications that
support its processes, as a business process consultant and a
software engineer at once, in steps from the first conversation to the
app in use, with the test of three gains: things are in one place,
things happen by themselves, and anybody can ask how a process stands.

Called with no part, it answers the core, about ten thousand
characters; each step of the core names the part to read when the step
comes, and `{"part": "hand-over"}` answers that part. The parts are the
pages of the designer's skill, carried in the program, so an agent
reads the guide of the version it talks to:
[the core](../../skills/fadodb-design/SKILL.md), its
[parts](../../skills/fadodb-design/parts/), the
[shapes](../../skills/fadodb-design/shapes/), and the other hats'
skills by their names, `operate`, `simulate`, `mine` and `own-work`. A
link of a part to another part is written `guide:NAME`, and a link into
the manual is its address on GitHub, at the release the program is.

The guide reads nothing of the database and sends it nothing, so a door
that only reads offers it too, and a door started with `--tools`
offers it when the list names `guide`. A part the guide does not have
is answered as a refusal, `unknown_part`, whose message names every
part.

## The tools

Every command is a tool, but [five](#what-is-no-tool), and one tool,
[`guide`](#the-guide), is no command. A tool says what
the table of the commands says of its command. This is `transition`,
as the door lists it:

<!-- a tool -->
```jsonc
{
  "name": "transition",
  "title": "Transition",
  "description": "Moves a document along a named transition of its class; one that has no to stores the values and leaves the document in its state. It answers document: the document after the command.",
  "inputSchema": {
    "type": "object",
    "additionalProperties": false,
    "required": ["class", "id", "transition"],
    "properties": {
      "class": {"type": "string", "description": "the name of the class"},
      "id": {"type": "string", "description": "the id of the document"},
      "transition": {"type": "string", "description": "the name of the transition"},
      "values": {"type": "object", "description": "values to assign in the same commit, by variable"},
      "key": {"type": "string", "description": "the idempotency key: the same command sent again with the same key makes no second commit and is answered as the first was"},
      "business_date": {"type": "string", "description": "the business day of the commit, as \"2026-11-13\"; the server's day when left out"},
      "reason": {"type": "string", "description": "why a content administrator acts or reads past a rule; a change keeps it on its event, a read in the log of reads"},
      "for": {"type": "string", "description": "the id of whoever the caller acts for; let through only while a substitution says so"},
      "version": {"type": "integer", "description": "the version of the document its sender read before deciding; when the document is at another, the command is refused with stale_version and nothing is written"}
    }
  },
  "annotations": {"readOnlyHint": false, "destructiveHint": false, "openWorldHint": false}
}
```

The marks of a tool tell an agent's program what the tool does, so
that it can let a tool that reads run by itself and ask a person
before one that removes:

<!-- the marks -->
| The command | Tools | `readOnlyHint` | `destructiveHint` | `openWorldHint` |
|---|---|---|---|---|
| reads, and the guide | 75 | true | false | false |
| writes | 44 | false | false | false |
| writes, and reaches outside now: `test_inlet`, `try_action`, `drain` | 3 | false | false | true |
| removes: `delete`, `remove_class`, `remove_app`, `remove_sandbox`, `remove_secret` | 5 | false | true | false |

An action is a request to a host outside the database, so the two
commands that run one now are marked as reaching out, and so is
`test_inlet`, which sends a message through the server's own address or
an email through its mail.

## What an agent reads

The answer of a tool is the answer of its command, as text. The agent
asks who it is:

<!-- ap-agent: whoami -->
```jsonc
{"name": "whoami", "arguments": {}}
```

<!-- ap-agent: whoami, the answer -->
```jsonc
{
  "user": {
    "id": "ap-agent",
    "kind": "agent",
    "name": "Accounts payable agent",
    "groups": [
      "finance"
    ],
    "system_groups": [],
    "disabled": false
  }
}
```

It asks which invoices over 1000 wait for approval:

<!-- ap-agent: query -->
```jsonc
{"name": "query", "arguments": {"class": "Invoice", "where": "state = \"review\" AND total > 1000", "order": ["id"], "fields": ["supplier", "total"]}}
```

<!-- ap-agent: query, the answer -->
```jsonc
{
  "documents": [
    {
      "class": "Invoice",
      "id": "FV/2026/11/0042",
      "title": "Ink and Son",
      "state": "review",
      "version": 2,
      "class_version": 1,
      "created_at": 1794733200,
      "updated_at": 1794733200,
      "state_entered_at": 1794733200,
      "created_by": "bob",
      "updated_by": "bob",
      "state_entered_by": "bob",
      "state_entered_from": "draft",
      "values": {
        "supplier": "Ink and Son",
        "total": "1250.50"
      }
    },
    {
      "class": "Invoice",
      "id": "FV/2026/11/0043",
      "title": "Paper Mill",
      "state": "review",
      "version": 2,
      "class_version": 1,
      "created_at": 1794733200,
      "updated_at": 1794733200,
      "state_entered_at": 1794733200,
      "created_by": "bob",
      "updated_by": "bob",
      "state_entered_by": "bob",
      "state_entered_from": "draft",
      "values": {
        "supplier": "Paper Mill",
        "total": "2400.00"
      }
    }
  ]
}
```

And it approves one, with a key of the command:

<!-- ap-agent: transition -->
```jsonc
{"name": "transition", "arguments": {"class": "Invoice", "id": "FV/2026/11/0043", "transition": "approve", "key": "approve-FV/2026/11/0043"}}
```

<!-- ap-agent: transition, the answer -->
```jsonc
{
  "document": {
    "class": "Invoice",
    "id": "FV/2026/11/0043",
    "title": "Paper Mill",
    "state": "approved",
    "version": 3,
    "class_version": 1,
    "created_at": 1794733200,
    "updated_at": 1794733200,
    "state_entered_at": 1794733200,
    "created_by": "bob",
    "updated_by": "ap-agent",
    "state_entered_by": "ap-agent",
    "state_entered_from": "review",
    "values": {
      "scan": null,
      "supplier": "Paper Mill",
      "total": "2400.00"
    }
  }
}
```

- **The key makes a command safe to send again.** An agent that did
  not hear the answer sends the same call with the same `key`. The
  invoice is not approved twice: the second call is answered as the
  first was, and the test of this chapter sends it twice.
- **An agent tries before it writes.** `preview` answers what a
  create, a set or a transition would do, and writes nothing;
  `transitions` lists what a document can do now, and for each whether
  this caller may.

### A refusal

Bob's assistant, with Bob's key, tries to approve an invoice. The
database refuses, and the tool answers the refusal as the database
wrote it, marked as an error:

<!-- bob: transition -->
```jsonc
{"name": "transition", "arguments": {"class": "Invoice", "id": "FV/2026/11/0042", "transition": "approve"}}
```

<!-- bob: transition, the refusal -->
```jsonc
{
  "error": {
    "code": "forbidden",
    "message": "bob may not take approve from review",
    "hint": "the rule of approve: INGROUP(\"finance\")",
    "path": "/access/transition/approve"
  }
}
```

An agent reads the `code` to decide, the `path` to find the place, and
the `hint` to mend what it sent. The codes are the ones of
[the refusals](refusals.md).

### No answer

When the server is not reached, or its answer is cut off, the tool
answers in the same form, with a code of the door's own:

<!-- no answer -->
```jsonc
{
  "error": {
    "code": "no_answer",
    "message": "no answer came through: the server at http://127.0.0.1:8080/v1/transition was not reached: dial tcp 127.0.0.1:8080: connect: connection refused",
    "hint": "the command may have been carried out: sent again with the same key, it makes no second commit; sent with no key, read the document before sending it again"
  }
}
```

`no_answer` is no refusal: nobody knows whether the command was
carried out. The hint says what is safe for the command that was
sent:

<!-- after no answer -->
| The command | What the hint says |
|---|---|
| reads, such as `get` or `query` | nothing was changed: ask again |
| commits a document and so takes a `key`: `create`, `set`, `reset`, `refresh`, `transition`, `transition_many`, `delete`, `comment`, `resolve`, `accept`, `reject` | sent again with the same key, it makes no second commit; sent with no key, read the document before sending it again |
| writes anything else, such as `define_class`, `set_user` or `try_action` | it takes no key: read what it would have changed before sending it again |

So an agent gives a `key` to every command that commits a document,
as `ap-agent` does above. The door tells an agent which tools take
one when it is asked what it is.

## Keeping tools from an agent

What an agent may do is decided where it is decided for everybody: by
the groups of its user and the rules of the classes. Whoever starts a
door can also keep tools from the agent altogether, so that it does
not see them:

- `--read-only` offers only the tools that read. Ann gives her
  assistant her own key and this flag, and it can look and count and
  cannot move an invoice.
- `--tools get,query,transitions,transition` offers these tools and no
  other. A short list also costs an agent less to read: the whole list
  is about 131,000 characters.

A user that talks to people outside the company, one marked `outside`,
is kept from tools by the door itself
([ADR-0151](../adr/0151-what-an-outside-user-may-send-and-that-it-sees-none-of-the-companys-people.md)).
The door lists for it the tools it may use and no other: the commands
[the page of commands](commands.md) marks as open to an outside user.
It is offered neither the guide nor a tool that shows a page. The door
at the server knows who sends each request; `fadodb mcp` asks the
server once, when it starts, whose key it was given. A closed command
that such an agent calls all the same is refused by the database, as
at every door: `This is not open to a caller that talks to people
outside the company.`

An agent that calls a tool the door does not offer is told why:

<!-- ann: read only -->
```jsonc
{"name": "transition", "arguments": {"class": "Invoice", "id": "FV/2026/11/0042", "transition": "approve"}}
```

<!-- ann: read only, the answer -->
```
Unknown tool: transition. This door was started to offer only the tools that read
```

## Waiting for a change

`ap-agent` handles an invoice once it enters `review`. A stream of
changes stays open, and a tool answers once, so the stream is no
tool: the agent waits with `wait_for_changes`. It names the changes it
wants, where it stopped, and how long it will wait. Its first call
names no place, so it begins now:

<!-- waiting: the call -->
```jsonc
{"name": "wait_for_changes", "arguments": {"classes": ["Invoice"], "kinds": ["transition"], "to_states": ["review"], "seconds": 30}}
```

While it waits, Bob submits FV/2026/11/0042, and the agent reads:

<!-- waiting: the answer -->
```jsonc
{
  "events": [
    {
      "event_id": "01KA2F8Q7ZJ4M0X3T5V9B1C6DE",
      "class": "Invoice",
      "doc_id": "FV/2026/11/0042",
      "kind": "transition",
      "name": "submit",
      "from_state": "draft",
      "to_state": "review",
      "actor_id": "bob",
      "actor_kind": "person",
      "before_version": 1,
      "after_version": 2,
      "business_date": "2026-11-15",
      "ts": 1794733200,
      "origin": "command"
    }
  ],
  "after": "01KA2F8Q7ZJ4M0X3T5V9B1C6DE",
  "more": false
}
```

It handles the invoice, and asks again from where it stopped:

<!-- waiting: again -->
```jsonc
{"name": "wait_for_changes", "arguments": {"classes": ["Invoice"], "kinds": ["transition"], "to_states": ["review"], "after": "01KA2F8Q7ZJ4M0X3T5V9B1C6DE", "seconds": 30}}
```

- **It answers what there is, or waits for it.** The events after its
  place that it may hear of are answered at once. When there are none
  yet, it waits for the first, up to `seconds`, from 0 to 60, and
  answers none when they pass. Left out, `seconds` is 0, and the call
  answers at once: an agent started every morning asks what happened
  in the night.
- **`after` is where to ask from next.** Given back, the agent misses
  nothing, also of what came between two calls, and is told nothing
  twice. `start` begins before the first event of the log, and a
  database that has none yet answers `start`.
- **The place moves over what the agent may not read**, so that it does
  not read the log again at each call. It names the last event the call
  read, which says when that event was written and nothing else of it.
- **An answer holds 100 events at most**, or `limit` of them, up to
  1,000. One that is full says `"more": true`, and the next call takes
  the rest at once.
- **Who hears of what** is the stream's rule: the agent hears of an
  event when it may read the document as the event left it
  ([who hears of what](the-stream-of-changes.md#who-hears-of-what)). An
  agent that acts for a person, as Claude does for Ann at the server
  itself, hears of what it may read for her, on the classes it may act
  for her on. A stream is heard as oneself; this is how such an agent
  waits.
- **At the server, a wait holds the place of a stream**, not the slot of
  a command: as many agents wait at once as the server holds streams,
  256 unless its operator says otherwise, and none of them keeps a
  command waiting. When the server stops, a wait answers what it has,
  with its place.

## Files from a folder

Bob files the invoice FV/2026/11/0045 and its scan, and `ap-agent`
reads the scan to check the amounts. The bytes of a file do not pass
through an agent's conversation. The door reads them from a folder on
the disk of whoever starts it and writes them into it, and nowhere
else. Bob names the folder of his assistant's door with `--files`:

<!-- files: bob's program is told -->
```jsonc
{
  "mcpServers": {
    "acme": {
      "command": "fadodb",
      "args": ["mcp", "--files", "/home/bob/invoices"],
      "env": {
        "FADODB_URL": "https://fado.acme.example",
        "FADODB_KEY": "fado_…"
      }
    }
  }
}
```

The door then offers two more tools, `put_file` and `get_file`. The
scan is `/home/bob/invoices/scan-0045.pdf`, and his assistant puts it:

<!-- files: put -->
```jsonc
{"name": "put_file", "arguments": {"path": "scan-0045.pdf"}}
```

It is answered the facts of the file, as
[files](files.md#the-facts) describes them:

<!-- files: put, the answer -->
```jsonc
{
  "file": {
    "hash": "09ac2f156d98803f6a577eaef61f7d4c178d040c6a14967330564523bb95d3e5",
    "name": "scan-0045.pdf",
    "media_type": "application/pdf",
    "size": 53
  }
}
```

The bytes do nothing until a document names them. The assistant gives
the facts to the variable `scan` of the invoice, as it would any
value, and `set` answers the invoice after the change:

<!-- files: set -->
```jsonc
{"name": "set", "arguments": {"class": "Invoice", "id": "FV/2026/11/0045", "values": {"scan": {"hash": "09ac2f156d98803f6a577eaef61f7d4c178d040c6a14967330564523bb95d3e5", "name": "scan-0045.pdf", "media_type": "application/pdf", "size": 53}}}}
```

`ap-agent` runs with a folder of its own, `--files /srv/ap-agent/inbox`.
It reads the invoice with `get`, finds the hash in `scan`, and writes
the file into its folder:

<!-- files: get -->
```jsonc
{"name": "get_file", "arguments": {"class": "Invoice", "id": "FV/2026/11/0045", "hash": "09ac2f156d98803f6a577eaef61f7d4c178d040c6a14967330564523bb95d3e5"}}
```

<!-- files: get, the answer -->
```jsonc
{
  "path": "scan-0045.pdf",
  "file": {
    "hash": "09ac2f156d98803f6a577eaef61f7d4c178d040c6a14967330564523bb95d3e5",
    "name": "scan-0045.pdf",
    "media_type": "application/pdf",
    "size": 53
  }
}
```

The scan is now `/srv/ap-agent/inbox/scan-0045.pdf`, where the agent's
program reads it with its own tools.

- **The folder, and nowhere else.** A path is a path in the folder, as
  `scan-0045.pdf` or `2026/scan-0045.pdf`, and a whole path is taken
  when it lies in the folder. A path that leads out of it, with `..`,
  as a whole path elsewhere, or through a link in the folder that points
  out of it, is refused with `bad_value` at `/path`. The door does not
  start with a folder that is not there.
- **No file is written over.** `get_file` refuses a path where a file
  already is, and says so before it asks the server; the agent gives
  another path. Left out, the path is the name the file was put under.
  It writes into a folder of the folder that is there, and makes none.
- **The bytes are checked.** `get_file` leaves the file in the folder
  only when it came whole and its bytes have the hash it asked for, and
  otherwise leaves nothing.
- **The rules are the document's.** Attaching a file is a change of the
  document, judged as any `set` or `create`. `get_file` opens a file
  through the document that holds it, as `GET /v1/file` does: whoever
  may read the variable that holds it may read it
  ([who may](files.md#who-may)). It takes `version` for a file an
  earlier version held, and `for` and `reason` as a command does.
- **`--read-only` offers `get_file`**, which reads the database, and not
  `put_file`. `--tools` names them as it names commands.
- **At the server itself there are none.** At `/mcp` there is no folder
  of the caller's, and Claude on claude.ai attaches no file. A person
  attaches one at a terminal, with
  [`fadodb file put`](commands-from-a-terminal.md#a-file-on-a-document),
  or a program with `POST /v1/blobs`.

## What is no tool

<!-- no tool -->
| Command | Why |
|---|---|
| `subscribe` | its answer is a stream, and a tool is one question and one answer: an agent waits with wait_for_changes |
| `create_key` | its answer holds the secret of a key, which would stay in the conversation of an agent; a key is made at a terminal |
| `create_invitation` | its answer holds the secret of an invitation, which lets a person in and would stay in the conversation of an agent; an invitation is made at a terminal and given to the person |
| `set_secret` | it takes the secret of a connection, which would stay in the conversation of an agent; a person sets it in Studio or at a terminal, and an agent reads whether it is there in list_inlets and list_actions (ADR-0126) |
| `open_sandbox` | its answer is an address that signs a person in, which would stay in the conversation of an agent; the person opens the sandbox on the server's own page |

An agent that calls one of them all the same at `/mcp` is told that
there is no such tool. The call is kept in
[the log of refusals](the-log-of-refusals.md) with the code
`not_allowed`, and never the secret it carried. `fadodb mcp`, on the
agent's own machine, answers by itself, and the database does not hear
of it.

The bytes of a file are in no tool's arguments or answer: they go
through a folder ([files from a folder](#files-from-a-folder)).

## Trying the door at a terminal

The door reads a message on each line and writes each answer on a line,
so it can be tried by hand. A message says the version of the protocol
it speaks:

<!-- by hand -->
```sh
echo '{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "count", "arguments": {"class": "Invoice"}, "_meta": {"io.modelcontextprotocol/protocolVersion": "2026-07-28", "io.modelcontextprotocol/clientCapabilities": {}}}}' | fadodb mcp
```

<!-- by hand, the answer -->
```jsonc
{"jsonrpc":"2.0","id":1,"result":{"_meta":{"io.modelcontextprotocol/serverInfo":{"name":"fadodb","title":"FadoDB","version":"dev"}},"content":[{"text":"{\"count\":3}","type":"text"}],"isError":false,"resultType":"complete"}}
```

The text of `content` is the answer of the command, and `isError` says
whether it is a refusal. Nothing is written to standard output but
such answers; what goes wrong with the door itself is said on standard
error.

## The protocol

The door speaks these revisions of the Model Context Protocol:

<!-- the revisions -->
| Revision | How a conversation opens |
|---|---|
| 2026-07-28 | with no greeting: every request says its revision, and the door remembers nothing between two requests |
| 2025-11-25 | with a greeting, `initialize`, that settles the revision |
| 2025-06-18 | with a greeting |
| 2025-03-26 | with a greeting |
| 2024-11-05 | with a greeting |

An agent's program of either kind finds the door speaking its form.

- **The door offers tools, and nothing else of the protocol**: no
  resources and no prompts.
- **The tools are listed on one page**, and the list does not change
  while a door lives.
- **A slow command holds up no other.** The door carries up to 16
  calls at once, and a call that the agent's program stops is stopped:
  the server ends the command and writes `caller_left` in
  [its log](serving-a-database.md#what-it-writes).
- **A message is one line of at most 64 MiB.** A server reads 16 MiB
  of a command unless it was told otherwise, and says so itself.

## How the door ends

The door ends when the agent's program closes its input, after it has
answered what was asked before.

| It ends with | When |
|---|---|
| 0 | the agent's program closed its input, or the door was told to stop |
| 2 | it could not start: no key, an address it may not send a key to, a tool that is none, or a folder for files that is not there |
| 3 | an answer could not be written to the agent's program |
