package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"math"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

// ReaderDriverName is the name the driver of the read-only SQL endpoint
// is registered under with database/sql (ADR-0104, items 33 to 40).
//
// SQLite lets the program that embeds it look at every statement before
// it runs, and the engine's endpoint is guarded that way. Postgres has
// no such look; what it has is users, each with rights of its own. So
// on Postgres the endpoint connects as a second user, the reader, whom
// the operator makes and who may read the views of the classes and of
// the tables and nothing else: Postgres itself refuses the rest,
// whatever a statement says.
//
// The address is the reader's, a postgres:// URL, and its parameter
// schema names the schema the database is in.
const ReaderDriverName = "fadodb-postgres-reader"

func init() {
	sql.Register(ReaderDriverName, readerDriver{})
}

type readerDriver struct{}

func (readerDriver) Open(address string) (driver.Conn, error) {
	c, err := readerDriver{}.OpenConnector(address)
	if err != nil {
		return nil, err
	}
	return c.Connect(context.Background())
}

func (readerDriver) OpenConnector(address string) (driver.Connector, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("postgres: the reader's address is no URL")
	}
	q := u.Query()
	schema := q.Get("schema")
	q.Del("schema")
	u.RawQuery = q.Encode()
	if schema == "" {
		schema = DefaultSchema
	}
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		// pgx's message may hold the address, and the address a password.
		return nil, fmt.Errorf("postgres: the reader's address is not one Postgres takes")
	}
	cfg.RuntimeParams["search_path"] = quoteIdent(schema)
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	// As every connection of the engine: a caller's statement is
	// described and then run, and nothing of it is kept; one whose
	// caller leaves is stopped in Postgres, and the connection stays.
	tuned(cfg)
	return &readerConnector{inner: stdlib.GetConnector(*cfg), schema: schema}, nil
}

// readerConnector makes the reader's connections. Each is looked at
// before it is handed out: a reader that may do more than read is
// refused (fit).
type readerConnector struct {
	inner  driver.Connector
	schema string
}

func (c *readerConnector) Driver() driver.Driver { return readerDriver{} }

func (c *readerConnector) Connect(ctx context.Context) (driver.Conn, error) {
	inner, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	pc := inner.(*stdlib.Conn).Conn()
	if err := fit(ctx, pc, c.schema); err != nil {
		inner.Close()
		return nil, err
	}
	return &readerConn{inner: inner, pc: pc}, nil
}

// Unfit is why a user of Postgres is not taken as the reader of the
// read-only SQL endpoint: it may do more than read the views.
type Unfit struct{ why string }

func (e *Unfit) Error() string { return "postgres: " + e.why }

// Unfit says, in the engine's words, what the user may do that a
// reader may not.
func (e *Unfit) Unfit() string { return e.why }

// fitSQL asks, as the reader, what it may do in the schema beyond
// reading the views. Its one parameter is the schema's name.
const fitSQL = `WITH s AS (SELECT to_regnamespace(quote_ident($1::text))::oid AS oid)
SELECT current_user::text,
  COALESCE((SELECT rolsuper FROM pg_roles WHERE rolname = current_user), false),
  COALESCE((SELECT has_schema_privilege(s.oid, 'CREATE') FROM s), false),
  COALESCE((SELECT r.rolname::text FROM pg_roles r, s
     WHERE (r.oid IN (SELECT c.relowner FROM pg_class c WHERE c.relnamespace = s.oid)
            OR r.oid = (SELECT n.nspowner FROM pg_namespace n WHERE n.oid = s.oid))
       AND pg_has_role(current_user, r.oid, 'MEMBER') ORDER BY 1 LIMIT 1), ''),
  COALESCE((SELECT c.relname::text FROM pg_class c, s
     WHERE c.relnamespace = s.oid AND c.relkind IN ('r', 'p', 'm', 'f')
       AND has_table_privilege(c.oid, 'SELECT, INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER, MAINTAIN') ORDER BY 1 LIMIT 1), ''),
  COALESCE((SELECT c.relname::text FROM pg_class c, s
     WHERE c.relnamespace = s.oid AND c.relkind = 'v'
       AND has_table_privilege(c.oid, 'INSERT, UPDATE, DELETE, TRUNCATE, REFERENCES, TRIGGER, MAINTAIN') ORDER BY 1 LIMIT 1), ''),
  COALESCE((SELECT c.relname::text FROM pg_class c, s
     WHERE c.relnamespace = s.oid
       AND CASE WHEN c.relkind = 'S' THEN has_sequence_privilege(c.oid, 'USAGE, SELECT, UPDATE') END ORDER BY 1 LIMIT 1), '')`

