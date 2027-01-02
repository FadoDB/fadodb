package store

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/FadoDB/fadodb/internal/formula"
	"github.com/FadoDB/fadodb/internal/model"
	"github.com/FadoDB/fadodb/internal/query"
)

// SystemDocuments, the documents of every class (ADR-0135). A question
// over it is one statement: the documents of each class are a part of
// it, which selects what every document has, says the class, the app and
// whether the state is a final one, and carries the read rule of that
// class for whoever asks. The condition, the order and the page are the
// caller's, compiled as a filter over a class is, and are put into every
// part, so that each class answers from its own indexes and gives no
// more rows than the page needs.

// maxParts is the most parts one compound statement of the store holds,
// which is SQLite's own limit. More classes are parts of parts. It is a
// variable so that a test reaches past it with few classes.
var maxParts = 500

// newEvery makes SystemDocuments as the functions that ask a question
// over a class take it.
func newEvery(be backend) *class {
	return &class{be: be, cls: model.DocumentsClass(), every: true}
}

// source finds what a question reads by its name: a class, or
// SystemDocuments, the documents of every class, in a database where no
// class and no table of its own has that name.
func (s *Store) source(name string) (*class, *Error) {
	if strings.EqualFold(name, model.SystemDocuments) && s.listsEvery() {
		return s.every, nil
	}
	return s.class(name)
}

// listsEvery says whether the database has SystemDocuments: a class or a
// table of its own that took the name before this engine keeps it.
func (s *Store) listsEvery() bool {
	s.cmu.RLock()
	defer s.cmu.RUnlock()
	return s.listsEveryHeld()
}

// listsEveryHeld is listsEvery for a caller that holds the lock of the
// definitions.
func (s *Store) listsEveryHeld() bool {
	key := strings.ToUpper(model.SystemDocuments)
	return s.classes[key] == nil && s.tables[key] == nil
}

// askedOf is asked for a question over a class or over every class.
// Whoever acts for somebody asks over the classes their substitution
// covers, and is refused, as a call that names no class is, when it
// covers none (ADR-0053).
func (s *Store) askedOf(ctx context.Context, opts []Option, c *class) (options, *Error) {
	if !c.every {
		return s.asked(ctx, opts, c.cls.Name)
	}
	if len(opts) == 0 {
		return options{}, nil
	}
	o := apply(opts)
	if e := checkPrincipal(o.principal); e != nil {
		return o, e
	}
	if o.principal.For == "" {
		return o, nil
	}
	classes, e := s.everyClasses(ctx, o)
	if e != nil {
		return o, e
	}
	if len(classes) == 0 {
		return o, s.actsFor(ctx, &o, "")
	}
	return o, nil
}

// everyClasses are the classes whose documents the caller is answered:
// those Waiting answers for, every class that has states and is not of
// the engine's own app, and of them, for whoever acts for somebody,
// those the substitution covers.
func (s *Store) everyClasses(ctx context.Context, o options) ([]*class, *Error) {
	classes, e := s.waitClasses(WaitingAsk{})
	if e != nil || o.principal.For == "" {
		return classes, e
	}
	return s.covered(ctx, o, classes), nil
}

// covered are those of the classes in which the caller may act for the
// one it names (ADR-0053).
func (s *Store) covered(ctx context.Context, o options, classes []*class) []*class {
	moment, now := s.clock(o), s.now().Unix()
	out := make([]*class, 0, len(classes))
	for _, c := range classes {
		if s.substituted(ctx, o.principal.ID, o.principal.For, c.cls.Name, moment, now) == nil {
			out = append(out, c)
		}
	}
	return out
}

// everyAsk is a question over every class as its statement takes it.
type everyAsk struct {
	// where is the caller's condition, "" for none, and order what each
	// part is sorted by; limit is the most rows a part gives, 0 for all
	// of them, and with it goes the order.
	where, order string
	limit        int
	// led says the condition leads the store to an index by itself, so
	// that the read rules offer none of their own.
	led bool
	// past adds the column past to each row: 1 when only the override of
	// a content administrator shows the document.
	past bool
}

