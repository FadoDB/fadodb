package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgconn/ctxwatch"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"

	"github.com/FadoDB/fadodb/internal/formula"
)

// DriverName is the name the store's driver for Postgres is registered
// under with database/sql. The engine opens a database whose address
// is a postgres:// URL through it, in a program that imports this
// package; the core imports no driver but SQLite's (ADR-0002).
const DriverName = "fadodb-postgres"

// DefaultSchema is the schema a database lives in when its address
// names none.
const DefaultSchema = "fadodb"

func init() {
	sql.Register(DriverName, storeDriver{})
	// The formulas' dialect for Postgres travels with the driver: a
	// program without this package carries neither.
	formula.HandPostgres(func() formula.Dialect { return formula.NewPostgres() })
}

// storeDriver opens the database of a store (ADR-0104, item 6): the
// address is a postgres:// URL, and its parameter schema names the
// schema of the Postgres database that the FadoDB database is. The
// schema is made when it is not there, as SQLite makes a file.
type storeDriver struct{}

func (storeDriver) Open(address string) (driver.Conn, error) {
	c, err := storeDriver{}.OpenConnector(address)
	if err != nil {
		return nil, err
	}
	return c.Connect(context.Background())
}

func (storeDriver) OpenConnector(address string) (driver.Connector, error) {
	u, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("postgres: the address is no URL")
	}
	q := u.Query()
	schema := q.Get("schema")
	q.Del("schema")
	// The engine asks whether a database is there before it opens one
	// (ADR-0059, item 1), and looking makes nothing.
	looks := q.Get(lookParam) != ""
	q.Del(lookParam)
	u.RawQuery = q.Encode()
	if schema == "" {
		schema = DefaultSchema
	}
	cfg, err := pgx.ParseConfig(u.String())
	if err != nil {
		// pgx's message may hold the address, and the address a password.
		return nil, fmt.Errorf("postgres: the address is not one Postgres takes")
	}
	cfg.RuntimeParams["search_path"] = quoteIdent(schema)
	tuned(cfg)
	c := &storeConnector{connector: connector{stdlib.GetConnector(*cfg)}, schema: schema}
	if looks {
		c.once.Do(func() {})
	}
	return c, nil
}

// lookParam, in an address, says that its connections only look: the
// schema is not made when it is not there.
const lookParam = "fadodb_look"

// storeConnector makes the connections of a store, and the schema with
// the first of them.
type storeConnector struct {
	connector
	schema string
	once   sync.Once
	err    error
}

func (c *storeConnector) Driver() driver.Driver { return storeDriver{} }

func (c *storeConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	c.once.Do(func() {
		_, c.err = conn.(driver.ExecerContext).ExecContext(ctx, "CREATE SCHEMA IF NOT EXISTS "+quoteIdent(c.schema), nil)
	})
	if c.err != nil {
		conn.Close()
		return nil, c.err
	}
	return conn, nil
}

// Open opens the Postgres database at the address, a URL as
// postgres://user:password@host:port/database or the key=value form
// Postgres's own programs take. A schema, when one is given, is where
// the connections look for their tables and functions and make them:
// their search path is that schema alone. No connection is made until
// the handle is first used, as with sql.Open.
func Open(address, schema string) (*sql.DB, error) {
	cfg, err := pgx.ParseConfig(address)
	if err != nil {
		return nil, fmt.Errorf("postgres: the address: %w", err)
	}
	if schema != "" {
		cfg.RuntimeParams["search_path"] = quoteIdent(schema)
	}
	tuned(cfg)
	return sql.OpenDB(connector{stdlib.GetConnector(*cfg)}), nil
}

// stopWait is how long a statement whose caller left is given to stop
// in Postgres before its connection is closed instead.
const stopWait = 5 * time.Second

