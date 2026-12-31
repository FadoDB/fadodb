package store

import (
	"bytes"
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/internal/model"
)

// The case of ADR-0114: the app Purchases and its class PurchaseRequest.
// Dan and Olga are designers, Dan's Claude acts with Dan's groups, Ann
// files requests and Bob approves them.
var (
	desDan    = Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}}
	desClaude = Principal{ID: "dans-claude", Kind: ActorAgent, System: []string{GroupDesigners}}
	desOlga   = Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupDesigners}}
	desAnn    = Principal{ID: "ann", Kind: ActorPerson}
)

const desApp = `{"name": "Purchases", "label": "Purchases"}`

// desRequest is PurchaseRequest at its version 1, with who may approve
// as access said it then; desRequestWith gives approve another line.
var desRequest = desRequestWith(`USER() = \"bob\"`, "")

func desRequestWith(approve, extra string) string {
	return `{"name": "PurchaseRequest", "app": "Purchases",
  "variables": {"amount": {"type": "number"}, "item": {"type": "text"}` + extra + `},
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved"]},
  "transitions": [
    {"name": "submit", "from": "draft", "to": "submitted"},
    {"name": "approve", "from": "submitted", "to": "approved"}
  ],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE",
    "transition": {"approve": "` + approve + ` AND CREATEDBY() <> USER()"}}}`
}

func desStore(t *testing.T) *Store {
	t.Helper()
	s, _ := openStore(t, Options{})
	if _, err := s.DefineApp(context.Background(), []byte(desApp), asSetup); err != nil {
		t.Fatal(err)
	}
	return s
}

