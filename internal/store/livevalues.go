package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/query"
)

// A class without states keeps no document, so a live variable of it is
// read on values the caller gives (ADR-0135, items 7 to 9). They are what
// a caller would give a document: those left out have their defaults, the
// computed variables are worked out, and the live variable is worked out
// on that. Nothing is made: no document, no event, no id. The read runs
// on a reader's evaluator beside the writer, so it waits for no commit,
// and what a formula looks up, it looks up with the eyes of the reader,
// as every live value does (ADR-0076, item 2).

// livePlace refuses a read that names a document where the class keeps
// none, and values where it keeps some.
func livePlace(c *class, r LiveRead) *Error {
	if c.cls.States == nil {
		if r.ID != "" {
			return hintf(CodeNotAllowed, "", c.cls.Name+" declares no states and keeps no documents, so its live variables are read on values and not on an id",
				`leave the id out, and give what the document would hold under "values"`)
		}
		return nil
	}
	if r.Values != nil {
		return hintf(CodeNotAllowed, "", c.cls.Name+" has states, so its live variables are read on a document it keeps and not on values",
			"name the document by its id and leave the values out")
	}
	if r.ID == "" {
		return hintf(CodeNotAllowed, "", c.cls.Name+" has states, so its live variables are read on a document it keeps", "name the document by its id")
	}
	return nil
}

// liveGiven works a live variable out on the values given, for the
// caller. It answers the value of a variable that is one value, and for a
// list what its condition reads of the values.
func (s *Store) liveGiven(ctx context.Context, c *class, cv *cvar, values Values, o options, lists []*cvar, opts []Option) (any, *query.On, error) {
	now := s.clock(o)
	row := &docRow{version: 1, classVersion: c.cls.Version, vals: make([]formula.Value, len(c.leaves)),
		life: formula.Life{Version: 1, CreatedAt: now, UpdatedAt: now, CreatedBy: o.principal.ID, UpdatedBy: o.principal.ID}}
	if len(c.triggered) > 0 {
		row.ats = make([]int64, len(c.triggered))
	}
	held := &liveHeld{row: row, ctx: contextOf(o.principal, now), on: make(map[string]*query.On, len(lists))}

	// The lists given are the row's to a formula that counts them.
	kids := make(map[*child][]childRow, len(c.children))
	for _, ch := range c.children {
		kids[ch] = nil
	}
	ev := s.reader()
	x := &figures{s: s, ctx: ctx, o: o, held: held}
	ev.vm.Executor, ev.shown, ev.shownRow = x, kids, row
	defer func() {
		ev.vm.Executor, ev.shown, ev.shownRow = nil, nil, nil
		s.release(ev)
	}()
	run := func(v *cvar, prog *formula.Program) (formula.Value, error) {
		// Whoever acts for somebody needs the substitution for each class
		// a formula looks in (ADR-0053).
		for i := range prog.Queries {
			if src, e := s.source(prog.Queries[i].Source); e == nil {
				if _, e := s.askedOf(ctx, opts, src); e != nil {
					return formula.Value{}, e
				}
			}
		}
		val, err := ev.run(c, prog, row, &held.ctx)
		if x.err != nil {
			return formula.Value{}, x.err
		}
		if err != nil {
			return formula.Value{}, evalErr(v.v.Name, err)
		}
		return val, nil
	}

	dirty := make([]bool, len(c.vars))
	if _, e := c.assign(row, kids, values, dirty, s.limits); e != nil {
		return nil, nil, e
	}
	if e := s.givenPointers(ctx, c, row, dirty, kids, o); e != nil {
		return nil, nil, e
	}
	// A default is what the variable starts with whoever reads it, and a
	// computed variable is worked out when something asked for reads it: a
	// lookup nobody needs here is not made.
	need := c.liveNeeds(cv, lists)
	for _, list := range [][]*cvar{c.defaults, c.order} {
		for _, v := range list {
			if v == nil || dirty[v.idx] || !need[v.idx] {
				continue
			}
			prog := v.v.Default
			if v.v.Computed {
				prog = v.v.Formula
			}
			val, err := run(v, prog)
			if err != nil {
				return nil, nil, err
			}
			fitted, e := fit(v.v, val)
			if e != nil {
				e.Variable = v.v.Name
				return nil, nil, e
			}
			row.vals[v.leaf] = fitted
		}
	}

	r := newRead("live", c)
	past := func(what, path string) *Error {
		if !o.principal.content() || c.brought {
			return nil
		}
		if o.reason == "" {
			return reasonToRead(o.principal, what, path)
		}
		// There is no document to note, only the rule.
		r.past, r.rules = true, append(r.rules, path)
		return nil
	}
	if ok, rerr := ev.may(c, ruleRead, row, &held.ctx); !ok && !(c.brought && o.principal.content()) {
		if !o.principal.content() {
			return nil, nil, forbiddenBy(c, ruleRead, o.principal, "", rerr)
		}
		if e := past(c.cls.Name, "/access/read"); e != nil {
			return nil, nil, e
		}
	}
	for _, v := range append([]*cvar{cv}, lists...) {
		if err := s.mayReadLive(ev, c, v, row, &held.ctx, o, "", past); err != nil {
			return nil, nil, err
		}
	}
	if err := s.logRead(ctx, o, r); err != nil {
		return nil, nil, err
	}

	if q := cv.v.Query; q != nil {
		on, err := listOn(c, q, row)
		return nil, on, err
	}
	for _, lv := range lists {
		on, err := listOn(c, lv.v.Query, row)
		if err != nil {
			return nil, nil, err
		}
		held.on[strings.ToUpper(lv.v.Name)] = on
	}
	val, err := run(cv, cv.v.Formula)
	if err != nil {
		return nil, nil, err
	}
	return valueOut(val), nil, nil
}

