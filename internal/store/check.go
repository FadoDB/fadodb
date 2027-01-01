package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// Documents move the document they name (ADR-0116, item 10). The guard
// of an automatic transition may look into another class, at the
// documents that name this one in a role: role = REF(), or
// CONTAINS(role, REF()) for a role of many (item 17). The engine reads
// from the guard which class and which role (model.Watch). After every
// commit of a document of that class, the same transaction queues a
// check of the document the role named before the commit and of the one
// it names after, once each: the worker touches the document as a timer
// does, and its automatic transitions are asked in a commit of its own.
// When two documents finish at the same moment, the first check moves
// it and the second finds nothing to take.

// ActionCheck is the action of a check: the row a commit queues for a
// document whose automatic transitions look at the document committed.
// Its args name the document that set it off.
const ActionCheck = "check"

// checkArgs is what a check row says of itself: the document whose
// commit queued it, by class and id.
type checkArgs struct {
	By string `json:"by"`
}

// watcher is a class whose automatic transitions look at the documents
// of another, in a role of that other class.
type watcher struct {
	class string // the class whose transitions look
	role  string // the role of the class looked at, upper-cased
}

// watchersOf lists the classes whose automatic transitions look at the
// documents of c. It is worked out again after a class is defined, and
// a commit of a class nobody watches pays one map lookup.
func (s *Store) watchersOf(c *class) []watcher {
	if s.watch == nil {
		s.watch = map[string][]watcher{}
		for _, name := range s.order {
			w, ok := s.classes[strings.ToUpper(name)]
			if !ok {
				continue
			}
			for _, t := range w.cls.Transitions {
				for _, look := range t.Watches {
					// Keyed by the name the class is defined under, so that
					// a commit finds its watchers with nothing to allocate.
					looked, ok := s.classes[strings.ToUpper(look.Class)]
					if !ok {
						continue // not defined yet: defining it starts the map again
					}
					key := looked.cls.Name
					one := watcher{class: w.cls.Name, role: strings.ToUpper(look.Role)}
					seen := false
					for _, x := range s.watch[key] {
						seen = seen || x == one
					}
					if !seen {
						s.watch[key] = append(s.watch[key], one)
					}
				}
			}
		}
	}
	return s.watch[c.cls.Name]
}

// namedIn is the document a row names in a role, as Class:id, when the
// class is the watcher's; "" for none.
func namedIn(c *class, row *docRow, w watcher) string {
	if c == nil || row == nil {
		return ""
	}
	cv := c.byName[w.role]
	if cv == nil || cv.leaf < 0 || cv.leaf >= len(row.vals) {
		return ""
	}
	ref := row.vals[cv.leaf].Str()
	class, id, ok := strings.Cut(ref, ":")
	if !ok || id == "" || !strings.EqualFold(class, w.class) {
		return ""
	}
	return w.class + ":" + id
}

