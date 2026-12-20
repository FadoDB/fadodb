package fado_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// The section of the chapter on lists that says a pointer's choices
// (ADR-0128): a ref whose word choices names a live list of its class
// may point only at a document of that list. TestAPointersChoices takes
// the two classes out of the section, plays its story, and holds its
// tables to what the engine answers.
func TestAPointersChoices(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "lists.md"))
	if err != nil {
		t.Fatal(err)
	}
	page = bytes.ReplaceAll(page, []byte("\r\n"), []byte("\n"))
	ctx := context.Background()
	classes := map[string][]byte{}
	for _, m := range regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllSubmatch(page, -1) {
		if kindOf(m[1]) == "class" {
			classes[className(string(m[1]))] = m[1]
		}
	}
	db := notionDB(t, fado.Options{})
	for _, name := range []string{"Week", "Piece"} {
		if classes[name] == nil {
			t.Fatalf("the chapter shows the class %s", name)
		}
		if _, err := db.DefineClass(ctx, classes[name], setup); err != nil {
			t.Fatal(err)
		}
	}
	ewa := person("ewa", "finance")
	for _, w := range []struct{ id, name, factory string }{{"F1-1", "F1 week 1", "F1"}, {"F2-1", "F2 week 1", "F2"}, {"F2-2", "F2 week 2", "F2"}} {
		if _, err := db.Create(ctx, "Week", fado.Values{"name": w.name, "factory": w.factory}, ewa, fado.WithID(w.id)); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []struct{ id, factory string }{{"P-1", "F2"}, {"P-2", "F1"}} {
		if _, err := db.Create(ctx, "Piece", fado.Values{"number": p.id, "factory": p.factory}, ewa, fado.WithID(p.id)); err != nil {
			t.Fatal(err)
		}
	}

	// Each piece offers the weeks of its factory.
	for _, row := range rows(marked(t, page, "the choices")) {
		piece, want := row[0], row[2]
		got, err := db.Live(ctx, "Piece", piece, "weeks", ewa)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range got.Rows {
			ids = append(ids, r.ID)
			if r.Values["title"] == nil {
				t.Errorf("the row %s of the weeks of %s has no title, and the chapter's list names it", r.ID, piece)
			}
		}
		if strings.Join(ids, ", ") != want {
			t.Errorf("the weeks of %s are %v, and the chapter says %s", piece, ids, want)
		}
	}

	// Ewa sets the week of P-1, one change after the other.
	for _, row := range rows(marked(t, page, "picked")) {
		what, factory, week, want := row[0], row[1], row[2], row[3]
		values := fado.Values{}
		if factory != "" {
			values["factory"] = factory
		}
		switch week {
		case "":
		case "blank":
			values["week"] = nil
		default:
			values["week"] = week
		}
		before, err := db.Get(ctx, "Piece", "P-1", ewa)
		if err != nil {
			t.Fatal(err)
		}
		// The preview answers what the change answers, and changes nothing.
		pv, err := db.Preview(ctx, "Piece", "P-1", values, "", ewa)
		if err != nil {
			t.Fatalf("%s: the preview is refused: %v", what, err)
		}
		previewed := "kept"
		for _, e := range pv.Errors {
			previewed = e.Code
		}
		if previewed != want {
			t.Errorf("%s: the preview answers %s, and the chapter says %s", what, previewed, want)
		}
		_, err = db.Set(ctx, "Piece", "P-1", values, ewa)
		got := "kept"
		var refusal *fado.Error
		if errors.As(err, &refusal) {
			got = refusal.Code
			if refusal.Variable != "week" {
				t.Errorf("%s: the refusal names %q, and the pointer is week", what, refusal.Variable)
			}
		} else if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		if got != want {
			t.Errorf("%s: the engine answers %s, and the chapter says %s", what, got, want)
		}
		after, err := db.Get(ctx, "Piece", "P-1", ewa)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case got != "kept" && after.Version != before.Version:
			t.Errorf("%s: refused, and the piece moved from version %d to %d", what, before.Version, after.Version)
		case got == "kept" && week != "" && week != "blank" && after.Values["week"] != week:
			t.Errorf("%s: the piece holds the week %v, and %s was set", what, after.Values["week"], week)
		}
	}

	// A create is held as a change is.
	if _, err := db.Create(ctx, "Piece", fado.Values{"number": "P-3", "factory": "F2", "week": "Week:F1-1"}, ewa, fado.WithID("P-3")); codeOf(err) != "not_in_values" {
		t.Errorf("a piece of F2 created in a week of F1: %s, and the chapter says the create is held", codeOf(err))
	}
	if _, err := db.Create(ctx, "Piece", fado.Values{"number": "P-3", "factory": "F2", "week": "Week:F2-2"}, ewa, fado.WithID("P-3")); err != nil {
		t.Errorf("a piece of F2 created in a week of F2: %v", err)
	}

	// What is refused when the class is defined.
	if _, err := db.DefineTable(ctx, []byte(`{"name": "slots", "columns": {"code": "text", "factory": "text"}, "key": ["code"]}`), setup); err != nil {
		t.Fatal(err)
	}
	pointer := func(more string) string {
		return scratch("C", `"factory": {"type": "text"}, `+
			`"weeks": {"mode": "live", "formula": "QUERY(Week, {title}, factory = THIS.factory)"}, `+
			`"pieces": {"mode": "live", "formula": "QUERY(Piece, {title})"}, `+
			`"slots_of": {"mode": "live", "formula": "QUERY(slots, {code}, factory = THIS.factory)"}, `+
			`"plain": {"type": "text"}, `+more, "")
	}
	heldBy(t, page, "choices refused", map[string][]string{
		"choices on a variable that is no ref":                    {pointer(`"w": {"type": "text", "choices": "weeks"}`)},
		"choices on a computed ref":                               {pointer(`"w": {"formula": "REF(\"Week\", \"F1-1\")", "choices": "weeks"}`)},
		"choices on a ref that names no class, or several":        {pointer(`"w": {"type": "ref", "choices": "weeks"}`), pointer(`"w": {"type": "ref", "class": ["Week", "Piece"], "choices": "weeks"}`)},
		"choices naming a variable the class has not":             {pointer(`"w": {"type": "ref", "class": "Week", "choices": "nothing"}`)},
		"choices naming a variable that is no live list":          {pointer(`"w": {"type": "ref", "class": "Week", "choices": "plain"}`)},
		"choices naming a list of the documents of another class": {pointer(`"w": {"type": "ref", "class": "Week", "choices": "pieces"}`)},
		"choices naming a list of the rows of a table":            {pointer(`"w": {"type": "ref", "class": "Week", "choices": "slots_of"}`)},
	}, func(definition string) string { return finding(db, definition) })
	if got := finding(db, pointer(`"w": {"type": "ref", "class": "Week", "choices": "weeks"}`)); got != "accepted" {
		t.Errorf("a pointer whose choices name a list of its class's documents: %s", got)
	}
}

