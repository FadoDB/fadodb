# ADR-0122: An agent signs in as itself: its id and a key, at the token address

- Status: Accepted (the owner, 2027-01-02: "yes, add the addresses with the mark, and accept all five", of the five built records on people, groups and signing in, each as it reads, with the points it had put for him to strike); by the same word the addresses of signing in are to join the list of what 1.0 promises, and its item 2, that the pass is the key itself and has no end, is to be marked "may still change" (ADR-0150, item 10); built on 2026-12-11; amends ADR-0071 (items 6 to 9: the token address also gives a pass to an agent or a service that sends its id and one of its keys, as OAuth's client credentials have it; the server publishes that way, and clients that send a secret)
- Date: 2026-12-11

## Context

ADR-0071 gave the server's door for agents, `/mcp`, two ways in: a
pass a person gives a client on the server's page, by OAuth, and a key
an agent sends as it is (ADR-0064). A pass makes the client an agent
of the person's own, such as `ann~claude.ai`, with the person's groups.
A key makes it the user the key belongs to.

Some programs that run agents offer neither a header for a key nor a
way to act for nobody but by OAuth. On 2026-12-11 the owner connected
Viktor, an AI employee that works in Teams, to the test server
`amber-ballad-27`. Viktor's "detect automatically" found the server's
OAuth and connected as `krzysztof~api.viktor.com`, with all the
owner's groups and his work as an administrator and a designer, for
everyone in that Viktor workspace. The owner then asked for Viktor to
have a Fado user of its own. Viktor's other ways in were read on its
screen: "Sign in with your own OAuth app", which still signs a person
in, and "Client ID and secret, no sign-in", app-only access for a
machine identity, which asks for a client id, a client secret and a
token URL, and has no field for a header. The server refuses that
today: its token address takes a code or a renewing pass alone, and
refuses every client that sends a secret.

The words of this record, each with one example:

- **Client credentials** (OAuth 2.1, RFC 6749 section 4.4). A program
  sends its id and its secret to the token address and is given a pass,
  with no person and no page: Viktor sends `viktor` and its key.
- **An agent that signs in as itself.** A user of the database, of the
  kind agent or service, that calls as itself, not for a person:
  `viktor`, in `finance` alone.

## Decision

1. **The token address takes client credentials.** `/auth/token`
   answers `grant_type=client_credentials` from an agent or a service
   of the database: its id as `client_id` and one of its keys as
   `client_secret`. Both come in the header, as HTTP Basic, each
   form-encoded as RFC 6749 asks (`client_secret_basic`), or in the
   form (`client_secret_post`), and once: both at once is refused with
   `invalid_request`.
2. **The pass is the key.** The answer is the key itself as
   `access_token`, of type `Bearer`, with no renewing pass and no
   `expires_in`. The door already takes a key as it is (ADR-0064), so
   nothing new is kept: no grant, no pass of an hour, no table. What
   the program does is done as its user, with its own groups, at
   `/mcp` and at the commands, and the log says that user. Revoking
   the key, its last day, or disabling the user refuses it at its next
   request, not at its next renewal.
3. **An id and a key that do not belong together are one refusal.**
   An unknown id, an unknown, revoked or ended key, a key of another
   user, or a disabled user are all refused with `invalid_client`, with
   the status 401, in the same words, so that a guess learns nothing;
   sent in the header, the refusal asks for `Basic`.
4. **A person's key is refused**, with `unauthorized_client`: a person
   signs in on the server's page, and allows a client there, as
   ADR-0071 has it. A person who wants their own key in a program sends
   it as it is, as before.
5. **A pass for the server's own addresses.** A `resource` the request
   names is `/mcp` or the commands of this server; any other is refused
   with `invalid_target` (RFC 8707). A `scope` is not read: a user's
   rights are its groups.
6. **The server says so.** Its metadata lists `client_credentials`
   among `grant_types_supported`, and `client_secret_basic` and
   `client_secret_post` beside `none` among
   `token_endpoint_auth_methods_supported`. A client a person allows
   still holds no secret: a code or a renewing pass sent with a secret
   is refused with `invalid_client`, as before.
7. **The key is made as every key is**: by an administrator, with
   `create_key` at the commands or Studio's page of the user, or
   `fadodb key new` on the machine. It is still no tool of the door: its
   secret never stands in an agent's conversation.

### A worked case

Krzysztof gives Viktor a user of its own on `amber-ballad-27`:

```json
{"id": "viktor", "kind": "agent", "name": "Viktor", "groups": ["finance"]}
```

He makes it a key in Studio, labelled "Viktor in Teams", and fills
Viktor's screen "Client ID and secret, no sign-in":

| Viktor asks for | He gives |
|---|---|
| Client ID | `viktor` |
| Client secret | the key |
| Token URL | `https://amber-ballad-27.fadodb.app/auth/token` |
| Token endpoint authentication | Client secret as HTTP Basic auth |
| Resource (under Advanced) | `https://amber-ballad-27.fadodb.app/mcp` |

Viktor sends:

```
POST /auth/token
Authorization: Basic dmlrdG9yOmZhZG9f…
Content-Type: application/x-www-form-urlencoded

grant_type=client_credentials&resource=https%3A%2F%2Famber-ballad-27.fadodb.app%2Fmcp
```

and is answered:

```json
{"access_token": "fado_…", "token_type": "Bearer"}
```

It calls `/mcp` with that pass. `whoami` answers `viktor`, in
`finance`. It may approve an invoice, which `INGROUP("finance")` lets
through, and nothing a class keeps for people or for other groups. The
history of the invoice says `viktor`. Krzysztof revokes the key in
Studio, and Viktor's next call is refused with `unauthenticated`.

## The owner's words, and what is mine

- His: "give Viktor a Fado user of its own" and "yes, write the ADR and
  build it" (2026-12-11), on the proposal that the token address take
  an agent's id as Client ID and its key as Client secret.
- Mine, each for him to strike:
  - item 2, the key as the pass. I first told him "a short-lived pass,
    about an hour", which Viktor renews by itself. I chose the key
    instead: revoking it stops the program at once, not up to an hour
    later, and nothing new is kept. Against it: the long-lived secret
    travels with every request instead of once an hour, as it already
    does for a program that sends a key in a header. The other way, a
    pass of an hour for one address made from a grant of no person, is
    a store change and can replace this one without changing what a
    program is told.
  - item 4, a person's key refused.
  - item 5, a `scope` not read.
  - the name of this record.

## Not here

- A client an administrator adds with a secret of its own, apart from a
  user's keys: a key is that secret.
- Passes of a set length for a program, and renewing them: item 2.
- Any change to how a person allows a client.

## Consequences

- An agent's program that asks for a client id and a secret, such as
  Viktor, connects as a user of its own, with only the groups it is
  given, and every step it takes is recorded under its name.
- The server's metadata says it takes secrets: a client that reads it
  and holds none goes on as before, with PKCE.
- No change to the store, the commands or the door.
