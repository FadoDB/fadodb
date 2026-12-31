package store

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// checkRefs refuses a commit that sets a ref to a document which is not
// there, or which the caller may not read (ADR-0076, item 11). The
// answer is unknown_document either way, in the words get uses, so that
// setting a pointer tells nobody what exists. Only a pointer this commit
// sets to another document than it held is asked about: one the document
// held already is not checked again when other values change. A write of
// the engine's own is asked only whether the document is there, since
// no caller reads through it. In a preview the refusal is recorded and
// the commit goes on.
func (s *Store) checkRefs(ctx context.Context, c *class, cmd *command, before, after *docRow, dirty []bool, kids map[*child][]childRow, evalCtx *formula.Context, res *result) *Error {
	if len(c.refs) == 0 && !c.names && !hasRefs(kids) {
		return nil
	}
	tell := func(e *Error) *Error {
		if e == nil || !cmd.preview {
			return e
		}
		res.errs = append(res.errs, e)
		return nil
	}
	if c.names {
		if e := s.checkNames(c, before, after, dirty, kids, tell, nil); e != nil {
			return e
		}
	}
	for _, rl := range c.refs {
		if !dirty[rl.cv.idx] {
			continue
		}
		v := after.vals[rl.leaf]
		if v.IsBlank() || before != nil && beforeHeld(before, after, rl.leaf, v) {
			continue
		}
		as, e := s.pointsAtOne(ctx, cmd, c.leaves[rl.leaf].path, v.Str(), evalCtx)
		if e := tell(e); e != nil {
			return e
		}
		if e == nil && rl.cv.v.Choices != "" && !cmd.engine {
			cmd.choices = append(cmd.choices, choiceDue{v: rl.cv.v, ref: v.Str()})
		}
		if as != "" {
			after.vals[rl.leaf] = formula.Ref(as)
		}
	}
	for ch, rows := range kids {
		if len(ch.refs) == 0 || !dirty[ch.idx] {
			continue
		}
		for i, r := range rows {
			for _, li := range ch.refs {
				if r[li].IsBlank() {
					continue
				}
				path := fmt.Sprintf("%s[%d]", ch.v.Name, i)
				if p := ch.leaves[li].path; p != "" && p != "value" {
					path += "." + p
				}
				as, e := s.pointsAtOne(ctx, cmd, path, r[li].Str(), evalCtx)
				if e := tell(e); e != nil {
					return e
				}
				if as != "" {
					r[li] = formula.Ref(as)
				}
			}
		}
	}
	return nil
}

// checkNames refuses a value of the type definition that names none, or
// one the database does not have (ADR-0133, item 9). A value the document
// held already is not asked again. With tx given, what the one transaction
// of an import defines is there too.
func (s *Store) checkNames(c *class, before, after *docRow, dirty []bool, kids map[*child][]childRow, tell func(*Error) *Error, tx *inOne) *Error {
	one := func(variable, value string) *Error {
		l, ok := model.ParseDefinitionName(value)
		if !ok {
			return hintf(CodeBadValue, variable, strconv.Quote(value)+" names no definition", "write "+model.DefinitionForms)
		}
		key := strings.ToUpper(l.Name)
		switch l.Kind {
		case model.LinkApp:
			if _, ok := s.apps[key]; !ok && (tx == nil || !tx.apps[key]) {
				return errf(CodeUnknownApp, variable, "the database has no app %s", l.Name)
			}
		case model.LinkClass:
			if _, ok := s.classes[key]; !ok && (tx == nil || tx.classes[key] == nil) {
				return errf(CodeUnknownClass, variable, "the database has no class %s", l.Name)
			}
		default:
			if _, ok := s.tables[key]; !ok && (tx == nil || tx.tables[key] == nil) {
				return errf(CodeUnknownTable, variable, "the database has no table %s", l.Name)
			}
		}
		return nil
	}
	for _, cv := range c.vars {
		if !cv.v.Names || !dirty[cv.idx] {
			continue
		}
		if cv.child != nil {
			for i, r := range kids[cv.child] {
				if r[0].IsBlank() {
					continue
				}
				if e := tell(one(fmt.Sprintf("%s[%d]", cv.v.Name, i), r[0].Str())); e != nil {
					return e
				}
			}
			continue
		}
		v := after.vals[cv.leaf]
		if v.IsBlank() || before != nil && beforeHeld(before, after, cv.leaf, v) {
			continue
		}
		if e := tell(one(cv.v.Name, v.Str())); e != nil {
			return e
		}
	}
	return nil
}

// hasRefs reports whether a composite the commit was given has a leaf
// that points at a document.
func hasRefs(kids map[*child][]childRow) bool {
	for ch := range kids {
		if len(ch.refs) > 0 {
			return true
		}
	}
	return false
}

