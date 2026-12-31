package store

import (
	"context"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"
)

// The case of ADR-0137, step 3: Dan and the agent built a second approval
// in the sandbox of Acme's server, and Dan brings it home. Meanwhile Olga
// changed something on the server itself.

// boxOf is a sandbox made by Dan, and Dan in it: an administrator and a
// designer there, as every designer of the server is.
func boxOf(t *testing.T, s *Store, k *hereKeeper) (*Store, Option) {
	t.Helper()
	if _, err := s.MakeSandbox(context.Background(), "second-approval", As(sbDan)); err != nil {
		t.Fatal(err)
	}
	return k.open("second-approval"), As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners}})
}

// importLines writes what an import says of each thing: what it does, both when
// both sides changed it, * when it goes, and why not.
func importLines(p *ImportPreview) []string {
	out := []string{}
	for _, t := range p.Things {
		line := t.Kind + " " + t.Name + ": " + t.Status
		if t.Kind != ImportRows && t.Status != ImportRemoved {
			line += fmt.Sprintf(" %d", t.Version)
		}
		if t.Rows != nil {
			line += fmt.Sprintf(" +%d ~%d !%d -%d", t.Rows.New, t.Rows.Changed, t.Rows.Both, t.Rows.Removed)
		}
		if t.Both {
			line += " both"
		}
		if t.Taken {
			line += " *"
		}
		if len(t.Refusals) > 0 {
			line += " " + t.Refusals[0].Code
		}
		out = append(out, line)
	}
	return out
}

func wantLines(t *testing.T, what string, p *ImportPreview, err error, want ...string) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	if want == nil {
		want = []string{}
	}
	if got := importLines(p); !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n%s\nwant\n%s", what, strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

const (
	acmeLimits = `{"name": "Limits", "app": "Expenses", "sandbox_rows": true, "columns": {"team": "text", "most": "int"}, "key": ["team"], "access": {"read": "TRUE", "write": "TRUE"}}`
	// The second approval: the expense keeps where it is delivered, by a
	// schema of the sandbox's own, and reads the limits.
	acmeExpense2 = `{"name": "Expense", "app": "Expenses", "title": "what",
 "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}, "where": {"type": "object", "schema": "Depot"}, "note": {"type": "ref", "class": "Note"},
  "team": {"type": "text"}, "most": {"type": "int", "formula": "LOOKUP(Limits, most, team = team)"}, "to": {"type": "object", "schema": "Street"}},
 "states": {"initial": "filed", "list": ["filed", "approved", "paid"], "final": ["paid"]},
 "transitions": [{"name": "approve", "from": "filed", "to": "approved"}, {"name": "pay", "from": ["filed", "approved"], "to": "paid"}],
 "rules": [{"on": "transition", "name": "pay", "do": [{"action": "bank.pay", "args": {"amount": "TEXT(total)"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE", "transition": {"pay": "INGROUP(\"finance\")", "approve": "INGROUP(\"approvers\")"}}}`
)

