package store

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// The case of ADR-0133: Jan files Expense EX-104 with its receipt D-1,
// Journal Entry JE-9 books it, D-7 is an invoice from Vendor V-12. Olga
// is of accounts, Dan is a designer.
var (
	delJan  = Principal{ID: "jan", Kind: ActorPerson}
	delOlga = Principal{ID: "olga", Kind: ActorPerson, Groups: []string{"accounts"}}
	delDan  = Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}
	delRoot = Principal{ID: "cat", Kind: ActorPerson, System: []string{GroupContentAdministrators}}
)

const (
	delAccess = `"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}`
	delVendor = `{"name": "Vendor", "app": "Expenses", "variables": {"name": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]}, ` + delAccess + `}`
	delExp    = `{"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}}, "states": {"initial": "draft", "list": ["draft", "paid"], "final": ["paid"]},
	  "transitions": [{"name": "pay", "from": "draft", "to": "paid"}], ` + delAccess + `}`
	delDoc = `{"name": "Document", "app": "Expenses", "deleting": "unfinished", "variables": {
	    "expense": {"type": "ref", "class": "Expense", "on_delete": "cascade"}, "vendor": {"type": "ref", "class": "Vendor"},
	    "seen_with": {"type": "array<ref>", "class": "Vendor", "on_delete": "empty"},
	    "lines": {"type": "rows", "schema": {"what": "text", "for": {"type": "ref", "on_delete": "empty"}}}},
	  "states": {"initial": "draft", "list": ["draft", "booked"], "final": ["booked"]}, "transitions": [{"name": "book", "from": "draft", "to": "booked"}],
	  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "INGROUP(\"accounts\")"}}`
	delNote = `{"name": "Note", "app": "Expenses", "variables": {"about": {"type": "ref", "class": "Document", "on_delete": "cascade"}},
	  "states": {"initial": "open", "list": ["open"]}, "rules": [{"on": "delete", "do": [{"action": "emit", "event": "note.gone"}]}], ` + delAccess + `}`
	delEntry = `{"name": "JournalEntry", "app": "Books", "variables": {"expense": {"type": "ref", "class": "Expense"}},
	  "states": {"initial": "open", "list": ["open"]}, "access": {"read": "INGROUP(\"accounts\")", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`
)

func openDeleting(t *testing.T, defs ...string) (*Store, string) {
	t.Helper()
	s, path := openStore(t, Options{})
	ctx := context.Background()
	for _, app := range []string{"Expenses", "Books"} {
		if _, err := s.DefineApp(ctx, []byte(`{"name": "`+app+`"}`), As(delDan)); err != nil {
			t.Fatal(err)
		}
	}
	if len(defs) == 0 {
		defs = []string{delVendor, delExp, delDoc, delNote, delEntry}
	}
	for _, def := range defs {
		if _, err := s.DefineClass(ctx, []byte(def), As(delDan)); err != nil {
			t.Fatal(err)
		}
	}
	return s, path
}

func openedAgain(t *testing.T, s *Store, path string) *Store {
	t.Helper()
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again, err := Open(path, Options{Now: s.now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { again.Close() })
	return again
}

func makes(t *testing.T, s *Store, class, id string, values Values) {
	t.Helper()
	if _, err := s.Create(context.Background(), class, values, As(delOlga), WithID(id)); err != nil {
		t.Fatalf("create %s %s: %v", class, id, err)
	}
}

func there(s *Store, class, id string) bool {
	_, err := s.Get(context.Background(), class, id, As(delOlga))
	return err == nil
}

func blockedBy(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) || e.Code != CodeBlocked || e.Blockers == nil {
		t.Fatalf("want blocked with its blockers, got %v", err)
	}
	return e
}

func checkSealed(t *testing.T, s *Store) {
	t.Helper()
	got, err := s.checkLog(context.Background())
	if err != nil || len(got.Faults) != 0 {
		t.Fatalf("the check of the log: %+v, %v", got, err)
	}
}

