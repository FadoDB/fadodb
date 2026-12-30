package fado_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// TestSystemTables plays the chapter on the system tables (ADR-0092):
// the four tables and their columns against the definitions the engine
// answers, the story of Acme step by step, and what is refused.
func TestSystemTables(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "system-tables.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	db, err := fado.Open(filepath.Join(t.TempDir(), "acme.fado"), fado.Options{Users: true, Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// The tables, read back as the engine defined them.
	type definition struct {
		App     string                       `json:"app"`
		Label   string                       `json:"label"`
		Key     []string                     `json:"key"`
		Columns map[string]map[string]string `json:"columns"`
		Access  map[string]string            `json:"access"`
	}
	defs := map[string]definition{}
	tables := rows(marked(t, page, "the tables"))
	if len(tables) != 4 {
		t.Fatalf("the chapter shows %d tables", len(tables))
	}
	for _, row := range tables {
		stored, err := db.Definition(ctx, fado.DefinitionTable, row[0], 0)
		if err != nil {
			t.Fatalf("%s: %v", row[0], err)
		}
		var d definition
		if err := json.Unmarshal(stored.Definition, &d); err != nil {
			t.Fatal(err)
		}
		if d.App != "System" || d.Label != row[1] || strings.Join(d.Key, ",") != row[3] || d.Access["read"] != "TRUE" {
			t.Errorf("%s is defined %+v; the chapter says %v", row[0], d, row)
		}
		if tbl, ok := db.Table(row[0]); !ok || tbl.Defined.By != "fadodb" {
			t.Errorf("%s was defined by %+v", row[0], tbl)
		}
		if got, _ := db.Exec(ctx, fado.Principal{ID: "ann"}, "get_table", []byte(`{"name": "`+row[0]+`"}`)); !strings.Contains(string(got), `"defined":{"by":"fadodb"`) {
			t.Errorf("get_table of %s: %s", row[0], got)
		}
		defs[row[0]] = d
	}
	listed, _ := db.Exec(ctx, fado.Principal{ID: "ann"}, "list_tables", []byte(`{"app": "System"}`))
	if !strings.Contains(string(listed), `"tables":["SystemApps","SystemClasses","SystemUsers","SystemGroups","SystemDocuments"]`) {
		t.Errorf("the tables of System: %s", listed)
	}
	shown := map[string]int{}
	for _, row := range rows(marked(t, page, "the columns")) {
		shown[row[0]]++
		if got := defs[row[0]].Columns[row[1]]["type"]; got != row[2] {
			t.Errorf("%s.%s is %q; the chapter says %q", row[0], row[1], got, row[2])
		}
	}
	for name, d := range defs {
		if shown[name] != len(d.Columns) {
			t.Errorf("%s has %d columns; the chapter shows %d", name, len(d.Columns), shown[name])
		}
	}

	// The story.
	if _, err := db.DefineClass(ctx, []byte(marked(t, page, "the expense")), setup); err != nil {
		t.Fatalf("the expense: %v", err)
	}
	if _, err := db.DefineClass(ctx, []byte(marked(t, page, "the start page")), setup); err != nil {
		t.Fatalf("the start page: %v", err)
	}
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}})
	ann := fado.As(fado.Principal{ID: "ann", Kind: fado.ActorPerson, Groups: []string{"clerks"}})
	dan := fado.As(fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}})
	steps := rows(marked(t, page, "what happens"))
	if len(steps) != 5 {
		t.Fatalf("the chapter tells %d steps", len(steps))
	}
	cell := func(table, column string) []string {
		got, err := db.TableRows(ctx, table, ann)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range got {
			out = append(out, fmt.Sprint(r[column]))
		}
		return out
	}
	live := func(id, variable string) any {
		v, err := db.Live(ctx, "Expense", id, variable, ann)
		if err != nil {
			t.Fatalf("%s of the expense: %v", variable, err)
		}
		return v.Value
	}
	// 1. Olga makes Ann and Marek.
	for _, u := range []fado.User{{ID: "ann", Kind: fado.ActorPerson, Name: "Ann", Groups: []string{"clerks"}}, {ID: "marek", Kind: fado.ActorPerson, Name: "Marek Nowak", Groups: []string{"approvers"}}} {
		if _, err := db.CreateUser(ctx, u, fado.As(fado.Principal{System: []string{fado.GroupAdministrators}})); err != nil {
			t.Fatal(err)
		}
	}
	if got := strings.Join(cell("SystemUsers", "id"), ","); got != "ann,marek" || strings.Join(cell("SystemGroups", "members"), ",") != "1,1" || strings.Join(cell("SystemGroups", "name"), ",") != "approvers,clerks" {
		t.Errorf("step 1: the users %s, the groups %v %v", got, cell("SystemGroups", "name"), cell("SystemGroups", "members"))
	}
	// 2. Ann files an expense.
	doc, err := db.Create(ctx, "Expense", fado.Values{"amount": "120.00 PLN", "approver": "marek"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	if name, n := live(doc.ID, "approver_name"), live(doc.ID, "approvers"); name != "Marek Nowak" || fmt.Sprint(n) != "1" || !strings.Contains(steps[1][3], "Marek Nowak") {
		t.Errorf("step 2: %v, %v", name, n)
	}
	// 3. Olga changes Marek's name.
	name := "Marek Nowak-Lis"
	if _, err := db.SetUser(ctx, "marek", fado.UserEdit{Name: &name}, olga); err != nil {
		t.Fatal(err)
	}
	if got := live(doc.ID, "approver_name"); got != name || !strings.Contains(steps[2][3], name) {
		t.Errorf("step 3: %v", got)
	}
	// 4. Ann is an approver as well.
	both := []string{"clerks", "approvers"}
	if _, err := db.SetUser(ctx, "ann", fado.UserEdit{Groups: &both}, olga); err != nil {
		t.Fatal(err)
	}
	if got := live(doc.ID, "approvers"); fmt.Sprint(got) != "2" || !strings.Contains(steps[3][3], "2") {
		t.Errorf("step 4: %v", got)
	}
	// 5. Dan defines two apps, and the start page lists them.
	for _, app := range []string{`{"name": "Helpdesk", "label": "Help desk", "icon": "support"}`, `{"name": "Expenses", "label": "Expenses", "icon": "receipt"}`} {
		if _, err := db.DefineApp(ctx, []byte(app), dan); err != nil {
			t.Fatal(err)
		}
	}
	start, err := db.Create(ctx, "Start", nil, ann)
	if err != nil {
		t.Fatal(err)
	}
	apps, err := db.Live(ctx, "Start", start.ID, "apps", ann)
	if err != nil {
		t.Fatal(err)
	}
	var labels []string
	for _, r := range apps.Rows {
		labels = append(labels, fmt.Sprint(r.Values["name"], "/", r.Values["label"], "/", r.Values["icon"]))
	}
	if got := strings.Join(labels, ","); got != "Expenses/Expenses/receipt,Helpdesk/Help desk/support" || !strings.Contains(steps[4][3], "Expenses and Helpdesk") {
		t.Errorf("step 5: the start page lists %s", got)
	}

	// What is refused.
	refused := map[string]string{}
	for _, row := range rows(marked(t, page, "what is refused")) {
		code, _, _ := strings.Cut(row[1], ",")
		refused[row[0]] = strings.TrimSpace(code)
	}
	root := fado.As(fado.Principal{ID: "root", System: []string{fado.GroupContentAdministrators}})
	codeOfErr := func(err error) string {
		var refusal *fado.Error
		if errors.As(err, &refusal) {
			return refusal.Code
		}
		return codeOf(err)
	}
	_, importErr := db.ImportRows(ctx, "SystemUsers", []fado.Values{{"id": "eve"}}, root, fado.Reason("a test"))
	removeErr := db.RemoveTable(ctx, "SystemGroups", dan)
	tried := map[string]string{
		"import_rows or delete_rows on a system table, a content administrator's too": codeOfErr(importErr),
		"remove_table of a system table":                                              codeOfErr(removeErr),
		"a rule whose table.insert, table.update or table.delete names a system table": codeOf(func() error {
			_, err := db.DefineClass(ctx, []byte(`{"name": "Note", "variables": {"who": {"type": "text"}}, "states": {"initial": "a", "list": ["a", "b"]},
			  "transitions": [{"name": "go", "from": "a", "to": "b"}],
			  "rules": [{"on": "transition", "name": "go", "do": [{"action": "table.insert", "table": "SystemUsers", "row": {"id": "who"}}]}]}`), setup)
			return err
		}()),
		"a triggered variable that lists table:SystemUsers, or any system table": codeOf(func() error {
			_, err := db.DefineClass(ctx, []byte(`{"name": "Note", "variables": {"who": {"type": "text"},
			  "who_name": {"mode": "triggered", "formula": "LOOKUP(SystemUsers, name, id = THIS.who)", "on": ["table:SystemUsers"]}}}`), setup)
			return err
		}()),
		"a table or a class named SystemApps, SystemClasses, SystemUsers, SystemGroups or SystemDocuments": tableFinding(db, `{"name": "SystemDocuments", "columns": {"n": "text"}, "key": ["n"]}`),
		"SystemDocuments in a variable that is kept, a guard, a rule or an access rule": allOf(t, []string{
			`"variables": {"n": {"type": "number", "formula": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\")"}}, "states": {"initial": "a", "list": ["a"]}`,
			`"variables": {"n": {"type": "number", "mode": "triggered", "on": ["refresh"], "formula": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\")"}}, "states": {"initial": "a", "list": ["a"]}`,
			`"variables": {}, "states": {"initial": "a", "list": ["a", "b"]}, "transitions": [{"name": "go", "from": "a", "to": "b", "guard": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\") > 0"}]`,
			`"variables": {"n": {"type": "number"}}, "states": {"initial": "a", "list": ["a", "b"]}, "rules": [{"on": "enter", "state": "a", "if": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\") > 0", "do": [{"action": "set", "set": {"n": "1"}}]}]`,
			`"variables": {}, "states": {"initial": "a", "list": ["a"]}, "access": {"read": "LOOKUP(SystemDocuments, COUNT(id), state = \"a\") > 0", "create": "TRUE"}`,
		}, func(rest string) string {
			_, err := db.DefineClass(ctx, []byte(`{"name": "Note", `+rest+`}`), setup)
			return codeOf(err)
		}),
		"table_rows, import_rows, delete_rows or remove_table on SystemDocuments": allOf(t, []string{"table_rows", "import_rows", "delete_rows", "remove_table"}, func(command string) string {
			var err error
			switch command {
			case "table_rows":
				_, err = db.TableRows(ctx, "SystemDocuments", ann)
			case "import_rows":
				_, err = db.ImportRows(ctx, "SystemDocuments", []fado.Values{{"id": "1"}}, root, fado.Reason("a test"))
			case "delete_rows":
				_, err = db.DeleteRows(ctx, "SystemDocuments", []fado.Values{{"id": "1", "class": "Expense"}}, root, fado.Reason("a test"))
			case "remove_table":
				err = db.RemoveTable(ctx, "SystemDocuments", dan)
			}
			return codeOfErr(err)
		}),
	}
	if len(refused) != len(tried) {
		t.Errorf("the chapter refuses %d things; the test tries %d", len(refused), len(tried))
	}
	for what, code := range tried {
		if refused[what] != code {
			t.Errorf("%s: the engine answers %s, the chapter says %q", what, code, refused[what])
		}
	}
}

// allOf tries each and answers the one code all of them are refused with.
func allOf(t *testing.T, each []string, try func(string) string) string {
	t.Helper()
	first := try(each[0])
	for _, one := range each[1:] {
		if got := try(one); got != first {
			t.Errorf("%s: %s, and %s: %s", each[0], first, one, got)
		}
	}
	return first
}

// TestSystemDocuments plays the section on the documents of every class
// (ADR-0135): its columns against what the engine answers, and the desk
// of Acme step by step.
func TestSystemDocuments(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "system-tables.md"))
	if err != nil {
		t.Fatal(err)
	}
	page = bytes.ReplaceAll(page, []byte("\r\n"), []byte("\n"))
	ctx := context.Background()
	now := time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC)
	db, err := fado.Open(filepath.Join(t.TempDir(), "acme.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}, Now: func() time.Time { now = now.Add(time.Minute); return now }})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	stored, err := db.Definition(ctx, fado.DefinitionTable, "SystemDocuments", 0)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		App     string `json:"app"`
		Columns map[string]struct {
			Type string `json:"type"`
		} `json:"columns"`
	}
	if err := json.Unmarshal(stored.Definition, &d); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.Exec(ctx, fado.Principal{ID: "ann"}, "get_table", []byte(`{"name": "SystemDocuments"}`)); !strings.Contains(string(got), `"predefined":true,"defined":{"by":"fadodb","kind":"service"}`) {
		t.Errorf("get_table of SystemDocuments: %s", got)
	}
	columns := rows(marked(t, page, "the columns of SystemDocuments"))
	if d.App != "System" || len(columns) != len(d.Columns) {
		t.Errorf("the chapter shows %d columns, and the engine answers %+v", len(columns), d)
	}
	for _, row := range columns {
		if d.Columns[row[0]].Type != row[1] {
			t.Errorf("%s is %q; the chapter says %q", row[0], d.Columns[row[0]].Type, row[1])
		}
	}

	for _, name := range []string{"the expense", "the leave", "the desk"} {
		if _, err := db.DefineClass(ctx, []byte(marked(t, page, name)), setup); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	ann := fado.As(fado.Principal{ID: "ann", Kind: fado.ActorPerson, Groups: []string{"clerks"}})
	marek := fado.As(fado.Principal{ID: "marek", Kind: fado.ActorPerson, Groups: []string{"approvers"}})
	piotr := fado.As(fado.Principal{ID: "piotr", Kind: fado.ActorPerson})
	dan := fado.As(fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}})
	desk, err := db.Create(ctx, "Desk", nil, dan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, "Expense", fado.Values{"amount": "120.00 PLN", "approver": "marek"}, ann); err != nil {
		t.Fatal(err)
	}
	shows := func(who fado.Option) (started, open string) {
		t.Helper()
		v, err := db.Live(ctx, "Desk", desk.ID, "started", who)
		if err != nil {
			t.Fatal(err)
		}
		var mine, counts []string
		for _, r := range v.Rows {
			if r.ID == "" {
				t.Errorf("a row of started says no id: %+v", r)
			}
			mine = append(mine, r.Class)
		}
		if v, err = db.Live(ctx, "Desk", desk.ID, "open", who); err != nil {
			t.Fatal(err)
		}
		for _, r := range v.Rows {
			counts = append(counts, fmt.Sprint(r.Values["count_id"], " ", r.Values["class"]))
		}
		return strings.Join(mine, ", "), strings.Join(counts, ", ")
	}
	steps := rows(marked(t, page, "what the desk shows"))
	if len(steps) != 4 {
		t.Fatalf("the chapter tells %d steps", len(steps))
	}
	says := func(step int, text string) {
		t.Helper()
		if !strings.Contains(steps[step-1][3], text) {
			t.Errorf("step %d: the engine shows %q; the chapter says %q", step, text, steps[step-1][3])
		}
	}
	// 1. Ann asks for a leave.
	leave, err := db.Create(ctx, "Leave", fado.Values{"days": "3 to 7 August"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	if started, _ := shows(ann); started != "Leave, Expense" {
		t.Errorf("step 1: Ann started %s", started)
	}
	says(1, "her leave, then her expense")
	// 2. Marek opens the desk.
	started, open := shows(marek)
	if started != "" {
		t.Errorf("step 2: Marek started %s", started)
	}
	says(2, "started: nothing; open: "+open)
	// 3. Piotr reads no leave of somebody else's.
	_, open = shows(piotr)
	says(3, "open: "+open+".")
	// Ann's question.
	var f fado.Filter
	if err := json.Unmarshal(jsoncAt(t, page, "the question"), &f); err != nil {
		t.Fatal(err)
	}
	docs, err := db.Query(ctx, f, ann)
	if err != nil || len(docs) != 2 || docs[0].Class != "Leave" || docs[0].Title != "3 to 7 August" || docs[1].Class != "Expense" || docs[0].Values["finished"] != false || docs[0].Values["app"] != nil || len(docs[0].Values) != 2 {
		t.Errorf("Ann's question is answered %+v, %v", docs, err)
	}
	if n, err := db.Count(ctx, f, ann); err != nil || n != 2 {
		t.Errorf("Ann counts %d, %v", n, err)
	}
	// 4. Marek grants the leave.
	if _, err := db.Transition(ctx, "Leave", leave.ID, "grant", nil, marek); err != nil {
		t.Fatal(err)
	}
	_, open = shows(marek)
	says(4, open)
	if strings.Contains(open, "Leave") {
		t.Errorf("step 4: a granted leave is not finished: %s", open)
	}
}