func desRecord(t *testing.T, s *Store, by Principal, values Values) *Document {
	t.Helper()
	d, err := s.Create(context.Background(), model.DesignRecordClass, values, As(by))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func desGet(t *testing.T, s *Store, id string) *Document {
	t.Helper()
	d, err := s.Get(context.Background(), model.DesignRecordClass, id, As(desDan))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func desMove(t *testing.T, s *Store, by Principal, id, name string) *Document {
	t.Helper()
	d, err := s.Transition(context.Background(), model.DesignRecordClass, id, name, nil, As(by))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func texts(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			out = append(out, fmt.Sprint(e))
		}
	case []string:
		out = x
	}
	return out
}

// TestTheCaseOfADR0114 plays the case of the record, step by step.
func TestTheCaseOfADR0114(t *testing.T) {
	ctx := context.Background()
	s := desStore(t)

	// The engine brings the class, in the app System, defined by fadodb.
	cls, ok := s.Class(model.DesignRecordClass)
	if !ok || cls.App != model.SystemApp {
		t.Fatalf("the class is %v in app %q", ok, cls.App)
	}
	if defs, err := s.Definitions(ctx, DefinitionClass, model.DesignRecordClass); err != nil || len(defs) != 1 || defs[0].Defined.By != "fadodb" {
		t.Fatalf("defined %+v, %v", defs, err)
	}

	// 1. Claude writes the plan and the decision.
	plan := desRecord(t, s, desClaude, Values{"app": "Purchases", "kind": "plan", "heading": "The plan of Purchases",
		"text": "Ann files a request, Bob approves it.", "about": []any{"app:Purchases"}, "source": "conversation 7"})
	decision := desRecord(t, s, desClaude, Values{"app": "Purchases", "kind": "decision", "heading": "Bob approves",
		"text": "Ann cannot approve her own request.", "reason": "four eyes on every purchase",
		"about": []any{"class:PurchaseRequest/transitions/approve"}})
	if plan.State != model.DesignProposed || decision.State != model.DesignProposed {
		t.Fatalf("states %s, %s", plan.State, decision.State)
	}
	// Claude corrects the words of its own record while nobody has
	// confirmed it; a record Dan wrote it does not change (ADR-0121,
	// item 11).
	if _, err := s.Set(ctx, model.DesignRecordClass, decision.ID, Values{"text": "Ann never approves her own request."}, As(desClaude)); err != nil {
		t.Fatalf("Claude corrected its own proposal: %v", err)
	}
	dans := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": "Bob's deputy"})
	if _, err := s.Set(ctx, model.DesignRecordClass, dans.ID, Values{"text": "Olga."}, As(desClaude)); code(err) != CodeForbidden {
		t.Fatalf("Claude changed Dan's record: %v", err)
	}
	desMove(t, s, desDan, dans.ID, model.DesignWithdraw)

	// 2. Claude cannot confirm: only a person does. Dan does.
	if _, err := s.Transition(ctx, model.DesignRecordClass, decision.ID, model.DesignConfirm, nil, As(desClaude)); code(err) != CodeForbidden {
		t.Fatalf("Claude confirmed: %v", err)
	}
	if _, err := s.Transition(ctx, model.DesignRecordClass, decision.ID, model.DesignConfirm, Values{"confirmed_by": "ann"}, As(desDan)); err == nil {
		t.Fatal("confirmed_by was written by hand")
	}
	got := desMove(t, s, desDan, decision.ID, model.DesignConfirm)
	if got.State != model.DesignConfirmed || got.Values["confirmed_by"] != "dan" {
		t.Fatalf("confirmed: %s by %v", got.State, got.Values["confirmed_by"])
	}
	desMove(t, s, desDan, plan.ID, model.DesignConfirm)
	// Nobody takes review, and nobody deletes a record.
	if _, err := s.Transition(ctx, model.DesignRecordClass, decision.ID, model.DesignReview, nil, As(desDan)); code(err) != CodeForbidden {
		t.Fatalf("Dan took review: %v", err)
	}
	if err := s.Delete(ctx, model.DesignRecordClass, decision.ID, As(desDan)); code(err) != CodeForbidden {
		t.Fatalf("Dan deleted: %v", err)
	}
	// A confirmed record is not changed: it is revised first.
	if _, err := s.Set(ctx, model.DesignRecordClass, decision.ID, Values{"text": "x"}, As(desDan)); code(err) != CodeForbidden {
		t.Fatalf("a confirmed record changed: %v", err)
	}
	// Ann is no designer, and sees no record.
	if _, err := s.Get(ctx, model.DesignRecordClass, decision.ID, As(desAnn)); code(err) != CodeUnknownDocument {
		t.Fatalf("Ann read a record: %v", err)
	}

	// 3. Claude builds PurchaseRequest: the class joins the app, and the
	// plan, about the app, goes to review; the decision does not, since
	// there was no version of the class to compare with.
	if _, err := s.DefineClass(ctx, []byte(desRequest), As(desClaude)); err != nil {
		t.Fatal(err)
	}
	if got := desGet(t, s, plan.ID); got.State != model.DesignToReview ||
		!reflect.DeepEqual(texts(got.Values["changes"]), []string{"app:Purchases: class PurchaseRequest joined, version 1"}) {
		t.Fatalf("the plan: %s %v", got.State, got.Values["changes"])
	}
	if got := desGet(t, s, decision.ID); got.State != model.DesignConfirmed {
		t.Fatalf("the decision: %s", got.State)
	}
	desMove(t, s, desDan, plan.ID, model.DesignConfirm)

	// A version that changes another transition leaves the decision.
	if _, err := s.DefineClass(ctx, []byte(desRequestWith(`USER() = \"bob\"`, `, "note": {"type": "text"}`)), As(desOlga)); err != nil {
		t.Fatal(err)
	}
	if got := desGet(t, s, decision.ID); got.State != model.DesignConfirmed {
		t.Fatalf("the decision went to review for another part: %s %v", got.State, got.Values["changes"])
	}

	// 4. Olga changes who may approve, version 3: in the same commit the
	// decision goes to review, by the engine, and says why.
	if _, err := s.DefineClass(ctx, []byte(desRequestWith(`(USER() = \"bob\" OR USER() = \"olga\")`, `, "note": {"type": "text"}`)), As(desOlga)); err != nil {
		t.Fatal(err)
	}
	got = desGet(t, s, decision.ID)
	if got.State != model.DesignToReview || got.StateEnteredBy != "fadodb" ||
		!reflect.DeepEqual(texts(got.Values["changes"]), []string{"class:PurchaseRequest/transitions/approve: version 3"}) {
		t.Fatalf("the decision: %s by %s, %v", got.State, got.StateEnteredBy, got.Values["changes"])
	}
	evs, err := s.Events(ctx, model.DesignRecordClass, decision.ID, As(desDan))
	if err != nil {
		t.Fatal(err)
	}
	last := evs[len(evs)-1]
	if last.Name != model.DesignReview || last.ActorID != "fadodb" || last.ActorKind != ActorService || !strings.Contains(last.Reason, "class PurchaseRequest version 3") {
		t.Fatalf("the event: %+v", last)
	}
	if got := desGet(t, s, plan.ID); got.State != model.DesignConfirmed {
		t.Fatalf("the plan went to review: %v", got.Values["changes"])
	}

	// 5. Dan revises it, changes its text and confirms it: changes is
	// empty again.
	got = desMove(t, s, desDan, decision.ID, model.DesignRevise)
	if got.State != model.DesignProposed || len(texts(got.Values["changes"])) != 0 {
		t.Fatalf("revised: %s %v", got.State, got.Values["changes"])
	}
	// Claude wrote it, but a person confirmed it once: Claude no longer
	// changes its words, back in proposed or not. It suggests, and Dan
	// accepts (ADR-0121).
	if _, err := s.Set(ctx, model.DesignRecordClass, decision.ID, Values{"text": "Bob approves; Olga when Bob is away."}, As(desClaude)); code(err) != CodeForbidden {
		t.Fatalf("an agent changed the words of a confirmed record: %v", err)
	}
	if _, err := s.Set(ctx, model.DesignRecordClass, decision.ID, Values{"text": "Bob approves; Olga when Bob is away."}, As(desDan)); err != nil {
		t.Fatal(err)
	}
	got = desMove(t, s, desDan, decision.ID, model.DesignConfirm)
	if got.State != model.DesignConfirmed || len(texts(got.Values["changes"])) != 0 {
		t.Fatalf("confirmed again: %s %v", got.State, got.Values["changes"])
	}

	// get_app, get_class and get_table say how many, to a designer.
	counts, err := s.DesignCounts(ctx, DefinitionApp, "purchases", As(desClaude))
	if err != nil || !reflect.DeepEqual(counts, map[string]int64{"proposed": 0, "confirmed": 2, "to_review": 0}) {
		t.Fatalf("the app's counts %v, %v", counts, err)
	}
	counts, err = s.DesignCounts(ctx, DefinitionClass, "PurchaseRequest", As(desDan))
	if err != nil || !reflect.DeepEqual(counts, map[string]int64{"proposed": 0, "confirmed": 1, "to_review": 0}) {
		t.Fatalf("the class's counts %v, %v", counts, err)
	}
	if counts, err := s.DesignCounts(ctx, DefinitionClass, "PurchaseRequest", As(desAnn)); err != nil || counts != nil {
		t.Fatalf("Ann was answered %v, %v", counts, err)
	}
}

// TestADesignRecordsLinks holds the ten forms of a link, and refuses
// any other (ADR-0114, item 7).
func TestADesignRecordsLinks(t *testing.T) {
	ctx := context.Background()
	s := desStore(t)
	good := []string{"app:Purchases", "class:PurchaseRequest", "class:PurchaseRequest/variables/amount",
		"class:PurchaseRequest/states/submitted", "class:PurchaseRequest/transitions/approve", "class:PurchaseRequest/access",
		"class:PurchaseRequest/rules", "table:Employees", "table:Employees/columns/manager", "table:Employees/access",
		"class:NotBuiltYet/variables/x"}
	for _, link := range good {
		if _, err := s.Create(ctx, model.DesignRecordClass, Values{"app": "Purchases", "kind": "note", "heading": "h", "about": []any{link}}, As(desDan)); err != nil {
			t.Errorf("%s: %v", link, err)
		}
	}
	bad := []string{"", "Purchases", "app:", "app:Purchases/x", "class:PurchaseRequest/variables", "class:PurchaseRequest/fields/a",
		"class:PurchaseRequest/access/read", "table:Employees/rules", "table:Employees/columns", "schema:Address", "class: Padded",
		"class:A:B", "class:PurchaseRequest//approve"}
	for _, link := range bad {
		_, err := s.Create(ctx, model.DesignRecordClass, Values{"app": "Purchases", "kind": "note", "heading": "h", "about": []any{"app:Purchases", link}}, As(desDan))
		if e, ok := err.(*Error); !ok || e.Code != CodeBadValue || e.Variable != "about" || !strings.Contains(e.Message, model.DesignLinkForms) {
			t.Errorf("%q: %v", link, err)
		}
	}
	// A proposed record's links are checked when they change too.
	d := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": "h"})
	if _, err := s.Set(ctx, model.DesignRecordClass, d.ID, Values{"about": []any{"class:"}}, As(desDan)); code(err) != CodeBadValue {
		t.Fatalf("a bad link set: %v", err)
	}
}

// TestWhatSendsARecordToReview holds item 11's table, a row a case.
func TestWhatSendsARecordToReview(t *testing.T) {
	ctx := context.Background()
	base := `{"name": "Expense", "app": "Purchases",
  "variables": {"amount": {"type": "number", "label": "Amount"}, "vat": {"type": "number"}},
  "states": {"initial": "draft", "list": ["draft", "sent", "paid"], "final": ["paid"], "labels": {"sent": "Sent"}},
  "transitions": [{"name": "send", "from": "draft", "to": "sent"}, {"name": "pay", "from": "sent", "to": "paid"}],
  "rules": [{"on": "transition", "name": "pay", "do": [{"action": "set", "values": {"vat": "0"}}]}],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"},
  "rights": {"sent": {"amount": {"write": "FALSE"}}}}`
	links := []string{"class:Expense", "class:Expense/variables/amount", "class:Expense/variables/vat",
		"class:Expense/states/sent", "class:Expense/states/paid", "class:Expense/transitions/send", "class:Expense/transitions/pay",
		"class:Expense/access", "class:Expense/rules", "app:Purchases", "app:Other", "class:Other", "table:Expense"}
	cases := []struct {
		name, from, to string
		sent           []string
	}{
		{"a variable's entry", `"label": "Amount"`, `"label": "Sum"`, []string{"class:Expense", "class:Expense/variables/amount"}},
		{"a right that names the variable", `"rights": {"sent": {"amount": {"write": "FALSE"}}}`, `"rights": {"sent": {"amount": {"write": "TRUE"}}}`,
			[]string{"class:Expense", "class:Expense/variables/amount", "class:Expense/states/sent"}},
		{"a state's words", `"labels": {"sent": "Sent"}`, `"labels": {"sent": "Sent out"}`, []string{"class:Expense", "class:Expense/states/sent"}},
		{"a state no longer final", `"final": ["paid"]`, `"final": []`, []string{"class:Expense", "class:Expense/states/paid"}},
		{"a transition's entry", `{"name": "send", "from": "draft", "to": "sent"}`, `{"name": "send", "from": "draft", "to": "sent", "label": "Send"}`,
			[]string{"class:Expense", "class:Expense/transitions/send"}},
		{"a rule on a transition", `"values": {"vat": "0"}`, `"values": {"vat": "1"}`, []string{"class:Expense", "class:Expense/transitions/pay", "class:Expense/rules"}},
		{"the access block", `"update": "TRUE"`, `"update": "INGROUP(\"x\")"`, []string{"class:Expense", "class:Expense/access"}},
		{"a transition's line of access", `"delete": "FALSE"}`, `"delete": "FALSE", "transition": {"pay": "TRUE"}}`,
			[]string{"class:Expense", "class:Expense/transitions/pay", "class:Expense/access"}},
		{"the class leaves the app", `"app": "Purchases",`, `"app": "Other",`, []string{"class:Expense", "app:Purchases", "app:Other"}},
		{"a variable taken out", `, "vat": {"type": "number"}}`, `}`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := desStore(t)
			if _, err := s.DefineApp(ctx, []byte(`{"name": "Other"}`), asSetup); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DefineClass(ctx, []byte(base), asSetup); err != nil {
				t.Fatal(err)
			}
			ids := map[string]string{}
			for _, link := range links {
				d := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": link, "about": []any{link}})
				desMove(t, s, desDan, d.ID, model.DesignConfirm)
				ids[link] = d.ID
			}
			// A proposed record is not looked at.
			proposed := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": "p", "about": []any{"class:Expense"}})
			if !strings.Contains(base, tc.from) {
				t.Fatalf("the base has no %s", tc.from)
			}
			def := strings.Replace(base, tc.from, tc.to, 1)
			if tc.sent == nil {
				// A variable taken out: a removal, refused while a row holds
				// a value for it, here taken since none does.
				def = strings.Replace(def, `"values": {"vat": "0"}`, `"values": {"amount": "0"}`, 1)
				tc.sent = []string{"class:Expense", "class:Expense/variables/vat", "class:Expense/transitions/pay", "class:Expense/rules"}
			}
			if _, err := s.DefineClass(ctx, []byte(def), As(desOlga)); err != nil {
				t.Fatal(err)
			}
			want := map[string]bool{}
			for _, l := range tc.sent {
				want[l] = true
			}
			for _, link := range links {
				got := desGet(t, s, ids[link])
				if (got.State == model.DesignToReview) != want[link] {
					t.Errorf("%s: %s %v", link, got.State, got.Values["changes"])
				}
			}
			if got := desGet(t, s, proposed.ID); got.State != model.DesignProposed {
				t.Errorf("a proposed record moved to %s", got.State)
			}
		})
	}
}

