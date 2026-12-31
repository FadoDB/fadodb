package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/state"
)

// Transition moves a document along the named transition, with the
// assignments in values applied in the same commit (ADR-0040): the
// assignments, the recalculation, the guard over the recalculated
// document, the eventless transitions, the writes. The commit is version
// N+1 with one event of kind transition; every eventless transition that
// fires after it is a further commit in the same transaction, a version
// of its own with the same values and the new state. A transition that
// cannot happen is refused before anything is written, with
// unknown_transition, wrong_state, guard_false, too_many_transitions or
// terminal.
func (s *Store) Transition(ctx context.Context, class, id, name string, values Values, opts ...Option) (*Document, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	res, err := s.commit(ctx, command{op: opTransition, c: c, id: id, transition: name, values: values, o: apply(opts)})
	if err != nil {
		return nil, err
	}
	return res.doc, nil
}

// Transitions lists the named transitions leaving the document's state,
// in definition order, each with whether the principal may take it now
// and, when not, why (ADR-0040, ADR-0041): forbidden when the
// transition's access rule is not TRUE for the principal, else
// guard_false, with the rule's or the guard's error when it errored. A
// timed transition is listed with the moment it fires (ADR-0047, item
// 8), one without a name too, which nobody takes. It evaluates them over
// the stored document and writes nothing. Eventless transitions are not
// listed. The rules and guards run on the writer's VM, since they may
// look a table up through the writer's statements, so the listing takes
// the writer's turn; it is short.
func (s *Store) Transitions(ctx context.Context, class, id string, opts ...Option) ([]TransitionInfo, error) {
	c, e := s.class(class)
	if e != nil {
		return nil, e
	}
	o, e := s.asked(ctx, opts, c.cls.Name)
	if e != nil {
		return nil, e
	}
	out, r, err := s.transitionsTurn(ctx, c, id, o)
	if err != nil {
		return nil, err
	}
	if err := s.logRead(ctx, o, r); err != nil {
		return nil, err
	}
	return out, nil
}

// transitionsTurn is the writer's part of Transitions. The entry is what
// the listing showed past a rule.
func (s *Store) transitionsTurn(ctx context.Context, c *class, id string, o options) ([]TransitionInfo, *readLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, nil, errf(CodeClosed, "", "the store is closed")
	}
	// The listing returns no document, so it reads who made it only when
	// a formula of the class asks.
	read := c.w.selectLean
	if c.who {
		read = c.w.selectCurrent
	}
	row, err := c.scanW(read.QueryRowContext(ctx, id), !c.who)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil, noDocument(c, id)
		}
		return nil, nil, storageErr("read the document", err)
	}
	ctxOf := contextOf(o.principal, s.clock(o))
	evalCtx := &ctxOf
	evalCtx.State, evalCtx.ID = row.state, row.id
	// A document the caller may not see does not exist for them
	// (ADR-0049, item 3). A content administrator sees it past the rule
	// only with a reason, which the log of reads keeps (ADR-0067).
	var r *readLog
	if ok, _ := s.wev.may(c, ruleRead, row, evalCtx); !ok && !(c.brought && o.principal.content()) {
		switch {
		case !o.principal.content():
			return nil, nil, noDocument(c, id)
		case o.reason == "":
			return nil, nil, reasonToRead(o.principal, "the document "+id+" of "+c.cls.Name, "/access/read")
		}
		r = newRead("transitions", c)
		r.saw(id, "/access/read")
	}
	out := []TransitionInfo{}
	if c.cls.States != nil {
		out = s.listTransitions(c, row, evalCtx, o.principal, false)
	}
	return out, r, nil
}

