package store

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// SystemDocuments, the documents of every class (ADR-0135).

// everyReader is somebody the list is read as.
type everyReader struct {
	name string
	opts []Option
}

// oneByOne is what the list over every class has to answer, asked class
// by class: every document that query gives the reader in a class the
// list is over. refused says the reader may ask in none of them.
func oneByOne(t *testing.T, s *Store, r everyReader) (docs []*Document, refused bool) {
	t.Helper()
	asked, let := 0, 0
	for _, name := range s.Classes() {
		cls, _ := s.Class(name)
		if cls.States == nil || model.EngineClass(name) || cls.App == model.SystemApp {
			continue
		}
		asked++
		found, err := s.Query(context.Background(), Filter{Class: name, Limit: 10000}, r.opts...)
		if err != nil {
			if code(err) == CodeForbidden {
				continue // acts for somebody, and not in this class
			}
			t.Fatalf("%s reads %s: %v", r.name, name, err)
		}
		let++
		final := map[string]bool{}
		for _, st := range cls.States.Final {
			final[st] = true
		}
		for _, d := range found {
			var app any
			if cls.App != "" {
				app = cls.App
			}
			d.Values, d.Computed = Values{"app": app, "finished": final[d.State]}, nil
			docs = append(docs, d)
		}
	}
	return docs, asked > 0 && let == 0
}

// everyOrder sorts what oneByOne found as a question sorts it: by the
// key, then the id, then the class.
func everyOrder(docs []*Document, key func(*Document) string, desc bool) []*Document {
	out := append([]*Document(nil), docs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch ka, kb := key(a), key(b); {
		case ka != kb:
			return (ka < kb) != desc
		case a.ID != b.ID:
			return a.ID < b.ID
		}
		return a.Class < b.Class
	})
	return out
}

func told(docs []*Document) string {
	lines := make([]string, len(docs))
	for i, d := range docs {
		text, _ := json.Marshal(d)
		lines[i] = string(text)
	}
	return strings.Join(lines, "\n")
}

