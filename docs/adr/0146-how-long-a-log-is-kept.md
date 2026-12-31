# ADR-0146: How long a log is kept, and its monthly parts

- Status: Accepted (the owner, 2026-12-31: "yes", asked whether they accept this record and the merge of what it says). Asked for on 2026-12-30: "build the monthly parts of the logs"; built with this record. Carries out ADR-0139, item 9, and changes it in one place: the messages of the inlets are not in parts (item 8). Amends four accepted records that say no entry is ever deleted, for a log that is given a time: ADR-0067 (item 8), ADR-0071 (item 11, of the sign-ins), ADR-0134 (item 7) and ADR-0136 (item 12). Amends ADR-0103 too (the check of the refusals begins where the log was let go) and ADR-0139, item 7 (what was written down as gone may be removed)
- Date: 2026-12-30

## Context

FadoDB lets nothing go. The records that made the logs say so of the
reads (ADR-0067, item 8), the sign-ins (ADR-0071, item 11), what was
used (ADR-0134, item 7) and the refusals (ADR-0136, item 12). Every log
but one grows for as long as the database is there. The one is the list
of the messages of the inlets, which go after 30 days (ADR-0126).

ADR-0139 said how old entries should go on Postgres: a table for each
month, so that a month goes as a table does. It also said when: once a
log has a time it is kept for, and not before. No log had one.

Letting go is not a matter of room alone. An entry of a log is evidence,
and a log of refusals that begins in March says nothing of February. Is
that because nothing was refused, because somebody took it out, or
because its time was over? Whoever reads the log has to be able to tell.

## Decision

### Which log, and how long

1. **Every log is kept for good, unless whoever runs the database gives
   it a time.** The engine has no time of its own in mind. A database
   that is told nothing is the same as before, on both stores, and there
   the four records still hold: nothing deletes an entry.

2. **Four logs take a time**: `reads`, `refusals`, `sign_ins` and `usage`.
   The others say what was done to something that is still there. An
   event is a part of its document's history, and without the change of
   a user nobody can say who gave the user a right. A time for one of
   those is refused. The log `played` is kept in a sandbox alone, which
   is removed whole.

3. **The time is a number of months, from 1 to 120.** The settings of a
   server have it, and `Options.KeepLogs` for a program in Go:

   ```json
   {"logs": {"keep_months": {"reads": 24, "refusals": 24, "sign_ins": 12, "usage": 36}}}
   ```

   It is the operator's, as the other settings are (ADR-0059). No command
   changes it, so an administrator of the database can't make the log of
   what they were refused shorter.

### What goes

4. **A log goes by whole months, in UTC.** A month goes when all of it is
   older than the time. With a time of two months an entry stays for two
   months at least and for three at most.

5. **The month of the newest entry stays**, however old it is. The next
   refusal is sealed after the last one, and in a file the numbers of the
   refusals and of what was used go on from the last one too. An empty
   log would begin again at 1.

6. **What went is written down, for good.** A log of its own,
   `fado_let_go`, has a line for each letting go: which log, how many
   entries, from when to when, the number of the last one, and the seal
   it carried. `log` reads it as every other:

   ```json
   {"log": "let_go", "seq": 3, "at": "2027-03-01T00:12:40Z",
    "what": "let_go", "on": "log/refusals", "times": 1204, "outcome": "done"}
   ```

   Nobody stands under `by`: a time was over.

7. **The seals still show what somebody took out.** The first refusal
   that stays was sealed after the last that went, and that seal is in
   the line. The check begins there, and says up to which refusal the log
   was let go (`refusals_let_go`). A beginning that is gone without a line
   is a fault. Whoever holds the database can write such a line by hand;
   then `log` shows it, with its day.

### How it goes

8. **On Postgres a log that has a time is kept in monthly parts**:
   `fado_reads` is the whole, and `fado_reads_202612` has the entries that
   were saved in December 2026.
   - Every statement names the whole, as before.
   - Letting a month go removes its tables, in one transaction with the
     line of item 6. For that moment nobody may be reading the log. It
     waits for a reader for 0.3 seconds, and then leaves it for the next
     hour.
   - **A table that is there when its log is first given a time becomes
     the part of that month as it is**, with every older entry in it.
     Nothing is copied. Those entries go together, when that month does.
   - The parts of the next month are made ahead. When they are not there,
     because the program slept, the first entry makes them.
   - An entry goes under the month it is saved in. That month never goes
     back, whatever the clock does, so that a log loses its beginning and
     never its middle.
   - Of the clocks of the program and of Postgres, the one that is behind
     says what is old. When one of them runs ahead, nothing goes too
     early.
   - Each part has the guard of ADR-0139, item 7, on itself.
   - A log whose time is taken off stays in parts, and nothing goes.
   - **The messages of the inlets stay as they are.** ADR-0139 counted
     them among the logs that parts are for. They go after 30 days, which
     is the owner's word, and with monthly parts one could stay for 61.

