package store

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/query"
)

// Removing a class, an app and a table (ADR-0133, items 6 to 8; ADR-0082).
// What is its own goes with it, in one transaction; what outside it
// depends on it refuses the removal and is named.

// RemovalOf names what a removal takes away: one of the four. A sandbox
// is one the server made of its database (ADR-0137).
type RemovalOf struct {
	Class, App, Table, Sandbox string
}

// Removal says what a removal took away, or would take: how many
// documents of each class went and how many rows of each table, the
// documents of other classes that went because a pointer of theirs says
// cascade, a screen among them, and those a pointer of which was emptied.
type Removal struct {
	Classes []RemovedClass `json:"classes,omitempty"`
	Tables  []RemovedTable `json:"tables,omitempty"`
	// Records is how many design records of the app went with it.
	Records int64    `json:"records,omitempty"`
	Goes    []DocRef `json:"goes,omitempty"`
	Emptied []DocRef `json:"emptied,omitempty"`
	// Blocked is, in a preview, the refusal the removal would get, with
	// its blockers.
	Blocked *Error `json:"blocked,omitempty"`
}

// RemovedClass is a class that went, and how many documents with it.
type RemovedClass struct {
	Name      string `json:"name"`
	Documents int64  `json:"documents"`
}

// RemovedTable is a table that went, and how many rows with it.
type RemovedTable struct {
	Name string `json:"name"`
	Rows int64  `json:"rows"`
}

// RemoveClass takes a class away with its documents (ADR-0133, item 6).
// It is for a designer. Each document goes only where the class's word
// deleting lets; nobody's delete line is asked. The histories and the
// events of the documents stay, under the seal of the log.
func (s *Store) RemoveClass(ctx context.Context, name string, opts ...Option) (*Removal, error) {
	return s.remove(ctx, RemovalOf{Class: name}, false, opts)
}

// RemoveApp takes an app away with its classes, its tables, its design
// records and its screens (ADR-0133, item 7), all of it or nothing. It is
// for a designer.
func (s *Store) RemoveApp(ctx context.Context, name string, opts ...Option) (*Removal, error) {
	return s.remove(ctx, RemovalOf{App: name}, false, opts)
}

// RemoveTable takes a table away with its rows (ADR-0082, item 2): its
// storage, its view, its definition and its words. It is for a designer,
// as defining one is. What reads or writes it, or shows it, refuses the
// removal and is named (ADR-0133, item 8). The versions the table had
// stay in the log of definitions, and a table defined again under its
// name takes the next version after them. The log records who removed it
// and when, on the version it had, and the same for each of its words in
// another language, in the same transaction (ADR-0083).
func (s *Store) RemoveTable(ctx context.Context, name string, opts ...Option) error {
	_, err := s.remove(ctx, RemovalOf{Table: name}, false, opts)
	return err
}

// PreviewRemove answers what a removal would take away and what holds it,
// and writes nothing (ADR-0133, item 10).
func (s *Store) PreviewRemove(ctx context.Context, of RemovalOf, opts ...Option) (*Removal, error) {
	n := 0
	for _, name := range []string{of.Class, of.App, of.Table, of.Sandbox} {
		if name != "" {
			n++
		}
	}
	if n != 1 {
		return nil, hintf(CodeBadValue, "", "a removal names one class, one app, one table or one sandbox", `write {"class": "Vendor"}, {"app": "Expenses"}, {"table": "Rates"} or {"sandbox": "second-approval"}`)
	}
	if of.Sandbox != "" {
		return s.previewSandbox(ctx, of.Sandbox, opts)
	}
	return s.remove(ctx, of, true, opts)
}

// removing is a removal being planned: what goes with it by name.
type removing struct {
	of      string // as a refusal says it: the class Vendor
	app     *app
	classes []*class
	tables  []*table
	inClass map[string]bool
	inTable map[string]bool
}

