# Prove it, then try it

Steps 5 and 6 of [the guide](../SKILL.md). An app is not done when the
engine accepts it; it is done when the three gains are shown with a
case from the person's business.

## The played case

Take one case of the story with named people: "Ann files a laptop for
2,400 PLN; her manager Bob approves; Ann cannot approve her own." Write
it as steps, each with who does it and what must come out, including
the refusals: the person who may not, refused with `forbidden`; the
document that is not ready, refused with `guard_false`. The pages under
[`shapes/`](../shapes/) each hold such a story, which a test plays.

Through the door you act as yourself, so you play what you may and
read the rest:

- `preview` of each step answers what it would do, the rules it fires
  and the values it sets, and writes nothing;
- `preview_draft` runs a definition not yet defined against a document;
- `transitions` answers which moves you may take now;
- the line of `access.transition` for each move, read with the values
  of the case, says who else may.

A case played by several people, such as one who files and another who
approves, you play whole in a sandbox of the server: make each as a test
person there with `create_user`, with the groups their steps ask for,
and take each step as them, with `as` beside `sandbox`:
`{"class": "Expense", "id": "E-1", "transition": "approve", "sandbox": "sandbox", "as": "test-ann"}`
(ADR-0137, item 23, on main, not yet in a release). Give them ids nobody
has on the server, such as `test-ann`: a user of the server is never
played. Play what must be refused too. The log says that you played
them. In a sandbox made at the machine an administrator makes the users
([`hand-over`](hand-over.md)).

## The three gains, shown

| Gain | Show |
|---|---|
| one place | every party is a pointer into the list that keeps it; no table or class of the app keeps what another already keeps; each `description` says `Born`, `Owner`, `List` |
| by itself | each follow-up of the plan happened when the case reached it: the row, the child, the reminder in `due` at a later moment, the request in the `outbox` ([`automation`](automation.md)) |
| ask how it stands | each status question of the plan gets the right answer ([`status`](status.md)) |

Tell the person what you proved and how, in a few lines, and what you
could not.

## The sandbox

A sandbox is a second database with every app and group of the
production one and none of its documents; `whoami` there answers
`"sandbox": {"of": ...}`. A server whose operator allows it makes its
own (ADR-0137, on main, not yet in a release): `list_sandboxes` answers
which there are and how many it may have, the one named `sandbox` is
there from the start, and `make_sandbox` with a `name` makes another.
You work in it from where you are: say its name in every command,
`{"class": "Expense", "values": {...}, "sandbox": "sandbox"}`, and the
command is carried out there. One that leaves it out is carried out on
the server. A person opens the sandbox on the server's page. On other
servers the operator makes one at the machine, with
`fadodb sandbox new` (ADR-0110), and you are connected to it as to any
server. Build and try
there, with sample
documents and with the people who do the work, before production. Before
a sandbox is made, say what goes in with it: `"design_of": "app"` in a
class whose documents are screens of an app, and `"sandbox_rows": true`
in a table everybody needs and that names no person's money, such as
cost centres; `empty_tables` names the tables that came without rows,
which you fill with made-up ones. A server's sandbox sends nothing
outside: an action there ends with `outbound_off`. When
it holds, the app goes to production with its design records and its
screens. From a server's own sandbox, `preview_import` with
`{"from_sandbox": "sandbox"}`, sent to the server itself, answers what
would change there, a line for each thing: show the person that list,
with what is refused and why, and what both sides changed. Send
`import_app` when they say so, with the lines they chose in `take`, each
as the list gave it. When something is newer on the server,
`{"from_server": true, "sandbox": "sandbox"}` brings it into the sandbox
the same way. The rows of a table that does not say `sandbox_rows` do not
come back. From a sandbox made at the machine it is a file: the export
(`fadodb app export`, or `GET /v1/export_app` at a server), then the same
two commands with `package` in production ([`hand-over`](hand-over.md)).