// listTransitions is the listing of Transitions and Preview over a row in
// its state, which evalCtx.State names, for the principal: the access
// rule first, then the guard, and for a timed transition the moment it
// fires. fresh says the command being previewed began the row's stay.
func (s *Store) listTransitions(c *class, row *docRow, evalCtx *formula.Context, p Principal, fresh bool) []TransitionInfo {
	out := make([]TransitionInfo, 0, len(c.cls.Transitions))
	for _, t := range c.cls.Transitions {
		if !state.From(t, row.state) || (t.Name == "" || t.Automatic) && !t.Timed() {
			continue
		}
		info := TransitionInfo{Name: t.Name, To: t.To}
		if t.Timed() {
			at, ok := s.timerOf(c, t, row, evalCtx, fresh)
			if info.FiresAt = at; t.Name == "" || t.Automatic {
				// Nobody takes it: it is listed for its moment alone, and
				// not at all when that never comes.
				if ok {
					out = append(out, info)
				}
				continue
			}
		}
		if p.For != "" && c.cls.InPersonTransition(t, row.state) {
			// A step kept in person is not the caller's to take while it
			// acts for somebody (ADR-0124, item 7).
			e := inPersonRefusal(c, t, opTransition, row.state, p)
			info.Code, info.Message, info.InPerson = CodeForbidden, e.Message, true
			out = append(out, info)
			continue
		}
		if ok, err := s.permitted(&s.wev, c, t, row, evalCtx); !ok {
			if c.brought || !p.content() {
				info.Code = CodeForbidden
				if err != nil {
					info.Message = "the rule failed: " + guardFailure(err)
				}
				if p.Outside {
					info.Message = plainTransition(c, t, row.state)
				}
				out = append(out, info)
				continue
			}
			// A content administrator may take it past the rule, with a
			// reason: the listing says which rule that would lift
			// (ADR-0052, item 4).
			info.Override = transitionRulePath(c, t)
		}
		// What the guard needs from outside is brought first, as the move
		// would bring it (ADR-0078, item 4), over a copy of the row that
		// is thrown away: the listing writes nothing. A transition is
		// offered, or not, by the number the move would see.
		over := row
		if brought := c.before[t]; len(brought) > 0 {
			over = row.clone()
			var failed *Error
			var errs []*Error
			for _, cv := range brought {
				if failed = s.bringBefore(c, cv, t, over, evalCtx, evalCtx.Now, true, &errs); failed != nil {
					break
				}
			}
			if failed != nil {
				if s.wev.shownRow != nil {
					clear(s.wev.shown)
					s.wev.shownRow = nil
				}
				info.Code, info.Message = failed.Code, failed.Message
				out = append(out, info)
				continue
			}
		}
		held, err := s.holds(c, t, over, evalCtx)
		if s.wev.shownRow != nil {
			clear(s.wev.shown)
			s.wev.shownRow = nil
		}
		switch {
		case held:
			info.Enabled = true
		case err != nil:
			info.Code, info.Message = CodeGuardFalse, "the guard failed: "+guardFailure(err)
		default:
			info.Code = CodeGuardFalse
		}
		if !held && p.Outside {
			info.Message = plainGuard(c, t)
		}
		out = append(out, info)
	}
	return out
}

// holds evaluates a transition's guard over the row: TRUE holds; FALSE, a
// blank, another type and an error do not (ADR-0019), the error returned
// for the message. A transition without a guard holds.
func (s *Store) holds(c *class, t *model.Transition, row *docRow, evalCtx *formula.Context) (bool, error) {
	if t.Guard == nil {
		return true, nil
	}
	val, err := s.evalRaw(c, t.Guard, row, evalCtx)
	if err != nil {
		return false, err
	}
	return val.Truth(), nil
}

