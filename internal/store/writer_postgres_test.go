package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// Two programs that write to one database on Postgres write one after
// the other (ADR-0104, item 45): the write of the second waits for the
// first, as it waits for the file on SQLite, and is refused when it
// has waited too long. The store goes on after such a refusal.
func TestPostgres_OneWriterAmongPrograms(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	s, path := openStore(t, Options{})
	defineInvoice(t, s)

	// Another program, in the middle of a write of its own.
	other := behind(t, path)
	defer other.Close()
	theirs, err := other.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := theirs.ExecContext(ctx, `LOCK TABLE fado_writer IN EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	defer func(was time.Duration) { writerWait = was }(writerWait)
	writerWait = 300 * time.Millisecond

	began := time.Now()
	_, err = s.Create(ctx, "Invoice", sampleValues(), As(alice))
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeStorage || !strings.HasPrefix(e.Message, "begin: ") {
		t.Fatalf("a write beside another program's: %v", err)
	}
	if waited := time.Since(began); waited < 250*time.Millisecond || waited > 5*time.Second {
		t.Errorf("the write waited %s for the other program; it is given %s", waited, writerWait)
	}
	// A preview writes nothing and waits its turn all the same: it reads
	// what it would write over.
	if _, err := s.Preview(ctx, "Invoice", "", sampleValues(), "", As(alice)); !errors.As(err, &e) || e.Code != CodeStorage {
		t.Errorf("a preview beside another program's write: %v", err)
	}

	// The other program is done: the write that waits gets its turn.
	writerWait = 10 * time.Second
	done := make(chan error, 1)
	go func() {
		_, err := s.Create(ctx, "Invoice", sampleValues(), As(alice))
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("the write did not wait for the other program: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := theirs.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the write after the other program's: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the write still waits after the other program is done")
	}
	if docs, err := s.Query(ctx, Filter{Class: "Invoice"}); err != nil || len(docs) != 1 {
		t.Errorf("after the two writes: %d documents, %v", len(docs), err)
	}
}

// On Postgres a commit is on disk before it is confirmed, unless the
// program that makes the database says otherwise (ADR-0104, item 1):
// a new database is FULL, where one on SQLite is NORMAL, and the fast
// way is a choice made with the database, as FULL is on SQLite.
func TestPostgres_HowSureACommitIs(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	ctx := context.Background()
	s, path := openStore(t, Options{})
	if s.Synchronous() != "FULL" {
		t.Errorf("a new database on Postgres is %s", s.Synchronous())
	}
	s.Close()
	if _, err := Open(path, Options{Synchronous: "NORMAL"}); code(err) != CodeBadValue {
		t.Errorf("opening it again as another: %v", err)
	}
	fast, _ := openStore(t, Options{Synchronous: "normal"})
	var told string
	if err := fast.writer.QueryRowContext(ctx, "SHOW synchronous_commit").Scan(&told); err != nil || fast.Synchronous() != "NORMAL" || told != "off" {
		t.Errorf("a database made the fast way is %s, and its writer has synchronous_commit %s: %v", fast.Synchronous(), told, err)
	}
}

// A database on Postgres that is made is not made again when it is
// opened (ADR-0104, item 49): the opening rewrites no row of the list
// of what the schema holds, where it rewrote every one of them, and
// its engine's tables are still all there.
func TestPostgres_AnOpeningMakesNothingAgain(t *testing.T) {
	if testPath == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
	s, path := openStore(t, Options{})
	defineInvoice(t, s)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	db := behind(t, path)
	defer db.Close()
	// Postgres marks every row with the transaction that wrote it.
	written := func() (mark string, rows int) {
		t.Helper()
		if err := db.QueryRow(`SELECT md5(string_agg(type || ' ' || name || ' ' || xmin::text, ',' ORDER BY type, name)), count(*) FROM fado_objects`).Scan(&mark, &rows); err != nil {
			t.Fatal(err)
		}
		return mark, rows
	}
	before, rows := written()
	if rows < 40 {
		t.Fatalf("the schema lists %d things, fewer than the engine's own tables", rows)
	}
	for i := 0; i < 2; i++ {
		again, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := again.Create(context.Background(), "Invoice", sampleValues(), As(alice)); err != nil {
			t.Errorf("a commit after the opening: %v", err)
		}
		if err := again.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if after, _ := written(); after != before {
		t.Error("an opening of a database that was made wrote the list of what its schema holds again")
	}
}
