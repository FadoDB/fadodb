package postgres

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"testing"
)

// writerOf is a connection that keeps its writes, as the store's own
// does, with a table to write to; and a second handle, to look at the
// database as another program sees it.
func writerOf(t *testing.T) (w *sql.Conn, other *sql.DB, pid int) {
	t.Helper()
	ctx := context.Background()
	addr, schema := schemaOf(t)
	db, err := Open(addr, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	other, err = Open(addr, schema)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { other.Close() })
	if _, err := db.Exec(`CREATE TABLE g (id TEXT PRIMARY KEY, n BIGINT, b BYTEA)`); err != nil {
		t.Fatal(err)
	}
	w, err = db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	if err := w.Raw(func(dc any) error { return dc.(interface{ Gather(context.Context) error }).Gather(ctx) }); err != nil {
		t.Fatal(err)
	}
	return w, other, backendOf(t, w)
}

// wrote says whether the connection's transaction has written
// anything in Postgres yet: Postgres numbers a transaction at its
// first write.
func wrote(t *testing.T, other *sql.DB, pid int) bool {
	t.Helper()
	var xid sql.NullString
	if err := other.QueryRow(`SELECT backend_xid::text FROM pg_stat_activity WHERE pid = ?`, pid).Scan(&xid); err != nil {
		t.Fatal(err)
	}
	return xid.Valid
}