// timerOf answers the moment a timed transition fires for the row, in
// seconds (ADR-0047, item 9): the entry into its state and the after, or
// what the at gives, a date as the first instant of its day in UTC. ok is
// false when it never comes: the at is blank, or failed.
//
// fresh says the command being computed began the row's stay. An after
// then counts from the command's moment. In a commit that is the time of
// the entry itself. A preview at a chosen moment stamps the entry with
// the database's clock (ADR-0042) and asks what a commit at its moment
// would do: for that commit the stay begins at that moment, and the
// after has not come.
func (s *Store) timerOf(c *class, t *model.Transition, row *docRow, evalCtx *formula.Context, fresh bool) (at int64, ok bool) {
	if t.After > 0 {
		entered := row.life.EnteredAt
		if fresh {
			entered = evalCtx.Now
		}
		return entered + t.After, true
	}
	val, err := s.evalRaw(c, t.At, row, evalCtx)
	if err != nil {
		return 0, false
	}
	switch val.Kind() {
	case formula.KindDate:
		return val.Days() * 86400, true
	case formula.KindDateTime:
		return val.Secs(), true
	}
	return 0, false
}

// fires reports whether a transition of the chain fires for the row at
// the context's moment (ADR-0047, item 10): an eventless one when its
// guard holds, a timed one when its time has come and its guard, if it
// has one, holds too.
func (s *Store) fires(c *class, t *model.Transition, row *docRow, evalCtx *formula.Context, fresh bool) bool {
	if t.Timed() {
		if at, ok := s.timerOf(c, t, row, evalCtx, fresh); !ok || at > evalCtx.Now {
			return false
		}
	}
	held, _ := s.holds(c, t, row, evalCtx)
	return held
}

// guard refuses the command when the named transition's guard does not
// hold over the recalculated document; evalCtx.State is the state the
// transition leaves. brought are the variables that were brought for
// the guard (ADR-0078, item 4): the refusal says what each was, for a
// caller who may read it, since the document on the caller's screen may
// still show the value of an earlier version.
func (s *Store) guard(c *class, t *model.Transition, row *docRow, evalCtx *formula.Context, brought []*cvar, p Principal) *Error {
	held, err := s.holds(c, t, row, evalCtx)
	if held {
		return nil
	}
	where := "the document in " + evalCtx.State
	if t.Making && row.version == 1 {
		// A making is asked over the document as it would be (ADR-0131,
		// item 4): nothing is in that state yet.
		where = "the document it would make in " + evalCtx.State
	}
	msg := fmt.Sprintf("the guard of %s is not TRUE for %s", t.Name, where)
	if err != nil {
		msg = fmt.Sprintf("the guard of %s failed for %s: %s", t.Name, where, guardFailure(err))
	}
	e := hintf(CodeGuardFalse, "", msg, "the guard: "+t.GuardSrc)
	if p.Outside {
		// The guard's text stays with the class (ADR-0127, item 2).
		e = plainRefusal(CodeGuardFalse, "", plainGuard(c, t))
	}
	e.ruled("/transitions/" + t.Name + "/guard")
	if len(brought) > 0 {
		cells := c.cells(row.state)
		for _, cv := range brought {
			if cv.leaf < 0 && cv.child == nil {
				continue
			}
			// What the caller may not read is left out of what they are
			// told, and kept in the entry (ADR-0136), whose readers are
			// asked their own rights.
			told := &e.Brought
			if c.rights != nil && cells[cv.idx].read != nil {
				if may, _ := s.wev.allowed(c, cells[cv.idx].read, row, evalCtx); !may {
					told = &e.at.brought
				}
			}
			if *told == nil {
				*told = &Values{}
			}
			if cv.child != nil {
				// A list that is kept (item 5): the rows the guard saw.
				rows, _ := s.wev.listRows(c, cv.child, row)
				(**told)[cv.v.Name] = cv.child.out(rows)
				continue
			}
			(**told)[cv.v.Name] = valueOut(row.vals[cv.leaf])
		}
	}
	return e
}

// guardFailure words a guard's evaluation error: its code and offset.
func guardFailure(err error) string {
	if ee, ok := err.(*formula.EvalError); ok {
		if ee.Pos >= 0 {
			return fmt.Sprintf("%s at offset %d", ee.Code, ee.Pos)
		}
		return ee.Code
	}
	return err.Error()
}