// TestChoicesAreAskedOverTheNewValues holds the moment the choices are
// asked (ADR-0128, item 3): once the values a computed variable works
// out of the caller's are there, and for a transition before its guard,
// so that a pick outside the list is refused as such and not as a guard
// that does not hold.
func TestChoicesAreAskedOverTheNewValues(t *testing.T) {
	ctx := context.Background()
	db := notionDB(t, fado.Options{})
	defs := []string{
		`{"name": "Week", "title": "factory", "variables": {"factory": {"type": "text", "required": true}},
		  "states": {"initial": "open", "list": ["open"]},
		  "access": {"read": "INGROUP(\"planning\") OR factory <> \"F9\"", "create": "TRUE", "update": "FALSE", "delete": "FALSE"}}`,
		`{"name": "Job",
		  "variables": {
		    "colour":  {"type": "text"},
		    "factory": {"formula": "IF(colour = \"pink\", \"F2\", \"F1\")"},
		    "weeks":   {"mode": "live", "formula": "QUERY(Week, {title}, factory = THIS.factory)"},
		    "week":    {"type": "ref", "class": "Week", "choices": "weeks"}
		  },
		  "states": {"initial": "waiting", "list": ["waiting", "planned"], "final": ["planned"]},
		  "transitions": [{"name": "plan", "from": "waiting", "to": "planned", "guard": "NOT(ISBLANK(week))"}],
		  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"plan": "TRUE"}}}`,
	}
	for _, d := range defs {
		if _, err := db.DefineClass(ctx, []byte(d), setup); err != nil {
			t.Fatal(err)
		}
	}
	jan, ola := person("jan", "sales"), person("ola", "planning")
	for _, w := range []struct{ id, factory string }{{"W1", "F1"}, {"W2", "F2"}, {"W9", "F9"}} {
		if _, err := db.Create(ctx, "Week", fado.Values{"factory": w.factory}, ola, fado.WithID(w.id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Create(ctx, "Job", fado.Values{"colour": "white"}, jan, fado.WithID("J-1")); err != nil {
		t.Fatal(err)
	}
	// The colour and the week change together: the week is asked of the
	// weeks of the factory the new colour works out.
	if _, err := db.Set(ctx, "Job", "J-1", fado.Values{"colour": "pink", "week": "Week:W1"}, jan); codeOf(err) != "not_in_values" {
		t.Errorf("pink with a week of F1: %s, want not_in_values", codeOf(err))
	}
	if _, err := db.Set(ctx, "Job", "J-1", fado.Values{"colour": "pink", "week": "Week:W2"}, jan); err != nil {
		t.Errorf("pink with a week of F2: %v", err)
	}
	if _, err := db.Set(ctx, "Job", "J-1", fado.Values{"colour": "white", "week": nil}, jan); err != nil {
		t.Fatal(err)
	}
	// A transition's values are asked before its guard: a week outside
	// the list is not_in_values, not guard_false, and the job stays.
	if _, err := db.Transition(ctx, "Job", "J-1", "plan", fado.Values{"week": "Week:W2"}, jan); codeOf(err) != "not_in_values" {
		t.Errorf("plan with a week of F2 for a white job: %s, want not_in_values", codeOf(err))
	}
	if doc, err := db.Get(ctx, "Job", "J-1", jan); err != nil || doc.State != "waiting" {
		t.Errorf("after the refused plan the job is %v, %v; want waiting", doc, err)
	}
	if _, err := db.Transition(ctx, "Job", "J-1", "plan", fado.Values{"week": "Week:W1"}, jan); err != nil {
		t.Errorf("plan with a week of F1 for a white job: %v", err)
	}
	// A week the caller may not read is not there for them, as for any
	// pointer (ADR-0076, item 11): the read is asked first.
	if _, err := db.Create(ctx, "Job", fado.Values{"colour": "white", "week": "Week:W9"}, jan); codeOf(err) != "unknown_document" {
		t.Errorf("a week Jan may not read: %s, want unknown_document", codeOf(err))
	}
	// A week Ola may read and no list of hers holds: outside the choices.
	if _, err := db.Create(ctx, "Job", fado.Values{"colour": "white", "week": "Week:W9"}, ola); codeOf(err) != "not_in_values" {
		t.Errorf("a week of F9 for a white job: %s, want not_in_values", codeOf(err))
	}
}
