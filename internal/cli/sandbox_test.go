package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/MojoHand70/fadodb/fado"
)

// acmeForASandbox makes Acme's database of the chapter on a sandbox:
// Expenses and Travel requests, Travel requests defined first, so that
// the sandbox brings Expenses before it; three groups with people in
// them; a row of a table, a travel request Ann approved and the expense
// it made, the expense made by the worker before the test goes on. It
// answers the path.
func acmeForASandbox(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	db, err := fado.Open(path, fado.Options{Users: true, TimeZone: "Europe/Warsaw", Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	admin := fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}
	ann := fado.Principal{ID: "ann", Kind: fado.ActorPerson, Groups: []string{"finance", "travel_approvers"}}
	bob := fado.Principal{ID: "bob", Kind: fado.ActorPerson, Groups: []string{"travellers"}}
	for _, step := range []struct {
		who     fado.Principal
		command string
		object  string
	}{
		{admin, "create_group", `{"name": "finance", "label": "Finance", "description": "Pays expenses back."}`},
		{admin, "create_group", `{"name": "travellers", "label": "Travellers"}`},
		{admin, "create_group", `{"name": "travel_approvers", "label": "Travel approvers"}`},
		{admin, "create_user", `{"id": "ann", "kind": "person", "groups": ["finance", "travel_approvers"]}`},
		{admin, "create_user", `{"id": "bob", "kind": "person", "groups": ["travellers"]}`},
		{admin, "define_app", `{"name": "Travel_requests", "label": "Travel requests"}`},
		{admin, "define_app", `{"name": "Expenses"}`},
		{admin, "define_class", `{"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}},
 "states": {"initial": "filed", "list": ["filed", "paid"], "final": ["paid"]}, "transitions": [{"name": "pay", "from": "filed", "to": "paid"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"pay": "INGROUP(\"finance\")"}}}`},
		{admin, "define_table", `{"name": "Destination", "app": "Travel_requests", "columns": {"code": "text", "per_diem": "money(2)"}, "key": ["code"],
 "access": {"read": "TRUE", "write": "INGROUP(\"travel_approvers\")"}}`},
		{admin, "define_class", `{"name": "TravelRequest", "app": "Travel_requests",
 "variables": {"destination": {"type": "text"}, "days": {"type": "int"}, "allowance": {"formula": "LOOKUP(Destination, per_diem, code = THIS.destination) * days"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]}, "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"travellers\")", "update": "INGROUP(\"travel_approvers\")", "delete": "FALSE",
            "transition": {"approve": "INGROUP(\"travel_approvers\")"}}}`},
		{ann, "import_rows", `{"table": "Destination", "rows": [{"code": "WAW", "per_diem": "45.00 EUR"}]}`},
		{bob, "create", `{"class": "TravelRequest", "id": "TR-1", "values": {"destination": "WAW", "days": 3}}`},
		{ann, "transition", `{"class": "TravelRequest", "id": "TR-1", "transition": "approve"}`},
	} {
		if _, err := db.Exec(ctx, step.who, step.command, defined(step.command, step.object)); err != nil {
			t.Fatalf("%s %s: %v", step.command, step.object, err)
		}
	}
	// The approval's rule makes the expense through the queue: it is run
	// now, so that no worker is still at it when the database closes.
	if _, err := db.Drain(ctx, fado.As(admin)); err != nil {
		t.Fatal(err)
	}
	if answer, err := db.Exec(ctx, ann, "count", []byte(`{"class": "Expense"}`)); err != nil || string(answer) != `{"count":1}` {
		t.Fatalf("acme's expenses: %s %v", answer, err)
	}
	return path
}

// The case of the chapter on apps (ADR-0110): Olga makes acme-sandbox of
// acme with fadodb sandbox new. What the tool says is what the chapter
// shows; the sandbox holds acme's apps, tables, classes and groups as
// acme has them, none of its documents, rows, users or members, and Olga
// with her key; whoami says it is a sandbox of acme, as the chapter
// shows; acme is as it was; and a second run onto the sandbox is refused.
func TestTheChapterOnASandbox(t *testing.T) {
	chapter := fromTheManual(t, "apps.md")
	dir := t.TempDir()
	acme := acmeForASandbox(t, dir)
	sandbox := filepath.Join(dir, "acme-sandbox.fado")

	args := strings.Fields(blockOf(t, chapter, "a sandbox, made"))[1:]
	for i, a := range args {
		switch a {
		case "acme.fado":
			args[i] = acme
		case "acme-sandbox.fado":
			args[i] = sandbox
		}
	}
	code, out, said := tool(args...)
	if code != 0 {
		t.Fatalf("the sandbox was not made: %d %s", code, said)
	}
	key := strings.TrimSuffix(out, "\n")
	if !strings.HasPrefix(key, "fado_") || strings.Contains(key, "\n") {
		t.Errorf("the tool printed more than the key: %q", out)
	}
	shown := regexp.MustCompile(`the key \S+ of`).ReplaceAllString(said, "the key … of")
	shown = strings.ReplaceAll(shown, sandbox, "acme-sandbox.fado")
	shown = strings.ReplaceAll(shown, self()+" serve", "fadodb serve")
	if want := blockOf(t, chapter, "a sandbox, what it says") + "\n"; shown != want {
		t.Errorf("the tool says\n%s\nthe chapter shows\n%s", shown, want)
	}

	ctx := context.Background()
	a, err := fado.Open(acme, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	s, err := fado.Open(sandbox, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.SandboxOf() != "acme" || a.SandboxOf() != "" {
		t.Errorf("the sandbox says it is of %q, acme of %q", s.SandboxOf(), a.SandboxOf())
	}
	if s.TimeZone() != "Europe/Warsaw" || s.MaxText() != a.MaxText() || s.MaxBlob() != a.MaxBlob() {
		t.Errorf("the sandbox is made with %s, %d, %d; acme with %s, %d, %d", s.TimeZone(), s.MaxText(), s.MaxBlob(), a.TimeZone(), a.MaxText(), a.MaxBlob())
	}
	// Its apps and classes equal acme's, each as its version 1.
	if !reflect.DeepEqual(s.Apps(), []string{"System", "Expenses", "Travel_requests"}) || len(a.Apps()) != 3 {
		t.Errorf("the apps: the sandbox %v, acme %v", s.Apps(), a.Apps())
	}
	same := func(what string, names []string) {
		t.Helper()
		for _, n := range names {
			mine, err := a.Definition(ctx, what, n, 0)
			if err != nil {
				t.Fatal(err)
			}
			its, err := s.Definition(ctx, what, n, 0)
			if err != nil {
				t.Errorf("the sandbox has no %s %s: %v", what, n, err)
				continue
			}
			if !reflect.DeepEqual(withoutTheVersion(t, mine.Definition), withoutTheVersion(t, its.Definition)) || its.Version != 1 {
				t.Errorf("the %s %s, version %d in the sandbox:\n%s\nin acme:\n%s", what, n, its.Version, its.Definition, mine.Definition)
			}
		}
	}
	if !reflect.DeepEqual(s.Classes(), a.Classes()) || !reflect.DeepEqual(s.Tables(), a.Tables()) {
		t.Errorf("the classes %v and tables %v; acme's %v and %v", s.Classes(), s.Tables(), a.Classes(), a.Tables())
	}
	same("app", []string{"Expenses", "Travel_requests"})
	same("class", []string{"Expense", "TravelRequest"})
	same("table", []string{"Destination"})
	// No document, no row, no user but Olga, nobody in a group.
	olga, err := s.Authenticate(key)
	if err != nil || olga.ID != "olga" || !reflect.DeepEqual(olga.System, []string{fado.GroupAdministrators, fado.GroupDesigners}) {
		t.Fatalf("Olga's key: %+v %v", olga, err)
	}
	for _, c := range []string{"Expense", "TravelRequest"} {
		if answer, err := s.Exec(ctx, olga, "count", []byte(`{"class": "`+c+`"}`)); err != nil || string(answer) != `{"count":0}` {
			t.Errorf("the documents of %s in the sandbox: %s %v", c, answer, err)
		}
	}
	if answer, err := s.Exec(ctx, olga, "table_rows", []byte(`{"table": "Destination"}`)); err != nil || string(answer) != `{"rows":[]}` {
		t.Errorf("the rows of Destination in the sandbox: %s %v", answer, err)
	}
	users, err := s.Users(ctx, fado.UserFilter{}, fado.As(olga))
	if err != nil || len(users) != 1 || users[0].ID != "olga" {
		t.Errorf("the users of the sandbox: %v %v", users, err)
	}
	groups, err := s.Groups(ctx, fado.As(olga))
	if err != nil || len(groups) != 3 {
		t.Fatalf("the groups of the sandbox: %v %v", groups, err)
	}
	for _, g := range groups {
		if g.Members != 0 {
			t.Errorf("the group %s has %d members in the sandbox", g.Name, g.Members)
		}
		if g.Name == "finance" && (g.Label != "Finance" || g.Description != "Pays expenses back.") {
			t.Errorf("finance in the sandbox: %+v", g)
		}
	}
	// whoami says where the caller is; acme's says nothing of a sandbox.
	answer, err := s.Exec(ctx, olga, "whoami", []byte(`{}`))
	if want := blockOf(t, chapter, "a sandbox, whoami"); err != nil || string(answer) != want {
		t.Errorf("whoami in the sandbox: %v\n%s\nthe chapter shows\n%s", err, answer, want)
	}
	if answer, err := a.Exec(ctx, fado.Principal{ID: "ann"}, "whoami", []byte(`{}`)); err != nil || strings.Contains(string(answer), "sandbox") {
		t.Errorf("whoami in acme: %s %v", answer, err)
	}
	// Acme is as it was.
	if answer, err := a.Exec(ctx, fado.Principal{ID: "ann"}, "count", []byte(`{"class": "Expense"}`)); err != nil || string(answer) != `{"count":1}` {
		t.Errorf("acme's expenses after the sandbox was made: %s %v", answer, err)
	}
	a.Close()
	s.Close()

	// A second run onto the sandbox is refused, and leaves it as it is.
	before, err := os.ReadFile(sandbox)
	if err != nil {
		t.Fatal(err)
	}
	if code, out, said := tool(args...); code != 1 || out != "" || !strings.Contains(said, "exists; a sandbox is made where there is none") {
		t.Errorf("a sandbox made again: %d %q %s", code, out, said)
	}
	if after, err := os.ReadFile(sandbox); err != nil || string(after) != string(before) {
		t.Errorf("the sandbox changed after a refusal: %v", err)
	}
	// fadodb serve says what the database is.
	_, served, stop := serving(t, sandbox, "--listen", "127.0.0.1:0")
	if code := stop(); code != 0 || !strings.Contains(served.String(), "it is a sandbox of acme") {
		t.Errorf("fadodb serve of the sandbox: %d\n%s", code, served.String())
	}
}

// defined is the object of a command: a definition is sent under
// "definition".
func defined(command, object string) []byte {
	if strings.HasPrefix(command, "define_") {
		return []byte(`{"definition": ` + object + `}`)
	}
	return []byte(object)
}

// withoutTheVersion is a definition without the number of its version,
// which a sandbox does not keep.
func withoutTheVersion(t *testing.T, def []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(def, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "version")
	return m
}

// What refuses a sandbox, before anything is made, and what a sandbox
// leaves out and says it does: a database a server holds; an app that
// needs a table of no app; apps that need each other's classes; and a
// class, a table and words that no package carries.
func TestASandboxRefusesBeforeItMakesAndSaysWhatItLeaves(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	dan := fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}
	made := func(name string, steps ...string) string {
		t.Helper()
		path := filepath.Join(dir, name+".fado")
		if code, _, said := tool("init", path); code != 0 {
			t.Fatal(said)
		}
		db, err := fado.Open(path, fado.Options{Users: true})
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		for _, step := range steps {
			command, object, _ := strings.Cut(step, " ")
			if _, err := db.Exec(ctx, dan, command, defined(command, object)); err != nil {
				t.Fatalf("%s: %v", step, err)
			}
		}
		return path
	}
	refused := func(of, says string) {
		t.Helper()
		target := filepath.Join(dir, "sandbox-of-"+filepath.Base(of))
		code, out, said := tool("sandbox", "new", target, "--of", of, "--admin", "olga")
		if code != 1 || out != "" || !strings.Contains(said, says) {
			t.Errorf("a sandbox of %s: %d %q\n%s", filepath.Base(of), code, out, said)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Errorf("a refused sandbox of %s left %s: %v", filepath.Base(of), target, err)
		}
	}

	shop := made("shop",
		`define_table {"name": "Rates", "columns": {"currency": "text", "rate": "decimal(4)"}, "key": ["currency"]}`,
		`define_app {"name": "Shop"}`,
		`define_class {"name": "Order", "app": "Shop", "variables": {"currency": {"type": "text"}, "rate": {"formula": "LOOKUP(Rates, rate, currency = THIS.currency)"}}, "states": {"initial": "open", "list": ["open"]}}`)
	refused(shop, "the app Shop needs the table Rates, which belongs to no app")

	circle := made("circle",
		`define_app {"name": "Sales"}`,
		`define_app {"name": "Billing"}`,
		`define_class {"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]}}`,
		`define_class {"name": "Invoice", "app": "Billing", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
 "rules": [{"on": "create", "do": [{"action": "create", "class": "Order", "values": {"what": "what"}}]}]}`,
		`define_class {"name": "Order", "app": "Sales", "variables": {"what": {"type": "text"}}, "states": {"initial": "open", "list": ["open"]},
 "rules": [{"on": "create", "do": [{"action": "create", "class": "Invoice", "values": {"what": "what"}}]}]}`)
	refused(circle, "the apps Sales, Billing need each other's classes or tables")

	held, err := fado.Open(shop, fado.Options{Users: true, Alone: "fadodb serve"})
	if err != nil {
		t.Fatal(err)
	}
	refused(shop, "stop the server of "+shop)
	held.Close()

	loose := made("loose",
		`define_app {"name": "Expenses"}`,
		`define_class {"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}}, "states": {"initial": "filed", "list": ["filed"]}}`,
		`define_class {"name": "Note", "variables": {"text": {"type": "text"}}, "states": {"initial": "kept", "list": ["kept"]}}`,
		`define_table {"name": "Holidays", "columns": {"day": "date"}, "key": ["day"]}`,
		`define_words {"class": "Expense", "language": "pl", "label": "Wydatek"}`)
	code, _, said := tool("sandbox", "new", filepath.Join(dir, "loose-sandbox.fado"), "--of", loose, "--admin", "olga")
	for _, line := range []string{
		"not in the sandbox: the class Note, which belongs to no app\n",
		"not in the sandbox: the table Holidays, which belongs to no app\n",
		"not in the sandbox: the words class/Expense/pl: words do not travel yet\n",
		"  app Expenses: class Expense\n",
	} {
		if code != 0 || !strings.Contains(said, line) {
			t.Errorf("a sandbox of a database with things of no app: %d, no line %q in\n%s", code, line, said)
		}
	}
	for _, wrong := range [][]string{
		{"sandbox"},
		{"sandbox", "new", filepath.Join(dir, "x.fado"), "--admin", "olga"},
		{"sandbox", "new", filepath.Join(dir, "x.fado"), "--of", loose},
		{"sandbox", "new", "--of", loose, "--admin", "olga"},
	} {
		if code, _, _ := tool(wrong...); code != 2 {
			t.Errorf("%v: %d", wrong, code)
		}
	}
	if code, _, said := tool("sandbox", "new", filepath.Join(dir, "x.fado"), "--of", filepath.Join(dir, "none.fado"), "--admin", "olga"); code != 1 || !strings.Contains(said, "there is no database at") {
		t.Errorf("a sandbox of nothing: %d %s", code, said)
	}
}