// liveNeeds are the variables a live variable and the rules over it read,
// by their place in the class: the ones a formula names, and what those
// are worked out from.
func (c *class) liveNeeds(cv *cvar, lists []*cvar) []bool {
	need := make([]bool, len(c.vars))
	var add func(name string)
	add = func(name string) {
		if i := strings.IndexByte(name, '.'); i >= 0 {
			name = name[:i]
		}
		v, ok := c.byName[strings.ToUpper(name)]
		if !ok || need[v.idx] {
			return
		}
		need[v.idx] = true
		for _, d := range v.deps {
			add(c.vars[d].v.Name)
		}
	}
	reads := func(p *formula.Program) {
		if p == nil {
			return
		}
		for i := range p.Slots {
			add(p.Slots[i].Name)
		}
	}
	reads(c.access[ruleRead])
	for _, v := range append([]*cvar{cv}, lists...) {
		for _, d := range v.deps {
			add(c.vars[d].v.Name)
		}
		if q := v.v.Query; q != nil {
			for _, name := range q.This {
				add(name)
			}
		}
		reads(v.v.Formula)
		if c.rights != nil {
			if rule := c.cells("")[v.idx].read; rule != nil {
				reads(rule.Formula)
			}
		}
	}
	return need
}

// givenPointers refuses values that point at a document which is not
// there or which the caller may not read, and names of definitions the
// database does not have, as a commit that sets them does (ADR-0076, item
// 11; ADR-0133, item 9), read beside the writer.
func (s *Store) givenPointers(ctx context.Context, c *class, row *docRow, dirty []bool, kids map[*child][]childRow, o options) *Error {
	if c.names {
		s.cmu.RLock()
		e := s.checkNames(c, nil, row, dirty, kids, func(e *Error) *Error { return e }, nil)
		s.cmu.RUnlock()
		if e != nil {
			return e
		}
	}
	for _, rl := range c.refs {
		if !dirty[rl.cv.idx] || row.vals[rl.leaf].IsBlank() {
			continue
		}
		as, e := s.givenPointer(ctx, c.leaves[rl.leaf].path, row.vals[rl.leaf].Str(), o)
		if e != nil {
			return e
		}
		row.vals[rl.leaf] = formula.Ref(as)
	}
	for ch, rows := range kids {
		for i, r := range rows {
			for _, li := range ch.refs {
				if r[li].IsBlank() {
					continue
				}
				path := fmt.Sprintf("%s[%d]", ch.v.Name, i)
				if p := ch.leaves[li].path; p != "" && p != "value" {
					path += "." + p
				}
				as, e := s.givenPointer(ctx, path, r[li].Str(), o)
				if e != nil {
					return e
				}
				r[li] = formula.Ref(as)
			}
		}
	}
	return nil
}

// givenPointer answers the pointer as the database writes it, when it
// names a document the caller may read.
func (s *Store) givenPointer(ctx context.Context, variable, ref string, o options) (string, *Error) {
	name, id, _ := strings.Cut(ref, ":")
	gone := errf(CodeUnknownDocument, variable, "no document %s of class %s", id, name)
	t, e := s.class(name)
	if e != nil || t.r.getCurrent == nil {
		return "", gone
	}
	row, err := t.scanRow(t.r.getCurrent.QueryRowContext(ctx, id), false)
	if err == sql.ErrNoRows {
		return "", gone
	}
	if err != nil {
		return "", &Error{Code: CodeStorage, Variable: variable, Message: "read the document the ref points at: " + err.Error()}
	}
	vc, row, err := s.underVersion(ctx, t, row, false)
	if err != nil {
		return "", &Error{Code: CodeStorage, Variable: variable, Message: "read the document the ref points at: " + err.Error()}
	}
	if !s.seesRow(t, vc, row, o) {
		return "", gone
	}
	return t.cls.Name + ":" + id, nil
}

// livesOn says what a live variable is read on, for its refusals.
func livesOn(v *model.Variable, id, class string) string {
	if id == "" {
		return v.Name + " of " + class
	}
	return v.Name + " of the document " + id + " of " + class
}
