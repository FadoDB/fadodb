# ADR-0107: An action sends a file the document holds

- Status: Accepted (the owner, 2027-01-02: "yes, only the writer or who may accept, accept all four", of the four built records on comments, files and pictures, each as it reads, with the points it had put for him to strike); built on 2026-12-01 (#320), released with v0.11.0; amends ADR-0045 (an action definition gains the parameter type `file` and, in the body of a request, the bytes of a file as base64), ADR-0033 (the bytes of a file leave the database in a request of an action, read by the outbox)
- Date: 2026-12-01

## Context

The owner named it "the most important thing" on 2026-12-01: an agent
reads scans and PDFs. Claude reads a PDF given as a `document` content
block and a picture as an `image` block, each with its bytes as base64
inside the request (Anthropic's Messages API: a request of at most
32 MB; PDFs, and pictures in PNG, JPEG, GIF and WebP).

The case. Acme's invoices come in on paper. Bob in sales files one from
Globex with its scan, `scan-0045.pdf`, a variable of the schema `File`
(ADR-0033). A rule of the class asks Claude to read the supplier, the
number, the day it was issued and the total from the scan, and writes
them into the invoice. Ann in finance checks them against the scan and
approves the invoice.

What the engine could not do, read in the code on main eb22b31:

- An action definition sends what its formulas make (ADR-0045), and a
  formula sees the facts of a file, its hash, name, kind and size,
  never its bytes. No function makes base64, and none should: formulas
  run on three evaluators, the Go VM, SQL and the browser, and inside
  the commit.
- A parameter of an action is a scalar, a json value or a list of rows
  (ADR-0085). None carries a file.

The items of the decision are proposed: each is the owner's to strike
or to change.

## Decision

1. **A parameter may be of the type `file`.** It is one file the rule's
   document holds. A rule gives it the name of a variable of the schema
   `File` of its class, `"file": "scan"`, as it gives a rows parameter
   the name of a rows variable. Anything else is refused when the class
   is defined: a formula, a variable of another type, a name the class
   does not have.
2. **The call carries the facts, not the bytes.** When the commit
   queues the action, the facts of the file are written with the call,
   as they were at that version: `{"hash": …, "name": "scan-0045.pdf",
   "media_type": "application/pdf", "size": 48213}`. The outbox and the
   log hold no bytes.
3. **The formulas of the request read the facts**, as `file.name`,
   `file.media_type`, `file.size` and `file.hash`, so that a request can
   say what kind of file it sends. A formula that reads the file whole
   is refused, as for any object.
4. **The bytes stand where the body says**, as an object of the one
   property `base64` that names a file parameter: `"data": {"base64":
   "file"}`. They are written as base64, the standard alphabet with
   padding. Such an object stands only in the body of a request. In the
   argument a rule gives a json parameter it is what it was, an object.
5. **The outbox reads the bytes when it sends the request**, from the
   blob store, after the commit, never inside it, and at every attempt.
6. **At most 20 MiB of one file goes in a request** (`MaxFileSent`). Its
   base64 is 28 MB, inside the 32 MB of a request to Anthropic, with
   room for the rest. It is fixed, not a setting: the one service that
   needs it now takes no more, and a setting can come with a service
   that takes more.
7. **What does not go out fails the action, each with its code**, dead
   at once:
   - `no_file`: the document held no file in the variable when its rule
     ran;
   - `blob_too_large`: the file is larger than 20 MiB;
   - `unknown_blob`: the blob store does not hold the bytes.

   A blob store that cannot be read now is no answer, asked again, as a
   receiver that does not answer is.
8. **Only a file of the rule's own document goes out.** A trial,
   `TryAction`, stands in no document and refuses a call that gives a
   file, with `not_allowed`. A preview, `PreviewAction`, shows the
   request with `(the 48213 bytes of scan-0045.pdf, as base64)` where the
   bytes would stand, and reads none.
9. **Nothing changes for secrets and hosts.** The request goes over its
   connection to the hosts the host program lists, as every request
   does.
10. **What was sent is known from the outbox**: the call holds the hash,
    and the hash is the bytes. The sending is no read of the log of
    reads (ADR-0067).
11. **The Go API gains the constant `MaxFileSent`.** Nothing else in it
    changes.
12. **A sample, `claude.read`**, beside `claude.ask`: Claude reads one
    file, a PDF as a `document` and a picture as an `image`, and answers
    in the same parts. The guide's "Reading a file" has it whole, with
    the invoice of the case.

## The ways not taken

| The way | Why not |
|---|---|
| a function `BASE64(scan)` in formulas | a formula runs on three evaluators and inside the commit; the bytes would have to reach SQL and the browser, and a commit would read 20 MiB |
| the bytes in the call itself, written at the commit | the outbox and the log would hold every file again, and a retry would send what the commit read, not what the store keeps |
| a form, `multipart/form-data`, or a second request that uploads the file first (Anthropic's Files API) | the Messages API takes the bytes in the message; an upload is a second action, which a rule can name when a service needs it |
| an address of the file on the server, sent in place of the bytes | the service would have to reach the server, and the address would be a key to the file |
| a Go function of the host program | `fadodb serve` runs none, and the people who need it run the server |
| a data address, `data:application/pdf;base64,…`, as OpenAI's form takes it | not needed by Claude; a second form of the same object, `{"data_url": "file"}`, can come with that need |

## Consequences

- Bob files the invoice with its scan, and Claude's reading is in it
  before Ann opens it: the supplier, the number, the day and the total.
- The memory of a send grows with the file: 20 MiB read and 28 MB
  written as base64, for each of the outbox's workers that sends one at
  that moment.
- Played by tests: the stand-in of Anthropic's Messages API checks the
  content block and its base64 exactly, for a PDF and a PNG; a file too
  large, a file the store lost and an invoice without a scan fail with
  their codes, and the stand-in is not asked; a preview reads no bytes,
  and a trial sends none. The schema of a definition, `api/action.schema.json`,
  takes `file` where the engine does.
- Not tried against Anthropic's own service: no key was used.