func rowsOf(t *testing.T, db interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, where string) int {
	t.Helper()
	var n int
	if err := db.QueryRowContext(context.Background(), `SELECT count(*) FROM g WHERE `+where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// The writes of a transaction are kept and travel together, with their
// COMMIT (ADR-0104, item 7). A statement that has to see them has them
// sent first.
func TestGather_TheWritesOfATransactionTravelTogether(t *testing.T) {
	ctx := context.Background()
	w, other, pid := writerOf(t)
	ins, err := w.PrepareContext(ctx, `INSERT INTO g (id, n, b) VALUES (?, ?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	defer ins.Close()
	add, err := w.PrepareContext(ctx, `UPDATE g SET n = n + ? WHERE id = ?`)
	if err != nil {
		t.Fatal(err)
	}
	defer add.Close()

	// Outside a transaction a write is its own commit, and is sent at
	// once.
	if _, err := ins.ExecContext(ctx, "a", 1, nil); err != nil {
		t.Fatal(err)
	}
	if rowsOf(t, other, `id = 'a'`) != 1 {
		t.Fatal("a write outside a transaction was kept")
	}

	// Inside one the writes are kept. Their arguments are the caller's,
	// who goes on writing into the same slice and the same bytes.
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	seal := []byte{1, 2, 3}
	args := []any{"b", 2, seal}
	if _, err := ins.ExecContext(ctx, args...); err != nil {
		t.Fatal(err)
	}
	args[0], args[1], seal[0] = "c", 3, 9
	if _, err := ins.ExecContext(ctx, args...); err != nil {
		t.Fatal(err)
	}
	if wrote(t, other, pid) {
		t.Error("the writes of a transaction were sent one by one")
	}
	// A read on the connection sees them: they are sent before it.
	if n := rowsOf(t, w, `id IN ('b', 'c')`); n != 2 {
		t.Errorf("a read in the transaction sees %d of its 2 writes", n)
	}
	if !wrote(t, other, pid) {
		t.Error("the writes were not sent before the read")
	}
	// Whoever asks how many rows a write changed has it sent.
	res, err := add.ExecContext(ctx, 10, "b")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		t.Errorf("the rows a kept write changed: %d %v", n, err)
	}
	if _, err := add.ExecContext(ctx, 100, "c"); err != nil {
		t.Fatal(err)
	}
	if rowsOf(t, other, `id IN ('b', 'c')`) != 0 {
		t.Error("another program sees the writes before their COMMIT")
	}
	if _, err := w.ExecContext(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	var n1, n2 int
	var b1, b2 []byte
	if err := other.QueryRow(`SELECT (SELECT n FROM g WHERE id = 'b'), (SELECT b FROM g WHERE id = 'b'), (SELECT n FROM g WHERE id = 'c'), (SELECT b FROM g WHERE id = 'c')`).Scan(&n1, &b1, &n2, &b2); err != nil {
		t.Fatal(err)
	}
	if n1 != 12 || n2 != 103 || string(b1) != "\x01\x02\x03" || string(b2) != "\x09\x02\x03" {
		t.Errorf("after the COMMIT: b is %d %v, c is %d %v", n1, b1, n2, b2)
	}

	// A statement that answers rows is run when it is given.
	back, err := w.PrepareContext(ctx, `INSERT INTO g (id, n) VALUES (?, ?) RETURNING n`)
	if err != nil {
		t.Fatal(err)
	}
	defer back.Close()
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	var answered int
	if err := back.QueryRowContext(ctx, "d", 4).Scan(&answered); err != nil || answered != 4 {
		t.Errorf("a write that answers: %d %v", answered, err)
	}
	// A transaction taken back sends nothing of what was kept.
	if _, err := w.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	kept, err := ins.ExecContext(ctx, "e", 5, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if _, err := kept.RowsAffected(); err == nil {
		t.Error("a write that was never sent answers how many rows it changed")
	}
	if rowsOf(t, other, `id IN ('d', 'e')`) != 0 {
		t.Error("a write of a transaction that was taken back is there")
	}
}

// A transaction that writes very much does not keep it all: what is
// kept is sent every keptMost statements, and the memory of a table of
// a million rows brought in is that of a few hundred of them.
func TestGather_AVeryLargeTransactionIsSentAsItGoes(t *testing.T) {
	ctx := context.Background()
	w, other, pid := writerOf(t)
	ins, err := w.PrepareContext(ctx, `INSERT INTO g (id, n) VALUES (?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	defer ins.Close()
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < keptMost-1; i++ {
		if _, err := ins.ExecContext(ctx, strconv.Itoa(i), i); err != nil {
			t.Fatal(err)
		}
	}
	if wrote(t, other, pid) {
		t.Fatalf("%d writes were sent before they had to be", keptMost-1)
	}
	if _, err := ins.ExecContext(ctx, "the last of the trip", 0); err != nil {
		t.Fatal(err)
	}
	if !wrote(t, other, pid) {
		t.Errorf("%d writes are kept, and none was sent", keptMost)
	}
	for i := keptMost; i < 3*keptMost+7; i++ {
		if _, err := ins.ExecContext(ctx, strconv.Itoa(i), i); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := w.ExecContext(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if n := rowsOf(t, other, `TRUE`); n != 3*keptMost+7 {
		t.Errorf("%d rows of the %d written are there", n, 3*keptMost+7)
	}
}

// What a kept write is refused for is told by the COMMIT it travels
// with, the transaction is not committed, and the connection goes on.
func TestGather_ARefusedWriteIsToldByItsCommit(t *testing.T) {
	ctx := context.Background()
	w, other, _ := writerOf(t)
	ins, err := w.PrepareContext(ctx, `INSERT INTO g (id, n) VALUES (?, ?)`)
	if err != nil {
		t.Fatal(err)
	}
	defer ins.Close()
	if _, err := ins.ExecContext(ctx, "a", 1); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{`BEGIN`} {
		if _, err := w.ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"x", "a", "y"} {
		if _, err := ins.ExecContext(ctx, id, 2); err != nil {
			t.Fatalf("a kept write was refused as it was given: %v", err)
		}
	}
	_, err = w.ExecContext(ctx, `COMMIT`)
	if stateOfErr(err) != "23505" {
		t.Fatalf("the COMMIT of a transaction with a row that was there: %v", err)
	}
	if _, err := w.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if rowsOf(t, other, `id IN ('x', 'y')`) != 0 {
		t.Error("the transaction was committed in part")
	}

	// A COMMIT of a transaction that failed is no commit, and says so:
	// Postgres itself answers it without an error, with ROLLBACK.
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err := ins.ExecContext(ctx, "z", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExecContext(ctx, `SELECT 1 / 0`); err == nil {
		t.Fatal("a division by zero was no error")
	}
	if _, err := w.ExecContext(ctx, `COMMIT`); !errors.Is(err, errRolledBack) {
		t.Errorf("the COMMIT of a transaction that had failed: %v", err)
	}
	if rowsOf(t, other, `id = 'z'`) != 0 {
		t.Error("a transaction that had failed was committed")
	}

	// And the connection goes on.
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err := ins.ExecContext(ctx, "z", 3); err != nil {
		t.Fatal(err)
	}
	if _, err := w.ExecContext(ctx, `COMMIT`); err != nil {
		t.Fatal(err)
	}
	if rowsOf(t, other, `id = 'z'`) != 1 {
		t.Error("the write after all that is not there")
	}
}

// stateOfErr is the code Postgres gave with a refusal, "" where the
// error is not Postgres's.
func stateOfErr(err error) string {
	var st interface{ SQLState() string }
	if errors.As(err, &st) {
		return st.SQLState()
	}
	return ""
}

// A question that follows kept writes travels with them, in one trip,
// and its rows are handed on as every row of the driver is: a whole
// number of any width as one of 64 bits, a truth as 1 or 0 (ADR-0104,
// item 50). A question that answers a kind the driver does not hand on
// itself is asked in a trip of its own, after what was kept.
func TestGather_AQuestionTravelsWithWhatWasKept(t *testing.T) {
	ctx := context.Background()
	w, other, pid := writerOf(t)
	if _, err := other.Exec(`CREATE TABLE k (id TEXT PRIMARY KEY, yes BOOLEAN, small SMALLINT, mid INTEGER, big BIGINT, num DOUBLE PRECISION, body BYTEA, gone TEXT, exact NUMERIC(10,2))`); err != nil {
		t.Fatal(err)
	}
	prepared := func(text string) *sql.Stmt {
		st, err := w.PrepareContext(ctx, text)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	ins := prepared(`INSERT INTO k (id, yes, small, mid, big, num, body, exact) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	sel := prepared(`SELECT id, yes, small, mid, big, num, body, gone FROM k WHERE id = ?`)
	exact := prepared(`SELECT id, exact FROM k WHERE id = ?`)
	if _, err := w.ExecContext(ctx, `BEGIN`); err != nil {
		t.Fatal(err)
	}
	if _, err := ins.ExecContext(ctx, "a", true, 7, 70000, int64(1)<<40, 1.5, []byte{1, 2}, "12.50"); err != nil {
		t.Fatal(err)
	}
	if wrote(t, other, pid) {
		t.Fatal("the write was sent before the question")
	}
	got := make([]any, 8)
	dest := make([]any, 8)
	for i := range got {
		dest[i] = &got[i]
	}
	if err := sel.QueryRowContext(ctx, "a").Scan(dest...); err != nil {
		t.Fatal(err)
	}
	if got[0] != "a" || got[1] != int64(1) || got[2] != int64(7) || got[3] != int64(70000) || got[4] != int64(1)<<40 || got[5] != 1.5 || string(got[6].([]byte)) != "\x01\x02" || got[7] != nil {
		t.Errorf("the row that travelled with what was kept: %#v", got)
	}
	if !wrote(t, other, pid) {
		t.Error("what was kept did not travel with the question")
	}
	// The same row asked alone is the same row.
	alone := make([]any, 8)
	for i := range alone {
		dest[i] = &alone[i]
	}
	if err := sel.QueryRowContext(ctx, "a").Scan(dest...); err != nil {
		t.Fatal(err)
	}
	for i := range got {
		if b, ok := got[i].([]byte); ok {
			if string(b) != string(alone[i].([]byte)) {
				t.Errorf("column %d: %v with what was kept, %v alone", i, got[i], alone[i])
			}
		} else if got[i] != alone[i] {
			t.Errorf("column %d: %#v with what was kept, %#v alone", i, got[i], alone[i])
		}
	}
	// A kind the driver does not hand on itself.
	if _, err := ins.ExecContext(ctx, "b", false, 1, 2, 3, 0.5, nil, "0.10"); err != nil {
		t.Fatal(err)
	}
	var id, amount string
	if err := exact.QueryRowContext(ctx, "b").Scan(&id, &amount); err != nil || id != "b" || amount != "0.10" {
		t.Errorf("a question of another kind after a kept write: %q %q %v", id, amount, err)
	}
	// What a kept write is refused for is the answer of the question
	// it travels with.
	if _, err := ins.ExecContext(ctx, "a", true, 1, 2, 3, 0.5, nil, "0.10"); err != nil {
		t.Fatalf("a kept write was refused as it was given: %v", err)
	}
	if err := sel.QueryRowContext(ctx, "a").Scan(dest...); stateOfErr(err) != "23505" {
		t.Errorf("the question after a write of a row that was there: %v", err)
	}
	if _, err := w.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	if rowsOf(t, other, `TRUE`) != 0 {
		t.Error("a write of the transaction that was taken back is there")
	}
}