// TestADesignRecordAboutATable: a table's version sends its records to
// review, and get_table counts them.
func TestADesignRecordAboutATable(t *testing.T) {
	ctx := context.Background()
	s := desStore(t)
	table := `{"name": "Employees", "app": "Purchases", "columns": {"id": {"type": "text"}, "manager": {"type": "text"}, "desk": {"type": "text"}}, "key": ["id"],
  "access": {"read": "TRUE", "write": "TRUE"}}`
	if _, err := s.DefineTable(ctx, []byte(table), asSetup); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, link := range []string{"table:Employees", "table:Employees/columns/manager", "table:Employees/columns/desk", "table:Employees/access"} {
		d := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "note", "heading": link, "about": []any{link}})
		desMove(t, s, desDan, d.ID, model.DesignConfirm)
		ids[link] = d.ID
	}
	if _, err := s.DefineTable(ctx, []byte(strings.Replace(table, `"manager": {"type": "text"}`, `"manager": {"type": "text", "label": "Manager"}`, 1)), As(desOlga)); err != nil {
		t.Fatal(err)
	}
	for link, want := range map[string]string{"table:Employees": model.DesignToReview, "table:Employees/columns/manager": model.DesignToReview,
		"table:Employees/columns/desk": model.DesignConfirmed, "table:Employees/access": model.DesignConfirmed} {
		if got := desGet(t, s, ids[link]); got.State != want {
			t.Errorf("%s: %s", link, got.State)
		}
	}
	if got := desGet(t, s, ids["table:Employees/columns/manager"]); !reflect.DeepEqual(texts(got.Values["changes"]), []string{"table:Employees/columns/manager: version 2"}) {
		t.Errorf("changes %v", got.Values["changes"])
	}
	counts, err := s.DesignCounts(ctx, DefinitionTable, "employees", As(desDan))
	if err != nil || !reflect.DeepEqual(counts, map[string]int64{"proposed": 0, "confirmed": 2, "to_review": 2}) {
		t.Fatalf("counts %v, %v", counts, err)
	}
}

