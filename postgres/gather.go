package postgres

import (
	"bytes"
	"context"
	"database/sql/driver"
	"errors"
	"reflect"
	"time"

	"github.com/jackc/pgx/v5"
)

// A commit in one trip (ADR-0104, item 7).
//
// A commit of the store writes about twelve rows: the document, its
// version in the history, its lines, the event. Postgres is a trip
// away, 40 millionths of a second on one machine and more across a
// network, and twelve statements were twelve trips: the cost of a
// commit on Postgres was the trips, not the disk.
//
// The store never reads what a write of a commit answers: it asks
// neither how many rows a write changed nor whether it met a row that
// was there. So the connection the store writes through keeps the
// writes of a transaction as they are given, and sends them together:
// when a statement comes that has to see them, a read, and at the
// COMMIT, which travels with them. A commit is then three trips: the
// beginning, the reading of the document, and the writes with their
// COMMIT.
//
// No more than keptMost statements are kept: a transaction that writes
// more, a table of many rows brought in, sends them as it goes.
//
// What a kept statement would have been refused for is told by the
// statement it is sent with or before. The store takes any refusal in
// a transaction the same way: it takes the transaction back.

// kept is a statement kept for the next trip: the name it was prepared
// under, its arguments, and where its answer goes.
type kept struct {
	name string
	args []any
	late *late
}

// Gather makes the connection keep the writes of a transaction and send
// them together. The store asks it of the connection it writes
// through, once, as the database is opened.
func (c *conn) Gather(ctx context.Context) error {
	if c.gather {
		return nil
	}
	if _, err := c.pc.Prepare(ctx, commitName, "COMMIT"); err != nil {
		return err
	}
	c.gather, c.commit = true, commitName
	return nil
}

// keptMost is the most statements kept for one trip. A commit keeps a
// dozen. A transaction that writes more than this many sends them in
// trips of this many.
const keptMost = 512

// commitName is the name COMMIT is prepared under, so that it goes in
// the trip of the writes without being described first.
const commitName = "fado_commit"

// gathers says that a write given now is kept: on a connection that
// gathers, inside a transaction that stands. Outside a transaction a
// write is sent at once: it is its own commit, and its caller is told
// only what is on its way.
func (c *conn) gathers() bool {
	return c.gather && c.pc.PgConn().TxStatus() == 'T'
}

// keep keeps a statement for the next trip. Its arguments are the
// caller's, who writes the next row into the same slice, and a value
// that is bytes is the caller's buffer: both are copied.
func (c *conn) keep(name string, args []driver.NamedValue) driver.Result {
	vals := make([]any, len(args))
	for i, a := range args {
		vals[i] = own(a.Value)
	}
	l := &late{c: c}
	c.kept = append(c.kept, kept{name: name, args: vals, late: l})
	return l
}

// own is a value that stays as it is when its giver goes on.
func own(v any) any {
	switch x := v.(type) {
	case nil, string, int64, float64, bool, whole, number, time.Time:
		return v
	case []byte:
		return bytes.Clone(x)
	}
	if rv := reflect.ValueOf(v); rv.Kind() == reflect.Slice && rv.Type().Elem().Kind() == reflect.Uint8 {
		cp := reflect.MakeSlice(rv.Type(), rv.Len(), rv.Len())
		reflect.Copy(cp, rv)
		return cp.Interface()
	}
	return v
}

// errRolledBack is what a COMMIT is answered when Postgres took the
// transaction back instead: a COMMIT of a transaction that had failed
// is no error to Postgres, which answers ROLLBACK.
var errRolledBack = errors.New("postgres: the transaction was not committed: Postgres took it back")

// errDropped is the answer of a statement that was kept and never sent,
// because its transaction was taken back first.
var errDropped = errors.New("postgres: the statement was not sent: its transaction was taken back")

// send sends what was kept, in one trip, and with it a COMMIT when the
// caller is one. The first refusal is the answer; Postgres runs
// nothing after a statement it refused, the COMMIT neither.
func (c *conn) send(ctx context.Context, commit bool) error {
	if len(c.kept) == 0 && !commit {
		return nil
	}
	b := &pgx.Batch{}
	for _, k := range c.kept {
		b.Queue(k.name, k.args...)
	}
	if commit {
		b.Queue(c.commit)
	}
	br := c.pc.SendBatch(ctx, b)
	var first error
	for i := range c.kept {
		tag, err := br.Exec()
		l := c.kept[i].late
		l.done, l.rows, l.err = true, tag.RowsAffected(), err
		if err != nil && first == nil {
			first = err
		}
		c.kept[i] = kept{}
	}
	c.kept = c.kept[:0]
	if commit {
		tag, err := br.Exec()
		if err == nil && tag.String() != "COMMIT" {
			err = errRolledBack
		}
		if first == nil {
			first = err
		}
	}
	if err := br.Close(); err != nil && first == nil {
		first = err
	}
	return first
}

// drop forgets what was kept: the transaction is being taken back.
func (c *conn) drop() {
	for i := range c.kept {
		l := c.kept[i].late
		l.done, l.err = true, errDropped
		c.kept[i] = kept{}
	}
	c.kept = c.kept[:0]
}

// late is the answer of a statement that was kept. Whoever asks how
// many rows it changed has it sent first.
type late struct {
	c    *conn
	done bool
	rows int64
	err  error
}

func (l *late) LastInsertId() (int64, error) {
	return 0, errors.New("postgres: a row's number is answered by the statement, with RETURNING")
}

func (l *late) RowsAffected() (int64, error) {
	if !l.done {
		ctx, cancel := context.WithTimeout(context.Background(), closeWait)
		defer cancel()
		if err := l.c.send(ctx, false); err != nil && l.err == nil {
			return 0, err
		}
	}
	return l.rows, l.err
}
