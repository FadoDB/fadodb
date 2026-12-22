package store

import (
	"context"
	"fmt"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
)

// Removing rows (ADR-0082); a table is removed in remove.go. The owner, 2026-11-23,
// with test rows and two test tables on his demo that no call could take
// away: "Removing rows and tables."

// DeleteRows removes the rows of a table that have the keys given, in one
// transaction (ADR-0082, item 1). Each key is an object with a value for
// every column of the table's key and for no other; a key the table does
// not have removes nothing. It asks the table's write rule, as an import
// does, and a content administrator's delete past it is written down in
// the log of reads, in the same transaction. It returns how many rows it
// removed, and drops the table's rows in memory, as an import does.
func (s *Store) DeleteRows(ctx context.Context, name string, keys []Values, opts ...Option) (int, error) {
	t, e := s.table(name)
	if e != nil {
		return 0, e
	}
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return 0, e
	}
	if err := refuseAt(o, "row delete"); err != nil {
		return 0, err
	}
	if t.system {
		return 0, systemWrite(t, "deletes its rows")
	}
	past, e := s.tableRefusal(t, true, o, s.clock(o))
	if e != nil {
		return 0, e
	}
	// Every key is read before anything is removed: one that does not
	// name the key whole, or names another column, refuses them all.
	fields := t.keyFields(true)
	vals := make([]formula.Value, len(t.leaves))
	where := make([]string, len(t.def.Key))
	for i, k := range t.def.Key {
		where[i] = quote(t.leaves[t.leafIndex[strings.ToUpper(k)]].column) + " = ?"
	}
	args := make([][]any, len(keys))
	for i, key := range keys {
		for j := range vals {
			vals[j] = formula.Blank()
		}
		if err := setFields(vals, t.leafIndex, "", fields, key, s.limits); err != nil {
			err.Variable = fmt.Sprintf("%s[%d].%s", t.def.Name, i, err.Variable)
			if err.Code == CodeUnknownVariable {
				err.Message += "; a key names the columns of the table's key, and no other"
			}
			return 0, err
		}
		for _, k := range t.def.Key {
			li := t.leafIndex[strings.ToUpper(k)]
			if vals[li].IsBlank() {
				return 0, errf(CodeRequired, fmt.Sprintf("%s[%d].%s", t.def.Name, i, k), "a key names every column of the table's key")
			}
			args[i] = append(args[i], encode(nil, t.leaves[li], vals[li])[0])
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return 0, errf(CodeClosed, "", "the store is closed")
	}
	w := s.writer
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return 0, storageErr("begin", err)
	}
	rollback := func(err error) (int, error) {
		_ = s.rollbackWriter()
		return 0, err
	}
	// The change of the rows comes first (ADR-0099, step 3): the history
	// of a row removed ends at it. A delete that removes nothing is no
	// change, and leaves none.
	if err := s.savepoint(ctx, "fado_change"); err != nil {
		return rollback(storageErr("begin", err))
	}
	if err := s.tableChange(ctx, t, ChangeDelete, o.principal, s.now()); err != nil {
		return rollback(err)
	}
	stmt := "DELETE FROM " + quote(t.name) + " WHERE " + strings.Join(where, " AND ")
	removed := 0
	for i := range keys {
		res, err := w.ExecContext(ctx, stmt, args[i]...)
		if err != nil {
			return rollback(storageErr("delete a row of "+t.def.Name, err))
		}
		n, _ := res.RowsAffected()
		removed += int(n)
	}
	if removed == 0 {
		if err := s.backTo(ctx, "fado_change"); err != nil {
			return rollback(storageErr("rollback", err))
		}
	}
	if err := s.releasePoint(ctx, "fado_change"); err != nil {
		return rollback(storageErr("commit", err))
	}
	if past {
		r := &readLog{command: "delete_rows", table: t.def.Name, rules: []string{"/access/write"}, rows: int64(removed), hasRows: true, past: true}
		if err := s.insertRead(ctx, w, o, r); err != nil {
			return rollback(err)
		}
	}
	// The values that follow the table (ADR-0091), queued with the
	// removal.
	followed := 0
	if removed > 0 {
		var err error
		if followed, err = s.queueFollows(ctx, t, o.principal, o.reason, 0, s.now()); err != nil {
			return rollback(err)
		}
	}
	if err := s.endTransaction(ctx); err != nil {
		return rollback(storageErr("commit", err))
	}
	t.rowsWritten(true)
	if followed > 0 {
		s.wakeWorker()
	}
	return removed, nil
}
