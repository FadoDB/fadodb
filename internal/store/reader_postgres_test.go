package store

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// onPostgres skips a test of what only the store on Postgres has when
// the tests run on SQLite; postgres/storetests runs it (ADR-0104).
func onPostgres(t testing.TB) {
	t.Helper()
	if testPath == nil || testReader == nil {
		t.Skip("a test of the store on Postgres, run by postgres/storetests")
	}
}

// Without a reader the endpoint answers that it is not set up, and
// says how; everything else works. A reader named later reads the
// views that were there before it (ADR-0104, items 33 and 34).
func TestSQLReader_NotNamedAndNamedLater(t *testing.T) {
	onPostgres(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "test.fado")
	named := testReader
	testReader = nil
	defer func() { testReader = named }()
	s, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	seedInvoices(t, s)
	_, err = s.SQL(ctx, `SELECT count(*) FROM "Invoice"`, nil, asSetup)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNotSupported || !strings.Contains(e.Hint, "SQLReader") {
		t.Errorf("the endpoint without a reader: %v", err)
	}
	if docs, err := s.Query(ctx, Filter{Class: "Invoice"}); err != nil || len(docs) != 4 {
		t.Errorf("a query without a reader: %v %d", err, len(docs))
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	testReader = named
	s, err = Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if rows, err := s.SQL(ctx, `SELECT count(*) FROM "Invoice"`, nil, asSetup); err != nil || rows.Rows[0][0] != int64(4) {
		t.Errorf("a reader named later: %v %s", err, dump(rows))
	}
	if rows, err := s.SQL(ctx, `SELECT count(*) FROM "Invoice_history"`, nil, asSetup); err != nil || len(rows.Rows) != 1 {
		t.Errorf("a reader named later, the history: %v %s", err, dump(rows))
	}
}

// A user that may do more than read, an address of another database
// and an address that names another schema are refused when the
// database is opened, and the refusal shows no password (ADR-0104,
// items 35 and 36).
func TestSQLReader_RefusedWhenTheDatabaseIsOpened(t *testing.T) {
	onPostgres(t)
	path := filepath.Join(t.TempDir(), "test.fado")
	own := testPath(path)
	u, err := url.Parse(own)
	if err != nil {
		t.Fatal(err)
	}
	password, _ := u.User.Password()
	refused := func(what, reader, want string) {
		t.Helper()
		s, err := Open(path, Options{SQLReader: reader})
		if err == nil {
			s.Close()
			t.Errorf("%s: the database opened", what)
			return
		}
		var e *Error
		if !errors.As(err, &e) || e.Code != CodeBadValue || !strings.Contains(e.Message, want) {
			t.Errorf("%s: %v", what, err)
		}
		// A password stands in an address between a colon and an @.
		for _, secret := range []string{":" + password + "@", ":reader@"} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the refusal shows a password: %v", what, err)
			}
		}
	}
	// The engine's own address, given a second time.
	refused("the engine's own user", own, "not one the engine takes")

	other, err := url.Parse(testReader())
	if err != nil {
		t.Fatal(err)
	}
	other.Path = "/postgres"
	refused("another database", other.String(), "another database than the engine's")

	elsewhere, _ := url.Parse(testReader())
	q := elsewhere.Query()
	q.Set("schema", "another")
	elsewhere.RawQuery = q.Encode()
	refused("another schema", elsewhere.String(), "names the schema another")

	refused("no address of Postgres", "/var/lib/reader.fado", "no postgres:// URL")

	// And after all that the database opens, with the reader it has.
	s, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}

// A name without quotes is read in small letters by Postgres. The
// endpoint says how the view is written (ADR-0104, item 38).
func TestSQLReader_SaysHowAViewIsWritten(t *testing.T) {
	onPostgres(t)
	s, _ := openStore(t, Options{})
	seedInvoices(t, s)
	_, err := s.SQL(context.Background(), `SELECT count(*) FROM Invoice_history`, nil, asSetup)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeBadValue || !strings.Contains(e.Hint, `write "Invoice_history"`) {
		t.Errorf("a view named without quotes: %v", err)
	}
	// An argument that is not of the kind its place takes is the
	// caller's to mend, and the endpoint goes on.
	if _, err := s.SQL(context.Background(), `SELECT count(*) FROM "Invoice" WHERE priority > ?`, []any{"high"}, asSetup); !errors.As(err, &e) || e.Code != CodeBadValue {
		t.Errorf("a text where a number goes: %v", err)
	}
	if rows, err := s.SQL(context.Background(), `SELECT count(*) FROM "Invoice" WHERE priority > ?`, []any{2}, asSetup); err != nil || len(rows.Rows) != 1 {
		t.Errorf("the statement after it: %v", err)
	}
	// A name that is no view gets no such hint.
	if _, err := s.SQL(context.Background(), `SELECT count(*) FROM nowhere`, nil, asSetup); !errors.As(err, &e) || e.Code != CodeBadValue || e.Hint != "" {
		t.Errorf("a name that is no view: %v", err)
	}
}

// A reader that is given a right too many while the database is open
// closes the endpoint at its next connection, and the endpoint opens
// again when the right is taken back (ADR-0104, item 35).
func TestSQLReader_ARightTooManyClosesTheEndpoint(t *testing.T) {
	onPostgres(t)
	ctx := context.Background()
	s, path := openStore(t, Options{})
	seedInvoices(t, s)
	if _, err := s.SQL(ctx, `SELECT count(*) FROM "Invoice"`, nil, asSetup); err != nil {
		t.Fatal(err)
	}
	db := behind(t, path)
	defer db.Close()
	if _, err := db.Exec(`GRANT SELECT ON events TO ` + quote(s.sqlReader)); err != nil {
		t.Fatal(err)
	}
	// A connection is looked at when it is made: the one the endpoint
	// holds is let go, as a quiet endpoint lets it go.
	s.readerDB.SetConnMaxLifetime(time.Nanosecond)
	_, err := s.SQL(ctx, `SELECT count(*) FROM events`, nil, asSetup)
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeNotSupported || !strings.Contains(e.Message, "has a right on the engine's table events") {
		t.Errorf("a reader that may read the events: %v", err)
	}
	if _, err := db.Exec(`REVOKE SELECT ON events FROM ` + quote(s.sqlReader)); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.SQL(ctx, `SELECT count(*) FROM "Invoice"`, nil, asSetup); err != nil || rows.Rows[0][0] != int64(4) {
		t.Errorf("after the right is taken back: %v %s", err, dump(rows))
	}
}

// On SQLite the endpoint needs no user, and naming one is an error.
func TestSQLReader_IsForPostgres(t *testing.T) {
	onSQLite(t)
	path := filepath.Join(t.TempDir(), "test.fado")
	s, err := Open(path, Options{SQLReader: "postgres://reader@localhost/acme"})
	if err == nil {
		s.Close()
	}
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeBadValue {
		t.Errorf("a reader named for an SQLite file: %v", err)
	}
	// And no file was made for a database that did not open.
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the file of a database that was refused: %v", err)
	}
}
