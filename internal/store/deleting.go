package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// What others depend on is not deleted (ADR-0133): a delete goes down the
// pointers that say cascade, empties those that say empty, and is refused,
// naming them, while others name what goes. All of it is one commit.

// MaxBlockers is how many blockers a refusal names (ADR-0133, item 5).
const MaxBlockers = 100

// maxLooked is how many documents that hold one thing are read one by
// one to name them; the rest are counted.
const maxLooked = 1000

// DocRef names a document.
type DocRef struct {
	Class string `json:"class"`
	ID    string `json:"id"`
}

func (d DocRef) String() string { return d.Class + ":" + d.ID }

// Deleted says what a delete took with it (ADR-0133, item 4): the
// documents that were deleted besides the one named, and those a pointer
// of which was emptied.
type Deleted struct {
	Gone    []DocRef `json:"gone,omitempty"`
	Emptied []DocRef `json:"emptied,omitempty"`
}

// Blocker is one thing that holds a delete or a removal: a document by
// its class and id, or a class, a table, an app or an inlet by its name,
// and why it holds.
type Blocker struct {
	Kind  string `json:"kind"`
	Name  string `json:"name,omitempty"`
	Class string `json:"class,omitempty"`
	ID    string `json:"id,omitempty"`
	Why   string `json:"why"`
}

// The kinds of a blocker.
const (
	BlockerDocument = "document"
	BlockerClass    = "class"
	BlockerInlet    = "inlet"
)

func (b Blocker) name() string {
	if b.Kind == BlockerDocument {
		return b.ID + " of " + b.Class
	}
	return "the " + b.Kind + " " + b.Name
}

// holding gathers what holds a delete or a removal.
type holding struct {
	named  []Blocker
	unseen int
	more   int
}

func (h *holding) add(b Blocker) {
	if len(h.named) >= MaxBlockers {
		h.more++
		return
	}
	h.named = append(h.named, b)
}

// refusal is the refusal that names the blockers; nil when nothing holds.
func (h *holding) refusal(what string) *Error {
	n := len(h.named) + h.unseen + h.more
	if n == 0 {
		return nil
	}
	said := make([]string, 0, 4)
	for i, b := range h.named {
		if i == 3 {
			break
		}
		said = append(said, b.name()+" "+b.Why)
	}
	msg := what + " is held by " + grouped(int64(n)) + " other"
	if n > 1 {
		msg += "s"
	}
	if len(said) > 0 {
		msg += ": " + strings.Join(said, "; ")
	}
	if rest := n - len(said) - h.unseen; rest > 0 {
		msg += "; and " + grouped(int64(rest)) + " more"
	}
	if h.unseen > 0 {
		msg += "; " + grouped(int64(h.unseen)) + " this caller may not see"
	}
	e := hintf(CodeBlocked, "", msg, "what others depend on is not deleted: change or delete what is named under blockers first")
	named := h.named
	if named == nil {
		named = []Blocker{}
	}
	e.Blockers, e.Unseen, e.More = &named, h.unseen, h.more
	return e
}

// DeleteAll deletes a document as Delete does, and answers what went with
// it (ADR-0133, item 4). A command sent again with its key is answered as
// it was the first time.
func (s *Store) DeleteAll(ctx context.Context, class, id string, opts ...Option) (*Deleted, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	cmd := command{op: opDelete, c: c, id: id, o: apply(opts)}
	var gone *Deleted
	cmd.then = func(ctx context.Context, res *result, now time.Time) error {
		var err error
		gone, err = s.chain(ctx, &cmd, res, now)
		return err
	}
	res, err := s.commit(ctx, cmd)
	if err != nil {
		return nil, err
	}
	if res.noop {
		return s.deletedBefore(ctx, cmd.o.key)
	}
	return gone, nil
}

