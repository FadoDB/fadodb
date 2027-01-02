package store

import (
	"context"
	"strings"

	"github.com/FadoDB/fadodb/internal/model"
)

// asideSQL finds the views of the database's own that stand under a
// name beginning as the engine's own names do (ADR-0152). The engine
// makes no view under such a name, so every one it finds is of a class
// or a table the database held before the engine took the beginning.
const asideSQL = `SELECT name, sql FROM OBJECTS WHERE type = 'view' AND lower(name) LIKE 'fado\_%' ESCAPE '\' ORDER BY name`

// stepAside moves every such view to its second name, before the
// engine's own tables are made: a table of the engine's may have the
// first name, or get it in a later release, and a table and a view
// cannot share one (ADR-0152). The view is made again as it was made,
// word for word, under the second name, so what it shows is what it
// showed. It runs in the transaction that opens the database. A
// database that holds no such view is not written to, and one whose
// views were moved is not moved again: a second name does not match.
func (s *Store) stepAside(ctx context.Context) error {
	rows, err := s.writer.QueryContext(ctx, strings.Replace(asideSQL, "OBJECTS", s.be.objects(), 1))
	if err != nil {
		return storageErr("look for the views under the engine's names", err)
	}
	type view struct{ name, sql string }
	var found []view
	for rows.Next() {
		var v view
		if err := rows.Scan(&v.name, &v.sql); err != nil {
			rows.Close()
			return storageErr("look for the views under the engine's names", err)
		}
		if !strings.HasSuffix(v.name, model.SecondNameMark) {
			found = append(found, v)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return storageErr("look for the views under the engine's names", err)
	}
	if err := rows.Close(); err != nil {
		return storageErr("look for the views under the engine's names", err)
	}
	for _, v := range found {
		head, second := "CREATE VIEW "+quote(v.name)+" ", "CREATE VIEW "+quote(model.ViewName(v.name))+" "
		if !strings.HasPrefix(v.sql, head) {
			return &Error{Code: CodeStorage, Message: "the view " + v.name + " stands under a name that is the engine's, and is not written as the engine writes a view",
				Hint: "a view of a class or of a table is made by the engine; remove this one, which the engine did not make"}
		}
		if err := s.makes(ctx, s.writer, "DROP VIEW "+quote(v.name)); err != nil {
			return storageErr("move the view "+v.name+" to its second name", err)
		}
		if err := s.makes(ctx, s.writer, second+strings.TrimPrefix(v.sql, head)); err != nil {
			return storageErr("move the view "+v.name+" to its second name", err)
		}
	}
	return nil
}