func TestDeleting_TheWordOfTheClass(t *testing.T) {
	for word, want := range map[string][2]bool{"": {true, true}, "any": {true, true}, "never": {false, false}, "finished": {false, true}, "unfinished": {true, false}} {
		t.Run("deleting "+word, func(t *testing.T) {
			def := `{"name": "Contract", "deleting": "` + word + `", "variables": {"n": {"type": "int"}}, "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]},
			  "transitions": [{"name": "end", "from": "open", "to": "done"}], ` + delAccess + `}`
			s, _ := openDeleting(t, def)
			ctx := context.Background()
			for i, id := range []string{"open", "done"} {
				makes(t, s, "Contract", id, nil)
				if id == "done" {
					if _, err := s.Transition(ctx, "Contract", id, "end", nil, As(delOlga)); err != nil {
						t.Fatal(err)
					}
				}
				// A content administrator with a reason is held to it too.
				for _, who := range []Principal{delOlga, delRoot} {
					pv, err := s.PreviewDelete(ctx, "Contract", id, As(who), Reason("tidying"))
					if err != nil || (len(pv.Errors) == 0) != want[i] {
						t.Fatalf("a preview of %s as %s: %+v, %v", id, who.ID, pv, err)
					}
				}
				err := s.Delete(ctx, "Contract", id, As(delRoot), Reason("tidying"))
				if want[i] && err != nil {
					t.Fatalf("%s is not deleted: %v", id, err)
				}
				var e *Error
				if !want[i] && (!errors.As(err, &e) || e.Code != CodeNotAllowed || e.Path != "/deleting") {
					t.Fatalf("%s is deleted: %v", id, err)
				}
			}
		})
	}
}

func TestDeleting_DefinitionsRefused(t *testing.T) {
	s, _ := openDeleting(t, delVendor)
	for _, c := range []struct{ vars, extra, path string }{
		{`"a": {"type": "text"}`, `"deleting": "sometimes",`, "/deleting"},
		{`"a": {"type": "text", "on_delete": "block"}`, "", "/variables/a/on_delete"},
		{`"a": {"type": "ref", "on_delete": "delete"}`, "", "/variables/a/on_delete"},
		{`"a": {"type": "ref", "required": true, "on_delete": "empty"}`, "", "/variables/a/on_delete"},
		{`"a": {"type": "rows", "schema": {"b": {"type": "text", "on_delete": "empty"}}}`, "", "/variables/a/schema/b/on_delete"},
		{`"a": {"type": "definition", "formula": "\"class:Vendor\""}`, "", "/variables/a/type"},
	} {
		_, err := s.DefineClass(context.Background(), []byte(`{"name": "Bad", `+c.extra+` "variables": {`+c.vars+`}, "states": {"initial": "o", "list": ["o"]}, `+delAccess+`}`), As(delDan))
		var diags model.Diagnostics
		if !errors.As(err, &diags) || len(diags) == 0 || diags[0].Path != c.path || diags[0].Hint == "" {
			t.Errorf("%s %s: want a finding with a hint at %s, got %v", c.extra, c.vars, c.path, err)
		}
	}
	if _, err := s.DefineTable(context.Background(), []byte(`{"name": "T", "columns": {"k": "text", "d": {"type": "ref", "on_delete": "cascade"}}, "key": ["k"]}`), As(delDan)); err == nil {
		t.Error("a column of a table took on_delete")
	}
}

