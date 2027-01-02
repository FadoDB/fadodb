package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
)

// The read-only SQL endpoint on Postgres (ADR-0104, items 33 to 40).
//
// On SQLite the endpoint is guarded by SQLite's own guard, which shows
// the engine every table and function a statement touches before it
// runs (ADR-0038, item 5). Postgres has no such look. What it has is
// users, each with rights of its own. So on Postgres the endpoint
// connects as a second user, the reader, whom the operator makes and
// names to the engine in an address of its own (Options.SQLReader).
// The engine lets the reader read each view as it makes it; the reader
// has no right on the engine's own tables, and Postgres refuses them,
// whatever a statement says.

// postgresReaderDriver is the name the driver of the reader registers
// itself under, in the module postgres/ with the store's.
const postgresReaderDriver = "fadodb-postgres-reader"

// testReader, when a test sets it, gives the address of the reader for
// a database a test opens without naming one: the store's tests of the
// endpoint run on Postgres through it (ADR-0104, item 8).
var testReader func() string

// openReader connects the reader of the endpoint and gives it its
// rights, when the database is opened. A reader that may do more than
// read the views, and one whose address is another database than the
// engine's, is refused here, so that the operator hears of it when the
// program starts and not when the first analyst asks.
func (s *Store) openReader(ctx context.Context, address string) error {
	if !s.be.postgres {
		// Naming a reader for an SQLite file was refused before the file
		// was touched (open).
		return nil
	}
	if address == "" && testReader != nil {
		address = testReader()
	}
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || !backendOf(address).postgres {
		// Not the address itself: it may hold a password.
		return hintf(CodeBadValue, "", "the address of the SQL reader is no postgres:// URL", "name it as the database is named: postgres://user:password@host:port/database")
	}
	var schema, database string
	var started int64
	const where = "SELECT current_database()::text, (extract(epoch FROM pg_postmaster_start_time()) * 1000000)::bigint"
	if err := s.writer.QueryRowContext(ctx, "SELECT current_schema()::text").Scan(&schema); err != nil {
		return storageErr("read the schema", err)
	}
	if err := s.writer.QueryRowContext(ctx, where).Scan(&database, &started); err != nil {
		return storageErr("read the database's name", err)
	}
	q := u.Query()
	if named := q.Get("schema"); named != "" && named != schema {
		return hintf(CodeBadValue, "", fmt.Sprintf("the address of the SQL reader names the schema %s, and the database is in the schema %s", named, schema), "leave the schema out of the reader's address: it reads the database's")
	}
	q.Set("schema", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open(postgresReaderDriver, u.String())
	if err != nil {
		return storageErr("open the SQL reader", err)
	}
	// One statement at a time, as on SQLite; and a quiet endpoint holds
	// no connection, so that the next one is looked at again.
	db.SetMaxOpenConns(1)
	db.SetConnMaxIdleTime(readerIdle)
	var name, itsDatabase string
	var itsStart int64
	if err := db.QueryRowContext(ctx, "SELECT current_user::text, "+strings.TrimPrefix(where, "SELECT ")).Scan(&name, &itsDatabase, &itsStart); err != nil {
		db.Close()
		var unfit interface{ Unfit() string }
		if errors.As(err, &unfit) {
			return hintf(CodeBadValue, "", "the SQL reader is not one the engine takes: "+unfit.Unfit(), "name a user of Postgres that may sign in and has no other right; the engine lets it read the views")
		}
		return storageErr("connect the SQL reader", err)
	}
	if itsDatabase != database || itsStart != started {
		db.Close()
		return hintf(CodeBadValue, "", "the address of the SQL reader is of another database than the engine's", "name the same server and database as the database's address, with the reader's user and password")
	}
	s.readerDB, s.sqlReader = db, name
	if err := s.keepReaderRights(ctx, schema); err != nil {
		db.Close()
		s.readerDB, s.sqlReader = nil, ""
		return err
	}
	return nil
}

// keepReaderRights lets the reader use the schema and read every view
// the database has. A database whose reader has them is not written
// to. The views made from here on get the right as they are made
// (makes).
func (s *Store) keepReaderRights(ctx context.Context, schema string) error {
	var usage bool
	if err := s.writer.QueryRowContext(ctx, "SELECT has_schema_privilege(?::name, current_schema()::text, 'USAGE')", s.sqlReader).Scan(&usage); err != nil {
		return storageErr("read the reader's rights", err)
	}
	rows, err := s.writer.QueryContext(ctx, "SELECT name FROM fado_objects WHERE type = 'view' AND NOT has_table_privilege(?::name, quote_ident(name), 'SELECT') ORDER BY name", s.sqlReader)
	if err != nil {
		return storageErr("read the reader's rights", err)
	}
	var views []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			rows.Close()
			return storageErr("read the reader's rights", err)
		}
		views = append(views, quote(v))
	}
	if err := rows.Close(); err != nil {
		return storageErr("read the reader's rights", err)
	}
	var grant []string
	if !usage {
		grant = append(grant, "GRANT USAGE ON SCHEMA "+quote(schema)+" TO "+quote(s.sqlReader))
	}
	if len(views) > 0 {
		grant = append(grant, "GRANT SELECT ON "+strings.Join(views, ", ")+" TO "+quote(s.sqlReader))
	}
	if len(grant) == 0 {
		return nil
	}
	if _, err := s.writer.ExecContext(ctx, strings.Join(grant, "; ")); err != nil {
		return storageErr("give the reader its rights", err)
	}
	// Postgres does not refuse a right its giver may not give: it warns
	// and gives nothing. So what the reader has now is asked.
	if err := s.writer.QueryRowContext(ctx, "SELECT has_schema_privilege(?::name, current_schema()::text, 'USAGE')", s.sqlReader).Scan(&usage); err != nil {
		return storageErr("read the reader's rights", err)
	}
	if !usage {
		return hintf(CodeBadValue, "", "the engine's user may not let the SQL reader into the schema "+schema, "the schema belongs to another user: let the reader in yourself, GRANT USAGE ON SCHEMA "+quote(schema)+" TO "+quote(s.sqlReader))
	}
	return nil
}