9. **On SQLite the entries are removed**, 250 with a save. A file has one
   writer, so after each save the letting go rests nine times as long as
   the save took, and the documents have the file. The line of item 6 is
   written first. The guard lets through what is under that line and
   nothing else, and a program that stops halfway goes on from it.
   The file keeps its size, and new entries are written into the room.

10. **The database looks once an hour**, and when it is opened. The server
    writes a line to its own log when old entries could not go
    (`Options.KeepLogsFailed`).

## Not in this record

- **How long a client should keep each log.** The law of a country, a
  contract or an auditor says that, and not the engine.
- **Holding a month back** that a dispute needs. The operator takes the
  time off, and nothing goes until it is there again.
- **A copy of a month before it goes**, or sending the entries to a log
  system the client already has.
- **The time as an administrator sees it**: no command answers it.

## Consequences

- **There is no way back to an older engine on Postgres once a log is in
  parts**, short of a copy from before. An engine without this record
  opens the database and changes documents as before. But its entry has no
  month, and Postgres refuses it. With `sign_ins` in parts nobody signs
  in; with `reads`, a read past a rule is refused; with `refusals`, a
  refused command leaves no entry and nothing says so to who sent it, and
  its check names every refusal as altered. All three were tried. An
  older server refuses to start on settings that have `logs`; a program
  in Go has nothing that stops it. A database that was never given a time
  opens in the older engine as before, on both stores.
- **On SQLite an older engine goes on**, and writes every log. Its check
  names the first refusal after a letting go as altered, since it knows
  nothing of the line. The newer engine finds no fault in the same file.
- `usage` adds up what is there: a month that went is in no sum. The
  limit of a month (ADR-0138) is not touched, since the running month and
  the one before it always stay.
- There is one log more to read, `let_go`, and a face that names the logs
  needs a word for it.

## Performance

Measured on 2026-12-30, on the computer of ADR-0139. **A database whose
logs have no time sends the statements it sent.** Its opening asks
Postgres one question more: which logs are in parts.

On Postgres 19, a database with whole logs and one with 24 months of
parts, in turn, three rounds, least and most:

| | Whole | 24 months of parts |
|---|---|---|
| One entry, saved on its own | 0.72 to 0.78 ms | 0.67 to 0.73 ms |
| `log`, the newest 100 of every log | 2.6 to 3.8 ms | 4.4 to 5.1 ms |
| the same, the first time on a connection | 15 to 18 ms | 36 to 39 ms |
| `refusals` of one document | 0.7 to 0.9 ms | 1.5 to 1.8 ms |
| An opening | 66 to 115 ms | 97 to 120 ms |

- **Reading costs more with every month that is kept**, since Postgres
  asks each part. The newest 120 entries of the four logs, in SQL: 0.2 ms
  at 3 months, 0.6 at 13, 2 at 37, 4 at 85 and 8 at 121. The first time
  on a connection it was 4, 11, 34, 83 and 113 ms. That is why a time is
  at most 120 months.
- **A log of a million entries was taken into parts in 0.4 seconds**, once.
- **The parts of a new month** took 4 ms for one table.
- **A month of a million entries went in 50 ms**, 28 of them to count it,
  and the database was 213 MB where it had been 464.

On SQLite, steps of a document while old entries go:

| | Steps a second, alone | While entries go | A step in the middle |
|---|---|---|---|
| A file as the core makes it, 300,000 entries in 2 min 26 s | 13,868 | 12,134 | 54.8 µs, then 57.1 µs |
| A file made `FULL`, 40,000 entries in 30 s | 181 | 177 | 4.9 ms, then 4.7 ms |

The first form of it, 1,000 entries with a save and no rest, left 14% of
the steps and held one of them up for 0.56 seconds.

## Alternatives

- **The number of the entry decides the part, and not the month.** Every
  statement would find the newest part first, and the key would stay as
  it is. But a part would have to be closed at the end of its month,
  which stops everybody who reads or writes the log while Postgres reads
  the part through.
- **The moment of the entry decides the part.** Entries that wait for one
  save, or a clock that is put right, put an older moment after a newer
  one. The beginning of the log would then go with a piece of its middle,
  and the seals would show a fault nobody made.
- **A part for the entries that fit no other.** Postgres would read it
  through each time a part is added, and would not let the parts be
  changed while it is read. The writer makes the month it needs instead.
- **Every log in parts from the first day.** A log that is kept for good
  would gain a table a month and nothing else.
- **`DELETE` on Postgres too.** In ADR-0139 it took 197 ms where the
  removal of a part took 7, and left the table as large as it was.
- **A time in days.** On Postgres every day would be a table, and each
  read of a log would ask hundreds.
