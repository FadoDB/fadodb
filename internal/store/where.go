package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/query"
)

// One move for many (ADR-0116, items 6 and 8). A rule's transition
// action may say "where" in place of one id: a QUERY's condition over
// the documents of the target class, with THIS.name and REF() the
// document whose rule runs, as "parent = REF()". The commit finds them,
// with the engine's eyes, among the documents in a state the transition
// leaves, and queues one row of the outbox for each, in the order of
// their ids. The worker then moves each in a commit of its own, as the
// person whose change set the rule off, as it moves the one document of
// an action with an id: a document whose guard or access refuses stays
// where it is, and the refusal is that row's outcome, an event in the
// history of the document whose rule ran. A document in a state the
// transition does not leave is not found, and that is no refusal.

// queueWhere queues the transition once for each document its where
// finds, with the values worked out once over the document whose rule
// runs. A preview reports each with its arguments and queues none.
func (s *Store) queueWhere(run *ruleRun, row *docRow, act *caction, at int) *Error {
	args, err := s.actionArgs(run, row, act, nil)
	if err == nil {
		var ids []string
		if ids, err = s.whereIDs(run, row, act); err == nil {
			for _, id := range ids {
				one := make(Values, len(args)+1)
				for k, v := range args {
					one[k] = v
				}
				one["id"] = id
				if e := s.queueArgs(run, act, at, one); e != nil {
					return e
				}
			}
			return nil
		}
	}
	return run.fail(act, err)
}

// queueArgs queues the action with its arguments, or in a preview
// reports it.
func (s *Store) queueArgs(run *ruleRun, act *caction, at int, args Values) *Error {
	if run.preview {
		var into []string
		for _, iv := range act.a.Into {
			into = append(into, iv.Name)
		}
		run.res.rules[at].Actions = append(run.res.rules[at].Actions, ActionRun{Action: act.a.Name, Queued: true, Args: args, Into: into})
		return nil
	}
	raw, jerr := json.Marshal(args)
	if jerr != nil {
		err := errf(CodeBadValue, "", "the arguments of the action do not encode: %v", jerr)
		err.Path = act.a.Path()
		return err
	}
	s.queued = append(s.queued, queued{commit: run.commit, act: act, args: raw})
	return nil
}

// whereIDs answers the ids of the documents the where of a transition
// finds, in the order of their ids: every document of the target class
// that meets the condition, whoever caused the rule, and is in a state
// the transition leaves. It is asked on the writer, inside the commit,
// so it sees what a LOOKUP of the same commit sees. More than
// MaxElements is refused with too_many_elements.
func (s *Store) whereIDs(run *ruleRun, row *docRow, act *caction) ([]string, *Error) {
	q := act.out.where
	fail := func(code, msg string) ([]string, *Error) {
		return nil, &Error{Code: code, Message: msg}
	}
	ctx := s.wev.commit.ctx
	if ctx == nil {
		ctx = context.Background()
	}
	src, e := s.class(q.Source)
	if e != nil {
		return fail(CodeUnknownClass, "the action moves documents of "+q.Source+", which the database no longer has")
	}
	var leaving []string
	for _, t := range src.cls.Transitions {
		if strings.EqualFold(t.Name, act.a.Transition) {
			leaving = append(leaving, t.From...)
		}
	}
	if len(leaving) == 0 {
		return fail(CodeUnknownTransition, "the class "+src.cls.Name+" has no transition "+act.a.Transition)
	}
	on, err := listOn(run.c, q, row)
	if err != nil {
		return fail(formula.ErrQueryFailed, err.Error())
	}
	plan, err := s.compileOn(Filter{Class: src.cls.Name, Order: []string{"id"}, Limit: MaxElements}, on, src.cls, s.sources(), query.Principal{Content: true})
	if err != nil {
		if fe, _ := filterErr(err).(*Error); fe != nil {
			return fail(fe.Code, fe.Message)
		}
		return fail(formula.ErrQueryFailed, err.Error())
	}
	text := `SELECT "id", "state" FROM ` + quote(src.cls.Name)
	if plan.Where != "" {
		text += " WHERE " + plan.Where
	}
	text += " ORDER BY " + plan.Order
	args := append(plan.Args, s.be.contextArgs(run.evalCtx)...)
	found, qerr := s.writer.QueryContext(ctx, text, args...)
	if qerr != nil {
		return fail(formula.ErrQueryFailed, "the documents the transition "+act.a.Transition+" moves: "+qerr.Error())
	}
	defer found.Close()
	var ids []string
	for found.Next() {
		var id, st string
		if err := found.Scan(&id, &st); err != nil {
			return fail(formula.ErrQueryFailed, "the documents the transition "+act.a.Transition+" moves: "+err.Error())
		}
		left := false
		for _, from := range leaving {
			left = left || from == st
		}
		if !left {
			continue
		}
		if len(ids) == MaxElements {
			return fail(CodeTooManyElements, fmt.Sprintf("the transition %s would move more than %d documents of %s at once", act.a.Transition, MaxElements, src.cls.Name))
		}
		ids = append(ids, id)
	}
	if err := found.Err(); err != nil {
		return fail(formula.ErrQueryFailed, "the documents the transition "+act.a.Transition+" moves: "+err.Error())
	}
	return ids, nil
}
