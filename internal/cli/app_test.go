package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/FadoDB/fadodb/fado"
)

// The case of the chapter on apps (ADR-0108, step 1): Olga exports
// Travel requests from acme-sandbox with fadodb app export and imports it
// into acme with fadodb app import; what the tool prints is what the
// chapter shows, before the import, with --yes, and for the same package
// again.
func TestTheChapterOnAnAppFromOneDatabaseToAnother(t *testing.T) {
	chapter := fromTheManual(t, "apps.md")
	dir := t.TempDir()
	designer := fado.As(fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}})
	made := func(name string, definitions ...func(*fado.DB) error) string {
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
		ctx := context.Background()
		for _, define := range append([]func(*fado.DB) error{
			func(db *fado.DB) error {
				_, err := db.DefineApp(ctx, []byte(`{"name": "Expenses"}`), designer)
				return err
			},
			func(db *fado.DB) error {
				_, err := db.DefineClass(ctx, []byte(`{"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}},
 "states": {"initial": "filed", "list": ["filed"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), designer)
				return err
			},
		}, definitions...) {
			if err := define(db); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	ctx := context.Background()
	sandbox := made("acme-sandbox",
		func(db *fado.DB) error {
			_, err := db.DefineApp(ctx, []byte(`{"name": "Travel_requests", "label": "Travel requests"}`), designer)
			return err
		},
		func(db *fado.DB) error {
			_, err := db.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Travel_requests", "columns": {"code": "text", "per_diem": "money(2)"}, "key": ["code"],
 "access": {"read": "TRUE", "write": "INGROUP(\"travel_approvers\")"}}`), designer)
			return err
		},
		func(db *fado.DB) error {
			_, err := db.DefineClass(ctx, []byte(`{"name": "TravelRequest", "app": "Travel_requests",
 "variables": {"destination": {"type": "text"}, "days": {"type": "int"}, "allowance": {"formula": "LOOKUP(Destination, per_diem, code = THIS.destination) * days"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]}, "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"travellers\")", "update": "INGROUP(\"travel_approvers\")", "delete": "FALSE"}}`), designer)
			return err
		})
	acme := made("acme")

	pkg := filepath.Join(dir, "travel.fadoapp")
	if code, _, said := tool("app", "export", "Travel_requests", pkg, "--db", sandbox); code != 0 || !strings.Contains(said, "wrote the package of Travel_requests") {
		t.Fatalf("the export: %d %s", code, said)
	}
	if code, _, said := tool("app", "export", "Travel_requests", pkg, "--db", sandbox); code != 1 || !strings.Contains(said, "never written over a file") {
		t.Errorf("an export over a file: %d %s", code, said)
	}
	code, out, said := tool("app", "import", pkg, "--db", acme)
	if want := blockOf(t, chapter, "an import, the preview") + "\n"; code != 0 || out != want || !strings.Contains(said, "give --yes") {
		t.Errorf("the preview: %d %s\n%s\nthe chapter shows\n%s", code, said, out, want)
	}
	if code, out2, said := tool("app", "import", pkg, "--db", acme, "--yes"); code != 0 || out2 != out || !strings.Contains(said, "imported Travel_requests") {
		t.Errorf("the import: %d %s %s", code, said, out2)
	}
	if code, out, _ := tool("app", "import", pkg, "--db", acme); code != 0 || out != blockOf(t, chapter, "an import, again")+"\n" {
		t.Errorf("the same package again: %d\n%s", code, out)
	}
	// Beside a table Destination of another app, the import makes a
	// numbered copy, and the same package again finds it.
	logistics := made("acme-logistics",
		func(db *fado.DB) error {
			_, err := db.DefineApp(ctx, []byte(`{"name": "Logistics"}`), designer)
			return err
		},
		func(db *fado.DB) error {
			_, err := db.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Logistics", "columns": {"depot": "text"}, "key": ["depot"]}`), designer)
			return err
		})
	if code, out, said := tool("app", "import", pkg, "--db", logistics, "--yes"); code != 0 || !strings.Contains(out, "table Destination: a numbered copy, Destination_2") {
		t.Fatalf("the import beside another app's table: %d %s\n%s", code, said, out)
	}
	if code, out, _ := tool("app", "import", pkg, "--db", logistics); code != 0 || out != blockOf(t, chapter, "an import, again, beside another app's table")+"\n" {
		t.Errorf("the same package again, beside another app's table: %d\n%s", code, out)
	}
	if code, _, said := tool("app", "import", filepath.Join(dir, "none.fadoapp"), "--db", acme); code != 1 || !strings.Contains(said, "none.fadoapp") {
		t.Errorf("a package that is not there: %d %s", code, said)
	}
	if _, err := os.Stat(pkg); err != nil {
		t.Error(err)
	}
}
