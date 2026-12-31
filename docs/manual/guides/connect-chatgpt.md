# Connect ChatGPT

Ann works in ChatGPT. She wants it to read Acme's invoices, show one
and approve it, under the rules of the class. Acme's server has
[the door for agents](../the-door-for-agents.md#at-the-server-itself)
at its own address, and ChatGPT comes in through it in one of two
ways: for Ann, or as a user of its own.

**Tried by hand on 2026-12-12**, with ChatGPT Business on the web,
against a server on main after v0.10.0; what it ran is released since
with v0.11.0. The steps are taken in
ChatGPT, so no test runs them. The names of ChatGPT's screens are
OpenAI's and may change: their own page is
[Connecting custom MCP servers in ChatGPT](https://help.openai.com/en/articles/12584461-connecting-custom-mcp-servers-in-chatgpt).

## What it takes

- **A server ChatGPT reaches**: `fadodb serve` at a public address over
  HTTPS, with its setting `url`
  ([the settings](../serving-a-database.md#the-settings)).
- **A ChatGPT Business, Enterprise or Edu workspace, on the web.** In
  a Business workspace only its owners and admins add a server.
  OpenAI's page names no personal plan.

## For a person

What ChatGPT does is done by `ann~chatgpt.com`, an agent acting for
Ann, with her groups
([connecting a client](../signing-in.md#connecting-a-client)).

1. Open `https://chatgpt.com/plugins`. This is the Plugins page of the
   app. Settings > Plugins is another page, which only lists what is
   installed.
2. Press the plus and choose **Add custom MCP server**.
3. Give it a name. Under **Connection** write the door's address,
   `https://fado.acme.example/mcp`, with no slash at its end: today the
   door answers 404 at `/mcp/`.
4. Under **Authentication** choose **OAuth**.
5. Tick **I understand and want to continue** and press **Create as a
   plugin**.
6. ChatGPT asks the door, reads where passes come from, and sends Ann
   to the server. She signs in and allows it.
7. In a new conversation type `@` and choose the plugin.

Ann's account page lists what she allowed, and she ends it there.

## As a user of its own

What ChatGPT does is done by one user of the database, with its own
groups, and nobody signs in. An administrator makes the user and its
key:

```
fadodb exec create_user '{"id": "ap-agent", "kind": "agent", "name": "ChatGPT", "groups": ["finance"]}'
fadodb exec create_key '{"user": "ap-agent", "label": "ChatGPT"}'
```

`create_key` prints the key once. In ChatGPT the steps are those above,
with two differences: under **Authentication** choose **API key** and
give the key, and no sign-in follows. The key is the plugin's, so
whoever uses the plugin acts as `ap-agent`. Revoking the key
(`revoke_key`) ends it at once.

## What Ann sees

- **"Who am I?"** is answered by `whoami`: `ann~chatgpt.com` acting for
  Ann, or `ap-agent`.
- **"Show me invoice FV/2026/11/0042."** Where the server has a folder
  of pages with `conversation.html`, ChatGPT shows Acme's face of the
  invoice inside the conversation
  ([a document shown in the conversation](../the-door-for-agents.md#a-document-shown-in-the-conversation)).
  A step the agent may take is a button there, and a press moves the
  invoice as the agent.
- **A step the class keeps for people** is not taken. The page names it
  and links to the server's own page, and ChatGPT tells Ann to take it
  there.
- **"Approve it."** On the day of the try ChatGPT took the step without
  asking for a confirmation, with the plugin's permission left at
  "Allow low-risk tools". What an agent may do is decided by the class
  ([who may](../notions/who-may.md)), not by a question of the program.

## What to know

- **ChatGPT seems to keep the page for the length of a conversation**
  (seen once). After the server's `conversation.html` changed, a new
  conversation showed the new page, and an old one went on with the
  old.
- **Not tried**: what happens when Ann's pass ends and ChatGPT must
  renew it; an Enterprise workspace; a second member of the workspace
  on the same plugin; ChatGPT on a phone, where OpenAI says custom
  servers are not offered.