// tuned sets what every connection of the engine has (ADR-0104, items
// 41 and 42).
//
// A statement is described each time it is sent, and nothing of it is
// kept by its text. pgx keeps, unless told otherwise, the kinds of a
// statement's parameters under the statement's text, for every
// connection. The engine gives a table another shape while it runs: the
// same INSERT then went out with the kinds of the columns that were,
// and a text was refused where a whole number had been. The statements
// the engine sends over and over it prepares itself, and closes when
// the class or the table they read is defined again.
//
// A statement whose caller leaves is stopped in Postgres, and its
// connection stays. pgx's own way is to close the connection, which is
// right for a program that has a pool of them and wrong for the store,
// which writes through one connection for as long as it is open.
func tuned(cfg *pgx.ConnConfig) {
	cfg.DefaultQueryExecMode = pgx.QueryExecModeDescribeExec
	cfg.BuildContextWatcherHandler = func(pc *pgconn.PgConn) ctxwatch.Handler {
		return &pgconn.CancelRequestContextWatcherHandler{Conn: pc, DeadlineDelay: stopWait}
	}
}

// left answers the error of a context that has ended, before a
// statement is sent on it. pgx answers such a statement as one that
// may be tried again on another connection, and database/sql then
// closes the connection it was sent on: the store lost its writer's
// connection, and every write after it, to one caller that had left.
//
// A statement that ends a transaction is sent all the same: a caller
// that left must not leave a transaction open behind it.
func left(ctx context.Context, query string) (context.Context, error) {
	err := ended(ctx)
	if err == nil {
		return ctx, nil
	}
	if len(query) >= 8 && strings.EqualFold(query[:8], "ROLLBACK") {
		return context.WithoutCancel(ctx), nil
	}
	return ctx, err
}

// stays answers what database/sql is told of a statement that failed.
// pgx looks at the context of a statement once more before it sends
// it, after the driver has (left). A caller that leaves between the
// two looks is answered by pgx as a statement to try on another
// connection, and database/sql closes the connection it was sent on:
// the store lost its writer's connection there too, to a caller that
// left in that instant. The statement was not sent and the connection
// is whole, so the answer is that the caller left.
func (c *conn) stays(ctx context.Context, err error) error {
	if errors.Is(err, driver.ErrBadConn) && !c.pc.IsClosed() {
		if gone := ended(ctx); gone != nil {
			return gone
		}
	}
	return err
}

// ended answers the error of a context that has ended, and nil for one
// that goes on. It asks the context's Done, as pgx and database/sql
// do, and asks Err only of one that is done.
func ended(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
		return nil
	}
}

func quoteIdent(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}

// connector makes the connections of a handle: pgx's, each behind the
// spelling of parameters.
type connector struct{ driver.Connector }

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	inner, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return &conn{Conn: inner, pc: inner.(*stdlib.Conn).Conn()}, nil
}

func (c connector) Driver() driver.Driver { return c.Connector.Driver() }

// conn is one connection. What database/sql asks of a connection
// beyond the three methods every driver has, it asks by a type
// assertion, so each of those is passed on by name.
type conn struct {
	driver.Conn
	pc *pgx.Conn
	// prepared counts the statements prepared on the connection, for
	// their names.
	prepared int
	// What the writer of a store keeps to send together (gather.go).
	gather bool
	commit string
	kept   []kept
}

// PrepareContext takes a statement to be prepared. It is prepared in
// Postgres when it is first run (ready), under a name of the driver's
// own, and run by that name from then on, in one trip, alone or among
// the statements a writer sends together.
//
// A database that is opened prepares more than eighty statements, and
// each was a trip to the server before the first command could be
// taken; most of them are not run in the first minute (ADR-0104, item
// 49).
func (c *conn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	if _, err := left(ctx, query); err != nil {
		return nil, err
	}
	return &stmt{c: c, s: spell(query)}, nil
}

func (c *conn) Prepare(query string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), query)
}

