package store

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/query"
	"github.com/FadoDB/fadodb/internal/state"
)

// What waits for somebody (ADR-0123): the documents, in every class at
// once, that are not finished and that one person may change or move
// along a transition now. It is the question a person asks first, and
// an agent for them, and it is answered from the lines each class
// already has: its read rule, its update rule with the write rights of
// the state, and the rule and the guard of each named transition. The
// engine adds no rule of its own to them.

// WaitingAsk says what Waiting is asked: Class one class and App the
// classes of one app, each empty for all; Limit the most documents to
// answer, DefaultDocuments when it is 0 and MaxDocuments at the most,
// and Offset how many to skip.
type WaitingAsk struct {
	Class  string `json:"class,omitempty"`
	App    string `json:"app,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Offset int    `json:"offset,omitempty"`
}

// Waiting is what waits for somebody. For is whose it is: the caller,
// or whoever the caller acts for. Count is how many documents wait in
// the classes asked, and AtLeast says the engine stopped counting
// before the end, so that there may be more. Classes are the classes in
// which something waits, in the order they were defined, and Documents
// the page asked for, the longest waiting first; More says documents
// follow the last one.
type Waiting struct {
	For       string            `json:"for"`
	Count     int64             `json:"count"`
	AtLeast   bool              `json:"at_least,omitempty"`
	Classes   []WaitingClass    `json:"classes"`
	Documents []WaitingDocument `json:"documents"`
	More      bool              `json:"more"`
}

// WaitingClass is one class in which documents wait: how many, and
// whether that is all the engine counted. Agent is what the class asks
// an agent to do in the states in which a document of the page waits,
// by the state's name, as the class says it under the agent of its
// states (ADR-0143, item 7); it is left out when none of those states
// is an agent's.
type WaitingClass struct {
	Class   string                    `json:"class"`
	App     string                    `json:"app,omitempty"`
	Count   int64                     `json:"count"`
	AtLeast bool                      `json:"at_least,omitempty"`
	Agent   map[string]model.AgentDef `json:"agent,omitempty"`
}

// WaitingDocument is one document that waits, at the version the answer
// is of, which a command that changes or moves it names. Since is the
// moment it entered the state it is in, in seconds since the epoch, and
// CreatedBy who made it, empty when nobody was named. Change says
// the person may change a value of it now. Transitions are the
// transitions whose rule lets the person take them, in the order of the
// class, each as Transitions answers it: Enabled says whether its guard
// holds as the document stands, and Code why not. A guard does not
// decide whether a document waits: it is often the person's to
// satisfy, with a value they give with the move. Change holds, or
// there is a transition, for every document listed.
type WaitingDocument struct {
	Class string `json:"class"`
	ID    string `json:"id"`
	Title string `json:"title,omitempty"`
	// Link is the address the document opens at for people, as a
	// document's own (ADR-0111).
	Link  string `json:"link,omitempty"`
	State string `json:"state"`
	// Version and CreatedBy are here so that who shows the list needs no
	// second question for each document of it.
	Version   int64  `json:"version"`
	Since     int64  `json:"since"`
	CreatedBy string `json:"created_by,omitempty"`
	Change    bool   `json:"change"`
	// InPerson says, to a caller that acts for somebody, that a change of
	// the document in its state is kept in person (ADR-0124, item 7): it
	// waits for whoever they act for, themselves.
	InPerson    bool             `json:"in_person,omitempty"`
	Transitions []TransitionInfo `json:"transitions"`
}

// MaxWaitingOffset is the most documents a page of Waiting skips.
const MaxWaitingOffset = query.MaxLimit

// waitLook is how many documents of one state the engine asks one by
// one before it stops counting (ADR-0123, item 7): those a statement
// could not decide, and those of a caller who asks for somebody else.
// It is a variable so that a test reaches the end of it with few
// documents.
var waitLook = 1000

// waitListed, when a test sets it, runs once the documents of a page
// are found and before the VM is asked about each: where a test moves a
// document that a statement found a moment ago.
var waitListed func()

// waitCond is a condition over the documents of one state as a
// statement says it. sql is the predicate, "" when it holds of every
// document, and never says it holds of none. loose says the statement
// lets through more documents than the condition holds of, because a
// part of it could not be said in a statement: each document found is
// then asked by the VM. led says every way the condition can hold
// compares an indexed column.
type waitCond struct {
	sql   string
	args  []any
	never bool
	loose bool
	led   bool
}

// and is the condition that holds where both do.
func (a waitCond) and(b waitCond) waitCond {
	if a.never || b.never {
		return waitCond{never: true}
	}
	out := waitCond{loose: a.loose || b.loose, led: a.led || b.led, args: joined(a.args, b.args)}
	switch {
	case a.sql == "":
		out.sql = b.sql
	case b.sql == "":
		out.sql = a.sql
	default:
		out.sql = a.sql + " AND " + b.sql
	}
	return out
}

// or is the condition that holds where either does.
func (a waitCond) or(b waitCond) waitCond {
	switch {
	case a.never:
		return b
	case b.never:
		return a
	case a.sql == "" && !a.loose, b.sql == "" && !b.loose:
		// One of them holds of every document, and says so itself.
		return waitCond{}
	case a.sql == "" || b.sql == "":
		// One of them may hold of any document: every one is asked.
		return waitCond{loose: true}
	}
	return waitCond{sql: "(" + a.sql + " OR " + b.sql + ")", args: joined(a.args, b.args), loose: a.loose || b.loose, led: a.led && b.led}
}

// joined is two lists of parameters in a list of its own.
func joined(a, b []any) []any {
	if len(a)+len(b) == 0 {
		return nil
	}
	out := make([]any, 0, len(a)+len(b))
	return append(append(out, a...), b...)
}

// waitState is one state of a class in which a document may wait for
// the person, with the condition that says which do.
type waitState struct {
	name string
	cond waitCond
}

// waitHit is one document found waiting. judged says the VM was asked
// about it already, and change and steps are then what it answered.
type waitHit struct {
	c      *class
	order  int
	row    *docRow
	judged bool
	change bool
	steps  []TransitionInfo
}

// Waiting answers what waits for the caller, or for whoever the caller
// acts for (ADR-0123): in every class that has states, the documents
// that are in a state that is not final, that the person may read, and
// that they may change, by the update rule and the write rights of the
// state, or move, along a named transition whose rule lets them. The
// guard of a transition does not decide it: the answer says of each
// transition whether its guard holds now. The classes of the engine's
// own app are left out unless the call names one, or the app.
//
// The rules are asked as the person they are asked about, with the
// person's groups, and never past a rule: a content administrator is
// asked as anybody. A caller that acts for somebody is answered what
// waits for that one, and is shown only the documents it may read
// itself. In a database that keeps no users the engine does not know
// the groups of anybody but the caller, so a caller that names somebody
// is refused there.
//
// A condition that one statement can say is asked of all the documents
// of a state at once. One that it cannot, a rule that looks into a
// table or another class, is asked of each document by the VM, as
// Transitions asks it, for at most waitLook documents of a state: past
// that the count says at least. The documents of the page are always
// asked by the VM, which lists the transitions of each with what their
// guards say. Waiting writes nothing.
func (s *Store) Waiting(ctx context.Context, ask WaitingAsk, opts ...Option) (*Waiting, error) {
	limit, offset := ask.Limit, ask.Offset
	switch {
	case limit == 0:
		limit = DefaultDocuments
	case limit < 0 || limit > MaxDocuments:
		return nil, &Error{Code: CodeBadValue, Path: "/limit", Message: fmt.Sprintf("the limit is 1 to %d, got %d", MaxDocuments, ask.Limit), Hint: "ask for the next page with offset"}
	}
	if offset < 0 || offset > MaxWaitingOffset {
		return nil, &Error{Code: CodeBadValue, Path: "/offset", Message: fmt.Sprintf("the offset is 0 to %d, got %d", MaxWaitingOffset, ask.Offset), Hint: "name a class or an app to read further into what waits there"}
	}
	// Who asks, as every call that reads is asked it (ADR-0050): a call
	// without options is nobody's. A caller that acts for somebody is
	// let through class by class, since a substitution may be for some
	// classes and not for others (ADR-0053): one class named is asked
	// here, and of all the classes those the substitution covers are
	// answered for.
	var o options
	if len(opts) > 0 {
		o = apply(opts)
		if e := checkPrincipal(o.principal); e != nil {
			return nil, e
		}
	}
	classes, e := s.waitClasses(ask)
	if e != nil {
		return nil, e
	}
	now := s.clock(o)
	if o.principal.For != "" {
		// Whether the caller acts for the person is asked before anything
		// is said of the person, as every call for somebody asks it.
		if ask.Class != "" {
			if e := s.actsFor(ctx, &o, ask.Class); e != nil {
				return nil, e
			}
		} else {
			covered := s.covered(ctx, o, classes)
			if len(covered) == 0 {
				// It acts for the person in none of the classes asked: the
				// refusal of a call for somebody that names no class.
				if e := s.actsFor(ctx, &o, ""); e != nil {
					return nil, e
				}
			}
			// What waits in a class the substitution does not cover is
			// not the caller's to be told.
			classes = covered
		}
	}
	person, e := s.waitsFor(o)
	if e != nil {
		return nil, e
	}
	out := &Waiting{For: person.ID, Classes: []WaitingClass{}, Documents: []WaitingDocument{}}
	need := offset + limit + 1
	var found []waitHit
	for i, c := range classes {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		count, atLeast, hits, err := s.waitingIn(ctx, c, o, person, now, need)
		if err != nil {
			return nil, err
		}
		if count == 0 && !atLeast {
			continue
		}
		out.Classes = append(out.Classes, WaitingClass{Class: c.cls.Name, App: c.cls.App, Count: count, AtLeast: atLeast})
		out.Count += count
		out.AtLeast = out.AtLeast || atLeast
		for j := range hits {
			hits[j].order = i
		}
		found = append(found, hits...)
	}
	sortHits(found)
	if offset < len(found) {
		page := found[offset:]
		if len(page) > limit {
			page, out.More = page[:limit], true
		}
		if waitListed != nil {
			waitListed()
		}
		for i := range page {
			h := &page[i]
			if !h.judged {
				var err error
				if h.change, h.steps, err = s.waitsOne(ctx, h.c, h.row.id, h.row.state, person, now); err != nil {
					return nil, err
				}
				if !h.change && len(h.steps) == 0 {
					// It moved on, or was changed, since the statement
					// found it: it does not wait any more.
					continue
				}
			}
			if h.steps == nil {
				h.steps = []TransitionInfo{}
			}
			doc := WaitingDocument{Class: h.c.cls.Name, ID: h.row.id, Title: h.row.title, State: h.row.state, Version: h.row.version,
				Since: h.row.life.EnteredAt, CreatedBy: h.row.life.CreatedBy, Change: h.change, Transitions: h.steps}
			if !o.principal.says(doc.CreatedBy) {
				doc.CreatedBy = ""
			}
			if o.principal.For != "" {
				markInPerson(h.c, &doc)
			}
			out.Documents = append(out.Documents, doc)
			if asked, ok := h.c.cls.AgentState(doc.State); ok {
				tellAgent(out, h.c.cls.Name, doc.State, asked)
			}
		}
	}
	return out, nil
}

// tellAgent writes into the answer what a class asks an agent to do in a
// state in which a document of the page waits (ADR-0143, item 7): once
// for the class and the state, however many documents wait there. It is
// answered to whoever asks, a person or an agent: the instruction is the
// class's, and no secret of it.
func tellAgent(out *Waiting, class, state string, asked model.AgentDef) {
	for i := range out.Classes {
		wc := &out.Classes[i]
		if wc.Class != class {
			continue
		}
		if wc.Agent == nil {
			wc.Agent = map[string]model.AgentDef{}
		}
		wc.Agent[state] = asked
		return
	}
}

// sortHits puts the documents found in the order of the answer: the
// longest waiting first, by the moment each entered its state, then in
// the order of the classes and of the ids.
func sortHits(hits []waitHit) {
	sort.SliceStable(hits, func(i, j int) bool {
		a, b := &hits[i], &hits[j]
		switch {
		case a.row.life.EnteredAt != b.row.life.EnteredAt:
			return a.row.life.EnteredAt < b.row.life.EnteredAt
		case a.order != b.order:
			return a.order < b.order
		}
		return a.row.id < b.row.id
	})
}

// waitsFor answers whom a call of Waiting is about: the caller, or
// whoever the caller acts for, as the database keeps them now, with
// their kind and their groups (ADR-0123, item 4). An agent a person
// connected asks what waits for that person, and so does whoever
// substitutes for somebody.
func (s *Store) waitsFor(o options) (Principal, *Error) {
	p := o.principal
	if p.For == "" {
		return p, nil
	}
	if !s.people.on {
		return Principal{}, &Error{Code: CodeNotSupported, Path: "/for", Message: "this database keeps no users of its own, so it cannot ask the rules as " + p.For,
			Hint: "the program that opened it says itself who is calling: ask what waits as " + p.For + ", with that one's groups"}
	}
	s.people.mu.RLock()
	u := s.people.users[p.For]
	s.people.mu.RUnlock()
	if u == nil {
		return Principal{}, unknownUser(p.For)
	}
	return Principal{ID: u.ID, Kind: u.Kind, Groups: u.Groups, System: u.System}, nil
}

// waitClasses are the classes a call of Waiting asks, in the order they
// were defined: the one it names, those of the app it names, or every
// class that has states and is not of the engine's own app, whose
// classes keep the server and are no process of anybody's.
func (s *Store) waitClasses(ask WaitingAsk) ([]*class, *Error) {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	if ask.App != "" {
		if _, ok := s.apps[strings.ToUpper(ask.App)]; !ok {
			return nil, s.noSuchApp(ask.App)
		}
	}
	if ask.Class != "" {
		c, ok := s.classes[strings.ToUpper(ask.Class)]
		if !ok {
			return nil, s.noSuchClass(ask.Class)
		}
		if ask.App != "" && !strings.EqualFold(c.cls.App, ask.App) {
			return nil, &Error{Code: CodeBadValue, Path: "/app", Message: c.cls.Name + " does not belong to the app " + ask.App, Hint: "name the class or the app, or the app the class says it belongs to"}
		}
		if c.cls.States == nil {
			return nil, hintf(CodeStateless, "", c.cls.Name+" declares no states: it is a stateless application and stores no documents, so none waits for anybody", "add a states block with an initial state")
		}
		return []*class{c}, nil
	}
	var out []*class
	for _, name := range s.order {
		c, ok := s.classes[strings.ToUpper(name)]
		if !ok || c.cls.States == nil {
			continue
		}
		if ask.App != "" {
			if !strings.EqualFold(c.cls.App, ask.App) {
				continue
			}
		} else if c.brought || strings.EqualFold(c.cls.App, model.SystemApp) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}

// waitPlan says, for each state of the class that is not final, which
// documents in it wait for the person: as much of it as a statement can
// say, and whether that is all of it. A state in which nothing can wait
// for them, which is known before a document is read, is left out.
func (s *Store) waitPlan(c *class, person Principal) []waitState {
	cls := c.cls
	qp := query.Principal{ID: person.ID, Groups: person.Groups, System: person.System}
	d, sources := c.be.dialect(), s.sources()
	n := 0
	said := map[string]waitCond{}
	var in string
	// say is a condition of the class as the statement says it for the
	// documents of the state in: a rule or a right.
	say := func(src string) waitCond {
		key := in + "\x00" + src
		if cond, ok := said[key]; ok {
			return cond
		}
		n++
		rule, ok := query.RuleFor(d, src, cls, sources, qp, in, fmt.Sprintf("w%dx", n))
		cond := waitCond{loose: true}
		if ok {
			cond = waitCond{sql: rule.Where, args: rule.Args, never: rule.Never, led: rule.Led}
		}
		said[key] = cond
		return cond
	}
	var states []waitState
	for _, name := range cls.States.List {
		if cls.States.IsFinal(name) {
			continue
		}
		in = name
		// Whoever may not read a document cannot act on it (ADR-0049, item
		// 3). A content administrator reads a class the engine brings as
		// anybody reads a class open to all (ADR-0052).
		read := waitCond{}
		if !(c.brought && person.content()) {
			if c.access[ruleRead] == nil {
				continue
			}
			read = say(c.accessSrc[ruleRead])
		}
		if read.never {
			continue
		}
		cond := waitCond{never: true}
		update := waitCond{never: true}
		if c.access[ruleUpdate] != nil {
			update = say(c.accessSrc[ruleUpdate])
			// They may change it: the update rule lets them, and a write
			// right of the state leaves them a value to set.
			cond = update.and(s.writableCond(c, name, person, say))
		}
		for _, t := range cls.Transitions {
			if t.Name == "" || t.Automatic || !state.From(t, name) {
				continue
			}
			// They may move it: the rule of the transition, or the update
			// rule when it has none (ADR-0049, item 2). Its guard is not
			// asked here: whether it holds is told with the transition.
			step := update
			if transitionRule(c, t) != nil {
				step = say(cls.Def.Access.Transition[t.Name])
			}
			cond = cond.or(step)
		}
		if cond = read.and(cond); cond.never {
			continue
		}
		states = append(states, waitState{name: name, cond: cond})
	}
	return states
}

// writableCond says, for the documents of a state, whether the write
// rights leave the person a value to set: every value where the class
// has no rights, and otherwise a variable somebody types whose cell in
// the state is open, or names a group of theirs, or holds a formula
// that is TRUE of the document.
func (s *Store) writableCond(c *class, in string, person Principal, say func(string) waitCond) waitCond {
	if c.rights == nil {
		return waitCond{}
	}
	cells := c.cells(in)
	cond := waitCond{never: true}
	seen := map[*model.RightRule]bool{}
	for i, cv := range c.vars {
		if cv.v.Computed {
			continue
		}
		rule := cells[i].write
		switch {
		case rule == nil:
			return waitCond{}
		case rule.Groups != nil:
			if inGroups(rule.Groups, person.Groups) {
				return waitCond{}
			}
		case !seen[rule]:
			seen[rule] = true
			cond = cond.or(say(rule.Src))
		}
	}
	return cond
}

// inGroups reports whether one of the groups listed is among those of
// the person, as a right that lists groups is asked (ADR-0041).
func inGroups(listed, theirs []string) bool {
	for _, g := range listed {
		for _, h := range theirs {
			if g == h {
				return true
			}
		}
	}
	return false
}

// writable reports whether the write rights leave the person of the
// context a value of the row to set, in the state the row is in.
func (s *Store) writable(e *evaluator, c *class, row *docRow, evalCtx *formula.Context) bool {
	if c.rights == nil {
		return true
	}
	cells := c.cells(row.state)
	for i, cv := range c.vars {
		if cv.v.Computed {
			continue
		}
		if cells[i].write == nil {
			return true
		}
		if ok, _ := e.allowed(c, cells[i].write, row, evalCtx); ok {
			return true
		}
	}
	return false
}

// waitingIn answers what waits for the person in one class: how many
// documents, whether the engine stopped counting before the end, and
// the first need of them, the longest waiting first.
func (s *Store) waitingIn(ctx context.Context, c *class, o options, person Principal, now int64, need int) (int64, bool, []waitHit, error) {
	var count int64
	var atLeast bool
	var hits []waitHit
	for _, st := range s.waitPlan(c, person) {
		n, more, found, err := s.waitingInState(ctx, c, st, o, person, now, need)
		if err != nil {
			return 0, false, nil, err
		}
		count += n
		atLeast = atLeast || more
		hits = append(hits, found...)
	}
	sortHits(hits)
	if len(hits) > need {
		hits = hits[:need]
	}
	return count, atLeast, hits, nil
}

// waitingInState answers the documents of one state that wait for the
// person. Where the statement says all of the condition and the caller
// asks for themselves, the store counts them and hands the first need.
// Otherwise the documents the statement finds are looked at one by one,
// the longest waiting first: each is asked by the VM where the
// statement could not decide, and read as the caller where the caller
// asks for somebody else, who is told of no document they may not see
// themselves. Past waitLook documents the looking stops, and the count
// says at least.
func (s *Store) waitingInState(ctx context.Context, c *class, st waitState, o options, person Principal, now int64, need int) (int64, bool, []waitHit, error) {
	state := `"state"`
	if st.cond.led && !st.cond.loose && !c.be.postgres {
		// The plus keeps SQLite's planner off the index of the state where
		// the condition leads to an index of its own, which finds the few
		// documents of one person among the many of a state; Postgres
		// chooses by the numbers it keeps of the data (ADR-0075, item 10).
		state = `+"state"`
	}
	where := state + ` = :wait_state`
	if st.cond.sql != "" {
		where += " AND " + st.cond.sql
	}
	pctx := contextOf(person, now)
	args := make([]any, 0, len(st.cond.args)+10)
	seen := map[string]bool{}
	for _, a := range st.cond.args {
		// A rule that stands twice in the condition names its parameters
		// once.
		if na, ok := a.(sql.NamedArg); ok {
			if seen[na.Name] {
				continue
			}
			seen[na.Name] = true
		}
		args = append(args, a)
	}
	args = append(args, s.be.contextArgs(&pctx)...)
	args = append(args, sql.Named("wait_state", st.name))
	own := o.principal.For == ""
	direct := own && !st.cond.loose
	room := need
	if !direct {
		room = waitLook + 1
	}
	cols := append(quoteAll(systemColumns), quoteAll(columnNames(c.cls.Columns))...)
	cols = append(cols, quoteAll(c.atNames())...)
	text := `SELECT ` + strings.Join(cols, ", ") + ` FROM ` + quote(c.cls.Name) + ` WHERE ` + where +
		` ORDER BY "state_entered_at", "id" LIMIT ` + fmt.Sprint(room)
	stmt, err := s.filters.acquire(ctx, s.db, text)
	if err != nil {
		return 0, false, nil, storageErr("prepare the list of what waits in "+c.cls.Name, err)
	}
	rows, err := stmt.stmt.QueryContext(ctx, args...)
	if err != nil {
		s.filters.release(stmt)
		return 0, false, nil, storageErr("list what waits in "+c.cls.Name, err)
	}
	var listed []*docRow
	for rows.Next() {
		row, err := c.scanRow(rows, false)
		if err != nil {
			rows.Close()
			s.filters.release(stmt)
			return 0, false, nil, storageErr("list what waits in "+c.cls.Name, err)
		}
		listed = append(listed, row)
	}
	rows.Close()
	err = rows.Err()
	s.filters.release(stmt)
	if err != nil {
		return 0, false, nil, storageErr("list what waits in "+c.cls.Name, err)
	}
	if direct {
		// The statement says all of it. A page that is not full holds
		// every document that waits; past a full one the store counts
		// them, in a statement of its own.
		count := int64(len(listed))
		if len(listed) == need {
			stmt, err := s.filters.acquire(ctx, s.db, `SELECT count(*) FROM `+quote(c.cls.Name)+` WHERE `+where)
			if err != nil {
				return 0, false, nil, storageErr("prepare the count of what waits in "+c.cls.Name, err)
			}
			err = stmt.stmt.QueryRowContext(ctx, args...).Scan(&count)
			s.filters.release(stmt)
			if err != nil {
				return 0, false, nil, storageErr("count what waits in "+c.cls.Name, err)
			}
		}
		hits := make([]waitHit, len(listed))
		for i, row := range listed {
			hits[i] = waitHit{c: c, row: row}
		}
		return count, false, hits, nil
	}
	// One by one, the cursor closed first: the VM is the writer's, and
	// takes the writer's turn for each document.
	atLeast := false
	if len(listed) > waitLook {
		listed, atLeast = listed[:waitLook], true
	}
	var count int64
	var hits []waitHit
	for _, row := range listed {
		if err := ctx.Err(); err != nil {
			return 0, false, nil, err
		}
		if !own && !s.seesRow(c, c, row, o) {
			continue
		}
		hit := waitHit{c: c, row: row}
		if st.cond.loose {
			var err error
			if hit.change, hit.steps, err = s.waitsOne(ctx, c, row.id, row.state, person, now); err != nil {
				return 0, false, nil, err
			}
			if !hit.change && len(hit.steps) == 0 {
				continue
			}
			hit.judged = true
		}
		count++
		if len(hits) < need {
			hits = append(hits, hit)
		}
	}
	return count, atLeast, hits, nil
}

// waitsOne asks the VM whether a document waits for the person, as it
// is stored now: whether they may change it, and the named transitions
// whose rule lets them, each as Transitions lists it for a caller, with
// whether its guard holds. A document that is gone, that left the state
// it was found in, or that the person may not read waits for nobody
// here. The rules and the
// guards run on the writer's VM, which looks tables up through the
// writer's statements, so the asking takes the writer's turn; it is
// short.
func (s *Store) waitsOne(ctx context.Context, c *class, id, in string, person Principal, now int64) (bool, []TransitionInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false, nil, errf(CodeClosed, "", "the store is closed")
	}
	read := c.w.selectLean
	if c.who {
		read = c.w.selectCurrent
	}
	row, err := c.scanW(read.QueryRowContext(ctx, id), !c.who)
	if err != nil {
		if err == sql.ErrNoRows {
			return false, nil, nil
		}
		return false, nil, storageErr("read the document", err)
	}
	if row.state != in {
		return false, nil, nil
	}
	ctxOf := contextOf(person, now)
	evalCtx := &ctxOf
	evalCtx.State, evalCtx.ID = row.state, row.id
	if ok, _ := s.wev.may(c, ruleRead, row, evalCtx); !ok && !(c.brought && person.content()) {
		return false, nil, nil
	}
	change := false
	if ok, _ := s.wev.may(c, ruleUpdate, row, evalCtx); ok {
		change = s.writable(&s.wev, c, row, evalCtx)
	}
	// The transitions the rules let them take. Nobody is listed one past
	// its rule here: a content administrator is asked as anybody
	// (ADR-0123, item 5).
	var theirs map[string]bool
	for _, t := range c.cls.Transitions {
		if t.Name == "" || t.Automatic || !state.From(t, row.state) {
			continue
		}
		if ok, _ := s.permitted(&s.wev, c, t, row, evalCtx); ok {
			if theirs == nil {
				theirs = map[string]bool{}
			}
			theirs[t.Name] = true
		}
	}
	var steps []TransitionInfo
	if theirs != nil {
		for _, info := range s.listTransitions(c, row, evalCtx, Principal{}, false) {
			if theirs[info.Name] {
				steps = append(steps, info)
			}
		}
	}
	return change, steps, nil
}

// markInPerson marks, for a caller that acts for somebody, the steps of a
// waiting document that are kept in person (ADR-0124, item 7): they wait
// for whoever the caller acts for, themselves, and the caller tells them
// so rather than taking them.
func markInPerson(c *class, doc *WaitingDocument) {
	doc.InPerson = doc.Change && c.cls.InPersonState(doc.State)
	for i := range doc.Transitions {
		info := &doc.Transitions[i]
		for _, t := range c.cls.Transitions {
			if t.Name == info.Name && state.From(t, doc.State) {
				info.InPerson = c.cls.InPersonTransition(t, doc.State)
				break
			}
		}
	}
}
