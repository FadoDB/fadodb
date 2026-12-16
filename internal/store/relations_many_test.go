package store

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/internal/model"
)

// A role of many (ADR-0116, items 4 and 17): a remittance pays a list of
// invoices, and each invoice reaches the remittances that hold it among
// theirs by CONTAINS(pays, REF()), in the three places a role of one is
// reached by pays = REF(): a list, a guard and the where of a transition
// action. An invoice is settled by itself once a remittance that holds it
// is sent; when it is cancelled, the remittances that hold it are held.
const (
	manyInvoice = `{
 "name": "Invoice", "title": "n",
 "variables": {
   "n":        {"type": "text"},
   "payments": {"mode": "live", "formula": "QUERY(Remittance, {number, state}, CONTAINS(pays, REF()), {number})"},
   "paid_by":  {"mode": "live", "formula": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, REF()))"}
 },
 "states": {"initial": "open", "list": ["open", "paid", "cancelled"], "final": ["paid", "cancelled"]},
 "transitions": [
   {"name": "settle", "from": "open", "to": "paid", "automatic": true,
    "guard": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, REF()) AND state = \"sent\") > 0"},
   {"name": "cancel", "from": "open", "to": "cancelled"}
 ],
 "rules": [{"on": "enter", "state": "cancelled",
   "do": [{"action": "transition", "class": "Remittance", "where": "CONTAINS(pays, REF())", "name": "hold"}]}]
}`
	manyRemittance = `{
 "name": "Remittance", "title": "number",
 "variables": {
   "number": {"type": "text"},
   "pays":   {"type": "array<ref>", "class": "Invoice", "label": "Pays"}
 },
 "states": {"initial": "draft", "list": ["draft", "sent", "held"]},
 "transitions": [{"name": "send", "from": "draft", "to": "sent"}, {"name": "hold", "from": "draft", "to": "held"}]
}`
)

func openMany(t *testing.T) (*Store, string, context.Context) {
	t.Helper()
	s, path := openStore(t, Options{})
	ctx := context.Background()
	if _, err := s.defineOpenAll(ctx, [][]byte{[]byte(manyInvoice), []byte(manyRemittance)}, asSetup); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"I-1", "I-2", "I-3", "I-4"} {
		if _, err := s.Create(ctx, "Invoice", Values{"n": id}, asSetup, WithID(id)); err != nil {
			t.Fatal(err)
		}
	}
	for _, r := range []struct {
		id   string
		pays []any
	}{
		{"R-1", []any{"Invoice:I-1", "Invoice:I-2"}},
		{"R-2", []any{"Invoice:I-3"}},
		{"R-3", []any{"Invoice:I-3", "Invoice:I-4"}},
	} {
		if _, err := s.Create(ctx, "Remittance", Values{"number": r.id, "pays": r.pays}, asSetup, WithID(r.id)); err != nil {
			t.Fatal(err)
		}
	}
	drained(t, s, ctx)
	return s, path, ctx
}

// statesOf answers the states of the documents, in their order, once the
// queue has run.
func statesOf(t *testing.T, s *Store, ctx context.Context, class string, ids ...string) string {
	t.Helper()
	drained(t, s, ctx)
	var out []string
	for _, id := range ids {
		doc, err := s.Get(ctx, class, id, asSetup)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, id+" "+doc.State)
	}
	return strings.Join(out, ", ")
}

