package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// backendOf is the number Postgres gives the connection's own process:
// the same number is the same connection.
func backendOf(t *testing.T, conn *sql.Conn) int {
	t.Helper()
	var pid int
	if err := conn.QueryRowContext(context.Background(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	return pid
}

// A caller that has left does not cost the store its connection
// (ADR-0104, item 42). The store writes through one connection for as
// long as it is open; a statement on a context that had ended was
// answered as one to try on another connection, and database/sql
// closed the one it had.
func TestDriver_ACallerThatLeftLeavesTheConnection(t *testing.T) {
	db := openPostgres(t)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	was := backendOf(t, conn)

	ended, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := conn.ExecContext(ended, `SELECT 1`); !errors.Is(err, context.Canceled) {
		t.Errorf("a statement on a context that ended: %v", err)
	}
	var one int
	if err := conn.QueryRowContext(ended, `SELECT 1`).Scan(&one); !errors.Is(err, context.Canceled) {
		t.Errorf("a question on a context that ended: %v", err)
	}
	if _, err := conn.PrepareContext(ended, `SELECT 1`); !errors.Is(err, context.Canceled) {
		t.Errorf("a statement prepared on a context that ended: %v", err)
	}
	if now := backendOf(t, conn); now != was {
		t.Fatalf("the connection after a caller that had left is another: %d, was %d", now, was)
	}

	// A transaction is ended whatever became of its caller.
	for _, stmt := range []string{`BEGIN`, `CREATE TEMP TABLE left_open (a int)`} {
		if _, err := conn.ExecContext(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	if _, err := conn.ExecContext(ended, `ROLLBACK`); err != nil {
		t.Errorf("a rollback by a caller that left: %v", err)
	}
	var there sql.NullString
	if err := conn.QueryRowContext(ctx, `SELECT to_regclass('pg_temp.left_open')::text`).Scan(&there); err != nil || there.Valid {
		t.Errorf("the transaction of a caller that left is still open: %v %v", there, err)
	}

	// A statement whose caller leaves while it runs is stopped in
	// Postgres, and the connection stays.
	late, stop := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop()
	began := time.Now()
	if _, err := conn.ExecContext(late, `SELECT pg_sleep(60)`); err == nil || time.Since(began) > 10*time.Second {
		t.Errorf("a statement whose time was up: %v after %s", err, time.Since(began))
	}
	if now := backendOf(t, conn); now != was {
		t.Errorf("the connection after a statement that was stopped is another: %d, was %d", now, was)
	}
	// And inside a transaction: the transaction is rolled back and the
	// connection goes on.
	if _, err := conn.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	late2, stop2 := context.WithTimeout(ctx, 100*time.Millisecond)
	defer stop2()
	if _, err := conn.ExecContext(late2, `SELECT pg_sleep(60)`); err == nil {
		t.Errorf("a statement in a transaction whose time was up was not stopped")
	}
	if _, err := conn.ExecContext(late2, `ROLLBACK`); err != nil {
		t.Errorf("the rollback after it: %v", err)
	}
	if now := backendOf(t, conn); now != was {
		t.Errorf("the connection after a transaction that was stopped is another: %d, was %d", now, was)
	}
}

// lookingCtx is the context of a caller that leaves at a look: it is
// gone the n-th time anybody asks whether it is still there.
type lookingCtx struct {
	context.Context
	at, looks int64
	gone      chan struct{}
	once      sync.Once
}

func (l *lookingCtx) look() {
	if atomic.AddInt64(&l.looks, 1) >= l.at {
		l.once.Do(func() { close(l.gone) })
	}
}

func (l *lookingCtx) Done() <-chan struct{} {
	l.look()
	return l.gone
}

func (l *lookingCtx) Err() error {
	l.look()
	select {
	case <-l.gone:
		return context.Canceled
	default:
		return nil
	}
}

// A caller that leaves between the look the driver takes at it and the
// look pgx takes before it sends the statement does not cost the store
// its connection either (ADR-0104, item 42): pgx answers that the
// statement may be tried on another connection, and database/sql closed
// the one it had. The caller here leaves at each look in turn.
func TestDriver_ACallerThatLeavesBetweenTwoLooks(t *testing.T) {
	db := openPostgres(t)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	was := backendOf(t, conn)
	prepared, err := conn.PrepareContext(ctx, `SELECT 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	asked := map[string]func(ctx context.Context) error{
		"a statement": func(ctx context.Context) error {
			_, err := conn.ExecContext(ctx, `SELECT 1`)
			return err
		},
		"a question": func(ctx context.Context) error {
			var one int
			return conn.QueryRowContext(ctx, `SELECT 1`).Scan(&one)
		},
		"a prepared statement": func(ctx context.Context) error {
			_, err := prepared.ExecContext(ctx)
			return err
		},
		"a prepared question": func(ctx context.Context) error {
			var one int
			return prepared.QueryRowContext(ctx).Scan(&one)
		},
	}
	for what, ask := range asked {
		stopped := 0
		for n := int64(1); n <= 200; n++ {
			who := &lookingCtx{Context: ctx, at: n, gone: make(chan struct{})}
			err := ask(who)
			if err != nil {
				stopped++
			}
			if errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) {
				t.Fatalf("%s whose caller left at look %d: %v", what, n, err)
			}
			if now := backendOf(t, conn); now != was {
				t.Fatalf("the connection after %s whose caller left at look %d is another: %d, was %d", what, n, now, was)
			}
			if atomic.LoadInt64(&who.looks) < n {
				// It ended before its caller left: every look it
				// takes has been the caller's last once.
				break
			}
		}
		if stopped == 0 {
			t.Errorf("%s was never stopped by its caller leaving: the sweep proves nothing", what)
		}
	}
}

// A table that is given another shape takes its rows in the new one
// (ADR-0104, item 41): the kinds of a statement's parameters are asked
// each time, not kept under the statement's text.
func TestDriver_ATableOfAnotherShape(t *testing.T) {
	db := openPostgres(t)
	insert := `INSERT INTO shaped (code, d) VALUES (?, ?)`
	for _, stmt := range []string{`CREATE TABLE shaped (code TEXT, d BIGINT)`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	// One connection, so that the statement is sent twice on the same.
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(insert, "a", 15000); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{`DROP TABLE shaped`, `CREATE TABLE shaped (code TEXT, d TEXT)`} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(insert, "a", "1.5000"); err != nil {
		t.Errorf("a text into the column that was a whole number: %v", err)
	}
	var d string
	if err := db.QueryRow(`SELECT d FROM shaped WHERE code = ?`, "a").Scan(&d); err != nil || d != "1.5000" {
		t.Errorf("the row of the new shape: %q %v", d, err)
	}
	// And a question whose columns changed.
	if _, err := db.Exec(`DROP TABLE shaped; CREATE TABLE shaped (code TEXT, d BIGINT); INSERT INTO shaped VALUES ('a', 7)`); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := db.QueryRow(`SELECT d FROM shaped WHERE code = ?`, "a").Scan(&n); err != nil || n != 7 {
		t.Errorf("the row of the first shape again: %d %v", n, err)
	}
}

// A statement is prepared in Postgres when it is first run, not when
// the engine takes it (ADR-0104, item 49): a database that is opened
// takes more than eighty, and runs few of them in its first minute. A
// statement that is wrong is refused when it is run.
func TestDriver_AStatementIsPreparedWhenItIsFirstRun(t *testing.T) {
	db := openPostgres(t)
	ctx := context.Background()
	conn, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	prepared := func() int {
		t.Helper()
		var n int
		if err := conn.QueryRowContext(ctx, `SELECT count(*) FROM pg_prepared_statements WHERE name LIKE 'fado\_%'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	was := prepared()
	one, err := conn.PrepareContext(ctx, `SELECT 41 + ?`)
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := conn.PrepareContext(ctx, `SELECT nothing FROM nowhere`)
	if err != nil {
		t.Fatalf("a statement that is wrong was refused before it was run: %v", err)
	}
	if now := prepared(); now != was {
		t.Errorf("%d statements were prepared in Postgres before any was run", now-was)
	}
	var n int
	if err := one.QueryRowContext(ctx, 1).Scan(&n); err != nil || n != 42 {
		t.Errorf("the statement, run: %d %v", n, err)
	}
	if now := prepared(); now != was+1 {
		t.Errorf("after the first run %d statements are prepared, want 1", now-was)
	}
	if err := one.QueryRowContext(ctx, 2).Scan(&n); err != nil || n != 43 {
		t.Errorf("the statement, run again: %d %v", n, err)
	}
	if now := prepared(); now != was+1 {
		t.Errorf("a statement was prepared again: %d", now-was)
	}
	if _, err := wrong.QueryContext(ctx); stateOf(err) != "42P01" {
		t.Errorf("a statement that is wrong, run: %v", err)
	}
	if err := wrong.Close(); err != nil {
		t.Errorf("closing a statement that was never prepared: %v", err)
	}
	if err := one.Close(); err != nil {
		t.Fatal(err)
	}
	if now := prepared(); now != was {
		t.Errorf("a statement that was closed is still prepared: %d", now-was)
	}
}
