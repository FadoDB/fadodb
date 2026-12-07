package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// padV1 is a class whose variables are taken away and added again while
// it has documents: a text and a list that held values, and a yes or no
// and a list that never did.
const padV1 = `{"name": "Pad", "variables": {
  "what": {"type": "text", "required": true},
  "note": {"type": "text"},
  "spare": {"type": "bool"},
  "lines": {"type": "rows", "schema": {"text": "text"}},
  "extra": {"type": "rows", "schema": {"text": "text"}}
}, "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]},
 "transitions": [{"name": "finish", "from": "open", "to": "done"}]}`

// without takes variables out of a definition of Pad, by their lines.
func without(def string, lines ...string) string {
	for _, line := range lines {
		if !strings.Contains(def, line) {
			panic("the definition has no " + line)
		}
		def = strings.Replace(def, line, "", 1)
	}
	return def
}

const (
	padNote  = `  "note": {"type": "text"},` + "\n"
	padSpare = `  "spare": {"type": "bool"},` + "\n"
	padLines = `  "lines": {"type": "rows", "schema": {"text": "text"}},` + "\n"
	padExtra = `,` + "\n" + `  "extra": {"type": "rows", "schema": {"text": "text"}}`
)

// with puts a variable into a definition of Pad, as its first.
func with(def, variable string) string {
	const head = `"variables": {` + "\n"
	if !strings.Contains(def, head) {
		panic("the definition has no variables")
	}
	return strings.Replace(def, head, head+"  "+variable+",\n", 1)
}

