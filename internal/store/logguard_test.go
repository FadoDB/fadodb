package store

import (
	"context"
	"database/sql"
	"slices"
	"strings"
	"testing"
)

// takeGuardOff takes the guard of the logs away, as somebody who holds
// the database and means to change its log would (ADR-0139, item 7). The
// next opening puts it back.
func takeGuardOff(t testing.TB, db interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}) {
	t.Helper()
	var drops []string
	if testPath == nil {
		for _, g := range sqliteGuards() {
			drops = append(drops, "DROP TRIGGER "+g.name)
		}
	} else {
		for i, g := range postgresGuards() {
			drops = append(drops, "DROP TRIGGER "+g.name+" ON "+guardedLogs[i].table)
		}
	}
	for _, stmt := range drops {
		if _, err := db.ExecContext(context.Background(), stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
}

// notLogs are the engine's own tables that hold what is so now, and no
// log of what was.
var notLogs = strings.Fields(`action_versions actions apps blobs class_versions classes fado_clients fado_codes fado_comment_marks fado_comments fado_grants
	fado_groups fado_images fado_imported fado_invitations fado_keys fado_objects fado_passes fado_passkeys fado_password_links fado_passwords
	fado_phones fado_push_key fado_sandbox_members fado_sandbox_things fado_sandboxes fado_second_steps fado_session_passkeys fado_sessions fado_signons fado_told fado_user_emails fado_user_outside fado_user_reach fado_users
	fado_log_writer fado_writer inlet_versions inlets metadata outbox schema_version schemas sqlite_sequence tables_registry words words_versions`)

// logEntries puts an entry into every table of a log, whatever it says.
func logEntries(t *testing.T, db *sql.DB) {
	t.Helper()
	for _, l := range guardedLogs {
		var cols, vals []string
		for _, c := range columnTypes(t, db, l.table) {
			name, typ, _ := strings.Cut(c, " ")
			cols = append(cols, name)
			switch strings.ToLower(typ) {
			case "text":
				vals = append(vals, "'x'")
			case "blob":
				vals = append(vals, "x'01'")
			case "bytea":
				vals = append(vals, "'x'::bytea")
			default:
				vals = append(vals, "1")
			}
		}
		if _, err := db.Exec("INSERT INTO " + l.table + " (" + strings.Join(cols, ", ") + ") VALUES (" + strings.Join(vals, ", ") + ")"); err != nil {
			t.Fatalf("an entry into %s: %v", l.table, err)
		}
	}
}

// saysGuard says whether the guard refused a statement.
func saysGuard(err error) bool { return err != nil && strings.Contains(err.Error(), guardSays) }

// Every table of the engine is a log the guard looks after or is named
// above as none, so whoever adds a table says which it is; and of the
// events and the definitions every column stays but the ones the engine
// writes again.
func TestEveryLogIsGuarded(t *testing.T) {
	_, path := openStore(t, Options{})
	db := behind(t, path)
	defer db.Close()
	text := "SELECT name FROM sqlite_master WHERE type = 'table'"
	if testPath != nil {
		text = "SELECT table_name::text FROM information_schema.tables WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'"
	}
	rows, err := db.Query(text)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	guarded := map[string]guardedLog{}
	for _, l := range guardedLogs {
		guarded[l.table] = l
	}
	seen := 0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if _, is := guarded[name]; is {
			seen++
		} else if !slices.Contains(notLogs, name) && !strings.HasPrefix(name, "doc_") && !strings.HasPrefix(name, "tbl_") {
			t.Errorf("%s is a table nobody has said about whether it is a log: name it in guardedLogs, or in this test", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if seen != len(guardedLogs) {
		t.Errorf("the guard looks after %d tables, and the database has %d of them", len(guardedLogs), seen)
	}
	again := map[string][]string{"events": {"seal"}, "definitions": {"defined_at", "defined_by", "defined_kind", "defined_for"}}
	for table, l := range guarded {
		var written []string
		for _, c := range columnTypes(t, db, table) {
			name, _, _ := strings.Cut(c, " ")
			if len(l.columns) > 0 && !slices.Contains(l.columns, name) {
				written = append(written, name)
			}
		}
		if strings.Join(written, " ") != strings.Join(again[table], " ") {
			t.Errorf("of %s the columns %v may be written again; want %v", table, written, again[table])
		}
	}
}

// The database refuses to change an entry of any log, to remove it, and
// on Postgres to empty the log, for whoever asks; what the engine does
// itself it lets through (ADR-0139, item 7).
func TestTheLogIsOnlyAddedTo(t *testing.T) {
	s, path := openStore(t, Options{})
	alteredOnPurpose(path)
	db := behind(t, path)
	defer db.Close()
	logEntries(t, db)
	for _, l := range guardedLogs {
		all := columnTypes(t, db, l.table)
		for _, c := range all {
			name, _, _ := strings.Cut(c, " ")
			_, err := db.Exec("UPDATE " + l.table + " SET " + name + " = " + name)
			if stays := len(l.columns) == 0 || slices.Contains(l.columns, name); stays != saysGuard(err) || !stays && err != nil {
				t.Errorf("%s of an entry of %s written again: %v", name, l.table, err)
			}
		}
		// The number of a row, which is the order of the log. Postgres
		// gives it itself, and gives another to who asks for DEFAULT.
		numbers := []string{"rowid = 77", "oid = 77", "_rowid_ = 77"}
		if testPath != nil {
			numbers = nil
			if rowidTables[l.table] {
				numbers = []string{"rowid = DEFAULT"}
			}
		}
		for _, n := range numbers {
			if _, err := db.Exec("UPDATE " + l.table + " SET " + n); !saysGuard(err) {
				t.Errorf("the number of an entry of %s written again, with %s: %v", l.table, n, err)
			}
		}
		if testPath != nil {
			if _, err := db.Exec("TRUNCATE " + l.table); !saysGuard(err) {
				t.Errorf("%s emptied: %v", l.table, err)
			}
		}
		_, err := db.Exec("DELETE FROM " + l.table)
		if l.letsGo && err != nil || !l.letsGo && !saysGuard(err) {
			t.Errorf("the entries of %s removed: %v", l.table, err)
		}
		var left int
		if err := db.QueryRow("SELECT count(*) FROM " + l.table).Scan(&left); err != nil || l.letsGo != (left == 0) {
			t.Errorf("%s has %d entries after it all, %v", l.table, left, err)
		}
	}
	// The engine's own connection is refused as well.
	if _, err := s.writer.ExecContext(context.Background(), "UPDATE events SET actor_id = 'olga'"); !saysGuard(err) {
		t.Errorf("the engine's own writer changes an event: %v", err)
	}
}

// A database that has no guard, as an engine before it made them, gets
// it when it is opened; the entries stay as they are. What somebody took
// off, or made otherwise, is put back the same way, and a second opening
// makes nothing.
func TestTheGuardIsMadeWhenADatabaseIsOpened(t *testing.T) {
	st := tellSealStory(t)
	st.s.Close()
	refuses := func(when string) {
		t.Helper()
		db := behind(t, st.path)
		defer db.Close()
		for _, stmt := range []string{"UPDATE events SET actor_id = 'olga'", "DELETE FROM event_docs"} {
			if _, err := db.Exec(stmt); !saysGuard(err) {
				t.Errorf("%s, %s: %v", when, stmt, err)
			}
		}
	}
	opened := func(when string) {
		t.Helper()
		s, err := Open(st.path, Options{Now: st.clock.Now, Outbox: OutboxOptions{Manual: true}})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := s.CheckLog(context.Background(), asSetup); err != nil || len(got.Faults) != 0 || got.Events != 4 {
			t.Errorf("%s, the check of the log: %v %s", when, err, dump(got))
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	db := behind(t, st.path)
	takeGuardOff(t, db)
	if _, err := db.Exec("UPDATE events SET actor_id = actor_id"); err != nil {
		t.Fatalf("without the guard: %v", err)
	}
	db.Close()
	opened("without the guard")
	refuses("opened again")

	// One of them is made otherwise, as an engine with one column less
	// would have made it, or is switched off.
	db = behind(t, st.path)
	stmts := []string{"DROP TRIGGER fado_log_events_changed", "CREATE TRIGGER fado_log_events_changed BEFORE UPDATE OF kind ON events BEGIN SELECT RAISE(ABORT, 'no'); END"}
	if testPath != nil {
		stmts = []string{"ALTER TABLE events DISABLE TRIGGER fado_log_events"}
	}
	for _, stmt := range stmts {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	opened("with a guard that is not whole")
	refuses("opened once more")

	if testPath != nil {
		return // TestPostgres_AnOpeningMakesNothingAgain
	}
	mark := func() (n int) {
		t.Helper()
		db := behind(t, st.path)
		defer db.Close()
		if err := db.QueryRow("PRAGMA schema_version").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := mark()
	opened("a third time")
	if after := mark(); after != before {
		t.Errorf("an opening changed the schema of a database that had its guard: %d, then %d", before, after)
	}
}

// What the engine writes again goes on behind the guard: the seal of an
// event and the line of a version. That the messages of the inlets go
// after their days, TestInletMessages holds.
func TestTheEngineGoesOnBehindTheGuard(t *testing.T) {
	st := tellSealStory(t)
	ctx := context.Background()
	// An outcome that follows a step in the same save has the seal of the
	// last event written again (sealer.wrote).
	if _, err := st.s.stmts.sealAgain.ExecContext(ctx, []byte{1}, 0); err != nil {
		t.Errorf("the seal of an event written again: %v", err)
	}
	for i := 0; i < 2; i++ {
		if _, err := recordDefinition(ctx, st.s.writer, "table", "Rates", 1, sealAnn, int64(i)); err != nil {
			t.Errorf("the line of a version written again: %v", err)
		}
	}
}
