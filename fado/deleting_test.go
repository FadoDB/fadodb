package fado_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// TestTheChapterOnDeleting plays every table of the manual's chapter
// "Deleting and removing" (ADR-0133) against the engine.
func TestTheChapterOnDeleting(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "deleting-and-removing.md"))
	if err != nil {
		t.Fatal(err)
	}
	page = bytes.ReplaceAll(page, []byte("\r\n"), []byte("\n"))
	ctx := context.Background()
	jan := fado.As(fado.Principal{ID: "jan", Kind: fado.ActorPerson})
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, Groups: []string{"accounts"}})
	dan := fado.As(fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}})
	db := notionDB(t, fado.Options{})
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	define := func(text string) {
		t.Helper()
		_, err := db.DefineClass(ctx, []byte(text), dan)
		must(err)
	}
	create := func(class, id string, values fado.Values) {
		t.Helper()
		_, err := db.Create(ctx, class, values, olga, fado.WithID(id))
		must(err)
	}
	gone := func(class, id string) bool {
		_, err := db.Get(ctx, class, id, olga)
		return codeOf(err) == "unknown_document" || codeOf(err) == "unknown_class"
	}
	same := func(row []string, got string) {
		t.Helper()
		if want := row[len(row)-1]; got != want {
			t.Errorf("%s: the engine: %s; the chapter: %s", row[0], got, want)
		}
	}
	// naming is a refusal with the one blocker it names.
	naming := func(err error) string {
		var e *fado.Error
		if !errors.As(err, &e) {
			return fmt.Sprint(err)
		}
		if e.Blockers == nil || len(*e.Blockers) != 1 {
			return "is refused, " + e.Code
		}
		b := (*e.Blockers)[0]
		return "is refused, " + e.Code + ", naming " + b.Name + b.ID
	}
	const lines = `"access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}`

	words := map[string]func([]string){}
	for i, word := range []string{"left out", "any", "never", "finished", "unfinished"} {
		words[word] = func(row []string) {
			said, class := `"deleting": "`+word+`", `, fmt.Sprintf("Contract%d", i)
			if word == "left out" {
				said = ""
			}
			define(`{"name": "` + class + `", ` + said + `"variables": {"n": {"type": "int"}}, "states": {"initial": "open", "list": ["open", "done"], "final": ["done"]},
			  "transitions": [{"name": "end", "from": "open", "to": "done"}], ` + lines + `}`)
			for col, id := range []string{"open", "done"} {
				create(class, id, nil)
				if id == "done" {
					_, err := db.Transition(ctx, class, id, "end", nil, olga)
					must(err)
				}
				got := "is deleted"
				if err := db.Delete(ctx, class, id, olga); err != nil {
					got = "is refused, " + codeOf(err)
				}
				if got != row[col+1] {
					t.Errorf("deleting %s, a document that is %s: the engine: %s; the chapter: %s", word, id, got, row[col+1])
				}
			}
		}
	}
	checks(t, page, "the word of a class", words)

	define(`{"name": "Named", "variables": {"n": {"type": "int"}}, "states": {"initial": "o", "list": ["o"]}, ` + lines + `}`)
	pointers := map[string]func([]string){}
	for i, word := range []string{"left out", "block", "cascade", "empty"} {
		pointers[word] = func(row []string) {
			said, class, id := `, "on_delete": "`+word+`"`, fmt.Sprintf("Holder%d", i), fmt.Sprintf("N-%d", i)
			if word == "left out" {
				said = ""
			}
			define(`{"name": "` + class + `", "variables": {"to": {"type": "ref", "class": "Named"` + said + `}}, "states": {"initial": "o", "list": ["o"]}, ` + lines + `}`)
			create("Named", id, nil)
			create(class, "H", fado.Values{"to": "Named:" + id})
			err := db.Delete(ctx, "Named", id, olga)
			doc, _ := db.Get(ctx, class, "H", olga)
			switch {
			case err != nil:
				same(row, "is refused, "+codeOf(err))
			case doc == nil:
				same(row, "is done, and this document is deleted too")
			case doc.Values["to"] == nil:
				same(row, "is done, and the pointer is emptied")
			}
		}
	}
	checks(t, page, "the word of a pointer", pointers)

	// The case: the receipt as the chapter shows it.
	for _, app := range []string{"Expenses", "Books"} {
		_, err := db.DefineApp(ctx, []byte(`{"name": "`+app+`"}`), dan)
		must(err)
	}
	for _, class := range []string{"Expense", "Vendor"} {
		define(`{"name": "` + class + `", "app": "Expenses", "variables": {"n": {"type": "text"}}, "states": {"initial": "o", "list": ["o"]}, ` + lines + `}`)
	}
	receipt := strings.TrimSuffix(strings.TrimPrefix(marked(t, page, "the receipt"), "```json\n"), "```")
	if i := strings.Index(receipt, "\n```"); i > 0 {
		receipt = receipt[:i]
	}
	define(receipt)
	define(`{"name": "JournalEntry", "app": "Books", "variables": {"expense": {"type": "ref", "class": "Expense"}}, "states": {"initial": "o", "list": ["o"]}, ` + lines + `}`)
	_, err = db.DefineTable(ctx, []byte(`{"name": "Rates", "app": "Expenses", "columns": {"k": "text"}, "key": ["k"]}`), dan)
	must(err)
	create("Expense", "EX-104", nil)
	create("Vendor", "V-12", nil)
	create("Document", "D-1", fado.Values{"number": "1", "expense": "Expense:EX-104"})
	create("Document", "D-7", fado.Values{"number": "7", "vendor": "Vendor:V-12"})
	checks(t, page, "a delete", map[string]func([]string){
		"Jan deletes EX-104, and D-1's delete line does not let him": func(row []string) {
			same(row, naming(db.Delete(ctx, "Expense", "EX-104", jan)))
		},
		"Olga deletes EX-104 while JE-9 names it": func(row []string) {
			create("JournalEntry", "JE-9", fado.Values{"expense": "Expense:EX-104"})
			same(row, naming(db.Delete(ctx, "Expense", "EX-104", olga)))
			must(db.Delete(ctx, "JournalEntry", "JE-9", olga))
		},
		"Olga deletes V-12 while D-7 names it": func(row []string) {
			same(row, naming(db.Delete(ctx, "Vendor", "V-12", olga)))
		},
		"Olga deletes EX-104 once JE-9 is gone": func(row []string) {
			got, err := db.DeleteAll(ctx, "Expense", "EX-104", olga)
			must(err)
			if len(got.Gone) == 1 && got.Gone[0] == (fado.DocRef{Class: "Document", ID: "D-1"}) && gone("Document", "D-1") {
				same(row, "is done, and D-1 is deleted too")
			} else {
				same(row, fmt.Sprintf("%+v", got))
			}
		},
	})

	remove := func(name string, who fado.Option) error {
		_, err := db.RemoveClass(ctx, name, who)
		return err
	}
	many := func(name, word string, n int) {
		define(`{"name": "` + name + `", ` + word + `"variables": {"n": {"type": "int"}}, "states": {"initial": "o", "list": ["o"]},
		  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "USER() = \"olga\""}}`)
		for i := range n {
			create(name, fmt.Sprint("S-", i), nil)
		}
	}
	checks(t, page, "a removal", map[string]func([]string){
		"Dan removes Vendor while Document points at it": func(row []string) { same(row, naming(remove("Vendor", dan))) },
		"Dan removes a class with 40 documents whose delete line is Olga's": func(row []string) {
			many("Scratch", "", 40)
			got, err := db.RemoveClass(ctx, "Scratch", dan)
			must(err)
			if gone("Scratch", "S-1") {
				same(row, fmt.Sprintf("is done, and the %d documents are gone", got.Classes[0].Documents))
			}
		},
		"Dan removes a class that says never and holds a document": func(row []string) {
			many("Formal", `"deleting": "never", `, 1)
			same(row, strings.Replace(naming(remove("Formal", dan)), "naming Formal", "naming the class itself", 1))
		},
		"Olga, who is no designer, removes a class": func(row []string) { same(row, naming(remove("Vendor", olga))) },
		"Dan removes the app Expenses while JournalEntry of another app points into it": func(row []string) {
			_, err := db.RemoveApp(ctx, "Expenses", dan)
			same(row, naming(err))
		},
		"Dan removes the app Expenses once JournalEntry is gone": func(row []string) {
			must(remove("JournalEntry", dan))
			would, err := db.PreviewRemove(ctx, fado.RemovalOf{App: "Expenses"}, dan)
			must(err)
			got, err := db.RemoveApp(ctx, "Expenses", dan)
			must(err)
			if would.Blocked == nil && len(got.Classes) == 3 && len(got.Tables) == 1 && gone("Document", "D-7") {
				same(row, "is done, with its classes and its tables")
			}
		},
	})
}