// deletedBefore answers a delete whose key was used before from the log:
// what the event of the first one caused in its own commit.
func (s *Store) deletedBefore(ctx context.Context, key string) (*Deleted, error) {
	out := &Deleted{}
	var place int64
	var event string
	switch err := s.db.QueryRowContext(ctx, `SELECT rowid, event_id FROM events WHERE command_key = ?`, key).Scan(&place, &event); {
	case err == sql.ErrNoRows:
		return out, nil
	case err != nil:
		return nil, storageErr("look up the command key", err)
	}
	// The events of the chain follow the first in the same commit, and a
	// chain is at most MaxMany documents long.
	rows, err := s.db.QueryContext(ctx, `SELECT class, doc_id, kind FROM events WHERE rowid > ? AND rowid <= ? AND cause_event_id = ? AND command_key IS NULL AND kind IN (?, ?) ORDER BY rowid`,
		place, place+100*MaxMany, event, EventDeleted, EventSet)
	if err != nil {
		return nil, storageErr("read what the delete took", err)
	}
	defer rows.Close()
	for rows.Next() {
		var d DocRef
		var kind string
		if err := rows.Scan(&d.Class, &d.ID, &kind); err != nil {
			return nil, storageErr("read what the delete took", err)
		}
		if kind == EventDeleted {
			out.Gone = append(out.Gone, d)
		} else {
			out.Emptied = append(out.Emptied, d)
		}
	}
	return out, storageErr("read what the delete took", rows.Err())
}

// checkDeleting refuses a delete the word of the class does not let
// (ADR-0133, item 2). It is asked of everybody: no line, no reason and no
// group gets past it, and a removal asks it too. A preview reports it
// under its errors.
func (s *Store) checkDeleting(c *class, row *docRow, cmd *command, res *result) *Error {
	if c.cls.Deletable(row.state) {
		return nil
	}
	var e *Error
	if cmd.o.principal.Outside {
		e = plainRefusal(CodeNotAllowed, "", "This "+c.classWords()+" cannot be deleted.").ruled("/deleting")
	} else {
		e = hintf(CodeNotAllowed, "", "the document "+row.id+" of "+c.cls.Name+" cannot be deleted: "+notDeletable(c, row.state),
			`the class says "deleting": "`+c.cls.Deleting+`", which holds for everybody; only a new version of the class says otherwise`)
		e.Path = "/deleting"
	}
	if !cmd.preview {
		return e
	}
	res.errs = append(res.errs, e)
	return nil
}

// notDeletable says why the word of the class keeps a document in the
// state.
func notDeletable(c *class, state string) string {
	switch c.cls.Deleting {
	case model.DeletingFinished:
		return "only a finished document of " + c.cls.Name + " is deleted, and " + state + " is no final state"
	case model.DeletingUnfinished:
		return "a finished document of " + c.cls.Name + " is not deleted, and " + state + " is a final state"
	}
	return "no document of " + c.cls.Name + " is deleted"
}

// pointerPlace is where the documents of a class name others: a ref variable, a
// ref in an object, a list of refs, a ref in the lines, or a variable of
// the type definition.
type pointerPlace struct {
	c    *class
	cv   *cvar
	ch   *child // nil for a value of the current row
	leaf int
	word string
}

// path is the place as a person reads it.
func (p *pointerPlace) path() string {
	if p.ch == nil {
		return p.c.leaves[p.leaf].path
	}
	if f := p.ch.leaves[p.leaf].path; f != "" && f != formula.HeldValue {
		return p.cv.v.Name + "." + f
	}
	return p.cv.v.Name
}

// placesOf lists the places of a class that hold a pointer, or with names
// the name of a definition.
func placesOf(c *class, names bool) []pointerPlace {
	var out []pointerPlace
	for _, cv := range c.vars {
		v := cv.v
		if v.Computed || v.Names != names {
			continue
		}
		if cv.child != nil {
			ch := cv.child
			for i, l := range ch.leaves {
				if names || l.typ.Kind == formula.KindRef {
					out = append(out, pointerPlace{c: c, cv: cv, ch: ch, leaf: i, word: v.WordAt(l.path)})
				}
			}
			continue
		}
		for _, li := range cv.leaves {
			if l := c.leaves[li]; names || l.typ.Kind == formula.KindRef {
				_, field, _ := strings.Cut(l.path, ".")
				out = append(out, pointerPlace{c: c, cv: cv, leaf: li, word: v.WordAt(field)})
			}
		}
	}
	return out
}

// accepts reports whether the place may name a document of the class.
func (p *pointerPlace) accepts(class string) bool {
	if len(p.cv.v.Accepts) == 0 {
		return true
	}
	for _, a := range p.cv.v.Accepts {
		if strings.EqualFold(a, class) {
			return true
		}
	}
	return false
}

