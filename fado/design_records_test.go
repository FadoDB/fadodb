package fado_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// The people of the chapter on an app's design (ADR-0114).
var (
	drDan    = fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}}
	drClaude = fado.Principal{ID: "dans-claude", Kind: fado.ActorAgent, System: []string{fado.GroupDesigners}}
	drOlga   = fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupDesigners}}
	drAnn    = fado.Principal{ID: "ann", Kind: fado.ActorPerson}
)

func drRequest(approve string) string {
	return `{"name": "PurchaseRequest", "app": "Purchases",
  "variables": {"amount": {"type": "number"}, "item": {"type": "text"}},
  "states": {"initial": "draft", "list": ["draft", "submitted", "approved"]},
  "transitions": [{"name": "submit", "from": "draft", "to": "submitted"}, {"name": "approve", "from": "submitted", "to": "approved"}],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE",
    "transition": {"approve": "` + approve + ` AND CREATEDBY() <> USER()"}}}`
}

// TestAnAppsDesign plays the chapter design-records.md: the class as the
// engine defines it, the links and those refused, the story, the record
// as get answers it, and what sends a record to review.
func TestAnAppsDesign(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "design-records.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	open := func(name string) *fado.DB {
		t.Helper()
		db, err := fado.Open(filepath.Join(t.TempDir(), name+".fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if _, err := db.DefineApp(ctx, []byte(`{"name": "Purchases"}`), setup); err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := open("purchases")

	// The class, whole, as the engine defined it.
	stored, err := db.Definition(ctx, fado.DefinitionClass, fado.DesignRecordClass, 0)
	if err != nil {
		t.Fatal(err)
	}
	var shown, held any
	if err := json.Unmarshal([]byte(fenced(t, page, "the class")), &shown); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(stored.Definition, &held); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(shown, held) || stored.Defined == nil || stored.Defined.By != "fadodb" {
		t.Errorf("the chapter shows another class than the engine defines:\n%s", stored.Definition)
	}

	record := func(by fado.Principal, values fado.Values) (*fado.Document, error) {
		return db.Create(ctx, fado.DesignRecordClass, values, fado.As(by))
	}
	// The links.
	for _, row := range rows(marked(t, page, "the links")) {
		if _, err := record(drDan, fado.Values{"app": "Purchases", "kind": "note", "heading": row[1], "about": []any{row[0]}}); err != nil {
			t.Errorf("the link %s: %v", row[0], err)
		}
	}
	for _, row := range rows(marked(t, page, "links refused")) {
		_, err := record(drDan, fado.Values{"app": "Purchases", "kind": "note", "heading": "h", "about": []any{row[0]}})
		if got := answer(err); got != row[1] {
			t.Errorf("the link %s: the engine answers %s, and the chapter says %s", row[0], got, row[1])
		}
	}

	// The story, on a database of its own.
	db = open("story")
	story := taleOf(t, page)
	get := func(id string) *fado.Document {
		t.Helper()
		d, err := db.Get(ctx, fado.DesignRecordClass, id, fado.As(drDan))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	move := func(by fado.Principal, id, name string) string {
		d, err := db.Transition(ctx, fado.DesignRecordClass, id, name, nil, fado.As(by))
		if err != nil {
			return told(err)
		}
		switch {
		case d.State == fado.DesignConfirmed:
			return "confirmed, by " + fmt.Sprint(d.Values["confirmed_by"])
		case len(asTexts(d.Values["changes"])) == 0:
			return d.State + ", and nothing under changes"
		}
		return d.State
	}
	underReview := func(name, id string) string {
		d := get(id)
		return "the " + name + ": " + d.State + ", " + strings.Join(asTexts(d.Values["changes"]), "; ")
	}
	plan, err := record(drClaude, fado.Values{"app": "Purchases", "kind": "plan", "heading": "The plan of Purchases",
		"text": "Ann files a request for what she needs; Bob approves it.", "about": []any{"app:Purchases"}, "source": "a conversation with Dan"})
	if err != nil {
		t.Fatal(err)
	}
	story.step(1, plan.State)
	decision, err := record(drClaude, fado.Values{"app": "Purchases", "kind": "decision", "heading": "Bob approves",
		"text": "Ann files a request and Bob approves it. Ann cannot approve her own request.", "reason": "four eyes on every purchase",
		"about": []any{"class:PurchaseRequest/transitions/approve"}, "source": "a conversation with Dan"})
	if err != nil {
		t.Fatal(err)
	}
	story.step(2, decision.State)
	story.step(3, move(drClaude, decision.ID, fado.DesignConfirm))
	story.step(4, move(drDan, decision.ID, fado.DesignConfirm))

	// The record as get answers it, after step 4.
	var doc struct {
		Class  string      `json:"class"`
		Values fado.Values `json:"values"`
	}
	if err := json.Unmarshal([]byte(marked(t, page, "the decision")), &doc); err != nil {
		t.Fatal(err)
	}
	got := get(decision.ID)
	gotJSON, _ := json.Marshal(got.Values)
	shownJSON, _ := json.Marshal(doc.Values)
	var a, b any
	_ = json.Unmarshal(gotJSON, &a)
	_ = json.Unmarshal(shownJSON, &b)
	if doc.Class != fado.DesignRecordClass || !reflect.DeepEqual(a, b) {
		t.Errorf("get answers\n%s\nand the chapter shows\n%s", gotJSON, shownJSON)
	}

	story.step(5, move(drDan, plan.ID, fado.DesignConfirm))
	_, err = db.Set(ctx, fado.DesignRecordClass, decision.ID, fado.Values{"text": "Bob or Olga approves."}, fado.As(drDan))
	story.step(6, told(err))
	if _, err := db.DefineClass(ctx, []byte(drRequest(`USER() = \"bob\"`)), fado.As(drClaude)); err != nil {
		t.Fatal(err)
	}
	story.step(7, underReview("plan", plan.ID))
	if _, err := db.Transition(ctx, fado.DesignRecordClass, plan.ID, fado.DesignConfirm, nil, fado.As(drDan)); err != nil {
		t.Fatal(err)
	}
	again := get(plan.ID)
	story.step(8, again.State+andNothing(again))
	if _, err := db.DefineClass(ctx, []byte(drRequest(`(USER() = \"bob\" OR USER() = \"olga\")`)), fado.As(drOlga)); err != nil {
		t.Fatal(err)
	}
	story.step(9, underReview("decision", decision.ID))
	_, err = db.Get(ctx, fado.DesignRecordClass, decision.ID, fado.As(drAnn))
	story.step(10, told(err))
	story.step(11, move(drDan, decision.ID, fado.DesignRevise))
	_, err = db.Set(ctx, fado.DesignRecordClass, decision.ID, fado.Values{"text": "Bob approves; Olga when Bob is away. Nobody approves their own request."}, fado.As(drClaude))
	story.step(12, told(err))
	with := "Bob approves it, or Olga when Bob is away"
	sug, err := db.CommentWith(ctx, fado.DesignRecordClass, decision.ID, "", fado.CommentAsk{Variable: "text", Words: "Bob approves it", ReplaceWith: &with}, fado.As(drClaude))
	if err != nil {
		story.step(13, told(err))
	} else {
		story.step(13, "a "+sug.Kind)
	}
	if sug != nil {
		accepted, err := db.Accept(ctx, fado.DesignRecordClass, decision.ID, sug.ID, "", fado.As(drDan))
		if err != nil {
			story.step(14, told(err))
		} else {
			story.step(14, fmt.Sprintf("allowed, version %d", accepted.Version))
		}
	}
	story.step(15, move(drDan, decision.ID, fado.DesignConfirm))
	story.step(16, told(db.Delete(ctx, fado.DesignRecordClass, decision.ID, fado.As(drDan))))
	asked, err := db.Exec(ctx, drClaude, "get_app", []byte(`{"name": "Purchases"}`))
	if err != nil {
		t.Fatal(err)
	}
	var app struct {
		App struct {
			Design map[string]int64 `json:"design"`
		} `json:"app"`
	}
	if err := json.Unmarshal(asked, &app); err != nil {
		t.Fatal(err)
	}
	d := app.App.Design
	story.step(17, fmt.Sprintf("design: proposed %d, confirmed %d, to_review %d", d["proposed"], d["confirmed"], d["to_review"]))
	story.done()
	if asked, _ := db.Exec(ctx, drAnn, "get_app", []byte(`{"name": "Purchases"}`)); strings.Contains(string(asked), `"design"`) {
		t.Errorf("Ann is told the records: %s", asked)
	}

	// What sends a record to review: a row a case, each on a database of
	// its own, with one confirmed record about the thing.
	base := `{"name": "Expense", "app": "Purchases",
  "variables": {"amount": {"type": "number"}, "vat": {"type": "number"}},
  "states": {"initial": "draft", "list": ["draft", "sent"], "labels": {"sent": "Sent"}},
  "transitions": [{"name": "send", "from": "draft", "to": "sent"}],
  "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	table := `{"name": "Employees", "app": "Purchases", "columns": {"id": "text", "manager": "text"}, "key": ["id"]}`
	sends := func(link, from, to string, isTable bool) {
		t.Helper()
		db := open("review")
		def := base
		if isTable {
			def = table
		}
		if _, err := db.DefineApp(ctx, []byte(`{"name": "Other"}`), setup); err != nil {
			t.Fatal(err)
		}
		define := func(ctx context.Context, data []byte, opts ...fado.Option) (any, error) {
			if isTable {
				return db.DefineTable(ctx, data, opts...)
			}
			return db.DefineClass(ctx, data, opts...)
		}
		if _, err := define(ctx, []byte(def), setup); err != nil {
			t.Fatal(err)
		}
		r, err := db.Create(ctx, fado.DesignRecordClass, fado.Values{"app": "Purchases", "kind": "note", "heading": "h", "about": []any{link}}, fado.As(drDan))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Transition(ctx, fado.DesignRecordClass, r.ID, fado.DesignConfirm, nil, fado.As(drDan)); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(def, from) {
			t.Fatalf("no %s in %s", from, def)
		}
		if _, err := define(ctx, []byte(strings.Replace(def, from, to, 1)), setup); err != nil {
			t.Fatal(err)
		}
		if got, _ := db.Get(ctx, fado.DesignRecordClass, r.ID, fado.As(drDan)); got.State != fado.DesignToReview {
			t.Errorf("a record about %s stays %s when %s becomes %s", link, got.State, from, to)
		}
	}
	checks(t, page, "what sends it to review", map[string]func([]string){
		"the app": func([]string) {
			sends("app:Other", `"app": "Purchases",`, `"app": "Other",`, false)
			sends("app:Purchases", `"app": "Purchases",`, `"app": "Other",`, false)
		},
		"a class or a table, whole": func([]string) {
			sends("class:Expense", `"sent": "Sent"`, `"sent": "Sent on"`, false)
			sends("table:Employees", `"manager": "text"`, `"manager": "text", "boss": "text"`, true)
		},
		"a variable": func([]string) {
			sends("class:Expense/variables/vat", `"vat": {"type": "number"}`, `"vat": {"type": "number", "label": "VAT"}`, false)
			sends("class:Expense/variables/vat", `"delete": "FALSE"}`, `"delete": "FALSE"}, "rights": {"sent": {"vat": {"write": "FALSE"}}}`, false)
		},
		"a state": func([]string) {
			sends("class:Expense/states/sent", `"labels": {"sent": "Sent"}`, `"labels": {"sent": "Sent out"}`, false)
			sends("class:Expense/states/sent", `"list": ["draft", "sent"]`, `"list": ["draft", "sent"], "final": ["sent"]`, false)
			sends("class:Expense/states/sent", `"delete": "FALSE"}`, `"delete": "FALSE"}, "rights": {"sent": {"*": {"write": "FALSE"}}}`, false)
		},
		"a transition": func([]string) {
			sends("class:Expense/transitions/send", `"to": "sent"}`, `"to": "sent", "label": "Send"}`, false)
			sends("class:Expense/transitions/send", `"delete": "FALSE"}`, `"delete": "FALSE", "transition": {"send": "amount > 0"}}`, false)
			sends("class:Expense/transitions/send", `"access":`, `"rules": [{"on": "transition", "name": "send", "do": [{"action": "set", "values": {"vat": "0"}}]}], "access":`, false)
		},
		"access, rules": func([]string) {
			sends("class:Expense/access", `"update": "TRUE"`, `"update": "INGROUP(\"finance\")"`, false)
			sends("class:Expense/rules", `"access":`, `"rules": [{"on": "transition", "name": "send", "do": [{"action": "set", "values": {"vat": "0"}}]}], "access":`, false)
			sends("table:Employees/access", `"key": ["id"]`, `"key": ["id"], "access": {"read": "TRUE", "write": "TRUE"}`, true)
		},
		"a column": func([]string) {
			sends("table:Employees/columns/manager", `"manager": "text"`, `"manager": {"type": "text", "label": "Manager"}`, true)
		},
	})
}

// andNothing says that a record's changes are empty, as the story writes
// it after a confirm.
func andNothing(d *fado.Document) string {
	if len(asTexts(d.Values["changes"])) == 0 {
		return ", and nothing under changes"
	}
	return ", and " + strings.Join(asTexts(d.Values["changes"]), "; ")
}

func asTexts(v any) []string {
	var out []string
	if list, ok := v.([]any); ok {
		for _, x := range list {
			out = append(out, fmt.Sprint(x))
		}
	}
	return out
}
