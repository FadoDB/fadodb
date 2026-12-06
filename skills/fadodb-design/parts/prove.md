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

A case played by the named people themselves needs them as users: in a
sandbox, an administrator makes them ([`hand-over`](hand-over.md)).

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
production one and none of its documents (ADR-0110): its operator makes
it, at the machine, with `fadodb sandbox new`, and `whoami` there
answers `"sandbox": {"of": ...}`. Build and try there, with sample
documents and with the people who do the work, before production. When
it holds, the app goes to production with its design records:
the export from the sandbox (`fadodb app export`, or
`GET /v1/export_app` at a server), then `preview_import` and
`import_app` in production ([`hand-over`](hand-over.md)).
