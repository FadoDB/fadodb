package store

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// The monthly parts of a log on Postgres (ADR-0139, item 9; ADR-0146).
//
// A log that was given a time is a table in parts there: fado_reads is
// the whole, and fado_reads_202612 holds the entries that were saved in
// December 2026. Every statement of the store names the whole, as before.
// Letting a month go is then the removal of a table, which takes as long
// for ten million entries as for ten, and gives the disk back at once.
//
// A table that is there when its log is first given a time becomes the
// part of that month as it is, with every older entry in it.
//
// The month is a column of the table, and no statement fills it: its
// default is a setting of the transaction, which goes with the lock the
// log is written under (logTurn). An entry that was written without the
// lock is refused, since the setting is not there.

// monthSetting is the setting of the transaction with the month its
// entries are kept under.
const monthSetting = "fado.month"

// logPartName is the name of the part of a table for a month.
func logPartName(table string, month int) string { return table + "_" + strconv.Itoa(month) }

// logTurn spells what a transaction says with the lock of the log's
// writer when a log is in parts: the month its entries are kept under.
func (s *Store) logTurn(month int) string {
	if len(s.log.parted) == 0 {
		return ""
	}
	return "; SET LOCAL " + monthSetting + " = '" + strconv.Itoa(month) + "'"
}

// logMonth is the month an entry saved now is kept under. It never goes
// back, whatever the clock does, so that the entries of a later month are
// all written after those of an earlier one.
func (s *Store) logMonth() int {
	return max(monthOf(s.now()), int(s.log.month.Load()))
}

// needParts makes the parts of a month in the transaction that writes
// into them, when they are not there yet. They are made ahead, so this
// finds something to do only after a program slept through a month.
func (s *Store) needParts(ctx context.Context, on execer, month int) error {
	if len(s.log.parted) == 0 || month <= int(s.log.made.Load()) {
		return nil
	}
	return s.makeParts(ctx, on, month)
}

// hasParts notes the month of a save that is done: its parts are there,
// and no later entry goes under an earlier month.
func (s *Store) hasParts(month int) {
	if len(s.log.parted) == 0 {
		return
	}
	s.log.month.Store(int64(max(month, int(s.log.month.Load()))))
	s.log.made.Store(int64(max(month, int(s.log.made.Load()))))
}

// makeParts makes the parts of a month that are not there, for a caller
// that holds the lock of the log's writer. A part is made as a table and
// then joined to the whole, which holds up nobody who reads or writes.
func (s *Store) makeParts(ctx context.Context, on execer, month int) error {
	for _, table := range s.log.parted {
		part := logPartName(table, month)
		for _, stmt := range []string{
			"DO $fado$ BEGIN IF to_regclass('" + part + "') IS NULL THEN CREATE TABLE " + part + " (LIKE " + table + " INCLUDING DEFAULTS); " +
				"ALTER TABLE " + table + " ATTACH PARTITION " + part + " FOR VALUES IN (" + strconv.Itoa(month) + "); END IF; END $fado$",
			partGuard(table, part),
		} {
			if _, err := on.ExecContext(ctx, stmt); err != nil {
				return storageErr("make the part of the log for "+strconv.Itoa(month), err)
			}
		}
	}
	return nil
}

// makeNextParts makes the parts of this month and of the next one, ahead
// of the first entry that needs them.
func (s *Store) makeNextParts(ctx context.Context) error {
	if len(s.log.parted) == 0 {
		return nil
	}
	next := monthPlus(s.logMonth(), 1)
	if next <= int(s.log.made.Load()) {
		return nil
	}
	if err := s.saveLog(ctx, 1, func(ctx context.Context, w *logTo) error {
		return s.makeParts(ctx, w.conn, next)
	}); err != nil {
		return logErr("make the parts of the logs", err)
	}
	// That save made the parts of its own month too (beginLog).
	s.log.made.Store(int64(next))
	return nil
}

// partGuard is the guard of a part. The guard of the whole answers a
// statement that names the whole; one that names the part would empty it.
func partGuard(table, part string) string {
	return "CREATE OR REPLACE TRIGGER " + guardPrefix + strings.TrimPrefix(table, "fado_") + " BEFORE UPDATE OR DELETE OR TRUNCATE ON " + part + " FOR EACH STATEMENT EXECUTE FUNCTION fado_log_guard()"
}

// logPart is a part of a log as the database has it.
type logPart struct {
	table   string
	month   int
	guarded bool
}