// fit refuses a reader that may do more than read. The guard of the
// endpoint is what Postgres lets the reader do, so a reader with a
// right too many is no guard: one that is a superuser, one that is the
// user the engine's tables belong to or a member of it (it could turn
// into that user inside a statement), one that may make things in the
// schema (a function of its own would be called by the engine's
// statements), and one that has a right on a table or on a counter of
// the schema, or a right to write through a view.
func fit(ctx context.Context, pc *pgx.Conn, schema string) error {
	const beyond = "the read-only SQL endpoint reads as a user that may read the views and nothing else"
	unfit := func(format string, a ...any) error { return &Unfit{why: fmt.Sprintf(format, a...) + "; " + beyond} }
	var (
		user                        string
		super, makes                bool
		owner, table, view, counter string
	)
	err := pc.QueryRow(ctx, fitSQL, schema).Scan(&user, &super, &makes, &owner, &table, &view, &counter)
	switch {
	case err != nil:
		return fmt.Errorf("postgres: ask what the reader may do: %w", err)
	case super:
		return unfit("the user %s is a superuser of Postgres", user)
	case owner == user:
		return unfit("the user %s is the one the engine's own tables belong to", user)
	case owner != "":
		return unfit("the user %s is a member of %s, which the engine's own tables belong to", user, owner)
	case makes:
		return unfit("the user %s may make things in the schema %s", user, schema)
	case table != "":
		return unfit("the user %s has a right on the engine's table %s", user, table)
	case view != "":
		return unfit("the user %s may write through the view %s", user, view)
	case counter != "":
		return unfit("the user %s has a right on the engine's counter %s", user, counter)
	}
	return nil
}

// Refused is the refusal of a statement that the reader's connection
// does not run: one that answers no rows.
type Refused struct{ why string }

func (e *Refused) Error() string { return "postgres: " + e.why }

// Refused says why, in the engine's words.
func (e *Refused) Refused() string { return e.why }

// Mistaken is a fault of a caller's statement or of its arguments that
// Postgres was never asked about: an argument that is not of the kind
// its place takes, or more or fewer arguments than the statement has
// places.
type Mistaken struct{ why string }

func (e *Mistaken) Error() string { return "postgres: " + e.why }

// Mistaken says what is wrong, in the driver's words.
func (e *Mistaken) Mistaken() string { return e.why }

var (
	errNoRows     = &Refused{why: "the statement answers no rows"}
	errAskOnly    = &Refused{why: "the reader's connection only asks"}
	errOneAtATime = &Refused{why: "the reader's connection runs one statement at a time"}
)

// readerConn is one connection of the reader. It can only ask: one
// statement that answers rows, in a transaction that reads only and is
// rolled back when the rows are read. Nothing a statement sets lasts
// past it.
type readerConn struct {
	inner driver.Conn
	pc    *pgx.Conn
	open  bool // a statement's rows are being read
	bad   bool
}