// namedTransition finds the named transition of a class, whatever state
// a document is in: unknown_transition when the class has none of that
// name.
func namedTransition(c *class, name string) (*model.Transition, *Error) {
	cls := c.cls
	if cls.States == nil || len(state.Names(cls)) == 0 {
		return nil, hintf(CodeUnknownTransition, "", cls.Name+" has no named transitions", "declare states and transitions in the class")
	}
	t := state.Named(cls, name)
	if t == nil {
		// The hint offers what a caller may take: an automatic transition
		// nobody takes by name (ADR-0116, item 9).
		var asked []string
		for _, n := range state.Names(cls) {
			if tr := state.Named(cls, n); tr != nil && !tr.Automatic {
				asked = append(asked, n)
			}
		}
		return nil, hintf(CodeUnknownTransition, "", fmt.Sprintf("%s has no transition %q", cls.Name, name), "the transitions are: "+strings.Join(asked, ", "))
	}
	return t, nil
}

// resolveMaking finds the making a create takes (ADR-0131, items 3 and
// 5): the one of the name given, and the making create when none is
// given. It answers nil for the making create of a class that names an
// initial state and does not write the making itself: the create of
// every class before a class could write its own. A class that has no
// making create refuses a create that names none with required, and its
// makings in the hint; a name that is no making of the class is refused
// with unknown_transition. unmade says a preview named no making of a
// class that has no create: it is of the class before any making, and
// nothing is refused.
func resolveMaking(c *class, name string, preview bool) (t *model.Transition, unmade bool, e *Error) {
	cls := c.cls
	if name == "" || strings.EqualFold(name, model.MoveCreate) {
		if t = cls.Making(model.MoveCreate); t != nil || cls.States.Initial != "" {
			return t, false, nil
		}
		if name == "" {
			if preview {
				return nil, true, nil
			}
			return nil, false, &Error{Code: CodeRequired, Path: "/transition", Message: cls.Name + " has no making " + model.MoveCreate + ": a create of it names the making it takes",
				Hint: `give "transition"; the makings of ` + cls.Name + ": " + strings.Join(cls.Makings(), ", ")}
		}
	} else if t = cls.Making(name); t != nil {
		return t, false, nil
	}
	hint := cls.Name + " has no making of its own"
	if makings := cls.Makings(); len(makings) > 0 {
		hint = "the makings of " + cls.Name + ": " + strings.Join(makings, ", ")
	}
	return nil, false, hintf(CodeUnknownTransition, "", fmt.Sprintf("%s has no making %q", cls.Name, name), hint)
}

