package fado_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/FadoDB/fadodb/fado"
)

// TestApps_WhichImportMadeAVersion plays "Which versions an import made"
// of the chapter on apps (ADR-0120): Olga exports Travel requests from
// acme-sandbox on 4 December 2026 at 15:10 UTC and imports it into acme
// the day after at 14:02, and the chapter's command is answered to her as
// the chapter shows, with the hash of the package where the chapter
// shortens it. A definition read back says the same; Ann, who is neither
// an administrator nor a designer, reads it too; and Expense, which the
// import only found there, says nothing.
func TestApps_WhichImportMadeAVersion(t *testing.T) {
	page, err := os.ReadFile(filepath.Join("..", "docs", "manual", "apps.md"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	olga := fado.Principal{ID: "olga", Kind: fado.ActorPerson, System: []string{fado.GroupAdministrators, fado.GroupDesigners}}
	ann := fado.Principal{ID: "ann", Kind: fado.ActorPerson}
	open := func(name string, at time.Time, definitions ...string) *fado.DB {
		t.Helper()
		db, err := fado.Open(filepath.Join(t.TempDir(), name+".fado"), fado.Options{Users: true, Now: func() time.Time { return at }, Outbox: fado.OutboxOptions{Manual: true}})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if _, err := db.DefineApp(ctx, []byte(`{"name": "Expenses"}`), fado.As(olga)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.DefineClass(ctx, []byte(`{"name": "Expense", "app": "Expenses", "variables": {"what": {"type": "text"}, "total": {"type": "money", "scale": 2}},
 "states": {"initial": "filed", "list": ["filed"]}, "access": {"read": "TRUE", "create": "TRUE", "update": "TRUE", "delete": "FALSE"}}`), fado.As(olga)); err != nil {
			t.Fatal(err)
		}
		return db
	}
	sandbox := open("acme-sandbox", time.Date(2026, 12, 4, 15, 10, 0, 0, time.UTC))
	acme := open("acme", time.Date(2026, 12, 5, 14, 2, 0, 0, time.UTC))
	if _, err := sandbox.DefineApp(ctx, []byte(`{"name": "Travel_requests", "label": "Travel requests"}`), fado.As(olga)); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineTable(ctx, []byte(`{"name": "Destination", "app": "Travel_requests", "columns": {"code": "text", "per_diem": "money(2)"}, "key": ["code"],
 "access": {"read": "TRUE", "write": "INGROUP(\"travel_approvers\")"}}`), fado.As(olga)); err != nil {
		t.Fatal(err)
	}
	if _, err := sandbox.DefineClass(ctx, []byte(`{"name": "TravelRequest", "app": "Travel_requests",
 "variables": {"destination": {"type": "text"}, "days": {"type": "int"}, "allowance": {"formula": "LOOKUP(Destination, per_diem, code = THIS.destination) * days"}},
 "states": {"initial": "asked", "list": ["asked", "approved"], "final": ["approved"]}, "transitions": [{"name": "approve", "from": "asked", "to": "approved"}],
 "rules": [{"on": "transition", "name": "approve", "do": [{"action": "create", "class": "Expense", "values": {"what": "\"Trip to \" & destination", "total": "allowance"}}]}],
 "access": {"read": "TRUE", "create": "INGROUP(\"travellers\")", "update": "INGROUP(\"travel_approvers\")", "delete": "FALSE"}}`), fado.As(olga)); err != nil {
		t.Fatal(err)
	}
	var pkg bytes.Buffer
	if err := sandbox.ExportApp(ctx, &pkg, "Travel_requests", fado.As(olga)); err != nil {
		t.Fatal(err)
	}
	if _, err := acme.ImportApp(ctx, pkg.Bytes(), fado.As(olga)); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pkg.Bytes())
	hash := hex.EncodeToString(sum[:])

	shown := fenced(t, page, "which import made TravelRequest")
	if !strings.Contains(shown, `"9f2c…"`) {
		t.Fatalf("the chapter no longer shortens the hash as 9f2c…:\n%s", shown)
	}
	for _, who := range []fado.Principal{olga, ann} {
		answered, err := acme.Exec(ctx, who, "definitions", []byte(fenced(t, page, "the versions of TravelRequest")))
		if err != nil {
			t.Fatal(err)
		}
		var have, want any
		if err := json.Unmarshal(answered, &have); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(strings.Replace(shown, "9f2c…", hash, 1)), &want); err != nil {
			t.Fatalf("the answer the chapter shows: %v", err)
		}
		if !reflect.DeepEqual(have, want) {
			t.Errorf("definitions answers %s\n%s\nand the chapter shows\n%s", who.ID, answered, shown)
		}
	}

	// A definition read back says it beside who defined it.
	for command, c := range map[string]struct{ member, name, in string }{
		"get_class": {"class", "TravelRequest", hash}, "get_table": {"table", "Destination", hash}, "get_app": {"app", "Travel_requests", hash},
	} {
		answered, err := acme.Exec(ctx, ann, command, []byte(`{"name": "`+c.name+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		var have map[string]struct {
			Defined  *fado.Defined  `json:"defined"`
			Imported *fado.Imported `json:"imported"`
		}
		if err := json.Unmarshal(answered, &have); err != nil {
			t.Fatal(err)
		}
		got := have[c.member]
		if got.Defined == nil || got.Defined.By != "olga" || got.Imported == nil || got.Imported.Package != c.in ||
			got.Imported.Made.At != "2026-12-04T15:10:00Z" || got.Imported.Made.By != "olga" {
			t.Errorf("%s of %s answers %s", command, c.name, answered)
		}
	}
	// What the import found there says nothing.
	answered, err := acme.Exec(ctx, olga, "get_class", []byte(`{"name": "Expense"}`))
	if err != nil || bytes.Contains(answered, []byte(`"imported"`)) {
		t.Errorf("Expense, which the import only found there, answers %s %v", answered, err)
	}
	versions, err := acme.Definitions(ctx, fado.DefinitionClass, "Expense", fado.As(olga))
	if err != nil || len(versions) != 1 || versions[0].Imported != nil {
		t.Errorf("the versions of Expense: %+v %v", versions, err)
	}
}