// from is the FROM and WHERE that finds the documents as they are now
// whose value at the place meets the condition, which names it as %s.
func (p *pointerPlace) from(cond string) (id, text string) {
	if p.ch == nil {
		return `d."id"`, " FROM " + quote(p.c.table) + " d WHERE " + fmt.Sprintf(cond, "d."+quote(p.c.leaves[p.leaf].column))
	}
	return `k."doc_id"`, " FROM " + quote(p.ch.table) + " k JOIN " + quote(p.c.table) + ` d ON d."id" = k."doc_id" AND d."version" = k."version" WHERE ` +
		fmt.Sprintf(cond, "k."+quote(p.ch.leaves[p.leaf].column))
}

// holders lists the ids of the documents that name something at the
// place, at most limit of them when it is not 0, and how many follow.
func (s *Store) holders(ctx context.Context, p *pointerPlace, cond string, args []any, limit int) ([]string, int, error) {
	id, from := p.from(cond)
	text := "SELECT DISTINCT " + id + from + " ORDER BY " + id
	if limit > 0 {
		text += " LIMIT " + itoa(limit)
	}
	rows, err := s.writer.QueryContext(ctx, text, args...)
	if err != nil {
		return nil, 0, storageErr("find what names it in "+p.c.cls.Name, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var one string
		if err := rows.Scan(&one); err != nil {
			return nil, 0, storageErr("find what names it in "+p.c.cls.Name, err)
		}
		out = append(out, one)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, storageErr("find what names it in "+p.c.cls.Name, err)
	}
	if limit == 0 || len(out) < limit {
		return out, 0, nil
	}
	var n int
	if err := s.writer.QueryRowContext(ctx, "SELECT count(DISTINCT "+id+")"+from, args...).Scan(&n); err != nil {
		return nil, 0, storageErr("count what names it in "+p.c.cls.Name, err)
	}
	return out, n - len(out), nil
}

// target is something that goes: a document, or every document of a
// removed class, or a removed definition.
type target struct {
	doc  DocRef // a document, when ID is not empty; else every one of Class
	name string // a definition, class:Vendor
}

// match is the condition a value that names the target meets, and its
// arguments.
func (t target) match() (string, []any) {
	switch {
	case t.name != "":
		return "lower(%s) = lower(?)", []any{t.name}
	case t.doc.ID != "":
		return "%s = ?", []any{t.doc.String()}
	}
	prefix := t.doc.Class + ":"
	return "substr(%s, 1, " + itoa(len([]rune(prefix))) + ") = ?", []any{prefix}
}

// walk is a delete or a removal being planned: what goes, in the order it
// was reached, whose pointers are emptied, and what holds it.
type walk struct {
	s *Store
	o options
	// engine says nobody's lines are asked: a removal (ADR-0133, item 6).
	engine bool
	// classes are the ones being removed, by upper-cased name: their
	// documents go with them, and hold nothing.
	classes map[string]bool
	root    *DocRef
	todo    []target
	going   map[DocRef]*class
	goes    []DocRef
	empties map[DocRef]*pointerPlace
	order   []DocRef
	blocks  []block
	more    int
	names   map[string]bool
}

type block struct {
	doc DocRef
	at  pointerPlace
}

func (s *Store) newWalk(o options, engine bool) *walk {
	return &walk{s: s, o: o, engine: engine, classes: map[string]bool{}, going: map[DocRef]*class{}, empties: map[DocRef]*pointerPlace{}, names: map[string]bool{}}
}

// run follows what goes until nothing more does.
func (w *walk) run(ctx context.Context) error {
	for len(w.todo) > 0 {
		t := w.todo[0]
		w.todo = w.todo[1:]
		for _, name := range w.s.order {
			c := w.s.classes[strings.ToUpper(name)]
			if c == nil || c.w.selectCurrent == nil || w.classes[strings.ToUpper(name)] {
				continue
			}
			for _, p := range placesOf(c, t.name != "") {
				if t.name == "" && !p.accepts(t.doc.Class) {
					continue
				}
				// A class that names a removed one holds it as a class,
				// and its documents are not named one by one.
				if t.name == "" && t.doc.ID == "" && len(p.cv.v.Accepts) > 0 {
					continue
				}
				if err := w.look(ctx, p, t); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (w *walk) look(ctx context.Context, p pointerPlace, t target) error {
	cond, args := t.match()
	limit := 0
	if p.word == model.OnDeleteBlock {
		limit = maxLooked
	}
	ids, more, err := w.s.holders(ctx, &p, cond, args, limit)
	if err != nil {
		return err
	}
	w.more += more
	for _, id := range ids {
		d := DocRef{Class: p.c.cls.Name, ID: id}
		if w.going[d] != nil || w.root != nil && *w.root == d {
			continue
		}
		switch p.word {
		case model.OnDeleteCascade:
			if len(w.goes) >= MaxMany && !w.engine {
				return hintf(CodeTooManyElements, "", fmt.Sprintf("more than %d documents would go with it", MaxMany), "delete some of them first")
			}
			w.going[d] = p.c
			w.goes = append(w.goes, d)
			w.todo = append(w.todo, target{doc: d})
		case model.OnDeleteEmpty:
			if w.empties[d] == nil {
				at := p
				w.empties[d] = &at
				w.order = append(w.order, d)
			}
		default:
			w.blocks = append(w.blocks, block{d, p})
		}
	}
	return nil
}

// gone reports whether a value names something that goes.
func (w *walk) gone(value string) bool {
	class, id, _ := strings.Cut(value, ":")
	if w.names[strings.ToUpper(value)] || w.classes[strings.ToUpper(class)] {
		return true
	}
	d := DocRef{Class: class, ID: id}
	return w.going[d] != nil || w.root != nil && *w.root == d
}

// emptied lists the documents a pointer of which is emptied: those that
// do not go themselves.
func (w *walk) emptied() []DocRef {
	var out []DocRef
	for _, d := range w.order {
		if w.going[d] == nil {
			out = append(out, d)
		}
	}
	return out
}

// command is the commit of one document of the chain.
func (w *walk) command(d DocRef, op op, cause string, preview bool) command {
	cmd := command{op: op, id: d.ID, o: w.o, cause: cause, engine: w.engine, preview: preview}
	cmd.o.key, cmd.o.version, cmd.o.at = "", 0, time.Time{}
	if op == opDelete {
		cmd.c = w.going[d]
	} else {
		cmd.c, cmd.empties = w.empties[d].c, w.gone
	}
	return cmd
}

// holds asks what holds the delete: the documents that name something
// that goes and say block, and those that would go or be emptied and may
// not, each asked as a preview of its own commit.
func (w *walk) holds(ctx context.Context, h *holding, now time.Time) error {
	seen := map[DocRef]bool{}
	h.more += w.more
	for _, b := range w.blocks {
		if w.going[b.doc] != nil || seen[b.doc] {
			continue
		}
		seen[b.doc] = true
		sees, err := w.s.sees(ctx, b.at.c, b.doc.ID, w.o)
		if err != nil {
			return err
		}
		if !sees && !w.o.passes(b.at.c) {
			h.unseen++
			continue
		}
		why := "names it in its pointer " + b.at.path() + ", which blocks the delete"
		if b.at.cv.v.Names {
			why = "names it in " + b.at.path() + ", which blocks the removal"
		}
		if w.o.principal.Outside {
			why = "names it"
		}
		h.add(Blocker{Kind: BlockerDocument, Class: b.doc.Class, ID: b.doc.ID, Why: why})
	}
	ask := func(d DocRef, op op, why string) error {
		if seen[d] {
			return nil
		}
		cmd := w.command(d, op, "", true)
		res, err := w.s.run(ctx, cmd, now)
		var e *Error
		switch {
		case err == nil && len(res.errs) == 0:
			return nil
		case err == nil:
			e = res.errs[0]
		case !errors.As(err, &e) || e.Code == CodeStorage || ctx.Err() != nil:
			return err
		}
		seen[d] = true
		switch e.Code {
		case CodeReasonRequired:
			return e
		case CodeUnknownDocument:
			h.unseen++
		default:
			h.add(Blocker{Kind: BlockerDocument, Class: d.Class, ID: d.ID, Why: why + e.Message})
		}
		return nil
	}
	for _, d := range w.goes {
		if err := ask(d, opDelete, "goes with it, and cannot: "); err != nil {
			return err
		}
	}
	for _, d := range w.emptied() {
		if err := ask(d, opSet, "names it in "+w.empties[d].path()+", which would be emptied, and cannot: "); err != nil {
			return err
		}
	}
	return nil
}

// carry deletes and empties what was planned, each document in a commit
// of its own inside the transaction. It answers how many actions they
// queued.
func (w *walk) carry(ctx context.Context, cause string, now time.Time) (int, error) {
	queued := 0
	one := func(d DocRef, op op) error {
		res, err := w.s.run(ctx, w.command(d, op, cause, false), now)
		if err != nil {
			return err
		}
		queued += res.queued
		return nil
	}
	for _, d := range w.goes {
		if err := one(d, opDelete); err != nil {
			return queued, err
		}
	}
	for _, d := range w.emptied() {
		if err := one(d, opSet); err != nil {
			return queued, err
		}
	}
	return queued, nil
}

// chain takes with a deleted document what goes with it, inside its
// commit (ADR-0133, item 4), or refuses the delete naming what holds it.
// For a preview it answers what would go and writes nothing.
func (s *Store) chain(ctx context.Context, cmd *command, res *result, now time.Time) (*Deleted, error) {
	root := DocRef{Class: cmd.c.cls.Name, ID: cmd.id}
	w := s.newWalk(cmd.o, false)
	w.root = &root
	w.todo = []target{{doc: root}}
	if err := w.run(ctx); err != nil {
		return nil, err
	}
	out := &Deleted{Gone: w.goes, Emptied: w.emptied()}
	if len(w.goes) == 0 && len(w.order) == 0 && len(w.blocks) == 0 {
		return out, nil
	}
	h := &holding{}
	if err := w.holds(ctx, h, now); err != nil {
		return nil, err
	}
	if e := h.refusal("the document " + root.ID + " of " + root.Class); e != nil {
		return nil, e
	}
	if cmd.preview {
		return out, nil
	}
	n, err := w.carry(ctx, res.eventID, now)
	if err != nil {
		return nil, err
	}
	res.queued += n
	return out, nil
}

// emptyPointers empties, in the document a commit changes, the pointers
// and the names of definitions that say empty and name what goes. It asks
// the write right of each variable it changes, as an edit does.
func (s *Store) emptyPointers(ctx context.Context, c *class, cmd *command, before, after *docRow, kids map[*child][]childRow, dirty []bool, evalCtx *formula.Context) (bool, *Error) {
	changed := false
	// touch asks the write right over the document before it changes.
	touch := func(p *pointerPlace) *Error {
		changed, dirty[p.cv.idx] = true, true
		if c.rights == nil || cmd.engine {
			return nil
		}
		cell := c.cells(after.state)[p.cv.idx]
		if cell.write == nil {
			return nil
		}
		may, err := s.wev.allowed(c, cell.write, after, evalCtx)
		if may {
			return nil
		}
		if cmd.lifts() {
			cmd.lift("/rights/" + after.state + "/" + p.cv.v.Name + "/write")
			return nil
		}
		return forbiddenWrite(c, cmd.o.principal, p.cv.v.Name, after.state, cell.write, err)
	}
	for _, p := range append(placesOf(c, false), placesOf(c, true)...) {
		if p.word != model.OnDeleteEmpty {
			continue
		}
		if p.ch == nil {
			if v := after.vals[p.leaf]; !v.IsBlank() && cmd.empties(v.Str()) {
				if e := touch(&p); e != nil {
					return false, e
				}
				after.vals[p.leaf] = formula.Blank()
			}
			continue
		}
		rows, have := kids[p.ch]
		if !have {
			var err error
			if rows, err = p.ch.load(ctx, p.ch.selectRows, before.id, before.version); err != nil {
				return false, asError(err)
			}
		}
		list := p.cv.v.Type.Kind == formula.KindArray
		next, hit := make([]childRow, 0, len(rows)), false
		for _, r := range rows {
			if r[p.leaf].IsBlank() || !cmd.empties(r[p.leaf].Str()) {
				next = append(next, r)
				continue
			}
			hit = true
			if list {
				// The one pointer leaves the list.
				continue
			}
			line := append(childRow(nil), r...)
			line[p.leaf] = formula.Blank()
			next = append(next, line)
		}
		if hit {
			kids[p.ch] = next
			if e := touch(&p); e != nil {
				return false, e
			}
		}
	}
	return changed, nil
}
