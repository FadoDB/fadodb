package store

import (
	"context"
	"strings"
)

// Reading ahead (ADR-0104, item 50).
//
// A batch reads the row of each of its documents before it writes it,
// and a create reads the document each pointer it sets points at. In a
// file a read costs next to nothing. On Postgres it is a trip to the
// server, one for every document of the batch, and the trips were what
// a batch cost. So on Postgres a batch asks for the rows of all its
// documents in one question, before the first of them, and each
// command takes its row from what was read.
//
// A row read ahead is the row as it was before the batch. It is used
// once, by the command it was read for, and it is dropped the moment
// the transaction writes that document: a move of the batch that
// writes another document of the batch, by a rule, leaves that one to
// be read again. Nobody else writes meanwhile: the batch holds the
// writer's lock from its beginning (item 45). Nothing is read ahead on
// SQLite.

// aheadKey names a row read ahead: the table of its class, its id,
// and whether it was read without who made it.
type aheadKey struct {
	table string
	id    string
	lean  bool
}

// readAhead reads the current rows of the documents in one question,
// as selectCurrent reads one, or selectLean when lean.
func (s *Store) readAhead(ctx context.Context, c *class, ids []string, lean bool) error {
	text := c.w.currentMany
	if lean {
		text = c.w.leanMany
	}
	if !s.be.postgres || len(ids) < 2 || text == "" {
		return nil
	}
	rows, err := s.writer.QueryContext(ctx, text, ids)
	if err != nil {
		return storageErr("read the documents of the batch", err)
	}
	defer rows.Close()
	if s.ahead == nil {
		s.ahead = make(map[aheadKey]*docRow, len(ids))
	}
	for rows.Next() {
		row, err := c.scanW(rows, lean)
		if err != nil {
			return storageErr("read the documents of the batch", err)
		}
		s.ahead[aheadKey{c.table, row.id, lean}] = row
	}
	return storageErr("read the documents of the batch", rows.Err())
}

// readAheadRefs reads the documents the creates of a batch point at,
// through the variables of the class that are pointers, one question
// for each class pointed at. A pointer inside a list or an object is
// read when its create comes to it, as before.
func (s *Store) readAheadRefs(ctx context.Context, c *class, docs []Values) error {
	if !s.be.postgres || len(docs) < 2 || len(c.refs) == 0 {
		return nil
	}
	byClass := map[*class][]string{}
	seen := map[string]bool{}
	for _, rl := range c.refs {
		name := c.leaves[rl.leaf].path
		if strings.ContainsAny(name, ".[") {
			continue
		}
		for _, values := range docs {
			ref, _ := values[name].(string)
			class, id, found := strings.Cut(ref, ":")
			if !found || seen[ref] {
				continue
			}
			seen[ref] = true
			if t, e := s.class(class); e == nil && t.w.selectCurrent != nil {
				byClass[t] = append(byClass[t], id)
			}
		}
	}
	for t, ids := range byClass {
		if err := s.readAhead(ctx, t, ids, !t.who); err != nil {
			return err
		}
	}
	return nil
}

// aheadRow takes the row that was read ahead for a document, nil when
// there is none: none was read, it was taken already, or the document
// was written since.
func (s *Store) aheadRow(c *class, id string, lean bool) *docRow {
	if s.ahead == nil {
		return nil
	}
	key := aheadKey{c.table, id, lean}
	row := s.ahead[key]
	if row != nil {
		delete(s.ahead, key)
	}
	return row
}

// aheadWritten drops what was read ahead of a document that is being
// written.
func (s *Store) aheadWritten(c *class, id string) {
	if s.ahead == nil {
		return
	}
	delete(s.ahead, aheadKey{c.table, id, false})
	delete(s.ahead, aheadKey{c.table, id, true})
}

// aheadEnd forgets what a batch read ahead, as the batch ends.
func (s *Store) aheadEnd() { s.ahead = nil }