// TestTheNameDesignRecordIsTheEngines: no designer defines a class or a
// table under it (ADR-0114, item 16).
func TestTheNameDesignRecordIsTheEngines(t *testing.T) {
	ctx := context.Background()
	s := desStore(t)
	if _, err := s.DefineClass(ctx, []byte(`{"name": "designrecord", "variables": {"x": {"type": "text"}}}`), asSetup); !hasCode(err, model.CodeReservedName) {
		t.Fatalf("a class took the name: %v", err)
	}
	if _, err := s.DefineTable(ctx, []byte(`{"name": "DesignRecord", "columns": {"id": {"type": "text"}}, "key": ["id"]}`), asSetup); !hasCode(err, model.CodeReservedName) {
		t.Fatalf("a table took the name: %v", err)
	}
}

// TestDesignRecordsAcrossAReopening: the class is brought once, and the
// records and the review hold after the database is opened again.
func TestDesignRecordsAcrossAReopening(t *testing.T) {
	ctx := context.Background()
	s, path := openStore(t, Options{})
	if _, err := s.DefineApp(ctx, []byte(desApp), asSetup); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DefineClass(ctx, []byte(desRequest), asSetup); err != nil {
		t.Fatal(err)
	}
	d := desRecord(t, s, desDan, Values{"app": "Purchases", "kind": "decision", "heading": "Bob approves", "about": []any{"class:PurchaseRequest/transitions/approve"}})
	desMove(t, s, desDan, d.ID, model.DesignConfirm)
	s.Close()
	s, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if defs, err := s.Definitions(ctx, DefinitionClass, model.DesignRecordClass); err != nil || len(defs) != 1 {
		t.Fatalf("the class was defined again: %+v, %v", defs, err)
	}
	if _, err := s.DefineClass(ctx, []byte(desRequestWith(`USER() = \"olga\"`, "")), As(desOlga)); err != nil {
		t.Fatal(err)
	}
	if got := desGet(t, s, d.ID); got.State != model.DesignToReview {
		t.Fatalf("after a reopening: %s", got.State)
	}
}