func TestDeleting_TheChain(t *testing.T) {
	s, path := openDeleting(t)
	ctx := context.Background()
	makes(t, s, "Expense", "EX-104", nil)
	makes(t, s, "Document", "D-1", Values{"expense": "Expense:EX-104"})
	makes(t, s, "Note", "N-1", Values{"about": "Document:D-1"})
	makes(t, s, "Document", "D-2", Values{"lines": []any{map[string]any{"what": "taxi", "for": "Expense:EX-104"}, map[string]any{"what": "hotel"}}})
	all := []DocRef{{"Expense", "EX-104"}, {"Document", "D-1"}, {"Note", "N-1"}}
	allThere := func(want bool) {
		t.Helper()
		for _, d := range all {
			if there(s, d.Class, d.ID) != want {
				t.Fatalf("%s is there: %v", d, !want)
			}
		}
	}

	// Jan may delete the expense and not its receipt: the receipt's own
	// line holds it, and nothing goes.
	e := blockedBy(t, s.Delete(ctx, "Expense", "EX-104", As(delJan)))
	if b := *e.Blockers; len(b) != 1 || b[0].Class != "Document" || b[0].ID != "D-1" || !strings.Contains(b[0].Why, "jan may not delete") {
		t.Fatalf("Jan's blockers: %+v", b)
	}
	allThere(true)

	// Booked, the expense is held by the entry, which Olga may read and
	// Jan may not.
	makes(t, s, "JournalEntry", "JE-9", Values{"expense": "Expense:EX-104"})
	e = blockedBy(t, s.Delete(ctx, "Expense", "EX-104", As(delOlga)))
	if b := *e.Blockers; len(b) != 1 || b[0].ID != "JE-9" || e.Unseen != 0 || !strings.Contains(b[0].Why, "pointer expense") {
		t.Fatalf("Olga's blockers: %+v", e)
	}
	e = blockedBy(t, s.Delete(ctx, "Expense", "EX-104", As(delJan)))
	if e.Unseen != 1 || strings.Contains(e.Error(), "JE-9") {
		t.Fatalf("Jan is told of an entry he may not read: %+v", e)
	}
	allThere(true)
	if err := s.Delete(ctx, "JournalEntry", "JE-9", As(delOlga)); err != nil {
		t.Fatal(err)
	}

	// The preview says what goes and writes nothing; the delete does it.
	pv, err := s.PreviewDelete(ctx, "Expense", "EX-104", As(delOlga))
	goes := all[1:]
	if err != nil || len(pv.Errors) != 0 || !reflect.DeepEqual(pv.Goes, goes) || !reflect.DeepEqual(pv.Emptied, []DocRef{{"Document", "D-2"}}) {
		t.Fatalf("the preview: %+v, %v", pv, err)
	}
	allThere(true)
	for range 2 { // sent again with its key it is answered the same
		got, err := s.DeleteAll(ctx, "Expense", "EX-104", As(delOlga), Key("k1"))
		if err != nil || !reflect.DeepEqual(got.Gone, goes) || !reflect.DeepEqual(got.Emptied, pv.Emptied) {
			t.Fatalf("the delete: %+v, %v", got, err)
		}
	}
	allThere(false)
	d2, err := s.Get(ctx, "Document", "D-2", As(delOlga))
	if err != nil || d2.Version != 2 || !strings.Contains(dump(d2), "taxi") || strings.Contains(dump(d2), "EX-104") {
		t.Fatalf("the document whose line was emptied: %s, %v", dump(d2), err)
	}
	// Each has its own event, caused by the first, and the actions of its
	// class on a delete ran.
	root, _ := s.Events(ctx, "Expense", "EX-104", As(delOlga))
	last := root[len(root)-1]
	note, err := s.Events(ctx, "Note", "N-1", As(delOlga))
	if err != nil || len(note) != 3 || note[1].Kind != EventDeleted || note[1].CauseEventID != last.ID || note[2].Name != "note.gone" {
		t.Fatalf("the events of the note: %s, %v", dump(note), err)
	}
	checkSealed(t, s)
	s = openedAgain(t, s, path)
	allThere(false)
	checkSealed(t, s)
}

