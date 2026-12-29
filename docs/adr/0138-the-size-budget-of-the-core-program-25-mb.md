# ADR-0138: The size budget of the core program: 25 MB

- Status: Accepted (the owner, 2026-12-29); amends ADR-0072 (the core program may be 25 MB, where it was 20), and with it ADR-0002, ADR-0012 and ADR-0017
- Date: 2026-12-29

## Context

ADR-0072 gave the core program, `fadodb-core`, a budget of 20 MB on
2026-11-18, when it was 15,331,490 bytes and six phases were ahead.
`scripts/sizegate.sh` holds every pull request to it.

On 2026-12-29 `main` is at 20,754,594 bytes and has 216,926 left. The
first step of the sandboxes a server makes itself (ADR-0137) adds
380,928, and with it the program is 21,135,522 bytes, 164,002 over the
budget. About two fifths of the added code is the standard
library's, for the reverse proxy and for starting a program. Four steps
of ADR-0137 and the rest of Phase 11 are still to come.

## Decision

1. **The core program may be 25 MB**, 25 × 1,048,576 bytes, built as
   `scripts/sizegate.sh` builds it. The gate holds every pull request to
   it, as it held them to 20.
2. **Nothing else of ADR-0072 changes**: what the gate measures, that
   the program with DuckDB has no budget, and that no package which
   calls methods by their names enters the core.

## The owner's ruling

Of 2026-12-29, asked whether the core program may be 25 MB in place of
20: "yes, 25 MB".

## The way not taken

To stay at 20 MB and make room. The largest part that could shrink with
no change to what the program does is the guide for agents, 303 kB of
text inside it, which packs to about 109 kB. This step would then fit
with some 30 kB to spare, and the next one would not. It would also put
a packed file into the repository, to be made again at each change of
the guide.

## Consequences

- About 5 MB of room. A pull request still says what it adds when it
  adds much.
- The small image for containers grows with the program. Its chapter
  says about 20 MB, and a test holds the image to that, so the chapter
  is changed when the image outgrows it.

## Performance

The budget itself, measured by the gate on every pull request.