func (s *Store) remove(ctx context.Context, of RemovalOf, preview bool, opts []Option) (*Removal, error) {
	o, e := s.asked(ctx, opts, "")
	if e != nil {
		return nil, e
	}
	s.mu.Lock()
	defer s.endCommit()
	if s.closed {
		return nil, errf(CodeClosed, "", "the store is closed")
	}
	// A removal is a designer's work. The maker of a free class removes
	// that class too (ADR-0142, item 6), and nothing else.
	if !o.principal.in(GroupDesigners) {
		var c *class
		if of.Class != "" && of.App == "" && of.Table == "" {
			c = s.classes[strings.ToUpper(of.Class)]
		}
		if e := s.makerMay(ctx, c, o.principal); e != nil {
			return nil, e
		}
	}
	// Nobody defines anything while the writer's lock is held, so the
	// definitions are read without theirs; it is taken once they change.
	r, e := s.toRemove(of)
	if e != nil {
		return nil, e
	}
	if err := s.beginWriter(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, storageErr("begin", err)
	}
	rollback := func(err error) (*Removal, error) {
		_ = s.rollbackWriter()
		s.wakeAt = 0
		return nil, err
	}
	now := s.now()
	w := s.newWalk(o, true)
	out, refusal, err := s.planRemoval(ctx, r, w, now)
	if err != nil {
		return rollback(err)
	}
	if preview {
		out.Blocked = refusal
		if _, err := rollback(nil); err != nil {
			return nil, err
		}
		return out, nil
	}
	if refusal != nil {
		return rollback(refusal)
	}
	queued, err := s.takeAway(ctx, r, w, now)
	if err != nil {
		return rollback(err)
	}
	s.cmu.Lock()
	defer s.cmu.Unlock()
	kept := map[string]bool{}
	for _, c := range r.classes {
		if kept[c.cls.Name], err = s.dropClass(ctx, c, o.principal, now); err != nil {
			return rollback(err)
		}
	}
	for _, t := range r.tables {
		if err := s.dropTable(ctx, t, o.principal, now); err != nil {
			return rollback(err)
		}
	}
	if r.app != nil {
		if _, err := s.writer.ExecContext(ctx, "DELETE FROM apps WHERE name = ? COLLATE NOCASE", r.app.Name); err != nil {
			return rollback(storageErr("remove the app "+r.app.Name, err))
		}
		if err := recordRemoval(ctx, s.writer, DefinitionApp, r.app.Name, r.app.Version, o.principal, now.Unix()); err != nil {
			return rollback(err)
		}
	}
	if err := s.endTransaction(ctx); err != nil {
		return rollback(storageErr("commit", err))
	}
	s.forget(r, kept)
	s.wakeQueued(queued > 0, false)
	if len(r.classes) == 0 {
		return out, nil
	}
	// The indexes the questions of what went asked for (ADR-0075, item 4).
	s.reask()
	return out, s.keepIndexes(ctx)
}

// toRemove finds what a removal names and what is its own. What the
// engine brings is never removed.
func (s *Store) toRemove(of RemovalOf) (*removing, *Error) {
	r := &removing{inClass: map[string]bool{}, inTable: map[string]bool{}}
	class := func(c *class) {
		r.classes = append(r.classes, c)
		r.inClass[strings.ToUpper(c.cls.Name)] = true
	}
	table := func(t *table) {
		r.tables = append(r.tables, t)
		r.inTable[strings.ToUpper(t.def.Name)] = true
	}
	switch {
	case of.Class != "":
		c, ok := s.classes[strings.ToUpper(of.Class)]
		if !ok {
			return nil, s.noSuchClass(of.Class)
		}
		if c.brought {
			e := hintf(CodeReadOnly, "", c.cls.Name+" is a class the engine brings to every database, and nobody removes it", "remove the classes of the database's own")
			e.Path = "/class"
			return nil, e
		}
		r.of = "the class " + c.cls.Name
		class(c)
	case of.Table != "":
		t, ok := s.tables[strings.ToUpper(of.Table)]
		if !ok {
			return nil, s.noSuchTable(of.Table)
		}
		if t.system {
			return nil, systemWrite(t, "removes it")
		}
		r.of = "the table " + t.def.Name
		table(t)
	default:
		a, ok := s.apps[strings.ToUpper(of.App)]
		if !ok {
			return nil, s.noSuchApp(of.App)
		}
		if strings.EqualFold(a.Name, model.SystemApp) {
			e := hintf(CodeReadOnly, "", a.Name+" is the engine's app, and nobody removes it", "remove an app of the database's own")
			e.Path = "/app"
			return nil, e
		}
		r.of, r.app = "the app "+a.Name, a
		for _, name := range s.order {
			if c := s.classes[strings.ToUpper(name)]; c != nil && !c.brought && strings.EqualFold(c.cls.App, a.Name) {
				class(c)
			}
		}
		for _, name := range s.tableOrder {
			if t := s.tables[strings.ToUpper(name)]; t != nil && !t.system && strings.EqualFold(t.def.App, a.Name) {
				table(t)
			}
		}
	}
	return r, nil
}

