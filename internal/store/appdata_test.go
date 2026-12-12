package store

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The case of ADR-0108, step 2: Acme's Expenses with its documents. Bob
// files a taxi with its receipt and two lines, and a hotel that Ann pays;
// the paying is noted by an action, and an expense still filed is late
// after a day. The rates are a table of the app.
const (
	expenseWithFiles = `{"name": "Expense", "app": "Expenses", "title": "what",
 "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2},
  "receipt": {"type": "object", "schema": "File"},
  "lines": {"type": "rows", "schema": {"item": "text", "amount": "money(2)"}},
  "shout": {"formula": "UPPER(what)"}},
 "states": {"initial": "filed", "list": ["filed", "paid", "late"], "final": ["paid"]},
 "transitions": [{"name": "pay", "from": "filed", "to": "paid"}, {"name": "filed_to_late", "automatic": true, "from": "filed", "to": "late", "after": "24h"}],
 "rules": [{"on": "transition", "name": "pay", "do": [{"action": "audit.note", "args": {"what": "what"}}]}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`
	rates = `{"name": "Rates", "app": "Expenses", "columns": {"currency": "text", "rate": "decimal(4)"}, "key": ["currency"], "access": {"read": "TRUE", "write": "TRUE"}}`
)

var (
	// olgaKeeps is Olga as an administrator, a designer and a content
	// administrator: she exports with data, giving a reason, and imports
	// with data.
	olgaKeeps  = As(Principal{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners, GroupContentAdministrators}})
	bobFiles   = As(Principal{ID: "bob", Kind: ActorPerson})
	annPays    = As(Principal{ID: "ann", Kind: ActorPerson, Groups: []string{"finance"}})
	forAuditor = Reason("a copy for the auditors")
	// danDesigns designs, and is no administrator.
	danDesigns = As(Principal{ID: "dan", Kind: ActorPerson, System: []string{GroupDesigners}})
)

// openWithData opens one of Acme's databases with Olga in it and the
// program's action audit.note, at a clock the test moves.
func openWithData(t *testing.T, name string, clock *still) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), name+".fado"), Options{Users: true, Now: clock.Now, Outbox: OutboxOptions{Manual: true},
		Actions: map[string]ActionFunc{"audit.note": func(context.Context, *ActionCall) (Values, error) { return nil, nil }}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	if _, err := s.CreateUser(context.Background(), User{ID: "olga", Kind: ActorPerson, System: []string{GroupAdministrators, GroupDesigners, GroupContentAdministrators}}, machine); err != nil {
		t.Fatal(err)
	}
	return s
}