// partsSQL lists the parts of the logs, the oldest first.
const partsSQL = `SELECT p.relname::text, CAST(right(c.relname::text, 6) AS BIGINT), EXISTS (SELECT 1 FROM pg_trigger g WHERE g.tgrelid = c.oid AND NOT g.tgisinternal AND g.tgenabled <> 'D' AND starts_with(g.tgname::text, '` + guardPrefix + `'))` +
	` FROM pg_inherits i JOIN pg_class p ON p.oid = i.inhparent JOIN pg_class c ON c.oid = i.inhrelid JOIN pg_namespace n ON n.oid = p.relnamespace` +
	` WHERE n.nspname = current_schema() AND p.relkind = 'p' ORDER BY 1, 2`

// logParts reads which logs are in parts, and which parts there are.
func (s *Store) logParts(ctx context.Context, q interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}) ([]logPart, error) {
	rows, err := q.QueryContext(ctx, partsSQL)
	if err != nil {
		return nil, storageErr("read the parts of the logs", err)
	}
	defer rows.Close()
	var out []logPart
	for rows.Next() {
		var p logPart
		if err := rows.Scan(&p.table, &p.month, &p.guarded); err != nil {
			return nil, storageErr("read the parts of the logs", err)
		}
		out = append(out, p)
	}
	return out, storageErr("read the parts of the logs", rows.Err())
}

// openParts readies the logs in parts when a database on Postgres is
// opened: it puts the tables of a log that was given a time into parts,
// makes the parts of this month, and makes the guard of a part that
// somebody took off.
func (s *Store) openParts(ctx context.Context) error {
	if !s.be.postgres {
		return nil
	}
	parts, err := s.logParts(ctx, s.writer)
	if err != nil {
		return err
	}
	in := map[string]bool{}
	for _, p := range parts {
		in[p.table] = true
	}
	var into []string
	for i := range keptLogs {
		l := &keptLogs[i]
		for _, table := range l.tables() {
			if in[table] || s.keep.months[l.name] > 0 {
				s.log.parted = append(s.log.parted, table)
			}
			if !in[table] && s.keep.months[l.name] > 0 {
				into = append(into, table)
			}
		}
	}
	if len(s.log.parted) == 0 {
		return nil
	}
	var last int64
	if in["fado_refusals"] {
		if err := s.writer.QueryRowContext(ctx, "SELECT coalesce((SELECT month FROM fado_refusals ORDER BY seq DESC LIMIT 1), 0)").Scan(&last); err != nil {
			return storageErr("read the parts of the logs", err)
		}
	}
	s.log.month.Store(last)
	month := s.logMonth()
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return storageErr("begin", err)
	}
	err = func() error {
		if _, err := s.writer.ExecContext(ctx, s.be.lockLog()+s.logTurn(month)); err != nil {
			return storageErr("put the logs into parts", err)
		}
		for _, table := range into {
			if err := s.intoParts(ctx, table, month); err != nil {
				return err
			}
		}
		for _, p := range parts {
			if p.guarded {
				continue
			}
			if _, err := s.writer.ExecContext(ctx, partGuard(p.table, logPartName(p.table, p.month))); err != nil {
				return storageErr("make the guard of the logs", err)
			}
		}
		if err := s.makeParts(ctx, s.writer, month); err != nil {
			return err
		}
		return storageErr("put the logs into parts", s.endQuietly(ctx))
	}()
	if err != nil {
		_ = s.rollbackWriter()
		return err
	}
	s.hasParts(month)
	return nil
}