func (c *readerConn) Prepare(string) (driver.Stmt, error) { return nil, errAskOnly }
func (c *readerConn) Begin() (driver.Tx, error)           { return nil, errAskOnly }
func (c *readerConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return nil, errAskOnly
}
func (c *readerConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	return nil, errAskOnly
}
func (c *readerConn) Close() error                             { return c.inner.Close() }
func (c *readerConn) Ping(ctx context.Context) error           { return c.inner.(driver.Pinger).Ping(ctx) }
func (c *readerConn) CheckNamedValue(*driver.NamedValue) error { return nil }
func (c *readerConn) IsValid() bool {
	if c.bad {
		return false
	}
	if v, ok := c.inner.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

func (c *readerConn) ResetSession(ctx context.Context) error {
	if c.bad {
		return driver.ErrBadConn
	}
	if r, ok := c.inner.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

// QueryContext runs a caller's statement.
//
//   - It is described before it is run. One that answers no rows is
//     refused without being run: BEGIN, COMMIT, SET, DO, PREPARE, LOCK
//     and COPY among them. Two statements in one text Postgres refuses
//     to describe.
//   - It runs in a transaction that reads only, so that a write is
//     refused even where the reader had been given a right to one.
//   - The transaction is rolled back when the rows are read, and what
//     a statement set for the session goes with it: the role, the
//     search path, the transaction's own kind.
//   - A lock a statement took for the session is let go then too. Any
//     user of a database can take any of Postgres's advisory locks,
//     the engine's among them, and would hold it for as long as the
//     connection lives.
func (c *readerConn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	if c.open {
		return nil, errOneAtATime
	}
	if err := ended(ctx); err != nil {
		return nil, err
	}
	s := rewrite(query, false)
	args, err := s.order(args)
	if err != nil {
		return nil, &Mistaken{why: strings.TrimPrefix(err.Error(), "postgres: ")}
	}
	if err := c.pc.PgConn().Exec(ctx, "BEGIN READ ONLY").Close(); err != nil {
		c.bad = true
		return nil, err
	}
	sd, err := c.pc.PgConn().Prepare(ctx, "", s.text, nil)
	if err != nil {
		c.end()
		return nil, err
	}
	if len(sd.Fields) == 0 {
		c.end()
		return nil, errNoRows
	}
	found, err := c.inner.(driver.QueryerContext).QueryContext(ctx, s.text, args)
	if err != nil {
		// A refusal that is not Postgres's, on a connection that still
		// stands, is of the arguments: the driver could not write one
		// as the kind its place takes.
		var state interface{ SQLState() string }
		if !errors.As(err, &state) && !c.pc.IsClosed() && ctx.Err() == nil {
			err = &Mistaken{why: err.Error()}
		}
		c.end()
		return nil, err
	}
	c.open = true
	r := &readerRows{Rows: found, c: c}
	if typed, ok := found.(driver.RowsColumnTypeDatabaseTypeName); ok {
		for i := range found.Columns() {
			if typed.ColumnTypeDatabaseTypeName(i) == "NUMERIC" {
				r.numeric = append(r.numeric, i)
			}
		}
	}
	return r, nil
}

// end leaves the connection as it was before the statement. One that
// cannot be brought back is not used again.
func (c *readerConn) end() {
	c.open = false
	if c.pc.IsClosed() {
		c.bad = true
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.pc.PgConn().Exec(ctx, "ROLLBACK; SELECT pg_advisory_unlock_all()").Close(); err != nil || c.pc.PgConn().TxStatus() != 'I' {
		c.bad = true
	}
}

// readerRows are the rows of a caller's statement, as Postgres gives
// them: a truth is true or false here, not 1 or 0.
//
// One kind of value is not left as the driver hands it on. The sum of
// a column of whole numbers is to Postgres a numeric, a number of any
// length, and the driver gives a numeric as its text: the total of a
// column of amounts would reach its caller as "4300". A numeric is
// given as the number it is: a whole number where it is one that fits,
// and a number otherwise, as SQLite gives a sum and an average. One
// that is no number, NaN, stays its text.
type readerRows struct {
	driver.Rows
	c       *readerConn
	numeric []int // the columns that are numerics
}

func (r *readerRows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	for _, i := range r.numeric {
		text, ok := dest[i].(string)
		if !ok {
			continue
		}
		if n, err := strconv.ParseInt(text, 10, 64); err == nil {
			dest[i] = n
		} else if f, err := strconv.ParseFloat(text, 64); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			dest[i] = f
		}
	}
	return nil
}

func (r *readerRows) Close() error {
	err := r.Rows.Close()
	r.c.end()
	return err
}