// beforeHeld reports whether the row held the same pointer before the
// commit, in the same layout.
func beforeHeld(before, after *docRow, leaf int, v formula.Value) bool {
	if before.classVersion != after.classVersion || leaf >= len(before.vals) {
		return false
	}
	was := before.vals[leaf]
	return !was.IsBlank() && was.Str() == v.Str()
}

// pointsAtOne answers whether the pointer names a document that is there
// and that the caller of the command may read. as is how the pointer is
// kept when the caller wrote the class in another case than its
// definition does, and "" when it is kept as written: one document has
// one pointer, which REF() and a list of what points at it compare with.
func (s *Store) pointsAtOne(ctx context.Context, cmd *command, variable, ref string, evalCtx *formula.Context) (as string, refused *Error) {
	name, id, _ := strings.Cut(ref, ":")
	gone := func() (string, *Error) {
		return "", errf(CodeUnknownDocument, variable, "no document %s of class %s", id, name)
	}
	t, e := s.class(name)
	if e != nil || t.w.selectCurrent == nil {
		return gone()
	}
	if name != t.cls.Name {
		as = t.cls.Name + ":" + id
	}
	// The row is read without who made it unless a formula of the class
	// pointed at asks for that, as a listing of transitions reads it.
	read := t.w.selectLean
	if t.who {
		read = t.w.selectCurrent
	}
	// A batch of creates on Postgres read the documents it points at
	// ahead.
	row := s.aheadRow(t, id, !t.who)
	if row == nil {
		var err error
		if row, err = t.scanW(read.QueryRowContext(ctx, id), !t.who); err != nil {
			if err == sql.ErrNoRows {
				return gone()
			}
			return "", &Error{Code: CodeStorage, Variable: variable, Message: "read the document the ref points at: " + err.Error()}
		}
	}
	if cmd.engine || t.brought && cmd.o.principal.content() {
		return as, nil
	}
	// The read rule of the class pointed at, over that document, for this
	// caller: a document they may not read is not there for them.
	seen := *evalCtx
	seen.State, seen.ID, seen.Doc = row.state, row.id, nil
	if ok, _ := s.wev.may(t, ruleRead, row, &seen); !ok {
		return gone()
	}
	return as, nil
}

// choiceDue is a pointer a command set, to be asked of its variable's
// list once the values of the document are worked out (ADR-0128).
type choiceDue struct {
	v   *model.Variable
	ref string
}

// askChoices asks each pointer the command set whether its document is
// one of its variable's choices, over the document with the values the
// command gave and the ones worked out from them, before the guard of a
// transition (ADR-0128, item 3). A preview records a refusal and goes
// on.
func (s *Store) askChoices(ctx context.Context, c *class, cmd *command, after *docRow, res *result) *Error {
	for _, due := range cmd.choices {
		e := s.isChoice(ctx, c, cmd, due.v, after, due.ref)
		if e == nil {
			continue
		}
		if !cmd.preview {
			return e
		}
		res.errs = append(res.errs, e)
	}
	cmd.choices = cmd.choices[:0]
	return nil
}

// isChoice refuses a pointer set to a document that is not a row of the
// list its variable names as its choices (ADR-0128, item 3). The list
// is asked as the command live asks it, for the caller and over the
// document as the commit leaves it, with the chosen id on top: so the
// read rule of the source and the caller's rights decide here as they
// decide what the list shows. The answer for a document outside the
// list is not_in_values, the one a text outside its values gets.
func (s *Store) isChoice(ctx context.Context, c *class, cmd *command, v *model.Variable, after *docRow, ref string) *Error {
	lv, ok := c.cls.Variable(v.Choices)
	if !ok || lv.Query == nil {
		return nil
	}
	q := lv.Query
	_, id, _ := strings.Cut(ref, ":")
	out := func() *Error {
		return hintf(CodeNotInValues, v.Name, fmt.Sprintf("%s is not one of the choices of %s", ref, v.Name),
			"the choices are the documents of the list "+lv.Name+", read with the command live")
	}
	src, e := s.class(q.Source)
	if e != nil {
		return out()
	}
	on, err := listOn(c, q, after)
	if err != nil {
		return &Error{Code: CodeStorage, Variable: v.Name, Message: "read the choices of " + v.Name + ": " + err.Error()}
	}
	f := Filter{Class: src.cls.Name, Where: `ID() = "` + strings.ReplaceAll(id, `"`, `""`) + `"`, Limit: 1}
	plan, err := s.compileOn(f, on, src.cls, s.sources(), caller(cmd.o, src))
	if err != nil {
		return &Error{Code: CodeStorage, Variable: v.Name, Message: "ask the choices of " + v.Name + ": " + err.Error()}
	}
	if plan.Fields == nil {
		plan.Fields = []string{}
	}
	found, _, err := s.find(ctx, src, cmd.o, plan, "live", false)
	if err != nil {
		return &Error{Code: CodeStorage, Variable: v.Name, Message: "ask the choices of " + v.Name + ": " + err.Error()}
	}
	if len(found) == 0 {
		return out()
	}
	return nil
}
