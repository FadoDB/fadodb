package fado_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// The guides of the manual each show a class and a table of what it
// does. These tests take the class out of the guide, define it, and play
// the table, so that a guide cannot promise what the engine does not do.

// guideClass returns the first whole class a guide shows.
func guideClass(t *testing.T, guide string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1) {
		var whole struct {
			Name      string          `json:"name"`
			Variables json.RawMessage `json:"variables"`
		}
		if json.Unmarshal(m[1], &whole) == nil && whole.Name != "" && whole.Variables != nil {
			return m[1]
		}
	}
	t.Fatalf("%s shows no class", guide)
	return nil
}

// guideParts returns every whole table, action and class a guide shows,
// each in the order of the page.
func guideParts(t *testing.T, guide string) (tables, actions, classes [][]byte) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1) {
		switch kindOf(m[1]) {
		case "table":
			tables = append(tables, m[1])
		case "action":
			actions = append(actions, m[1])
		case "class":
			classes = append(classes, m[1])
		}
	}
	return tables, actions, classes
}

// guideDB opens a database with the class of the guide defined.
func guideDB(t *testing.T, guide string, o fado.Options) *fado.DB {
	t.Helper()
	o.Outbox.Manual = true
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if _, err := db.DefineClass(context.Background(), guideClass(t, guide), setup); err != nil {
		t.Fatalf("the class of %s is refused: %v", guide, err)
	}
	return db
}

// answer says what the engine answered as a guide's table writes it.
func answer(err error) string {
	if err == nil {
		return "allowed"
	}
	var refusal *fado.Error
	if !errors.As(err, &refusal) {
		return err.Error()
	}
	switch {
	case refusal.Variable != "":
		return refusal.Code + ", variable " + refusal.Variable
	case refusal.Path != "":
		return refusal.Code + " at " + refusal.Path
	}
	return refusal.Code
}

// want fails the test when a step of a guide's table is answered
// otherwise than the guide says.
func want(t *testing.T, step string, err error, answered string) {
	t.Helper()
	if got := answer(err); got != answered {
		t.Errorf("%s: answered %q, and the guide says %q", step, got, answered)
	}
}

func person(id string, groups ...string) fado.Option {
	return fado.As(fado.Principal{ID: id, Kind: fado.ActorPerson, Groups: groups})
}

func TestGuide_EditorsPerState(t *testing.T) {
	db := guideDB(t, "editors-per-state.md", fado.Options{})
	ctx := context.Background()
	ann, rita := person("ann"), person("rita", "reviewers")
	memo, err := db.Create(ctx, "Memo", fado.Values{"subject": "Budget", "body": "first"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	set := func(as fado.Option, values fado.Values) error {
		_, err := db.Set(ctx, "Memo", memo.ID, values, as)
		return err
	}
	move := func(as fado.Option, name string) error {
		_, err := db.Transition(ctx, "Memo", memo.ID, name, nil, as)
		return err
	}
	want(t, "writing: Rita changes the body", set(rita, fado.Values{"body": "hers"}), "forbidden, variable body")
	want(t, "writing: Ann changes the body", set(ann, fado.Values{"body": "second"}), "allowed")
	want(t, "writing: Rita sends it", move(rita, "send"), "forbidden at /access/transition/send")
	want(t, "writing: Ann sends it", move(ann, "send"), "allowed")
	want(t, "review: Ann changes the body", set(ann, fado.Values{"body": "third"}), "forbidden, variable body")
	want(t, "review: Rita changes the body", set(rita, fado.Values{"body": "hers"}), "forbidden, variable body")
	want(t, "review: Rita writes a remark", set(rita, fado.Values{"remarks": "shorter, please"}), "allowed")
	want(t, "review: Rita returns it", move(rita, "return"), "allowed")
	want(t, "writing again: Ann changes the body", set(ann, fado.Values{"body": "shorter"}), "allowed")
}

func TestGuide_ReadOnlyAfterApproval(t *testing.T) {
	db := guideDB(t, "read-only-after-approval.md", fado.Options{})
	ctx := context.Background()
	sam, mia := person("sam", "sales"), person("mia", "managers")
	offer, err := db.Create(ctx, "Offer", fado.Values{"customer": "ACME", "price": "900.00 EUR"}, sam)
	if err != nil {
		t.Fatal(err)
	}
	set := func(as fado.Option, values fado.Values) error {
		_, err := db.Set(ctx, "Offer", offer.ID, values, as)
		return err
	}
	move := func(as fado.Option, name string) error {
		_, err := db.Transition(ctx, "Offer", offer.ID, name, nil, as)
		return err
	}
	want(t, "draft: Sam changes the price", set(sam, fado.Values{"price": "950.00 EUR"}), "allowed")
	want(t, "draft: Mia approves", move(mia, "approve"), "allowed")
	want(t, "approved: Sam changes the price", set(sam, fado.Values{"price": "100.00 EUR"}), "forbidden, variable price")
	want(t, "approved: Sam changes the comment", set(sam, fado.Values{"comment": "call first"}), "allowed")
	want(t, "approved: Mia reopens it", move(mia, "reopen"), "allowed")
	want(t, "draft again: Sam changes the price", set(sam, fado.Values{"price": "940.00 EUR"}), "allowed")
	want(t, "Mia approves again", move(mia, "approve"), "allowed")
	want(t, "Sam sends it", move(sam, "send"), "allowed")
	want(t, "sent: Sam changes the comment", set(sam, fado.Values{"comment": "too late"}), "terminal")
}

func TestGuide_FourEyes(t *testing.T) {
	db := guideDB(t, "four-eyes.md", fado.Options{})
	ctx := context.Background()
	fay, fred := person("fay", "finance"), person("fred", "finance")
	pay, err := db.Create(ctx, "Payment", fado.Values{"payee": "ACME", "amount": "500.00 EUR"}, fay)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Payment", pay.ID, "file", nil, fay); err != nil {
		t.Fatal(err)
	}
	_, err = db.Transition(ctx, "Payment", pay.ID, "approve", nil, fay)
	want(t, "Fay approves her own payment", err, "forbidden at /access/transition/approve")
	// What she may do, as the listing says it.
	open, err := db.Transitions(ctx, "Payment", pay.ID, fay)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]string{}
	for _, tr := range open {
		listed[tr.Name] = "allowed"
		if !tr.Enabled {
			listed[tr.Name] = "not allowed, " + tr.Code
		}
	}
	if listed["approve"] != "not allowed, forbidden" || listed["reject"] != "allowed" {
		t.Errorf("what Fay may do: %v", listed)
	}
	_, err = db.Transition(ctx, "Payment", pay.ID, "approve", nil, fred)
	want(t, "Fred approves it", err, "allowed")
	events, err := db.Events(ctx, "Payment", pay.ID, fred)
	if err != nil {
		t.Fatal(err)
	}
	var who []string
	for _, e := range events {
		who = append(who, e.Kind+" "+e.Name+" by "+e.ActorID)
	}
	if got := strings.Join(who, "; "); got != "created  by fay; transition file by fay; transition approve by fred" {
		t.Errorf("the log: %s", got)
	}
	// The variations of the guide are conditions the engine accepts.
	class := string(guideClass(t, "four-eyes.md"))
	for _, condition := range []string{
		`LASTEDITOR(\"draft\") <> USER()`,
		`LASTENTEREDBY(\"filed\") <> USER()`,
		`USERKIND() = \"person\" AND CREATEDBY() <> USER()`,
		`CREATEDBY() <> USER() AND (amount <= 10000 OR INGROUP(\"managers\"))`,
	} {
		variant := strings.Replace(class, `INGROUP(\"finance\") AND CREATEDBY() <> USER()`, condition, 1)
		if variant == class {
			t.Fatal("the condition of approve is not where the test looks for it")
		}
		if diags := db.ValidateClass([]byte(strings.Replace(variant, `"name": "Payment"`, `"name": "Payment2"`, 1))); len(withoutDescriptions(diags)) > 0 {
			t.Errorf("the variation %s is refused: %v", condition, diags)
		}
	}
}

func TestGuide_RemindersAndDeadlines(t *testing.T) {
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	var days atomic.Int64
	now := func() time.Time { return start.AddDate(0, 0, int(days.Load())) }
	db := guideDB(t, "reminders-and-deadlines.md", fado.Options{Now: now})
	ctx := context.Background()
	ann := person("ann")
	req, err := db.Create(ctx, "Request", fado.Values{"subject": "Budget for 2027", "deadline": "2026-12-20"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	on := func(day int, state string, reminders float64) {
		t.Helper()
		days.Store(int64(day - 1))
		if _, err := db.Drain(ctx, setup); err != nil {
			t.Fatal(err)
		}
		doc, err := db.Get(ctx, "Request", req.ID, ann)
		if err != nil {
			t.Fatal(err)
		}
		if doc.State != state || doc.Values["reminders"] != reminders {
			t.Errorf("on %d December: %s with %v reminders, and the guide says %s with %v", day, doc.State, doc.Values["reminders"], state, reminders)
		}
	}
	on(1, "waiting", 0)
	on(7, "waiting", 0)
	on(8, "waiting", 1)
	on(15, "waiting", 2)
	on(19, "waiting", 2)
	on(20, "expired", 2)
	// Nobody takes a timed transition by hand here.
	other, err := db.Create(ctx, "Request", fado.Values{"subject": "Another", "deadline": "2027-01-31"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Transition(ctx, "Request", other.ID, "expire", nil, ann)
	want(t, "Ann expires a request by hand", err, "forbidden at /access/transition/expire")
	// The log says the timer made the moves, as Ann.
	events, err := db.Events(ctx, "Request", req.ID, ann)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Name != "expire" || last.Origin != "timer" || last.ActorID != "ann" {
		t.Errorf("the event of the expiry: %+v", last)
	}
	// The variation: a deadline counted from the first entry.
	class := string(guideClass(t, "reminders-and-deadlines.md"))
	variant := strings.Replace(class, `"at": "deadline"`, `"at": "ADDDAYS(FIRSTENTERED(\"waiting\"), 30)"`, 1)
	if diags := db.ValidateClass([]byte(strings.Replace(variant, `"name": "Request"`, `"name": "Request2"`, 1))); variant == class || len(withoutDescriptions(diags)) > 0 {
		t.Errorf("the variation with FIRSTENTERED is refused: %v", diags)
	}
}

func TestGuide_ActingForSomebody(t *testing.T) {
	// The substitution below runs until the fifteenth: the clock stands
	// on the first, as the example's does, so that it holds on any day.
	now := func() time.Time { return time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC) }
	db := guideDB(t, "acting-for-somebody.md", fado.Options{Now: now})
	ctx := context.Background()
	ann, bob, carol := person("ann"), person("bob"), person("carol")
	bobForAnn := fado.As(fado.Principal{ID: "bob", Kind: fado.ActorPerson, For: "ann"})
	hers, err := db.Create(ctx, "Expense", fado.Values{"approver": "ann", "amount": "300.00 PLN"}, carol)
	if err != nil {
		t.Fatal(err)
	}
	his, err := db.Create(ctx, "Expense", fado.Values{"approver": "ann", "amount": "900.00 PLN"}, bob)
	if err != nil {
		t.Fatal(err)
	}
	approve := func(id string) error {
		_, err := db.Transition(ctx, "Expense", id, "approve", nil, bobForAnn)
		return err
	}
	want(t, "Bob, for Ann, approves Carol's expense", approve(hers.ID), "forbidden at /principal/for")
	sub, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "bob", "until": "2026-12-15 00:00:00"}, ann)
	if err != nil || sub.State != fado.SubstitutionActive {
		t.Fatalf("Ann creates a substitution: %v %+v", err, sub)
	}
	want(t, "Bob, for Ann, approves Carol's expense", approve(hers.ID), "allowed")
	want(t, "Bob, for Ann, approves his own expense", approve(his.ID), "forbidden at /access/transition/approve")
	sub, err = db.Transition(ctx, fado.SubstitutionClass, sub.ID, fado.SubstitutionWithdraw, nil, ann)
	if err != nil || sub.State != fado.SubstitutionWithdrawn {
		t.Fatalf("Ann withdraws it: %v", err)
	}
	_, err = db.Get(ctx, "Expense", hers.ID, bobForAnn)
	want(t, "Bob, for Ann, reads Carol's expense", err, "forbidden at /principal/for")
	events, err := db.Events(ctx, "Expense", hers.ID, carol)
	if err != nil {
		t.Fatal(err)
	}
	if last := events[len(events)-1]; last.Name != "approve" || last.ActorID != "bob" || last.ActorFor != "ann" {
		t.Errorf("the log of Carol's expense: %+v", last)
	}
	// The assistant: an agent, for Ann, on expenses only and with no end.
	if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": "agent-7", "classes": []string{"Expense"}}, ann); err != nil {
		t.Fatal(err)
	}
	agent := fado.As(fado.Principal{ID: "agent-7", Kind: fado.ActorAgent, For: "ann"})
	filed, err := db.Create(ctx, "Expense", fado.Values{"approver": "mia", "amount": "40.00 PLN"}, agent)
	if err != nil || filed.Values["owner"] != "ann" || filed.CreatedBy != "agent-7" {
		t.Fatalf("the assistant files for Ann: %v %+v", err, filed)
	}
	made, err := db.Events(ctx, "Expense", filed.ID, ann)
	if err != nil || len(made) != 1 || made[0].ActorKind != fado.ActorAgent || made[0].ActorFor != "ann" {
		t.Errorf("the log of what the assistant filed: %v %+v", err, made)
	}
}

// TestGuide_KeepAStepForThePerson plays the table of the guide: the
// approval of an expense is taken by the approver herself, and neither
// her substitute nor her assistant takes it, though the lines let both
// through (ADR-0124).
func TestGuide_KeepAStepForThePerson(t *testing.T) {
	db := guideDB(t, "keep-a-step-for-the-person.md", fado.Options{})
	ctx := context.Background()
	ann, jan, tess := person("ann"), person("jan"), person("tess", "finance")
	bobForAnn := fado.As(fado.Principal{ID: "bob", Kind: fado.ActorPerson, For: "ann"})
	assistant := fado.As(fado.Principal{ID: "agent-7", Kind: fado.ActorAgent, For: "ann"})
	for _, by := range []string{"bob", "agent-7"} {
		if _, err := db.Create(ctx, fado.SubstitutionClass, fado.Values{"by": by}, ann); err != nil {
			t.Fatal(err)
		}
	}
	exp, err := db.Create(ctx, "Expense", fado.Values{"item": "a train ticket", "amount": "300.00 PLN", "approver": "ann"}, jan)
	if err != nil {
		t.Fatal(err)
	}
	move := func(step string, as fado.Option, name, answered string) {
		t.Helper()
		_, err := db.Transition(ctx, "Expense", exp.ID, name, nil, as)
		want(t, step, err, answered)
	}
	move("Jan submits the expense", jan, "submit", "allowed")
	move("Bob, for Ann, approves it", bobForAnn, "approve", "forbidden at /principal/for")
	move("agent-7, for Ann, approves it", assistant, "approve", "forbidden at /principal/for")
	_, err = db.Set(ctx, "Expense", exp.ID, fado.Values{"amount": "30.00 PLN"}, bobForAnn)
	want(t, "Bob, for Ann, changes the amount", err, "forbidden at /principal/for")
	move("Bob, for Ann, sends it back", bobForAnn, "send_back", "allowed")
	move("Jan submits it again", jan, "submit", "allowed")
	move("Ann approves it", ann, "approve", "allowed")
	move("Tess pays it", tess, "pay", "allowed")
	events, err := db.Events(ctx, "Expense", exp.ID, ann)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range events {
		if e.Name == "approve" && (e.ActorID != "ann" || e.ActorFor != "") {
			t.Errorf("the log of the approval: %+v", e)
		}
	}
	// The hint names the place in the class, and the list says it.
	other, err := db.Create(ctx, "Expense", fado.Values{"item": "a hotel", "amount": "900.00 PLN", "approver": "ann"}, jan)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Expense", other.ID, "submit", nil, jan); err != nil {
		t.Fatal(err)
	}
	_, err = db.Transition(ctx, "Expense", other.ID, "approve", nil, bobForAnn)
	if err == nil || !strings.Contains(err.Error(), "/states/in_person/submitted") {
		t.Errorf("the hint of the refusal: %v", err)
	}
	steps, err := db.Transitions(ctx, "Expense", other.ID, bobForAnn)
	if err != nil || len(steps) != 2 || steps[0].Name != "approve" || steps[0].Enabled || steps[0].Code != "forbidden" || !steps[0].InPerson || !steps[1].Enabled {
		t.Errorf("the transitions Bob is offered for Ann: %v %+v", err, steps)
	}
}