// secondApproval is what Dan and the agent built in the sandbox.
func secondApproval(t *testing.T, box *Store, dan Option) {
	t.Helper()
	ctx := context.Background()
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s in the sandbox: %v", what, err)
		}
	}
	must("schema", second(box.DefineSchema(ctx, []byte(`{"name": "Street", "fields": {"street": "text"}}`), dan)))
	must("table", second(box.DefineTable(ctx, []byte(acmeLimits), dan)))
	must("rows", second(box.ImportRows(ctx, "Limits", []Values{{"team": "sales", "most": 5000}, {"team": "it", "most": 2000}}, dan)))
	must("class", second(box.DefineClass(ctx, []byte(acmeExpense2), dan)))
	must("group", second(box.CreateGroup(ctx, Group{Name: "approvers", Label: "Approvers"}, dan)))
	must("words", second(box.DefineWords(ctx, []byte(`{"class": "Expense", "language": "pl", "label": "Wydatek", "states": {"approved": {"label": "Zatwierdzony"}}}`), dan)))
	must("screen", second(box.Set(ctx, "Screen", "screen-1", Values{"heading": "File an expense, with its team"}, dan)))
	picture, err := box.PutBlob(ctx, "approve.png", "image/png", strings.NewReader("another picture"), dan)
	must("picture", err)
	must("a second screen", second(box.Create(ctx, "Screen", Values{"app": "Expenses", "heading": "Approve", "picture": picture}, dan, WithID("screen-2"))))
	must("rates", second(box.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.4"}, {"currency": "CHF", "rate": "4.6"}}, dan)))
	must("a rate less", second(box.DeleteRows(ctx, "Rates", []Values{{"currency": "USD"}}, dan)))
	must("a try", second(box.Create(ctx, "Expense", Values{"what": "a try", "team": "it"}, dan)))
}

// Dan brings the second approval to the server: he is shown each thing
// that would change, and it goes there in one import, with the pages and
// the rows, and without the expense he tried it with.
func TestAnImportFromASandbox(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "before anything is built", p, err)
	k.clock.days(1)
	secondApproval(t, box, dan)

	want := []string{
		"schema Street: new 1 *",
		"table Limits: new 1 *",
		"class Expense: version 2 *",
		"words class/Expense/pl: version 2 *",
		"group approvers: new 1 *",
		"document Screen:screen-1: version 3 *",
		"document Screen:screen-2: new 1 *",
		"rows Rates: changed +1 ~1 !0 -1 *",
		"rows Limits: new +2 ~0 !0 -0 *",
	}
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "what would change", p, err, want...)
	if p.From != "second-approval" || p.Refused {
		t.Errorf("the preview is of %q, refused %v", p.From, p.Refused)
	}
	class := p.Things[2]
	if class.Brings == nil || class.Brings.By != "dan" || class.Brings.At != k.clock.now.Unix() || class.Replaces == nil || class.Replaces.Version != 1 || class.Replaces.By != "olga" || class.App != "Expenses" {
		t.Errorf("the line of the class: %+v, brings %+v, replaces %+v", class, class.Brings, class.Replaces)
	}
	if page := p.Things[5]; page.Title != "File an expense, with its team" || page.App != "Expenses" || page.Brings.By != "dan" || page.Replaces.Version != 2 {
		t.Errorf("the line of the page: %+v", page)
	}
	// Nothing was written.
	if _, ok := s.Class("Expense"); !ok || s.classes["EXPENSE"].cls.Version != 1 || s.tables["LIMITS"] != nil {
		t.Fatal("the preview changed the server")
	}

	p, err = s.ImportFrom(ctx, from, As(sbDan))
	wantLines(t, "the import", p, err, want...)
	as := As(sbOlga)
	if c, _ := s.Class("Expense"); c.Version != 2 {
		t.Errorf("Expense on the server is version %d", c.Version)
	}
	if rows, err := s.TableRows(ctx, "Rates", as); err != nil || len(rows) != 3 || rows[1]["rate"] != "4.4000" {
		t.Errorf("the rates on the server: %v, %v", rows, err)
	}
	e, err := s.Create(ctx, "Expense", Values{"what": "a train", "team": "it", "to": map[string]any{"street": "Prosta"}}, As(sbAnn))
	if err != nil || fmt.Sprint(e.Values["most"]) != "2000" {
		t.Errorf("an expense on the server after the import: %+v, %v", e, err)
	}
	if n, err := s.Count(ctx, Filter{Class: "Expense"}, as); err != nil || n != 2 {
		t.Errorf("the server holds %d expenses, %v: the one of the sandbox stays there", n, err)
	}
	one, err := s.Get(ctx, "Screen", "screen-1", as)
	if err != nil || one.State != "published" || one.Values["heading"] != "File an expense, with its team" || one.Version != 3 || one.CreatedBy != "olga" || one.UpdatedBy != "dan" {
		t.Errorf("the page on the server: %+v, %v", one, err)
	}
	two, err := s.Get(ctx, "Screen", "screen-2", as)
	if err != nil || two.State != "draft" {
		t.Fatalf("the new page on the server: %+v, %v", two, err)
	}
	r, _, err := s.OpenBlob(ctx, two.Values["picture"].(map[string]any)["hash"].(string),
		As(Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupContentAdministrators}}), Reason("the test looks at it"))
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := io.ReadAll(r); string(text) != "another picture" {
		t.Errorf("the picture of the new page: %q", text)
	}
	r.Close()
	if g, err := s.GetGroup(ctx, "approvers", as); err != nil || g.Label != "Approvers" {
		t.Errorf("the group of the approvers: %+v, %v", g, err)
	}
	// Each version says where it came from, and the page's event too.
	for what, name := range map[string]string{DefinitionClass: "Expense", DefinitionTable: "Limits", DefinitionSchema: "Street", DefinitionWords: "class/Expense/pl"} {
		all, err := s.Definitions(ctx, what, name, as)
		if err != nil || len(all) == 0 {
			t.Fatalf("the versions of %s %s: %v, %v", what, name, all, err)
		}
		last := all[len(all)-1]
		if last.By != "dan" || last.Imported == nil || last.Imported.Sandbox != "second-approval" || last.Imported.Package != "" || last.Imported.Made.By != "dan" || last.Imported.Made.At == "" {
			t.Errorf("the last version of %s %s: %+v, imported %+v", what, name, last, last.Imported)
		}
	}
	var kind, reason string
	if err := s.db.QueryRow("SELECT kind, reason FROM events WHERE class = 'Screen' AND doc_id = 'screen-1' AND after_version = 3").Scan(&kind, &reason); err != nil || kind != EventImported || !strings.HasPrefix(reason, "imported from the sandbox second-approval; changed by dan at 2026-12-30T09:00:00Z") {
		t.Errorf("the event of the page: %s, %q, %v", kind, reason, err)
	}
	logIsClean(t, s, "the server after the import")

	// What went is the same on both sides, whichever way it is asked.
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "after the import", p, err, "rows Rates: removed +0 ~0 !0 -1")
	p, err = box.PreviewImportFrom(ctx, ImportFrom{Server: true}, dan)
	wantLines(t, "the other way after the import", p, err)
	// And a change after it is one again.
	if _, err := box.DefineClass(ctx, []byte(strings.Replace(acmeExpense2, `"title"`, `"label": "Expense claim", "title"`, 1)), dan); err != nil {
		t.Fatal(err)
	}
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "after one more change", p, err, "class Expense: version 3 *", "rows Rates: removed +0 ~0 !0 -1")
}

