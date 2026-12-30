package store

import (
	"context"
	"database/sql"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
)

// How long a log is kept (ADR-0146). Whoever runs the database may give
// four of the logs a time in months: what was read past a rule, what was
// refused, the sign-ins, and what requests used. A log without a time is
// kept for good, and so is every log of a change, which is a part of the
// document's own history.
//
// Entries go by whole months, once every entry of the month is older
// than the time. On Postgres such a log is kept in monthly parts, and a
// part is let go whole (logparts.go). On SQLite the entries are removed a
// few at a time, so that no commit waits long for the file. On both a
// line is left in a log of its own, fado_let_go: what went, how much of
// it, and up to where.

// MaxKeepMonths is the longest time a log can be given: on Postgres every
// month is a table, and each read of the log asks all of them.
const MaxKeepMonths = 120

const (
	// keepEvery is how often the store looks for months to let go.
	keepEvery = time.Hour
	// letGoAtOnce is how many entries one save removes on SQLite.
	letGoAtOnce = 250
	// letGoRests is how many times as long as a save took the next one
	// waits there. A file has one writer, and the documents have it in the
	// meantime: nobody waits for old entries to go.
	letGoRests = 9
	// letGoWait is how long letting a month go waits on Postgres for those
	// who read the log. Whoever comes meanwhile waits behind it, so it
	// waits briefly and tries again an hour later.
	letGoWait = 300 * time.Millisecond
)

// letGoDDL makes the log of what was let go. last_seq is the number of
// the last entry that went, and seal the seal it carried, which the first
// entry that stays was sealed after.
var letGoDDL = []string{
	`CREATE TABLE IF NOT EXISTS fado_let_go (seq INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, log TEXT NOT NULL, entries INTEGER NOT NULL, first_at INTEGER NOT NULL, last_at INTEGER NOT NULL, last_seq INTEGER NOT NULL, seal BLOB)`,
}

// keptLog is a log that can be given a time.
type keptLog struct {
	name, table string
	// more is the table that keeps a part of an entry, and moreSeq its
	// column with the number of the entry; "" for a log without one.
	more, moreSeq string
	// sealed says that each entry carries a seal, after the one before.
	sealed bool
}

// keptLogs are the logs that can be given a time, in the order of their
// names. Their entries belong to no change, but for a sign-in that was let
// through and a read inside a commit: no document needs either to be read.
var keptLogs = []keptLog{
	{name: LogReads, table: "fado_reads"},
	{name: LogRefusals, table: "fado_refusals", sealed: true},
	{name: LogSignIns, table: "fado_sign_ins", more: "fado_sign_in_tries", moreSeq: "seq"},
	{name: LogUsage, table: "fado_usage", more: "fado_usage_counts", moreSeq: "reply"},
}

// tables are the tables of the log, the one of its entries first.
func (l *keptLog) tables() []string {
	if l.more == "" {
		return []string{l.table}
	}
	return []string{l.table, l.more}
}

// KeptLogs are the names of the logs that can be given a time.
func KeptLogs() []string {
	names := make([]string, len(keptLogs))
	for i, l := range keptLogs {
		names[i] = l.name
	}
	return names
}

// CheckKeepLogs refuses a time for a log that takes none, and a time that
// is no number of months a log can be kept.
func CheckKeepLogs(months map[string]int) error {
	for _, name := range slices.Sorted(maps.Keys(months)) {
		if !slices.Contains(KeptLogs(), name) {
			why := "there is no log " + strconv.Quote(name)
			if slices.Contains(Logs(), name) {
				why = "the log " + name + " is given no time"
			}
			return hintf(CodeNotInValues, "", why, "a time is for the logs "+strings.Join(KeptLogs(), ", ")+"; every other log is kept for good, but for inlet_messages, which has its days")
		}
		if n := months[name]; n < 1 || n > MaxKeepMonths {
			return hintf(CodeOutOfRange, "", "the log "+name+" is kept from 1 to "+strconv.Itoa(MaxKeepMonths)+" months, and not "+strconv.Itoa(n), "leave the log out to keep it for good")
		}
	}
	return nil
}

// monthOf is the month of a moment, in UTC, as the number 202612.
func monthOf(t time.Time) int {
	t = t.UTC()
	return t.Year()*100 + int(t.Month())
}

