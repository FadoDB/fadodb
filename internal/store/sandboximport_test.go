package store

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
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
	if err := s.db.QueryRow("SELECT kind, reason FROM events WHERE class = 'Screen' AND doc_id = 'screen-1' AND after_version = 3").Scan(&kind, &reason); err != nil || kind != EventSet || !strings.HasPrefix(reason, "imported from the sandbox second-approval; changed by dan at 2026-12-30T09:00:00Z") {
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
	if rates := p.Things[3]; rates.Rows.There != 3 || rates.Rows.Here != 2 {
		t.Errorf("the rows of both sides: %+v", rates.Rows)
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

// A page that is here already is changed by an import, and is not made
// again: the flow, the throughput, the paths and the stays count it as they
// count a page changed or moved by hand. A page that enters another state
// does so by the transition that leads there.
func TestAPageAnImportChangesIsNotMadeAgain(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	as := As(sbOlga)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	checked := strings.NewReplacer(`"list": ["draft", "published"]`, `"list": ["draft", "checked", "published"]`,
		`[{"name": "publish", "from": "draft", "to": "published"}]`,
		`[{"name": "check", "from": "draft", "to": "checked"}, {"name": "publish", "from": "checked", "to": "published"}]`).Replace(acmeScreen)
	must("the class", second(s.DefineClass(ctx, []byte(checked), as)))
	for _, id := range []string{"screen-2", "screen-3", "screen-4"} {
		must("a page", second(s.Create(ctx, "Screen", Values{"app": "Expenses", "heading": id}, as, WithID(id))))
	}
	box, dan := boxOf(t, s, k)
	k.clock.days(1)
	must("a change", second(box.Set(ctx, "Screen", "screen-1", Values{"heading": "File it"}, dan)))
	must("one step", second(box.Transition(ctx, "Screen", "screen-2", "check", nil, dan)))
	must("two steps", second(box.Transition(ctx, "Screen", "screen-3", "check", nil, dan)))
	must("two steps", second(box.Transition(ctx, "Screen", "screen-3", "publish", nil, dan)))
	must("a new page", second(box.Create(ctx, "Screen", Values{"app": "Expenses", "heading": "screen-5"}, dan, WithID("screen-5"))))
	// Olga moves on what Dan only changes: nothing leads back to a draft.
	must("Dan's change", second(box.Set(ctx, "Screen", "screen-4", Values{"heading": "Dan's"}, dan)))
	must("Olga's step", second(s.Transition(ctx, "Screen", "screen-4", "check", nil, as)))
	k.clock.days(1)
	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "the list", p, err,
		"document Screen:screen-1: version 3 *", "document Screen:screen-2: version 2 *", "document Screen:screen-3: version 2 *",
		"document Screen:screen-4: version 3 both", "document Screen:screen-5: new 1 *")
	back := ImportFrom{Sandbox: from.Sandbox, Take: []string{lineOf(t, p, thingDocument, "Screen:screen-4").Take}}
	p, err = s.PreviewImportFrom(ctx, back, As(sbDan))
	if err != nil {
		t.Fatal(err)
	}
	if l := lineOf(t, p, thingDocument, "Screen:screen-4"); l.Status != ImportRefused || len(l.Refusals) != 1 || l.Refusals[0].Code != string(CodeWrongState) || !strings.Contains(l.Refusals[0].Message, "no transition of Screen leads to draft") {
		t.Errorf("a page no transition takes back: %+v", l)
	}
	if _, err := s.ImportFrom(ctx, back, As(sbDan)); err == nil || !strings.Contains(err.Error(), "no transition of Screen leads to draft") {
		t.Errorf("the import of a page no transition takes back: %v", err)
	}
	if _, err := s.ImportFrom(ctx, from, As(sbDan)); err != nil {
		t.Fatal(err)
	}

	rows, err := s.db.Query(`SELECT doc_id, kind, coalesce(name, ''), coalesce(from_state, ''), coalesce(to_state, ''), coalesce(reason, '') FROM events WHERE class = 'Screen' AND actor_id = 'dan' ORDER BY doc_id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var id, kind, name, from, to, reason string
		if err := rows.Scan(&id, &kind, &name, &from, &to, &reason); err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(reason, "imported from the sandbox second-approval; ") {
			t.Errorf("the reason of %s: %q", id, reason)
		}
		got = append(got, fmt.Sprintf("%s %s %s %s>%s", id, kind, name, from, to))
	}
	if want := []string{"screen-1 set  >", "screen-2 transition check draft>checked", "screen-3 transition publish draft>published", "screen-5 imported  >draft"}; !reflect.DeepEqual(got, want) {
		t.Errorf("the events of the import:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	flow, err := s.Flow(ctx, "Screen", FlowPeriod{}, as)
	if err != nil || flow.Created != 5 {
		t.Errorf("the flow counts %d pages made, %v, want 5", flow.Created, err)
	}
	if through, err := s.Throughput(ctx, "Screen", ThroughputAsk{}, as); err != nil || through.Created != 5 {
		t.Errorf("the throughput counts %+v, %v, want 5 made", through, err)
	}
	paths, err := s.Paths(ctx, "Screen", PathsAsk{}, as)
	if err != nil {
		t.Fatal(err)
	}
	took := map[string]int64{}
	for _, w := range paths.Paths {
		took[strings.Join(w.States, ">")] = w.Documents
	}
	if want := map[string]int64{"draft": 1, "draft>checked": 2, "draft>published": 2}; !reflect.DeepEqual(took, want) {
		t.Errorf("the paths are %v, want %v", took, want)
	}
	stays, err := s.SQL(ctx, `SELECT state, entry_version, exit_version, entered_via, entered_from, duration FROM "Screen_states" WHERE id IN ('screen-1', 'screen-3') ORDER BY id, entry_version`, nil, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	if want := "[[draft 1 1 <nil> <nil> 0] [published 2 <nil> publish draft <nil>] [draft 1 1 <nil> <nil> 172800] [published 2 <nil> publish draft <nil>]]"; fmt.Sprint(stays.Rows) != want {
		t.Errorf("the stays:\n%v\nwant\n%s", stays.Rows, want)
	}
	logIsClean(t, s, "the server after the import")
}

// lineOf is the line of a thing, which the test cannot go on without.
func lineOf(t *testing.T, p *ImportPreview, kind, name string) ImportThing {
	t.Helper()
	if p != nil {
		for _, l := range p.Things {
			if l.Kind == kind && l.Name == name {
				return l
			}
		}
	}
	t.Fatalf("no line for the %s %s", kind, name)
	return ImportThing{}
}

// An import gives Dan no right he does not have on the server: in the
// sandbox he may do everything, and what he may not do at home is refused
// in the list, each line with its reason, while the rest goes.
func TestAnImportGivesNobodyARight(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	as := As(sbOlga)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	// The fees are finance's, and only those of help write and publish it.
	must("fees", second(s.DefineTable(ctx, []byte(`{"name": "Fees", "sandbox_rows": true, "columns": {"code": "text", "fee": "int"}, "key": ["code"], "access": {"read": "TRUE", "write": "INGROUP(\"finance\")"}}`), as)))
	must("fees", second(s.ImportRows(ctx, "Fees", []Values{{"code": "wire", "fee": 5}}, As(sbAnn))))
	must("help", second(s.DefineClass(ctx, []byte(`{"name": "HelpPage", "title": "text", "design_of": "app",
 "variables": {"app": {"type": "text"}, "text": {"type": "text"}}, "states": {"initial": "draft", "list": ["draft", "published"]},
 "transitions": [{"name": "publish", "from": "draft", "to": "published"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "INGROUP(\"help\") OR CREATEDBY() = USER()", "delete": "TRUE", "transition": {"publish": "INGROUP(\"help\")"}}}`), as)))
	must("notices", second(s.DefineClass(ctx, []byte(`{"name": "Notice", "title": "text", "design_of": "app",
 "variables": {"app": {"type": "text"}, "text": {"type": "text"}}, "states": {"initial": "shown", "list": ["shown"]},
 "access": {"read": "TRUE", "create": "INGROUP(\"help\")", "update": "TRUE", "delete": "TRUE"}}`), as)))
	must("help page", second(s.Create(ctx, "HelpPage", Values{"app": "Expenses", "text": "How to file"}, as, WithID("help-1"))))
	must("help page", second(s.Create(ctx, "HelpPage", Values{"app": "Expenses", "text": "What is paid"}, as, WithID("help-2"))))

	// A sandbox takes no messages today, and so no other version of an
	// inlet. Were it to, the line would be an administrator's.
	k.also = func(o *Options) {
		o.Inbound, o.Secrets = true, func(context.Context, string, string) (string, error) { return bankSecret, nil }
	}
	box, _ := boxOf(t, s, k)
	must("the service there", second(box.CreateUser(ctx, User{ID: "bank-in", Kind: ActorService, Groups: []string{"payments"}}, machine)))
	all := As(Principal{ID: "dan", Kind: ActorPerson, Groups: []string{"finance", "help"}, System: []string{GroupAdministrators, GroupDesigners, GroupContentAdministrators}})
	k.clock.days(1)
	must("fees there", second(box.ImportRows(ctx, "Fees", []Values{{"code": "wire", "fee": 4}, {"code": "card", "fee": 1}}, all)))
	must("the inlet there", second(box.DefineInlet(ctx, []byte(strings.Replace(bankPaid, "an invoice was paid", "a bill was paid", 1)), all)))
	must("a page there", second(box.Set(ctx, "HelpPage", "help-1", Values{"text": "How to file an expense"}, all)))
	must("a page of Dan's", second(box.Create(ctx, "HelpPage", Values{"app": "Expenses", "text": "Limits"}, all, WithID("help-3"))))
	must("a page Dan publishes", second(box.Create(ctx, "HelpPage", Values{"app": "Expenses", "text": "Teams"}, all, WithID("help-4"))))
	must("a page Dan publishes", second(box.Transition(ctx, "HelpPage", "help-4", "publish", nil, all)))
	must("a notice of Dan's", second(box.Create(ctx, "Notice", Values{"app": "Expenses", "text": "Closed on Friday"}, all, WithID("notice-1"))))
	must("a page Dan changes", second(box.Set(ctx, "HelpPage", "help-2", Values{"text": "What is paid, and when"}, all)))
	must("Olga's page is gone", s.Delete(ctx, "HelpPage", "help-2", as))

	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "Dan's list", p, err,
		"inlet bank.paid: refused 2 forbidden",
		"document HelpPage:help-1: refused 2 forbidden",
		"document HelpPage:help-2: new 1 both",
		"document HelpPage:help-3: new 1 *",
		"document HelpPage:help-4: refused 1 forbidden",
		"document Notice:notice-1: refused 1 forbidden",
		"rows Fees: refused +1 ~1 !0 -0 forbidden")
	if p.Refused {
		t.Error("a list with lines that are refused by themselves says the import is")
	}
	for kind, want := range map[string]string{"inlet bank.paid": "/system/administrators", "document HelpPage:help-1": "/access/update", "document HelpPage:help-4": "/access/transition/publish", "document Notice:notice-1": "/access/create", "rows Fees": "/access/write"} {
		what, name, _ := strings.Cut(kind, " ")
		if l := lineOf(t, p, what, name); l.Refusals[0].Path != want || l.Refusals[0].Message == "" {
			t.Errorf("why the %s is refused: %+v", kind, l.Refusals)
		}
	}
	// Named by Dan, a refused line refuses the whole import: nothing of it
	// is written, the page that is ready included.
	fees, page, gone := lineOf(t, p, ImportRows, "Fees").Take, lineOf(t, p, thingDocument, "HelpPage:help-3").Take, lineOf(t, p, thingDocument, "HelpPage:help-2").Take
	before := everything(t, s)
	p, err = s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: []string{page, fees}}, As(sbDan))
	if e := refusedWith(t, "the fees taken by Dan", err, CodeNotAllowed); e.Path != "/access/write" || !strings.Contains(e.Message, "nothing was written: the rows Fees: dan may not write the rows of Fees") {
		t.Errorf("the refusal: %+v", e)
	}
	if p == nil || !p.Refused || !lineOf(t, p, ImportRows, "Fees").Taken {
		t.Errorf("the refused import says %+v", p)
	}
	p, err = s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: []string{gone}}, As(sbDan))
	if err != nil || !p.Refused || lineOf(t, p, thingDocument, "HelpPage:help-2").Refusals[0].Code != CodeDuplicate {
		t.Errorf("a page that was deleted here, taken by name: %+v, %v", p, err)
	}
	if everything(t, s) != before {
		t.Error("a refused import wrote something")
	}
	// Dan's own import takes what he may, and Olga the rest: the inlet as
	// an administrator, the page as who made it. The fees go as a content
	// administrator with a reason, and the log of reads keeps it.
	if _, err := s.ImportFrom(ctx, from, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	p, err = s.ImportFrom(ctx, from, as)
	wantLines(t, "Olga's import", p, err, "inlet bank.paid: version 2 *", "document HelpPage:help-1: version 2 *")
	keeps := As(Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupDesigners, GroupContentAdministrators}})
	p, err = s.PreviewImportFrom(ctx, from, keeps)
	if err != nil || lineOf(t, p, ImportRows, "Fees").Refusals[0].Code != CodeReasonRequired {
		t.Errorf("the fees without a reason: %+v, %v", p, err)
	}
	if _, err = s.ImportFrom(ctx, from, keeps, Reason("the fees of January")); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.TableRows(ctx, "Fees", as); err != nil || len(rows) != 2 {
		t.Errorf("the fees: %v, %v", rows, err)
	}
	reads, err := s.Reads(ctx, ReadsFilter{Command: "import_app"}, As(Principal{ID: "root", System: []string{GroupAdministrators}}))
	if err != nil || len(reads) != 1 || reads[0].Table != "Fees" || reads[0].Reason != "the fees of January" || reads[0].By != "olga" {
		t.Errorf("the log of reads: %+v, %v", reads, err)
	}
	logIsClean(t, s, "the server")
}

// The list tells Dan no more than reading would: not the title of a page
// that is somebody's own, and not whose rate it is that both changed.
func TestAnImportsListTellsWhatMayBeRead(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	as := As(sbOlga)
	must("the pages", second(s.DefineClass(ctx, []byte(`{"name": "HelpPage", "title": "text", "design_of": "app", "variables": {"app": {"type": "text"}, "text": {"type": "text"}, "open": {"type": "bool"}},
 "states": {"initial": "draft", "list": ["draft"]}, "access": {"read": "open OR INGROUP(\"help\")", "create": "TRUE", "update": "TRUE", "delete": "TRUE"}}`), as)))
	for _, id := range []string{"h-1", "h-2", "h-3"} {
		must("a page", second(s.Create(ctx, "HelpPage", Values{"app": "Expenses", "text": "the page " + id, "open": id == "h-1"}, as, WithID(id))))
	}
	must("the pay", second(s.DefineTable(ctx, []byte(`{"name": "Pay", "sandbox_rows": true, "columns": {"person": "text", "rate": "int"}, "key": ["person"], "access": {"read": "INGROUP(\"finance\")", "write": "TRUE"}}`), as)))
	must("the pay", second(s.ImportRows(ctx, "Pay", []Values{{"person": "ann", "rate": 5}}, As(sbAnn))))
	box, _ := boxOf(t, s, k)
	all := As(Principal{ID: "dan", Kind: ActorPerson, Groups: []string{"finance", "help"}, System: []string{GroupAdministrators, GroupDesigners}})
	k.clock.days(1)
	for _, id := range []string{"h-1", "h-2"} {
		must("a page there", second(box.Set(ctx, "HelpPage", id, Values{"text": "another " + id}, all)))
	}
	must("a page gone there", box.Delete(ctx, "HelpPage", "h-3", all))
	must("the pay there", second(box.ImportRows(ctx, "Pay", []Values{{"person": "ann", "rate": 6}}, all)))
	must("the pay here", second(s.ImportRows(ctx, "Pay", []Values{{"person": "ann", "rate": 7}}, As(sbAnn))))
	for _, c := range []struct {
		by   Option
		want string
	}{
		{As(sbDan), "another h-1, , , map[], 1, 0 and 0"},
		{As(Principal{ID: "dan", Kind: ActorPerson, Groups: []string{"finance", "help"}, System: sbDan.System}), "another h-1, another h-2, the page h-3, map[person:ann], 1, 1 and 1"},
	} {
		p, err := s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval"}, c.by)
		if err != nil {
			t.Fatal(err)
		}
		pay, key := lineOf(t, p, ImportRows, "Pay").Rows, Values{}
		if len(pay.Keys) > 0 {
			key = pay.Keys[0]
		}
		got := fmt.Sprintf("%s, %s, %s, %v, %d, %d and %d", lineOf(t, p, thingDocument, "HelpPage:h-1").Title, lineOf(t, p, thingDocument, "HelpPage:h-2").Title, lineOf(t, p, thingDocument, "HelpPage:h-3").Title, key, pay.Both, pay.There, pay.Here)
		if got != c.want {
			t.Errorf("the list tells %s, want %s", got, c.want)
		}
	}
}

// What a line needs is here or goes with it: a class without its table is
// refused when it is taken alone, and by itself falls out of the import
// with what stands on it.
func TestALineAndWhatItNeeds(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	secondApproval(t, box, dan)
	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	if err != nil {
		t.Fatal(err)
	}
	take := func(names ...string) []string {
		var out []string
		for _, n := range names {
			kind, name, _ := strings.Cut(n, " ")
			out = append(out, lineOf(t, p, kind, name).Take)
		}
		return out
	}
	for _, c := range []struct {
		take []string
		line string
		code string
	}{
		{take("class Expense", "schema Street"), "class Expense", model.CodeBadFormula},
		{take("class Expense", "table Limits"), "class Expense", CodeUnknownSchema},
		{take("rows Limits"), "rows Limits", CodeUnknownTable},
		{take("words class/Expense/pl"), "words class/Expense/pl", CodeBadValue},
	} {
		got, err := s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: c.take}, As(sbDan))
		if err != nil {
			t.Fatal(err)
		}
		kind, name, _ := strings.Cut(c.line, " ")
		if l := lineOf(t, got, kind, name); !got.Refused || l.Status != ImportRefused || l.Refusals[0].Code != c.code {
			t.Errorf("%v: refused %v, %s %+v", c.take, got.Refused, l.Status, l.Refusals)
		}
		refusedWith(t, "the import of "+strings.Join(c.take, ", "), second(s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: c.take}, As(sbDan))), CodeNotAllowed)
	}
	// The words alone need the state the class brings; together they go.
	got, err := s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: take("words class/Expense/pl", "class Expense", "table Limits", "schema Street")}, As(sbDan))
	if err != nil || got.Refused {
		t.Fatalf("the class with what it needs: %+v, %v", got, err)
	}

	// The server's own class takes the name of the table meanwhile: the
	// table cannot come, so neither can the class, its words and the rows,
	// and the pages still go.
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Limits", "variables": {"team": {"type": "text"}}, "states": {"initial": "kept", "list": ["kept"]}, "access": {"read": "TRUE"}}`), As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	if err != nil || p.Refused {
		t.Fatalf("the list with a name that is taken: %+v, %v", p, err)
	}
	for line, taken := range map[string]bool{"table Limits": false, "class Expense": false, "words class/Expense/pl": false, "rows Limits": false, "schema Street": true, "document Screen:screen-1": true, "rows Rates": true} {
		kind, name, _ := strings.Cut(line, " ")
		if l := lineOf(t, p, kind, name); l.Taken != taken || (l.Status == ImportRefused) == taken {
			t.Errorf("%s: %+v", line, l)
		}
	}
	if p, err = s.ImportFrom(ctx, from, As(sbDan)); err != nil || s.tables["LIMITS"] != nil || s.classes["EXPENSE"].cls.Version != 1 {
		t.Errorf("the import of the rest: %+v, %v", p, err)
	}
	logIsClean(t, s, "the server")
}

// A line is taken as the caller saw it, or by its name alone.
func TestALineIsTakenAsItWasSeen(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	k.clock.days(1)
	heading := func(where *Store, id, text string, by Option) {
		t.Helper()
		if _, err := where.Set(ctx, "Screen", id, Values{"heading": text}, by); err != nil {
			t.Fatal(err)
		}
	}
	heading(box, "screen-1", "Dan's", dan)
	if _, err := box.DeleteRows(ctx, "Rates", []Values{{"currency": "USD"}}, dan); err != nil {
		t.Fatal(err)
	}
	take := func(lines ...string) error {
		return second(s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: lines}, As(sbDan)))
	}
	seen := func() string {
		t.Helper()
		p, err := s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval"}, As(sbDan))
		if err != nil {
			t.Fatal(err)
		}
		return lineOf(t, p, thingDocument, "Screen:screen-1").Take
	}
	// Changed in the sandbox since, and then on the server.
	first := seen()
	if !strings.HasPrefix(first, "document:Screen:screen-1#") {
		t.Errorf("the line is named %q", first)
	}
	heading(box, "screen-1", "Dan's again", dan)
	if e := refusedWith(t, "a line that changed in the sandbox", take(first), CodeStaleVersion); e.Path != "/take/0" {
		t.Errorf("the refusal is at %q", e.Path)
	}
	next := seen()
	heading(s, "screen-1", "Olga's", As(sbOlga))
	refusedWith(t, "a line that changed on the server", take(next), CodeStaleVersion)
	for _, no := range []string{"", "Screen", "class:", "document:Screen:screen-7", "rows:Rates", "class:Expense", "rows:Vendors"} {
		if e := refusedWith(t, "a line named "+no, take("document:Screen:screen-1", no), CodeBadValue); e.Path != "/take/1" {
			t.Errorf("the refusal of %q is at %q", no, e.Path)
		}
	}
	refusedWith(t, "a line that is no more", take("class:Expense#0123456789ab"), CodeStaleVersion)
	if one, err := s.Get(ctx, "Screen", "screen-1", As(sbOlga)); err != nil || one.Values["heading"] != "Olga's" {
		t.Fatalf("the page after the refusals: %+v, %v", one, err)
	}
	// Nothing taken is nothing done, and a name typed by hand takes the
	// line as it is now; twice is once.
	if err := take([]string{}...); err != nil {
		t.Fatal(err)
	}
	p, err := s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: []string{}}, As(sbDan))
	wantLines(t, "an import of no line", p, err)
	if err := take("document:screen:screen-1", "document:Screen:screen-1"); err != nil {
		t.Fatal(err)
	}
	if one, err := s.Get(ctx, "Screen", "screen-1", As(sbOlga)); err != nil || one.Values["heading"] != "Dan's again" || one.Version != 4 {
		t.Errorf("the page taken by name: %+v, %v", one, err)
	}
}

