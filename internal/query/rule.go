package query

import (
	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
)

// Rule is a condition that is a class's own, a rule of its access, a
// write right or the guard of a transition, translated for one
// principal into a predicate over the rows of the class's documents: as
// the read rule of a filter is translated, and with no read right
// narrowing what it compares, since the engine asks it and not the
// caller (ADR-0123).
type Rule struct {
	// Where is the predicate, in brackets of its own. It is "" when the
	// condition holds of every row for the principal, and Never says it
	// holds of none: both are known before a row is read.
	Where string
	Never bool
	// Args are the named parameters of the literals Where compares bare
	// columns with. The context of the principal is bound by the caller.
	Args []any
	// Led says Where compares an indexed column on the bare column, so
	// that it leads the store to an index by itself.
	Led bool
}

// RuleFor translates a condition of the class for the principal, in
// the dialect of an engine. An INGROUP of a group named in the formula
// is answered first and the condition folded around it, as the read
// rule is (ADR-0049, item 5): for a member of finance,
// owner = USER() OR INGROUP("finance") holds of every row, and for
// anybody else it is a comparison of a column with one value. A
// condition that stops with an error on a row does not hold of the row
// (ADR-0019). state is the state of the documents the condition is
// asked of, "" when they are of any state: STATE() compared with a text
// is then answered first too, so that a rule which names the people of
// each state is, for the documents of one state, the part about that
// state and no more. prefix names the parameters of its literals, so
// that several rules stand in one statement.
//
// ok is false for a condition one statement over the class cannot say:
// it looks into a table or another class, calls a function of a state,
// works a figure out of the lines of a document, reads a live variable,
// or is no condition at all. Such a condition is asked of each document
// by the Go VM, as a commit asks it.
func RuleFor(d formula.Dialect, src string, cls *model.Class, sources formula.Sources, p Principal, state, prefix string) (rule Rule, ok bool) {
	scope, cols, err := scopeOf(cls)
	if err != nil {
		return Rule{}, false
	}
	node, perr := formula.Parse(src)
	if perr != nil {
		return Rule{}, false
	}
	rr := &readRule{src: src, node: node}
	rr.collect(node)
	if len(rr.groups) > 64 {
		rr.groups = nil
	}
	var mask uint64
	for i, call := range rr.groups {
		if p.in([]string{call.Args[0].(*formula.TextLit).Value}) {
			mask |= 1 << i
		}
	}
	quoted := quoter(cols)
	f := folder{rr: rr, mask: mask, scope: scope, sources: sources, class: cls.Name, d: d, quoted: quoted, state: state, inState: state != ""}
	node = f.fold(rr.node)
	if lit, is := node.(*formula.BoolLit); is {
		return Rule{Never: !lit.Value}, true
	}
	// The condition is the class's own formula: REF() in it is the
	// pointer to the document of the row, and what a database holds runs
	// as it was written.
	opts := formula.BindOptions{Sources: sources, Class: cls.Name, Loose: true}
	prog, berr := formula.BindNode(src, node, scope, opts)
	if berr != nil {
		return Rule{}, false
	}
	if noLive(cls, prog, "") != nil || len(prog.Folds) > 0 || prog.ReadsStates || prog.Result.Kind != formula.KindBool {
		return Rule{}, false
	}
	for _, c := range prog.Classes {
		if c == formula.ClassLookup || c == formula.ClassQuery {
			return Rule{}, false
		}
	}
	stmt, gerr := formula.GenerateSQLBound(prog, d, formula.SQLBinding{Column: quoted, Row: quoteIdent})
	if gerr != nil {
		return Rule{}, false
	}
	where := d.Cond(formula.SQLExpr{Val: stmt.Value, Kind: formula.KindBool})
	if stmt.Error != "" {
		where = "(" + stmt.Error + ") IS NULL AND " + where
	}
	terms, args := prefilter(node, src, cols, d, constantOf(src, scope, opts, d, quoted), prefix, p.named)
	if pre := (&offer{terms: terms}).bare(everyTerm); pre != "" {
		where = pre + " AND (" + where + ")"
	}
	for i := range terms {
		rule.Led = rule.Led || terms[i].indexed
	}
	rule.Where, rule.Args = "("+where+")", args
	return rule, true
}