// intoParts makes the table of a log the part of a month, with every
// entry it holds, and in its place a whole of the same name. Nothing is
// copied: Postgres reads the table once, to make the key that names the
// month too and to see that every entry is under it.
func (s *Store) intoParts(ctx context.Context, table string, month int) error {
	part, m := logPartName(table, month), strconv.Itoa(month)
	key, counted := "seq", true
	if table == "fado_usage_counts" {
		key, counted = "reply, name", false
	}
	var next int64
	if counted {
		if err := s.writer.QueryRowContext(ctx, "SELECT coalesce(max(seq), 0) + 1 FROM "+table).Scan(&next); err != nil {
			return storageErr("read the log "+table, err)
		}
	}
	var pkey string
	if err := s.writer.QueryRowContext(ctx, "SELECT conname::text FROM pg_constraint WHERE conrelid = to_regclass(?) AND contype = 'p'", table).Scan(&pkey); err != nil {
		return storageErr("read the log "+table, err)
	}
	stmts := []string{"ALTER TABLE " + table + " RENAME TO " + part}
	var indexes []string
	const create = "CREATE INDEX IF NOT EXISTS "
	for _, ddl := range engineTables() {
		if name, on, is := strings.Cut(strings.TrimPrefix(ddl, create), " ON "); is && strings.HasPrefix(ddl, create) && strings.HasPrefix(on, table+" ") {
			stmts = append(stmts, "ALTER INDEX "+name+" RENAME TO "+name+"_"+m)
			indexes = append(indexes, s.be.ddl(ddl))
		}
	}
	if counted {
		stmts = append(stmts, "ALTER TABLE "+part+" ALTER COLUMN seq DROP IDENTITY IF EXISTS")
	}
	stmts = append(stmts,
		"ALTER TABLE "+part+" DROP CONSTRAINT "+quote(pkey),
		"ALTER TABLE "+part+" ADD COLUMN month INTEGER NOT NULL DEFAULT "+m,
		"ALTER TABLE "+part+" ALTER COLUMN month SET DEFAULT CAST(current_setting('"+monthSetting+"') AS INTEGER)",
		"ALTER TABLE "+part+" ADD CONSTRAINT "+part+"_pkey PRIMARY KEY ("+key+", month)",
		"CREATE TABLE "+table+" (LIKE "+part+" INCLUDING DEFAULTS, PRIMARY KEY ("+key+", month)) PARTITION BY LIST (month)")
	if counted {
		stmts = append(stmts, "ALTER TABLE "+table+" ALTER COLUMN seq ADD GENERATED BY DEFAULT AS IDENTITY (START WITH "+strconv.FormatInt(next, 10)+")")
	}
	stmts = append(stmts, indexes...)
	stmts = append(stmts, "ALTER TABLE "+table+" ATTACH PARTITION "+part+" FOR VALUES IN ("+m+")")
	for i, l := range guardedLogs {
		if l.table == table {
			stmts = append(stmts, postgresGuards()[i].ddl)
		}
	}
	for _, stmt := range stmts {
		if _, err := s.writer.ExecContext(ctx, stmt); err != nil {
			return storageErr("put the log "+table+" into parts", err)
		}
	}
	return nil
}

// letPartsGo lets the parts of the months before one go, on Postgres,
// with the line that says so, in one transaction. The month of the newest
// entry stays, whatever its age, so that the seals of a log go on from it.
func (s *Store) letPartsGo(ctx context.Context, l *keptLog, before int) error {
	what := "let old entries of the log " + l.name + " go"
	var newest int
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce((SELECT month FROM "+l.table+" ORDER BY seq DESC LIMIT 1), 0)").Scan(&newest); err != nil {
		return storageErr(what, err)
	}
	if newest > 0 {
		before = min(before, newest)
	}
	parts, err := s.logParts(ctx, s.db)
	if err != nil {
		return err
	}
	var names []string
	for _, p := range parts {
		if p.month < before && slices.Contains(l.tables(), p.table) {
			names = append(names, logPartName(p.table, p.month))
		}
	}
	if len(names) == 0 {
		return nil
	}
	old := " WHERE month < " + strconv.Itoa(before)
	var g goes
	if err := s.db.QueryRowContext(ctx, "SELECT count(*), coalesce(min(at), 0), coalesce(max(at), 0), coalesce(max(seq), 0) FROM "+l.table+old).Scan(&g.entries, &g.first, &g.last, &g.lastSeq); err != nil {
		return storageErr(what, err)
	}
	if l.sealed && g.entries > 0 {
		if err := s.db.QueryRowContext(ctx, "SELECT seal FROM "+l.table+old+" ORDER BY seq DESC LIMIT 1").Scan(&g.seal); err != nil {
			return storageErr(what, err)
		}
	}
	// Two programs whose clocks differ may have written the last entries
	// of one month among the first of the next. Such a month waits for the
	// next one: a log loses its beginning and never its middle.
	var stays int64
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce(min(seq), 0) FROM "+l.table+" WHERE month >= "+strconv.Itoa(before)).Scan(&stays); err != nil {
		return storageErr(what, err)
	}
	if stays > 0 && g.lastSeq >= stays {
		return nil
	}
	return logErr(what, s.saveLog(ctx, logAtOnce, func(ctx context.Context, w *logTo) error {
		if g.entries > 0 {
			if err := s.noteLetGo(ctx, w, l, g); err != nil {
				return err
			}
		}
		for _, stmt := range []string{
			fmt.Sprintf("SET LOCAL lock_timeout = %d", letGoWait.Milliseconds()),
			"LOCK TABLE " + strings.Join(l.tables(), ", ") + " IN ACCESS EXCLUSIVE MODE",
			"DROP TABLE " + strings.Join(names, ", "),
		} {
			if _, err := w.conn.ExecContext(ctx, stmt); err != nil {
				return storageErr(what, err)
			}
		}
		return nil
	}))
}