// everyColumns are the columns of a part before past, in order: what
// every document has, then the three of SystemDocuments.
var everyColumns = append(append([]string{}, systemColumns...), model.DocumentsClassColumn, model.DocumentsAppColumn, model.DocumentsFinished)

// pastColumn names the column that says a row is seen past a rule.
const pastColumn = "past"

// everyRows writes the documents of every class the caller may read as
// what stands after FROM, with the parameters of the read rules in it.
func (s *Store) everyRows(ctx context.Context, o options, ask everyAsk) (string, []any, error) {
	classes, e := s.everyClasses(ctx, o)
	if e != nil {
		return "", nil, e
	}
	d, sources := s.be.dialect(), s.sources()
	// The rules are asked as anybody's, whoever passes them: what only
	// the override shows is then known from the rule itself.
	p := query.Principal{ID: o.principal.ID, Groups: o.principal.Groups, System: o.principal.System}
	var args []any
	parts := make([]string, 0, len(classes))
	for i, c := range classes {
		rule, err := query.ReadRuleFor(d, c.cls, sources, p, "r"+strconv.Itoa(i)+"x", ask.led || ask.past)
		if err != nil {
			return "", nil, filterErr(err)
		}
		passes := o.passes(c)
		if rule.Never && !passes {
			continue // nothing of the class is the caller's to read
		}
		var b strings.Builder
		b.Grow(640 + len(rule.Where) + 2*len(ask.where))
		b.WriteString("SELECT * FROM (SELECT ")
		for _, col := range systemColumns {
			b.WriteString(quote(col))
			b.WriteString(", ")
		}
		b.WriteString(s.be.word(c.cls.Name) + ` AS "class", ` + s.be.word(c.cls.App) + ` AS "app", ` + s.finished(c) + ` AS "finished"`)
		if ask.past {
			b.WriteString(", " + pastRule(rule, passes) + ` AS "past"`)
		}
		b.WriteString(" FROM " + quote(c.cls.Name))
		if rule.Where != "" && !passes {
			b.WriteString(" WHERE " + rule.Where)
		}
		if rule.Where != "" && (ask.past || !passes) {
			args = append(args, rule.Args...)
		}
		b.WriteString(")")
		if ask.where != "" {
			b.WriteString(" WHERE " + ask.where)
		}
		text := b.String()
		if ask.limit > 0 {
			text = "SELECT * FROM (" + text + " ORDER BY " + ask.order + " LIMIT " + strconv.Itoa(ask.limit) + ")"
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		parts = append(parts, s.noDocuments(ask.past))
	}
	return joinParts(parts), args, nil
}

// joinParts is the parts as one source a statement reads from: one
// compound, or a compound of compounds past maxParts.
func joinParts(parts []string) string {
	for len(parts) > maxParts {
		var joined []string
		for start := 0; start < len(parts); start += maxParts {
			joined = append(joined, "SELECT * FROM ("+strings.Join(parts[start:min(start+maxParts, len(parts))], " UNION ALL ")+")")
		}
		parts = joined
	}
	return "(" + strings.Join(parts, " UNION ALL ") + ")"
}

// pastRule says of a row whether only the override shows it: the caller
// passes the rules, and the rule of the class would not let them through.
func pastRule(rule query.ReadRule, passes bool) string {
	switch {
	case !passes || rule.Where == "":
		return "0"
	case rule.Never:
		return "1"
	}
	return "CASE WHEN " + rule.Where + " THEN 0 ELSE 1 END"
}

// finished is whether a document of the class is in a final state.
func (s *Store) finished(c *class) string {
	final := c.cls.States.Final
	if len(final) == 0 {
		return s.be.falseSQL()
	}
	names := make([]string, len(final))
	for i, name := range final {
		names[i] = lit(name)
	}
	return `("state" IN (` + strings.Join(names, ", ") + "))"
}

// noDocuments is the part of a statement over no class at all, which the
// caller may read nothing in: the columns, and no row.
func (s *Store) noDocuments(past bool) string {
	var b strings.Builder
	b.WriteString("SELECT ")
	for i, col := range everyColumns {
		if i > 0 {
			b.WriteString(", ")
		}
		val := s.be.word("")
		switch col {
		case "version", "class_version", "created_at", "updated_at", "state_entered_at":
			val = "0"
		case model.DocumentsFinished:
			val = s.be.falseSQL()
		}
		b.WriteString(val + " AS " + quote(col))
	}
	if past {
		b.WriteString(`, 0 AS "past"`)
	}
	b.WriteString(" WHERE " + s.be.falseSQL())
	return b.String()
}

// word is a text written into a statement as a column of its own: blank
// for none, and on Postgres ordered by its code points, as every text of
// the engine is there.
func (b backend) word(text string) string {
	val := "NULL"
	if text != "" {
		val = lit(text)
	}
	if b.postgres {
		return "CAST(" + val + ` AS TEXT) COLLATE "C"`
	}
	return val
}

// everyPage answers the documents of every class that a compiled filter
// takes, in its order, a page of them: the rows as documents, each with
// its class, and under the values the ones of SystemDocuments asked for.
// command is the call the log of reads names, and with probe it says
// whether rows follow the page.
func (s *Store) everyPage(ctx context.Context, o options, plan *query.Plan, command string, probe bool) ([]*Document, bool, error) {
	limit := plan.Limit
	if probe {
		limit++
	}
	past := o.principal.content() && o.reason != ""
	from, given, err := s.everyRows(ctx, o, everyAsk{where: plan.Where, order: plan.Order, limit: plan.Offset + limit, led: plan.Led, past: past})
	if err != nil {
		return nil, false, err
	}
	cols := quoteAll(everyColumns)
	if past {
		cols = append(cols, quote(pastColumn))
	}
	// An id is one document's in its class alone, so the class decides
	// between two that are alike in all the order names.
	text := "SELECT " + strings.Join(cols, ", ") + " FROM " + from +
		" ORDER BY " + plan.Order + `, "class" LIMIT ` + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa(plan.Offset)
	st, err := s.filters.acquire(ctx, s.db, text)
	if err != nil {
		return nil, false, storageErr("prepare the query of every class", err)
	}
	defer s.filters.release(st)
	asked, stop := ctx, func() {}
	if command == "query" || plan.Asked {
		asked, stop = s.bounded(ctx, plan)
	}
	defer stop()
	failed := func(err error) error {
		return s.stopped(ctx, asked, s.every, plan, storageErr("query every class", err))
	}
	rows, err := st.stmt.QueryContext(asked, s.everyArgs(o, plan, given)...)
	if err != nil {
		return nil, false, failed(err)
	}
	defer rows.Close()
	names := plan.Fields
	if names == nil {
		names = []string{model.DocumentsAppColumn, model.DocumentsFinished}
	}
	raw, dest := make([]any, len(cols)), make([]any, len(cols))
	for i := range raw {
		dest[i] = &raw[i]
	}
	docs, more := []*Document{}, false
	// What only the override shows is written down class by class, as a
	// question over one class writes it (ADR-0067, item 3).
	var logs []*readLog
	saw := func(d *Document) {
		for _, r := range logs {
			if r.class == d.Class {
				r.saw(d.ID, "/access/read")
				return
			}
		}
		r := &readLog{command: command, class: d.Class}
		r.saw(d.ID, "/access/read")
		logs = append(logs, r)
	}
	for rows.Next() {
		if probe && len(docs) == plan.Limit {
			more = true
			break
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, false, failed(err)
		}
		d := everyDocument(raw, names)
		o.principal.unname(d)
		docs = append(docs, d)
		if past && toInt64(raw[len(everyColumns)]) != 0 {
			saw(d)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, failed(err)
	}
	if err := rows.Close(); err != nil {
		return nil, false, failed(err)
	}
	return docs, more, s.logRead(ctx, o, logs...)
}

// everyDocument reads a row of a page: the document as every class
// answers it, with the values named, which are SystemDocuments's own.
func everyDocument(raw []any, names []string) *Document {
	own := raw[len(systemColumns):]
	d := &Document{Class: toString(own[0]), ID: toString(raw[0]), Title: toString(raw[1]), State: toString(raw[2]),
		Version: toInt64(raw[3]), ClassVersion: int(toInt64(raw[4])),
		CreatedAt: toInt64(raw[5]), UpdatedAt: toInt64(raw[6]), StateEnteredAt: toInt64(raw[7]),
		CreatedBy: toString(raw[8]), UpdatedBy: toString(raw[9]), StateEnteredBy: toString(raw[10]), StateEnteredFrom: toString(raw[11]),
		Values: make(Values, len(names))}
	if d.Title == "" {
		d.Title = d.ID
	}
	for i, v := range model.DocumentsClass().Variables {
		for _, name := range names {
			if name == v.Name {
				d.Values[name] = valueOut(formula.ValueOfType(own[i], v.Type, nil))
			}
		}
	}
	return d
}

// everyArgs are the parameters of a statement over every class: the
// caller's condition's, the read rules' and the context's.
func (s *Store) everyArgs(o options, plan *query.Plan, given []any) []any {
	args := append(plan.Args[:len(plan.Args):len(plan.Args)], given...)
	return append(args, s.contextArgs(o)...)
}

// countEvery counts the documents of every class that a compiled filter
// takes, and writes down for each class how many of them only the
// override of a content administrator counted.
func (s *Store) countEvery(ctx context.Context, o options, plan *query.Plan) (int64, error) {
	from, given, err := s.everyRows(ctx, o, everyAsk{where: plan.Where, led: plan.Led})
	if err != nil {
		return 0, err
	}
	st, err := s.filters.acquire(ctx, s.db, "SELECT count(*) FROM "+from)
	if err != nil {
		return 0, storageErr("prepare the count of every class", err)
	}
	defer s.filters.release(st)
	asked, stop := s.bounded(ctx, plan)
	defer stop()
	var n int64
	if err := st.stmt.QueryRowContext(asked, s.everyArgs(o, plan, given)...).Scan(&n); err != nil {
		return 0, s.stopped(ctx, asked, s.every, plan, storageErr("count every class", err))
	}
	return n, s.logEvery(ctx, o, "count", plan)
}

// logEvery writes down a content administrator who counted documents of
// every class with a reason: one entry for each class that has some the
// administrator would not have been let count, with how many (ADR-0067,
// item 3).
func (s *Store) logEvery(ctx context.Context, o options, command string, plan *query.Plan) error {
	if !o.principal.content() || o.reason == "" {
		return nil
	}
	from, given, err := s.everyRows(ctx, o, everyAsk{where: plan.Where, led: plan.Led, past: true})
	if err != nil {
		return err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT "class", count(*) FROM `+from+` WHERE "past" = 1 GROUP BY "class" ORDER BY "class"`, s.everyArgs(o, plan, given)...)
	if err != nil {
		return storageErr("count what is seen past the rules", err)
	}
	defer rows.Close()
	var logs []*readLog
	for rows.Next() {
		r := &readLog{command: command, hasCounted: true, past: true}
		if err := rows.Scan(&r.class, &r.counted); err != nil {
			return storageErr("count what is seen past the rules", err)
		}
		logs = append(logs, r)
	}
	if err := rows.Err(); err != nil {
		return storageErr("count what is seen past the rules", err)
	}
	return s.logRead(ctx, o, logs...)
}

// everyTooWide is the refusal of a free question over every class that
// no index serves and that took longer than the database allows
// (ADR-0075, item 6).
func (s *Store) everyTooWide() *Error {
	return hintf(CodeTooWide, "where", fmt.Sprintf("the question was stopped after %s: no index serves it, so it reads the documents of every class one by one", shortTime(s.maxQuestion)),
		"compare a column every class has an index on, state, created_at or updated_at, or name the class or the app, as app = \"Sales\"")
}

// everySource is SystemDocuments where a table is asked for: it is none.
func everySource() *Error {
	return hintf(CodeNotSupported, "", model.SystemDocuments+" is the list of the documents of every class, and no table: what it holds depends on who reads it (ADR-0135)",
		`read it with query or count, "class": "`+model.SystemDocuments+`", or list it in a live variable`)
}