func TestGuide_LookAValueUp(t *testing.T) {
	tables, _, classes := guideParts(t, "look-a-value-up.md")
	if len(tables) != 1 || len(classes) != 1 {
		t.Fatalf("the guide shows %d tables and %d classes", len(tables), len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.DefineTable(ctx, tables[0], setup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineClass(ctx, classes[0], setup); err != nil {
		t.Fatal(err)
	}
	ann, tess := person("ann"), person("tess", "treasury")
	if _, err := db.ImportRows(ctx, "Rates", []fado.Values{{"code": "EUR", "rate": "4.3000"}, {"code": "USD", "rate": "3.9000"}}, tess); err != nil {
		t.Fatal(err)
	}
	_, err = db.ImportRows(ctx, "Rates", []fado.Values{{"code": "EUR", "rate": "9.0000"}}, ann)
	want(t, "Ann writes a rate into the table", err, "forbidden at /access/write")
	quote, err := db.Create(ctx, "Quote", fado.Values{"currency": "EUR", "amount": "100.00"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	is := func(step, rate, pln string) {
		t.Helper()
		if quote.Values["rate"] != rate || quote.Values["in_pln"] != pln {
			t.Errorf("%s: rate %v and in_pln %v, and the guide says %s and %s", step, quote.Values["rate"], quote.Values["in_pln"], rate, pln)
		}
	}
	is("Ann creates a quote of 100.00 in EUR", "4.3000", "430.00")
	if _, err := db.ImportRows(ctx, "Rates", []fado.Values{{"code": "EUR", "rate": "4.5000"}}, tess); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.TableRows(ctx, "Rates", ann); err != nil || len(rows) != 2 {
		t.Fatalf("a row written with a key the table has replaces that row: %v %v", rows, err)
	}
	if quote, err = db.Get(ctx, "Quote", quote.ID, ann); err != nil {
		t.Fatal(err)
	}
	is("Ann reads her quote", "4.3000", "430.00")
	if quote, err = db.Set(ctx, "Quote", quote.ID, fado.Values{"amount": "200.00"}, ann); err != nil {
		t.Fatal(err)
	}
	is("Ann changes the amount", "4.3000", "860.00")
	if quote, err = db.Set(ctx, "Quote", quote.ID, fado.Values{"currency": "USD"}, ann); err != nil {
		t.Fatal(err)
	}
	is("Ann changes the currency", "3.9000", "780.00")
	// A currency the table does not have: blank, and zero in arithmetic.
	other, err := db.Create(ctx, "Quote", fado.Values{"currency": "GBP", "amount": "10.00"}, ann)
	if err != nil || other.Values["rate"] != nil || other.Values["in_pln"] != "0.00" {
		t.Errorf("a lookup that finds nothing: %v %v", err, other.Values)
	}
}

func TestGuide_MoveManyDocuments(t *testing.T) {
	db := guideDB(t, "move-many-documents.md", fado.Options{})
	ctx := context.Background()
	acc := person("anna", "accounting")
	ids := []string{"INV-416", "INV-417", "INV-418"}
	for _, id := range ids {
		values := fado.Values{"cost_centre": "sales"}
		if id == "INV-417" {
			values = nil
		}
		if _, err := db.Create(ctx, "Invoice", values, acc, fado.WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	said := func(out []fado.MoveOutcome) string {
		var parts []string
		for _, m := range out {
			if m.Moved() {
				parts = append(parts, m.ID+" "+m.Document.State)
			} else {
				parts = append(parts, m.ID+" refused "+m.Refusal.Code)
			}
		}
		return strings.Join(parts, "; ")
	}
	const outcome = "INV-416 booked; INV-417 refused guard_false; INV-418 booked"
	would, err := db.PreviewMany(ctx, "Invoice", "book", ids, nil, acc)
	if err != nil || said(would) != outcome {
		t.Errorf("the preview: %v %s", err, said(would))
	}
	if doc, _ := db.Get(ctx, "Invoice", "INV-416", acc); doc.State != "approved" {
		t.Errorf("the preview wrote: %s", doc.State)
	}
	moved, err := db.TransitionMany(ctx, "Invoice", "book", ids, nil, acc, fado.Key("booking-2026-11"))
	if err != nil || said(moved) != outcome {
		t.Errorf("the call: %v %s", err, said(moved))
	}
	if doc, _ := db.Get(ctx, "Invoice", "INV-417", acc); doc.State != "approved" {
		t.Errorf("the one refused is %s", doc.State)
	}
	again, err := db.TransitionMany(ctx, "Invoice", "book", ids, nil, acc, fado.Key("booking-2026-11"))
	if err != nil || said(again) != outcome {
		t.Errorf("the same call sent again: %v %s", err, said(again))
	}
	if events, _ := db.Events(ctx, "Invoice", "INV-416", acc); len(events) != 2 {
		t.Errorf("INV-416 has %d events after the call was sent twice, want its creation and one move", len(events))
	}
	if _, err := db.Set(ctx, "Invoice", "INV-417", fado.Values{"cost_centre": "sales"}, acc); err != nil {
		t.Fatal(err)
	}
	rest, err := db.TransitionMany(ctx, "Invoice", "book", []string{"INV-417"}, nil, acc)
	if err != nil || said(rest) != "INV-417 booked" {
		t.Errorf("a new call with only that id: %v %s", err, said(rest))
	}
}

func TestGuide_SeeWhereDocumentsWait(t *testing.T) {
	const guide = "see-where-documents-wait.md"
	monday := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	var hours atomic.Int64
	db := guideDB(t, guide, fado.Options{Now: func() time.Time { return monday.Add(time.Duration(hours.Load()) * time.Hour) }})
	ctx := context.Background()
	bob, dan, ann, eve := person("bob", "sales"), person("dan", "sales"), person("ann", "finance"), person("eve")
	must := func(_ *fado.Document, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// What happened, as the guide's table tells it.
	for _, id := range []string{"B-1", "B-2", "B-3"} {
		must(db.Create(ctx, "Invoice", fado.Values{"total": "100.00"}, bob, fado.WithID(id)))
	}
	must(db.Create(ctx, "Invoice", fado.Values{"total": "0.00"}, dan, fado.WithID("D-1")))
	hours.Store(1)
	must(db.Transition(ctx, "Invoice", "B-1", "submit", nil, bob))
	must(db.Transition(ctx, "Invoice", "B-2", "submit", nil, bob))
	must(db.Transition(ctx, "Invoice", "D-1", "submit", nil, dan))
	if doc, _ := db.Get(ctx, "Invoice", "D-1", dan); doc == nil || doc.State != "cancelled" {
		t.Errorf("an invoice of nothing that enters review is %v", doc)
	}
	hours.Store(4)
	must(db.Transition(ctx, "Invoice", "B-1", "approve", nil, ann))
	hours.Store(28)
	must(db.Transition(ctx, "Invoice", "B-3", "cancel", nil, bob))
	hours.Store(29)

	text, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(text), "\r\n", "\n")
	block := func(mark string) string {
		t.Helper()
		_, after, found := strings.Cut(page, "<!-- "+mark+" -->\n")
		if !found {
			t.Fatalf("the guide has nothing marked %q", mark)
		}
		part, _, _ := strings.Cut(after, "\n\n")
		return part
	}
	rows := func(mark string) [][]string {
		t.Helper()
		var out [][]string
		for i, line := range strings.Split(block(mark), "\n") {
			if i < 2 {
				continue
			}
			cells := strings.Split(strings.Trim(line, "|"), "|")
			for j := range cells {
				cells[j] = strings.Trim(strings.TrimSpace(cells[j]), "`")
			}
			out = append(out, cells)
		}
		return out
	}
	// asked sends the command as a caller and answers the flow.
	asked := func(as fado.Principal, object string) (*fado.Flow, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, "flow", []byte(object))
		if err != nil {
			t.Fatalf("flow %s: %v", object, err)
		}
		var got struct{ Flow *fado.Flow }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Flow, shown.String()
	}
	who := map[string]fado.Principal{
		"Ann": {ID: "ann", Kind: fado.ActorPerson, Groups: []string{"finance"}},
		"Bob": {ID: "bob", Kind: fado.ActorPerson, Groups: []string{"sales"}},
		"Dan": {ID: "dan", Kind: fado.ActorPerson, Groups: []string{"sales"}},
		"Eve": {ID: "eve", Kind: fado.ActorPerson},
	}
	_ = eve

	// The answer the guide shows is the answer Ann gets.
	_, shown := asked(who["Ann"], `{"class": "Invoice"}`)
	if want := strings.TrimSuffix(strings.TrimPrefix(block("the flow Ann sees"), "```jsonc\n"), "\n```"); shown != want {
		t.Errorf("the flow Ann sees is\n%s\nand the guide shows\n%s", shown, want)
	}
	// The Go call answers the same.
	direct, err := db.Flow(ctx, "Invoice", fado.FlowPeriod{}, ann)
	if viaCommand, _ := asked(who["Ann"], `{"class": "Invoice"}`); err != nil || !reflect.DeepEqual(direct, viaCommand) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", direct, err, viaCommand)
	}
	// What the guide reads from it.
	if draft, review := direct.States[0], direct.States[1]; draft.Stays != 4 || draft.AverageSeconds != 7*3600+45*60 || draft.LongestSeconds != 28*3600 ||
		review.Documents != 1 || review.OldestSince != monday.Add(time.Hour).Unix() || review.Stays != 2 || review.AverageSeconds != 90*60 {
		t.Errorf("the guide reads draft and review otherwise than the flow says: %+v %+v", draft, review)
	}
	// Every member of the flow is in the guide's table of what a number
	// says, and the table names no other.
	named := map[string]bool{}
	for _, row := range rows("what a number says") {
		for _, member := range strings.Split(row[0], ", ") {
			named[strings.Trim(member, "`")] = true
		}
	}
	has := map[string]bool{}
	for _, of := range []any{fado.Flow{}, fado.FlowState{}, fado.FlowTransition{}, fado.FlowSpread{}} {
		kind := reflect.TypeOf(of)
		for i := 0; i < kind.NumField(); i++ {
			member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			switch member {
			case "class", "class_version", "since", "until", "states", "transitions", "name", "from", "to":
				continue // what the flow is of, and the names
			}
			if !named[member] {
				t.Errorf("the guide does not say what %s says", member)
			}
			has[member] = true
		}
	}
	for member := range named {
		if !has[member] {
			t.Errorf("the guide explains %s, which the flow has not", member)
		}
	}

	number := func(text string) int64 {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			t.Fatalf("the guide has %q where a number goes", text)
		}
		return n
	}
	in := func(f *fado.Flow, state string) int64 {
		for _, st := range f.States {
			if st.Name == state {
				return st.Documents
			}
		}
		t.Fatalf("the flow has no state %s", state)
		return 0
	}
	along := func(f *fado.Flow, name, from string) int64 {
		for _, tr := range f.Transitions {
			if tr.Name == name && tr.From == from {
				return tr.Moves
			}
		}
		t.Fatalf("the flow has no transition %s from %s", name, from)
		return 0
	}
	// How the stays spread, for a caller who asks: the state the guide
	// shows, and each line of its table.
	spread, _ := asked(who["Ann"], `{"class": "Invoice", "spread": true}`)
	draft, err := json.MarshalIndent(spread.States[0], "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.TrimSuffix(strings.TrimPrefix(block("the draft state with its spread"), "```jsonc\n"), "\n```"); string(draft) != want {
		t.Errorf("the state draft with its spread is\n%s\nand the guide shows\n%s", draft, want)
	}
	if viaCall, err := db.Flow(ctx, "Invoice", fado.FlowPeriod{Spread: true}, ann); err != nil || !reflect.DeepEqual(viaCall, spread) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", viaCall, err, spread)
	}
	if plain, _ := asked(who["Ann"], `{"class": "Invoice"}`); plain.States[0].Spread != nil {
		t.Errorf("a flow that did not ask is told how the stays spread: %+v", plain.States[0])
	}
	lines := rows("how the stays spread")
	if len(lines) != 4 {
		t.Fatalf("the guide tells how the stays spread in %d lines, want 4", len(lines))
	}
	for _, row := range lines {
		f, _ := asked(who[row[0]], `{"class": "Invoice", "spread": true}`)
		found := false
		for _, st := range f.States {
			if st.Name != row[1] {
				continue
			}
			found = true
			if st.Spread == nil || st.Stays != number(row[2]) || st.AverageSeconds != number(row[3]) || st.Spread.MiddleSeconds != number(row[4]) || st.Spread.SlowTenthSeconds != number(row[5]) {
				t.Errorf("%s reads of %s: %+v with %+v, and the guide says %v", row[0], row[1], st, st.Spread, row[2:])
			}
		}
		if !found {
			t.Errorf("the flow %s reads has no state %s", row[0], row[1])
		}
	}
	// Whether the pile grows: the answer the guide shows, each line of
	// its table, and every member of the answer explained.
	through := func(as fado.Principal, object string) (*fado.Throughput, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, "throughput", []byte(object))
		if err != nil {
			t.Fatalf("throughput %s: %v", object, err)
		}
		var got struct{ Throughput *fado.Throughput }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Throughput, shown.String()
	}
	byDay, shownDays := through(who["Ann"], `{"class": "Invoice", "by": "day"}`)
	if want := strings.TrimSuffix(strings.TrimPrefix(block("the throughput Ann sees"), "```jsonc\n"), "\n```"); shownDays != want {
		t.Errorf("the throughput Ann sees is\n%s\nand the guide shows\n%s", shownDays, want)
	}
	if viaCall, err := db.Throughput(ctx, "Invoice", fado.ThroughputAsk{By: fado.ThroughputDay}, ann); err != nil || !reflect.DeepEqual(viaCall, byDay) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", viaCall, err, byDay)
	}
	made := rows("made and finished")
	if len(made) != 5 {
		t.Fatalf("the guide asks for the throughput %d times, want 5", len(made))
	}
	for _, row := range made {
		th, _ := through(who[row[0]], row[1])
		periods := make([]string, len(th.Periods))
		for i, p := range th.Periods {
			periods[i] = fmt.Sprintf("%s %d/%d", p.From, p.Created, p.Finished)
		}
		if got := strings.Join(periods, ", "); got != row[2] {
			t.Errorf("%s sends %s and reads %s; the guide says %s", row[0], row[1], got, row[2])
		}
	}
	explained := map[string]bool{}
	for _, row := range rows("what a throughput says") {
		for _, member := range strings.Split(row[0], ", ") {
			explained[strings.Trim(member, "`")] = true
		}
	}
	told := map[string]bool{}
	for _, of := range []any{fado.Throughput{}, fado.ThroughputPeriod{}} {
		kind := reflect.TypeOf(of)
		for i := 0; i < kind.NumField(); i++ {
			member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			switch member {
			case "class", "class_version", "since", "until":
				continue // what the throughput is of
			}
			if !explained[member] {
				t.Errorf("the guide does not say what %s of a throughput says", member)
			}
			told[member] = true
		}
	}
	for member := range explained {
		if !told[member] {
			t.Errorf("the guide explains %s, which a throughput has not", member)
		}
	}
	// Which way documents went: the answer the guide shows, each line of
	// its table, and every member of the answer explained.
	ways := func(as fado.Principal, object string) (*fado.Paths, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, "paths", []byte(object))
		if err != nil {
			t.Fatalf("paths %s: %v", object, err)
		}
		var got struct{ Paths *fado.Paths }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Paths, shown.String()
	}
	annWays, shownWays := ways(who["Ann"], `{"class": "Invoice"}`)
	if want := strings.TrimSuffix(strings.TrimPrefix(block("the paths Ann sees"), "```jsonc\n"), "\n```"); shownWays != want {
		t.Errorf("the paths Ann sees are\n%s\nand the guide shows\n%s", shownWays, want)
	}
	if viaCall, err := db.Paths(ctx, "Invoice", fado.PathsAsk{}, ann); err != nil || !reflect.DeepEqual(viaCall, annWays) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", viaCall, err, annWays)
	}
	went := rows("the paths each sees")
	if len(went) != 4 {
		t.Fatalf("the guide asks for the paths %d times, want 4", len(went))
	}
	for _, row := range went {
		p, _ := ways(who[row[0]], row[1])
		listed := make([]string, len(p.Paths))
		for i, path := range p.Paths {
			listed[i] = fmt.Sprintf("%s: %d", strings.Join(path.States, ", "), path.Documents)
		}
		if got := strings.Join(listed, "; "); p.Documents != number(row[2]) || p.Others != number(row[3]) || got != row[4] {
			t.Errorf("%s sends %s and reads %d documents, %d others and %s; the guide says %s, %s and %s", row[0], row[1], p.Documents, p.Others, got, row[2], row[3], row[4])
		}
	}
	saidOfPaths := map[string]bool{}
	for _, row := range rows("what the paths say") {
		saidOfPaths[strings.Trim(row[0], "`")] = true
	}
	hasOfPaths := map[string]bool{}
	for _, of := range []any{fado.Paths{}, fado.Path{}} {
		kind := reflect.TypeOf(of)
		for i := 0; i < kind.NumField(); i++ {
			member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			switch member {
			case "class", "class_version", "since", "until":
				continue // what the paths are of
			}
			if !saidOfPaths[member] {
				t.Errorf("the guide does not say what %s of the paths says", member)
			}
			hasOfPaths[member] = true
		}
	}
	for member := range saidOfPaths {
		if !hasOfPaths[member] {
			t.Errorf("the guide explains %s, which the paths have not", member)
		}
	}
	// The documents behind a number (ADR-0099): the answer the guide
	// shows, the Go call's, each line of its table, and every member of
	// the answer explained.
	opened := func(as fado.Principal, command, object string) (*fado.Documents, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, command, []byte(object))
		if err != nil {
			t.Fatalf("%s %s: %v", command, object, err)
		}
		var got struct{ Documents *fado.Documents }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		if got.Documents == nil {
			t.Fatalf("%s %s answers no documents: %s", command, object, answer)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Documents, shown.String()
	}
	moved, shownMoved := opened(who["Ann"], "flow", `{"class": "Invoice", "documents": {"transition": "submit"}}`)
	if want := strings.TrimSuffix(strings.TrimPrefix(block("the moves along submit"), "```jsonc\n"), "\n```"); shownMoved != want {
		t.Errorf("the moves along submit Ann sees are\n%s\nand the guide shows\n%s", shownMoved, want)
	}
	if viaCall, err := db.FlowDocuments(ctx, "Invoice", fado.FlowPeriod{}, fado.DocumentsAsk{Transition: "submit"}, ann); err != nil || !reflect.DeepEqual(viaCall, moved) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", viaCall, err, moved)
	}
	behind := rows("the documents behind each number")
	if len(behind) != 9 {
		t.Fatalf("the guide opens %d numbers, want 9", len(behind))
	}
	for _, row := range behind {
		d, _ := opened(who[row[0]], row[1], `{"class": "Invoice", "documents": `+row[2]+`}`)
		ids := make([]string, len(d.Rows))
		for i, r := range d.Rows {
			ids[i] = r.ID
		}
		if got := strings.Join(ids, ", "); d.Count != number(row[3]) || got != row[4] {
			t.Errorf("%s opens %s %s to %d: %s; the guide says %s: %s", row[0], row[1], row[2], d.Count, got, row[3], row[4])
		}
	}
	saidOfDocuments := map[string]bool{}
	for _, row := range rows("what the documents say") {
		for _, member := range strings.Split(row[0], ", ") {
			saidOfDocuments[strings.Trim(member, "`")] = true
		}
	}
	hasOfDocuments := map[string]bool{}
	for _, of := range []any{fado.Documents{}, fado.DocumentRow{}} {
		kind := reflect.TypeOf(of)
		for i := 0; i < kind.NumField(); i++ {
			member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			if !saidOfDocuments[member] {
				t.Errorf("the guide does not say what %s of the documents says", member)
			}
			hasOfDocuments[member] = true
		}
	}
	for member := range saidOfDocuments {
		if !hasOfDocuments[member] {
			t.Errorf("the guide explains %s, which the documents have not", member)
		}
	}
	// Every number the guide's table of what can be opened names is
	// one the command opens.
	for _, row := range rows("what can be opened") {
		if _, err := db.Exec(ctx, who["Ann"], row[0], []byte(`{"class": "Invoice", "documents": `+row[1]+`}`)); err != nil {
			t.Errorf("%s does not open %s: %v", row[0], row[1], err)
		}
	}
	// Each caller sees their own.
	for _, row := range rows("who sees what") {
		p, known := who[row[0]]
		if !known {
			t.Fatalf("the guide has a caller %q", row[0])
		}
		f, _ := asked(p, `{"class": "Invoice"}`)
		if f.Created != number(row[1]) || in(f, "review") != number(row[2]) || in(f, "cancelled") != number(row[3]) || along(f, "submit", "draft") != number(row[4]) {
			t.Errorf("%s sees created %d, %d in review, %d cancelled, %d moves along submit, and the guide says %v",
				row[0], f.Created, in(f, "review"), in(f, "cancelled"), along(f, "submit", "draft"), row[1:])
		}
	}
	if len(rows("who sees what")) != len(who) {
		t.Error("the guide's table of who sees what lacks a caller")
	}
	// A period.
	for _, row := range rows("a period") {
		f, _ := asked(who["Ann"], row[0])
		if f.Created != number(row[1]) || along(f, "submit", "draft") != number(row[2]) || along(f, "cancel", "draft") != number(row[3]) || in(f, "review") != number(row[4]) {
			t.Errorf("%s: created %d, %d along submit, %d along cancel, %d in review, and the guide says %v",
				row[0], f.Created, along(f, "submit", "draft"), along(f, "cancel", "draft"), in(f, "review"), row[1:])
		}
	}
	// A deleted document is in no number.
	if err := db.Delete(ctx, "Invoice", "B-2", bob); err != nil {
		t.Fatal(err)
	}
	if f, _ := asked(who["Ann"], `{"class": "Invoice"}`); f.Created != 3 || in(f, "review") != 0 || along(f, "submit", "draft") != 2 {
		t.Errorf("after a delete Ann sees created %d, %d in review, %d along submit", f.Created, in(f, "review"), along(f, "submit", "draft"))
	}
}