// heldIn is what a list of pointers that is the watcher's role holds in
// the version of the row, each a document of the watcher's class, as
// Class:id; nil for a role of one, and for no row. The rows of every
// version stay in the table of the list, a deleted document's too.
func (s *Store) heldIn(ctx context.Context, c *class, row *docRow, w watcher) ([]string, error) {
	if c == nil || row == nil {
		return nil, nil
	}
	cv := c.byName[w.role]
	if cv == nil || cv.child == nil || !cv.child.pointers() {
		return nil, nil
	}
	rows, err := s.writer.QueryContext(ctx, `SELECT DISTINCT "value" FROM `+quote(cv.child.table)+` WHERE "doc_id" = ? AND "version" = ?`, row.id, row.version)
	if err != nil {
		return nil, storageErr("read the list "+cv.v.Name, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var ref sql.NullString
		if err := rows.Scan(&ref); err != nil {
			return nil, storageErr("read the list "+cv.v.Name, err)
		}
		class, id, ok := strings.Cut(ref.String, ":")
		if ok && id != "" && strings.EqualFold(class, w.class) {
			out = append(out, w.class+":"+id)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, storageErr("read the list "+cv.v.Name, err)
	}
	return out, nil
}

// queueChecks writes, in the commit's transaction, a check of each
// document whose automatic transitions look at the document committed:
// the one its role named before (before, under beforeClass; nil for a
// create) and the one it names after (final, under c; nil for a
// delete). eventID is the event of the commit's last write and queued
// how many rows of the outbox that event has already; it returns how
// many it added. A check deeper than MaxActionDepth is written dead with
// too_deep, as an action is: two documents whose automatic moves set
// each other off stop there.
func (s *Store) queueChecks(ctx context.Context, c *class, cmd *command, beforeClass *class, before, final *docRow, eventID, docID string, version int64, queued int, day, secs int64, now time.Time) (int, error) {
	watchers := s.watchersOf(c)
	if len(watchers) == 0 || cmd.preview {
		return 0, nil
	}
	var targets []string
	add := func(ref string) {
		if ref == "" {
			return
		}
		for _, t := range targets {
			if t == ref {
				return
			}
		}
		targets = append(targets, ref)
	}
	for _, w := range watchers {
		add(namedIn(beforeClass, before, w))
		add(namedIn(c, final, w))
		// A role of many names each document its list holds, in the
		// version before and in the one after (item 17).
		for _, side := range []struct {
			c   *class
			row *docRow
		}{{beforeClass, before}, {c, final}} {
			held, err := s.heldIn(ctx, side.c, side.row, w)
			if err != nil {
				return 0, err
			}
			for _, ref := range held {
				add(ref)
			}
		}
	}
	if len(targets) == 0 {
		return 0, nil
	}
	args, err := json.Marshal(checkArgs{By: c.cls.Name + ":" + docID})
	if err != nil {
		return 0, storageErr("queue the check", err)
	}
	p := cmd.o.principal
	groups := principalText(p, cmd.o.reason)
	n := 0
	for _, ref := range targets {
		class, id, _ := strings.Cut(ref, ":")
		target, ok := s.classes[strings.ToUpper(class)]
		if !ok {
			continue
		}
		status := ActionPending
		var code, message, finished, outcome any
		if cmd.depth > MaxActionDepth {
			ev := s.ids.next(now)
			status, code, finished, outcome = ActionDead, CodeTooDeep, secs, ev
			text := "the check of " + ref + " is " + strconv.Itoa(cmd.depth) + " actions deep in a chain; the bound is " + strconv.Itoa(MaxActionDepth)
			message = text
			info := eventInfo{kind: EventActionFailed, name: ActionCheck, cause: eventID, code: CodeTooDeep, message: text}
			if err := s.writeEvent(ctx, ev, c.cls.Name, docID, info, p.ID, nil, nil, "", "", day, secs); err != nil {
				return n, err
			}
		}
		if _, err := s.stmts.insertOutbox.ExecContext(ctx, eventID, queued+n, target.cls.Name, id, 0, target.cls.Version, "check:"+c.cls.Name, ActionCheck, string(args),
			nullText(p.ID), string(groups), cmd.depth, status, secs, code, message, secs, finished, outcome); err != nil {
			return n, storageErr("queue the check", err)
		}
		n++
	}
	return n, nil
}

// check runs a check row: the document named is touched, as a wake-up
// touches it, and its automatic transitions are asked in the chain. A
// document that is gone has nothing to ask, and neither has one in a
// final state, which takes no touch (ADR-0039): the documents that name
// it may go on changing after it has ended, and their checks of it are
// no failure.
func (s *Store) check(ctx context.Context, row *outboxRow, now time.Time) (event string, queuedMore bool, failure *Error) {
	c, e := s.class(row.class)
	if e != nil {
		return "", false, nil
	}
	var in sql.NullString
	err := s.writer.QueryRowContext(ctx, `SELECT "state" FROM `+quote(c.table)+` WHERE "id" = ?`, row.docID).Scan(&in)
	switch {
	case err == sql.ErrNoRows:
		return "", false, nil
	case err != nil:
		return "", false, asError(storageErr("read the document", err))
	case c.cls.States != nil && c.cls.States.IsFinal(in.String):
		return "", false, nil
	}
	cmd := command{op: opWake, c: c, id: row.docID, o: options{principal: row.principal, key: outboxKeyPrefix + row.key()},
		cause: row.eventID, depth: row.depth + 1, internal: true}
	res, rerr := s.run(ctx, cmd, now)
	if rerr != nil {
		return "", false, asError(rerr)
	}
	if res.noop {
		return "", false, nil
	}
	return res.eventID, res.queued > 0, nil
}
