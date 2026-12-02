package cli

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/MojoHand70/fadodb/fado"
	"github.com/MojoHand70/fadodb/internal/store"
)

// acmeWithExpenses makes Acme's database of the chapter's part on an app
// with its documents: Expenses, its rates, a taxi Bob filed with its
// receipt and two lines, and a hotel paid. It answers the path and the
// receipt's facts.
func acmeWithExpenses(t *testing.T, dir string) (string, fado.Values) {
	t.Helper()
	path := filepath.Join(dir, "acme.fado")
	if code, _, said := tool("init", path); code != 0 {
		t.Fatal(said)
	}
	db, err := fado.Open(path, fado.Options{Users: true, Outbox: fado.OutboxOptions{Manual: true}})
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	dan := fado.Principal{ID: "dan", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}
	bob := fado.Principal{ID: "bob", Kind: fado.ActorPerson}
	for _, step := range []struct {
		who             fado.Principal
		command, object string
	}{
		{dan, "define_app", `{"name": "Expenses"}`},
		{dan, "define_table", `{"name": "Rates", "app": "Expenses", "columns": {"currency": "text", "rate": "decimal(4)"}, "key": ["currency"], "access": {"read": "TRUE", "write": "TRUE"}}`},
		{dan, "define_class", `{"name": "Expense", "app": "Expenses", "title": "what",
 "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}, "receipt": {"type": "object", "schema": "File"},
  "lines": {"type": "rows", "schema": {"item": "text", "amount": "money(2)"}}},
 "states": {"initial": "filed", "list": ["filed", "paid"], "final": ["paid"]}, "transitions": [{"name": "pay", "from": "filed", "to": "paid"}],
 "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`},
		{bob, "import_rows", `{"table": "Rates", "rows": [{"currency": "EUR", "rate": "4.2500"}, {"currency": "USD", "rate": "3.9000"}]}`},
	} {
		if _, err := db.Exec(ctx, step.who, step.command, defined(step.command, step.object)); err != nil {
			t.Fatalf("%s: %v", step.command, err)
		}
	}
	receipt, err := db.PutBlob(ctx, "taxi.pdf", "application/pdf", strings.NewReader("%PDF the taxi"), fado.As(bob))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, "Expense", fado.Values{"what": "Taxi", "total": "42.00 EUR", "receipt": receipt,
		"lines": []any{map[string]any{"item": "ride", "amount": "40.00 EUR"}, map[string]any{"item": "tip", "amount": "2.00 EUR"}}}, fado.As(bob), fado.WithID("EXP-1")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Create(ctx, "Expense", fado.Values{"what": "Hotel", "total": "120.00 EUR"}, fado.As(bob), fado.WithID("EXP-2")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Transition(ctx, "Expense", "EXP-2", "pay", nil, fado.As(bob)); err != nil {
		t.Fatal(err)
	}
	return path, receipt
}

// The chapter's part on an app with its documents (ADR-0108, step 2):
// Olga exports Expenses with its documents from acme, giving a reason,
// and imports it into acme-copy; what the tool prints is what the
// chapter shows, before the import and for the same package again, which
// is refused. The documents keep their ids, values and states, each has
// one event, imported by the machine, and the receipt opens by its hash.
// An export with data and no reason is refused.
func TestTheChapterOnAnAppWithItsDocuments(t *testing.T) {
	chapter := fromTheManual(t, "apps.md")
	dir := t.TempDir()
	acme, receipt := acmeWithExpenses(t, dir)
	pkg := filepath.Join(dir, "expenses.fadoapp")
	copyOf := filepath.Join(dir, "acme-copy.fado")
	if code, _, said := tool("init", copyOf); code != 0 {
		t.Fatal(said)
	}

	if code, _, said := tool("app", "export", "Expenses", pkg, "--db", acme, "--data"); code != 1 || !strings.Contains(said, "reason_required") {
		t.Errorf("an export with data and no reason: %d %s", code, said)
	}
	if _, err := os.Stat(pkg); !os.IsNotExist(err) {
		t.Errorf("a refused export left the package: %v", err)
	}
	args := strings.Fields(strings.ReplaceAll(blockOf(t, chapter, "an export with data"), `"a copy for the auditors"`, "REASON"))[1:]
	for i, a := range args {
		switch a {
		case "acme.fado":
			args[i] = acme
		case "expenses.fadoapp":
			args[i] = pkg
		case "REASON":
			args[i] = "a copy for the auditors"
		}
	}
	if code, _, said := tool(args...); code != 0 || !strings.Contains(said, "with its documents") {
		t.Fatalf("the export with data: %d %s", code, said)
	}
	code, out, said := tool("app", "import", pkg, "--db", copyOf, "--data")
	if want := blockOf(t, chapter, "an import with data, the preview") + "\n"; code != 0 || out != want {
		t.Errorf("the preview: %d %s\n%s\nthe chapter shows\n%s", code, said, out, want)
	}
	if code, _, said := tool("app", "import", pkg, "--db", copyOf, "--data", "--yes"); code != 0 || !strings.Contains(said, "imported Expenses") {
		t.Fatalf("the import with data: %d %s", code, said)
	}
	code, out, said = tool("app", "import", pkg, "--db", copyOf, "--data", "--yes")
	if want := blockOf(t, chapter, "an import with data, again") + "\n"; code != 1 || out != want || !strings.Contains(said, "refused, and nothing was written") {
		t.Errorf("the same documents again: %d %s\n%s\nthe chapter shows\n%s", code, said, out, want)
	}

	ctx := context.Background()
	a, err := fado.Open(acme, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	c, err := fado.Open(copyOf, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	reader := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson})
	for _, id := range []string{"EXP-1", "EXP-2"} {
		was, err := a.Get(ctx, "Expense", id, reader)
		if err != nil {
			t.Fatal(err)
		}
		is, err := c.Get(ctx, "Expense", id, reader)
		if err != nil {
			t.Fatal(err)
		}
		if is.State != was.State || !reflect.DeepEqual(is.Values, was.Values) || is.Version != 1 {
			t.Errorf("%s in acme-copy:\n%+v\nin acme:\n%+v", id, is, was)
		}
		events, err := c.Events(ctx, "Expense", id, reader)
		if err != nil || len(events) != 1 || events[0].Kind != "imported" || !strings.Contains(events[0].Reason, "created by bob at ") {
			t.Errorf("the events of %s in acme-copy: %v %+v", id, err, events)
		}
	}
	file, _, err := c.OpenFile(ctx, "Expense", "EXP-1", receipt["hash"].(string), reader)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(file)
	file.Close()
	if string(got) != "%PDF the taxi" {
		t.Errorf("the receipt in acme-copy: %q", got)
	}
	reads, err := a.Reads(ctx, fado.ReadsFilter{Command: "export_app"}, fado.As(fado.Principal{ID: "olga", System: []string{fado.GroupAdministrators}}))
	if err != nil || len(reads) != 2 || reads[0].Reason != "a copy for the auditors" {
		t.Errorf("the log of reads of acme: %v %+v", err, reads)
	}
}

// A sandbox with the documents of its database, by an administrator's
// choice (the owner's "11. yes"): the same path as an export and an
// import with data, refused without a reason, and nothing made then.
func TestASandboxWithItsDocuments(t *testing.T) {
	dir := t.TempDir()
	acme, _ := acmeWithExpenses(t, dir)
	sandbox := filepath.Join(dir, "acme-sandbox.fado")
	if code, out, said := tool("sandbox", "new", sandbox, "--of", acme, "--admin", "olga", "--with-documents"); code != 1 || out != "" || !strings.Contains(said, "reason_required") {
		t.Errorf("a sandbox with documents and no reason: %d %q %s", code, out, said)
	}
	if _, err := os.Stat(sandbox); !os.IsNotExist(err) {
		t.Errorf("a refused sandbox left %s: %v", sandbox, err)
	}
	if code, _, _ := tool("sandbox", "new", sandbox, "--of", acme, "--admin", "olga", "--reason", "why"); code != 2 {
		t.Errorf("a reason without --with-documents: %d", code)
	}
	code, out, said := tool("sandbox", "new", sandbox, "--of", acme, "--admin", "olga", "--with-documents", "--reason", "trying the new approval on last month's expenses")
	if code != 0 || !strings.HasPrefix(out, "fado_") || !strings.Contains(said, "with its documents") || !strings.Contains(said, "app Expenses: table Rates, class Expense, 2 documents of Expense, 2 rows of Rates, 1 file") {
		t.Fatalf("the sandbox with documents: %d %s", code, said)
	}
	ctx := context.Background()
	s, err := fado.Open(sandbox, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	olga := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson})
	for _, id := range []string{"EXP-1", "EXP-2"} {
		if d, err := s.Get(ctx, "Expense", id, olga); err != nil || d.Version != 1 {
			t.Errorf("%s in the sandbox: %v %+v", id, err, d)
		}
	}
	a, err := fado.Open(acme, fado.Options{Users: true})
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	reads, err := a.Reads(ctx, fado.ReadsFilter{Command: "export_app"}, fado.As(fado.Principal{ID: "olga", System: []string{fado.GroupAdministrators}}))
	if err != nil || len(reads) != 2 || reads[0].Reason != "trying the new approval on last month's expenses" {
		t.Errorf("the log of reads of acme: %v %+v", err, reads)
	}
}