// monthPlus is the month n months after one, or before it.
func monthPlus(month, n int) int {
	m := month/100*12 + month%100 - 1 + n
	return m/12*100 + m%12 + 1
}

// monthStart is the first moment of a month, in seconds since 1970.
func monthStart(month int) int64 {
	return time.Date(month/100, time.Month(month%100), 1, 0, 0, 0, 0, time.UTC).Unix()
}

// logKeep is the store's part of the time its logs are kept.
type logKeep struct {
	months map[string]int
	// failed is told why old entries stay.
	failed     func(error)
	stop, done chan struct{}
	stopping   context.CancelFunc
}

// startLogKeep lets go what is older than its time, now and every hour,
// and on Postgres makes the parts of the month that comes. A database no
// log of which has a time or is in parts has nothing to do here.
func (s *Store) startLogKeep() {
	k := &s.keep
	k.stop, k.done = make(chan struct{}), make(chan struct{})
	if len(k.months) == 0 && len(s.log.parted) == 0 {
		close(k.done)
		return
	}
	var ctx context.Context
	ctx, k.stopping = context.WithCancel(context.Background())
	go func() {
		defer close(k.done)
		tick := time.NewTicker(keepEvery)
		defer tick.Stop()
		for {
			// What fails now is tried again an hour later: the entries stay
			// until then, and are in every answer.
			if err := s.keepLogs(ctx); err != nil && k.failed != nil && ctx.Err() == nil {
				k.failed(err)
			}
			select {
			case <-k.stop:
				return
			case <-tick.C:
			}
		}
	}()
}

// stopLogKeep ends it; Close calls it while the database is still open.
func (s *Store) stopLogKeep() {
	k := &s.keep
	if k.done == nil {
		return
	}
	select {
	case <-k.stop:
	default:
		close(k.stop)
	}
	if k.stopping != nil {
		k.stopping()
	}
	<-k.done
}

// keepLogs does the work of an hour. A log that can't be let go holds
// back none of the others.
func (s *Store) keepLogs(ctx context.Context) error {
	if err := s.makeNextParts(ctx); err != nil {
		return err
	}
	now := s.now()
	if s.be.postgres {
		// By whichever clock is behind: a wrong one is to let nothing go
		// too early.
		var theirs float64
		if err := s.db.QueryRowContext(ctx, "SELECT CAST(extract(epoch FROM now()) AS DOUBLE PRECISION)").Scan(&theirs); err != nil {
			return storageErr("ask for the time", err)
		}
		if t := time.Unix(int64(theirs), 0); t.Before(now) && testPath == nil {
			now = t
		}
	}
	var failed []error
	for i := range keptLogs {
		l := &keptLogs[i]
		months := s.keep.months[l.name]
		if months == 0 {
			continue
		}
		// Of a month that goes, the last entry is as old as the time.
		before := monthPlus(monthOf(now), -months)
		if s.be.postgres {
			failed = append(failed, s.letPartsGo(ctx, l, before))
		} else {
			failed = append(failed, s.letEntriesGo(ctx, l, before))
		}
	}
	return errors.Join(failed...)
}

// goes is what a letting go takes: how many entries, from when to when,
// and up to which one, with its seal.
type goes struct {
	entries, first, last, lastSeq int64
	seal                          []byte
}

// insertLetGo writes the line of a letting go.
const insertLetGo = "INSERT INTO fado_let_go (at, log, entries, first_at, last_at, last_seq, seal) VALUES (?, ?, ?, ?, ?, ?, ?)"

func (s *Store) noteLetGo(ctx context.Context, w *logTo, l *keptLog, g goes) error {
	var seal any
	if l.sealed {
		seal = g.seal
	}
	if _, err := w.ExecContext(ctx, insertLetGo, s.now().Unix(), l.name, g.entries, g.first, g.last, g.lastSeq, seal); err != nil {
		return storageErr("write what is let go of the log "+l.name, err)
	}
	return nil
}

// letGoUpTo is the number of the last entry of a log that was let go, and
// the seal it carried; 0 when none ever was.
func letGoUpTo(ctx context.Context, q interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}, log string) (seq int64, seal []byte, err error) {
	err = q.QueryRowContext(ctx, "SELECT last_seq, seal FROM fado_let_go WHERE log = ? ORDER BY last_seq DESC LIMIT 1", log).Scan(&seq, &seal)
	if err != nil && err != sql.ErrNoRows {
		return 0, nil, storageErr("read what was let go", err)
	}
	return seq, seal, nil
}

