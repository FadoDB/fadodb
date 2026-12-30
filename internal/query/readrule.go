package query

import (
	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// ReadRule is the read rule of a class as a predicate over the rows of
// its documents, for one principal: the part of a statement over the
// documents of several classes that says which of this class's the
// principal may see (ADR-0135). It is the predicate a filter over the
// class carries (ADR-0049, item 5), made once for each outcome of the
// caller's part and kept.
type ReadRule struct {
	// Where is the predicate, "" when the rule lets the principal see
	// every document, and Args the named parameters it reads. Never says
	// it lets them see none, which is known before a row is read.
	Where string
	Args  []any
	Never bool
}

// ReadRuleFor translates the read rule of the class for the principal,
// as somebody who passes no rule. prefix names the parameters of its
// literals, so that the rules of several classes stand in one statement.
// led says the condition the rule stands beside leads the store to an
// index by itself: the rule then offers none of its own.
func ReadRuleFor(d formula.Dialect, cls *model.Class, sources formula.Sources, p Principal, prefix string, led bool) (ReadRule, error) {
	rr, key, rp, err := readPlanKept(cls, d, p, prefix)
	if err != nil {
		return ReadRule{}, err
	}
	if rp == nil {
		scope, cols, serr := scopeOf(cls)
		if serr != nil {
			return ReadRule{}, serr
		}
		if rp, err = rr.plan(key, cls, scope, cols, sources, d, quoter(cols), p); err != nil {
			return ReadRule{}, err
		}
	}
	out := ReadRule{Where: rp.where, Args: rp.args, Never: rp.where == d.False()}
	if led {
		out.Where, out.Args = rp.plain, nil
	}
	return out, nil
}