// planRemoval works out what goes, and the refusal that names what holds
// it, nil when nothing does.
func (s *Store) planRemoval(ctx context.Context, r *removing, w *walk, now time.Time) (*Removal, *Error, error) {
	out := &Removal{}
	h := &holding{}
	for _, c := range r.classes {
		n, kept, why, err := s.keptByWord(ctx, c)
		if err != nil {
			return nil, nil, err
		}
		out.Classes = append(out.Classes, RemovedClass{Name: c.cls.Name, Documents: n})
		if kept > 0 {
			h.add(Blocker{Kind: BlockerClass, Name: c.cls.Name, Why: why})
		}
	}
	for _, t := range r.tables {
		var n int64
		if err := s.writer.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(t.name)).Scan(&n); err != nil {
			return nil, nil, storageErr("count the rows of "+t.def.Name, err)
		}
		out.Tables = append(out.Tables, RemovedTable{Name: t.def.Name, Rows: n})
	}
	s.heldByDefinitions(r, h)

	// The documents outside that name a document or a definition that
	// goes.
	name := func(link model.DesignLink) {
		v := link.String()
		w.names[strings.ToUpper(v)] = true
		w.todo = append(w.todo, target{name: v})
	}
	if r.app != nil {
		name(model.DesignLink{Kind: model.LinkApp, Name: r.app.Name})
	}
	for _, c := range r.classes {
		w.classes[strings.ToUpper(c.cls.Name)] = true
		name(model.DesignLink{Kind: model.LinkClass, Name: c.cls.Name})
		w.todo = append(w.todo, target{doc: DocRef{Class: c.cls.Name}})
	}
	for _, t := range r.tables {
		name(model.DesignLink{Kind: model.LinkTable, Name: t.def.Name})
	}
	if err := w.run(ctx); err != nil {
		return nil, nil, err
	}
	if err := w.holds(ctx, h, now); err != nil {
		return nil, nil, err
	}
	out.Goes, out.Emptied = w.goes, w.emptied()
	if r.app != nil {
		ids, err := s.recordIDs(ctx, r.app.Name)
		if err != nil {
			return nil, nil, err
		}
		out.Records = int64(len(ids))
	}
	return out, h.refusal(r.of), nil
}

// keptByWord counts the documents of a class, and those its word deleting
// keeps, with what the refusal says of them.
func (s *Store) keptByWord(ctx context.Context, c *class) (all, kept int64, why string, err error) {
	if c.cls.States == nil {
		return 0, 0, "", nil // a stateless class stores no documents
	}
	rows, err := s.writer.QueryContext(ctx, `SELECT "state", count(*) FROM `+quote(c.table)+` GROUP BY "state"`)
	if err != nil {
		return 0, 0, "", storageErr("count the documents of "+c.cls.Name, err)
	}
	defer rows.Close()
	for rows.Next() {
		var state string
		var n int64
		if err := rows.Scan(&state, &n); err != nil {
			return 0, 0, "", storageErr("count the documents of "+c.cls.Name, err)
		}
		all += n
		if !c.cls.Deletable(state) {
			kept += n
		}
	}
	if kept > 0 {
		what := "documents"
		switch c.cls.Deleting {
		case model.DeletingFinished:
			what = "documents that are not finished"
		case model.DeletingUnfinished:
			what = "finished documents"
		}
		if kept == 1 {
			what = strings.Replace(strings.Replace(what, "documents", "document", 1), "that are", "that is", 1)
		}
		why = "holds " + grouped(kept) + " " + what + `, which its word "deleting": "` + c.cls.Deleting + `" keeps`
	}
	return all, kept, why, storageErr("count the documents of "+c.cls.Name, rows.Err())
}

// heldByDefinitions adds the classes and the inlets outside the removal
// that depend on what goes, each with how.
func (s *Store) heldByDefinitions(r *removing, h *holding) {
	for _, name := range s.order {
		c := s.classes[strings.ToUpper(name)]
		if c == nil || r.inClass[strings.ToUpper(name)] {
			continue
		}
		var how []string
		for _, gone := range r.classes {
			g := gone.cls.Name
			if reads(c.cls, g) || c.sources[strings.ToUpper(g)] {
				how = append(how, "reads the class "+g)
			}
			for _, v := range c.cls.Variables {
				for _, a := range v.Accepts {
					if strings.EqualFold(a, g) {
						how = append(how, "points at the class "+g+" in "+v.Name)
					}
				}
			}
			if actsOn(c.cls, g, false) {
				how = append(how, "has an action that makes or moves documents of the class "+g)
			}
		}
		for _, gone := range r.tables {
			g := gone.def.Name
			if c.sources[strings.ToUpper(g)] || readsTable(c.cls, g) {
				how = append(how, "reads the table "+g)
			}
			if actsOn(c.cls, g, true) {
				how = append(how, "has an action that writes the table "+g)
			}
		}
		if len(how) > 0 {
			h.add(Blocker{Kind: BlockerClass, Name: c.cls.Name, Why: strings.Join(how, "; ")})
		}
	}
	keys := make([]string, 0, len(s.inlets))
	for key := range s.inlets {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		in := s.inlets[key]
		if !in.removed && r.inClass[strings.ToUpper(in.spec.Class)] {
			h.add(Blocker{Kind: BlockerInlet, Name: in.spec.Name, Why: "turns its messages into documents of the class " + in.spec.Class})
		}
	}
}