// letEntriesGo lets the entries of the months before one go, on SQLite.
// The line is written first: the guard of the log lets through what is
// said there to have gone and nothing else (logguard.go), and when the
// program stops halfway the next look goes on from there.
func (s *Store) letEntriesGo(ctx context.Context, l *keptLog, before int) error {
	upTo, _, err := letGoUpTo(ctx, s.db, l.name)
	if err != nil {
		return err
	}
	if err := s.removeEntries(ctx, l, upTo); err != nil {
		return err
	}
	g, err := s.oldEntries(ctx, l, before)
	if err != nil || g.entries == 0 {
		return err
	}
	if err := s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error { return s.noteLetGo(ctx, w, l, g) }); err != nil {
		return logErr("write what is let go of the log "+l.name, err)
	}
	return s.removeEntries(ctx, l, g.lastSeq)
}

// oldEntries finds what of a log on SQLite is of the months before one:
// all its entries up to the first that is not. The month of the newest
// entry stays, whatever its age, so that the numbers and the seals of a
// log go on from it.
func (s *Store) oldEntries(ctx context.Context, l *keptLog, before int) (g goes, err error) {
	what := "read the old entries of the log " + l.name
	var newest int64
	switch err := s.db.QueryRowContext(ctx, "SELECT at FROM "+l.table+" ORDER BY seq DESC LIMIT 1").Scan(&newest); {
	case err == sql.ErrNoRows:
		return g, nil
	case err != nil:
		return g, storageErr(what, err)
	}
	from := min(monthStart(before), monthStart(monthOf(time.Unix(newest, 0))))
	// The first that stays: it is found by going past those that go, and
	// when none goes it is the first of all.
	var stays int64
	if err := s.db.QueryRowContext(ctx, "SELECT seq FROM "+l.table+" WHERE at >= ? ORDER BY seq LIMIT 1", from).Scan(&stays); err != nil {
		return g, storageErr(what, err)
	}
	seal := "NULL"
	if l.sealed {
		seal = "seal"
	}
	switch err := s.db.QueryRowContext(ctx, "SELECT seq, "+seal+" FROM "+l.table+" WHERE seq < ? ORDER BY seq DESC LIMIT 1", stays).Scan(&g.lastSeq, &g.seal); {
	case err == sql.ErrNoRows:
		return g, nil
	case err != nil:
		return g, storageErr(what, err)
	}
	if err := s.db.QueryRowContext(ctx, "SELECT count(*), min(at), max(at) FROM "+l.table+" WHERE seq <= ?", g.lastSeq).Scan(&g.entries, &g.first, &g.last); err != nil {
		return g, storageErr(what, err)
	}
	return g, nil
}

// removeEntries removes the entries of a log on SQLite up to one, a few
// with each save. The file keeps its size, and what comes next is written
// into the room they leave.
func (s *Store) removeEntries(ctx context.Context, l *keptLog, upTo int64) error {
	for {
		var first sql.NullInt64
		if err := s.db.QueryRowContext(ctx, "SELECT min(seq) FROM "+l.table).Scan(&first); err != nil {
			return storageErr("read the log "+l.name, err)
		}
		if !first.Valid || first.Int64 > upTo {
			return nil
		}
		to := min(upTo, first.Int64+letGoAtOnce-1)
		began := time.Now()
		if err := s.saveLog(ctx, logAtOnce, func(ctx context.Context, w *logTo) error {
			if l.more != "" {
				if _, err := w.ExecContext(ctx, "DELETE FROM "+l.more+" WHERE "+l.moreSeq+" <= ?", to); err != nil {
					return storageErr("let old entries of the log "+l.name+" go", err)
				}
			}
			if _, err := w.ExecContext(ctx, "DELETE FROM "+l.table+" WHERE seq <= ?", to); err != nil {
				return storageErr("let old entries of the log "+l.name+" go", err)
			}
			return nil
		}); err != nil {
			return logErr("let old entries of the log "+l.name+" go", err)
		}
		if to == upTo {
			return nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(letGoRests * time.Since(began)):
		}
	}
}