func (c *conn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	ctx, err := left(ctx, query)
	if err != nil {
		return nil, err
	}
	if c.gather {
		switch query {
		case "COMMIT":
			// With what was kept, in the same trip.
			if err := c.send(ctx, true); err != nil {
				return nil, err
			}
			return driver.RowsAffected(0), nil
		case "ROLLBACK":
			// What was kept is not sent to be taken back.
			c.drop()
		}
	}
	if err := c.send(ctx, false); err != nil {
		return nil, err
	}
	s := spell(query)
	args, err = s.order(args)
	if err != nil {
		return nil, err
	}
	done, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, s.text, args)
	return done, c.stays(ctx, err)
}

func (c *conn) QueryContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Rows, error) {
	ctx, err := left(ctx, query)
	if err != nil {
		return nil, err
	}
	if err := c.send(ctx, false); err != nil {
		return nil, err
	}
	s := spell(query)
	args, err = s.order(args)
	if err != nil {
		return nil, err
	}
	found, err := c.Conn.(driver.QueryerContext).QueryContext(ctx, s.text, args)
	if err != nil {
		return nil, c.stays(ctx, err)
	}
	return rows{found}, nil
}

func (c *conn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	if err := ended(ctx); err != nil {
		return nil, err
	}
	if err := c.send(ctx, false); err != nil {
		return nil, err
	}
	tx, err := c.Conn.(driver.ConnBeginTx).BeginTx(ctx, o)
	return tx, c.stays(ctx, err)
}

func (c *conn) Ping(ctx context.Context) error {
	if err := c.send(ctx, false); err != nil {
		return err
	}
	return c.Conn.(driver.Pinger).Ping(ctx)
}

// CheckNamedValue takes every argument as it is, a named one too: pgx
// converts the values, and order has put them in their places.
func (c *conn) CheckNamedValue(*driver.NamedValue) error { return nil }

func (c *conn) ResetSession(ctx context.Context) error {
	if r, ok := c.Conn.(driver.SessionResetter); ok {
		return r.ResetSession(ctx)
	}
	return nil
}

func (c *conn) IsValid() bool {
	if v, ok := c.Conn.(driver.Validator); ok {
		return v.IsValid()
	}
	return true
}

// stmt is a prepared statement: its name in Postgres, once it has
// one, and the order its arguments go in.
type stmt struct {
	c *conn
	// name is "" until the statement is first run.
	name string
	s    *spelled
	// answers says that the statement answers rows, and plain that
	// every column of them is of a kind the driver hands on itself
	// (askWithKept).
	answers, plain bool
}

// ready prepares the statement in Postgres, the first time it is run.
// What the connection keeps is not sent for it: preparing reads no
// row.
func (s *stmt) ready(ctx context.Context) error {
	if s.name != "" {
		return nil
	}
	c := s.c
	c.prepared++
	name := "fado_" + strconv.Itoa(c.prepared)
	sd, err := c.pc.Prepare(ctx, name, s.s.text)
	if err != nil {
		return err
	}
	s.name, s.answers, s.plain = name, len(sd.Fields) > 0, true
	for _, f := range sd.Fields {
		if !plainKinds[f.DataTypeOID] {
			s.plain = false
		}
	}
	return nil
}

// closeWait is how long the closing of a statement may take.
const closeWait = 5 * time.Second

func (s *stmt) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	if s.name == "" {
		return nil
	}
	// What was kept may be of this statement, and is sent before it
	// goes; what that says is told by the statement that follows.
	_ = s.c.send(ctx, false)
	if s.c.pc.IsClosed() {
		return nil
	}
	return s.c.pc.Deallocate(ctx, s.name)
}

// NumInput says the number of arguments is not known beforehand: a
// named argument the statement does not use may be given, and is left
// out.
func (s *stmt) NumInput() int { return -1 }

func (s *stmt) Exec([]driver.Value) (driver.Result, error) {
	return nil, errors.New("postgres: a statement is run with its context")
}

func (s *stmt) Query([]driver.Value) (driver.Rows, error) {
	return nil, errors.New("postgres: a statement is run with its context")
}