// readsTable reports whether a formula of the class reads the table.
func readsTable(cls *model.Class, table string) bool {
	for _, name := range cls.Tables {
		if strings.EqualFold(name, table) {
			return true
		}
	}
	return false
}

// recordIDs lists the design records of an app.
func (s *Store) recordIDs(ctx context.Context, app string) ([]string, error) {
	c := s.classes[designKey]
	if c == nil || !c.design {
		return nil, nil
	}
	return s.idsOf(ctx, c, ` WHERE "app" = ? COLLATE NOCASE`, app)
}

// idsOf lists the ids of the documents of a class.
func (s *Store) idsOf(ctx context.Context, c *class, where string, args ...any) ([]string, error) {
	rows, err := s.writer.QueryContext(ctx, `SELECT "id" FROM `+quote(c.table)+where+` ORDER BY "id"`, args...)
	if err != nil {
		return nil, storageErr("read the documents of "+c.cls.Name, err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, storageErr("read the documents of "+c.cls.Name, err)
		}
		out = append(out, id)
	}
	return out, storageErr("read the documents of "+c.cls.Name, rows.Err())
}

// takeAway deletes the documents that go: those of the classes, the
// design records of the app and what goes with them. It answers how many
// actions the documents of other classes queued.
func (s *Store) takeAway(ctx context.Context, r *removing, w *walk, now time.Time) (int, error) {
	del := func(c *class, ids []string) error {
		cmd := command{op: opDelete, c: c, o: w.o, engine: true, removed: true}
		cmd.o.key, cmd.o.version = "", 0
		for _, id := range ids {
			cmd.id = id
			if _, err := s.run(ctx, cmd, now); err != nil {
				return err
			}
		}
		return nil
	}
	for _, c := range r.classes {
		if c.cls.States == nil {
			continue
		}
		ids, err := s.idsOf(ctx, c, "")
		if err != nil {
			return 0, err
		}
		if err := del(c, ids); err != nil {
			return 0, err
		}
	}
	if r.app != nil {
		ids, err := s.recordIDs(ctx, r.app.Name)
		if err != nil {
			return 0, err
		}
		if len(ids) > 0 {
			if err := del(s.classes[designKey], ids); err != nil {
				return 0, err
			}
		}
	}
	return w.carry(ctx, "", now)
}

// dropClass takes a class out of the database inside the removal's
// transaction: its views, its definition, its words and the row of its
// schedules. Its tables stay with the histories of its documents, which
// the seal of the log covers (ADR-0103); one that never had a document
// leaves none. It answers whether the tables stay.
func (s *Store) dropClass(ctx context.Context, c *class, by Principal, now time.Time) (bool, error) {
	w, name := s.writer, c.cls.Name
	fail := func(err error) (bool, error) { return false, storageErr("remove the class "+name, err) }
	var n int64
	if err := w.QueryRowContext(ctx, "SELECT count(*) FROM "+quote(c.history)).Scan(&n); err != nil {
		return fail(err)
	}
	ddl := c.dropViewDDL()
	if n == 0 {
		// The table of a list an earlier version had goes too.
		ddl = c.dropDDL()
		seen := map[string]bool{}
		for _, old := range s.versions[strings.ToUpper(name)] {
			for _, ch := range old.children {
				if !seen[ch.table] {
					seen[ch.table] = true
					ddl = append(ddl, "DROP TABLE IF EXISTS "+quote(ch.table))
				}
			}
		}
	}
	for _, d := range ddl {
		if err := s.makes(ctx, w, d); err != nil {
			return fail(err)
		}
	}
	if _, err := w.ExecContext(ctx, "DELETE FROM classes WHERE name = ? COLLATE NOCASE", name); err != nil {
		return fail(err)
	}
	// The row that waits for the next moment of a schedule, and the
	// follows of its documents, have nothing left to bring.
	if _, err := w.ExecContext(ctx, "DELETE FROM outbox WHERE class = ? AND doc_id = '' AND status = ?", name, ActionPending); err != nil {
		return fail(err)
	}
	if err := recordRemoval(ctx, w, DefinitionClass, name, c.cls.Version, by, now.Unix()); err != nil {
		return false, err
	}
	return n > 0, s.dropWords(ctx, model.WordsOfClass, name, by, now)
}