// A list, a count and a query find the remittances whose list holds the
// invoice, through the index of the list's rows.
func TestRelations_ARoleOfManyIsAsked(t *testing.T) {
	s, _, ctx := openMany(t)
	found, err := s.Query(ctx, Filter{Class: "Remittance", Where: `CONTAINS(pays, REF("Invoice", "I-3"))`}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, d := range found {
		ids = append(ids, d.ID)
	}
	if got := strings.Join(ids, " "); got != "R-2 R-3" {
		t.Errorf("the remittances that pay I-3: %s, want R-2 R-3", got)
	}
	list, err := s.Live(ctx, "Invoice", "I-3", "payments", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	ids = ids[:0]
	for _, r := range list.Rows {
		ids = append(ids, r.ID)
	}
	if got := strings.Join(ids, " "); got != "R-2 R-3" {
		t.Errorf("I-3's payments: %s, want R-2 R-3", got)
	}
	for id, want := range map[string]string{"I-1": "1", "I-3": "2", "I-4": "1"} {
		count, err := s.Live(ctx, "Invoice", id, "paid_by", asSetup)
		if err != nil || fmt.Sprint(count.Value) != want {
			t.Errorf("%s is paid by %v (%v), want %s", id, count, err, want)
		}
	}
	// A remittance that drops an invoice from its list no longer pays it.
	if _, err := s.Set(ctx, "Remittance", "R-3", Values{"pays": []any{"Invoice:I-4"}}, asSetup); err != nil {
		t.Fatal(err)
	}
	if count, err := s.Live(ctx, "Invoice", "I-3", "paid_by", asSetup); err != nil || fmt.Sprint(count.Value) != "1" {
		t.Errorf("I-3 after R-3 dropped it is paid by %v (%v), want 1", count, err)
	}

	if s.be.postgres {
		return
	}
	// The read goes through the index of the list: one seek by the
	// pointer, and the documents by their ids.
	rows, err := s.writer.QueryContext(ctx, `EXPLAIN QUERY PLAN SELECT "id" FROM "Remittance" WHERE "id" IN (SELECT "doc_id" FROM "Remittance_pays" WHERE "value" = 'Invoice:I-3')`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if got := strings.Join(plan, "; "); !strings.Contains(got, "USING COVERING INDEX doc_Remittance__pays_value (value=?)") || strings.Contains(got, "SCAN") {
		t.Errorf("the plan of the read: %s; want a seek of the list's index and no scan", got)
	}
}

// The documents that hold one move it by an automatic transition, and it
// moves those that hold it by a where (ADR-0116, items 6, 10 and 17). A
// commit of a remittance queues a check of each invoice its list holds
// before and after; lineage tells what the guard saw at the move.
func TestRelations_ARoleOfManyMovesAndIsMoved(t *testing.T) {
	s, _, ctx := openMany(t)
	if got := statesOf(t, s, ctx, "Invoice", "I-1", "I-2", "I-3"); got != "I-1 open, I-2 open, I-3 open" {
		t.Fatalf("before any remittance is sent: %s", got)
	}
	sent, err := s.Transition(ctx, "Remittance", "R-1", "send", nil, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	if got := statesOf(t, s, ctx, "Invoice", "I-1", "I-2", "I-3"); got != "I-1 paid, I-2 paid, I-3 open" {
		t.Errorf("after R-1 is sent: %s, want I-1 and I-2 paid", got)
	}
	// Each move names the send that caused it.
	events, err := s.Events(ctx, "Invoice", "I-2", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	sentEvents, err := s.Events(ctx, "Remittance", "R-1", asSetup)
	if err != nil {
		t.Fatal(err)
	}
	last := events[len(events)-1]
	if last.Kind != EventTransition || last.Name != "settle" || last.CauseEventID != sentEvents[len(sentEvents)-1].ID {
		t.Errorf("I-2's move: %s %s caused by %q, want settle caused by R-1's send", last.Kind, last.Name, last.CauseEventID)
	}

	// Lineage works the guard out over the remittances as they were at
	// the move: R-1 held I-1 then, and drops it afterwards.
	if _, err := s.Set(ctx, "Remittance", "R-2", Values{"pays": []any{"Invoice:I-1", "Invoice:I-3"}}, asSetup); err != nil {
		t.Fatal(err)
	}
	l, err := s.GuardLineage(ctx, "Invoice", "I-1", LineageAsk{}, asSetup)
	if err != nil {
		t.Fatal(err)
	}
	if l.Transition != "settle" || len(l.Lookups) != 1 {
		t.Fatalf("what I-1's guard saw: %+v", l)
	}
	saw := l.Lookups[0]
	if saw.Class != "Remittance" || saw.Count != 1 || len(saw.Parts) != 1 || saw.Parts[0].ID != "R-1" || saw.Parts[0].Version != sent.Version {
		t.Errorf("I-1's guard saw %+v, want R-1 alone, as sent", saw)
	}

	// A remittance that takes an invoice into its list after it was sent
	// settles it too: the check follows the list's change.
	if _, err := s.Transition(ctx, "Remittance", "R-2", "send", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	if got := statesOf(t, s, ctx, "Invoice", "I-3"); got != "I-3 paid" {
		t.Errorf("after R-2 is sent with I-3: %s, want paid", got)
	}

	// Cancelled, an invoice holds the remittances still in draft that pay
	// it: R-3, which pays I-4; R-1 is sent and stays.
	if _, err := s.Transition(ctx, "Invoice", "I-4", "cancel", nil, asSetup); err != nil {
		t.Fatal(err)
	}
	if got := statesOf(t, s, ctx, "Remittance", "R-1", "R-2", "R-3"); got != "R-1 sent, R-2 sent, R-3 held" {
		t.Errorf("after I-4 is cancelled: %s, want R-3 held", got)
	}
	// R-3's hold checks I-3 and I-4 again; both have ended, and nothing
	// fails in their history.
	for _, id := range []string{"I-3", "I-4"} {
		events, err := s.Events(ctx, "Invoice", id, asSetup)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range events {
			if e.Kind == EventActionFailed {
				t.Errorf("%s has a failure in its history: %+v", id, e)
			}
		}
	}
}

// The checks of CONTAINS over a list of pointers (ADR-0116, items 17 and
// 18): the value is one for every document, a pointer, and the role
// takes the class whose document it is compared with.
func TestRelations_TheChecksOfARoleOfMany(t *testing.T) {
	s, _, ctx := openMany(t)
	probe := func(variables, transitions string) string {
		return `{"name": "Probe", "variables": {"other": {"type": "ref", "class": "Invoice"}, "label": {"type": "text"}` + variables + `},
		  "states": {"initial": "a", "list": ["a", "b"]}, "transitions": [{"name": "go", "from": "a", "to": "b"` + transitions + `}]}`
	}
	for _, tc := range []struct {
		what, def, code, path, words string
	}{
		{"a value that reads the remittance", probe(`, "n": {"mode": "live", "formula": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, number))"}`, ""),
			"bad_formula", "/variables/n/formula", "reads none of their variables"},
		{"a text for a pointer", probe(`, "n": {"mode": "live", "formula": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, THIS.label))"}`, ""),
			"bad_formula", "/variables/n/formula", "holds pointers, and the value is text"},
		{"a role that never holds the class", probe("", `, "automatic": true, "guard": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, REF())) > 0"`),
			"type_mismatch", "/transitions/0/guard", "pays of Remittance takes one of Invoice, so it never names a document of Probe"},
		{"a where in a QUERY with a text", probe(`, "n": {"mode": "live", "formula": "QUERY(Remittance, {number}, CONTAINS(pays, THIS.label), {number})"}`, ""),
			"bad_formula", "/variables/n/formula", "holds pointers"},
	} {
		_, err := s.defineOpen(ctx, []byte(tc.def), asSetup)
		diags, _ := err.(model.Diagnostics)
		found := false
		for _, d := range diags {
			found = found || d.Code == tc.code && d.Path == tc.path && strings.Contains(d.Message, tc.words)
		}
		if !found {
			t.Errorf("%s: %v; want %s at %s: ...%s...", tc.what, err, tc.code, tc.path, tc.words)
		}
	}
	// Through THIS.other, a pointer of the document, it is taken.
	if _, err := s.defineOpen(ctx, []byte(probe(`, "n": {"mode": "live", "formula": "LOOKUP(Remittance, COUNT(id), CONTAINS(pays, THIS.other))"}`, "")), asSetup); err != nil {
		t.Errorf("CONTAINS(pays, THIS.other): %v", err)
	}
}

// A database laid out before the index of a list of pointers gets it
// when it is opened (ADR-0075, item 7).
func TestRelations_TheIndexOfAListIsMadeOnOpening(t *testing.T) {
	s, path, ctx := openMany(t)
	if _, err := s.writer.ExecContext(ctx, `DROP INDEX "doc_Remittance__pays_value"`); err != nil {
		t.Fatal(err)
	}
	if s.be.postgres {
		if _, err := s.writer.ExecContext(ctx, `DELETE FROM fado_objects WHERE name = 'doc_Remittance__pays_value'`); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s, err := Open(path, Options{Now: (&clock{now: start}).Now, Outbox: OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	var n int
	if err := s.writer.QueryRowContext(ctx, "SELECT count(*) FROM "+s.be.objects()+` WHERE type = 'index' AND name = 'doc_Remittance__pays_value'`).Scan(&n); err != nil || n != 1 {
		t.Errorf("the index of the list after the opening: %d (%v), want 1", n, err)
	}
	if count, err := s.Live(ctx, "Invoice", "I-3", "paid_by", asSetup); err != nil || fmt.Sprint(count.Value) != "2" {
		t.Errorf("I-3 is paid by %v (%v), want 2", count, err)
	}
}