// A variable taken away from a class with documents and added again
// (ADR-0039, item 6: adding a variable is allowed). Its column stayed in
// the tables, holding the history. With the type it had it takes the
// column back, and the history reads as before; with another type it is a
// change of type, refused while a row, now or in the history, holds a
// value, and allowed when none ever did. A list does the same with its
// table. Before, the first was a storage error, duplicate column name,
// and a list was refused as a name another thing had taken.
func TestAVariableComesBack(t *testing.T) {
	s, path := openStore(t, Options{})
	ctx := context.Background()
	define := func(what, def string) *model.Class {
		t.Helper()
		cls, err := s.defineOpen(ctx, []byte(def), asSetup)
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return cls
	}
	refused := func(what, def, path string) {
		t.Helper()
		_, err := s.defineOpen(ctx, []byte(def), asSetup)
		var diags model.Diagnostics
		found := false
		if errors.As(err, &diags) {
			for _, d := range diags {
				found = found || d.Code == model.CodeNotAllowed && d.Path == path
			}
		}
		if !found {
			t.Errorf("%s: want not_allowed at %s, got %v", what, path, err)
		}
		if vd := s.Validate(opened([]byte(def))); !vd.Has(model.CodeNotAllowed) {
			t.Errorf("%s: Validate agrees: %v", what, vd)
		}
	}
	define("version 1", padV1)
	a, err := s.Create(ctx, "Pad", Values{"what": "A", "note": "first", "lines": []any{Values{"text": "one"}}})
	if err != nil {
		t.Fatal(err)
	}
	// B is finished under version 1, and stays under it.
	b, _ := s.Create(ctx, "Pad", Values{"what": "B"})
	if _, err := s.Transition(ctx, "Pad", b.ID, "finish", nil); err != nil {
		t.Fatal(err)
	}
	// The values are blanked, so the history holds them and no current
	// row does: the variables may go.
	if _, err := s.Set(ctx, "Pad", a.ID, Values{"note": nil, "lines": []any{}}); err != nil {
		t.Fatal(err)
	}
	bare := without(padV1, padNote, padSpare, padLines, padExtra)
	if cls := define("all four taken away", bare); cls.Version != 2 {
		t.Fatalf("the version without them is %d", cls.Version)
	}

	// The text and the list come back as they were: version 3.
	v3 := with(with(bare, `"note": {"type": "text", "index": true}`), `"lines": {"type": "rows", "schema": {"text": "text"}}`)
	if cls := define("the text and the list come back", v3); cls.Version != 3 {
		t.Fatalf("the version with them again is %d", cls.Version)
	}
	doc, err := s.Set(ctx, "Pad", a.ID, Values{"note": "second", "lines": []any{Values{"text": "two"}}})
	if err != nil || doc.ClassVersion != 3 || doc.Values["note"] != "second" || dump(doc.Values["lines"]) != dump([]any{Values{"text": "two"}}) {
		t.Fatalf("A under the version with them again: %v %s", err, dump(doc))
	}
	reads := func(s *Store, where string) {
		t.Helper()
		if v1, err := s.Version(ctx, "Pad", a.ID, 1); err != nil || v1.ClassVersion != 1 || v1.Values["note"] != "first" || dump(v1.Values["lines"]) != dump([]any{Values{"text": "one"}}) {
			t.Errorf("%s: the first version of A reads %v %s", where, err, dump(v1))
		}
		if now, err := s.Get(ctx, "Pad", a.ID); err != nil || now.Values["note"] != "second" {
			t.Errorf("%s: A reads %v %s", where, err, dump(now))
		}
		if done, err := s.Get(ctx, "Pad", b.ID); err != nil || done.ClassVersion != 1 || done.State != "done" || done.Values["note"] != nil {
			t.Errorf("%s: B, finished under version 1, reads %v %s", where, err, dump(done))
		}
	}
	reads(s, "after they came back")
	for _, table := range []string{"doc_Pad", "doc_Pad_history"} {
		n := 0
		for _, col := range columnTypes(t, s.db, table) {
			if strings.HasPrefix(strings.ToLower(col), "note ") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s has %d columns note: %v", table, n, columnTypes(t, s.db, table))
		}
	}

	// With another type over values of the history: a change of type.
	if _, err := s.Set(ctx, "Pad", a.ID, Values{"note": nil, "lines": []any{}}); err != nil {
		t.Fatal(err)
	}
	define("taken away again", bare)
	refused("the text comes back a number", with(bare, `"note": {"type": "number"}`), "/variables/note/type")
	refused("the list comes back with another column", with(bare, `"lines": {"type": "rows", "schema": {"text": "text", "n": "int"}}`), "/variables/lines/type")
	refused("the list comes back a text", with(bare, `"lines": {"type": "text"}`), "/variables/lines/type")

	// What never held a value comes back with any type: made again.
	v5 := with(with(bare, `"spare": {"type": "text"}`), `"extra": {"type": "rows", "schema": {"text": "text", "n": "int"}}`)
	define("what never held a value comes back otherwise", v5)
	doc, err = s.Set(ctx, "Pad", a.ID, Values{"spare": "kept", "extra": []any{Values{"text": "x", "n": 2}}})
	if err != nil || doc.Values["spare"] != "kept" || len(doc.Values["extra"].([]any)) != 1 {
		t.Fatalf("A with them: %v %s", err, dump(doc))
	}
	text := "spare TEXT"
	if s.be.postgres {
		text = "spare text"
	}
	if cols := columnTypes(t, s.db, "doc_Pad"); !slices.Contains(cols, text) {
		t.Errorf("spare is not a text: %v", cols)
	}
	// And the text comes back once more, as it was, beside them.
	define("the text comes back a second time", with(v5, `"note": {"type": "text"}`))
	if doc, err = s.Set(ctx, "Pad", a.ID, Values{"note": "second"}); err != nil || doc.Values["note"] != "second" {
		t.Fatalf("A with its note again: %v %s", err, dump(doc))
	}

	// Closed and opened again, every version reads what it wrote.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(path, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	reads(s2, "opened again")
	if doc, err := s2.Set(ctx, "Pad", a.ID, Values{"note": "third"}); err != nil || doc.Values["note"] != "third" || doc.Values["spare"] != "kept" {
		t.Errorf("A after the database was opened again: %v %s", err, dump(doc))
	}
}