// dropWords takes away the words of what is removed: their versions stay,
// and each that was still in use records its removal as remove_words does.
func (s *Store) dropWords(ctx context.Context, kind, target string, by Principal, now time.Time) error {
	for _, k := range s.wordsOrder {
		if wd := s.words[k]; wd.kind == kind && strings.EqualFold(wd.target, target) && !wd.removed {
			if err := recordRemoval(ctx, s.writer, DefinitionWords, wd.name(), wd.version, by, now.Unix()); err != nil {
				return err
			}
		}
	}
	if _, err := s.writer.ExecContext(ctx, "UPDATE words SET removed = 1, updated_at = ? WHERE kind = ? AND target = ? COLLATE NOCASE", now.Unix(), kind, target); err != nil {
		return storageErr("remove the words of "+target, err)
	}
	return nil
}

// dropTable takes a table out of the database inside the removal's
// transaction. The history of its rows goes with them (ADR-0099, step 3);
// who changed them, in fado_table_changes, stays.
func (s *Store) dropTable(ctx context.Context, t *table, by Principal, now time.Time) error {
	w := s.writer
	for _, ddl := range append(t.dropDDL(), t.dropHistoryDDL()...) {
		if err := s.makes(ctx, w, ddl); err != nil {
			return storageErr("drop the table "+t.def.Name, err)
		}
	}
	if _, err := w.ExecContext(ctx, "DELETE FROM tables_registry WHERE name = ? COLLATE NOCASE", t.def.Name); err != nil {
		return storageErr("remove the table "+t.def.Name, err)
	}
	// The token of its rows goes with them (ADR-0094), and the moment
	// its history began (ADR-0099, step 3).
	if _, err := w.ExecContext(ctx, "DELETE FROM metadata WHERE key IN (?, ?)", rowsKey+strings.ToUpper(t.def.Name), historyKey+strings.ToUpper(t.def.Name)); err != nil {
		return storageErr("remove the table "+t.def.Name, err)
	}
	if err := recordRemoval(ctx, w, DefinitionTable, t.def.Name, t.def.Version, by, now.Unix()); err != nil {
		return err
	}
	return s.dropWords(ctx, model.WordsOfTable, t.def.Name, by, now)
}

// forget takes what a committed removal took away out of the store's
// memory. A class whose tables stay is kept among the removed: the check
// of the log reads its histories, and a class defined again under its
// name is its next version. The caller holds mu and cmu.
func (s *Store) forget(r *removing, kept map[string]bool) {
	s.defined++
	s.closePlans()
	s.filters.clear()
	s.watch = nil
	without := func(list []string, gone string) []string {
		out := make([]string, 0, len(list))
		for _, n := range list {
			if !strings.EqualFold(n, gone) {
				out = append(out, n)
			}
		}
		return out
	}
	words := func(kind, target string) {
		for _, k := range s.wordsOrder {
			if wd := s.words[k]; wd.kind == kind && strings.EqualFold(wd.target, target) && !wd.removed {
				gone := *wd
				gone.removed = true
				s.words[k] = &gone
			}
		}
	}
	for _, c := range r.classes {
		key := strings.ToUpper(c.cls.Name)
		query.Forget(c.cls)
		delete(s.classes, key)
		s.order = without(s.order, c.cls.Name)
		words(model.WordsOfClass, c.cls.Name)
		if kept[c.cls.Name] {
			s.removed[key] = c
			continue
		}
		for _, v := range s.versions[key] {
			v.close()
		}
		delete(s.versions, key)
	}
	for _, t := range r.tables {
		t.close()
		delete(s.tables, strings.ToUpper(t.def.Name))
		s.tableOrder = without(s.tableOrder, t.def.Name)
		words(model.WordsOfTable, t.def.Name)
	}
	if len(r.tables) > 0 {
		s.keepSources()
	}
	if r.app != nil {
		delete(s.apps, strings.ToUpper(r.app.Name))
		s.appOrder = without(s.appOrder, r.app.Name)
	}
}