// Through a server (ADR-0108, item 7): GET /v1/export_app with data=true
// is a content administrator's who gives a reason; without the reason, or
// as a designer alone, it is refused; data is true or false.
func TestAnExportWithDataThroughAServer(t *testing.T) {
	dir := t.TempDir()
	acme, _ := acmeWithExpenses(t, dir)
	for _, made := range [][]string{
		{"user", "add", "olga", "--kind", "person", "--system", "administrators", "--system", "designers", "--system", "content-administrators", "--db", acme},
		{"user", "add", "dan", "--kind", "person", "--system", "designers", "--db", acme},
	} {
		if code, _, said := tool(made...); code != 0 {
			t.Fatal(said)
		}
	}
	keyOf := func(user string) string {
		t.Helper()
		code, out, said := tool("key", "new", user, "--db", acme)
		if code != 0 {
			t.Fatal(said)
		}
		return strings.TrimSpace(out)
	}
	olga, dan := keyOf("olga"), keyOf("dan")
	addr, _, stop := serving(t, acme, "--listen", "127.0.0.1:0")
	defer stop()
	client := &http.Client{Timeout: 10 * time.Second}
	at := "http://" + addr + "/v1/export_app?app=Expenses"
	for _, c := range []struct {
		key, query, says string
		status           int
	}{
		{olga, "&data=true", "reason_required", 403},
		{dan, "&data=true&reason=audit", "forbidden", 403},
		{olga, "&data=maybe&reason=audit", "data is true or false", 400},
	} {
		if status, body := ask(t, client, "GET", at+c.query, c.key, ""); status != c.status || !strings.Contains(body, c.says) {
			t.Errorf("%s: %d %s", c.query, status, body)
		}
	}
	status, body := ask(t, client, "GET", at+"&data=true&reason=a+copy+for+the+auditors", olga, "")
	pkg, err := store.ReadPackage([]byte(body))
	if status != 200 || err != nil || !pkg.Data || len(pkg.Documents) != 1 || len(pkg.Files) != 1 {
		t.Errorf("the export with data: %d %v %+v", status, err, pkg)
	}
	if status, body := ask(t, client, "GET", at, dan, ""); status != 200 || !strings.HasPrefix(body, "PK") {
		t.Errorf("the export without data, by a designer: %d", status)
	}
}
