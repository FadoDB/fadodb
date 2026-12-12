package store

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// The expense of record 0116: Ann files expense EX-104, the print of
// catalogues by vendor V-12, with two papers. A Document belongs to an
// Expense or to a Vendor, in the role parent; a Journal entry names its
// Expense as parent and the Payment that pays it as paid_by; a Payment
// pays a list of Expenses; a Note may be about a document of any class.
const (
	relVendor = `{
 "name": "Vendor", "title": "name",
 "variables": {
   "name":   {"type": "text", "required": true},
   "papers": {"type": "array<text>"}
 },
 "states": {"initial": "known", "list": ["known", "filed"]},
 "transitions": [{"name": "file", "from": "known", "to": "filed"}],
 "rules": [{"on": "transition", "name": "file",
   "do": [{"action": "create", "class": "ExpenseDocument", "each": "papers", "as": "p",
           "values": {"parent": "REF()", "file_name": "p", "kind": "\"contract\""}}]}]
}`
	relExpense = `{
 "name": "Expense", "title": "what",
 "variables": {
   "what":      {"type": "text", "required": true},
   "vendor":    {"type": "ref", "class": "Vendor", "label": "Vendor"},
   "papers":    {"type": "array<text>"},
   "documents": {"label": "Documents", "mode": "live",
                 "formula": "QUERY(ExpenseDocument, {file_name, kind}, parent = REF(), {file_name})"}
 },
 "states": {"initial": "received", "list": ["received", "sent", "withdrawn"]},
 "transitions": [{"name": "send", "from": "received", "to": "sent"},
                 {"name": "withdraw", "from": ["received", "sent"], "to": "withdrawn"}],
 "rules": [{"on": "transition", "name": "send",
   "do": [{"action": "create", "class": "ExpenseDocument", "each": "papers", "as": "p",
           "values": {"parent": "REF()", "file_name": "p", "kind": "\"invoice\""}}]},
           {"on": "transition", "name": "withdraw",
   "do": [{"action": "transition", "class": "ExpenseDocument", "where": "parent = REF() AND kind <> THIS.what", "name": "withdraw"}]}]
}`
	relDocument = `{
 "name": "ExpenseDocument", "title": "file_name",
 "variables": {
   "parent":    {"type": "ref", "class": ["Expense", "Vendor"], "required": true, "label": "Belongs to"},
   "file_name": {"type": "text"},
   "kind":      {"type": "text"}
 },
 "states": {"initial": "new", "list": ["new", "read", "withdrawn"]},
 "transitions": [{"name": "read", "from": "new", "to": "read"},
                 {"name": "withdraw", "from": "new", "to": "withdrawn", "guard": "file_name <> \"locked.pdf\""}]
}`
	relPayment = `{
 "name": "Payment", "title": "number",
 "variables": {
   "number": {"type": "text"},
   "pays":   {"type": "array<ref>", "class": "Expense", "label": "Pays"}
 },
 "states": {"initial": "planned", "list": ["planned"]}
}`
	relJournal = `{
 "name": "JournalEntry",
 "variables": {
   "parent":  {"type": "ref", "class": "Expense"},
   "paid_by": {"type": "ref", "class": "Payment"}
 },
 "states": {"initial": "draft", "list": ["draft"]}
}`
	relNote = `{
 "name": "Note",
 "variables": {
   "about": {"type": "ref"},
   "text":  {"type": "text"}
 },
 "states": {"initial": "open", "list": ["open"]}
}`
)

func openRelations(t *testing.T) (*Store, string, context.Context) {
	t.Helper()
	s, path := openStore(t, Options{})
	ctx := context.Background()
	defs := [][]byte{[]byte(relVendor), []byte(relExpense), []byte(relDocument), []byte(relPayment), []byte(relJournal), []byte(relNote)}
	if _, err := s.defineOpenAll(ctx, defs, asSetup); err != nil {
		t.Fatal(err)
	}
	for _, d := range []struct {
		class, id string
		values    Values
	}{
		{"Vendor", "V-12", Values{"name": "Print House"}},
		{"Expense", "EX-104", Values{"what": "Catalogues", "vendor": "Vendor:V-12"}},
		{"Expense", "EX-105", Values{"what": "Posters", "vendor": "Vendor:V-12"}},
		{"Payment", "P-3", Values{"number": "P-3"}},
	} {
		if _, err := s.Create(ctx, d.class, d.values, asSetup, WithID(d.id)); err != nil {
			t.Fatalf("%s %s: %v", d.class, d.id, err)
		}
	}
	return s, path, ctx
}

// roleRefused holds a refusal of the code about the variable, whose
// message holds the words.
func roleRefused(t *testing.T, what string, err error, code, variable, words string) {
	t.Helper()
	e, ok := err.(*Error)
	if !ok || e.Code != code || e.Variable != variable || !strings.Contains(e.Message, words) {
		t.Errorf("%s: got %v, want %s about %s: ...%s...", what, err, code, variable, words)
	}
}

