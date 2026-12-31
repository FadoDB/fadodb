# Hand over and go live

Step 7 of [the guide](../SKILL.md). Some things are never an agent's.
An app nobody can use because nobody made its groups is not live; so
end your work with a list of what an administrator must do, in the
order they do it, and say it plainly.

## What only an administrator or the operator does

| What | Who | How |
|---|---|---|
| the groups the rules name, each with what it is for | a database administrator | `create_group`; an agent may make them only when it acts for an administrator who said yes, and never in silence |
| the people, and their groups | a database administrator | `create_user`, `set_user`; the people are often born in the HR system, and the list of users follows it |
| a key, an invitation, a link to set a password | a database administrator, at a terminal | never through an agent: the secret would stay in its conversation |
| the secret of a connection to another system | the operator | in the server's settings; a definition reads it with `SECRET("name")`, and you never ask for it |
| a connection allowed for an action | the operator | the server's settings name the hosts it may call |
| a sandbox, and taking the app to production | the operator, and an administrator | `make_sandbox`, a designer's, where the server's settings have `sandboxes` (ADR-0137, released with v0.11.0), then `preview_import` and `import_app` with `from_sandbox`, a designer's too, after the person has seen the list; or `fadodb sandbox new` at the machine, `fadodb app export`, then the two commands with `package` |

## The hand-over list

Write it for the person, from the plan:

1. **Groups to make**, each with its name, what it is for, and who is
   in it.
2. **People to add**, or the import that brings them.
3. **Connections and their secrets** the operator must give, each with
   the system and what the app sends it.
4. **What was proved**, and what was not ([`prove`](prove.md)).
5. **Going live**: the import into production, then the people
   invited, then the first real document, watched.
6. **What waits**: the open points of the plan, each with who decides.

Keep the list as a `note` among the app's design records, so that the
next agent sees what was handed over and what is still open.
