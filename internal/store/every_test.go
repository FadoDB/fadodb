package store

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"testing"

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

func TestEvery_OverManyClasses(t *testing.T) {
	if testing.Short() {
		t.Skip("defines more classes than one statement of SQLite holds parts")
	}
	cl := &clock{now: start}
	s, _ := openStore(t, Options{Now: cl.Now})
	ctx := context.Background()
	const classes = maxParts + 20
	set := [][]byte{}
	for i := 0; i < classes; i++ {
		set = append(set, []byte(fmt.Sprintf(`{"name": "C%d", "variables": {"kind": {"type": "text", "index": true}}, "states": {"initial": "a", "list": ["a"]}, "access": {"read": "kind = \"k%d\" OR CREATEDBY() = USER()", "create": "TRUE"}}`, i, i)))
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
	if want := fmt.Sprintf("C%d 1, C%d 1, C%d 1", classes-1, classes-2, classes-3); err != nil || everyNamed(got) != want {
		t.Errorf("the newest three of %d classes: %s, %v; want %s", classes, everyNamed(got), err, want)
	}
	// Ewa made none: she reads the even ones, by the word in each rule.
	if n, err := s.Count(ctx, Filter{Class: "SystemDocuments"}, As(everyEwa)); err != nil || n != classes/2 {
		t.Errorf("ewa counts %d, %v; want %d", n, err, classes/2)
	}
	if n, err := s.Count(ctx, Filter{Class: "SystemDocuments", Where: `class = "C7"`}, As(everyJan)); err != nil || n != 1 {
		t.Errorf("jan counts %d in the one class, %v; want 1", n, err)
	}
}