// A role is a pointer variable, and the document says which document
// plays it, by class and id. The class says which classes it accepts:
// one, a list, or any (ADR-0116, items 2 and 3).
func TestRelations_ARoleAcceptsItsClasses(t *testing.T) {
	s, _, ctx := openRelations(t)
	// D-1 belongs to an expense, D-7 to a vendor: one class, made by
	// documents of two.
	for _, d := range []struct{ id, parent string }{{"D-1", "Expense:EX-104"}, {"D-7", "Vendor:V-12"}} {
		doc, err := s.Create(ctx, "ExpenseDocument", Values{"parent": d.parent, "file_name": d.id + ".pdf"}, asSetup, WithID(d.id))
		if err != nil || doc.Values["parent"] != d.parent {
			t.Fatalf("%s belongs to %s: %v, %v", d.id, d.parent, doc, err)
		}
	}
	// A class the role does not take, in a create and in a set.
	_, err := s.Create(ctx, "ExpenseDocument", Values{"parent": "Payment:P-3"}, asSetup)
	roleRefused(t, "a document of a payment", err, CodeBadValue, "parent", "the ref points at Payment, not Expense or Vendor")
	_, err = s.Set(ctx, "ExpenseDocument", "D-1", Values{"parent": "Payment:P-3"}, asSetup)
	roleRefused(t, "D-1 moved to a payment", err, CodeBadValue, "parent", "the ref points at Payment, not Expense or Vendor")
	// The class in another case is kept as the role names it.
	doc, err := s.Create(ctx, "ExpenseDocument", Values{"parent": "vendor:V-12"}, asSetup, WithID("D-8"))
	if err != nil || doc.Values["parent"] != "Vendor:V-12" {
		t.Errorf("a pointer written vendor:V-12 is kept as %v (%v), want Vendor:V-12", doc.Values["parent"], err)
	}
	// A document that is not there, of a class the role takes.
	_, err = s.Create(ctx, "ExpenseDocument", Values{"parent": "Expense:EX-999"}, asSetup)
	roleRefused(t, "an expense that is not there", err, CodeUnknownDocument, "parent", "no document EX-999 of class Expense")
	// The role is required: no document without the one it names.
	_, err = s.Create(ctx, "ExpenseDocument", Values{"file_name": "loose.pdf"}, asSetup)
	roleRefused(t, "a document that names nothing", err, CodeRequired, "parent", "")

	// JE-9 names two documents of two classes, each in its own role.
	je, err := s.Create(ctx, "JournalEntry", Values{"parent": "Expense:EX-104", "paid_by": "Payment:P-3"}, asSetup, WithID("JE-9"))
	if err != nil || je.Values["parent"] != "Expense:EX-104" || je.Values["paid_by"] != "Payment:P-3" {
		t.Errorf("JE-9 = %v, %v", je, err)
	}

	// A role that names no class takes a document of any class that is
	// there, in the case its class is defined in.
	for _, about := range []string{"Vendor:V-12", "Payment:P-3", "expense:EX-104"} {
		note, err := s.Create(ctx, "Note", Values{"about": about}, asSetup)
		want := about
		if about == "expense:EX-104" {
			want = "Expense:EX-104"
		}
		if err != nil || note.Values["about"] != want {
			t.Errorf("a note about %s: %v (%v), want %s", about, note.Values["about"], err, want)
		}
	}
	_, err = s.Create(ctx, "Note", Values{"about": "Planet:Mars"}, asSetup)
	roleRefused(t, "a note about a class nobody defined", err, CodeUnknownDocument, "about", "no document Mars of class Planet")
	_, err = s.Create(ctx, "Note", Values{"about": "EX-104"}, asSetup)
	roleRefused(t, "a note about an id without its class", err, CodeBadValue, "about", `a ref as "Class:id"`)

	// The document named finds those that name it, by the class and the
	// role: D-1 of EX-104, and not D-7 or D-8 of the vendor.
	v, err := s.Live(ctx, "Expense", "EX-104", "documents", asSetup)
	if err != nil || ids(v) != "D-1" {
		t.Errorf("EX-104's documents are %q (%v), want D-1", ids(v), err)
	}
}

// A role may hold many documents: each pointer of the list is checked
// as a single pointer is (ADR-0116, item 4).
func TestRelations_ARoleOfMany(t *testing.T) {
	s, _, ctx := openRelations(t)
	doc, err := s.Create(ctx, "Payment", Values{"number": "P-4", "pays": []any{"Expense:EX-104", "expense:EX-105"}}, asSetup, WithID("P-4"))
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := doc.Values["pays"].([]any); len(got) != 2 || got[0] != "Expense:EX-104" || got[1] != "Expense:EX-105" {
		t.Errorf("P-4 pays %v, want both expenses as Expense:id", doc.Values["pays"])
	}
	_, err = s.Set(ctx, "Payment", "P-4", Values{"pays": []any{"Expense:EX-104", "Vendor:V-12"}}, asSetup)
	roleRefused(t, "a payment of a vendor", err, CodeBadValue, "pays[1]", "the ref points at Vendor, not Expense")
	_, err = s.Set(ctx, "Payment", "P-4", Values{"pays": []any{"Expense:EX-999"}}, asSetup)
	roleRefused(t, "a payment of an expense that is not there", err, CodeUnknownDocument, "pays[0]", "no document EX-999 of class Expense")
	// The definition of the expense lists the roles that name it.
	def, err := s.Definition(ctx, DefinitionClass, "Expense", 0)
	if err != nil {
		t.Fatal(err)
	}
	var by []string
	for _, p := range def.PointedAtBy {
		by = append(by, p.Class+"."+p.Variable)
	}
	if got := strings.Join(by, " "); got != "ExpenseDocument.parent Payment.pays JournalEntry.parent" {
		t.Errorf("Expense is pointed at by %s", got)
	}
}

