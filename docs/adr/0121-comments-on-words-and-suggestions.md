# ADR-0121: Comments on words, threads and suggestions

- Status: Accepted (the owner, 2027-01-02: "yes, only the writer or who may accept, accept all four", of the four built records on comments, files and pictures, each as it reads, with the points it had put for him to strike). By the same word a suggestion is to be rejected before 1.0 only by whoever wrote it or by whoever may accept it, where items 6 and 10 let whoever may read the document reject it; built on 2026-12-07; amends ADR-0098 (a comment may be on words of a text, answer a thread, close it, or suggest other words; three commands join `comment` and `comments`; its "Not here" loses replies), ADR-0114 (item 6: only a person changes the words of a design record or revises it, but for the agent that wrote it, until it is first confirmed), ADR-0055 (three commands join the table); amended by ADR-0151 (`resolve`, `accept` and `reject` refuse a user that talks to people outside the company)
- Date: 2026-12-07

## Context

An app's design is kept as documents of `DesignRecord` (ADR-0114): a
plan, decisions and notes, in Markdown. The owner wants a record worked
on as a document is worked on in the editors people know: on
2026-12-06 he asked what it would take "to work like the Claude Docs
editor (comments, in-text replacements)", and on 2026-12-07 he named
it again, "with comments, and in-text replacement".

What a document has today is ADR-0098: a comment on the whole
document, never changed and never removed, with no replies. Three
things are missing:

- a comment on chosen words, which stays with them;
- a thread: replies under a comment, and a way to close it;
- a suggestion: these words in place of those, accepted or rejected
  by a person.

Three places for a suggestion were put to the owner on 2026-12-07:

| | A. The engine's comments grow | B. A class of suggestions | C. A list inside the record |
|---|---|---|---|
| Who may read it | whoever may read the document | its own read rule, which cannot follow the document's (why ADR-0098 put comments in the engine) | the record's |
| Works on any document | yes | yes, as a class of its own | `DesignRecord` only |
| A new version of the record | no | no | each suggestion and each reply |

He answered "a".

## Decision

### What a comment may be

1. **A comment may be on words** of a text variable: the variable and
   the words as they stand in the version it is written on. They must
   stand there once, or the comment is refused with `bad_value` at
   `/words`. A comment on words opens a thread, as a comment on the
   whole document does.

2. **A reply** names the first comment of its thread in `reply_to`. It
   answers that first comment only, never another reply, and it is on
   no words.

3. **`resolve` closes a thread**, with words or none; a later reply
   opens it again. A suggestion is not resolved: it is accepted or
   rejected.

4. **A suggestion** is a comment on words with `replace_with`: the
   words it would put in their place, empty to take them out. Its own
   words may be left out.

5. **`accept` puts a suggestion's words in**, in one commit, as the
   caller: a `set` of the variable, through the class's update rule and
   the variable's rights, or, with `transition`, that transition with
   the words as its values, as `transition` takes values. The thread
   gets a line `accepted` with the version the commit made, in the same
   transaction; the event of the commit names the suggestion as its
   cause, so its writer stands in the history of the words.

6. **`reject` says no**, with words or none. A suggestion is decided
   once: a second accept or reject is refused with `not_allowed`.

7. **Words that moved.** When the words a suggestion is on no longer
   stand once in the variable, the text changed since it was written:
   `accept` is refused with the new code `words_gone`, and the
   suggestion can only be rejected.

8. **`comments` says how each thread stands**: on the first comment of
   a thread, `open`; on a comment on words, `words_found`, whether they
   stand once in the document now, as the caller sees it.

9. **Nothing is changed or removed**, as ADR-0098, item 7, says: a
   reply, a resolve, an accepted and a rejected are rows added, each
   with its own `commented` event.

### Who may

10. **Whoever may comment** may comment on words, suggest, reply,
    resolve and reject: whoever may read the document as it is stored
    now. Accepting changes the document, so the class decides it.

### The agent suggests

11. **A design record's words are changed by a person, or by the
    agent that wrote it until it is confirmed.** The update line of
    `DesignRecord` gains
    `AND (USERKIND() = "person" OR (CREATEDBY() = USER() AND ISBLANK(confirmed_by)))`,
    and its line for `revise` gains `AND USERKIND() = "person"`. An
    agent creates a record and corrects its words while nobody has
    confirmed it; once a person has confirmed it, even after `revise`,
    the agent comments on it and suggests changes, and a person
    accepts them. `confirmed_by` is written by the rule at `confirm`
    and by nobody's hand, so it is blank exactly until the first
    confirm. Another agent of the same person is another user and does
    not change it either. The
    line for `revise` is needed too: a transition with a line of its own
    checks the values given with it by the rights alone, not by
    `update` (the manual's chapter on a class), so an agent
    that could revise could change the words as it revised. A database
    made before gets the next version of the class when it is opened,
    as every class the engine brings does.

### Kept, and read

12. **A table of the engine's, `fado_comment_marks`**: for each comment
    that is on words, a suggestion or an answer, its kind, the thread it
    answers, the variable and the words, the replacement, and for an
    accepted the version made. It is made when a database is opened, an
    older one too, so the table of ADR-0098 and the schema's number stay
    as they are, and an older engine passes over it. A comment with no
    line there is a comment on the whole document. The name is one no
    class or table may take.

13. **Three commands** join the table: `resolve` (`thread`, `text`),
    `accept` (`suggestion`, `transition`) and `reject` (`suggestion`,
    `text`), each taking a key, the version read, the business date
    and `for`, as `comment` does. `comment` takes `variable`, `words`,
    `replace_with` and `reply_to`. In Go: `CommentWith`, `Resolve`,
    `Accept`, `Reject`; `Comment` stays as it is.

14. **Two refusal codes**: `unknown_comment`, a thread or a suggestion
    the document does not have (status 404), and `words_gone` (409).

## The owner's words, and what is mine

- His: a design record worked on like a document in Claude Docs, with
  comments and in-text replacement (2026-12-06 and 2026-12-07), and
  "a", that it is kept in the engine's comments (2026-12-07). Comments
  on chosen words, replies, resolving a thread, and suggestions that
  are accepted or rejected are what he named.
- Item 11 was put to him on 2026-12-07 as the default of a question he
  did not answer: the agent always suggests, and a person may type or
  suggest. He went on without striking it. Then, asked whether an agent
  may change the words of a record it proposed itself while nobody has
  confirmed it, he said "4. yes" (2026-12-07): the update line was
  changed to let it.
- Mine, each for him to strike: that whoever may read may suggest and
  reject (item 10), the author so taking their suggestion back; "accept
  all" left to a page, which accepts one by one, oldest first, each on
  its own; words matched as written in the text, Markdown and all, not
  as a page shows them; a reply that answers only the first comment of
  a thread; resolve as a command of its own, not a member of `comment`;
  the names of the commands, the members, the table and the two codes;
  item 11's line on `revise`; "nobody has confirmed it" read as never
  confirmed, so a record revised after a confirm stays a person's.

## Not here

- A comment's words or its thread in a SQL view or the copy for
  analysts.
- Mentions of a person, reactions, files on a comment.
- A comment's place kept as the text changes: a comment stays on the
  words as they were written, and `comments` says when they are gone.

## Consequences

- An agent proposes a change to a record and a person decides on it,
  word by word, with what was said about it kept beside the record.
- Any class gets comments on words and suggestions; a class that keeps
  its words for people says so in its update rule.
- One more table in every database, empty until somebody comments on
  words. A comment on the whole document is kept as before, and a key
  given for one before keeps its meaning.