// letRead gives the reader the right to read a view the statement
// makes, in the transaction that makes it.
func (s *Store) letRead(ctx context.Context, on execer, stmt string) error {
	if s.sqlReader == "" || !strings.HasPrefix(stmt, "CREATE VIEW ") {
		return nil
	}
	words := strings.Fields(stmt)
	if len(words) < 3 {
		return nil
	}
	_, err := on.ExecContext(ctx, "GRANT SELECT ON "+quote(objectName(words[2]))+" TO "+quote(s.sqlReader))
	return err
}

// postgresSQLHint says what the endpoint runs on Postgres.
const postgresSQLHint = "the endpoint runs one statement that answers rows, over the views; the engine's own tables and every write are refused"

// readerErr turns Postgres's refusal of a caller's statement into the
// store's. What Postgres refuses the reader for want of a right, and
// what the reader's connection refuses to run, is not_allowed; a
// statement that is wrong is bad_value with Postgres's words, and so
// is an argument that is not of the kind its place takes; and a
// failure that is not the statement's, a connection that broke or a
// server that is full, is the storage's.
func (s *Store) readerErr(err error) error {
	var unfit interface{ Unfit() string }
	if errors.As(err, &unfit) {
		return hintf(CodeNotSupported, "", "the read-only SQL endpoint is closed: "+unfit.Unfit(), "take that right from the user in Postgres, or name another user as the reader")
	}
	var refused interface{ Refused() string }
	if errors.As(err, &refused) {
		return hintf(CodeNotAllowed, "", "the statement is not allowed: "+refused.Refused(), postgresSQLHint)
	}
	var mistaken interface{ Mistaken() string }
	if errors.As(err, &mistaken) {
		return &Error{Code: CodeBadValue, Message: mistaken.Mistaken()}
	}
	var st interface{ SQLState() string }
	if !errors.As(err, &st) {
		return storageErr("run the statement", err)
	}
	state, msg := st.SQLState(), err.Error()
	switch {
	case state == "42501" || state == "25006":
		return hintf(CodeNotAllowed, "", "the statement is not allowed: "+msg, postgresSQLHint)
	case state == "42P01":
		// A name without quotes is read in small letters by Postgres,
		// and the views have the names of their classes.
		if _, name, found := strings.Cut(msg, `relation "`); found {
			name, _, _ = strings.Cut(name, `"`)
			if view := s.viewNamed(name); view != "" && view != name {
				return hintf(CodeBadValue, "", msg, "on Postgres a name without quotes is read in small letters: write "+quote(view))
			}
		}
	case state == "42703":
		return hintf(CodeBadValue, "", msg, "on Postgres a name without quotes is read in small letters: a name with a capital letter is written in quotes")
	}
	switch state[:min(2, len(state))] {
	case "08", "28", "53", "57", "58", "XX", "F0":
		return storageErr("run the statement", err)
	}
	return &Error{Code: CodeBadValue, Message: msg}
}

// viewNamed finds the view a caller's statement may read whose name is
// the given one without regard to the case of its letters, and answers
// it as it is written; "" where there is none.
func (s *Store) viewNamed(name string) string {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	for _, c := range s.classes {
		for _, v := range c.viewNames() {
			if strings.EqualFold(v, name) {
				return v
			}
		}
	}
	for _, t := range s.tables {
		if v := model.ViewName(t.def.Name); strings.EqualFold(v, name) {
			return v
		}
	}
	return ""
}
