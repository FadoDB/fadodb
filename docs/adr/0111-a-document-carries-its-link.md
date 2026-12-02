# ADR-0111: A document carries its link

- Status: Proposed; built on 2026-12-02 (items 1 to 8); amends ADR-0055 (the document a command answers has one member more, `link`), ADR-0109 (the text of `show_document` holds it) and ADR-0059 (one more file of the folder of pages that the server reads)
- Date: 2026-12-02

## Context

On 2026-12-02 the owner's Claude Desktop showed him order ORD-24001
through `show_document` on amber, and could not give him a link to it:
no tool says the server's address or where a document opens. The
address reaches the page in `structuredContent` (ADR-0109), never the
model. He ruled ("17. yes") that when the server knows its address and
its folder of pages says how a document opens, every answer that holds a
document gives its link, the text the model reads included.

The case. Ann asks her Claude: "Give me a link to ORD-24001." Claude
reads the order with `get`, and the answer holds
`https://amber-ballad-27.fadodb.app/people.html#/Sales/Order/ORD-24001`,
which it gives her. She opens it, and Studio shows the order.

The engine has no page of a document and must not learn Studio's routes:
the pages are the face's (ADR-0014), and a face other than Studio opens a
document elsewhere.

## Decision

1. **The face says where a document opens**, in a file of its folder of
   pages, `links.json`:

   ```jsonc
   {"document": "people.html#/{app}/{class}/{id}",
    "document_of_no_app": "people.html#/{class}/{id}"}
   ```

   An address within the server; `{app}`, `{class}` and `{id}` stand for
   the app the document's class belongs to, its class and its id, and
   `{id}` is needed. A member the file does not know is refused.
2. **The server's address is its setting `url`**, which makes the
   address whole: `https://amber-ballad-27.fadodb.app/` and the file's.
3. **What is filled in is escaped as a part of a path is**, so that an id
   stays one part of the address: `ORD/24003` is `ORD%2F24003`.
4. **A class of no app** opens where `document_of_no_app` says. Without
   it, its documents have no link when `document` names `{app}`, and
   open where `document` says when it does not.
5. **Every answer of a command that holds a stored document gives its
   link**, under `link`, after `title`: `create`, `get`, `set`, `reset`,
   `refresh`, `transition`, `create_many`, `transition_many`, `query`,
   `history`, `version`, and the documents behind a number of `flow`,
   `throughput` and `paths`. So does `show_document`, whose text is
   `get`'s answer, and the document it gives the page. A preview gives
   none: it writes nothing, and a document it shows may not be there.
6. **Without `url`, or without the file, no answer gives a link**, and
   nothing else changes. The server says at its start which it is. A
   file that does not read, a hole other than the three, an address
   that names no `{id}`, or a whole address in the file, stops the
   server, which says why. The file is read when the server starts.
   `fadodb mcp` over stdio adds nothing: it hands on the answers of the
   server it calls, with their links when that server gives them.
7. **The link is made after the command**, outside its transaction: the
   command layer asks the engine what makes the links of a class once
   for an answer, and fills in each document's id. A database told
   nothing pays one test for each answer.
8. **In Go** the program gives the whole addresses in `Options.Links`
   (`Document`, `NoApp`), which `Open` refuses with `bad_value` when
   they are not whole or name no `{id}`; `DB.DocumentLink(class)`
   answers what makes a class's links, and `CheckLinks` what is wrong
   with them.

## Later

- A formula `LINK()`, so that a rule can mail a link: the engine knows
  the address only when the program says it, so a formula that reads it
  needs the same answer in every program that opens the database.
- The link of a document in the rows of a list (`live`) and in the
  events of the stream of changes.

## Consequences

- Claude, ChatGPT and Copilot give a person a link to any document they
  read, and the person opens it in the face.
- Studio ships `links.json` with its pages; another face ships its own.
- A server without the setting `url` gives no link, as it signs nobody in
  on a page.