func (s *stmt) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	if err := ended(ctx); err != nil {
		return nil, err
	}
	args, err := s.s.order(args)
	if err != nil {
		return nil, err
	}
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	c := s.c
	if c.gathers() && !s.answers {
		kept := c.keep(s.name, args)
		// A transaction that writes very much, a table of a million
		// rows brought in, sends what is kept as it goes: what is kept
		// is a copy of the caller's values, and is not to grow with
		// the transaction.
		if len(c.kept) >= keptMost {
			if err := c.send(ctx, false); err != nil {
				return nil, err
			}
		}
		return kept, nil
	}
	if err := c.send(ctx, false); err != nil {
		return nil, err
	}
	done, err := c.Conn.(driver.ExecerContext).ExecContext(ctx, s.name, args)
	return done, c.stays(ctx, err)
}

func (s *stmt) QueryContext(ctx context.Context, args []driver.NamedValue) (driver.Rows, error) {
	if err := ended(ctx); err != nil {
		return nil, err
	}
	args, err := s.s.order(args)
	if err != nil {
		return nil, err
	}
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	// What the connection keeps goes in the trip of this question,
	// before it, where the driver can hand on its answer itself.
	if len(s.c.kept) > 0 && s.plain {
		return s.c.askWithKept(ctx, s.name, args)
	}
	if err := s.c.send(ctx, false); err != nil {
		return nil, err
	}
	found, err := s.c.Conn.(driver.QueryerContext).QueryContext(ctx, s.name, args)
	if err != nil {
		return nil, s.c.stays(ctx, err)
	}
	return rows{found}, nil
}

// The engine hands a database a whole number for a truth, for a count
// and for a moment alike, and SQLite keeps it in a column of any kind.
// Postgres wants the value of the column's type. So a whole number and
// a number go to pgx as values that can say what they are as each
// type, and pgx takes the one the parameter is of: a 1 is true for a
// boolean, 1 for a bigint and "1" for a text.

type whole int64

func (v whole) Int64Value() (pgtype.Int8, error) {
	return pgtype.Int8{Int64: int64(v), Valid: true}, nil
}
func (v whole) BoolValue() (pgtype.Bool, error) { return pgtype.Bool{Bool: v != 0, Valid: true}, nil }
func (v whole) TextValue() (pgtype.Text, error) {
	return pgtype.Text{String: strconv.FormatInt(int64(v), 10), Valid: true}, nil
}

type number float64

func (v number) Float64Value() (pgtype.Float8, error) {
	return pgtype.Float8{Float64: float64(v), Valid: true}, nil
}

func (v number) Int64Value() (pgtype.Int8, error) {
	if float64(int64(v)) != float64(v) {
		return pgtype.Int8{}, fmt.Errorf("postgres: %v is no whole number", float64(v))
	}
	return pgtype.Int8{Int64: int64(v), Valid: true}, nil
}

func (v number) BoolValue() (pgtype.Bool, error) { return pgtype.Bool{Bool: v != 0, Valid: true}, nil }
func (v number) TextValue() (pgtype.Text, error) {
	return pgtype.Text{String: strconv.FormatFloat(float64(v), 'g', -1, 64), Valid: true}, nil
}

// given is a value as pgx is handed it.
func given(v driver.Value) driver.Value {
	switch x := v.(type) {
	case int64:
		return whole(x)
	case float64:
		return number(x)
	case bool:
		if x {
			return whole(1)
		}
		return whole(0)
	}
	return v
}

// rows gives the engine a truth as SQLite gives it, 1 or 0, so that
// one reading of a row serves both databases.
type rows struct{ driver.Rows }

func (r rows) Next(dest []driver.Value) error {
	if err := r.Rows.Next(dest); err != nil {
		return err
	}
	for i, v := range dest {
		if b, ok := v.(bool); ok {
			if b {
				dest[i] = int64(1)
			} else {
				dest[i] = int64(0)
			}
		}
	}
	return nil
}