// TestADatabaseWithADesignRecordOfItsOwn keeps its own class and has no
// records (ADR-0114, item 16).
func TestADatabaseWithADesignRecordOfItsOwn(t *testing.T) {
	onSQLite(t)
	ctx := context.Background()
	s, path := openStore(t, Options{})
	s.Close()
	// As if a designer had defined the class before this engine.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE definitions SET defined_by = 'kk' WHERE name = ?", model.DesignRecordClass); err != nil {
		t.Fatal(err)
	}
	db.Close()
	s, err = Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.DefineApp(ctx, []byte(desApp), asSetup); err != nil {
		t.Fatal(err)
	}
	if counts, err := s.DesignCounts(ctx, DefinitionApp, "Purchases", As(desDan)); err != nil || counts != nil {
		t.Fatalf("counts %v, %v", counts, err)
	}
	if _, err := s.DefineClass(ctx, []byte(desRequest), asSetup); err != nil {
		t.Fatal(err)
	}
}

func hasCode(err error, code string) bool {
	if diags, ok := err.(model.Diagnostics); ok {
		for _, d := range diags {
			if d.Code == code {
				return true
			}
		}
	}
	e, ok := err.(*Error)
	return ok && e.Code == code
}

// TestAnAppTakesItsDesignAlong: Olga exports Travel requests from the
// sandbox with its records and imports it into acme (ADR-0114, items 13
// to 15).
func TestAnAppTakesItsDesignAlong(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	for _, def := range []string{travelApp} {
		if _, err := sandbox.DefineApp(ctx, []byte(def), olgaDesigns); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	record := func(s *Store, values Values, confirm bool) string {
		t.Helper()
		d, err := s.Create(ctx, model.DesignRecordClass, values, olgaDesigns)
		if err != nil {
			t.Fatal(err)
		}
		if confirm {
			if _, err := s.Transition(ctx, model.DesignRecordClass, d.ID, model.DesignConfirm, nil, olgaDesigns); err != nil {
				t.Fatal(err)
			}
		}
		return d.ID
	}
	plan := record(sandbox, Values{"app": "Travel_requests", "kind": "plan", "heading": "Trips", "about": []any{"app:Travel_requests"}}, true)
	decision := record(sandbox, Values{"app": "Travel_requests", "kind": "decision", "heading": "Approvers approve", "reason": "a budget",
		"about": []any{"class:TravelRequest/transitions/approve"}}, true)
	note := record(sandbox, Values{"app": "Travel_requests", "kind": "note", "heading": "Per diem by code", "about": []any{"table:Destination/columns/per_diem", "table:Destinations"}}, false)
	gone := record(sandbox, Values{"app": "Travel_requests", "kind": "note", "heading": "Old", "about": []any{"app:Travel_requests"}}, false)
	if _, err := sandbox.Transition(ctx, model.DesignRecordClass, gone, model.DesignWithdraw, nil, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	record(sandbox, Values{"app": "Expenses", "kind": "note", "heading": "Another app's", "about": []any{"class:Expense"}}, true)

	// The package without data carries the four records of the app, the
	// withdrawn one too, and not the other app's.
	raw := exported(t, sandbox, "Travel_requests")
	pkg, err := ReadPackage(raw)
	if err != nil {
		t.Fatal(err)
	}
	var carried []string
	for _, d := range pkg.Design {
		carried = append(carried, d.State)
	}
	if len(pkg.Design) != 4 || pkg.Data || strings.Join(carried, " ") == "" {
		t.Fatalf("the package carries %d records: %v", len(pkg.Design), carried)
	}
	// So does a package with data.
	var withData bytes.Buffer
	if err := sandbox.ExportApp(ctx, &withData, "Travel_requests", olgaKeeps, WithData(), forAuditor); err != nil {
		t.Fatal(err)
	}
	if full, err := ReadPackage(withData.Bytes()); err != nil || !full.Data || len(full.Design) != 4 {
		t.Fatalf("the package with data: %v", err)
	}

	// acme keeps a record of its own about TravelRequest.days, from an
	// earlier import: it is kept, and goes to review when a version of
	// the class changes days (item 15).
	first, err := acme.ImportApp(ctx, raw, olgaDesigns)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{plan, decision, note, gone} {
		if !strings.Contains(says(first), "design "+id+" new") {
			t.Errorf("the preview does not name %s: %s", id, says(first))
		}
	}
	got, err := acme.Get(ctx, model.DesignRecordClass, decision, olgaDesigns)
	if err != nil || got.State != model.DesignConfirmed || got.Values["confirmed_by"] != "olga" {
		t.Fatalf("the decision came as %+v, %v", got, err)
	}
	evs, _ := acme.Events(ctx, model.DesignRecordClass, decision, olgaDesigns)
	if len(evs) != 1 || evs[0].Kind != EventImported || !strings.Contains(evs[0].Reason, "imported from the package") {
		t.Fatalf("the decision's events: %+v", evs)
	}
	got, _ = acme.Get(ctx, model.DesignRecordClass, note, olgaDesigns)
	if got.State != model.DesignProposed || !reflect.DeepEqual(texts(got.Values["about"]), []string{"table:Destination/columns/per_diem", "table:Destinations"}) {
		t.Errorf("the note: %s %v", got.State, got.Values["about"])
	}
	if got, _ := acme.Get(ctx, model.DesignRecordClass, gone, olgaDesigns); got.State != model.DesignWithdrawn {
		t.Errorf("the withdrawn record came as %s", got.State)
	}
	own := record(acme, Values{"app": "Travel_requests", "kind": "note", "heading": "Days", "about": []any{"class:TravelRequest/variables/days"}}, true)

	// The same package again changes nothing.
	again, err := acme.ImportApp(ctx, raw, olgaDesigns)
	for _, id := range []string{plan, decision, note, gone} {
		if err != nil || !strings.Contains(says(again), "design "+id+" unchanged") {
			t.Fatalf("again: %v %s", err, says(again))
		}
	}

	// Olga revises the decision in the sandbox and changes days; the next
	// package gives the decision the package's version.
	if _, err := sandbox.Transition(ctx, model.DesignRecordClass, decision, model.DesignRevise, nil, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.Set(ctx, model.DesignRecordClass, decision, Values{"text": "Travel approvers, never the traveller"}, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.Transition(ctx, model.DesignRecordClass, decision, model.DesignConfirm, nil, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineClass(ctx, []byte(strings.Replace(travelRequest, `"days": {"type": "int", "required": true}`, `"days": {"type": "int", "required": true, "min": 1}`, 1)), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	third, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(third), "design "+decision+" version") || !strings.Contains(says(third), "design "+plan+" unchanged") {
		t.Fatalf("third: %v %s", err, says(third))
	}
	got, _ = acme.Get(ctx, model.DesignRecordClass, decision, olgaDesigns)
	if got.State != model.DesignConfirmed || got.Values["text"] != "Travel approvers, never the traveller" || got.Version != 2 {
		t.Errorf("the decision now: %s v%d %v", got.State, got.Version, got.Values["text"])
	}
	// It was changed, and not made again.
	evs, _ = acme.Events(ctx, model.DesignRecordClass, decision, olgaDesigns)
	if len(evs) != 2 || evs[1].Kind != EventSet || !strings.Contains(evs[1].Reason, "imported from the package") || !strings.Contains(evs[1].Reason, "; created by olga at ") {
		t.Errorf("the decision's events after the third import: %+v", evs)
	}
	got, _ = acme.Get(ctx, model.DesignRecordClass, own, olgaDesigns)
	if got.State != model.DesignToReview || !reflect.DeepEqual(texts(got.Values["changes"]), []string{"class:TravelRequest/variables/days: version 2"}) {
		t.Errorf("acme's own record: %s %v", got.State, got.Values["changes"])
	}
	logIsClean(t, acme, "acme")
}

// TestAPackageOverARecordOfAnOlderVersion: a record stands under the
// version of its class that computed it, and an import that asks for one
// holds the lock of the classes already. A version the store lacks is
// said, and is not waited for.
func TestAPackageOverARecordOfAnOlderVersion(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	d, err := sandbox.Create(ctx, model.DesignRecordClass, Values{"app": "Expenses", "kind": "note", "heading": "Who pays", "about": []any{"app:Expenses"}}, olgaDesigns)
	if err != nil {
		t.Fatal(err)
	}
	raw := exported(t, sandbox, "Expenses")
	if _, err := acme.ImportApp(ctx, raw, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.db.ExecContext(ctx, `UPDATE `+quote(acme.classes[designKey].table)+` SET "class_version" = 99 WHERE "id" = ?`, d.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := acme.PreviewImport(ctx, raw, olgaDesigns)
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "computed by version 99") {
			t.Errorf("the preview: %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the preview waits for a lock its own caller holds")
	}
}

// TestAPackageWithABadRecordIsRefused: a link outside the forms refuses
// the import, and nothing is written.
func TestAPackageWithABadRecordIsRefused(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	raw := exported(t, sandbox, "Expenses")
	pkg, _ := ReadPackage(raw)
	pkg.Design = []PackageDocument{{ID: "R-1", State: model.DesignConfirmed, Values: Values{"app": "Expenses", "kind": "note", "heading": "h", "about": []any{"class:Expense/fields/x"}}}}
	var buf bytes.Buffer
	if err := writePackage(&buf, pkg, nil); err != nil {
		t.Fatal(err)
	}
	plan, err := acme.PreviewImport(ctx, buf.Bytes(), olgaDesigns)
	if err != nil || !plan.Refused || !strings.Contains(says(plan), "design R-1 refused (bad_value)") {
		t.Fatalf("%v %s", err, says(plan))
	}
	if _, err := acme.ImportApp(ctx, buf.Bytes(), olgaDesigns); codeOfErr(err) != CodeNotAllowed {
		t.Fatalf("the import: %v", err)
	}
	if _, err := acme.Get(ctx, model.DesignRecordClass, "R-1", olgaDesigns); code(err) != CodeUnknownDocument {
		t.Fatalf("the record was written: %v", err)
	}
}

// TestALinkFollowsTheNumberedCopy: a table whose name another app holds
// comes as a numbered copy, and every link of the package's records that
// names it is written with the copy's name (ADR-0114, item 9).
func TestALinkFollowsTheNumberedCopy(t *testing.T) {
	ctx := context.Background()
	sandbox, acme := openAcme(t, "acme-sandbox"), openAcme(t, "acme")
	if _, err := sandbox.DefineApp(ctx, []byte(travelApp), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineTable(ctx, []byte(destination), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineClass(ctx, []byte(travelRequest), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	// On acme the logistics team keeps a table Destination of its own.
	if _, err := acme.DefineApp(ctx, []byte(`{"name": "Logistics"}`), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Logistics", "columns": {"depot": "text"}, "key": ["depot"]}`), olgaDesigns); err != nil {
		t.Fatal(err)
	}
	d, err := sandbox.Create(ctx, model.DesignRecordClass, Values{"app": "Travel_requests", "kind": "note", "heading": "Per diem by code",
		"about": []any{"table:destination/columns/per_diem", "table:Destination", "table:Destinations", "class:TravelRequest", "app:Travel_requests"}}, olgaDesigns)
	if err != nil {
		t.Fatal(err)
	}
	done, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(done), "table Destination copy as Destination_2") {
		t.Fatalf("%v %s", err, says(done))
	}
	got, _ := acme.Get(ctx, model.DesignRecordClass, d.ID, olgaDesigns)
	want := []string{"table:Destination_2/columns/per_diem", "table:Destination_2", "table:Destinations", "class:TravelRequest", "app:Travel_requests"}
	if !reflect.DeepEqual(texts(got.Values["about"]), want) {
		t.Errorf("the links: %v", got.Values["about"])
	}
	// The same package again finds the copy, and the record is as it was:
	// its links still name the copy, not the other app's table.
	again, err := acme.ImportApp(ctx, exported(t, sandbox, "Travel_requests"), olgaDesigns)
	if err != nil || !strings.Contains(says(again), "table Destination unchanged as Destination_2") || !strings.Contains(says(again), "design "+d.ID+" unchanged") {
		t.Fatalf("the same package again: %v %s", err, says(again))
	}
	got, _ = acme.Get(ctx, model.DesignRecordClass, d.ID, olgaDesigns)
	if !reflect.DeepEqual(texts(got.Values["about"]), want) || got.Version != 1 {
		t.Errorf("the links after the import again: %v, version %d", got.Values["about"], got.Version)
	}
}
