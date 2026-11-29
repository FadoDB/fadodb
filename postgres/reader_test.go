package postgres

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

// readerOf makes a user of Postgres for a test, one that may sign in
// and nothing more, and answers its name and its address with the
// schema in it. The user is dropped when the test ends. The server of
// the tests is one whose user may make users.
func readerOf(t *testing.T, admin *sql.DB, addr, schema string) (name, address string) {
	t.Helper()
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	name = "fado_r_" + hex.EncodeToString(b[:])
	if _, err := admin.Exec("CREATE ROLE " + quoteIdent(name) + " LOGIN PASSWORD 'reader'"); err != nil {
		t.Fatalf("make the reader: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP OWNED BY " + quoteIdent(name) + "; DROP ROLE " + quoteIdent(name)); err != nil {
			t.Errorf("drop the reader: %v", err)
		}
	})
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(name, "reader")
	q := u.Query()
	q.Set("schema", schema)
	u.RawQuery = q.Encode()
	return name, u.String()
}

// shown makes what a test of the reader reads: a table the reader may
// not read, with a view over it that it may, and a table of the
// engine's own kind beside them, which nobody but the engine reads.
func shown(t *testing.T) (admin *sql.DB, addr, schema, reader string, door *sql.DB) {
	t.Helper()
	addr, schema = schemaOf(t)
	admin, err := Open(addr, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Close() })
	for _, stmt := range []string{
		`CREATE TABLE "doc_Invoice" (number TEXT, total BIGINT, paid BOOLEAN, rowid BIGINT GENERATED ALWAYS AS IDENTITY)`,
		`INSERT INTO "doc_Invoice" (number, total, paid) VALUES ('A-1', 100, true), ('A-2', 1800, false), ('A-3', 2500, false)`,
		`CREATE VIEW "Invoice" AS SELECT number, total, paid FROM "doc_Invoice"`,
		`CREATE TABLE fado_keys (secret TEXT)`,
		`INSERT INTO fado_keys VALUES ('the key of the engine')`,
	} {
		if _, err := admin.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	name, readerAddr := readerOf(t, admin, addr, schema)
	for _, stmt := range []string{
		"GRANT USAGE ON SCHEMA " + quoteIdent(schema) + " TO " + quoteIdent(name),
		`GRANT SELECT ON "Invoice" TO ` + quoteIdent(name),
	} {
		if _, err := admin.Exec(stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	door, err = sql.Open(ReaderDriverName, readerAddr)
	if err != nil {
		t.Fatal(err)
	}
	door.SetMaxOpenConns(1)
	t.Cleanup(func() { door.Close() })
	return admin, addr, schema, name, door
}

// asked runs a statement on the reader's connection and answers its
// rows.
func asked(door *sql.DB, text string, args ...any) ([][]any, error) {
	rows, err := door.Query(text, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var out [][]any
	for rows.Next() {
		vals := make([]any, len(cols))
		dest := make([]any, len(cols))
		for i := range vals {
			dest[i] = &vals[i]
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, err
		}
		out = append(out, vals)
	}
	return out, rows.Err()
}

// stateOf is the code Postgres gave with a refusal, "" where the error
// is not Postgres's.
func stateOf(err error) string {
	var st interface{ SQLState() string }
	if errors.As(err, &st) {
		return st.SQLState()
	}
	return ""
}

// The reader reads the views and nothing else: Postgres refuses the
// engine's own tables and every write, whatever the statement says
// (ADR-0104, item 33).
func TestReader_ReadsTheViewsAndNothingElse(t *testing.T) {
	admin, _, schema, _, door := shown(t)

	got, err := asked(door, `SELECT number, total, paid FROM "Invoice" WHERE total > ? ORDER BY number`, 1000)
	if err != nil {
		t.Fatal(err)
	}
	// A truth is Postgres's here, true or false.
	if len(got) != 2 || got[0][0] != "A-2" || got[0][1] != int64(1800) || got[0][2] != false {
		t.Errorf("the view: %v", got)
	}
	if got, err := asked(door, `SELECT count(*) FROM "Invoice" WHERE number = $1`, "A-1"); err != nil || got[0][0] != int64(1) {
		t.Errorf("a parameter written as Postgres writes it: %v %v", got, err)
	}
	// A sum of whole numbers is a numeric to Postgres, and reaches its
	// caller as the number it is, not as a text.
	if got, err := asked(door, `SELECT sum(total), avg(total), sum(total) / 8.0, 'NaN'::numeric, 12345678901234567890::numeric FROM "Invoice"`); err != nil ||
		got[0][0] != int64(4400) || got[0][1] != 4400.0/3 || got[0][2] != 550.0 || got[0][3] != "NaN" || got[0][4] != 12345678901234567890.0 {
		t.Errorf("numerics: %#v %v", got, err)
	}
	// An argument that is not of the kind its place takes, and a
	// statement given too few, is the caller's mistake, and the
	// connection goes on.
	var mistaken *Mistaken
	if _, err := asked(door, `SELECT count(*) FROM "Invoice" WHERE total > ?`, 0.5); !errors.As(err, &mistaken) && stateOf(err) != "22P02" {
		t.Errorf("half a whole number: %v", err)
	}
	if _, err := asked(door, `SELECT count(*) FROM "Invoice" WHERE total > $1`, 1, 2); !errors.As(err, &mistaken) {
		t.Errorf("an argument with no place: %v", err)
	}
	if _, err := asked(door, `SELECT count(*) FROM "Invoice" WHERE total > ?`); !errors.As(err, &mistaken) {
		t.Errorf("a place with no argument: %v", err)
	}
	// The words the store's own statements have spelled for them are
	// left as they stand in a caller's: user is the reader.
	if got, err := asked(door, `SELECT user = current_user, 'a' IS NOT NULL`); err != nil || got[0][0] != true || got[0][1] != true {
		t.Errorf("a caller's statement is Postgres's SQL: %v %v", got, err)
	}

	var owner string
	if err := admin.QueryRow(`SELECT current_user`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{
		`SELECT * FROM "doc_Invoice"`,
		`SELECT count(*) FROM "doc_Invoice"`,
		`SELECT * FROM fado_keys`,
		`SELECT secret FROM ` + quoteIdent(schema) + `.fado_keys`,
		`SELECT query_to_xml('SELECT * FROM fado_keys', true, false, '')`,
		`SELECT * FROM pg_authid`,
		`SELECT nextval(pg_get_serial_sequence('"doc_Invoice"', 'rowid'))`,
		`INSERT INTO "Invoice" (number) VALUES ('X') RETURNING number`,
		`UPDATE "Invoice" SET total = 0 RETURNING number`,
		`DELETE FROM "Invoice" RETURNING number`,
		`WITH gone AS (DELETE FROM "doc_Invoice" RETURNING number) SELECT * FROM gone`,
		`SELECT * FROM "Invoice" FOR UPDATE`,
		`SELECT lo_creat(-1)`,
		// Turning into the engine's user inside a statement: the reader
		// is no member of it.
		`SELECT set_config('role', '` + owner + `', false)`,
		`SELECT set_config('session_authorization', '` + owner + `', false)`,
	} {
		if _, err := asked(door, text); stateOf(err) != "42501" && stateOf(err) != "25006" {
			t.Errorf("%s: want Postgres to refuse it, got %v", text, err)
		}
	}

	// A statement that answers no rows is not run.
	for _, text := range []string{
		``,
		`BEGIN`,
		`COMMIT`,
		`ROLLBACK`,
		`SET search_path = pg_catalog`,
		`SET default_transaction_read_only = off`,
		`RESET ALL`,
		`DISCARD ALL`,
		`DO $$ BEGIN PERFORM pg_advisory_lock(4711); END $$`,
		`PREPARE p AS SELECT 1`,
		`LOCK TABLE "Invoice" IN ACCESS SHARE MODE`,
		`LISTEN fado`,
		`COPY "Invoice" TO STDOUT`,
		`CREATE TEMP TABLE t (a int)`,
		`CREATE TABLE t (a int)`,
		`DROP VIEW "Invoice"`,
		`GRANT SELECT ON fado_keys TO PUBLIC`,
		`INSERT INTO "Invoice" (number) VALUES ('X')`,
	} {
		var refused *Refused
		if _, err := asked(door, text); !errors.As(err, &refused) {
			t.Errorf("%q: want it refused before it runs, got %v", text, err)
		}
	}
	// Two statements in one text are refused too, and neither is run.
	if _, err := asked(door, `SELECT 1; SELECT 2`); stateOf(err) != "42601" {
		t.Errorf("two statements: %v", err)
	}
	if _, err := asked(door, `COMMIT; SET default_transaction_read_only = off`); stateOf(err) != "42601" {
		t.Errorf("two statements: %v", err)
	}
	// The connection only asks.
	var refused *Refused
	if _, err := door.Exec(`SELECT 1`); !errors.As(err, &refused) {
		t.Errorf("Exec: %v", err)
	}
	if _, err := door.Begin(); !errors.As(err, &refused) {
		t.Errorf("Begin: %v", err)
	}

	// What a statement sets for the session does not outlast it.
	for _, text := range []string{
		`SELECT set_config('search_path', 'pg_catalog', false)`,
		`SELECT set_config('default_transaction_read_only', 'off', false)`,
		`SELECT set_config('statement_timeout', '1', false)`,
	} {
		if _, err := asked(door, text); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
	if got, err := asked(door, `SELECT count(*), current_setting('default_transaction_read_only'), current_setting('transaction_read_only'), current_setting('statement_timeout') FROM "Invoice"`); err != nil ||
		got[0][0] != int64(3) || got[0][1] != "on" || got[0][2] != "on" || got[0][3] != "0" {
		t.Errorf("after statements that set the session: %v %v", got, err)
	}

	// A lock a statement takes for the session is let go with it: any
	// user can take the lock the engine holds a database alone by.
	if _, err := asked(door, `SELECT pg_advisory_lock(4711), pg_advisory_lock_shared(4712)`); err != nil {
		t.Fatal(err)
	}
	var free bool
	if err := admin.QueryRow(`SELECT pg_try_advisory_xact_lock(4711) AND pg_try_advisory_xact_lock(4712)`).Scan(&free); err != nil || !free {
		t.Errorf("the reader's locks are held after its statement: %v %v", free, err)
	}

	// The engine's tables are as they were.
	var invoices int
	if err := admin.QueryRow(`SELECT count(*) FROM "doc_Invoice"`).Scan(&invoices); err != nil || invoices != 3 {
		t.Errorf("the table after all that: %d %v", invoices, err)
	}
}

// A user that may do more than read is not taken as the reader
// (ADR-0104, item 35): the guard is what Postgres lets it do.
func TestReader_AUserThatMayDoMoreIsRefused(t *testing.T) {
	admin, addr, schema, name, door := shown(t)
	if err := door.Ping(); err != nil {
		t.Fatalf("a reader that only reads: %v", err)
	}
	var owner string
	if err := admin.QueryRow(`SELECT current_user`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	refusedFor := func(db *sql.DB, why string) {
		t.Helper()
		// A connection made before the right was given is not looked at
		// again; the next one is.
		db.SetConnMaxLifetime(time.Nanosecond)
		var unfit *Unfit
		err := db.Ping()
		if !errors.As(err, &unfit) || !strings.Contains(unfit.Unfit(), why) {
			t.Errorf("want the reader refused because it %q, got %v", why, err)
		}
		if _, err := asked(db, `SELECT 1`); !errors.As(err, &unfit) {
			t.Errorf("a statement of a reader that is refused: %v", err)
		}
	}
	reader, ident := quoteIdent(name), quoteIdent(schema)
	for _, c := range []struct{ give, take, why string }{
		{`GRANT SELECT ON fado_keys TO ` + reader, `REVOKE SELECT ON fado_keys FROM ` + reader, "has a right on the engine's table fado_keys"},
		{`GRANT TRIGGER ON "doc_Invoice" TO ` + reader, `REVOKE TRIGGER ON "doc_Invoice" FROM ` + reader, "has a right on the engine's table doc_Invoice"},
		{`GRANT INSERT ON "Invoice" TO ` + reader, `REVOKE INSERT ON "Invoice" FROM ` + reader, "may write through the view Invoice"},
		{`GRANT USAGE ON SEQUENCE "doc_Invoice_rowid_seq" TO ` + reader, `REVOKE USAGE ON SEQUENCE "doc_Invoice_rowid_seq" FROM ` + reader, "has a right on the engine's counter doc_Invoice_rowid_seq"},
		{`GRANT CREATE ON SCHEMA ` + ident + ` TO ` + reader, `REVOKE CREATE ON SCHEMA ` + ident + ` FROM ` + reader, "may make things in the schema"},
		{`GRANT ` + quoteIdent(owner) + ` TO ` + reader + ` WITH INHERIT FALSE`, `REVOKE ` + quoteIdent(owner) + ` FROM ` + reader, "is a member of " + owner},
		{`ALTER ROLE ` + reader + ` SUPERUSER`, `ALTER ROLE ` + reader + ` NOSUPERUSER`, "is a superuser"},
	} {
		if _, err := admin.Exec(c.give); err != nil {
			t.Fatalf("%s: %v", c.give, err)
		}
		refusedFor(door, c.why)
		if _, err := admin.Exec(c.take); err != nil {
			t.Fatalf("%s: %v", c.take, err)
		}
		if err := door.Ping(); err != nil {
			t.Errorf("after %s: %v", c.take, err)
		}
	}
	// The engine's own address given a second time.
	u, err := url.Parse(addr)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("schema", schema)
	u.RawQuery = q.Encode()
	own, err := sql.Open(ReaderDriverName, u.String())
	if err != nil {
		t.Fatal(err)
	}
	defer own.Close()
	var unfit *Unfit
	if err := own.Ping(); !errors.As(err, &unfit) {
		t.Errorf("the engine's own user as the reader: %v", err)
	}
}

// A statement that is stopped is stopped in Postgres too, and the
// statement after it runs.
func TestReader_AStatementThatIsStopped(t *testing.T) {
	admin, _, _, name, door := shown(t)
	var was int
	if err := door.QueryRow(`SELECT pg_backend_pid()`).Scan(&was); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	began := time.Now()
	rows, err := door.QueryContext(ctx, `SELECT pg_sleep(60)`)
	if err == nil {
		for rows.Next() {
		}
		err = rows.Err()
		rows.Close()
	}
	if err == nil || time.Since(began) > 10*time.Second {
		t.Fatalf("a statement whose time was up: %v after %s", err, time.Since(began))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		var running int
		if err := admin.QueryRow(`SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND state <> 'idle'`, name).Scan(&running); err != nil {
			t.Fatal(err)
		}
		if running == 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the statement still runs in Postgres: %d", running)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if got, err := asked(door, `SELECT count(*) FROM "Invoice"`); err != nil || got[0][0] != int64(3) {
		t.Errorf("the statement after one that was stopped: %v %v", got, err)
	}
	// And it ran on the connection the stopped one ran on: stopping a
	// statement costs the endpoint no connection (ADR-0104, item 42).
	var now int
	if err := door.QueryRow(`SELECT pg_backend_pid()`).Scan(&now); err != nil || now != was {
		t.Errorf("the connection after a statement that was stopped is another: %d, was %d, %v", now, was, err)
	}
}
