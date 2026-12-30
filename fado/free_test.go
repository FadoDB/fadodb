package fado_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// The chapter on free classes is a reference: who may make one, what it
// may hold, that its questions are answered for their reader, and who
// changes and removes it. TestFreeClasses takes the app, the classes and
// the table out of the chapter, plays its story, and holds every table
// of the chapter to what the engine answers.
func TestFreeClasses(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "free-classes.md"))
	if err != nil {
		t.Fatal(err)
	}
	// Windows checks the chapter out with \r\n; the blocks are found by \n.
	page = bytes.ReplaceAll(page, []byte("\r\n"), []byte("\n"))
	ctx := context.Background()
	shown := map[string]string{}
	for _, m := range regexp.MustCompile("(?s)```json\n(.*?)\n```").FindAllSubmatch(page, -1) {
		if kind := kindOf(m[1]); kind == "class" || kind == "table" {
			shown[className(string(m[1]))] = string(m[1])
		}
	}
	for _, name := range []string{"Posting", "Pay", "ServicesByMonth", "Peek", "Rates"} {
		if shown[name] == "" {
			t.Fatalf("the chapter shows %s", name)
		}
	}
	apps := shownApps(page)
	if len(apps) != 1 {
		t.Fatalf("the chapter shows the app, and %d were found", len(apps))
	}

	dan := fado.As(fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}})
	ann, carl := person("ann", "controlling"), person("carl", "controlling")
	bob, ewa := person("bob", "purchasing"), person("ewa", "accounting")
	agent := fado.As(fado.Principal{ID: "ann~agent", Kind: fado.ActorAgent, For: "ann", Groups: []string{"controlling"}})
	people := map[string]fado.Option{"Ann": ann, "Bob": bob, "Carl": carl, "Dan": dan, "Ewa": ewa,
		"an agent that works for Ann": agent, "the same agent": agent}

	// open is a database with the app, the designers' two classes, the
	// table, the ledger and the people who are paid, as the chapter
	// says them.
	open := func() *fado.DB {
		db := notionDB(t, fado.Options{HostAnswersFor: true})
		if _, err := db.DefineApp(ctx, []byte(apps[0]), dan); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"Posting", "Pay"} {
			if _, err := db.DefineClass(ctx, []byte(shown[name]), dan); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.DefineTable(ctx, []byte(shown["Rates"]), dan); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ImportRows(ctx, "Rates", []fado.Values{{"code": "EUR", "rate": 4.3}}, ewa); err != nil {
			t.Fatal(err)
		}
		for id, v := range map[string]fado.Values{
			"L-1": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-11", "amount": "100.00 PLN"},
			"L-2": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-12", "amount": "250.00 PLN"},
			"L-3": {"entity": "acme", "account": "403", "side": "debit", "period": "2026-12", "amount": "50.00 PLN"},
		} {
			if _, err := db.Create(ctx, "Posting", v, ewa, fado.WithID(id)); err != nil {
				t.Fatal(err)
			}
		}
		for id, v := range map[string]fado.Values{
			"P-1": {"who": "Piotr", "dept": "A", "salary": 5000.0, "bonus": 100.0},
			"P-2": {"who": "Marta", "dept": "A", "salary": 12000.0, "bonus": 200.0},
			"P-3": {"who": "Adam", "dept": "B", "salary": 20000.0, "bonus": 400.0},
		} {
			if _, err := db.Create(ctx, "Pay", v, ewa, fado.WithID(id)); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Transition(ctx, "Pay", "P-3", "close", nil, ewa); err != nil {
			t.Fatal(err)
		}
		return db
	}
	// said is what a refusal says, or a value a read answered, in the
	// chapter's words.
	said := func(v *fado.LiveValue, err error) string {
		switch {
		case err != nil:
			code, _, _ := strings.Cut(answer(err), " at ")
			code, _, _ = strings.Cut(code, ",")
			return code
		case v.List:
			var out []string
			for _, r := range v.Rows {
				var cells []string
				for _, c := range v.Columns {
					if val, ok := r.Values[c.Name]; ok {
						cells = append(cells, fmt.Sprint(val))
					}
				}
				out = append(out, strings.Join(cells, " "))
			}
			return strings.Join(out, ", ")
		case v.Value == nil:
			return "blank"
		}
		return fmt.Sprint(v.Value)
	}
	services := shown["ServicesByMonth"]
	const mine = `"read":   "owner = USER() OR owner = ACTINGFOR()"`
	if !strings.Contains(services, mine) {
		t.Fatal("the page of the chapter is its owner's to read")
	}
	forAll := strings.Replace(services, mine, `"read":   "INGROUP(\"everyone\")"`, 1)
	renamed := func(def, name string) string {
		return strings.Replace(def, `"name": "ServicesByMonth"`, `"name": "`+name+`"`, 1)
	}
	define := func(db *fado.DB, def string, as fado.Option) error {
		_, err := db.DefineClass(ctx, []byte(def), as)
		return err
	}
	total := func(db *fado.DB, as fado.Option) string {
		return said(db.Live(ctx, "ServicesByMonth", "acme", "total", as))
	}

	// The story.
	db := open()
	steps := map[string]func(as fado.Option) string{
		"defines ServicesByMonth": func(as fado.Option) string { return answer(define(db, services, as)) },
		"makes its document for acme": func(as fado.Option) string {
			_, err := db.Create(ctx, "ServicesByMonth", fado.Values{"entity": "acme"}, as, fado.WithID("acme"))
			return answer(err)
		},
		"reads total": func(as fado.Option) string { return total(db, as) },
		"defines the next version, which everybody may read": func(as fado.Option) string { return answer(define(db, forAll, as)) },
		"defines a free class in Finance":                    func(as fado.Option) string { return answer(define(db, renamed(services, "BobsPage"), as)) },
		"defines the next version of Ann's class":            func(as fado.Option) string { return answer(define(db, services, as)) },
		"defines a class that is not free": func(as fado.Option) string {
			return answer(define(db, strings.Replace(renamed(services, "AnnsOther"), `"free": true,`, "", 1), as))
		},
		"defines a free class under the name Posting": func(as fado.Option) string { return answer(define(db, renamed(services, "Posting"), as)) },
		"defines the next version of Ann's class without free": func(as fado.Option) string {
			return answer(define(db, strings.Replace(forAll, `"free": true,`, "", 1), as))
		},
		"defines the next version of that class": func(as fado.Option) string { return answer(define(db, services, as)) },
	}
	story := rows(marked(t, page, "the story"))
	if len(story) != 13 {
		t.Errorf("the story has %d steps, and the test knows 13", len(story))
	}
	for _, row := range story {
		step, who, does, want := row[0], row[1], row[2], row[3]
		do, known := steps[does]
		as, named := people[who]
		if !known || !named {
			t.Errorf("step %s: the test does not know %q doing %q", step, who, does)
			continue
		}
		if got := do(as); got != want {
			t.Errorf("step %s, %s %s: the engine answers %s, and the chapter says %s", step, who, does, got, want)
		}
	}
	// Step 1 made Ann the maker, and step 12 made the class a designer's.
	if def, err := db.Definition(ctx, fado.DefinitionClass, "ServicesByMonth", 1); err != nil || def.Maker != "ann" {
		t.Errorf("the maker of the first version: %+v, %v", def, err)
	}
	if def, err := db.Definition(ctx, fado.DefinitionClass, "ServicesByMonth", 0); err != nil || def.Maker != "" {
		t.Errorf("the class a designer took says a maker: %+v, %v", def, err)
	}

	// What a free class may not hold. Each row is a class the test
	// writes, refused where the chapter says.
	const head = `"name": "Page", "app": "Finance", "free": true,`
	pageOf := func(head, variables, guard, update, more string) string {
		return `{` + head + `
 "variables": {"owner": {"type": "text"}, "code": {"type": "text"}, "limit": {"type": "number"}` + variables + `},
 "states": {"initial": "kept", "list": ["kept", "checked"]},
 "transitions": [{"name": "check", "from": "kept", "to": "checked"` + guard + `}],
 "access": {"read": "owner = USER()", "create": "TRUE", "update": "` + update + `", "delete": "FALSE"` + more + `}`
	}
	const looks = `LOOKUP(Rates, COUNT(code), code = THIS.code) > 0`
	quoted := strings.ReplaceAll(looks, `"`, `\"`)
	variable := func(v string) string { return pageOf(head, ", "+v, "", "TRUE", "}") }
	written := map[string]string{
		"no app":         pageOf(`"name": "Page", "free": true,`, "", "", "TRUE", "}"),
		"the app System": pageOf(`"name": "Page", "app": "System", "free": true,`, "", "", "TRUE", "}"),
		"rules":          pageOf(head, "", "", "TRUE", `}, "rules": [{"on": "transition", "name": "check", "do": [{"action": "set", "values": {"limit": "0"}}]}]`),
		"design_of":      pageOf(head+` "design_of": "code",`, "", "", "TRUE", "}"),
		"a computed variable that looks in a table":            variable(`"kept_rate": {"formula": "LOOKUP(Rates, rate, code = \"EUR\")"}`),
		"a triggered variable that looks at a class":           variable(`"kept_total": {"type": "number", "formula": "LOOKUP(Pay, COUNT(id), dept = THIS.code)", "mode": "triggered", "on": ["refresh"]}`),
		"a list that is kept":                                  variable(`"kept_lines": {"type": "rows", "schema": {"who": "text"}, "formula": "QUERY(Pay, {who}, dept = THIS.code, {who})", "mode": "triggered", "on": ["refresh"]}`),
		"a default that looks in a table":                      variable(`"first_rate": {"type": "number", "default": "LOOKUP(Rates, rate, code = \"EUR\")"}`),
		"the trigger table:Rates":                              variable(`"kept_rate": {"type": "number", "formula": "LOOKUP(Rates, rate, code = \"EUR\")", "mode": "triggered", "on": ["refresh", "table:Rates"]}`),
		"a pointer that says nothing of deleting":              variable(`"about": {"type": "ref", "class": "Pay"}`),
		"a pointer that says block":                            variable(`"about": {"type": "ref", "class": "Pay", "on_delete": "block"}`),
		"a pointer in the lines that says nothing of deleting": variable(`"notes": {"type": "rows", "schema": {"what": "text", "of": {"type": "ref"}}}`),
		"a guard that looks at other documents": pageOf(head, `, "pay": {"type": "ref", "class": "Pay", "on_delete": "empty"}`,
			`, "guard": "LOOKUP(Pay, COUNT(id), dept = THIS.code) > 0"`, "TRUE", "}"),
		"an update line that looks in a table":           pageOf(head, "", "", quoted, "}"),
		"the line of a transition that looks in a table": pageOf(head, "", "", "TRUE", `, "transition": {"check": "`+quoted+`"}}`),
		"a right to write that looks in a table":         pageOf(head, "", "", "TRUE", `}, "rights": {"kept": {"limit": {"write": "`+quoted+`"}}}`),
	}
	refusedRows := rows(marked(t, page, "what a free class may not hold"))
	if len(refusedRows) != len(written) {
		t.Errorf("the chapter lists %d things a free class may not hold, and the test writes %d", len(refusedRows), len(written))
	}
	db = open()
	for _, row := range refusedRows {
		def, ok := written[row[0]]
		if !ok {
			t.Errorf("the test does not know how to write %q in a free class", row[0])
			continue
		}
		// A designer who defines a free class is held to the same; Ann is
		// refused the engine's own app by its line before that.
		as := ann
		if row[0] == "the app System" {
			as = dan
		}
		var diags fado.Diagnostics
		err := define(db, def, as)
		found := false
		if asDiagnostics(err, &diags) {
			for _, d := range diags {
				if d.Code == row[1] && d.Path == row[2] {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("%s in a free class: the engine answers %v, and the chapter says %s at %s", row[0], err, row[1], row[2])
		}
		// The same class without the word is a designer's, and is not
		// refused there for that.
		if row[2] != "/app" {
			err := define(db, strings.Replace(def, ` "free": true,`, "", 1), dan)
			if asDiagnostics(err, &diags) {
				for _, d := range diags {
					if d.Code == row[1] && d.Path == row[2] {
						t.Errorf("%s in a designer's class is refused too: %v", row[0], d)
					}
				}
			}
			db.RemoveClass(ctx, "Page", dan)
		}
	}

	// A question is answered for its reader.
	db = open()
	peek, err := db.DefineClass(ctx, []byte(shown["Peek"]), ann)
	if err != nil {
		t.Fatalf("Ann defines the page that looks: %v", err)
	}
	// The chapter says how many of its questions the engine notes.
	wide := 0
	for _, n := range peek.Notes {
		if n.Code == "reads_all" {
			wide++
		}
	}
	if said := regexp.MustCompile(`notes (\w+) of its questions`).FindSubmatch(page); said == nil || string(said[1]) != map[int]string{11: "eleven"}[wide] {
		t.Errorf("the engine notes %d questions of the page with reads_all, and the chapter says %s", wide, said)
	}
	if _, err := db.Create(ctx, "Peek", fado.Values{"name": "a look"}, ann, fado.WithID("look")); err != nil {
		t.Fatal(err)
	}
	asked := rows(marked(t, page, "the readers"))
	var cls struct {
		Variables map[string]struct {
			Mode string `json:"mode"`
		} `json:"variables"`
	}
	json.Unmarshal([]byte(shown["Peek"]), &cls)
	questions := 0
	for _, v := range cls.Variables {
		if v.Mode == "live" {
			questions++
		}
	}
	if len(asked) != questions {
		t.Errorf("the chapter answers %d questions, and the page asks %d", len(asked), questions)
	}
	for _, row := range asked {
		for i, as := range []fado.Option{ann, bob, ewa} {
			who := []string{"Ann", "Bob", "Ewa"}[i]
			if got := said(db.Live(ctx, "Peek", "look", row[0], as)); got != row[i+1] {
				t.Errorf("%s asks %s: the engine answers %s, and the chapter says %s", who, row[0], got, row[i+1])
			}
		}
	}
	// Where a figure comes from names the parts its reader may read.
	parts := func(variable string, as fado.Option) int {
		l, err := db.Lineage(ctx, "Peek", "look", variable, fado.LineageAsk{}, as)
		if err != nil {
			t.Fatalf("lineage of %s: %v", variable, err)
		}
		n := 0
		for _, look := range l.Lookups {
			n += len(look.Parts)
		}
		return n
	}
	if a, e := parts("salaries", ann), parts("salaries", ewa); a != 0 || e != 3 {
		t.Errorf("the parts of the salaries: %d for Ann and %d for Ewa; the chapter says those the reader may read", a, e)
	}
	if a, e := parts("bonuses", ann), parts("bonuses", ewa); a != 2 || e != 3 {
		t.Errorf("the parts of the bonuses: %d for Ann and %d for Ewa; the chapter says those the reader may read", a, e)
	}

	// Who changes and removes it.
	db = open()
	if err := define(db, services, ann); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, "ServicesByMonth", fado.Values{"entity": "acme"}, ann, fado.WithID("acme")); err != nil {
		t.Fatal(err)
	}
	if err := define(db, forAll, ann); err != nil {
		t.Fatal(err)
	}
	const polish = `{"class": "ServicesByMonth", "language": "pl", "label": "Usługi obce według miesięcy"}`
	migrate := func(class string) func(fado.Option) string {
		return func(as fado.Option) string { _, err := db.Migrate(ctx, class, as); return answer(err) }
	}
	remove := func(class string) func(fado.Option) string {
		return func(as fado.Option) string { _, err := db.RemoveClass(ctx, class, as); return answer(err) }
	}
	changes := map[string]func(fado.Option) string{
		"brings its documents to the current version, with migrate": migrate("ServicesByMonth"),
		"brings its documents to the current version":               migrate("ServicesByMonth"),
		"brings the documents of Posting to the current version":    migrate("Posting"),
		"defines its words in Polish": func(as fado.Option) string {
			_, err := db.DefineWords(ctx, []byte(polish), as)
			return answer(err)
		},
		"removes it":      remove("ServicesByMonth"),
		"removes Posting": remove("Posting"),
	}
	who := rows(marked(t, page, "who changes it"))
	if len(who) != 8 {
		t.Errorf("the chapter has %d rows of who changes a free class, and the test knows 8", len(who))
	}
	for _, row := range who {
		do, known := changes[row[1]]
		as, named := people[row[0]]
		if !known || !named {
			t.Errorf("the test does not know %q doing %q", row[0], row[1])
			continue
		}
		if got := do(as); got != row[2] {
			t.Errorf("%s %s: the engine answers %s, and the chapter says %s", row[0], row[1], got, row[2])
		}
	}
	// A class made again under the name is its new maker's.
	if err := define(db, services, carl); err != nil {
		t.Fatalf("Carl makes a class under the name Ann's had: %v", err)
	}
	if def, err := db.Definition(ctx, fado.DefinitionClass, "ServicesByMonth", 0); err != nil || def.Maker != "carl" {
		t.Errorf("who made the class that came after: %+v, %v", def, err)
	}
	// A designer who takes the line away stops the makers.
	if _, err := db.DefineApp(ctx, []byte(`{"name": "Finance", "label": "Finance"}`), dan); err != nil {
		t.Fatal(err)
	}
	if got := answer(define(db, forAll, carl)); got != "forbidden at /classes/define" {
		t.Errorf("Carl changes his class in an app that lets nobody: %s", got)
	}

	// What is refused: each row of the table was met above.
	if n := len(rows(marked(t, page, "what is refused"))); n != 5 {
		t.Errorf("the chapter lists %d refusals, and the test met 5", n)
	}
}

// asDiagnostics reports whether an error is the findings of a
// definition, and gives them.
func asDiagnostics(err error, diags *fado.Diagnostics) bool {
	d, ok := err.(fado.Diagnostics)
	if ok {
		*diags = d
	}
	return ok
}