// Olga changed the server while Dan worked: what both changed is said, and
// goes only when Dan takes it by name; what only she changed is no line of
// Dan's, and comes into the sandbox by the same list the other way.
func TestWhatBothSidesChanged(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	k.clock.days(1)
	as := As(sbOlga)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	must("Dan's page", second(box.Set(ctx, "Screen", "screen-1", Values{"heading": "Dan's"}, dan)))
	must("Dan's note", second(box.DefineClass(ctx, []byte(strings.Replace(acmeNote, `"variables"`, `"label": "Remarks", "variables"`, 1)), dan)))
	must("Dan's rates", second(box.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.4"}, {"currency": "CHF", "rate": "4.6"}}, dan)))
	must("Dan's projects", second(box.DefineTable(ctx, []byte(strings.Replace(acmeEmpty, `"columns"`, `"label": "Projects", "columns"`, 1)), dan)))
	k.clock.days(1)
	must("Olga's page", second(s.Set(ctx, "Screen", "screen-1", Values{"heading": "Olga's"}, as)))
	must("Olga's new page", second(s.Create(ctx, "Screen", Values{"app": "Expenses", "heading": "Totals"}, as, WithID("screen-9"))))
	must("Olga's rates", second(s.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.5"}, {"currency": "USD", "rate": "4.0"}}, as)))
	must("Olga's vendors", second(s.DefineTable(ctx, []byte(strings.Replace(acmeVendors, `"name": "text"`, `"name": "text", "city": "text"`, 1)), as)))
	must("Olga's invoice", second(s.DefineClass(ctx, []byte(strings.Replace(bankInvoice, `"variables"`, `"label": "Bill", "variables"`, 1)), as)))

	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "Dan's list", p, err,
		"table Projects: version 2 *", "class Note: version 3 *", "document Screen:screen-1: version 4 both", "rows Rates: changed +1 ~0 !1 -0 both")
	if page := p.Things[2]; page.Brings.By != "dan" || page.Replaces.By != "olga" || page.Replaces.Version != 3 {
		t.Errorf("the page both changed: brings %+v, replaces %+v", page.Brings, page.Replaces)
	}
	if rates := p.Things[3]; len(rates.Rows.Keys) != 1 || rates.Rows.Keys[0]["currency"] != "EUR" {
		t.Errorf("the rows both changed: %+v", rates.Rows)
	}
	// Dan takes the page by name, and leaves the class and the rates.
	page, projects := p.Things[2].Take, p.Things[0].Take
	p, err = s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: []string{page, projects}}, As(sbDan))
	wantLines(t, "Dan's import", p, err, "table Projects: version 2 *", "document Screen:screen-1: version 4 both *")
	if one, err := s.Get(ctx, "Screen", "screen-1", as); err != nil || one.Values["heading"] != "Dan's" {
		t.Errorf("the page on the server: %+v, %v", one, err)
	}
	if rows, err := s.TableRows(ctx, "Rates", as); err != nil || len(rows) != 2 || rows[0]["rate"] != "4.5000" {
		t.Errorf("the rates on the server: %v, %v", rows, err)
	}
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "what Dan left", p, err, "class Note: version 3 *", "rows Rates: changed +1 ~0 !1 -0 both")

	// The sandbox takes what is newer on the server. The rates are both
	// changed there too, and Dan takes Olga's.
	server := ImportFrom{Server: true}
	p, err = box.PreviewImportFrom(ctx, server, dan)
	wantLines(t, "what is newer on the server", p, err,
		"table Vendors: version 2 *", "class Invoice: version 2 *", "document Screen:screen-9: new 1 *", "rows Rates: changed +0 ~1 !1 -0 both")
	if p.From != "acme" {
		t.Errorf("the list is from %q", p.From)
	}
	var all []string
	for _, l := range p.Things {
		all = append(all, l.Take)
	}
	p, err = box.ImportFrom(ctx, ImportFrom{Server: true, Take: all}, dan)
	wantLines(t, "the import into the sandbox", p, err,
		"table Vendors: version 2 *", "class Invoice: version 2 *", "document Screen:screen-9: new 1 *", "rows Rates: changed +0 ~1 !1 -0 both *")
	if rows, err := box.TableRows(ctx, "Rates", dan); err != nil || len(rows) != 3 || rows[1]["rate"] != "4.5000" || rows[2]["rate"] != "4.0000" {
		t.Errorf("the rates in the sandbox: %v, %v", rows, err)
	}
	if d, err := box.Definitions(ctx, DefinitionClass, "Invoice", dan); err != nil || d[1].Imported == nil || d[1].Imported.Server != "acme" || d[1].Imported.Made.By != "olga" {
		t.Errorf("where the invoice of the sandbox came from: %+v, %v", d, err)
	}
	p, err = box.PreviewImportFrom(ctx, server, dan)
	wantLines(t, "nothing is newer on the server", p, err)
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "what Dan has left to bring", p, err, "class Note: version 3 *", "rows Rates: changed +1 ~0 !0 -0 *")
	logIsClean(t, s, "the server")
	logIsClean(t, box, "the sandbox")
}
