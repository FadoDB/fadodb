# ADR-0109: A document shown in the conversation

- Status: Proposed; the door's part built on 2026-12-01 (items 1 to 4, 7 and 8; `structuredContent` also carries the server's address, `server`, from the setting `url`, for the page's link of item 6); amends ADR-0064 (a tool of the door that is no command, as `put_file` and `get_file` are; the door offers one page beside its tools); amended by ADR-0119 (Proposed; item 4: a second tool, `show_flow`, shows the flow of a class on the same page; items 1 and 2: the one page draws a document or a flow)
- Date: 2026-12-01

## Context

Ann, at Acme, works with Claude. She asks it: "Show me invoice
FV/2026/11/0043." Today Claude answers in words, from what the tool
`get` answers. The owner's wish of 2026-11-26, ruled into Phase 11 on
2026-12-01: Claude shows Acme's face of the invoice inside the
conversation, and its buttons move the invoice.

The agents' programs that show a page inside a conversation do it by one
standard, MCP Apps, an extension of the Model Context Protocol whose
stable text is dated 2026-01-26 (`io.modelcontextprotocol/ui`): Claude
on the web and in Claude Desktop, ChatGPT on the web, and Microsoft 365
Copilot Chat. Claude Code and the phones show none. The page runs in a
closed frame inside the conversation, at an address of the agent's
program and never the server's: it has no sign-in of its own, holds no
cookie, and reads and acts only by asking the agent's program to call
the door's tools for it.

What exists: the door (ADR-0064) at the server, `/mcp`, where Claude
signs in as `ann~claude.ai`, Ann's agent with Ann's groups (ADR-0071,
ADR-0106); the pages a server hands out from a folder (`fadodb serve
--pages`); and a face, which is Studio's: a document of Studio's class
`Face` on the server, drawn by Studio's own code. The engine draws no
face and keeps none of its own.

Read on 2026-12-01 against the standard and each program's own pages.
The facts that bind:

- A program that can show a page says so with the key
  `io.modelcontextprotocol/ui` and `{"mimeTypes": ["text/html;profile=mcp-app"]}`,
  in `initialize` under `capabilities.extensions`, or in the 2026-07-28
  form in every request's `_meta` client capabilities. The standard
  says a server SHOULD check it, and MUST give a meaningful text answer
  either way; the official library's examples and Claude's own guide
  never check, and no program's pages say they send it.
- A page is a resource whose address begins `ui://`, read with
  `resources/read`, of the kind `text/html;profile=mcp-app`, a whole
  HTML5 document. A tool names it in `_meta.ui.resourceUri` of its
  entry in `tools/list`.
- The page receives the tool's whole answer (`content`,
  `structuredContent`, `_meta`). `content` is the text the model reads;
  `structuredContent` is meant for the page, but ChatGPT and Claude Code
  show it to the model too; only the answer's `_meta` is hidden from the
  model everywhere.
- What the page may load is said in the resource's `_meta.ui.csp`; with
  nothing said, it may load nothing from outside and connect nowhere.
  Microsoft 365 Copilot takes no nested frame.
- In the 2026-07-28 form a list of tools or resources may differ by the
  authorization of the request, never by the connection.

## Decision

1. **The door offers one page, and offers it always.** The tools list
   does not change with what a program says it can show: the standard's
   own examples and Claude do not check, the 2026-07-28 form keeps a
   list the same for one caller, and every tool already answers in text,
   which is what a program that shows no page uses.
2. **The page is the server's, taken from its folder of pages.** A
   server that hands out pages and has the file `conversation.html` in
   that folder offers it as `ui://fadodb/document`. A server without it
   offers no page and no `show_document`, and every tool answers as
   today. The engine writes no page and draws no face: what a document
   looks like is the page's (Studio's, ADR-0008 of Studio).
3. **The page is whole in one file.** It loads nothing from the server
   or anywhere else, so the resource says no outside address at all
   (`csp` empty), no `domain`, and `prefersBorder: true`. A page that
   loads from the server would need the server to answer other sites'
   addresses (its pages refuse them today, ADR-0064 item 17) and fails
   in Copilot's frame. Studio builds the file from its own code.
4. **One tool shows a document: `show_document`.** It reads, as `get`
   does, and takes what `get` takes. Its text answer is the document as
   `get` answers it, so the model reads what it reads today. Its
   `structuredContent` holds the document and its class as `get_class`
   answers it, for the page to draw. It is a tool of the door and no
   command, as `put_file` and `get_file` are (ADR-0064, items 31 to
   38). `get` stays as it is, so an agent that reads a hundred
   documents shows no hundred pages. Its visibility is the default,
   to the model and to the page.
5. **The page reads and acts only through the door's tools**, which the
   agent's program calls for it, as the door's caller: `get_class`,
   `query` (for the face, a document of Studio's class `Face`),
   `preview` (for the buttons a person has now) and `transition`. It
   holds no key, no pass and no cookie, and the door cannot tell a call
   of the page from a call of the agent.
6. **A press in the page is the agent's.** When Ann presses Approve in
   the page inside Claude, the invoice is moved by `ann~claude.ai`, Ann's
   agent, and the log says so. A transition the class keeps for people
   (`USERKIND() = "person"`) is refused there as anywhere; the page then
   offers a link to the server's own page for the document, where Ann
   signs in and takes it herself.
7. **The door's protocol gains what the page needs**: the capability
   `resources` and the extension in its answer to `initialize` and to
   `server/discover`; `resources/list` naming the one page; `resources/read`
   answering it, with `resultType`, `ttlMs` (five minutes) and
   `cacheScope: "public"` in the 2026-07-28 form, since the page holds
   no one's data; an address it does not have answered `-32602` in the
   2026-07-28 form and `-32002` in the greeted one; the header `Mcp-Name`
   held to `params.uri` for `resources/read`, as it is to the tool's
   name for `tools/call`; and an answer's own `_meta` kept beside the
   door's in the 2026-07-28 form, where today the door's replaces it.
8. **The page's file is read when it is asked for**, so a new
   `conversation.html` in the folder is the page at the next reading; a
   program that cached the old one keeps it for its five minutes.

## Consequences

- The engine: the door's resources, `show_document`, and the eight
  points above. No change to the command set, the class format, the
  storage or the bytecode.
- Studio: `conversation.html`, built whole from its code, which draws
  a document in its published face, asks the door through the program
  for the face, the buttons and a transition, and links to the server's
  own page for a step kept for people.
- A press is logged as the agent's. A step kept for people is taken on
  the server's own page.
- Proven first on amber-ballad-27 with the owner's Claude, after its
  engine and its Studio are moved on his word.

## Left out

- A page for other things than one document (a list, a home page).
- Pages for programs that show none (Claude Code, phones).
- Telling a press of a person from a call of the agent.
- A dedicated address for the page (`_meta.ui.domain`), which only a
  page that calls other sites needs.
