package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// The guard of the logs (ADR-0139, item 7). The database itself refuses
// to change or to remove an entry of a log, whoever asks: a trigger on
// each table of a log answers
//
//	UPDATE events SET actor_id = 'olga'
//	Error: the log is only added to
//
// It stops a mistake, in the engine or made by hand with a database
// tool. It does not stop somebody who holds the database and takes the
// trigger away first; what they changed, the seal shows (ADR-0103).

// guardSays is what the database answers.
const guardSays = "the log is only added to"

// guardPrefix begins the name of every trigger of the guard.
const guardPrefix = "fado_log_"

// guardedLog is a table of a log and what of it stays as it was written.
type guardedLog struct {
	table string
	// columns are the ones that are never written again; none names them
	// all. The engine writes the others again itself.
	columns []string
	// letsGo says that the engine removes old entries.
	letsGo bool
	// kept is the log that can be given a time, and seq the column with the
	// number of its entries: what the log of what was let go says is gone
	// may be removed on SQLite, and nothing after it (ADR-0146).
	kept, seq string
}

// guardedLogs are the tables of the thirteen logs, each with what the
// engine itself does there again. A new log is a line here
// (TestEveryLogIsGuarded).
var guardedLogs = []guardedLog{
	// The seal of an event is written again (ADR-0103, item 8). A column
	// added to the events is added here too.
	{table: "events", columns: []string{"event_id", "class", "doc_id", "kind", "name", "from_state", "to_state", "actor_id", "actor_kind", "actor_for",
		"before_version", "after_version", "cause_event_id", "command_key", "command_hash", "business_date", "ts", "origin", "override", "reason", "seen_version", "code", "message"}},
	{table: "event_docs"},
	{table: "fado_table_changes"},
	// The line of a version is written again when the version is, with who
	// did it and when (recordSQL).
	{table: "definitions", columns: []string{"what", "name", "version"}},
	{table: "fado_user_changes"},
	{table: "fado_group_changes"},
	{table: "fado_connection_changes"},
	{table: "fado_reads", kept: LogReads, seq: "seq"},
	{table: "fado_refusals", kept: LogRefusals, seq: "seq"},
	{table: "fado_played"},
	{table: "fado_played_events"},
	{table: "fado_sign_ins", kept: LogSignIns, seq: "seq"},
	{table: "fado_sign_in_tries", kept: LogSignIns, seq: "seq"},
	{table: "fado_usage", kept: LogUsage, seq: "seq"},
	{table: "fado_usage_counts", kept: LogUsage, seq: "reply"},
	{table: "fado_let_go"},
	// The messages of the inlets are let go after their days (ADR-0126).
	{table: "fado_inlet_messages", letsGo: true},
}

// guard is a trigger of the guard: its name, and the statement that
// makes it.
type guard struct{ name, ddl string }

// sqliteGuards are the triggers on SQLite, where a trigger answers one
// thing: a change, or a removal. The number of a row is a column by
// three names there, and the order of the log is kept in it. A trigger
// that names columns costs a write of another column nothing.
func sqliteGuards() []guard {
	var out []guard
	add := func(l guardedLog, what, when string, only ...string) {
		name := guardPrefix + strings.TrimPrefix(l.table, "fado_") + "_" + what
		out = append(out, guard{name, "CREATE TRIGGER " + name + " BEFORE " + when + " ON " + l.table + strings.Join(only, "") + " BEGIN SELECT RAISE(ABORT, '" + guardSays + "'); END"})
	}
	for _, l := range guardedLogs {
		when := "UPDATE"
		if len(l.columns) > 0 {
			when += " OF " + strings.Join(l.columns, ", ") + ", rowid, _rowid_, oid"
		}
		add(l, "changed", when)
		switch {
		case l.letsGo:
		case l.kept != "":
			add(l, "removed", "DELETE", " WHEN OLD."+l.seq+" > coalesce((SELECT max(last_seq) FROM fado_let_go WHERE log = '"+l.kept+"'), 0)")
		default:
			add(l, "removed", "DELETE")
		}
	}
	return out
}

// postgresGuards are the triggers on Postgres, one for each table: they
// answer a change, a removal, and TRUNCATE, which empties a table. Each
// is asked once for a statement and not for each row, so a statement
// that finds no entry is refused too, and the seal that is written again
// is not read once more for the trigger's sake.
func postgresGuards() []guard {
	var out []guard
	for _, l := range guardedLogs {
		when := "UPDATE"
		if len(l.columns) > 0 {
			when += " OF " + strings.Join(l.columns, ", ")
			if rowidTables[l.table] {
				when += ", rowid"
			}
		}
		if !l.letsGo {
			when += " OR DELETE"
		}
		name := guardPrefix + strings.TrimPrefix(l.table, "fado_")
		out = append(out, guard{name, "CREATE OR REPLACE TRIGGER " + name + " BEFORE " + when + " OR TRUNCATE ON " + l.table + " FOR EACH STATEMENT EXECUTE FUNCTION fado_log_guard()"})
	}
	return out
}

// postgresGuardDDL makes the guard on Postgres: the function every
// trigger of it calls, and the triggers. It is made with the engine's
// own tables, when they are (store.init).
func postgresGuardDDL() []string {
	out := []string{"CREATE OR REPLACE FUNCTION fado_log_guard() RETURNS trigger LANGUAGE plpgsql AS $fado$ BEGIN RAISE EXCEPTION '" + guardSays + "' USING ERRCODE = 'restrict_violation', TABLE = TG_TABLE_NAME; END $fado$"}
	for _, g := range postgresGuards() {
		out = append(out, g.ddl)
	}
	return out
}

// guardedSQL counts the triggers of the guard a Postgres schema holds,
// without the ones that are switched off, and without those of the
// monthly parts of a log, which openParts looks after.
const guardedSQL = `SELECT count(*) FROM pg_trigger g JOIN pg_class c ON c.oid = g.tgrelid JOIN pg_namespace n ON n.oid = c.relnamespace` +
	` WHERE n.nspname = current_schema() AND NOT c.relispartition AND NOT g.tgisinternal AND g.tgenabled <> 'D' AND starts_with(g.tgname::text, '` + guardPrefix + `')`

// guardLogs makes the guard of a database on SQLite, with the
// transaction that opens it. It asks once which triggers are there and
// makes what is missing, or is not as this engine makes it: in a new
// database all of them, in one an engine opened before none.
func guardLogs(ctx context.Context, w *sql.Conn) error {
	rows, err := w.QueryContext(ctx, "SELECT name, sql FROM sqlite_master WHERE type = 'trigger' AND substr(name, 1, ?) = ?", len(guardPrefix), guardPrefix)
	if err != nil {
		return storageErr("read the guard of the logs", err)
	}
	have := map[string]string{}
	for rows.Next() {
		var name, text string
		if err := rows.Scan(&name, &text); err != nil {
			rows.Close()
			return storageErr("read the guard of the logs", err)
		}
		have[name] = text
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return storageErr("read the guard of the logs", err)
	}
	for _, g := range sqliteGuards() {
		is, there := have[g.name]
		if is == g.ddl {
			continue
		}
		if there {
			if _, err := w.ExecContext(ctx, "DROP TRIGGER "+g.name); err != nil {
				return storageErr("make the guard of the logs", err)
			}
		}
		if _, err := w.ExecContext(ctx, g.ddl); err != nil {
			return storageErr("make the guard of the logs", err)
		}
	}
	return nil
}