// Who may import, and where it is no question.
func TestWhoMayImportFromASandbox(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	both := func(what string, on *Store, from ImportFrom, code, path string, opts ...Option) {
		t.Helper()
		for how, err := range map[string]error{"preview": second(on.PreviewImportFrom(ctx, from, opts...)), "import": second(on.ImportFrom(ctx, from, opts...))} {
			if e := refusedWith(t, what+", "+how, err, code); e.Path != path {
				t.Errorf("%s, %s: at %q, want %q", what, how, e.Path, path)
			}
		}
	}
	here, server := ImportFrom{Sandbox: "second-approval"}, ImportFrom{Server: true}
	both("Ann", s, here, CodeForbidden, "/system/designers", As(sbAnn))
	both("an administrator who designs nothing", s, here, CodeForbidden, "/system/designers", As(Principal{ID: "root", Kind: ActorPerson, System: []string{GroupAdministrators}}))
	both("a sandbox that is not there", s, ImportFrom{Sandbox: "third"}, CodeUnknownSandbox, "/from_sandbox", As(sbDan))
	both("from the server on the server", s, server, CodeNotSupported, "/from_server", As(sbDan))
	both("from a sandbox in a sandbox", box, here, CodeNotSupported, "/from_sandbox", dan)
	both("Ann in the sandbox", box, server, CodeForbidden, "/system/designers", As(sbAnn))
	both("at another moment", s, here, CodeNotAllowed, "", As(sbDan), At(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)))
	none, err := Open(filepath.Join(t.TempDir(), "none.fado"), Options{Users: true, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer none.Close()
	both("a server that makes none", none, here, CodeNotSupported, "/from_sandbox", As(sbDan))
	// An agent that is a designer imports as a person does.
	agent := As(Principal{ID: "claude", Kind: ActorAgent, System: sbDan.System})
	p, err := s.PreviewImportFrom(ctx, here, agent)
	wantLines(t, "an agent", p, err)
}

// A sandbox made before the engine kept what each thing said goes by the
// versions, and one that did not hear what its server took says nothing
// twice.
func TestASandboxThatKnowsLess(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	for _, q := range []string{"UPDATE fado_sandbox_things SET mark = ''", "DELETE FROM fado_sandbox_things WHERE what = 'row'"} {
		if _, err := box.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	from := ImportFrom{Sandbox: "second-approval"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "a sandbox of before, as it was made", p, err)
	k.clock.days(1)
	must("Dan's page", second(box.Set(ctx, "Screen", "screen-1", Values{"heading": "Dan's"}, dan)))
	must("Dan's class", second(box.DefineClass(ctx, []byte(strings.Replace(acmeNote, `"variables"`, `"label": "Remarks", "variables"`, 1)), dan)))
	must("Dan's rates", second(box.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.4"}, {"currency": "CHF", "rate": "4.6"}}, dan)))
	must("Olga's table", second(s.DefineTable(ctx, []byte(strings.Replace(acmeVendors, `"name": "text"`, `"name": "text", "city": "text"`, 1)), As(sbOlga))))
	// Which of the two changed the rate of the euro nobody can say.
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "a sandbox of before", p, err,
		"class Note: version 3 *", "document Screen:screen-1: version 3 *", "rows Rates: changed +1 ~0 !1 -0 both")
	p, err = box.PreviewImportFrom(ctx, ImportFrom{Server: true}, dan)
	if err != nil || lineOf(t, p, thingTable, "Vendors").Taken != true {
		t.Errorf("what is newer on the server: %v, %v", importLines(p), err)
	}

	k.deaf = true
	p, err = s.ImportFrom(ctx, from, As(sbDan))
	wantLines(t, "an import the sandbox does not hear of", p, err,
		"class Note: version 3 *", "document Screen:screen-1: version 3 *")
	k.deaf = false
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "after it", p, err, "rows Rates: changed +1 ~0 !1 -0 both")
	// The next import says it again: what is the same on both sides is
	// remembered, and a change of Olga's to it is hers alone.
	if _, err = s.ImportFrom(ctx, from, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	must("Olga's class", second(s.DefineClass(ctx, []byte(strings.Replace(acmeNote, `"variables"`, `"label": "Memos", "variables"`, 1)), As(sbOlga))))
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "after a change of Olga's", p, err, "rows Rates: changed +1 ~0 !1 -0 both")
}

// The files of a page come with the page, and those of a page that is not
// taken stay where they are.
func TestAnImportBringsTheFilesOfWhatGoes(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	box, dan := boxOf(t, s, k)
	hash := map[string]string{}
	for _, id := range []string{"screen-2", "screen-3"} {
		f, err := box.PutBlob(ctx, id+".png", "image/png", strings.NewReader("the picture of "+id), dan)
		if err == nil {
			_, err = box.Create(ctx, "Screen", Values{"app": "Expenses", "heading": id, "picture": f}, dan, WithID(id))
		}
		if err != nil {
			t.Fatal(err)
		}
		hash[id] = fmt.Sprint(f["hash"])
	}
	there := func(id string) bool {
		t.Helper()
		_, ok, err := s.blobs.Stat(ctx, hash[id])
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if _, err := s.PreviewImportFrom(ctx, ImportFrom{Sandbox: "second-approval"}, As(sbDan)); err != nil || there("screen-2") {
		t.Errorf("the preview brought a file, or %v", err)
	}
	if _, err := s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval", Take: []string{"document:Screen:screen-2"}}, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	if !there("screen-2") || there("screen-3") {
		t.Errorf("the file of the page that went is here: %v, that of the other: %v", there("screen-2"), there("screen-3"))
	}
	logIsClean(t, s, "the server")
}

// The design records of an app go as its pages do; one the engine sent to
// review by itself is no change of anybody's.
func TestAnImportOfDesignRecords(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	note, err := s.Create(ctx, model.DesignRecordClass, Values{"app": "Expenses", "kind": "note", "heading": "The class Expense", "about": []any{"class:Expense"}}, As(sbDan))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, model.DesignRecordClass, note.ID, model.DesignConfirm, nil, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	box, dan := boxOf(t, s, k)
	k.clock.days(1)
	if _, err := box.DefineClass(ctx, []byte(strings.Replace(acmeExpense, `"title"`, `"label": "Expense claim", "title"`, 1)), dan); err != nil {
		t.Fatal(err)
	}
	if d, err := box.Get(ctx, model.DesignRecordClass, note.ID, dan); err != nil || d.State != model.DesignToReview {
		t.Fatalf("the record in the sandbox: %+v, %v", d, err)
	}
	why, err := box.Create(ctx, model.DesignRecordClass, Values{"app": "Expenses", "kind": "decision", "heading": "Why a claim", "about": []any{"class:Expense"}}, dan)
	if err != nil {
		t.Fatal(err)
	}
	from := ImportFrom{Sandbox: "second-approval"}
	want := []string{"class Expense: version 2 *", "document DesignRecord:" + why.ID + ": new 1 *"}
	p, err := s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "the list", p, err, want...)
	p, err = s.ImportFrom(ctx, from, As(sbDan))
	wantLines(t, "the import", p, err, want...)
	if d, err := s.Get(ctx, model.DesignRecordClass, why.ID, As(sbDan)); err != nil || d.Values["heading"] != "Why a claim" || d.State != model.DesignProposed {
		t.Errorf("the new record on the server: %+v, %v", d, err)
	}
	if d, err := s.Get(ctx, model.DesignRecordClass, note.ID, As(sbDan)); err != nil || d.State != model.DesignToReview {
		t.Errorf("the record about the class, on the server: %+v, %v", d, err)
	}
	p, err = s.PreviewImportFrom(ctx, from, As(sbDan))
	wantLines(t, "after the import", p, err)
}

// The rows an import changes move what follows the table, as rows typed
// in do.
func TestWhatFollowsATableFollowsAnImport(t *testing.T) {
	ctx := context.Background()
	s, k := serverOfAcme(t, 3)
	if _, err := s.DefineClass(ctx, []byte(`{"name": "Trip", "variables": {"cost": {"type": "int"},
  "rate": {"type": "decimal", "scale": 4, "formula": "LOOKUP(Rates, rate, currency = \"EUR\")", "mode": "triggered", "on": ["enter:asked", "table:Rates"]}},
 "states": {"initial": "asked", "list": ["asked"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), As(sbOlga)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(ctx, "Trip", Values{"cost": 10}, As(sbAnn), WithID("T-1")); err != nil {
		t.Fatal(err)
	}
	box, dan := boxOf(t, s, k)
	if _, err := box.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.4"}}, dan); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ImportFrom(ctx, ImportFrom{Sandbox: "second-approval"}, As(sbDan)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Drain(ctx, As(Principal{ID: "op", System: []string{GroupAdministrators}})); err != nil {
		t.Fatal(err)
	}
	if d, err := s.Get(ctx, "Trip", "T-1", As(sbAnn)); err != nil || fmt.Sprint(d.Values["rate"]) != "4.4000" {
		t.Errorf("the trip after the import: %+v, %v", d, err)
	}
	logIsClean(t, s, "the server")
}