// listMakings is the listing of the makings of a class for a preview of
// a create (ADR-0131, item 15): create first, where the class has it
// without writing it, then the makings it writes, in its order. Each is
// asked over the document as that making would make it: row is the
// previewed document, and for a making into another state its formulas
// are worked out again with STATE() that state. Who may take it is the
// line of the making, and the create rule for one that has none; then
// its guard, with what the guard needs brought first, over a copy that
// is thrown away.
func (s *Store) listMakings(c *class, row *docRow, dirty []bool, cmd *command, evalCtx *formula.Context) []TransitionInfo {
	cls, p := c.cls, cmd.o.principal
	out := make([]TransitionInfo, 0, len(cls.Transitions)+1)
	offer := func(t *model.Transition, name, to string) {
		info := TransitionInfo{Name: name, To: to}
		over := row
		if row.state != to {
			over = row.clone()
			over.state = to
			evalCtx.State = to
			var errs []*Error
			if err := s.recalc(c, over, dirty, true, evalCtx, true, &errs); err != nil {
				info.Code, info.Message = err.Code, err.Message
				out = append(out, info)
				return
			}
		}
		evalCtx.State = to
		if p.For != "" && inPersonKept(c, t, opCreate, "") {
			e := inPersonRefusal(c, t, opCreate, "", p)
			info.Code, info.Message, info.InPerson = CodeForbidden, e.Message, true
			out = append(out, info)
			return
		}
		rule, path := (*formula.Program)(nil), "/access/"+ruleCreate.String()
		if t != nil {
			if rule = transitionRule(c, t); rule != nil {
				path = "/access/transition/" + t.Name
			}
		}
		var ok bool
		var err error
		if rule == nil {
			ok, err = s.wev.may(c, ruleCreate, over, evalCtx)
		} else if val, e := s.wev.run(c, rule, over, evalCtx); e != nil {
			err = e
		} else {
			ok = val.Truth()
		}
		if !ok {
			if c.brought || !p.content() {
				info.Code = CodeForbidden
				if err != nil {
					info.Message = "the rule failed: " + guardFailure(err)
				}
				if p.Outside {
					info.Message = plainMaking(c, t)
				}
				out = append(out, info)
				return
			}
			info.Override = path
		}
		if t == nil {
			info.Enabled = true
			out = append(out, info)
			return
		}
		if brought := c.before[t]; len(brought) > 0 {
			if over == row {
				over = row.clone()
			}
			var errs []*Error
			for _, cv := range brought {
				if failed := s.bringBefore(c, cv, t, over, evalCtx, evalCtx.Now, true, &errs); failed != nil {
					info.Code, info.Message = failed.Code, failed.Message
					out = append(out, info)
					return
				}
			}
		}
		held, err := s.holds(c, t, over, evalCtx)
		switch {
		case held:
			info.Enabled = true
		case err != nil:
			info.Code, info.Message = CodeGuardFalse, "the guard failed: "+guardFailure(err)
		default:
			info.Code = CodeGuardFalse
		}
		if !held && p.Outside {
			info.Message = plainGuard(c, t)
		}
		out = append(out, info)
	}
	if cls.DefaultCreate() {
		offer(nil, model.MoveCreate, cls.States.Initial)
	}
	for _, t := range cls.Transitions {
		if t.Making && t.Name != "" && t.To != "" {
			offer(t, t.Name, t.To)
		}
	}
	if s.wev.shownRow != nil {
		clear(s.wev.shown)
		s.wev.shownRow = nil
	}
	evalCtx.State = row.state
	return out
}

// resolveTransition finds the named transition a command means and
// checks that it leaves the document's state (ADR-0040).
func resolveTransition(c *class, name, from string, p Principal) (*model.Transition, *Error) {
	cls := c.cls
	t, e := namedTransition(c, name)
	if e != nil {
		return nil, e
	}
	if t.Automatic {
		// Nobody takes it by name (ADR-0116, item 9).
		if p.Outside {
			label, _ := c.transitionWords(t)
			return nil, plainRefusal(CodeForbidden, "", label+" is taken by the engine by itself, not by a caller.").ruled("/transitions/" + t.Name)
		}
		return nil, hintf(CodeForbidden, "", t.Name+" is automatic: the engine takes it by itself when its guard holds", "the guard: "+t.GuardSrc).ruled("/transitions/" + t.Name)
	}
	if t.Making && len(t.From) == 0 {
		// A making that leaves no state (ADR-0131, item 2): a create
		// takes it, and no document that exists does.
		return nil, hintf(CodeWrongState, "", fmt.Sprintf("%s makes a document, and leaves no state; the document is in %s", t.Name, from),
			`a create takes it, with "transition": "`+t.Name+`"`)
	}
	if !state.From(t, from) {
		hint := "no transition leaves " + from
		if leaving := state.Leaving(cls, from); len(leaving) > 0 {
			names := make([]string, len(leaving))
			for i, l := range leaving {
				names[i] = l.Name
			}
			hint = "the transitions leaving " + from + ": " + strings.Join(names, ", ")
		}
		return nil, hintf(CodeWrongState, "", fmt.Sprintf("%s leaves %s; the document is in %s", t.Name, strings.Join(t.From, " or "), from), hint)
	}
	return t, nil
}