func TestGuide_ChangeAClass(t *testing.T) {
	_, _, classes := guideParts(t, "change-a-class.md")
	if len(classes) != 2 {
		t.Fatalf("the guide shows %d classes, want the class before and after", len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	ann := person("ann")
	if cls, err := db.DefineClass(ctx, classes[0], setup); err != nil || cls.Version != 1 {
		t.Fatalf("the class in use: %v", err)
	}
	make := func(subject string) string {
		t.Helper()
		doc, err := db.Create(ctx, "Ticket", fado.Values{"subject": subject}, ann)
		if err != nil {
			t.Fatal(err)
		}
		return doc.ID
	}
	a, b, c := make("A"), make("B"), make("C")
	if _, err := db.Transition(ctx, "Ticket", c, "close", nil, ann); err != nil {
		t.Fatal(err)
	}
	if cls, err := db.DefineClass(ctx, classes[1], setup); err != nil || cls.Version != 2 {
		t.Fatalf("the class with a priority: %v", err)
	}
	is := func(step, id string, version int, has bool) *fado.Document {
		t.Helper()
		doc, err := db.Get(ctx, "Ticket", id, ann)
		if err != nil {
			t.Fatal(err)
		}
		_, got := doc.Values["priority"]
		if doc.ClassVersion != version || got != has {
			t.Errorf("%s: of version %d, with a priority %v; the guide says version %d, %v", step, doc.ClassVersion, got, version, has)
		}
		return doc
	}
	is("A, untouched", a, 1, false)
	if _, err := db.Set(ctx, "Ticket", a, fado.Values{"subject": "A, reworded"}, ann); err != nil {
		t.Fatal(err)
	}
	if doc := is("A, after a change", a, 2, true); doc.Values["priority"] != nil || doc.Values["urgent"] != false {
		t.Errorf("A after a change: %v", doc.Values)
	}
	if n, err := db.Migrate(ctx, "Ticket", setup); err != nil || n != 1 {
		t.Errorf("migrating moved %d tickets: %v; B alone was left to move", n, err)
	}
	is("B, after the migration", b, 2, true)
	is("C, closed", c, 1, false)
	fresh, err := db.Create(ctx, "Ticket", fado.Values{"subject": "D"}, ann)
	if err != nil || fresh.ClassVersion != 2 || fresh.Values["priority"] != "low" {
		t.Errorf("a new ticket: %v %+v", err, fresh)
	}
	if defs, err := db.Definitions(ctx, "class", "Ticket"); err != nil || len(defs) != 2 {
		t.Errorf("the versions recorded: %v %d", err, len(defs))
	}
	// Going back to the first definition would remove a variable that
	// tickets now hold a value for.
	_, err = db.DefineClass(ctx, classes[0], setup)
	if err == nil || !strings.Contains(err.Error(), "not_allowed") || !strings.Contains(err.Error(), "hold a value for urgent") {
		t.Errorf("removing a variable with values: %v", err)
	}
	// Nor does a variable with values change type.
	_, err = db.DefineClass(ctx, bytes.Replace(classes[1], []byte(`"subject":  {"type": "text", "required": true}`), []byte(`"subject":  {"type": "number", "required": true}`), 1), setup)
	if err == nil || !strings.Contains(err.Error(), "not_allowed") || !strings.Contains(err.Error(), "does not change type") {
		t.Errorf("changing the type of a variable with values: %v", err)
	}

	// A variable taken away and added again. A note joins the class, A
	// gets one and loses it, and the note is taken away: version 4.
	noted := func(note string) []byte {
		return bytes.Replace(classes[1], []byte(`"subject":  {"type": "text", "required": true},`), []byte(`"subject":  {"type": "text", "required": true}, `+note), 1)
	}
	version := func(step string, def []byte, want int) {
		t.Helper()
		cls, err := db.DefineClass(ctx, def, setup)
		if err != nil {
			t.Fatalf("%s: %v; the guide says it is allowed", step, err)
		}
		if cls.Version != want {
			t.Fatalf("%s: version %d, want %d", step, cls.Version, want)
		}
	}
	version("a note joins the class", noted(`"note": {"type": "text"},`), 3)
	for _, note := range []any{"call back", nil} {
		if _, err := db.Set(ctx, "Ticket", a, fado.Values{"note": note}, ann); err != nil {
			t.Fatal(err)
		}
	}
	version("the note is taken away", classes[1], 4)
	// With another type over what A once held, it is a change of type.
	_, err = db.DefineClass(ctx, noted(`"note": {"type": "number"},`), setup)
	if err == nil || !strings.Contains(err.Error(), "not_allowed") || !strings.Contains(err.Error(), "comes back with another type") {
		t.Errorf("the note comes back a number: %v", err)
	}
	// With the type it had it is that variable again: blank on A, and
	// A's earlier version reads as it was written.
	version("the note comes back", noted(`"note": {"type": "text"},`), 5)
	doc, err := db.Set(ctx, "Ticket", a, fado.Values{"subject": "A, once more"}, ann)
	if err != nil || doc.ClassVersion != 5 || doc.Values["note"] != nil {
		t.Errorf("A under the version with the note again: %v %+v", err, doc)
	}
	past, err := db.History(ctx, "Ticket", a, ann)
	held := false
	for _, row := range past {
		held = held || row.Values["note"] == "call back"
	}
	if err != nil || !held {
		t.Errorf("no earlier version of A reads its note: %v", err)
	}
	// A variable no document ever held a value for comes back with any type.
	version("a flag joins the class", noted(`"note": {"type": "text"}, "flag": {"type": "bool"},`), 6)
	version("the flag is taken away", noted(`"note": {"type": "text"},`), 7)
	version("the flag comes back a text", noted(`"note": {"type": "text"}, "flag": {"type": "text"},`), 8)
}

func TestGuide_ActOutside(t *testing.T) {
	_, actions, classes := guideParts(t, "act-outside.md")
	if len(actions) != 1 || len(classes) != 1 {
		t.Fatalf("the guide shows %d actions and %d classes", len(actions), len(classes))
	}
	var calls []string
	notify := func(_ context.Context, call *fado.ActionCall) (fado.Values, error) {
		calls = append(calls, call.Args["channel"].(string)+": "+call.Args["text"].(string))
		return nil, nil
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{
		Outbox:  fado.OutboxOptions{Manual: true},
		Actions: map[string]fado.ActionFunc{"team.notify": notify},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.DefineAction(ctx, actions[0], setup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineClass(ctx, classes[0], setup); err != nil {
		t.Fatal(err)
	}
	ann := person("ann")
	inv, err := db.Create(ctx, "Invoice", fado.Values{"number": "FV-17"}, ann)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Invoice", inv.ID, "approve", nil, ann); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("the function was called before the worker ran: %v", calls)
	}
	if _, err := db.Drain(ctx, setup); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0] != "#finance: Approved: FV-17" {
		t.Errorf("after the worker ran: %v", calls)
	}
	if _, err := db.Drain(ctx, setup); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 {
		t.Errorf("the worker ran again and the function was called %d times", len(calls))
	}
	events, err := db.Events(ctx, "Invoice", inv.ID, ann)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range events {
		kinds = append(kinds, e.Kind)
	}
	if got := strings.Join(kinds, ", "); got != "created, transition, action_run" {
		t.Errorf("the log: %s", got)
	}
}

// The guide on the version a command saw (ADR-0078, item 2): the table
// of the guide played step by step, the command and the refusal it
// shows sent and compared, and the batch of its last section.
func TestGuide_ActOnWhatYouRead(t *testing.T) {
	const guide = "act-on-what-you-read.md"
	tables, _, classes := guideParts(t, guide)
	if len(tables) != 1 || len(classes) != 1 {
		t.Fatalf("the guide shows %d tables and %d classes; want one of each", len(tables), len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	if _, err := db.DefineTable(ctx, tables[0], setup); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ImportRows(ctx, "Limits", []fado.Values{{"grade": "B", "limit": "10000.00"}}, person("tess", "treasury")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DefineClass(ctx, classes[0], setup); err != nil {
		t.Fatal(err)
	}
	ola, tomek := person("ola"), person("tomek", "managers")
	file := func(id string) {
		t.Helper()
		if _, err := db.Create(ctx, "Purchase", fado.Values{"number": id, "amount": "9000.00", "grade": "B"}, ola, fado.WithID(id)); err != nil {
			t.Fatal(err)
		}
		if d, err := db.Transition(ctx, "Purchase", id, "file", nil, ola); err != nil || d.Version != 2 {
			t.Fatalf("Ola files %s: %v, %v", id, d, err)
		}
	}
	file("P-7")
	read := func(what string, version int64, amount string) {
		t.Helper()
		d, err := db.Get(ctx, "Purchase", "P-7", tomek)
		if err != nil || d.Version != version || d.Values["amount"] != amount || d.Values["limit"] != "10000.00" {
			t.Fatalf("%s: %v, %v; the guide says version %d, %s against 10000.00", what, d, err, version, amount)
		}
	}
	read("Tomek reads P-7", 2, "9000.00")
	if d, err := db.Set(ctx, "Purchase", "P-7", fado.Values{"amount": "9900.00"}, ola); err != nil || d.Version != 3 {
		t.Fatalf("Ola corrects the amount: %v, %v", d, err)
	}

	// The command the guide shows, and the answer it shows.
	data, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	blocks := regexp.MustCompile("(?s)```jsonc?\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1)
	var command, refusal, batch []byte
	for i, m := range blocks {
		switch {
		case bytes.Contains(m[1], []byte(`"version": 2`)) && i+1 < len(blocks):
			command, refusal = m[1], blocks[i+1][1]
		case bytes.Contains(m[1], []byte(`"versions"`)):
			batch = m[1]
		}
	}
	if command == nil || batch == nil {
		t.Fatal("the guide shows no command with a version, or no batch with versions")
	}
	tomekIs := fado.Principal{ID: "tomek", Kind: fado.ActorPerson, Groups: []string{"managers"}}
	got, err := db.Exec(ctx, tomekIs, "transition", command)
	want(t, "Tomek approves, and says he read version 2", err, "stale_version")
	var shown, answered any
	if json.Unmarshal(refusal, &shown) != nil || json.Unmarshal(got, &answered) != nil || !reflect.DeepEqual(shown, answered) {
		t.Errorf("the refusal is\n%s\nand the guide shows\n%s", got, refusal)
	}
	read("Tomek reads P-7 again", 3, "9900.00")
	approve := func() (*fado.Document, error) {
		return db.Transition(ctx, "Purchase", "P-7", "approve", nil, tomek, fado.Saw(3), fado.Key("approve-P-7"))
	}
	if d, err := approve(); err != nil || d.Version != 4 || d.State != "approved" {
		t.Fatalf("Tomek approves, and says he read version 3: %v, %v", d, err)
	}
	if d, err := approve(); err != nil || d.Version != 4 {
		t.Fatalf("the same approval sent again with its key: %v, %v", d, err)
	}
	events, err := db.Events(ctx, "Purchase", "P-7", tomek)
	if err != nil {
		t.Fatal(err)
	}
	var log []string
	for _, e := range events {
		log = append(log, strings.TrimSpace(e.Kind+" "+e.Name)+" saw "+strconv.FormatInt(e.SeenVersion, 10))
	}
	if got := strings.Join(log, "; "); got != "created saw 0; transition file saw 0; set saw 0; transition approve saw 3" {
		t.Errorf("the log: %s", got)
	}
	// A caller who may not read the document learns nothing from the
	// version: the guide's class lets everyone read, so the proof of that
	// line is the store's own test.

	// Many documents at once: the batch the guide shows.
	for _, id := range []string{"P-1", "P-2", "P-3"} {
		file(id)
	}
	if _, err := db.Set(ctx, "Purchase", "P-2", fado.Values{"amount": "9100.00"}, ola); err != nil {
		t.Fatal(err)
	}
	said := func(out []byte) string {
		var answer struct {
			Outcomes []struct {
				ID       string `json:"id"`
				Document *struct {
					State string `json:"state"`
				} `json:"document"`
				Refusal *struct {
					Code string `json:"code"`
				} `json:"refusal"`
			} `json:"outcomes"`
		}
		if err := json.Unmarshal(out, &answer); err != nil {
			t.Fatal(err)
		}
		var parts []string
		for _, o := range answer.Outcomes {
			if o.Refusal != nil {
				parts = append(parts, o.ID+" refused "+o.Refusal.Code)
			} else {
				parts = append(parts, o.ID+" "+o.Document.State)
			}
		}
		return strings.Join(parts, "; ")
	}
	const outcome = "P-1 approved; P-2 refused stale_version; P-3 approved"
	for _, name := range []string{"preview_many", "transition_many"} {
		out, err := db.Exec(ctx, tomekIs, name, batch)
		if err != nil || said(out) != outcome {
			t.Errorf("%s: %s, %v; the guide says %s", name, said(out), err, outcome)
		}
	}
	// In Go the same batch names 0 for none.
	file("P-4")
	moved, err := db.TransitionMany(ctx, "Purchase", "approve", []string{"P-2", "P-4"}, nil, tomek, fado.SawEach([]int64{3, 0}))
	if err != nil || !moved[0].Moved() || !moved[1].Moved() {
		t.Errorf("the batch in Go: %v, %v", moved, err)
	}
}

// The guide on who may bring a value again (ADR-0078, item 3): the
// table of the guide played, and the refusal it shows compared.
func TestGuide_WhoMayBringAValueAgain(t *testing.T) {
	const guide = "who-may-bring-a-value-again.md"
	tables, _, classes := guideParts(t, guide)
	if len(tables) != 1 || len(classes) != 1 {
		t.Fatalf("the guide shows %d tables and %d classes; want one of each", len(tables), len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	tess := person("tess", "treasury")
	limit := func(amount string) {
		t.Helper()
		if _, err := db.ImportRows(ctx, "Limits", []fado.Values{{"grade": "B", "limit": amount}}, tess); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.DefineTable(ctx, tables[0], setup); err != nil {
		t.Fatal(err)
	}
	limit("10000.00")
	if _, err := db.DefineClass(ctx, classes[0], setup); err != nil {
		t.Fatal(err)
	}
	ola, tomek := person("ola"), person("tomek", "managers")
	if _, err := db.Create(ctx, "Purchase", fado.Values{"number": "P-7", "amount": "9000.00", "grade": "B"}, ola, fado.WithID("P-7")); err != nil {
		t.Fatal(err)
	}
	// Ola is no manager, and the move brings the limit all the same.
	if d, err := db.Transition(ctx, "Purchase", "P-7", "file", nil, ola); err != nil || d.Values["limit"] != "10000.00" {
		t.Fatalf("Ola files the purchase: %v, %v", d, err)
	}
	limit("5000.00")

	piotrIs := fado.Principal{ID: "piotr", Kind: fado.ActorPerson}
	got, err := db.Exec(ctx, piotrIs, "refresh", []byte(`{"class": "Purchase", "id": "P-7", "variables": ["limit"]}`))
	want(t, "Piotr refreshes limit", err, "forbidden, variable limit")
	data, err2 := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err2 != nil {
		t.Fatal(err2)
	}
	var refusal []byte
	for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1) {
		if bytes.Contains(m[1], []byte(`"error"`)) {
			refusal = m[1]
		}
	}
	var shown, answered any
	if refusal == nil || json.Unmarshal(refusal, &shown) != nil || json.Unmarshal(got, &answered) != nil || !reflect.DeepEqual(shown, answered) {
		t.Errorf("the refusal is\n%s\nand the guide shows\n%s", got, refusal)
	}

	piotr := fado.As(piotrIs)
	d, err := db.Refresh(ctx, "Purchase", "P-7", nil, piotr)
	want(t, "Piotr refreshes the purchase, naming no variable", err, "allowed")
	if err == nil && (d.Values["limit"] != "10000.00" || d.Computed["checked"].Version != d.Version || d.Computed["limit"].Version == d.Version) {
		t.Errorf("after Piotr's refresh the limit is %v, worked out at version %d of %d; the guide says checked is brought and the limit stays", d.Values["limit"], d.Computed["limit"].Version, d.Version)
	}
	d, err = db.Refresh(ctx, "Purchase", "P-7", []string{"limit"}, tomek)
	want(t, "Tomek refreshes limit", err, "allowed")
	if err == nil && d.Values["limit"] != "5000.00" {
		t.Errorf("after Tomek's refresh the limit is %v; the guide says 5000.00", d.Values["limit"])
	}
	if _, err := db.Transition(ctx, "Purchase", "P-7", "return", nil, tomek); err != nil {
		t.Fatal(err)
	}
	_, err = db.Refresh(ctx, "Purchase", "P-7", []string{"limit"}, tomek)
	want(t, "Tomek refreshes limit of a draft", err, "forbidden, variable limit")
}

// The guide on what a condition needs (ADR-0078, item 4): the thirteen
// steps of its table, the refusal it shows, and the purchase version by
// version.
func TestGuide_BringWhatAConditionNeeds(t *testing.T) {
	const guide = "bring-what-a-condition-needs.md"
	tables, _, classes := guideParts(t, guide)
	if len(tables) != 1 || len(classes) != 1 {
		t.Fatalf("the guide shows %d tables and %d classes; want one of each", len(tables), len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	tess := person("tess", "treasury")
	limit := func(step, amount string) {
		t.Helper()
		_, err := db.ImportRows(ctx, "Limits", []fado.Values{{"grade": "B", "limit": amount}}, tess)
		want(t, step, err, "allowed")
	}
	if _, err := db.DefineTable(ctx, tables[0], setup); err != nil {
		t.Fatal(err)
	}
	limit("the limit of grade B is 10,000.00", "10000.00")
	if _, err := db.DefineClass(ctx, classes[0], setup); err != nil {
		t.Fatal(err)
	}
	ola, tomek, piotr := person("ola"), person("tomek", "managers"), person("piotr")
	at := func(step string, d *fado.Document, err error, version int64) {
		t.Helper()
		if err != nil || d.Version != version {
			t.Fatalf("%s: %v, %v; the guide says version %d", step, d, err, version)
		}
	}
	d, err := db.Create(ctx, "Purchase", fado.Values{"number": "P-7", "amount": "9000.00", "grade": "B"}, ola, fado.WithID("P-7"))
	at("1, Ola writes purchase P-7", d, err, 1)
	d, err = db.Transition(ctx, "Purchase", "P-7", "file", nil, ola)
	at("2, Ola files it", d, err, 2)
	d, err = db.Get(ctx, "Purchase", "P-7", tomek)
	at("3, Tomek reads P-7", d, err, 2)
	if d.Values["amount"] != "9000.00" || d.Values["limit"] != "10000.00" {
		t.Errorf("3: %v against %v", d.Values["amount"], d.Values["limit"])
	}
	d, err = db.Set(ctx, "Purchase", "P-7", fado.Values{"amount": "9900.00"}, ola)
	at("4, Ola corrects the amount", d, err, 3)
	_, err = db.Transition(ctx, "Purchase", "P-7", "approve", nil, tomek, fado.Saw(2))
	want(t, "5, Tomek approves, and says he read version 2", err, "stale_version")
	_, err = db.Refresh(ctx, "Purchase", "P-7", []string{"limit"}, piotr)
	want(t, "6, Piotr refreshes limit", err, "forbidden, variable limit")
	limit("7, Tess lowers the limit", "5000.00")

	got, err := db.Exec(ctx, fado.Principal{ID: "tomek", Kind: fado.ActorPerson, Groups: []string{"managers"}}, "transition",
		[]byte(`{"class": "Purchase", "id": "P-7", "transition": "approve", "version": 3}`))
	want(t, "8, Tomek reads version 3 and approves it", err, "guard_false")
	data, rerr := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if rerr != nil {
		t.Fatal(rerr)
	}
	var refusal []byte
	for _, m := range regexp.MustCompile("(?s)```json\r?\n(.*?)\r?\n```").FindAllSubmatch(data, -1) {
		if bytes.Contains(m[1], []byte(`"error"`)) {
			refusal = m[1]
		}
	}
	var shown, answered any
	if refusal == nil || json.Unmarshal(refusal, &shown) != nil || json.Unmarshal(got, &answered) != nil || !reflect.DeepEqual(shown, answered) {
		t.Errorf("the refusal of step 8 is\n%s\nand the guide shows\n%s", got, refusal)
	}
	// The listing brings the limit too: approve is closed, though the
	// purchase still holds 10,000.00.
	open, err := db.Transitions(ctx, "Purchase", "P-7", tomek)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range open {
		if tr.Name == "approve" && (tr.Enabled || tr.Code != "guard_false") {
			t.Errorf("after step 7 the listing says of approve: %+v", tr)
		}
	}
	d, err = db.Refresh(ctx, "Purchase", "P-7", []string{"limit"}, tomek)
	at("9, Tomek refreshes limit", d, err, 4)
	d, err = db.Set(ctx, "Purchase", "P-7", fado.Values{"amount": "4900.00"}, ola)
	at("10, Ola corrects the amount", d, err, 5)
	d, err = db.Transition(ctx, "Purchase", "P-7", "approve", nil, tomek, fado.Saw(5))
	at("11, Tomek reads version 5 and approves it", d, err, 6)
	if d.State != "approved" {
		t.Errorf("11: the purchase is %s", d.State)
	}
	limit("12, Tess raises the limit", "20000.00")
	d, err = db.Get(ctx, "Purchase", "P-7", piotr)
	at("13, Piotr reads P-7", d, err, 6)
	if d.State != "approved" || d.Values["amount"] != "4900.00" || d.Values["limit"] != "5000.00" {
		t.Errorf("13: %s, %v against %v", d.State, d.Values["amount"], d.Values["limit"])
	}

	// The purchase, version by version, as the second table has it.
	type held struct {
		state, amount, limit string
		worked               int64
	}
	for version, w := range map[int64]held{
		1: {"draft", "9000.00", "", 0}, 2: {"review", "9000.00", "10000.00", 2}, 3: {"review", "9900.00", "10000.00", 2},
		4: {"review", "9900.00", "5000.00", 4}, 5: {"review", "4900.00", "5000.00", 4}, 6: {"approved", "4900.00", "5000.00", 6},
	} {
		h, err := db.Version(ctx, "Purchase", "P-7", version, tomek)
		if err != nil {
			t.Fatal(err)
		}
		limit, _ := h.Values["limit"].(string)
		if h.State != w.state || h.Values["amount"] != w.amount || limit != w.limit || h.Computed["limit"].Version != w.worked {
			t.Errorf("version %d holds %s, %v, limit %q worked out at %d; the guide says %+v", version, h.State, h.Values["amount"], limit, h.Computed["limit"].Version, w)
		}
	}
	events, err := db.Events(ctx, "Purchase", "P-7", tomek)
	if err != nil {
		t.Fatal(err)
	}
	if last := events[len(events)-1]; last.Name != "approve" || last.SeenVersion != 5 {
		t.Errorf("the event of version 6: %+v", last)
	}
	// The guard written with the lookup in it is refused.
	looks := bytes.Replace(classes[0], []byte(`NOT ISBLANK(limit) AND amount <= limit`), []byte(`amount <= LOOKUP(Limits, limit, grade = THIS.grade)`), 1)
	if _, err := db.DefineClass(ctx, looks, setup); fado.ErrorCode(err) != "bad_definition" || !strings.Contains(err.Error(), "not_allowed") || !strings.Contains(err.Error(), "/transitions/2/guard") {
		t.Errorf("a guard that looks in the table is answered: %v", err)
	}
}

// The guide on a list that is kept (ADR-0078, item 5): the seven steps
// of its table.
func TestGuide_KeepTheLinesADecisionStoodOn(t *testing.T) {
	const guide = "keep-the-lines-a-decision-stood-on.md"
	_, _, classes := guideParts(t, guide)
	if len(classes) != 2 {
		t.Fatalf("the guide shows %d classes; want the invoice and the order", len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	// The two classes name each other, so they are defined in one call.
	if _, err := db.DefineClasses(ctx, classes, setup); err != nil {
		t.Fatal(err)
	}
	jan, piotr, ewa := person("jan", "sales"), person("piotr", "sales"), person("ewa", "finance")
	if _, err := db.Create(ctx, "Order", fado.Values{"number": "ORD-17"}, jan, fado.WithID("ORD-17")); err != nil {
		t.Fatal(err)
	}
	owners := map[string]fado.Option{"FV-1": jan, "FV-2": jan, "FV-3": piotr}
	for id, net := range map[string]string{"FV-1": "1000.00 PLN", "FV-2": "250.00 PLN", "FV-3": "70.00 PLN"} {
		if _, err := db.Create(ctx, "Invoice", fado.Values{"number": id, "order": "Order:ORD-17", "net": net}, owners[id], fado.WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	// lines says the list as number:state, in its order.
	lines := func(v any) string {
		rows, _ := v.([]any)
		var out []string
		for _, r := range rows {
			row, _ := r.(map[string]any)
			out = append(out, row["number"].(string)+":"+row["state"].(string))
		}
		return strings.Join(out, " ")
	}
	const drafts, paid = "FV-1:draft FV-2:draft FV-3:draft", "FV-1:paid FV-2:paid FV-3:paid"

	d, err := db.Get(ctx, "Order", "ORD-17", jan)
	if err != nil || d.Version != 1 || lines(d.Values["settled"]) != "" {
		t.Fatalf("1, Jan reads ORD-17: %v, %v", d, err)
	}
	_, err = db.Transition(ctx, "Order", "ORD-17", "close", nil, jan)
	want(t, "2, Jan closes ORD-17", err, "guard_false")
	var refusal *fado.Error
	if !errors.As(err, &refusal) || refusal.Brought == nil || lines((*refusal.Brought)["settled"]) != drafts {
		t.Errorf("2: the refusal brought %v; the guide says the three invoices, in draft", refusal)
	}
	_, err = db.Refresh(ctx, "Order", "ORD-17", []string{"settled"}, jan)
	want(t, "3, Jan refreshes settled", err, "forbidden, variable settled")
	d, err = db.Refresh(ctx, "Order", "ORD-17", []string{"settled"}, ewa)
	want(t, "4, Ewa refreshes settled", err, "allowed")
	if err == nil && (d.Version != 2 || lines(d.Values["settled"]) != drafts || d.Values["unpaid"] != 3.0 || d.Values["billed"] != "1320.00 PLN") {
		t.Errorf("4: version %d, %s, unpaid %v, billed %v", d.Version, lines(d.Values["settled"]), d.Values["unpaid"], d.Values["billed"])
	}
	for id, owner := range owners {
		if _, err := db.Transition(ctx, "Invoice", id, "file", nil, owner); err != nil {
			t.Fatalf("5, file %s: %v", id, err)
		}
		if _, err := db.Transition(ctx, "Invoice", id, "approve", nil, ewa); err != nil {
			t.Fatalf("5, approve %s: %v", id, err)
		}
	}
	d, err = db.Get(ctx, "Order", "ORD-17", jan)
	if err != nil || d.Version != 2 || lines(d.Values["settled"]) != drafts || d.Values["unpaid"] != 3.0 || d.Computed["settled"].Version != 2 {
		t.Errorf("6, Jan reads ORD-17: %v, %v; the guide says version 2 still, three lines in draft", d, err)
	}
	d, err = db.Transition(ctx, "Order", "ORD-17", "close", nil, jan)
	want(t, "7, Jan closes ORD-17", err, "allowed")
	if err == nil && (d.Version != 3 || d.State != "closed" || lines(d.Values["settled"]) != paid || d.Values["unpaid"] != 0.0) {
		t.Errorf("7: version %d, %s, %s, unpaid %v", d.Version, d.State, lines(d.Values["settled"]), d.Values["unpaid"])
	}
	// The history has the list of each version.
	for version, w := range map[int64]string{1: "", 2: drafts, 3: paid} {
		h, err := db.Version(ctx, "Order", "ORD-17", version, jan)
		if err != nil || lines(h.Values["settled"]) != w {
			t.Errorf("version %d holds %q, %v; want %q", version, lines(h.Values["settled"]), err, w)
		}
	}
	// Nobody sets it.
	_, err = db.Set(ctx, "Order", "ORD-17", fado.Values{"settled": []any{}}, jan)
	if fado.ErrorCode(err) != "terminal" {
		// The order is closed, which is told first; an open order says
		// read_only, which the store's own test holds.
		t.Errorf("a set of the list of a closed order: %v", err)
	}
}

// The guide on where a value comes from (ADR-0099, part 2): the table
// and the classes are the guide's own, the story its table, and each
// answer it shows is the one Dan gets.
func TestGuide_WhereAValueComesFrom(t *testing.T) {
	const guide = "where-a-value-comes-from.md"
	text, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(text), "\r\n", "\n")
	block := func(mark string) string {
		t.Helper()
		_, after, found := strings.Cut(page, "<!-- "+mark+" -->\n")
		if !found {
			t.Fatalf("the guide has nothing marked %q", mark)
		}
		part, _, _ := strings.Cut(after, "\n\n")
		return part
	}
	code := func(mark string) string {
		t.Helper()
		b := block(mark)
		b = strings.TrimPrefix(strings.TrimPrefix(b, "```jsonc\n"), "```json\n")
		return strings.TrimSuffix(b, "\n```")
	}
	rows := func(mark string) [][]string {
		t.Helper()
		var out [][]string
		for i, line := range strings.Split(block(mark), "\n") {
			if i < 2 {
				continue
			}
			cells := strings.Split(strings.Trim(line, "|"), "|")
			for j := range cells {
				cells[j] = strings.Trim(strings.TrimSpace(cells[j]), "`")
			}
			out = append(out, cells)
		}
		return out
	}
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC).Unix())
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Now: func() time.Time { return time.Unix(clock.Load(), 0).UTC() }, Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	if _, err := db.DefineTable(ctx, []byte(code("the table")), setup); err != nil {
		t.Fatal(err)
	}
	// Each class names the next, so the first two are made bare first.
	for _, def := range []string{
		`{"name": "Region", "title": "name", "variables": {"name": {"type": "text", "required": true}}, "states": {"initial": "open", "list": ["open"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`,
		`{"name": "Customer", "title": "name", "variables": {"name": {"type": "text", "required": true}}, "states": {"initial": "open", "list": ["open"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`,
		code("the invoice"), code("the customer"), code("the region"),
	} {
		if _, err := db.DefineClass(ctx, []byte(def), setup); err != nil {
			t.Fatalf("a class of the guide is refused: %v", err)
		}
	}
	tess, ann, piotr, dan := person("tess", "treasury"), person("ann", "sales"), person("piotr", "sales"), person("dan", "leads")
	must := func(_ *fado.Document, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	at := func(day, hour int) { clock.Store(time.Date(2026, 12, day, hour, 0, 0, 0, time.UTC).Unix()) }
	if _, err := db.ImportRows(ctx, "Rates", []fado.Values{{"currency": "EUR", "rate": "4.2500"}, {"currency": "PLN", "rate": "1.0000"}}, tess); err != nil {
		t.Fatal(err)
	}
	must(db.Create(ctx, "Region", fado.Values{"name": "North"}, dan, fado.WithID("north")))
	must(db.Create(ctx, "Customer", fado.Values{"name": "Acme", "region": "Region:north"}, dan, fado.WithID("Acme")))
	must(db.Create(ctx, "Customer", fado.Values{"name": "Borg", "region": "Region:north"}, dan, fado.WithID("Borg")))
	for _, inv := range []struct {
		who                            fado.Option
		id, customer, amount, currency string
	}{{ann, "INV-17", "Acme", "300.00", "EUR"}, {piotr, "INV-18", "Acme", "2000.00", "PLN"}, {ann, "INV-19", "Borg", "500.00", "EUR"}} {
		must(db.Create(ctx, "Invoice", fado.Values{"number": inv.id, "customer": "Customer:" + inv.customer, "amount": inv.amount, "currency": inv.currency}, inv.who, fado.WithID(inv.id)))
		must(db.Transition(ctx, "Invoice", inv.id, "file", nil, inv.who))
	}
	at(3, 3)
	must(db.Refresh(ctx, "Customer", "Acme", nil, dan))
	must(db.Refresh(ctx, "Customer", "Borg", nil, dan))
	at(3, 4)
	must(db.Refresh(ctx, "Region", "north", nil, dan))
	at(3, 10)
	if _, err := db.ImportRows(ctx, "Rates", []fado.Values{{"currency": "EUR", "rate": "4.3100"}}, tess); err != nil {
		t.Fatal(err)
	}
	at(3, 11)
	must(db.Set(ctx, "Invoice", "INV-18", fado.Values{"amount": "2200.00"}, piotr))
	at(3, 12)

	who := map[string]fado.Principal{
		"Dan":   {ID: "dan", Kind: fado.ActorPerson, Groups: []string{"leads"}},
		"Piotr": {ID: "piotr", Kind: fado.ActorPerson, Groups: []string{"sales"}},
	}
	asked := func(as fado.Principal, object string) (*fado.Lineage, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, "lineage", []byte(object))
		if err != nil {
			t.Fatalf("lineage %s: %v", object, err)
		}
		var got struct{ Lineage *fado.Lineage }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Lineage, shown.String()
	}
	for mark, object := range map[string]string{
		"north":      `{"class": "Region", "id": "north", "variable": "sales"}`,
		"acme":       `{"class": "Customer", "id": "Acme", "variable": "invoiced"}`,
		"the net":    `{"class": "Invoice", "id": "INV-17", "variable": "net"}`,
		"the rate":   `{"class": "Invoice", "id": "INV-17", "variable": "rate"}`,
		"the amount": `{"class": "Invoice", "id": "INV-17", "variable": "amount"}`,
	} {
		if _, shown := asked(who["Dan"], object); shown != code(mark) {
			t.Errorf("Dan asks %s and is answered\n%s\nand the guide shows\n%s", object, shown, code(mark))
		}
	}
	direct, err := db.Lineage(ctx, "Customer", "Acme", "invoiced", fado.LineageAsk{}, dan)
	viaCommand, _ := asked(who["Dan"], `{"class": "Customer", "id": "Acme", "variable": "invoiced"}`)
	if a, b := mustMarshal(t, direct), mustMarshal(t, viaCommand); err != nil || a != b {
		t.Errorf("the Go call answers %s (%v), and the command %s", a, err, b)
	}
	for _, row := range rows("acme for piotr") {
		l, _ := asked(who[row[0]], `{"class": "Customer", "id": "Acme", "variable": "invoiced"}`)
		ids := []string{}
		for _, p := range l.Lookups[0].Parts {
			ids = append(ids, p.ID)
		}
		hidden := ""
		if h := l.Lookups[0].Hidden; h != nil {
			hidden = fmt.Sprintf("%d, together %v", h.Count, h.Value)
		}
		if got := strings.Join(ids, ", "); got != row[1] || hidden != row[2] {
			t.Errorf("%s reads the parts %s and hidden %q; the guide says %s and %q", row[0], got, hidden, row[1], row[2])
		}
	}
	for _, row := range rows("in the past") {
		l, _ := asked(who["Dan"], row[0])
		if fmt.Sprint(l.Value) != row[1] || fmt.Sprintf("version %d", l.Since.Version) != row[2] {
			t.Errorf("%s answers %v since version %d; the guide says %s, %s", row[0], l.Value, l.Since.Version, row[1], row[2])
		}
	}
	said := map[string]bool{}
	for _, row := range rows("what lineage says") {
		for _, member := range strings.Split(row[0], ", ") {
			said[strings.Trim(member, "`")] = true
		}
	}
	has := map[string]bool{}
	for _, of := range []any{fado.Lineage{}, fado.LineageMoment{}, fado.LineageVariable{}, fado.LineageLookup{}, fado.LineagePart{}, fado.LineageHidden{}, fado.LineageChanged{}, fado.LineageChange{}} {
		kind := reflect.TypeOf(of)
		for i := 0; i < kind.NumField(); i++ {
			if !kind.Field(i).IsExported() {
				continue // not on the wire
			}
			member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			if !said[member] {
				t.Errorf("the guide does not say what %s of %s says", member, kind.Name())
			}
			has[member] = true
		}
	}
	for member := range said {
		if !has[member] {
			t.Errorf("the guide explains %s, which lineage has not", member)
		}
	}
}

// mustMarshal writes a value as its JSON, for a test to compare.
func mustMarshal(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The guide on what waits for somebody: its two classes, what happened,
// the answer Ann gets, and what each of the four is told.
func TestGuide_SeeWhatWaitsForYou(t *testing.T) {
	const guide = "see-what-waits-for-you.md"
	monday := time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC)
	var hours atomic.Int64
	o := fado.Options{Now: func() time.Time { return monday.Add(time.Duration(hours.Load()) * time.Hour) }}
	o.Outbox.Manual = true
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	_, _, classes := guideParts(t, guide)
	if len(classes) != 2 {
		t.Fatalf("the guide shows %d classes, want the expense and the request", len(classes))
	}
	for _, class := range classes {
		if _, err := db.DefineClass(ctx, class, setup); err != nil {
			t.Fatalf("a class of %s is refused: %v", guide, err)
		}
	}
	who := map[string]fado.Principal{
		"Jan": {ID: "jan", Kind: fado.ActorPerson, Groups: []string{"staff"}},
		"Ola": {ID: "ola", Kind: fado.ActorPerson, Groups: []string{"staff"}},
		"Ann": {ID: "ann", Kind: fado.ActorPerson, Groups: []string{"approvers"}},
		"Bob": {ID: "bob", Kind: fado.ActorPerson, Groups: []string{"approvers"}},
	}
	jan, ola := fado.As(who["Jan"]), fado.As(who["Ola"])
	must := func(_ *fado.Document, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	// What happened, as the guide's table tells it.
	must(db.Create(ctx, "Expense", fado.Values{"what": "taxi", "amount": "40.00"}, jan, fado.WithID("E-1")))
	hours.Store(1)
	must(db.Create(ctx, "Expense", fado.Values{"what": "hotel", "amount": "300.00"}, jan, fado.WithID("E-2")))
	must(db.Transition(ctx, "Expense", "E-2", "submit", nil, jan))
	hours.Store(2)
	must(db.Create(ctx, "Expense", fado.Values{"what": "lunch", "amount": "25.00"}, ola, fado.WithID("E-3")))
	must(db.Transition(ctx, "Expense", "E-3", "submit", nil, ola))
	hours.Store(3)
	must(db.Create(ctx, "Request", fado.Values{"what": "desk", "total": "900.00", "approver": "ann"}, jan, fado.WithID("R-1")))
	must(db.Transition(ctx, "Request", "R-1", "send", nil, jan))
	hours.Store(24)
	must(db.Create(ctx, "Request", fado.Values{"what": "lamp", "total": "60.00", "approver": "bob"}, ola, fado.WithID("R-2")))
	must(db.Transition(ctx, "Request", "R-2", "send", nil, ola))
	hours.Store(25)

	text, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(text), "\r\n", "\n")
	block := func(mark string) string {
		t.Helper()
		_, after, found := strings.Cut(page, "<!-- "+mark+" -->\n")
		if !found {
			t.Fatalf("the guide has nothing marked %q", mark)
		}
		part, _, _ := strings.Cut(after, "\n\n")
		return part
	}
	rows := func(mark string) [][]string {
		t.Helper()
		var out [][]string
		for i, line := range strings.Split(block(mark), "\n") {
			if i < 2 {
				continue
			}
			cells := strings.Split(strings.Trim(line, "|"), "|")
			for j := range cells {
				cells[j] = strings.TrimSpace(cells[j])
			}
			out = append(out, cells)
		}
		return out
	}
	asked := func(as fado.Principal, object string) (*fado.Waiting, string) {
		t.Helper()
		answer, err := db.Exec(ctx, as, "waiting", []byte(object))
		if err != nil {
			t.Fatalf("waiting %s: %v", object, err)
		}
		var got struct{ Waiting *fado.Waiting }
		if err := json.Unmarshal(answer, &got); err != nil {
			t.Fatal(err)
		}
		var shown bytes.Buffer
		if err := json.Indent(&shown, answer, "", "  "); err != nil {
			t.Fatal(err)
		}
		return got.Waiting, shown.String()
	}

	// The answer the guide shows is the answer Ann gets, and the Go call
	// answers the same.
	viaCommand, shown := asked(who["Ann"], `{}`)
	if want := strings.TrimSuffix(strings.TrimPrefix(block("what waits for Ann"), "```jsonc\n"), "\n```"); shown != want {
		t.Errorf("what waits for Ann is\n%s\nand the guide shows\n%s", shown, want)
	}
	direct, err := db.Waiting(ctx, fado.WaitingAsk{}, fado.As(who["Ann"]))
	if err != nil || !reflect.DeepEqual(direct, viaCommand) {
		t.Errorf("the Go call answers %+v (%v), and the command %+v", direct, err, viaCommand)
	}
	if first := direct.Documents[0]; first.ID != "E-2" || first.Since != monday.Add(time.Hour).Unix() {
		t.Errorf("the guide says E-2 has waited since Monday at 10:00, and the answer %+v", first)
	}

	// What each of the four is told.
	told := rows("who is told what")
	if len(told) != len(who) {
		t.Errorf("the guide tells of %d people, want %d", len(told), len(who))
	}
	for _, row := range told {
		p, known := who[row[0]]
		if !known {
			t.Fatalf("the guide tells of %q", row[0])
		}
		got, _ := asked(p, `{}`)
		ids := []string{}
		for _, d := range got.Documents {
			ids = append(ids, "`"+d.ID+"`")
		}
		said := "none"
		if len(ids) > 0 {
			said = strings.Join(ids, ", ")
		}
		if said != row[1] || got.For != p.ID || int(got.Count) != len(ids) {
			t.Errorf("%s is told %s (for %s, count %d), and the guide says %s", row[0], said, got.For, got.Count, row[1])
		}
	}

	// Every member of the answer is in the guide's two tables, and they
	// name no other.
	for mark, kinds := range map[string][]any{
		"what a member says":   {fado.Waiting{}, fado.WaitingClass{}},
		"what a document says": {fado.WaitingDocument{}},
	} {
		named := map[string]bool{}
		for _, row := range rows(mark) {
			for _, member := range strings.Split(row[0], ", ") {
				named[strings.Trim(member, "`")] = true
			}
			// The members of a class in which something waits are named
			// in the words of its row. Those of a transition are the
			// command transitions's, and its chapter says them.
			if mark == "what a member says" {
				for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(row[1], -1) {
					named[m[1]] = true
				}
			}
		}
		has := map[string]bool{}
		for _, of := range kinds {
			kind := reflect.TypeOf(of)
			for i := 0; i < kind.NumField(); i++ {
				member, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
				has[member] = true
				if !named[member] {
					t.Errorf("%s: the guide does not say what %s is", mark, member)
				}
			}
		}
		for member := range named {
			if !has[member] {
				t.Errorf("%s: the guide names %s, which the answer does not have", mark, member)
			}
		}
	}

	// What the guide says of the lines. An expense with no amount waits
	// for its author, and its submit is not enabled until he types one.
	must(db.Create(ctx, "Expense", fado.Values{"what": "tram"}, jan, fado.WithID("E-9")))
	got, _ := asked(who["Jan"], `{"class": "Expense"}`)
	for _, d := range got.Documents {
		switch {
		case d.ID == "E-9" && (!d.Change || len(d.Transitions) != 1 || d.Transitions[0].Name != "submit" || d.Transitions[0].Enabled || d.Transitions[0].Code != "guard_false"):
			t.Errorf("the expense with no amount: %+v", d)
		case d.ID == "E-1" && (!d.Change || len(d.Transitions) != 1 || d.Transitions[0].Name != "submit" || !d.Transitions[0].Enabled):
			t.Errorf("the expense with an amount: %+v", d)
		}
	}
	if len(got.Documents) != 2 {
		t.Errorf("Jan's expenses: %+v", got.Documents)
	}
	// A page and a class, as the guide asks them.
	if got, _ := asked(who["Ann"], `{"class": "Request", "limit": 10}`); len(got.Documents) != 1 || got.Documents[0].ID != "R-1" || got.More {
		t.Errorf("Ann's requests: %+v", got)
	}
	// A database opened this way keeps no users: a call for somebody
	// else is refused, as the guide says.
	_, err = db.Waiting(ctx, fado.WaitingAsk{}, fado.As(fado.Principal{ID: "bob", Kind: fado.ActorPerson, For: "ann"}))
	var refusal *fado.Error
	if !errors.As(err, &refusal) || (refusal.Code != "forbidden" && refusal.Code != "not_supported") {
		t.Errorf("a call for somebody in a database that keeps no users: %v", err)
	}
}

func TestGuide_AskSeveralPeople(t *testing.T) {
	const guide = "ask-several-people.md"
	_, _, classes := guideParts(t, guide)
	if len(classes) != 2 {
		t.Fatalf("the guide shows %d classes; want the review and the vendor", len(classes))
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	// The two classes name each other, so they are defined in one call.
	if _, err := db.DefineClasses(ctx, classes, setup); err != nil {
		t.Fatal(err)
	}
	pat := person("pat", "staff", "purchasing")
	fred, lena := person("fred", "staff", "reviewers"), person("lena", "staff", "reviewers")
	drain := func() {
		t.Helper()
		if _, err := db.Drain(ctx, setup); err != nil {
			t.Fatal(err)
		}
	}
	state := func(class, id string) string {
		t.Helper()
		doc, err := db.Get(ctx, class, id, pat)
		if err != nil {
			t.Fatal(err)
		}
		return doc.State
	}
	reply := func(id, name string, as fado.Option) error {
		_, err := db.Transition(ctx, "VendorReview", id, name, nil, as)
		drain()
		return err
	}
	last := func(class, id string) *fado.Event {
		t.Helper()
		events, err := db.Events(ctx, class, id, pat)
		if err != nil || len(events) == 0 {
			t.Fatal(err)
		}
		return events[len(events)-1]
	}
	submit := func(id, name string, reviewers ...any) {
		t.Helper()
		if _, err := db.Create(ctx, "Vendor", fado.Values{"name": name, "reviewers": reviewers}, pat, fado.WithID(id)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Transition(ctx, "Vendor", id, "submit", nil, pat); err != nil {
			t.Fatal(err)
		}
		drain()
	}

	submit("V-1", "Nordtex", "fred", "lena")
	if got := state("Vendor", "V-1"); got != "in_review" {
		t.Errorf("Nordtex submitted is %s", got)
	}
	for _, id := range []string{"V-1-fred", "V-1-lena"} {
		if got := state("VendorReview", id); got != "asked" {
			t.Errorf("%s is %s", id, got)
		}
	}
	want(t, "Lena agrees to Fred's review", reply("V-1-fred", "agree", lena), "forbidden at /access/transition/agree")
	want(t, "Fred agrees to his", reply("V-1-fred", "agree", fred), "allowed")
	if got := state("Vendor", "V-1"); got != "in_review" {
		t.Errorf("after one of two Nordtex is %s", got)
	}
	agreed, err := db.Live(ctx, "Vendor", "V-1", "agreed", pat)
	if err != nil || fmt.Sprint(agreed.Value) != "1" {
		t.Errorf("Nordtex's agreed: %+v %v", agreed, err)
	}
	_, err = db.Transition(ctx, "Vendor", "V-1", "all_agreed", nil, pat)
	want(t, "Pat takes all_agreed himself", err, "forbidden")
	want(t, "Lena agrees to hers", reply("V-1-lena", "agree", lena), "allowed")
	if got := state("Vendor", "V-1"); got != "approved" {
		t.Errorf("after both Nordtex is %s", got)
	}
	moved, hers := last("Vendor", "V-1"), last("VendorReview", "V-1-lena")
	if moved.Name != "all_agreed" || moved.ActorID != "lena" || moved.CauseEventID != hers.ID {
		t.Errorf("Nordtex moved by %s as %s caused by %q, want all_agreed as lena caused by %q", moved.Name, moved.ActorID, moved.CauseEventID, hers.ID)
	}

	submit("V-2", "Baltic Steel", "fred", "lena", "paul")
	want(t, "Fred declines his", reply("V-2-fred", "decline", fred), "allowed")
	if got := state("Vendor", "V-2"); got != "refused" {
		t.Errorf("after a no Baltic Steel is %s", got)
	}
	// Its history: the move, then one action_run for each review the rule
	// withdrew, and no failure.
	events, err := db.Events(ctx, "Vendor", "V-2", pat)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range events[5:] {
		kinds = append(kinds, e.Kind+" "+e.Name)
	}
	if got := strings.Join(kinds, ", "); got != "transition one_declined, action_run transition, action_run transition" {
		t.Errorf("Baltic Steel's history after its three reviews were made: %s", got)
	}
	for id, wanted := range map[string]string{"V-2-fred": "declined", "V-2-lena": "withdrawn", "V-2-paul": "withdrawn"} {
		if got := state("VendorReview", id); got != wanted {
			t.Errorf("%s is %s, want %s", id, got, wanted)
		}
	}
	want(t, "Lena agrees to her withdrawn review", reply("V-2-lena", "agree", lena), "wrong_state")
}

// The guide "Give a state to an agent" (ADR-0143): its class with the
// word, its table of who does what, what waiting answers the agent, and
// that the same class without the word answers the same.
func TestGuide_AStateAnAgentWorks(t *testing.T) {
	const guide = "a-state-an-agent-works.md"
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	text, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	page := strings.ReplaceAll(string(text), "\r\n", "\n")
	class := string(guideClass(t, guide))
	var with struct {
		States struct {
			Agent map[string]struct {
				Instruction string `json:"instruction"`
			} `json:"agent"`
		} `json:"states"`
	}
	if err := json.Unmarshal([]byte(class), &with); err != nil || with.States.Agent["coding"].Instruction == "" {
		t.Fatalf("the class of the guide gives coding no instruction: %v", err)
	}
	instruction := with.States.Agent["coding"].Instruction
	word := regexp.MustCompile(`(?s),\s*"agent": \{.*?\}\s*\}`).FindString(class)
	if word == "" || !strings.Contains(word, instruction) {
		t.Fatalf("the word of the class is not where the test takes it out: %q", word)
	}
	without := strings.Replace(class, word, "", 1)

	// play answers what each step of the guide's table is answered, with
	// the class as given.
	play := func(def string) ([]string, *fado.DB) {
		t.Helper()
		var minutes atomic.Int64
		o := fado.Options{Now: func() time.Time { return start.Add(time.Duration(minutes.Load()) * time.Minute) }}
		o.Outbox.Manual = true
		db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), o)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		ctx := context.Background()
		if _, err := db.DefineClass(ctx, []byte(def), setup); err != nil {
			t.Fatalf("the class is refused: %v", err)
		}
		dan := person("dan")
		agent := fado.As(fado.Principal{ID: "ap-agent", Kind: fado.ActorAgent})
		said := []string{}
		step := func(what string, err error) {
			said = append(said, what+": "+answer(err))
		}
		file := func(id string) {
			t.Helper()
			minutes.Add(60)
			if _, err := db.Create(ctx, "Invoice", fado.Values{"number": id, "supplier": "Paper Mill", "what": "Printer paper, 20 boxes", "total": "840.00 PLN"}, dan, fado.WithID(id)); err != nil {
				t.Fatal(err)
			}
			_, err := db.Transition(ctx, "Invoice", id, "file", nil, dan)
			step("Dan files "+id, err)
		}
		file("FV-1")
		_, err = db.Transition(ctx, "Invoice", "FV-1", "coded", nil, dan)
		step("Dan takes coded", err)
		_, err = db.Set(ctx, "Invoice", "FV-1", fado.Values{"cost_centre": "Dan's"}, dan)
		step("Dan writes the cost centre", err)
		_, err = db.Transition(ctx, "Invoice", "FV-1", "coded", nil, agent)
		step("ap-agent takes coded, with no cost centre written", err)
		_, err = db.Set(ctx, "Invoice", "FV-1", fado.Values{"total": "1.00 PLN"}, agent)
		step("ap-agent writes the total", err)
		return said, db
	}
	said, db := play(class)
	ctx := context.Background()
	dan, ann := person("dan"), person("ann", "finance")
	theAgent := fado.Principal{ID: "ap-agent", Kind: fado.ActorAgent}
	agent := fado.As(theAgent)

	// What waits for the agent, as the guide shows it.
	_, shown, found := strings.Cut(page, "<!-- what waits for the agent -->\n```jsonc\n")
	if !found {
		t.Fatal("the guide has nothing marked: what waits for the agent")
	}
	shown, _, _ = strings.Cut(shown, "\n```")
	w, err := db.Waiting(ctx, fado.WaitingAsk{}, agent)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := json.Marshal(w)
	var a, b any
	if err := json.Unmarshal([]byte(shown), &a); err != nil {
		t.Fatalf("the answer the guide shows is no JSON: %v", err)
	}
	json.Unmarshal(got, &b)
	if !reflect.DeepEqual(a, b) {
		t.Errorf("waiting answers the agent\n%s\nand the guide shows\n%s", got, shown)
	}
	// Ann is told the same words, and her own step.
	forAnn, err := db.Waiting(ctx, fado.WaitingAsk{}, ann)
	if err != nil {
		t.Fatal(err)
	}
	if len(forAnn.Documents) != 1 || forAnn.Documents[0].Change || len(forAnn.Documents[0].Transitions) != 1 || forAnn.Documents[0].Transitions[0].Name != "take_over" ||
		len(forAnn.Classes) != 1 || forAnn.Classes[0].Agent["coding"].Instruction != instruction {
		t.Errorf("what waits for Ann: %+v", forAnn)
	}

	// The rest of the table.
	step := func(what string, err error) { said = append(said, what+": "+answer(err)) }
	_, err = db.Set(ctx, "Invoice", "FV-1", fado.Values{"cost_centre": "410 Office"}, agent)
	step("ap-agent writes the cost centre", err)
	_, err = db.Transition(ctx, "Invoice", "FV-1", "coded", nil, agent)
	step("ap-agent takes coded", err)
	_, err = db.Transition(ctx, "Invoice", "FV-1", "approve", nil, ann)
	step("Ann approves FV-1", err)
	for _, id := range []string{"FV-2", "FV-3"} {
		if _, err := db.Create(ctx, "Invoice", fado.Values{"number": id, "supplier": "Paper Mill", "what": "Printer paper, 20 boxes", "total": "840.00 PLN"}, dan, fado.WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Transition(ctx, "Invoice", "FV-2", "file", nil, dan)
	step("Dan files FV-2", err)
	_, err = db.Transition(ctx, "Invoice", "FV-2", "take_over", nil, ann)
	step("Ann takes FV-2 over", err)
	_, err = db.Transition(ctx, "Invoice", "FV-2", "cannot_code", fado.Values{"note": "too late"}, agent)
	step("ap-agent takes cannot_code on FV-2", err)
	wantSaid := []string{
		"Dan files FV-1: allowed",
		"Dan takes coded: forbidden at /access/transition/coded",
		"Dan writes the cost centre: forbidden, variable cost_centre",
		"ap-agent takes coded, with no cost centre written: guard_false",
		"ap-agent writes the total: forbidden, variable total",
		"ap-agent writes the cost centre: allowed",
		"ap-agent takes coded: allowed",
		"Ann approves FV-1: allowed",
		"Dan files FV-2: allowed",
		"Ann takes FV-2 over: allowed",
		"ap-agent takes cannot_code on FV-2: wrong_state",
	}
	if !reflect.DeepEqual(said, wantSaid) {
		t.Errorf("the table of the guide is answered\n%v\nand the guide says\n%v", said, wantSaid)
	}
	// Each row of the guide's table is one of these, in its order.
	rows := regexp.MustCompile("(?m)^\\| (Dan|Ann|`ap-agent`) \\| (.*?) \\| (.*?) \\|$").FindAllStringSubmatch(page, -1)
	if len(rows) != len(wantSaid)+1 {
		t.Errorf("the guide's table has %d rows, and the test plays %d and the move by time", len(rows), len(wantSaid))
	}
	for i, row := range rows {
		if i >= len(wantSaid) {
			break
		}
		_, answered, _ := strings.Cut(wantSaid[i], ": ")
		code, _, _ := strings.Cut(answered, " ")
		code = strings.TrimSuffix(code, ",")
		if answered == "allowed" {
			if row[3] != "allowed" {
				t.Errorf("row %d of the guide says %q, and the engine allows it", i+1, row[3])
			}
		} else if !strings.Contains(row[3], "`"+code+"`") {
			t.Errorf("row %d of the guide says %q, and the engine answers %s", i+1, row[3], answered)
		}
	}

	// The log names the agent, and its kind.
	events, err := db.Events(ctx, "Invoice", "FV-1", dan)
	if err != nil {
		t.Fatal(err)
	}
	named := 0
	for _, e := range events {
		if e.Kind == "set" || e.Name == "coded" {
			named++
			if e.ActorID != "ap-agent" || e.ActorKind != fado.ActorAgent {
				t.Errorf("the log of the agent's step: %+v", e)
			}
		}
	}
	if named != 2 {
		t.Errorf("the log of FV-1 has %d steps of the agent, want the cost centre and coded", named)
	}

	// The same class without the word answers the first steps the same:
	// the word changes none (ADR-0143, item 4).
	plain, plainDB := play(without)
	if !reflect.DeepEqual(plain, wantSaid[:len(plain)]) {
		t.Errorf("without the word the first steps are answered\n%v\nand with it\n%v", plain, wantSaid[:len(plain)])
	}
	pw, err := plainDB.Waiting(ctx, fado.WaitingAsk{}, agent)
	if err != nil || len(pw.Documents) != 1 || len(pw.Classes) != 1 || pw.Classes[0].Agent != nil {
		t.Errorf("without the word, what waits for the agent: %v %+v", err, pw)
	}
}

// The way back by time of the guide "Give a state to an agent": an
// invoice the agent does not release moves by itself, as the move of
// whoever began the wait.
func TestGuide_AStateAnAgentWorks_TheWayBackByTime(t *testing.T) {
	start := time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)
	var minutes atomic.Int64
	db := guideDB(t, "a-state-an-agent-works.md", fado.Options{Now: func() time.Time { return start.Add(time.Duration(minutes.Load()) * time.Minute) }})
	ctx := context.Background()
	dan := person("dan")
	if _, err := db.Create(ctx, "Invoice", fado.Values{"number": "FV-3", "supplier": "Paper Mill", "what": "Printer paper, 20 boxes", "total": "840.00 PLN"}, dan, fado.WithID("FV-3")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Invoice", "FV-3", "file", nil, dan); err != nil {
		t.Fatal(err)
	}
	in := func(after int64, state string) {
		t.Helper()
		minutes.Store(after)
		if _, err := db.Drain(ctx, setup); err != nil {
			t.Fatal(err)
		}
		doc, err := db.Get(ctx, "Invoice", "FV-3", dan)
		if err != nil {
			t.Fatal(err)
		}
		if doc.State != state {
			t.Errorf("after %d minutes FV-3 is in %s, and the guide says %s", after, doc.State, state)
		}
	}
	in(29, "coding")
	in(30, "to_code_by_hand")
	events, err := db.Events(ctx, "Invoice", "FV-3", dan)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Name != "took_too_long" || last.Origin != "timer" || last.ActorID != "dan" {
		t.Errorf("the event of the move by time: %+v", last)
	}
}

// TestGuide_MakeAndSaveByName plays the guide on makings and moves that
// stay (ADR-0131): the check of the record, made as a draft and made
// asked, saved in draft alone, and a payment that makes its check by
// itself and on the clock.
func TestGuide_MakeAndSaveByName(t *testing.T) {
	const guide = "make-and-save-by-name.md"
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	var days atomic.Int64
	now := func() time.Time { return start.AddDate(0, 0, int(days.Load())) }
	// The Ministry lists the accounts that end in 0.
	var requests atomic.Int64
	ministry := func(_ context.Context, call *fado.ActionCall) (fado.Values, error) {
		answer := "NIE"
		if account, _ := call.Args["account"].(string); strings.HasSuffix(account, "0") {
			answer = "TAK"
		}
		return fado.Values{"answer": answer, "request_id": fmt.Sprintf("req-%d", requests.Add(1)), "asked_at": "2026-12-21 10:00:00"}, nil
	}
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Now: now, Outbox: fado.OutboxOptions{Manual: true},
		Actions: map[string]fado.ActionFunc{"whitelist.check": ministry}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	ctx := context.Background()
	_, actions, classes := guideParts(t, guide)
	if len(actions) != 1 || len(classes) != 2 {
		t.Fatalf("the guide shows %d actions and %d classes", len(actions), len(classes))
	}
	if _, err := db.DefineAction(ctx, actions[0], setup); err != nil {
		t.Fatal(err)
	}
	for _, class := range classes {
		if _, err := db.DefineClass(ctx, class, setup); err != nil {
			t.Fatalf("a class of the guide is refused: %v", err)
		}
	}
	ann, bob := person("ann", "finance"), person("bob", "sales")
	question := func(account string) fado.Values {
		return fado.Values{"nip": "525-000-81-98", "account": account, "day": "2026-12-21"}
	}
	is := func(step, id, state string, version int64) {
		t.Helper()
		doc, err := db.Get(ctx, "WhitelistCheck", id, ann)
		if err != nil || doc.State != state || version != 0 && doc.Version != version {
			t.Errorf("%s: the check is %v, %v; the guide says %s, version %d", step, doc, err, state, version)
		}
	}

	// What it does.
	_, err = db.Create(ctx, "WhitelistCheck", question("10"), ann)
	want(t, "Ann creates by no making", err, "required at /transition")
	var refusal *fado.Error
	if !errors.As(err, &refusal) || !strings.Contains(refusal.Hint, "keep_draft") || !strings.Contains(refusal.Hint, "ask") {
		t.Errorf("the hint of a create that names no making: %v", err)
	}
	_, err = db.Create(ctx, "WhitelistCheck", question("10"), ann, fado.Making("correct"))
	want(t, "Ann creates by correct", err, "unknown_transition")
	_, err = db.Create(ctx, "WhitelistCheck", question("10"), bob, fado.Making("keep_draft"))
	want(t, "Bob creates by keep_draft", err, "forbidden, variable nip")
	check, err := db.Create(ctx, "WhitelistCheck", question("10"), ann, fado.Making("keep_draft"))
	want(t, "Ann creates by keep_draft", err, "allowed")
	if err != nil {
		t.Fatal(err)
	}
	is("made by keep_draft", check.ID, "draft", 1)
	if n, err := db.Drain(ctx, setup); err != nil || n != 0 || requests.Load() != 0 {
		t.Errorf("a draft asked the Ministry: %d actions, %v", n, err)
	}
	_, err = db.Transition(ctx, "WhitelistCheck", check.ID, "save", fado.Values{"account": "20"}, ann)
	want(t, "Ann saves the draft", err, "allowed")
	is("after the save", check.ID, "draft", 2)
	_, err = db.Set(ctx, "WhitelistCheck", check.ID, fado.Values{"account": "30"}, ann)
	want(t, "Ann sets a value of the draft", err, "allowed")
	is("after the set", check.ID, "draft", 3)
	_, err = db.Transition(ctx, "WhitelistCheck", check.ID, "ask", nil, ann)
	want(t, "Ann asks", err, "allowed")
	is("after ask", check.ID, "asked", 4)
	_, err = db.Set(ctx, "WhitelistCheck", check.ID, fado.Values{"account": "40"}, ann)
	want(t, "Ann sets a value of a check that is asked", err, "wrong_state")
	if _, err := db.Drain(ctx, setup); err != nil {
		t.Fatal(err)
	}
	is("after the Ministry's answer", check.ID, "on_the_list", 0)
	second, err := db.Create(ctx, "WhitelistCheck", question("11"), ann, fado.Making("ask"))
	want(t, "Ann creates by ask", err, "allowed")
	if err != nil {
		t.Fatal(err)
	}
	is("made by ask", second.ID, "asked", 1)
	if _, err := db.Drain(ctx, setup); err != nil {
		t.Fatal(err)
	}
	is("the second check after the answer", second.ID, "not_on_the_list", 0)

	// The history of the first check, as the guide's table writes it.
	events, err := db.Events(ctx, "WhitelistCheck", check.ID, ann)
	if err != nil {
		t.Fatal(err)
	}
	var got [][]string
	for _, e := range events {
		got = append(got, []string{e.Kind, e.Name})
	}
	if shown := rows(marked(t, page, "the events of the first check")); !reflect.DeepEqual(got, shown) {
		t.Errorf("the events of the first check are %v, and the guide shows %v", got, shown)
	}

	// What a screen is told: the makings of the preview.
	offered := func(as fado.Option) []string {
		t.Helper()
		p, err := db.Preview(ctx, "WhitelistCheck", "", question("10"), "", as)
		if err != nil {
			t.Fatal(err)
		}
		if p.Document.State != "" {
			t.Errorf("the preview of the class before a making is in %s", p.Document.State)
		}
		var out []string
		for _, m := range p.Makings {
			word := "enabled"
			if !m.Enabled {
				word = m.Code
			}
			out = append(out, "to "+m.To+", "+word)
		}
		return out
	}
	table := rows(marked(t, page, "the makings of the preview"))
	if got := append([]string{"Ann"}, offered(ann)...); !reflect.DeepEqual(got, table[0]) {
		t.Errorf("the makings Ann is offered: %v, and the guide shows %v", got, table[0])
	}
	if got := append([]string{"Bob"}, offered(bob)...); !reflect.DeepEqual(got, table[1]) {
		t.Errorf("the makings Bob is offered: %v, and the guide shows %v", got, table[1])
	}
	before, _ := db.Count(ctx, fado.Filter{Class: "WhitelistCheck"}, ann)
	p, err := db.Preview(ctx, "WhitelistCheck", "", question("10"), "ask", ann)
	if err != nil || p.Document.State != "asked" || len(p.Rules) != 1 || len(p.Rules[0].Actions) != 2 {
		t.Errorf("the preview of a making by ask: %v, %+v", err, p)
	}
	if after, _ := db.Count(ctx, fado.Filter{Class: "WhitelistCheck"}, ann); after != before {
		t.Errorf("a preview stored a check: %d, then %d", before, after)
	}

	// A payment that makes its check: by itself, and on the clock.
	checks := func() int64 {
		t.Helper()
		if _, err := db.Drain(ctx, setup); err != nil {
			t.Fatal(err)
		}
		n, err := db.Count(ctx, fado.Filter{Class: "WhitelistCheck", Where: `CREATEDBY() = "ann" AND day = DATE(2026, 12, 24)`}, ann)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	plan := func(amount, account string) {
		t.Helper()
		if _, err := db.Create(ctx, "Payment", fado.Values{"nip": "525-000-81-98", "account": account, "amount": amount, "pay_day": "2026-12-24"}, ann); err != nil {
			t.Fatal(err)
		}
	}
	plan("20000.00 PLN", "50")
	if n := checks(); n != 1 {
		t.Errorf("a large payment made %d checks, and the guide says one", n)
	}
	plan("500.00 PLN", "51")
	if n := checks(); n != 1 {
		t.Errorf("a small payment made a check before its time: %d checks", n)
	}
	days.Store(2)
	if n := checks(); n != 1 {
		t.Errorf("a small payment made a check after two days: %d checks", n)
	}
	days.Store(3)
	if n := checks(); n != 2 {
		t.Errorf("after three days there are %d checks, and the guide says the clock made the second", n)
	}
	// Nobody takes due by hand, and a class whose action names no making
	// of a class without create is refused when it is defined.
	third, _ := db.Create(ctx, "Payment", fado.Values{"nip": "1", "account": "52", "amount": "1.00 PLN", "pay_day": "2026-12-24"}, ann)
	_, err = db.Transition(ctx, "Payment", third.ID, "due", nil, ann)
	want(t, "Ann takes due by hand", err, "forbidden at /access/transition/due")
	unnamed := strings.Replace(strings.Replace(string(classes[1]), `"transition": "ask",`, ``, 1), `"name": "Payment"`, `"name": "Payment2"`, 1)
	var diags fado.Diagnostics
	if _, err := db.DefineClass(ctx, []byte(unnamed), setup); !errors.As(err, &diags) || !diags.Has("missing") {
		t.Errorf("a payment whose action names no making: %v", err)
	}
	// The variations: create kept beside the makings of the class, and
	// create written for its caption.
	class := string(classes[0])
	for name, variant := range map[string]string{
		"an initial state": strings.Replace(strings.Replace(class, `"states": {`, `"states": {
    "initial": "draft",`, 1), `"update": "FALSE",`, `"create": "INGROUP(\"finance\")", "update": "FALSE",`, 1),
		"create written": strings.Replace(strings.Replace(class, `"transitions": [`, `"transitions": [
    {"name": "create", "label": "Add", "from": "start", "to": "draft", "description": "Makes the check as a draft."},`, 1), `"keep_draft": "INGROUP(\"finance\")",`, `"keep_draft": "INGROUP(\"finance\")", "create": "INGROUP(\"finance\")",`, 1),
	} {
		variant = strings.Replace(variant, `"name": "WhitelistCheck"`, `"name": "WhitelistCheck2"`, 1)
		if variant == class {
			t.Fatalf("the variation %s changed nothing", name)
		}
		if diags := db.ValidateClass([]byte(variant)); len(withoutDescriptions(diags)) > 0 {
			t.Errorf("the variation %s is refused: %v", name, diags)
		}
	}
}

// TestGuide_ServeOutsideCallers plays the guide: an agent that customers
// call reads an order, and acts on it, only while it acts for the
// customer whose order it is (ADR-0050, ADR-0053, ADR-0127). The app and
// the two classes are the page's own, and the sample under
// examples/apps/customer-service holds the same; the agent's user, the
// question it asks and the substitution are sent as the page writes
// them; every row of the table happens, and the agent calls through
// Exec, as the doors of a server do, so that what it is answered is
// what an agent hears.
func TestGuide_ServeOutsideCallers(t *testing.T) {
	const guide = "serve-outside-callers.md"
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "guides", guide))
	if err != nil {
		t.Fatal(err)
	}
	// It is 09:00 on 1 December, as the page says: the substitution it
	// shows ends at 09:15.
	clock := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	// The database keeps its own users, as one that fadodb serve opens
	// does: the agent's user is made in it.
	db, err := fado.Open(filepath.Join(t.TempDir(), "guide.fado"), fado.Options{Now: func() time.Time { return clock }, Outbox: fado.OutboxOptions{Manual: true}, Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()

	// The app and the classes of the page, and the sample's files.
	apps := shownApps(page)
	_, _, classes := guideParts(t, guide)
	if len(apps) != 1 || len(classes) != 2 {
		t.Fatalf("the guide shows %d apps and %d classes", len(apps), len(classes))
	}
	same := func(a, b []byte) bool {
		var x, y any
		return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
	}
	for file, shown := range map[string][]byte{"app.json": []byte(apps[0]), "order.json": classes[0], "complaint.json": classes[1]} {
		kept, err := os.ReadFile(filepath.Join("..", "examples", "apps", "customer-service", file))
		if err != nil {
			t.Fatal(err)
		}
		if !same(kept, shown) {
			t.Errorf("examples/apps/customer-service/%s is not what the guide shows", file)
		}
	}
	if _, err := db.DefineApp(ctx, []byte(apps[0]), setup); err != nil {
		t.Fatalf("the app of the guide is refused: %v", err)
	}
	if _, err := db.DefineClasses(ctx, classes, setup); err != nil {
		t.Fatalf("the classes of the guide are refused: %v", err)
	}
	// The design skill shows the lines of the order, and they are these.
	skill, err := os.ReadFile(filepath.Join("..", "skills", "fadodb-design", "parts", "class.md"))
	if err != nil {
		t.Fatal(err)
	}
	var order struct {
		Access json.RawMessage `json:"access"`
	}
	if err := json.Unmarshal(classes[0], &order); err != nil {
		t.Fatal(err)
	}
	taught := false
	for _, m := range regexp.MustCompile("(?s)```jsonc\r?\n(.*?)\r?\n[ \t]*```").FindAllSubmatch(skill, -1) {
		var shown struct {
			Access json.RawMessage `json:"access"`
		}
		if json.Unmarshal([]byte("{"+string(m[1])+"}"), &shown) == nil && shown.Access != nil && same(shown.Access, order.Access) {
			taught = true
		}
	}
	if !taught {
		t.Error("skills/fadodb-design/parts/class.md does not show the lines of the guide's Order")
	}

	// What the page sends, each under its mark.
	marked := func(mark string) []byte {
		m := regexp.MustCompile("(?s)<!-- " + regexp.QuoteMeta(mark) + " -->\r?\n```jsonc\r?\n(.*?)\r?\n```").FindSubmatch(page)
		if m == nil {
			t.Fatalf("the guide has no block marked %q", mark)
		}
		return m[1]
	}
	// A row of the page's table, word for word.
	row := func(who, does, answered string) {
		t.Helper()
		if line := "| " + who + " | " + does + " | " + answered + " |"; !bytes.Contains(page, []byte(line)) {
			t.Errorf("the guide's table has no row %q", line)
		}
	}
	// A command sent as the doors send it, and its answer.
	call := func(p fado.Principal, command, object string) (map[string]json.RawMessage, error) {
		t.Helper()
		out, err := db.Exec(ctx, p, command, []byte(object))
		var answer map[string]json.RawMessage
		if err == nil {
			if e := json.Unmarshal(out, &answer); e != nil {
				t.Fatalf("%s answers %s: %v", command, out, e)
			}
		}
		return answer, err
	}
	message := func(err error) string {
		var refusal *fado.Error
		if errors.As(err, &refusal) {
			return refusal.Message
		}
		return ""
	}
	documents := func(answer map[string]json.RawMessage) []fado.Document {
		t.Helper()
		var docs []fado.Document
		if err := json.Unmarshal(answer["documents"], &docs); err != nil {
			t.Fatalf("the documents of an answer: %v", err)
		}
		return docs
	}
	document := func(answer map[string]json.RawMessage) fado.Document {
		t.Helper()
		var doc fado.Document
		if err := json.Unmarshal(answer["document"], &doc); err != nil {
			t.Fatalf("the document of an answer: %v", err)
		}
		return doc
	}

	// The people. Olga makes the agent's user as the page writes it, and
	// the agent calls as that user: what the database keeps of it is
	// what the test calls with.
	dan := person("dan", "sales")
	olga := fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators}}
	if _, err := call(olga, "create_user", string(marked("the agent's user"))); err != nil {
		t.Fatalf("Olga makes the agent's user: %v", err)
	}
	got, err := call(olga, "get_user", `{"id": "desk"}`)
	if err != nil {
		t.Fatal(err)
	}
	var kept struct {
		ID      string   `json:"id"`
		Kind    string   `json:"kind"`
		Groups  []string `json:"groups"`
		System  []string `json:"system_groups"`
		Outside bool     `json:"outside"`
	}
	if err := json.Unmarshal(got["user"], &kept); err != nil || kept.ID != "desk" || kept.Kind != fado.ActorAgent || !kept.Outside || len(kept.System) != 0 {
		t.Fatalf("the agent's user, as the database keeps it: %v %+v", err, kept)
	}
	desk := fado.Principal{ID: kept.ID, Kind: kept.Kind, Groups: kept.Groups, Outside: kept.Outside}
	// Neither customer is a user of the database.
	for _, customer := range []string{"C-1042", "C-2077"} {
		if _, err := call(olga, "get_user", `{"id": "`+customer+`"}`); err == nil {
			t.Errorf("%s is a user of the database, and the guide says a customer need not be", customer)
		}
	}

	// Dan has made the two orders.
	jans, err := db.Create(ctx, "Order", fado.Values{"number": "4711", "customer": "C-1042", "address": "ul. Lipowa 3, 00-001 Warszawa", "total": "249.00 PLN", "note": "Pays late."}, dan)
	if err != nil {
		t.Fatal(err)
	}
	evas, err := db.Create(ctx, "Order", fado.Values{"number": "4712", "customer": "C-2077", "address": "ul. Polna 9, 30-002 Kraków", "total": "80.00 PLN"}, dan)
	if err != nil {
		t.Fatal(err)
	}

	// The question of the page, and the same for nobody.
	ask := string(marked("the agent asks for the order"))
	alone := strings.Replace(ask, `, "for": "C-1042"`, "", 1)
	if alone == ask {
		t.Fatalf("the question of the guide names nobody it is for: %s", ask)
	}
	forJan := func(object string) string { return strings.TrimSuffix(object, "}") + `, "for": "C-1042"}` }

	row("`desk`", "asks for order 4711, for nobody", "allowed: no order")
	found, err := call(desk, "query", alone)
	if want(t, "desk asks for order 4711, for nobody", err, "allowed"); err == nil && len(documents(found)) != 0 {
		t.Errorf("desk, for nobody, is answered an order: %s", found["documents"])
	}

	row("`desk`, for C-1042", "asks for order 4711", "refused, `forbidden`: no substitution")
	_, err = call(desk, "query", ask)
	want(t, "desk, for C-1042, asks for order 4711", err, "forbidden")
	if !strings.Contains(message(err), "no substitution lets desk act for C-1042") {
		t.Errorf("the refusal of a for without a substitution says: %q", message(err))
	}
	// A program that calls in Go is told the place too.
	_, err = db.Get(ctx, "Order", jans.ID, fado.As(fado.Principal{ID: desk.ID, Kind: desk.Kind, Groups: desk.Groups, Outside: true, For: "C-1042"}))
	want(t, "desk, for C-1042, reads the order in Go", err, "forbidden at /principal/for")

	row("Olga", "records the substitution", "allowed; it is `active`")
	made, err := call(olga, "create", string(marked("the substitution")))
	if want(t, "Olga records the substitution", err, "allowed"); err != nil {
		t.FailNow()
	}
	sub := document(made)
	if reason, _ := sub.Values["reason"].(string); sub.State != fado.SubstitutionActive || sub.Values["by"] != "desk" || sub.Values["for"] != "C-1042" || sub.CreatedBy != "olga" || reason == "" {
		t.Fatalf("the substitution: %+v", sub)
	}

	row("`desk`, for C-1042", "asks for order 4711", "allowed: Jan's order, without the note of sales")
	found, err = call(desk, "query", ask)
	want(t, "desk, for C-1042, asks for order 4711", err, "allowed")
	if err == nil {
		docs := documents(found)
		if len(docs) != 1 || docs[0].ID != jans.ID || docs[0].Values["address"] != "ul. Lipowa 3, 00-001 Warszawa" || docs[0].Values["customer"] != "C-1042" {
			t.Fatalf("what desk is answered for Jan: %s", found["documents"])
		}
		if _, said := docs[0].Values["note"]; said {
			t.Errorf("desk, for Jan, reads the note of sales: %v", docs[0].Values)
		}
	}

	row("`desk`, for C-1042", "lists the orders", "allowed: Jan's order alone")
	found, err = call(desk, "query", forJan(`{"class": "Order"}`))
	if want(t, "desk, for C-1042, lists the orders", err, "allowed"); err == nil {
		if docs := documents(found); len(docs) != 1 || docs[0].ID != jans.ID {
			t.Errorf("the orders desk lists for Jan: %s", found["documents"])
		}
	}

	row("`desk`, for C-1042", "reads Eva's order by its id", "refused, `unknown_document`")
	_, err = call(desk, "get", forJan(`{"class": "Order", "id": "`+evas.ID+`"}`))
	want(t, "desk, for C-1042, reads Eva's order", err, "unknown_document")

	row("`desk`, for C-2077", "reads Eva's order", "refused, `forbidden`: no substitution")
	_, err = call(desk, "get", `{"class": "Order", "id": "`+evas.ID+`", "for": "C-2077"}`)
	want(t, "desk, for C-2077, reads Eva's order", err, "forbidden")

	// A refusal of the lines is said in the class's words, and the page
	// quotes the engine's own.
	said := func(step string, err error, code string) {
		t.Helper()
		want(t, step, err, code)
		if m := message(err); m == "" || !bytes.Contains(page, []byte("`"+m+"`")) {
			t.Errorf("%s: the engine says %q, and the guide does not quote it", step, m)
		}
		var refusal *fado.Error
		if errors.As(err, &refusal) && (refusal.Hint != "" || refusal.Path != "") {
			t.Errorf("%s: an outside caller is told the hint %q and the place %q", step, refusal.Hint, refusal.Path)
		}
	}
	row("`desk`, for C-1042", "ships Jan's order", "refused, `forbidden`: `Ship is not open to this caller while the Order is Placed. Sales hands the order to the carrier.`")
	_, err = call(desk, "transition", forJan(`{"class": "Order", "id": "`+jans.ID+`", "transition": "ship"}`))
	said("desk, for C-1042, ships Jan's order", err, "forbidden")

	row("`desk`, for C-1042", "changes the address", "refused, `forbidden`: `This Order cannot be changed by this caller.`")
	_, err = call(desk, "set", forJan(`{"class": "Order", "id": "`+jans.ID+`", "values": {"address": "ul. Inna 1, 00-002 Warszawa"}}`))
	said("desk, for C-1042, changes the address", err, "forbidden")

	row("`desk`, for C-1042", "files a complaint", "allowed; its customer is C-1042")
	made, err = call(desk, "create", forJan(`{"class": "Complaint", "values": {"about": "The lamp came broken.", "contact": "jan@example.com"}}`))
	if want(t, "desk, for C-1042, files a complaint", err, "allowed"); err != nil {
		t.FailNow()
	}
	his := document(made)
	if his.Values["customer"] != "C-1042" || his.CreatedBy != "desk" {
		t.Errorf("the complaint desk filed for Jan: %+v", his)
	}

	row("`desk`, for C-1042", "files a complaint and names C-2077 as its customer", "refused, `forbidden`, variable `customer`: `Customer cannot be changed by this caller while the Complaint is Filed.`")
	_, err = call(desk, "create", forJan(`{"class": "Complaint", "values": {"about": "It is late.", "customer": "C-2077"}}`))
	said("desk, for C-1042, files a complaint in Eva's name", err, "forbidden, variable customer")

	row("`desk`, for C-1042", "cancels Jan's order", "allowed")
	_, err = call(desk, "transition", forJan(`{"class": "Order", "id": "`+jans.ID+`", "transition": "cancel"}`))
	want(t, "desk, for C-1042, cancels Jan's order", err, "allowed")

	// The agent is shown nobody of the company (ADR-0151): the handler
	// is the class's to keep, who changed the complaint is the engine's,
	// and the users and the comments are closed to it.
	row("Dan", "takes Jan's complaint: he is its handler", "allowed")
	_, err = db.Set(ctx, "Complaint", his.ID, fado.Values{"handler": "dan"}, dan)
	want(t, "Dan takes Jan's complaint", err, "allowed")
	if _, err := db.Comment(ctx, "Complaint", his.ID, "He called twice before.", dan); err != nil {
		t.Fatalf("Dan notes something on the complaint: %v", err)
	}

	row("`desk`, for C-1042", "reads Jan's complaint", "allowed: without its handler, and without who changed it")
	got, err = call(desk, "get", forJan(`{"class": "Complaint", "id": "`+his.ID+`"}`))
	if want(t, "desk, for C-1042, reads Jan's complaint", err, "allowed"); err == nil {
		read := document(got)
		if _, said := read.Values["handler"]; said || read.UpdatedBy != "" || read.CreatedBy != "desk" || read.Version != 2 {
			t.Errorf("Jan's complaint, as desk reads it: %+v", read)
		}
		if strings.Contains(string(got["document"]), "dan") {
			t.Errorf("Jan's complaint names Dan to desk: %s", got["document"])
		}
	}
	if read, err := db.Get(ctx, "Complaint", his.ID, dan); err != nil || read.Values["handler"] != "dan" || read.UpdatedBy != "dan" {
		t.Errorf("Jan's complaint, as Dan reads it: %v %+v", err, read)
	}

	row("`desk`, for C-1042", "reads what happened to Jan's complaint", "allowed: it made it, for C-1042; then a person changed it")
	got, err = call(desk, "events", forJan(`{"class": "Complaint", "id": "`+his.ID+`"}`))
	if want(t, "desk, for C-1042, reads what happened", err, "allowed"); err == nil {
		var happened []fado.Event
		if e := json.Unmarshal(got["events"], &happened); e != nil || len(happened) != 2 ||
			happened[0].ActorID != "desk" || happened[0].ActorFor != "C-1042" ||
			happened[1].Kind != "set" || happened[1].ActorID != "" || happened[1].ActorKind != fado.ActorPerson {
			t.Errorf("what happened to Jan's complaint, as desk reads it: %v %s", e, got["events"])
		}
	}

	const closedToOutside = "This is not open to a caller that talks to people outside the company."
	row("`desk`", "lists the users", "refused, `forbidden`: `"+closedToOutside+"`")
	_, err = call(desk, "list_users", `{}`)
	said("desk lists the users", err, "forbidden")
	if message(err) != closedToOutside {
		t.Errorf("list_users refuses desk with %q", message(err))
	}

	row("`desk`, for C-1042", "reads the comments on Jan's complaint", "refused, `forbidden`, in the same words")
	_, err = call(desk, "comments", forJan(`{"class": "Complaint", "id": "`+his.ID+`"}`))
	want(t, "desk, for C-1042, reads the comments", err, "forbidden")
	if message(err) != closedToOutside {
		t.Errorf("comments refuses desk with %q", message(err))
	}

	row("`desk`", "files a complaint of somebody unknown", "allowed; it has no customer")
	made, err = call(desk, "create", `{"class": "Complaint", "values": {"about": "Nobody answers the phone.", "contact": "600 100 200"}}`)
	if want(t, "desk files a complaint of somebody unknown", err, "allowed"); err != nil {
		t.FailNow()
	}
	nobodys := document(made)
	if read, err := db.Get(ctx, "Complaint", nobodys.ID, dan); err != nil || read.Values["customer"] != nil {
		t.Errorf("the complaint of somebody unknown, as Dan reads it: %v %+v", err, read)
	}

	row("`desk`", "reads that complaint", "refused, `unknown_document`")
	_, err = call(desk, "get", `{"class": "Complaint", "id": "`+nobodys.ID+`"}`)
	want(t, "desk reads the complaint of somebody unknown", err, "unknown_document")
	_, err = call(desk, "get", forJan(`{"class": "Complaint", "id": "`+nobodys.ID+`"}`))
	want(t, "desk, for C-1042, reads the complaint of somebody unknown", err, "unknown_document")

	// "A blank equals a blank": the same class without the word that
	// keeps a blank customer out is read by everybody who acts for
	// nobody.
	loose := strings.Replace(string(classes[1]), `"name": "Complaint"`, `"name": "Loose"`, 1)
	loose = strings.Replace(loose, `(NOT ISBLANK(customer) AND customer = ACTINGFOR())`, `customer = ACTINGFOR()`, 1)
	if loose == string(classes[1]) || !strings.Contains(loose, `"read":   "customer = ACTINGFOR() OR`) {
		t.Fatal("the complaint of the guide no longer keeps a blank customer out in the words the test takes away")
	}
	if _, err := db.DefineClass(ctx, []byte(loose), setup); err != nil {
		t.Fatalf("the class without the word is refused: %v", err)
	}
	made, err = call(desk, "create", `{"class": "Loose", "values": {"about": "Nobody answers the phone."}}`)
	if err != nil {
		t.Fatal(err)
	}
	other := fado.Principal{ID: "another-agent", Kind: fado.ActorAgent, Outside: true}
	if _, err := call(other, "get", `{"class": "Loose", "id": "`+document(made).ID+`"}`); err != nil {
		t.Errorf("without NOT ISBLANK(customer) a caller who acts for nobody is refused a complaint of nobody, and the guide says it reads it: %v", err)
	}

	// The log says who acted, and for whom.
	events, err := db.Events(ctx, "Order", jans.ID, dan)
	if err != nil || len(events) != 2 || events[0].Kind != "created" || events[0].ActorID != "dan" ||
		events[1].Name != "cancel" || events[1].ActorID != "desk" || events[1].ActorKind != fado.ActorAgent || events[1].ActorFor != "C-1042" {
		t.Errorf("the log of Jan's order: %v %+v", err, events)
	}
	events, err = db.Events(ctx, "Complaint", his.ID, dan)
	if err != nil || len(events) != 3 || events[0].ActorID != "desk" || events[0].ActorFor != "C-1042" || events[1].ActorID != "dan" || events[2].Kind != "commented" {
		t.Errorf("the log of Jan's complaint: %v %+v", err, events)
	}
	// The substitution is evidence: nobody changes it or deletes it.
	admin := fado.As(olga)
	if _, err := db.Set(ctx, fado.SubstitutionClass, sub.ID, fado.Values{"until": "2027-01-01 00:00:00"}, admin); err == nil {
		t.Error("a substitution was changed")
	}
	if err := db.Delete(ctx, fado.SubstitutionClass, sub.ID, admin); err == nil {
		t.Error("a substitution was deleted")
	}
	// Nobody gives one to themselves, and an outside user cannot be a
	// database administrator.
	if _, err := call(desk, "create", `{"class": "Substitution", "values": {"by": "desk", "for": "C-2077", "reason": "The caller said so."}}`); err == nil {
		t.Error("the agent gave itself a substitution")
	}
	if _, err := call(olga, "set_user", `{"id": "desk", "system_groups": ["administrators"]}`); err == nil {
		t.Error("a user marked outside was given a system group")
	}

	// At 09:16 the substitution has ended.
	clock = clock.Add(16 * time.Minute)
	row("`desk`, for C-1042, at 09:16", "asks for order 4711", "refused, `forbidden`: the substitution ended")
	_, err = call(desk, "query", ask)
	want(t, "desk, for C-1042, asks at 09:16", err, "forbidden")
	if !strings.Contains(message(err), "ended at 2026-12-01 09:15:00") {
		t.Errorf("the refusal after the end says: %q", message(err))
	}

	row("Dan", "lists the orders and the complaints", "allowed: both orders, with the note, and both complaints")
	orders, err := db.Query(ctx, fado.Filter{Class: "Order"}, dan)
	if err != nil || len(orders) != 2 {
		t.Fatalf("Dan lists the orders: %v, %d", err, len(orders))
	}
	if read, err := db.Get(ctx, "Order", jans.ID, dan); err != nil || read.Values["note"] != "Pays late." || read.State != "cancelled" {
		t.Errorf("Dan reads Jan's order: %v %+v", err, read)
	}
	if complaints, err := db.Query(ctx, fado.Filter{Class: "Complaint"}, dan); err != nil || len(complaints) != 2 {
		t.Errorf("Dan lists the complaints: %v, %d", err, len(complaints))
	}
}