func TestDeleting_ListsAndFinishedDocuments(t *testing.T) {
	s, _ := openDeleting(t)
	ctx := context.Background()
	makes(t, s, "Vendor", "V-12", nil)
	makes(t, s, "Vendor", "V-13", nil)
	makes(t, s, "Document", "D-7", Values{"vendor": "Vendor:V-12"})
	makes(t, s, "Document", "D-8", Values{"seen_with": []any{"Vendor:V-13", "Vendor:V-12"}})
	e := blockedBy(t, s.Delete(ctx, "Vendor", "V-12", As(delOlga)))
	if b := *e.Blockers; len(b) != 1 || b[0].ID != "D-7" {
		t.Fatalf("the blockers of the vendor: %+v", b)
	}
	if _, err := s.Set(ctx, "Document", "D-7", Values{"vendor": nil}, As(delOlga)); err != nil {
		t.Fatal(err)
	}
	// A finished document is not changed, so its list holds the vendor.
	makes(t, s, "Document", "D-9", Values{"seen_with": []any{"Vendor:V-13"}})
	if _, err := s.Transition(ctx, "Document", "D-9", "book", nil, As(delOlga)); err != nil {
		t.Fatal(err)
	}
	e = blockedBy(t, s.Delete(ctx, "Vendor", "V-13", As(delOlga)))
	if b := *e.Blockers; len(b) != 1 || b[0].ID != "D-9" || !strings.Contains(b[0].Why, "would be emptied") {
		t.Fatalf("a finished document whose list names the vendor: %+v", b)
	}
	if err := s.Delete(ctx, "Vendor", "V-12", As(delOlga)); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get(ctx, "Document", "D-8", As(delOlga))
	if !reflect.DeepEqual(got.Values["seen_with"], []any{"Vendor:V-13"}) {
		t.Fatalf("the list after the delete: %v", got.Values["seen_with"])
	}
	checkSealed(t, s)
}

func TestDeleting_ManyBlockersAreCounted(t *testing.T) {
	s, _ := openDeleting(t)
	ctx := context.Background()
	makes(t, s, "Vendor", "V-12", nil)
	docs := make([]Values, maxLooked+50)
	for i := range docs {
		docs[i] = Values{"vendor": "Vendor:V-12"}
	}
	if _, err := s.CreateMany(ctx, "Document", docs, As(delOlga)); err != nil {
		t.Fatal(err)
	}
	e := blockedBy(t, s.Delete(ctx, "Vendor", "V-12", As(delOlga)))
	if len(*e.Blockers) != MaxBlockers || e.More != len(docs)-MaxBlockers {
		t.Fatalf("%d named and %d more of %d", len(*e.Blockers), e.More, len(docs))
	}
}

func TestDeleting_ACircleGoesOnce(t *testing.T) {
	def := `{"name": "Part", "variables": {"of": {"type": "ref", "class": "Part", "on_delete": "cascade"}}, "states": {"initial": "o", "list": ["o"]}, ` + delAccess + `}`
	s, _ := openDeleting(t, def)
	ctx := context.Background()
	makes(t, s, "Part", "a", nil)
	makes(t, s, "Part", "b", Values{"of": "Part:a"})
	makes(t, s, "Part", "c", Values{"of": "Part:b"})
	if _, err := s.Set(ctx, "Part", "a", Values{"of": "Part:c"}, As(delOlga)); err != nil {
		t.Fatal(err)
	}
	got, err := s.DeleteAll(ctx, "Part", "a", As(delOlga))
	if err != nil || len(got.Gone) != 2 {
		t.Fatalf("a circle: %+v, %v", got, err)
	}
	checkSealed(t, s)
}

const delFace = `{"name": "Face", "variables": {"name": {"type": "text"}, "app": {"type": "definition", "on_delete": "cascade"},
    "of": {"type": "definition", "on_delete": "cascade"}, "shows": {"type": "array<definition>"}},
  "states": {"initial": "draft", "list": ["draft"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "INGROUP(\"designers\")"}}`

