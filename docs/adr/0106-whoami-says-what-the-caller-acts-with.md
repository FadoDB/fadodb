# ADR-0106: whoami says what the caller acts with

- Status: Accepted (the owner, 2027-01-02: "yes, add the addresses with the mark, and accept all five", of the five built records on people, groups and signing in, each as it reads, with the points it had put for him to strike); built on 2026-12-01 (#319); amends ADR-0057 (item 4: `whoami` answers one more member), ADR-0055 (the answer of `whoami` in the table), ADR-0071 (item 7: the agent a person connected is told what it acts with)
- Date: 2026-12-01

## Context

The case. On 2026-12-01 the owner connected Claude to the test server
amber-ballad-27, which runs v0.10.0, through `/mcp`. Claude became the
agent of the owner's user, acting for that user, and began, as the
door's sign tells it to, with `whoami`. It read that its user is an
agent in no group and no system group, and whom it acts for, and
concluded that it would be refused what it set out to do. It was not:
the engine took a `define_class` from it a moment later. The answer was
true of the agent's own user and false of the agent at work.

What the engine does, read in the code on main 1b8e0d6:

| The caller | The groups the rules are asked with | What `whoami` answered |
|---|---|---|
| a person, or a user with a key, acting for nobody | its own | its own: right |
| a user with a key that names `for`, through a substitution (ADR-0053) | its own: the substitution lets the call through and gives no group | its own, and `for`: right |
| an agent a person connected through a client, with its pass at `/mcp` (ADR-0071, item 7) | the person's groups and system groups, as they are at that request | the agent's own, which are none, and `for`: wrong |

The manual says it rightly, in Signing in: the agent "has Ann's groups
and system groups, as they are at each request, and never more". The
answer of `whoami` did not.

The items of the decision are proposed: each is the owner's to strike
or to change.

## Decision

1. **`whoami` answers one more member, `acts_with`,** beside `user` and
   `for`. `user` stays what it was, the user the database keeps, so
   that `whoami` and `get_user` say the same of it. The other way,
   making `user.groups` the groups at work, would show a user the
   database does not have.
2. **It is answered when the caller acts for somebody**, that is when
   `for` is answered: an agent a person connected, and a caller that
   names `for`. A caller that acts for nobody reads what it read
   before; its `user` says it all.
3. **Its groups and system groups are the ones the rules are asked
   with at that request**, taken from the call as the engine settled
   it, not worked out again: what the caller reads is what is applied.
4. **It says in words what that means**, under `meaning`, one sentence
   of three:
   - an agent a person connected: *"ann~claude.ai is the agent ann
     connected through a client, and acts with ann's groups and system
     groups as they are at each request: what they let ann do, it does,
     except where a class asks for a person."*
   - a caller through a substitution: *"bob acts for ann through a
     substitution, with bob's own groups and system groups: a rule that
     names ann lets bob through where it takes whoever acts for ann,
     with ACTINGFOR()."*
   - otherwise, groups a program gave the call: *"… with the groups and
     system groups the program that opened the database gave this
     request."*

   The first is chosen when a grant that stands joins the agent and
   the person and the call carries the person's groups; the second
   when the call carries the caller's own.
5. **The names**: `acts_with`, and inside it `groups` and
   `system_groups`, as `user` names them, and `meaning`.
6. **The Go API is as it was.** A Go program holds the principal it
   passes, groups and all; the store answers `acts_with` to the
   command alone.
7. **The door's sign at the server says it**: *"whoami answers who that
   is, and for an agent that acts for a person the groups and system
   groups it acts with, under acts_with."* The door on a machine, which
   is given a key and acts with the key's own groups, says what it
   said.
8. **The words of `for`** say that it is answered for an agent a person
   connected too, as it already was, though the command names nobody.

## Consequences

- An agent at `/mcp` reads, before it acts, what it may do: Claude
  connected by a designer reads `"system_groups": ["designers"]` under
  `acts_with`.
- Played by tests: the store's, with Dan's Claude, which reads Dan's
  system groups, defines a class, and reads none once Dan is no
  designer; Bob through a substitution, who reads his own; and Ann,
  who reads what she read. The command's test, with Ann's Claude. The
  chapter Signing in, whose table now says what Claude reads at
  `/mcp`, played against a server.
- `whoami` of a caller that acts for somebody reads the users and the
  grants once more. It is no hot path.