// Olga exports Expenses with its documents from acme and imports it into
// acme-copy. The documents keep their ids, their values and their
// states, and each has one version and one event, imported by Olga, whose
// reason names the package and who created the document and when; the
// file opens by its hash; the rows are there; no rule fired, and the
// timer of a filed expense counts from the import. The export is in the
// log of reads with its reason. Who may not is refused, and the same
// documents again are refused, writing nothing.
func TestAnAppGoesWithItsDocuments(t *testing.T) {
	ctx := context.Background()
	clock := &still{now: time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)}
	acme := openWithData(t, "acme", clock)
	for _, step := range []func() error{
		func() error { _, err := acme.DefineApp(ctx, []byte(expensesApp), olgaKeeps); return err },
		func() error { _, err := acme.DefineTable(ctx, []byte(rates), olgaKeeps); return err },
		func() error {
			_, err := acme.DefineAction(ctx, []byte(`{"name": "audit.note", "params": {"what": "text"}}`), olgaKeeps)
			return err
		},
		func() error { _, err := acme.DefineClass(ctx, []byte(expenseWithFiles), olgaKeeps); return err },
		func() error {
			_, err := acme.ImportRows(ctx, "Rates", []Values{{"currency": "EUR", "rate": "4.2500"}, {"currency": "USD", "rate": "3.9000"}}, olgaKeeps)
			return err
		},
	} {
		if err := step(); err != nil {
			t.Fatal(err)
		}
	}
	receipt, err := acme.PutBlob(ctx, "taxi.pdf", "application/pdf", strings.NewReader("%PDF the taxi"), bobFiles)
	if err != nil {
		t.Fatal(err)
	}
	taxi := Values{"what": "Taxi", "total": "42.00 EUR", "receipt": receipt,
		"lines": []any{map[string]any{"item": "ride", "amount": "40.00 EUR"}, map[string]any{"item": "tip", "amount": "2.00 EUR"}}}
	if _, err := acme.Create(ctx, "Expense", taxi, bobFiles, WithID("EXP-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.Create(ctx, "Expense", Values{"what": "Hotel", "total": "120.00 EUR"}, bobFiles, WithID("EXP-2")); err != nil {
		t.Fatal(err)
	}
	clock.mu.Lock()
	clock.now = clock.now.Add(2 * time.Hour)
	clock.mu.Unlock()
	if _, err := acme.Transition(ctx, "Expense", "EXP-2", "pay", nil, annPays); err != nil {
		t.Fatal(err)
	}
	before := map[string]*Document{}
	for _, id := range []string{"EXP-1", "EXP-2"} {
		d, err := acme.Get(ctx, "Expense", id, olgaKeeps)
		if err != nil {
			t.Fatal(err)
		}
		before[id] = d
	}

	// Who may export with data, and how.
	var none bytes.Buffer
	if err := acme.ExportApp(ctx, &none, "Expenses", olgaDesigns, WithData()); codeOfErr(err) != CodeForbidden {
		t.Errorf("a designer's export with data: %v", err)
	}
	if err := acme.ExportApp(ctx, &none, "Expenses", olgaKeeps, WithData()); codeOfErr(err) != CodeReasonRequired {
		t.Errorf("an export with data and no reason: %v", err)
	}
	var buf bytes.Buffer
	if err := acme.ExportApp(ctx, &buf, "Expenses", olgaKeeps, WithData(), forAuditor); err != nil {
		t.Fatal(err)
	}
	pkg := buf.Bytes()
	read, err := ReadPackage(pkg)
	if err != nil || !read.Data || len(read.Documents) != 1 || len(read.Documents[0].Documents) != 2 || len(read.Rows) != 1 || len(read.Rows[0].Rows) != 2 ||
		len(read.Files) != 1 || read.Files[0].Hash != receipt["hash"] {
		t.Fatalf("the package with data: %v %+v", err, read)
	}
	entries, err := acme.Reads(ctx, ReadsFilter{Command: "export_app"}, olgaKeeps)
	if err != nil || len(entries) != 2 || entries[0].Class != "Expense" || entries[0].Reason != "a copy for the auditors" || !reflect.DeepEqual(entries[0].Documents, []string{"EXP-1", "EXP-2"}) {
		t.Errorf("the log of reads of the export: %v %+v", err, entries)
	}

	// Into acme-copy, a database that has none of it, a day later.
	clock.mu.Lock()
	clock.now = clock.now.Add(24 * time.Hour)
	imported := clock.now.Unix()
	clock.mu.Unlock()
	copyOf := openWithData(t, "acme-copy", clock)
	if _, err := copyOf.PreviewImport(ctx, pkg, danDesigns, WithData()); codeOfErr(err) != CodeForbidden {
		t.Errorf("a designer who is no administrator, with data: %v", err)
	}
	plan, err := copyOf.PreviewImport(ctx, pkg, olgaKeeps, WithData())
	if want := "app Expenses new; table Rates new; action audit.note new; class Expense new; documents Expense new; rows Rates new; files Expenses new"; err != nil || says(plan) != want {
		t.Fatalf("the preview with data: %v\n%s\nwanted\n%s", err, says(plan), want)
	}
	if _, err := copyOf.ImportApp(ctx, pkg, olgaKeeps, WithData()); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"EXP-1", "EXP-2"} {
		d, err := copyOf.Get(ctx, "Expense", id, olgaKeeps)
		if err != nil {
			t.Fatal(err)
		}
		was := before[id]
		if d.State != was.State || d.Title != was.Title || !reflect.DeepEqual(d.Values, was.Values) || d.Version != 1 || d.CreatedBy != "olga" || d.CreatedAt != imported || d.StateEnteredAt != imported {
			t.Errorf("%s in acme-copy:\n%+v\nin acme:\n%+v", id, d, was)
		}
		history, err := copyOf.History(ctx, "Expense", id, olgaKeeps)
		if err != nil || len(history) != 1 || history[0].ActorID != "olga" {
			t.Errorf("the history of %s: %v %+v", id, err, history)
		}
		events, err := copyOf.Events(ctx, "Expense", id, olgaKeeps)
		if err != nil || len(events) != 1 || events[0].Kind != EventImported || events[0].ActorID != "olga" || events[0].ToState != was.State ||
			events[0].Reason != "imported from the package "+packageHash(pkg)+"; created by bob at 2026-11-20T10:00:00Z" {
			t.Errorf("the events of %s: %v %+v", id, err, events)
		}
	}
	file, info, err := copyOf.OpenFile(ctx, "Expense", "EXP-1", receipt["hash"].(string), olgaKeeps)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(file)
	file.Close()
	if string(got) != "%PDF the taxi" || info.Name != "taxi.pdf" {
		t.Errorf("the receipt in acme-copy: %q %+v", got, info)
	}
	if rows, err := copyOf.TableRows(ctx, "Rates", olgaKeeps); err != nil || len(rows) != 2 {
		t.Errorf("the rates in acme-copy: %v %v", err, rows)
	}
	// No rule fired: the one row of the queue is the timer of the filed
	// taxi, a day from the import.
	queued, err := copyOf.Outbox(ctx, OutboxFilter{}, olgaKeeps)
	if err != nil || len(queued) != 1 || queued[0].Action != ActionTimer || queued[0].DocID != "EXP-1" || queued[0].DueAt != imported+24*3600 {
		t.Errorf("the queue of acme-copy: %v %+v", err, queued)
	}
	// The flow counts the imported documents as arrivals.
	if flow, err := copyOf.Flow(ctx, "Expense", FlowPeriod{}, olgaKeeps); err != nil || flow.Created != 2 {
		t.Errorf("the flow of acme-copy: %v %+v", err, flow)
	}
	logIsClean(t, copyOf, "acme-copy")

	// The same documents again are refused, and nothing is written.
	held := everything(t, copyOf)
	plan, err = copyOf.PreviewImport(ctx, pkg, olgaKeeps, WithData())
	if err != nil || !plan.Refused || !strings.Contains(says(plan), "documents Expense refused (duplicate)") {
		t.Errorf("the preview of the same documents again: %v %s", err, says(plan))
	}
	if _, err := copyOf.ImportApp(ctx, pkg, olgaKeeps, WithData()); codeOfErr(err) != CodeNotAllowed || !strings.Contains(err.Error(), "are in this database already") {
		t.Errorf("the same documents again: %v", err)
	}
	if everything(t, copyOf) != held {
		t.Error("a refused import changed acme-copy")
	}
	// Without data, the package with data brings the app alone.
	bare := openWithData(t, "acme-bare", clock)
	if _, err := bare.ImportApp(ctx, pkg, olgaDesigns); err != nil {
		t.Fatal(err)
	}
	if n, err := bare.Count(ctx, Filter{Class: "Expense"}, olgaKeeps); err != nil || n != 0 {
		t.Errorf("an import without data brought documents: %v %d", err, n)
	}
	if _, err := bare.ImportApp(ctx, exported(t, acme, "Expenses"), olgaKeeps, WithData()); codeOfErr(err) != CodeBadValue {
		t.Errorf("a package without data, imported with data: %v", err)
	}
}