func TestRemove_AClass(t *testing.T) {
	scratch := `{"name": "Scratch", "variables": {"n": {"type": "int"}, "tags": {"type": "array<text>"}}, "states": {"initial": "o", "list": ["o", "f"], "final": ["f"]},
	  "transitions": [{"name": "end", "from": "o", "to": "f"}], "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "USER() = \"olga\""}}`
	s, path := openDeleting(t, scratch)
	ctx := context.Background()
	for i := range 40 {
		makes(t, s, "Scratch", "S-"+itoa(i), Values{"n": i, "tags": []any{"a", "b"}})
	}
	if _, err := s.Transition(ctx, "Scratch", "S-0", "end", nil, As(delOlga)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveClass(ctx, "Scratch", As(delOlga)); code(err) != CodeForbidden {
		t.Fatalf("somebody who is no designer removes a class: %v", err)
	}
	// The word of the class holds for the removal.
	never := strings.Replace(scratch, `"variables"`, `"deleting": "never", "variables"`, 1)
	if _, err := s.DefineClass(ctx, []byte(never), As(delDan)); err != nil {
		t.Fatal(err)
	}
	_, err := s.RemoveClass(ctx, "Scratch", As(delDan))
	if b := *blockedBy(t, err).Blockers; len(b) != 1 || b[0].Name != "Scratch" || !strings.Contains(b[0].Why, "holds 40 documents") {
		t.Fatalf("a class that keeps its documents: %+v", b)
	}
	if _, err := s.DefineClass(ctx, []byte(scratch), As(delDan)); err != nil {
		t.Fatal(err)
	}
	want := []RemovedClass{{"Scratch", 40}}
	if pv, err := s.PreviewRemove(ctx, RemovalOf{Class: "Scratch"}, As(delDan)); err != nil || pv.Blocked != nil || !reflect.DeepEqual(pv.Classes, want) || !there(s, "Scratch", "S-1") {
		t.Fatalf("the preview: %+v, %v", pv, err)
	}
	// Olga's delete line is not asked of Dan.
	if got, err := s.RemoveClass(ctx, "scratch", As(delDan)); err != nil || !reflect.DeepEqual(got.Classes, want) {
		t.Fatalf("the removal: %+v, %v", got, err)
	}
	gone := func(when string) {
		t.Helper()
		if _, ok := s.Class("Scratch"); ok || there(s, "Scratch", "S-1") {
			t.Fatalf("%s: the class is there", when)
		}
		defs, err := s.Definitions(ctx, DefinitionClass, "Scratch", As(delDan))
		if err != nil || len(defs) != 3 || defs[2].Removed == nil || defs[2].Removed.By != "dan" {
			t.Fatalf("%s: the log of definitions: %s, %v", when, dump(defs), err)
		}
		var n int
		if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM "doc_Scratch_history"`).Scan(&n); err != nil || n != 41 {
			t.Fatalf("%s: the histories: %d, %v", when, n, err)
		}
		checkSealed(t, s)
	}
	gone("removed")
	s = openedAgain(t, s, path)
	gone("opened again")
	// Defined again it is the next version, starts empty, and an old id
	// stays taken.
	again := strings.Replace(scratch, `"tags": {"type": "array<text>"}`, `"note": {"type": "text"}`, 1)
	cls, err := s.DefineClass(ctx, []byte(again), As(delDan))
	if err != nil || cls.Version != 4 {
		t.Fatalf("defined again: %+v, %v", cls, err)
	}
	if n, err := s.Count(ctx, Filter{Class: "Scratch"}, As(delOlga)); err != nil || n != 0 {
		t.Fatalf("it starts with %d documents, %v", n, err)
	}
	if _, err := s.Create(ctx, "Scratch", nil, As(delOlga), WithID("S-1")); code(err) != CodeDuplicate {
		t.Fatalf("an old id is free: %v", err)
	}
	makes(t, s, "Scratch", "new", Values{"note": "x"})
	checkSealed(t, s)
	s = openedAgain(t, s, path)
	if !there(s, "Scratch", "new") {
		t.Fatal("the new document is not there after opening again")
	}
	checkSealed(t, s)
}

func TestRemove_AClassThatNeverHadADocument(t *testing.T) {
	s, path := openDeleting(t, delVendor)
	ctx := context.Background()
	if _, err := s.RemoveClass(ctx, "Vendor", As(delDan)); err != nil {
		t.Fatal(err)
	}
	s = openedAgain(t, s, path)
	other := strings.Replace(delVendor, `"name": {"type": "text"}`, `"name": {"type": "int"}`, 1)
	if cls, err := s.DefineClass(ctx, []byte(other), As(delDan)); err != nil || cls.Version != 2 {
		t.Fatalf("defined again with another type: %+v, %v", cls, err)
	}
	makes(t, s, "Vendor", "V-1", Values{"name": 1})
	checkSealed(t, s)
}

func TestRemove_WhatHoldsAClass(t *testing.T) {
	s, _ := openDeleting(t, delVendor, delExp, delDoc, delFace,
		`{"name": "Reader", "variables": {"n": {"type": "text"}, "v": {"type": "text", "mode": "triggered", "on": ["refresh"], "formula": "LOOKUP(Vendor, name, id = THIS.n)"}}, "states": {"initial": "o", "list": ["o"]}, `+delAccess+`}`,
		`{"name": "Maker", "variables": {"n": {"type": "text"}}, "states": {"initial": "o", "list": ["o", "p"]}, "transitions": [{"name": "go", "from": "o", "to": "p"}],
		  "rules": [{"on": "transition", "name": "go", "do": [{"action": "create", "class": "Vendor", "values": {"name": "n"}}]}], `+delAccess+`}`,
		`{"name": "Loose", "variables": {"any": {"type": "ref"}}, "states": {"initial": "o", "list": ["o"]}, `+delAccess+`}`)
	ctx := context.Background()
	makes(t, s, "Vendor", "V-12", nil)
	makes(t, s, "Loose", "L-1", Values{"any": "Vendor:V-12"})
	makes(t, s, "Face", "own", Values{"of": "class:Vendor"})
	makes(t, s, "Face", "list", Values{"shows": []any{"class:Vendor"}})
	if _, err := s.Create(ctx, "Face", Values{"of": "class:Nothing"}, As(delOlga)); code(err) != CodeUnknownClass {
		t.Fatalf("a screen of a class that is not there: %v", err)
	}
	if _, err := s.Create(ctx, "Face", Values{"of": "Vendor"}, As(delOlga)); code(err) != CodeBadValue {
		t.Fatalf("a screen that names no definition: %v", err)
	}
	_, err := s.RemoveClass(ctx, "Vendor", As(delDan))
	var names []string
	for _, b := range *blockedBy(t, err).Blockers {
		names = append(names, b.Name+b.ID)
	}
	if got := strings.Join(names, ","); got != "Document,Reader,Maker,list,L-1" && got != "Document,Reader,Maker,L-1,list" {
		t.Fatalf("the blockers: %s, %v", got, err)
	}
	if !there(s, "Face", "own") || !there(s, "Vendor", "V-12") {
		t.Fatal("a refused removal took something")
	}
	for _, name := range []string{"Document", "Reader", "Maker", "Loose"} {
		if _, err := s.RemoveClass(ctx, name, As(delDan)); err != nil {
			t.Fatalf("remove %s: %v", name, err)
		}
	}
	if err := s.Delete(ctx, "Face", "list", As(delDan)); err != nil {
		t.Fatal(err)
	}
	// Its own screen goes with it.
	got, err := s.RemoveClass(ctx, "Vendor", As(delDan))
	if err != nil || !reflect.DeepEqual(got.Goes, []DocRef{{"Face", "own"}}) || there(s, "Face", "own") {
		t.Fatalf("the removal: %+v, %v", got, err)
	}
	checkSealed(t, s)
	if _, err := s.RemoveClass(ctx, model.DesignRecordClass, As(delDan)); code(err) != CodeReadOnly {
		t.Fatalf("a class of the engine: %v", err)
	}
}

func TestRemove_AnApp(t *testing.T) {
	s, path := openDeleting(t, delVendor, delExp, delDoc, delNote, delEntry, delFace)
	ctx := context.Background()
	for _, def := range []string{`{"name": "Rates", "app": "Expenses", "columns": {"k": "text"}, "key": ["k"], "access": {"read": "TRUE", "write": "TRUE"}}`,
		`{"name": "Codes", "app": "Books", "columns": {"k": "text"}, "key": ["k"], "access": {"read": "TRUE", "write": "TRUE"}}`} {
		if _, err := s.DefineTable(ctx, []byte(def), As(delDan)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.ImportRows(ctx, "Rates", []Values{{"k": "a"}, {"k": "b"}}); err != nil {
		t.Fatal(err)
	}
	makes(t, s, "Vendor", "V-12", nil)
	makes(t, s, "Expense", "EX-104", nil)
	makes(t, s, "Document", "D-1", Values{"expense": "Expense:EX-104", "vendor": "Vendor:V-12"})
	makes(t, s, "JournalEntry", "JE-9", Values{"expense": "Expense:EX-104"})
	makes(t, s, "Face", "home", Values{"app": "app:Expenses"})
	if _, err := s.Create(ctx, model.DesignRecordClass, Values{"app": "Expenses", "kind": "note", "heading": "Why"}, As(delDan)); err != nil {
		t.Fatal(err)
	}
	// An entry of the app Books points at an expense: the app is held, and
	// all of it stays.
	_, err := s.RemoveApp(ctx, "Expenses", As(delDan))
	if b := *blockedBy(t, err).Blockers; len(b) != 1 || b[0].Name != "JournalEntry" {
		t.Fatalf("what holds the app: %+v", b)
	}
	if !there(s, "Document", "D-1") || !there(s, "Face", "home") {
		t.Fatal("a refused removal took something")
	}
	if _, err := s.RemoveClass(ctx, "JournalEntry", As(delDan)); err != nil {
		t.Fatal(err)
	}
	got, err := s.RemoveApp(ctx, "expenses", As(delDan))
	if err != nil || len(got.Classes) != 4 || !reflect.DeepEqual(got.Tables, []RemovedTable{{"Rates", 2}}) || got.Records != 1 || !reflect.DeepEqual(got.Goes, []DocRef{{"Face", "home"}}) {
		t.Fatalf("the removal: %s, %v", dump(got), err)
	}
	for _, when := range []string{"removed", "opened again"} {
		if _, ok := s.App("Expenses"); ok {
			t.Fatalf("%s: the app is there", when)
		}
		if _, ok := s.Class("Vendor"); ok || there(s, "Face", "home") {
			t.Fatalf("%s: something of the app is there", when)
		}
		if tables := strings.Join(s.Tables(), ","); tables != "Codes,"+systemTables {
			t.Fatalf("%s: the tables: %s", when, tables)
		}
		if _, ok := s.Class("Face"); !ok {
			t.Fatalf("%s: a class of no app went", when)
		}
		defs, err := s.Definitions(ctx, DefinitionApp, "Expenses", As(delDan))
		if err != nil || len(defs) != 1 || defs[0].Removed == nil {
			t.Fatalf("%s: the log of definitions: %s, %v", when, dump(defs), err)
		}
		checkSealed(t, s)
		s = openedAgain(t, s, path)
	}
	if _, err := s.RemoveApp(ctx, model.SystemApp, As(delDan)); code(err) != CodeReadOnly {
		t.Fatalf("the engine's app: %v", err)
	}
	if _, err := s.PreviewRemove(ctx, RemovalOf{Class: "Face", App: "Books"}, As(delDan)); code(err) != CodeBadValue {
		t.Fatalf("two things named at once: %v", err)
	}
}

// What a removed class queued ends without a fault: a wake-up finds
// nothing, a schedule waits no more.
func TestRemove_WhatWasQueued(t *testing.T) {
	def := `{"name": "Timed", "variables": {"n": {"type": "int"}, "at": {"type": "datetime", "mode": "triggered", "on": ["schedule:daily at 06:00"], "formula": "NOW()"}},
	  "states": {"initial": "o", "list": ["o", "p"]}, "transitions": [{"name": "late", "from": "o", "to": "p", "after": "1d"}], ` + delAccess + `}`
	s, path := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Timed", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveClass(ctx, "Timed", asSetup); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM outbox WHERE doc_id = '' AND status = 'pending'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d schedules wait, %v", n, err)
	}
	s = openedAgain(t, s, path)
	if _, err := s.Drain(ctx, asSetup); err != nil {
		t.Fatal(err)
	}
	checkSealed(t, s)
}

// An action a document had queued to another system ends dead once its
// class is removed: it is not sent, and nothing else is harmed.
func TestRemove_AnUnsentAction(t *testing.T) {
	sent := 0
	s, _ := openStore(t, Options{Actions: map[string]ActionFunc{"ledger.post": func(context.Context, *ActionCall) (Values, error) {
		sent++
		return nil, nil
	}}})
	ctx := context.Background()
	if _, err := s.DefineAction(ctx, []byte(`{"name": "ledger.post", "params": {"n": {"type": "int"}}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Sent", "variables": {"n": {"type": "int"}}, "states": {"initial": "o", "list": ["o"]},
	  "rules": [{"on": "create", "do": [{"action": "ledger.post", "args": {"n": "n"}}]}], `+delAccess+`}`), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Sent", Values{"n": 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RemoveClass(ctx, "Sent", asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Drain(ctx, asSetup); err != nil {
		t.Fatal(err)
	}
	rows, err := s.Outbox(ctx, OutboxFilter{}, asSetup)
	if err != nil || len(rows) != 1 || rows[0].Status != ActionDead || sent != 0 {
		t.Fatalf("the queue after the removal: sent %d, %s, %v", sent, dump(rows), err)
	}
	checkSealed(t, s)
}

// The copy of the analytical engine lets a removed class go, and one
// defined again under the name is copied whole.
func TestRemove_TheCopyFollows(t *testing.T) {
	c := newMemCopy()
	s, _, ctx := stocked(t, c)
	def := `{"name": "Scratch", "variables": {"n": {"type": "int"}}, "states": {"initial": "o", "list": ["o"]}, ` + delAccess + `}`
	again := func(id string) {
		t.Helper()
		if _, err := s.DefineClass(ctx, []byte(def), asSetup); err != nil {
			t.Fatal(err)
		}
		makes(t, s, "Scratch", id, Values{"n": 1})
		mustFeed(t, s)
		if got := c.held("Scratch"); !strings.HasPrefix(got, id+" ") || strings.Contains(got, ";") {
			t.Fatalf("the copy holds %q", got)
		}
	}
	again("S-1")
	if _, err := s.RemoveClass(ctx, "Scratch", asSetup); err != nil {
		t.Fatal(err)
	}
	mustFeed(t, s)
	if got := c.held("Scratch") + c.held("Scratch"+copyVersions) + c.mark("class:Scratch"); got != "" {
		t.Fatalf("the copy still holds %q", got)
	}
	again("S-2")
}

// A document that goes along holds nothing, though another pointer of it
// says block; and one that goes along is not emptied besides.
func TestDeleting_WhatGoesHoldsNothing(t *testing.T) {
	part := `{"name": "Part", "variables": {"beside": {"type": "ref", "class": "Part"}, "near": {"type": "ref", "class": "Part", "on_delete": "empty"}, "of": {"type": "ref", "class": "Part", "on_delete": "cascade"}},
	  "states": {"initial": "o", "list": ["o"]}, ` + delAccess + `}`
	s, _ := openDeleting(t, part)
	makes(t, s, "Part", "a", nil)
	makes(t, s, "Part", "b", Values{"of": "Part:a", "beside": "Part:a", "near": "Part:a"})
	got, err := s.DeleteAll(context.Background(), "Part", "a", As(delOlga))
	if err != nil || !reflect.DeepEqual(got.Gone, []DocRef{{"Part", "b"}}) || len(got.Emptied) != 0 {
		t.Fatalf("the delete: %+v, %v", got, err)
	}
}