// everyAgrees holds the list over every class to what the reader is
// given class by class: the same documents with the same words, in the
// order asked, page by page, counted alike, and narrowed by a condition
// as the documents themselves say.
func everyAgrees(t *testing.T, s *Store, readers []everyReader) {
	t.Helper()
	ctx := context.Background()
	number := func(n int64) string { return fmt.Sprintf("%020d", n) }
	for _, r := range readers {
		docs, refused := oneByOne(t, s, r)
		got, err := s.Query(ctx, Filter{Class: model.SystemDocuments, Limit: 10000}, r.opts...)
		if refused {
			if err == nil && len(got) > 0 {
				t.Errorf("%s is refused in every class, and reads %d documents of all of them", r.name, len(got))
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", r.name, err)
			continue
		}
		want := everyOrder(docs, func(*Document) string { return "" }, false)
		if told(got) != told(want) {
			t.Errorf("%s reads over every class\n%s\nand class by class\n%s", r.name, told(got), told(want))
			continue
		}
		for _, tc := range []struct {
			order string
			key   func(*Document) string
		}{
			{"created_at", func(d *Document) string { return number(d.CreatedAt) }},
			{"updated_at", func(d *Document) string { return number(d.UpdatedAt) }},
			{"class", func(d *Document) string { return d.Class }},
			{"state", func(d *Document) string { return d.State }},
			{"created_by", func(d *Document) string { return d.CreatedBy }},
		} {
			for _, desc := range []bool{false, true} {
				by := tc.order
				if desc {
					by = "-" + by
				}
				want := everyOrder(docs, tc.key, desc)
				for at := 0; at <= len(want); at += 3 {
					got, err := s.Query(ctx, Filter{Class: "systemdocuments", Order: []string{by}, Limit: 3, Offset: at}, r.opts...)
					if err != nil {
						t.Fatalf("%s, by %s from %d: %v", r.name, by, at, err)
					}
					if page := want[at:min(at+3, len(want))]; told(got) != told(page) {
						t.Errorf("%s, by %s from %d:\n%s\nwant\n%s", r.name, by, at, told(got), told(page))
					}
				}
			}
		}
		for _, tc := range []struct {
			where string
			holds func(*Document) bool
		}{
			{"", func(*Document) bool { return true }},
			{"NOT finished", func(d *Document) bool { return d.Values["finished"] == false }},
			{"finished", func(d *Document) bool { return d.Values["finished"] == true }},
			{`CREATEDBY() = USER()`, func(d *Document) bool { return d.CreatedBy == apply(r.opts).principal.ID }},
			{`created_by <> "" AND version > 1`, func(d *Document) bool { return d.CreatedBy != "" && d.Version > 1 }},
		} {
			n := int64(0)
			for _, d := range docs {
				if tc.holds(d) {
					n++
				}
			}
			got, err := s.Count(ctx, Filter{Class: model.SystemDocuments, Where: tc.where}, r.opts...)
			if err != nil || got != n {
				t.Errorf("%s counts %d with %q over every class (%v), and %d class by class", r.name, got, tc.where, err, n)
			}
		}
	}
}

// everySuiteReaders are the principals of a suite, and beside them the
// runner's root with and without a reason, and nobody.
func everySuiteReaders(suite *statechartSuite) []everyReader {
	out := []everyReader{{"nobody", nil}, {"root", []Option{As(root)}}, {"root with a reason", []Option{As(root), Reason("to compare")}}}
	names := make([]string, 0, len(suite.Principals))
	for name := range suite.Principals {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p := suite.Principals[name]
		out = append(out, everyReader{name, []Option{As(Principal{ID: p.ID, Groups: p.Groups, System: p.System, Kind: p.Kind, For: p.For})}})
	}
	return out
}

// The classes of the tests: an expense its owner and finance read, with a
// literal in the rule; a memo everybody reads; a case only hr reads; a
// class with no read rule, whose documents nobody reads; a stateless
// class, which has none; and one of the app System, which is left out.
var everyDefs = []string{
	`{"name": "Expense", "app": "Expenses", "title": "number", "variables": {"number": {"type": "text"}, "owner": {"type": "text", "default": "USER()"}, "class": {"type": "text"}, "app": {"type": "number"}, "finished": {"type": "text"}, "past": {"type": "text"}},
	  "states": {"initial": "draft", "list": ["draft", "approval", "paid", "rejected"], "final": ["paid", "rejected"]},
	  "transitions": [{"name": "file", "from": "draft", "to": "approval"}, {"name": "pay", "from": "approval", "to": "paid"}],
	  "access": {"read": "owner = USER() OR (INGROUP(\"finance\") AND number <> \"EXP-secret\")", "create": "TRUE", "update": "TRUE", "delete": "TRUE", "transition": {"file": "TRUE", "pay": "TRUE"}}}`,
	`{"name": "Memo", "variables": {"text": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`,
	`{"name": "Dismissal", "app": "People", "variables": {"kind": {"type": "text", "index": true}}, "states": {"initial": "open", "list": ["open", "closed"], "final": ["closed"]},
	  "transitions": [{"name": "close", "from": "open", "to": "closed"}],
	  "access": {"read": "INGROUP(\"hr\") OR kind = \"public\"", "create": "TRUE", "update": "TRUE", "delete": "TRUE", "transition": {"close": "TRUE"}}}`,
	`{"name": "Hidden", "variables": {"t": {"type": "text"}}, "states": {"initial": "a", "list": ["a"]}, "access": {"create": "TRUE"}}`,
	`{"name": "Sum", "variables": {"a": {"type": "number"}, "b": {"formula": "a * 2"}}, "access": {"read": "TRUE", "create": "TRUE"}}`,
	`{"name": "Backstage", "app": "System", "variables": {"t": {"type": "text"}}, "states": {"initial": "a", "list": ["a"]}, "access": {"read": "TRUE", "create": "TRUE"}}`,
}

var (
	everyJan  = Principal{ID: "jan", Groups: []string{"sales"}}
	everyEwa  = Principal{ID: "ewa", Groups: []string{"finance"}}
	everyHana = Principal{ID: "hana", Groups: []string{"hr", "finance"}}
	everyRoot = Principal{ID: "rita", System: []string{GroupContentAdministrators}}
)

func everyReaders() []everyReader {
	return []everyReader{{"nobody", nil}, {"jan", []Option{As(everyJan)}}, {"ewa", []Option{As(everyEwa)}}, {"hana", []Option{As(everyHana)}},
		{"rita", []Option{As(everyRoot)}}, {"rita with a reason", []Option{As(everyRoot), Reason("an audit")}}}
}

// openEvery is a store with the classes and some documents in each, a few
// of them with one id in two classes.
func openEvery(t *testing.T) (*Store, context.Context, *clock) {
	t.Helper()
	cl := &clock{now: start}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	for _, app := range []string{"Expenses", "People"} {
		if _, err := s.DefineApp(ctx, []byte(`{"name": "`+app+`"}`), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	for _, def := range everyDefs {
		if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
	}
	make := func(class, id string, v Values, as Principal, moves ...string) {
		t.Helper()
		cl.now = cl.now.Add(61e9)
		if _, err := s.Create(ctx, class, v, As(as), WithID(id)); err != nil {
			t.Fatal(err)
		}
		for _, move := range moves {
			cl.now = cl.now.Add(1e9)
			if _, err := s.Transition(ctx, class, id, move, nil, As(everyHana)); err != nil {
				t.Fatal(err)
			}
		}
	}
	make("Expense", "1", Values{"number": "EXP-1", "class": "mine", "app": 7, "finished": "no", "past": "yes"}, everyJan)
	make("Memo", "1", Values{"text": "one"}, everyJan)
	make("Expense", "2", Values{"number": "EXP-2"}, everyJan, "file")
	make("Expense", "3", Values{"number": "EXP-secret"}, everyHana, "file", "pay")
	make("Dismissal", "1", Values{"kind": "public"}, everyHana)
	make("Dismissal", "4", Values{"kind": "private"}, everyHana, "close")
	make("Memo", "2", Values{"text": "two"}, everyEwa)
	make("Expense", "5", Values{}, everyEwa, "file", "pay")
	make("Hidden", "1", Values{"t": "x"}, everyJan)
	make("Backstage", "1", Values{"t": "x"}, everyJan)
	return s, ctx, cl
}

// everyNamed is the documents of an answer, each by its class and its id.
func everyNamed(docs []*Document) string {
	out := make([]string, len(docs))
	for i, d := range docs {
		out[i] = d.Class + " " + d.ID
	}
	return strings.Join(out, ", ")
}

// Each reader is given the documents the read rule of each class gives
// them, and nothing of the class tells on the others.
func TestEvery_WhatEachReaderIsGiven(t *testing.T) {
	s, ctx, _ := openEvery(t)
	everyAgrees(t, s, everyReaders())
	for _, tc := range []struct {
		who  string
		opts []Option
		want string
	}{
		{"nobody", nil, "Memo 1, Dismissal 1, Memo 2"},
		{"jan", []Option{As(everyJan)}, "Expense 1, Memo 1, Expense 2, Dismissal 1, Memo 2"},
		{"ewa", []Option{As(everyEwa)}, "Expense 1, Memo 1, Expense 2, Dismissal 1, Memo 2, Expense 5"},
		{"hana", []Option{As(everyHana)}, "Expense 1, Memo 1, Expense 2, Expense 3, Dismissal 1, Dismissal 4, Memo 2, Expense 5"},
		{"rita with a reason", []Option{As(everyRoot), Reason("an audit")}, "Expense 1, Memo 1, Expense 2, Expense 3, Dismissal 1, Dismissal 4, Memo 2, Expense 5, Hidden 1"},
	} {
		got, err := s.Query(ctx, Filter{Class: "SystemDocuments", Order: []string{"created_at"}}, tc.opts...)
		if err != nil || everyNamed(got) != tc.want {
			t.Errorf("%s is given %s, %v; want %s", tc.who, everyNamed(got), err, tc.want)
		}
	}
}

// The parts of the statement hold together past the number of them one
// statement takes, and the literal of each class's rule stays that
// class's: every second document has the word its rule asks for. The
// number is lowered here, so that few classes are past it twice over.
func TestEvery_OverManyClasses(t *testing.T) {
	defer func(n int) { maxParts = n }(maxParts)
	maxParts = 5
	cl := &clock{now: start}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	const classes = 28
	set := [][]byte{}
	for i := 0; i < classes; i++ {
		set = append(set, []byte(fmt.Sprintf(`{"name": "C%d", "variables": {"kind": {"type": "text", "index": true}}, "states": {"initial": "a", "list": ["a"]}, "access": {"read": "kind = \"k%d\"", "create": "TRUE"}}`, i, i)))
	}
	if _, err := s.DefineClasses(ctx, set, asSetup); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < classes; i++ {
		cl.now = cl.now.Add(1e9)
		if _, err := s.Create(ctx, fmt.Sprintf("C%d", i), Values{"kind": fmt.Sprintf("k%d", i-i%2)}, As(everyJan), WithID("1")); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Query(ctx, Filter{Class: "SystemDocuments", Order: []string{"-created_at"}, Limit: 3}, As(everyJan))
	if want := fmt.Sprintf("C%d 1, C%d 1, C%d 1", classes-2, classes-4, classes-6); err != nil || everyNamed(got) != want {
		t.Errorf("the newest three of %d classes: %s, %v; want %s", classes, everyNamed(got), err, want)
	}
	if n, err := s.Count(ctx, Filter{Class: "SystemDocuments"}, As(everyEwa)); err != nil || n != classes/2 {
		t.Errorf("ewa counts %d, %v; want %d", n, err, classes/2)
	}
	if n, err := s.Count(ctx, Filter{Class: "SystemDocuments", Where: `class = "C8" OR class = "C7"`}, As(everyJan)); err != nil || n != 1 {
		t.Errorf("jan counts %d in two classes, %v; want 1", n, err)
	}
}

// The limit is the database's own: joined as the store joins them, more
// parts than one statement of SQLite holds are read, and joined in one
// row they are refused, by SQLite alone.
func TestEvery_MorePartsThanAStatementHolds(t *testing.T) {
	s, _ := openStore(t, Options{})
	ctx := context.Background()
	parts := make([]string, 2*maxParts+20)
	for i := range parts {
		parts[i] = fmt.Sprintf(`SELECT %d AS n`, i+1)
	}
	var n, sum int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*), sum(n) FROM `+joinParts(parts)+` AS every`).Scan(&n, &sum); err != nil || n != len(parts) || sum != n*(n+1)/2 {
		t.Errorf("%d parts read %d rows that add up to %d, %v", len(parts), n, sum, err)
	}
	if testPath != nil {
		return
	}
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM (`+strings.Join(parts[:maxParts+1], " UNION ALL ")+`) AS every`).Scan(&n); err == nil {
		t.Errorf("one statement of SQLite held %d parts: maxParts may be more", maxParts+1)
	}
}

// everyDesk is a class with the lists, the totals and the figures over
// every class that a live variable may hold.
const everyDesk = `{"name": "Desk", "app": "People", "title": "name", "variables": {
	"name": {"type": "text"},
	"only": {"type": "text"},
	"mine": {"mode": "live", "formula": "QUERY(SystemDocuments, {app, title, state, created_at, created_by, finished}, CREATEDBY() = USER(), -created_at)"},
	"open": {"mode": "live", "formula": "QUERY(systemdocuments, {class, title}, NOT finished AND class = THIS.only, title)"},
	"by_app": {"mode": "live", "formula": "QUERY(SystemDocuments, {app, finished, COUNT(id), MAX(version)}, class <> \"Desk\", {app, finished})"},
	"lately": {"mode": "live", "formula": "QUERY(SystemDocuments, {app, MAX(created_at)}, CREATEDBY() = USER(), {app})"},
	"last": {"type": "datetime", "mode": "live", "formula": "LOOKUP(SystemDocuments, MAX(created_at), created_by = USER())"},
	"how_many": {"type": "number", "mode": "live", "formula": "COUNT(mine)"},
	"expenses": {"type": "number", "mode": "live", "formula": "COUNTIF(mine, app = \"Expenses\")"},
	"anybody": {"type": "number", "mode": "live", "formula": "LOOKUP(SystemDocuments, COUNT(id), class = THIS.only)"},
	"first": {"type": "text", "mode": "live", "formula": "LOOKUP(SystemDocuments, title, id = \"1\" AND class = THIS.only)"},
	"near": {"mode": "live", "formula": "QUERY(Expense, {number, created_by, updated_by, state_entered_by})"}},
 "states": {"initial": "kept", "list": ["kept"]},
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE"}}`

// A live variable lists the documents of every class for whoever reads
// it: the columns, the condition, the order and the page are a list's,
// and each row says its class beside its id.
func TestEvery_InALiveVariable(t *testing.T) {
	s, ctx, cl := openEvery(t)
	if _, err := s.DefineClass(ctx, []byte(everyDesk), asSetup); err != nil {
		t.Fatal(err)
	}
	cl.now = cl.now.Add(61e9)
	if _, err := s.Create(ctx, "Desk", Values{"name": "the desk", "only": "Expense"}, As(Principal{ID: "olga"}), WithID("d")); err != nil {
		t.Fatal(err)
	}
	read := func(variable string, who Principal, r LiveRead, more ...Option) *LiveValue {
		t.Helper()
		r.Class, r.ID, r.Variable = "Desk", "d", variable
		v, err := s.LivePage(ctx, r, append([]Option{As(who)}, more...)...)
		if err != nil {
			t.Fatalf("%s reads %s: %v", who.ID, variable, err)
		}
		return v
	}
	text := func(v *LiveValue) string {
		out, _ := json.Marshal(v)
		return string(out)
	}
	at := func(class, id string) int64 {
		t.Helper()
		d, err := s.Get(ctx, class, id, As(everyRoot), Reason("the test reads the moment"))
		if err != nil {
			t.Fatal(err)
		}
		return d.CreatedAt
	}
	want := fmt.Sprintf(`{"columns":[{"name":"app","type":"text"},{"name":"title","type":"text"},{"name":"state","type":"text"},{"name":"created_at","type":"datetime"},{"name":"created_by","type":"text"},{"name":"finished","type":"bool"}],`+
		`"rows":[{"id":"2","class":"Expense","app":"Expenses","title":"EXP-2","state":"approval","created_at":%d,"created_by":"jan","finished":false},`+
		`{"id":"1","class":"Memo","app":null,"title":"1","state":"open","created_at":%d,"created_by":"jan","finished":false},`+
		`{"id":"1","class":"Expense","app":"Expenses","title":"EXP-1","state":"draft","created_at":%d,"created_by":"jan","finished":false}],"more":false}`,
		at("Expense", "2"), at("Memo", "1"), at("Expense", "1"))
	if got := text(read("mine", everyJan, LiveRead{})); got != want {
		t.Errorf("jan's own documents are\n%s\nwant\n%s", got, want)
	}
	// The column class is the row's class, said once.
	if got, want := text(read("open", everyJan, LiveRead{})), `{"columns":[{"name":"class","type":"text"},{"name":"title","type":"text"}],"rows":[{"id":"1","class":"Expense","title":"EXP-1"},{"id":"2","class":"Expense","title":"EXP-2"}],"more":false}`; got != want {
		t.Errorf("jan's open expenses are\n%s\nwant\n%s", got, want)
	}
	// The page, the order, the columns and a condition of the reader's.
	if got, want := text(read("mine", everyJan, LiveRead{Limit: 1, Offset: 1, Order: []string{"title"}, Fields: []string{"title"}, Where: `class = "Expense"`})), `{"columns":[{"name":"title","type":"text"}],"rows":[{"id":"2","class":"Expense","title":"EXP-2"}],"more":false}`; got != want {
		t.Errorf("a page of jan's documents is\n%s\nwant\n%s", got, want)
	}
	if v := read("mine", everyJan, LiveRead{Limit: 2}); len(v.Rows) != 2 || !v.More {
		t.Errorf("the first two of three: %s", text(v))
	}
	// The totals, by group, of what each reader may read.
	totals := func(v *LiveValue) string {
		var out []string
		for _, r := range v.Rows {
			out = append(out, fmt.Sprint(r.Values["app"], " ", r.Values["finished"], " ", r.Values["count_id"]))
			if r.ID != "" || r.Class != "" {
				t.Errorf("a line of totals names the document %s %s", r.Class, r.ID)
			}
		}
		return strings.Join(out, ", ")
	}
	for _, tc := range []struct {
		who  Principal
		more []Option
		want string
	}{
		{everyJan, nil, "<nil> false 2, Expenses false 2, People false 1"},
		{everyHana, nil, "<nil> false 2, Expenses false 2, Expenses true 2, People false 1, People true 1"},
		{everyRoot, []Option{Reason("an audit")}, "<nil> false 3, Expenses false 2, Expenses true 2, People false 1, People true 1"},
	} {
		if got := totals(read("by_app", tc.who, LiveRead{}, tc.more...)); got != tc.want {
			t.Errorf("%s totals %s; want %s", tc.who.ID, got, tc.want)
		}
	}
	// The latest moment is a total too: of each app, and of all of them.
	if got, want := text(read("lately", everyJan, LiveRead{})), fmt.Sprintf(`{"columns":[{"name":"app","type":"text"},{"name":"max_created_at","type":"datetime"}],"rows":[{"app":null,"max_created_at":%d},{"app":"Expenses","max_created_at":%d}],"more":false}`, at("Memo", "1"), at("Expense", "2")); got != want {
		t.Errorf("the latest of jan's documents in each app are\n%s\nwant\n%s", got, want)
	}
	if v := read("last", everyJan, LiveRead{}); v.Value != at("Expense", "2") {
		t.Errorf("the latest of jan's documents is of %v; want %d", v.Value, at("Expense", "2"))
	}
	// Figures over the list, and a LOOKUP of its own.
	for _, tc := range []struct {
		variable string
		who      Principal
		want     any
	}{
		{"how_many", everyJan, 3.0}, {"how_many", everyHana, 3.0}, {"how_many", Principal{ID: "olga"}, 1.0}, {"how_many", Principal{ID: "none"}, 0.0},
		{"expenses", everyJan, 2.0}, {"expenses", everyHana, 1.0},
		{"anybody", everyJan, 2.0}, {"anybody", everyEwa, 3.0}, {"anybody", everyHana, 4.0},
		{"first", everyJan, "EXP-1"}, {"first", Principal{ID: "none"}, nil},
	} {
		if v := read(tc.variable, tc.who, LiveRead{}); v.Value != tc.want {
			t.Errorf("%s reads %s as %v; want %v", tc.who.ID, tc.variable, v.Value, tc.want)
		}
	}
	// A list over one class has who made, changed and moved a document.
	if got, want := text(read("near", everyJan, LiveRead{})), `{"columns":[{"name":"number","type":"text"},{"name":"created_by","type":"text"},{"name":"updated_by","type":"text"},{"name":"state_entered_by","type":"text"}],`+
		`"rows":[{"id":"1","number":"EXP-1","created_by":"jan","updated_by":"jan","state_entered_by":"jan"},{"id":"2","number":"EXP-2","created_by":"jan","updated_by":"hana","state_entered_by":"hana"}],"more":false}`; got != want {
		t.Errorf("the list over one class is\n%s\nwant\n%s", got, want)
	}
	// The class is stored and read again with its database.
	if _, err := s.Lineage(ctx, "Desk", "d", "anybody", LineageAsk{}, As(everyJan)); code(err) != CodeNotAllowed {
		t.Errorf("the lineage of a figure over every class: %v; want not_allowed", err)
	}
}

// What a content administrator sees past a rule is written down class by
// class, as a question over one class writes it (ADR-0067).
func TestEvery_TheLogOfReads(t *testing.T) {
	s, ctx, _ := openEvery(t)
	if _, err := s.DefineClass(ctx, []byte(everyDesk), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Desk", Values{"only": "Expense"}, As(everyJan), WithID("d")); err != nil {
		t.Fatal(err)
	}
	why := []Option{As(everyRoot), Reason("an audit")}
	seen := int64(0)
	since := func() string {
		t.Helper()
		reads, err := s.Reads(ctx, ReadsFilter{After: seen}, As(Principal{ID: "adm", System: []string{GroupAdministrators}}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range reads {
			line := r.Command + " " + r.Class + " " + strings.Join(r.Documents, "+") + strings.Join(r.Rules, "+")
			if r.Counted != nil {
				line += fmt.Sprint(*r.Counted)
			}
			out, seen = append(out, line), r.Seq
			if r.Reason != "an audit" || r.By != "rita" {
				t.Errorf("the entry is %+v", r)
			}
		}
		sort.Strings(out)
		return strings.Join(out, ", ")
	}
	if _, err := s.Query(ctx, Filter{Class: "SystemDocuments"}, why...); err != nil {
		t.Fatal(err)
	}
	if got, want := since(), "query Dismissal 4/access/read, query Expense 1+2+3+5/access/read, query Hidden 1/access/read"; got != want {
		t.Errorf("a query is written down as %q; want %q", got, want)
	}
	if _, err := s.Count(ctx, Filter{Class: "SystemDocuments", Where: "finished"}, why...); err != nil {
		t.Fatal(err)
	}
	if got, want := since(), "count Dismissal 1, count Expense 2"; got != want {
		t.Errorf("a count is written down as %q; want %q", got, want)
	}
	for _, tc := range []struct{ variable, want string }{
		{"by_app", "live Dismissal 1, live Expense 4, live Hidden 1"}, {"anybody", "live Dismissal 1, live Expense 4, live Hidden 1"}, {"open", "live Expense 1+2/access/read"}, {"mine", ""}, {"how_many", ""},
	} {
		if _, err := s.Live(ctx, "Desk", "d", tc.variable, why...); err != nil {
			t.Fatal(err)
		}
		if got := since(); got != tc.want {
			t.Errorf("%s is written down as %q; want %q", tc.variable, got, tc.want)
		}
	}
	// Without a reason the administrator is held to the rules as anybody,
	// and nothing is written down.
	if docs, err := s.Query(ctx, Filter{Class: "SystemDocuments", Order: []string{"created_at"}}, As(everyRoot)); err != nil || everyNamed(docs) != "Memo 1, Dismissal 1, Memo 2, Desk d" {
		t.Errorf("without a reason: %s, %v", everyNamed(docs), err)
	}
	if got := since(); got != "" {
		t.Errorf("without a reason it wrote %q", got)
	}
}

// Whoever acts for somebody is given the classes the substitution
// covers, and refused where it covers none.
func TestEvery_ForSomebody(t *testing.T) {
	s, _ := subStore(t, Options{})
	ctx := context.Background()
	for _, tc := range []struct{ class, id string }{{"Trip", "t1"}, {"Memo", "m1"}} {
		if _, err := s.Create(ctx, tc.class, Values{}, As(subAnn), WithID(tc.id)); err != nil {
			t.Fatal(err)
		}
	}
	every := Filter{Class: "SystemDocuments"}
	if _, err := s.Query(ctx, every, As(bobForAn)); code(err) != CodeForbidden {
		t.Errorf("bob for ann with no substitution: %v; want forbidden", err)
	}
	if _, err := s.Count(ctx, every, As(bobForAn)); code(err) != CodeForbidden {
		t.Errorf("bob counts for ann with no substitution: %v; want forbidden", err)
	}
	if _, err := s.Create(ctx, model.SubstitutionClass, Values{"by": "bob", "classes": []string{"Trip"}}, As(subAnn)); err != nil {
		t.Fatal(err)
	}
	if docs, err := s.Query(ctx, every, As(bobForAn)); err != nil || everyNamed(docs) != "Trip t1" {
		t.Errorf("bob for ann, for her trips: %s, %v; want the trip alone", everyNamed(docs), err)
	}
	if n, err := s.Count(ctx, every, As(bobForAn)); err != nil || n != 1 {
		t.Errorf("bob counts %d for ann, %v; want 1", n, err)
	}
}

// Where the list may not stand, what a question over it may not say, and
// what the commands that name a table answer.
func TestEvery_Refusals(t *testing.T) {
	s, ctx, _ := openEvery(t)
	class := func(rest string) string {
		return `{"name": "Bad", "variables": {"n": {"type": "number"}` + rest + `, "states": {"initial": "a", "list": ["a", "b"]}, "access": {"read": "TRUE", "create": "TRUE"}}`
	}
	guard := `{"name": "Bad", "variables": {"n": {"type": "number"}}, "states": {"initial": "a", "list": ["a", "b"]}, "transitions": [{"name": "go", "from": "a", "to": "b", "guard": "LOOKUP(SystemDocuments, COUNT(id), state = \"open\") > 0"}], "access": {"read": "TRUE", "create": "TRUE"}}`
	rule := `{"name": "Bad", "variables": {"n": {"type": "number"}}, "states": {"initial": "a", "list": ["a", "b"]}, "rules": [{"on": "enter", "state": "a", "if": "LOOKUP(SystemDocuments, COUNT(id), state = \"open\") > 0", "do": [{"action": "set", "set": {"n": "1"}}]}], "access": {"read": "TRUE", "create": "TRUE"}}`
	for _, tc := range []struct{ name, def, path string }{
		{"a value that is kept", class(`, "k": {"type": "number", "mode": "triggered", "on": ["refresh"], "formula": "LOOKUP(SystemDocuments, COUNT(id), state = \"open\")"}}`), "/variables/k/formula"},
		{"a value worked out with the document", class(`, "k": {"type": "number", "formula": "LOOKUP(SystemDocuments, COUNT(id), state = \"open\")"}}`), "/variables/k/formula"},
		{"a list that is kept", class(`, "k": {"type": "rows", "schema": {"title": "text"}, "mode": "triggered", "on": ["refresh"], "formula": "QUERY(SystemDocuments, title)"}}`), "/variables/k/formula"},
		{"a guard", guard, "/transitions/0/guard"},
		{"the condition of a rule", rule, "/rules/0/if"},
	} {
		_, err := s.DefineClass(ctx, []byte(tc.def), asSetup)
		diags, ok := err.(model.Diagnostics)
		found := false
		for _, d := range diags {
			found = found || d.Code == model.CodeNotAllowed && d.Path == tc.path && strings.Contains(d.Message, "stands only in a live variable") && strings.Contains(d.Hint, `"mode": "live"`)
		}
		if !ok || !found {
			t.Errorf("%s: %v; want not_allowed at %s", tc.name, err, tc.path)
		}
	}
	// The name is the engine's.
	if _, err := s.DefineClass(ctx, []byte(`{"name": "systemdocuments", "variables": {}, "states": {"initial": "a", "list": ["a"]}}`), asSetup); err == nil || !strings.Contains(err.Error(), model.CodeReservedName) {
		t.Errorf("a class of the name: %v; want reserved_name", err)
	}
	if _, err := s.DefineTable(ctx, []byte(`{"name": "SystemDocuments", "columns": {"a": {"type": "text"}}, "key": ["a"], "access": {"read": "TRUE"}}`), asSetup); err == nil || !strings.Contains(err.Error(), model.CodeReservedName) {
		t.Errorf("a table of the name: %v; want reserved_name", err)
	}
	// It is named among the tables, and is none.
	if got := s.Tables(); got[len(got)-1] != model.SystemDocuments {
		t.Errorf("the tables are %v", got)
	}
	if got, err := s.TablesOf("System"); err != nil || got[len(got)-1] != model.SystemDocuments {
		t.Errorf("the tables of System are %v, %v", got, err)
	}
	if got, err := s.TablesOf("People"); err != nil || len(got) != 0 {
		t.Errorf("the tables of People are %v, %v", got, err)
	}
	def, err := s.Definition(ctx, DefinitionTable, "systemdocuments", 0)
	if err != nil || def.Name != model.SystemDocuments || !def.Predefined || def.Defined == nil || def.Defined.By != "fadodb" {
		t.Fatalf("its definition: %+v, %v", def, err)
	}
	var words struct {
		Columns map[string]json.RawMessage `json:"columns"`
	}
	if err := json.Unmarshal(def.Definition, &words); err != nil {
		t.Fatal(err)
	}
	src := model.DocumentsClass().Source()
	for name := range words.Columns {
		if _, ok := src.Column(name); !ok {
			t.Errorf("its definition names the column %s, which a formula does not know", name)
		}
	}
	for _, v := range model.DocumentsClass().Variables {
		if words.Columns[v.Name] == nil {
			t.Errorf("its definition leaves out the column %s", v.Name)
		}
	}
	if _, err := s.TableRows(ctx, "SystemDocuments", asSetup); code(err) != CodeNotSupported || !strings.Contains(err.Error(), "query") {
		t.Errorf("its rows: %v; want not_supported and the word of query", err)
	}
	if err := s.RemoveTable(ctx, "SystemDocuments", asSetup); code(err) != CodeNotSupported {
		t.Errorf("a removal of it: %v; want not_supported", err)
	}
	if _, err := s.ImportRows(ctx, "SystemDocuments", []Values{{"id": "1"}}, As(root), past); code(err) != CodeNotSupported {
		t.Errorf("rows for it: %v; want not_supported", err)
	}
	_, waitErr := s.Waiting(ctx, WaitingAsk{Class: "SystemDocuments"}, As(everyJan))
	_, defErr := s.Definition(ctx, DefinitionClass, "SystemDocuments", 0)
	_, getErr := s.Get(ctx, "SystemDocuments", "1", asSetup)
	_, removeErr := s.RemoveClass(ctx, "SystemDocuments", asSetup)
	for what, err := range map[string]error{"a document of it": getErr, "what waits in it": waitErr, "the class of the name": defErr, "its removal": removeErr} {
		if code(err) != CodeUnknownClass || !strings.Contains(err.Error(), "no class") {
			t.Errorf("%s: %v; want unknown_class", what, err)
		}
	}
	// A question over it.
	for _, tc := range []struct {
		name string
		f    Filter
		code string
	}{
		{"a variable of one class", Filter{Where: `number = "EXP-1"`}, CodeBadFormula},
		{"the pointer to the row", Filter{Where: `REF() = REF("Expense", "1")`}, CodeBadFormula},
		{"an order by what no document has", Filter{Order: []string{"number"}}, CodeUnknownVariable},
		{"a field of one class", Filter{Fields: []string{"number"}}, CodeUnknownVariable},
	} {
		tc.f.Class = "SystemDocuments"
		if _, err := s.Query(ctx, tc.f, As(everyJan)); code(err) != tc.code {
			t.Errorf("%s: %v; want %s", tc.name, err, tc.code)
		}
	}
	if docs, err := s.Query(ctx, Filter{Class: "SystemDocuments", Fields: []string{"CLASS"}, Where: `ID() = "2" AND STATE() = "open"`}, As(everyJan)); err != nil || len(docs) != 1 || !reflect.DeepEqual(docs[0].Values, Values{"class": "Memo"}) {
		t.Errorf("one field of one document: %s, %v", told(docs), err)
	}
}

// A question over every class that no index serves is stopped after the
// time the database allows, as one over a class is (ADR-0075, item 6),
// and so is a list read with a condition of its reader's own. A list as
// its designer wrote it is not.
func TestEvery_TooWide(t *testing.T) {
	s, _ := openTooWide(t)
	ctx := context.Background()
	board := `{"name": "Board", "variables": {"n": {"type": "text"},
	  "all": {"mode": "live", "formula": "QUERY(SystemDocuments, {title}, LEN(SUBSTITUTE(REPEAT(title, 50), \"F\", \"GG\")) > 0 AND class = \"Invoice\", {title})"}},
	  "states": {"initial": "a", "list": ["a"]}, "access": {"read": "TRUE", "create": "TRUE"}}`
	if _, err := s.DefineClass(ctx, []byte(board), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Board", Values{}, As(liveJan), WithID("b")); err != nil {
		t.Fatal(err)
	}
	const work = `LEN(SUBSTITUTE(REPEAT(title, 5000), "F", "GG")) < 0`
	stopped := func(what string, err error) {
		t.Helper()
		e, ok := err.(*Error)
		if !ok || e.Code != CodeTooWide || e.Variable != "where" || !strings.Contains(e.Hint, "name the class or the app") ||
			!strings.Contains(e.Message, "the question was stopped after 0.005 seconds: no index serves it, so it reads the documents of every class one by one") {
			t.Errorf("%s: %v; want too_wide about every class", what, err)
		}
	}
	_, err := s.Query(ctx, Filter{Class: "SystemDocuments", Where: work}, As(liveEwa))
	stopped("query", err)
	_, err = s.Count(ctx, Filter{Class: "SystemDocuments", Where: work}, As(liveEwa))
	stopped("count", err)
	_, err = s.LivePage(ctx, LiveRead{Class: "Board", ID: "b", Variable: "all", Where: work}, As(liveEwa))
	stopped("the list with a reader's condition", err)
	if v, err := s.LivePage(ctx, LiveRead{Class: "Board", ID: "b", Variable: "all", Limit: 7}, As(liveEwa)); err != nil || len(v.Rows) != 7 {
		t.Errorf("the list as its designer wrote it: %v, %v; want its first seven rows", v, err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Query(gone, Filter{Class: "SystemDocuments", Where: work}, As(liveEwa)); err == nil || code(err) == CodeTooWide {
		t.Errorf("a caller who left: %v; want the failure of the call, and not too_wide", err)
	}
}

// everyBoard is a class whose one figure counts documents of every class.
const everyBoard = `{"name": "Board", "variables": {"n": {"type": "text"}, "all": {"type": "number", "mode": "live", "formula": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\")"}},
	  "states": {"initial": "a", "list": ["a"]}, "access": {"read": "TRUE", "create": "TRUE"}}`

// everyReopen closes a database and opens it again.
func everyReopen(t *testing.T, s *Store, path string) *Store {
	t.Helper()
	s.Close()
	again, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatalf("opened: %v", err)
	}
	t.Cleanup(func() { again.Close() })
	return again
}

// A class that lists the documents of every class works after its
// database is opened again.
func TestEvery_AfterAnOpening(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	if _, err := s.DefineClass(ctx, []byte(everyBoard), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Board", Values{}, As(everyJan), WithID("b")); err != nil {
		t.Fatal(err)
	}
	s = everyReopen(t, s, path)
	if v, err := s.LivePage(ctx, LiveRead{Class: "Board", ID: "b", Variable: "all"}, As(everyJan)); err != nil || v.Value != 1.0 {
		t.Errorf("the figure after the opening: %+v, %v", v, err)
	}
	if n, err := s.Count(ctx, Filter{Class: "SystemDocuments"}, As(everyJan)); err != nil || n != 1 {
		t.Errorf("the count after the opening: %d, %v", n, err)
	}
}

// A database that had a table of the name before the engine did keeps
// it, and the list over every class is left out of that database, in a
// question and in a formula.
func TestEvery_TheNameWasTaken(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	mine := `{"name":"SystemDocuments","columns":{"code":"text"},"key":["code"]}`
	def, diags := model.DefineTable([]byte(mine))
	if len(diags) > 0 {
		t.Fatal(diags)
	}
	for _, ddl := range newTable(def, []byte(mine)).in(s.be).createDDL() {
		if err := s.makes(ctx, s.writer, ddl); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.writer.ExecContext(ctx, "INSERT INTO tables_registry (name, version, binding, json, created_at, updated_at) VALUES ('SystemDocuments', 1, 'sqlite', ?, 0, 0)", mine); err != nil {
		t.Fatal(err)
	}
	s = everyReopen(t, s, path)
	if got := strings.Join(s.Tables(), ","); got != "SystemDocuments,SystemApps,SystemClasses,SystemUsers,SystemGroups" {
		t.Errorf("the tables: %s", got)
	}
	if n, err := s.ImportRows(ctx, "SystemDocuments", []Values{{"code": "A"}}, As(root), past); err != nil || n != 1 {
		t.Errorf("the database's own table takes rows: %d, %v", n, err)
	}
	if _, err := s.Query(ctx, Filter{Class: "SystemDocuments"}, As(everyJan)); code(err) != CodeUnknownClass || strings.Contains(err.Error(), "every class") {
		t.Errorf("a question over the name: %v; want unknown_class", err)
	}
	if _, err := s.DefineClass(ctx, []byte(everyBoard), asSetup); err == nil || !strings.Contains(err.Error(), "SystemDocuments") {
		t.Errorf("a class that lists what this database has not: %v; want it refused", err)
	}
	if _, err := s.DefineClass(ctx, []byte(strings.Replace(everyBoard, `COUNT(id), state = \"a\"`, `COUNT(code), code = \"A\"`, 1)), asSetup); err != nil {
		t.Errorf("a class that reads the database's own table: %v", err)
	}
}

// The case of ADR-0135: the first page of Acme, which shows the expenses
// of a month, what somebody started in any class, and how much is not
// finished in each app. Its Desk has a state here, a final one, since a
// class without states is not read yet (items 7 to 9 of the record).
const (
	caseExpense = `{
  "name": "Expense",
  "app": "Expenses",
  "label": "Expense",
  "title": "number",
  "variables": {
    "number":   {"type": "text", "required": true, "label": "Number"},
    "spent_on": {"type": "date", "required": true, "label": "Spent on"},
    "amount":   {"type": "money(2)", "required": true, "label": "Amount"},
    "project":  {"type": "text", "label": "Project"}
  },
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved"], "final": ["approved"]},
  "transitions": [
    {"name": "submit", "from": "draft", "to": "submitted", "label": "Ask for approval"},
    {"name": "approve", "from": "submitted", "to": "approved", "label": "Approve"}
  ],
  "access": {
    "read": "CREATEDBY() = USER() OR INGROUP(\"approvers\")",
    "create": "TRUE",
    "update": "STATE() = \"draft\" AND CREATEDBY() = USER()",
    "delete": "FALSE",
    "transition": {"submit": "CREATEDBY() = USER()", "approve": "INGROUP(\"approvers\")"}
  }
}`
	caseDesk = `{
  "name": "Desk",
  "label": "Desk",
  "description": "What a person picks on the first page, and the lists worked out from it.",
  "variables": {
    "month":    {"type": "date", "label": "Month", "default": "DATE(YEAR(TODAY()), MONTH(TODAY()), 1)"},
    "project":  {"type": "text", "label": "Project"},
    "expenses": {"label": "Expenses of the month", "mode": "live",
                 "formula": "QUERY(Expense, {number, spent_on, amount, project, state}, spent_on >= THIS.month AND spent_on < ADDMONTHS(THIS.month, 1) AND (ISBLANK(THIS.project) OR project = THIS.project), {-spent_on})"},
    "started":  {"label": "Started by me", "mode": "live",
                 "formula": "QUERY(SystemDocuments, {title, class, state, created_at}, CREATEDBY() = USER(), {-created_at})"},
    "open":     {"label": "Not finished", "mode": "live",
                 "formula": "QUERY(SystemDocuments, {app, COUNT(id)}, NOT finished)"}
  },
  "states": {"initial": "shown", "list": ["shown"], "final": ["shown"]},
  "access": {"read": "TRUE", "create": "TRUE", "update": "FALSE", "delete": "FALSE"}
}`
)

func TestEvery_TheCaseOfTheRecord(t *testing.T) {
	cl := &clock{now: time.Date(2026, 11, 20, 8, 0, 0, 0, time.UTC)}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	if _, err := s.DefineApp(ctx, []byte(`{"name": "Expenses"}`), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClasses(ctx, [][]byte{[]byte(caseExpense), []byte(caseDesk)}, asSetup); err != nil {
		t.Fatal(err)
	}
	ann, marek := Principal{ID: "ann"}, Principal{ID: "marek", Groups: []string{"approvers"}}
	for i, e := range []struct {
		who   Principal
		month time.Month
		v     Values
		moves []string
	}{
		{ann, 11, Values{"number": "E-1", "spent_on": "2026-11-18", "amount": "40.00 PLN", "project": "P7"}, []string{"submit", "approve"}},
		{ann, 12, Values{"number": "E-2", "spent_on": "2026-12-03", "amount": "80.00 PLN", "project": "P7"}, []string{"submit"}},
		{ann, 12, Values{"number": "E-3", "spent_on": "2026-12-05", "amount": "15.00 PLN"}, nil},
		{marek, 12, Values{"number": "E-4", "spent_on": "2026-12-04", "amount": "99.00 PLN"}, []string{"submit"}},
	} {
		cl.now = time.Date(2026, e.month, 6, 9, i, 0, 0, time.UTC)
		if _, err := s.Create(ctx, "Expense", e.v, As(e.who), WithID(e.v["number"].(string))); err != nil {
			t.Fatal(err)
		}
		for _, move := range e.moves {
			who := e.who
			if move == "approve" {
				who = marek
			}
			if _, err := s.Transition(ctx, "Expense", e.v["number"].(string), move, nil, As(who)); err != nil {
				t.Fatal(err)
			}
		}
	}
	cl.now = time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	for id, v := range map[string]Values{"now": {}, "p7": {"project": "P7"}, "nov": {"month": "2026-11-01"}} {
		if _, err := s.Create(ctx, "Desk", v, As(Principal{ID: "dan"}), WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	shows := func(who Principal, desk, variable, column string) string {
		t.Helper()
		v, err := s.LivePage(ctx, LiveRead{Class: "Desk", ID: desk, Variable: variable}, As(who))
		if err != nil {
			t.Fatalf("%s reads %s: %v", who.ID, variable, err)
		}
		var out []string
		for _, r := range v.Rows {
			out = append(out, fmt.Sprint(r.Values[column]))
		}
		return strings.Join(out, " ")
	}
	for _, tc := range []struct {
		who                          Principal
		desk, variable, column, want string
	}{
		{ann, "now", "expenses", "number", "E-3 E-2"},
		{ann, "p7", "expenses", "number", "E-2"},
		{ann, "nov", "expenses", "number", "E-1"},
		{marek, "now", "expenses", "number", "E-3 E-4 E-2"},
		{ann, "now", "started", "title", "E-3 E-2 E-1"},
		{marek, "now", "started", "title", "E-4"},
		{ann, "now", "open", "app", "Expenses"},
		{ann, "now", "open", "count_id", "2"},
		{marek, "now", "open", "count_id", "3"},
	} {
		if got := shows(tc.who, tc.desk, tc.variable, tc.column); got != tc.want {
			t.Errorf("%s on the desk %s reads %s as %q; want %q", tc.who.ID, tc.desk, tc.variable, got, tc.want)
		}
	}
	// A class somebody adds is in both lists, and the desk is as it was.
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Leave", "variables": {"days": {"type": "text"}}, "states": {"initial": "asked", "list": ["asked"]}, "access": {"read": "CREATEDBY() = USER()", "create": "TRUE"}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	cl.now = cl.now.Add(time.Hour)
	if _, err := s.Create(ctx, "Leave", Values{"days": "3 to 7"}, As(ann), WithID("L-1")); err != nil {
		t.Fatal(err)
	}
	if got := shows(ann, "now", "started", "title"); got != "L-1 E-3 E-2 E-1" {
		t.Errorf("ann started %s after a class was added", got)
	}
	if got := shows(ann, "now", "open", "count_id"); got != "1 2" {
		t.Errorf("not finished, for ann: %s", got)
	}
	if got := shows(marek, "now", "open", "count_id"); got != "3" {
		t.Errorf("not finished, for marek, who may not read her leave: %s", got)
	}
}

// A class that lists the documents of every class depends on no class by
// name: it goes to another database with its app, where it lists what
// that one holds, and it keeps no class in place when one is removed.
func TestEvery_HoldsNoClass(t *testing.T) {
	s, ctx, _ := openEvery(t)
	board := strings.Replace(everyBoard, `"name": "Board",`, `"name": "Board", "app": "People",`, 1)
	board = strings.Replace(board, `state = \"a\"`, `state = \"open\"`, 1)
	if _, err := s.DefineClass(ctx, []byte(board), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Board", Values{}, As(everyJan), WithID("b")); err != nil {
		t.Fatal(err)
	}
	reads := func(s *Store, want float64) {
		t.Helper()
		if v, err := s.LivePage(ctx, LiveRead{Class: "Board", ID: "b", Variable: "all"}, As(everyJan)); err != nil || v.Value != want {
			t.Errorf("jan's open documents are %+v, %v; want %v", v, err, want)
		}
	}
	reads(s, 3) // two memos and the public case
	if _, err := s.RemoveClass(ctx, "Memo", As(root), WithData()); err != nil {
		t.Fatalf("a class whose documents the list holds: %v; want it removed", err)
	}
	reads(s, 1)

	var pkg bytes.Buffer
	if err := s.ExportApp(ctx, &pkg, "People", asSetup); err != nil {
		t.Fatal(err)
	}
	other, _ := openStore(t, Options{})
	if _, err := other.ImportApp(ctx, pkg.Bytes(), asSetup); err != nil {
		t.Fatalf("the app in another database: %v", err)
	}
	if _, err := other.Create(ctx, "Board", Values{}, As(everyJan), WithID("b")); err != nil {
		t.Fatal(err)
	}
	reads(other, 0)
}
