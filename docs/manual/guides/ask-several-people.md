# Ask several people and go on when all have agreed

A new vendor is taken on only when each person asked has said yes:
finance, legal, whoever purchasing names. One no is enough to refuse
it, and then nobody else needs to answer.

Each answer is a document of its own, a review, so that each person
answers their own, in their own time, and the history says who said
what. The review names its vendor in a role, and the vendor moves by
itself once the reviews say so (record 0116, proposed).

## The classes

The review names the vendor it is for, in the role `vendor`:

```json
{
  "name": "VendorReview",
  "title": "reviewer & \" on \" & TEXT(vendor)",
  "variables": {
    "vendor":   {"type": "ref", "class": "Vendor", "required": true},
    "reviewer": {"type": "text", "required": true},
    "comment":  {"type": "text"}
  },
  "states": {"initial": "asked", "list": ["asked", "agreed", "declined", "withdrawn"],
             "final": ["agreed", "declined", "withdrawn"]},
  "transitions": [
    {"name": "agree",    "from": "asked", "to": "agreed"},
    {"name": "decline",  "from": "asked", "to": "declined"},
    {"name": "withdraw", "from": "asked", "to": "withdrawn"}
  ],
  "access": {
    "read":   "INGROUP(\"staff\")",
    "create": "INGROUP(\"purchasing\")",
    "update": "reviewer = USER() AND STATE() = \"asked\"",
    "delete": "FALSE",
    "transition": {
      "agree":    "reviewer = USER()",
      "decline":  "reviewer = USER()",
      "withdraw": "INGROUP(\"reviewers\")"
    }
  }
}
```

The vendor asks its reviewers when it is submitted, and moves by
itself:

```json
{
  "name": "Vendor",
  "title": "name",
  "variables": {
    "name":      {"type": "text", "required": true},
    "reviewers": {"type": "array<text>"},
    "agreed":    {"type": "number", "mode": "live",
                  "formula": "LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = \"agreed\")"}
  },
  "states": {"initial": "draft", "list": ["draft", "in_review", "approved", "refused"],
             "final": ["approved", "refused"]},
  "transitions": [
    {"name": "submit", "from": "draft", "to": "in_review", "guard": "COUNT(reviewers) > 0"},
    {"name": "all_agreed", "from": "in_review", "to": "approved", "automatic": true,
     "guard": "LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = \"agreed\") = COUNT(reviewers)"},
    {"name": "one_declined", "from": "in_review", "to": "refused", "automatic": true,
     "guard": "LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = \"declined\") > 0"}
  ],
  "access": {
    "read":   "INGROUP(\"staff\")",
    "create": "INGROUP(\"purchasing\")",
    "update": "INGROUP(\"purchasing\") AND STATE() = \"draft\"",
    "delete": "FALSE",
    "transition": {"submit": "INGROUP(\"purchasing\")"}
  },
  "rules": [
    {"on": "transition", "name": "submit",
     "do": [{"action": "create", "class": "VendorReview", "each": "reviewers", "as": "who",
             "id": "ID() & \"-\" & who", "values": {"vendor": "REF()", "reviewer": "who"}}]},
    {"on": "enter", "state": "refused",
     "do": [{"action": "transition", "class": "VendorReview", "where": "vendor = REF()", "name": "withdraw"}]}
  ]
}
```

The two classes name each other, so they are defined together, in one
call: `DefineClasses`, or `define_classes` for an agent.

## What it does

Pat is in `purchasing`; Fred, Lena and Paul are in `reviewers`. All
four are in `staff`.

| Who | Does | Answer |
|---|---|---|
| Pat | creates the vendor Nordtex, with `fred` and `lena` as reviewers, and submits it | `in_review`; after the commit two reviews are made, `V-1-fred` and `V-1-lena`, each `asked` |
| Lena | agrees to Fred's review | refused, `forbidden` at `/access/transition/agree` |
| Fred | agrees to his | done; Nordtex stays `in_review`, `agreed` is 1 |
| Pat | takes `all_agreed` himself | refused, `forbidden`: nobody takes an automatic transition by name |
| Lena | agrees to hers | done; Nordtex is `approved` by itself: its history has `all_agreed`, made as Lena, with her answer as its cause |
| Pat | creates the vendor Baltic Steel, with `fred`, `lena` and `paul`, and submits it | `in_review`, three reviews `asked` |
| Fred | declines his | done; Baltic Steel is `refused` by `one_declined`, and the reviews of Lena and Paul are `withdrawn`: its history has the move and an `action_run` for each review withdrawn |
| Lena | agrees to hers | refused, `wrong_state`: a withdrawn review takes no answer |

## How it works

- **A role, not a copy.** `vendor` is a pointer to the vendor, given
  by the rule that makes the review: `"vendor": "REF()"`. The vendor
  finds its reviews by the class and the role, `vendor = REF()`; it
  keeps no list of them and no count of its own.
- **The vendor moves by itself.** `all_agreed` and `one_declined` are
  marked `"automatic": true`. Their guards look into the reviews, and
  the engine asks them after every commit of a review that names the
  vendor: one made, answered or withdrawn. The move is a commit of its
  own, made as the person whose answer set it off, and it names that
  answer as its cause. See [Automatic transitions](../class.md#transitions).
- **All of them, not none left.** `all_agreed` compares the agreed
  reviews with `COUNT(reviewers)`. A guard that said "no review is left
  unagreed" would hold the moment the vendor is submitted, before the
  reviews are made after the commit, and would approve it at once.
- **One no ends it, for everybody.** The vendor's rule on entering
  `refused` moves the reviews still `asked` with one action: `where`
  in place of an id. Each is moved by itself, as the person whose no
  refused the vendor, which is why a reviewer may take `withdraw`. A
  review already answered is in no state `withdraw` leaves, so it is
  not found, and it keeps its answer.
- **Nobody refreshes anything.** No rule of the review touches the
  vendor, and the vendor counts nothing it keeps: `agreed` is worked
  out when it is read.

## Variations

| The rule | Write |
|---|---|
| two of three are enough | `all_agreed`'s guard: `LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = "agreed") >= 2` |
| a no does not end it; the vendor waits for every answer | `one_declined`'s guard: `LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = "asked") = 0 AND LOOKUP(VendorReview, COUNT(id), vendor = REF() AND state = "declined") > 0`, and no rule on `refused` |
| only purchasing withdraws the open reviews by hand too | keep the rule, and give `withdraw` the line `INGROUP("purchasing") OR INGROUP("reviewers")` |
| a review answered for somebody on leave | `reviewer = USER() OR reviewer = ACTINGFOR()`; see [Let somebody act for a person](acting-for-somebody.md) |

See also: [The class definition, Variables](../class.md#variables),
on a pointer as a role; [Rules and actions](../notions/rules-and-actions.md);
and the Purchase and Approval samples under
[examples/classes](../../../examples/classes/README.md), the same shape
with a number of approvals needed.
