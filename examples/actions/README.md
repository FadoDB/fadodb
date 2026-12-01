# Sample action definitions

Action definitions in JSON, the same document the Go API's `DefineAction`
takes (ADR-0045). `TestExampleActions` in `fado/outbound` defines every
file and sends it to a local receiver on each push, so a sample that no
longer holds against the engine fails CI.

**Status on 2026-12-01:** three samples, the generic webhook and two
that ask a model. By the owner's ruling of 2026-11-10 the repository
carries no definitions for particular services: those come with real
needs, and [`docs/actions.md`](../../docs/actions.md) says how to write
one for any REST API. Asking a model is the first such need, Phase 11's
AI actions in apps; the two are checked against a stand-in, not yet
against the services. A format for publishing several definitions
together, a package, is planned and waits for the first real
integration.

## `webhook.json`

`webhook.send` sends the event that fired a rule to one receiver, as the
signed call of [`api/call.schema.json`](../../api/call.schema.json). It
names no host: the address and the signing key are secrets of the
connection `webhook`, which the host program supplies and whose hosts it
lists.

```go
out, err := outbound.Allow(outbound.Options{
    Connections: map[string][]string{"webhook": {"hooks.example.com"}},
})
db, err := fado.Open(path, fado.Options{
    Outbound: out,
    Secrets: func(ctx context.Context, connection, name string) (string, error) {
        return vault.Get(ctx, connection, name) // "webhook", "url" or "signing_key"
    },
})
```

A rule then says when to send, and what to keep of the answer:

```json
{"on": "enter", "state": "approved",
 "do": [{"action": "webhook.send",
         "args": {"topic": "\"invoice.approved\""},
         "into": {"sent": "OK", "send_error": "ERROR"}}]}
```

A second receiver is a second definition: copy the file, give it another
name and another connection.

## `claude.json`

`claude.ask` asks Claude one question through Anthropic's Messages API
and answers the text of the reply in parts, which a computed variable
joins with `JOIN(answer.text, "")`. The key is the secret `key` of the
connection `claude`, whose host the program lists:

```go
out, err := outbound.Allow(outbound.Options{
    Connections: map[string][]string{"claude": {"api.anthropic.com"}},
    Timeout:     time.Minute, // a model may take its time
})
```

## `openai.json`

`openai.ask` asks a model in the form of OpenAI's Chat Completions, which
OpenAI speaks and so do most model servers a company runs itself. The
address and the key are the secrets `url` and `key` of the connection
`openai`, and the rule names the model. Its answer comes in the same
parts as `claude.ask`'s, so a class can name either.

[Asking a model](../../docs/actions.md#asking-a-model) in the guide has
the whole invoice that asks.