// create makes the related document, and REF() gives it its maker in a
// role: the same class is made by documents of two classes (ADR-0116,
// item 5).
func TestRelations_CreateGivesTheMakerARole(t *testing.T) {
	s, _, ctx := openRelations(t)
	if _, err := s.Set(ctx, "Expense", "EX-104", Values{"papers": []any{"FV-88.pdf", "spec.pdf"}}, asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Expense", "EX-104", "send", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Set(ctx, "Vendor", "V-12", Values{"papers": []any{"contract.pdf"}}, asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Vendor", "V-12", "file", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	drained(t, s, ctx)
	docs, err := s.Query(ctx, Filter{Class: "ExpenseDocument"}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range docs {
		got = append(got, d.Values["file_name"].(string)+"@"+d.Values["parent"].(string))
	}
	sort.Strings(got)
	want := "FV-88.pdf@Expense:EX-104 contract.pdf@Vendor:V-12 spec.pdf@Expense:EX-104"
	if strings.Join(got, " ") != want {
		t.Errorf("the documents made are %s, want %s", strings.Join(got, " "), want)
	}
}

// The checks of a class (ADR-0116, item 18): a role names classes that
// are defined, and a create gives REF() only to a role that takes the
// class.
func TestRelations_TheChecksOfAClass(t *testing.T) {
	s, _, ctx := openRelations(t)
	for _, tc := range []struct {
		what, def, code, path, words string
	}{
		{"a create that gives a payment to a role of expenses and vendors", `{"name": "Payout", "variables": {"n": {"type": "text"}}, "states": {"initial": "a", "list": ["a", "b"]},
		  "transitions": [{"name": "go", "from": "a", "to": "b"}],
		  "rules": [{"on": "transition", "name": "go", "do": [{"action": "create", "class": "ExpenseDocument", "values": {"parent": "REF()"}}]}]}`,
			"type_mismatch", "/rules/0/do/0/values/parent", "the formula points at a document of Payout, and parent of ExpenseDocument takes one of Expense, Vendor"},
	} {
		_, err := s.defineOpen(ctx, []byte(tc.def), asSetup)
		if !findingHolds(err, tc.code, tc.path, tc.words) {
			t.Errorf("%s: %v; want %s at %s: %s", tc.what, err, tc.code, tc.path, tc.words)
		}
	}
	// A role that names a class nobody defined yet is taken: the class
	// may be defined next. Until then nothing can be set in it.
	if _, err := s.defineOpen(ctx, []byte(`{"name": "Remark", "variables": {"on": {"type": "ref", "class": ["Expense", "Invoce"]}}, "states": {"initial": "a", "list": ["a"]}}`), asSetup); err != nil {
		t.Fatal(err)
	}
	_, err := s.Create(ctx, "Remark", Values{"on": "Invoce:FV-1"}, asSetup)
	roleRefused(t, "a remark on a document of a class nobody defined", err, CodeUnknownDocument, "on", "no document FV-1 of class Invoce")
	// A role may name its own class the first time it is defined, and
	// two classes defined in one call may name each other.
	if _, err := s.defineOpen(ctx, []byte(`{"name": "Task", "variables": {"after": {"type": "ref", "class": "Task"}}, "states": {"initial": "a", "list": ["a"]}}`), asSetup); err != nil {
		t.Errorf("a class whose role names itself: %v", err)
	}
	pair := [][]byte{
		[]byte(`{"name": "Trip", "variables": {"advance": {"type": "ref", "class": "Advance"}}, "states": {"initial": "a", "list": ["a"]}}`),
		[]byte(`{"name": "Advance", "variables": {"trip": {"type": "ref", "class": "Trip"}}, "states": {"initial": "a", "list": ["a"]}}`),
	}
	if _, err := s.defineOpenAll(ctx, pair, asSetup); err != nil {
		t.Errorf("two classes that name each other, in one call: %v", err)
	}
}

// findingHolds says whether a refusal of a definition has a finding of the code
// at the path, whose message holds the words.
func findingHolds(err error, code, path, words string) bool {
	diags, ok := err.(model.Diagnostics)
	if !ok {
		return false
	}
	for _, d := range diags {
		if d.Code == code && d.Path == path && strings.Contains(d.Message, words) {
			return true
		}
	}
	return false
}

// A role widened to more classes keeps the documents it has, and the
// roles work the same after the database is opened again (ADR-0116,
// item 3).
func TestRelations_WidenedAndReopened(t *testing.T) {
	s, path, ctx := openRelations(t)
	if _, err := s.Create(ctx, "JournalEntry", Values{"parent": "Expense:EX-104"}, asSetup, WithID("JE-9")); err != nil {
		t.Fatal(err)
	}
	// A journal entry may now also belong to a vendor.
	widened := strings.Replace(relJournal, `"parent":  {"type": "ref", "class": "Expense"}`, `"parent":  {"type": "ref", "class": ["Expense", "Vendor"]}`, 1)
	if widened == relJournal {
		t.Fatal("the test no longer finds the role it widens")
	}
	if _, err := s.defineOpen(ctx, []byte(widened), asSetup); err != nil {
		t.Fatalf("a role widened while a document holds it: %v", err)
	}
	if _, err := s.Create(ctx, "JournalEntry", Values{"parent": "Vendor:V-12"}, asSetup, WithID("JE-10")); err != nil {
		t.Errorf("a journal entry of a vendor after the widening: %v", err)
	}
	// Narrowed again to vendors alone: the document of an expense keeps
	// what it holds, and a new one is checked by the new rule.
	narrowed := strings.Replace(relJournal, `"parent":  {"type": "ref", "class": "Expense"}`, `"parent":  {"type": "ref", "class": "Vendor"}`, 1)
	if _, err := s.defineOpen(ctx, []byte(narrowed), asSetup); err != nil {
		t.Fatalf("a role narrowed while a document holds another class: %v", err)
	}
	if doc, err := s.Get(ctx, "JournalEntry", "JE-9", asSetup); err != nil || doc.Values["parent"] != "Expense:EX-104" {
		t.Errorf("JE-9 after the narrowing = %v, %v", doc, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	_, err = s.Create(ctx, "JournalEntry", Values{"parent": "Expense:EX-105"}, asSetup)
	roleRefused(t, "after the reopening, an expense in a role of vendors", err, CodeBadValue, "parent", "the ref points at Expense, not Vendor")
	if _, err := s.Create(ctx, "ExpenseDocument", Values{"parent": "Vendor:V-12"}, asSetup); err != nil {
		t.Errorf("after the reopening, a document of a vendor: %v", err)
	}
	if _, err := s.Create(ctx, "Payment", Values{"pays": []any{"Expense:EX-105"}}, asSetup); err != nil {
		t.Errorf("after the reopening, a payment of an expense: %v", err)
	}
	if _, err := s.Create(ctx, "Note", Values{"about": "JournalEntry:JE-9"}, asSetup); err != nil {
		t.Errorf("after the reopening, a note about a journal entry: %v", err)
	}
	// The where of a rule is kept across the reopening.
	if _, err := s.Create(ctx, "ExpenseDocument", Values{"parent": "Expense:EX-105", "kind": "invoice"}, asSetup, WithID("D-20")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Transition(ctx, "Expense", "EX-105", "withdraw", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	drained(t, s, ctx)
	if doc, err := s.Get(ctx, "ExpenseDocument", "D-20", asSetup); err != nil || doc.State != "withdrawn" {
		t.Errorf("after the reopening, D-20 of a withdrawn expense is %v (%v)", doc.State, err)
	}
}

// One move for many (ADR-0116, items 6, 8 and 14): Ann withdraws
// EX-104, and the documents that name it in the role parent, in a state
// withdraw leaves, are withdrawn after the commit, each by itself. One
// whose guard refuses stays, and the refusal is in EX-104's history; one
// in a state withdraw does not leave is not touched; a document of the
// vendor, or of another expense, is not found.
func TestRelations_OneMoveForMany(t *testing.T) {
	s, _, ctx := openRelations(t)
	for _, d := range []struct {
		id, parent, file, kind string
	}{
		{"D-1", "Expense:EX-104", "FV-88.pdf", "invoice"},
		{"D-2", "Expense:EX-104", "locked.pdf", "invoice"},
		{"D-3", "Expense:EX-104", "seen.pdf", "invoice"},
		{"D-4", "Expense:EX-104", "list.pdf", "Catalogues"},
		{"D-7", "Vendor:V-12", "contract.pdf", "contract"},
		{"D-9", "Expense:EX-105", "FV-89.pdf", "invoice"},
	} {
		if _, err := s.Create(ctx, "ExpenseDocument", Values{"parent": d.parent, "file_name": d.file, "kind": d.kind}, asSetup, WithID(d.id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Transition(ctx, "ExpenseDocument", "D-3", "read", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	// The preview says which documents would be moved, and moves none.
	pv, err := s.Preview(ctx, "Expense", "EX-104", nil, "withdraw", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	var would []string
	for _, r := range pv.Rules {
		for _, a := range r.Actions {
			would = append(would, a.Args["id"].(string))
		}
	}
	if got := strings.Join(would, " "); got != "D-1 D-2" {
		t.Errorf("the preview would move %s, want D-1 D-2", got)
	}
	if _, err := s.Transition(ctx, "Expense", "EX-104", "withdraw", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	drained(t, s, ctx)
	for id, want := range map[string]string{"D-1": "withdrawn", "D-2": "new", "D-3": "read", "D-4": "new", "D-7": "new", "D-9": "new"} {
		doc, err := s.Get(ctx, "ExpenseDocument", id, asSetup)
		if err != nil || doc.State != want {
			t.Errorf("%s is %v (%v), want %s", id, doc.State, err, want)
		}
	}
	// D-1's move names the move that caused it: EX-104's withdraw.
	events, err := s.Events(ctx, "Expense", "EX-104", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	var cause string
	var outcomes []string
	for _, e := range events {
		switch e.Kind {
		case EventTransition:
			if e.Name == "withdraw" {
				cause = e.ID
			}
		case EventActionRun, EventActionFailed:
			outcomes = append(outcomes, e.Kind+" "+e.Code)
		}
	}
	if got := strings.Join(outcomes, ", "); got != "action_run , action_failed guard_false" {
		t.Errorf("EX-104's history tells %q, want one move done and one refused by its guard", got)
	}
	moved, err := s.Events(ctx, "ExpenseDocument", "D-1", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	last := moved[len(moved)-1]
	if last.Kind != EventTransition || last.Name != "withdraw" || last.CauseEventID != cause || cause == "" {
		t.Errorf("D-1's last event is %s %s caused by %q, want withdraw caused by EX-104's withdraw %q", last.Kind, last.Name, last.CauseEventID, cause)
	}
	// The outbox row of the refusal names the document it could not move.
	rows, err := s.Outbox(ctx, OutboxFilter{}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		if r.Status == ActionDead && !strings.Contains(string(r.Args), `"id":"D-2"`) {
			t.Errorf("the refused move is about %s, want D-2", r.Args)
		}
	}
}

// The checks of a where (ADR-0116, item 18): not with an id, over the
// variables of the class it moves, and a role compared with REF() takes
// the class whose rule runs.
func TestRelations_TheChecksOfAWhere(t *testing.T) {
	s, _, ctx := openRelations(t)
	payout := func(do string) string {
		return `{"name": "Payout", "variables": {"n": {"type": "text"}}, "states": {"initial": "a", "list": ["a", "b"]},
		  "transitions": [{"name": "go", "from": "a", "to": "b"}],
		  "rules": [{"on": "transition", "name": "go", "do": [` + do + `]}]}`
	}
	for _, tc := range []struct {
		what, do, code, path, words string
	}{
		{"an id and a where", `{"action": "transition", "class": "ExpenseDocument", "id": "n", "where": "parent = REF()", "name": "read"}`,
			"not_allowed", "/rules/0/do/0/where", "not both"},
		{"a role that never names a payout", `{"action": "transition", "class": "ExpenseDocument", "where": "parent = REF()", "name": "read"}`,
			"type_mismatch", "/rules/0/do/0/where", "parent of ExpenseDocument takes one of Expense, Vendor, so it never names a document of Payout"},
		{"a variable the class has not", `{"action": "transition", "class": "ExpenseDocument", "where": "owner = THIS.n", "name": "read"}`,
			"", "/rules/0/do/0/where", "owner"},
	} {
		_, err := s.defineOpen(ctx, []byte(payout(tc.do)), asSetup)
		diags, _ := err.(model.Diagnostics)
		found := false
		for _, d := range diags {
			found = found || (tc.code == "" || d.Code == tc.code) && d.Path == tc.path && strings.Contains(d.Message, tc.words)
		}
		if !found {
			t.Errorf("%s: %v; want %s at %s: %s", tc.what, err, tc.code, tc.path, tc.words)
		}
	}
}

// A guard that looks into another class (ADR-0116, item 7): EX-104 is
// described once one invoice of its own is read. The guard reads the
// documents inside the commit of the move, and nothing is written for
// it: what it saw is worked out again from the history when it is
// asked, as lineage works out a kept value (ADR-0099).
func TestRelations_AGuardLooksIntoAnotherClass(t *testing.T) {
	s, _, ctx := openRelations(t)
	described := strings.Replace(relExpense, `"list": ["received", "sent", "withdrawn"]},`, `"list": ["received", "sent", "withdrawn", "described"]},`, 1)
	described = strings.Replace(described, `"transitions": [`, `"transitions": [{"name": "describe", "from": "received", "to": "described",
	  "guard": "LOOKUP(ExpenseDocument, COUNT(id), parent = REF() AND kind = \"invoice\" AND state = \"read\") = 1"},`, 1)
	if _, err := s.defineOpen(ctx, []byte(described), asSetup); err != nil {
		t.Fatalf("a guard that looks into another class is refused: %v", err)
	}
	for _, d := range []struct{ id, parent string }{{"D-1", "Expense:EX-104"}, {"D-2", "Expense:EX-104"}, {"D-9", "Expense:EX-105"}} {
		if _, err := s.Create(ctx, "ExpenseDocument", Values{"parent": d.parent, "file_name": d.id + ".pdf", "kind": "invoice"}, asSetup, WithID(d.id)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Transition(ctx, "ExpenseDocument", "D-9", "read", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	// EX-105's invoice is read, none of EX-104's: the guard says no.
	_, err := s.Transition(ctx, "Expense", "EX-104", "describe", nil, asSetup)
	if e, ok := err.(*Error); !ok || e.Code != CodeGuardFalse {
		t.Fatalf("describe with no invoice of its own read: %v, want guard_false", err)
	}
	if _, err := s.Transition(ctx, "ExpenseDocument", "D-1", "read", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	pv, err := s.Preview(ctx, "Expense", "EX-104", nil, "describe", asSetup)
	if err != nil || len(pv.Errors) > 0 || pv.Document.State != "described" {
		t.Fatalf("the preview of describe: %+v, %v", pv, err)
	}
	moved, err := s.Transition(ctx, "Expense", "EX-104", "describe", nil, asSetup)
	if err != nil {
		t.Fatalf("describe with D-1 read: %v", err)
	}
	// After the move, D-2 is read too: the guard would now see two.
	if _, err := s.Transition(ctx, "ExpenseDocument", "D-2", "read", nil, asSetup); err != nil {
		t.Fatal(err)
	}

	l, err := s.GuardLineage(ctx, "Expense", "EX-104", LineageAsk{}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	if l.Kind != LineageGuard || l.Transition != "describe" || l.Version != moved.Version || l.Since == nil || l.Since.Name != "describe" {
		t.Errorf("the guard of the move: kind %s, transition %s, version %d (moved to %d), since %+v", l.Kind, l.Transition, l.Version, moved.Version, l.Since)
	}
	if l.AddsUp == nil || !*l.AddsUp || len(l.Lookups) != 1 {
		t.Fatalf("what the guard saw does not add up: %+v", l)
	}
	saw := l.Lookups[0]
	if saw.Class != "ExpenseDocument" || saw.Count != 1 || len(saw.Parts) != 1 || saw.Parts[0].ID != "D-1" {
		t.Errorf("the guard saw %+v, want D-1 alone", saw)
	}
	if fmt.Sprint(saw.Now) != "2" {
		t.Errorf("the lookup now gives %v, want 2", saw.Now)
	}

	// A version no move made has no guard to ask about.
	_, err = s.GuardLineage(ctx, "Expense", "EX-104", LineageAsk{Version: 1}, asSetup)
	if e, ok := err.(*Error); !ok || e.Code != CodeBadValue {
		t.Errorf("the guard of version 1: %v, want bad_value", err)
	}
	// A move with no guard asked nothing.
	sent, err := s.Transition(ctx, "Expense", "EX-105", "send", nil, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	drained(t, s, ctx)
	if l, err := s.GuardLineage(ctx, "Expense", "EX-105", LineageAsk{Version: sent.Version}, asSetup); err != nil || l.Formula != "" || len(l.Lookups) != 0 || l.Transition != "send" {
		t.Errorf("a move with no guard: %+v, %v", l, err)
	}
}

// The checks of a guard that looks into another class (ADR-0116, items
// 7 and 18): on a transition with a name, and a role compared with REF()
// takes the class whose guard it is.
func TestRelations_TheChecksOfAGuard(t *testing.T) {
	s, _, ctx := openRelations(t)
	payout := func(transition string) string {
		return `{"name": "Payout", "variables": {"n": {"type": "text"}}, "states": {"initial": "a", "list": ["a", "b"]},
		  "transitions": [` + transition + `]}`
	}
	for _, tc := range []struct {
		what, transition, code, words string
	}{
		{"a role that never names a payout", `{"name": "go", "from": "a", "to": "b", "guard": "LOOKUP(ExpenseDocument, COUNT(id), parent = REF()) > 0"}`,
			"type_mismatch", "parent of ExpenseDocument takes one of Expense, Vendor, so it never names a document of Payout"},
		{"a transition without a name", `{"from": "a", "to": "b", "guard": "LOOKUP(Note, COUNT(id), about = REF()) > 0"}`,
			"missing", "every transition has a name"},
	} {
		_, err := s.defineOpen(ctx, []byte(payout(tc.transition)), asSetup)
		diags, _ := err.(model.Diagnostics)
		found := false
		for _, d := range diags {
			found = found || d.Code == tc.code && strings.HasPrefix(d.Path, "/transitions/0/") && strings.Contains(d.Message, tc.words)
		}
		if !found {
			t.Errorf("%s: %v; want %s at the guard: %s", tc.what, err, tc.code, tc.words)
		}
	}
	// A role of any class may name a payout.
	if _, err := s.defineOpen(ctx, []byte(payout(`{"name": "go", "from": "a", "to": "b", "guard": "LOOKUP(Note, COUNT(id), about = REF()) > 0"}`)), asSetup); err != nil {
		t.Errorf("a guard over a role of any class: %v", err)
	}
}

// Documents move the document they name (ADR-0116, items 9, 10 and 13):
// an expense is described by itself once it has papers and every one
// of them is read. Its automatic transition names what it does; the
// engine checks it after each commit of a paper that names it, before
// and after a change of its role, and after a paper is deleted.
func TestRelations_PapersMoveTheirExpense(t *testing.T) {
	s, path, ctx := openRelations(t)
	auto := strings.Replace(relExpense, `"list": ["received", "sent", "withdrawn"]},`, `"list": ["received", "sent", "withdrawn", "described"]},`, 1)
	auto = strings.Replace(auto, `"transitions": [`, `"transitions": [{"name": "papers_complete", "from": "received", "to": "described", "automatic": true,
	  "guard": "LOOKUP(ExpenseDocument, COUNT(id), parent = REF()) > 0 AND LOOKUP(ExpenseDocument, COUNT(id), parent = REF() AND state <> \"read\") = 0"},`, 1)
	if _, err := s.defineOpen(ctx, []byte(auto), asSetup); err != nil {
		t.Fatalf("an automatic transition that looks at the papers: %v", err)
	}
	for _, id := range []string{"EX-106", "EX-107"} {
		if _, err := s.Create(ctx, "Expense", Values{"what": id}, asSetup, WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	paper := func(id, parent string) {
		t.Helper()
		if _, err := s.Create(ctx, "ExpenseDocument", Values{"parent": parent, "file_name": id + ".pdf", "kind": "invoice"}, asSetup, WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	read := func(id string) {
		t.Helper()
		if _, err := s.Transition(ctx, "ExpenseDocument", id, "read", nil, asSetup); err != nil {
			t.Fatal(err)
		}
	}
	stateOf := func(id string) string {
		t.Helper()
		drained(t, s, ctx)
		doc, err := s.Get(ctx, "Expense", id, asSetup)
		if err != nil {
			t.Fatal(err)
		}
		return doc.State
	}

	paper("D-1", "Expense:EX-104")
	paper("D-2", "Expense:EX-104")
	read("D-1")
	if got := stateOf("EX-104"); got != "received" {
		t.Errorf("EX-104 with one paper of two read is %s, want received", got)
	}
	read("D-2")
	if got := stateOf("EX-104"); got != "described" {
		t.Fatalf("EX-104 with both papers read is %s, want described", got)
	}
	// The move names itself and the move that set it off: D-2's read.
	read2, err := s.Events(ctx, "ExpenseDocument", "D-2", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	events, err := s.Events(ctx, "Expense", "EX-104", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Kind != EventTransition || last.Name != "papers_complete" || last.CauseEventID != read2[len(read2)-1].ID {
		t.Errorf("EX-104's move is %s %s caused by %q, want papers_complete caused by D-2's read %q", last.Kind, last.Name, last.CauseEventID, read2[len(read2)-1].ID)
	}

	// Nobody takes it by name.
	_, err = s.Transition(ctx, "Expense", "EX-105", "papers_complete", nil, asSetup)
	if e, ok := err.(*Error); !ok || e.Code != CodeForbidden {
		t.Errorf("papers_complete taken by name: %v, want forbidden", err)
	}

	// A role changes (item 13): D-9 leaves EX-105 for EX-106. EX-105 has
	// its read paper alone and is described; EX-106 has an unread one.
	paper("D-9", "Expense:EX-105")
	paper("D-10", "Expense:EX-105")
	read("D-10")
	if _, err := s.Set(ctx, "ExpenseDocument", "D-9", Values{"parent": "Expense:EX-106"}, asSetup); err != nil {
		t.Fatal(err)
	}
	if got, other := stateOf("EX-105"), stateOf("EX-106"); got != "described" || other != "received" {
		t.Errorf("after D-9 moved over: EX-105 is %s and EX-106 %s, want described and received", got, other)
	}

	// A paper is deleted: EX-107's unread one goes, its read one stays.
	paper("D-11", "Expense:EX-107")
	paper("D-12", "Expense:EX-107")
	read("D-12")
	if err := s.Delete(ctx, "ExpenseDocument", "D-11", asSetup); err != nil {
		t.Fatal(err)
	}
	if got := stateOf("EX-107"); got != "described" {
		t.Errorf("EX-107 after its unread paper is deleted is %s, want described", got)
	}

	// Closed and opened again, the stored class still watches its papers.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.Create(ctx, "Expense", Values{"what": "Banners"}, asSetup, WithID("EX-108")); err != nil {
		t.Fatal(err)
	}
	paper("D-13", "Expense:EX-108")
	read("D-13")
	if got := stateOf("EX-108"); got != "described" {
		t.Errorf("after the reopening, EX-108 with its paper read is %s, want described", got)
	}
}

// The checks of an automatic transition (ADR-0116, item 9): it has a
// name and a guard, and nobody's line under access takes it.
func TestRelations_TheChecksOfAnAutomaticTransition(t *testing.T) {
	s, _, ctx := openRelations(t)
	payout := func(transition, access string) string {
		return `{"name": "Payout", "variables": {"n": {"type": "text"}}, "states": {"initial": "a", "list": ["a", "b"]},
		  "transitions": [` + transition + `]` + access + `}`
	}
	for _, tc := range []struct {
		what, transition, access, code, path string
	}{
		{"no name", `{"from": "a", "to": "b", "automatic": true, "guard": "n <> \"\""}`, "", "missing", "/transitions/0/name"},
		{"no guard", `{"name": "go", "from": "a", "to": "b", "automatic": true}`, "", "missing", "/transitions/0/guard"},
		{"a line under access", `{"name": "go", "from": "a", "to": "b", "automatic": true, "guard": "n <> \"\""}`,
			`, "access": {"transition": {"go": "TRUE"}}`, "not_allowed", "/access/transition/go"},
	} {
		_, err := s.defineOpen(ctx, []byte(payout(tc.transition, tc.access)), asSetup)
		diags, _ := err.(model.Diagnostics)
		found := false
		for _, d := range diags {
			found = found || d.Code == tc.code && d.Path == tc.path
		}
		if !found {
			t.Errorf("%s: %v; want %s at %s", tc.what, err, tc.code, tc.path)
		}
	}
	if _, err := s.defineOpen(ctx, []byte(payout(`{"name": "go", "from": "a", "to": "b", "automatic": true, "guard": "n <> \"\""}`, `, "access": {"transition": {"go": "FALSE"}}`)), asSetup); err != nil {
		t.Errorf("an automatic transition whose line is FALSE: %v", err)
	}
}

// Every transition has a name (ADR-0116, items 9 and 19). A class with
// a transition without one is refused. A class a database holds stored
// before this was so keeps running as it was written; defined again, the
// engine names each such transition from its states, marks it automatic,
// since the engine took it by itself, says so in a note, and keeps the
// name in the definition it stores.
func TestRelations_EveryTransitionHasAName(t *testing.T) {
	s, path, ctx := openRelations(t)
	leave := func(more string) string {
		return `{"name": "Leave", "variables": {"days": {"type": "number"}` + more + `},
		  "states": {"initial": "draft", "list": ["draft", "filed", "approved"]},
		  "transitions": [%s, {"name": "approve", "from": "filed", "to": "approved"}]}`
	}
	nameless := `{"from": "draft", "to": "filed", "guard": "days > 0"}`

	// A new class: refused, at the name.
	_, err := s.defineOpen(ctx, []byte(fmt.Sprintf(leave(""), nameless)), asSetup)
	diags, _ := err.(model.Diagnostics)
	if len(diags) != 1 || diags[0].Code != model.CodeMissing || diags[0].Path != "/transitions/0/name" || !strings.Contains(diags[0].Message, "every transition has a name") {
		t.Fatalf("a new class with a transition without a name: %v", err)
	}

	// A class stored by an earlier engine with one: it still runs.
	s = storedBefore(t, s, path, Options{Now: (&clock{now: start}).Now}, fmt.Sprintf(leave(""), nameless),
		`{"from": "draft"`, `{"name": "draft_to_filed", "automatic": true, "from": "draft"`)
	doc, err := s.Create(ctx, "Leave", Values{"days": 3}, asSetup, WithID("L-1"))
	if err != nil || doc.State != "filed" {
		t.Fatalf("the stored class moves by its transition without a name: %+v %v", doc, err)
	}
	if events, _ := s.Events(ctx, "Leave", "L-1", asSetup); events[len(events)-1].Name != "" {
		t.Errorf("before it is defined again, its move has no name: %+v", events[len(events)-1])
	}

	// Defined again, with a second transition without a name: the class
	// was stored with one, so the engine names both.
	if _, err := s.defineOpen(ctx, []byte(fmt.Sprintf(leave(""), nameless+`, {"from": "filed", "to": "draft", "guard": "days = 0"}`)), asSetup); err != nil {
		t.Fatalf("the stored class defined again: %v", err)
	}
	cls, ok := s.Class("Leave")
	if !ok {
		t.Fatal("no class Leave")
	}
	var got []string
	for _, tr := range cls.Transitions {
		got = append(got, fmt.Sprintf("%s:%v", tr.Name, tr.Automatic))
	}
	if strings.Join(got, " ") != "draft_to_filed:true filed_to_draft:true approve:false" {
		t.Errorf("the transitions after it is defined again: %v", got)
	}
	named := 0
	for _, n := range cls.Notes {
		if n.Code == model.CodeNamed {
			named++
		}
	}
	if named != 2 {
		t.Errorf("the notes of the names: %v", cls.Notes)
	}
	def, err := s.Definition(ctx, DefinitionClass, "Leave", 0)
	if err != nil || !strings.Contains(string(def.Definition), `{"name":"draft_to_filed","automatic":true,"from":"draft"`) {
		t.Errorf("the stored definition keeps the name: %s %v", def.Definition, err)
	}

	// Now every transition of it has a name: one without is refused.
	_, err = s.defineOpen(ctx, []byte(fmt.Sprintf(leave(`, "note": {"type": "text"}`), `{"name": "draft_to_filed", "automatic": true, "from": "draft", "to": "filed", "guard": "days > 0"}, {"from": "filed", "to": "draft", "guard": "days = 0"}`)), asSetup)
	if diags, _ := err.(model.Diagnostics); len(diags) != 1 || diags[0].Code != model.CodeMissing {
		t.Errorf("a transition without a name in a class that has none left: %v", err)
	}

	// Its moves carry the name, after a reopening too.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err = Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.Create(ctx, "Leave", Values{"days": 2}, asSetup, WithID("L-2")); err != nil {
		t.Fatal(err)
	}
	if events, _ := s.Events(ctx, "Leave", "L-2", asSetup); events[len(events)-1].Name != "draft_to_filed" {
		t.Errorf("after it is defined again, its move is named: %+v", events[len(events)-1])
	}
}
