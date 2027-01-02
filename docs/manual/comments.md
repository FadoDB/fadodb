# Comments

People and agents who work on one document talk about it: an approver
asks why a taxi was taken, the author answers, an agent that read the
receipt says what it saw. In FadoDB a comment is kept by the engine
beside its document: its words, who wrote them, when, and the version
of the document they were written on. A comment makes **no version** of
the document: no rule runs, no formula is worked out, and the values,
the state and the version stay as they are. Each comment is an event,
so the log and the stream of changes hold it with who and when.

A comment may also be on chosen words of a text, answer another in a
thread, close a thread, or **suggest** other words for the ones it is
on, which a person then accepts or rejects: see [On words, threads and
suggestions](#on-words-threads-and-suggestions).

This chapter is the reference for comments. A test plays what stands
here on each push. The design is
[ADR-0098](../adr/0098-comments-on-a-document.md), and for words,
threads and suggestions
[ADR-0121](../adr/0121-comments-on-words-and-suggestions.md).

## The class

A trip its author files and accounting pays. The author and approvers
read it; nobody else does.

```json
{
  "name": "Trip",
  "title": "what",
  "variables": {
    "what": {"type": "text", "required": true},
    "cost": {"type": "money", "scale": 2}
  },
  "states": {"initial": "draft", "list": ["draft", "filed", "paid"], "final": ["paid"]},
  "transitions": [
    {"name": "file", "from": "draft", "to": "filed"},
    {"name": "pay", "from": "filed", "to": "paid"}
  ],
  "access": {
    "read":   "CREATEDBY() = USER() OR CREATEDBY() = ACTINGFOR() OR INGROUP(\"approvers\")",
    "create": "INGROUP(\"everyone\")",
    "update": "CREATEDBY() = USER()",
    "delete": "CREATEDBY() = USER()"
  }
}
```

Nothing in the class speaks of comments: every class takes them.

## What it does

Ola makes a trip. Anna is in the group `approvers`. Piotr is a
colleague with no part in it. The reader is an agent that reads
receipts for Ola, as her substitution lets it.

<!-- what it does -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Ola | makes a trip, "Taxi to the airport", 120.00 PLN | allowed, version 1 |
| 2 | Anna | comments "Why a taxi? The train is cheaper." | allowed, on version 1 |
| 3 | Ola | comments "The last train had left." | allowed, on version 1 |
| 4 | Piotr | comments "Nice trip." | refused, unknown_document |
| 5 | Piotr | reads the comments | none |
| 6 | Ola | reads the trip | version 1 |
| 7 | the reader, for Ola | comments "The receipt says 23:40." | allowed, on version 1 |
| 8 | Ola | reads the comments | anna, ola, reader for ola |
| 9 | Ola | comments "Booked by phone." with the key `ola-9` | allowed, on version 1 |
| 10 | Ola | sends step 9 again | the same comment |
| 11 | Ola | comments "Booked online." with the key `ola-9` | refused, key_reused |
| 12 | Ola | files the trip | allowed, version 2 |
| 13 | Ola | comments, saying she read version 1 | refused, stale_version |
| 14 | Ola | pays the trip | allowed, version 3 |
| 15 | Anna | comments "Paid back on 28 November." on the paid trip | allowed, on version 3 |
| 16 | Ola | reads the events of the trip | created, commented, commented, commented, commented, transition, transition, commented |

- **A comment is the writer's.** The engine writes who it was, what
  they are, person, agent or service, and whom they acted for, as the
  reader's comment of step 7 says; the moment and the business day are
  the commit's. The caller says only the words.
- **A comment makes no version** (step 6). Its event, `commented`, has
  the version the comment was written on as its `before_version`, and
  no `after_version`. `history` lists versions, and so shows no
  comment; `events` and the stream of changes show every one.
- **A final state takes comments** (step 15): a note after the fact is
  part of the document's story.
- **Sent twice with a key**, a comment is answered as it was the first
  time, and nothing is written again (step 10); the same key with
  other words is refused (step 11). An agent that may lose an answer
  gives a key to every comment.
- **A comment may say which version its writer read** (step 13): when
  the document has moved on, it is refused and nothing is written.

## A comment

The answer of `comment`, and each element of `comments`:

<!-- a comment -->
```jsonc
{
  "comment_id": "01M8D2A9K3",
  "class": "Trip",
  "doc_id": "01M8D2A6R0",
  "text": "The receipt says 23:40.",
  "actor_id": "reader",
  "actor_kind": "agent",
  "actor_for": "ola",
  "version": 1,
  "business_date": "2026-11-26",
  "ts": 1795725296
}
```

<!-- the members -->
| Member | What it is |
|---|---|
| `comment_id` | the comment's id, and the id of its event |
| `class`, `doc_id` | the document it is on |
| `text` | the words |
| `actor_id` | who wrote them |
| `actor_kind` | what they are: `person`, `agent` or `service`; left out when the caller did not say |
| `actor_for` | whom they acted for; left out when they acted for themselves |
| `version` | the version of the document the comment was written on |
| `business_date` | the business day of the commit |
| `ts` | the moment, in seconds since the epoch |

## The words

- **Plain text.** Nothing in it is read as markup; a page shows it as
  it is.
- **Line breaks are kept**, and a carriage return before one is
  dropped. A tab is kept. Any other control character is refused.
- **Words that are empty once trimmed are refused**, and so are words
  longer than the database's limit for a text, 65,536 characters
  unless the database was made with another (see
  [Opening a database](opening-a-database.md)).
- **A comment is never changed and never removed.** A correction is a
  new comment.

## Who may

<!-- who may -->
| To | A caller needs |
|---|---|
| comment | to see the document as it is stored now |
| read the comments | to see the document, as it is stored or as it was last when it was deleted |
| read the comments past the read rule | the system group `content-administrators`, and a reason, which the log of reads keeps |

- **Seeing is enough.** A comment changes nothing of the document, so
  the update rule and the rights of the variables do not apply to it.
- **A caller who may not see the document** is answered as if there
  were no such document (step 4), and reads no comment (step 5), as
  `events` answers them.
- **A content administrator comments only where the rules let them**:
  `comment` takes no reason.
- **A user that talks to people outside the company reads no comment
  and writes none** ([ADR-0151](../adr/0151-what-an-outside-user-may-send-and-that-it-sees-none-of-the-companys-people.md)).
  A comment is the company's own note on a document. To a user marked
  `outside`, `comment`, `comments`, `resolve`, `accept` and `reject`
  answer `forbidden`, and neither `events` nor the stream of changes
  tells it that a comment was written.

## What is refused

<!-- what is refused -->
| The caller | Code | The refusal names |
|---|---|---|
| comments on a document they may not see, or one that was deleted | `unknown_document` | |
| gives no words, or only spaces and line breaks | `required` | `/text` |
| gives a control character other than a line break or a tab | `bad_value` | `/text` |
| gives more words than the database's limit for a text | `out_of_range` | `/text` |
| says they read a version the document is no longer at | `stale_version` | |
| sends a key another command used | `key_reused` | |
| comments at another moment than now, with `at` | `not_allowed` | |

## On words, threads and suggestions

A comment may be on **words** of a text variable: the variable and the
words, as they stand in the version it is written on. They must stand
there once; quote more of the words around them when they stand more
than once. A comment on words, like one on the whole document, opens a
**thread**. A **reply** names the thread's first comment in
`reply_to`. `resolve` closes a thread; a later reply opens it again.

A **suggestion** is a comment on words with `replace_with`: the words
it would put in their place, empty to take them out. Its words may be
left out: the replacement says it. A suggestion is decided once:
`accept` puts its words in, `reject` says no. A suggestion is not
resolved.

**Accept is a commit, as the caller.** It puts the new words in place
of the old, in the variable as it stands, as a `set` of that variable
would: the class's update rule and the rights of the variable decide.
Named with a `transition`, it takes that transition with the words as
its values, in the same one commit, as `transition` takes values: so a
record that must first go back to be changed is changed as it goes
back. The thread gets a line `accepted`, with the version the commit
made, and the event of the commit names the suggestion as its cause,
so its writer stands in the history of the words.

**Words that moved.** When the words a suggestion is on no longer
stand once in the variable, someone changed the text since; the
suggestion is refused with `words_gone`, and can only be rejected. A
comment whose words are gone stays in its thread, and `comments` says
so.

The trip again. Ola wrote it; Anna reads it as an approver; the reader
is Ola's agent.

<!-- on words -->
| Step | Who | Does | Answer |
|---|---|---|---|
| 1 | Anna | comments "Which airport?" on the words "the airport" of `what` | allowed, on version 1 |
| 2 | Ola | replies "Chopin." | allowed, a reply |
| 3 | Anna | resolves the thread | allowed, a resolve |
| 4 | the reader, for Ola | suggests "Chopin airport" for the words "the airport" | allowed, a suggestion |
| 5 | Anna | accepts it | refused, forbidden at /access/update |
| 6 | Ola | accepts it | allowed, version 2: Taxi to Chopin airport |
| 7 | Anna | suggests "Train" for the words "Taxi" | allowed, a suggestion |
| 8 | Ola | changes `what` to "Bus to Chopin airport" | allowed, version 3 |
| 9 | Ola | accepts Anna's suggestion | refused, words_gone |
| 10 | Anna | rejects her own suggestion | allowed, a rejected |
| 11 | Ola | reads the comments | 7 comments, 3 threads, none open, the words of none found |

- **Who may.** Whoever may comment may comment on words, suggest,
  reply, resolve and reject; a writer who rejects their own suggestion
  takes it back (step 10). Accepting changes the document, and so is
  the class's to allow (step 5).
- **An agent suggests as anybody does** (step 4), and a person who may
  change the document accepts it. A class that keeps the words for
  people says so in its update rule, with `USERKIND() = "person"`, as
  the class of an app's design does for every record but an agent's
  own that nobody has confirmed ([An app's design](design-records.md)).

The suggestion of step 4, as `comments` reads it after step 11:

<!-- a suggestion -->
```jsonc
{
  "comment_id": "01M8D2B1Q4",
  "class": "Trip",
  "doc_id": "01M8D2A6R0",
  "text": "",
  "actor_id": "reader",
  "actor_kind": "agent",
  "actor_for": "ola",
  "version": 1,
  "business_date": "2026-11-26",
  "ts": 1795725296,
  "kind": "suggestion",
  "variable": "what",
  "words": "the airport",
  "words_found": false,
  "replace_with": "Chopin airport",
  "open": false
}
```

<!-- the members of a comment on words -->
| Member | What it is |
|---|---|
| `kind` | `suggestion`, `reply`, `resolve`, `accepted` or `rejected`; left out for a comment that opens a thread |
| `reply_to` | for an answer: the first comment of its thread |
| `variable`, `words` | the words of a text variable the comment is on, as they stood in `version` |
| `words_found` | read by `comments`: whether the words stand once in the document now, as the caller sees it |
| `replace_with` | a suggestion's: the words it would put in their place |
| `made_version` | an `accepted`'s: the version of the document the accept made |
| `open` | read by `comments`, on the first comment of a thread: a suggestion not yet decided, or a thread whose last answer is no resolve |

The commands, and their calls in Go:

<!-- the commands -->
| Command | Go | Takes |
|---|---|---|
| `comment` | `Comment`; `CommentWith` with what it takes beyond the words | `variable` and `words`; `replace_with`; `reply_to` |
| `resolve` | `Resolve` | `thread`, and words or none |
| `accept` | `Accept` | `suggestion`, and a `transition` or none |
| `reject` | `Reject` | `suggestion`, and words or none |

Each takes a `key`, so a retry writes once, and the `version` its
sender read.

<!-- what is refused on words -->
| The caller | Code | The refusal names |
|---|---|---|
| gives words and no variable | `bad_value` | `/variable` |
| names a variable the class does not have | `unknown_variable` | `/variable` |
| names a variable that holds no text | `bad_value` | `/variable` |
| gives words that do not stand once in the variable | `bad_value` | `/words` |
| suggests the words a suggestion takes out | `bad_value` | `/replace_with` |
| replies to a comment the document does not have | `unknown_comment` | `/reply_to` |
| replies to an answer, not to the first comment of a thread | `bad_value` | `/reply_to` |
| resolves a suggestion | `bad_value` | `/thread` |
| accepts a comment that is no suggestion | `bad_value` | `/suggestion` |
| accepts a suggestion whose words no longer stand once | `words_gone` | |
| accepts or rejects a suggestion that was decided | `not_allowed` | |

## Not here yet

- Who may comment, narrower than who may read: a rule of the class for
  it.
- Mentions of a person, files on a comment, reactions.
- A rule or an action that runs on a comment, and a formula that reads
  comments.
- The words of comments in a SQL view and in the copy for analysts;
  their events are there.
- Taking a comment out, for a reason the law gives.
